# 第 6 期计划 2：告警合并摘要 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 给每个通知渠道加一个可选的合并时间段 `digest_sec`：开启后，级别不是 critical 的告警通知（`fired`、`resolved`、`repeat`、`escalated`）在该渠道的发送 worker 里攒成一条摘要（新事件类型 `digest`）定时发出，critical 告警、安全事件、报告和测试仍立即单独发送；同时让限流产生的合并消息列出被合并的告警标题并按服务端语言生成。

**Architecture:** 设置存在 `channels.digest_sec` 新列（迁移 `0009_v08.sql`），由渠道 REST 读写、网页渠道表单编辑。`notify.Dispatcher.Send` 在列出渠道时把每个目标渠道当时的 `digest_sec` 放进 job；渠道 worker 在限流检查之前把可合并的 job 折进本渠道唯一的「待发摘要」（第一条进入时用注入的时钟开始计时），到期后用纯函数 `buildDigest` 生成一条 `digest` 消息，按普通消息走限流（满额时像报告一样等到下一个窗口）、重试，全部失败写审计、不转发备用渠道。服务端正常退出时，`serve` 改为调用新的 `Dispatcher.Shutdown(ctx)`：先让每个 worker 立即发出待发摘要（每份一次尝试），再 `Close`。摘要语言读 `settings` 表的 `install.locale`（`zh-CN` 中文，其余英文）。

**Tech Stack:** Go 1.26、标准库（`slices`、`time`、`context`）、`modernc.org/sqlite`（经 `hub/store`）、`internal/clock`、`hub/hubtest`（kin-openapi 契约校验）；网页：Vue 3、TypeScript、vue-i18n、Vitest；手机：Expo / Jest（只重新生成客户端并识别新事件）；官网：VitePress。

本文是第 6 期计划 2/3。规格来源：[第 6 期规格](../specs/2026-12-17-phase-6-alerting-polish-spec.md) 第 3 节（B 告警合并摘要）与第 6 节验收标准 5。前置：第 1–5 期完成；按规格第 7 节，本计划在计划 1 之后实施，但不依赖计划 1 的任何代码（计划 1 不加迁移）。

## Global Constraints

- Go 模块 `github.com/tsix2019/omniviewplus`，仓库根目录单一模块，`go 1.26`，`CGO_ENABLED=0`。
- **不新增任何 Go 依赖，也不新增前端或手机端依赖。**
- 代码标识符、注释、提交信息、日志用英文；提交信息用约定式提交（`feat:`、`fix:`、`test:`、`docs:`），每条提交信息以 `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>` 结尾。本文说明文字用简体中文。
- 分支 `phase-6`，只做本地提交：不推送、不建远端、不开 PR。暂存只写明确路径，提交用 `git commit ... --only -- <paths>`（新文件先 `git add <path>`），绝不 `git add -A`。不运行 `git reset`、`git stash`、`git checkout -- .`、`git read-tree`。
- 工具链（沿用 `.superpowers/sdd/p5-impl-common.md`）：每条要用 Go 的命令先 `export PATH="/c/Program Files/Go/bin:$HOME/go/bin:$PATH"`；后端构建与测试一律带 `-tags nowebui`；`-race` 只能在 Docker（`golang:1.26`）里跑，命令见 `.superpowers/sdd/env.md`；手机端命令前加 `EXPO_NO_TELEMETRY=1`；不要运行 `corepack enable`。
- 每次提交前对改过的 Go 文件运行 `gofmt -w <files>`（本文代码块的字段对齐以 gofmt 结果为准）。
- 数据库时间一律为 Unix 毫秒整数；REST 的 JSON 字段一律 snake_case。所有写操作经 `store.Store.Write`。
- 所有依赖时间的逻辑通过 `internal/clock.Clock` 注入；测试中不使用固定 `sleep`。出现的 `time.After(5 * time.Second)`（`recv` 辅助函数）和 `context.WithTimeout(..., 5*time.Second)` 只是「超时即失败」的保护。
- REST 错误格式 `{"error": {"code": "...", "message": "..."}}`；本计划只用 `bad_request`（400，经 `hub/alert` 现有的 `badRequest(format, args...)`）。每个变更操作写审计日志；角色限制与现有渠道路由相同（`operator` 及以上）。
- 每次修改 `proto/openapi.yaml` 都要重新生成并提交两份 TS 客户端：`pnpm --dir web run gen:api` 与 `pnpm --dir mobile run gen:api`，再跑 `pnpm --dir web run check:api` 与 `EXPO_NO_TELEMETRY=1 pnpm --dir mobile run check:api`。
- 界面文案全部走语言包；`web/src/i18n/en.json` 与 `zh-CN.json` 键集合必须一致；`ja.json` 同步加键；`zh-TW.json` 只由 `pnpm --dir site run zh-tw:json` 生成，不手改。
- 真实通知服务一律不发送；测试只用假渠道与 `httptest`。
- 规格 B 的固定取值（原样引用）：`digest_sec` 「取值只能是 0（关闭）、60、300、900、1800；其他值接口返回 400」；摘要标题「`最近 M 分钟内 N 条告警` / `N alerts in the last M minutes`」；正文「最多列 20 条，其余写「另有 K 条」」；主题标签「`[摘要]` / `[DIGEST]`」；限流「每分钟 20 条的限流仍然有效，一条摘要算一次发送」；限流合并消息「列出被合并的告警标题（最多 20 条），并按服务端语言生成」。
- 用户决定 4：「开启合并后，critical 告警仍立即单独发送」（包括它的恢复与升级）。用户决定 5：摘要语言「跟随服务端语言 `install.locale`」。
- 本计划不做：容器异常规则与采集端体积上限（计划 1）；第 5 节打磨项（计划 3，其中第 2 项 zh-TW 推送通用文字、第 12 项报告邮件属于计划 3）。

## 文件结构

| 文件 | 动作 | 职责 |
|---|---|---|
| `hub/store/migrations/0009_v08.sql` | 新建 | `channels.digest_sec` 列，带取值 CHECK |
| `hub/store/channels.go` | 修改 | `Channel.DigestSec` 及其读写 |
| `hub/store/misc.go` | 修改 | 导出常量 `InstallLocaleKey`（`hub/alert` 与 `hub/notify` 共用） |
| `hub/store/channels_digest_test.go` | 新建 | 迁移升级测试、读写往返、CHECK |
| `hub/alert/locale.go` | 修改 | `installLocaleKey` 改为引用 `store.InstallLocaleKey` |
| `hub/notify/notify.go` | 修改 | 事件 `EventDigest`、`Message.Lang` |
| `hub/notify/digest.go` | 新建 | 取值表与校验、待发摘要结构、摘要与限流合并消息的文字（纯函数） |
| `hub/notify/format.go`、`hub/notify/vendor.go` | 修改 | `digest` 的主题标签（`[DIGEST]` / `[摘要]`） |
| `hub/notify/digest_text_test.go` | 新建 | 纯函数测试、主题标签、`app` 推送 |
| `hub/notify/worker.go` | 整体改写（基于 `a8d83c0` 版本） | 折叠、摘要计时、限流内发送/等待、停机前发出、限流合并消息列标题 |
| `hub/notify/dispatcher.go` | 修改 | job 带 `digest_sec`、`SetPublicURL`、时区、服务端语言、`Shutdown` |
| `hub/notify/digest_test.go` | 新建 | worker 行为测试（注入时钟） |
| `hub/notify/shutdown_test.go` | 新建 | `Shutdown` 测试 |
| `hub/cmd/ovp-hub/serve.go` | 修改 | `SetPublicURL`；退出时 `Shutdown` 代替 `Close` |
| `hub/alert/routes_channels.go` | 修改 | 渠道接口读写 `digest_sec`、校验、审计 |
| `hub/alert/routes_channels_digest_test.go` | 新建 | 接口契约、取值校验、保留旧值、角色 |
| `proto/openapi.yaml` | 修改 | `Channel`、`ChannelInput` 加 `digest_sec` |
| `web/src/api/schema.d.ts`、`mobile/src/api/schema.d.ts` | 重新生成 | TS 客户端 |
| `mobile/src/push/payload.ts`、`mobile/src/push/__tests__/payload.test.ts` | 修改 | 推送数据识别 `digest` 事件 |
| `hub/alert/digest_e2e_test.go` | 新建 | 验收 5：引擎 + 真实 dispatcher 的端到端测试 |
| `web/src/models/channels.ts`、`channels.test.ts` | 修改 | `DIGEST_PERIODS`、`digestLabelKey` |
| `web/src/components/settings/ChannelDialog.vue`、`ChannelDialog.test.ts` | 修改 | 「合并通知」下拉框 |
| `web/src/i18n/en.json`、`zh-CN.json`、`ja.json`（`zh-TW.json` 生成）、`dynamic-keys.test.ts` | 修改 | 文案与运行时键 |
| `site/guide/alerts.md`、`site/zh/guide/alerts.md` | 修改 | 合并通知说明、Webhook 事件、发送机制、语言（`site/zh-TW/` 由脚本生成且不入库；日语站点没有这一页） |
| `site/scripts/check-docs.mjs` | 修改 | 文档必须提到的 `digest` 相关代码片段 |
| `docs/superpowers/specs/2026-12-17-phase-6-alerting-polish-spec.md` | 修改 | 附录 A 记录本计划的实施决定 |

---

### Task 0: 复核前提

本文按 `a8d83c0`（第 6 期规格提交）时的代码写成。本任务不写代码，只确认实际代码仍与本文一致。**任何一项不一致：停下，先对照差异修订本文对应任务，再继续。** 把每项结果记进实施报告。

**Files:** 无（只读）

**Interfaces:**
- Consumes: 当前仓库。
- Produces: 一份核对记录；后续任务直接使用下面确认过的名字。

- [ ] **Step 1: 确认要整体改写或精确替换的文件自 `a8d83c0` 起没有变化**

```bash
cd "$(git rev-parse --show-toplevel)"
git log --oneline a8d83c0..HEAD -- hub/notify hub/store/channels.go hub/store/misc.go hub/alert/routes_channels.go hub/alert/locale.go hub/cmd/ovp-hub/serve.go proto/openapi.yaml web/src/components/settings/ChannelDialog.vue web/src/models/channels.ts mobile/src/push/payload.ts site/guide/alerts.md site/zh/guide/alerts.md
```

Expected: 没有输出。若有输出（例如计划 1 碰过其中某个文件）：逐个 `git diff a8d83c0 -- <file>` 看改动，Task 3 对 `hub/notify/worker.go` 是整体改写，其余文件都是精确替换；把对方的改动并进本文给出的代码再继续。

- [ ] **Step 2: 确认固定签名与内部结构**

逐条运行，期望每条恰好一处匹配：

```bash
cd "$(git rev-parse --show-toplevel)"
grep -n 'func NewDispatcher(st \*store.Store, box \*secret.Box, clk clock.Clock) \*Dispatcher' hub/notify/dispatcher.go
grep -n 'func (d \*Dispatcher) Send(channelIDs \[\]int64, msg Message)' hub/notify/dispatcher.go
grep -n 'func (d \*Dispatcher) Close()' hub/notify/dispatcher.go
grep -n 'func (d \*Dispatcher) sendOnce(ctx context.Context, channelID int64, msg Message, allowDisabled bool) error' hub/notify/dispatcher.go
grep -n 'func (d \*Dispatcher) finish(del \*delivery, channelID int64, err error)' hub/notify/dispatcher.go
grep -n 'w = &worker{d: d, id: channelID, queue: make(chan job, queueSize)}' hub/notify/dispatcher.go
grep -n 'afterSuppress func()' hub/notify/dispatcher.go
grep -n 'func (w \*worker) suppress(j job, now time.Time)' hub/notify/worker.go
grep -n 'func (w \*worker) hold(j job, now time.Time)' hub/notify/worker.go
grep -n 'Title: fmt.Sprintf("%d more alerts", n)' hub/notify/worker.go
grep -n 'func buildPush(t store.PushTarget, msg Message, hub string) relayMessage' hub/notify/app.go
grep -n 'func vendorTitle(msg Message) string' hub/notify/vendor.go
grep -n 'func (m Message) Subject() string' hub/notify/format.go
grep -n 'type signalClock struct' hub/notify/dispatcher_test.go
grep -n 'func newDispEnv(t \*testing.T) \*dispEnv' hub/notify/dispatcher_test.go
grep -n 'func (e \*dispEnv) addChannel(name string, enabled bool, minSeverity string) int64' hub/notify/dispatcher_test.go
grep -n 'func (e \*dispEnv) closeWithin()' hub/notify/dispatcher_test.go
grep -n 'func recv\[T any\](t \*testing.T, ch <-chan T) T' hub/notify/testutil_test.go
grep -n 'const channelCols = `id,name,type,config_enc,enabled,min_severity,created_at`' hub/store/channels.go
grep -n 'func (s \*Store) GetSetting(ctx context.Context, key string) (string, bool, error)' hub/store/misc.go
grep -n 'func (s \*Store) SetSetting(ctx context.Context, key, value string) error' hub/store/misc.go
grep -n 'const installLocaleKey = "install.locale"' hub/alert/locale.go
grep -n 'func (e \*Engine) buildChannel(in \*channelInput, old \*store.Channel, admin bool) (store.Channel, error)' hub/alert/routes_channels.go
grep -n 'func badRequest(format string, args ...any) error' hub/alert/*.go
grep -n 'func newEngEnv(t \*testing.T) \*engEnv' hub/alert/testutil_test.go
grep -n 'func newAPIEnv(t \*testing.T) \*apiEnv' hub/alert/apitest_test.go
grep -n 'func (e \*apiEnv) lastAuditDetail(action string) map\[string\]any' hub/alert/routes_channels_silences_test.go
grep -n 'func newHookServer(t \*testing.T) \*hookServer' hub/alert/routes_channels_silences_test.go
grep -n 'func (r \*Response) ErrorCode() string' hub/hubtest/hubtest.go
grep -n 'func (f \*Fake) BlockUntil(n int)' internal/clock/fake.go
grep -n 'disp := notify.NewDispatcher(a.st, a.box, a.clk)' hub/cmd/ovp-hub/serve.go
grep -n 'defer disp.Close()' hub/cmd/ovp-hub/serve.go
grep -n 'const shutdownGrace = 5 \* time.Second' hub/cmd/ovp-hub/serve.go
grep -n "const EVENTS: readonly string\[\] = \['fired', 'resolved', 'repeat', 'escalated', 'test', 'security', 'ongoing'\];" mobile/src/push/payload.ts
```

再确认四条行为（读代码）：

1. `hub/notify/dispatcher.go` 的 `finish` 在 `del == nil` 时只记日志、不写审计；也就是说现有的限流合并消息失败**不写**审计（这与规格 3.2 的「与现有的限流摘要一致」不符，本文的处理见文末「规格澄清」1）。
2. `hub/store/store.go` 的写协程用 `s.clk.NewTicker(flushInterval)`：一个 `clock.Fake` 上打开的 store 恰好登记 1 个等待者（Task 6 的 `BlockUntil(2)` 依赖它）。`hub/alert/engine.go` 的 `NewTicker` 只在 `Run` 里，测试直接调 `evalOnce` 不会登记。
3. `hub/alert/eval.go` 的 `evalOnce` 外层按设备循环（`for i := range devices`），`ListDevices` 按 id 升序（Task 6 依赖「最后建的设备最后求值」）。
4. 手机端不编辑渠道：`grep -rn "api/v1/channels" mobile/src mobile/app --include=*.ts --include=*.tsx | grep -v schema.d.ts` 没有输出。

- [ ] **Step 3: 确认迁移编号**

```bash
ls hub/store/migrations/
```

Expected: 最后一个是 `0008_v07.sql`。本计划新建 `0009_v08.sql`（规格第 7 节）。若已存在 `0009_*`：停下，与协调者确认编号。

- [ ] **Step 4: 确认没有命名冲突**

```bash
grep -rn 'EventDigest\|DigestSec\|digest_sec\|InstallLocaleKey\|func (d \*Dispatcher) Shutdown\|func (d \*Dispatcher) SetPublicURL\|type openDigest\|func buildDigest\|func rateSummary' hub proto web/src mobile/src --include=*.go --include=*.ts --include=*.vue --include=*.yaml
ls hub/notify/digest.go hub/notify/digest_test.go hub/notify/shutdown_test.go hub/alert/digest_e2e_test.go 2>/dev/null
grep -rn '"capture"' hub/alert/*_test.go
```

Expected: 三条命令都没有输出。

- [ ] **Step 5: 确认基线是绿的**

```bash
export PATH="/c/Program Files/Go/bin:$HOME/go/bin:$PATH"
go build -tags nowebui ./... && go test -tags nowebui ./hub/notify/ ./hub/alert/ ./hub/store/ ./hub/cmd/... -count=1
pnpm --dir web run test && pnpm --dir web run typecheck
```

Expected: 全部 `ok` / 通过，没有 `FAIL`。

---

### Task 1: 迁移 `0009_v08.sql` 与 `Channel.DigestSec`

**Files:**
- Create: `hub/store/migrations/0009_v08.sql`
- Modify: `hub/store/channels.go`
- Modify: `hub/store/misc.go`
- Modify: `hub/alert/locale.go:13`
- Test: `hub/store/channels_digest_test.go`

