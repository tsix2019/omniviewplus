# 服务端认证、接口与实时通道 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 在计划 3 的存储与接入之上，给 `ovp-hub` 加上登录与权限（密码、会话、TOTP、API 令牌、登录限流）、`/api/v1` 下除告警与更新之外的全部 REST 接口、SSE 实时通道、内嵌网页面板的静态服务，以及 `ovp-hub user` 救援命令；同时建立 `proto/openapi.yaml`，用它对每条路由做契约测试，并提供后续计划共用的路由测试装配包 `hub/hubtest`。

**Architecture:** `hub/auth` 只管身份（哈希、TOTP、会话、令牌、限流），不认识 HTTP 路由；`hub/stream` 是进程内发布订阅加一个把接入回调翻译成事件的桥（`Bridge`）和一个 SSE 写出器；`hub/api` 用标准库 `net/http` 的方法模式路由，所有路由都经过同一个包装函数完成「初始化闸门 → 认证 → 角色 → 只读令牌 → CSRF → 强制改密 → 处理器 → 审计 → 统一错误输出」。每个 `handlers_*.go` 在 `init()` 里把自己的注册函数追加到包级切片，所以后面的任务不需要回头改 `server.go`。测试环境 `testenv_test.go` 让每一个经过它发出的请求自动对照 `proto/openapi.yaml` 校验响应，并在整包测试跑完时检查「每条已注册路由至少有一个成功响应被校验过」。

**Tech Stack:** Go 1.26 标准库（`net/http`、`crypto/pbkdf2`、`crypto/hmac`、`embed`、`log/slog`）；`modernc.org/sqlite`（经计划 3 的 `hub/store`）；`github.com/getkin/kin-openapi` v0.154.0（仅测试）。

## Global Constraints

以下取自规格第 2 节，对本计划每个任务都有效：

- Go 模块 `github.com/tsix2019/omniviewplus`，仓库根目录单一模块；Go 1.26；`CGO_ENABLED=0`。
- 代码标识符、注释、提交信息、日志用英文；提交信息用约定式提交（`feat:`、`fix:`、`test:`、`docs:` …）。
- 环境变量前缀 `OVP_`；默认端口 4399；联系邮箱只在 `proto/meta/meta.go` 定义一次，别处引用 `meta.ContactEmail`。
- 源文件不加许可证头。
- Go 依赖白名单：`github.com/coder/websocket`、`github.com/shirou/gopsutil/v4`、`modernc.org/sqlite`、`google.golang.org/protobuf`、`gopkg.in/yaml.v3`、`golang.org/x/sys`、`github.com/getkin/kin-openapi`（仅测试）。本计划**只新增** `kin-openapi`（Task 9）。它只允许出现在 `_test.go` 和测试装配包 `hub/hubtest`（Task 20）里；`hub/hubtest` 是普通包，但只允许被 `_test.go` 导入，所以 `kin-openapi` 不会被链接进 `ovp-hub`（Task 20 有测试守护这一点）。TOTP 自行实现，不引入依赖。
- 所有带时间的逻辑通过 `internal/clock` 注入时钟；测试不使用固定时长的 `sleep`（本计划的测试用假时钟推进时间，等待协程时用带上限的让出循环或通道）。
- 规格第 19 节（含 19.1、19.2）列出的名字和类型不得改动。本计划在它之外新增的导出接口列在文末「规格澄清」第 1 条。

## 前置条件

本计划假定计划 1 和计划 3 已经完成并合入：

| 来自 | 本计划用到的东西 |
|---|---|
| 计划 1 | `proto/meta`、`proto/metrics`、`proto/validate`、`proto/ovp/v1`（生成代码与 `consts.go`）、`internal/clock`（含 `Fake`）、`internal/semver`；根目录 `.gitignore` 已忽略 `hub/webui/dist/` |
| 计划 3 | `hub/config`、`hub/secret`、`hub/store`（8.3 的全部表已由迁移建好，外加「删除 `series`/`probes` 行时清掉其样本/探测结果」的两个触发器）、`hub/ingest`、`hub/maintenance`、`hub/cmd/ovp-hub`（`main.go`、`serve.go`、`admin.go`，带 `// cmd:extend`、`// app:fields`、`// wire:bus`、`// wire:api` 标记） |

每个任务的 **Interfaces → Consumes** 把它用到的上述接口连同签名原样列出，实现者不需要去翻别的计划。开始之前先确认基线是绿的：

```bash
go build ./... 2>&1 | head -5      # 若只报 hub/webui 相关错误可以忽略：该包由本计划 Task 18 建立
go test ./hub/store/ ./hub/ingest/ ./hub/config/ ./hub/secret/ ./hub/maintenance/
```

Expected: 五个包都是 `ok`。

## 文件结构

| 文件 | 职责 | 任务 |
|---|---|---|
| `hub/store/users.go` | `users` 表访问；`ErrConflict`；`DeleteSetting` | 1 |
| `hub/store/sessions.go` | `sessions` 表访问 | 1 |
| `hub/store/apitokens.go` | `api_tokens` 表访问 | 1 |
| `hub/store/audit.go` | `audit_log` 追加与倒序翻页 | 2 |
| `hub/store/enroll_admin.go` | `enroll_tokens` 的管理（建、列、删；消耗由计划 3 的 `EnrollDevice` 负责） | 2 |
| `hub/store/devices_admin.go` | 设备改名/分组/备注、换令牌、删除、读清单、各设备触发中的告警数 | 2 |
| `hub/store/probes_admin.go` | 探测定义的增删改查与探测历史 | 2 |
| `hub/auth/password.go` | PBKDF2-SHA256 哈希与校验、密码长度规则 | 3 |
| `hub/auth/totp.go` | RFC 6238 TOTP、恢复码 | 3 |
| `hub/auth/principal.go` | `Role`、`Principal`、请求上下文 | 4 |
| `hub/auth/limiter.go` | 登录失败计数与锁定 | 4 |
| `hub/auth/service.go` | 会话、API 令牌、登录流程、改密、TOTP 启停 | 5 |
| `hub/stream/bus.go` | 进程内发布订阅 | 6 |
| `hub/stream/bridge.go` | 主题名、事件结构、接入回调 → 事件、`device.summary` 限频、每 60 秒 `Boost` | 7 |
| `hub/stream/sse.go` | SSE 写出、保活、单用户连接上限 | 8 |
| `proto/openapi.yaml` | 接口描述（公共部分 + 本计划的路由） | 9 |
| `hub/api/respond.go` | `WriteJSON`、`Error`、`DecodeJSON`、错误输出、分页与路径参数小工具 | 10 |
| `hub/api/cfg.go` | 本包读取 `config.Config` 字段的唯一位置 | 10 |
| `hub/api/origin.go` | 客户端地址、是否 HTTPS、同源判断 | 10 |
| `hub/api/server.go` | `Server`、`Deps`、`Handle`、中间件链、Cookie、`StartSession`、`Audit` | 10 |
| `hub/api/handlers_auth.go` | 初始化向导、登录、登出 | 11 |
| `hub/api/handlers_me.go` | 当前用户、语言、改密、TOTP、API 令牌 | 11 |
| `hub/api/handlers_devices_read.go` | 总览、设备详情、序列、历史曲线、清单 | 12 |
| `hub/api/handlers_devices_write.go` | 建/改/删设备、轮换令牌、刷新清单、接入令牌 | 13 |
| `hub/api/handlers_probes.go` | 探测增删改查与历史 | 14 |
| `hub/api/handlers_users.go` | 用户管理、审计日志 | 15 |
| `hub/api/handlers_system.go` | 关于、备份、事件流 | 16 |
| `hub/webui/webui.go`、`embed_dist.go`、`embed_stub.go`、`placeholder/index.html` | 内嵌面板、`nowebui` 占位页、SPA 回退 | 18 |
| `hub/cmd/ovp-hub/user.go` | `user reset-password`、`user disable-totp` | 19 |
| `hub/cmd/ovp-hub/main.go`、`serve.go`（修改） | 登记 `user` 子命令；装配事件总线、接口服务和面板 | 19 |
| `hub/hubtest/hubtest.go` | 供其他包的测试导入的路由测试装配：真实存储 + 接口服务 + 假时钟 + 每个角色一个用户和令牌，`Do` 自动对照 `openapi.yaml` 校验响应 | 20 |

测试文件与被测文件同目录：`hub/store/accounts_test.go`、`hub/store/admin_test.go`、`hub/auth/*_test.go`、`hub/stream/*_test.go`、`proto/openapi_test.go`、`hub/api/testenv_test.go`（测试环境）、`hub/api/server_test.go`、`hub/api/handlers_*_test.go`、`hub/api/contract_test.go`、`hub/webui/webui_test.go`、`hub/cmd/ovp-hub/user_test.go`、`hub/cmd/ovp-hub/serve_api_test.go`、`hub/hubtest/hubtest_test.go`。

不在本计划内（由计划 5、7 追加到 `openapi.yaml` 并通过 `(*api.Server).Handle` 注册）：告警、规则、渠道、静默的全部路由；`POST /api/v1/devices/{id}/upgrade`；`POST /api/v1/system/update-check`；`/install.sh`、`/install.ps1`、`/dl/`。`GET /healthz` 与 `GET /ws/agent` 已由计划 3 挂在根路由上，本计划只在 `openapi.yaml` 里描述 `/healthz`。

## 贯穿全计划的约定

- **时间**：库里和接口里的时间一律是 Unix 毫秒。`hub/store` 里本计划新增的方法都由调用方传入 `nowMS`，自己不读时钟。
- **存储写入**：新增的写方法只通过 `s.Write(ctx, func(tx *sql.Tx) error)`；读方法只通过 `s.Reader()`。不要在 `Write` 的回调里再用 `s.Reader()` 或再调 `s.Write`（前者读不到本事务的修改，后者会死锁）。
- **令牌与会话的存储**：库里只存哈希。设备、接入、API 令牌用 `ingest.NewToken` / `ingest.HashToken`；会话标识是 32 字节随机数的 base64url，哈希为其 SHA-256 十六进制。
- **错误码**：接口错误统一为 `{"error":{"code","message"}}`。本计划用到的 `code`：`bad_request`、`unauthorized`、`forbidden`、`read_only_token`、`csrf_failed`、`password_change_required`、`session_required`、`setup_required`、`already_initialized`、`invalid_credentials`、`totp_required`、`invalid_totp`、`locked`、`invalid_password`、`totp_already_enabled`、`totp_not_started`、`not_found`、`conflict`、`last_admin`、`cannot_delete_self`、`too_many_streams`、`too_large`、`unsupported_media_type`、`internal`。
- **审计**：凡是成功的状态变更请求都会留下一条审计记录。处理器自己调用 `s.Audit(r, action, target, detail)` 写出有意义的动作名（如 `device.create`）；没调用时包装函数兜底写一条 `http.<method>`。`detail` 里不得出现任何密钥、令牌或密码。
- **测试里的密码哈希**：生产强度（60 万次迭代）单次约 0.3 秒。测试通过 `auth.HashPasswordCost` 或 `auth.Service.HashCost = 1000` 降低强度；只有专门验证生产强度的用例使用默认值。
- **构建标签**：`hub/webui` 和导入它的 `hub/cmd/ovp-hub` 在没有前端产物时要带 `-tags nowebui` 才能编译；其余包不需要。计划里的命令已经写好标签。
- **提交**：每个任务最后一步提交一次；`git add` 只列本任务的文件。

---

### Task 1: 存储：用户、会话、API 令牌

给 `users`、`sessions`、`api_tokens` 三张表加访问方法（表已由计划 3 的迁移建好，本任务不改表结构）。这些方法是 `hub/auth`（Task 5）和 `hub/api`（Task 10 起）的地基。

**Files:**
- Create: `hub/store/users.go`
- Create: `hub/store/sessions.go`
- Create: `hub/store/apitokens.go`
- Test: `hub/store/accounts_test.go`

**Interfaces:**
- Consumes（本任务用到的已有接口，签名与文档注释原样列出）:

  `internal/clock`（计划 1）

  ```go
  // Fake is a manually driven Clock for tests. Time only moves when Advance is
  // called. It is safe for concurrent use.
  type Fake struct { /* … */ }
  // NewFake returns a Fake whose current time is start.
  func NewFake(start time.Time) *Fake
  ```

  `hub/store`（计划 3）

  ```go
  type Store struct { /* … */ }
  var (
  	ErrNotFound = errors.New("store: not found")
  	ErrClosed   = errors.New("store: closed")
  )
  // Open opens (creating and migrating if necessary) the database at path.
  func Open(ctx context.Context, path string, clk clock.Clock) (*Store, error)
  // Close flushes buffered rows, stops the writer and closes the database.
  func (s *Store) Close() error
  // Reader returns the read-only connection pool.
  func (s *Store) Reader() *sql.DB
  // Write runs fn in a transaction on the writer goroutine. fn must not call
  // Write (or any Store method that writes) itself.
  func (s *Store) Write(ctx context.Context, fn func(tx *sql.Tx) error) error
  func (s *Store) GetSetting(ctx context.Context, key string) (string, bool, error)
  func (s *Store) SetSetting(ctx context.Context, key, value string) error
  ```

- Produces（后续任务依赖的名字与类型；实现见各步骤的完整代码）:

  `hub/store/users.go`

  ```go
  var ErrConflict = errors.New("store: conflict")
  type User struct {
  	ID                 int64
  	Username           string
  	PasswordHash       string
  	Role               string // admin | operator | viewer
  	TOTPSecretEnc      []byte // nil when two-step verification is off
  	MustChangePassword bool
  	Disabled           bool
  	Locale             string
  	CreatedAt          int64 // Unix milliseconds
  }
  func conflictErr(err error) error
  func affectedOrNotFound(res sql.Result, err error) error
  func (s *Store) CountUsers(ctx context.Context) (int, error)
  func (s *Store) CountActiveAdmins(ctx context.Context) (int, error)
  func (s *Store) CreateUser(ctx context.Context, username, passwordHash, role string, mustChange bool, nowMS int64) (int64, error)
  func (s *Store) CreateFirstAdmin(ctx context.Context, username, passwordHash, locale string, nowMS int64) (int64, error)
  func (s *Store) UserByID(ctx context.Context, id int64) (*User, error)
  func (s *Store) UserByName(ctx context.Context, username string) (*User, error)
  func (s *Store) ListUsers(ctx context.Context) ([]User, error)
  func (s *Store) SetUserPassword(ctx context.Context, id int64, passwordHash string, mustChange bool) error
  func (s *Store) SetUserTOTP(ctx context.Context, id int64, secretEnc []byte) error
  func (s *Store) SetUserLocale(ctx context.Context, id int64, locale string) error
  func (s *Store) UpdateUserAdmin(ctx context.Context, id int64, role *string, disabled *bool) error
  func (s *Store) DeleteUser(ctx context.Context, id int64) error
  func (s *Store) DeleteSetting(ctx context.Context, key string) error
  ```

  `hub/store/sessions.go`

  ```go
  type Session struct {
  	IDHash    string
  	UserID    int64
  	CreatedAt int64
  	ExpiresAt int64
  	IP        string
  	UserAgent string
  }
  func (s *Store) CreateSession(ctx context.Context, se Session) error
  func (s *Store) SessionByHash(ctx context.Context, idHash string) (*Session, error)
  func (s *Store) ExtendSession(ctx context.Context, idHash string, expiresAt int64) error
  func (s *Store) DeleteSession(ctx context.Context, idHash string) error
  func (s *Store) DeleteUserSessions(ctx context.Context, userID int64, exceptHash string) error
  func (s *Store) DeleteExpiredSessions(ctx context.Context, nowMS int64) error
  ```

  `hub/store/apitokens.go`

  ```go
  type APIToken struct {
  	ID         int64
  	UserID     int64
  	Name       string
  	Scope      string // read | write
  	ExpiresAt  *int64 // nil never expires
  	LastUsedAt *int64
  	CreatedAt  int64
  }
  func (s *Store) CreateAPIToken(ctx context.Context, userID int64, name, tokenHash, scope string, expiresAt *int64, nowMS int64) (int64, error)
  func (s *Store) ListAPITokens(ctx context.Context, userID int64) ([]APIToken, error)
  func (s *Store) APITokenByHash(ctx context.Context, tokenHash string) (*APIToken, error)
  func (s *Store) TouchAPIToken(ctx context.Context, id int64, nowMS int64) error
  func (s *Store) DeleteAPIToken(ctx context.Context, userID, id int64) error
  ```

  `hub/store/accounts_test.go`

  ```go
  func openP4Store(t *testing.T) (*Store, *clock.Fake)
  ```

**行为要点**

- 唯一约束冲突（用户名重复、令牌哈希重复）统一返回 `ErrConflict`；按主键更新或删除时没有命中行返回计划 3 的 `ErrNotFound`。
- `CreateFirstAdmin` 在同一个写事务里检查「`users` 为空」再插入，表非空时返回 `ErrConflict`。初始化向导的并发安全靠它，不靠接口层先查后写。
- `UserByName` 按原样精确匹配（区分大小写），与 `username` 列的唯一约束一致；接口层（Task 11、15）在建用户时只允许 `[A-Za-z0-9_.-]`。
- `SetUserPassword` 只改哈希和 `must_change_password`；让旧会话失效是调用方（`auth.Service`）的事，这样「改密但保留当前会话」和「重置并踢掉全部会话」可以共用它。
- `DeleteUserSessions(ctx, userID, exceptHash)`：`exceptHash` 为空串表示全部删除。
- `ListAPITokens` 不返回哈希；`APITokenByHash` 只用于认证。
- `DeleteSetting` 放在这里是因为 TOTP 恢复码存在 `settings` 表的 `totp_recovery:<user_id>` 键下，关闭 TOTP 时要删掉它，而计划 3 只提供了 `GetSetting`/`SetSetting`。
- 测试辅助 `openP4Store` 故意不复用计划 3 的 `openTest`：它把时钟起点固定在本计划各测试约定的时间上，名字带 `P4` 是为了不和计划 3、5、7 在同一个包里的测试辅助函数重名。

- [ ] **Step 1: 写失败的测试**

创建 `hub/store/accounts_test.go`：

```go
package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// openP4Store opens a fresh database in a temp dir with a fake clock.
func openP4Store(t *testing.T) (*Store, *clock.Fake) {
	t.Helper()
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))
	st, err := Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st, clk
}

func TestUsersLifecycle(t *testing.T) {
	st, _ := openP4Store(t)
	ctx := context.Background()

	if n, err := st.CountUsers(ctx); err != nil || n != 0 {
		t.Fatalf("CountUsers = %d, %v; want 0", n, err)
	}
	id, err := st.CreateFirstAdmin(ctx, "root", "hash1", "zh-CN", 1000)
	if err != nil {
		t.Fatalf("CreateFirstAdmin: %v", err)
	}
	if _, err := st.CreateFirstAdmin(ctx, "root2", "hash", "", 1000); !errors.Is(err, ErrConflict) {
		t.Fatalf("second CreateFirstAdmin err = %v; want ErrConflict", err)
	}
	if _, err := st.CreateUser(ctx, "root", "h", "viewer", false, 1000); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate username err = %v; want ErrConflict", err)
	}
	vid, err := st.CreateUser(ctx, "eve", "hash2", "viewer", true, 2000)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	u, err := st.UserByName(ctx, "root")
	if err != nil || u.ID != id || u.Role != "admin" || u.Locale != "zh-CN" || u.CreatedAt != 1000 || u.TOTPSecretEnc != nil {
		t.Fatalf("UserByName = %+v, %v", u, err)
	}
	v, err := st.UserByID(ctx, vid)
	if err != nil || !v.MustChangePassword || v.Disabled {
		t.Fatalf("UserByID = %+v, %v", v, err)
	}
	if _, err := st.UserByID(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing user err = %v; want ErrNotFound", err)
	}

	if err := st.SetUserPassword(ctx, vid, "hash3", false); err != nil {
		t.Fatal(err)
	}
	if err := st.SetUserTOTP(ctx, vid, []byte{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetUserLocale(ctx, vid, "en"); err != nil {
		t.Fatal(err)
	}
	role, disabled := "operator", true
	if err := st.UpdateUserAdmin(ctx, vid, &role, &disabled); err != nil {
		t.Fatal(err)
	}
	v, _ = st.UserByID(ctx, vid)
	if v.PasswordHash != "hash3" || v.MustChangePassword || string(v.TOTPSecretEnc) != "\x01\x02\x03" ||
		v.Locale != "en" || v.Role != "operator" || !v.Disabled {
		t.Fatalf("after updates: %+v", v)
	}
	if err := st.SetUserTOTP(ctx, vid, nil); err != nil {
		t.Fatal(err)
	}
	if v, _ = st.UserByID(ctx, vid); v.TOTPSecretEnc != nil {
		t.Fatalf("TOTP secret not cleared: %v", v.TOTPSecretEnc)
	}
	if err := st.UpdateUserAdmin(ctx, vid, nil, nil); err != nil {
		t.Fatal(err)
	}
	if v, _ = st.UserByID(ctx, vid); v.Role != "operator" || !v.Disabled {
		t.Fatalf("nil fields must be left untouched: %+v", v)
	}

	if n, _ := st.CountActiveAdmins(ctx); n != 1 {
		t.Fatalf("CountActiveAdmins = %d; want 1", n)
	}
	list, err := st.ListUsers(ctx)
	if err != nil || len(list) != 2 || list[0].Username != "root" || list[1].Username != "eve" {
		t.Fatalf("ListUsers = %+v, %v", list, err)
	}
	if err := st.DeleteUser(ctx, vid); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteUser(ctx, vid); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete err = %v; want ErrNotFound", err)
	}
	if err := st.SetUserLocale(ctx, vid, "en"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update of missing user err = %v; want ErrNotFound", err)
	}
}

func TestSessionsLifecycle(t *testing.T) {
	st, _ := openP4Store(t)
	ctx := context.Background()
	uid, _ := st.CreateFirstAdmin(ctx, "root", "h", "", 1)

	for _, h := range []string{"a", "b", "c"} {
		if err := st.CreateSession(ctx, Session{IDHash: h, UserID: uid, CreatedAt: 10, ExpiresAt: 100, IP: "1.2.3.4", UserAgent: "ua"}); err != nil {
			t.Fatal(err)
		}
	}
	se, err := st.SessionByHash(ctx, "a")
	if err != nil || se.UserID != uid || se.ExpiresAt != 100 || se.IP != "1.2.3.4" || se.UserAgent != "ua" || se.CreatedAt != 10 {
		t.Fatalf("SessionByHash = %+v, %v", se, err)
	}
	if err := st.ExtendSession(ctx, "a", 500); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteExpiredSessions(ctx, 100); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SessionByHash(ctx, "b"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired session still present: %v", err)
	}
	if se, _ = st.SessionByHash(ctx, "a"); se == nil || se.ExpiresAt != 500 {
		t.Fatalf("extended session = %+v", se)
	}

	st.CreateSession(ctx, Session{IDHash: "d", UserID: uid, CreatedAt: 10, ExpiresAt: 900})
	if err := st.DeleteUserSessions(ctx, uid, "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SessionByHash(ctx, "d"); !errors.Is(err, ErrNotFound) {
		t.Fatal("DeleteUserSessions kept another session")
	}
	if _, err := st.SessionByHash(ctx, "a"); err != nil {
		t.Fatal("DeleteUserSessions removed the excepted session")
	}
	if err := st.DeleteSession(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteSession(ctx, "a"); err != nil {
		t.Fatalf("deleting a missing session must not fail: %v", err)
	}

	// Sessions disappear with their user.
	st.CreateSession(ctx, Session{IDHash: "z", UserID: uid, CreatedAt: 10, ExpiresAt: 900})
	st.DeleteUser(ctx, uid)
	if _, err := st.SessionByHash(ctx, "z"); !errors.Is(err, ErrNotFound) {
		t.Fatal("session survived user deletion")
	}
}

func TestAPITokensLifecycle(t *testing.T) {
	st, _ := openP4Store(t)
	ctx := context.Background()
	uid, _ := st.CreateFirstAdmin(ctx, "root", "h", "", 1)
	other, _ := st.CreateUser(ctx, "bob", "h", "viewer", false, 1)

	exp := int64(5000)
	id1, err := st.CreateAPIToken(ctx, uid, "ci", "hash-1", "read", &exp, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAPIToken(ctx, uid, "dup", "hash-1", "read", nil, 100); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate hash err = %v; want ErrConflict", err)
	}
	id2, _ := st.CreateAPIToken(ctx, uid, "bot", "hash-2", "write", nil, 200)

	tok, err := st.APITokenByHash(ctx, "hash-1")
	if err != nil || tok.ID != id1 || tok.Scope != "read" || tok.ExpiresAt == nil || *tok.ExpiresAt != 5000 || tok.LastUsedAt != nil {
		t.Fatalf("APITokenByHash = %+v, %v", tok, err)
	}
	if err := st.TouchAPIToken(ctx, id1, 777); err != nil {
		t.Fatal(err)
	}
	list, err := st.ListAPITokens(ctx, uid)
	if err != nil || len(list) != 2 || list[0].LastUsedAt == nil || *list[0].LastUsedAt != 777 || list[1].ExpiresAt != nil {
		t.Fatalf("ListAPITokens = %+v, %v", list, err)
	}
	if err := st.DeleteAPIToken(ctx, other, id2); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleting another user's token err = %v; want ErrNotFound", err)
	}
	if err := st.DeleteAPIToken(ctx, uid, id2); err != nil {
		t.Fatal(err)
	}
	if _, err := st.APITokenByHash(ctx, "hash-2"); !errors.Is(err, ErrNotFound) {
		t.Fatal("token still present after delete")
	}
}

func TestDeleteSetting(t *testing.T) {
	st, _ := openP4Store(t)
	ctx := context.Background()
	if err := st.SetSetting(ctx, "k", "v"); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteSetting(ctx, "k"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := st.GetSetting(ctx, "k"); ok {
		t.Fatal("setting still present")
	}
	if err := st.DeleteSetting(ctx, "k"); err != nil {
		t.Fatalf("deleting a missing key must not fail: %v", err)
	}
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/store/`

Expected: 编译失败（被测代码还不存在），输出类似：

```
hub/store/accounts_test.go:29:18: st.CountUsers undefined (type *Store has no field or method CountUsers)
hub/store/accounts_test.go:32:16: st.CreateFirstAdmin undefined (type *Store has no field or method CreateFirstAdmin)
hub/store/accounts_test.go:36:18: st.CreateFirstAdmin undefined (type *Store has no field or method CreateFirstAdmin)
...
FAIL	github.com/tsix2019/omniviewplus/hub/store [build failed]
```

- [ ] **Step 3: 写实现**

创建 `hub/store/users.go`：

```go
package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// ErrConflict is returned when a UNIQUE constraint rejects a write.
var ErrConflict = errors.New("store: conflict")

// User is one row of the users table.
type User struct {
	ID                 int64
	Username           string
	PasswordHash       string
	Role               string // admin | operator | viewer
	TOTPSecretEnc      []byte // nil when two-step verification is off
	MustChangePassword bool
	Disabled           bool
	Locale             string
	CreatedAt          int64 // Unix milliseconds
}

const userCols = `id, username, password_hash, role, totp_secret_enc, must_change_password, disabled, locale, created_at`

type anyRow interface{ Scan(dest ...any) error }

func scanUser(row anyRow) (*User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.TOTPSecretEnc,
		&u.MustChangePassword, &u.Disabled, &u.Locale, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// conflictErr turns SQLite UNIQUE violations into ErrConflict.
func conflictErr(err error) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return ErrConflict
	}
	return err
}

// affectedOrNotFound returns ErrNotFound when an UPDATE/DELETE touched no row.
func affectedOrNotFound(res sql.Result, err error) error {
	if err != nil {
		return conflictErr(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

// CountActiveAdmins counts admins that are not disabled.
func (s *Store) CountActiveAdmins(ctx context.Context) (int, error) {
	var n int
	err := s.Reader().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM users WHERE role = 'admin' AND disabled = 0`).Scan(&n)
	return n, err
}

func (s *Store) CreateUser(ctx context.Context, username, passwordHash, role string, mustChange bool, nowMS int64) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO users (username, password_hash, role, must_change_password, created_at) VALUES (?, ?, ?, ?, ?)`,
			username, passwordHash, role, mustChange, nowMS)
		if err != nil {
			return conflictErr(err)
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// CreateFirstAdmin inserts the initial administrator only while the users
// table is empty; otherwise it returns ErrConflict. The check and the insert
// share one write transaction, so two concurrent setup requests cannot both win.
func (s *Store) CreateFirstAdmin(ctx context.Context, username, passwordHash, locale string, nowMS int64) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return ErrConflict
		}
		res, err := tx.ExecContext(ctx,
			`INSERT INTO users (username, password_hash, role, locale, created_at) VALUES (?, ?, 'admin', ?, ?)`,
			username, passwordHash, locale, nowMS)
		if err != nil {
			return conflictErr(err)
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

func (s *Store) UserByID(ctx context.Context, id int64) (*User, error) {
	return scanUser(s.Reader().QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id = ?`, id))
}

func (s *Store) UserByName(ctx context.Context, username string) (*User, error) {
	return scanUser(s.Reader().QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE username = ?`, username))
}

func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.Reader().QueryContext(ctx, `SELECT `+userCols+` FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

func (s *Store) SetUserPassword(ctx context.Context, id int64, passwordHash string, mustChange bool) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return affectedOrNotFound(tx.ExecContext(ctx,
			`UPDATE users SET password_hash = ?, must_change_password = ? WHERE id = ?`, passwordHash, mustChange, id))
	})
}

// SetUserTOTP stores the sealed TOTP secret; nil turns two-step verification off.
func (s *Store) SetUserTOTP(ctx context.Context, id int64, secretEnc []byte) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		var v any
		if secretEnc != nil {
			v = secretEnc
		}
		return affectedOrNotFound(tx.ExecContext(ctx, `UPDATE users SET totp_secret_enc = ? WHERE id = ?`, v, id))
	})
}

func (s *Store) SetUserLocale(ctx context.Context, id int64, locale string) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return affectedOrNotFound(tx.ExecContext(ctx, `UPDATE users SET locale = ? WHERE id = ?`, locale, id))
	})
}

// UpdateUserAdmin changes role and/or disabled; nil leaves a field untouched.
func (s *Store) UpdateUserAdmin(ctx context.Context, id int64, role *string, disabled *bool) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return affectedOrNotFound(tx.ExecContext(ctx,
			`UPDATE users SET role = COALESCE(?, role), disabled = COALESCE(?, disabled) WHERE id = ?`,
			role, disabled, id))
	})
}

// DeleteUser removes the user; sessions and API tokens go with it (ON DELETE CASCADE).
func (s *Store) DeleteUser(ctx context.Context, id int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return affectedOrNotFound(tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id))
	})
}

// DeleteSetting removes a settings key; a missing key is not an error.
func (s *Store) DeleteSetting(ctx context.Context, key string) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, key)
		return err
	})
}
```

创建 `hub/store/sessions.go`：

```go
package store

import (
	"context"
	"database/sql"
	"errors"
)

// Session is one row of the sessions table. Only the SHA-256 of the cookie value is stored.
type Session struct {
	IDHash    string
	UserID    int64
	CreatedAt int64
	ExpiresAt int64
	IP        string
	UserAgent string
}

func (s *Store) CreateSession(ctx context.Context, se Session) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO sessions (id_hash, user_id, created_at, expires_at, ip, user_agent) VALUES (?, ?, ?, ?, ?, ?)`,
			se.IDHash, se.UserID, se.CreatedAt, se.ExpiresAt, se.IP, se.UserAgent)
		return conflictErr(err)
	})
}

func (s *Store) SessionByHash(ctx context.Context, idHash string) (*Session, error) {
	var se Session
	err := s.Reader().QueryRowContext(ctx,
		`SELECT id_hash, user_id, created_at, expires_at, ip, user_agent FROM sessions WHERE id_hash = ?`, idHash).
		Scan(&se.IDHash, &se.UserID, &se.CreatedAt, &se.ExpiresAt, &se.IP, &se.UserAgent)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &se, nil
}

func (s *Store) ExtendSession(ctx context.Context, idHash string, expiresAt int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return affectedOrNotFound(tx.ExecContext(ctx, `UPDATE sessions SET expires_at = ? WHERE id_hash = ?`, expiresAt, idHash))
	})
}

// DeleteSession removes one session; a missing row is not an error.
func (s *Store) DeleteSession(ctx context.Context, idHash string) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE id_hash = ?`, idHash)
		return err
	})
}

// DeleteUserSessions removes every session of the user except exceptHash ("" removes all).
func (s *Store) DeleteUserSessions(ctx context.Context, userID int64, exceptHash string) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND id_hash <> ?`, userID, exceptHash)
		return err
	})
}

func (s *Store) DeleteExpiredSessions(ctx context.Context, nowMS int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, nowMS)
		return err
	})
}
```

创建 `hub/store/apitokens.go`：

```go
package store

import (
	"context"
	"database/sql"
	"errors"
)

// APIToken is one row of the api_tokens table (the hash is never read back).
type APIToken struct {
	ID         int64
	UserID     int64
	Name       string
	Scope      string // read | write
	ExpiresAt  *int64 // nil never expires
	LastUsedAt *int64
	CreatedAt  int64
}

const apiTokenCols = `id, user_id, name, scope, expires_at, last_used_at, created_at`

func scanAPIToken(row anyRow) (*APIToken, error) {
	var t APIToken
	err := row.Scan(&t.ID, &t.UserID, &t.Name, &t.Scope, &t.ExpiresAt, &t.LastUsedAt, &t.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (s *Store) CreateAPIToken(ctx context.Context, userID int64, name, tokenHash, scope string, expiresAt *int64, nowMS int64) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO api_tokens (user_id, name, token_hash, scope, expires_at, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			userID, name, tokenHash, scope, expiresAt, nowMS)
		if err != nil {
			return conflictErr(err)
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

func (s *Store) ListAPITokens(ctx context.Context, userID int64) ([]APIToken, error) {
	rows, err := s.Reader().QueryContext(ctx,
		`SELECT `+apiTokenCols+` FROM api_tokens WHERE user_id = ? ORDER BY id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []APIToken
	for rows.Next() {
		t, err := scanAPIToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

func (s *Store) APITokenByHash(ctx context.Context, tokenHash string) (*APIToken, error) {
	return scanAPIToken(s.Reader().QueryRowContext(ctx,
		`SELECT `+apiTokenCols+` FROM api_tokens WHERE token_hash = ?`, tokenHash))
}

func (s *Store) TouchAPIToken(ctx context.Context, id int64, nowMS int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, nowMS, id)
		return err
	})
}

// DeleteAPIToken removes a token owned by userID; someone else's token yields ErrNotFound.
func (s *Store) DeleteAPIToken(ctx context.Context, userID, id int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return affectedOrNotFound(tx.ExecContext(ctx, `DELETE FROM api_tokens WHERE id = ? AND user_id = ?`, id, userID))
	})
}
```

- [ ] **Step 4: 运行测试，确认通过**

Run: `go test ./hub/store/`

Expected: `ok  	github.com/tsix2019/omniviewplus/hub/store	<耗时>`，没有 `FAIL`。

Run: `go vet ./hub/store/`

Expected: 没有任何输出。

- [ ] **Step 5: 提交**

```bash
git add hub/store/accounts_test.go hub/store/users.go hub/store/sessions.go hub/store/apitokens.go
git commit -m "feat(store): add user, session and API token access"
```

---

### Task 2: 存储：审计、接入令牌、设备管理、探测管理

补齐接口层管理设备、接入令牌、探测和审计日志所需的存储方法。计划 3 已经提供了接入路径上的读写（`CreateDevice`、`EnrollDevice`、`ListProbes`、`AppendProbeResults`、`SaveInventory` …），这里只加「管理」一侧缺的部分。

**Files:**
- Create: `hub/store/audit.go`
- Create: `hub/store/enroll_admin.go`
- Create: `hub/store/devices_admin.go`
- Create: `hub/store/probes_admin.go`
- Test: `hub/store/admin_test.go`

**Interfaces:**
- Consumes（本任务用到的已有接口，签名与文档注释原样列出）:

  `hub/store`（计划 3）

  ```go
  type Store struct { /* … */ }
  var (
  	ErrNotFound = errors.New("store: not found")
  	ErrClosed   = errors.New("store: closed")
  )
  // Close flushes buffered rows, stops the writer and closes the database.
  func (s *Store) Close() error
  // Reader returns the read-only connection pool.
  func (s *Store) Reader() *sql.DB
  // Write runs fn in a transaction on the writer goroutine. fn must not call
  // Write (or any Store method that writes) itself.
  func (s *Store) Write(ctx context.Context, fn func(tx *sql.Tx) error) error
  type Device struct {
  	ID                                   int64
  	Name, Group, Note                    string
  	Fingerprint                          string
  	Hostname, OS, Arch, Platform, Kernel string
  	AgentVersion, InstallType            string
  	Unsupported                          []string
  	LastSeen                             int64 // Unix milliseconds
  	LastIP                               string
  	CreatedAt                            int64
  }
  func (s *Store) CreateDevice(ctx context.Context, name, group, tokenHash, fingerprint string) (int64, error)
  func (s *Store) DeviceByTokenHash(ctx context.Context, tokenHash string) (*Device, error)
  func (s *Store) GetDevice(ctx context.Context, id int64) (*Device, error)
  // SaveInventory stores the latest hardware or netinfo document of a device.
  func (s *Store) SaveInventory(ctx context.Context, deviceID int64, kind string, doc []byte) error
  type Probe struct {
  	ID, DeviceID            int64
  	Name, Kind, Target      string
  	IntervalSec, TimeoutSec int
  	Expect                  string
  	ExpectStatus            int
  	Severity                string
  	Enabled                 bool
  	LastOK                  *bool
  	LastCheckedAt           int64
  }
  ```

  `hub/store`（本计划 Task 1）

  ```go
  // ErrConflict is returned when a UNIQUE constraint rejects a write.
  var ErrConflict = errors.New("store: conflict")

  // conflictErr turns SQLite UNIQUE violations into ErrConflict.
  func conflictErr(err error) error

  // affectedOrNotFound returns ErrNotFound when an UPDATE/DELETE touched no row.
  func affectedOrNotFound(res sql.Result, err error) error

  // openP4Store opens a fresh database in a temp dir with a fake clock.
  func openP4Store(t *testing.T) (*Store, *clock.Fake)
  ```

- Produces（后续任务依赖的名字与类型；实现见各步骤的完整代码）:

  `hub/store/audit.go`

  ```go
  type AuditEntry struct {
  	ID       int64
  	At       int64
  	UserID   *int64 // nil for anonymous or command-line actions
  	Username string
  	IP       string
  	Action   string
  	Target   string
  	Detail   string
  }
  func (s *Store) AppendAudit(ctx context.Context, e AuditEntry) error
  func (s *Store) ListAudit(ctx context.Context, beforeID int64, limit int) ([]AuditEntry, error)
  ```

  `hub/store/enroll_admin.go`

  ```go
  type EnrollTokenRow struct {
  	ID        int64
  	Name      string
  	Group     string
  	ExpiresAt *int64 // nil never expires
  	MaxUses   int    // 0 unlimited
  	Uses      int
  	CreatedAt int64
  }
  func (s *Store) CreateEnrollToken(ctx context.Context, name, tokenHash, group string, expiresAt *int64, maxUses int, nowMS int64) (int64, error)
  func (s *Store) ListEnrollTokens(ctx context.Context) ([]EnrollTokenRow, error)
  func (s *Store) DeleteEnrollToken(ctx context.Context, id int64) error
  ```

  `hub/store/devices_admin.go`

  ```go
  func (s *Store) UpdateDeviceMeta(ctx context.Context, id int64, name, group, note *string) error
  func (s *Store) SetDeviceTokenHash(ctx context.Context, id int64, tokenHash string) error
  func (s *Store) DeleteDevice(ctx context.Context, id int64) error
  type InventoryItem struct {
  	Kind      string // hardware | netinfo
  	JSON      string
  	UpdatedAt int64
  }
  func (s *Store) GetInventory(ctx context.Context, deviceID int64) ([]InventoryItem, error)
  func (s *Store) FiringAlertCounts(ctx context.Context) (map[int64]int, error)
  ```

  `hub/store/probes_admin.go`

  ```go
  func (s *Store) GetProbe(ctx context.Context, id int64) (*Probe, error)
  func (s *Store) CreateProbe(ctx context.Context, p Probe, nowMS int64) (int64, error)
  func (s *Store) UpdateProbe(ctx context.Context, p Probe) error
  func (s *Store) DeleteProbe(ctx context.Context, id int64) error
  type ProbePoint struct {
  	TS        int64
  	OKCount   int
  	Total     int
  	LatencyMS float64
  	Detail    string
  }
  const ProbeHistoryRawMaxMS = 6 * 3600 * 1000
  func (s *Store) ProbeHistory(ctx context.Context, probeID, fromMS, toMS int64) (points []ProbePoint, resolution string, err error)
  ```

**行为要点**

- `ListAudit(ctx, beforeID, limit)` 按 `id` 倒序返回；`beforeID` 为 0 表示从最新一条开始。接口层用最后一条的 `id` 作为下一页游标。
- `AuditEntry.UserID` 为 `nil` 表示不属于任何用户的记录（登录失败、命令行操作）。
- 类型叫 `EnrollTokenRow` 而不是 `EnrollToken`，是为了避开计划 3 在同一个包里与接入登记相关的名字（`EnrollParams`、`EnrollResult`、`EnrollDevice`）。`MaxUses` 为 0 表示不限次数，`ExpiresAt` 为 `nil` 表示不过期。
- `UpdateDeviceMeta` 的三个指针参数为 `nil` 表示不改该字段；设备名重复返回 `ErrConflict`。
- `DeleteDevice` 在一个事务里先显式删除该设备的样本和探测结果再删设备行。计划 3 的触发器本来就会在级联删除 `series`/`probes` 时清掉它们，这里的显式删除是幂等的，目的是不让这条路径的正确性依赖触发器是否存在。删除之后接口层还要调用计划 3 的 `ForgetDevice` 清内存缓存（Task 13）。
- `FiringAlertCounts` 只读 `alerts` 表里 `state = 'firing'` 的行数，按设备分组；告警引擎（计划 5）上线之前它总是返回空表，总览页的计数就是 0。
- `UpdateProbe` 会把 `last_ok` 置空、`last_checked_at` 置 0：定义变了，旧结论不再成立。
- `ProbeHistory`：时间跨度不超过 6 小时（`ProbeHistoryRawMaxMS`）读 `probe_results_raw`，每个结果一个点（`Total` 为 1，`OKCount` 为 0 或 1，带 `Detail`）；更长的跨度读 `probe_results_1h`，每小时一个点。第二个返回值是 `"raw"` 或 `"1h"`。

- [ ] **Step 1: 写失败的测试**

创建 `hub/store/admin_test.go`：

```go
package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

// execP4 runs raw SQL through the writer; tests use it to seed tables this plan only reads.
func execP4(t *testing.T, st *Store, query string, args ...any) {
	t.Helper()
	err := st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(query, args...)
		return err
	})
	if err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}

func countP4(t *testing.T, st *Store, query string, args ...any) int {
	t.Helper()
	var n int
	if err := st.Reader().QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", query, err)
	}
	return n
}

func TestAuditAppendAndList(t *testing.T) {
	st, _ := openP4Store(t)
	ctx := context.Background()
	uid := int64(7)
	for i := 1; i <= 5; i++ {
		e := AuditEntry{At: int64(i * 100), Username: "root", IP: "10.0.0.1", Action: "device.create", Target: "device:1", Detail: `{"n":1}`}
		if i%2 == 1 {
			e.UserID = &uid
		}
		if err := st.AppendAudit(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	page1, err := st.ListAudit(ctx, 0, 2)
	if err != nil || len(page1) != 2 || page1[0].At != 500 || page1[1].At != 400 {
		t.Fatalf("page1 = %+v, %v", page1, err)
	}
	if page1[0].UserID == nil || *page1[0].UserID != 7 || page1[1].UserID != nil {
		t.Fatalf("user ids = %v, %v", page1[0].UserID, page1[1].UserID)
	}
	if page1[0].Detail != `{"n":1}` || page1[0].Action != "device.create" || page1[0].Target != "device:1" || page1[0].IP != "10.0.0.1" {
		t.Fatalf("entry = %+v", page1[0])
	}
	page2, _ := st.ListAudit(ctx, page1[1].ID, 10)
	if len(page2) != 3 || page2[0].At != 300 || page2[2].At != 100 {
		t.Fatalf("page2 = %+v", page2)
	}
}

func TestEnrollTokensAdmin(t *testing.T) {
	st, _ := openP4Store(t)
	ctx := context.Background()
	exp := int64(9000)
	id, err := st.CreateEnrollToken(ctx, "lab", "h1", "rack-a", &exp, 5, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateEnrollToken(ctx, "dup", "h1", "", nil, 0, 100); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate hash err = %v; want ErrConflict", err)
	}
	st.CreateEnrollToken(ctx, "open", "h2", "", nil, 0, 200)
	list, err := st.ListEnrollTokens(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("ListEnrollTokens = %+v, %v", list, err)
	}
	a, b := list[0], list[1]
	if a.ID != id || a.Name != "lab" || a.Group != "rack-a" || a.ExpiresAt == nil || *a.ExpiresAt != 9000 || a.MaxUses != 5 || a.Uses != 0 || a.CreatedAt != 100 {
		t.Fatalf("first = %+v", a)
	}
	if b.ExpiresAt != nil || b.MaxUses != 0 {
		t.Fatalf("second = %+v", b)
	}
	if err := st.DeleteEnrollToken(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteEnrollToken(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete err = %v; want ErrNotFound", err)
	}
}

func TestDeviceAdmin(t *testing.T) {
	st, _ := openP4Store(t)
	ctx := context.Background()
	id, err := st.CreateDevice(ctx, "web-1", "prod", "tok-1", "")
	if err != nil {
		t.Fatal(err)
	}
	other, _ := st.CreateDevice(ctx, "web-2", "prod", "tok-2", "")

	name, note := "web-01", "rack 3"
	if err := st.UpdateDeviceMeta(ctx, id, &name, nil, &note); err != nil {
		t.Fatal(err)
	}
	d, _ := st.GetDevice(ctx, id)
	if d.Name != "web-01" || d.Group != "prod" || d.Note != "rack 3" {
		t.Fatalf("device = %+v", d)
	}
	if err := st.UpdateDeviceMeta(ctx, 999, &name, nil, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing device err = %v; want ErrNotFound", err)
	}

	if err := st.SetDeviceTokenHash(ctx, id, "tok-new"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DeviceByTokenHash(ctx, "tok-1"); !errors.Is(err, ErrNotFound) {
		t.Fatal("old token hash still resolves")
	}
	if got, err := st.DeviceByTokenHash(ctx, "tok-new"); err != nil || got.ID != id {
		t.Fatalf("new token hash = %+v, %v", got, err)
	}

	if err := st.SaveInventory(ctx, id, "hardware", []byte(`{"cpu":{"cores":4}}`)); err != nil {
		t.Fatal(err)
	}
	inv, err := st.GetInventory(ctx, id)
	if err != nil || len(inv) != 1 || inv[0].Kind != "hardware" || inv[0].JSON != `{"cpu":{"cores":4}}` || inv[0].UpdatedAt == 0 {
		t.Fatalf("inventory = %+v, %v", inv, err)
	}

	execP4(t, st, `INSERT INTO alerts (device_id, key, kind, severity, title, detail, fired_at) VALUES (?, 'k1', 'offline', 'critical', 't', 'd', 1)`, id)
	execP4(t, st, `INSERT INTO alerts (device_id, key, kind, severity, title, detail, fired_at, resolved_at) VALUES (?, 'k2', 'metric', 'warning', 't', 'd', 1, 2)`, id)
	counts, err := st.FiringAlertCounts(ctx)
	if err != nil || counts[id] != 1 || counts[other] != 0 {
		t.Fatalf("FiringAlertCounts = %v, %v", counts, err)
	}

	// Seed rows in every table that has no foreign key to devices.
	for _, dev := range []int64{id, other} {
		execP4(t, st, `INSERT INTO series (id, device_id, metric) VALUES (?, ?, 'cpu.usage')`, dev*10, dev)
		execP4(t, st, `INSERT INTO samples_raw (series_id, ts, value) VALUES (?, 1, 1)`, dev*10)
		execP4(t, st, `INSERT INTO samples_1m (series_id, ts, avg, max, n) VALUES (?, 1, 1, 1, 1)`, dev*10)
		execP4(t, st, `INSERT INTO samples_1h (series_id, ts, avg, max, n) VALUES (?, 1, 1, 1, 1)`, dev*10)
		execP4(t, st, `INSERT INTO probes (id, device_id, name, kind, target, created_at) VALUES (?, ?, 'p', 'tcp', 'h:1', 1)`, dev*10, dev)
		execP4(t, st, `INSERT INTO probe_results_raw (probe_id, ts, ok, latency_ms, detail) VALUES (?, 1, 1, 1, '')`, dev*10)
		execP4(t, st, `INSERT INTO probe_results_1h (probe_id, ts, ok_count, total, avg_latency_ms) VALUES (?, 1, 1, 1, 1)`, dev*10)
	}
	if err := st.DeleteDevice(ctx, id); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"devices", "series", "samples_raw", "samples_1m", "samples_1h", "probes", "probe_results_raw", "probe_results_1h"} {
		if n := countP4(t, st, `SELECT COUNT(*) FROM `+table); n != 1 {
			t.Errorf("%s has %d rows after delete; want 1 (the other device's)", table, n)
		}
	}
	for _, table := range []string{"device_inventory", "alerts"} {
		if n := countP4(t, st, `SELECT COUNT(*) FROM `+table); n != 0 {
			t.Errorf("%s has %d rows after delete; want 0", table, n)
		}
	}
	if err := st.DeleteDevice(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete err = %v; want ErrNotFound", err)
	}
}

func TestProbesAdmin(t *testing.T) {
	st, _ := openP4Store(t)
	ctx := context.Background()
	dev, _ := st.CreateDevice(ctx, "web-1", "", "tok-1", "")

	id, err := st.CreateProbe(ctx, Probe{DeviceID: dev, Name: "site", Kind: "http", Target: "https://example.com",
		IntervalSec: 30, TimeoutSec: 5, Expect: "ok", ExpectStatus: 200, Severity: "critical", Enabled: true}, 100)
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.GetProbe(ctx, id)
	if err != nil || p.DeviceID != dev || p.Name != "site" || p.Kind != "http" || p.Target != "https://example.com" ||
		p.IntervalSec != 30 || p.TimeoutSec != 5 || p.Expect != "ok" || p.ExpectStatus != 200 ||
		p.Severity != "critical" || !p.Enabled || p.LastOK != nil || p.LastCheckedAt != 0 {
		t.Fatalf("GetProbe = %+v, %v", p, err)
	}
	if _, err := st.GetProbe(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing probe err = %v; want ErrNotFound", err)
	}

	execP4(t, st, `UPDATE probes SET last_ok = 1, last_checked_at = 50 WHERE id = ?`, id)
	p.Name, p.Kind, p.Target, p.Enabled = "db", "tcp", "10.0.0.5:5432", false
	if err := st.UpdateProbe(ctx, *p); err != nil {
		t.Fatal(err)
	}
	p, _ = st.GetProbe(ctx, id)
	if p.Name != "db" || p.Kind != "tcp" || p.Target != "10.0.0.5:5432" || p.Enabled || p.LastOK != nil || p.LastCheckedAt != 0 {
		t.Fatalf("after update = %+v", p)
	}
	if err := st.UpdateProbe(ctx, Probe{ID: 999, Name: "x", Kind: "tcp", Target: "h:1", IntervalSec: 60, TimeoutSec: 10, Severity: "info"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update of missing probe err = %v; want ErrNotFound", err)
	}

	const hour = int64(3600_000)
	execP4(t, st, `INSERT INTO probe_results_raw (probe_id, ts, ok, latency_ms, detail) VALUES (?, ?, 1, 12, ''), (?, ?, 0, 0, 'connection refused')`,
		id, 10*hour+1000, id, 10*hour+2000)
	execP4(t, st, `INSERT INTO probe_results_1h (probe_id, ts, ok_count, total, avg_latency_ms) VALUES (?, ?, 58, 60, 14.5)`, id, 9*hour)

	pts, res, err := st.ProbeHistory(ctx, id, 10*hour, 11*hour)
	if err != nil || res != "raw" || len(pts) != 2 {
		t.Fatalf("raw history = %+v, %q, %v", pts, res, err)
	}
	if pts[0] != (ProbePoint{TS: 10*hour + 1000, OKCount: 1, Total: 1, LatencyMS: 12}) ||
		pts[1] != (ProbePoint{TS: 10*hour + 2000, OKCount: 0, Total: 1, LatencyMS: 0, Detail: "connection refused"}) {
		t.Fatalf("raw points = %+v", pts)
	}
	pts, res, err = st.ProbeHistory(ctx, id, 0, 11*hour)
	if err != nil || res != "1h" || len(pts) != 1 || pts[0] != (ProbePoint{TS: 9 * hour, OKCount: 58, Total: 60, LatencyMS: 14.5}) {
		t.Fatalf("hourly history = %+v, %q, %v", pts, res, err)
	}

	if err := st.DeleteProbe(ctx, id); err != nil {
		t.Fatal(err)
	}
	if n := countP4(t, st, `SELECT (SELECT COUNT(*) FROM probe_results_raw) + (SELECT COUNT(*) FROM probe_results_1h)`); n != 0 {
		t.Fatalf("%d probe results left after delete", n)
	}
	if err := st.DeleteProbe(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete err = %v; want ErrNotFound", err)
	}
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/store/`

Expected: 编译失败（被测代码还不存在），输出类似：

```
hub/store/admin_test.go:36:8: undefined: AuditEntry
hub/store/admin_test.go:40:16: st.AppendAudit undefined (type *Store has no field or method AppendAudit)
hub/store/admin_test.go:44:19: st.ListAudit undefined (type *Store has no field or method ListAudit)
...
FAIL	github.com/tsix2019/omniviewplus/hub/store [build failed]
```

- [ ] **Step 3: 写实现**

创建 `hub/store/audit.go`：

```go
package store

import (
	"context"
	"database/sql"
)

// AuditEntry is one row of the audit_log table. Detail is a JSON object without secrets.
type AuditEntry struct {
	ID       int64
	At       int64
	UserID   *int64 // nil for anonymous or command-line actions
	Username string
	IP       string
	Action   string
	Target   string
	Detail   string
}

func (s *Store) AppendAudit(ctx context.Context, e AuditEntry) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO audit_log (at, user_id, username, ip, action, target, detail) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			e.At, e.UserID, e.Username, e.IP, e.Action, e.Target, e.Detail)
		return err
	})
}

// ListAudit returns entries newest first. beforeID = 0 starts at the newest
// entry; otherwise only entries with id < beforeID are returned.
func (s *Store) ListAudit(ctx context.Context, beforeID int64, limit int) ([]AuditEntry, error) {
	rows, err := s.Reader().QueryContext(ctx,
		`SELECT id, at, user_id, username, ip, action, target, detail FROM audit_log
		 WHERE (? = 0 OR id < ?) ORDER BY id DESC LIMIT ?`, beforeID, beforeID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditEntry
	for rows.Next() {
		var e AuditEntry
		if err := rows.Scan(&e.ID, &e.At, &e.UserID, &e.Username, &e.IP, &e.Action, &e.Target, &e.Detail); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
```

创建 `hub/store/enroll_admin.go`：

```go
package store

import (
	"context"
	"database/sql"
)

// EnrollTokenRow is the management view of one enroll_tokens row (the hash is never read back).
type EnrollTokenRow struct {
	ID        int64
	Name      string
	Group     string
	ExpiresAt *int64 // nil never expires
	MaxUses   int    // 0 unlimited
	Uses      int
	CreatedAt int64
}

func (s *Store) CreateEnrollToken(ctx context.Context, name, tokenHash, group string, expiresAt *int64, maxUses int, nowMS int64) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO enroll_tokens (name, token_hash, grp, expires_at, max_uses, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			name, tokenHash, group, expiresAt, maxUses, nowMS)
		if err != nil {
			return conflictErr(err)
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

func (s *Store) ListEnrollTokens(ctx context.Context) ([]EnrollTokenRow, error) {
	rows, err := s.Reader().QueryContext(ctx,
		`SELECT id, name, grp, expires_at, max_uses, uses, created_at FROM enroll_tokens ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EnrollTokenRow
	for rows.Next() {
		var t EnrollTokenRow
		if err := rows.Scan(&t.ID, &t.Name, &t.Group, &t.ExpiresAt, &t.MaxUses, &t.Uses, &t.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) DeleteEnrollToken(ctx context.Context, id int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return affectedOrNotFound(tx.ExecContext(ctx, `DELETE FROM enroll_tokens WHERE id = ?`, id))
	})
}
```

创建 `hub/store/devices_admin.go`：

```go
package store

import (
	"context"
	"database/sql"
)

// UpdateDeviceMeta changes name, group and/or note; nil leaves a field untouched.
func (s *Store) UpdateDeviceMeta(ctx context.Context, id int64, name, group, note *string) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return affectedOrNotFound(tx.ExecContext(ctx,
			`UPDATE devices SET name = COALESCE(?, name), grp = COALESCE(?, grp), note = COALESCE(?, note) WHERE id = ?`,
			name, group, note, id))
	})
}

func (s *Store) SetDeviceTokenHash(ctx context.Context, id int64, tokenHash string) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return affectedOrNotFound(tx.ExecContext(ctx, `UPDATE devices SET token_hash = ? WHERE id = ?`, tokenHash, id))
	})
}

// DeleteDevice removes the device together with its samples and probe
// results. Series, probes, inventory and alerts follow through ON DELETE
// CASCADE; the sample and probe-result tables have no foreign keys, so they
// are cleared explicitly first.
func (s *Store) DeleteDevice(ctx context.Context, id int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		for _, q := range []string{
			`DELETE FROM samples_raw WHERE series_id IN (SELECT id FROM series WHERE device_id = ?)`,
			`DELETE FROM samples_1m WHERE series_id IN (SELECT id FROM series WHERE device_id = ?)`,
			`DELETE FROM samples_1h WHERE series_id IN (SELECT id FROM series WHERE device_id = ?)`,
			`DELETE FROM probe_results_raw WHERE probe_id IN (SELECT id FROM probes WHERE device_id = ?)`,
			`DELETE FROM probe_results_1h WHERE probe_id IN (SELECT id FROM probes WHERE device_id = ?)`,
		} {
			if _, err := tx.ExecContext(ctx, q, id); err != nil {
				return err
			}
		}
		return affectedOrNotFound(tx.ExecContext(ctx, `DELETE FROM devices WHERE id = ?`, id))
	})
}

// InventoryItem is one device_inventory row.
type InventoryItem struct {
	Kind      string // hardware | netinfo
	JSON      string
	UpdatedAt int64
}

func (s *Store) GetInventory(ctx context.Context, deviceID int64) ([]InventoryItem, error) {
	rows, err := s.Reader().QueryContext(ctx,
		`SELECT kind, json, updated_at FROM device_inventory WHERE device_id = ? ORDER BY kind`, deviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []InventoryItem
	for rows.Next() {
		var it InventoryItem
		if err := rows.Scan(&it.Kind, &it.JSON, &it.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// FiringAlertCounts returns the number of unresolved alerts per device.
func (s *Store) FiringAlertCounts(ctx context.Context) (map[int64]int, error) {
	rows, err := s.Reader().QueryContext(ctx,
		`SELECT device_id, COUNT(*) FROM alerts WHERE resolved_at IS NULL GROUP BY device_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}
```

创建 `hub/store/probes_admin.go`：

```go
package store

import (
	"context"
	"database/sql"
	"errors"
)

func (s *Store) GetProbe(ctx context.Context, id int64) (*Probe, error) {
	var p Probe
	var lastOK sql.NullBool
	err := s.Reader().QueryRowContext(ctx,
		`SELECT id, device_id, name, kind, target, interval_sec, timeout_sec, expect, expect_status,
		        severity, enabled, last_ok, last_checked_at FROM probes WHERE id = ?`, id).
		Scan(&p.ID, &p.DeviceID, &p.Name, &p.Kind, &p.Target, &p.IntervalSec, &p.TimeoutSec, &p.Expect,
			&p.ExpectStatus, &p.Severity, &p.Enabled, &lastOK, &p.LastCheckedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if lastOK.Valid {
		v := lastOK.Bool
		p.LastOK = &v
	}
	return &p, nil
}

// CreateProbe inserts p (ID, LastOK and LastCheckedAt are ignored) and returns the new id.
func (s *Store) CreateProbe(ctx context.Context, p Probe, nowMS int64) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO probes (device_id, name, kind, target, interval_sec, timeout_sec, expect, expect_status,
			                     severity, enabled, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			p.DeviceID, p.Name, p.Kind, p.Target, p.IntervalSec, p.TimeoutSec, p.Expect, p.ExpectStatus,
			p.Severity, p.Enabled, nowMS)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// UpdateProbe overwrites the editable columns of probe p.ID. The last result
// is reset because it belonged to the previous definition.
func (s *Store) UpdateProbe(ctx context.Context, p Probe) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return affectedOrNotFound(tx.ExecContext(ctx,
			`UPDATE probes SET name = ?, kind = ?, target = ?, interval_sec = ?, timeout_sec = ?, expect = ?,
			        expect_status = ?, severity = ?, enabled = ?, last_ok = NULL, last_checked_at = 0 WHERE id = ?`,
			p.Name, p.Kind, p.Target, p.IntervalSec, p.TimeoutSec, p.Expect, p.ExpectStatus, p.Severity, p.Enabled, p.ID))
	})
}

// DeleteProbe removes the probe and its stored results.
func (s *Store) DeleteProbe(ctx context.Context, id int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM probe_results_raw WHERE probe_id = ?`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM probe_results_1h WHERE probe_id = ?`, id); err != nil {
			return err
		}
		return affectedOrNotFound(tx.ExecContext(ctx, `DELETE FROM probes WHERE id = ?`, id))
	})
}

// ProbePoint is one point of a probe history. For raw results Total is 1 and
// OKCount is 0 or 1; for hourly aggregates Detail is empty.
type ProbePoint struct {
	TS        int64
	OKCount   int
	Total     int
	LatencyMS float64
	Detail    string
}

// ProbeHistoryRawMaxMS is the longest range answered from raw results.
const ProbeHistoryRawMaxMS = 6 * 3600 * 1000

// ProbeHistory returns results with fromMS <= ts <= toMS, oldest first.
// Ranges up to 6 hours read probe_results_raw (resolution "raw"), longer
// ranges read probe_results_1h (resolution "1h").
func (s *Store) ProbeHistory(ctx context.Context, probeID, fromMS, toMS int64) (points []ProbePoint, resolution string, err error) {
	query := `SELECT ts, ok, 1, latency_ms, detail FROM probe_results_raw WHERE probe_id = ? AND ts >= ? AND ts <= ? ORDER BY ts`
	resolution = "raw"
	if toMS-fromMS > ProbeHistoryRawMaxMS {
		query = `SELECT ts, ok_count, total, avg_latency_ms, '' FROM probe_results_1h WHERE probe_id = ? AND ts >= ? AND ts <= ? ORDER BY ts`
		resolution = "1h"
	}
	rows, err := s.Reader().QueryContext(ctx, query, probeID, fromMS, toMS)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	for rows.Next() {
		var p ProbePoint
		if err := rows.Scan(&p.TS, &p.OKCount, &p.Total, &p.LatencyMS, &p.Detail); err != nil {
			return nil, "", err
		}
		points = append(points, p)
	}
	return points, resolution, rows.Err()
}
```

- [ ] **Step 4: 运行测试，确认通过**

Run: `go test ./hub/store/`

Expected: `ok  	github.com/tsix2019/omniviewplus/hub/store	<耗时>`，没有 `FAIL`。

Run: `go vet ./hub/store/`

Expected: 没有任何输出。

- [ ] **Step 5: 提交**

```bash
git add hub/store/admin_test.go hub/store/audit.go hub/store/enroll_admin.go hub/store/devices_admin.go hub/store/probes_admin.go
git commit -m "feat(store): add audit, enroll token, device and probe admin access"
```

---

### Task 3: 认证：密码哈希与 TOTP

两个没有外部依赖的密码学小件：密码哈希和 TOTP。都只用标准库。Go 1.24 起 `crypto/pbkdf2` 在标准库里，签名是 `pbkdf2.Key[Hash hash.Hash](h func() Hash, password string, salt []byte, iter, keyLength int) ([]byte, error)`。

**Files:**
- Create: `hub/auth/password.go`
- Create: `hub/auth/totp.go`
- Test: `hub/auth/password_test.go`
- Test: `hub/auth/totp_test.go`

**Interfaces:**
- Consumes: 无（只用标准库）。

- Produces（后续任务依赖的名字与类型；实现见各步骤的完整代码）:

  `hub/auth/password.go`

  ```go
  const (
  	// PasswordIterations is the PBKDF2-SHA256 work factor for new hashes.
  	PasswordIterations = 600000
  	// MinPasswordLen and MaxPasswordLen are counted in characters (runes).
  	MinPasswordLen = 10
  	MaxPasswordLen = 256

  	saltLen = 16
  	keyLen  = 32
  	scheme  = "pbkdf2-sha256"
  )
  var (
  	ErrPasswordTooShort = errors.New("auth: password must be at least 10 characters")
  	ErrPasswordTooLong  = errors.New("auth: password must be at most 256 characters")
  )
  func ValidatePassword(pw string) error
  func HashPassword(pw string) (string, error)
  func HashPasswordCost(pw string, iterations int) (string, error)
  func VerifyPassword(encoded, pw string) bool
  ```

  `hub/auth/totp.go`

  ```go
  const (
  	totpDigits = 6
  	totpPeriod = 30 // seconds
  	totpSkew   = 1  // accepted time steps before and after the current one

  	// RecoveryCodeCount is the number of one-time recovery codes issued when TOTP is enabled.
  	RecoveryCodeCount = 8
  )
  func NewTOTPSecret() (string, error)
  func TOTPCode(secret string, t time.Time) (string, error)
  func VerifyTOTP(secret, code string, now time.Time) bool
  func TOTPURI(secret, issuer, username string) string
  func NewRecoveryCodes() (plain []string, hashes []string, err error)
  func HashRecoveryCode(code string) string
  ```

**行为要点**

- 哈希的存储格式：`pbkdf2-sha256$<迭代次数>$<盐，base64 标准字母表无填充>$<32 字节派生值，同样编码>`。迭代次数写在串里，所以将来提高强度不影响旧哈希的校验。
- 规格第 10 节：最少 10 个字符、60 万次迭代、16 字节盐。「字符」按 Unicode 码点计数；另设 256 个字符的上限，防止用超长密码消耗 CPU。
- `VerifyPassword` 对任何格式不对的哈希返回 `false`，不 panic；比较用 `subtle.ConstantTimeCompare`。迭代次数字段超出 `[1, 10_000_000]` 的哈希直接判为不匹配。
- `HashPasswordCost` 是给测试和 `Service.HashCost` 用的；生产路径只调 `HashPassword`。
- TOTP：RFC 6238，HMAC-SHA1、6 位、30 秒步长；`VerifyTOTP` 接受当前时间窗和前后各一个时间窗。密钥是 20 字节随机数的 base32（无填充）。
- 恢复码 8 个，形如 `xxxxx-xxxxx`（小写 base32 字符），库里只存 SHA-256 十六进制；`HashRecoveryCode` 在哈希前去掉首尾空白并转小写。
- 测试用 RFC 4226 附录 D 和 RFC 6238 附录 B 的公开向量，以及一条 PBKDF2 已知答案向量（`password`/`salt`/4096 次）。

- [ ] **Step 1: 写失败的测试**

创建 `hub/auth/password_test.go`：

```go
package auth

import (
	"strings"
	"testing"
)

func TestHashPasswordFormatAndVerify(t *testing.T) {
	h, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(h, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" || parts[1] != "600000" {
		t.Fatalf("hash = %q; want pbkdf2-sha256$600000$<salt>$<hash>", h)
	}
	if len(parts[2]) != 22 { // 16 bytes, unpadded base64
		t.Fatalf("salt %q is not 16 bytes of unpadded base64", parts[2])
	}
	if len(parts[3]) != 43 { // 32 bytes, unpadded base64
		t.Fatalf("key %q is not 32 bytes of unpadded base64", parts[3])
	}
	if !VerifyPassword(h, "correct horse battery") {
		t.Fatal("correct password rejected")
	}
	if VerifyPassword(h, "correct horse batterz") {
		t.Fatal("wrong password accepted")
	}
}

func TestHashPasswordUsesRandomSalt(t *testing.T) {
	a, _ := HashPasswordCost("same password!", 1000)
	b, _ := HashPasswordCost("same password!", 1000)
	if a == b {
		t.Fatal("two hashes of the same password are identical")
	}
	if !strings.HasPrefix(a, "pbkdf2-sha256$1000$") {
		t.Fatalf("hash = %q; want the iteration count in the string", a)
	}
	if !VerifyPassword(a, "same password!") || !VerifyPassword(b, "same password!") {
		t.Fatal("low-cost hash does not verify")
	}
}

func TestVerifyPasswordKnownVector(t *testing.T) {
	// PBKDF2-HMAC-SHA256, password "password", salt "salt", 4096 iterations, 32 bytes.
	// Expected key c5e478d59288c841aa530db6845c4c8d962893a001ce4e11a4963873aa98134a
	// (the widely published RFC 6070-style SHA-256 vector), encoded as unpadded base64.
	const encoded = "pbkdf2-sha256$4096$c2FsdA$xeR41ZKIyEGqUw22hFxMjZYok6ABzk4RpJY4c6qYE0o"
	if !VerifyPassword(encoded, "password") {
		t.Fatal("known vector does not verify")
	}
	if VerifyPassword(encoded, "Password") {
		t.Fatal("known vector verifies with the wrong password")
	}
}

func TestVerifyPasswordRejectsMalformed(t *testing.T) {
	for _, bad := range []string{
		"",
		"plaintext",
		"pbkdf2-sha256$600000$onlythree",
		"pbkdf2-sha1$1000$c2FsdA$xeR41ZKIyEGqUw22hFxMjZYok6ABzk4RpJY4c6qYE0o",
		"pbkdf2-sha256$0$c2FsdA$xeR41ZKIyEGqUw22hFxMjZYok6ABzk4RpJY4c6qYE0o",
		"pbkdf2-sha256$abc$c2FsdA$xeR41ZKIyEGqUw22hFxMjZYok6ABzk4RpJY4c6qYE0o",
		"pbkdf2-sha256$99999999999$c2FsdA$xeR41ZKIyEGqUw22hFxMjZYok6ABzk4RpJY4c6qYE0o",
		"pbkdf2-sha256$1000$!!!$xeR41ZKIyEGqUw22hFxMjZYok6ABzk4RpJY4c6qYE0o",
		"pbkdf2-sha256$1000$c2FsdA$",
	} {
		if VerifyPassword(bad, "password") {
			t.Errorf("VerifyPassword(%q) = true; want false", bad)
		}
	}
}

func TestValidatePassword(t *testing.T) {
	cases := []struct {
		pw   string
		want error
	}{
		{"123456789", ErrPasswordTooShort},
		{"1234567890", nil},
		{"密码密码密码密码密码", nil}, // 10 characters, 30 bytes
		{strings.Repeat("a", 256), nil},
		{strings.Repeat("a", 257), ErrPasswordTooLong},
	}
	for _, c := range cases {
		if got := ValidatePassword(c.pw); got != c.want {
			t.Errorf("ValidatePassword(%d chars) = %v; want %v", len([]rune(c.pw)), got, c.want)
		}
	}
}
```

创建 `hub/auth/totp_test.go`：

```go
package auth

import (
	"net/url"
	"regexp"
	"testing"
	"time"
)

// The RFC 4226 / RFC 6238 test secret: ASCII "12345678901234567890".
var rfcKey = []byte("12345678901234567890")

const rfcSecretB32 = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"

func TestHOTPRFC4226Vectors(t *testing.T) {
	want := []string{"755224", "287082", "359152", "969429", "338314", "254676", "287922", "162583", "399871", "520489"}
	for counter, w := range want {
		if got := hotp(rfcKey, uint64(counter), 6); got != w {
			t.Errorf("hotp(counter=%d) = %s; want %s", counter, got, w)
		}
	}
}

func TestTOTPRFC6238Vectors(t *testing.T) {
	// RFC 6238 appendix B, SHA-1 rows (8 digits).
	cases := []struct {
		unix int64
		want string
	}{
		{59, "94287082"},
		{1111111109, "07081804"},
		{1111111111, "14050471"},
		{1234567890, "89005924"},
		{2000000000, "69279037"},
		{20000000000, "65353130"},
	}
	for _, c := range cases {
		if got := hotp(rfcKey, uint64(c.unix)/30, 8); got != c.want {
			t.Errorf("T=%d: 8-digit code = %s; want %s", c.unix, got, c.want)
		}
		// The 6-digit code is the low six digits of the same truncated value.
		got, err := TOTPCode(rfcSecretB32, time.Unix(c.unix, 0))
		if err != nil || got != c.want[2:] {
			t.Errorf("T=%d: TOTPCode = %s, %v; want %s", c.unix, got, err, c.want[2:])
		}
	}
}

func TestVerifyTOTPWindow(t *testing.T) {
	now := time.Unix(1111111109, 0) // step 37037036
	code := func(offsetSteps int64) string {
		c, _ := TOTPCode(rfcSecretB32, now.Add(time.Duration(offsetSteps)*30*time.Second))
		return c
	}
	for _, off := range []int64{-1, 0, 1} {
		if !VerifyTOTP(rfcSecretB32, code(off), now) {
			t.Errorf("code from step %+d rejected", off)
		}
	}
	for _, off := range []int64{-2, 2} {
		if VerifyTOTP(rfcSecretB32, code(off), now) {
			t.Errorf("code from step %+d accepted", off)
		}
	}
	for _, bad := range []string{"", "12345", "1234567", "abcdef"} {
		if VerifyTOTP(rfcSecretB32, bad, now) {
			t.Errorf("VerifyTOTP(%q) = true", bad)
		}
	}
	if VerifyTOTP("not base32 !!", code(0), now) {
		t.Error("invalid secret accepted")
	}
	// Lower-case and padded secrets are tolerated.
	if !VerifyTOTP("gezdgnbvgy3tqojqgezdgnbvgy3tqojq", code(0), now) {
		t.Error("lower-case secret rejected")
	}
}

func TestNewTOTPSecret(t *testing.T) {
	a, err := NewTOTPSecret()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := NewTOTPSecret()
	if a == b {
		t.Fatal("two secrets are identical")
	}
	if !regexp.MustCompile(`^[A-Z2-7]{32}$`).MatchString(a) {
		t.Fatalf("secret %q is not 32 chars of unpadded base32", a)
	}
	if _, err := TOTPCode(a, time.Unix(0, 0)); err != nil {
		t.Fatalf("generated secret does not decode: %v", err)
	}
}

func TestTOTPURI(t *testing.T) {
	u, err := url.Parse(TOTPURI(rfcSecretB32, "OmniViewPlus", "ops admin"))
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "otpauth" || u.Host != "totp" || u.Path != "/OmniViewPlus:ops admin" {
		t.Fatalf("uri = %s", u)
	}
	q := u.Query()
	if q.Get("secret") != rfcSecretB32 || q.Get("issuer") != "OmniViewPlus" ||
		q.Get("algorithm") != "SHA1" || q.Get("digits") != "6" || q.Get("period") != "30" {
		t.Fatalf("query = %v", q)
	}
}

func TestRecoveryCodes(t *testing.T) {
	plain, hashes, err := NewRecoveryCodes()
	if err != nil {
		t.Fatal(err)
	}
	if len(plain) != 8 || len(hashes) != 8 {
		t.Fatalf("got %d codes, %d hashes; want 8 each", len(plain), len(hashes))
	}
	shape := regexp.MustCompile(`^[a-z2-7]{5}-[a-z2-7]{5}$`)
	seen := map[string]bool{}
	for i, c := range plain {
		if !shape.MatchString(c) {
			t.Errorf("code %q has the wrong shape", c)
		}
		if seen[c] {
			t.Errorf("duplicate code %q", c)
		}
		seen[c] = true
		if HashRecoveryCode(c) != hashes[i] {
			t.Errorf("hash %d does not match its code", i)
		}
		if len(hashes[i]) != 64 {
			t.Errorf("hash %q is not SHA-256 hex", hashes[i])
		}
	}
	if HashRecoveryCode("  ABCDE-FGHIJ ") != HashRecoveryCode("abcde-fghij") {
		t.Error("HashRecoveryCode does not normalise case and spaces")
	}
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/auth/`

Expected: 编译失败（被测代码还不存在），输出类似：

```
hub/auth/password_test.go:9:12: undefined: HashPassword
hub/auth/password_test.go:23:6: undefined: VerifyPassword
hub/auth/password_test.go:26:5: undefined: VerifyPassword
...
FAIL	github.com/tsix2019/omniviewplus/hub/auth [build failed]
```

- [ ] **Step 3: 写实现**

创建 `hub/auth/password.go`：

```go
// Package auth implements passwords, TOTP, sessions, API tokens and roles for the hub.
package auth

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	// PasswordIterations is the PBKDF2-SHA256 work factor for new hashes.
	PasswordIterations = 600000
	// MinPasswordLen and MaxPasswordLen are counted in characters (runes).
	MinPasswordLen = 10
	MaxPasswordLen = 256

	saltLen = 16
	keyLen  = 32
	scheme  = "pbkdf2-sha256"
)

var (
	ErrPasswordTooShort = errors.New("auth: password must be at least 10 characters")
	ErrPasswordTooLong  = errors.New("auth: password must be at most 256 characters")
)

// ValidatePassword enforces the length policy.
func ValidatePassword(pw string) error {
	n := utf8.RuneCountInString(pw)
	if n < MinPasswordLen {
		return ErrPasswordTooShort
	}
	if n > MaxPasswordLen {
		return ErrPasswordTooLong
	}
	return nil
}

// HashPassword returns "pbkdf2-sha256$600000$<salt b64>$<hash b64>".
func HashPassword(pw string) (string, error) {
	return HashPasswordCost(pw, PasswordIterations)
}

// HashPasswordCost is HashPassword with an explicit iteration count. Tests in
// other packages use a small count to stay fast; production code must call
// HashPassword.
func HashPasswordCost(pw string, iterations int) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key, err := pbkdf2.Key(sha256.New, pw, salt, iterations, keyLen)
	if err != nil {
		return "", err
	}
	enc := base64.RawStdEncoding
	return scheme + "$" + strconv.Itoa(iterations) + "$" + enc.EncodeToString(salt) + "$" + enc.EncodeToString(key), nil
}

// VerifyPassword reports whether pw matches encoded. Malformed input yields false.
func VerifyPassword(encoded, pw string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != scheme {
		return false
	}
	iterations, err := strconv.Atoi(parts[1])
	if err != nil || iterations < 1 || iterations > 10_000_000 {
		return false
	}
	enc := base64.RawStdEncoding
	salt, err := enc.DecodeString(parts[2])
	if err != nil || len(salt) == 0 {
		return false
	}
	want, err := enc.DecodeString(parts[3])
	if err != nil || len(want) == 0 {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, pw, salt, iterations, len(want))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}
```

创建 `hub/auth/totp.go`：

```go
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	totpDigits = 6
	totpPeriod = 30 // seconds
	totpSkew   = 1  // accepted time steps before and after the current one

	// RecoveryCodeCount is the number of one-time recovery codes issued when TOTP is enabled.
	RecoveryCodeCount = 8
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// hotp implements RFC 4226 with HMAC-SHA-1.
func hotp(key []byte, counter uint64, digits int) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)
	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	code := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	mod := uint32(1)
	for i := 0; i < digits; i++ {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", digits, code%mod)
}

func decodeTOTPSecret(secret string) ([]byte, error) {
	return b32.DecodeString(strings.ToUpper(strings.TrimRight(strings.TrimSpace(secret), "=")))
}

// NewTOTPSecret returns a random 160-bit secret in unpadded base32.
func NewTOTPSecret() (string, error) {
	raw := make([]byte, 20)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return b32.EncodeToString(raw), nil
}

// TOTPCode returns the RFC 6238 code (SHA-1, 6 digits, 30 s) for time t.
func TOTPCode(secret string, t time.Time) (string, error) {
	key, err := decodeTOTPSecret(secret)
	if err != nil {
		return "", err
	}
	return hotp(key, uint64(t.Unix())/totpPeriod, totpDigits), nil
}

// VerifyTOTP accepts the code of the current time step and of one step either side.
func VerifyTOTP(secret, code string, now time.Time) bool {
	key, err := decodeTOTPSecret(secret)
	if err != nil || len(code) != totpDigits {
		return false
	}
	step := now.Unix() / totpPeriod
	ok := 0
	for d := int64(-totpSkew); d <= totpSkew; d++ {
		if step+d < 0 {
			continue
		}
		ok |= subtle.ConstantTimeCompare([]byte(hotp(key, uint64(step+d), totpDigits)), []byte(code))
	}
	return ok == 1
}

// TOTPURI builds the otpauth:// URI that authenticator apps read from a QR code.
func TOTPURI(secret, issuer, username string) string {
	q := url.Values{}
	q.Set("secret", secret)
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", "6")
	q.Set("period", "30")
	return "otpauth://totp/" + url.PathEscape(issuer+":"+username) + "?" + q.Encode()
}

// NewRecoveryCodes returns RecoveryCodeCount codes shaped "xxxxx-xxxxx"
// (lower-case base32, 50 bits each) and their hashes for storage.
func NewRecoveryCodes() (plain []string, hashes []string, err error) {
	for i := 0; i < RecoveryCodeCount; i++ {
		raw := make([]byte, 10)
		if _, err := rand.Read(raw); err != nil {
			return nil, nil, err
		}
		s := strings.ToLower(b32.EncodeToString(raw))[:10]
		code := s[:5] + "-" + s[5:]
		plain = append(plain, code)
		hashes = append(hashes, HashRecoveryCode(code))
	}
	return plain, hashes, nil
}

// HashRecoveryCode normalises (trim, lower-case) and returns the SHA-256 in hex.
func HashRecoveryCode(code string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(code))))
	return hex.EncodeToString(sum[:])
}
```

- [ ] **Step 4: 运行测试，确认通过**

Run: `go test ./hub/auth/`

Expected: `ok  	github.com/tsix2019/omniviewplus/hub/auth	<耗时>`，没有 `FAIL`。

Run: `go vet ./hub/auth/`

Expected: 没有任何输出。

- [ ] **Step 5: 提交**

```bash
git add hub/auth/password_test.go hub/auth/totp_test.go hub/auth/password.go hub/auth/totp.go
git commit -m "feat(auth): add PBKDF2 password hashing and RFC 6238 TOTP"
```

---

### Task 4: 认证：角色、主体与登录限流

规格第 19 节规定的 `Role`、`Principal`、`FromContext`，加上登录限流器。限流器是纯内存的，用注入的时钟计时。

**Files:**
- Create: `hub/auth/principal.go`
- Create: `hub/auth/limiter.go`
- Test: `hub/auth/principal_test.go`
- Test: `hub/auth/limiter_test.go`

**Interfaces:**
- Consumes（本任务用到的已有接口，签名与文档注释原样列出）:

  `internal/clock`（计划 1）

  ```go
  // Clock is the source of time for every time-dependent component.
  type Clock interface {
  	Now() time.Time
  	NewTicker(d time.Duration) Ticker
  	After(d time.Duration) <-chan time.Time
  }
  // Ticker delivers ticks on C() until Stop is called.
  type Ticker interface {
  	C() <-chan time.Time
  	Stop()
  }
  func (realClock) Now() time.Time
  // Fake is a manually driven Clock for tests. Time only moves when Advance is
  // called. It is safe for concurrent use.
  type Fake struct { /* … */ }
  // NewFake returns a Fake whose current time is start.
  func NewFake(start time.Time) *Fake
  // Now returns the fake current time.
  func (f *Fake) Now() time.Time
  // Advance moves the fake time forward by d and fires every After channel and
  // ticker that becomes due, in chronological order. It panics if d < 0.
  func (f *Fake) Advance(d time.Duration)
  ```

- Produces（后续任务依赖的名字与类型；实现见各步骤的完整代码）:

  `hub/auth/principal.go`

  ```go
  type Role string
  const (
  	RoleViewer   Role = "viewer"
  	RoleOperator Role = "operator"
  	RoleAdmin    Role = "admin"
  )
  func (r Role) Valid() bool
  func (r Role) AtLeast(min Role) bool
  type Principal struct {
  	UserID   int64
  	Username string
  	Role     Role
  	ViaToken bool
  	ReadOnly bool // API token with the read scope
  }
  func WithPrincipal(ctx context.Context, p *Principal) context.Context
  func FromContext(ctx context.Context) (*Principal, bool)
  ```

  `hub/auth/limiter.go`

  ```go
  const (
  	// LoginMaxFailures failures within LoginWindow lock a key for LoginLockout.
  	LoginMaxFailures = 5
  	LoginWindow      = 15 * time.Minute
  	LoginLockout     = 15 * time.Minute

  	limiterMaxKeys = 10000
  )
  type Limiter struct {
  	clk clock.Clock
  	mu  sync.Mutex
  	m   map[string]*limiterEntry
  }
  func NewLimiter(clk clock.Clock) *Limiter
  func (l *Limiter) Locked(key string) (until time.Time, locked bool)
  func (l *Limiter) Fail(key string) (lockedNow bool)
  func (l *Limiter) Reset(key string)
  ```

**行为要点**

- 角色顺序 `viewer < operator < admin`。`AtLeast` 对未知角色（包括空串）一律返回 `false`，所以库里出现脏数据时结果是拒绝而不是放行。
- `WithPrincipal` 是 `FromContext` 的写入端，由 `hub/api` 的包装函数调用；计划 5、7 的处理器只需要 `FromContext`。
- 限流规则（规格第 10 节）：同一个键在 15 分钟窗口内失败 5 次即锁定 15 分钟。键由调用方决定（Task 5 用 `ip:<地址>` 和 `user:<小写用户名>` 两个键）。
- `Fail` 返回 `true` 仅在「这一次失败刚好触发锁定」时，调用方据此只发一次安全通知。锁定期间再调用 `Fail` 不延长锁定，也不再返回 `true`。
- 锁定到期后计数清零；窗口之外的旧失败不计入。`Reset` 在登录成功后清掉该键。
- 条目只在被访问时惰性清理，另有一个上限：表里超过 10000 个键时，`Fail` 会顺手清掉所有已过期的条目，防止被随机用户名撑大内存。

- [ ] **Step 1: 写失败的测试**

创建 `hub/auth/principal_test.go`：

```go
package auth

import (
	"context"
	"testing"
)

func TestRoleAtLeast(t *testing.T) {
	cases := []struct {
		have, min Role
		want      bool
	}{
		{RoleViewer, RoleViewer, true},
		{RoleViewer, RoleOperator, false},
		{RoleViewer, RoleAdmin, false},
		{RoleOperator, RoleViewer, true},
		{RoleOperator, RoleOperator, true},
		{RoleOperator, RoleAdmin, false},
		{RoleAdmin, RoleViewer, true},
		{RoleAdmin, RoleOperator, true},
		{RoleAdmin, RoleAdmin, true},
		{Role("root"), RoleViewer, false},
		{Role(""), RoleViewer, false},
		{RoleAdmin, Role(""), false},
	}
	for _, c := range cases {
		if got := c.have.AtLeast(c.min); got != c.want {
			t.Errorf("%q.AtLeast(%q) = %v; want %v", c.have, c.min, got, c.want)
		}
	}
	if !RoleOperator.Valid() || Role("root").Valid() {
		t.Error("Valid() is wrong")
	}
}

func TestPrincipalContext(t *testing.T) {
	if p, ok := FromContext(context.Background()); ok || p != nil {
		t.Fatalf("empty context returned %+v, %v", p, ok)
	}
	want := &Principal{UserID: 3, Username: "ops", Role: RoleOperator, ViaToken: true, ReadOnly: true}
	got, ok := FromContext(WithPrincipal(context.Background(), want))
	if !ok || got != want {
		t.Fatalf("FromContext = %+v, %v", got, ok)
	}
	if _, ok := FromContext(WithPrincipal(context.Background(), nil)); ok {
		t.Fatal("nil principal reported as present")
	}
}
```

创建 `hub/auth/limiter_test.go`：

```go
package auth

import (
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

func TestLimiterLocksAfterFiveFailures(t *testing.T) {
	clk := clock.NewFake(time.Unix(1_790_000_000, 0))
	l := NewLimiter(clk)

	for i := 1; i <= 4; i++ {
		if l.Fail("ip:1.2.3.4") {
			t.Fatalf("failure %d locked the key", i)
		}
		clk.Advance(time.Minute)
	}
	if _, locked := l.Locked("ip:1.2.3.4"); locked {
		t.Fatal("locked after 4 failures")
	}
	if !l.Fail("ip:1.2.3.4") {
		t.Fatal("5th failure did not lock the key")
	}
	until, locked := l.Locked("ip:1.2.3.4")
	if !locked || !until.Equal(clk.Now().Add(15*time.Minute)) {
		t.Fatalf("Locked = %v, %v; want now+15m", until, locked)
	}
	if l.Fail("ip:1.2.3.4") {
		t.Fatal("failure while locked reported a new lock")
	}
	if _, locked := l.Locked("ip:9.9.9.9"); locked {
		t.Fatal("unrelated key is locked")
	}

	clk.Advance(15*time.Minute - time.Second)
	if _, locked := l.Locked("ip:1.2.3.4"); !locked {
		t.Fatal("unlocked one second early")
	}
	clk.Advance(time.Second)
	if _, locked := l.Locked("ip:1.2.3.4"); locked {
		t.Fatal("still locked after 15 minutes")
	}
	// The counter starts from zero after a lock.
	for i := 1; i <= 4; i++ {
		if l.Fail("ip:1.2.3.4") {
			t.Fatalf("failure %d after unlock locked the key", i)
		}
	}
}

func TestLimiterWindowSlides(t *testing.T) {
	clk := clock.NewFake(time.Unix(1_790_000_000, 0))
	l := NewLimiter(clk)
	for i := 0; i < 4; i++ {
		l.Fail("user:root")
	}
	clk.Advance(15 * time.Minute) // the four failures are now outside the window
	if l.Fail("user:root") {
		t.Fatal("old failures still counted")
	}
	for i := 0; i < 3; i++ {
		if l.Fail("user:root") {
			t.Fatalf("locked after %d recent failures", i+2)
		}
	}
	if !l.Fail("user:root") {
		t.Fatal("5 failures inside the window did not lock")
	}
}

func TestLimiterReset(t *testing.T) {
	clk := clock.NewFake(time.Unix(1_790_000_000, 0))
	l := NewLimiter(clk)
	for i := 0; i < 4; i++ {
		l.Fail("user:root")
	}
	l.Reset("user:root")
	for i := 0; i < 4; i++ {
		if l.Fail("user:root") {
			t.Fatal("Reset did not clear the counter")
		}
	}
}

func TestLimiterPrunesStaleKeys(t *testing.T) {
	clk := clock.NewFake(time.Unix(1_790_000_000, 0))
	l := NewLimiter(clk)
	for i := 0; i < limiterMaxKeys; i++ {
		l.Fail("ip:" + time.Duration(i).String())
	}
	clk.Advance(16 * time.Minute)
	l.Fail("ip:fresh")
	l.mu.Lock()
	n := len(l.m)
	l.mu.Unlock()
	if n != 1 {
		t.Fatalf("map holds %d keys after pruning; want 1", n)
	}
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/auth/`

Expected: 编译失败（被测代码还不存在），输出类似：

```
hub/auth/limiter_test.go:12:7: undefined: NewLimiter
hub/auth/limiter_test.go:55:7: undefined: NewLimiter
hub/auth/limiter_test.go:75:7: undefined: NewLimiter
...
FAIL	github.com/tsix2019/omniviewplus/hub/auth [build failed]
```

- [ ] **Step 3: 写实现**

创建 `hub/auth/principal.go`：

```go
package auth

import "context"

// Role is a user role. Roles are ordered viewer < operator < admin.
type Role string

const (
	RoleViewer   Role = "viewer"
	RoleOperator Role = "operator"
	RoleAdmin    Role = "admin"
)

func (r Role) rank() int {
	switch r {
	case RoleViewer:
		return 1
	case RoleOperator:
		return 2
	case RoleAdmin:
		return 3
	}
	return 0
}

// Valid reports whether r is one of the three known roles.
func (r Role) Valid() bool { return r.rank() > 0 }

// AtLeast reports whether r grants everything min grants. Unknown roles grant nothing.
func (r Role) AtLeast(min Role) bool {
	return r.rank() > 0 && min.rank() > 0 && r.rank() >= min.rank()
}

// Principal is the authenticated caller of a request.
type Principal struct {
	UserID   int64
	Username string
	Role     Role
	ViaToken bool
	ReadOnly bool // API token with the read scope
}

type principalKey struct{}

// WithPrincipal returns a context carrying p.
func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// FromContext returns the principal stored by WithPrincipal.
func FromContext(ctx context.Context) (*Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(*Principal)
	return p, ok && p != nil
}
```

创建 `hub/auth/limiter.go`：

```go
package auth

import (
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

const (
	// LoginMaxFailures failures within LoginWindow lock a key for LoginLockout.
	LoginMaxFailures = 5
	LoginWindow      = 15 * time.Minute
	LoginLockout     = 15 * time.Minute

	limiterMaxKeys = 10000
)

// Limiter counts failed logins per key (an IP address or a user name) in memory.
type Limiter struct {
	clk clock.Clock
	mu  sync.Mutex
	m   map[string]*limiterEntry
}

type limiterEntry struct {
	fails       []time.Time
	lockedUntil time.Time
}

func NewLimiter(clk clock.Clock) *Limiter {
	return &Limiter{clk: clk, m: map[string]*limiterEntry{}}
}

// Locked reports whether key is locked and, if so, until when.
func (l *Limiter) Locked(key string) (until time.Time, locked bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.m[key]
	if e == nil || !l.clk.Now().Before(e.lockedUntil) {
		return time.Time{}, false
	}
	return e.lockedUntil, true
}

// Fail records one failure. It returns true when this failure is the one that locks the key.
func (l *Limiter) Fail(key string) (lockedNow bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clk.Now()
	if len(l.m) >= limiterMaxKeys {
		l.prune(now)
	}
	e := l.m[key]
	if e == nil {
		e = &limiterEntry{}
		l.m[key] = e
	}
	if now.Before(e.lockedUntil) {
		return false
	}
	kept := e.fails[:0]
	for _, t := range e.fails {
		if now.Sub(t) < LoginWindow {
			kept = append(kept, t)
		}
	}
	e.fails = append(kept, now)
	if len(e.fails) >= LoginMaxFailures {
		e.fails = nil
		e.lockedUntil = now.Add(LoginLockout)
		return true
	}
	return false
}

// Reset forgets the failures of key (after a successful login).
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.m, key)
}

// prune drops entries that no longer influence any decision. Caller holds mu.
func (l *Limiter) prune(now time.Time) {
	for k, e := range l.m {
		if now.Before(e.lockedUntil) {
			continue
		}
		if n := len(e.fails); n > 0 && now.Sub(e.fails[n-1]) < LoginWindow {
			continue
		}
		delete(l.m, k)
	}
}
```

- [ ] **Step 4: 运行测试，确认通过**

Run: `go test ./hub/auth/`

Expected: `ok  	github.com/tsix2019/omniviewplus/hub/auth	<耗时>`，没有 `FAIL`。

Run: `go vet ./hub/auth/`

Expected: 没有任何输出。

- [ ] **Step 5: 提交**

```bash
git add hub/auth/principal_test.go hub/auth/limiter_test.go hub/auth/principal.go hub/auth/limiter.go
git commit -m "feat(auth): add roles, principal context and login limiter"
```

---

### Task 5: 认证：会话、API 令牌、登录与两步验证服务

`auth.Service` 把前四个任务拼成完整的身份服务：会话、API 令牌、登录（含限流与 TOTP）、改密、TOTP 的启用与关闭。它不认识路由和 JSON；`hub/api` 把它的哨兵错误翻译成 HTTP 状态码。

**Files:**
- Create: `hub/auth/service.go`
- Test: `hub/auth/service_test.go`

**Interfaces:**
- Consumes（本任务用到的已有接口，签名与文档注释原样列出）:

  `internal/clock`（计划 1）

  ```go
  // Clock is the source of time for every time-dependent component.
  type Clock interface {
  	Now() time.Time
  	NewTicker(d time.Duration) Ticker
  	After(d time.Duration) <-chan time.Time
  }
  // Ticker delivers ticks on C() until Stop is called.
  type Ticker interface {
  	C() <-chan time.Time
  	Stop()
  }
  func (realClock) Now() time.Time
  // Fake is a manually driven Clock for tests. Time only moves when Advance is
  // called. It is safe for concurrent use.
  type Fake struct { /* … */ }
  // NewFake returns a Fake whose current time is start.
  func NewFake(start time.Time) *Fake
  // Now returns the fake current time.
  func (f *Fake) Now() time.Time
  // Advance moves the fake time forward by d and fires every After channel and
  // ticker that becomes due, in chronological order. It panics if d < 0.
  func (f *Fake) Advance(d time.Duration)
  ```

  `proto/meta`（计划 1）

  ```go
  const (
  	Name         = "OmniViewPlus"
  	Repo         = "tsix2019/omniviewplus"
  	RepoURL      = "https://github.com/tsix2019/omniviewplus"
  	IssuesURL    = "https://github.com/tsix2019/omniviewplus/issues"
  	SiteURL      = "https://tsix2019.github.io/omniviewplus/"
  	ContactEmail = "tsix2019@gmail.com"
  	License      = "Apache-2.0"
  )
  ```

  `hub/secret`（计划 3）

  ```go
  // Box seals and unseals small secrets with AES-256-GCM.
  type Box struct{ aead cipher.AEAD }
  // Open returns a Box keyed by envKey (the value of OVP_MASTER_KEY) or, when
  // envKey is empty, by <dataDir>/master.key, which is generated on first use.
  func Open(dataDir string, envKey string) (*Box, error)
  // Seal returns nonce||ciphertext.
  func (b *Box) Seal(plaintext []byte) ([]byte, error)
  // Unseal reverses Seal.
  func (b *Box) Unseal(sealed []byte) ([]byte, error)
  ```

  `hub/store`（计划 3）

  ```go
  var (
  	ErrNotFound = errors.New("store: not found")
  	ErrClosed   = errors.New("store: closed")
  )
  type Store struct { /* … */ }
  // Open opens (creating and migrating if necessary) the database at path.
  func Open(ctx context.Context, path string, clk clock.Clock) (*Store, error)
  // Close flushes buffered rows, stops the writer and closes the database.
  func (s *Store) Close() error
  // Write runs fn in a transaction on the writer goroutine. fn must not call
  // Write (or any Store method that writes) itself.
  func (s *Store) Write(ctx context.Context, fn func(tx *sql.Tx) error) error
  func (s *Store) GetSetting(ctx context.Context, key string) (string, bool, error)
  func (s *Store) SetSetting(ctx context.Context, key, value string) error
  ```

  `hub/ingest`（计划 3）

  ```go
  // Token prefixes.
  const (
  	PrefixDevice = "ovp_dev_"
  	PrefixEnroll = "ovp_enr_"
  	PrefixAPI    = "ovp_pat_"
  )
  // Hub accepts agent connections; it is an http.Handler mounted on /ws/agent.
  type Hub struct { /* … */ }
  // Options configures New.
  type Options struct {
  	Store          *store.Store
  	Clock          clock.Clock
  	ReportInterval time.Duration
  	HubVersion     string
  	OnReport       func(deviceID int64, tsMS int64, samples []*ovpv1.Sample)
  	OnProbe        func(deviceID int64, r *ovpv1.ProbeResult)
  	OnStatus       func(deviceID int64, online bool)
  }
  // Close tells every agent to go away.
  func (h *Hub) Close()
  // NewToken returns a random token "<prefix><43 base64url characters>" and
  // its hash; only the hash is stored.
  func NewToken(prefix string) (plain string, hash string)
  // HashToken returns the SHA-256 of plain in hexadecimal.
  func HashToken(plain string) string
  ```

  `hub/store`（本计划 Task 1）

  ```go
  // User is one row of the users table.
  type User struct {
  	ID                 int64
  	Username           string
  	PasswordHash       string
  	Role               string // admin | operator | viewer
  	TOTPSecretEnc      []byte // nil when two-step verification is off
  	MustChangePassword bool
  	Disabled           bool
  	Locale             string
  	CreatedAt          int64 // Unix milliseconds
  }

  // CreateFirstAdmin inserts the initial administrator only while the users
  // table is empty; otherwise it returns ErrConflict. The check and the insert
  // share one write transaction, so two concurrent setup requests cannot both win.
  func (s *Store) CreateFirstAdmin(ctx context.Context, username, passwordHash, locale string, nowMS int64) (int64, error)

  func (s *Store) UserByID(ctx context.Context, id int64) (*User, error)

  func (s *Store) UserByName(ctx context.Context, username string) (*User, error)

  func (s *Store) SetUserPassword(ctx context.Context, id int64, passwordHash string, mustChange bool) error

  // SetUserTOTP stores the sealed TOTP secret; nil turns two-step verification off.
  func (s *Store) SetUserTOTP(ctx context.Context, id int64, secretEnc []byte) error

  // UpdateUserAdmin changes role and/or disabled; nil leaves a field untouched.
  func (s *Store) UpdateUserAdmin(ctx context.Context, id int64, role *string, disabled *bool) error

  // DeleteSetting removes a settings key; a missing key is not an error.
  func (s *Store) DeleteSetting(ctx context.Context, key string) error

  // Session is one row of the sessions table. Only the SHA-256 of the cookie value is stored.
  type Session struct {
  	IDHash    string
  	UserID    int64
  	CreatedAt int64
  	ExpiresAt int64
  	IP        string
  	UserAgent string
  }

  func (s *Store) CreateSession(ctx context.Context, se Session) error

  func (s *Store) SessionByHash(ctx context.Context, idHash string) (*Session, error)

  func (s *Store) ExtendSession(ctx context.Context, idHash string, expiresAt int64) error

  // DeleteSession removes one session; a missing row is not an error.
  func (s *Store) DeleteSession(ctx context.Context, idHash string) error

  // DeleteUserSessions removes every session of the user except exceptHash ("" removes all).
  func (s *Store) DeleteUserSessions(ctx context.Context, userID int64, exceptHash string) error

  func (s *Store) DeleteExpiredSessions(ctx context.Context, nowMS int64) error

  // APIToken is one row of the api_tokens table (the hash is never read back).
  type APIToken struct {
  	ID         int64
  	UserID     int64
  	Name       string
  	Scope      string // read | write
  	ExpiresAt  *int64 // nil never expires
  	LastUsedAt *int64
  	CreatedAt  int64
  }

  func (s *Store) CreateAPIToken(ctx context.Context, userID int64, name, tokenHash, scope string, expiresAt *int64, nowMS int64) (int64, error)

  func (s *Store) ListAPITokens(ctx context.Context, userID int64) ([]APIToken, error)

  func (s *Store) APITokenByHash(ctx context.Context, tokenHash string) (*APIToken, error)

  func (s *Store) TouchAPIToken(ctx context.Context, id int64, nowMS int64) error
  ```

  `hub/auth`（本计划 Task 3）

  ```go
  const (
  	// PasswordIterations is the PBKDF2-SHA256 work factor for new hashes.
  	PasswordIterations = 600000
  	// MinPasswordLen and MaxPasswordLen are counted in characters (runes).
  	MinPasswordLen = 10
  	MaxPasswordLen = 256

  	saltLen = 16
  	keyLen  = 32
  	scheme  = "pbkdf2-sha256"
  )

  var (
  	ErrPasswordTooShort = errors.New("auth: password must be at least 10 characters")
  	ErrPasswordTooLong  = errors.New("auth: password must be at most 256 characters")
  )

  // ValidatePassword enforces the length policy.
  func ValidatePassword(pw string) error

  // HashPasswordCost is HashPassword with an explicit iteration count. Tests in
  // other packages use a small count to stay fast; production code must call
  // HashPassword.
  func HashPasswordCost(pw string, iterations int) (string, error)

  // VerifyPassword reports whether pw matches encoded. Malformed input yields false.
  func VerifyPassword(encoded, pw string) bool

  // NewTOTPSecret returns a random 160-bit secret in unpadded base32.
  func NewTOTPSecret() (string, error)

  // TOTPCode returns the RFC 6238 code (SHA-1, 6 digits, 30 s) for time t.
  func TOTPCode(secret string, t time.Time) (string, error)

  // VerifyTOTP accepts the code of the current time step and of one step either side.
  func VerifyTOTP(secret, code string, now time.Time) bool

  // TOTPURI builds the otpauth:// URI that authenticator apps read from a QR code.
  func TOTPURI(secret, issuer, username string) string

  // NewRecoveryCodes returns RecoveryCodeCount codes shaped "xxxxx-xxxxx"
  // (lower-case base32, 50 bits each) and their hashes for storage.
  func NewRecoveryCodes() (plain []string, hashes []string, err error)

  // HashRecoveryCode normalises (trim, lower-case) and returns the SHA-256 in hex.
  func HashRecoveryCode(code string) string
  ```

  `hub/auth`（本计划 Task 4）

  ```go
  // Role is a user role. Roles are ordered viewer < operator < admin.
  type Role string

  const (
  	RoleViewer   Role = "viewer"
  	RoleOperator Role = "operator"
  	RoleAdmin    Role = "admin"
  )

  // Principal is the authenticated caller of a request.
  type Principal struct {
  	UserID   int64
  	Username string
  	Role     Role
  	ViaToken bool
  	ReadOnly bool // API token with the read scope
  }

  const (
  	// LoginMaxFailures failures within LoginWindow lock a key for LoginLockout.
  	LoginMaxFailures = 5
  	LoginWindow      = 15 * time.Minute
  	LoginLockout     = 15 * time.Minute

  	limiterMaxKeys = 10000
  )

  // Limiter counts failed logins per key (an IP address or a user name) in memory.
  type Limiter struct {
  	clk clock.Clock
  	mu  sync.Mutex
  	m   map[string]*limiterEntry
  }

  type limiterEntry struct {
  	fails       []time.Time
  	lockedUntil time.Time
  }

  func NewLimiter(clk clock.Clock) *Limiter

  // Locked reports whether key is locked and, if so, until when.
  func (l *Limiter) Locked(key string) (until time.Time, locked bool)

  // Fail records one failure. It returns true when this failure is the one that locks the key.
  func (l *Limiter) Fail(key string) (lockedNow bool)

  // Reset forgets the failures of key (after a successful login).
  func (l *Limiter) Reset(key string)
  ```

- Produces（后续任务依赖的名字与类型；实现见各步骤的完整代码）:

  `hub/auth/service.go`

  ```go
  const (
  	// SessionCookie is the name of the session cookie.
  	SessionCookie = "ovp_session"
  	// SessionTTL is how long a session lives; it is renewed once less than half remains.
  	SessionTTL = 7 * 24 * time.Hour
  	// APITokenPrefix starts every personal API token.
  	APITokenPrefix = ingest.PrefixAPI

  	totpPendingTTL    = 10 * time.Minute
  	tokenTouchEvery   = time.Minute
  	recoveryKeyPrefix = "totp_recovery:"
  )
  var (
  	ErrUnauthenticated     = errors.New("auth: not authenticated")
  	ErrInvalidCredentials  = errors.New("auth: invalid username or password")
  	ErrTOTPRequired        = errors.New("auth: verification code required")
  	ErrInvalidTOTP         = errors.New("auth: invalid verification code")
  	ErrTOTPAlreadyEnabled  = errors.New("auth: two-step verification is already enabled")
  	ErrTOTPNotStarted      = errors.New("auth: two-step verification setup was not started or has expired")
  	ErrInvalidTokenRequest = errors.New("auth: invalid API token request")
  )
  type LockedError struct {
  	Until time.Time
  	// JustLocked is true on the failure that triggered the lockout, so the
  	// caller can raise the security notification exactly once.
  	JustLocked bool
  }
  func (e *LockedError) Error() string
  type Authenticated struct {
  	Principal Principal
  	User      *store.User
  	// SessionID is the cookie value for cookie sessions, empty for API tokens.
  	SessionID string
  	// RenewedUntil is non-zero when the session was extended and the cookie must be re-sent.
  	RenewedUntil time.Time
  }
  type Service struct {
  	// HashCost is the PBKDF2 iteration count for new password hashes.
  	// Tests lower it; production code leaves the default.
  	HashCost int
  	// Limiter throttles failed logins.
  	Limiter *Limiter

  	st  *store.Store
  	box *secret.Box
  	clk clock.Clock

  	mu      sync.Mutex
  	pending map[int64]pendingTOTP

  	dummyOnce sync.Once
  	dummyHash string
  }
  func NewService(st *store.Store, box *secret.Box, clk clock.Clock) *Service
  func HashSessionID(id string) string
  func (s *Service) CreateSession(ctx context.Context, userID int64, ip, userAgent string) (id string, expires time.Time, err error)
  func (s *Service) AuthenticateSession(ctx context.Context, id string) (*Authenticated, error)
  func (s *Service) Logout(ctx context.Context, id string) error
  func (s *Service) CreateAPIToken(ctx context.Context, userID int64, name, scope string, expiresAt *int64) (plain string, tok *store.APIToken, err error)
  func (s *Service) AuthenticateToken(ctx context.Context, plain string) (*Authenticated, error)
  func (s *Service) Authenticate(r *http.Request) (*Authenticated, error)
  type LoginResult struct {
  	SessionID string
  	Expires   time.Time
  	User      *store.User
  }
  func (s *Service) CheckLogin(ctx context.Context, username, password, code, ip string) (*store.User, error)
  func (s *Service) Login(ctx context.Context, username, password, code, ip, userAgent string) (*LoginResult, error)
  func (s *Service) ChangePassword(ctx context.Context, userID int64, current, next, keepSessionID string) error
  func (s *Service) SetPassword(ctx context.Context, userID int64, next string, mustChange bool) error
  func (s *Service) Hash(password string) (string, error)
  func (s *Service) BeginTOTP(ctx context.Context, userID int64) (secretB32, uri string, err error)
  func (s *Service) ConfirmTOTP(ctx context.Context, userID int64, code string) ([]string, error)
  func (s *Service) DisableTOTP(ctx context.Context, userID int64) error
  ```

**行为要点**

- **会话**：标识是 32 字节随机数的 base64url（43 个字符），Cookie 名 `ovp_session`，有效期 7 天。`AuthenticateSession` 在剩余时间不足一半（3.5 天）时把到期时间推到「现在 + 7 天」，并在返回值的 `RenewedUntil` 里告诉调用方重新下发 Cookie。过期或用户被禁用的会话当场删除并返回 `ErrUnauthenticated`。
- **API 令牌**：`ovp_pat_` 加 43 个字符，由 `ingest.NewToken(ingest.PrefixAPI)` 生成，库里存 `ingest.HashToken` 的结果。`scope` 只能是 `read` 或 `write`；`read` 令牌得到的 `Principal.ReadOnly` 为 `true`。认证成功后更新 `last_used_at`，但同一个令牌一分钟内最多写一次库。
- **`Authenticate(r)`**：请求带 `Authorization: Bearer …` 时只按令牌认证（哪怕同时带了 Cookie），否则按 Cookie。两者都没有或无效时返回 `ErrUnauthenticated`。
- **登录**顺序固定为：检查 `ip:` 和 `user:` 两个键是否已锁定 → 校验密码 → 需要时校验 TOTP 或恢复码 → 建会话。用户不存在时仍然做一次哈希计算，让响应时间不暴露用户名是否存在。密码正确但没带验证码返回 `ErrTOTPRequired`，**不计**失败；验证码错误返回 `ErrInvalidTOTP` 并计一次失败。登录成功只清 `user:` 键——清 `ip:` 键会让攻击者用自己的账号给同一地址「续命」。`CheckLogin` 是去掉最后「建会话」一步的同一套检查（限流、密码、TOTP 全都照做），返回通过校验的用户；`Login` 等于 `CheckLogin` 加清理过期会话加 `CreateSession`。`hub/api` 的登录路由调用 `CheckLogin`，会话由 `(*api.Server).StartSession` 统一建立（Task 10），这样浏览器拿到的每个会话都走同一条路径。
- **锁定**：触发或命中锁定时返回 `*LockedError`，`JustLocked` 为 `true` 表示这次失败刚好触发。被禁用的用户与密码错误得到同一个 `ErrInvalidCredentials`。
- **恢复码**：`code` 先按 TOTP 校验，不通过再按恢复码查；匹配后在同一个写事务里把它从 `settings` 的 `totp_recovery:<user_id>`（JSON 字符串数组）中删掉，所以一个恢复码只能用一次，并发使用也只有一个成功。
- **改密**：`ChangePassword` 校验旧密码后写入新哈希、清 `must_change_password`，并删掉该用户除 `keepSessionID` 之外的全部会话。`SetPassword` 是管理员重置和命令行救援用的：不校验旧密码，删掉全部会话。
- **TOTP 启用**分两步：`BeginTOTP` 生成密钥并只放在内存里（10 分钟有效），`ConfirmTOTP` 校验一次验证码后才把密钥用 `secret.Box` 加密写库，同时生成恢复码。进程重启会丢掉未确认的密钥，用户重新开始即可。
- `HashCost` 为 0 时用生产强度；`Limiter` 字段导出是为了让测试和 `hub/api` 能直接检查或替换它。`NewService` 的 `box` 允许为 `nil`，此时只有涉及 TOTP 密钥加解密的方法不可用（命令行救援命令就是这样用的）。

- [ ] **Step 1: 写失败的测试**

创建 `hub/auth/service_test.go`：

```go
package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

const testPassword = "correct-horse-battery"

type svcEnv struct {
	svc *Service
	st  *store.Store
	clk *clock.Fake
	uid int64 // user "root", role admin, password testPassword
}

func newSvcEnv(t *testing.T) *svcEnv {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))
	st, err := store.Open(ctx, filepath.Join(dir, "ovp.db"), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	box, err := secret.Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(st, box, clk)
	svc.HashCost = 1000
	hash, _ := svc.Hash(testPassword)
	uid, err := st.CreateFirstAdmin(ctx, "root", hash, "", clk.Now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	return &svcEnv{svc: svc, st: st, clk: clk, uid: uid}
}

func TestLoginCreatesSession(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	res, err := e.svc.Login(ctx, "root", testPassword, "", "10.0.0.9", "test-agent")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.SessionID) != 43 || res.User.ID != e.uid || !res.Expires.Equal(e.clk.Now().Add(7*24*time.Hour)) {
		t.Fatalf("LoginResult = %+v", res)
	}
	se, err := e.st.SessionByHash(ctx, HashSessionID(res.SessionID))
	if err != nil || se.IP != "10.0.0.9" || se.UserAgent != "test-agent" {
		t.Fatalf("stored session = %+v, %v", se, err)
	}
	if _, err := e.st.SessionByHash(ctx, res.SessionID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("the raw session id is stored in the database")
	}

	a, err := e.svc.AuthenticateSession(ctx, res.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	want := Principal{UserID: e.uid, Username: "root", Role: RoleAdmin}
	if a.Principal != want || a.SessionID != res.SessionID || !a.RenewedUntil.IsZero() {
		t.Fatalf("Authenticated = %+v", a)
	}
}

// CheckLogin runs every check of Login but leaves the session to the caller.
func TestCheckLoginStartsNoSession(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	countSessions := func() int {
		var n int
		if err := e.st.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	u, err := e.svc.CheckLogin(ctx, "root", testPassword, "", "10.0.0.9")
	if err != nil || u.ID != e.uid || u.Username != "root" {
		t.Fatalf("CheckLogin = %+v, %v", u, err)
	}
	if n := countSessions(); n != 0 {
		t.Fatalf("%d sessions after CheckLogin; want 0", n)
	}
	if _, err := e.svc.CheckLogin(ctx, "root", "wrong-password", "", "10.0.0.9"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password err = %v", err)
	}
	if _, err := e.svc.Login(ctx, "root", testPassword, "", "10.0.0.9", "ua"); err != nil {
		t.Fatal(err)
	}
	if n := countSessions(); n != 1 {
		t.Fatalf("%d sessions after Login; want 1", n)
	}
}

func TestLoginRejectsBadCredentials(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	if _, err := e.svc.Login(ctx, "root", "wrong-password", "", "10.0.0.9", ""); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password err = %v", err)
	}
	if _, err := e.svc.Login(ctx, "nobody", testPassword, "", "10.0.0.9", ""); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("unknown user err = %v", err)
	}
	disabled := true
	e.st.UpdateUserAdmin(ctx, e.uid, nil, &disabled)
	if _, err := e.svc.Login(ctx, "root", testPassword, "", "10.0.0.9", ""); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("disabled user err = %v", err)
	}
}

func TestLoginLockout(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	for i := 1; i <= 4; i++ {
		if _, err := e.svc.Login(ctx, "root", "bad", "", "10.0.0.9", ""); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d err = %v", i, err)
		}
	}
	_, err := e.svc.Login(ctx, "root", "bad", "", "10.0.0.9", "")
	var locked *LockedError
	if !errors.As(err, &locked) || !locked.JustLocked || !locked.Until.Equal(e.clk.Now().Add(15*time.Minute)) {
		t.Fatalf("5th failure err = %#v", err)
	}
	// Even the right password is refused while locked, from any address.
	_, err = e.svc.Login(ctx, "root", testPassword, "", "10.0.0.77", "")
	if !errors.As(err, &locked) || locked.JustLocked {
		t.Fatalf("locked login err = %#v", err)
	}
	// The address is locked too, whatever the user name.
	if _, err = e.svc.Login(ctx, "other", "x", "", "10.0.0.9", ""); !errors.As(err, &locked) {
		t.Fatalf("locked address err = %v", err)
	}
	e.clk.Advance(15 * time.Minute)
	if _, err := e.svc.Login(ctx, "root", testPassword, "", "10.0.0.9", ""); err != nil {
		t.Fatalf("login after lockout: %v", err)
	}
}

func TestSuccessfulLoginResetsUserCounter(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	for i := 0; i < 4; i++ {
		e.svc.Login(ctx, "root", "bad", "", "10.0.0.1", "")
	}
	if _, err := e.svc.Login(ctx, "root", testPassword, "", "10.0.0.2", ""); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		if _, err := e.svc.Login(ctx, "root", "bad", "", "10.0.0.3", ""); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d after reset err = %v", i+1, err)
		}
	}
}

func TestSessionExpiryAndRenewal(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	id, _, err := e.svc.CreateSession(ctx, e.uid, "ip", "ua")
	if err != nil {
		t.Fatal(err)
	}

	e.clk.Advance(84 * time.Hour) // exactly half: 3.5 days remain, no renewal yet
	a, err := e.svc.AuthenticateSession(ctx, id)
	if err != nil || !a.RenewedUntil.IsZero() {
		t.Fatalf("at 3.5 days: %+v, %v", a, err)
	}
	e.clk.Advance(time.Second) // less than 3.5 days remain
	a, err = e.svc.AuthenticateSession(ctx, id)
	if err != nil || !a.RenewedUntil.Equal(e.clk.Now().Add(7*24*time.Hour)) {
		t.Fatalf("renewal: %+v, %v", a, err)
	}
	se, _ := e.st.SessionByHash(ctx, HashSessionID(id))
	if se.ExpiresAt != a.RenewedUntil.UnixMilli() {
		t.Fatalf("stored expiry %d; want %d", se.ExpiresAt, a.RenewedUntil.UnixMilli())
	}

	e.clk.Advance(7 * 24 * time.Hour)
	if _, err := e.svc.AuthenticateSession(ctx, id); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("expired session err = %v", err)
	}
	if _, err := e.st.SessionByHash(ctx, HashSessionID(id)); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("expired session row was not deleted")
	}
	if _, err := e.svc.AuthenticateSession(ctx, ""); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("empty id err = %v", err)
	}
}

func TestLogoutAndDisabledUser(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	id, _, _ := e.svc.CreateSession(ctx, e.uid, "ip", "ua")
	other, _, _ := e.svc.CreateSession(ctx, e.uid, "ip", "ua")
	if err := e.svc.Logout(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.AuthenticateSession(ctx, id); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("after logout err = %v", err)
	}
	disabled := true
	e.st.UpdateUserAdmin(ctx, e.uid, nil, &disabled)
	if _, err := e.svc.AuthenticateSession(ctx, other); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("disabled user err = %v", err)
	}
}

func TestAPITokens(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	exp := e.clk.Now().Add(time.Hour).UnixMilli()
	plain, tok, err := e.svc.CreateAPIToken(ctx, e.uid, "widget", "read", &exp)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(plain, "ovp_pat_") || len(plain) != 8+43 || tok.Name != "widget" || tok.Scope != "read" || tok.ID == 0 {
		t.Fatalf("token = %q, %+v", plain, tok)
	}
	a, err := e.svc.AuthenticateToken(ctx, plain)
	if err != nil {
		t.Fatal(err)
	}
	want := Principal{UserID: e.uid, Username: "root", Role: RoleAdmin, ViaToken: true, ReadOnly: true}
	if a.Principal != want || a.SessionID != "" {
		t.Fatalf("Authenticated = %+v", a)
	}
	list, _ := e.st.ListAPITokens(ctx, e.uid)
	if list[0].LastUsedAt == nil || *list[0].LastUsedAt != e.clk.Now().UnixMilli() {
		t.Fatalf("last_used_at = %v", list[0].LastUsedAt)
	}

	rw, _, _ := e.svc.CreateAPIToken(ctx, e.uid, "bot", "write", nil)
	if a, _ = e.svc.AuthenticateToken(ctx, rw); a == nil || a.Principal.ReadOnly || !a.Principal.ViaToken {
		t.Fatalf("write token principal = %+v", a)
	}

	e.clk.Advance(time.Hour)
	if _, err := e.svc.AuthenticateToken(ctx, plain); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("expired token err = %v", err)
	}
	for _, bad := range []string{"", "ovp_pat_unknown", "ovp_dev_" + plain[8:]} {
		if _, err := e.svc.AuthenticateToken(ctx, bad); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("AuthenticateToken(%q) err = %v", bad, err)
		}
	}

	past := e.clk.Now().UnixMilli()
	for _, c := range []struct {
		name, scope string
		exp         *int64
	}{{"", "read", nil}, {"x", "admin", nil}, {"x", "read", &past}, {strings.Repeat("n", 65), "read", nil}} {
		if _, _, err := e.svc.CreateAPIToken(ctx, e.uid, c.name, c.scope, c.exp); !errors.Is(err, ErrInvalidTokenRequest) {
			t.Errorf("CreateAPIToken(%q, %q) err = %v", c.name, c.scope, err)
		}
	}
}

func TestAuthenticateRequest(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	sid, _, _ := e.svc.CreateSession(ctx, e.uid, "ip", "ua")
	tok, _, _ := e.svc.CreateAPIToken(ctx, e.uid, "bot", "write", nil)

	req := func(cookie, authz string) *http.Request {
		r := httptest.NewRequest("GET", "/api/v1/me", nil)
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: SessionCookie, Value: cookie})
		}
		if authz != "" {
			r.Header.Set("Authorization", authz)
		}
		return r
	}
	if a, err := e.svc.Authenticate(req(sid, "")); err != nil || a.Principal.ViaToken {
		t.Fatalf("cookie: %+v, %v", a, err)
	}
	if a, err := e.svc.Authenticate(req("", "Bearer "+tok)); err != nil || !a.Principal.ViaToken {
		t.Fatalf("bearer: %+v, %v", a, err)
	}
	if a, err := e.svc.Authenticate(req("", "bearer "+tok)); err != nil || !a.Principal.ViaToken {
		t.Fatalf("lower-case scheme: %+v, %v", a, err)
	}
	// A bad Authorization header never falls back to the cookie.
	for _, authz := range []string{"Bearer ovp_pat_nope", "Basic abc", "Bearer"} {
		if _, err := e.svc.Authenticate(req(sid, authz)); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("Authorization %q err = %v", authz, err)
		}
	}
	if _, err := e.svc.Authenticate(req("", "")); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("anonymous err = %v", err)
	}
}

func TestTOTPEnrolmentAndLogin(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()

	if _, err := e.svc.ConfirmTOTP(ctx, e.uid, "000000"); !errors.Is(err, ErrTOTPNotStarted) {
		t.Fatalf("confirm before begin err = %v", err)
	}
	secretB32, uri, err := e.svc.BeginTOTP(ctx, e.uid)
	if err != nil || !strings.HasPrefix(uri, "otpauth://totp/OmniViewPlus:root?") || !strings.Contains(uri, "secret="+secretB32) {
		t.Fatalf("BeginTOTP = %q, %q, %v", secretB32, uri, err)
	}
	if _, err := e.svc.ConfirmTOTP(ctx, e.uid, "000000"); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("wrong code err = %v", err)
	}
	code, _ := TOTPCode(secretB32, e.clk.Now())
	recovery, err := e.svc.ConfirmTOTP(ctx, e.uid, code)
	if err != nil || len(recovery) != 8 {
		t.Fatalf("ConfirmTOTP = %v, %v", recovery, err)
	}
	u, _ := e.st.UserByID(ctx, e.uid)
	if u.TOTPSecretEnc == nil || strings.Contains(string(u.TOTPSecretEnc), secretB32) {
		t.Fatal("TOTP secret is missing or stored in clear text")
	}
	raw, ok, _ := e.st.GetSetting(ctx, "totp_recovery:1")
	if !ok || strings.Contains(raw, recovery[0]) {
		t.Fatalf("recovery codes setting = %q, %v (must hold hashes only)", raw, ok)
	}
	if _, _, err := e.svc.BeginTOTP(ctx, e.uid); !errors.Is(err, ErrTOTPAlreadyEnabled) {
		t.Fatalf("second begin err = %v", err)
	}

	if _, err := e.svc.Login(ctx, "root", testPassword, "", "ip", ""); !errors.Is(err, ErrTOTPRequired) {
		t.Fatalf("login without code err = %v", err)
	}
	if _, err := e.svc.Login(ctx, "root", testPassword, "000000", "ip", ""); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("login with wrong code err = %v", err)
	}
	if _, err := e.svc.Login(ctx, "root", testPassword, code, "ip", ""); err != nil {
		t.Fatalf("login with code: %v", err)
	}
	// A recovery code works exactly once.
	if _, err := e.svc.Login(ctx, "root", testPassword, strings.ToUpper(recovery[3]), "ip", ""); err != nil {
		t.Fatalf("login with recovery code: %v", err)
	}
	if _, err := e.svc.Login(ctx, "root", testPassword, recovery[3], "ip", ""); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("reused recovery code err = %v", err)
	}

	if err := e.svc.DisableTOTP(ctx, e.uid); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := e.st.GetSetting(ctx, "totp_recovery:1"); ok {
		t.Fatal("recovery codes survived DisableTOTP")
	}
	if _, err := e.svc.Login(ctx, "root", testPassword, "", "ip", ""); err != nil {
		t.Fatalf("login after disabling TOTP: %v", err)
	}
}

func TestPendingTOTPExpires(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	secretB32, _, _ := e.svc.BeginTOTP(ctx, e.uid)
	e.clk.Advance(10 * time.Minute)
	code, _ := TOTPCode(secretB32, e.clk.Now())
	if _, err := e.svc.ConfirmTOTP(ctx, e.uid, code); !errors.Is(err, ErrTOTPNotStarted) {
		t.Fatalf("expired pending secret err = %v", err)
	}
}

func TestChangeAndSetPassword(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	keep, _, _ := e.svc.CreateSession(ctx, e.uid, "ip", "ua")
	drop, _, _ := e.svc.CreateSession(ctx, e.uid, "ip", "ua")

	if err := e.svc.ChangePassword(ctx, e.uid, "wrong", "new-password-123", keep); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong current password err = %v", err)
	}
	if err := e.svc.ChangePassword(ctx, e.uid, testPassword, "short", keep); !errors.Is(err, ErrPasswordTooShort) {
		t.Fatalf("short password err = %v", err)
	}
	e.st.SetUserPassword(ctx, e.uid, mustHash(t, e, testPassword), true)
	if err := e.svc.ChangePassword(ctx, e.uid, testPassword, "new-password-123", keep); err != nil {
		t.Fatal(err)
	}
	u, _ := e.st.UserByID(ctx, e.uid)
	if !VerifyPassword(u.PasswordHash, "new-password-123") || u.MustChangePassword {
		t.Fatalf("user after change = %+v", u)
	}
	if _, err := e.svc.AuthenticateSession(ctx, keep); err != nil {
		t.Fatalf("current session was ended: %v", err)
	}
	if _, err := e.svc.AuthenticateSession(ctx, drop); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("other session survived: %v", err)
	}

	if err := e.svc.SetPassword(ctx, e.uid, "short", true); !errors.Is(err, ErrPasswordTooShort) {
		t.Fatalf("SetPassword short err = %v", err)
	}
	if err := e.svc.SetPassword(ctx, e.uid, "temporary-pass-1", true); err != nil {
		t.Fatal(err)
	}
	u, _ = e.st.UserByID(ctx, e.uid)
	if !VerifyPassword(u.PasswordHash, "temporary-pass-1") || !u.MustChangePassword {
		t.Fatalf("user after reset = %+v", u)
	}
	if _, err := e.svc.AuthenticateSession(ctx, keep); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("SetPassword kept a session alive")
	}
}

func mustHash(t *testing.T, e *svcEnv, pw string) string {
	t.Helper()
	h, err := e.svc.Hash(pw)
	if err != nil {
		t.Fatal(err)
	}
	return h
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/auth/`

Expected: 编译失败（被测代码还不存在），输出类似：

```
hub/auth/service_test.go:21:7: undefined: Service
hub/auth/service_test.go:41:9: undefined: NewService
hub/auth/service_test.go:61:37: undefined: HashSessionID
...
FAIL	github.com/tsix2019/omniviewplus/hub/auth [build failed]
```

- [ ] **Step 3: 写实现**

创建 `hub/auth/service.go`：

```go
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

const (
	// SessionCookie is the name of the session cookie.
	SessionCookie = "ovp_session"
	// SessionTTL is how long a session lives; it is renewed once less than half remains.
	SessionTTL = 7 * 24 * time.Hour
	// APITokenPrefix starts every personal API token.
	APITokenPrefix = ingest.PrefixAPI

	totpPendingTTL    = 10 * time.Minute
	tokenTouchEvery   = time.Minute
	recoveryKeyPrefix = "totp_recovery:"
)

var (
	ErrUnauthenticated     = errors.New("auth: not authenticated")
	ErrInvalidCredentials  = errors.New("auth: invalid username or password")
	ErrTOTPRequired        = errors.New("auth: verification code required")
	ErrInvalidTOTP         = errors.New("auth: invalid verification code")
	ErrTOTPAlreadyEnabled  = errors.New("auth: two-step verification is already enabled")
	ErrTOTPNotStarted      = errors.New("auth: two-step verification setup was not started or has expired")
	ErrInvalidTokenRequest = errors.New("auth: invalid API token request")
)

// LockedError is returned by Login while the IP address or user name is locked out.
type LockedError struct {
	Until time.Time
	// JustLocked is true on the failure that triggered the lockout, so the
	// caller can raise the security notification exactly once.
	JustLocked bool
}

func (e *LockedError) Error() string { return "auth: too many failed logins, locked" }

// Authenticated is the result of authenticating a request.
type Authenticated struct {
	Principal Principal
	User      *store.User
	// SessionID is the cookie value for cookie sessions, empty for API tokens.
	SessionID string
	// RenewedUntil is non-zero when the session was extended and the cookie must be re-sent.
	RenewedUntil time.Time
}

// Service ties the users, sessions and api_tokens tables to the auth primitives.
type Service struct {
	// HashCost is the PBKDF2 iteration count for new password hashes.
	// Tests lower it; production code leaves the default.
	HashCost int
	// Limiter throttles failed logins.
	Limiter *Limiter

	st  *store.Store
	box *secret.Box
	clk clock.Clock

	mu      sync.Mutex
	pending map[int64]pendingTOTP

	dummyOnce sync.Once
	dummyHash string
}

type pendingTOTP struct {
	secret  string
	expires time.Time
}

func NewService(st *store.Store, box *secret.Box, clk clock.Clock) *Service {
	return &Service{
		HashCost: PasswordIterations,
		Limiter:  NewLimiter(clk),
		st:       st,
		box:      box,
		clk:      clk,
		pending:  map[int64]pendingTOTP{},
	}
}

// HashSessionID returns the value stored in sessions.id_hash for a cookie value.
func HashSessionID(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])
}

func (s *Service) principalOf(u *store.User) Principal {
	return Principal{UserID: u.ID, Username: u.Username, Role: Role(u.Role)}
}

// ---------- sessions ----------

// CreateSession starts a session and returns the cookie value (32 random bytes, base64url).
func (s *Service) CreateSession(ctx context.Context, userID int64, ip, userAgent string) (id string, expires time.Time, err error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", time.Time{}, err
	}
	id = base64.RawURLEncoding.EncodeToString(raw)
	now := s.clk.Now()
	expires = now.Add(SessionTTL)
	if len(userAgent) > 255 {
		userAgent = userAgent[:255]
	}
	err = s.st.CreateSession(ctx, store.Session{
		IDHash: HashSessionID(id), UserID: userID,
		CreatedAt: now.UnixMilli(), ExpiresAt: expires.UnixMilli(), IP: ip, UserAgent: userAgent,
	})
	return id, expires, err
}

// AuthenticateSession resolves a cookie value. It extends the session when
// less than half of SessionTTL remains.
func (s *Service) AuthenticateSession(ctx context.Context, id string) (*Authenticated, error) {
	if id == "" {
		return nil, ErrUnauthenticated
	}
	hash := HashSessionID(id)
	se, err := s.st.SessionByHash(ctx, hash)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrUnauthenticated
	}
	if err != nil {
		return nil, err
	}
	now := s.clk.Now()
	if se.ExpiresAt <= now.UnixMilli() {
		_ = s.st.DeleteSession(ctx, hash)
		return nil, ErrUnauthenticated
	}
	u, err := s.st.UserByID(ctx, se.UserID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrUnauthenticated
	}
	if err != nil {
		return nil, err
	}
	if u.Disabled {
		return nil, ErrUnauthenticated
	}
	a := &Authenticated{Principal: s.principalOf(u), User: u, SessionID: id}
	if time.UnixMilli(se.ExpiresAt).Sub(now) < SessionTTL/2 {
		until := now.Add(SessionTTL)
		if err := s.st.ExtendSession(ctx, hash, until.UnixMilli()); err != nil {
			return nil, err
		}
		a.RenewedUntil = until
	}
	return a, nil
}

// Logout deletes the session behind a cookie value.
func (s *Service) Logout(ctx context.Context, id string) error {
	if id == "" {
		return nil
	}
	return s.st.DeleteSession(ctx, HashSessionID(id))
}

// ---------- API tokens ----------

// CreateAPIToken issues "ovp_pat_<43 chars>". scope is "read" or "write";
// expiresAt (Unix ms) may be nil for a token that never expires.
func (s *Service) CreateAPIToken(ctx context.Context, userID int64, name, scope string, expiresAt *int64) (plain string, tok *store.APIToken, err error) {
	now := s.clk.Now().UnixMilli()
	if name == "" || len(name) > 64 || (scope != "read" && scope != "write") || (expiresAt != nil && *expiresAt <= now) {
		return "", nil, ErrInvalidTokenRequest
	}
	plain, hash := ingest.NewToken(APITokenPrefix)
	id, err := s.st.CreateAPIToken(ctx, userID, name, hash, scope, expiresAt, now)
	if err != nil {
		return "", nil, err
	}
	return plain, &store.APIToken{ID: id, UserID: userID, Name: name, Scope: scope, ExpiresAt: expiresAt, CreatedAt: now}, nil
}

// AuthenticateToken resolves a personal API token.
func (s *Service) AuthenticateToken(ctx context.Context, plain string) (*Authenticated, error) {
	if !strings.HasPrefix(plain, APITokenPrefix) {
		return nil, ErrUnauthenticated
	}
	tok, err := s.st.APITokenByHash(ctx, ingest.HashToken(plain))
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrUnauthenticated
	}
	if err != nil {
		return nil, err
	}
	now := s.clk.Now()
	if tok.ExpiresAt != nil && *tok.ExpiresAt <= now.UnixMilli() {
		return nil, ErrUnauthenticated
	}
	u, err := s.st.UserByID(ctx, tok.UserID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrUnauthenticated
	}
	if err != nil {
		return nil, err
	}
	if u.Disabled {
		return nil, ErrUnauthenticated
	}
	if tok.LastUsedAt == nil || now.Sub(time.UnixMilli(*tok.LastUsedAt)) >= tokenTouchEvery {
		_ = s.st.TouchAPIToken(ctx, tok.ID, now.UnixMilli())
	}
	p := s.principalOf(u)
	p.ViaToken = true
	p.ReadOnly = tok.Scope == "read"
	return &Authenticated{Principal: p, User: u}, nil
}

// Authenticate resolves the caller of r: a Bearer API token if an
// Authorization header is present, otherwise the session cookie.
func (s *Service) Authenticate(r *http.Request) (*Authenticated, error) {
	if h := r.Header.Get("Authorization"); h != "" {
		scheme, tok, ok := strings.Cut(h, " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") {
			return nil, ErrUnauthenticated
		}
		return s.AuthenticateToken(r.Context(), strings.TrimSpace(tok))
	}
	c, err := r.Cookie(SessionCookie)
	if err != nil {
		return nil, ErrUnauthenticated
	}
	return s.AuthenticateSession(r.Context(), c.Value)
}

// ---------- login ----------

// LoginResult is returned by a successful Login.
type LoginResult struct {
	SessionID string
	Expires   time.Time
	User      *store.User
}

func (s *Service) dummy() string {
	s.dummyOnce.Do(func() { s.dummyHash, _ = HashPasswordCost("dummy-password-for-timing", s.HashCost) })
	return s.dummyHash
}

// Login checks the password and, when two-step verification is on, the TOTP
// or recovery code, then starts a session. Errors: *LockedError,
// ErrInvalidCredentials, ErrTOTPRequired, ErrInvalidTOTP.
func (s *Service) Login(ctx context.Context, username, password, code, ip, userAgent string) (*LoginResult, error) {
	u, err := s.CheckLogin(ctx, username, password, code, ip)
	if err != nil {
		return nil, err
	}
	_ = s.st.DeleteExpiredSessions(ctx, s.clk.Now().UnixMilli())
	id, expires, err := s.CreateSession(ctx, u.ID, ip, userAgent)
	if err != nil {
		return nil, err
	}
	return &LoginResult{SessionID: id, Expires: expires, User: u}, nil
}

// CheckLogin is Login without the session: it applies the lockout, checks
// the password and the second factor, resets the user's failure counter on
// success and returns the user. The caller starts the session (the HTTP API
// does so with (*api.Server).StartSession). Errors: *LockedError,
// ErrInvalidCredentials, ErrTOTPRequired, ErrInvalidTOTP.
func (s *Service) CheckLogin(ctx context.Context, username, password, code, ip string) (*store.User, error) {
	keys := []string{"ip:" + ip, "user:" + strings.ToLower(username)}
	for _, k := range keys {
		if until, locked := s.Limiter.Locked(k); locked {
			return nil, &LockedError{Until: until}
		}
	}
	fail := func(reason error) error {
		lockedNow := false
		for _, k := range keys {
			if s.Limiter.Fail(k) {
				lockedNow = true
			}
		}
		if lockedNow {
			return &LockedError{Until: s.clk.Now().Add(LoginLockout), JustLocked: true}
		}
		return reason
	}

	u, err := s.st.UserByName(ctx, username)
	if errors.Is(err, store.ErrNotFound) {
		VerifyPassword(s.dummy(), password) // keep timing independent of whether the user exists
		return nil, fail(ErrInvalidCredentials)
	}
	if err != nil {
		return nil, err
	}
	if !VerifyPassword(u.PasswordHash, password) || u.Disabled {
		return nil, fail(ErrInvalidCredentials)
	}
	if u.TOTPSecretEnc != nil {
		if code == "" {
			return nil, ErrTOTPRequired
		}
		ok, err := s.checkSecondFactor(ctx, u, code)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fail(ErrInvalidTOTP)
		}
	}
	s.Limiter.Reset(keys[1])
	return u, nil
}

func (s *Service) checkSecondFactor(ctx context.Context, u *store.User, code string) (bool, error) {
	code = strings.TrimSpace(code)
	secretRaw, err := s.box.Unseal(u.TOTPSecretEnc)
	if err != nil {
		return false, fmt.Errorf("auth: unseal TOTP secret: %w", err)
	}
	if VerifyTOTP(string(secretRaw), code, s.clk.Now()) {
		return true, nil
	}
	return s.consumeRecoveryCode(ctx, u.ID, code)
}

// consumeRecoveryCode removes the matching hash from settings in one write
// transaction, so a recovery code works exactly once.
func (s *Service) consumeRecoveryCode(ctx context.Context, userID int64, code string) (bool, error) {
	want := HashRecoveryCode(code)
	key := recoveryKeyPrefix + strconv.FormatInt(userID, 10)
	used := false
	err := s.st.Write(ctx, func(tx *sql.Tx) error {
		var raw string
		err := tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		var hashes []string
		if err := json.Unmarshal([]byte(raw), &hashes); err != nil {
			return nil
		}
		rest := hashes[:0]
		for _, h := range hashes {
			if !used && h == want {
				used = true
				continue
			}
			rest = append(rest, h)
		}
		if !used {
			return nil
		}
		out, _ := json.Marshal(rest)
		_, err = tx.ExecContext(ctx, `UPDATE settings SET value = ? WHERE key = ?`, string(out), key)
		return err
	})
	return used && err == nil, err
}

// ---------- passwords ----------

// ChangePassword verifies the current password, stores the new one, clears
// must_change_password and ends every other session of the user.
func (s *Service) ChangePassword(ctx context.Context, userID int64, current, next, keepSessionID string) error {
	u, err := s.st.UserByID(ctx, userID)
	if err != nil {
		return err
	}
	if !VerifyPassword(u.PasswordHash, current) {
		return ErrInvalidCredentials
	}
	if err := ValidatePassword(next); err != nil {
		return err
	}
	hash, err := HashPasswordCost(next, s.HashCost)
	if err != nil {
		return err
	}
	if err := s.st.SetUserPassword(ctx, userID, hash, false); err != nil {
		return err
	}
	keep := ""
	if keepSessionID != "" {
		keep = HashSessionID(keepSessionID)
	}
	return s.st.DeleteUserSessions(ctx, userID, keep)
}

// SetPassword overwrites a password without knowing the old one (admin or
// command-line reset) and ends all sessions of the user.
func (s *Service) SetPassword(ctx context.Context, userID int64, next string, mustChange bool) error {
	if err := ValidatePassword(next); err != nil {
		return err
	}
	hash, err := HashPasswordCost(next, s.HashCost)
	if err != nil {
		return err
	}
	if err := s.st.SetUserPassword(ctx, userID, hash, mustChange); err != nil {
		return err
	}
	return s.st.DeleteUserSessions(ctx, userID, "")
}

// Hash hashes a password with the service's cost after checking the length policy.
func (s *Service) Hash(password string) (string, error) {
	if err := ValidatePassword(password); err != nil {
		return "", err
	}
	return HashPasswordCost(password, s.HashCost)
}

// ---------- TOTP enrolment ----------

// BeginTOTP generates a secret and keeps it in memory for 10 minutes until ConfirmTOTP.
func (s *Service) BeginTOTP(ctx context.Context, userID int64) (secretB32, uri string, err error) {
	u, err := s.st.UserByID(ctx, userID)
	if err != nil {
		return "", "", err
	}
	if u.TOTPSecretEnc != nil {
		return "", "", ErrTOTPAlreadyEnabled
	}
	secretB32, err = NewTOTPSecret()
	if err != nil {
		return "", "", err
	}
	s.mu.Lock()
	s.pending[userID] = pendingTOTP{secret: secretB32, expires: s.clk.Now().Add(totpPendingTTL)}
	s.mu.Unlock()
	return secretB32, TOTPURI(secretB32, meta.Name, u.Username), nil
}

// ConfirmTOTP checks a code against the pending secret, enables two-step
// verification and returns the recovery codes (shown to the user once).
func (s *Service) ConfirmTOTP(ctx context.Context, userID int64, code string) ([]string, error) {
	s.mu.Lock()
	p, ok := s.pending[userID]
	s.mu.Unlock()
	now := s.clk.Now()
	if !ok || !now.Before(p.expires) {
		return nil, ErrTOTPNotStarted
	}
	if !VerifyTOTP(p.secret, strings.TrimSpace(code), now) {
		return nil, ErrInvalidTOTP
	}
	sealed, err := s.box.Seal([]byte(p.secret))
	if err != nil {
		return nil, err
	}
	plain, hashes, err := NewRecoveryCodes()
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(hashes)
	if err := s.st.SetSetting(ctx, recoveryKeyPrefix+strconv.FormatInt(userID, 10), string(raw)); err != nil {
		return nil, err
	}
	if err := s.st.SetUserTOTP(ctx, userID, sealed); err != nil {
		return nil, err
	}
	s.mu.Lock()
	delete(s.pending, userID)
	s.mu.Unlock()
	return plain, nil
}

// DisableTOTP turns two-step verification off and discards the recovery codes.
func (s *Service) DisableTOTP(ctx context.Context, userID int64) error {
	if err := s.st.SetUserTOTP(ctx, userID, nil); err != nil {
		return err
	}
	return s.st.DeleteSetting(ctx, recoveryKeyPrefix+strconv.FormatInt(userID, 10))
}
```

- [ ] **Step 4: 运行测试，确认通过**

Run: `go test ./hub/auth/`

Expected: `ok  	github.com/tsix2019/omniviewplus/hub/auth	<耗时>`，没有 `FAIL`。

Run: `go vet ./hub/auth/`

Expected: 没有任何输出。

- [ ] **Step 5: 提交**

```bash
git add hub/auth/service_test.go hub/auth/service.go
git commit -m "feat(auth): add session, API token, login and TOTP service"
```

---

### Task 6: 实时通道：事件总线

规格第 12、19 节的进程内发布订阅。发布方（接入回调、告警引擎）永远不会被慢的订阅者拖住。

**Files:**
- Create: `hub/stream/bus.go`
- Test: `hub/stream/bus_test.go`

**Interfaces:**
- Consumes: 无（只用标准库）。

- Produces（后续任务依赖的名字与类型；实现见各步骤的完整代码）:

  `hub/stream/bus.go`

  ```go
  type Event struct {
  	Topic, Name string
  	Data        []byte
  }
  type Bus struct {
  	mu     sync.RWMutex
  	subs   map[*subscriber]struct{}
  	counts map[string]int
  	onSub  func(topic string)
  }
  func NewBus() *Bus
  func (b *Bus) Publish(topic, name string, data any)
  func (b *Bus) Subscribe(topics []string) (<-chan Event, func())
  func (b *Bus) HasSubscribers(topic string) bool
  func (b *Bus) Topics() []string
  func (b *Bus) OnSubscribe(fn func(topic string))
  ```

  `hub/stream/bus_test.go`

  ```go
  func recv(t *testing.T, ch <-chan Event) Event
  ```

**行为要点**

- `Publish` 先把 `data` 序列化成 JSON 再分发；没有订阅者的主题直接返回，不做序列化。序列化失败记一条日志并丢弃事件。
- 每个订阅者一个容量 64 的缓冲；缓冲满时丢掉**最旧**的一条再放入新的，所以慢订阅者看到的是最近的 64 条。
- `Subscribe` 返回的取消函数可以重复调用；取消后通道被关闭，SSE 写出循环据此退出。
- 规格之外新增两个方法，都是给 Task 7 的桥用的：`Topics()` 返回当前至少有一个订阅者的主题（桥每 60 秒据此给被查看的设备续期加速上报），`OnSubscribe(fn)` 登记一个「有新订阅时」的回调（只保留最后登记的一个）（桥据此在用户打开设备页的那一刻立即加速，而不是等下一个 60 秒）。回调在 `Subscribe` 返回之前、不持有总线锁的情况下逐个主题调用。

- [ ] **Step 1: 写失败的测试**

创建 `hub/stream/bus_test.go`：

```go
package stream

import (
	"fmt"
	"reflect"
	"sync"
	"testing"
)

func recv(t *testing.T, ch <-chan Event) Event {
	t.Helper()
	select {
	case ev, ok := <-ch:
		if !ok {
			t.Fatal("channel closed")
		}
		return ev
	default:
		t.Fatal("no event buffered")
		return Event{}
	}
}

func TestBusDeliversByTopic(t *testing.T) {
	b := NewBus()
	overview, cancelO := b.Subscribe([]string{"overview"})
	defer cancelO()
	both, cancelB := b.Subscribe([]string{"overview", "device:7"})
	defer cancelB()

	b.Publish("overview", "device.status", map[string]any{"id": 7, "online": true})
	b.Publish("device:7", "metrics", map[string]any{"ts": 1})
	b.Publish("alerts", "alert.fired", map[string]any{"id": 1}) // nobody listens

	ev := recv(t, overview)
	if ev.Topic != "overview" || ev.Name != "device.status" || string(ev.Data) != `{"id":7,"online":true}` {
		t.Fatalf("event = %+v (%s)", ev, ev.Data)
	}
	if len(overview) != 0 {
		t.Fatalf("overview subscriber got %d extra events", len(overview))
	}
	if ev := recv(t, both); ev.Name != "device.status" {
		t.Fatalf("first event = %+v", ev)
	}
	if ev := recv(t, both); ev.Topic != "device:7" || ev.Name != "metrics" {
		t.Fatalf("second event = %+v", ev)
	}
}

func TestBusDropsOldestWhenFull(t *testing.T) {
	b := NewBus()
	ch, cancel := b.Subscribe([]string{"overview"})
	defer cancel()
	for i := 0; i < 70; i++ {
		b.Publish("overview", "n", i)
	}
	if len(ch) != 64 {
		t.Fatalf("buffered %d events; want 64", len(ch))
	}
	if ev := recv(t, ch); string(ev.Data) != "6" {
		t.Fatalf("oldest kept event = %s; want 6 (0–5 dropped)", ev.Data)
	}
	var last Event
	for len(ch) > 0 {
		last = <-ch
	}
	if string(last.Data) != "69" {
		t.Fatalf("newest event = %s; want 69", last.Data)
	}
}

func TestBusSubscriberTracking(t *testing.T) {
	b := NewBus()
	if b.HasSubscribers("device:1") {
		t.Fatal("empty bus reports subscribers")
	}
	ch1, cancel1 := b.Subscribe([]string{"device:1", "alerts"})
	_, cancel2 := b.Subscribe([]string{"device:1", "device:1"}) // duplicates count once
	if !b.HasSubscribers("device:1") || !b.HasSubscribers("alerts") || b.HasSubscribers("overview") {
		t.Fatal("HasSubscribers is wrong")
	}
	if got := b.Topics(); !reflect.DeepEqual(got, []string{"alerts", "device:1"}) {
		t.Fatalf("Topics = %v", got)
	}
	cancel1()
	cancel1() // idempotent
	if _, ok := <-ch1; ok {
		t.Fatal("channel not closed by cancel")
	}
	if !b.HasSubscribers("device:1") || b.HasSubscribers("alerts") {
		t.Fatal("counts wrong after first cancel")
	}
	cancel2()
	if b.HasSubscribers("device:1") || len(b.Topics()) != 0 {
		t.Fatal("counts wrong after second cancel")
	}
	b.Publish("device:1", "metrics", 1) // must not panic on a closed subscriber
}

func TestBusOnSubscribeHook(t *testing.T) {
	b := NewBus()
	var mu sync.Mutex
	var got []string
	b.OnSubscribe(func(topic string) {
		mu.Lock()
		got = append(got, topic)
		mu.Unlock()
		b.HasSubscribers(topic) // the hook may call back into the bus
	})
	_, cancel := b.Subscribe([]string{"device:3"})
	defer cancel()
	if !reflect.DeepEqual(got, []string{"device:3"}) {
		t.Fatalf("hook calls = %v", got)
	}
}

func TestBusUnmarshalableDataIsDropped(t *testing.T) {
	b := NewBus()
	ch, cancel := b.Subscribe([]string{"overview"})
	defer cancel()
	b.Publish("overview", "bad", make(chan int))
	if len(ch) != 0 {
		t.Fatal("unmarshalable event was delivered")
	}
}

func TestBusConcurrentUse(t *testing.T) {
	b := NewBus()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				b.Publish("overview", "n", fmt.Sprint(i, j))
			}
		}(i)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				ch, cancel := b.Subscribe([]string{"overview"})
				select {
				case <-ch:
				default:
				}
				cancel()
			}
		}()
	}
	wg.Wait()
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/stream/`

Expected: 编译失败（被测代码还不存在），输出类似：

```
hub/stream/bus_test.go:10:35: undefined: Event
hub/stream/bus_test.go:20:10: undefined: Event
hub/stream/bus_test.go:25:7: undefined: NewBus
...
FAIL	github.com/tsix2019/omniviewplus/hub/stream [build failed]
```

- [ ] **Step 3: 写实现**

创建 `hub/stream/bus.go`：

```go
// Package stream is the hub's in-process publish/subscribe bus and its SSE endpoint.
package stream

import (
	"encoding/json"
	"log/slog"
	"sort"
	"sync"
)

// subscriberBuffer is how many events a slow subscriber may lag behind
// before the oldest ones are dropped.
const subscriberBuffer = 64

// Event is one published message. Data is JSON.
type Event struct {
	Topic, Name string
	Data        []byte
}

// Bus fans events out to subscribers by topic.
type Bus struct {
	mu     sync.RWMutex
	subs   map[*subscriber]struct{}
	counts map[string]int
	onSub  func(topic string)
}

type subscriber struct {
	topics map[string]struct{}
	ch     chan Event
}

func NewBus() *Bus {
	return &Bus{subs: map[*subscriber]struct{}{}, counts: map[string]int{}}
}

// Publish marshals data and delivers it to every subscriber of topic. It
// never blocks: a subscriber whose buffer is full loses its oldest event.
func (b *Bus) Publish(topic, name string, data any) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.counts[topic] == 0 {
		return
	}
	raw, err := json.Marshal(data)
	if err != nil {
		slog.Error("stream: marshal event", "topic", topic, "event", name, "err", err)
		return
	}
	ev := Event{Topic: topic, Name: name, Data: raw}
	for s := range b.subs {
		if _, ok := s.topics[topic]; !ok {
			continue
		}
		for {
			select {
			case s.ch <- ev:
			default:
				select {
				case <-s.ch: // drop the oldest
				default:
				}
				continue
			}
			break
		}
	}
}

// Subscribe returns a channel receiving the events of topics and a cancel
// function. Cancel closes the channel; it is safe to call more than once.
func (b *Bus) Subscribe(topics []string) (<-chan Event, func()) {
	s := &subscriber{topics: map[string]struct{}{}, ch: make(chan Event, subscriberBuffer)}
	for _, t := range topics {
		s.topics[t] = struct{}{}
	}
	b.mu.Lock()
	b.subs[s] = struct{}{}
	for t := range s.topics {
		b.counts[t]++
	}
	hook := b.onSub
	b.mu.Unlock()

	if hook != nil {
		for t := range s.topics {
			hook(t)
		}
	}

	var once sync.Once
	cancel := func() {
		once.Do(func() {
			b.mu.Lock()
			delete(b.subs, s)
			for t := range s.topics {
				if b.counts[t]--; b.counts[t] <= 0 {
					delete(b.counts, t)
				}
			}
			close(s.ch)
			b.mu.Unlock()
		})
	}
	return s.ch, cancel
}

// HasSubscribers reports whether anyone is subscribed to topic.
func (b *Bus) HasSubscribers(topic string) bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.counts[topic] > 0
}

// Topics returns the topics that currently have subscribers, sorted.
func (b *Bus) Topics() []string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := make([]string, 0, len(b.counts))
	for t := range b.counts {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

// OnSubscribe registers fn to be called (outside the bus lock) once per
// topic of every new subscription. Only one hook is kept.
func (b *Bus) OnSubscribe(fn func(topic string)) {
	b.mu.Lock()
	b.onSub = fn
	b.mu.Unlock()
}
```

- [ ] **Step 4: 运行测试，确认通过**

Run: `go test ./hub/stream/`

Expected: `ok  	github.com/tsix2019/omniviewplus/hub/stream	<耗时>`，没有 `FAIL`。

Run: `go vet ./hub/stream/`

Expected: 没有任何输出。

- [ ] **Step 5: 提交**

```bash
git add hub/stream/bus_test.go hub/stream/bus.go
git commit -m "feat(stream): add in-process event bus"
```

---

### Task 7: 实时通道：主题、事件与接入回调桥接

`Bridge` 是 `hub/ingest` 的三个回调与事件总线之间的翻译层，同时负责规格 6.2 第 8 条的自适应上报：有人在看某台设备（存在 `device:<id>` 订阅者）时，每 60 秒让接入层给它发一次 `SetRate{1, 90}`。

**Files:**
- Create: `hub/stream/bridge.go`
- Test: `hub/stream/bridge_test.go`

**Interfaces:**
- Consumes（本任务用到的已有接口，签名与文档注释原样列出）:

  `internal/clock`（计划 1）

  ```go
  // Clock is the source of time for every time-dependent component.
  type Clock interface {
  	Now() time.Time
  	NewTicker(d time.Duration) Ticker
  	After(d time.Duration) <-chan time.Time
  }
  // Ticker delivers ticks on C() until Stop is called.
  type Ticker interface {
  	C() <-chan time.Time
  	Stop()
  }
  func (realClock) Now() time.Time
  func (realClock) NewTicker(d time.Duration) Ticker
  func (realClock) After(d time.Duration) <-chan time.Time
  func (r realTicker) C() <-chan time.Time
  func (r realTicker) Stop()
  // Fake is a manually driven Clock for tests. Time only moves when Advance is
  // called. It is safe for concurrent use.
  type Fake struct { /* … */ }
  // NewFake returns a Fake whose current time is start.
  func NewFake(start time.Time) *Fake
  // Now returns the fake current time.
  func (f *Fake) Now() time.Time
  // After returns a channel that receives the fake time once it has advanced by
  // at least d. If d <= 0 the channel is ready immediately.
  func (f *Fake) After(d time.Duration) <-chan time.Time
  // NewTicker returns a Ticker that ticks every d of fake time. Like
  // time.Ticker it drops ticks when the receiver is slow, and it panics if
  // d <= 0.
  func (f *Fake) NewTicker(d time.Duration) Ticker
  // Advance moves the fake time forward by d and fires every After channel and
  // ticker that becomes due, in chronological order. It panics if d < 0.
  func (f *Fake) Advance(d time.Duration)
  func (t *fakeTicker) C() <-chan time.Time
  func (t *fakeTicker) Stop()
  ```

  `proto/metrics`（计划 1）

  ```go
  // Metric names. The comment gives the label and the unit.
  const (
  	CPUUsage     = "cpu.usage"      // no label; percent
  	CPUCoreUsage = "cpu.core.usage" // label: core index ("0", "1", ...); percent

  	MemUsed  = "mem.used"  // no label; bytes
  	MemTotal = "mem.total" // no label; bytes
  	MemUsage = "mem.usage" // no label; percent

  	SwapUsed  = "swap.used"  // no label; bytes
  	SwapTotal = "swap.total" // no label; bytes

  	Load1  = "load.1"  // no label; unsupported on Windows
  	Load5  = "load.5"  // no label; unsupported on Windows
  	Load15 = "load.15" // no label; unsupported on Windows

  	Uptime = "uptime" // no label; seconds

  	DiskUsed  = "disk.used"  // label: mount point; bytes
  	DiskTotal = "disk.total" // label: mount point; bytes
  	DiskUsage = "disk.usage" // label: mount point; percent

  	DiskIOReadBPS  = "diskio.read_bps"  // label: device name; bytes per second
  	DiskIOWriteBPS = "diskio.write_bps" // label: device name; bytes per second
  	DiskIOBusy     = "diskio.busy"      // label: device name; percent; unsupported on Windows and macOS

  	NetRxBPS   = "net.rx_bps"   // label: interface name, "" for the sum; bytes per second
  	NetTxBPS   = "net.tx_bps"   // label: interface name, "" for the sum; bytes per second
  	NetRxTotal = "net.rx_total" // label: interface name, "" for the sum; bytes since agent start
  	NetTxTotal = "net.tx_total" // label: interface name, "" for the sum; bytes since agent start
  )
  ```

  `proto/ovp/v1`（计划 1）

  ```go
  type Sample struct {
  	Metric string
  	Label  string
  	Value  float64
  }
  type ProbeResult struct {
  	ProbeId     int64
  	CheckedAtMs int64
  	Ok          bool
  	LatencyMs   uint32
  	Detail      string
  }
  ```

  `hub/stream`（本计划 Task 6）

  ```go
  // Event is one published message. Data is JSON.
  type Event struct {
  	Topic, Name string
  	Data        []byte
  }

  // Bus fans events out to subscribers by topic.
  type Bus struct {
  	mu     sync.RWMutex
  	subs   map[*subscriber]struct{}
  	counts map[string]int
  	onSub  func(topic string)
  }

  type subscriber struct {
  	topics map[string]struct{}
  	ch     chan Event
  }

  func NewBus() *Bus

  // Publish marshals data and delivers it to every subscriber of topic. It
  // never blocks: a subscriber whose buffer is full loses its oldest event.
  func (b *Bus) Publish(topic, name string, data any)

  // Subscribe returns a channel receiving the events of topics and a cancel
  // function. Cancel closes the channel; it is safe to call more than once.
  func (b *Bus) Subscribe(topics []string) (<-chan Event, func())

  // HasSubscribers reports whether anyone is subscribed to topic.
  func (b *Bus) HasSubscribers(topic string) bool

  // Topics returns the topics that currently have subscribers, sorted.
  func (b *Bus) Topics() []string

  // OnSubscribe registers fn to be called (outside the bus lock) once per
  // topic of every new subscription. Only one hook is kept.
  func (b *Bus) OnSubscribe(fn func(topic string))

  func recv(t *testing.T, ch <-chan Event) Event
  ```

- Produces（后续任务依赖的名字与类型；实现见各步骤的完整代码）:

  `hub/stream/bridge.go`

  ```go
  const (
  	TopicOverview = "overview"
  	TopicAlerts   = "alerts"

  	devicePrefix = "device:"

  	// SummaryInterval is the minimum spacing of device.summary events per device.
  	SummaryInterval = 5 * time.Second
  	// BoostInterval is how often a watched device is asked to report every second.
  	BoostInterval = 60 * time.Second
  	// MaxTopics is the most topics one subscription may name.
  	MaxTopics = 32
  )
  var ErrBadTopics = errors.New("stream: invalid topics")
  func DeviceTopic(id int64) string
  func ParseTopics(raw string) ([]string, error)
  type StatusEvent struct {
  	ID       int64 `json:"id"`
  	Online   bool  `json:"online"`
  	LastSeen int64 `json:"last_seen"`
  }
  type SummaryEvent struct {
  	ID      int64    `json:"id"`
  	CPU     *float64 `json:"cpu"`
  	Mem     *float64 `json:"mem"`
  	DiskMax *float64 `json:"disk_max"`
  	RxBps   *float64 `json:"rx_bps"`
  	TxBps   *float64 `json:"tx_bps"`
  }
  type SampleEvent struct {
  	Metric string  `json:"metric"`
  	Label  string  `json:"label"`
  	Value  float64 `json:"value"`
  }
  type MetricsEvent struct {
  	TS      int64         `json:"ts"`
  	Samples []SampleEvent `json:"samples"`
  }
  type ProbeEvent struct {
  	ID        int64  `json:"id"`
  	OK        bool   `json:"ok"`
  	LatencyMS uint32 `json:"latency_ms"`
  	CheckedAt int64  `json:"checked_at"`
  }
  type Bridge struct {
  	bus *Bus
  	clk clock.Clock

  	mu          sync.Mutex
  	lastSummary map[int64]time.Time
  	boost       func(deviceID int64)
  }
  func NewBridge(bus *Bus, clk clock.Clock) *Bridge
  func (b *Bridge) SetBooster(fn func(deviceID int64))
  func (b *Bridge) OnReport(deviceID int64, tsMS int64, samples []*ovpv1.Sample)
  func (b *Bridge) OnProbe(deviceID int64, r *ovpv1.ProbeResult)
  func (b *Bridge) OnStatus(deviceID int64, online bool)
  func (b *Bridge) Tick()
  func (b *Bridge) Run(ctx context.Context)
  ```

  `hub/stream/bridge_test.go`

  ```go
  func eventually(t *testing.T, what string, cond func() bool)
  type boostLog struct {
  	mu  sync.Mutex
  	ids []int64
  }
  func (l *boostLog) take() []int64
  ```

**行为要点**

- 主题：`overview`、`alerts`、`device:<id>`。`ParseTopics` 解析 `?topics=` 的逗号分隔值：去空白、去重、最多 32 个、`device:` 后面必须是正整数，其余一律 `ErrBadTopics`。
- 事件（规格第 12 节的表）：

  | 回调 | 主题 | 事件名 | 数据 |
  |---|---|---|---|
  | `OnStatus` | `overview` | `device.status` | `{id, online, last_seen}` |
  | `OnReport` | `overview` | `device.summary` | `{id, cpu, mem, disk_max, rx_bps, tx_bps}`，每台设备最多每 5 秒一条 |
  | `OnReport` | `device:<id>` | `metrics` | `{ts, samples:[{metric, label, value}]}`，每次上报一条 |
  | `OnProbe` | `device:<id>` | `probe` | `{id, ok, latency_ms, checked_at}` |

- `device.summary` 的各字段取自这一次上报里的样本：`cpu` ← `cpu.usage`，`mem` ← `mem.usage`，`disk_max` ← 所有 `disk.usage` 标签里的最大值，`rx_bps`/`tx_bps` ← 空标签的 `net.rx_bps`/`net.tx_bps`。上报里没有的指标对应字段为 `null`（指针为 `nil`）。5 秒限频按设备各自计时，用注入的时钟；没有 `overview` 订阅者时不构造也不发布。
- `metrics` 事件只在该设备的主题有订阅者时才构造。
- 设备离线时清掉它的限频记录，重新上线后的第一次上报立即产生摘要。
- 加速上报：`SetBooster` 注入 `(*ingest.Hub).Boost`；`Run` 每 60 秒调用一次 `Tick`，`Tick` 对 `Bus.Topics()` 里每个 `device:<id>` 调一次 booster；此外通过 `Bus.OnSubscribe` 在订阅建立的瞬间就调一次。没有注入 booster 时两处都是空操作。
- `Run` 阻塞到 `ctx` 结束，签名符合计划 3 的 `a.background(fn func(ctx context.Context))`。
- 测试里等待另一个协程用 `eventually`：反复让出调度并检查条件，带次数上限，不睡眠。

- [ ] **Step 1: 写失败的测试**

创建 `hub/stream/bridge_test.go`：

```go
package stream

import (
	"context"
	"reflect"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// eventually spins (yielding, never sleeping) until cond is true or 5 s pass.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		runtime.Gosched()
	}
}

type boostLog struct {
	mu  sync.Mutex
	ids []int64
}

func (l *boostLog) add(id int64) {
	l.mu.Lock()
	l.ids = append(l.ids, id)
	l.mu.Unlock()
}

func (l *boostLog) take() []int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := l.ids
	l.ids = nil
	return out
}

func sample(metric, label string, v float64) *ovpv1.Sample {
	return &ovpv1.Sample{Metric: metric, Label: label, Value: v}
}

func TestParseTopics(t *testing.T) {
	got, err := ParseTopics("overview, alerts,device:12,overview")
	if err != nil || !reflect.DeepEqual(got, []string{"overview", "alerts", "device:12"}) {
		t.Fatalf("ParseTopics = %v, %v", got, err)
	}
	for _, bad := range []string{"", ",", "devices", "device:", "device:0", "device:-1", "device:abc", "device:012", "overview,secret"} {
		if _, err := ParseTopics(bad); err != ErrBadTopics {
			t.Errorf("ParseTopics(%q) err = %v; want ErrBadTopics", bad, err)
		}
	}
	many := ""
	for i := 1; i <= MaxTopics+1; i++ {
		many += DeviceTopic(int64(i)) + ","
	}
	if _, err := ParseTopics(many); err != ErrBadTopics {
		t.Errorf("%d topics accepted", MaxTopics+1)
	}
}

func TestBridgeMetricsOnlyWhenWatched(t *testing.T) {
	bus := NewBus()
	br := NewBridge(bus, clock.NewFake(time.UnixMilli(1_790_000_000_000)))

	br.OnReport(7, 1000, []*ovpv1.Sample{sample("cpu.usage", "", 12.5)}) // nobody subscribed: no panic, no event

	ch, cancel := bus.Subscribe([]string{"device:7"})
	defer cancel()
	br.OnReport(7, 2000, []*ovpv1.Sample{sample("cpu.usage", "", 12.5), sample("disk.usage", "/", 40)})
	br.OnReport(8, 2000, []*ovpv1.Sample{sample("cpu.usage", "", 99)})

	ev := recv(t, ch)
	want := `{"ts":2000,"samples":[{"metric":"cpu.usage","label":"","value":12.5},{"metric":"disk.usage","label":"/","value":40}]}`
	if ev.Topic != "device:7" || ev.Name != "metrics" || string(ev.Data) != want {
		t.Fatalf("event = %s %s", ev.Name, ev.Data)
	}
	if len(ch) != 0 {
		t.Fatal("received another device's metrics")
	}
}

func TestBridgeSummaryThrottle(t *testing.T) {
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))
	bus := NewBus()
	br := NewBridge(bus, clk)
	ch, cancel := bus.Subscribe([]string{"overview"})
	defer cancel()

	full := []*ovpv1.Sample{
		sample("cpu.usage", "", 10), sample("cpu.core.usage", "0", 90), sample("mem.usage", "", 20),
		sample("disk.usage", "/", 30), sample("disk.usage", "/data", 70), sample("disk.usage", "/boot", 5),
		sample("net.rx_bps", "", 1000), sample("net.rx_bps", "eth0", 999), sample("net.tx_bps", "", 2000),
	}
	br.OnReport(7, 1, full)
	ev := recv(t, ch)
	if ev.Name != "device.summary" || string(ev.Data) != `{"id":7,"cpu":10,"mem":20,"disk_max":70,"rx_bps":1000,"tx_bps":2000}` {
		t.Fatalf("summary = %s %s", ev.Name, ev.Data)
	}

	// Reports every second: only one summary per 5 seconds per device.
	for i := 0; i < 4; i++ {
		clk.Advance(time.Second)
		br.OnReport(7, 1, full)
	}
	if len(ch) != 0 {
		t.Fatalf("%d summaries inside the 5 s window", len(ch))
	}
	br.OnReport(8, 1, []*ovpv1.Sample{sample("cpu.usage", "", 55)}) // another device is not throttled by device 7
	if ev := recv(t, ch); string(ev.Data) != `{"id":8,"cpu":55,"mem":null,"disk_max":null,"rx_bps":null,"tx_bps":null}` {
		t.Fatalf("partial summary = %s", ev.Data)
	}
	clk.Advance(time.Second)
	br.OnReport(7, 1, full)
	if ev := recv(t, ch); ev.Name != "device.summary" {
		t.Fatalf("no summary after 5 s: %+v", ev)
	}
}

func TestBridgeStatusAndProbe(t *testing.T) {
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))
	bus := NewBus()
	br := NewBridge(bus, clk)
	ch, cancel := bus.Subscribe([]string{"overview", "device:7"})
	defer cancel()

	br.OnStatus(7, true)
	if ev := recv(t, ch); ev.Topic != "overview" || ev.Name != "device.status" || string(ev.Data) != `{"id":7,"online":true,"last_seen":1790000000000}` {
		t.Fatalf("status = %s %s", ev.Name, ev.Data)
	}
	br.OnProbe(7, &ovpv1.ProbeResult{ProbeId: 3, CheckedAtMs: 1789999999000, Ok: false, LatencyMs: 250, Detail: "timeout"})
	if ev := recv(t, ch); ev.Topic != "device:7" || ev.Name != "probe" || string(ev.Data) != `{"id":3,"ok":false,"latency_ms":250,"checked_at":1789999999000}` {
		t.Fatalf("probe = %s %s", ev.Name, ev.Data)
	}

	// Going offline clears the throttle, so the first report after a reconnect is summarised at once.
	br.OnReport(7, 1, []*ovpv1.Sample{sample("cpu.usage", "", 1)})
	for len(ch) > 0 {
		<-ch
	}
	br.OnStatus(7, false)
	recv(t, ch)
	br.OnReport(7, 1, []*ovpv1.Sample{sample("cpu.usage", "", 2)})
	var names []string
	for len(ch) > 0 {
		names = append(names, (<-ch).Name)
	}
	if !reflect.DeepEqual(names, []string{"metrics", "device.summary"}) {
		t.Fatalf("events after reconnect = %v", names)
	}
}

func TestBridgeBoostsWatchedDevices(t *testing.T) {
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))
	bus := NewBus()
	br := NewBridge(bus, clk)

	_, cancelEarly := bus.Subscribe([]string{"device:5"}) // before SetBooster: must not panic
	var log boostLog
	br.SetBooster(log.add)

	_, cancel7 := bus.Subscribe([]string{"overview", "device:7"})
	if got := log.take(); !reflect.DeepEqual(got, []int64{7}) {
		t.Fatalf("boost on subscribe = %v; want [7]", got)
	}
	_, cancel7b := bus.Subscribe([]string{"device:7"})
	log.take()

	br.Tick()
	if got := log.take(); !reflect.DeepEqual(got, []int64{5, 7}) {
		t.Fatalf("Tick boosted %v; want [5 7] (each watched device once)", got)
	}
	cancelEarly()
	cancel7()
	br.Tick()
	if got := log.take(); !reflect.DeepEqual(got, []int64{7}) {
		t.Fatalf("Tick boosted %v; want [7]", got)
	}
	cancel7b()
	br.Tick()
	if got := log.take(); len(got) != 0 {
		t.Fatalf("Tick boosted %v after everyone left", got)
	}
}

func TestBridgeRunTicksEveryMinute(t *testing.T) {
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))
	bus := NewBus()
	br := NewBridge(bus, clk)
	var log boostLog
	br.SetBooster(log.add)
	_, cancel := bus.Subscribe([]string{"device:9"})
	defer cancel()
	log.take()

	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { br.Run(ctx); close(done) }()

	// Run creates its ticker asynchronously, so keep advancing the fake clock
	// a full interval at a time until the first tick lands.
	eventually(t, "a boost from Run", func() bool {
		clk.Advance(BoostInterval)
		return len(log.take()) > 0
	})
	stop()
	<-done
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/stream/`

Expected: 编译失败（被测代码还不存在），输出类似：

```
hub/stream/bridge_test.go:51:14: undefined: ParseTopics
hub/stream/bridge_test.go:56:16: undefined: ParseTopics
hub/stream/bridge_test.go:56:41: undefined: ErrBadTopics
...
FAIL	github.com/tsix2019/omniviewplus/hub/stream [build failed]
```

- [ ] **Step 3: 写实现**

创建 `hub/stream/bridge.go`：

```go
package stream

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/metrics"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

const (
	TopicOverview = "overview"
	TopicAlerts   = "alerts"

	devicePrefix = "device:"

	// SummaryInterval is the minimum spacing of device.summary events per device.
	SummaryInterval = 5 * time.Second
	// BoostInterval is how often a watched device is asked to report every second.
	BoostInterval = 60 * time.Second
	// MaxTopics is the most topics one subscription may name.
	MaxTopics = 32
)

// ErrBadTopics is returned by ParseTopics.
var ErrBadTopics = errors.New("stream: invalid topics")

// DeviceTopic returns "device:<id>".
func DeviceTopic(id int64) string { return devicePrefix + strconv.FormatInt(id, 10) }

// deviceOfTopic extracts the id from "device:<id>".
func deviceOfTopic(topic string) (int64, bool) {
	rest, ok := strings.CutPrefix(topic, devicePrefix)
	if !ok {
		return 0, false
	}
	id, err := strconv.ParseInt(rest, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != rest {
		return 0, false
	}
	return id, true
}

// ParseTopics validates the comma-separated topics query parameter:
// "overview", "alerts" and "device:<id>", at least one, at most MaxTopics,
// duplicates removed.
func ParseTopics(raw string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, t := range strings.Split(raw, ",") {
		t = strings.TrimSpace(t)
		if t == "" || seen[t] {
			continue
		}
		if _, isDevice := deviceOfTopic(t); !isDevice && t != TopicOverview && t != TopicAlerts {
			return nil, ErrBadTopics
		}
		seen[t] = true
		out = append(out, t)
	}
	if len(out) == 0 || len(out) > MaxTopics {
		return nil, ErrBadTopics
	}
	return out, nil
}

// StatusEvent is the data of "device.status" on the overview topic.
type StatusEvent struct {
	ID       int64 `json:"id"`
	Online   bool  `json:"online"`
	LastSeen int64 `json:"last_seen"`
}

// SummaryEvent is the data of "device.summary" on the overview topic.
// A field is null when the report did not carry that metric.
type SummaryEvent struct {
	ID      int64    `json:"id"`
	CPU     *float64 `json:"cpu"`
	Mem     *float64 `json:"mem"`
	DiskMax *float64 `json:"disk_max"`
	RxBps   *float64 `json:"rx_bps"`
	TxBps   *float64 `json:"tx_bps"`
}

// SampleEvent is one sample inside MetricsEvent.
type SampleEvent struct {
	Metric string  `json:"metric"`
	Label  string  `json:"label"`
	Value  float64 `json:"value"`
}

// MetricsEvent is the data of "metrics" on a device topic.
type MetricsEvent struct {
	TS      int64         `json:"ts"`
	Samples []SampleEvent `json:"samples"`
}

// ProbeEvent is the data of "probe" on a device topic.
type ProbeEvent struct {
	ID        int64  `json:"id"`
	OK        bool   `json:"ok"`
	LatencyMS uint32 `json:"latency_ms"`
	CheckedAt int64  `json:"checked_at"`
}

// Bridge turns ingest callbacks into bus events and keeps watched devices in
// fast-report mode.
type Bridge struct {
	bus *Bus
	clk clock.Clock

	mu          sync.Mutex
	lastSummary map[int64]time.Time
	boost       func(deviceID int64)
}

// NewBridge creates the bridge and hooks it to new subscriptions of bus.
func NewBridge(bus *Bus, clk clock.Clock) *Bridge {
	b := &Bridge{bus: bus, clk: clk, lastSummary: map[int64]time.Time{}}
	bus.OnSubscribe(func(topic string) {
		if id, ok := deviceOfTopic(topic); ok {
			b.callBoost(id)
		}
	})
	return b
}

// SetBooster sets the function that asks an agent for 1-second reports
// (ingest.Hub.Boost). It is set after ingest.New because ingest needs the
// bridge callbacks first.
func (b *Bridge) SetBooster(fn func(deviceID int64)) {
	b.mu.Lock()
	b.boost = fn
	b.mu.Unlock()
}

func (b *Bridge) callBoost(id int64) {
	b.mu.Lock()
	fn := b.boost
	b.mu.Unlock()
	if fn != nil {
		fn(id)
	}
}

// OnReport is ingest.Options.OnReport.
func (b *Bridge) OnReport(deviceID int64, tsMS int64, samples []*ovpv1.Sample) {
	if topic := DeviceTopic(deviceID); b.bus.HasSubscribers(topic) {
		ev := MetricsEvent{TS: tsMS, Samples: make([]SampleEvent, 0, len(samples))}
		for _, s := range samples {
			ev.Samples = append(ev.Samples, SampleEvent{Metric: s.Metric, Label: s.Label, Value: s.Value})
		}
		b.bus.Publish(topic, "metrics", ev)
	}

	now := b.clk.Now()
	b.mu.Lock()
	last, seen := b.lastSummary[deviceID]
	due := !seen || now.Sub(last) >= SummaryInterval
	if due {
		b.lastSummary[deviceID] = now
	}
	b.mu.Unlock()
	if !due || !b.bus.HasSubscribers(TopicOverview) {
		return
	}
	sum := SummaryEvent{ID: deviceID}
	for _, s := range samples {
		v := s.Value
		switch {
		case s.Metric == metrics.CPUUsage && s.Label == "":
			sum.CPU = &v
		case s.Metric == metrics.MemUsage && s.Label == "":
			sum.Mem = &v
		case s.Metric == metrics.DiskUsage:
			if sum.DiskMax == nil || v > *sum.DiskMax {
				sum.DiskMax = &v
			}
		case s.Metric == metrics.NetRxBPS && s.Label == "":
			sum.RxBps = &v
		case s.Metric == metrics.NetTxBPS && s.Label == "":
			sum.TxBps = &v
		}
	}
	b.bus.Publish(TopicOverview, "device.summary", sum)
}

// OnProbe is ingest.Options.OnProbe.
func (b *Bridge) OnProbe(deviceID int64, r *ovpv1.ProbeResult) {
	b.bus.Publish(DeviceTopic(deviceID), "probe", ProbeEvent{
		ID: r.ProbeId, OK: r.Ok, LatencyMS: r.LatencyMs, CheckedAt: r.CheckedAtMs,
	})
}

// OnStatus is ingest.Options.OnStatus.
func (b *Bridge) OnStatus(deviceID int64, online bool) {
	if !online {
		b.mu.Lock()
		delete(b.lastSummary, deviceID)
		b.mu.Unlock()
	}
	b.bus.Publish(TopicOverview, "device.status", StatusEvent{
		ID: deviceID, Online: online, LastSeen: b.clk.Now().UnixMilli(),
	})
}

// Tick boosts every device whose topic currently has subscribers.
func (b *Bridge) Tick() {
	for _, topic := range b.bus.Topics() {
		if id, ok := deviceOfTopic(topic); ok {
			b.callBoost(id)
		}
	}
}

// Run calls Tick every BoostInterval until ctx is done.
func (b *Bridge) Run(ctx context.Context) {
	t := b.clk.NewTicker(BoostInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C():
			b.Tick()
		}
	}
}
```

- [ ] **Step 4: 运行测试，确认通过**

Run: `go test ./hub/stream/`

Expected: `ok  	github.com/tsix2019/omniviewplus/hub/stream	<耗时>`，没有 `FAIL`。

Run: `go vet ./hub/stream/`

Expected: 没有任何输出。

- [ ] **Step 5: 提交**

```bash
git add hub/stream/bridge_test.go hub/stream/bridge.go
git commit -m "feat(stream): bridge ingest callbacks to bus events with boost"
```

---

### Task 8: 实时通道：SSE 输出

把一个订阅写成 `text/event-stream` 响应。HTTP 层的事（认证、解析主题）在 `hub/api` 的路由里做（Task 16），这里只管写出、保活和连接数。

**Files:**
- Create: `hub/stream/sse.go`
- Test: `hub/stream/sse_test.go`

**Interfaces:**
- Consumes（本任务用到的已有接口，签名与文档注释原样列出）:

  `internal/clock`（计划 1）

  ```go
  // Clock is the source of time for every time-dependent component.
  type Clock interface {
  	Now() time.Time
  	NewTicker(d time.Duration) Ticker
  	After(d time.Duration) <-chan time.Time
  }
  // Ticker delivers ticks on C() until Stop is called.
  type Ticker interface {
  	C() <-chan time.Time
  	Stop()
  }
  func (realClock) NewTicker(d time.Duration) Ticker
  func (r realTicker) C() <-chan time.Time
  func (r realTicker) Stop()
  // Fake is a manually driven Clock for tests. Time only moves when Advance is
  // called. It is safe for concurrent use.
  type Fake struct { /* … */ }
  // NewFake returns a Fake whose current time is start.
  func NewFake(start time.Time) *Fake
  // NewTicker returns a Ticker that ticks every d of fake time. Like
  // time.Ticker it drops ticks when the receiver is slow, and it panics if
  // d <= 0.
  func (f *Fake) NewTicker(d time.Duration) Ticker
  // Advance moves the fake time forward by d and fires every After channel and
  // ticker that becomes due, in chronological order. It panics if d < 0.
  func (f *Fake) Advance(d time.Duration)
  func (t *fakeTicker) C() <-chan time.Time
  func (t *fakeTicker) Stop()
  ```

  `hub/stream`（本计划 Task 6）

  ```go
  // Event is one published message. Data is JSON.
  type Event struct {
  	Topic, Name string
  	Data        []byte
  }

  // Bus fans events out to subscribers by topic.
  type Bus struct {
  	mu     sync.RWMutex
  	subs   map[*subscriber]struct{}
  	counts map[string]int
  	onSub  func(topic string)
  }

  type subscriber struct {
  	topics map[string]struct{}
  	ch     chan Event
  }

  func NewBus() *Bus

  // Publish marshals data and delivers it to every subscriber of topic. It
  // never blocks: a subscriber whose buffer is full loses its oldest event.
  func (b *Bus) Publish(topic, name string, data any)

  // Subscribe returns a channel receiving the events of topics and a cancel
  // function. Cancel closes the channel; it is safe to call more than once.
  func (b *Bus) Subscribe(topics []string) (<-chan Event, func())
  ```

  `hub/stream`（本计划 Task 7）

  ```go
  // ParseTopics validates the comma-separated topics query parameter:
  // "overview", "alerts" and "device:<id>", at least one, at most MaxTopics,
  // duplicates removed.
  func ParseTopics(raw string) ([]string, error)

  // StatusEvent is the data of "device.status" on the overview topic.
  type StatusEvent struct {
  	ID       int64 `json:"id"`
  	Online   bool  `json:"online"`
  	LastSeen int64 `json:"last_seen"`
  }

  // SampleEvent is one sample inside MetricsEvent.
  type SampleEvent struct {
  	Metric string  `json:"metric"`
  	Label  string  `json:"label"`
  	Value  float64 `json:"value"`
  }

  // MetricsEvent is the data of "metrics" on a device topic.
  type MetricsEvent struct {
  	TS      int64         `json:"ts"`
  	Samples []SampleEvent `json:"samples"`
  }

  // Bridge turns ingest callbacks into bus events and keeps watched devices in
  // fast-report mode.
  type Bridge struct {
  	bus *Bus
  	clk clock.Clock

  	mu          sync.Mutex
  	lastSummary map[int64]time.Time
  	boost       func(deviceID int64)
  }

  // NewBridge creates the bridge and hooks it to new subscriptions of bus.
  func NewBridge(bus *Bus, clk clock.Clock) *Bridge

  // SetBooster sets the function that asks an agent for 1-second reports
  // (ingest.Hub.Boost). It is set after ingest.New because ingest needs the
  // bridge callbacks first.
  func (b *Bridge) SetBooster(fn func(deviceID int64))

  // eventually spins (yielding, never sleeping) until cond is true or 5 s pass.
  func eventually(t *testing.T, what string, cond func() bool)

  type boostLog struct {
  	mu  sync.Mutex
  	ids []int64
  }

  func (l *boostLog) take() []int64
  ```

- Produces（后续任务依赖的名字与类型；实现见各步骤的完整代码）:

  `hub/stream/sse.go`

  ```go
  const (
  	// MaxStreamsPerUser is the number of concurrent SSE connections one user may hold.
  	MaxStreamsPerUser = 6
  	// KeepAliveInterval is the spacing of comment lines that keep proxies from closing the stream.
  	KeepAliveInterval = 20 * time.Second
  )
  var ErrTooManyStreams = errors.New("stream: too many concurrent streams")
  type SSE struct {
  	bus *Bus
  	clk clock.Clock

  	mu    sync.Mutex
  	conns map[int64]int
  }
  func NewSSE(bus *Bus, clk clock.Clock) *SSE
  func (s *SSE) Active(userID int64) int
  func (s *SSE) Serve(w http.ResponseWriter, r *http.Request, userID int64, topics []string) error
  ```

**行为要点**

- 线上格式：响应一开始写一行注释 `: ok` 并立即刷新，浏览器的 `EventSource` 因此马上进入 open 状态；每个事件写成 `event: <名字>\ndata: <JSON>\n\n`；每 20 秒（注入的时钟）写一行 `: keep-alive`。
- 响应头：`Content-Type: text/event-stream`、`Cache-Control: no-cache`、`X-Accel-Buffering: no`（让 nginx 不要缓冲）。
- 用 `http.NewResponseController(w)` 刷新，并在开始时用 `SetWriteDeadline(time.Time{})` 取消服务器的写超时；底层不支持时忽略错误。
- 同一个用户最多 6 条并发连接（规格第 12 节）。超过时 `Serve` 在写任何东西之前返回 `ErrTooManyStreams`，由路由翻译成 `429 too_many_streams`。计数在 `Serve` 返回时归还。
- `Serve` 在请求上下文结束、写出失败或订阅通道被关闭时返回 `nil`。
- 测试用 `httptest.NewRecorder` 的并发安全包装读取已写出的内容，并用假时钟推进保活。

- [ ] **Step 1: 写失败的测试**

创建 `hub/stream/sse_test.go`：

```go
package stream

import (
	"bufio"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

type sseEnv struct {
	bus *Bus
	sse *SSE
	clk *clock.Fake
	srv *httptest.Server
}

// newSSEEnv serves SSE at /?topics=... for user 1 (or the user in ?user=2).
func newSSEEnv(t *testing.T) *sseEnv {
	t.Helper()
	e := &sseEnv{bus: NewBus(), clk: clock.NewFake(time.UnixMilli(1_790_000_000_000))}
	e.sse = NewSSE(e.bus, e.clk)
	e.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		topics, err := ParseTopics(r.URL.Query().Get("topics"))
		if err != nil {
			http.Error(w, "bad topics", http.StatusBadRequest)
			return
		}
		user := int64(1)
		if r.URL.Query().Get("user") == "2" {
			user = 2
		}
		if err := e.sse.Serve(w, r, user, topics); errors.Is(err, ErrTooManyStreams) {
			http.Error(w, "too many", http.StatusTooManyRequests)
		}
	}))
	t.Cleanup(e.srv.Close)
	return e
}

type sseConn struct {
	resp   *http.Response
	rd     *bufio.Reader
	cancel context.CancelFunc
}

func (e *sseEnv) open(t *testing.T, query string) *sseConn {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, "GET", e.srv.URL+"/?"+query, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return &sseConn{resp: resp, rd: bufio.NewReader(resp.Body), cancel: cancel}
}

// frame reads lines up to the blank line that ends an SSE frame.
func (c *sseConn) frame(t *testing.T) string {
	t.Helper()
	var lines []string
	for {
		line, err := c.rd.ReadString('\n')
		if err != nil {
			t.Fatalf("read stream: %v (got %q so far)", err, lines)
		}
		line = strings.TrimRight(line, "\n")
		if line == "" {
			return strings.Join(lines, "\n")
		}
		lines = append(lines, line)
	}
}

func TestSSEStreamsEvents(t *testing.T) {
	e := newSSEEnv(t)
	c := e.open(t, "topics=overview,device:7")
	if c.resp.StatusCode != 200 {
		t.Fatalf("status = %d", c.resp.StatusCode)
	}
	if ct := c.resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("Content-Type = %q", ct)
	}
	if cc := c.resp.Header.Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("Cache-Control = %q", cc)
	}
	if got := c.frame(t); got != ": ok" {
		t.Fatalf("first frame = %q; want \": ok\"", got)
	}
	// ": ok" is written after subscribing, so these cannot be missed.
	e.bus.Publish("overview", "device.status", StatusEvent{ID: 7, Online: true, LastSeen: 5})
	e.bus.Publish("alerts", "alert.fired", map[string]int{"id": 1}) // not subscribed
	e.bus.Publish("device:7", "metrics", MetricsEvent{TS: 9, Samples: []SampleEvent{}})

	if got := c.frame(t); got != "event: device.status\ndata: {\"id\":7,\"online\":true,\"last_seen\":5}" {
		t.Fatalf("frame = %q", got)
	}
	if got := c.frame(t); got != "event: metrics\ndata: {\"ts\":9,\"samples\":[]}" {
		t.Fatalf("frame = %q", got)
	}
}

func TestSSEKeepAlive(t *testing.T) {
	e := newSSEEnv(t)
	c := e.open(t, "topics=alerts")
	c.frame(t) // ": ok" — the keep-alive ticker exists by now
	e.clk.Advance(KeepAliveInterval)
	if got := c.frame(t); got != ": keep-alive" {
		t.Fatalf("frame = %q; want \": keep-alive\"", got)
	}
}

func TestSSEPerUserLimitAndRelease(t *testing.T) {
	e := newSSEEnv(t)
	var conns []*sseConn
	for i := 0; i < MaxStreamsPerUser; i++ {
		c := e.open(t, "topics=overview")
		c.frame(t)
		conns = append(conns, c)
	}
	if n := e.sse.Active(1); n != MaxStreamsPerUser {
		t.Fatalf("Active = %d; want %d", n, MaxStreamsPerUser)
	}
	if over := e.open(t, "topics=overview"); over.resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("7th stream status = %d; want 429", over.resp.StatusCode)
	}
	// Another user is not affected.
	other := e.open(t, "topics=overview&user=2")
	if other.resp.StatusCode != 200 {
		t.Fatalf("other user's status = %d", other.resp.StatusCode)
	}

	conns[0].cancel() // client goes away
	eventually(t, "the slot to be released", func() bool { return e.sse.Active(1) == MaxStreamsPerUser-1 })
	eventually(t, "the bus subscription to be dropped", func() bool {
		e.bus.mu.RLock()
		defer e.bus.mu.RUnlock()
		return e.bus.counts["overview"] == MaxStreamsPerUser // 5 of user 1 + 1 of user 2
	})
	again := e.open(t, "topics=overview")
	if again.resp.StatusCode != 200 {
		t.Fatalf("stream after release status = %d", again.resp.StatusCode)
	}
}

func TestSSESubscribingBoostsDevice(t *testing.T) {
	e := newSSEEnv(t)
	br := NewBridge(e.bus, e.clk)
	var log boostLog
	br.SetBooster(log.add)
	c := e.open(t, "topics=device:42")
	c.frame(t)
	if got := log.take(); len(got) != 1 || got[0] != 42 {
		t.Fatalf("boosts = %v; want [42]", got)
	}
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/stream/`

Expected: 编译失败（被测代码还不存在），输出类似：

```
hub/stream/sse_test.go:18:7: undefined: SSE
hub/stream/sse_test.go:27:10: undefined: NewSSE
hub/stream/sse_test.go:38:61: undefined: ErrTooManyStreams
...
FAIL	github.com/tsix2019/omniviewplus/hub/stream [build failed]
```

- [ ] **Step 3: 写实现**

创建 `hub/stream/sse.go`：

```go
package stream

import (
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

const (
	// MaxStreamsPerUser is the number of concurrent SSE connections one user may hold.
	MaxStreamsPerUser = 6
	// KeepAliveInterval is the spacing of comment lines that keep proxies from closing the stream.
	KeepAliveInterval = 20 * time.Second
)

// ErrTooManyStreams is returned by Serve when the user is at MaxStreamsPerUser.
var ErrTooManyStreams = errors.New("stream: too many concurrent streams")

// SSE serves bus events as Server-Sent Events.
type SSE struct {
	bus *Bus
	clk clock.Clock

	mu    sync.Mutex
	conns map[int64]int
}

func NewSSE(bus *Bus, clk clock.Clock) *SSE {
	return &SSE{bus: bus, clk: clk, conns: map[int64]int{}}
}

func (s *SSE) acquire(userID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conns[userID] >= MaxStreamsPerUser {
		return false
	}
	s.conns[userID]++
	return true
}

func (s *SSE) release(userID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conns[userID]--; s.conns[userID] <= 0 {
		delete(s.conns, userID)
	}
}

// Active returns the number of open streams of a user.
func (s *SSE) Active(userID int64) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conns[userID]
}

// Serve streams the events of topics to w until the client disconnects.
// topics must already be validated with ParseTopics. It returns
// ErrTooManyStreams before writing anything when the user is at the limit;
// once the stream has started it always returns nil.
//
// Wire format: the stream opens with the comment ": ok", each event is
// "event: <name>\ndata: <json>\n\n", and ": keep-alive" is sent every
// KeepAliveInterval.
func (s *SSE) Serve(w http.ResponseWriter, r *http.Request, userID int64, topics []string) error {
	if !s.acquire(userID) {
		return ErrTooManyStreams
	}
	defer s.release(userID)

	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{}) // the server's WriteTimeout must not cut the stream

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no") // nginx: do not buffer
	w.WriteHeader(http.StatusOK)

	ticker := s.clk.NewTicker(KeepAliveInterval)
	defer ticker.Stop()
	events, cancel := s.bus.Subscribe(topics)
	defer cancel()

	if _, err := fmt.Fprint(w, ": ok\n\n"); err != nil {
		return nil
	}
	if err := rc.Flush(); err != nil {
		return nil
	}
	for {
		select {
		case <-r.Context().Done():
			return nil
		case ev, ok := <-events:
			if !ok {
				return nil
			}
			if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Name, ev.Data); err != nil {
				return nil
			}
		case <-ticker.C():
			if _, err := fmt.Fprint(w, ": keep-alive\n\n"); err != nil {
				return nil
			}
		}
		if err := rc.Flush(); err != nil {
			return nil
		}
	}
}
```

- [ ] **Step 4: 运行测试，确认通过**

Run: `go test ./hub/stream/`

Expected: `ok  	github.com/tsix2019/omniviewplus/hub/stream	<耗时>`，没有 `FAIL`。

Run: `go vet ./hub/stream/`

Expected: 没有任何输出。

- [ ] **Step 5: 提交**

```bash
git add hub/stream/sse_test.go hub/stream/sse.go
git commit -m "feat(stream): add SSE writer with keep-alive and per-user limit"
```

---

### Task 9: 接口描述：`proto/openapi.yaml`

建立 `proto/openapi.yaml`：公共部分（信息、安全方案、错误结构、分页参数、通用响应）加上本计划实现的全部路由。计划 5、7 之后各自往里追加路径，计划 6 用它生成前端类型，所以公共部分的名字在这里定死：`#/components/schemas/Error`、`#/components/parameters/Limit`、`#/components/parameters/Cursor`、`#/components/parameters/Id`，安全方案 `cookieAuth` 与 `bearerAuth`。

本任务同时引入本计划唯一的新依赖 `github.com/getkin/kin-openapi`（白名单内，仅测试）。v0.154.0 的 `go.mod` 要求 Go 1.26，与本项目一致。

**Files:**
- Create: `proto/openapi.yaml`
- Modify: `go.mod`、`go.sum`（新增 `github.com/getkin/kin-openapi v0.154.0` 及其间接依赖）
- Test: `proto/openapi_test.go`

**Interfaces:**
- Consumes（本任务用到的已有接口，签名与文档注释原样列出）:

  `proto/meta`（计划 1）

  ```go
  const (
  	Name         = "OmniViewPlus"
  	Repo         = "tsix2019/omniviewplus"
  	RepoURL      = "https://github.com/tsix2019/omniviewplus"
  	IssuesURL    = "https://github.com/tsix2019/omniviewplus/issues"
  	SiteURL      = "https://tsix2019.github.io/omniviewplus/"
  	ContactEmail = "tsix2019@gmail.com"
  	License      = "Apache-2.0"
  )
  ```

- Produces: 无新的 Go 接口（见下方说明）。

**文件约定（追加路径的后续计划必须遵守，`proto/openapi_test.go` 会检查）**

- OpenAPI 3.0.3；可空字段写 `nullable: true`；`servers: [{url: /}]`，路径写完整（`/api/v1/...`）。
- 每个操作都有全局唯一的 `operationId` 和一个 `default` 响应（引用通用错误响应）。
- 需要登录的操作写 `x-min-role: viewer|operator|admin`；公开操作不写 `x-min-role`，而是写 `security: []`。两者必居其一。
- 属性名一律 snake_case；时间是 Unix 毫秒整数。
- 列表响应是 `{items: [...], next_cursor: string|null}`。
- `text/event-stream` 的响应内容不写 schema（`text/event-stream: {}`），契约校验会跳过它的响应体；事件的数据结构另外以 `Stream*` 命名的 schema 记录，供前端生成类型。
- `info.contact.email` 必须等于 `meta.ContactEmail`（测试会比对，不要在别处再写一遍邮箱）。
- `/healthz` 由计划 3 实现，这里只描述它。

- [ ] **Step 1: 写失败的测试**

创建 `proto/openapi_test.go`（包名 `proto_test`，目录里没有非测试 Go 文件，这是允许的）：

```go
package proto_test

import (
	"context"
	"regexp"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/tsix2019/omniviewplus/proto/meta"
)

func loadSpec(t *testing.T) *openapi3.T {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile("openapi.yaml")
	if err != nil {
		t.Fatalf("load openapi.yaml: %v", err)
	}
	return doc
}

func TestOpenAPIIsValid(t *testing.T) {
	doc := loadSpec(t)
	if err := doc.Validate(context.Background()); err != nil {
		t.Fatalf("openapi.yaml is not a valid OpenAPI document: %v", err)
	}
}

func TestOpenAPIInfo(t *testing.T) {
	doc := loadSpec(t)
	if doc.Info.Contact == nil || doc.Info.Contact.Email != meta.ContactEmail {
		t.Errorf("info.contact.email = %+v; want %s", doc.Info.Contact, meta.ContactEmail)
	}
	if doc.Info.Contact != nil && doc.Info.Contact.URL != meta.RepoURL {
		t.Errorf("info.contact.url = %q; want %s", doc.Info.Contact.URL, meta.RepoURL)
	}
	if doc.Info.License == nil || doc.Info.License.Name != meta.License {
		t.Errorf("info.license = %+v; want %s", doc.Info.License, meta.License)
	}
	for _, name := range []string{"cookieAuth", "bearerAuth"} {
		if doc.Components.SecuritySchemes[name] == nil {
			t.Errorf("security scheme %s is missing", name)
		}
	}
	for _, name := range []string{"Error", "User", "Device", "Probe"} {
		if doc.Components.Schemas[name] == nil {
			t.Errorf("schema %s is missing", name)
		}
	}
}

// Every operation follows the conventions the hub's contract tests and the
// web client generator rely on. Plans that append paths must keep to them.
func TestOpenAPIOperationConventions(t *testing.T) {
	doc := loadSpec(t)
	snake := regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	ids := map[string]string{}
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			where := method + " " + path
			if op.OperationID == "" {
				t.Errorf("%s: operationId is missing", where)
			} else if prev, dup := ids[op.OperationID]; dup {
				t.Errorf("%s: operationId %q is also used by %s", where, op.OperationID, prev)
			}
			ids[op.OperationID] = where
			if op.Responses == nil || op.Responses.Default() == nil {
				t.Errorf("%s: the default (error) response is missing", where)
			}
			public := op.Security != nil && len(*op.Security) == 0
			role, _ := op.Extensions["x-min-role"].(string)
			switch {
			case public && role != "":
				t.Errorf("%s: public operation must not carry x-min-role", where)
			case !public && role != "viewer" && role != "operator" && role != "admin":
				t.Errorf("%s: x-min-role = %q; want viewer, operator or admin (or security: [] for a public operation)", where, role)
			}
		}
	}
	for name, ref := range doc.Components.Schemas {
		for prop := range ref.Value.Properties {
			if !snake.MatchString(prop) {
				t.Errorf("schema %s: property %q is not snake_case", name, prop)
			}
		}
	}
}
```

- [ ] **Step 2: 加入依赖**

测试文件已经导入了 `kin-openapi`，现在把它加进模块（顺序不能反：先 `go mod tidy` 再写测试的话，没人引用的依赖会被删掉）：

```bash
go get github.com/getkin/kin-openapi@v0.154.0
go mod tidy
```

Expected: `go.mod` 的 `require` 里出现 `github.com/getkin/kin-openapi v0.154.0`；`git diff --stat` 只涉及 `go.mod` 和 `go.sum`。

- [ ] **Step 3: 运行测试，确认失败**

Run: `go test ./proto/`

Expected: 每个用例都因为文件不存在而失败，输出类似：

```
--- FAIL: TestOpenAPIIsValid (0.00s)
    openapi_test.go:23: load openapi.yaml: open openapi.yaml: no such file or directory
...
FAIL	github.com/tsix2019/omniviewplus/proto	0.5s
```

（Windows 上系统错误文本是 `The system cannot find the file specified.`。）

- [ ] **Step 4: 写接口描述**

创建 `proto/openapi.yaml`：

```yaml
openapi: 3.0.3
info:
  title: OmniViewPlus Hub API
  version: 0.1.0
  description: |
    REST API of the OmniViewPlus hub. All paths are served by `ovp-hub`.

    Conventions:
    - Field names are snake_case. Every time is a Unix timestamp in milliseconds.
    - Errors are `{"error": {"code": "...", "message": "..."}}` with a matching HTTP status.
    - List responses are `{"items": [...], "next_cursor": "..."}`; `next_cursor` is null on the last page.
      Paged lists accept `limit` (default 50, max 200) and `cursor`.
    - Authenticate with the `ovp_session` cookie (set by login) or `Authorization: Bearer ovp_pat_...`.
      Cookie-authenticated requests that change state must send `Content-Type: application/json`
      and an `Origin` (or `Referer`) header matching the request host.
    - `x-min-role` on an operation is the lowest role allowed to call it (`viewer` < `operator` < `admin`);
      operations without it are public.
    - While no user exists, every `/api/v1` operation except `/api/v1/setup` answers `409 setup_required`.
  contact:
    name: OmniViewPlus
    url: https://github.com/tsix2019/omniviewplus
    email: tsix2019@gmail.com
  license:
    name: Apache-2.0
    url: https://www.apache.org/licenses/LICENSE-2.0
servers:
  - url: /
security:
  - cookieAuth: []
  - bearerAuth: []
tags:
  - name: system
  - name: auth
  - name: me
  - name: devices
  - name: metrics
  - name: probes
  - name: users
  - name: stream

paths:
  /healthz:
    get:
      tags: [system]
      operationId: getHealth
      summary: Liveness check
      security: []
      responses:
        "200":
          description: The hub is running.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/Health" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/setup:
    get:
      tags: [auth]
      operationId: getSetup
      summary: Whether the first-run wizard is still required
      security: []
      responses:
        "200":
          description: Setup state.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/SetupStatus" }
        default: { $ref: "#/components/responses/Error" }
    post:
      tags: [auth]
      operationId: postSetup
      summary: Create the first administrator and sign in
      description: Only works while no user exists; afterwards it answers `409 already_initialized`.
      security: []
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/SetupRequest" }
      responses:
        "201":
          description: Administrator created; the session cookie is set.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/User" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/auth/login:
    post:
      tags: [auth]
      operationId: postLogin
      summary: Sign in
      description: |
        Error codes: `invalid_credentials` (401), `totp_required` (401, password was correct, resend with `totp`),
        `invalid_totp` (401), `locked` (429, with `Retry-After` seconds).
        `totp` accepts a 6-digit code or a one-time recovery code.
      security: []
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/LoginRequest" }
      responses:
        "200":
          description: Signed in; the session cookie is set.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/User" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/auth/logout:
    post:
      tags: [auth]
      operationId: postLogout
      summary: Sign out
      x-min-role: viewer
      responses:
        "204": { description: Signed out; the session cookie is cleared. }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/me:
    get:
      tags: [me]
      operationId: getMe
      summary: Current user
      x-min-role: viewer
      responses:
        "200":
          description: The caller.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/Me" }
        default: { $ref: "#/components/responses/Error" }
    patch:
      tags: [me]
      operationId: patchMe
      summary: Change own language
      x-min-role: viewer
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/PatchMeRequest" }
      responses:
        "200":
          description: Updated user.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/User" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/me/password:
    post:
      tags: [me]
      operationId: postMyPassword
      summary: Change own password
      description: Cookie session only (`session_required` with an API token). Ends the caller's other sessions. Error code `invalid_password` (400) when `current_password` is wrong.
      x-min-role: viewer
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/ChangePasswordRequest" }
      responses:
        "204": { description: Password changed. }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/me/totp/begin:
    post:
      tags: [me]
      operationId: postTotpBegin
      summary: Start enabling two-step verification
      description: Cookie session only. The secret stays pending for 10 minutes. `409 totp_already_enabled` if already on.
      x-min-role: viewer
      responses:
        "200":
          description: Secret to add to an authenticator app.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/TotpBegin" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/me/totp/confirm:
    post:
      tags: [me]
      operationId: postTotpConfirm
      summary: Confirm two-step verification with a code
      description: Cookie session only. Errors `invalid_totp` (400), `totp_not_started` (409).
      x-min-role: viewer
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/TotpConfirmRequest" }
      responses:
        "200":
          description: Two-step verification is on. The recovery codes are shown only once.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/TotpConfirm" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/me/totp:
    delete:
      tags: [me]
      operationId: deleteTotp
      summary: Turn two-step verification off
      description: Cookie session only.
      x-min-role: viewer
      responses:
        "204": { description: Two-step verification is off. }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/me/tokens:
    get:
      tags: [me]
      operationId: listMyTokens
      summary: List own API tokens
      x-min-role: viewer
      responses:
        "200":
          description: API tokens (never paged; next_cursor is always null).
          content:
            application/json:
              schema: { $ref: "#/components/schemas/ApiTokenList" }
        default: { $ref: "#/components/responses/Error" }
    post:
      tags: [me]
      operationId: createMyToken
      summary: Create an API token
      description: Cookie session only. The plain token is returned once.
      x-min-role: viewer
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/CreateApiTokenRequest" }
      responses:
        "201":
          description: Token created.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/ApiTokenCreated" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/me/tokens/{id}:
    delete:
      tags: [me]
      operationId: deleteMyToken
      summary: Delete an API token
      description: Cookie session only.
      x-min-role: viewer
      parameters:
        - $ref: "#/components/parameters/Id"
      responses:
        "204": { description: Token deleted. }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/overview:
    get:
      tags: [devices]
      operationId: getOverview
      summary: Summary numbers and every device with its key metrics
      x-min-role: viewer
      responses:
        "200":
          description: Overview.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/Overview" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/devices:
    post:
      tags: [devices]
      operationId: createDevice
      summary: Create a device
      description: Returns the device token once, with ready-to-paste install commands.
      x-min-role: operator
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/CreateDeviceRequest" }
      responses:
        "201":
          description: Device created.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/DeviceCreated" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/devices/{id}:
    parameters:
      - $ref: "#/components/parameters/Id"
    get:
      tags: [devices]
      operationId: getDevice
      summary: Device details and the latest value of every series
      x-min-role: viewer
      responses:
        "200":
          description: Device.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/DeviceDetail" }
        default: { $ref: "#/components/responses/Error" }
    patch:
      tags: [devices]
      operationId: patchDevice
      summary: Rename a device or change its group or note
      x-min-role: operator
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/PatchDeviceRequest" }
      responses:
        "200":
          description: Updated device.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/Device" }
        default: { $ref: "#/components/responses/Error" }
    delete:
      tags: [devices]
      operationId: deleteDevice
      summary: Delete a device with all its data and disconnect its agent
      x-min-role: operator
      responses:
        "204": { description: Device deleted. }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/devices/{id}/rotate-token:
    post:
      tags: [devices]
      operationId: rotateDeviceToken
      summary: Issue a new device token and disconnect the agent
      x-min-role: operator
      parameters:
        - $ref: "#/components/parameters/Id"
      responses:
        "200":
          description: New token (shown once).
          content:
            application/json:
              schema: { $ref: "#/components/schemas/DeviceToken" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/devices/{id}/series:
    get:
      tags: [metrics]
      operationId: listDeviceSeries
      summary: Series (metric + label) known for a device
      x-min-role: viewer
      parameters:
        - $ref: "#/components/parameters/Id"
      responses:
        "200":
          description: Series (never paged; next_cursor is always null).
          content:
            application/json:
              schema: { $ref: "#/components/schemas/SeriesList" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/devices/{id}/metrics:
    get:
      tags: [metrics]
      operationId: getDeviceMetrics
      summary: History of one or more metrics of a device
      description: |
        Resolution follows the range: up to 2 h raw samples, up to 48 h one-minute points (max 1440),
        longer one-hour points (max 1000). For raw samples `avg` and `max` are both the sample value.
      x-min-role: viewer
      parameters:
        - $ref: "#/components/parameters/Id"
        - name: metric
          in: query
          required: true
          description: Metric name; repeat the parameter for several metrics (max 20).
          schema:
            type: array
            minItems: 1
            maxItems: 20
            items: { type: string }
          style: form
          explode: true
        - $ref: "#/components/parameters/Label"
        - $ref: "#/components/parameters/From"
        - $ref: "#/components/parameters/To"
      responses:
        "200":
          description: One entry per series.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/MetricsResponse" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/metrics:
    get:
      tags: [metrics]
      operationId: getMetrics
      summary: History of one metric across devices (performance board)
      x-min-role: viewer
      parameters:
        - name: metric
          in: query
          required: true
          schema: { type: string }
        - $ref: "#/components/parameters/Label"
        - $ref: "#/components/parameters/From"
        - $ref: "#/components/parameters/To"
        - name: device
          in: query
          required: false
          description: Device id; repeat for several devices. Omitted means every device.
          schema:
            type: array
            items: { type: integer, format: int64 }
          style: form
          explode: true
      responses:
        "200":
          description: One entry per device and label.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/MetricsResponse" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/devices/{id}/inventory:
    get:
      tags: [devices]
      operationId: getDeviceInventory
      summary: Hardware and IP inventory reported by the agent
      x-min-role: viewer
      parameters:
        - $ref: "#/components/parameters/Id"
      responses:
        "200":
          description: Inventory; parts the agent has not sent yet are null.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/Inventory" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/devices/{id}/inventory/refresh:
    post:
      tags: [devices]
      operationId: refreshDeviceInventory
      summary: Ask the agent to resend its hardware inventory
      x-min-role: operator
      parameters:
        - $ref: "#/components/parameters/Id"
      responses:
        "200":
          description: Whether the request reached a connected agent.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/InventoryRefresh" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/enroll-tokens:
    get:
      tags: [devices]
      operationId: listEnrollTokens
      summary: List enrollment tokens
      x-min-role: operator
      responses:
        "200":
          description: Enrollment tokens (never paged; next_cursor is always null).
          content:
            application/json:
              schema: { $ref: "#/components/schemas/EnrollTokenList" }
        default: { $ref: "#/components/responses/Error" }
    post:
      tags: [devices]
      operationId: createEnrollToken
      summary: Create an enrollment token
      description: The plain token is returned once, with install commands usable on many machines.
      x-min-role: operator
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/CreateEnrollTokenRequest" }
      responses:
        "201":
          description: Token created.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/EnrollTokenCreated" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/enroll-tokens/{id}:
    delete:
      tags: [devices]
      operationId: deleteEnrollToken
      summary: Delete an enrollment token
      x-min-role: operator
      parameters:
        - $ref: "#/components/parameters/Id"
      responses:
        "204": { description: Token deleted. Devices already enrolled keep working. }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/devices/{id}/probes:
    parameters:
      - $ref: "#/components/parameters/Id"
    get:
      tags: [probes]
      operationId: listDeviceProbes
      summary: Probes of a device
      x-min-role: viewer
      responses:
        "200":
          description: Probes (never paged; next_cursor is always null).
          content:
            application/json:
              schema: { $ref: "#/components/schemas/ProbeList" }
        default: { $ref: "#/components/responses/Error" }
    post:
      tags: [probes]
      operationId: createProbe
      summary: Create a probe and push it to the agent
      x-min-role: operator
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/ProbeInput" }
      responses:
        "201":
          description: Probe created.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/Probe" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/probes/{id}:
    parameters:
      - $ref: "#/components/parameters/Id"
    put:
      tags: [probes]
      operationId: updateProbe
      summary: Replace a probe definition and push it to the agent
      x-min-role: operator
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/ProbeInput" }
      responses:
        "200":
          description: Updated probe.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/Probe" }
        default: { $ref: "#/components/responses/Error" }
    delete:
      tags: [probes]
      operationId: deleteProbe
      summary: Delete a probe and its history
      x-min-role: operator
      responses:
        "204": { description: Probe deleted. }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/probes/{id}/history:
    get:
      tags: [probes]
      operationId: getProbeHistory
      summary: Result history of a probe
      description: Ranges up to 6 h return every result (`resolution` "raw"); longer ranges return hourly aggregates ("1h").
      x-min-role: viewer
      parameters:
        - $ref: "#/components/parameters/Id"
        - $ref: "#/components/parameters/From"
        - $ref: "#/components/parameters/To"
      responses:
        "200":
          description: History, oldest first.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/ProbeHistory" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/users:
    get:
      tags: [users]
      operationId: listUsers
      summary: List users
      x-min-role: admin
      responses:
        "200":
          description: Users (never paged; next_cursor is always null).
          content:
            application/json:
              schema: { $ref: "#/components/schemas/UserList" }
        default: { $ref: "#/components/responses/Error" }
    post:
      tags: [users]
      operationId: createUser
      summary: Create a user
      description: The new user must change the password at first sign-in. `409 conflict` when the name is taken.
      x-min-role: admin
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/CreateUserRequest" }
      responses:
        "201":
          description: User created.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/User" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/users/{id}:
    parameters:
      - $ref: "#/components/parameters/Id"
    patch:
      tags: [users]
      operationId: patchUser
      summary: Change a user's role, disabled flag or password
      description: |
        Setting `password` forces a change at next sign-in and ends the user's sessions.
        `409 last_admin` when the change would leave no enabled administrator.
      x-min-role: admin
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/PatchUserRequest" }
      responses:
        "200":
          description: Updated user.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/User" }
        default: { $ref: "#/components/responses/Error" }
    delete:
      tags: [users]
      operationId: deleteUser
      summary: Delete a user
      description: "`409 cannot_delete_self` for the caller, `409 last_admin` for the last enabled administrator."
      x-min-role: admin
      responses:
        "204": { description: User deleted. }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/audit:
    get:
      tags: [users]
      operationId: listAudit
      summary: Audit log, newest first
      x-min-role: admin
      parameters:
        - $ref: "#/components/parameters/Limit"
        - $ref: "#/components/parameters/Cursor"
      responses:
        "200":
          description: One page of audit entries.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/AuditList" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/system/about:
    get:
      tags: [system]
      operationId: getAbout
      summary: Version, project links, contact and update status
      x-min-role: viewer
      responses:
        "200":
          description: About.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/About" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/system/backups:
    get:
      tags: [system]
      operationId: listBackups
      summary: List database backups, newest first
      x-min-role: admin
      responses:
        "200":
          description: Backups (never paged; next_cursor is always null).
          content:
            application/json:
              schema: { $ref: "#/components/schemas/BackupList" }
        default: { $ref: "#/components/responses/Error" }
    post:
      tags: [system]
      operationId: createBackup
      summary: Back up the database now
      x-min-role: admin
      responses:
        "201":
          description: Backup written.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/Backup" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/system/backups/{name}:
    get:
      tags: [system]
      operationId: downloadBackup
      summary: Download a backup file
      x-min-role: admin
      parameters:
        - name: name
          in: path
          required: true
          description: File name as listed, e.g. `ovp-20270115-030000.db`.
          schema:
            type: string
            pattern: '^ovp-[0-9]{8}-[0-9]{6}\.db$'
      responses:
        "200":
          description: The SQLite database file.
          content:
            application/octet-stream:
              schema:
                type: string
                format: binary
        default: { $ref: "#/components/responses/Error" }

  /api/v1/stream:
    get:
      tags: [stream]
      operationId: getStream
      summary: Server-Sent Events
      description: |
        `text/event-stream`. The stream opens with the comment `: ok`; `: keep-alive` follows every 20 s.
        Each event is `event: <name>` + `data: <json>`. At most 6 concurrent streams per user (`429 too_many_streams`).

        | topic | event | data schema |
        |---|---|---|
        | `overview` | `device.status` | `StreamDeviceStatus` (on connect and disconnect of an agent) |
        | `overview` | `device.summary` | `StreamDeviceSummary` (at most one per device every 5 s) |
        | `device:<id>` | `metrics` | `StreamMetrics` (one per report) |
        | `device:<id>` | `probe` | `StreamProbe` |
        | `alerts` | `alert.fired`, `alert.resolved` | the alert object (defined with the alert routes) |

        While a `device:<id>` topic has subscribers the hub keeps that agent reporting every second.
      x-min-role: viewer
      parameters:
        - name: topics
          in: query
          required: true
          description: Comma-separated topics, e.g. `overview,alerts,device:12` (max 32).
          schema: { type: string }
      responses:
        "200":
          description: Event stream.
          content:
            text/event-stream: {}
        default: { $ref: "#/components/responses/Error" }

components:
  securitySchemes:
    cookieAuth:
      type: apiKey
      in: cookie
      name: ovp_session
    bearerAuth:
      type: http
      scheme: bearer
      description: "Personal API token: `ovp_pat_` followed by 43 characters. `read` tokens may only send GET requests."

  parameters:
    Id:
      name: id
      in: path
      required: true
      schema: { type: integer, format: int64, minimum: 1 }
    Limit:
      name: limit
      in: query
      required: false
      schema: { type: integer, minimum: 1, maximum: 200, default: 50 }
    Cursor:
      name: cursor
      in: query
      required: false
      description: Value of `next_cursor` from the previous page.
      schema: { type: string }
    From:
      name: from
      in: query
      required: false
      description: Start of the range, Unix ms. Default is one hour before `to`.
      schema: { type: integer, format: int64 }
    To:
      name: to
      in: query
      required: false
      description: End of the range, Unix ms. Default is now.
      schema: { type: integer, format: int64 }
    Label:
      name: label
      in: query
      required: false
      description: Only this label (send it empty for the unlabeled series). Omitted means every label.
      allowEmptyValue: true
      schema: { type: string }

  responses:
    Error:
      description: |
        Error. Common codes: `bad_request` (400), `unauthorized` (401), `forbidden`, `read_only_token`,
        `csrf_failed`, `session_required`, `password_change_required` (403), `not_found` (404),
        `conflict`, `setup_required` (409), `unsupported_media_type` (415), `internal` (500).
      content:
        application/json:
          schema: { $ref: "#/components/schemas/Error" }

  schemas:
    Error:
      type: object
      required: [error]
      properties:
        error:
          type: object
          required: [code, message]
          properties:
            code: { type: string }
            message: { type: string }

    Health:
      type: object
      required: [status]
      properties:
        status: { type: string, enum: [ok] }

    Role:
      type: string
      enum: [viewer, operator, admin]

    Severity:
      type: string
      enum: [info, warning, critical]

    User:
      type: object
      required: [id, username, role, locale, totp_enabled, must_change_password, disabled, created_at]
      properties:
        id: { type: integer, format: int64 }
        username: { type: string }
        role: { $ref: "#/components/schemas/Role" }
        locale: { type: string, description: 'Empty (follow the browser), "en" or "zh-CN".' }
        totp_enabled: { type: boolean }
        must_change_password: { type: boolean }
        disabled: { type: boolean }
        created_at: { type: integer, format: int64 }

    UserList:
      type: object
      required: [items, next_cursor]
      properties:
        items:
          type: array
          items: { $ref: "#/components/schemas/User" }
        next_cursor: { type: string, nullable: true }

    Me:
      type: object
      required: [user, via_token, read_only]
      properties:
        user: { $ref: "#/components/schemas/User" }
        via_token: { type: boolean, description: Authenticated with an API token rather than a session. }
        read_only: { type: boolean, description: The API token has the read scope. }

    SetupStatus:
      type: object
      required: [required]
      properties:
        required: { type: boolean }

    SetupRequest:
      type: object
      required: [username, password]
      properties:
        username: { type: string, pattern: '^[A-Za-z0-9_.-]{1,64}$' }
        password: { type: string, minLength: 10, maxLength: 256 }
        locale: { type: string, enum: ["", en, zh-CN] }

    LoginRequest:
      type: object
      required: [username, password]
      properties:
        username: { type: string }
        password: { type: string }
        totp: { type: string, description: 6-digit code or recovery code. }

    PatchMeRequest:
      type: object
      required: [locale]
      properties:
        locale: { type: string, enum: ["", en, zh-CN] }

    ChangePasswordRequest:
      type: object
      required: [current_password, new_password]
      properties:
        current_password: { type: string }
        new_password: { type: string, minLength: 10, maxLength: 256 }

    TotpBegin:
      type: object
      required: [secret, otpauth_uri]
      properties:
        secret: { type: string, description: Base32 secret for manual entry. }
        otpauth_uri: { type: string, description: "otpauth:// URI to render as a QR code." }

    TotpConfirmRequest:
      type: object
      required: [code]
      properties:
        code: { type: string }

    TotpConfirm:
      type: object
      required: [recovery_codes]
      properties:
        recovery_codes:
          type: array
          minItems: 8
          maxItems: 8
          items: { type: string }

    ApiToken:
      type: object
      required: [id, name, scope, expires_at, last_used_at, created_at]
      properties:
        id: { type: integer, format: int64 }
        name: { type: string }
        scope: { type: string, enum: [read, write] }
        expires_at: { type: integer, format: int64, nullable: true, description: Null never expires. }
        last_used_at: { type: integer, format: int64, nullable: true }
        created_at: { type: integer, format: int64 }

    ApiTokenList:
      type: object
      required: [items, next_cursor]
      properties:
        items:
          type: array
          items: { $ref: "#/components/schemas/ApiToken" }
        next_cursor: { type: string, nullable: true }

    CreateApiTokenRequest:
      type: object
      required: [name, scope]
      properties:
        name: { type: string, minLength: 1, maxLength: 64 }
        scope: { type: string, enum: [read, write] }
        expires_at: { type: integer, format: int64, nullable: true }

    ApiTokenCreated:
      type: object
      required: [api_token, token]
      properties:
        api_token: { $ref: "#/components/schemas/ApiToken" }
        token: { type: string, description: "Plain token, shown once: ovp_pat_..." }

    DeviceStatus:
      type: string
      enum: [online, offline, never]
      description: '"never" means the agent has not connected yet.'

    Device:
      type: object
      required: [id, name, group, note, hostname, os, arch, platform, kernel, agent_version, install_type,
                 unsupported, last_seen, last_ip, created_at, online, status]
      properties:
        id: { type: integer, format: int64 }
        name: { type: string }
        group: { type: string }
        note: { type: string }
        hostname: { type: string }
        os: { type: string }
        arch: { type: string }
        platform: { type: string }
        kernel: { type: string }
        agent_version: { type: string }
        install_type: { type: string }
        unsupported:
          type: array
          description: Metric names this agent cannot report.
          items: { type: string }
        last_seen: { type: integer, format: int64, description: 0 if never. }
        last_ip: { type: string }
        created_at: { type: integer, format: int64 }
        online: { type: boolean }
        status: { $ref: "#/components/schemas/DeviceStatus" }

    LatestValue:
      type: object
      required: [metric, label, ts, value]
      properties:
        metric: { type: string }
        label: { type: string }
        ts: { type: integer, format: int64 }
        value: { type: number }

    DeviceDetail:
      type: object
      required: [device, latest]
      properties:
        device: { $ref: "#/components/schemas/Device" }
        latest:
          type: array
          items: { $ref: "#/components/schemas/LatestValue" }

    DeviceSummary:
      type: object
      required: [id, name, group, note, hostname, os, arch, platform, agent_version, last_ip, last_seen, online,
                 status, cpu, mem, disk_max, rx_bps, tx_bps, uptime, probes_total, probes_failing, alerts_firing]
      properties:
        id: { type: integer, format: int64 }
        name: { type: string }
        group: { type: string }
        note: { type: string }
        hostname: { type: string }
        os: { type: string }
        arch: { type: string }
        platform: { type: string }
        agent_version: { type: string }
        last_ip: { type: string }
        last_seen: { type: integer, format: int64 }
        online: { type: boolean }
        status: { $ref: "#/components/schemas/DeviceStatus" }
        cpu: { type: number, nullable: true, description: "cpu.usage in %; null when offline or unknown." }
        mem: { type: number, nullable: true, description: "mem.usage in %." }
        disk_max: { type: number, nullable: true, description: "Highest disk.usage over all mount points, in %." }
        rx_bps: { type: number, nullable: true, description: Total net.rx_bps in bytes per second. }
        tx_bps: { type: number, nullable: true, description: Total net.tx_bps in bytes per second. }
        uptime: { type: number, nullable: true, description: Seconds. }
        probes_total: { type: integer, description: Enabled probes. }
        probes_failing: { type: integer, description: Enabled probes whose last result failed. }
        alerts_firing: { type: integer }

    OverviewSummary:
      type: object
      required: [total, online, offline, never_connected, firing_alerts, failing_probes]
      properties:
        total: { type: integer }
        online: { type: integer }
        offline: { type: integer }
        never_connected: { type: integer }
        firing_alerts: { type: integer }
        failing_probes: { type: integer }

    Overview:
      type: object
      required: [summary, groups, devices]
      properties:
        summary: { $ref: "#/components/schemas/OverviewSummary" }
        groups:
          type: array
          description: Distinct non-empty group names, sorted.
          items: { type: string }
        devices:
          type: array
          items: { $ref: "#/components/schemas/DeviceSummary" }

    SeriesInfo:
      type: object
      required: [metric, label, last_ts, last_value]
      properties:
        metric: { type: string }
        label: { type: string }
        last_ts: { type: integer, format: int64 }
        last_value: { type: number }

    SeriesList:
      type: object
      required: [items, next_cursor]
      properties:
        items:
          type: array
          items: { $ref: "#/components/schemas/SeriesInfo" }
        next_cursor: { type: string, nullable: true }

    MetricPoint:
      type: object
      required: [ts, avg, max]
      properties:
        ts: { type: integer, format: int64 }
        avg: { type: number }
        max: { type: number }

    MetricSeries:
      type: object
      required: [device_id, metric, label, points]
      properties:
        device_id: { type: integer, format: int64 }
        metric: { type: string }
        label: { type: string }
        points:
          type: array
          items: { $ref: "#/components/schemas/MetricPoint" }

    MetricsResponse:
      type: object
      required: [from, to, series]
      properties:
        from: { type: integer, format: int64 }
        to: { type: integer, format: int64 }
        series:
          type: array
          items: { $ref: "#/components/schemas/MetricSeries" }

    Inventory:
      type: object
      required: [hardware, hardware_updated_at, netinfo, netinfo_updated_at]
      properties:
        hardware:
          type: object
          nullable: true
          additionalProperties: true
          description: 'Hardware JSON as sent by the agent: {host, cpu, memory, disks, nics, board}.'
        hardware_updated_at: { type: integer, format: int64, nullable: true }
        netinfo:
          type: object
          nullable: true
          additionalProperties: true
          description: '{private_ips, public_ip, public_ip_source}.'
        netinfo_updated_at: { type: integer, format: int64, nullable: true }

    InventoryRefresh:
      type: object
      required: [sent]
      properties:
        sent: { type: boolean, description: False when the agent is offline. }

    CreateDeviceRequest:
      type: object
      required: [name]
      properties:
        name: { type: string, minLength: 1, maxLength: 64 }
        group: { type: string, maxLength: 64 }
        note: { type: string, maxLength: 512 }

    PatchDeviceRequest:
      type: object
      properties:
        name: { type: string, minLength: 1, maxLength: 64 }
        group: { type: string, maxLength: 64 }
        note: { type: string, maxLength: 512 }

    InstallCommands:
      type: object
      required: [sh, ps1]
      properties:
        sh: { type: string, description: One-line command for Linux and macOS. }
        ps1: { type: string, description: One-line PowerShell command for Windows. }

    DeviceCreated:
      type: object
      required: [device, token, install]
      properties:
        device: { $ref: "#/components/schemas/Device" }
        token: { type: string, description: "Plain device token, shown once: ovp_dev_..." }
        install: { $ref: "#/components/schemas/InstallCommands" }

    DeviceToken:
      type: object
      required: [token, install]
      properties:
        token: { type: string }
        install: { $ref: "#/components/schemas/InstallCommands" }

    EnrollToken:
      type: object
      required: [id, name, group, expires_at, max_uses, uses, created_at]
      properties:
        id: { type: integer, format: int64 }
        name: { type: string }
        group: { type: string, description: Group that enrolled devices join. }
        expires_at: { type: integer, format: int64, nullable: true, description: Null never expires. }
        max_uses: { type: integer, description: 0 is unlimited. }
        uses: { type: integer }
        created_at: { type: integer, format: int64 }

    EnrollTokenList:
      type: object
      required: [items, next_cursor]
      properties:
        items:
          type: array
          items: { $ref: "#/components/schemas/EnrollToken" }
        next_cursor: { type: string, nullable: true }

    CreateEnrollTokenRequest:
      type: object
      required: [name]
      properties:
        name: { type: string, minLength: 1, maxLength: 64 }
        group: { type: string, maxLength: 64 }
        expires_at: { type: integer, format: int64, nullable: true }
        max_uses: { type: integer, minimum: 0, maximum: 100000 }

    EnrollTokenCreated:
      type: object
      required: [enroll_token, token, install]
      properties:
        enroll_token: { $ref: "#/components/schemas/EnrollToken" }
        token: { type: string, description: "Plain enrollment token, shown once: ovp_enr_..." }
        install: { $ref: "#/components/schemas/InstallCommands" }

    ProbeKind:
      type: string
      enum: [http, tcp, process]

    Probe:
      type: object
      required: [id, device_id, name, kind, target, interval_sec, timeout_sec, expect, expect_status, severity,
                 enabled, last_ok, last_checked_at]
      properties:
        id: { type: integer, format: int64 }
        device_id: { type: integer, format: int64 }
        name: { type: string }
        kind: { $ref: "#/components/schemas/ProbeKind" }
        target: { type: string, description: "http: URL; tcp: host:port; process: process name." }
        interval_sec: { type: integer }
        timeout_sec: { type: integer }
        expect: { type: string, description: "http only: keyword the body must contain; may be empty." }
        expect_status: { type: integer, description: "http only: expected status; 0 accepts 200-399." }
        severity: { $ref: "#/components/schemas/Severity" }
        enabled: { type: boolean }
        last_ok: { type: boolean, nullable: true, description: Null until the first result arrives. }
        last_checked_at: { type: integer, format: int64, description: 0 until the first result arrives. }

    ProbeList:
      type: object
      required: [items, next_cursor]
      properties:
        items:
          type: array
          items: { $ref: "#/components/schemas/Probe" }
        next_cursor: { type: string, nullable: true }

    ProbeInput:
      type: object
      required: [name, kind, target]
      properties:
        name: { type: string, minLength: 1, maxLength: 64 }
        kind: { $ref: "#/components/schemas/ProbeKind" }
        target: { type: string, minLength: 1, maxLength: 512 }
        interval_sec: { type: integer, minimum: 10, maximum: 3600, default: 60 }
        timeout_sec: { type: integer, minimum: 1, maximum: 30, default: 10 }
        expect: { type: string, maxLength: 256, default: "" }
        expect_status: { type: integer, minimum: 0, maximum: 599, default: 0 }
        severity: { type: string, enum: [info, warning, critical], default: warning }
        enabled: { type: boolean, default: true }

    ProbeHistoryPoint:
      type: object
      required: [ts, ok_count, total, latency_ms, detail]
      properties:
        ts: { type: integer, format: int64, description: Check time (raw) or start of the hour (1h). }
        ok_count: { type: integer, description: Successful checks; 0 or 1 for raw points. }
        total: { type: integer, description: Checks in this point; 1 for raw points. }
        latency_ms: { type: number, description: Latency (raw) or average latency (1h). }
        detail: { type: string, description: Failure reason for raw points; empty otherwise. }

    ProbeHistory:
      type: object
      required: [probe_id, from, to, resolution, points]
      properties:
        probe_id: { type: integer, format: int64 }
        from: { type: integer, format: int64 }
        to: { type: integer, format: int64 }
        resolution: { type: string, enum: [raw, 1h] }
        points:
          type: array
          items: { $ref: "#/components/schemas/ProbeHistoryPoint" }

    CreateUserRequest:
      type: object
      required: [username, password, role]
      properties:
        username: { type: string, pattern: '^[A-Za-z0-9_.-]{1,64}$' }
        password: { type: string, minLength: 10, maxLength: 256 }
        role: { $ref: "#/components/schemas/Role" }

    PatchUserRequest:
      type: object
      properties:
        role: { $ref: "#/components/schemas/Role" }
        disabled: { type: boolean }
        password: { type: string, minLength: 10, maxLength: 256 }

    AuditEntry:
      type: object
      required: [id, at, user_id, username, ip, action, target, detail]
      properties:
        id: { type: integer, format: int64 }
        at: { type: integer, format: int64 }
        user_id: { type: integer, format: int64, nullable: true, description: Null for anonymous and command-line actions. }
        username: { type: string }
        ip: { type: string }
        action: { type: string, description: 'For example "device.create", "login.fail".' }
        target: { type: string, description: 'For example "device:12".' }
        detail:
          type: object
          additionalProperties: true

    AuditList:
      type: object
      required: [items, next_cursor]
      properties:
        items:
          type: array
          items: { $ref: "#/components/schemas/AuditEntry" }
        next_cursor: { type: string, nullable: true }

    UpdateInfo:
      type: object
      required: [enabled, checked_at, latest, available, notes_url]
      properties:
        enabled: { type: boolean, description: Whether update checks are on (OVP_UPDATE_CHECK). }
        checked_at: { type: integer, format: int64, nullable: true, description: Null when never checked. }
        latest: { type: string, nullable: true, description: Latest released version without the v prefix. }
        available: { type: boolean, description: True when latest is newer than version. }
        notes_url: { type: string, nullable: true }

    About:
      type: object
      required: [name, version, commit, built, repo_url, issues_url, site_url, contact_email, license,
                 install_type, update]
      properties:
        name: { type: string }
        version: { type: string }
        commit: { type: string }
        built: { type: string }
        repo_url: { type: string }
        issues_url: { type: string }
        site_url: { type: string }
        contact_email: { type: string }
        license: { type: string }
        install_type: { type: string, enum: [binary, docker, package] }
        update: { $ref: "#/components/schemas/UpdateInfo" }

    Backup:
      type: object
      required: [name, size, created_at]
      properties:
        name: { type: string }
        size: { type: integer, format: int64, description: Bytes. }
        created_at: { type: integer, format: int64 }

    BackupList:
      type: object
      required: [items, next_cursor]
      properties:
        items:
          type: array
          items: { $ref: "#/components/schemas/Backup" }
        next_cursor: { type: string, nullable: true }

    StreamDeviceStatus:
      type: object
      required: [id, online, last_seen]
      properties:
        id: { type: integer, format: int64 }
        online: { type: boolean }
        last_seen: { type: integer, format: int64 }

    StreamDeviceSummary:
      type: object
      required: [id, cpu, mem, disk_max, rx_bps, tx_bps]
      properties:
        id: { type: integer, format: int64 }
        cpu: { type: number, nullable: true }
        mem: { type: number, nullable: true }
        disk_max: { type: number, nullable: true }
        rx_bps: { type: number, nullable: true }
        tx_bps: { type: number, nullable: true }

    StreamMetrics:
      type: object
      required: [ts, samples]
      properties:
        ts: { type: integer, format: int64 }
        samples:
          type: array
          items:
            type: object
            required: [metric, label, value]
            properties:
              metric: { type: string }
              label: { type: string }
              value: { type: number }

    StreamProbe:
      type: object
      required: [id, ok, latency_ms, checked_at]
      properties:
        id: { type: integer, format: int64, description: Probe id. }
        ok: { type: boolean }
        latency_ms: { type: integer }
        checked_at: { type: integer, format: int64 }
```

- [ ] **Step 5: 运行测试，确认通过**

Run: `go test ./proto/`

Expected: `ok  	github.com/tsix2019/omniviewplus/proto	<耗时>`。

Run: `go vet ./proto/`

Expected: 没有任何输出。

- [ ] **Step 6: 提交**

```bash
git add proto/openapi.yaml proto/openapi_test.go go.mod go.sum
git commit -m "feat(proto): add OpenAPI description for auth, device, probe, user and system routes"
```

---

### Task 10: 接口：服务骨架、中间件与测试环境

`hub/api` 的骨架：规格第 19 节规定的 `Server`、`Deps`、`Handle`、`HandlerFunc`、`WriteJSON`、`Error`、`DecodeJSON`、`Audit`，以及所有路由共用的中间件链。本任务还建立整个包的测试环境 `testenv_test.go`——之后每个路由任务的测试都通过它发请求，响应会被自动对照 `proto/openapi.yaml` 校验。

本任务不注册任何业务路由；测试用 `/api/v1/test/…` 下的临时路由验证中间件（这个前缀不参加契约校验）。

**Files:**
- Create: `hub/api/respond.go`
- Create: `hub/api/cfg.go`
- Create: `hub/api/origin.go`
- Create: `hub/api/server.go`
- Test: `hub/api/testenv_test.go`
- Test: `hub/api/server_test.go`

**Interfaces:**
- Consumes（本任务用到的已有接口，签名与文档注释原样列出）:

  `internal/clock`（计划 1）

  ```go
  // Clock is the source of time for every time-dependent component.
  type Clock interface {
  	Now() time.Time
  	NewTicker(d time.Duration) Ticker
  	After(d time.Duration) <-chan time.Time
  }
  // Ticker delivers ticks on C() until Stop is called.
  type Ticker interface {
  	C() <-chan time.Time
  	Stop()
  }
  func (realClock) Now() time.Time
  // Fake is a manually driven Clock for tests. Time only moves when Advance is
  // called. It is safe for concurrent use.
  type Fake struct { /* … */ }
  // NewFake returns a Fake whose current time is start.
  func NewFake(start time.Time) *Fake
  // Now returns the fake current time.
  func (f *Fake) Now() time.Time
  // Advance moves the fake time forward by d and fires every After channel and
  // ticker that becomes due, in chronological order. It panics if d < 0.
  func (f *Fake) Advance(d time.Duration)
  ```

  `hub/config`（计划 3）

  ```go
  type Retention struct{ Raw, M1, H1, Alerts, Audit time.Duration }
  type Backup struct {
  	Dir      string
  	Interval time.Duration // 0 disables scheduled backups
  	Keep     int
  }
  type Update struct {
  	Check        bool
  	GitHubMirror string
  }
  type Config struct {
  	Listen         string
  	DataDir        string
  	PublicURL      string
  	TLSCert        string
  	TLSKey         string
  	TrustedProxies []netip.Prefix
  	ReportInterval time.Duration
  	Retention      Retention
  	MinFreeMB      int
  	Backup         Backup
  	MasterKey      string
  	Update         Update
  	LogLevel       string
  	ConfigFile     string
  }
  ```

  `hub/secret`（计划 3）

  ```go
  // Box seals and unseals small secrets with AES-256-GCM.
  type Box struct{ aead cipher.AEAD }
  // Open returns a Box keyed by envKey (the value of OVP_MASTER_KEY) or, when
  // envKey is empty, by <dataDir>/master.key, which is generated on first use.
  func Open(dataDir string, envKey string) (*Box, error)
  ```

  `hub/store`（计划 3）

  ```go
  var (
  	ErrNotFound = errors.New("store: not found")
  	ErrClosed   = errors.New("store: closed")
  )
  type Store struct { /* … */ }
  // Open opens (creating and migrating if necessary) the database at path.
  func Open(ctx context.Context, path string, clk clock.Clock) (*Store, error)
  // Close flushes buffered rows, stops the writer and closes the database.
  func (s *Store) Close() error
  // Reader returns the read-only connection pool.
  func (s *Store) Reader() *sql.DB
  ```

  `hub/ingest`（计划 3）

  ```go
  // Hub accepts agent connections; it is an http.Handler mounted on /ws/agent.
  type Hub struct { /* … */ }
  // Options configures New.
  type Options struct {
  	Store          *store.Store
  	Clock          clock.Clock
  	ReportInterval time.Duration
  	HubVersion     string
  	OnReport       func(deviceID int64, tsMS int64, samples []*ovpv1.Sample)
  	OnProbe        func(deviceID int64, r *ovpv1.ProbeResult)
  	OnStatus       func(deviceID int64, online bool)
  }
  func New(o Options) *Hub
  func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request)
  // Close tells every agent to go away.
  func (h *Hub) Close()
  ```

  `hub/store`（本计划 Task 1）

  ```go
  // ErrConflict is returned when a UNIQUE constraint rejects a write.
  var ErrConflict = errors.New("store: conflict")

  // User is one row of the users table.
  type User struct {
  	ID                 int64
  	Username           string
  	PasswordHash       string
  	Role               string // admin | operator | viewer
  	TOTPSecretEnc      []byte // nil when two-step verification is off
  	MustChangePassword bool
  	Disabled           bool
  	Locale             string
  	CreatedAt          int64 // Unix milliseconds
  }

  func (s *Store) CountUsers(ctx context.Context) (int, error)

  func (s *Store) CreateUser(ctx context.Context, username, passwordHash, role string, mustChange bool, nowMS int64) (int64, error)

  func (s *Store) UserByID(ctx context.Context, id int64) (*User, error)

  func (s *Store) SetUserPassword(ctx context.Context, id int64, passwordHash string, mustChange bool) error

  // Session is one row of the sessions table. Only the SHA-256 of the cookie value is stored.
  type Session struct {
  	IDHash    string
  	UserID    int64
  	CreatedAt int64
  	ExpiresAt int64
  	IP        string
  	UserAgent string
  }

  func (s *Store) CreateSession(ctx context.Context, se Session) error

  func (s *Store) SessionByHash(ctx context.Context, idHash string) (*Session, error)

  func (s *Store) DeleteExpiredSessions(ctx context.Context, nowMS int64) error

  func (s *Store) CreateAPIToken(ctx context.Context, userID int64, name, tokenHash, scope string, expiresAt *int64, nowMS int64) (int64, error)
  ```

  `hub/store`（本计划 Task 2）

  ```go
  // AuditEntry is one row of the audit_log table. Detail is a JSON object without secrets.
  type AuditEntry struct {
  	ID       int64
  	At       int64
  	UserID   *int64 // nil for anonymous or command-line actions
  	Username string
  	IP       string
  	Action   string
  	Target   string
  	Detail   string
  }

  func (s *Store) AppendAudit(ctx context.Context, e AuditEntry) error

  // ListAudit returns entries newest first. beforeID = 0 starts at the newest
  // entry; otherwise only entries with id < beforeID are returned.
  func (s *Store) ListAudit(ctx context.Context, beforeID int64, limit int) ([]AuditEntry, error)
  ```

  `hub/auth`（本计划 Task 4）

  ```go
  // Role is a user role. Roles are ordered viewer < operator < admin.
  type Role string

  const (
  	RoleViewer   Role = "viewer"
  	RoleOperator Role = "operator"
  	RoleAdmin    Role = "admin"
  )

  // Valid reports whether r is one of the three known roles.
  func (r Role) Valid() bool

  // AtLeast reports whether r grants everything min grants. Unknown roles grant nothing.
  func (r Role) AtLeast(min Role) bool

  // Principal is the authenticated caller of a request.
  type Principal struct {
  	UserID   int64
  	Username string
  	Role     Role
  	ViaToken bool
  	ReadOnly bool // API token with the read scope
  }

  // WithPrincipal returns a context carrying p.
  func WithPrincipal(ctx context.Context, p *Principal) context.Context

  // FromContext returns the principal stored by WithPrincipal.
  func FromContext(ctx context.Context) (*Principal, bool)
  ```

  `hub/auth`（本计划 Task 5）

  ```go
  const (
  	SessionCookie = "ovp_session"
  	SessionTTL = 7 * 24 * time.Hour
  	APITokenPrefix = ingest.PrefixAPI
  )

  var (
  	ErrUnauthenticated     = errors.New("auth: not authenticated")
  	ErrInvalidCredentials  = errors.New("auth: invalid username or password")
  	ErrTOTPRequired        = errors.New("auth: verification code required")
  	ErrInvalidTOTP         = errors.New("auth: invalid verification code")
  	ErrTOTPAlreadyEnabled  = errors.New("auth: two-step verification is already enabled")
  	ErrTOTPNotStarted      = errors.New("auth: two-step verification setup was not started or has expired")
  	ErrInvalidTokenRequest = errors.New("auth: invalid API token request")
  )

  // LockedError is returned by Login while the IP address or user name is locked out.
  type LockedError struct {
  	Until time.Time
  	JustLocked bool
  }

  func (e *LockedError) Error() string

  // Authenticated is the result of authenticating a request.
  type Authenticated struct {
  	Principal Principal
  	User      *store.User
  	SessionID string
  	RenewedUntil time.Time
  }

  // Service ties the users, sessions and api_tokens tables to the auth primitives.
  type Service struct {
  	HashCost int
  	Limiter *Limiter
  }

  func NewService(st *store.Store, box *secret.Box, clk clock.Clock) *Service

  // HashSessionID returns the value stored in sessions.id_hash for a cookie value.
  func HashSessionID(id string) string

  // CreateSession starts a session and returns the cookie value (32 random bytes, base64url).
  func (s *Service) CreateSession(ctx context.Context, userID int64, ip, userAgent string) (id string, expires time.Time, err error)

  // CreateAPIToken issues "ovp_pat_<43 chars>". scope is "read" or "write";
  // expiresAt (Unix ms) may be nil for a token that never expires.
  func (s *Service) CreateAPIToken(ctx context.Context, userID int64, name, scope string, expiresAt *int64) (plain string, tok *store.APIToken, err error)

  // Authenticate resolves the caller of r: a Bearer API token if an
  // Authorization header is present, otherwise the session cookie.
  func (s *Service) Authenticate(r *http.Request) (*Authenticated, error)

  // Hash hashes a password with the service's cost after checking the length policy.
  func (s *Service) Hash(password string) (string, error)
  ```

  `hub/stream`（本计划 Task 6）

  ```go
  // Bus fans events out to subscribers by topic.
  type Bus struct { /* … */ }

  func NewBus() *Bus
  ```

  `hub/stream`（本计划 Task 7）

  ```go
  // Bridge turns ingest callbacks into bus events and keeps watched devices in
  // fast-report mode.
  type Bridge struct { /* … */ }

  // Run calls Tick every BoostInterval until ctx is done.
  func (b *Bridge) Run(ctx context.Context)
  ```

  `hub/stream`（本计划 Task 8）

  ```go
  // SSE serves bus events as Server-Sent Events.
  type SSE struct { /* … */ }

  func NewSSE(bus *Bus, clk clock.Clock) *SSE
  ```

- Produces（后续任务依赖的名字与类型；实现见各步骤的完整代码）:

  `hub/api/respond.go`

  ```go
  func (e *apiError) Error() string
  func Error(status int, code, message string) error
  func badRequest(message string) error
  func notFound() error
  func WriteJSON(w http.ResponseWriter, status int, v any)
  func DecodeJSON(r *http.Request, v any) error
  type list[T any] struct {
  	Items      []T     `json:"items"`
  	NextCursor *string `json:"next_cursor"`
  }
  func newList[T any](items []T) list[T]
  func pathID(r *http.Request, name string) (int64, error)
  func pageParams(r *http.Request) (limit int, cursor string, err error)
  func rangeParams(r *http.Request, nowMS int64) (from, to int64, err error)
  ```

  `hub/api/cfg.go`

  ```go
  func (s *Server) publicURL() string
  func (s *Server) backupDir() string
  func (s *Server) backupKeep() int
  func (s *Server) updateCheckEnabled() bool
  ```

  `hub/api/origin.go`

  ```go
  func clientIP(r *http.Request) string
  func NoteForwardedProto(r *http.Request, trusted []netip.Prefix) *http.Request
  func IsHTTPS(r *http.Request) bool
  ```

  `hub/api/server.go`

  ```go
  type Deps struct {
  	Store  *store.Store
  	Ingest *ingest.Hub
  	Bus    *stream.Bus
  	Secret *secret.Box
  	Clock  clock.Clock
  	Config *config.Config
  }
  type HandlerFunc func(w http.ResponseWriter, r *http.Request) error
  type Route struct {
  	Pattern string    // e.g. "GET /api/v1/devices/{id}"
  	Min     auth.Role // lowest role allowed; empty for public routes
  	Public  bool
  }
  type Server struct {
  	d    Deps
  	mux  *http.ServeMux
  	auth *auth.Service
  	sse  *stream.SSE
  	ing  ingestAPI

  	setupDone atomic.Bool

  	mu         sync.Mutex
  	routes     []Route
  	fallback   http.Handler
  	onSecurity func(title, body string)
  }
  var registrars []func(*Server)
  func New(d Deps) *Server
  func (s *Server) Handler() http.Handler
  func (s *Server) Handle(pattern string, min auth.Role, h HandlerFunc)
  func (s *Server) handlePublic(pattern string, h HandlerFunc)
  func (s *Server) HandlePublic(pattern string, h http.HandlerFunc)
  func (s *Server) SetFallback(h http.Handler)
  func (s *Server) OnSecurity(fn func(title, body string))
  func (s *Server) fireSecurity(title, body string)
  func (s *Server) Routes() []Route
  func stateOf(r *http.Request) *reqState
  func principal(r *http.Request) *auth.Principal
  func isMutating(method string) bool
  func (s *Server) isSetUp(ctx context.Context) (bool, error)
  func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, id string)
  func (s *Server) StartSession(w http.ResponseWriter, r *http.Request, userID int64) error
  func (s *Server) clearSessionCookie(w http.ResponseWriter, r *http.Request)
  func (s *Server) Audit(r *http.Request, action, target string, detail any)
  func (s *Server) auditAs(r *http.Request, userID *int64, username, action, target string, detail any)
  ```

  `hub/api/testenv_test.go`

  ```go
  const (
  	testOrigin   = "http://hub.test"
  	testPassword = "correct-horse-battery"
  	// testRoutePrefix marks routes that tests register themselves; they are not in openapi.yaml.
  	testRoutePrefix = "/api/v1/test/"
  )
  var (
  	specOnce sync.Once
  	specDoc  *openapi3.T
  	specErr  error

  	coveredMu   sync.Mutex
  	covered     = map[string]bool{} // route pattern -> a 2xx response was validated
  	knownRoutes = map[string]bool{} // every API route any test server registered
  )
  func loadSpec(t *testing.T) *openapi3.T
  func operationFor(doc *openapi3.T, pattern string) (*openapi3.PathItem, *openapi3.Operation, string, string)
  func checkContract(t *testing.T, pattern string, req *http.Request, status int, header http.Header, body []byte)
  func (f *fakeIngest) setOnline(id int64, on bool)
  type env struct {
  	srv *Server
  	h   http.Handler
  	st  *store.Store
  	clk *clock.Fake
  	bus *stream.Bus
  	ing *fakeIngest
  	cfg *config.Config
  	dir string
  	seq int
  }
  type actor struct {
  	id     int64
  	name   string
  	cookie string
  	token  string
  }
  func newBareEnv(t *testing.T, tweak ...func(*config.Config)) *env
  func newEnv(t *testing.T, tweak ...func(*config.Config)) *env
  func (e *env) actor(t *testing.T, role auth.Role) *actor
  func (e *env) tokenActor(t *testing.T, role auth.Role, scope string) *actor
  func (e *env) newReq(t *testing.T, a *actor, method, path string, body any) *http.Request
  func (e *env) send(t *testing.T, req *http.Request) *httptest.ResponseRecorder
  func (e *env) isAPIRoute(pattern string) bool
  func (e *env) do(t *testing.T, a *actor, method, path string, body any) *httptest.ResponseRecorder
  func wantStatus(t *testing.T, rec *httptest.ResponseRecorder, status int)
  func wantError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string)
  func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T
  func (e *env) lastAudit(t *testing.T) store.AuditEntry
  func (e *env) wantAudit(t *testing.T, action, target, username string)
  func (e *env) auditCount(t *testing.T) int
  func sessionCookie(rec *httptest.ResponseRecorder) *http.Cookie
  ```

**请求经过的检查，按顺序（任何一步失败都以统一错误格式返回）**

1. 路径在 `/api/v1/` 下且不是 `/api/v1/setup`，而库里还没有用户 → `409 setup_required`。一旦发现有用户就记住，不再查库。
2. 公开路由到此为止，直接进处理器。
3. `auth.Service.Authenticate`：失败 → `401 unauthorized`。会话被续期时重新下发 Cookie。
4. 角色低于路由的最低角色 → `403 forbidden`。
5. `read` 范围的 API 令牌发起非 GET/HEAD/OPTIONS 请求 → `403 read_only_token`。
6. Cookie 会话发起状态变更请求，但 `Content-Type` 不是 `application/json`，或 `Origin`（没有时看 `Referer`）的主机既不等于请求的 `Host` 也不等于 `public_url` 的主机 → `403 csrf_failed`。API 令牌不做这项检查。
7. 用户带着 `must_change_password`，而请求不是 `GET /api/v1/me`、`POST /api/v1/me/password`、`POST /api/v1/auth/logout` 之一 → `403 password_change_required`。
8. 处理器。返回的错误由 `writeError` 输出：`Error(...)` 造的错误按原样；`store.ErrNotFound` → `404 not_found`；`store.ErrConflict` → `409 conflict`；其余记日志并输出 `500 internal`，不泄露细节。
9. 状态变更请求成功而处理器没有调用 `Audit` → 自动写一条 `http.<method>`，目标是请求路径。

**其他要点**

- `Handler()` 给每个响应加规格第 10 节的四个安全响应头，再交给内部的 `ServeMux`：已注册的路由；其余 `/api/` 路径一律 JSON 404；再其余交给 `SetFallback` 设置的处理器（Task 19 设为网页面板），没设置时 404。`serve` 把它整体挂在根路由的 `/` 上。
- 会话 Cookie：`ovp_session`、`Path=/`、`HttpOnly`、`SameSite=Lax`、`Max-Age` 7 天；`IsHTTPS(r)` 为真时加 `Secure`。
- **`StartSession(w, r, userID)`**（规格 19.3）是建立浏览器会话的唯一入口：按 `userID` 读用户（不存在 → `store.ErrNotFound`），清理已过期的会话，用 `auth.Service.CreateSession` 建会话（地址取 `clientIP(r)`，即 `r.RemoteAddr` 的主机部分；`User-Agent` 取请求头），用 `setSessionCookie` 下发 Cookie（`Secure` 跟随 `IsHTTPS(r)`），再以该用户的名义写审计 `login.success`、目标 `user:<id>`。`users` 表没有「最后登录时间」列（规格第 5 节的表结构），所以「更新最后登录时间」落实为新会话行的 `created_at` 加这条审计记录，不另写库（见规格澄清 23）。调用方负责先确认这个用户可以登录（密码、TOTP、OIDC 身份等）；被禁用的用户即使拿到 Cookie 也无法通过认证。Task 11 的初始化向导和登录路由都调用它，其他包（如第 2 期计划 5 的 OIDC 回调）也调用它。它不依赖请求是否经过 `wrap`，所以 `HandlePublic` 注册的处理器里可以直接用。
- 客户端地址直接取 `r.RemoteAddr` 的主机部分：计划 3 的根处理器已经按 `trusted_proxies` 把它改写成真实客户端地址（规格 19.2），本包不再解析 `X-Forwarded-For`。
- **是否 HTTPS 按请求判断**（规格 19.3）：`IsHTTPS(r)` 在 `r.TLS != nil` 时为真，或者请求上下文里带有「受信代理转发了 https」的标记时为真。这个标记由 `NoteForwardedProto(r, trusted)` 写入：它必须在 `RemoteAddr` 被改写**之前**调用，只有当这次请求的直连对端落在 `trusted_proxies` 内且带 `X-Forwarded-Proto: https` 时才打标记。调用它的是计划 3 的根中间件 `realIP`（Task 19 改那一行）。`IsHTTPS` 自己从不读请求头，所以「配置了受信代理，但这次请求是不受信的对端直连并伪造了头」的结果是 `false`。`IsHTTPS` 导出给其他包使用；本包用它决定 Cookie 的 `Secure` 和安装命令的协议。
- `HandlePublic(pattern, h http.HandlerFunc)` 给后续计划注册不需要登录的路由（心跳推送、状态页、OIDC 回调、移动端配对等）：没有认证、没有 CSRF 检查、没有自动审计；`/api/v1/` 下的路径在初始化完成前仍然返回 `409 setup_required`。对应的 OpenAPI 操作写 `security: []` 且不带 `x-min-role`。本包自己的公开路由用未导出的 `handlePublic`（处理器可以返回错误）。`Handle` 传入非法角色会 panic。
- `ingestAPI` 是 `*ingest.Hub` 中处理器用到的那部分方法的接口，测试用 `fakeIngest` 替换它来记录调用；生产路径上它就是 `Deps.Ingest`。
- `OnSecurity(fn func(title, body string))` 是给计划 5 的钩子：登录被锁定、管理员密码被重置时调用（Task 11、15）。`*notify.Dispatcher` 的 `Security(title, body string)` 方法可以直接传进来。本计划不导入 `hub/notify`。
- `Routes()` 返回已注册路由及其最低角色，Task 17 的整体测试靠它遍历每一条路由。
- `registrars` 是包级切片：每个 `handlers_*.go` 在 `init()` 里追加自己的注册函数，`New` 逐个调用。计划 5、7 不用这个机制，它们在 `serve` 里对 `*Server` 调用 `Handle`。
- `cfg.go` 是本包读取 `config.Config` 字段的唯一位置。

**测试环境（`testenv_test.go`）怎么用**

- `newEnv(t)` 建一个临时库、假时钟、`fakeIngest`、真正的 `Server`，并已创建管理员 `root`；`newBareEnv(t)` 相同但不建用户（测初始化向导）。两者都接受 `func(*config.Config)` 用来改配置。`Service.HashCost` 被设为 1000。
- `e.actor(t, role)` 建一个该角色的用户并登录，返回带会话 Cookie 的调用者；`e.tokenActor(t, role, scope)` 返回用 API 令牌的调用者。
- `e.do(t, actor, method, path, body)` 发请求并返回 `*httptest.ResponseRecorder`；`actor` 为 `nil` 表示匿名。Cookie 调用者的状态变更请求会自动带上 `Content-Type: application/json` 和同源的 `Origin`。需要自己改请求头时用 `e.newReq` 加 `e.send`。
- `e.send` 是唯一的发送出口：它用 `mux.Handler(req)` 找到命中的路由模式，然后调用 `checkContract` 用 kin-openapi 对照 `proto/openapi.yaml` 校验这次响应（状态码必须在文档里出现，响应体必须符合 schema）。`/api/v1/test/` 前缀的路由和没有命中任何已注册 API 路由的请求不校验。每校验过一个 2xx 响应就在 `covered` 里记下该路由，Task 17 用它确认没有漏测的路由。
- 断言辅助：`wantStatus`、`wantError(t, rec, status, code)`、`decode[T](t, rec)`、`e.lastAudit`、`e.wantAudit(t, action, target, username)`、`e.auditCount`。

- [ ] **Step 1: 写失败的测试**

创建 `hub/api/testenv_test.go`：

```go
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/hub/stream"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

const (
	testOrigin   = "http://hub.test"
	testPassword = "correct-horse-battery"
	// testRoutePrefix marks routes that tests register themselves; they are not in openapi.yaml.
	testRoutePrefix = "/api/v1/test/"
)

// ---------- OpenAPI contract checking ----------

var (
	specOnce sync.Once
	specDoc  *openapi3.T
	specErr  error

	coveredMu   sync.Mutex
	covered     = map[string]bool{} // route pattern -> a 2xx response was validated
	knownRoutes = map[string]bool{} // every API route any test server registered
)

func loadSpec(t *testing.T) *openapi3.T {
	t.Helper()
	specOnce.Do(func() {
		specDoc, specErr = openapi3.NewLoader().LoadFromFile(filepath.Join("..", "..", "proto", "openapi.yaml"))
		if specErr == nil {
			specErr = specDoc.Validate(context.Background())
		}
	})
	if specErr != nil {
		t.Fatalf("proto/openapi.yaml: %v", specErr)
	}
	return specDoc
}

// operationFor finds the OpenAPI operation of a mux pattern such as "GET /api/v1/devices/{id}".
func operationFor(doc *openapi3.T, pattern string) (*openapi3.PathItem, *openapi3.Operation, string, string) {
	method, path, _ := strings.Cut(pattern, " ")
	item := doc.Paths.Value(path)
	if item == nil {
		return nil, nil, method, path
	}
	return item, item.GetOperation(method), method, path
}

// checkContract validates a recorded response against openapi.yaml. Every
// request sent through env.send passes through here, so each handler test is
// also a contract test.
func checkContract(t *testing.T, pattern string, req *http.Request, status int, header http.Header, body []byte) {
	t.Helper()
	doc := loadSpec(t)
	item, op, method, path := operationFor(doc, pattern)
	if op == nil {
		t.Errorf("contract: %s is not described in proto/openapi.yaml", pattern)
		return
	}
	in := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{
			Request: req,
			Route:   &routers.Route{Spec: doc, Path: path, PathItem: item, Method: method, Operation: op},
		},
		Status:  status,
		Header:  header,
		Options: &openapi3filter.Options{IncludeResponseStatus: true},
	}
	in.SetBodyBytes(body)
	if err := openapi3filter.ValidateResponse(context.Background(), in); err != nil {
		t.Errorf("contract: %s answered %d with a body that violates openapi.yaml: %v\nbody: %s", pattern, status, err, body)
		return
	}
	if status >= 200 && status < 300 {
		coveredMu.Lock()
		covered[pattern] = true
		coveredMu.Unlock()
	}
}

// ---------- fakes ----------

// fakeIngest stands in for *ingest.Hub and records what the handlers ask of it.
type fakeIngest struct {
	mu           sync.Mutex
	online       map[int64]bool
	pushed       []int64
	refreshed    []int64
	disconnected []string // "<device>:<code>"
}

func (f *fakeIngest) Online(id int64) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.online[id]
}

func (f *fakeIngest) PushConfig(id int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pushed = append(f.pushed, id)
}

func (f *fakeIngest) RefreshHardware(id int64) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refreshed = append(f.refreshed, id)
	return f.online[id]
}

func (f *fakeIngest) Disconnect(id int64, code int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.disconnected = append(f.disconnected, fmt.Sprintf("%d:%d", id, code))
}

func (f *fakeIngest) setOnline(id int64, on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.online[id] = on
}

// ---------- environment ----------

type env struct {
	srv *Server
	h   http.Handler
	st  *store.Store
	clk *clock.Fake
	bus *stream.Bus
	ing *fakeIngest
	cfg *config.Config
	dir string
	seq int
}

// actor is a user the tests send requests as: a cookie session or an API token.
type actor struct {
	id     int64
	name   string
	cookie string
	token  string
}

// newBareEnv builds a server on an empty database (no users: setup is still required).
func newBareEnv(t *testing.T, tweak ...func(*config.Config)) *env {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))
	st, err := store.Open(ctx, filepath.Join(dir, "ovp.db"), clk)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	box, err := secret.Open(dir, "")
	if err != nil {
		t.Fatalf("open secret box: %v", err)
	}
	// The only config fields hub/api reads; see cfg.go.
	cfg := &config.Config{}
	cfg.DataDir = dir
	cfg.Backup.Keep = 7
	cfg.Update.Check = true
	for _, f := range tweak {
		f(cfg)
	}
	bus := stream.NewBus()
	hub := ingest.New(ingest.Options{Store: st, Clock: clk, ReportInterval: 30 * time.Second, HubVersion: "test"})
	srv := New(Deps{Store: st, Ingest: hub, Bus: bus, Secret: box, Clock: clk, Config: cfg})
	srv.auth.HashCost = 1000 // keep PBKDF2 cheap in tests
	fake := &fakeIngest{online: map[int64]bool{}}
	srv.ing = fake
	coveredMu.Lock()
	for _, rt := range srv.Routes() {
		knownRoutes[rt.Pattern] = true
	}
	coveredMu.Unlock()
	return &env{srv: srv, h: srv.Handler(), st: st, clk: clk, bus: bus, ing: fake, cfg: cfg, dir: dir}
}

// newEnv is newBareEnv plus one administrator, so the setup gate is open.
func newEnv(t *testing.T, tweak ...func(*config.Config)) *env {
	t.Helper()
	e := newBareEnv(t, tweak...)
	e.addUser(t, "root", auth.RoleAdmin)
	return e
}

// addUser inserts a user with testPassword and returns the id.
func (e *env) addUser(t *testing.T, name string, role auth.Role) int64 {
	t.Helper()
	hash, err := e.srv.auth.Hash(testPassword)
	if err != nil {
		t.Fatal(err)
	}
	id, err := e.st.CreateUser(context.Background(), name, hash, string(role), false, e.clk.Now().UnixMilli())
	if err != nil {
		t.Fatalf("create user %s: %v", name, err)
	}
	return id
}

// actor creates a fresh user with the role and a cookie session for it.
func (e *env) actor(t *testing.T, role auth.Role) *actor {
	t.Helper()
	e.seq++
	name := fmt.Sprintf("%s%d", role, e.seq)
	id := e.addUser(t, name, role)
	sid, _, err := e.srv.auth.CreateSession(context.Background(), id, "192.0.2.1", "test")
	if err != nil {
		t.Fatal(err)
	}
	return &actor{id: id, name: name, cookie: sid}
}

// tokenActor creates a fresh user with the role and an API token of the scope.
func (e *env) tokenActor(t *testing.T, role auth.Role, scope string) *actor {
	t.Helper()
	a := e.actor(t, role)
	plain, _, err := e.srv.auth.CreateAPIToken(context.Background(), a.id, "test", scope, nil)
	if err != nil {
		t.Fatal(err)
	}
	return &actor{id: a.id, name: a.name, token: plain}
}

// newReq builds a request the way the web panel would send it: JSON body,
// and for state-changing methods the Content-Type and Origin headers the
// CSRF rule asks for. a may be nil for an anonymous request.
func (e *env) newReq(t *testing.T, a *actor, method, path string, body any) *http.Request {
	t.Helper()
	var rd *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rd = bytes.NewReader(raw)
	} else {
		rd = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, testOrigin+path, rd)
	req.RemoteAddr = "192.0.2.1:40000"
	if isMutating(method) {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", testOrigin)
	}
	if a != nil && a.cookie != "" {
		req.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: a.cookie})
	}
	if a != nil && a.token != "" {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
	return req
}

// send runs the request through the full handler chain and checks the
// response against openapi.yaml.
func (e *env) send(t *testing.T, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	_, pattern := e.srv.mux.Handler(req)
	if e.isAPIRoute(pattern) {
		checkContract(t, pattern, req, rec.Code, rec.Header(), rec.Body.Bytes())
	}
	return rec
}

// isAPIRoute reports whether pattern was registered through Handle or
// handlePublic and is not one of the tests' own routes.
func (e *env) isAPIRoute(pattern string) bool {
	_, path, _ := strings.Cut(pattern, " ")
	if strings.HasPrefix(path, testRoutePrefix) {
		return false
	}
	for _, rt := range e.srv.Routes() {
		if rt.Pattern == pattern {
			return true
		}
	}
	return false
}

// do is newReq followed by send.
func (e *env) do(t *testing.T, a *actor, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	return e.send(t, e.newReq(t, a, method, path, body))
}

// ---------- assertions ----------

func wantStatus(t *testing.T, rec *httptest.ResponseRecorder, status int) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d; want %d\nbody: %s", rec.Code, status, rec.Body.String())
	}
}

func wantError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	var body errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("status %d with a non-JSON error body: %s", rec.Code, rec.Body.String())
	}
	if rec.Code != status || body.Error.Code != code {
		t.Fatalf("got %d %q; want %d %q\nbody: %s", rec.Code, body.Error.Code, status, code, rec.Body.String())
	}
	if body.Error.Message == "" {
		t.Fatalf("error %q has an empty message", code)
	}
}

// decode unmarshals a response body into T, failing on unknown fields so
// that a test notices fields it does not know about.
func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	dec := json.NewDecoder(bytes.NewReader(rec.Body.Bytes()))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decode %T: %v\nbody: %s", v, err, rec.Body.String())
	}
	return v
}

// lastAudit returns the newest audit entry.
func (e *env) lastAudit(t *testing.T) store.AuditEntry {
	t.Helper()
	entries, err := e.st.ListAudit(context.Background(), 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("the audit log is empty")
	}
	return entries[0]
}

// wantAudit checks the newest audit entry.
func (e *env) wantAudit(t *testing.T, action, target, username string) {
	t.Helper()
	got := e.lastAudit(t)
	if got.Action != action || got.Target != target || got.Username != username {
		t.Fatalf("last audit entry = %s %s by %q; want %s %s by %q (detail %s)",
			got.Action, got.Target, got.Username, action, target, username, got.Detail)
	}
}

func (e *env) auditCount(t *testing.T) int {
	t.Helper()
	var n int
	if err := e.st.Reader().QueryRow(`SELECT COUNT(*) FROM audit_log`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// sessionCookie returns the ovp_session cookie set by a response, or nil.
func sessionCookie(rec *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.SessionCookie {
			return c
		}
	}
	return nil
}
```

创建 `hub/api/server_test.go`：

```go
package api

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// registerTestRoutes adds routes that exercise the middleware. They live
// under testRoutePrefix, so the contract check skips them.
func registerTestRoutes(e *env) {
	e.srv.Handle("GET /api/v1/test/whoami", auth.RoleViewer, func(w http.ResponseWriter, r *http.Request) error {
		p := principal(r)
		WriteJSON(w, 200, map[string]any{"user": p.Username, "role": p.Role, "ip": clientIP(r)})
		return nil
	})
	e.srv.Handle("POST /api/v1/test/op", auth.RoleOperator, func(w http.ResponseWriter, r *http.Request) error {
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
	e.srv.Handle("POST /api/v1/test/audited", auth.RoleOperator, func(w http.ResponseWriter, r *http.Request) error {
		e.srv.Audit(r, "thing.create", "thing:9", map[string]any{"name": "x"})
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
	e.srv.Handle("POST /api/v1/test/fail", auth.RoleViewer, func(w http.ResponseWriter, r *http.Request) error {
		switch r.URL.Query().Get("kind") {
		case "notfound":
			return fmt.Errorf("load thing: %w", store.ErrNotFound)
		case "conflict":
			return store.ErrConflict
		case "api":
			return Error(http.StatusTeapot, "teapot", "short and stout")
		}
		return errors.New("database exploded: secret detail")
	})
	e.srv.handlePublic("POST /api/v1/test/decode", func(w http.ResponseWriter, r *http.Request) error {
		var body struct {
			Name string `json:"name"`
		}
		if err := DecodeJSON(r, &body); err != nil {
			return err
		}
		WriteJSON(w, 200, body)
		return nil
	})
}

func TestSecurityHeaders(t *testing.T) {
	e := newEnv(t)
	rec := e.do(t, nil, "GET", "/api/v1/nope", nil) // every response carries them, errors included
	wantError(t, rec, 404, "not_found")
	want := map[string]string{
		"Content-Security-Policy": "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; connect-src 'self'",
		"X-Frame-Options":         "DENY",
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "no-referrer",
		"Content-Type":            "application/json",
	}
	for k, v := range want {
		if got := rec.Header().Get(k); got != v {
			t.Errorf("%s = %q; want %q", k, got, v)
		}
	}
}

func TestUnknownAPIPathIsJSON404(t *testing.T) {
	e := newEnv(t)
	wantError(t, e.do(t, nil, "GET", "/api/v1/nope", nil), 404, "not_found")
	wantError(t, e.do(t, nil, "POST", "/api/v1/healthz", nil), 404, "not_found")
	// /healthz itself is served by ovp-hub's root mux, not by this package.
	if rec := e.do(t, nil, "GET", "/healthz", nil); rec.Code != 404 {
		t.Fatalf("/healthz = %d; want 404 (no fallback set)", rec.Code)
	}
}

func TestFallbackServesNonAPIPaths(t *testing.T) {
	e := newEnv(t)
	if rec := e.do(t, nil, "GET", "/devices/3", nil); rec.Code != 404 {
		t.Fatalf("without a fallback: status = %d; want 404", rec.Code)
	}
	e.srv.SetFallback(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "panel:"+r.URL.Path)
	}))
	rec := e.do(t, nil, "GET", "/devices/3", nil)
	if rec.Code != 200 || rec.Body.String() != "panel:/devices/3" {
		t.Fatalf("fallback: %d %q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatal("security headers missing on the fallback")
	}
	// API paths never reach the fallback.
	wantError(t, e.do(t, nil, "GET", "/api/v1/nope", nil), 404, "not_found")
}

func TestSetupGate(t *testing.T) {
	e := newBareEnv(t)
	registerTestRoutes(e)
	wantError(t, e.do(t, nil, "GET", "/api/v1/test/whoami", nil), 409, "setup_required")
	wantError(t, e.do(t, nil, "POST", "/api/v1/test/decode", map[string]string{"name": "x"}), 409, "setup_required")
	wantError(t, e.do(t, nil, "GET", "/api/v1/nope", nil), 404, "not_found")

	e.addUser(t, "root", auth.RoleAdmin)
	wantError(t, e.do(t, nil, "GET", "/api/v1/test/whoami", nil), 401, "unauthorized")
	wantStatus(t, e.do(t, nil, "POST", "/api/v1/test/decode", map[string]string{"name": "x"}), 200)
}

func TestAuthenticationAndRoles(t *testing.T) {
	e := newEnv(t)
	registerTestRoutes(e)
	viewer, operator := e.actor(t, auth.RoleViewer), e.actor(t, auth.RoleOperator)

	wantError(t, e.do(t, nil, "GET", "/api/v1/test/whoami", nil), 401, "unauthorized")
	wantError(t, e.do(t, &actor{cookie: "forged"}, "GET", "/api/v1/test/whoami", nil), 401, "unauthorized")
	wantError(t, e.do(t, &actor{token: "ovp_pat_forged"}, "GET", "/api/v1/test/whoami", nil), 401, "unauthorized")

	rec := e.do(t, viewer, "GET", "/api/v1/test/whoami", nil)
	wantStatus(t, rec, 200)
	got := decode[map[string]string](t, rec)
	if got["user"] != viewer.name || got["role"] != "viewer" {
		t.Fatalf("whoami = %v", got)
	}

	wantError(t, e.do(t, viewer, "POST", "/api/v1/test/op", nil), 403, "forbidden")
	wantStatus(t, e.do(t, operator, "POST", "/api/v1/test/op", nil), 204)
	wantStatus(t, e.do(t, e.actor(t, auth.RoleAdmin), "POST", "/api/v1/test/op", nil), 204)
}

func TestAPITokenScopes(t *testing.T) {
	e := newEnv(t)
	registerTestRoutes(e)
	read := e.tokenActor(t, auth.RoleOperator, "read")
	write := e.tokenActor(t, auth.RoleOperator, "write")

	wantStatus(t, e.do(t, read, "GET", "/api/v1/test/whoami", nil), 200)
	wantError(t, e.do(t, read, "POST", "/api/v1/test/op", nil), 403, "read_only_token")

	// A write token needs neither Origin nor a JSON content type.
	req := e.newReq(t, write, "POST", "/api/v1/test/op", nil)
	req.Header.Del("Origin")
	req.Header.Del("Content-Type")
	wantStatus(t, e.send(t, req), 204)

	// The token never exceeds its owner's role.
	viewerToken := e.tokenActor(t, auth.RoleViewer, "write")
	wantError(t, e.do(t, viewerToken, "POST", "/api/v1/test/op", nil), 403, "forbidden")
}

func TestCSRFRule(t *testing.T) {
	e := newEnv(t, func(c *config.Config) { c.PublicURL = "https://mon.example.com" })
	registerTestRoutes(e)
	op := e.actor(t, auth.RoleOperator)

	cases := []struct {
		name   string
		mutate func(r *http.Request)
		ok     bool
	}{
		{"origin matches host", func(r *http.Request) {}, true},
		{"no content type", func(r *http.Request) { r.Header.Del("Content-Type") }, false},
		{"form content type", func(r *http.Request) { r.Header.Set("Content-Type", "application/x-www-form-urlencoded") }, false},
		{"json with charset", func(r *http.Request) { r.Header.Set("Content-Type", "application/json; charset=utf-8") }, true},
		{"foreign origin", func(r *http.Request) { r.Header.Set("Origin", "http://evil.test") }, false},
		{"origin null", func(r *http.Request) { r.Header.Set("Origin", "null") }, false},
		{"no origin, no referer", func(r *http.Request) { r.Header.Del("Origin") }, false},
		{"referer matches host", func(r *http.Request) {
			r.Header.Del("Origin")
			r.Header.Set("Referer", "http://hub.test/settings/devices")
		}, true},
		{"foreign referer", func(r *http.Request) {
			r.Header.Del("Origin")
			r.Header.Set("Referer", "http://evil.test/hub.test")
		}, false},
		{"origin matches public_url", func(r *http.Request) { r.Header.Set("Origin", "https://mon.example.com") }, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := e.newReq(t, op, "POST", "/api/v1/test/op", nil)
			c.mutate(req)
			rec := e.send(t, req)
			if c.ok {
				wantStatus(t, rec, 204)
			} else {
				wantError(t, rec, 403, "csrf_failed")
			}
		})
	}

	// GET is never subject to the rule.
	req := e.newReq(t, op, "GET", "/api/v1/test/whoami", nil)
	req.Header.Set("Origin", "http://evil.test")
	wantStatus(t, e.send(t, req), 200)
}

func TestMustChangePasswordGate(t *testing.T) {
	e := newEnv(t)
	registerTestRoutes(e)
	a := e.actor(t, auth.RoleOperator)
	u, _ := e.st.UserByID(context.Background(), a.id)
	e.st.SetUserPassword(context.Background(), a.id, u.PasswordHash, true)

	wantError(t, e.do(t, a, "GET", "/api/v1/test/whoami", nil), 403, "password_change_required")
	wantError(t, e.do(t, a, "POST", "/api/v1/test/op", nil), 403, "password_change_required")
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/v1/me"}, {"POST", "/api/v1/me/password"}, {"POST", "/api/v1/auth/logout"},
	} {
		req := httptest.NewRequest(c.method, c.path, nil)
		if !allowedBeforePasswordChange(req) {
			t.Errorf("%s %s must stay reachable", c.method, c.path)
		}
	}
	if allowedBeforePasswordChange(httptest.NewRequest("PATCH", "/api/v1/me", nil)) {
		t.Error("PATCH /api/v1/me must be blocked")
	}
}

func TestSessionRenewalResendsCookie(t *testing.T) {
	e := newEnv(t)
	registerTestRoutes(e)
	a := e.actor(t, auth.RoleViewer)

	rec := e.do(t, a, "GET", "/api/v1/test/whoami", nil)
	if sessionCookie(rec) != nil {
		t.Fatal("cookie re-sent although the session is fresh")
	}
	e.clk.Advance(4 * 24 * time.Hour) // 3 days left: below half of 7 days
	rec = e.do(t, a, "GET", "/api/v1/test/whoami", nil)
	c := sessionCookie(rec)
	if c == nil {
		t.Fatal("cookie not re-sent on renewal")
	}
	if c.Value != a.cookie || c.MaxAge != 7*24*3600 || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Secure {
		t.Fatalf("cookie = %+v", c)
	}
	e.clk.Advance(6 * 24 * time.Hour) // would have expired without the renewal
	wantStatus(t, e.do(t, a, "GET", "/api/v1/test/whoami", nil), 200)
}

// The root handler of ovp-hub has already applied trusted_proxies to
// r.RemoteAddr; this package must use it as is and ignore X-Forwarded-For.
func TestClientIPIsRemoteAddr(t *testing.T) {
	e := newEnv(t)
	registerTestRoutes(e)
	a := e.actor(t, auth.RoleViewer)

	req := e.newReq(t, a, "GET", "/api/v1/test/whoami", nil)
	req.RemoteAddr = "198.51.100.7:5555"
	req.Header.Set("X-Forwarded-For", "1.1.1.1")
	rec := e.send(t, req)
	wantStatus(t, rec, 200)
	if got := decode[map[string]string](t, rec)["ip"]; got != "198.51.100.7" {
		t.Fatalf("ip = %s; want 198.51.100.7", got)
	}

	req = e.newReq(t, a, "GET", "/api/v1/test/whoami", nil)
	req.RemoteAddr = "[2001:db8::1]:5555"
	if got := decode[map[string]string](t, e.send(t, req))["ip"]; got != "2001:db8::1" {
		t.Fatalf("IPv6 ip = %s", got)
	}
}

// X-Forwarded-Proto counts only when the request's direct peer is a trusted
// proxy; the decision is made per request, before RemoteAddr is rewritten.
func TestIsHTTPS(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("fd00::/8")}
	cases := []struct {
		name    string
		target  string // an https:// target makes httptest set r.TLS
		peer    string
		proto   string
		trusted []netip.Prefix
		want    bool
	}{
		{"plain HTTP, no proxies configured", "http://hub.test/", "198.51.100.7:5555", "", nil, false},
		{"direct TLS", "https://hub.test/", "198.51.100.7:5555", "", nil, true},
		{"direct TLS wins over a forwarded http", "https://hub.test/", "10.0.0.2:5555", "http", trusted, true},
		{"header without any trusted proxy configured", "http://hub.test/", "10.0.0.2:5555", "https", nil, false},
		{"trusted proxy forwards https", "http://hub.test/", "10.0.0.2:5555", "https", trusted, true},
		{"trusted proxy, header in another case", "http://hub.test/", "10.0.0.2:5555", "HTTPS", trusted, true},
		{"trusted IPv6 proxy forwards https", "http://hub.test/", "[fd00::2]:5555", "https", trusted, true},
		{"trusted IPv4-mapped proxy forwards https", "http://hub.test/", "[::ffff:10.0.0.2]:5555", "https", trusted, true},
		{"trusted proxy forwards http", "http://hub.test/", "10.0.0.2:5555", "http", trusted, false},
		{"trusted proxy without the header", "http://hub.test/", "10.0.0.2:5555", "", trusted, false},
		{"proxies configured, but this request comes directly from an untrusted peer", "http://hub.test/", "198.51.100.7:5555", "https", trusted, false},
		{"unparsable peer address", "http://hub.test/", "garbage", "https", trusted, false},
	}
	for _, c := range cases {
		req := httptest.NewRequest("GET", c.target, nil)
		req.RemoteAddr = c.peer
		if c.proto != "" {
			req.Header.Set("X-Forwarded-Proto", c.proto)
		}
		if got := IsHTTPS(NoteForwardedProto(req, c.trusted)); got != c.want {
			t.Errorf("%s: IsHTTPS = %v; want %v", c.name, got, c.want)
		}
	}

	// Without the middleware's note the header alone never counts.
	req := httptest.NewRequest("GET", "http://hub.test/", nil)
	req.RemoteAddr = "10.0.0.2:5555"
	req.Header.Set("X-Forwarded-Proto", "https")
	if IsHTTPS(req) {
		t.Error("IsHTTPS read X-Forwarded-Proto itself")
	}
}

// The session cookie is Secure exactly when IsHTTPS says so.
func TestSessionCookieSecureFlag(t *testing.T) {
	e := newEnv(t)
	e.srv.handlePublic("POST /api/v1/test/cookie", func(w http.ResponseWriter, r *http.Request) error {
		e.srv.setSessionCookie(w, r, "sid")
		return nil
	})
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	for peer, want := range map[string]bool{"10.0.0.2:5555": true, "198.51.100.7:5555": false} {
		req := e.newReq(t, nil, "POST", "/api/v1/test/cookie", nil)
		req.RemoteAddr = peer
		req.Header.Set("X-Forwarded-Proto", "https")
		rec := e.send(t, NoteForwardedProto(req, trusted))
		c := sessionCookie(rec)
		if c == nil || c.Secure != want {
			t.Errorf("peer %s: cookie = %+v; want Secure=%v", peer, c, want)
		}
	}
}

// StartSession is the one way a browser session is handed out: session row
// with the client's address and User-Agent, cookie, audit entry "login.success".
func TestStartSession(t *testing.T) {
	e := newEnv(t)
	registerTestRoutes(e)
	a := e.actor(t, auth.RoleViewer)
	var target int64
	e.srv.handlePublic("POST /api/v1/test/start", func(w http.ResponseWriter, r *http.Request) error {
		return e.srv.StartSession(w, r, target)
	})

	for _, overTLS := range []bool{false, true} {
		target = a.id
		e.clk.Advance(time.Minute)
		req := e.newReq(t, nil, "POST", "/api/v1/test/start", nil)
		req.RemoteAddr = "198.51.100.23:6000"
		req.Header.Set("User-Agent", "start-session-test")
		if overTLS {
			req.TLS = &tls.ConnectionState{}
		}
		rec := e.send(t, req)
		wantStatus(t, rec, 200)
		c := sessionCookie(rec)
		if c == nil || len(c.Value) != 43 || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode ||
			c.MaxAge != int(auth.SessionTTL.Seconds()) || c.Secure != overTLS {
			t.Fatalf("TLS %v: cookie = %+v", overTLS, c)
		}
		se, err := e.st.SessionByHash(context.Background(), auth.HashSessionID(c.Value))
		if err != nil || se.UserID != a.id || se.IP != "198.51.100.23" || se.UserAgent != "start-session-test" ||
			se.CreatedAt != e.clk.Now().UnixMilli() {
			t.Fatalf("TLS %v: session row = %+v, %v", overTLS, se, err)
		}
		e.wantAudit(t, "login.success", fmt.Sprintf("user:%d", a.id), a.name)
		if got := e.lastAudit(t); got.UserID == nil || *got.UserID != a.id || got.IP != "198.51.100.23" {
			t.Fatalf("TLS %v: audit entry = %+v", overTLS, got)
		}
		// The cookie is a working session.
		me := decode[map[string]string](t, e.do(t, &actor{cookie: c.Value}, "GET", "/api/v1/test/whoami", nil))
		if me["user"] != a.name {
			t.Fatalf("TLS %v: whoami = %v", overTLS, me)
		}
	}

	// An unknown user gets no session, no cookie and no audit entry.
	target = 9999
	before := e.auditCount(t)
	rec := e.do(t, nil, "POST", "/api/v1/test/start", nil)
	wantError(t, rec, 404, "not_found")
	if sessionCookie(rec) != nil || e.auditCount(t) != before {
		t.Fatalf("unknown user: cookie %+v, audit entries %d -> %d", sessionCookie(rec), before, e.auditCount(t))
	}
}

func TestHandlePublic(t *testing.T) {
	bare := newBareEnv(t)
	register := func(e *env) {
		e.srv.HandlePublic("POST /api/v1/test/public", func(w http.ResponseWriter, r *http.Request) {
			if _, ok := auth.FromContext(r.Context()); ok {
				t.Error("a public route received a principal")
			}
			WriteJSON(w, http.StatusOK, map[string]bool{"public": true})
		})
	}
	register(bare)
	// Before the first user exists the setup gate still applies under /api/v1/.
	wantError(t, bare.do(t, nil, "POST", "/api/v1/test/public", nil), 409, "setup_required")

	e := newEnv(t)
	register(e)
	req := e.newReq(t, nil, "POST", "/api/v1/test/public", nil)
	req.Header.Del("Origin") // no CSRF rule on public routes
	req.Header.Del("Content-Type")
	before := e.auditCount(t)
	rec := e.send(t, req)
	wantStatus(t, rec, 200)
	if !decode[map[string]bool](t, rec)["public"] {
		t.Fatalf("body = %s", rec.Body.String())
	}
	if e.auditCount(t) != before {
		t.Error("a public route was audited automatically")
	}
	found := false
	for _, rt := range e.srv.Routes() {
		if rt.Pattern == "POST /api/v1/test/public" {
			found = rt.Public && rt.Min == ""
		}
	}
	if !found {
		t.Errorf("Routes() does not list the route as public: %+v", e.srv.Routes())
	}
}

func TestErrorRendering(t *testing.T) {
	e := newEnv(t)
	registerTestRoutes(e)
	a := e.actor(t, auth.RoleViewer)
	wantError(t, e.do(t, a, "POST", "/api/v1/test/fail?kind=notfound", nil), 404, "not_found")
	wantError(t, e.do(t, a, "POST", "/api/v1/test/fail?kind=conflict", nil), 409, "conflict")
	wantError(t, e.do(t, a, "POST", "/api/v1/test/fail?kind=api", nil), 418, "teapot")
	rec := e.do(t, a, "POST", "/api/v1/test/fail", nil)
	wantError(t, rec, 500, "internal")
	if strings.Contains(rec.Body.String(), "secret detail") {
		t.Fatal("internal error details leaked to the client")
	}
}

func TestDecodeJSON(t *testing.T) {
	e := newEnv(t)
	registerTestRoutes(e)
	post := func(contentType, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", testOrigin+"/api/v1/test/decode", strings.NewReader(body))
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		return e.send(t, req)
	}
	wantStatus(t, post("application/json", `{"name":"a"}`), 200)
	wantStatus(t, post("application/json; charset=utf-8", `{"name":"a"}`), 200)
	wantError(t, post("", `{"name":"a"}`), 415, "unsupported_media_type")
	wantError(t, post("text/plain", `{"name":"a"}`), 415, "unsupported_media_type")
	wantError(t, post("application/json", `{"name":"a","extra":1}`), 400, "bad_request")
	wantError(t, post("application/json", `{"name":`), 400, "bad_request")
	wantError(t, post("application/json", ``), 400, "bad_request")
	wantError(t, post("application/json", `{"name":"a"} {"name":"b"}`), 400, "bad_request")
	wantError(t, post("application/json", `{"name":"`+strings.Repeat("x", 1<<20)+`"}`), 413, "too_large")
}

func TestAuditExplicitAndAutomatic(t *testing.T) {
	e := newEnv(t)
	registerTestRoutes(e)
	op := e.actor(t, auth.RoleOperator)

	req := e.newReq(t, op, "POST", "/api/v1/test/audited", nil)
	req.RemoteAddr = "198.51.100.7:1234"
	wantStatus(t, e.send(t, req), 204)
	got := e.lastAudit(t)
	if got.Action != "thing.create" || got.Target != "thing:9" || got.Username != op.name ||
		got.UserID == nil || *got.UserID != op.id || got.IP != "198.51.100.7" ||
		got.Detail != `{"name":"x"}` || got.At != e.clk.Now().UnixMilli() {
		t.Fatalf("audit entry = %+v", got)
	}
	if n := e.auditCount(t); n != 1 {
		t.Fatalf("%d audit entries after an explicitly audited request; want 1", n)
	}

	// A handler that forgets to audit a change is covered by Handle.
	wantStatus(t, e.do(t, op, "POST", "/api/v1/test/op", nil), 204)
	e.wantAudit(t, "http.post", "/api/v1/test/op", op.name)

	// Reads, failures and rejected requests leave no trace.
	before := e.auditCount(t)
	e.do(t, op, "GET", "/api/v1/test/whoami", nil)
	e.do(t, op, "POST", "/api/v1/test/fail", nil)
	e.do(t, e.actor(t, auth.RoleViewer), "POST", "/api/v1/test/op", nil)
	if n := e.auditCount(t); n != before {
		t.Fatalf("audit log grew by %d for requests that changed nothing", n-before)
	}
}

func TestRoutesAndHandleValidation(t *testing.T) {
	e := newEnv(t)
	e.srv.Handle("GET /api/v1/test/x", auth.RoleAdmin, func(w http.ResponseWriter, r *http.Request) error { return nil })
	var found bool
	for _, rt := range e.srv.Routes() {
		if rt.Pattern == "GET /api/v1/test/x" {
			found = rt.Min == auth.RoleAdmin && !rt.Public
		}
	}
	if !found {
		t.Fatal("Routes() does not list the route registered through Handle")
	}
	defer func() {
		if recover() == nil {
			t.Fatal("Handle accepted an invalid role")
		}
	}()
	e.srv.Handle("GET /api/v1/test/y", auth.Role("root"), func(w http.ResponseWriter, r *http.Request) error { return nil })
}

func TestParamHelpers(t *testing.T) {
	req := func(q string) *http.Request { return httptest.NewRequest("GET", "/x?"+q, nil) }

	if l, c, err := pageParams(req("")); err != nil || l != 50 || c != "" {
		t.Errorf("defaults = %d %q %v", l, c, err)
	}
	if l, c, err := pageParams(req("limit=200&cursor=abc")); err != nil || l != 200 || c != "abc" {
		t.Errorf("explicit = %d %q %v", l, c, err)
	}
	for _, bad := range []string{"limit=0", "limit=201", "limit=x"} {
		if _, _, err := pageParams(req(bad)); err == nil {
			t.Errorf("pageParams(%s) accepted", bad)
		}
	}

	const now = int64(1_790_000_000_000)
	if f, to, err := rangeParams(req(""), now); err != nil || to != now || f != now-3600_000 {
		t.Errorf("default range = %d..%d %v", f, to, err)
	}
	if f, to, err := rangeParams(req("from=1000&to=5000"), now); err != nil || f != 1000 || to != 5000 {
		t.Errorf("explicit range = %d..%d %v", f, to, err)
	}
	for _, bad := range []string{"from=5000&to=1000", "from=5&to=5", "from=x", "to=x", "from=-5&to=10"} {
		if _, _, err := rangeParams(req(bad), now); err == nil {
			t.Errorf("rangeParams(%s) accepted", bad)
		}
	}
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/api/`

Expected: 编译失败（被测代码还不存在），输出类似：

```
hub/api/testenv_test.go:149:7: undefined: Server
hub/api/server_test.go:24:8: undefined: principal
hub/api/server_test.go:25:3: undefined: WriteJSON
...
FAIL	github.com/tsix2019/omniviewplus/hub/api [build failed]
```

- [ ] **Step 3: 写实现**

创建 `hub/api/respond.go`：

```go
package api

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"

	"github.com/tsix2019/omniviewplus/hub/store"
)

const (
	maxBodyBytes = 1 << 20
	defaultLimit = 50
	maxLimit     = 200
)

// apiError is the error type produced by Error and rendered by Handle.
type apiError struct {
	Status  int
	Code    string
	Message string
}

func (e *apiError) Error() string { return e.Code + ": " + e.Message }

// Error builds an error that Handle renders as
// {"error": {"code": code, "message": message}} with the given status.
func Error(status int, code, message string) error {
	return &apiError{Status: status, Code: code, Message: message}
}

func badRequest(message string) error { return Error(http.StatusBadRequest, "bad_request", message) }
func notFound() error                 { return Error(http.StatusNotFound, "not_found", "not found") }

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// WriteJSON writes v as JSON with the given status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("api: encode response", "err", err)
	}
}

// writeError renders any error. store.ErrNotFound and store.ErrConflict map
// to 404 and 409; everything that is not an apiError becomes a 500 whose
// details go to the log only.
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var ae *apiError
	switch {
	case errors.As(err, &ae):
	case errors.Is(err, store.ErrNotFound):
		ae = &apiError{http.StatusNotFound, "not_found", "not found"}
	case errors.Is(err, store.ErrConflict):
		ae = &apiError{http.StatusConflict, "conflict", "already exists"}
	default:
		slog.Error("api: internal error", "method", r.Method, "path", r.URL.Path, "err", err)
		ae = &apiError{http.StatusInternalServerError, "internal", "internal error"}
	}
	WriteJSON(w, ae.Status, errorBody{errorDetail{ae.Code, ae.Message}})
}

func isJSONContent(r *http.Request) bool {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && mt == "application/json"
}

// DecodeJSON reads a JSON request body into v. It requires
// Content-Type: application/json, caps the body at 1 MiB, rejects unknown
// fields and trailing data, and returns errors built with Error.
func DecodeJSON(r *http.Request, v any) error {
	if !isJSONContent(r) {
		return Error(http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be application/json")
	}
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return Error(http.StatusRequestEntityTooLarge, "too_large", "request body exceeds 1 MiB")
		}
		return badRequest("invalid JSON body: " + err.Error())
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return badRequest("invalid JSON body: unexpected data after the first value")
	}
	return nil
}

// list is the envelope of every list response.
type list[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

// newList wraps items (never encoding null for an empty list) without a next page.
func newList[T any](items []T) list[T] {
	if items == nil {
		items = []T{}
	}
	return list[T]{Items: items}
}

// pathID parses a positive integer path wildcard; anything else is a 404.
func pathID(r *http.Request, name string) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		return 0, notFound()
	}
	return id, nil
}

// pageParams reads ?limit= (default 50, 1–200) and ?cursor=.
func pageParams(r *http.Request) (limit int, cursor string, err error) {
	q := r.URL.Query()
	limit = defaultLimit
	if raw := q.Get("limit"); raw != "" {
		limit, err = strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > maxLimit {
			return 0, "", badRequest("limit must be between 1 and 200")
		}
	}
	return limit, q.Get("cursor"), nil
}

// rangeParams reads ?from= and ?to= (Unix ms). Defaults: to = now, from = to − 1 h.
func rangeParams(r *http.Request, nowMS int64) (from, to int64, err error) {
	q := r.URL.Query()
	to = nowMS
	if raw := q.Get("to"); raw != "" {
		if to, err = strconv.ParseInt(raw, 10, 64); err != nil {
			return 0, 0, badRequest("to must be a Unix timestamp in milliseconds")
		}
	}
	from = to - 3600_000
	if raw := q.Get("from"); raw != "" {
		if from, err = strconv.ParseInt(raw, 10, 64); err != nil {
			return 0, 0, badRequest("from must be a Unix timestamp in milliseconds")
		}
	}
	if from < 0 || from >= to {
		return 0, 0, badRequest("from must be earlier than to")
	}
	return from, to, nil
}
```

创建 `hub/api/cfg.go`：

```go
package api

import "path/filepath"

// This file is the only place in hub/api that reads fields of config.Config.

func (s *Server) publicURL() string { return s.d.Config.PublicURL }

func (s *Server) backupDir() string {
	if dir := s.d.Config.Backup.Dir; dir != "" {
		return dir
	}
	return filepath.Join(s.d.Config.DataDir, "backups")
}

func (s *Server) backupKeep() int { return s.d.Config.Backup.Keep }

func (s *Server) updateCheckEnabled() bool { return s.d.Config.Update.Check }
```

创建 `hub/api/origin.go`：

```go
package api

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
)

// clientIP returns the client address. ovp-hub wraps its root handler in a
// middleware that rewrites r.RemoteAddr according to trusted_proxies, so the
// host part of RemoteAddr already is the real client.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

type forwardedHTTPSKey struct{}

// NoteForwardedProto is for the root middleware that applies
// trusted_proxies. Call it with the request as it arrived, before
// r.RemoteAddr is rewritten: when the direct peer is inside one of the
// trusted prefixes and sent "X-Forwarded-Proto: https", the returned request
// carries a mark that IsHTTPS reads. Otherwise r is returned unchanged.
func NoteForwardedProto(r *http.Request, trusted []netip.Prefix) *http.Request {
	if !strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https") {
		return r
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return r
	}
	peer = peer.Unmap()
	for _, p := range trusted {
		if p.Contains(peer) {
			return r.WithContext(context.WithValue(r.Context(), forwardedHTTPSKey{}, true))
		}
	}
	return r
}

// IsHTTPS reports whether the client reached the hub over TLS: directly, or
// through a trusted reverse proxy that said so (see NoteForwardedProto). The
// X-Forwarded-Proto header itself is never consulted here, so a client that
// is not a trusted proxy cannot influence the answer.
func IsHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	forwarded, _ := r.Context().Value(forwardedHTTPSKey{}).(bool)
	return forwarded
}

// sameOrigin implements the CSRF rule: Origin (or, without it, Referer) must
// name the host the request was sent to, or the host of public_url.
func (s *Server) sameOrigin(r *http.Request) bool {
	src := r.Header.Get("Origin")
	if src == "" {
		src = r.Header.Get("Referer")
	}
	u, err := url.Parse(src)
	if err != nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	if pub, err := url.Parse(s.publicURL()); err == nil && pub.Host != "" {
		return strings.EqualFold(u.Host, pub.Host)
	}
	return false
}
```

创建 `hub/api/server.go`：

```go
// Package api is the hub's REST API: routing, authentication, CSRF,
// auditing and the handlers of /api/v1.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/hub/stream"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// Deps is everything the API needs from the rest of the hub.
type Deps struct {
	Store  *store.Store
	Ingest *ingest.Hub
	Bus    *stream.Bus
	Secret *secret.Box
	Clock  clock.Clock
	Config *config.Config
}

// HandlerFunc is a route handler; a returned error is rendered by Handle.
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

// Route describes one registered API route.
type Route struct {
	Pattern string    // e.g. "GET /api/v1/devices/{id}"
	Min     auth.Role // lowest role allowed; empty for public routes
	Public  bool
}

// ingestAPI is the part of *ingest.Hub the handlers use; tests replace it.
type ingestAPI interface {
	Online(deviceID int64) bool
	PushConfig(deviceID int64)
	RefreshHardware(deviceID int64) bool
	Disconnect(deviceID int64, code int)
}

// Server is the hub's HTTP API.
type Server struct {
	d    Deps
	mux  *http.ServeMux
	auth *auth.Service
	sse  *stream.SSE
	ing  ingestAPI

	setupDone atomic.Bool

	mu         sync.Mutex
	routes     []Route
	fallback   http.Handler
	onSecurity func(title, body string)
}

// registrars lets each handlers_*.go file add its routes from init()
// without editing New.
var registrars []func(*Server)

// New builds the server and registers every route of this package.
func New(d Deps) *Server {
	s := &Server{
		d:    d,
		mux:  http.NewServeMux(),
		auth: auth.NewService(d.Store, d.Secret, d.Clock),
		sse:  stream.NewSSE(d.Bus, d.Clock),
		ing:  d.Ingest,
	}
	// Unknown API paths answer with a JSON 404 instead of the web panel.
	s.mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, r, notFound())
	})
	s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		fb := s.fallback
		s.mu.Unlock()
		if fb == nil {
			http.NotFound(w, r)
			return
		}
		fb.ServeHTTP(w, r)
	})
	for _, register := range registrars {
		register(s)
	}
	return s
}

// Handler returns the handler to mount on "/": security headers, then the
// API routes, a JSON 404 for other /api/ paths, and the fallback for the rest.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; connect-src 'self'")
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		s.mux.ServeHTTP(w, r)
	})
}

// Handle registers a route with role checking, auditing and uniform error
// handling; pattern looks like "GET /api/v1/rules". The caller must hold at
// least role min. State-changing requests that succeed without the handler
// calling Audit are audited automatically as "http.<method>".
func (s *Server) Handle(pattern string, min auth.Role, h HandlerFunc) {
	if !min.Valid() {
		panic("api: Handle " + pattern + ": invalid role " + string(min))
	}
	s.mux.Handle(pattern, s.wrap(min, false, h))
	s.record(Route{Pattern: pattern, Min: min})
}

// handlePublic registers an API route that needs no authentication. The
// setup gate and uniform error handling still apply.
func (s *Server) handlePublic(pattern string, h HandlerFunc) {
	s.mux.Handle(pattern, s.wrap("", true, h))
	s.record(Route{Pattern: pattern, Public: true})
}

// HandlePublic registers a route that needs no authentication: there is no
// principal, no CSRF check and no automatic audit entry. Paths under
// /api/v1/ still answer 409 setup_required until the first user exists.
// The OpenAPI operation of a public route carries "security: []" and no
// x-min-role.
func (s *Server) HandlePublic(pattern string, h http.HandlerFunc) {
	s.handlePublic(pattern, func(w http.ResponseWriter, r *http.Request) error {
		h(w, r)
		return nil
	})
}

// SetFallback sets the handler for every path no route matches (the web panel).
func (s *Server) SetFallback(h http.Handler) {
	s.mu.Lock()
	s.fallback = h
	s.mu.Unlock()
}

// OnSecurity registers the receiver of security events: a login lockout and
// an administrator's password being reset. serve wires it to the
// notification dispatcher, which sends a "security" message to every
// enabled channel. Without a receiver the events are only audited.
func (s *Server) OnSecurity(fn func(title, body string)) {
	s.mu.Lock()
	s.onSecurity = fn
	s.mu.Unlock()
}

func (s *Server) fireSecurity(title, body string) {
	s.mu.Lock()
	fn := s.onSecurity
	s.mu.Unlock()
	if fn != nil {
		fn(title, body)
	}
}

// Routes lists the API routes registered so far.
func (s *Server) Routes() []Route {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Route(nil), s.routes...)
}

func (s *Server) record(r Route) {
	s.mu.Lock()
	s.routes = append(s.routes, r)
	s.mu.Unlock()
}

// reqState travels in the request context between wrap, the handler and Audit.
type reqState struct {
	who     *auth.Authenticated // nil on public routes
	audited bool
}

type reqStateKey struct{}

func stateOf(r *http.Request) *reqState {
	st, _ := r.Context().Value(reqStateKey{}).(*reqState)
	return st
}

// principal returns the authenticated caller; it panics on public routes.
func principal(r *http.Request) *auth.Principal {
	p, ok := auth.FromContext(r.Context())
	if !ok {
		panic("api: principal() used on a public route")
	}
	return p
}

func isMutating(method string) bool {
	return method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions
}

// isSetUp reports whether at least one user exists. Once true it stays true.
func (s *Server) isSetUp(ctx context.Context) (bool, error) {
	if s.setupDone.Load() {
		return true, nil
	}
	n, err := s.d.Store.CountUsers(ctx)
	if err != nil {
		return false, err
	}
	if n > 0 {
		s.setupDone.Store(true)
	}
	return n > 0, nil
}

const setupPath = "/api/v1/setup"

// allowedBeforePasswordChange lists what a user with must_change_password may still call.
func allowedBeforePasswordChange(r *http.Request) bool {
	switch r.URL.Path {
	case "/api/v1/me":
		return r.Method == http.MethodGet
	case "/api/v1/me/password", "/api/v1/auth/logout":
		return true
	}
	return false
}

func (s *Server) wrap(min auth.Role, public bool, h HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		st := &reqState{}
		r = r.WithContext(context.WithValue(r.Context(), reqStateKey{}, st))
		if err := s.serve(w, r, min, public, h, st); err != nil {
			writeError(w, r, err)
		}
	})
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request, min auth.Role, public bool, h HandlerFunc, st *reqState) error {
	if strings.HasPrefix(r.URL.Path, "/api/v1/") && r.URL.Path != setupPath {
		ok, err := s.isSetUp(r.Context())
		if err != nil {
			return err
		}
		if !ok {
			return Error(http.StatusConflict, "setup_required", "create the first administrator at /setup")
		}
	}
	if public {
		return h(w, r)
	}

	who, err := s.auth.Authenticate(r)
	if errors.Is(err, auth.ErrUnauthenticated) {
		return Error(http.StatusUnauthorized, "unauthorized", "sign in or send a valid API token")
	}
	if err != nil {
		return err
	}
	if !who.RenewedUntil.IsZero() {
		s.setSessionCookie(w, r, who.SessionID)
	}
	p := &who.Principal
	mutating := isMutating(r.Method)
	switch {
	case !p.Role.AtLeast(min):
		return Error(http.StatusForbidden, "forbidden", "this action needs the "+string(min)+" role")
	case p.ReadOnly && mutating:
		return Error(http.StatusForbidden, "read_only_token", "this API token has the read scope")
	case !p.ViaToken && mutating && !(isJSONContent(r) && s.sameOrigin(r)):
		return Error(http.StatusForbidden, "csrf_failed", "state-changing requests need Content-Type: application/json and a same-origin Origin or Referer header")
	case who.User.MustChangePassword && !allowedBeforePasswordChange(r):
		return Error(http.StatusForbidden, "password_change_required", "change your password first")
	}
	st.who = who
	r = r.WithContext(auth.WithPrincipal(r.Context(), p))

	if err := h(w, r); err != nil {
		return err
	}
	if mutating && !st.audited {
		s.Audit(r, "http."+strings.ToLower(r.Method), r.URL.Path, nil)
	}
	return nil
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, id string) {
	http.SetCookie(w, &http.Cookie{
		Name:     auth.SessionCookie,
		Value:    id,
		Path:     "/",
		MaxAge:   int(auth.SessionTTL.Seconds()),
		HttpOnly: true,
		Secure:   IsHTTPS(r),
		SameSite: http.SameSiteLaxMode,
	})
}

// StartSession signs userID in on this response. It creates a session
// (client address from r.RemoteAddr, User-Agent from the request header),
// sets the ovp_session cookie (Secure when IsHTTPS(r)) and writes the audit
// entry "login.success". The users table has no last-login column; the new
// session row's created_at and the audit entry record the sign-in. The
// caller must already have established that the user may sign in (password,
// second factor, OIDC identity); a disabled user's session would not
// authenticate anyway. An unknown userID returns store.ErrNotFound and sets
// nothing. The setup wizard, the login route and other packages (OIDC
// callback) all start sessions through here.
func (s *Server) StartSession(w http.ResponseWriter, r *http.Request, userID int64) error {
	ctx := r.Context()
	u, err := s.d.Store.UserByID(ctx, userID)
	if err != nil {
		return err
	}
	_ = s.d.Store.DeleteExpiredSessions(ctx, s.d.Clock.Now().UnixMilli())
	sid, _, err := s.auth.CreateSession(ctx, u.ID, clientIP(r), r.UserAgent())
	if err != nil {
		return err
	}
	s.setSessionCookie(w, r, sid)
	s.auditAs(r, &u.ID, u.Username, "login.success", "user:"+strconv.FormatInt(u.ID, 10), nil)
	return nil
}

func (s *Server) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     auth.SessionCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   IsHTTPS(r),
		SameSite: http.SameSiteLaxMode,
	})
}

// Audit appends an audit log entry attributed to the caller of r. action
// looks like "device.create", target like "device:12"; detail is marshalled
// to JSON and must not contain secrets (nil becomes {}).
func (s *Server) Audit(r *http.Request, action, target string, detail any) {
	var userID *int64
	username := ""
	if p, ok := auth.FromContext(r.Context()); ok {
		userID, username = &p.UserID, p.Username
	}
	s.auditAs(r, userID, username, action, target, detail)
}

// auditAs is Audit for requests without a principal (login, setup).
func (s *Server) auditAs(r *http.Request, userID *int64, username, action, target string, detail any) {
	if st := stateOf(r); st != nil {
		st.audited = true
	}
	raw := []byte("{}")
	if detail != nil {
		if b, err := json.Marshal(detail); err == nil && len(b) > 0 && b[0] == '{' {
			raw = b
		}
	}
	err := s.d.Store.AppendAudit(r.Context(), store.AuditEntry{
		At:       s.d.Clock.Now().UnixMilli(),
		UserID:   userID,
		Username: username,
		IP:       clientIP(r),
		Action:   action,
		Target:   target,
		Detail:   string(raw),
	})
	if err != nil {
		slog.Error("api: write audit log", "action", action, "err", err)
	}
}
```

- [ ] **Step 4: 运行测试，确认通过**

Run: `go test ./hub/api/`

Expected: `ok  	github.com/tsix2019/omniviewplus/hub/api	<耗时>`，没有 `FAIL`。

Run: `go vet ./hub/api/`

Expected: 没有任何输出。

- [ ] **Step 5: 提交**

```bash
git add hub/api/testenv_test.go hub/api/server_test.go hub/api/respond.go hub/api/cfg.go hub/api/origin.go hub/api/server.go
git commit -m "feat(api): add server core with auth, CSRF, audit and error handling"
```

---

### Task 11: 接口：初始化、登录与个人账户

初始化向导、登录、登出，以及「我的账户」下的全部路由（规格第 11 节表格的前九行）。

**Files:**
- Create: `hub/api/handlers_auth.go`
- Create: `hub/api/handlers_me.go`
- Test: `hub/api/handlers_auth_test.go`
- Test: `hub/api/handlers_me_test.go`

**Interfaces:**
- Consumes（本任务用到的已有接口，签名与文档注释原样列出）:

  `proto/validate`（计划 1）

  ```go
  // CleanString removes control characters and truncates to max bytes.
  func CleanString(s string, max int) string
  ```

  `hub/store`（本计划 Task 1）

  ```go
  // ErrConflict is returned when a UNIQUE constraint rejects a write.
  var ErrConflict = errors.New("store: conflict")

  // User is one row of the users table.
  type User struct {
  	ID                 int64
  	Username           string
  	PasswordHash       string
  	Role               string // admin | operator | viewer
  	TOTPSecretEnc      []byte // nil when two-step verification is off
  	MustChangePassword bool
  	Disabled           bool
  	Locale             string
  	CreatedAt          int64 // Unix milliseconds
  }

  func (s *Store) CountUsers(ctx context.Context) (int, error)

  // CreateFirstAdmin inserts the initial administrator only while the users
  // table is empty; otherwise it returns ErrConflict. The check and the insert
  // share one write transaction, so two concurrent setup requests cannot both win.
  func (s *Store) CreateFirstAdmin(ctx context.Context, username, passwordHash, locale string, nowMS int64) (int64, error)

  func (s *Store) UserByID(ctx context.Context, id int64) (*User, error)

  func (s *Store) SetUserPassword(ctx context.Context, id int64, passwordHash string, mustChange bool) error

  func (s *Store) SetUserLocale(ctx context.Context, id int64, locale string) error

  // Session is one row of the sessions table. Only the SHA-256 of the cookie value is stored.
  type Session struct {
  	IDHash    string
  	UserID    int64
  	CreatedAt int64
  	ExpiresAt int64
  	IP        string
  	UserAgent string
  }

  func (s *Store) CreateSession(ctx context.Context, se Session) error

  // APIToken is one row of the api_tokens table (the hash is never read back).
  type APIToken struct {
  	ID         int64
  	UserID     int64
  	Name       string
  	Scope      string // read | write
  	ExpiresAt  *int64 // nil never expires
  	LastUsedAt *int64
  	CreatedAt  int64
  }

  func (s *Store) CreateAPIToken(ctx context.Context, userID int64, name, tokenHash, scope string, expiresAt *int64, nowMS int64) (int64, error)

  func (s *Store) ListAPITokens(ctx context.Context, userID int64) ([]APIToken, error)

  // DeleteAPIToken removes a token owned by userID; someone else's token yields ErrNotFound.
  func (s *Store) DeleteAPIToken(ctx context.Context, userID, id int64) error
  ```

  `hub/auth`（本计划 Task 3）

  ```go
  var (
  	ErrPasswordTooShort = errors.New("auth: password must be at least 10 characters")
  	ErrPasswordTooLong  = errors.New("auth: password must be at most 256 characters")
  )

  // TOTPCode returns the RFC 6238 code (SHA-1, 6 digits, 30 s) for time t.
  func TOTPCode(secret string, t time.Time) (string, error)
  ```

  `hub/auth`（本计划 Task 4）

  ```go
  // Role is a user role. Roles are ordered viewer < operator < admin.
  type Role string

  const (
  	RoleViewer   Role = "viewer"
  	RoleOperator Role = "operator"
  	RoleAdmin    Role = "admin"
  )

  const (
  	LoginMaxFailures = 5
  	LoginWindow      = 15 * time.Minute
  	LoginLockout     = 15 * time.Minute
  )
  ```

  `hub/auth`（本计划 Task 5）

  ```go
  var (
  	ErrUnauthenticated     = errors.New("auth: not authenticated")
  	ErrInvalidCredentials  = errors.New("auth: invalid username or password")
  	ErrTOTPRequired        = errors.New("auth: verification code required")
  	ErrInvalidTOTP         = errors.New("auth: invalid verification code")
  	ErrTOTPAlreadyEnabled  = errors.New("auth: two-step verification is already enabled")
  	ErrTOTPNotStarted      = errors.New("auth: two-step verification setup was not started or has expired")
  	ErrInvalidTokenRequest = errors.New("auth: invalid API token request")
  )

  // LockedError is returned by Login while the IP address or user name is locked out.
  type LockedError struct {
  	Until time.Time
  	JustLocked bool
  }

  // Service ties the users, sessions and api_tokens tables to the auth primitives.
  type Service struct {
  	HashCost int
  	Limiter *Limiter
  }

  // CreateSession starts a session and returns the cookie value (32 random bytes, base64url).
  func (s *Service) CreateSession(ctx context.Context, userID int64, ip, userAgent string) (id string, expires time.Time, err error)

  // Logout deletes the session behind a cookie value.
  func (s *Service) Logout(ctx context.Context, id string) error

  // CreateAPIToken issues "ovp_pat_<43 chars>". scope is "read" or "write";
  // expiresAt (Unix ms) may be nil for a token that never expires.
  func (s *Service) CreateAPIToken(ctx context.Context, userID int64, name, scope string, expiresAt *int64) (plain string, tok *store.APIToken, err error)

  // CheckLogin is Login without the session: it applies the lockout, checks
  // the password and the second factor, resets the user's failure counter on
  // success and returns the user. The caller starts the session (the HTTP API
  // does so with (*api.Server).StartSession). Errors: *LockedError,
  // ErrInvalidCredentials, ErrTOTPRequired, ErrInvalidTOTP.
  func (s *Service) CheckLogin(ctx context.Context, username, password, code, ip string) (*store.User, error)

  // ChangePassword verifies the current password, stores the new one, clears
  // must_change_password and ends every other session of the user.
  func (s *Service) ChangePassword(ctx context.Context, userID int64, current, next, keepSessionID string) error

  // Hash hashes a password with the service's cost after checking the length policy.
  func (s *Service) Hash(password string) (string, error)

  // BeginTOTP generates a secret and keeps it in memory for 10 minutes until ConfirmTOTP.
  func (s *Service) BeginTOTP(ctx context.Context, userID int64) (secretB32, uri string, err error)

  // ConfirmTOTP checks a code against the pending secret, enables two-step
  // verification and returns the recovery codes (shown to the user once).
  func (s *Service) ConfirmTOTP(ctx context.Context, userID int64, code string) ([]string, error)

  // DisableTOTP turns two-step verification off and discards the recovery codes.
  func (s *Service) DisableTOTP(ctx context.Context, userID int64) error
  ```

  `hub/api`（本计划 Task 10）

  ```go
  // Error builds an error that Handle renders as
  // {"error": {"code": code, "message": message}} with the given status.
  func Error(status int, code, message string) error

  func badRequest(message string) error

  // WriteJSON writes v as JSON with the given status.
  func WriteJSON(w http.ResponseWriter, status int, v any)

  // DecodeJSON reads a JSON request body into v. It requires
  // Content-Type: application/json, caps the body at 1 MiB, rejects unknown
  // fields and trailing data, and returns errors built with Error.
  func DecodeJSON(r *http.Request, v any) error

  // list is the envelope of every list response.
  type list[T any] struct {
  	Items      []T     `json:"items"`
  	NextCursor *string `json:"next_cursor"`
  }

  // newList wraps items (never encoding null for an empty list) without a next page.
  func newList[T any](items []T) list[T]

  // pathID parses a positive integer path wildcard; anything else is a 404.
  func pathID(r *http.Request, name string) (int64, error)

  // clientIP returns the client address. ovp-hub wraps its root handler in a
  // middleware that rewrites r.RemoteAddr according to trusted_proxies, so the
  // host part of RemoteAddr already is the real client.
  func clientIP(r *http.Request) string

  // Deps is everything the API needs from the rest of the hub.
  type Deps struct {
  	Store  *store.Store
  	Ingest *ingest.Hub
  	Bus    *stream.Bus
  	Secret *secret.Box
  	Clock  clock.Clock
  	Config *config.Config
  }

  // HandlerFunc is a route handler; a returned error is rendered by Handle.
  type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

  // Route describes one registered API route.
  type Route struct {
  	Pattern string    // e.g. "GET /api/v1/devices/{id}"
  	Min     auth.Role // lowest role allowed; empty for public routes
  	Public  bool
  }

  // ingestAPI is the part of *ingest.Hub the handlers use; tests replace it.
  type ingestAPI interface {
  	Online(deviceID int64) bool
  	PushConfig(deviceID int64)
  	RefreshHardware(deviceID int64) bool
  	Disconnect(deviceID int64, code int)
  }

  // Server is the hub's HTTP API.
  type Server struct {
  	d    Deps
  	mux  *http.ServeMux
  	auth *auth.Service
  	sse  *stream.SSE
  	ing  ingestAPI

  	setupDone atomic.Bool

  	mu         sync.Mutex
  	routes     []Route
  	fallback   http.Handler
  	onSecurity func(title, body string)
  }

  // registrars lets each handlers_*.go file add its routes from init()
  // without editing New.
  var registrars []func(*Server)

  // New builds the server and registers every route of this package.
  func New(d Deps) *Server

  // Handle registers a route with role checking, auditing and uniform error
  // handling; pattern looks like "GET /api/v1/rules". The caller must hold at
  // least role min. State-changing requests that succeed without the handler
  // calling Audit are audited automatically as "http.<method>".
  func (s *Server) Handle(pattern string, min auth.Role, h HandlerFunc)

  // handlePublic registers an API route that needs no authentication. The
  // setup gate and uniform error handling still apply.
  func (s *Server) handlePublic(pattern string, h HandlerFunc)

  // OnSecurity registers the receiver of security events: a login lockout and
  // an administrator's password being reset. serve wires it to the
  // notification dispatcher, which sends a "security" message to every
  // enabled channel. Without a receiver the events are only audited.
  func (s *Server) OnSecurity(fn func(title, body string))

  func (s *Server) fireSecurity(title, body string)

  // reqState travels in the request context between wrap, the handler and Audit.
  type reqState struct {
  	who     *auth.Authenticated // nil on public routes
  	audited bool
  }

  func stateOf(r *http.Request) *reqState

  // principal returns the authenticated caller; it panics on public routes.
  func principal(r *http.Request) *auth.Principal

  // isSetUp reports whether at least one user exists. Once true it stays true.
  func (s *Server) isSetUp(ctx context.Context) (bool, error)

  func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, id string)

  // StartSession signs userID in on this response. It creates a session
  // (client address from r.RemoteAddr, User-Agent from the request header),
  // sets the ovp_session cookie (Secure when IsHTTPS(r)) and writes the audit
  // entry "login.success". The users table has no last-login column; the new
  // session row's created_at and the audit entry record the sign-in. The
  // caller must already have established that the user may sign in (password,
  // second factor, OIDC identity); a disabled user's session would not
  // authenticate anyway. An unknown userID returns store.ErrNotFound and sets
  // nothing. The setup wizard, the login route and other packages (OIDC
  // callback) all start sessions through here.
  func (s *Server) StartSession(w http.ResponseWriter, r *http.Request, userID int64) error

  func (s *Server) clearSessionCookie(w http.ResponseWriter, r *http.Request)

  // Audit appends an audit log entry attributed to the caller of r. action
  // looks like "device.create", target like "device:12"; detail is marshalled
  // to JSON and must not contain secrets (nil becomes {}).
  func (s *Server) Audit(r *http.Request, action, target string, detail any)

  // auditAs is Audit for requests without a principal (login, setup).
  func (s *Server) auditAs(r *http.Request, userID *int64, username, action, target string, detail any)

  const (
  	testOrigin   = "http://hub.test"
  	testPassword = "correct-horse-battery"
  	// testRoutePrefix marks routes that tests register themselves; they are not in openapi.yaml.
  	testRoutePrefix = "/api/v1/test/"
  )

  // fakeIngest stands in for *ingest.Hub and records what the handlers ask of it.
  type fakeIngest struct {
  	mu           sync.Mutex
  	online       map[int64]bool
  	pushed       []int64
  	refreshed    []int64
  	disconnected []string // "<device>:<code>"
  }

  type env struct {
  	srv *Server
  	h   http.Handler
  	st  *store.Store
  	clk *clock.Fake
  	bus *stream.Bus
  	ing *fakeIngest
  	cfg *config.Config
  	dir string
  	seq int
  }

  // actor is a user the tests send requests as: a cookie session or an API token.
  type actor struct {
  	id     int64
  	name   string
  	cookie string
  	token  string
  }

  // newBareEnv builds a server on an empty database (no users: setup is still required).
  func newBareEnv(t *testing.T, tweak ...func(*config.Config)) *env

  // newEnv is newBareEnv plus one administrator, so the setup gate is open.
  func newEnv(t *testing.T, tweak ...func(*config.Config)) *env

  // actor creates a fresh user with the role and a cookie session for it.
  func (e *env) actor(t *testing.T, role auth.Role) *actor

  // tokenActor creates a fresh user with the role and an API token of the scope.
  func (e *env) tokenActor(t *testing.T, role auth.Role, scope string) *actor

  // newReq builds a request the way the web panel would send it: JSON body,
  // and for state-changing methods the Content-Type and Origin headers the
  // CSRF rule asks for. a may be nil for an anonymous request.
  func (e *env) newReq(t *testing.T, a *actor, method, path string, body any) *http.Request

  // send runs the request through the full handler chain and checks the
  // response against openapi.yaml.
  func (e *env) send(t *testing.T, req *http.Request) *httptest.ResponseRecorder

  // do is newReq followed by send.
  func (e *env) do(t *testing.T, a *actor, method, path string, body any) *httptest.ResponseRecorder

  func wantStatus(t *testing.T, rec *httptest.ResponseRecorder, status int)

  func wantError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string)

  // decode unmarshals a response body into T, failing on unknown fields so
  // that a test notices fields it does not know about.
  func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T

  // lastAudit returns the newest audit entry.
  func (e *env) lastAudit(t *testing.T) store.AuditEntry

  // wantAudit checks the newest audit entry.
  func (e *env) wantAudit(t *testing.T, action, target, username string)

  func (e *env) auditCount(t *testing.T) int

  // sessionCookie returns the ovp_session cookie set by a response, or nil.
  func sessionCookie(rec *httptest.ResponseRecorder) *http.Cookie
  ```

- Produces（后续任务依赖的名字与类型；实现见各步骤的完整代码）:

  `hub/api/handlers_auth.go`

  ```go
  var usernameRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
  type userJSON struct {
  	ID                 int64  `json:"id"`
  	Username           string `json:"username"`
  	Role               string `json:"role"`
  	Locale             string `json:"locale"`
  	TOTPEnabled        bool   `json:"totp_enabled"`
  	MustChangePassword bool   `json:"must_change_password"`
  	Disabled           bool   `json:"disabled"`
  	CreatedAt          int64  `json:"created_at"`
  }
  func toUserJSON(u *store.User) userJSON
  func passwordError(err error) error
  ```

**路由与行为**

| 路由 | 最低角色 | 成功 | 说明 |
|---|---|---|---|
| `GET /api/v1/setup` | 公开 | `200 {"required": bool}` | |
| `POST /api/v1/setup` | 公开 | `201` 用户对象 + 会话 Cookie | 请求 `{username, password, locale?}`；已有用户 → `409 already_initialized` |
| `POST /api/v1/auth/login` | 公开 | `200` 用户对象 + 会话 Cookie | 请求 `{username, password, totp?}` |
| `POST /api/v1/auth/logout` | viewer | `204` | 删会话、清 Cookie |
| `GET /api/v1/me` | viewer | `200 {user, via_token, read_only}` | |
| `PATCH /api/v1/me` | viewer | `200` 用户对象 | 请求 `{locale}`，取值 `""`、`en`、`zh-CN` |
| `POST /api/v1/me/password` | viewer | `204` | 请求 `{current, new}`；保留当前会话，踢掉其余 |
| `POST /api/v1/me/totp/begin` | viewer | `200 {secret, otpauth_uri}` | |
| `POST /api/v1/me/totp/confirm` | viewer | `200 {recovery_codes: [8 个]}` | 请求 `{code}` |
| `DELETE /api/v1/me/totp` | viewer | `204` | |
| `GET /api/v1/me/tokens` | viewer | `200` 列表 | 不含明文 |
| `POST /api/v1/me/tokens` | viewer | `201 {api_token, token}` | 请求 `{name, scope, expires_at?}`；明文只在这里返回一次 |
| `DELETE /api/v1/me/tokens/{id}` | viewer | `204` | 只能删自己的 |

- 登录失败的映射：`ErrInvalidCredentials` → `401 invalid_credentials`（审计 `login.fail`）；`ErrTOTPRequired` → `401 totp_required`（面板据此显示验证码输入框，不记审计）；`ErrInvalidTOTP` → `401 invalid_totp`（审计 `login.fail`）；`*LockedError` → `429 locked`，带 `Retry-After`（秒）。锁定刚被触发的那一次写审计 `login.locked` 并调用安全事件钩子。登录和初始化发生在认证之前，没有 `Principal`，所以用 `auditAs` 指明用户。
- 会话只有一条建立路径：登录路由先调用 `auth.Service.CheckLogin`（只校验、不建会话），通过后调用 Task 10 的 `s.StartSession(w, r, u.ID)`；初始化向导建好管理员后也调用它。`StartSession` 负责建会话、下发 Cookie 和审计 `login.success`，所以登录成功的审计动作是 `login.success`（规格 19.3），初始化向导先写 `login.success`、再写 `setup.create_admin`。
- 用户名规则 `^[A-Za-z0-9_.-]{1,64}$`；密码规则来自 `auth.ValidatePassword`。这些参数校验失败和本计划所有其他参数校验失败一样，都是 `400 bad_request`。`invalid_password`（改密时当前密码不对）和 `invalid_totp`（验证码不对）表示凭据不匹配，不是参数校验错误。
- 改密、TOTP 启停、API 令牌的创建与删除只接受 Cookie 会话；用 API 令牌调用得到 `403 session_required`——泄露的令牌不应该能给自己换出更多凭证或接管账户。
- TOTP：已启用时再 `begin` → `409 totp_already_enabled`；没有 `begin` 就 `confirm`（或已超过 10 分钟）→ `409 totp_not_started`；验证码错误 → `400 invalid_totp`。`secret`、恢复码、令牌明文都不进审计。
- 用户对象（`userJSON`）不含密码哈希和 TOTP 密钥，只有 `totp_enabled`。

- [ ] **Step 1: 写失败的测试**

创建 `hub/api/handlers_auth_test.go`：

```go
package api

import (
	"context"
	"crypto/tls"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
)

// tlsState marks a request as having arrived over TLS.
var tlsState = tls.ConnectionState{}

func TestSetupFlow(t *testing.T) {
	e := newBareEnv(t)

	rec := e.do(t, nil, "GET", "/api/v1/setup", nil)
	wantStatus(t, rec, 200)
	if !decode[map[string]bool](t, rec)["required"] {
		t.Fatal("required = false on an empty database")
	}
	wantError(t, e.do(t, nil, "POST", "/api/v1/auth/login", map[string]string{"username": "a", "password": "b"}), 409, "setup_required")

	for name, body := range map[string]map[string]string{
		"short password": {"username": "root", "password": "too-short"},
		"bad username":   {"username": "no spaces", "password": testPassword},
		"empty username": {"username": "", "password": testPassword},
		"bad locale":     {"username": "root", "password": testPassword, "locale": "fr"},
	} {
		if rec := e.do(t, nil, "POST", "/api/v1/setup", body); rec.Code != 400 {
			t.Errorf("%s: status = %d; want 400", name, rec.Code)
		}
	}

	rec = e.do(t, nil, "POST", "/api/v1/setup", map[string]string{"username": "root", "password": testPassword, "locale": "zh-CN"})
	wantStatus(t, rec, 201)
	u := decode[userJSON](t, rec)
	if u.Username != "root" || u.Role != "admin" || u.Locale != "zh-CN" || u.TOTPEnabled || u.MustChangePassword || u.Disabled || u.CreatedAt != e.clk.Now().UnixMilli() {
		t.Fatalf("user = %+v", u)
	}
	c := sessionCookie(rec)
	if c == nil || len(c.Value) != 43 || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.MaxAge != 7*24*3600 {
		t.Fatalf("session cookie = %+v", c)
	}
	e.wantAudit(t, "setup.create_admin", "user:1", "root")
	// The session came from StartSession, which audited the sign-in first.
	var firstAction, firstTarget string
	if err := e.st.Reader().QueryRow(`SELECT action, target FROM audit_log ORDER BY id LIMIT 1`).Scan(&firstAction, &firstTarget); err != nil ||
		firstAction != "login.success" || firstTarget != "user:1" || e.auditCount(t) != 2 {
		t.Fatalf("first audit entry = %s %s (%v), %d entries; want login.success user:1 and 2 entries", firstAction, firstTarget, err, e.auditCount(t))
	}

	// The wizard signed us in.
	rec = e.do(t, &actor{cookie: c.Value}, "GET", "/api/v1/me", nil)
	wantStatus(t, rec, 200)

	rec = e.do(t, nil, "GET", "/api/v1/setup", nil)
	if decode[map[string]bool](t, rec)["required"] {
		t.Fatal("required = true after setup")
	}
	wantError(t, e.do(t, nil, "POST", "/api/v1/setup", map[string]string{"username": "evil", "password": testPassword}), 409, "already_initialized")
	if n, _ := e.st.CountUsers(context.Background()); n != 1 {
		t.Fatalf("%d users after a second setup attempt", n)
	}
}

func TestLoginAndLogout(t *testing.T) {
	e := newEnv(t)

	wantError(t, e.do(t, nil, "POST", "/api/v1/auth/login", map[string]string{"username": "root", "password": "wrong-password"}), 401, "invalid_credentials")
	e.wantAudit(t, "login.fail", "user:root", "root")
	wantError(t, e.do(t, nil, "POST", "/api/v1/auth/login", map[string]string{"username": "ghost", "password": testPassword}), 401, "invalid_credentials")

	rec := e.do(t, nil, "POST", "/api/v1/auth/login", map[string]string{"username": " root ", "password": testPassword})
	wantStatus(t, rec, 200)
	if u := decode[userJSON](t, rec); u.Username != "root" || u.Role != "admin" {
		t.Fatalf("user = %+v", u)
	}
	c := sessionCookie(rec)
	if c == nil || c.Secure {
		t.Fatalf("cookie = %+v (Secure must be off over plain HTTP)", c)
	}
	e.wantAudit(t, "login.success", "user:1", "root")
	me := &actor{cookie: c.Value}
	wantStatus(t, e.do(t, me, "GET", "/api/v1/me", nil), 200)

	rec = e.do(t, me, "POST", "/api/v1/auth/logout", nil)
	wantStatus(t, rec, 204)
	if c := sessionCookie(rec); c == nil || c.MaxAge >= 0 {
		t.Fatalf("logout did not clear the cookie: %+v", c)
	}
	e.wantAudit(t, "logout", "user:1", "root")
	wantError(t, e.do(t, me, "GET", "/api/v1/me", nil), 401, "unauthorized")

	// Logging out with an API token is a no-op that still answers 204.
	wantStatus(t, e.do(t, e.tokenActor(t, auth.RoleViewer, "write"), "POST", "/api/v1/auth/logout", nil), 204)
}

func TestLoginSetsSecureCookieOverTLS(t *testing.T) {
	e := newEnv(t)
	req := e.newReq(t, nil, "POST", "/api/v1/auth/login", map[string]string{"username": "root", "password": testPassword})
	req.TLS = &tlsState
	rec := e.send(t, req)
	wantStatus(t, rec, 200)
	if c := sessionCookie(rec); c == nil || !c.Secure {
		t.Fatalf("cookie = %+v; want Secure over TLS", c)
	}
}

func TestLoginLockoutRaisesSecurityEvent(t *testing.T) {
	e := newEnv(t)
	var events [][2]string
	e.srv.OnSecurity(func(title, body string) { events = append(events, [2]string{title, body}) })

	bad := map[string]string{"username": "root", "password": "wrong-password"}
	for i := 0; i < 4; i++ {
		wantError(t, e.do(t, nil, "POST", "/api/v1/auth/login", bad), 401, "invalid_credentials")
	}
	rec := e.do(t, nil, "POST", "/api/v1/auth/login", bad)
	wantError(t, rec, 429, "locked")
	if got := rec.Header().Get("Retry-After"); got != "900" {
		t.Fatalf("Retry-After = %q; want 900", got)
	}
	e.wantAudit(t, "login.locked", "user:root", "root")
	if len(events) != 1 || !strings.Contains(events[0][0], "Login locked") || !strings.Contains(events[0][1], "root") {
		t.Fatalf("security events = %+v", events)
	}

	// The right password does not help while locked, and no second event fires.
	rec = e.do(t, nil, "POST", "/api/v1/auth/login", map[string]string{"username": "root", "password": testPassword})
	wantError(t, rec, 429, "locked")
	if len(events) != 1 {
		t.Fatalf("%d security events; want 1", len(events))
	}
	e.clk.Advance(10 * time.Minute)
	rec = e.do(t, nil, "POST", "/api/v1/auth/login", bad)
	if got := rec.Header().Get("Retry-After"); got != "300" {
		t.Fatalf("Retry-After after 10 minutes = %q; want 300", got)
	}
	e.clk.Advance(5 * time.Minute)
	wantStatus(t, e.do(t, nil, "POST", "/api/v1/auth/login", map[string]string{"username": "root", "password": testPassword}), 200)
}

func TestLoginWithTOTP(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	secretB32, _, err := e.srv.auth.BeginTOTP(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	code, _ := auth.TOTPCode(secretB32, e.clk.Now())
	recovery, err := e.srv.auth.ConfirmTOTP(ctx, 1, code)
	if err != nil {
		t.Fatal(err)
	}

	login := func(totp string) map[string]string {
		m := map[string]string{"username": "root", "password": testPassword}
		if totp != "" {
			m["totp"] = totp
		}
		return m
	}
	before := e.auditCount(t)
	wantError(t, e.do(t, nil, "POST", "/api/v1/auth/login", login("")), 401, "totp_required")
	if e.auditCount(t) != before {
		t.Fatal("totp_required must not be audited as a failure")
	}
	wantError(t, e.do(t, nil, "POST", "/api/v1/auth/login", login("000000")), 401, "invalid_totp")
	e.wantAudit(t, "login.fail", "user:root", "root")

	rec := e.do(t, nil, "POST", "/api/v1/auth/login", login(code))
	wantStatus(t, rec, 200)
	if !decode[userJSON](t, rec).TOTPEnabled {
		t.Fatal("totp_enabled = false")
	}
	wantStatus(t, e.do(t, nil, "POST", "/api/v1/auth/login", login(recovery[0])), 200)
	wantError(t, e.do(t, nil, "POST", "/api/v1/auth/login", login(recovery[0])), 401, "invalid_totp")
}
```

创建 `hub/api/handlers_me_test.go`：

```go
package api

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
)

type meJSON struct {
	User     userJSON `json:"user"`
	ViaToken bool     `json:"via_token"`
	ReadOnly bool     `json:"read_only"`
}

type apiTokenCreatedJSON struct {
	APIToken apiTokenJSON `json:"api_token"`
	Token    string       `json:"token"`
}

func TestGetAndPatchMe(t *testing.T) {
	e := newEnv(t)
	a := e.actor(t, auth.RoleOperator)

	rec := e.do(t, a, "GET", "/api/v1/me", nil)
	wantStatus(t, rec, 200)
	me := decode[meJSON](t, rec)
	if me.User.ID != a.id || me.User.Username != a.name || me.User.Role != "operator" || me.ViaToken || me.ReadOnly {
		t.Fatalf("me = %+v", me)
	}
	rec = e.do(t, e.tokenActor(t, auth.RoleViewer, "read"), "GET", "/api/v1/me", nil)
	if me := decode[meJSON](t, rec); !me.ViaToken || !me.ReadOnly || me.User.Role != "viewer" {
		t.Fatalf("me via read token = %+v", me)
	}

	rec = e.do(t, a, "PATCH", "/api/v1/me", map[string]string{"locale": "zh-CN"})
	wantStatus(t, rec, 200)
	if u := decode[userJSON](t, rec); u.Locale != "zh-CN" {
		t.Fatalf("locale = %q", u.Locale)
	}
	e.wantAudit(t, "me.locale", fmt.Sprintf("user:%d", a.id), a.name)
	wantStatus(t, e.do(t, a, "PATCH", "/api/v1/me", map[string]string{"locale": ""}), 200)
	wantError(t, e.do(t, a, "PATCH", "/api/v1/me", map[string]string{"locale": "fr"}), 400, "bad_request")
	wantError(t, e.do(t, a, "PATCH", "/api/v1/me", map[string]string{}), 400, "bad_request")
	wantError(t, e.do(t, a, "PATCH", "/api/v1/me", map[string]string{"role": "admin"}), 400, "bad_request")
}

func TestChangeOwnPassword(t *testing.T) {
	e := newEnv(t)
	a := e.actor(t, auth.RoleViewer)
	otherSession, _, _ := e.srv.auth.CreateSession(context.Background(), a.id, "ip", "ua")
	u, _ := e.st.UserByID(context.Background(), a.id)
	e.st.SetUserPassword(context.Background(), a.id, u.PasswordHash, true) // forced change pending

	body := func(cur, next string) map[string]string {
		return map[string]string{"current_password": cur, "new_password": next}
	}
	wantError(t, e.do(t, a, "POST", "/api/v1/me/password", body("wrong-password", "brand-new-password")), 400, "invalid_password")
	wantError(t, e.do(t, a, "POST", "/api/v1/me/password", body(testPassword, "short")), 400, "bad_request")
	wantError(t, e.do(t, a, "POST", "/api/v1/me/password", body(testPassword, strings.Repeat("x", 257))), 400, "bad_request")

	wantStatus(t, e.do(t, a, "POST", "/api/v1/me/password", body(testPassword, "brand-new-password")), 204)
	e.wantAudit(t, "me.password", fmt.Sprintf("user:%d", a.id), a.name)

	rec := e.do(t, a, "GET", "/api/v1/me", nil) // the current session survives
	wantStatus(t, rec, 200)
	if decode[meJSON](t, rec).User.MustChangePassword {
		t.Fatal("must_change_password still set")
	}
	wantError(t, e.do(t, &actor{cookie: otherSession}, "GET", "/api/v1/me", nil), 401, "unauthorized")
	wantStatus(t, e.do(t, nil, "POST", "/api/v1/auth/login", map[string]string{"username": a.name, "password": "brand-new-password"}), 200)

	tok := e.tokenActor(t, auth.RoleViewer, "write")
	wantError(t, e.do(t, tok, "POST", "/api/v1/me/password", body(testPassword, "brand-new-password")), 403, "session_required")
}

func TestTOTPEnrolmentOverAPI(t *testing.T) {
	e := newEnv(t)
	a := e.actor(t, auth.RoleViewer)

	wantError(t, e.do(t, a, "POST", "/api/v1/me/totp/confirm", map[string]string{"code": "123456"}), 409, "totp_not_started")

	rec := e.do(t, a, "POST", "/api/v1/me/totp/begin", nil)
	wantStatus(t, rec, 200)
	begin := decode[map[string]string](t, rec)
	if len(begin["secret"]) != 32 || !strings.HasPrefix(begin["otpauth_uri"], "otpauth://totp/OmniViewPlus:"+a.name+"?") {
		t.Fatalf("begin = %v", begin)
	}
	wantError(t, e.do(t, a, "POST", "/api/v1/me/totp/confirm", map[string]string{"code": "000000"}), 400, "invalid_totp")

	code, _ := auth.TOTPCode(begin["secret"], e.clk.Now())
	rec = e.do(t, a, "POST", "/api/v1/me/totp/confirm", map[string]string{"code": code})
	wantStatus(t, rec, 200)
	if codes := decode[map[string][]string](t, rec)["recovery_codes"]; len(codes) != 8 {
		t.Fatalf("recovery codes = %v", codes)
	}
	e.wantAudit(t, "me.totp.enable", fmt.Sprintf("user:%d", a.id), a.name)
	if !decode[meJSON](t, e.do(t, a, "GET", "/api/v1/me", nil)).User.TOTPEnabled {
		t.Fatal("totp_enabled = false after confirm")
	}
	wantError(t, e.do(t, a, "POST", "/api/v1/me/totp/begin", nil), 409, "totp_already_enabled")

	wantStatus(t, e.do(t, a, "DELETE", "/api/v1/me/totp", nil), 204)
	e.wantAudit(t, "me.totp.disable", fmt.Sprintf("user:%d", a.id), a.name)
	if decode[meJSON](t, e.do(t, a, "GET", "/api/v1/me", nil)).User.TOTPEnabled {
		t.Fatal("totp_enabled = true after delete")
	}

	tok := e.tokenActor(t, auth.RoleViewer, "write")
	wantError(t, e.do(t, tok, "POST", "/api/v1/me/totp/begin", nil), 403, "session_required")
	wantError(t, e.do(t, tok, "POST", "/api/v1/me/totp/confirm", map[string]string{"code": "1"}), 403, "session_required")
	wantError(t, e.do(t, tok, "DELETE", "/api/v1/me/totp", nil), 403, "session_required")
}

func TestOwnAPITokens(t *testing.T) {
	e := newEnv(t)
	a, other := e.actor(t, auth.RoleOperator), e.actor(t, auth.RoleOperator)

	rec := e.do(t, a, "GET", "/api/v1/me/tokens", nil)
	wantStatus(t, rec, 200)
	if got := strings.TrimSpace(rec.Body.String()); got != `{"items":[],"next_cursor":null}` {
		t.Fatalf("empty list = %s", got)
	}

	exp := e.clk.Now().Add(24 * time.Hour).UnixMilli()
	rec = e.do(t, a, "POST", "/api/v1/me/tokens", map[string]any{"name": "widget", "scope": "read", "expires_at": exp})
	wantStatus(t, rec, 201)
	created := decode[apiTokenCreatedJSON](t, rec)
	if !strings.HasPrefix(created.Token, "ovp_pat_") || len(created.Token) != 51 ||
		created.APIToken.Name != "widget" || created.APIToken.Scope != "read" ||
		created.APIToken.ExpiresAt == nil || *created.APIToken.ExpiresAt != exp || created.APIToken.LastUsedAt != nil {
		t.Fatalf("created = %+v", created)
	}
	e.wantAudit(t, "token.create", fmt.Sprintf("token:%d", created.APIToken.ID), a.name)
	if strings.Contains(e.lastAudit(t).Detail, created.Token) {
		t.Fatal("the plain token was written to the audit log")
	}

	// The new token works and is read-only.
	bearer := &actor{token: created.Token}
	wantStatus(t, e.do(t, bearer, "GET", "/api/v1/me", nil), 200)
	wantError(t, e.do(t, bearer, "PATCH", "/api/v1/me", map[string]string{"locale": "en"}), 403, "read_only_token")

	list := decode[list[apiTokenJSON]](t, e.do(t, a, "GET", "/api/v1/me/tokens", nil))
	if len(list.Items) != 1 || list.Items[0].ID != created.APIToken.ID || list.Items[0].LastUsedAt == nil || list.NextCursor != nil {
		t.Fatalf("list = %+v", list)
	}

	for name, body := range map[string]map[string]any{
		"no name":        {"name": "", "scope": "read"},
		"bad scope":      {"name": "x", "scope": "admin"},
		"expired":        {"name": "x", "scope": "read", "expires_at": e.clk.Now().UnixMilli()},
		"unknown fields": {"name": "x", "scope": "read", "role": "admin"},
	} {
		if rec := e.do(t, a, "POST", "/api/v1/me/tokens", body); rec.Code != 400 {
			t.Errorf("%s: status = %d; want 400", name, rec.Code)
		}
	}

	path := fmt.Sprintf("/api/v1/me/tokens/%d", created.APIToken.ID)
	wantError(t, e.do(t, other, "DELETE", path, nil), 404, "not_found") // not yours
	wantError(t, e.do(t, a, "DELETE", "/api/v1/me/tokens/abc", nil), 404, "not_found")
	wantStatus(t, e.do(t, a, "DELETE", path, nil), 204)
	e.wantAudit(t, "token.delete", fmt.Sprintf("token:%d", created.APIToken.ID), a.name)
	wantError(t, e.do(t, bearer, "GET", "/api/v1/me", nil), 401, "unauthorized")

	write := e.tokenActor(t, auth.RoleOperator, "write")
	wantError(t, e.do(t, write, "POST", "/api/v1/me/tokens", map[string]any{"name": "x", "scope": "write"}), 403, "session_required")
	wantError(t, e.do(t, write, "DELETE", path, nil), 403, "session_required")
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/api/`

Expected: 编译失败（被测代码还不存在），输出类似：

```
hub/api/handlers_me_test.go:14:11: undefined: userJSON
hub/api/handlers_me_test.go:20:11: undefined: apiTokenJSON
hub/api/handlers_me_test.go:41:17: undefined: userJSON
...
FAIL	github.com/tsix2019/omniviewplus/hub/api [build failed]
```

- [ ] **Step 3: 写实现**

创建 `hub/api/handlers_auth.go`：

```go
package api

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

func init() { registrars = append(registrars, (*Server).registerAuthRoutes) }

func (s *Server) registerAuthRoutes() {
	s.handlePublic("GET /api/v1/setup", s.handleGetSetup)
	s.handlePublic("POST /api/v1/setup", s.handlePostSetup)
	s.handlePublic("POST /api/v1/auth/login", s.handleLogin)
	s.Handle("POST /api/v1/auth/logout", auth.RoleViewer, s.handleLogout)
}

var usernameRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

// validLocale reports whether l is a locale the panel ships ("" follows the browser).
func validLocale(l string) bool { return l == "" || l == "en" || l == "zh-CN" }

// userJSON is the User schema.
type userJSON struct {
	ID                 int64  `json:"id"`
	Username           string `json:"username"`
	Role               string `json:"role"`
	Locale             string `json:"locale"`
	TOTPEnabled        bool   `json:"totp_enabled"`
	MustChangePassword bool   `json:"must_change_password"`
	Disabled           bool   `json:"disabled"`
	CreatedAt          int64  `json:"created_at"`
}

func toUserJSON(u *store.User) userJSON {
	return userJSON{
		ID: u.ID, Username: u.Username, Role: u.Role, Locale: u.Locale,
		TOTPEnabled: u.TOTPSecretEnc != nil, MustChangePassword: u.MustChangePassword,
		Disabled: u.Disabled, CreatedAt: u.CreatedAt,
	}
}

// passwordError turns the auth package's policy errors into 400s.
func passwordError(err error) error {
	if errors.Is(err, auth.ErrPasswordTooShort) || errors.Is(err, auth.ErrPasswordTooLong) {
		return badRequest("password must be 10 to 256 characters long")
	}
	return err
}

func (s *Server) handleGetSetup(w http.ResponseWriter, r *http.Request) error {
	done, err := s.isSetUp(r.Context())
	if err != nil {
		return err
	}
	WriteJSON(w, http.StatusOK, map[string]bool{"required": !done})
	return nil
}

func (s *Server) handlePostSetup(w http.ResponseWriter, r *http.Request) error {
	alreadyDone := Error(http.StatusConflict, "already_initialized", "an administrator already exists")
	done, err := s.isSetUp(r.Context())
	if err != nil {
		return err
	}
	if done {
		return alreadyDone
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Locale   string `json:"locale"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		return err
	}
	if !usernameRe.MatchString(req.Username) {
		return badRequest("username must be 1 to 64 characters of A-Z a-z 0-9 _ . -")
	}
	if !validLocale(req.Locale) {
		return badRequest(`locale must be "", "en" or "zh-CN"`)
	}
	hash, err := s.auth.Hash(req.Password)
	if err != nil {
		return passwordError(err)
	}
	id, err := s.d.Store.CreateFirstAdmin(r.Context(), req.Username, hash, req.Locale, s.d.Clock.Now().UnixMilli())
	if errors.Is(err, store.ErrConflict) {
		return alreadyDone
	}
	if err != nil {
		return err
	}
	s.setupDone.Store(true)
	if err := s.StartSession(w, r, id); err != nil {
		return err
	}
	s.auditAs(r, &id, req.Username, "setup.create_admin", "user:"+strconv.FormatInt(id, 10), nil)
	u, err := s.d.Store.UserByID(r.Context(), id)
	if err != nil {
		return err
	}
	WriteJSON(w, http.StatusCreated, toUserJSON(u))
	return nil
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		TOTP     string `json:"totp"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		return err
	}
	name := validate.CleanString(strings.TrimSpace(req.Username), 64)
	ip := clientIP(r)
	u, err := s.auth.CheckLogin(r.Context(), name, req.Password, req.TOTP, ip)

	var locked *auth.LockedError
	switch {
	case errors.As(err, &locked):
		retry := int(locked.Until.Sub(s.d.Clock.Now()).Seconds())
		if retry < 1 {
			retry = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(retry))
		if locked.JustLocked {
			s.auditAs(r, nil, name, "login.locked", "user:"+name, map[string]any{"minutes": int(auth.LoginLockout.Minutes())})
			s.fireSecurity("Login locked after repeated failures",
				"User name: "+name+"\nAddress: "+ip+"\nLocked for 15 minutes after 5 failed sign-in attempts.")
		}
		return Error(http.StatusTooManyRequests, "locked", "too many failed sign-in attempts; try again later")
	case errors.Is(err, auth.ErrInvalidCredentials):
		s.auditAs(r, nil, name, "login.fail", "user:"+name, map[string]any{"reason": "credentials"})
		return Error(http.StatusUnauthorized, "invalid_credentials", "wrong user name or password")
	case errors.Is(err, auth.ErrTOTPRequired):
		return Error(http.StatusUnauthorized, "totp_required", "enter the code from your authenticator app")
	case errors.Is(err, auth.ErrInvalidTOTP):
		s.auditAs(r, nil, name, "login.fail", "user:"+name, map[string]any{"reason": "totp"})
		return Error(http.StatusUnauthorized, "invalid_totp", "wrong verification code")
	case err != nil:
		return err
	}

	if err := s.StartSession(w, r, u.ID); err != nil {
		return err
	}
	WriteJSON(w, http.StatusOK, toUserJSON(u))
	return nil
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) error {
	if st := stateOf(r); st.who.SessionID != "" {
		if err := s.auth.Logout(r.Context(), st.who.SessionID); err != nil {
			return err
		}
		s.clearSessionCookie(w, r)
	}
	s.Audit(r, "logout", "user:"+strconv.FormatInt(principal(r).UserID, 10), nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}
```

创建 `hub/api/handlers_me.go`：

```go
package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

func init() { registrars = append(registrars, (*Server).registerMeRoutes) }

func (s *Server) registerMeRoutes() {
	s.Handle("GET /api/v1/me", auth.RoleViewer, s.handleGetMe)
	s.Handle("PATCH /api/v1/me", auth.RoleViewer, s.handlePatchMe)
	s.Handle("POST /api/v1/me/password", auth.RoleViewer, s.handleMyPassword)
	s.Handle("POST /api/v1/me/totp/begin", auth.RoleViewer, s.handleTOTPBegin)
	s.Handle("POST /api/v1/me/totp/confirm", auth.RoleViewer, s.handleTOTPConfirm)
	s.Handle("DELETE /api/v1/me/totp", auth.RoleViewer, s.handleTOTPDisable)
	s.Handle("GET /api/v1/me/tokens", auth.RoleViewer, s.handleListMyTokens)
	s.Handle("POST /api/v1/me/tokens", auth.RoleViewer, s.handleCreateMyToken)
	s.Handle("DELETE /api/v1/me/tokens/{id}", auth.RoleViewer, s.handleDeleteMyToken)
}

// requireSession rejects API tokens on routes that manage credentials.
func requireSession(r *http.Request) error {
	if principal(r).ViaToken {
		return Error(http.StatusForbidden, "session_required", "this action needs a signed-in session, not an API token")
	}
	return nil
}

func selfTarget(r *http.Request) string {
	return "user:" + strconv.FormatInt(principal(r).UserID, 10)
}

// apiTokenJSON is the ApiToken schema.
type apiTokenJSON struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Scope      string `json:"scope"`
	ExpiresAt  *int64 `json:"expires_at"`
	LastUsedAt *int64 `json:"last_used_at"`
	CreatedAt  int64  `json:"created_at"`
}

func toAPITokenJSON(t *store.APIToken) apiTokenJSON {
	return apiTokenJSON{ID: t.ID, Name: t.Name, Scope: t.Scope, ExpiresAt: t.ExpiresAt, LastUsedAt: t.LastUsedAt, CreatedAt: t.CreatedAt}
}

func (s *Server) handleGetMe(w http.ResponseWriter, r *http.Request) error {
	p := principal(r)
	WriteJSON(w, http.StatusOK, map[string]any{
		"user":      toUserJSON(stateOf(r).who.User),
		"via_token": p.ViaToken,
		"read_only": p.ReadOnly,
	})
	return nil
}

func (s *Server) handlePatchMe(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Locale *string `json:"locale"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		return err
	}
	if req.Locale == nil || !validLocale(*req.Locale) {
		return badRequest(`locale must be "", "en" or "zh-CN"`)
	}
	p := principal(r)
	if err := s.d.Store.SetUserLocale(r.Context(), p.UserID, *req.Locale); err != nil {
		return err
	}
	s.Audit(r, "me.locale", selfTarget(r), map[string]any{"locale": *req.Locale})
	u, err := s.d.Store.UserByID(r.Context(), p.UserID)
	if err != nil {
		return err
	}
	WriteJSON(w, http.StatusOK, toUserJSON(u))
	return nil
}

func (s *Server) handleMyPassword(w http.ResponseWriter, r *http.Request) error {
	if err := requireSession(r); err != nil {
		return err
	}
	var req struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		return err
	}
	err := s.auth.ChangePassword(r.Context(), principal(r).UserID, req.Current, req.New, stateOf(r).who.SessionID)
	if errors.Is(err, auth.ErrInvalidCredentials) {
		return Error(http.StatusBadRequest, "invalid_password", "the current password is wrong")
	}
	if err != nil {
		return passwordError(err)
	}
	s.Audit(r, "me.password", selfTarget(r), nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) handleTOTPBegin(w http.ResponseWriter, r *http.Request) error {
	if err := requireSession(r); err != nil {
		return err
	}
	secretB32, uri, err := s.auth.BeginTOTP(r.Context(), principal(r).UserID)
	if errors.Is(err, auth.ErrTOTPAlreadyEnabled) {
		return Error(http.StatusConflict, "totp_already_enabled", "two-step verification is already on")
	}
	if err != nil {
		return err
	}
	s.Audit(r, "me.totp.begin", selfTarget(r), nil)
	WriteJSON(w, http.StatusOK, map[string]string{"secret": secretB32, "otpauth_uri": uri})
	return nil
}

func (s *Server) handleTOTPConfirm(w http.ResponseWriter, r *http.Request) error {
	if err := requireSession(r); err != nil {
		return err
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		return err
	}
	codes, err := s.auth.ConfirmTOTP(r.Context(), principal(r).UserID, req.Code)
	switch {
	case errors.Is(err, auth.ErrTOTPNotStarted):
		return Error(http.StatusConflict, "totp_not_started", "start the setup again")
	case errors.Is(err, auth.ErrInvalidTOTP):
		return Error(http.StatusBadRequest, "invalid_totp", "wrong verification code")
	case err != nil:
		return err
	}
	s.Audit(r, "me.totp.enable", selfTarget(r), nil)
	WriteJSON(w, http.StatusOK, map[string][]string{"recovery_codes": codes})
	return nil
}

func (s *Server) handleTOTPDisable(w http.ResponseWriter, r *http.Request) error {
	if err := requireSession(r); err != nil {
		return err
	}
	if err := s.auth.DisableTOTP(r.Context(), principal(r).UserID); err != nil {
		return err
	}
	s.Audit(r, "me.totp.disable", selfTarget(r), nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) handleListMyTokens(w http.ResponseWriter, r *http.Request) error {
	toks, err := s.d.Store.ListAPITokens(r.Context(), principal(r).UserID)
	if err != nil {
		return err
	}
	items := make([]apiTokenJSON, 0, len(toks))
	for i := range toks {
		items = append(items, toAPITokenJSON(&toks[i]))
	}
	WriteJSON(w, http.StatusOK, newList(items))
	return nil
}

func (s *Server) handleCreateMyToken(w http.ResponseWriter, r *http.Request) error {
	if err := requireSession(r); err != nil {
		return err
	}
	var req struct {
		Name      string `json:"name"`
		Scope     string `json:"scope"`
		ExpiresAt *int64 `json:"expires_at"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		return err
	}
	req.Name = validate.CleanString(req.Name, 64)
	plain, tok, err := s.auth.CreateAPIToken(r.Context(), principal(r).UserID, req.Name, req.Scope, req.ExpiresAt)
	if errors.Is(err, auth.ErrInvalidTokenRequest) {
		return badRequest(`name must be 1 to 64 characters, scope "read" or "write", expires_at in the future or null`)
	}
	if err != nil {
		return err
	}
	s.Audit(r, "token.create", "token:"+strconv.FormatInt(tok.ID, 10), map[string]any{"name": tok.Name, "scope": tok.Scope})
	WriteJSON(w, http.StatusCreated, map[string]any{"api_token": toAPITokenJSON(tok), "token": plain})
	return nil
}

func (s *Server) handleDeleteMyToken(w http.ResponseWriter, r *http.Request) error {
	if err := requireSession(r); err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := s.d.Store.DeleteAPIToken(r.Context(), principal(r).UserID, id); err != nil {
		return err
	}
	s.Audit(r, "token.delete", "token:"+strconv.FormatInt(id, 10), nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}
```

- [ ] **Step 4: 运行测试，确认通过**

Run: `go test ./hub/api/`

Expected: `ok  	github.com/tsix2019/omniviewplus/hub/api	<耗时>`，没有 `FAIL`。

Run: `go vet ./hub/api/`

Expected: 没有任何输出。

- [ ] **Step 5: 提交**

```bash
git add hub/api/handlers_auth_test.go hub/api/handlers_me_test.go hub/api/handlers_auth.go hub/api/handlers_me.go
git commit -m "feat(api): add setup, login and account routes"
```

---

### Task 12: 接口：总览、设备详情、时序与清单（只读）

面板首页和设备详情页要读的全部只读接口：总览、设备详情、序列列表、历史曲线（单设备和跨设备）、硬件与 IP 清单。

**Files:**
- Create: `hub/api/handlers_devices_read.go`
- Test: `hub/api/handlers_devices_read_test.go`

**Interfaces:**
- Consumes（本任务用到的已有接口，签名与文档注释原样列出）:

  `proto/metrics`（计划 1）

  ```go
  // Metric names. The comment gives the label and the unit.
  const (
  	CPUUsage     = "cpu.usage"      // no label; percent
  	CPUCoreUsage = "cpu.core.usage" // label: core index ("0", "1", ...); percent

  	MemUsed  = "mem.used"  // no label; bytes
  	MemTotal = "mem.total" // no label; bytes
  	MemUsage = "mem.usage" // no label; percent

  	SwapUsed  = "swap.used"  // no label; bytes
  	SwapTotal = "swap.total" // no label; bytes

  	Load1  = "load.1"  // no label; unsupported on Windows
  	Load5  = "load.5"  // no label; unsupported on Windows
  	Load15 = "load.15" // no label; unsupported on Windows

  	Uptime = "uptime" // no label; seconds

  	DiskUsed  = "disk.used"  // label: mount point; bytes
  	DiskTotal = "disk.total" // label: mount point; bytes
  	DiskUsage = "disk.usage" // label: mount point; percent

  	DiskIOReadBPS  = "diskio.read_bps"  // label: device name; bytes per second
  	DiskIOWriteBPS = "diskio.write_bps" // label: device name; bytes per second
  	DiskIOBusy     = "diskio.busy"      // label: device name; percent; unsupported on Windows and macOS

  	NetRxBPS   = "net.rx_bps"   // label: interface name, "" for the sum; bytes per second
  	NetTxBPS   = "net.tx_bps"   // label: interface name, "" for the sum; bytes per second
  	NetRxTotal = "net.rx_total" // label: interface name, "" for the sum; bytes since agent start
  	NetTxTotal = "net.tx_total" // label: interface name, "" for the sum; bytes since agent start
  )
  ```

  `proto/validate`（计划 1）

  ```go
  // MetricName reports whether s is a well-formed metric name.
  func MetricName(s string) bool
  ```

  `hub/store`（计划 3）

  ```go
  type Store struct { /* … */ }
  // Write runs fn in a transaction on the writer goroutine. fn must not call
  // Write (or any Store method that writes) itself.
  func (s *Store) Write(ctx context.Context, fn func(tx *sql.Tx) error) error
  type Device struct {
  	ID                                   int64
  	Name, Group, Note                    string
  	Fingerprint                          string
  	Hostname, OS, Arch, Platform, Kernel string
  	AgentVersion, InstallType            string
  	Unsupported                          []string
  	LastSeen                             int64 // Unix milliseconds
  	LastIP                               string
  	CreatedAt                            int64
  }
  func (s *Store) CreateDevice(ctx context.Context, name, group, tokenHash, fingerprint string) (int64, error)
  func (s *Store) GetDevice(ctx context.Context, id int64) (*Device, error)
  func (s *Store) ListDevices(ctx context.Context) ([]Device, error)
  // SaveInventory stores the latest hardware or netinfo document of a device.
  func (s *Store) SaveInventory(ctx context.Context, deviceID int64, kind string, doc []byte) error
  type Probe struct {
  	ID, DeviceID            int64
  	Name, Kind, Target      string
  	IntervalSec, TimeoutSec int
  	Expect                  string
  	ExpectStatus            int
  	Severity                string
  	Enabled                 bool
  	LastOK                  *bool
  	LastCheckedAt           int64
  }
  // ListProbes returns the probes of one device, or of all devices when deviceID is 0.
  func (s *Store) ListProbes(ctx context.Context, deviceID int64) ([]Probe, error)
  type Point struct {
  	TS       int64
  	Avg, Max float64
  }
  type SeriesData struct {
  	DeviceID      int64
  	Metric, Label string
  	Points        []Point
  }
  // QueryRange returns the history of every series matching the devices,
  // metrics and (optional) label, reading the table that fits the range.
  func (s *Store) QueryRange(ctx context.Context, deviceIDs []int64, metrics []string, label *string, fromMS, toMS int64) ([]SeriesData, error)
  type SamplePoint struct {
  	DeviceID int64
  	Metric   string
  	Label    string
  	TS       int64 // Unix milliseconds
  	Value    float64
  }
  type Latest struct {
  	Metric, Label string
  	TS            int64
  	Value         float64
  }
  // AppendSamples queues points for the next batch commit.
  func (s *Store) AppendSamples(points []SamplePoint)
  // Flush commits everything that is buffered right now.
  func (s *Store) Flush(ctx context.Context) error
  // LatestValue reads the newest committed value of one series from memory.
  func (s *Store) LatestValue(deviceID int64, metric, label string) (Latest, bool)
  // LatestLabels reads the newest committed value of every label of a metric.
  func (s *Store) LatestLabels(deviceID int64, metric string) []Latest
  // LatestByDevice reads the newest value of every series of a device from the database.
  func (s *Store) LatestByDevice(ctx context.Context, deviceID int64) ([]Latest, error)
  ```

  `hub/ingest`（计划 3）

  ```go
  // Hub accepts agent connections; it is an http.Handler mounted on /ws/agent.
  type Hub struct { /* … */ }
  // Options configures New.
  type Options struct {
  	Store          *store.Store
  	Clock          clock.Clock
  	ReportInterval time.Duration
  	HubVersion     string
  	OnReport       func(deviceID int64, tsMS int64, samples []*ovpv1.Sample)
  	OnProbe        func(deviceID int64, r *ovpv1.ProbeResult)
  	OnStatus       func(deviceID int64, online bool)
  }
  // Online reports whether the device has a live connection.
  func (h *Hub) Online(deviceID int64) bool
  // NewToken returns a random token "<prefix><43 base64url characters>" and
  // its hash; only the hash is stored.
  func NewToken(prefix string) (plain string, hash string)
  ```

  `hub/store`（本计划 Task 2）

  ```go
  // InventoryItem is one device_inventory row.
  type InventoryItem struct {
  	Kind      string // hardware | netinfo
  	JSON      string
  	UpdatedAt int64
  }

  func (s *Store) GetInventory(ctx context.Context, deviceID int64) ([]InventoryItem, error)

  // FiringAlertCounts returns the number of unresolved alerts per device.
  func (s *Store) FiringAlertCounts(ctx context.Context) (map[int64]int, error)
  ```

  `hub/auth`（本计划 Task 4）

  ```go
  // Role is a user role. Roles are ordered viewer < operator < admin.
  type Role string

  const (
  	RoleViewer   Role = "viewer"
  	RoleOperator Role = "operator"
  	RoleAdmin    Role = "admin"
  )

  // Valid reports whether r is one of the three known roles.
  func (r Role) Valid() bool
  ```

  `hub/api`（本计划 Task 10）

  ```go
  func badRequest(message string) error

  // WriteJSON writes v as JSON with the given status.
  func WriteJSON(w http.ResponseWriter, status int, v any)

  // list is the envelope of every list response.
  type list[T any] struct {
  	Items      []T     `json:"items"`
  	NextCursor *string `json:"next_cursor"`
  }

  // newList wraps items (never encoding null for an empty list) without a next page.
  func newList[T any](items []T) list[T]

  // pathID parses a positive integer path wildcard; anything else is a 404.
  func pathID(r *http.Request, name string) (int64, error)

  // rangeParams reads ?from= and ?to= (Unix ms). Defaults: to = now, from = to − 1 h.
  func rangeParams(r *http.Request, nowMS int64) (from, to int64, err error)

  // Deps is everything the API needs from the rest of the hub.
  type Deps struct {
  	Store  *store.Store
  	Ingest *ingest.Hub
  	Bus    *stream.Bus
  	Secret *secret.Box
  	Clock  clock.Clock
  	Config *config.Config
  }

  // HandlerFunc is a route handler; a returned error is rendered by Handle.
  type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

  // Route describes one registered API route.
  type Route struct {
  	Pattern string    // e.g. "GET /api/v1/devices/{id}"
  	Min     auth.Role // lowest role allowed; empty for public routes
  	Public  bool
  }

  // ingestAPI is the part of *ingest.Hub the handlers use; tests replace it.
  type ingestAPI interface {
  	Online(deviceID int64) bool
  	PushConfig(deviceID int64)
  	RefreshHardware(deviceID int64) bool
  	Disconnect(deviceID int64, code int)
  }

  // Server is the hub's HTTP API.
  type Server struct {
  	d    Deps
  	mux  *http.ServeMux
  	auth *auth.Service
  	sse  *stream.SSE
  	ing  ingestAPI

  	setupDone atomic.Bool

  	mu         sync.Mutex
  	routes     []Route
  	fallback   http.Handler
  	onSecurity func(title, body string)
  }

  // registrars lets each handlers_*.go file add its routes from init()
  // without editing New.
  var registrars []func(*Server)

  // Handle registers a route with role checking, auditing and uniform error
  // handling; pattern looks like "GET /api/v1/rules". The caller must hold at
  // least role min. State-changing requests that succeed without the handler
  // calling Audit are audited automatically as "http.<method>".
  func (s *Server) Handle(pattern string, min auth.Role, h HandlerFunc)

  // fakeIngest stands in for *ingest.Hub and records what the handlers ask of it.
  type fakeIngest struct {
  	mu           sync.Mutex
  	online       map[int64]bool
  	pushed       []int64
  	refreshed    []int64
  	disconnected []string // "<device>:<code>"
  }

  func (f *fakeIngest) Online(id int64) bool

  func (f *fakeIngest) setOnline(id int64, on bool)

  type env struct {
  	srv *Server
  	h   http.Handler
  	st  *store.Store
  	clk *clock.Fake
  	bus *stream.Bus
  	ing *fakeIngest
  	cfg *config.Config
  	dir string
  	seq int
  }

  // actor is a user the tests send requests as: a cookie session or an API token.
  type actor struct {
  	id     int64
  	name   string
  	cookie string
  	token  string
  }

  // newEnv is newBareEnv plus one administrator, so the setup gate is open.
  func newEnv(t *testing.T, tweak ...func(*config.Config)) *env

  // actor creates a fresh user with the role and a cookie session for it.
  func (e *env) actor(t *testing.T, role auth.Role) *actor

  // do is newReq followed by send.
  func (e *env) do(t *testing.T, a *actor, method, path string, body any) *httptest.ResponseRecorder

  func wantStatus(t *testing.T, rec *httptest.ResponseRecorder, status int)

  func wantError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string)

  // decode unmarshals a response body into T, failing on unknown fields so
  // that a test notices fields it does not know about.
  func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T
  ```

- Produces（后续任务依赖的名字与类型；实现见各步骤的完整代码）:

  `hub/api/handlers_devices_read.go`

  ```go
  type deviceJSON struct {
  	ID           int64    `json:"id"`
  	Name         string   `json:"name"`
  	Group        string   `json:"group"`
  	Note         string   `json:"note"`
  	Hostname     string   `json:"hostname"`
  	OS           string   `json:"os"`
  	Arch         string   `json:"arch"`
  	Platform     string   `json:"platform"`
  	Kernel       string   `json:"kernel"`
  	AgentVersion string   `json:"agent_version"`
  	InstallType  string   `json:"install_type"`
  	Unsupported  []string `json:"unsupported"`
  	LastSeen     int64    `json:"last_seen"`
  	LastIP       string   `json:"last_ip"`
  	CreatedAt    int64    `json:"created_at"`
  	Online       bool     `json:"online"`
  	Status       string   `json:"status"`
  }
  func (s *Server) toDeviceJSON(d *store.Device) deviceJSON
  func (s *Server) deviceFromPath(r *http.Request) (*store.Device, error)
  ```

  `hub/api/handlers_devices_read_test.go`

  ```go
  func (e *env) addDevice(t *testing.T, name, group string) int64
  func (e *env) exec(t *testing.T, query string, args ...any)
  ```

**路由与行为**（全部 viewer）

- `GET /api/v1/overview` → `{summary, groups, devices}`。`summary` 是汇总数字（`total`、`online`、`offline`、`never_connected`、`firing_alerts`、`failing_probes`），`groups` 是出现过的分组名，`devices` 每项带 `online`（来自 `ingest.Online`）、`status`、最新的 `cpu`、`mem`、`disk_max`、`rx_bps`、`tx_bps`、`uptime`、探测总数与失败数、触发中的告警数。关键指标读计划 3 的内存缓存（`LatestValue`、`LatestLabels`），离线设备这些字段一律为 `null`——离线后的旧数值不该被当成现状显示。
- `GET /api/v1/devices/{id}` → `{device, latest}`，`latest` 是该设备每个序列的最新值（`LatestByDevice`，读库）。
- `GET /api/v1/devices/{id}/series` → 该设备的序列列表，每项 `{metric, label, last_ts, last_value}`。
- `GET /api/v1/devices/{id}/metrics?metric=&label=&from=&to=`：`metric` 可重复、至少一个、最多 20 个，每个都要通过 `validate.MetricName`；不带 `label` 参数表示全部标签，带了（哪怕是空串）表示只要这个标签；`from`/`to` 是 Unix 毫秒，缺省为最近 1 小时。响应 `{from, to, series: [{device_id, metric, label, points: [{ts, avg, max}]}]}`。分辨率由计划 3 的 `QueryRange` 按时间跨度自行选择。
- `GET /api/v1/metrics?metric=&label=&from=&to=&device=`：跨设备的**同一个**指标（`metric` 必须恰好一个），`device` 可重复，不带表示全部设备。
- `GET /api/v1/devices/{id}/inventory` → `{hardware, hardware_updated_at, netinfo, netinfo_updated_at}`；`hardware`、`netinfo` 是采集端上报的 JSON 原样透传（`json.RawMessage`），没有上报过时四个字段为 `null`。
- 设备不存在一律 `404 not_found`；参数不合法 `400 bad_request`。
- 指标名用 `proto/metrics` 的常量，不写字面量。

- [ ] **Step 1: 写失败的测试**

创建 `hub/api/handlers_devices_read_test.go`：

```go
package api

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// addDevice creates a device directly in the store.
func (e *env) addDevice(t *testing.T, name, group string) int64 {
	t.Helper()
	_, hash := ingest.NewToken("ovp_dev_")
	id, err := e.st.CreateDevice(context.Background(), name, group, hash, "")
	if err != nil {
		t.Fatalf("create device: %v", err)
	}
	return id
}

// exec runs raw SQL through the store's writer (for tables this package only reads).
func (e *env) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	err := e.st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(query, args...)
		return err
	})
	if err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}

// addSamples stores samples and waits for the batch to be committed.
func (e *env) addSamples(t *testing.T, points ...store.SamplePoint) {
	t.Helper()
	e.st.AppendSamples(points)
	if err := e.st.Flush(context.Background()); err != nil {
		t.Fatalf("flush samples: %v", err)
	}
}

func TestOverview(t *testing.T) {
	e := newEnv(t)
	viewer := e.actor(t, auth.RoleViewer)
	now := e.clk.Now().UnixMilli()

	rec := e.do(t, viewer, "GET", "/api/v1/overview", nil)
	wantStatus(t, rec, 200)
	if got := decode[overviewJSON](t, rec); got.Summary.Total != 0 || got.Devices == nil || got.Groups == nil || len(got.Devices) != 0 {
		t.Fatalf("empty overview = %+v", got)
	}

	web := e.addDevice(t, "web-1", "prod")
	db := e.addDevice(t, "db-1", "prod")
	e.addDevice(t, "spare", "")
	lab := e.addDevice(t, "lab-1", "lab")
	e.ing.setOnline(web, true)
	e.exec(t, `UPDATE devices SET last_seen = ?, last_ip = '203.0.113.5', hostname = 'web-1.local' WHERE id = ?`, now, web)
	e.exec(t, `UPDATE devices SET last_seen = ? WHERE id IN (?, ?)`, now-600_000, db, lab)
	for _, dev := range []int64{web, db} {
		e.addSamples(t,
			store.SamplePoint{DeviceID: dev, Metric: "cpu.usage", TS: now, Value: 12.5},
			store.SamplePoint{DeviceID: dev, Metric: "mem.usage", TS: now, Value: 40},
			store.SamplePoint{DeviceID: dev, Metric: "disk.usage", Label: "/", TS: now, Value: 30},
			store.SamplePoint{DeviceID: dev, Metric: "disk.usage", Label: "/data", TS: now, Value: 81},
			store.SamplePoint{DeviceID: dev, Metric: "net.rx_bps", TS: now, Value: 1000},
			store.SamplePoint{DeviceID: dev, Metric: "net.rx_bps", Label: "eth0", TS: now, Value: 999},
			store.SamplePoint{DeviceID: dev, Metric: "net.tx_bps", TS: now, Value: 2000},
			store.SamplePoint{DeviceID: dev, Metric: "uptime", TS: now, Value: 86400},
		)
	}
	// web: 3 probes (one failing, one disabled-and-failing, one unknown); db: one passing.
	e.exec(t, `INSERT INTO probes (device_id, name, kind, target, enabled, last_ok, created_at) VALUES
		(?, 'a', 'tcp', 'h:1', 1, 0, 1), (?, 'b', 'tcp', 'h:2', 0, 0, 1), (?, 'c', 'tcp', 'h:3', 1, NULL, 1), (?, 'd', 'tcp', 'h:4', 1, 1, 1)`,
		web, web, web, db)
	e.exec(t, `INSERT INTO alerts (device_id, key, kind, severity, title, detail, fired_at, resolved_at) VALUES
		(?, 'k1', 'metric', 'warning', 't', 'd', 1, NULL), (?, 'k2', 'offline', 'critical', 't', 'd', 1, NULL), (?, 'k3', 'metric', 'warning', 't', 'd', 1, 2)`,
		web, db, db)

	rec = e.do(t, viewer, "GET", "/api/v1/overview", nil)
	wantStatus(t, rec, 200)
	got := decode[overviewJSON](t, rec)
	if want := (overviewSummaryJSON{Total: 4, Online: 1, Offline: 2, NeverConnected: 1, FiringAlerts: 2, FailingProbes: 1}); got.Summary != want {
		t.Fatalf("summary = %+v; want %+v", got.Summary, want)
	}
	if !reflect.DeepEqual(got.Groups, []string{"lab", "prod"}) {
		t.Fatalf("groups = %v", got.Groups)
	}
	byName := map[string]deviceSummaryJSON{}
	for _, d := range got.Devices {
		byName[d.Name] = d
	}
	w := byName["web-1"]
	if !w.Online || w.Status != "online" || w.Group != "prod" || w.LastIP != "203.0.113.5" || w.Hostname != "web-1.local" || w.LastSeen != now ||
		w.CPU == nil || *w.CPU != 12.5 || *w.Mem != 40 || *w.DiskMax != 81 || *w.RxBps != 1000 || *w.TxBps != 2000 || *w.Uptime != 86400 ||
		w.ProbesTotal != 2 || w.ProbesFailing != 1 || w.AlertsFiring != 1 {
		t.Fatalf("web-1 = %+v", w)
	}
	d := byName["db-1"]
	if d.Online || d.Status != "offline" || d.CPU != nil || d.Mem != nil || d.DiskMax != nil || d.RxBps != nil || d.Uptime != nil ||
		d.ProbesTotal != 1 || d.ProbesFailing != 0 || d.AlertsFiring != 1 {
		t.Fatalf("db-1 (offline: metrics must be null) = %+v", d)
	}
	if s := byName["spare"]; s.Status != "never" || s.LastSeen != 0 || s.Online {
		t.Fatalf("spare = %+v", s)
	}
}

type deviceDetailJSON struct {
	Device deviceJSON   `json:"device"`
	Latest []latestJSON `json:"latest"`
}

func TestGetDeviceAndSeries(t *testing.T) {
	e := newEnv(t)
	viewer := e.actor(t, auth.RoleViewer)
	now := e.clk.Now().UnixMilli()
	id := e.addDevice(t, "web-1", "prod")
	e.exec(t, `UPDATE devices SET note = 'rack 3', hostname = 'h', os = 'linux', arch = 'amd64', platform = 'ubuntu 24.04',
		kernel = '6.8.0', agent_version = '0.1.0', install_type = 'binary', unsupported = '["diskio.busy"]', last_seen = ?, last_ip = '10.0.0.5' WHERE id = ?`, now, id)

	path := fmt.Sprintf("/api/v1/devices/%d", id)
	rec := e.do(t, viewer, "GET", path, nil)
	wantStatus(t, rec, 200)
	got := decode[deviceDetailJSON](t, rec)
	want := deviceJSON{ID: id, Name: "web-1", Group: "prod", Note: "rack 3", Hostname: "h", OS: "linux", Arch: "amd64",
		Platform: "ubuntu 24.04", Kernel: "6.8.0", AgentVersion: "0.1.0", InstallType: "binary",
		Unsupported: []string{"diskio.busy"}, LastSeen: now, LastIP: "10.0.0.5", CreatedAt: got.Device.CreatedAt, Status: "offline"}
	if !reflect.DeepEqual(got.Device, want) || got.Device.CreatedAt == 0 {
		t.Fatalf("device = %+v\nwant     %+v", got.Device, want)
	}
	if got.Latest == nil || len(got.Latest) != 0 {
		t.Fatalf("latest = %v; want an empty array", got.Latest)
	}

	e.addSamples(t,
		store.SamplePoint{DeviceID: id, Metric: "cpu.usage", TS: now, Value: 7},
		store.SamplePoint{DeviceID: id, Metric: "disk.usage", Label: "/", TS: now, Value: 55},
	)
	e.ing.setOnline(id, true)
	got = decode[deviceDetailJSON](t, e.do(t, viewer, "GET", path, nil))
	if !got.Device.Online || got.Device.Status != "online" {
		t.Fatalf("online device = %+v", got.Device)
	}
	if !reflect.DeepEqual(got.Latest, []latestJSON{{"cpu.usage", "", now, 7}, {"disk.usage", "/", now, 55}}) {
		t.Fatalf("latest = %+v", got.Latest)
	}

	rec = e.do(t, viewer, "GET", path+"/series", nil)
	wantStatus(t, rec, 200)
	series := decode[list[seriesInfoJSON]](t, rec)
	if !reflect.DeepEqual(series.Items, []seriesInfoJSON{{"cpu.usage", "", now, 7}, {"disk.usage", "/", now, 55}}) || series.NextCursor != nil {
		t.Fatalf("series = %+v", series)
	}

	wantError(t, e.do(t, viewer, "GET", "/api/v1/devices/999", nil), 404, "not_found")
	wantError(t, e.do(t, viewer, "GET", "/api/v1/devices/abc", nil), 404, "not_found")
	wantError(t, e.do(t, viewer, "GET", "/api/v1/devices/999/series", nil), 404, "not_found")
}

func TestDeviceMetrics(t *testing.T) {
	e := newEnv(t)
	viewer := e.actor(t, auth.RoleViewer)
	now := e.clk.Now().UnixMilli()
	id := e.addDevice(t, "web-1", "")
	e.addSamples(t,
		store.SamplePoint{DeviceID: id, Metric: "cpu.usage", TS: now - 60_000, Value: 10},
		store.SamplePoint{DeviceID: id, Metric: "cpu.usage", TS: now - 30_000, Value: 20},
		store.SamplePoint{DeviceID: id, Metric: "cpu.usage", TS: now - 2*3600_000, Value: 99}, // outside the default hour
		store.SamplePoint{DeviceID: id, Metric: "net.rx_bps", TS: now - 30_000, Value: 500},
		store.SamplePoint{DeviceID: id, Metric: "net.rx_bps", Label: "eth0", TS: now - 30_000, Value: 400},
	)
	base := fmt.Sprintf("/api/v1/devices/%d/metrics", id)

	rec := e.do(t, viewer, "GET", base+"?metric=cpu.usage", nil)
	wantStatus(t, rec, 200)
	got := decode[metricsJSON](t, rec)
	if got.To != now || got.From != now-3600_000 || len(got.Series) != 1 {
		t.Fatalf("default range = %+v", got)
	}
	s := got.Series[0]
	if s.DeviceID != id || s.Metric != "cpu.usage" || s.Label != "" ||
		!reflect.DeepEqual(s.Points, []metricPointJSON{{now - 60_000, 10, 10}, {now - 30_000, 20, 20}}) {
		t.Fatalf("series = %+v", s)
	}

	// Several metrics, every label.
	got = decode[metricsJSON](t, e.do(t, viewer, "GET", base+"?metric=cpu.usage&metric=net.rx_bps", nil))
	if len(got.Series) != 3 {
		t.Fatalf("%d series; want 3 (cpu, net total, net eth0)", len(got.Series))
	}
	// label= (empty) selects the unlabeled series only; label=eth0 that interface only.
	got = decode[metricsJSON](t, e.do(t, viewer, "GET", base+"?metric=net.rx_bps&label=", nil))
	if len(got.Series) != 1 || got.Series[0].Label != "" || got.Series[0].Points[0].Avg != 500 {
		t.Fatalf("label= : %+v", got.Series)
	}
	got = decode[metricsJSON](t, e.do(t, viewer, "GET", base+"?metric=net.rx_bps&label=eth0", nil))
	if len(got.Series) != 1 || got.Series[0].Label != "eth0" {
		t.Fatalf("label=eth0 : %+v", got.Series)
	}
	// Explicit range without samples: the store may omit the series or return
	// it empty, but "series" and "points" are always arrays, never null.
	got = decode[metricsJSON](t, e.do(t, viewer, "GET", fmt.Sprintf("%s?metric=cpu.usage&from=%d&to=%d", base, now-10_000, now), nil))
	if got.From != now-10_000 || got.To != now || got.Series == nil {
		t.Fatalf("empty range = %+v", got)
	}
	for _, s := range got.Series {
		if s.Points == nil || len(s.Points) != 0 {
			t.Fatalf("empty range returned points: %+v", s)
		}
	}

	for name, q := range map[string]string{
		"no metric":       "",
		"bad metric name": "?metric=CPU%20usage",
		"from after to":   "?metric=cpu.usage&from=20&to=10",
		"bad from":        "?metric=cpu.usage&from=yesterday",
	} {
		if rec := e.do(t, viewer, "GET", base+q, nil); rec.Code != 400 {
			t.Errorf("%s: status = %d; want 400", name, rec.Code)
		}
	}
	many := "?"
	for i := 0; i < 21; i++ {
		many += fmt.Sprintf("metric=m%d&", i)
	}
	wantError(t, e.do(t, viewer, "GET", base+many, nil), 400, "bad_request")
	wantError(t, e.do(t, viewer, "GET", "/api/v1/devices/999/metrics?metric=cpu.usage", nil), 404, "not_found")
}

func TestCrossDeviceMetrics(t *testing.T) {
	e := newEnv(t)
	viewer := e.actor(t, auth.RoleViewer)
	now := e.clk.Now().UnixMilli()
	a, b := e.addDevice(t, "a", ""), e.addDevice(t, "b", "")
	e.addSamples(t,
		store.SamplePoint{DeviceID: a, Metric: "cpu.usage", TS: now - 1000, Value: 1},
		store.SamplePoint{DeviceID: b, Metric: "cpu.usage", TS: now - 1000, Value: 2},
	)

	rec := e.do(t, viewer, "GET", "/api/v1/metrics?metric=cpu.usage", nil)
	wantStatus(t, rec, 200)
	got := decode[metricsJSON](t, rec)
	ids := map[int64]float64{}
	for _, s := range got.Series {
		ids[s.DeviceID] = s.Points[0].Avg
	}
	if !reflect.DeepEqual(ids, map[int64]float64{a: 1, b: 2}) {
		t.Fatalf("all devices: %v", ids)
	}

	got = decode[metricsJSON](t, e.do(t, viewer, "GET", fmt.Sprintf("/api/v1/metrics?metric=cpu.usage&device=%d", b), nil))
	if len(got.Series) != 1 || got.Series[0].DeviceID != b {
		t.Fatalf("device filter: %+v", got.Series)
	}
	got = decode[metricsJSON](t, e.do(t, viewer, "GET", fmt.Sprintf("/api/v1/metrics?metric=cpu.usage&device=%d&device=%d&label=", a, b), nil))
	if len(got.Series) != 2 {
		t.Fatalf("two devices: %+v", got.Series)
	}

	wantError(t, e.do(t, viewer, "GET", "/api/v1/metrics", nil), 400, "bad_request")
	wantError(t, e.do(t, viewer, "GET", "/api/v1/metrics?metric=cpu.usage&metric=mem.usage", nil), 400, "bad_request")
	wantError(t, e.do(t, viewer, "GET", "/api/v1/metrics?metric=cpu.usage&device=x", nil), 400, "bad_request")
}

func TestDeviceInventory(t *testing.T) {
	e := newEnv(t)
	viewer := e.actor(t, auth.RoleViewer)
	id := e.addDevice(t, "web-1", "")
	path := fmt.Sprintf("/api/v1/devices/%d/inventory", id)

	rec := e.do(t, viewer, "GET", path, nil)
	wantStatus(t, rec, 200)
	type inv struct {
		Hardware          map[string]any `json:"hardware"`
		HardwareUpdatedAt *int64         `json:"hardware_updated_at"`
		NetInfo           map[string]any `json:"netinfo"`
		NetInfoUpdatedAt  *int64         `json:"netinfo_updated_at"`
	}
	if got := decode[inv](t, rec); got.Hardware != nil || got.HardwareUpdatedAt != nil || got.NetInfo != nil || got.NetInfoUpdatedAt != nil {
		t.Fatalf("empty inventory = %+v", got)
	}

	ctx := context.Background()
	if err := e.st.SaveInventory(ctx, id, "hardware", []byte(`{"cpu":{"model":"Intel N100","cores":4}}`)); err != nil {
		t.Fatal(err)
	}
	if err := e.st.SaveInventory(ctx, id, "netinfo", []byte(`{"private_ips":["192.168.1.10"],"public_ip":"203.0.113.5"}`)); err != nil {
		t.Fatal(err)
	}
	got := decode[inv](t, e.do(t, viewer, "GET", path, nil))
	if got.Hardware["cpu"].(map[string]any)["model"] != "Intel N100" || got.HardwareUpdatedAt == nil || *got.HardwareUpdatedAt == 0 ||
		got.NetInfo["public_ip"] != "203.0.113.5" || got.NetInfoUpdatedAt == nil {
		t.Fatalf("inventory = %+v", got)
	}
	wantError(t, e.do(t, viewer, "GET", "/api/v1/devices/999/inventory", nil), 404, "not_found")
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/api/`

Expected: 编译失败（被测代码还不存在），输出类似：

```
hub/api/handlers_devices_read_test.go:54:19: undefined: overviewJSON
hub/api/handlers_devices_read_test.go:87:16: undefined: overviewJSON
hub/api/handlers_devices_read_test.go:88:14: undefined: overviewSummaryJSON
...
FAIL	github.com/tsix2019/omniviewplus/hub/api [build failed]
```

- [ ] **Step 3: 写实现**

创建 `hub/api/handlers_devices_read.go`：

```go
package api

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/proto/metrics"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

func init() { registrars = append(registrars, (*Server).registerDeviceReadRoutes) }

func (s *Server) registerDeviceReadRoutes() {
	s.Handle("GET /api/v1/overview", auth.RoleViewer, s.handleOverview)
	s.Handle("GET /api/v1/devices/{id}", auth.RoleViewer, s.handleGetDevice)
	s.Handle("GET /api/v1/devices/{id}/series", auth.RoleViewer, s.handleDeviceSeries)
	s.Handle("GET /api/v1/devices/{id}/metrics", auth.RoleViewer, s.handleDeviceMetrics)
	s.Handle("GET /api/v1/metrics", auth.RoleViewer, s.handleMetrics)
	s.Handle("GET /api/v1/devices/{id}/inventory", auth.RoleViewer, s.handleDeviceInventory)
}

const maxMetricsPerQuery = 20

// deviceJSON is the Device schema.
type deviceJSON struct {
	ID           int64    `json:"id"`
	Name         string   `json:"name"`
	Group        string   `json:"group"`
	Note         string   `json:"note"`
	Hostname     string   `json:"hostname"`
	OS           string   `json:"os"`
	Arch         string   `json:"arch"`
	Platform     string   `json:"platform"`
	Kernel       string   `json:"kernel"`
	AgentVersion string   `json:"agent_version"`
	InstallType  string   `json:"install_type"`
	Unsupported  []string `json:"unsupported"`
	LastSeen     int64    `json:"last_seen"`
	LastIP       string   `json:"last_ip"`
	CreatedAt    int64    `json:"created_at"`
	Online       bool     `json:"online"`
	Status       string   `json:"status"`
}

// deviceStatus derives online and status ("online" | "offline" | "never").
func (s *Server) deviceStatus(d *store.Device) (bool, string) {
	switch {
	case s.ing.Online(d.ID):
		return true, "online"
	case d.LastSeen == 0:
		return false, "never"
	}
	return false, "offline"
}

func (s *Server) toDeviceJSON(d *store.Device) deviceJSON {
	online, status := s.deviceStatus(d)
	uns := d.Unsupported
	if uns == nil {
		uns = []string{}
	}
	return deviceJSON{
		ID: d.ID, Name: d.Name, Group: d.Group, Note: d.Note, Hostname: d.Hostname, OS: d.OS, Arch: d.Arch,
		Platform: d.Platform, Kernel: d.Kernel, AgentVersion: d.AgentVersion, InstallType: d.InstallType,
		Unsupported: uns, LastSeen: d.LastSeen, LastIP: d.LastIP, CreatedAt: d.CreatedAt,
		Online: online, Status: status,
	}
}

// deviceSummaryJSON is the DeviceSummary schema.
type deviceSummaryJSON struct {
	ID            int64    `json:"id"`
	Name          string   `json:"name"`
	Group         string   `json:"group"`
	Note          string   `json:"note"`
	Hostname      string   `json:"hostname"`
	OS            string   `json:"os"`
	Arch          string   `json:"arch"`
	Platform      string   `json:"platform"`
	AgentVersion  string   `json:"agent_version"`
	LastIP        string   `json:"last_ip"`
	LastSeen      int64    `json:"last_seen"`
	Online        bool     `json:"online"`
	Status        string   `json:"status"`
	CPU           *float64 `json:"cpu"`
	Mem           *float64 `json:"mem"`
	DiskMax       *float64 `json:"disk_max"`
	RxBps         *float64 `json:"rx_bps"`
	TxBps         *float64 `json:"tx_bps"`
	Uptime        *float64 `json:"uptime"`
	ProbesTotal   int      `json:"probes_total"`
	ProbesFailing int      `json:"probes_failing"`
	AlertsFiring  int      `json:"alerts_firing"`
}

type overviewSummaryJSON struct {
	Total          int `json:"total"`
	Online         int `json:"online"`
	Offline        int `json:"offline"`
	NeverConnected int `json:"never_connected"`
	FiringAlerts   int `json:"firing_alerts"`
	FailingProbes  int `json:"failing_probes"`
}

type overviewJSON struct {
	Summary overviewSummaryJSON `json:"summary"`
	Groups  []string            `json:"groups"`
	Devices []deviceSummaryJSON `json:"devices"`
}

// latestOf reads one cached latest value; nil when the series does not exist.
func (s *Server) latestOf(deviceID int64, metric, label string) *float64 {
	l, ok := s.d.Store.LatestValue(deviceID, metric, label)
	if !ok {
		return nil
	}
	v := l.Value
	return &v
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	devices, err := s.d.Store.ListDevices(ctx)
	if err != nil {
		return err
	}
	probes, err := s.d.Store.ListProbes(ctx, 0)
	if err != nil {
		return err
	}
	alerts, err := s.d.Store.FiringAlertCounts(ctx)
	if err != nil {
		return err
	}
	probesTotal, probesFailing := map[int64]int{}, map[int64]int{}
	for _, p := range probes {
		if !p.Enabled {
			continue
		}
		probesTotal[p.DeviceID]++
		if p.LastOK != nil && !*p.LastOK {
			probesFailing[p.DeviceID]++
		}
	}

	out := overviewJSON{Groups: []string{}, Devices: make([]deviceSummaryJSON, 0, len(devices))}
	groups := map[string]bool{}
	for i := range devices {
		d := &devices[i]
		online, status := s.deviceStatus(d)
		row := deviceSummaryJSON{
			ID: d.ID, Name: d.Name, Group: d.Group, Note: d.Note, Hostname: d.Hostname, OS: d.OS, Arch: d.Arch,
			Platform: d.Platform, AgentVersion: d.AgentVersion, LastIP: d.LastIP, LastSeen: d.LastSeen,
			Online: online, Status: status,
			ProbesTotal: probesTotal[d.ID], ProbesFailing: probesFailing[d.ID], AlertsFiring: alerts[d.ID],
		}
		if online { // stale numbers of an offline device would mislead
			row.CPU = s.latestOf(d.ID, metrics.CPUUsage, "")
			row.Mem = s.latestOf(d.ID, metrics.MemUsage, "")
			row.RxBps = s.latestOf(d.ID, metrics.NetRxBPS, "")
			row.TxBps = s.latestOf(d.ID, metrics.NetTxBPS, "")
			row.Uptime = s.latestOf(d.ID, metrics.Uptime, "")
			for _, l := range s.d.Store.LatestLabels(d.ID, metrics.DiskUsage) {
				if v := l.Value; row.DiskMax == nil || v > *row.DiskMax {
					row.DiskMax = &v
				}
			}
		}
		out.Devices = append(out.Devices, row)

		out.Summary.Total++
		switch status {
		case "online":
			out.Summary.Online++
		case "offline":
			out.Summary.Offline++
		default:
			out.Summary.NeverConnected++
		}
		out.Summary.FiringAlerts += row.AlertsFiring
		out.Summary.FailingProbes += row.ProbesFailing
		if d.Group != "" && !groups[d.Group] {
			groups[d.Group] = true
			out.Groups = append(out.Groups, d.Group)
		}
	}
	sort.Strings(out.Groups)
	WriteJSON(w, http.StatusOK, out)
	return nil
}

type latestJSON struct {
	Metric string  `json:"metric"`
	Label  string  `json:"label"`
	TS     int64   `json:"ts"`
	Value  float64 `json:"value"`
}

// deviceFromPath loads the device named by the {id} wildcard.
func (s *Server) deviceFromPath(r *http.Request) (*store.Device, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return nil, err
	}
	return s.d.Store.GetDevice(r.Context(), id)
}

func (s *Server) handleGetDevice(w http.ResponseWriter, r *http.Request) error {
	d, err := s.deviceFromPath(r)
	if err != nil {
		return err
	}
	latest, err := s.d.Store.LatestByDevice(r.Context(), d.ID)
	if err != nil {
		return err
	}
	items := make([]latestJSON, 0, len(latest))
	for _, l := range latest {
		items = append(items, latestJSON{Metric: l.Metric, Label: l.Label, TS: l.TS, Value: l.Value})
	}
	WriteJSON(w, http.StatusOK, map[string]any{"device": s.toDeviceJSON(d), "latest": items})
	return nil
}

type seriesInfoJSON struct {
	Metric    string  `json:"metric"`
	Label     string  `json:"label"`
	LastTS    int64   `json:"last_ts"`
	LastValue float64 `json:"last_value"`
}

func (s *Server) handleDeviceSeries(w http.ResponseWriter, r *http.Request) error {
	d, err := s.deviceFromPath(r)
	if err != nil {
		return err
	}
	latest, err := s.d.Store.LatestByDevice(r.Context(), d.ID)
	if err != nil {
		return err
	}
	items := make([]seriesInfoJSON, 0, len(latest))
	for _, l := range latest {
		items = append(items, seriesInfoJSON{Metric: l.Metric, Label: l.Label, LastTS: l.TS, LastValue: l.Value})
	}
	WriteJSON(w, http.StatusOK, newList(items))
	return nil
}

type metricPointJSON struct {
	TS  int64   `json:"ts"`
	Avg float64 `json:"avg"`
	Max float64 `json:"max"`
}

type metricSeriesJSON struct {
	DeviceID int64             `json:"device_id"`
	Metric   string            `json:"metric"`
	Label    string            `json:"label"`
	Points   []metricPointJSON `json:"points"`
}

type metricsJSON struct {
	From   int64              `json:"from"`
	To     int64              `json:"to"`
	Series []metricSeriesJSON `json:"series"`
}

// labelParam distinguishes "no label parameter" (nil: every label) from
// "label=" (pointer to "": the unlabeled series).
func labelParam(r *http.Request) *string {
	vs, ok := r.URL.Query()["label"]
	if !ok || len(vs) == 0 {
		return nil
	}
	return &vs[0]
}

func metricNames(r *http.Request, max int) ([]string, error) {
	names := r.URL.Query()["metric"]
	if len(names) == 0 || len(names) > max {
		return nil, badRequest("metric is required (at most " + strconv.Itoa(max) + ")")
	}
	for _, n := range names {
		if !validate.MetricName(n) {
			return nil, badRequest("invalid metric name")
		}
	}
	return names, nil
}

func (s *Server) writeMetrics(w http.ResponseWriter, r *http.Request, deviceIDs []int64, metrics []string) error {
	from, to, err := rangeParams(r, s.d.Clock.Now().UnixMilli())
	if err != nil {
		return err
	}
	data, err := s.d.Store.QueryRange(r.Context(), deviceIDs, metrics, labelParam(r), from, to)
	if err != nil {
		return err
	}
	out := metricsJSON{From: from, To: to, Series: make([]metricSeriesJSON, 0, len(data))}
	for _, sd := range data {
		pts := make([]metricPointJSON, 0, len(sd.Points))
		for _, p := range sd.Points {
			pts = append(pts, metricPointJSON{TS: p.TS, Avg: p.Avg, Max: p.Max})
		}
		out.Series = append(out.Series, metricSeriesJSON{DeviceID: sd.DeviceID, Metric: sd.Metric, Label: sd.Label, Points: pts})
	}
	WriteJSON(w, http.StatusOK, out)
	return nil
}

func (s *Server) handleDeviceMetrics(w http.ResponseWriter, r *http.Request) error {
	d, err := s.deviceFromPath(r)
	if err != nil {
		return err
	}
	metrics, err := metricNames(r, maxMetricsPerQuery)
	if err != nil {
		return err
	}
	return s.writeMetrics(w, r, []int64{d.ID}, metrics)
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) error {
	metrics, err := metricNames(r, 1)
	if err != nil {
		return err
	}
	var ids []int64
	for _, raw := range r.URL.Query()["device"] {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			return badRequest("device must be a device id")
		}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		devices, err := s.d.Store.ListDevices(r.Context())
		if err != nil {
			return err
		}
		for _, d := range devices {
			ids = append(ids, d.ID)
		}
	}
	return s.writeMetrics(w, r, ids, metrics)
}

type inventoryJSON struct {
	Hardware          json.RawMessage `json:"hardware"`
	HardwareUpdatedAt *int64          `json:"hardware_updated_at"`
	NetInfo           json.RawMessage `json:"netinfo"`
	NetInfoUpdatedAt  *int64          `json:"netinfo_updated_at"`
}

func (s *Server) handleDeviceInventory(w http.ResponseWriter, r *http.Request) error {
	d, err := s.deviceFromPath(r)
	if err != nil {
		return err
	}
	items, err := s.d.Store.GetInventory(r.Context(), d.ID)
	if err != nil {
		return err
	}
	out := inventoryJSON{Hardware: json.RawMessage("null"), NetInfo: json.RawMessage("null")}
	for _, it := range items {
		if !json.Valid([]byte(it.JSON)) {
			continue
		}
		at := it.UpdatedAt
		switch it.Kind {
		case "hardware":
			out.Hardware, out.HardwareUpdatedAt = json.RawMessage(it.JSON), &at
		case "netinfo":
			out.NetInfo, out.NetInfoUpdatedAt = json.RawMessage(it.JSON), &at
		}
	}
	WriteJSON(w, http.StatusOK, out)
	return nil
}
```

- [ ] **Step 4: 运行测试，确认通过**

Run: `go test ./hub/api/`

Expected: `ok  	github.com/tsix2019/omniviewplus/hub/api	<耗时>`，没有 `FAIL`。

Run: `go vet ./hub/api/`

Expected: 没有任何输出。

- [ ] **Step 5: 提交**

```bash
git add hub/api/handlers_devices_read_test.go hub/api/handlers_devices_read.go
git commit -m "feat(api): add overview, device, series, metrics and inventory routes"
```

---

### Task 13: 接口：设备管理与接入令牌

设备和接入令牌的管理接口（全部 operator）。新建设备和轮换令牌时返回一次性明文令牌和两条安装命令。

**Files:**
- Create: `hub/api/handlers_devices_write.go`
- Test: `hub/api/handlers_devices_write_test.go`

**Interfaces:**
- Consumes（本任务用到的已有接口，签名与文档注释原样列出）:

  `proto/ovp/v1`（计划 1）

  ```go
  type Hello struct {
  	Protocol           uint32
  	AgentVersion       string
  	InstallType        string
  	Hostname           string
  	Os                 string
  	Arch               string
  	Platform           string
  	Kernel             string
  	UnsupportedMetrics []string
  	NameHint           string
  }
  // Hand-written protocol constants shared by the agent and the hub.
  // This file is not generated; scripts/gen.sh leaves it alone.
  const (
  	Subprotocol = "ovp.v1"
  	ProtocolVersion = 1

  	CloseProtocol    = 4001 // incompatible protocol version
  	CloseBadToken    = 4003 // invalid token
  	CloseReplaced    = 4008 // replaced by a newer connection of the same device
  	CloseRateLimited = 4029 // rate limited

  	PingInterval = 25 * time.Second
  	PingTimeout  = 10 * time.Second

  	HeaderEnroll      = "X-OVP-Enroll"
  	HeaderFingerprint = "X-OVP-Fingerprint"
  )
  ```

  `proto/validate`（计划 1）

  ```go
  // CleanString removes control characters and truncates to max bytes.
  func CleanString(s string, max int) string
  ```

  `hub/config`（计划 3）

  ```go
  type Retention struct{ Raw, M1, H1, Alerts, Audit time.Duration }
  type Backup struct {
  	Dir      string
  	Interval time.Duration // 0 disables scheduled backups
  	Keep     int
  }
  type Update struct {
  	Check        bool
  	GitHubMirror string
  }
  type Config struct {
  	Listen         string
  	DataDir        string
  	PublicURL      string
  	TLSCert        string
  	TLSKey         string
  	TrustedProxies []netip.Prefix
  	ReportInterval time.Duration
  	Retention      Retention
  	MinFreeMB      int
  	Backup         Backup
  	MasterKey      string
  	Update         Update
  	LogLevel       string
  	ConfigFile     string
  }
  ```

  `hub/store`（计划 3）

  ```go
  var (
  	ErrNotFound = errors.New("store: not found")
  	ErrClosed   = errors.New("store: closed")
  )
  type Store struct { /* … */ }
  // Reader returns the read-only connection pool.
  func (s *Store) Reader() *sql.DB
  type Device struct {
  	ID                                   int64
  	Name, Group, Note                    string
  	Fingerprint                          string
  	Hostname, OS, Arch, Platform, Kernel string
  	AgentVersion, InstallType            string
  	Unsupported                          []string
  	LastSeen                             int64 // Unix milliseconds
  	LastIP                               string
  	CreatedAt                            int64
  }
  func (s *Store) CreateDevice(ctx context.Context, name, group, tokenHash, fingerprint string) (int64, error)
  func (s *Store) DeviceByTokenHash(ctx context.Context, tokenHash string) (*Device, error)
  func (s *Store) GetDevice(ctx context.Context, id int64) (*Device, error)
  // ForgetDevice drops the cached series of a device. Code that deletes a
  // device calls it after the delete has been committed.
  func (s *Store) ForgetDevice(deviceID int64)
  ```

  `hub/ingest`（计划 3）

  ```go
  // Token prefixes.
  const (
  	PrefixDevice = "ovp_dev_"
  	PrefixEnroll = "ovp_enr_"
  	PrefixAPI    = "ovp_pat_"
  )
  // Hub accepts agent connections; it is an http.Handler mounted on /ws/agent.
  type Hub struct { /* … */ }
  // Options configures New.
  type Options struct {
  	Store          *store.Store
  	Clock          clock.Clock
  	ReportInterval time.Duration
  	HubVersion     string
  	OnReport       func(deviceID int64, tsMS int64, samples []*ovpv1.Sample)
  	OnProbe        func(deviceID int64, r *ovpv1.ProbeResult)
  	OnStatus       func(deviceID int64, online bool)
  }
  // RefreshHardware asks the device for a fresh inventory; false when it is offline.
  func (h *Hub) RefreshHardware(deviceID int64) bool
  // Disconnect closes the device's connection with the given WebSocket close
  // code (after its token was rotated or the device was deleted).
  func (h *Hub) Disconnect(deviceID int64, code int)
  // NewToken returns a random token "<prefix><43 base64url characters>" and
  // its hash; only the hash is stored.
  func NewToken(prefix string) (plain string, hash string)
  // HashToken returns the SHA-256 of plain in hexadecimal.
  func HashToken(plain string) string
  ```

  `hub/store`（本计划 Task 2）

  ```go
  // EnrollTokenRow is the management view of one enroll_tokens row (the hash is never read back).
  type EnrollTokenRow struct {
  	ID        int64
  	Name      string
  	Group     string
  	ExpiresAt *int64 // nil never expires
  	MaxUses   int    // 0 unlimited
  	Uses      int
  	CreatedAt int64
  }

  func (s *Store) CreateEnrollToken(ctx context.Context, name, tokenHash, group string, expiresAt *int64, maxUses int, nowMS int64) (int64, error)

  func (s *Store) ListEnrollTokens(ctx context.Context) ([]EnrollTokenRow, error)

  func (s *Store) DeleteEnrollToken(ctx context.Context, id int64) error

  // UpdateDeviceMeta changes name, group and/or note; nil leaves a field untouched.
  func (s *Store) UpdateDeviceMeta(ctx context.Context, id int64, name, group, note *string) error

  func (s *Store) SetDeviceTokenHash(ctx context.Context, id int64, tokenHash string) error

  // DeleteDevice removes the device together with its samples and probe
  // results. Series, probes, inventory and alerts follow through ON DELETE
  // CASCADE; the sample and probe-result tables have no foreign keys, so they
  // are cleared explicitly first.
  func (s *Store) DeleteDevice(ctx context.Context, id int64) error
  ```

  `hub/auth`（本计划 Task 4）

  ```go
  // Role is a user role. Roles are ordered viewer < operator < admin.
  type Role string

  const (
  	RoleViewer   Role = "viewer"
  	RoleOperator Role = "operator"
  	RoleAdmin    Role = "admin"
  )
  ```

  `hub/api`（本计划 Task 10）

  ```go
  func badRequest(message string) error

  // WriteJSON writes v as JSON with the given status.
  func WriteJSON(w http.ResponseWriter, status int, v any)

  // DecodeJSON reads a JSON request body into v. It requires
  // Content-Type: application/json, caps the body at 1 MiB, rejects unknown
  // fields and trailing data, and returns errors built with Error.
  func DecodeJSON(r *http.Request, v any) error

  // list is the envelope of every list response.
  type list[T any] struct {
  	Items      []T     `json:"items"`
  	NextCursor *string `json:"next_cursor"`
  }

  // newList wraps items (never encoding null for an empty list) without a next page.
  func newList[T any](items []T) list[T]

  // pathID parses a positive integer path wildcard; anything else is a 404.
  func pathID(r *http.Request, name string) (int64, error)

  func (s *Server) publicURL() string

  // IsHTTPS reports whether the client reached the hub over TLS: directly, or
  // through a trusted reverse proxy that said so (see NoteForwardedProto). The
  // X-Forwarded-Proto header itself is never consulted here, so a client that
  // is not a trusted proxy cannot influence the answer.
  func IsHTTPS(r *http.Request) bool

  // Deps is everything the API needs from the rest of the hub.
  type Deps struct {
  	Store  *store.Store
  	Ingest *ingest.Hub
  	Bus    *stream.Bus
  	Secret *secret.Box
  	Clock  clock.Clock
  	Config *config.Config
  }

  // HandlerFunc is a route handler; a returned error is rendered by Handle.
  type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

  // Route describes one registered API route.
  type Route struct {
  	Pattern string    // e.g. "GET /api/v1/devices/{id}"
  	Min     auth.Role // lowest role allowed; empty for public routes
  	Public  bool
  }

  // ingestAPI is the part of *ingest.Hub the handlers use; tests replace it.
  type ingestAPI interface {
  	Online(deviceID int64) bool
  	PushConfig(deviceID int64)
  	RefreshHardware(deviceID int64) bool
  	Disconnect(deviceID int64, code int)
  }

  // Server is the hub's HTTP API.
  type Server struct {
  	d    Deps
  	mux  *http.ServeMux
  	auth *auth.Service
  	sse  *stream.SSE
  	ing  ingestAPI

  	setupDone atomic.Bool

  	mu         sync.Mutex
  	routes     []Route
  	fallback   http.Handler
  	onSecurity func(title, body string)
  }

  // registrars lets each handlers_*.go file add its routes from init()
  // without editing New.
  var registrars []func(*Server)

  // Handle registers a route with role checking, auditing and uniform error
  // handling; pattern looks like "GET /api/v1/rules". The caller must hold at
  // least role min. State-changing requests that succeed without the handler
  // calling Audit are audited automatically as "http.<method>".
  func (s *Server) Handle(pattern string, min auth.Role, h HandlerFunc)

  // Audit appends an audit log entry attributed to the caller of r. action
  // looks like "device.create", target like "device:12"; detail is marshalled
  // to JSON and must not contain secrets (nil becomes {}).
  func (s *Server) Audit(r *http.Request, action, target string, detail any)

  // fakeIngest stands in for *ingest.Hub and records what the handlers ask of it.
  type fakeIngest struct {
  	mu           sync.Mutex
  	online       map[int64]bool
  	pushed       []int64
  	refreshed    []int64
  	disconnected []string // "<device>:<code>"
  }

  func (f *fakeIngest) RefreshHardware(id int64) bool

  func (f *fakeIngest) Disconnect(id int64, code int)

  func (f *fakeIngest) setOnline(id int64, on bool)

  type env struct {
  	srv *Server
  	h   http.Handler
  	st  *store.Store
  	clk *clock.Fake
  	bus *stream.Bus
  	ing *fakeIngest
  	cfg *config.Config
  	dir string
  	seq int
  }

  // actor is a user the tests send requests as: a cookie session or an API token.
  type actor struct {
  	id     int64
  	name   string
  	cookie string
  	token  string
  }

  // newEnv is newBareEnv plus one administrator, so the setup gate is open.
  func newEnv(t *testing.T, tweak ...func(*config.Config)) *env

  // actor creates a fresh user with the role and a cookie session for it.
  func (e *env) actor(t *testing.T, role auth.Role) *actor

  // tokenActor creates a fresh user with the role and an API token of the scope.
  func (e *env) tokenActor(t *testing.T, role auth.Role, scope string) *actor

  // newReq builds a request the way the web panel would send it: JSON body,
  // and for state-changing methods the Content-Type and Origin headers the
  // CSRF rule asks for. a may be nil for an anonymous request.
  func (e *env) newReq(t *testing.T, a *actor, method, path string, body any) *http.Request

  // send runs the request through the full handler chain and checks the
  // response against openapi.yaml.
  func (e *env) send(t *testing.T, req *http.Request) *httptest.ResponseRecorder

  // do is newReq followed by send.
  func (e *env) do(t *testing.T, a *actor, method, path string, body any) *httptest.ResponseRecorder

  func wantStatus(t *testing.T, rec *httptest.ResponseRecorder, status int)

  func wantError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string)

  // decode unmarshals a response body into T, failing on unknown fields so
  // that a test notices fields it does not know about.
  func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T

  // lastAudit returns the newest audit entry.
  func (e *env) lastAudit(t *testing.T) store.AuditEntry

  // wantAudit checks the newest audit entry.
  func (e *env) wantAudit(t *testing.T, action, target, username string)
  ```

  `hub/api`（本计划 Task 12）

  ```go
  // deviceJSON is the Device schema.
  type deviceJSON struct {
  	ID           int64    `json:"id"`
  	Name         string   `json:"name"`
  	Group        string   `json:"group"`
  	Note         string   `json:"note"`
  	Hostname     string   `json:"hostname"`
  	OS           string   `json:"os"`
  	Arch         string   `json:"arch"`
  	Platform     string   `json:"platform"`
  	Kernel       string   `json:"kernel"`
  	AgentVersion string   `json:"agent_version"`
  	InstallType  string   `json:"install_type"`
  	Unsupported  []string `json:"unsupported"`
  	LastSeen     int64    `json:"last_seen"`
  	LastIP       string   `json:"last_ip"`
  	CreatedAt    int64    `json:"created_at"`
  	Online       bool     `json:"online"`
  	Status       string   `json:"status"`
  }

  func (s *Server) toDeviceJSON(d *store.Device) deviceJSON

  // deviceFromPath loads the device named by the {id} wildcard.
  func (s *Server) deviceFromPath(r *http.Request) (*store.Device, error)

  // addDevice creates a device directly in the store.
  func (e *env) addDevice(t *testing.T, name, group string) int64
  ```

- Produces（后续任务依赖的名字与类型；实现见各步骤的完整代码）:

  `hub/api/handlers_devices_write.go`

  ```go
  const (
  	maxNameLen  = 64
  	maxGroupLen = 64
  	maxNoteLen  = 512
  )
  func cleanText(field, v string, min, max int) (string, error)
  ```

**路由与行为**

- `POST /api/v1/devices`：请求 `{name, group?, note?}` → `201 {device, token, install: {sh, ps1}}`。令牌由 `ingest.NewToken(ingest.PrefixDevice)` 生成，库里只存哈希；设备名重复 → `409 conflict`。
- `PATCH /api/v1/devices/{id}`：`{name?, group?, note?}`，缺省的字段不改 → `200` 设备对象。
- `DELETE /api/v1/devices/{id}` → `204`。删库之后依次调用 `store.ForgetDevice(id)`（清计划 3 的序列缓存）和 `ingest.Disconnect(id, ovpv1.CloseBadToken)`（规格 19.2 的要求）。
- `POST /api/v1/devices/{id}/rotate-token` → `200 {token, install}`；同样在换哈希之后调用 `ForgetDevice` 和 `Disconnect`，旧连接立即被 4003 关闭。
- `POST /api/v1/devices/{id}/inventory/refresh` → `200 {sent: bool}`，`sent` 是 `ingest.RefreshHardware` 的返回值（设备不在线时为 `false`）。
- `GET /api/v1/enroll-tokens` → 列表（不含明文）；`POST /api/v1/enroll-tokens`：`{name, group?, expires_at?, max_uses?}` → `201 {enroll_token, token, install}`；`DELETE /api/v1/enroll-tokens/{id}` → `204`。
- 文本字段先经 `validate.CleanString` 去控制字符：名称和分组最长 64、备注最长 512（按字符计），清洗后名称为空 → `400`。
- 安装命令的服务端地址：配置了 `public_url` 就用它（去掉末尾的 `/`），否则用本次请求的协议加 `Host`。因为这个地址会被拼进 shell 命令，`Host` 必须匹配 `^[A-Za-z0-9.\-:\[\]]+$`，否则 `400` 并提示设置 `public_url`。
- 命令格式与计划 7 的安装脚本约定一致：

  ```
  curl -fsSL <base>/install.sh | sh -s -- --hub <base> --token <t>
  & ([scriptblock]::Create((irm <base>/install.ps1))) -Hub <base> -Token <t>
  ```

  接入令牌把 `--token`/`-Token` 换成 `--enroll-token`/`-EnrollToken`。
- 审计的 `detail` 只记名称等非敏感字段，令牌明文和哈希都不记。

- [ ] **Step 1: 写失败的测试**

创建 `hub/api/handlers_devices_write_test.go`：

```go
package api

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/store"
)

type deviceCreatedJSON struct {
	Device  deviceJSON  `json:"device"`
	Token   string      `json:"token"`
	Install installJSON `json:"install"`
}

type deviceTokenJSON struct {
	Token   string      `json:"token"`
	Install installJSON `json:"install"`
}

func TestCreateDevice(t *testing.T) {
	e := newEnv(t)
	op := e.actor(t, auth.RoleOperator)

	rec := e.do(t, op, "POST", "/api/v1/devices", map[string]string{"name": "  web-1 ", "group": "prod", "note": "rack 3"})
	wantStatus(t, rec, 201)
	got := decode[deviceCreatedJSON](t, rec)
	if got.Device.Name != "web-1" || got.Device.Group != "prod" || got.Device.Note != "rack 3" || got.Device.Status != "never" || got.Device.Online {
		t.Fatalf("device = %+v", got.Device)
	}
	if !strings.HasPrefix(got.Token, "ovp_dev_") || len(got.Token) != 51 {
		t.Fatalf("token = %q", got.Token)
	}
	// The agent can authenticate with this token: its hash is what the store holds.
	if d, err := e.st.DeviceByTokenHash(context.Background(), ingest.HashToken(got.Token)); err != nil || d.ID != got.Device.ID {
		t.Fatalf("DeviceByTokenHash = %+v, %v", d, err)
	}
	wantSh := "curl -fsSL http://hub.test/install.sh | sh -s -- --hub http://hub.test --token " + got.Token
	wantPs := "& ([scriptblock]::Create((irm http://hub.test/install.ps1))) -Hub http://hub.test -Token " + got.Token
	if got.Install.Sh != wantSh || got.Install.Ps1 != wantPs {
		t.Fatalf("install = %+v", got.Install)
	}
	e.wantAudit(t, "device.create", fmt.Sprintf("device:%d", got.Device.ID), op.name)
	if strings.Contains(e.lastAudit(t).Detail, got.Token) {
		t.Fatal("the device token was written to the audit log")
	}

	for name, body := range map[string]map[string]string{
		"empty name":    {"name": "   "},
		"long name":     {"name": strings.Repeat("n", 65)},
		"long group":    {"name": "x", "group": strings.Repeat("g", 65)},
		"long note":     {"name": "x", "note": strings.Repeat("n", 513)},
		"unknown field": {"name": "x", "token": "mine"},
	} {
		if rec := e.do(t, op, "POST", "/api/v1/devices", body); rec.Code != 400 {
			t.Errorf("%s: status = %d; want 400", name, rec.Code)
		}
	}
	// 64 Chinese characters are 64 characters, not 192.
	wantStatus(t, e.do(t, op, "POST", "/api/v1/devices", map[string]string{"name": strings.Repeat("机", 64)}), 201)
}

func TestInstallCommandsUsePublicURL(t *testing.T) {
	e := newEnv(t, func(c *config.Config) { c.PublicURL = "https://mon.example.com/" })
	op := e.actor(t, auth.RoleOperator)
	got := decode[deviceCreatedJSON](t, e.do(t, op, "POST", "/api/v1/devices", map[string]string{"name": "a"}))
	if !strings.HasPrefix(got.Install.Sh, "curl -fsSL https://mon.example.com/install.sh | sh -s -- --hub https://mon.example.com --token ovp_dev_") {
		t.Fatalf("sh = %q", got.Install.Sh)
	}
}

func TestInstallCommandsRejectUnsafeHost(t *testing.T) {
	e := newEnv(t)
	req := e.newReq(t, e.tokenActor(t, auth.RoleOperator, "write"), "POST", "/api/v1/devices", map[string]string{"name": "a"})
	req.Host = "hub.test;rm -rf /"
	wantError(t, e.send(t, req), 400, "bad_request")
}

func TestPatchDevice(t *testing.T) {
	e := newEnv(t)
	op := e.actor(t, auth.RoleOperator)
	id := e.addDevice(t, "web-1", "prod")
	path := fmt.Sprintf("/api/v1/devices/%d", id)

	rec := e.do(t, op, "PATCH", path, map[string]string{"name": "web-01", "note": "moved"})
	wantStatus(t, rec, 200)
	if d := decode[deviceJSON](t, rec); d.Name != "web-01" || d.Group != "prod" || d.Note != "moved" {
		t.Fatalf("device = %+v", d)
	}
	e.wantAudit(t, "device.update", fmt.Sprintf("device:%d", id), op.name)

	// An empty string clears group and note; name cannot be emptied.
	rec = e.do(t, op, "PATCH", path, map[string]string{"group": "", "note": ""})
	if d := decode[deviceJSON](t, rec); d.Group != "" || d.Note != "" || d.Name != "web-01" {
		t.Fatalf("device = %+v", d)
	}
	wantError(t, e.do(t, op, "PATCH", path, map[string]string{"name": ""}), 400, "bad_request")
	wantError(t, e.do(t, op, "PATCH", path, map[string]string{}), 400, "bad_request")
	wantError(t, e.do(t, op, "PATCH", "/api/v1/devices/999", map[string]string{"name": "x"}), 404, "not_found")
}

func TestDeleteDevice(t *testing.T) {
	e := newEnv(t)
	op := e.actor(t, auth.RoleOperator)
	id := e.addDevice(t, "web-1", "")
	path := fmt.Sprintf("/api/v1/devices/%d", id)

	wantStatus(t, e.do(t, op, "DELETE", path, nil), 204)
	if _, err := e.st.GetDevice(context.Background(), id); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("device still present: %v", err)
	}
	if !reflect.DeepEqual(e.ing.disconnected, []string{fmt.Sprintf("%d:4003", id)}) {
		t.Fatalf("disconnects = %v", e.ing.disconnected)
	}
	e.wantAudit(t, "device.delete", fmt.Sprintf("device:%d", id), op.name)
	wantError(t, e.do(t, op, "DELETE", path, nil), 404, "not_found")
}

func TestRotateDeviceToken(t *testing.T) {
	e := newEnv(t)
	op := e.actor(t, auth.RoleOperator)
	created := decode[deviceCreatedJSON](t, e.do(t, op, "POST", "/api/v1/devices", map[string]string{"name": "web-1"}))
	id := created.Device.ID

	rec := e.do(t, op, "POST", fmt.Sprintf("/api/v1/devices/%d/rotate-token", id), nil)
	wantStatus(t, rec, 200)
	got := decode[deviceTokenJSON](t, rec)
	if got.Token == created.Token || !strings.HasPrefix(got.Token, "ovp_dev_") || !strings.HasSuffix(got.Install.Sh, "--token "+got.Token) {
		t.Fatalf("rotated = %+v", got)
	}
	ctx := context.Background()
	if _, err := e.st.DeviceByTokenHash(ctx, ingest.HashToken(created.Token)); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("the old token still works")
	}
	if d, err := e.st.DeviceByTokenHash(ctx, ingest.HashToken(got.Token)); err != nil || d.ID != id {
		t.Fatalf("the new token does not resolve: %v", err)
	}
	if !reflect.DeepEqual(e.ing.disconnected, []string{fmt.Sprintf("%d:4003", id)}) {
		t.Fatalf("disconnects = %v", e.ing.disconnected)
	}
	e.wantAudit(t, "device.rotate_token", fmt.Sprintf("device:%d", id), op.name)
	wantError(t, e.do(t, op, "POST", "/api/v1/devices/999/rotate-token", nil), 404, "not_found")
}

func TestRefreshInventory(t *testing.T) {
	e := newEnv(t)
	op := e.actor(t, auth.RoleOperator)
	id := e.addDevice(t, "web-1", "")
	path := fmt.Sprintf("/api/v1/devices/%d/inventory/refresh", id)

	rec := e.do(t, op, "POST", path, nil)
	wantStatus(t, rec, 200)
	if decode[map[string]bool](t, rec)["sent"] {
		t.Fatal("sent = true for an offline device")
	}
	e.ing.setOnline(id, true)
	if !decode[map[string]bool](t, e.do(t, op, "POST", path, nil))["sent"] {
		t.Fatal("sent = false for an online device")
	}
	if !reflect.DeepEqual(e.ing.refreshed, []int64{id, id}) {
		t.Fatalf("refresh calls = %v", e.ing.refreshed)
	}
	e.wantAudit(t, "device.inventory_refresh", fmt.Sprintf("device:%d", id), op.name)
	wantError(t, e.do(t, op, "POST", "/api/v1/devices/999/inventory/refresh", nil), 404, "not_found")
}

type enrollCreatedJSON struct {
	EnrollToken enrollTokenJSON `json:"enroll_token"`
	Token       string          `json:"token"`
	Install     installJSON     `json:"install"`
}

func TestEnrollTokens(t *testing.T) {
	e := newEnv(t)
	op := e.actor(t, auth.RoleOperator)

	rec := e.do(t, op, "GET", "/api/v1/enroll-tokens", nil)
	wantStatus(t, rec, 200)
	if l := decode[list[enrollTokenJSON]](t, rec); l.Items == nil || len(l.Items) != 0 {
		t.Fatalf("empty list = %+v", l)
	}

	exp := e.clk.Now().Add(24 * time.Hour).UnixMilli()
	rec = e.do(t, op, "POST", "/api/v1/enroll-tokens", map[string]any{"name": "lab rollout", "group": "lab", "expires_at": exp, "max_uses": 20})
	wantStatus(t, rec, 201)
	got := decode[enrollCreatedJSON](t, rec)
	want := enrollTokenJSON{ID: got.EnrollToken.ID, Name: "lab rollout", Group: "lab", ExpiresAt: &exp, MaxUses: 20, Uses: 0, CreatedAt: e.clk.Now().UnixMilli()}
	if !reflect.DeepEqual(got.EnrollToken, want) {
		t.Fatalf("enroll token = %+v", got.EnrollToken)
	}
	if !strings.HasPrefix(got.Token, "ovp_enr_") || len(got.Token) != 51 {
		t.Fatalf("token = %q", got.Token)
	}
	wantSh := "curl -fsSL http://hub.test/install.sh | sh -s -- --hub http://hub.test --enroll-token " + got.Token
	wantPs := "& ([scriptblock]::Create((irm http://hub.test/install.ps1))) -Hub http://hub.test -EnrollToken " + got.Token
	if got.Install.Sh != wantSh || got.Install.Ps1 != wantPs {
		t.Fatalf("install = %+v", got.Install)
	}
	e.wantAudit(t, "enroll_token.create", fmt.Sprintf("enroll_token:%d", got.EnrollToken.ID), op.name)
	// The stored hash is the hash of the plain token (what the ingest side looks up).
	var hash string
	e.st.Reader().QueryRow(`SELECT token_hash FROM enroll_tokens WHERE id = ?`, got.EnrollToken.ID).Scan(&hash)
	if hash != ingest.HashToken(got.Token) {
		t.Fatal("stored hash does not match the issued token")
	}

	// Minimal request: never expires, unlimited uses.
	min := decode[enrollCreatedJSON](t, e.do(t, op, "POST", "/api/v1/enroll-tokens", map[string]any{"name": "open"}))
	if min.EnrollToken.ExpiresAt != nil || min.EnrollToken.MaxUses != 0 || min.EnrollToken.Group != "" {
		t.Fatalf("minimal = %+v", min.EnrollToken)
	}
	if l := decode[list[enrollTokenJSON]](t, e.do(t, op, "GET", "/api/v1/enroll-tokens", nil)); len(l.Items) != 2 || l.Items[0].Name != "lab rollout" {
		t.Fatalf("list = %+v", l)
	}

	for name, body := range map[string]map[string]any{
		"no name":       {"name": ""},
		"expired":       {"name": "x", "expires_at": e.clk.Now().UnixMilli()},
		"negative uses": {"name": "x", "max_uses": -1},
		"huge uses":     {"name": "x", "max_uses": 100001},
	} {
		if rec := e.do(t, op, "POST", "/api/v1/enroll-tokens", body); rec.Code != 400 {
			t.Errorf("%s: status = %d; want 400", name, rec.Code)
		}
	}

	path := fmt.Sprintf("/api/v1/enroll-tokens/%d", got.EnrollToken.ID)
	wantStatus(t, e.do(t, op, "DELETE", path, nil), 204)
	e.wantAudit(t, "enroll_token.delete", fmt.Sprintf("enroll_token:%d", got.EnrollToken.ID), op.name)
	wantError(t, e.do(t, op, "DELETE", path, nil), 404, "not_found")
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/api/`

Expected: 编译失败（被测代码还不存在），输出类似：

```
hub/api/handlers_devices_write_test.go:21:10: undefined: installJSON
hub/api/handlers_devices_write_test.go:26:10: undefined: installJSON
hub/api/handlers_devices_write_test.go:176:14: undefined: enrollTokenJSON
...
FAIL	github.com/tsix2019/omniviewplus/hub/api [build failed]
```

- [ ] **Step 3: 写实现**

创建 `hub/api/handlers_devices_write.go`：

```go
package api

import (
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/store"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

func init() { registrars = append(registrars, (*Server).registerDeviceWriteRoutes) }

func (s *Server) registerDeviceWriteRoutes() {
	s.Handle("POST /api/v1/devices", auth.RoleOperator, s.handleCreateDevice)
	s.Handle("PATCH /api/v1/devices/{id}", auth.RoleOperator, s.handlePatchDevice)
	s.Handle("DELETE /api/v1/devices/{id}", auth.RoleOperator, s.handleDeleteDevice)
	s.Handle("POST /api/v1/devices/{id}/rotate-token", auth.RoleOperator, s.handleRotateDeviceToken)
	s.Handle("POST /api/v1/devices/{id}/inventory/refresh", auth.RoleOperator, s.handleRefreshInventory)
	s.Handle("GET /api/v1/enroll-tokens", auth.RoleOperator, s.handleListEnrollTokens)
	s.Handle("POST /api/v1/enroll-tokens", auth.RoleOperator, s.handleCreateEnrollToken)
	s.Handle("DELETE /api/v1/enroll-tokens/{id}", auth.RoleOperator, s.handleDeleteEnrollToken)
}

const (
	maxNameLen  = 64
	maxGroupLen = 64
	maxNoteLen  = 512
)

// cleanText strips control characters and surrounding spaces and enforces a
// length in characters. min is 0 or 1.
func cleanText(field, v string, min, max int) (string, error) {
	v = strings.TrimSpace(validate.CleanString(v, 4*max))
	if n := utf8.RuneCountInString(v); n < min || n > max {
		return "", badRequest(fmt.Sprintf("%s must be %d to %d characters long", field, min, max))
	}
	return v, nil
}

// installJSON is the InstallCommands schema.
type installJSON struct {
	Sh  string `json:"sh"`
	Ps1 string `json:"ps1"`
}

var safeHostRe = regexp.MustCompile(`^[A-Za-z0-9.\-:\[\]]+$`)

// baseURL is the address agents should use: public_url when configured,
// otherwise the scheme and host of the current request.
func (s *Server) baseURL(r *http.Request) (string, error) {
	if p := strings.TrimRight(s.publicURL(), "/"); p != "" {
		return p, nil
	}
	host := r.Host
	if !safeHostRe.MatchString(host) { // the host ends up inside a shell command
		return "", badRequest("cannot derive the hub address from this request; set public_url")
	}
	if IsHTTPS(r) {
		return "https://" + host, nil
	}
	return "http://" + host, nil
}

// installCommands renders the one-line installers. flag is "token" or "enroll-token".
func installCommands(base, flag, token string) installJSON {
	psFlag := "Token"
	if flag == "enroll-token" {
		psFlag = "EnrollToken"
	}
	return installJSON{
		Sh:  fmt.Sprintf("curl -fsSL %s/install.sh | sh -s -- --hub %s --%s %s", base, base, flag, token),
		Ps1: fmt.Sprintf("& ([scriptblock]::Create((irm %s/install.ps1))) -Hub %s -%s %s", base, base, psFlag, token),
	}
}

func deviceTarget(id int64) string { return "device:" + strconv.FormatInt(id, 10) }

func (s *Server) handleCreateDevice(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Name  string `json:"name"`
		Group string `json:"group"`
		Note  string `json:"note"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		return err
	}
	name, err := cleanText("name", req.Name, 1, maxNameLen)
	if err != nil {
		return err
	}
	group, err := cleanText("group", req.Group, 0, maxGroupLen)
	if err != nil {
		return err
	}
	note, err := cleanText("note", req.Note, 0, maxNoteLen)
	if err != nil {
		return err
	}
	base, err := s.baseURL(r)
	if err != nil {
		return err
	}
	plain, hash := ingest.NewToken(ingest.PrefixDevice)
	id, err := s.d.Store.CreateDevice(r.Context(), name, group, hash, "")
	if err != nil {
		return err
	}
	if note != "" {
		if err := s.d.Store.UpdateDeviceMeta(r.Context(), id, nil, nil, &note); err != nil {
			return err
		}
	}
	d, err := s.d.Store.GetDevice(r.Context(), id)
	if err != nil {
		return err
	}
	s.Audit(r, "device.create", deviceTarget(id), map[string]any{"name": name, "group": group})
	WriteJSON(w, http.StatusCreated, map[string]any{
		"device":  s.toDeviceJSON(d),
		"token":   plain,
		"install": installCommands(base, "token", plain),
	})
	return nil
}

func (s *Server) handlePatchDevice(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var req struct {
		Name  *string `json:"name"`
		Group *string `json:"group"`
		Note  *string `json:"note"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		return err
	}
	changed := map[string]any{}
	for _, f := range []struct {
		field    string
		ptr      *string
		min, max int
	}{{"name", req.Name, 1, maxNameLen}, {"group", req.Group, 0, maxGroupLen}, {"note", req.Note, 0, maxNoteLen}} {
		if f.ptr == nil {
			continue
		}
		v, err := cleanText(f.field, *f.ptr, f.min, f.max)
		if err != nil {
			return err
		}
		*f.ptr = v
		changed[f.field] = v
	}
	if len(changed) == 0 {
		return badRequest("nothing to change: send name, group or note")
	}
	if err := s.d.Store.UpdateDeviceMeta(r.Context(), id, req.Name, req.Group, req.Note); err != nil {
		return err
	}
	d, err := s.d.Store.GetDevice(r.Context(), id)
	if err != nil {
		return err
	}
	s.Audit(r, "device.update", deviceTarget(id), changed)
	WriteJSON(w, http.StatusOK, s.toDeviceJSON(d))
	return nil
}

func (s *Server) handleDeleteDevice(w http.ResponseWriter, r *http.Request) error {
	d, err := s.deviceFromPath(r)
	if err != nil {
		return err
	}
	if err := s.d.Store.DeleteDevice(r.Context(), d.ID); err != nil {
		return err
	}
	s.d.Store.ForgetDevice(d.ID)
	s.ing.Disconnect(d.ID, ovpv1.CloseBadToken)
	s.Audit(r, "device.delete", deviceTarget(d.ID), map[string]any{"name": d.Name})
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) handleRotateDeviceToken(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	base, err := s.baseURL(r)
	if err != nil {
		return err
	}
	plain, hash := ingest.NewToken(ingest.PrefixDevice)
	if err := s.d.Store.SetDeviceTokenHash(r.Context(), id, hash); err != nil {
		return err
	}
	s.d.Store.ForgetDevice(id)
	s.ing.Disconnect(id, ovpv1.CloseBadToken)
	s.Audit(r, "device.rotate_token", deviceTarget(id), nil)
	WriteJSON(w, http.StatusOK, map[string]any{"token": plain, "install": installCommands(base, "token", plain)})
	return nil
}

func (s *Server) handleRefreshInventory(w http.ResponseWriter, r *http.Request) error {
	d, err := s.deviceFromPath(r)
	if err != nil {
		return err
	}
	sent := s.ing.RefreshHardware(d.ID)
	s.Audit(r, "device.inventory_refresh", deviceTarget(d.ID), map[string]any{"sent": sent})
	WriteJSON(w, http.StatusOK, map[string]bool{"sent": sent})
	return nil
}

// enrollTokenJSON is the EnrollToken schema.
type enrollTokenJSON struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Group     string `json:"group"`
	ExpiresAt *int64 `json:"expires_at"`
	MaxUses   int    `json:"max_uses"`
	Uses      int    `json:"uses"`
	CreatedAt int64  `json:"created_at"`
}

func toEnrollTokenJSON(t *store.EnrollTokenRow) enrollTokenJSON {
	return enrollTokenJSON{ID: t.ID, Name: t.Name, Group: t.Group, ExpiresAt: t.ExpiresAt, MaxUses: t.MaxUses, Uses: t.Uses, CreatedAt: t.CreatedAt}
}

func (s *Server) handleListEnrollTokens(w http.ResponseWriter, r *http.Request) error {
	toks, err := s.d.Store.ListEnrollTokens(r.Context())
	if err != nil {
		return err
	}
	items := make([]enrollTokenJSON, 0, len(toks))
	for i := range toks {
		items = append(items, toEnrollTokenJSON(&toks[i]))
	}
	WriteJSON(w, http.StatusOK, newList(items))
	return nil
}

func (s *Server) handleCreateEnrollToken(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Name      string `json:"name"`
		Group     string `json:"group"`
		ExpiresAt *int64 `json:"expires_at"`
		MaxUses   int    `json:"max_uses"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		return err
	}
	name, err := cleanText("name", req.Name, 1, maxNameLen)
	if err != nil {
		return err
	}
	group, err := cleanText("group", req.Group, 0, maxGroupLen)
	if err != nil {
		return err
	}
	now := s.d.Clock.Now().UnixMilli()
	if req.ExpiresAt != nil && *req.ExpiresAt <= now {
		return badRequest("expires_at must be in the future")
	}
	if req.MaxUses < 0 || req.MaxUses > 100000 {
		return badRequest("max_uses must be between 0 and 100000")
	}
	base, err := s.baseURL(r)
	if err != nil {
		return err
	}
	plain, hash := ingest.NewToken(ingest.PrefixEnroll)
	id, err := s.d.Store.CreateEnrollToken(r.Context(), name, hash, group, req.ExpiresAt, req.MaxUses, now)
	if err != nil {
		return err
	}
	s.Audit(r, "enroll_token.create", "enroll_token:"+strconv.FormatInt(id, 10), map[string]any{"name": name, "group": group, "max_uses": req.MaxUses})
	WriteJSON(w, http.StatusCreated, map[string]any{
		"enroll_token": enrollTokenJSON{ID: id, Name: name, Group: group, ExpiresAt: req.ExpiresAt, MaxUses: req.MaxUses, CreatedAt: now},
		"token":        plain,
		"install":      installCommands(base, "enroll-token", plain),
	})
	return nil
}

func (s *Server) handleDeleteEnrollToken(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := s.d.Store.DeleteEnrollToken(r.Context(), id); err != nil {
		return err
	}
	s.Audit(r, "enroll_token.delete", "enroll_token:"+strconv.FormatInt(id, 10), nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}
```

- [ ] **Step 4: 运行测试，确认通过**

Run: `go test ./hub/api/`

Expected: `ok  	github.com/tsix2019/omniviewplus/hub/api	<耗时>`，没有 `FAIL`。

Run: `go vet ./hub/api/`

Expected: 没有任何输出。

- [ ] **Step 5: 提交**

```bash
git add hub/api/handlers_devices_write_test.go hub/api/handlers_devices_write.go
git commit -m "feat(api): add device management and enroll token routes"
```

---

### Task 14: 接口：探测

探测定义的增删改查和探测历史。每次变更后调用 `ingest.PushConfig(deviceID)`，接入层据此把最新的探测清单重新下发给在线的采集端。

**Files:**
- Create: `hub/api/handlers_probes.go`
- Test: `hub/api/handlers_probes_test.go`

**Interfaces:**
- Consumes（本任务用到的已有接口，签名与文档注释原样列出）:

  `proto/ovp/v1`（计划 1）

  ```go
  type ProbeSpec struct {
  	Id           int64
  	Kind         string
  	Target       string
  	IntervalSec  uint32
  	TimeoutSec   uint32
  	Expect       string
  	ExpectStatus uint32
  }
  ```

  `proto/validate`（计划 1）

  ```go
  const (
  	MinProbeIntervalSec, MaxProbeIntervalSec = 10, 3600
  	MinProbeTimeoutSec, MaxProbeTimeoutSec   = 1, 30
  )
  // ProbeSpec rejects out-of-range values; callers fill in defaults first
  // (interval 60, timeout 10).
  func ProbeSpec(p *ovpv1.ProbeSpec) error
  ```

  `hub/store`（计划 3）

  ```go
  type Store struct { /* … */ }
  type Probe struct {
  	ID, DeviceID            int64
  	Name, Kind, Target      string
  	IntervalSec, TimeoutSec int
  	Expect                  string
  	ExpectStatus            int
  	Severity                string
  	Enabled                 bool
  	LastOK                  *bool
  	LastCheckedAt           int64
  }
  // ListProbes returns the probes of one device, or of all devices when deviceID is 0.
  func (s *Store) ListProbes(ctx context.Context, deviceID int64) ([]Probe, error)
  ```

  `hub/store`（本计划 Task 2）

  ```go
  func (s *Store) GetProbe(ctx context.Context, id int64) (*Probe, error)

  // CreateProbe inserts p (ID, LastOK and LastCheckedAt are ignored) and returns the new id.
  func (s *Store) CreateProbe(ctx context.Context, p Probe, nowMS int64) (int64, error)

  // UpdateProbe overwrites the editable columns of probe p.ID. The last result
  // is reset because it belonged to the previous definition.
  func (s *Store) UpdateProbe(ctx context.Context, p Probe) error

  // DeleteProbe removes the probe and its stored results.
  func (s *Store) DeleteProbe(ctx context.Context, id int64) error

  // ProbePoint is one point of a probe history. For raw results Total is 1 and
  // OKCount is 0 or 1; for hourly aggregates Detail is empty.
  type ProbePoint struct {
  	TS        int64
  	OKCount   int
  	Total     int
  	LatencyMS float64
  	Detail    string
  }

  // ProbeHistory returns results with fromMS <= ts <= toMS, oldest first.
  // Ranges up to 6 hours read probe_results_raw (resolution "raw"), longer
  // ranges read probe_results_1h (resolution "1h").
  func (s *Store) ProbeHistory(ctx context.Context, probeID, fromMS, toMS int64) (points []ProbePoint, resolution string, err error)
  ```

  `hub/auth`（本计划 Task 4）

  ```go
  // Role is a user role. Roles are ordered viewer < operator < admin.
  type Role string

  const (
  	RoleViewer   Role = "viewer"
  	RoleOperator Role = "operator"
  	RoleAdmin    Role = "admin"
  )
  ```

  `hub/auth`（本计划 Task 5）

  ```go
  // LockedError is returned by Login while the IP address or user name is locked out.
  type LockedError struct {
  	Until time.Time
  	JustLocked bool
  }

  func (e *LockedError) Error() string
  ```

  `hub/api`（本计划 Task 10）

  ```go
  // apiError is the error type produced by Error and rendered by Handle.
  type apiError struct {
  	Status  int
  	Code    string
  	Message string
  }

  func (e *apiError) Error() string

  func badRequest(message string) error

  // WriteJSON writes v as JSON with the given status.
  func WriteJSON(w http.ResponseWriter, status int, v any)

  // DecodeJSON reads a JSON request body into v. It requires
  // Content-Type: application/json, caps the body at 1 MiB, rejects unknown
  // fields and trailing data, and returns errors built with Error.
  func DecodeJSON(r *http.Request, v any) error

  // list is the envelope of every list response.
  type list[T any] struct {
  	Items      []T     `json:"items"`
  	NextCursor *string `json:"next_cursor"`
  }

  // newList wraps items (never encoding null for an empty list) without a next page.
  func newList[T any](items []T) list[T]

  // pathID parses a positive integer path wildcard; anything else is a 404.
  func pathID(r *http.Request, name string) (int64, error)

  // rangeParams reads ?from= and ?to= (Unix ms). Defaults: to = now, from = to − 1 h.
  func rangeParams(r *http.Request, nowMS int64) (from, to int64, err error)

  // Deps is everything the API needs from the rest of the hub.
  type Deps struct {
  	Store  *store.Store
  	Ingest *ingest.Hub
  	Bus    *stream.Bus
  	Secret *secret.Box
  	Clock  clock.Clock
  	Config *config.Config
  }

  // HandlerFunc is a route handler; a returned error is rendered by Handle.
  type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

  // Route describes one registered API route.
  type Route struct {
  	Pattern string    // e.g. "GET /api/v1/devices/{id}"
  	Min     auth.Role // lowest role allowed; empty for public routes
  	Public  bool
  }

  // ingestAPI is the part of *ingest.Hub the handlers use; tests replace it.
  type ingestAPI interface {
  	Online(deviceID int64) bool
  	PushConfig(deviceID int64)
  	RefreshHardware(deviceID int64) bool
  	Disconnect(deviceID int64, code int)
  }

  // Server is the hub's HTTP API.
  type Server struct {
  	d    Deps
  	mux  *http.ServeMux
  	auth *auth.Service
  	sse  *stream.SSE
  	ing  ingestAPI

  	setupDone atomic.Bool

  	mu         sync.Mutex
  	routes     []Route
  	fallback   http.Handler
  	onSecurity func(title, body string)
  }

  // registrars lets each handlers_*.go file add its routes from init()
  // without editing New.
  var registrars []func(*Server)

  // Handle registers a route with role checking, auditing and uniform error
  // handling; pattern looks like "GET /api/v1/rules". The caller must hold at
  // least role min. State-changing requests that succeed without the handler
  // calling Audit are audited automatically as "http.<method>".
  func (s *Server) Handle(pattern string, min auth.Role, h HandlerFunc)

  // Audit appends an audit log entry attributed to the caller of r. action
  // looks like "device.create", target like "device:12"; detail is marshalled
  // to JSON and must not contain secrets (nil becomes {}).
  func (s *Server) Audit(r *http.Request, action, target string, detail any)

  // fakeIngest stands in for *ingest.Hub and records what the handlers ask of it.
  type fakeIngest struct {
  	mu           sync.Mutex
  	online       map[int64]bool
  	pushed       []int64
  	refreshed    []int64
  	disconnected []string // "<device>:<code>"
  }

  func (f *fakeIngest) PushConfig(id int64)

  type env struct {
  	srv *Server
  	h   http.Handler
  	st  *store.Store
  	clk *clock.Fake
  	bus *stream.Bus
  	ing *fakeIngest
  	cfg *config.Config
  	dir string
  	seq int
  }

  // actor is a user the tests send requests as: a cookie session or an API token.
  type actor struct {
  	id     int64
  	name   string
  	cookie string
  	token  string
  }

  // newEnv is newBareEnv plus one administrator, so the setup gate is open.
  func newEnv(t *testing.T, tweak ...func(*config.Config)) *env

  // actor creates a fresh user with the role and a cookie session for it.
  func (e *env) actor(t *testing.T, role auth.Role) *actor

  // do is newReq followed by send.
  func (e *env) do(t *testing.T, a *actor, method, path string, body any) *httptest.ResponseRecorder

  func wantStatus(t *testing.T, rec *httptest.ResponseRecorder, status int)

  func wantError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string)

  // decode unmarshals a response body into T, failing on unknown fields so
  // that a test notices fields it does not know about.
  func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T

  // wantAudit checks the newest audit entry.
  func (e *env) wantAudit(t *testing.T, action, target, username string)
  ```

  `hub/api`（本计划 Task 12）

  ```go
  // deviceFromPath loads the device named by the {id} wildcard.
  func (s *Server) deviceFromPath(r *http.Request) (*store.Device, error)

  // addDevice creates a device directly in the store.
  func (e *env) addDevice(t *testing.T, name, group string) int64

  // exec runs raw SQL through the store's writer (for tables this package only reads).
  func (e *env) exec(t *testing.T, query string, args ...any)
  ```

  `hub/api`（本计划 Task 13）

  ```go
  const (
  	maxNameLen  = 64
  	maxGroupLen = 64
  	maxNoteLen  = 512
  )

  // cleanText strips control characters and surrounding spaces and enforces a
  // length in characters. min is 0 or 1.
  func cleanText(field, v string, min, max int) (string, error)
  ```

- Produces: 无新的 Go 接口（见下方说明）。

**路由与行为**

- `GET /api/v1/devices/{id}/probes`（viewer）→ 该设备的探测列表，带 `last_ok`（`null` 表示还没有结果）和 `last_checked_at`。
- `POST /api/v1/devices/{id}/probes`（operator）→ `201` 探测对象；`PUT /api/v1/probes/{id}`（operator）→ `200`，整体替换；`DELETE /api/v1/probes/{id}`（operator）→ `204`。
- `GET /api/v1/probes/{id}/history?from=&to=`（viewer）→ `{probe_id, from, to, resolution: "raw"|"1h", points: [{ts, ok_count, total, latency_ms, detail}]}`，缺省最近 1 小时。
- 请求体字段：`name`、`kind`（`http`|`tcp`|`process`）、`target`、`interval_sec`（缺省 60）、`timeout_sec`（缺省 10）、`expect`、`expect_status`、`severity`（`info`|`warning`|`critical`，缺省 `warning`）、`enabled`（缺省 `true`）。
- 校验顺序：先填默认值，再检查间隔与超时的范围（用 `validate.MinProbeIntervalSec` 等常量）、级别、名称，然后按种类检查目标——`http` 必须是带主机的 `http://` 或 `https://` 地址，`tcp` 必须是 `host:port` 且端口在 1–65535，`process` 是不带路径的进程名（不含 `/` 和 `\`）；`expect`/`expect_status` 只对 `http` 有意义，`expect_status` 为 0 或 100–599。最后把结果装成 `ovpv1.ProbeSpec` 过一遍 `validate.ProbeSpec`，保证「接口收下的定义」一定是「采集端协议接受的定义」。任何一项不通过都是 `400 bad_request`。
- 同一设备下探测重名 → `409 conflict`（来自表上的唯一约束）。

- [ ] **Step 1: 写失败的测试**

创建 `hub/api/handlers_probes_test.go`：

```go
package api

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
)

func TestProbeCRUDPushesConfig(t *testing.T) {
	e := newEnv(t)
	op, viewer := e.actor(t, auth.RoleOperator), e.actor(t, auth.RoleViewer)
	dev := e.addDevice(t, "web-1", "")
	listPath := fmt.Sprintf("/api/v1/devices/%d/probes", dev)

	rec := e.do(t, viewer, "GET", listPath, nil)
	wantStatus(t, rec, 200)
	if l := decode[list[probeJSON]](t, rec); l.Items == nil || len(l.Items) != 0 || l.NextCursor != nil {
		t.Fatalf("empty list = %+v", l)
	}

	// Minimal body: defaults apply.
	rec = e.do(t, op, "POST", listPath, map[string]any{"name": "ssh", "kind": "tcp", "target": "127.0.0.1:22"})
	wantStatus(t, rec, 201)
	tcp := decode[probeJSON](t, rec)
	want := probeJSON{ID: tcp.ID, DeviceID: dev, Name: "ssh", Kind: "tcp", Target: "127.0.0.1:22",
		IntervalSec: 60, TimeoutSec: 10, Severity: "warning", Enabled: true}
	if !reflect.DeepEqual(tcp, want) {
		t.Fatalf("created = %+v\nwant      %+v", tcp, want)
	}
	if !reflect.DeepEqual(e.ing.pushed, []int64{dev}) {
		t.Fatalf("config pushes after create = %v; want [%d]", e.ing.pushed, dev)
	}
	e.wantAudit(t, "probe.create", fmt.Sprintf("probe:%d", tcp.ID), op.name)

	// Full body.
	rec = e.do(t, op, "POST", listPath, map[string]any{
		"name": "site", "kind": "http", "target": "https://example.com/health", "interval_sec": 30, "timeout_sec": 5,
		"expect": "ok", "expect_status": 200, "severity": "critical", "enabled": false,
	})
	wantStatus(t, rec, 201)
	site := decode[probeJSON](t, rec)
	if site.IntervalSec != 30 || site.TimeoutSec != 5 || site.Expect != "ok" || site.ExpectStatus != 200 || site.Severity != "critical" || site.Enabled {
		t.Fatalf("created = %+v", site)
	}

	if l := decode[list[probeJSON]](t, e.do(t, viewer, "GET", listPath, nil)); len(l.Items) != 2 || l.Items[0].ID != tcp.ID {
		t.Fatalf("list = %+v", l)
	}

	// PUT replaces the whole definition (omitted fields fall back to defaults).
	putPath := fmt.Sprintf("/api/v1/probes/%d", site.ID)
	rec = e.do(t, op, "PUT", putPath, map[string]any{"name": "nginx", "kind": "process", "target": "nginx"})
	wantStatus(t, rec, 200)
	upd := decode[probeJSON](t, rec)
	want = probeJSON{ID: site.ID, DeviceID: dev, Name: "nginx", Kind: "process", Target: "nginx",
		IntervalSec: 60, TimeoutSec: 10, Severity: "warning", Enabled: true}
	if !reflect.DeepEqual(upd, want) {
		t.Fatalf("updated = %+v\nwant      %+v", upd, want)
	}
	e.wantAudit(t, "probe.update", fmt.Sprintf("probe:%d", site.ID), op.name)

	wantStatus(t, e.do(t, op, "DELETE", putPath, nil), 204)
	e.wantAudit(t, "probe.delete", fmt.Sprintf("probe:%d", site.ID), op.name)
	if !reflect.DeepEqual(e.ing.pushed, []int64{dev, dev, dev, dev}) {
		t.Fatalf("config pushes = %v; want one per create, update and delete", e.ing.pushed)
	}

	wantError(t, e.do(t, op, "DELETE", putPath, nil), 404, "not_found")
	wantError(t, e.do(t, op, "PUT", putPath, map[string]any{"name": "x", "kind": "tcp", "target": "h:1"}), 404, "not_found")
	wantError(t, e.do(t, op, "POST", "/api/v1/devices/999/probes", map[string]any{"name": "x", "kind": "tcp", "target": "h:1"}), 404, "not_found")
	wantError(t, e.do(t, viewer, "GET", "/api/v1/devices/999/probes", nil), 404, "not_found")
}

func TestProbeValidation(t *testing.T) {
	e := newEnv(t)
	op := e.actor(t, auth.RoleOperator)
	dev := e.addDevice(t, "web-1", "")
	path := fmt.Sprintf("/api/v1/devices/%d/probes", dev)

	base := func(over map[string]any) map[string]any {
		m := map[string]any{"name": "p", "kind": "http", "target": "https://example.com"}
		for k, v := range over {
			m[k] = v
		}
		return m
	}
	bad := map[string]map[string]any{
		"empty name":            base(map[string]any{"name": " "}),
		"unknown kind":          base(map[string]any{"kind": "icmp"}),
		"http without scheme":   base(map[string]any{"target": "example.com"}),
		"http with ftp scheme":  base(map[string]any{"target": "ftp://example.com"}),
		"tcp without port":      base(map[string]any{"kind": "tcp", "target": "example.com"}),
		"tcp with bad port":     base(map[string]any{"kind": "tcp", "target": "example.com:99999"}),
		"process with a path":   base(map[string]any{"kind": "process", "target": "/usr/sbin/nginx"}),
		"interval too short":    base(map[string]any{"interval_sec": 9}),
		"interval too long":     base(map[string]any{"interval_sec": 3601}),
		"timeout zero":          base(map[string]any{"timeout_sec": 0}),
		"timeout too long":      base(map[string]any{"timeout_sec": 31}),
		"bad severity":          base(map[string]any{"severity": "fatal"}),
		"bad expect_status":     base(map[string]any{"expect_status": 99}),
		"expect on a tcp probe": base(map[string]any{"kind": "tcp", "target": "h:1", "expect": "ok"}),
		"status on a tcp probe": base(map[string]any{"kind": "tcp", "target": "h:1", "expect_status": 200}),
		"unknown field":         base(map[string]any{"device_id": 5}),
	}
	for name, body := range bad {
		if rec := e.do(t, op, "POST", path, body); rec.Code != 400 {
			t.Errorf("%s: status = %d; want 400 (%s)", name, rec.Code, rec.Body.String())
		}
	}
	if len(e.ing.pushed) != 0 {
		t.Fatalf("config pushed %d times for rejected probes", len(e.ing.pushed))
	}
	good := []map[string]any{
		base(map[string]any{"interval_sec": 10, "timeout_sec": 30}),
		base(map[string]any{"interval_sec": 3600, "timeout_sec": 1, "expect_status": 0}),
		base(map[string]any{"kind": "tcp", "target": "[::1]:5432"}),
		base(map[string]any{"target": "http://192.168.1.1:8080/status?x=1"}),
	}
	for i, body := range good {
		if rec := e.do(t, op, "POST", path, body); rec.Code != 201 {
			t.Errorf("good probe %d: status = %d (%s)", i, rec.Code, rec.Body.String())
		}
	}
}

func TestProbeHistory(t *testing.T) {
	e := newEnv(t)
	op, viewer := e.actor(t, auth.RoleOperator), e.actor(t, auth.RoleViewer)
	dev := e.addDevice(t, "web-1", "")
	probe := decode[probeJSON](t, e.do(t, op, "POST", fmt.Sprintf("/api/v1/devices/%d/probes", dev),
		map[string]any{"name": "ssh", "kind": "tcp", "target": "127.0.0.1:22"}))
	now := e.clk.Now().UnixMilli()
	const hour = int64(3600_000)
	e.exec(t, `INSERT INTO probe_results_raw (probe_id, ts, ok, latency_ms, detail) VALUES (?, ?, 1, 12, ''), (?, ?, 0, 0, 'connection refused')`,
		probe.ID, now-60_000, probe.ID, now-30_000)
	hourStart := (now/hour - 5) * hour
	e.exec(t, `INSERT INTO probe_results_1h (probe_id, ts, ok_count, total, avg_latency_ms) VALUES (?, ?, 58, 60, 14.5)`, probe.ID, hourStart)

	path := fmt.Sprintf("/api/v1/probes/%d/history", probe.ID)
	rec := e.do(t, viewer, "GET", path, nil)
	wantStatus(t, rec, 200)
	got := decode[probeHistoryJSON](t, rec)
	want := probeHistoryJSON{ProbeID: probe.ID, From: now - hour, To: now, Resolution: "raw", Points: []probePointJSON{
		{TS: now - 60_000, OKCount: 1, Total: 1, LatencyMS: 12},
		{TS: now - 30_000, OKCount: 0, Total: 1, LatencyMS: 0, Detail: "connection refused"},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("raw history = %+v\nwant          %+v", got, want)
	}

	rec = e.do(t, viewer, "GET", fmt.Sprintf("%s?from=%d&to=%d", path, now-24*hour, now), nil)
	wantStatus(t, rec, 200)
	got = decode[probeHistoryJSON](t, rec)
	if got.Resolution != "1h" || !reflect.DeepEqual(got.Points, []probePointJSON{{TS: hourStart, OKCount: 58, Total: 60, LatencyMS: 14.5}}) {
		t.Fatalf("hourly history = %+v", got)
	}

	// No results in range: an empty array, not null.
	got = decode[probeHistoryJSON](t, e.do(t, viewer, "GET", fmt.Sprintf("%s?from=%d&to=%d", path, now-10, now), nil))
	if got.Points == nil || len(got.Points) != 0 {
		t.Fatalf("empty history = %+v", got)
	}
	wantError(t, e.do(t, viewer, "GET", path+"?from=10&to=5", nil), 400, "bad_request")
	wantError(t, e.do(t, viewer, "GET", "/api/v1/probes/999/history", nil), 404, "not_found")
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/api/`

Expected: 编译失败（被测代码还不存在），输出类似：

```
hub/api/handlers_probes_test.go:19:22: undefined: probeJSON
hub/api/handlers_probes_test.go:26:16: undefined: probeJSON
hub/api/handlers_probes_test.go:27:10: undefined: probeJSON
...
FAIL	github.com/tsix2019/omniviewplus/hub/api [build failed]
```

- [ ] **Step 3: 写实现**

创建 `hub/api/handlers_probes.go`：

```go
package api

import (
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

func init() { registrars = append(registrars, (*Server).registerProbeRoutes) }

func (s *Server) registerProbeRoutes() {
	s.Handle("GET /api/v1/devices/{id}/probes", auth.RoleViewer, s.handleListProbes)
	s.Handle("POST /api/v1/devices/{id}/probes", auth.RoleOperator, s.handleCreateProbe)
	s.Handle("PUT /api/v1/probes/{id}", auth.RoleOperator, s.handleUpdateProbe)
	s.Handle("DELETE /api/v1/probes/{id}", auth.RoleOperator, s.handleDeleteProbe)
	s.Handle("GET /api/v1/probes/{id}/history", auth.RoleViewer, s.handleProbeHistory)
}

// probeJSON is the Probe schema.
type probeJSON struct {
	ID            int64  `json:"id"`
	DeviceID      int64  `json:"device_id"`
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	Target        string `json:"target"`
	IntervalSec   int    `json:"interval_sec"`
	TimeoutSec    int    `json:"timeout_sec"`
	Expect        string `json:"expect"`
	ExpectStatus  int    `json:"expect_status"`
	Severity      string `json:"severity"`
	Enabled       bool   `json:"enabled"`
	LastOK        *bool  `json:"last_ok"`
	LastCheckedAt int64  `json:"last_checked_at"`
}

func toProbeJSON(p *store.Probe) probeJSON {
	return probeJSON{
		ID: p.ID, DeviceID: p.DeviceID, Name: p.Name, Kind: p.Kind, Target: p.Target,
		IntervalSec: p.IntervalSec, TimeoutSec: p.TimeoutSec, Expect: p.Expect, ExpectStatus: p.ExpectStatus,
		Severity: p.Severity, Enabled: p.Enabled, LastOK: p.LastOK, LastCheckedAt: p.LastCheckedAt,
	}
}

// probeInput is the ProbeInput schema; pointers tell "absent" from zero.
type probeInput struct {
	Name         string  `json:"name"`
	Kind         string  `json:"kind"`
	Target       string  `json:"target"`
	IntervalSec  *int    `json:"interval_sec"`
	TimeoutSec   *int    `json:"timeout_sec"`
	Expect       string  `json:"expect"`
	ExpectStatus *int    `json:"expect_status"`
	Severity     *string `json:"severity"`
	Enabled      *bool   `json:"enabled"`
}

// toProbe validates the input and applies the defaults (60 s interval,
// 10 s timeout, severity warning, enabled).
func (in *probeInput) toProbe() (store.Probe, error) {
	p := store.Probe{Kind: in.Kind, IntervalSec: 60, TimeoutSec: 10, Severity: "warning", Enabled: true}
	var err error
	if p.Name, err = cleanText("name", in.Name, 1, maxNameLen); err != nil {
		return p, err
	}
	if p.Target, err = cleanText("target", in.Target, 1, 512); err != nil {
		return p, err
	}
	if p.Expect, err = cleanText("expect", in.Expect, 0, 256); err != nil {
		return p, err
	}
	if in.IntervalSec != nil {
		p.IntervalSec = *in.IntervalSec
	}
	if in.TimeoutSec != nil {
		p.TimeoutSec = *in.TimeoutSec
	}
	if in.ExpectStatus != nil {
		p.ExpectStatus = *in.ExpectStatus
	}
	if in.Severity != nil {
		p.Severity = *in.Severity
	}
	if in.Enabled != nil {
		p.Enabled = *in.Enabled
	}

	switch {
	case p.IntervalSec < validate.MinProbeIntervalSec || p.IntervalSec > validate.MaxProbeIntervalSec:
		return p, badRequest("interval_sec must be between 10 and 3600")
	case p.TimeoutSec < validate.MinProbeTimeoutSec || p.TimeoutSec > validate.MaxProbeTimeoutSec:
		return p, badRequest("timeout_sec must be between 1 and 30")
	case p.Severity != "info" && p.Severity != "warning" && p.Severity != "critical":
		return p, badRequest(`severity must be "info", "warning" or "critical"`)
	case p.ExpectStatus != 0 && (p.ExpectStatus < 100 || p.ExpectStatus > 599):
		return p, badRequest("expect_status must be 0 or an HTTP status code")
	}
	switch p.Kind {
	case "http":
		u, err := url.Parse(p.Target)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return p, badRequest("target must be an http:// or https:// URL")
		}
	case "tcp":
		host, port, err := net.SplitHostPort(p.Target)
		n, perr := strconv.Atoi(port)
		if err != nil || host == "" || perr != nil || n < 1 || n > 65535 {
			return p, badRequest("target must be host:port")
		}
	case "process":
		if strings.ContainsAny(p.Target, `/\`) {
			return p, badRequest("target must be a process name without a path")
		}
	default:
		return p, badRequest(`kind must be "http", "tcp" or "process"`)
	}
	if p.Kind != "http" && (p.Expect != "" || p.ExpectStatus != 0) {
		return p, badRequest("expect and expect_status apply to http probes only")
	}
	// Final check with the same validator the agent protocol uses.
	spec := &ovpv1.ProbeSpec{
		Kind: p.Kind, Target: p.Target, IntervalSec: uint32(p.IntervalSec), TimeoutSec: uint32(p.TimeoutSec),
		Expect: p.Expect, ExpectStatus: uint32(p.ExpectStatus),
	}
	if err := validate.ProbeSpec(spec); err != nil {
		return p, badRequest("invalid probe: " + err.Error())
	}
	return p, nil
}

func probeTarget(id int64) string { return "probe:" + strconv.FormatInt(id, 10) }

func (s *Server) handleListProbes(w http.ResponseWriter, r *http.Request) error {
	d, err := s.deviceFromPath(r)
	if err != nil {
		return err
	}
	probes, err := s.d.Store.ListProbes(r.Context(), d.ID)
	if err != nil {
		return err
	}
	items := make([]probeJSON, 0, len(probes))
	for i := range probes {
		items = append(items, toProbeJSON(&probes[i]))
	}
	WriteJSON(w, http.StatusOK, newList(items))
	return nil
}

func (s *Server) handleCreateProbe(w http.ResponseWriter, r *http.Request) error {
	d, err := s.deviceFromPath(r)
	if err != nil {
		return err
	}
	var in probeInput
	if err := DecodeJSON(r, &in); err != nil {
		return err
	}
	p, err := in.toProbe()
	if err != nil {
		return err
	}
	p.DeviceID = d.ID
	id, err := s.d.Store.CreateProbe(r.Context(), p, s.d.Clock.Now().UnixMilli())
	if err != nil {
		return err
	}
	s.ing.PushConfig(d.ID)
	s.Audit(r, "probe.create", probeTarget(id), map[string]any{"device_id": d.ID, "name": p.Name, "kind": p.Kind, "target": p.Target})
	created, err := s.d.Store.GetProbe(r.Context(), id)
	if err != nil {
		return err
	}
	WriteJSON(w, http.StatusCreated, toProbeJSON(created))
	return nil
}

func (s *Server) handleUpdateProbe(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	existing, err := s.d.Store.GetProbe(r.Context(), id)
	if err != nil {
		return err
	}
	var in probeInput
	if err := DecodeJSON(r, &in); err != nil {
		return err
	}
	p, err := in.toProbe()
	if err != nil {
		return err
	}
	p.ID = id
	if err := s.d.Store.UpdateProbe(r.Context(), p); err != nil {
		return err
	}
	s.ing.PushConfig(existing.DeviceID)
	s.Audit(r, "probe.update", probeTarget(id), map[string]any{"device_id": existing.DeviceID, "name": p.Name, "kind": p.Kind, "target": p.Target, "enabled": p.Enabled})
	updated, err := s.d.Store.GetProbe(r.Context(), id)
	if err != nil {
		return err
	}
	WriteJSON(w, http.StatusOK, toProbeJSON(updated))
	return nil
}

func (s *Server) handleDeleteProbe(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	existing, err := s.d.Store.GetProbe(r.Context(), id)
	if err != nil {
		return err
	}
	if err := s.d.Store.DeleteProbe(r.Context(), id); err != nil {
		return err
	}
	s.ing.PushConfig(existing.DeviceID)
	s.Audit(r, "probe.delete", probeTarget(id), map[string]any{"device_id": existing.DeviceID, "name": existing.Name})
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type probePointJSON struct {
	TS        int64   `json:"ts"`
	OKCount   int     `json:"ok_count"`
	Total     int     `json:"total"`
	LatencyMS float64 `json:"latency_ms"`
	Detail    string  `json:"detail"`
}

type probeHistoryJSON struct {
	ProbeID    int64            `json:"probe_id"`
	From       int64            `json:"from"`
	To         int64            `json:"to"`
	Resolution string           `json:"resolution"`
	Points     []probePointJSON `json:"points"`
}

func (s *Server) handleProbeHistory(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if _, err := s.d.Store.GetProbe(r.Context(), id); err != nil {
		return err
	}
	from, to, err := rangeParams(r, s.d.Clock.Now().UnixMilli())
	if err != nil {
		return err
	}
	points, resolution, err := s.d.Store.ProbeHistory(r.Context(), id, from, to)
	if err != nil {
		return err
	}
	out := probeHistoryJSON{ProbeID: id, From: from, To: to, Resolution: resolution, Points: make([]probePointJSON, 0, len(points))}
	for _, p := range points {
		out.Points = append(out.Points, probePointJSON{TS: p.TS, OKCount: p.OKCount, Total: p.Total, LatencyMS: p.LatencyMS, Detail: p.Detail})
	}
	WriteJSON(w, http.StatusOK, out)
	return nil
}
```

- [ ] **Step 4: 运行测试，确认通过**

Run: `go test ./hub/api/`

Expected: `ok  	github.com/tsix2019/omniviewplus/hub/api	<耗时>`，没有 `FAIL`。

Run: `go vet ./hub/api/`

Expected: 没有任何输出。

- [ ] **Step 5: 提交**

```bash
git add hub/api/handlers_probes_test.go hub/api/handlers_probes.go
git commit -m "feat(api): add probe routes"
```

---

### Task 15: 接口：用户管理与审计日志

用户管理和审计日志（全部 admin）。

**Files:**
- Create: `hub/api/handlers_users.go`
- Test: `hub/api/handlers_users_test.go`

**Interfaces:**
- Consumes（本任务用到的已有接口，签名与文档注释原样列出）:

  `hub/store`（本计划 Task 1）

  ```go
  // ErrConflict is returned when a UNIQUE constraint rejects a write.
  var ErrConflict = errors.New("store: conflict")

  // User is one row of the users table.
  type User struct {
  	ID                 int64
  	Username           string
  	PasswordHash       string
  	Role               string // admin | operator | viewer
  	TOTPSecretEnc      []byte // nil when two-step verification is off
  	MustChangePassword bool
  	Disabled           bool
  	Locale             string
  	CreatedAt          int64 // Unix milliseconds
  }

  // CountActiveAdmins counts admins that are not disabled.
  func (s *Store) CountActiveAdmins(ctx context.Context) (int, error)

  func (s *Store) CreateUser(ctx context.Context, username, passwordHash, role string, mustChange bool, nowMS int64) (int64, error)

  func (s *Store) UserByID(ctx context.Context, id int64) (*User, error)

  func (s *Store) ListUsers(ctx context.Context) ([]User, error)

  // UpdateUserAdmin changes role and/or disabled; nil leaves a field untouched.
  func (s *Store) UpdateUserAdmin(ctx context.Context, id int64, role *string, disabled *bool) error

  // DeleteUser removes the user; sessions and API tokens go with it (ON DELETE CASCADE).
  func (s *Store) DeleteUser(ctx context.Context, id int64) error

  // DeleteSetting removes a settings key; a missing key is not an error.
  func (s *Store) DeleteSetting(ctx context.Context, key string) error

  // Session is one row of the sessions table. Only the SHA-256 of the cookie value is stored.
  type Session struct {
  	IDHash    string
  	UserID    int64
  	CreatedAt int64
  	ExpiresAt int64
  	IP        string
  	UserAgent string
  }

  func (s *Store) CreateSession(ctx context.Context, se Session) error

  // DeleteUserSessions removes every session of the user except exceptHash ("" removes all).
  func (s *Store) DeleteUserSessions(ctx context.Context, userID int64, exceptHash string) error
  ```

  `hub/store`（本计划 Task 2）

  ```go
  // AuditEntry is one row of the audit_log table. Detail is a JSON object without secrets.
  type AuditEntry struct {
  	ID       int64
  	At       int64
  	UserID   *int64 // nil for anonymous or command-line actions
  	Username string
  	IP       string
  	Action   string
  	Target   string
  	Detail   string
  }

  // ListAudit returns entries newest first. beforeID = 0 starts at the newest
  // entry; otherwise only entries with id < beforeID are returned.
  func (s *Store) ListAudit(ctx context.Context, beforeID int64, limit int) ([]AuditEntry, error)
  ```

  `hub/auth`（本计划 Task 3）

  ```go
  // ValidatePassword enforces the length policy.
  func ValidatePassword(pw string) error
  ```

  `hub/auth`（本计划 Task 4）

  ```go
  // Role is a user role. Roles are ordered viewer < operator < admin.
  type Role string

  const (
  	RoleViewer   Role = "viewer"
  	RoleOperator Role = "operator"
  	RoleAdmin    Role = "admin"
  )

  // Valid reports whether r is one of the three known roles.
  func (r Role) Valid() bool
  ```

  `hub/auth`（本计划 Task 5）

  ```go
  // Service ties the users, sessions and api_tokens tables to the auth primitives.
  type Service struct {
  	HashCost int
  	Limiter *Limiter
  }

  // CreateSession starts a session and returns the cookie value (32 random bytes, base64url).
  func (s *Service) CreateSession(ctx context.Context, userID int64, ip, userAgent string) (id string, expires time.Time, err error)

  // SetPassword overwrites a password without knowing the old one (admin or
  // command-line reset) and ends all sessions of the user.
  func (s *Service) SetPassword(ctx context.Context, userID int64, next string, mustChange bool) error

  // Hash hashes a password with the service's cost after checking the length policy.
  func (s *Service) Hash(password string) (string, error)
  ```

  `hub/api`（本计划 Task 10）

  ```go
  // Error builds an error that Handle renders as
  // {"error": {"code": code, "message": message}} with the given status.
  func Error(status int, code, message string) error

  func badRequest(message string) error

  // WriteJSON writes v as JSON with the given status.
  func WriteJSON(w http.ResponseWriter, status int, v any)

  // DecodeJSON reads a JSON request body into v. It requires
  // Content-Type: application/json, caps the body at 1 MiB, rejects unknown
  // fields and trailing data, and returns errors built with Error.
  func DecodeJSON(r *http.Request, v any) error

  // list is the envelope of every list response.
  type list[T any] struct {
  	Items      []T     `json:"items"`
  	NextCursor *string `json:"next_cursor"`
  }

  // newList wraps items (never encoding null for an empty list) without a next page.
  func newList[T any](items []T) list[T]

  // pathID parses a positive integer path wildcard; anything else is a 404.
  func pathID(r *http.Request, name string) (int64, error)

  // pageParams reads ?limit= (default 50, 1–200) and ?cursor=.
  func pageParams(r *http.Request) (limit int, cursor string, err error)

  // Deps is everything the API needs from the rest of the hub.
  type Deps struct {
  	Store  *store.Store
  	Ingest *ingest.Hub
  	Bus    *stream.Bus
  	Secret *secret.Box
  	Clock  clock.Clock
  	Config *config.Config
  }

  // HandlerFunc is a route handler; a returned error is rendered by Handle.
  type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

  // Route describes one registered API route.
  type Route struct {
  	Pattern string    // e.g. "GET /api/v1/devices/{id}"
  	Min     auth.Role // lowest role allowed; empty for public routes
  	Public  bool
  }

  // ingestAPI is the part of *ingest.Hub the handlers use; tests replace it.
  type ingestAPI interface {
  	Online(deviceID int64) bool
  	PushConfig(deviceID int64)
  	RefreshHardware(deviceID int64) bool
  	Disconnect(deviceID int64, code int)
  }

  // Server is the hub's HTTP API.
  type Server struct {
  	d    Deps
  	mux  *http.ServeMux
  	auth *auth.Service
  	sse  *stream.SSE
  	ing  ingestAPI

  	setupDone atomic.Bool

  	mu         sync.Mutex
  	routes     []Route
  	fallback   http.Handler
  	onSecurity func(title, body string)
  }

  // registrars lets each handlers_*.go file add its routes from init()
  // without editing New.
  var registrars []func(*Server)

  // Handle registers a route with role checking, auditing and uniform error
  // handling; pattern looks like "GET /api/v1/rules". The caller must hold at
  // least role min. State-changing requests that succeed without the handler
  // calling Audit are audited automatically as "http.<method>".
  func (s *Server) Handle(pattern string, min auth.Role, h HandlerFunc)

  // OnSecurity registers the receiver of security events: a login lockout and
  // an administrator's password being reset. serve wires it to the
  // notification dispatcher, which sends a "security" message to every
  // enabled channel. Without a receiver the events are only audited.
  func (s *Server) OnSecurity(fn func(title, body string))

  func (s *Server) fireSecurity(title, body string)

  // principal returns the authenticated caller; it panics on public routes.
  func principal(r *http.Request) *auth.Principal

  // Audit appends an audit log entry attributed to the caller of r. action
  // looks like "device.create", target like "device:12"; detail is marshalled
  // to JSON and must not contain secrets (nil becomes {}).
  func (s *Server) Audit(r *http.Request, action, target string, detail any)

  const (
  	testOrigin   = "http://hub.test"
  	testPassword = "correct-horse-battery"
  	// testRoutePrefix marks routes that tests register themselves; they are not in openapi.yaml.
  	testRoutePrefix = "/api/v1/test/"
  )

  // fakeIngest stands in for *ingest.Hub and records what the handlers ask of it.
  type fakeIngest struct {
  	mu           sync.Mutex
  	online       map[int64]bool
  	pushed       []int64
  	refreshed    []int64
  	disconnected []string // "<device>:<code>"
  }

  type env struct {
  	srv *Server
  	h   http.Handler
  	st  *store.Store
  	clk *clock.Fake
  	bus *stream.Bus
  	ing *fakeIngest
  	cfg *config.Config
  	dir string
  	seq int
  }

  // actor is a user the tests send requests as: a cookie session or an API token.
  type actor struct {
  	id     int64
  	name   string
  	cookie string
  	token  string
  }

  // newEnv is newBareEnv plus one administrator, so the setup gate is open.
  func newEnv(t *testing.T, tweak ...func(*config.Config)) *env

  // actor creates a fresh user with the role and a cookie session for it.
  func (e *env) actor(t *testing.T, role auth.Role) *actor

  // do is newReq followed by send.
  func (e *env) do(t *testing.T, a *actor, method, path string, body any) *httptest.ResponseRecorder

  func wantStatus(t *testing.T, rec *httptest.ResponseRecorder, status int)

  func wantError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string)

  // decode unmarshals a response body into T, failing on unknown fields so
  // that a test notices fields it does not know about.
  func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T

  // lastAudit returns the newest audit entry.
  func (e *env) lastAudit(t *testing.T) store.AuditEntry

  // wantAudit checks the newest audit entry.
  func (e *env) wantAudit(t *testing.T, action, target, username string)

  // sessionCookie returns the ovp_session cookie set by a response, or nil.
  func sessionCookie(rec *httptest.ResponseRecorder) *http.Cookie
  ```

  `hub/api`（本计划 Task 11）

  ```go
  var usernameRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

  // userJSON is the User schema.
  type userJSON struct {
  	ID                 int64  `json:"id"`
  	Username           string `json:"username"`
  	Role               string `json:"role"`
  	Locale             string `json:"locale"`
  	TOTPEnabled        bool   `json:"totp_enabled"`
  	MustChangePassword bool   `json:"must_change_password"`
  	Disabled           bool   `json:"disabled"`
  	CreatedAt          int64  `json:"created_at"`
  }

  func toUserJSON(u *store.User) userJSON

  // passwordError turns the auth package's policy errors into 400s.
  func passwordError(err error) error
  ```

- Produces: 无新的 Go 接口（见下方说明）。

**路由与行为**

- `GET /api/v1/users` → 全部用户（不分页，`next_cursor` 恒为 `null`）。
- `POST /api/v1/users`：`{username, password, role}` → `201` 用户对象。新用户的 `must_change_password` 为 `true`：管理员设的是初始密码，用户首次登录后必须改掉。
- `PATCH /api/v1/users/{id}`：`{role?, disabled?, password?}` → `200`。
  - 会让「启用状态的管理员」数量降到 0 的修改（把最后一个管理员降级或禁用）→ `409 last_admin`。
  - 带 `password` 表示重置：调用 `auth.Service.SetPassword(…, mustChange=true)`，该用户的全部会话失效；目标是管理员时调用安全事件钩子（规格 9.3「管理员密码被重置」）。
  - 禁用用户时同时删掉他的全部会话。
- `DELETE /api/v1/users/{id}` → `204`；删自己 → `409 cannot_delete_self`；删最后一个启用的管理员 → `409 last_admin`。会话和 API 令牌随外键级联删除。
- `GET /api/v1/audit?limit=&cursor=` → `{items, next_cursor}`，最新的在前。游标是上一页最后一条的 `id`（十进制字符串）；多取一条来判断是否还有下一页。`detail` 作为 JSON 对象原样返回。
- 审计动作：`user.create`、`user.update`（`detail` 列出改了哪些字段，密码只记 `"reset"`）、`user.delete`。

- [ ] **Step 1: 写失败的测试**

创建 `hub/api/handlers_users_test.go`：

```go
package api

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
)

func TestUserManagement(t *testing.T) {
	e := newEnv(t) // user 1 is "root" (admin)
	admin := e.actor(t, auth.RoleAdmin)

	rec := e.do(t, admin, "GET", "/api/v1/users", nil)
	wantStatus(t, rec, 200)
	if l := decode[list[userJSON]](t, rec); len(l.Items) != 2 || l.Items[0].Username != "root" || l.NextCursor != nil {
		t.Fatalf("list = %+v", l)
	}

	rec = e.do(t, admin, "POST", "/api/v1/users", map[string]string{"username": "eve", "password": testPassword, "role": "viewer"})
	wantStatus(t, rec, 201)
	eve := decode[userJSON](t, rec)
	if eve.Username != "eve" || eve.Role != "viewer" || !eve.MustChangePassword || eve.Disabled || eve.TOTPEnabled {
		t.Fatalf("created = %+v", eve)
	}
	e.wantAudit(t, "user.create", fmt.Sprintf("user:%d", eve.ID), admin.name)
	if strings.Contains(e.lastAudit(t).Detail, testPassword) {
		t.Fatal("the password was written to the audit log")
	}
	wantError(t, e.do(t, admin, "POST", "/api/v1/users", map[string]string{"username": "eve", "password": testPassword, "role": "viewer"}), 409, "conflict")
	for name, body := range map[string]map[string]string{
		"bad username":   {"username": "has space", "password": testPassword, "role": "viewer"},
		"short password": {"username": "bob", "password": "short", "role": "viewer"},
		"bad role":       {"username": "bob", "password": testPassword, "role": "root"},
		"missing role":   {"username": "bob", "password": testPassword},
	} {
		if rec := e.do(t, admin, "POST", "/api/v1/users", body); rec.Code != 400 {
			t.Errorf("%s: status = %d; want 400", name, rec.Code)
		}
	}

	// The new user can sign in but must change the password before doing anything else.
	rec = e.do(t, nil, "POST", "/api/v1/auth/login", map[string]string{"username": "eve", "password": testPassword})
	wantStatus(t, rec, 200)
	eveSession := &actor{cookie: sessionCookie(rec).Value}
	wantError(t, e.do(t, eveSession, "GET", "/api/v1/overview", nil), 403, "password_change_required")
	wantStatus(t, e.do(t, eveSession, "GET", "/api/v1/me", nil), 200)
	wantStatus(t, e.do(t, eveSession, "POST", "/api/v1/me/password", map[string]string{"current_password": testPassword, "new_password": "eve-picked-this-one"}), 204)
	wantStatus(t, e.do(t, eveSession, "GET", "/api/v1/overview", nil), 200)

	path := fmt.Sprintf("/api/v1/users/%d", eve.ID)
	rec = e.do(t, admin, "PATCH", path, map[string]any{"role": "operator"})
	wantStatus(t, rec, 200)
	if u := decode[userJSON](t, rec); u.Role != "operator" || u.Disabled {
		t.Fatalf("after role change = %+v", u)
	}
	e.wantAudit(t, "user.update", fmt.Sprintf("user:%d", eve.ID), admin.name)

	// Disabling ends the user's sessions at once.
	rec = e.do(t, admin, "PATCH", path, map[string]any{"disabled": true})
	if u := decode[userJSON](t, rec); !u.Disabled {
		t.Fatalf("after disable = %+v", u)
	}
	wantError(t, e.do(t, eveSession, "GET", "/api/v1/me", nil), 401, "unauthorized")
	wantError(t, e.do(t, nil, "POST", "/api/v1/auth/login", map[string]string{"username": "eve", "password": "eve-picked-this-one"}), 401, "invalid_credentials")
	wantStatus(t, e.do(t, admin, "PATCH", path, map[string]any{"disabled": false}), 200)

	// An administrator-set password must be changed at next sign-in.
	rec = e.do(t, admin, "PATCH", path, map[string]any{"password": "admin-chose-this-1"})
	wantStatus(t, rec, 200)
	if u := decode[userJSON](t, rec); !u.MustChangePassword {
		t.Fatalf("after password reset = %+v", u)
	}
	if strings.Contains(e.lastAudit(t).Detail, "admin-chose-this-1") {
		t.Fatal("the new password was written to the audit log")
	}
	wantStatus(t, e.do(t, nil, "POST", "/api/v1/auth/login", map[string]string{"username": "eve", "password": "admin-chose-this-1"}), 200)

	wantError(t, e.do(t, admin, "PATCH", path, map[string]any{}), 400, "bad_request")
	wantError(t, e.do(t, admin, "PATCH", path, map[string]any{"role": "root"}), 400, "bad_request")
	wantError(t, e.do(t, admin, "PATCH", path, map[string]any{"password": "short"}), 400, "bad_request")
	wantError(t, e.do(t, admin, "PATCH", path, map[string]any{"username": "x"}), 400, "bad_request")
	wantError(t, e.do(t, admin, "PATCH", "/api/v1/users/999", map[string]any{"role": "viewer"}), 404, "not_found")

	wantStatus(t, e.do(t, admin, "DELETE", path, nil), 204)
	e.wantAudit(t, "user.delete", fmt.Sprintf("user:%d", eve.ID), admin.name)
	wantError(t, e.do(t, admin, "DELETE", path, nil), 404, "not_found")
	wantError(t, e.do(t, admin, "DELETE", fmt.Sprintf("/api/v1/users/%d", admin.id), nil), 409, "cannot_delete_self")
}

func TestLastAdminIsProtected(t *testing.T) {
	e := newEnv(t) // "root" (id 1) is the only administrator
	ctx := context.Background()
	sid, _, _ := e.srv.auth.CreateSession(ctx, 1, "ip", "ua")
	root := &actor{id: 1, name: "root", cookie: sid}

	wantError(t, e.do(t, root, "PATCH", "/api/v1/users/1", map[string]any{"role": "operator"}), 409, "last_admin")
	wantError(t, e.do(t, root, "PATCH", "/api/v1/users/1", map[string]any{"disabled": true}), 409, "last_admin")
	wantStatus(t, e.do(t, root, "PATCH", "/api/v1/users/1", map[string]any{"role": "admin"}), 200) // no-op is fine

	// With a second administrator the first may be demoted or deleted — by the other one.
	second := e.actor(t, auth.RoleAdmin)
	wantStatus(t, e.do(t, second, "PATCH", "/api/v1/users/1", map[string]any{"role": "operator"}), 200)
	wantError(t, e.do(t, second, "PATCH", fmt.Sprintf("/api/v1/users/%d", second.id), map[string]any{"disabled": true}), 409, "last_admin")

	// A disabled administrator does not count as a remaining one.
	third := e.actor(t, auth.RoleAdmin)
	wantStatus(t, e.do(t, second, "PATCH", fmt.Sprintf("/api/v1/users/%d", third.id), map[string]any{"disabled": true}), 200)
	wantError(t, e.do(t, second, "PATCH", fmt.Sprintf("/api/v1/users/%d", second.id), map[string]any{"role": "viewer"}), 409, "last_admin")
	wantStatus(t, e.do(t, second, "DELETE", fmt.Sprintf("/api/v1/users/%d", third.id), nil), 204) // deleting a disabled admin is fine
}

func TestAdminPasswordResetRaisesSecurityEvent(t *testing.T) {
	e := newEnv(t)
	var events [][2]string
	e.srv.OnSecurity(func(title, body string) { events = append(events, [2]string{title, body}) })
	admin, viewer := e.actor(t, auth.RoleAdmin), e.actor(t, auth.RoleViewer)

	wantStatus(t, e.do(t, admin, "PATCH", fmt.Sprintf("/api/v1/users/%d", viewer.id), map[string]any{"password": "new-password-123"}), 200)
	if len(events) != 0 {
		t.Fatalf("resetting a viewer's password raised %+v", events)
	}
	wantStatus(t, e.do(t, admin, "PATCH", "/api/v1/users/1", map[string]any{"password": "new-password-123"}), 200)
	if len(events) != 1 || !strings.Contains(events[0][0], "password was reset") || !strings.Contains(events[0][1], "root") || !strings.Contains(events[0][1], admin.name) {
		t.Fatalf("security events = %+v", events)
	}
}

func TestAuditLogPaging(t *testing.T) {
	e := newEnv(t)
	admin, op := e.actor(t, auth.RoleAdmin), e.actor(t, auth.RoleOperator)
	for i := 0; i < 5; i++ {
		wantStatus(t, e.do(t, op, "POST", "/api/v1/devices", map[string]string{"name": fmt.Sprintf("dev-%d", i)}), 201)
	}
	wantError(t, e.do(t, nil, "POST", "/api/v1/auth/login", map[string]string{"username": "ghost", "password": "x"}), 401, "invalid_credentials")

	rec := e.do(t, admin, "GET", "/api/v1/audit?limit=4", nil)
	wantStatus(t, rec, 200)
	page1 := decode[list[auditJSON]](t, rec)
	if len(page1.Items) != 4 || page1.NextCursor == nil {
		t.Fatalf("page 1 = %d items, next %v", len(page1.Items), page1.NextCursor)
	}
	first := page1.Items[0]
	if first.Action != "login.fail" || first.Username != "ghost" || first.UserID != nil || first.IP != "192.0.2.1" ||
		string(first.Detail) != `{"reason":"credentials"}` || first.At != e.clk.Now().UnixMilli() {
		t.Fatalf("newest entry = %+v (%s)", first, first.Detail)
	}
	if second := page1.Items[1]; second.Action != "device.create" || second.Username != op.name || second.UserID == nil || *second.UserID != op.id {
		t.Fatalf("second entry = %+v", second)
	}

	rec = e.do(t, admin, "GET", "/api/v1/audit?limit=4&cursor="+*page1.NextCursor, nil)
	page2 := decode[list[auditJSON]](t, rec)
	if len(page2.Items) != 2 || page2.NextCursor != nil {
		t.Fatalf("page 2 = %d items, next %v; want the remaining 2 and no cursor", len(page2.Items), page2.NextCursor)
	}
	if page2.Items[0].ID >= page1.Items[3].ID {
		t.Fatal("page 2 does not continue below page 1")
	}

	wantError(t, e.do(t, admin, "GET", "/api/v1/audit?limit=0", nil), 400, "bad_request")
	wantError(t, e.do(t, admin, "GET", "/api/v1/audit?cursor=abc", nil), 400, "bad_request")
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/api/`

Expected: 编译失败（被测代码还不存在），输出类似：

```
hub/api/handlers_users_test.go:141:23: undefined: auditJSON
hub/api/handlers_users_test.go:155:23: undefined: auditJSON
...
FAIL	github.com/tsix2019/omniviewplus/hub/api [build failed]
```

- [ ] **Step 3: 写实现**

创建 `hub/api/handlers_users.go`：

```go
package api

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
)

func init() { registrars = append(registrars, (*Server).registerUserRoutes) }

func (s *Server) registerUserRoutes() {
	s.Handle("GET /api/v1/users", auth.RoleAdmin, s.handleListUsers)
	s.Handle("POST /api/v1/users", auth.RoleAdmin, s.handleCreateUser)
	s.Handle("PATCH /api/v1/users/{id}", auth.RoleAdmin, s.handlePatchUser)
	s.Handle("DELETE /api/v1/users/{id}", auth.RoleAdmin, s.handleDeleteUser)
	s.Handle("GET /api/v1/audit", auth.RoleAdmin, s.handleListAudit)
}

func userTarget(id int64) string { return "user:" + strconv.FormatInt(id, 10) }

var errLastAdmin = Error(http.StatusConflict, "last_admin", "this would leave no enabled administrator")

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) error {
	users, err := s.d.Store.ListUsers(r.Context())
	if err != nil {
		return err
	}
	items := make([]userJSON, 0, len(users))
	for i := range users {
		items = append(items, toUserJSON(&users[i]))
	}
	WriteJSON(w, http.StatusOK, newList(items))
	return nil
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Role     string `json:"role"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		return err
	}
	if !usernameRe.MatchString(req.Username) {
		return badRequest("username must be 1 to 64 characters of A-Z a-z 0-9 _ . -")
	}
	if !auth.Role(req.Role).Valid() {
		return badRequest(`role must be "viewer", "operator" or "admin"`)
	}
	hash, err := s.auth.Hash(req.Password)
	if err != nil {
		return passwordError(err)
	}
	// The administrator chose this password, so the user must replace it.
	id, err := s.d.Store.CreateUser(r.Context(), req.Username, hash, req.Role, true, s.d.Clock.Now().UnixMilli())
	if err != nil {
		return err // store.ErrConflict becomes 409 conflict
	}
	u, err := s.d.Store.UserByID(r.Context(), id)
	if err != nil {
		return err
	}
	s.Audit(r, "user.create", userTarget(id), map[string]any{"username": req.Username, "role": req.Role})
	WriteJSON(w, http.StatusCreated, toUserJSON(u))
	return nil
}

// isOnlyActiveAdmin reports whether u is the last enabled administrator.
func (s *Server) isOnlyActiveAdmin(r *http.Request, u *store.User) (bool, error) {
	if u.Role != string(auth.RoleAdmin) || u.Disabled {
		return false, nil
	}
	n, err := s.d.Store.CountActiveAdmins(r.Context())
	return n <= 1, err
}

func (s *Server) handlePatchUser(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var req struct {
		Role     *string `json:"role"`
		Disabled *bool   `json:"disabled"`
		Password *string `json:"password"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		return err
	}
	if req.Role == nil && req.Disabled == nil && req.Password == nil {
		return badRequest("nothing to change: send role, disabled or password")
	}
	if req.Role != nil && !auth.Role(*req.Role).Valid() {
		return badRequest(`role must be "viewer", "operator" or "admin"`)
	}
	if req.Password != nil {
		if err := passwordError(auth.ValidatePassword(*req.Password)); err != nil {
			return err
		}
	}
	u, err := s.d.Store.UserByID(r.Context(), id)
	if err != nil {
		return err
	}
	demotes := req.Role != nil && *req.Role != string(auth.RoleAdmin)
	disables := req.Disabled != nil && *req.Disabled
	if demotes || disables {
		last, err := s.isOnlyActiveAdmin(r, u)
		if err != nil {
			return err
		}
		if last {
			return errLastAdmin
		}
	}

	changed := map[string]any{}
	if req.Role != nil || req.Disabled != nil {
		if err := s.d.Store.UpdateUserAdmin(r.Context(), id, req.Role, req.Disabled); err != nil {
			return err
		}
		if req.Role != nil {
			changed["role"] = *req.Role
		}
		if req.Disabled != nil {
			changed["disabled"] = *req.Disabled
		}
		if disables {
			if err := s.d.Store.DeleteUserSessions(r.Context(), id, ""); err != nil {
				return err
			}
		}
	}
	if req.Password != nil {
		if err := s.auth.SetPassword(r.Context(), id, *req.Password, true); err != nil {
			return passwordError(err)
		}
		changed["password"] = "reset"
		if u.Role == string(auth.RoleAdmin) {
			s.fireSecurity("Administrator password was reset",
				"Account: "+u.Username+"\nReset by: "+principal(r).Username)
		}
	}
	s.Audit(r, "user.update", userTarget(id), changed)
	u, err = s.d.Store.UserByID(r.Context(), id)
	if err != nil {
		return err
	}
	WriteJSON(w, http.StatusOK, toUserJSON(u))
	return nil
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if id == principal(r).UserID {
		return Error(http.StatusConflict, "cannot_delete_self", "you cannot delete your own account")
	}
	u, err := s.d.Store.UserByID(r.Context(), id)
	if err != nil {
		return err
	}
	last, err := s.isOnlyActiveAdmin(r, u)
	if err != nil {
		return err
	}
	if last {
		return errLastAdmin
	}
	if err := s.d.Store.DeleteUser(r.Context(), id); err != nil {
		return err
	}
	if err := s.d.Store.DeleteSetting(r.Context(), "totp_recovery:"+strconv.FormatInt(id, 10)); err != nil {
		return err
	}
	s.Audit(r, "user.delete", userTarget(id), map[string]any{"username": u.Username})
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// auditJSON is the AuditEntry schema.
type auditJSON struct {
	ID       int64           `json:"id"`
	At       int64           `json:"at"`
	UserID   *int64          `json:"user_id"`
	Username string          `json:"username"`
	IP       string          `json:"ip"`
	Action   string          `json:"action"`
	Target   string          `json:"target"`
	Detail   json.RawMessage `json:"detail"`
}

func (s *Server) handleListAudit(w http.ResponseWriter, r *http.Request) error {
	limit, cursor, err := pageParams(r)
	if err != nil {
		return err
	}
	var before int64
	if cursor != "" {
		if before, err = strconv.ParseInt(cursor, 10, 64); err != nil || before <= 0 {
			return badRequest("invalid cursor")
		}
	}
	// One extra row tells whether another page exists.
	entries, err := s.d.Store.ListAudit(r.Context(), before, limit+1)
	if err != nil {
		return err
	}
	out := list[auditJSON]{Items: make([]auditJSON, 0, limit)}
	if len(entries) > limit {
		entries = entries[:limit]
		next := strconv.FormatInt(entries[limit-1].ID, 10)
		out.NextCursor = &next
	}
	for _, e := range entries {
		detail := json.RawMessage(e.Detail)
		if !json.Valid(detail) || len(detail) == 0 || detail[0] != '{' {
			detail = json.RawMessage("{}")
		}
		out.Items = append(out.Items, auditJSON{ID: e.ID, At: e.At, UserID: e.UserID, Username: e.Username, IP: e.IP, Action: e.Action, Target: e.Target, Detail: detail})
	}
	WriteJSON(w, http.StatusOK, out)
	return nil
}
```

- [ ] **Step 4: 运行测试，确认通过**

Run: `go test ./hub/api/`

Expected: `ok  	github.com/tsix2019/omniviewplus/hub/api	<耗时>`，没有 `FAIL`。

Run: `go vet ./hub/api/`

Expected: 没有任何输出。

- [ ] **Step 5: 提交**

```bash
git add hub/api/handlers_users_test.go hub/api/handlers_users.go
git commit -m "feat(api): add user management and audit log routes"
```

---

### Task 16: 接口：系统信息、备份与事件流

最后三组路由：关于页、备份、SSE 事件流。

**Files:**
- Create: `hub/api/handlers_system.go`
- Test: `hub/api/handlers_system_test.go`

**Interfaces:**
- Consumes（本任务用到的已有接口，签名与文档注释原样列出）:

  `internal/semver`（计划 1）

  ```go
  // Valid reports whether s is a semantic version of the form
  // MAJOR.MINOR.PATCH[-PRERELEASE][+BUILD]. A single leading "v" is tolerated.
  func Valid(s string) bool
  // Compare returns -1, 0 or 1 depending on whether a is lower than, equal to
  // or higher than b. A leading "v" is tolerated, build metadata is ignored and
  // a pre-release is lower than its release. An invalid version is lower than
  // any valid version; two invalid versions compare equal.
  func Compare(a, b string) int
  ```

  `proto/meta`（计划 1）

  ```go
  const (
  	Name         = "OmniViewPlus"
  	Repo         = "tsix2019/omniviewplus"
  	RepoURL      = "https://github.com/tsix2019/omniviewplus"
  	IssuesURL    = "https://github.com/tsix2019/omniviewplus/issues"
  	SiteURL      = "https://tsix2019.github.io/omniviewplus/"
  	ContactEmail = "tsix2019@gmail.com"
  	License      = "Apache-2.0"
  )
  // Injected at build time with -ldflags "-X", for example
  // -X github.com/tsix2019/omniviewplus/proto/meta.Version=0.1.0
  var (
  	Version = "dev"
  	Commit  = "none"
  	Date    = "unknown"
  )
  ```

  `hub/config`（计划 3）

  ```go
  type Retention struct{ Raw, M1, H1, Alerts, Audit time.Duration }
  type Backup struct {
  	Dir      string
  	Interval time.Duration // 0 disables scheduled backups
  	Keep     int
  }
  type Update struct {
  	Check        bool
  	GitHubMirror string
  }
  type Config struct {
  	Listen         string
  	DataDir        string
  	PublicURL      string
  	TLSCert        string
  	TLSKey         string
  	TrustedProxies []netip.Prefix
  	ReportInterval time.Duration
  	Retention      Retention
  	MinFreeMB      int
  	Backup         Backup
  	MasterKey      string
  	Update         Update
  	LogLevel       string
  	ConfigFile     string
  }
  ```

  `hub/maintenance`（计划 3）

  ```go
  type BackupInfo struct {
  	Name      string
  	Size      int64
  	CreatedAt int64 // Unix milliseconds, taken from the file name
  }
  // Backup writes a consistent snapshot to dir/ovp-YYYYMMDD-HHMMSS.db (UTC)
  // and then prunes all but the newest keep snapshots.
  func Backup(ctx context.Context, st *store.Store, dir string, keep int, clk clock.Clock) (BackupInfo, error)
  // ListBackups returns the snapshots in dir, newest first.
  func ListBackups(dir string) ([]BackupInfo, error)
  ```

  `hub/auth`（本计划 Task 4）

  ```go
  // Role is a user role. Roles are ordered viewer < operator < admin.
  type Role string

  const (
  	RoleViewer   Role = "viewer"
  	RoleOperator Role = "operator"
  	RoleAdmin    Role = "admin"
  )

  // Valid reports whether r is one of the three known roles.
  func (r Role) Valid() bool
  ```

  `hub/auth`（本计划 Task 5）

  ```go
  const (
  	SessionCookie = "ovp_session"
  	SessionTTL = 7 * 24 * time.Hour
  	APITokenPrefix = ingest.PrefixAPI
  )
  ```

  `hub/stream`（本计划 Task 6）

  ```go
  // Bus fans events out to subscribers by topic.
  type Bus struct { /* … */ }

  // Publish marshals data and delivers it to every subscriber of topic. It
  // never blocks: a subscriber whose buffer is full loses its oldest event.
  func (b *Bus) Publish(topic, name string, data any)

  // HasSubscribers reports whether anyone is subscribed to topic.
  func (b *Bus) HasSubscribers(topic string) bool
  ```

  `hub/stream`（本计划 Task 7）

  ```go
  const (
  	TopicOverview = "overview"
  	TopicAlerts   = "alerts"


  	SummaryInterval = 5 * time.Second
  	BoostInterval = 60 * time.Second
  	MaxTopics = 32
  )

  // ParseTopics validates the comma-separated topics query parameter:
  // "overview", "alerts" and "device:<id>", at least one, at most MaxTopics,
  // duplicates removed.
  func ParseTopics(raw string) ([]string, error)

  // StatusEvent is the data of "device.status" on the overview topic.
  type StatusEvent struct {
  	ID       int64 `json:"id"`
  	Online   bool  `json:"online"`
  	LastSeen int64 `json:"last_seen"`
  }
  ```

  `hub/stream`（本计划 Task 8）

  ```go
  const (
  	MaxStreamsPerUser = 6
  	KeepAliveInterval = 20 * time.Second
  )

  // ErrTooManyStreams is returned by Serve when the user is at MaxStreamsPerUser.
  var ErrTooManyStreams = errors.New("stream: too many concurrent streams")

  // SSE serves bus events as Server-Sent Events.
  type SSE struct { /* … */ }

  // Active returns the number of open streams of a user.
  func (s *SSE) Active(userID int64) int

  // Serve streams the events of topics to w until the client disconnects.
  // topics must already be validated with ParseTopics. It returns
  // ErrTooManyStreams before writing anything when the user is at the limit;
  // once the stream has started it always returns nil.
  //
  // Wire format: the stream opens with the comment ": ok", each event is
  // "event: <name>\ndata: <json>\n\n", and ": keep-alive" is sent every
  // KeepAliveInterval.
  func (s *SSE) Serve(w http.ResponseWriter, r *http.Request, userID int64, topics []string) error
  ```

  `hub/api`（本计划 Task 10）

  ```go
  // Error builds an error that Handle renders as
  // {"error": {"code": code, "message": message}} with the given status.
  func Error(status int, code, message string) error

  func badRequest(message string) error

  func notFound() error

  // WriteJSON writes v as JSON with the given status.
  func WriteJSON(w http.ResponseWriter, status int, v any)

  // list is the envelope of every list response.
  type list[T any] struct {
  	Items      []T     `json:"items"`
  	NextCursor *string `json:"next_cursor"`
  }

  // newList wraps items (never encoding null for an empty list) without a next page.
  func newList[T any](items []T) list[T]

  func (s *Server) backupDir() string

  func (s *Server) backupKeep() int

  func (s *Server) updateCheckEnabled() bool

  // Deps is everything the API needs from the rest of the hub.
  type Deps struct {
  	Store  *store.Store
  	Ingest *ingest.Hub
  	Bus    *stream.Bus
  	Secret *secret.Box
  	Clock  clock.Clock
  	Config *config.Config
  }

  // HandlerFunc is a route handler; a returned error is rendered by Handle.
  type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

  // Route describes one registered API route.
  type Route struct {
  	Pattern string    // e.g. "GET /api/v1/devices/{id}"
  	Min     auth.Role // lowest role allowed; empty for public routes
  	Public  bool
  }

  // ingestAPI is the part of *ingest.Hub the handlers use; tests replace it.
  type ingestAPI interface {
  	Online(deviceID int64) bool
  	PushConfig(deviceID int64)
  	RefreshHardware(deviceID int64) bool
  	Disconnect(deviceID int64, code int)
  }

  // Server is the hub's HTTP API.
  type Server struct {
  	d    Deps
  	mux  *http.ServeMux
  	auth *auth.Service
  	sse  *stream.SSE
  	ing  ingestAPI

  	setupDone atomic.Bool

  	mu         sync.Mutex
  	routes     []Route
  	fallback   http.Handler
  	onSecurity func(title, body string)
  }

  // registrars lets each handlers_*.go file add its routes from init()
  // without editing New.
  var registrars []func(*Server)

  // Handle registers a route with role checking, auditing and uniform error
  // handling; pattern looks like "GET /api/v1/rules". The caller must hold at
  // least role min. State-changing requests that succeed without the handler
  // calling Audit are audited automatically as "http.<method>".
  func (s *Server) Handle(pattern string, min auth.Role, h HandlerFunc)

  // principal returns the authenticated caller; it panics on public routes.
  func principal(r *http.Request) *auth.Principal

  // Audit appends an audit log entry attributed to the caller of r. action
  // looks like "device.create", target like "device:12"; detail is marshalled
  // to JSON and must not contain secrets (nil becomes {}).
  func (s *Server) Audit(r *http.Request, action, target string, detail any)

  // checkContract validates a recorded response against openapi.yaml. Every
  // request sent through env.send passes through here, so each handler test is
  // also a contract test.
  func checkContract(t *testing.T, pattern string, req *http.Request, status int, header http.Header, body []byte)

  // fakeIngest stands in for *ingest.Hub and records what the handlers ask of it.
  type fakeIngest struct {
  	mu           sync.Mutex
  	online       map[int64]bool
  	pushed       []int64
  	refreshed    []int64
  	disconnected []string // "<device>:<code>"
  }

  type env struct {
  	srv *Server
  	h   http.Handler
  	st  *store.Store
  	clk *clock.Fake
  	bus *stream.Bus
  	ing *fakeIngest
  	cfg *config.Config
  	dir string
  	seq int
  }

  // actor is a user the tests send requests as: a cookie session or an API token.
  type actor struct {
  	id     int64
  	name   string
  	cookie string
  	token  string
  }

  // newEnv is newBareEnv plus one administrator, so the setup gate is open.
  func newEnv(t *testing.T, tweak ...func(*config.Config)) *env

  // actor creates a fresh user with the role and a cookie session for it.
  func (e *env) actor(t *testing.T, role auth.Role) *actor

  // do is newReq followed by send.
  func (e *env) do(t *testing.T, a *actor, method, path string, body any) *httptest.ResponseRecorder

  func wantStatus(t *testing.T, rec *httptest.ResponseRecorder, status int)

  func wantError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string)

  // decode unmarshals a response body into T, failing on unknown fields so
  // that a test notices fields it does not know about.
  func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T

  // wantAudit checks the newest audit entry.
  func (e *env) wantAudit(t *testing.T, action, target, username string)

  func (e *env) auditCount(t *testing.T) int
  ```

- Produces: 无新的 Go 接口（见下方说明）。

**路由与行为**

- `GET /api/v1/system/about`（viewer）→ 规格第 11 节给出的结构。版本等信息取自 `proto/meta`。`install_type` 读环境变量 `OVP_INSTALL_TYPE`（Docker 镜像和软件包会设置它），缺省 `binary`。`update` 对象：`enabled` 来自配置 `update.check`；`latest`、`checked_at`、`notes_url` 读 `settings` 表的 `update.latest`、`update.checked_at`、`update.notes_url` 三个键（由计划 7 的检查器写入），没有时为 `null`；`available` 当且仅当 `latest` 存在且 `semver.Compare(latest, meta.Version) > 0`。
- `GET /api/v1/system/backups`（admin）→ `maintenance.ListBackups` 的结果；`POST /api/v1/system/backups`（admin）→ 立即调用 `maintenance.Backup`，`201` 返回新备份的信息。备份目录是配置的 `backup.dir`，为空时是 `<data_dir>/backups`。
- `GET /api/v1/system/backups/{name}`（admin）→ 以附件形式下载。`name` 必须匹配 `^ovp-[0-9]{8}-[0-9]{6}\.db$`，否则 `404`——这条规则同时挡住了路径穿越。下载是 GET 但会写审计 `backup.download`：备份里有全部数据。
- `GET /api/v1/stream?topics=`（viewer）：`stream.ParseTopics` 失败 → `400 bad_request`；`stream.SSE.Serve` 返回 `ErrTooManyStreams` → `429 too_many_streams`；否则保持连接直到客户端断开。
- 流的测试用真实的 `httptest.Server`，并且先 `t.Cleanup(srv.Close)` 再打开流（反过来的话 `Close` 会等待还开着的流而卡住）；等待事件用带上限的读取循环，不睡眠。

- [ ] **Step 1: 写失败的测试**

创建 `hub/api/handlers_system_test.go`：

```go
package api

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/hub/stream"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

func TestAboutNeverChecked(t *testing.T) {
	t.Setenv("OVP_INSTALL_TYPE", "")
	e := newEnv(t)
	rec := e.do(t, e.actor(t, auth.RoleViewer), "GET", "/api/v1/system/about", nil)
	wantStatus(t, rec, 200)
	got := decode[aboutJSON](t, rec)
	want := aboutJSON{
		Name: "OmniViewPlus", Version: meta.Version, Commit: meta.Commit, Built: meta.Date,
		RepoURL: "https://github.com/tsix2019/omniviewplus", IssuesURL: "https://github.com/tsix2019/omniviewplus/issues",
		SiteURL: "https://tsix2019.github.io/omniviewplus/", ContactEmail: "tsix2019@gmail.com", License: "Apache-2.0",
		InstallType: "binary", Update: updateJSON{Enabled: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("about = %+v\nwant    %+v", got, want)
	}
	if !strings.Contains(rec.Body.String(), `"checked_at":null,"latest":null,"available":false,"notes_url":null`) {
		t.Fatalf("never-checked update block = %s", rec.Body.String())
	}
}

func TestAboutWithUpdateInfo(t *testing.T) {
	t.Setenv("OVP_INSTALL_TYPE", "docker")
	oldVersion := meta.Version
	meta.Version = "0.1.0"
	t.Cleanup(func() { meta.Version = oldVersion })

	e := newEnv(t, func(c *config.Config) { c.Update.Check = false })
	ctx := context.Background()
	viewer := e.actor(t, auth.RoleViewer)
	set := func(latest string) updateJSON {
		e.st.SetSetting(ctx, "update.latest", latest)
		e.st.SetSetting(ctx, "update.checked_at", "1790000000000")
		e.st.SetSetting(ctx, "update.notes_url", "https://github.com/tsix2019/omniviewplus/releases/tag/v"+latest)
		rec := e.do(t, viewer, "GET", "/api/v1/system/about", nil)
		wantStatus(t, rec, 200)
		got := decode[aboutJSON](t, rec)
		if got.InstallType != "docker" || got.Version != meta.Version {
			t.Fatalf("about = %+v", got)
		}
		return got.Update
	}

	up := set("0.2.0")
	if up.Enabled || up.CheckedAt == nil || *up.CheckedAt != 1790000000000 || up.Latest == nil || *up.Latest != "0.2.0" || !up.Available ||
		up.NotesURL == nil || *up.NotesURL != "https://github.com/tsix2019/omniviewplus/releases/tag/v0.2.0" {
		t.Fatalf("update = %+v", up)
	}
	if up := set("0.1.0"); up.Available {
		t.Fatal("available = true although latest equals the running version")
	}
	if up := set("0.0.9"); up.Available {
		t.Fatal("available = true although latest is older")
	}

	meta.Version = "dev" // development builds never claim an update
	if up := set("0.2.0"); up.Available {
		t.Fatal("available = true on a dev build")
	}
}

func TestBackups(t *testing.T) {
	e := newEnv(t)
	admin := e.actor(t, auth.RoleAdmin)

	rec := e.do(t, admin, "GET", "/api/v1/system/backups", nil)
	wantStatus(t, rec, 200)
	if l := decode[list[backupJSON]](t, rec); l.Items == nil || len(l.Items) != 0 {
		t.Fatalf("empty list = %+v", l)
	}

	rec = e.do(t, admin, "POST", "/api/v1/system/backups", nil)
	wantStatus(t, rec, 201)
	b := decode[backupJSON](t, rec)
	if !backupNameRe.MatchString(b.Name) || b.Size <= 0 || b.CreatedAt == 0 {
		t.Fatalf("backup = %+v", b)
	}
	// Default directory is <data_dir>/backups.
	onDisk, err := os.ReadFile(filepath.Join(e.dir, "backups", b.Name))
	if err != nil {
		t.Fatalf("backup file: %v", err)
	}
	e.wantAudit(t, "backup.create", "backup:"+b.Name, admin.name)

	// Files that are not backups are neither listed nor served.
	os.WriteFile(filepath.Join(e.dir, "backups", "notes.txt"), []byte("x"), 0o600)
	if l := decode[list[backupJSON]](t, e.do(t, admin, "GET", "/api/v1/system/backups", nil)); len(l.Items) != 1 || l.Items[0].Name != b.Name || l.Items[0].Size != b.Size {
		t.Fatalf("list = %+v", l)
	}

	rec = e.do(t, admin, "GET", "/api/v1/system/backups/"+b.Name, nil)
	wantStatus(t, rec, 200)
	if rec.Header().Get("Content-Type") != "application/octet-stream" ||
		rec.Header().Get("Content-Disposition") != `attachment; filename="`+b.Name+`"` ||
		rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("download headers = %v", rec.Header())
	}
	if rec.Body.String() != string(onDisk) {
		t.Fatal("downloaded bytes differ from the file on disk")
	}
	e.wantAudit(t, "backup.download", "backup:"+b.Name, admin.name)

	for _, name := range []string{"notes.txt", "ovp-20270115-030000.db", "..%2F..%2Fovp.db", "ovp-2027.db"} {
		wantError(t, e.do(t, admin, "GET", "/api/v1/system/backups/"+name, nil), 404, "not_found")
	}
}

func TestBackupsHonourConfiguredDir(t *testing.T) {
	custom := filepath.Join(t.TempDir(), "elsewhere")
	e := newEnv(t, func(c *config.Config) { c.Backup.Dir = custom })
	rec := e.do(t, e.actor(t, auth.RoleAdmin), "POST", "/api/v1/system/backups", nil)
	wantStatus(t, rec, 201)
	if _, err := os.Stat(filepath.Join(custom, decode[backupJSON](t, rec).Name)); err != nil {
		t.Fatalf("backup not written to backup.dir: %v", err)
	}
}

// spin waits (yielding, never sleeping) until cond is true or 5 s pass.
func spin(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		runtime.Gosched()
	}
}

func TestStreamRoute(t *testing.T) {
	e := newEnv(t)
	viewer := e.actor(t, auth.RoleViewer)

	// Rejections are ordinary JSON errors (and contract-checked by e.do).
	wantError(t, e.do(t, viewer, "GET", "/api/v1/stream", nil), 400, "bad_request")
	wantError(t, e.do(t, viewer, "GET", "/api/v1/stream?topics=secrets", nil), 400, "bad_request")
	wantError(t, e.do(t, nil, "GET", "/api/v1/stream?topics=overview", nil), 401, "unauthorized")

	// The stream itself needs a real connection.
	// Registered before any stream is opened: cleanups run last-in-first-out,
	// so every stream is cancelled before Close waits for the connections.
	srv := httptest.NewServer(e.h)
	t.Cleanup(srv.Close)
	open := func(topics string) (*http.Response, *bufio.Reader, context.CancelFunc) {
		ctx, cancel := context.WithCancel(context.Background())
		req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/v1/stream?topics="+topics, nil)
		req.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: viewer.cookie})
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cancel(); resp.Body.Close() })
		return resp, bufio.NewReader(resp.Body), cancel
	}
	frame := func(rd *bufio.Reader) string {
		var lines []string
		for {
			line, err := rd.ReadString('\n')
			if err != nil {
				t.Fatalf("read stream: %v", err)
			}
			if line = strings.TrimRight(line, "\n"); line == "" {
				return strings.Join(lines, "\n")
			}
			lines = append(lines, line)
		}
	}

	resp, rd, cancel := open("overview,device:7")
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("stream response = %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("security headers missing on the stream")
	}
	// The response head is the contract for this route: 200 text/event-stream.
	checkContract(t, "GET /api/v1/stream", resp.Request, resp.StatusCode, resp.Header, nil)
	if got := frame(rd); got != ": ok" {
		t.Fatalf("first frame = %q", got)
	}
	if !e.bus.HasSubscribers("device:7") {
		t.Fatal("the stream did not subscribe to device:7")
	}
	e.bus.Publish(stream.TopicOverview, "device.status", stream.StatusEvent{ID: 7, Online: true, LastSeen: 1})
	if got := frame(rd); got != "event: device.status\ndata: {\"id\":7,\"online\":true,\"last_seen\":1}" {
		t.Fatalf("frame = %q", got)
	}

	// Six streams per user; the seventh is refused; closing one frees a slot.
	for i := 0; i < stream.MaxStreamsPerUser-1; i++ {
		_, r, _ := open("alerts")
		frame(r)
	}
	over, _, _ := open("alerts")
	if over.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("7th stream status = %d; want 429", over.StatusCode)
	}
	cancel()
	spin(t, "the closed stream to free its slot", func() bool { return e.srv.sse.Active(viewer.id) == stream.MaxStreamsPerUser-1 })
	again, _, _ := open("alerts")
	if again.StatusCode != 200 {
		t.Fatalf("stream after release status = %d", again.StatusCode)
	}
	if n := e.auditCount(t); n != 0 {
		t.Fatalf("opening streams wrote %d audit entries", n)
	}
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/api/`

Expected: 编译失败（被测代码还不存在），输出类似：

```
hub/api/handlers_system_test.go:27:16: undefined: aboutJSON
hub/api/handlers_system_test.go:28:10: undefined: aboutJSON
hub/api/handlers_system_test.go:32:34: undefined: updateJSON
...
FAIL	github.com/tsix2019/omniviewplus/hub/api [build failed]
```

- [ ] **Step 3: 写实现**

创建 `hub/api/handlers_system.go`：

```go
package api

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/maintenance"
	"github.com/tsix2019/omniviewplus/hub/stream"
	"github.com/tsix2019/omniviewplus/internal/semver"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

func init() { registrars = append(registrars, (*Server).registerSystemRoutes) }

func (s *Server) registerSystemRoutes() {
	s.Handle("GET /api/v1/system/about", auth.RoleViewer, s.handleAbout)
	s.Handle("GET /api/v1/system/backups", auth.RoleAdmin, s.handleListBackups)
	s.Handle("POST /api/v1/system/backups", auth.RoleAdmin, s.handleCreateBackup)
	s.Handle("GET /api/v1/system/backups/{name}", auth.RoleAdmin, s.handleDownloadBackup)
	s.Handle("GET /api/v1/stream", auth.RoleViewer, s.handleStream)
}

// Settings keys written by the update checker (spec section 13).
const (
	settingUpdateLatest    = "update.latest"
	settingUpdateCheckedAt = "update.checked_at"
	settingUpdateNotesURL  = "update.notes_url"
)

type updateJSON struct {
	Enabled   bool    `json:"enabled"`
	CheckedAt *int64  `json:"checked_at"`
	Latest    *string `json:"latest"`
	Available bool    `json:"available"`
	NotesURL  *string `json:"notes_url"`
}

type aboutJSON struct {
	Name         string     `json:"name"`
	Version      string     `json:"version"`
	Commit       string     `json:"commit"`
	Built        string     `json:"built"`
	RepoURL      string     `json:"repo_url"`
	IssuesURL    string     `json:"issues_url"`
	SiteURL      string     `json:"site_url"`
	ContactEmail string     `json:"contact_email"`
	License      string     `json:"license"`
	InstallType  string     `json:"install_type"`
	Update       updateJSON `json:"update"`
}

// installType follows spec section 13: OVP_INSTALL_TYPE wins, otherwise "binary".
func installType() string {
	switch t := os.Getenv("OVP_INSTALL_TYPE"); t {
	case "docker", "package":
		return t
	}
	return "binary"
}

func (s *Server) handleAbout(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	up := updateJSON{Enabled: s.updateCheckEnabled()}
	// Absent keys mean the checker has never run: the fields stay null.
	if raw, ok, err := s.d.Store.GetSetting(ctx, settingUpdateCheckedAt); err != nil {
		return err
	} else if ok {
		if at, err := strconv.ParseInt(raw, 10, 64); err == nil {
			up.CheckedAt = &at
		}
	}
	if latest, ok, err := s.d.Store.GetSetting(ctx, settingUpdateLatest); err != nil {
		return err
	} else if ok && latest != "" {
		up.Latest = &latest
		up.Available = semver.Valid(latest) && semver.Valid(meta.Version) && semver.Compare(latest, meta.Version) > 0
	}
	if notes, ok, err := s.d.Store.GetSetting(ctx, settingUpdateNotesURL); err != nil {
		return err
	} else if ok && notes != "" {
		up.NotesURL = &notes
	}
	WriteJSON(w, http.StatusOK, aboutJSON{
		Name: meta.Name, Version: meta.Version, Commit: meta.Commit, Built: meta.Date,
		RepoURL: meta.RepoURL, IssuesURL: meta.IssuesURL, SiteURL: meta.SiteURL,
		ContactEmail: meta.ContactEmail, License: meta.License,
		InstallType: installType(), Update: up,
	})
	return nil
}

// backupJSON is the Backup schema.
type backupJSON struct {
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	CreatedAt int64  `json:"created_at"`
}

// backupNameRe is the only file-name shape the download route serves.
var backupNameRe = regexp.MustCompile(`^ovp-[0-9]{8}-[0-9]{6}\.db$`)

func (s *Server) handleListBackups(w http.ResponseWriter, r *http.Request) error {
	infos, err := maintenance.ListBackups(s.backupDir())
	if err != nil {
		return err
	}
	items := make([]backupJSON, 0, len(infos))
	for _, b := range infos {
		if backupNameRe.MatchString(b.Name) {
			items = append(items, backupJSON{Name: b.Name, Size: b.Size, CreatedAt: b.CreatedAt})
		}
	}
	WriteJSON(w, http.StatusOK, newList(items))
	return nil
}

func (s *Server) handleCreateBackup(w http.ResponseWriter, r *http.Request) error {
	info, err := maintenance.Backup(r.Context(), s.d.Store, s.backupDir(), s.backupKeep(), s.d.Clock)
	if err != nil {
		return err
	}
	s.Audit(r, "backup.create", "backup:"+info.Name, map[string]any{"size": info.Size})
	WriteJSON(w, http.StatusCreated, backupJSON{Name: info.Name, Size: info.Size, CreatedAt: info.CreatedAt})
	return nil
}

func (s *Server) handleDownloadBackup(w http.ResponseWriter, r *http.Request) error {
	name := r.PathValue("name")
	if !backupNameRe.MatchString(name) { // also rules out any path traversal
		return notFound()
	}
	f, err := os.Open(filepath.Join(s.backupDir(), name))
	if errors.Is(err, os.ErrNotExist) {
		return notFound()
	}
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	// A backup holds password hashes and every setting: record who took a copy.
	s.Audit(r, "backup.download", "backup:"+name, nil)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, name, fi.ModTime(), f)
	return nil
}

func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) error {
	topics, err := stream.ParseTopics(r.URL.Query().Get("topics"))
	if err != nil {
		return badRequest(`topics must be a comma-separated list of "overview", "alerts" and "device:<id>" (at most 32)`)
	}
	err = s.sse.Serve(w, r, principal(r).UserID, topics)
	if errors.Is(err, stream.ErrTooManyStreams) {
		return Error(http.StatusTooManyRequests, "too_many_streams", "at most 6 concurrent event streams per user")
	}
	return err
}
```

- [ ] **Step 4: 运行测试，确认通过**

Run: `go test ./hub/api/`

Expected: `ok  	github.com/tsix2019/omniviewplus/hub/api	<耗时>`，没有 `FAIL`。

Run: `go vet ./hub/api/`

Expected: 没有任何输出。

- [ ] **Step 5: 提交**

```bash
git add hub/api/handlers_system_test.go hub/api/handlers_system.go
git commit -m "feat(api): add about, backup and event stream routes"
```

---

### Task 17: 接口：契约与权限的整体守护测试

前面每个路由任务都有自己的用例；这个任务加的是**对全部路由一视同仁**的守护测试。它们遍历 `Server.Routes()`，所以计划 5、7 之后注册的路由（只要测试环境里注册了）也会被同样检查。本任务没有产品代码。

**Files:**
- Test: `hub/api/contract_test.go`

**Interfaces:**
- Consumes（本任务用到的已有接口，签名与文档注释原样列出）:

  `hub/auth`（本计划 Task 4）

  ```go
  // Role is a user role. Roles are ordered viewer < operator < admin.
  type Role string

  const (
  	RoleViewer   Role = "viewer"
  	RoleOperator Role = "operator"
  	RoleAdmin    Role = "admin"
  )

  // AtLeast reports whether r grants everything min grants. Unknown roles grant nothing.
  func (r Role) AtLeast(min Role) bool
  ```

  `hub/api`（本计划 Task 10）

  ```go
  // list is the envelope of every list response.
  type list[T any] struct {
  	Items      []T     `json:"items"`
  	NextCursor *string `json:"next_cursor"`
  }

  // Deps is everything the API needs from the rest of the hub.
  type Deps struct {
  	Store  *store.Store
  	Ingest *ingest.Hub
  	Bus    *stream.Bus
  	Secret *secret.Box
  	Clock  clock.Clock
  	Config *config.Config
  }

  // Route describes one registered API route.
  type Route struct {
  	Pattern string    // e.g. "GET /api/v1/devices/{id}"
  	Min     auth.Role // lowest role allowed; empty for public routes
  	Public  bool
  }

  // ingestAPI is the part of *ingest.Hub the handlers use; tests replace it.
  type ingestAPI interface {
  	Online(deviceID int64) bool
  	PushConfig(deviceID int64)
  	RefreshHardware(deviceID int64) bool
  	Disconnect(deviceID int64, code int)
  }

  // Server is the hub's HTTP API.
  type Server struct {
  	d    Deps
  	mux  *http.ServeMux
  	auth *auth.Service
  	sse  *stream.SSE
  	ing  ingestAPI

  	setupDone atomic.Bool

  	mu         sync.Mutex
  	routes     []Route
  	fallback   http.Handler
  	onSecurity func(title, body string)
  }

  // Routes lists the API routes registered so far.
  func (s *Server) Routes() []Route

  func isMutating(method string) bool

  var (
  	specOnce sync.Once
  	specDoc  *openapi3.T
  	specErr  error

  	coveredMu   sync.Mutex
  	covered     = map[string]bool{} // route pattern -> a 2xx response was validated
  	knownRoutes = map[string]bool{} // every API route any test server registered
  )

  func loadSpec(t *testing.T) *openapi3.T

  // operationFor finds the OpenAPI operation of a mux pattern such as "GET /api/v1/devices/{id}".
  func operationFor(doc *openapi3.T, pattern string) (*openapi3.PathItem, *openapi3.Operation, string, string)

  // fakeIngest stands in for *ingest.Hub and records what the handlers ask of it.
  type fakeIngest struct {
  	mu           sync.Mutex
  	online       map[int64]bool
  	pushed       []int64
  	refreshed    []int64
  	disconnected []string // "<device>:<code>"
  }

  type env struct {
  	srv *Server
  	h   http.Handler
  	st  *store.Store
  	clk *clock.Fake
  	bus *stream.Bus
  	ing *fakeIngest
  	cfg *config.Config
  	dir string
  	seq int
  }

  // actor is a user the tests send requests as: a cookie session or an API token.
  type actor struct {
  	id     int64
  	name   string
  	cookie string
  	token  string
  }

  // newEnv is newBareEnv plus one administrator, so the setup gate is open.
  func newEnv(t *testing.T, tweak ...func(*config.Config)) *env

  // actor creates a fresh user with the role and a cookie session for it.
  func (e *env) actor(t *testing.T, role auth.Role) *actor

  // tokenActor creates a fresh user with the role and an API token of the scope.
  func (e *env) tokenActor(t *testing.T, role auth.Role, scope string) *actor

  // isAPIRoute reports whether pattern was registered through Handle or
  // handlePublic and is not one of the tests' own routes.
  func (e *env) isAPIRoute(pattern string) bool

  // do is newReq followed by send.
  func (e *env) do(t *testing.T, a *actor, method, path string, body any) *httptest.ResponseRecorder

  func wantError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string)

  func (e *env) auditCount(t *testing.T) int
  ```

  `hub/api`（本计划 Task 12）

  ```go
  // addDevice creates a device directly in the store.
  func (e *env) addDevice(t *testing.T, name, group string) int64
  ```

- Produces: 无新的 Go 接口（见下方说明）。

**这些测试保证什么**

- `TestMain`：整包测试全部通过后，检查每一条已注册的 API 路由是否至少有一个 2xx 响应被 `checkContract` 校验过；有漏掉的就让测试进程失败并列出路由。只在完整运行时生效——命令行带了 `-run`、`-skip` 或 `-list` 时跳过。
- `TestRoutesMatchOpenAPI`：每条路由在 `openapi.yaml` 里都有对应的操作，并且代码里的「公开/最低角色」与文档的 `security: []`/`x-min-role` 一致。反方向（文档里有而代码里没有）不检查，因为文档里还会有计划 5、7 的路径。
- `TestPublicRoutesAreExactlyTheExpectedOnes`：公开路由只有三条。以后谁想加公开路由，必须改这个清单。
- `TestRoleRestrictions`：对每条路由，匿名 → 401；低于最低角色的每个角色 → 403 `forbidden`；最低角色及以上不会得到 401 或 `forbidden`。
- `TestReadOnlyTokenCannotChangeAnything`：`read` 令牌对每条状态变更路由都得到 `403 read_only_token`。
- `TestViewerCanOnlyChangeOwnAccount`：viewer 能通过权限检查的状态变更路由只有 `/api/v1/me…` 和登出。
- `TestEveryChangeIsAudited`：对每条状态变更路由用管理员发一个能成功的请求，审计条数必须增加。

- [ ] **Step 1: 写测试**

创建 `hub/api/contract_test.go`：

```go
package api

import (
	"flag"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
)

// TestMain enforces the rule "every REST route has at least one test whose
// response is validated against openapi.yaml": env.send records each route
// that produced a validated 2xx response, and after a full, green run every
// registered route must be in that set.
func TestMain(m *testing.M) {
	code := m.Run()
	if code == 0 && fullRun() {
		if missing := uncoveredRoutes(); len(missing) > 0 {
			fmt.Fprintf(os.Stderr, "FAIL: routes without a contract test (no validated 2xx response):\n  %s\n", strings.Join(missing, "\n  "))
			code = 1
		}
	}
	os.Exit(code)
}

// fullRun reports whether the whole package ran once in order (no -run, -skip or -list filter).
func fullRun() bool {
	for _, name := range []string{"test.run", "test.skip", "test.list"} {
		if f := flag.Lookup(name); f != nil && f.Value.String() != "" {
			return false
		}
	}
	return true
}

func uncoveredRoutes() []string {
	coveredMu.Lock()
	defer coveredMu.Unlock()
	var missing []string
	for pattern := range knownRoutes {
		if !covered[pattern] {
			missing = append(missing, pattern)
		}
	}
	sort.Strings(missing)
	return missing
}

// concretePath fills the wildcards of a route pattern.
func concretePath(pattern string) (method, path string) {
	method, path, _ = strings.Cut(pattern, " ")
	path = strings.ReplaceAll(path, "{id}", "1")
	path = strings.ReplaceAll(path, "{name}", "ovp-20270115-030000.db")
	if strings.Contains(path, "{") {
		panic("contract_test: teach concretePath about the wildcard in " + pattern)
	}
	return method, path
}

func apiRoutes(e *env) []Route {
	var out []Route
	for _, rt := range e.srv.Routes() {
		if e.isAPIRoute(rt.Pattern) {
			out = append(out, rt)
		}
	}
	return out
}

// Every route is described in openapi.yaml with the same access level.
func TestRoutesMatchOpenAPI(t *testing.T) {
	e := newEnv(t)
	doc := loadSpec(t)
	for _, rt := range apiRoutes(e) {
		_, op, _, _ := operationFor(doc, rt.Pattern)
		if op == nil {
			t.Errorf("%s is not described in proto/openapi.yaml", rt.Pattern)
			continue
		}
		public := op.Security != nil && len(*op.Security) == 0
		role, _ := op.Extensions["x-min-role"].(string)
		if public != rt.Public || role != string(rt.Min) {
			t.Errorf("%s: code says public=%v min=%q, openapi.yaml says public=%v x-min-role=%q",
				rt.Pattern, rt.Public, rt.Min, public, role)
		}
	}
}

func TestPublicRoutesAreExactlyTheExpectedOnes(t *testing.T) {
	e := newEnv(t)
	var got []string
	for _, rt := range apiRoutes(e) {
		if rt.Public {
			got = append(got, rt.Pattern)
		}
	}
	sort.Strings(got)
	want := []string{"GET /api/v1/setup", "POST /api/v1/auth/login", "POST /api/v1/setup"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("public routes = %v\nwant           %v", got, want)
	}
}

// The role table of spec section 10, checked for every route: anonymous
// callers get 401, roles below the route's minimum get 403, and the minimum
// role and everyone above it get past the access checks.
func TestRoleRestrictions(t *testing.T) {
	roles := []auth.Role{auth.RoleViewer, auth.RoleOperator, auth.RoleAdmin}
	for _, rt := range apiRoutes(newEnv(t)) {
		if rt.Public {
			continue
		}
		method, path := concretePath(rt.Pattern)
		t.Run(rt.Pattern, func(t *testing.T) {
			e := newEnv(t) // a fresh database per route: some of these requests delete things
			wantError(t, e.do(t, nil, method, path, nil), 401, "unauthorized")
			for _, role := range roles {
				rec := e.do(t, e.actor(t, role), method, path, nil)
				if !role.AtLeast(rt.Min) {
					wantError(t, rec, 403, "forbidden")
					continue
				}
				if rec.Code == 401 || rec.Code == 403 {
					t.Errorf("%s as %s: status = %d; the role is sufficient\nbody: %s", rt.Pattern, role, rec.Code, rec.Body.String())
				}
			}
		})
	}
}

// A read-scope API token can call every GET route its owner may call and no other.
func TestReadOnlyTokenCannotChangeAnything(t *testing.T) {
	for _, rt := range apiRoutes(newEnv(t)) {
		if rt.Public {
			continue
		}
		method, path := concretePath(rt.Pattern)
		t.Run(rt.Pattern, func(t *testing.T) {
			e := newEnv(t)
			rec := e.do(t, e.tokenActor(t, auth.RoleAdmin, "read"), method, path, nil)
			if isMutating(method) {
				wantError(t, rec, 403, "read_only_token")
			} else if rec.Code == 401 || rec.Code == 403 {
				t.Errorf("read token refused on %s: %d %s", rt.Pattern, rec.Code, rec.Body.String())
			}
		})
	}
}

// Acceptance criterion 11: a viewer cannot change anything except their own
// account. Any new state-changing route open to viewers must be added here
// deliberately.
func TestViewerCanOnlyChangeOwnAccount(t *testing.T) {
	e := newEnv(t)
	var got []string
	for _, rt := range apiRoutes(e) {
		method, _, _ := strings.Cut(rt.Pattern, " ")
		if !rt.Public && rt.Min == auth.RoleViewer && isMutating(method) {
			got = append(got, rt.Pattern)
		}
	}
	sort.Strings(got)
	want := []string{
		"DELETE /api/v1/me/tokens/{id}",
		"DELETE /api/v1/me/totp",
		"PATCH /api/v1/me",
		"POST /api/v1/auth/logout",
		"POST /api/v1/me/password",
		"POST /api/v1/me/tokens",
		"POST /api/v1/me/totp/begin",
		"POST /api/v1/me/totp/confirm",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("state-changing routes open to viewers = %v\nwant %v", got, want)
	}
}

// Acceptance criterion 11, second half: every successful state-changing
// request leaves an audit entry. The handler tests check the specific
// actions; this sweeps all routes for one that slipped through.
func TestEveryChangeIsAudited(t *testing.T) {
	for _, rt := range apiRoutes(newEnv(t)) {
		method, path := concretePath(rt.Pattern)
		if rt.Public || !isMutating(method) {
			continue
		}
		t.Run(rt.Pattern, func(t *testing.T) {
			e := newEnv(t)
			e.addDevice(t, "web-1", "") // device 1, so {id}=1 exists where a device is expected
			a := e.actor(t, auth.RoleAdmin)
			before := e.auditCount(t)
			rec := e.do(t, a, method, path, nil)
			after := e.auditCount(t)
			switch {
			case rec.Code >= 200 && rec.Code < 300 && after == before:
				t.Errorf("%s succeeded (%d) without an audit entry", rt.Pattern, rec.Code)
			case rec.Code >= 400 && after != before:
				t.Errorf("%s failed (%d) but wrote an audit entry", rt.Pattern, rec.Code)
			}
		})
	}
}
```

- [ ] **Step 2: 运行整包测试**

Run: `go test ./hub/api/`

Expected: `ok  	github.com/tsix2019/omniviewplus/hub/api	<耗时>`。

这些是守护测试，前面的任务做对了它们就直接通过。如果失败，按提示修前面的遗漏，不要放宽这里的断言：

- `routes without a validated 2xx response: [...]`：列出的路由没有任何一个成功的请求经过 `e.send`，回到它所在任务补一个成功用例。
- `code says ... openapi.yaml says ...`：`Handle` 的角色与 `proto/openapi.yaml` 的 `x-min-role` 不一致，以规格第 10、11 节为准改其中一边。
- `... has no operation in openapi.yaml`：文档漏了这条路由。

- [ ] **Step 3: 确认守护测试真的会失败**

临时把文档改错，看测试能不能发现。在 `proto/openapi.yaml` 里找到 `/api/v1/users:` 下 `get:` 的 `x-min-role: admin`，改成 `x-min-role: viewer`，然后：

Run: `go test ./hub/api/ -run TestRoutesMatchOpenAPI`

Expected: 失败，输出包含：

```
--- FAIL: TestRoutesMatchOpenAPI
    contract_test.go:87: GET /api/v1/users: code says public=false min="admin", openapi.yaml says public=false x-min-role="viewer"
```

然后还原并确认恢复：

```bash
git checkout -- proto/openapi.yaml
go test ./hub/api/ -run TestRoutesMatchOpenAPI
```

Expected: `ok  	github.com/tsix2019/omniviewplus/hub/api	<耗时>`。

- [ ] **Step 4: 跑一遍本计划到目前为止的全部包**

Run: `go test ./hub/store/ ./hub/auth/ ./hub/stream/ ./hub/api/ ./proto/`

Expected: 五行 `ok`。

Run: `go vet ./hub/api/`

Expected: 没有任何输出。

- [ ] **Step 5: 提交**

```bash
git add hub/api/contract_test.go
git commit -m "test(api): enforce OpenAPI coverage, role restrictions and audit for every route"
```

---

### Task 18: 内嵌网页面板（`hub/webui`）

把前端构建产物嵌进二进制并提供静态服务。按规格 19.1：`hub/webui/dist/` 不入库（计划 1 的 `.gitignore` 已忽略它），由构建脚本在编译服务端之前把 `web/dist` 复制过来；带 `nowebui` 构建标签时改为嵌入入库的占位页 `hub/webui/placeholder/`，这样后端开发和测试不需要 Node 工具链。

因此：**没有前端产物时，本包以及导入它的 `hub/cmd/ovp-hub` 必须带 `-tags nowebui` 才能编译。** 本计划的命令都已带上。

**Files:**
- Create: `hub/webui/webui.go`
- Create: `hub/webui/embed_dist.go`
- Create: `hub/webui/embed_stub.go`
- Create: `hub/webui/placeholder/index.html`
- Test: `hub/webui/webui_test.go`

**Interfaces:**
- Consumes: 无（只用标准库）。

- Produces（后续任务依赖的名字与类型；实现见各步骤的完整代码）:

  `hub/webui/webui.go`

  ```go
  func Handler() http.Handler
  ```

**行为要点**

- `Handler()` 返回内嵌文件系统的处理器；`newHandler(fsys)` 是它的可测试内核，测试用 `fstest.MapFS` 模拟构建产物。
- 只接受 GET 和 HEAD，其余 `405` 并带 `Allow: GET, HEAD`。
- 存在的文件原样返回。`assets/` 下的文件（Vite 输出，文件名带内容哈希）加 `Cache-Control: public, max-age=31536000, immutable`，其余文件 `no-cache`——`index.html`、`sw.js`、`manifest.webmanifest` 必须每次重新验证，否则发了新版本用户还拿着旧壳。
- 不存在的路径：带扩展名（除 `.html`）的是真 404，脚本或图片请求绝不能拿到 HTML；其余当作单页应用的前端路由，返回 `index.html`（`/devices/12` 刷新后仍然能打开）。
- `api/`、`ws/`、`dl/` 开头的路径即使落到这里也返回 404，绝不返回面板的 HTML——这些前缀属于别的处理器，没挂上时应该暴露为错误。
- 文件系统里没有 `index.html` 时，页面请求返回 404 和一句说明。
- `//go:embed all:dist` 的 `all:` 前缀不能省：Vite 会输出以 `_` 或 `.` 开头的文件，默认的 embed 规则会跳过它们。
- 占位页必须遵守服务端的 CSP（`default-src 'self'; style-src 'self' 'unsafe-inline'`）：不含脚本、不引用外部资源。测试会检查。
- 安全响应头不在这里加：`serve` 把本处理器设为 `api.Server` 的回退（Task 19），由 `Server.Handler()` 统一加。

- [ ] **Step 1: 写失败的测试**

创建 `hub/webui/webui_test.go`：

```go
package webui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

const testIndex = `<!doctype html><title>panel</title><div id="app"></div>`

func builtPanel() fstest.MapFS {
	return fstest.MapFS{
		"index.html":           {Data: []byte(testIndex)},
		"assets/app-3f9a1c.js": {Data: []byte(`console.log("app")`)},
		"assets/_plugin.css":   {Data: []byte(`body{}`)},
		"favicon.svg":          {Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)},
		"sw.js":                {Data: []byte(`self.addEventListener("fetch",()=>{})`)},
		"manifest.webmanifest": {Data: []byte(`{"name":"OmniViewPlus"}`)},
	}
}

func get(h http.Handler, method, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func TestServesFilesAndFallsBackToIndex(t *testing.T) {
	h := newHandler(builtPanel())
	cases := []struct {
		target    string
		status    int
		bodyHas   string
		typeHas   string
		cacheCtrl string
	}{
		{"/", 200, testIndex, "text/html", "no-cache"},
		{"/index.html", 200, testIndex, "text/html", "no-cache"},
		// Client-side routes (spec 14.2) reload as the panel.
		{"/devices/12", 200, testIndex, "text/html", "no-cache"},
		{"/settings/users", 200, testIndex, "text/html", "no-cache"},
		{"/login?next=%2Fboard", 200, testIndex, "text/html", "no-cache"},
		// Real files.
		{"/assets/app-3f9a1c.js", 200, `console.log("app")`, "javascript", "public, max-age=31536000, immutable"},
		{"/assets/_plugin.css", 200, "body{}", "text/css", "public, max-age=31536000, immutable"},
		{"/favicon.svg", 200, "<svg", "image/svg+xml", "no-cache"},
		{"/sw.js", 200, "addEventListener", "javascript", "no-cache"},
		{"/manifest.webmanifest", 200, "OmniViewPlus", "", "no-cache"},
		// Missing files with an extension are 404s, not HTML.
		{"/assets/app-old.js", 404, "", "", ""},
		{"/robots.txt", 404, "", "", ""},
		{"/install.sh", 404, "", "", ""},
		// A directory is not a file: it is treated as a route.
		{"/assets", 200, testIndex, "text/html", "no-cache"},
		// Prefixes owned by other handlers never get the panel.
		{"/api/v1/unknown", 404, "", "", ""},
		{"/api", 404, "", "", ""},
		{"/ws/agent", 404, "", "", ""},
		{"/dl/ovp-agent_0.1.0_linux_amd64", 404, "", "", ""},
	}
	for _, c := range cases {
		rec := get(h, "GET", c.target)
		if rec.Code != c.status {
			t.Errorf("GET %s: status = %d; want %d", c.target, rec.Code, c.status)
			continue
		}
		if c.status != 200 {
			if strings.Contains(rec.Body.String(), "<div id=\"app\">") {
				t.Errorf("GET %s: a 404 carried the panel's HTML", c.target)
			}
			continue
		}
		if !strings.Contains(rec.Body.String(), c.bodyHas) {
			t.Errorf("GET %s: body = %q; want it to contain %q", c.target, rec.Body.String(), c.bodyHas)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, c.typeHas) {
			t.Errorf("GET %s: Content-Type = %q; want it to contain %q", c.target, ct, c.typeHas)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != c.cacheCtrl {
			t.Errorf("GET %s: Cache-Control = %q; want %q", c.target, cc, c.cacheCtrl)
		}
	}
}

func TestMethods(t *testing.T) {
	h := newHandler(builtPanel())
	rec := get(h, "HEAD", "/devices/12")
	if rec.Code != 200 || rec.Body.Len() != 0 || !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("HEAD: %d, %d body bytes, %q", rec.Code, rec.Body.Len(), rec.Header().Get("Content-Type"))
	}
	for _, m := range []string{"POST", "PUT", "DELETE", "PATCH"} {
		rec := get(h, m, "/")
		if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, HEAD" {
			t.Errorf("%s /: %d, Allow %q", m, rec.Code, rec.Header().Get("Allow"))
		}
	}
}

// The checked-in placeholder directory, served the way a nowebui build serves it.
func TestPlaceholderDirectoryServesEveryRoute(t *testing.T) {
	h := newHandler(os.DirFS("placeholder"))
	for _, target := range []string{"/", "/devices/12", "/login"} {
		rec := get(h, "GET", target)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "does not include the web panel") {
			t.Errorf("GET %s: %d %q", target, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
			t.Errorf("GET %s: Content-Type = %q", target, rec.Header().Get("Content-Type"))
		}
	}
	if rec := get(h, "GET", "/api/v1/x"); rec.Code != 404 {
		t.Errorf("/api/v1/x = %d; want 404", rec.Code)
	}
}

// A filesystem without index.html must not answer page requests with 200.
func TestMissingIndexIsNotFound(t *testing.T) {
	h := newHandler(fstest.MapFS{"assets/x.js": {Data: []byte("x")}})
	if rec := get(h, "GET", "/devices/12"); rec.Code != 404 {
		t.Errorf("page without index.html = %d; want 404", rec.Code)
	}
	if rec := get(h, "GET", "/assets/x.js"); rec.Code != 200 {
		t.Errorf("existing asset = %d; want 200", rec.Code)
	}
}

// The placeholder must obey the hub's Content-Security-Policy
// (default-src 'self'; style-src 'self' 'unsafe-inline'): no scripts, no remote resources.
func TestPlaceholderObeysCSP(t *testing.T) {
	raw, err := os.ReadFile("placeholder/index.html")
	if err != nil {
		t.Fatal(err)
	}
	page := strings.ToLower(string(raw))
	for _, banned := range []string{"<script", "http://", "https://", "onclick", "onload"} {
		if strings.Contains(page, banned) {
			t.Errorf("placeholder/index.html contains %q", banned)
		}
	}
	if !strings.Contains(page, "omniviewplus") || !strings.Contains(page, "网页面板") {
		t.Error("placeholder/index.html must name the product and carry the Chinese text")
	}
}

// Whatever this build embeds, the exported handler answers a page request with HTML.
func TestHandlerOfThisBuild(t *testing.T) {
	rec := get(Handler(), "GET", "/devices/12")
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Type"), "text/html") || rec.Body.Len() == 0 {
		t.Fatalf("Handler(): %d %q, %d body bytes", rec.Code, rec.Header().Get("Content-Type"), rec.Body.Len())
	}
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test -tags nowebui ./hub/webui/`

Expected: 编译失败（被测代码还不存在），输出类似：

```
hub/webui/webui_test.go:32:7: undefined: newHandler
hub/webui/webui_test.go:89:7: undefined: newHandler
hub/webui/webui_test.go:104:7: undefined: newHandler
...
FAIL	github.com/tsix2019/omniviewplus/hub/webui [build failed]
```

- [ ] **Step 3: 写实现**

创建 `hub/webui/webui.go`：

```go
// Package webui serves the embedded web panel.
//
// A normal build embeds hub/webui/dist, which the build script fills with the
// output of the web project (web/dist); the directory is not in the
// repository. A build with the "nowebui" tag embeds hub/webui/placeholder
// instead, so backend development and tests need no Node toolchain.
package webui

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// reserved are path prefixes that belong to other handlers. If one of them
// is not mounted, the answer must be a 404, never the panel's HTML.
var reserved = []string{"api/", "ws/", "dl/"}

// Handler serves the panel: real files as they are, any other path as
// index.html so that client-side routes such as /devices/12 survive a reload.
func Handler() http.Handler { return newHandler(assets()) }

func newHandler(fsys fs.FS) http.Handler {
	index, _ := fs.ReadFile(fsys, "index.html")
	files := http.FileServerFS(fsys)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		p := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		for _, prefix := range reserved {
			if strings.HasPrefix(p+"/", prefix) {
				http.NotFound(w, r)
				return
			}
		}
		if p != "" && p != "index.html" {
			if fi, err := fs.Stat(fsys, p); err == nil && !fi.IsDir() {
				if strings.HasPrefix(p, "assets/") {
					// Vite puts a content hash in these names.
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					w.Header().Set("Cache-Control", "no-cache")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		// A missing file with an extension is a real 404 (a script must never
		// receive HTML); anything else is a route of the single-page app.
		if ext := path.Ext(p); ext != "" && ext != ".html" {
			http.NotFound(w, r)
			return
		}
		if index == nil {
			http.Error(w, "the web panel is missing from this build", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			w.Write(index)
		}
	})
}
```

创建 `hub/webui/embed_dist.go`：

```go
//go:build !nowebui

package webui

import (
	"embed"
	"io/fs"
)

// dist holds the web build, copied here by the build script before the hub
// is compiled. "all:" is needed because Vite emits files whose names start
// with "_" or ".".
//
//go:embed all:dist
var dist embed.FS

func assets() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // cannot happen: "dist" is a valid path
	}
	return sub
}
```

创建 `hub/webui/embed_stub.go`：

```go
//go:build nowebui

package webui

import (
	"embed"
	"io/fs"
)

// With the nowebui tag the panel is replaced by a single static page, which
// every panel route then answers with.
//
//go:embed placeholder
var placeholder embed.FS

func assets() fs.FS {
	sub, err := fs.Sub(placeholder, "placeholder")
	if err != nil {
		panic(err) // cannot happen: "placeholder" is a valid path
	}
	return sub
}
```

创建 `hub/webui/placeholder/index.html`：

```html
<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>OmniViewPlus</title>
<style>
  body { margin: 0; min-height: 100vh; display: grid; place-items: center; font: 16px/1.6 system-ui, sans-serif; background: #0f172a; color: #e2e8f0; }
  main { max-width: 34rem; padding: 2rem; }
  h1 { font-size: 1.4rem; margin: 0 0 1rem; }
  code { background: #1e293b; padding: .1rem .35rem; border-radius: .25rem; }
  p { margin: .5rem 0; }
  .zh { margin-top: 1.5rem; color: #94a3b8; }
</style>
</head>
<body>
<main>
  <h1>OmniViewPlus hub is running</h1>
  <p>This build does not include the web panel. The API is available under <code>/api/v1</code>.</p>
  <p>To get the panel, build the <code>web</code> project and rebuild the hub without the <code>nowebui</code> tag, or use an official release.</p>
  <div class="zh" lang="zh-CN">
    <p>服务端已启动，但当前构建不包含网页面板。接口位于 <code>/api/v1</code>。</p>
    <p>请先构建 <code>web</code> 项目，再不带 <code>nowebui</code> 标签重新构建服务端，或直接使用官方发布版本。</p>
  </div>
</main>
</body>
</html>
```

- [ ] **Step 4: 运行测试，确认通过**

Run: `go test -tags nowebui ./hub/webui/`

Expected: `ok  	github.com/tsix2019/omniviewplus/hub/webui	<耗时>`，没有 `FAIL`。

Run: `go vet -tags nowebui ./hub/webui/`

Expected: 没有任何输出。

- [ ] **Step 5: 确认不带标签时的行为符合预期**

Run: `go build ./hub/webui/`

Expected: 仓库里还没有前端产物时，编译失败并提示 `pattern all:dist: no matching files found`。这是预期的（规格 19.1）：正式构建由脚本先放好 `hub/webui/dist`。如果你的工作区里已经有这个目录，这条命令会成功，同样正常。

- [ ] **Step 6: 提交**

```bash
git add hub/webui/webui_test.go hub/webui/webui.go hub/webui/embed_dist.go hub/webui/embed_stub.go hub/webui/placeholder/index.html
git commit -m "feat(webui): serve embedded panel with SPA fallback and nowebui placeholder"
```

---

### Task 19: 命令行：`user` 子命令与 `serve` 装配

最后把所有东西接进 `ovp-hub`：新增 `user` 子命令（规格 8.1），并在计划 3 留下的装配标记处创建事件总线、接口服务和网页面板。

计划 3 在 `hub/cmd/ovp-hub` 里留了这些扩展点（规格 19.2）：`main.go` 的 `commands()` 里的 `// cmd:extend`；`serve.go` 的 `app` 结构里的 `// app:fields`；`(*app).serve` 里的 `// wire:bus`（在 `ingest.New` 之前）和 `// wire:api`（在 `ingest.New` 以及 `/healthz`、`/ws/agent` 挂载之后）。本任务在这四处插入代码，另外在计划 3 的根中间件 `realIP` 里加一行（记录「受信代理转发了 https」），不动别的行；标记注释保留，计划 5、7 还要用。

**Files:**
- Create: `hub/cmd/ovp-hub/user.go`
- Modify: `hub/cmd/ovp-hub/main.go`（`// cmd:extend` 处登记 `user` 子命令）
- Modify: `hub/cmd/ovp-hub/serve.go`（导入、`// app:fields`、`// wire:bus`、`// wire:api` 四处，以及根中间件 `realIP` 里加一行）
- Test: `hub/cmd/ovp-hub/user_test.go`
- Test: `hub/cmd/ovp-hub/serve_api_test.go`

**Interfaces:**
- Consumes（本任务用到的已有接口，签名与文档注释原样列出）:

  `internal/clock`（计划 1）

  ```go
  // Clock is the source of time for every time-dependent component.
  type Clock interface {
  	Now() time.Time
  	NewTicker(d time.Duration) Ticker
  	After(d time.Duration) <-chan time.Time
  }
  // Ticker delivers ticks on C() until Stop is called.
  type Ticker interface {
  	C() <-chan time.Time
  	Stop()
  }
  // Real returns a Clock backed by the time package.
  func Real() Clock
  func (realClock) Now() time.Time
  func (realClock) After(d time.Duration) <-chan time.Time
  // Fake is a manually driven Clock for tests. Time only moves when Advance is
  // called. It is safe for concurrent use.
  type Fake struct { /* … */ }
  // NewFake returns a Fake whose current time is start.
  func NewFake(start time.Time) *Fake
  // Now returns the fake current time.
  func (f *Fake) Now() time.Time
  // After returns a channel that receives the fake time once it has advanced by
  // at least d. If d <= 0 the channel is ready immediately.
  func (f *Fake) After(d time.Duration) <-chan time.Time
  ```

  `hub/secret`（计划 3）

  ```go
  // Box seals and unseals small secrets with AES-256-GCM.
  type Box struct{ aead cipher.AEAD }
  // Open returns a Box keyed by envKey (the value of OVP_MASTER_KEY) or, when
  // envKey is empty, by <dataDir>/master.key, which is generated on first use.
  func Open(dataDir string, envKey string) (*Box, error)
  ```

  `hub/store`（计划 3）

  ```go
  var (
  	ErrNotFound = errors.New("store: not found")
  	ErrClosed   = errors.New("store: closed")
  )
  type Store struct { /* … */ }
  // Open opens (creating and migrating if necessary) the database at path.
  func Open(ctx context.Context, path string, clk clock.Clock) (*Store, error)
  // Close flushes buffered rows, stops the writer and closes the database.
  func (s *Store) Close() error
  func (s *Store) GetSetting(ctx context.Context, key string) (string, bool, error)
  ```

  `hub/store`（本计划 Task 1）

  ```go
  // User is one row of the users table.
  type User struct {
  	ID                 int64
  	Username           string
  	PasswordHash       string
  	Role               string // admin | operator | viewer
  	TOTPSecretEnc      []byte // nil when two-step verification is off
  	MustChangePassword bool
  	Disabled           bool
  	Locale             string
  	CreatedAt          int64 // Unix milliseconds
  }

  // CreateFirstAdmin inserts the initial administrator only while the users
  // table is empty; otherwise it returns ErrConflict. The check and the insert
  // share one write transaction, so two concurrent setup requests cannot both win.
  func (s *Store) CreateFirstAdmin(ctx context.Context, username, passwordHash, locale string, nowMS int64) (int64, error)

  func (s *Store) UserByID(ctx context.Context, id int64) (*User, error)

  func (s *Store) UserByName(ctx context.Context, username string) (*User, error)

  // UpdateUserAdmin changes role and/or disabled; nil leaves a field untouched.
  func (s *Store) UpdateUserAdmin(ctx context.Context, id int64, role *string, disabled *bool) error

  // Session is one row of the sessions table. Only the SHA-256 of the cookie value is stored.
  type Session struct {
  	IDHash    string
  	UserID    int64
  	CreatedAt int64
  	ExpiresAt int64
  	IP        string
  	UserAgent string
  }

  func (s *Store) CreateSession(ctx context.Context, se Session) error
  ```

  `hub/store`（本计划 Task 2）

  ```go
  // AuditEntry is one row of the audit_log table. Detail is a JSON object without secrets.
  type AuditEntry struct {
  	ID       int64
  	At       int64
  	UserID   *int64 // nil for anonymous or command-line actions
  	Username string
  	IP       string
  	Action   string
  	Target   string
  	Detail   string
  }

  func (s *Store) AppendAudit(ctx context.Context, e AuditEntry) error

  // ListAudit returns entries newest first. beforeID = 0 starts at the newest
  // entry; otherwise only entries with id < beforeID are returned.
  func (s *Store) ListAudit(ctx context.Context, beforeID int64, limit int) ([]AuditEntry, error)
  ```

  `hub/auth`（本计划 Task 3）

  ```go
  // HashPasswordCost is HashPassword with an explicit iteration count. Tests in
  // other packages use a small count to stay fast; production code must call
  // HashPassword.
  func HashPasswordCost(pw string, iterations int) (string, error)

  // VerifyPassword reports whether pw matches encoded. Malformed input yields false.
  func VerifyPassword(encoded, pw string) bool

  // TOTPCode returns the RFC 6238 code (SHA-1, 6 digits, 30 s) for time t.
  func TOTPCode(secret string, t time.Time) (string, error)
  ```

  `hub/auth`（本计划 Task 4）

  ```go
  // Limiter counts failed logins per key (an IP address or a user name) in memory.
  type Limiter struct { /* … */ }

  // Reset forgets the failures of key (after a successful login).
  func (l *Limiter) Reset(key string)
  ```

  `hub/auth`（本计划 Task 5）

  ```go
  var (
  	ErrUnauthenticated     = errors.New("auth: not authenticated")
  	ErrInvalidCredentials  = errors.New("auth: invalid username or password")
  	ErrTOTPRequired        = errors.New("auth: verification code required")
  	ErrInvalidTOTP         = errors.New("auth: invalid verification code")
  	ErrTOTPAlreadyEnabled  = errors.New("auth: two-step verification is already enabled")
  	ErrTOTPNotStarted      = errors.New("auth: two-step verification setup was not started or has expired")
  	ErrInvalidTokenRequest = errors.New("auth: invalid API token request")
  )

  // LockedError is returned by Login while the IP address or user name is locked out.
  type LockedError struct {
  	Until time.Time
  	JustLocked bool
  }

  func (e *LockedError) Error() string

  // Authenticated is the result of authenticating a request.
  type Authenticated struct {
  	Principal Principal
  	User      *store.User
  	SessionID string
  	RenewedUntil time.Time
  }

  // Service ties the users, sessions and api_tokens tables to the auth primitives.
  type Service struct {
  	HashCost int
  	Limiter *Limiter
  }

  func NewService(st *store.Store, box *secret.Box, clk clock.Clock) *Service

  // CreateSession starts a session and returns the cookie value (32 random bytes, base64url).
  func (s *Service) CreateSession(ctx context.Context, userID int64, ip, userAgent string) (id string, expires time.Time, err error)

  // AuthenticateSession resolves a cookie value. It extends the session when
  // less than half of SessionTTL remains.
  func (s *Service) AuthenticateSession(ctx context.Context, id string) (*Authenticated, error)

  // LoginResult is returned by a successful Login.
  type LoginResult struct {
  	SessionID string
  	Expires   time.Time
  	User      *store.User
  }

  // Login checks the password and, when two-step verification is on, the TOTP
  // or recovery code, then starts a session. Errors: *LockedError,
  // ErrInvalidCredentials, ErrTOTPRequired, ErrInvalidTOTP.
  func (s *Service) Login(ctx context.Context, username, password, code, ip, userAgent string) (*LoginResult, error)

  // SetPassword overwrites a password without knowing the old one (admin or
  // command-line reset) and ends all sessions of the user.
  func (s *Service) SetPassword(ctx context.Context, userID int64, next string, mustChange bool) error

  // Hash hashes a password with the service's cost after checking the length policy.
  func (s *Service) Hash(password string) (string, error)

  // BeginTOTP generates a secret and keeps it in memory for 10 minutes until ConfirmTOTP.
  func (s *Service) BeginTOTP(ctx context.Context, userID int64) (secretB32, uri string, err error)

  // ConfirmTOTP checks a code against the pending secret, enables two-step
  // verification and returns the recovery codes (shown to the user once).
  func (s *Service) ConfirmTOTP(ctx context.Context, userID int64, code string) ([]string, error)

  // DisableTOTP turns two-step verification off and discards the recovery codes.
  func (s *Service) DisableTOTP(ctx context.Context, userID int64) error
  ```

  `hub/api`（本计划 Task 10）

  ```go
  func (e *apiError) Error() string

  // IsHTTPS reports whether the client reached the hub over TLS: directly, or
  // through a trusted reverse proxy that said so (see NoteForwardedProto). The
  // X-Forwarded-Proto header itself is never consulted here, so a client that
  // is not a trusted proxy cannot influence the answer.
  func IsHTTPS(r *http.Request) bool
  ```

- Produces: 无新的 Go 接口（见下方说明）。

**本任务还用到计划 3 在 `hub/cmd/ovp-hub` 包内的这些名字**（同包，未导出；签名取自计划 3）：

```go
// main.go
type command struct {
	name    string
	summary string
	run     func(ctx context.Context, args []string, stdout, stderr io.Writer) int
}
func commands() []command
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int   // dispatches to a subcommand
// loadConfig reads flags, environment and config file; rest are the positional arguments.
// When ok is false the command must exit with code.
func loadConfig(args []string, stdout, stderr io.Writer) (cfg *config.Config, rest []string, code int, ok bool)

// serve.go
type app struct {
	cfg *config.Config
	clk clock.Clock
	log *slog.Logger
	box *secret.Box
	st  *store.Store
	ing *ingest.Hub
	mux *http.ServeMux
	// app:fields
	reportSinks []func(deviceID int64, tsMS int64, samples []*ovpv1.Sample)
	probeSinks  []func(deviceID int64, r *ovpv1.ProbeResult)
	statusSinks []func(deviceID int64, online bool)
	// ...
}
func (a *app) background(fn func(ctx context.Context))   // runs fn while the hub serves; ctx ends on shutdown
var testOnListen func(net.Addr)                          // tests receive the listening address

// main_test.go
const waitTimeout = 30 * time.Second
type syncBuffer struct{ /* a bytes.Buffer safe for concurrent writes; has String() */ }
func isolateEnv(t *testing.T)                                              // commands ignore the machine's OVP_* variables
func runCmd(t *testing.T, args ...string) (code int, stdout, stderr string)
```

在 `(*app).serve` 里，标记处可以直接使用局部变量 `cfg`（`*config.Config`）、`box`（`*secret.Box`）、`st`（`*store.Store`）。

**`user` 子命令的行为**

- 用法 `ovp-hub user [flags] reset-password <name>` 和 `ovp-hub user [flags] disable-totp <name>`。和 `backup` 一样，全局参数（如 `--data-dir`）写在动作之前；可以在服务运行时执行。
- `reset-password`：生成 20 个字符的随机临时密码（四组小写 base32，共 100 比特），用生产强度哈希写库，置 `must_change_password`，删掉该用户的全部会话，把临时密码打印一次。账户被禁用时额外提示一句（命令不会替你启用它）。
- `disable-totp`：清掉 TOTP 密钥和恢复码；本来就没启用时说明一句并且不写审计。
- 两个动作各写一条审计：用户名 `cli`、`user_id` 为空、动作 `user.reset_password` / `user.disable_totp`。临时密码不进审计。
- 退出码：成功 0；数据库不存在、用户不存在等 1；用法错误 2。数据库文件不存在时不要创建它。
- 命令不需要主密钥：两个动作都不解密任何东西，所以 `auth.NewService` 的 `box` 传 `nil`。

**装配的行为**

- `wire:bus`：创建总线和桥，把桥的三个回调追加到 `a.reportSinks`、`a.probeSinks`、`a.statusSinks`（必须在 `ingest.New` 之前，所以放在这个标记处）。
- `wire:api`：此时 `a.ing` 已经存在。把 `a.ing.Boost` 注入桥，登记 `bridge.Run` 为后台任务；创建 `api.Server`，把网页面板设为它的回退，然后把 `a.api.Handler()` 挂在根路由的 `/` 上。计划 3 已经挂好的 `GET /healthz` 和 `GET /ws/agent` 是更具体的模式，继续由它们各自的处理器回答。
- `realIP`：计划 3 的这个中间件按 `trusted_proxies` 改写 `r.RemoteAddr`。改写之后就无从知道直连对端是谁了，所以「受信代理是否转发了 https」必须在同一个地方、改写之前判断，结果放进请求上下文，由 `api.IsHTTPS` 读取。
- 字段名用 `a.bus` 和 `a.api`：计划 5、7 的装配代码按这两个名字引用它们（`engine.RegisterRoutes(a.api)`、`updater.RegisterRoutes(a.api)`）。

- [ ] **Step 1: 写失败的测试**

创建 `hub/cmd/ovp-hub/user_test.go`：

```go
package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

type userCmdEnv struct {
	st  *store.Store
	clk *clock.Fake
	svc *auth.Service
	uid int64
}

func newUserCmdEnv(t *testing.T) *userCmdEnv {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))
	st, err := store.Open(ctx, filepath.Join(dir, "ovp.db"), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	box, err := secret.Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	svc := auth.NewService(st, box, clk)
	svc.HashCost = 1000
	hash, _ := svc.Hash("the-old-password")
	uid, err := st.CreateFirstAdmin(ctx, "root", hash, "", clk.Now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	return &userCmdEnv{st: st, clk: clk, svc: svc, uid: uid}
}

func TestUserResetPassword(t *testing.T) {
	e := newUserCmdEnv(t)
	ctx := context.Background()
	sid, _, _ := e.svc.CreateSession(ctx, e.uid, "ip", "ua")

	var out bytes.Buffer
	if err := runUser(ctx, []string{"reset-password", "root"}, e.st, e.clk, &out); err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`Temporary password for "root": ([a-z2-7]{5}-[a-z2-7]{5}-[a-z2-7]{5}-[a-z2-7]{5})\n`).FindStringSubmatch(out.String())
	if m == nil {
		t.Fatalf("output = %q", out.String())
	}
	temp := m[1]

	u, _ := e.st.UserByID(ctx, e.uid)
	if !auth.VerifyPassword(u.PasswordHash, temp) || auth.VerifyPassword(u.PasswordHash, "the-old-password") {
		t.Fatal("the stored hash does not match the printed temporary password")
	}
	if !strings.HasPrefix(u.PasswordHash, "pbkdf2-sha256$600000$") {
		t.Fatalf("hash = %q; the command must use the production work factor", u.PasswordHash)
	}
	if !u.MustChangePassword {
		t.Fatal("must_change_password not set")
	}
	if _, err := e.svc.AuthenticateSession(ctx, sid); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatal("existing sessions were not ended")
	}
	if _, err := e.svc.Login(ctx, "root", temp, "", "ip", "ua"); err != nil {
		t.Fatalf("login with the temporary password: %v", err)
	}

	entries, _ := e.st.ListAudit(ctx, 0, 1)
	if len(entries) != 1 || entries[0].Action != "user.reset_password" || entries[0].Target != "user:1" ||
		entries[0].Username != "cli" || entries[0].UserID != nil || strings.Contains(entries[0].Detail, temp) {
		t.Fatalf("audit = %+v", entries)
	}

	// Two runs never print the same password.
	var out2 bytes.Buffer
	runUser(ctx, []string{"reset-password", "root"}, e.st, e.clk, &out2)
	if out.String() == out2.String() {
		t.Fatal("two resets printed the same password")
	}
}

func TestUserResetPasswordMentionsDisabledAccount(t *testing.T) {
	e := newUserCmdEnv(t)
	ctx := context.Background()
	disabled := true
	e.st.UpdateUserAdmin(ctx, e.uid, nil, &disabled)
	var out bytes.Buffer
	if err := runUser(ctx, []string{"reset-password", "root"}, e.st, e.clk, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "this account is disabled") {
		t.Fatalf("output = %q", out.String())
	}
}

func TestUserDisableTOTP(t *testing.T) {
	e := newUserCmdEnv(t)
	ctx := context.Background()

	var out bytes.Buffer
	if err := runUser(ctx, []string{"disable-totp", "root"}, e.st, e.clk, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "was not enabled") {
		t.Fatalf("output without TOTP = %q", out.String())
	}
	if entries, _ := e.st.ListAudit(ctx, 0, 1); len(entries) != 0 {
		t.Fatal("a no-op was audited")
	}

	secretB32, _, _ := e.svc.BeginTOTP(ctx, e.uid)
	code, _ := auth.TOTPCode(secretB32, e.clk.Now())
	if _, err := e.svc.ConfirmTOTP(ctx, e.uid, code); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	if err := runUser(ctx, []string{"disable-totp", "root"}, e.st, e.clk, &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "Two-step verification is now off for \"root\".\n" {
		t.Fatalf("output = %q", out.String())
	}
	u, _ := e.st.UserByID(ctx, e.uid)
	if u.TOTPSecretEnc != nil {
		t.Fatal("TOTP secret still stored")
	}
	if _, ok, _ := e.st.GetSetting(ctx, "totp_recovery:1"); ok {
		t.Fatal("recovery codes still stored")
	}
	if _, err := e.svc.Login(ctx, "root", "the-old-password", "", "ip", "ua"); err != nil {
		t.Fatalf("login without a code: %v", err)
	}
	if entries, _ := e.st.ListAudit(ctx, 0, 1); len(entries) != 1 || entries[0].Action != "user.disable_totp" || entries[0].Username != "cli" {
		t.Fatalf("audit = %+v", entries)
	}
}

func TestUserCommandErrors(t *testing.T) {
	e := newUserCmdEnv(t)
	ctx := context.Background()
	for _, args := range [][]string{nil, {"reset-password"}, {"reset-password", ""}, {"delete", "root"}, {"reset-password", "root", "extra"}} {
		err := runUser(ctx, args, e.st, e.clk, &bytes.Buffer{})
		if !errors.Is(err, errUserUsage) || !strings.Contains(err.Error(), "usage:") {
			t.Errorf("runUser(%q) err = %v; want the usage text", args, err)
		}
	}
	err := runUser(ctx, []string{"reset-password", "ghost"}, e.st, e.clk, &bytes.Buffer{})
	if err == nil || err.Error() != `user "ghost" not found` {
		t.Fatalf("unknown user err = %v", err)
	}
}

// The command line entry: flags first, then the action and the user name.
func TestUserCommandLine(t *testing.T) {
	dir := t.TempDir()

	code, _, stderr := runCmd(t, "user", "--data-dir", dir, "reset-password", "root")
	if code != 1 || !strings.Contains(stderr, "no database at") {
		t.Fatalf("without a database: code %d, stderr %q", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, "ovp.db")); err == nil {
		t.Fatal("the command created a database")
	}

	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(dir, "ovp.db"), clock.Real())
	if err != nil {
		t.Fatal(err)
	}
	hash, _ := auth.HashPasswordCost("the-old-password", 1000)
	if _, err := st.CreateFirstAdmin(ctx, "root", hash, "", 1); err != nil {
		t.Fatal(err)
	}
	st.Close()

	code, stdout, stderr := runCmd(t, "user", "--data-dir", dir, "reset-password", "root")
	if code != 0 || !strings.Contains(stdout, `Temporary password for "root": `) {
		t.Fatalf("reset-password: code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	code, stdout, _ = runCmd(t, "user", "--data-dir", dir, "disable-totp", "root")
	if code != 0 || !strings.Contains(stdout, "was not enabled") {
		t.Fatalf("disable-totp: code %d, stdout %q", code, stdout)
	}
	code, _, stderr = runCmd(t, "user", "--data-dir", dir, "reset-password", "ghost")
	if code != 1 || !strings.Contains(stderr, `user "ghost" not found`) {
		t.Fatalf("unknown user: code %d, stderr %q", code, stderr)
	}
	code, _, stderr = runCmd(t, "user", "--data-dir", dir)
	if code != 2 || !strings.Contains(stderr, "usage:") {
		t.Fatalf("no action: code %d, stderr %q", code, stderr)
	}
	// The command is listed in the help text.
	if _, out, _ := runCmd(t, "help"); !strings.Contains(out, "  user ") {
		t.Fatalf("help does not list the user command:\n%s", out)
	}
}
```

创建 `hub/cmd/ovp-hub/serve_api_test.go`：

```go
package main

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/api"
)

// startServe runs `ovp-hub serve` on a random port and returns its base URL.
// The hub is stopped, and its exit code checked, when the test ends.
func startServe(t *testing.T, dir string) string {
	t.Helper()
	isolateEnv(t)
	addrc := make(chan net.Addr, 1)
	testOnListen = func(a net.Addr) { addrc <- a }
	t.Cleanup(func() { testOnListen = nil })

	ctx, cancel := context.WithCancel(context.Background())
	var logs syncBuffer
	done := make(chan int, 1)
	go func() {
		done <- run(ctx, []string{"serve", "--data-dir", dir, "--listen", "127.0.0.1:0", "--backup-interval", "0"}, io.Discard, &logs)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case code := <-done:
			if code != 0 {
				t.Errorf("serve exited with code %d:\n%s", code, logs.String())
			}
		case <-time.After(waitTimeout):
			t.Error("serve did not stop after its context was cancelled")
		}
	})
	select {
	case a := <-addrc:
		return "http://" + a.String()
	case code := <-done:
		done <- code
		t.Fatalf("serve exited early with code %d:\n%s", code, logs.String())
	case <-time.After(waitTimeout):
		t.Fatal("serve did not start listening")
	}
	return ""
}

func httpGet(t *testing.T, c *http.Client, url string) (int, http.Header, string) {
	t.Helper()
	resp, err := c.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, string(body)
}

// TestServeMountsAPIStreamAndPanel checks the wiring added at "wire:bus" and
// "wire:api": the REST API, the event stream and the web panel are reachable
// through the hub's root mux, next to /healthz and /ws/agent.
func TestServeMountsAPIStreamAndPanel(t *testing.T) {
	base := startServe(t, filepath.Join(t.TempDir(), "data"))
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}

	if code, _, body := httpGet(t, c, base+"/healthz"); code != 200 || strings.TrimSpace(body) != `{"status":"ok"}` {
		t.Fatalf("/healthz = %d %q", code, body)
	}
	if code, _, body := httpGet(t, c, base+"/api/v1/setup"); code != 200 || !strings.Contains(body, `"required":true`) {
		t.Fatalf("GET /api/v1/setup = %d %q", code, body)
	}
	if code, _, body := httpGet(t, c, base+"/api/v1/overview"); code != 409 || !strings.Contains(body, "setup_required") {
		t.Fatalf("GET /api/v1/overview before setup = %d %q; want 409 setup_required", code, body)
	}
	if code, _, body := httpGet(t, c, base+"/api/v1/nope"); code != 404 || !strings.Contains(body, `"not_found"`) {
		t.Fatalf("unknown API path = %d %q; want a JSON 404", code, body)
	}

	// Panel routes are answered with HTML and the security headers.
	for _, path := range []string{"/", "/devices/12"} {
		code, hdr, _ := httpGet(t, c, base+path)
		if code != 200 || !strings.Contains(hdr.Get("Content-Type"), "text/html") {
			t.Fatalf("GET %s = %d %q; want the panel", path, code, hdr.Get("Content-Type"))
		}
		if hdr.Get("X-Frame-Options") != "DENY" || hdr.Get("Content-Security-Policy") == "" {
			t.Fatalf("GET %s: security headers missing", path)
		}
	}

	// Create the administrator; the response sets the session cookie.
	resp, err := c.Post(base+"/api/v1/setup", "application/json",
		strings.NewReader(`{"username":"root","password":"correct horse battery"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 201 {
		t.Fatalf("POST /api/v1/setup = %d", resp.StatusCode)
	}
	if code, _, body := httpGet(t, c, base+"/api/v1/overview"); code != 200 || !strings.Contains(body, `"devices"`) {
		t.Fatalf("GET /api/v1/overview after setup = %d %q", code, body)
	}

	// The event stream is connected to the bus created at "wire:bus".
	sctx, stopStream := context.WithTimeout(context.Background(), waitTimeout)
	defer stopStream()
	req, _ := http.NewRequestWithContext(sctx, "GET", base+"/api/v1/stream?topics=overview", nil)
	stream, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if stream.StatusCode != 200 || !strings.HasPrefix(stream.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("GET /api/v1/stream = %d %q", stream.StatusCode, stream.Header.Get("Content-Type"))
	}
	line, err := bufio.NewReader(stream.Body).ReadString('\n')
	if err != nil || line != ": ok\n" {
		t.Fatalf("first stream line = %q, %v", line, err)
	}
	// Close the stream before the hub stops, so shutdown need not wait for it.
	stopStream()
	stream.Body.Close()
}

// The root middleware rewrites RemoteAddr and, in the same step, records
// whether a trusted proxy forwarded an HTTPS request.
func TestRealIPRecordsForwardedHTTPS(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	var gotAddr string
	var gotHTTPS bool
	h := realIP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAddr, gotHTTPS = r.RemoteAddr, api.IsHTTPS(r)
	}), trusted)

	cases := []struct {
		name, peer, xff, proto string
		wantAddr               string
		wantHTTPS              bool
	}{
		{"trusted proxy, https", "10.0.0.2:5555", "203.0.113.9", "https", "203.0.113.9:5555", true},
		{"trusted proxy, http", "10.0.0.2:5555", "203.0.113.9", "http", "203.0.113.9:5555", false},
		{"untrusted peer forging the headers", "198.51.100.7:5555", "203.0.113.9", "https", "198.51.100.7:5555", false},
		{"trusted proxy, no headers", "10.0.0.2:5555", "", "", "10.0.0.2:5555", false},
	}
	for _, c := range cases {
		req := httptest.NewRequest("GET", "http://hub.test/", nil)
		req.RemoteAddr = c.peer
		if c.xff != "" {
			req.Header.Set("X-Forwarded-For", c.xff)
		}
		if c.proto != "" {
			req.Header.Set("X-Forwarded-Proto", c.proto)
		}
		h.ServeHTTP(httptest.NewRecorder(), req)
		if gotAddr != c.wantAddr || gotHTTPS != c.wantHTTPS {
			t.Errorf("%s: RemoteAddr %q, IsHTTPS %v; want %q, %v", c.name, gotAddr, gotHTTPS, c.wantAddr, c.wantHTTPS)
		}
	}
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test -tags nowebui ./hub/cmd/ovp-hub/`

Expected: 编译失败（被测代码还不存在），输出里有 `undefined: runUser` 和 `undefined: errUserUsage`，最后一行是 `FAIL	github.com/tsix2019/omniviewplus/hub/cmd/ovp-hub [build failed]`。

- [ ] **Step 3: 实现 `user` 子命令**

创建 `hub/cmd/ovp-hub/user.go`：

```go
package main

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

const userUsage = `usage:
  ovp-hub user [flags] reset-password <name>   set a one-time temporary password
  ovp-hub user [flags] disable-totp <name>     turn two-step verification off`

// errUserUsage marks a wrong invocation (exit code 2).
var errUserUsage = errors.New(userUsage)

// cmdUser implements `ovp-hub user`. Like backup it may run while the hub
// is serving.
func cmdUser(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	cfg, rest, code, ok := loadConfig(args, stdout, stderr)
	if !ok {
		return code
	}
	if _, err := os.Stat(cfg.DBPath()); err != nil {
		fmt.Fprintf(stderr, "ovp-hub user: no database at %s\n", cfg.DBPath())
		return 1
	}
	clk := clock.Real()
	st, err := store.Open(ctx, cfg.DBPath(), clk)
	if err != nil {
		fmt.Fprintf(stderr, "ovp-hub user: %v\n", err)
		return 1
	}
	defer st.Close()
	if err := runUser(ctx, rest, st, clk, stdout); err != nil {
		if errors.Is(err, errUserUsage) {
			fmt.Fprintln(stderr, err)
			return 2
		}
		fmt.Fprintf(stderr, "ovp-hub user: %v\n", err)
		return 1
	}
	return 0
}

// runUser implements the "user" subcommands. args are the words after
// "user". It works on the database directly, so it also helps when nobody
// can sign in any more; the master key is not needed.
func runUser(ctx context.Context, args []string, st *store.Store, clk clock.Clock, out io.Writer) error {
	if len(args) != 2 || args[1] == "" {
		return errUserUsage
	}
	action, name := args[0], args[1]
	if action != "reset-password" && action != "disable-totp" {
		return errUserUsage
	}
	u, err := st.UserByName(ctx, name)
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("user %q not found", name)
	}
	if err != nil {
		return err
	}
	svc := auth.NewService(st, nil, clk) // neither command touches sealed data

	switch action {
	case "reset-password":
		temp, err := tempPassword()
		if err != nil {
			return err
		}
		if err := svc.SetPassword(ctx, u.ID, temp, true); err != nil {
			return err
		}
		if err := cliAudit(ctx, st, clk, "user.reset_password", u); err != nil {
			return err
		}
		fmt.Fprintf(out, "Temporary password for %q: %s\n", u.Username, temp)
		fmt.Fprintln(out, "It is shown only once. All sessions of this user were ended, and a new password must be chosen at the next sign-in.")
		if u.Disabled {
			fmt.Fprintln(out, "Note: this account is disabled; an administrator has to enable it before it can sign in.")
		}
	case "disable-totp":
		if u.TOTPSecretEnc == nil {
			fmt.Fprintf(out, "Two-step verification was not enabled for %q; nothing changed.\n", u.Username)
			return nil
		}
		if err := svc.DisableTOTP(ctx, u.ID); err != nil {
			return err
		}
		if err := cliAudit(ctx, st, clk, "user.disable_totp", u); err != nil {
			return err
		}
		fmt.Fprintf(out, "Two-step verification is now off for %q.\n", u.Username)
	}
	return nil
}

// tempPassword returns 20 random lower-case base32 characters in four
// groups (100 bits), e.g. "k3v9a-mq2xw-7hd4n-zb6tc".
func tempPassword() (string, error) {
	raw := make([]byte, 13)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	s := strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw))[:20]
	return s[0:5] + "-" + s[5:10] + "-" + s[10:15] + "-" + s[15:20], nil
}

func cliAudit(ctx context.Context, st *store.Store, clk clock.Clock, action string, u *store.User) error {
	detail, _ := json.Marshal(map[string]string{"username": u.Username, "via": "command line"})
	return st.AppendAudit(ctx, store.AuditEntry{
		At:       clk.Now().UnixMilli(),
		Username: "cli",
		IP:       "",
		Action:   action,
		Target:   "user:" + strconv.FormatInt(u.ID, 10),
		Detail:   string(detail),
	})
}
```

在 `hub/cmd/ovp-hub/main.go` 的 `commands()` 里，紧挨着 `// cmd:extend` 注释的**上一行**加入一行（注释本身保留）：

```go
		{"user", "account rescue: ovp-hub user [flags] reset-password|disable-totp <name>", cmdUser},
```

改完后这一段是：

```go
		{"doctor", "check data directory, database integrity and disk space", cmdDoctor},
		{"user", "account rescue: ovp-hub user [flags] reset-password|disable-totp <name>", cmdUser},
		// cmd:extend - later plans append their subcommands here
```

- [ ] **Step 4: 运行 `user` 的测试，确认通过**

此时 `serve_api_test.go` 里的用例还会失败（接口还没装配），先只跑 `user` 的：

Run: `go test -tags nowebui ./hub/cmd/ovp-hub/ -run 'TestUser'`

Expected: `ok  	github.com/tsix2019/omniviewplus/hub/cmd/ovp-hub	<耗时>`。

Run: `go test -tags nowebui ./hub/cmd/ovp-hub/ -run TestServeMountsAPIStreamAndPanel`

Expected: 失败，`GET /api/v1/setup = 404 ...`（接口服务还没有挂上）。`TestRealIPRecordsForwardedHTTPS` 此时也失败（`realIP` 还没有记录转发协议）。

- [ ] **Step 5: 在 `serve.go` 里装配总线、接口和面板**

修改 `hub/cmd/ovp-hub/serve.go`，共五处。

**(1) 导入**：在导入块里加三行（保持按路径排序）：

```go
	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/stream"
	"github.com/tsix2019/omniviewplus/hub/webui"
```

**(2) `app` 结构**：在 `// app:fields` 注释的上一行加两个字段：

```go
	bus *stream.Bus
	api *api.Server
```

**(3) `// wire:bus`**：在这段注释之后、`a.ing = ingest.New(...)` 之前加入：

```go
	a.bus = stream.NewBus()
	bridge := stream.NewBridge(a.bus, a.clk)
	a.reportSinks = append(a.reportSinks, bridge.OnReport)
	a.probeSinks = append(a.probeSinks, bridge.OnProbe)
	a.statusSinks = append(a.statusSinks, bridge.OnStatus)
```

**(4) `// wire:api`**：在这段注释之后、`// wire:alert` 之前加入：

```go
	bridge.SetBooster(a.ing.Boost)
	a.background(bridge.Run)
	a.api = api.New(api.Deps{Store: st, Ingest: a.ing, Bus: a.bus, Secret: box, Clock: a.clk, Config: cfg})
	a.api.SetFallback(webui.Handler())
	// One mount serves /api/v1/, a JSON 404 for other /api/ paths and the
	// web panel; "GET /healthz" and "GET /ws/agent" above are more specific
	// patterns and keep winning.
	a.mux.Handle("/", a.api.Handler())
```

不要删除或改动计划 3 已有的 `a.mux.HandleFunc("GET /healthz", healthz)` 和 `a.mux.Handle("GET /ws/agent", a.ing)`。

**(5) 根中间件 `realIP`**：在改写 `r.RemoteAddr` 的那一行**之前**加一行，让它在还能看到直连对端的时候记录转发协议（规格 19.3）。改完后整个函数是：

```go
// realIP rewrites r.RemoteAddr to the real client address when the request
// came through a trusted proxy, so that handlers can simply read RemoteAddr.
func realIP(next http.Handler, trusted []netip.Prefix) http.Handler {
	if len(trusted) == 0 {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, port, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			port = "0"
		}
		r = api.NoteForwardedProto(r, trusted) // must see the direct peer: before the rewrite
		r.RemoteAddr = net.JoinHostPort(config.ClientIP(r, trusted), port)
		next.ServeHTTP(w, r)
	})
}
```

新增的只有 `r = api.NoteForwardedProto(r, trusted)` 这一行。`trusted_proxies` 为空时中间件整个被跳过，`api.IsHTTPS` 就只看 `r.TLS`。

- [ ] **Step 6: 运行整个包的测试，确认通过**

Run: `go test -tags nowebui ./hub/cmd/ovp-hub/`

Expected: `ok  	github.com/tsix2019/omniviewplus/hub/cmd/ovp-hub	<耗时>`——包括计划 3 原有的 `TestServe`（它断言未注册的 `/api/v1/devices` 返回 404：现在由 `api.Server` 的 JSON 404 回答，仍然成立）。

Run: `go vet -tags nowebui ./hub/...`

Expected: 没有任何输出。

- [ ] **Step 7: 全量验证**

```bash
gofmt -l hub proto internal
go vet -tags nowebui ./...
go test -tags nowebui ./...
CGO_ENABLED=0 go build -tags nowebui -o /tmp/ovp-hub ./hub/cmd/ovp-hub
/tmp/ovp-hub help
```

Expected: `gofmt -l` 和 `go vet` 没有输出；`go test` 每个包都是 `ok` 或 `[no test files]`；`help` 的命令列表里有一行 `user`。

再手工走一遍救援流程（用一个临时数据目录，端口随意）：

```bash
D=$(mktemp -d)
/tmp/ovp-hub serve --data-dir "$D" --listen 127.0.0.1:14399 --backup-interval 0 &
HUB=$!
until curl -fsS http://127.0.0.1:14399/healthz >/dev/null 2>&1; do :; done
curl -s http://127.0.0.1:14399/api/v1/setup
curl -s -X POST -H 'Content-Type: application/json' \
  -d '{"username":"root","password":"correct horse battery"}' http://127.0.0.1:14399/api/v1/setup
/tmp/ovp-hub user --data-dir "$D" reset-password root
kill $HUB; wait $HUB
```

Expected: 依次看到 `{"required":true}`、新建的用户对象（`"role":"admin"`）、一行 `Temporary password for "root": xxxxx-xxxxx-xxxxx-xxxxx` 及其说明；`kill` 之后服务在几秒内退出，退出码 0。（等待循环靠 `curl` 自身的连接往返节流，不需要 `sleep`。）

- [ ] **Step 8: 提交**

```bash
git add hub/cmd/ovp-hub/user.go hub/cmd/ovp-hub/user_test.go hub/cmd/ovp-hub/serve_api_test.go hub/cmd/ovp-hub/main.go hub/cmd/ovp-hub/serve.go
git commit -m "feat(hub): add user subcommands and wire API, SSE and web panel into serve"
```

---

### Task 20: 共用的路由测试装配包（`hub/hubtest`）

后续计划（计划 5、7 和第 2 期的各份计划）都要给自己注册的路由写测试，需要同一套东西：一个装好的接口服务、几个不同角色的调用者、对照 `proto/openapi.yaml` 的响应校验。本任务把它做成一个导出的包 `hub/hubtest`（规格 19.3 预留的名字），其他包的 `_test.go` 直接导入，不要各自再造。

它是普通包而不是 `_test.go`，因为 Go 不允许导入别的包的测试文件。代价是 `kin-openapi` 成了一个非测试包的依赖；本任务用一个测试保证 `ovp-hub` 的依赖闭包里不会出现 `hub/hubtest` 和 `kin-openapi`。`go.mod` 不用改（Task 9 已加入该依赖）。

`hub/api` 自己的包内测试不使用它（`hub/hubtest` 导入 `hub/api`，反向导入是环），继续用 Task 10 的 `testenv_test.go`。

**Files:**
- Create: `hub/hubtest/hubtest.go`
- Test: `hub/hubtest/hubtest_test.go`

**Interfaces:**
- Consumes（本任务用到的已有接口，签名与文档注释原样列出）:

  `internal/clock`（计划 1）

  ```go
  func (realClock) Now() time.Time
  // Fake is a manually driven Clock for tests. Time only moves when Advance is
  // called. It is safe for concurrent use.
  type Fake struct { /* … */ }
  // NewFake returns a Fake whose current time is start.
  func NewFake(start time.Time) *Fake
  // Now returns the fake current time.
  func (f *Fake) Now() time.Time
  ```

  `hub/config`（计划 3）

  ```go
  type Retention struct{ Raw, M1, H1, Alerts, Audit time.Duration }
  type Backup struct {
  	Dir      string
  	Interval time.Duration // 0 disables scheduled backups
  	Keep     int
  }
  type Update struct {
  	Check        bool
  	GitHubMirror string
  }
  type Config struct {
  	Listen         string
  	DataDir        string
  	PublicURL      string
  	TLSCert        string
  	TLSKey         string
  	TrustedProxies []netip.Prefix
  	ReportInterval time.Duration
  	Retention      Retention
  	MinFreeMB      int
  	Backup         Backup
  	MasterKey      string
  	Update         Update
  	LogLevel       string
  	ConfigFile     string
  }
  ```

  `hub/secret`（计划 3）

  ```go
  // Box seals and unseals small secrets with AES-256-GCM.
  type Box struct{ aead cipher.AEAD }
  // Open returns a Box keyed by envKey (the value of OVP_MASTER_KEY) or, when
  // envKey is empty, by <dataDir>/master.key, which is generated on first use.
  func Open(dataDir string, envKey string) (*Box, error)
  ```

  `hub/store`（计划 3）

  ```go
  type Store struct { /* … */ }
  // Open opens (creating and migrating if necessary) the database at path.
  func Open(ctx context.Context, path string, clk clock.Clock) (*Store, error)
  // Close flushes buffered rows, stops the writer and closes the database.
  func (s *Store) Close() error
  ```

  `hub/ingest`（计划 3）

  ```go
  // Token prefixes.
  const (
  	PrefixDevice = "ovp_dev_"
  	PrefixEnroll = "ovp_enr_"
  	PrefixAPI    = "ovp_pat_"
  )
  // Hub accepts agent connections; it is an http.Handler mounted on /ws/agent.
  type Hub struct { /* … */ }
  // Options configures New.
  type Options struct {
  	Store          *store.Store
  	Clock          clock.Clock
  	ReportInterval time.Duration
  	HubVersion     string
  	OnReport       func(deviceID int64, tsMS int64, samples []*ovpv1.Sample)
  	OnProbe        func(deviceID int64, r *ovpv1.ProbeResult)
  	OnStatus       func(deviceID int64, online bool)
  }
  func New(o Options) *Hub
  func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request)
  // Close tells every agent to go away.
  func (h *Hub) Close()
  // NewToken returns a random token "<prefix><43 base64url characters>" and
  // its hash; only the hash is stored.
  func NewToken(prefix string) (plain string, hash string)
  ```

  `hub/store`（本计划 Task 1）

  ```go
  func (s *Store) CreateUser(ctx context.Context, username, passwordHash, role string, mustChange bool, nowMS int64) (int64, error)

  func (s *Store) CreateAPIToken(ctx context.Context, userID int64, name, tokenHash, scope string, expiresAt *int64, nowMS int64) (int64, error)
  ```

  `hub/auth`（本计划 Task 3）

  ```go
  // HashPasswordCost is HashPassword with an explicit iteration count. Tests in
  // other packages use a small count to stay fast; production code must call
  // HashPassword.
  func HashPasswordCost(pw string, iterations int) (string, error)
  ```

  `hub/auth`（本计划 Task 4）

  ```go
  // Role is a user role. Roles are ordered viewer < operator < admin.
  type Role string

  const (
  	RoleViewer   Role = "viewer"
  	RoleOperator Role = "operator"
  	RoleAdmin    Role = "admin"
  )
  ```

  `hub/auth`（本计划 Task 5）

  ```go
  // LockedError is returned by Login while the IP address or user name is locked out.
  type LockedError struct {
  	Until time.Time
  	JustLocked bool
  }

  func (e *LockedError) Error() string

  // Service ties the users, sessions and api_tokens tables to the auth primitives.
  type Service struct {
  	HashCost int
  	Limiter *Limiter
  }

  // CreateAPIToken issues "ovp_pat_<43 chars>". scope is "read" or "write";
  // expiresAt (Unix ms) may be nil for a token that never expires.
  func (s *Service) CreateAPIToken(ctx context.Context, userID int64, name, scope string, expiresAt *int64) (plain string, tok *store.APIToken, err error)
  ```

  `hub/stream`（本计划 Task 6）

  ```go
  // Bus fans events out to subscribers by topic.
  type Bus struct { /* … */ }

  func NewBus() *Bus
  ```

  `hub/api`（本计划 Task 10）

  ```go
  func (e *apiError) Error() string

  // WriteJSON writes v as JSON with the given status.
  func WriteJSON(w http.ResponseWriter, status int, v any)

  // Deps is everything the API needs from the rest of the hub.
  type Deps struct {
  	Store  *store.Store
  	Ingest *ingest.Hub
  	Bus    *stream.Bus
  	Secret *secret.Box
  	Clock  clock.Clock
  	Config *config.Config
  }

  // HandlerFunc is a route handler; a returned error is rendered by Handle.
  type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

  // Route describes one registered API route.
  type Route struct {
  	Pattern string    // e.g. "GET /api/v1/devices/{id}"
  	Min     auth.Role // lowest role allowed; empty for public routes
  	Public  bool
  }

  // Server is the hub's HTTP API.
  type Server struct { /* … */ }

  // New builds the server and registers every route of this package.
  func New(d Deps) *Server

  // Handler returns the handler to mount on "/": security headers, then the
  // API routes, a JSON 404 for other /api/ paths, and the fallback for the rest.
  func (s *Server) Handler() http.Handler

  // Handle registers a route with role checking, auditing and uniform error
  // handling; pattern looks like "GET /api/v1/rules". The caller must hold at
  // least role min. State-changing requests that succeed without the handler
  // calling Audit are audited automatically as "http.<method>".
  func (s *Server) Handle(pattern string, min auth.Role, h HandlerFunc)

  // IsHTTPS reports whether the client reached the hub over TLS: directly, or
  // through a trusted reverse proxy that said so (see NoteForwardedProto). The
  // X-Forwarded-Proto header itself is never consulted here, so a client that
  // is not a trusted proxy cannot influence the answer.
  func IsHTTPS(r *http.Request) bool

  // StartSession signs userID in on this response. It creates a session
  // (client address from r.RemoteAddr, User-Agent from the request header),
  // sets the ovp_session cookie (Secure when IsHTTPS(r)) and writes the audit
  // entry "login.success". An unknown userID returns store.ErrNotFound and sets
  // nothing.
  func (s *Server) StartSession(w http.ResponseWriter, r *http.Request, userID int64) error
  ```

  `hub/auth`（本计划 Task 5）

  ```go
  const SessionCookie = "ovp_session"
  ```

- Produces（后续任务依赖的名字与类型；实现见各步骤的完整代码）:

  `hub/hubtest/hubtest.go`

  ```go
  const (
  	// Anonymous sends a request without credentials.
  	Anonymous auth.Role = ""
  	// ReadOnly sends a request with the read-scope API token. The token
  	// belongs to the admin user, so only the scope restricts it.
  	ReadOnly auth.Role = "readonly"

  	// Password is the password of every user New creates.
  	Password = "correct-horse-battery"
  	// Origin is the scheme and host requests are addressed to.
  	Origin = "http://hub.test"
  	// RemoteAddr is the client address of every request.
  	RemoteAddr = "192.0.2.1:40000"
  	// StartMS is where the fake clock starts (Unix milliseconds).
  	StartMS int64 = 1_790_000_000_000
  )
  type Env struct {
  	Server  *api.Server  // register more routes on it before sending requests to them
  	Handler http.Handler // Server.Handler()
  	Store   *store.Store
  	Clock   *clock.Fake
  	Bus     *stream.Bus
  	Secret  *secret.Box
  	Ingest  *ingest.Hub // a real hub with no agents connected: every device is offline
  	Config  *config.Config
  	Dir     string // the temporary data directory

  	t      testing.TB
  	users  map[auth.Role]int64
  	tokens map[auth.Role]string
  }
  type Response struct {
  	Status int
  	Header http.Header
  	Body   []byte

  	t testing.TB
  }
  func New(t testing.TB, tweak ...func(*config.Config)) *Env
  func (e *Env) UserID(role auth.Role) int64
  func (e *Env) Token(role auth.Role) string
  func (e *Env) Do(role auth.Role, method, path string, body any) *Response
  func (e *Env) DoRaw(role auth.Role, method, path string, body any) *Response
  func (r *Response) JSON(v any)
  func (r *Response) ErrorCode() string
  func SpecPath() string
  ```

**用法（写给后续计划）**

```go
func TestRulesAPI(t *testing.T) {
	env := hubtest.New(t)
	engine.RegisterRoutes(env.Server) // register your routes before sending requests to them

	resp := env.Do(auth.RoleOperator, "POST", "/api/v1/rules", map[string]any{"name": "cpu high"})
	if resp.Status != 201 {
		t.Fatalf("create rule: %d %s", resp.Status, resp.Body)
	}
	if got := env.Do(auth.RoleViewer, "POST", "/api/v1/rules", map[string]any{"name": "x"}); got.ErrorCode() != "forbidden" {
		t.Fatalf("viewer: %d %q", got.Status, got.ErrorCode())
	}
}
```

**行为要点**

- `New(t)` 建：临时目录里的真实 `store`（测试结束自动关闭）、`secret.Box`、`stream.Bus`、真实的 `*ingest.Hub`（没有采集端连接，所以所有设备离线，`PushConfig`/`Disconnect` 等调用是空操作）、`api.Server`，假时钟从 `StartMS` 开始。可选的 `tweak` 函数在创建服务之前修改配置。
- 用户三个，名字就是角色名：`admin`（id 为 1）、`operator`、`viewer`，密码都是 `hubtest.Password`（哈希用低强度，建环境只要几毫秒）。每人一个 `write` 范围的 API 令牌；另有一个属于 `admin` 的 `read` 范围令牌。
- `Do(role, …)` 的 `role` 取 `auth.RoleViewer`、`auth.RoleOperator`、`auth.RoleAdmin`、`hubtest.ReadOnly`（用只读令牌）或 `hubtest.Anonymous`（不带凭证）。请求一律用 `Authorization: Bearer` 发送，所以不受 CSRF 规则影响；非 GET/HEAD 请求自动带 `Content-Type: application/json`。`body` 为 `nil` 表示无请求体，`[]byte` 和 `string` 原样发送，其他值序列化成 JSON。
- `Do` 的校验：按请求路径在 `openapi.yaml` 里找路径模板（字面段优先于 `{参数}`），该方法必须有操作定义，状态码必须在该操作的响应里出现（或由 `default` 覆盖；3xx 的规则见下），响应体必须符合 schema。不满足时 `t.Errorf` 并照常返回响应。所以**先把自己的路径追加进 `proto/openapi.yaml`，再写用 `Do` 的测试**。
- `path` 可以带查询串（如 `/api/v1/audit?limit=4&cursor=12`）：请求原样发出，找路径模板时只看 `req.URL.Path`，查询串不参与匹配。
- **重定向（3xx）**：状态码必须在该操作的响应里**按码列出**（`"302"` 或 `"3XX"`；只靠 `default` 覆盖不算），只校验状态码和文档里声明的响应头，不校验响应体——`http.Redirect` 写出的是一小段 HTML，不是 JSON。所以 OIDC 跳转之类返回 302 的路由，在 `openapi.yaml` 里写一个不带 `content` 的 `"302"` 响应即可用 `Do` 测试。
- **需要 HTTPS 的场景**：`Do`/`DoRaw` 的请求一律发往 `Origin`（`http://hub.test`），`api.IsHTTPS` 对它们为假。要测 HTTPS 行为（如 `Secure` Cookie），自己用 `httptest.NewRequest(method, "https://hub.test/...", body)` 建请求：目标以 `https://` 开头时标准库会设置 `r.TLS`（见 https://pkg.go.dev/net/http/httptest#NewRequest ），于是 `api.IsHTTPS(r)` 为真；再交给 `env.Handler.ServeHTTP`，或者在自己的处理器里调用 `env.Server.StartSession(w, r, userID)`。这样得到的 Cookie 可以放进后续请求的 `Cookie` 头，走 Cookie 会话的认证路径（状态变更请求还要带 `Content-Type: application/json` 和同源的 `Origin`）。
- `DoRaw` 不校验：用于文档之外的路径（测试自己注册的路由、网页面板）和事件流。
- `Response.JSON(&v)` 解码响应体（失败则 `t.Fatalf`）；`Response.ErrorCode()` 取错误响应的 `error.code`，不是错误响应时返回空串。
- 需要 Cookie 会话的场景（改密、TOTP、API 令牌管理、CSRF）不在本包的范围内，那些路由属于 `hub/api`，由它包内的测试覆盖。确实需要时可以用 `hubtest.Password` 走 `POST /api/v1/auth/login`，或者像上一条那样直接调用 `env.Server.StartSession`。
- `SpecPath()` 用本源文件的位置定位 `proto/openapi.yaml`，所以从任何包的测试里调用都能找到它。

- [ ] **Step 1: 写失败的测试**

创建 `hub/hubtest/hubtest_test.go`：

```go
package hubtest

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/config"
)

// spyTB records Errorf calls instead of failing, so a test can assert that
// the harness would have failed.
type spyTB struct {
	testing.TB
	errs []string
}

func (s *spyTB) Errorf(format string, args ...any) {
	s.errs = append(s.errs, fmt.Sprintf(format, args...))
}
func (s *spyTB) Helper() {}

func TestNewCreatesOneUserAndTokenPerRole(t *testing.T) {
	e := New(t)
	if e.Server == nil || e.Handler == nil || e.Store == nil || e.Bus == nil || e.Secret == nil || e.Ingest == nil || e.Config == nil {
		t.Fatalf("incomplete Env: %+v", e)
	}
	if e.Clock.Now().UnixMilli() != StartMS {
		t.Fatalf("clock starts at %d; want %d", e.Clock.Now().UnixMilli(), StartMS)
	}
	if e.UserID(auth.RoleAdmin) != 1 || e.UserID(ReadOnly) != 1 {
		t.Fatalf("admin id = %d, read-only owner = %d; want 1 and 1", e.UserID(auth.RoleAdmin), e.UserID(ReadOnly))
	}
	for _, role := range []auth.Role{auth.RoleViewer, auth.RoleOperator, auth.RoleAdmin} {
		var me struct {
			User struct {
				ID       int64  `json:"id"`
				Username string `json:"username"`
				Role     string `json:"role"`
			} `json:"user"`
			ViaToken bool `json:"via_token"`
			ReadOnly bool `json:"read_only"`
		}
		resp := e.Do(role, "GET", "/api/v1/me", nil)
		if resp.Status != 200 {
			t.Fatalf("%s: GET /me = %d %s", role, resp.Status, resp.Body)
		}
		resp.JSON(&me)
		if me.User.ID != e.UserID(role) || me.User.Username != string(role) || me.User.Role != string(role) || !me.ViaToken || me.ReadOnly {
			t.Fatalf("%s: /me = %+v", role, me)
		}
		if !strings.HasPrefix(e.Token(role), "ovp_pat_") {
			t.Fatalf("%s token = %q", role, e.Token(role))
		}
	}
	// The users can also sign in with Password.
	login := e.Do(Anonymous, "POST", "/api/v1/auth/login", map[string]string{"username": "operator", "password": Password})
	if login.Status != 200 {
		t.Fatalf("login = %d %s", login.Status, login.Body)
	}
}

func TestDoAppliesRolesAndScopes(t *testing.T) {
	e := New(t)
	newDevice := map[string]string{"name": "web-1"}

	if resp := e.Do(Anonymous, "GET", "/api/v1/overview", nil); resp.Status != 401 || resp.ErrorCode() != "unauthorized" {
		t.Fatalf("anonymous: %d %q", resp.Status, resp.ErrorCode())
	}
	if resp := e.Do(auth.RoleViewer, "POST", "/api/v1/devices", newDevice); resp.Status != 403 || resp.ErrorCode() != "forbidden" {
		t.Fatalf("viewer: %d %q", resp.Status, resp.ErrorCode())
	}
	if resp := e.Do(ReadOnly, "POST", "/api/v1/devices", newDevice); resp.Status != 403 || resp.ErrorCode() != "read_only_token" {
		t.Fatalf("read-only token: %d %q", resp.Status, resp.ErrorCode())
	}
	if resp := e.Do(ReadOnly, "GET", "/api/v1/users", nil); resp.Status != 200 {
		t.Fatalf("read-only token reading an admin route: %d %s", resp.Status, resp.Body)
	}
	resp := e.Do(auth.RoleOperator, "POST", "/api/v1/devices", newDevice)
	if resp.Status != 201 || resp.ErrorCode() != "" {
		t.Fatalf("operator: %d %s", resp.Status, resp.Body)
	}
	// Path parameters are matched against the description's templates.
	if resp := e.Do(auth.RoleViewer, "GET", "/api/v1/devices/1", nil); resp.Status != 200 {
		t.Fatalf("GET /devices/1 = %d %s", resp.Status, resp.Body)
	}
	if resp := e.Do(auth.RoleViewer, "GET", "/api/v1/devices/999", nil); resp.Status != 404 || resp.ErrorCode() != "not_found" {
		t.Fatalf("GET /devices/999 = %d %q", resp.Status, resp.ErrorCode())
	}
}

func TestTweakChangesTheConfiguration(t *testing.T) {
	e := New(t, func(c *config.Config) { c.PublicURL = "https://mon.example.com" })
	var out struct {
		Install struct {
			Sh string `json:"sh"`
		} `json:"install"`
	}
	e.Do(auth.RoleOperator, "POST", "/api/v1/devices", map[string]string{"name": "web-1"}).JSON(&out)
	if !strings.Contains(out.Install.Sh, "https://mon.example.com/install.sh") {
		t.Fatalf("install command = %q", out.Install.Sh)
	}
}

// Routes registered by the test are served; Do insists on the description,
// DoRaw does not.
func TestDoRejectsWhatTheDescriptionDoesNotCover(t *testing.T) {
	spy := &spyTB{TB: t}
	e := New(spy)
	e.Server.Handle("GET /api/v1/test/ping", auth.RoleViewer, func(w http.ResponseWriter, r *http.Request) error {
		api.WriteJSON(w, 200, map[string]string{"pong": "ok"})
		return nil
	})

	if resp := e.DoRaw(auth.RoleViewer, "GET", "/api/v1/test/ping", nil); resp.Status != 200 || len(spy.errs) != 0 {
		t.Fatalf("DoRaw: %d, errors %v", resp.Status, spy.errs)
	}
	if resp := e.Do(auth.RoleViewer, "GET", "/api/v1/test/ping", nil); resp.Status != 200 {
		t.Fatalf("Do still returns the response; got %d", resp.Status)
	}
	if len(spy.errs) != 1 || !strings.Contains(spy.errs[0], "not described in proto/openapi.yaml") {
		t.Fatalf("undescribed path: errors = %v", spy.errs)
	}

	// A described path with an undescribed method.
	spy.errs = nil
	e.Do(auth.RoleViewer, "DELETE", "/api/v1/overview", nil)
	if len(spy.errs) != 1 || !strings.Contains(spy.errs[0], "DELETE /api/v1/overview is not described") {
		t.Fatalf("undescribed method: errors = %v", spy.errs)
	}
}

func TestValidateCatchesSchemaViolations(t *testing.T) {
	e := New(t)
	good := e.Do(auth.RoleViewer, "GET", "/api/v1/me", nil)
	req, _ := http.NewRequest("GET", Origin+"/api/v1/me", nil)

	if err := validate(req, good); err != nil {
		t.Fatalf("a real response was rejected: %v", err)
	}
	bad := &Response{Status: 200, Header: good.Header, Body: []byte(`{"user":{"id":"not-a-number"}}`)}
	if err := validate(req, bad); err == nil || !strings.Contains(err.Error(), "violates proto/openapi.yaml") {
		t.Fatalf("wrong body: err = %v", err)
	}
	teapot := &Response{Status: 418, Header: good.Header, Body: []byte(`{"teapot":true}`)}
	if err := validate(req, teapot); err == nil {
		t.Fatal("a body that is neither the 200 schema nor the error schema was accepted")
	}
}

// The query string is sent with the request but plays no part in finding the
// operation; the last page of a list has next_cursor null.
func TestDoAcceptsAQueryString(t *testing.T) {
	spy := &spyTB{TB: t}
	e := New(spy)
	for _, name := range []string{"web-1", "web-2"} {
		e.Do(auth.RoleOperator, "POST", "/api/v1/devices", map[string]string{"name": name})
	}
	type page struct {
		Items      []json.RawMessage `json:"items"`
		NextCursor *string           `json:"next_cursor"`
	}
	var first, last page
	e.Do(auth.RoleAdmin, "GET", "/api/v1/audit?limit=1", nil).JSON(&first)
	if len(first.Items) != 1 || first.NextCursor == nil {
		t.Fatalf("page 1 = %d items, next_cursor %v", len(first.Items), first.NextCursor)
	}
	e.Do(auth.RoleAdmin, "GET", "/api/v1/audit?limit=1&cursor="+*first.NextCursor, nil).JSON(&last)
	if len(last.Items) != 1 || last.NextCursor != nil {
		t.Fatalf("page 2 = %d items, next_cursor %v; want 1 item and null", len(last.Items), last.NextCursor)
	}
	if len(spy.errs) != 0 {
		t.Fatalf("requests with a query string failed validation: %v", spy.errs)
	}
}

// redirectDoc describes one operation that may redirect and one that may not.
const redirectDoc = `openapi: 3.0.3
info: {title: redirects, version: "1"}
paths:
  /go:
    get:
      responses:
        "302": {description: Redirect to the identity provider.}
        default: {$ref: "#/components/responses/Error"}
  /stay:
    get:
      responses:
        "200":
          description: OK.
          content:
            application/json:
              schema: {type: object}
        default: {$ref: "#/components/responses/Error"}
components:
  responses:
    Error:
      description: Error.
      content:
        application/json:
          schema:
            type: object
            required: [error]
            properties:
              error: {type: object}
`

// A redirect only has to be declared: its HTML body is not checked.
func TestValidateRedirects(t *testing.T) {
	d, err := openapi3.NewLoader().LoadFromData([]byte(redirectDoc))
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Validate(context.Background()); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	http.Redirect(rec, httptest.NewRequest("GET", Origin+"/go", nil), "https://idp.example/auth", http.StatusFound)
	found := &Response{Status: rec.Code, Header: rec.Header(), Body: rec.Body.Bytes()}
	if !strings.HasPrefix(found.Header.Get("Content-Type"), "text/html") || len(found.Body) == 0 {
		t.Fatalf("http.Redirect wrote %q with %q", found.Header.Get("Content-Type"), found.Body)
	}

	req := httptest.NewRequest("GET", Origin+"/go?next=%2Fdevices", nil)
	if err := validateDoc(d, req, found); err != nil {
		t.Fatalf("a declared 302 with an HTML body was rejected: %v", err)
	}
	req = httptest.NewRequest("GET", Origin+"/stay", nil)
	if err := validateDoc(d, req, found); err == nil || !strings.Contains(err.Error(), "status 302 is not declared") {
		t.Fatalf("an undeclared 302: err = %v", err)
	}
}

// Do always talks plain HTTP to Origin. A test that needs HTTPS builds its
// own request with an https:// target: httptest then sets r.TLS, so
// api.IsHTTPS is true and StartSession sets a Secure cookie.
func TestHTTPSRequestsAndStartSession(t *testing.T) {
	e := New(t)
	if r := httptest.NewRequest("GET", Origin+"/api/v1/me", nil); r.TLS != nil || api.IsHTTPS(r) {
		t.Fatal("a request to Origin counts as HTTPS")
	}
	req := httptest.NewRequest("GET", "https://hub.test/api/v1/me", nil)
	if req.TLS == nil || !api.IsHTTPS(req) {
		t.Fatalf("https:// target: TLS = %v, IsHTTPS = %v", req.TLS, api.IsHTTPS(req))
	}

	rec := httptest.NewRecorder()
	if err := e.Server.StartSession(rec, req, e.UserID(auth.RoleViewer)); err != nil {
		t.Fatal(err)
	}
	var session *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.SessionCookie {
			session = c
		}
	}
	if session == nil || !session.Secure || !session.HttpOnly {
		t.Fatalf("session cookie = %+v", session)
	}

	// The cookie authenticates a request of its own.
	me := httptest.NewRequest("GET", "https://hub.test/api/v1/me", nil)
	me.AddCookie(session)
	rec = httptest.NewRecorder()
	e.Handler.ServeHTTP(rec, me)
	var body struct {
		User struct {
			Username string `json:"username"`
		} `json:"user"`
		ViaToken bool `json:"via_token"`
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &body) != nil || body.User.Username != "viewer" || body.ViaToken {
		t.Fatalf("GET /me with the cookie = %d %s", rec.Code, rec.Body)
	}
}

func TestFindPathPrefersLiteralSegments(t *testing.T) {
	d, err := loadDoc()
	if err != nil {
		t.Fatal(err)
	}
	for reqPath, want := range map[string]string{
		"/api/v1/devices/12":                "/api/v1/devices/{id}",
		"/api/v1/devices/12/inventory":      "/api/v1/devices/{id}/inventory",
		"/api/v1/me/tokens/3":               "/api/v1/me/tokens/{id}",
		"/api/v1/me/totp":                   "/api/v1/me/totp",
		"/api/v1/system/backups/ovp-1.db":   "/api/v1/system/backups/{name}",
		"/api/v1/nope":                      "",
		"/api/v1/devices/12/inventory/more": "",
	} {
		if got, _ := findPath(d, reqPath); got != want {
			t.Errorf("findPath(%q) = %q; want %q", reqPath, got, want)
		}
	}
}

// kin-openapi may only be linked into test binaries. hubtest is a regular
// package, so nothing but tests may import it.
func TestOnlyTestsImportHubtest(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("the go tool is not on PATH")
	}
	cmd := exec.Command("go", "list", "-tags", "nowebui", "-deps", "-f", "{{.ImportPath}}",
		"github.com/tsix2019/omniviewplus/hub/cmd/ovp-hub")
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	for _, pkg := range strings.Fields(string(out)) {
		if strings.HasSuffix(pkg, "/hub/hubtest") || strings.HasPrefix(pkg, "github.com/getkin/kin-openapi") {
			t.Errorf("ovp-hub links %s; only _test.go files may import hub/hubtest", pkg)
		}
	}
}
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `go test ./hub/hubtest/`

Expected: 编译失败（被测代码还不存在），输出类似：

```
hub/hubtest/hubtest_test.go:34:7: undefined: New
hub/hubtest/hubtest_test.go:38:34: undefined: StartMS
hub/hubtest/hubtest_test.go:39:70: undefined: StartMS
...
FAIL	github.com/tsix2019/omniviewplus/hub/hubtest [build failed]
```

- [ ] **Step 3: 写实现**

创建 `hub/hubtest/hubtest.go`：

```go
// Package hubtest is the shared harness for route tests. It is a normal
// (non-test) package so that the tests of any hub package can import it, but
// nothing outside of _test.go files may do so: it pulls in kin-openapi, which
// must never be linked into ovp-hub or ovp-agent.
//
// An Env is a complete API server on a temporary database with a fake clock
// and one user plus one API token per role. Do sends a request as a role and
// checks the response against proto/openapi.yaml; DoRaw skips the check.
package hubtest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/hub/stream"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

const (
	// Anonymous sends a request without credentials.
	Anonymous auth.Role = ""
	// ReadOnly sends a request with the read-scope API token. The token
	// belongs to the admin user, so only the scope restricts it.
	ReadOnly auth.Role = "readonly"

	// Password is the password of every user New creates.
	Password = "correct-horse-battery"
	// Origin is the scheme and host requests are addressed to.
	Origin = "http://hub.test"
	// RemoteAddr is the client address of every request.
	RemoteAddr = "192.0.2.1:40000"
	// StartMS is where the fake clock starts (Unix milliseconds).
	StartMS int64 = 1_790_000_000_000
)

// Env is one isolated hub: real store, secret box, bus and API server.
type Env struct {
	Server  *api.Server  // register more routes on it before sending requests to them
	Handler http.Handler // Server.Handler()
	Store   *store.Store
	Clock   *clock.Fake
	Bus     *stream.Bus
	Secret  *secret.Box
	Ingest  *ingest.Hub // a real hub with no agents connected: every device is offline
	Config  *config.Config
	Dir     string // the temporary data directory

	t      testing.TB
	users  map[auth.Role]int64
	tokens map[auth.Role]string
}

// Response is a recorded HTTP response.
type Response struct {
	Status int
	Header http.Header
	Body   []byte

	t testing.TB
}

// New builds an Env that is cleaned up when the test ends. The users are
// named "viewer", "operator" and "admin". Each tweak may change the
// configuration before the server is created.
func New(t testing.TB, tweak ...func(*config.Config)) *Env {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	clk := clock.NewFake(time.UnixMilli(StartMS))
	st, err := store.Open(ctx, filepath.Join(dir, "ovp.db"), clk)
	if err != nil {
		t.Fatalf("hubtest: open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	box, err := secret.Open(dir, "")
	if err != nil {
		t.Fatalf("hubtest: open secret box: %v", err)
	}
	cfg := &config.Config{}
	cfg.DataDir = dir
	cfg.Backup.Keep = 7
	cfg.Update.Check = true
	for _, f := range tweak {
		f(cfg)
	}
	bus := stream.NewBus()
	hub := ingest.New(ingest.Options{Store: st, Clock: clk, ReportInterval: 30 * time.Second, HubVersion: "test"})
	srv := api.New(api.Deps{Store: st, Ingest: hub, Bus: bus, Secret: box, Clock: clk, Config: cfg})

	e := &Env{
		Server: srv, Handler: srv.Handler(), Store: st, Clock: clk, Bus: bus, Secret: box, Ingest: hub,
		Config: cfg, Dir: dir,
		t: t, users: map[auth.Role]int64{}, tokens: map[auth.Role]string{},
	}
	hash, err := auth.HashPasswordCost(Password, 1000) // cheap on purpose; production uses 600000
	if err != nil {
		t.Fatalf("hubtest: hash password: %v", err)
	}
	// admin first: it gets id 1, like the administrator the setup wizard creates.
	for _, role := range []auth.Role{auth.RoleAdmin, auth.RoleOperator, auth.RoleViewer} {
		id, err := st.CreateUser(ctx, string(role), hash, string(role), false, StartMS)
		if err != nil {
			t.Fatalf("hubtest: create user %s: %v", role, err)
		}
		e.users[role] = id
		e.tokens[role] = e.newToken(id, string(role), "write")
	}
	e.tokens[ReadOnly] = e.newToken(e.users[auth.RoleAdmin], "readonly", "read")
	return e
}

func (e *Env) newToken(userID int64, name, scope string) string {
	e.t.Helper()
	plain, hash := ingest.NewToken(ingest.PrefixAPI)
	if _, err := e.Store.CreateAPIToken(context.Background(), userID, name, hash, scope, nil, StartMS); err != nil {
		e.t.Fatalf("hubtest: create API token: %v", err)
	}
	return plain
}

// UserID returns the id of the user with the role (ReadOnly maps to admin).
func (e *Env) UserID(role auth.Role) int64 {
	if role == ReadOnly {
		role = auth.RoleAdmin
	}
	id, ok := e.users[role]
	if !ok {
		e.t.Fatalf("hubtest: no user for role %q", role)
	}
	return id
}

// Token returns the API token Do uses for the role: a write-scope token for
// viewer, operator and admin, the read-scope token for ReadOnly.
func (e *Env) Token(role auth.Role) string {
	tok, ok := e.tokens[role]
	if !ok {
		e.t.Fatalf("hubtest: no token for role %q", role)
	}
	return tok
}

// Do sends a request as the role and checks the response against
// proto/openapi.yaml: the path and method must be described there, the
// status must be listed for the operation and the body must match its
// schema. A violation fails the test (t.Errorf) and the response is still
// returned. body is marshalled to JSON unless it is nil, a []byte or a string.
func (e *Env) Do(role auth.Role, method, path string, body any) *Response {
	e.t.Helper()
	req, resp := e.roundTrip(role, method, path, body)
	if err := validate(req, resp); err != nil {
		e.t.Errorf("hubtest: %s %s answered %d: %v\nbody: %s", method, path, resp.Status, err, resp.Body)
	}
	return resp
}

// DoRaw is Do without the OpenAPI check, for paths that are not part of the
// description (test routes, the web panel) and for event streams.
func (e *Env) DoRaw(role auth.Role, method, path string, body any) *Response {
	e.t.Helper()
	_, resp := e.roundTrip(role, method, path, body)
	return resp
}

func (e *Env) roundTrip(role auth.Role, method, path string, body any) (*http.Request, *Response) {
	e.t.Helper()
	var raw []byte
	switch b := body.(type) {
	case nil:
	case []byte:
		raw = b
	case string:
		raw = []byte(b)
	default:
		var err error
		if raw, err = json.Marshal(body); err != nil {
			e.t.Fatalf("hubtest: marshal request body: %v", err)
		}
	}
	req := httptest.NewRequest(method, Origin+path, bytes.NewReader(raw))
	req.RemoteAddr = RemoteAddr
	if method != http.MethodGet && method != http.MethodHead {
		req.Header.Set("Content-Type", "application/json")
	}
	if role != Anonymous {
		req.Header.Set("Authorization", "Bearer "+e.Token(role))
	}
	rec := httptest.NewRecorder()
	e.Handler.ServeHTTP(rec, req)
	return req, &Response{Status: rec.Code, Header: rec.Header(), Body: rec.Body.Bytes(), t: e.t}
}

// JSON unmarshals the body into v and fails the test if that is not possible.
func (r *Response) JSON(v any) {
	r.t.Helper()
	if err := json.Unmarshal(r.Body, v); err != nil {
		r.t.Fatalf("hubtest: decode response (status %d): %v\nbody: %s", r.Status, err, r.Body)
	}
}

// ErrorCode returns error.code of an error response, or "" if the body is
// not an error object.
func (r *Response) ErrorCode() string {
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(r.Body, &body) != nil {
		return ""
	}
	return body.Error.Code
}

// ---------- OpenAPI ----------

var (
	docOnce sync.Once
	doc     *openapi3.T
	docErr  error
)

// SpecPath returns the absolute path of proto/openapi.yaml, found relative
// to this source file so that it works from any package's test.
func SpecPath() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "proto", "openapi.yaml")
}

func loadDoc() (*openapi3.T, error) {
	docOnce.Do(func() {
		doc, docErr = openapi3.NewLoader().LoadFromFile(SpecPath())
		if docErr == nil {
			docErr = doc.Validate(context.Background())
		}
	})
	return doc, docErr
}

// findPath returns the path template of the description that matches a
// request path. Literal segments win over {parameters}.
func findPath(d *openapi3.T, reqPath string) (string, *openapi3.PathItem) {
	want := strings.Split(reqPath, "/")
	best, bestLiteral := "", -1
	for tmpl := range d.Paths.Map() {
		parts := strings.Split(tmpl, "/")
		if len(parts) != len(want) {
			continue
		}
		literal, ok := 0, true
		for i, p := range parts {
			switch {
			case strings.HasPrefix(p, "{") && strings.HasSuffix(p, "}"):
				ok = want[i] != ""
			case p == want[i]:
				literal++
			default:
				ok = false
			}
			if !ok {
				break
			}
		}
		if ok && literal > bestLiteral {
			best, bestLiteral = tmpl, literal
		}
	}
	if best == "" {
		return "", nil
	}
	return best, d.Paths.Value(best)
}

func validate(req *http.Request, resp *Response) error {
	d, err := loadDoc()
	if err != nil {
		return fmt.Errorf("proto/openapi.yaml: %w", err)
	}
	return validateDoc(d, req, resp)
}

// validateDoc checks resp against the operation of d that matches req. The
// query string plays no part in finding the operation. A redirect (3xx) must
// be listed for the operation under its own status code (a default response
// does not count); only its status and declared headers are checked, never
// its body, because http.Redirect writes a short HTML page.
func validateDoc(d *openapi3.T, req *http.Request, resp *Response) error {
	tmpl, item := findPath(d, req.URL.Path)
	if item == nil {
		return fmt.Errorf("the path is not described in proto/openapi.yaml (use DoRaw for paths outside the description)")
	}
	op := item.GetOperation(req.Method)
	if op == nil {
		return fmt.Errorf("%s %s is not described in proto/openapi.yaml", req.Method, tmpl)
	}
	opts := &openapi3filter.Options{IncludeResponseStatus: true}
	if resp.Status >= 300 && resp.Status < 400 {
		if op.Responses.Status(resp.Status) == nil {
			return fmt.Errorf("status %d is not declared for %s %s in proto/openapi.yaml", resp.Status, req.Method, tmpl)
		}
		opts.ExcludeResponseBody = true
	}
	in := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{
			Request: req,
			Route:   &routers.Route{Spec: d, Path: tmpl, PathItem: item, Method: req.Method, Operation: op},
		},
		Status:  resp.Status,
		Header:  resp.Header,
		Options: opts,
	}
	in.SetBodyBytes(resp.Body)
	if err := openapi3filter.ValidateResponse(context.Background(), in); err != nil {
		return fmt.Errorf("the response violates proto/openapi.yaml (%s %s): %w", req.Method, tmpl, err)
	}
	return nil
}
```

- [ ] **Step 4: 运行测试，确认通过**

Run: `go test ./hub/hubtest/`

Expected: `ok  	github.com/tsix2019/omniviewplus/hub/hubtest	<耗时>`，没有 `FAIL`。

Run: `go vet ./hub/hubtest/`

Expected: 没有任何输出。

- [ ] **Step 5: 全量回归**

```bash
gofmt -l hub proto internal
go vet -tags nowebui ./...
go test -tags nowebui ./...
```

Expected: `gofmt -l` 和 `go vet` 没有输出；`go test` 每个包都是 `ok` 或 `[no test files]`。`go mod tidy` 之后 `git diff go.mod go.sum` 应为空。

- [ ] **Step 6: 提交**

```bash
git add hub/hubtest/hubtest_test.go hub/hubtest/hubtest.go
git commit -m "test(hubtest): add shared route-test harness with OpenAPI response validation"
```

---

## 规格澄清

编写本计划时遇到的规格空白与取舍。每一条都已经落实在上面的代码和测试里；如果协调者要改其中某条，改动范围已注明。

1. **第 19 节之外新增的导出接口。**
   - `hub/stream`：`(*Bus).Topics() []string`、`(*Bus).OnSubscribe(fn func(topic string))`；`Bridge`（`NewBridge`、`SetBooster`、`OnReport`、`OnProbe`、`OnStatus`、`Tick`、`Run`）；`SSE`（`NewSSE`、`Serve`、`Active`）；`ParseTopics`、`DeviceTopic`、`TopicOverview`、`TopicAlerts` 和各事件结构。计划 5 发布告警事件时用 `stream.TopicAlerts`，事件名 `alert.fired` / `alert.resolved`。
   - `hub/auth`：`Service` 及其方法、`Limiter`、密码与 TOTP 函数、`WithPrincipal`、`(Role).Valid`。
   - `hub/api`：`(*Server).SetFallback(http.Handler)`、`(*Server).OnSecurity(func(title, body string))`、`(*Server).Routes() []Route`、`Route`、`(*Server).HandlePublic(pattern string, h http.HandlerFunc)`、`IsHTTPS(r *http.Request) bool`、`NoteForwardedProto(r *http.Request, trusted []netip.Prefix) *http.Request`、`(*Server).StartSession(w http.ResponseWriter, r *http.Request, userID int64) error`（规格 19.3 点名，见澄清 23）。
   - `hub/store`：`ErrConflict`，以及 Task 1、2 列出的全部方法和类型。
   - `hub/hubtest`：整个包（规格 19.3 预留了名字），导出接口见 Task 20 的 Produces。
2. **安全事件的接线（需要计划 5 配合）。** 规格 9.3 要求登录锁定和管理员密码重置发 `security` 通知，但第 19 节没有规定认证代码怎样触发通知，而 `hub/api` 不能导入 `hub/notify`（计划 5 依赖计划 4）。本计划提供钩子 `(*api.Server).OnSecurity(fn func(title, body string))`；计划 5 在 `// wire:alert` 处加一行 `a.api.OnSecurity(disp.Security)` 即可。钩子未设置时两类事件仍然写审计日志，只是不发通知。
3. **命令行重置密码不发通知。** `ovp-hub user reset-password` 在 `serve` 进程之外运行，拿不到通知分发器，所以只写审计（用户名 `cli`），不发 `security` 通知。
4. **客户端地址、受信代理与 HTTPS 判定。** 规格 19.2 规定根中间件已按 `trusted_proxies` 改写 `r.RemoteAddr`，所以 `hub/api` 直接读它，不再解析 `X-Forwarded-For`。HTTPS 按规格 19.3 逐请求判定：`r.TLS != nil`，或这次请求的直连对端在 `trusted_proxies` 内且带 `X-Forwarded-Proto: https`。因为改写之后看不到直连对端，判定放在根中间件里完成：Task 19 在计划 3 的 `realIP` 中、改写之前加一行 `r = api.NoteForwardedProto(r, trusted)`，结论存入请求上下文（键和读写函数都在 `hub/api`，`hub/cmd/ovp-hub` 本来就导入它），`api.IsHTTPS(r)` 读取。`X-Forwarded-Host` 不被采用；反向代理改写了 `Host` 的部署需要设置 `public_url`（CSRF 的同源判断同时接受请求的 `Host` 和 `public_url` 的主机）。这是本计划对计划 3 文件除装配标记之外的唯一一处修改。
5. **`must_change_password` 的效果。** 表里有这一列，规格没说它怎样生效。本计划：该标志为真的用户除 `GET /api/v1/me`、`POST /api/v1/me/password`、`POST /api/v1/auth/logout` 外一律 `403 password_change_required`；管理员新建的用户、被管理员或命令行重置密码的用户都带这个标志；用户自己改密后清除。
6. **哪些操作必须用 Cookie 会话。** 改密、TOTP 启停、API 令牌的创建和删除在用 API 令牌调用时返回 `403 session_required`，防止泄露的令牌被用来扩大权限或接管账户。规格只说「write 令牌允许所属用户角色的全部操作」，这是对它的收紧。`DELETE /api/v1/me/totp` 不要求再次输入密码或验证码（规格未要求）。
7. **CSRF 对无请求体的请求。** 规格要求 Cookie 会话的状态变更请求带 `Content-Type: application/json`。本计划对 `DELETE` 和无请求体的 `POST` 同样要求这个头——前端的请求封装统一加上即可（计划 6 需要知道这一点）。
8. **初始化闸门的范围。** `409 setup_required` 作用于 `/api/v1/` 下除 `/api/v1/setup` 以外的所有路由，包括 `POST /api/v1/auth/login` 和计划 5、7 后来注册的路由。`/healthz`、`/ws/agent`、安装脚本和网页面板不受影响。
9. **`/healthz` 的归属。** 它由计划 3 挂在根路由上，本计划的 `api.Server` 不重复注册，只在 `openapi.yaml` 里描述它。因此它的响应不带第 10 节的安全响应头，也不经过契约测试。
10. **`(*api.Server).Handler()` 的挂载方式。** 计划 3 的标记注释建议把接口挂在 `/api/v1/`、面板挂在 `/`。本计划把 `Handler()` 整体挂在 `/`：它内部再分发到接口路由、「其余 `/api/` 路径的 JSON 404」和面板回退，这样面板页面也带安全响应头。计划 7 直接挂在根路由上的 `/install.sh`、`/install.ps1`、`/dl/{file}` 是更具体的模式，不受影响。
11. **关停时仍打开的 SSE 连接。** 计划 3 的 `listenAndServe` 用 `http.Server.Shutdown` 加 5 秒宽限；仍打开的事件流不会主动结束，关停会等满宽限期后被强制关闭。功能上没有问题，只是有人开着面板时停服务会多等几秒。若要立即结束，需要在计划 3 的 `http.Server` 上设置 `BaseContext` 或 `RegisterOnShutdown`，不属于本计划持有的代码。
12. **探测历史的分辨率。** 规格没说 `GET /api/v1/probes/{id}/history` 何时用原始结果、何时用小时聚合。本计划：跨度不超过 6 小时读 `probe_results_raw`，否则读 `probe_results_1h`，响应里用 `resolution` 字段标明。
13. **`metrics` 事件不带设备标识。** 规格第 12 节的数据是 `{ts, samples}`，本计划照此实现。同时订阅多个 `device:<id>` 主题的客户端无法从事件数据区分设备；面板一次只看一台设备，不受影响。
14. **自适应上报的触发时机。** 规格 6.2 第 8 条只说「每 60 秒」。本计划在订阅建立的瞬间就调用一次 `Boost`，之后每 60 秒一次（验收标准要求打开设备页即加速）。
15. **`about` 里的更新信息。** 键名取自规格第 13 节（`update.latest`、`update.checked_at`、`update.notes_url`）；值的格式规格没写，本计划按计划 7 的写法读取：`update.latest` 是不带 `v` 的版本号，`update.checked_at` 是 Unix 毫秒的十进制字符串。三个键都不存在时对应字段为 `null`，`available` 为 `false`。
16. **`install_type`。** 按规格第 13 节读环境变量 `OVP_INSTALL_TYPE`，缺省 `binary`，取值限定为 `binary`、`docker`、`package`。计划 7 若提供统一的检测函数，把 `handlers_system.go` 的 `installType()` 改为调用它即可（一处）。
17. **安装命令的格式**与计划 7 的脚本参数一致：`install.sh` 用 `--hub`、`--token`、`--enroll-token`；`install.ps1` 用 `-Hub`、`-Token`、`-EnrollToken`。
18. **内嵌面板。** 按规格 19.1，`hub/webui/dist/` 不入库，所以不带 `nowebui` 标签时 `hub/webui` 和 `hub/cmd/ovp-hub` 在没有前端产物的工作区里无法编译；CI 和开发命令需要带 `-tags nowebui`，或先把 `web/dist` 复制到位。SPA 回退的细则（带扩展名的缺失路径返回 404、`api/` `ws/` `dl/` 前缀不回退）是本计划定的。
19. **OpenAPI 的反向检查。** 契约测试检查「每条已注册路由都在文档里且权限一致」，不检查「文档里的每个操作都有路由」，因为 `hub/api` 自己的测试环境里没有计划 5、7 的路由。计划 5、7 在各自的测试里对自己追加的路径做同样的校验。
20. **生成代码的替身。** 本计划的全部代码在一个临时模块里对照计划 1、3 文档中的真实代码（`internal/clock`、`internal/semver`、`proto/meta`、`proto/metrics`、`hub/config`、`hub/secret`、`hub/store`、`hub/maintenance`、`hub/cmd/ovp-hub`）编译并跑通了全部测试，任务顺序也逐个回放过。有三处用的是按规格第 6、19 节手写的替身，因为那里没有可直接取用的源码：`proto/ovp/v1` 的生成代码（只用到 `Sample`、`ProbeResult`、`ProbeSpec` 的字段）、`proto/validate`（只用到 `CleanString`、`MetricName`、`ProbeSpec` 和四个探测范围常量）、`hub/ingest`（只用到第 19 节列出的方法和令牌工具）。如果这三处的真实签名与第 19 节有出入，以第 19 节为准调整调用点。

21. **`hub/hubtest` 与 `hub/api` 自己的测试。** `hub/hubtest` 导入 `hub/api`，所以 `hub/api` 包内的测试（`package api`）不能反过来导入它——那是导入环。`hub/api` 的测试需要直接访问未导出的东西（内部路由表、`fakeIngest`、响应结构），因此继续使用包内的 `testenv_test.go`；`hub/hubtest` 是给**其他包**（计划 5、7 以及第 2 期各计划）用的同一套做法的导出版本：同样的临时库、假时钟、每个角色的用户，`Do` 同样用 kin-openapi 校验响应。两处的校验逻辑各约 40 行，是有意的重复。区别只有两点：`hubtest` 用 API 令牌而不是 Cookie 会话发请求（所以不涉及 CSRF 头），接入层是真实的 `*ingest.Hub`（没有采集端连接，所有设备都离线）而不是可编程的假对象。
22. **`kin-openapi` 的位置。** 规格第 2 节写的是「仅测试」。`hub/hubtest` 是非测试包，`kin-openapi` 因此成为一个普通包的依赖；约束改由 `TestOnlyTestsImportHubtest` 保证：`ovp-hub` 的依赖闭包里不得出现 `hub/hubtest` 或 `kin-openapi`。`go.mod` 不需要改动（Task 9 已经加入该依赖）。
23. **`StartSession` 的「更新最后登录时间」与审计动作。** 规格 19.3 要求 `StartSession` 「创建会话、按 `IsHTTPS` 设置 Cookie、更新最后登录时间并写审计 `login.success`」，但规格第 5 节的 `users` 表没有最后登录时间列，本计划也不改计划 3 的迁移。本计划的落实：新会话行的 `created_at` 和 `login.success` 审计记录（带时间、地址、用户）就是最后登录时间的记录，不另写库；以后若要在用户列表里显示它，可以加一列并只改 `StartSession` 一处。为了只有一条建会话的路径，登录路由改为 `auth.Service.CheckLogin` + `StartSession`，初始化向导也调用 `StartSession`；因此登录成功的审计动作统一为 `login.success`（不再有 `login.success`），初始化向导依次写 `login.success` 和 `setup.create_admin`。`auth.Service.Login` 保留（建会话但不下发 Cookie、不写审计），`hub/auth` 和 Task 19 的测试用它。
24. **`hub/hubtest` 对查询串、重定向和 HTTPS 的处理。** `Do` 的 `path` 可以带查询串，找路径模板只看 `URL.Path`；3xx 响应必须在操作里按码声明（`default` 不算），只校验状态码和声明的响应头、不校验响应体；`Do` 只发 `http://hub.test`，需要 HTTPS 的测试自己用 `httptest.NewRequest` 建 `https://` 请求（标准库会设置 `r.TLS`，`api.IsHTTPS` 为真）。三点都有 Task 20 的测试。

## 自检记录

**规格覆盖**

| 规格 | 落实在 |
|---|---|
| 8.1 `user reset-password`、`user disable-totp` | Task 19 |
| 第 10 节：首次启动与 `setup_required` | Task 10（闸门）、Task 11（向导）、Task 1（`CreateFirstAdmin`） |
| 第 10 节：密码规则与 PBKDF2 | Task 3 |
| 第 10 节：会话 Cookie、7 天、不足 3.5 天续期、只存哈希 | Task 5、Task 10 |
| 第 10 节：TOTP 与 8 个恢复码（`totp_recovery:<user_id>`） | Task 3、Task 5、Task 11 |
| 第 10 节：登录限流与 `security` 通知 | Task 4、Task 5、Task 11（钩子见澄清 2） |
| 第 10 节：API 令牌、`read`/`write`、免 CSRF | Task 5、Task 10、Task 11 |
| 第 10 节：CSRF、四个响应头 | Task 10 |
| 第 10 节：角色权限表 | 各路由任务的 `Handle` 调用；Task 17 逐条路由验证 |
| 第 11 节：错误格式、分页参数、列表外壳 | Task 9、Task 10 |
| 第 11 节：`setup`、`auth`、`me` 各路由 | Task 11 |
| 第 11 节：`overview`、设备详情、`series`、`metrics`、`inventory` | Task 12 |
| 第 11 节：设备增删改、`rotate-token`、`inventory/refresh`、`enroll-tokens` | Task 13 |
| 第 11 节：探测各路由与历史 | Task 14 |
| 第 11 节：`users`、`audit` | Task 15 |
| 第 11 节：`system/about`、`system/backups`、`stream` | Task 16 |
| 第 11 节：未知路径回退到 `index.html` | Task 18、Task 19 |
| 第 12 节：主题、事件、64 条缓冲丢最旧、20 秒保活、单用户 6 条连接、自适应上报 | Task 6、Task 7、Task 8、Task 16 |
| 第 17 节：对照 OpenAPI 的契约测试、角色限制测试 | Task 9、Task 10（自动校验）、Task 17 |
| 19.1：`nowebui` 与占位页位置 | Task 18 |
| 19.2：`ForgetDevice` + `Disconnect(CloseBadToken)`、读 `RemoteAddr`、装配标记 | Task 13、Task 10、Task 19 |
| 19.3：`(*api.Server).StartSession`（会话、`Secure` 跟随 `IsHTTPS`、审计 `login.success`） | Task 10（实现与测试）、Task 11（登录与初始化改用它）、Task 5（`CheckLogin`）、Task 20（HTTPS 用法） |
| 第 20 节：`openapi.yaml` 的公共部分 | Task 9 |
| 19.3：`hub/hubtest` 测试装配包 | Task 20 |
| 19.3：`HandlePublic`、逐请求的 `IsHTTPS`、参数校验统一 `bad_request` | Task 10（`realIP` 的改动在 Task 19） |

第 11 节表格里不属于本计划的行：`POST /api/v1/devices/{id}/upgrade`、`POST /api/v1/system/update-check`（计划 7）；`alerts`、`rules`、`channels`、`silences`（计划 5）；`/install.sh`、`/install.ps1`、`/dl/{file}`（计划 7）；`GET /healthz`、`GET /ws/agent`（计划 3）。

**占位符检查**：全文没有「待定」「稍后实现」一类的步骤；每个写代码的步骤都给出了完整文件，修改既有文件的步骤（Task 19）给出了插入位置和完整代码；每条命令都写了预期输出。

**类型一致性**：各任务 Interfaces 里的 Consumes / Produces 签名由脚本直接从最终代码中提取，而不是手抄，所以与步骤里的代码一致；「运行测试，确认失败」的预期输出取自按任务顺序回放时的真实输出。自检中发现并已在正文修正的问题：`TestSecurityHeaders` 最初依赖 Task 11 才注册的路由，已改为使用任何响应都会带安全头的未知接口路径；`hub/api` 最初自行解析 `X-Forwarded-For`、自行注册 `/healthz`，已按规格 19.2 和计划 3 的实际代码去掉；HTTPS 判定最初是「只要配置了受信代理就采信 `X-Forwarded-Proto`」，已按规格 19.3 改为逐请求判定；安全事件钩子的签名已改为计划 5 能直接传入 `disp.Security` 的 `func(title, body string)`。
