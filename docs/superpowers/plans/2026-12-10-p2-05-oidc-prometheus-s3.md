# 第 2 期计划 5：OIDC、Prometheus 导出、S3 备份 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 为 v0.4 的服务端增加 OIDC 单点登录、Prometheus 文本格式导出（服务端汇总 `/metrics` 与采集端可选本机端点）、以及本地备份成功后的 S3 上传与保留清理。

**Architecture:** 三块功能各自是独立的新包，通过第 1 期规格第 19 节定死的接口接入：`hub/sso`（OIDC，向 `api.Server` 注册路由）、`internal/promtext` + `hub/promexport` + `agent/metricsexport`（导出）、`hub/backups3` + `hub/maintenance` 的上传钩子（S3）。OIDC 登录成功后用第 1 期规格 19.3 的 `(*api.Server).StartSession` 建立会话（本计划不自建会话或会话 Cookie）；serve 装配使用第 1 期约定的 app 字段（`a.cfg`、`a.st`、`a.box`、`a.clk`、`a.api`、`a.ing`）和 `// wire:*` 标记。其余对第 1 期「第 19 节之外」代码的依赖集中在少数几个标明的适配点，Task 0 逐项复核。测试用测试内的最小 OIDC 提供方、`httptest` 的 S3 假服务和严格的文本格式解析器，全部经 `internal/clock` 注入时间。

**Tech Stack:** Go 1.26、`github.com/coreos/go-oidc/v3`、`golang.org/x/oauth2`、`github.com/minio/minio-go/v7`、`modernc.org/sqlite`、第 1 期计划 4 的路由测试装配 `hub/hubtest`（仅测试）、标准库 `net/http`、`crypto/rsa`。

- 规格来源：[第 2 期规格](../specs/2026-12-10-phase-2-deep-monitoring-spec.md) 第 2、6（迁移 4）、8.4、8.5、8.6、9.1、11 节；[第 1 期规格](../specs/2026-12-10-phase-1-core-spec.md) 第 8.2、8.6、8.7、10、11、19 节。
- 前置：第 1 期全部完成；第 2 期计划 1–3 已执行（迁移 `0002_v02.sql`、`0003_v03.sql` 已存在，Task 0 核对）。除迁移编号外本计划不依赖第 2 期其他计划的代码；迁移 4 的文件 `0004_v04.sql` 与计划 4 共用、各自追加（见 Task 1 和文末「规格澄清」第 1 条）。
- 不在本计划：第 2 期其余内容；网页（计划 6）。计划 6 以本计划写入 `proto/openapi.yaml` 的内容和文末「给计划 6 的接口摘要」为准。

## Global Constraints

- Go 模块 `github.com/tsix2019/omniviewplus`，仓库根目录单一模块；`go.mod` 写 `go 1.26`；`CGO_ENABLED=0`。
- 本计划允许新增的 Go 依赖只有三个：`github.com/coreos/go-oidc/v3`、`golang.org/x/oauth2`、`github.com/minio/minio-go/v7`，且只进入服务端二进制。采集端（`agent/...`）不得导入它们。
- 代码标识符、注释、提交信息、日志用英文；提交信息用约定式提交（`feat:`、`fix:`、`test:`、`docs:`）。
- 依赖方向：`agent/*` 和 `hub/*` 只依赖 `proto/*` 和 `internal/*`，互不依赖；`hub/store` 不依赖其他 hub 包。
- 时间一律为 Unix 毫秒整数；JSON 字段 snake_case。
- 所有依赖时间的逻辑经 `internal/clock` 注入；测试不使用固定 `sleep`（只允许「等待事件，超时即失败」的 `select`）。
- 所有写库操作经 `(*store.Store).Write`；读经 `(*store.Store).Reader()`。
- 密钥（OIDC 客户端密钥）用 `hub/secret` 的 `Box` 加密后入库；接口读取时以 `********` 掩码，写入时提交掩码值表示不修改。
- 错误响应格式 `{"error": {"code": "...", "message": "..."}}`，由 `api.Error` 产生。
- 每个 REST 路由至少一个经 `hubtest` 的 `Do` 按 `proto/openapi.yaml` 校验响应的契约测试，以及角色限制测试。路由测试只用第 1 期计划 4 的 `hub/hubtest`（第 1 期规格 19.3），本计划不建任何测试装配包；`hubtest` 没有的辅助函数放在使用方包自己的 `_test.go` 里。
- 按第 1 期规格 19.3：参数校验失败一律 `400 bad_request`（不使用 `invalid_request`）；不需要登录的路由用 `(*api.Server).HandlePublic(pattern, http.HandlerFunc)` 注册，其 OpenAPI 操作写 `security: []` 且不带 `x-min-role`；需要登录的 OpenAPI 操作必须带 `x-min-role`（`viewer`、`operator` 或 `admin`，与 `Handle` 的最低角色一致）；判断请求是否经 HTTPS 到达一律用 `api.IsHTTPS(r)`。
- 第 19 节列出的名字和类型不得改动。修改第 1 期文件时只做本计划写明的追加或整函数替换。

---

## 文件结构

新建：

| 文件 | 职责 |
|---|---|
| `hub/store/oidc.go` | `users.oidc_subject` 访问方法、批量读写 `settings`、密码登录限制判断 |
| `hub/store/oidc_test.go` | 迁移 4（本计划部分）与上述方法的测试 |
| `hub/store/testdata/phase1_schema.sql` | 第 1 期表结构（从规格提取），供迁移测试使用 |
| `hub/store/promexport.go` | 导出所需的三个只读查询 + 系统审计写入 |
| `hub/store/promexport_test.go` | 上述查询的测试 |
| `hub/sso/service.go` | `Service`、`Options`、路由注册、公开路由的错误输出 |
| `hub/sso/settings.go` | OIDC 设置的读取、校验、加密保存 |
| `hub/sso/handlers_settings.go` | `GET /api/v1/auth/providers`、`GET/PUT /api/v1/system/oidc` |
| `hub/sso/flow.go` | 短期加密 Cookie（state、nonce、PKCE verifier） |
| `hub/sso/claims.go` | 角色映射、用户名推导 |
| `hub/sso/provider.go` | 发现文档缓存、`oauth2.Config` |
| `hub/sso/handlers_flow.go` | `start`、`callback`、登录与绑定的收尾 |
| `hub/sso/handlers_me.go` | `GET/DELETE /api/v1/me/oidc`、`POST /api/v1/me/oidc/link` |
| `hub/sso/*_test.go` | 各文件对应测试；`fixture_test.go` 是建在 `hubtest` 上的夹具和浏览器式请求辅助函数，`idp_test.go` 是测试内的最小 OIDC 提供方 |
| `internal/promtext/promtext.go` | 文本格式写出器、名称与转义规则、严格解析器（供测试校验输出） |
| `internal/promtext/promtext_test.go` | 测试 |
| `hub/promexport/promexport.go` | 服务端 `GET /metrics` |
| `hub/promexport/promexport_test.go` | 测试 |
| `agent/metricsexport/metricsexport.go` | 采集端本机 `/metrics` |
| `agent/metricsexport/metricsexport_test.go` | 测试 |
| `hub/backups3/backups3.go` | S3 客户端：上传、按 `keep` 清理 |
| `hub/backups3/run.go` | 一次「上传 + 清理 + 记录结果」的编排 |
| `hub/backups3/routes.go` | `GET /api/v1/system/s3`（只读状态） |
| `hub/backups3/*_test.go` | 测试；`fake_test.go` 是 `httptest` 的 S3 假服务 |
| `hub/config/s3.go` | `backup.s3.*` 配置结构与 `OVP_BACKUP_S3_*` 环境变量 |
| `hub/config/s3_test.go` | 测试 |
| `hub/maintenance/offsite.go` | 本地备份成功后的异地上传钩子 |
| `hub/maintenance/offsite_test.go` | 测试 |

修改（第 1 期文件，均为追加或整函数替换）：

| 文件 | 改动 |
|---|---|
| `hub/store/migrations/0004_v04.sql`（与计划 4 共用：已存在则追加，否则新建；见 Task 1） | 迁移 4 中本计划的两条语句 |
| 登录处理器（Task 0 确认位置） | 密码校验成功后追加一段「仅管理员可用密码登录」的判断 |
| `hub/maintenance` 中的 `Backup` | 原函数改名为 `backupLocal`，新增同签名的 `Backup` 包一层 |
| `hub/config` 的配置结构与环境变量加载处 | `backup` 段追加 `S3` 字段；加载末尾调用 `ApplyEnv` |
| `hub/cmd/ovp-hub/serve.go` 的 `(*app).serve`（`// wire:update` 标记的上一行） | 用 `a.cfg`、`a.st`、`a.box`、`a.clk`、`a.ing`、`a.api` 追加 sso、promexport、backups3 的装配 |
| `agent/config` 与采集端主循环 | 追加 `metrics_listen` 配置与导出器接线 |
| `proto/openapi.yaml` | 追加本计划的全部路由与结构 |
| `go.mod`、`go.sum` | 三个新依赖 |

---

### Task 0: 复核前提

第 1 期代码在本计划编写时尚不存在。本任务不写产品代码，只确认本计划依赖的符号与文件。**任何一项与下文不符时停止执行**：先按「不符时」一栏处理，处理不了就修订本计划再继续。

**Files:**
- 不创建、不修改任何产品文件（Step 0.2 的临时检查文件用完即删）。

**Interfaces:**
- Consumes: 第 1 期规格第 19 节的全部签名（含 19.3 的 `hub/hubtest`、`HandlePublic`、`IsHTTPS`、`StartSession`）；第 1 期约定的 serve 装配字段与标记；第 2 期计划 1–3 的迁移文件 `0002_v02.sql`、`0003_v03.sql`。
- Produces: 一份确认记录（写在本次执行的工作笔记或 PR 描述里），列出 A1–A12 每项的核对结果。A1、A5、A8、A10、A12 已按完成的第 1 期计划 2/3/4 写成事实（不符即停止）；仍需记录实际情况的只有 A6、A7、A11。

- [ ] **Step 0.1: 确认仓库可构建、测试通过**

Run: `go build -tags nowebui ./... && go test -tags nowebui ./hub/... ./internal/... ./proto/... 2>&1 | tail -n 5`
Expected: 无编译错误；测试输出全部为 `ok` 或 `no test files`。

- [ ] **Step 0.2: 确认第 19 节的符号（必须逐字一致）**

Run:

```bash
while read -r pkg sym; do
  if go doc "$pkg" "$sym" >/dev/null 2>&1; then echo "ok   $pkg $sym"; else echo "MISS $pkg $sym"; fi
done <<'EOF'
./internal/clock Clock
./internal/clock Real
./internal/clock NewFake
./internal/clock Fake.Advance
./hub/store Open
./hub/store Store.Close
./hub/store Store.Write
./hub/store Store.Reader
./hub/store ErrNotFound
./hub/store Store.CreateDevice
./hub/store Store.ListDevices
./hub/store Store.AppendSamples
./hub/store Store.Flush
./hub/store SamplePoint
./hub/store Store.ListProbes
./hub/store Probe
./hub/store Store.GetSetting
./hub/store Store.SetSetting
./hub/secret Open
./hub/secret Box.Seal
./hub/secret Box.Unseal
./hub/ingest New
./hub/ingest Options
./hub/ingest Hub.Online
./hub/ingest NewToken
./hub/ingest HashToken
./hub/stream NewBus
./hub/auth Role
./hub/auth RoleViewer
./hub/auth RoleOperator
./hub/auth RoleAdmin
./hub/auth Principal
./hub/auth FromContext
./hub/api New
./hub/api Deps
./hub/api Server.Handler
./hub/api Server.Handle
./hub/api Server.HandlePublic
./hub/api IsHTTPS
./hub/api Server.StartSession
./hub/api HandlerFunc
./hub/api WriteJSON
./hub/api Error
./hub/api DecodeJSON
./hub/api Server.Audit
./hub/maintenance Backup
./hub/maintenance BackupInfo
./agent/collector Sample
./proto/meta Version
EOF
```

Expected: 49 行全部以 `ok` 开头。出现 `MISS` 即停止。

再核对本计划用到的具体签名（与第 19 节逐字比对）：

```bash
go doc ./hub/store Store.Write        # func (s *Store) Write(ctx context.Context, fn func(tx *sql.Tx) error) error
go doc ./hub/store Store.CreateDevice # func (s *Store) CreateDevice(ctx context.Context, name, group, tokenHash, fingerprint string) (int64, error)
go doc ./hub/store Store.ListProbes   # func (s *Store) ListProbes(ctx context.Context, deviceID int64) ([]Probe, error)
go doc ./hub/api Server.Handle        # func (s *Server) Handle(pattern string, min auth.Role, h HandlerFunc)
go doc ./hub/api Server.HandlePublic  # func (s *Server) HandlePublic(pattern string, h http.HandlerFunc)
go doc ./hub/api IsHTTPS              # func IsHTTPS(r *http.Request) bool
go doc ./hub/api Server.StartSession  # func (s *Server) StartSession(w http.ResponseWriter, r *http.Request, userID int64) error
go doc ./hub/api Server.Audit         # func (s *Server) Audit(r *http.Request, action, target string, detail any)
go doc ./hub/maintenance Backup       # func Backup(ctx context.Context, st *store.Store, dir string, keep int, clk clock.Clock) (BackupInfo, error)
go doc ./hub/ingest NewToken          # func NewToken(prefix string) (plain string, hash string)
go doc ./hub/auth Principal           # fields: UserID int64; Username string; Role Role; ViaToken bool; ReadOnly bool
```

Expected: 每条输出与行尾注释一致。

再确认共用的路由测试装配 `hub/hubtest`（第 1 期规格 19.3，由第 1 期计划 4 建立；本计划只使用，不创建也不修改）：

Run: `go doc ./hub/hubtest`
Expected: 输出列出常量 `Anonymous`、`ReadOnly`、`Password`、`Origin`、`RemoteAddr`、`StartMS`，函数 `New(t testing.TB, tweak ...func(*config.Config)) *Env` 和 `SpecPath() string`，类型 `Env`、`Response`。

Run: `go doc ./hub/hubtest Env && go doc ./hub/hubtest Response`
Expected: `Env` 有字段 `Server`、`Handler`、`Store`、`Clock`、`Bus`、`Secret`、`Ingest`、`Config`、`Dir` 和方法 `UserID`、`Token`、`Do`、`DoRaw`；`Response` 有字段 `Status`、`Header`、`Body` 和方法 `JSON`、`ErrorCode`。与 Task 2 列出的接口逐字一致。包不存在或缺任何一项即停止：先完成第 1 期计划 4，不要在本计划里补建。

以下几项是本计划当作事实使用的第 1 期接口和行为（第 1 期规格 19.3 / 第 1 期计划 4），不是适配点，不符即停止并先修订第 1 期代码或本计划：

1. **建立登录会话**：`func (s *api.Server) StartSession(w http.ResponseWriter, r *http.Request, userID int64) error`（第 1 期计划 4 导出）。它创建会话行、设置 `ovp_session` Cookie（`Secure` 按 `api.IsHTTPS(r)`）、写审计 `login.success`。OIDC 回调（Task 5）只调用它，不自己生成会话 ID、写 `sessions` 表或设置会话 Cookie。签名已在上面的 `go doc` 中核对。
2. **`hubtest` 的三个行为**（Task 4、5 的测试依赖它们）：
   - (a) `Do` 的 `path` 可以带查询串（如 `/api/v1/auth/oidc/callback?code=..&state=..`）：请求用 `httptest.NewRequest(method, Origin+path, ...)` 构造，契约查找只用 `req.URL.Path`。
   - (b) `Do` 能校验 body 不是 JSON 的 302 响应：`http.Redirect` 写出的 HTML 正文，在 OpenAPI 操作的 `302` 响应未声明 `content` 时不会被判为违约（`openapi3filter.ValidateResponse` 对未声明 `content` 的响应不校验正文，见 https://github.com/getkin/kin-openapi/blob/master/openapi3filter/validate_response.go ）。
   - (c) `httptest.NewRequest` 的目标是 `https://...` 时会设置 `r.TLS`（https://pkg.go.dev/net/http/httptest#NewRequest ），于是 `api.IsHTTPS(r)` 为真；`http://...`（包括 `hubtest.Origin = "http://hub.test"`）时为假。

用一个临时测试一次确认三项。创建 `hub/zzprecheck/precheck_test.go`：

```go
package zzprecheck

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

// (a) Do accepts a query string in path.
func TestDoAcceptsQueryString(t *testing.T) {
	e := hubtest.New(t)
	resp := e.Do(auth.RoleAdmin, http.MethodGet, "/api/v1/me?precheck=1", nil)
	if resp.Status != http.StatusOK {
		t.Fatalf("GET /api/v1/me?precheck=1 = %d: %s", resp.Status, resp.Body)
	}
}

// (b) The validation hubtest.Do performs accepts a 302 whose body is not JSON
// when the operation's 302 response declares no content.
func TestRedirectWithHTMLBodyValidates(t *testing.T) {
	const spec = `openapi: 3.0.3
info:
  title: precheck
  version: "1"
paths:
  /r:
    get:
      responses:
        "302":
          description: redirect
`
	d, err := openapi3.NewLoader().LoadFromData([]byte(spec))
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Validate(context.Background()); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "http://hub.test/r", nil)
	rec := httptest.NewRecorder()
	http.Redirect(rec, req, "http://hub.test/login?oidc_error=flow_expired", http.StatusFound)
	item := d.Paths.Value("/r")
	in := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{
			Request: req,
			Route:   &routers.Route{Spec: d, Path: "/r", PathItem: item, Method: http.MethodGet, Operation: item.Get},
		},
		Status:  rec.Code,
		Header:  rec.Header(),
		Options: &openapi3filter.Options{IncludeResponseStatus: true},
	}
	in.SetBodyBytes(rec.Body.Bytes())
	if err := openapi3filter.ValidateResponse(context.Background(), in); err != nil {
		t.Fatalf("302 with an HTML body fails validation: %v", err)
	}
}

// (c) httptest.NewRequest with an https target sets r.TLS, so api.IsHTTPS is true.
func TestIsHTTPSFollowsNewRequestScheme(t *testing.T) {
	if !api.IsHTTPS(httptest.NewRequest(http.MethodGet, "https://hub.test/x", nil)) {
		t.Fatal("https target: IsHTTPS = false")
	}
	if api.IsHTTPS(httptest.NewRequest(http.MethodGet, hubtest.Origin+"/x", nil)) {
		t.Fatal("hubtest.Origin target: IsHTTPS = true")
	}
}
```

Run: `grep -n "httptest.NewRequest(method, Origin+path\|findPath(d, req.URL.Path)\|openapi3filter.ValidateResponse" hub/hubtest/*.go && go test -tags nowebui ./hub/zzprecheck -v 2>&1 | grep -E "^(--- |ok|FAIL)"; rm -rf hub/zzprecheck`
Expected: `grep` 打印 3 行（`Do` 的请求构造、按 `req.URL.Path` 找契约、调用 `ValidateResponse`，说明上面 (b) 的独立测试与 `Do` 走同一条校验路径）；随后 `--- PASS: TestDoAcceptsQueryString`、`--- PASS: TestRedirectWithHTMLBodyValidates`、`--- PASS: TestIsHTTPSFollowsNewRequestScheme` 和 `ok`；临时目录已删除（`ls hub/zzprecheck` 报不存在）。任何一项失败即停止：这是第 1 期计划 4 的行为，先在那里修正，不在本计划里绕开。

3. **迁移 2、3 已存在**（第 2 期计划 1–3 先于本计划执行；迁移运行器要求序号连续）：

Run: `ls hub/store/migrations/`
Expected: 含 `0001_init.sql`、`0002_v02.sql`、`0003_v03.sql`；可能已有 `0004_v04.sql`（计划 4 已执行）；没有 `0005_*.sql` 及更大的序号。缺 `0002_v02.sql` 或 `0003_v03.sql` 即停止：先执行第 2 期计划 1–3，不要用别的序号绕开。

4. **serve 装配的字段和标记**（第 1 期约定，作为事实使用）：`hub/cmd/ovp-hub` 的 `app` 结构有字段 `a.cfg`（`*config.Config`）、`a.clk`（`clock.Clock`）、`a.log`、`a.box`（`*secret.Box`）、`a.st`（`*store.Store`）、`a.ing`（`*ingest.Hub`）、`a.bus`、`a.api`（`*api.Server`）、`a.mux` 和方法 `a.background(fn func(ctx context.Context))`；`(*app).serve` 中依次有标记注释 `// wire:api`（第 1 期计划 4 在其后创建 `a.api`）、`// wire:alert`（第 1 期计划 5 在其后创建告警引擎并 `RegisterRoutes`）、`// wire:update`。本计划的装配代码（Task 5、8、11）都插在 `// wire:update` 标记的**上一行**，即 `a.api` 与告警路由都已就绪、更新检查与 `maintenance` 之前。

Run: `grep -rn "// wire:api\|// wire:alert\|// wire:update\|// app:fields" hub/cmd/ovp-hub/ && grep -rn "^\s*\(cfg\|clk\|box\|st\|ing\|api\)\s" hub/cmd/ovp-hub/*.go | head -n 12`
Expected: 四个标记各出现一次，且在同一个文件中 `// wire:api` 行号 < `// wire:alert` < `// wire:update`；第二条命令列出 `app` 结构中 `cfg`、`clk`、`box`、`st`、`ing`、`api` 的字段声明。名字不同即停止（这是跨计划约定，不在本计划内改名）。

- [ ] **Step 0.3: 确认第 19 节之外的前提（适配点）**

第 19 节没有定死下面这些名字，本计划按「本计划的假设」编写。逐项运行命令，记录实际情况。

| 编号 | 需要的能力 | 本计划的假设 | 确认命令 | 不符时 |
|---|---|---|---|---|
| A1 | （已取消，改为事实）服务端配置结构 | 第 1 期计划 3 Task 2 的 `hub/config/config.go`：`config.Config` 有字段 `PublicURL string`、`DataDir string`、`Backup Backup`；`type Backup struct { Dir string; Interval time.Duration; Keep int }`。结构体没有 yaml 标签：配置文件被展平成点分键，由表 `var keys = []key{...}`（字段 `file, env, flag, usage string; set func(c *Config, v string) error`）逐项读入，文件中未登记的键会被拒绝 | `go doc ./hub/config Config; go doc ./hub/config Backup; grep -n '{"backup.keep", "OVP_BACKUP_KEEP", "backup-keep"' hub/config/config.go` | 不符即停止（第 1 期计划 3 的内容，不在本计划内适配） |
| A2 | 注册无需登录的路由 | 已由第 1 期规格 19.3 定死，不再是假设：`func (s *api.Server) HandlePublic(pattern string, h http.HandlerFunc)`。`Handle` 传入非法角色（包括空字符串）会 panic，不得用它注册公开路由 | Step 0.2 已核对 `Server.HandlePublic` 的签名 | 签名不符即停止（这是第 19 节的内容，不在本计划内适配） |
| A3 | （已取消，改为事实）为某个用户建立会话 | 已由第 1 期规格 19.3 定死：`func (s *api.Server) StartSession(w http.ResponseWriter, r *http.Request, userID int64) error`（见 Step 0.2 末尾第 1 项） | Step 0.2 已核对 `Server.StartSession` 的签名 | 签名不符即停止（这是第 19 节的内容，不在本计划内适配） |
| A4 | （已取消）生成密码哈希 | 不再需要：测试用 `hubtest.New` 建好的用户和 `hubtest.Password` 走密码登录，不自己生成哈希 | 无 | 无 |
| A5 | （已取消，改为事实）登录处理器 | 第 1 期计划 4：`hub/api/handlers_auth.go` 中 `s.handlePublic("POST /api/v1/auth/login", s.handleLogin)`；`(*Server).handleLogin` 调用 `s.auth.CheckLogin(r.Context(), name, req.Password, req.TOTP, ip)` 得到 `u *store.User`（角色字段 `u.Role string`），成功后调用 `s.StartSession(w, r, u.ID)`；存储为 `s.d.Store` | `grep -n 'func (s \*Server) handleLogin\|s.auth.CheckLogin(r.Context(), name, req.Password, req.TOTP, ip)\|s.StartSession(w, r, u.ID)' hub/api/handlers_auth.go; go doc ./hub/auth Service.CheckLogin` | 不符即停止（Task 6 Step 6.6 给出的是整函数替换） |
| A6 | 迁移的注册方式 | 第 1 期计划 3 的做法：`hub/store/migrate.go` 用 `//go:embed migrations/*.sql` 内嵌 `hub/store/migrations/000N_<name>.sql`，`loadMigrations()` 按文件名前缀的序号排序并要求序号恰好是 1..N，逐个在事务里执行后写 `PRAGMA user_version`。新增迁移只需要放一个 `.sql` 文件，不改 Go 代码 | `ls hub/store/migrations/; grep -n "go:embed\|user_version" hub/store/migrate.go` | 目录或内嵌方式不同：按实际形式登记 Task 1 的两条语句，其余不变 |
| A7 | OpenAPI 文件约定 | `proto/openapi.yaml` 为 OpenAPI 3.0.x；`paths` 下写完整路径（如 `/api/v1/me`）；错误结构为 `#/components/schemas/Error`；需要登录的操作带 `x-min-role`，公开操作写 `security: []`（第 1 期规格 19.3，计划 4 有测试强制） | `head -n 5 proto/openapi.yaml; grep -n "^servers:" -A3 proto/openapi.yaml; grep -n "^  /api/v1/me:" proto/openapi.yaml; grep -n "^    Error:" proto/openapi.yaml; grep -c "x-min-role:" proto/openapi.yaml` | 路径不带 `/api/v1` 前缀：本计划追加的路径同样去掉前缀，`/metrics` 需单独加 `servers` 覆盖。错误结构名不同：把本计划 YAML 中的 `#/components/schemas/Error` 全部换成实际名字 |
| A8 | （已取消，改为事实）采集端配置与主循环 | 第 1 期计划 2：`agent/config/config.go` 的 `Config`（带 yaml 标签，文件解码用 `KnownFields(true)`）、`(*Config).options() []option`（`option{env, flag, usage string; dst *string}`，环境变量与命令行参数都由它驱动）、`Load(args []string, getenv func(string) string) (*Config, error)`（只合并来源，不做校验，结尾是 `c.Hub = strings.TrimRight(c.Hub, "/")` 和 `return c, nil`）；测试辅助 `writeFile(t, content) string`、`env(map[string]string) func(string) string`。主循环：`agent/cmd/ovp-agent/run.go` 的 `serve(ctx context.Context, cfg *config.Config, clk clock.Clock, exit func(int)) int`，局部变量 `log`（`*slog.Logger`）、`fail func(error) int`、`runner`（`*collector.Runner`）、`samples`（`sampleBuf`）；每轮采集在传给 `transport.New` 的 `Collect: func(ctx context.Context) []*ovpv1.Sample { return samples.convert(runner.Collect(ctx)) }` 里发生 | `grep -n '{"OVP_PUBLIC_IP_URL", "public-ip-url"\|PublicIPURL  string\|^func Load(args \[\]string, getenv func(string) string) (\*Config, error)' agent/config/config.go; grep -n 'return samples.convert(runner.Collect(ctx))\|^func serve(ctx context.Context, cfg \*config.Config, clk clock.Clock, exit func(int)) int\|client, err = transport.New(transport.Options{' agent/cmd/ovp-agent/run.go` | 不符即停止（Task 9 给出的是确定的改动）；第 2 期计划 1–4 若已改动 `serve`，锚点行仍应存在 |
| A9 | （已取消，改为事实）serve 装配 | 已由跨计划约定定死：`hub/cmd/ovp-hub/serve.go` 的 `(*app).serve`，字段 `a.cfg`、`a.clk`、`a.box`、`a.st`、`a.ing`、`a.api`，插入点为 `// wire:update` 标记的上一行（见 Step 0.2 末尾第 4 项） | Step 0.2 第 4 项的 `grep` | 名字或标记不符即停止 |
| A10 | （已取消，改为事实）服务端环境变量加载处 | 第 1 期计划 3：`hub/config/config.go` 的 `Load(args []string, getenv func(string) string) (*Config, []string, error)` 遍历 `keys` 表，依次应用文件值、`getenv(k.env)`、命令行参数，然后检查未知文件键，最后 `if err := c.validate(); err != nil { return nil, nil, fmt.Errorf("config: %w", err) }` | `grep -n '^func Load(args \[\]string, getenv func(string) string) (\*Config, \[\]string, error)\|if err := c.validate(); err != nil' hub/config/config.go` | 不符即停止（Task 11 Step 11.2 给出的是确定的改动） |
| A11 | 未登录与权限不足的状态码 | `Handle` 对未认证请求返回 401，对角色不足返回 403 | `grep -rn "StatusUnauthorized\|StatusForbidden" hub/api/*.go \| head` | 状态码不同：改本计划测试中对应的期望值 |
| A12 | （已取消，改为事实）密码校验对非法哈希的行为 | 第 1 期计划 4 Task 3（`hub/auth/password.go`）：`auth.VerifyPassword(encoded, pw string) bool` 对任何格式不对的哈希（包括 `"!"`）返回 `false`、不 panic；`CheckLogin` 因此返回 `ErrInvalidCredentials`，登录接口回 `401 invalid_credentials` | `grep -n 'if len(parts) != 4 \|\| parts\[0\] != scheme' hub/auth/password.go` | 不符即停止 |

- [ ] **Step 0.4: 确认依赖尚未被其他计划加入或版本冲突**

Run: `grep -n "go-oidc\|golang.org/x/oauth2\|minio-go" go.mod || echo "none yet"`
Expected: `none yet`，或已存在的行（存在则后续 `go get` 步骤改为确认版本即可）。

- [ ] **Step 0.5: 记录结果**

把 A1–A12 的核对结果写入工作笔记（已改为事实的各项记「符合」）。本任务不提交。

---

### Task 1: 迁移 4（`users.oidc_subject`）与存储方法

迁移是内嵌的 SQL 文件 `hub/store/migrations/000N_<name>.sql`（第 1 期计划 3 的迁移运行器按文件名里的序号执行，序号必须从 1 起连续），迁移 4 的文件名是 `0004_v04.sql`。

**迁移 4 是共享的**：第 2 期规格第 6 节的迁移 4 包含 `dashboards`、`status_pages`、`status_incidents` 三张表（由计划 4 编写）和 `users.oidc_subject`（本计划）。两份计划谁先执行谁创建 `0004_v04.sql`，后执行的把自己的语句追加到同一个文件的末尾（不建第二个序号为 4 的文件）。迁移 2、3（`0002_v02.sql`、`0003_v03.sql`）由第 2 期计划 1–3 建立，必须在本计划之前存在（Task 0 核对）。v0.4 发布前迁移 4 可以追加；发布后不得再改。追加后，开发机上已经升到版本 4 的数据库需要删除重建。

本计划负责的迁移 4 语句（全文）：

```sql
ALTER TABLE users ADD COLUMN oidc_subject TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX users_oidc ON users(oidc_subject) WHERE oidc_subject <> '';
```

**Files:**
- Create 或 Modify: `hub/store/migrations/0004_v04.sql`（迁移 4 的文件已存在则在末尾追加，见 Step 1.4）
- Create: `hub/store/testdata/phase1_schema.sql`
- Create: `hub/store/oidc.go`
- Test: `hub/store/oidc_test.go`

**Interfaces:**
- Consumes（第 19 节）:
  - `func Open(ctx context.Context, path string, clk clock.Clock) (*Store, error)`
  - `func (s *Store) Write(ctx context.Context, fn func(tx *sql.Tx) error) error`
  - `func (s *Store) Reader() *sql.DB`
  - `var ErrNotFound = errors.New("store: not found")`
- Produces（后续任务使用，名字和类型以此为准）:

```go
type OIDCUser struct {
    ID          int64
    Username    string
    Role        string // "admin" | "operator" | "viewer"
    Disabled    bool
    Subject     string // users.oidc_subject; "" when not linked
    HasPassword bool   // false when password_hash is "!" (user created by OIDC, no usable password)
}

var ErrSubjectInUse = errors.New("store: oidc subject already linked")

func (s *Store) UserByOIDCSubject(ctx context.Context, subject string) (*OIDCUser, error) // ErrNotFound
func (s *Store) OIDCUserByID(ctx context.Context, id int64) (*OIDCUser, error)            // ErrNotFound
// CreateOIDCUser inserts a user that can only sign in through OIDC (password_hash is "!").
// When username is taken it tries username-2, username-3, ... The final name is in the result.
func (s *Store) CreateOIDCUser(ctx context.Context, username, role, subject string, nowMS int64) (*OIDCUser, error) // ErrSubjectInUse
func (s *Store) LinkOIDCSubject(ctx context.Context, userID int64, subject string) error   // ErrNotFound, ErrSubjectInUse
func (s *Store) UnlinkOIDCSubject(ctx context.Context, userID int64) error                 // ErrNotFound
// SyncOIDCRole sets the user's role. It refuses to demote the last enabled admin (changed=false, err=nil).
func (s *Store) SyncOIDCRole(ctx context.Context, userID int64, role string) (changed bool, err error)
// SettingsByPrefix returns every settings row whose key starts with prefix.
func (s *Store) SettingsByPrefix(ctx context.Context, prefix string) (map[string]string, error)
// SetSettings upserts all pairs in one transaction.
func (s *Store) SetSettings(ctx context.Context, kv map[string]string) error
// PasswordLoginRestricted reports whether password login is limited to admins
// (oidc.enabled and oidc.disable_password_login are both "true").
func (s *Store) PasswordLoginRestricted(ctx context.Context) (bool, error)
```

- [ ] **Step 1.1: 生成第 1 期表结构夹具**

如果 `hub/store/testdata/phase1_schema.sql` 已存在（其他第 2 期计划已创建），跳过本步。否则从第 1 期规格 8.3 节提取 SQL 代码块：

```bash
mkdir -p hub/store/testdata
awk '/^### 8\.3 /{s=1} s&&/^```sql/{f=1;next} f&&/^```/{exit} f' \
  docs/superpowers/specs/2026-12-10-phase-1-core-spec.md > hub/store/testdata/phase1_schema.sql
grep -c "^CREATE TABLE" hub/store/testdata/phase1_schema.sql
```

Expected: 输出 `19`（第 1 期共 19 张表）。

- [ ] **Step 1.2: 写失败的测试**

创建 `hub/store/oidc_test.go`：

```go
package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

var oidcTestStart = time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)

func openOIDCTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clock.NewFake(oidcTestStart))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func insertLocalUser(t *testing.T, st *Store, username, role string) int64 {
	t.Helper()
	var id int64
	err := st.Write(context.Background(), func(tx *sql.Tx) error {
		res, err := tx.Exec(`INSERT INTO users(username, password_hash, role, created_at) VALUES(?, 'x', ?, 1)`, username, role)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		t.Fatalf("insert user %s: %v", username, err)
	}
	return id
}

// A phase-1 database with data must survive the upgrade and gain the new column and index.
func TestMigration4_OIDCSubject(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ovp.db")
	schema, err := os.ReadFile(filepath.Join("testdata", "phase1_schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		string(schema),
		`INSERT INTO users(id, username, password_hash, role, created_at) VALUES (1,'root','x','admin',1), (2,'bob','x','viewer',2)`,
		`INSERT INTO settings(key, value) VALUES ('update.latest','0.1.0')`,
		`PRAGMA user_version = 1`,
	} {
		if _, err := raw.Exec(q); err != nil {
			t.Fatalf("prepare phase-1 db: %v", err)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	st, err := Open(ctx, path, clock.NewFake(oidcTestStart))
	if err != nil {
		t.Fatalf("Open (upgrade): %v", err)
	}
	defer st.Close()

	var n int
	if err := st.Reader().QueryRow(`SELECT COUNT(*) FROM users WHERE oidc_subject = ''`).Scan(&n); err != nil {
		t.Fatalf("oidc_subject column missing: %v", err)
	}
	if n != 2 {
		t.Fatalf("users after upgrade = %d, want 2", n)
	}
	var v string
	if err := st.Reader().QueryRow(`SELECT value FROM settings WHERE key = 'update.latest'`).Scan(&v); err != nil || v != "0.1.0" {
		t.Fatalf("settings row lost: %q, %v", v, err)
	}
	set := func(id int64, sub string) error {
		return st.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.Exec(`UPDATE users SET oidc_subject = ? WHERE id = ?`, sub, id)
			return err
		})
	}
	if err := set(1, "sub-1"); err != nil {
		t.Fatalf("first subject: %v", err)
	}
	if err := set(2, "sub-1"); err == nil {
		t.Fatal("duplicate non-empty oidc_subject was accepted; unique index users_oidc is missing")
	}
}

func TestOIDCUserLifecycle(t *testing.T) {
	ctx := context.Background()
	st := openOIDCTestStore(t)
	now := oidcTestStart.UnixMilli()

	if _, err := st.UserByOIDCSubject(ctx, "sub-a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown subject: err = %v, want ErrNotFound", err)
	}

	u, err := st.CreateOIDCUser(ctx, "alice", "viewer", "sub-a", now)
	if err != nil {
		t.Fatalf("CreateOIDCUser: %v", err)
	}
	if u.Username != "alice" || u.Role != "viewer" || u.Subject != "sub-a" || u.ID == 0 || u.Disabled {
		t.Fatalf("created user = %+v", u)
	}
	var hash string
	var created int64
	if err := st.Reader().QueryRow(`SELECT password_hash, created_at FROM users WHERE id = ?`, u.ID).Scan(&hash, &created); err != nil {
		t.Fatal(err)
	}
	if hash != "!" || created != now {
		t.Fatalf("password_hash = %q, created_at = %d", hash, created)
	}

	got, err := st.UserByOIDCSubject(ctx, "sub-a")
	if err != nil || got.ID != u.ID {
		t.Fatalf("UserByOIDCSubject = %+v, %v", got, err)
	}
	byID, err := st.OIDCUserByID(ctx, u.ID)
	if err != nil || byID.Subject != "sub-a" || byID.HasPassword {
		t.Fatalf("OIDCUserByID = %+v, %v", byID, err)
	}
	local, err := st.OIDCUserByID(ctx, insertLocalUser(t, st, "local", "viewer"))
	if err != nil || !local.HasPassword || local.Subject != "" {
		t.Fatalf("local user = %+v, %v", local, err)
	}

	// Same username, different subject: gets a numeric suffix.
	u2, err := st.CreateOIDCUser(ctx, "alice", "operator", "sub-b", now)
	if err != nil || u2.Username != "alice-2" {
		t.Fatalf("second alice = %+v, %v", u2, err)
	}
	// Same subject again: refused.
	if _, err := st.CreateOIDCUser(ctx, "carol", "viewer", "sub-a", now); !errors.Is(err, ErrSubjectInUse) {
		t.Fatalf("duplicate subject: err = %v, want ErrSubjectInUse", err)
	}
	if _, err := st.CreateOIDCUser(ctx, "dave", "viewer", "", now); err == nil {
		t.Fatal("empty subject accepted")
	}
}

func TestLinkAndUnlinkOIDCSubject(t *testing.T) {
	ctx := context.Background()
	st := openOIDCTestStore(t)
	a := insertLocalUser(t, st, "a", "viewer")
	b := insertLocalUser(t, st, "b", "viewer")

	if err := st.LinkOIDCSubject(ctx, a, "sub-1"); err != nil {
		t.Fatalf("link: %v", err)
	}
	if err := st.LinkOIDCSubject(ctx, a, "sub-1"); err != nil {
		t.Fatalf("re-link same subject to same user: %v", err)
	}
	if err := st.LinkOIDCSubject(ctx, b, "sub-1"); !errors.Is(err, ErrSubjectInUse) {
		t.Fatalf("link taken subject: err = %v, want ErrSubjectInUse", err)
	}
	if err := st.LinkOIDCSubject(ctx, 9999, "sub-2"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("link missing user: err = %v, want ErrNotFound", err)
	}
	if err := st.UnlinkOIDCSubject(ctx, a); err != nil {
		t.Fatalf("unlink: %v", err)
	}
	if _, err := st.UserByOIDCSubject(ctx, "sub-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after unlink: err = %v, want ErrNotFound", err)
	}
	if err := st.UnlinkOIDCSubject(ctx, 9999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unlink missing user: err = %v, want ErrNotFound", err)
	}
}

func TestSyncOIDCRole_KeepsLastAdmin(t *testing.T) {
	ctx := context.Background()
	st := openOIDCTestStore(t)
	admin := insertLocalUser(t, st, "root", "admin")
	viewer := insertLocalUser(t, st, "v", "viewer")

	changed, err := st.SyncOIDCRole(ctx, admin, "viewer")
	if err != nil || changed {
		t.Fatalf("demoting the only admin: changed=%v err=%v, want false nil", changed, err)
	}
	changed, err = st.SyncOIDCRole(ctx, viewer, "admin")
	if err != nil || !changed {
		t.Fatalf("promote: changed=%v err=%v", changed, err)
	}
	changed, err = st.SyncOIDCRole(ctx, admin, "operator")
	if err != nil || !changed {
		t.Fatalf("demote with a second admin present: changed=%v err=%v", changed, err)
	}
	changed, err = st.SyncOIDCRole(ctx, admin, "operator")
	if err != nil || changed {
		t.Fatalf("no-op sync: changed=%v err=%v", changed, err)
	}
	u, _ := st.OIDCUserByID(ctx, admin)
	if u.Role != "operator" {
		t.Fatalf("role = %q", u.Role)
	}
}

func TestSettingsBulkAndPasswordPolicy(t *testing.T) {
	ctx := context.Background()
	st := openOIDCTestStore(t)

	if err := st.SetSettings(ctx, map[string]string{"oidc.issuer": "https://a", "oidc.enabled": "false", "other.key": "1"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSettings(ctx, map[string]string{"oidc.issuer": "https://b"}); err != nil {
		t.Fatal(err)
	}
	kv, err := st.SettingsByPrefix(ctx, "oidc.")
	if err != nil {
		t.Fatal(err)
	}
	if len(kv) != 2 || kv["oidc.issuer"] != "https://b" || kv["oidc.enabled"] != "false" {
		t.Fatalf("SettingsByPrefix = %v", kv)
	}

	cases := []struct {
		enabled, disable string
		want             bool
	}{
		{"false", "false", false},
		{"true", "false", false},
		{"false", "true", false}, // without OIDC nobody could sign in, so the flag is ignored
		{"true", "true", true},
	}
	for _, c := range cases {
		if err := st.SetSettings(ctx, map[string]string{"oidc.enabled": c.enabled, "oidc.disable_password_login": c.disable}); err != nil {
			t.Fatal(err)
		}
		got, err := st.PasswordLoginRestricted(ctx)
		if err != nil || got != c.want {
			t.Fatalf("enabled=%s disable=%s: got %v, %v; want %v", c.enabled, c.disable, got, err, c.want)
		}
	}
}
```

- [ ] **Step 1.3: 运行测试确认失败**

Run: `go test ./hub/store -run 'TestMigration4_OIDCSubject|TestOIDCUserLifecycle|TestLinkAndUnlinkOIDCSubject|TestSyncOIDCRole_KeepsLastAdmin|TestSettingsBulkAndPasswordPolicy' 2>&1 | head -n 12`
Expected: 编译失败，含 `undefined: ErrSubjectInUse` 和 `st.CreateOIDCUser undefined`。

- [ ] **Step 1.4: 写入迁移 4**

Run: `ls hub/store/migrations/`

Task 0 已确认 `0002_v02.sql`、`0003_v03.sql` 都在。按看到的文件分两种情况：

- 已有 `0004_v04.sql`（计划 4 已执行）：把本任务开头的两条语句追加到该文件末尾，前面加一行注释 `-- users.oidc_subject (phase-2 plan 5)`。
- 没有 `0004_v04.sql`：创建 `hub/store/migrations/0004_v04.sql`，内容是下面的注释行加两条语句；计划 4 之后执行时会把它的三张表追加到同一个文件。

不得使用 4 以外的序号，也不得建第二个序号为 4 的文件。本任务的测试不断言版本号，只断言列和索引。

新建文件时的全文：

```sql
-- users.oidc_subject (phase-2 plan 5)
ALTER TABLE users ADD COLUMN oidc_subject TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX users_oidc ON users(oidc_subject) WHERE oidc_subject <> '';
```

不需要改任何 Go 代码：`migrate.go` 的 `//go:embed migrations/*.sql` 会带上新文件。

语句必须逐字使用：

```sql
ALTER TABLE users ADD COLUMN oidc_subject TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX users_oidc ON users(oidc_subject) WHERE oidc_subject <> '';
```

- [ ] **Step 1.5: 写实现**

创建 `hub/store/oidc.go`：

```go
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// OIDCUser is the subset of a users row the OIDC sign-in flow needs.
type OIDCUser struct {
	ID          int64
	Username    string
	Role        string
	Disabled    bool
	Subject     string
	HasPassword bool // false when password_hash is "!"
}

// ErrSubjectInUse is returned when an OIDC subject is already linked to another user.
var ErrSubjectInUse = errors.New("store: oidc subject already linked")

const oidcUserCols = `id, username, role, disabled, oidc_subject, password_hash <> '!'`

func scanOIDCUser(row *sql.Row) (*OIDCUser, error) {
	var u OIDCUser
	var disabled, hasPassword int
	err := row.Scan(&u.ID, &u.Username, &u.Role, &disabled, &u.Subject, &hasPassword)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	u.Disabled = disabled != 0
	u.HasPassword = hasPassword != 0
	return &u, nil
}

// UserByOIDCSubject finds the user linked to an OIDC subject.
func (s *Store) UserByOIDCSubject(ctx context.Context, subject string) (*OIDCUser, error) {
	if subject == "" {
		return nil, ErrNotFound
	}
	return scanOIDCUser(s.Reader().QueryRowContext(ctx,
		`SELECT `+oidcUserCols+` FROM users WHERE oidc_subject = ?`, subject))
}

// OIDCUserByID loads a user by id.
func (s *Store) OIDCUserByID(ctx context.Context, id int64) (*OIDCUser, error) {
	return scanOIDCUser(s.Reader().QueryRowContext(ctx,
		`SELECT `+oidcUserCols+` FROM users WHERE id = ?`, id))
}

// CreateOIDCUser inserts a user that can only sign in through OIDC: password_hash is "!",
// which no password matches. When username is taken it tries username-2, username-3, ...
func (s *Store) CreateOIDCUser(ctx context.Context, username, role, subject string, nowMS int64) (*OIDCUser, error) {
	if subject == "" {
		return nil, errors.New("store: empty oidc subject")
	}
	u := &OIDCUser{Role: role, Subject: subject}
	err := s.Write(ctx, func(tx *sql.Tx) error {
		var other int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM users WHERE oidc_subject = ?`, subject).Scan(&other)
		if err == nil {
			return ErrSubjectInUse
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		name := username
		for i := 2; ; i++ {
			var one int
			err := tx.QueryRowContext(ctx, `SELECT 1 FROM users WHERE username = ?`, name).Scan(&one)
			if errors.Is(err, sql.ErrNoRows) {
				break
			}
			if err != nil {
				return err
			}
			if i > 100 {
				return fmt.Errorf("store: no free username for %q", username)
			}
			name = fmt.Sprintf("%s-%d", username, i)
		}
		res, err := tx.ExecContext(ctx,
			`INSERT INTO users(username, password_hash, role, oidc_subject, created_at) VALUES(?, '!', ?, ?, ?)`,
			name, role, subject, nowMS)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		u.ID, u.Username = id, name
		return nil
	})
	if err != nil {
		return nil, err
	}
	return u, nil
}

// LinkOIDCSubject attaches an OIDC subject to an existing user.
func (s *Store) LinkOIDCSubject(ctx context.Context, userID int64, subject string) error {
	if subject == "" {
		return errors.New("store: empty oidc subject")
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		var other int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM users WHERE oidc_subject = ?`, subject).Scan(&other)
		switch {
		case err == nil && other != userID:
			return ErrSubjectInUse
		case err != nil && !errors.Is(err, sql.ErrNoRows):
			return err
		}
		res, err := tx.ExecContext(ctx, `UPDATE users SET oidc_subject = ? WHERE id = ?`, subject, userID)
		if err != nil {
			return err
		}
		return requireOneRow(res)
	})
}

// UnlinkOIDCSubject clears the OIDC subject of a user.
func (s *Store) UnlinkOIDCSubject(ctx context.Context, userID int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE users SET oidc_subject = '' WHERE id = ?`, userID)
		if err != nil {
			return err
		}
		return requireOneRow(res)
	})
}

func requireOneRow(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// SyncOIDCRole sets the user's role. It refuses to demote the last enabled admin,
// so a wrong role mapping at the identity provider cannot lock everyone out.
func (s *Store) SyncOIDCRole(ctx context.Context, userID int64, role string) (bool, error) {
	changed := false
	err := s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			UPDATE users SET role = ?
			WHERE id = ? AND role <> ?
			  AND NOT (role = 'admin'
			           AND (SELECT COUNT(*) FROM users WHERE role = 'admin' AND disabled = 0) <= 1)`,
			role, userID, role)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		changed = n > 0
		return err
	})
	return changed, err
}

// SettingsByPrefix returns every settings row whose key starts with prefix.
func (s *Store) SettingsByPrefix(ctx context.Context, prefix string) (map[string]string, error) {
	rows, err := s.Reader().QueryContext(ctx,
		`SELECT key, value FROM settings WHERE substr(key, 1, length(?)) = ?`, prefix, prefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// SetSettings upserts all pairs in one transaction.
func (s *Store) SetSettings(ctx context.Context, kv map[string]string) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		for k, v := range kv {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO settings(key, value) VALUES(?, ?)
				 ON CONFLICT(key) DO UPDATE SET value = excluded.value`, k, v); err != nil {
				return err
			}
		}
		return nil
	})
}

// PasswordLoginRestricted reports whether password login is limited to admins.
// The flag only takes effect while OIDC itself is enabled.
func (s *Store) PasswordLoginRestricted(ctx context.Context) (bool, error) {
	kv, err := s.SettingsByPrefix(ctx, "oidc.")
	if err != nil {
		return false, err
	}
	return kv["oidc.enabled"] == "true" && kv["oidc.disable_password_login"] == "true", nil
}
```

- [ ] **Step 1.6: 运行测试确认通过**

Run: `go test ./hub/store -run 'TestMigration4_OIDCSubject|TestOIDCUserLifecycle|TestLinkAndUnlinkOIDCSubject|TestSyncOIDCRole_KeepsLastAdmin|TestSettingsBulkAndPasswordPolicy' -v 2>&1 | tail -n 8`
Expected: 5 个测试均 `--- PASS`，末行 `ok  	github.com/tsix2019/omniviewplus/hub/store`。

Run: `go test ./hub/store`
Expected: `ok`（第 1 期的存储测试不受影响）。

- [ ] **Step 1.7: 提交**

```bash
git add hub/store/oidc.go hub/store/oidc_test.go hub/store/testdata/phase1_schema.sql hub/store/migrations
git commit -m "feat(store): add users.oidc_subject migration and OIDC user accessors"
```

---

### Task 2: （已取消）测试装配由第 1 期计划 4 提供

本任务原先在本计划内建立 `hub/hubtest`。按第 1 期规格 19.3，`hub/hubtest` 是所有计划共用的唯一路由测试装配包，由第 1 期计划 4 建立；任何计划不得另建同类装配包，也不得在该包里增加或重复定义符号。因此**本任务没有步骤，不创建、不修改任何文件，也不提交**。任务编号保留，Task 3–12 的编号不变。

**Files:**
- 无。

**Interfaces:**
- Consumes（第 1 期规格 19.3，计划 4 提供；Task 0 的 Step 0.2 已用 `go doc ./hub/hubtest` 核对）:

```go
package hubtest

const (
    Anonymous auth.Role = ""         // no credentials
    ReadOnly  auth.Role = "readonly" // the read-scope token (it belongs to the admin user)

    Password         = "correct-horse-battery" // password of every user New creates
    Origin           = "http://hub.test"       // scheme and host of every request
    RemoteAddr       = "192.0.2.1:40000"
    StartMS    int64 = 1_790_000_000_000       // where the fake clock starts (Unix ms)
)

type Env struct {
    Server  *api.Server  // register more routes on it before sending requests
    Handler http.Handler // Server.Handler()
    Store   *store.Store
    Clock   *clock.Fake
    Bus     *stream.Bus
    Secret  *secret.Box
    Ingest  *ingest.Hub  // real, no agents connected: every device is offline
    Config  *config.Config
    Dir     string       // temporary data directory
}

type Response struct {
    Status int
    Header http.Header
    Body   []byte
}

func New(t testing.TB, tweak ...func(*config.Config)) *Env
func (e *Env) UserID(role auth.Role) int64
func (e *Env) Token(role auth.Role) string
func (e *Env) Do(role auth.Role, method, path string, body any) *Response    // validated against proto/openapi.yaml
func (e *Env) DoRaw(role auth.Role, method, path string, body any) *Response // not validated
func (r *Response) JSON(v any)
func (r *Response) ErrorCode() string
func SpecPath() string
```

- Produces: 无。

本计划的测试按下面的约定使用它（Task 3、5、6、8、11）：

- `hubtest.New(t)` 建出三个以角色命名的用户 `admin`（ID 为 1）、`operator`、`viewer`，密码都是 `hubtest.Password`，各有一个 write 范围的 API 令牌；另有一个属于 `admin` 的 read 范围令牌，用角色 `hubtest.ReadOnly` 取用。测试不再自己往 `users`、`api_tokens` 插行。需要 `public_url` 的测试用 `hubtest.New(t, func(c *config.Config) { c.PublicURL = hubtest.Origin })`。
- `e.Do(role, method, path, body)` 用该角色的令牌以 `Authorization: Bearer` 认证（`hubtest.Anonymous` 不带凭据），并校验路径、方法、状态码、响应体是否符合 `proto/openapi.yaml`，不符合时 `t.Errorf`。所以**每个任务先把路径追加进 `openapi.yaml`，再写基于 `Do` 的测试**（各任务的 OpenAPI 步骤都排在写测试的步骤之前）。
- `Do` 不带 Cookie。依赖 Cookie 的请求（OIDC 流程 Cookie、浏览器会话）由使用方包自己的 `_test.go` 里的辅助函数经 `e.Handler` 发出；浏览器会话用 `POST /api/v1/auth/login` 加 `hubtest.Password` 登录取得。这些辅助函数（`browse`、`sessionOf`、测试内的 OIDC 提供方 `testIDP` 等）都定义在 `hub/sso` 的测试文件里，见 Task 3 和 Task 5。
- 假时钟从 `hubtest.StartMS` 起步，经 `e.Clock` 推进。

---

### Task 3: `hub/sso` 骨架、OIDC 设置、`providers` 与 `system/oidc` 接口

包名用 `sso` 而不是 `oidc`，避免与 `github.com/coreos/go-oidc/v3/oidc` 的包名冲突。

设置存 `settings` 表，键与第 2 期规格 8.4 一致：

| 键 | 值的形式 | 默认 |
|---|---|---|
| `oidc.enabled` | `true` / `false` | `false` |
| `oidc.issuer` | 字符串 | 空 |
| `oidc.client_id` | 字符串 | 空 |
| `oidc.client_secret` | `base64.StdEncoding(Box.Seal(明文))`；空串表示未设置 | 空 |
| `oidc.scopes` | 空格分隔 | `openid profile email` |
| `oidc.button_label` | 字符串 | 空 |
| `oidc.auto_create` | `true` / `false` | `false` |
| `oidc.default_role` | `viewer` / `operator` / `admin` | `viewer` |
| `oidc.role_claim` | 字符串，可空 | 空 |
| `oidc.role_map` | JSON 对象：声明值 → 角色 | `{}` |
| `oidc.disable_password_login` | `true` / `false` | `false` |

校验规则（`PUT` 时）：

- `scopes` 为空取默认；必须包含 `openid`。
- `default_role` 为空取 `viewer`；必须是三种角色之一。`role_map` 最多 50 项，键非空且不超过 128 字符，值必须是三种角色之一。
- `button_label` 不超过 64 个字符；`role_claim` 不超过 128 字符。
- `enabled=true` 时：服务端必须已配置 `public_url`（否则 `400 public_url_required`）；`issuer` 必须是带主机的 `http(s)` 地址；`client_id`、`client_secret` 非空。
- `disable_password_login=true` 要求 `enabled=true`。
- 其余校验失败一律 `400 bad_request`（第 1 期规格 19.3）。
- `client_secret` 提交 `********` 表示不修改；提交空串表示清除。

**Files:**
- Modify: `go.mod`、`go.sum`
- Create: `hub/sso/service.go`
- Create: `hub/sso/settings.go`
- Create: `hub/sso/handlers_settings.go`
- Test: `hub/sso/fixture_test.go`、`hub/sso/settings_test.go`
- Modify: `proto/openapi.yaml`

**Interfaces:**
- Consumes（第 19 节）:
  - `func (s *api.Server) Handle(pattern string, min auth.Role, h api.HandlerFunc)`；`type HandlerFunc func(w http.ResponseWriter, r *http.Request) error`
  - `func (s *api.Server) HandlePublic(pattern string, h http.HandlerFunc)`（19.3；公开路由只能用它注册）
  - `func api.WriteJSON(w http.ResponseWriter, status int, v any)`；`func api.Error(status int, code, message string) error`；`func api.DecodeJSON(r *http.Request, v any) error`
  - `func (s *api.Server) Audit(r *http.Request, action, target string, detail any)`
  - `auth.RoleAdmin`
  - `func (b *secret.Box) Seal(plaintext []byte) ([]byte, error)`；`func (b *secret.Box) Unseal(sealed []byte) ([]byte, error)`
- Consumes（Task 1）: `(*store.Store).SettingsByPrefix(ctx, prefix) (map[string]string, error)`、`(*store.Store).SetSettings(ctx, kv) error`
- Consumes（第 1 期计划 4，规格 19.3；接口全文见 Task 2）: `hubtest.New`、`(*hubtest.Env).Do`、`(*hubtest.Env).Handler/Store/Secret/Clock/Server`、`(*hubtest.Response).JSON/ErrorCode`、`hubtest.Anonymous`、`hubtest.ReadOnly`、`hubtest.Password`、`hubtest.Origin`、`hubtest.RemoteAddr`
- Consumes（第 1 期规格 19.3，Task 5 的回调使用）: `func (s *api.Server) StartSession(w http.ResponseWriter, r *http.Request, userID int64) error`——建会话行、设 `ovp_session` Cookie（`Secure` 按 `api.IsHTTPS`）、写审计 `login.success`。本包不自建会话或会话 Cookie；`Options.StartSession` 为 nil 时默认就调用它。
- Produces:

```go
package sso

const Mask = "********"

type Settings struct {
    Enabled              bool              `json:"enabled"`
    Issuer               string            `json:"issuer"`
    ClientID             string            `json:"client_id"`
    ClientSecret         string            `json:"client_secret"` // plaintext in memory, masked in API responses
    Scopes               string            `json:"scopes"`
    ButtonLabel          string            `json:"button_label"`
    AutoCreate           bool              `json:"auto_create"`
    DefaultRole          string            `json:"default_role"`
    RoleClaim            string            `json:"role_claim"`
    RoleMap              map[string]string `json:"role_map"`
    DisablePasswordLogin bool              `json:"disable_password_login"`
}

type ValidationError struct{ Code, Message string } // implements error

type SessionStarter func(w http.ResponseWriter, r *http.Request, userID int64) error

type Options struct {
    Store        *store.Store
    Secret       *secret.Box
    Clock        clock.Clock
    PublicURL    string         // config public_url; "" means not configured
    HTTPClient   *http.Client   // used to reach the identity provider; nil means a client with a 10 s timeout
    StartSession SessionStarter // nil means (*api.Server).StartSession of the server passed to RegisterRoutes
}

type Service struct { /* fields listed in service.go below; later tasks add methods, not fields */ }

func New(o Options) *Service
func (s *Service) RegisterRoutes(srv *api.Server)
func (s *Service) Load(ctx context.Context) (Settings, error)   // decrypted client secret
func (s *Service) Save(ctx context.Context, in Settings) error  // validates; returns *ValidationError on bad input
// unexported helpers later tasks call:
//   s.opt            Options (PublicURL has no trailing slash)
//   s.srv            *api.Server (set by RegisterRoutes)
//   s.gen            atomic.Uint64, incremented by every successful Save
//   s.provMu, s.prov, s.provIssuer, s.provGen   provider cache slots, used by Task 5
//   s.redirectURL()  "<public_url>/api/v1/auth/oidc/callback", or "" when public_url is empty
//   roleRank         map[string]int{"viewer": 1, "operator": 2, "admin": 3}
//   httpError        struct{ Status int; Code, Message string }, implements error; the only
//                    error type a public handler may return with a status other than 500
//   errDisabled      *httpError: 404 oidc_disabled
//   s.public(h)      wraps an error-returning handler as the http.HandlerFunc HandlePublic takes
//   writeError(w, status, code, message)   writes {"error": {"code", "message"}}
```

测试辅助（`hub/sso/fixture_test.go`，Task 5、6 继续使用）：

```go
func newFixture(t *testing.T, publicURL string, mut func(*Options)) (*hubtest.Env, *Service)
func browserRequest(t *testing.T, method, path string, body any, cookies ...*http.Cookie) *http.Request
func browse(t *testing.T, e *hubtest.Env, method, path string, body any, cookies ...*http.Cookie) *httptest.ResponseRecorder
func findCookie(h http.Header, name string) *http.Cookie
func sessionCookie(h http.Header) *http.Cookie
func passwordLogin(e *hubtest.Env, username, password string) *hubtest.Response
func sessionOf(t *testing.T, e *hubtest.Env, role auth.Role) *http.Cookie
func errorCode(rec *httptest.ResponseRecorder) string
func decodeBody[T any](t *testing.T, body []byte) T
func validSettings() Settings
```

- [ ] **Step 3.1: 加入依赖**

Run: `go get github.com/coreos/go-oidc/v3@latest golang.org/x/oauth2@latest`
Expected: 输出含 `go: added github.com/coreos/go-oidc/v3 v3.`、`golang.org/x/oauth2`（以及传递依赖 `github.com/go-jose/go-jose/v4`）。

- [ ] **Step 3.2: 追加 OpenAPI 描述**

`hubtest` 的 `Do` 按 `proto/openapi.yaml` 校验每个响应，所以路径描述先于测试写入。

在 `proto/openapi.yaml` 的 `paths:` 下追加（与现有路径同级缩进）：

```yaml
  /api/v1/auth/providers:
    get:
      operationId: getAuthProviders
      tags: [auth]
      summary: Sign-in methods the login page should offer
      security: []
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/AuthProviders"
        default:
          description: Error
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Error"
  /api/v1/system/oidc:
    get:
      operationId: getOIDCSettings
      tags: [system]
      summary: Read the OIDC settings (admin). The client secret is masked.
      x-min-role: admin
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/OIDCSettings"
        default:
          description: Error
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Error"
    put:
      operationId: putOIDCSettings
      tags: [system]
      summary: Replace the OIDC settings (admin)
      x-min-role: admin
      description: >-
        Send every field. client_secret "********" keeps the stored secret, "" clears it.
        Errors: 400 bad_request (validation), 400 public_url_required (enabling
        without public_url configured on the hub).
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/OIDCSettingsUpdate"
      responses:
        "200":
          description: The stored settings
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/OIDCSettings"
        default:
          description: Error
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Error"
```

在 `components.schemas` 下追加：

```yaml
    AuthProviders:
      type: object
      additionalProperties: false
      required: [password, password_admin_only, oidc]
      properties:
        password:
          type: boolean
          description: Always true; the password form is always available to admins.
        password_admin_only:
          type: boolean
          description: True when password login is restricted to admins (OIDC enabled and disable_password_login set).
        oidc:
          type: object
          additionalProperties: false
          required: [enabled, label]
          properties:
            enabled:
              type: boolean
            label:
              type: string
              description: Button text chosen by the admin; empty means use the default translation.
    OIDCRole:
      type: string
      enum: [viewer, operator, admin]
    OIDCSettingsUpdate:
      type: object
      additionalProperties: false
      required:
        - enabled
        - issuer
        - client_id
        - client_secret
        - scopes
        - button_label
        - auto_create
        - default_role
        - role_claim
        - role_map
        - disable_password_login
      properties:
        enabled:
          type: boolean
        issuer:
          type: string
          description: Issuer URL exactly as the provider publishes it (http or https).
        client_id:
          type: string
        client_secret:
          type: string
          description: Plain secret, "********" to keep the stored one, or "" to clear it.
        scopes:
          type: string
          description: Space separated; must include openid. Empty means "openid profile email".
        button_label:
          type: string
          maxLength: 64
        auto_create:
          type: boolean
          description: Create a user on first sign-in when no user is linked to the subject.
        default_role:
          type: string
          description: Role for auto-created users when no role_map entry matches. Empty means viewer.
        role_claim:
          type: string
          maxLength: 128
          description: ID token claim holding a string or an array of strings; a dotted path such as realm_access.roles is allowed. Empty disables role mapping.
        role_map:
          type: object
          description: Claim value to role. At most 50 entries.
          additionalProperties:
            $ref: "#/components/schemas/OIDCRole"
        disable_password_login:
          type: boolean
          description: When true, only admins may still sign in with a password. Requires enabled.
    OIDCSettings:
      type: object
      additionalProperties: false
      required:
        - enabled
        - issuer
        - client_id
        - client_secret
        - scopes
        - button_label
        - auto_create
        - default_role
        - role_claim
        - role_map
        - disable_password_login
        - redirect_url
      properties:
        enabled:
          type: boolean
        issuer:
          type: string
        client_id:
          type: string
        client_secret:
          type: string
          description: '"********" when a secret is stored, "" otherwise.'
        scopes:
          type: string
        button_label:
          type: string
        auto_create:
          type: boolean
        default_role:
          $ref: "#/components/schemas/OIDCRole"
        role_claim:
          type: string
        role_map:
          type: object
          additionalProperties:
            $ref: "#/components/schemas/OIDCRole"
        disable_password_login:
          type: boolean
        redirect_url:
          type: string
          description: Callback URL to register at the provider; "" when public_url is not configured.
```

- [ ] **Step 3.3: 写测试夹具与失败的测试**

夹具建在第 1 期计划 4 的 `hub/hubtest` 之上（Task 2 列出了它的接口）。`hubtest` 没有的辅助函数都放在本包的 `fixture_test.go` 里，Task 5、6 继续使用：

| 辅助函数 | 用途 |
|---|---|
| `newFixture(t, publicURL, mut)` | `hubtest.New` 加上注册好的 sso 路由；`publicURL` 同时写进 `config.Config.PublicURL` 和 `Options.PublicURL` |
| `browserRequest` / `browse` | 像浏览器一样发请求：不带 `Authorization`，可带 Cookie，带 `Origin`，非 GET 请求带 JSON 内容类型（第 1 期对 Cookie 会话的 CSRF 要求）。`hubtest` 的 `Do` 只会用令牌认证，凡是依赖 Cookie 的请求都走这里 |
| `findCookie` / `sessionCookie` | 从响应头里取 Cookie；参数是 `http.Header`，`Do` 的 `Response.Header` 和 `browse` 的 `rec.Header()` 都能用 |
| `passwordLogin` / `sessionOf` | 用 `POST /api/v1/auth/login` 和 `hubtest.Password` 登录，取得浏览器会话 Cookie |
| `errorCode` / `decodeBody` | 读 `browse` 得到的响应体（`Do` 的响应用 `Response.ErrorCode()`、`Response.JSON()`） |

创建 `hub/sso/fixture_test.go`：

```go
package sso

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

// newFixture builds a hubtest hub whose public_url is publicURL and registers
// the sso routes on it. mut may adjust Options before New.
func newFixture(t *testing.T, publicURL string, mut func(*Options)) (*hubtest.Env, *Service) {
	t.Helper()
	e := hubtest.New(t, func(c *config.Config) { c.PublicURL = publicURL })
	o := Options{Store: e.Store, Secret: e.Secret, Clock: e.Clock, PublicURL: publicURL}
	if mut != nil {
		mut(&o)
	}
	svc := New(o)
	svc.RegisterRoutes(e.Server)
	return e, svc
}

// browserRequest builds a request the way a browser sends it: no
// Authorization header, the given cookies, an Origin header and, for
// state-changing methods, a JSON content type (the phase-1 CSRF rule for
// cookie sessions). A non-nil body is sent as JSON. Nil cookies are skipped.
func browserRequest(t *testing.T, method, path string, body any, cookies ...*http.Cookie) *http.Request {
	t.Helper()
	raw := ""
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		raw = string(b)
	}
	req := httptest.NewRequest(method, hubtest.Origin+path, strings.NewReader(raw))
	req.RemoteAddr = hubtest.RemoteAddr
	req.Header.Set("Origin", hubtest.Origin)
	if method != http.MethodGet && method != http.MethodHead {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		if c != nil {
			req.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
		}
	}
	return req
}

// browse sends a browser-style request through the hub's handler chain.
// hubtest's Do always authenticates with a bearer token and never sends
// cookies, so everything that depends on a cookie (the OIDC flow cookie, a
// browser session) goes through here. The response is not checked against
// openapi.yaml; use Do for that wherever a token or no credentials will do.
func browse(t *testing.T, e *hubtest.Env, method, path string, body any, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	e.Handler.ServeHTTP(rec, browserRequest(t, method, path, body, cookies...))
	return rec
}

// findCookie returns the cookie a response set, or nil. It takes the header
// so that it works for both hubtest.Response and httptest.ResponseRecorder.
func findCookie(h http.Header, name string) *http.Cookie {
	for _, c := range (&http.Response{Header: h}).Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// sessionCookie returns the ovp_session cookie a response set, or nil when
// there is none or it is being cleared.
func sessionCookie(h http.Header) *http.Cookie {
	c := findCookie(h, "ovp_session")
	if c == nil || c.Value == "" || c.MaxAge < 0 {
		return nil
	}
	return c
}

// passwordLogin posts the password form. Do sends it without credentials and
// checks the answer against openapi.yaml; a session cookie, if one was
// issued, is in the response headers.
func passwordLogin(e *hubtest.Env, username, password string) *hubtest.Response {
	return e.Do(hubtest.Anonymous, http.MethodPost, "/api/v1/auth/login",
		map[string]string{"username": username, "password": password})
}

// sessionOf signs in one of the three hubtest users (named after their role)
// with hubtest.Password and returns the browser session cookie.
func sessionOf(t *testing.T, e *hubtest.Env, role auth.Role) *http.Cookie {
	t.Helper()
	resp := passwordLogin(e, string(role), hubtest.Password)
	c := sessionCookie(resp.Header)
	if c == nil {
		t.Fatalf("password login of %s = %d %s", role, resp.Status, resp.Body)
	}
	return c
}

// errorCode returns error.code from a JSON error body, or "".
func errorCode(rec *httptest.ResponseRecorder) string {
	var v struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &v)
	return v.Error.Code
}

func decodeBody[T any](t *testing.T, body []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	return v
}

func validSettings() Settings {
	return Settings{
		Enabled:      true,
		Issuer:       "https://idp.example.com",
		ClientID:     "ovp",
		ClientSecret: "s3cr3t-value",
		Scopes:       "openid profile email",
		ButtonLabel:  "Company SSO",
		DefaultRole:  "viewer",
		RoleClaim:    "groups",
		RoleMap:      map[string]string{"ovp-admins": "admin"},
	}
}
```

`sessionOf`、`passwordLogin`、`browse`、`errorCode`、`decodeBody` 在本任务的测试里还用不到（Task 5、6 使用）；Go 不会因为测试文件里有未调用的函数而报错。

创建 `hub/sso/settings_test.go`：

```go
package sso

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

const (
	settingsPath  = "/api/v1/system/oidc"
	providersPath = "/api/v1/auth/providers"
)

type settingsBody struct {
	Settings
	RedirectURL string `json:"redirect_url"`
}

func TestSettings_DefaultsAndContract(t *testing.T) {
	e, _ := newFixture(t, hubtest.Origin, nil)
	// The read-scope admin token may read. Do checks the body against the
	// OIDCSettings schema in openapi.yaml.
	resp := e.Do(hubtest.ReadOnly, http.MethodGet, settingsPath, nil)
	if resp.Status != http.StatusOK {
		t.Fatalf("GET = %d: %s", resp.Status, resp.Body)
	}
	var got settingsBody
	resp.JSON(&got)
	if got.Enabled || got.Scopes != "openid profile email" || got.DefaultRole != "viewer" ||
		got.ClientSecret != "" || got.RoleMap == nil || len(got.RoleMap) != 0 || got.AutoCreate || got.DisablePasswordLogin {
		t.Fatalf("defaults = %+v", got)
	}
	if got.RedirectURL != hubtest.Origin+"/api/v1/auth/oidc/callback" {
		t.Fatalf("redirect_url = %q", got.RedirectURL)
	}
}

func TestSettings_PutMasksAndEncryptsSecret(t *testing.T) {
	ctx := context.Background()
	e, svc := newFixture(t, hubtest.Origin, nil)

	resp := e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, validSettings())
	if resp.Status != http.StatusOK {
		t.Fatalf("PUT = %d: %s", resp.Status, resp.Body)
	}
	var got settingsBody
	resp.JSON(&got)
	if got.ClientSecret != Mask || !got.Enabled || got.ButtonLabel != "Company SSO" || got.RoleMap["ovp-admins"] != "admin" {
		t.Fatalf("PUT response = %+v", got)
	}

	// The database holds no plaintext secret, in settings or in the audit log.
	if err := e.Store.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	var leaks int
	if err := e.Store.Reader().QueryRow(
		`SELECT (SELECT COUNT(*) FROM settings WHERE value LIKE '%s3cr3t-value%')
		      + (SELECT COUNT(*) FROM audit_log WHERE detail LIKE '%s3cr3t-value%')`).Scan(&leaks); err != nil {
		t.Fatal(err)
	}
	if leaks != 0 {
		t.Fatal("client secret stored in plaintext")
	}
	raw, ok, err := e.Store.GetSetting(ctx, "oidc.client_secret")
	if err != nil || !ok || raw == "" {
		t.Fatalf("oidc.client_secret row: %q %v %v", raw, ok, err)
	}
	var audits int
	if err := e.Store.Reader().QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'oidc.update'`).Scan(&audits); err != nil || audits != 1 {
		t.Fatalf("audit rows = %d, %v", audits, err)
	}

	// Load decrypts it.
	cfg, err := svc.Load(ctx)
	if err != nil || cfg.ClientSecret != "s3cr3t-value" {
		t.Fatalf("Load secret = %q, %v", cfg.ClientSecret, err)
	}

	// Submitting the mask keeps the stored secret.
	in := validSettings()
	in.ClientSecret = Mask
	in.ButtonLabel = "SSO"
	if resp := e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, in); resp.Status != http.StatusOK {
		t.Fatalf("PUT with mask = %d: %s", resp.Status, resp.Body)
	}
	cfg, _ = svc.Load(ctx)
	if cfg.ClientSecret != "s3cr3t-value" || cfg.ButtonLabel != "SSO" {
		t.Fatalf("after masked PUT: %+v", cfg)
	}

	// An empty secret clears it, which is only valid while disabled.
	in.ClientSecret = ""
	if resp := e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, in); resp.Status != http.StatusBadRequest {
		t.Fatalf("enabled without secret = %d, want 400", resp.Status)
	}
	in.Enabled = false
	if resp := e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, in); resp.Status != http.StatusOK {
		t.Fatalf("disable and clear = %d: %s", resp.Status, resp.Body)
	}
	cfg, _ = svc.Load(ctx)
	if cfg.ClientSecret != "" || cfg.Enabled {
		t.Fatalf("after clear: %+v", cfg)
	}
}

func TestSettings_Validation(t *testing.T) {
	e, _ := newFixture(t, hubtest.Origin, nil)
	cases := []struct {
		name string
		mut  func(*Settings)
	}{
		{"bad default role", func(s *Settings) { s.DefaultRole = "root" }},
		{"bad mapped role", func(s *Settings) { s.RoleMap = map[string]string{"g": "owner"} }},
		{"empty map key", func(s *Settings) { s.RoleMap = map[string]string{"": "viewer"} }},
		{"scopes without openid", func(s *Settings) { s.Scopes = "profile email" }},
		{"issuer without scheme", func(s *Settings) { s.Issuer = "idp.example.com" }},
		{"issuer with other scheme", func(s *Settings) { s.Issuer = "ftp://idp.example.com" }},
		{"missing client id", func(s *Settings) { s.ClientID = " " }},
		{"label too long", func(s *Settings) { s.ButtonLabel = strings.Repeat("x", 65) }},
		{"password lock without oidc", func(s *Settings) { s.Enabled = false; s.DisablePasswordLogin = true }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := validSettings()
			c.mut(&in)
			resp := e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, in)
			if resp.Status != http.StatusBadRequest || resp.ErrorCode() != "bad_request" {
				t.Fatalf("got %d %s", resp.Status, resp.Body)
			}
		})
	}

	// Unknown fields are rejected: redirect_url is read-only and must not be sent back.
	resp := e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, map[string]any{"enabled": false, "redirect_url": "x"})
	if resp.Status != http.StatusBadRequest {
		t.Fatalf("unknown field = %d, want 400", resp.Status)
	}

	// Empty scopes and role fall back to the defaults.
	in := validSettings()
	in.Scopes, in.DefaultRole, in.RoleMap = "", "", nil
	resp = e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, in)
	if resp.Status != http.StatusOK {
		t.Fatalf("defaults on PUT = %d: %s", resp.Status, resp.Body)
	}
	var got settingsBody
	resp.JSON(&got)
	if got.Scopes != "openid profile email" || got.DefaultRole != "viewer" || got.RoleMap == nil {
		t.Fatalf("defaults on PUT: %+v", got)
	}
}

func TestSettings_RequiresPublicURL(t *testing.T) {
	e, _ := newFixture(t, "", nil)
	resp := e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, validSettings())
	if resp.Status != http.StatusBadRequest || resp.ErrorCode() != "public_url_required" {
		t.Fatalf("got %d %s", resp.Status, resp.Body)
	}
	// Saving while disabled is fine without public_url, and redirect_url is empty.
	in := validSettings()
	in.Enabled = false
	resp = e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, in)
	if resp.Status != http.StatusOK {
		t.Fatalf("disabled save = %d: %s", resp.Status, resp.Body)
	}
	var got settingsBody
	resp.JSON(&got)
	if got.RedirectURL != "" {
		t.Fatalf("redirect_url without public_url = %q", got.RedirectURL)
	}
}

func TestSettings_Roles(t *testing.T) {
	e, _ := newFixture(t, hubtest.Origin, nil)
	for _, role := range []auth.Role{auth.RoleViewer, auth.RoleOperator} {
		if resp := e.Do(role, http.MethodGet, settingsPath, nil); resp.Status != http.StatusForbidden {
			t.Fatalf("%s GET = %d, want 403", role, resp.Status)
		}
		if resp := e.Do(role, http.MethodPut, settingsPath, validSettings()); resp.Status != http.StatusForbidden {
			t.Fatalf("%s PUT = %d, want 403", role, resp.Status)
		}
	}
	if resp := e.Do(hubtest.Anonymous, http.MethodGet, settingsPath, nil); resp.Status != http.StatusUnauthorized {
		t.Fatalf("anonymous GET = %d, want 401", resp.Status)
	}
	// A read-scope admin token may read but not write.
	if resp := e.Do(hubtest.ReadOnly, http.MethodPut, settingsPath, validSettings()); resp.Status != http.StatusForbidden {
		t.Fatalf("read-scope PUT = %d, want 403", resp.Status)
	}
}

type providersBody struct {
	Password          bool `json:"password"`
	PasswordAdminOnly bool `json:"password_admin_only"`
	OIDC              struct {
		Enabled bool   `json:"enabled"`
		Label   string `json:"label"`
	} `json:"oidc"`
}

func TestProviders(t *testing.T) {
	ctx := context.Background()
	e, svc := newFixture(t, hubtest.Origin, nil)

	resp := e.Do(hubtest.Anonymous, http.MethodGet, providersPath, nil) // public
	if resp.Status != http.StatusOK {
		t.Fatalf("GET = %d: %s", resp.Status, resp.Body)
	}
	var got providersBody
	resp.JSON(&got)
	if !got.Password || got.PasswordAdminOnly || got.OIDC.Enabled || got.OIDC.Label != "" {
		t.Fatalf("disabled providers = %+v", got)
	}

	in := validSettings()
	in.DisablePasswordLogin = true
	if err := svc.Save(ctx, in); err != nil {
		t.Fatal(err)
	}
	resp = e.Do(hubtest.Anonymous, http.MethodGet, providersPath, nil)
	got = providersBody{}
	resp.JSON(&got)
	if !got.Password || !got.PasswordAdminOnly || !got.OIDC.Enabled || got.OIDC.Label != "Company SSO" {
		t.Fatalf("enabled providers = %+v", got)
	}
	// The public response must not expose issuer, client id or secret.
	for _, s := range []string{"idp.example.com", "s3cr3t-value", `"ovp"`} {
		if strings.Contains(string(resp.Body), s) {
			t.Fatalf("providers leaks %q: %s", s, resp.Body)
		}
	}
}
```

- [ ] **Step 3.4: 运行测试确认失败**

Run: `go test ./hub/sso 2>&1 | head -n 8`
Expected: 编译失败，含 `undefined: Options`、`undefined: Settings`。

- [ ] **Step 3.5: 会话的建立方式（无代码）**

登录会话一律由第 1 期计划 4 导出的 `(*api.Server).StartSession(w, r, userID)` 建立（规格 19.3）：它写会话行、设置 `ovp_session` Cookie（`Secure` 按 `api.IsHTTPS(r)`）、写审计 `login.success`。本包不生成会话 ID、不写 `sessions` 表、不设置会话 Cookie，也没有任何「第 19 节之外」的会话适配文件。`Options.StartSession` 只是一个可替换的钩子：为 nil 时 `RegisterRoutes` 把它设为 `srv.StartSession`（见下一步的 `RegisterRoutes`）。本步骤不创建文件。

- [ ] **Step 3.6: 写服务骨架**

公开路由用 `HandlePublic` 注册，它接收标准库的 `http.HandlerFunc`，不会替处理器把返回的错误写成响应（`api.Error` 的错误类型也没有导出）。所以本包自带一个很小的错误类型 `httpError` 和包装函数 `public`：公开处理器照常写成返回 `error` 的函数，需要特定状态码时返回 `*httpError`，其余错误一律记日志并回 `500 internal`。响应体格式与 `api.Error` 相同。

创建 `hub/sso/service.go`：

```go
// Package sso implements OpenID Connect sign-in for the hub.
package sso

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// SessionStarter creates a login session for userID and sets the session cookie on w.
type SessionStarter func(w http.ResponseWriter, r *http.Request, userID int64) error

// Options configures a Service.
type Options struct {
	Store        *store.Store
	Secret       *secret.Box
	Clock        clock.Clock
	PublicURL    string
	HTTPClient   *http.Client
	StartSession SessionStarter
}

// Service holds the OIDC settings logic and HTTP handlers.
type Service struct {
	opt Options
	srv *api.Server

	// gen counts successful Saves; the provider cache is dropped when it changes.
	gen atomic.Uint64

	provMu     sync.Mutex
	prov       *oidc.Provider
	provIssuer string
	provGen    uint64
}

// New returns a Service. Call RegisterRoutes before serving requests.
func New(o Options) *Service {
	o.PublicURL = strings.TrimRight(o.PublicURL, "/")
	if o.HTTPClient == nil {
		o.HTTPClient = &http.Client{Timeout: 10 * time.Second}
	}
	return &Service{opt: o}
}

// RegisterRoutes adds the sso routes to the API server. Unless Options set a
// different starter, login sessions are created by srv.StartSession (spec 19.3).
func (s *Service) RegisterRoutes(srv *api.Server) {
	s.srv = srv
	if s.opt.StartSession == nil {
		s.opt.StartSession = srv.StartSession
	}
	srv.HandlePublic("GET /api/v1/auth/providers", s.public(s.handleProviders))
	srv.Handle("GET /api/v1/system/oidc", auth.RoleAdmin, s.handleGetSettings)
	srv.Handle("PUT /api/v1/system/oidc", auth.RoleAdmin, s.handlePutSettings)
}

// redirectURL is the callback address registered at the identity provider.
func (s *Service) redirectURL() string {
	if s.opt.PublicURL == "" {
		return ""
	}
	return s.opt.PublicURL + "/api/v1/auth/oidc/callback"
}

// httpError is an error with an HTTP status and an API error code. Handlers of
// public routes return it; public turns it into the standard error body.
type httpError struct {
	Status  int
	Code    string
	Message string
}

func (e *httpError) Error() string { return e.Message }

// errDisabled is returned while OIDC is not enabled.
var errDisabled = &httpError{Status: http.StatusNotFound, Code: "oidc_disabled", Message: "single sign-on is not enabled"}

// writeError writes the API error body {"error": {"code": ..., "message": ...}}.
func writeError(w http.ResponseWriter, status int, code, message string) {
	api.WriteJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

// public adapts an error-returning handler to the http.HandlerFunc that
// api.Server.HandlePublic takes. An *httpError becomes its status and code;
// any other error is logged and answered with 500.
func (s *Service) public(h api.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		err := h(w, r)
		if err == nil {
			return
		}
		var he *httpError
		if errors.As(err, &he) {
			writeError(w, he.Status, he.Code, he.Message)
			return
		}
		slog.Error("sso: request failed", "path", r.URL.Path, "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}
```

- [ ] **Step 3.7: 写设置的读取、校验与保存**

创建 `hub/sso/settings.go`：

```go
package sso

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Mask replaces the client secret in API responses; submitting it means "unchanged".
const Mask = "********"

const (
	keyEnabled         = "oidc.enabled"
	keyIssuer          = "oidc.issuer"
	keyClientID        = "oidc.client_id"
	keyClientSecret    = "oidc.client_secret"
	keyScopes          = "oidc.scopes"
	keyButtonLabel     = "oidc.button_label"
	keyAutoCreate      = "oidc.auto_create"
	keyDefaultRole     = "oidc.default_role"
	keyRoleClaim       = "oidc.role_claim"
	keyRoleMap         = "oidc.role_map"
	keyDisablePassword = "oidc.disable_password_login"

	defaultScopes = "openid profile email"
	defaultRole   = "viewer"
)

// roleRank orders roles; a missing key ranks 0.
var roleRank = map[string]int{"viewer": 1, "operator": 2, "admin": 3}

// Settings is the OIDC configuration. ClientSecret is plaintext here.
type Settings struct {
	Enabled              bool              `json:"enabled"`
	Issuer               string            `json:"issuer"`
	ClientID             string            `json:"client_id"`
	ClientSecret         string            `json:"client_secret"`
	Scopes               string            `json:"scopes"`
	ButtonLabel          string            `json:"button_label"`
	AutoCreate           bool              `json:"auto_create"`
	DefaultRole          string            `json:"default_role"`
	RoleClaim            string            `json:"role_claim"`
	RoleMap              map[string]string `json:"role_map"`
	DisablePasswordLogin bool              `json:"disable_password_login"`
}

// ValidationError describes rejected settings; Code becomes the API error code.
type ValidationError struct{ Code, Message string }

func (e *ValidationError) Error() string { return e.Message }

func invalid(format string, a ...any) error {
	return &ValidationError{Code: "bad_request", Message: fmt.Sprintf(format, a...)}
}

// Load reads the settings and decrypts the client secret.
func (s *Service) Load(ctx context.Context) (Settings, error) {
	kv, err := s.opt.Store.SettingsByPrefix(ctx, "oidc.")
	if err != nil {
		return Settings{}, err
	}
	out := Settings{
		Enabled:              kv[keyEnabled] == "true",
		Issuer:               kv[keyIssuer],
		ClientID:             kv[keyClientID],
		Scopes:               defaultScopes,
		ButtonLabel:          kv[keyButtonLabel],
		AutoCreate:           kv[keyAutoCreate] == "true",
		DefaultRole:          defaultRole,
		RoleClaim:            kv[keyRoleClaim],
		RoleMap:              map[string]string{},
		DisablePasswordLogin: kv[keyDisablePassword] == "true",
	}
	if v := kv[keyScopes]; v != "" {
		out.Scopes = v
	}
	if v := kv[keyDefaultRole]; v != "" {
		out.DefaultRole = v
	}
	if v := kv[keyRoleMap]; v != "" {
		if err := json.Unmarshal([]byte(v), &out.RoleMap); err != nil {
			return Settings{}, fmt.Errorf("sso: decode %s: %w", keyRoleMap, err)
		}
		if out.RoleMap == nil {
			out.RoleMap = map[string]string{}
		}
	}
	if v := kv[keyClientSecret]; v != "" {
		sealed, err := base64.StdEncoding.DecodeString(v)
		if err != nil {
			return Settings{}, fmt.Errorf("sso: decode %s: %w", keyClientSecret, err)
		}
		plain, err := s.opt.Secret.Unseal(sealed)
		if err != nil {
			return Settings{}, fmt.Errorf("sso: decrypt %s: %w", keyClientSecret, err)
		}
		out.ClientSecret = string(plain)
	}
	return out, nil
}

// normalize applies defaults and validates. publicURL is the hub's configured public_url.
func normalize(in Settings, publicURL string) (Settings, error) {
	out := in
	out.Issuer = strings.TrimSpace(in.Issuer)
	out.ClientID = strings.TrimSpace(in.ClientID)
	out.ButtonLabel = strings.TrimSpace(in.ButtonLabel)
	out.RoleClaim = strings.TrimSpace(in.RoleClaim)

	scopes := strings.Fields(in.Scopes)
	if len(scopes) == 0 {
		scopes = strings.Fields(defaultScopes)
	}
	if !slices.Contains(scopes, "openid") {
		return out, invalid("scopes must include openid")
	}
	out.Scopes = strings.Join(scopes, " ")

	if utf8.RuneCountInString(out.ButtonLabel) > 64 {
		return out, invalid("button_label is longer than 64 characters")
	}
	if len(out.RoleClaim) > 128 {
		return out, invalid("role_claim is longer than 128 characters")
	}
	if out.DefaultRole == "" {
		out.DefaultRole = defaultRole
	}
	if roleRank[out.DefaultRole] == 0 {
		return out, invalid("default_role must be viewer, operator or admin")
	}
	if out.RoleMap == nil {
		out.RoleMap = map[string]string{}
	}
	if len(out.RoleMap) > 50 {
		return out, invalid("role_map has more than 50 entries")
	}
	for k, v := range out.RoleMap {
		if k == "" || len(k) > 128 {
			return out, invalid("role_map keys must be 1-128 characters")
		}
		if roleRank[v] == 0 {
			return out, invalid("role_map value %q is not a role", v)
		}
	}
	if out.DisablePasswordLogin && !out.Enabled {
		return out, invalid("disable_password_login requires enabled")
	}
	if out.Enabled {
		if publicURL == "" {
			return out, &ValidationError{Code: "public_url_required",
				Message: "set public_url (OVP_PUBLIC_URL) on the hub before enabling OIDC"}
		}
		u, err := url.Parse(out.Issuer)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return out, invalid("issuer must be an http(s) URL")
		}
		if out.ClientID == "" {
			return out, invalid("client_id is required")
		}
		if out.ClientSecret == "" {
			return out, invalid("client_secret is required")
		}
	}
	return out, nil
}

// Save validates and stores the settings. The client secret is encrypted with the master key.
func (s *Service) Save(ctx context.Context, in Settings) error {
	cfg, err := normalize(in, s.opt.PublicURL)
	if err != nil {
		return err
	}
	secretValue := ""
	if cfg.ClientSecret != "" {
		sealed, err := s.opt.Secret.Seal([]byte(cfg.ClientSecret))
		if err != nil {
			return err
		}
		secretValue = base64.StdEncoding.EncodeToString(sealed)
	}
	roleMap, err := json.Marshal(cfg.RoleMap)
	if err != nil {
		return err
	}
	err = s.opt.Store.SetSettings(ctx, map[string]string{
		keyEnabled:         strconv.FormatBool(cfg.Enabled),
		keyIssuer:          cfg.Issuer,
		keyClientID:        cfg.ClientID,
		keyClientSecret:    secretValue,
		keyScopes:          cfg.Scopes,
		keyButtonLabel:     cfg.ButtonLabel,
		keyAutoCreate:      strconv.FormatBool(cfg.AutoCreate),
		keyDefaultRole:     cfg.DefaultRole,
		keyRoleClaim:       cfg.RoleClaim,
		keyRoleMap:         string(roleMap),
		keyDisablePassword: strconv.FormatBool(cfg.DisablePasswordLogin),
	})
	if err != nil {
		return err
	}
	s.gen.Add(1)
	return nil
}
```

- [ ] **Step 3.8: 写处理器**

创建 `hub/sso/handlers_settings.go`：

```go
package sso

import (
	"errors"
	"net/http"

	"github.com/tsix2019/omniviewplus/hub/api"
)

type settingsView struct {
	Settings
	RedirectURL string `json:"redirect_url"`
}

type providersView struct {
	Password          bool         `json:"password"`
	PasswordAdminOnly bool         `json:"password_admin_only"`
	OIDC              providerView `json:"oidc"`
}

type providerView struct {
	Enabled bool   `json:"enabled"`
	Label   string `json:"label"`
}

func (s *Service) writeSettings(w http.ResponseWriter, cfg Settings) {
	if cfg.ClientSecret != "" {
		cfg.ClientSecret = Mask
	}
	if cfg.RoleMap == nil {
		cfg.RoleMap = map[string]string{}
	}
	api.WriteJSON(w, http.StatusOK, settingsView{Settings: cfg, RedirectURL: s.redirectURL()})
}

// GET /api/v1/system/oidc
func (s *Service) handleGetSettings(w http.ResponseWriter, r *http.Request) error {
	cfg, err := s.Load(r.Context())
	if err != nil {
		return err
	}
	s.writeSettings(w, cfg)
	return nil
}

// PUT /api/v1/system/oidc
func (s *Service) handlePutSettings(w http.ResponseWriter, r *http.Request) error {
	var in Settings
	if err := api.DecodeJSON(r, &in); err != nil {
		return err
	}
	cur, err := s.Load(r.Context())
	if err != nil {
		return err
	}
	if in.ClientSecret == Mask {
		in.ClientSecret = cur.ClientSecret
	}
	if err := s.Save(r.Context(), in); err != nil {
		var ve *ValidationError
		if errors.As(err, &ve) {
			return api.Error(http.StatusBadRequest, ve.Code, ve.Message)
		}
		return err
	}
	saved, err := s.Load(r.Context())
	if err != nil {
		return err
	}
	// The audit detail never contains the secret.
	s.srv.Audit(r, "oidc.update", "oidc", map[string]any{
		"enabled":                saved.Enabled,
		"issuer":                 saved.Issuer,
		"client_id":              saved.ClientID,
		"auto_create":            saved.AutoCreate,
		"default_role":           saved.DefaultRole,
		"disable_password_login": saved.DisablePasswordLogin,
		"secret_changed":         saved.ClientSecret != cur.ClientSecret,
	})
	s.writeSettings(w, saved)
	return nil
}

// GET /api/v1/auth/providers (public)
func (s *Service) handleProviders(w http.ResponseWriter, r *http.Request) error {
	cfg, err := s.Load(r.Context())
	if err != nil {
		return err
	}
	enabled := cfg.Enabled && s.opt.PublicURL != ""
	api.WriteJSON(w, http.StatusOK, providersView{
		Password:          true,
		PasswordAdminOnly: enabled && cfg.DisablePasswordLogin,
		OIDC:              providerView{Enabled: enabled, Label: cfg.ButtonLabel},
	})
	return nil
}
```

- [ ] **Step 3.9: 运行测试确认通过**

Run: `go mod tidy && go test ./hub/sso -v 2>&1 | tail -n 25`
Expected: `TestSettings_DefaultsAndContract`、`TestSettings_PutMasksAndEncryptsSecret`、`TestSettings_Validation`（含 9 个子测试）、`TestSettings_RequiresPublicURL`、`TestSettings_Roles`、`TestProviders` 全部 `--- PASS`，末行 `ok`。

Run: `go test ./hub/hubtest ./hub/api/...`
Expected: `ok`（OpenAPI 文件仍然合法；第 1 期计划 4 对 `x-min-role` 和 `security: []` 的检查、第 1 期契约测试都不受影响）。

- [ ] **Step 3.10: 提交**

```bash
git add go.mod go.sum hub/sso proto/openapi.yaml
git commit -m "feat(sso): OIDC settings with encrypted client secret and auth providers endpoint"
```

---

### Task 4: 登录流程 Cookie 与声明映射（纯逻辑）

规格要求 `state`/`nonce` 存「短期签名 Cookie」。本计划用 `secret.Box`（AES-256-GCM，带认证的加密）封装整个流程状态：既防篡改（等同签名），又不向浏览器暴露 PKCE verifier。Cookie 有效期 10 分钟，过期判断用注入的时钟（过期时间写在密文内）。

| Cookie 属性 | 值 |
|---|---|
| 名称 | `ovp_oidc` |
| 值 | `base64.RawURLEncoding(Box.Seal(JSON))` |
| Path | `/api/v1/auth/oidc` |
| MaxAge | 600 |
| HttpOnly | 是 |
| SameSite | Lax（回调是来自提供方的顶层跳转，Lax 会带上） |
| Secure | `api.IsHTTPS(r)`：本次请求经 HTTPS 到达（直连 TLS，或来自可信代理且 `X-Forwarded-Proto: https`）时为真 |

角色映射：`role_claim` 先按完整键名取声明，取不到再按点路径逐层取（如 Keycloak 的 `realm_access.roles`）。声明值可以是字符串或字符串数组；多个值命中 `role_map` 时取权限最高的角色。

自动创建用户的用户名：依次取 `preferred_username`、`email`，只保留 `[A-Za-z0-9._@-]`（其余替换为 `_`，最长 64）；都没有时用 `oidc-` 加 `sub` 的 SHA-256 前 12 位十六进制。

**Files:**
- Create: `hub/sso/flow.go`
- Create: `hub/sso/claims.go`
- Test: `hub/sso/flow_test.go`、`hub/sso/claims_test.go`

**Interfaces:**
- Consumes（Task 3）: `Service`（字段 `s.opt.Secret *secret.Box`、`s.opt.Clock clock.Clock`）、`New(Options) *Service`、`roleRank map[string]int`
- Consumes（第 1 期规格 19.3）: `func api.IsHTTPS(r *http.Request) bool`；测试依赖的行为（Task 0 Step 0.2 已核对）：`httptest.NewRequest` 的目标为 `https://...` 时设置 `r.TLS`，`api.IsHTTPS` 为真，`http://...` 时为假
- Consumes（库，已核对 pkg.go.dev）: `func oauth2.GenerateVerifier() string`
- Produces:

```go
const (
    flowCookieName = "ovp_oidc"
    flowCookiePath = "/api/v1/auth/oidc"
    flowTTL        = 10 * time.Minute
)

var errFlowExpired = errors.New("sso: sign-in flow expired")

type flowState struct {
    State    string `json:"s"`
    Nonce    string `json:"n"`
    Verifier string `json:"v"`           // PKCE code verifier
    ExpMS    int64  `json:"e"`           // Unix milliseconds
    LinkUser int64  `json:"l,omitempty"` // non-zero: link the identity to this user instead of signing in
}

func (s *Service) newFlow(linkUser int64) (flowState, error)   // fresh random state, nonce, verifier; ExpMS = now + flowTTL
func (s *Service) sealFlow(f flowState) (string, error)        // cookie value
func (s *Service) openFlow(value string) (flowState, error)    // errFlowExpired when past ExpMS; other error when forged or malformed
func (s *Service) setFlowCookie(w http.ResponseWriter, r *http.Request, f flowState) error // Secure follows api.IsHTTPS(r)
func (s *Service) clearFlowCookie(w http.ResponseWriter, r *http.Request)

// roleFromClaims maps the configured claim through roleMap. matched is false when
// claimName is empty, the claim is absent, or no value is in roleMap.
func roleFromClaims(claims map[string]any, claimName string, roleMap map[string]string) (role string, matched bool)
func usernameFromClaims(claims map[string]any, subject string) string
```

- [ ] **Step 4.1: 写失败的测试**

创建 `hub/sso/flow_test.go`：

```go
package sso

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

func newFlowService(t *testing.T, publicURL string) (*Service, *clock.Fake) {
	t.Helper()
	box, err := secret.Open(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	return New(Options{Secret: box, Clock: clk, PublicURL: publicURL}), clk
}

func TestFlow_RoundTrip(t *testing.T) {
	s, _ := newFlowService(t, "https://mon.example.com")
	f, err := s.newFlow(7)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.State) < 43 || len(f.Nonce) < 43 || len(f.Verifier) < 43 {
		t.Fatalf("tokens too short: %+v", f)
	}
	g, _ := s.newFlow(0)
	if f.State == g.State || f.Nonce == g.Nonce || f.Verifier == g.Verifier {
		t.Fatal("two flows share random values")
	}
	v, err := s.sealFlow(f)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.openFlow(v)
	if err != nil {
		t.Fatalf("openFlow: %v", err)
	}
	if got != f {
		t.Fatalf("round trip: got %+v, want %+v", got, f)
	}
}

func TestFlow_Expiry(t *testing.T) {
	s, clk := newFlowService(t, "https://mon.example.com")
	f, _ := s.newFlow(0)
	v, _ := s.sealFlow(f)

	clk.Advance(flowTTL - time.Second)
	if _, err := s.openFlow(v); err != nil {
		t.Fatalf("one second before expiry: %v", err)
	}
	clk.Advance(2 * time.Second)
	if _, err := s.openFlow(v); !errors.Is(err, errFlowExpired) {
		t.Fatalf("after expiry: err = %v, want errFlowExpired", err)
	}
}

func TestFlow_RejectsForgery(t *testing.T) {
	s, _ := newFlowService(t, "https://mon.example.com")
	other, _ := newFlowService(t, "https://mon.example.com") // different master key
	f, _ := s.newFlow(0)
	v, _ := s.sealFlow(f)

	flipped := []byte(v)
	if flipped[10] == 'A' {
		flipped[10] = 'B'
	} else {
		flipped[10] = 'A'
	}
	for name, value := range map[string]string{
		"tampered":      string(flipped),
		"not base64":    "!!!",
		"empty":         "",
		"plain json":    "eyJzIjoiYSJ9",
		"truncated":     v[:len(v)/2],
		"other hub key": mustSeal(t, other, f),
	} {
		if _, err := s.openFlow(value); err == nil || errors.Is(err, errFlowExpired) {
			t.Errorf("%s: err = %v, want a non-expiry error", name, err)
		}
	}
}

func mustSeal(t *testing.T, s *Service, f flowState) string {
	t.Helper()
	v, err := s.sealFlow(f)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestFlow_CookieAttributes(t *testing.T) {
	// Secure follows the request (api.IsHTTPS), not public_url: httptest.NewRequest
	// sets r.TLS for an https target and leaves it nil for http.
	for _, c := range []struct {
		target string
		secure bool
	}{
		{"https://hub.test/api/v1/auth/oidc/start", true},
		{"http://hub.test/api/v1/auth/oidc/start", false},
	} {
		s, _ := newFlowService(t, "https://mon.example.com")
		f, _ := s.newFlow(0)
		req := httptest.NewRequest(http.MethodGet, c.target, nil)
		rec := httptest.NewRecorder()
		if err := s.setFlowCookie(rec, req, f); err != nil {
			t.Fatal(err)
		}
		cs := rec.Result().Cookies()
		if len(cs) != 1 {
			t.Fatalf("cookies = %d", len(cs))
		}
		ck := cs[0]
		if ck.Name != flowCookieName || ck.Path != flowCookiePath || !ck.HttpOnly ||
			ck.SameSite != http.SameSiteLaxMode || ck.MaxAge != 600 || ck.Secure != c.secure {
			t.Fatalf("%s: cookie = %+v", c.target, ck)
		}
		if got, err := s.openFlow(ck.Value); err != nil || got != f {
			t.Fatalf("cookie value does not open: %v", err)
		}

		rec = httptest.NewRecorder()
		s.clearFlowCookie(rec, req)
		cl := rec.Result().Cookies()[0]
		if cl.Name != flowCookieName || cl.MaxAge >= 0 || cl.Value != "" || cl.Path != flowCookiePath || cl.Secure != c.secure {
			t.Fatalf("clear cookie = %+v", cl)
		}
	}
}
```

创建 `hub/sso/claims_test.go`：

```go
package sso

import (
	"strings"
	"testing"
)

func TestRoleFromClaims(t *testing.T) {
	roleMap := map[string]string{"ovp-admins": "admin", "ovp-ops": "operator", "everyone": "viewer"}
	cases := []struct {
		name    string
		claims  map[string]any
		claim   string
		rm      map[string]string
		want    string
		matched bool
	}{
		{"string value", map[string]any{"role": "ovp-ops"}, "role", roleMap, "operator", true},
		{"array picks highest", map[string]any{"groups": []any{"everyone", "ovp-admins", "ovp-ops"}}, "groups", roleMap, "admin", true},
		{"array with non-strings", map[string]any{"groups": []any{1, true, "everyone"}}, "groups", roleMap, "viewer", true},
		{"dotted path", map[string]any{"realm_access": map[string]any{"roles": []any{"ovp-ops"}}}, "realm_access.roles", roleMap, "operator", true},
		{"exact key wins over path", map[string]any{"https://x.example/roles": "ovp-admins"}, "https://x.example/roles", roleMap, "admin", true},
		{"no mapped value", map[string]any{"groups": []any{"staff"}}, "groups", roleMap, "", false},
		{"claim absent", map[string]any{}, "groups", roleMap, "", false},
		{"claim name empty", map[string]any{"groups": []any{"ovp-admins"}}, "", roleMap, "", false},
		{"empty map", map[string]any{"groups": []any{"ovp-admins"}}, "groups", nil, "", false},
		{"wrong type", map[string]any{"groups": 42}, "groups", roleMap, "", false},
		{"path through non-object", map[string]any{"a": "x"}, "a.b", roleMap, "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := roleFromClaims(c.claims, c.claim, c.rm)
			if got != c.want || ok != c.matched {
				t.Fatalf("got (%q, %v), want (%q, %v)", got, ok, c.want, c.matched)
			}
		})
	}
}

func TestUsernameFromClaims(t *testing.T) {
	cases := []struct {
		name   string
		claims map[string]any
		sub    string
		want   string
	}{
		{"preferred username", map[string]any{"preferred_username": "alice", "email": "a@example.com"}, "s", "alice"},
		{"email fallback", map[string]any{"email": "Bob.Smith@example.com"}, "s", "Bob.Smith@example.com"},
		{"sanitized", map[string]any{"preferred_username": " al ice/<b> "}, "s", "al_ice__b"},
		{"non-string ignored", map[string]any{"preferred_username": 7, "email": "c@example.com"}, "s", "c@example.com"},
		{"only symbols falls through", map[string]any{"preferred_username": "///", "email": "d@example.com"}, "s", "d@example.com"},
		{"subject hash", map[string]any{}, "auth0|12345", ""}, // checked by shape below
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := usernameFromClaims(c.claims, c.sub)
			if c.name == "subject hash" {
				if !strings.HasPrefix(got, "oidc-") || len(got) != len("oidc-")+12 {
					t.Fatalf("got %q", got)
				}
				if got != usernameFromClaims(map[string]any{}, c.sub) {
					t.Fatal("subject hash is not deterministic")
				}
				return
			}
			if got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
	long := usernameFromClaims(map[string]any{"preferred_username": strings.Repeat("x", 200)}, "s")
	if len(long) != 64 {
		t.Fatalf("long name length = %d, want 64", len(long))
	}
}
```

- [ ] **Step 4.2: 运行测试确认失败**

Run: `go test ./hub/sso -run 'TestFlow|TestRoleFromClaims|TestUsernameFromClaims' 2>&1 | head -n 8`
Expected: 编译失败，含 `undefined: flowTTL`、`undefined: roleFromClaims`。

- [ ] **Step 4.3: 写 `flow.go`**

创建 `hub/sso/flow.go`：

```go
package sso

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"golang.org/x/oauth2"

	"github.com/tsix2019/omniviewplus/hub/api"
)

const (
	flowCookieName = "ovp_oidc"
	flowCookiePath = "/api/v1/auth/oidc"
	flowTTL        = 10 * time.Minute
)

var errFlowExpired = errors.New("sso: sign-in flow expired")

// flowState travels in an encrypted cookie between /start and /callback.
type flowState struct {
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`
	ExpMS    int64  `json:"e"`
	LinkUser int64  `json:"l,omitempty"`
}

func randToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func (s *Service) newFlow(linkUser int64) (flowState, error) {
	state, err := randToken()
	if err != nil {
		return flowState{}, err
	}
	nonce, err := randToken()
	if err != nil {
		return flowState{}, err
	}
	return flowState{
		State:    state,
		Nonce:    nonce,
		Verifier: oauth2.GenerateVerifier(),
		ExpMS:    s.opt.Clock.Now().Add(flowTTL).UnixMilli(),
		LinkUser: linkUser,
	}, nil
}

// sealFlow encrypts the state with the hub master key (AES-256-GCM): the cookie
// cannot be read or altered by the browser.
func (s *Service) sealFlow(f flowState) (string, error) {
	plain, err := json.Marshal(f)
	if err != nil {
		return "", err
	}
	sealed, err := s.opt.Secret.Seal(plain)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(sealed), nil
}

func (s *Service) openFlow(value string) (flowState, error) {
	var f flowState
	sealed, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || len(sealed) == 0 {
		return f, errors.New("sso: malformed flow cookie")
	}
	plain, err := s.opt.Secret.Unseal(sealed)
	if err != nil {
		return f, errors.New("sso: flow cookie failed authentication")
	}
	if err := json.Unmarshal(plain, &f); err != nil {
		return f, errors.New("sso: malformed flow cookie")
	}
	if s.opt.Clock.Now().UnixMilli() >= f.ExpMS {
		return flowState{}, errFlowExpired
	}
	return f, nil
}

// flowCookie builds the cookie. Secure is decided per request by api.IsHTTPS.
func (s *Service) flowCookie(r *http.Request, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     flowCookieName,
		Value:    value,
		Path:     flowCookiePath,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   api.IsHTTPS(r),
		SameSite: http.SameSiteLaxMode,
	}
}

func (s *Service) setFlowCookie(w http.ResponseWriter, r *http.Request, f flowState) error {
	v, err := s.sealFlow(f)
	if err != nil {
		return err
	}
	http.SetCookie(w, s.flowCookie(r, v, int(flowTTL/time.Second)))
	return nil
}

func (s *Service) clearFlowCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, s.flowCookie(r, "", -1))
}
```

- [ ] **Step 4.4: 写 `claims.go`**

创建 `hub/sso/claims.go`：

```go
package sso

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// roleFromClaims maps the configured claim through roleMap and returns the
// highest matching role.
func roleFromClaims(claims map[string]any, claimName string, roleMap map[string]string) (string, bool) {
	if claimName == "" || len(roleMap) == 0 {
		return "", false
	}
	best := ""
	for _, v := range claimStrings(lookupClaim(claims, claimName)) {
		if r, ok := roleMap[v]; ok && roleRank[r] > roleRank[best] {
			best = r
		}
	}
	return best, best != ""
}

// lookupClaim tries the exact key first (claims such as "https://example.com/roles"
// contain dots), then walks a dotted path such as "realm_access.roles".
func lookupClaim(claims map[string]any, name string) any {
	if v, ok := claims[name]; ok {
		return v
	}
	var cur any = claims
	for _, part := range strings.Split(name, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		if cur, ok = m[part]; !ok {
			return nil
		}
	}
	return cur
}

func claimStrings(v any) []string {
	switch t := v.(type) {
	case string:
		return []string{t}
	case []any:
		out := make([]string, 0, len(t))
		for _, e := range t {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// usernameFromClaims picks a username for an auto-created user.
func usernameFromClaims(claims map[string]any, subject string) string {
	for _, k := range []string{"preferred_username", "email"} {
		if v, _ := claims[k].(string); v != "" {
			if n := sanitizeUsername(v); n != "" {
				return n
			}
		}
	}
	sum := sha256.Sum256([]byte(subject))
	return "oidc-" + hex.EncodeToString(sum[:6])
}

func sanitizeUsername(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if b.Len() >= 64 {
			break
		}
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '.', r == '_', r == '-', r == '@':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return strings.Trim(b.String(), "_")
}
```

- [ ] **Step 4.5: 运行测试确认通过**

Run: `go mod tidy && go test ./hub/sso -run 'TestFlow|TestRoleFromClaims|TestUsernameFromClaims' -v 2>&1 | grep -E "^(--- |ok|FAIL)"`
Expected: `TestFlow_RoundTrip`、`TestFlow_Expiry`、`TestFlow_RejectsForgery`、`TestFlow_CookieAttributes`、`TestRoleFromClaims`、`TestUsernameFromClaims` 全部 `--- PASS`，末行 `ok`。（`go mod tidy` 会把 `golang.org/x/oauth2` 从间接依赖改为直接依赖。）

- [ ] **Step 4.6: 提交**

```bash
git add go.mod go.sum hub/sso/flow.go hub/sso/claims.go hub/sso/flow_test.go hub/sso/claims_test.go
git commit -m "feat(sso): encrypted flow cookie, role mapping and username derivation"
```

---

### Task 5: 授权码流程（`start`、`callback`）与完整流程测试

流程（第 2 期规格 8.4）：

1. `GET /api/v1/auth/oidc/start`（公开，用 `HandlePublic` 注册）：取发现文档 → 生成 `state`、`nonce`、PKCE verifier → 写流程 Cookie → 302 到提供方的授权端点（带 `state`、`nonce`、`code_challenge`、`code_challenge_method=S256`）。
2. `GET /api/v1/auth/oidc/callback`（公开，用 `HandlePublic` 注册）：读并清除流程 Cookie → 比对 `state` → 用 `code` + verifier 换令牌 → 校验 ID Token（签名、`iss`、`aud`、有效期，由 go-oidc 完成；时间取自注入的时钟）→ 比对 `nonce`（go-oidc 不做，必须自己比）→ 按 `sub` 找用户 → 调用 `(*api.Server).StartSession(w, r, u.ID)` 建立会话（规格 19.3；它设置 `ovp_session` Cookie、审计 `login.success`）→ 302 回面板。

回调是浏览器的顶层跳转，所以**失败也用 302**，把原因放在查询参数里交给登录页显示：

| 结果 | 302 目标 |
|---|---|
| 登录成功 | `<public_url>/` |
| 登录失败 | `<public_url>/login?oidc_error=<code>` |
| 绑定成功（流程 Cookie 带 `LinkUser`，由 Task 6 的接口发起） | `<public_url>/account?oidc_linked=1` |
| 绑定失败 | `<public_url>/account?oidc_error=<code>` |

`oidc_error` 取值：

| 值 | 含义 |
|---|---|
| `flow_expired` | 流程 Cookie 缺失、被篡改或超过 10 分钟 |
| `state_mismatch` | 回调的 `state` 与 Cookie 不一致 |
| `provider_error` | 提供方返回错误、发现文档取不到、换令牌失败 |
| `invalid_token` | 没有 ID Token，或签名、签发者、受众、有效期校验失败 |
| `nonce_mismatch` | ID Token 的 `nonce` 与 Cookie 不一致 |
| `not_authorized` | 没有用户绑定这个 `sub`，且未开启自动创建 |
| `account_disabled` | 对应用户已被禁用 |
| `subject_in_use` | （绑定）该身份已绑定到另一个用户 |

OIDC 未启用（或未配置 `public_url`）时，两个接口都返回 `404 oidc_disabled`（JSON）。

回调地址（`redirect_uri`，即 `<public_url>/api/v1/auth/oidc/callback`）和各个 302 目标都只由配置的 `public_url` 拼出，不从请求推断协议或主机名，也不用 `api.IsHTTPS`（提供方只接受事先登记的那一个回调地址，第 1 期规格 19.3 也规定不采信 `X-Forwarded-Host`）；所以这里没有需要 `api.IsHTTPS` 的地方。流程 Cookie 的 `Secure` 属性才按请求判断（Task 4）。

用户处理规则：

- 按 `sub` 找到用户：用户被禁用则拒绝；若配置了 `role_claim` 且声明值命中 `role_map`，把用户角色同步为映射结果（不会降级最后一个启用的管理员）；未命中则保持原角色。
- 找不到且 `auto_create=true`：创建用户，角色为映射结果，未命中时为 `default_role`。
- 找不到且 `auto_create=false`：拒绝（`not_authorized`）。

审计动作：`login.success`（成功时由 `(*api.Server).StartSession` 写入，本包不写）、`login.oidc`（成功，另记登录方式）、`login.oidc_fail`（失败，`detail.reason` 为上表的值）、`user.oidc_create`、`user.oidc_role`、`user.oidc_link`。

已核对的库接口（pkg.go.dev，go-oidc v3 与 x/oauth2）：

```go
// github.com/coreos/go-oidc/v3/oidc
func NewProvider(ctx context.Context, issuer string) (*Provider, error)
func ClientContext(ctx context.Context, client *http.Client) context.Context
func (p *Provider) Endpoint() oauth2.Endpoint
func (p *Provider) Verifier(config *Config) *IDTokenVerifier
type Config struct { ClientID string; Now func() time.Time; /* ... */ }
func (v *IDTokenVerifier) Verify(ctx context.Context, rawIDToken string) (*IDToken, error) // does NOT check the nonce
type IDToken struct { Issuer string; Audience []string; Subject string; Expiry, IssuedAt time.Time; Nonce string; /* ... */ }
func (i *IDToken) Claims(v any) error
func Nonce(nonce string) oauth2.AuthCodeOption

// golang.org/x/oauth2
type Config struct { ClientID, ClientSecret string; Endpoint Endpoint; RedirectURL string; Scopes []string }
func (c *Config) AuthCodeURL(state string, opts ...AuthCodeOption) string
func (c *Config) Exchange(ctx context.Context, code string, opts ...AuthCodeOption) (*Token, error)
func S256ChallengeOption(verifier string) AuthCodeOption
func VerifierOption(verifier string) AuthCodeOption
func (t *Token) Extra(key string) any
```

**Files:**
- Create: `hub/sso/provider.go`
- Create: `hub/sso/handlers_flow.go`
- Modify: `hub/sso/service.go`（整函数替换 `RegisterRoutes`）
- Test: `hub/sso/idp_test.go`、`hub/sso/handlers_flow_test.go`
- Modify: `proto/openapi.yaml`
- Modify: `hub/cmd/ovp-hub/serve.go`（`(*app).serve` 中 `// wire:update` 标记的上一行）

**Interfaces:**
- Consumes（第 19 节）: `api.Server.Handle`、`api.Server.HandlePublic`、`api.Server.Audit`、`store.ErrNotFound`
- Consumes（第 1 期规格 19.3，第 1 期计划 4 导出）: `func (s *api.Server) StartSession(w http.ResponseWriter, r *http.Request, userID int64) error`——经 `s.opt.StartSession`（`RegisterRoutes` 默认设为 `srv.StartSession`）调用；建会话、设 `ovp_session` Cookie（`Secure` 按 `api.IsHTTPS`）、审计 `login.success`
- Consumes（第 1 期计划 4 的 `hubtest` 行为，Task 0 Step 0.2 已核对）: `Do` 的 path 可带查询串；`Do` 接受正文非 JSON 的 302（OpenAPI 中 302 未声明 `content`）
- Consumes（Task 1）:
  - `(*store.Store).UserByOIDCSubject(ctx, subject string) (*store.OIDCUser, error)`
  - `(*store.Store).CreateOIDCUser(ctx, username, role, subject string, nowMS int64) (*store.OIDCUser, error)`
  - `(*store.Store).LinkOIDCSubject(ctx, userID int64, subject string) error`；`store.ErrSubjectInUse`
  - `(*store.Store).SyncOIDCRole(ctx, userID int64, role string) (bool, error)`
  - `store.OIDCUser{ID int64; Username, Role string; Disabled bool; Subject string; HasPassword bool}`
- Consumes（Task 3）: `Service`（`s.opt`、`s.srv`、`s.gen`、`s.provMu`、`s.prov`、`s.provIssuer`、`s.provGen`、`s.redirectURL()`）、`(*Service).Load`、`(*Service).Save`、`Settings`、`errDisabled`、`(*Service).public`；测试辅助 `newFixture`、`browserRequest`、`browse`、`findCookie`、`sessionCookie`（签名见 Task 3 的 Interfaces）
- Consumes（第 1 期计划 4，规格 19.3）: `(*hubtest.Env).Do/UserID`、`hubtest.Anonymous`、`hubtest.Origin`、`auth.RoleViewer`、`auth.RoleOperator`
- Consumes（Task 4）: `flowState`、`(*Service).newFlow/setFlowCookie/clearFlowCookie/openFlow`、`flowCookieName`、`flowTTL`、`roleFromClaims`、`usernameFromClaims`
- Produces:

```go
var errProviderUnreachable = errors.New("sso: identity provider unreachable")

// begin starts an authorization-code flow: it sets the flow cookie on w and returns
// the provider URL the browser must visit. linkUser != 0 starts an account-link flow.
// Errors: errDisabled (404 oidc_disabled) or an error wrapping errProviderUnreachable.
func (s *Service) begin(w http.ResponseWriter, r *http.Request, linkUser int64) (string, error)

// Test helpers in package sso (files *_test.go), used again by Task 6:
type flowFixture struct { e *hubtest.Env; svc *Service; idp *testIDP }
func newFlowFixture(t *testing.T, mut func(*Settings)) *flowFixture
func (f *flowFixture) start(t *testing.T) (authURL string, flowCookie *http.Cookie)             // sent with Do: contract-checked
func (f *flowFixture) callback(t *testing.T, q url.Values, flowCookie *http.Cookie) *httptest.ResponseRecorder // sent with browse
func (f *flowFixture) login(t *testing.T) *httptest.ResponseRecorder // start + Authorize + callback
func redirectTo(t *testing.T, status int, h http.Header) *url.URL    // asserts 302 and parses Location
func wantLoginError(t *testing.T, status int, h http.Header, code string)
func (p *testIDP) Authorize(authURL string) (code, state string)     // plays browser + provider login
func (p *testIDP) Configure(fn func(p *testIDP))                     // change Subject, Claims, ForceNonce safely
```

- [ ] **Step 5.1: 写测试内的最小 OIDC 提供方**

创建 `hub/sso/idp_test.go`：

```go
package sso

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// testIDP is a minimal OpenID Connect provider: discovery document, JWKS and a
// token endpoint that signs ID tokens with a test RSA key. The authorization
// endpoint is played by Authorize, which stands in for the browser and the
// provider's login page.
type testIDP struct {
	t            *testing.T
	srv          *httptest.Server
	key          *rsa.PrivateKey
	clk          clock.Clock
	clientID     string
	clientSecret string

	mu         sync.Mutex
	grants     map[string]idpGrant
	tokenCalls int
	Subject    string
	Claims     map[string]any
	ForceNonce string // when set, ID tokens carry this nonce instead of the requested one
}

type idpGrant struct{ nonce, challenge, redirectURI string }

func newTestIDP(t *testing.T, clk clock.Clock) *testIDP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	p := &testIDP{
		t: t, key: key, clk: clk,
		clientID: "ovp", clientSecret: "s3cr3t-value",
		grants:  map[string]idpGrant{},
		Subject: "sub-alice",
		Claims:  map[string]any{"preferred_username": "alice", "email": "alice@example.com"},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", p.discovery)
	mux.HandleFunc("GET /jwks", p.jwks)
	mux.HandleFunc("POST /token", p.token)
	p.srv = httptest.NewServer(mux)
	t.Cleanup(p.srv.Close)
	return p
}

func (p *testIDP) Issuer() string { return p.srv.URL }

// Configure changes the provider's behaviour under its lock.
func (p *testIDP) Configure(fn func(p *testIDP)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	fn(p)
}

func (p *testIDP) TokenCalls() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.tokenCalls
}

func idpJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (p *testIDP) discovery(w http.ResponseWriter, _ *http.Request) {
	idpJSON(w, http.StatusOK, map[string]any{
		"issuer":                                p.srv.URL,
		"authorization_endpoint":                p.srv.URL + "/authorize",
		"token_endpoint":                        p.srv.URL + "/token",
		"jwks_uri":                              p.srv.URL + "/jwks",
		"response_types_supported":              []string{"code"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
		"code_challenge_methods_supported":      []string{"S256"},
	})
}

func (p *testIDP) jwks(w http.ResponseWriter, _ *http.Request) {
	idpJSON(w, http.StatusOK, map[string]any{"keys": []map[string]string{{
		"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "k1",
		"n": base64.RawURLEncoding.EncodeToString(p.key.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(p.key.E)).Bytes()),
	}}})
}

// Authorize validates the authorization request the hub built and returns the
// code and state the provider would send back to the redirect URI.
func (p *testIDP) Authorize(authURL string) (code, state string) {
	p.t.Helper()
	u, err := url.Parse(authURL)
	if err != nil {
		p.t.Fatalf("authorization URL: %v", err)
	}
	if got := u.Scheme + "://" + u.Host + u.Path; got != p.srv.URL+"/authorize" {
		p.t.Fatalf("authorization endpoint = %s", got)
	}
	q := u.Query()
	if q.Get("response_type") != "code" || q.Get("client_id") != p.clientID {
		p.t.Fatalf("authorization request = %v", q)
	}
	if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
		p.t.Fatalf("PKCE parameters missing: %v", q)
	}
	if q.Get("state") == "" || q.Get("nonce") == "" {
		p.t.Fatalf("state or nonce missing: %v", q)
	}
	if !slices.Contains(strings.Fields(q.Get("scope")), "openid") {
		p.t.Fatalf("scope = %q", q.Get("scope"))
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	code = fmt.Sprintf("code-%d", len(p.grants)+p.tokenCalls+1)
	p.grants[code] = idpGrant{
		nonce:       q.Get("nonce"),
		challenge:   q.Get("code_challenge"),
		redirectURI: q.Get("redirect_uri"),
	}
	return code, q.Get("state")
}

func (p *testIDP) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		idpJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	// x/oauth2 sends client credentials either as HTTP Basic (URL-encoded) or in the form.
	id, sec, ok := r.BasicAuth()
	if ok {
		id, _ = url.QueryUnescape(id)
		sec, _ = url.QueryUnescape(sec)
	} else {
		id, sec = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	if id != p.clientID || sec != p.clientSecret {
		idpJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_client"})
		return
	}

	p.mu.Lock()
	p.tokenCalls++
	code := r.PostForm.Get("code")
	g, found := p.grants[code]
	delete(p.grants, code)
	subject, forceNonce := p.Subject, p.ForceNonce
	extra := map[string]any{}
	for k, v := range p.Claims {
		extra[k] = v
	}
	p.mu.Unlock()

	sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	if r.PostForm.Get("grant_type") != "authorization_code" || !found ||
		r.PostForm.Get("redirect_uri") != g.redirectURI ||
		base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge {
		idpJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
		return
	}

	nonce := g.nonce
	if forceNonce != "" {
		nonce = forceNonce
	}
	now := p.clk.Now()
	claims := map[string]any{
		"iss": p.srv.URL, "sub": subject, "aud": p.clientID,
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
		"nonce": nonce,
	}
	for k, v := range extra {
		claims[k] = v
	}
	idpJSON(w, http.StatusOK, map[string]any{
		"access_token": "test-access-token",
		"token_type":   "Bearer",
		"expires_in":   300,
		"id_token":     p.sign(claims),
	})
}

// sign builds an RS256 JWT by hand (header.payload.signature, base64url without padding).
func (p *testIDP) sign(claims map[string]any) string {
	enc := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			panic(err)
		}
		return base64.RawURLEncoding.EncodeToString(b)
	}
	input := enc(map[string]string{"alg": "RS256", "kid": "k1", "typ": "JWT"}) + "." + enc(claims)
	sum := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, p.key, crypto.SHA256, sum[:])
	if err != nil {
		panic(err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}
```

- [ ] **Step 5.2: 追加 OpenAPI 描述**

先于测试写入（`Do` 按它校验）。两个操作都是公开的：写 `security: []`，不带 `x-min-role`。

在 `proto/openapi.yaml` 的 `paths:` 下追加：

```yaml
  /api/v1/auth/oidc/start:
    get:
      operationId: startOIDCLogin
      tags: [auth]
      summary: Begin OIDC sign-in (browser navigation, not fetch)
      description: >-
        Sets the short-lived ovp_oidc cookie and redirects to the identity provider.
        If the provider cannot be reached it redirects to /login?oidc_error=provider_error.
        Returns 404 oidc_disabled when OIDC is not enabled.
      security: []
      responses:
        "302":
          description: Redirect to the identity provider
          headers:
            Location:
              schema:
                type: string
        default:
          description: Error
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Error"
  /api/v1/auth/oidc/callback:
    get:
      operationId: finishOIDCLogin
      tags: [auth]
      summary: OIDC redirect URI
      description: >-
        Always answers a browser navigation with a redirect.
        Sign-in success: /. Sign-in failure: /login?oidc_error=CODE.
        Link success: /account?oidc_linked=1. Link failure: /account?oidc_error=CODE.
        CODE is one of flow_expired, state_mismatch, provider_error, invalid_token,
        nonce_mismatch, not_authorized, account_disabled, subject_in_use.
        Returns 404 oidc_disabled when OIDC is not enabled.
      security: []
      parameters:
        - name: code
          in: query
          schema:
            type: string
        - name: state
          in: query
          schema:
            type: string
        - name: error
          in: query
          schema:
            type: string
        - name: error_description
          in: query
          schema:
            type: string
      responses:
        "302":
          description: Redirect back to the panel
          headers:
            Location:
              schema:
                type: string
        default:
          description: Error
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Error"
```

- [ ] **Step 5.3: 写失败的流程测试**

请求怎么发（辅助函数见 Task 3 的 `fixture_test.go`）：

- `start` 不需要任何凭据或 Cookie，用 `f.e.Do(hubtest.Anonymous, ...)` 发出，响应由 `Do` 按 `openapi.yaml` 校验；流程 Cookie 从 `Response.Header` 里取。
- `callback` 要带流程 Cookie，`Do` 带不了，用 `browse` 发出（不做契约校验）。`callback` 的契约校验由两个不带 Cookie 的用例完成：`TestOIDC_FlowCookieMissingOrExpired`（302）和 `TestOIDC_DisabledReturns404`（404）。
- 需要已有用户时用 `hubtest.New` 建好的 `viewer`、`operator`（`f.e.UserID(role)`），不再自己插用户。

创建 `hub/sso/handlers_flow_test.go`：

```go
package sso

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

type flowFixture struct {
	e   *hubtest.Env
	svc *Service
	idp *testIDP
}

// newFlowFixture enables OIDC against a fresh test provider. mut may adjust the settings.
func newFlowFixture(t *testing.T, mut func(*Settings)) *flowFixture {
	t.Helper()
	var idp *testIDP
	e, svc := newFixture(t, hubtest.Origin, func(o *Options) {
		idp = newTestIDP(t, o.Clock)
		o.HTTPClient = idp.srv.Client()
	})
	cfg := Settings{Enabled: true, Issuer: idp.Issuer(), ClientID: idp.clientID, ClientSecret: idp.clientSecret}
	if mut != nil {
		mut(&cfg)
	}
	if err := svc.Save(context.Background(), cfg); err != nil {
		t.Fatalf("save settings: %v", err)
	}
	return &flowFixture{e: e, svc: svc, idp: idp}
}

// redirectTo asserts a 302 and parses Location. It takes the status and the
// header so that it works for both hubtest.Response and httptest.ResponseRecorder.
func redirectTo(t *testing.T, status int, h http.Header) *url.URL {
	t.Helper()
	if status != http.StatusFound {
		t.Fatalf("status = %d, want 302 (Location %q)", status, h.Get("Location"))
	}
	u, err := url.Parse(h.Get("Location"))
	if err != nil {
		t.Fatalf("Location: %v", err)
	}
	return u
}

// start requests /start without credentials. Do checks the response against openapi.yaml.
func (f *flowFixture) start(t *testing.T) (string, *http.Cookie) {
	t.Helper()
	resp := f.e.Do(hubtest.Anonymous, http.MethodGet, "/api/v1/auth/oidc/start", nil)
	loc := redirectTo(t, resp.Status, resp.Header)
	ck := findCookie(resp.Header, flowCookieName)
	if ck == nil {
		t.Fatal("start did not set the flow cookie")
	}
	return loc.String(), ck
}

// callback plays the provider's redirect back to the hub, with the flow cookie
// the browser would send (nil sends none).
func (f *flowFixture) callback(t *testing.T, q url.Values, flowCookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	return browse(t, f.e, http.MethodGet, "/api/v1/auth/oidc/callback?"+q.Encode(), nil, flowCookie)
}

// login runs a whole sign-in: start, the provider's login page, callback.
func (f *flowFixture) login(t *testing.T) *httptest.ResponseRecorder {
	t.Helper()
	authURL, ck := f.start(t)
	code, state := f.idp.Authorize(authURL)
	return f.callback(t, url.Values{"code": {code}, "state": {state}}, ck)
}

func (f *flowFixture) linkedUsers(t *testing.T) int {
	t.Helper()
	var n int
	if err := f.e.Store.Reader().QueryRow(`SELECT COUNT(*) FROM users WHERE oidc_subject <> ''`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (f *flowFixture) audits(t *testing.T, action string) int {
	t.Helper()
	if err := f.e.Store.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := f.e.Store.Reader().QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = ?`, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// wantLoginError asserts a failed sign-in: redirect to /login with the code and no session.
func wantLoginError(t *testing.T, status int, h http.Header, code string) {
	t.Helper()
	u := redirectTo(t, status, h)
	if u.Scheme+"://"+u.Host+u.Path != hubtest.Origin+"/login" || u.Query().Get("oidc_error") != code {
		t.Fatalf("Location = %s, want %s/login?oidc_error=%s", u, hubtest.Origin, code)
	}
	if sessionCookie(h) != nil {
		t.Fatal("a session was created on a failed sign-in")
	}
}

func TestOIDC_StartRedirectsWithPKCEStateNonce(t *testing.T) {
	f := newFlowFixture(t, func(s *Settings) { s.Scopes = "openid email" })
	authURL, ck := f.start(t)
	u, _ := url.Parse(authURL)
	q := u.Query()
	if !strings.HasPrefix(authURL, f.idp.Issuer()+"/authorize?") {
		t.Fatalf("auth URL = %s", authURL)
	}
	if q.Get("redirect_uri") != hubtest.Origin+"/api/v1/auth/oidc/callback" {
		t.Fatalf("redirect_uri = %q", q.Get("redirect_uri"))
	}
	if q.Get("scope") != "openid email" || q.Get("code_challenge_method") != "S256" ||
		len(q.Get("code_challenge")) != 43 || q.Get("client_id") != "ovp" {
		t.Fatalf("query = %v", q)
	}
	flow, err := f.svc.openFlow(ck.Value)
	if err != nil {
		t.Fatal(err)
	}
	if flow.State != q.Get("state") || flow.Nonce != q.Get("nonce") || flow.LinkUser != 0 {
		t.Fatalf("cookie and URL disagree: %+v vs %v", flow, q)
	}
	if strings.Contains(authURL, flow.Verifier) {
		t.Fatal("the PKCE verifier leaked into the authorization URL")
	}
	// hubtest sends plain-HTTP requests, so api.IsHTTPS is false and the cookie is not Secure.
	if ck.Secure {
		t.Fatal("flow cookie is Secure on a plain-HTTP request")
	}
}

func TestOIDC_FullFlow_AutoCreateAndRoleSync(t *testing.T) {
	ctx := context.Background()
	f := newFlowFixture(t, func(s *Settings) {
		s.AutoCreate = true
		s.DefaultRole = "viewer"
		s.RoleClaim = "groups"
		s.RoleMap = map[string]string{"ovp-ops": "operator", "ovp-admins": "admin"}
	})
	f.idp.Configure(func(p *testIDP) { p.Claims["groups"] = []any{"staff", "ovp-ops"} })
	loginsBefore := f.audits(t, "login.success")

	rec := f.login(t)
	if u := redirectTo(t, rec.Code, rec.Header()); u.String() != hubtest.Origin+"/" {
		t.Fatalf("Location = %s, want %s/", u, hubtest.Origin)
	}
	sess := sessionCookie(rec.Header())
	if sess == nil {
		t.Fatal("no ovp_session cookie after a successful sign-in")
	}
	if c := findCookie(rec.Header(), flowCookieName); c == nil || c.MaxAge >= 0 {
		t.Fatalf("flow cookie not cleared: %+v", c)
	}

	u, err := f.e.Store.UserByOIDCSubject(ctx, "sub-alice")
	if err != nil || u.Username != "alice" || u.Role != "operator" {
		t.Fatalf("created user = %+v, %v", u, err)
	}

	// The session works on a phase-1 route.
	me := browse(t, f.e, http.MethodGet, "/api/v1/me", nil, sess)
	if me.Code != http.StatusOK || !strings.Contains(me.Body.String(), `"alice"`) {
		t.Fatalf("/me with the new session = %d %s", me.Code, me.Body)
	}

	// Second sign-in: same user, role follows the claim.
	f.idp.Configure(func(p *testIDP) { p.Claims["groups"] = []any{"ovp-admins"} })
	if rec := f.login(t); sessionCookie(rec.Header()) == nil {
		t.Fatalf("second sign-in failed: %s", rec.Header().Get("Location"))
	}
	if n := f.linkedUsers(t); n != 1 {
		t.Fatalf("linked users = %d, want 1", n)
	}
	u, _ = f.e.Store.UserByOIDCSubject(ctx, "sub-alice")
	if u.Role != "admin" {
		t.Fatalf("role after sync = %q, want admin", u.Role)
	}

	// A claim with no mapped value keeps the current role.
	f.idp.Configure(func(p *testIDP) { p.Claims["groups"] = []any{"staff"} })
	f.login(t)
	u, _ = f.e.Store.UserByOIDCSubject(ctx, "sub-alice")
	if u.Role != "admin" {
		t.Fatalf("role after unmapped claim = %q, want admin", u.Role)
	}

	if n := f.audits(t, "login.oidc"); n != 3 {
		t.Fatalf("login.oidc audit rows = %d, want 3", n)
	}
	// Sessions come from (*api.Server).StartSession, which audits login.success.
	if n := f.audits(t, "login.success") - loginsBefore; n != 3 {
		t.Fatalf("new login.success audit rows = %d, want 3", n)
	}
	if n := f.audits(t, "user.oidc_create"); n != 1 {
		t.Fatalf("user.oidc_create audit rows = %d, want 1", n)
	}
}

func TestOIDC_AutoCreateUsesDefaultRole(t *testing.T) {
	f := newFlowFixture(t, func(s *Settings) { s.AutoCreate = true; s.DefaultRole = "operator" })
	if rec := f.login(t); sessionCookie(rec.Header()) == nil {
		t.Fatal("sign-in failed")
	}
	u, err := f.e.Store.UserByOIDCSubject(context.Background(), "sub-alice")
	if err != nil || u.Role != "operator" || u.HasPassword {
		t.Fatalf("user = %+v, %v", u, err)
	}
}

func TestOIDC_ExistingLinkedUser(t *testing.T) {
	ctx := context.Background()
	f := newFlowFixture(t, nil) // auto_create off
	operator := f.e.UserID(auth.RoleOperator)
	if err := f.e.Store.LinkOIDCSubject(ctx, operator, "sub-alice"); err != nil {
		t.Fatal(err)
	}
	rec := f.login(t)
	sess := sessionCookie(rec.Header())
	if sess == nil {
		t.Fatalf("sign-in failed: %s", rec.Header().Get("Location"))
	}
	// The session belongs to the linked user; nobody was created.
	if me := browse(t, f.e, http.MethodGet, "/api/v1/me", nil, sess); me.Code != http.StatusOK ||
		!strings.Contains(me.Body.String(), `"operator"`) || strings.Contains(me.Body.String(), `"alice"`) {
		t.Fatalf("/me = %d %s", me.Code, me.Body)
	}
	if n := f.linkedUsers(t); n != 1 {
		t.Fatalf("linked users = %d, want 1", n)
	}
}

func TestOIDC_StateMismatch(t *testing.T) {
	f := newFlowFixture(t, func(s *Settings) { s.AutoCreate = true })
	authURL, ck := f.start(t)
	code, _ := f.idp.Authorize(authURL)
	rec := f.callback(t, url.Values{"code": {code}, "state": {"attacker-chosen"}}, ck)
	wantLoginError(t, rec.Code, rec.Header(), "state_mismatch")
	if f.idp.TokenCalls() != 0 {
		t.Fatal("the code was exchanged despite the state mismatch")
	}
	if f.linkedUsers(t) != 0 {
		t.Fatal("a user was created")
	}
	if n := f.audits(t, "login.oidc_fail"); n != 1 {
		t.Fatalf("login.oidc_fail audit rows = %d, want 1", n)
	}
}

func TestOIDC_NonceMismatch(t *testing.T) {
	f := newFlowFixture(t, func(s *Settings) { s.AutoCreate = true })
	f.idp.Configure(func(p *testIDP) { p.ForceNonce = "replayed-nonce" })
	rec := f.login(t)
	wantLoginError(t, rec.Code, rec.Header(), "nonce_mismatch")
	if f.linkedUsers(t) != 0 {
		t.Fatal("a user was created from a token with the wrong nonce")
	}
}

func TestOIDC_UnauthorizedUser(t *testing.T) {
	f := newFlowFixture(t, nil) // auto_create off, nobody linked
	rec := f.login(t)
	wantLoginError(t, rec.Code, rec.Header(), "not_authorized")
	if f.linkedUsers(t) != 0 {
		t.Fatal("a user was created although auto_create is off")
	}
}

func TestOIDC_DisabledUser(t *testing.T) {
	ctx := context.Background()
	f := newFlowFixture(t, func(s *Settings) { s.AutoCreate = true })
	f.login(t)
	u, err := f.e.Store.UserByOIDCSubject(ctx, "sub-alice")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.e.Store.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE users SET disabled = 1 WHERE id = ?`, u.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	rec := f.login(t)
	wantLoginError(t, rec.Code, rec.Header(), "account_disabled")
}

func TestOIDC_FlowCookieMissingOrExpired(t *testing.T) {
	f := newFlowFixture(t, func(s *Settings) { s.AutoCreate = true })

	// No cookie at all. Sent with Do, so this is also the contract check of the
	// callback's 302 answer.
	authURL, _ := f.start(t)
	code, state := f.idp.Authorize(authURL)
	q := url.Values{"code": {code}, "state": {state}}
	resp := f.e.Do(hubtest.Anonymous, http.MethodGet, "/api/v1/auth/oidc/callback?"+q.Encode(), nil)
	wantLoginError(t, resp.Status, resp.Header, "flow_expired")

	// A cookie older than flowTTL.
	authURL, ck := f.start(t)
	code, state = f.idp.Authorize(authURL)
	f.e.Clock.Advance(flowTTL + time.Second)
	rec := f.callback(t, url.Values{"code": {code}, "state": {state}}, ck)
	wantLoginError(t, rec.Code, rec.Header(), "flow_expired")
}

func TestOIDC_ProviderReportsError(t *testing.T) {
	f := newFlowFixture(t, func(s *Settings) { s.AutoCreate = true })
	authURL, ck := f.start(t)
	_, state := f.idp.Authorize(authURL)
	rec := f.callback(t, url.Values{"error": {"access_denied"}, "state": {state}}, ck)
	wantLoginError(t, rec.Code, rec.Header(), "provider_error")
}

func TestOIDC_ReplayedCode(t *testing.T) {
	f := newFlowFixture(t, func(s *Settings) { s.AutoCreate = true })
	authURL, ck := f.start(t)
	code, state := f.idp.Authorize(authURL)
	q := url.Values{"code": {code}, "state": {state}}
	if first := f.callback(t, q, ck); sessionCookie(first.Header()) == nil {
		t.Fatal("first use failed")
	}
	second := f.callback(t, q, ck)
	wantLoginError(t, second.Code, second.Header(), "provider_error") // the provider rejects a used code
}

func TestOIDC_ProviderUnreachable(t *testing.T) {
	f := newFlowFixture(t, nil)
	f.idp.srv.Close() // discovery now fails immediately (connection refused)
	resp := f.e.Do(hubtest.Anonymous, http.MethodGet, "/api/v1/auth/oidc/start", nil)
	wantLoginError(t, resp.Status, resp.Header, "provider_error")
}

func TestOIDC_DisabledReturns404(t *testing.T) {
	e, _ := newFixture(t, hubtest.Origin, nil) // settings never saved: disabled
	for _, path := range []string{"/api/v1/auth/oidc/start", "/api/v1/auth/oidc/callback?code=x&state=y"} {
		resp := e.Do(hubtest.Anonymous, http.MethodGet, path, nil)
		if resp.Status != http.StatusNotFound || resp.ErrorCode() != "oidc_disabled" {
			t.Fatalf("%s = %d %s", path, resp.Status, resp.Body)
		}
	}
}

func TestOIDC_LinkFlow(t *testing.T) {
	ctx := context.Background()
	f := newFlowFixture(t, nil)
	viewer := f.e.UserID(auth.RoleViewer)

	// Start a link flow for a user directly; Task 6 exposes this through POST /api/v1/me/oidc/link.
	startLink := func(userID int64) (string, *http.Cookie) {
		rec := httptest.NewRecorder()
		authURL, err := f.svc.begin(rec, browserRequest(t, http.MethodPost, "/api/v1/me/oidc/link", nil), userID)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		return authURL, findCookie(rec.Header(), flowCookieName)
	}

	authURL, ck := startLink(viewer)
	code, state := f.idp.Authorize(authURL)
	rec := f.callback(t, url.Values{"code": {code}, "state": {state}}, ck)
	u := redirectTo(t, rec.Code, rec.Header())
	if u.Path != "/account" || u.Query().Get("oidc_linked") != "1" {
		t.Fatalf("Location = %s", u)
	}
	if sessionCookie(rec.Header()) != nil {
		t.Fatal("linking must not create a session")
	}
	got, err := f.e.Store.UserByOIDCSubject(ctx, "sub-alice")
	if err != nil || got.ID != viewer {
		t.Fatalf("linked user = %+v, %v", got, err)
	}

	// The same identity cannot be linked to a second user.
	authURL, ck = startLink(f.e.UserID(auth.RoleOperator))
	code, state = f.idp.Authorize(authURL)
	rec = f.callback(t, url.Values{"code": {code}, "state": {state}}, ck)
	u = redirectTo(t, rec.Code, rec.Header())
	if u.Path != "/account" || u.Query().Get("oidc_error") != "subject_in_use" {
		t.Fatalf("Location = %s", u)
	}
}
```

- [ ] **Step 5.4: 运行测试确认失败**

Run: `go test ./hub/sso -run TestOIDC 2>&1 | head -n 8`
Expected: 编译失败，含 `f.svc.begin undefined`。

- [ ] **Step 5.5: 写 `provider.go`**

创建 `hub/sso/provider.go`：

```go
package sso

import (
	"context"
	"strings"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// provider returns the discovered provider for issuer, fetching the discovery
// document on first use and again after the settings change.
func (s *Service) provider(issuer string) (*oidc.Provider, error) {
	gen := s.gen.Load()
	s.provMu.Lock()
	defer s.provMu.Unlock()
	if s.prov != nil && s.provIssuer == issuer && s.provGen == gen {
		return s.prov, nil
	}
	// context.Background on purpose: the provider keeps this context for later
	// JWKS fetches, so it must not be tied to one request. The HTTP client's
	// timeout bounds every call.
	p, err := oidc.NewProvider(oidc.ClientContext(context.Background(), s.opt.HTTPClient), issuer)
	if err != nil {
		return nil, err
	}
	s.prov, s.provIssuer, s.provGen = p, issuer, gen
	return p, nil
}

func (s *Service) oauthConfig(cfg Settings, p *oidc.Provider) *oauth2.Config {
	return &oauth2.Config{
		ClientID:     cfg.ClientID,
		ClientSecret: cfg.ClientSecret,
		Endpoint:     p.Endpoint(),
		RedirectURL:  s.redirectURL(),
		Scopes:       strings.Fields(cfg.Scopes),
	}
}
```

- [ ] **Step 5.6: 写 `handlers_flow.go`**

`handleStart`、`handleCallback` 是公开路由的处理器，经 Task 3 的 `s.public` 包装后交给 `HandlePublic`：返回 `errDisabled` 得到 `404 oidc_disabled`，返回其他错误得到 `500 internal`。所以这个文件不使用 `api.Error`。

创建 `hub/sso/handlers_flow.go`：

```go
package sso

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/tsix2019/omniviewplus/hub/store"
)

var errProviderUnreachable = errors.New("sso: identity provider unreachable")

// begin starts an authorization-code flow: it sets the flow cookie on w and returns
// the provider URL the browser must visit. linkUser != 0 starts an account-link flow.
// It returns errDisabled while OIDC is off and an error wrapping
// errProviderUnreachable when discovery fails.
func (s *Service) begin(w http.ResponseWriter, r *http.Request, linkUser int64) (string, error) {
	cfg, err := s.Load(r.Context())
	if err != nil {
		return "", err
	}
	if !cfg.Enabled || s.opt.PublicURL == "" {
		return "", errDisabled
	}
	p, err := s.provider(cfg.Issuer)
	if err != nil {
		return "", fmt.Errorf("%w: %v", errProviderUnreachable, err)
	}
	flow, err := s.newFlow(linkUser)
	if err != nil {
		return "", err
	}
	if err := s.setFlowCookie(w, r, flow); err != nil {
		return "", err
	}
	return s.oauthConfig(cfg, p).AuthCodeURL(flow.State,
		oidc.Nonce(flow.Nonce),
		oauth2.S256ChallengeOption(flow.Verifier)), nil
}

// fail ends a browser flow: it records the reason and sends the browser back to
// the panel page that shows it. The detailed cause only goes to the log.
func (s *Service) fail(w http.ResponseWriter, r *http.Request, page, code string, cause error) error {
	slog.Warn("oidc sign-in failed", "reason", code, "err", cause)
	s.srv.Audit(r, "login.oidc_fail", "oidc", map[string]any{"reason": code})
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, s.opt.PublicURL+page+"?oidc_error="+code, http.StatusFound)
	return nil
}

// GET /api/v1/auth/oidc/start (public)
func (s *Service) handleStart(w http.ResponseWriter, r *http.Request) error {
	authURL, err := s.begin(w, r, 0)
	if errors.Is(err, errProviderUnreachable) {
		return s.fail(w, r, "/login", "provider_error", err)
	}
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, authURL, http.StatusFound)
	return nil
}

// GET /api/v1/auth/oidc/callback (public)
func (s *Service) handleCallback(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	cfg, err := s.Load(ctx)
	if err != nil {
		return err
	}
	if !cfg.Enabled || s.opt.PublicURL == "" {
		return errDisabled
	}

	ck, err := r.Cookie(flowCookieName)
	if err != nil {
		return s.fail(w, r, "/login", "flow_expired", err)
	}
	s.clearFlowCookie(w, r) // one attempt per cookie, whatever the outcome
	flow, err := s.openFlow(ck.Value)
	if err != nil {
		return s.fail(w, r, "/login", "flow_expired", err)
	}
	page := "/login"
	if flow.LinkUser != 0 {
		page = "/account"
	}

	q := r.URL.Query()
	if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(flow.State)) != 1 {
		return s.fail(w, r, page, "state_mismatch", nil)
	}
	if e := q.Get("error"); e != "" {
		return s.fail(w, r, page, "provider_error", fmt.Errorf("%s: %s", e, q.Get("error_description")))
	}
	code := q.Get("code")
	if code == "" {
		return s.fail(w, r, page, "provider_error", errors.New("callback without code"))
	}

	p, err := s.provider(cfg.Issuer)
	if err != nil {
		return s.fail(w, r, page, "provider_error", err)
	}
	// oidc.ClientContext makes both the token exchange and the JWKS fetch use our client.
	cctx := oidc.ClientContext(ctx, s.opt.HTTPClient)
	tok, err := s.oauthConfig(cfg, p).Exchange(cctx, code, oauth2.VerifierOption(flow.Verifier))
	if err != nil {
		return s.fail(w, r, page, "provider_error", err)
	}
	rawID, _ := tok.Extra("id_token").(string)
	if rawID == "" {
		return s.fail(w, r, page, "invalid_token", errors.New("token response without id_token"))
	}
	idt, err := p.Verifier(&oidc.Config{ClientID: cfg.ClientID, Now: s.opt.Clock.Now}).Verify(cctx, rawID)
	if err != nil {
		return s.fail(w, r, page, "invalid_token", err)
	}
	// go-oidc does not compare the nonce; that is the caller's job.
	if subtle.ConstantTimeCompare([]byte(idt.Nonce), []byte(flow.Nonce)) != 1 {
		return s.fail(w, r, page, "nonce_mismatch", nil)
	}
	var claims map[string]any
	if err := idt.Claims(&claims); err != nil {
		return s.fail(w, r, page, "invalid_token", err)
	}

	if flow.LinkUser != 0 {
		return s.finishLink(w, r, flow.LinkUser, idt.Subject)
	}
	return s.finishLogin(w, r, cfg, idt.Subject, claims)
}

func (s *Service) finishLogin(w http.ResponseWriter, r *http.Request, cfg Settings, subject string, claims map[string]any) error {
	ctx := r.Context()
	mapped, matched := roleFromClaims(claims, cfg.RoleClaim, cfg.RoleMap)

	u, err := s.opt.Store.UserByOIDCSubject(ctx, subject)
	switch {
	case errors.Is(err, store.ErrNotFound):
		if !cfg.AutoCreate {
			return s.fail(w, r, "/login", "not_authorized", fmt.Errorf("no user is linked to subject %q", subject))
		}
		role := cfg.DefaultRole
		if matched {
			role = mapped
		}
		u, err = s.opt.Store.CreateOIDCUser(ctx, usernameFromClaims(claims, subject), role, subject, s.opt.Clock.Now().UnixMilli())
		if err != nil {
			return err
		}
		s.srv.Audit(r, "user.oidc_create", u.Username, map[string]any{"role": u.Role})
	case err != nil:
		return err
	default:
		if u.Disabled {
			return s.fail(w, r, "/login", "account_disabled", fmt.Errorf("user %q is disabled", u.Username))
		}
		if matched && mapped != u.Role {
			changed, err := s.opt.Store.SyncOIDCRole(ctx, u.ID, mapped)
			if err != nil {
				return err
			}
			if changed {
				s.srv.Audit(r, "user.oidc_role", u.Username, map[string]any{"from": u.Role, "to": mapped})
			}
		}
	}

	// (*api.Server).StartSession (spec 19.3) creates the session, sets the
	// ovp_session cookie (Secure per api.IsHTTPS), updates the last login time
	// and audits login.success. login.oidc additionally records the sign-in method.
	if err := s.opt.StartSession(w, r, u.ID); err != nil {
		return err
	}
	s.srv.Audit(r, "login.oidc", u.Username, map[string]any{})
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, s.opt.PublicURL+"/", http.StatusFound)
	return nil
}

func (s *Service) finishLink(w http.ResponseWriter, r *http.Request, userID int64, subject string) error {
	err := s.opt.Store.LinkOIDCSubject(r.Context(), userID, subject)
	switch {
	case errors.Is(err, store.ErrSubjectInUse):
		return s.fail(w, r, "/account", "subject_in_use", err)
	case errors.Is(err, store.ErrNotFound):
		return s.fail(w, r, "/account", "not_authorized", err)
	case err != nil:
		return err
	}
	s.srv.Audit(r, "user.oidc_link", fmt.Sprint(userID), map[string]any{})
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, s.opt.PublicURL+"/account?oidc_linked=1", http.StatusFound)
	return nil
}
```

- [ ] **Step 5.7: 注册路由**

在 `hub/sso/service.go` 中把 `RegisterRoutes` 整个函数替换为：

```go
// RegisterRoutes adds the sso routes to the API server. Unless Options set a
// different starter, login sessions are created by srv.StartSession (spec 19.3).
func (s *Service) RegisterRoutes(srv *api.Server) {
	s.srv = srv
	if s.opt.StartSession == nil {
		s.opt.StartSession = srv.StartSession
	}
	srv.HandlePublic("GET /api/v1/auth/providers", s.public(s.handleProviders))
	srv.HandlePublic("GET /api/v1/auth/oidc/start", s.public(s.handleStart))
	srv.HandlePublic("GET /api/v1/auth/oidc/callback", s.public(s.handleCallback))
	srv.Handle("GET /api/v1/system/oidc", auth.RoleAdmin, s.handleGetSettings)
	srv.Handle("PUT /api/v1/system/oidc", auth.RoleAdmin, s.handlePutSettings)
}
```

- [ ] **Step 5.8: 运行测试确认通过**

Run: `go mod tidy && go test ./hub/sso -run TestOIDC -v 2>&1 | grep -E "^(--- |ok|FAIL|PASS)"`
Expected: 以下 14 行 `--- PASS`，末行 `ok`：`TestOIDC_StartRedirectsWithPKCEStateNonce`、`TestOIDC_FullFlow_AutoCreateAndRoleSync`、`TestOIDC_AutoCreateUsesDefaultRole`、`TestOIDC_ExistingLinkedUser`、`TestOIDC_StateMismatch`、`TestOIDC_NonceMismatch`、`TestOIDC_UnauthorizedUser`、`TestOIDC_DisabledUser`、`TestOIDC_FlowCookieMissingOrExpired`、`TestOIDC_ProviderReportsError`、`TestOIDC_ReplayedCode`、`TestOIDC_ProviderUnreachable`、`TestOIDC_DisabledReturns404`、`TestOIDC_LinkFlow`。

Run: `go test -race ./hub/sso`
Expected: `ok`，无 `DATA RACE`。

- [ ] **Step 5.9: 接入 serve**

在 `hub/cmd/ovp-hub/serve.go` 的 `(*app).serve` 中，`// wire:update` 标记注释的**上一行**（此时 `a.api` 已在 `// wire:api` 处建好，告警路由已在 `// wire:alert` 处注册）插入下面这段。字段名是跨计划约定（Task 0 Step 0.2 第 4 项已核对），原样使用：

```go
	// sso (phase-2 plan 5): OIDC sign-in. The redirect URI is derived from
	// public_url; login sessions are created by a.api.StartSession.
	ssoSvc := sso.New(sso.Options{
		Store:     a.st,
		Secret:    a.box,
		Clock:     a.clk,
		PublicURL: a.cfg.PublicURL,
	})
	ssoSvc.RegisterRoutes(a.api)
```

并在 import 中加入 `"github.com/tsix2019/omniviewplus/hub/sso"`。

Run: `go build -tags nowebui ./hub/cmd/ovp-hub && go vet -tags nowebui ./hub/...`
Expected: 无输出。

- [ ] **Step 5.10: 提交**

```bash
git add go.mod go.sum hub/sso hub/cmd/ovp-hub proto/openapi.yaml
git commit -m "feat(sso): OIDC authorization code flow with PKCE, state and nonce"
```

---

### Task 6: 账号绑定接口与「仅管理员可用密码登录」

规格只说「按 `sub` 找用户」。`auto_create` 默认关闭，所以必须有办法把已有的本地用户和提供方身份绑定起来，否则默认配置下没有人能用 OIDC 登录（见文末「规格澄清」第 3 条）。本任务提供由已登录用户自己发起的绑定：

| 方法与路径 | 最低角色 | 说明 |
|---|---|---|
| `GET /api/v1/me/oidc` | viewer | `{"enabled": bool, "linked": bool, "can_unlink": bool}` |
| `POST /api/v1/me/oidc/link` | viewer（仅 Cookie 会话） | 写流程 Cookie，返回 `{"redirect_url": "…"}`；前端随后 `location.href = redirect_url`。用 API 令牌调用返回 `403 session_required` |
| `DELETE /api/v1/me/oidc` | viewer | 解绑，返回与 `GET` 相同的结构 |

三条路由都用 `Handle` 注册（最低角色 viewer），OpenAPI 操作带 `x-min-role: viewer`。绑定用 POST 发起，因此受第 1 期的 CSRF 校验保护（JSON 内容类型 + 来源一致），第三方页面无法替用户发起绑定。

解绑会被拒绝（`409`）的两种情况：

- `no_password`：该用户没有可用密码（由 OIDC 自动创建，`password_hash` 为 `!`），解绑后将无法登录。
- `password_login_disabled`：密码登录已限制为仅管理员，而该用户不是管理员。

`can_unlink` 为真当且仅当已绑定且不属于以上两种情况。

密码登录限制（规格 8.4：`disable_password_login` 为真时，本地密码登录只对管理员保留）：在第 1 期登录处理器中，**密码（及 TOTP）校验成功之后、建立会话之前**判断。放在校验成功之后，是为了不向未通过密码校验的请求透露账号是否存在、是不是管理员。

**Files:**
- Create: `hub/sso/handlers_me.go`
- Modify: `hub/sso/service.go`（整函数替换 `RegisterRoutes`）
- Modify: `hub/api/handlers_auth.go`（函数 `handleLogin`，A5）
- Test: `hub/sso/handlers_me_test.go`、`hub/sso/login_policy_test.go`
- Modify: `proto/openapi.yaml`

**Interfaces:**
- Consumes（第 19 节）: `auth.FromContext(ctx) (*auth.Principal, bool)`；`auth.Principal{UserID int64; Username string; Role auth.Role; ViaToken bool; ReadOnly bool}`；`auth.RoleViewer`、`auth.RoleAdmin`；`api.Error`、`api.WriteJSON`、`api.Server.Audit`
- Consumes（Task 1）: `(*store.Store).OIDCUserByID(ctx, id) (*store.OIDCUser, error)`、`(*store.Store).UnlinkOIDCSubject(ctx, userID) error`、`(*store.Store).PasswordLoginRestricted(ctx) (bool, error)`
- Consumes（Task 3）: `httpError`、`errDisabled`；测试辅助 `newFixture`、`browse`、`sessionOf`、`passwordLogin`、`sessionCookie`、`findCookie`、`errorCode`、`decodeBody`、`validSettings`
- Consumes（Task 5）: `(*Service).begin(w, r, linkUser int64) (string, error)`、`errProviderUnreachable`，测试夹具 `newFlowFixture`、`(*flowFixture).callback/login`、`redirectTo`、`(*testIDP).Authorize`
- Consumes（第 1 期计划 4，规格 19.3）: `(*hubtest.Env).Do/UserID`、`hubtest.Anonymous`、`hubtest.Password`、`hubtest.Origin`；`hubtest.New` 建好的用户 `admin`、`operator`、`viewer`
- Consumes（第 1 期计划 4，A5）: `hub/api` 包内的 `(*Server).handleLogin`（`hub/api/handlers_auth.go`）及其使用的 `s.auth.CheckLogin(ctx, username, password, code, ip string) (*store.User, error)`、`(*Server).StartSession(w, r, userID int64) error`、`s.d.Store`、`s.d.Clock`、`s.auditAs`、`s.fireSecurity`、`clientIP`、`toUserJSON`、`DecodeJSON`、`Error`、`WriteJSON`、`validate.CleanString`、`auth.LockedError`、`auth.LoginLockout`、`auth.ErrInvalidCredentials`、`auth.ErrTOTPRequired`、`auth.ErrInvalidTOTP`；`store.User{ID int64; Role string; …}`
- Produces: 上表三条路由；登录接口新增错误 `403 password_login_disabled`。

- [ ] **Step 6.1: 追加 OpenAPI 描述**

先于测试写入（`Do` 按它校验）。三个操作都需要登录，带 `x-min-role: viewer`。

在 `proto/openapi.yaml` 的 `paths:` 下追加：

```yaml
  /api/v1/me/oidc:
    get:
      operationId: getMyOIDCLink
      tags: [me]
      summary: Whether the current user is linked to an OIDC identity
      x-min-role: viewer
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/MyOIDCLink"
        default:
          description: Error
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Error"
    delete:
      operationId: unlinkMyOIDC
      tags: [me]
      summary: Remove the link between the current user and its OIDC identity
      x-min-role: viewer
      description: >-
        409 no_password when the user has no usable password; 409 password_login_disabled
        when password sign-in is limited to admins and the user is not an admin.
      responses:
        "200":
          description: The new state
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/MyOIDCLink"
        default:
          description: Error
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Error"
  /api/v1/me/oidc/link:
    post:
      operationId: linkMyOIDC
      tags: [me]
      summary: Start linking the current user to an OIDC identity
      x-min-role: viewer
      description: >-
        Cookie session only (403 session_required with an API token). Sets the ovp_oidc
        cookie; the client must then navigate to redirect_url. The provider sends the
        browser back to /account?oidc_linked=1 or /account?oidc_error=CODE.
        404 oidc_disabled when OIDC is off; 502 oidc_provider_unreachable.
      responses:
        "200":
          description: Where to send the browser
          content:
            application/json:
              schema:
                type: object
                additionalProperties: false
                required: [redirect_url]
                properties:
                  redirect_url:
                    type: string
        default:
          description: Error
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Error"
```

在 `components.schemas` 下追加：

```yaml
    MyOIDCLink:
      type: object
      additionalProperties: false
      required: [enabled, linked, can_unlink]
      properties:
        enabled:
          type: boolean
          description: OIDC sign-in is enabled on this hub.
        linked:
          type: boolean
        can_unlink:
          type: boolean
          description: False when not linked or when unlinking would lock the user out.
```

登录接口新增了一种响应。检查 `proto/openapi.yaml` 中 `POST /api/v1/auth/login` 的 `responses`：若既没有 `"403"` 也没有 `default`，追加下面这段（第 1 期计划 4 的写法是每个操作都有 `default`，那样就不需要改）：

```yaml
        "403":
          description: password_login_disabled - password sign-in is limited to admins
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Error"
```

- [ ] **Step 6.2: 写失败的测试**

用户都取自 `hubtest.New`：`viewer`、`operator` 有密码（`hubtest.Password`）和 write 令牌。能用令牌的请求走 `Do`（带契约校验）；必须是浏览器会话的请求（发起绑定）先用 `sessionOf` 经密码登录取得会话 Cookie，再用 `browse` 发出。

创建 `hub/sso/handlers_me_test.go`：

```go
package sso

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

const (
	meOIDCPath = "/api/v1/me/oidc"
	meLinkPath = "/api/v1/me/oidc/link"
)

type meOIDCBody struct {
	Enabled   bool `json:"enabled"`
	Linked    bool `json:"linked"`
	CanUnlink bool `json:"can_unlink"`
}

// meOIDC reads GET /api/v1/me/oidc with the role's API token; Do checks the contract.
func meOIDC(t *testing.T, e *hubtest.Env, role auth.Role) meOIDCBody {
	t.Helper()
	resp := e.Do(role, http.MethodGet, meOIDCPath, nil)
	if resp.Status != http.StatusOK {
		t.Fatalf("GET %s as %s = %d %s", meOIDCPath, role, resp.Status, resp.Body)
	}
	var got meOIDCBody
	resp.JSON(&got)
	return got
}

func TestMeOIDC_LinkThenSignInThenUnlink(t *testing.T) {
	ctx := context.Background()
	f := newFlowFixture(t, nil) // auto_create off
	viewer := f.e.UserID(auth.RoleViewer)

	// Not linked yet.
	if got := meOIDC(t, f.e, auth.RoleViewer); !got.Enabled || got.Linked || got.CanUnlink {
		t.Fatalf("before link = %+v", got)
	}

	// Start linking from a browser session (password login as the viewer).
	sess := sessionOf(t, f.e, auth.RoleViewer)
	rec := browse(t, f.e, http.MethodPost, meLinkPath, map[string]any{}, sess)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST link = %d %s", rec.Code, rec.Body)
	}
	body := decodeBody[map[string]string](t, rec.Body.Bytes())
	authURL := body["redirect_url"]
	if len(body) != 1 || !strings.HasPrefix(authURL, f.idp.Issuer()+"/authorize?") {
		t.Fatalf("link response = %v", body)
	}
	flowCk := findCookie(rec.Header(), flowCookieName)
	if flowCk == nil {
		t.Fatal("link did not set the flow cookie")
	}

	code, state := f.idp.Authorize(authURL)
	cb := f.callback(t, url.Values{"code": {code}, "state": {state}}, flowCk)
	if u := redirectTo(t, cb.Code, cb.Header()); u.Path != "/account" || u.Query().Get("oidc_linked") != "1" {
		t.Fatalf("callback Location = %s", u)
	}

	if got := meOIDC(t, f.e, auth.RoleViewer); !got.Linked || !got.CanUnlink {
		t.Fatalf("after link = %+v", got)
	}

	// The viewer can now sign in through the provider although auto_create is off.
	login := f.login(t)
	if sessionCookie(login.Header()) == nil {
		t.Fatalf("sign-in after link failed: %s", login.Header().Get("Location"))
	}
	if u, err := f.e.Store.UserByOIDCSubject(ctx, "sub-alice"); err != nil || u.ID != viewer {
		t.Fatalf("linked user = %+v, %v", u, err)
	}

	// Unlink.
	resp := f.e.Do(auth.RoleViewer, http.MethodDelete, meOIDCPath, nil)
	if resp.Status != http.StatusOK {
		t.Fatalf("DELETE = %d %s", resp.Status, resp.Body)
	}
	var got meOIDCBody
	resp.JSON(&got)
	if got.Linked || got.CanUnlink {
		t.Fatalf("after unlink = %+v", got)
	}
	u, _ := f.e.Store.OIDCUserByID(ctx, viewer)
	if u.Subject != "" {
		t.Fatalf("subject after unlink = %q", u.Subject)
	}
}

func TestMeOIDC_LinkNeedsBrowserSession(t *testing.T) {
	f := newFlowFixture(t, nil)
	resp := f.e.Do(auth.RoleViewer, http.MethodPost, meLinkPath, map[string]any{})
	if resp.Status != http.StatusForbidden || resp.ErrorCode() != "session_required" {
		t.Fatalf("link with API token = %d %s", resp.Status, resp.Body)
	}

	for _, c := range []struct{ method, path string }{
		{http.MethodGet, meOIDCPath},
		{http.MethodPost, meLinkPath},
		{http.MethodDelete, meOIDCPath},
	} {
		if resp := f.e.Do(hubtest.Anonymous, c.method, c.path, nil); resp.Status != http.StatusUnauthorized {
			t.Fatalf("anonymous %s %s = %d, want 401", c.method, c.path, resp.Status)
		}
	}
}

func TestMeOIDC_LinkWhenDisabled(t *testing.T) {
	e, _ := newFixture(t, hubtest.Origin, nil) // OIDC never enabled
	sess := sessionOf(t, e, auth.RoleViewer)
	out := browse(t, e, http.MethodPost, meLinkPath, map[string]any{}, sess)
	if out.Code != http.StatusNotFound || errorCode(out) != "oidc_disabled" {
		t.Fatalf("link while disabled = %d %s", out.Code, out.Body)
	}
	if got := meOIDC(t, e, auth.RoleViewer); got.Enabled || got.Linked {
		t.Fatalf("GET while disabled = %+v", got)
	}
}

func TestMeOIDC_UnlinkRefusedWhenItWouldLockOut(t *testing.T) {
	ctx := context.Background()

	// A user created by OIDC has no password: unlink is refused. That user has
	// no API token, so these two requests use its browser session.
	f := newFlowFixture(t, func(s *Settings) { s.AutoCreate = true })
	sess := sessionCookie(f.login(t).Header())
	if sess == nil {
		t.Fatal("sign-in failed")
	}
	rec := browse(t, f.e, http.MethodGet, meOIDCPath, nil, sess)
	if got := decodeBody[meOIDCBody](t, rec.Body.Bytes()); !got.Linked || got.CanUnlink {
		t.Fatalf("oidc-only user = %+v", got)
	}
	rec = browse(t, f.e, http.MethodDelete, meOIDCPath, map[string]any{}, sess)
	if rec.Code != http.StatusConflict || errorCode(rec) != "no_password" {
		t.Fatalf("unlink oidc-only user = %d %s", rec.Code, rec.Body)
	}

	// A non-admin with a password cannot unlink while password login is admin-only.
	// The operator's token is enough here, so Do also checks the 409 against the contract.
	f = newFlowFixture(t, func(s *Settings) { s.DisablePasswordLogin = true })
	if err := f.e.Store.LinkOIDCSubject(ctx, f.e.UserID(auth.RoleOperator), "sub-alice"); err != nil {
		t.Fatal(err)
	}
	if got := meOIDC(t, f.e, auth.RoleOperator); !got.Linked || got.CanUnlink {
		t.Fatalf("operator under admin-only password login = %+v", got)
	}
	resp := f.e.Do(auth.RoleOperator, http.MethodDelete, meOIDCPath, nil)
	if resp.Status != http.StatusConflict || resp.ErrorCode() != "password_login_disabled" {
		t.Fatalf("unlink under admin-only password login = %d %s", resp.Status, resp.Body)
	}
}
```

创建 `hub/sso/login_policy_test.go`（`passwordLogin` 经 `Do` 发出，所以登录接口的每个响应，包括新增的 `403 password_login_disabled`，都按 `openapi.yaml` 校验）：

```go
package sso

import (
	"context"
	"net/http"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

func TestPasswordLoginRestrictedToAdmins(t *testing.T) {
	ctx := context.Background()
	e, svc := newFixture(t, hubtest.Origin, nil)
	// hubtest's users are named after their role and share hubtest.Password.
	ok := func(resp *hubtest.Response) bool { return resp.Status/100 == 2 && sessionCookie(resp.Header) != nil }

	// Unrestricted: everyone signs in with a password.
	if resp := passwordLogin(e, "viewer", hubtest.Password); !ok(resp) {
		t.Fatalf("viewer before restriction = %d %s", resp.Status, resp.Body)
	}

	in := validSettings()
	in.DisablePasswordLogin = true
	if err := svc.Save(ctx, in); err != nil {
		t.Fatal(err)
	}

	resp := passwordLogin(e, "viewer", hubtest.Password)
	if resp.Status != http.StatusForbidden || resp.ErrorCode() != "password_login_disabled" {
		t.Fatalf("viewer under restriction = %d %s", resp.Status, resp.Body)
	}
	if sessionCookie(resp.Header) != nil {
		t.Fatal("a session was created for a restricted user")
	}
	if resp := passwordLogin(e, "operator", hubtest.Password); resp.Status != http.StatusForbidden {
		t.Fatalf("operator under restriction = %d %s", resp.Status, resp.Body)
	}
	// Admins keep password login so the hub cannot be locked.
	if resp := passwordLogin(e, "admin", hubtest.Password); !ok(resp) {
		t.Fatalf("admin under restriction = %d %s", resp.Status, resp.Body)
	}
	// A wrong password gets the ordinary failure, not the policy error: no account probing.
	if resp := passwordLogin(e, "viewer", "wrong password 123"); resp.ErrorCode() == "password_login_disabled" || ok(resp) {
		t.Fatalf("wrong password under restriction = %d %s", resp.Status, resp.Body)
	}

	// Turning OIDC off lifts the restriction.
	in.Enabled, in.DisablePasswordLogin = false, false
	if err := svc.Save(ctx, in); err != nil {
		t.Fatal(err)
	}
	if resp := passwordLogin(e, "viewer", hubtest.Password); !ok(resp) {
		t.Fatalf("viewer after lifting = %d %s", resp.Status, resp.Body)
	}
}
```

- [ ] **Step 6.3: 运行测试确认失败**

Run: `go test ./hub/sso -run 'TestMeOIDC|TestPasswordLoginRestrictedToAdmins' 2>&1 | grep -E "^(--- |ok|FAIL)" | head`
Expected: `TestMeOIDC_*` 失败（路由未注册，返回 404 或回落到网页；`Do` 同时报告响应不符合 `openapi.yaml`）；`TestPasswordLoginRestrictedToAdmins` 失败，信息含 `viewer under restriction = 200`。

- [ ] **Step 6.4: 写 `handlers_me.go`**

创建 `hub/sso/handlers_me.go`：

```go
package sso

import (
	"errors"
	"net/http"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
)

type meView struct {
	Enabled   bool `json:"enabled"`
	Linked    bool `json:"linked"`
	CanUnlink bool `json:"can_unlink"`
}

func principal(r *http.Request) (*auth.Principal, error) {
	p, ok := auth.FromContext(r.Context())
	if !ok {
		return nil, api.Error(http.StatusUnauthorized, "unauthorized", "sign in first")
	}
	return p, nil
}

// unlinkBlock returns the error code that forbids unlinking, or "".
func (s *Service) unlinkBlock(r *http.Request, p *auth.Principal, hasPassword bool) (string, error) {
	if !hasPassword {
		return "no_password", nil
	}
	restricted, err := s.opt.Store.PasswordLoginRestricted(r.Context())
	if err != nil {
		return "", err
	}
	if restricted && p.Role != auth.RoleAdmin {
		return "password_login_disabled", nil
	}
	return "", nil
}

func (s *Service) writeMe(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	cfg, err := s.Load(r.Context())
	if err != nil {
		return err
	}
	u, err := s.opt.Store.OIDCUserByID(r.Context(), p.UserID)
	if err != nil {
		return err
	}
	v := meView{Enabled: cfg.Enabled && s.opt.PublicURL != "", Linked: u.Subject != ""}
	if v.Linked {
		block, err := s.unlinkBlock(r, p, u.HasPassword)
		if err != nil {
			return err
		}
		v.CanUnlink = block == ""
	}
	api.WriteJSON(w, http.StatusOK, v)
	return nil
}

// GET /api/v1/me/oidc
func (s *Service) handleMeGet(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	return s.writeMe(w, r, p)
}

// POST /api/v1/me/oidc/link
func (s *Service) handleMeLink(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	if p.ViaToken {
		return api.Error(http.StatusForbidden, "session_required", "linking must be started from a browser session")
	}
	authURL, err := s.begin(w, r, p.UserID)
	if errors.Is(err, errProviderUnreachable) {
		return api.Error(http.StatusBadGateway, "oidc_provider_unreachable", "the identity provider could not be reached")
	}
	// begin reports "OIDC is off" as an *httpError (it also serves the public
	// routes); this route is registered with Handle, which expects api.Error.
	var he *httpError
	if errors.As(err, &he) {
		return api.Error(he.Status, he.Code, he.Message)
	}
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	api.WriteJSON(w, http.StatusOK, map[string]string{"redirect_url": authURL})
	return nil
}

// DELETE /api/v1/me/oidc
func (s *Service) handleMeUnlink(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	u, err := s.opt.Store.OIDCUserByID(r.Context(), p.UserID)
	if err != nil {
		return err
	}
	if u.Subject != "" {
		block, err := s.unlinkBlock(r, p, u.HasPassword)
		if err != nil {
			return err
		}
		switch block {
		case "no_password":
			return api.Error(http.StatusConflict, block, "set a password before unlinking, or you could not sign in")
		case "password_login_disabled":
			return api.Error(http.StatusConflict, block, "password sign-in is limited to admins; unlinking would lock this account")
		}
		if err := s.opt.Store.UnlinkOIDCSubject(r.Context(), p.UserID); err != nil {
			return err
		}
		s.srv.Audit(r, "user.oidc_unlink", p.Username, map[string]any{})
	}
	return s.writeMe(w, r, p)
}
```

- [ ] **Step 6.5: 注册路由**

在 `hub/sso/service.go` 中把 `RegisterRoutes` 整个函数替换为（这是它的最终形态）：

```go
// RegisterRoutes adds the sso routes to the API server. Unless Options set a
// different starter, login sessions are created by srv.StartSession (spec 19.3).
func (s *Service) RegisterRoutes(srv *api.Server) {
	s.srv = srv
	if s.opt.StartSession == nil {
		s.opt.StartSession = srv.StartSession
	}
	srv.HandlePublic("GET /api/v1/auth/providers", s.public(s.handleProviders))
	srv.HandlePublic("GET /api/v1/auth/oidc/start", s.public(s.handleStart))
	srv.HandlePublic("GET /api/v1/auth/oidc/callback", s.public(s.handleCallback))
	srv.Handle("GET /api/v1/system/oidc", auth.RoleAdmin, s.handleGetSettings)
	srv.Handle("PUT /api/v1/system/oidc", auth.RoleAdmin, s.handlePutSettings)
	srv.Handle("GET /api/v1/me/oidc", auth.RoleViewer, s.handleMeGet)
	srv.Handle("POST /api/v1/me/oidc/link", auth.RoleViewer, s.handleMeLink)
	srv.Handle("DELETE /api/v1/me/oidc", auth.RoleViewer, s.handleMeUnlink)
}
```

- [ ] **Step 6.6: 修改登录处理器**

登录处理器是第 1 期计划 4 的 `hub/api/handlers_auth.go` 中的 `(*Server).handleLogin`（A5）：它调用 `s.auth.CheckLogin(ctx, username, password, code, ip) (*store.User, error)` 完成锁定检查、密码与 TOTP 校验，成功后调用 `s.StartSession(w, r, u.ID)`。`store.User.Role` 是 `string`（`"admin"`/`"operator"`/`"viewer"`），存储经 `s.d.Store`（`*store.Store`）访问。策略判断放在 `CheckLogin` 成功之后、`StartSession` 之前。

把 `hub/api/handlers_auth.go` 中的 `handleLogin` 整个替换为（与第 1 期版本相比，只多了 `StartSession` 之前标注 `phase-2 spec 8.4` 的一段；文件已导入 `auth`，包内直接用 `Error`）：

```go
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

	// OIDC policy (phase-2 spec 8.4): when password login is disabled, only admins
	// may still sign in with a password. Checked after the credentials are verified
	// so that a failed attempt learns nothing about the account.
	restricted, err := s.d.Store.PasswordLoginRestricted(r.Context())
	if err != nil {
		return err
	}
	if restricted && u.Role != string(auth.RoleAdmin) {
		return Error(http.StatusForbidden, "password_login_disabled",
			"password sign-in is disabled; use single sign-on")
	}

	if err := s.StartSession(w, r, u.ID); err != nil {
		return err
	}
	WriteJSON(w, http.StatusOK, toUserJSON(u))
	return nil
}
```

注意：

- 这次拒绝不计入登录失败限流（`CheckLogin` 成功时已重置该用户名的计数，密码本身是对的），也不触发 `security` 通知。
- 由 OIDC 自动创建、`password_hash` 为 `!` 的用户用密码登录时，`CheckLogin` 里的 `auth.VerifyPassword` 对格式不符的哈希返回 `false`（第 1 期计划 4 Task 3 的行为要点，A12），于是走普通的 `401 invalid_credentials`，不会到达上面的策略判断。
- `POST /api/v1/auth/login` 的 OpenAPI 描述已在 Step 6.1 核对过（`403` 或 `default`）。
- 若执行时 `handleLogin` 除上面标注的一段之外与第 1 期计划 4 的版本不同（说明之后有计划改过它），保留现有代码，只把标注 `phase-2 spec 8.4` 的一段插在 `s.StartSession(w, r, u.ID)` 之前。

- [ ] **Step 6.7: 运行测试确认通过**

Run: `go test ./hub/sso -v 2>&1 | grep -E "^(--- |ok|FAIL)"`
Expected: 全部 `--- PASS`（含 `TestMeOIDC_LinkThenSignInThenUnlink`、`TestMeOIDC_LinkNeedsBrowserSession`、`TestMeOIDC_LinkWhenDisabled`、`TestMeOIDC_UnlinkRefusedWhenItWouldLockOut`、`TestPasswordLoginRestrictedToAdmins`），末行 `ok`。

Run: `go test -tags nowebui ./hub/...`
Expected: 全部 `ok`（第 1 期的登录测试不受影响）。

- [ ] **Step 6.8: 提交**

```bash
git add hub/sso hub/api hub/auth proto/openapi.yaml
git commit -m "feat(sso): account linking and admin-only password login policy"
```

---

### Task 7: Prometheus 文本格式 `internal/promtext`

服务端和采集端的导出共用一个小包：名称规则、转义、写出器，以及一个**严格解析器**。解析器只给测试用，用来校验输出形状（规格 8.5 与任务要求的「验证输出形状的测试」）；它比 Prometheus 自己的解析器更严格，任何一条规则被破坏都报错。

文本格式规则（已对照 Prometheus 官方文档 *Exposition formats* 的 text-based format 一节）：

- 每行以 `\n` 结束，最后一行也必须以 `\n` 结束。
- `# HELP <name> <text>`：文本中的 `\` 写作 `\\`，换行写作 `\n`。每个指标名最多一行。
- `# TYPE <name> <type>`：类型为 `counter`、`gauge`、`histogram`、`summary`、`untyped`；每个指标名最多一行，且必须出现在该指标的第一个样本之前。
- 样本行：`name{l1="v1",l2="v2"} value [timestamp]`；标签值中的 `\`、`"`、换行分别写作 `\\`、`\"`、`\n`；时间戳为 Unix 毫秒整数；数值可为 `NaN`、`+Inf`、`-Inf`。
- 同一指标名的所有行必须连成一组；同一「指标名 + 标签」组合只能出现一次。
- 指标名匹配 `[a-zA-Z_:][a-zA-Z0-9_:]*`，标签名匹配 `[a-zA-Z_][a-zA-Z0-9_]*`。
- 响应头 `Content-Type: text/plain; version=0.0.4; charset=utf-8`。

本项目的命名与类型规则：

- 指标名：`ovp_` + 内部指标名，其中 `[a-zA-Z0-9_]` 之外的字符（即 `.`）替换为 `_`。`cpu.usage` → `ovp_cpu_usage`。
- 类型：`net.rx_total`、`net.tx_total` 是自采集端启动以来的累计值，标为 `counter`；其余以 `_total` 结尾的指标（`mem.total`、`swap.total`、`disk.total`、`gpu.mem_total`、`pool.total`）是容量而不是计数器，标为 `untyped`（`promtool` 的检查规则：非计数器不得以 `_total` 结尾，`untyped` 除外）；其他全部为 `gauge`。

**Files:**
- Create: `internal/promtext/promtext.go`
- Test: `internal/promtext/promtext_test.go`

**Interfaces:**
- Consumes: 仅标准库。
- Produces:

```go
package promtext

const ContentType = "text/plain; version=0.0.4; charset=utf-8"

func MetricName(metric string) string    // "cpu.usage" -> "ovp_cpu_usage"
func TypeFor(metric string) string       // "counter" | "untyped" | "gauge", see rules above
func EscapeLabelValue(s string) string
func EscapeHelp(s string) string
func FormatValue(v float64) string

type Label struct{ Name, Value string }

type Writer struct{ /* buffered */ }
func NewWriter(w io.Writer) *Writer
func (w *Writer) Family(name, typ, help string)                                 // writes the HELP and TYPE lines
func (w *Writer) Sample(name string, labels []Label, value float64, tsMS int64) // tsMS <= 0 omits the timestamp
func (w *Writer) Flush() error                                                  // first write error, if any

// Strict parser for tests.
type Sample struct {
    Name   string
    Labels map[string]string
    Value  float64
    TS     int64 // 0 when the line has no timestamp
}
type Family struct {
    Name, Type, Help string // Type is "untyped" when there is no TYPE line
    Samples          []Sample
}
func Parse(r io.Reader) ([]Family, error)
```

- [ ] **Step 7.1: 写失败的测试**

创建 `internal/promtext/promtext_test.go`：

```go
package promtext

import (
	"bytes"
	"math"
	"strings"
	"testing"
)

func TestMetricNameAndType(t *testing.T) {
	cases := []struct{ metric, name, typ string }{
		{"cpu.usage", "ovp_cpu_usage", "gauge"},
		{"cpu.core.usage", "ovp_cpu_core_usage", "gauge"},
		{"load.1", "ovp_load_1", "gauge"},
		{"net.rx_total", "ovp_net_rx_total", "counter"},
		{"net.tx_total", "ovp_net_tx_total", "counter"},
		{"mem.total", "ovp_mem_total", "untyped"},
		{"gpu.mem_total", "ovp_gpu_mem_total", "untyped"},
		{"disk.total", "ovp_disk_total", "untyped"},
		{"smart.power_on_hours", "ovp_smart_power_on_hours", "gauge"},
		{"weird-name:x", "ovp_weird_name_x", "gauge"},
	}
	for _, c := range cases {
		if got := MetricName(c.metric); got != c.name {
			t.Errorf("MetricName(%q) = %q, want %q", c.metric, got, c.name)
		}
		if got := TypeFor(c.metric); got != c.typ {
			t.Errorf("TypeFor(%q) = %q, want %q", c.metric, got, c.typ)
		}
	}
}

func TestEscaping(t *testing.T) {
	if got, want := EscapeLabelValue("a\"b\\c\nd"), `a\"b\\c\nd`; got != want {
		t.Errorf("EscapeLabelValue = %q, want %q", got, want)
	}
	if got, want := EscapeHelp("a\"b\\c\nd"), `a"b\\c\nd`; got != want { // quotes stay as they are in HELP
		t.Errorf("EscapeHelp = %q, want %q", got, want)
	}
	if got := EscapeLabelValue("ok\xffbad"); !strings.Contains(got, "\uFFFD") || strings.Contains(got, "\xff") {
		t.Errorf("invalid UTF-8 not replaced: %q", got)
	}
	if got := EscapeLabelValue("/mnt/数据"); got != "/mnt/数据" {
		t.Errorf("valid UTF-8 changed: %q", got)
	}
}

func TestFormatValue(t *testing.T) {
	cases := map[float64]string{
		0: "0", 1: "1", 42.5: "42.5", -3: "-3", 16e9: "1.6e+10", 0.000125: "0.000125",
		math.Inf(1): "+Inf", math.Inf(-1): "-Inf",
	}
	for v, want := range cases {
		if got := FormatValue(v); got != want {
			t.Errorf("FormatValue(%v) = %q, want %q", v, got, want)
		}
	}
	if got := FormatValue(math.NaN()); got != "NaN" {
		t.Errorf("FormatValue(NaN) = %q", got)
	}
}

func TestWriter_ExactOutput(t *testing.T) {
	var buf bytes.Buffer
	w := NewWriter(&buf)
	w.Family("ovp_cpu_usage", "gauge", "OmniViewPlus metric cpu.usage")
	w.Sample("ovp_cpu_usage", []Label{{"device", "web \"01\"\\edge\nx"}, {"device_id", "1"}, {"label", ""}}, 42.5, 1700000000000)
	w.Sample("ovp_cpu_usage", []Label{{"device", "nas"}, {"device_id", "2"}, {"label", ""}}, 7, 0)
	w.Family("ovp_up", "gauge", "line one\nline two \\ end")
	w.Sample("ovp_up", nil, 1, 0)
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	want := `# HELP ovp_cpu_usage OmniViewPlus metric cpu.usage
# TYPE ovp_cpu_usage gauge
ovp_cpu_usage{device="web \"01\"\\edge\nx",device_id="1",label=""} 42.5 1700000000000
ovp_cpu_usage{device="nas",device_id="2",label=""} 7
# HELP ovp_up line one\nline two \\ end
# TYPE ovp_up gauge
ovp_up 1
`
	if buf.String() != want {
		t.Fatalf("output:\n%s\nwant:\n%s", buf.String(), want)
	}

	// What was written parses back to the same data.
	fams, err := Parse(&buf)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(fams) != 2 || fams[0].Name != "ovp_cpu_usage" || fams[0].Type != "gauge" || len(fams[0].Samples) != 2 {
		t.Fatalf("families = %+v", fams)
	}
	s := fams[0].Samples[0]
	if s.Labels["device"] != "web \"01\"\\edge\nx" || s.Labels["label"] != "" || s.Value != 42.5 || s.TS != 1700000000000 {
		t.Fatalf("sample = %+v", s)
	}
	if fams[0].Samples[1].TS != 0 || fams[1].Help != "line one\nline two \\ end" {
		t.Fatalf("second sample or help wrong: %+v / %q", fams[0].Samples[1], fams[1].Help)
	}
}

func TestParse_Empty(t *testing.T) {
	fams, err := Parse(strings.NewReader(""))
	if err != nil || len(fams) != 0 {
		t.Fatalf("empty input: %v, %v", fams, err)
	}
}

func TestParse_SpecialValues(t *testing.T) {
	fams, err := Parse(strings.NewReader("a NaN\nb +Inf 5\nc{x=\"1\"} -Inf\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !math.IsNaN(fams[0].Samples[0].Value) || !math.IsInf(fams[1].Samples[0].Value, 1) ||
		fams[1].Samples[0].TS != 5 || !math.IsInf(fams[2].Samples[0].Value, -1) || fams[0].Type != "untyped" {
		t.Fatalf("families = %+v", fams)
	}
}

func TestParse_Rejects(t *testing.T) {
	cases := map[string]string{
		"no trailing line feed":   "a 1",
		"TYPE after sample":       "a 1\n# TYPE a gauge\n",
		"second TYPE":             "# TYPE a gauge\n# TYPE a gauge\na 1\n",
		"second HELP":             "# HELP a x\n# HELP a y\na 1\n",
		"unknown type":            "# TYPE a meter\na 1\n",
		"group split":             "a 1\nb 1\na{x=\"1\"} 2\n",
		"duplicate sample":        "a{x=\"1\"} 1\na{x=\"1\"} 2\n",
		"duplicate label":         "a{x=\"1\",x=\"2\"} 1\n",
		"bad metric name":         "9a 1\n",
		"bad label name":          "a{9x=\"1\"} 1\n",
		"unterminated label":      "a{x=\"1} 1\n",
		"raw newline in label":    "a{x=\"1\n2\"} 1\n",
		"bad escape":              "a{x=\"\\t\"} 1\n",
		"unquoted label value":    "a{x=1} 1\n",
		"missing value":           "a{x=\"1\"}\n",
		"bad value":               "a one\n",
		"bad timestamp":           "a 1 soon\n",
		"float timestamp":         "a 1 1.5\n",
		"extra field":             "a 1 2 3\n",
		"unterminated label list": "a{x=\"1\" 1\n",
	}
	for name, in := range cases {
		if _, err := Parse(strings.NewReader(in)); err == nil {
			t.Errorf("%s: accepted %q", name, in)
		}
	}
}
```

- [ ] **Step 7.2: 运行测试确认失败**

Run: `go test ./internal/promtext 2>&1 | head -n 6`
Expected: 编译失败，含 `undefined: MetricName`。

- [ ] **Step 7.3: 写实现**

创建 `internal/promtext/promtext.go`：

```go
// Package promtext writes and (for tests) strictly parses the Prometheus text
// exposition format, version 0.0.4.
package promtext

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ContentType is the Content-Type of a text exposition response.
const ContentType = "text/plain; version=0.0.4; charset=utf-8"

// MetricName converts an internal metric name such as "cpu.usage" to its
// exported name "ovp_cpu_usage".
func MetricName(metric string) string {
	var b strings.Builder
	b.Grow(len(metric) + 4)
	b.WriteString("ovp_")
	for i := 0; i < len(metric); i++ {
		c := metric[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' {
			b.WriteByte(c)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

// TypeFor returns the exposition type of an internal metric.
// The two cumulative network counters are counters. Other names ending in
// "_total" are capacities, exported as untyped because a gauge must not carry
// the "_total" suffix. Everything else is a gauge.
func TypeFor(metric string) string {
	switch {
	case metric == "net.rx_total" || metric == "net.tx_total":
		return "counter"
	case strings.HasSuffix(MetricName(metric), "_total"):
		return "untyped"
	default:
		return "gauge"
	}
}

var (
	labelEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
	helpEscaper  = strings.NewReplacer(`\`, `\\`, "\n", `\n`)
	helpUnescape = strings.NewReplacer(`\\`, `\`, `\n`, "\n")
)

// EscapeLabelValue escapes backslash, double quote and line feed, and replaces
// invalid UTF-8 with U+FFFD.
func EscapeLabelValue(s string) string {
	return labelEscaper.Replace(strings.ToValidUTF8(s, "\uFFFD"))
}

// EscapeHelp escapes backslash and line feed.
func EscapeHelp(s string) string {
	return helpEscaper.Replace(strings.ToValidUTF8(s, "\uFFFD"))
}

// FormatValue renders a sample value.
func FormatValue(v float64) string {
	switch {
	case math.IsNaN(v):
		return "NaN"
	case math.IsInf(v, 1):
		return "+Inf"
	case math.IsInf(v, -1):
		return "-Inf"
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}

// Label is one label pair of a sample.
type Label struct{ Name, Value string }

// Writer writes exposition lines. Callers must emit all samples of a family
// right after its Family call.
type Writer struct{ w *bufio.Writer }

// NewWriter returns a buffered Writer; call Flush when done.
func NewWriter(w io.Writer) *Writer { return &Writer{w: bufio.NewWriter(w)} }

// Family writes the HELP and TYPE lines of a metric family.
func (w *Writer) Family(name, typ, help string) {
	fmt.Fprintf(w.w, "# HELP %s %s\n# TYPE %s %s\n", name, EscapeHelp(help), name, typ)
}

// Sample writes one sample line. tsMS <= 0 omits the timestamp.
func (w *Writer) Sample(name string, labels []Label, value float64, tsMS int64) {
	w.w.WriteString(name)
	if len(labels) > 0 {
		w.w.WriteByte('{')
		for i, l := range labels {
			if i > 0 {
				w.w.WriteByte(',')
			}
			w.w.WriteString(l.Name)
			w.w.WriteString(`="`)
			w.w.WriteString(EscapeLabelValue(l.Value))
			w.w.WriteByte('"')
		}
		w.w.WriteByte('}')
	}
	w.w.WriteByte(' ')
	w.w.WriteString(FormatValue(value))
	if tsMS > 0 {
		w.w.WriteByte(' ')
		w.w.WriteString(strconv.FormatInt(tsMS, 10))
	}
	w.w.WriteByte('\n')
}

// Flush writes buffered data and returns the first write error.
func (w *Writer) Flush() error { return w.w.Flush() }

// ---------- strict parser (used by tests to validate output shape) ----------

// Sample is one parsed sample line.
type Sample struct {
	Name   string
	Labels map[string]string
	Value  float64
	TS     int64
}

// Family is one parsed metric family.
type Family struct {
	Name, Type, Help string
	Samples          []Sample
}

var (
	metricNameRE = regexp.MustCompile(`^[a-zA-Z_:][a-zA-Z0-9_:]*$`)
	labelNameRE  = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)
	validTypes   = map[string]bool{"counter": true, "gauge": true, "histogram": true, "summary": true, "untyped": true}
)

// Parse reads a text exposition and enforces the format rules: trailing line
// feed, at most one HELP and TYPE per family, TYPE before samples, each family
// in one group, unique label sets, valid names and escapes.
func Parse(r io.Reader) ([]Family, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, nil
	}
	if data[len(data)-1] != '\n' {
		return nil, errors.New("promtext: last line does not end with a line feed")
	}
	var (
		fams       []Family
		index      = map[string]int{}
		helpSeen   = map[string]bool{}
		typeSeen   = map[string]bool{}
		sampleSeen = map[string]bool{}
		cur        string
	)
	open := func(name string) (int, error) {
		if name == cur && len(fams) > 0 {
			return index[name], nil
		}
		if _, ok := index[name]; ok {
			return 0, fmt.Errorf("lines for %s are not in one group", name)
		}
		index[name] = len(fams)
		fams = append(fams, Family{Name: name, Type: "untyped"})
		cur = name
		return index[name], nil
	}
	for n, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		fail := func(format string, a ...any) error {
			return fmt.Errorf("promtext: line %d: %s", n+1, fmt.Sprintf(format, a...))
		}
		switch {
		case strings.TrimSpace(line) == "":
			continue
		case strings.HasPrefix(line, "# HELP "), strings.HasPrefix(line, "# TYPE "):
			name, text, _ := strings.Cut(line[len("# HELP "):], " ")
			if !metricNameRE.MatchString(name) {
				return nil, fail("invalid metric name %q", name)
			}
			i, err := open(name)
			if err != nil {
				return nil, fail("%v", err)
			}
			if strings.HasPrefix(line, "# HELP ") {
				if helpSeen[name] {
					return nil, fail("second HELP line for %s", name)
				}
				helpSeen[name] = true
				fams[i].Help = helpUnescape.Replace(text)
				continue
			}
			if typeSeen[name] {
				return nil, fail("second TYPE line for %s", name)
			}
			if len(fams[i].Samples) > 0 {
				return nil, fail("TYPE line for %s after its samples", name)
			}
			if !validTypes[text] {
				return nil, fail("unknown type %q", text)
			}
			typeSeen[name] = true
			fams[i].Type = text
		case strings.HasPrefix(line, "#"):
			continue
		default:
			s, err := parseSample(line)
			if err != nil {
				return nil, fail("%v", err)
			}
			i, err := open(s.Name)
			if err != nil {
				return nil, fail("%v", err)
			}
			key := sampleKey(s)
			if sampleSeen[key] {
				return nil, fail("duplicate sample %s", line)
			}
			sampleSeen[key] = true
			fams[i].Samples = append(fams[i].Samples, s)
		}
	}
	return fams, nil
}

func sampleKey(s Sample) string {
	names := make([]string, 0, len(s.Labels))
	for k := range s.Labels {
		names = append(names, k)
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString(s.Name)
	for _, k := range names {
		b.WriteByte(0)
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(s.Labels[k])
	}
	return b.String()
}

func parseSample(line string) (Sample, error) {
	s := Sample{Labels: map[string]string{}}
	i := strings.IndexAny(line, "{ ")
	if i < 0 {
		return s, errors.New("sample without value")
	}
	s.Name = line[:i]
	if !metricNameRE.MatchString(s.Name) {
		return s, fmt.Errorf("invalid metric name %q", s.Name)
	}
	rest := line[i:]
	if rest[0] == '{' {
		rest = rest[1:]
		for {
			if rest == "" {
				return s, errors.New("unterminated label list")
			}
			if rest[0] == '}' {
				rest = rest[1:]
				break
			}
			eq := strings.Index(rest, `="`)
			if eq < 0 {
				return s, errors.New(`label without ="value"`)
			}
			name := rest[:eq]
			if !labelNameRE.MatchString(name) {
				return s, fmt.Errorf("invalid label name %q", name)
			}
			if _, dup := s.Labels[name]; dup {
				return s, fmt.Errorf("label %s appears twice", name)
			}
			rest = rest[eq+2:]
			var val strings.Builder
			j, closed := 0, false
			for j < len(rest) && !closed {
				switch c := rest[j]; c {
				case '\\':
					if j+1 >= len(rest) {
						return s, errors.New("dangling backslash in label value")
					}
					switch rest[j+1] {
					case '\\':
						val.WriteByte('\\')
					case '"':
						val.WriteByte('"')
					case 'n':
						val.WriteByte('\n')
					default:
						return s, fmt.Errorf(`invalid escape \%c in label value`, rest[j+1])
					}
					j += 2
				case '"':
					closed = true
					j++
				default:
					val.WriteByte(c)
					j++
				}
			}
			if !closed {
				return s, errors.New("unterminated label value")
			}
			s.Labels[name] = val.String()
			rest = rest[j:]
			switch {
			case strings.HasPrefix(rest, ","):
				rest = rest[1:]
			case strings.HasPrefix(rest, "}"):
			default:
				return s, errors.New("expected , or } after label value")
			}
		}
	}
	fields := strings.Fields(rest)
	if len(fields) < 1 || len(fields) > 2 {
		return s, fmt.Errorf("expected value and optional timestamp, got %d fields", len(fields))
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return s, fmt.Errorf("invalid value %q", fields[0])
	}
	s.Value = v
	if len(fields) == 2 {
		ts, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			return s, fmt.Errorf("invalid timestamp %q", fields[1])
		}
		s.TS = ts
	}
	return s, nil
}
```

- [ ] **Step 7.4: 运行测试确认通过**

Run: `go test ./internal/promtext -v 2>&1 | grep -E "^(--- |ok|FAIL)"`
Expected: `TestMetricNameAndType`、`TestEscaping`、`TestFormatValue`、`TestWriter_ExactOutput`、`TestParse_Empty`、`TestParse_SpecialValues`、`TestParse_Rejects` 全部 `--- PASS`，末行 `ok`。

Run: `go vet ./internal/promtext`
Expected: 无输出。

- [ ] **Step 7.5: 提交**

```bash
git add internal/promtext
git commit -m "feat(promtext): Prometheus text exposition writer and strict test parser"
```

---

### Task 8: 服务端 `GET /metrics`

输出（规格 8.5）：

| 指标 | 类型 | 标签 | 值 | 时间戳 |
|---|---|---|---|---|
| `ovp_<指标名下划线化>` | 见 Task 7 的类型规则 | `device`（设备名）、`device_id`、`label`（无标签时为空串） | `series.last_value` | `series.last_ts`（毫秒） |
| `ovp_device_up` | gauge | `device`、`device_id` | 采集端当前已连接为 1，否则 0 | 无 |
| `ovp_probe_up` | gauge | `probe`（探测名）、`probe_id`、`kind`、`device`、`device_id` | 最近一次结果成功为 1，失败为 0 | 无 |
| `ovp_probe_latency_ms` | gauge | 同上 | 最近一次结果的耗时（毫秒） | 无 |
| `ovp_alerts_firing` | gauge | `severity`（`info`、`warning`、`critical` 三行总是都输出） | 进行中的告警数 | 无 |

规则：

- 认证：经 `Handle` 以 viewer 为最低角色注册（OpenAPI 操作带 `x-min-role: viewer`），再在处理器内要求请求来自 API 令牌（`Principal.ViaToken`）；用 Cookie 会话访问返回 `403 token_required`。`read` 范围的令牌即可。
- 只输出最近 24 小时内有更新的序列（`last_ts ≥ now − 24h`）。采集间隔最长的指标是 `pkg.updates`（6 小时），24 小时足以覆盖全部采集器，又能让早已消失的序列（被删除的挂载点、容器、长期离线的设备）不再出现。
- 未启用的探测、从未有过结果的探测（`LastOK == nil`）不输出。由服务端执行的探测（`DeviceID == 0`）的 `device`、`device_id` 标签为空串。
- 内部指标名下划线化后若与上表四个固定指标重名，则跳过该序列；两个内部指标下划线化后重名时，同一「设备 + 标签」只输出排序靠前的一个。
- 每个指标族都输出 `# HELP` 与 `# TYPE`。

**Files:**
- Create: `hub/store/promexport.go`
- Test: `hub/store/promexport_test.go`
- Create: `hub/promexport/promexport.go`
- Test: `hub/promexport/promexport_test.go`
- Modify: `proto/openapi.yaml`
- Modify: `hub/cmd/ovp-hub/serve.go`（`(*app).serve` 中 `// wire:update` 标记的上一行）

**Interfaces:**
- Consumes（第 19 节）:
  - `(*store.Store).Reader() *sql.DB`、`(*store.Store).Write`
  - `(*store.Store).ListDevices(ctx) ([]store.Device, error)`；`store.Device{ID int64; Name string; ...}`
  - `(*store.Store).ListProbes(ctx, deviceID int64) ([]store.Probe, error)`（`deviceID=0` 表示全部）；`store.Probe{ID, DeviceID int64; Name, Kind string; Enabled bool; LastOK *bool; ...}`
  - `(*store.Store).CreateDevice(ctx, name, group, tokenHash, fingerprint string) (int64, error)`、`(*store.Store).AppendSamples(points []store.SamplePoint)`、`(*store.Store).Flush(ctx) error`；`store.SamplePoint{DeviceID int64; Metric, Label string; TS int64; Value float64}`
  - `(*ingest.Hub).Online(deviceID int64) bool`
  - `api.Server.Handle`、`api.Error`、`auth.FromContext`、`auth.RoleViewer`、`auth.Principal.ViaToken`
- Consumes（Task 7）: `promtext.MetricName`、`promtext.TypeFor`、`promtext.NewWriter`、`(*promtext.Writer).Family/Sample/Flush`、`promtext.Label`、`promtext.ContentType`、`promtext.Parse`、`promtext.Family`、`promtext.Sample`
- Consumes（第 1 期计划 4，规格 19.3；接口全文见 Task 2）: `hubtest.New`、`(*hubtest.Env).Do`、`hubtest.Anonymous`、`hubtest.ReadOnly`、`(*hubtest.Response).JSON`
- Produces:

```go
// hub/store/promexport.go
type LatestRow struct {
    DeviceID int64
    Device   string // devices.name
    Metric   string
    Label    string
    TS       int64 // Unix milliseconds
    Value    float64
}
func (s *Store) LatestAll(ctx context.Context, sinceMS int64) ([]LatestRow, error)   // series with last_ts >= sinceMS
func (s *Store) LatestProbeLatencies(ctx context.Context) (map[int64]int64, error)   // probe id -> latency_ms of its newest raw result
func (s *Store) FiringAlertCounts(ctx context.Context) (map[string]int, error)       // severity -> unresolved alerts
// AppendSystemAudit writes an audit row for an action taken by the hub itself (username "system").
func (s *Store) AppendSystemAudit(ctx context.Context, nowMS int64, action, target string, detail any) error

// hub/promexport/promexport.go
const MaxAge = 24 * time.Hour
type Options struct {
    Store  *store.Store
    Clock  clock.Clock
    Online func(deviceID int64) bool // (*ingest.Hub).Online in production
}
type Exporter struct{ /* ... */ }
func New(o Options) *Exporter
func (e *Exporter) RegisterRoutes(srv *api.Server)             // GET /metrics
func (e *Exporter) Export(ctx context.Context, w io.Writer) error
```

- [ ] **Step 8.1: 写存储查询的失败测试**

创建 `hub/store/promexport_test.go`：

```go
package store

import (
	"context"
	"database/sql"
	"testing"
)

func TestPromExportQueries(t *testing.T) {
	ctx := context.Background()
	st := openOIDCTestStore(t)
	now := oidcTestStart.UnixMilli()

	d1, err := st.CreateDevice(ctx, "alpha", "", "hash-1", "")
	if err != nil {
		t.Fatal(err)
	}
	d2, err := st.CreateDevice(ctx, "beta", "", "hash-2", "")
	if err != nil {
		t.Fatal(err)
	}
	st.AppendSamples([]SamplePoint{
		{DeviceID: d1, Metric: "cpu.usage", Label: "", TS: now, Value: 42.5},
		{DeviceID: d1, Metric: "disk.usage", Label: "/", TS: now - 1000, Value: 80},
		{DeviceID: d2, Metric: "cpu.usage", Label: "", TS: now - 2*3600*1000, Value: 7},
	})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}

	rows, err := st.LatestAll(ctx, now-3600*1000)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]LatestRow{}
	for _, r := range rows {
		got[r.Device+"|"+r.Metric+"|"+r.Label] = r
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v, want the two series newer than one hour", rows)
	}
	if r := got["alpha|cpu.usage|"]; r.DeviceID != d1 || r.Value != 42.5 || r.TS != now {
		t.Fatalf("alpha cpu row = %+v", r)
	}
	if r := got["alpha|disk.usage|/"]; r.Value != 80 || r.TS != now-1000 {
		t.Fatalf("alpha disk row = %+v", r)
	}
	if all, _ := st.LatestAll(ctx, 0); len(all) != 3 {
		t.Fatalf("LatestAll(0) = %d rows, want 3", len(all))
	}

	err = st.Write(ctx, func(tx *sql.Tx) error {
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO probes(id, device_id, name, kind, target, created_at) VALUES (1, ?, 'site', 'http', 'https://example.com', 1), (2, ?, 'db', 'tcp', '10.0.0.5:5432', 1)`, []any{d1, d1}},
			{`INSERT INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail) VALUES (1, ?, 1, 30, ''), (1, ?, 1, 12, ''), (2, ?, 0, 0, 'refused')`, []any{now - 60000, now, now}},
			{`INSERT INTO alerts(device_id, key, kind, severity, title, detail, fired_at) VALUES (?, 'k1', 'metric', 'warning', 't', 'd', ?), (?, 'k2', 'offline', 'critical', 't', 'd', ?), (?, 'k3', 'metric', 'critical', 't', 'd', ?)`, []any{d1, now, d1, now, d2, now}},
			{`INSERT INTO alerts(device_id, key, kind, severity, title, detail, fired_at, resolved_at) VALUES (?, 'k4', 'metric', 'info', 't', 'd', ?, ?)`, []any{d1, now, now}},
		} {
			if _, err := tx.Exec(q.sql, q.args...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	lat, err := st.LatestProbeLatencies(ctx)
	if err != nil || len(lat) != 2 || lat[1] != 12 || lat[2] != 0 {
		t.Fatalf("LatestProbeLatencies = %v, %v", lat, err)
	}
	firing, err := st.FiringAlertCounts(ctx)
	if err != nil || firing["warning"] != 1 || firing["critical"] != 2 || firing["info"] != 0 {
		t.Fatalf("FiringAlertCounts = %v, %v", firing, err)
	}

	if err := st.AppendSystemAudit(ctx, now, "backup.s3_upload_fail", "ovp-1.db", map[string]any{"error": "boom"}); err != nil {
		t.Fatal(err)
	}
	var username, detail string
	var userID sql.NullInt64
	var at int64
	if err := st.Reader().QueryRow(`SELECT at, user_id, username, detail FROM audit_log WHERE action = 'backup.s3_upload_fail' AND target = 'ovp-1.db'`).
		Scan(&at, &userID, &username, &detail); err != nil {
		t.Fatal(err)
	}
	if at != now || userID.Valid || username != "system" || detail != `{"error":"boom"}` {
		t.Fatalf("audit row = %d %v %q %q", at, userID, username, detail)
	}
}
```

（`openOIDCTestStore` 和 `oidcTestStart` 在 Task 1 的 `hub/store/oidc_test.go` 中定义：前者在临时目录打开一个带假时钟的 `*Store`，后者是 `time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)`。）

- [ ] **Step 8.2: 运行测试确认失败**

Run: `go test ./hub/store -run TestPromExportQueries 2>&1 | head -n 6`
Expected: 编译失败，含 `undefined: LatestRow`、`st.LatestAll undefined`。

- [ ] **Step 8.3: 写存储查询**

创建 `hub/store/promexport.go`：

```go
package store

import (
	"context"
	"database/sql"
	"encoding/json"
)

// LatestRow is the newest value of one series together with its device name.
type LatestRow struct {
	DeviceID int64
	Device   string
	Metric   string
	Label    string
	TS       int64
	Value    float64
}

// LatestAll returns the newest value of every series updated at or after sinceMS.
func (s *Store) LatestAll(ctx context.Context, sinceMS int64) ([]LatestRow, error) {
	rows, err := s.Reader().QueryContext(ctx, `
		SELECT s.device_id, d.name, s.metric, s.label, s.last_ts, s.last_value
		FROM series s JOIN devices d ON d.id = s.device_id
		WHERE s.last_ts > 0 AND s.last_ts >= ?`, sinceMS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LatestRow
	for rows.Next() {
		var r LatestRow
		if err := rows.Scan(&r.DeviceID, &r.Device, &r.Metric, &r.Label, &r.TS, &r.Value); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// LatestProbeLatencies maps each probe id to the latency of its newest raw result.
func (s *Store) LatestProbeLatencies(ctx context.Context) (map[int64]int64, error) {
	rows, err := s.Reader().QueryContext(ctx, `
		SELECT r.probe_id, r.latency_ms
		FROM probe_results_raw r
		JOIN (SELECT probe_id, MAX(ts) AS ts FROM probe_results_raw GROUP BY probe_id) m
		  ON m.probe_id = r.probe_id AND m.ts = r.ts`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int64{}
	for rows.Next() {
		var id, ms int64
		if err := rows.Scan(&id, &ms); err != nil {
			return nil, err
		}
		out[id] = ms
	}
	return out, rows.Err()
}

// FiringAlertCounts counts unresolved alerts per severity.
func (s *Store) FiringAlertCounts(ctx context.Context) (map[string]int, error) {
	rows, err := s.Reader().QueryContext(ctx,
		`SELECT severity, COUNT(*) FROM alerts WHERE resolved_at IS NULL GROUP BY severity`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var sev string
		var n int
		if err := rows.Scan(&sev, &n); err != nil {
			return nil, err
		}
		out[sev] = n
	}
	return out, rows.Err()
}

// AppendSystemAudit writes an audit row for something the hub did on its own
// (no user, no request). detail is stored as JSON and must not contain secrets.
func (s *Store) AppendSystemAudit(ctx context.Context, nowMS int64, action, target string, detail any) error {
	b, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO audit_log(at, user_id, username, ip, action, target, detail)
			 VALUES(?, NULL, 'system', '', ?, ?, ?)`, nowMS, action, target, string(b))
		return err
	})
}
```

Run: `go test ./hub/store -run TestPromExportQueries -v 2>&1 | tail -n 3`
Expected: `--- PASS: TestPromExportQueries`，`ok`。

- [ ] **Step 8.4: 追加 OpenAPI 描述**

先于测试写入（`hubtest` 的 `Do` 按它校验 `/metrics` 的响应）。

在 `proto/openapi.yaml` 的 `paths:` 下追加：

```yaml
  /metrics:
    get:
      operationId: getPrometheusMetrics
      tags: [integrations]
      summary: Prometheus text exposition of the latest value of every series
      x-min-role: viewer
      description: >-
        Requires an API token (read scope is enough); a cookie session gets 403 token_required.
        Series lines look like ovp_cpu_usage{device="name",device_id="12",label=""} 42.5 1790000000000
        (timestamp in Unix milliseconds); only series updated in the last 24 hours are included.
        Also ovp_device_up{device,device_id}, ovp_probe_up and
        ovp_probe_latency_ms{probe,probe_id,kind,device,device_id}, ovp_alerts_firing{severity}.
      responses:
        "200":
          description: Text exposition format 0.0.4
          content:
            text/plain:
              schema:
                type: string
        default:
          description: Error
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Error"
```

- [ ] **Step 8.5: 写导出器的失败测试**

创建 `hub/promexport/promexport_test.go`：

```go
package promexport

import (
	"bytes"
	"context"
	"database/sql"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/promtext"
)

const nastyName = "web \"01\"\\edge\nx"

type seeded struct {
	e      *hubtest.Env
	exp    *Exporter
	d1, d2 int64
	now    int64
}

func seed(t *testing.T) *seeded {
	t.Helper()
	ctx := context.Background()
	e := hubtest.New(t)
	now := e.Clock.Now().UnixMilli()
	d1, err := e.Store.CreateDevice(ctx, nastyName, "", "hash-1", "")
	if err != nil {
		t.Fatal(err)
	}
	d2, err := e.Store.CreateDevice(ctx, "nas", "", "hash-2", "")
	if err != nil {
		t.Fatal(err)
	}
	e.Store.AppendSamples([]store.SamplePoint{
		{DeviceID: d1, Metric: "cpu.usage", TS: now, Value: 42.5},
		{DeviceID: d2, Metric: "cpu.usage", TS: now - 1000, Value: 7},
		{DeviceID: d1, Metric: "disk.usage", Label: "/", TS: now, Value: 80},
		{DeviceID: d1, Metric: "disk.usage", Label: "/mnt/a \"b\"", TS: now, Value: 55},
		{DeviceID: d1, Metric: "net.rx_total", Label: "eth0", TS: now, Value: 123456789},
		{DeviceID: d1, Metric: "mem.total", TS: now, Value: 16e9},
		{DeviceID: d2, Metric: "uptime", TS: now - 25*3600*1000, Value: 5}, // older than MaxAge
		{DeviceID: d1, Metric: "device.up", TS: now, Value: 9},             // collides with a fixed metric
		{DeviceID: d1, Metric: "a.b_c", TS: now, Value: 1},                 // these two collide after renaming
		{DeviceID: d1, Metric: "a_b.c", TS: now, Value: 2},
	})
	if err := e.Store.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	err = e.Store.Write(ctx, func(tx *sql.Tx) error {
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO probes(id, device_id, name, kind, target, enabled, last_ok, last_checked_at, created_at) VALUES
				(1, ?, 'site', 'http', 'https://example.com', 1, 1, ?, 1),
				(2, ?, 'db', 'tcp', '10.0.0.5:5432', 1, 0, ?, 1),
				(3, ?, 'never-run', 'tcp', '10.0.0.6:22', 1, NULL, 0, 1),
				(4, ?, 'switched-off', 'tcp', '10.0.0.7:22', 0, 1, ?, 1)`, []any{d1, now, d1, now, d2, d2, now}},
			{`INSERT INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail) VALUES (1, ?, 1, 30, ''), (1, ?, 1, 12, ''), (2, ?, 0, 0, 'refused'), (4, ?, 1, 5, '')`, []any{now - 60000, now, now, now}},
			{`INSERT INTO alerts(device_id, key, kind, severity, title, detail, fired_at) VALUES (?, 'k1', 'metric', 'warning', 't', 'd', ?), (?, 'k2', 'offline', 'critical', 't', 'd', ?)`, []any{d1, now, d2, now}},
		} {
			if _, err := tx.Exec(q.sql, q.args...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	exp := New(Options{Store: e.Store, Clock: e.Clock, Online: func(id int64) bool { return id == d1 }})
	exp.RegisterRoutes(e.Server)
	return &seeded{e: e, exp: exp, d1: d1, d2: d2, now: now}
}

func family(t *testing.T, fams []promtext.Family, name string) promtext.Family {
	t.Helper()
	for _, f := range fams {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("family %s missing", name)
	return promtext.Family{}
}

func hasFamily(fams []promtext.Family, name string) bool {
	for _, f := range fams {
		if f.Name == name {
			return true
		}
	}
	return false
}

// sample returns the sample whose labels include every pair in want.
func sample(t *testing.T, f promtext.Family, want map[string]string) promtext.Sample {
	t.Helper()
next:
	for _, s := range f.Samples {
		for k, v := range want {
			if got, ok := s.Labels[k]; !ok || got != v {
				continue next
			}
		}
		return s
	}
	t.Fatalf("%s has no sample with labels %v; samples: %+v", f.Name, want, f.Samples)
	return promtext.Sample{}
}

func TestExport_Shape(t *testing.T) {
	s := seed(t)
	var buf bytes.Buffer
	if err := s.exp.Export(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	fams, err := promtext.Parse(strings.NewReader(out))
	if err != nil {
		t.Fatalf("output is not valid exposition text: %v\n%s", err, out)
	}
	id1, id2 := strconv.FormatInt(s.d1, 10), strconv.FormatInt(s.d2, 10)

	// Every family has HELP and TYPE, and every series sample has exactly the three labels.
	fixed := map[string]bool{"ovp_device_up": true, "ovp_probe_up": true, "ovp_probe_latency_ms": true, "ovp_alerts_firing": true}
	for _, f := range fams {
		if f.Help == "" || !strings.Contains(out, "# TYPE "+f.Name+" ") {
			t.Errorf("%s lacks HELP or TYPE", f.Name)
		}
		if !strings.HasPrefix(f.Name, "ovp_") {
			t.Errorf("unexpected family %s", f.Name)
		}
		if fixed[f.Name] {
			continue
		}
		for _, sm := range f.Samples {
			if len(sm.Labels) != 3 || sm.TS == 0 {
				t.Errorf("%s sample %+v: want labels device, device_id, label and a timestamp", f.Name, sm)
			}
			if _, ok := sm.Labels["label"]; !ok {
				t.Errorf("%s sample without label: %+v", f.Name, sm)
			}
		}
	}

	cpu := family(t, fams, "ovp_cpu_usage")
	if cpu.Type != "gauge" || len(cpu.Samples) != 2 {
		t.Fatalf("cpu family = %+v", cpu)
	}
	c1 := sample(t, cpu, map[string]string{"device_id": id1})
	if c1.Labels["device"] != nastyName || c1.Labels["label"] != "" || c1.Value != 42.5 || c1.TS != s.now {
		t.Fatalf("cpu sample of device 1 = %+v", c1)
	}
	if c2 := sample(t, cpu, map[string]string{"device_id": id2}); c2.Labels["device"] != "nas" || c2.Value != 7 || c2.TS != s.now-1000 {
		t.Fatalf("cpu sample of device 2 = %+v", c2)
	}

	disk := family(t, fams, "ovp_disk_usage")
	if len(disk.Samples) != 2 || sample(t, disk, map[string]string{"label": "/mnt/a \"b\""}).Value != 55 {
		t.Fatalf("disk family = %+v", disk)
	}
	if f := family(t, fams, "ovp_net_rx_total"); f.Type != "counter" || sample(t, f, map[string]string{"label": "eth0"}).Value != 123456789 {
		t.Fatalf("net family = %+v", f)
	}
	if f := family(t, fams, "ovp_mem_total"); f.Type != "untyped" {
		t.Fatalf("mem.total type = %s, want untyped", f.Type)
	}
	if hasFamily(fams, "ovp_uptime") {
		t.Error("a series older than MaxAge was exported")
	}
	if f := family(t, fams, "ovp_a_b_c"); len(f.Samples) != 1 {
		t.Fatalf("colliding names: %+v", f)
	}

	up := family(t, fams, "ovp_device_up")
	if up.Type != "gauge" || len(up.Samples) != 2 ||
		sample(t, up, map[string]string{"device_id": id1}).Value != 1 ||
		sample(t, up, map[string]string{"device_id": id2, "device": "nas"}).Value != 0 {
		t.Fatalf("device_up = %+v", up)
	}
	for _, sm := range up.Samples {
		if sm.TS != 0 || sm.Value == 9 {
			t.Fatalf("device_up sample = %+v (the device.up series must not leak in)", sm)
		}
	}

	pu := family(t, fams, "ovp_probe_up")
	if len(pu.Samples) != 2 {
		t.Fatalf("probe_up = %+v, want only the two enabled probes that have run", pu)
	}
	p1 := sample(t, pu, map[string]string{"probe_id": "1"})
	if p1.Value != 1 || p1.Labels["probe"] != "site" || p1.Labels["kind"] != "http" || p1.Labels["device_id"] != id1 || p1.Labels["device"] != nastyName {
		t.Fatalf("probe 1 = %+v", p1)
	}
	if sample(t, pu, map[string]string{"probe_id": "2"}).Value != 0 {
		t.Fatal("probe 2 should be down")
	}
	pl := family(t, fams, "ovp_probe_latency_ms")
	if len(pl.Samples) != 2 || sample(t, pl, map[string]string{"probe_id": "1"}).Value != 12 {
		t.Fatalf("probe_latency = %+v", pl)
	}

	al := family(t, fams, "ovp_alerts_firing")
	if len(al.Samples) != 3 ||
		sample(t, al, map[string]string{"severity": "info"}).Value != 0 ||
		sample(t, al, map[string]string{"severity": "warning"}).Value != 1 ||
		sample(t, al, map[string]string{"severity": "critical"}).Value != 1 {
		t.Fatalf("alerts_firing = %+v", al)
	}
}

func TestExport_EmptyHub(t *testing.T) {
	e := hubtest.New(t)
	exp := New(Options{Store: e.Store, Clock: e.Clock, Online: e.Ingest.Online})
	var buf bytes.Buffer
	if err := exp.Export(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	fams, err := promtext.Parse(&buf)
	if err != nil {
		t.Fatal(err)
	}
	// With no devices only the alert counters have samples.
	if al := family(t, fams, "ovp_alerts_firing"); len(al.Samples) != 3 {
		t.Fatalf("alerts_firing = %+v", al)
	}
}

func TestMetricsRoute_AuthAndContract(t *testing.T) {
	s := seed(t)

	if resp := s.e.Do(hubtest.Anonymous, http.MethodGet, "/metrics", nil); resp.Status != http.StatusUnauthorized {
		t.Fatalf("anonymous /metrics = %d, want 401", resp.Status)
	}
	// Any role's token will do.
	if resp := s.e.Do(auth.RoleViewer, http.MethodGet, "/metrics", nil); resp.Status != http.StatusOK {
		t.Fatalf("/metrics with a viewer token = %d: %s", resp.Status, resp.Body)
	}

	// A read-scope token is enough. Do checks status and media type against openapi.yaml.
	resp := s.e.Do(hubtest.ReadOnly, http.MethodGet, "/metrics", nil)
	if resp.Status != http.StatusOK {
		t.Fatalf("/metrics with read token = %d: %s", resp.Status, resp.Body)
	}
	if ct := resp.Header.Get("Content-Type"); ct != promtext.ContentType {
		t.Fatalf("Content-Type = %q", ct)
	}
	fams, err := promtext.Parse(bytes.NewReader(resp.Body))
	if err != nil || !hasFamily(fams, "ovp_cpu_usage") {
		t.Fatalf("body does not parse or lacks ovp_cpu_usage: %v", err)
	}
}
```

- [ ] **Step 8.6: 运行测试确认失败**

Run: `go test ./hub/promexport 2>&1 | head -n 6`
Expected: 编译失败，含 `undefined: Exporter`、`undefined: New`。

- [ ] **Step 8.7: 写导出器**

创建 `hub/promexport/promexport.go`：

```go
// Package promexport serves the hub's aggregated Prometheus endpoint, GET /metrics.
package promexport

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/promtext"
)

// MaxAge bounds which series are exported: only those updated within this
// window. The slowest collector reports every 6 hours.
const MaxAge = 24 * time.Hour

const (
	nameDeviceUp     = "ovp_device_up"
	nameProbeUp      = "ovp_probe_up"
	nameProbeLatency = "ovp_probe_latency_ms"
	nameAlertsFiring = "ovp_alerts_firing"
)

var fixedNames = map[string]bool{
	nameDeviceUp: true, nameProbeUp: true, nameProbeLatency: true, nameAlertsFiring: true,
}

// Options configures an Exporter.
type Options struct {
	Store  *store.Store
	Clock  clock.Clock
	Online func(deviceID int64) bool
}

// Exporter renders the latest value of every series in the text exposition format.
type Exporter struct{ opt Options }

// New returns an Exporter.
func New(o Options) *Exporter { return &Exporter{opt: o} }

// RegisterRoutes adds GET /metrics. Any role may scrape, but only with an API token.
func (e *Exporter) RegisterRoutes(srv *api.Server) {
	srv.Handle("GET /metrics", auth.RoleViewer, e.handle)
}

func (e *Exporter) handle(w http.ResponseWriter, r *http.Request) error {
	p, ok := auth.FromContext(r.Context())
	if !ok || !p.ViaToken {
		return api.Error(http.StatusForbidden, "token_required",
			"GET /metrics needs an API token: Authorization: Bearer ovp_pat_...")
	}
	var buf bytes.Buffer
	if err := e.Export(r.Context(), &buf); err != nil {
		return err
	}
	w.Header().Set("Content-Type", promtext.ContentType)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
	return nil
}

// Export writes the whole exposition to w.
func (e *Exporter) Export(ctx context.Context, out io.Writer) error {
	st := e.opt.Store
	rows, err := st.LatestAll(ctx, e.opt.Clock.Now().Add(-MaxAge).UnixMilli())
	if err != nil {
		return err
	}
	devices, err := st.ListDevices(ctx)
	if err != nil {
		return err
	}
	probes, err := st.ListProbes(ctx, 0)
	if err != nil {
		return err
	}
	latencies, err := st.LatestProbeLatencies(ctx)
	if err != nil {
		return err
	}
	firing, err := st.FiringAlertCounts(ctx)
	if err != nil {
		return err
	}

	w := promtext.NewWriter(out)

	// ---- series ----
	type item struct {
		name string
		row  store.LatestRow
	}
	items := make([]item, 0, len(rows))
	for _, r := range rows {
		if n := promtext.MetricName(r.Metric); !fixedNames[n] {
			items = append(items, item{name: n, row: r})
		}
	}
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		switch {
		case a.name != b.name:
			return a.name < b.name
		case a.row.DeviceID != b.row.DeviceID:
			return a.row.DeviceID < b.row.DeviceID
		case a.row.Label != b.row.Label:
			return a.row.Label < b.row.Label
		default:
			return a.row.Metric < b.row.Metric
		}
	})
	var prevName string
	var prevDevice int64
	var prevLabel string
	for _, it := range items {
		newFamily := it.name != prevName
		if newFamily {
			w.Family(it.name, promtext.TypeFor(it.row.Metric), "OmniViewPlus metric "+it.row.Metric)
		} else if it.row.DeviceID == prevDevice && it.row.Label == prevLabel {
			continue // two internal metrics map to the same exported name; keep the first
		}
		prevName, prevDevice, prevLabel = it.name, it.row.DeviceID, it.row.Label
		w.Sample(it.name, []promtext.Label{
			{Name: "device", Value: it.row.Device},
			{Name: "device_id", Value: strconv.FormatInt(it.row.DeviceID, 10)},
			{Name: "label", Value: it.row.Label},
		}, it.row.Value, it.row.TS)
	}

	// ---- devices ----
	sort.Slice(devices, func(i, j int) bool { return devices[i].ID < devices[j].ID })
	deviceName := make(map[int64]string, len(devices))
	w.Family(nameDeviceUp, "gauge", "Whether the device's agent is connected to the hub (1) or not (0).")
	for _, d := range devices {
		deviceName[d.ID] = d.Name
		up := 0.0
		if e.opt.Online != nil && e.opt.Online(d.ID) {
			up = 1
		}
		w.Sample(nameDeviceUp, []promtext.Label{
			{Name: "device", Value: d.Name},
			{Name: "device_id", Value: strconv.FormatInt(d.ID, 10)},
		}, up, 0)
	}

	// ---- probes ----
	sort.Slice(probes, func(i, j int) bool { return probes[i].ID < probes[j].ID })
	probeLabels := func(p store.Probe) []promtext.Label {
		dev, devID := "", ""
		if p.DeviceID != 0 { // 0: executed by the hub itself
			dev, devID = deviceName[p.DeviceID], strconv.FormatInt(p.DeviceID, 10)
		}
		return []promtext.Label{
			{Name: "probe", Value: p.Name},
			{Name: "probe_id", Value: strconv.FormatInt(p.ID, 10)},
			{Name: "kind", Value: p.Kind},
			{Name: "device", Value: dev},
			{Name: "device_id", Value: devID},
		}
	}
	active := probes[:0:0]
	for _, p := range probes {
		if p.Enabled && p.LastOK != nil {
			active = append(active, p)
		}
	}
	w.Family(nameProbeUp, "gauge", "Result of the probe's most recent check: 1 passed, 0 failed.")
	for _, p := range active {
		v := 0.0
		if *p.LastOK {
			v = 1
		}
		w.Sample(nameProbeUp, probeLabels(p), v, 0)
	}
	w.Family(nameProbeLatency, "gauge", "Latency of the probe's most recent check in milliseconds.")
	for _, p := range active {
		if ms, ok := latencies[p.ID]; ok {
			w.Sample(nameProbeLatency, probeLabels(p), float64(ms), 0)
		}
	}

	// ---- alerts ----
	w.Family(nameAlertsFiring, "gauge", "Number of alerts currently firing, by severity.")
	for _, sev := range []string{"info", "warning", "critical"} {
		w.Sample(nameAlertsFiring, []promtext.Label{{Name: "severity", Value: sev}}, float64(firing[sev]), 0)
	}

	return w.Flush()
}
```

- [ ] **Step 8.8: 运行测试确认通过**

Run: `go test ./hub/promexport ./hub/store -v 2>&1 | grep -E "^(--- |ok|FAIL)"`
Expected: `TestExport_Shape`、`TestExport_EmptyHub`、`TestMetricsRoute_AuthAndContract`、`TestPromExportQueries` 以及 `hub/store` 原有测试全部 `--- PASS`，两个包均 `ok`。

- [ ] **Step 8.9: 接入 serve**

在 `hub/cmd/ovp-hub/serve.go` 的 `(*app).serve` 中，Task 5 插入的 `ssoSvc.RegisterRoutes(a.api)` 之后（仍在 `// wire:update` 标记之上）插入。字段名是跨计划约定，原样使用：

```go
	// promexport (phase-2 plan 5): GET /metrics.
	promexport.New(promexport.Options{Store: a.st, Clock: a.clk, Online: a.ing.Online}).RegisterRoutes(a.api)
```

并在 import 中加入 `"github.com/tsix2019/omniviewplus/hub/promexport"`。

Run: `go build -tags nowebui ./hub/cmd/ovp-hub && go vet -tags nowebui ./hub/...`
Expected: 无输出。

- [ ] **Step 8.10: 手动验证（`promtool`，对应验收标准 8）**

需要本机有 `promtool`（Prometheus 发行包自带）。启动一个带数据的服务端（至少连着一台采集端、配置了一个探测），在面板「账号 → API 令牌」创建一个 `read` 范围的令牌，然后：

```bash
export OVP_PAT='ovp_pat_...'   # the token just created
curl -fsS -H "Authorization: Bearer $OVP_PAT" http://127.0.0.1:4399/metrics > /tmp/ovp-metrics.txt
head -n 12 /tmp/ovp-metrics.txt
promtool check metrics < /tmp/ovp-metrics.txt; echo "exit=$?"
```

Expected:

- `head` 的输出以 `# HELP ovp_` 开头，含形如 `ovp_cpu_usage{device="...",device_id="1",label=""} 3.2 17...` 的行。
- `promtool` 不得报任何解析错误（`error while linting: text format parsing error ...`）。
- 第 1 期的指标集下，`promtool` 只允许出现下面这一条风格提示，并因此以 `exit=3` 结束：

```
ovp_probe_latency_ms metric names should not contain abbreviated units
```

- 第 2 期计划 1、3 的采集器上线后，还允许出现这两条（指标名由规格第 4、7 节定死）：

```
ovp_smart_power_on_hours use base unit "seconds" instead of "hours"
ovp_traffic_days_left use base unit "seconds" instead of "days"
```

出现任何其他提示都必须修复。这三条提示与规格定死的名字冲突，处理方式见文末「规格澄清」第 5 条。把本次 `promtool` 的完整输出贴进 PR 描述。

再用 Prometheus 实际抓取一次，`prometheus.yml` 片段：

```yaml
scrape_configs:
  - job_name: omniviewplus
    metrics_path: /metrics
    authorization:
      type: Bearer
      credentials: ovp_pat_...
    static_configs:
      - targets: ["127.0.0.1:4399"]
```

Expected: Prometheus 的 Targets 页面中该目标状态为 `UP`，查询 `ovp_device_up` 有结果。

- [ ] **Step 8.11: 提交**

```bash
git add hub/store/promexport.go hub/store/promexport_test.go hub/promexport hub/cmd/ovp-hub proto/openapi.yaml
git commit -m "feat(hub): Prometheus /metrics endpoint with latest series values"
```

---

### Task 9: 采集端可选的本机 `/metrics`

设置 `OVP_METRICS_LISTEN`（如 `127.0.0.1:9101`）后，采集端在该地址提供 `GET /metrics`，输出最近一次采集的样本；默认不监听（总体设计 4.1：采集端默认不监听任何端口）。

- 输出：`ovp_<指标名下划线化>{label="…"} 值 采集时间毫秒`，类型规则同 Task 7。采集端不知道自己在服务端的名称和 ID，所以没有 `device`、`device_id` 标签。
- 端点没有认证。监听地址不是回环地址时启动日志给出一条警告。
- 监听失败（端口被占用等）时采集端启动失败并报错，不静默忽略。
- 新增配置项：环境变量 `OVP_METRICS_LISTEN`、参数 `--metrics-listen`、文件键 `metrics_listen`，默认空。

**Files:**
- Create: `agent/metricsexport/metricsexport.go`
- Test: `agent/metricsexport/metricsexport_test.go`
- Create: `agent/config/metrics.go`
- Test: `agent/config/metrics_test.go`
- Modify: `agent/config/config.go`（结构体 `Config`、方法 `options`、函数 `Load`；A8）
- Modify: `agent/cmd/ovp-agent/run.go`（函数 `serve` 中两处；A8）

**Interfaces:**
- Consumes（第 1 期规格 7.3）: `collector.Sample{Metric string; Label string; Value float64}`
- Consumes（Task 7）: `promtext.MetricName`、`promtext.TypeFor`、`promtext.NewWriter`、`promtext.Label`、`promtext.ContentType`、`promtext.Parse`
- Consumes（第 1 期计划 2，A8）: `config.Load(args []string, getenv func(string) string) (*config.Config, error)`、`(*config.Config).options() []option`、测试辅助 `writeFile(t *testing.T, content string) string` 与 `env(m map[string]string) func(string) string`（`agent/config` 的测试文件）；`agent/cmd/ovp-agent/run.go` 的 `serve(ctx, cfg, clk, exit) int` 及其局部变量 `log`、`fail`、`runner`、`samples`、`clk`，`transport.Options.Collect func(ctx context.Context) []*ovpv1.Sample`；`(*collector.Runner).Collect(ctx) []collector.Sample`（返回的切片下一次调用时会被复用）
- Produces:

```go
package metricsexport

type Exporter struct{ /* ... */ }
func New() *Exporter
func (e *Exporter) Update(samples []collector.Sample, at time.Time) // copies samples
func (e *Exporter) ServeHTTP(w http.ResponseWriter, r *http.Request) // GET|HEAD /metrics only
func Write(w io.Writer, samples []collector.Sample, atMS int64) error
func Serve(ctx context.Context, ln net.Listener, e *Exporter) error  // returns nil after ctx is cancelled
func Exposed(addr string) bool                                       // true unless addr is a loopback host:port

// agent/config
//   Config.MetricsListen string `yaml:"metrics_listen,omitempty"`; options() entry OVP_METRICS_LISTEN / --metrics-listen
func validateMetricsListen(addr string) error
```

- [ ] **Step 9.1: 写失败的测试**

创建 `agent/metricsexport/metricsexport_test.go`：

```go
package metricsexport

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/collector"
	"github.com/tsix2019/omniviewplus/internal/promtext"
)

var at = time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)

func testSamples() []collector.Sample {
	return []collector.Sample{ // deliberately not grouped by metric
		{Metric: "disk.usage", Label: "/", Value: 80},
		{Metric: "cpu.usage", Value: 12.5},
		{Metric: "net.rx_total", Label: "eth0", Value: 1000},
		{Metric: "disk.usage", Label: "/mnt/a \"b\"\\c\nd", Value: 55},
		{Metric: "mem.total", Value: 16e9},
		{Metric: "disk.usage", Label: "/", Value: 81}, // duplicate series: first one wins
	}
}

func TestWrite_ShapeAndGrouping(t *testing.T) {
	var buf bytes.Buffer
	if err := Write(&buf, testSamples(), at.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	fams, err := promtext.Parse(&buf)
	if err != nil {
		t.Fatalf("output is not valid exposition text: %v", err)
	}
	byName := map[string]promtext.Family{}
	for _, f := range fams {
		byName[f.Name] = f
		if f.Help == "" {
			t.Errorf("%s has no HELP", f.Name)
		}
		for _, s := range f.Samples {
			if s.TS != at.UnixMilli() || len(s.Labels) != 1 {
				t.Errorf("%s sample %+v: want one label and the collection timestamp", f.Name, s)
			}
		}
	}
	if len(fams) != 4 {
		t.Fatalf("families = %d, want 4", len(fams))
	}
	if f := byName["ovp_cpu_usage"]; f.Type != "gauge" || f.Samples[0].Value != 12.5 || f.Samples[0].Labels["label"] != "" {
		t.Fatalf("cpu = %+v", f)
	}
	if f := byName["ovp_net_rx_total"]; f.Type != "counter" || f.Samples[0].Labels["label"] != "eth0" {
		t.Fatalf("net = %+v", f)
	}
	if f := byName["ovp_mem_total"]; f.Type != "untyped" {
		t.Fatalf("mem.total type = %s", f.Type)
	}
	disk := byName["ovp_disk_usage"]
	if len(disk.Samples) != 2 {
		t.Fatalf("disk samples = %+v", disk.Samples)
	}
	seen := map[string]float64{}
	for _, s := range disk.Samples {
		seen[s.Labels["label"]] = s.Value
	}
	if seen["/"] != 80 || seen["/mnt/a \"b\"\\c\nd"] != 55 {
		t.Fatalf("disk values = %v", seen)
	}
}

func TestExporter_HTTP(t *testing.T) {
	e := New()
	get := func(method, path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
		return rec
	}

	// Before the first collection: a valid, empty exposition.
	rec := get(http.MethodGet, "/metrics")
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 || rec.Header().Get("Content-Type") != promtext.ContentType {
		t.Fatalf("empty exporter: %d %q %q", rec.Code, rec.Body, rec.Header().Get("Content-Type"))
	}

	src := testSamples()
	e.Update(src, at)
	src[1].Value = 99 // the exporter must hold its own copy
	rec = get(http.MethodGet, "/metrics")
	fams, err := promtext.Parse(rec.Body)
	if err != nil || len(fams) != 4 {
		t.Fatalf("after update: %v, %d families", err, len(fams))
	}
	for _, f := range fams {
		if f.Name == "ovp_cpu_usage" && f.Samples[0].Value != 12.5 {
			t.Fatalf("exporter shares the caller's slice: %+v", f.Samples[0])
		}
	}

	if rec := get(http.MethodPost, "/metrics"); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST = %d, want 405", rec.Code)
	}
	if rec := get(http.MethodGet, "/"); rec.Code != http.StatusNotFound {
		t.Fatalf("GET / = %d, want 404", rec.Code)
	}
}

func TestServe_StopsWhenContextIsCancelled(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	e := New()
	e.Update(testSamples(), at)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, ln, e) }()

	resp, err := http.Get("http://" + ln.Addr().String() + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !bytes.Contains(body, []byte("ovp_cpu_usage")) {
		t.Fatalf("GET over TCP: %d %s", resp.StatusCode, body)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve returned %v, want nil", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Serve did not return after the context was cancelled")
	}
}

func TestExposed(t *testing.T) {
	cases := map[string]bool{
		"127.0.0.1:9101": false,
		"[::1]:9101":     false,
		"localhost:9101": false,
		":9101":          true,
		"0.0.0.0:9101":   true,
		"192.168.1.5:91": true,
		"example.com:91": true,
		"garbage":        true,
	}
	for addr, want := range cases {
		if got := Exposed(addr); got != want {
			t.Errorf("Exposed(%q) = %v, want %v", addr, got, want)
		}
	}
}
```

创建 `agent/config/metrics_test.go`：

```go
package config

import "testing"

func TestValidateMetricsListen(t *testing.T) {
	for _, ok := range []string{"", "127.0.0.1:9101", "[::1]:9101", ":9101", "localhost:1"} {
		if err := validateMetricsListen(ok); err != nil {
			t.Errorf("%q rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{"9101", "127.0.0.1", "127.0.0.1:0", "127.0.0.1:70000", "127.0.0.1:http", "http://127.0.0.1:9101"} {
		if err := validateMetricsListen(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestLoad_MetricsListen(t *testing.T) {
	// writeFile and env are the helpers of phase-1 plan 2's config_test.go.
	vars := map[string]string{
		"OVP_HUB":       "https://hub.example.com",
		"OVP_TOKEN":     "ovp_dev_0123456789012345678901234567890123456789012",
		"OVP_STATE_DIR": t.TempDir(),
	}
	empty := writeFile(t, "")

	cfg, err := Load([]string{"--config", empty}, env(vars))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.MetricsListen != "" {
		t.Fatalf("default MetricsListen = %q, want empty (no listener)", cfg.MetricsListen)
	}

	// The config file key.
	if cfg, err = Load([]string{"--config", writeFile(t, "metrics_listen: 127.0.0.1:9000\n")}, env(vars)); err != nil || cfg.MetricsListen != "127.0.0.1:9000" {
		t.Fatalf("from file: %+v, %v", cfg, err)
	}

	vars["OVP_METRICS_LISTEN"] = "127.0.0.1:9101"
	if cfg, err = Load([]string{"--config", empty}, env(vars)); err != nil || cfg.MetricsListen != "127.0.0.1:9101" {
		t.Fatalf("from env: %+v, %v", cfg, err)
	}
	// The command line wins over the environment.
	if cfg, err = Load([]string{"--config", empty, "--metrics-listen", "127.0.0.1:9200"}, env(vars)); err != nil || cfg.MetricsListen != "127.0.0.1:9200" {
		t.Fatalf("from flag: %+v, %v", cfg, err)
	}
	vars["OVP_METRICS_LISTEN"] = "not-an-address"
	if _, err = Load([]string{"--config", empty}, env(vars)); err == nil {
		t.Fatal("invalid OVP_METRICS_LISTEN accepted")
	}
}
```

- [ ] **Step 9.2: 运行测试确认失败**

Run: `go test ./agent/metricsexport ./agent/config 2>&1 | head -n 10`
Expected: 两个包都编译失败，含 `undefined: Write`、`undefined: validateMetricsListen`、`cfg.MetricsListen undefined`。

- [ ] **Step 9.3: 写导出器**

创建 `agent/metricsexport/metricsexport.go`：

```go
// Package metricsexport serves the agent's optional local Prometheus endpoint.
// It is off unless OVP_METRICS_LISTEN is set.
package metricsexport

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/agent/collector"
	"github.com/tsix2019/omniviewplus/internal/promtext"
)

// Exporter holds the samples of the most recent collection.
type Exporter struct {
	mu      sync.RWMutex
	samples []collector.Sample
	atMS    int64
}

// New returns an empty Exporter.
func New() *Exporter { return &Exporter{} }

// Update replaces the exported samples with a copy of the latest collection.
func (e *Exporter) Update(samples []collector.Sample, at time.Time) {
	cp := make([]collector.Sample, len(samples))
	copy(cp, samples)
	e.mu.Lock()
	e.samples, e.atMS = cp, at.UnixMilli()
	e.mu.Unlock()
}

// ServeHTTP answers GET /metrics.
func (e *Exporter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/metrics" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// The slice is replaced, never modified, so it is safe to use after unlocking.
	e.mu.RLock()
	samples, atMS := e.samples, e.atMS
	e.mu.RUnlock()
	w.Header().Set("Content-Type", promtext.ContentType)
	_ = Write(w, samples, atMS)
}

// Write renders samples as text exposition, one family per metric.
func Write(w io.Writer, samples []collector.Sample, atMS int64) error {
	type item struct {
		name string
		s    collector.Sample
	}
	items := make([]item, len(samples))
	for i, s := range samples {
		items[i] = item{name: promtext.MetricName(s.Metric), s: s}
	}
	// Stable: among duplicates of one series the first collected sample is kept.
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].name != items[j].name {
			return items[i].name < items[j].name
		}
		return items[i].s.Label < items[j].s.Label
	})
	pw := promtext.NewWriter(w)
	prevName, prevLabel := "", ""
	for i, it := range items {
		if i == 0 || it.name != prevName {
			pw.Family(it.name, promtext.TypeFor(it.s.Metric), "OmniViewPlus metric "+it.s.Metric)
		} else if it.s.Label == prevLabel {
			continue
		}
		prevName, prevLabel = it.name, it.s.Label
		pw.Sample(it.name, []promtext.Label{{Name: "label", Value: it.s.Label}}, it.s.Value, atMS)
	}
	return pw.Flush()
}

// Serve serves e on ln until ctx is cancelled, then shuts down and returns nil.
func Serve(ctx context.Context, ln net.Listener, e *Exporter) error {
	srv := &http.Server{Handler: e, ReadHeaderTimeout: 5 * time.Second}
	stopped := make(chan struct{})
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
		close(stopped)
	}()
	err := srv.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		<-stopped
		return nil
	}
	return err
}

// Exposed reports whether addr accepts connections from other hosts.
func Exposed(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return true
	}
	if host == "localhost" {
		return false
	}
	ip := net.ParseIP(host)
	return ip == nil || !ip.IsLoopback()
}
```

- [ ] **Step 9.4: 写配置校验函数**

创建 `agent/config/metrics.go`：

```go
package config

import (
	"fmt"
	"net"
	"strconv"
)

// validateMetricsListen checks OVP_METRICS_LISTEN: empty (no listener) or host:port.
func validateMetricsListen(addr string) error {
	if addr == "" {
		return nil
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("metrics_listen: %w", err)
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("metrics_listen: invalid port %q", port)
	}
	return nil
}
```

- [ ] **Step 9.5: 把配置项接入加载流程**

`metrics_listen` 与第 1 期计划 2 已有的可选字符串项 `public_ip_url` 形态相同：`agent/config/config.go` 中，配置文件靠 `Config` 的 yaml 标签解码，环境变量和命令行参数都由 `(*Config).options()` 表驱动，`Load` 只合并来源、不校验。第 2 期计划 1 可能已在这三处加过自己的条目，下面三处都是**追加**，保留已有内容：

1. 结构体 `Config`：紧接字段 `PublicIPURL` 那一行之后加一行：

```go
	MetricsListen string `yaml:"metrics_listen,omitempty"` // OVP_METRICS_LISTEN, --metrics-listen; empty: no local /metrics listener
```

2. 方法 `options()` 返回的切片：紧接 `{"OVP_PUBLIC_IP_URL", "public-ip-url", ...}` 那一项之后加一项（环境变量与命令行参数由它自动生效，`config.Usage` 也会列出它）：

```go
		{"OVP_METRICS_LISTEN", "metrics-listen", "listen address for a local Prometheus /metrics endpoint, e.g. 127.0.0.1:9101 (default: off)", &c.MetricsListen},
```

3. 函数 `Load`：在函数最后的 `return c, nil` 之前（`c.Hub = strings.TrimRight(c.Hub, "/")` 之后）加：

```go
	if err := validateMetricsListen(c.MetricsListen); err != nil {
		return nil, err
	}
```

第 1 期的 `TestLoadAllEnvKeys` 和 `TestSaveRoundTrip` 比较整个结构体；新字段在两边都是零值，不受影响。

Run: `go test ./agent/config -run 'TestValidateMetricsListen|TestLoad_MetricsListen' -v 2>&1 | grep -E "^(--- |ok|FAIL)"`
Expected: 两个测试 `--- PASS`，`ok`。

- [ ] **Step 9.6: 接入采集端主循环**

主循环是第 1 期计划 2 的 `agent/cmd/ovp-agent/run.go` 中的 `serve(ctx context.Context, cfg *config.Config, clk clock.Clock, exit func(int)) int`（A8）。它返回进程退出码，致命的启动错误经局部函数 `fail(err) int` 打印并返回 2；日志用局部变量 `log`（`*slog.Logger`）。每轮采集发生在传给 `transport.New` 的 `Collect` 回调里。第 2 期计划 1–4 也在 `serve` 里加过代码，下面两处按锚点行插入，不动其他内容：

(a) 在 `client, err = transport.New(transport.Options{` 所在语句之前（`var ( client *transport.Client; samples sampleBuf; … )` 声明块之前）插入。监听失败时采集端以退出码 2 结束（规格：不静默忽略）：

```go
	// Optional local Prometheus endpoint (phase-2 spec 8.5); off unless metrics_listen is set.
	var metricsExp *metricsexport.Exporter
	if cfg.MetricsListen != "" {
		ln, err := net.Listen("tcp", cfg.MetricsListen)
		if err != nil {
			return fail(fmt.Errorf("metrics_listen: %w", err))
		}
		if metricsexport.Exposed(cfg.MetricsListen) {
			log.Warn("the local /metrics endpoint has no authentication and is reachable from other hosts",
				"addr", cfg.MetricsListen)
		}
		metricsExp = metricsexport.New()
		go func() {
			if err := metricsexport.Serve(ctx, ln, metricsExp); err != nil {
				log.Error("local /metrics endpoint stopped", "err", err)
			}
		}()
		log.Info("serving local /metrics", "addr", ln.Addr().String())
	}
```

(b) 在 `transport.Options` 字面量里，把第 1 期的

```go
		Collect: func(ctx context.Context) []*ovpv1.Sample {
			return samples.convert(runner.Collect(ctx))
		},
```

整项替换为（`runner.Collect` 返回的切片会在下一轮被复用，`Update` 会复制一份；`collected` 这个名字避开了已有的 `samples` 变量）：

```go
		Collect: func(ctx context.Context) []*ovpv1.Sample {
			collected := runner.Collect(ctx)
			if metricsExp != nil {
				metricsExp.Update(collected, clk.Now())
			}
			return samples.convert(collected)
		},
```

`run.go` 的 import 中加入 `"net"` 和 `"github.com/tsix2019/omniviewplus/agent/metricsexport"`（`fmt` 已导入）。`metricsExp` 在 `client.Run(ctx)` 开始之前赋值完毕，之后只读，`Collect` 回调读取它没有数据竞争。

- [ ] **Step 9.7: 运行测试确认通过**

Run: `go test ./agent/... 2>&1 | tail -n 12`
Expected: 全部 `ok`（含 `agent/metricsexport`、`agent/config`）。

Run: `go build ./agent/cmd/ovp-agent && go list -deps ./agent/cmd/ovp-agent | grep -c "go-oidc\|oauth2\|minio" || true`
Expected: 构建成功；计数输出 `0`（采集端没有引入服务端专用依赖）。

- [ ] **Step 9.8: 手动验证**

```bash
OVP_METRICS_LISTEN=127.0.0.1:9101 ./ovp-agent run --hub http://127.0.0.1:4399 --token "$OVP_DEV_TOKEN" &
curl -fsS http://127.0.0.1:9101/metrics | head -n 6
curl -fsS http://127.0.0.1:9101/metrics | promtool check metrics; echo "exit=$?"
kill %1
```

Expected: 启动日志有 `serving local /metrics addr=127.0.0.1:9101`；`curl` 输出以 `# HELP ovp_` 开头；`promtool` 不报解析错误；只装了第 1 期采集器时应无任何提示且 `exit=0`，第 2 期采集器上线后只允许出现 Step 8.10 列出的已知提示。不设置 `OVP_METRICS_LISTEN` 时 `curl` 连接被拒绝。

- [ ] **Step 9.9: 提交**

```bash
git add agent/metricsexport agent/config agent/cmd/ovp-agent
git commit -m "feat(agent): optional local Prometheus endpoint via OVP_METRICS_LISTEN"
```

---

### Task 10: S3 客户端 `hub/backups3`（上传与保留清理）

测试方式的选择：查过 minio-go v7，它没有提供可替换的接口或内置假实现（`*minio.Client` 是具体类型），所以用 `httptest` 写一个最小的 S3 假服务，让真实的 minio-go 客户端对着它发请求。这样签名、路径风格、分块编码都走真实代码。

已核对的 minio-go v7 接口（pkg.go.dev 与仓库源码 `api.go`、`api-put-object*.go`、`api-list.go`、`api-remove.go`）：

```go
func minio.New(endpoint string, opts *minio.Options) (*minio.Client, error) // endpoint is host[:port], no scheme
type Options struct { Creds *credentials.Credentials; Secure bool; Transport http.RoundTripper; Region string; /* ... */ }
func credentials.NewStaticV4(id, secret, token string) *credentials.Credentials // package github.com/minio/minio-go/v7/pkg/credentials
func (c *Client) FPutObject(ctx context.Context, bucketName, objectName, filePath string, opts PutObjectOptions) (UploadInfo, error)
type PutObjectOptions struct { ContentType string; /* ... */ }
func (c *Client) ListObjects(ctx context.Context, bucketName string, opts ListObjectsOptions) <-chan ObjectInfo
type ListObjectsOptions struct { Prefix string; Recursive bool; /* ... */ }
type ObjectInfo struct { Key string; Size int64; LastModified time.Time; Err error; /* ... */ } // errors arrive in-band as Err
func (c *Client) RemoveObject(ctx context.Context, bucketName, objectName string, opts RemoveObjectOptions) error
```

假服务必须符合的线上行为（同样来自源码）：

- 设置了 `Region` 时客户端不会请求桶位置；端点是 IP 或非 AWS 域名时用路径风格：`/<bucket>/<key>`。
- 单次 PUT（对象不超过 16MiB 时）：期望 `200` 和 `ETag` 响应头。经明文 HTTP 发送时请求体是 `aws-chunked` 分块签名编码（`X-Amz-Content-Sha256` 以 `STREAMING-` 开头）：每块为 `<十六进制长度>;chunk-signature=…\r\n<数据>\r\n`，以长度 0 的块结束。假服务要解码后再保存。
- 列举：`GET /<bucket>/?list-type=2&prefix=…&delimiter=…&encoding-type=url…`，返回 `ListBucketResult` XML。
- 删除：`DELETE /<bucket>/<key>`，期望 `204`。

行为规则（规格 8.6）：

- 对象键为 `<prefix><本地备份文件名>`。`prefix` 去掉首尾 `/` 后非空时补一个结尾 `/`。
- 只接受形如 `ovp-YYYYMMDD-HHMMSS.db` 的文件名（第 1 期规格 8.6 的本地备份命名）。
- 清理：列出 `prefix` 下文件名匹配上述格式的对象，按文件名倒序（文件名内含时间，字典序即时间序），保留前 `keep` 个，删除其余。不匹配的对象一律不动。
- `endpoint` 可写 `https://host[:port]`、`http://host[:port]` 或 `host[:port]`（无协议时按 HTTPS）；不得带路径、查询串或用户信息。

**Files:**
- Modify: `go.mod`、`go.sum`
- Create: `hub/backups3/backups3.go`
- Test: `hub/backups3/fake_test.go`、`hub/backups3/backups3_test.go`

**Interfaces:**
- Consumes: 仅 minio-go 与标准库。
- Produces:

```go
package backups3

type Config struct {
    Endpoint  string
    Region    string
    Bucket    string
    Prefix    string
    AccessKey string
    SecretKey string
    Keep      int
}
func (c Config) Enabled() bool   // true when Endpoint or Bucket is set
func (c Config) Validate() error // endpoint form, bucket, keys, Keep >= 1

type Client struct{ /* ... */ }
// New validates cfg and builds a client. transport nil uses minio-go's default.
func New(cfg Config, transport http.RoundTripper) (*Client, error)
func (c *Client) ObjectKey(name string) string                          // prefix + name
func (c *Client) Upload(ctx context.Context, filePath, name string) error
func (c *Client) Prune(ctx context.Context) (removed []string, err error) // removed holds file names, newest first

// Test helpers in package backups3 (fake_test.go), used again by Task 11:
type fakeS3 struct{ /* ... */ }
func newFakeS3(t *testing.T) *fakeS3                                    // bucket "backups", access key "test-access-key"
func (f *fakeS3) put(key string, data []byte)
func (f *fakeS3) get(key string) ([]byte, bool)
func (f *fakeS3) keys() []string                                        // sorted
func (f *fakeS3) deny(put, del bool)                                    // make PUT / DELETE answer 403 AccessDenied
func newFakeClient(t *testing.T, prefix string, keep int) (*fakeS3, *Client)
```

- [ ] **Step 10.1: 加入依赖**

Run: `go get github.com/minio/minio-go/v7@latest`
Expected: 输出含 `go: added github.com/minio/minio-go/v7 v7.`。

- [ ] **Step 10.2: 写 S3 假服务**

创建 `hub/backups3/fake_test.go`：

```go
package backups3

import (
	"bufio"
	"crypto/md5"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// fakeS3 implements the four S3 operations the backup client uses, path-style:
// PUT object, list objects v2, DELETE object and get bucket location.
type fakeS3 struct {
	t         *testing.T
	srv       *httptest.Server
	bucket    string
	accessKey string

	mu      sync.Mutex
	objects map[string][]byte
	denyPut bool
	denyDel bool
}

func newFakeS3(t *testing.T) *fakeS3 {
	t.Helper()
	f := &fakeS3{t: t, bucket: "backups", accessKey: "test-access-key", objects: map[string][]byte{}}
	f.srv = httptest.NewServer(f)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeS3) put(key string, data []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.objects[key] = data
}

func (f *fakeS3) get(key string) ([]byte, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, ok := f.objects[key]
	return b, ok
}

func (f *fakeS3) keys() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, 0, len(f.objects))
	for k := range f.objects {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (f *fakeS3) deny(put, del bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.denyPut, f.denyDel = put, del
}

func s3Error(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>%s</Code><Message>%s</Message></Error>`, code, code)
}

// readS3Body returns the object bytes. Over plain HTTP minio-go sends the body
// "aws-chunked": <hex size>;chunk-signature=<sig>\r\n<data>\r\n ... 0;chunk-signature=<sig>\r\n\r\n
func readS3Body(r *http.Request) ([]byte, error) {
	if !strings.HasPrefix(r.Header.Get("X-Amz-Content-Sha256"), "STREAMING-") {
		return io.ReadAll(r.Body)
	}
	br := bufio.NewReader(r.Body)
	var out []byte
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return nil, fmt.Errorf("chunk header: %w", err)
		}
		sizeHex, _, _ := strings.Cut(strings.TrimRight(line, "\r\n"), ";")
		n, err := strconv.ParseInt(sizeHex, 16, 64)
		if err != nil {
			return nil, fmt.Errorf("chunk size %q: %w", sizeHex, err)
		}
		if n == 0 {
			return out, nil // trailers and the final CRLF are irrelevant here
		}
		chunk := make([]byte, n)
		if _, err := io.ReadFull(br, chunk); err != nil {
			return nil, fmt.Errorf("chunk data: %w", err)
		}
		out = append(out, chunk...)
		if _, err := br.ReadString('\n'); err != nil { // CRLF after the data
			return nil, fmt.Errorf("chunk end: %w", err)
		}
	}
}

type listEntry struct {
	Key          string `xml:"Key"`
	LastModified string `xml:"LastModified"`
	ETag         string `xml:"ETag"`
	Size         int    `xml:"Size"`
	StorageClass string `xml:"StorageClass"`
}

type listResult struct {
	XMLName     xml.Name    `xml:"http://s3.amazonaws.com/doc/2006-03-01/ ListBucketResult"`
	Name        string      `xml:"Name"`
	Prefix      string      `xml:"Prefix"`
	KeyCount    int         `xml:"KeyCount"`
	MaxKeys     int         `xml:"MaxKeys"`
	IsTruncated bool        `xml:"IsTruncated"`
	Contents    []listEntry `xml:"Contents"`
}

func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential="+f.accessKey+"/") {
		s3Error(w, http.StatusForbidden, "InvalidAccessKeyId")
		return
	}
	bucket, key, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if bucket != f.bucket {
		s3Error(w, http.StatusNotFound, "NoSuchBucket")
		return
	}
	q := r.URL.Query()
	switch {
	case r.Method == http.MethodGet && key == "" && q.Has("location"):
		w.Header().Set("Content-Type", "application/xml")
		io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><LocationConstraint xmlns="http://s3.amazonaws.com/doc/2006-03-01/">us-east-1</LocationConstraint>`)

	case r.Method == http.MethodGet && key == "" && q.Get("list-type") == "2":
		prefix := q.Get("prefix")
		res := listResult{Name: f.bucket, Prefix: prefix, MaxKeys: 1000}
		for _, k := range f.keys() {
			if strings.HasPrefix(k, prefix) {
				b, _ := f.get(k)
				res.Contents = append(res.Contents, listEntry{
					Key: k, LastModified: "2027-03-01T12:00:00.000Z", ETag: `"etag"`, Size: len(b), StorageClass: "STANDARD",
				})
			}
		}
		res.KeyCount = len(res.Contents)
		w.Header().Set("Content-Type", "application/xml")
		io.WriteString(w, xml.Header)
		_ = xml.NewEncoder(w).Encode(res)

	case r.Method == http.MethodPut && key != "":
		body, err := readS3Body(r)
		if err != nil {
			f.t.Errorf("fake S3: PUT %s: %v", key, err)
			s3Error(w, http.StatusBadRequest, "IncompleteBody")
			return
		}
		f.mu.Lock()
		denied := f.denyPut
		if !denied {
			f.objects[key] = body
		}
		f.mu.Unlock()
		if denied {
			s3Error(w, http.StatusForbidden, "AccessDenied")
			return
		}
		sum := md5.Sum(body)
		w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:])+`"`)
		w.WriteHeader(http.StatusOK)

	case r.Method == http.MethodDelete && key != "":
		f.mu.Lock()
		denied := f.denyDel
		if !denied {
			delete(f.objects, key)
		}
		f.mu.Unlock()
		if denied {
			s3Error(w, http.StatusForbidden, "AccessDenied")
			return
		}
		w.WriteHeader(http.StatusNoContent)

	default:
		f.t.Errorf("fake S3: unexpected request %s %s", r.Method, r.URL)
		s3Error(w, http.StatusMethodNotAllowed, "MethodNotAllowed")
	}
}

// newFakeClient returns a fake S3 and a real client pointed at it.
func newFakeClient(t *testing.T, prefix string, keep int) (*fakeS3, *Client) {
	t.Helper()
	f := newFakeS3(t)
	cl, err := New(Config{
		Endpoint:  f.srv.URL, // http://127.0.0.1:port
		Region:    "us-east-1",
		Bucket:    f.bucket,
		Prefix:    prefix,
		AccessKey: f.accessKey,
		SecretKey: "test-secret-key",
		Keep:      keep,
	}, nil)
	if err != nil {
		t.Fatalf("backups3.New: %v", err)
	}
	return f, cl
}
```

- [ ] **Step 10.3: 写失败的测试**

创建 `hub/backups3/backups3_test.go`：

```go
package backups3

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseEndpoint(t *testing.T) {
	ok := []struct {
		in     string
		host   string
		secure bool
	}{
		{"https://s3.example.com", "s3.example.com", true},
		{"https://s3.example.com/", "s3.example.com", true},
		{"http://192.168.1.10:9000", "192.168.1.10:9000", false},
		{"s3.eu-central-1.amazonaws.com", "s3.eu-central-1.amazonaws.com", true},
		{" minio.lan:9000 ", "minio.lan:9000", true},
	}
	for _, c := range ok {
		host, secure, err := parseEndpoint(c.in)
		if err != nil || host != c.host || secure != c.secure {
			t.Errorf("parseEndpoint(%q) = %q, %v, %v; want %q, %v", c.in, host, secure, err, c.host, c.secure)
		}
	}
	for _, bad := range []string{"", "ftp://s3.example.com", "https://s3.example.com/bucket", "https://s3.example.com?x=1", "https://key:secret@s3.example.com", "https://"} {
		if _, _, err := parseEndpoint(bad); err == nil {
			t.Errorf("parseEndpoint(%q) accepted", bad)
		}
	}
}

func TestConfig(t *testing.T) {
	if (Config{}).Enabled() {
		t.Error("empty config is enabled")
	}
	if !(Config{Bucket: "b"}).Enabled() || !(Config{Endpoint: "e"}).Enabled() {
		t.Error("a partly filled config must count as enabled so that Validate reports what is missing")
	}
	good := Config{Endpoint: "https://s3.example.com", Bucket: "b", AccessKey: "a", SecretKey: "s", Keep: 30}
	if err := good.Validate(); err != nil {
		t.Fatalf("good config rejected: %v", err)
	}
	for name, mut := range map[string]func(*Config){
		"no endpoint": func(c *Config) { c.Endpoint = "" },
		"no bucket":   func(c *Config) { c.Bucket = "" },
		"no access":   func(c *Config) { c.AccessKey = "" },
		"no secret":   func(c *Config) { c.SecretKey = "" },
		"keep zero":   func(c *Config) { c.Keep = 0 },
	} {
		c := good
		mut(&c)
		if err := c.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if _, err := New(c, nil); err == nil {
			t.Errorf("%s: New accepted", name)
		}
	}
}

func TestObjectKey(t *testing.T) {
	for prefix, want := range map[string]string{
		"":          "ovp-20270301-120000.db",
		"hub":       "hub/ovp-20270301-120000.db",
		"/hub/a/":   "hub/a/ovp-20270301-120000.db",
		"  hub/  ":  "hub/ovp-20270301-120000.db",
		"///":       "ovp-20270301-120000.db",
	} {
		_, cl := newFakeClient(t, prefix, 3)
		if got := cl.ObjectKey("ovp-20270301-120000.db"); got != want {
			t.Errorf("prefix %q: key = %q, want %q", prefix, got, want)
		}
	}
}

func writeBackupFile(t *testing.T, name string, size int) (string, []byte) {
	t.Helper()
	data := make([]byte, size)
	for i := range data {
		data[i] = byte(i*31 + i/251)
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path, data
}

func TestUploadThenPrune(t *testing.T) {
	ctx := context.Background()
	f, cl := newFakeClient(t, "hub/", 3)
	for _, k := range []string{
		"hub/ovp-20270225-030000.db",
		"hub/ovp-20270226-030000.db",
		"hub/ovp-20270227-030000.db",
		"hub/ovp-20270228-030000.db",
		"hub/notes.txt",                  // not a backup: never touched
		"hub/ovp-manual.db",              // not the backup name format: never touched
		"hub/old/ovp-20200101-000000.db", // nested: never touched
		"other/ovp-20200101-000000.db",   // other prefix: never touched
	} {
		f.put(k, []byte("old"))
	}

	// 200 KiB spans several 64 KiB signed chunks.
	path, data := writeBackupFile(t, "ovp-20270301-120000.db", 200<<10)
	if err := cl.Upload(ctx, path, "ovp-20270301-120000.db"); err != nil {
		t.Fatalf("Upload: %v", err)
	}
	got, ok := f.get("hub/ovp-20270301-120000.db")
	if !ok || !bytes.Equal(got, data) {
		t.Fatalf("stored object differs from the local file (present=%v, %d bytes, want %d)", ok, len(got), len(data))
	}

	removed, err := cl.Prune(ctx)
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if want := []string{"ovp-20270226-030000.db", "ovp-20270225-030000.db"}; !reflect.DeepEqual(removed, want) {
		t.Fatalf("removed = %v, want %v", removed, want)
	}
	wantKeys := []string{
		"hub/notes.txt",
		"hub/old/ovp-20200101-000000.db",
		"hub/ovp-20270227-030000.db",
		"hub/ovp-20270228-030000.db",
		"hub/ovp-20270301-120000.db",
		"hub/ovp-manual.db",
		"other/ovp-20200101-000000.db",
	}
	if got := f.keys(); !reflect.DeepEqual(got, wantKeys) {
		t.Fatalf("keys after prune = %v\nwant %v", got, wantKeys)
	}

	// Nothing more to remove.
	if removed, err := cl.Prune(ctx); err != nil || len(removed) != 0 {
		t.Fatalf("second Prune = %v, %v", removed, err)
	}
}

func TestUpload_NoPrefix(t *testing.T) {
	f, cl := newFakeClient(t, "", 30)
	path, data := writeBackupFile(t, "ovp-20270301-120000.db", 1024)
	if err := cl.Upload(context.Background(), path, "ovp-20270301-120000.db"); err != nil {
		t.Fatal(err)
	}
	if got, ok := f.get("ovp-20270301-120000.db"); !ok || !bytes.Equal(got, data) {
		t.Fatal("object not stored at the bucket root")
	}
}

func TestUpload_Errors(t *testing.T) {
	ctx := context.Background()
	f, cl := newFakeClient(t, "hub/", 3)
	path, _ := writeBackupFile(t, "ovp-20270301-120000.db", 1024)

	if err := cl.Upload(ctx, path, "../../etc/passwd"); err == nil {
		t.Fatal("unexpected object name accepted")
	}
	if err := cl.Upload(ctx, filepath.Join(t.TempDir(), "missing.db"), "ovp-20270301-120000.db"); err == nil {
		t.Fatal("missing local file accepted")
	}
	f.deny(true, false)
	err := cl.Upload(ctx, path, "ovp-20270301-120000.db")
	if err == nil || !strings.Contains(err.Error(), "AccessDenied") {
		t.Fatalf("denied upload: err = %v, want AccessDenied", err)
	}
	if len(f.keys()) != 0 {
		t.Fatalf("objects after failed uploads: %v", f.keys())
	}
}

func TestPrune_DeleteDenied(t *testing.T) {
	f, cl := newFakeClient(t, "hub/", 1)
	f.put("hub/ovp-20270227-030000.db", []byte("a"))
	f.put("hub/ovp-20270228-030000.db", []byte("b"))
	f.deny(false, true)
	removed, err := cl.Prune(context.Background())
	if err == nil || len(removed) != 0 {
		t.Fatalf("Prune with denied delete = %v, %v; want an error and nothing removed", removed, err)
	}
	if len(f.keys()) != 2 {
		t.Fatalf("keys = %v", f.keys())
	}
}
```

- [ ] **Step 10.4: 运行测试确认失败**

Run: `go test ./hub/backups3 2>&1 | head -n 8`
Expected: 编译失败，含 `undefined: New`、`undefined: Config`、`undefined: parseEndpoint`。

- [ ] **Step 10.5: 写实现**

创建 `hub/backups3/backups3.go`：

```go
// Package backups3 copies local database backups to S3-compatible storage and
// prunes old copies.
package backups3

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// Config mirrors the backup.s3.* settings.
type Config struct {
	Endpoint  string
	Region    string
	Bucket    string
	Prefix    string
	AccessKey string
	SecretKey string
	Keep      int
}

// Enabled reports whether the operator configured S3 at all. A partly filled
// configuration counts as enabled so that Validate can say what is missing.
func (c Config) Enabled() bool { return c.Endpoint != "" || c.Bucket != "" }

// Validate checks the configuration.
func (c Config) Validate() error {
	if _, _, err := parseEndpoint(c.Endpoint); err != nil {
		return err
	}
	if c.Bucket == "" {
		return errors.New("backup.s3.bucket is required")
	}
	if c.AccessKey == "" || c.SecretKey == "" {
		return errors.New("backup.s3.access_key and backup.s3.secret_key are required")
	}
	if c.Keep < 1 {
		return errors.New("backup.s3.keep must be at least 1")
	}
	return nil
}

// parseEndpoint accepts "https://host[:port]", "http://host[:port]" or
// "host[:port]" (HTTPS) and returns what minio.New expects: the bare host and
// whether to use TLS.
func parseEndpoint(raw string) (host string, secure bool, err error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", false, errors.New("backup.s3.endpoint is required")
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return "", false, fmt.Errorf("backup.s3.endpoint %q is not a host or URL", raw)
	}
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.User != nil {
		return "", false, fmt.Errorf("backup.s3.endpoint %q must be only scheme, host and port", raw)
	}
	switch u.Scheme {
	case "https":
		return u.Host, true, nil
	case "http":
		return u.Host, false, nil
	}
	return "", false, fmt.Errorf("backup.s3.endpoint %q: scheme must be http or https", raw)
}

func normalizePrefix(p string) string {
	p = strings.Trim(strings.TrimSpace(p), "/")
	if p == "" {
		return ""
	}
	return p + "/"
}

// backupName matches the local backup file names of phase-1 spec 8.6.
var backupName = regexp.MustCompile(`^ovp-\d{8}-\d{6}\.db$`)

// Client uploads and prunes backups in one bucket and prefix.
type Client struct {
	mc     *minio.Client
	bucket string
	prefix string
	keep   int
}

// New validates cfg and builds a client. A nil transport uses minio-go's default.
func New(cfg Config, transport http.RoundTripper) (*Client, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	host, secure, err := parseEndpoint(cfg.Endpoint)
	if err != nil {
		return nil, err
	}
	mc, err := minio.New(host, &minio.Options{
		Creds:     credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure:    secure,
		Region:    cfg.Region,
		Transport: transport,
	})
	if err != nil {
		return nil, fmt.Errorf("backup.s3: %w", err)
	}
	return &Client{mc: mc, bucket: cfg.Bucket, prefix: normalizePrefix(cfg.Prefix), keep: cfg.Keep}, nil
}

// ObjectKey returns the object key for a backup file name.
func (c *Client) ObjectKey(name string) string { return c.prefix + name }

// Upload stores the local file under the same name.
func (c *Client) Upload(ctx context.Context, filePath, name string) error {
	if !backupName.MatchString(name) {
		return fmt.Errorf("backups3: unexpected backup name %q", name)
	}
	_, err := c.mc.FPutObject(ctx, c.bucket, c.ObjectKey(name), filePath,
		minio.PutObjectOptions{ContentType: "application/vnd.sqlite3"})
	return err
}

// Prune deletes all but the newest Keep backups under the prefix and returns
// the removed file names, newest first. Objects that do not look like backups
// are never touched.
func (c *Client) Prune(ctx context.Context) ([]string, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel() // stops the listing goroutine if we return early

	var names []string
	for obj := range c.mc.ListObjects(ctx, c.bucket, minio.ListObjectsOptions{Prefix: c.prefix + "ovp-", Recursive: true}) {
		if obj.Err != nil {
			return nil, obj.Err
		}
		if name := strings.TrimPrefix(obj.Key, c.prefix); backupName.MatchString(name) {
			names = append(names, name)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names))) // the name embeds the time

	var removed []string
	var firstErr error
	for i := c.keep; i < len(names); i++ {
		if err := c.mc.RemoveObject(ctx, c.bucket, c.ObjectKey(names[i]), minio.RemoveObjectOptions{}); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		removed = append(removed, names[i])
	}
	return removed, firstErr
}
```

- [ ] **Step 10.6: 运行测试确认通过**

Run: `go mod tidy && go test ./hub/backups3 -v 2>&1 | grep -E "^(--- |ok|FAIL)"`
Expected: `TestParseEndpoint`、`TestConfig`、`TestObjectKey`、`TestUploadThenPrune`、`TestUpload_NoPrefix`、`TestUpload_Errors`、`TestPrune_DeleteDenied` 全部 `--- PASS`，末行 `ok`。

如果 `TestUploadThenPrune` 报「stored object differs」或假服务报 `unexpected request`，说明所装的 minio-go 版本的线上行为与本任务开头记录的不同（例如改用了其他分块编码或多了请求）：打开 `go env GOMODCACHE` 下该版本的 `api-put-object-streaming.go` 与 `api.go` 的 `newRequest`，按实际行为调整假服务（只改 `fake_test.go`），不要改客户端代码去迁就假服务。

Run: `go test -race ./hub/backups3`
Expected: `ok`。

- [ ] **Step 10.7: 提交**

```bash
git add go.mod go.sum hub/backups3
git commit -m "feat(backups3): S3 upload and retention for database backups"
```

---

### Task 11: S3 配置、备份后上传钩子、状态接口与接线

规格 8.6：配置 `backup.s3.endpoint`、`region`、`bucket`、`prefix`、`access_key`、`secret_key`（对应 `OVP_BACKUP_S3_*`）、`backup.s3.keep`（默认 30）。本地备份成功后上传同名对象并按 `keep` 清理；上传失败只记日志和审计，不影响本地备份。

| 环境变量 | 文件键 | 默认 |
|---|---|---|
| `OVP_BACKUP_S3_ENDPOINT` | `backup.s3.endpoint` | 空（不启用） |
| `OVP_BACKUP_S3_REGION` | `backup.s3.region` | 空 |
| `OVP_BACKUP_S3_BUCKET` | `backup.s3.bucket` | 空 |
| `OVP_BACKUP_S3_PREFIX` | `backup.s3.prefix` | 空 |
| `OVP_BACKUP_S3_ACCESS_KEY` | `backup.s3.access_key` | 空 |
| `OVP_BACKUP_S3_SECRET_KEY` | `backup.s3.secret_key` | 空 |
| `OVP_BACKUP_S3_KEEP` | `backup.s3.keep` | `30` |

设计：

- **钩子**：`maintenance.Backup`（第 19 节签名不变）成功后调用已注册的异地上传函数。定时备份和 `POST /api/v1/system/backups` 都经过 `Backup`，所以两者都会上传；`ovp-hub backup <file>`（`BackupTo`）不上传。上传在独立协程中进行（数据库可能很大，不能阻塞接口响应），使用不随请求取消的上下文。
- **失败处理**：`Client.Run` 不返回错误。上传失败：写错误日志、写审计（`backup.s3_upload_fail`，用户名 `system`）、把错误文本记入 `settings`。清理失败：同样处理，审计动作为 `backup.s3_prune_fail`。
- **状态**：`settings` 表新增三个键，供状态接口读取：`backup.s3.last_upload_at`（Unix 毫秒）、`backup.s3.last_object`（对象键）、`backup.s3.last_error`（最近一次失败的错误文本，成功后清空）。
- **状态接口**：`GET /api/v1/system/s3`（admin），只读，不返回任何密钥。S3 的配置来源是配置文件和环境变量，不提供修改接口（见「规格澄清」第 7 条）。
- 配置了一部分但不完整（如有 endpoint 没有 bucket）时，服务端启动失败并指出缺什么。

**Files:**
- Create: `hub/config/s3.go`
- Test: `hub/config/s3_test.go`
- Modify: `hub/config/config.go`（结构体 `Backup`、表 `keys`、函数 `Load`；A1、A10）
- Create: `hub/maintenance/offsite.go`
- Test: `hub/maintenance/offsite_test.go`
- Modify: `hub/maintenance` 中定义 `Backup` 的文件
- Create: `hub/backups3/run.go`、`hub/backups3/routes.go`
- Test: `hub/backups3/run_test.go`
- Modify: `proto/openapi.yaml`
- Modify: `hub/cmd/ovp-hub/serve.go`（`(*app).serve` 中 `// wire:update` 标记的上一行）

**Interfaces:**
- Consumes（第 19 节）:
  - `func maintenance.Backup(ctx context.Context, st *store.Store, dir string, keep int, clk clock.Clock) (maintenance.BackupInfo, error)`；`type BackupInfo struct{ Name string; Size int64; CreatedAt int64 }`
  - `api.Server.Handle`、`api.WriteJSON`、`auth.RoleAdmin`
- Consumes（Task 1）: `(*store.Store).SetSettings(ctx, kv map[string]string) error`、`(*store.Store).SettingsByPrefix(ctx, prefix string) (map[string]string, error)`
- Consumes（Task 8）: `(*store.Store).AppendSystemAudit(ctx, nowMS int64, action, target string, detail any) error`
- Consumes（Task 10）: `backups3.Config`、`backups3.New`、`(*backups3.Client).Upload/Prune/ObjectKey`，测试夹具 `newFakeClient(t, prefix string, keep int) (*fakeS3, *Client)`、`(*fakeS3).put/get/keys/deny`
- Consumes（第 1 期计划 4，规格 19.3；接口全文见 Task 2）: `hubtest.New`、`(*hubtest.Env).Do`、`hubtest.Anonymous`、`hubtest.ReadOnly`、`(*hubtest.Response).JSON`
- Produces:

```go
// hub/config
type S3Config struct {
    Endpoint  string `yaml:"endpoint"`
    Region    string `yaml:"region"`
    Bucket    string `yaml:"bucket"`
    Prefix    string `yaml:"prefix"`
    AccessKey string `yaml:"access_key"`
    SecretKey string `yaml:"secret_key"`
    Keep      int    `yaml:"keep"`
}
const DefaultS3Keep = 30
func (c *S3Config) ApplyEnv(getenv func(string) string) error // overlays OVP_BACKUP_S3_*, defaults Keep
func (c S3Config) LogValue() slog.Value                       // never logs the keys
// Config.Backup.S3 S3Config — file keys backup.s3.*, read through the keys table
// (the yaml tags on S3Config are only used by its own unit test)

// hub/maintenance
type OffsiteFunc func(ctx context.Context, info BackupInfo, path string)
func SetOffsite(fn OffsiteFunc) // nil disables; call before backups start

// hub/backups3
const (
    KeyLastUploadAt = "backup.s3.last_upload_at"
    KeyLastObject   = "backup.s3.last_object"
    KeyLastError    = "backup.s3.last_error"
)
type Recorder interface { // implemented by *store.Store
    SetSettings(ctx context.Context, kv map[string]string) error
    AppendSystemAudit(ctx context.Context, nowMS int64, action, target string, detail any) error
}
func (c *Client) Run(ctx context.Context, filePath, name string, rec Recorder, clk clock.Clock, log *slog.Logger)
type SettingsReader interface { // implemented by *store.Store
    SettingsByPrefix(ctx context.Context, prefix string) (map[string]string, error)
}
func RegisterRoutes(srv *api.Server, cfg Config, st SettingsReader) // GET /api/v1/system/s3
```

- [ ] **Step 11.1: 写配置的失败测试**

创建 `hub/config/s3_test.go`：

```go
package config

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestS3Config_YAMLAndEnv(t *testing.T) {
	var file struct {
		Backup struct {
			S3 S3Config `yaml:"s3"`
		} `yaml:"backup"`
	}
	src := `
backup:
  s3:
    endpoint: https://s3.example.com
    region: eu-central-1
    bucket: from-file
    prefix: hub
    access_key: file-access
    secret_key: file-secret
    keep: 12
`
	if err := yaml.Unmarshal([]byte(src), &file); err != nil {
		t.Fatal(err)
	}
	c := file.Backup.S3
	want := S3Config{"https://s3.example.com", "eu-central-1", "from-file", "hub", "file-access", "file-secret", 12}
	if c != want {
		t.Fatalf("from YAML = %+v", c)
	}

	// Environment variables win over the file.
	env := map[string]string{
		"OVP_BACKUP_S3_BUCKET":     "from-env",
		"OVP_BACKUP_S3_SECRET_KEY": "env-secret",
		"OVP_BACKUP_S3_KEEP":       "5",
	}
	if err := c.ApplyEnv(func(k string) string { return env[k] }); err != nil {
		t.Fatal(err)
	}
	if c.Bucket != "from-env" || c.SecretKey != "env-secret" || c.Keep != 5 || c.Endpoint != "https://s3.example.com" || c.AccessKey != "file-access" {
		t.Fatalf("after env = %+v", c)
	}

	// Every variable is read.
	all := map[string]string{
		"OVP_BACKUP_S3_ENDPOINT": "e", "OVP_BACKUP_S3_REGION": "r", "OVP_BACKUP_S3_BUCKET": "b",
		"OVP_BACKUP_S3_PREFIX": "p", "OVP_BACKUP_S3_ACCESS_KEY": "a", "OVP_BACKUP_S3_SECRET_KEY": "s",
	}
	var e S3Config
	if err := e.ApplyEnv(func(k string) string { return all[k] }); err != nil {
		t.Fatal(err)
	}
	if e != (S3Config{"e", "r", "b", "p", "a", "s", DefaultS3Keep}) {
		t.Fatalf("env only = %+v", e)
	}
}

func TestS3Config_KeepDefaultAndErrors(t *testing.T) {
	none := func(string) string { return "" }
	var c S3Config
	if err := c.ApplyEnv(none); err != nil || c.Keep != 30 {
		t.Fatalf("default keep = %d, %v", c.Keep, err)
	}
	c = S3Config{Keep: -1}
	if err := c.ApplyEnv(none); err == nil {
		t.Fatal("negative keep accepted")
	}
	c = S3Config{}
	if err := c.ApplyEnv(func(k string) string {
		if k == "OVP_BACKUP_S3_KEEP" {
			return "many"
		}
		return ""
	}); err == nil {
		t.Fatal("non-numeric OVP_BACKUP_S3_KEEP accepted")
	}
}

func TestS3Config_LogValueHidesKeys(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	log.Info("config", "s3", S3Config{Endpoint: "https://s3.example.com", Bucket: "b", AccessKey: "AKIA-visible-id", SecretKey: "super-secret", Keep: 30})
	out := buf.String()
	if strings.Contains(out, "super-secret") || strings.Contains(out, "AKIA-visible-id") {
		t.Fatalf("keys leaked into the log: %s", out)
	}
	if !strings.Contains(out, "s3.example.com") || !strings.Contains(out, "bucket=b") {
		t.Fatalf("log lacks the non-secret fields: %s", out)
	}
}
```

Run: `go test ./hub/config -run TestS3Config 2>&1 | head -n 6`
Expected: 编译失败，含 `undefined: S3Config`。

- [ ] **Step 11.2: 写配置实现并接入加载流程**

创建 `hub/config/s3.go`：

```go
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"strconv"
)

// S3Config holds backup.s3.* (environment: OVP_BACKUP_S3_*).
// S3 backup is off while Endpoint and Bucket are both empty.
type S3Config struct {
	Endpoint  string `yaml:"endpoint"`
	Region    string `yaml:"region"`
	Bucket    string `yaml:"bucket"`
	Prefix    string `yaml:"prefix"`
	AccessKey string `yaml:"access_key"`
	SecretKey string `yaml:"secret_key"`
	Keep      int    `yaml:"keep"`
}

// DefaultS3Keep is the default number of backups kept in the bucket.
const DefaultS3Keep = 30

// ApplyEnv overlays OVP_BACKUP_S3_* on the values read from the config file
// and applies the default for Keep.
func (c *S3Config) ApplyEnv(getenv func(string) string) error {
	for _, f := range []struct {
		env string
		dst *string
	}{
		{"OVP_BACKUP_S3_ENDPOINT", &c.Endpoint},
		{"OVP_BACKUP_S3_REGION", &c.Region},
		{"OVP_BACKUP_S3_BUCKET", &c.Bucket},
		{"OVP_BACKUP_S3_PREFIX", &c.Prefix},
		{"OVP_BACKUP_S3_ACCESS_KEY", &c.AccessKey},
		{"OVP_BACKUP_S3_SECRET_KEY", &c.SecretKey},
	} {
		if v := getenv(f.env); v != "" {
			*f.dst = v
		}
	}
	if v := getenv("OVP_BACKUP_S3_KEEP"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("OVP_BACKUP_S3_KEEP: %w", err)
		}
		c.Keep = n
	}
	if c.Keep == 0 {
		c.Keep = DefaultS3Keep
	}
	if c.Keep < 1 {
		return errors.New("backup.s3.keep must be at least 1")
	}
	return nil
}

// LogValue keeps the access key and secret key out of logs.
func (c S3Config) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("endpoint", c.Endpoint),
		slog.String("region", c.Region),
		slog.String("bucket", c.Bucket),
		slog.String("prefix", c.Prefix),
		slog.Int("keep", c.Keep),
		slog.Bool("credentials_set", c.AccessKey != "" && c.SecretKey != ""),
	)
}
```

接入第 1 期计划 3 的 `hub/config/config.go`（A1、A10）。那里的配置结构没有 yaml 标签：配置文件被展平成点分键（`backup.s3.bucket`），由表 `keys` 逐项读入，表里没有登记的文件键会让 `Load` 报 `unknown keys`。所以 `backup.s3.*` 必须登记进 `keys`；环境变量也在表里登记（文件 < 环境变量的优先级由表的处理顺序保证）。S3 的密钥不提供命令行参数（与 `OVP_MASTER_KEY` 一样，避免出现在进程列表里），所以七项的 `flag` 都为空。`ApplyEnv` 在合并之后再调用一次：它重读同样的环境变量（结果不变），并负责 `Keep` 的默认值与校验。第 2 期计划 2 等也会往 `keys` 表加行，下面三处都是**追加**，保留已有内容：

1. 结构体 `Backup` 整个替换为（末尾加 `S3`）：

```go
type Backup struct {
	Dir      string
	Interval time.Duration // 0 disables scheduled backups
	Keep     int
	S3       S3Config // backup.s3.* / OVP_BACKUP_S3_*; off while Endpoint and Bucket are empty
}
```

2. 表 `keys`：紧接 `{"backup.keep", "OVP_BACKUP_KEEP", "backup-keep", ...}` 那一行之后加七行：

```go
	{"backup.s3.endpoint", "OVP_BACKUP_S3_ENDPOINT", "", "", setString(func(c *Config) *string { return &c.Backup.S3.Endpoint })},
	{"backup.s3.region", "OVP_BACKUP_S3_REGION", "", "", setString(func(c *Config) *string { return &c.Backup.S3.Region })},
	{"backup.s3.bucket", "OVP_BACKUP_S3_BUCKET", "", "", setString(func(c *Config) *string { return &c.Backup.S3.Bucket })},
	{"backup.s3.prefix", "OVP_BACKUP_S3_PREFIX", "", "", setString(func(c *Config) *string { return &c.Backup.S3.Prefix })},
	{"backup.s3.access_key", "OVP_BACKUP_S3_ACCESS_KEY", "", "", setString(func(c *Config) *string { return &c.Backup.S3.AccessKey })},
	{"backup.s3.secret_key", "OVP_BACKUP_S3_SECRET_KEY", "", "", setString(func(c *Config) *string { return &c.Backup.S3.SecretKey })},
	{"backup.s3.keep", "OVP_BACKUP_S3_KEEP", "", "", setInt(func(c *Config) *int { return &c.Backup.S3.Keep })},
```

3. 函数 `Load`：在 `if err := c.validate(); err != nil {` 那一行之前插入：

```go
	if err := c.Backup.S3.ApplyEnv(getenv); err != nil {
		return nil, nil, fmt.Errorf("config: %w", err)
	}
```

再在 `hub/config/s3_test.go` 末尾追加一个经 `Load` 的端到端测试（`env` 是第 1 期 `hub/config` 测试文件里的辅助函数 `env(m map[string]string) func(string) string`）：

```go
func TestS3Config_ThroughLoad(t *testing.T) {
	dir := t.TempDir()
	file := "backup:\n  s3:\n    endpoint: https://s3.example.com\n    bucket: from-file\n    keep: 12\n"
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	c, _, err := Load(nil, env(map[string]string{"OVP_DATA_DIR": dir, "OVP_BACKUP_S3_BUCKET": "from-env"}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if s := c.Backup.S3; s.Endpoint != "https://s3.example.com" || s.Bucket != "from-env" || s.Keep != 12 {
		t.Fatalf("Backup.S3 = %+v", s)
	}

	// Without any S3 setting: off, default keep.
	c, _, err = Load(nil, env(map[string]string{"OVP_DATA_DIR": t.TempDir()}))
	if err != nil || c.Backup.S3.Endpoint != "" || c.Backup.S3.Keep != DefaultS3Keep {
		t.Fatalf("defaults: %+v, %v", c.Backup.S3, err)
	}

	if _, _, err = Load(nil, env(map[string]string{"OVP_DATA_DIR": t.TempDir(), "OVP_BACKUP_S3_KEEP": "-1"})); err == nil {
		t.Fatal("negative OVP_BACKUP_S3_KEEP accepted")
	}
}
```

把 `s3_test.go` 的 import 块替换为：

```go
import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)
```

Run: `go test ./hub/config -v 2>&1 | grep -E "^(--- |ok|FAIL)"`
Expected: `TestS3Config_YAMLAndEnv`、`TestS3Config_KeepDefaultAndErrors`、`TestS3Config_LogValueHidesKeys`、`TestS3Config_ThroughLoad` 与第 1 期的配置测试全部 `--- PASS`，`ok`。若第 1 期有「配置文件示例包含全部键」之类的完整性测试因新增的键而失败，按该测试的提示把 `backup.s3.*` 补进它检查的清单或示例文件。

- [ ] **Step 11.3: 写上传钩子的失败测试**

创建 `hub/maintenance/offsite_test.go`：

```go
package maintenance

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

type offsiteCall struct {
	info   BackupInfo
	path   string
	exists bool
	ctxErr error
}

// useSyncOffsite makes the hook run inline so that "was not called" can be asserted without waiting.
func useSyncOffsite(t *testing.T) *[]offsiteCall {
	t.Helper()
	var calls []offsiteCall
	prevSpawn := offsiteSpawn
	offsiteSpawn = func(f func()) { f() }
	SetOffsite(func(ctx context.Context, info BackupInfo, path string) {
		_, err := os.Stat(path)
		calls = append(calls, offsiteCall{info: info, path: path, exists: err == nil, ctxErr: ctx.Err()})
	})
	t.Cleanup(func() {
		SetOffsite(nil)
		offsiteSpawn = prevSpawn
	})
	return &calls
}

func openStore(t *testing.T, clk clock.Clock) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestBackup_CallsOffsiteAfterSuccess(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	st := openStore(t, clk)
	calls := useSyncOffsite(t)
	dir := filepath.Join(t.TempDir(), "backups")

	// The request context is cancelled once the API handler returns; the hook must not inherit that.
	ctx, cancel := context.WithCancel(context.Background())
	info, err := Backup(ctx, st, dir, 7, clk)
	cancel()
	if err != nil {
		t.Fatalf("Backup: %v", err)
	}
	if len(*calls) != 1 {
		t.Fatalf("offsite calls = %d, want 1", len(*calls))
	}
	c := (*calls)[0]
	if c.info != info || c.path != filepath.Join(dir, info.Name) || !c.exists {
		t.Fatalf("offsite call = %+v, backup = %+v", c, info)
	}

	// A second backup triggers a second upload.
	clk.Advance(time.Hour)
	if _, err := Backup(context.Background(), st, dir, 7, clk); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 2 {
		t.Fatalf("offsite calls = %d, want 2", len(*calls))
	}
}

func TestBackup_OffsiteContextSurvivesCancellation(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	st := openStore(t, clk)
	prevSpawn := offsiteSpawn
	var run func()
	offsiteSpawn = func(f func()) { run = f } // capture instead of running
	var ctxErr error
	SetOffsite(func(ctx context.Context, _ BackupInfo, _ string) { ctxErr = ctx.Err() })
	t.Cleanup(func() { SetOffsite(nil); offsiteSpawn = prevSpawn })

	ctx, cancel := context.WithCancel(context.Background())
	if _, err := Backup(ctx, st, filepath.Join(t.TempDir(), "backups"), 7, clk); err != nil {
		t.Fatal(err)
	}
	cancel() // the HTTP request is over
	if run == nil {
		t.Fatal("offsite hook was not scheduled")
	}
	run()
	if ctxErr != nil {
		t.Fatalf("hook context is cancelled together with the request: %v", ctxErr)
	}
}

func TestBackup_NoOffsiteWhenLocalBackupFails(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	st := openStore(t, clk)
	calls := useSyncOffsite(t)

	// The backup "directory" is an existing regular file, so the local backup cannot be written.
	notDir := filepath.Join(t.TempDir(), "occupied")
	if err := os.WriteFile(notDir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Backup(context.Background(), st, notDir, 7, clk); err == nil {
		t.Fatal("Backup into a regular file succeeded")
	}
	if len(*calls) != 0 {
		t.Fatalf("offsite hook ran after a failed local backup: %+v", *calls)
	}
}

func TestBackup_WithoutOffsite(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	st := openStore(t, clk)
	SetOffsite(nil)
	if _, err := Backup(context.Background(), st, filepath.Join(t.TempDir(), "backups"), 7, clk); err != nil {
		t.Fatalf("Backup without an offsite hook: %v", err)
	}
}
```

Run: `go test ./hub/maintenance -run TestBackup_ 2>&1 | head -n 6`
Expected: 编译失败，含 `undefined: offsiteSpawn`、`undefined: SetOffsite`。

- [ ] **Step 11.4: 写钩子并包住 `Backup`**

创建 `hub/maintenance/offsite.go`：

```go
package maintenance

import (
	"context"
	"path/filepath"
	"sync/atomic"
)

// OffsiteFunc copies a finished local backup somewhere else (S3). It reports
// its own failures; nothing it does can affect the local backup.
type OffsiteFunc func(ctx context.Context, info BackupInfo, path string)

var offsite atomic.Pointer[OffsiteFunc]

// offsiteSpawn starts the hook; tests replace it to run inline.
var offsiteSpawn = func(f func()) { go f() }

// SetOffsite registers the function called after every successful Backup.
// Pass nil to disable. Call it during start-up, before backups run.
func SetOffsite(fn OffsiteFunc) {
	if fn == nil {
		offsite.Store(nil)
		return
	}
	offsite.Store(&fn)
}

// runOffsite hands a finished backup to the registered hook without blocking
// the caller. The hook gets a context that is not cancelled when the caller's
// request ends, because an upload can outlive the HTTP request that asked for
// the backup.
func runOffsite(ctx context.Context, info BackupInfo, dir string) {
	fn := offsite.Load()
	if fn == nil {
		return
	}
	detached := context.WithoutCancel(ctx)
	path := filepath.Join(dir, info.Name)
	offsiteSpawn(func() { (*fn)(detached, info, path) })
}
```

然后修改第 1 期定义 `Backup` 的文件（`grep -n "^func Backup(" hub/maintenance/*.go` 找到它），做两处改动：

1. 把现有函数 `Backup` **改名**为 `backupLocal`，函数体一个字都不改，签名的其余部分也不改。把它上方的文档注释首词相应改为 `backupLocal`。
2. 在它上方新增同签名的 `Backup`：

```go
// Backup writes a consistent snapshot into dir, keeps the newest keep files and,
// when an offsite hook is registered (SetOffsite), hands the new file to it.
// The hook runs in the background and cannot fail the local backup.
func Backup(ctx context.Context, st *store.Store, dir string, keep int, clk clock.Clock) (BackupInfo, error) {
	info, err := backupLocal(ctx, st, dir, keep, clk)
	if err != nil {
		return info, err
	}
	runOffsite(ctx, info, dir)
	return info, nil
}
```

包内其他调用 `Backup(` 的地方（定时任务）不用改：它们现在调用的是新的 `Backup`。确认没有别处直接依赖旧函数体：

Run: `grep -rn "backupLocal(" hub/`
Expected: 只有两行——`backupLocal` 的定义和新 `Backup` 里的调用。

Run: `go test ./hub/maintenance -v 2>&1 | grep -E "^(--- |ok|FAIL)"`
Expected: `TestBackup_CallsOffsiteAfterSuccess`、`TestBackup_OffsiteContextSurvivesCancellation`、`TestBackup_NoOffsiteWhenLocalBackupFails`、`TestBackup_WithoutOffsite` 与第 1 期的维护测试全部 `--- PASS`，`ok`。

- [ ] **Step 11.5: 追加 OpenAPI 描述**

先于测试写入（`hubtest` 的 `Do` 按它校验状态接口的响应）。

在 `proto/openapi.yaml` 的 `paths:` 下追加：

```yaml
  /api/v1/system/s3:
    get:
      operationId: getS3BackupStatus
      tags: [system]
      summary: Read-only status of the S3 backup (admin)
      x-min-role: admin
      description: >-
        S3 backup is configured with backup.s3.* in the config file or OVP_BACKUP_S3_*
        environment variables, not through the API. Credentials are never returned.
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/S3BackupStatus"
        default:
          description: Error
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Error"
```

在 `components.schemas` 下追加：

```yaml
    S3BackupStatus:
      type: object
      additionalProperties: false
      required:
        - configured
        - endpoint
        - region
        - bucket
        - prefix
        - keep
        - last_upload_at
        - last_object
        - last_error
      properties:
        configured:
          type: boolean
          description: False when neither endpoint nor bucket is set; the other fields are then empty.
        endpoint:
          type: string
        region:
          type: string
        bucket:
          type: string
        prefix:
          type: string
          description: Normalised key prefix, either empty or ending in "/".
        keep:
          type: integer
          description: Number of backups kept in the bucket.
        last_upload_at:
          type: integer
          format: int64
          description: Unix milliseconds of the last successful upload; 0 when there has been none.
        last_object:
          type: string
          description: Object key of the last successful upload.
        last_error:
          type: string
          description: Text of the most recent failure (upload, or "prune: ..."); empty after a success.
```

- [ ] **Step 11.6: 写 `Run` 与状态接口的失败测试**

创建 `hub/backups3/run_test.go`：

```go
package backups3

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/maintenance"
)

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func s3Settings(t *testing.T, e *hubtest.Env) map[string]string {
	t.Helper()
	kv, err := e.Store.SettingsByPrefix(context.Background(), "backup.s3.")
	if err != nil {
		t.Fatal(err)
	}
	return kv
}

func systemAudits(t *testing.T, e *hubtest.Env, action string) int {
	t.Helper()
	var n int
	if err := e.Store.Reader().QueryRow(
		`SELECT COUNT(*) FROM audit_log WHERE action = ? AND username = 'system' AND user_id IS NULL`, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestRun_Success(t *testing.T) {
	ctx := context.Background()
	e := hubtest.New(t)
	f, cl := newFakeClient(t, "hub", 2)
	f.put("hub/ovp-20270227-030000.db", []byte("a"))
	f.put("hub/ovp-20270228-030000.db", []byte("b"))
	path, _ := writeBackupFile(t, "ovp-20270301-120000.db", 4096)

	cl.Run(ctx, path, "ovp-20270301-120000.db", e.Store, e.Clock, quietLog())

	if got := f.keys(); len(got) != 2 || got[0] != "hub/ovp-20270228-030000.db" || got[1] != "hub/ovp-20270301-120000.db" {
		t.Fatalf("bucket after run = %v", got)
	}
	kv := s3Settings(t, e)
	if kv[KeyLastUploadAt] != strconv.FormatInt(e.Clock.Now().UnixMilli(), 10) ||
		kv[KeyLastObject] != "hub/ovp-20270301-120000.db" || kv[KeyLastError] != "" {
		t.Fatalf("settings = %v", kv)
	}
	if systemAudits(t, e, "backup.s3_upload_fail")+systemAudits(t, e, "backup.s3_prune_fail") != 0 {
		t.Fatal("failure audit rows after a successful run")
	}
}

func TestRun_UploadFailureIsLoggedAndAudited(t *testing.T) {
	ctx := context.Background()
	e := hubtest.New(t)
	f, cl := newFakeClient(t, "hub", 2)
	path, _ := writeBackupFile(t, "ovp-20270301-120000.db", 4096)

	// A previous success, so we can see that a failure does not overwrite it.
	cl.Run(ctx, path, "ovp-20270301-120000.db", e.Store, e.Clock, quietLog())
	firstUpload := s3Settings(t, e)[KeyLastUploadAt]

	f.deny(true, false)
	e.Clock.Advance(24 * time.Hour)
	var logged strings.Builder
	cl.Run(ctx, path, "ovp-20270302-120000.db", e.Store, e.Clock, slog.New(slog.NewTextHandler(&logged, nil)))

	if !strings.Contains(logged.String(), "level=ERROR") || !strings.Contains(logged.String(), "AccessDenied") {
		t.Fatalf("failure not logged as an error: %s", logged.String())
	}
	if n := systemAudits(t, e, "backup.s3_upload_fail"); n != 1 {
		t.Fatalf("backup.s3_upload_fail audit rows = %d, want 1", n)
	}
	var target, detail string
	if err := e.Store.Reader().QueryRow(`SELECT target, detail FROM audit_log WHERE action = 'backup.s3_upload_fail'`).Scan(&target, &detail); err != nil {
		t.Fatal(err)
	}
	if target != "ovp-20270302-120000.db" || !strings.Contains(detail, "AccessDenied") || strings.Contains(detail, "test-secret-key") {
		t.Fatalf("audit row = %q %q", target, detail)
	}
	kv := s3Settings(t, e)
	if !strings.Contains(kv[KeyLastError], "AccessDenied") || kv[KeyLastUploadAt] != firstUpload || kv[KeyLastObject] != "hub/ovp-20270301-120000.db" {
		t.Fatalf("settings after failure = %v", kv)
	}

	// The next success clears the error.
	f.deny(false, false)
	cl.Run(ctx, path, "ovp-20270302-120000.db", e.Store, e.Clock, quietLog())
	if kv := s3Settings(t, e); kv[KeyLastError] != "" || kv[KeyLastObject] != "hub/ovp-20270302-120000.db" {
		t.Fatalf("settings after recovery = %v", kv)
	}
}

func TestRun_PruneFailureIsAudited(t *testing.T) {
	ctx := context.Background()
	e := hubtest.New(t)
	f, cl := newFakeClient(t, "hub", 1)
	f.put("hub/ovp-20270228-030000.db", []byte("b"))
	f.deny(false, true)
	path, _ := writeBackupFile(t, "ovp-20270301-120000.db", 1024)

	cl.Run(ctx, path, "ovp-20270301-120000.db", e.Store, e.Clock, quietLog())

	if n := systemAudits(t, e, "backup.s3_prune_fail"); n != 1 {
		t.Fatalf("backup.s3_prune_fail audit rows = %d, want 1", n)
	}
	kv := s3Settings(t, e)
	if kv[KeyLastObject] != "hub/ovp-20270301-120000.db" || !strings.HasPrefix(kv[KeyLastError], "prune: ") {
		t.Fatalf("settings = %v", kv)
	}
}

// The whole chain: a failing S3 must leave the local backup untouched and successful.
func TestLocalBackupSurvivesUploadFailure(t *testing.T) {
	ctx := context.Background()
	e := hubtest.New(t)
	f, cl := newFakeClient(t, "hub", 3)
	f.deny(true, false)

	done := make(chan struct{})
	maintenance.SetOffsite(func(ctx context.Context, info maintenance.BackupInfo, path string) {
		cl.Run(ctx, path, info.Name, e.Store, e.Clock, quietLog())
		close(done)
	})
	t.Cleanup(func() { maintenance.SetOffsite(nil) })

	dir := filepath.Join(t.TempDir(), "backups")
	info, err := maintenance.Backup(ctx, e.Store, dir, 7, e.Clock)
	if err != nil {
		t.Fatalf("the local backup must succeed although S3 is failing: %v", err)
	}
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("the offsite hook did not finish")
	}
	if st, err := os.Stat(filepath.Join(dir, info.Name)); err != nil || st.Size() == 0 {
		t.Fatalf("local backup file missing or empty: %v", err)
	}
	if n := systemAudits(t, e, "backup.s3_upload_fail"); n != 1 {
		t.Fatalf("backup.s3_upload_fail audit rows = %d, want 1", n)
	}
	if len(f.keys()) != 0 {
		t.Fatalf("bucket = %v", f.keys())
	}
}

type s3StatusBody struct {
	Configured   bool   `json:"configured"`
	Endpoint     string `json:"endpoint"`
	Region       string `json:"region"`
	Bucket       string `json:"bucket"`
	Prefix       string `json:"prefix"`
	Keep         int    `json:"keep"`
	LastUploadAt int64  `json:"last_upload_at"`
	LastObject   string `json:"last_object"`
	LastError    string `json:"last_error"`
}

func TestStatusRoute(t *testing.T) {
	ctx := context.Background()
	e := hubtest.New(t)
	f, cl := newFakeClient(t, "hub", 3)
	cfg := Config{Endpoint: f.srv.URL, Region: "us-east-1", Bucket: f.bucket, Prefix: "hub",
		AccessKey: f.accessKey, SecretKey: "test-secret-key", Keep: 3}
	RegisterRoutes(e.Server, cfg, e.Store)

	// get reads the status with the role's token. Do checks every response
	// against openapi.yaml.
	get := func(role auth.Role) (s3StatusBody, *hubtest.Response) {
		resp := e.Do(role, http.MethodGet, "/api/v1/system/s3", nil)
		var body s3StatusBody
		if resp.Status == http.StatusOK {
			resp.JSON(&body)
		}
		return body, resp
	}

	// The read-scope admin token is enough.
	body, resp := get(hubtest.ReadOnly)
	if resp.Status != http.StatusOK || !body.Configured || body.Endpoint != f.srv.URL || body.Bucket != "backups" ||
		body.Prefix != "hub/" || body.Keep != 3 || body.LastUploadAt != 0 || body.LastObject != "" || body.LastError != "" {
		t.Fatalf("status before any upload = %d %+v", resp.Status, body)
	}
	if raw := string(resp.Body); strings.Contains(raw, "test-secret-key") || strings.Contains(raw, f.accessKey) {
		t.Fatalf("status leaks credentials: %s", raw)
	}

	path, _ := writeBackupFile(t, "ovp-20270301-120000.db", 1024)
	cl.Run(ctx, path, "ovp-20270301-120000.db", e.Store, e.Clock, quietLog())
	body, _ = get(auth.RoleAdmin)
	if body.LastUploadAt != e.Clock.Now().UnixMilli() || body.LastObject != "hub/ovp-20270301-120000.db" {
		t.Fatalf("status after upload = %+v", body)
	}

	for _, role := range []auth.Role{auth.RoleViewer, auth.RoleOperator} {
		if _, resp := get(role); resp.Status != http.StatusForbidden {
			t.Fatalf("%s GET = %d, want 403", role, resp.Status)
		}
	}
	if _, resp := get(hubtest.Anonymous); resp.Status != http.StatusUnauthorized {
		t.Fatalf("anonymous GET = %d, want 401", resp.Status)
	}
}

func TestStatusRoute_NotConfigured(t *testing.T) {
	e := hubtest.New(t)
	RegisterRoutes(e.Server, Config{Keep: 30}, e.Store)
	resp := e.Do(hubtest.ReadOnly, http.MethodGet, "/api/v1/system/s3", nil)
	var body s3StatusBody
	resp.JSON(&body)
	if resp.Status != http.StatusOK || body.Configured || body.Endpoint != "" || body.Keep != 30 {
		t.Fatalf("unconfigured status = %d %+v", resp.Status, body)
	}
}
```

Run: `go test ./hub/backups3 2>&1 | head -n 8`
Expected: 编译失败，含 `cl.Run undefined`、`undefined: RegisterRoutes`、`undefined: KeyLastUploadAt`。

- [ ] **Step 11.7: 写 `run.go`**

创建 `hub/backups3/run.go`：

```go
package backups3

import (
	"context"
	"log/slog"
	"strconv"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// Settings keys that record the outcome of the last run for the status endpoint.
const (
	KeyLastUploadAt = "backup.s3.last_upload_at" // Unix milliseconds of the last successful upload
	KeyLastObject   = "backup.s3.last_object"    // object key of the last successful upload
	KeyLastError    = "backup.s3.last_error"     // last failure text; "" after a success
)

// Recorder is where Run reports outcomes. *store.Store implements it.
type Recorder interface {
	SetSettings(ctx context.Context, kv map[string]string) error
	AppendSystemAudit(ctx context.Context, nowMS int64, action, target string, detail any) error
}

const maxErrorLen = 500

func errText(err error) string {
	s := err.Error()
	if len(s) > maxErrorLen {
		s = s[:maxErrorLen]
	}
	return s
}

// Run uploads one finished local backup and then prunes old objects. It has no
// error result on purpose: a failure is logged, audited and recorded for the
// status endpoint, and never reaches the code that made the local backup.
func (c *Client) Run(ctx context.Context, filePath, name string, rec Recorder, clk clock.Clock, log *slog.Logger) {
	report := func(action, lastError string, err error) {
		log.Error("s3 backup step failed", "action", action, "object", c.ObjectKey(name), "err", err)
		if aerr := rec.AppendSystemAudit(ctx, clk.Now().UnixMilli(), action, name, map[string]any{
			"object": c.ObjectKey(name),
			"error":  errText(err),
		}); aerr != nil {
			log.Error("s3 backup: writing the audit row failed", "err", aerr)
		}
		if serr := rec.SetSettings(ctx, map[string]string{KeyLastError: lastError}); serr != nil {
			log.Error("s3 backup: recording the failure failed", "err", serr)
		}
	}

	if err := c.Upload(ctx, filePath, name); err != nil {
		report("backup.s3_upload_fail", errText(err), err)
		return
	}
	log.Info("s3 backup uploaded", "object", c.ObjectKey(name))
	if err := rec.SetSettings(ctx, map[string]string{
		KeyLastUploadAt: strconv.FormatInt(clk.Now().UnixMilli(), 10),
		KeyLastObject:   c.ObjectKey(name),
		KeyLastError:    "",
	}); err != nil {
		log.Error("s3 backup: recording the upload failed", "err", err)
	}

	removed, err := c.Prune(ctx)
	if len(removed) > 0 {
		log.Info("s3 backups pruned", "removed", removed)
	}
	if err != nil {
		report("backup.s3_prune_fail", "prune: "+errText(err), err)
	}
}
```

- [ ] **Step 11.8: 写 `routes.go`**

创建 `hub/backups3/routes.go`：

```go
package backups3

import (
	"context"
	"net/http"
	"strconv"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
)

// SettingsReader reads the recorded outcome. *store.Store implements it.
type SettingsReader interface {
	SettingsByPrefix(ctx context.Context, prefix string) (map[string]string, error)
}

type statusView struct {
	Configured   bool   `json:"configured"`
	Endpoint     string `json:"endpoint"`
	Region       string `json:"region"`
	Bucket       string `json:"bucket"`
	Prefix       string `json:"prefix"`
	Keep         int    `json:"keep"`
	LastUploadAt int64  `json:"last_upload_at"`
	LastObject   string `json:"last_object"`
	LastError    string `json:"last_error"`
}

// RegisterRoutes adds GET /api/v1/system/s3 (admin): read-only status of the
// S3 backup. Credentials are never returned.
func RegisterRoutes(srv *api.Server, cfg Config, st SettingsReader) {
	srv.Handle("GET /api/v1/system/s3", auth.RoleAdmin, func(w http.ResponseWriter, r *http.Request) error {
		kv, err := st.SettingsByPrefix(r.Context(), "backup.s3.")
		if err != nil {
			return err
		}
		at, _ := strconv.ParseInt(kv[KeyLastUploadAt], 10, 64)
		api.WriteJSON(w, http.StatusOK, statusView{
			Configured:   cfg.Enabled(),
			Endpoint:     cfg.Endpoint,
			Region:       cfg.Region,
			Bucket:       cfg.Bucket,
			Prefix:       normalizePrefix(cfg.Prefix),
			Keep:         cfg.Keep,
			LastUploadAt: at,
			LastObject:   kv[KeyLastObject],
			LastError:    kv[KeyLastError],
		})
		return nil
	})
}
```

- [ ] **Step 11.9: 运行测试确认通过**

Run: `go test ./hub/backups3 ./hub/maintenance ./hub/config -v 2>&1 | grep -E "^(--- |ok|FAIL)"`
Expected: 新增的 `TestRun_Success`、`TestRun_UploadFailureIsLoggedAndAudited`、`TestRun_PruneFailureIsAudited`、`TestLocalBackupSurvivesUploadFailure`、`TestStatusRoute`、`TestStatusRoute_NotConfigured` 与此前各测试全部 `--- PASS`，三个包均 `ok`。

Run: `go test -race ./hub/backups3 ./hub/maintenance`
Expected: `ok`。

- [ ] **Step 11.10: 接入 serve**

在 `hub/cmd/ovp-hub/serve.go` 的 `(*app).serve` 中，Task 8 插入的 `promexport.New(...).RegisterRoutes(a.api)` 之后、`// wire:update` 标记之上插入（因而在第 1 期的 `maintenance.New(...)` 与 `a.background(m.Run)` 之前，第一次备份开始前钩子已设好）。字段名是跨计划约定，原样使用；`(*app).serve` 返回 `error`（第 1 期计划 3），所以 `return err` 直接可用：

```go
	// backups3 (phase-2 plan 5): upload each successful local backup to S3.
	s3cfg := backups3.Config{
		Endpoint:  a.cfg.Backup.S3.Endpoint,
		Region:    a.cfg.Backup.S3.Region,
		Bucket:    a.cfg.Backup.S3.Bucket,
		Prefix:    a.cfg.Backup.S3.Prefix,
		AccessKey: a.cfg.Backup.S3.AccessKey,
		SecretKey: a.cfg.Backup.S3.SecretKey,
		Keep:      a.cfg.Backup.S3.Keep,
	}
	if s3cfg.Enabled() {
		s3client, err := backups3.New(s3cfg, nil)
		if err != nil {
			return err // a half-filled backup.s3 section stops start-up with a clear message
		}
		maintenance.SetOffsite(func(ctx context.Context, info maintenance.BackupInfo, path string) {
			// Wall-clock bound for network I/O; large databases on slow links need the time.
			ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
			defer cancel()
			s3client.Run(ctx, path, info.Name, a.st, a.clk, a.log)
		})
		a.log.Info("s3 backup enabled", "s3", a.cfg.Backup.S3)
	}
	backups3.RegisterRoutes(a.api, s3cfg, a.st)
```

并在 import 中加入 `"github.com/tsix2019/omniviewplus/hub/backups3"`（`context`、`time`、`hub/maintenance` 第 1 期的 `serve.go` 已导入；若 `go build` 报缺少，再补上）。

Run: `go build -tags nowebui ./hub/cmd/ovp-hub && go vet -tags nowebui ./hub/...`
Expected: 无输出。

Run: `OVP_DATA_DIR="$(mktemp -d)" OVP_BACKUP_S3_ENDPOINT=https://s3.example.com ./ovp-hub serve; echo "exit=$?"`
Expected: 立即退出，错误信息含 `backup.s3.bucket is required`，`exit` 非 0。

- [ ] **Step 11.11: 手动验证（真实的 S3 兼容存储）**

```bash
docker run -d --name ovp-minio -p 9000:9000 -e MINIO_ROOT_USER=minioadmin -e MINIO_ROOT_PASSWORD=minioadmin minio/minio server /data
mc alias set ovplocal http://127.0.0.1:9000 minioadmin minioadmin
mc mb ovplocal/ovp-backups

OVP_BACKUP_S3_ENDPOINT=http://127.0.0.1:9000 OVP_BACKUP_S3_BUCKET=ovp-backups OVP_BACKUP_S3_PREFIX=hub \
OVP_BACKUP_S3_ACCESS_KEY=minioadmin OVP_BACKUP_S3_SECRET_KEY=minioadmin OVP_BACKUP_S3_KEEP=2 \
  ./ovp-hub serve &

# three backups through the API (admin write token in $OVP_PAT); wait a second between them so names differ
for i in 1 2 3; do
  curl -fsS -X POST -H "Authorization: Bearer $OVP_PAT" -H "Content-Type: application/json" -d '{}' http://127.0.0.1:4399/api/v1/system/backups; sleep 1
done
mc ls ovplocal/ovp-backups/hub/
curl -fsS -H "Authorization: Bearer $OVP_PAT" http://127.0.0.1:4399/api/v1/system/s3

docker stop ovp-minio
curl -fsS -X POST -H "Authorization: Bearer $OVP_PAT" -H "Content-Type: application/json" -d '{}' http://127.0.0.1:4399/api/v1/system/backups
curl -fsS -H "Authorization: Bearer $OVP_PAT" http://127.0.0.1:4399/api/v1/system/s3
docker rm ovp-minio
```

Expected:

- `mc ls` 只列出最新的 2 个 `ovp-*.db`（`keep=2` 生效）。
- 第一次状态查询：`"configured":true`，`last_upload_at` 为刚才的时间，`last_error` 为空。
- 停掉 MinIO 后再备份：接口仍返回成功，本地备份目录多出一个文件；服务端日志出现 `s3 backup step failed`；第二次状态查询的 `last_error` 非空；面板「审计日志」中有一条 `backup.s3_upload_fail`（用户 `system`）。

（如果第 1 期 `POST /api/v1/system/backups` 不接受请求体，去掉 `-d '{}'`。）

- [ ] **Step 11.12: 提交**

```bash
git add hub/config hub/maintenance hub/backups3 hub/cmd/ovp-hub proto/openapi.yaml
git commit -m "feat(hub): upload backups to S3 after each local backup"
```

---

### Task 12: 文档与总体验证

**Files:**
- Modify: 官网的服务端配置参考页与采集端配置参考页（中英文各一，位置由下面的 grep 确定）
- Modify: `CHANGELOG.md` 不手工修改（由 release-please 根据提交信息生成）

**Interfaces:**
- Consumes: Task 1–11 的全部产出。
- Produces: 文档；一份验证记录（贴进 PR 描述）。

- [ ] **Step 12.1: 找到配置参考页**

Run: `grep -rln "OVP_BACKUP_KEEP" site/ ; grep -rln "OVP_PUBLIC_IP_URL" site/`
Expected: 第一条列出服务端配置参考页（英文、中文各一个文件），第二条列出采集端配置参考页（英文、中文各一个文件）。

- [ ] **Step 12.2: 服务端配置参考页追加内容**

在英文页的配置表中，紧接 `OVP_BACKUP_KEEP` 一行之后追加这些行（列与该表现有列一致：环境变量、文件键、默认、说明）：

```markdown
| `OVP_BACKUP_S3_ENDPOINT` | `backup.s3.endpoint` | empty | S3-compatible endpoint, e.g. `https://s3.eu-central-1.amazonaws.com` or `http://minio.lan:9000`. S3 backup is off while this and the bucket are empty |
| `OVP_BACKUP_S3_REGION` | `backup.s3.region` | empty | Region, if the provider needs one |
| `OVP_BACKUP_S3_BUCKET` | `backup.s3.bucket` | empty | Bucket name (must already exist) |
| `OVP_BACKUP_S3_PREFIX` | `backup.s3.prefix` | empty | Key prefix, e.g. `hub` stores `hub/ovp-YYYYMMDD-HHMMSS.db` |
| `OVP_BACKUP_S3_ACCESS_KEY` | `backup.s3.access_key` | empty | Access key |
| `OVP_BACKUP_S3_SECRET_KEY` | `backup.s3.secret_key` | empty | Secret key. Prefer the environment variable over the config file |
| `OVP_BACKUP_S3_KEEP` | `backup.s3.keep` | `30` | Number of backups kept in the bucket |
```

并在该页末尾追加三节：

```markdown
## S3 backup

After every successful local backup (scheduled or started from the panel) the hub uploads the same file to the bucket and deletes all but the newest `backup.s3.keep` backups under the prefix. Only objects named `ovp-YYYYMMDD-HHMMSS.db` are ever deleted. If the upload fails, the local backup is unaffected; the failure is written to the log and to the audit log (`backup.s3_upload_fail`), and shown under Settings → System.

`master.key` is not part of the backup. Keep a copy of it somewhere else, otherwise notification secrets, TOTP secrets and the OIDC client secret cannot be decrypted after a restore.

## Single sign-on (OIDC)

Configure it under Settings → System. Requirements:

- `public_url` (`OVP_PUBLIC_URL`) must be set. Register `<public_url>/api/v1/auth/oidc/callback` as the redirect URI at your identity provider.
- The issuer must be entered exactly as the provider publishes it (compare with the `issuer` field of `<issuer>/.well-known/openid-configuration`).

Users are matched by the `sub` claim. An existing user links an identity under Account → Single sign-on. With "create users automatically" on, unknown identities get a new user with the default role, or the role mapped from the configured claim. With "disable password login" on, only admins can still sign in with a password, so the hub cannot be locked out if the provider is down.

## Prometheus

`GET /metrics` on the hub returns the latest value of every series in the Prometheus text format. It needs an API token (read scope is enough):

​```yaml
scrape_configs:
  - job_name: omniviewplus
    metrics_path: /metrics
    authorization:
      type: Bearer
      credentials: ovp_pat_...
    static_configs:
      - targets: ["mon.example.com:4399"]
​```

Series are named `ovp_<metric with dots replaced by underscores>` with the labels `device`, `device_id` and `label`, and carry the time of the sample. Also exported: `ovp_device_up`, `ovp_probe_up`, `ovp_probe_latency_ms`, `ovp_alerts_firing`. Series that have not been updated for 24 hours are left out.
```

（上面代码块里 ` ```yaml ` 前的零宽字符只是为了在本计划中嵌套显示；写入文档时使用普通的三个反引号。）

中文页追加对应的中文内容：

```markdown
| `OVP_BACKUP_S3_ENDPOINT` | `backup.s3.endpoint` | 空 | S3 兼容存储的地址，如 `https://s3.eu-central-1.amazonaws.com` 或 `http://minio.lan:9000`。它和存储桶都为空时不启用 S3 备份 |
| `OVP_BACKUP_S3_REGION` | `backup.s3.region` | 空 | 区域（服务商需要时填写） |
| `OVP_BACKUP_S3_BUCKET` | `backup.s3.bucket` | 空 | 存储桶名称（需事先建好） |
| `OVP_BACKUP_S3_PREFIX` | `backup.s3.prefix` | 空 | 对象键前缀，如填 `hub` 则保存为 `hub/ovp-YYYYMMDD-HHMMSS.db` |
| `OVP_BACKUP_S3_ACCESS_KEY` | `backup.s3.access_key` | 空 | 访问密钥 ID |
| `OVP_BACKUP_S3_SECRET_KEY` | `backup.s3.secret_key` | 空 | 访问密钥。建议用环境变量而不是写进配置文件 |
| `OVP_BACKUP_S3_KEEP` | `backup.s3.keep` | `30` | 存储桶中保留的备份份数 |
```

```markdown
## S3 备份

每次本地备份成功后（定时备份或在面板中手动触发），服务端把同一个文件上传到存储桶，并只保留前缀下最新的 `backup.s3.keep` 份。只有名为 `ovp-YYYYMMDD-HHMMSS.db` 的对象会被清理。上传失败不影响本地备份；失败会写入日志和审计日志（`backup.s3_upload_fail`），并显示在「设置 → 系统」中。

备份不包含 `master.key`。请另行保存它，否则恢复后无法解密通知渠道密钥、两步验证密钥和 OIDC 客户端密钥。

## 单点登录（OIDC）

在「设置 → 系统」中配置。前提：

- 必须已设置 `public_url`（`OVP_PUBLIC_URL`）。在身份提供方登记回调地址 `<public_url>/api/v1/auth/oidc/callback`。
- 签发者地址必须与提供方公布的完全一致（对照 `<issuer>/.well-known/openid-configuration` 中的 `issuer` 字段）。

用户按 `sub` 声明匹配。已有用户在「账号 → 单点登录」中绑定身份。开启「自动创建用户」后，未知身份会得到一个新用户，角色为默认角色或由所配置的声明映射得到。开启「禁用密码登录」后，只有管理员仍可用密码登录，这样即使提供方故障也不会被锁在外面。

## Prometheus

服务端的 `GET /metrics` 以 Prometheus 文本格式返回每个序列的最新值。需要 API 令牌（只读范围即可），抓取配置同英文页示例。

序列名为 `ovp_<指标名，点换成下划线>`，带标签 `device`、`device_id`、`label`，并带样本时间。另外导出 `ovp_device_up`、`ovp_probe_up`、`ovp_probe_latency_ms`、`ovp_alerts_firing`。超过 24 小时没有更新的序列不导出。
```

- [ ] **Step 12.3: 采集端配置参考页追加内容**

英文页配置表中，紧接 `OVP_PUBLIC_IP_URL` 一行之后追加：

```markdown
| `OVP_METRICS_LISTEN` | `--metrics-listen` | `metrics_listen` | empty | Serve the samples of the latest collection as Prometheus text on this address, e.g. `127.0.0.1:9101`. Off by default. The endpoint has no authentication: keep it on a loopback address or behind a firewall |
```

中文页对应位置追加：

```markdown
| `OVP_METRICS_LISTEN` | `--metrics-listen` | `metrics_listen` | 空 | 在该地址以 Prometheus 文本格式提供最近一次采集的样本，如 `127.0.0.1:9101`。默认不监听。该端点没有认证，请只监听回环地址或置于防火墙之后 |
```

- [ ] **Step 12.4: 全量自动化验证**

Run: `go vet -tags nowebui ./... && go test -tags nowebui ./... 2>&1 | tail -n 30`
Expected: `go vet` 无输出；所有包 `ok` 或 `no test files`，没有 `FAIL`。

Run: `go test -race ./hub/sso ./hub/promexport ./hub/backups3 ./hub/maintenance ./agent/metricsexport ./internal/promtext`
Expected: 六个包均 `ok`。

Run: `CGO_ENABLED=0 go build -tags nowebui ./... && GOOS=linux GOARCH=mipsle GOMIPS=softfloat CGO_ENABLED=0 go build -o /dev/null ./agent/cmd/ovp-agent && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -tags nowebui -o /dev/null ./hub/cmd/ovp-hub`
Expected: 无输出（新依赖不破坏静态编译与交叉编译）。

Run: `go list -deps ./agent/cmd/ovp-agent | grep -E "coreos/go-oidc|golang.org/x/oauth2|minio-go" ; echo "agent-clean=$?"`
Expected: `agent-clean=1`（采集端未引入服务端专用依赖）。

Run: `grep -n "go-oidc\|x/oauth2\|minio-go" go.mod`
Expected: 三行直接依赖：`github.com/coreos/go-oidc/v3`、`github.com/minio/minio-go/v7`、`golang.org/x/oauth2`。

确认本计划的每条路由都有契约测试与角色测试（逐条在测试文件中能搜到路径字符串）：

Run:

```bash
for p in /api/v1/auth/providers /api/v1/system/oidc /api/v1/auth/oidc/start /api/v1/auth/oidc/callback \
         /api/v1/me/oidc /api/v1/me/oidc/link /metrics /api/v1/system/s3; do
  printf '%-34s openapi=%s tests=%s\n' "$p" \
    "$(grep -c "^  $p:" proto/openapi.yaml)" \
    "$(grep -rl "\"$p" --include=*_test.go hub | wc -l)"
done
```

Expected: 8 行，每行 `openapi=1` 且 `tests` 不小于 1。

- [ ] **Step 12.5: 手动验证 OIDC（对应验收标准 7）**

用一个常见的提供方完成一次真实登录。以 Keycloak 为例（按其官方「Docker 入门」文档以开发模式启动；Authentik 等同理）：

1. 在提供方新建一个机密客户端（confidential，授权码流程），客户端 ID `ovp`，回调地址填 `http://localhost:4399/api/v1/auth/oidc/callback`，记下客户端密钥；建一个测试用户，并给它一个组或角色（如 `ovp-admins`），让该值出现在 ID Token 的某个声明里（Keycloak 可用 `realm_access.roles`，或加一个 groups 映射器）。
2. 以 `OVP_PUBLIC_URL=http://localhost:4399` 启动服务端，用管理员的读写令牌写入设置（网页设置页由计划 6 提供，此时用接口）：

```bash
curl -fsS -X PUT -H "Authorization: Bearer $OVP_PAT" -H "Content-Type: application/json" \
  http://localhost:4399/api/v1/system/oidc -d '{
    "enabled": true,
    "issuer": "http://localhost:8080/realms/ovp",
    "client_id": "ovp",
    "client_secret": "PASTE-THE-CLIENT-SECRET",
    "scopes": "openid profile email",
    "button_label": "Keycloak",
    "auto_create": true,
    "default_role": "viewer",
    "role_claim": "realm_access.roles",
    "role_map": {"ovp-admins": "admin"},
    "disable_password_login": false
  }'
curl -fsS http://localhost:4399/api/v1/auth/providers
```

Expected: PUT 返回的 `client_secret` 为 `********`，`redirect_url` 为 `http://localhost:4399/api/v1/auth/oidc/callback`；`providers` 返回 `"oidc":{"enabled":true,"label":"Keycloak"}`。

3. 浏览器打开 `http://localhost:4399/api/v1/auth/oidc/start`。

Expected: 跳到提供方登录页；登录后回到 `http://localhost:4399/`，已是登录状态；`GET /api/v1/me` 显示新建的用户，角色为 `admin`（声明命中映射）；审计日志有 `user.oidc_create` 和 `login.oidc`。

4. 在提供方的登录页点「取消」或改用一个没有权限的场景（把 `auto_create` 改为 `false` 后用另一个从未登录过的提供方用户）。

Expected: 回到 `http://localhost:4399/login?oidc_error=not_authorized`（取消时为 `provider_error`），没有建立会话。

5. 把 `disable_password_login` 设为 `true`：用一个非管理员本地用户的正确密码调用 `POST /api/v1/auth/login`。

Expected: `403`，错误码 `password_login_disabled`；管理员仍能用密码登录。

6. 检查数据库中没有明文密钥：

```bash
grep -c "PASTE-THE-CLIENT-SECRET" "$OVP_DATA_DIR/ovp.db" || true
```

Expected: `0`（把占位符换成实际使用的密钥再查）。

把使用的提供方名称与版本、以上各步的结果写进 PR 描述；没有条件验证的提供方在文档中如实标注「未验证」。

- [ ] **Step 12.6: 提交**

```bash
git add site
git commit -m "docs: document OIDC, Prometheus export and S3 backup settings"
```

---

## 规格覆盖对照

| 规格条目 | 任务 |
|---|---|
| 第 2 节：三个新依赖只进服务端 | Task 3（go-oidc、oauth2）、Task 10（minio-go）；Task 12.4 校验采集端未引入 |
| 第 6 节迁移 4：`users.oidc_subject` 与唯一索引 | Task 1 |
| 8.4 设置键、密钥加密、掩码 | Task 3 |
| 8.4 授权码 + PKCE + `state`/`nonce` 短期 Cookie | Task 4（Cookie）、Task 5（流程） |
| 8.4 校验 ID Token、按 `sub` 找用户、`auto_create`、`default_role`、`role_claim`、`role_map` | Task 4（映射）、Task 5 |
| 8.4 启用要求 `public_url` | Task 3 |
| 8.4 `disable_password_login` 只对管理员保留密码登录 | Task 1（判断）、Task 6（登录处理器） |
| 8.4 `GET /api/v1/auth/providers` | Task 3 |
| 9.1 `GET/PUT /api/v1/system/oidc`（admin） | Task 3 |
| 8.5 服务端 `GET /metrics`（API 令牌）、命名、四个固定指标、转义 | Task 7、Task 8 |
| 8.5 采集端 `OVP_METRICS_LISTEN` | Task 9 |
| 8.6 S3 配置键与环境变量、上传同名对象、按 `keep` 清理、失败只记日志和审计 | Task 10、Task 11 |
| 第 11 节：最小 OIDC 提供方跑通完整流程，覆盖 `state` 不匹配、`nonce` 不匹配、未授权用户 | Task 5（`TestOIDC_FullFlow_AutoCreateAndRoleSync`、`TestOIDC_StateMismatch`、`TestOIDC_NonceMismatch`、`TestOIDC_UnauthorizedUser`） |
| 第 11 节：迁移后数据完整 | Task 1（`TestMigration4_OIDCSubject`） |
| 第 12 节验收 7（真实提供方）、8（`promtool`） | Task 12.5、Task 8.10 |
| 第 1 期第 17 节：每条路由的契约测试与角色测试 | Task 3、5、6、8、11；Task 12.4 汇总检查 |

## 给计划 6（网页）的接口摘要

完整结构以 `proto/openapi.yaml` 为准（Task 3、5、6、8、11 追加的部分）。要点：

| 用途 | 接口 | 说明 |
|---|---|---|
| 登录页 | `GET /api/v1/auth/providers` → `{password, password_admin_only, oidc: {enabled, label}}` | `oidc.enabled` 为真时显示按钮；`label` 为空时用语言包默认文案；`password_admin_only` 为真时把密码表单收起为「管理员登录」 |
| 登录页按钮 | 浏览器整页跳转到 `/api/v1/auth/oidc/start` | 不要用 `fetch`；这条和 `providers`、`callback` 是公开路由（OpenAPI 里 `security: []`），其余接口都需要登录并带 `x-min-role` |
| 登录页错误 | 读取查询参数 `oidc_error` | 取值见 Task 5 的表；每个值一条双语文案 |
| 密码登录被限制 | `POST /api/v1/auth/login` 返回 `403`，`error.code = "password_login_disabled"` | 提示改用单点登录 |
| 账号页 | `GET /api/v1/me/oidc` → `{enabled, linked, can_unlink}`；`POST /api/v1/me/oidc/link` → `{redirect_url}` 后 `location.href = redirect_url`；`DELETE /api/v1/me/oidc` | 回到 `/account?oidc_linked=1` 或 `/account?oidc_error=…`；`enabled` 为假时隐藏整块 |
| 系统设置：OIDC | `GET/PUT /api/v1/system/oidc` | PUT 发送全部 11 个字段，不要回传 `redirect_url`；`client_secret` 为 `********` 表示不修改；错误码 `bad_request`（校验失败）、`public_url_required`；页面上展示 `redirect_url` 供复制到提供方 |
| 系统设置：S3 | `GET /api/v1/system/s3` → `{configured, endpoint, region, bucket, prefix, keep, last_upload_at, last_object, last_error}` | 只读展示；`configured` 为假时提示用配置文件或环境变量启用；时间为 Unix 毫秒，0 表示尚无 |
| Prometheus | 无界面接口 | 文档页说明抓取配置即可 |

## 规格澄清

以下是规格含糊、自相矛盾或没有覆盖的地方，以及本计划采用的读法。规格文件本身未改动。

1. **迁移 4 的归属与编号。** 规格第 6 节把 `users.oidc_subject` 和计划 4 的三张表放在同一个迁移 4 中，而第 13 节说本计划只依赖第 1 期。本计划的读法（与跨计划约定一致）：迁移 4 是共享的 `hub/store/migrations/0004_v04.sql`，计划 4 与本计划先执行者创建、后执行者在同一个文件末尾追加（v0.4 发布前允许）；迁移运行器要求文件序号从 1 起连续，所以本计划要求第 2 期计划 1–3 先执行（`0002_v02.sql`、`0003_v03.sql` 已存在，Task 0 核对，不存在即停止），不再提供「改用下一个可用序号」的退路。测试只断言列与索引，不断言版本号。
2. **「短期签名 Cookie」。** 本计划用 `secret.Box`（AES-256-GCM）加密整个流程状态，而不是只做签名。带认证的加密同样防篡改，另外不向浏览器暴露 PKCE verifier；也不需要另行派生签名密钥。
3. **如何把已有用户与 `sub` 关联。** 规格只说「按 `sub` 找用户；找不到且 `auto_create` 为真则创建，否则拒绝」，而 `auto_create` 默认关闭，照字面实现则默认配置下无人能登录。本计划增加由已登录用户发起的绑定：`GET/DELETE /api/v1/me/oidc`、`POST /api/v1/me/oidc/link`（9.1 未列出的三条路由）。没有采用「按用户名或邮箱自动匹配」，因为提供方上可自行修改这些声明时会导致账号被接管。
4. **角色映射何时生效。** 规格未说明。本计划：创建用户时用映射结果（未命中用 `default_role`）；已有用户每次登录时若命中映射则同步角色，未命中保持不变；不降级最后一个启用的管理员。`role_claim` 支持点路径（如 `realm_access.roles`）。
5. **`promtool check metrics` 与规格定死的名字冲突。** 验收标准 8 要求通过 `promtool check metrics`，但该工具的命名检查会对规格 8.5 明确给出的 `ovp_probe_latency_ms`（缩写单位 `ms`）以及由规格第 4、7 节指标名推导出的 `ovp_smart_power_on_hours`、`ovp_traffic_days_left`（非基本单位）给出提示并以退出码 3 结束。本计划保留规格的名字（界面、文档、其他计划都依赖它们），把「通过」读作「没有解析错误，且除这三条已知提示外没有其他提示」。为了不再增加提示，累计流量 `net.rx_total`/`net.tx_total` 标为 `counter`，其余以 `_total` 结尾的容量指标标为 `untyped`。**需要产品方确认**：是接受这三条提示，还是在规格中给这三个指标另起导出名（如 `ovp_probe_latency_seconds`）。
6. **`/metrics` 的细节。** (a)「每个序列的最新值」照字面会永久输出早已消失的序列，本计划只输出最近 24 小时内有更新的序列。(b) 规格只给序列行写了时间戳，四个固定指标本计划不带时间戳。(c)「需要 `read` 范围的 API 令牌」读作「必须用 API 令牌，`read` 范围即可」，Cookie 会话返回 `403 token_required`。(d) `ovp_probe_latency_ms` 的值取 `probe_results_raw` 中该探测最新一行（第 19 节的 `store.Probe` 没有耗时字段）。(e) `ovp_alerts_firing` 按 `severity` 分三行。
7. **S3 的配置来源。** 规格 8.6 说是配置键与 `OVP_BACKUP_S3_*` 环境变量，9.1 也没有 S3 的写接口；但总体设计 6.4 说「S3 密钥用服务端主密钥加密后入库」，第 2 期规格第 10 节说设置页「增加 OIDC 与 S3 备份设置」。本计划按 8.6 和 9.1：S3 只由配置文件和环境变量配置，密钥不入库；另加只读的 `GET /api/v1/system/s3`（9.1 未列出）让设置页能展示状态与最近一次结果。若产品方希望在界面中修改 S3 设置，需要先修订规格（新增写接口与加密入库）。
8. **回调的失败方式。** 规格未说明。回调是浏览器跳转，本计划一律 302 回面板并带 `oidc_error`，不返回 JSON 错误；OIDC 未启用时两个接口返回 `404 oidc_disabled`。
9. **`disable_password_login` 的边界。** 仅当 `oidc.enabled` 也为真时才生效（否则非管理员将无任何登录方式），接口拒绝在未启用 OIDC 时打开它；判断放在密码校验成功之后，避免泄露账号信息。`GET /api/v1/auth/providers` 的 `password` 恒为 `true`（与规格示例一致），另加 `password_admin_only` 字段供登录页调整展示。
10. **自动创建的用户没有密码。** `users.password_hash` 非空，本计划写入 `!`（任何密码都不匹配，前提见 Task 0 的 A12）。这类用户不能解绑（`409 no_password`）。
11. **哪些备份会上传。** 「本地备份成功后上传」读作经 `maintenance.Backup` 产生的备份（定时备份与 `POST /api/v1/system/backups`）；`ovp-hub backup <file>` 写到用户指定的文件，不上传。上传在后台进行，接口不等待它完成。超过 16MiB 的数据库由 minio-go 自动分片上传，这条路径只在 Task 11.11 的手动验证中覆盖（假服务只实现单次 PUT）。
12. **采集端 `/metrics`。** 规格未说明标签与认证。本计划只带 `label` 标签（采集端不知道自己在服务端的名称与 ID），不做认证，监听非回环地址时记录警告。
13. **第 19 节之外的前提。** 第 1 期规格第 19 节没有定死、而本计划必须用到的东西列在 Task 0 的 A1–A12：配置结构的字段名、建立会话的函数、登录处理器的位置、迁移文件的位置、OpenAPI 文件的约定、采集端配置加载与主循环、serve 装配文件。其中 A2（公开路由的注册方式）已由规格 19.3 的 `HandlePublic` 定死，A3（建立会话）已由规格 19.3 的 `(*api.Server).StartSession(w, r, userID int64) error` 定死（第 1 期计划 4 导出；它建会话、按 `api.IsHTTPS` 设 Cookie 的 `Secure`、审计 `login.success`），A9（serve 装配）已由跨计划约定的 app 字段 `a.cfg`、`a.clk`、`a.log`、`a.box`、`a.st`、`a.ing`、`a.api` 和 `// wire:*` 标记定死，A4（密码哈希函数）因测试改用 `hubtest` 的用户而取消；这些行保留编号只为不打乱其余引用。原先的 `hub/sso/phase1.go` 适配文件已删除，`hub/sso` 不自建会话或会话 Cookie。OIDC 成功登录会写两条审计：`login.success`（`StartSession` 写）和 `login.oidc`（本包写，记录登录方式）。
14. **与第 1 期规格 19.3 对齐（修订记录）。** 本计划最初自带一个测试装配包（原 Task 2），用空角色注册公开路由，用 `invalid_request` 作校验错误码，按 `public_url` 的前缀决定 Cookie 的 `Secure`。19.3 定稿后改为：(a) 路由测试只用第 1 期计划 4 的 `hub/hubtest`，Task 2 取消（编号保留）；`hubtest` 的 `Do` 只会用令牌认证，凡是依赖 Cookie 的请求（带流程 Cookie 的 `callback`、用浏览器会话发起绑定、OIDC 自动创建的用户查看和解绑）由 `hub/sso/fixture_test.go` 里的 `browse` 发出，这些请求不做契约校验，同一路由的契约校验由能用 `Do` 的用例承担（Task 5 的 Step 5.3、Task 6 的 Step 6.2 各有说明）。唯一没有被 `Do` 校验到的成功响应是 `POST /api/v1/me/oidc/link` 的 `200`（只能由浏览器会话得到），测试改为断言响应体恰好只有 `redirect_url` 一个字段。(b) 每个任务的 OpenAPI 步骤移到写测试之前，需要登录的操作补上 `x-min-role`。(c) 公开路由改用 `HandlePublic`；它接收 `http.HandlerFunc`，而 `api.Error` 的错误类型没有导出，所以 `hub/sso` 自带 `httpError` 和 `public` 包装来输出同样格式的错误体。(d) 校验错误码改为 `bad_request`（测试内 OIDC 提供方返回的 `invalid_request` 是 OAuth 协议的错误串，不属于本条，保持不变）。(e) 流程 Cookie 的 `Secure` 改用 `api.IsHTTPS(r)`。回调地址与各个 302 目标仍由 `public_url` 拼出，不按请求判断协议：提供方只认事先登记的那一个地址。
15. **自检记录（本次修订）。** 步骤改号后逐一核对了交叉引用：Task 5 的 5.8–5.10、Task 8 的 8.8–8.11、Task 11 的 11.9–11.12 编号未变，所以文中对 Step 8.10、Task 11.11、Task 12.4、Task 12.5 的引用仍然正确；Task 3、5、6、8、11 的 Interfaces 已按新的辅助函数签名更新（`findCookie`、`sessionCookie`、`redirectTo`、`wantLoginError` 改为接收状态码和 `http.Header`，`setFlowCookie`、`clearFlowCookie` 多了 `*http.Request` 参数，`sessionFor` 删除）；Step 12.4 按路径字符串搜索测试文件的检查对改写后的测试仍然成立。
16. **跨计划约定对齐（第二次修订）。** (a) 会话：A3 的「本地 `auth.StartSession` + `phase1.go` 适配」整体删除，回调经 `s.opt.StartSession` 调用 `(*api.Server).StartSession`（`RegisterRoutes` 默认设置），Task 0 Step 0.2 把它列为事实并核对签名；`TestOIDC_FullFlow_AutoCreateAndRoleSync` 额外断言每次登录新增一条 `login.success` 审计。(b) 回调地址：`redirect_uri` 不变，仍只由 `public_url` 拼出（`<public_url>/api/v1/auth/oidc/callback`），不用 `api.IsHTTPS`、不看请求的 Host。(c) 迁移：`0004_v04.sql` 与计划 4 共用、各自追加，删除「下一个可用序号」分支，Task 0 要求 `0002_v02.sql`、`0003_v03.sql` 已存在。(d) serve 装配：Task 5、8、11 的装配代码直接使用 `a.cfg`、`a.st`、`a.box`、`a.clk`、`a.ing`、`a.api`、`a.log`，插在 `// wire:update` 标记的上一行，不再有「换成实际名字」的说明；涉及 `hub/cmd/ovp-hub` 的构建与测试命令加 `-tags nowebui`。(e) Task 0 用一个临时测试（`hub/zzprecheck`，跑完即删）核对本计划依赖的三条 `hubtest` 行为：`Do` 的 path 可带查询串；`Do` 接受正文非 JSON、OpenAPI 未声明 `content` 的 302；`httptest.NewRequest` 用 https 目标时设置 `r.TLS`，`api.IsHTTPS` 为真。(f) 本计划没有列表接口，`next_cursor` 规则不涉及。
17. **按已完成的第 1 期计划落实适配点（第三次修订）。** A1、A5、A8、A10、A12 改为事实，相关步骤给出确定代码：(a) A5——Task 6 Step 6.6 整个替换第 1 期计划 4 的 `hub/api/handlers_auth.go` `handleLogin`，在 `s.auth.CheckLogin` 成功之后、`s.StartSession` 之前判断 `PasswordLoginRestricted` 与 `u.Role`（`string`）。(b) A12——`auth.VerifyPassword` 对 `!` 这类非法哈希返回 `false`，OIDC 自动创建的用户用密码登录得到 `401 invalid_credentials`。(c) A8——采集端配置按第 1 期计划 2 的 `Config` yaml 标签 + `options()` 表追加 `metrics_listen`，校验放在 `Load` 末尾；主循环是 `agent/cmd/ovp-agent/run.go` 的 `serve`，监听在 `transport.New` 之前建立（失败经 `fail` 以退出码 2 结束），样本在 `transport.Options.Collect` 回调里交给导出器；Task 9 的测试改用第 1 期的 `writeFile`/`env` 辅助函数和 `--config`，不再读本机默认配置文件。(d) A1/A10——第 1 期计划 3 的服务端配置没有 yaml 标签、由 `keys` 表驱动且拒绝未登记的文件键，所以 Task 11 把 `backup.s3.*` 七项登记进 `keys`（无命令行参数），`ApplyEnv` 在 `validate()` 之前调用负责默认值与校验，并新增经 `Load` 的端到端测试 `TestS3Config_ThroughLoad`。剩下需在执行时记录的只有 A6、A7、A11。另外：第 4 期计划 1 的手机端登录 `POST /api/v1/mobile/login` 也调用 `CheckLogin`，它在自己的处理器里调用本计划的 `(*store.Store).PasswordLoginRestricted` 做同样的判断（403 `password_login_disabled`），所以本方法的名字与语义不得改动。