**Interfaces:**
- Consumes: `loadMigrations() ([]migration, error)`（字段 `version int, name, sql string`）、`Open`、`p5Store(t)`、`queryInt`（`hub/store` 测试辅助）。
- Produces:
  - 列 `channels.digest_sec INTEGER NOT NULL DEFAULT 0 CHECK (digest_sec IN (0, 60, 300, 900, 1800))`。
  - `store.Channel` 新字段 `DigestSec int`；`CreateChannel`、`UpdateChannel` 写入它，`GetChannel`、`ListChannels`（以及经 `channelCols`/`scanChannel` 的其他读取）读出它。签名不变。
  - `const store.InstallLocaleKey = "install.locale"`。

- [ ] **Step 1: 写失败的测试**

写入 `hub/store/channels_digest_test.go`：

```go
package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// TestMigration9AddsChannelDigest upgrades a schema-version-8 database that
// holds one channel and checks that migration 9 adds channels.digest_sec,
// 0 for the existing row, and that the column takes only the allowed periods.
func TestMigration9AddsChannelDigest(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ovp.db")
	ms, err := loadMigrations()
	if err != nil {
		t.Fatalf("load migrations: %v", err)
	}
	if len(ms) < 9 || ms[8].version != 9 || ms[8].name != "0009_v08.sql" {
		t.Fatalf("migration 9 is not 0009_v08.sql: %d migrations", len(ms))
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	for _, m := range ms[:8] {
		if _, err := db.ExecContext(ctx, m.sql); err != nil {
			t.Fatalf("apply %s: %v", m.name, err)
		}
	}
	for _, q := range []string{
		`PRAGMA user_version = 8`,
		`INSERT INTO channels(id, name, type, config_enc, enabled, min_severity, created_at) VALUES (4, 'ops', 'webhook', x'01', 1, 'warning', 7)`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("raw close: %v", err)
	}

	st, err := Open(ctx, path, clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatalf("open (upgrade from version 8): %v", err)
	}
	defer st.Close()

	c, err := st.GetChannel(ctx, 4)
	if err != nil {
		t.Fatalf("get channel: %v", err)
	}
	if c.DigestSec != 0 || c.MinSeverity != "warning" || c.CreatedAt != 7 {
		t.Fatalf("old channel after upgrade: %+v", c)
	}
	for _, sec := range []int{60, 300, 900, 1800, 0} {
		mustExec(t, st, `UPDATE channels SET digest_sec = ? WHERE id = 4`, sec)
	}
	err = st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE channels SET digest_sec = 120 WHERE id = 4`)
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "CHECK constraint failed") {
		t.Fatalf("digest_sec = 120: got %v, want a CHECK failure", err)
	}
}

