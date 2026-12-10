# 第 2 期计划 4：需要关注、看板、状态页（服务端） Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 在 `ovp-hub` 中实现 v0.4 的三项展示能力的服务端部分：`GET /api/v1/attention`（需要关注）、自定义看板的增删改查、公开状态页（管理接口、事件公告、公开接口、徽章、独立域名）。

**Architecture:** 三个互相独立的新包 `hub/attention`、`hub/dashboard`、`hub/statuspage`，各自向 `api.Server` 注册路由，数据访问全部经 `hub/store` 新增的方法（直接按规格定义的表结构写 SQL，不依赖前序计划的 Go 结构体）。公开状态页分两层：公开 JSON 与徽章是用 `(*api.Server).HandlePublic` 登记的无需登录的路由；`statuspage.Public.Wrap` 是一个包在最外层的 `http.Handler` 中间件，只负责独立域名隔离和 `/status/<slug>` 页面外壳，自身不响应任何 JSON。公开响应只从专门的公开视图结构体序列化。所有时间逻辑经 `internal/clock` 注入。

**Tech Stack:** Go 1.26、标准库 `net/http`（方法模式路由）、`modernc.org/sqlite`、`github.com/getkin/kin-openapi`（仅测试）。本计划**不新增任何依赖**。

**规格来源：** `docs/superpowers/specs/2026-12-10-phase-2-deep-monitoring-spec.md` 第 6 节（迁移 4）、8.1、8.2、8.3、9.1、11 节；`docs/superpowers/specs/2026-12-10-phase-1-core-spec.md` 第 8.3、8.5、10、11、14.3、19 节。

**不在本计划：** OIDC、Prometheus 导出、S3 备份（计划 5）；全部网页界面（计划 6）。

## Global Constraints

- Go 模块 `github.com/tsix2019/omniviewplus`，仓库根目录单一模块；`go.mod` 为 `go 1.26`；`CGO_ENABLED=0`。
- 不新增依赖。依赖白名单以两份规格为准；`github.com/getkin/kin-openapi` 只能出现在 `_test.go` 和第 1 期的 `hub/hubtest`（只被测试导入的包）中，本计划的代码不直接导入它。
- 路由测试一律使用第 1 期计划 4 建好的 `hub/hubtest`（第 1 期规格 19.3）：`hubtest.New(t)`、`env.Do/DoRaw(role auth.Role, method, path, body) *hubtest.Response`，角色取 `auth.RoleViewer`/`auth.RoleOperator`/`auth.RoleAdmin`/`hubtest.ReadOnly`/`hubtest.Anonymous`。**本计划不创建、不修改 `hub/hubtest`，不往里加符号，也不另建功能相近的包**；它没有的辅助函数（`decode`、`nowMS`、`execSQL`、`newEnv` 等）写在使用它的包自己的 `_test.go` 里。
- `Do` 会用 `proto/openapi.yaml` 校验响应，所以接口描述（任务 5）排在所有路由测试之前。接口描述遵循第 1 期的约定：完整路径、唯一的 `operationId`、需要登录的操作带 `x-min-role`、公开操作写 `security: []` 且不带 `x-min-role`、错误响应 `default: { $ref: '#/components/responses/Error' }`。
- 依赖方向：`hub/store` 不依赖其他 hub 包；`hub/attention`、`hub/dashboard`、`hub/statuspage` 只依赖 `hub/store`、`hub/api`、`hub/auth`、`internal/*`、`proto/*`。
- 所有写操作经 `store.Store.Write`（单一写协程）；读操作经 `store.Store.Reader()`。
- 时间一律为 Unix 毫秒整数（数据库与 JSON 都是）。JSON 字段名用 snake_case。
- 所有依赖时间的逻辑通过 `internal/clock.Clock` 注入；测试用 `clock.NewFake` 和 `Advance`，**不使用固定 `sleep`**。
- 错误响应格式 `{"error": {"code": "...", "message": "..."}}`。参数校验失败一律 `400` 加错误码 `bad_request`。
- 角色：`viewer` < `operator` < `admin`。看板路由最低 `viewer`；状态页管理路由最低 `operator`；`GET /api/v1/attention` 最低 `viewer`；公开状态页接口无需登录，用 `(*api.Server).HandlePublic(pattern string, h http.HandlerFunc)` 登记（`Handle` 传入非法角色会 panic）。
- 判断请求是否经 HTTPS 到达只能调用 `api.IsHTTPS(r)`。本计划目前没有这类判断。
- 公开状态页的**信息最小化**：公开响应只含对外显示名、状态（`up`/`down`/`degraded`/`unknown`）、可用率、事件公告；不得出现设备 ID、主机名、IP、探测目标、指标值。公开响应只能由 `hub/statuspage` 中的 `PublicView` 系列结构体序列化。
- 迁移是嵌入的 SQL 文件 `hub/store/migrations/000N_v0N.sql`（第 1 期计划 3 的 `hub/store/migrate.go`：`//go:embed migrations/*.sql`、`loadMigrations()`，序号必须是连续的 1..N）。迁移 4 是 `hub/store/migrations/0004_v04.sql`，由本计划和计划 5 共同组成，各自追加、语句互不依赖（见任务 1）；`0002_v02.sql`、`0003_v03.sql` 必须已经存在（任务 0）。
- 列表接口在最后一页返回 `"next_cursor": null`（OpenAPI 里是 `nullable: true` 的字符串，Go 里是 `*string`），不是空串；不分页的列表（看板列表、状态页列表）也带这个字段，恒为 `null`。
- 代码标识符、注释、提交信息、日志用英文；提交信息遵循约定式提交。
- 每个 REST 路由至少一个契约测试（响应符合 `proto/openapi.yaml`）和一个角色限制测试。
- 测试命令统一带 `-tags nowebui`（没有网页构建产物时 `hub/webui` 需要它；有产物时无害）。

## 文件结构

| 文件 | 动作 | 职责 |
|---|---|---|
| `hub/store/migrations/0004_v04.sql` | 新建或追加 | 迁移 4 中三张表与一个索引的 SQL（与计划 5 共用这个文件，各自追加，顺序无关） |
| `hub/store/migrate_v4_display_test.go` | 新建 | 从版本 3 升级到最新版本后三张表存在、数据完整 |
| `hub/store/dashboards.go` / `_test.go` | 新建 | `dashboards` 表读写 |
| `hub/store/statuspages.go` / `_test.go` | 新建 | `status_pages`、`status_incidents` 表读写 |
| `hub/store/display_queries.go` / `_test.go` | 新建 | 需要关注与可用率所需的只读查询（探测到期、未确认告警、离线区间、探测小时汇总、状态页条目状态） |
| `hub/store/display_helpers_test.go` | 新建 | store 测试的公共辅助函数 |
| `proto/openapi.yaml` | 修改（追加） | 本计划全部路由与结构定义 |
| `hub/attention/forecast.go` / `_test.go` | 新建 | 最小二乘磁盘预测 |
| `hub/attention/attention.go` / `_test.go` | 新建 | 条目来源、排序、60 秒缓存 |
| `hub/attention/routes.go` / `_test.go` | 新建 | `GET /api/v1/attention` |
| `hub/dashboard/layout.go` / `_test.go` | 新建 | 布局结构与校验 |
| `hub/dashboard/routes.go` / `_test.go` | 新建 | 看板路由与归属/共享规则 |
| `hub/statuspage/model.go` / `_test.go` | 新建 | 条目、页面、公告的输入结构与校验 |
| `hub/statuspage/manage.go` / `_test.go` | 新建 | 状态页与公告的管理路由；`manage_test.go` 还放 `statuspage` 包测试共用的辅助函数（`newEnv`、`decode`、`nowMS`、`execSQL`） |
| `hub/statuspage/uptime.go` / `_test.go` | 新建 | 可用率纯函数 |
| `hub/statuspage/view.go` / `_test.go` | 新建 | 公开视图结构体与构建 |
| `hub/statuspage/badge.go` / `_test.go` | 新建 | 徽章 SVG |
| `hub/statuspage/ratelimit.go` / `_test.go` | 新建 | 按 IP 的固定窗口限流 |
| `hub/statuspage/public.go` / `_test.go` | 新建 | 公开接口（经 `HandlePublic` 登记）、30 秒缓存、发布规则、独立域名隔离中间件 `Wrap`、公开页的单页应用外壳 |
| `hub/statuspage/fixture_test.go` | 新建 | 状态页测试共用的数据夹具 |
| `hub/statuspage/leak_test.go` | 新建 | 信息泄露与独立域名隔离测试 |
| `hub/webui/fs.go` / `_test.go` | 新建 | 导出 `webui.FS()`（内嵌网页产物的根文件系统，状态页外壳读 `index.html`） |
| `hub/cmd/ovp-hub/serve.go` | 修改 | `// app:fields` 加 `statusPublic`；`// wire:update` 上一行装配三个新包；`listenAndServe` 里用 `Wrap` 包住 `a.mux` |

---

### Task 0: 复核前提

本计划在第 1 期和第 2 期计划 1–3 的代码写出之前编写。动手前逐项确认下面的符号、表和指标与实际代码一致。**任何一项不一致：停下，先修订本计划中受影响的代码，再继续。** 不要边做边猜。

**Files:** 无改动。

**Interfaces:**
- Consumes: 第 1 期规格第 19 节的全部签名（含 19.3 的 `hub/hubtest`、`HandlePublic`、`IsHTTPS`）；第 2 期规格第 6 节迁移 2、3 的表结构。
- Produces: 一份核对结论（写进本任务的提交说明或 PR 描述）。

- [ ] **Step 1: 模块与工具链**

Run: `head -5 go.mod && go version`
Expected: 输出含 `module github.com/tsix2019/omniviewplus` 与 `go 1.26`；`go version` 不低于 1.26。

Run: `grep -n "getkin/kin-openapi\|modernc.org/sqlite" go.mod`
Expected: 两行都存在。

- [ ] **Step 2: 第 19 节的 Go 符号**

逐条运行，每条都应恰好命中（命中不到即不一致）：

```bash
grep -rn "func Open(ctx context.Context, path string, clk clock.Clock) (\*Store, error)" hub/store/
grep -rn "func (s \*Store) Write(ctx context.Context, fn func(tx \*sql.Tx) error) error" hub/store/
grep -rn "func (s \*Store) Reader() \*sql.DB" hub/store/
grep -rn "ErrNotFound = errors.New" hub/store/
grep -rn "func (s \*Store) ListDevices(ctx context.Context) (\[\]Device, error)" hub/store/
grep -rn "func (s \*Store) CreateDevice(ctx context.Context, name, group, tokenHash, fingerprint string) (int64, error)" hub/store/
grep -rn "func (s \*Store) TouchDevice(id int64, tsMS int64)" hub/store/
grep -rn "func (s \*Store) Flush(ctx context.Context) error" hub/store/
grep -rn "func (s \*Store) LatestLabels(deviceID int64, metric string) \[\]Latest" hub/store/
grep -rn "func (s \*Store) QueryRange(ctx context.Context, deviceIDs \[\]int64, metrics \[\]string, label \*string, fromMS, toMS int64) (\[\]SeriesData, error)" hub/store/
grep -rn "func (s \*Server) Handle(pattern string, min auth.Role, h HandlerFunc)" hub/api/
grep -rn "func (s \*Server) HandlePublic(pattern string, h http.HandlerFunc)" hub/api/
grep -rn "func IsHTTPS(r \*http.Request) bool" hub/api/
grep -rn "func WriteJSON(w http.ResponseWriter, status int, v any)" hub/api/
grep -rn "func Error(status int, code, message string) error" hub/api/
grep -rn "func DecodeJSON(r \*http.Request, v any) error" hub/api/
grep -rn "func (s \*Server) Audit(r \*http.Request, action, target string, detail any)" hub/api/
grep -rn "func New(d Deps) \*Server" hub/api/
grep -rn "func (s \*Server) Handler() http.Handler" hub/api/
grep -rn "func FromContext(ctx context.Context) (\*Principal, bool)" hub/auth/
grep -rn "func NewFake(start time.Time) \*Fake" internal/clock/
grep -rn "func (f \*Fake) Advance(d time.Duration)" internal/clock/
grep -rn "func Compare(a, b string) int" internal/semver/
grep -rn "func Valid(s string) bool" internal/semver/
grep -rn "func MetricName(s string) bool" proto/validate/
grep -rn "func NewToken(prefix string) (plain string, hash string)" hub/ingest/
grep -rn "func NewBus() \*Bus" hub/stream/
grep -rn "func Open(dataDir string, envKey string) (\*Box, error)" hub/secret/
grep -rn "Version = \"dev\"" proto/meta/
```

再目视确认这些结构体字段存在且类型一致：`store.Device{ID int64; Name string; AgentVersion string; LastSeen int64; CreatedAt int64}`、`store.Latest{Metric, Label string; TS int64; Value float64}`、`store.Point{TS int64; Avg, Max float64}`、`store.SeriesData{DeviceID int64; Metric, Label string; Points []Point}`、`auth.Principal{UserID int64; Username string; Role Role}`、`auth.RoleViewer/RoleOperator/RoleAdmin`、`api.Deps{Store, Ingest, Bus, Secret, Clock, Config}`、`ingest.Options{Store, Clock, ReportInterval, HubVersion}`。

- [ ] **Step 3: 表结构**

迁移的形式是第 1 期计划 3 定下的事实：`hub/store/migrate.go` 用 `//go:embed migrations/*.sql` 内嵌 `hub/store/migrations/000N_<name>.sql`，`loadMigrations()` 要求序号恰好是 1..N。本计划的迁移 4 只是一个 SQL 文件，不改 Go 代码。

```bash
grep -n "go:embed migrations/\*.sql\|func loadMigrations() (\[\]migration, error)" hub/store/migrate.go
ls hub/store/migrations/
```

Expected: 第一条命令两行都命中；目录里有 `0001_init.sql`、`0002_v02.sql`（第 2 期计划 1）、`0003_v03.sql`（第 2 期计划 2、3），可能已有 `0004_v04.sql`（计划 5 先执行，里面是 `users.oidc_subject` 的语句），没有 `0005_*.sql` 及更大的序号。缺 `0002_v02.sql` 或 `0003_v03.sql` 即停止：先执行第 2 期计划 1–3，不要用别的序号绕开（运行器要求序号连续）。

逐条确认下面的列存在（在迁移文件里搜索）：

```bash
grep -rn "last_value REAL" hub/store/            # probes.last_value（迁移 3）
grep -rn "'tls'" hub/store/                       # probes.kind 的 CHECK 含 tls、domain
grep -rn "ok_count INTEGER NOT NULL, total INTEGER NOT NULL" hub/store/   # probe_results_1h
grep -rn "CREATE UNIQUE INDEX alerts_firing ON alerts(key) WHERE resolved_at IS NULL" hub/store/
grep -rn "acked_at INTEGER" hub/store/
grep -rn "last_ip TEXT NOT NULL DEFAULT ''" hub/store/
```

并确认：`probes.device_id` 在迁移 3 后可为 NULL；`probes` 有 `created_at`、`enabled`、`last_ok` 列；`devices` 有 `last_seen`、`created_at`、`hostname` 列；`api_tokens` 有 `user_id, name, token_hash, scope, created_at` 列；`users` 有 `username, password_hash, role, created_at` 列且其余列都有默认值。

- [ ] **Step 4: 告警去重键与指标名**

```bash
grep -rn "offline:dev:" hub/alert/
grep -rn "\"probe:\"\|probe:%d" hub/alert/
grep -rn "smart.health\|smart.reallocated\|smart.pending\|smart.media_errors\|smart.wear_pct\|pool.health\|pkg.updates\|traffic.quota_pct\|disk.usage" proto/metrics/
```

Expected: 离线告警的 `key` 为 `offline:dev:<device_id>`，探测告警为 `probe:<probe_id>`；九个指标名全部存在且拼写与上面完全一致。再确认 `tls`/`domain` 探测把剩余天数写进 `probes.last_value`（`grep -rn "last_value" hub/`）。

- [ ] **Step 5: 路由测试环境 `hub/hubtest` 与 `api.Server` 的行为**

`hub/hubtest` 是第 1 期计划 4 建好的、全项目唯一的路由测试包（第 1 期规格 19.3）。本计划只使用它：不创建、不修改、不往里加符号，也不另建功能相近的包。

Run: `go doc ./hub/hubtest`
Expected: 输出中有且签名一致：

```go
const (
	Password   = "..."
	Origin     = "http://hub.test"
	RemoteAddr = "192.0.2.1:40000"
	StartMS    int64 = 1_790_000_000_000
)
const (
	Anonymous auth.Role = ""
	ReadOnly  auth.Role = "readonly"
)
func SpecPath() string
type Env struct {
	Server  *api.Server
	Handler http.Handler
	Store   *store.Store
	Clock   *clock.Fake
	Bus     *stream.Bus
	Secret  *secret.Box
	Ingest  *ingest.Hub
	Config  *config.Config
	Dir     string
}
func New(t testing.TB, tweak ...func(*config.Config)) *Env
func (e *Env) Do(role auth.Role, method, path string, body any) *Response
func (e *Env) DoRaw(role auth.Role, method, path string, body any) *Response
func (e *Env) Token(role auth.Role) string
func (e *Env) UserID(role auth.Role) int64
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}
func (r *Response) ErrorCode() string
func (r *Response) JSON(v any)
```

再读 `hub/hubtest/hubtest.go`，确认本计划的测试所依赖的四点行为：

1. 三个用户的用户名就是角色名（`admin`、`operator`、`viewer`），`admin` 的 ID 为 1；时钟从 `time.UnixMilli(StartMS)` 起。
2. `Do`/`DoRaw` 用 `httptest.NewRequest(method, Origin+path, …)` 构造请求（`Host` 为 `hub.test`，`RemoteAddr` 为常量 `RemoteAddr`），以 `Authorization: Bearer` 携带令牌，`Anonymous` 不带凭证。
3. `Do`/`DoRaw` 把请求交给 **`e.Handler`**（不是每次重新取 `e.Server.Handler()`）。任务 14、15 的测试会把这个字段改赋为 `pub.Wrap(env.Server.Handler())`。
4. `Do` 用 `proto/openapi.yaml` 校验响应：路径、方法、状态码、响应体；路径模板里只有整段的 `{参数}` 才参与匹配。`DoRaw` 不校验。

再阅读 `hub/api` 中 `Handle`、`HandlePublic` 与中间件的实现，确认并记录：

1. 路由登记在 `http.ServeMux` 上，处理器里可用 `r.PathValue("id")` 取路径参数。
2. 未登录返回 401，角色不足返回 403。
3. 参数校验失败一律是 `400` 加错误码 `"bad_request"`（第 1 期规格 19.3 的定案，本计划全文照此书写）。
4. `Handle` 是否已自动为变更请求写审计日志。如果是，删除本计划各处理器中显式的 `srv.Audit(...)` 调用，避免重复。
5. `Bearer ovp_pat_…` 令牌在 `api_tokens.token_hash` 中存的是 `ingest.HashToken(plain)`；`scope='write'` 的令牌可执行所属用户角色的全部操作且不需要 CSRF 校验。
6. 删除类接口的成功状态码。本计划用 `204`；如果第 1 期统一用 `200` 加空对象，按第 1 期改。
7. `Store.Write` 把 `fn` 返回的错误原样（或以 `%w` 包装）返回，使 `errors.Is` 可用。
8. `HandlePublic(pattern, h http.HandlerFunc)` 登记的路由没有认证、没有 CSRF 检查、没有自动审计，初始化完成前返回 `409 setup_required`；`Handle` 传入非法角色会 panic（所以公开路由不能用 `Handle` 登记）。`Server.Handler()` 给所有响应加第 1 期规格第 10 节的四个安全响应头。
9. 判断请求是否经 HTTPS 到达的唯一入口是 `api.IsHTTPS(r)`。本计划没有这类判断；实现时如需添加，不要自己读 `r.TLS` 或 `X-Forwarded-Proto`。

- [ ] **Step 6: `openapi.yaml`、网页嵌入、客户端 IP、入口**

```bash
head -20 proto/openapi.yaml
grep -n "^  /api/v1/me:\|^  /me:" proto/openapi.yaml
grep -n "^    Error:" proto/openapi.yaml
grep -n "^security:" proto/openapi.yaml
grep -n "x-min-role" proto/openapi.yaml | head -3
grep -n "^func assets() fs.FS" hub/webui/embed_dist.go hub/webui/embed_stub.go
grep -rn "^func FS()" hub/webui/
grep -n "// app:fields\|// wire:api\|// wire:alert\|// wire:update\|a.mux.Handle(\"/\", a.api.Handler())\|Handler: *realIP(a.mux, a.cfg.TrustedProxies)\|^func realIP" hub/cmd/ovp-hub/serve.go
grep -rn "openapi3filter" hub/
```

确认并记录：

1. `openapi: 3.0.x`（不是 3.1；本计划用 `nullable: true`）。
2. `paths` 的键是完整路径（`/api/v1/me`），每个操作有唯一的 `operationId`。
3. 存在 `components.schemas.Error` 与 `components.responses.Error`，文件有全局 `security`；需要登录的操作带 `x-min-role`，公开操作写 `security: []` 且不带 `x-min-role`（由 `proto/openapi_test.go` 检查）。
4. `hub/webui`（第 1 期计划 4）只导出 `Handler()`；包内的 `assets() fs.FS` 在 `embed_dist.go` 与 `embed_stub.go` 里各有一处（第五条命令两行），还没有 `FS()`（第六条命令没有输出）。任务 16 新增 `webui.FS()`。
5. `serve.go`（第 1 期计划 3、4）：`// app:fields`、`// wire:api`、`// wire:alert`、`// wire:update` 各一处且顺序如此；`a.mux.Handle("/", a.api.Handler())` 一处；`listenAndServe` 里的 `Handler:           realIP(a.mux, a.cfg.TrustedProxies),` 一处；`func realIP` 一处。`realIP` 已按 `OVP_TRUSTED_PROXIES` 把真实客户端地址写进 `r.RemoteAddr`，所以任务 14 的 `PublicOptions.ClientIP` 在装配时留空。任何一项不符即停止（这是跨计划约定，不在本计划内改名）。

- [ ] **Step 7: 名字冲突**

```bash
grep -rn "type Dashboard \|type StatusPage \|type StatusIncident \|type StatusDomain \|type ExpiryProbe \|type OpenAlert \|type DownInterval \|type ProbeHour \|type StatusDeviceState \|type StatusProbeState \|func flag01\|type displayRow " hub/store/
ls hub/attention hub/dashboard hub/statuspage 2>/dev/null
grep -rn "^package hubtest" hub/ | grep -v "^hub/hubtest/"
```

Expected: 三条命令都没有输出（最后一条确认除 `hub/hubtest` 外没有第二个 `hubtest` 包）。

- [ ] **Step 8: 基线测试**

Run: `go build -tags nowebui ./... && go test -tags nowebui ./hub/... ./internal/... ./proto/...`
Expected: 全部 `ok`。基线不绿不得开始。

---

### Task 1: 迁移 4（看板与状态页部分）

**迁移的形式（事实，第 1 期计划 3）：** 迁移是嵌入的 SQL 文件。`hub/store/migrate.go` 用 `//go:embed migrations/*.sql` 内嵌 `hub/store/migrations/000N_<name>.sql`；`loadMigrations()` 按文件名前缀的序号排序，要求序号恰好是 1..N（不连续就报错），`migrate` 把比 `PRAGMA user_version` 新的每个文件各在一个事务里执行，再把 `user_version` 写成该序号。新增或扩充迁移只改 `.sql` 文件，**不改 Go 代码**。迁移 2 是 `0002_v02.sql`（第 2 期计划 1），迁移 3 是 `0003_v03.sql`（第 2 期计划 2、3），两者必须已经存在（任务 0 第 3 步核对）。

**迁移 4 是共享的。** 第 2 期规格第 6 节的迁移 4 是一个文件 `hub/store/migrations/0004_v04.sql`，由两部分组成：本计划的 `dashboards`、`status_pages`、`status_incidents`（含索引 `status_pages_domain`），以及计划 5 的 `users.oidc_subject` 列和 `users_oidc` 索引。两部分涉及的表互不相交，语句互不依赖，先后顺序无关：谁先执行谁新建这个文件，后执行的把自己的语句追加到同一个文件末尾（不建第二个序号为 4 的文件，也不建 `0005_*.sql`）。v0.4 发布之前 `user_version=4` 没有随任何正式版本发出，所以追加是安全的；开发机上已经跑到版本 4 的数据库需要删掉重建。

**Files:**
- Create 或 Modify: `hub/store/migrations/0004_v04.sql`（已存在——计划 5 先执行——就追加到末尾）
- Create: `hub/store/migrate_v4_display_test.go`

**Interfaces:**
- Consumes: `store.Open(ctx context.Context, path string, clk clock.Clock) (*Store, error)`、`(*Store).Reader() *sql.DB`、`(*Store).Close() error`、`clock.NewFake(start time.Time) *clock.Fake`；包内（第 1 期计划 3 的 `hub/store/migrate.go`）`func loadMigrations() ([]migration, error)`，`migration` 有字段 `version int`、`name string`、`sql string`，按版本升序返回。
- Produces: `hub/store/migrations/0004_v04.sql` 中本计划的部分；数据库版本 4 中存在表 `dashboards`、`status_pages`、`status_incidents` 和索引 `status_pages_domain`，结构与 Step 3 的 SQL 完全一致。

- [ ] **Step 1: 写失败的测试**

测试不「倒带」一个最新的数据库（那样在以后加了迁移 5 时会重跑失败），而是只执行迁移 1–3 造出一个版本 3 的库，写入数据，再用 `Open` 升级到最新版本。创建 `hub/store/migrate_v4_display_test.go`：

```go
package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// TestMigration4DisplayUpgradeKeepsData builds a schema-version-3 database
// from migrations 1..3, adds rows, opens it with Open (which applies 4..N)
// and checks that migration 4 creates the display tables without touching
// existing rows.
func TestMigration4DisplayUpgradeKeepsData(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ovp.db")

	ms, err := loadMigrations()
	if err != nil {
		t.Fatalf("load migrations: %v", err)
	}
	if len(ms) < 4 || ms[3].name != "0004_v04.sql" {
		t.Fatalf("migration 4 must be hub/store/migrations/0004_v04.sql (found %d migrations)", len(ms))
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	for _, m := range ms[:3] {
		if _, err := db.ExecContext(ctx, m.sql); err != nil {
			t.Fatalf("apply %s: %v", m.name, err)
		}
	}
	for _, q := range []string{
		`PRAGMA user_version = 3`,
		`INSERT INTO users(id, username, password_hash, role, created_at) VALUES (7, 'keeper', 'x', 'admin', 1)`,
		`INSERT INTO devices(id, name, token_hash, created_at) VALUES (9, 'kept-device', 'h9', 1)`,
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
		t.Fatalf("open (upgrade from version 3): %v", err)
	}
	defer st.Close()

	var version int
	if err := st.Reader().QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		t.Fatalf("user_version: %v", err)
	}
	if version != len(ms) {
		t.Fatalf("user_version = %d, want %d", version, len(ms))
	}
	for _, table := range []string{"dashboards", "status_pages", "status_incidents"} {
		var n int
		if err := st.Reader().QueryRowContext(ctx,
			`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&n); err != nil {
			t.Fatalf("sqlite_master: %v", err)
		}
		if n != 1 {
			t.Errorf("table %s missing after migration 4", table)
		}
	}
	var idx int
	if err := st.Reader().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'status_pages_domain'`).Scan(&idx); err != nil {
		t.Fatalf("sqlite_master: %v", err)
	}
	if idx != 1 {
		t.Errorf("index status_pages_domain missing")
	}

	var username, device string
	if err := st.Reader().QueryRowContext(ctx, `SELECT username FROM users WHERE id = 7`).Scan(&username); err != nil || username != "keeper" {
		t.Errorf("user row lost: %q, %v", username, err)
	}
	if err := st.Reader().QueryRowContext(ctx, `SELECT name FROM devices WHERE id = 9`).Scan(&device); err != nil || device != "kept-device" {
		t.Errorf("device row lost: %q, %v", device, err)
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/store/ -run TestMigration4DisplayUpgradeKeepsData -v`
Expected: FAIL，输出含 `migration 4 must be hub/store/migrations/0004_v04.sql (found 3 migrations)`（如果计划 5 已先执行、文件已存在，则是 `table dashboards missing after migration 4`）。

- [ ] **Step 3: 把本计划的 SQL 写进 `0004_v04.sql`**

`ls hub/store/migrations/`：

- 没有 `0004_v04.sql`：新建它，内容就是下面整块。
- 已有 `0004_v04.sql`（计划 5 先执行，里面是 `users.oidc_subject` 的两条语句）：把下面整块追加到文件末尾，原有内容原样保留。

```sql
-- dashboards and public status pages (phase-2 plan 4). Migration 4 is shared
-- with phase-2 plan 5 (users.oidc_subject); the two parts touch different
-- tables and do not depend on each other's order.
CREATE TABLE dashboards (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  owner_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  shared INTEGER NOT NULL DEFAULT 0,
  layout TEXT NOT NULL,
  created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
);

CREATE TABLE status_pages (
  id INTEGER PRIMARY KEY,
  slug TEXT NOT NULL UNIQUE,
  title TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  domain TEXT NOT NULL DEFAULT '',
  published INTEGER NOT NULL DEFAULT 0,
  items TEXT NOT NULL DEFAULT '[]',
  theme TEXT NOT NULL DEFAULT 'auto',
  created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
);
CREATE UNIQUE INDEX status_pages_domain ON status_pages(domain) WHERE domain <> '';

CREATE TABLE status_incidents (
  id INTEGER PRIMARY KEY,
  page_id INTEGER NOT NULL REFERENCES status_pages(id) ON DELETE CASCADE,
  title TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('investigating','identified','monitoring','resolved')),
  body TEXT NOT NULL,
  created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
);
```

不改任何 Go 文件：`//go:embed migrations/*.sql` 会自动带上新文件。目录里不得出现第二个 `0004_*.sql`，也不得出现 `0005_*.sql`（序号 5 属于第 4 期移动端计划）。

- [ ] **Step 4: 运行，确认通过**

Run: `go test -tags nowebui ./hub/store/ -run TestMigration4DisplayUpgradeKeepsData -v`
Expected: `--- PASS: TestMigration4DisplayUpgradeKeepsData`，末行 `ok  	github.com/tsix2019/omniviewplus/hub/store`。

Run: `go test -tags nowebui ./hub/store/`
Expected: `ok`（已有的迁移测试不受影响；如果有测试断言「最新版本号为 3」，把期望值改为 4）。

- [ ] **Step 5: 提交**

```bash
git add hub/store/migrations/0004_v04.sql hub/store/migrate_v4_display_test.go
git commit -m "feat(store): add migration 4 tables for dashboards and status pages"
```

---

### Task 2: store——看板

**Files:**
- Create: `hub/store/dashboards.go`
- Create: `hub/store/dashboards_test.go`
- Create: `hub/store/display_helpers_test.go`

**Interfaces:**
- Consumes: `store.Open`、`(*Store).Write(ctx, func(tx *sql.Tx) error) error`、`(*Store).Reader() *sql.DB`、`store.ErrNotFound`；任务 1 的 `dashboards` 表。
- Produces:

```go
type Dashboard struct {
	ID        int64
	Name      string
	OwnerID   int64
	OwnerName string // users.username; filled on reads, ignored on writes
	Shared    bool
	Layout    string // validated JSON text
	CreatedAt int64
	UpdatedAt int64
}
func (s *Store) CreateDashboard(ctx context.Context, d *Dashboard, nowMS int64) (int64, error)
func (s *Store) GetDashboard(ctx context.Context, id int64) (*Dashboard, error)            // ErrNotFound
func (s *Store) ListDashboards(ctx context.Context, userID int64, all bool) ([]Dashboard, error) // own + shared; all=true: every dashboard
func (s *Store) UpdateDashboard(ctx context.Context, id int64, name string, shared bool, layout string, nowMS int64) error // ErrNotFound
func (s *Store) DeleteDashboard(ctx context.Context, id int64) error                       // ErrNotFound
func (s *Store) CountDashboardsByOwner(ctx context.Context, ownerID int64) (int, error)

// package-private helpers reused by Task 3 and Task 4
type displayRow interface{ Scan(dest ...any) error }
func flag01(b bool) int
```

测试辅助（`display_helpers_test.go`，任务 3、4 复用）：

```go
func openDisplayStore(t *testing.T) (*Store, *clock.Fake)          // fresh store in t.TempDir(), clock at 2027-03-01T12:00:00Z
func displayExec(t *testing.T, st *Store, query string, args ...any) // one write statement through st.Write
```

- [ ] **Step 1: 写测试辅助和失败的测试**

创建 `hub/store/display_helpers_test.go`：

```go
package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

func openDisplayStore(t *testing.T) (*Store, *clock.Fake) {
	t.Helper()
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	st, err := Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st, clk
}

func displayExec(t *testing.T, st *Store, query string, args ...any) {
	t.Helper()
	ctx := context.Background()
	err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, query, args...)
		return err
	})
	if err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}
```

创建 `hub/store/dashboards_test.go`：

```go
package store

import (
	"context"
	"errors"
	"testing"
)

const emptyLayout = `{"cols":12,"widgets":[]}`

func seedDashboardUsers(t *testing.T, st *Store) {
	t.Helper()
	displayExec(t, st, `INSERT INTO users(id, username, password_hash, role, created_at)
		VALUES (1, 'alice', 'x', 'viewer', 1), (2, 'bob', 'x', 'viewer', 1)`)
}

func TestDashboardCreateGetUpdateDelete(t *testing.T) {
	st, _ := openDisplayStore(t)
	ctx := context.Background()
	seedDashboardUsers(t, st)

	id, err := st.CreateDashboard(ctx, &Dashboard{Name: "Main", OwnerID: 1, Layout: emptyLayout}, 1000)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := st.GetDashboard(ctx, id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Name != "Main" || got.OwnerID != 1 || got.OwnerName != "alice" || got.Shared ||
		got.Layout != emptyLayout || got.CreatedAt != 1000 || got.UpdatedAt != 1000 {
		t.Fatalf("unexpected dashboard: %+v", got)
	}

	if err := st.UpdateDashboard(ctx, id, "Renamed", true, `{"cols":6,"widgets":[]}`, 2000); err != nil {
		t.Fatalf("update: %v", err)
	}
	got, _ = st.GetDashboard(ctx, id)
	if got.Name != "Renamed" || !got.Shared || got.Layout != `{"cols":6,"widgets":[]}` ||
		got.CreatedAt != 1000 || got.UpdatedAt != 2000 {
		t.Fatalf("unexpected dashboard after update: %+v", got)
	}

	if err := st.DeleteDashboard(ctx, id); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := st.GetDashboard(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get after delete: err = %v, want ErrNotFound", err)
	}
	if err := st.UpdateDashboard(ctx, id, "x", false, emptyLayout, 3000); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update missing: err = %v, want ErrNotFound", err)
	}
	if err := st.DeleteDashboard(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete missing: err = %v, want ErrNotFound", err)
	}
}

func TestDashboardListVisibility(t *testing.T) {
	st, _ := openDisplayStore(t)
	ctx := context.Background()
	seedDashboardUsers(t, st)

	mustCreate := func(name string, owner int64, shared bool) {
		t.Helper()
		if _, err := st.CreateDashboard(ctx, &Dashboard{Name: name, OwnerID: owner, Shared: shared, Layout: emptyLayout}, 1); err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
	}
	mustCreate("alice-private", 1, false)
	mustCreate("alice-shared", 1, true)
	mustCreate("bob-private", 2, false)

	names := func(ds []Dashboard) []string {
		out := make([]string, len(ds))
		for i, d := range ds {
			out[i] = d.Name
		}
		return out
	}
	cases := []struct {
		name   string
		userID int64
		all    bool
		want   []string
	}{
		{"owner sees own and shared", 1, false, []string{"alice-private", "alice-shared"}},
		{"other user sees own and shared", 2, false, []string{"alice-shared", "bob-private"}},
		{"all returns everything", 2, true, []string{"alice-private", "alice-shared", "bob-private"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := st.ListDashboards(ctx, tc.userID, tc.all)
			if err != nil {
				t.Fatalf("list: %v", err)
			}
			g := names(got)
			if len(g) != len(tc.want) {
				t.Fatalf("got %v, want %v", g, tc.want)
			}
			for i := range g {
				if g[i] != tc.want[i] {
					t.Fatalf("got %v, want %v", g, tc.want)
				}
			}
		})
	}

	n, err := st.CountDashboardsByOwner(ctx, 1)
	if err != nil || n != 2 {
		t.Fatalf("count = %d, %v; want 2", n, err)
	}
}

func TestDashboardDeletedWithOwner(t *testing.T) {
	st, _ := openDisplayStore(t)
	ctx := context.Background()
	seedDashboardUsers(t, st)
	id, err := st.CreateDashboard(ctx, &Dashboard{Name: "Main", OwnerID: 1, Layout: emptyLayout}, 1)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	displayExec(t, st, `DELETE FROM users WHERE id = 1`)
	if _, err := st.GetDashboard(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/store/ -run TestDashboard -v`
Expected: 编译失败，含 `undefined: Dashboard` 和 `st.CreateDashboard undefined`。

- [ ] **Step 3: 实现**

创建 `hub/store/dashboards.go`：

```go
package store

import (
	"context"
	"database/sql"
	"errors"
)

// Dashboard is one row of the dashboards table. Layout is opaque JSON
// text here; hub/dashboard validates it before it is stored.
type Dashboard struct {
	ID        int64
	Name      string
	OwnerID   int64
	OwnerName string // users.username; filled on reads, ignored on writes
	Shared    bool
	Layout    string
	CreatedAt int64
	UpdatedAt int64
}

// displayRow is satisfied by *sql.Row and *sql.Rows.
type displayRow interface{ Scan(dest ...any) error }

func flag01(b bool) int {
	if b {
		return 1
	}
	return 0
}

const dashboardSelect = `SELECT d.id, d.name, d.owner_id, u.username, d.shared, d.layout, d.created_at, d.updated_at
FROM dashboards d JOIN users u ON u.id = d.owner_id`

func scanDashboard(r displayRow) (Dashboard, error) {
	var d Dashboard
	var shared int
	err := r.Scan(&d.ID, &d.Name, &d.OwnerID, &d.OwnerName, &shared, &d.Layout, &d.CreatedAt, &d.UpdatedAt)
	d.Shared = shared != 0
	return d, err
}

func (s *Store) CreateDashboard(ctx context.Context, d *Dashboard, nowMS int64) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO dashboards(name, owner_id, shared, layout, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			d.Name, d.OwnerID, flag01(d.Shared), d.Layout, nowMS, nowMS)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

func (s *Store) GetDashboard(ctx context.Context, id int64) (*Dashboard, error) {
	d, err := scanDashboard(s.Reader().QueryRowContext(ctx, dashboardSelect+` WHERE d.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// ListDashboards returns the dashboards userID owns plus every shared
// one, ordered by name. With all=true it returns every dashboard.
func (s *Store) ListDashboards(ctx context.Context, userID int64, all bool) ([]Dashboard, error) {
	rows, err := s.Reader().QueryContext(ctx,
		dashboardSelect+` WHERE (? = 1 OR d.owner_id = ? OR d.shared = 1) ORDER BY d.name COLLATE NOCASE, d.id`,
		flag01(all), userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Dashboard{}
	for rows.Next() {
		d, err := scanDashboard(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) UpdateDashboard(ctx context.Context, id int64, name string, shared bool, layout string, nowMS int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`UPDATE dashboards SET name = ?, shared = ?, layout = ?, updated_at = ? WHERE id = ?`,
			name, flag01(shared), layout, nowMS, id)
		if err != nil {
			return err
		}
		return affectedOrNotFound(res)
	})
}

func (s *Store) DeleteDashboard(ctx context.Context, id int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM dashboards WHERE id = ?`, id)
		if err != nil {
			return err
		}
		return affectedOrNotFound(res)
	})
}

func (s *Store) CountDashboardsByOwner(ctx context.Context, ownerID int64) (int, error) {
	var n int
	err := s.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM dashboards WHERE owner_id = ?`, ownerID).Scan(&n)
	return n, err
}

// affectedOrNotFound maps "no row changed" to ErrNotFound.
func affectedOrNotFound(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
```

如果 `hub/store` 里已经有与 `affectedOrNotFound` 同功能的函数，用已有的并删掉这里的定义。

- [ ] **Step 4: 运行，确认通过**

Run: `go test -tags nowebui ./hub/store/ -run TestDashboard -v`
Expected: `TestDashboardCreateGetUpdateDelete`、`TestDashboardListVisibility`（3 个子测试）、`TestDashboardDeletedWithOwner` 全部 PASS。

- [ ] **Step 5: 提交**

```bash
git add hub/store/dashboards.go hub/store/dashboards_test.go hub/store/display_helpers_test.go
git commit -m "feat(store): add dashboard accessors"
```

---

### Task 3: store——状态页与事件公告

**Files:**
- Create: `hub/store/statuspages.go`
- Create: `hub/store/statuspages_test.go`

**Interfaces:**
- Consumes: `(*Store).Write`、`(*Store).Reader`、`store.ErrNotFound`；任务 2 的包内辅助 `type displayRow interface{ Scan(dest ...any) error }`、`func flag01(b bool) int`、`func affectedOrNotFound(res sql.Result) error`；任务 2 的测试辅助 `openDisplayStore(t) (*Store, *clock.Fake)`、`displayExec(t, st, query, args...)`；任务 1 的 `status_pages`、`status_incidents` 表。
- Produces:

```go
var ErrStatusSlugTaken = errors.New("store: status page slug already in use")
var ErrStatusDomainTaken = errors.New("store: status page domain already in use")

type StatusPage struct {
	ID          int64
	Slug        string
	Title       string
	Description string
	Domain      string // "" when no custom domain is bound
	Published   bool
	Items       string // JSON array text
	Theme       string
	CreatedAt   int64
	UpdatedAt   int64
}
type StatusIncident struct {
	ID        int64
	PageID    int64
	Title     string
	Status    string
	Body      string
	CreatedAt int64
	UpdatedAt int64
}
type StatusDomain struct {
	Domain    string
	Slug      string
	Published bool
}

func (s *Store) CreateStatusPage(ctx context.Context, p *StatusPage, nowMS int64) (int64, error) // ErrStatusSlugTaken, ErrStatusDomainTaken
func (s *Store) UpdateStatusPage(ctx context.Context, p *StatusPage, nowMS int64) error          // by p.ID; ErrNotFound, ErrStatusSlugTaken, ErrStatusDomainTaken
func (s *Store) DeleteStatusPage(ctx context.Context, id int64) error                            // ErrNotFound
func (s *Store) GetStatusPage(ctx context.Context, id int64) (*StatusPage, error)                // ErrNotFound
func (s *Store) StatusPageBySlug(ctx context.Context, slug string) (*StatusPage, error)          // ErrNotFound
func (s *Store) ListStatusPages(ctx context.Context) ([]StatusPage, error)                       // ordered by id
func (s *Store) CountStatusPages(ctx context.Context) (int, error)
func (s *Store) ListStatusDomains(ctx context.Context) ([]StatusDomain, error)                   // pages with domain <> ''

func (s *Store) CreateStatusIncident(ctx context.Context, in *StatusIncident, nowMS int64) (int64, error) // ErrNotFound when the page is missing
func (s *Store) UpdateStatusIncident(ctx context.Context, in *StatusIncident, nowMS int64) error          // by in.ID; updates title, status, body; ErrNotFound
func (s *Store) DeleteStatusIncident(ctx context.Context, id int64) error                                 // ErrNotFound
func (s *Store) GetStatusIncident(ctx context.Context, id int64) (*StatusIncident, error)                 // ErrNotFound
// ListStatusIncidents returns newest first (id DESC); beforeID = 0 starts from the newest.
func (s *Store) ListStatusIncidents(ctx context.Context, pageID, beforeID int64, limit int) ([]StatusIncident, error)
```

- [ ] **Step 1: 写失败的测试**

创建 `hub/store/statuspages_test.go`：

```go
package store

import (
	"context"
	"errors"
	"testing"
)

func TestStatusPageCRUD(t *testing.T) {
	st, _ := openDisplayStore(t)
	ctx := context.Background()

	p := &StatusPage{Slug: "main", Title: "Main", Description: "d", Domain: "status.example.test",
		Published: true, Items: `[{"type":"heading","id":0,"name":"Core"}]`, Theme: "dark"}
	id, err := st.CreateStatusPage(ctx, p, 1000)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := st.GetStatusPage(ctx, id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	want := StatusPage{ID: id, Slug: "main", Title: "Main", Description: "d", Domain: "status.example.test",
		Published: true, Items: `[{"type":"heading","id":0,"name":"Core"}]`, Theme: "dark", CreatedAt: 1000, UpdatedAt: 1000}
	if *got != want {
		t.Fatalf("got %+v, want %+v", *got, want)
	}
	bySlug, err := st.StatusPageBySlug(ctx, "main")
	if err != nil || bySlug.ID != id {
		t.Fatalf("by slug: %+v, %v", bySlug, err)
	}

	got.Title, got.Published, got.Domain = "Renamed", false, ""
	if err := st.UpdateStatusPage(ctx, got, 2000); err != nil {
		t.Fatalf("update: %v", err)
	}
	got, _ = st.GetStatusPage(ctx, id)
	if got.Title != "Renamed" || got.Published || got.Domain != "" || got.CreatedAt != 1000 || got.UpdatedAt != 2000 {
		t.Fatalf("after update: %+v", *got)
	}

	if err := st.DeleteStatusPage(ctx, id); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := st.GetStatusPage(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get after delete: %v", err)
	}
	if _, err := st.StatusPageBySlug(ctx, "main"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("by slug after delete: %v", err)
	}
	if err := st.DeleteStatusPage(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete missing: %v", err)
	}
	if err := st.UpdateStatusPage(ctx, got, 3000); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update missing: %v", err)
	}
}

func TestStatusPageConflicts(t *testing.T) {
	st, _ := openDisplayStore(t)
	ctx := context.Background()

	a, err := st.CreateStatusPage(ctx, &StatusPage{Slug: "a", Title: "A", Domain: "a.example.test", Items: "[]", Theme: "auto"}, 1)
	if err != nil {
		t.Fatalf("create a: %v", err)
	}
	// Two pages without a domain do not conflict with each other.
	if _, err := st.CreateStatusPage(ctx, &StatusPage{Slug: "b", Title: "B", Items: "[]", Theme: "auto"}, 1); err != nil {
		t.Fatalf("create b: %v", err)
	}
	c, err := st.CreateStatusPage(ctx, &StatusPage{Slug: "c", Title: "C", Items: "[]", Theme: "auto"}, 1)
	if err != nil {
		t.Fatalf("create c: %v", err)
	}

	if _, err := st.CreateStatusPage(ctx, &StatusPage{Slug: "a", Title: "X", Items: "[]", Theme: "auto"}, 1); !errors.Is(err, ErrStatusSlugTaken) {
		t.Fatalf("duplicate slug: err = %v", err)
	}
	if _, err := st.CreateStatusPage(ctx, &StatusPage{Slug: "d", Title: "X", Domain: "a.example.test", Items: "[]", Theme: "auto"}, 1); !errors.Is(err, ErrStatusDomainTaken) {
		t.Fatalf("duplicate domain: err = %v", err)
	}
	pc, _ := st.GetStatusPage(ctx, c)
	pc.Slug = "a"
	if err := st.UpdateStatusPage(ctx, pc, 2); !errors.Is(err, ErrStatusSlugTaken) {
		t.Fatalf("update to taken slug: err = %v", err)
	}
	pc.Slug, pc.Domain = "c", "a.example.test"
	if err := st.UpdateStatusPage(ctx, pc, 2); !errors.Is(err, ErrStatusDomainTaken) {
		t.Fatalf("update to taken domain: err = %v", err)
	}
	// Saving a page with its own slug and domain is not a conflict.
	pa, _ := st.GetStatusPage(ctx, a)
	if err := st.UpdateStatusPage(ctx, pa, 2); err != nil {
		t.Fatalf("update a unchanged: %v", err)
	}

	pages, err := st.ListStatusPages(ctx)
	if err != nil || len(pages) != 3 || pages[0].Slug != "a" || pages[2].Slug != "c" {
		t.Fatalf("list: %+v, %v", pages, err)
	}
	n, err := st.CountStatusPages(ctx)
	if err != nil || n != 3 {
		t.Fatalf("count = %d, %v", n, err)
	}
	doms, err := st.ListStatusDomains(ctx)
	if err != nil || len(doms) != 1 || doms[0] != (StatusDomain{Domain: "a.example.test", Slug: "a", Published: false}) {
		t.Fatalf("domains: %+v, %v", doms, err)
	}
}

func TestStatusIncidents(t *testing.T) {
	st, _ := openDisplayStore(t)
	ctx := context.Background()
	pageID, err := st.CreateStatusPage(ctx, &StatusPage{Slug: "a", Title: "A", Items: "[]", Theme: "auto"}, 1)
	if err != nil {
		t.Fatalf("create page: %v", err)
	}

	if _, err := st.CreateStatusIncident(ctx, &StatusIncident{PageID: 999, Title: "x", Status: "resolved", Body: ""}, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("incident on missing page: err = %v", err)
	}

	var ids []int64
	for i, title := range []string{"first", "second", "third"} {
		id, err := st.CreateStatusIncident(ctx, &StatusIncident{PageID: pageID, Title: title, Status: "investigating", Body: "b"}, int64(100+i))
		if err != nil {
			t.Fatalf("create incident: %v", err)
		}
		ids = append(ids, id)
	}

	list, err := st.ListStatusIncidents(ctx, pageID, 0, 2)
	if err != nil || len(list) != 2 || list[0].Title != "third" || list[1].Title != "second" {
		t.Fatalf("first page: %+v, %v", list, err)
	}
	list, err = st.ListStatusIncidents(ctx, pageID, list[1].ID, 2)
	if err != nil || len(list) != 1 || list[0].Title != "first" {
		t.Fatalf("second page: %+v, %v", list, err)
	}

	in, err := st.GetStatusIncident(ctx, ids[0])
	if err != nil || in.PageID != pageID || in.CreatedAt != 100 {
		t.Fatalf("get: %+v, %v", in, err)
	}
	in.Title, in.Status, in.Body = "first (edited)", "resolved", "done"
	if err := st.UpdateStatusIncident(ctx, in, 500); err != nil {
		t.Fatalf("update: %v", err)
	}
	in, _ = st.GetStatusIncident(ctx, ids[0])
	if in.Title != "first (edited)" || in.Status != "resolved" || in.Body != "done" || in.CreatedAt != 100 || in.UpdatedAt != 500 {
		t.Fatalf("after update: %+v", *in)
	}

	if err := st.DeleteStatusIncident(ctx, ids[1]); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := st.DeleteStatusIncident(ctx, ids[1]); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete missing: %v", err)
	}

	// Deleting the page removes its incidents.
	if err := st.DeleteStatusPage(ctx, pageID); err != nil {
		t.Fatalf("delete page: %v", err)
	}
	if _, err := st.GetStatusIncident(ctx, ids[0]); !errors.Is(err, ErrNotFound) {
		t.Fatalf("incident survived page delete: %v", err)
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/store/ -run TestStatus -v`
Expected: 编译失败，含 `undefined: StatusPage`。

- [ ] **Step 3: 实现**

创建 `hub/store/statuspages.go`：

```go
package store

import (
	"context"
	"database/sql"
	"errors"
)

var (
	ErrStatusSlugTaken   = errors.New("store: status page slug already in use")
	ErrStatusDomainTaken = errors.New("store: status page domain already in use")
)

// StatusPage is one row of status_pages. Items is JSON text validated by
// hub/statuspage.
type StatusPage struct {
	ID          int64
	Slug        string
	Title       string
	Description string
	Domain      string
	Published   bool
	Items       string
	Theme       string
	CreatedAt   int64
	UpdatedAt   int64
}

type StatusIncident struct {
	ID        int64
	PageID    int64
	Title     string
	Status    string
	Body      string
	CreatedAt int64
	UpdatedAt int64
}

// StatusDomain maps a bound custom domain to its page.
type StatusDomain struct {
	Domain    string
	Slug      string
	Published bool
}

const statusPageSelect = `SELECT id, slug, title, description, domain, published, items, theme, created_at, updated_at FROM status_pages`

func scanStatusPage(r displayRow) (StatusPage, error) {
	var p StatusPage
	var published int
	err := r.Scan(&p.ID, &p.Slug, &p.Title, &p.Description, &p.Domain, &published, &p.Items, &p.Theme, &p.CreatedAt, &p.UpdatedAt)
	p.Published = published != 0
	return p, err
}

// statusPageConflict reports a slug or domain already used by a page
// other than selfID. It runs inside the single writer, so the check and
// the following write cannot interleave with another write.
func statusPageConflict(ctx context.Context, tx *sql.Tx, slug, domain string, selfID int64) error {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM status_pages WHERE slug = ? AND id <> ?`, slug, selfID).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrStatusSlugTaken
	}
	if domain == "" {
		return nil
	}
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM status_pages WHERE domain = ? AND id <> ?`, domain, selfID).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrStatusDomainTaken
	}
	return nil
}

func (s *Store) CreateStatusPage(ctx context.Context, p *StatusPage, nowMS int64) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		if err := statusPageConflict(ctx, tx, p.Slug, p.Domain, 0); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx,
			`INSERT INTO status_pages(slug, title, description, domain, published, items, theme, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			p.Slug, p.Title, p.Description, p.Domain, flag01(p.Published), p.Items, p.Theme, nowMS, nowMS)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

func (s *Store) UpdateStatusPage(ctx context.Context, p *StatusPage, nowMS int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		if err := statusPageConflict(ctx, tx, p.Slug, p.Domain, p.ID); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx,
			`UPDATE status_pages SET slug = ?, title = ?, description = ?, domain = ?, published = ?, items = ?, theme = ?, updated_at = ?
			 WHERE id = ?`,
			p.Slug, p.Title, p.Description, p.Domain, flag01(p.Published), p.Items, p.Theme, nowMS, p.ID)
		if err != nil {
			return err
		}
		return affectedOrNotFound(res)
	})
}

func (s *Store) DeleteStatusPage(ctx context.Context, id int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM status_pages WHERE id = ?`, id)
		if err != nil {
			return err
		}
		return affectedOrNotFound(res)
	})
}

func (s *Store) statusPageWhere(ctx context.Context, where string, arg any) (*StatusPage, error) {
	p, err := scanStatusPage(s.Reader().QueryRowContext(ctx, statusPageSelect+` WHERE `+where, arg))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Store) GetStatusPage(ctx context.Context, id int64) (*StatusPage, error) {
	return s.statusPageWhere(ctx, `id = ?`, id)
}

func (s *Store) StatusPageBySlug(ctx context.Context, slug string) (*StatusPage, error) {
	return s.statusPageWhere(ctx, `slug = ?`, slug)
}

func (s *Store) ListStatusPages(ctx context.Context) ([]StatusPage, error) {
	rows, err := s.Reader().QueryContext(ctx, statusPageSelect+` ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StatusPage{}
	for rows.Next() {
		p, err := scanStatusPage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) CountStatusPages(ctx context.Context) (int, error) {
	var n int
	err := s.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM status_pages`).Scan(&n)
	return n, err
}

func (s *Store) ListStatusDomains(ctx context.Context) ([]StatusDomain, error) {
	rows, err := s.Reader().QueryContext(ctx, `SELECT domain, slug, published FROM status_pages WHERE domain <> '' ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StatusDomain{}
	for rows.Next() {
		var d StatusDomain
		var published int
		if err := rows.Scan(&d.Domain, &d.Slug, &published); err != nil {
			return nil, err
		}
		d.Published = published != 0
		out = append(out, d)
	}
	return out, rows.Err()
}

const statusIncidentSelect = `SELECT id, page_id, title, status, body, created_at, updated_at FROM status_incidents`

func scanStatusIncident(r displayRow) (StatusIncident, error) {
	var in StatusIncident
	err := r.Scan(&in.ID, &in.PageID, &in.Title, &in.Status, &in.Body, &in.CreatedAt, &in.UpdatedAt)
	return in, err
}

func (s *Store) CreateStatusIncident(ctx context.Context, in *StatusIncident, nowMS int64) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM status_pages WHERE id = ?`, in.PageID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		res, err := tx.ExecContext(ctx,
			`INSERT INTO status_incidents(page_id, title, status, body, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			in.PageID, in.Title, in.Status, in.Body, nowMS, nowMS)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

func (s *Store) UpdateStatusIncident(ctx context.Context, in *StatusIncident, nowMS int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`UPDATE status_incidents SET title = ?, status = ?, body = ?, updated_at = ? WHERE id = ?`,
			in.Title, in.Status, in.Body, nowMS, in.ID)
		if err != nil {
			return err
		}
		return affectedOrNotFound(res)
	})
}

func (s *Store) DeleteStatusIncident(ctx context.Context, id int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM status_incidents WHERE id = ?`, id)
		if err != nil {
			return err
		}
		return affectedOrNotFound(res)
	})
}

func (s *Store) GetStatusIncident(ctx context.Context, id int64) (*StatusIncident, error) {
	in, err := scanStatusIncident(s.Reader().QueryRowContext(ctx, statusIncidentSelect+` WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &in, nil
}

// ListStatusIncidents returns a page's incidents newest first. beforeID
// is the id of the last incident already seen; 0 starts from the newest.
func (s *Store) ListStatusIncidents(ctx context.Context, pageID, beforeID int64, limit int) ([]StatusIncident, error) {
	rows, err := s.Reader().QueryContext(ctx,
		statusIncidentSelect+` WHERE page_id = ? AND (? = 0 OR id < ?) ORDER BY id DESC LIMIT ?`,
		pageID, beforeID, beforeID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StatusIncident{}
	for rows.Next() {
		in, err := scanStatusIncident(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, rows.Err()
}
```

- [ ] **Step 4: 运行，确认通过**

Run: `go test -tags nowebui ./hub/store/ -run TestStatus -v`
Expected: `TestStatusPageCRUD`、`TestStatusPageConflicts`、`TestStatusIncidents` 全部 PASS。

- [ ] **Step 5: 提交**

```bash
git add hub/store/statuspages.go hub/store/statuspages_test.go
git commit -m "feat(store): add status page and incident accessors"
```

---

### Task 4: store——需要关注与可用率的只读查询

这些查询直接按规格定义的列写 SQL，返回只含所需字段的小结构体。状态页用到的两个状态结构体**故意不含**主机名、IP、探测目标——信息最小化从查询这一层开始。

**Files:**
- Create: `hub/store/display_queries.go`
- Create: `hub/store/display_queries_test.go`

**Interfaces:**
- Consumes: `(*Store).Reader() *sql.DB`、`store.ErrNotFound`；任务 2 的测试辅助 `openDisplayStore(t) (*Store, *clock.Fake)`、`displayExec(t, st, query, args...)`；表 `probes`（含迁移 3 的 `last_value REAL`、可空的 `device_id`）、`alerts`（`key`、`resolved_at`、`acked_at`）、`probe_results_1h`（`probe_id, ts, ok_count, total`）、`devices`（`last_seen`、`created_at`）；告警去重键 `offline:dev:<device_id>` 与 `probe:<probe_id>`。
- Produces:

```go
// ExpiryProbe is an enabled tls/domain probe with a known days-left value.
type ExpiryProbe struct {
	ID       int64
	DeviceID int64 // 0 for hub-run probes
	Name     string
	Kind     string // "tls" | "domain"
	DaysLeft float64
}
func (s *Store) ListExpiryProbes(ctx context.Context) ([]ExpiryProbe, error)

// OpenAlert is a firing alert nobody has acknowledged.
type OpenAlert struct {
	ID       int64
	DeviceID int64 // 0 when the alert has no device
	Severity string
	Title    string
	Detail   string
	Value    *float64
	FiredAt  int64
}
func (s *Store) ListUnackedFiringAlerts(ctx context.Context) ([]OpenAlert, error) // newest first, at most 200

// DownInterval is one offline period. To == 0 means still offline.
type DownInterval struct{ From, To int64 }
// OfflineIntervals returns the device's offline alert periods that overlap [fromMS, toMS), ordered by From.
func (s *Store) OfflineIntervals(ctx context.Context, deviceID, fromMS, toMS int64) ([]DownInterval, error)

type ProbeHour struct{ TS, OK, Total int64 }
// ProbeHourly returns probe_results_1h rows with fromMS <= ts < toMS, ordered by ts.
func (s *Store) ProbeHourly(ctx context.Context, probeID, fromMS, toMS int64) ([]ProbeHour, error)

type StatusDeviceState struct {
	ID            int64
	LastSeen      int64
	CreatedAt     int64
	OfflineFiring bool // an unresolved offline alert exists
}
func (s *Store) StatusDeviceState(ctx context.Context, deviceID int64) (*StatusDeviceState, error) // ErrNotFound

type StatusProbeState struct {
	ID          int64
	CreatedAt   int64
	Enabled     bool
	LastOK      *bool // nil: never checked
	AlertFiring bool  // an unresolved probe alert exists
}
func (s *Store) StatusProbeState(ctx context.Context, probeID int64) (*StatusProbeState, error) // ErrNotFound
```

- [ ] **Step 1: 写失败的测试**

创建 `hub/store/display_queries_test.go`：

```go
package store

import (
	"context"
	"errors"
	"testing"
)

func seedDisplayDevice(t *testing.T, st *Store) {
	t.Helper()
	displayExec(t, st, `INSERT INTO devices(id, name, token_hash, last_seen, created_at) VALUES (5, 'edge-1', 'h5', 9000, 100)`)
}

func TestListExpiryProbes(t *testing.T) {
	st, _ := openDisplayStore(t)
	seedDisplayDevice(t, st)
	displayExec(t, st, `INSERT INTO probes(id, device_id, name, kind, target, runner, enabled, last_value, created_at) VALUES
		(1, 5,    'api cert',     'tls',    'api.example.test:443', 'agent', 1, 12.5, 1),
		(2, NULL, 'example.test', 'domain', 'example.test',         'hub',   1, 200,  1),
		(3, 5,    'disabled',     'tls',    'x.example.test:443',   'agent', 0, 3,    1),
		(4, 5,    'never ran',    'tls',    'y.example.test:443',   'agent', 1, NULL, 1),
		(5, 5,    'http',         'http',   'https://example.test', 'agent', 1, 1,    1)`)

	got, err := st.ListExpiryProbes(context.Background())
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	want := []ExpiryProbe{
		{ID: 1, DeviceID: 5, Name: "api cert", Kind: "tls", DaysLeft: 12.5},
		{ID: 2, DeviceID: 0, Name: "example.test", Kind: "domain", DaysLeft: 200},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("[%d] got %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestListUnackedFiringAlerts(t *testing.T) {
	st, _ := openDisplayStore(t)
	seedDisplayDevice(t, st)
	displayExec(t, st, `INSERT INTO alerts(id, rule_id, device_id, key, kind, severity, title, detail, value, fired_at, resolved_at, acked_by, acked_at) VALUES
		(1, 1, 5, 'rule:1:dev:5:',  'metric',  'warning',  'CPU high',  'cpu.usage 95', 95,   1000, NULL, '',      NULL),
		(2, 2, 5, 'rule:2:dev:5:',  'metric',  'critical', 'Mem high',  'acked',        91,   2000, NULL, 'alice', 2500),
		(3, 3, 5, 'rule:3:dev:5:/', 'metric',  'warning',  'Disk full', 'resolved',     92,   3000, 3500, '',      NULL),
		(4, NULL, 5, 'offline:dev:5', 'offline', 'critical', 'Offline', 'no reports',   NULL, 4000, NULL, '',      NULL)`)

	got, err := st.ListUnackedFiringAlerts(context.Background())
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got) != 2 || got[0].ID != 4 || got[1].ID != 1 {
		t.Fatalf("got %+v, want alerts 4 then 1", got)
	}
	if got[0].Value != nil || got[0].Severity != "critical" || got[0].DeviceID != 5 || got[0].FiredAt != 4000 {
		t.Errorf("alert 4: %+v", got[0])
	}
	if got[1].Value == nil || *got[1].Value != 95 || got[1].Title != "CPU high" || got[1].Detail != "cpu.usage 95" {
		t.Errorf("alert 1: %+v", got[1])
	}
}

func TestOfflineIntervals(t *testing.T) {
	st, _ := openDisplayStore(t)
	seedDisplayDevice(t, st)
	displayExec(t, st, `INSERT INTO devices(id, name, token_hash, created_at) VALUES (6, 'other', 'h6', 100)`)
	displayExec(t, st, `INSERT INTO alerts(rule_id, device_id, key, kind, severity, title, detail, fired_at, resolved_at) VALUES
		(NULL, 5, 'offline:dev:5', 'offline', 'critical', 't', 'd', 100,  200),
		(NULL, 5, 'offline:dev:5', 'offline', 'critical', 't', 'd', 1000, 2000),
		(NULL, 5, 'offline:dev:5', 'offline', 'critical', 't', 'd', 5000, NULL),
		(NULL, 6, 'offline:dev:6', 'offline', 'critical', 't', 'd', 1100, 1200),
		(1,    5, 'rule:1:dev:5:', 'metric',  'warning',  't', 'd', 1100, 1200)`)

	cases := []struct {
		name     string
		from, to int64
		want     []DownInterval
	}{
		{"window covers resolved and ongoing", 500, 6000, []DownInterval{{1000, 2000}, {5000, 0}}},
		{"window before ongoing", 500, 3000, []DownInterval{{1000, 2000}}},
		{"partial overlap is returned unclipped", 1500, 1600, []DownInterval{{1000, 2000}}},
		{"interval ending exactly at window start is excluded", 2000, 3000, []DownInterval{}},
		{"interval starting exactly at window end is excluded", 300, 1000, []DownInterval{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := st.OfflineIntervals(context.Background(), 5, tc.from, tc.to)
			if err != nil {
				t.Fatalf("query: %v", err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Fatalf("got %+v, want %+v", got, tc.want)
				}
			}
		})
	}
}

func TestProbeHourly(t *testing.T) {
	st, _ := openDisplayStore(t)
	displayExec(t, st, `INSERT INTO probe_results_1h(probe_id, ts, ok_count, total, avg_latency_ms) VALUES
		(1, 3600000, 60, 60, 10), (1, 7200000, 30, 60, 10), (1, 10800000, 0, 60, 10), (2, 7200000, 1, 1, 10)`)
	got, err := st.ProbeHourly(context.Background(), 1, 3600000, 10800000)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	want := []ProbeHour{{3600000, 60, 60}, {7200000, 30, 60}}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestStatusDeviceState(t *testing.T) {
	st, _ := openDisplayStore(t)
	ctx := context.Background()
	seedDisplayDevice(t, st)

	got, err := st.StatusDeviceState(ctx, 5)
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if *got != (StatusDeviceState{ID: 5, LastSeen: 9000, CreatedAt: 100, OfflineFiring: false}) {
		t.Fatalf("got %+v", *got)
	}

	displayExec(t, st, `INSERT INTO alerts(rule_id, device_id, key, kind, severity, title, detail, fired_at) VALUES
		(NULL, 5, 'offline:dev:5', 'offline', 'critical', 't', 'd', 9500)`)
	got, _ = st.StatusDeviceState(ctx, 5)
	if !got.OfflineFiring {
		t.Fatalf("OfflineFiring = false with an unresolved offline alert")
	}

	if _, err := st.StatusDeviceState(ctx, 404); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing device: err = %v", err)
	}
}

func TestStatusProbeState(t *testing.T) {
	st, _ := openDisplayStore(t)
	ctx := context.Background()
	seedDisplayDevice(t, st)
	displayExec(t, st, `INSERT INTO probes(id, device_id, name, kind, target, enabled, last_ok, created_at) VALUES
		(1, 5, 'never', 'http', 'https://a.example.test', 1, NULL, 10),
		(2, 5, 'ok',    'http', 'https://b.example.test', 1, 1,    20),
		(3, 5, 'bad',   'http', 'https://c.example.test', 0, 0,    30)`)
	displayExec(t, st, `INSERT INTO alerts(rule_id, device_id, key, kind, severity, title, detail, fired_at) VALUES
		(NULL, 5, 'probe:3', 'probe', 'warning', 't', 'd', 100)`)

	p1, err := st.StatusProbeState(ctx, 1)
	if err != nil || p1.LastOK != nil || !p1.Enabled || p1.AlertFiring || p1.CreatedAt != 10 {
		t.Fatalf("probe 1: %+v, %v", p1, err)
	}
	p2, err := st.StatusProbeState(ctx, 2)
	if err != nil || p2.LastOK == nil || !*p2.LastOK || p2.AlertFiring {
		t.Fatalf("probe 2: %+v, %v", p2, err)
	}
	p3, err := st.StatusProbeState(ctx, 3)
	if err != nil || p3.LastOK == nil || *p3.LastOK || p3.Enabled || !p3.AlertFiring {
		t.Fatalf("probe 3: %+v, %v", p3, err)
	}
	if _, err := st.StatusProbeState(ctx, 404); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing probe: err = %v", err)
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/store/ -run "TestListExpiryProbes|TestListUnackedFiringAlerts|TestOfflineIntervals|TestProbeHourly|TestStatusDeviceState|TestStatusProbeState" -v`
Expected: 编译失败，含 `undefined: ExpiryProbe`。

- [ ] **Step 3: 实现**

创建 `hub/store/display_queries.go`：

```go
package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
)

// ExpiryProbe is an enabled tls/domain probe with a known days-left value.
type ExpiryProbe struct {
	ID       int64
	DeviceID int64 // 0 for hub-run probes
	Name     string
	Kind     string
	DaysLeft float64
}

func (s *Store) ListExpiryProbes(ctx context.Context) ([]ExpiryProbe, error) {
	rows, err := s.Reader().QueryContext(ctx,
		`SELECT id, COALESCE(device_id, 0), name, kind, last_value FROM probes
		 WHERE kind IN ('tls', 'domain') AND enabled = 1 AND last_value IS NOT NULL ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ExpiryProbe{}
	for rows.Next() {
		var p ExpiryProbe
		if err := rows.Scan(&p.ID, &p.DeviceID, &p.Name, &p.Kind, &p.DaysLeft); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// OpenAlert is a firing alert nobody has acknowledged.
type OpenAlert struct {
	ID       int64
	DeviceID int64 // 0 when the alert has no device
	Severity string
	Title    string
	Detail   string
	Value    *float64
	FiredAt  int64
}

func (s *Store) ListUnackedFiringAlerts(ctx context.Context) ([]OpenAlert, error) {
	rows, err := s.Reader().QueryContext(ctx,
		`SELECT id, COALESCE(device_id, 0), severity, title, detail, value, fired_at FROM alerts
		 WHERE resolved_at IS NULL AND acked_at IS NULL ORDER BY fired_at DESC, id DESC LIMIT 200`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OpenAlert{}
	for rows.Next() {
		var a OpenAlert
		var value sql.NullFloat64
		if err := rows.Scan(&a.ID, &a.DeviceID, &a.Severity, &a.Title, &a.Detail, &value, &a.FiredAt); err != nil {
			return nil, err
		}
		if value.Valid {
			v := value.Float64
			a.Value = &v
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// DownInterval is one offline period. To == 0 means still offline.
type DownInterval struct{ From, To int64 }

// OfflineIntervals returns the device's offline alert periods that
// overlap [fromMS, toMS), ordered by start. Periods are not clipped.
func (s *Store) OfflineIntervals(ctx context.Context, deviceID, fromMS, toMS int64) ([]DownInterval, error) {
	key := "offline:dev:" + strconv.FormatInt(deviceID, 10)
	rows, err := s.Reader().QueryContext(ctx,
		`SELECT fired_at, COALESCE(resolved_at, 0) FROM alerts
		 WHERE key = ? AND fired_at < ? AND (resolved_at IS NULL OR resolved_at > ?) ORDER BY fired_at`,
		key, toMS, fromMS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DownInterval{}
	for rows.Next() {
		var d DownInterval
		if err := rows.Scan(&d.From, &d.To); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

type ProbeHour struct{ TS, OK, Total int64 }

// ProbeHourly returns hourly probe aggregates with fromMS <= ts < toMS.
func (s *Store) ProbeHourly(ctx context.Context, probeID, fromMS, toMS int64) ([]ProbeHour, error) {
	rows, err := s.Reader().QueryContext(ctx,
		`SELECT ts, ok_count, total FROM probe_results_1h WHERE probe_id = ? AND ts >= ? AND ts < ? ORDER BY ts`,
		probeID, fromMS, toMS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProbeHour{}
	for rows.Next() {
		var h ProbeHour
		if err := rows.Scan(&h.TS, &h.OK, &h.Total); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// StatusDeviceState is everything a public status page may learn about a
// device. It deliberately carries no hostname, address or metric value.
type StatusDeviceState struct {
	ID            int64
	LastSeen      int64
	CreatedAt     int64
	OfflineFiring bool
}

func (s *Store) StatusDeviceState(ctx context.Context, deviceID int64) (*StatusDeviceState, error) {
	var d StatusDeviceState
	var firing int
	err := s.Reader().QueryRowContext(ctx,
		`SELECT d.id, d.last_seen, d.created_at,
		        EXISTS(SELECT 1 FROM alerts a WHERE a.key = 'offline:dev:' || d.id AND a.resolved_at IS NULL)
		 FROM devices d WHERE d.id = ?`, deviceID).Scan(&d.ID, &d.LastSeen, &d.CreatedAt, &firing)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	d.OfflineFiring = firing != 0
	return &d, nil
}

// StatusProbeState is everything a public status page may learn about a
// probe. It deliberately carries no target or device reference.
type StatusProbeState struct {
	ID          int64
	CreatedAt   int64
	Enabled     bool
	LastOK      *bool
	AlertFiring bool
}

func (s *Store) StatusProbeState(ctx context.Context, probeID int64) (*StatusProbeState, error) {
	var p StatusProbeState
	var enabled, firing int
	var lastOK sql.NullInt64
	err := s.Reader().QueryRowContext(ctx,
		`SELECT p.id, p.created_at, p.enabled, p.last_ok,
		        EXISTS(SELECT 1 FROM alerts a WHERE a.key = 'probe:' || p.id AND a.resolved_at IS NULL)
		 FROM probes p WHERE p.id = ?`, probeID).Scan(&p.ID, &p.CreatedAt, &enabled, &lastOK, &firing)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p.Enabled = enabled != 0
	p.AlertFiring = firing != 0
	if lastOK.Valid {
		ok := lastOK.Int64 != 0
		p.LastOK = &ok
	}
	return &p, nil
}
```

- [ ] **Step 4: 运行，确认通过**

Run: `go test -tags nowebui ./hub/store/ -run "TestListExpiryProbes|TestListUnackedFiringAlerts|TestOfflineIntervals|TestProbeHourly|TestStatusDeviceState|TestStatusProbeState" -v`
Expected: 六个测试全部 PASS（`TestOfflineIntervals` 含 5 个子测试）。

Run: `go test -tags nowebui ./hub/store/`
Expected: `ok`。

- [ ] **Step 5: 提交**

```bash
git add hub/store/display_queries.go hub/store/display_queries_test.go
git commit -m "feat(store): add read queries for attention and status page uptime"
```

---

### Task 5: `openapi.yaml` 增量

本任务把本计划全部路由的接口描述写全。它必须排在所有路由测试之前：`hubtest.Env.Do` 会用 `proto/openapi.yaml` 校验每个响应，接口描述里没有的操作会让测试直接失败；计划 6 的网页也据此生成类型。

路由测试环境是第 1 期计划 4 建好的 `hub/hubtest`（第 1 期规格 19.3）。**本计划不创建、不修改、不扩展它**，也不另建功能相近的包；它没有的辅助函数写在各使用包自己的 `_test.go` 里（任务 8、10、11、12、14）。

**Files:**
- Modify: `proto/openapi.yaml`（在已有的 `paths`、`components.schemas` 两个映射里追加键；不改动已有内容）

**Interfaces:**
- Consumes（第 1 期计划 4 已建立的接口描述约定，由 `proto/openapi_test.go` 检查）：
  - OpenAPI 3.0.3；`paths` 的键是完整路径（`/api/v1/...`）；每个操作有唯一的 `operationId`。
  - 需要登录的操作带 `x-min-role: viewer|operator|admin`，其值必须等于 `(*api.Server).Handle` 登记该路由时传入的最低角色。
  - 无需登录的操作写 `security: []`，**不带** `x-min-role`；它们在服务端用 `(*api.Server).HandlePublic` 登记（任务 14）。
  - 错误响应一律 `default: { $ref: '#/components/responses/Error' }`（第 1 期已定义，本计划不再定义自己的错误响应）。
- Produces: 16 个操作（`operationId` 见第 3 步的命令）与下面 YAML 中的全部结构。本任务确定的 JSON 形状，后续任务的处理器必须与之完全一致。

- [ ] **Step 1: 在 `proto/openapi.yaml` 的 `paths` 下追加**

把下面整段追加为 `paths:` 映射的新键（缩进与已有路径键对齐，两个空格）：

```yaml
  /api/v1/attention:
    get:
      tags: [attention]
      operationId: listAttention
      x-min-role: viewer
      summary: Items that need attention, most severe first. Cached for 60 seconds.
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/AttentionList'
        default:
          $ref: '#/components/responses/Error'

  /api/v1/dashboards:
    get:
      tags: [dashboards]
      operationId: listDashboards
      x-min-role: viewer
      summary: Dashboards visible to the caller (own and shared; admins see all). Not paginated; next_cursor is always null.
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/DashboardList'
        default:
          $ref: '#/components/responses/Error'
    post:
      tags: [dashboards]
      operationId: createDashboard
      x-min-role: viewer
      summary: Create a dashboard owned by the caller.
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/DashboardInput'
      responses:
        '201':
          description: Created
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Dashboard'
        default:
          $ref: '#/components/responses/Error'

  /api/v1/dashboards/{id}:
    parameters:
      - name: id
        in: path
        required: true
        schema: { type: integer, format: int64 }
    get:
      tags: [dashboards]
      operationId: getDashboard
      x-min-role: viewer
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Dashboard'
        default:
          $ref: '#/components/responses/Error'
    put:
      tags: [dashboards]
      operationId: updateDashboard
      x-min-role: viewer
      summary: Replace name, shared flag and layout. Owner or admin only.
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/DashboardInput'
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Dashboard'
        default:
          $ref: '#/components/responses/Error'
    delete:
      tags: [dashboards]
      operationId: deleteDashboard
      x-min-role: viewer
      summary: Owner or admin only.
      responses:
        '204':
          description: Deleted
        default:
          $ref: '#/components/responses/Error'

  /api/v1/status-pages:
    get:
      tags: [status-pages]
      operationId: listStatusPages
      x-min-role: operator
      summary: All status pages. Not paginated (at most 50 pages exist); next_cursor is always null.
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/StatusPageList'
        default:
          $ref: '#/components/responses/Error'
    post:
      tags: [status-pages]
      operationId: createStatusPage
      x-min-role: operator
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/StatusPageInput'
      responses:
        '201':
          description: Created
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/StatusPage'
        default:
          $ref: '#/components/responses/Error'

  /api/v1/status-pages/{id}:
    parameters:
      - name: id
        in: path
        required: true
        schema: { type: integer, format: int64 }
    put:
      tags: [status-pages]
      operationId: updateStatusPage
      x-min-role: operator
      summary: Replace every editable field of the page.
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/StatusPageInput'
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/StatusPage'
        default:
          $ref: '#/components/responses/Error'
    delete:
      tags: [status-pages]
      operationId: deleteStatusPage
      x-min-role: operator
      summary: Deletes the page and its incidents.
      responses:
        '204':
          description: Deleted
        default:
          $ref: '#/components/responses/Error'

  /api/v1/status-pages/{id}/incidents:
    parameters:
      - name: id
        in: path
        required: true
        schema: { type: integer, format: int64 }
    get:
      tags: [status-pages]
      operationId: listStatusIncidents
      x-min-role: operator
      summary: Incidents of a page, newest first.
      parameters:
        - name: limit
          in: query
          schema: { type: integer, minimum: 1, maximum: 200, default: 50 }
        - name: cursor
          in: query
          schema: { type: string }
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/StatusIncidentList'
        default:
          $ref: '#/components/responses/Error'
    post:
      tags: [status-pages]
      operationId: createStatusIncident
      x-min-role: operator
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/StatusIncidentInput'
      responses:
        '201':
          description: Created
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/StatusIncident'
        default:
          $ref: '#/components/responses/Error'

  /api/v1/status-incidents/{id}:
    parameters:
      - name: id
        in: path
        required: true
        schema: { type: integer, format: int64 }
    put:
      tags: [status-pages]
      operationId: updateStatusIncident
      x-min-role: operator
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/StatusIncidentInput'
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/StatusIncident'
        default:
          $ref: '#/components/responses/Error'
    delete:
      tags: [status-pages]
      operationId: deleteStatusIncident
      x-min-role: operator
      responses:
        '204':
          description: Deleted
        default:
          $ref: '#/components/responses/Error'

  /api/v1/public/status/{slug}:
    parameters:
      - name: slug
        in: path
        required: true
        schema: { type: string, pattern: '^[a-z0-9-]{1,40}$' }
    get:
      tags: [public-status]
      operationId: getPublicStatus
      summary: >-
        Public view of a published status page. No authentication. 404 unless
        the page is published. Limited to 60 requests per minute per client IP;
        responses are cached for 30 seconds.
      security: []
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/PublicStatus'
        default:
          $ref: '#/components/responses/Error'

  /api/v1/public/status/{slug}/badge/{file}:
    parameters:
      - name: slug
        in: path
        required: true
        schema: { type: string, pattern: '^[a-z0-9-]{1,40}$' }
      - name: file
        in: path
        required: true
        description: >-
          "<index>.svg", where index is the zero-based position in the items
          array of the public view. Headings have no badge.
        schema: { type: string, pattern: '^[0-9]{1,4}\.svg$' }
    get:
      tags: [public-status]
      operationId: getPublicStatusBadge
      summary: Status badge of one item. Same publication, rate limit and cache rules as the JSON view.
      security: []
      responses:
        '200':
          description: SVG image
          content:
            image/svg+xml: {}
        default:
          $ref: '#/components/responses/Error'
```

两条公开路径的最后一段是整段路径参数（`{file}`，取值形如 `0.svg`），因为 Go 的 `http.ServeMux` 和 `hubtest` 的路径匹配都只认整段通配；对外的地址不变，仍是 `/api/v1/public/status/<slug>/badge/<index>.svg`。

- [ ] **Step 2: 在 `components.schemas` 下追加**

```yaml
    AttentionItem:
      type: object
      additionalProperties: false
      required: [kind, severity, device_id, title, detail, value, link]
      properties:
        kind:
          type: string
          enum: [disk_forecast, cert_expiring, domain_expiring, smart_warning, pool_degraded,
                 agent_offline, agent_outdated, traffic_high, pkg_updates, firing_alert]
        severity:
          type: string
          enum: [critical, warning, info]
        device_id:
          type: integer
          format: int64
          nullable: true
          description: Null for items without a device (hub-run probes).
        title:
          type: string
          description: >-
            The subject, not a sentence: "<device name>", "<device name>: <label>",
            the probe name, or the alert title. Clients localise by kind.
        detail:
          type: string
          description: Short English explanation. Clients may replace it using kind and value.
        value:
          type: number
          nullable: true
          description: >-
            disk_forecast, cert_expiring, domain_expiring: days left. agent_offline:
            minutes offline. pool_degraded: pool.health (1 degraded, 2 faulted).
            traffic_high: quota percent. pkg_updates: package count. firing_alert:
            the alert value. smart_warning, agent_outdated: null.
        link:
          type: string
          description: Web panel route, e.g. /devices/12, /probes, /alerts.
    AttentionList:
      type: object
      additionalProperties: false
      required: [items, generated_at]
      properties:
        items:
          type: array
          items:
            $ref: '#/components/schemas/AttentionItem'
        generated_at:
          type: integer
          format: int64
          description: Unix milliseconds at which the list was computed.

    DashboardChartOptions:
      type: object
      additionalProperties: false
      required: [devices, metric, label, range, stat]
      properties:
        devices:
          type: array
          minItems: 1
          maxItems: 20
          items: { type: integer, format: int64, minimum: 1 }
        metric: { type: string, pattern: '^[a-z][a-z0-9_.]{0,63}$' }
        label: { type: string, maxLength: 128 }
        range: { type: string, enum: [1h, 6h, 24h, 7d, 30d, 1y] }
        stat: { type: string, enum: [avg, max] }
    DashboardStatOptions:
      type: object
      additionalProperties: false
      required: [device, metric, label]
      properties:
        device: { type: integer, format: int64, minimum: 1 }
        metric: { type: string, pattern: '^[a-z][a-z0-9_.]{0,63}$' }
        label: { type: string, maxLength: 128 }
    DashboardStatusListOptions:
      type: object
      additionalProperties: false
      required: [group, show]
      properties:
        group: { type: string, maxLength: 64, description: Device group name; empty means all groups. }
        show: { type: string, enum: [devices, probes] }
    DashboardAlertListOptions:
      type: object
      additionalProperties: false
      required: [state, limit]
      properties:
        state: { type: string, enum: [firing, resolved, all] }
        limit: { type: integer, minimum: 1, maximum: 50 }
    DashboardTextOptions:
      type: object
      additionalProperties: false
      required: [text]
      properties:
        text: { type: string, maxLength: 4000, description: Plain text. }
    DashboardWidget:
      type: object
      additionalProperties: false
      required: [id, x, y, w, h, type, title, options]
      properties:
        id: { type: string, pattern: '^[A-Za-z0-9_-]{1,32}$', description: Unique within the layout. }
        x: { type: integer, minimum: 0 }
        y: { type: integer, minimum: 0, maximum: 1000 }
        w: { type: integer, minimum: 1 }
        h: { type: integer, minimum: 1, maximum: 50 }
        type: { type: string, enum: [chart, stat, status_list, alert_list, text] }
        title: { type: string, maxLength: 100 }
        options:
          description: Shape depends on type (chart, stat, status_list, alert_list, text in that order).
          oneOf:
            - $ref: '#/components/schemas/DashboardChartOptions'
            - $ref: '#/components/schemas/DashboardStatOptions'
            - $ref: '#/components/schemas/DashboardStatusListOptions'
            - $ref: '#/components/schemas/DashboardAlertListOptions'
            - $ref: '#/components/schemas/DashboardTextOptions'
    DashboardLayout:
      type: object
      additionalProperties: false
      required: [cols, widgets]
      properties:
        cols: { type: integer, minimum: 1, maximum: 24, description: 'Grid columns; every widget satisfies x + w <= cols.' }
        widgets:
          type: array
          maxItems: 40
          items:
            $ref: '#/components/schemas/DashboardWidget'
    DashboardInput:
      type: object
      additionalProperties: false
      required: [name, shared, layout]
      properties:
        name: { type: string, minLength: 1, maxLength: 80 }
        shared: { type: boolean }
        layout:
          $ref: '#/components/schemas/DashboardLayout'
    Dashboard:
      type: object
      additionalProperties: false
      required: [id, name, owner_id, owner_name, shared, can_edit, layout, created_at, updated_at]
      properties:
        id: { type: integer, format: int64 }
        name: { type: string }
        owner_id: { type: integer, format: int64 }
        owner_name: { type: string }
        shared: { type: boolean, description: Visible to every user; only the owner and admins can change it. }
        can_edit: { type: boolean, description: True when the caller is the owner or an admin. }
        layout:
          $ref: '#/components/schemas/DashboardLayout'
        created_at: { type: integer, format: int64 }
        updated_at: { type: integer, format: int64 }
    DashboardList:
      type: object
      additionalProperties: false
      required: [items, next_cursor]
      properties:
        items:
          type: array
          items:
            $ref: '#/components/schemas/Dashboard'
        next_cursor: { type: string, nullable: true, description: Always null; the list is not paginated. }

    StatusPageItem:
      type: object
      additionalProperties: false
      required: [type, id, name]
      properties:
        type: { type: string, enum: [device, probe, heading] }
        id: { type: integer, format: int64, description: Device or probe id; 0 for a heading. }
        name: { type: string, minLength: 1, maxLength: 80, description: 'Public display name, or the heading text.' }
    StatusPageInput:
      type: object
      additionalProperties: false
      required: [slug, title]
      properties:
        slug: { type: string, pattern: '^[a-z0-9-]{1,40}$' }
        title: { type: string, minLength: 1, maxLength: 100 }
        description: { type: string, maxLength: 2000, default: '' }
        domain: { type: string, maxLength: 253, default: '', description: 'Custom domain: host name only, lower case; empty for none.' }
        published: { type: boolean, default: false }
        items:
          type: array
          maxItems: 100
          default: []
          items:
            $ref: '#/components/schemas/StatusPageItem'
        theme: { type: string, enum: [auto, light, dark], default: auto }
    StatusPage:
      type: object
      additionalProperties: false
      required: [id, slug, title, description, domain, published, items, theme, created_at, updated_at]
      properties:
        id: { type: integer, format: int64 }
        slug: { type: string }
        title: { type: string }
        description: { type: string }
        domain: { type: string }
        published: { type: boolean }
        items:
          type: array
          items:
            $ref: '#/components/schemas/StatusPageItem'
        theme: { type: string, enum: [auto, light, dark] }
        created_at: { type: integer, format: int64 }
        updated_at: { type: integer, format: int64 }
    StatusPageList:
      type: object
      additionalProperties: false
      required: [items, next_cursor]
      properties:
        items:
          type: array
          items:
            $ref: '#/components/schemas/StatusPage'
        next_cursor: { type: string, nullable: true, description: Always null; the list is not paginated. }
    StatusIncidentInput:
      type: object
      additionalProperties: false
      required: [title, status]
      properties:
        title: { type: string, minLength: 1, maxLength: 200 }
        status: { type: string, enum: [investigating, identified, monitoring, resolved] }
        body: { type: string, maxLength: 10000, default: '', description: Plain text. }
    StatusIncident:
      type: object
      additionalProperties: false
      required: [id, page_id, title, status, body, created_at, updated_at]
      properties:
        id: { type: integer, format: int64 }
        page_id: { type: integer, format: int64 }
        title: { type: string }
        status: { type: string, enum: [investigating, identified, monitoring, resolved] }
        body: { type: string }
        created_at: { type: integer, format: int64 }
        updated_at: { type: integer, format: int64 }
    StatusIncidentList:
      type: object
      additionalProperties: false
      required: [items, next_cursor]
      properties:
        items:
          type: array
          items:
            $ref: '#/components/schemas/StatusIncident'
        next_cursor: { type: string, nullable: true, description: Null on the last page. }

    PublicStatusItem:
      type: object
      additionalProperties: false
      required: [name, type, status, uptime_24h, uptime_7d, uptime_30d, history]
      properties:
        name: { type: string }
        type: { type: string, enum: [device, probe, heading] }
        status: { type: string, enum: [up, down, degraded, unknown], description: Always unknown for headings. }
        uptime_24h: { type: number, nullable: true, minimum: 0, maximum: 100, description: Percent; null when there is no data. }
        uptime_7d: { type: number, nullable: true, minimum: 0, maximum: 100 }
        uptime_30d: { type: number, nullable: true, minimum: 0, maximum: 100 }
        history:
          type: array
          maxItems: 30
          description: >-
            Daily uptime percent for the last 30 UTC days, oldest first; the last
            entry is today so far. Null entries mean no data. Empty for headings.
          items: { type: number, nullable: true, minimum: 0, maximum: 100 }
    PublicStatusIncident:
      type: object
      additionalProperties: false
      required: [title, status, body, created_at, updated_at]
      properties:
        title: { type: string }
        status: { type: string, enum: [investigating, identified, monitoring, resolved] }
        body: { type: string }
        created_at: { type: integer, format: int64 }
        updated_at: { type: integer, format: int64 }
    PublicStatus:
      type: object
      additionalProperties: false
      required: [title, description, theme, overall, items, incidents, generated_at]
      properties:
        title: { type: string }
        description: { type: string }
        theme: { type: string, enum: [auto, light, dark] }
        overall: { type: string, enum: [up, down, degraded, unknown] }
        items:
          type: array
          items:
            $ref: '#/components/schemas/PublicStatusItem'
        incidents:
          type: array
          maxItems: 20
          description: The 20 most recent incidents, newest first.
          items:
            $ref: '#/components/schemas/PublicStatusIncident'
        generated_at: { type: integer, format: int64 }
```

- [ ] **Step 3: 校验接口描述**

Run: `grep -c "operationId: \(listAttention\|listDashboards\|createDashboard\|getDashboard\|updateDashboard\|deleteDashboard\|listStatusPages\|createStatusPage\|updateStatusPage\|deleteStatusPage\|listStatusIncidents\|createStatusIncident\|updateStatusIncident\|deleteStatusIncident\|getPublicStatus\|getPublicStatusBadge\)$" proto/openapi.yaml`
Expected: `16`。

Run: `grep -c "x-min-role" proto/openapi.yaml`
Expected: 比追加前多 14（两个公开操作没有 `x-min-role`，只有 `security: []`）。

Run: `go test -tags nowebui ./proto/... ./hub/hubtest/`
Expected: 全部 `ok`。`proto/openapi_test.go` 检查文档合法、`operationId` 唯一、每个操作要么有 `x-min-role` 要么有 `security: []`；`hub/hubtest` 自己的测试确认它仍能加载这份文档。

再运行第 1 期 CI 中校验接口描述的那条命令（见 `.github/workflows/ci.yml` 中的 OpenAPI 步骤）。
Expected: 通过。

- [ ] **Step 4: 提交**

```bash
git add proto/openapi.yaml
git commit -m "feat(api): describe attention, dashboard and status page routes"
```

---

### Task 6: attention——磁盘写满预测（最小二乘）

规格 8.1：对每个挂载点最近 7 天的 `disk.usage`（小时层）做最小二乘线性拟合，预计 14 天内到 100% 则列出；样本不足 48 个点不计算。本任务只实现拟合这个纯函数；取数与 14 天阈值在任务 7。

拟合 `y = a + b·x`，`x` 为样本时间相对「现在」的天数（过去为负），`y` 为该小时的平均使用率。于是 `a` 是拟合线在「现在」的值，`b` 是每天增长的百分点。`a ≥ 100` 视为已经写满（0 天）；否则 `b ≤ 0` 不会写满；否则剩余天数为 `(100 − a) / b`。

**Files:**
- Create: `hub/attention/forecast.go`
- Create: `hub/attention/forecast_test.go`

**Interfaces:**
- Consumes: `store.Point{TS int64; Avg, Max float64}`（`TS` 为 Unix 毫秒）。
- Produces:

```go
const MinForecastPoints = 48
// DaysUntilFull returns how many days from nowMS the least-squares line
// through points reaches 100. ok is false when there are fewer than
// MinForecastPoints points, when all points share one timestamp, or when
// usage is not growing.
func DaysUntilFull(points []store.Point, nowMS int64) (days float64, ok bool)
```

- [ ] **Step 1: 写失败的测试**

创建 `hub/attention/forecast_test.go`：

```go
package attention

import (
	"math"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

var testNow = time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)

// hourly builds n hourly points ending one hour before nowMS on the line
// that passes through atNow at nowMS with the given slope per day.
// noise is added with alternating sign.
func hourly(n int, nowMS int64, atNow, perDay, noise float64) []store.Point {
	pts := make([]store.Point, n)
	for i := range pts {
		ts := nowMS - int64(n-i)*3_600_000
		v := atNow + perDay*float64(ts-nowMS)/86_400_000
		if i%2 == 0 {
			v += noise
		} else {
			v -= noise
		}
		pts[i] = store.Point{TS: ts, Avg: v, Max: v}
	}
	return pts
}

func TestDaysUntilFull(t *testing.T) {
	nowMS := testNow.UnixMilli()
	sameTS := make([]store.Point, 60)
	for i := range sameTS {
		sameTS[i] = store.Point{TS: nowMS - 3_600_000, Avg: float64(i)}
	}

	cases := []struct {
		name     string
		points   []store.Point
		wantOK   bool
		wantDays float64
		tol      float64
	}{
		{"seven days growing 2 points a day from 90", hourly(168, nowMS, 90, 2, 0), true, 5, 1e-6},
		{"exactly 48 points is enough", hourly(48, nowMS, 97, 1, 0), true, 3, 1e-6},
		{"47 points is not enough", hourly(47, nowMS, 97, 1, 0), false, 0, 0},
		{"no points", nil, false, 0, 0},
		{"flat usage never fills", hourly(168, nowMS, 80, 0, 0), false, 0, 0},
		{"shrinking usage never fills", hourly(168, nowMS, 80, -1, 0), false, 0, 0},
		{"slow growth returns a distant date", hourly(168, nowMS, 50, 1, 0), true, 50, 1e-6},
		{"fitted line already past the limit", hourly(168, nowMS, 101, 0.5, 0), true, 0, 1e-6},
		{"noisy growth stays close to the trend", hourly(168, nowMS, 90, 2, 0.5), true, 5, 0.1},
		{"all points at one timestamp", sameTS, false, 0, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			days, ok := DaysUntilFull(tc.points, nowMS)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v (days = %v)", ok, tc.wantOK, days)
			}
			if ok && math.Abs(days-tc.wantDays) > tc.tol {
				t.Fatalf("days = %v, want %v ± %v", days, tc.wantDays, tc.tol)
			}
		})
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/attention/ -run TestDaysUntilFull -v`
Expected: 编译失败，含 `undefined: DaysUntilFull`。

- [ ] **Step 3: 实现**

创建 `hub/attention/forecast.go`：

```go
// Package attention computes the "needs attention" list.
package attention

import "github.com/tsix2019/omniviewplus/hub/store"

// MinForecastPoints is the fewest hourly points a disk forecast needs.
const MinForecastPoints = 48

const msPerDay = 86_400_000.0

// DaysUntilFull returns how many days from nowMS the least-squares line
// through points reaches 100. ok is false when there are fewer than
// MinForecastPoints points, when all points share one timestamp, or when
// usage is not growing.
func DaysUntilFull(points []store.Point, nowMS int64) (days float64, ok bool) {
	n := float64(len(points))
	if len(points) < MinForecastPoints {
		return 0, false
	}
	// x is days relative to now, so the intercept is the fitted usage now.
	var sx, sy, sxx, sxy float64
	for _, p := range points {
		x := float64(p.TS-nowMS) / msPerDay
		sx += x
		sy += p.Avg
		sxx += x * x
		sxy += x * p.Avg
	}
	den := n*sxx - sx*sx
	if den < 1e-9 {
		return 0, false
	}
	slope := (n*sxy - sx*sy) / den
	atNow := (sy - slope*sx) / n
	if atNow >= 100 {
		return 0, true
	}
	if slope <= 0 {
		return 0, false
	}
	return (100 - atNow) / slope, true
}
```

- [ ] **Step 4: 运行，确认通过**

Run: `go test -tags nowebui ./hub/attention/ -run TestDaysUntilFull -v`
Expected: 10 个子测试全部 PASS。

- [ ] **Step 5: 提交**

```bash
git add hub/attention/forecast.go hub/attention/forecast_test.go
git commit -m "feat(attention): add least-squares disk fill forecast"
```

---

### Task 7: attention——条目来源、排序与 60 秒缓存

条目规则（规格 8.1；严重程度一栏是本计划的约定，见文末「规格澄清」第 1 条）：

| kind | 条件 | severity | title | value | link |
|---|---|---|---|---|---|
| `disk_forecast` | 7 天小时层 `disk.usage` 拟合，≤ 14 天写满 | ≤ 3 天 `critical`，否则 `warning` | `<设备名>: <挂载点>` | 剩余天数（一位小数） | `/devices/<id>` |
| `cert_expiring` / `domain_expiring` | 启用的 `tls` / `domain` 探测，`last_value` < 30 | < 7 天 `critical`，否则 `warning` | 探测名 | 剩余天数 | `/probes` |
| `smart_warning` | `smart.health` = 0，或 `smart.reallocated`、`smart.pending`、`smart.media_errors` > 0，或 `smart.wear_pct` > 80；每块盘合并为一条 | `smart.health` = 0 为 `critical`，否则 `warning` | `<设备名>: <盘>` | null | `/devices/<id>` |
| `pool_degraded` | `pool.health` > 0 | `critical` | `<设备名>: <池>` | `pool.health` | `/devices/<id>` |
| `agent_offline` | `last_seen` > 0 且距今超过 5 分钟 | `critical` | 设备名 | 离线分钟数 | `/devices/<id>` |
| `agent_outdated` | 采集端版本与服务端版本都是合法语义化版本且前者更低 | `info` | 设备名 | null | `/devices/<id>` |
| `traffic_high` | `traffic.quota_pct` > 80 | > 95 `critical`，否则 `warning` | 设备名 | 百分比 | `/devices/<id>` |
| `pkg_updates` | `pkg.updates` > 0 | `info` | 设备名 | 包数 | `/devices/<id>` |
| `firing_alert` | 未恢复且未确认的告警 | 告警自身级别 | 告警标题 | 告警值 | `/alerts` |

- 取自最新值缓存（`LatestLabels`）的条目，最新值超过 24 小时未更新的忽略（设备长期离线或磁盘已拔掉时不保留陈旧条目）。
- 排序：`critical` → `warning` → `info`；同级按上表的 kind 顺序；再按设备 ID、标题。
- 结果缓存 60 秒（用注入的时钟判断）。

**Files:**
- Create: `hub/attention/attention.go`
- Create: `hub/attention/attention_test.go`

**Interfaces:**
- Consumes:
  - 任务 6：`DaysUntilFull(points []store.Point, nowMS int64) (days float64, ok bool)`；测试变量 `testNow`（2027-03-01T12:00:00Z）与测试辅助 `hourly(n int, nowMS int64, atNow, perDay, noise float64) []store.Point`（都在 `forecast_test.go`）。
  - `store.Device{ID int64; Name string; AgentVersion string; LastSeen int64; ...}`、`store.Latest{Metric, Label string; TS int64; Value float64}`、`store.SeriesData{DeviceID int64; Metric, Label string; Points []store.Point}`
  - 任务 4：`store.ExpiryProbe{ID, DeviceID int64; Name, Kind string; DaysLeft float64}`、`store.OpenAlert{ID, DeviceID int64; Severity, Title, Detail string; Value *float64; FiredAt int64}`
  - `semver.Valid(s string) bool`、`semver.Compare(a, b string) int`
  - `clock.Clock`（`Now() time.Time`）、`clock.NewFake(start) *clock.Fake`、`(*clock.Fake).Advance(d)`
- Produces:

```go
type Item struct {
	Kind     string   `json:"kind"`
	Severity string   `json:"severity"`
	DeviceID *int64   `json:"device_id"`
	Title    string   `json:"title"`
	Detail   string   `json:"detail"`
	Value    *float64 `json:"value"`
	Link     string   `json:"link"`
}

// Source is the data the list is computed from. *store.Store satisfies it.
type Source interface {
	ListDevices(ctx context.Context) ([]store.Device, error)
	LatestLabels(deviceID int64, metric string) []store.Latest
	QueryRange(ctx context.Context, deviceIDs []int64, metrics []string, label *string, fromMS, toMS int64) ([]store.SeriesData, error)
	ListExpiryProbes(ctx context.Context) ([]store.ExpiryProbe, error)
	ListUnackedFiringAlerts(ctx context.Context) ([]store.OpenAlert, error)
}

type Service struct{ /* … */ }
func New(src Source, clk clock.Clock, hubVersion string) *Service
// Items returns the cached list and the Unix-millisecond time it was computed.
func (s *Service) Items(ctx context.Context) (items []Item, generatedAtMS int64, err error)
```

- [ ] **Step 1: 写失败的测试**

创建 `hub/attention/attention_test.go`：

```go
package attention

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

type fakeSource struct {
	devices []store.Device
	latest  map[string][]store.Latest
	series  []store.SeriesData
	probes  []store.ExpiryProbe
	alerts  []store.OpenAlert

	listCalls    int
	rangeFrom    int64
	rangeTo      int64
	rangeMetrics []string
	rangeDevices []int64
}

func newFake() *fakeSource { return &fakeSource{latest: map[string][]store.Latest{}} }

func (f *fakeSource) set(deviceID int64, metric, label string, ts int64, v float64) {
	key := fmt.Sprintf("%d|%s", deviceID, metric)
	f.latest[key] = append(f.latest[key], store.Latest{Metric: metric, Label: label, TS: ts, Value: v})
}

func (f *fakeSource) ListDevices(context.Context) ([]store.Device, error) {
	f.listCalls++
	return f.devices, nil
}
func (f *fakeSource) LatestLabels(deviceID int64, metric string) []store.Latest {
	return f.latest[fmt.Sprintf("%d|%s", deviceID, metric)]
}
func (f *fakeSource) QueryRange(_ context.Context, deviceIDs []int64, metrics []string, _ *string, fromMS, toMS int64) ([]store.SeriesData, error) {
	f.rangeDevices, f.rangeMetrics, f.rangeFrom, f.rangeTo = deviceIDs, metrics, fromMS, toMS
	return f.series, nil
}
func (f *fakeSource) ListExpiryProbes(context.Context) ([]store.ExpiryProbe, error) {
	return f.probes, nil
}
func (f *fakeSource) ListUnackedFiringAlerts(context.Context) ([]store.OpenAlert, error) {
	return f.alerts, nil
}

func summarize(items []Item) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.Kind + "|" + it.Severity + "|" + it.Title
	}
	return out
}

func TestItemsBySource(t *testing.T) {
	nowMS := testNow.UnixMilli()
	const minute = int64(60_000)
	const hour = 60 * minute
	// healthy returns an online, up-to-date device that produces no item.
	healthy := func() store.Device {
		return store.Device{ID: 1, Name: "web-1", LastSeen: nowMS, AgentVersion: "0.4.0"}
	}
	disk := func(atNow, perDay float64, n int) []store.SeriesData {
		return []store.SeriesData{{DeviceID: 1, Metric: "disk.usage", Label: "/data", Points: hourly(n, nowMS, atNow, perDay, 0)}}
	}

	cases := []struct {
		name  string
		setup func(f *fakeSource)
		want  []string
	}{
		{"healthy device produces nothing", func(f *fakeSource) {}, nil},

		{"disk fills in 10 days", func(f *fakeSource) { f.series = disk(90, 1, 168) },
			[]string{"disk_forecast|warning|web-1: /data"}},
		{"disk fills in 2 days", func(f *fakeSource) { f.series = disk(98, 1, 168) },
			[]string{"disk_forecast|critical|web-1: /data"}},
		{"disk fills in 13.5 days", func(f *fakeSource) { f.series = disk(86.5, 1, 168) },
			[]string{"disk_forecast|warning|web-1: /data"}},
		{"disk fills in 15 days", func(f *fakeSource) { f.series = disk(85, 1, 168) }, nil},
		{"disk with too few points", func(f *fakeSource) { f.series = disk(98, 1, 47) }, nil},

		{"certificate with 12 days left", func(f *fakeSource) {
			f.probes = []store.ExpiryProbe{{ID: 3, DeviceID: 1, Name: "api cert", Kind: "tls", DaysLeft: 12}}
		}, []string{"cert_expiring|warning|api cert"}},
		{"certificate with 3 days left", func(f *fakeSource) {
			f.probes = []store.ExpiryProbe{{ID: 3, DeviceID: 1, Name: "api cert", Kind: "tls", DaysLeft: 3}}
		}, []string{"cert_expiring|critical|api cert"}},
		{"certificate with 30 days left", func(f *fakeSource) {
			f.probes = []store.ExpiryProbe{{ID: 3, DeviceID: 1, Name: "api cert", Kind: "tls", DaysLeft: 30}}
		}, nil},
		{"domain with 20 days left", func(f *fakeSource) {
			f.probes = []store.ExpiryProbe{{ID: 4, Name: "example.test", Kind: "domain", DaysLeft: 20}}
		}, []string{"domain_expiring|warning|example.test"}},

		{"smart health failed", func(f *fakeSource) { f.set(1, "smart.health", "sda", nowMS, 0) },
			[]string{"smart_warning|critical|web-1: sda"}},
		{"smart healthy", func(f *fakeSource) {
			f.set(1, "smart.health", "sda", nowMS, 1)
			f.set(1, "smart.reallocated", "sda", nowMS, 0)
			f.set(1, "smart.wear_pct", "sda", nowMS, 80)
		}, nil},
		{"smart reallocated sectors", func(f *fakeSource) { f.set(1, "smart.reallocated", "sda", nowMS, 8) },
			[]string{"smart_warning|warning|web-1: sda"}},
		{"smart pending sectors", func(f *fakeSource) { f.set(1, "smart.pending", "sdb", nowMS, 1) },
			[]string{"smart_warning|warning|web-1: sdb"}},
		{"smart media errors", func(f *fakeSource) { f.set(1, "smart.media_errors", "nvme0", nowMS, 2) },
			[]string{"smart_warning|warning|web-1: nvme0"}},
		{"smart wear above 80", func(f *fakeSource) { f.set(1, "smart.wear_pct", "nvme0", nowMS, 81) },
			[]string{"smart_warning|warning|web-1: nvme0"}},
		{"several smart findings on one disk make one item", func(f *fakeSource) {
			f.set(1, "smart.health", "sda", nowMS, 0)
			f.set(1, "smart.reallocated", "sda", nowMS, 8)
			f.set(1, "smart.pending", "sda", nowMS, 2)
		}, []string{"smart_warning|critical|web-1: sda"}},

		{"pool degraded", func(f *fakeSource) { f.set(1, "pool.health", "zfs:tank", nowMS, 1) },
			[]string{"pool_degraded|critical|web-1: zfs:tank"}},
		{"pool healthy", func(f *fakeSource) { f.set(1, "pool.health", "zfs:tank", nowMS, 0) }, nil},
		{"stale pool value is ignored", func(f *fakeSource) { f.set(1, "pool.health", "zfs:tank", nowMS-25*hour, 2) }, nil},

		{"offline for 6 minutes", func(f *fakeSource) { f.devices[0].LastSeen = nowMS - 6*minute },
			[]string{"agent_offline|critical|web-1"}},
		{"offline for 4 minutes", func(f *fakeSource) { f.devices[0].LastSeen = nowMS - 4*minute }, nil},
		{"never connected", func(f *fakeSource) { f.devices[0].LastSeen = 0 }, nil},

		{"agent older than hub", func(f *fakeSource) { f.devices[0].AgentVersion = "0.3.2" },
			[]string{"agent_outdated|info|web-1"}},
		{"agent newer than hub", func(f *fakeSource) { f.devices[0].AgentVersion = "0.5.0" }, nil},
		{"agent with a development version", func(f *fakeSource) { f.devices[0].AgentVersion = "dev" }, nil},
		{"agent version unknown", func(f *fakeSource) { f.devices[0].AgentVersion = "" }, nil},

		{"traffic at 85 percent", func(f *fakeSource) { f.set(1, "traffic.quota_pct", "", nowMS, 85) },
			[]string{"traffic_high|warning|web-1"}},
		{"traffic at 96 percent", func(f *fakeSource) { f.set(1, "traffic.quota_pct", "", nowMS, 96) },
			[]string{"traffic_high|critical|web-1"}},
		{"traffic at 80 percent", func(f *fakeSource) { f.set(1, "traffic.quota_pct", "", nowMS, 80) }, nil},

		{"package updates", func(f *fakeSource) { f.set(1, "pkg.updates", "", nowMS, 5) },
			[]string{"pkg_updates|info|web-1"}},
		{"no package updates", func(f *fakeSource) { f.set(1, "pkg.updates", "", nowMS, 0) }, nil},

		{"unacknowledged firing alert", func(f *fakeSource) {
			f.alerts = []store.OpenAlert{{ID: 9, DeviceID: 1, Severity: "critical", Title: "CPU high", Detail: "cpu.usage 97"}}
		}, []string{"firing_alert|critical|CPU high"}},
		{"alert with an unknown severity is a warning", func(f *fakeSource) {
			f.alerts = []store.OpenAlert{{ID: 9, DeviceID: 1, Severity: "weird", Title: "Odd"}}
		}, []string{"firing_alert|warning|Odd"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake()
			f.devices = []store.Device{healthy()}
			tc.setup(f)
			items, _, err := New(f, clock.NewFake(testNow), "0.4.0").Items(context.Background())
			if err != nil {
				t.Fatalf("Items: %v", err)
			}
			if got := summarize(items); !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestItemFields(t *testing.T) {
	nowMS := testNow.UnixMilli()
	f := newFake()
	f.devices = []store.Device{{ID: 7, Name: "nas", LastSeen: nowMS - 10*60_000, AgentVersion: "0.4.0"}}
	f.series = []store.SeriesData{{DeviceID: 7, Metric: "disk.usage", Label: "/", Points: hourly(168, nowMS, 90, 2, 0)}}
	f.probes = []store.ExpiryProbe{{ID: 4, Name: "example.test", Kind: "domain", DaysLeft: 20.5}}
	v := 97.0
	f.alerts = []store.OpenAlert{{ID: 9, Severity: "warning", Title: "Hub probe failed", Detail: "timeout", Value: &v}}

	items, at, err := New(f, clock.NewFake(testNow), "0.4.0").Items(context.Background())
	if err != nil {
		t.Fatalf("Items: %v", err)
	}
	if at != nowMS {
		t.Errorf("generatedAt = %d, want %d", at, nowMS)
	}
	byKind := map[string]Item{}
	for _, it := range items {
		byKind[it.Kind] = it
	}

	d := byKind["disk_forecast"]
	if d.DeviceID == nil || *d.DeviceID != 7 || d.Value == nil || *d.Value != 5 || d.Link != "/devices/7" {
		t.Errorf("disk_forecast: %+v", d)
	}
	o := byKind["agent_offline"]
	if o.DeviceID == nil || *o.DeviceID != 7 || o.Value == nil || *o.Value != 10 || o.Link != "/devices/7" {
		t.Errorf("agent_offline: %+v", o)
	}
	p := byKind["domain_expiring"]
	if p.DeviceID != nil || p.Value == nil || *p.Value != 20.5 || p.Link != "/probes" {
		t.Errorf("domain_expiring: %+v", p)
	}
	a := byKind["firing_alert"]
	if a.DeviceID != nil || a.Value == nil || *a.Value != 97 || a.Detail != "timeout" || a.Link != "/alerts" {
		t.Errorf("firing_alert: %+v", a)
	}

	if !slices.Equal(f.rangeMetrics, []string{"disk.usage"}) || !slices.Equal(f.rangeDevices, []int64{7}) {
		t.Errorf("QueryRange called with metrics %v devices %v", f.rangeMetrics, f.rangeDevices)
	}
	if f.rangeTo != nowMS || f.rangeTo-f.rangeFrom != (7*24*time.Hour).Milliseconds() {
		t.Errorf("QueryRange window = [%d, %d], want the 7 days ending now", f.rangeFrom, f.rangeTo)
	}
}

func TestItemsOrder(t *testing.T) {
	nowMS := testNow.UnixMilli()
	f := newFake()
	f.devices = []store.Device{
		{ID: 2, Name: "b", LastSeen: nowMS, AgentVersion: "0.4.0"},
		{ID: 1, Name: "a", LastSeen: nowMS - 10*60_000, AgentVersion: "0.3.0"},
	}
	f.set(2, "pkg.updates", "", nowMS, 3)
	f.set(2, "traffic.quota_pct", "", nowMS, 85)
	f.set(1, "pool.health", "zfs:tank", nowMS, 1)
	f.set(2, "pool.health", "zfs:tank", nowMS, 2)
	f.probes = []store.ExpiryProbe{{ID: 3, DeviceID: 1, Name: "cert", Kind: "tls", DaysLeft: 12}}
	f.alerts = []store.OpenAlert{{ID: 9, DeviceID: 1, Severity: "info", Title: "Note"}}

	items, _, err := New(f, clock.NewFake(testNow), "0.4.0").Items(context.Background())
	if err != nil {
		t.Fatalf("Items: %v", err)
	}
	want := []string{
		"pool_degraded|critical|a: zfs:tank",
		"pool_degraded|critical|b: zfs:tank",
		"agent_offline|critical|a",
		"cert_expiring|warning|cert",
		"traffic_high|warning|b",
		"agent_outdated|info|a",
		"pkg_updates|info|b",
		"firing_alert|info|Note",
	}
	if got := summarize(items); !slices.Equal(got, want) {
		t.Fatalf("got  %v\nwant %v", got, want)
	}
}

func TestItemsCachedFor60Seconds(t *testing.T) {
	f := newFake()
	clk := clock.NewFake(testNow)
	svc := New(f, clk, "0.4.0")
	ctx := context.Background()

	_, first, _ := svc.Items(ctx)
	clk.Advance(59 * time.Second)
	_, second, _ := svc.Items(ctx)
	if f.listCalls != 1 || second != first {
		t.Fatalf("after 59s: %d computations, generatedAt %d vs %d; want the cached list", f.listCalls, second, first)
	}
	clk.Advance(1 * time.Second)
	_, third, _ := svc.Items(ctx)
	if f.listCalls != 2 || third != first+60_000 {
		t.Fatalf("after 60s: %d computations, generatedAt %d; want a fresh list", f.listCalls, third)
	}
}

func TestItemsNeverNil(t *testing.T) {
	items, _, err := New(newFake(), clock.NewFake(testNow), "0.4.0").Items(context.Background())
	if err != nil || items == nil || len(items) != 0 {
		t.Fatalf("items = %#v, err = %v; want an empty non-nil slice", items, err)
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/attention/ -v`
Expected: 编译失败，含 `undefined: Item` 和 `undefined: New`。

- [ ] **Step 3: 实现**

创建 `hub/attention/attention.go`：

```go
package attention

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/semver"
)

// Item kinds, in the order used to break severity ties.
const (
	KindDiskForecast   = "disk_forecast"
	KindCertExpiring   = "cert_expiring"
	KindDomainExpiring = "domain_expiring"
	KindSmartWarning   = "smart_warning"
	KindPoolDegraded   = "pool_degraded"
	KindAgentOffline   = "agent_offline"
	KindAgentOutdated  = "agent_outdated"
	KindTrafficHigh    = "traffic_high"
	KindPkgUpdates     = "pkg_updates"
	KindFiringAlert    = "firing_alert"
)

const (
	SeverityCritical = "critical"
	SeverityWarning  = "warning"
	SeverityInfo     = "info"
)

// Metric names as defined by the phase 1 and phase 2 specs.
const (
	metricDiskUsage        = "disk.usage"
	metricSmartHealth      = "smart.health"
	metricSmartReallocated = "smart.reallocated"
	metricSmartPending     = "smart.pending"
	metricSmartMediaErrors = "smart.media_errors"
	metricSmartWear        = "smart.wear_pct"
	metricPoolHealth       = "pool.health"
	metricTrafficQuotaPct  = "traffic.quota_pct"
	metricPkgUpdates       = "pkg.updates"
)

const (
	cacheTTL        = 60 * time.Second
	forecastWindow  = 7 * 24 * time.Hour
	forecastHorizon = 14.0 // days
	offlineAfter    = 5 * time.Minute
	staleAfter      = 24 * time.Hour
	expiryDays      = 30.0
)

var kindRank = map[string]int{
	KindDiskForecast: 0, KindCertExpiring: 1, KindDomainExpiring: 2, KindSmartWarning: 3,
	KindPoolDegraded: 4, KindAgentOffline: 5, KindAgentOutdated: 6, KindTrafficHigh: 7,
	KindPkgUpdates: 8, KindFiringAlert: 9,
}

var severityRank = map[string]int{SeverityCritical: 0, SeverityWarning: 1, SeverityInfo: 2}

// Item is one entry of the list, serialised as-is by the API.
type Item struct {
	Kind     string   `json:"kind"`
	Severity string   `json:"severity"`
	DeviceID *int64   `json:"device_id"`
	Title    string   `json:"title"`
	Detail   string   `json:"detail"`
	Value    *float64 `json:"value"`
	Link     string   `json:"link"`
}

// Source is the data the list is computed from. *store.Store satisfies it.
type Source interface {
	ListDevices(ctx context.Context) ([]store.Device, error)
	LatestLabels(deviceID int64, metric string) []store.Latest
	QueryRange(ctx context.Context, deviceIDs []int64, metrics []string, label *string, fromMS, toMS int64) ([]store.SeriesData, error)
	ListExpiryProbes(ctx context.Context) ([]store.ExpiryProbe, error)
	ListUnackedFiringAlerts(ctx context.Context) ([]store.OpenAlert, error)
}

// Service computes the list and caches it for cacheTTL.
type Service struct {
	src        Source
	clk        clock.Clock
	hubVersion string

	mu       sync.Mutex
	items    []Item
	cachedAt time.Time
	valid    bool
}

func New(src Source, clk clock.Clock, hubVersion string) *Service {
	return &Service{src: src, clk: clk, hubVersion: hubVersion}
}

// Items returns the cached list and the Unix-millisecond time it was
// computed. Callers must not modify the returned slice. Holding the lock
// while computing makes concurrent callers share one computation.
func (s *Service) Items(ctx context.Context) ([]Item, int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clk.Now()
	if s.valid && now.Sub(s.cachedAt) < cacheTTL {
		return s.items, s.cachedAt.UnixMilli(), nil
	}
	items, err := s.compute(ctx, now)
	if err != nil {
		return nil, 0, err
	}
	s.items, s.cachedAt, s.valid = items, now, true
	return items, now.UnixMilli(), nil
}

func (s *Service) compute(ctx context.Context, now time.Time) ([]Item, error) {
	nowMS := now.UnixMilli()
	devices, err := s.src.ListDevices(ctx)
	if err != nil {
		return nil, err
	}
	items := []Item{}
	ids := make([]int64, 0, len(devices))
	names := make(map[int64]string, len(devices))
	for _, d := range devices {
		ids = append(ids, d.ID)
		names[d.ID] = d.Name
	}

	if len(ids) > 0 {
		// A 7-day range is served from the hourly tier (phase 1 spec 8.5).
		series, err := s.src.QueryRange(ctx, ids, []string{metricDiskUsage}, nil, nowMS-forecastWindow.Milliseconds(), nowMS)
		if err != nil {
			return nil, err
		}
		for _, sd := range series {
			days, ok := DaysUntilFull(sd.Points, nowMS)
			if !ok || days > forecastHorizon {
				continue
			}
			sev := SeverityWarning
			if days <= 3 {
				sev = SeverityCritical
			}
			items = append(items, Item{
				Kind: KindDiskForecast, Severity: sev, DeviceID: i64(sd.DeviceID),
				Title:  subject(names[sd.DeviceID], sd.Label),
				Detail: fmt.Sprintf("projected to reach 100%% in %.1f days", days),
				Value:  f64(math.Round(days*10) / 10),
				Link:   deviceLink(sd.DeviceID),
			})
		}
	}

	probes, err := s.src.ListExpiryProbes(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range probes {
		if p.DaysLeft >= expiryDays {
			continue
		}
		kind := KindCertExpiring
		if p.Kind == "domain" {
			kind = KindDomainExpiring
		}
		sev := SeverityWarning
		if p.DaysLeft < 7 {
			sev = SeverityCritical
		}
		var dev *int64
		if p.DeviceID != 0 {
			dev = i64(p.DeviceID)
		}
		items = append(items, Item{
			Kind: kind, Severity: sev, DeviceID: dev, Title: p.Name,
			Detail: fmt.Sprintf("%.0f days left", math.Floor(p.DaysLeft)),
			Value:  f64(p.DaysLeft), Link: "/probes",
		})
	}

	for _, d := range devices {
		link := deviceLink(d.ID)
		items = append(items, s.smartItems(d, nowMS)...)

		for _, l := range s.fresh(d.ID, metricPoolHealth, nowMS) {
			if l.Value <= 0 {
				continue
			}
			detail := "pool is degraded"
			if l.Value >= 2 {
				detail = "pool is faulted"
			}
			items = append(items, Item{
				Kind: KindPoolDegraded, Severity: SeverityCritical, DeviceID: i64(d.ID),
				Title: subject(d.Name, l.Label), Detail: detail, Value: f64(l.Value), Link: link,
			})
		}

		if d.LastSeen > 0 && nowMS-d.LastSeen > offlineAfter.Milliseconds() {
			minutes := math.Floor(float64(nowMS-d.LastSeen) / 60_000)
			items = append(items, Item{
				Kind: KindAgentOffline, Severity: SeverityCritical, DeviceID: i64(d.ID), Title: d.Name,
				Detail: fmt.Sprintf("offline for %.0f minutes", minutes), Value: f64(minutes), Link: link,
			})
		}

		if semver.Valid(d.AgentVersion) && semver.Valid(s.hubVersion) && semver.Compare(d.AgentVersion, s.hubVersion) < 0 {
			items = append(items, Item{
				Kind: KindAgentOutdated, Severity: SeverityInfo, DeviceID: i64(d.ID), Title: d.Name,
				Detail: fmt.Sprintf("agent %s is older than hub %s", d.AgentVersion, s.hubVersion), Link: link,
			})
		}

		for _, l := range s.fresh(d.ID, metricTrafficQuotaPct, nowMS) {
			if l.Value <= 80 {
				continue
			}
			sev := SeverityWarning
			if l.Value > 95 {
				sev = SeverityCritical
			}
			items = append(items, Item{
				Kind: KindTrafficHigh, Severity: sev, DeviceID: i64(d.ID), Title: d.Name,
				Detail: fmt.Sprintf("%.0f%% of the traffic quota used", l.Value), Value: f64(l.Value), Link: link,
			})
		}

		for _, l := range s.fresh(d.ID, metricPkgUpdates, nowMS) {
			if l.Value <= 0 {
				continue
			}
			items = append(items, Item{
				Kind: KindPkgUpdates, Severity: SeverityInfo, DeviceID: i64(d.ID), Title: d.Name,
				Detail: fmt.Sprintf("%.0f package updates available", l.Value), Value: f64(l.Value), Link: link,
			})
		}
	}

	alerts, err := s.src.ListUnackedFiringAlerts(ctx)
	if err != nil {
		return nil, err
	}
	for _, a := range alerts {
		sev := a.Severity
		if _, known := severityRank[sev]; !known {
			sev = SeverityWarning
		}
		var dev *int64
		if a.DeviceID != 0 {
			dev = i64(a.DeviceID)
		}
		items = append(items, Item{
			Kind: KindFiringAlert, Severity: sev, DeviceID: dev,
			Title: a.Title, Detail: a.Detail, Value: a.Value, Link: "/alerts",
		})
	}

	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if severityRank[a.Severity] != severityRank[b.Severity] {
			return severityRank[a.Severity] < severityRank[b.Severity]
		}
		if kindRank[a.Kind] != kindRank[b.Kind] {
			return kindRank[a.Kind] < kindRank[b.Kind]
		}
		if da, db := deref(a.DeviceID), deref(b.DeviceID); da != db {
			return da < db
		}
		return a.Title < b.Title
	})
	return items, nil
}

// fresh returns the device's latest values of metric that were updated
// within staleAfter.
func (s *Service) fresh(deviceID int64, metric string, nowMS int64) []store.Latest {
	var out []store.Latest
	for _, l := range s.src.LatestLabels(deviceID, metric) {
		if nowMS-l.TS <= staleAfter.Milliseconds() {
			out = append(out, l)
		}
	}
	return out
}

// smartItems folds every SMART finding of one disk into one item.
func (s *Service) smartItems(d store.Device, nowMS int64) []Item {
	type finding struct {
		failed  bool
		reasons []string
	}
	byDisk := map[string]*finding{}
	get := func(label string) *finding {
		f := byDisk[label]
		if f == nil {
			f = &finding{}
			byDisk[label] = f
		}
		return f
	}

	for _, l := range s.fresh(d.ID, metricSmartHealth, nowMS) {
		if l.Value == 0 {
			f := get(l.Label)
			f.failed = true
			f.reasons = append(f.reasons, "health check failed")
		}
	}
	counters := []struct{ metric, name string }{
		{metricSmartReallocated, "reallocated sectors"},
		{metricSmartPending, "pending sectors"},
		{metricSmartMediaErrors, "media errors"},
	}
	for _, c := range counters {
		for _, l := range s.fresh(d.ID, c.metric, nowMS) {
			if l.Value > 0 {
				f := get(l.Label)
				f.reasons = append(f.reasons, fmt.Sprintf("%s: %.0f", c.name, l.Value))
			}
		}
	}
	for _, l := range s.fresh(d.ID, metricSmartWear, nowMS) {
		if l.Value > 80 {
			f := get(l.Label)
			f.reasons = append(f.reasons, fmt.Sprintf("wear: %.0f%%", l.Value))
		}
	}

	labels := make([]string, 0, len(byDisk))
	for label := range byDisk {
		labels = append(labels, label)
	}
	sort.Strings(labels)
	items := make([]Item, 0, len(labels))
	for _, label := range labels {
		f := byDisk[label]
		sev := SeverityWarning
		if f.failed {
			sev = SeverityCritical
		}
		items = append(items, Item{
			Kind: KindSmartWarning, Severity: sev, DeviceID: i64(d.ID),
			Title: subject(d.Name, label), Detail: strings.Join(f.reasons, "; "), Link: deviceLink(d.ID),
		})
	}
	return items
}

func subject(device, label string) string {
	if label == "" {
		return device
	}
	return device + ": " + label
}

func deviceLink(id int64) string { return "/devices/" + strconv.FormatInt(id, 10) }

func i64(v int64) *int64     { return &v }
func f64(v float64) *float64 { return &v }

func deref(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}
```

指标名在本包内以字符串常量写出，而不是引用 `proto/metrics` 的常量：那些常量的 Go 标识符由前序计划决定，本计划无法预知。任务 0 第 4 步已确认字符串本身一致。如果 `proto/metrics` 里有对应常量，把这 9 个常量的右值换成对它们的引用。

- [ ] **Step 4: 运行，确认通过**

Run: `go test -tags nowebui ./hub/attention/ -v`
Expected: `TestDaysUntilFull`、`TestItemsBySource`（34 个子测试）、`TestItemFields`、`TestItemsOrder`、`TestItemsCachedFor60Seconds`、`TestItemsNeverNil` 全部 PASS。

- [ ] **Step 5: 提交**

```bash
git add hub/attention/attention.go hub/attention/attention_test.go
git commit -m "feat(attention): compute and cache the needs-attention list"
```

---

### Task 8: attention——`GET /api/v1/attention`

**Files:**
- Create: `hub/attention/routes.go`
- Create: `hub/attention/routes_test.go`

**Interfaces:**
- Consumes:
  - 任务 7：`attention.New(src Source, clk clock.Clock, hubVersion string) *Service`、`(*Service).Items(ctx) ([]Item, int64, error)`、`attention.Item`（JSON 标签 `kind, severity, device_id, title, detail, value, link`）；`*store.Store` 满足 `Source`。
  - `(*api.Server).Handle(pattern string, min auth.Role, h api.HandlerFunc)`，`api.HandlerFunc = func(w http.ResponseWriter, r *http.Request) error`；`api.WriteJSON(w, status int, v any)`；`auth.RoleViewer`。
  - 第 1 期计划 4 的 `hub/hubtest`：`hubtest.New(t testing.TB, tweak ...func(*config.Config)) *hubtest.Env`（字段 `Store`、`Clock`、`Server`）、`(*Env).Do(role auth.Role, method, path string, body any) *hubtest.Response`（自动按 `proto/openapi.yaml` 校验响应）、`hubtest.Response{Status int; Header http.Header; Body []byte}` 与 `(*Response).JSON(v any)`、`hubtest.Anonymous`。
  - 任务 5：`proto/openapi.yaml` 中的 `listAttention` 操作（没有它 `Do` 会判失败）。
  - 本任务在 `routes_test.go` 里自带两个小辅助函数 `decode[T]` 与 `nowMS`（`hubtest` 不提供，也不往 `hubtest` 里加）。
  - `(*store.Store).CreateDevice(ctx, name, group, tokenHash, fingerprint string) (int64, error)`、`(*store.Store).TouchDevice(id int64, tsMS int64)`、`(*store.Store).Flush(ctx) error`。
- Produces: `func (s *Service) RegisterRoutes(srv *api.Server)`，登记 `GET /api/v1/attention`（viewer）。响应体：

```json
{"items": [{"kind": "agent_offline", "severity": "critical", "device_id": 1, "title": "edge-1",
            "detail": "offline for 10 minutes", "value": 10, "link": "/devices/1"}],
 "generated_at": 1790000000000}
```

- [ ] **Step 1: 写失败的测试**

创建 `hub/attention/routes_test.go`：

```go
package attention_test

import (
	"context"
	"net/http"
	"strconv"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/attention"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

type listBody struct {
	Items       []attention.Item `json:"items"`
	GeneratedAt int64            `json:"generated_at"`
}

// decode JSON-decodes the response body into T or fails the test.
func decode[T any](t *testing.T, r *hubtest.Response) T {
	t.Helper()
	var v T
	r.JSON(&v)
	return v
}

func nowMS(env *hubtest.Env) int64 { return env.Clock.Now().UnixMilli() }

func TestAttentionRoute(t *testing.T) {
	env := hubtest.New(t)
	ctx := context.Background()
	id, err := env.Store.CreateDevice(ctx, "edge-1", "", "hash-edge-1", "")
	if err != nil {
		t.Fatalf("create device: %v", err)
	}
	env.Store.TouchDevice(id, nowMS(env)-10*60_000)
	if err := env.Store.Flush(ctx); err != nil {
		t.Fatalf("flush: %v", err)
	}
	attention.New(env.Store, env.Clock, "1.0.0").RegisterRoutes(env.Server)

	rec := env.Do(auth.RoleViewer, http.MethodGet, "/api/v1/attention", nil)
	if rec.Status != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Status, rec.Body)
	}
	body := decode[listBody](t, rec)
	if body.GeneratedAt != nowMS(env) {
		t.Errorf("generated_at = %d, want %d", body.GeneratedAt, nowMS(env))
	}
	var found bool
	for _, it := range body.Items {
		if it.Kind == attention.KindAgentOffline && it.DeviceID != nil && *it.DeviceID == id {
			found = true
			if it.Severity != "critical" || it.Title != "edge-1" || it.Link != "/devices/"+strconv.FormatInt(id, 10) {
				t.Errorf("agent_offline item: %+v", it)
			}
		}
	}
	if !found {
		t.Fatalf("no agent_offline item for device %d in %s", id, rec.Body)
	}
}

func TestAttentionRouteEmptyListIsArray(t *testing.T) {
	env := hubtest.New(t)
	attention.New(env.Store, env.Clock, "1.0.0").RegisterRoutes(env.Server)
	rec := env.Do(auth.RoleViewer, http.MethodGet, "/api/v1/attention", nil)
	// A JSON null would decode to a nil slice; the contract requires [].
	if body := decode[listBody](t, rec); rec.Status != http.StatusOK || body.Items == nil || len(body.Items) != 0 {
		t.Fatalf("status = %d, body %s; want an empty items array", rec.Status, rec.Body)
	}
}

func TestAttentionRouteRequiresLogin(t *testing.T) {
	env := hubtest.New(t)
	attention.New(env.Store, env.Clock, "1.0.0").RegisterRoutes(env.Server)
	if rec := env.Do(hubtest.Anonymous, http.MethodGet, "/api/v1/attention", nil); rec.Status != http.StatusUnauthorized {
		t.Fatalf("anonymous status = %d, want 401", rec.Status)
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/attention/ -run TestAttentionRoute -v`
Expected: 编译失败，含 `RegisterRoutes undefined`。

- [ ] **Step 3: 实现**

创建 `hub/attention/routes.go`：

```go
package attention

import (
	"net/http"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
)

type listResponse struct {
	Items       []Item `json:"items"`
	GeneratedAt int64  `json:"generated_at"`
}

// RegisterRoutes adds GET /api/v1/attention.
func (s *Service) RegisterRoutes(srv *api.Server) {
	srv.Handle("GET /api/v1/attention", auth.RoleViewer, func(w http.ResponseWriter, r *http.Request) error {
		items, at, err := s.Items(r.Context())
		if err != nil {
			return err
		}
		api.WriteJSON(w, http.StatusOK, listResponse{Items: items, GeneratedAt: at})
		return nil
	})
}
```

- [ ] **Step 4: 运行，确认通过**

Run: `go test -tags nowebui ./hub/attention/ -v`
Expected: 全部 PASS，含 `TestAttentionRoute`、`TestAttentionRouteEmptyListIsArray`、`TestAttentionRouteRequiresLogin`。

- [ ] **Step 5: 提交**

```bash
git add hub/attention/routes.go hub/attention/routes_test.go
git commit -m "feat(attention): add GET /api/v1/attention"
```

---

### Task 9: dashboard——布局结构与校验

规格 8.2 的 `layout` JSON 与五种组件。校验规则（规格明确的两条加粗，其余是本计划补全的上下限，见「规格澄清」第 4 条）：

- 顶层只允许 `cols` 和 `widgets`；`cols` 为 1–24；**组件数 ≤ 40**。
- 每个组件只允许 `id, x, y, w, h, type, title, options`；`id` 匹配 `^[A-Za-z0-9_-]{1,32}$` 且在布局内唯一；`x ≥ 0`、`0 ≤ y ≤ 1000`、`w ≥ 1`、`1 ≤ h ≤ 50`；**`x + w ≤ cols`**；`title` 不超过 100 个字符。
- `type` 必须是 `chart`、`stat`、`status_list`、`alert_list`、`text` 之一；`options` 必填，且只允许该类型定义的字段：

| type | options 字段 |
|---|---|
| `chart` | `devices`：1–20 个正整数设备 ID；`metric`：合法指标名；`label`：≤ 128 字符；`range`：`1h`/`6h`/`24h`/`7d`/`30d`/`1y`；`stat`：`avg`/`max` |
| `stat` | `device`：正整数；`metric`；`label` |
| `status_list` | `group`：≤ 64 字符，空表示全部分组；`show`：`devices`/`probes` |
| `alert_list` | `state`：`firing`/`resolved`/`all`；`limit`：1–50 |
| `text` | `text`：≤ 4000 字符的纯文本 |

不校验引用的设备是否存在（设备之后可能被删除，界面负责显示缺失）。校验通过后返回重新编码的规范 JSON 存库。

**Files:**
- Create: `hub/dashboard/layout.go`
- Create: `hub/dashboard/layout_test.go`

**Interfaces:**
- Consumes: `validate.MetricName(s string) bool`（`github.com/tsix2019/omniviewplus/proto/validate`）。
- Produces:

```go
const MaxWidgets = 40
const (
	TypeChart      = "chart"
	TypeStat       = "stat"
	TypeStatusList = "status_list"
	TypeAlertList  = "alert_list"
	TypeText       = "text"
)
type Layout struct {
	Cols    int      `json:"cols"`
	Widgets []Widget `json:"widgets"`
}
type Widget struct {
	ID      string          `json:"id"`
	X       int             `json:"x"`
	Y       int             `json:"y"`
	W       int             `json:"w"`
	H       int             `json:"h"`
	Type    string          `json:"type"`
	Title   string          `json:"title"`
	Options json.RawMessage `json:"options"`
}
type ChartOptions struct {
	Devices []int64 `json:"devices"`
	Metric  string  `json:"metric"`
	Label   string  `json:"label"`
	Range   string  `json:"range"`
	Stat    string  `json:"stat"`
}
type StatOptions struct {
	Device int64  `json:"device"`
	Metric string `json:"metric"`
	Label  string `json:"label"`
}
type StatusListOptions struct {
	Group string `json:"group"`
	Show  string `json:"show"`
}
type AlertListOptions struct {
	State string `json:"state"`
	Limit int    `json:"limit"`
}
type TextOptions struct {
	Text string `json:"text"`
}
// Normalize validates raw layout JSON and returns its canonical encoding.
// The error message names the offending field, e.g. "widgets[2].options: range: ...".
func Normalize(raw []byte) (string, error)
```

- [ ] **Step 1: 写失败的测试**

创建 `hub/dashboard/layout_test.go`：

```go
package dashboard

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// specExample is the layout from the phase 2 spec, section 8.2, plus a
// text widget.
const specExample = `{"cols": 12, "widgets": [
  {"id": "w1", "x": 0, "y": 0, "w": 6, "h": 4, "type": "chart",
   "title": "CPU", "options": {"devices": [1, 2], "metric": "cpu.usage", "label": "", "range": "24h", "stat": "avg"}},
  {"id": "w2", "x": 6, "y": 0, "w": 3, "h": 2, "type": "stat",
   "title": "", "options": {"device": 1, "metric": "mem.usage", "label": ""}},
  {"id": "w3", "x": 6, "y": 2, "w": 6, "h": 4, "type": "status_list",
   "title": "", "options": {"group": "", "show": "devices"}},
  {"id": "w4", "x": 0, "y": 4, "w": 6, "h": 4, "type": "alert_list",
   "title": "", "options": {"state": "firing", "limit": 10}},
  {"id": "w5", "x": 0, "y": 8, "w": 12, "h": 1, "type": "text",
   "title": "Notes", "options": {"text": "On call: see the wiki."}}
]}`

func TestNormalizeAcceptsSpecExample(t *testing.T) {
	out, err := Normalize([]byte(specExample))
	if err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	var l Layout
	if err := json.Unmarshal([]byte(out), &l); err != nil {
		t.Fatalf("canonical form is not JSON: %v", err)
	}
	if l.Cols != 12 || len(l.Widgets) != 5 || l.Widgets[0].Type != TypeChart || l.Widgets[4].Type != TypeText {
		t.Fatalf("unexpected layout: %+v", l)
	}
	var chart ChartOptions
	if err := json.Unmarshal(l.Widgets[0].Options, &chart); err != nil || len(chart.Devices) != 2 || chart.Range != "24h" {
		t.Fatalf("chart options: %+v, %v", chart, err)
	}
	again, err := Normalize([]byte(out))
	if err != nil || again != out {
		t.Fatalf("canonical form is not stable:\n%s\n%s\n%v", out, again, err)
	}
}

func TestNormalizeEmptyLayout(t *testing.T) {
	out, err := Normalize([]byte(`{"cols": 12, "widgets": []}`))
	if err != nil || out != `{"cols":12,"widgets":[]}` {
		t.Fatalf("out = %s, err = %v", out, err)
	}
	// A missing widgets key is stored as an empty array, never null.
	out, err = Normalize([]byte(`{"cols": 12}`))
	if err != nil || out != `{"cols":12,"widgets":[]}` {
		t.Fatalf("out = %s, err = %v", out, err)
	}
}

// widget returns a one-widget layout with the given widget JSON.
func widget(w string) string { return `{"cols": 12, "widgets": [` + w + `]}` }

func manyWidgets(n int) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = fmt.Sprintf(`{"id":"w%d","x":0,"y":%d,"w":1,"h":1,"type":"text","title":"","options":{"text":""}}`, i, i)
	}
	return `{"cols": 12, "widgets": [` + strings.Join(parts, ",") + `]}`
}

func TestNormalizeLimits(t *testing.T) {
	if _, err := Normalize([]byte(manyWidgets(40))); err != nil {
		t.Fatalf("40 widgets rejected: %v", err)
	}
	if _, err := Normalize([]byte(manyWidgets(41))); err == nil || !strings.Contains(err.Error(), "at most 40") {
		t.Fatalf("41 widgets: err = %v", err)
	}
	fits := widget(`{"id":"a","x":6,"y":0,"w":6,"h":1,"type":"text","title":"","options":{"text":""}}`)
	if _, err := Normalize([]byte(fits)); err != nil {
		t.Fatalf("x + w == cols rejected: %v", err)
	}
}

func TestNormalizeRejects(t *testing.T) {
	const text = `"type":"text","title":"","options":{"text":""}`
	cases := []struct {
		name    string
		layout  string
		wantErr string
	}{
		{"not json", `{`, "layout"},
		{"unknown top-level field", `{"cols": 12, "widgets": [], "rows": 3}`, "layout"},
		{"trailing data", `{"cols": 12, "widgets": []} {}`, "layout"},
		{"cols zero", `{"cols": 0, "widgets": []}`, "cols"},
		{"cols too large", `{"cols": 25, "widgets": []}`, "cols"},
		{"x + w exceeds cols", widget(`{"id":"a","x":7,"y":0,"w":6,"h":1,` + text + `}`), "widgets[0]: x + w"},
		{"negative x", widget(`{"id":"a","x":-1,"y":0,"w":6,"h":1,` + text + `}`), "widgets[0]"},
		{"zero width", widget(`{"id":"a","x":0,"y":0,"w":0,"h":1,` + text + `}`), "widgets[0]"},
		{"zero height", widget(`{"id":"a","x":0,"y":0,"w":1,"h":0,` + text + `}`), "widgets[0]"},
		{"height too large", widget(`{"id":"a","x":0,"y":0,"w":1,"h":51,` + text + `}`), "widgets[0]"},
		{"row too large", widget(`{"id":"a","x":0,"y":1001,"w":1,"h":1,` + text + `}`), "widgets[0]"},
		{"empty id", widget(`{"id":"","x":0,"y":0,"w":1,"h":1,` + text + `}`), "widgets[0].id"},
		{"id with a space", widget(`{"id":"a b","x":0,"y":0,"w":1,"h":1,` + text + `}`), "widgets[0].id"},
		{"duplicate id", `{"cols": 12, "widgets": [{"id":"a","x":0,"y":0,"w":1,"h":1,` + text + `},{"id":"a","x":1,"y":0,"w":1,"h":1,` + text + `}]}`, "widgets[1].id"},
		{"title too long", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"text","title":"` + strings.Repeat("t", 101) + `","options":{"text":""}}`), "widgets[0].title"},
		{"unknown widget field", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"z":1,` + text + `}`), "layout"},
		{"unknown type", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"iframe","title":"","options":{}}`), "widgets[0].type"},
		{"missing options", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"text","title":""}`), "widgets[0].options"},
		{"null options", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"text","title":"","options":null}`), "widgets[0].options"},
		{"unknown option field", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"text","title":"","options":{"text":"","html":"<b>"}}`), "widgets[0].options"},
		{"text too long", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"text","title":"","options":{"text":"` + strings.Repeat("t", 4001) + `"}}`), "text"},
		{"chart without devices", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"chart","title":"","options":{"devices":[],"metric":"cpu.usage","label":"","range":"24h","stat":"avg"}}`), "devices"},
		{"chart with 21 devices", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"chart","title":"","options":{"devices":[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20,21],"metric":"cpu.usage","label":"","range":"24h","stat":"avg"}}`), "devices"},
		{"chart with device id 0", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"chart","title":"","options":{"devices":[0],"metric":"cpu.usage","label":"","range":"24h","stat":"avg"}}`), "devices"},
		{"chart with a bad metric", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"chart","title":"","options":{"devices":[1],"metric":"CPU Usage","label":"","range":"24h","stat":"avg"}}`), "metric"},
		{"chart with a bad range", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"chart","title":"","options":{"devices":[1],"metric":"cpu.usage","label":"","range":"2h","stat":"avg"}}`), "range"},
		{"chart with a bad stat", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"chart","title":"","options":{"devices":[1],"metric":"cpu.usage","label":"","range":"24h","stat":"p99"}}`), "stat"},
		{"chart with a long label", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"chart","title":"","options":{"devices":[1],"metric":"cpu.usage","label":"` + strings.Repeat("l", 129) + `","range":"24h","stat":"avg"}}`), "label"},
		{"stat without a device", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"stat","title":"","options":{"metric":"mem.usage","label":""}}`), "device"},
		{"stat with chart options", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"stat","title":"","options":{"devices":[1],"metric":"cpu.usage","label":"","range":"24h","stat":"avg"}}`), "widgets[0].options"},
		{"status list with a bad show", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"status_list","title":"","options":{"group":"","show":"alerts"}}`), "show"},
		{"status list with a long group", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"status_list","title":"","options":{"group":"` + strings.Repeat("g", 65) + `","show":"devices"}}`), "group"},
		{"alert list with a bad state", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"alert_list","title":"","options":{"state":"open","limit":10}}`), "state"},
		{"alert list with limit 0", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"alert_list","title":"","options":{"state":"firing","limit":0}}`), "limit"},
		{"alert list with limit 51", widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"alert_list","title":"","options":{"state":"firing","limit":51}}`), "limit"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Normalize([]byte(tc.layout))
			if err == nil {
				t.Fatalf("accepted an invalid layout")
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %q, want it to mention %q", err, tc.wantErr)
			}
		})
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/dashboard/ -v`
Expected: 编译失败，含 `undefined: Normalize`。

- [ ] **Step 3: 实现**

创建 `hub/dashboard/layout.go`：

```go
// Package dashboard validates custom dashboard layouts and serves the
// dashboard routes.
package dashboard

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/proto/validate"
)

const (
	MaxWidgets = 40
	maxCols    = 24
	maxRow     = 1000
	maxHeight  = 50
	maxTitle   = 100
)

const (
	TypeChart      = "chart"
	TypeStat       = "stat"
	TypeStatusList = "status_list"
	TypeAlertList  = "alert_list"
	TypeText       = "text"
)

var (
	widgetIDRe  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)
	chartRanges = []string{"1h", "6h", "24h", "7d", "30d", "1y"}
	chartStats  = []string{"avg", "max"}
	listShows   = []string{"devices", "probes"}
	alertStates = []string{"firing", "resolved", "all"}
)

type Layout struct {
	Cols    int      `json:"cols"`
	Widgets []Widget `json:"widgets"`
}

type Widget struct {
	ID      string          `json:"id"`
	X       int             `json:"x"`
	Y       int             `json:"y"`
	W       int             `json:"w"`
	H       int             `json:"h"`
	Type    string          `json:"type"`
	Title   string          `json:"title"`
	Options json.RawMessage `json:"options"`
}

type ChartOptions struct {
	Devices []int64 `json:"devices"`
	Metric  string  `json:"metric"`
	Label   string  `json:"label"`
	Range   string  `json:"range"`
	Stat    string  `json:"stat"`
}

type StatOptions struct {
	Device int64  `json:"device"`
	Metric string `json:"metric"`
	Label  string `json:"label"`
}

type StatusListOptions struct {
	Group string `json:"group"`
	Show  string `json:"show"`
}

type AlertListOptions struct {
	State string `json:"state"`
	Limit int    `json:"limit"`
}

type TextOptions struct {
	Text string `json:"text"`
}

// Normalize validates raw layout JSON and returns its canonical encoding.
func Normalize(raw []byte) (string, error) {
	var l Layout
	if err := strictDecode(raw, &l); err != nil {
		return "", fmt.Errorf("layout: %w", err)
	}
	if l.Cols < 1 || l.Cols > maxCols {
		return "", fmt.Errorf("cols: must be between 1 and %d", maxCols)
	}
	if len(l.Widgets) > MaxWidgets {
		return "", fmt.Errorf("widgets: at most %d widgets", MaxWidgets)
	}
	if l.Widgets == nil {
		l.Widgets = []Widget{}
	}
	seen := make(map[string]bool, len(l.Widgets))
	for i := range l.Widgets {
		w := &l.Widgets[i]
		at := fmt.Sprintf("widgets[%d]", i)
		if !widgetIDRe.MatchString(w.ID) {
			return "", fmt.Errorf("%s.id: must match %s", at, widgetIDRe)
		}
		if seen[w.ID] {
			return "", fmt.Errorf("%s.id: duplicate id %q", at, w.ID)
		}
		seen[w.ID] = true
		if w.X < 0 || w.Y < 0 || w.Y > maxRow || w.W < 1 || w.H < 1 || w.H > maxHeight {
			return "", fmt.Errorf("%s: need x >= 0, 0 <= y <= %d, w >= 1, 1 <= h <= %d", at, maxRow, maxHeight)
		}
		if w.X+w.W > l.Cols {
			return "", fmt.Errorf("%s: x + w must not exceed cols (%d)", at, l.Cols)
		}
		if utf8.RuneCountInString(w.Title) > maxTitle {
			return "", fmt.Errorf("%s.title: at most %d characters", at, maxTitle)
		}
		opts, err := normalizeOptions(w.Type, w.Options)
		if err != nil {
			return "", fmt.Errorf("%s.%w", at, err)
		}
		w.Options = opts
	}
	out, err := json.Marshal(l)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// normalizeOptions checks options against the shape for typ and returns
// them re-encoded. Errors start with "type: " or "options: ".
func normalizeOptions(typ string, raw json.RawMessage) (json.RawMessage, error) {
	var opts interface{ check() error }
	switch typ {
	case TypeChart:
		opts = &ChartOptions{}
	case TypeStat:
		opts = &StatOptions{}
	case TypeStatusList:
		opts = &StatusListOptions{}
	case TypeAlertList:
		opts = &AlertListOptions{}
	case TypeText:
		opts = &TextOptions{}
	default:
		return nil, fmt.Errorf("type: unknown widget type %q", typ)
	}
	if len(raw) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return nil, errors.New("options: required")
	}
	if err := strictDecode(raw, opts); err != nil {
		return nil, fmt.Errorf("options: %w", err)
	}
	if err := opts.check(); err != nil {
		return nil, fmt.Errorf("options: %w", err)
	}
	return json.Marshal(opts)
}

func (o *ChartOptions) check() error {
	if len(o.Devices) < 1 || len(o.Devices) > 20 {
		return errors.New("devices: need 1 to 20 device ids")
	}
	for _, id := range o.Devices {
		if id < 1 {
			return errors.New("devices: ids must be positive")
		}
	}
	if err := checkSeries(o.Metric, o.Label); err != nil {
		return err
	}
	if !slices.Contains(chartRanges, o.Range) {
		return fmt.Errorf("range: must be one of %v", chartRanges)
	}
	if !slices.Contains(chartStats, o.Stat) {
		return fmt.Errorf("stat: must be one of %v", chartStats)
	}
	return nil
}

func (o *StatOptions) check() error {
	if o.Device < 1 {
		return errors.New("device: must be a positive device id")
	}
	return checkSeries(o.Metric, o.Label)
}

func (o *StatusListOptions) check() error {
	if utf8.RuneCountInString(o.Group) > 64 {
		return errors.New("group: at most 64 characters")
	}
	if !slices.Contains(listShows, o.Show) {
		return fmt.Errorf("show: must be one of %v", listShows)
	}
	return nil
}

func (o *AlertListOptions) check() error {
	if !slices.Contains(alertStates, o.State) {
		return fmt.Errorf("state: must be one of %v", alertStates)
	}
	if o.Limit < 1 || o.Limit > 50 {
		return errors.New("limit: must be between 1 and 50")
	}
	return nil
}

func (o *TextOptions) check() error {
	if utf8.RuneCountInString(o.Text) > 4000 {
		return errors.New("text: at most 4000 characters")
	}
	return nil
}

func checkSeries(metric, label string) error {
	if !validate.MetricName(metric) {
		return errors.New("metric: not a valid metric name")
	}
	if utf8.RuneCountInString(label) > 128 {
		return errors.New("label: at most 128 characters")
	}
	return nil
}

// strictDecode decodes exactly one JSON value and rejects unknown fields
// and trailing data.
func strictDecode(raw []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("unexpected data after the JSON value")
	}
	return nil
}
```

- [ ] **Step 4: 运行，确认通过**

Run: `go test -tags nowebui ./hub/dashboard/ -v`
Expected: `TestNormalizeAcceptsSpecExample`、`TestNormalizeEmptyLayout`、`TestNormalizeLimits`、`TestNormalizeRejects`（35 个子测试）全部 PASS。

- [ ] **Step 5: 提交**

```bash
git add hub/dashboard/layout.go hub/dashboard/layout_test.go
git commit -m "feat(dashboard): validate dashboard layouts"
```

---

### Task 10: dashboard——路由与归属/共享规则

规则（规格 6 节 `dashboards.shared` 注释与 8.2；边界见「规格澄清」第 5 条）：

- 任何已登录用户（含 viewer）都能创建看板，创建者即所有者；每个用户最多 50 个看板。
- 可见：所有者、管理员，或看板 `shared=1`。不可见的看板一律按不存在处理（404），不暴露其存在。
- 可改、可删：所有者和管理员。对「看得见但不能改」的共享看板返回 403。
- 所有者可自行设置 `shared`。管理员修改他人看板不改变所有者。
- `name` 去首尾空白后 1–80 个字符。

**Files:**
- Create: `hub/dashboard/routes.go`
- Create: `hub/dashboard/routes_test.go`

**Interfaces:**
- Consumes:
  - 任务 9：`dashboard.Normalize(raw []byte) (string, error)`。
  - 任务 2：`store.Dashboard{ID int64; Name string; OwnerID int64; OwnerName string; Shared bool; Layout string; CreatedAt, UpdatedAt int64}`；`(*store.Store).CreateDashboard(ctx, d *store.Dashboard, nowMS int64) (int64, error)`、`GetDashboard(ctx, id int64) (*store.Dashboard, error)`（`store.ErrNotFound`）、`ListDashboards(ctx, userID int64, all bool) ([]store.Dashboard, error)`、`UpdateDashboard(ctx, id int64, name string, shared bool, layout string, nowMS int64) error`、`DeleteDashboard(ctx, id int64) error`、`CountDashboardsByOwner(ctx, ownerID int64) (int, error)`。
  - `(*api.Server).Handle(pattern string, min auth.Role, h api.HandlerFunc)`、`api.WriteJSON(w, status int, v any)`、`api.Error(status int, code, message string) error`、`api.DecodeJSON(r *http.Request, v any) error`、`(*api.Server).Audit(r *http.Request, action, target string, detail any)`。
  - `auth.FromContext(ctx) (*auth.Principal, bool)`，`auth.Principal{UserID int64; Username string; Role auth.Role}`，`auth.RoleViewer`、`auth.RoleAdmin`。
  - `clock.Clock`。
  - 第 1 期计划 4 的 `hub/hubtest`：`hubtest.New(t) *hubtest.Env`（字段 `Store`、`Clock`、`Server`）、`(*Env).Do/DoRaw(role auth.Role, method, path string, body any) *hubtest.Response`、`(*Env).UserID(role auth.Role) int64`、`hubtest.Anonymous`。环境里固定有三个用户，用户名就是角色名：`admin`、`operator`、`viewer`。测试以 `viewer` 为所有者，以 `operator` 充当「既不是所有者也不是管理员的其他用户」，不再另建用户。
  - 任务 5：`proto/openapi.yaml` 中的五个看板操作。
  - 本任务在 `routes_test.go` 里自带辅助函数 `decode[T]` 与 `nowMS`。
- Produces:

```go
const MaxPerOwner = 50
// RegisterRoutes adds GET/POST /api/v1/dashboards and GET/PUT/DELETE /api/v1/dashboards/{id}.
func RegisterRoutes(srv *api.Server, st *store.Store, clk clock.Clock)
```

请求体（POST、PUT 相同）：`{"name": "Main", "shared": false, "layout": {"cols": 12, "widgets": [...]}}`。
响应对象：`{"id": 1, "name": "Main", "owner_id": 3, "owner_name": "viewer", "shared": false, "can_edit": true, "layout": {...}, "created_at": 1790000000000, "updated_at": 1790000000000}`。列表：`{"items": [对象...], "next_cursor": null}`（不分页，`next_cursor` 恒为 `null`）。删除：204 无响应体。审计动作：`dashboard.create`、`dashboard.update`、`dashboard.delete`。

- [ ] **Step 1: 写失败的测试**

创建 `hub/dashboard/routes_test.go`：

```go
package dashboard_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/dashboard"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

const validLayout = `{"cols":12,"widgets":[{"id":"w1","x":0,"y":0,"w":6,"h":4,"type":"chart","title":"CPU",` +
	`"options":{"devices":[1,2],"metric":"cpu.usage","label":"","range":"24h","stat":"avg"}}]}`

type dash struct {
	ID        int64           `json:"id"`
	Name      string          `json:"name"`
	OwnerID   int64           `json:"owner_id"`
	OwnerName string          `json:"owner_name"`
	Shared    bool            `json:"shared"`
	CanEdit   bool            `json:"can_edit"`
	Layout    json.RawMessage `json:"layout"`
	CreatedAt int64           `json:"created_at"`
	UpdatedAt int64           `json:"updated_at"`
}

type dashList struct {
	Items      []dash  `json:"items"`
	NextCursor *string `json:"next_cursor"` // always null: not paginated
}

func input(name string, shared bool, layout string) map[string]any {
	return map[string]any{"name": name, "shared": shared, "layout": json.RawMessage(layout)}
}

// sameJSON compares two JSON documents ignoring whitespace.
func sameJSON(t *testing.T, got json.RawMessage, want string) bool {
	t.Helper()
	var a, b any
	if err := json.Unmarshal(got, &a); err != nil {
		t.Fatalf("got is not JSON: %v", err)
	}
	if err := json.Unmarshal([]byte(want), &b); err != nil {
		t.Fatalf("want is not JSON: %v", err)
	}
	return reflect.DeepEqual(a, b)
}

// The tests create dashboards as the viewer. other is a signed-in user who
// is neither the owner nor an admin.
const (
	owner = auth.RoleViewer
	other = auth.RoleOperator
)

// decode JSON-decodes the response body into T or fails the test.
func decode[T any](t *testing.T, r *hubtest.Response) T {
	t.Helper()
	var v T
	r.JSON(&v)
	return v
}

func nowMS(env *hubtest.Env) int64 { return env.Clock.Now().UnixMilli() }

// setup returns an environment with the dashboard routes registered.
func setup(t *testing.T) *hubtest.Env {
	t.Helper()
	env := hubtest.New(t)
	dashboard.RegisterRoutes(env.Server, env.Store, env.Clock)
	return env
}

func create(t *testing.T, env *hubtest.Env, role auth.Role, name string, shared bool) dash {
	t.Helper()
	rec := env.Do(role, http.MethodPost, "/api/v1/dashboards", input(name, shared, validLayout))
	if rec.Status != http.StatusCreated {
		t.Fatalf("create %s: status %d, body %s", name, rec.Status, rec.Body)
	}
	return decode[dash](t, rec)
}

func path(id int64) string { return fmt.Sprintf("/api/v1/dashboards/%d", id) }

func TestDashboardLifecycle(t *testing.T) {
	env := setup(t)

	d := create(t, env, owner, "  Main  ", false)
	if d.Name != "Main" || d.OwnerID != env.UserID(owner) || d.OwnerName != "viewer" || d.Shared || !d.CanEdit ||
		!sameJSON(t, d.Layout, validLayout) || d.CreatedAt != nowMS(env) || d.UpdatedAt != nowMS(env) {
		t.Fatalf("created: %+v", d)
	}

	rec := env.Do(owner, http.MethodGet, path(d.ID), nil)
	if rec.Status != http.StatusOK || decode[dash](t, rec).Name != "Main" {
		t.Fatalf("get: %d %s", rec.Status, rec.Body)
	}
	rec = env.Do(owner, http.MethodGet, "/api/v1/dashboards", nil)
	if list := decode[dashList](t, rec); rec.Status != http.StatusOK || len(list.Items) != 1 || list.Items[0].ID != d.ID ||
		list.NextCursor != nil || !strings.Contains(string(rec.Body), `"next_cursor":null`) {
		t.Fatalf("list: %d %s", rec.Status, rec.Body)
	}

	rec = env.Do(owner, http.MethodPut, path(d.ID), input("Renamed", true, `{"cols":6,"widgets":[]}`))
	if rec.Status != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Status, rec.Body)
	}
	if u := decode[dash](t, rec); u.Name != "Renamed" || !u.Shared || !sameJSON(t, u.Layout, `{"cols":6,"widgets":[]}`) {
		t.Fatalf("updated: %+v", u)
	}

	if rec = env.Do(owner, http.MethodDelete, path(d.ID), nil); rec.Status != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Status, rec.Body)
	}
	if rec = env.Do(owner, http.MethodGet, path(d.ID), nil); rec.Status != http.StatusNotFound {
		t.Fatalf("get after delete: %d", rec.Status)
	}
}

func TestDashboardPrivateIsHiddenFromOthers(t *testing.T) {
	env := setup(t)
	d := create(t, env, owner, "Private", false)

	// A higher role does not help: only the owner and admins see it.
	if rec := env.Do(other, http.MethodGet, path(d.ID), nil); rec.Status != http.StatusNotFound {
		t.Errorf("other GET = %d, want 404", rec.Status)
	}
	if rec := env.Do(other, http.MethodPut, path(d.ID), input("x", false, validLayout)); rec.Status != http.StatusNotFound {
		t.Errorf("other PUT = %d, want 404", rec.Status)
	}
	if rec := env.Do(other, http.MethodDelete, path(d.ID), nil); rec.Status != http.StatusNotFound {
		t.Errorf("other DELETE = %d, want 404", rec.Status)
	}
	if list := decode[dashList](t, env.Do(other, http.MethodGet, "/api/v1/dashboards", nil)); len(list.Items) != 0 {
		t.Errorf("other lists %d dashboards, want 0", len(list.Items))
	}

	// Admins see and may change every dashboard.
	rec := env.Do(auth.RoleAdmin, http.MethodGet, path(d.ID), nil)
	if rec.Status != http.StatusOK || !decode[dash](t, rec).CanEdit {
		t.Fatalf("admin GET: %d %s", rec.Status, rec.Body)
	}
	rec = env.Do(auth.RoleAdmin, http.MethodGet, "/api/v1/dashboards", nil)
	if list := decode[dashList](t, rec); len(list.Items) != 1 {
		t.Fatalf("admin lists %d dashboards, want 1", len(list.Items))
	}
}

func TestDashboardSharedIsReadOnlyForOthers(t *testing.T) {
	env := setup(t)
	d := create(t, env, owner, "Shared", true)

	rec := env.Do(other, http.MethodGet, path(d.ID), nil)
	if rec.Status != http.StatusOK {
		t.Fatalf("other GET: %d %s", rec.Status, rec.Body)
	}
	if got := decode[dash](t, rec); got.CanEdit || got.OwnerName != "viewer" {
		t.Fatalf("other sees: %+v", got)
	}
	rec = env.Do(other, http.MethodGet, "/api/v1/dashboards", nil)
	if list := decode[dashList](t, rec); len(list.Items) != 1 || list.Items[0].CanEdit {
		t.Fatalf("other list: %s", rec.Body)
	}
	if rec = env.Do(other, http.MethodPut, path(d.ID), input("Hijacked", true, validLayout)); rec.Status != http.StatusForbidden {
		t.Fatalf("other PUT = %d, want 403", rec.Status)
	}
	if rec = env.Do(other, http.MethodDelete, path(d.ID), nil); rec.Status != http.StatusForbidden {
		t.Fatalf("other DELETE = %d, want 403", rec.Status)
	}

	// An admin edit keeps the original owner.
	rec = env.Do(auth.RoleAdmin, http.MethodPut, path(d.ID), input("Fixed by admin", true, validLayout))
	if rec.Status != http.StatusOK {
		t.Fatalf("admin PUT: %d %s", rec.Status, rec.Body)
	}
	if got := decode[dash](t, rec); got.Name != "Fixed by admin" || got.OwnerID != env.UserID(owner) {
		t.Fatalf("after admin edit: %+v", got)
	}
}

func TestDashboardValidation(t *testing.T) {
	env := setup(t)
	d := create(t, env, owner, "Main", false)

	cases := []struct {
		name string
		body any
	}{
		{"empty name", input("   ", false, validLayout)},
		{"name too long", input(strings.Repeat("n", 81), false, validLayout)},
		{"widget wider than the grid", input("x", false, `{"cols":12,"widgets":[{"id":"a","x":8,"y":0,"w":6,"h":1,"type":"text","title":"","options":{"text":""}}]}`)},
		{"unknown widget type", input("x", false, `{"cols":12,"widgets":[{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"iframe","title":"","options":{}}]}`)},
		{"missing layout", map[string]any{"name": "x", "shared": false}},
		{"unknown field", map[string]any{"name": "x", "shared": false, "layout": json.RawMessage(validLayout), "owner_id": 1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if rec := env.Do(owner, http.MethodPost, "/api/v1/dashboards", tc.body); rec.Status != http.StatusBadRequest {
				t.Errorf("POST = %d, want 400; body %s", rec.Status, rec.Body)
			}
			if rec := env.Do(owner, http.MethodPut, path(d.ID), tc.body); rec.Status != http.StatusBadRequest {
				t.Errorf("PUT = %d, want 400; body %s", rec.Status, rec.Body)
			}
		})
	}
}

func TestDashboardUnknownID(t *testing.T) {
	env := setup(t)
	for _, p := range []string{"/api/v1/dashboards/999", "/api/v1/dashboards/abc"} {
		if rec := env.DoRaw(auth.RoleAdmin, http.MethodGet, p, nil); rec.Status != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", p, rec.Status)
		}
	}
}

func TestDashboardRequiresLogin(t *testing.T) {
	env := setup(t)
	d := create(t, env, owner, "Main", true)
	calls := []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/api/v1/dashboards", nil},
		{http.MethodPost, "/api/v1/dashboards", input("x", false, validLayout)},
		{http.MethodGet, path(d.ID), nil},
		{http.MethodPut, path(d.ID), input("x", false, validLayout)},
		{http.MethodDelete, path(d.ID), nil},
	}
	for _, c := range calls {
		if rec := env.Do(hubtest.Anonymous, c.method, c.path, c.body); rec.Status != http.StatusUnauthorized {
			t.Errorf("anonymous %s %s = %d, want 401", c.method, c.path, rec.Status)
		}
	}
}

func TestDashboardLimitPerOwner(t *testing.T) {
	env := setup(t)
	for i := 0; i < dashboard.MaxPerOwner; i++ {
		create(t, env, owner, fmt.Sprintf("d%d", i), false)
	}
	if rec := env.Do(owner, http.MethodPost, "/api/v1/dashboards", input("one too many", false, validLayout)); rec.Status != http.StatusConflict {
		t.Fatalf("51st dashboard = %d, want 409", rec.Status)
	}
	// The limit is per owner.
	create(t, env, other, "mine", false)
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/dashboard/ -run TestDashboard -v`
Expected: 编译失败，含 `undefined: dashboard.RegisterRoutes` 和 `undefined: dashboard.MaxPerOwner`。

- [ ] **Step 3: 实现**

创建 `hub/dashboard/routes.go`：

```go
package dashboard

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// MaxPerOwner is how many dashboards one user may own.
const MaxPerOwner = 50

const maxName = 80

type handler struct {
	srv *api.Server
	st  *store.Store
	clk clock.Clock
}

// RegisterRoutes adds the dashboard routes. Every signed-in user may
// create dashboards, so the minimum role is viewer throughout; ownership
// is checked per dashboard.
func RegisterRoutes(srv *api.Server, st *store.Store, clk clock.Clock) {
	h := &handler{srv: srv, st: st, clk: clk}
	srv.Handle("GET /api/v1/dashboards", auth.RoleViewer, h.list)
	srv.Handle("POST /api/v1/dashboards", auth.RoleViewer, h.create)
	srv.Handle("GET /api/v1/dashboards/{id}", auth.RoleViewer, h.get)
	srv.Handle("PUT /api/v1/dashboards/{id}", auth.RoleViewer, h.update)
	srv.Handle("DELETE /api/v1/dashboards/{id}", auth.RoleViewer, h.delete)
}

type dashboardJSON struct {
	ID        int64           `json:"id"`
	Name      string          `json:"name"`
	OwnerID   int64           `json:"owner_id"`
	OwnerName string          `json:"owner_name"`
	Shared    bool            `json:"shared"`
	CanEdit   bool            `json:"can_edit"`
	Layout    json.RawMessage `json:"layout"`
	CreatedAt int64           `json:"created_at"`
	UpdatedAt int64           `json:"updated_at"`
}

// listJSON is the list envelope. The list is not paginated, so NextCursor
// stays nil and encodes as "next_cursor": null (phase-1 spec 19.3).
type listJSON struct {
	Items      []dashboardJSON `json:"items"`
	NextCursor *string         `json:"next_cursor"`
}

type inputJSON struct {
	Name   string          `json:"name"`
	Shared bool            `json:"shared"`
	Layout json.RawMessage `json:"layout"`
}

func canEdit(p *auth.Principal, d *store.Dashboard) bool {
	return p.Role == auth.RoleAdmin || d.OwnerID == p.UserID
}

func canSee(p *auth.Principal, d *store.Dashboard) bool {
	return d.Shared || canEdit(p, d)
}

func toJSON(d *store.Dashboard, p *auth.Principal) dashboardJSON {
	return dashboardJSON{
		ID: d.ID, Name: d.Name, OwnerID: d.OwnerID, OwnerName: d.OwnerName, Shared: d.Shared,
		CanEdit: canEdit(p, d), Layout: json.RawMessage(d.Layout), CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt,
	}
}

var errNotFound = api.Error(http.StatusNotFound, "not_found", "dashboard not found")

func principal(r *http.Request) (*auth.Principal, error) {
	p, ok := auth.FromContext(r.Context())
	if !ok {
		return nil, api.Error(http.StatusUnauthorized, "unauthorized", "authentication required")
	}
	return p, nil
}

// decode reads and validates a request body, returning the trimmed name
// and the canonical layout.
func decode(r *http.Request) (name string, shared bool, layout string, err error) {
	var in inputJSON
	if err := api.DecodeJSON(r, &in); err != nil {
		return "", false, "", err
	}
	name = strings.TrimSpace(in.Name)
	if n := utf8.RuneCountInString(name); n < 1 || n > maxName {
		return "", false, "", api.Error(http.StatusBadRequest, "bad_request", fmt.Sprintf("name: need 1 to %d characters", maxName))
	}
	layout, err = Normalize(in.Layout)
	if err != nil {
		return "", false, "", api.Error(http.StatusBadRequest, "bad_request", err.Error())
	}
	return name, in.Shared, layout, nil
}

// visible loads the dashboard named in the path and hides it (404) from
// callers who may not see it.
func (h *handler) visible(r *http.Request) (*store.Dashboard, *auth.Principal, error) {
	p, err := principal(r)
	if err != nil {
		return nil, nil, err
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return nil, nil, errNotFound
	}
	d, err := h.st.GetDashboard(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil, errNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	if !canSee(p, d) {
		return nil, nil, errNotFound
	}
	return d, p, nil
}

// editable is visible plus the owner-or-admin check.
func (h *handler) editable(r *http.Request) (*store.Dashboard, *auth.Principal, error) {
	d, p, err := h.visible(r)
	if err != nil {
		return nil, nil, err
	}
	if !canEdit(p, d) {
		return nil, nil, api.Error(http.StatusForbidden, "forbidden", "only the owner or an admin can change this dashboard")
	}
	return d, p, nil
}

func (h *handler) list(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	ds, err := h.st.ListDashboards(r.Context(), p.UserID, p.Role == auth.RoleAdmin)
	if err != nil {
		return err
	}
	out := listJSON{Items: make([]dashboardJSON, 0, len(ds))}
	for i := range ds {
		out.Items = append(out.Items, toJSON(&ds[i], p))
	}
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}

func (h *handler) get(w http.ResponseWriter, r *http.Request) error {
	d, p, err := h.visible(r)
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, toJSON(d, p))
	return nil
}

func (h *handler) create(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	name, shared, layout, err := decode(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	n, err := h.st.CountDashboardsByOwner(ctx, p.UserID)
	if err != nil {
		return err
	}
	if n >= MaxPerOwner {
		return api.Error(http.StatusConflict, "limit_reached", fmt.Sprintf("a user can own at most %d dashboards", MaxPerOwner))
	}
	id, err := h.st.CreateDashboard(ctx, &store.Dashboard{Name: name, OwnerID: p.UserID, Shared: shared, Layout: layout}, h.clk.Now().UnixMilli())
	if err != nil {
		return err
	}
	h.srv.Audit(r, "dashboard.create", strconv.FormatInt(id, 10), map[string]any{"name": name, "shared": shared})
	d, err := h.st.GetDashboard(ctx, id)
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusCreated, toJSON(d, p))
	return nil
}

func (h *handler) update(w http.ResponseWriter, r *http.Request) error {
	d, p, err := h.editable(r)
	if err != nil {
		return err
	}
	name, shared, layout, err := decode(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if err := h.st.UpdateDashboard(ctx, d.ID, name, shared, layout, h.clk.Now().UnixMilli()); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return errNotFound
		}
		return err
	}
	h.srv.Audit(r, "dashboard.update", strconv.FormatInt(d.ID, 10), map[string]any{"name": name, "shared": shared})
	d, err = h.st.GetDashboard(ctx, d.ID)
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, toJSON(d, p))
	return nil
}

func (h *handler) delete(w http.ResponseWriter, r *http.Request) error {
	d, _, err := h.editable(r)
	if err != nil {
		return err
	}
	if err := h.st.DeleteDashboard(r.Context(), d.ID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return errNotFound
		}
		return err
	}
	h.srv.Audit(r, "dashboard.delete", strconv.FormatInt(d.ID, 10), map[string]any{"name": d.Name})
	w.WriteHeader(http.StatusNoContent)
	return nil
}
```

- [ ] **Step 4: 运行，确认通过**

Run: `go test -tags nowebui ./hub/dashboard/ -v`
Expected: 全部 PASS，含 `TestDashboardLifecycle`、`TestDashboardPrivateIsHiddenFromOthers`、`TestDashboardSharedIsReadOnlyForOthers`、`TestDashboardValidation`（6 个子测试）、`TestDashboardUnknownID`、`TestDashboardRequiresLogin`、`TestDashboardLimitPerOwner`。

`TestDashboardValidation` 中「先校验权限再校验请求体」的顺序是有意的：对不可见看板的非法 PUT 返回 404 而不是 400。

- [ ] **Step 5: 提交**

```bash
git add hub/dashboard/routes.go hub/dashboard/routes_test.go
git commit -m "feat(dashboard): add dashboard routes with ownership and sharing rules"
```

---

### Task 11: statuspage——输入校验、管理路由与事件公告

管理接口（规格 8.3，全部最低 `operator`，含两个 GET）：`GET/POST /api/v1/status-pages`、`PUT/DELETE /api/v1/status-pages/{id}`、`GET/POST /api/v1/status-pages/{id}/incidents`、`PUT/DELETE /api/v1/status-incidents/{id}`。

校验规则：

- `slug`：`^[a-z0-9-]{1,40}$`，唯一（冲突 409）。
- `title`：去首尾空白后 1–100 字符；`description`：≤ 2000 字符；`theme`：`auto`/`light`/`dark`，缺省为 `auto`。
- `domain`：转小写、去首尾空白；空表示不绑定；非空时必须是不带端口的主机名（至少含一个点，≤ 253 字符），唯一（冲突 409），并且**不得等于当前请求的 `Host`**（否则管理员会把自己正在用的面板地址变成只能看状态页的域名，把自己锁在外面）。
- `items`：最多 100 项；`type` 为 `device`/`probe`/`heading`；`name` 去首尾空白后 1–80 字符，**必填**——公开页只显示这个名字，绝不回退到设备或探测的内部名称；`device`/`probe` 的 `id` 必须指向存在的设备/探测；`heading` 的 `id` 一律存为 0。
- 最多 50 个状态页（超出 409）。
- 公告：`title` 1–200 字符；`status` 为 `investigating`/`identified`/`monitoring`/`resolved`；`body` 为纯文本，≤ 10000 字符，可空。
- 公告列表按 `id` 倒序分页：`?limit=`（默认 50，1–200）与 `?cursor=`（上一页最后一条的 `id`）。

每次变更成功后调用 `Invalidator.Invalidate()`，让公开接口的缓存立即失效（公开处理器在任务 14 实现并实现这个接口）。

**Files:**
- Create: `hub/statuspage/model.go`
- Create: `hub/statuspage/model_test.go`
- Create: `hub/statuspage/manage.go`
- Create: `hub/statuspage/manage_test.go`

**Interfaces:**
- Consumes:
  - 任务 3：`store.StatusPage{ID int64; Slug, Title, Description, Domain string; Published bool; Items string; Theme string; CreatedAt, UpdatedAt int64}`、`store.StatusIncident{ID, PageID int64; Title, Status, Body string; CreatedAt, UpdatedAt int64}`、`store.ErrStatusSlugTaken`、`store.ErrStatusDomainTaken`；`(*store.Store).CreateStatusPage(ctx, p *store.StatusPage, nowMS int64) (int64, error)`、`UpdateStatusPage(ctx, p *store.StatusPage, nowMS int64) error`、`DeleteStatusPage(ctx, id int64) error`、`GetStatusPage(ctx, id int64) (*store.StatusPage, error)`、`ListStatusPages(ctx) ([]store.StatusPage, error)`、`CountStatusPages(ctx) (int, error)`、`CreateStatusIncident(ctx, in *store.StatusIncident, nowMS int64) (int64, error)`、`UpdateStatusIncident(ctx, in *store.StatusIncident, nowMS int64) error`、`DeleteStatusIncident(ctx, id int64) error`、`GetStatusIncident(ctx, id int64) (*store.StatusIncident, error)`、`ListStatusIncidents(ctx, pageID, beforeID int64, limit int) ([]store.StatusIncident, error)`；缺失时均返回 `store.ErrNotFound`。
  - 任务 4：`(*store.Store).StatusDeviceState(ctx, deviceID int64) (*store.StatusDeviceState, error)`、`StatusProbeState(ctx, probeID int64) (*store.StatusProbeState, error)`（此处只用来判断是否存在）。
  - `(*api.Server).Handle(pattern string, min auth.Role, h api.HandlerFunc)`、`api.WriteJSON`、`api.Error(status int, code, message string) error`、`api.DecodeJSON(r, v) error`、`(*api.Server).Audit(r, action, target string, detail any)`；`auth.RoleOperator`；`clock.Clock`。
  - 第 1 期计划 4 的 `hub/hubtest`：`hubtest.New(t) *hubtest.Env`、`(*Env).Do(role auth.Role, method, path string, body any) *hubtest.Response`、`hubtest.Anonymous`、`hubtest.Origin`（`"http://hub.test"`：`Do` 发出的请求 `Host` 为 `hub.test`）、`hubtest.StartMS`。
  - 任务 5：`proto/openapi.yaml` 中的八个管理操作。
  - 本任务在 `manage_test.go` 里定义 `statuspage` 包全部测试共用的辅助函数（任务 12、14、15 复用，`hubtest` 不提供，也不往 `hubtest` 里加）：

```go
var fxNow = time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC) // where newEnv puts the clock
func newEnv(t *testing.T) *hubtest.Env                    // hubtest.New + advance the clock to fxNow
func decode[T any](t *testing.T, r *hubtest.Response) T    // JSON-decode the body or fail
func nowMS(env *hubtest.Env) int64                         // env.Clock.Now().UnixMilli()
func execSQL(t *testing.T, env *hubtest.Env, query string, args ...any) // one write statement via env.Store.Write
```
- Produces（`package statuspage`）：

```go
const (
	ItemDevice  = "device"
	ItemProbe   = "probe"
	ItemHeading = "heading"
	MaxItems    = 100
	MaxPages    = 50
)
var slugRe *regexp.Regexp // ^[a-z0-9-]{1,40}$

type Item struct {
	Type string `json:"type"`
	ID   int64  `json:"id"`
	Name string `json:"name"`
}
type PageInput struct {
	Slug        string `json:"slug"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Domain      string `json:"domain"`
	Published   bool   `json:"published"`
	Items       []Item `json:"items"`
	Theme       string `json:"theme"`
}
func (in *PageInput) Normalize() error
type IncidentInput struct {
	Title  string `json:"title"`
	Status string `json:"status"`
	Body   string `json:"body"`
}
func (in *IncidentInput) Normalize() error

// hostOnly lower-cases a Host header value and strips the port and a trailing dot.
func hostOnly(h string) string

// Invalidator drops cached public views after a change.
type Invalidator interface{ Invalidate() }
// RegisterRoutes adds the eight management routes. inv may be nil.
func RegisterRoutes(srv *api.Server, st *store.Store, clk clock.Clock, inv Invalidator)
```

管理响应对象：
- 状态页：`{"id": 1, "slug": "main", "title": "Main", "description": "", "domain": "", "published": false, "items": [{"type": "device", "id": 5, "name": "Public API"}], "theme": "auto", "created_at": …, "updated_at": …}`；列表 `{"items": [...], "next_cursor": null}`（不分页，`next_cursor` 恒为 `null`）。
- 公告：`{"id": 1, "page_id": 1, "title": "…", "status": "investigating", "body": "…", "created_at": …, "updated_at": …}`；列表 `{"items": [...], "next_cursor": "12"}`（最后一页为 `null`）。
- 审计动作：`status_page.create`、`status_page.update`、`status_page.delete`、`status_incident.create`、`status_incident.update`、`status_incident.delete`。

- [ ] **Step 1: 写校验的失败测试**

创建 `hub/statuspage/model_test.go`：

```go
package statuspage

import (
	"strings"
	"testing"
)

func validPage() PageInput {
	return PageInput{Slug: "main", Title: "Main", Items: []Item{
		{Type: ItemHeading, ID: 42, Name: " Core "},
		{Type: ItemDevice, ID: 5, Name: "Public API"},
		{Type: ItemProbe, ID: 8, Name: "Website"},
	}}
}

func TestPageInputNormalize(t *testing.T) {
	in := validPage()
	in.Title = "  Main  "
	in.Domain = "  Status.Example.TEST "
	if err := in.Normalize(); err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	if in.Title != "Main" || in.Domain != "status.example.test" || in.Theme != "auto" {
		t.Fatalf("normalised: %+v", in)
	}
	if in.Items[0].ID != 0 || in.Items[0].Name != "Core" {
		t.Fatalf("heading not normalised: %+v", in.Items[0])
	}

	empty := PageInput{Slug: "a", Title: "A"}
	if err := empty.Normalize(); err != nil || empty.Items == nil || len(empty.Items) != 0 {
		t.Fatalf("missing items: %+v, %v", empty.Items, err)
	}
}

func TestPageInputNormalizeRejects(t *testing.T) {
	manyItems := make([]Item, MaxItems+1)
	for i := range manyItems {
		manyItems[i] = Item{Type: ItemHeading, Name: "h"}
	}
	cases := []struct {
		name    string
		mutate  func(in *PageInput)
		wantErr string
	}{
		{"upper-case slug", func(in *PageInput) { in.Slug = "Main" }, "slug"},
		{"empty slug", func(in *PageInput) { in.Slug = "" }, "slug"},
		{"slug with a slash", func(in *PageInput) { in.Slug = "a/b" }, "slug"},
		{"slug too long", func(in *PageInput) { in.Slug = strings.Repeat("a", 41) }, "slug"},
		{"blank title", func(in *PageInput) { in.Title = "   " }, "title"},
		{"title too long", func(in *PageInput) { in.Title = strings.Repeat("t", 101) }, "title"},
		{"description too long", func(in *PageInput) { in.Description = strings.Repeat("d", 2001) }, "description"},
		{"unknown theme", func(in *PageInput) { in.Theme = "neon" }, "theme"},
		{"domain with a port", func(in *PageInput) { in.Domain = "status.example.test:8443" }, "domain"},
		{"domain with a scheme", func(in *PageInput) { in.Domain = "https://status.example.test" }, "domain"},
		{"domain without a dot", func(in *PageInput) { in.Domain = "localhost" }, "domain"},
		{"domain with a space", func(in *PageInput) { in.Domain = "status example.test" }, "domain"},
		{"too many items", func(in *PageInput) { in.Items = manyItems }, "items"},
		{"unknown item type", func(in *PageInput) { in.Items[1].Type = "group" }, "items[1].type"},
		{"blank item name", func(in *PageInput) { in.Items[1].Name = "  " }, "items[1].name"},
		{"item name too long", func(in *PageInput) { in.Items[2].Name = strings.Repeat("n", 81) }, "items[2].name"},
		{"device without an id", func(in *PageInput) { in.Items[1].ID = 0 }, "items[1].id"},
		{"probe with a negative id", func(in *PageInput) { in.Items[2].ID = -1 }, "items[2].id"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := validPage()
			tc.mutate(&in)
			err := in.Normalize()
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want it to mention %q", err, tc.wantErr)
			}
		})
	}
}

func TestIncidentInputNormalize(t *testing.T) {
	ok := IncidentInput{Title: "  Outage  ", Status: "investigating"}
	if err := ok.Normalize(); err != nil || ok.Title != "Outage" {
		t.Fatalf("valid incident: %+v, %v", ok, err)
	}
	cases := []struct {
		name    string
		in      IncidentInput
		wantErr string
	}{
		{"blank title", IncidentInput{Title: " ", Status: "resolved"}, "title"},
		{"title too long", IncidentInput{Title: strings.Repeat("t", 201), Status: "resolved"}, "title"},
		{"unknown status", IncidentInput{Title: "x", Status: "closed"}, "status"},
		{"missing status", IncidentInput{Title: "x"}, "status"},
		{"body too long", IncidentInput{Title: "x", Status: "resolved", Body: strings.Repeat("b", 10001)}, "body"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.in.Normalize()
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want it to mention %q", err, tc.wantErr)
			}
		})
	}
}

func TestHostOnly(t *testing.T) {
	cases := map[string]string{
		"Status.Example.TEST":      "status.example.test",
		"status.example.test:8443": "status.example.test",
		"status.example.test.":     "status.example.test",
		"[::1]:4399":               "::1",
		"127.0.0.1:4399":           "127.0.0.1",
		"":                         "",
	}
	for in, want := range cases {
		if got := hostOnly(in); got != want {
			t.Errorf("hostOnly(%q) = %q, want %q", in, got, want)
		}
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/statuspage/ -v`
Expected: 编译失败，含 `undefined: PageInput`。

- [ ] **Step 3: 实现校验**

创建 `hub/statuspage/model.go`：

```go
// Package statuspage manages public status pages and serves their
// public, unauthenticated view.
package statuspage

import (
	"errors"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	ItemDevice  = "device"
	ItemProbe   = "probe"
	ItemHeading = "heading"

	MaxItems = 100
	MaxPages = 50
)

var (
	slugRe   = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)
	domainRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)

	themes           = []string{"auto", "light", "dark"}
	incidentStatuses = []string{"investigating", "identified", "monitoring", "resolved"}
)

// Item is one entry of a status page as configured by an operator. ID is
// internal and never leaves the management API.
type Item struct {
	Type string `json:"type"`
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type PageInput struct {
	Slug        string `json:"slug"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Domain      string `json:"domain"`
	Published   bool   `json:"published"`
	Items       []Item `json:"items"`
	Theme       string `json:"theme"`
}

// Normalize trims and validates the input in place. It does not check
// that referenced devices and probes exist.
func (in *PageInput) Normalize() error {
	if !slugRe.MatchString(in.Slug) {
		return fmt.Errorf("slug: must match %s", slugRe)
	}
	in.Title = strings.TrimSpace(in.Title)
	if n := utf8.RuneCountInString(in.Title); n < 1 || n > 100 {
		return errors.New("title: need 1 to 100 characters")
	}
	if utf8.RuneCountInString(in.Description) > 2000 {
		return errors.New("description: at most 2000 characters")
	}
	in.Domain = strings.ToLower(strings.TrimSpace(in.Domain))
	if in.Domain != "" && (len(in.Domain) > 253 || !domainRe.MatchString(in.Domain)) {
		return errors.New("domain: must be a host name such as status.example.com, without scheme or port")
	}
	if in.Theme == "" {
		in.Theme = "auto"
	}
	if !slices.Contains(themes, in.Theme) {
		return fmt.Errorf("theme: must be one of %v", themes)
	}
	if len(in.Items) > MaxItems {
		return fmt.Errorf("items: at most %d items", MaxItems)
	}
	if in.Items == nil {
		in.Items = []Item{}
	}
	for i := range in.Items {
		it := &in.Items[i]
		it.Name = strings.TrimSpace(it.Name)
		// The name is required: a public page must never fall back to an
		// internal device or probe name.
		if n := utf8.RuneCountInString(it.Name); n < 1 || n > 80 {
			return fmt.Errorf("items[%d].name: need 1 to 80 characters", i)
		}
		switch it.Type {
		case ItemHeading:
			it.ID = 0
		case ItemDevice, ItemProbe:
			if it.ID < 1 {
				return fmt.Errorf("items[%d].id: must be a positive %s id", i, it.Type)
			}
		default:
			return fmt.Errorf("items[%d].type: must be device, probe or heading", i)
		}
	}
	return nil
}

type IncidentInput struct {
	Title  string `json:"title"`
	Status string `json:"status"`
	Body   string `json:"body"`
}

func (in *IncidentInput) Normalize() error {
	in.Title = strings.TrimSpace(in.Title)
	if n := utf8.RuneCountInString(in.Title); n < 1 || n > 200 {
		return errors.New("title: need 1 to 200 characters")
	}
	if !slices.Contains(incidentStatuses, in.Status) {
		return fmt.Errorf("status: must be one of %v", incidentStatuses)
	}
	if utf8.RuneCountInString(in.Body) > 10000 {
		return errors.New("body: at most 10000 characters")
	}
	return nil
}

// hostOnly lower-cases a Host header value and strips the port and a
// trailing dot.
func hostOnly(h string) string {
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	return strings.ToLower(strings.TrimSuffix(h, "."))
}
```

- [ ] **Step 4: 运行，确认校验测试通过**

Run: `go test -tags nowebui ./hub/statuspage/ -v`
Expected: `TestPageInputNormalize`、`TestPageInputNormalizeRejects`（18 个子测试）、`TestIncidentInputNormalize`（5 个子测试）、`TestHostOnly` 全部 PASS。

- [ ] **Step 5: 写管理路由的失败测试**

创建 `hub/statuspage/manage_test.go`：

```go
package statuspage

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

// fxNow is where the status page tests put the clock: noon UTC, so that
// "today" consists of exactly twelve complete hours. The uptime numbers
// expected from the fixture (fixture_test.go) depend on it.
var fxNow = time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)

// newEnv is hubtest.New with the clock moved forward from hubtest.StartMS
// to fxNow.
func newEnv(t *testing.T) *hubtest.Env {
	t.Helper()
	env := hubtest.New(t)
	env.Clock.Advance(fxNow.Sub(env.Clock.Now()))
	return env
}

// decode JSON-decodes the response body into T or fails the test.
func decode[T any](t *testing.T, r *hubtest.Response) T {
	t.Helper()
	var v T
	r.JSON(&v)
	return v
}

func nowMS(env *hubtest.Env) int64 { return env.Clock.Now().UnixMilli() }

// execSQL runs one write statement through the store's writer.
func execSQL(t *testing.T, env *hubtest.Env, query string, args ...any) {
	t.Helper()
	ctx := context.Background()
	err := env.Store.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, query, args...)
		return err
	})
	if err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}

type pageBody struct {
	ID          int64  `json:"id"`
	Slug        string `json:"slug"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Domain      string `json:"domain"`
	Published   bool   `json:"published"`
	Items       []Item `json:"items"`
	Theme       string `json:"theme"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
}

type pageListBody struct {
	Items      []pageBody `json:"items"`
	NextCursor *string    `json:"next_cursor"` // always null: not paginated
}

type incidentBody struct {
	ID        int64  `json:"id"`
	PageID    int64  `json:"page_id"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	Body      string `json:"body"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

type incidentListBody struct {
	Items      []incidentBody `json:"items"`
	NextCursor *string        `json:"next_cursor"`
}

type countingInvalidator struct{ n int }

func (c *countingInvalidator) Invalidate() { c.n++ }

// manageEnv registers the management routes and seeds device 5 and probe 8.
func manageEnv(t *testing.T) (*hubtest.Env, *countingInvalidator) {
	t.Helper()
	env := newEnv(t)
	execSQL(t, env, `INSERT INTO devices(id, name, token_hash, created_at) VALUES (5, 'internal-device', 'h5', 1)`)
	execSQL(t, env, `INSERT INTO probes(id, device_id, name, kind, target, created_at) VALUES (8, 5, 'internal-probe', 'http', 'https://internal.example.test', 1)`)
	inv := &countingInvalidator{}
	RegisterRoutes(env.Server, env.Store, env.Clock, inv)
	return env, inv
}

func pageInput(slug string) map[string]any {
	return map[string]any{"slug": slug, "title": "Main", "items": []Item{
		{Type: ItemHeading, ID: 77, Name: "Core"},
		{Type: ItemDevice, ID: 5, Name: "Public API"},
		{Type: ItemProbe, ID: 8, Name: "Website"},
	}}
}

func createPage(t *testing.T, env *hubtest.Env, body any) pageBody {
	t.Helper()
	rec := env.Do(auth.RoleOperator, http.MethodPost, "/api/v1/status-pages", body)
	if rec.Status != http.StatusCreated {
		t.Fatalf("create page: %d %s", rec.Status, rec.Body)
	}
	return decode[pageBody](t, rec)
}

func TestStatusPageLifecycle(t *testing.T) {
	env, inv := manageEnv(t)

	p := createPage(t, env, pageInput("main"))
	if p.Slug != "main" || p.Title != "Main" || p.Theme != "auto" || p.Published || p.Domain != "" ||
		len(p.Items) != 3 || p.Items[0].ID != 0 || p.Items[1].ID != 5 || p.CreatedAt != nowMS(env) {
		t.Fatalf("created: %+v", p)
	}

	rec := env.Do(auth.RoleOperator, http.MethodGet, "/api/v1/status-pages", nil)
	if list := decode[pageListBody](t, rec); rec.Status != http.StatusOK || len(list.Items) != 1 || list.Items[0].ID != p.ID ||
		list.NextCursor != nil || !strings.Contains(string(rec.Body), `"next_cursor":null`) {
		t.Fatalf("list: %d %s", rec.Status, rec.Body)
	}

	update := map[string]any{"slug": "renamed", "title": "Renamed", "description": "All systems", "domain": "Status.Example.Test",
		"published": true, "items": []Item{}, "theme": "dark"}
	rec = env.Do(auth.RoleOperator, http.MethodPut, fmt.Sprintf("/api/v1/status-pages/%d", p.ID), update)
	if rec.Status != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Status, rec.Body)
	}
	u := decode[pageBody](t, rec)
	if u.Slug != "renamed" || u.Title != "Renamed" || u.Description != "All systems" || u.Domain != "status.example.test" ||
		!u.Published || u.Items == nil || len(u.Items) != 0 || u.Theme != "dark" {
		t.Fatalf("updated: %+v", u)
	}

	if rec = env.Do(auth.RoleOperator, http.MethodDelete, fmt.Sprintf("/api/v1/status-pages/%d", p.ID), nil); rec.Status != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Status, rec.Body)
	}
	if rec = env.Do(auth.RoleOperator, http.MethodDelete, fmt.Sprintf("/api/v1/status-pages/%d", p.ID), nil); rec.Status != http.StatusNotFound {
		t.Fatalf("second delete: %d", rec.Status)
	}
	if inv.n != 3 {
		t.Fatalf("Invalidate called %d times, want 3 (create, update, delete)", inv.n)
	}
}

func TestStatusPageValidation(t *testing.T) {
	env, inv := manageEnv(t)
	with := func(key string, value any) map[string]any {
		in := pageInput("main")
		in[key] = value
		return in
	}
	cases := []struct {
		name string
		body any
	}{
		{"bad slug", with("slug", "Not A Slug")},
		{"blank title", with("title", "  ")},
		{"bad theme", with("theme", "neon")},
		{"domain with a port", with("domain", "status.example.test:8443")},
		{"domain equal to the panel host", with("domain", "hub.test")}, // the Host of hubtest.Origin
		{"unknown item type", with("items", []Item{{Type: "group", ID: 1, Name: "x"}})},
		{"item without a name", with("items", []Item{{Type: ItemDevice, ID: 5, Name: ""}})},
		{"device that does not exist", with("items", []Item{{Type: ItemDevice, ID: 999, Name: "Ghost"}})},
		{"probe that does not exist", with("items", []Item{{Type: ItemProbe, ID: 999, Name: "Ghost"}})},
		{"unknown field", with("owner", "me")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if rec := env.Do(auth.RoleOperator, http.MethodPost, "/api/v1/status-pages", tc.body); rec.Status != http.StatusBadRequest {
				t.Fatalf("POST = %d, want 400; body %s", rec.Status, rec.Body)
			}
		})
	}
	if inv.n != 0 {
		t.Fatalf("Invalidate called %d times after rejected requests", inv.n)
	}
}

func TestStatusPageConflictsAndMissing(t *testing.T) {
	env, _ := manageEnv(t)
	a := pageInput("a")
	a["domain"] = "a.example.test"
	createPage(t, env, a)
	b := createPage(t, env, pageInput("b"))

	if rec := env.Do(auth.RoleOperator, http.MethodPost, "/api/v1/status-pages", pageInput("a")); rec.Status != http.StatusConflict {
		t.Fatalf("duplicate slug = %d, want 409", rec.Status)
	}
	dup := pageInput("c")
	dup["domain"] = "a.example.test"
	if rec := env.Do(auth.RoleOperator, http.MethodPost, "/api/v1/status-pages", dup); rec.Status != http.StatusConflict {
		t.Fatalf("duplicate domain = %d, want 409", rec.Status)
	}
	if rec := env.Do(auth.RoleOperator, http.MethodPut, fmt.Sprintf("/api/v1/status-pages/%d", b.ID), pageInput("a")); rec.Status != http.StatusConflict {
		t.Fatalf("update to a taken slug = %d, want 409", rec.Status)
	}
	if rec := env.Do(auth.RoleOperator, http.MethodPut, "/api/v1/status-pages/999", pageInput("z")); rec.Status != http.StatusNotFound {
		t.Fatalf("update missing page = %d, want 404", rec.Status)
	}
}

func TestStatusIncidents(t *testing.T) {
	env, inv := manageEnv(t)
	p := createPage(t, env, pageInput("main"))
	base := fmt.Sprintf("/api/v1/status-pages/%d/incidents", p.ID)
	inv.n = 0

	var ids []int64
	for _, title := range []string{"first", "second", "third"} {
		rec := env.Do(auth.RoleOperator, http.MethodPost, base, map[string]any{"title": title, "status": "investigating", "body": "We are looking into it."})
		if rec.Status != http.StatusCreated {
			t.Fatalf("create incident: %d %s", rec.Status, rec.Body)
		}
		in := decode[incidentBody](t, rec)
		if in.PageID != p.ID || in.Title != title || in.Status != "investigating" || in.CreatedAt != nowMS(env) {
			t.Fatalf("created incident: %+v", in)
		}
		ids = append(ids, in.ID)
	}

	rec := env.Do(auth.RoleOperator, http.MethodGet, base+"?limit=2", nil)
	first := decode[incidentListBody](t, rec)
	if rec.Status != http.StatusOK || len(first.Items) != 2 || first.Items[0].Title != "third" || first.NextCursor == nil || *first.NextCursor == "" {
		t.Fatalf("first page: %d %s", rec.Status, rec.Body)
	}
	rec = env.Do(auth.RoleOperator, http.MethodGet, base+"?limit=2&cursor="+*first.NextCursor, nil)
	second := decode[incidentListBody](t, rec)
	if len(second.Items) != 1 || second.Items[0].Title != "first" || second.NextCursor != nil {
		t.Fatalf("second page: %s", rec.Body)
	}

	env.Clock.Advance(time.Minute)
	one := fmt.Sprintf("/api/v1/status-incidents/%d", ids[0])
	rec = env.Do(auth.RoleOperator, http.MethodPut, one, map[string]any{"title": "first", "status": "resolved", "body": "Fixed."})
	if rec.Status != http.StatusOK {
		t.Fatalf("update incident: %d %s", rec.Status, rec.Body)
	}
	if in := decode[incidentBody](t, rec); in.Status != "resolved" || in.Body != "Fixed." || in.UpdatedAt != nowMS(env) || in.CreatedAt == in.UpdatedAt {
		t.Fatalf("updated incident: %+v", in)
	}

	if rec = env.Do(auth.RoleOperator, http.MethodDelete, one, nil); rec.Status != http.StatusNoContent {
		t.Fatalf("delete incident: %d", rec.Status)
	}
	if rec = env.Do(auth.RoleOperator, http.MethodDelete, one, nil); rec.Status != http.StatusNotFound {
		t.Fatalf("second delete: %d", rec.Status)
	}
	if inv.n != 5 {
		t.Fatalf("Invalidate called %d times, want 5 (3 creates, update, delete)", inv.n)
	}

	bad := []struct {
		name, method, path string
		body               any
		want               int
	}{
		{"unknown status", http.MethodPost, base, map[string]any{"title": "x", "status": "closed"}, http.StatusBadRequest},
		{"blank title", http.MethodPost, base, map[string]any{"title": " ", "status": "resolved"}, http.StatusBadRequest},
		{"body too long", http.MethodPost, base, map[string]any{"title": "x", "status": "resolved", "body": strings.Repeat("b", 10001)}, http.StatusBadRequest},
		{"incident on a missing page", http.MethodPost, "/api/v1/status-pages/999/incidents", map[string]any{"title": "x", "status": "resolved"}, http.StatusNotFound},
		{"list on a missing page", http.MethodGet, "/api/v1/status-pages/999/incidents", nil, http.StatusNotFound},
		{"limit 0", http.MethodGet, base + "?limit=0", nil, http.StatusBadRequest},
		{"limit 201", http.MethodGet, base + "?limit=201", nil, http.StatusBadRequest},
		{"bad cursor", http.MethodGet, base + "?cursor=abc", nil, http.StatusBadRequest},
		{"update a missing incident", http.MethodPut, "/api/v1/status-incidents/999", map[string]any{"title": "x", "status": "resolved"}, http.StatusNotFound},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			if rec := env.Do(auth.RoleOperator, tc.method, tc.path, tc.body); rec.Status != tc.want {
				t.Fatalf("status = %d, want %d; body %s", rec.Status, tc.want, rec.Body)
			}
		})
	}
}

func TestStatusManagementRoles(t *testing.T) {
	env, _ := manageEnv(t)
	p := createPage(t, env, pageInput("main"))
	rec := env.Do(auth.RoleOperator, http.MethodPost, fmt.Sprintf("/api/v1/status-pages/%d/incidents", p.ID), map[string]any{"title": "x", "status": "resolved"})
	in := decode[incidentBody](t, rec)

	pagePath := fmt.Sprintf("/api/v1/status-pages/%d", p.ID)
	incPath := fmt.Sprintf("/api/v1/status-incidents/%d", in.ID)
	calls := []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/api/v1/status-pages", nil},
		{http.MethodPost, "/api/v1/status-pages", pageInput("other")},
		{http.MethodPut, pagePath, pageInput("main")},
		{http.MethodGet, pagePath + "/incidents", nil},
		{http.MethodPost, pagePath + "/incidents", map[string]any{"title": "x", "status": "resolved"}},
		{http.MethodPut, incPath, map[string]any{"title": "x", "status": "resolved"}},
		{http.MethodDelete, incPath, nil},
		{http.MethodDelete, pagePath, nil},
	}
	for _, c := range calls {
		if rec := env.Do(auth.RoleViewer, c.method, c.path, c.body); rec.Status != http.StatusForbidden {
			t.Errorf("viewer %s %s = %d, want 403", c.method, c.path, rec.Status)
		}
		if rec := env.Do(hubtest.Anonymous, c.method, c.path, c.body); rec.Status != http.StatusUnauthorized {
			t.Errorf("anonymous %s %s = %d, want 401", c.method, c.path, rec.Status)
		}
	}
	// Admins inherit operator rights.
	if rec := env.Do(auth.RoleAdmin, http.MethodGet, "/api/v1/status-pages", nil); rec.Status != http.StatusOK {
		t.Errorf("admin list = %d, want 200", rec.Status)
	}
}

func TestStatusPageLimit(t *testing.T) {
	env, _ := manageEnv(t)
	for i := 0; i < MaxPages; i++ {
		createPage(t, env, map[string]any{"slug": fmt.Sprintf("p%d", i), "title": "P"})
	}
	if rec := env.Do(auth.RoleOperator, http.MethodPost, "/api/v1/status-pages", map[string]any{"slug": "one-too-many", "title": "P"}); rec.Status != http.StatusConflict {
		t.Fatalf("51st page = %d, want 409", rec.Status)
	}
}
```

- [ ] **Step 6: 运行，确认失败**

Run: `go test -tags nowebui ./hub/statuspage/ -run "TestStatus" -v`
Expected: 编译失败，含 `undefined: RegisterRoutes`。

- [ ] **Step 7: 实现管理路由**

创建 `hub/statuspage/manage.go`：

```go
package statuspage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// Invalidator drops cached public views after a change. *Public
// implements it.
type Invalidator interface{ Invalidate() }

type manager struct {
	srv *api.Server
	st  *store.Store
	clk clock.Clock
	inv Invalidator
}

// RegisterRoutes adds the status page management routes. inv may be nil.
func RegisterRoutes(srv *api.Server, st *store.Store, clk clock.Clock, inv Invalidator) {
	m := &manager{srv: srv, st: st, clk: clk, inv: inv}
	srv.Handle("GET /api/v1/status-pages", auth.RoleOperator, m.listPages)
	srv.Handle("POST /api/v1/status-pages", auth.RoleOperator, m.createPage)
	srv.Handle("PUT /api/v1/status-pages/{id}", auth.RoleOperator, m.updatePage)
	srv.Handle("DELETE /api/v1/status-pages/{id}", auth.RoleOperator, m.deletePage)
	srv.Handle("GET /api/v1/status-pages/{id}/incidents", auth.RoleOperator, m.listIncidents)
	srv.Handle("POST /api/v1/status-pages/{id}/incidents", auth.RoleOperator, m.createIncident)
	srv.Handle("PUT /api/v1/status-incidents/{id}", auth.RoleOperator, m.updateIncident)
	srv.Handle("DELETE /api/v1/status-incidents/{id}", auth.RoleOperator, m.deleteIncident)
}

type pageJSON struct {
	ID          int64  `json:"id"`
	Slug        string `json:"slug"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Domain      string `json:"domain"`
	Published   bool   `json:"published"`
	Items       []Item `json:"items"`
	Theme       string `json:"theme"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
}

// pageListJSON is not paginated: NextCursor stays nil and encodes as
// "next_cursor": null, like every unpaginated list (phase-1 spec 19.3).
type pageListJSON struct {
	Items      []pageJSON `json:"items"`
	NextCursor *string    `json:"next_cursor"`
}

type incidentJSON struct {
	ID        int64  `json:"id"`
	PageID    int64  `json:"page_id"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	Body      string `json:"body"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

type incidentListJSON struct {
	Items      []incidentJSON `json:"items"`
	NextCursor *string        `json:"next_cursor"` // null on the last page
}

func toPageJSON(p *store.StatusPage) (pageJSON, error) {
	items := []Item{}
	if err := json.Unmarshal([]byte(p.Items), &items); err != nil {
		return pageJSON{}, fmt.Errorf("statuspage: decode items of page %d: %w", p.ID, err)
	}
	if items == nil {
		items = []Item{}
	}
	return pageJSON{
		ID: p.ID, Slug: p.Slug, Title: p.Title, Description: p.Description, Domain: p.Domain,
		Published: p.Published, Items: items, Theme: p.Theme, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}, nil
}

func toIncidentJSON(in *store.StatusIncident) incidentJSON {
	return incidentJSON{
		ID: in.ID, PageID: in.PageID, Title: in.Title, Status: in.Status, Body: in.Body,
		CreatedAt: in.CreatedAt, UpdatedAt: in.UpdatedAt,
	}
}

func badRequest(msg string) error { return api.Error(http.StatusBadRequest, "bad_request", msg) }

func notFound(what string) error {
	return api.Error(http.StatusNotFound, "not_found", what+" not found")
}

func pathID(r *http.Request, what string) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return 0, notFound(what)
	}
	return id, nil
}

func (m *manager) invalidate() {
	if m.inv != nil {
		m.inv.Invalidate()
	}
}

// checkItems rejects items that point at a device or probe that does not
// exist.
func (m *manager) checkItems(ctx context.Context, items []Item) error {
	for i, it := range items {
		var err error
		switch it.Type {
		case ItemDevice:
			_, err = m.st.StatusDeviceState(ctx, it.ID)
		case ItemProbe:
			_, err = m.st.StatusProbeState(ctx, it.ID)
		}
		if errors.Is(err, store.ErrNotFound) {
			return badRequest(fmt.Sprintf("items[%d]: %s %d does not exist", i, it.Type, it.ID))
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// readPage decodes and validates a page body into a store row (without
// id and timestamps).
func (m *manager) readPage(r *http.Request) (*store.StatusPage, error) {
	var in PageInput
	if err := api.DecodeJSON(r, &in); err != nil {
		return nil, err
	}
	if err := in.Normalize(); err != nil {
		return nil, badRequest(err.Error())
	}
	// Binding the host the operator is using right now would turn the
	// panel itself into a status-page-only host and lock them out.
	if in.Domain != "" && in.Domain == hostOnly(r.Host) {
		return nil, badRequest("domain: must differ from the host name used to reach the panel")
	}
	if err := m.checkItems(r.Context(), in.Items); err != nil {
		return nil, err
	}
	items, err := json.Marshal(in.Items)
	if err != nil {
		return nil, err
	}
	return &store.StatusPage{
		Slug: in.Slug, Title: in.Title, Description: in.Description, Domain: in.Domain,
		Published: in.Published, Items: string(items), Theme: in.Theme,
	}, nil
}

func conflict(err error) error {
	switch {
	case errors.Is(err, store.ErrStatusSlugTaken):
		return api.Error(http.StatusConflict, "conflict", "slug is already in use")
	case errors.Is(err, store.ErrStatusDomainTaken):
		return api.Error(http.StatusConflict, "conflict", "domain is already bound to another status page")
	case errors.Is(err, store.ErrNotFound):
		return notFound("status page")
	}
	return err
}

func (m *manager) writePage(w http.ResponseWriter, r *http.Request, status int, id int64) error {
	p, err := m.st.GetStatusPage(r.Context(), id)
	if err != nil {
		return conflict(err)
	}
	out, err := toPageJSON(p)
	if err != nil {
		return err
	}
	api.WriteJSON(w, status, out)
	return nil
}

func (m *manager) listPages(w http.ResponseWriter, r *http.Request) error {
	pages, err := m.st.ListStatusPages(r.Context())
	if err != nil {
		return err
	}
	out := pageListJSON{Items: make([]pageJSON, 0, len(pages))}
	for i := range pages {
		pj, err := toPageJSON(&pages[i])
		if err != nil {
			return err
		}
		out.Items = append(out.Items, pj)
	}
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}

func (m *manager) createPage(w http.ResponseWriter, r *http.Request) error {
	p, err := m.readPage(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	n, err := m.st.CountStatusPages(ctx)
	if err != nil {
		return err
	}
	if n >= MaxPages {
		return api.Error(http.StatusConflict, "limit_reached", fmt.Sprintf("at most %d status pages", MaxPages))
	}
	id, err := m.st.CreateStatusPage(ctx, p, m.clk.Now().UnixMilli())
	if err != nil {
		return conflict(err)
	}
	m.invalidate()
	m.srv.Audit(r, "status_page.create", strconv.FormatInt(id, 10),
		map[string]any{"slug": p.Slug, "published": p.Published, "domain": p.Domain})
	return m.writePage(w, r, http.StatusCreated, id)
}

func (m *manager) updatePage(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "status page")
	if err != nil {
		return err
	}
	p, err := m.readPage(r)
	if err != nil {
		return err
	}
	p.ID = id
	if err := m.st.UpdateStatusPage(r.Context(), p, m.clk.Now().UnixMilli()); err != nil {
		return conflict(err)
	}
	m.invalidate()
	m.srv.Audit(r, "status_page.update", strconv.FormatInt(id, 10),
		map[string]any{"slug": p.Slug, "published": p.Published, "domain": p.Domain})
	return m.writePage(w, r, http.StatusOK, id)
}

func (m *manager) deletePage(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "status page")
	if err != nil {
		return err
	}
	if err := m.st.DeleteStatusPage(r.Context(), id); err != nil {
		return conflict(err)
	}
	m.invalidate()
	m.srv.Audit(r, "status_page.delete", strconv.FormatInt(id, 10), nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func readIncident(r *http.Request) (*IncidentInput, error) {
	var in IncidentInput
	if err := api.DecodeJSON(r, &in); err != nil {
		return nil, err
	}
	if err := in.Normalize(); err != nil {
		return nil, badRequest(err.Error())
	}
	return &in, nil
}

func incidentError(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return notFound("status incident")
	}
	return err
}

func (m *manager) listIncidents(w http.ResponseWriter, r *http.Request) error {
	pageID, err := pathID(r, "status page")
	if err != nil {
		return err
	}
	q := r.URL.Query()
	limit := 50
	if s := q.Get("limit"); s != "" {
		limit, err = strconv.Atoi(s)
		if err != nil || limit < 1 || limit > 200 {
			return badRequest("limit: must be between 1 and 200")
		}
	}
	var before int64
	if s := q.Get("cursor"); s != "" {
		before, err = strconv.ParseInt(s, 10, 64)
		if err != nil || before < 1 {
			return badRequest("cursor: invalid")
		}
	}
	ctx := r.Context()
	if _, err := m.st.GetStatusPage(ctx, pageID); err != nil {
		return conflict(err)
	}
	// Fetch one extra row to learn whether another page follows.
	rows, err := m.st.ListStatusIncidents(ctx, pageID, before, limit+1)
	if err != nil {
		return err
	}
	out := incidentListJSON{Items: make([]incidentJSON, 0, limit)}
	if len(rows) > limit {
		rows = rows[:limit]
		next := strconv.FormatInt(rows[limit-1].ID, 10)
		out.NextCursor = &next
	}
	for i := range rows {
		out.Items = append(out.Items, toIncidentJSON(&rows[i]))
	}
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}

func (m *manager) createIncident(w http.ResponseWriter, r *http.Request) error {
	pageID, err := pathID(r, "status page")
	if err != nil {
		return err
	}
	in, err := readIncident(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	id, err := m.st.CreateStatusIncident(ctx,
		&store.StatusIncident{PageID: pageID, Title: in.Title, Status: in.Status, Body: in.Body}, m.clk.Now().UnixMilli())
	if errors.Is(err, store.ErrNotFound) {
		return notFound("status page")
	}
	if err != nil {
		return err
	}
	m.invalidate()
	m.srv.Audit(r, "status_incident.create", strconv.FormatInt(id, 10), map[string]any{"page_id": pageID, "status": in.Status})
	row, err := m.st.GetStatusIncident(ctx, id)
	if err != nil {
		return incidentError(err)
	}
	api.WriteJSON(w, http.StatusCreated, toIncidentJSON(row))
	return nil
}

func (m *manager) updateIncident(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "status incident")
	if err != nil {
		return err
	}
	in, err := readIncident(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	err = m.st.UpdateStatusIncident(ctx,
		&store.StatusIncident{ID: id, Title: in.Title, Status: in.Status, Body: in.Body}, m.clk.Now().UnixMilli())
	if err != nil {
		return incidentError(err)
	}
	m.invalidate()
	m.srv.Audit(r, "status_incident.update", strconv.FormatInt(id, 10), map[string]any{"status": in.Status})
	row, err := m.st.GetStatusIncident(ctx, id)
	if err != nil {
		return incidentError(err)
	}
	api.WriteJSON(w, http.StatusOK, toIncidentJSON(row))
	return nil
}

func (m *manager) deleteIncident(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "status incident")
	if err != nil {
		return err
	}
	if err := m.st.DeleteStatusIncident(r.Context(), id); err != nil {
		return incidentError(err)
	}
	m.invalidate()
	m.srv.Audit(r, "status_incident.delete", strconv.FormatInt(id, 10), nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}
```

- [ ] **Step 8: 运行，确认通过**

Run: `go test -tags nowebui ./hub/statuspage/ -v`
Expected: 全部 PASS，含 `TestStatusPageLifecycle`、`TestStatusPageValidation`（10 个子测试）、`TestStatusPageConflictsAndMissing`、`TestStatusIncidents`（9 个子测试）、`TestStatusManagementRoles`、`TestStatusPageLimit`。

- [ ] **Step 9: 提交**

```bash
git add hub/statuspage/model.go hub/statuspage/model_test.go hub/statuspage/manage.go hub/statuspage/manage_test.go
git commit -m "feat(statuspage): add status page and incident management routes"
```

---

### Task 12: statuspage——可用率计算与公开视图

规格 8.3：公开响应只含显示名、状态、可用率、公告，并且「从专门的公开视图结构体序列化，不复用内部结构体」。本任务定义这组结构体和构建它们的函数；HTTP 层在任务 14。

**可用率**（百分数，保留两位小数；没有数据时为 `null`）：

- 设备：`1 − 离线时长 / 窗口时长`。离线时长来自该设备 `key = offline:dev:<id>` 的告警记录 `[fired_at, resolved_at)`（未恢复的算到「现在」），按窗口裁剪、重叠合并。窗口起点早于设备 `created_at` 时从 `created_at` 算起；整个窗口都早于 `created_at` 则为 `null`。从未连接过的设备（`last_seen = 0`）全部为 `null`。
- 探测：窗口内 `probe_results_1h` 的 `sum(ok_count) / sum(total)`；窗口内没有行则为 `null`。窗口起点向下取整到整点。
- 三个窗口：最近 24 小时、7 天、30 天，都以「现在」为终点。
- `history`：最近 30 个 UTC 自然日，旧的在前，最后一个是今天（到现在为止）。

**状态**：

| 对象 | `unknown` | `down` | `degraded` | `up` |
|---|---|---|---|---|
| 设备 | 已被删除，或从未连接 | 有未恢复的离线告警，或 `last_seen` 距今超过 5 分钟 | — | 其余 |
| 探测 | 已被删除、已禁用，或从未执行 | 最近一次失败且探测告警正在触发 | 最近一次失败但告警尚未触发 | 最近一次成功 |
| 标题 | 恒为 `unknown` | | | |
| 整体 `overall` | 没有任何已知状态的条目 | 所有已知条目都 `down` | 存在 `down` 或 `degraded` 但不是全部 `down` | 所有已知条目都 `up` |

**Files:**
- Create: `hub/statuspage/uptime.go`
- Create: `hub/statuspage/uptime_test.go`
- Create: `hub/statuspage/view.go`
- Create: `hub/statuspage/view_test.go`
- Create: `hub/statuspage/fixture_test.go`

**Interfaces:**
- Consumes:
  - 任务 4：`store.DownInterval{From, To int64}`（`To == 0` 表示仍离线）、`store.ProbeHour{TS, OK, Total int64}`、`store.StatusDeviceState{ID, LastSeen, CreatedAt int64; OfflineFiring bool}`、`store.StatusProbeState{ID, CreatedAt int64; Enabled bool; LastOK *bool; AlertFiring bool}`；`(*store.Store).OfflineIntervals(ctx, deviceID, fromMS, toMS int64) ([]store.DownInterval, error)`、`ProbeHourly(ctx, probeID, fromMS, toMS int64) ([]store.ProbeHour, error)`、`StatusDeviceState(ctx, id int64) (*store.StatusDeviceState, error)`、`StatusProbeState(ctx, id int64) (*store.StatusProbeState, error)`（缺失返回 `store.ErrNotFound`）。
  - 任务 3：`store.StatusPage`、`store.StatusIncident`、`(*store.Store).ListStatusIncidents(ctx, pageID, beforeID int64, limit int) ([]store.StatusIncident, error)`、`CreateStatusPage`、`CreateStatusIncident`、`GetStatusPage`。
  - 任务 11：`Item{Type string; ID int64; Name string}`、`ItemDevice`、`ItemProbe`、`ItemHeading`。
  - 第 1 期计划 4 的 `hub/hubtest`：类型 `*hubtest.Env`（字段 `Store`、`Clock`）。
  - 任务 11（`manage_test.go`）：`newEnv(t) *hubtest.Env`（时钟在 `fxNow` = 2027-03-01T12:00:00Z）、`nowMS(env)`、`execSQL(t, env, query, args...)`。
- Produces（`package statuspage`）：

```go
const (
	StatusUp       = "up"
	StatusDown     = "down"
	StatusDegraded = "degraded"
	StatusUnknown  = "unknown"
)

// PublicView is the only shape a public status response is built from.
type PublicView struct {
	Title       string           `json:"title"`
	Description string           `json:"description"`
	Theme       string           `json:"theme"`
	Overall     string           `json:"overall"`
	Items       []PublicItem     `json:"items"`
	Incidents   []PublicIncident `json:"incidents"`
	GeneratedAt int64            `json:"generated_at"`
}
type PublicItem struct {
	Name      string     `json:"name"`
	Type      string     `json:"type"`
	Status    string     `json:"status"`
	Uptime24h *float64   `json:"uptime_24h"`
	Uptime7d  *float64   `json:"uptime_7d"`
	Uptime30d *float64   `json:"uptime_30d"`
	History   []*float64 `json:"history"` // 30 entries for devices and probes, empty for headings
}
type PublicIncident struct {
	Title     string `json:"title"`
	Status    string `json:"status"`
	Body      string `json:"body"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

// viewSource is the data a public view is built from. *store.Store satisfies it.
type viewSource interface { /* StatusDeviceState, StatusProbeState, OfflineIntervals, ProbeHourly, ListStatusIncidents */ }
func buildView(ctx context.Context, src viewSource, page *store.StatusPage, now time.Time) (*PublicView, error)
```

测试夹具（`fixture_test.go`，任务 14、15 复用）：

```go
const (
	fxDeviceID   = int64(987654321)
	fxProbeID    = int64(876543219)
	fxDeviceName = "internal-name-qq7"
	fxHostname   = "leak-host-zz91.internal"
	fxIP         = "203.0.113.77"
	fxPrivateIP  = "10.11.12.13"
	fxProbeName  = "internal-probe-kk3"
	fxTarget     = "https://secret-target.example/health"
	fxSlug       = "main"
)
// seedFixture creates one device, one probe, their history, and a status
// page "main" titled "Example Status" with items [heading "Core",
// device "Public API", probe "Website"] and one incident "Planned work".
func seedFixture(t *testing.T, env *hubtest.Env, published bool, domain string) *store.StatusPage
```

夹具在时钟 `fxNow`（2027-03-01T12:00:00Z，由任务 11 的 `newEnv` 设定；直接用 `hubtest.New` 的话时钟在 `hubtest.StartMS`，下面的数值不成立）下产生的公开数值：设备 `up`，`uptime_24h=100`、`uptime_7d=96.43`、`uptime_30d=99.17`，`history[28]=75`（昨天离线 6 小时），其余为 100；探测 `up`，`uptime_24h=97.92`、`uptime_7d=99.7`、`uptime_30d=99.93`，`history[29]=95.83`，其余为 100。

- [ ] **Step 1: 写可用率的失败测试**

创建 `hub/statuspage/uptime_test.go`：

```go
package statuspage

import (
	"strconv"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// show renders an optional percentage for comparison.
func show(p *float64) string {
	if p == nil {
		return "null"
	}
	return strconv.FormatFloat(*p, 'f', -1, 64)
}

func TestDeviceUptime(t *testing.T) {
	cases := []struct {
		name      string
		down      []store.DownInterval
		createdAt int64
		from, to  int64
		want      string
	}{
		{"no downtime", nil, 0, 0, 1000, "100"},
		{"half of the window", []store.DownInterval{{250, 750}}, 0, 0, 1000, "50"},
		{"still offline counts up to the window end", []store.DownInterval{{600, 0}}, 0, 0, 1000, "60"},
		{"interval starting before the window is clipped", []store.DownInterval{{500, 1200}}, 0, 1000, 2000, "80"},
		{"interval ending after the window is clipped", []store.DownInterval{{1800, 5000}}, 0, 1000, 2000, "80"},
		{"overlapping intervals are not counted twice", []store.DownInterval{{100, 600}, {400, 800}}, 0, 0, 1000, "30"},
		{"offline for the whole window", []store.DownInterval{{0, 5000}}, 0, 1000, 2000, "0"},
		{"window starts at device creation", []store.DownInterval{{750, 1000}}, 500, 0, 1000, "50"},
		{"device created after the window", nil, 2000, 0, 1000, "null"},
		{"empty window", nil, 0, 1000, 1000, "null"},
		{"rounded to two decimals", []store.DownInterval{{0, 1}}, 0, 0, 3, "66.67"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := show(deviceUptime(tc.down, tc.createdAt, tc.from, tc.to)); got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestProbeUptime(t *testing.T) {
	hours := []store.ProbeHour{{TS: 0, OK: 0, Total: 60}, {TS: 3_600_000, OK: 60, Total: 60}, {TS: 7_200_000, OK: 30, Total: 60}}
	cases := []struct {
		name     string
		hours    []store.ProbeHour
		from, to int64
		want     string
	}{
		{"all buckets", hours, 0, 10_800_000, "50"},
		{"only buckets inside the window", hours, 3_600_000, 10_800_000, "75"},
		{"end is exclusive", hours, 0, 7_200_000, "50"},
		{"no buckets in the window", hours, 10_800_000, 14_400_000, "null"},
		{"no data", nil, 0, 10_800_000, "null"},
		{"buckets without checks", []store.ProbeHour{{TS: 0, OK: 0, Total: 0}}, 0, 3_600_000, "null"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := show(probeUptime(tc.hours, tc.from, tc.to)); got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestFloors(t *testing.T) {
	const ts = int64(1_803_902_400_000 + 3_723_000) // 2027-03-01T13:02:03Z
	if got := floorHour(ts); got != 1_803_902_400_000+3_600_000 {
		t.Errorf("floorHour = %d", got)
	}
	if got := floorDay(ts); got != 1_803_859_200_000 {
		t.Errorf("floorDay = %d", got)
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/statuspage/ -run "TestDeviceUptime|TestProbeUptime|TestFloors" -v`
Expected: 编译失败，含 `undefined: deviceUptime`。

- [ ] **Step 3: 实现可用率**

创建 `hub/statuspage/uptime.go`：

```go
package statuspage

import (
	"math"

	"github.com/tsix2019/omniviewplus/hub/store"
)

const (
	hourMS      = int64(3_600_000)
	dayMS       = 24 * hourMS
	historyDays = 30
)

func floorHour(ms int64) int64 { return ms - ms%hourMS }

// floorDay returns the start of the UTC day containing ms.
func floorDay(ms int64) int64 { return ms - ms%dayMS }

// percent returns part/whole as a percentage rounded to two decimals,
// or nil when whole is not positive.
func percent(part, whole float64) *float64 {
	if whole <= 0 {
		return nil
	}
	v := math.Round(part/whole*10000) / 100
	return &v
}

// deviceUptime returns the share of [fromMS, toMS) the device was not
// offline. down must be ordered by From; an interval with To == 0 is
// still open. The window is shortened to start at createdAt; nil means
// the device did not exist during the window.
func deviceUptime(down []store.DownInterval, createdAt, fromMS, toMS int64) *float64 {
	if createdAt > fromMS {
		fromMS = createdAt
	}
	if toMS <= fromMS {
		return nil
	}
	var off int64
	cursor := fromMS // everything before cursor is already accounted for
	for _, iv := range down {
		start, end := iv.From, iv.To
		if end == 0 || end > toMS {
			end = toMS
		}
		if start < cursor {
			start = cursor
		}
		if end > start {
			off += end - start
			cursor = end
		}
	}
	return percent(float64(toMS-fromMS-off), float64(toMS-fromMS))
}

// probeUptime returns the success rate of the hourly buckets with
// fromMS <= TS < toMS, or nil when they hold no checks.
func probeUptime(hours []store.ProbeHour, fromMS, toMS int64) *float64 {
	var ok, total int64
	for _, h := range hours {
		if h.TS >= fromMS && h.TS < toMS {
			ok += h.OK
			total += h.Total
		}
	}
	return percent(float64(ok), float64(total))
}
```

- [ ] **Step 4: 运行，确认通过**

Run: `go test -tags nowebui ./hub/statuspage/ -run "TestDeviceUptime|TestProbeUptime|TestFloors" -v`
Expected: `TestDeviceUptime`（11 个子测试）、`TestProbeUptime`（6 个子测试）、`TestFloors` 全部 PASS。

- [ ] **Step 5: 写夹具和公开视图的失败测试**

创建 `hub/statuspage/fixture_test.go`：

```go
package statuspage

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// Distinctive internal values. None of them may ever appear in a public
// response; the ids are long so that a text scan cannot match by chance.
const (
	fxDeviceID   = int64(987654321)
	fxProbeID    = int64(876543219)
	fxDeviceName = "internal-name-qq7"
	fxHostname   = "leak-host-zz91.internal"
	fxIP         = "203.0.113.77"
	fxPrivateIP  = "10.11.12.13"
	fxProbeName  = "internal-probe-kk3"
	fxTarget     = "https://secret-target.example/health"
	fxSlug       = "main"
)

// seedFixture creates one device, one probe, their history, and a status
// page "main" titled "Example Status" with items [heading "Core",
// device "Public API", probe "Website"] and one incident "Planned work".
//
// The environment must come from newEnv, which puts the clock at fxNow
// (2027-03-01T12:00:00Z). History relative to that clock: the device
// was offline from 36 to 30 hours ago (00:00-06:00 UTC yesterday); the
// probe has 720 hourly buckets of 60 checks, all passing except the
// bucket five hours ago, where 30 of 60 passed.
func seedFixture(t *testing.T, env *hubtest.Env, published bool, domain string) *store.StatusPage {
	t.Helper()
	ctx := context.Background()
	now := nowMS(env)

	execSQL(t, env, `INSERT INTO devices(id, name, token_hash, hostname, last_ip, last_seen, created_at) VALUES (?, ?, 'fx-hash', ?, ?, ?, ?)`,
		fxDeviceID, fxDeviceName, fxHostname, fxIP, now-10_000, now-40*dayMS)
	execSQL(t, env, `INSERT INTO device_inventory(device_id, kind, json, updated_at) VALUES (?, 'netinfo', ?, ?)`,
		fxDeviceID, `{"private_ips":["`+fxPrivateIP+`"],"public_ip":"`+fxIP+`"}`, now)
	execSQL(t, env, `INSERT INTO probes(id, device_id, name, kind, target, enabled, last_ok, created_at) VALUES (?, ?, ?, 'http', ?, 1, 1, ?)`,
		fxProbeID, fxDeviceID, fxProbeName, fxTarget, now-40*dayMS)
	execSQL(t, env, `INSERT INTO alerts(rule_id, device_id, key, kind, severity, title, detail, fired_at, resolved_at)
		VALUES (NULL, ?, ?, 'offline', 'critical', ?, ?, ?, ?)`,
		fxDeviceID, fmt.Sprintf("offline:dev:%d", fxDeviceID), fxDeviceName+" is offline", "host "+fxHostname,
		now-36*hourMS, now-30*hourMS)

	err := env.Store.Write(ctx, func(tx *sql.Tx) error {
		base := floorHour(now)
		for k := int64(1); k <= 720; k++ {
			ok := 60
			if k == 5 {
				ok = 30
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO probe_results_1h(probe_id, ts, ok_count, total, avg_latency_ms) VALUES (?, ?, ?, 60, 12)`,
				fxProbeID, base-k*hourMS, ok); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("seed probe history: %v", err)
	}

	items := fmt.Sprintf(`[{"type":"heading","id":0,"name":"Core"},{"type":"device","id":%d,"name":"Public API"},{"type":"probe","id":%d,"name":"Website"}]`,
		fxDeviceID, fxProbeID)
	id, err := env.Store.CreateStatusPage(ctx, &store.StatusPage{
		Slug: fxSlug, Title: "Example Status", Description: "Service health", Domain: domain,
		Published: published, Items: items, Theme: "auto",
	}, now)
	if err != nil {
		t.Fatalf("seed page: %v", err)
	}
	if _, err := env.Store.CreateStatusIncident(ctx,
		&store.StatusIncident{PageID: id, Title: "Planned work", Status: "monitoring", Body: "Network maintenance."}, now); err != nil {
		t.Fatalf("seed incident: %v", err)
	}
	page, err := env.Store.GetStatusPage(ctx, id)
	if err != nil {
		t.Fatalf("load page: %v", err)
	}
	return page
}
```

创建 `hub/statuspage/view_test.go`：

```go
package statuspage

import (
	"context"
	"fmt"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/store"
)

func TestDeviceStatus(t *testing.T) {
	const now = int64(10_000_000)
	cases := []struct {
		name string
		st   store.StatusDeviceState
		want string
	}{
		{"never connected", store.StatusDeviceState{LastSeen: 0}, StatusUnknown},
		{"recently seen", store.StatusDeviceState{LastSeen: now - 30_000}, StatusUp},
		{"offline alert firing", store.StatusDeviceState{LastSeen: now - 120_000, OfflineFiring: true}, StatusDown},
		{"silent for more than five minutes without an alert", store.StatusDeviceState{LastSeen: now - 301_000}, StatusDown},
		{"silent for exactly five minutes", store.StatusDeviceState{LastSeen: now - 300_000}, StatusUp},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := deviceStatus(&tc.st, now); got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestProbeStatus(t *testing.T) {
	yes, no := true, false
	cases := []struct {
		name string
		st   store.StatusProbeState
		want string
	}{
		{"never checked", store.StatusProbeState{Enabled: true}, StatusUnknown},
		{"disabled", store.StatusProbeState{Enabled: false, LastOK: &yes}, StatusUnknown},
		{"last check passed", store.StatusProbeState{Enabled: true, LastOK: &yes}, StatusUp},
		{"failing, alert not yet firing", store.StatusProbeState{Enabled: true, LastOK: &no}, StatusDegraded},
		{"failing, alert firing", store.StatusProbeState{Enabled: true, LastOK: &no, AlertFiring: true}, StatusDown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := probeStatus(&tc.st); got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestOverall(t *testing.T) {
	item := func(typ, status string) PublicItem { return PublicItem{Type: typ, Status: status} }
	cases := []struct {
		name  string
		items []PublicItem
		want  string
	}{
		{"no items", nil, StatusUnknown},
		{"only headings", []PublicItem{item(ItemHeading, StatusUnknown)}, StatusUnknown},
		{"only unknown items", []PublicItem{item(ItemDevice, StatusUnknown)}, StatusUnknown},
		{"all up", []PublicItem{item(ItemDevice, StatusUp), item(ItemProbe, StatusUp)}, StatusUp},
		{"unknown items are ignored", []PublicItem{item(ItemDevice, StatusUp), item(ItemProbe, StatusUnknown)}, StatusUp},
		{"one down among several", []PublicItem{item(ItemDevice, StatusUp), item(ItemProbe, StatusDown)}, StatusDegraded},
		{"one degraded", []PublicItem{item(ItemDevice, StatusUp), item(ItemProbe, StatusDegraded)}, StatusDegraded},
		{"all down", []PublicItem{item(ItemDevice, StatusDown), item(ItemProbe, StatusDown)}, StatusDown},
		{"down and degraded", []PublicItem{item(ItemDevice, StatusDown), item(ItemProbe, StatusDegraded)}, StatusDegraded},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := overall(tc.items); got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestBuildViewFromFixture(t *testing.T) {
	env := newEnv(t)
	page := seedFixture(t, env, true, "")

	v, err := buildView(context.Background(), env.Store, page, env.Clock.Now())
	if err != nil {
		t.Fatalf("buildView: %v", err)
	}
	if v.Title != "Example Status" || v.Description != "Service health" || v.Theme != "auto" ||
		v.Overall != StatusUp || v.GeneratedAt != nowMS(env) || len(v.Items) != 3 {
		t.Fatalf("view: %+v", v)
	}

	h := v.Items[0]
	if h.Name != "Core" || h.Type != ItemHeading || h.Status != StatusUnknown ||
		h.Uptime24h != nil || h.History == nil || len(h.History) != 0 {
		t.Errorf("heading: %+v", h)
	}

	d := v.Items[1]
	if d.Name != "Public API" || d.Type != ItemDevice || d.Status != StatusUp {
		t.Errorf("device: %+v", d)
	}
	if got := fmt.Sprintf("%s %s %s", show(d.Uptime24h), show(d.Uptime7d), show(d.Uptime30d)); got != "100 96.43 99.17" {
		t.Errorf("device uptime = %s, want 100 96.43 99.17", got)
	}
	if len(d.History) != historyDays {
		t.Fatalf("device history has %d entries", len(d.History))
	}
	for i, p := range d.History {
		want := "100"
		if i == 28 {
			want = "75" // offline 00:00-06:00 UTC yesterday
		}
		if show(p) != want {
			t.Errorf("device history[%d] = %s, want %s", i, show(p), want)
		}
	}

	p := v.Items[2]
	if p.Name != "Website" || p.Type != ItemProbe || p.Status != StatusUp {
		t.Errorf("probe: %+v", p)
	}
	if got := fmt.Sprintf("%s %s %s", show(p.Uptime24h), show(p.Uptime7d), show(p.Uptime30d)); got != "97.92 99.7 99.93" {
		t.Errorf("probe uptime = %s, want 97.92 99.7 99.93", got)
	}
	if len(p.History) != historyDays {
		t.Fatalf("probe history has %d entries", len(p.History))
	}
	for i, q := range p.History {
		want := "100"
		if i == 29 {
			want = "95.83" // today: 12 buckets, one of them half failed
		}
		if show(q) != want {
			t.Errorf("probe history[%d] = %s, want %s", i, show(q), want)
		}
	}

	if len(v.Incidents) != 1 || v.Incidents[0] != (PublicIncident{Title: "Planned work", Status: "monitoring",
		Body: "Network maintenance.", CreatedAt: nowMS(env), UpdatedAt: nowMS(env)}) {
		t.Errorf("incidents: %+v", v.Incidents)
	}
}

func TestBuildViewUnknownItems(t *testing.T) {
	env := newEnv(t)
	execSQL(t, env, `INSERT INTO devices(id, name, token_hash, created_at) VALUES (5, 'never-connected', 'h5', 1)`)
	page := &store.StatusPage{ID: 1, Title: "T", Theme: "auto", Items: `[
		{"type":"device","id":5,"name":"Never connected"},
		{"type":"device","id":404,"name":"Deleted device"},
		{"type":"probe","id":404,"name":"Deleted probe"}]`}

	v, err := buildView(context.Background(), env.Store, page, env.Clock.Now())
	if err != nil {
		t.Fatalf("buildView: %v", err)
	}
	if v.Overall != StatusUnknown || len(v.Items) != 3 || v.Incidents == nil || len(v.Incidents) != 0 {
		t.Fatalf("view: %+v", v)
	}
	for _, it := range v.Items {
		if it.Status != StatusUnknown || it.Uptime24h != nil || it.Uptime7d != nil || it.Uptime30d != nil {
			t.Errorf("%s: %+v", it.Name, it)
		}
		if len(it.History) != historyDays {
			t.Errorf("%s: history has %d entries, want %d nulls", it.Name, len(it.History), historyDays)
		}
		for i, p := range it.History {
			if p != nil {
				t.Errorf("%s: history[%d] = %v, want null", it.Name, i, *p)
			}
		}
	}
}
```

- [ ] **Step 6: 运行，确认失败**

Run: `go test -tags nowebui ./hub/statuspage/ -run "TestDeviceStatus|TestProbeStatus|TestOverall|TestBuildView" -v`
Expected: 编译失败，含 `undefined: buildView` 和 `undefined: PublicItem`。

- [ ] **Step 7: 实现公开视图**

创建 `hub/statuspage/view.go`：

```go
package statuspage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

const (
	StatusUp       = "up"
	StatusDown     = "down"
	StatusDegraded = "degraded"
	StatusUnknown  = "unknown"
)

const (
	maxPublicIncidents = 20
	// A device silent for longer than this is shown as down even when no
	// offline alert exists (for example when the offline rule is disabled).
	staleAfterMS = int64(5 * 60_000)
)

// PublicView is the only shape a public status response is built from.
// It must never gain a field that identifies a device or probe (id,
// host name, address, target) or carries a metric value.
type PublicView struct {
	Title       string           `json:"title"`
	Description string           `json:"description"`
	Theme       string           `json:"theme"`
	Overall     string           `json:"overall"`
	Items       []PublicItem     `json:"items"`
	Incidents   []PublicIncident `json:"incidents"`
	GeneratedAt int64            `json:"generated_at"`
}

type PublicItem struct {
	Name      string     `json:"name"`
	Type      string     `json:"type"`
	Status    string     `json:"status"`
	Uptime24h *float64   `json:"uptime_24h"`
	Uptime7d  *float64   `json:"uptime_7d"`
	Uptime30d *float64   `json:"uptime_30d"`
	History   []*float64 `json:"history"`
}

type PublicIncident struct {
	Title     string `json:"title"`
	Status    string `json:"status"`
	Body      string `json:"body"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

// viewSource is the data a public view is built from. *store.Store
// satisfies it.
type viewSource interface {
	StatusDeviceState(ctx context.Context, deviceID int64) (*store.StatusDeviceState, error)
	StatusProbeState(ctx context.Context, probeID int64) (*store.StatusProbeState, error)
	OfflineIntervals(ctx context.Context, deviceID, fromMS, toMS int64) ([]store.DownInterval, error)
	ProbeHourly(ctx context.Context, probeID, fromMS, toMS int64) ([]store.ProbeHour, error)
	ListStatusIncidents(ctx context.Context, pageID, beforeID int64, limit int) ([]store.StatusIncident, error)
}

func buildView(ctx context.Context, src viewSource, page *store.StatusPage, now time.Time) (*PublicView, error) {
	var items []Item
	if err := json.Unmarshal([]byte(page.Items), &items); err != nil {
		return nil, fmt.Errorf("statuspage: decode items of page %d: %w", page.ID, err)
	}
	nowMS := now.UnixMilli()
	v := &PublicView{
		Title: page.Title, Description: page.Description, Theme: page.Theme,
		Items: make([]PublicItem, 0, len(items)), Incidents: []PublicIncident{}, GeneratedAt: nowMS,
	}
	for _, it := range items {
		pi := PublicItem{Name: it.Name, Type: it.Type, Status: StatusUnknown, History: []*float64{}}
		var err error
		switch it.Type {
		case ItemDevice:
			pi.History = make([]*float64, historyDays)
			err = fillDevice(ctx, src, &pi, it.ID, nowMS)
		case ItemProbe:
			pi.History = make([]*float64, historyDays)
			err = fillProbe(ctx, src, &pi, it.ID, nowMS)
		}
		if err != nil {
			return nil, err
		}
		v.Items = append(v.Items, pi)
	}
	v.Overall = overall(v.Items)

	incidents, err := src.ListStatusIncidents(ctx, page.ID, 0, maxPublicIncidents)
	if err != nil {
		return nil, err
	}
	for _, in := range incidents {
		v.Incidents = append(v.Incidents, PublicIncident{
			Title: in.Title, Status: in.Status, Body: in.Body, CreatedAt: in.CreatedAt, UpdatedAt: in.UpdatedAt,
		})
	}
	return v, nil
}

// dayWindow returns the i-th of the last historyDays UTC days, oldest
// first; the last one ends now.
func dayWindow(i int, nowMS int64) (from, to int64) {
	from = floorDay(nowMS) - int64(historyDays-1-i)*dayMS
	return from, min(from+dayMS, nowMS)
}

func fillDevice(ctx context.Context, src viewSource, pi *PublicItem, id, nowMS int64) error {
	st, err := src.StatusDeviceState(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil // deleted after the page was configured: stays unknown
	}
	if err != nil {
		return err
	}
	pi.Status = deviceStatus(st, nowMS)
	if st.LastSeen == 0 {
		return nil
	}
	down, err := src.OfflineIntervals(ctx, id, nowMS-30*dayMS, nowMS)
	if err != nil {
		return err
	}
	pi.Uptime24h = deviceUptime(down, st.CreatedAt, nowMS-dayMS, nowMS)
	pi.Uptime7d = deviceUptime(down, st.CreatedAt, nowMS-7*dayMS, nowMS)
	pi.Uptime30d = deviceUptime(down, st.CreatedAt, nowMS-30*dayMS, nowMS)
	for i := range pi.History {
		from, to := dayWindow(i, nowMS)
		pi.History[i] = deviceUptime(down, st.CreatedAt, from, to)
	}
	return nil
}

func fillProbe(ctx context.Context, src viewSource, pi *PublicItem, id, nowMS int64) error {
	st, err := src.StatusProbeState(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	pi.Status = probeStatus(st)
	hours, err := src.ProbeHourly(ctx, id, floorHour(nowMS-30*dayMS), nowMS)
	if err != nil {
		return err
	}
	pi.Uptime24h = probeUptime(hours, floorHour(nowMS-dayMS), nowMS)
	pi.Uptime7d = probeUptime(hours, floorHour(nowMS-7*dayMS), nowMS)
	pi.Uptime30d = probeUptime(hours, floorHour(nowMS-30*dayMS), nowMS)
	for i := range pi.History {
		from, _ := dayWindow(i, nowMS)
		pi.History[i] = probeUptime(hours, from, from+dayMS)
	}
	return nil
}

func deviceStatus(st *store.StatusDeviceState, nowMS int64) string {
	switch {
	case st.LastSeen == 0:
		return StatusUnknown
	case st.OfflineFiring || nowMS-st.LastSeen > staleAfterMS:
		return StatusDown
	default:
		return StatusUp
	}
}

func probeStatus(st *store.StatusProbeState) string {
	switch {
	case !st.Enabled || st.LastOK == nil:
		return StatusUnknown
	case *st.LastOK:
		return StatusUp
	case st.AlertFiring:
		return StatusDown
	default:
		return StatusDegraded
	}
}

// overall summarises the items with a known status.
func overall(items []PublicItem) string {
	var known, down, degraded int
	for _, it := range items {
		switch it.Status {
		case StatusUp:
			known++
		case StatusDown:
			known++
			down++
		case StatusDegraded:
			known++
			degraded++
		}
	}
	switch {
	case known == 0:
		return StatusUnknown
	case down == known:
		return StatusDown
	case down+degraded > 0:
		return StatusDegraded
	default:
		return StatusUp
	}
}
```

- [ ] **Step 8: 运行，确认通过**

Run: `go test -tags nowebui ./hub/statuspage/ -v`
Expected: 全部 PASS，含 `TestDeviceStatus`（5）、`TestProbeStatus`（5）、`TestOverall`（9）、`TestBuildViewFromFixture`、`TestBuildViewUnknownItems`。

- [ ] **Step 9: 提交**

```bash
git add hub/statuspage/uptime.go hub/statuspage/uptime_test.go hub/statuspage/view.go hub/statuspage/view_test.go hub/statuspage/fixture_test.go
git commit -m "feat(statuspage): compute uptime and build the public view"
```

---

### Task 13: statuspage——徽章 SVG 与按 IP 限流

两个互不依赖的小部件，任务 14 的公开处理器会用到。

- 徽章：左半深灰底显示条目的对外显示名，右半按状态着色显示状态词（`up` 绿、`down` 红、`degraded` 黄、`unknown` 灰）。显示名最多 40 个字符，超出截断加省略号；全部文本做 XML 转义。宽度按字符数估算（非 CJK 每字符 6.6px，CJK 每字符 11px，每段左右各留 5px）。
- 限流：固定窗口。每个键（客户端 IP）在从其第一次请求起的 1 分钟窗口内最多 60 次；超出时返回距窗口结束的时间，供 `Retry-After` 使用。过期的键每个窗口清扫一次，内存占用有界。时间取自注入的时钟。

**Files:**
- Create: `hub/statuspage/badge.go`
- Create: `hub/statuspage/badge_test.go`
- Create: `hub/statuspage/ratelimit.go`
- Create: `hub/statuspage/ratelimit_test.go`

**Interfaces:**
- Consumes: 任务 12 的常量 `StatusUp`、`StatusDown`、`StatusDegraded`、`StatusUnknown`（值分别为 `"up"`、`"down"`、`"degraded"`、`"unknown"`）；`clock.Clock`（`Now() time.Time`）、`clock.NewFake(start) *clock.Fake`、`(*clock.Fake).Advance(d)`。
- Produces（`package statuspage`）：

```go
// badgeSVG renders a two-part status badge. An unrecognised status is drawn as unknown.
func badgeSVG(label, status string) []byte

type rateLimiter struct{ /* … */ }
func newRateLimiter(clk clock.Clock, limit int, window time.Duration) *rateLimiter
// allow records one request for key. When the key is over its limit it
// returns false and the time until its window ends.
func (l *rateLimiter) allow(key string) (ok bool, retryAfter time.Duration)
```

- [ ] **Step 1: 写失败的测试**

创建 `hub/statuspage/badge_test.go`：

```go
package statuspage

import (
	"bytes"
	"encoding/xml"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// wellFormed fails the test unless svg parses as XML.
func wellFormed(t *testing.T, svg []byte) {
	t.Helper()
	dec := xml.NewDecoder(bytes.NewReader(svg))
	for {
		if _, err := dec.Token(); err == io.EOF {
			return
		} else if err != nil {
			t.Fatalf("badge is not well-formed XML: %v\n%s", err, svg)
		}
	}
}

var widthRe = regexp.MustCompile(`^<svg xmlns="http://www.w3.org/2000/svg" width="(\d+)" height="20"`)

func badgeWidth(t *testing.T, svg []byte) int {
	t.Helper()
	m := widthRe.FindSubmatch(svg)
	if m == nil {
		t.Fatalf("no width in %s", svg)
	}
	w, _ := strconv.Atoi(string(m[1]))
	return w
}

func TestBadgeSVG(t *testing.T) {
	cases := []struct {
		status, color string
	}{
		{StatusUp, "#2da44e"}, {StatusDown, "#cf222e"}, {StatusDegraded, "#bf8700"}, {StatusUnknown, "#6e7781"},
	}
	for _, tc := range cases {
		t.Run(tc.status, func(t *testing.T) {
			svg := badgeSVG("Public API", tc.status)
			wellFormed(t, svg)
			s := string(svg)
			for _, want := range []string{">Public API</text>", ">" + tc.status + "</text>", `fill="` + tc.color + `"`} {
				if !strings.Contains(s, want) {
					t.Errorf("badge lacks %q:\n%s", want, s)
				}
			}
		})
	}
}

func TestBadgeSVGEscapesLabel(t *testing.T) {
	svg := badgeSVG(`<script>alert("x")</script> & co`, StatusUp)
	wellFormed(t, svg)
	if strings.Contains(string(svg), "<script>") {
		t.Fatalf("label was not escaped:\n%s", svg)
	}
	if !strings.Contains(string(svg), "&lt;script&gt;") {
		t.Fatalf("escaped label missing:\n%s", svg)
	}
}

func TestBadgeSVGUnknownStatusAndLongLabel(t *testing.T) {
	svg := string(badgeSVG("x", "exploded"))
	if !strings.Contains(svg, ">unknown</text>") || !strings.Contains(svg, "#6e7781") {
		t.Errorf("unrecognised status not drawn as unknown:\n%s", svg)
	}

	long := strings.Repeat("a", 60)
	svg = string(badgeSVG(long, StatusUp))
	if strings.Contains(svg, long) || !strings.Contains(svg, strings.Repeat("a", 39)+"…</text>") {
		t.Errorf("long label not truncated to 40 characters:\n%s", svg)
	}
}

func TestBadgeSVGWidth(t *testing.T) {
	short := badgeWidth(t, badgeSVG("API", StatusUp))
	longer := badgeWidth(t, badgeSVG("Public API gateway", StatusUp))
	cjk := badgeWidth(t, badgeSVG("接口", StatusUp))
	latin := badgeWidth(t, badgeSVG("ab", StatusUp))
	if longer <= short {
		t.Errorf("width does not grow with the label: %d vs %d", short, longer)
	}
	if cjk <= latin {
		t.Errorf("CJK label is not wider than a Latin label of equal length: %d vs %d", cjk, latin)
	}
	wellFormed(t, badgeSVG("接口", StatusDegraded))
}
```

创建 `hub/statuspage/ratelimit_test.go`：

```go
package statuspage

import (
	"fmt"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

func TestRateLimiter(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	l := newRateLimiter(clk, 3, time.Minute)

	for i := 1; i <= 3; i++ {
		if ok, _ := l.allow("a"); !ok {
			t.Fatalf("request %d of 3 was rejected", i)
		}
	}
	clk.Advance(20 * time.Second)
	ok, retry := l.allow("a")
	if ok || retry != 40*time.Second {
		t.Fatalf("4th request: ok = %v, retry = %v; want rejected with 40s left", ok, retry)
	}
	// Another key has its own budget.
	if ok, _ := l.allow("b"); !ok {
		t.Fatalf("key b was rejected because of key a")
	}

	clk.Advance(39 * time.Second)
	if ok, _ := l.allow("a"); ok {
		t.Fatalf("request allowed one second before the window ended")
	}
	clk.Advance(1 * time.Second)
	if ok, _ := l.allow("a"); !ok {
		t.Fatalf("request rejected after the window ended")
	}
}

func TestRateLimiterForgetsExpiredKeys(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	l := newRateLimiter(clk, 60, time.Minute)
	for i := 0; i < 1000; i++ {
		l.allow(fmt.Sprintf("198.51.100.%d", i))
	}
	clk.Advance(61 * time.Second)
	l.allow("fresh")
	if n := len(l.buckets); n != 1 {
		t.Fatalf("limiter holds %d keys after their windows ended, want 1", n)
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/statuspage/ -run "TestBadge|TestRateLimiter" -v`
Expected: 编译失败，含 `undefined: badgeSVG` 和 `undefined: newRateLimiter`。

- [ ] **Step 3: 实现徽章**

创建 `hub/statuspage/badge.go`：

```go
package statuspage

import (
	"fmt"
	"html"
	"math"
)

const badgeMaxLabel = 40

var badgeColors = map[string]string{
	StatusUp:       "#2da44e",
	StatusDown:     "#cf222e",
	StatusDegraded: "#bf8700",
	StatusUnknown:  "#6e7781",
}

// badgeTextWidth estimates the rendered width of s at 11px plus 5px of
// padding on each side. CJK and other wide runes count as 11px.
func badgeTextWidth(s string) int {
	w := 0.0
	for _, r := range s {
		if r >= 0x2E80 {
			w += 11
		} else {
			w += 6.6
		}
	}
	return int(math.Ceil(w)) + 10
}

// badgeSVG renders a two-part status badge: the label on a dark
// background, the status on a colour. An unrecognised status is drawn as
// unknown.
func badgeSVG(label, status string) []byte {
	if r := []rune(label); len(r) > badgeMaxLabel {
		label = string(r[:badgeMaxLabel-1]) + "…"
	}
	color, ok := badgeColors[status]
	if !ok {
		status, color = StatusUnknown, badgeColors[StatusUnknown]
	}
	lw, sw := badgeTextWidth(label), badgeTextWidth(status)
	total := lw + sw
	// html.EscapeString escapes < > & ' " with entities that are also
	// valid in XML.
	el, es := html.EscapeString(label), html.EscapeString(status)

	return []byte(fmt.Sprintf(
		`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="20" role="img" aria-label="%s: %s">`+
			`<title>%s: %s</title>`+
			`<clipPath id="r"><rect width="%d" height="20" rx="3"/></clipPath>`+
			`<g clip-path="url(#r)">`+
			`<rect width="%d" height="20" fill="#555"/>`+
			`<rect x="%d" width="%d" height="20" fill="%s"/>`+
			`</g>`+
			`<g fill="#fff" text-anchor="middle" font-family="Verdana,Geneva,DejaVu Sans,sans-serif" font-size="11">`+
			`<text x="%.1f" y="14">%s</text>`+
			`<text x="%.1f" y="14">%s</text>`+
			`</g></svg>`,
		total, el, es,
		el, es,
		total,
		lw,
		lw, sw, color,
		float64(lw)/2, el,
		float64(lw)+float64(sw)/2, es,
	))
}
```

- [ ] **Step 4: 实现限流**

创建 `hub/statuspage/ratelimit.go`：

```go
package statuspage

import (
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// rateLimiter is a fixed-window limiter: each key gets limit requests in
// the window that starts with its first request.
type rateLimiter struct {
	clk    clock.Clock
	limit  int
	window time.Duration

	mu      sync.Mutex
	buckets map[string]*rateBucket
	sweptAt time.Time
}

type rateBucket struct {
	start time.Time
	n     int
}

func newRateLimiter(clk clock.Clock, limit int, window time.Duration) *rateLimiter {
	return &rateLimiter{clk: clk, limit: limit, window: window, buckets: map[string]*rateBucket{}}
}

// allow records one request for key. When the key is over its limit it
// returns false and the time until its window ends.
func (l *rateLimiter) allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clk.Now()

	// Drop expired keys once per window so the map cannot grow without bound.
	if now.Sub(l.sweptAt) >= l.window {
		for k, b := range l.buckets {
			if now.Sub(b.start) >= l.window {
				delete(l.buckets, k)
			}
		}
		l.sweptAt = now
	}

	b := l.buckets[key]
	if b == nil || now.Sub(b.start) >= l.window {
		b = &rateBucket{start: now}
		l.buckets[key] = b
	}
	if b.n >= l.limit {
		return false, b.start.Add(l.window).Sub(now)
	}
	b.n++
	return true, 0
}
```

- [ ] **Step 5: 运行，确认通过**

Run: `go test -tags nowebui ./hub/statuspage/ -run "TestBadge|TestRateLimiter" -v`
Expected: `TestBadgeSVG`（4 个子测试）、`TestBadgeSVGEscapesLabel`、`TestBadgeSVGUnknownStatusAndLongLabel`、`TestBadgeSVGWidth`、`TestRateLimiter`、`TestRateLimiterForgetsExpiredKeys` 全部 PASS。

- [ ] **Step 6: 提交**

```bash
git add hub/statuspage/badge.go hub/statuspage/badge_test.go hub/statuspage/ratelimit.go hub/statuspage/ratelimit_test.go
git commit -m "feat(statuspage): add status badge and per-key rate limiter"
```

---

### Task 14: statuspage——公开处理器（接口、缓存、发布规则、独立域名、页面外壳）

公开状态页分成两部分，分工如下（第 1 期规格 19.3）：

1. **公开 JSON 与徽章是普通的 API 路由**，用第 1 期计划 4 提供的 `(*api.Server).HandlePublic(pattern string, h http.HandlerFunc)` 登记：没有认证、没有 CSRF 检查、没有自动审计；初始化完成前和其他 `/api/v1/` 路径一样返回 `409 setup_required`。对应的 OpenAPI 操作是 `security: []` 且不带 `x-min-role`（任务 5 已写好）。`(*Public).RegisterRoutes(srv)` 负责登记这两条路由。不要用 `Handle` 登记它们——`Handle` 传入非法角色会 panic。
2. **独立域名隔离与页面外壳是最外层中间件 `Public.Wrap(next)`**。独立域名要求「该域名下除公开接口和静态资源外的所有路径返回 404」，而 `api.Server` 之外还有网页回退、`/ws/agent`、`/install.sh` 等路径，所以这个判断只能放在所有路由之前；`/status/<slug>` 要做到「未发布则 404」，也不能落进通用的单页应用回退。`Wrap` **不自己响应任何 JSON**：独立域名下属于本页的两条公开接口路径原样交给 `next`，由第 1 条登记的路由响应。

```
请求
 └─ Host 命中某个状态页的 domain？
     ├─ 是（独立域名模式；只处理 GET/HEAD，其余一律 404）
     │    ├─ /                              → 该页面的外壳
     │    ├─ /status/<本页 slug>            → 该页面的外壳
     │    ├─ /api/v1/public/status/<本页 slug>[/badge/N.svg] → next（api.Server 上的公开路由）
     │    ├─ 网页构建产物中存在的非 .html 文件 → 静态资源
     │    └─ 其他（/login、/api/v1/me、/healthz、/ws/agent、别的 slug…）→ 404
     └─ 否（面板主机）
          ├─ /status/<slug>                 → 已发布则返回外壳，否则 404
          └─ 其他（含 /api/v1/public/status/…）→ next（原有的服务端处理器）
```

行为细则：

- **发布规则**：`slug` 不存在或 `published=0` 时，JSON、徽章、`/status/<slug>` 都返回 404。独立域名绑定在未发布的页面上时，该域名仍处于独立域名模式（全部 404，不会退回面板）。
- **缓存**：每个 slug 的公开视图缓存 30 秒（注入时钟）；`Invalidate()` 清空（管理接口每次变更后调用）。域名表同样缓存 30 秒并随 `Invalidate()` 清空。不缓存 404。
- **限流**：只针对公开接口（JSON 与徽章），每个客户端 IP 每分钟 60 次；超出返回 429、`Retry-After`（秒）和 `{"error":{"code":"rate_limited",…}}`。客户端 IP 由注入的函数给出，缺省取 `RemoteAddr` 的主机部分。
- **页面外壳**：读取网页构建产物的 `index.html`，在 `</head>` 前插入 `<meta name="ovp-status-slug" content="<slug>">` 后返回。网页（计划 6）启动时读到这个 `meta` 就只渲染公开状态页、不加载任何内部接口；在独立域名的根路径上这是它得知 slug 的唯一途径。
- **响应头**：公开接口带 `Cache-Control: public, max-age=30`，安全响应头（含 `X-Content-Type-Options: nosniff`）由 `api.Server.Handler()` 统一加上；外壳不经过 `api.Server`，自己带第 1 期规格第 10 节的四个安全响应头和 `Cache-Control: no-cache`。
- 徽章路由的最后一段是整段路径参数 `{file}`，取值形如 `<N>.svg`，`N` 是公开视图 `items` 数组的下标（从 0 开始，标题也占位）；标题、越界或格式不对都返回 404。Go 的路由模式不支持 `{index}.svg` 这种段内通配，所以处理器里手工解析这一段。
- 公开路由只登记了 `GET`（Go 的 `GET` 模式同时匹配 `HEAD`）。对同一路径的其他方法由 `api.Server` 按它对未登记路由的通用规则回答（404 或 405），本包不干预。
- `Host` 比较忽略大小写、端口和结尾的点。只看 `Host` 头，不看 `X-Forwarded-Host`。本任务没有任何依赖请求协议的逻辑；今后若需要判断是否 HTTPS，一律用 `api.IsHTTPS(r)`，不要自己读 `r.TLS` 或 `X-Forwarded-Proto`。

**Files:**
- Create: `hub/statuspage/public.go`
- Create: `hub/statuspage/public_test.go`

**Interfaces:**
- Consumes:
  - 第 1 期计划 4：`(*api.Server).HandlePublic(pattern string, h http.HandlerFunc)`、`(*api.Server).Handler() http.Handler`、`api.WriteJSON(w http.ResponseWriter, status int, v any)`；`clock.Clock`。
  - 任务 3：`(*store.Store).StatusPageBySlug(ctx, slug string) (*store.StatusPage, error)`（`store.ErrNotFound`）、`(*store.Store).ListStatusDomains(ctx) ([]store.StatusDomain, error)`，`store.StatusDomain{Domain, Slug string; Published bool}`。
  - 任务 5：`proto/openapi.yaml` 中的 `getPublicStatus`（`/api/v1/public/status/{slug}`）与 `getPublicStatusBadge`（`/api/v1/public/status/{slug}/badge/{file}`），均为 `security: []`。
  - 任务 11：`slugRe`（`^[a-z0-9-]{1,40}$`）、`hostOnly(h string) string`、`ItemHeading`、`Invalidator` 接口、`RegisterRoutes(srv *api.Server, st *store.Store, clk clock.Clock, inv Invalidator)`；测试辅助 `newEnv(t)`、`decode[T]`、`execSQL`。
  - 任务 12：`PublicView`（字段 `Items []PublicItem`，`PublicItem{Name, Type, Status string; …}`）、`buildView(ctx, src viewSource, page *store.StatusPage, now time.Time) (*PublicView, error)`（`*store.Store` 满足 `viewSource`）；测试夹具 `seedFixture(t, env *hubtest.Env, published bool, domain string) *store.StatusPage` 与常量 `fxSlug = "main"`（页面标题 `"Example Status"`，items 为 `[标题 "Core", 设备 "Public API", 探测 "Website"]`，设备与探测状态均为 `up`）。
  - 任务 13：`badgeSVG(label, status string) []byte`、`newRateLimiter(clk clock.Clock, limit int, window time.Duration) *rateLimiter`、`(*rateLimiter).allow(key string) (bool, time.Duration)`。
  - 第 1 期计划 4 的 `hub/hubtest`：`(*Env).Do/DoRaw(role auth.Role, method, path string, body any) *hubtest.Response`、`hubtest.Anonymous`、`hubtest.Origin`、`hubtest.RemoteAddr`、字段 `Env.Server`、`Env.Store`、`Env.Clock` 与 **`Env.Handler`**。`Do`/`DoRaw` 把请求交给 `Env.Handler`（初值为 `Server.Handler()`）；本任务的测试把它改赋为 `pub.Wrap(env.Server.Handler())`，于是 `Do` 发出的请求也先经过 `Wrap`。这只是给一个导出字段赋值，没有改动 `hubtest`。
- Produces（`package statuspage`）：

```go
type PublicOptions struct {
	Store    *store.Store
	Clock    clock.Clock
	WebFS    fs.FS                       // root of the built web panel (holds index.html); nil disables the page shell and assets
	ClientIP func(*http.Request) string  // nil: host part of RemoteAddr
}
type Public struct{ /* … */ }
func NewPublic(o PublicOptions) *Public
func (p *Public) Invalidate()                        // implements Invalidator; safe on a nil receiver
func (p *Public) RegisterRoutes(srv *api.Server)      // the two public API routes, via srv.HandlePublic
func (p *Public) Wrap(next http.Handler) http.Handler // must be the outermost handler of the hub
```

测试辅助（`public_test.go`，任务 15 复用）。`hubtest.Do` 不能改 `Host` 头和客户端地址，所以需要这些的请求由本包的三个小函数自己构造，它们返回 `*httptest.ResponseRecorder`（字段是 `Code`、`Body`，与 `hubtest.Response` 的 `Status`、`Body` 不同，注意区分）：

```go
var testWebFS fstest.MapFS // index.html, assets/app.js, favicon.ico
// publicEnv seeds the fixture, registers the public and the management
// routes and serves everything through Public.Wrap around the real API server.
func publicEnv(t *testing.T, published bool, domain string) (*hubtest.Env, *Public)
// panelStub stands in for the hub behind Wrap: the public status API is
// served by the real API server, everything else answers 418.
func panelStub(env *hubtest.Env) http.Handler
// newReq builds an anonymous request like hubtest does (same origin and
// client address); host "" keeps the panel host "hub.test".
func newReq(method, host, path string, body io.Reader) *http.Request
func serve(env *hubtest.Env, req *http.Request) *httptest.ResponseRecorder // through env.Handler
func getOn(env *hubtest.Env, host, path string) *httptest.ResponseRecorder // anonymous GET
```

- [ ] **Step 1: 写失败的测试**

创建 `hub/statuspage/public_test.go`：

```go
package statuspage

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

const testDomain = "status.example.test"

var testWebFS = fstest.MapFS{
	"index.html":    {Data: []byte(`<!doctype html><html><head><title>OmniViewPlus</title></head><body><div id="app"></div></body></html>`)},
	"assets/app.js": {Data: []byte(`console.log("app")`)},
	"favicon.ico":   {Data: []byte{0, 0, 1, 0}},
}

// publicEnv seeds the fixture, registers the public and the management
// routes and serves everything through Public.Wrap around the real API
// server. hubtest's Do and DoRaw send their requests to env.Handler, so
// they pass through Wrap as well.
func publicEnv(t *testing.T, published bool, domain string) (*hubtest.Env, *Public) {
	t.Helper()
	env := newEnv(t)
	seedFixture(t, env, published, domain)
	pub := NewPublic(PublicOptions{Store: env.Store, Clock: env.Clock, WebFS: testWebFS})
	pub.RegisterRoutes(env.Server)
	RegisterRoutes(env.Server, env.Store, env.Clock, pub)
	env.Handler = pub.Wrap(env.Server.Handler())
	return env, pub
}

// panelStub stands in for the hub behind Wrap. The public status API is
// served by the real API server; everything else answers 418, so a 418
// proves that Wrap let a request through to the panel.
func panelStub(env *hubtest.Env) http.Handler {
	apiHandler := env.Server.Handler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, apiPrefix) {
			apiHandler.ServeHTTP(w, r)
			return
		}
		w.WriteHeader(http.StatusTeapot)
	})
}

// newReq builds an anonymous request the way hubtest does (same origin
// and client address). host "" keeps the panel host "hub.test".
func newReq(method, host, path string, body io.Reader) *http.Request {
	req := httptest.NewRequest(method, hubtest.Origin+path, body)
	req.RemoteAddr = hubtest.RemoteAddr
	if host != "" {
		req.Host = host
	}
	return req
}

// serve sends req through env.Handler.
func serve(env *hubtest.Env, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	env.Handler.ServeHTTP(rec, req)
	return rec
}

// getOn sends an anonymous GET with the given Host header.
func getOn(env *hubtest.Env, host, path string) *httptest.ResponseRecorder {
	return serve(env, newReq(http.MethodGet, host, path, nil))
}

const (
	jsonPath  = "/api/v1/public/status/" + fxSlug
	badgePath = "/api/v1/public/status/" + fxSlug + "/badge/"
	shellMeta = `<meta name="ovp-status-slug" content="` + fxSlug + `"></head>`
)

func TestPublicStatusJSON(t *testing.T) {
	env, _ := publicEnv(t, true, "")
	rec := env.Do(hubtest.Anonymous, http.MethodGet, jsonPath, nil)
	if rec.Status != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Status, rec.Body)
	}
	v := decode[PublicView](t, rec)
	if v.Title != "Example Status" || v.Overall != StatusUp || len(v.Items) != 3 || len(v.Incidents) != 1 ||
		v.Items[1].Name != "Public API" || v.Items[1].Status != StatusUp || v.Items[2].Name != "Website" {
		t.Fatalf("view: %+v", v)
	}
	if got := rec.Header.Get("Cache-Control"); got != "public, max-age=30" {
		t.Errorf("Cache-Control = %q", got)
	}
	if got := rec.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q", got)
	}
	// Only GET is registered. DoRaw: the spec declares no POST operation
	// here, so there is no contract to check. The API server answers an
	// unregistered method with 404 or 405; either is fine.
	if rec = env.DoRaw(hubtest.Anonymous, http.MethodPost, jsonPath, map[string]any{}); rec.Status != http.StatusNotFound && rec.Status != http.StatusMethodNotAllowed {
		t.Errorf("POST = %d, want 404 or 405", rec.Status)
	}
}

// Phase-1 plan 4: a route registered with HandlePublic never authenticates
// (Server.serve returns h(w, r) before calling Authenticate), so credentials
// are ignored either way: a valid Bearer token is not required, and an
// invalid or malformed one is not rejected with 401.
func TestPublicRoutesNeedNoLoginButAcceptOne(t *testing.T) {
	env, _ := publicEnv(t, true, "")
	for _, role := range []auth.Role{hubtest.Anonymous, hubtest.ReadOnly, auth.RoleViewer, auth.RoleAdmin} {
		if rec := env.Do(role, http.MethodGet, jsonPath, nil); rec.Status != http.StatusOK {
			t.Errorf("GET as %q = %d, want 200", role, rec.Status)
		}
	}
	for _, header := range []string{"Bearer ovp_pat_not-a-real-token", "Bearer", "Basic Zm9vOmJhcg=="} {
		req := newReq(http.MethodGet, "", jsonPath, nil)
		req.Header.Set("Authorization", header)
		if rec := serve(env, req); rec.Code != http.StatusOK {
			t.Errorf("GET with Authorization %q = %d %s, want 200 (public routes ignore credentials)", header, rec.Code, rec.Body)
		}
	}
}

func TestPublicUnpublishedOrMissingIs404(t *testing.T) {
	env, _ := publicEnv(t, false, "")
	for _, p := range []string{jsonPath, badgePath + "1.svg", "/api/v1/public/status/nope", "/api/v1/public/status/nope/badge/0.svg"} {
		rec := env.Do(hubtest.Anonymous, http.MethodGet, p, nil)
		if rec.Status != http.StatusNotFound || rec.ErrorCode() != "not_found" {
			t.Errorf("GET %s = %d %q, want 404 not_found", p, rec.Status, rec.ErrorCode())
		}
	}
	for _, p := range []string{"/status/" + fxSlug, "/status/nope", "/status/Not%20A%20Slug"} {
		if rec := env.DoRaw(hubtest.Anonymous, http.MethodGet, p, nil); rec.Status != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", p, rec.Status)
		}
	}
}

func TestPublicBadge(t *testing.T) {
	env, _ := publicEnv(t, true, "")

	rec := env.Do(hubtest.Anonymous, http.MethodGet, badgePath+"1.svg", nil)
	if rec.Status != http.StatusOK || !strings.HasPrefix(rec.Header.Get("Content-Type"), "image/svg+xml") {
		t.Fatalf("badge 1: %d %q", rec.Status, rec.Header.Get("Content-Type"))
	}
	if body := string(rec.Body); !strings.Contains(body, ">Public API</text>") || !strings.Contains(body, ">up</text>") {
		t.Fatalf("badge 1 body: %s", body)
	}
	rec = env.Do(hubtest.Anonymous, http.MethodGet, badgePath+"2.svg", nil)
	if rec.Status != http.StatusOK || !strings.Contains(string(rec.Body), ">Website</text>") {
		t.Fatalf("badge 2: %d %s", rec.Status, rec.Body)
	}

	// 0 is a heading, 3 is out of range, the rest are malformed.
	for _, name := range []string{"0.svg", "3.svg", "x.svg", "-1.svg", "1.png", "1", ".svg", "12345.svg", "1.svg/extra"} {
		if rec := env.DoRaw(hubtest.Anonymous, http.MethodGet, badgePath+name, nil); rec.Status != http.StatusNotFound {
			t.Errorf("GET badge/%s = %d, want 404", name, rec.Status)
		}
	}
}

func TestPublicCacheAndInvalidate(t *testing.T) {
	env, pub := publicEnv(t, true, "")
	title := func() string {
		t.Helper()
		rec := env.DoRaw(hubtest.Anonymous, http.MethodGet, jsonPath, nil)
		if rec.Status != http.StatusOK {
			t.Fatalf("status = %d, body %s", rec.Status, rec.Body)
		}
		return decode[PublicView](t, rec).Title
	}

	if got := title(); got != "Example Status" {
		t.Fatalf("title = %q", got)
	}
	// A change that bypasses the management API stays invisible for 30 seconds.
	execSQL(t, env, `UPDATE status_pages SET title = 'Changed' WHERE slug = ?`, fxSlug)
	if got := title(); got != "Example Status" {
		t.Fatalf("title right after the change = %q, want the cached one", got)
	}
	env.Clock.Advance(29 * time.Second)
	if got := title(); got != "Example Status" {
		t.Fatalf("title after 29s = %q, want the cached one", got)
	}
	env.Clock.Advance(1 * time.Second)
	if got := title(); got != "Changed" {
		t.Fatalf("title after 30s = %q, want Changed", got)
	}

	execSQL(t, env, `UPDATE status_pages SET title = 'Again' WHERE slug = ?`, fxSlug)
	pub.Invalidate()
	if got := title(); got != "Again" {
		t.Fatalf("title after Invalidate = %q, want Again", got)
	}

	// The management API invalidates on its own.
	rec := env.Do(auth.RoleOperator, http.MethodPost, "/api/v1/status-pages/1/incidents", map[string]any{"title": "Fresh incident", "status": "investigating"})
	if rec.Status != http.StatusCreated {
		t.Fatalf("create incident: %d %s", rec.Status, rec.Body)
	}
	v := decode[PublicView](t, env.DoRaw(hubtest.Anonymous, http.MethodGet, jsonPath, nil))
	if len(v.Incidents) != 2 || v.Incidents[0].Title != "Fresh incident" {
		t.Fatalf("incidents after a management change: %+v", v.Incidents)
	}
}

func TestPublicRateLimit(t *testing.T) {
	env, _ := publicEnv(t, true, "")
	for i := 1; i <= 60; i++ {
		// Mix JSON and badge requests: they share one budget.
		p := jsonPath
		if i%2 == 0 {
			p = badgePath + "1.svg"
		}
		if rec := env.DoRaw(hubtest.Anonymous, http.MethodGet, p, nil); rec.Status != http.StatusOK {
			t.Fatalf("request %d = %d, want 200", i, rec.Status)
		}
	}
	rec := env.Do(hubtest.Anonymous, http.MethodGet, jsonPath, nil)
	if rec.Status != http.StatusTooManyRequests || rec.ErrorCode() != "rate_limited" || rec.Header.Get("Retry-After") != "60" {
		t.Fatalf("61st request = %d %q, Retry-After %q; want 429 rate_limited and 60", rec.Status, rec.ErrorCode(), rec.Header.Get("Retry-After"))
	}

	// Another client is not affected.
	other := newReq(http.MethodGet, "", jsonPath, nil)
	other.RemoteAddr = "198.51.100.9:40000"
	if rec := serve(env, other); rec.Code != http.StatusOK {
		t.Fatalf("other client = %d, want 200", rec.Code)
	}
	// The page shell is not rate limited.
	if rec := env.DoRaw(hubtest.Anonymous, http.MethodGet, "/status/"+fxSlug, nil); rec.Status != http.StatusOK {
		t.Fatalf("page shell while limited = %d, want 200", rec.Status)
	}

	env.Clock.Advance(time.Minute)
	if rec := env.DoRaw(hubtest.Anonymous, http.MethodGet, jsonPath, nil); rec.Status != http.StatusOK {
		t.Fatalf("after the window = %d, want 200", rec.Status)
	}
}

func TestPublicClientIPOption(t *testing.T) {
	env := newEnv(t)
	seedFixture(t, env, true, "")
	pub := NewPublic(PublicOptions{Store: env.Store, Clock: env.Clock, WebFS: testWebFS,
		ClientIP: func(r *http.Request) string { return r.Header.Get("X-Test-Client") }})
	pub.RegisterRoutes(env.Server)
	env.Handler = pub.Wrap(env.Server.Handler())

	// 70 requests from 70 "clients" behind one RemoteAddr are all served.
	for i := 0; i < 70; i++ {
		req := newReq(http.MethodGet, "", jsonPath, nil)
		req.Header.Set("X-Test-Client", fmt.Sprintf("client-%d", i))
		if rec := serve(env, req); rec.Code != http.StatusOK {
			t.Fatalf("client %d = %d, want 200", i, rec.Code)
		}
	}
}

func TestStatusPageShellOnPanelHost(t *testing.T) {
	env, _ := publicEnv(t, true, "")
	rec := env.DoRaw(hubtest.Anonymous, http.MethodGet, "/status/"+fxSlug, nil)
	if rec.Status != http.StatusOK || !strings.HasPrefix(rec.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("shell: %d %q", rec.Status, rec.Header.Get("Content-Type"))
	}
	if !strings.Contains(string(rec.Body), shellMeta) {
		t.Fatalf("shell lacks the slug meta tag:\n%s", rec.Body)
	}
	for header, want := range map[string]string{
		"Content-Security-Policy": "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; connect-src 'self'",
		"X-Frame-Options":         "DENY",
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "no-referrer",
		"Cache-Control":           "no-cache",
	} {
		if got := rec.Header.Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
	for _, p := range []string{"/status/" + fxSlug + "/extra", "/status/"} {
		if rec := env.DoRaw(hubtest.Anonymous, http.MethodGet, p, nil); rec.Status != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", p, rec.Status)
		}
	}
	if rec := env.DoRaw(hubtest.Anonymous, http.MethodPost, "/status/"+fxSlug, nil); rec.Status != http.StatusNotFound {
		t.Errorf("POST shell = %d, want 404", rec.Status)
	}
}

func TestWrapPassesEverythingElseThroughOnPanelHost(t *testing.T) {
	env, pub := publicEnv(t, true, testDomain)
	env.Handler = pub.Wrap(panelStub(env))

	for _, p := range []string{"/", "/login", "/api/v1/me", "/assets/app.js", "/status", "/statusx/main", "/api/v1/public/statusx"} {
		if rec := getOn(env, "", p); rec.Code != http.StatusTeapot {
			t.Errorf("GET %s on the panel host = %d, want it passed to the next handler", p, rec.Code)
		}
	}
	// The public API is not Wrap's business on the panel host: it reaches
	// the route registered with HandlePublic.
	if rec := getOn(env, "", jsonPath); rec.Code != http.StatusOK {
		t.Errorf("public JSON on the panel host = %d, want 200", rec.Code)
	}
}

func TestCustomDomainRouting(t *testing.T) {
	env, pub := publicEnv(t, true, testDomain)
	// Behind Wrap everything but the public status API answers 418, which
	// proves that nothing else gets through on the custom domain.
	env.Handler = pub.Wrap(panelStub(env))
	execSQL(t, env, `INSERT INTO status_pages(slug, title, published, created_at, updated_at) VALUES ('other', 'Other', 1, 1, 1)`)
	pub.Invalidate()

	cases := []struct {
		path string
		want int
	}{
		{"/", http.StatusOK},
		{"/status/" + fxSlug, http.StatusOK},
		{jsonPath, http.StatusOK},
		{badgePath + "1.svg", http.StatusOK},
		{"/assets/app.js", http.StatusOK},
		{"/favicon.ico", http.StatusOK},

		{"/status/other", http.StatusNotFound},
		{"/api/v1/public/status/other", http.StatusNotFound},
		{"/api/v1/public/status/other/badge/0.svg", http.StatusNotFound},
		{jsonPath + "/", http.StatusNotFound},
		{jsonPath + "/badge", http.StatusNotFound},
		{badgePath + "x.svg", http.StatusNotFound},
		{badgePath + "1.svg/extra", http.StatusNotFound},
		{"/api/v1/public/status/" + fxSlug + "x", http.StatusNotFound},
		{"/index.html", http.StatusNotFound},
		{"/assets/", http.StatusNotFound},
		{"/assets/../index.html", http.StatusNotFound},
		{"/assets/missing.js", http.StatusNotFound},
		{"/login", http.StatusNotFound},
		{"/setup", http.StatusNotFound},
		{"/api/v1/me", http.StatusNotFound},
		{"/api/v1/setup", http.StatusNotFound},
		{"/api/v1/status-pages", http.StatusNotFound},
		{"/healthz", http.StatusNotFound},
		{"/ws/agent", http.StatusNotFound},
		{"/install.sh", http.StatusNotFound},
		{"/metrics", http.StatusNotFound},
	}
	for _, host := range []string{testDomain, "STATUS.Example.Test:8443", testDomain + "."} {
		for _, tc := range cases {
			if rec := getOn(env, host, tc.path); rec.Code != tc.want {
				t.Errorf("GET %s with Host %s = %d, want %d", tc.path, host, rec.Code, tc.want)
			}
		}
	}

	root := getOn(env, testDomain, "/")
	if !strings.Contains(root.Body.String(), shellMeta) {
		t.Errorf("root of the custom domain lacks the slug meta tag:\n%s", root.Body)
	}
	// "other" is published, so it is reachable on the panel host only.
	if rec := getOn(env, "", "/api/v1/public/status/other"); rec.Code != http.StatusOK {
		t.Errorf("other page on the panel host = %d, want 200", rec.Code)
	}

	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		for _, p := range []string{"/", "/api/v1/auth/login", jsonPath} {
			req := newReq(method, testDomain, p, strings.NewReader(`{}`))
			req.Header.Set("Content-Type", "application/json")
			if rec := serve(env, req); rec.Code != http.StatusNotFound {
				t.Errorf("%s %s on the custom domain = %d, want 404", method, p, rec.Code)
			}
		}
	}
}

func TestCustomDomainOfUnpublishedPageStaysIsolated(t *testing.T) {
	env, pub := publicEnv(t, false, testDomain)
	env.Handler = pub.Wrap(panelStub(env))
	for _, p := range []string{"/", "/status/" + fxSlug, jsonPath, badgePath + "1.svg", "/login", "/api/v1/me"} {
		if rec := getOn(env, testDomain, p); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", p, rec.Code)
		}
	}
}

func TestCustomDomainIsPickedUpAfterInvalidate(t *testing.T) {
	env, pub := publicEnv(t, true, "")
	env.Handler = pub.Wrap(panelStub(env))

	if rec := getOn(env, testDomain, "/login"); rec.Code != http.StatusTeapot {
		t.Fatalf("unbound host = %d, want pass-through", rec.Code)
	}
	execSQL(t, env, `UPDATE status_pages SET domain = ? WHERE slug = ?`, testDomain, fxSlug)
	if rec := getOn(env, testDomain, "/login"); rec.Code != http.StatusTeapot {
		t.Fatalf("domain table should still be cached, got %d", rec.Code)
	}
	env.Clock.Advance(30 * time.Second)
	if rec := getOn(env, testDomain, "/login"); rec.Code != http.StatusNotFound {
		t.Fatalf("after 30s the bound host = %d, want 404", rec.Code)
	}

	execSQL(t, env, `UPDATE status_pages SET domain = '' WHERE slug = ?`, fxSlug)
	pub.Invalidate()
	if rec := getOn(env, testDomain, "/login"); rec.Code != http.StatusTeapot {
		t.Fatalf("after unbinding and Invalidate = %d, want pass-through", rec.Code)
	}
}

func TestPublicWithoutWebFS(t *testing.T) {
	env := newEnv(t)
	seedFixture(t, env, true, testDomain)
	pub := NewPublic(PublicOptions{Store: env.Store, Clock: env.Clock})
	pub.RegisterRoutes(env.Server)
	env.Handler = pub.Wrap(env.Server.Handler())

	for _, host := range []string{"", testDomain} {
		if rec := getOn(env, host, jsonPath); rec.Code != http.StatusOK {
			t.Errorf("JSON without a web build (Host %q) = %d, want 200", host, rec.Code)
		}
	}
	for _, p := range []string{"/", "/assets/app.js"} {
		if rec := getOn(env, testDomain, p); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s without a web build = %d, want 404", p, rec.Code)
		}
	}
	var nilPublic *Public
	nilPublic.Invalidate() // must not panic
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/statuspage/ -run "TestPublic|TestStatusPageShell|TestWrap|TestCustomDomain" -v`
Expected: 编译失败，含 `undefined: NewPublic`、`undefined: PublicOptions` 和 `undefined: apiPrefix`。

- [ ] **Step 3: 实现**

创建 `hub/statuspage/public.go`：

```go
package statuspage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"math"
	"net"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

const (
	apiPrefix  = "/api/v1/public/status/"
	pagePrefix = "/status/"

	viewTTL          = 30 * time.Second
	publicRateLimit  = 60
	publicRateWindow = time.Minute

	slugMetaName = "ovp-status-slug"
	// Same policy the panel sends (phase 1 spec, section 10).
	shellCSP = "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; connect-src 'self'"
)

var errNotPublished = errors.New("statuspage: page is not published")

type PublicOptions struct {
	Store *store.Store
	Clock clock.Clock
	// WebFS is the root of the built web panel (the directory holding
	// index.html). nil disables the page shell and static assets.
	WebFS fs.FS
	// ClientIP returns the address rate limiting is keyed on. nil uses
	// the host part of RemoteAddr.
	ClientIP func(*http.Request) string
}

type cachedView struct {
	view *PublicView
	body []byte
	at   time.Time
}

// Public serves published status pages without authentication and
// isolates custom status page domains from the rest of the hub.
//
// It has two halves. RegisterRoutes adds the public JSON and badge routes
// to the API server. Wrap is the hub's outermost handler: it serves the
// page shell and keeps a custom domain from reaching anything but its own
// page.
type Public struct {
	st       *store.Store
	clk      clock.Clock
	webFS    fs.FS
	clientIP func(*http.Request) string
	limiter  *rateLimiter

	viewMu sync.Mutex
	views  map[string]*cachedView

	domMu     sync.Mutex
	domains   map[string]store.StatusDomain // nil: not loaded
	domainsAt time.Time
}

func NewPublic(o PublicOptions) *Public {
	ip := o.ClientIP
	if ip == nil {
		ip = remoteIP
	}
	return &Public{
		st: o.Store, clk: o.Clock, webFS: o.WebFS, clientIP: ip,
		limiter: newRateLimiter(o.Clock, publicRateLimit, publicRateWindow),
		views:   map[string]*cachedView{},
	}
}

func remoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// Invalidate drops every cached view and the cached domain table. It is
// safe to call on a nil *Public.
func (p *Public) Invalidate() {
	if p == nil {
		return
	}
	p.viewMu.Lock()
	p.views = map[string]*cachedView{}
	p.viewMu.Unlock()
	p.domMu.Lock()
	p.domains = nil
	p.domMu.Unlock()
}

// RegisterRoutes adds the public status API. The routes need no login, so
// they are registered with HandlePublic; their OpenAPI operations carry
// "security: []" and no x-min-role.
func (p *Public) RegisterRoutes(srv *api.Server) {
	srv.HandlePublic("GET "+apiPrefix+"{slug}", p.handleStatus)
	srv.HandlePublic("GET "+apiPrefix+"{slug}/badge/{file}", p.handleBadge)
}

// Wrap returns the hub's outermost handler. A request whose Host is a
// bound status page domain reaches next only for the public API paths of
// that page. On every other host Wrap serves /status/<slug> and passes
// the rest on.
func (p *Public) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if d, ok := p.domainFor(r.Context(), hostOnly(r.Host)); ok {
			p.serveCustomDomain(w, r, d, next)
			return
		}
		if slug, ok := strings.CutPrefix(r.URL.Path, pagePrefix); ok {
			p.servePage(w, r, slug)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// domainFor looks host up in the table of bound domains, reloading the
// table when it is older than viewTTL.
func (p *Public) domainFor(ctx context.Context, host string) (store.StatusDomain, bool) {
	p.domMu.Lock()
	defer p.domMu.Unlock()
	now := p.clk.Now()
	if p.domains == nil || now.Sub(p.domainsAt) >= viewTTL {
		list, err := p.st.ListStatusDomains(ctx)
		if err != nil {
			// Keep serving from the previous table if there is one.
			slog.Error("statuspage: load custom domains", "err", err)
		} else {
			table := make(map[string]store.StatusDomain, len(list))
			for _, d := range list {
				table[d.Domain] = d
			}
			p.domains, p.domainsAt = table, now
		}
	}
	d, ok := p.domains[host]
	return d, ok
}

// serveCustomDomain answers a request for a bound domain: the page
// itself and static assets are served here, the page's own public API
// paths are handed to next. Everything else is 404.
func (p *Public) serveCustomDomain(w http.ResponseWriter, r *http.Request, d store.StatusDomain, next http.Handler) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	urlPath := r.URL.Path
	switch {
	case urlPath == "/":
		p.servePage(w, r, d.Slug)
	case strings.HasPrefix(urlPath, pagePrefix):
		if strings.TrimPrefix(urlPath, pagePrefix) != d.Slug {
			http.NotFound(w, r)
			return
		}
		p.servePage(w, r, d.Slug)
	case strings.HasPrefix(urlPath, apiPrefix):
		if !ownAPIPath(strings.TrimPrefix(urlPath, apiPrefix), d.Slug) {
			writeError(w, http.StatusNotFound, "not_found", "status page not found")
			return
		}
		next.ServeHTTP(w, r)
	default:
		if !p.serveAsset(w, r) {
			http.NotFound(w, r)
		}
	}
}

// ownAPIPath reports whether rest, the path below apiPrefix, is exactly
// "<slug>" or "<slug>/badge/<index>.svg". Nothing else may pass a custom
// domain.
func ownAPIPath(rest, slug string) bool {
	if rest == slug {
		return true
	}
	file, ok := strings.CutPrefix(rest, slug+"/badge/")
	if !ok {
		return false
	}
	_, ok = badgeIndex(file)
	return ok
}

// view returns the cached public view of a published page, building it
// when the cache entry is missing or older than viewTTL. Holding the
// lock while building makes concurrent requests share one computation.
func (p *Public) view(ctx context.Context, slug string) (*cachedView, error) {
	if !slugRe.MatchString(slug) {
		return nil, errNotPublished
	}
	p.viewMu.Lock()
	defer p.viewMu.Unlock()
	now := p.clk.Now()
	if c, ok := p.views[slug]; ok && now.Sub(c.at) < viewTTL {
		return c, nil
	}
	delete(p.views, slug)

	page, err := p.st.StatusPageBySlug(ctx, slug)
	if errors.Is(err, store.ErrNotFound) {
		return nil, errNotPublished
	}
	if err != nil {
		return nil, err
	}
	if !page.Published {
		return nil, errNotPublished
	}
	v, err := buildView(ctx, p.st, page, now)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	c := &cachedView{view: v, body: body, at: now}
	p.views[slug] = c
	return c, nil
}

// lookup applies the rate limit and returns the cached view of the page
// named by the {slug} path value. When it returns false the error
// response has already been written.
func (p *Public) lookup(w http.ResponseWriter, r *http.Request) (*cachedView, bool) {
	if ok, retry := p.limiter.allow(p.clientIP(r)); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many requests, retry later")
		return nil, false
	}
	c, err := p.view(r.Context(), r.PathValue("slug"))
	if errors.Is(err, errNotPublished) {
		writeError(w, http.StatusNotFound, "not_found", "status page not found")
		return nil, false
	}
	if err != nil {
		slog.Error("statuspage: build public view", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return nil, false
	}
	return c, true
}

// handleStatus serves GET /api/v1/public/status/{slug}.
func (p *Public) handleStatus(w http.ResponseWriter, r *http.Request) {
	c, ok := p.lookup(w, r)
	if !ok {
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Cache-Control", "public, max-age=30")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(c.body)
}

// handleBadge serves GET /api/v1/public/status/{slug}/badge/{file}, where
// file is "<index>.svg".
func (p *Public) handleBadge(w http.ResponseWriter, r *http.Request) {
	c, ok := p.lookup(w, r)
	if !ok {
		return
	}
	idx, ok := badgeIndex(r.PathValue("file"))
	if !ok || idx >= len(c.view.Items) || c.view.Items[idx].Type == ItemHeading {
		writeError(w, http.StatusNotFound, "not_found", "badge not found")
		return
	}
	it := c.view.Items[idx]
	h := w.Header()
	h.Set("Content-Type", "image/svg+xml; charset=utf-8")
	h.Set("Cache-Control", "public, max-age=30")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(badgeSVG(it.Name, it.Status))
}

// badgeIndex parses "<digits>.svg" (at most four digits).
func badgeIndex(file string) (int, bool) {
	name, ok := strings.CutSuffix(file, ".svg")
	if !ok || name == "" || len(name) > 4 {
		return 0, false
	}
	for i := 0; i < len(name); i++ {
		if name[i] < '0' || name[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(name)
	return n, err == nil
}

// servePage returns the web panel's index.html with a meta tag naming
// the status page, so the single-page app renders only that page.
func (p *Public) servePage(w http.ResponseWriter, r *http.Request, slug string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	if _, err := p.view(r.Context(), slug); err != nil {
		if !errors.Is(err, errNotPublished) {
			slog.Error("statuspage: build public view", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		http.NotFound(w, r)
		return
	}
	if p.webFS == nil {
		http.NotFound(w, r)
		return
	}
	index, err := fs.ReadFile(p.webFS, "index.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	// slug matched slugRe in view(), so it needs no escaping.
	meta := `<meta name="` + slugMetaName + `" content="` + slug + `">`
	index = bytes.Replace(index, []byte("</head>"), []byte(meta+"</head>"), 1)

	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("Content-Security-Policy", shellCSP)
	h.Set("X-Frame-Options", "DENY")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(index)
}

// serveAsset serves a non-HTML file of the web build and reports whether
// it did. HTML is excluded so the app shell is only reachable through
// servePage.
func (p *Public) serveAsset(w http.ResponseWriter, r *http.Request) bool {
	if p.webFS == nil {
		return false
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "" || !fs.ValidPath(name) || strings.HasSuffix(name, ".html") {
		return false
	}
	info, err := fs.Stat(p.webFS, name)
	if err != nil || info.IsDir() {
		return false
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFileFS(w, r, p.webFS, name)
	return true
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	api.WriteJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}
```

- [ ] **Step 4: 运行，确认通过**

Run: `go test -tags nowebui ./hub/statuspage/ -v`
Expected: 全部 PASS，含 `TestPublicStatusJSON`、`TestPublicRoutesNeedNoLoginButAcceptOne`、`TestPublicUnpublishedOrMissingIs404`、`TestPublicBadge`、`TestPublicCacheAndInvalidate`、`TestPublicRateLimit`、`TestPublicClientIPOption`、`TestStatusPageShellOnPanelHost`、`TestWrapPassesEverythingElseThroughOnPanelHost`、`TestCustomDomainRouting`、`TestCustomDomainOfUnpublishedPageStaysIsolated`、`TestCustomDomainIsPickedUpAfterInvalidate`、`TestPublicWithoutWebFS`。

`TestPublicCacheAndInvalidate` 里创建公告用的页面 ID 写死为 1：夹具在全新的库里创建的第一个状态页 ID 就是 1。

如果 `Do` 报「the path is not described in proto/openapi.yaml」：任务 5 的两条公开路径没有追加进去，或徽章路径的最后一段不是整段参数 `{file}`。如果公开接口在测试里返回 401：它们被误用 `Handle` 登记了，改回 `HandlePublic`。

- [ ] **Step 5: 提交**

```bash
git add hub/statuspage/public.go hub/statuspage/public_test.go
git commit -m "feat(statuspage): serve public status pages with caching, rate limiting and custom domains"
```

---

### Task 15: statuspage——信息泄露与独立域名隔离测试

规格第 11 节：公开响应中不得出现测试设备的主机名、IP、ID（用断言扫描响应文本）；未发布页面返回 404（任务 14 已覆盖）；独立域名下访问 `/api/v1/me` 返回 404。验收标准第 6 条：独立域名下无法访问登录页。

本任务是对任务 12–14 的安全验收，预期一次通过。**任何一条失败都说明前面的实现泄露了信息或隔离有漏洞：修实现，不要改断言。**

**Files:**
- Create: `hub/statuspage/leak_test.go`

**Interfaces:**
- Consumes:
  - 任务 12 的夹具常量：`fxDeviceID = int64(987654321)`、`fxProbeID = int64(876543219)`、`fxDeviceName = "internal-name-qq7"`、`fxHostname = "leak-host-zz91.internal"`、`fxIP = "203.0.113.77"`、`fxPrivateIP = "10.11.12.13"`、`fxProbeName = "internal-probe-kk3"`、`fxTarget = "https://secret-target.example/health"`、`fxSlug = "main"`；公开视图类型 `PublicView`、`PublicItem`、`PublicIncident`；`StatusDown`。
  - 任务 14：`publicEnv(t, published bool, domain string) (*hubtest.Env, *Public)`（`env.Handler` 为 `pub.Wrap(真实 api.Server 的处理器)`，公开路由与管理路由都已登记）、`newReq(method, host, path string, body io.Reader) *http.Request`、`serve(env, req) *httptest.ResponseRecorder`、`getOn(env, host, path string) *httptest.ResponseRecorder`、`(*Public).Invalidate()`、常量 `testDomain = "status.example.test"`、`jsonPath`、`badgePath`。
  - 任务 11：`nowMS(env)`、`execSQL(t, env, query, args...)`。
  - 第 1 期计划 4 的 `hub/hubtest`：`(*Env).Do/DoRaw(role auth.Role, …) *hubtest.Response`、`(*Env).Token(role auth.Role) string`、`hubtest.Password`（三个测试用户共用的密码；用户名是 `admin`、`operator`、`viewer`）。
- Produces: 无新符号。

- [ ] **Step 1: 写测试**

创建 `hub/statuspage/leak_test.go`：

```go
package statuspage

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

// forbidden lists every internal value of the fixture. None may appear
// anywhere in a public response.
var forbidden = []string{
	strconv.FormatInt(fxDeviceID, 10),
	strconv.FormatInt(fxProbeID, 10),
	fxDeviceName,
	fxHostname,
	"leak-host-zz91",
	fxIP,
	fxPrivateIP,
	fxProbeName,
	fxTarget,
	"secret-target",
}

// assertNoLeak scans the body and every header value of a response.
func assertNoLeak(t *testing.T, what string, rec *httptest.ResponseRecorder) {
	t.Helper()
	text := rec.Body.String()
	for name, values := range rec.Header() {
		text += "\n" + name + ": " + strings.Join(values, ", ")
	}
	for _, secret := range forbidden {
		if strings.Contains(text, secret) {
			t.Errorf("%s leaks %q:\n%s", what, secret, text)
		}
	}
}

// publicResponses fetches every public representation of the fixture
// page, on the panel host and on the custom domain.
func publicResponses(t *testing.T, env *hubtest.Env) map[string]*httptest.ResponseRecorder {
	t.Helper()
	out := map[string]*httptest.ResponseRecorder{}
	for _, host := range []string{"", testDomain} {
		for _, p := range []string{jsonPath, badgePath + "1.svg", badgePath + "2.svg", "/status/" + fxSlug} {
			rec := getOn(env, host, p)
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s (Host %q) = %d, want 200; body %s", p, host, rec.Code, rec.Body)
			}
			out[fmt.Sprintf("GET %s (Host %q)", p, host)] = rec
		}
	}
	out["GET / (custom domain)"] = getOn(env, testDomain, "/")
	return out
}

func TestPublicResponsesDoNotLeakInternals(t *testing.T) {
	env, pub := publicEnv(t, true, testDomain)

	// Guard against a vacuous test: the management API does expose the
	// ids, so the scan is able to find them.
	manage := env.Do(auth.RoleOperator, http.MethodGet, "/api/v1/status-pages", nil)
	if body := string(manage.Body); !strings.Contains(body, forbidden[0]) || !strings.Contains(body, forbidden[1]) {
		t.Fatalf("management API does not show the fixture ids; the leak scan would prove nothing:\n%s", body)
	}

	for what, rec := range publicResponses(t, env) {
		assertNoLeak(t, what, rec)
	}

	// Take the device and the probe down. Alert titles and details carry
	// internal names; they must not surface either.
	now := nowMS(env)
	execSQL(t, env, `UPDATE devices SET last_seen = ? WHERE id = ?`, now-3_600_000, fxDeviceID)
	execSQL(t, env, `INSERT INTO alerts(rule_id, device_id, key, kind, severity, title, detail, fired_at)
		VALUES (NULL, ?, ?, 'offline', 'critical', ?, ?, ?)`,
		fxDeviceID, fmt.Sprintf("offline:dev:%d", fxDeviceID), fxDeviceName+" is offline", "last address "+fxIP, now-3_500_000)
	execSQL(t, env, `UPDATE probes SET last_ok = 0 WHERE id = ?`, fxProbeID)
	execSQL(t, env, `INSERT INTO alerts(rule_id, device_id, key, kind, severity, title, detail, fired_at)
		VALUES (NULL, ?, ?, 'probe', 'warning', ?, ?, ?)`,
		fxDeviceID, fmt.Sprintf("probe:%d", fxProbeID), fxProbeName+" failed", "GET "+fxTarget+": connection refused", now-600_000)
	pub.Invalidate()

	responses := publicResponses(t, env)
	for what, rec := range responses {
		assertNoLeak(t, what+" while down", rec)
	}
	var v PublicView
	if err := json.Unmarshal(responses[fmt.Sprintf("GET %s (Host %q)", jsonPath, "")].Body.Bytes(), &v); err != nil {
		t.Fatalf("decode the public view: %v", err)
	}
	if v.Overall != StatusDown || v.Items[1].Status != StatusDown || v.Items[2].Status != StatusDown {
		t.Fatalf("the down state did not reach the public view: %+v", v)
	}

	// Error responses are scanned too.
	for _, p := range []string{badgePath + "0.svg", badgePath + "9.svg", "/api/v1/public/status/nope", "/status/nope"} {
		assertNoLeak(t, "GET "+p, getOn(env, "", p))
	}
}

func TestCustomDomainHidesThePanel(t *testing.T) {
	env, _ := publicEnv(t, true, testDomain)

	// withToken is a request for the custom domain carrying a valid API token.
	withToken := func(role auth.Role, path string) *http.Request {
		req := newReq(http.MethodGet, testDomain, path, nil)
		req.Header.Set("Authorization", "Bearer "+env.Token(role))
		return req
	}

	// On the panel host the token works...
	if rec := env.Do(auth.RoleViewer, http.MethodGet, "/api/v1/me", nil); rec.Status != http.StatusOK {
		t.Fatalf("GET /api/v1/me on the panel host = %d, want 200", rec.Status)
	}
	// ...and the very same request on the custom domain finds nothing.
	if rec := serve(env, withToken(auth.RoleViewer, "/api/v1/me")); rec.Code != http.StatusNotFound {
		t.Fatalf("GET /api/v1/me on the custom domain = %d, want 404", rec.Code)
	}

	for _, p := range []string{"/login", "/setup", "/settings/status-pages", "/api/v1/setup", "/api/v1/overview",
		"/api/v1/status-pages", "/api/v1/attention", "/api/v1/dashboards", "/api/v1/stream?topics=overview"} {
		if rec := serve(env, withToken(auth.RoleAdmin, p)); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s on the custom domain = %d, want 404", p, rec.Code)
		}
	}

	// Correct credentials do not help either: the login route is not there.
	login := newReq(http.MethodPost, testDomain, "/api/v1/auth/login",
		strings.NewReader(`{"username":"admin","password":"`+hubtest.Password+`"}`))
	login.Header.Set("Content-Type", "application/json")
	if rec := serve(env, login); rec.Code != http.StatusNotFound {
		t.Errorf("POST /api/v1/auth/login on the custom domain = %d, want 404", rec.Code)
	}
}

// jsonFields returns the JSON names of a struct's fields.
func jsonFields(v any) []string {
	t := reflect.TypeOf(v)
	out := make([]string, 0, t.NumField())
	for i := 0; i < t.NumField(); i++ {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// TestPublicViewFieldAllowlist fails when someone adds a field to the
// public structs. Adding one is a privacy decision: extend the allowlist
// only after checking the field against the information-minimisation
// rule of the phase 2 spec, section 8.3.
func TestPublicViewFieldAllowlist(t *testing.T) {
	cases := []struct {
		name string
		got  []string
		want []string
	}{
		{"PublicView", jsonFields(PublicView{}), []string{"description", "generated_at", "incidents", "items", "overall", "theme", "title"}},
		{"PublicItem", jsonFields(PublicItem{}), []string{"history", "name", "status", "type", "uptime_24h", "uptime_30d", "uptime_7d"}},
		{"PublicIncident", jsonFields(PublicIncident{}), []string{"body", "created_at", "status", "title", "updated_at"}},
	}
	for _, tc := range cases {
		if !slices.Equal(tc.got, tc.want) {
			t.Errorf("%s JSON fields = %v, want exactly %v", tc.name, tc.got, tc.want)
		}
	}
}
```

- [ ] **Step 2: 运行**

Run: `go test -tags nowebui ./hub/statuspage/ -run "TestPublicResponsesDoNotLeakInternals|TestCustomDomainHidesThePanel|TestPublicViewFieldAllowlist" -v`
Expected: 三个测试全部 PASS。

如果 `TestPublicResponsesDoNotLeakInternals` 报 `leaks "..."`：定位是哪个字段把内部值带了出来（常见：把 `Item.ID` 或设备名写进了 `PublicItem`、把告警文本写进了视图、响应头里带了内部信息），修 `view.go` / `public.go`。
如果 `TestCustomDomainHidesThePanel` 失败：检查 `Wrap` 是否包在了最外层，以及 `serveCustomDomain` 的 `default` 分支和 `ownAPIPath`（独立域名下只有本页的两条公开接口路径可以交给 `next`）。

- [ ] **Step 3: 变异检查（确认测试真的能抓到泄露）**

临时把 `hub/statuspage/view.go` 中 `buildView` 里的 `Name: it.Name` 改成 `Name: fmt.Sprintf("%s #%d", it.Name, it.ID)`。

Run: `go test -tags nowebui ./hub/statuspage/ -run TestPublicResponsesDoNotLeakInternals`
Expected: FAIL，输出含 `leaks "987654321"`。

**把这处改动还原**，再运行一次，确认恢复为 PASS：

Run: `go test -tags nowebui ./hub/statuspage/`
Expected: `ok`。

- [ ] **Step 4: 提交**

```bash
git add hub/statuspage/leak_test.go
git commit -m "test(statuspage): assert public responses leak nothing and custom domains hide the panel"
```

---

### Task 16: 装配进 `ovp-hub serve` 与整体验证

装配只用第 1 期定下的事实（规格 19.2、第 1 期计划 3/4）：`hub/cmd/ovp-hub/serve.go` 的 `app` 结构有成员 `a.cfg`、`a.clk`、`a.st`、`a.api`（计划 4 在 `// wire:api` 处创建的 `*api.Server`）、`a.mux`，并有标记 `// app:fields`；`(*app).serve` 里依次有 `// wire:api`、`// wire:alert`、`// wire:update`。根处理器在 `(*app).listenAndServe` 里装成 `realIP(a.mux, a.cfg.TrustedProxies)`：`realIP` 在受信代理之后把 `r.RemoteAddr` 改写成真实客户端地址（并调用 `api.NoteForwardedProto`），所以下游处理器直接读 `RemoteAddr` 就是客户端 IP。`a.mux` 上 `"/"` 挂的是 `a.api.Handler()`，网页面板是它的回退处理器（`a.api.SetFallback(webui.Handler())`）。

**Files:**
- Create: `hub/webui/fs.go`
- Test: `hub/webui/fs_test.go`
- Modify: `hub/cmd/ovp-hub/serve.go`（`// app:fields`、`// wire:update` 上一行、`(*app).listenAndServe` 里构造 `http.Server` 的语句）

**Interfaces:**
- Consumes:
  - 任务 7、8：`attention.New(src attention.Source, clk clock.Clock, hubVersion string) *attention.Service`（`*store.Store` 满足 `Source`）、`(*attention.Service).RegisterRoutes(srv *api.Server)`。
  - 任务 10：`dashboard.RegisterRoutes(srv *api.Server, st *store.Store, clk clock.Clock)`。
  - 任务 11：`statuspage.RegisterRoutes(srv *api.Server, st *store.Store, clk clock.Clock, inv statuspage.Invalidator)`。
  - 任务 14：`statuspage.NewPublic(o statuspage.PublicOptions) *statuspage.Public`，`statuspage.PublicOptions{Store *store.Store; Clock clock.Clock; WebFS fs.FS; ClientIP func(*http.Request) string}`（`ClientIP` 为 nil 时取 `RemoteAddr` 的主机部分），`(*statuspage.Public).RegisterRoutes(srv *api.Server)`（经 `srv.HandlePublic` 登记两条公开路由）、`(*statuspage.Public).Wrap(next http.Handler) http.Handler`。
  - `meta.Version`（`proto/meta`）。
  - 第 1 期计划 4 的 `hub/webui`：包内未导出的 `func assets() fs.FS`（`embed_dist.go` 返回 `dist` 子目录，`nowebui` 标签下的 `embed_stub.go` 返回 `placeholder` 子目录，两者根目录下都有 `index.html`）。
  - 第 1 期计划 3 的 `serve.go`：上面列出的 app 成员与标记、`func realIP(next http.Handler, trusted []netip.Prefix) http.Handler`、`(*app).listenAndServe` 里的 `srv := &http.Server{...}`。
- Produces:
  - `func webui.FS() fs.FS`：内嵌网页构建产物（`nowebui` 时为占位页）的文件系统，根目录下有 `index.html`。
  - app 字段 `statusPublic *statuspage.Public`；`ovp-hub serve` 提供本计划的全部路由（公开 JSON 与徽章登记在 `a.api` 上），`a.statusPublic.Wrap` 包住整个 `a.mux`，外面只有不做路由决定的 `realIP`。

- [ ] **Step 1: 给 `hub/webui` 导出文件系统（先写失败的测试）**

第 1 期的 `hub/webui` 只导出 `Handler()`，状态页的单页应用外壳（任务 14 的 `PublicOptions.WebFS`）需要读 `index.html`，所以新增一个只读的导出函数。创建 `hub/webui/fs_test.go`：

```go
package webui

import (
	"io/fs"
	"testing"
)

func TestFSHasIndex(t *testing.T) {
	b, err := fs.ReadFile(FS(), "index.html")
	if err != nil {
		t.Fatalf("index.html: %v", err)
	}
	if len(b) == 0 {
		t.Fatal("index.html is empty")
	}
}
```

Run: `go test -tags nowebui ./hub/webui/ -run TestFSHasIndex`
Expected: 编译失败，`undefined: FS`。

创建 `hub/webui/fs.go`：

```go
package webui

import "io/fs"

// FS returns the embedded web build (the placeholder page with the nowebui
// tag), rooted at the directory that holds index.html. The status-page shell
// reads index.html from it.
func FS() fs.FS { return assets() }
```

Run: `go test -tags nowebui ./hub/webui/`
Expected: `ok  	github.com/tsix2019/omniviewplus/hub/webui`。

- [ ] **Step 2: 登记路由**

(a) 在 `serve.go` 的 `app` 结构里，`// app:fields` 注释的**上一行**加入（注释本身保留）：

```go
	statusPublic *statuspage.Public // phase-2 plan 4: wraps the root handler
```

(b) 在 `(*app).serve` 里，`// wire:update` 标记的**上一行**（此时 `a.api` 与告警路由都已就绪，`listenAndServe` 还没开始）加入：

```go
	// v0.4 display features: needs-attention list, dashboards, status pages.
	attention.New(a.st, a.clk, meta.Version).RegisterRoutes(a.api)
	dashboard.RegisterRoutes(a.api, a.st, a.clk)
	a.statusPublic = statuspage.NewPublic(statuspage.PublicOptions{
		Store: a.st,
		Clock: a.clk,
		WebFS: webui.FS(),
		// ClientIP stays nil: realIP (the root middleware) has already put the
		// real client address into r.RemoteAddr, honouring OVP_TRUSTED_PROXIES.
	})
	a.statusPublic.RegisterRoutes(a.api)                        // public JSON and badges, via HandlePublic
	statuspage.RegisterRoutes(a.api, a.st, a.clk, a.statusPublic) // management routes (operator)
```

(c) 在 import 块中加入（`hub/webui` 与 `proto/meta` 第 1 期已经导入，已有的不要重复）：

```go
	"github.com/tsix2019/omniviewplus/hub/attention"
	"github.com/tsix2019/omniviewplus/hub/dashboard"
	"github.com/tsix2019/omniviewplus/hub/statuspage"
```

- [ ] **Step 3: 把 `Wrap` 包在 `a.mux` 外面**

在 `(*app).listenAndServe` 里，把构造 `http.Server` 的整条语句（第 1 期计划 3 写的是下面「原来」那段）替换成「改为」那段。只改 `Handler` 的取值，其余字段原样保留；如果此前有计划给这条语句加过别的字段，一并保留。

原来：

```go
	srv := &http.Server{
		Handler:           realIP(a.mux, a.cfg.TrustedProxies),
		ReadHeaderTimeout: 10 * time.Second,
		ErrorLog:          slog.NewLogLogger(a.log.Handler(), slog.LevelWarn),
	}
```

改为：

```go
	// The status-page wrapper must sit outside every route: on a status-page
	// domain it lets through only that page's shell and public API. realIP
	// makes no routing decision, so it may stay outside the wrapper.
	var root http.Handler = a.mux
	if a.statusPublic != nil {
		root = a.statusPublic.Wrap(root)
	}
	srv := &http.Server{
		Handler:           realIP(root, a.cfg.TrustedProxies),
		ReadHeaderTimeout: 10 * time.Second,
		ErrorLog:          slog.NewLogLogger(a.log.Handler(), slog.LevelWarn),
	}
```

`Wrap` 包住的是整个 `a.mux`，所以 `/healthz`、`/ws/agent`、`/api/v1/...`、面板以及后续计划挂在 `a.mux` 上的路由（`/dl/`、`/install.sh` 等）在独立域名下一律被隔离；`a.mux` 上 `"/"` 是 `a.api.Handler()`，独立域名下属于本页的两条公开接口路径由 `Wrap` 原样交给它，再由上一步登记的公开路由响应。本计划没有任何判断请求协议的代码；今后如需判断一律调用 `api.IsHTTPS(r)`（`realIP` 里的 `api.NoteForwardedProto` 保持原位）。

- [ ] **Step 4: 编译与静态检查**

Run: `go build -tags nowebui ./... && go vet -tags nowebui ./hub/... ./internal/... ./proto/...`
Expected: 无输出。

Run: `go list -tags nowebui -deps ./hub/cmd/ovp-hub | grep -c "getkin/kin-openapi"`
Expected: 输出 `0`（`hub/hubtest` 只被测试导入，测试依赖不进入二进制）。

Run: `go mod tidy && git diff --exit-code go.mod go.sum`
Expected: 无差异（本计划不新增依赖）。

- [ ] **Step 5: 全量测试**

Run: `go test -tags nowebui ./...`
Expected: 全部 `ok`，没有 `FAIL`。

- [ ] **Step 6: 冒烟验证（真实进程）**

在一个终端启动服务端：

```bash
OVP_DATA_DIR="$(mktemp -d)" OVP_LISTEN=127.0.0.1:4399 go run -tags nowebui ./hub/cmd/ovp-hub serve
```

在另一个终端依次执行。初始化与登录的请求体以 `proto/openapi.yaml` 中这两个接口的定义为准，下面按 `{username, password}` 书写：

```bash
B=http://127.0.0.1:4399
J='Content-Type: application/json'
O="Origin: $B"

curl -s -X POST -H "$J" -H "$O" -d '{"username":"admin","password":"correct-horse-battery"}' $B/api/v1/setup
curl -s -c /tmp/ovp.jar -X POST -H "$J" -H "$O" -d '{"username":"admin","password":"correct-horse-battery"}' $B/api/v1/auth/login

curl -s -b /tmp/ovp.jar $B/api/v1/attention
curl -s -b /tmp/ovp.jar $B/api/v1/dashboards
curl -s -b /tmp/ovp.jar -X POST -H "$J" -H "$O" \
  -d '{"slug":"main","title":"Main","domain":"status.example.test","published":true,"items":[{"type":"heading","id":0,"name":"Core"}]}' \
  $B/api/v1/status-pages

curl -s $B/api/v1/public/status/main
curl -s -o /dev/null -w '%{http_code}\n' $B/api/v1/public/status/nope
curl -s -o /dev/null -w '%{http_code}\n' -H 'Host: status.example.test' $B/api/v1/public/status/main
curl -s -o /dev/null -w '%{http_code}\n' -H 'Host: status.example.test' $B/
curl -s -o /dev/null -w '%{http_code}\n' -H 'Host: status.example.test' $B/login
curl -s -o /dev/null -w '%{http_code}\n' -H 'Host: status.example.test' -b /tmp/ovp.jar $B/api/v1/me
curl -s -o /dev/null -w '%{http_code}\n' -b /tmp/ovp.jar $B/api/v1/me
```

Expected，按顺序：

1. 初始化与登录成功（2xx）。
2. `{"items":[],"generated_at":<毫秒时间戳>}`
3. `{"items":[],"next_cursor":null}`
4. 201，返回的对象含 `"slug":"main"`、`"domain":"status.example.test"`、`"published":true`。
5. `{"title":"Main","description":"","theme":"auto","overall":"unknown","items":[{"name":"Core","type":"heading","status":"unknown","uptime_24h":null,"uptime_7d":null,"uptime_30d":null,"history":[]}],"incidents":[],"generated_at":<毫秒时间戳>}`
6. `404`
7. `200`（独立域名下本页的公开接口，经 `Wrap` 交给 `api.Server`）
8. `200`（`nowebui` 的占位页也有 `index.html`；如果占位产物里没有 `index.html` 则为 `404`，属预期）
9. `404`
10. `404`
11. `200`

停止服务端进程。

- [ ] **Step 7: 提交**

```bash
git add hub/cmd/ovp-hub hub/webui/fs.go hub/webui/fs_test.go
git commit -m "feat(hub): wire attention, dashboards and status pages into serve"
```

---

## 规格澄清

规格在下列各处没有写明或需要取舍，本计划的选择如下。计划 6（网页）以这里和 `proto/openapi.yaml` 为准。**未改动规格文件。**

1. **需要关注的严重程度。** 规格 8.1 只给 `pkg_updates` 定了 `info`。其余按任务 7 的表：与第 2 期 7.1、7.2 的默认规则级别保持一致（`pool.health > 0`、`smart.health = 0` 为 critical；`traffic.quota_pct` > 95 为 critical、> 80 为 warning），到期类按剩余天数分两档，`agent_outdated` 为 info，`firing_alert` 取告警自身级别。
2. **需要关注的响应形状。** 规格说「返回条目列表」，本计划包成 `{"items": [...], "generated_at": 毫秒}`，与第 1 期列表接口的 `items` 约定一致，不分页（条目数有界）。`title` 是主体（设备名、`设备名: 标签`、探测名、告警标题），`detail` 是服务端生成的英文短句；界面应按 `kind` + `value` 自行本地化，把 `detail` 当兜底。`device_id`、`value` 可为 `null`。
3. **需要关注的边界。** `agent_offline` 按 `devices.last_seen` 判断，从未连接的设备（`last_seen = 0`）不算；取自最新值缓存的条目忽略超过 24 小时未更新的值；`agent_outdated` 只在两边版本号都是合法语义化版本时判断（`dev` 构建不提示）；同一台设备可能同时出现 `agent_offline` 和它的离线 `firing_alert`，两者来源不同，不去重。磁盘预测把拟合线在「现在」的值 ≥ 100 视为 0 天。
4. **看板布局的上下限与各组件的 `options`。** 规格只给了示例和两条规则（组件数 ≤ 40、`x + w ≤ cols`）。本计划补全：`cols` 1–24；`id` 格式与唯一性；`y ≤ 1000`、`h ≤ 50`；`title ≤ 100` 字符；各类型 `options` 的字段、取值范围见任务 9 的表，`range` 取第 1 期 14.3 的六档，`stat` 取 `avg`/`max`（对应 `store.Point` 的两个值）；规格没有给 `text` 组件的 `options`，定为 `{"text": "…"}`（纯文本，≤ 4000 字符）。未知字段一律拒绝；不校验设备是否存在；不检查组件是否重叠（由前端网格库处理）。
5. **看板的归属与共享。** 规格只说「shared=1 所有用户可见（只有所有者和管理员可改）」「viewer 可创建自己的看板」。本计划补全：管理员可见、可改所有看板；不可见的看板返回 404，可见不可改返回 403；任何所有者都可把自己的看板设为共享；每个用户最多 50 个；列表不分页。
6. **状态页管理接口。** 按规格字面，两个 GET 也要求 operator（viewer 看不到状态页配置）。规格没有单个状态页的 GET，列表直接返回完整对象且不分页（最多 50 个）；公告列表按第 1 期的 `limit`/`cursor` 约定分页。
7. **状态页条目。** `name` 必填（1–80 字符），公开页绝不回退到内部名称；`heading` 的 `id` 存为 0；最多 100 项；保存时校验设备/探测存在，之后被删除的条目在公开页显示为 `unknown`。`domain` 不得等于保存请求自身的 `Host`（防止把面板地址变成状态页专用域名而锁死自己）。
8. **状态与整体状态的推导。** 规格只列了四个状态值。推导规则见任务 12 的表；其中「设备 5 分钟无上报也算 down」是为了在离线规则被禁用时仍给出正确状态，「探测最近一次失败但告警未触发为 degraded」给了 `degraded` 一个明确含义。
9. **可用率的口径。** 百分数 0–100，两位小数，无数据为 `null`；`history` 按 UTC 自然日，旧的在前，最后一项是今天到目前为止。设备的离线时长从离线告警的 `fired_at` 起算（比实际断开晚约 90 秒，因此可用率略偏高）；窗口早于设备创建时间的部分不计。它依赖已恢复告警的保留期（默认 90 天）不短于 30 天——把 `OVP_RETENTION_ALERTS` 调到 30 天以内会让 30 天可用率偏高。探测只用 `probe_results_1h`（规格原文），当前未满的一小时不计入，新建的探测在第一个整点聚合之前可用率为 `null`。
10. **徽章的 `{index}`。** 定为公开视图 `items` 数组的下标（从 0 开始，标题也占一个下标）；指向标题或越界返回 404。规格写的路径是 `/api/v1/public/status/{slug}/badge/{index}.svg`；对外地址不变，但路由模式和接口描述里最后一段写成整段参数 `{file}`（取值 `<index>.svg`，模式 `^[0-9]{1,4}\.svg$`），因为 Go 的 `http.ServeMux` 与 `hubtest` 的路径匹配都不支持段内通配。
11. **独立域名。** 只按 `Host` 头匹配（忽略大小写、端口、结尾的点），不读 `X-Forwarded-Host`——反向代理必须原样传递 `Host`（文档站的反向代理示例需要注明，留给计划 6 / 文档）。独立域名下只能访问绑定的那一个页面（别的 slug 也是 404）；「静态资源」定义为网页构建产物中存在的任何非 `.html` 文件；域名绑定在未发布页面上时整个域名返回 404，而不是退回面板。域名表缓存 30 秒，管理接口变更后立即失效。
12. **`GET /status/{slug}` 与根路径的外壳。** 为满足「未发布则 404」，面板主机上的 `/status/{slug}` 也由公开处理器直接响应，不走通用的单页应用回退。外壳是注入了 `<meta name="ovp-status-slug" content="…">` 的 `index.html`。**这是给计划 6 的约定**：网页入口检测到该 `meta` 时只挂载公开状态页视图，只请求 `/api/v1/public/status/<slug>`，不请求 `/api/v1/me` 等内部接口。
13. **公开接口的实现位置。** 按第 1 期规格 19.3：公开 JSON 与徽章是 `api.Server` 上用 `HandlePublic` 登记的路由（无认证、无 CSRF、无自动审计；接口描述里 `security: []`、不带 `x-min-role`），因此和其他 `/api/v1/` 路径一样受初始化闸门约束——初始化完成前返回 `409 setup_required`（那时也不存在任何状态页）。独立域名的隔离必须在所有路由之前判断，`/status/<slug>` 的外壳要做到「未发布则 404」，这两件事留在最外层中间件 `Public.Wrap` 里；`Wrap` 自己不响应 JSON，独立域名下只把本页的两条公开接口路径交给后面的处理器。公开路由只登记 `GET`（含 `HEAD`），其他方法由 `api.Server` 按未登记路由处理（404 或 405）。限流只作用于 JSON 与徽章，不作用于外壳和静态资源。缓存在规格的 30 秒之外增加了「管理接口变更后立即失效」。
14. **公开响应的少量增补。** 增加了 `generated_at`；`incidents` 只返回最近 20 条，且不含公告 ID；标题条目的 `history` 为空数组，设备/探测条目恒为 30 项。
15. **迁移 4 是共享的（已定案）。** 迁移 4 是嵌入的 `hub/store/migrations/0004_v04.sql`（第 1 期计划 3 的运行器要求序号连续 1..N）。本计划只写三张表与 `status_pages_domain` 索引的部分并给出完整 SQL；`users.oidc_subject` 属于计划 5。两部分语句互不依赖，谁先执行谁建文件，后执行的追加到末尾（见任务 1）。
16. **没有设备的告警。** 第 2 期服务端执行的探测没有设备。定案是：计划 3 重建 `alerts` 表后 `device_id` 可为 NULL，读取一律用 `COALESCE(device_id, 0)`，接口里这类告警的 `device_id` 为 `0`。本计划读取告警的查询（任务 4）用的就是 `COALESCE(device_id, 0)`，两种表结构下都能工作。
17. **路由测试环境。** 全部路由测试用第 1 期的 `hub/hubtest`，本计划不创建也不扩展它。由此带来的三个取舍：（1）环境里只有 `admin`、`operator`、`viewer` 三个用户，看板的归属测试以 `viewer` 为所有者、以 `operator` 充当「其他用户」，不再另建第二个 viewer——被测的规则是「既不是所有者也不是管理员」，与对方的角色无关；（2）`hubtest` 的时钟从 `hubtest.StartMS`（14:13:20 UTC）起，而状态页夹具的可用率期望值按正午推算，所以 `statuspage` 包的测试用自己的 `newEnv`（`hubtest.New` 之后把时钟拨到 2027-03-01T12:00:00Z）；（3）`hubtest.Do` 不能改 `Host` 头和客户端地址，独立域名与限流测试里这类请求由 `statuspage` 包自己的 `newReq`/`serve`/`getOn` 构造，并通过给导出字段 `Env.Handler` 赋值让 `Do` 的请求也经过 `Wrap`。
18. **400 的错误码与协议判断。** 参数校验失败统一为 `bad_request`（第 1 期定案）。本计划没有任何判断 HTTP/HTTPS 的逻辑（独立域名只比较 `Host`，公开接口不设置 Cookie）；今后如需判断，一律用 `api.IsHTTPS(r)`。
19. **公开路由上的凭证（按第 1 期计划 4 的实际行为）。** `HandlePublic` 登记的路由在认证之前就交给处理函数，所以带有效令牌的请求照常 200（没有主体信息），带无效或格式错误的 `Authorization` 头也照常 200，而不是 401。任务 14 的 `TestPublicRoutesNeedNoLoginButAcceptOne` 断言的就是这一点。
20. **列表的最后一页（已定案，第 1 期规格 19.3）。** 分页列表（公告列表）在最后一页返回 `"next_cursor": null`。不分页的列表与第 1 期（令牌、用户、规则、渠道、静默等）一致，也带这个字段且恒为 `null`：看板列表 `{"items": [...], "next_cursor": null}`（任务 5 的 `DashboardList`、任务 10 的 `listJSON`）、状态页列表同样（任务 5 的 `StatusPageList`、任务 11 的 `pageListJSON`）；两个 OpenAPI 结构都是 `required: [items, next_cursor]`、`next_cursor: { type: string, nullable: true }`，Go 结构体字段为 `NextCursor *string`（不赋值即为 `null`），测试断言解码后为 `nil` 且响应正文含 `"next_cursor":null`。`GET /api/v1/attention` 的 `{"items": [...], "generated_at": 毫秒}` 是一次计算出的快照（第 2 条），不是资源列表，不加 `next_cursor`。
21. **服务端装配（已定案，第 1 期规格 19.2）。** 任务 16 插在 `// wire:update` 的上一行，用 `a.st`、`a.clk`、`a.api`；`statusPublic` 存进 app 字段，`listenAndServe` 用它包住 `a.mux`。`hub/webui` 新增导出函数 `FS()`（第 1 期只导出 `Handler()`）。

## 自检记录

**规格覆盖**

| 规格要求 | 任务 |
|---|---|
| 迁移 4：`dashboards`、`status_pages`、`status_incidents`、`status_pages_domain` 索引；升级后数据完整 | 1 |
| 8.1 条目来源（10 种 kind）、48 点下限的最小二乘预测、按严重程度排序、60 秒缓存、`GET /api/v1/attention`（viewer） | 4、6、7、8 |
| 8.2 布局校验（≤ 40、`x + w ≤ cols`、五种组件及其 `options`）、五条路由、viewer 可创建、共享规则 | 2、9、10 |
| 8.3 `items` 结构、管理接口（operator）、事件公告 | 3、11 |
| 8.3 公开 JSON、徽章、`GET /status/{slug}`、仅 `published=1` 有效 | 12、13、14 |
| 8.3 信息最小化、专门的公开视图结构体 | 4（查询层）、12、15（字段白名单） |
| 8.3 设备可用率由离线告警推导、探测取 `probe_results_1h`、30 个每日桶 | 4、12 |
| 8.3 独立域名：根路径显示该页，其余除公开接口和静态资源外 404 | 14、15 |
| 8.3 每 IP 每分钟 60 次、响应缓存 30 秒 | 13、14 |
| 9.1 路由与最低角色（公开路由经 `HandlePublic`） | 5（`x-min-role` / `security: []`）、8、10、11、14；装配在 16 |
| 11 公开响应不含主机名、IP、ID（扫描响应文本）；未发布 404；独立域名 `/api/v1/me` 404 | 15、14 |
| 第 1 期 17：每个路由有契约测试和角色测试；时间逻辑注入时钟、无固定 sleep | 5（接口描述先于测试）、8、10、11、14（第 1 期的 `hubtest.Do` 自动校验）；全部测试用 `clock.Fake` |
| 第 1 期 19.3：唯一的 `hub/hubtest`、`HandlePublic`、`bad_request`、`api.IsHTTPS` | 0（复核）、5、8、10、11、12、14、15 |
| `openapi.yaml` 增量（含完整布局结构与各组件 `options`） | 5 |

不在本计划（已在开头声明）：OIDC、Prometheus 导出、S3 备份、全部网页。

**占位符扫描**：全文没有「待定」「稍后实现」「类似任务 N」之类的步骤；每个代码步骤都给出了完整代码。迁移 4（任务 1）和服务端装配（任务 16）只用第 1 期定下的事实名字（嵌入的 `0004_v04.sql`；`a.st`、`a.clk`、`a.api`、`a.mux`、`// app:fields`、`// wire:update`、`realIP`），没有「换成实际名字」的说明；任务 0 用 `grep` 确认这些名字，不符即停止。

**类型一致性**（自检时发现并已就地修正的问题）：

- `store` 的包内辅助 `displayRow`、`flag01`、`affectedOrNotFound` 在任务 2 定义，任务 3 使用；任务 3 的 Consumes 已列出三者。
- `Invalidator` 在任务 11 定义，`*Public`（任务 14）实现它；任务 11 的测试用计数替身，不依赖任务 14。
- 测试辅助的归属：`testNow`、`hourly` 在任务 6，任务 7 使用；`show` 在任务 12 的 `uptime_test.go`，同任务的 `view_test.go` 使用；`seedFixture` 与 `fx*` 常量在任务 12，任务 14、15 使用；`newEnv`、`fxNow`、`decode`、`nowMS`、`execSQL` 在任务 11 的 `manage_test.go`，任务 12、14、15 使用（`hub/attention`、`hub/dashboard` 的测试包各自带一份 `decode`、`nowMS`）；`publicEnv`、`panelStub`、`newReq`、`serve`、`getOn`、`testDomain`、`jsonPath`、`badgePath` 在任务 14，任务 15 使用。各任务的 Consumes 均已写明。
- `hubtest` 的调用全部对照第 1 期规格 19.3 的最终接口：`Do`/`DoRaw` 的第一个参数是 `auth.Role`（匿名为 `hubtest.Anonymous`），返回 `*hubtest.Response`（`Status`、`Header`、`Body []byte`、`JSON(v)`、`ErrorCode()`）；用户 ID 取 `env.UserID(role)`，令牌取 `env.Token(role)`。任务 14、15 中自己构造的请求返回 `*httptest.ResponseRecorder`（`Code`、`Header()`、`Body`），两种类型在代码里没有混用。
- 修正：任务 7 的边界用例由「恰好 14 天」改为 13.5 天、任务 6 的「已写满」用例改为拟合值 101，避免浮点误差导致的偶发失败；任务 8、10 中对 JSON 文本的逐字节比较改为解码后比较，不依赖 `api.WriteJSON` 的空白格式；任务 12 的 `fmt.Sprint` 改为 `fmt.Sprintf`（`Sprint` 在字符串操作数之间不加空格）；任务 5 的 YAML 中含逗号的行内 `description` 加了引号。
- 修正：任务 14 中对公开接口的 `POST` 用 `DoRaw`——接口描述里该路径只有 `get` 操作，契约校验找不到对应操作；期望值为 404 或 405（由 `api.Server` 对未登记方法的处理决定）；任务 15 的 `publicResponses` 参数类型定为 `*hubtest.Env`。

**与后续定案对齐时的修订**（第 1 期规格 19.3）：

- 任务 5 不再创建 `hub/hubtest`，只追加接口描述；14 个需要登录的操作补了 `x-min-role`，错误响应改引第 1 期的 `#/components/responses/Error`（删去本计划自定义的 `DisplayError`），徽章路径的最后一段改为整段参数 `{file}`。
- 任务 8、10、11、12、14、15 的测试全部改写到第 1 期的 `hubtest` 接口上；缺少的辅助函数放在各包自己的 `_test.go`。
- 任务 14：公开 JSON 与徽章从 `Wrap` 里移出，改由 `(*Public).RegisterRoutes` 经 `HandlePublic` 登记；`Wrap` 只保留独立域名隔离、页面外壳与静态资源。任务 16 相应增加一行登记。
- 任务 0：增加 `go doc ./hub/hubtest` 的核对；`bad_request` 作为既定事实写明；删去「第 1 期若已有测试辅助包则薄封装」的条件分支。
- 列表的最后一页：公告列表 `next_cursor` 在最后一页为 `null`（第 1 期规格 19.3）。任务 5 的 `StatusIncidentList.next_cursor` 改为 `nullable: true`，任务 11 的 `incidentListJSON.NextCursor` 与测试的 `incidentListBody.NextCursor` 改为 `*string`，测试断言第二页为 `nil`。不分页的看板列表与状态页列表也改为带 `"next_cursor": null`（与第 1 期不分页列表一致）：任务 5 的 `DashboardList`、`StatusPageList` 加 `next_cursor`（`nullable: true`，列入 `required`），任务 10 的 `listJSON`、任务 11 的 `pageListJSON` 与两个测试结构体 `dashList`、`pageListBody` 加 `NextCursor *string`，列表测试断言它为 `nil` 且正文含 `"next_cursor":null`；任务 16 冒烟检查第 3 条的期望改为 `{"items":[],"next_cursor":null}`。
- 迁移 4 改为嵌入的 `hub/store/migrations/0004_v04.sql`（第 1 期计划 3 的运行器：`hub/store/migrate.go`、`//go:embed migrations/*.sql`、`loadMigrations()`、序号连续 1..N），与计划 5 共用、各自追加。删去了 Go 常量形式的 `migrate_v4_display.go` 和「按已有形式登记」的分支；任务 0 第 3 步改为确认运行器并要求 `0002_v02.sql`、`0003_v03.sql` 已存在。迁移测试改为只执行迁移 1–3 造出版本 3 的库再用 `Open` 升级，不再「倒带」最新库（以后加了迁移 5 也不会重跑失败），也不再需要删除计划 5 的列。
- 任务 16 的装配改用第 1 期的事实名字：`a.st`、`a.clk`、`a.api`、`// app:fields`、`// wire:update`（插在它上一行，与计划 5 相同）、`listenAndServe` 里的 `realIP(a.mux, a.cfg.TrustedProxies)`；删去 `st`/`clk`/`apiSrv`/`webRoot`/`clientIP` 等「换成实际名字」的占位。`hub/webui` 只导出 `Handler()`，因此任务 16 新增 `webui.FS()`（`hub/webui/fs.go`，带测试）；`PublicOptions.ClientIP` 留空，因为 `realIP` 已把真实客户端地址写进 `RemoteAddr`。`Wrap` 包住整个 `a.mux`，`realIP` 在它外面（不做路由决定）。
- 任务 14 的 `TestPublicRoutesNeedNoLoginButAcceptOne` 按第 1 期计划 4 的实际行为补了断言：`HandlePublic` 登记的路由在调用 `Authenticate` 之前就交给处理函数，所以无效、格式错误或非 Bearer 的 `Authorization` 头都被忽略，仍返回 200（不是 401）。
- 构建命令统一带 `-tags nowebui`（任务 0 第 8 步、任务 16 第 4 步的 `go build` 与 `go list`）。
