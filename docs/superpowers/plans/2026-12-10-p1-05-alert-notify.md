# 第 1 期计划 5：告警与通知 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 为 `ovp-hub` 实现告警引擎（规则生效、状态机、静默、重发）和通知分发（八种渠道、重试、限流、回退、密钥掩码），以及对应的 REST 路由和 OpenAPI 描述。

**Architecture:** `hub/notify` 提供渠道注册表、八个渠道实现和 `Dispatcher`（每渠道一个队列和工作协程）；`hub/alert` 的 `Engine` 每 10 秒求值一次，状态以 `alerts` 表为准（先写库、后改内存、再通知），并通过 `api.Server.Handle` 注册 alerts / rules / channels / silences 路由。存储访问方法放在 `hub/store` 的新文件里，只通过 `Store.Write` 和 `Store.Reader()` 访问数据库，不改表结构。

**Tech Stack:** Go 1.26、标准库（`net/http`、`net/smtp`、`crypto/hmac`、`log/slog`）、`modernc.org/sqlite`（经 `hub/store`）、`internal/clock`、`hub/hubtest`（路由测试装配与 OpenAPI 契约校验，仅测试）。

## Global Constraints

- Go 模块：`github.com/tsix2019/omniviewplus`（仓库根目录单一模块，不用 `go.work`）；`go.mod` 写 `go 1.26`；`CGO_ENABLED=0`。
- Go 依赖白名单：`github.com/coder/websocket`、`github.com/shirou/gopsutil/v4`、`modernc.org/sqlite`、`google.golang.org/protobuf`、`gopkg.in/yaml.v3`、`golang.org/x/sys`、`github.com/getkin/kin-openapi`（仅测试）。本计划**不新增依赖**；SMTP 用 `net/smtp`，签名用 `crypto/hmac`。
- 代码标识符、注释、提交信息、日志用英文；本文档的说明文字用简体中文。
- 提交规范：约定式提交（`feat:`、`fix:`、`test:`、`docs:`）。
- 时间一律为 Unix 毫秒整数（数据库列与 JSON 字段都是）；JSON 字段名用 snake_case。
- 所有依赖时间的逻辑通过 `internal/clock` 注入时钟；测试中不使用固定 `sleep` 等待（测试里出现的 `time.After(5 * time.Second)` 只是「超时即失败」的保护，不是等待手段）。
- 依赖方向：`hub/store` 不依赖其他 hub 包；`hub/notify` 依赖 `hub/store`、`hub/secret`；`hub/alert` 依赖 `hub/store`、`hub/notify`、`hub/ingest`、`hub/stream`、`hub/auth`、`hub/api`。`hub/api` 不得反向依赖 `hub/alert` 或 `hub/notify`。
- 计划 3 已建好 8.3 的全部表；本计划**不新增迁移、不改表结构**。
- 规格第 19 节列出的名字和签名一字不改。本计划新增的导出名字（见下方「本计划新增的导出接口」）是计划内部接口，其他计划不依赖它们（`Dispatcher.Security` 除外，见文末「规格澄清」第 9 条）。
- 错误响应统一为 `{"error": {"code": "...", "message": "..."}}`，通过 `api.Error(status, code, message)` 返回。本计划使用的错误码：`bad_request`（400）、`not_found`（404）、`conflict`（409）。
- 接口返回渠道配置时，密钥类字段以 `********` 掩码；更新时提交掩码值表示不修改。
- 服务端生成的通知文字和默认规则名称用英文（原因见「规格澄清」第 1 条）。

## 第三方接口依据

编写渠道代码前查阅的文档（2026-12-10 查阅）。实现者如发现与下述不符，以官方文档为准并更新本节。

| 渠道 | 文档 | 采用的要点 |
|---|---|---|
| 飞书 | <https://open.feishu.cn/document/client-docs/bot-v3/add-custom-bot> | `POST https://open.feishu.cn/open-apis/bot/v2/hook/<token>`；文本消息 `{"msg_type":"text","content":{"text":"…"}}`；签名校验：`timestamp` 为**秒**，`sign = Base64(HmacSHA256(key = timestamp + "\n" + secret, message = 空))`，两者作为请求体顶层字段（`timestamp` 是字符串）；成功响应 `{"code":0,"msg":"success","data":{}}`；错误码 9499（请求体错误）、19021（签名不匹配或时间戳超过 1 小时）、19022（IP 不在白名单）、19024（关键词不匹配）、11232（限流）；限流 100 次/分钟、5 次/秒；请求体上限 20KB。 |
| 企业微信 | <https://developer.work.weixin.qq.com/document/path/91770>（同内容：<https://developer.work.weixin.qq.com/document/path/99110>） | `POST https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=<KEY>`；文本消息 `{"msgtype":"text","text":{"content":"…"}}`，`content` 最长 2048 **字节**（UTF-8）；每个机器人每分钟最多 20 条。发送接口的响应体在该页没有示例；本计划按企业微信接口通用的 `{"errcode":0,"errmsg":"ok"}` 判定，**须在任务 17 用真实机器人确认**。 |
| 钉钉 | <https://open.dingtalk.com/document/orgapp/custom-robots-send-group-messages>、<https://open.dingtalk.com/document/robots/customize-robot-security-settings>（这两页是脚本渲染的，查阅时正文取自其镜像 <https://dingtalk.apifox.cn/doc-3550006>） | `POST https://oapi.dingtalk.com/robot/send?access_token=<TOKEN>`；文本消息 `{"msgtype":"text","text":{"content":"…"}}`；加签：`timestamp` 为**毫秒**，`sign = urlEncode(Base64(HmacSHA256(key = secret, message = timestamp + "\n" + secret)))`，以 `&timestamp=…&sign=…` 追加到地址；时间戳与服务器时间相差不得超过 1 小时；每个机器人每分钟超过 20 条会被限流 10 分钟。响应 `{"errcode":0,"errmsg":"ok"}` 来自镜像与社区实现，**须在任务 17 用真实机器人确认**。 |
| Bark | <https://github.com/Finb/bark-server/blob/master/docs/API_V2.md> | `POST <server>/push`，`Content-Type: application/json; charset=utf-8`；字段 `device_key`、`title`、`body`、`level`（`critical`/`active`/`timeSensitive`/`passive`）、`group`、`url`；成功为 HTTP 200，失败为 400/500。 |
| Telegram | <https://core.telegram.org/bots/api#sendmessage> | `POST <api_base>/bot<token>/sendMessage`，可用 `application/json`；参数 `chat_id`、`text`（1–4096 字符）、`link_preview_options: {"is_disabled": true}`；响应 `{"ok":true,"result":…}`，失败时 `ok=false` 并带 `description`、`error_code`。 |
| ntfy | <https://docs.ntfy.sh/publish/#publish-as-json> | 向**服务器根地址** `POST` JSON：`topic`（必填）、`message`、`title`、`tags`（字符串数组）、`priority`（1–5，3 为默认）、`click`；访问令牌用 `Authorization: Bearer <token>`；成功为 2xx。 |
| net/smtp | <https://pkg.go.dev/net/smtp> | `smtp.NewClient(conn, host)`、`StartTLS`、`Auth(smtp.PlainAuth(...))`、`Mail`、`Rcpt`、`Data`、`Quit`。`PlainAuth` 只在连接已加密或对端是 localhost 时才发送凭据。 |
| kin-openapi | <https://pkg.go.dev/github.com/getkin/kin-openapi/openapi3filter> | 本计划不直接调用：契约校验由 `hub/hubtest` 的 `Do` 完成（规格 19.3）；只在追加 `openapi.yaml` 片段后用它的 `cmd/validate` 检查文档合法。 |

## 文件结构

```
hub/store/
  channels.go            channels 表读写；删除渠道时从规则的 channel_ids 中摘除
  system_audit.go        以 system 身份写一条审计日志（分发器用）
  alert_rules.go         alert_rules 表读写
  silences.go            silences 表读写
  alerts.go              alerts 表读写、分页查询；探测最近 N 次结果
  p5_helpers_test.go     本计划 store 测试共用的开库辅助函数
  channels_test.go / alert_rules_test.go / silences_test.go / alerts_test.go
hub/notify/
  notify.go              Message、Channel、Register、Get、事件常量
  format.go              标题与正文排版、按字节截断、级别比较
  httpx.go               JSON POST 辅助、配置严格解码、地址校验、错误脱敏
  feishu.go wecom.go dingtalk.go bark.go telegram.go ntfy.go webhook.go email.go   八个渠道
  mask.go                MaskConfig、MergeMasked
  dispatcher.go          Dispatcher：Send、Test、Security、SealConfig、OpenConfig、回退与审计
  worker.go              每渠道工作协程：重试、限流与摘要
  *_test.go              各文件对应测试；real_test.go 为真实机器人验证（按环境变量启用）
hub/alert/
  resolve.go             规则生效（最具体层级上的全部规则）、静默匹配
  defaults.go            默认全局规则与首次启动写入
  json.go                REST 与 SSE 共用的 JSON 结构
  engine.go              Engine、NewEngine、SetReportInterval、Run、启动恢复
  state.go               状态机：step、fire、resolve、renotify、通知消息
  eval.go                每个周期的求值：metric、offline、probe、孤儿清理
  routes.go              RegisterRoutes 与公共辅助
  routes_alerts.go routes_rules.go routes_channels.go routes_silences.go
  *_test.go
proto/openapi.yaml       追加 alerts / rules / channels / silences 的路径与结构
hub/cmd/ovp-hub/         serve 的装配中追加分发器与引擎
```

## 本计划新增的导出接口

第 19 节之外、本计划各任务之间互相使用的导出名字（供阅读全局时对照；每个任务的 Interfaces 块会重复它用到的部分）：

```go
// hub/store
type Channel struct{ ID int64; Name, Type string; ConfigEnc []byte; Enabled bool; MinSeverity string; CreatedAt int64 }
var ErrChannelNameTaken = errors.New("store: channel name taken")
func (s *Store) CreateChannel(ctx context.Context, c *Channel) (int64, error)
func (s *Store) UpdateChannel(ctx context.Context, c *Channel) error
func (s *Store) DeleteChannel(ctx context.Context, id int64) error
func (s *Store) GetChannel(ctx context.Context, id int64) (*Channel, error)
func (s *Store) ListChannels(ctx context.Context) ([]Channel, error)
func (s *Store) InsertSystemAudit(ctx context.Context, atMS int64, action, target string, detail any) error

type AlertRule struct{ /* 见任务 2 */ }
func (s *Store) CreateAlertRule(ctx context.Context, r *AlertRule) (int64, error)
func (s *Store) UpdateAlertRule(ctx context.Context, r *AlertRule) error
func (s *Store) DeleteAlertRule(ctx context.Context, id int64) error
func (s *Store) GetAlertRule(ctx context.Context, id int64) (*AlertRule, error)
func (s *Store) ListAlertRules(ctx context.Context) ([]AlertRule, error)

type Silence struct{ ID int64; ScopeType, ScopeValue string; StartsAt, EndsAt int64; Reason, CreatedBy string; CreatedAt int64 }
func (s *Store) CreateSilence(ctx context.Context, sl *Silence) (int64, error)
func (s *Store) DeleteSilence(ctx context.Context, id int64) error
func (s *Store) ListSilences(ctx context.Context) ([]Silence, error)

type Alert struct{ /* 见任务 3 */ }
type AlertFilter struct{ State string; DeviceID int64; Limit int; BeforeID int64 }
func (s *Store) InsertAlert(ctx context.Context, a *Alert) (int64, error)
func (s *Store) ResolveAlert(ctx context.Context, id, resolvedAtMS int64) error
func (s *Store) SetAlertNotified(ctx context.Context, id, atMS int64) error
func (s *Store) AckAlert(ctx context.Context, id int64, by string, atMS int64) error
func (s *Store) GetAlert(ctx context.Context, id int64) (*Alert, error)
func (s *Store) ListFiringAlerts(ctx context.Context) ([]Alert, error)
func (s *Store) ListAlerts(ctx context.Context, f AlertFilter) (items []Alert, nextBeforeID int64, err error)
func (s *Store) RecentProbeOK(ctx context.Context, probeID int64, n int) ([]bool, error)

// hub/notify（第 19 节之外）
const ( EventFired = "fired"; EventResolved = "resolved"; EventRepeat = "repeat"; EventTest = "test"; EventSecurity = "security" )
const Mask = "********"
func Types() []string
func (m Message) Subject() string
func (m Message) Details() string
func (m Message) Text() string
func ValidSeverity(s string) bool
func SeverityAtLeast(sev, min string) bool
func MaskConfig(raw json.RawMessage) json.RawMessage
func MergeMasked(newRaw, oldRaw json.RawMessage) (json.RawMessage, error)
func (d *Dispatcher) Close()
func (d *Dispatcher) Security(title, body string)
func (d *Dispatcher) SealConfig(cfg json.RawMessage) ([]byte, error)
func (d *Dispatcher) OpenConfig(enc []byte) (json.RawMessage, error)

// hub/alert（第 19 节之外）
func (e *Engine) SetReportInterval(d time.Duration)

// hub/alert 包内函数（不导出；第 2 期计划会扩展它们，名字和签名请保持稳定，定义在任务 11）
func effectiveRules(rules []store.AlertRule, dev *store.Device) []store.AlertRule // 选出对一台设备生效的规则
func seedDefaultRules(ctx context.Context, st *store.Store, nowMS int64) error    // 首次启动写入默认规则
func silenced(silences []store.Silence, dev *store.Device, nowMS int64) bool      // 静默判定
```

约定：下文凡是「写入 `路径`：」后面的代码块，都是该文件的**完整内容**（新建或整体覆盖）。

---

### Task 1: 存储——渠道与系统审计

**Files:**
- Create: `hub/store/channels.go`
- Create: `hub/store/system_audit.go`
- Create: `hub/store/p5_helpers_test.go`
- Test: `hub/store/channels_test.go`

**Interfaces:**
- Consumes（计划 3，包 `store`）：
  - `func Open(ctx context.Context, path string, clk clock.Clock) (*Store, error)`、`func (s *Store) Close() error`
  - `func (s *Store) Write(ctx context.Context, fn func(tx *sql.Tx) error) error`（所有写操作都经过它）
  - `func (s *Store) Reader() *sql.DB`（只读连接池）
  - `var ErrNotFound = errors.New("store: not found")`
  - `clock.NewFake(start time.Time) *clock.Fake`（包 `github.com/tsix2019/omniviewplus/internal/clock`）
  - 表 `channels(id, name UNIQUE, type, config_enc BLOB, enabled, min_severity, created_at)`、`alert_rules(…, channel_ids TEXT JSON 数组, …)`、`audit_log(id, at, user_id, username, ip, action, target, detail)` 已由迁移建好。
- Produces：
  - `type Channel struct{ ID int64; Name, Type string; ConfigEnc []byte; Enabled bool; MinSeverity string; CreatedAt int64 }`
  - `var ErrChannelNameTaken = errors.New("store: channel name taken")`
  - `func (s *Store) CreateChannel(ctx context.Context, c *Channel) (int64, error)`（重名返回 `ErrChannelNameTaken`）
  - `func (s *Store) UpdateChannel(ctx context.Context, c *Channel) error`（按 `c.ID` 更新 name、config_enc、enabled、min_severity；不存在返回 `ErrNotFound`，重名返回 `ErrChannelNameTaken`）
  - `func (s *Store) DeleteChannel(ctx context.Context, id int64) error`（同一事务内把该 ID 从所有规则的 `channel_ids` 中摘除；不存在返回 `ErrNotFound`）
  - `func (s *Store) GetChannel(ctx context.Context, id int64) (*Channel, error)`、`func (s *Store) ListChannels(ctx context.Context) ([]Channel, error)`（按 id 升序）
  - `func (s *Store) InsertSystemAudit(ctx context.Context, atMS int64, action, target string, detail any) error`（`username='system'`、`user_id=NULL`、`ip=''`）
  - 测试辅助 `func p5Store(t *testing.T) *Store`（任务 2、3 的测试复用）

说明：`created_at` 等时间戳一律由调用方传入，本计划的 store 方法不读取 `Store` 的任何私有字段。

- [ ] **Step 1: 写失败的测试**

写入 `hub/store/p5_helpers_test.go`：

```go
package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// p5Store opens a fresh database in a temp dir for plan-5 store tests.
func p5Store(t *testing.T) *Store {
	t.Helper()
	clk := clock.NewFake(time.UnixMilli(1_800_000_000_000))
	st, err := Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}
```

写入 `hub/store/channels_test.go`：

```go
package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"testing"
)

func TestChannelCRUD(t *testing.T) {
	st := p5Store(t)
	ctx := context.Background()

	id, err := st.CreateChannel(ctx, &Channel{Name: "ops", Type: "feishu", ConfigEnc: []byte{1, 2, 3}, Enabled: true, MinSeverity: "warning", CreatedAt: 1000})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := st.CreateChannel(ctx, &Channel{Name: "ops", Type: "wecom", ConfigEnc: []byte{9}, Enabled: true, MinSeverity: "info", CreatedAt: 1001}); !errors.Is(err, ErrChannelNameTaken) {
		t.Fatalf("duplicate name: got %v, want ErrChannelNameTaken", err)
	}
	id2, err := st.CreateChannel(ctx, &Channel{Name: "pager", Type: "bark", ConfigEnc: []byte{4}, Enabled: false, MinSeverity: "critical", CreatedAt: 1002})
	if err != nil {
		t.Fatalf("create second: %v", err)
	}

	got, err := st.GetChannel(ctx, id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Name != "ops" || got.Type != "feishu" || !bytes.Equal(got.ConfigEnc, []byte{1, 2, 3}) || !got.Enabled || got.MinSeverity != "warning" || got.CreatedAt != 1000 {
		t.Fatalf("unexpected channel: %+v", got)
	}

	got.Name, got.Enabled, got.MinSeverity, got.ConfigEnc = "ops2", false, "info", []byte{7}
	if err := st.UpdateChannel(ctx, got); err != nil {
		t.Fatalf("update: %v", err)
	}
	if err := st.UpdateChannel(ctx, &Channel{ID: id, Name: "pager", ConfigEnc: []byte{7}, MinSeverity: "info"}); !errors.Is(err, ErrChannelNameTaken) {
		t.Fatalf("rename to taken name: got %v", err)
	}
	if err := st.UpdateChannel(ctx, &Channel{ID: 999, Name: "x", ConfigEnc: []byte{7}, MinSeverity: "info"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update missing: got %v", err)
	}

	list, err := st.ListChannels(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 2 || list[0].ID != id || list[0].Name != "ops2" || list[0].Enabled || list[1].ID != id2 {
		t.Fatalf("unexpected list: %+v", list)
	}

	if err := st.DeleteChannel(ctx, id); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := st.GetChannel(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get deleted: got %v", err)
	}
	if err := st.DeleteChannel(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice: got %v", err)
	}
}

func TestDeleteChannelStripsRuleReferences(t *testing.T) {
	st := p5Store(t)
	ctx := context.Background()
	a, _ := st.CreateChannel(ctx, &Channel{Name: "a", Type: "wecom", ConfigEnc: []byte{1}, Enabled: true, MinSeverity: "info", CreatedAt: 1})
	b, _ := st.CreateChannel(ctx, &Channel{Name: "b", Type: "wecom", ConfigEnc: []byte{1}, Enabled: true, MinSeverity: "info", CreatedAt: 1})
	if a != 1 || b != 2 {
		t.Fatalf("unexpected ids %d %d", a, b)
	}
	err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO alert_rules(name,scope_type,kind,channel_ids,created_at) VALUES
			('r1','global','offline','[1,2]',1), ('r2','global','probe','[1]',1), ('r3','global','metric','[2]',1)`)
		return err
	})
	if err != nil {
		t.Fatalf("seed rules: %v", err)
	}
	if err := st.DeleteChannel(ctx, a); err != nil {
		t.Fatalf("delete: %v", err)
	}
	want := map[string]string{"r1": "[2]", "r2": "[]", "r3": "[2]"}
	rows, err := st.Reader().QueryContext(ctx, `SELECT name, channel_ids FROM alert_rules`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name, ids string
		if err := rows.Scan(&name, &ids); err != nil {
			t.Fatal(err)
		}
		if ids != want[name] {
			t.Errorf("rule %s: channel_ids = %s, want %s", name, ids, want[name])
		}
	}
}

func TestInsertSystemAudit(t *testing.T) {
	st := p5Store(t)
	ctx := context.Background()
	if err := st.InsertSystemAudit(ctx, 5000, "notify.failed", "channels", map[string]any{"title": "x"}); err != nil {
		t.Fatalf("insert: %v", err)
	}
	var at int64
	var userID sql.NullInt64
	var username, ip, action, target, detail string
	err := st.Reader().QueryRowContext(ctx, `SELECT at,user_id,username,ip,action,target,detail FROM audit_log`).
		Scan(&at, &userID, &username, &ip, &action, &target, &detail)
	if err != nil {
		t.Fatal(err)
	}
	if at != 5000 || userID.Valid || username != "system" || ip != "" || action != "notify.failed" || target != "channels" || detail != `{"title":"x"}` {
		t.Fatalf("unexpected row: %d %v %q %q %q %q %q", at, userID, username, ip, action, target, detail)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./hub/store -run 'TestChannelCRUD|TestDeleteChannelStripsRuleReferences|TestInsertSystemAudit' -v`
Expected: FAIL（编译错误：`undefined: Channel`、`undefined: ErrChannelNameTaken`、`st.InsertSystemAudit undefined`）

- [ ] **Step 3: 实现**

写入 `hub/store/channels.go`：

```go
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// Channel is one row of the channels table. ConfigEnc is the sealed JSON config.
type Channel struct {
	ID          int64
	Name        string
	Type        string
	ConfigEnc   []byte
	Enabled     bool
	MinSeverity string
	CreatedAt   int64
}

// ErrChannelNameTaken is returned when a channel name violates the UNIQUE constraint.
var ErrChannelNameTaken = errors.New("store: channel name taken")

func channelNameConflict(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed: channels.name")
}

func (s *Store) CreateChannel(ctx context.Context, c *Channel) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO channels(name,type,config_enc,enabled,min_severity,created_at) VALUES(?,?,?,?,?,?)`,
			c.Name, c.Type, c.ConfigEnc, c.Enabled, c.MinSeverity, c.CreatedAt)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	if channelNameConflict(err) {
		return 0, ErrChannelNameTaken
	}
	return id, err
}

// UpdateChannel updates name, config, enabled and min_severity. The type is immutable.
func (s *Store) UpdateChannel(ctx context.Context, c *Channel) error {
	err := s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`UPDATE channels SET name=?, config_enc=?, enabled=?, min_severity=? WHERE id=?`,
			c.Name, c.ConfigEnc, c.Enabled, c.MinSeverity, c.ID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
	if channelNameConflict(err) {
		return ErrChannelNameTaken
	}
	return err
}

// DeleteChannel removes the channel and strips its id from every rule's channel_ids,
// so that no rule keeps pointing at a channel that no longer exists.
func (s *Store) DeleteChannel(ctx context.Context, id int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM channels WHERE id=?`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		rows, err := tx.QueryContext(ctx, `SELECT id, channel_ids FROM alert_rules WHERE channel_ids <> '[]'`)
		if err != nil {
			return err
		}
		type update struct {
			ruleID int64
			ids    string
		}
		var updates []update
		for rows.Next() {
			var ruleID int64
			var raw string
			if err := rows.Scan(&ruleID, &raw); err != nil {
				rows.Close()
				return err
			}
			var ids []int64
			if err := json.Unmarshal([]byte(raw), &ids); err != nil {
				continue
			}
			kept := make([]int64, 0, len(ids))
			for _, v := range ids {
				if v != id {
					kept = append(kept, v)
				}
			}
			if len(kept) != len(ids) {
				b, _ := json.Marshal(kept)
				updates = append(updates, update{ruleID, string(b)})
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		for _, u := range updates {
			if _, err := tx.ExecContext(ctx, `UPDATE alert_rules SET channel_ids=? WHERE id=?`, u.ids, u.ruleID); err != nil {
				return err
			}
		}
		return nil
	})
}

const channelCols = `id,name,type,config_enc,enabled,min_severity,created_at`

func scanChannel(sc interface{ Scan(dest ...any) error }) (Channel, error) {
	var c Channel
	err := sc.Scan(&c.ID, &c.Name, &c.Type, &c.ConfigEnc, &c.Enabled, &c.MinSeverity, &c.CreatedAt)
	return c, err
}

func (s *Store) GetChannel(ctx context.Context, id int64) (*Channel, error) {
	c, err := scanChannel(s.Reader().QueryRowContext(ctx, `SELECT `+channelCols+` FROM channels WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (s *Store) ListChannels(ctx context.Context) ([]Channel, error) {
	rows, err := s.Reader().QueryContext(ctx, `SELECT `+channelCols+` FROM channels ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Channel
	for rows.Next() {
		c, err := scanChannel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
```

写入 `hub/store/system_audit.go`：

```go
package store

import (
	"context"
	"database/sql"
	"encoding/json"
)

// InsertSystemAudit records an audit entry for an action taken by the hub itself
// (no user, no request). detail must be JSON-serialisable and must not contain secrets.
func (s *Store) InsertSystemAudit(ctx context.Context, atMS int64, action, target string, detail any) error {
	b, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO audit_log(at,user_id,username,ip,action,target,detail) VALUES(?,NULL,'system','',?,?,?)`,
			atMS, action, target, string(b))
		return err
	})
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./hub/store -run 'TestChannelCRUD|TestDeleteChannelStripsRuleReferences|TestInsertSystemAudit' -v`
Expected: PASS（3 个测试）

如果 `TestChannelCRUD` 在「duplicate name」处失败且错误不是 `ErrChannelNameTaken`：打印实际错误文本，确认 `modernc.org/sqlite` 的唯一约束报错里包含 `UNIQUE constraint failed: channels.name`；若 `Store.Write` 改写了错误文本，把 `channelNameConflict` 的匹配串调整为实际文本中稳定的那一段。

- [ ] **Step 5: 提交**

```bash
git add hub/store/channels.go hub/store/system_audit.go hub/store/p5_helpers_test.go hub/store/channels_test.go
git commit -m "feat(store): add channel access methods and system audit entries"
```

---

### Task 2: 存储——告警规则与静默

**Files:**
- Create: `hub/store/alert_rules.go`
- Create: `hub/store/silences.go`
- Test: `hub/store/alert_rules_test.go`
- Test: `hub/store/silences_test.go`

**Interfaces:**
- Consumes：
  - `func (s *Store) Write(ctx context.Context, fn func(tx *sql.Tx) error) error`、`func (s *Store) Reader() *sql.DB`、`var ErrNotFound`
  - 任务 1 的测试辅助 `func p5Store(t *testing.T) *Store`（`hub/store/p5_helpers_test.go`）
  - 表 `alert_rules(id, name, scope_type, scope_value, kind, metric, label DEFAULT '*', op, threshold, recover_threshold NULL, duration_sec, severity, repeat_sec, channel_ids, enabled, created_at)`、`silences(id, scope_type, scope_value, starts_at, ends_at, reason, created_by, created_at)`
- Produces：

```go
type AlertRule struct {
	ID               int64
	Name             string
	ScopeType        string   // global | group | device
	ScopeValue       string   // "" | group name | device id as decimal string
	Kind             string   // offline | metric | probe
	Metric           string   // empty unless Kind == "metric"
	Label            string   // "*" = every label separately
	Op               string   // ">" | "<"
	Threshold        float64
	RecoverThreshold *float64 // nil = same as Threshold
	DurationSec      int
	Severity         string   // info | warning | critical
	RepeatSec        int      // 0 = never repeat
	ChannelIDs       []int64  // empty = all enabled channels; never nil when read back
	Enabled          bool
	CreatedAt        int64
}
func (s *Store) CreateAlertRule(ctx context.Context, r *AlertRule) (int64, error)
func (s *Store) UpdateAlertRule(ctx context.Context, r *AlertRule) error   // 按 r.ID；created_at 不变；不存在返回 ErrNotFound
func (s *Store) DeleteAlertRule(ctx context.Context, id int64) error       // 不存在返回 ErrNotFound
func (s *Store) GetAlertRule(ctx context.Context, id int64) (*AlertRule, error)
func (s *Store) ListAlertRules(ctx context.Context) ([]AlertRule, error)   // 按 id 升序，含禁用的

type Silence struct {
	ID         int64
	ScopeType  string // global | group | device
	ScopeValue string
	StartsAt   int64
	EndsAt     int64
	Reason     string
	CreatedBy  string
	CreatedAt  int64
}
func (s *Store) CreateSilence(ctx context.Context, sl *Silence) (int64, error)
func (s *Store) DeleteSilence(ctx context.Context, id int64) error         // 不存在返回 ErrNotFound
func (s *Store) ListSilences(ctx context.Context) ([]Silence, error)       // 按 id 降序，含已过期的
```

- [ ] **Step 1: 写失败的测试**

写入 `hub/store/alert_rules_test.go`：

```go
package store

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestAlertRuleCRUD(t *testing.T) {
	st := p5Store(t)
	ctx := context.Background()
	rec := 80.0

	r1 := AlertRule{Name: "High CPU usage", ScopeType: "global", Kind: "metric", Metric: "cpu.usage", Label: "", Op: ">",
		Threshold: 90, RecoverThreshold: &rec, DurationSec: 300, Severity: "warning", RepeatSec: 1800,
		ChannelIDs: []int64{3, 5}, Enabled: true, CreatedAt: 1000}
	id1, err := st.CreateAlertRule(ctx, &r1)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	r2 := AlertRule{Name: "Device offline", ScopeType: "group", ScopeValue: "edge", Kind: "offline", Label: "*", Op: ">",
		Threshold: 90, Severity: "critical", Enabled: false, CreatedAt: 1001}
	id2, err := st.CreateAlertRule(ctx, &r2)
	if err != nil {
		t.Fatalf("create second: %v", err)
	}

	got, err := st.GetAlertRule(ctx, id1)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	r1.ID = id1
	if !reflect.DeepEqual(*got, r1) {
		t.Fatalf("round trip mismatch:\n got %+v\nwant %+v", *got, r1)
	}

	got2, _ := st.GetAlertRule(ctx, id2)
	if got2.RecoverThreshold != nil || got2.ChannelIDs == nil || len(got2.ChannelIDs) != 0 || got2.Enabled || got2.ScopeValue != "edge" {
		t.Fatalf("unexpected second rule: %+v", got2)
	}

	got.Threshold, got.RecoverThreshold, got.ChannelIDs, got.Enabled, got.CreatedAt = 95, nil, nil, false, 9999
	if err := st.UpdateAlertRule(ctx, got); err != nil {
		t.Fatalf("update: %v", err)
	}
	after, _ := st.GetAlertRule(ctx, id1)
	if after.Threshold != 95 || after.RecoverThreshold != nil || len(after.ChannelIDs) != 0 || after.Enabled || after.CreatedAt != 1000 {
		t.Fatalf("unexpected after update: %+v", after)
	}
	if err := st.UpdateAlertRule(ctx, &AlertRule{ID: 999, Name: "x", ScopeType: "global", Kind: "offline", Label: "*", Op: ">", Severity: "info"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update missing: got %v", err)
	}

	list, err := st.ListAlertRules(ctx)
	if err != nil || len(list) != 2 || list[0].ID != id1 || list[1].ID != id2 {
		t.Fatalf("list: %v %+v", err, list)
	}

	if err := st.DeleteAlertRule(ctx, id1); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := st.GetAlertRule(ctx, id1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get deleted: got %v", err)
	}
	if err := st.DeleteAlertRule(ctx, id1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice: got %v", err)
	}
}
```

写入 `hub/store/silences_test.go`：

```go
package store

import (
	"context"
	"errors"
	"testing"
)

func TestSilenceCRUD(t *testing.T) {
	st := p5Store(t)
	ctx := context.Background()

	id1, err := st.CreateSilence(ctx, &Silence{ScopeType: "global", StartsAt: 100, EndsAt: 200, Reason: "maintenance", CreatedBy: "alice", CreatedAt: 90})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	id2, err := st.CreateSilence(ctx, &Silence{ScopeType: "device", ScopeValue: "12", StartsAt: 300, EndsAt: 400, CreatedBy: "bob", CreatedAt: 290})
	if err != nil {
		t.Fatalf("create second: %v", err)
	}

	list, err := st.ListSilences(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 2 || list[0].ID != id2 || list[1].ID != id1 {
		t.Fatalf("unexpected order: %+v", list)
	}
	want := Silence{ID: id1, ScopeType: "global", StartsAt: 100, EndsAt: 200, Reason: "maintenance", CreatedBy: "alice", CreatedAt: 90}
	if list[1] != want {
		t.Fatalf("got %+v, want %+v", list[1], want)
	}
	if list[0].ScopeValue != "12" || list[0].Reason != "" {
		t.Fatalf("unexpected second: %+v", list[0])
	}

	if err := st.DeleteSilence(ctx, id1); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := st.DeleteSilence(ctx, id1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice: got %v", err)
	}
	list, _ = st.ListSilences(ctx)
	if len(list) != 1 || list[0].ID != id2 {
		t.Fatalf("unexpected list after delete: %+v", list)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./hub/store -run 'TestAlertRuleCRUD|TestSilenceCRUD' -v`
Expected: FAIL（编译错误：`undefined: AlertRule`、`undefined: Silence`）

- [ ] **Step 3: 实现**

写入 `hub/store/alert_rules.go`：

```go
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// AlertRule is one row of the alert_rules table.
type AlertRule struct {
	ID               int64
	Name             string
	ScopeType        string // global | group | device
	ScopeValue       string // "" | group name | device id as decimal string
	Kind             string // offline | metric | probe
	Metric           string // empty unless Kind == "metric"
	Label            string // "*" = every label separately
	Op               string // ">" | "<"
	Threshold        float64
	RecoverThreshold *float64 // nil = same as Threshold
	DurationSec      int
	Severity         string // info | warning | critical
	RepeatSec        int    // 0 = never repeat
	ChannelIDs       []int64
	Enabled          bool
	CreatedAt        int64
}

const alertRuleCols = `id,name,scope_type,scope_value,kind,metric,label,op,threshold,recover_threshold,` +
	`duration_sec,severity,repeat_sec,channel_ids,enabled,created_at`

func channelIDsJSON(ids []int64) string {
	if len(ids) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(ids)
	return string(b)
}

func scanAlertRule(sc interface{ Scan(dest ...any) error }) (AlertRule, error) {
	var r AlertRule
	var ids string
	err := sc.Scan(&r.ID, &r.Name, &r.ScopeType, &r.ScopeValue, &r.Kind, &r.Metric, &r.Label, &r.Op, &r.Threshold,
		&r.RecoverThreshold, &r.DurationSec, &r.Severity, &r.RepeatSec, &ids, &r.Enabled, &r.CreatedAt)
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal([]byte(ids), &r.ChannelIDs); err != nil {
		return r, err
	}
	if r.ChannelIDs == nil {
		r.ChannelIDs = []int64{}
	}
	return r, nil
}

func (s *Store) CreateAlertRule(ctx context.Context, r *AlertRule) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO alert_rules(name,scope_type,scope_value,kind,metric,label,op,threshold,recover_threshold,
				duration_sec,severity,repeat_sec,channel_ids,enabled,created_at)
			 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			r.Name, r.ScopeType, r.ScopeValue, r.Kind, r.Metric, r.Label, r.Op, r.Threshold, r.RecoverThreshold,
			r.DurationSec, r.Severity, r.RepeatSec, channelIDsJSON(r.ChannelIDs), r.Enabled, r.CreatedAt)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// UpdateAlertRule overwrites every column except id and created_at.
func (s *Store) UpdateAlertRule(ctx context.Context, r *AlertRule) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`UPDATE alert_rules SET name=?,scope_type=?,scope_value=?,kind=?,metric=?,label=?,op=?,threshold=?,
				recover_threshold=?,duration_sec=?,severity=?,repeat_sec=?,channel_ids=?,enabled=? WHERE id=?`,
			r.Name, r.ScopeType, r.ScopeValue, r.Kind, r.Metric, r.Label, r.Op, r.Threshold, r.RecoverThreshold,
			r.DurationSec, r.Severity, r.RepeatSec, channelIDsJSON(r.ChannelIDs), r.Enabled, r.ID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

func (s *Store) DeleteAlertRule(ctx context.Context, id int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM alert_rules WHERE id=?`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

func (s *Store) GetAlertRule(ctx context.Context, id int64) (*AlertRule, error) {
	r, err := scanAlertRule(s.Reader().QueryRowContext(ctx, `SELECT `+alertRuleCols+` FROM alert_rules WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// ListAlertRules returns every rule, enabled or not, ordered by id.
func (s *Store) ListAlertRules(ctx context.Context) ([]AlertRule, error) {
	rows, err := s.Reader().QueryContext(ctx, `SELECT `+alertRuleCols+` FROM alert_rules ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AlertRule
	for rows.Next() {
		r, err := scanAlertRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
```

写入 `hub/store/silences.go`：

```go
package store

import (
	"context"
	"database/sql"
)

// Silence is one row of the silences table.
type Silence struct {
	ID         int64
	ScopeType  string // global | group | device
	ScopeValue string
	StartsAt   int64
	EndsAt     int64
	Reason     string
	CreatedBy  string
	CreatedAt  int64
}

func (s *Store) CreateSilence(ctx context.Context, sl *Silence) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO silences(scope_type,scope_value,starts_at,ends_at,reason,created_by,created_at) VALUES(?,?,?,?,?,?,?)`,
			sl.ScopeType, sl.ScopeValue, sl.StartsAt, sl.EndsAt, sl.Reason, sl.CreatedBy, sl.CreatedAt)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

func (s *Store) DeleteSilence(ctx context.Context, id int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM silences WHERE id=?`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// ListSilences returns every silence, newest first, including expired ones.
func (s *Store) ListSilences(ctx context.Context) ([]Silence, error) {
	rows, err := s.Reader().QueryContext(ctx,
		`SELECT id,scope_type,scope_value,starts_at,ends_at,reason,created_by,created_at FROM silences ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Silence
	for rows.Next() {
		var sl Silence
		if err := rows.Scan(&sl.ID, &sl.ScopeType, &sl.ScopeValue, &sl.StartsAt, &sl.EndsAt, &sl.Reason, &sl.CreatedBy, &sl.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, sl)
	}
	return out, rows.Err()
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./hub/store -run 'TestAlertRuleCRUD|TestSilenceCRUD' -v`
Expected: PASS（2 个测试）

- [ ] **Step 5: 提交**

```bash
git add hub/store/alert_rules.go hub/store/silences.go hub/store/alert_rules_test.go hub/store/silences_test.go
git commit -m "feat(store): add alert rule and silence access methods"
```

---

### Task 3: 存储——告警记录与探测最近结果

**Files:**
- Create: `hub/store/alerts.go`
- Test: `hub/store/alerts_test.go`

**Interfaces:**
- Consumes：
  - `func (s *Store) Write(ctx context.Context, fn func(tx *sql.Tx) error) error`、`func (s *Store) Reader() *sql.DB`、`var ErrNotFound`
  - `func (s *Store) CreateDevice(ctx context.Context, name, group, tokenHash, fingerprint string) (int64, error)`（计划 3；测试里用来满足外键）
  - 任务 1 的测试辅助 `func p5Store(t *testing.T) *Store`
  - 表 `alerts(id, rule_id NULL, device_id → devices ON DELETE CASCADE, key, kind, severity, title, detail, value NULL, fired_at, resolved_at NULL, last_notified_at DEFAULT 0, acked_by DEFAULT '', acked_at NULL)`，唯一索引 `alerts_firing ON alerts(key) WHERE resolved_at IS NULL`；表 `probe_results_raw(probe_id, ts, ok, latency_ms, detail)`
- Produces：

```go
type Alert struct {
	ID             int64
	RuleID         *int64   // nil for probe alerts
	DeviceID       int64
	DeviceName     string   // read-only, joined from devices; "" if the device is gone
	Key            string
	Kind           string   // offline | metric | probe
	Severity       string
	Title          string
	Detail         string
	Value          *float64
	FiredAt        int64
	ResolvedAt     *int64   // nil while firing
	LastNotifiedAt int64    // 0 = no notification was sent yet
	AckedBy        string
	AckedAt        *int64
}
type AlertFilter struct {
	State    string // "firing" | "resolved" | anything else = all
	DeviceID int64  // 0 = all devices
	Limit    int    // must be > 0
	BeforeID int64  // 0 = from the newest
}
func (s *Store) InsertAlert(ctx context.Context, a *Alert) (int64, error)            // 写入 a 的全部列（DeviceName 除外）
func (s *Store) ResolveAlert(ctx context.Context, id, resolvedAtMS int64) error      // 行不存在或已恢复时返回 nil（幂等）
func (s *Store) SetAlertNotified(ctx context.Context, id, atMS int64) error
func (s *Store) AckAlert(ctx context.Context, id int64, by string, atMS int64) error // 不存在返回 ErrNotFound
func (s *Store) GetAlert(ctx context.Context, id int64) (*Alert, error)
func (s *Store) ListFiringAlerts(ctx context.Context) ([]Alert, error)               // resolved_at IS NULL，按 id 升序
func (s *Store) ListAlerts(ctx context.Context, f AlertFilter) (items []Alert, nextBeforeID int64, err error) // id 降序；nextBeforeID=0 表示没有下一页
func (s *Store) RecentProbeOK(ctx context.Context, probeID int64, n int) ([]bool, error) // 最近 n 次结果，最新的在前
```

- [ ] **Step 1: 写失败的测试**

写入 `hub/store/alerts_test.go`：

```go
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"testing"
)

func p5Device(t *testing.T, st *Store, name string) int64 {
	t.Helper()
	id, err := st.CreateDevice(context.Background(), name, "", "hash-"+name, "")
	if err != nil {
		t.Fatalf("create device: %v", err)
	}
	return id
}

func TestAlertLifecycle(t *testing.T) {
	st := p5Store(t)
	ctx := context.Background()
	dev := p5Device(t, st, "web-1")
	ruleID, val := int64(7), 93.5

	a := Alert{RuleID: &ruleID, DeviceID: dev, Key: fmt.Sprintf("rule:7:dev:%d:", dev), Kind: "metric", Severity: "warning",
		Title: "High CPU usage: web-1", Detail: "cpu.usage = 93.5 (threshold > 90 for 300s)", Value: &val, FiredAt: 1000, LastNotifiedAt: 1000}
	id, err := st.InsertAlert(ctx, &a)
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	if _, err := st.InsertAlert(ctx, &a); err == nil {
		t.Fatal("second firing alert with the same key must violate alerts_firing")
	}

	got, err := st.GetAlert(ctx, id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	a.ID, a.DeviceName = id, "web-1"
	if !reflect.DeepEqual(*got, a) {
		t.Fatalf("round trip mismatch:\n got %+v\nwant %+v", *got, a)
	}

	firing, err := st.ListFiringAlerts(ctx)
	if err != nil || len(firing) != 1 || firing[0].ID != id || firing[0].DeviceName != "web-1" {
		t.Fatalf("firing: %v %+v", err, firing)
	}

	if err := st.SetAlertNotified(ctx, id, 2000); err != nil {
		t.Fatalf("notified: %v", err)
	}
	if err := st.AckAlert(ctx, id, "alice", 2500); err != nil {
		t.Fatalf("ack: %v", err)
	}
	if err := st.AckAlert(ctx, 999, "alice", 2500); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ack missing: got %v", err)
	}
	if err := st.ResolveAlert(ctx, id, 3000); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if err := st.ResolveAlert(ctx, id, 4000); err != nil {
		t.Fatalf("resolve twice must be a no-op: %v", err)
	}
	if err := st.ResolveAlert(ctx, 999, 4000); err != nil {
		t.Fatalf("resolve missing must be a no-op: %v", err)
	}

	got, _ = st.GetAlert(ctx, id)
	if got.LastNotifiedAt != 2000 || got.AckedBy != "alice" || got.AckedAt == nil || *got.AckedAt != 2500 || got.ResolvedAt == nil || *got.ResolvedAt != 3000 {
		t.Fatalf("unexpected final alert: %+v", got)
	}
	if firing, _ := st.ListFiringAlerts(ctx); len(firing) != 0 {
		t.Fatalf("still firing: %+v", firing)
	}
	// A resolved row frees the key for a new firing alert.
	if _, err := st.InsertAlert(ctx, &Alert{DeviceID: dev, Key: a.Key, Kind: "metric", Severity: "warning", Title: "t", Detail: "d", FiredAt: 5000}); err != nil {
		t.Fatalf("insert after resolve: %v", err)
	}
	if _, err := st.GetAlert(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get missing: got %v", err)
	}
}

func TestListAlertsFilterAndPaging(t *testing.T) {
	st := p5Store(t)
	ctx := context.Background()
	d1, d2 := p5Device(t, st, "a"), p5Device(t, st, "b")

	var ids []int64
	for i := 0; i < 5; i++ {
		dev := d1
		if i%2 == 1 {
			dev = d2
		}
		id, err := st.InsertAlert(ctx, &Alert{DeviceID: dev, Key: fmt.Sprintf("probe:%d", i), Kind: "probe", Severity: "warning", Title: "t", Detail: "d", FiredAt: int64(1000 + i)})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	_ = st.ResolveAlert(ctx, ids[0], 9000)
	_ = st.ResolveAlert(ctx, ids[1], 9000)

	page1, next, err := st.ListAlerts(ctx, AlertFilter{State: "all", Limit: 2})
	if err != nil || len(page1) != 2 || page1[0].ID != ids[4] || page1[1].ID != ids[3] || next != ids[3] {
		t.Fatalf("page1: %v %+v next=%d", err, page1, next)
	}
	page2, next, _ := st.ListAlerts(ctx, AlertFilter{State: "all", Limit: 2, BeforeID: next})
	if len(page2) != 2 || page2[0].ID != ids[2] || page2[1].ID != ids[1] || next != ids[1] {
		t.Fatalf("page2: %+v next=%d", page2, next)
	}
	page3, next, _ := st.ListAlerts(ctx, AlertFilter{State: "all", Limit: 2, BeforeID: next})
	if len(page3) != 1 || page3[0].ID != ids[0] || next != 0 {
		t.Fatalf("page3: %+v next=%d", page3, next)
	}

	firing, _, _ := st.ListAlerts(ctx, AlertFilter{State: "firing", Limit: 50})
	if len(firing) != 3 {
		t.Fatalf("firing: %+v", firing)
	}
	resolved, _, _ := st.ListAlerts(ctx, AlertFilter{State: "resolved", Limit: 50})
	if len(resolved) != 2 {
		t.Fatalf("resolved: %+v", resolved)
	}
	onD2, _, _ := st.ListAlerts(ctx, AlertFilter{State: "all", DeviceID: d2, Limit: 50})
	if len(onD2) != 2 || onD2[0].DeviceName != "b" {
		t.Fatalf("device filter: %+v", onD2)
	}
}

func TestRecentProbeOK(t *testing.T) {
	st := p5Store(t)
	ctx := context.Background()
	err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO probe_results_raw(probe_id,ts,ok,latency_ms,detail) VALUES
			(1,100,1,5,''), (1,200,0,0,'refused'), (1,300,0,0,'refused'), (2,150,1,3,'')`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := st.RecentProbeOK(ctx, 1, 2)
	if err != nil || !reflect.DeepEqual(got, []bool{false, false}) {
		t.Fatalf("got %v %v", got, err)
	}
	got, _ = st.RecentProbeOK(ctx, 1, 5)
	if !reflect.DeepEqual(got, []bool{false, false, true}) {
		t.Fatalf("got %v", got)
	}
	got, _ = st.RecentProbeOK(ctx, 3, 3)
	if len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./hub/store -run 'TestAlertLifecycle|TestListAlertsFilterAndPaging|TestRecentProbeOK' -v`
Expected: FAIL（编译错误：`undefined: Alert`、`undefined: AlertFilter`、`st.RecentProbeOK undefined`）

- [ ] **Step 3: 实现**

写入 `hub/store/alerts.go`：

```go
package store

import (
	"context"
	"database/sql"
	"errors"
)

// Alert is one row of the alerts table plus the joined device name.
type Alert struct {
	ID             int64
	RuleID         *int64 // nil for probe alerts
	DeviceID       int64
	DeviceName     string // read-only, joined from devices
	Key            string
	Kind           string
	Severity       string
	Title          string
	Detail         string
	Value          *float64
	FiredAt        int64
	ResolvedAt     *int64 // nil while firing
	LastNotifiedAt int64  // 0 = no notification was sent yet
	AckedBy        string
	AckedAt        *int64
}

// AlertFilter selects alerts for ListAlerts.
type AlertFilter struct {
	State    string // "firing" | "resolved" | anything else = all
	DeviceID int64  // 0 = all devices
	Limit    int    // must be > 0
	BeforeID int64  // 0 = from the newest
}

const alertSelect = `SELECT a.id,a.rule_id,a.device_id,COALESCE(d.name,''),a."key",a.kind,a.severity,a.title,a.detail,
	a.value,a.fired_at,a.resolved_at,a.last_notified_at,a.acked_by,a.acked_at
	FROM alerts a LEFT JOIN devices d ON d.id = a.device_id`

func scanAlert(sc interface{ Scan(dest ...any) error }) (Alert, error) {
	var a Alert
	err := sc.Scan(&a.ID, &a.RuleID, &a.DeviceID, &a.DeviceName, &a.Key, &a.Kind, &a.Severity, &a.Title, &a.Detail,
		&a.Value, &a.FiredAt, &a.ResolvedAt, &a.LastNotifiedAt, &a.AckedBy, &a.AckedAt)
	return a, err
}

func (s *Store) queryAlerts(ctx context.Context, query string, args ...any) ([]Alert, error) {
	rows, err := s.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Alert
	for rows.Next() {
		a, err := scanAlert(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) InsertAlert(ctx context.Context, a *Alert) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO alerts(rule_id,device_id,"key",kind,severity,title,detail,value,fired_at,resolved_at,
				last_notified_at,acked_by,acked_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			a.RuleID, a.DeviceID, a.Key, a.Kind, a.Severity, a.Title, a.Detail, a.Value, a.FiredAt, a.ResolvedAt,
			a.LastNotifiedAt, a.AckedBy, a.AckedAt)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// ResolveAlert marks a firing alert as resolved. It is a no-op when the row is
// already resolved or no longer exists (the device was deleted and the row cascaded).
func (s *Store) ResolveAlert(ctx context.Context, id, resolvedAtMS int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE alerts SET resolved_at=? WHERE id=? AND resolved_at IS NULL`, resolvedAtMS, id)
		return err
	})
}

func (s *Store) SetAlertNotified(ctx context.Context, id, atMS int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE alerts SET last_notified_at=? WHERE id=?`, atMS, id)
		return err
	})
}

func (s *Store) AckAlert(ctx context.Context, id int64, by string, atMS int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE alerts SET acked_by=?, acked_at=? WHERE id=?`, by, atMS, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

func (s *Store) GetAlert(ctx context.Context, id int64) (*Alert, error) {
	a, err := scanAlert(s.Reader().QueryRowContext(ctx, alertSelect+` WHERE a.id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *Store) ListFiringAlerts(ctx context.Context) ([]Alert, error) {
	return s.queryAlerts(ctx, alertSelect+` WHERE a.resolved_at IS NULL ORDER BY a.id`)
}

// ListAlerts returns up to f.Limit alerts, newest first. nextBeforeID is the
// BeforeID to pass for the next page, or 0 when there is none.
func (s *Store) ListAlerts(ctx context.Context, f AlertFilter) (items []Alert, nextBeforeID int64, err error) {
	query := alertSelect + ` WHERE 1=1`
	var args []any
	switch f.State {
	case "firing":
		query += ` AND a.resolved_at IS NULL`
	case "resolved":
		query += ` AND a.resolved_at IS NOT NULL`
	}
	if f.DeviceID > 0 {
		query += ` AND a.device_id=?`
		args = append(args, f.DeviceID)
	}
	if f.BeforeID > 0 {
		query += ` AND a.id<?`
		args = append(args, f.BeforeID)
	}
	query += ` ORDER BY a.id DESC LIMIT ?`
	args = append(args, f.Limit+1)
	items, err = s.queryAlerts(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	if len(items) > f.Limit {
		items = items[:f.Limit]
		nextBeforeID = items[f.Limit-1].ID
	}
	return items, nextBeforeID, nil
}

// RecentProbeOK returns the ok flags of the latest n results of a probe, newest first.
func (s *Store) RecentProbeOK(ctx context.Context, probeID int64, n int) ([]bool, error) {
	rows, err := s.Reader().QueryContext(ctx, `SELECT ok FROM probe_results_raw WHERE probe_id=? ORDER BY ts DESC LIMIT ?`, probeID, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []bool
	for rows.Next() {
		var ok bool
		if err := rows.Scan(&ok); err != nil {
			return nil, err
		}
		out = append(out, ok)
	}
	return out, rows.Err()
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./hub/store -run 'TestAlertLifecycle|TestListAlertsFilterAndPaging|TestRecentProbeOK' -v`
Expected: PASS（3 个测试）

然后跑整个包，确认没有与计划 3、4 已有的名字冲突：

Run: `go test ./hub/store`
Expected: `ok  	github.com/tsix2019/omniviewplus/hub/store`

如果出现 `redeclared in this block`（计划 3 或 4 已经定义了同名的类型或函数）：停下来，不要改名绕过；先比对对方的定义，如果语义相同就删除本计划的重复定义并改用对方的，然后在本计划文末「规格澄清」追加一条记录。

- [ ] **Step 5: 提交**

```bash
git add hub/store/alerts.go hub/store/alerts_test.go
git commit -m "feat(store): add alert rows, paging and recent probe results"
```

---

### Task 4: 通知——消息、渠道注册表与公共辅助

**Files:**
- Create: `hub/notify/notify.go`
- Create: `hub/notify/format.go`
- Create: `hub/notify/httpx.go`
- Create: `hub/notify/testutil_test.go`
- Test: `hub/notify/format_test.go`

**Interfaces:**
- Consumes：无（只用标准库）。
- Produces（包 `notify`，`github.com/tsix2019/omniviewplus/hub/notify`）：

```go
// 规格 9.3，一字不改
type Message struct {
	Event    string    // fired | resolved | repeat | test | security
	Severity string
	Title    string
	Body     string    // plain text, may span lines
	Device   string
	URL      string    // link into the panel; empty when public_url is empty
	At       time.Time
}
type Channel interface {
	Type() string
	Validate(config json.RawMessage) error
	Send(ctx context.Context, config json.RawMessage, msg Message) error
}
func Register(c Channel)
func Get(typ string) (Channel, bool)

// 本计划新增
const ( EventFired = "fired"; EventResolved = "resolved"; EventRepeat = "repeat"; EventTest = "test"; EventSecurity = "security" )
func Types() []string                       // 已注册的类型名，升序
func (m Message) Subject() string           // "[CRITICAL] title" / "[RESOLVED] title" / "[WARNING, repeat] title" / "[TEST] title" / "[SECURITY] title"
func (m Message) Details() string           // Body、"Device: …"、"Time: 2006-01-02 15:04:05 UTC"，逐行；不含 URL
func (m Message) Text() string              // Subject + "\n" + Details，URL 非空时再加一行 URL
func ValidSeverity(s string) bool           // info | warning | critical
func SeverityAtLeast(sev, min string) bool

// 包内辅助（后续渠道任务使用）
func severityRank(s string) int                                   // info=1 warning=2 critical=3 其他=0
func truncateBytes(s string, max int) string                      // 按 UTF-8 字节截断到 max 以内，截断时以 "..." 结尾，不切断字符
func decodeConfig(raw json.RawMessage, v any) error               // 严格解码，拒绝未知字段
func validateHTTPURL(field, s string) error                       // 必须是带主机名的 http/https 地址
func encodeJSON(v any) ([]byte, error)                            // 不做 HTML 转义，无结尾换行
func postJSON(ctx context.Context, rawURL string, header http.Header, payload any) (status int, body []byte, err error)
func postBytes(ctx context.Context, rawURL string, header http.Header, body []byte) (status int, respBody []byte, err error)
func checkErrcode(name string, status int, body []byte) error     // 企业微信/钉钉风格 {"errcode":0,"errmsg":"ok"}
```

  - 测试辅助（`hub/notify/testutil_test.go`、`format_test.go`，后续渠道任务的测试复用）：
    - `var sampleMsg Message`（内容见下）与 `const sampleTextJSON`（`sampleMsg.Text()` 的 JSON 字符串转义形式，不含引号）
    - `type captured struct{ Method, Path, RawQuery string; Header http.Header; Body string }`
    - `func captureServer(t *testing.T, status int, reply string) (*httptest.Server, <-chan captured)`
    - `func recv[T any](t *testing.T, ch <-chan T) T`（5 秒内收不到即失败）

安全要点：`http.Client` 返回的错误是 `*url.Error`，其文本里带完整请求地址（含 Telegram 的 bot token、企业微信的 key）。`postBytes` 必须剥掉地址只保留底层原因，否则密钥会进日志、审计和接口响应。

- [ ] **Step 1: 写失败的测试**

写入 `hub/notify/testutil_test.go`：

```go
package notify

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type captured struct {
	Method, Path, RawQuery string
	Header                 http.Header
	Body                   string
}

// captureServer answers every request with the given status and body and
// reports what it received.
func captureServer(t *testing.T, status int, reply string) (*httptest.Server, <-chan captured) {
	t.Helper()
	ch := make(chan captured, 16)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		ch <- captured{Method: r.Method, Path: r.URL.Path, RawQuery: r.URL.RawQuery, Header: r.Header.Clone(), Body: string(b)}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	return srv, ch
}

// recv waits for a value; the timeout only turns a hang into a failure.
func recv[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for value")
		panic("unreachable")
	}
}
```

写入 `hub/notify/format_test.go`：

```go
package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

var sampleMsg = Message{
	Event: EventFired, Severity: "critical", Title: "Device offline: web-1",
	Body: "No report for 95s (threshold 90s)", Device: "web-1",
	URL: "https://mon.example.com/devices/12", At: time.Unix(1800000000, 0),
}

// sampleTextJSON is sampleMsg.Text() as it appears inside a JSON string.
const sampleTextJSON = `[CRITICAL] Device offline: web-1\nNo report for 95s (threshold 90s)\nDevice: web-1\nTime: 2027-01-15 08:00:00 UTC\nhttps://mon.example.com/devices/12`

func TestMessageFormatting(t *testing.T) {
	if got := sampleMsg.Subject(); got != "[CRITICAL] Device offline: web-1" {
		t.Errorf("subject = %q", got)
	}
	if got, want := sampleMsg.Details(), "No report for 95s (threshold 90s)\nDevice: web-1\nTime: 2027-01-15 08:00:00 UTC"; got != want {
		t.Errorf("details = %q", got)
	}
	if got, want := sampleMsg.Text(), strings.ReplaceAll(sampleTextJSON, `\n`, "\n"); got != want {
		t.Errorf("text = %q", got)
	}
	subjects := map[string]string{
		EventResolved: "[RESOLVED] t", EventRepeat: "[WARNING, repeat] t", EventTest: "[TEST] t", EventSecurity: "[SECURITY] t",
	}
	for ev, want := range subjects {
		if got := (Message{Event: ev, Severity: "warning", Title: "t"}).Subject(); got != want {
			t.Errorf("%s subject = %q, want %q", ev, got, want)
		}
	}
	bare := Message{Event: EventTest, Title: "t", At: time.Unix(1800000000, 0)}
	if got := bare.Text(); got != "[TEST] t\nTime: 2027-01-15 08:00:00 UTC" {
		t.Errorf("bare text = %q", got)
	}
}

func TestTruncateBytes(t *testing.T) {
	if got := truncateBytes("hello", 10); got != "hello" {
		t.Errorf("short string changed: %q", got)
	}
	long := strings.Repeat("告警", 100) // 600 bytes
	got := truncateBytes(long, 50)
	if len(got) > 50 || !strings.HasSuffix(got, "...") || !utf8.ValidString(got) {
		t.Errorf("bad truncation: len=%d %q", len(got), got)
	}
}

func TestSeverity(t *testing.T) {
	cases := []struct {
		sev, min string
		want     bool
	}{
		{"info", "info", true}, {"info", "warning", false}, {"warning", "warning", true},
		{"critical", "warning", true}, {"warning", "critical", false}, {"", "info", true}, {"critical", "", true},
	}
	for _, c := range cases {
		if got := SeverityAtLeast(c.sev, c.min); got != c.want {
			t.Errorf("SeverityAtLeast(%q,%q) = %v", c.sev, c.min, got)
		}
	}
	if !ValidSeverity("critical") || ValidSeverity("fatal") || ValidSeverity("") {
		t.Error("ValidSeverity wrong")
	}
}

type stubChannel struct{ typ string }

func (s stubChannel) Type() string { return s.typ }

func (s stubChannel) Validate(json.RawMessage) error { return nil }

func (s stubChannel) Send(context.Context, json.RawMessage, Message) error { return nil }

func TestRegistry(t *testing.T) {
	Register(stubChannel{"zz-stub"})
	c, ok := Get("zz-stub")
	if !ok || c.Type() != "zz-stub" {
		t.Fatal("registered channel not found")
	}
	if _, ok := Get("nope"); ok {
		t.Fatal("unknown type found")
	}
	types := Types()
	if types[len(types)-1] != "zz-stub" {
		t.Fatalf("Types() not sorted or missing stub: %v", types)
	}
}

func TestDecodeConfigAndURL(t *testing.T) {
	var c struct {
		A string `json:"a"`
	}
	if err := decodeConfig(json.RawMessage(`{"a":"x"}`), &c); err != nil || c.A != "x" {
		t.Fatalf("decode: %v %+v", err, c)
	}
	if err := decodeConfig(json.RawMessage(`{"a":"x","b":1}`), &c); err == nil {
		t.Fatal("unknown field accepted")
	}
	for _, bad := range []string{"", "ftp://x/y", "https://", "not a url", "/relative"} {
		if err := validateHTTPURL("webhook", bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if err := validateHTTPURL("webhook", "https://open.feishu.cn/open-apis/bot/v2/hook/x"); err != nil {
		t.Errorf("rejected good url: %v", err)
	}
}

func TestPostJSONAndRedaction(t *testing.T) {
	srv, got := captureServer(t, 200, `{"errcode":0,"errmsg":"ok"}`)
	status, body, err := postJSON(context.Background(), srv.URL+"/x?key=SECRET", http.Header{"X-Test": {"1"}}, map[string]string{"a": "<b>&"})
	if err != nil || status != 200 {
		t.Fatalf("post: %v %d", err, status)
	}
	req := recv(t, got)
	if req.Method != "POST" || req.Body != `{"a":"<b>&"}` || req.Header.Get("Content-Type") != "application/json; charset=utf-8" ||
		req.Header.Get("User-Agent") != "OmniViewPlus" || req.Header.Get("X-Test") != "1" {
		t.Fatalf("unexpected request: %+v", req)
	}
	if err := checkErrcode("wecom", status, body); err != nil {
		t.Fatalf("checkErrcode: %v", err)
	}
	if err := checkErrcode("wecom", 200, []byte(`{"errcode":93000,"errmsg":"invalid webhook url"}`)); err == nil || !strings.Contains(err.Error(), "93000") {
		t.Fatalf("errcode not reported: %v", err)
	}
	if err := checkErrcode("wecom", 502, nil); err == nil {
		t.Fatal("non-200 accepted")
	}

	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()
	_, _, err = postJSON(context.Background(), deadURL+"/bot123:ABC/send?key=SECRET", nil, map[string]string{})
	if err == nil {
		t.Fatal("expected a connection error")
	}
	if strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), "123:ABC") {
		t.Fatalf("error leaks the request URL: %v", err)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./hub/notify -v`
Expected: FAIL（编译错误：`undefined: Message`、`undefined: EventFired`、`undefined: truncateBytes` 等）

- [ ] **Step 3: 实现**

写入 `hub/notify/notify.go`：

```go
// Package notify delivers alert messages to user-configured channels.
package notify

import (
	"context"
	"encoding/json"
	"sort"
	"sync"
	"time"
)

// Message events.
const (
	EventFired    = "fired"
	EventResolved = "resolved"
	EventRepeat   = "repeat"
	EventTest     = "test"
	EventSecurity = "security"
)

// Message is one notification, independent of any channel format.
type Message struct {
	Event    string // fired | resolved | repeat | test | security
	Severity string
	Title    string
	Body     string // plain text, may span lines
	Device   string
	URL      string // link into the panel; empty when public_url is empty
	At       time.Time
}

// Channel is one notification channel type. Implementations are stateless;
// the per-channel settings arrive as the decrypted JSON config.
type Channel interface {
	Type() string
	Validate(config json.RawMessage) error
	Send(ctx context.Context, config json.RawMessage, msg Message) error
}

var (
	regMu    sync.RWMutex
	registry = map[string]Channel{}
)

// Register makes a channel type available. Channel files call it from init().
func Register(c Channel) {
	regMu.Lock()
	registry[c.Type()] = c
	regMu.Unlock()
}

// Get returns the channel implementation for a type name.
func Get(typ string) (Channel, bool) {
	regMu.RLock()
	c, ok := registry[typ]
	regMu.RUnlock()
	return c, ok
}

// Types lists the registered type names in ascending order.
func Types() []string {
	regMu.RLock()
	out := make([]string, 0, len(registry))
	for t := range registry {
		out = append(out, t)
	}
	regMu.RUnlock()
	sort.Strings(out)
	return out
}
```

写入 `hub/notify/format.go`：

```go
package notify

import (
	"strings"
	"unicode/utf8"
)

// Subject is the one-line headline: a bracketed tag followed by the title.
func (m Message) Subject() string {
	var tag string
	switch m.Event {
	case EventResolved:
		tag = "RESOLVED"
	case EventRepeat:
		tag = strings.ToUpper(m.Severity) + ", repeat"
	case EventTest:
		tag = "TEST"
	case EventSecurity:
		tag = "SECURITY"
	default:
		tag = strings.ToUpper(m.Severity)
	}
	return "[" + tag + "] " + m.Title
}

// Details is the body, device and time, one per line, without the URL.
func (m Message) Details() string {
	var b strings.Builder
	if m.Body != "" {
		b.WriteString(m.Body)
		b.WriteByte('\n')
	}
	if m.Device != "" {
		b.WriteString("Device: " + m.Device + "\n")
	}
	b.WriteString("Time: " + m.At.UTC().Format("2006-01-02 15:04:05") + " UTC")
	return b.String()
}

// Text is the full plain-text rendering used by channels without a separate title.
func (m Message) Text() string {
	s := m.Subject() + "\n" + m.Details()
	if m.URL != "" {
		s += "\n" + m.URL
	}
	return s
}

func severityRank(s string) int {
	switch s {
	case "info":
		return 1
	case "warning":
		return 2
	case "critical":
		return 3
	}
	return 0
}

// ValidSeverity reports whether s is info, warning or critical.
func ValidSeverity(s string) bool { return severityRank(s) > 0 }

// SeverityAtLeast reports whether sev passes a channel's min severity.
// An unknown or empty severity counts as info.
func SeverityAtLeast(sev, min string) bool {
	r := severityRank(sev)
	if r == 0 {
		r = 1
	}
	return r >= severityRank(min)
}

// truncateBytes shortens s to at most max bytes of valid UTF-8, ending in "..." when cut.
func truncateBytes(s string, max int) string {
	if len(s) <= max {
		return s
	}
	cut := max - 3
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "..."
}
```

写入 `hub/notify/httpx.go`：

```go
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// httpClient has no timeout of its own: every call carries a context deadline.
var httpClient = &http.Client{}

// decodeConfig decodes a channel config strictly: unknown fields are errors.
func decodeConfig(raw json.RawMessage, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("invalid config: %w", err)
	}
	return nil
}

func validateHTTPURL(field, s string) error {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%s must be an http or https URL", field)
	}
	return nil
}

// encodeJSON marshals without HTML escaping and without a trailing newline.
func encodeJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

func postJSON(ctx context.Context, rawURL string, header http.Header, payload any) (int, []byte, error) {
	body, err := encodeJSON(payload)
	if err != nil {
		return 0, nil, err
	}
	return postBytes(ctx, rawURL, header, body)
}

// postBytes POSTs a JSON body and returns the status and up to 64 KiB of the response.
// Errors never contain the request URL, because channel URLs embed secrets.
func postBytes(ctx context.Context, rawURL string, header http.Header, body []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(body))
	if err != nil {
		return 0, nil, errors.New("invalid request URL")
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("User-Agent", "OmniViewPlus")
	for k, v := range header {
		req.Header[k] = v
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return 0, nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	return resp.StatusCode, respBody, nil
}

// checkErrcode interprets the {"errcode":0,"errmsg":"ok"} convention.
func checkErrcode(name string, status int, body []byte) error {
	if status != http.StatusOK {
		return fmt.Errorf("%s: http %d", name, status)
	}
	var r struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return fmt.Errorf("%s: unexpected response", name)
	}
	if r.ErrCode != 0 {
		return fmt.Errorf("%s: errcode %d: %s", name, r.ErrCode, r.ErrMsg)
	}
	return nil
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./hub/notify -v`
Expected: PASS（`TestMessageFormatting`、`TestTruncateBytes`、`TestSeverity`、`TestRegistry`、`TestDecodeConfigAndURL`、`TestPostJSONAndRedaction`）

- [ ] **Step 5: 提交**

```bash
git add hub/notify/notify.go hub/notify/format.go hub/notify/httpx.go hub/notify/testutil_test.go hub/notify/format_test.go
git commit -m "feat(notify): add message model, channel registry and HTTP helpers"
```

---

### Task 5: 通知——飞书、企业微信、钉钉

**Files:**
- Create: `hub/notify/feishu.go`
- Create: `hub/notify/wecom.go`
- Create: `hub/notify/dingtalk.go`
- Test: `hub/notify/im_test.go`

**Interfaces:**
- Consumes（任务 4，包 `notify`）：
  - `type Message struct{ Event, Severity, Title, Body, Device, URL string; At time.Time }`、`func (m Message) Text() string`
  - `type Channel interface{ Type() string; Validate(config json.RawMessage) error; Send(ctx context.Context, config json.RawMessage, msg Message) error }`
  - `func Register(c Channel)`、`func Get(typ string) (Channel, bool)`
  - `func truncateBytes(s string, max int) string`、`func decodeConfig(raw json.RawMessage, v any) error`、`func validateHTTPURL(field, s string) error`
  - `func postJSON(ctx context.Context, rawURL string, header http.Header, payload any) (status int, body []byte, err error)`、`func checkErrcode(name string, status int, body []byte) error`
  - 测试辅助：`sampleMsg`、`sampleTextJSON`、`captureServer(t, status, reply) (*httptest.Server, <-chan captured)`、`recv(t, ch)`、`type captured struct{ Method, Path, RawQuery string; Header http.Header; Body string }`
- Produces：在 `init()` 中注册的三个渠道类型 `feishu`、`wecom`、`dingtalk`。配置字段：
  - `feishu`：`{"webhook": string, "secret": string（可空）}`
  - `wecom`：`{"webhook": string}`
  - `dingtalk`：`{"webhook": string, "secret": string（可空）}`

请求格式与签名算法见文首「第三方接口依据」表。三者都发纯文本消息（`Message.Text()`）：文本类型在三家都不需要额外的卡片模板，且与机器人的「自定义关键词」安全设置兼容。签名用的时间戳取 `msg.At`（分发器保证它是发送时刻，见任务 9），这样签名可以用固定向量测试。

测试向量（用 Python `hmac`/`hashlib` 独立算出，不是用被测代码生成的）：
- 飞书：`timestamp=1800000000`、`secret="test-secret"` → `sign="6sl7EThOruPMfgQjyzlOwULjAUpMjt7LI8zFW2aOXhM="`
- 钉钉：`timestamp=1800000000000`、`secret="SECtest"` → Base64 为 `ZAd9Sq5C0S2ByQxP/0ho5EcwLyPZrxc5IYmuYxebCjs=`，URL 编码后为 `ZAd9Sq5C0S2ByQxP%2F0ho5EcwLyPZrxc5IYmuYxebCjs%3D`

- [ ] **Step 1: 写失败的测试**

写入 `hub/notify/im_test.go`：

```go
package notify

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func mustChannel(t *testing.T, typ string) Channel {
	t.Helper()
	c, ok := Get(typ)
	if !ok {
		t.Fatalf("channel type %q not registered", typ)
	}
	return c
}

func TestFeishuSend(t *testing.T) {
	ch := mustChannel(t, "feishu")
	srv, got := captureServer(t, 200, `{"code":0,"msg":"success","data":{}}`)

	// Without a secret: no timestamp, no sign.
	cfg := json.RawMessage(`{"webhook":"` + srv.URL + `/open-apis/bot/v2/hook/abc"}`)
	if err := ch.Validate(cfg); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if err := ch.Send(context.Background(), cfg, sampleMsg); err != nil {
		t.Fatalf("send: %v", err)
	}
	req := recv(t, got)
	if req.Method != "POST" || req.Path != "/open-apis/bot/v2/hook/abc" {
		t.Fatalf("unexpected request line: %s %s", req.Method, req.Path)
	}
	if want := `{"msg_type":"text","content":{"text":"` + sampleTextJSON + `"}}`; req.Body != want {
		t.Fatalf("body:\n got %s\nwant %s", req.Body, want)
	}

	// With a secret: timestamp in seconds as a string, sign per the official algorithm.
	cfg = json.RawMessage(`{"webhook":"` + srv.URL + `/open-apis/bot/v2/hook/abc","secret":"test-secret"}`)
	if err := ch.Send(context.Background(), cfg, sampleMsg); err != nil {
		t.Fatalf("send signed: %v", err)
	}
	req = recv(t, got)
	want := `{"timestamp":"1800000000","sign":"6sl7EThOruPMfgQjyzlOwULjAUpMjt7LI8zFW2aOXhM=","msg_type":"text","content":{"text":"` + sampleTextJSON + `"}}`
	if req.Body != want {
		t.Fatalf("signed body:\n got %s\nwant %s", req.Body, want)
	}
}

func TestFeishuErrors(t *testing.T) {
	ch := mustChannel(t, "feishu")
	srv, _ := captureServer(t, 200, `{"code":19021,"msg":"sign match fail or timestamp is not within one hour from current time"}`)
	cfg := json.RawMessage(`{"webhook":"` + srv.URL + `/hook/abc","secret":"wrong"}`)
	err := ch.Send(context.Background(), cfg, sampleMsg)
	if err == nil || !strings.Contains(err.Error(), "19021") {
		t.Fatalf("code 19021 not reported: %v", err)
	}
	srv500, _ := captureServer(t, 500, `oops`)
	if err := ch.Send(context.Background(), json.RawMessage(`{"webhook":"`+srv500.URL+`"}`), sampleMsg); err == nil {
		t.Fatal("http 500 accepted")
	}
	for _, bad := range []string{`{}`, `{"webhook":"ftp://x"}`, `{"webhook":"https://x/y","extra":1}`, `not json`} {
		if err := ch.Validate(json.RawMessage(bad)); err == nil {
			t.Errorf("accepted config %s", bad)
		}
	}
}

func TestWecomSend(t *testing.T) {
	ch := mustChannel(t, "wecom")
	srv, got := captureServer(t, 200, `{"errcode":0,"errmsg":"ok"}`)
	cfg := json.RawMessage(`{"webhook":"` + srv.URL + `/cgi-bin/webhook/send?key=K1"}`)
	if err := ch.Validate(cfg); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if err := ch.Send(context.Background(), cfg, sampleMsg); err != nil {
		t.Fatalf("send: %v", err)
	}
	req := recv(t, got)
	if req.Method != "POST" || req.Path != "/cgi-bin/webhook/send" || req.RawQuery != "key=K1" {
		t.Fatalf("unexpected request line: %s %s?%s", req.Method, req.Path, req.RawQuery)
	}
	if want := `{"msgtype":"text","text":{"content":"` + sampleTextJSON + `"}}`; req.Body != want {
		t.Fatalf("body:\n got %s\nwant %s", req.Body, want)
	}

	// The documented limit for text content is 2048 bytes.
	long := sampleMsg
	long.Body = strings.Repeat("磁盘", 2000)
	if err := ch.Send(context.Background(), cfg, long); err != nil {
		t.Fatalf("send long: %v", err)
	}
	var body struct {
		Text struct {
			Content string `json:"content"`
		} `json:"text"`
	}
	if err := json.Unmarshal([]byte(recv(t, got).Body), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Text.Content) > 2048 || !strings.HasSuffix(body.Text.Content, "...") {
		t.Fatalf("content not truncated: %d bytes", len(body.Text.Content))
	}
}

func TestWecomErrors(t *testing.T) {
	ch := mustChannel(t, "wecom")
	srv, _ := captureServer(t, 200, `{"errcode":93000,"errmsg":"invalid webhook url"}`)
	err := ch.Send(context.Background(), json.RawMessage(`{"webhook":"`+srv.URL+`/send?key=bad"}`), sampleMsg)
	if err == nil || !strings.Contains(err.Error(), "93000") {
		t.Fatalf("errcode not reported: %v", err)
	}
	if err := ch.Validate(json.RawMessage(`{"webhook":""}`)); err == nil {
		t.Error("empty webhook accepted")
	}
	if err := ch.Validate(json.RawMessage(`{"webhook":"https://x/y","secret":"s"}`)); err == nil {
		t.Error("unknown field accepted")
	}
}

func TestDingtalkSend(t *testing.T) {
	ch := mustChannel(t, "dingtalk")
	srv, got := captureServer(t, 200, `{"errcode":0,"errmsg":"ok"}`)

	cfg := json.RawMessage(`{"webhook":"` + srv.URL + `/robot/send?access_token=T1"}`)
	if err := ch.Validate(cfg); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if err := ch.Send(context.Background(), cfg, sampleMsg); err != nil {
		t.Fatalf("send: %v", err)
	}
	req := recv(t, got)
	if req.Method != "POST" || req.Path != "/robot/send" || req.RawQuery != "access_token=T1" {
		t.Fatalf("unexpected request line: %s %s?%s", req.Method, req.Path, req.RawQuery)
	}
	if want := `{"msgtype":"text","text":{"content":"` + sampleTextJSON + `"}}`; req.Body != want {
		t.Fatalf("body:\n got %s\nwant %s", req.Body, want)
	}

	// With a secret: timestamp in milliseconds and the URL-encoded signature are appended.
	cfg = json.RawMessage(`{"webhook":"` + srv.URL + `/robot/send?access_token=T1","secret":"SECtest"}`)
	if err := ch.Send(context.Background(), cfg, sampleMsg); err != nil {
		t.Fatalf("send signed: %v", err)
	}
	req = recv(t, got)
	want := "access_token=T1&sign=ZAd9Sq5C0S2ByQxP%2F0ho5EcwLyPZrxc5IYmuYxebCjs%3D&timestamp=1800000000000"
	if req.RawQuery != want {
		t.Fatalf("signed query:\n got %s\nwant %s", req.RawQuery, want)
	}
}

func TestDingtalkErrors(t *testing.T) {
	ch := mustChannel(t, "dingtalk")
	srv, _ := captureServer(t, 200, `{"errcode":310000,"errmsg":"sign not match"}`)
	err := ch.Send(context.Background(), json.RawMessage(`{"webhook":"`+srv.URL+`/robot/send?access_token=T1","secret":"x"}`), sampleMsg)
	if err == nil || !strings.Contains(err.Error(), "310000") {
		t.Fatalf("errcode not reported: %v", err)
	}
	if err := ch.Validate(json.RawMessage(`{"webhook":"oapi.dingtalk.com/robot/send"}`)); err == nil {
		t.Error("URL without scheme accepted")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./hub/notify -run 'TestFeishu|TestWecom|TestDingtalk' -v`
Expected: FAIL（每个测试报 `channel type "feishu" not registered` 等）

- [ ] **Step 3: 实现**

写入 `hub/notify/feishu.go`：

```go
package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
)

// Feishu custom bot.
// Docs: https://open.feishu.cn/document/client-docs/bot-v3/add-custom-bot
type feishu struct{}

type feishuConfig struct {
	Webhook string `json:"webhook"`
	Secret  string `json:"secret"`
}

type feishuBody struct {
	Timestamp string `json:"timestamp,omitempty"` // seconds, as a string
	Sign      string `json:"sign,omitempty"`
	MsgType   string `json:"msg_type"`
	Content   struct {
		Text string `json:"text"`
	} `json:"content"`
}

func init() { Register(feishu{}) }

func (feishu) Type() string { return "feishu" }

func (feishu) Validate(raw json.RawMessage) error {
	var c feishuConfig
	if err := decodeConfig(raw, &c); err != nil {
		return err
	}
	return validateHTTPURL("webhook", c.Webhook)
}

// feishuSign follows the official algorithm: the key is "<timestamp>\n<secret>"
// and the signed message is empty.
func feishuSign(secret string, timestamp int64) string {
	key := strconv.FormatInt(timestamp, 10) + "\n" + secret
	h := hmac.New(sha256.New, []byte(key))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

func (f feishu) Send(ctx context.Context, raw json.RawMessage, msg Message) error {
	var c feishuConfig
	if err := decodeConfig(raw, &c); err != nil {
		return err
	}
	var body feishuBody
	body.MsgType = "text"
	body.Content.Text = truncateBytes(msg.Text(), 16000) // the request body limit is 20 KB
	if c.Secret != "" {
		ts := msg.At.Unix()
		body.Timestamp = strconv.FormatInt(ts, 10)
		body.Sign = feishuSign(c.Secret, ts)
	}
	status, resp, err := postJSON(ctx, c.Webhook, nil, body)
	if err != nil {
		return fmt.Errorf("feishu: %w", err)
	}
	if status != http.StatusOK {
		return fmt.Errorf("feishu: http %d", status)
	}
	var r struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := json.Unmarshal(resp, &r); err != nil {
		return fmt.Errorf("feishu: unexpected response")
	}
	if r.Code != 0 {
		return fmt.Errorf("feishu: code %d: %s", r.Code, r.Msg)
	}
	return nil
}
```

写入 `hub/notify/wecom.go`：

```go
package notify

import (
	"context"
	"encoding/json"
	"fmt"
)

// WeCom (WeChat Work) group bot.
// Docs: https://developer.work.weixin.qq.com/document/path/91770
type wecom struct{}

type wecomConfig struct {
	Webhook string `json:"webhook"`
}

type wecomBody struct {
	MsgType string `json:"msgtype"`
	Text    struct {
		Content string `json:"content"`
	} `json:"text"`
}

func init() { Register(wecom{}) }

func (wecom) Type() string { return "wecom" }

func (wecom) Validate(raw json.RawMessage) error {
	var c wecomConfig
	if err := decodeConfig(raw, &c); err != nil {
		return err
	}
	return validateHTTPURL("webhook", c.Webhook)
}

func (wecom) Send(ctx context.Context, raw json.RawMessage, msg Message) error {
	var c wecomConfig
	if err := decodeConfig(raw, &c); err != nil {
		return err
	}
	var body wecomBody
	body.MsgType = "text"
	body.Text.Content = truncateBytes(msg.Text(), 2048) // documented limit: 2048 bytes of UTF-8
	status, resp, err := postJSON(ctx, c.Webhook, nil, body)
	if err != nil {
		return fmt.Errorf("wecom: %w", err)
	}
	return checkErrcode("wecom", status, resp)
}
```

写入 `hub/notify/dingtalk.go`：

```go
package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
)

// DingTalk custom robot.
// Docs: https://open.dingtalk.com/document/orgapp/custom-robots-send-group-messages
// and https://open.dingtalk.com/document/robots/customize-robot-security-settings
type dingtalk struct{}

type dingtalkConfig struct {
	Webhook string `json:"webhook"`
	Secret  string `json:"secret"`
}

type dingtalkBody struct {
	MsgType string `json:"msgtype"`
	Text    struct {
		Content string `json:"content"`
	} `json:"text"`
}

func init() { Register(dingtalk{}) }

func (dingtalk) Type() string { return "dingtalk" }

func (dingtalk) Validate(raw json.RawMessage) error {
	var c dingtalkConfig
	if err := decodeConfig(raw, &c); err != nil {
		return err
	}
	return validateHTTPURL("webhook", c.Webhook)
}

// dingtalkSign follows the official algorithm: HMAC-SHA256 keyed with the secret
// over "<timestamp in ms>\n<secret>", then Base64. URL encoding happens when the
// value is added to the query string.
func dingtalkSign(secret string, timestampMS int64) string {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte(strconv.FormatInt(timestampMS, 10) + "\n" + secret))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

func (dingtalk) Send(ctx context.Context, raw json.RawMessage, msg Message) error {
	var c dingtalkConfig
	if err := decodeConfig(raw, &c); err != nil {
		return err
	}
	target := c.Webhook
	if c.Secret != "" {
		u, err := url.Parse(c.Webhook)
		if err != nil {
			return errors.New("dingtalk: invalid webhook")
		}
		ts := msg.At.UnixMilli()
		q := u.Query()
		q.Set("timestamp", strconv.FormatInt(ts, 10))
		q.Set("sign", dingtalkSign(c.Secret, ts))
		u.RawQuery = q.Encode()
		target = u.String()
	}
	var body dingtalkBody
	body.MsgType = "text"
	body.Text.Content = truncateBytes(msg.Text(), 16000)
	status, resp, err := postJSON(ctx, target, nil, body)
	if err != nil {
		return fmt.Errorf("dingtalk: %w", err)
	}
	return checkErrcode("dingtalk", status, resp)
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./hub/notify -run 'TestFeishu|TestWecom|TestDingtalk' -v`
Expected: PASS（6 个测试）

- [ ] **Step 5: 提交**

```bash
git add hub/notify/feishu.go hub/notify/wecom.go hub/notify/dingtalk.go hub/notify/im_test.go
git commit -m "feat(notify): add feishu, wecom and dingtalk channels"
```

---

### Task 6: 通知——Bark、Telegram、ntfy、通用 Webhook

**Files:**
- Create: `hub/notify/bark.go`
- Create: `hub/notify/telegram.go`
- Create: `hub/notify/ntfy.go`
- Create: `hub/notify/webhook.go`
- Test: `hub/notify/push_test.go`

**Interfaces:**
- Consumes（任务 4，包 `notify`）：
  - `type Message struct{ Event, Severity, Title, Body, Device, URL string; At time.Time }`、`func (m Message) Subject() string`、`func (m Message) Details() string`（不含 URL）、`func (m Message) Text() string`
  - 事件常量 `EventFired`、`EventResolved`、`EventRepeat`、`EventTest`、`EventSecurity`
  - `type Channel interface{ … }`、`func Register(c Channel)`、`func Get(typ string) (Channel, bool)`
  - `func truncateBytes(s string, max int) string`、`func decodeConfig(raw json.RawMessage, v any) error`、`func validateHTTPURL(field, s string) error`、`func encodeJSON(v any) ([]byte, error)`
  - `func postJSON(ctx context.Context, rawURL string, header http.Header, payload any) (int, []byte, error)`、`func postBytes(ctx context.Context, rawURL string, header http.Header, body []byte) (int, []byte, error)`
  - 测试辅助：`sampleMsg`、`sampleTextJSON`、`captureServer`、`recv`、`captured`；任务 5 的 `func mustChannel(t *testing.T, typ string) Channel`（`hub/notify/im_test.go`）
- Produces：在 `init()` 中注册的四个渠道类型。配置字段：
  - `bark`：`{"server": string（默认 "https://api.day.app"）, "key": string}`
  - `telegram`：`{"bot_token": string, "chat_id": string, "api_base": string（默认 "https://api.telegram.org"）}`
  - `ntfy`：`{"server": string（默认 "https://ntfy.sh"）, "topic": string, "token": string（可空）}`
  - `webhook`：`{"url": string, "secret": string（可空）}`

通用 Webhook 的请求体是本项目自己定义的格式（接收方按此解析）：

```json
{"event":"fired","severity":"critical","title":"Device offline: web-1","body":"No report for 95s (threshold 90s)","device":"web-1","url":"https://mon.example.com/devices/12","at":1800000000000}
```

配置了 `secret` 时带请求头 `X-OVP-Signature: sha256=<hex>`，值为以 `secret` 为密钥对**请求体原始字节**做 HMAC-SHA256 的十六进制。测试向量（Python 独立算出）：上面这个请求体、`secret="whsec"` → `f4aed40bed397c056cb6a8bc86a81a64a6633fa0d5f9e7a0ae30d4b890a0bf84`。

级别映射：
- Bark `level`：`critical` 级别的 fired/repeat 用 `timeSensitive`，其余用 `active`（不使用会绕过静音的 `critical`，避免半夜被重发吵醒；用户需要时可在 Bark 应用内调整）。
- ntfy `priority`：critical=5、warning=4、其余=3；`resolved` 一律 3。`tags`：fired/repeat 为 `["warning"]`，resolved 为 `["white_check_mark"]`，test 为 `["bell"]`，security 为 `["lock"]`。

- [ ] **Step 1: 写失败的测试**

写入 `hub/notify/push_test.go`：

```go
package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const sampleDetailsJSON = `No report for 95s (threshold 90s)\nDevice: web-1\nTime: 2027-01-15 08:00:00 UTC`

func TestBarkSend(t *testing.T) {
	ch := mustChannel(t, "bark")
	srv, got := captureServer(t, 200, `{"code":200,"message":"success","timestamp":1800000000}`)
	cfg := json.RawMessage(`{"server":"` + srv.URL + `/","key":"K"}`)
	if err := ch.Validate(cfg); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if err := ch.Send(context.Background(), cfg, sampleMsg); err != nil {
		t.Fatalf("send: %v", err)
	}
	req := recv(t, got)
	if req.Method != "POST" || req.Path != "/push" {
		t.Fatalf("unexpected request line: %s %s", req.Method, req.Path)
	}
	want := `{"device_key":"K","title":"[CRITICAL] Device offline: web-1","body":"` + sampleDetailsJSON +
		`","level":"timeSensitive","group":"OmniViewPlus","url":"https://mon.example.com/devices/12"}`
	if req.Body != want {
		t.Fatalf("body:\n got %s\nwant %s", req.Body, want)
	}

	resolved := sampleMsg
	resolved.Event, resolved.URL = EventResolved, ""
	if err := ch.Send(context.Background(), cfg, resolved); err != nil {
		t.Fatal(err)
	}
	want = `{"device_key":"K","title":"[RESOLVED] Device offline: web-1","body":"` + sampleDetailsJSON + `","level":"active","group":"OmniViewPlus"}`
	if b := recv(t, got).Body; b != want {
		t.Fatalf("resolved body:\n got %s\nwant %s", b, want)
	}
}

func TestBarkDefaultsAndErrors(t *testing.T) {
	ch := mustChannel(t, "bark")
	if got := barkEndpoint(barkConfig{Key: "K"}); got != "https://api.day.app/push" {
		t.Errorf("default endpoint = %q", got)
	}
	srv, _ := captureServer(t, 400, `{"code":400,"message":"failed to get device token: failed to get [x] device token from database","timestamp":1}`)
	err := ch.Send(context.Background(), json.RawMessage(`{"server":"`+srv.URL+`","key":"x"}`), sampleMsg)
	if err == nil || !strings.Contains(err.Error(), "400") {
		t.Fatalf("http 400 not reported: %v", err)
	}
	for _, bad := range []string{`{}`, `{"key":""}`, `{"server":"ftp://x","key":"K"}`} {
		if err := ch.Validate(json.RawMessage(bad)); err == nil {
			t.Errorf("accepted config %s", bad)
		}
	}
	if err := ch.Validate(json.RawMessage(`{"key":"K"}`)); err != nil {
		t.Errorf("config without server rejected: %v", err)
	}
}

func TestTelegramSend(t *testing.T) {
	ch := mustChannel(t, "telegram")
	srv, got := captureServer(t, 200, `{"ok":true,"result":{"message_id":1}}`)
	cfg := json.RawMessage(`{"bot_token":"123:ABC","chat_id":"-100123","api_base":"` + srv.URL + `"}`)
	if err := ch.Validate(cfg); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if err := ch.Send(context.Background(), cfg, sampleMsg); err != nil {
		t.Fatalf("send: %v", err)
	}
	req := recv(t, got)
	if req.Method != "POST" || req.Path != "/bot123:ABC/sendMessage" {
		t.Fatalf("unexpected request line: %s %s", req.Method, req.Path)
	}
	want := `{"chat_id":"-100123","text":"` + sampleTextJSON + `","link_preview_options":{"is_disabled":true}}`
	if req.Body != want {
		t.Fatalf("body:\n got %s\nwant %s", req.Body, want)
	}
}

func TestTelegramDefaultsAndErrors(t *testing.T) {
	ch := mustChannel(t, "telegram")
	if got := telegramEndpoint(telegramConfig{BotToken: "123:ABC", ChatID: "1"}); got != "https://api.telegram.org/bot123:ABC/sendMessage" {
		t.Errorf("default endpoint = %q", got)
	}
	srv, _ := captureServer(t, 400, `{"ok":false,"error_code":400,"description":"Bad Request: chat not found"}`)
	err := ch.Send(context.Background(), json.RawMessage(`{"bot_token":"123:ABC","chat_id":"1","api_base":"`+srv.URL+`"}`), sampleMsg)
	if err == nil || !strings.Contains(err.Error(), "chat not found") {
		t.Fatalf("description not reported: %v", err)
	}

	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()
	err = ch.Send(context.Background(), json.RawMessage(`{"bot_token":"123:ABC","chat_id":"1","api_base":"`+deadURL+`"}`), sampleMsg)
	if err == nil || strings.Contains(err.Error(), "123:ABC") {
		t.Fatalf("connection error missing or leaking the bot token: %v", err)
	}
	for _, bad := range []string{`{"chat_id":"1"}`, `{"bot_token":"t"}`, `{"bot_token":"t","chat_id":"1","api_base":"nope"}`} {
		if err := ch.Validate(json.RawMessage(bad)); err == nil {
			t.Errorf("accepted config %s", bad)
		}
	}
}

func TestNtfySend(t *testing.T) {
	ch := mustChannel(t, "ntfy")
	srv, got := captureServer(t, 200, `{"id":"xE73Iyuabi","time":1800000000,"event":"message","topic":"ovp"}`)
	cfg := json.RawMessage(`{"server":"` + srv.URL + `","topic":"ovp","token":"tk_x"}`)
	if err := ch.Validate(cfg); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if err := ch.Send(context.Background(), cfg, sampleMsg); err != nil {
		t.Fatalf("send: %v", err)
	}
	req := recv(t, got)
	if req.Method != "POST" || req.Path != "/" || req.Header.Get("Authorization") != "Bearer tk_x" {
		t.Fatalf("unexpected request: %s %s auth=%q", req.Method, req.Path, req.Header.Get("Authorization"))
	}
	want := `{"topic":"ovp","title":"[CRITICAL] Device offline: web-1","message":"` + sampleDetailsJSON +
		`","priority":5,"tags":["warning"],"click":"https://mon.example.com/devices/12"}`
	if req.Body != want {
		t.Fatalf("body:\n got %s\nwant %s", req.Body, want)
	}

	// No token: no Authorization header. Resolved: default priority and a check mark.
	resolved := sampleMsg
	resolved.Event, resolved.URL = EventResolved, ""
	if err := ch.Send(context.Background(), json.RawMessage(`{"server":"`+srv.URL+`","topic":"ovp"}`), resolved); err != nil {
		t.Fatal(err)
	}
	req = recv(t, got)
	if _, has := req.Header["Authorization"]; has {
		t.Error("Authorization sent without a token")
	}
	want = `{"topic":"ovp","title":"[RESOLVED] Device offline: web-1","message":"` + sampleDetailsJSON + `","priority":3,"tags":["white_check_mark"]}`
	if req.Body != want {
		t.Fatalf("resolved body:\n got %s\nwant %s", req.Body, want)
	}
}

func TestNtfyDefaultsAndErrors(t *testing.T) {
	ch := mustChannel(t, "ntfy")
	if got := ntfyEndpoint(ntfyConfig{Topic: "ovp"}); got != "https://ntfy.sh/" {
		t.Errorf("default endpoint = %q", got)
	}
	srv, _ := captureServer(t, 403, `{"code":40301,"http":403,"error":"forbidden"}`)
	err := ch.Send(context.Background(), json.RawMessage(`{"server":"`+srv.URL+`","topic":"ovp"}`), sampleMsg)
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("http 403 not reported: %v", err)
	}
	for _, bad := range []string{`{}`, `{"topic":"has space"}`, `{"topic":"a/b"}`, `{"topic":"ovp","server":"nope"}`} {
		if err := ch.Validate(json.RawMessage(bad)); err == nil {
			t.Errorf("accepted config %s", bad)
		}
	}
}

func TestWebhookSend(t *testing.T) {
	ch := mustChannel(t, "webhook")
	srv, got := captureServer(t, 204, ``)
	const wantBody = `{"event":"fired","severity":"critical","title":"Device offline: web-1","body":"No report for 95s (threshold 90s)","device":"web-1","url":"https://mon.example.com/devices/12","at":1800000000000}`

	cfg := json.RawMessage(`{"url":"` + srv.URL + `/hook","secret":"whsec"}`)
	if err := ch.Validate(cfg); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if err := ch.Send(context.Background(), cfg, sampleMsg); err != nil {
		t.Fatalf("send: %v", err)
	}
	req := recv(t, got)
	if req.Method != "POST" || req.Path != "/hook" || req.Body != wantBody {
		t.Fatalf("unexpected request: %s %s\n%s", req.Method, req.Path, req.Body)
	}
	if sig := req.Header.Get("X-OVP-Signature"); sig != "sha256=f4aed40bed397c056cb6a8bc86a81a64a6633fa0d5f9e7a0ae30d4b890a0bf84" {
		t.Fatalf("signature = %q", sig)
	}

	if err := ch.Send(context.Background(), json.RawMessage(`{"url":"`+srv.URL+`/hook"}`), sampleMsg); err != nil {
		t.Fatal(err)
	}
	if _, has := recv(t, got).Header["X-Ovp-Signature"]; has {
		t.Error("signature sent without a secret")
	}

	srv500, _ := captureServer(t, 500, `boom`)
	if err := ch.Send(context.Background(), json.RawMessage(`{"url":"`+srv500.URL+`"}`), sampleMsg); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("http 500 not reported: %v", err)
	}
	if err := ch.Validate(json.RawMessage(`{"url":"mailto:x@y"}`)); err == nil {
		t.Error("non-http URL accepted")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./hub/notify -run 'TestBark|TestTelegram|TestNtfy|TestWebhook' -v`
Expected: FAIL（编译错误：`undefined: barkEndpoint`、`undefined: barkConfig`、`undefined: telegramEndpoint`、`undefined: ntfyEndpoint` 等）

- [ ] **Step 3: 实现**

写入 `hub/notify/bark.go`：

```go
package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// Bark (iOS push).
// Docs: https://github.com/Finb/bark-server/blob/master/docs/API_V2.md
type bark struct{}

type barkConfig struct {
	Server string `json:"server"`
	Key    string `json:"key"`
}

type barkBody struct {
	DeviceKey string `json:"device_key"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	Level     string `json:"level"`
	Group     string `json:"group"`
	URL       string `json:"url,omitempty"`
}

func init() { Register(bark{}) }

func (bark) Type() string { return "bark" }

func (bark) Validate(raw json.RawMessage) error {
	var c barkConfig
	if err := decodeConfig(raw, &c); err != nil {
		return err
	}
	if c.Key == "" {
		return errors.New("key is required")
	}
	if c.Server != "" {
		return validateHTTPURL("server", c.Server)
	}
	return nil
}

func barkEndpoint(c barkConfig) string {
	server := c.Server
	if server == "" {
		server = "https://api.day.app"
	}
	return strings.TrimRight(server, "/") + "/push"
}

func (bark) Send(ctx context.Context, raw json.RawMessage, msg Message) error {
	var c barkConfig
	if err := decodeConfig(raw, &c); err != nil {
		return err
	}
	level := "active"
	if msg.Severity == "critical" && (msg.Event == EventFired || msg.Event == EventRepeat) {
		level = "timeSensitive"
	}
	body := barkBody{DeviceKey: c.Key, Title: msg.Subject(), Body: truncateBytes(msg.Details(), 3000), Level: level, Group: "OmniViewPlus", URL: msg.URL}
	status, _, err := postJSON(ctx, barkEndpoint(c), nil, body)
	if err != nil {
		return fmt.Errorf("bark: %w", err)
	}
	if status != http.StatusOK {
		return fmt.Errorf("bark: http %d", status)
	}
	return nil
}
```

写入 `hub/notify/telegram.go`：

```go
package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Telegram bot.
// Docs: https://core.telegram.org/bots/api#sendmessage
type telegram struct{}

type telegramConfig struct {
	BotToken string `json:"bot_token"`
	ChatID   string `json:"chat_id"`
	APIBase  string `json:"api_base"`
}

type telegramBody struct {
	ChatID             string `json:"chat_id"`
	Text               string `json:"text"`
	LinkPreviewOptions struct {
		IsDisabled bool `json:"is_disabled"`
	} `json:"link_preview_options"`
}

func init() { Register(telegram{}) }

func (telegram) Type() string { return "telegram" }

func (telegram) Validate(raw json.RawMessage) error {
	var c telegramConfig
	if err := decodeConfig(raw, &c); err != nil {
		return err
	}
	if c.BotToken == "" {
		return errors.New("bot_token is required")
	}
	if c.ChatID == "" {
		return errors.New("chat_id is required")
	}
	if c.APIBase != "" {
		return validateHTTPURL("api_base", c.APIBase)
	}
	return nil
}

func telegramEndpoint(c telegramConfig) string {
	base := c.APIBase
	if base == "" {
		base = "https://api.telegram.org"
	}
	return strings.TrimRight(base, "/") + "/bot" + c.BotToken + "/sendMessage"
}

func (telegram) Send(ctx context.Context, raw json.RawMessage, msg Message) error {
	var c telegramConfig
	if err := decodeConfig(raw, &c); err != nil {
		return err
	}
	var body telegramBody
	body.ChatID = c.ChatID
	body.Text = truncateBytes(msg.Text(), 4096) // the limit is 4096 characters; bytes are a safe lower bound
	body.LinkPreviewOptions.IsDisabled = true
	status, resp, err := postJSON(ctx, telegramEndpoint(c), nil, body)
	if err != nil {
		return fmt.Errorf("telegram: %w", err)
	}
	var r struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal(resp, &r); err != nil {
		return fmt.Errorf("telegram: http %d", status)
	}
	if !r.OK {
		return fmt.Errorf("telegram: http %d: %s", status, r.Description)
	}
	return nil
}
```

写入 `hub/notify/ntfy.go`：

```go
package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
)

// ntfy, publishing as JSON to the server root.
// Docs: https://docs.ntfy.sh/publish/#publish-as-json
type ntfy struct{}

type ntfyConfig struct {
	Server string `json:"server"`
	Topic  string `json:"topic"`
	Token  string `json:"token"`
}

type ntfyBody struct {
	Topic    string   `json:"topic"`
	Title    string   `json:"title"`
	Message  string   `json:"message"`
	Priority int      `json:"priority"`
	Tags     []string `json:"tags"`
	Click    string   `json:"click,omitempty"`
}

var ntfyTopicRE = regexp.MustCompile(`^[-_A-Za-z0-9]{1,64}$`)

func init() { Register(ntfy{}) }

func (ntfy) Type() string { return "ntfy" }

func (ntfy) Validate(raw json.RawMessage) error {
	var c ntfyConfig
	if err := decodeConfig(raw, &c); err != nil {
		return err
	}
	if !ntfyTopicRE.MatchString(c.Topic) {
		return errors.New("topic must be 1-64 letters, digits, '-' or '_'")
	}
	if c.Server != "" {
		return validateHTTPURL("server", c.Server)
	}
	return nil
}

func ntfyEndpoint(c ntfyConfig) string {
	server := c.Server
	if server == "" {
		server = "https://ntfy.sh"
	}
	return strings.TrimRight(server, "/") + "/"
}

func (ntfy) Send(ctx context.Context, raw json.RawMessage, msg Message) error {
	var c ntfyConfig
	if err := decodeConfig(raw, &c); err != nil {
		return err
	}
	body := ntfyBody{Topic: c.Topic, Title: msg.Subject(), Message: truncateBytes(msg.Details(), 3000), Priority: 3, Tags: []string{"warning"}, Click: msg.URL}
	switch msg.Event {
	case EventResolved:
		body.Tags = []string{"white_check_mark"}
	case EventTest:
		body.Tags = []string{"bell"}
	case EventSecurity:
		body.Tags = []string{"lock"}
	}
	if msg.Event != EventResolved {
		switch msg.Severity {
		case "critical":
			body.Priority = 5
		case "warning":
			body.Priority = 4
		}
	}
	var header http.Header
	if c.Token != "" {
		header = http.Header{"Authorization": {"Bearer " + c.Token}}
	}
	status, _, err := postJSON(ctx, ntfyEndpoint(c), header, body)
	if err != nil {
		return fmt.Errorf("ntfy: %w", err)
	}
	if status < 200 || status > 299 {
		return fmt.Errorf("ntfy: http %d", status)
	}
	return nil
}
```

写入 `hub/notify/webhook.go`：

```go
package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
)

// Generic webhook: OmniViewPlus's own JSON format, optionally signed.
type webhook struct{}

type webhookConfig struct {
	URL    string `json:"url"`
	Secret string `json:"secret"`
}

type webhookBody struct {
	Event    string `json:"event"`
	Severity string `json:"severity"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	Device   string `json:"device"`
	URL      string `json:"url"`
	At       int64  `json:"at"` // Unix milliseconds
}

func init() { Register(webhook{}) }

func (webhook) Type() string { return "webhook" }

func (webhook) Validate(raw json.RawMessage) error {
	var c webhookConfig
	if err := decodeConfig(raw, &c); err != nil {
		return err
	}
	return validateHTTPURL("url", c.URL)
}

func (webhook) Send(ctx context.Context, raw json.RawMessage, msg Message) error {
	var c webhookConfig
	if err := decodeConfig(raw, &c); err != nil {
		return err
	}
	body, err := encodeJSON(webhookBody{Event: msg.Event, Severity: msg.Severity, Title: msg.Title, Body: msg.Body,
		Device: msg.Device, URL: msg.URL, At: msg.At.UnixMilli()})
	if err != nil {
		return err
	}
	var header http.Header
	if c.Secret != "" {
		mac := hmac.New(sha256.New, []byte(c.Secret))
		mac.Write(body)
		header = http.Header{"X-OVP-Signature": {"sha256=" + hex.EncodeToString(mac.Sum(nil))}}
	}
	status, _, err := postBytes(ctx, c.URL, header, body)
	if err != nil {
		return fmt.Errorf("webhook: %w", err)
	}
	if status < 200 || status > 299 {
		return fmt.Errorf("webhook: http %d", status)
	}
	return nil
}
```

说明：`http.Header{"X-OVP-Signature": …}` 直接用字面键写入，`postBytes` 用 `req.Header[k] = v` 原样拷贝，所以线上发出的头名就是 `X-OVP-Signature`（HTTP 头名不区分大小写；Go 服务端收到后会规范化为 `X-Ovp-Signature`，测试里用 `Header.Get` 读取即可）。

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./hub/notify -run 'TestBark|TestTelegram|TestNtfy|TestWebhook' -v`
Expected: PASS（7 个测试）

- [ ] **Step 5: 提交**

```bash
git add hub/notify/bark.go hub/notify/telegram.go hub/notify/ntfy.go hub/notify/webhook.go hub/notify/push_test.go
git commit -m "feat(notify): add bark, telegram, ntfy and generic webhook channels"
```

---

### Task 7: 通知——邮件（SMTP）

**Files:**
- Create: `hub/notify/email.go`
- Test: `hub/notify/email_test.go`

**Interfaces:**
- Consumes（任务 4，包 `notify`）：
  - `type Message struct{ … }`、`func (m Message) Subject() string`、`func (m Message) Text() string`
  - `type Channel interface{ … }`、`func Register(c Channel)`、`func Get(typ string) (Channel, bool)`、`func Types() []string`
  - `func decodeConfig(raw json.RawMessage, v any) error`
  - 测试辅助：`sampleMsg`、`recv`；任务 5 的 `func mustChannel(t *testing.T, typ string) Channel`
- Produces：在 `init()` 中注册的渠道类型 `email`。配置字段：
  `{"host": string, "port": int, "username": string（可空）, "password": string（可空）, "from": string, "to": [string, …], "tls": "starttls" | "tls" | "none"（缺省为 "starttls"）}`

行为要点：
- `tls="tls"`：先 TLS 握手再说 SMTP（常见于 465 端口）；`starttls`：明文连接后必须升级，服务器不支持 `STARTTLS` 时报错，不降级；`none`：全程明文。
- `username` 非空时用 `smtp.PlainAuth`。标准库在连接未加密且对端不是 localhost 时拒绝发送凭据——这是期望的行为，不要绕过。
- 连接用 `net.Dialer.DialContext`，并把 `ctx` 的截止时间设到连接上，保证 10 秒超时对 SMTP 会话生效。
- `from`、`to` 用 `net/mail.ParseAddress` 校验（它拒绝含换行的输入，防止邮件头注入）；标题里的换行替换为空格。
- 正文为 `text/plain; charset=utf-8`，`quoted-printable` 编码；标题用 `mime.QEncoding` 编码（纯 ASCII 时原样）。

- [ ] **Step 1: 写失败的测试**

写入 `hub/notify/email_test.go`：

```go
package notify

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

type smtpCapture struct {
	Auth string
	From string
	To   []string
	Data string
}

// fakeSMTP speaks just enough SMTP for one message and reports what it received.
func fakeSMTP(t *testing.T) (host string, port int, got <-chan smtpCapture) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	ch := make(chan smtpCapture, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		say := func(s string) { fmt.Fprintf(conn, "%s\r\n", s) }
		between := func(s string) string { return s[strings.IndexByte(s, '<')+1 : strings.IndexByte(s, '>')] }
		var c smtpCapture
		say("220 fake ESMTP")
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			switch {
			case strings.HasPrefix(line, "EHLO"):
				say("250-fake")
				say("250 AUTH PLAIN")
			case strings.HasPrefix(line, "AUTH PLAIN "):
				c.Auth = strings.TrimPrefix(line, "AUTH PLAIN ")
				say("235 ok")
			case strings.HasPrefix(line, "MAIL FROM:"):
				c.From = between(line)
				say("250 ok")
			case strings.HasPrefix(line, "RCPT TO:"):
				c.To = append(c.To, between(line))
				say("250 ok")
			case line == "DATA":
				say("354 go ahead")
				var sb strings.Builder
				for {
					l, err := r.ReadString('\n')
					if err != nil {
						return
					}
					if l == ".\r\n" {
						break
					}
					sb.WriteString(l)
				}
				c.Data = sb.String()
				say("250 queued")
			case line == "QUIT":
				say("221 bye")
				ch <- c
				return
			default:
				say("500 unknown command")
			}
		}
	}()
	addr := ln.Addr().(*net.TCPAddr)
	return "127.0.0.1", addr.Port, ch
}

func TestEmailSend(t *testing.T) {
	ch := mustChannel(t, "email")
	host, port, got := fakeSMTP(t)
	cfg := json.RawMessage(`{"host":"` + host + `","port":` + strconv.Itoa(port) +
		`,"username":"user","password":"pass","from":"OmniViewPlus <ovp@example.com>","to":["a@example.com","Bob <b@example.com>"],"tls":"none"}`)
	if err := ch.Validate(cfg); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if err := ch.Send(context.Background(), cfg, sampleMsg); err != nil {
		t.Fatalf("send: %v", err)
	}
	c := recv(t, got)
	if c.Auth != "AHVzZXIAcGFzcw==" { // base64("\x00user\x00pass")
		t.Errorf("auth = %q", c.Auth)
	}
	if c.From != "ovp@example.com" || !reflect.DeepEqual(c.To, []string{"a@example.com", "b@example.com"}) {
		t.Errorf("envelope: from=%q to=%v", c.From, c.To)
	}
	wantData := "From: OmniViewPlus <ovp@example.com>\r\n" +
		"To: a@example.com, Bob <b@example.com>\r\n" +
		"Subject: [CRITICAL] Device offline: web-1\r\n" +
		"Date: Fri, 15 Jan 2027 08:00:00 +0000\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"Content-Transfer-Encoding: quoted-printable\r\n" +
		"\r\n" +
		"[CRITICAL] Device offline: web-1\r\n" +
		"No report for 95s (threshold 90s)\r\n" +
		"Device: web-1\r\n" +
		"Time: 2027-01-15 08:00:00 UTC\r\n" +
		"https://mon.example.com/devices/12\r\n"
	if c.Data != wantData {
		t.Errorf("data:\n got %q\nwant %q", c.Data, wantData)
	}
}

func TestEmailEncodesNonASCII(t *testing.T) {
	msg := sampleMsg
	msg.Title = "磁盘将满: web-1\r\nBcc: evil@example.com"
	raw := string(buildEmail(emailConfig{From: "ovp@example.com", To: []string{"a@example.com"}}, msg))
	head, _, _ := strings.Cut(raw, "\r\n\r\n")
	if strings.Contains(head, "\r\nBcc:") {
		t.Fatalf("header injection through the subject:\n%s", head)
	}
	if !strings.Contains(head, "Subject: =?utf-8?q?") {
		t.Fatalf("subject not Q-encoded:\n%s", head)
	}
}

func TestEmailStartTLSRequired(t *testing.T) {
	ch := mustChannel(t, "email")
	host, port, _ := fakeSMTP(t) // does not offer STARTTLS
	cfg := json.RawMessage(`{"host":"` + host + `","port":` + strconv.Itoa(port) + `,"from":"ovp@example.com","to":["a@example.com"]}`)
	err := ch.Send(context.Background(), cfg, sampleMsg)
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("expected a STARTTLS error, got %v", err)
	}
}

func TestEmailValidate(t *testing.T) {
	ch := mustChannel(t, "email")
	good := `{"host":"smtp.example.com","port":587,"username":"u","password":"p","from":"ovp@example.com","to":["a@example.com"],"tls":"starttls"}`
	if err := ch.Validate(json.RawMessage(good)); err != nil {
		t.Fatalf("good config rejected: %v", err)
	}
	// In order: no host, bad port, bad from, no recipients, header injection, bad tls mode.
	bad := []string{
		`{"port":587,"from":"ovp@example.com","to":["a@example.com"]}`,
		`{"host":"h","port":0,"from":"ovp@example.com","to":["a@example.com"]}`,
		`{"host":"h","port":25,"from":"not an address","to":["a@example.com"]}`,
		`{"host":"h","port":25,"from":"ovp@example.com","to":[]}`,
		`{"host":"h","port":25,"from":"ovp@example.com","to":["a@example.com\r\nBcc: x@example.com"]}`,
		`{"host":"h","port":25,"from":"ovp@example.com","to":["a@example.com"],"tls":"ssl"}`,
	}
	for _, b := range bad {
		if err := ch.Validate(json.RawMessage(b)); err == nil {
			t.Errorf("accepted config %s", b)
		}
	}
}

func TestAllChannelTypesRegistered(t *testing.T) {
	for _, typ := range []string{"bark", "dingtalk", "email", "feishu", "ntfy", "telegram", "webhook", "wecom"} {
		if _, ok := Get(typ); !ok {
			t.Errorf("channel type %q is not registered", typ)
		}
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./hub/notify -run 'TestEmail|TestAllChannelTypesRegistered' -v`
Expected: FAIL（编译错误：`undefined: buildEmail`、`undefined: emailConfig`）

- [ ] **Step 3: 实现**

写入 `hub/notify/email.go`：

```go
package notify

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

// Email over SMTP, using only net/smtp.
type email struct{}

type emailConfig struct {
	Host     string   `json:"host"`
	Port     int      `json:"port"`
	Username string   `json:"username"`
	Password string   `json:"password"`
	From     string   `json:"from"`
	To       []string `json:"to"`
	TLS      string   `json:"tls"` // starttls (default) | tls | none
}

func init() { Register(email{}) }

func (email) Type() string { return "email" }

func parseEmailConfig(raw json.RawMessage) (emailConfig, error) {
	var c emailConfig
	if err := decodeConfig(raw, &c); err != nil {
		return c, err
	}
	if c.TLS == "" {
		c.TLS = "starttls"
	}
	if c.Host == "" || strings.ContainsAny(c.Host, " \r\n") {
		return c, errors.New("host is required")
	}
	if c.Port < 1 || c.Port > 65535 {
		return c, errors.New("port must be between 1 and 65535")
	}
	if _, err := mail.ParseAddress(c.From); err != nil {
		return c, errors.New("from is not a valid address")
	}
	if len(c.To) == 0 {
		return c, errors.New("to needs at least one address")
	}
	for _, to := range c.To {
		if _, err := mail.ParseAddress(to); err != nil {
			return c, fmt.Errorf("to: %q is not a valid address", to)
		}
	}
	switch c.TLS {
	case "starttls", "tls", "none":
	default:
		return c, errors.New("tls must be starttls, tls or none")
	}
	return c, nil
}

func (email) Validate(raw json.RawMessage) error {
	_, err := parseEmailConfig(raw)
	return err
}

// buildEmail renders the RFC 5322 message with CRLF line endings.
func buildEmail(c emailConfig, msg Message) []byte {
	var b bytes.Buffer
	header := func(k, v string) { b.WriteString(k + ": " + v + "\r\n") }
	subject := strings.NewReplacer("\r", " ", "\n", " ").Replace(msg.Subject())
	header("From", c.From)
	header("To", strings.Join(c.To, ", "))
	header("Subject", mime.QEncoding.Encode("utf-8", subject))
	header("Date", msg.At.UTC().Format(time.RFC1123Z))
	header("MIME-Version", "1.0")
	header("Content-Type", "text/plain; charset=utf-8")
	header("Content-Transfer-Encoding", "quoted-printable")
	b.WriteString("\r\n")
	qp := quotedprintable.NewWriter(&b)
	_, _ = qp.Write([]byte(msg.Text()))
	_ = qp.Close()
	b.WriteString("\r\n")
	return b.Bytes()
}

func (email) Send(ctx context.Context, raw json.RawMessage, msg Message) error {
	c, err := parseEmailConfig(raw)
	if err != nil {
		return err
	}
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(c.Host, strconv.Itoa(c.Port)))
	if err != nil {
		return fmt.Errorf("email: connect: %w", err)
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	tlsConfig := &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12}
	if c.TLS == "tls" {
		conn = tls.Client(conn, tlsConfig)
	}
	client, err := smtp.NewClient(conn, c.Host)
	if err != nil {
		return fmt.Errorf("email: greeting: %w", err)
	}
	defer client.Close()
	if c.TLS == "starttls" {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return errors.New("email: server does not offer STARTTLS")
		}
		if err := client.StartTLS(tlsConfig); err != nil {
			return fmt.Errorf("email: starttls: %w", err)
		}
	}
	if c.Username != "" {
		if err := client.Auth(smtp.PlainAuth("", c.Username, c.Password, c.Host)); err != nil {
			return fmt.Errorf("email: auth: %w", err)
		}
	}
	from, _ := mail.ParseAddress(c.From)
	if err := client.Mail(from.Address); err != nil {
		return fmt.Errorf("email: mail from: %w", err)
	}
	for _, to := range c.To {
		addr, _ := mail.ParseAddress(to)
		if err := client.Rcpt(addr.Address); err != nil {
			return fmt.Errorf("email: rcpt to: %w", err)
		}
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("email: data: %w", err)
	}
	if _, err := w.Write(buildEmail(c, msg)); err != nil {
		return fmt.Errorf("email: write: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("email: data end: %w", err)
	}
	return client.Quit()
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./hub/notify -run 'TestEmail|TestAllChannelTypesRegistered' -v`
Expected: PASS（5 个测试）

- [ ] **Step 5: 提交**

```bash
git add hub/notify/email.go hub/notify/email_test.go
git commit -m "feat(notify): add SMTP email channel"
```

---

### Task 8: 通知——密钥掩码与「掩码值表示不修改」

**Files:**
- Create: `hub/notify/mask.go`
- Test: `hub/notify/mask_test.go`

**Interfaces:**
- Consumes：无（只用标准库）。
- Produces（包 `notify`）：

```go
const Mask = "********"
// MaskConfig 返回可以发给前端的配置副本：
//   - 键名为 secret、password、key、bot_token、token 且值为非空字符串的，值替换为 Mask；
//   - 键名为 webhook、url 的，查询串（问号之后）和路径的最后一段各自替换为 Mask，例如
//     "https://open.feishu.cn/open-apis/bot/v2/hook/<token>" → ".../bot/v2/hook/********"，
//     "https://oapi.dingtalk.com/robot/send?access_token=T" → "https://oapi.dingtalk.com/robot/********?********"。
//     没有路径（或路径以 "/" 结尾）时路径不动；没有查询串时不加问号。
// 输入不是 JSON 对象时返回 "{}"。
func MaskConfig(raw json.RawMessage) json.RawMessage
// MergeMasked 把更新请求里的掩码值换回已保存的值：
//   - 密钥类字段的值等于 Mask → 取 oldRaw 中同名字段；oldRaw 中没有 → 返回错误；
//   - webhook/url 的值里含有 Mask → 必须与「已保存值的掩码形式」完全相同，此时取旧值；否则返回错误，
//     要求重新填写完整地址（防止把保存的密钥拼到新的主机或路径上发出去）。
// oldRaw 可以为 nil（新建渠道）。newRaw 不是 JSON 对象时返回错误。
func MergeMasked(newRaw, oldRaw json.RawMessage) (json.RawMessage, error)
```

- [ ] **Step 1: 写失败的测试**

写入 `hub/notify/mask_test.go`：

```go
package notify

import (
	"encoding/json"
	"reflect"
	"testing"
)

func asMap(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("not a JSON object: %s", raw)
	}
	return m
}

func TestMaskConfig(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"feishu: the token is the last path segment", `{"webhook":"https://open.feishu.cn/open-apis/bot/v2/hook/abc-123","secret":"s3"}`,
			`{"webhook":"https://open.feishu.cn/open-apis/bot/v2/hook/********","secret":"********"}`},
		{"wecom", `{"webhook":"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=K1"}`,
			`{"webhook":"https://qyapi.weixin.qq.com/cgi-bin/webhook/********?********"}`},
		{"dingtalk empty secret", `{"webhook":"https://oapi.dingtalk.com/robot/send?access_token=T","secret":""}`,
			`{"webhook":"https://oapi.dingtalk.com/robot/********?********","secret":""}`},
		{"bark", `{"server":"https://api.day.app","key":"K"}`, `{"server":"https://api.day.app","key":"********"}`},
		{"webhook", `{"url":"https://h/p?a=1&b=2","secret":"x"}`, `{"url":"https://h/********?********","secret":"********"}`},
		{"url without a path", `{"url":"http://127.0.0.1:8080"}`, `{"url":"http://127.0.0.1:8080"}`},
		{"url with a root path and a query", `{"url":"https://h/?t=1"}`, `{"url":"https://h/?********"}`},
		{"url ending in a slash", `{"url":"https://h/a/b/"}`, `{"url":"https://h/a/b/"}`},
		{"a question mark inside the query is not a path", `{"url":"https://h/a/b?next=/x/y"}`, `{"url":"https://h/a/********?********"}`},
		{"email", `{"host":"h","port":587,"username":"u","password":"p","from":"f@x","to":["a@x"],"tls":"tls"}`,
			`{"host":"h","port":587,"username":"u","password":"********","from":"f@x","to":["a@x"],"tls":"tls"}`},
		{"telegram", `{"bot_token":"123:ABC","chat_id":"1","api_base":""}`, `{"bot_token":"********","chat_id":"1","api_base":""}`},
		{"ntfy", `{"server":"","topic":"ovp","token":"tk_x"}`, `{"server":"","topic":"ovp","token":"********"}`},
	}
	for _, c := range cases {
		got := asMap(t, MaskConfig(json.RawMessage(c.in)))
		if want := asMap(t, json.RawMessage(c.want)); !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %v\nwant %v", c.name, got, want)
		}
	}
	if got := string(MaskConfig(json.RawMessage(`[1,2]`))); got != `{}` {
		t.Errorf("non-object input: %s", got)
	}
}

func TestMergeMasked(t *testing.T) {
	old := json.RawMessage(`{"webhook":"https://oapi.dingtalk.com/robot/send?access_token=T","secret":"SEC1"}`)

	// Everything masked: nothing changes.
	got, err := MergeMasked(MaskConfig(old), old)
	if err != nil {
		t.Fatalf("merge masked: %v", err)
	}
	if !reflect.DeepEqual(asMap(t, got), asMap(t, old)) {
		t.Fatalf("masked round trip changed the config: %s", got)
	}

	// New values replace old ones.
	got, err = MergeMasked(json.RawMessage(`{"webhook":"https://oapi.dingtalk.com/robot/send?access_token=T2","secret":"SEC2"}`), old)
	if err != nil {
		t.Fatal(err)
	}
	if m := asMap(t, got); m["secret"] != "SEC2" || m["webhook"] != "https://oapi.dingtalk.com/robot/send?access_token=T2" {
		t.Fatalf("new values lost: %s", got)
	}

	// An emptied secret is a real change, not "unchanged".
	got, _ = MergeMasked(json.RawMessage(`{"webhook":"https://oapi.dingtalk.com/robot/********?********","secret":""}`), old)
	if m := asMap(t, got); m["secret"] != "" || m["webhook"] != "https://oapi.dingtalk.com/robot/send?access_token=T" {
		t.Fatalf("unexpected merge: %s", got)
	}

	// A masked value on a different address must not inherit the stored secrets.
	for _, changed := range []string{
		"https://evil.example.com/robot/********?********",  // other host
		"https://oapi.dingtalk.com/other/********?********", // other path
		"https://oapi.dingtalk.com/robot/send?********",     // only the query masked: not the masked form
		"https://oapi.dingtalk.com/robot/********",          // query dropped
	} {
		in, _ := json.Marshal(map[string]string{"webhook": changed, "secret": "********"})
		if _, err := MergeMasked(in, old); err == nil {
			t.Errorf("masked address %q accepted although it is not the masked form of the stored one", changed)
		}
	}
	// A token in the path (feishu) survives a masked round trip and cannot be moved to another host.
	feishu := json.RawMessage(`{"webhook":"https://open.feishu.cn/open-apis/bot/v2/hook/abc-123","secret":""}`)
	got, err = MergeMasked(MaskConfig(feishu), feishu)
	if err != nil || asMap(t, got)["webhook"] != "https://open.feishu.cn/open-apis/bot/v2/hook/abc-123" {
		t.Fatalf("feishu masked round trip: %s, %v", got, err)
	}
	if _, err := MergeMasked(json.RawMessage(`{"webhook":"https://evil.example.com/open-apis/bot/v2/hook/********"}`), feishu); err == nil {
		t.Fatal("masked path token accepted for a changed host")
	}
	// Masked values with nothing stored (new channel) are errors.
	if _, err := MergeMasked(json.RawMessage(`{"bot_token":"********","chat_id":"1"}`), nil); err == nil {
		t.Fatal("masked secret accepted without a stored value")
	}
	if _, err := MergeMasked(json.RawMessage(`{"url":"https://h/********?********"}`), nil); err == nil {
		t.Fatal("masked address accepted without a stored value")
	}
	// Non-string and unrelated fields pass through.
	got, err = MergeMasked(json.RawMessage(`{"host":"h","port":465,"password":"********","to":["a@x"]}`),
		json.RawMessage(`{"host":"old","port":25,"password":"pw","to":["b@x"]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"host": "h", "port": float64(465), "password": "pw", "to": []any{"a@x"}}
	if !reflect.DeepEqual(asMap(t, got), want) {
		t.Fatalf("got %s", got)
	}
	if _, err := MergeMasked(json.RawMessage(`"string"`), nil); err == nil {
		t.Fatal("non-object config accepted")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./hub/notify -run 'TestMaskConfig|TestMergeMasked' -v`
Expected: FAIL（编译错误：`undefined: MaskConfig`、`undefined: MergeMasked`）

- [ ] **Step 3: 实现**

写入 `hub/notify/mask.go`：

```go
package notify

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Mask replaces secret values in API responses. Submitting it back means "unchanged".
const Mask = "********"

var (
	secretKeys = map[string]bool{"secret": true, "password": true, "key": true, "bot_token": true, "token": true}
	urlKeys    = map[string]bool{"webhook": true, "url": true}
)

// maskURL hides the parts of a webhook address that carry credentials: the
// query string and the last path segment (feishu keeps its token there).
// A URL without a path, or whose path ends in "/", keeps its path.
func maskURL(s string) string {
	base, query, hasQuery := strings.Cut(s, "?")
	pathStart := 0
	if i := strings.Index(base, "://"); i >= 0 {
		pathStart = i + len("://")
	}
	if slash := strings.LastIndexByte(base[pathStart:], '/'); slash >= 0 && pathStart+slash+1 < len(base) {
		base = base[:pathStart+slash+1] + Mask
	}
	if !hasQuery {
		return base
	}
	if query != "" {
		query = Mask
	}
	return base + "?" + query
}

// MaskConfig returns a copy of a channel config that is safe to show to users.
func MaskConfig(raw json.RawMessage) json.RawMessage {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return json.RawMessage(`{}`)
	}
	for k, v := range m {
		s, ok := v.(string)
		if !ok || s == "" {
			continue
		}
		switch {
		case secretKeys[k]:
			m[k] = Mask
		case urlKeys[k]:
			m[k] = maskURL(s)
		}
	}
	out, _ := json.Marshal(m)
	return out
}

// MergeMasked resolves masked values in an update against the stored config.
func MergeMasked(newRaw, oldRaw json.RawMessage) (json.RawMessage, error) {
	var nm map[string]any
	if err := json.Unmarshal(newRaw, &nm); err != nil || nm == nil {
		return nil, errors.New("config must be a JSON object")
	}
	om := map[string]any{}
	if len(oldRaw) > 0 {
		_ = json.Unmarshal(oldRaw, &om)
	}
	for k, v := range nm {
		s, ok := v.(string)
		if !ok {
			continue
		}
		old, _ := om[k].(string)
		switch {
		case secretKeys[k] && s == Mask:
			if old == "" {
				return nil, fmt.Errorf("%s: a masked value was submitted but nothing is stored; enter the real value", k)
			}
			nm[k] = old
		case urlKeys[k] && strings.Contains(s, Mask):
			// Only the exact masked form of the stored address means "unchanged".
			if old == "" || maskURL(old) != s {
				return nil, fmt.Errorf("%s: the address changed; enter the full URL, including the masked parts", k)
			}
			nm[k] = old
		}
	}
	return json.Marshal(nm)
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./hub/notify -run 'TestMaskConfig|TestMergeMasked' -v`
Expected: PASS（2 个测试）

- [ ] **Step 5: 提交**

```bash
git add hub/notify/mask.go hub/notify/mask_test.go
git commit -m "feat(notify): mask channel secrets and merge masked updates"
```

---

### Task 9: 通知——分发器（队列、重试、超时、级别过滤、回退）

**Files:**
- Create: `hub/notify/dispatcher.go`
- Create: `hub/notify/worker.go`
- Test: `hub/notify/dispatcher_test.go`

**Interfaces:**
- Consumes：
  - 包 `store`（任务 1）：`type Channel struct{ ID int64; Name, Type string; ConfigEnc []byte; Enabled bool; MinSeverity string; CreatedAt int64 }`、`func (s *Store) CreateChannel(ctx context.Context, c *Channel) (int64, error)`、`func (s *Store) GetChannel(ctx context.Context, id int64) (*Channel, error)`（不存在返回 `store.ErrNotFound`）、`func (s *Store) ListChannels(ctx context.Context) ([]Channel, error)`、`func (s *Store) InsertSystemAudit(ctx context.Context, atMS int64, action, target string, detail any) error`；计划 3 的 `store.Open(ctx, path, clk)`、`(*Store).Close()`、`(*Store).Reader() *sql.DB`
  - 包 `secret`（计划 3）：`func Open(dataDir string, envKey string) (*Box, error)`、`func (b *Box) Seal(plaintext []byte) ([]byte, error)`、`func (b *Box) Unseal(sealed []byte) ([]byte, error)`
  - 包 `clock`（计划 1）：`type Clock interface{ Now() time.Time; NewTicker(d time.Duration) Ticker; After(d time.Duration) <-chan time.Time }`、`func NewFake(start time.Time) *Fake`、`func (f *Fake) Advance(d time.Duration)`
  - 包 `notify`（任务 4）：`Message`、`Channel`、`Register`、`Get`、`SeverityAtLeast(sev, min string) bool`、事件常量；测试辅助 `recv`
- Produces（包 `notify`）：

```go
// 规格第 19 节，一字不改
type Dispatcher struct{ /* … */ }
func NewDispatcher(st *store.Store, box *secret.Box, clk clock.Clock) *Dispatcher
func (d *Dispatcher) Send(channelIDs []int64, msg Message)         // 空切片表示全部启用渠道；不阻塞
func (d *Dispatcher) Test(ctx context.Context, channelID int64) error

// 本计划新增
func (d *Dispatcher) Close()                                        // 停止全部工作协程并等待退出
func (d *Dispatcher) Security(title, body string)                   // 以 security 事件发往全部启用渠道，不受 min_severity 过滤
func (d *Dispatcher) SealConfig(cfg json.RawMessage) ([]byte, error)
func (d *Dispatcher) OpenConfig(enc []byte) (json.RawMessage, error)
```

  - 包内（任务 10 会整体重写 `worker.go`，需要知道这些）：
    - `type job struct{ msg Message; del *delivery; retry bool }`
    - `type worker struct{ d *Dispatcher; id int64; queue chan job }`，方法 `run()`、`deliver(j job) error`
    - `func (d *Dispatcher) finish(del *delivery, channelID int64, err error)`（每个 job 处理完必须调用一次；`del` 可为 nil）
    - `func (d *Dispatcher) sendOnce(ctx context.Context, channelID int64, msg Message, allowDisabled bool) error`
    - Dispatcher 字段：`st *store.Store`、`box *secret.Box`、`clk clock.Clock`、`sendTimeout time.Duration`（默认 10 秒）、`backoff []time.Duration`（默认 2s、8s、30s）、`ctx context.Context`、`workers map[int64]*worker`、`mu sync.Mutex`
    - `const queueSize = 200`、`var errPermanent`、`var errQueueFull`
  - 测试辅助（`hub/notify/dispatcher_test.go`，任务 10 的测试复用）：
    - `type fakeCall struct{ Name string; Msg Message }`
    - `type fakeChannel struct{ … }`（类型名 `"fake"`；配置 `{"name":"x"}`；字段 `fail map[string]int`：该名字还要失败几次，负数表示永远失败；`block map[string]bool`：阻塞到 ctx 结束；`calls chan fakeCall`）
    - `type signalClock struct{ *clock.Fake; afters chan time.Duration }`（每次 `After` 被调用都往 `afters` 发一次时长，测试据此知道「工作协程已经在等了」，再 `Advance`）
    - `type dispEnv struct{ t *testing.T; st *store.Store; d *Dispatcher; clk *signalClock; fake *fakeChannel }`、`func newDispEnv(t *testing.T) *dispEnv`、`func (e *dispEnv) addChannel(name string, enabled bool, minSeverity string) int64`、`func (e *dispEnv) auditCount(action string) int`

设计要点：
- **每渠道一个队列（容量 200）和一个工作协程**，首次用到该渠道时惰性创建；队列满时该渠道记为失败并记日志，不阻塞调用方。
- **重试**：一次发送失败后按 `backoff` 依次等待 2s、8s、30s 再试，共最多 4 次尝试；等待用 `clk.After`。渠道已删除、已禁用、类型未知、配置解不开属于永久失败，不重试。
- **超时**：每次尝试用 `context.WithTimeout(ctx, sendTimeout)`。
- **配置每次发送时现读**（`GetChannel` + `Unseal`），所以修改渠道配置立即生效，不需要通知分发器。
- **级别过滤**：`min_severity` 在 `Send` 里同步判断，被过滤的渠道不算「目标」，也不会成为回退对象；`security` 事件不过滤。
- **回退**：一条消息的全部目标渠道都失败后，写一条 `notify.failed` 审计（`username='system'`），再向「启用、通过级别过滤、但不在目标里」的渠道各发一次（不重试）。回退发送本身失败只记日志。
- **`Message.At`**：为零值时由 `Send` 填为 `clk.Now()`。飞书和钉钉的签名时间戳取自它，所以调用方（告警引擎）必须传「通知产生的时刻」而不是告警触发的时刻。
- `Test` 同步发送一条测试消息并返回结果，不经过队列，也不看渠道是否启用。

- [ ] **Step 1: 写失败的测试**

写入 `hub/notify/dispatcher_test.go`：

```go
package notify

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

type fakeCall struct {
	Name string
	Msg  Message
}

// fakeChannel is the "fake" channel type. Its config is {"name":"x"}; behaviour is scripted per name.
type fakeChannel struct {
	mu    sync.Mutex
	fail  map[string]int  // failures left for a name; negative = always fail
	block map[string]bool // block until the context ends
	calls chan fakeCall
}

func (f *fakeChannel) Type() string { return "fake" }

func (f *fakeChannel) Validate(json.RawMessage) error { return nil }

func (f *fakeChannel) Send(ctx context.Context, cfg json.RawMessage, msg Message) error {
	var c struct {
		Name string `json:"name"`
	}
	_ = json.Unmarshal(cfg, &c)
	f.mu.Lock()
	n := f.fail[c.Name]
	if n > 0 {
		f.fail[c.Name] = n - 1
	}
	block := f.block[c.Name]
	f.mu.Unlock()
	f.calls <- fakeCall{Name: c.Name, Msg: msg}
	if block {
		<-ctx.Done()
		return ctx.Err()
	}
	if n != 0 {
		return errors.New("boom")
	}
	return nil
}

// signalClock reports every After call so tests can advance time only once
// the worker is actually waiting.
type signalClock struct {
	*clock.Fake
	afters chan time.Duration
}

func (c *signalClock) After(d time.Duration) <-chan time.Time {
	ch := c.Fake.After(d)
	c.afters <- d
	return ch
}

type dispEnv struct {
	t    *testing.T
	st   *store.Store
	d    *Dispatcher
	clk  *signalClock
	fake *fakeChannel
}

func newDispEnv(t *testing.T) *dispEnv {
	t.Helper()
	clk := &signalClock{Fake: clock.NewFake(time.UnixMilli(1_800_000_000_000)), afters: make(chan time.Duration, 64)}
	dir := t.TempDir()
	st, err := store.Open(context.Background(), filepath.Join(dir, "ovp.db"), clk)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	box, err := secret.Open(dir, "")
	if err != nil {
		t.Fatalf("open secret box: %v", err)
	}
	fake := &fakeChannel{fail: map[string]int{}, block: map[string]bool{}, calls: make(chan fakeCall, 1000)}
	Register(fake)
	d := NewDispatcher(st, box, clk)
	t.Cleanup(func() {
		d.Close()
		_ = st.Close()
	})
	return &dispEnv{t: t, st: st, d: d, clk: clk, fake: fake}
}

func (e *dispEnv) addChannel(name string, enabled bool, minSeverity string) int64 {
	e.t.Helper()
	enc, err := e.d.SealConfig(json.RawMessage(`{"name":"` + name + `"}`))
	if err != nil {
		e.t.Fatalf("seal: %v", err)
	}
	id, err := e.st.CreateChannel(context.Background(), &store.Channel{Name: name, Type: "fake", ConfigEnc: enc, Enabled: enabled, MinSeverity: minSeverity, CreatedAt: 1})
	if err != nil {
		e.t.Fatalf("create channel: %v", err)
	}
	return id
}

func (e *dispEnv) auditCount(action string) int {
	e.t.Helper()
	var n int
	if err := e.st.Reader().QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action=?`, action).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *dispEnv) hasWorker(id int64) bool {
	e.d.mu.Lock()
	defer e.d.mu.Unlock()
	_, ok := e.d.workers[id]
	return ok
}

func TestSendTargetsAndSeverityFilter(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")
	b := e.addChannel("b", true, "critical")
	c := e.addChannel("c", false, "info")

	// Empty id list = every enabled channel that passes its min severity.
	e.d.Send(nil, Message{Event: EventFired, Severity: "warning", Title: "t1"})
	call := recv(t, e.fake.calls)
	if call.Name != "a" || call.Msg.Title != "t1" {
		t.Fatalf("unexpected call: %+v", call)
	}
	if !call.Msg.At.Equal(e.clk.Now()) {
		t.Errorf("At not stamped: %v", call.Msg.At)
	}
	if !e.hasWorker(a) || e.hasWorker(b) || e.hasWorker(c) {
		t.Fatalf("workers: a=%v b=%v c=%v, want only a", e.hasWorker(a), e.hasWorker(b), e.hasWorker(c))
	}

	// Explicit ids: only those; a disabled one is skipped.
	e.d.Send([]int64{b, c}, Message{Event: EventFired, Severity: "critical", Title: "t2"})
	if call := recv(t, e.fake.calls); call.Name != "b" || call.Msg.Title != "t2" {
		t.Fatalf("unexpected call: %+v", call)
	}
	if e.hasWorker(c) {
		t.Fatal("disabled channel got a worker")
	}
}

func TestSecurityBypassesMinSeverity(t *testing.T) {
	e := newDispEnv(t)
	e.addChannel("a", true, "info")
	e.addChannel("b", true, "critical")
	e.addChannel("c", false, "info")

	e.d.Security("Login locked", "Too many failed logins for admin from 203.0.113.9")
	seen := map[string]Message{}
	for i := 0; i < 2; i++ {
		call := recv(t, e.fake.calls)
		seen[call.Name] = call.Msg
	}
	for _, name := range []string{"a", "b"} {
		m, ok := seen[name]
		if !ok || m.Event != EventSecurity || m.Severity != "critical" || m.Title != "Login locked" {
			t.Fatalf("channel %s: %+v (present=%v)", name, m, ok)
		}
	}
}

func TestRetryBackoff(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")
	e.fake.fail["a"] = 2

	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "t"})
	recv(t, e.fake.calls) // attempt 1 fails
	if d := recv(t, e.clk.afters); d != 2*time.Second {
		t.Fatalf("first backoff = %v", d)
	}
	e.clk.Advance(2 * time.Second)
	recv(t, e.fake.calls) // attempt 2 fails
	if d := recv(t, e.clk.afters); d != 8*time.Second {
		t.Fatalf("second backoff = %v", d)
	}
	e.clk.Advance(8 * time.Second)
	recv(t, e.fake.calls) // attempt 3 succeeds

	e.d.Close()
	if len(e.clk.afters) != 0 || len(e.fake.calls) != 0 {
		t.Fatalf("unexpected extra activity: afters=%d calls=%d", len(e.clk.afters), len(e.fake.calls))
	}
	if n := e.auditCount("notify.failed"); n != 0 {
		t.Fatalf("notify.failed audited %d times for a delivered message", n)
	}
}

func TestFallbackAfterAllAttemptsFail(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")
	b := e.addChannel("b", true, "info")
	e.addChannel("c", false, "info")    // disabled: never a fallback
	e.addChannel("d", true, "critical") // filtered by severity: never a fallback
	e.fake.fail["a"] = -1
	e.fake.fail["b"] = 1

	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "disk"})
	for i, wait := range []time.Duration{2 * time.Second, 8 * time.Second, 30 * time.Second} {
		if call := recv(t, e.fake.calls); call.Name != "a" {
			t.Fatalf("attempt %d went to %q", i+1, call.Name)
		}
		if d := recv(t, e.clk.afters); d != wait {
			t.Fatalf("backoff %d = %v, want %v", i+1, d, wait)
		}
		e.clk.Advance(wait)
	}
	if call := recv(t, e.fake.calls); call.Name != "a" {
		t.Fatalf("attempt 4 went to %q", call.Name)
	}

	// All four attempts failed: one fallback send to b, no retry even though it fails.
	if call := recv(t, e.fake.calls); call.Name != "b" || call.Msg.Title != "disk" {
		t.Fatalf("fallback call: %+v", call)
	}
	var detail string
	if err := e.st.Reader().QueryRow(`SELECT detail FROM audit_log WHERE action='notify.failed' AND username='system'`).Scan(&detail); err != nil {
		t.Fatalf("audit row: %v", err)
	}
	var got struct {
		Title    string  `json:"title"`
		Failed   []int64 `json:"failed_channels"`
		Fallback []int64 `json:"fallback_channels"`
	}
	if err := json.Unmarshal([]byte(detail), &got); err != nil {
		t.Fatal(err)
	}
	if got.Title != "disk" || len(got.Failed) != 1 || got.Failed[0] != a || len(got.Fallback) != 1 || got.Fallback[0] != b {
		t.Fatalf("audit detail: %s", detail)
	}
	e.d.Close()
	if len(e.clk.afters) != 0 || len(e.fake.calls) != 0 {
		t.Fatalf("fallback was retried: afters=%d calls=%d", len(e.clk.afters), len(e.fake.calls))
	}
}

func TestTestSendsSynchronously(t *testing.T) {
	e := newDispEnv(t)
	c := e.addChannel("c", false, "critical") // disabled and strict: Test ignores both

	if err := e.d.Test(context.Background(), c); err != nil {
		t.Fatalf("test send: %v", err)
	}
	call := recv(t, e.fake.calls)
	if call.Name != "c" || call.Msg.Event != EventTest || call.Msg.Title != "Test notification" {
		t.Fatalf("unexpected call: %+v", call)
	}
	e.fake.fail["c"] = 1
	if err := e.d.Test(context.Background(), c); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("channel error not returned: %v", err)
	}
	if err := e.d.Test(context.Background(), 999); err == nil {
		t.Fatal("unknown channel accepted")
	}
}

func TestSendTimeout(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")
	e.fake.block["a"] = true
	e.d.sendTimeout = 20 * time.Millisecond

	err := e.d.Test(context.Background(), a)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v, want deadline exceeded", err)
	}
}

func TestQueueFullCountsAsFailure(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")
	e.fake.block["a"] = true
	e.d.sendTimeout = time.Hour

	msg := Message{Event: EventFired, Severity: "warning", Title: "t"}
	e.d.Send([]int64{a}, msg)
	recv(t, e.fake.calls) // the worker is now stuck inside the first send
	for i := 0; i < queueSize; i++ {
		e.d.Send([]int64{a}, msg)
	}
	if n := e.auditCount("notify.failed"); n != 0 {
		t.Fatalf("audited %d failures while the queue still had room", n)
	}
	e.d.Send([]int64{a}, msg) // queue is full: dropped and audited synchronously
	if n := e.auditCount("notify.failed"); n != 1 {
		t.Fatalf("notify.failed audited %d times, want 1", n)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./hub/notify -run 'TestSendTargets|TestSecurityBypasses|TestRetryBackoff|TestFallback|TestTestSends|TestSendTimeout|TestQueueFull' -v`
Expected: FAIL（编译错误：`undefined: Dispatcher`、`undefined: NewDispatcher`、`undefined: queueSize`）

- [ ] **Step 3: 实现**

写入 `hub/notify/dispatcher.go`：

```go
package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

const queueSize = 200

var (
	errQueueFull = errors.New("queue full")
	errPermanent = errors.New("permanent failure")
)

// Dispatcher fans messages out to channels. Each channel has its own queue and
// worker goroutine, so a slow or failing channel never delays the others.
type Dispatcher struct {
	st  *store.Store
	box *secret.Box
	clk clock.Clock

	sendTimeout time.Duration
	backoff     []time.Duration

	// afterSuppress, when set, is called each time the rate limiter folds a message into the digest.
	afterSuppress func()

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu      sync.Mutex
	workers map[int64]*worker
}

// delivery tracks one message across its target channels so that the fallback
// runs only when every target has failed.
type delivery struct {
	mu       sync.Mutex
	msg      Message
	pending  int
	ok       bool
	tried    []int64
	fallback []int64
}

func NewDispatcher(st *store.Store, box *secret.Box, clk clock.Clock) *Dispatcher {
	ctx, cancel := context.WithCancel(context.Background())
	return &Dispatcher{
		st: st, box: box, clk: clk,
		sendTimeout: 10 * time.Second,
		backoff:     []time.Duration{2 * time.Second, 8 * time.Second, 30 * time.Second},
		ctx:         ctx, cancel: cancel,
		workers: map[int64]*worker{},
	}
}

// Close stops every worker and waits for them. Queued messages are discarded.
func (d *Dispatcher) Close() {
	d.cancel()
	d.wg.Wait()
}

// SealConfig encrypts a channel config for storage.
func (d *Dispatcher) SealConfig(cfg json.RawMessage) ([]byte, error) { return d.box.Seal(cfg) }

// OpenConfig decrypts a stored channel config.
func (d *Dispatcher) OpenConfig(enc []byte) (json.RawMessage, error) { return d.box.Unseal(enc) }

// Send queues msg for the given channels; an empty list means every enabled
// channel. It never blocks on the network.
func (d *Dispatcher) Send(channelIDs []int64, msg Message) {
	if d.ctx.Err() != nil {
		return
	}
	if msg.At.IsZero() {
		msg.At = d.clk.Now()
	}
	all, err := d.st.ListChannels(d.ctx)
	if err != nil {
		slog.Error("notify: list channels failed", "err", err)
		return
	}
	want := make(map[int64]bool, len(channelIDs))
	for _, id := range channelIDs {
		want[id] = true
	}
	var targets []int64
	others := []int64{}
	for _, c := range all {
		if !c.Enabled {
			continue
		}
		if msg.Event != EventSecurity && !SeverityAtLeast(msg.Severity, c.MinSeverity) {
			continue
		}
		if len(want) == 0 || want[c.ID] {
			targets = append(targets, c.ID)
		} else {
			others = append(others, c.ID)
		}
	}
	if len(targets) == 0 {
		return
	}
	del := &delivery{msg: msg, pending: len(targets), fallback: others}
	for _, id := range targets {
		d.enqueue(id, job{msg: msg, del: del, retry: true})
	}
}

// Security sends a security event to every enabled channel, ignoring min severity.
func (d *Dispatcher) Security(title, body string) {
	d.Send(nil, Message{Event: EventSecurity, Severity: "critical", Title: title, Body: body})
}

// Test sends one test message synchronously and returns the channel's verdict.
// It works for disabled channels too, so a channel can be tried before enabling it.
func (d *Dispatcher) Test(ctx context.Context, channelID int64) error {
	msg := Message{Event: EventTest, Severity: "info", Title: "Test notification",
		Body: "This is a test message from OmniViewPlus.", At: d.clk.Now()}
	return d.sendOnce(ctx, channelID, msg, true)
}

func (d *Dispatcher) enqueue(channelID int64, j job) {
	w := d.worker(channelID)
	select {
	case w.queue <- j:
	default:
		d.finish(j.del, channelID, errQueueFull)
	}
}

func (d *Dispatcher) worker(channelID int64) *worker {
	d.mu.Lock()
	defer d.mu.Unlock()
	w, ok := d.workers[channelID]
	if !ok {
		w = &worker{d: d, id: channelID, queue: make(chan job, queueSize)}
		d.workers[channelID] = w
		d.wg.Add(1)
		go func() {
			defer d.wg.Done()
			w.run()
		}()
	}
	return w
}

// finish records the outcome of one job. When every target of a delivery has
// failed it writes an audit entry and sends once to each fallback channel.
func (d *Dispatcher) finish(del *delivery, channelID int64, err error) {
	if err != nil {
		slog.Warn("notify: send failed", "channel", channelID, "err", err)
	}
	if del == nil {
		return
	}
	del.mu.Lock()
	del.pending--
	del.tried = append(del.tried, channelID)
	if err == nil {
		del.ok = true
	}
	failed := del.pending == 0 && !del.ok
	del.mu.Unlock()
	if !failed {
		return
	}
	detail := map[string]any{
		"event": del.msg.Event, "title": del.msg.Title,
		"failed_channels": del.tried, "fallback_channels": del.fallback,
	}
	if err := d.st.InsertSystemAudit(d.ctx, d.clk.Now().UnixMilli(), "notify.failed", "channels", detail); err != nil {
		slog.Error("notify: audit failed", "err", err)
	}
	for _, id := range del.fallback {
		d.enqueue(id, job{msg: del.msg, retry: false})
	}
}

// sendOnce loads the channel fresh, decrypts its config and makes one attempt.
func (d *Dispatcher) sendOnce(ctx context.Context, channelID int64, msg Message, allowDisabled bool) error {
	c, err := d.st.GetChannel(ctx, channelID)
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("%w: channel no longer exists", errPermanent)
	}
	if err != nil {
		return err
	}
	if !c.Enabled && !allowDisabled {
		return fmt.Errorf("%w: channel is disabled", errPermanent)
	}
	impl, ok := Get(c.Type)
	if !ok {
		return fmt.Errorf("%w: unknown channel type %q", errPermanent, c.Type)
	}
	cfg, err := d.box.Unseal(c.ConfigEnc)
	if err != nil {
		return fmt.Errorf("%w: cannot decrypt channel config", errPermanent)
	}
	ctx, cancel := context.WithTimeout(ctx, d.sendTimeout)
	defer cancel()
	return impl.Send(ctx, cfg, msg)
}
```

写入 `hub/notify/worker.go`：

```go
package notify

import "errors"

// job is one message for one channel.
type job struct {
	msg   Message
	del   *delivery // nil for fallback sends
	retry bool
}

// worker owns one channel's queue.
type worker struct {
	d     *Dispatcher
	id    int64
	queue chan job
}

func (w *worker) run() {
	for {
		select {
		case <-w.d.ctx.Done():
			return
		case j := <-w.queue:
			w.d.finish(j.del, w.id, w.deliver(j))
		}
	}
}

// deliver makes the first attempt and, for retryable jobs, up to len(backoff) more.
func (w *worker) deliver(j job) error {
	for attempt := 0; ; attempt++ {
		err := w.d.sendOnce(w.d.ctx, w.id, j.msg, false)
		if err == nil || !j.retry || attempt >= len(w.d.backoff) || errors.Is(err, errPermanent) {
			return err
		}
		select {
		case <-w.d.ctx.Done():
			return err
		case <-w.d.clk.After(w.d.backoff[attempt]):
		}
	}
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./hub/notify -run 'TestSendTargets|TestSecurityBypasses|TestRetryBackoff|TestFallback|TestTestSends|TestSendTimeout|TestQueueFull' -v`
Expected: PASS（7 个测试）

再用竞态检测跑一遍整个包：

Run: `go test -race ./hub/notify`
Expected: `ok  	github.com/tsix2019/omniviewplus/hub/notify`（Windows 上 `-race` 需要 CGO 与 gcc；没有时在 Linux/macOS 或 CI 上跑这一条）

- [ ] **Step 5: 提交**

```bash
git add hub/notify/dispatcher.go hub/notify/worker.go hub/notify/dispatcher_test.go
git commit -m "feat(notify): add dispatcher with per-channel queues, retries and fallback"
```

---

### Task 10: 通知——每渠道限流与「另有 N 条告警」摘要

**Files:**
- Modify: `hub/notify/worker.go`（整体重写）
- Test: `hub/notify/ratelimit_test.go`

**Interfaces:**
- Consumes（任务 9，包 `notify`）：
  - `type job struct{ msg Message; del *delivery; retry bool }`
  - `type Dispatcher struct`，用到的字段：`ctx context.Context`、`clk clock.Clock`、`backoff []time.Duration`、`afterSuppress func()`（非 nil 时，每合并一条消息调用一次；仅测试使用）
  - `func (d *Dispatcher) finish(del *delivery, channelID int64, err error)`（每个 job 处理完必须调用一次）
  - `func (d *Dispatcher) sendOnce(ctx context.Context, channelID int64, msg Message, allowDisabled bool) error`
  - `func severityRank(s string) int`、`var errPermanent`、事件常量 `EventFired`
  - `d.worker()` 用 `&worker{d: d, id: channelID, queue: make(chan job, queueSize)}` 构造工作协程——本任务给 `worker` 新增的字段必须零值可用，不要改构造处。
  - 测试辅助（`hub/notify/dispatcher_test.go`）：`newDispEnv(t) *dispEnv`（字段 `d *Dispatcher`、`clk *signalClock`、`fake *fakeChannel`）、`(*dispEnv).addChannel(name, enabled, minSeverity) int64`、`(*dispEnv).auditCount(action) int`、`signalClock.afters chan time.Duration`、`fakeChannel.calls chan fakeCall`、`recv(t, ch)`
- Produces：`const ratePerMinute = 20`；`worker` 的限流行为（无新的导出名）。

行为定义：
- 每个渠道一个固定窗口：窗口从「上一个窗口结束后的第一条消息」到达时开始，长 1 分钟，窗口内最多实际发送 20 条。
- 超出的消息不发送，只计数（并记住其中最高的级别），对它的 `delivery` 记为成功（它会由摘要送达，不应触发回退）。
- 合并第一条时用 `clk.After(窗口剩余时间)` 设一个定时；定时到（或窗口过期后来了新消息）时开新窗口，并先发一条摘要：标题 `N more alerts`，事件 `fired`，级别为被合并消息中的最高级别。摘要占新窗口的 1 个名额。
- 企业微信和钉钉官方限制都是每分钟 20 条，所以这个数值不能调大。

- [ ] **Step 1: 写失败的测试**

写入 `hub/notify/ratelimit_test.go`：

```go
package notify

import (
	"fmt"
	"testing"
	"time"
)

func TestRateLimitDigest(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")
	suppressed := make(chan struct{}, 100)
	e.d.afterSuppress = func() { suppressed <- struct{}{} }

	for i := 1; i <= 25; i++ {
		sev := "warning"
		if i == 23 {
			sev = "critical"
		}
		e.d.Send([]int64{a}, Message{Event: EventFired, Severity: sev, Title: fmt.Sprintf("alert %d", i)})
	}
	for i := 1; i <= ratePerMinute; i++ {
		if call := recv(t, e.fake.calls); call.Msg.Title != fmt.Sprintf("alert %d", i) {
			t.Fatalf("call %d: %q", i, call.Msg.Title)
		}
	}
	if d := recv(t, e.clk.afters); d != time.Minute {
		t.Fatalf("digest timer = %v, want 1m", d)
	}
	for i := 0; i < 5; i++ {
		recv(t, suppressed)
	}
	if len(e.fake.calls) != 0 {
		t.Fatal("more than 20 messages were sent within one minute")
	}

	e.clk.Advance(time.Minute)
	digest := recv(t, e.fake.calls)
	if digest.Msg.Title != "5 more alerts" || digest.Msg.Event != EventFired || digest.Msg.Severity != "critical" {
		t.Fatalf("unexpected digest: %+v", digest.Msg)
	}
	if !digest.Msg.At.Equal(e.clk.Now()) {
		t.Errorf("digest At = %v", digest.Msg.At)
	}

	// The new window is open again.
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "after"})
	if call := recv(t, e.fake.calls); call.Msg.Title != "after" {
		t.Fatalf("unexpected call: %+v", call.Msg)
	}
	if n := e.auditCount("notify.failed"); n != 0 {
		t.Fatalf("suppressed messages were treated as failures (%d audit rows)", n)
	}
}

func TestRateWindowResetsWithoutDigest(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")

	for round := 0; round < 2; round++ {
		for i := 0; i < ratePerMinute; i++ {
			e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "x"})
		}
		for i := 0; i < ratePerMinute; i++ {
			if call := recv(t, e.fake.calls); call.Msg.Title != "x" {
				t.Fatalf("round %d: unexpected call %+v", round, call.Msg)
			}
		}
		e.clk.Advance(time.Minute)
	}
	e.d.Close()
	if len(e.clk.afters) != 0 || len(e.fake.calls) != 0 {
		t.Fatalf("unexpected digest activity: afters=%d calls=%d", len(e.clk.afters), len(e.fake.calls))
	}
}

func TestRateLimitIsPerChannel(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")
	b := e.addChannel("b", true, "info")

	for i := 0; i < ratePerMinute; i++ {
		e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "x"})
	}
	for i := 0; i < ratePerMinute; i++ {
		recv(t, e.fake.calls)
	}
	// Channel a has used its budget; channel b is unaffected.
	e.d.Send([]int64{b}, Message{Event: EventFired, Severity: "warning", Title: "y"})
	if call := recv(t, e.fake.calls); call.Name != "b" || call.Msg.Title != "y" {
		t.Fatalf("unexpected call: %+v", call)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./hub/notify -run 'TestRateLimit|TestRateWindow' -v`
Expected: FAIL（编译错误：`undefined: ratePerMinute`）

- [ ] **Step 3: 实现**

写入 `hub/notify/worker.go`：

```go
package notify

import (
	"errors"
	"fmt"
	"time"
)

// ratePerMinute is the per-channel send budget. WeCom and DingTalk both cap
// bots at 20 messages per minute, so this must not be raised.
const ratePerMinute = 20

// job is one message for one channel.
type job struct {
	msg   Message
	del   *delivery // nil for fallback and digest sends
	retry bool
}

// worker owns one channel's queue and its rate-limit window.
type worker struct {
	d     *Dispatcher
	id    int64
	queue chan job

	windowStart time.Time
	sent        int              // messages actually sent in the current window
	suppressed  int              // messages folded into the next digest
	maxSeverity string           // highest severity among the suppressed messages
	timer       <-chan time.Time // fires at the end of a window that has suppressed messages
}

func (w *worker) run() {
	for {
		select {
		case <-w.d.ctx.Done():
			return
		case <-w.timer:
			w.roll(w.d.clk.Now())
		case j := <-w.queue:
			now := w.d.clk.Now()
			if now.Sub(w.windowStart) >= time.Minute {
				w.roll(now)
			}
			if w.sent >= ratePerMinute {
				w.suppress(j, now)
				continue
			}
			w.sent++
			w.d.finish(j.del, w.id, w.deliver(j))
		}
	}
}

// roll opens a new window and, if the previous one overflowed, sends the digest first.
func (w *worker) roll(now time.Time) {
	w.windowStart, w.sent, w.timer = now, 0, nil
	if w.suppressed == 0 {
		return
	}
	n, sev := w.suppressed, w.maxSeverity
	w.suppressed, w.maxSeverity = 0, ""
	w.sent = 1
	digest := Message{
		Event: EventFired, Severity: sev, Title: fmt.Sprintf("%d more alerts", n),
		Body: fmt.Sprintf("This channel is limited to %d notifications per minute. %d notifications were merged into this summary; open the panel for details.", ratePerMinute, n),
		At:   now,
	}
	w.d.finish(nil, w.id, w.deliver(job{msg: digest, retry: true}))
}

// suppress folds a message into the pending digest. The message counts as
// delivered: it must not trigger the fallback.
func (w *worker) suppress(j job, now time.Time) {
	w.suppressed++
	if severityRank(j.msg.Severity) > severityRank(w.maxSeverity) {
		w.maxSeverity = j.msg.Severity
	}
	if w.timer == nil {
		w.timer = w.d.clk.After(w.windowStart.Add(time.Minute).Sub(now))
	}
	w.d.finish(j.del, w.id, nil)
	if w.d.afterSuppress != nil {
		w.d.afterSuppress()
	}
}

// deliver makes the first attempt and, for retryable jobs, up to len(backoff) more.
func (w *worker) deliver(j job) error {
	for attempt := 0; ; attempt++ {
		err := w.d.sendOnce(w.d.ctx, w.id, j.msg, false)
		if err == nil || !j.retry || attempt >= len(w.d.backoff) || errors.Is(err, errPermanent) {
			return err
		}
		select {
		case <-w.d.ctx.Done():
			return err
		case <-w.d.clk.After(w.d.backoff[attempt]):
		}
	}
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./hub/notify -v`
Expected: PASS（本任务 3 个新测试，加上任务 4–9 的全部测试）

- [ ] **Step 5: 提交**

```bash
git add hub/notify/worker.go hub/notify/ratelimit_test.go
git commit -m "feat(notify): rate-limit each channel and merge overflow into a digest"
```

---

### Task 11: 告警——规则生效、静默匹配与默认规则

**Files:**
- Create: `hub/alert/resolve.go`
- Create: `hub/alert/defaults.go`
- Test: `hub/alert/resolve_test.go`

**Interfaces:**
- Consumes：
  - 包 `store`（计划 3）：`type Device struct{ ID int64; Name, Group, Note string; …; LastSeen int64; … }`、`func Open(ctx, path, clk) (*Store, error)`、`func (s *Store) GetSetting(ctx context.Context, key string) (string, bool, error)`、`func (s *Store) SetSetting(ctx context.Context, key, value string) error`
  - 包 `store`（任务 2）：`type AlertRule struct{ ID int64; Name, ScopeType, ScopeValue, Kind, Metric, Label, Op string; Threshold float64; RecoverThreshold *float64; DurationSec int; Severity string; RepeatSec int; ChannelIDs []int64; Enabled bool; CreatedAt int64 }`、`func (s *Store) CreateAlertRule(ctx context.Context, r *AlertRule) (int64, error)`、`func (s *Store) ListAlertRules(ctx context.Context) ([]AlertRule, error)`、`type Silence struct{ ID int64; ScopeType, ScopeValue string; StartsAt, EndsAt int64; Reason, CreatedBy string; CreatedAt int64 }`
- Produces（包 `alert`，`github.com/tsix2019/omniviewplus/hub/alert`，均为包内函数）：

```go
// effectiveRules 对一台设备返回生效的规则：对每个 (kind, metric)，取最具体的作用域层级
// （device > group > global）上的**全部**启用规则，更低层级的同 (kind, metric) 规则被完全覆盖。
// 返回的是一个扁平切片（同一 (kind, metric) 可以有多条，各自独立求值），按 id 升序。
func effectiveRules(rules []store.AlertRule, dev *store.Device) []store.AlertRule
// silenced 报告 nowMS 时刻该设备是否处于某条静默范围内（starts_at <= now < ends_at）。
func silenced(silences []store.Silence, dev *store.Device, nowMS int64) bool
// defaultRules 返回规格 9.1 的五条默认全局规则。
func defaultRules(nowMS int64) []store.AlertRule
// seedDefaultRules 只在第一次启动时写入默认规则：settings 里没有 "alert.defaults_seeded" 且规则表为空时写入，然后置标记。
func seedDefaultRules(ctx context.Context, st *store.Store, nowMS int64) error
```

规则作用范围的匹配：`global` 匹配所有设备；`group` 匹配 `dev.Group == scope_value`（设备分组为空串时不匹配任何 group 规则）；`device` 匹配 `scope_value == strconv.FormatInt(dev.ID, 10)`。禁用的规则不参与——即一条禁用的设备级规则不会「挡住」全局规则。

默认规则（名称用英文，见「规格澄清」第 1 条）：

| 名称 | kind | metric | label | op | threshold | recover | duration | severity |
|---|---|---|---|---|---|---|---|---|
| Device offline | offline | — | `*` | `>` | 90 | — | 0 | critical |
| High CPU usage | metric | `cpu.usage` | 空串 | `>` | 90 | 80 | 300 | warning |
| High memory usage | metric | `mem.usage` | 空串 | `>` | 90 | 85 | 300 | warning |
| Disk almost full | metric | `disk.usage` | `*` | `>` | 90 | 88 | 60 | warning |
| Probe failed | probe | — | `*` | `>` | 3 | — | 0 | warning（实际取探测自身的级别） |

全部 `repeat_sec=1800`、`channel_ids=[]`、`enabled=true`。

- [ ] **Step 1: 写失败的测试**

写入 `hub/alert/resolve_test.go`：

```go
package alert

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

func TestEffectiveRules(t *testing.T) {
	rules := []store.AlertRule{
		{ID: 1, ScopeType: "global", Kind: "metric", Metric: "cpu.usage", Threshold: 80, Severity: "warning", Enabled: true},
		{ID: 2, ScopeType: "global", Kind: "metric", Metric: "cpu.usage", Threshold: 90, Severity: "critical", Enabled: true},
		{ID: 3, ScopeType: "group", ScopeValue: "edge", Kind: "metric", Metric: "cpu.usage", Threshold: 70, Enabled: true},
		{ID: 4, ScopeType: "group", ScopeValue: "edge", Kind: "metric", Metric: "cpu.usage", Threshold: 85, Enabled: true},
		{ID: 5, ScopeType: "device", ScopeValue: "7", Kind: "metric", Metric: "cpu.usage", Threshold: 95, Enabled: true},
		{ID: 6, ScopeType: "global", Kind: "metric", Metric: "mem.usage", Threshold: 90, Enabled: true},
		{ID: 7, ScopeType: "global", Kind: "offline", Threshold: 90, Enabled: true},
		{ID: 8, ScopeType: "device", ScopeValue: "8", Kind: "offline", Threshold: 30, Enabled: false},
		{ID: 9, ScopeType: "global", Kind: "offline", Threshold: 60, Enabled: true},
		{ID: 10, ScopeType: "global", Kind: "probe", Threshold: 3, Enabled: false},
		{ID: 11, ScopeType: "device", ScopeValue: "12", Kind: "metric", Metric: "cpu.usage", Threshold: 50, Enabled: false},
	}
	cases := []struct {
		name string
		dev  store.Device
		want map[string][]int64 // kind/metric -> rule ids, ascending
	}{
		{"a device rule overrides every group and global rule of the metric", store.Device{ID: 7, Group: "edge"},
			map[string][]int64{"metric/cpu.usage": {5}, "metric/mem.usage": {6}, "offline/": {7, 9}}},
		{"all group rules apply and override the global ones", store.Device{ID: 9, Group: "edge"},
			map[string][]int64{"metric/cpu.usage": {3, 4}, "metric/mem.usage": {6}, "offline/": {7, 9}}},
		{"all global rules of one metric apply together", store.Device{ID: 10, Group: "core"},
			map[string][]int64{"metric/cpu.usage": {1, 2}, "metric/mem.usage": {6}, "offline/": {7, 9}}},
		{"a disabled device rule overrides nothing", store.Device{ID: 8},
			map[string][]int64{"metric/cpu.usage": {1, 2}, "metric/mem.usage": {6}, "offline/": {7, 9}}},
		{"a disabled device rule does not hide the group rules", store.Device{ID: 12, Group: "edge"},
			map[string][]int64{"metric/cpu.usage": {3, 4}, "metric/mem.usage": {6}, "offline/": {7, 9}}},
		{"an empty group matches no group rule", store.Device{ID: 11, Group: ""},
			map[string][]int64{"metric/cpu.usage": {1, 2}, "metric/mem.usage": {6}, "offline/": {7, 9}}},
	}
	for _, c := range cases {
		got := map[string][]int64{}
		var lastID int64
		for _, r := range effectiveRules(rules, &c.dev) {
			if r.ID <= lastID {
				t.Errorf("%s: result not sorted by id", c.name)
			}
			lastID = r.ID
			k := r.Kind + "/" + r.Metric
			got[k] = append(got[k], r.ID)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %v\nwant %v", c.name, got, c.want)
		}
	}
	if got := effectiveRules(nil, &store.Device{ID: 1}); len(got) != 0 {
		t.Errorf("no rules: got %v", got)
	}
}

func TestSilenced(t *testing.T) {
	dev := store.Device{ID: 7, Group: "edge"}
	cases := []struct {
		name string
		s    store.Silence
		now  int64
		want bool
	}{
		{"global active", store.Silence{ScopeType: "global", StartsAt: 100, EndsAt: 200}, 150, true},
		{"starts inclusive", store.Silence{ScopeType: "global", StartsAt: 100, EndsAt: 200}, 100, true},
		{"ends exclusive", store.Silence{ScopeType: "global", StartsAt: 100, EndsAt: 200}, 200, false},
		{"not started", store.Silence{ScopeType: "global", StartsAt: 100, EndsAt: 200}, 99, false},
		{"group match", store.Silence{ScopeType: "group", ScopeValue: "edge", StartsAt: 100, EndsAt: 200}, 150, true},
		{"group mismatch", store.Silence{ScopeType: "group", ScopeValue: "core", StartsAt: 100, EndsAt: 200}, 150, false},
		{"device match", store.Silence{ScopeType: "device", ScopeValue: "7", StartsAt: 100, EndsAt: 200}, 150, true},
		{"device mismatch", store.Silence{ScopeType: "device", ScopeValue: "70", StartsAt: 100, EndsAt: 200}, 150, false},
	}
	for _, c := range cases {
		if got := silenced([]store.Silence{c.s}, &dev, c.now); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
	if silenced(nil, &dev, 150) {
		t.Error("no silences must mean not silenced")
	}
}

func TestSeedDefaultRules(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "ovp.db"), clock.NewFake(time.UnixMilli(1_800_000_000_000)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if err := seedDefaultRules(ctx, st, 1000); err != nil {
		t.Fatalf("seed: %v", err)
	}
	rules, _ := st.ListAlertRules(ctx)
	if len(rules) != 5 {
		t.Fatalf("seeded %d rules, want 5", len(rules))
	}
	byName := map[string]store.AlertRule{}
	for _, r := range rules {
		if r.ScopeType != "global" || !r.Enabled || r.RepeatSec != 1800 || len(r.ChannelIDs) != 0 || r.CreatedAt != 1000 {
			t.Errorf("unexpected common fields: %+v", r)
		}
		byName[r.Name] = r
	}
	off := byName["Device offline"]
	if off.Kind != "offline" || off.Threshold != 90 || off.Severity != "critical" || off.DurationSec != 0 {
		t.Errorf("offline rule: %+v", off)
	}
	cpu := byName["High CPU usage"]
	if cpu.Kind != "metric" || cpu.Metric != "cpu.usage" || cpu.Label != "" || cpu.Op != ">" || cpu.Threshold != 90 ||
		cpu.RecoverThreshold == nil || *cpu.RecoverThreshold != 80 || cpu.DurationSec != 300 || cpu.Severity != "warning" {
		t.Errorf("cpu rule: %+v", cpu)
	}
	mem := byName["High memory usage"]
	if mem.Metric != "mem.usage" || mem.Threshold != 90 || mem.RecoverThreshold == nil || *mem.RecoverThreshold != 85 || mem.DurationSec != 300 {
		t.Errorf("mem rule: %+v", mem)
	}
	disk := byName["Disk almost full"]
	if disk.Metric != "disk.usage" || disk.Label != "*" || disk.Threshold != 90 || disk.RecoverThreshold == nil || *disk.RecoverThreshold != 88 || disk.DurationSec != 60 {
		t.Errorf("disk rule: %+v", disk)
	}
	probe := byName["Probe failed"]
	if probe.Kind != "probe" || probe.Threshold != 3 {
		t.Errorf("probe rule: %+v", probe)
	}

	// Seeding is one-shot: deleted defaults stay deleted.
	for _, r := range rules {
		if err := st.DeleteAlertRule(ctx, r.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := seedDefaultRules(ctx, st, 2000); err != nil {
		t.Fatal(err)
	}
	if rules, _ := st.ListAlertRules(ctx); len(rules) != 0 {
		t.Fatalf("defaults were re-seeded: %d rules", len(rules))
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./hub/alert -run 'TestEffectiveRules|TestSilenced|TestSeedDefaultRules' -v`
Expected: FAIL（编译错误：`undefined: effectiveRules`、`undefined: silenced`、`undefined: seedDefaultRules`）

- [ ] **Step 3: 实现**

写入 `hub/alert/resolve.go`：

```go
// Package alert evaluates alert rules, keeps the alert state machine and
// serves the alert-related REST routes.
package alert

import (
	"sort"
	"strconv"

	"github.com/tsix2019/omniviewplus/hub/store"
)

type ruleKey struct{ kind, metric string }

// specificity ranks how specifically a rule targets a device: 3 device, 2 group,
// 1 global, 0 does not apply.
func specificity(r *store.AlertRule, dev *store.Device) int {
	switch r.ScopeType {
	case "device":
		if r.ScopeValue == strconv.FormatInt(dev.ID, 10) {
			return 3
		}
	case "group":
		if dev.Group != "" && r.ScopeValue == dev.Group {
			return 2
		}
	case "global":
		return 1
	}
	return 0
}

// effectiveRules returns the rules that apply to one device. For each
// (kind, metric) these are all enabled rules at the most specific scope level
// that has any (device > group > global); rules of the same (kind, metric) at
// lower levels are overridden completely. Rules sharing a level are all
// returned and evaluated independently, for example a warning and a critical
// threshold on the same metric. The result is sorted by id.
func effectiveRules(rules []store.AlertRule, dev *store.Device) []store.AlertRule {
	top := map[ruleKey]int{} // highest specificity seen per (kind, metric)
	for i := range rules {
		r := &rules[i]
		if !r.Enabled {
			continue
		}
		k := ruleKey{r.Kind, r.Metric}
		if s := specificity(r, dev); s > top[k] {
			top[k] = s
		}
	}
	out := make([]store.AlertRule, 0, len(top))
	for i := range rules {
		r := &rules[i]
		if !r.Enabled {
			continue
		}
		if s := specificity(r, dev); s > 0 && s == top[ruleKey{r.Kind, r.Metric}] {
			out = append(out, *r)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].ID < out[b].ID })
	return out
}

// silenced reports whether the device is inside an active silence at nowMS.
func silenced(silences []store.Silence, dev *store.Device, nowMS int64) bool {
	for i := range silences {
		s := &silences[i]
		if nowMS < s.StartsAt || nowMS >= s.EndsAt {
			continue
		}
		switch s.ScopeType {
		case "global":
			return true
		case "group":
			if dev.Group != "" && s.ScopeValue == dev.Group {
				return true
			}
		case "device":
			if s.ScopeValue == strconv.FormatInt(dev.ID, 10) {
				return true
			}
		}
	}
	return false
}
```

写入 `hub/alert/defaults.go`：

```go
package alert

import (
	"context"

	"github.com/tsix2019/omniviewplus/hub/store"
)

const seededSettingKey = "alert.defaults_seeded"

// defaultRules are the global rules written on first start.
func defaultRules(nowMS int64) []store.AlertRule {
	f := func(v float64) *float64 { return &v }
	base := func(r store.AlertRule) store.AlertRule {
		r.ScopeType, r.Op, r.RepeatSec, r.Enabled, r.CreatedAt = "global", ">", 1800, true, nowMS
		return r
	}
	return []store.AlertRule{
		base(store.AlertRule{Name: "Device offline", Kind: "offline", Label: "*", Threshold: 90, Severity: "critical"}),
		base(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90, RecoverThreshold: f(80), DurationSec: 300, Severity: "warning"}),
		base(store.AlertRule{Name: "High memory usage", Kind: "metric", Metric: "mem.usage", Label: "", Threshold: 90, RecoverThreshold: f(85), DurationSec: 300, Severity: "warning"}),
		base(store.AlertRule{Name: "Disk almost full", Kind: "metric", Metric: "disk.usage", Label: "*", Threshold: 90, RecoverThreshold: f(88), DurationSec: 60, Severity: "warning"}),
		base(store.AlertRule{Name: "Probe failed", Kind: "probe", Label: "*", Threshold: 3, Severity: "warning"}),
	}
}

// seedDefaultRules writes the default rules once. A settings flag makes it
// one-shot, so defaults a user deleted do not come back on restart.
func seedDefaultRules(ctx context.Context, st *store.Store, nowMS int64) error {
	if _, done, err := st.GetSetting(ctx, seededSettingKey); err != nil || done {
		return err
	}
	existing, err := st.ListAlertRules(ctx)
	if err != nil {
		return err
	}
	if len(existing) == 0 {
		for _, r := range defaultRules(nowMS) {
			if _, err := st.CreateAlertRule(ctx, &r); err != nil {
				return err
			}
		}
	}
	return st.SetSetting(ctx, seededSettingKey, "1")
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./hub/alert -run 'TestEffectiveRules|TestSilenced|TestSeedDefaultRules' -v`
Expected: PASS（3 个测试）

- [ ] **Step 5: 提交**

```bash
git add hub/alert/resolve.go hub/alert/defaults.go hub/alert/resolve_test.go
git commit -m "feat(alert): resolve effective rules, match silences and seed defaults"
```

---

### Task 12: 告警——引擎与状态机（指标规则）

**Files:**
- Create: `hub/alert/json.go`
- Create: `hub/alert/engine.go`
- Create: `hub/alert/state.go`
- Create: `hub/alert/eval.go`
- Create: `hub/alert/testutil_test.go`
- Test: `hub/alert/engine_test.go`

**Interfaces:**
- Consumes：
  - 包 `store`（计划 3）：`Open`、`Close`、`Write`、`Reader`、`type Device struct{ ID int64; Name, Group …; LastSeen int64 … }`、`CreateDevice(ctx, name, group, tokenHash, fingerprint string) (int64, error)`、`ListDevices(ctx) ([]Device, error)`、`type SamplePoint struct{ DeviceID int64; Metric, Label string; TS int64; Value float64 }`、`AppendSamples(points []SamplePoint)`、`Flush(ctx) error`、`type Latest struct{ Metric, Label string; TS int64; Value float64 }`、`LatestValue(deviceID int64, metric, label string) (Latest, bool)`、`LatestLabels(deviceID int64, metric string) []Latest`
  - 包 `store`（任务 2、3）：`AlertRule`、`CreateAlertRule`、`ListAlertRules`、`Silence`、`CreateSilence`、`ListSilences`、`type Alert struct{ ID int64; RuleID *int64; DeviceID int64; DeviceName, Key, Kind, Severity, Title, Detail string; Value *float64; FiredAt int64; ResolvedAt *int64; LastNotifiedAt int64; AckedBy string; AckedAt *int64 }`、`InsertAlert(ctx, a *Alert) (int64, error)`、`ResolveAlert(ctx, id, resolvedAtMS int64) error`、`SetAlertNotified(ctx, id, atMS int64) error`、`ListFiringAlerts(ctx) ([]Alert, error)`、`ListAlerts(ctx, f AlertFilter) ([]Alert, int64, error)`
  - 包 `notify`（任务 4、9）：`type Message struct{ Event, Severity, Title, Body, Device, URL string; At time.Time }`、`EventFired`/`EventResolved`/`EventRepeat`、`type Dispatcher`、`func (d *Dispatcher) Send(channelIDs []int64, msg Message)`
  - 包 `stream`（计划 4）：`func NewBus() *Bus`、`func (b *Bus) Publish(topic, name string, data any)`、`func (b *Bus) Subscribe(topics []string) (<-chan Event, func())`、`type Event struct{ Topic, Name string; Data []byte }`
  - 包 `ingest`（计划 3）：`type Hub`（只作为 `NewEngine` 的参数类型）
  - 包 `clock`（计划 1）：`Clock`、`Ticker`、`NewFake`、`(*Fake).Advance`
  - 任务 11（包 `alert`）：`effectiveRules(rules []store.AlertRule, dev *store.Device) []store.AlertRule`、`silenced(silences []store.Silence, dev *store.Device, nowMS int64) bool`、`seedDefaultRules(ctx context.Context, st *store.Store, nowMS int64) error`
- Produces（包 `alert`）：

```go
// 规格第 19 节，一字不改（RegisterRoutes 在任务 14 实现）
type Engine struct{ /* … */ }
func NewEngine(st *store.Store, ing *ingest.Hub, n *notify.Dispatcher, bus *stream.Bus, clk clock.Clock, publicURL string) *Engine
func (e *Engine) Run(ctx context.Context)

// 本计划新增
func (e *Engine) SetReportInterval(d time.Duration)   // 「无数据」判定用的上报间隔，默认 30s；d<=0 时忽略

// 包内（任务 13、14 使用）
type alertJSON struct{ … }                              // 字段见下方 json.go；REST 与 SSE 共用
func toAlertJSON(a *store.Alert) alertJSON
type sender interface{ Send(channelIDs []int64, msg notify.Message) }
type phase int; const ( phasePending phase = iota + 1; phaseFiring )
type state struct{ phase phase; since int64; alert *store.Alert }
type input struct{ key string; dev *store.Device; rule *store.AlertRule; kind, severity, title, detail string; value *float64; breach, recovered, silenced bool }
func (e *Engine) load(ctx context.Context) error                       // 写默认规则 + 从 alerts 表恢复 firing 状态
func (e *Engine) tick(ctx context.Context)                             // 未加载成功则先 load，然后 evalOnce
func (e *Engine) evalOnce(ctx context.Context) error                   // 一个求值周期（调用方不持锁）
func (e *Engine) step(ctx context.Context, nowMS int64, in input)      // 状态机一步（调用方持有 e.mu）
func (e *Engine) resolve(ctx context.Context, nowMS int64, key string, s *state, channelIDs []int64, notifyUser bool)
func (e *Engine) evalMetric(ctx context.Context, nowMS int64, dev *store.Device, r *store.AlertRule, sil bool)
// Engine 字段：st *store.Store; ing *ingest.Hub; disp *notify.Dispatcher; n sender; bus *stream.Bus; clk clock.Clock;
//   publicURL string; reportInterval time.Duration; startedAt time.Time;
//   insertAlert func(ctx context.Context, a *store.Alert) (int64, error); resolveAlert func(ctx context.Context, id, atMS int64) error;
//   mu sync.Mutex; loaded bool; states map[string]*state
const evalInterval = 10 * time.Second
```

  - 测试辅助（`hub/alert/testutil_test.go`，任务 13、14 的测试复用）：
    - `type sentMsg struct{ IDs []int64; Msg notify.Message }`、`type fakeSender struct{ … }`，方法 `Send`、`take() []sentMsg`（取出并清空）
    - `type engEnv struct{ t *testing.T; st *store.Store; clk *clock.Fake; bus *stream.Bus; eng *Engine; out *fakeSender; events <-chan stream.Event }`
    - `func newEngEnv(t *testing.T) *engEnv`（`publicURL` 为 `"https://mon.example.com"`，`eng.n` 已换成 `fakeSender`，**未调用** `load`）
    - `(*engEnv).device(name, group string) int64`、`.setLastSeen(id, ms int64)`、`.sample(dev int64, metric, label string, v float64)`（时间戳取当前假时钟）、`.rule(r store.AlertRule) int64`、`.tick()`（调用 `eng.evalOnce`，出错即失败）、`.firing() []store.Alert`、`.all() []store.Alert`、`.nextEvent() stream.Event`、`.exec(query string, args ...any)`（经 `Store.Write` 执行一条 SQL）
    - `func eventsOf(sent []sentMsg) []string`（每条已发消息的 `Event`）
    - `func recv[T any](t *testing.T, ch <-chan T) T`
    - `func f64(v float64) *float64`（在 `engine_test.go`）

状态机规则（规格 9.2 + 文末「规格澄清」）：

1. 状态存在内存 `states[key]` 中；不在表里即 `ok`。去重键：指标 `rule:<rule_id>:dev:<device_id>:<label>`。
2. `ok` 且越过阈值：`duration_sec == 0` 直接触发，否则进入 `pending` 并记下起始时刻。
3. `pending` 且不再越过阈值：回到 `ok`。`pending` 且已持续 `duration_sec`：触发。
4. `firing` 且「已恢复」：恢复。「已恢复」的定义——规则有 `recover_threshold` 时，`>` 规则要求值**小于**恢复阈值，`<` 规则要求值**大于**恢复阈值；没有 `recover_threshold` 时，等价于「不再越过阈值」。处于阈值与恢复阈值之间时保持 `firing`（滞回）。
5. 最新值的时间戳距今超过 `3 × 上报间隔`：视为无数据，本周期对该序列什么都不做（不触发、不恢复、`pending` 也原样保留）。
6. **先写库**：触发时 `InsertAlert` 成功才写内存状态、发布 `alert.fired`、发通知；恢复时 `ResolveAlert` 成功才删内存状态、发布 `alert.resolved`、发通知。写库失败保持原状态，下个周期自然重试。测试通过替换 `e.insertAlert` / `e.resolveAlert` 注入失败。
7. **静默**：设备处于静默范围时状态照常流转并写库、照常发布 SSE，只是不调用 `Send`；触发时 `last_notified_at` 写 0。
8. **补发**：`firing`、不在静默中、`last_notified_at == 0` → 发一条 `fired` 并把 `last_notified_at` 写为当前时刻（先写库后发送）。这同时覆盖「静默结束后补发一次」和重启后的恢复。
9. **重发**：`firing`、不在静默中、未被确认、`repeat_sec > 0` 且 `now − last_notified_at >= repeat_sec` → 发一条 `repeat` 并更新 `last_notified_at`。
10. **恢复通知**：只有 `last_notified_at > 0`（用户曾经收到过这条告警）且不在静默中才发 `resolved`。
11. 通知的 `Message.At` 一律是当前时刻；触发时刻写在正文里。`URL` 为 `<publicURL>/devices/<id>`，`publicURL` 为空时为空。
12. `alert.fired` / `alert.resolved` 发布到主题 `stream.TopicAlerts`（规格 19.3，值为 `"alerts"`），数据是 `alertJSON`。

- [ ] **Step 1: 写失败的测试**

写入 `hub/alert/testutil_test.go`：

```go
package alert

import (
	"context"
	"database/sql"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/hub/stream"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

type sentMsg struct {
	IDs []int64
	Msg notify.Message
}

// fakeSender records what the engine hands to the dispatcher.
type fakeSender struct {
	mu   sync.Mutex
	sent []sentMsg
}

func (f *fakeSender) Send(ids []int64, m notify.Message) {
	f.mu.Lock()
	f.sent = append(f.sent, sentMsg{IDs: ids, Msg: m})
	f.mu.Unlock()
}

func (f *fakeSender) take() []sentMsg {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.sent
	f.sent = nil
	return out
}

// recv waits for a value; the timeout only turns a hang into a failure.
func recv[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for value")
		panic("unreachable")
	}
}

type engEnv struct {
	t      *testing.T
	st     *store.Store
	clk    *clock.Fake
	bus    *stream.Bus
	eng    *Engine
	out    *fakeSender
	events <-chan stream.Event
}

func newEngEnv(t *testing.T) *engEnv {
	t.Helper()
	clk := clock.NewFake(time.UnixMilli(1_800_000_000_000))
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	bus := stream.NewBus()
	events, cancel := bus.Subscribe([]string{stream.TopicAlerts})
	t.Cleanup(func() {
		cancel()
		_ = st.Close()
	})
	eng := NewEngine(st, nil, nil, bus, clk, "https://mon.example.com")
	out := &fakeSender{}
	eng.n = out
	return &engEnv{t: t, st: st, clk: clk, bus: bus, eng: eng, out: out, events: events}
}

func (e *engEnv) exec(query string, args ...any) {
	e.t.Helper()
	err := e.st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(query, args...)
		return err
	})
	if err != nil {
		e.t.Fatalf("exec %q: %v", query, err)
	}
}

func (e *engEnv) device(name, group string) int64 {
	e.t.Helper()
	id, err := e.st.CreateDevice(context.Background(), name, group, "hash-"+name, "")
	if err != nil {
		e.t.Fatalf("create device: %v", err)
	}
	return id
}

func (e *engEnv) setLastSeen(id, ms int64) {
	e.t.Helper()
	e.exec(`UPDATE devices SET last_seen=? WHERE id=?`, ms, id)
}

// sample records a value stamped with the current fake time.
func (e *engEnv) sample(dev int64, metric, label string, v float64) {
	e.t.Helper()
	e.st.AppendSamples([]store.SamplePoint{{DeviceID: dev, Metric: metric, Label: label, TS: e.clk.Now().UnixMilli(), Value: v}})
	if err := e.st.Flush(context.Background()); err != nil {
		e.t.Fatalf("flush: %v", err)
	}
}

func (e *engEnv) rule(r store.AlertRule) int64 {
	e.t.Helper()
	if r.ScopeType == "" {
		r.ScopeType = "global"
	}
	if r.Op == "" {
		r.Op = ">"
	}
	if r.Severity == "" {
		r.Severity = "warning"
	}
	r.Enabled = true
	id, err := e.st.CreateAlertRule(context.Background(), &r)
	if err != nil {
		e.t.Fatalf("create rule: %v", err)
	}
	return id
}

func (e *engEnv) tick() {
	e.t.Helper()
	if err := e.eng.evalOnce(context.Background()); err != nil {
		e.t.Fatalf("evalOnce: %v", err)
	}
}

func (e *engEnv) firing() []store.Alert {
	e.t.Helper()
	a, err := e.st.ListFiringAlerts(context.Background())
	if err != nil {
		e.t.Fatal(err)
	}
	return a
}

func (e *engEnv) all() []store.Alert {
	e.t.Helper()
	a, _, err := e.st.ListAlerts(context.Background(), store.AlertFilter{State: "all", Limit: 200})
	if err != nil {
		e.t.Fatal(err)
	}
	return a
}

func (e *engEnv) nextEvent() stream.Event { return recv(e.t, e.events) }

// eventsOf lists the Event field of each sent message.
func eventsOf(sent []sentMsg) []string {
	out := make([]string, 0, len(sent))
	for _, s := range sent {
		out = append(out, s.Msg.Event)
	}
	return out
}
```

写入 `hub/alert/engine_test.go`：

```go
package alert

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/hub/stream"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

func f64(v float64) *float64 { return &v }

func TestMetricStateMachine(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90, RecoverThreshold: f64(80), DurationSec: 300, RepeatSec: 1800})

	steps := []struct {
		note       string
		advance    time.Duration
		value      float64
		wantFiring int
		wantSent   []string
	}{
		{"breach starts pending", 0, 95, 0, nil},
		{"drop into the hysteresis band cancels pending", 100 * time.Second, 85, 0, nil},
		{"breach again restarts the clock", 10 * time.Second, 95, 0, nil},
		{"290s is not enough", 290 * time.Second, 96, 0, nil},
		{"300s fires", 10 * time.Second, 97, 1, []string{"fired"}},
		{"between recover and threshold stays firing", 10 * time.Second, 85, 1, nil},
		{"back over the threshold stays firing, no second alert", 10 * time.Second, 95, 1, nil},
		{"equal to the recover threshold is not recovered", 10 * time.Second, 80, 1, nil},
		{"below the recover threshold resolves", 10 * time.Second, 79, 0, []string{"resolved"}},
		{"stays quiet afterwards", 10 * time.Second, 50, 0, nil},
	}
	for _, s := range steps {
		e.clk.Advance(s.advance)
		e.sample(dev, "cpu.usage", "", s.value)
		e.tick()
		if got := len(e.firing()); got != s.wantFiring {
			t.Fatalf("%s: %d firing alerts, want %d", s.note, got, s.wantFiring)
		}
		if got := eventsOf(e.out.take()); !reflect.DeepEqual(got, append([]string{}, s.wantSent...)) {
			t.Fatalf("%s: sent %v, want %v", s.note, got, s.wantSent)
		}
	}
	if all := e.all(); len(all) != 1 || all[0].ResolvedAt == nil {
		t.Fatalf("want exactly one resolved alert, got %+v", all)
	}
}

func TestFiredAlertAndMessageContent(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	ruleID := e.rule(store.AlertRule{Name: "Disk almost full", Kind: "metric", Metric: "disk.usage", Label: "*", Threshold: 90, RecoverThreshold: f64(88), ChannelIDs: []int64{3, 5}})
	e.sample(dev, "disk.usage", "/", 50)
	e.sample(dev, "disk.usage", "/data", 95.456)
	e.tick()

	firing := e.firing()
	if len(firing) != 1 {
		t.Fatalf("firing: %+v", firing)
	}
	a := firing[0]
	now := e.clk.Now().UnixMilli()
	if a.Key != fmt.Sprintf("rule:%d:dev:%d:/data", ruleID, dev) || a.RuleID == nil || *a.RuleID != ruleID || a.DeviceID != dev ||
		a.Kind != "metric" || a.Severity != "warning" || a.Title != "Disk almost full: web-1 (/data)" ||
		a.Detail != "disk.usage{/data} = 95.46 (threshold > 90)" || a.Value == nil || *a.Value != 95.456 ||
		a.FiredAt != now || a.LastNotifiedAt != now {
		t.Fatalf("unexpected alert row: %+v", a)
	}

	sent := e.out.take()
	if len(sent) != 1 {
		t.Fatalf("sent: %+v", sent)
	}
	got := sent[0].Msg
	if !got.At.Equal(e.clk.Now()) {
		t.Fatalf("At = %v, want the current time", got.At)
	}
	got.At = time.Time{}
	want := notify.Message{Event: notify.EventFired, Severity: "warning", Title: "Disk almost full: web-1 (/data)",
		Body: "disk.usage{/data} = 95.46 (threshold > 90)", Device: "web-1",
		URL: fmt.Sprintf("https://mon.example.com/devices/%d", dev)}
	if got != want || !reflect.DeepEqual(sent[0].IDs, []int64{3, 5}) {
		t.Fatalf("message:\n got %+v (ids %v)\nwant %+v", got, sent[0].IDs, want)
	}

	ev := e.nextEvent()
	var payload struct {
		ID         int64  `json:"id"`
		DeviceName string `json:"device_name"`
		ResolvedAt *int64 `json:"resolved_at"`
	}
	if err := json.Unmarshal(ev.Data, &payload); err != nil {
		t.Fatal(err)
	}
	if ev.Topic != stream.TopicAlerts || ev.Name != "alert.fired" || payload.ID != a.ID || payload.DeviceName != "web-1" || payload.ResolvedAt != nil {
		t.Fatalf("event: %s %s %s", ev.Topic, ev.Name, ev.Data)
	}

	e.clk.Advance(20 * time.Second)
	e.sample(dev, "disk.usage", "/data", 70)
	e.tick()
	sent = e.out.take()
	if len(sent) != 1 || sent[0].Msg.Event != notify.EventResolved || sent[0].Msg.Body != "Recovered after 20s. disk.usage{/data} = 95.46 (threshold > 90)" {
		t.Fatalf("resolved message: %+v", sent)
	}
	if ev := e.nextEvent(); ev.Name != "alert.resolved" {
		t.Fatalf("event: %s", ev.Name)
	}
}

func TestLessThanRuleWithoutRecoverThreshold(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("db-1", "")
	e.rule(store.AlertRule{Name: "Low free memory", Kind: "metric", Metric: "mem.free_pct", Label: "", Op: "<", Threshold: 10})

	e.sample(dev, "mem.free_pct", "", 5)
	e.tick()
	if len(e.firing()) != 1 {
		t.Fatal("did not fire below the threshold")
	}
	e.clk.Advance(10 * time.Second)
	e.sample(dev, "mem.free_pct", "", 10) // no longer below: recovered
	e.tick()
	if len(e.firing()) != 0 {
		t.Fatal("did not resolve at the threshold")
	}
}

func TestNoDataNeitherFiresNorResolves(t *testing.T) {
	e := newEngEnv(t)
	e.eng.SetReportInterval(30 * time.Second)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90})

	e.sample(dev, "cpu.usage", "", 95)
	e.clk.Advance(91 * time.Second) // older than 3 x 30s
	e.tick()
	if len(e.firing()) != 0 {
		t.Fatal("fired on stale data")
	}

	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	if len(e.firing()) != 1 {
		t.Fatal("did not fire on fresh data")
	}
	e.clk.Advance(10 * time.Minute) // the device stopped reporting
	e.tick()
	if len(e.firing()) != 1 {
		t.Fatal("resolved without data")
	}
}

func TestDatabaseFirstTransitions(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90})
	realInsert, realResolve := e.eng.insertAlert, e.eng.resolveAlert

	e.eng.insertAlert = func(context.Context, *store.Alert) (int64, error) { return 0, errors.New("disk full") }
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	if len(e.eng.states) != 0 || len(e.out.take()) != 0 {
		t.Fatal("state changed or notification sent although the insert failed")
	}
	e.eng.insertAlert = realInsert
	e.tick()
	if len(e.firing()) != 1 || !reflect.DeepEqual(eventsOf(e.out.take()), []string{"fired"}) {
		t.Fatal("did not fire once the insert worked again")
	}

	e.eng.resolveAlert = func(context.Context, int64, int64) error { return errors.New("disk full") }
	e.clk.Advance(10 * time.Second)
	e.sample(dev, "cpu.usage", "", 10)
	e.tick()
	if len(e.eng.states) != 1 || len(e.out.take()) != 0 {
		t.Fatal("state changed or notification sent although the resolve failed")
	}
	e.eng.resolveAlert = realResolve
	e.tick()
	if len(e.firing()) != 0 || !reflect.DeepEqual(eventsOf(e.out.take()), []string{"resolved"}) {
		t.Fatal("did not resolve once the update worked again")
	}
}

func TestRestartRecovery(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90, RepeatSec: 1800})
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	e.out.take()

	// A new engine on the same database plays the role of the restarted hub.
	eng2 := NewEngine(e.st, nil, nil, e.bus, e.clk, "")
	out2 := &fakeSender{}
	eng2.n = out2
	if err := eng2.load(context.Background()); err != nil {
		t.Fatalf("load: %v", err)
	}
	e.clk.Advance(10 * time.Second)
	e.sample(dev, "cpu.usage", "", 96)
	if err := eng2.evalOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(e.all()) != 1 || len(out2.take()) != 0 {
		t.Fatal("restart produced a duplicate alert or notification")
	}
	e.clk.Advance(10 * time.Second)
	e.sample(dev, "cpu.usage", "", 10)
	if err := eng2.evalOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	sent := out2.take()
	if len(e.firing()) != 0 || len(sent) != 1 || sent[0].Msg.Event != notify.EventResolved || sent[0].Msg.Device != "web-1" {
		t.Fatalf("recovered alert was not resolved after restart: %+v", sent)
	}
}

func TestLoadSeedsDefaultRulesOnce(t *testing.T) {
	e := newEngEnv(t)
	if err := e.eng.load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := e.eng.load(context.Background()); err != nil {
		t.Fatal(err)
	}
	rules, _ := e.st.ListAlertRules(context.Background())
	if len(rules) != 5 {
		t.Fatalf("%d rules after two loads, want 5", len(rules))
	}
}

func TestSilenceSuppressesAndCatchesUp(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "edge")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90, RepeatSec: 1800})
	now := e.clk.Now().UnixMilli()
	if _, err := e.st.CreateSilence(context.Background(), &store.Silence{ScopeType: "group", ScopeValue: "edge", StartsAt: now, EndsAt: now + 600_000, CreatedBy: "alice", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}

	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	firing := e.firing()
	if len(firing) != 1 || firing[0].LastNotifiedAt != 0 {
		t.Fatalf("alert must be recorded with last_notified_at=0 during a silence: %+v", firing)
	}
	if ev := e.nextEvent(); ev.Name != "alert.fired" {
		t.Fatalf("the panel must still see the alert: %s", ev.Name)
	}
	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("notified during a silence: %+v", sent)
	}

	e.clk.Advance(599 * time.Second)
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("notified during a silence: %+v", sent)
	}

	e.clk.Advance(time.Second) // the silence has ended; the alert is still firing
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	sent := e.out.take()
	if len(sent) != 1 || sent[0].Msg.Event != notify.EventFired || !sent[0].Msg.At.Equal(e.clk.Now()) {
		t.Fatalf("catch-up notification missing: %+v", sent)
	}
	if got := e.firing()[0].LastNotifiedAt; got != e.clk.Now().UnixMilli() {
		t.Fatalf("last_notified_at = %d", got)
	}

	e.clk.Advance(10 * time.Second)
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("caught up twice: %+v", sent)
	}
}

func TestFiredAndResolvedInsideSilenceStaysQuiet(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90})
	now := e.clk.Now().UnixMilli()
	if _, err := e.st.CreateSilence(context.Background(), &store.Silence{ScopeType: "global", StartsAt: now, EndsAt: now + 60_000, CreatedBy: "alice", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	e.clk.Advance(10 * time.Second)
	e.sample(dev, "cpu.usage", "", 10)
	e.tick()
	if all := e.all(); len(all) != 1 || all[0].ResolvedAt == nil {
		t.Fatalf("alert not recorded and resolved: %+v", all)
	}
	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("notified: %+v", sent)
	}

	// Fired during a silence, resolved after it but before any catch-up could
	// happen in the same tick: still no "resolved" for an alert nobody heard of.
	e.clk.Advance(10 * time.Second)
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	e.clk.Advance(60 * time.Second)
	e.sample(dev, "cpu.usage", "", 10)
	e.tick()
	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("resolved notification for a never-notified alert: %+v", sent)
	}
}

func TestRepeat(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90, RepeatSec: 1800})
	quiet := e.device("web-2", "")
	e.rule(store.AlertRule{Name: "High CPU usage", ScopeType: "device", ScopeValue: fmt.Sprint(quiet), Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90, RepeatSec: 0})

	feed := func() {
		e.sample(dev, "cpu.usage", "", 95)
		e.sample(quiet, "cpu.usage", "", 95)
		e.tick()
	}
	feed()
	if got := eventsOf(e.out.take()); !reflect.DeepEqual(got, []string{"fired", "fired"}) {
		t.Fatalf("sent %v", got)
	}
	e.clk.Advance(1790 * time.Second)
	feed()
	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("repeated too early: %+v", sent)
	}
	e.clk.Advance(10 * time.Second)
	feed()
	sent := e.out.take()
	if len(sent) != 1 || sent[0].Msg.Event != notify.EventRepeat || sent[0].Msg.Device != "web-1" ||
		sent[0].Msg.Body != "cpu.usage = 95 (threshold > 90)\nFiring since 2027-01-15 08:00:00 UTC" {
		t.Fatalf("repeat: %+v", sent)
	}
	e.clk.Advance(1790 * time.Second)
	feed()
	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("repeat interval not restarted: %+v", sent)
	}
}

// tickClock reports every NewTicker call so the Run test knows when the loop is ready.
type tickClock struct {
	*clock.Fake
	tickers chan struct{}
}

func (c *tickClock) NewTicker(d time.Duration) clock.Ticker {
	t := c.Fake.NewTicker(d)
	c.tickers <- struct{}{}
	return t
}

func TestRulesAtTheSameLevelFireIndependently(t *testing.T) {
	e := newEngEnv(t)
	d1, d2 := e.device("web-1", ""), e.device("web-2", "")
	warn := e.rule(store.AlertRule{Name: "CPU warning", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 80, Severity: "warning"})
	crit := e.rule(store.AlertRule{Name: "CPU critical", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90, Severity: "critical"})
	own := e.rule(store.AlertRule{Name: "CPU on web-2", ScopeType: "device", ScopeValue: fmt.Sprint(d2),
		Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 95, Severity: "critical"})

	steps := []struct {
		note         string
		v1, v2       float64
		want1, want2 []int64 // ids of the rules with a firing alert on web-1 / web-2
		wantSent     []string
	}{
		{"below every threshold", 70, 70, nil, nil, nil},
		{"only the warning rule fires; web-2 follows its own rule", 85, 85, []int64{warn}, nil, []string{"fired"}},
		{"the critical rule fires as well, as a second alert", 92, 92, []int64{warn, crit}, nil, []string{"fired"}},
		{"the device rule fires on web-2; the global rules never do", 92, 96, []int64{warn, crit}, []int64{own}, []string{"fired"}},
		{"critical resolves on its own, warning stays", 85, 96, []int64{warn}, []int64{own}, []string{"resolved"}},
		{"everything resolves", 70, 70, nil, nil, []string{"resolved", "resolved"}},
	}
	for _, s := range steps {
		e.clk.Advance(10 * time.Second)
		e.sample(d1, "cpu.usage", "", s.v1)
		e.sample(d2, "cpu.usage", "", s.v2)
		e.tick()
		got := map[int64][]int64{}
		for _, a := range e.firing() {
			if a.RuleID == nil {
				t.Fatalf("%s: metric alert without a rule id: %+v", s.note, a)
			}
			got[a.DeviceID] = append(got[a.DeviceID], *a.RuleID)
		}
		if !reflect.DeepEqual(got[d1], s.want1) || !reflect.DeepEqual(got[d2], s.want2) {
			t.Fatalf("%s: firing rules web-1 %v web-2 %v, want %v and %v", s.note, got[d1], got[d2], s.want1, s.want2)
		}
		if sent := eventsOf(e.out.take()); fmt.Sprint(sent) != fmt.Sprint(s.wantSent) {
			t.Fatalf("%s: sent %v, want %v", s.note, sent, s.wantSent)
		}
	}
	// Three alerts were recorded in total, each under its own dedup key.
	keys := map[string]bool{}
	for _, a := range e.all() {
		keys[a.Key] = true
	}
	want := map[string]bool{
		fmt.Sprintf("rule:%d:dev:%d:", warn, d1): true,
		fmt.Sprintf("rule:%d:dev:%d:", crit, d1): true,
		fmt.Sprintf("rule:%d:dev:%d:", own, d2):  true,
	}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("alert keys %v, want %v", keys, want)
	}
}

func TestRunEvaluatesEveryTenSeconds(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90})
	e.sample(dev, "cpu.usage", "", 95)

	tc := &tickClock{Fake: e.clk, tickers: make(chan struct{}, 1)}
	eng := NewEngine(e.st, nil, nil, e.bus, tc, "")
	eng.n = e.out
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		eng.Run(ctx)
		close(done)
	}()
	recv(t, tc.tickers) // load finished, the ticker exists; nothing was evaluated yet
	if n := len(e.firing()); n != 0 {
		t.Fatalf("%d alerts before the first tick", n)
	}

	e.clk.Advance(evalInterval)
	if ev := e.nextEvent(); ev.Name != "alert.fired" {
		t.Fatalf("event: %s", ev.Name)
	}
	cancel()
	recv(t, done)
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./hub/alert -v`
Expected: FAIL（编译错误：`undefined: Engine`、`undefined: NewEngine`、`undefined: evalInterval`）

- [ ] **Step 3: 实现**

写入 `hub/alert/json.go`：

```go
package alert

import "github.com/tsix2019/omniviewplus/hub/store"

// alertJSON is the alert object of the REST API and of the SSE events
// alert.fired and alert.resolved. Times are Unix milliseconds.
type alertJSON struct {
	ID             int64    `json:"id"`
	RuleID         *int64   `json:"rule_id"`
	DeviceID       int64    `json:"device_id"`
	DeviceName     string   `json:"device_name"`
	Key            string   `json:"key"`
	Kind           string   `json:"kind"`
	Severity       string   `json:"severity"`
	Title          string   `json:"title"`
	Detail         string   `json:"detail"`
	Value          *float64 `json:"value"`
	FiredAt        int64    `json:"fired_at"`
	ResolvedAt     *int64   `json:"resolved_at"`
	LastNotifiedAt int64    `json:"last_notified_at"`
	AckedBy        string   `json:"acked_by"`
	AckedAt        *int64   `json:"acked_at"`
}

func toAlertJSON(a *store.Alert) alertJSON {
	return alertJSON{
		ID: a.ID, RuleID: a.RuleID, DeviceID: a.DeviceID, DeviceName: a.DeviceName, Key: a.Key, Kind: a.Kind,
		Severity: a.Severity, Title: a.Title, Detail: a.Detail, Value: a.Value, FiredAt: a.FiredAt,
		ResolvedAt: a.ResolvedAt, LastNotifiedAt: a.LastNotifiedAt, AckedBy: a.AckedBy, AckedAt: a.AckedAt,
	}
}
```

写入 `hub/alert/engine.go`：

```go
package alert

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/hub/stream"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

const evalInterval = 10 * time.Second

// sender is the part of notify.Dispatcher the state machine needs.
type sender interface {
	Send(channelIDs []int64, msg notify.Message)
}

// Engine evaluates the alert rules every evalInterval and owns the alert state.
// The alerts table is the source of truth: memory follows the database.
type Engine struct {
	st        *store.Store
	ing       *ingest.Hub
	disp      *notify.Dispatcher
	n         sender
	bus       *stream.Bus
	clk       clock.Clock
	publicURL string

	reportInterval time.Duration
	startedAt      time.Time

	// Indirections so tests can make the database writes fail.
	insertAlert  func(ctx context.Context, a *store.Alert) (int64, error)
	resolveAlert func(ctx context.Context, id, atMS int64) error

	mu     sync.Mutex
	loaded bool
	states map[string]*state // keyed by the alert dedup key; absent = ok
}

func NewEngine(st *store.Store, ing *ingest.Hub, n *notify.Dispatcher, bus *stream.Bus, clk clock.Clock, publicURL string) *Engine {
	return &Engine{
		st: st, ing: ing, disp: n, n: n, bus: bus, clk: clk, publicURL: publicURL,
		reportInterval: 30 * time.Second,
		startedAt:      clk.Now(),
		insertAlert:    st.InsertAlert,
		resolveAlert:   st.ResolveAlert,
		states:         map[string]*state{},
	}
}

// SetReportInterval sets the agent report interval used to detect missing data
// (a series older than three intervals is ignored). Call it before Run.
func (e *Engine) SetReportInterval(d time.Duration) {
	if d > 0 {
		e.reportInterval = d
	}
}

// Run seeds the default rules on first start, restores firing alerts from the
// database and then evaluates every evalInterval until ctx ends.
func (e *Engine) Run(ctx context.Context) {
	if err := e.load(ctx); err != nil {
		slog.Error("alert: startup load failed, will retry", "err", err)
	}
	t := e.clk.NewTicker(evalInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C():
			e.tick(ctx)
		}
	}
}

// load writes the default rules (first start only) and rebuilds the firing
// states from the unresolved rows of the alerts table.
func (e *Engine) load(ctx context.Context) error {
	if err := seedDefaultRules(ctx, e.st, e.clk.Now().UnixMilli()); err != nil {
		return err
	}
	firing, err := e.st.ListFiringAlerts(ctx)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range firing {
		a := firing[i]
		e.states[a.Key] = &state{phase: phaseFiring, alert: &a}
	}
	e.loaded = true
	return nil
}

func (e *Engine) tick(ctx context.Context) {
	e.mu.Lock()
	loaded := e.loaded
	e.mu.Unlock()
	if !loaded {
		if err := e.load(ctx); err != nil {
			slog.Error("alert: startup load failed, will retry", "err", err)
			return
		}
	}
	if err := e.evalOnce(ctx); err != nil {
		slog.Error("alert: evaluation failed", "err", err)
	}
}
```

写入 `hub/alert/state.go`：

```go
package alert

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/hub/stream"
)

type phase int

const (
	phasePending phase = iota + 1
	phaseFiring
)

// state is the in-memory state of one dedup key. A key without a state is ok.
type state struct {
	phase phase
	since int64        // pending: when the condition first held, Unix ms
	alert *store.Alert // firing: the unresolved row
}

// input is one observation of one key in one evaluation cycle.
type input struct {
	key       string
	dev       *store.Device
	rule      *store.AlertRule // supplies duration, repeat and channels
	kind      string
	severity  string
	title     string
	detail    string
	value     *float64
	breach    bool // the trigger condition holds
	recovered bool // the recovery condition holds
	silenced  bool
}

// step advances the state machine for one key. The caller holds e.mu.
func (e *Engine) step(ctx context.Context, nowMS int64, in input) {
	s := e.states[in.key]
	switch {
	case s == nil:
		if !in.breach {
			return
		}
		if in.rule.DurationSec <= 0 {
			e.fire(ctx, nowMS, in)
			return
		}
		e.states[in.key] = &state{phase: phasePending, since: nowMS}
	case s.phase == phasePending:
		if !in.breach {
			delete(e.states, in.key)
			return
		}
		if nowMS-s.since >= int64(in.rule.DurationSec)*1000 {
			e.fire(ctx, nowMS, in)
		}
	case s.phase == phaseFiring:
		if in.recovered {
			e.resolve(ctx, nowMS, in.key, s, in.rule.ChannelIDs, !in.silenced)
			return
		}
		e.renotify(ctx, nowMS, s, in)
	}
}

// fire writes the alert row first; only then does it change memory and notify.
func (e *Engine) fire(ctx context.Context, nowMS int64, in input) {
	a := &store.Alert{
		DeviceID: in.dev.ID, DeviceName: in.dev.Name, Key: in.key, Kind: in.kind, Severity: in.severity,
		Title: in.title, Detail: in.detail, Value: in.value, FiredAt: nowMS,
	}
	if in.kind != "probe" {
		ruleID := in.rule.ID
		a.RuleID = &ruleID
	}
	if !in.silenced {
		a.LastNotifiedAt = nowMS
	}
	id, err := e.insertAlert(ctx, a)
	if err != nil {
		slog.Error("alert: insert failed, will retry next cycle", "key", in.key, "err", err)
		return
	}
	a.ID = id
	e.states[in.key] = &state{phase: phaseFiring, alert: a}
	e.bus.Publish(stream.TopicAlerts, "alert.fired", toAlertJSON(a))
	if !in.silenced {
		e.n.Send(in.rule.ChannelIDs, e.message(notify.EventFired, a, nowMS))
	}
}

// resolve marks the row resolved first; only then does it drop the state and
// notify. A "resolved" notification goes out only for alerts the user was told about.
func (e *Engine) resolve(ctx context.Context, nowMS int64, key string, s *state, channelIDs []int64, notifyUser bool) {
	a := s.alert
	if err := e.resolveAlert(ctx, a.ID, nowMS); err != nil {
		slog.Error("alert: resolve failed, will retry next cycle", "key", key, "err", err)
		return
	}
	delete(e.states, key)
	a.ResolvedAt = &nowMS
	e.bus.Publish(stream.TopicAlerts, "alert.resolved", toAlertJSON(a))
	if notifyUser && a.LastNotifiedAt > 0 {
		e.n.Send(channelIDs, e.message(notify.EventResolved, a, nowMS))
	}
}

// renotify handles a firing alert that is still firing: the catch-up after a
// silence and the periodic repeat.
func (e *Engine) renotify(ctx context.Context, nowMS int64, s *state, in input) {
	if in.silenced {
		return
	}
	a := s.alert
	var event string
	switch {
	case a.LastNotifiedAt == 0:
		event = notify.EventFired // fired inside a silence: tell the user once now
	case a.AckedAt != nil:
		return // acknowledged alerts are not repeated
	case in.rule.RepeatSec > 0 && nowMS-a.LastNotifiedAt >= int64(in.rule.RepeatSec)*1000:
		event = notify.EventRepeat
	default:
		return
	}
	if err := e.st.SetAlertNotified(ctx, a.ID, nowMS); err != nil {
		slog.Error("alert: update last_notified_at failed, will retry next cycle", "key", in.key, "err", err)
		return
	}
	a.LastNotifiedAt = nowMS
	e.n.Send(in.rule.ChannelIDs, e.message(event, a, nowMS))
}

// message builds the notification for an alert. At is always "now", because
// channel signatures are computed from it; the firing time goes into the body.
func (e *Engine) message(event string, a *store.Alert, nowMS int64) notify.Message {
	m := notify.Message{Event: event, Severity: a.Severity, Title: a.Title, Body: a.Detail, Device: a.DeviceName, At: time.UnixMilli(nowMS)}
	switch event {
	case notify.EventResolved:
		lasted := (time.Duration(nowMS-a.FiredAt) * time.Millisecond).Round(time.Second)
		m.Body = fmt.Sprintf("Recovered after %s. %s", lasted, a.Detail)
	case notify.EventRepeat:
		m.Body = a.Detail + "\nFiring since " + time.UnixMilli(a.FiredAt).UTC().Format("2006-01-02 15:04:05") + " UTC"
	}
	if e.publicURL != "" {
		m.URL = strings.TrimRight(e.publicURL, "/") + "/devices/" + strconv.FormatInt(a.DeviceID, 10)
	}
	return m
}
```

写入 `hub/alert/eval.go`：

```go
package alert

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// evalOnce runs one evaluation cycle over every device and its effective rules.
func (e *Engine) evalOnce(ctx context.Context) error {
	nowMS := e.clk.Now().UnixMilli()
	devices, err := e.st.ListDevices(ctx)
	if err != nil {
		return err
	}
	rules, err := e.st.ListAlertRules(ctx)
	if err != nil {
		return err
	}
	silences, err := e.st.ListSilences(ctx)
	if err != nil {
		return err
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range devices {
		dev := &devices[i]
		sil := silenced(silences, dev, nowMS)
		eff := effectiveRules(rules, dev)
		for j := range eff {
			if eff[j].Kind == "metric" {
				e.evalMetric(ctx, nowMS, dev, &eff[j], sil)
			}
		}
	}
	return nil
}

// evalMetric evaluates one metric rule on one device, once per label.
func (e *Engine) evalMetric(ctx context.Context, nowMS int64, dev *store.Device, r *store.AlertRule, sil bool) {
	var series []store.Latest
	if r.Label == "*" {
		series = e.st.LatestLabels(dev.ID, r.Metric)
		sort.Slice(series, func(a, b int) bool { return series[a].Label < series[b].Label })
	} else if l, ok := e.st.LatestValue(dev.ID, r.Metric, r.Label); ok {
		series = []store.Latest{l}
	}
	staleMS := (3 * e.reportInterval).Milliseconds()
	for _, l := range series {
		if nowMS-l.TS > staleMS {
			continue // no data: neither fire nor resolve
		}
		v := l.Value
		e.step(ctx, nowMS, input{
			key: fmt.Sprintf("rule:%d:dev:%d:%s", r.ID, dev.ID, l.Label),
			dev: dev, rule: r, kind: "metric", severity: r.Severity,
			title: metricTitle(r, dev, l.Label), detail: metricDetail(r, l.Label, v), value: &v,
			breach: breached(r, v), recovered: recoveredValue(r, v), silenced: sil,
		})
	}
}

func breached(r *store.AlertRule, v float64) bool {
	if r.Op == "<" {
		return v < r.Threshold
	}
	return v > r.Threshold
}

// recoveredValue applies the hysteresis: with a recover threshold the value
// must cross it strictly; without one, recovery is simply "no longer breached".
func recoveredValue(r *store.AlertRule, v float64) bool {
	if r.RecoverThreshold == nil {
		return !breached(r, v)
	}
	if r.Op == "<" {
		return v > *r.RecoverThreshold
	}
	return v < *r.RecoverThreshold
}

func fmtNum(v float64) string {
	return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64)
}

func metricTitle(r *store.AlertRule, dev *store.Device, label string) string {
	t := r.Name + ": " + dev.Name
	if label != "" {
		t += " (" + label + ")"
	}
	return t
}

func metricDetail(r *store.AlertRule, label string, v float64) string {
	name := r.Metric
	if label != "" {
		name += "{" + label + "}"
	}
	s := fmt.Sprintf("%s = %s (threshold %s %s", name, fmtNum(v), r.Op, fmtNum(r.Threshold))
	if r.DurationSec > 0 {
		s += fmt.Sprintf(" for %ds", r.DurationSec)
	}
	return s + ")"
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./hub/alert -v`
Expected: PASS（任务 11 的 3 个测试，加上本任务的 `TestMetricStateMachine`、`TestFiredAlertAndMessageContent`、`TestLessThanRuleWithoutRecoverThreshold`、`TestNoDataNeitherFiresNorResolves`、`TestDatabaseFirstTransitions`、`TestRestartRecovery`、`TestLoadSeedsDefaultRulesOnce`、`TestSilenceSuppressesAndCatchesUp`、`TestFiredAndResolvedInsideSilenceStaysQuiet`、`TestRepeat`、`TestRulesAtTheSameLevelFireIndependently`、`TestRunEvaluatesEveryTenSeconds`）

排障提示：
- 如果指标类测试全部「不触发」：确认计划 3 的 `Store.Flush` 之后 `LatestValue` 能读到刚写入的值（规格 8.4：`last_ts`、`last_value` 随批次更新到内存缓存）。读不到说明计划 3 的缓存更新时机与规格不符，应修计划 3 而不是改本任务的测试。
- 如果 `TestRunEvaluatesEveryTenSeconds` 超时：确认 `clock.Fake.Advance` 会让已创建的 `Ticker` 的 `C()` 收到一次触发（通道缓冲满时可以丢弃）。该测试只断言「推进 310 秒后有 `alert.fired`」，不依赖触发次数与推进次数一一对应。

- [ ] **Step 5: 提交**

```bash
git add hub/alert/json.go hub/alert/engine.go hub/alert/state.go hub/alert/eval.go hub/alert/testutil_test.go hub/alert/engine_test.go
git commit -m "feat(alert): add engine and state machine for metric rules"
```

---

### Task 13: 告警——离线、探测与孤儿告警清理

**Files:**
- Modify: `hub/alert/eval.go`（整体重写）
- Test: `hub/alert/eval_test.go`

**Interfaces:**
- Consumes：
  - 任务 12（包 `alert`）：`type Engine`（字段 `st *store.Store`、`clk clock.Clock`、`reportInterval time.Duration`、`startedAt time.Time`、`mu sync.Mutex`、`states map[string]*state`）、`type state struct{ phase phase; since int64; alert *store.Alert }`、`phasePending`/`phaseFiring`、`type input struct{ key string; dev *store.Device; rule *store.AlertRule; kind, severity, title, detail string; value *float64; breach, recovered, silenced bool }`、`func (e *Engine) step(ctx context.Context, nowMS int64, in input)`、`func (e *Engine) resolve(ctx context.Context, nowMS int64, key string, s *state, channelIDs []int64, notifyUser bool)`（先写库，成功后删状态、发布 `alert.resolved`；`notifyUser=false` 时不发通知）
  - 任务 11：`func effectiveRules(rules []store.AlertRule, dev *store.Device) []store.AlertRule`（同一 `(kind, metric)` 可返回多条，按 id 升序）、`func silenced(silences []store.Silence, dev *store.Device, nowMS int64) bool`；任务 12：`(*Engine).load` 中调用的 `func seedDefaultRules(ctx context.Context, st *store.Store, nowMS int64) error`
  - 包 `store`（计划 3）：`ListDevices`、`LatestValue`、`LatestLabels`、`type Probe struct{ ID, DeviceID int64; Name, Kind, Target string; …; Severity string; Enabled bool; … }`、`func (s *Store) ListProbes(ctx context.Context, deviceID int64) ([]Probe, error)`（`deviceID=0` 表示全部）
  - 包 `store`（任务 2、3）：`ListAlertRules`、`ListSilences`、`func (s *Store) RecentProbeOK(ctx context.Context, probeID int64, n int) ([]bool, error)`（最新的在前）
  - 测试辅助（`hub/alert/testutil_test.go`、`engine_test.go`）：`newEngEnv`、`engEnv` 的 `device`/`setLastSeen`/`sample`/`rule`/`tick`/`firing`/`all`/`nextEvent`/`exec` 方法与字段 `st`、`clk`、`bus`、`eng`、`out`，`eventsOf`、`fakeSender`、`f64`
- Produces（包 `alert`，包内）：
  - `const startupGrace = 120 * time.Second`
  - `evalOnce` 的完整版：指标、离线、探测三类规则，加孤儿清理
  - `func (e *Engine) evalMetric(ctx context.Context, nowMS int64, dev *store.Device, r *store.AlertRule, sil bool, live map[string]bool)`（比任务 12 多一个 `live` 参数）
  - `func (e *Engine) evalOffline(ctx context.Context, nowMS int64, dev *store.Device, r *store.AlertRule, sil, inGrace bool, live map[string]bool)`
  - `func (e *Engine) evalProbes(ctx context.Context, nowMS int64, dev *store.Device, r *store.AlertRule, probes []store.Probe, sil bool, live map[string]bool)`
  - `func (e *Engine) sweep(ctx context.Context, nowMS int64, live map[string]bool)`
  - `func stricter(cur, r *store.AlertRule) *store.AlertRule`（阈值更小的那条；相同时保留先到的）

行为定义：

- **同层多条规则**：`effectiveRules` 对同一 `(kind, metric)` 可能返回多条。指标规则逐条独立求值（去重键含 `rule_id`，互不干扰）。离线和探测的去重键不含 `rule_id`（每台设备、每个探测只有一条告警），所以同层有多条离线或探测规则时，由**阈值最小**（最先触发）的一条决定，阈值相同取 id 最小的；其余几条对该设备不起作用（见「规格澄清」第 10 条）。
- **离线**（去重键 `offline:dev:<device_id>`）：`now − last_seen > threshold 秒` 即触发（严格大于）；`last_seen == 0`（从未上线）不触发；`last_seen` 更新后不再满足即恢复。引擎创建后的前 120 秒（`startupGrace`）不求值离线规则，但已有的离线告警保持原状（不触发、不恢复、不被清理）。
- **探测**（去重键 `probe:<probe_id>`）：对设备上每个**启用的**探测，取最近 `threshold`（取整，至少 1）次结果：全部失败且数量够 → 触发；最近一次成功 → 恢复；其他情况保持原状。告警级别取探测自身的 `severity`，`rule_id` 为 NULL；重发间隔和渠道取生效的 probe 规则。没有任何结果的探测不求值。
  连续失败次数直接从 `probe_results_raw` 读，不在内存里计数——这样重启不丢计数，断线补传的多条结果也不会漏数。
- **孤儿清理**：每个周期记录「本周期仍然有主的键」（`live`）。周期末，内存中不在 `live` 里的状态：`pending` 直接丢弃；`firing` 调用 `resolve(…, notifyUser=false)` 标记恢复，不发通知。这统一覆盖了：设备被删除（`alerts` 行已被外键级联删掉，`ResolveAlert` 是空操作）、探测被删除或禁用、规则被删除或禁用、规则被更具体的规则取代。
- 一个键「有主」的条件：指标规则写明标签时，键 `rule:<id>:dev:<id>:<label>` 恒有主（即使序列暂时没有数据）；标签为 `*` 时，当前缓存里的每个标签有主，另外内存中已有的同前缀状态也算有主（序列缓存里暂时没有它时不误清理）。离线键在规则生效期间恒有主。探测键在探测存在且启用、probe 规则生效时有主。

- [ ] **Step 1: 写失败的测试**

写入 `hub/alert/eval_test.go`：

```go
package alert

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/store"
)

func (e *engEnv) probe(id, dev int64, name, severity string, enabled bool) {
	e.t.Helper()
	e.exec(`INSERT INTO probes(id,device_id,name,kind,target,severity,enabled,created_at) VALUES(?,?,?,'http','https://example.com/',?,?,1)`,
		id, dev, name, severity, enabled)
}

// probeResult records one result at the current fake time, then moves the clock 10s on.
func (e *engEnv) probeResult(id int64, ok bool) {
	e.t.Helper()
	e.exec(`INSERT INTO probe_results_raw(probe_id,ts,ok,latency_ms,detail) VALUES(?,?,?,0,'')`, id, e.clk.Now().UnixMilli(), ok)
	e.clk.Advance(10 * time.Second)
}

func TestOffline(t *testing.T) {
	e := newEngEnv(t)
	never := e.device("never-seen", "")
	dev := e.device("web-2", "")
	ruleID := e.rule(store.AlertRule{Name: "Device offline", Kind: "offline", Label: "*", Threshold: 90, Severity: "critical"})
	start := e.clk.Now().UnixMilli()
	e.setLastSeen(dev, start-200_000)

	steps := []struct {
		note       string
		advance    time.Duration
		lastSeen   int64 // relative to now, in seconds; 0 = leave unchanged
		wantFiring int
		wantSent   []string
	}{
		{"startup grace: no verdict yet", 0, 0, 0, nil},
		{"still inside the 120s grace", 119 * time.Second, 0, 0, nil},
		{"grace over: judged on the real last_seen", time.Second, 0, 1, []string{"fired"}},
		{"still offline: one alert only", 10 * time.Second, 0, 1, nil},
		{"reported 1s ago: resolved", 10 * time.Second, -1, 0, []string{"resolved"}},
		{"89s later the gap is exactly the 90s threshold: not offline", 89 * time.Second, 0, 0, nil},
		{"one second past the threshold", time.Second, 0, 1, []string{"fired"}},
	}
	for _, s := range steps {
		e.clk.Advance(s.advance)
		if s.lastSeen != 0 {
			e.setLastSeen(dev, e.clk.Now().UnixMilli()+s.lastSeen*1000)
		}
		e.tick()
		if got := len(e.firing()); got != s.wantFiring {
			t.Fatalf("%s: %d firing, want %d", s.note, got, s.wantFiring)
		}
		if got := eventsOf(e.out.take()); !reflect.DeepEqual(got, append([]string{}, s.wantSent...)) {
			t.Fatalf("%s: sent %v, want %v", s.note, got, s.wantSent)
		}
	}

	all := e.all()
	first := all[len(all)-1]
	if first.Key != fmt.Sprintf("offline:dev:%d", dev) || first.Kind != "offline" || first.Severity != "critical" ||
		first.RuleID == nil || *first.RuleID != ruleID || first.Value != nil ||
		first.Title != "Device offline: web-2" || first.Detail != "No report for 320s (threshold 90s)" {
		t.Fatalf("unexpected offline alert: %+v", first)
	}
	for _, a := range all {
		if a.DeviceID == never {
			t.Fatalf("a device that never connected was reported offline: %+v", a)
		}
	}
}

func TestOfflineAlertSurvivesRestartGrace(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-2", "")
	e.rule(store.AlertRule{Name: "Device offline", Kind: "offline", Label: "*", Threshold: 90, Severity: "critical"})
	e.setLastSeen(dev, e.clk.Now().UnixMilli()-200_000)
	e.clk.Advance(120 * time.Second)
	e.tick()
	if len(e.firing()) != 1 {
		t.Fatal("setup: device should be offline")
	}
	e.out.take()

	// Restart: the new engine is in its grace period and must leave the alert alone.
	eng2 := NewEngine(e.st, nil, nil, e.bus, e.clk, "")
	out2 := &fakeSender{}
	eng2.n = out2
	if err := eng2.load(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.setLastSeen(dev, e.clk.Now().UnixMilli()) // the agent reconnected at once
	if err := eng2.evalOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(e.firing()) != 1 || len(out2.take()) != 0 {
		t.Fatal("offline alert was touched during the startup grace")
	}
	e.clk.Advance(120 * time.Second)
	e.setLastSeen(dev, e.clk.Now().UnixMilli())
	if err := eng2.evalOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := eventsOf(out2.take()); len(e.firing()) != 0 || !reflect.DeepEqual(got, []string{"resolved"}) {
		t.Fatalf("offline alert not resolved after the grace: sent %v", got)
	}
}

func TestProbeConsecutiveFailures(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "Probe failed", Kind: "probe", Label: "*", Threshold: 3, Severity: "warning", ChannelIDs: []int64{4}})
	e.probe(11, dev, "web-http", "critical", true)
	e.probe(12, dev, "disabled-probe", "warning", false)
	for i := 0; i < 5; i++ {
		e.exec(`INSERT INTO probe_results_raw(probe_id,ts,ok,latency_ms,detail) VALUES(12,?,0,0,'')`, int64(i+1))
	}

	steps := []struct {
		note       string
		ok         bool
		wantFiring int
		wantSent   []string
	}{
		{"first failure", false, 0, nil},
		{"second failure", false, 0, nil},
		{"a success breaks the streak", true, 0, nil},
		{"failure 1 of a new streak", false, 0, nil},
		{"failure 2", false, 0, nil},
		{"failure 3 fires", false, 1, []string{"fired"}},
		{"failure 4: still one alert", false, 1, nil},
		{"one success resolves", true, 0, []string{"resolved"}},
		{"a single failure afterwards is not enough", false, 0, nil},
	}
	for _, s := range steps {
		e.probeResult(11, s.ok)
		e.tick()
		if got := len(e.firing()); got != s.wantFiring {
			t.Fatalf("%s: %d firing, want %d", s.note, got, s.wantFiring)
		}
		sent := e.out.take()
		if got := eventsOf(sent); !reflect.DeepEqual(got, append([]string{}, s.wantSent...)) {
			t.Fatalf("%s: sent %v, want %v", s.note, got, s.wantSent)
		}
		for _, m := range sent {
			if !reflect.DeepEqual(m.IDs, []int64{4}) {
				t.Fatalf("%s: channels %v, want the probe rule's [4]", s.note, m.IDs)
			}
		}
	}
	all := e.all()
	if len(all) != 1 {
		t.Fatalf("alerts: %+v", all)
	}
	a := all[0]
	if a.Key != "probe:11" || a.Kind != "probe" || a.RuleID != nil || a.Severity != "critical" ||
		a.Title != "Probe failed: web-http @ web-1" || a.Detail != "http probe https://example.com/ failed 3 times in a row" {
		t.Fatalf("unexpected probe alert: %+v", a)
	}
}

func TestStrictestOfflineAndProbeRuleDecides(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "Offline (slow)", Kind: "offline", Label: "*", Threshold: 300, Severity: "warning"})
	fast := e.rule(store.AlertRule{Name: "Offline (fast)", Kind: "offline", Label: "*", Threshold: 90, Severity: "critical"})
	e.rule(store.AlertRule{Name: "Probe failed (5x)", Kind: "probe", Label: "*", Threshold: 5})
	e.rule(store.AlertRule{Name: "Probe failed (2x)", Kind: "probe", Label: "*", Threshold: 2})
	e.probe(1, dev, "homepage", "warning", true)
	e.clk.Advance(120 * time.Second) // past the startup grace

	// Two failures in a row and 100s without a report: only the stricter rule of
	// each kind is over its threshold, and each kind yields exactly one alert.
	e.probeResult(1, false)
	e.probeResult(1, false)
	e.setLastSeen(dev, e.clk.Now().UnixMilli()-100_000)
	e.tick()

	firing := e.firing()
	if len(firing) != 2 {
		t.Fatalf("%d firing alerts, want one offline and one probe alert: %+v", len(firing), firing)
	}
	for _, a := range firing {
		switch a.Kind {
		case "offline":
			if a.RuleID == nil || *a.RuleID != fast || a.Severity != "critical" || a.Title != "Offline (fast): web-1" {
				t.Errorf("offline alert not driven by the stricter rule: %+v", a)
			}
		case "probe":
			if a.Title != "Probe failed (2x): homepage @ web-1" {
				t.Errorf("probe alert not driven by the stricter rule: %+v", a)
			}
		default:
			t.Errorf("unexpected alert: %+v", a)
		}
	}
	if got := eventsOf(e.out.take()); len(got) != 2 {
		t.Fatalf("sent %v, want two fired notifications", got)
	}
}

func TestSweepResolvesOrphansSilently(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	gone := e.device("gone-1", "")
	cpuRule := e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90})
	e.rule(store.AlertRule{Name: "High memory usage", Kind: "metric", Metric: "mem.usage", Label: "", Threshold: 90, DurationSec: 300})
	e.rule(store.AlertRule{Name: "Disk almost full", Kind: "metric", Metric: "disk.usage", Label: "*", Threshold: 90})
	e.rule(store.AlertRule{Name: "Probe failed", Kind: "probe", Label: "*", Threshold: 1})
	e.probe(21, dev, "deleted-later", "warning", true)
	e.probe(22, dev, "disabled-later", "warning", true)

	e.sample(dev, "cpu.usage", "", 95)
	e.sample(dev, "mem.usage", "", 95) // pending for 300s
	e.sample(dev, "disk.usage", "/data", 95)
	e.sample(gone, "cpu.usage", "", 95)
	e.exec(`INSERT INTO probe_results_raw(probe_id,ts,ok,latency_ms,detail) VALUES(21,1,0,0,''),(22,1,0,0,'')`)
	e.tick()
	if got := len(e.firing()); got != 5 {
		t.Fatalf("setup: %d firing alerts, want 5", got)
	}
	if got := len(e.eng.states); got != 6 {
		t.Fatalf("setup: %d states, want 6 (5 firing + 1 pending)", got)
	}
	e.out.take()
	for i := 0; i < 5; i++ {
		e.nextEvent()
	}

	// Nothing changed and the disk series went stale (no sample for 100s): nothing is swept.
	e.clk.Advance(100 * time.Second)
	e.sample(dev, "cpu.usage", "", 95)
	e.sample(dev, "mem.usage", "", 95)
	e.sample(gone, "cpu.usage", "", 95)
	e.tick()
	if got := len(e.firing()); got != 5 {
		t.Fatalf("a live alert was swept: %d firing", got)
	}

	e.exec(`DELETE FROM probes WHERE id=21`)
	e.exec(`UPDATE probes SET enabled=0 WHERE id=22`)
	e.exec(`DELETE FROM devices WHERE id=?`, gone)
	if err := e.st.DeleteAlertRule(context.Background(), cpuRule); err != nil {
		t.Fatal(err)
	}
	e.exec(`UPDATE alert_rules SET enabled=0 WHERE metric='mem.usage'`)
	e.tick()

	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("orphan cleanup must not notify: %+v", sent)
	}
	firing := e.firing()
	if len(firing) != 1 || firing[0].Title != "Disk almost full: web-1 (/data)" {
		t.Fatalf("firing after cleanup: %+v", firing)
	}
	if got := len(e.eng.states); got != 1 {
		t.Fatalf("%d states left, want only the disk alert", got)
	}
	resolved := 0
	for i := 0; i < 4; i++ {
		if ev := e.nextEvent(); ev.Name == "alert.resolved" {
			resolved++
		}
	}
	if resolved != 4 {
		t.Fatalf("%d alert.resolved events, want 4", resolved)
	}
}

func TestMoreSpecificRuleReplacesAlert(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90})
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	e.out.take()

	// A device-level override with a higher threshold takes over: the old alert
	// ends quietly and the value no longer breaches.
	e.rule(store.AlertRule{Name: "High CPU usage (web-1)", ScopeType: "device", ScopeValue: fmt.Sprint(dev), Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 98})
	e.clk.Advance(10 * time.Second)
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	if len(e.firing()) != 0 || len(e.out.take()) != 0 {
		t.Fatal("alert of the superseded rule was not resolved quietly")
	}
	e.clk.Advance(10 * time.Second)
	e.sample(dev, "cpu.usage", "", 99)
	e.tick()
	sent := e.out.take()
	if len(sent) != 1 || sent[0].Msg.Event != notify.EventFired || sent[0].Msg.Title != "High CPU usage (web-1): web-1" {
		t.Fatalf("override rule did not fire: %+v", sent)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./hub/alert -run 'TestOffline|TestProbe|TestSweep|TestMoreSpecific' -v`
Expected: FAIL——`TestOffline`、`TestOfflineAlertSurvivesRestartGrace`、`TestProbeConsecutiveFailures`、`TestStrictestOfflineAndProbeRuleDecides`、`TestSweepResolvesOrphansSilently`、`TestMoreSpecificRuleReplacesAlert` 均断言失败（离线与探测规则尚未求值，孤儿未清理）

- [ ] **Step 3: 实现**

写入 `hub/alert/eval.go`：

```go
package alert

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// startupGrace is how long after start offline rules are not judged, so that
// agents get a chance to reconnect after a hub restart.
const startupGrace = 120 * time.Second

// evalOnce runs one evaluation cycle over every device and its effective rules.
func (e *Engine) evalOnce(ctx context.Context) error {
	now := e.clk.Now()
	nowMS := now.UnixMilli()
	devices, err := e.st.ListDevices(ctx)
	if err != nil {
		return err
	}
	rules, err := e.st.ListAlertRules(ctx)
	if err != nil {
		return err
	}
	silences, err := e.st.ListSilences(ctx)
	if err != nil {
		return err
	}
	probes, err := e.st.ListProbes(ctx, 0)
	if err != nil {
		return err
	}
	probesByDev := map[int64][]store.Probe{}
	for _, p := range probes {
		probesByDev[p.DeviceID] = append(probesByDev[p.DeviceID], p)
	}
	inGrace := now.Sub(e.startedAt) < startupGrace

	e.mu.Lock()
	defer e.mu.Unlock()
	live := map[string]bool{} // keys that still have an owner in this cycle
	for i := range devices {
		dev := &devices[i]
		sil := silenced(silences, dev, nowMS)
		eff := effectiveRules(rules, dev)
		// Metric rules are evaluated one by one. Offline and probe alerts have
		// dedup keys without a rule id (one alert per device or per probe), so
		// of several such rules at the same level the strictest one decides.
		var offline, probe *store.AlertRule
		for j := range eff {
			r := &eff[j]
			switch r.Kind {
			case "metric":
				e.evalMetric(ctx, nowMS, dev, r, sil, live)
			case "offline":
				offline = stricter(offline, r)
			case "probe":
				probe = stricter(probe, r)
			}
		}
		if offline != nil {
			e.evalOffline(ctx, nowMS, dev, offline, sil, inGrace, live)
		}
		if probe != nil {
			e.evalProbes(ctx, nowMS, dev, probe, probesByDev[dev.ID], sil, live)
		}
	}
	e.sweep(ctx, nowMS, live)
	return nil
}

// stricter picks the rule with the lower threshold (fewer seconds without a
// report, fewer consecutive failures). On a tie the rule seen first wins, which
// is the one with the lower id because effectiveRules sorts by id.
func stricter(cur, r *store.AlertRule) *store.AlertRule {
	if cur == nil || r.Threshold < cur.Threshold {
		return r
	}
	return cur
}

// evalMetric evaluates one metric rule on one device, once per label.
func (e *Engine) evalMetric(ctx context.Context, nowMS int64, dev *store.Device, r *store.AlertRule, sil bool, live map[string]bool) {
	prefix := fmt.Sprintf("rule:%d:dev:%d:", r.ID, dev.ID)
	var series []store.Latest
	if r.Label == "*" {
		series = e.st.LatestLabels(dev.ID, r.Metric)
		sort.Slice(series, func(a, b int) bool { return series[a].Label < series[b].Label })
		// A state whose series is missing from the cache still belongs to this rule.
		for key := range e.states {
			if strings.HasPrefix(key, prefix) {
				live[key] = true
			}
		}
	} else {
		live[prefix+r.Label] = true
		if l, ok := e.st.LatestValue(dev.ID, r.Metric, r.Label); ok {
			series = []store.Latest{l}
		}
	}
	staleMS := (3 * e.reportInterval).Milliseconds()
	for _, l := range series {
		key := prefix + l.Label
		live[key] = true
		if nowMS-l.TS > staleMS {
			continue // no data: neither fire nor resolve
		}
		v := l.Value
		e.step(ctx, nowMS, input{
			key: key, dev: dev, rule: r, kind: "metric", severity: r.Severity,
			title: metricTitle(r, dev, l.Label), detail: metricDetail(r, l.Label, v), value: &v,
			breach: breached(r, v), recovered: recoveredValue(r, v), silenced: sil,
		})
	}
}

// evalOffline fires when the device has not reported for more than the rule's
// threshold in seconds. Devices that never connected are ignored.
func (e *Engine) evalOffline(ctx context.Context, nowMS int64, dev *store.Device, r *store.AlertRule, sil, inGrace bool, live map[string]bool) {
	key := fmt.Sprintf("offline:dev:%d", dev.ID)
	live[key] = true
	if inGrace || dev.LastSeen == 0 {
		return
	}
	gapMS := nowMS - dev.LastSeen
	offline := float64(gapMS) > r.Threshold*1000
	e.step(ctx, nowMS, input{
		key: key, dev: dev, rule: r, kind: "offline", severity: r.Severity,
		title:  r.Name + ": " + dev.Name,
		detail: fmt.Sprintf("No report for %ds (threshold %ss)", gapMS/1000, fmtNum(r.Threshold)),
		breach: offline, recovered: !offline, silenced: sil,
	})
}

// evalProbes fires for each enabled probe whose latest N results all failed,
// N being the rule's threshold, and resolves on the first success.
func (e *Engine) evalProbes(ctx context.Context, nowMS int64, dev *store.Device, r *store.AlertRule, probes []store.Probe, sil bool, live map[string]bool) {
	need := int(r.Threshold)
	if need < 1 {
		need = 1
	}
	for i := range probes {
		p := &probes[i]
		if !p.Enabled {
			continue
		}
		key := fmt.Sprintf("probe:%d", p.ID)
		live[key] = true
		recent, err := e.st.RecentProbeOK(ctx, p.ID, need)
		if err != nil {
			slog.Error("alert: reading probe results failed", "probe", p.ID, "err", err)
			continue
		}
		if len(recent) == 0 {
			continue
		}
		allFailed := len(recent) == need
		for _, ok := range recent {
			if ok {
				allFailed = false
			}
		}
		e.step(ctx, nowMS, input{
			key: key, dev: dev, rule: r, kind: "probe", severity: p.Severity,
			title:  r.Name + ": " + p.Name + " @ " + dev.Name,
			detail: fmt.Sprintf("%s probe %s failed %d times in a row", p.Kind, p.Target, need),
			breach: allFailed, recovered: recent[0], silenced: sil,
		})
	}
}

// sweep ends every state whose owner (device, probe or effective rule) is gone:
// pending states are dropped, firing alerts are resolved without a notification.
func (e *Engine) sweep(ctx context.Context, nowMS int64, live map[string]bool) {
	for key, s := range e.states {
		if live[key] {
			continue
		}
		if s.phase == phasePending {
			delete(e.states, key)
			continue
		}
		e.resolve(ctx, nowMS, key, s, nil, false)
	}
}

func breached(r *store.AlertRule, v float64) bool {
	if r.Op == "<" {
		return v < r.Threshold
	}
	return v > r.Threshold
}

// recoveredValue applies the hysteresis: with a recover threshold the value
// must cross it strictly; without one, recovery is simply "no longer breached".
func recoveredValue(r *store.AlertRule, v float64) bool {
	if r.RecoverThreshold == nil {
		return !breached(r, v)
	}
	if r.Op == "<" {
		return v > *r.RecoverThreshold
	}
	return v < *r.RecoverThreshold
}

func fmtNum(v float64) string {
	return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64)
}

func metricTitle(r *store.AlertRule, dev *store.Device, label string) string {
	t := r.Name + ": " + dev.Name
	if label != "" {
		t += " (" + label + ")"
	}
	return t
}

func metricDetail(r *store.AlertRule, label string, v float64) string {
	name := r.Metric
	if label != "" {
		name += "{" + label + "}"
	}
	s := fmt.Sprintf("%s = %s (threshold %s %s", name, fmtNum(v), r.Op, fmtNum(r.Threshold))
	if r.DurationSec > 0 {
		s += fmt.Sprintf(" for %ds", r.DurationSec)
	}
	return s + ")"
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./hub/alert -v`
Expected: PASS（本任务 6 个新测试，加上任务 11、12 的全部测试）

- [ ] **Step 5: 提交**

```bash
git add hub/alert/eval.go hub/alert/eval_test.go
git commit -m "feat(alert): evaluate offline and probe rules and sweep orphaned alerts"
```

---

### Task 14: 路由——告警列表与确认、规则增删改查（含 OpenAPI 与契约测试）

**Files:**
- Create: `hub/alert/routes.go`
- Create: `hub/alert/routes_alerts.go`
- Create: `hub/alert/routes_rules.go`
- Create: `hub/alert/apitest_test.go`
- Test: `hub/alert/routes_alerts_rules_test.go`
- Modify: `proto/openapi.yaml`（在 `paths` 和 `components.schemas` 下追加；不改已有内容）

**Interfaces:**
- Consumes：
  - 包 `api`（计划 4）：`type Server`、`func New(d Deps) *Server`、`type Deps struct{ Store *store.Store; Ingest *ingest.Hub; Bus *stream.Bus; Secret *secret.Box; Clock clock.Clock; Config *config.Config }`、`func (s *Server) Handler() http.Handler`、`func (s *Server) Handle(pattern string, min auth.Role, h HandlerFunc)`（pattern 形如 `"GET /api/v1/rules"`，带角色校验和统一错误处理）、`type HandlerFunc func(w http.ResponseWriter, r *http.Request) error`、`func WriteJSON(w http.ResponseWriter, status int, v any)`、`func Error(status int, code, message string) error`、`func DecodeJSON(r *http.Request, v any) error`（限制 1MiB，拒绝未知字段）、`func (s *Server) Audit(r *http.Request, action, target string, detail any)`
  - 包 `auth`（计划 4）：`type Role string`、`RoleViewer`/`RoleOperator`/`RoleAdmin`、`func (r Role) AtLeast(min Role) bool`（规格第 19 节）、`type Principal struct{ UserID int64; Username string; Role Role; ViaToken, ReadOnly bool }`、`func FromContext(ctx context.Context) (*Principal, bool)`
  - 包 `ingest`（计划 3）：`func New(o Options) *Hub`、`type Options struct{ Store *store.Store; Clock clock.Clock; ReportInterval time.Duration; HubVersion string; … }`、`func NewToken(prefix string) (plain string, hash string)`
  - 包 `secret`（计划 3）：`func Open(dataDir string, envKey string) (*Box, error)`；包 `config`（计划 3）：`type Config`（测试里只用零值 `&config.Config{}`）
  - 包 `validate`（计划 1，`github.com/tsix2019/omniviewplus/proto/validate`）：`func MetricName(s string) bool`
  - 包 `store`：`GetDevice(ctx, id) (*Device, error)`（不存在返回 `ErrNotFound`）、`ListChannels`、`AlertRule` 及其 `Create/Update/Delete/Get/List` 方法、`Alert`、`AlertFilter`、`ListAlerts`、`AckAlert`、`GetAlert`、`ErrNotFound`
  - 包 `notify`：`func ValidSeverity(s string) bool`、`func NewDispatcher(st *store.Store, box *secret.Box, clk clock.Clock) *Dispatcher`、`func (d *Dispatcher) Close()`
  - 任务 12（包 `alert`）：`Engine`（字段 `st`、`clk`、`mu`、`states`、`n`）、`alertJSON`、`toAlertJSON`；测试辅助 `newEngEnv`、`engEnv`（字段 `t`、`st`、`clk`、`bus`、`eng`、`out`；方法 `device`、`sample`、`rule`、`tick`、`exec`、`firing`）、`fakeSender`、`eventsOf`
  - `proto/openapi.yaml`（计划 4，规格 19.3）中的公共部分：错误结构 `#/components/schemas/Error`（`{"error":{"code","message"}}`）、分页参数 `#/components/parameters/Limit` 与 `#/components/parameters/Cursor`；OpenAPI 3.0，路径写全
  - 包 `hubtest`（计划 4，规格 19.3，`github.com/tsix2019/omniviewplus/hub/hubtest`）：`func New(t testing.TB, tweak ...func(*config.Config)) *Env`；`type Env struct{ Server *api.Server; Handler http.Handler; Store *store.Store; Clock *clock.Fake; Bus *stream.Bus; Secret *secret.Box; Ingest *ingest.Hub; Config *config.Config; Dir string }`；`func (e *Env) Do(role auth.Role, method, path string, body any) *Response`（Bearer 令牌认证，非 GET 请求自动带 `Content-Type: application/json`，按 `proto/openapi.yaml` 校验响应）；`type Response struct{ Status int; Header http.Header; Body []byte }`；角色 `auth.RoleViewer`/`RoleOperator`/`RoleAdmin`、`hubtest.ReadOnly`（read 范围令牌，属于 admin）、`hubtest.Anonymous`（不带凭据）；三个用户的用户名就是角色名 `admin`、`operator`、`viewer`
  - 包 `stream`（规格 19.3）：`const TopicAlerts = "alerts"`
- Produces：
  - `func (e *Engine) RegisterRoutes(s *api.Server)`（规格第 19 节；本任务注册 alerts 与 rules 路由，任务 15 追加 channels 与 silences）
  - 包内辅助（任务 15 使用）：
    - `type listJSON[T any] struct{ Items []T `json:"items"`; NextCursor *string `json:"next_cursor"` }`（`nil` 序列化为 `null`，表示没有下一页；不分页的列表恒为 `nil`）
    - `func pathID(r *http.Request) (int64, error)`（非正整数返回 404 `not_found`）
    - `func badRequest(format string, args ...any) error`（400 `bad_request`）
    - `func notFound(what string) error`（404 `not_found`）
    - `func username(r *http.Request) string`
    - `func (e *Engine) checkScope(ctx context.Context, scopeType, scopeValue string) (string, error)`（校验并返回规范化的 `scope_value`）
  - 测试辅助（`hub/alert/apitest_test.go`，任务 15 复用）：
    - `type apiEnv struct{ *engEnv; h *hubtest.Env }`
    - `func newAPIEnv(t *testing.T) *apiEnv`（`hubtest.New(t)` 的存储、假时钟、总线、`Server` 上装一个真实 `Dispatcher` 和引擎并 `RegisterRoutes(h.Server)`；`eng.n` 仍是 `fakeSender`）
    - `func (e *apiEnv) call(role auth.Role, method, path string, body any) *hubtest.Response`（即 `hubtest.Env.Do`：`body` 可为 nil、`string`（原样发送）或可序列化为 JSON 的值；响应不符合 `openapi.yaml` 时 `Do` 自己 `t.Errorf`）
    - `func into[T any](t *testing.T, rec *hubtest.Response, wantStatus int) T`
    - `func (e *apiEnv) auditCount(action string) int`
    - `type roleCase struct{ method, path string; body any; min auth.Role }`、`func (e *apiEnv) checkRoles(cases []roleCase)`（匿名 401；低于最低角色 403；达到最低角色不得是 401/403；`hubtest.ReadOnly` 对非 GET 请求 403、对 GET 请求放行）

接口行为（JSON 结构以 Step 2 的 OpenAPI 片段为准）：

| 路由 | 最低角色 | 成功 | 说明 |
|---|---|---|---|
| `GET /api/v1/alerts?state=&device=&limit=&cursor=` | viewer | 200 `AlertList` | `state` 取 `firing`/`resolved`/`all`，缺省 `all`；按 id 降序；`limit` 缺省 50、最大 200；`cursor` 是上一页返回的 `next_cursor`，没有下一页时 `next_cursor` 为 `null` |
| `POST /api/v1/alerts/{id}/ack` | operator | 200 `Alert` | 无请求体；记录 `acked_by`（当前用户名）、`acked_at`；重复确认会覆盖；已确认的告警不再重发（但恢复时仍通知）；审计 `alert.ack` |
| `GET /api/v1/rules` | viewer | 200 `RuleList` | 全部规则（含禁用），不分页，`next_cursor` 恒为 `null` |
| `POST /api/v1/rules` | operator | 201 `Rule` | 审计 `rule.create` |
| `PUT /api/v1/rules/{id}` | operator | 200 `Rule` | 整体替换（`created_at` 不变）；审计 `rule.update` |
| `DELETE /api/v1/rules/{id}` | operator | 204 | 审计 `rule.delete`；该规则进行中的告警在下个求值周期静默恢复 |

CSRF 提醒（规格 19.3）：Cookie 会话下，没有请求体的变更请求（本计划里是 `POST /alerts/{id}/ack`、`POST /channels/{id}/test` 和三个 `DELETE`）也必须带 `Content-Type: application/json`，否则被计划 4 的中间件拒绝。处理器不读取这些请求的正文；这条要求已写进对应操作的 OpenAPI 描述，供计划 6 的前端遵守。用 API 令牌的请求不受此限。

规则校验（不通过返回 400 `bad_request`）：
- `name`：去首尾空白后 1–100 字节。
- `scope_type`：`global`（`scope_value` 必须为空）、`group`（`scope_value` 1–64 字节）、`device`（`scope_value` 是已存在设备的十进制 ID）。
- `kind=metric`：`metric` 须通过 `validate.MetricName`；`label` 最长 128 字节，`"*"` 表示每个标签分别求值，空串表示无标签序列；`op` 为 `>` 或 `<`（缺省 `>`）；有 `recover_threshold` 时，`>` 规则要求它 ≤ `threshold`，`<` 规则要求它 ≥ `threshold`。
- `kind=offline`：`threshold` 是秒数，须 ≥ 1。`kind=probe`：`threshold` 是连续失败次数，须为 1–100 的整数。这两类规则的 `metric`、`label`、`op`、`recover_threshold` 被忽略并存为 `""`、`"*"`、`">"`、NULL。
- `duration_sec` 0–86400；`repeat_sec` 0–604800（缺省 1800，0 表示不重发）；`severity` 为 `info`/`warning`/`critical`（缺省 `warning`）；`enabled` 缺省 `true`。
- `channel_ids` 里的每个 ID 必须是已存在的渠道；空数组表示全部启用渠道。
- 同一范围下允许有多条相同 `(kind, metric)` 的规则（规格 9.1：同层全部生效、各自独立求值，例如同一指标的 warning 与 critical 两档），接口不做重复检查。

- [ ] **Step 1: 核对计划 4 留下的 OpenAPI 公共部分**

规格 19.3 已确认：OpenAPI 为 3.0，路径写全（`/api/v1/...`），公共组件名为 `Error`、`Limit`、`Cursor`；路由测试用共享装配包 `hub/hubtest`，它的 `Do` 会按 `proto/openapi.yaml` 校验每个响应——所以**必须先做 Step 2 把路径写进 `openapi.yaml`，再写 Step 3 的测试**。

确认 `proto/openapi.yaml` 里确实有这三个公共组件（规格 19.3 已定名，本计划的片段直接引用）：

Run: `grep -nE '^openapi:|^    (Error|Limit|Cursor):' proto/openapi.yaml`
Expected: 一行 `openapi: 3.0.x`，以及 `Error`（在 `components.schemas` 下）、`Limit`、`Cursor`（在 `components.parameters` 下）各一行

鉴权由文档级的 `security` 统一声明（本计划的操作不单独写 `security`）；角色要求用扩展字段 `x-min-role` 标注，供文档站展示。

- [ ] **Step 2: 向 `proto/openapi.yaml` 追加 alerts 与 rules 的路径和结构**

在顶层 `paths:` 映射下追加（缩进 2 个空格，与已有路径对齐）：

```yaml
  /api/v1/alerts:
    get:
      tags: [alerts]
      operationId: listAlerts
      summary: List alerts, newest first
      x-min-role: viewer
      parameters:
        - name: state
          in: query
          schema: { type: string, enum: [firing, resolved, all], default: all }
        - name: device
          in: query
          description: Only alerts of this device id.
          schema: { type: integer, format: int64, minimum: 1 }
        - $ref: '#/components/parameters/Limit'
        - $ref: '#/components/parameters/Cursor'
      responses:
        '200':
          description: One page of alerts.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/AlertList' }
        default:
          description: Error.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Error' }
  /api/v1/alerts/{id}/ack:
    post:
      tags: [alerts]
      operationId: ackAlert
      summary: Acknowledge an alert (stops repeat notifications)
      description: 'No request body. Cookie-session clients must still send Content-Type: application/json (CSRF rule).'
      x-min-role: operator
      parameters:
        - { name: id, in: path, required: true, schema: { type: integer, format: int64, minimum: 1 } }
      responses:
        '200':
          description: The acknowledged alert.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Alert' }
        default:
          description: Error.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Error' }
  /api/v1/rules:
    get:
      tags: [rules]
      operationId: listRules
      summary: List all alert rules
      x-min-role: viewer
      responses:
        '200':
          description: Every rule, enabled or not. Not paginated; next_cursor is always null.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/RuleList' }
        default:
          description: Error.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Error' }
    post:
      tags: [rules]
      operationId: createRule
      summary: Create an alert rule
      description: Several rules may share a scope, kind and metric (for example a warning and a critical threshold); each is evaluated on its own.
      x-min-role: operator
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: '#/components/schemas/RuleInput' }
      responses:
        '201':
          description: The created rule.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Rule' }
        default:
          description: Error (400 bad_request).
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Error' }
  /api/v1/rules/{id}:
    put:
      tags: [rules]
      operationId: updateRule
      summary: Replace an alert rule
      x-min-role: operator
      parameters:
        - { name: id, in: path, required: true, schema: { type: integer, format: int64, minimum: 1 } }
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: '#/components/schemas/RuleInput' }
      responses:
        '200':
          description: The updated rule.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Rule' }
        default:
          description: Error.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Error' }
    delete:
      tags: [rules]
      operationId: deleteRule
      summary: Delete an alert rule
      description: 'No request body. Cookie-session clients must still send Content-Type: application/json (CSRF rule).'
      x-min-role: operator
      parameters:
        - { name: id, in: path, required: true, schema: { type: integer, format: int64, minimum: 1 } }
      responses:
        '204':
          description: Deleted. Alerts of this rule that are still firing are resolved without a notification.
        default:
          description: Error.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Error' }
```

在 `components:` → `schemas:` 映射下追加（缩进 4 个空格）：

```yaml
    Alert:
      type: object
      description: An alert. Also the payload of the SSE events alert.fired and alert.resolved. Times are Unix milliseconds.
      required: [id, rule_id, device_id, device_name, key, kind, severity, title, detail, value, fired_at, resolved_at, last_notified_at, acked_by, acked_at]
      properties:
        id: { type: integer, format: int64 }
        rule_id: { type: integer, format: int64, nullable: true, description: Null for probe alerts. }
        device_id: { type: integer, format: int64 }
        device_name: { type: string, description: Empty if the device no longer exists. }
        key: { type: string, description: 'Dedup key: rule:<rule_id>:dev:<device_id>:<label>, offline:dev:<device_id> or probe:<probe_id>.' }
        kind: { type: string, enum: [offline, metric, probe] }
        severity: { type: string, enum: [info, warning, critical] }
        title: { type: string }
        detail: { type: string }
        value: { type: number, format: double, nullable: true, description: The metric value that triggered the alert; null for offline and probe alerts. }
        fired_at: { type: integer, format: int64 }
        resolved_at: { type: integer, format: int64, nullable: true, description: Null while the alert is firing. }
        last_notified_at: { type: integer, format: int64, description: 0 if no notification has been sent (for example while silenced). }
        acked_by: { type: string, description: Username; empty if not acknowledged. }
        acked_at: { type: integer, format: int64, nullable: true }
    AlertList:
      type: object
      required: [items, next_cursor]
      properties:
        items:
          type: array
          items: { $ref: '#/components/schemas/Alert' }
        next_cursor: { type: string, nullable: true, description: Pass as cursor to get the next page; null when there is none. }
    Rule:
      type: object
      required: [id, name, scope_type, scope_value, kind, metric, label, op, threshold, recover_threshold, duration_sec, severity, repeat_sec, channel_ids, enabled, created_at]
      properties:
        id: { type: integer, format: int64 }
        name: { type: string }
        scope_type: { type: string, enum: [global, group, device] }
        scope_value: { type: string, description: 'Empty for global, the group name for group, the device id in decimal for device.' }
        kind: { type: string, enum: [offline, metric, probe] }
        metric: { type: string, description: Metric name; empty unless kind is metric. }
        label: { type: string, description: '"*" evaluates every label separately; an empty string is the unlabelled series.' }
        op: { type: string, enum: ['>', '<'] }
        threshold: { type: number, format: double, description: 'metric: the value threshold; offline: seconds without a report; probe: consecutive failures.' }
        recover_threshold: { type: number, format: double, nullable: true, description: Null means the same as threshold. }
        duration_sec: { type: integer, description: How long the condition must hold before the alert fires. }
        severity: { type: string, enum: [info, warning, critical], description: Ignored for probe rules (the probe's own severity is used). }
        repeat_sec: { type: integer, description: Repeat interval while firing; 0 never repeats. }
        channel_ids:
          type: array
          items: { type: integer, format: int64 }
          description: Empty means every enabled channel.
        enabled: { type: boolean }
        created_at: { type: integer, format: int64 }
    RuleInput:
      type: object
      required: [name, scope_type, kind, threshold]
      additionalProperties: false
      properties:
        name: { type: string, minLength: 1, maxLength: 100 }
        scope_type: { type: string, enum: [global, group, device] }
        scope_value: { type: string, default: '' }
        kind: { type: string, enum: [offline, metric, probe] }
        metric: { type: string, default: '' }
        label: { type: string, default: '', maxLength: 128 }
        op: { type: string, enum: ['>', '<'], default: '>' }
        threshold: { type: number, format: double }
        recover_threshold: { type: number, format: double, nullable: true }
        duration_sec: { type: integer, minimum: 0, maximum: 86400, default: 0 }
        severity: { type: string, enum: [info, warning, critical], default: warning }
        repeat_sec: { type: integer, minimum: 0, maximum: 604800, default: 1800 }
        channel_ids:
          type: array
          items: { type: integer, format: int64 }
          default: []
        enabled: { type: boolean, default: true }
    RuleList:
      type: object
      required: [items, next_cursor]
      properties:
        items:
          type: array
          items: { $ref: '#/components/schemas/Rule' }
        next_cursor: { type: string, nullable: true, description: Always null; the list is not paginated. }
```

校验文档仍然合法（用计划 1/4 在 CI 里配置的同一条命令；仓库里没有现成命令时用下面这条）：

Run: `go run github.com/getkin/kin-openapi/cmd/validate@latest proto/openapi.yaml`
Expected: 无输出，退出码 0

- [ ] **Step 3: 写失败的测试**

写入 `hub/alert/apitest_test.go`：

```go
package alert

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/stream"
)

// apiEnv is an engEnv running on the shared hub test harness: real store, real
// API server with authentication, and a real dispatcher behind the routes.
type apiEnv struct {
	*engEnv
	h *hubtest.Env
}

func newAPIEnv(t *testing.T) *apiEnv {
	t.Helper()
	h := hubtest.New(t)
	events, cancel := h.Bus.Subscribe([]string{stream.TopicAlerts})
	t.Cleanup(cancel)
	// Registered after the harness's own cleanups, so it runs before the store closes.
	disp := notify.NewDispatcher(h.Store, h.Secret, h.Clock)
	t.Cleanup(disp.Close)

	out := &fakeSender{}
	eng := NewEngine(h.Store, h.Ingest, disp, h.Bus, h.Clock, "")
	eng.n = out
	eng.RegisterRoutes(h.Server)
	return &apiEnv{
		engEnv: &engEnv{t: t, st: h.Store, clk: h.Clock, bus: h.Bus, eng: eng, out: out, events: events},
		h:      h,
	}
}

// call performs a request as the given role. The harness authenticates with
// the role's API token and checks the response against proto/openapi.yaml.
func (e *apiEnv) call(role auth.Role, method, path string, body any) *hubtest.Response {
	e.t.Helper()
	return e.h.Do(role, method, path, body)
}

// into checks the status and decodes the JSON body.
func into[T any](t *testing.T, rec *hubtest.Response, wantStatus int) T {
	t.Helper()
	if rec.Status != wantStatus {
		t.Fatalf("status %d, want %d; body: %s", rec.Status, wantStatus, rec.Body)
	}
	var v T
	if err := json.Unmarshal(rec.Body, &v); err != nil {
		t.Fatalf("decode body: %v; body: %s", err, rec.Body)
	}
	return v
}

func (e *apiEnv) auditCount(action string) int {
	e.t.Helper()
	var n int
	if err := e.st.Reader().QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action=?`, action).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

type roleCase struct {
	method, path string
	body         any
	min          auth.Role
}

func denied(status int) bool {
	return status == http.StatusUnauthorized || status == http.StatusForbidden
}

// checkRoles asserts 401 without credentials, 403 below the minimum role and
// anything but 401/403 at the minimum role and above. A read-only token (it
// belongs to the admin) may read everything and change nothing.
func (e *apiEnv) checkRoles(cases []roleCase) {
	e.t.Helper()
	for _, c := range cases {
		if rec := e.call(hubtest.Anonymous, c.method, c.path, c.body); rec.Status != http.StatusUnauthorized {
			e.t.Errorf("%s %s without credentials: status %d, want 401", c.method, c.path, rec.Status)
		}
		for _, role := range []auth.Role{auth.RoleViewer, auth.RoleOperator, auth.RoleAdmin} {
			rec := e.call(role, c.method, c.path, c.body)
			allowed := role.AtLeast(c.min)
			if !allowed && rec.Status != http.StatusForbidden {
				e.t.Errorf("%s %s as %s: status %d, want 403", c.method, c.path, role, rec.Status)
			}
			if allowed && denied(rec.Status) {
				e.t.Errorf("%s %s as %s: status %d, want the request to be let through", c.method, c.path, role, rec.Status)
			}
		}
		rec := e.call(hubtest.ReadOnly, c.method, c.path, c.body)
		if c.method == http.MethodGet && denied(rec.Status) {
			e.t.Errorf("%s %s with a read-only token: status %d, want the request to be let through", c.method, c.path, rec.Status)
		}
		if c.method != http.MethodGet && rec.Status != http.StatusForbidden {
			e.t.Errorf("%s %s with a read-only token: status %d, want 403", c.method, c.path, rec.Status)
		}
	}
}
```

写入 `hub/alert/routes_alerts_rules_test.go`：

```go
package alert

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
)

type errorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func TestRulesAPI(t *testing.T) {
	e := newAPIEnv(t)
	dev := e.device("web-1", "edge")

	list := into[listJSON[ruleJSON]](t, e.call(auth.RoleViewer, "GET", "/api/v1/rules", nil), 200)
	if list.Items == nil || len(list.Items) != 0 || list.NextCursor != nil {
		t.Fatalf("empty list must be {items: [], next_cursor: null}: %+v", list)
	}

	// Minimal body: defaults are filled in.
	created := into[ruleJSON](t, e.call(auth.RoleOperator, "POST", "/api/v1/rules", map[string]any{
		"name": " High CPU usage ", "scope_type": "global", "kind": "metric", "metric": "cpu.usage", "threshold": 90,
		"recover_threshold": 80, "duration_sec": 300,
	}), 201)
	if created.ID == 0 || created.Name != "High CPU usage" || created.Op != ">" || created.Severity != "warning" ||
		created.RepeatSec != 1800 || !created.Enabled || created.Label != "" || created.ChannelIDs == nil ||
		created.RecoverThreshold == nil || *created.RecoverThreshold != 80 || created.CreatedAt != e.clk.Now().UnixMilli() {
		t.Fatalf("unexpected created rule: %+v", created)
	}

	// A second rule with the same scope, kind and metric is fine: both apply.
	second := into[ruleJSON](t, e.call(auth.RoleOperator, "POST", "/api/v1/rules", map[string]any{
		"name": "Critical CPU usage", "scope_type": "global", "kind": "metric", "metric": "cpu.usage", "threshold": 95, "severity": "critical"}), 201)
	if second.ID == created.ID || second.Severity != "critical" {
		t.Fatalf("unexpected second rule: %+v", second)
	}
	// So is the same metric at device scope, which overrides both on that device.
	override := into[ruleJSON](t, e.call(auth.RoleOperator, "POST", "/api/v1/rules", map[string]any{
		"name": "CPU on web-1", "scope_type": "device", "scope_value": fmt.Sprint(dev), "kind": "metric", "metric": "cpu.usage",
		"threshold": 98, "enabled": false, "repeat_sec": 0, "severity": "critical"}), 201)
	if override.Enabled || override.RepeatSec != 0 || override.Severity != "critical" || override.ScopeValue != fmt.Sprint(dev) {
		t.Fatalf("explicit values not honoured: %+v", override)
	}
	// Offline and probe rules ignore the metric-only fields.
	offline := into[ruleJSON](t, e.call(auth.RoleOperator, "POST", "/api/v1/rules", map[string]any{
		"name": "Edge offline", "scope_type": "group", "scope_value": "edge", "kind": "offline", "threshold": 120,
		"metric": "cpu.usage", "label": "x", "op": "<", "recover_threshold": 5}), 201)
	if offline.Metric != "" || offline.Label != "*" || offline.Op != ">" || offline.RecoverThreshold != nil {
		t.Fatalf("offline rule kept metric-only fields: %+v", offline)
	}

	e.clk.Advance(time.Minute)
	updated := into[ruleJSON](t, e.call(auth.RoleOperator, "PUT", fmt.Sprintf("/api/v1/rules/%d", created.ID), map[string]any{
		"name": "High CPU usage", "scope_type": "global", "kind": "metric", "metric": "cpu.usage", "threshold": 95, "op": ">"}), 200)
	if updated.ID != created.ID || updated.Threshold != 95 || updated.RecoverThreshold != nil || updated.DurationSec != 0 || updated.CreatedAt != created.CreatedAt {
		t.Fatalf("unexpected updated rule: %+v", updated)
	}
	into[errorBody](t, e.call(auth.RoleOperator, "PUT", "/api/v1/rules/9999", map[string]any{
		"name": "x", "scope_type": "global", "kind": "offline", "threshold": 90}), 404)

	list = into[listJSON[ruleJSON]](t, e.call(auth.RoleViewer, "GET", "/api/v1/rules", nil), 200)
	if len(list.Items) != 4 || list.Items[0].ID != created.ID || list.Items[0].Threshold != 95 {
		t.Fatalf("list: %+v", list.Items)
	}

	if rec := e.call(auth.RoleOperator, "DELETE", fmt.Sprintf("/api/v1/rules/%d", created.ID), nil); rec.Status != 204 || len(rec.Body) != 0 {
		t.Fatalf("delete: %d %q", rec.Status, string(rec.Body))
	}
	into[errorBody](t, e.call(auth.RoleOperator, "DELETE", fmt.Sprintf("/api/v1/rules/%d", created.ID), nil), 404)
	into[errorBody](t, e.call(auth.RoleOperator, "DELETE", "/api/v1/rules/abc", nil), 404)

	for _, action := range []string{"rule.create", "rule.update", "rule.delete"} {
		if e.auditCount(action) == 0 {
			t.Errorf("no audit entry for %s", action)
		}
	}
}

func TestRuleValidation(t *testing.T) {
	e := newAPIEnv(t)
	base := func(over map[string]any) map[string]any {
		m := map[string]any{"name": "r", "scope_type": "global", "kind": "metric", "metric": "cpu.usage", "threshold": 90}
		for k, v := range over {
			if v == nil {
				delete(m, k)
			} else {
				m[k] = v
			}
		}
		return m
	}
	cases := map[string]any{
		"empty name":                     base(map[string]any{"name": "  "}),
		"unknown scope type":             base(map[string]any{"scope_type": "tenant"}),
		"global with a scope value":      base(map[string]any{"scope_value": "edge"}),
		"group without a scope value":    base(map[string]any{"scope_type": "group"}),
		"device that does not exist":     base(map[string]any{"scope_type": "device", "scope_value": "999"}),
		"device id not a number":         base(map[string]any{"scope_type": "device", "scope_value": "web-1"}),
		"unknown kind":                   base(map[string]any{"kind": "heartbeat"}),
		"invalid metric name":            base(map[string]any{"metric": "CPU Usage"}),
		"metric rule without a metric":   base(map[string]any{"metric": nil}),
		"unknown operator":               base(map[string]any{"op": ">="}),
		"recover above a > threshold":    base(map[string]any{"recover_threshold": 95}),
		"recover below a < threshold":    base(map[string]any{"op": "<", "recover_threshold": 50}),
		"negative duration":              base(map[string]any{"duration_sec": -1}),
		"repeat too long":                base(map[string]any{"repeat_sec": 700000}),
		"unknown severity":               base(map[string]any{"severity": "fatal"}),
		"unknown channel":                base(map[string]any{"channel_ids": []int64{42}}),
		"offline threshold below 1":      base(map[string]any{"kind": "offline", "metric": nil, "threshold": 0}),
		"probe threshold not an integer": base(map[string]any{"kind": "probe", "metric": nil, "threshold": 2.5}),
		"probe threshold too large":      base(map[string]any{"kind": "probe", "metric": nil, "threshold": 101}),
		"unknown field":                  base(map[string]any{"colour": "red"}),
		"not JSON":                       "{",
	}
	for name, body := range cases {
		rec := e.call(auth.RoleOperator, "POST", "/api/v1/rules", body)
		if rec.Status != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400; body: %s", name, rec.Status, string(rec.Body))
		}
	}
	if rules, _ := e.st.ListAlertRules(t.Context()); len(rules) != 0 {
		t.Fatalf("%d rules were created by invalid requests", len(rules))
	}
}

func TestAlertsAPI(t *testing.T) {
	e := newAPIEnv(t)
	d1, d2 := e.device("web-1", ""), e.device("web-2", "")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90, RepeatSec: 1800})
	e.sample(d1, "cpu.usage", "", 95)
	e.sample(d2, "cpu.usage", "", 96)
	e.tick()
	e.clk.Advance(10 * time.Second)
	e.sample(d1, "cpu.usage", "", 95)
	e.sample(d2, "cpu.usage", "", 10)
	e.tick() // web-2 resolved, web-1 still firing
	e.out.take()

	all := into[listJSON[alertJSON]](t, e.call(auth.RoleViewer, "GET", "/api/v1/alerts", nil), 200)
	if len(all.Items) != 2 || all.NextCursor != nil || all.Items[0].DeviceName != "web-2" || all.Items[0].ResolvedAt == nil ||
		all.Items[1].DeviceName != "web-1" || all.Items[1].ResolvedAt != nil || all.Items[1].Value == nil || *all.Items[1].Value != 95 {
		t.Fatalf("all: %+v", all)
	}
	firing := into[listJSON[alertJSON]](t, e.call(auth.RoleViewer, "GET", "/api/v1/alerts?state=firing", nil), 200)
	if len(firing.Items) != 1 || firing.Items[0].DeviceID != d1 {
		t.Fatalf("firing: %+v", firing.Items)
	}
	resolved := into[listJSON[alertJSON]](t, e.call(auth.RoleViewer, "GET", "/api/v1/alerts?state=resolved", nil), 200)
	if len(resolved.Items) != 1 || resolved.Items[0].DeviceID != d2 {
		t.Fatalf("resolved: %+v", resolved.Items)
	}
	byDevice := into[listJSON[alertJSON]](t, e.call(auth.RoleViewer, "GET", fmt.Sprintf("/api/v1/alerts?state=all&device=%d", d2), nil), 200)
	if len(byDevice.Items) != 1 || byDevice.Items[0].DeviceID != d2 {
		t.Fatalf("device filter: %+v", byDevice.Items)
	}

	page1 := into[listJSON[alertJSON]](t, e.call(auth.RoleViewer, "GET", "/api/v1/alerts?limit=1", nil), 200)
	if len(page1.Items) != 1 || page1.NextCursor == nil || *page1.NextCursor == "" {
		t.Fatalf("page 1: %+v", page1)
	}
	page2 := into[listJSON[alertJSON]](t, e.call(auth.RoleViewer, "GET", "/api/v1/alerts?limit=1&cursor="+*page1.NextCursor, nil), 200)
	if len(page2.Items) != 1 || page2.Items[0].ID == page1.Items[0].ID || page2.NextCursor != nil {
		t.Fatalf("page 2: %+v", page2)
	}

	for _, bad := range []string{"?state=open", "?device=x", "?limit=0", "?cursor=x"} {
		if rec := e.call(auth.RoleViewer, "GET", "/api/v1/alerts"+bad, nil); rec.Status != 400 {
			t.Errorf("%s: status %d, want 400", bad, rec.Status)
		}
	}

	// Acknowledge the firing alert.
	id := firing.Items[0].ID
	acked := into[alertJSON](t, e.call(auth.RoleOperator, "POST", fmt.Sprintf("/api/v1/alerts/%d/ack", id), nil), 200)
	if acked.ID != id || acked.AckedBy != "operator" || acked.AckedAt == nil || *acked.AckedAt != e.clk.Now().UnixMilli() {
		t.Fatalf("acked: %+v", acked)
	}
	into[errorBody](t, e.call(auth.RoleOperator, "POST", "/api/v1/alerts/9999/ack", nil), 404)
	if e.auditCount("alert.ack") == 0 {
		t.Error("no audit entry for alert.ack")
	}

	// An acknowledged alert is not repeated, but its recovery is still announced.
	e.clk.Advance(1800 * time.Second)
	e.sample(d1, "cpu.usage", "", 95)
	e.tick()
	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("acknowledged alert was repeated: %+v", sent)
	}
	e.clk.Advance(10 * time.Second)
	e.sample(d1, "cpu.usage", "", 10)
	e.tick()
	if got := eventsOf(e.out.take()); len(got) != 1 || got[0] != "resolved" {
		t.Fatalf("sent %v, want [resolved]", got)
	}
}

func TestRolesAlertsAndRules(t *testing.T) {
	e := newAPIEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90})
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	alertID := e.firing()[0].ID
	ruleBody := map[string]any{"name": "Mem", "scope_type": "global", "kind": "metric", "metric": "mem.usage", "threshold": 90}

	e.checkRoles([]roleCase{
		{"GET", "/api/v1/alerts", nil, auth.RoleViewer},
		{"POST", fmt.Sprintf("/api/v1/alerts/%d/ack", alertID), nil, auth.RoleOperator},
		{"GET", "/api/v1/rules", nil, auth.RoleViewer},
		{"POST", "/api/v1/rules", ruleBody, auth.RoleOperator},
		{"PUT", "/api/v1/rules/9999", ruleBody, auth.RoleOperator},
		{"DELETE", "/api/v1/rules/9999", nil, auth.RoleOperator},
	})
}
```

- [ ] **Step 4: 运行测试确认失败**

Run: `go test ./hub/alert -run 'TestRulesAPI|TestRuleValidation|TestAlertsAPI|TestRolesAlertsAndRules' -v`
Expected: FAIL（编译错误：`base.eng.RegisterRoutes undefined`、`undefined: listJSON`、`undefined: ruleJSON`）

- [ ] **Step 5: 实现**

写入 `hub/alert/routes.go`：

```go
package alert

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// RegisterRoutes mounts the alert-related REST routes on the API server.
func (e *Engine) RegisterRoutes(s *api.Server) {
	s.Handle("GET /api/v1/alerts", auth.RoleViewer, e.listAlerts)
	s.Handle("POST /api/v1/alerts/{id}/ack", auth.RoleOperator, e.ackAlert(s))

	s.Handle("GET /api/v1/rules", auth.RoleViewer, e.listRules)
	s.Handle("POST /api/v1/rules", auth.RoleOperator, e.createRule(s))
	s.Handle("PUT /api/v1/rules/{id}", auth.RoleOperator, e.updateRule(s))
	s.Handle("DELETE /api/v1/rules/{id}", auth.RoleOperator, e.deleteRule(s))
}

// listJSON is the list envelope of the REST API. A nil NextCursor encodes as
// null: there is no next page (unpaginated lists always leave it nil).
type listJSON[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

func badRequest(format string, args ...any) error {
	return api.Error(http.StatusBadRequest, "bad_request", fmt.Sprintf(format, args...))
}

func notFound(what string) error {
	return api.Error(http.StatusNotFound, "not_found", what+" not found")
}

// pathID reads the {id} path value; anything but a positive integer is a 404.
func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, notFound("resource")
	}
	return id, nil
}

func username(r *http.Request) string {
	if p, ok := auth.FromContext(r.Context()); ok && p != nil {
		return p.Username
	}
	return ""
}

// checkScope validates the scope of a rule or silence and returns the
// canonical scope value.
func (e *Engine) checkScope(ctx context.Context, scopeType, scopeValue string) (string, error) {
	switch scopeType {
	case "global":
		if scopeValue != "" {
			return "", badRequest("scope_value must be empty for the global scope")
		}
		return "", nil
	case "group":
		if scopeValue == "" || len(scopeValue) > 64 {
			return "", badRequest("scope_value must be a group name of 1-64 bytes")
		}
		return scopeValue, nil
	case "device":
		id, err := strconv.ParseInt(scopeValue, 10, 64)
		if err != nil || id <= 0 {
			return "", badRequest("scope_value must be a device id")
		}
		if _, err := e.st.GetDevice(ctx, id); errors.Is(err, store.ErrNotFound) {
			return "", badRequest("device %d does not exist", id)
		} else if err != nil {
			return "", err
		}
		return strconv.FormatInt(id, 10), nil
	}
	return "", badRequest("scope_type must be global, group or device")
}
```

写入 `hub/alert/routes_alerts.go`：

```go
package alert

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/store"
)

func (e *Engine) listAlerts(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	f := store.AlertFilter{State: q.Get("state"), Limit: 50}
	switch f.State {
	case "":
		f.State = "all"
	case "firing", "resolved", "all":
	default:
		return badRequest("state must be firing, resolved or all")
	}
	if v := q.Get("device"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			return badRequest("device must be a device id")
		}
		f.DeviceID = id
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return badRequest("limit must be a positive integer")
		}
		f.Limit = min(n, 200)
	}
	if v := q.Get("cursor"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			return badRequest("invalid cursor")
		}
		f.BeforeID = id
	}
	items, next, err := e.st.ListAlerts(r.Context(), f)
	if err != nil {
		return err
	}
	out := listJSON[alertJSON]{Items: make([]alertJSON, 0, len(items))}
	for i := range items {
		out.Items = append(out.Items, toAlertJSON(&items[i]))
	}
	if next > 0 {
		c := strconv.FormatInt(next, 10)
		out.NextCursor = &c
	}
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}

// ackAlert records who acknowledged an alert. The engine stops repeating an
// acknowledged alert, so the in-memory copy is updated as well.
func (e *Engine) ackAlert(s *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		by, now := username(r), e.clk.Now().UnixMilli()
		if err := e.st.AckAlert(r.Context(), id, by, now); errors.Is(err, store.ErrNotFound) {
			return notFound("alert")
		} else if err != nil {
			return err
		}
		e.mu.Lock()
		for _, st := range e.states {
			if st.alert != nil && st.alert.ID == id {
				st.alert.AckedBy, st.alert.AckedAt = by, &now
			}
		}
		e.mu.Unlock()
		a, err := e.st.GetAlert(r.Context(), id)
		if err != nil {
			return err
		}
		s.Audit(r, "alert.ack", strconv.FormatInt(id, 10), map[string]any{"title": a.Title})
		api.WriteJSON(w, http.StatusOK, toAlertJSON(a))
		return nil
	}
}
```

写入 `hub/alert/routes_rules.go`：

```go
package alert

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

type ruleJSON struct {
	ID               int64    `json:"id"`
	Name             string   `json:"name"`
	ScopeType        string   `json:"scope_type"`
	ScopeValue       string   `json:"scope_value"`
	Kind             string   `json:"kind"`
	Metric           string   `json:"metric"`
	Label            string   `json:"label"`
	Op               string   `json:"op"`
	Threshold        float64  `json:"threshold"`
	RecoverThreshold *float64 `json:"recover_threshold"`
	DurationSec      int      `json:"duration_sec"`
	Severity         string   `json:"severity"`
	RepeatSec        int      `json:"repeat_sec"`
	ChannelIDs       []int64  `json:"channel_ids"`
	Enabled          bool     `json:"enabled"`
	CreatedAt        int64    `json:"created_at"`
}

// ruleInput is the body of POST and PUT. Pointers mark fields whose default is not the zero value.
type ruleInput struct {
	Name             string   `json:"name"`
	ScopeType        string   `json:"scope_type"`
	ScopeValue       string   `json:"scope_value"`
	Kind             string   `json:"kind"`
	Metric           string   `json:"metric"`
	Label            string   `json:"label"`
	Op               string   `json:"op"`
	Threshold        float64  `json:"threshold"`
	RecoverThreshold *float64 `json:"recover_threshold"`
	DurationSec      int      `json:"duration_sec"`
	Severity         string   `json:"severity"`
	RepeatSec        *int     `json:"repeat_sec"`
	ChannelIDs       []int64  `json:"channel_ids"`
	Enabled          *bool    `json:"enabled"`
}

func toRuleJSON(r *store.AlertRule) ruleJSON {
	ids := r.ChannelIDs
	if ids == nil {
		ids = []int64{}
	}
	return ruleJSON{
		ID: r.ID, Name: r.Name, ScopeType: r.ScopeType, ScopeValue: r.ScopeValue, Kind: r.Kind, Metric: r.Metric,
		Label: r.Label, Op: r.Op, Threshold: r.Threshold, RecoverThreshold: r.RecoverThreshold, DurationSec: r.DurationSec,
		Severity: r.Severity, RepeatSec: r.RepeatSec, ChannelIDs: ids, Enabled: r.Enabled, CreatedAt: r.CreatedAt,
	}
}

// buildRule validates the input and returns the rule to store.
func (e *Engine) buildRule(ctx context.Context, in *ruleInput) (store.AlertRule, error) {
	r := store.AlertRule{
		Name: strings.TrimSpace(in.Name), ScopeType: in.ScopeType, Kind: in.Kind, Metric: in.Metric, Label: in.Label,
		Op: in.Op, Threshold: in.Threshold, RecoverThreshold: in.RecoverThreshold, DurationSec: in.DurationSec,
		Severity: in.Severity, RepeatSec: 1800, Enabled: true,
	}
	if in.RepeatSec != nil {
		r.RepeatSec = *in.RepeatSec
	}
	if in.Enabled != nil {
		r.Enabled = *in.Enabled
	}
	if r.Op == "" {
		r.Op = ">"
	}
	if r.Severity == "" {
		r.Severity = "warning"
	}

	if r.Name == "" || len(r.Name) > 100 {
		return r, badRequest("name must be 1-100 bytes")
	}
	scopeValue, err := e.checkScope(ctx, in.ScopeType, in.ScopeValue)
	if err != nil {
		return r, err
	}
	r.ScopeValue = scopeValue

	switch r.Kind {
	case "metric":
		if !validate.MetricName(r.Metric) {
			return r, badRequest("metric is not a valid metric name")
		}
		if len(r.Label) > 128 {
			return r, badRequest("label must be at most 128 bytes")
		}
		if r.Op != ">" && r.Op != "<" {
			return r, badRequest("op must be > or <")
		}
		if rt := r.RecoverThreshold; rt != nil {
			if (r.Op == ">" && *rt > r.Threshold) || (r.Op == "<" && *rt < r.Threshold) {
				return r, badRequest("recover_threshold must lie on the recovery side of threshold")
			}
		}
	case "offline":
		if r.Threshold < 1 {
			return r, badRequest("threshold must be at least 1 second for offline rules")
		}
		r.Metric, r.Label, r.Op, r.RecoverThreshold = "", "*", ">", nil
	case "probe":
		if r.Threshold < 1 || r.Threshold > 100 || r.Threshold != math.Trunc(r.Threshold) {
			return r, badRequest("threshold must be an integer between 1 and 100 for probe rules")
		}
		r.Metric, r.Label, r.Op, r.RecoverThreshold = "", "*", ">", nil
	default:
		return r, badRequest("kind must be offline, metric or probe")
	}
	if r.DurationSec < 0 || r.DurationSec > 86400 {
		return r, badRequest("duration_sec must be between 0 and 86400")
	}
	if r.RepeatSec < 0 || r.RepeatSec > 604800 {
		return r, badRequest("repeat_sec must be between 0 and 604800")
	}
	if !notify.ValidSeverity(r.Severity) {
		return r, badRequest("severity must be info, warning or critical")
	}

	if len(in.ChannelIDs) > 0 {
		channels, err := e.st.ListChannels(ctx)
		if err != nil {
			return r, err
		}
		known := make(map[int64]bool, len(channels))
		for _, c := range channels {
			known[c.ID] = true
		}
		seen := map[int64]bool{}
		for _, id := range in.ChannelIDs {
			if !known[id] {
				return r, badRequest("channel %d does not exist", id)
			}
			if !seen[id] {
				seen[id] = true
				r.ChannelIDs = append(r.ChannelIDs, id)
			}
		}
	}
	return r, nil
}

func (e *Engine) listRules(w http.ResponseWriter, r *http.Request) error {
	rules, err := e.st.ListAlertRules(r.Context())
	if err != nil {
		return err
	}
	out := listJSON[ruleJSON]{Items: make([]ruleJSON, 0, len(rules))}
	for i := range rules {
		out.Items = append(out.Items, toRuleJSON(&rules[i]))
	}
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}

func (e *Engine) createRule(s *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		var in ruleInput
		if err := api.DecodeJSON(r, &in); err != nil {
			return err
		}
		rule, err := e.buildRule(r.Context(), &in)
		if err != nil {
			return err
		}
		rule.CreatedAt = e.clk.Now().UnixMilli()
		id, err := e.st.CreateAlertRule(r.Context(), &rule)
		if err != nil {
			return err
		}
		rule.ID = id
		s.Audit(r, "rule.create", strconv.FormatInt(id, 10), map[string]any{"name": rule.Name})
		api.WriteJSON(w, http.StatusCreated, toRuleJSON(&rule))
		return nil
	}
}

func (e *Engine) updateRule(s *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		var in ruleInput
		if err := api.DecodeJSON(r, &in); err != nil {
			return err
		}
		old, err := e.st.GetAlertRule(r.Context(), id)
		if errors.Is(err, store.ErrNotFound) {
			return notFound("rule")
		} else if err != nil {
			return err
		}
		rule, err := e.buildRule(r.Context(), &in)
		if err != nil {
			return err
		}
		rule.ID, rule.CreatedAt = id, old.CreatedAt
		if err := e.st.UpdateAlertRule(r.Context(), &rule); errors.Is(err, store.ErrNotFound) {
			return notFound("rule")
		} else if err != nil {
			return err
		}
		s.Audit(r, "rule.update", strconv.FormatInt(id, 10), map[string]any{"name": rule.Name})
		api.WriteJSON(w, http.StatusOK, toRuleJSON(&rule))
		return nil
	}
}

func (e *Engine) deleteRule(s *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		if err := e.st.DeleteAlertRule(r.Context(), id); errors.Is(err, store.ErrNotFound) {
			return notFound("rule")
		} else if err != nil {
			return err
		}
		s.Audit(r, "rule.delete", strconv.FormatInt(id, 10), nil)
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
}
```

- [ ] **Step 6: 运行测试确认通过**

Run: `go test ./hub/alert -v`
Expected: PASS（本任务 4 个新测试，加上任务 11–13 的全部测试）

排障提示：
- `hubtest` 报响应或路径不符合 `openapi.yaml`：检查 Step 2 追加的缩进和字段（`Do` 用 `t.Errorf` 报告后仍返回响应，所以同一个测试里可能连着出现几条）。
- 编译时报 `hub/webui` 相关错误：给测试命令加 `-tags nowebui`（规格 19.3）。

- [ ] **Step 7: 提交**

```bash
git add hub/alert/routes.go hub/alert/routes_alerts.go hub/alert/routes_rules.go hub/alert/apitest_test.go hub/alert/routes_alerts_rules_test.go proto/openapi.yaml
git commit -m "feat(alert): add alert list/ack and rule CRUD routes with OpenAPI contract tests"
```

---

### Task 15: 路由——通知渠道增删改查与测试发送、静默（含 OpenAPI 与契约测试）

**Files:**
- Create: `hub/alert/routes_channels.go`
- Create: `hub/alert/routes_silences.go`
- Modify: `hub/alert/routes.go`（整文件替换：`RegisterRoutes` 追加 channels 与 silences 路由，其余不变）
- Test: `hub/alert/routes_channels_silences_test.go`
- Modify: `proto/openapi.yaml`（在 `paths` 和 `components.schemas` 下追加）

**Interfaces:**
- Consumes：
  - 任务 14：`listJSON[T]`、`pathID`、`badRequest`、`notFound`、`username`、`(*Engine).checkScope`；测试辅助 `apiEnv`、`newAPIEnv`、`(*apiEnv).call`、`into[T]`、`(*apiEnv).auditCount`、`roleCase`、`(*apiEnv).checkRoles`、`errorBody`
  - 任务 1（包 `store`）：`type Channel struct{ ID int64; Name, Type string; ConfigEnc []byte; Enabled bool; MinSeverity string; CreatedAt int64 }`、`ErrChannelNameTaken`、`CreateChannel(ctx, *Channel) (int64, error)`、`UpdateChannel(ctx, *Channel) error`（类型不可改）、`DeleteChannel(ctx, id) error`（同时把该 ID 从所有规则的 `channel_ids` 中摘除）、`GetChannel(ctx, id) (*Channel, error)`、`ListChannels(ctx) ([]Channel, error)`
  - 任务 2（包 `store`）：`type Silence struct{ ID int64; ScopeType, ScopeValue string; StartsAt, EndsAt int64; Reason, CreatedBy string; CreatedAt int64 }`、`CreateSilence(ctx, *Silence) (int64, error)`、`DeleteSilence(ctx, id) error`、`ListSilences(ctx) ([]Silence, error)`（按 id 降序）
  - 任务 4、8、9（包 `notify`）：`Get(typ string) (Channel, bool)`、`Types() []string`、`Channel.Validate(config json.RawMessage) error`、`ValidSeverity`、`Mask`、`MaskConfig(raw json.RawMessage) json.RawMessage`、`MergeMasked(newRaw, oldRaw json.RawMessage) (json.RawMessage, error)`、`(*Dispatcher).SealConfig(cfg json.RawMessage) ([]byte, error)`、`(*Dispatcher).OpenConfig(enc []byte) (json.RawMessage, error)`、`(*Dispatcher).Test(ctx context.Context, channelID int64) error`
  - 任务 12：`Engine` 的字段 `disp *notify.Dispatcher`
- Produces：
  - `RegisterRoutes` 注册规格第 11 节中属于本计划的全部路由
  - JSON 结构 `channelJSON`、`channelInput`、`channelTestJSON`、`silenceJSON`、`silenceInput`（包内；对外契约见 Step 1 的 OpenAPI 片段）

接口行为：

| 路由 | 最低角色 | 成功 | 说明 |
|---|---|---|---|
| `GET /api/v1/channels` | operator | 200 `ChannelList` | 全部渠道，不分页；`config` 中的密钥已掩码 |
| `POST /api/v1/channels` | operator | 201 `Channel` | 审计 `channel.create`（详情只有名称和类型，不含配置） |
| `PUT /api/v1/channels/{id}` | operator | 200 `Channel` | 整体替换；`type` 可省略，给出时必须与原类型相同；审计 `channel.update` |
| `DELETE /api/v1/channels/{id}` | operator | 204 | 同时从所有规则的 `channel_ids` 中摘除；审计 `channel.delete` |
| `POST /api/v1/channels/{id}/test` | operator | 200 `ChannelTestResult` | 无请求体；同步发送一条测试消息（禁用的渠道也可测试）；发送失败仍返回 200，`ok=false` 且 `error` 为原因（错误文本里的 URL 已脱敏）；审计 `channel.test` |
| `GET /api/v1/silences` | viewer | 200 `SilenceList` | 只返回尚未结束的静默（生效中和未开始的），按 id 降序，不分页 |
| `POST /api/v1/silences` | operator | 201 `Silence` | 审计 `silence.create` |
| `DELETE /api/v1/silences/{id}` | operator | 204 | 审计 `silence.delete`；静默期间触发且仍在触发的告警在下个求值周期补发通知 |

渠道校验（不通过返回 400 `bad_request`）：
- `name` 去首尾空白后 1–64 字节；重名返回 409 `conflict`。
- `type` 必须是已注册的八种之一：`feishu`、`wecom`、`dingtalk`、`bark`、`telegram`、`ntfy`、`webhook`、`email`。
- `min_severity` 为 `info`/`warning`/`critical`（缺省 `info`）；`enabled` 缺省 `true`。
- `config` 必须是 JSON 对象，由该类型的 `Validate` 校验（未知字段报错）。
- 掩码规则（规格 9.3）：响应里 `secret`、`password`、`key`、`bot_token`、`token` 字段的非空值显示为 `********`；`webhook`、`url` 字段的查询串（`?` 之后）和路径最后一段各自显示为 `********`（飞书的令牌在路径最后一段，企业微信和钉钉的在查询串里）。更新时原样提交掩码值表示「不修改」——判定方式是提交值与「已保存值的掩码形式」完全相同，此时服务端用已保存的值补回；创建时提交掩码值、或更新时改了地址的其他部分却保留掩码，返回 400。

静默校验：
- `scope_type`/`scope_value` 规则与告警规则相同（`checkScope`）。
- `starts_at` 省略或为 0 表示现在；`ends_at` 必填，须大于 `starts_at` 且大于当前时间；时长不超过 366 天。
- `reason` 最长 200 字节。`created_by` 取当前用户名。

- [ ] **Step 1: 向 `proto/openapi.yaml` 追加 channels 与 silences 的路径和结构**

在顶层 `paths:` 映射下追加（缩进 2 个空格）：

```yaml
  /api/v1/channels:
    get:
      tags: [channels]
      operationId: listChannels
      summary: List notification channels (secrets masked)
      x-min-role: operator
      responses:
        '200':
          description: Every channel. Not paginated; next_cursor is always null.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/ChannelList' }
        default:
          description: Error.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Error' }
    post:
      tags: [channels]
      operationId: createChannel
      summary: Create a notification channel
      x-min-role: operator
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: '#/components/schemas/ChannelInput' }
      responses:
        '201':
          description: The created channel (secrets masked).
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Channel' }
        default:
          description: Error (400 bad_request, 409 conflict when the name is taken).
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Error' }
  /api/v1/channels/{id}:
    put:
      tags: [channels]
      operationId: updateChannel
      summary: Replace a notification channel
      description: Send a masked value back unchanged to keep the stored secret. The type cannot be changed.
      x-min-role: operator
      parameters:
        - { name: id, in: path, required: true, schema: { type: integer, format: int64, minimum: 1 } }
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: '#/components/schemas/ChannelInput' }
      responses:
        '200':
          description: The updated channel (secrets masked).
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Channel' }
        default:
          description: Error.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Error' }
    delete:
      tags: [channels]
      operationId: deleteChannel
      summary: Delete a notification channel
      description: 'No request body. Cookie-session clients must still send Content-Type: application/json (CSRF rule).'
      x-min-role: operator
      parameters:
        - { name: id, in: path, required: true, schema: { type: integer, format: int64, minimum: 1 } }
      responses:
        '204':
          description: Deleted. The id is also removed from the channel_ids of every rule.
        default:
          description: Error.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Error' }
  /api/v1/channels/{id}/test:
    post:
      tags: [channels]
      operationId: testChannel
      summary: Send a test message through a channel
      description: 'No request body. Cookie-session clients must still send Content-Type: application/json (CSRF rule).'
      x-min-role: operator
      parameters:
        - { name: id, in: path, required: true, schema: { type: integer, format: int64, minimum: 1 } }
      responses:
        '200':
          description: The outcome of the attempt. A failed delivery is still a 200 with ok=false.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/ChannelTestResult' }
        default:
          description: Error.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Error' }
  /api/v1/silences:
    get:
      tags: [silences]
      operationId: listSilences
      summary: List silences that have not ended yet
      x-min-role: viewer
      responses:
        '200':
          description: Active and scheduled silences, newest first. Not paginated; next_cursor is always null.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/SilenceList' }
        default:
          description: Error.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Error' }
    post:
      tags: [silences]
      operationId: createSilence
      summary: Create a silence
      x-min-role: operator
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: '#/components/schemas/SilenceInput' }
      responses:
        '201':
          description: The created silence.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Silence' }
        default:
          description: Error.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Error' }
  /api/v1/silences/{id}:
    delete:
      tags: [silences]
      operationId: deleteSilence
      summary: Delete (end) a silence
      description: 'No request body. Cookie-session clients must still send Content-Type: application/json (CSRF rule).'
      x-min-role: operator
      parameters:
        - { name: id, in: path, required: true, schema: { type: integer, format: int64, minimum: 1 } }
      responses:
        '204':
          description: Deleted. Alerts that fired during the silence and are still firing are notified on the next evaluation.
        default:
          description: Error.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Error' }
```

在 `components:` → `schemas:` 映射下追加（缩进 4 个空格）。`ChannelConfig*` 八个结构不被其他结构引用，它们是给前端表单和文档站用的：`Channel.config` / `ChannelInput.config` 的内容按 `type` 对应其中一个。

```yaml
    Channel:
      type: object
      required: [id, name, type, config, enabled, min_severity, created_at]
      properties:
        id: { type: integer, format: int64 }
        name: { type: string }
        type: { type: string, enum: [feishu, wecom, dingtalk, bark, telegram, ntfy, webhook, email] }
        config:
          type: object
          additionalProperties: true
          description: 'The settings of this channel type, see the ChannelConfig* schemas. Secrets are shown as "********". In webhook/url fields the query string and the last path segment are each shown as "********", for example ".../bot/v2/hook/********" or ".../robot/********?********".'
        enabled: { type: boolean }
        min_severity: { type: string, enum: [info, warning, critical], description: Alerts below this severity are not sent to the channel. }
        created_at: { type: integer, format: int64 }
    ChannelInput:
      type: object
      required: [name, config]
      additionalProperties: false
      properties:
        name: { type: string, minLength: 1, maxLength: 64 }
        type: { type: string, enum: [feishu, wecom, dingtalk, bark, telegram, ntfy, webhook, email], description: 'Required when creating. Optional when updating, where it must equal the current type.' }
        config:
          type: object
          additionalProperties: true
          description: See the ChannelConfig* schema of the type. When updating, a masked value sent back exactly as it was returned keeps the stored value; a webhook/url that still contains a mask but differs from the returned form is rejected.
        enabled: { type: boolean, default: true }
        min_severity: { type: string, enum: [info, warning, critical], default: info }
    ChannelList:
      type: object
      required: [items, next_cursor]
      properties:
        items:
          type: array
          items: { $ref: '#/components/schemas/Channel' }
        next_cursor: { type: string, nullable: true, description: Always null; the list is not paginated. }
    ChannelTestResult:
      type: object
      required: [ok, error]
      properties:
        ok: { type: boolean }
        error: { type: string, description: Why the delivery failed; empty when ok is true. }
    ChannelConfigFeishu:
      type: object
      required: [webhook]
      additionalProperties: false
      properties:
        webhook: { type: string, description: 'Custom bot webhook, https://open.feishu.cn/open-apis/bot/v2/hook/<token>. The last path segment (the token) is masked.' }
        secret: { type: string, description: Signing secret; empty if signature verification is off. Masked. }
    ChannelConfigWecom:
      type: object
      required: [webhook]
      additionalProperties: false
      properties:
        webhook: { type: string, description: 'Group bot webhook, https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=<key>. The query string and the last path segment are masked.' }
    ChannelConfigDingtalk:
      type: object
      required: [webhook]
      additionalProperties: false
      properties:
        webhook: { type: string, description: 'Custom bot webhook, https://oapi.dingtalk.com/robot/send?access_token=<token>. The query string and the last path segment are masked.' }
        secret: { type: string, description: Signing secret (starts with SEC); empty if signing is off. Masked. }
    ChannelConfigBark:
      type: object
      required: [key]
      additionalProperties: false
      properties:
        server: { type: string, description: 'Bark server base URL; empty means https://api.day.app.' }
        key: { type: string, description: Device key. Masked. }
    ChannelConfigTelegram:
      type: object
      required: [bot_token, chat_id]
      additionalProperties: false
      properties:
        bot_token: { type: string, description: Bot token from BotFather. Masked. }
        chat_id: { type: string, description: Numeric chat id or @channelname. }
        api_base: { type: string, description: 'Bot API base URL; empty means https://api.telegram.org.' }
    ChannelConfigNtfy:
      type: object
      required: [topic]
      additionalProperties: false
      properties:
        server: { type: string, description: 'ntfy server base URL; empty means https://ntfy.sh.' }
        topic: { type: string }
        token: { type: string, description: Access token; empty for public topics. Masked. }
    ChannelConfigWebhook:
      type: object
      required: [url]
      additionalProperties: false
      properties:
        url: { type: string, description: Receives a JSON POST. The query string and the last path segment are masked. }
        secret: { type: string, description: 'If set, requests carry X-OVP-Signature: sha256=<hex HMAC-SHA256 of the body>. Masked.' }
    ChannelConfigEmail:
      type: object
      required: [host, port, from, to]
      additionalProperties: false
      properties:
        host: { type: string }
        port: { type: integer, minimum: 1, maximum: 65535, description: 'SMTP port, usually 587 for starttls and 465 for tls.' }
        username: { type: string, description: Empty disables SMTP authentication. }
        password: { type: string, description: Masked. }
        from: { type: string }
        to:
          type: array
          items: { type: string }
        tls: { type: string, enum: [starttls, tls, none], default: starttls }
    Silence:
      type: object
      required: [id, scope_type, scope_value, starts_at, ends_at, reason, created_by, created_at]
      properties:
        id: { type: integer, format: int64 }
        scope_type: { type: string, enum: [global, group, device] }
        scope_value: { type: string, description: 'Empty for global, the group name for group, the device id in decimal for device.' }
        starts_at: { type: integer, format: int64 }
        ends_at: { type: integer, format: int64 }
        reason: { type: string }
        created_by: { type: string, description: Username. }
        created_at: { type: integer, format: int64 }
    SilenceInput:
      type: object
      required: [scope_type, ends_at]
      additionalProperties: false
      properties:
        scope_type: { type: string, enum: [global, group, device] }
        scope_value: { type: string, default: '' }
        starts_at: { type: integer, format: int64, default: 0, description: Unix milliseconds; 0 or omitted means now. }
        ends_at: { type: integer, format: int64, description: Must be after starts_at and in the future; at most 366 days after starts_at. }
        reason: { type: string, default: '', maxLength: 200 }
    SilenceList:
      type: object
      required: [items, next_cursor]
      properties:
        items:
          type: array
          items: { $ref: '#/components/schemas/Silence' }
        next_cursor: { type: string, nullable: true, description: Always null; the list is not paginated. }
```

逐个核对 `ChannelConfig*` 的字段名、必填项和默认值说明与任务 5–7 中各渠道的 `…Config` 结构体及其 `Validate` 一致；有出入以代码为准修改 YAML。

Run: `go run github.com/getkin/kin-openapi/cmd/validate@latest proto/openapi.yaml`
Expected: 无输出，退出码 0

- [ ] **Step 2: 写失败的测试**

写入 `hub/alert/routes_channels_silences_test.go`：

```go
package alert

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
)

type channelBody struct {
	ID          int64          `json:"id"`
	Name        string         `json:"name"`
	Type        string         `json:"type"`
	Config      map[string]any `json:"config"`
	Enabled     bool           `json:"enabled"`
	MinSeverity string         `json:"min_severity"`
	CreatedAt   int64          `json:"created_at"`
}

// hookServer records the requests a webhook channel makes.
type hookServer struct {
	*httptest.Server
	mu   sync.Mutex
	reqs []hookRequest
}

type hookRequest struct{ query, signature string }

func newHookServer(t *testing.T) *hookServer {
	t.Helper()
	h := &hookServer{}
	h.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		h.reqs = append(h.reqs, hookRequest{r.URL.RawQuery, r.Header.Get("X-OVP-Signature")})
		h.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(h.Close)
	return h
}

func (h *hookServer) take() []hookRequest {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := h.reqs
	h.reqs = nil
	return out
}

func TestChannelsAPI(t *testing.T) {
	e := newAPIEnv(t)
	hook := newHookServer(t)
	op := auth.RoleOperator

	list := into[listJSON[channelBody]](t, e.call(op, "GET", "/api/v1/channels", nil), 200)
	if list.Items == nil || len(list.Items) != 0 || list.NextCursor != nil {
		t.Fatalf("empty list must be {items: [], next_cursor: null}: %+v", list)
	}

	created := into[channelBody](t, e.call(op, "POST", "/api/v1/channels", map[string]any{
		"name": " ops hook ", "type": "webhook",
		"config": map[string]any{"url": hook.URL + "/hook?token=abc", "secret": "whsec-plain"},
	}), 201)
	if created.ID == 0 || created.Name != "ops hook" || created.Type != "webhook" || !created.Enabled ||
		created.MinSeverity != "info" || created.CreatedAt != e.clk.Now().UnixMilli() {
		t.Fatalf("unexpected created channel: %+v", created)
	}
	if created.Config["url"] != hook.URL+"/********?********" || created.Config["secret"] != "********" {
		t.Fatalf("secrets not masked: %+v", created.Config)
	}

	// The config is encrypted at rest.
	var enc []byte
	if err := e.st.Reader().QueryRow(`SELECT config_enc FROM channels WHERE id=?`, created.ID).Scan(&enc); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(enc, []byte("whsec-plain")) || bytes.Contains(enc, []byte("token=abc")) {
		t.Fatal("channel config is stored in plaintext")
	}

	path := fmt.Sprintf("/api/v1/channels/%d", created.ID)
	good := map[string]any{"url": hook.URL + "/hook"}
	bad := map[string]any{
		"unknown type":            map[string]any{"name": "a", "type": "pager", "config": good},
		"missing type":            map[string]any{"name": "a", "config": good},
		"empty name":              map[string]any{"name": " ", "type": "webhook", "config": good},
		"missing config":          map[string]any{"name": "a", "type": "webhook"},
		"config not an object":    map[string]any{"name": "a", "type": "webhook", "config": "x"},
		"config rejected by type": map[string]any{"name": "a", "type": "webhook", "config": map[string]any{"url": "ftp://example.com"}},
		"unknown config field":    map[string]any{"name": "a", "type": "webhook", "config": map[string]any{"url": hook.URL, "colour": "red"}},
		"unknown min severity":    map[string]any{"name": "a", "type": "webhook", "config": good, "min_severity": "fatal"},
		"masked secret on create": map[string]any{"name": "a", "type": "webhook", "config": map[string]any{"url": hook.URL, "secret": "********"}},
	}
	for name, body := range bad {
		if rec := e.call(op, "POST", "/api/v1/channels", body); rec.Status != 400 {
			t.Errorf("%s: status %d, want 400; body: %s", name, rec.Status, string(rec.Body))
		}
	}
	rec := e.call(op, "POST", "/api/v1/channels", map[string]any{"name": "ops hook", "type": "webhook", "config": good})
	if body := into[errorBody](t, rec, 409); body.Error.Code != "conflict" {
		t.Fatalf("error code %q, want conflict", body.Error.Code)
	}

	// Update with the masked values sent back: the stored secrets are kept.
	updated := into[channelBody](t, e.call(op, "PUT", path, map[string]any{
		"name": "ops hook 2", "enabled": false, "min_severity": "critical", "config": created.Config,
	}), 200)
	if updated.ID != created.ID || updated.Name != "ops hook 2" || updated.Enabled || updated.MinSeverity != "critical" ||
		updated.Type != "webhook" || updated.Config["secret"] != "********" || updated.CreatedAt != created.CreatedAt {
		t.Fatalf("unexpected updated channel: %+v", updated)
	}

	// A test message goes out even though the channel is disabled, signed with
	// the preserved secret and sent to the preserved query string.
	result := into[channelTestJSON](t, e.call(op, "POST", path+"/test", nil), 200)
	if !result.OK || result.Error != "" {
		t.Fatalf("test result: %+v", result)
	}
	reqs := hook.take()
	if len(reqs) != 1 || reqs[0].query != "token=abc" || !strings.HasPrefix(reqs[0].signature, "sha256=") {
		t.Fatalf("hook requests: %+v", reqs)
	}

	for name, body := range map[string]any{
		"type change":                      map[string]any{"name": "ops hook 2", "type": "ntfy", "config": created.Config},
		"address changed but still masked": map[string]any{"name": "ops hook 2", "config": map[string]any{"url": "http://example.com/********?********"}},
	} {
		if rec := e.call(op, "PUT", path, body); rec.Status != 400 {
			t.Errorf("%s: status %d, want 400; body: %s", name, rec.Status, string(rec.Body))
		}
	}
	into[errorBody](t, e.call(op, "PUT", "/api/v1/channels/9999", map[string]any{"name": "x", "config": good}), 404)
	into[errorBody](t, e.call(op, "POST", "/api/v1/channels/9999/test", nil), 404)

	// A failed delivery is a 200 with the reason, and the reason never leaks the query string.
	hook.Close()
	result = into[channelTestJSON](t, e.call(op, "POST", path+"/test", nil), 200)
	if result.OK || result.Error == "" || strings.Contains(result.Error, "token=abc") {
		t.Fatalf("failed test result: %+v", result)
	}

	list = into[listJSON[channelBody]](t, e.call(op, "GET", "/api/v1/channels", nil), 200)
	if len(list.Items) != 1 || list.Items[0].Name != "ops hook 2" || list.Items[0].Config["secret"] != "********" {
		t.Fatalf("list: %+v", list.Items)
	}

	// Deleting a channel removes it from the rules that named it.
	ruleID := e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Threshold: 90, ChannelIDs: []int64{created.ID}})
	if rec := e.call(op, "DELETE", path, nil); rec.Status != 204 || len(rec.Body) != 0 {
		t.Fatalf("delete: %d %q", rec.Status, string(rec.Body))
	}
	rule, err := e.st.GetAlertRule(t.Context(), ruleID)
	if err != nil || len(rule.ChannelIDs) != 0 {
		t.Fatalf("rule still points at the deleted channel: %+v, %v", rule, err)
	}
	into[errorBody](t, e.call(op, "DELETE", path, nil), 404)

	for _, action := range []string{"channel.create", "channel.update", "channel.test", "channel.delete"} {
		if e.auditCount(action) == 0 {
			t.Errorf("no audit entry for %s", action)
		}
	}
	// The audit log must not contain channel secrets.
	var leaks int
	err = e.st.Reader().QueryRow(`SELECT COUNT(*) FROM audit_log WHERE detail LIKE '%whsec%' OR detail LIKE '%token=abc%'`).Scan(&leaks)
	if err != nil || leaks != 0 {
		t.Fatalf("audit log leaks channel secrets: %d rows, err %v", leaks, err)
	}
}

func TestSilencesAPI(t *testing.T) {
	e := newAPIEnv(t)
	dev := e.device("web-1", "edge")
	now := e.clk.Now().UnixMilli()
	hour := time.Hour.Milliseconds()

	list := into[listJSON[silenceJSON]](t, e.call(auth.RoleViewer, "GET", "/api/v1/silences", nil), 200)
	if list.Items == nil || len(list.Items) != 0 || list.NextCursor != nil {
		t.Fatalf("empty list must be {items: [], next_cursor: null}: %+v", list)
	}

	// starts_at omitted: the silence starts now.
	global := into[silenceJSON](t, e.call(auth.RoleOperator, "POST", "/api/v1/silences", map[string]any{
		"scope_type": "global", "ends_at": now + hour, "reason": "maintenance window"}), 201)
	if global.ID == 0 || global.StartsAt != now || global.EndsAt != now+hour || global.Reason != "maintenance window" ||
		global.CreatedBy != "operator" || global.CreatedAt != now || global.ScopeValue != "" {
		t.Fatalf("unexpected silence: %+v", global)
	}
	scheduled := into[silenceJSON](t, e.call(auth.RoleAdmin, "POST", "/api/v1/silences", map[string]any{
		"scope_type": "device", "scope_value": fmt.Sprint(dev), "starts_at": now + hour, "ends_at": now + 2*hour}), 201)
	if scheduled.StartsAt != now+hour || scheduled.ScopeValue != fmt.Sprint(dev) || scheduled.CreatedBy != "admin" {
		t.Fatalf("unexpected scheduled silence: %+v", scheduled)
	}

	bad := map[string]any{
		"missing ends_at":        map[string]any{"scope_type": "global"},
		"ends in the past":       map[string]any{"scope_type": "global", "starts_at": now - 2*hour, "ends_at": now - hour},
		"ends before it starts":  map[string]any{"scope_type": "global", "starts_at": now + 2*hour, "ends_at": now + hour},
		"negative starts_at":     map[string]any{"scope_type": "global", "starts_at": -1, "ends_at": now + hour},
		"longer than 366 days":   map[string]any{"scope_type": "global", "ends_at": now + 367*24*hour},
		"unknown scope":          map[string]any{"scope_type": "tenant", "ends_at": now + hour},
		"group without a name":   map[string]any{"scope_type": "group", "ends_at": now + hour},
		"device that is missing": map[string]any{"scope_type": "device", "scope_value": "999", "ends_at": now + hour},
		"reason too long":        map[string]any{"scope_type": "global", "ends_at": now + hour, "reason": strings.Repeat("x", 201)},
		"unknown field":          map[string]any{"scope_type": "global", "ends_at": now + hour, "colour": "red"},
	}
	for name, body := range bad {
		if rec := e.call(auth.RoleOperator, "POST", "/api/v1/silences", body); rec.Status != 400 {
			t.Errorf("%s: status %d, want 400; body: %s", name, rec.Status, string(rec.Body))
		}
	}

	list = into[listJSON[silenceJSON]](t, e.call(auth.RoleViewer, "GET", "/api/v1/silences", nil), 200)
	if len(list.Items) != 2 || list.Items[0].ID != scheduled.ID || list.Items[1].ID != global.ID {
		t.Fatalf("list: %+v", list.Items)
	}

	// An alert that fires inside the silence is recorded but not announced...
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Threshold: 90, RepeatSec: 1800})
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	if len(e.firing()) != 1 {
		t.Fatalf("alert was not recorded during the silence")
	}
	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("notified during a silence: %+v", sent)
	}
	// ...and announced once the silence is deleted.
	if rec := e.call(auth.RoleOperator, "DELETE", fmt.Sprintf("/api/v1/silences/%d", global.ID), nil); rec.Status != 204 || len(rec.Body) != 0 {
		t.Fatalf("delete: %d %q", rec.Status, string(rec.Body))
	}
	e.clk.Advance(10 * time.Second)
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	if got := eventsOf(e.out.take()); len(got) != 1 || got[0] != "fired" {
		t.Fatalf("sent %v after the silence was deleted, want [fired]", got)
	}
	into[errorBody](t, e.call(auth.RoleOperator, "DELETE", fmt.Sprintf("/api/v1/silences/%d", global.ID), nil), 404)

	// A silence that has ended drops out of the list.
	e.clk.Advance(3 * time.Hour)
	list = into[listJSON[silenceJSON]](t, e.call(auth.RoleViewer, "GET", "/api/v1/silences", nil), 200)
	if len(list.Items) != 0 {
		t.Fatalf("ended silences are still listed: %+v", list.Items)
	}

	for _, action := range []string{"silence.create", "silence.delete"} {
		if e.auditCount(action) == 0 {
			t.Errorf("no audit entry for %s", action)
		}
	}
}

func TestRolesChannelsAndSilences(t *testing.T) {
	e := newAPIEnv(t)
	hook := newHookServer(t)
	channel := map[string]any{"name": "hook", "type": "webhook", "config": map[string]any{"url": hook.URL}}
	silence := map[string]any{"scope_type": "global", "ends_at": e.clk.Now().UnixMilli() + time.Hour.Milliseconds()}

	e.checkRoles([]roleCase{
		{"GET", "/api/v1/channels", nil, auth.RoleOperator},
		{"POST", "/api/v1/channels", channel, auth.RoleOperator},
		{"PUT", "/api/v1/channels/9999", channel, auth.RoleOperator},
		{"DELETE", "/api/v1/channels/9999", nil, auth.RoleOperator},
		{"POST", "/api/v1/channels/9999/test", nil, auth.RoleOperator},
		{"GET", "/api/v1/silences", nil, auth.RoleViewer},
		{"POST", "/api/v1/silences", silence, auth.RoleOperator},
		{"DELETE", "/api/v1/silences/9999", nil, auth.RoleOperator},
	})
}
```

- [ ] **Step 3: 运行测试确认失败**

Run: `go test ./hub/alert -run 'TestChannelsAPI|TestSilencesAPI|TestRolesChannelsAndSilences' -v`
Expected: FAIL（编译错误：`undefined: channelTestJSON`、`undefined: silenceJSON`）

- [ ] **Step 4: 实现**

写入 `hub/alert/routes_channels.go`：

```go
package alert

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/store"
)

type channelJSON struct {
	ID          int64           `json:"id"`
	Name        string          `json:"name"`
	Type        string          `json:"type"`
	Config      json.RawMessage `json:"config"` // always masked
	Enabled     bool            `json:"enabled"`
	MinSeverity string          `json:"min_severity"`
	CreatedAt   int64           `json:"created_at"`
}

type channelInput struct {
	Name        string          `json:"name"`
	Type        string          `json:"type"`
	Config      json.RawMessage `json:"config"`
	Enabled     *bool           `json:"enabled"`
	MinSeverity string          `json:"min_severity"`
}

type channelTestJSON struct {
	OK    bool   `json:"ok"`
	Error string `json:"error"`
}

// toChannelJSON decrypts the config only to mask it; a config that cannot be
// decrypted is shown as an empty object.
func (e *Engine) toChannelJSON(c *store.Channel) channelJSON {
	cfg, _ := e.disp.OpenConfig(c.ConfigEnc)
	return channelJSON{
		ID: c.ID, Name: c.Name, Type: c.Type, Config: notify.MaskConfig(cfg),
		Enabled: c.Enabled, MinSeverity: c.MinSeverity, CreatedAt: c.CreatedAt,
	}
}

// buildChannel validates the input and returns the channel to store, with the
// config sealed. old is the channel being replaced, nil when creating.
func (e *Engine) buildChannel(in *channelInput, old *store.Channel) (store.Channel, error) {
	c := store.Channel{Name: strings.TrimSpace(in.Name), Type: in.Type, Enabled: true, MinSeverity: in.MinSeverity}
	if in.Enabled != nil {
		c.Enabled = *in.Enabled
	}
	if c.MinSeverity == "" {
		c.MinSeverity = "info"
	}
	if c.Name == "" || len(c.Name) > 64 {
		return c, badRequest("name must be 1-64 bytes")
	}
	if !notify.ValidSeverity(c.MinSeverity) {
		return c, badRequest("min_severity must be info, warning or critical")
	}

	var oldCfg json.RawMessage
	if old != nil {
		if c.Type == "" {
			c.Type = old.Type
		}
		if c.Type != old.Type {
			return c, badRequest("the type of a channel cannot be changed; create a new channel instead")
		}
		// If the stored config cannot be decrypted, masked values cannot be
		// resolved and MergeMasked asks for the real ones.
		oldCfg, _ = e.disp.OpenConfig(old.ConfigEnc)
	}
	impl, ok := notify.Get(c.Type)
	if !ok {
		return c, badRequest("type must be one of %s", strings.Join(notify.Types(), ", "))
	}
	if len(in.Config) == 0 {
		return c, badRequest("config is required")
	}
	cfg, err := notify.MergeMasked(in.Config, oldCfg)
	if err != nil {
		return c, badRequest("config: %v", err)
	}
	if err := impl.Validate(cfg); err != nil {
		return c, badRequest("config: %v", err)
	}
	if c.ConfigEnc, err = e.disp.SealConfig(cfg); err != nil {
		return c, err
	}
	return c, nil
}

func nameTaken() error {
	return api.Error(http.StatusConflict, "conflict", "a channel with this name already exists")
}

func (e *Engine) listChannels(w http.ResponseWriter, r *http.Request) error {
	channels, err := e.st.ListChannels(r.Context())
	if err != nil {
		return err
	}
	out := listJSON[channelJSON]{Items: make([]channelJSON, 0, len(channels))}
	for i := range channels {
		out.Items = append(out.Items, e.toChannelJSON(&channels[i]))
	}
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}

func (e *Engine) createChannel(s *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		var in channelInput
		if err := api.DecodeJSON(r, &in); err != nil {
			return err
		}
		c, err := e.buildChannel(&in, nil)
		if err != nil {
			return err
		}
		c.CreatedAt = e.clk.Now().UnixMilli()
		id, err := e.st.CreateChannel(r.Context(), &c)
		if errors.Is(err, store.ErrChannelNameTaken) {
			return nameTaken()
		} else if err != nil {
			return err
		}
		c.ID = id
		s.Audit(r, "channel.create", strconv.FormatInt(id, 10), map[string]any{"name": c.Name, "type": c.Type})
		api.WriteJSON(w, http.StatusCreated, e.toChannelJSON(&c))
		return nil
	}
}

func (e *Engine) updateChannel(s *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		var in channelInput
		if err := api.DecodeJSON(r, &in); err != nil {
			return err
		}
		old, err := e.st.GetChannel(r.Context(), id)
		if errors.Is(err, store.ErrNotFound) {
			return notFound("channel")
		} else if err != nil {
			return err
		}
		c, err := e.buildChannel(&in, old)
		if err != nil {
			return err
		}
		c.ID, c.CreatedAt = id, old.CreatedAt
		switch err := e.st.UpdateChannel(r.Context(), &c); {
		case errors.Is(err, store.ErrChannelNameTaken):
			return nameTaken()
		case errors.Is(err, store.ErrNotFound):
			return notFound("channel")
		case err != nil:
			return err
		}
		s.Audit(r, "channel.update", strconv.FormatInt(id, 10), map[string]any{"name": c.Name, "type": c.Type})
		api.WriteJSON(w, http.StatusOK, e.toChannelJSON(&c))
		return nil
	}
}

func (e *Engine) deleteChannel(s *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		if err := e.st.DeleteChannel(r.Context(), id); errors.Is(err, store.ErrNotFound) {
			return notFound("channel")
		} else if err != nil {
			return err
		}
		s.Audit(r, "channel.delete", strconv.FormatInt(id, 10), nil)
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
}

// testChannel sends one test message and reports the outcome in the body: a
// channel that rejects the message is a result, not an API error.
func (e *Engine) testChannel(s *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		c, err := e.st.GetChannel(r.Context(), id)
		if errors.Is(err, store.ErrNotFound) {
			return notFound("channel")
		} else if err != nil {
			return err
		}
		out := channelTestJSON{OK: true}
		if err := e.disp.Test(r.Context(), id); err != nil {
			out = channelTestJSON{Error: err.Error()}
		}
		s.Audit(r, "channel.test", strconv.FormatInt(id, 10), map[string]any{"name": c.Name, "ok": out.OK})
		api.WriteJSON(w, http.StatusOK, out)
		return nil
	}
}
```

写入 `hub/alert/routes_silences.go`：

```go
package alert

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// maxSilence is the longest silence that can be created.
const maxSilence = 366 * 24 * time.Hour

type silenceJSON struct {
	ID         int64  `json:"id"`
	ScopeType  string `json:"scope_type"`
	ScopeValue string `json:"scope_value"`
	StartsAt   int64  `json:"starts_at"`
	EndsAt     int64  `json:"ends_at"`
	Reason     string `json:"reason"`
	CreatedBy  string `json:"created_by"`
	CreatedAt  int64  `json:"created_at"`
}

type silenceInput struct {
	ScopeType  string `json:"scope_type"`
	ScopeValue string `json:"scope_value"`
	StartsAt   int64  `json:"starts_at"`
	EndsAt     int64  `json:"ends_at"`
	Reason     string `json:"reason"`
}

func toSilenceJSON(s *store.Silence) silenceJSON {
	return silenceJSON{
		ID: s.ID, ScopeType: s.ScopeType, ScopeValue: s.ScopeValue, StartsAt: s.StartsAt, EndsAt: s.EndsAt,
		Reason: s.Reason, CreatedBy: s.CreatedBy, CreatedAt: s.CreatedAt,
	}
}

// listSilences returns the silences that have not ended yet.
func (e *Engine) listSilences(w http.ResponseWriter, r *http.Request) error {
	silences, err := e.st.ListSilences(r.Context())
	if err != nil {
		return err
	}
	now := e.clk.Now().UnixMilli()
	out := listJSON[silenceJSON]{Items: make([]silenceJSON, 0, len(silences))}
	for i := range silences {
		if silences[i].EndsAt > now {
			out.Items = append(out.Items, toSilenceJSON(&silences[i]))
		}
	}
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}

func (e *Engine) createSilence(s *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		var in silenceInput
		if err := api.DecodeJSON(r, &in); err != nil {
			return err
		}
		now := e.clk.Now().UnixMilli()
		sl := store.Silence{
			ScopeType: in.ScopeType, StartsAt: in.StartsAt, EndsAt: in.EndsAt, Reason: in.Reason,
			CreatedBy: username(r), CreatedAt: now,
		}
		scopeValue, err := e.checkScope(r.Context(), in.ScopeType, in.ScopeValue)
		if err != nil {
			return err
		}
		sl.ScopeValue = scopeValue
		if sl.StartsAt < 0 {
			return badRequest("starts_at must not be negative")
		}
		if sl.StartsAt == 0 {
			sl.StartsAt = now
		}
		if sl.EndsAt <= sl.StartsAt || sl.EndsAt <= now {
			return badRequest("ends_at must be after starts_at and in the future")
		}
		if sl.EndsAt-sl.StartsAt > maxSilence.Milliseconds() {
			return badRequest("a silence can last at most 366 days")
		}
		if len(sl.Reason) > 200 {
			return badRequest("reason must be at most 200 bytes")
		}
		id, err := e.st.CreateSilence(r.Context(), &sl)
		if err != nil {
			return err
		}
		sl.ID = id
		s.Audit(r, "silence.create", strconv.FormatInt(id, 10), map[string]any{
			"scope_type": sl.ScopeType, "scope_value": sl.ScopeValue, "starts_at": sl.StartsAt, "ends_at": sl.EndsAt,
		})
		api.WriteJSON(w, http.StatusCreated, toSilenceJSON(&sl))
		return nil
	}
}

func (e *Engine) deleteSilence(s *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		if err := e.st.DeleteSilence(r.Context(), id); errors.Is(err, store.ErrNotFound) {
			return notFound("silence")
		} else if err != nil {
			return err
		}
		s.Audit(r, "silence.delete", strconv.FormatInt(id, 10), nil)
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
}
```

整文件替换 `routes.go`（与任务 14 相比只是 `RegisterRoutes` 多了 channels 与 silences 八行）。

写入 `hub/alert/routes.go`：

```go
package alert

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// RegisterRoutes mounts the alert-related REST routes on the API server.
func (e *Engine) RegisterRoutes(s *api.Server) {
	s.Handle("GET /api/v1/alerts", auth.RoleViewer, e.listAlerts)
	s.Handle("POST /api/v1/alerts/{id}/ack", auth.RoleOperator, e.ackAlert(s))

	s.Handle("GET /api/v1/rules", auth.RoleViewer, e.listRules)
	s.Handle("POST /api/v1/rules", auth.RoleOperator, e.createRule(s))
	s.Handle("PUT /api/v1/rules/{id}", auth.RoleOperator, e.updateRule(s))
	s.Handle("DELETE /api/v1/rules/{id}", auth.RoleOperator, e.deleteRule(s))

	s.Handle("GET /api/v1/channels", auth.RoleOperator, e.listChannels)
	s.Handle("POST /api/v1/channels", auth.RoleOperator, e.createChannel(s))
	s.Handle("PUT /api/v1/channels/{id}", auth.RoleOperator, e.updateChannel(s))
	s.Handle("DELETE /api/v1/channels/{id}", auth.RoleOperator, e.deleteChannel(s))
	s.Handle("POST /api/v1/channels/{id}/test", auth.RoleOperator, e.testChannel(s))

	s.Handle("GET /api/v1/silences", auth.RoleViewer, e.listSilences)
	s.Handle("POST /api/v1/silences", auth.RoleOperator, e.createSilence(s))
	s.Handle("DELETE /api/v1/silences/{id}", auth.RoleOperator, e.deleteSilence(s))
}

// listJSON is the list envelope of the REST API. A nil NextCursor encodes as
// null: there is no next page (unpaginated lists always leave it nil).
type listJSON[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

func badRequest(format string, args ...any) error {
	return api.Error(http.StatusBadRequest, "bad_request", fmt.Sprintf(format, args...))
}

func notFound(what string) error {
	return api.Error(http.StatusNotFound, "not_found", what+" not found")
}

// pathID reads the {id} path value; anything but a positive integer is a 404.
func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, notFound("resource")
	}
	return id, nil
}

func username(r *http.Request) string {
	if p, ok := auth.FromContext(r.Context()); ok && p != nil {
		return p.Username
	}
	return ""
}

// checkScope validates the scope of a rule or silence and returns the
// canonical scope value.
func (e *Engine) checkScope(ctx context.Context, scopeType, scopeValue string) (string, error) {
	switch scopeType {
	case "global":
		if scopeValue != "" {
			return "", badRequest("scope_value must be empty for the global scope")
		}
		return "", nil
	case "group":
		if scopeValue == "" || len(scopeValue) > 64 {
			return "", badRequest("scope_value must be a group name of 1-64 bytes")
		}
		return scopeValue, nil
	case "device":
		id, err := strconv.ParseInt(scopeValue, 10, 64)
		if err != nil || id <= 0 {
			return "", badRequest("scope_value must be a device id")
		}
		if _, err := e.st.GetDevice(ctx, id); errors.Is(err, store.ErrNotFound) {
			return "", badRequest("device %d does not exist", id)
		} else if err != nil {
			return "", err
		}
		return strconv.FormatInt(id, 10), nil
	}
	return "", badRequest("scope_type must be global, group or device")
}
```

- [ ] **Step 5: 运行测试确认通过**

Run: `go test ./hub/alert -v`
Expected: PASS（本任务 3 个新测试，加上任务 11–14 的全部测试）

Run: `go vet ./hub/... && gofmt -l hub/`
Expected: 两条命令都没有输出

- [ ] **Step 6: 提交**

```bash
git add hub/alert/routes.go hub/alert/routes_channels.go hub/alert/routes_silences.go hub/alert/routes_channels_silences_test.go proto/openapi.yaml
git commit -m "feat(alert): add channel CRUD/test and silence routes with OpenAPI contract tests"
```

---

### Task 16: 装配——在 `ovp-hub serve` 中接入分发器、引擎与安全事件

**Files:**
- Modify: `hub/cmd/ovp-hub/` 下含有 `// wire:alert` 标记的文件（计划 3 创建；用 Step 1 的命令定位。本计划看不到它的行号，所以给的是「在标记处加入的完整代码」而不是行号补丁）

**Interfaces:**
- Consumes：
  - 规格第 19 节：`func NewDispatcher(st *store.Store, box *secret.Box, clk clock.Clock) *notify.Dispatcher`、`func NewEngine(st *store.Store, ing *ingest.Hub, n *notify.Dispatcher, bus *stream.Bus, clk clock.Clock, publicURL string) *alert.Engine`、`func (e *Engine) RegisterRoutes(s *api.Server)`、`func (e *Engine) Run(ctx context.Context)`
  - 规格 19.2：扩展点标记 `// wire:alert`、`// app:fields`；装配时可用的成员 `a.cfg`（字段 `PublicURL string`、`ReportInterval time.Duration`）、`a.clk`、`a.box`、`a.st`、`a.ing`、`a.background(fn func(ctx context.Context))`
  - 规格 19.3：成员 `a.bus`（`*stream.Bus`）、`a.api`（`*api.Server`）；`func (s *Server) OnSecurity(fn func(title, body string))`（登录锁定等安全事件的钩子）
  - 本计划：`func (d *Dispatcher) Close()`、`func (d *Dispatcher) Security(title, body string)`（任务 9）、`func (e *Engine) SetReportInterval(d time.Duration)`（任务 12）
- Produces：`ovp-hub serve` 启动后，告警引擎每 10 秒求值一次，本计划的 14 条路由可用，首次启动写入 5 条默认规则，登录锁定等安全事件发往全部启用渠道。

- [ ] **Step 1: 定位扩展点**

Run: `grep -rn 'wire:alert\|wire:update\|wire:api\|app:fields' hub/cmd/ovp-hub/`
Expected: 各标记恰好出现一次；`// wire:alert` 位于 `// wire:api` 之后、`// wire:update` 之前（规格第 19 节的装配顺序：`… → api.New → notify.NewDispatcher → alert.NewEngine（并 RegisterRoutes）→ update → maintenance → 启动 HTTP 服务`）。

Run: `grep -n 'func (a \*app) background\|a\.st\.Close()\|defer' hub/cmd/ovp-hub/*.go | grep -v _test`
Expected: 能看到 `background` 的定义，以及进程退出时关闭数据库的位置（`defer a.st.Close()` 或一个统一的关闭函数）。记下退出清理是用 `defer` 还是别的机制，Step 2 的 `disp.Close` 要接到同一机制上。

- [ ] **Step 2: 在 `// wire:alert` 处加入装配代码**

保留标记行本身，在它下面加入：

```go
	// wire:alert
	disp := notify.NewDispatcher(a.st, a.box, a.clk)
	defer disp.Close()
	a.api.OnSecurity(disp.Security)

	engine := alert.NewEngine(a.st, a.ing, disp, a.bus, a.clk, a.cfg.PublicURL)
	engine.SetReportInterval(a.cfg.ReportInterval)
	engine.RegisterRoutes(a.api)
	a.background(engine.Run)
```

在同一文件的 import 块中加入：

```go
	"github.com/tsix2019/omniviewplus/hub/alert"
	"github.com/tsix2019/omniviewplus/hub/notify"
```

要求：
- `disp.Close()` 必须在数据库关闭**之前**执行。如果标记所在的函数一直运行到进程退出、并且数据库也是在这个函数里用 `defer` 关闭的，上面的 `defer disp.Close()` 自然满足（`defer` 后进先出）。如果该函数在装配完成后就返回（清理由别处统一做），把 `defer disp.Close()` 换成 Step 1 里看到的那套清理机制的等价写法（例如往关闭回调列表里追加 `disp.Close`），不要让它在装配函数返回时就被执行。
- `a.api.OnSecurity(disp.Security)`：`disp.Security` 是方法值，类型正好是 `func(title, body string)`。接上后，计划 4 在登录锁定等处触发的安全事件以 `security` 事件发往全部启用渠道，不受渠道最低级别限制（任务 9 的 `TestSecurityBypassesMinSeverity` 覆盖发送一侧）。
- `engine.Run` 的签名是 `func(ctx context.Context)`，可以直接交给 `a.background`；`a.background` 传入的上下文在进程退出时取消，引擎随之停止。
- `RegisterRoutes` 在开始监听之前调用——标记的位置已经保证这一点。

- [ ] **Step 3: 构建并跑全部测试**

没有网页构建产物时，`hub/cmd/ovp-hub` 需要 `-tags nowebui` 才能编译（规格 19.3）。

Run: `go build -tags nowebui ./... && go vet -tags nowebui ./hub/...`
Expected: 无输出，退出码 0

Run: `go test -tags nowebui ./hub/...`
Expected: 每个包 `ok`（或 `no test files`），没有 `FAIL`

- [ ] **Step 4: 冒烟验证路由已挂上**

```bash
go build -tags nowebui -o /tmp/ovp-hub ./hub/cmd/ovp-hub
OVP_DATA_DIR="$(mktemp -d)" OVP_LISTEN=127.0.0.1:14399 /tmp/ovp-hub serve &
HUB_PID=$!
curl -s -o /dev/null --retry 30 --retry-connrefused --retry-delay 1 http://127.0.0.1:14399/healthz
for p in alerts rules channels silences; do
  curl -s -o /dev/null -w "$p %{http_code}\n" http://127.0.0.1:14399/api/v1/$p
done
curl -s -o /dev/null -w "missing %{http_code}\n" http://127.0.0.1:14399/api/v1/no-such-route
kill $HUB_PID; wait $HUB_PID 2>/dev/null
```

Expected: 全新的数据目录还没有创建管理员，已注册的 `/api/v1` 路由一律返回 409 `setup_required`（规格 19.3），未注册的路径是 JSON 404：

```
alerts 409
rules 409
channels 409
silences 409
missing 404
```

前四行出现 `404` 说明 `RegisterRoutes` 没有被调用。进程应在 `kill` 后几秒内干净退出（没有 `panic`，没有卡住）；卡住时检查 `engine.Run` 是否交给了 `a.background`、`disp.Close` 是否接到了退出清理上。

- [ ] **Step 5: 提交**

```bash
git add hub/cmd/ovp-hub
git commit -m "feat(hub): wire notification dispatcher, alert engine and security events into serve"
```

---

### Task 17: 人工验证——飞书、企业微信、钉钉真实机器人

任务 5 的测试只对着 `httptest` 假服务器验证了请求的形状和签名的测试向量。三家的签名细节和成功/失败响应体只有真实机器人能最终确认（「第三方接口依据」里标了**须确认**的两处尤其如此）。本任务需要人来做：建机器人、看群里是否真的收到消息。

**Files:**
- Create: `hub/notify/real_test.go`
- Modify: `docs/superpowers/plans/2026-12-10-p1-05-alert-notify.md`（把验证结果记到「第三方接口依据」表里）
- Modify（仅当验证发现不符）: `hub/notify/feishu.go`、`hub/notify/wecom.go`、`hub/notify/dingtalk.go`、`hub/notify/httpx.go` 及对应测试

**Interfaces:**
- Consumes（包 `notify`）：`Get(typ string) (Channel, bool)`、`Channel.Validate`、`Channel.Send`、`Message`、`EventFired`、`EventResolved`
- Produces：`TestRealBots`（没有设置环境变量时全部跳过，所以可以留在仓库里，CI 不受影响）

官方文档（建机器人和排错时对照）：
- 飞书自定义机器人：<https://open.feishu.cn/document/client-docs/bot-v3/add-custom-bot>
- 企业微信群机器人：<https://developer.work.weixin.qq.com/document/path/91770>
- 钉钉自定义机器人接入：<https://open.dingtalk.com/document/orgapp/custom-robots-send-group-messages>；安全设置（加签）：<https://open.dingtalk.com/document/robots/customize-robot-security-settings>

- [ ] **Step 1: 写验证用的测试**

这个测试用真实的系统时间（`time.Now()`）作为 `Message.At`，因为飞书和钉钉会校验签名里的时间戳与它们服务器时间的差；这是全计划唯一不走 `internal/clock` 的地方。

写入 `hub/notify/real_test.go`：

```go
package notify

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"
)

// TestRealBots sends real messages to real group bots (plan 5, task 17). Each
// subtest is skipped unless its environment variable holds the channel config
// as JSON, for example:
//
//	OVP_REAL_FEISHU='{"webhook":"https://open.feishu.cn/open-apis/bot/v2/hook/xxxx"}'
//	OVP_REAL_DINGTALK_SIGNED='{"webhook":"https://oapi.dingtalk.com/robot/send?access_token=xxxx","secret":"SECxxxx"}'
func TestRealBots(t *testing.T) {
	cases := []struct {
		env, typ string
		signed   bool
	}{
		{"OVP_REAL_FEISHU", "feishu", false},
		{"OVP_REAL_FEISHU_SIGNED", "feishu", true},
		{"OVP_REAL_WECOM", "wecom", false},
		{"OVP_REAL_DINGTALK", "dingtalk", false},
		{"OVP_REAL_DINGTALK_SIGNED", "dingtalk", true},
	}
	for _, c := range cases {
		t.Run(c.env, func(t *testing.T) {
			raw := os.Getenv(c.env)
			if raw == "" {
				t.Skipf("%s is not set", c.env)
			}
			cfg := json.RawMessage(raw)
			ch, ok := Get(c.typ)
			if !ok {
				t.Fatalf("channel type %q is not registered", c.typ)
			}
			if err := ch.Validate(cfg); err != nil {
				t.Fatalf("config rejected: %v", err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			for _, event := range []string{EventFired, EventResolved} {
				msg := Message{
					Event: event, Severity: "critical", Title: "Disk almost full",
					Body:   "disk.usage on / is 96% (threshold 90%)\n第二行：中文、换行与符号 <&> 的显示检查",
					Device: "web-1", URL: "https://example.com/devices/1", At: time.Now(),
				}
				if err := ch.Send(ctx, cfg, msg); err != nil {
					t.Fatalf("send %s: %v", event, err)
				}
			}
			if !c.signed {
				return
			}

			// A wrong secret must come back as an error. This proves both that the
			// bot checks the signature and that the failure response is recognised.
			var m map[string]any
			if err := json.Unmarshal(cfg, &m); err != nil {
				t.Fatal(err)
			}
			secret, _ := m["secret"].(string)
			if secret == "" {
				t.Fatalf("%s must contain a secret", c.env)
			}
			m["secret"] = secret + "x"
			wrong, _ := json.Marshal(m)
			msg := Message{Event: EventFired, Severity: "info", Title: "This message must NOT arrive", At: time.Now()}
			err := ch.Send(ctx, wrong, msg)
			if err == nil {
				t.Fatal("a wrong signing secret was accepted: the failure response is not detected")
			}
			t.Logf("wrong secret rejected as expected: %v", err)
		})
	}
}
```

Run: `go test ./hub/notify -run TestRealBots -v`
Expected: PASS，五个子测试全部 `SKIP`（`OVP_REAL_… is not set`）

- [ ] **Step 2: 提交测试**

```bash
git add hub/notify/real_test.go
git commit -m "test(notify): add env-gated real-bot verification for feishu, wecom and dingtalk"
```

- [ ] **Step 3: 准备机器人（人工）**

在一个只有自己的测试群里各建机器人，共五个配置：

| 环境变量 | 机器人 | 安全设置 |
|---|---|---|
| `OVP_REAL_FEISHU` | 飞书自定义机器人 A | 自定义关键词：`Time`（本系统每条通知都有一行 `Time: …`） |
| `OVP_REAL_FEISHU_SIGNED` | 飞书自定义机器人 B | 签名校验（记下密钥） |
| `OVP_REAL_WECOM` | 企业微信群机器人 | 无（企业微信群机器人没有签名设置） |
| `OVP_REAL_DINGTALK` | 钉钉自定义机器人 A | 自定义关键词：`Time` |
| `OVP_REAL_DINGTALK_SIGNED` | 钉钉自定义机器人 B | 加签（记下 `SEC` 开头的密钥） |

把配置导出为环境变量（值是该渠道的 `config` JSON；**不要把这些值写进任何文件或提交**）：

```bash
export OVP_REAL_FEISHU='{"webhook":"https://open.feishu.cn/open-apis/bot/v2/hook/<token-A>"}'
export OVP_REAL_FEISHU_SIGNED='{"webhook":"https://open.feishu.cn/open-apis/bot/v2/hook/<token-B>","secret":"<secret-B>"}'
export OVP_REAL_WECOM='{"webhook":"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=<key>"}'
export OVP_REAL_DINGTALK='{"webhook":"https://oapi.dingtalk.com/robot/send?access_token=<token-A>"}'
export OVP_REAL_DINGTALK_SIGNED='{"webhook":"https://oapi.dingtalk.com/robot/send?access_token=<token-B>","secret":"<SEC-secret-B>"}'
```

（尖括号里是你自己机器人的值；没有某个平台的账号时不设置对应变量，该子测试会跳过，并在 Step 5 的记录里写明「未验证」。）

- [ ] **Step 4: 运行并逐项核对（人工）**

Run: `go test ./hub/notify -run TestRealBots -v -count=1`
Expected: 设置了变量的子测试 `PASS`，带 `_SIGNED` 的子测试各有一行 `wrong secret rejected as expected: …`

核对清单（每项打勾；任何一项不符都要走 Step 5 的修正）：

- [ ] 飞书 A（关键词）：群里收到 2 条消息，第一条以 `[CRITICAL] Disk almost full` 开头，第二条以 `[RESOLVED] Disk almost full` 开头
- [ ] 飞书 B（签名）：群里收到同样的 2 条；**没有**收到标题为 `This message must NOT arrive` 的消息；日志里错误文本含飞书的错误码（文档写的是 `19021`）
- [ ] 企业微信：群里收到 2 条；用 `curl -s -X POST -H 'Content-Type: application/json' -d '{"msgtype":"text","text":{"content":"Time: response shape check"}}' '<webhook 地址>'` 看到的响应体是 `{"errcode":0,"errmsg":"ok"}`
- [ ] 企业微信失败响应：把上一条命令地址里的 `key` 改错一位再发，记录响应体（应为非零 `errcode`，HTTP 状态码也记下）
- [ ] 钉钉 A（关键词）：群里收到 2 条；用同样形状的 `curl` 确认成功响应体是 `{"errcode":0,"errmsg":"ok"}`
- [ ] 钉钉 B（加签）：群里收到 2 条；**没有**收到 `This message must NOT arrive`；日志里错误文本含钉钉返回的 `errcode` 和 `errmsg`（记下具体值）
- [ ] 三家的消息里：中文正常显示、两行正文之间确实换行、`<&>` 原样显示没有被转义成 `&lt;` 之类、链接 `https://example.com/devices/1` 可点
- [ ] 每条消息都有 `Device: web-1` 和 `Time: YYYY-MM-DD HH:MM:SS UTC` 两行，时间与当前 UTC 时间一致
- [ ] 错误文本里**没有**出现 webhook 地址中的 `key=` / `access_token=` 的值（任务 4 的地址脱敏在真实错误上也生效）

再通过面板接口走一遍完整链路（需要一个 operator 及以上角色的 API 令牌，在面板里创建后放进变量 `OVP_PAT`；`serve` 按任务 16 Step 4 的方式在本机启动，并先在面板里完成初始化）：

```bash
curl -s -X POST http://127.0.0.1:14399/api/v1/channels \
  -H "Authorization: Bearer $OVP_PAT" -H 'Content-Type: application/json' \
  -d "{\"name\":\"feishu-signed\",\"type\":\"feishu\",\"config\":$OVP_REAL_FEISHU_SIGNED}"
```

Expected: HTTP 201，返回的 `config.secret` 是 `********`，`config.webhook` 以 `/hook/********` 结尾（令牌没有回显）。记下返回的 `id`，然后：

```bash
curl -s -X POST http://127.0.0.1:14399/api/v1/channels/<id>/test -H "Authorization: Bearer $OVP_PAT"
```

Expected: `{"ok":true,"error":""}`，群里收到一条 `[TEST] Test notification`。

- [ ] 面板接口创建渠道并测试发送成功（上面两条命令）

- [ ] **Step 5: 记录结果，必要时修正**

把结果写回本文档「第三方接口依据」表：企业微信和钉钉两行里的「**须在任务 17 用真实机器人确认**」改成「已于 <日期> 用真实机器人确认」并写上实际看到的成功响应体和签名错误时的响应体；未能验证的平台写「未验证（无账号）」。

如果某一项不符，按下面的对应关系修正，补一条能复现的 `httptest` 用例（把真实响应体原样放进假服务器），再重跑 Step 4：

| 现象 | 修正位置 |
|---|---|
| 群里收到了消息但测试报错 | 成功响应体与假定不同：飞书改 `feishu.go` 里对 `code` 的判定；企业微信、钉钉改 `httpx.go` 的 `checkErrcode` |
| 带签名的发送全部被拒 | 签名算法或时间戳单位不对：对照官方文档改 `feishu.go` 的 `feishuSign`（秒）或 `dingtalk.go` 的 `dingtalkSign`（毫秒），并同步更新任务 5 测试里的测试向量 |
| 错误密钥的消息也被接受（`a wrong signing secret was accepted`）且群里没收到 | 失败响应没有被识别成错误：改对应渠道的响应判定 |
| 中文乱码或 `<&>` 被转义 | 检查 `httpx.go` 的 `encodeJSON`（应关闭 HTML 转义）和 `Content-Type` 的 `charset=utf-8` |

Run: `go test ./hub/notify -count=1`
Expected: `ok`

```bash
git add docs/superpowers/plans/2026-12-10-p1-05-alert-notify.md hub/notify
git commit -m "docs(notify): record real-bot verification results for feishu, wecom and dingtalk"
```

验证完成后在各平台**删除测试机器人或重置其 webhook**，并 `unset` 上面的环境变量。

---

## 规格澄清

写计划时遇到的规格歧义与缺口，以及本计划采取的读法。编号被正文引用，追加新条目时接在末尾，不要重排。

1. **通知文字的语言。** 规格没有定义服务端的界面语言（`users.locale` 是每个用户的，渠道没有语言属性）。本计划的通知标题、正文和 5 条默认规则的名称一律用英文（`[CRITICAL] High CPU usage`、`Device: web-1`、`Time: … UTC`）。默认规则名可在面板里改。若以后要中文通知，需要规格先给渠道或全局加一个语言设置。
2. **上报间隔如何传给引擎。** 第 19 节的 `NewEngine` 没有上报间隔参数，而「无数据」判定（3 × 上报间隔）和默认离线阈值都需要它。本计划加了 `(*Engine).SetReportInterval(d)`，由 `serve` 在 `// wire:alert` 处用 `a.cfg.ReportInterval` 调用；不调用时用 30 秒。
3. **渠道配置的加解密。** `Engine` 拿不到 `secret.Box`（`NewEngine` 没有这个参数），而渠道路由需要加密保存、解密后掩码返回。本计划通过 `Dispatcher.SealConfig` / `OpenConfig` 借用分发器持有的 `Box`。
4. **系统审计。** 第 19 节没有列出 store 写审计日志的方法。「通知最终失败」需要一条不属于任何用户的审计记录，本计划自带 `Store.InsertSystemAudit`（`user_id` 为 NULL，`username` 为 `system`，`ip` 为空）。用户操作的审计走计划 4 的 `api.Server.Audit`。
5. **探测告警的连续失败计数。** 第 19 节没有「探测结果到达」的回调，本计划每个周期从 `probe_results_raw` 读最近 N 次结果判断（无内存计数，重启后自然正确）。探测告警的级别取探测自己的 `severity`，`alerts.rule_id` 为 NULL；连续失败次数、重发间隔和渠道取生效的 `probe` 规则。
6. **离线判定。** 按规格的公式用 `devices.last_seen` 与阈值比较，不用 `ingest.Hub.Online`；`NewEngine` 的 `ing` 参数被保存但目前未使用。进程启动后的前 120 秒不触发新的离线告警（给采集端重连留时间），已有的离线告警照常恢复。
7. **补发、重发与恢复通知的精确定义。** 「静默结束时仍在触发的告警补发一次」实现为：`last_notified_at == 0` 的进行中告警在不处于静默时发一次 `fired`（同时覆盖重启后的恢复）。已确认（ack）的告警不再重发，但恢复时仍通知。恢复通知只发给「曾经通知过」的告警（`last_notified_at > 0`）——静默期间触发又在静默期间恢复的告警全程不打扰。
8. **设备、规则、探测被删除后的告警。** `alerts.device_id` 是 `ON DELETE CASCADE`，删设备时其告警记录（含历史）随之消失。规则被删除或禁用、探测被删除或禁用、设备移出规则范围时，对应的进行中告警在下个周期标记为恢复，不发通知。已卸载的磁盘等「标签消失」的指标告警不会自动恢复（没有新数据就不做判断），需要人工确认或删规则。
9. **安全事件的触发入口。** 规格 19.3 给出了钩子 `api.Server.OnSecurity(fn func(title, body string))`；本计划提供 `Dispatcher.Security(title, body)` 并在任务 16 的 `// wire:alert` 处用 `a.api.OnSecurity(disp.Security)` 接上。哪些事件会触发由计划 4 决定（登录锁定等）。通过命令行 `ovp-hub user reset-password` 重置密码时服务不在运行，按 19.3 只写审计日志、不发通知。
10. **同层多条规则。** 规格 9.1（修订后）：对每台设备、每种 `(kind, metric)`，最具体层级（device > group > global）上的**全部**启用规则都生效并各自独立求值，更低层级被完全覆盖。`effectiveRules` 因此返回一个扁平切片（同一 `(kind, metric)` 可有多条），接口不再对相同 `(scope_type, scope_value, kind, metric)` 返回 409。指标规则的去重键含 `rule_id`，多条互不干扰。离线和探测的去重键（`offline:dev:<id>`、`probe:<id>`）不含 `rule_id`，同层有多条时无法各自成一条告警，本计划取**阈值最小**的一条驱动（阈值相同取 id 最小），其余对该设备不起作用；若希望离线也能分两档，需要规格先改去重键。默认规则只在第一次启动时写入一次（设置项 `alert.defaults_seeded`），用户删掉后不会再生。
11. **列表与分页。** 只有 `GET /alerts` 分页（`limit` + `cursor`，`cursor` 是上一页最后一条的 id 的十进制串）。`/rules`、`/channels`、`/silences` 数量很小，一次返回全部，`next_cursor` 恒为 `null`（与规格 19.3「最后一页返回 `next_cursor: null`」的约定一致；`GET /alerts` 也只在还有下一页时才给出字符串游标，最后一页同样是 `null`），但仍用同一个 `{items, next_cursor}` 外壳。Go 侧 `listJSON[T].NextCursor` 是 `*string`，OpenAPI 中四个列表结构的 `next_cursor` 都是 `{ type: string, nullable: true }`，前端只把 `null` 当作「没有下一页」。`GET /silences` 只返回尚未结束的静默（已结束的仍留在表里，不提供接口查询）。
12. **掩码的范围。** 按协调者转达的规格修订：`webhook`/`url` 字段除查询串外，路径的最后一段也掩码（飞书的令牌在 `/hook/<token>`，只掩码查询串会泄露它）；写计划时规格 9.3 的文字仍只写了查询串，以修订为准。于是飞书显示为 `…/bot/v2/hook/********`，企业微信 `…/cgi-bin/webhook/********?********`，钉钉 `…/robot/********?********`；没有路径或路径以 `/` 结尾时路径不动。「掩码值表示不修改」的判定是：提交值与**已保存值的掩码形式**完全相同才取回旧值；含掩码但不相同（改了主机、路径其他部分，或只掩了一处）返回 400，要求填写完整地址。副作用是通用 Webhook 的路径最后一段即使不是密钥也会被掩码。渠道的 `type` 创建后不可改。
13. **对计划 4 的依赖。** 均已由规格 19.3 确认，本计划不再有对计划 4 的假定：OpenAPI 3.0、路径写全、组件名 `Error` / `Limit` / `Cursor`；主题常量 `stream.TopicAlerts`；装配成员 `a.api`、`a.bus` 与钩子 `OnSecurity`；路由测试只用共享装配包 `hub/hubtest`（`hubtest.New(t)`、`Env.Server`、`Env.Do` 返回 `*hubtest.Response`、角色 `hubtest.Anonymous` / `hubtest.ReadOnly`、用户名即角色名），本计划不自建装配、不直接向 `users` / `api_tokens` 表插数据；Cookie 会话下无请求体的变更请求也要带 `Content-Type: application/json`（`hubtest.Do` 用 Bearer 令牌并自动带上该头）。角色测试额外断言 read 范围令牌对本计划的写接口返回 403。
14. **回退与限流的细节。** 「目标渠道全部失败时回退到其他全部启用渠道」中的「其他渠道」仍受各自 `min_severity` 限制（`security` 事件除外）。超过每分钟 20 条被合并成的「另有 N 条告警」摘要计为已送达，不触发回退。回退发送只尝试一次，不再重试。
15. **接口细节。** 创建返回 201，更新返回 200，删除返回 204；路径里的 id 不是正整数时返回 404。`POST /channels/{id}/test` 发送失败时仍返回 200，结果在 `{ok, error}` 里（渠道拒收是结果，不是接口错误）。删除渠道时把它的 id 从所有规则的 `channel_ids` 中摘除；摘空后该规则变为「发往全部启用渠道」。
16. **关键词机器人。** 飞书和钉钉的「自定义关键词」安全设置要求消息包含指定关键词。本系统每条通知都有一行 `Time: …`，所以关键词可设为 `Time`；这一点应写进面板的渠道帮助文字（计划 6）。

## 自检

按 writing-plans 技能的自检清单逐项检查后的结论（发现的问题已在正文中直接改掉）。

**1. 规格覆盖**

| 规格要求 | 任务 |
|---|---|
| 8.3 `channels` / `alert_rules` / `alerts` / `silences` 的读写 | 1、2、3 |
| 9.1 规则生效（最具体层级上的全部规则、同层多条独立求值）、默认规则 | 11（选择）、12（`TestRulesAtTheSameLevelFireIndependently`）、13（离线/探测取最严一条） |
| 9.2 状态机：pending / firing / 恢复阈值滞回、先写库、去重键、无数据、重发、静默与补发 | 12、13 |
| 9.2 离线、探测告警；孤儿告警清理 | 13 |
| 9.3 `Message`、`Channel`、`Register` / `Get`、八种渠道 | 4、5、6、7 |
| 9.3 密钥加密保存、掩码、掩码值表示不修改 | 8、15 |
| 9.3 分发：每渠道队列、重试、超时、最低级别、全部失败回退、审计 `notify.failed` | 9 |
| 9.3 每渠道每分钟 20 条与摘要 | 10 |
| 9.3 安全事件 | 9（发送）、16 Step 2（`a.api.OnSecurity(disp.Security)`） |
| 10 角色矩阵（确认告警、创建静默、规则与渠道管理） | 14、15 的 `checkRoles` |
| 11 路由：alerts 列表与确认、rules、channels（含 test）、silences | 14、15 |
| 11 OpenAPI 描述与契约测试 | 14、15（每次请求都按 `openapi.yaml` 校验响应） |
| 12 SSE 事件 `alert.fired` / `alert.resolved` | 12 |
| 19 签名：`NewDispatcher`、`Send`、`Test`、`NewEngine`、`Run`、`RegisterRoutes` | 9、12、14、15 |
| 19 `serve` 装配顺序 | 16 |
| 飞书 / 企业微信 / 钉钉真实机器人验证 | 17 |

没有落在任务之外的要求。规格未给机制而本计划未实现的点只有一处，已在澄清 8（标签消失的指标告警）中写明；命令行重置密码不发通知是规格 19.3 的明确规定（澄清 9）。

**2. 占位符扫描**

全文搜索 `TBD`、`TODO`、`待定`、`类似任务`、`同上`、`适当的错误处理`：没有出现在任务步骤里。每个写代码的步骤都给出了完整文件内容；每个运行步骤都给出了命令和期望输出。任务 16 因为看不到计划 3 的 `serve` 文件，给出的是「定位标记的命令 + 在 `// wire:alert` 处加入的完整代码 + 清理顺序约束」，没有行号补丁；任务 17 的尖括号内容是操作者自己机器人的密钥，按要求不得写入文件。

**3. 类型与名字一致性**

- 任务 1–15 的全部代码块按「写入 `路径`：」的约定抽取到一个临时模块里（计划 1/3/4 的部分用符合第 19 节签名的最小替身，数据库用真实的 `modernc.org/sqlite` 和规格 8.3 的表结构，`openapi.yaml` 由本计划的片段加一个最小的公共部分拼成），`gofmt -l` 无输出，`go vet ./hub/...` 通过，`go test -count=3 ./hub/...` 通过。任务 16、17 的代码片段未在该模块中运行（16 依赖看不到的 `serve` 文件；17 的测试文件已确认能编译且在未设环境变量时跳过）。
- 各任务 Interfaces 块中的签名与实现一致：`listJSON[T]`、`pathID`、`badRequest`、`notFound`、`username`、`checkScope` 在任务 14 定义、任务 15 使用；`routes.go` 在任务 15 整文件替换，内容是任务 14 的版本加 8 行路由。
- 顶部「本计划新增的导出接口」列表已补上 `notify.Types()`；其余与各任务一致。
- OpenAPI 的字段名与 Go 结构体的 `json` 标签一一对应（契约测试对每个响应做了校验）；`ChannelConfig*` 八个结构的字段与任务 5–7 的配置结构体核对过（`email` 的 `port` 为必填）。

`hub/hubtest` 在临时模块里也是替身，按规格 19.3 公布的导出接口（`Env` 字段、`Do` / `Response`、`Anonymous` / `ReadOnly`、用户名）写成；全部路由测试在它上面跑通。