func TestChannelDigestRoundTrip(t *testing.T) {
	st := p5Store(t)
	ctx := context.Background()

	id, err := st.CreateChannel(ctx, &Channel{Name: "ops", Type: "webhook", ConfigEnc: []byte{1}, Enabled: true, MinSeverity: "info", DigestSec: 300, CreatedAt: 1})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := st.GetChannel(ctx, id)
	if err != nil || got.DigestSec != 300 {
		t.Fatalf("get: %+v, %v", got, err)
	}
	got.DigestSec = 1800
	if err := st.UpdateChannel(ctx, got); err != nil {
		t.Fatalf("update: %v", err)
	}
	list, err := st.ListChannels(ctx)
	if err != nil || len(list) != 1 || list[0].DigestSec != 1800 {
		t.Fatalf("list: %+v, %v", list, err)
	}
	if _, err := st.CreateChannel(ctx, &Channel{Name: "bad", Type: "webhook", ConfigEnc: []byte{1}, Enabled: true, MinSeverity: "info", DigestSec: 120, CreatedAt: 1}); err == nil ||
		!strings.Contains(err.Error(), "CHECK constraint failed") {
		t.Fatalf("create with digest_sec 120: got %v, want a CHECK failure", err)
	}
	if InstallLocaleKey != "install.locale" {
		t.Fatalf("InstallLocaleKey = %q", InstallLocaleKey)
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `export PATH="/c/Program Files/Go/bin:$HOME/go/bin:$PATH"; go test -tags nowebui ./hub/store/ -run 'TestMigration9AddsChannelDigest|TestChannelDigestRoundTrip' -count=1`
Expected: 编译失败，`unknown field DigestSec in struct literal` 与 `undefined: InstallLocaleKey`。

- [ ] **Step 3: 写迁移**

写入 `hub/store/migrations/0009_v08.sql`：

```sql
-- Migration 9 (v0.8, phase 6 plan 2): the per-channel alert digest (phase 6
-- spec, section 3.1). digest_sec is the merge period in seconds; 0 sends
-- every message at once, as before. It is a plain column, not part of the
-- sealed config, because it does not depend on the channel type. Existing
-- channels get 0.
ALTER TABLE channels ADD COLUMN digest_sec INTEGER NOT NULL DEFAULT 0
  CHECK (digest_sec IN (0, 60, 300, 900, 1800));
```

- [ ] **Step 4: 改 `hub/store/channels.go`**

把结构体

```go
type Channel struct {
	ID          int64
	Name        string
	Type        string
	ConfigEnc   []byte
	Enabled     bool
	MinSeverity string
	CreatedAt   int64
}
```

替换为

```go
type Channel struct {
	ID          int64
	Name        string
	Type        string
	ConfigEnc   []byte
	Enabled     bool
	MinSeverity string
	// DigestSec is the merge period in seconds: 0 (off), 60, 300, 900 or
	// 1800. A CHECK constraint refuses other values.
	DigestSec int
	CreatedAt int64
}
```

把

```go
			`INSERT INTO channels(name,type,config_enc,enabled,min_severity,created_at) VALUES(?,?,?,?,?,?)`,
			c.Name, c.Type, c.ConfigEnc, c.Enabled, c.MinSeverity, c.CreatedAt)
```

替换为

```go
			`INSERT INTO channels(name,type,config_enc,enabled,min_severity,digest_sec,created_at) VALUES(?,?,?,?,?,?,?)`,
			c.Name, c.Type, c.ConfigEnc, c.Enabled, c.MinSeverity, c.DigestSec, c.CreatedAt)
```

把

```go
// UpdateChannel updates name, config, enabled and min_severity. The type is immutable.
```

替换为

```go
// UpdateChannel updates name, config, enabled, min_severity and digest_sec.
// The type is immutable.
```

把

```go
			`UPDATE channels SET name=?, config_enc=?, enabled=?, min_severity=? WHERE id=?`,
			c.Name, c.ConfigEnc, c.Enabled, c.MinSeverity, c.ID)
```

替换为

```go
			`UPDATE channels SET name=?, config_enc=?, enabled=?, min_severity=?, digest_sec=? WHERE id=?`,
			c.Name, c.ConfigEnc, c.Enabled, c.MinSeverity, c.DigestSec, c.ID)
```

把

```go
const channelCols = `id,name,type,config_enc,enabled,min_severity,created_at`

func scanChannel(sc interface{ Scan(dest ...any) error }) (Channel, error) {
	var c Channel
	err := sc.Scan(&c.ID, &c.Name, &c.Type, &c.ConfigEnc, &c.Enabled, &c.MinSeverity, &c.CreatedAt)
	return c, err
}
```

替换为

```go
const channelCols = `id,name,type,config_enc,enabled,min_severity,digest_sec,created_at`

func scanChannel(sc interface{ Scan(dest ...any) error }) (Channel, error) {
	var c Channel
	err := sc.Scan(&c.ID, &c.Name, &c.Type, &c.ConfigEnc, &c.Enabled, &c.MinSeverity, &c.DigestSec, &c.CreatedAt)
	return c, err
}
```

（`hub/store/users.go` 里 `SELECT `+channelCols+` ... scanChannel` 的用法随之读到新列，无需改动。）

- [ ] **Step 5: 导出 `InstallLocaleKey`**

在 `hub/store/misc.go` 的 `import (...)` 块之后、`// SaveInventory stores ...` 注释之前插入：

```go
// InstallLocaleKey is the settings key of the language chosen at setup
// ("en" or "zh-CN"; hub/alert writes it once, D39). Hub-written text that
// follows the install language reads it: default rule names (hub/alert) and
// alert digests and rate-limit summaries (hub/notify).
const InstallLocaleKey = "install.locale"
```

在 `hub/alert/locale.go` 把

```go
const installLocaleKey = "install.locale" // "en" | "zh-CN", written once
```

替换为

```go
const installLocaleKey = store.InstallLocaleKey // "en" | "zh-CN", written once
```

（`locale.go` 已经导入 `hub/store`。）

- [ ] **Step 6: 运行，确认通过**

Run: `go test -tags nowebui ./hub/store/ ./hub/alert/ -count=1`
Expected: `ok` ×2。

- [ ] **Step 7: 提交**

```bash
git add hub/store/migrations/0009_v08.sql hub/store/channels_digest_test.go
git commit -m "feat(store): add channels.digest_sec (migration 9)" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>" \
  --only -- hub/store/migrations/0009_v08.sql hub/store/channels_digest_test.go hub/store/channels.go hub/store/misc.go hub/alert/locale.go
```

---

### Task 2: 摘要文字、事件 `digest` 与主题标签（纯函数）

**Files:**
- Create: `hub/notify/digest.go`
- Modify: `hub/notify/notify.go`
- Modify: `hub/notify/format.go`
- Modify: `hub/notify/vendor.go`
- Test: `hub/notify/digest_text_test.go`

**Interfaces:**
- Consumes: `severityRank`、`ValidSeverity`、`truncateBytes`（`format.go`）；`ratePerMinute`、`maxDigestTitleBytes`（`worker.go`，值 20 与 200）；`buildPush`（`app.go`）；`store.PushTarget`。
- Produces（Task 3、4、5、6 使用）：
  - `const EventDigest = "digest"`；`Message` 新字段 `Lang string`（摘要的语言，`"zh-CN"` 或 `"en"`，空即英文；只有摘要设置它）。
  - `var DigestPeriods = []int{0, 60, 300, 900, 1800}`；`func ValidDigestSec(sec int) bool`。
  - 常量 `digestLines = 20`、`maxDigestItems = 1000`、`langZH = "zh-CN"`。
  - `func langOf(installLocale string) string`：`"zh-CN"` → `"zh-CN"`，其余 → `"en"`。
  - `type openDigest struct { period time.Duration; items []digestItem; total int; maxSev string }`，方法 `func (p *openDigest) add(msg Message)`。
  - `func buildDigest(p *openDigest, lang string, loc *time.Location, publicURL string) Message`（不设置 `At`）。
  - `func rateSummary(n int, titles []string, lang string) (title, body string)`。
  - `func digestTag(lang string) string`；`Message.Subject()` 与 `vendorTitle` 对 `digest` 用它。

- [ ] **Step 1: 写失败的测试**

写入 `hub/notify/digest_text_test.go`：

```go
package notify

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

var digestT0 = time.Date(2027, 1, 15, 8, 0, 0, 0, time.UTC)

func TestValidDigestSec(t *testing.T) {
	for _, s := range []int{0, 60, 300, 900, 1800} {
		if !ValidDigestSec(s) {
			t.Errorf("ValidDigestSec(%d) = false", s)
		}
	}
	for _, s := range []int{-60, 1, 30, 59, 120, 600, 3600} {
		if ValidDigestSec(s) {
			t.Errorf("ValidDigestSec(%d) = true", s)
		}
	}
}

func TestLangOf(t *testing.T) {
	for in, want := range map[string]string{"": "en", "en": "en", "zh-TW": "en", "ja": "en", "zh-CN": "zh-CN"} {
		if got := langOf(in); got != want {
			t.Errorf("langOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDigestTitle(t *testing.T) {
	for _, c := range []struct {
		n, minutes int
		lang, want string
	}{
		{10, 5, "en", "10 alerts in the last 5 minutes"},
		{1, 5, "en", "1 alert in the last 5 minutes"},
		{3, 1, "en", "3 alerts in the last minute"},
		{1, 1, "en", "1 alert in the last minute"},
		{10, 5, "zh-CN", "最近 5 分钟内 10 条告警"},
		{1, 1, "zh-CN", "最近 1 分钟内 1 条告警"},
	} {
		if got := digestTitle(c.n, c.minutes, c.lang); got != c.want {
			t.Errorf("digestTitle(%d, %d, %s) = %q, want %q", c.n, c.minutes, c.lang, got, c.want)
		}
	}
}

func TestDigestSubjectTag(t *testing.T) {
	en := Message{Event: EventDigest, Severity: "warning", Title: "2 alerts in the last 5 minutes", Lang: "en"}
	zh := Message{Event: EventDigest, Severity: "warning", Title: "最近 5 分钟内 2 条告警", Lang: "zh-CN"}
	if got := en.Subject(); got != "[DIGEST] 2 alerts in the last 5 minutes" {
		t.Errorf("en Subject = %q", got)
	}
	if got := zh.Subject(); got != "[摘要] 最近 5 分钟内 2 条告警" {
		t.Errorf("zh Subject = %q", got)
	}
	if got := vendorTitle(en); got != "[DIGEST] 2 alerts in the last 5 minutes" {
		t.Errorf("en vendorTitle = %q", got)
	}
	if got := vendorTitle(zh); got != "[摘要] 最近 5 分钟内 2 条告警" {
		t.Errorf("zh vendorTitle = %q", got)
	}
	// Without Lang a digest is English.
	if got := (Message{Event: EventDigest, Title: "x"}).Subject(); got != "[DIGEST] x" {
		t.Errorf("Subject without Lang = %q", got)
	}
}

func TestBuildDigest(t *testing.T) {
	p := &openDigest{period: 15 * time.Minute}
	p.add(Message{Event: EventResolved, Severity: "warning", Title: "Disk almost full: nas (/data)", Device: "nas", At: digestT0.Add(7 * time.Minute)})
	p.add(Message{Event: EventRepeat, Severity: "info", Title: "Probe failed:\n api", At: digestT0.Add(2 * time.Minute)})
	p.add(Message{Event: EventEscalated, Severity: "warning", Title: "WAN down: gw", Device: "gw", At: digestT0.Add(2 * time.Minute)})
	p.add(Message{Event: EventFired, Severity: "", Title: "Odd", Device: "x", At: digestT0})

	m := buildDigest(p, "en", time.UTC, "https://mon.example.com/")
	want := strings.Join([]string{
		"INFO · Odd · x · firing · 08:00",
		"INFO · Probe failed: api · firing · 08:02",
		"WARNING · WAN down: gw · gw · firing · 08:02",
		"WARNING · Disk almost full: nas (/data) · nas · resolved · 08:07",
	}, "\n")
	if m.Body != want {
		t.Fatalf("body:\n%s\nwant:\n%s", m.Body, want)
	}
	if m.Event != EventDigest || m.Severity != "warning" || m.Title != "4 alerts in the last 15 minutes" ||
		m.URL != "https://mon.example.com/alerts" || m.Lang != "en" || m.AlertID != 0 || m.Device != "" || !m.At.IsZero() {
		t.Fatalf("unexpected digest: %+v", m)
	}

	zh := buildDigest(p, "zh-CN", time.FixedZone("CST", 8*3600), "")
	lines := strings.Split(zh.Body, "\n")
	if zh.Title != "最近 15 分钟内 4 条告警" || zh.URL != "" || zh.Lang != "zh-CN" || len(lines) != 4 ||
		lines[0] != "提示 · Odd · x · 触发 · 16:00" || lines[3] != "警告 · Disk almost full: nas (/data) · nas · 恢复 · 16:07" {
		t.Fatalf("unexpected zh digest: %+v", zh)
	}
}

func TestBuildDigestListsTwenty(t *testing.T) {
	p := &openDigest{period: 5 * time.Minute}
	for i := 25; i >= 1; i-- {
		p.add(Message{Event: EventFired, Severity: "warning", Title: fmt.Sprintf("a%02d", i), At: digestT0.Add(time.Duration(i) * time.Second)})
	}
	lines := strings.Split(buildDigest(p, "en", time.UTC, "").Body, "\n")
	if len(lines) != 21 || lines[0] != "WARNING · a01 · firing · 08:00" || lines[19] != "WARNING · a20 · firing · 08:00" || lines[20] != "and 5 more" {
		t.Fatalf("lines: %q", lines)
	}

	// Past maxDigestItems only the count grows.
	big := &openDigest{period: time.Minute}
	for i := 0; i < maxDigestItems+5; i++ {
		big.add(Message{Event: EventFired, Severity: "info", Title: "x", At: digestT0})
	}
	if len(big.items) != maxDigestItems || big.total != maxDigestItems+5 {
		t.Fatalf("items %d, total %d", len(big.items), big.total)
	}
	m := buildDigest(big, "zh-CN", time.UTC, "")
	if m.Title != "最近 1 分钟内 1005 条告警" || !strings.HasSuffix(m.Body, "\n另有 985 条") || m.Severity != "info" {
		t.Fatalf("big digest: title %q, severity %q, body ends %q", m.Title, m.Severity, m.Body[len(m.Body)-20:])
	}
}

func TestRateSummary(t *testing.T) {
	title, body := rateSummary(3, []string{"a", "b\nc", "d"}, "en")
	if title != "3 more alerts" || body != "This channel is limited to 20 notifications per minute. 3 notifications were merged into this summary:\n- a\n- b c\n- d\nOpen the panel for details." {
		t.Fatalf("en: %q / %q", title, body)
	}
	var titles []string
	for i := 1; i <= 20; i++ {
		titles = append(titles, fmt.Sprintf("t%02d", i))
	}
	title, body = rateSummary(25, titles, "zh-CN")
	lines := strings.Split(body, "\n")
	if title != "另有 25 条告警" || len(lines) != 23 || lines[0] != "该渠道每分钟最多发送 20 条通知，以下 25 条通知已合并到这条摘要：" ||
		lines[1] != "- t01" || lines[20] != "- t20" || lines[21] != "另有 5 条" || lines[22] != "详情请打开面板。" {
		t.Fatalf("zh: %q / %q", title, lines)
	}
}

// A digest is one push: generic text in each user's language, or the full
// subject and body for phones that asked for it.
func TestAppPushOfDigest(t *testing.T) {
	msg := Message{Event: EventDigest, Severity: "warning", Title: "2 alerts in the last 5 minutes", Lang: "en",
		Body: "WARNING · a · nas · firing · 08:00\nWARNING · b · nas · firing · 08:01"}
	g := buildPush(store.PushTarget{Provider: "fcm", Token: "t", UserLocale: "zh-CN", MinSeverity: "info", Privacy: "generic"}, msg, "hub1")
	if _, ok := g.Data["alert_id"]; ok || g.Title != "OmniViewPlus" || g.Body != "有新的告警" || g.Data["event"] != "digest" || g.CollapseKey != "" {
		t.Fatalf("generic push: %+v", g)
	}
	f := buildPush(store.PushTarget{Provider: "fcm", Token: "t", MinSeverity: "info", Privacy: "full"}, msg, "hub1")
	if f.Title != "[DIGEST] 2 alerts in the last 5 minutes" || f.Body != "WARNING · a · nas · firing · 08:00 WARNING · b · nas · firing · 08:01" || f.Severity != "warning" {
		t.Fatalf("full push: %+v", f)
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/notify/ -run 'TestValidDigestSec|TestLangOf|TestDigestTitle|TestDigestSubjectTag|TestBuildDigest|TestRateSummary|TestAppPushOfDigest' -count=1`
Expected: 编译失败，`undefined: ValidDigestSec`、`undefined: EventDigest` 等。

- [ ] **Step 3: 加事件与 `Message.Lang`**

在 `hub/notify/notify.go` 把

```go
	// EventReport is a scheduled report (weekly or monthly summary).
	EventReport = "report"
)
```

替换为

```go
	// EventReport is a scheduled report (weekly or monthly summary).
	EventReport = "report"
	// EventDigest merges the non-critical alert notifications of one channel
	// over its digest_sec into one message (phase 6). Channels render it
	// like a fired alert.
	EventDigest = "digest"
)
```

把

```go
	Event    string // fired | resolved | repeat | escalated | test | security | report
```

替换为

```go
	Event    string // fired | resolved | repeat | escalated | test | security | report | digest
```

把

```go
	HTML     string // optional HTML body; only the email channel uses it (reports)
```

替换为

```go
	HTML     string // optional HTML body; only the email channel uses it (reports)
	Lang     string // language of a digest: "zh-CN" or "en"; empty means English. Only digests set it.
```

- [ ] **Step 4: 写 `hub/notify/digest.go`**

```go
package notify

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// DigestPeriods are the merge periods a channel may use, in seconds; 0
// sends every message at once (phase 6 spec, section 3.1). The web form
// offers the same list.
var DigestPeriods = []int{0, 60, 300, 900, 1800}

// ValidDigestSec reports whether sec is one of DigestPeriods.
func ValidDigestSec(sec int) bool { return slices.Contains(DigestPeriods, sec) }

const (
	// digestLines bounds the alerts listed in a digest or a rate-limit summary.
	digestLines = 20
	// maxDigestItems bounds the alerts one open digest keeps in memory;
	// past it only the count grows.
	maxDigestItems = 1000
	// langZH is the install.locale of a Chinese hub. Every other value
	// means English (user decision 5).
	langZH = "zh-CN"
)

// langOf maps install.locale to the language of hub-written summaries.
func langOf(installLocale string) string {
	if installLocale == langZH {
		return langZH
	}
	return "en"
}

// digestItem is one alert notification waiting in a channel's digest.
type digestItem struct {
	at                             time.Time
	event, severity, title, device string
}

// openDigest is a channel's digest from its first alert until it is sent.
type openDigest struct {
	period time.Duration // the channel's digest_sec when the digest opened
	items  []digestItem  // at most maxDigestItems
	total  int           // every alert merged, listed or not
	maxSev string        // highest severity among them
}

// add merges one alert notification into the digest.
func (p *openDigest) add(msg Message) {
	p.total++
	if len(p.items) < maxDigestItems {
		p.items = append(p.items, digestItem{at: msg.At, event: msg.Event, severity: msg.Severity, title: msg.Title, device: msg.Device})
	}
	if severityRank(msg.Severity) > severityRank(p.maxSev) {
		p.maxSev = msg.Severity
	}
}

// buildDigest renders a digest in lang: one line per alert, oldest first, at
// most digestLines of them, the times in loc. With a public URL it links to
// the panel's alert list. The caller sets At.
func buildDigest(p *openDigest, lang string, loc *time.Location, publicURL string) Message {
	items := slices.Clone(p.items)
	slices.SortStableFunc(items, func(a, b digestItem) int { return a.at.Compare(b.at) })
	shown := min(len(items), digestLines)
	lines := make([]string, 0, shown+1)
	for _, it := range items[:shown] {
		lines = append(lines, digestLine(it, lang, loc))
	}
	if more := p.total - shown; more > 0 {
		lines = append(lines, moreText(more, lang))
	}
	sev := p.maxSev
	if !ValidSeverity(sev) {
		sev = "info"
	}
	m := Message{
		Event: EventDigest, Severity: sev, Lang: lang,
		Title: digestTitle(p.total, int(p.period/time.Minute), lang),
		Body:  strings.Join(lines, "\n"),
	}
	if publicURL != "" {
		m.URL = strings.TrimRight(publicURL, "/") + "/alerts"
	}
	return m
}

// digestTitle is "N alerts in the last M minutes" or its Chinese form.
func digestTitle(n, minutes int, lang string) string {
	if lang == langZH {
		return fmt.Sprintf("最近 %d 分钟内 %d 条告警", minutes, n)
	}
	noun := "alerts"
	if n == 1 {
		noun = "alert"
	}
	if minutes == 1 {
		return fmt.Sprintf("%d %s in the last minute", n, noun)
	}
	return fmt.Sprintf("%d %s in the last %d minutes", n, noun, minutes)
}

// digestTag is the subject tag of a digest.
func digestTag(lang string) string {
	if lang == langZH {
		return "摘要"
	}
	return "DIGEST"
}

// digestLine is "SEVERITY · title · device · firing|resolved · HH:MM"; the
// device is left out when the alert has none.
func digestLine(it digestItem, lang string, loc *time.Location) string {
	parts := []string{severityWord(it.severity, lang), oneLine(truncateBytes(it.title, maxDigestTitleBytes))}
	if it.device != "" {
		parts = append(parts, oneLine(it.device))
	}
	state := "firing"
	if lang == langZH {
		state = "触发"
	}
	if it.event == EventResolved {
		state = "resolved"
		if lang == langZH {
			state = "恢复"
		}
	}
	parts = append(parts, state, it.at.In(loc).Format("15:04"))
	return strings.Join(parts, " · ")
}

// moreText counts the alerts a digest or summary does not list.
func moreText(n int, lang string) string {
	if lang == langZH {
		return fmt.Sprintf("另有 %d 条", n)
	}
	return fmt.Sprintf("and %d more", n)
}

// severityWord names a severity; an unknown one counts as info.
func severityWord(sev, lang string) string {
	if !ValidSeverity(sev) {
		sev = "info"
	}
	if lang == langZH {
		return map[string]string{"info": "提示", "warning": "警告", "critical": "严重"}[sev]
	}
	return strings.ToUpper(sev)
}

// oneLine collapses all whitespace, line breaks included, to single spaces.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// rateSummary is the title and body of the message that replaces the alerts
// a channel could not send within its per-minute budget. titles are the
// first ones folded (at most digestLines); n counts all of them.
func rateSummary(n int, titles []string, lang string) (title, body string) {
	lines := make([]string, 0, len(titles)+3)
	if lang == langZH {
		title = fmt.Sprintf("另有 %d 条告警", n)
		lines = append(lines, fmt.Sprintf("该渠道每分钟最多发送 %d 条通知，以下 %d 条通知已合并到这条摘要：", ratePerMinute, n))
	} else {
		title = fmt.Sprintf("%d more alerts", n)
		lines = append(lines, fmt.Sprintf("This channel is limited to %d notifications per minute. %d notifications were merged into this summary:", ratePerMinute, n))
	}
	for _, t := range titles {
		lines = append(lines, "- "+oneLine(t))
	}
	if more := n - len(titles); more > 0 {
		lines = append(lines, moreText(more, lang))
	}
	if lang == langZH {
		lines = append(lines, "详情请打开面板。")
	} else {
		lines = append(lines, "Open the panel for details.")
	}
	return title, strings.Join(lines, "\n")
}
```

- [ ] **Step 5: 主题标签**

在 `hub/notify/format.go` 的 `Subject` 里把

```go
	case EventSecurity:
		tag = "SECURITY"
	default:
```

替换为

```go
	case EventSecurity:
		tag = "SECURITY"
	case EventDigest:
		tag = digestTag(m.Lang)
	default:
```

在 `hub/notify/vendor.go` 的 `vendorTitle` 里把

```go
	tag := vendorEventTag(msg.Event)
	if tag == "" {
```

替换为

```go
	tag := vendorEventTag(msg.Event)
	if msg.Event == EventDigest {
		tag = digestTag(msg.Lang)
	}
	if tag == "" {
```

（其余渠道对事件的判断——`discord`、`gotify` 的「已恢复」配色、`ntfy` 的标签与优先级、`bark` 的级别——都只特殊处理 `resolved` 等既有事件，`digest` 自然落到「触发」的样式，符合规格「各渠道按 `fired` 的样式渲染」，不需要改。）

- [ ] **Step 6: 运行，确认通过**

Run: `go test -tags nowebui ./hub/notify/ -count=1`
Expected: `ok`（新测试通过，旧测试不受影响）。

- [ ] **Step 7: 提交**

```bash
git add hub/notify/digest.go hub/notify/digest_text_test.go
git commit -m "feat(notify): add the digest event and its text" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>" \
  --only -- hub/notify/digest.go hub/notify/digest_text_test.go hub/notify/notify.go hub/notify/format.go hub/notify/vendor.go
```

---

### Task 3: worker 合并摘要与限流合并消息列标题

**Files:**
- Modify（整体改写）: `hub/notify/worker.go`
- Modify: `hub/notify/dispatcher.go`
- Test: `hub/notify/digest_test.go`

**Interfaces:**
- Consumes: Task 1 的 `store.Channel.DigestSec`、`store.InstallLocaleKey`；Task 2 的 `EventDigest`、`openDigest`、`buildDigest`、`rateSummary`、`langOf`、`digestLines`；现有 `Dispatcher.finish`、`sendOnce`、`afterSuppress`、测试辅助 `newDispEnv`、`signalClock`（每次 `After` 把时长送进 `e.clk.afters`）、`e.fake.calls`、`e.auditCount`、`e.setFail`、`e.closeWithin`、`recv`。
- Produces（Task 4、6 使用）：
  - `job` 新字段 `digest time.Duration`；`worker` 新字段 `flushc chan flushReq`、`digest *openDigest`、`digestDue <-chan time.Time`、`foldedTitles []string`；类型 `flushReq{ctx context.Context; done chan struct{}}`；方法 `(*worker).flush(ctx context.Context)`、`(*worker).takeDigest() job`。
  - `func (d *Dispatcher) SetPublicURL(u string)`；`Dispatcher` 未导出字段 `publicURL string`、`loc *time.Location`；`func (d *Dispatcher) location() *time.Location`、`func (d *Dispatcher) serverLang() string`。
  - 测试辅助（`hub/notify/digest_test.go`）：`newDigestEnv(t) *dispEnv`（摘要用 UTC、公开地址 `https://mon.example.com/`）、`(*dispEnv).addDigestChannel(name string, sec int) int64`、`(*dispEnv).setDigest(id int64, sec int)`、`(*dispEnv).folded() <-chan struct{}`。

行为（规格 3.2，本任务全部实现）：

1. 渠道 `digest_sec > 0` 时，级别不是 critical 的 `fired`、`resolved`、`repeat`、`escalated` 不发送，折进该渠道的待发摘要；第一条进入时以当时的 `digest_sec` 开始计时，期满发出一条摘要并清空。
2. 折叠在限流检查之前，不占发送额度；折叠的消息视为已投递，不触发备用渠道。
3. critical（含其恢复与升级）、`security`、`report`、`test` 不折叠，行为不变。
4. 摘要发出时占一个额度；窗口满时像报告一样等到下一个窗口（`hold`）。
5. 摘要沿用重试；全部失败写 `notify.failed` 审计，`fallback_channels` 为空，不转发。
6. 修改或关闭 `digest_sec` 后，已在等待的摘要按原计时、原时间段发出；新的值只影响之后的消息（开着的摘要仍接收设置改动后进来的可合并消息）。
7. 限流合并消息列出最多 20 个被合并的告警标题，按服务端语言生成。

- [ ] **Step 1: 写失败的测试**

写入 `hub/notify/digest_test.go`：

```go
package notify

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// newDigestEnv is a dispatcher test env whose digests list times in UTC and
// link to a public URL.
func newDigestEnv(t *testing.T) *dispEnv {
	t.Helper()
	e := newDispEnv(t)
	e.d.loc = time.UTC
	e.d.SetPublicURL("https://mon.example.com/")
	return e
}

// addDigestChannel adds an enabled "fake" channel with the given digest_sec.
func (e *dispEnv) addDigestChannel(name string, sec int) int64 {
	e.t.Helper()
	id := e.addChannel(name, true, "info")
	e.setDigest(id, sec)
	return id
}

// setDigest changes a channel's digest_sec, as an edit in the panel would.
func (e *dispEnv) setDigest(id int64, sec int) {
	e.t.Helper()
	c, err := e.st.GetChannel(context.Background(), id)
	if err != nil {
		e.t.Fatalf("get channel: %v", err)
	}
	c.DigestSec = sec
	if err := e.st.UpdateChannel(context.Background(), c); err != nil {
		e.t.Fatalf("update channel: %v", err)
	}
}

// folded receives a value each time a worker folds a message into a digest
// or a rate-limit summary, or holds one for the next window. Call it before
// the first Send.
func (e *dispEnv) folded() <-chan struct{} {
	ch := make(chan struct{}, 1000)
	e.d.afterSuppress = func() { ch <- struct{}{} }
	return ch
}

func TestDigestMergesNonCriticalAlerts(t *testing.T) {
	e := newDigestEnv(t)
	folded := e.folded()
	a := e.addDigestChannel("a", 300)
	t0 := e.clk.Now()
	at := func(min int) time.Time { return t0.Add(time.Duration(min) * time.Minute) }

	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "Disk almost full: nas (/data)", Device: "nas", At: at(3), AlertID: 1})
	e.d.Send([]int64{a}, Message{Event: EventResolved, Severity: "warning", Title: "High CPU usage: web-1", Device: "web-1", At: at(1), AlertID: 2})
	e.d.Send([]int64{a}, Message{Event: EventRepeat, Severity: "info", Title: "Probe failed: api", Device: "hub", At: at(2), AlertID: 3})
	e.d.Send([]int64{a}, Message{Event: EventEscalated, Severity: "warning", Title: "WAN down: gw", Device: "gw", At: at(4), AlertID: 4})
	for i := 0; i < 4; i++ {
		recv(t, folded)
	}
	if d := recv(t, e.clk.afters); d != 5*time.Minute {
		t.Fatalf("digest timer = %v, want 5m", d)
	}

	// Critical alerts with their recovery and escalation, security events
	// and reports go out at once, on their own.
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "critical", Title: "Device offline: db", AlertID: 5})
	e.d.Send([]int64{a}, Message{Event: EventResolved, Severity: "critical", Title: "Device offline: db", AlertID: 5})
	e.d.Send([]int64{a}, Message{Event: EventEscalated, Severity: "critical", Title: "Device offline: db", AlertID: 5})
	e.d.Security("Login locked", "x")
	e.d.Send([]int64{a}, Message{Event: EventReport, Severity: "info", Title: "Weekly report"})
	for _, want := range []string{EventFired, EventResolved, EventEscalated, EventSecurity, EventReport} {
		if c := recv(t, e.fake.calls); c.Msg.Event != want || c.Msg.Event == EventDigest {
			t.Fatalf("immediate send = %+v, want event %s", c.Msg, want)
		}
	}
	if len(e.fake.calls) != 0 || len(e.clk.afters) != 0 {
		t.Fatalf("a merged alert was sent early: calls=%d afters=%d", len(e.fake.calls), len(e.clk.afters))
	}

	e.clk.Advance(5 * time.Minute)
	m := recv(t, e.fake.calls).Msg
	if m.Event != EventDigest || m.Severity != "warning" || m.Title != "4 alerts in the last 5 minutes" || m.AlertID != 0 ||
		m.URL != "https://mon.example.com/alerts" || !m.At.Equal(e.clk.Now()) {
		t.Fatalf("unexpected digest: %+v", m)
	}
	want := strings.Join([]string{
		"WARNING · High CPU usage: web-1 · web-1 · resolved · 08:01",
		"INFO · Probe failed: api · hub · firing · 08:02",
		"WARNING · Disk almost full: nas (/data) · nas · firing · 08:03",
		"WARNING · WAN down: gw · gw · firing · 08:04",
	}, "\n")
	if m.Body != want {
		t.Fatalf("body:\n%s\nwant:\n%s", m.Body, want)
	}
	if m.Subject() != "[DIGEST] 4 alerts in the last 5 minutes" {
		t.Fatalf("subject = %q", m.Subject())
	}
	if len(e.fake.calls) != 0 || len(e.clk.afters) != 0 {
		t.Fatalf("extra activity: calls=%d afters=%d", len(e.fake.calls), len(e.clk.afters))
	}
	if n := e.auditCount("notify.failed"); n != 0 {
		t.Fatalf("merged alerts were audited as failures (%d rows)", n)
	}
}

// Merged alerts take no slot of the per-minute budget, and the digest
// follows install.locale.
func TestDigestInChineseListsTwenty(t *testing.T) {
	e := newDigestEnv(t)
	e.d.SetPublicURL("")
	if err := e.st.SetSetting(context.Background(), store.InstallLocaleKey, "zh-CN"); err != nil {
		t.Fatal(err)
	}
	folded := e.folded()
	a := e.addDigestChannel("a", 60)
	t0 := e.clk.Now()
	for i := 1; i <= 25; i++ {
		e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: fmt.Sprintf("alert %02d", i), Device: "nas", At: t0.Add(time.Duration(i) * time.Second)})
	}
	for i := 0; i < 25; i++ {
		recv(t, folded)
	}
	if d := recv(t, e.clk.afters); d != time.Minute {
		t.Fatalf("digest timer = %v, want 1m", d)
	}
	e.clk.Advance(time.Minute)
	m := recv(t, e.fake.calls).Msg
	lines := strings.Split(m.Body, "\n")
	if m.Title != "最近 1 分钟内 25 条告警" || m.Subject() != "[摘要] 最近 1 分钟内 25 条告警" || m.URL != "" || len(lines) != 21 {
		t.Fatalf("unexpected digest: %+v", m)
	}
	if lines[0] != "警告 · alert 01 · nas · 触发 · 08:00" || lines[19] != "警告 · alert 20 · nas · 触发 · 08:00" || lines[20] != "另有 5 条" {
		t.Fatalf("lines: %q", lines)
	}
}

func TestDigestKeepsItsTimerWhenTheSettingChanges(t *testing.T) {
	e := newDigestEnv(t)
	folded := e.folded()
	a := e.addDigestChannel("a", 300)
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "one"})
	recv(t, folded)
	if d := recv(t, e.clk.afters); d != 5*time.Minute {
		t.Fatalf("digest timer = %v, want 5m", d)
	}

	e.clk.Advance(time.Minute)
	e.setDigest(a, 1800) // a longer period: the open digest keeps its timer
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "two"})
	recv(t, folded)
	e.setDigest(a, 0) // off: new alerts go out at once; the open digest still waits
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "three"})
	if c := recv(t, e.fake.calls); c.Msg.Title != "three" || c.Msg.Event != EventFired {
		t.Fatalf("unexpected call: %+v", c.Msg)
	}
	if len(e.clk.afters) != 0 {
		t.Fatalf("the setting change started another timer (%d)", len(e.clk.afters))
	}

	e.clk.Advance(4 * time.Minute)
	if m := recv(t, e.fake.calls).Msg; m.Event != EventDigest || m.Title != "2 alerts in the last 5 minutes" {
		t.Fatalf("unexpected digest: %+v", m)
	}
}

// A digest takes one slot; when its window is full it waits for the next.
func TestDigestTakesOneSlotAndWaitsForRoom(t *testing.T) {
	e := newDigestEnv(t)
	folded := e.folded()
	a := e.addDigestChannel("a", 60)
	crit := Message{Event: EventFired, Severity: "critical", Title: "c"}

	e.d.Send([]int64{a}, crit) // opens the window at t0
	recv(t, e.fake.calls)
	e.clk.Advance(10 * time.Second)
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "w"})
	recv(t, folded)
	if d := recv(t, e.clk.afters); d != time.Minute {
		t.Fatalf("digest timer = %v, want 1m", d) // due at t0+70s
	}

	e.clk.Advance(55 * time.Second) // t0+65s: the next message opens a new window
	for i := 0; i < ratePerMinute; i++ {
		e.d.Send([]int64{a}, crit)
	}
	for i := 0; i < ratePerMinute; i++ {
		recv(t, e.fake.calls)
	}

	e.clk.Advance(5 * time.Second) // t0+70s: the digest is due but the window is full
	recv(t, folded)                // held
	if d := recv(t, e.clk.afters); d != 55*time.Second {
		t.Fatalf("hold timer = %v, want 55s", d)
	}
	if len(e.fake.calls) != 0 {
		t.Fatal("the digest was sent over the per-minute budget")
	}

	e.clk.Advance(55 * time.Second)
	if m := recv(t, e.fake.calls).Msg; m.Event != EventDigest || m.Title != "1 alert in the last minute" {
		t.Fatalf("unexpected digest: %+v", m)
	}
}

func TestFailedDigestIsAuditedAndNotSentElsewhere(t *testing.T) {
	e := newDigestEnv(t)
	folded := e.folded()
	a := e.addDigestChannel("a", 60)
	e.addChannel("b", true, "info") // a fallback for ordinary messages
	e.setFail("a", -1)

	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "w"})
	recv(t, folded)
	if d := recv(t, e.clk.afters); d != time.Minute {
		t.Fatalf("digest timer = %v, want 1m", d)
	}
	e.clk.Advance(time.Minute)
	for _, wait := range []time.Duration{2 * time.Second, 8 * time.Second, 30 * time.Second} {
		if c := recv(t, e.fake.calls); c.Name != "a" || c.Msg.Event != EventDigest {
			t.Fatalf("attempt: %+v", c)
		}
		if d := recv(t, e.clk.afters); d != wait {
			t.Fatalf("backoff = %v, want %v", d, wait)
		}
		e.clk.Advance(wait)
	}
	if c := recv(t, e.fake.calls); c.Name != "a" || c.Msg.Event != EventDigest {
		t.Fatalf("last attempt: %+v", c)
	}

	// The worker is sequential: once a later message has gone through a,
	// the digest's outcome has been recorded.
	e.setFail("a", 0)
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "critical", Title: "sync"})
	if c := recv(t, e.fake.calls); c.Name != "a" || c.Msg.Title != "sync" {
		t.Fatalf("unexpected call: %+v", c)
	}
	if n := e.auditCount("notify.failed"); n != 1 {
		t.Fatalf("notify.failed audited %d times, want 1", n)
	}
	var detail string
	if err := e.st.Reader().QueryRow(`SELECT detail FROM audit_log WHERE action = 'notify.failed'`).Scan(&detail); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(detail, `"event":"digest"`) || !strings.Contains(detail, `"fallback_channels":[]`) {
		t.Fatalf("audit detail = %s", detail)
	}
	if len(e.fake.calls) != 0 {
		t.Fatalf("the failed digest was sent elsewhere (%d calls)", len(e.fake.calls))
	}
}

func TestRateLimitSummaryListsTitles(t *testing.T) {
	for _, c := range []struct{ locale, title, more, footer string }{
		{"", "22 more alerts", "and 2 more", "Open the panel for details."},
		{"zh-CN", "另有 22 条告警", "另有 2 条", "详情请打开面板。"},
	} {
		t.Run("locale="+c.locale, func(t *testing.T) {
			e := newDispEnv(t)
			if c.locale != "" {
				if err := e.st.SetSetting(context.Background(), store.InstallLocaleKey, c.locale); err != nil {
					t.Fatal(err)
				}
			}
			folded := e.folded()
			a := e.addChannel("a", true, "info")
			for i := 0; i < ratePerMinute; i++ {
				e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "x"})
			}
			for i := 0; i < ratePerMinute; i++ {
				recv(t, e.fake.calls)
			}
			for i := 1; i <= 22; i++ {
				e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: fmt.Sprintf("over %02d", i)})
			}
			for i := 0; i < 22; i++ {
				recv(t, folded)
			}
			if d := recv(t, e.clk.afters); d != time.Minute {
				t.Fatalf("summary timer = %v, want 1m", d)
			}
			e.clk.Advance(time.Minute)
			m := recv(t, e.fake.calls).Msg
			lines := strings.Split(m.Body, "\n")
			if m.Title != c.title || m.Event != EventFired || len(lines) != 23 ||
				lines[1] != "- over 01" || lines[20] != "- over 20" || lines[21] != c.more || lines[22] != c.footer {
				t.Fatalf("summary: %q / %q", m.Title, lines)
			}
		})
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/notify/ -run 'TestDigest|TestFailedDigest|TestRateLimitSummaryListsTitles' -count=1`
Expected: 编译失败，`e.d.loc undefined`、`e.d.SetPublicURL undefined`。

- [ ] **Step 3: 改写 `hub/notify/worker.go`**

用下面的内容整体替换 `hub/notify/worker.go`（以 `a8d83c0` 的版本为基础：`roll` 的安全摘要、`hold`、`sendDigest`、`deliver` 的逻辑不变；新增折叠、摘要计时、停机前发出，限流合并消息改用 `rateSummary`）：

```go
package notify

import (
	"context"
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
	del   *delivery // nil for fallback and rate-limit summary sends
	retry bool
	// digest is the channel's digest_sec when the message was queued; 0
	// means the channel sends every message at once.
	digest time.Duration
}

// maxDigestTitleBytes bounds each title quoted in a digest or a summary.
const maxDigestTitleBytes = 200

// maxHeldReports bounds the reports and digests one channel holds for a later window.
const maxHeldReports = 50

// flushReq asks a worker to send its open digest at once (Dispatcher.Shutdown).
type flushReq struct {
	ctx  context.Context
	done chan struct{}
}

// worker owns one channel's queue, its rate-limit window and its open digest.
type worker struct {
	d      *Dispatcher
	id     int64
	queue  chan job
	flushc chan flushReq // capacity 1: Shutdown sends at most one request

	windowStart  time.Time
	sent         int              // messages actually sent in the current window, summaries and digests included
	suppressed   int              // alerts folded into the next rate-limit summary
	maxSeverity  string           // highest severity among the folded alerts
	foldedTitles []string         // titles of the first digestLines folded alerts
	secFolded    int              // security events folded into the next security summary
	secLatest    string           // title of the most recent folded security event
	held         []job            // reports and digests over the budget, sent in the next windows
	timer        <-chan time.Time // fires at the end of a window that has folded or held messages

	digest    *openDigest      // alerts waiting for this channel's digest; nil when none is open
	digestDue <-chan time.Time // fires when the open digest is due
}

func (w *worker) run() {
	for {
		select {
		case <-w.d.ctx.Done():
			return
		case req := <-w.flushc:
			if w.d.ctx.Err() == nil {
				w.flush(req.ctx)
			}
			close(req.done)
		case <-w.timer:
			if w.d.ctx.Err() != nil {
				return // select may pick the timer after Close; no summary during shutdown
			}
			w.roll(w.d.clk.Now())
		case <-w.digestDue:
			if w.d.ctx.Err() != nil {
				return // select may pick the timer after Close; the digest is dropped
			}
			now := w.d.clk.Now()
			if !w.openWindow(now) {
				return
			}
			w.send(w.takeDigest(), now)
		case j := <-w.queue:
			if w.d.ctx.Err() != nil {
				return // select may pick a queued job after Close; drop it
			}
			now := w.d.clk.Now()
			if !w.openWindow(now) {
				return // shutdown started while the summaries were sent; drop the job
			}
			if digestible(j) {
				w.fold(j)
				continue
			}
			w.send(j, now)
		}
	}
}

// openWindow rolls the rate-limit window when the current one has expired.
// It reports false when shutdown started while the summaries were sent.
func (w *worker) openWindow(now time.Time) bool {
	if now.Sub(w.windowStart) >= time.Minute {
		w.roll(now)
		return w.d.ctx.Err() == nil
	}
	return true
}

// send delivers j within the rate limit. Over the budget, reports and
// digests wait for the next window and everything else is folded into the
// rate-limit summary.
func (w *worker) send(j job, now time.Time) {
	if w.sent >= ratePerMinute {
		if j.msg.Event == EventReport || j.msg.Event == EventDigest {
			w.hold(j, now)
		} else {
			w.suppress(j, now)
		}
		return
	}
	w.sent++
	w.d.finish(j.del, w.id, w.deliver(j))
}

// digestible reports whether j waits in the channel's digest: an alert
// notification below critical on a channel with digest_sec set. Critical
// alerts, with their recovery and escalation, are sent at once (user
// decision 4); security events, reports and tests are never merged.
func digestible(j job) bool {
	if j.digest <= 0 || j.msg.Severity == "critical" {
		return false
	}
	switch j.msg.Event {
	case EventFired, EventResolved, EventRepeat, EventEscalated:
		return true
	}
	return false
}

// fold adds j to the open digest, opening one and starting its timer when
// there is none. An open digest keeps the period it started with: a changed
// digest_sec applies from the next digest. Like a message folded by the rate
// limit, a merged one counts as delivered and never triggers the fallback.
func (w *worker) fold(j job) {
	if w.digest == nil {
		w.digest = &openDigest{period: j.digest}
		w.digestDue = w.d.clk.After(j.digest)
	}
	w.digest.add(j.msg)
	w.d.finish(j.del, w.id, nil)
	if w.d.afterSuppress != nil {
		w.d.afterSuppress()
	}
}

// takeDigest closes the open digest and returns it as a retryable job. Its
// delivery has no fallback channels: when every attempt fails, the failure
// is written to the audit log and nothing is resent.
func (w *worker) takeDigest() job {
	p := w.digest
	w.digest, w.digestDue = nil, nil
	msg := buildDigest(p, w.d.serverLang(), w.d.location(), w.d.publicURL)
	msg.At = w.d.clk.Now()
	return job{msg: msg, del: &delivery{msg: msg, pending: 1, fallback: []int64{}}, retry: true}
}

// flush sends the open digest now, for a graceful shutdown. Alerts still in
// the queue that belong in it are merged first, and digests the rate limit
// is holding go out too. Each gets one attempt bounded by ctx, whatever the
// rate limit. Other queued messages are dropped, as Close would drop them.
func (w *worker) flush(ctx context.Context) {
	for drained := false; !drained; {
		select {
		case j := <-w.queue:
			if digestible(j) {
				w.fold(j)
			}
		default:
			drained = true
		}
	}
	var jobs []job
	kept := w.held[:0]
	for _, j := range w.held {
		if j.msg.Event == EventDigest {
			jobs = append(jobs, j)
		} else {
			kept = append(kept, j)
		}
	}
	clear(w.held[len(kept):])
	w.held = kept
	if w.digest != nil {
		jobs = append(jobs, w.takeDigest())
	}
	for _, j := range jobs {
		w.d.finish(j.del, w.id, w.d.sendOnce(ctx, w.id, j.msg, false))
	}
}

// roll opens a new window and, if the previous one overflowed, sends the
// summaries first: security events, then alerts. Each summary takes one
// slot. Held reports and digests follow while the new window has room; the
// rest wait for the window after it.
func (w *worker) roll(now time.Time) {
	w.windowStart, w.sent, w.timer = now, 0, nil
	if w.secFolded > 0 {
		n, latest := w.secFolded, w.secLatest
		w.secFolded, w.secLatest = 0, ""
		w.sendDigest(Message{
			Event: EventSecurity, Severity: "critical", Title: fmt.Sprintf("%d more security events", n),
			Body: fmt.Sprintf("This channel is limited to %d notifications per minute. %d security events were merged into this summary. Most recent: %s. Open the panel for details.",
				ratePerMinute, n, truncateBytes(latest, maxDigestTitleBytes)),
		})
	}
	if w.suppressed > 0 {
		n, sev, titles := w.suppressed, w.maxSeverity, w.foldedTitles
		w.suppressed, w.maxSeverity, w.foldedTitles = 0, "", nil
		title, body := rateSummary(n, titles, w.d.serverLang())
		w.sendDigest(Message{Event: EventFired, Severity: sev, Title: title, Body: body})
	}
	for len(w.held) > 0 && w.sent < ratePerMinute {
		if w.d.ctx.Err() != nil {
			return // shutdown: the held messages are dropped like queued jobs
		}
		j := w.held[0]
		w.held[0] = job{}
		w.held = w.held[1:]
		w.sent++
		w.d.finish(j.del, w.id, w.deliver(j))
	}
	if len(w.held) > 0 && w.timer == nil {
		w.timer = w.d.clk.After(w.windowStart.Add(time.Minute).Sub(w.d.clk.Now()))
	}
}

// hold keeps a report or digest that is over the budget for the next window
// instead of folding it into the rate-limit summary, where its content would
// be lost (C5). It is not finished yet: it succeeds or fails when it is
// sent. Past maxHeldReports it fails at once like a job on a full queue.
func (w *worker) hold(j job, now time.Time) {
	if len(w.held) < maxHeldReports {
		w.held = append(w.held, j)
		if w.timer == nil {
			w.timer = w.d.clk.After(w.windowStart.Add(time.Minute).Sub(now))
		}
	} else {
		w.d.finish(j.del, w.id, errQueueFull)
	}
	if w.d.afterSuppress != nil {
		w.d.afterSuppress()
	}
}

// sendDigest sends one rate-limit summary as a new, retryable send that
// takes one slot. Nothing is sent once shutdown has started.
func (w *worker) sendDigest(msg Message) {
	if w.d.ctx.Err() != nil {
		return
	}
	w.sent++
	msg.At = w.d.clk.Now()
	w.d.finish(nil, w.id, w.deliver(job{msg: msg, retry: true}))
}

// suppress folds a message into the pending rate-limit summary for its
// kind. The message counts as delivered: it must not trigger the fallback.
// Security events get their own summary so a lockout notice never hides in
// "N more alerts". The alert summary lists the first digestLines titles.
func (w *worker) suppress(j job, now time.Time) {
	if j.msg.Event == EventSecurity {
		w.secFolded++
		w.secLatest = j.msg.Title
	} else {
		w.suppressed++
		if len(w.foldedTitles) < digestLines {
			w.foldedTitles = append(w.foldedTitles, truncateBytes(j.msg.Title, maxDigestTitleBytes))
		}
		if severityRank(j.msg.Severity) > severityRank(w.maxSeverity) {
			w.maxSeverity = j.msg.Severity
		}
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
// Once the dispatcher is closing it neither waits nor retries.
func (w *worker) deliver(j job) error {
	for attempt := 0; ; attempt++ {
		err := w.d.sendOnce(w.d.ctx, w.id, j.msg, false)
		if err == nil || !j.retry || attempt >= len(w.d.backoff) || errors.Is(err, errPermanent) || w.d.ctx.Err() != nil {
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

- [ ] **Step 4: 改 `hub/notify/dispatcher.go`**

把

```go
	// afterSuppress, when set, is called each time the rate limiter folds a
	// message into the digest or holds (or, past the bound, refuses) a report.
	afterSuppress func()
```

替换为

```go
	// afterSuppress, when set, is called each time a worker folds a message
	// into the rate-limit summary or the channel's digest, or holds (or,
	// past the bound, refuses) a report or digest. Tests use it.
	afterSuppress func()

	// publicURL is the panel's address digests link to (SetPublicURL); empty
	// when OVP_PUBLIC_URL is not set.
	publicURL string
	// loc is the time zone of the times listed in a digest; nil means the
	// hub's local time zone. Tests set UTC.
	loc *time.Location
```

把

```go
// Close stops every worker, including ones waiting to retry or blocked in a
// send, and waits for them. Queued messages are discarded. Send after Close
// does nothing. Close may be called more than once.
```

替换为

```go
// Close stops every worker, including ones waiting to retry or blocked in a
// send, and waits for them. Queued messages and open digests are discarded;
// Shutdown sends the digests first. Send after Close does nothing. Close may
// be called more than once.
```

在 `// SealConfig encrypts a channel config for storage.` 之前插入：

```go
// SetPublicURL sets the panel address digests link to (OVP_PUBLIC_URL).
// Call it before the dispatcher is used, like Use.
func (d *Dispatcher) SetPublicURL(u string) { d.publicURL = u }

// location is the time zone of the times listed in a digest: the hub's own.
func (d *Dispatcher) location() *time.Location {
	if d.loc != nil {
		return d.loc
	}
	return time.Local
}

// serverLang is the language of digests and rate-limit summaries: the
// install language (user decision 5), English when it is not set or cannot
// be read.
func (d *Dispatcher) serverLang() string {
	v, _, err := d.st.GetSetting(d.ctx, store.InstallLocaleKey)
	if err != nil {
		return "en"
	}
	return langOf(v)
}
```

把 `Send` 中的

```go
	var targets []int64
	others := []int64{}
	for _, c := range all {
```

替换为

```go
	var targets []int64
	others := []int64{}
	digest := map[int64]time.Duration{} // digest_sec of each target, read now
	for _, c := range all {
```

把

```go
		if len(want) == 0 || want[c.ID] {
			targets = append(targets, c.ID)
		} else {
```

替换为

```go
		if len(want) == 0 || want[c.ID] {
			targets = append(targets, c.ID)
			digest[c.ID] = time.Duration(c.DigestSec) * time.Second
		} else {
```

把

```go
	for _, id := range targets {
		d.enqueue(id, job{msg: msg, del: del, retry: true})
	}
```

替换为

```go
	for _, id := range targets {
		d.enqueue(id, job{msg: msg, del: del, retry: true, digest: digest[id]})
	}
```

把 `worker()` 中的

```go
		w = &worker{d: d, id: channelID, queue: make(chan job, queueSize)}
```

替换为

```go
		w = &worker{d: d, id: channelID, queue: make(chan job, queueSize), flushc: make(chan flushReq, 1)}
```

（`fallback` 的 `d.enqueue(id, job{msg: del.msg, retry: false})` 不带 `digest`，即改发到备用渠道的消息总是立即发送。）

- [ ] **Step 5: 运行，确认通过**

Run: `go test -tags nowebui ./hub/notify/ -count=1`
Expected: `ok`。原有的限流测试（`TestRateLimitDigest` 断言英文标题 `5 more alerts`、`TestRateLimitFoldsSecurityIntoOwnDigest` 断言合并消息不含安全事件标题等）不改也通过。

Run（竞态，Docker）：

```bash
MSYS_NO_PATHCONV=1 docker run --rm -v "$(pwd -W):/src:ro" -v ovp-gomod:/go/pkg/mod -v ovp-gocache:/root/.cache/go-build -w /src -e GOFLAGS=-buildvcs=false golang:1.26 go test -race -tags nowebui -count=3 ./hub/notify/
```

Expected: `ok`，没有 `DATA RACE`。

- [ ] **Step 6: 提交**

```bash
git add hub/notify/digest_test.go
git commit -m "feat(notify): merge non-critical alerts into per-channel digests" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>" \
  --only -- hub/notify/worker.go hub/notify/dispatcher.go hub/notify/digest_test.go
```

---

### Task 4: 正常退出时发出待发摘要（`Dispatcher.Shutdown`）与 `serve` 装配

**Files:**
- Modify: `hub/notify/dispatcher.go`
- Modify: `hub/cmd/ovp-hub/serve.go`
- Test: `hub/notify/shutdown_test.go`

**Interfaces:**
- Consumes: Task 3 的 `flushReq`、`worker.flushc`、`(*worker).flush`、`newDigestEnv`、`addDigestChannel`、`folded`；`Dispatcher.Close`。
- Produces: `func (d *Dispatcher) Shutdown(ctx context.Context)`：向每个已存在的 worker 发一次 `flushReq`，等它们完成或 `ctx` 结束，再 `Close`。`Close` 之后调用立即返回。`serve` 退出时以 `digestFlushGrace`（15 秒，真实时间）为上限调用它。

- [ ] **Step 1: 写失败的测试**

写入 `hub/notify/shutdown_test.go`：

```go
package notify

import (
	"context"
	"testing"
	"time"
)

func TestShutdownSendsOpenDigests(t *testing.T) {
	e := newDigestEnv(t)
	folded := e.folded()
	a := e.addDigestChannel("a", 1800)
	b := e.addDigestChannel("b", 300)
	e.d.Send([]int64{a, b}, Message{Event: EventFired, Severity: "warning", Title: "w1", Device: "nas"})
	e.d.Send([]int64{a}, Message{Event: EventResolved, Severity: "warning", Title: "w1", Device: "nas"})
	for i := 0; i < 3; i++ {
		recv(t, folded)
	}
	for i := 0; i < 2; i++ {
		recv(t, e.clk.afters)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		e.d.Shutdown(ctx)
		close(done)
	}()
	got := map[string]string{}
	for i := 0; i < 2; i++ {
		c := recv(t, e.fake.calls)
		if c.Msg.Event != EventDigest {
			t.Fatalf("unexpected call: %+v", c)
		}
		got[c.Name] = c.Msg.Title
	}
	recv(t, done)
	if got["a"] != "2 alerts in the last 30 minutes" || got["b"] != "1 alert in the last 5 minutes" {
		t.Fatalf("digests: %v", got)
	}

	// Shutdown ends with Close: nothing more is sent and no timer fires.
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "critical", Title: "late"})
	e.clk.Advance(time.Hour)
	if len(e.fake.calls) != 0 {
		t.Fatalf("sent after Shutdown: %d calls", len(e.fake.calls))
	}
	if n := e.auditCount("notify.failed"); n != 0 {
		t.Fatalf("notify.failed audited %d times", n)
	}
}

// An alert still queued behind a retry joins the digest Shutdown sends,
// whichever the worker takes first: the queued alert or the request.
func TestShutdownFlushesBehindARetry(t *testing.T) {
	e := newDigestEnv(t)
	a := e.addDigestChannel("a", 300)
	e.setFail("a", 1)
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "critical", Title: "c"})
	recv(t, e.fake.calls) // the first attempt fails
	if d := recv(t, e.clk.afters); d != 2*time.Second {
		t.Fatalf("backoff = %v, want 2s", d)
	}
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "w"}) // queued behind the retry

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		e.d.Shutdown(ctx)
		close(done)
	}()
	e.clk.Advance(2 * time.Second)
	if c := recv(t, e.fake.calls); c.Msg.Title != "c" {
		t.Fatalf("retry: %+v", c.Msg)
	}
	if c := recv(t, e.fake.calls); c.Msg.Event != EventDigest || c.Msg.Title != "1 alert in the last 5 minutes" {
		t.Fatalf("digest: %+v", c.Msg)
	}
	recv(t, done)
}

// Close is the hard stop: an open digest is dropped.
func TestCloseDropsOpenDigest(t *testing.T) {
	e := newDigestEnv(t)
	folded := e.folded()
	a := e.addDigestChannel("a", 60)
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "w"})
	recv(t, folded)
	recv(t, e.clk.afters)

	e.closeWithin()
	e.clk.Advance(time.Minute)
	if len(e.fake.calls) != 0 || len(e.clk.afters) != 0 {
		t.Fatalf("digest activity after Close: calls=%d afters=%d", len(e.fake.calls), len(e.clk.afters))
	}
	if n := e.auditCount("notify.failed"); n != 0 {
		t.Fatalf("Close was audited as a failure %d times", n)
	}
}

func TestShutdownAfterCloseReturns(t *testing.T) {
	e := newDigestEnv(t)
	a := e.addDigestChannel("a", 60)
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "critical", Title: "c"})
	recv(t, e.fake.calls)
	e.closeWithin()
	done := make(chan struct{})
	go func() {
		e.d.Shutdown(context.Background())
		close(done)
	}()
	recv(t, done)
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/notify/ -run 'TestShutdown|TestCloseDropsOpenDigest' -count=1`
Expected: 编译失败，`e.d.Shutdown undefined`。

- [ ] **Step 3: 实现 `Shutdown`**

在 `hub/notify/dispatcher.go` 中 Task 3 插入的 `// SetPublicURL sets the panel address digests link to (OVP_PUBLIC_URL).` 注释之前插入：

```go
// Shutdown is the graceful stop (phase 6 spec, section 3.2): every worker
// sends its open digest at once, one attempt each and whatever its rate
// limit, then the dispatcher closes like Close. ctx bounds the wait for the
// digests; what has not gone out when it ends is dropped by Close. After
// Close, Shutdown returns at once.
func (d *Dispatcher) Shutdown(ctx context.Context) {
	var reqs []flushReq
	d.mu.Lock()
	if !d.closed {
		for _, w := range d.workers {
			req := flushReq{ctx: ctx, done: make(chan struct{})}
			select {
			case w.flushc <- req:
				reqs = append(reqs, req)
			default: // a request is already waiting
			}
		}
	}
	d.mu.Unlock()
	for _, req := range reqs {
		select {
		case <-req.done:
		case <-ctx.Done():
		}
	}
	d.Close()
}
```

- [ ] **Step 4: 运行，确认通过**

Run: `go test -tags nowebui ./hub/notify/ -count=1`
Expected: `ok`。

- [ ] **Step 5: `serve` 装配**

在 `hub/cmd/ovp-hub/serve.go` 把

```go
// shutdownGrace bounds how long in-flight HTTP requests may take to finish
// when the hub stops. It is an I/O deadline and uses real time.
const shutdownGrace = 5 * time.Second
```

替换为

```go
// shutdownGrace bounds how long in-flight HTTP requests may take to finish
// when the hub stops. It is an I/O deadline and uses real time.
const shutdownGrace = 5 * time.Second

// digestFlushGrace bounds how long a graceful stop waits for the open alert
// digests to be sent (one attempt each). It is an I/O deadline and uses
// real time.
const digestFlushGrace = 15 * time.Second
```

把

```go
	disp := notify.NewDispatcher(a.st, a.box, a.clk)
	defer disp.Close()
```

替换为

```go
	disp := notify.NewDispatcher(a.st, a.box, a.clk)
	// A graceful stop sends the open alert digests before closing (phase 6
	// spec, section 3.2). This runs after the background tasks have stopped
	// and before the store closes (the store's defer is registered earlier).
	defer func() {
		fctx, cancel := context.WithTimeout(context.Background(), digestFlushGrace)
		defer cancel()
		disp.Shutdown(fctx)
	}()
	disp.SetPublicURL(a.cfg.PublicURL)
```

（`serve.go` 已导入 `context`、`time`、`notify`。）

- [ ] **Step 6: 构建与命令包测试**

Run: `go build -tags nowebui ./... && go vet -tags nowebui ./hub/notify/ ./hub/cmd/ovp-hub/ && go test -tags nowebui ./hub/cmd/ovp-hub/ -count=1`
Expected: 构建、vet 无输出；`ok`。

再确认装配处只剩一处 `Shutdown`、没有残留的 `defer disp.Close()`：

Run: `grep -n 'disp.Shutdown(fctx)\|defer disp.Close()\|disp.SetPublicURL' hub/cmd/ovp-hub/serve.go`
Expected: 恰好两行：`disp.Shutdown(fctx)` 与 `disp.SetPublicURL(a.cfg.PublicURL)`。

Run（竞态，Docker）：

```bash
MSYS_NO_PATHCONV=1 docker run --rm -v "$(pwd -W):/src:ro" -v ovp-gomod:/go/pkg/mod -v ovp-gocache:/root/.cache/go-build -w /src -e GOFLAGS=-buildvcs=false golang:1.26 go test -race -tags nowebui -count=3 ./hub/notify/
```

Expected: `ok`。

- [ ] **Step 7: 提交**

```bash
git add hub/notify/shutdown_test.go
git commit -m "feat(notify): send open digests on a graceful stop" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>" \
  --only -- hub/notify/dispatcher.go hub/notify/shutdown_test.go hub/cmd/ovp-hub/serve.go
```

---

### Task 5: 渠道接口、OpenAPI、两份 TS 客户端与手机端推送事件

**Files:**
- Modify: `hub/alert/routes_channels.go`
- Modify: `proto/openapi.yaml`
- Regenerate: `web/src/api/schema.d.ts`、`mobile/src/api/schema.d.ts`
- Modify: `mobile/src/push/payload.ts`
- Test: `hub/alert/routes_channels_digest_test.go`、`mobile/src/push/__tests__/payload.test.ts`

**Interfaces:**
- Consumes: Task 1 的 `store.Channel.DigestSec`；Task 2 的 `notify.ValidDigestSec`；`newAPIEnv`、`newHookServer`、`into[T]`、`checkRoles`、`roleCase`、`lastAuditDetail`、`hubtest.Response.ErrorCode()`。
- Produces:
  - 响应 `Channel` 必有 `digest_sec`（整数，枚举 0/60/300/900/1800）。
  - 请求 `ChannelInput.digest_sec` 可选：创建时省略为 0；更新时省略保留原值；其他值 400 `bad_request`，消息 `digest_sec must be 0, 60, 300, 900 or 1800`。
  - 审计 `channel.create`、`channel.update` 的 detail 增加 `digest_sec`。
  - TS：`Schemas['Channel']['digest_sec']` 为 `0 | 60 | 300 | 900 | 1800`（Task 7 使用）。

- [ ] **Step 1: 写失败的 Go 测试**

写入 `hub/alert/routes_channels_digest_test.go`：

```go
package alert

import (
	"context"
	"fmt"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
)

type channelDigestBody struct {
	ID        int64 `json:"id"`
	DigestSec int   `json:"digest_sec"`
}

func TestChannelDigestSetting(t *testing.T) {
	e := newAPIEnv(t)
	hook := newHookServer(t)
	op := auth.RoleOperator
	cfg := map[string]any{"url": hook.URL + "/hook"}
	ctx := context.Background()

	plain := into[channelDigestBody](t, e.call(op, "POST", "/api/v1/channels", map[string]any{"name": "plain", "type": "webhook", "config": cfg}), 201)
	if plain.DigestSec != 0 {
		t.Fatalf("default digest_sec = %d, want 0", plain.DigestSec)
	}
	c := into[channelDigestBody](t, e.call(op, "POST", "/api/v1/channels", map[string]any{"name": "merged", "type": "webhook", "config": cfg, "digest_sec": 300}), 201)
	if c.DigestSec != 300 {
		t.Fatalf("created digest_sec = %d, want 300", c.DigestSec)
	}
	if stored, err := e.st.GetChannel(ctx, c.ID); err != nil || stored.DigestSec != 300 {
		t.Fatalf("stored: %+v, %v", stored, err)
	}
	if d := e.lastAuditDetail("channel.create"); d["digest_sec"] != float64(300) {
		t.Fatalf("channel.create detail: %+v", d)
	}

	path := fmt.Sprintf("/api/v1/channels/%d", c.ID)
	// An update that leaves the field out keeps the stored period, so a
	// client that does not know it cannot turn a digest off by accident.
	if got := into[channelDigestBody](t, e.call(op, "PUT", path, map[string]any{"name": "merged", "config": cfg}), 200); got.DigestSec != 300 {
		t.Fatalf("omitted on update: digest_sec = %d, want 300", got.DigestSec)
	}
	for _, sec := range []int{0, 60, 900, 1800} {
		got := into[channelDigestBody](t, e.call(op, "PUT", path, map[string]any{"name": "merged", "config": cfg, "digest_sec": sec}), 200)
		if got.DigestSec != sec {
			t.Fatalf("PUT digest_sec %d: got %d", sec, got.DigestSec)
		}
	}
	if d := e.lastAuditDetail("channel.update"); d["digest_sec"] != float64(1800) {
		t.Fatalf("channel.update detail: %+v", d)
	}
	list := into[listJSON[channelDigestBody]](t, e.call(op, "GET", "/api/v1/channels", nil), 200)
	if len(list.Items) != 2 || list.Items[1].DigestSec != 1800 {
		t.Fatalf("list: %+v", list.Items)
	}

	// Any other value is a 400 and changes nothing.
	for _, sec := range []int{-1, 1, 59, 120, 301, 3600} {
		if rec := e.call(op, "POST", "/api/v1/channels", map[string]any{"name": fmt.Sprintf("bad %d", sec), "type": "webhook", "config": cfg, "digest_sec": sec}); rec.Status != 400 || rec.ErrorCode() != "bad_request" {
			t.Errorf("POST digest_sec %d: status %d %s", sec, rec.Status, rec.Body)
		}
		if rec := e.call(op, "PUT", path, map[string]any{"name": "merged", "config": cfg, "digest_sec": sec}); rec.Status != 400 || rec.ErrorCode() != "bad_request" {
			t.Errorf("PUT digest_sec %d: status %d %s", sec, rec.Status, rec.Body)
		}
	}
	if stored, err := e.st.GetChannel(ctx, c.ID); err != nil || stored.DigestSec != 1800 {
		t.Fatalf("after rejected updates: %+v, %v", stored, err)
	}

	// Setting the period takes the same role as editing the channel.
	e.checkRoles([]roleCase{
		{"PUT", path, map[string]any{"name": "merged", "config": cfg, "digest_sec": 60}, auth.RoleOperator},
	})
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/alert/ -run TestChannelDigestSetting -count=1`
Expected: FAIL，`status 400, want 201`（`api.DecodeJSON` 拒绝未知字段，此时 `channelInput` 还没有 `digest_sec`）。

- [ ] **Step 3: 改 `hub/alert/routes_channels.go`**

把

```go
	Enabled     bool            `json:"enabled"`
	MinSeverity string          `json:"min_severity"`
	CreatedAt   int64           `json:"created_at"`
}
```

（`channelJSON` 的末尾）替换为

```go
	Enabled     bool            `json:"enabled"`
	MinSeverity string          `json:"min_severity"`
	DigestSec   int             `json:"digest_sec"`
	CreatedAt   int64           `json:"created_at"`
}
```

把

```go
	Enabled     *bool           `json:"enabled"`
	MinSeverity string          `json:"min_severity"`
}
```

（`channelInput` 的末尾）替换为

```go
	Enabled     *bool           `json:"enabled"`
	MinSeverity string          `json:"min_severity"`
	DigestSec   *int            `json:"digest_sec"` // nil keeps the stored value (0 for a new channel)
}
```

把

```go
		Enabled: c.Enabled, MinSeverity: c.MinSeverity, CreatedAt: c.CreatedAt,
```

替换为

```go
		Enabled: c.Enabled, MinSeverity: c.MinSeverity, DigestSec: c.DigestSec, CreatedAt: c.CreatedAt,
```

把 `buildChannel` 中的

```go
	if !notify.ValidSeverity(c.MinSeverity) {
		return c, badRequest("min_severity must be info, warning or critical")
	}
```

替换为

```go
	if !notify.ValidSeverity(c.MinSeverity) {
		return c, badRequest("min_severity must be info, warning or critical")
	}
	// digest_sec: omitted keeps the stored value (0 for a new channel), so a
	// client that does not know the field cannot turn a digest off.
	if old != nil {
		c.DigestSec = old.DigestSec
	}
	if in.DigestSec != nil {
		if !notify.ValidDigestSec(*in.DigestSec) {
			return c, badRequest("digest_sec must be 0, 60, 300, 900 or 1800")
		}
		c.DigestSec = *in.DigestSec
	}
```

把 `createChannel` 中的

```go
		s.Audit(r, "channel.create", strconv.FormatInt(id, 10), map[string]any{"name": c.Name, "type": c.Type})
```

替换为

```go
		s.Audit(r, "channel.create", strconv.FormatInt(id, 10), map[string]any{"name": c.Name, "type": c.Type, "digest_sec": c.DigestSec})
```

把 `updateChannel` 中的

```go
		s.Audit(r, "channel.update", strconv.FormatInt(id, 10), map[string]any{"name": c.Name, "type": c.Type})
```

替换为

```go
		s.Audit(r, "channel.update", strconv.FormatInt(id, 10), map[string]any{"name": c.Name, "type": c.Type, "digest_sec": c.DigestSec})
```

- [ ] **Step 4: 改 `proto/openapi.yaml`**

在 `Channel` 结构中把

```yaml
      required: [id, name, type, config, enabled, min_severity, created_at]
```

替换为

```yaml
      required: [id, name, type, config, enabled, min_severity, digest_sec, created_at]
```

把

```yaml
        min_severity: { type: string, enum: [info, warning, critical], description: Alerts below this severity are not sent to the channel. }
```

替换为

```yaml
        min_severity: { type: string, enum: [info, warning, critical], description: Alerts below this severity are not sent to the channel. }
        digest_sec:
          type: integer
          enum: [0, 60, 300, 900, 1800]
          description: 'Merge period in seconds; 0 sends every notification at once. Otherwise the fired, resolved, repeat and escalated notifications of alerts below critical wait in a digest that is sent once (notification event "digest") digest_sec after the first of them. Critical alerts with their recovery and escalation, security events, reports and test messages are always sent at once. A digest takes one slot of the 20-per-minute limit; open digests are sent when the hub stops normally and lost if it crashes.'
```

在 `ChannelInput` 结构中把

```yaml
        min_severity: { type: string, enum: [info, warning, critical], default: info }
```

替换为

```yaml
        min_severity: { type: string, enum: [info, warning, critical], default: info }
        digest_sec: { type: integer, enum: [0, 60, 300, 900, 1800], description: 'Merge period in seconds, see Channel. Omitted when creating means 0; omitted when updating keeps the stored value. Any other value is rejected with 400 bad_request. Changing it does not move a digest that is already open: that one is sent at its original time.' }
```

- [ ] **Step 5: 运行 Go 测试，确认通过**

Run: `go test -tags nowebui ./hub/alert/ ./hub/api/ ./hub/hubtest/ -count=1`
Expected: `ok` ×3（`hubtest` 按新的 OpenAPI 校验所有渠道响应；现有 `TestChannelsAPI` 等不受影响）。

- [ ] **Step 6: 手机端识别 `digest` 事件（先写测试）**

在 `mobile/src/push/__tests__/payload.test.ts` 的 `it('tolerates test and security pushes without an alert id, and garbage', ...)` 之前插入：

```ts
  it('reads digest pushes, which carry no alert id', () => {
    const n = { request: { content: { data: { hub: HUB, event: 'digest', severity: 'warning' } }, trigger: null } };
    expect(extractPushData(n)).toEqual({ hub: HUB, alertId: null, event: 'digest', severity: 'warning' });
  });

```

Run: `cd mobile && EXPO_NO_TELEMETRY=1 pnpm test -- src/push/__tests__/payload.test.ts`
Expected: FAIL，`event: null` 而不是 `'digest'`。

在 `mobile/src/push/payload.ts` 把

```ts
  /** fired | resolved | repeat | escalated | test | security, or "ongoing" for the local notification. */
```

替换为

```ts
  /** fired | resolved | repeat | escalated | test | security | digest, or "ongoing" for the local notification. */
```

把

```ts
const EVENTS: readonly string[] = ['fired', 'resolved', 'repeat', 'escalated', 'test', 'security', 'ongoing'];
```

替换为

```ts
const EVENTS: readonly string[] = ['fired', 'resolved', 'repeat', 'escalated', 'test', 'security', 'digest', 'ongoing'];
```

（摘要推送没有 `alert_id`，`response.ts` 已有的「没有告警 id 就打开告警列表」分支直接适用，不需要改。）

Run: `cd mobile && EXPO_NO_TELEMETRY=1 pnpm test -- src/push/__tests__/payload.test.ts`
Expected: PASS。

- [ ] **Step 7: 重新生成两份 TS 客户端并检查**

```bash
cd "$(git rev-parse --show-toplevel)"
pnpm --dir web run gen:api
pnpm --dir mobile run gen:api
pnpm --dir web run check:api
EXPO_NO_TELEMETRY=1 pnpm --dir mobile run check:api
grep -n 'digest_sec' web/src/api/schema.d.ts mobile/src/api/schema.d.ts
pnpm --dir web run typecheck
cd mobile && EXPO_NO_TELEMETRY=1 pnpm typecheck && EXPO_NO_TELEMETRY=1 pnpm lint && EXPO_NO_TELEMETRY=1 pnpm test
```

Expected: 两个 `check:api` 通过；`grep` 在每个文件里看到 `digest_sec: 0 | 60 | 300 | 900 | 1800`（`Channel` 里必选、`ChannelInput` 里可选）；网页 typecheck 通过（`Channel` 新增的必选字段在现有测试里都经 `as Channel` / `as unknown as Channel[]` 构造，不报错；若有报错的测试夹具，给它补 `digest_sec: 0`）；手机端 typecheck、lint、test 全部通过。

- [ ] **Step 8: 提交**

```bash
git add hub/alert/routes_channels_digest_test.go
git commit -m "feat(api): read and write a channel's digest_sec" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>" \
  --only -- hub/alert/routes_channels.go hub/alert/routes_channels_digest_test.go proto/openapi.yaml web/src/api/schema.d.ts mobile/src/api/schema.d.ts mobile/src/push/payload.ts mobile/src/push/__tests__/payload.test.ts
```

---

### Task 6: 验收 5 的端到端测试（引擎 + 真实 dispatcher）

**Files:**
- Test: `hub/alert/digest_e2e_test.go`

**Interfaces:**
- Consumes: `newEngEnv(t) *engEnv`（字段 `st *store.Store`、`clk *clock.Fake`、`eng *Engine`；方法 `device`、`sample`、`rule`、`tick`、`firing`）、`recv`；`notify.NewDispatcher`、`Dispatcher.Use`、`SetPublicURL`、`SealConfig`、`EventDigest`；`secret.Open(dataDir, envKey string) (*secret.Box, error)`；`store.Channel.DigestSec`。
- Produces: 无（只有测试）。

规格验收 5：「某渠道设为 5 分钟合并后，2 分钟内产生的 10 条 warning 告警只发出一条摘要，内容列出 10 条；期间的 critical 告警立即单独发出。」

时钟同步要点：store 的写协程在 `clock.Fake` 上登记 1 个 ticker（Task 0 Step 2 第 2 条）；worker 折进第一条告警时登记摘要计时器，所以 `BlockUntil(2)` 返回即说明计时器已从 t0 开始。critical 告警在同一渠道队列里排在 10 条 warning 之后（设备按 id 求值，它的设备最后创建），收到它即说明 10 条都已折叠。

- [ ] **Step 1: 写测试**

写入 `hub/alert/digest_e2e_test.go`：

```go
package alert

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// captureChannel records what the dispatcher sends through channels of
// type "capture". It is added to one dispatcher with Use.
type captureChannel struct{ msgs chan notify.Message }

func (c *captureChannel) Type() string                    { return "capture" }
func (c *captureChannel) Validate(json.RawMessage) error { return nil }
func (c *captureChannel) Send(_ context.Context, _ json.RawMessage, m notify.Message) error {
	c.msgs <- m
	return nil
}

// TestDigestEndToEnd is acceptance criterion 5 of the phase-6 spec: on a
// channel set to a 5-minute digest, 10 warning alerts raised within 2
// minutes go out as one digest that lists all 10, while a critical alert
// raised meanwhile is sent at once, on its own.
func TestDigestEndToEnd(t *testing.T) {
	e := newEngEnv(t)
	ctx := context.Background()
	box, err := secret.Open(t.TempDir(), "")
	if err != nil {
		t.Fatalf("open secret box: %v", err)
	}
	disp := notify.NewDispatcher(e.st, box, e.clk)
	t.Cleanup(disp.Close) // registered after newEngEnv's cleanup: runs before the store closes
	capture := &captureChannel{msgs: make(chan notify.Message, 100)}
	disp.Use(capture)
	disp.SetPublicURL("https://mon.example.com")
	e.eng.n = disp

	enc, err := disp.SealConfig(json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	ch, err := e.st.CreateChannel(ctx, &store.Channel{Name: "ops", Type: "capture", ConfigEnc: enc, Enabled: true, MinSeverity: "info", DigestSec: 300, CreatedAt: 1})
	if err != nil {
		t.Fatal(err)
	}
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Threshold: 90, RepeatSec: 1800, ChannelIDs: []int64{ch}})
	e.rule(store.AlertRule{Name: "High memory usage", Kind: "metric", Metric: "mem.usage", Threshold: 90, Severity: "critical", RepeatSec: 1800, ChannelIDs: []int64{ch}})
	var devs []int64
	for i := 1; i <= 10; i++ {
		devs = append(devs, e.device(fmt.Sprintf("d%02d", i), ""))
	}
	db := e.device("db", "") // created last, so evaluated last

	// Minute 0: five warnings.
	for _, d := range devs[:5] {
		e.sample(d, "cpu.usage", "", 95)
	}
	e.tick()
	e.clk.BlockUntil(2) // the store's flush ticker and the digest timer, started at t0

	// Minute 1: five more warnings and a critical alert.
	e.clk.Advance(time.Minute)
	for _, d := range devs {
		e.sample(d, "cpu.usage", "", 95)
	}
	e.sample(db, "mem.usage", "", 99)
	e.tick()
	if n := len(e.firing()); n != 11 {
		t.Fatalf("firing alerts = %d, want 11", n)
	}

	// The critical alert went out at once, on its own. It was queued after
	// the ten warnings, so they have all been merged by now.
	crit := recv(t, capture.msgs)
	if crit.Event != notify.EventFired || crit.Severity != "critical" || crit.Title != "High memory usage: db" {
		t.Fatalf("unexpected immediate message: %+v", crit)
	}
	if len(capture.msgs) != 0 {
		t.Fatalf("%d warning(s) were sent on their own", len(capture.msgs))
	}

	e.clk.Advance(4 * time.Minute) // five minutes after the first warning
	dg := recv(t, capture.msgs)
	lines := strings.Split(dg.Body, "\n")
	if dg.Event != notify.EventDigest || dg.Severity != "warning" || dg.Title != "10 alerts in the last 5 minutes" ||
		dg.URL != "https://mon.example.com/alerts" || len(lines) != 10 {
		t.Fatalf("unexpected digest: %+v", dg)
	}
	for i, l := range lines {
		if want := fmt.Sprintf("WARNING · High CPU usage: d%02d · d%02d · firing · ", i+1, i+1); !strings.HasPrefix(l, want) {
			t.Fatalf("line %d = %q, want prefix %q", i, l, want)
		}
	}
	disp.Close()
	if len(capture.msgs) != 0 {
		t.Fatalf("%d extra message(s)", len(capture.msgs))
	}
}
```

- [ ] **Step 2: 运行，确认通过**

Run: `go test -tags nowebui ./hub/alert/ -run TestDigestEndToEnd -count=5`
Expected: `ok`（连跑 5 次确认没有时序依赖）。

若卡住直到超时：先确认 Task 0 Step 2 第 2、3 条（等待者个数、求值顺序）与实际一致。

Run（竞态，Docker）：

```bash
MSYS_NO_PATHCONV=1 docker run --rm -v "$(pwd -W):/src:ro" -v ovp-gomod:/go/pkg/mod -v ovp-gocache:/root/.cache/go-build -w /src -e GOFLAGS=-buildvcs=false golang:1.26 go test -race -tags nowebui -count=3 -run 'TestDigestEndToEnd|TestChannelDigestSetting' ./hub/alert/
```

Expected: `ok`。

- [ ] **Step 3: 提交**

```bash
git add hub/alert/digest_e2e_test.go
git commit -m "test(alert): cover alert digests end to end" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>" \
  --only -- hub/alert/digest_e2e_test.go
```

---

### Task 7: 网页渠道表单的「合并通知」

**Files:**
- Modify: `web/src/models/channels.ts`、`web/src/models/channels.test.ts`
- Modify: `web/src/components/settings/ChannelDialog.vue`、`web/src/components/settings/ChannelDialog.test.ts`
- Modify: `web/src/i18n/en.json`、`zh-CN.json`、`ja.json`、`web/src/i18n/dynamic-keys.test.ts`
- Regenerate: `web/src/i18n/zh-TW.json`

**Interfaces:**
- Consumes: Task 5 的 `Schemas['Channel']['digest_sec']`（`0 | 60 | 300 | 900 | 1800`）与 `ChannelInput.digest_sec`；`useSettingsStore().saveChannel(input, id?)`。
- Produces:
  - `export type DigestSec = Schemas['Channel']['digest_sec']`
  - `export const DIGEST_PERIODS: readonly DigestSec[] = [0, 60, 300, 900, 1800]`
  - `export function digestLabelKey(sec: DigestSec): string`：0 → `channels.digestOff`，其余 → `channels.digestPeriod.m<分钟>`。
  - 语言包键：`channels.digest`、`channels.digestHint`、`channels.digestOff`、`channels.digestPeriod.{m1,m5,m15,m30}`。
  - 表单 `<select data-test="channel-digest">`；保存时请求体总带 `digest_sec`。

- [ ] **Step 1: 写失败的测试**

`web/src/models/channels.test.ts`：把第 2 行

```ts
import { ALL_USERS, CHANNEL_FIELDS, CHANNEL_TYPES, configToForm, emptyChannelForm, formToConfig, isMasked, MASK, validateChannelForm } from './channels'
```

替换为

```ts
import { ALL_USERS, CHANNEL_FIELDS, CHANNEL_TYPES, configToForm, DIGEST_PERIODS, digestLabelKey, emptyChannelForm, formToConfig, isMasked, MASK, validateChannelForm } from './channels'
```

并在 `describe('channel forms', () => {` 的下一行插入：

```ts
  it('lists the merge periods the hub accepts', () => {
    expect(DIGEST_PERIODS).toEqual([0, 60, 300, 900, 1800])
    expect(DIGEST_PERIODS.map(digestLabelKey)).toEqual([
      'channels.digestOff', 'channels.digestPeriod.m1', 'channels.digestPeriod.m5', 'channels.digestPeriod.m15', 'channels.digestPeriod.m30',
    ])
  })

```

`web/src/i18n/dynamic-keys.test.ts`：把

```ts
import { CHANNEL_FIELDS, CHANNEL_TYPES } from '@/models/channels'
```

替换为

```ts
import { CHANNEL_FIELDS, CHANNEL_TYPES, DIGEST_PERIODS, digestLabelKey } from '@/models/channels'
```

把

```ts
      ...CHANNEL_TYPES.flatMap((c) => CHANNEL_FIELDS[c].flatMap((f) => (f.hintKey ? [f.hintKey] : []))),
```

替换为

```ts
      ...CHANNEL_TYPES.flatMap((c) => CHANNEL_FIELDS[c].flatMap((f) => (f.hintKey ? [f.hintKey] : []))),
      ...DIGEST_PERIODS.map((s) => digestLabelKey(s)),
```

`web/src/components/settings/ChannelDialog.test.ts`：保存请求体现在总带 `digest_sec`，三处断言各补一项。把

```ts
      name: 'Phones', type: 'app', config: { user_ids: [2], relay: 'https://relay.example.com' }, enabled: true, min_severity: 'info',
```

替换为

```ts
      name: 'Phones', type: 'app', config: { user_ids: [2], relay: 'https://relay.example.com' }, enabled: true, min_severity: 'info', digest_sec: 0,
```

把

```ts
      name: 'Phones', type: 'app', config: { user_ids: [3] }, enabled: true, min_severity: 'warning',
```

替换为

```ts
      name: 'Phones', type: 'app', config: { user_ids: [3] }, enabled: true, min_severity: 'warning', digest_sec: 0,
```

把

```ts
      name: 'Phones', type: 'app', config: { user_ids: [], relay: 'https://relay.example.com' }, enabled: true, min_severity: 'warning',
```

替换为

```ts
      name: 'Phones', type: 'app', config: { user_ids: [], relay: 'https://relay.example.com' }, enabled: true, min_severity: 'warning', digest_sec: 0,
```

并在文件末尾追加：

```ts

describe('ChannelDialog merge period', () => {
  it('offers the merge periods and says critical alerts are not merged', async () => {
    vi.mocked(apiFetch).mockImplementation(async (method: string, _path: string, body?: unknown) => {
      if (method === 'POST') return { id: 9, ...(body as object) }
      throw new Error(`unexpected ${method}`)
    })
    const w = mount(ChannelDialog, { ...mountOptions(), props: { open: true, channel: null } })
    await flushPromises()
    const digest = () => w.get('select[data-test="channel-digest"]')
    expect(digest().findAll('option').map((o) => o.text())).toEqual(['Off', '1 minute', '5 minutes', '15 minutes', '30 minutes'])
    expect((digest().element as HTMLSelectElement).value).toBe('0')
    expect(w.text()).toContain('Critical alerts are still sent at once, on their own.')

    await w.get('input.input').setValue('Ops')
    await w.get('input[placeholder^="https://open.feishu.cn"]').setValue('https://open.feishu.cn/open-apis/bot/v2/hook/abc')
    await digest().setValue('300')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('POST', '/api/v1/channels', expect.objectContaining({ name: 'Ops', type: 'feishu', digest_sec: 300 }))
  })

  it('shows and keeps the saved period when editing', async () => {
    vi.mocked(apiFetch).mockImplementation(async (method: string, _path: string, body?: unknown) => {
      if (method === 'PUT') return { id: 4, ...(body as object) }
      throw new Error(`unexpected ${method}`)
    })
    const channel = {
      id: 4, name: 'Ops', type: 'wecom', config: { webhook: 'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=abc' },
      enabled: true, min_severity: 'info', digest_sec: 900, created_at: 1,
    } as Channel
    const w = mount(ChannelDialog, { ...mountOptions(), props: { open: true, channel } })
    await flushPromises()
    expect((w.get('select[data-test="channel-digest"]').element as HTMLSelectElement).value).toBe('900')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('PUT', '/api/v1/channels/4', expect.objectContaining({ digest_sec: 900 }))
  })
})
```

- [ ] **Step 2: 运行，确认失败**

Run: `pnpm --dir web exec vitest run src/models/channels.test.ts src/components/settings/ChannelDialog.test.ts src/i18n/dynamic-keys.test.ts`
Expected: FAIL（`DIGEST_PERIODS` 未导出；对话框没有 `select[data-test="channel-digest"]`）。

- [ ] **Step 3: 模型**

在 `web/src/models/channels.ts` 的

```ts
export const CHANNEL_TYPES: readonly ChannelType[] = ['feishu', 'wecom', 'dingtalk', 'bark', 'telegram', 'ntfy', 'webhook', 'email', 'discord', 'slack', 'gotify', 'serverchan', 'pushplus', 'app']
```

之后插入：

```ts

// A channel's merge period in seconds (hub/notify DigestPeriods); 0 is off.
export type DigestSec = Schemas['Channel']['digest_sec']
export const DIGEST_PERIODS: readonly DigestSec[] = [0, 60, 300, 900, 1800]

// The language key of a merge period's label.
export function digestLabelKey(sec: DigestSec): string {
  return sec === 0 ? 'channels.digestOff' : `channels.digestPeriod.m${sec / 60}`
}
```

- [ ] **Step 4: 语言包**

在 `web/src/i18n/en.json` 把

```json
    "minSeverityHint": "Alerts below this severity are not sent.",
```

替换为

```json
    "minSeverityHint": "Alerts below this severity are not sent.",
    "digest": "Merge notifications",
    "digestHint": "Critical alerts are still sent at once, on their own.",
    "digestOff": "Off",
    "digestPeriod": {
      "m1": "1 minute",
      "m5": "5 minutes",
      "m15": "15 minutes",
      "m30": "30 minutes"
    },
```

在 `web/src/i18n/zh-CN.json` 把

```json
    "minSeverityHint": "低于此级别的告警不发送到该渠道。",
```

替换为

```json
    "minSeverityHint": "低于此级别的告警不发送到该渠道。",
    "digest": "合并通知",
    "digestHint": "严重告警仍立即单独发送。",
    "digestOff": "关闭",
    "digestPeriod": {
      "m1": "1 分钟",
      "m5": "5 分钟",
      "m15": "15 分钟",
      "m30": "30 分钟"
    },
```

在 `web/src/i18n/ja.json` 把

```json
    "minSeverityHint": "この重大度より低いアラートは送信されません。",
```

替换为

```json
    "minSeverityHint": "この重大度より低いアラートは送信されません。",
    "digest": "通知のまとめ",
    "digestHint": "重大なアラートは引き続きすぐに個別に送信されます。",
    "digestOff": "オフ",
    "digestPeriod": {
      "m1": "1 分",
      "m5": "5 分",
      "m15": "15 分",
      "m30": "30 分"
    },
```

生成繁体中文语言包：

```bash
cd "$(git rev-parse --show-toplevel)"
pnpm --dir site run zh-tw:json
pnpm --dir site run zh-tw:check
git diff --stat -- web/src/i18n/zh-TW.json mobile/
```

Expected: `zh-tw:check` 通过；`git diff --stat` 只显示 `web/src/i18n/zh-TW.json` 有新增的这几行（手机端语言包未改，不应有变化）。

- [ ] **Step 5: 对话框**

在 `web/src/components/settings/ChannelDialog.vue` 把

```ts
import { CHANNEL_FIELDS, CHANNEL_TYPES, configToForm, emptyChannelForm, formToConfig, isMasked, validateChannelForm, type ChannelForm, type FieldSpec } from '@/models/channels'
```

替换为

```ts
import {
  CHANNEL_FIELDS, CHANNEL_TYPES, configToForm, DIGEST_PERIODS, digestLabelKey, emptyChannelForm, formToConfig, isMasked, validateChannelForm,
  type ChannelForm, type DigestSec, type FieldSpec,
} from '@/models/channels'
```

把

```ts
const state = reactive({ name: '', type: 'feishu' as ChannelType, enabled: true, minSeverity: 'info' as Severity })
```

替换为

```ts
const state = reactive({ name: '', type: 'feishu' as ChannelType, enabled: true, minSeverity: 'info' as Severity, digestSec: 0 as DigestSec })
```

把

```ts
      Object.assign(state, { name: '', type: 'feishu', enabled: true, minSeverity: 'info' })
```

替换为

```ts
      Object.assign(state, { name: '', type: 'feishu', enabled: true, minSeverity: 'info', digestSec: 0 })
```

把

```ts
    Object.assign(state, { name: c?.name ?? '', type: c?.type ?? 'feishu', enabled: c?.enabled ?? true, minSeverity: c?.min_severity ?? 'info' })
```

替换为

```ts
    Object.assign(state, {
      name: c?.name ?? '', type: c?.type ?? 'feishu', enabled: c?.enabled ?? true, minSeverity: c?.min_severity ?? 'info', digestSec: c?.digest_sec ?? 0,
    })
```

把

```ts
      { name: state.name.trim(), type: state.type, config: formToConfig(state.type, config.value), enabled: state.enabled, min_severity: state.minSeverity },
```

替换为

```ts
      {
        name: state.name.trim(), type: state.type, config: formToConfig(state.type, config.value), enabled: state.enabled,
        min_severity: state.minSeverity, digest_sec: state.digestSec,
      },
```

在模板里把

```html
        <FormField v-slot="f" :label="t('channels.minSeverity')" :hint="t('channels.minSeverityHint')">
          <select :id="f.id" v-model="state.minSeverity" class="select" :aria-describedby="f.describedby">
            <option v-for="s in SEVERITIES" :key="s" :value="s">{{ t(`severity.${s}`) }}</option>
          </select>
        </FormField>
```

替换为

```html
        <FormField v-slot="f" :label="t('channels.minSeverity')" :hint="t('channels.minSeverityHint')">
          <select :id="f.id" v-model="state.minSeverity" class="select" :aria-describedby="f.describedby">
            <option v-for="s in SEVERITIES" :key="s" :value="s">{{ t(`severity.${s}`) }}</option>
          </select>
        </FormField>
        <FormField v-slot="f" :label="t('channels.digest')" :hint="t('channels.digestHint')">
          <select :id="f.id" v-model="state.digestSec" class="select" data-test="channel-digest" :aria-describedby="f.describedby">
            <option v-for="s in DIGEST_PERIODS" :key="s" :value="s">{{ t(digestLabelKey(s)) }}</option>
          </select>
        </FormField>
```

- [ ] **Step 6: 运行，确认通过**

Run: `pnpm --dir web exec vitest run src/models/channels.test.ts src/components/settings/ChannelDialog.test.ts src/i18n/`
Expected: PASS（含 `i18n.test.ts` 的 en/zh-CN 键一致、占位符、`dynamic-keys.test.ts`）。

Run: `pnpm --dir web run test && pnpm --dir web run typecheck && pnpm --dir web run build`
Expected: 全部通过。

- [ ] **Step 7: 提交**

```bash
git commit -m "feat(web): choose a channel's merge period" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>" \
  --only -- web/src/models/channels.ts web/src/models/channels.test.ts web/src/components/settings/ChannelDialog.vue web/src/components/settings/ChannelDialog.test.ts web/src/i18n/en.json web/src/i18n/zh-CN.json web/src/i18n/ja.json web/src/i18n/zh-TW.json web/src/i18n/dynamic-keys.test.ts
```

---

### Task 8: 文档、规格附录与全量验证

**Files:**
- Modify: `site/guide/alerts.md`、`site/zh/guide/alerts.md`
- Modify: `site/scripts/check-docs.mjs`
- Modify: `docs/superpowers/specs/2026-12-17-phase-6-alerting-polish-spec.md`（附录 A）

**Interfaces:**
- Consumes: 前面各任务的行为（文档如实描述）；`check-docs.mjs` 的 `requireCode(page, tokens)`（检查英文页与 `zh/` 页都含有每个代码片段）。
- Produces: 文档锚点 `#digests`（两种语言同名）。

`site/zh-TW/` 由 `gen-zh-tw.mjs pages` 在 `check`/`build` 时从 `site/zh/` 生成且不入库；日语站点（`site/ja/`）没有告警页：都不需要手改。

- [ ] **Step 1: 先让文档检查失败**

在 `site/scripts/check-docs.mjs` 把

```js
// Pages that are not platform pages but state their verification status in
```

替换为

```js
// v0.8 (phase 6, plan 2): alert digests. The field, the event, the setting
// the language comes from, the audit action of a failed digest and the
// route that sets the field.
const DIGEST_TOKENS = ['digest_sec', 'digest', 'install.locale', 'notify.failed', 'PUT /api/v1/channels/{id}']

// Pages that are not platform pages but state their verification status in
```

把

```js
requireCode('guide/alerts.md', ANOMALY_TOKENS)
```

替换为

```js
requireCode('guide/alerts.md', ANOMALY_TOKENS)
requireCode('guide/alerts.md', DIGEST_TOKENS)
```

Run: `pnpm --dir site run check`
Expected: 失败，列出 `guide/alerts.md: \`digest_sec\` is not documented` 等（英文与中文两页）。

- [ ] **Step 2: 英文页 `site/guide/alerts.md`**

把

```markdown
Every channel has a name, a type, an enabled switch and a **minimum severity**. Messages below the minimum severity are not sent to that channel, which is how you route only critical alerts to a noisy channel.
```

替换为

```markdown
Every channel has a name, a type, an enabled switch, a **minimum severity** and a **merge period** (see [Merging notifications](#digests)). Messages below the minimum severity are not sent to that channel, which is how you route only critical alerts to a noisy channel.
```

把

```markdown
`event` is `fired`, `resolved`, `repeat`, `escalated`, `test`, `security` or, from v0.7, `report` (later versions may add values; ignore the ones you do not know).
```

替换为

```markdown
`event` is `fired`, `resolved`, `repeat`, `escalated`, `test`, `security`, from v0.7 `report` or, from v0.8, `digest` (later versions may add values; ignore the ones you do not know). A `digest` carries the highest severity among the alerts it merges, its `title` and `body` are described in [Merging notifications](#digests), its `device` is empty and its `url` links to the **Alerts** page.
```

把

```markdown
| Report | A weekly or monthly [report](/guide/reports) is due, or an operator chose **Send now**. Sent to the report's channels, whatever their minimum severity, but never to `app` channels |
```

替换为

```markdown
| Report | A weekly or monthly [report](/guide/reports) is due, or an operator chose **Send now**. Sent to the report's channels, whatever their minimum severity, but never to `app` channels |
| Digest | A channel's merge period has passed since the first alert it merged (see [Merging notifications](#digests)) |
```

把

```markdown
Everything else uses the hub's text, which is English: the messages sent to notification channels, and the alert entries of the [Attention](/guide/attention) page (their `detail`).
```

替换为

```markdown
Everything else uses the hub's text, which is English: the messages sent to notification channels, and the alert entries of the [Attention](/guide/attention) page (their `detail`). Digests and rate-limit summaries are the exception: they are written in the language chosen when the hub was set up (see [Merging notifications](#digests)).
```

把

```markdown
### Delivery
```

替换为

```markdown
### Merging notifications (digests) {#digests}

Each channel has a **merge period** (`digest_sec`): off (`0`, the default), 1, 5, 15 or 30 minutes (`60`, `300`, `900`, `1800`). Set it with **Merge notifications** in the channel form or with `PUT /api/v1/channels/{id}`; it takes the same role as editing the channel, and any other value is refused with HTTP 400.

When a period is set:

- Notifications of alerts below critical (fired, resolved, repeat and escalated) are not sent at once. The first one opens a digest; when the period has passed since then, the channel gets one message with all of them, and the next alert opens a new digest.
- Critical alerts are still sent at once and on their own, and so are their recovery and escalation messages. Security events, reports and test messages are never merged.
- The digest's title is `N alerts in the last M minutes` (`最近 M 分钟内 N 条告警` on a Chinese hub). Its body has one line per alert, oldest first: severity, title, device, `firing` or `resolved`, and the time as `HH:MM` in the hub's time zone. It lists at most 20 alerts and counts the rest as `and K more`. Its severity is the highest among the merged alerts, and with `OVP_PUBLIC_URL` set it links to the **Alerts** page.
- Digests are written in the language chosen when the hub was set up (`install.locale`): Chinese for `zh-CN`, English otherwise. Pushes to the phone app (`app` channels) keep their generic text in each user's own language; a digest is one push.
- Channels show a digest like a fired alert, tagged `[DIGEST]` (`[摘要]` on a Chinese hub). Webhooks receive it with the `event` `digest`.
- A digest takes one of the channel's 20 messages per minute; when the minute is full it waits for the next one. It is retried like any message. If every attempt fails, the failure is written to the audit log (`notify.failed`) and the digest is not sent to other channels. Alerts merged into a digest never cause that fallback either.
- Changing or turning off the period does not move a digest that is already open: it is sent at its original time, and the new period applies from the next digest.
- When the hub stops normally it sends every open digest at once (one attempt each, at most 15 seconds in all). If the hub crashes or is killed, open digests are lost.

### Delivery
```

把

```markdown
- A channel sends at most 20 messages per minute. Anything beyond that is merged into one summary message at the start of the next minute. Security events are summarised in a message of their own, so they do not get lost in "more alerts".
```

替换为

```markdown
- A channel sends at most 20 messages per minute. Anything beyond that is merged into one summary message at the start of the next minute; it lists the titles of up to 20 merged alerts and is written in the hub's language, like a [digest](#digests). Security events are summarised in a message of their own, so they do not get lost in "more alerts".
```

把

```markdown
Queued and waiting messages are kept in memory only, so they are lost when the hub stops.
```

替换为

```markdown
Queued and waiting messages are kept in memory only, so they are lost when the hub stops; open digests are the exception when it stops normally (see [Merging notifications](#digests)).
```

- [ ] **Step 3: 中文页 `site/zh/guide/alerts.md`**

把

```markdown
每个渠道都有名称、类型、启用开关和**最低级别**。低于最低级别的消息不会发往该渠道，可以借此只把严重告警发到某个渠道。
```

替换为

```markdown
每个渠道都有名称、类型、启用开关、**最低级别**和**合并通知**时间段（见[合并通知](#digests)）。低于最低级别的消息不会发往该渠道，可以借此只把严重告警发到某个渠道。
```

把

```markdown
`event` 为 `fired`、`resolved`、`repeat`、`escalated`、`test`、`security`，或者从 v0.7 起的 `report`（以后的版本可能增加取值，接收方应忽略不认识的值）；
```

替换为

```markdown
`event` 为 `fired`、`resolved`、`repeat`、`escalated`、`test`、`security`、从 v0.7 起的 `report`，或者从 v0.8 起的 `digest`（以后的版本可能增加取值，接收方应忽略不认识的值）；`digest` 的级别是其中最严重的告警级别，`title` 和 `body` 见[合并通知](#digests)，`device` 为空，`url` 指向**告警**页；
```

把

```markdown
| 报告 | 周报或月报（见[定期报告](/zh/guide/reports)）到了发送时间，或者操作员点了**立即发送**。发往报告选定的渠道，不受最低级别限制，但从不发往 `app` 渠道 |
```

替换为

```markdown
| 报告 | 周报或月报（见[定期报告](/zh/guide/reports)）到了发送时间，或者操作员点了**立即发送**。发往报告选定的渠道，不受最低级别限制，但从不发往 `app` 渠道 |
| 摘要 | 渠道设置了合并通知，从第一条被合并的告警起时间段已到（见[合并通知](#digests)） |
```

把

```markdown
其余地方都使用服务端的文字，即英文：发往通知渠道的消息，以及[需要关注](/zh/guide/attention)页中的告警条目（它们的 `detail`）。
```

替换为

```markdown
其余地方都使用服务端的文字，即英文：发往通知渠道的消息，以及[需要关注](/zh/guide/attention)页中的告警条目（它们的 `detail`）。合并通知的摘要和限流产生的汇总消息例外，它们使用服务端安装时选定的语言（见[合并通知](#digests)）。
```

把

```markdown
### 发送机制
```

替换为

```markdown
### 合并通知（摘要） {#digests}

每个渠道可以设置**合并通知**的时间段（`digest_sec`）：关闭（`0`，默认）、1、5、15 或 30 分钟（`60`、`300`、`900`、`1800`）。在渠道表单的「合并通知」中设置，或者通过 `PUT /api/v1/channels/{id}` 设置，所需角色与修改渠道相同；其他取值返回 HTTP 400。

设置了时间段后：

- 级别低于严重的告警通知（触发、恢复、重发、升级）不立即发送。第一条到来时开始计时，时间段到了以后，该渠道收到一条包含期间全部告警的消息；之后的告警开始下一份摘要。
- 严重告警仍立即单独发送，它的恢复和升级消息也一样。安全事件、报告和测试消息从不合并。
- 摘要标题为 `最近 M 分钟内 N 条告警`（英文服务端为 `N alerts in the last M minutes`）。正文每条告警一行，按发生时间排序：级别、标题、设备、`触发` 或 `恢复`、时间（服务端时区的 `HH:MM`）。最多列 20 条，其余写作 `另有 K 条`。级别取其中最严重的；设置了 `OVP_PUBLIC_URL` 时附**告警**页的链接。
- 摘要使用服务端安装时选定的语言（`install.locale`）：`zh-CN` 用中文，其余用英文。手机推送（`app` 渠道）仍按每个用户自己的语言显示通用文字，一份摘要只推送一条。
- 各渠道按「触发」消息的样式显示摘要，标签为 `[摘要]`（英文服务端为 `[DIGEST]`）；Webhook 收到的 `event` 为 `digest`。
- 一份摘要占用渠道每分钟 20 条额度中的一条；额度用完时等到下一分钟再发。摘要与其他消息一样会重试；全部失败时写入审计日志（`notify.failed`），不会改发到其他渠道。被并进摘要的告警也不会触发这种改发。
- 修改或关闭时间段不影响已经在等待的摘要：它按原来的时间发出，新的时间段从下一份摘要开始生效。
- 服务端正常停止时立即发出全部待发摘要（每份尝试一次，总共最多等 15 秒）；服务端崩溃或被强制结束时，待发摘要会丢失。

### 发送机制
```

把

```markdown
- 每个渠道每分钟最多发送 20 条，超出的部分合并成一条摘要，在下一分钟开始时发送。安全事件有单独的摘要，不会淹没在「更多告警」里。
```

替换为

```markdown
- 每个渠道每分钟最多发送 20 条，超出的部分合并成一条汇总消息，在下一分钟开始时发送；它列出被合并告警的标题（最多 20 条），和[摘要](#digests)一样使用服务端的语言。安全事件有单独的汇总消息，不会淹没在「更多告警」里。
```

把

```markdown
排队和等待中的消息只保存在内存里，服务端停止时会丢失。
```

替换为

```markdown
排队和等待中的消息只保存在内存里，服务端停止时会丢失；正常停止时待发摘要例外（见[合并通知](#digests)）。
```

- [ ] **Step 4: 文档检查通过**

Run: `pnpm --dir site run check && pnpm --dir site run test && pnpm --dir site run build`
Expected: 全部通过（`check` 会重新生成 `site/zh-TW/`，它不入库）。

- [ ] **Step 5: 规格附录 A 记录实施决定**

在 `docs/superpowers/specs/2026-12-17-phase-6-alerting-polish-spec.md` 末尾「实施中的决定从 P6-a 开始编号，记在这里。」之后（若计划 1 已追加决定，则接在它们之后）追加下列条目，编号取附录 A 中下一个未用的字母（计划 1 没有追加时从 `P6-a` 起），并在实施报告中写明实际编号：

```markdown
- **摘要失败的审计**（计划 2）：规格 3.2 说摘要全部失败时写审计「与现有的限流摘要一致」，但现有的限流合并消息失败并不写审计（`finish` 对没有 delivery 的发送只记日志）。按规格的主要要求：摘要失败写 `notify.failed`（`fallback_channels` 为空），限流合并消息维持原状。
- **摘要的行**（计划 2）：`repeat` 与 `escalated` 在摘要里与 `fired` 一样写「触发」/ `firing`，只有 `resolved` 写「恢复」/ `resolved`。设备列照规格保留，即使告警标题里已经带设备名。英文标题区分单复数（`1 alert`、`in the last minute`）。时间用 hub 进程的本地时区。
- **停机发出摘要**（计划 2）：新增 `Dispatcher.Shutdown(ctx)`，`serve` 退出时以 15 秒为上限调用：每个渠道的待发摘要（含限流中等待的摘要）立即发送一次、不重试、不受限流限制；队列中尚未处理的可合并告警先并入摘要。限流合并消息、安全合并消息、等待中的报告与其他排队消息仍像以前一样在停机时丢弃。`Close` 是硬停止，丢弃待发摘要。
- **接口省略 `digest_sec`**（计划 2）：创建时省略为 0；更新时省略保留原值（旧客户端不会把摘要误关）。
- **语言范围**（计划 2）：按 `install.locale` 生成的只有摘要和限流产生的告警合并消息；安全事件的合并消息、各渠道正文里的 `Device:`、`Time: ... UTC` 等标签仍为英文。
```

- [ ] **Step 6: 全量验证**

```bash
cd "$(git rev-parse --show-toplevel)"
export PATH="/c/Program Files/Go/bin:$HOME/go/bin:$PATH"
gofmt -l hub/ | tee /dev/stderr | wc -l
go vet -tags nowebui ./hub/...
go build -tags nowebui ./...
go test -tags nowebui ./... -count=1
MSYS_NO_PATHCONV=1 docker run --rm -v "$(pwd -W):/src:ro" -v ovp-gomod:/go/pkg/mod -v ovp-gocache:/root/.cache/go-build -w /src -e GOFLAGS=-buildvcs=false golang:1.26 go test -race -tags nowebui ./hub/notify/ ./hub/alert/ ./hub/store/ ./hub/cmd/...
pnpm --dir web run check:api && pnpm --dir web run test && pnpm --dir web run typecheck && pnpm --dir web run build
cd mobile && EXPO_NO_TELEMETRY=1 pnpm check:api && EXPO_NO_TELEMETRY=1 pnpm typecheck && EXPO_NO_TELEMETRY=1 pnpm lint && EXPO_NO_TELEMETRY=1 pnpm test && cd ..
pnpm --dir site run check && pnpm --dir site run test
pnpm --dir site run zh-tw:check
```

Expected: `gofmt -l` 输出 0 行；其余全部通过、没有 `FAIL` 或 `DATA RACE`。

- [ ] **Step 7: 提交**

```bash
git commit -m "docs: document per-channel alert digests" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>" \
  --only -- site/guide/alerts.md site/zh/guide/alerts.md site/scripts/check-docs.mjs docs/superpowers/specs/2026-12-17-phase-6-alerting-polish-spec.md
```

---

## 规格澄清

写本计划时对照实际代码发现的规格空白或与代码不符之处，以及本计划的处理（Task 8 Step 5 把它们写进规格附录 A）：

1. **摘要失败的审计与「现有的限流摘要」不一致。** 规格 3.2：「全部失败时写审计日志，与现有的限流摘要一致」。实际上限流合并消息经 `sendDigest` → `finish(nil, ...)`，`del == nil` 时只记日志、不写审计。本计划给摘要一个没有备用渠道的 delivery，失败时写 `notify.failed`，限流合并消息不变。
2. **「触发」或「恢复」之外的事件。** 规格只给了两个词；`repeat`、`escalated` 按「触发」显示。
3. **设备列重复。** 指标告警的标题已是 `规则名: 设备名`（`hub/alert/eval.go` 的 `metricTitle`），按规格再列设备会重复；本计划照规格保留。
4. **正常退出。** 现有 `Dispatcher` 只有 `Close`（丢弃一切），`serve` 用 `defer disp.Close()`。本计划新增 `Shutdown(ctx)`，上限 15 秒、每份摘要一次尝试；规格没说限流中的合并消息与等待中的报告在退出时怎么办，本计划维持丢弃。
5. **服务端时区与面板链接。** hub 没有时区设置，「服务端时区」取进程的 `time.Local`；`notify` 包原来不知道 `OVP_PUBLIC_URL`，新增 `SetPublicURL` 在 `serve` 装配。
6. **`PUT` 省略 `digest_sec`。** 规格没说；本计划保留原值，创建时省略为 0。
7. **语言范围。** 规格只提摘要与告警的限流合并消息；安全事件的合并消息和各渠道正文中的英文标签（`Device:`、`Time: … UTC`）不在范围内，保持英文。
8. **客户端范围。** 手机端不编辑渠道，只重新生成 TS 客户端，并让推送数据解析识别 `digest`（摘要推送没有告警 id，已有逻辑打开告警列表）。网页语言包除 en、zh-CN 外还有 ja（同步加键）与生成的 zh-TW；官网 zh-TW 页面由脚本生成且不入库，日语站点没有告警页。
9. **渠道被删时的待发摘要。** 到期时 `sendOnce` 返回「channel no longer exists」（永久失败），按第 1 条写一条 `notify.failed` 审计。规格没提，本计划不另作处理。

## Self-Review

1. **规格覆盖。** 3.1 列与取值（Task 1 迁移 CHECK、Task 5 接口 400）、不放进加密配置（Task 1 普通列）、读写带 `digest_sec` 与 OpenAPI 和两份 TS 客户端（Task 5）、权限同修改渠道（Task 5 `checkRoles`）、网页下拉框「关闭 / 1 / 5 / 15 / 30 分钟」与说明（Task 7）。3.2 折叠范围与计时（Task 3 `digestible`/`fold`）、critical 及其恢复与升级、`security`/`report`/`test` 不进摘要（Task 3 测试 1）、标题/正文/20 条/「另有 K 条」/最严重级别/面板链接（Task 2、3）、`install.locale`（Task 2 `langOf`、Task 3 中文测试）、`app` 渠道一条推送与按用户语言的通用文字（Task 2 `TestAppPushOfDigest`）、新事件 `digest` 与 `[摘要]`/`[DIGEST]`、按 `fired` 样式（Task 2）、沿用重试与失败审计不转发（Task 3 失败测试）、一条摘要占一次额度（Task 3 `TestDigestTakesOneSlotAndWaitsForRoom`）、限流合并消息列标题并按服务端语言（Task 2、3）、正常退出发出与异常退出丢失写进文档（Task 4、8）、修改或关闭后按原计时（Task 3）。验收 5：worker 单元测试（Task 3）与服务端端到端测试（Task 6）。文档（Task 8）。
2. **占位扫描。** 没有 TBD/TODO；每个改代码的步骤都给了完整代码或精确的替换前后文本；唯一由执行时决定的是附录 A 的决定编号，Task 8 Step 5 给了确定规则。
3. **类型一致性。** `store.Channel.DigestSec int`（Task 1）← `time.Duration(c.DigestSec) * time.Second`（Task 3 `Send`）、`*in.DigestSec`（Task 5）、`DigestSec: 300`（Task 6）；`openDigest{period}`、`add`、`buildDigest(p, lang, loc, publicURL)`（Task 2）← `takeDigest`（Task 3）；`flushReq`/`flushc`/`flush`（Task 3）← `Shutdown`（Task 4）；`newDigestEnv`/`addDigestChannel`/`folded`（Task 3）← Task 4 测试；`SetPublicURL`（Task 3）← `serve.go`（Task 4）、Task 6；`notify.ValidDigestSec`（Task 2）← Task 5；`Schemas['Channel']['digest_sec']`（Task 5 生成）← `DigestSec`（Task 7）；i18n 键 `channels.digestOff`、`channels.digestPeriod.m*`（Task 7 Step 4）← `digestLabelKey`（Task 7 Step 3）与 `dynamic-keys.test.ts`。
