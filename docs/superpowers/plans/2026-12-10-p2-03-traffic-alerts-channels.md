# 流量账本、告警升级、派生规则、新渠道 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 为 OmniViewPlus v0.3 的服务端加入流量账本（按计费周期累计流量、派生指标、REST 接口）、告警升级、7 条新的默认全局规则，以及 Discord、Slack、Gotify、Server酱、PushPlus 五个通知渠道。

**Architecture:** 新包 `hub/traffic` 持有账本：纯函数计算周期，`Ledger` 在接入层的 `OnReport` 回调里按计数器差值累加到 `traffic_usage`，并定时把 `traffic.*` 派生指标经 `store.AppendSamples` 写入普通序列，因此画图和告警不需要任何特殊路径。告警升级是 `hub/alert` 里一个只读写数据库的独立 `escalator`（不依赖引擎的内存状态机），默认规则用 `settings` 表的种子标记保证只写一次。新渠道各自一个文件，实现第 1 期的 `notify.Channel` 接口并在 `init()` 注册。

**Tech Stack:** Go 1.26、`modernc.org/sqlite`、标准库 `net/http` / `time/tzdata`、`internal/clock`、`github.com/getkin/kin-openapi`（仅测试）。

本文是第 2 期计划 3/6，规格来源：[第 2 期规格](../specs/2026-12-10-phase-2-deep-monitoring-spec.md) 第 6 节（迁移 3 中的 `alert_rules`/`alerts` 列与流量表）、7.1、7.2、7.3、7.5、9.1（流量路由）、11。前置：第 1 期全部完成、第 2 期计划 1 与计划 2 完成（计划 2 先于本计划整体执行；计划 2 执行时会先借用本计划的 Task 1，见 Task 0 Step 0）。

## Global Constraints

- Go 模块 `github.com/tsix2019/omniviewplus`，仓库根目录单一模块，`go 1.26`，`CGO_ENABLED=0`。
- 不新增任何 Go 依赖。`time/tzdata` 是标准库；`kin-openapi` 已在第 1 期白名单内且只用于测试。
- 代码标识符、注释、提交信息、日志用英文；提交信息用约定式提交（`feat:`、`fix:`、`test:`、`docs:`）。
- 数据库时间一律为 Unix 毫秒整数；REST 的 JSON 字段一律 snake_case，时间一律 Unix 毫秒。
- 所有写操作经 `store.Store.Write`（单一写协程）；样本经 `store.Store.AppendSamples`。
- 所有依赖时间的逻辑通过 `internal/clock.Clock` 注入；测试中不使用固定 `sleep` 等待（黑盒测试里唯一允许的是 `hub/alert/p2_03_env_test.go` 里 `(*p2Env).Eventually` 的「带截止时间的轮询」）。
- REST 错误格式 `{"error": {"code": "...", "message": "..."}}`；列表响应 `{"items": [...], "next_cursor": "..."}`，最后一页 `next_cursor` 为 `null`（OpenAPI 里是 `nullable: true` 的字符串，Go 里是 `*string`）；`?limit=` 默认 50、最大 200。
- 角色：查看类接口 `viewer`，变更类接口 `operator`；每个变更操作写审计日志。
- 每个 REST 路由至少一个用 `kin-openapi` 校验响应的契约测试，且有角色限制测试。路由测试一律用第 1 期计划 4 建立的共享装配包 `hub/hubtest`（第 1 期规格 19.3），它的 `Do` 自动按 `proto/openapi.yaml` 校验响应；因此**先把路径和字段写进 `openapi.yaml`，再写基于 `Do` 的测试**（Task 6 → 7，Task 10 Step 3 → 4，Task 13 Step 3 → 4）。本计划不创建测试装配包，也不往 `hub/hubtest` 里加符号；它没有的辅助函数放在使用方自己的 `_test.go` 里。
- OpenAPI 的文件约定（第 1 期规格 19.3，`proto/openapi_test.go` 检查）：路径写全（`/api/v1/...`）；需要登录的操作写 `x-min-role`，公开操作写 `security: []` 且不带 `x-min-role`；`default` 响应引用 `#/components/responses/Error`。本计划没有公开路由（因此用不到 `(*api.Server).HandlePublic`），也没有判断 HTTPS 的代码（用不到 `api.IsHTTPS`）。
- 参数校验失败统一返回 400 `bad_request`（第 1 期规格 19.3 定下的值）。
- 构建与测试命令一律带 `-tags nowebui`（`./...` 包含 `hub/webui` 与 `hub/cmd/ovp-hub`，没有网页产物时需要它）。
- 服务端装配只用第 1 期规格 19.2 的 app 成员与标记（`a.st`、`a.clk`、`a.cfg`、`a.api`、`a.reportSinks`、`a.background`、`// wire:alert`），见 Task 5 Step 5、Task 7 Step 4。
- 通知渠道用 `httptest` 断言请求体；请求格式对照厂商官方文档并在代码注释与本文中注明文档地址。
- 密钥类配置（Webhook 地址、令牌、SendKey）不得出现在日志、错误信息、审计详情和接口响应中。
- **迁移 3 是共享的**：从版本 2 起，迁移是嵌入的 SQL 文件 `hub/store/migrations/000N_<name>.sql`。迁移 3 是 `hub/store/migrations/0003_v03.sql`，计划 2（探测增强）和本计划都往这个文件里写语句：计划 2 写 `probes`、`probe_results_*`、`silences` 的部分，本计划写 `alert_rules`、`traffic_plans`、`traffic_usage` 的部分，并且**独占 `alerts` 表的重建**。两部分涉及的表互不相交，**先后顺序无关**，见 Task 1。
- 本计划不做：采集器（计划 1）、探测与维护窗口（计划 2）、需要关注/看板/状态页（计划 4）、OIDC/Prometheus/S3（计划 5）、网页（计划 6）。

## 文件结构

| 文件 | 动作 | 职责 |
|---|---|---|
| `hub/store/migrations/0003_v03.sql` | 新建或修改 | 迁移 3 中本计划的 SQL（规则两列、重建 `alerts`、两张流量表）；与计划 2 共用这一个文件，顺序无关 |
| `hub/store/testdata/schema_v1.sql` | 新建 | 第 1 期规格 8.3 的建表语句原文，作为迁移测试夹具 |
| `hub/store/migrate_p2_03_test.go` | 新建 | 迁移 3（本计划部分）的升级测试 |
| `proto/metrics/names.go` | 修改 | 追加 `traffic.*` 三个指标名常量 |
| `hub/store/traffic.go` / `traffic_test.go` | 新建 | `traffic_plans`、`traffic_usage` 的读写 |
| `hub/traffic/cycle.go` / `cycle_test.go` | 新建 | 周期起止计算（纯函数） |
| `hub/traffic/ledger.go` / `ledger_test.go` | 新建 | `Ledger`：计数器差值、周期切换、校准、重置、当前状态 |
| `hub/traffic/derive.go` / `derive_test.go` | 新建 | 派生指标与定时循环 |
| `hub/traffic/routes.go` / `routes_test.go` | 新建 | 六个 REST 路由、请求校验；测试用 `hub/hubtest`，本包需要的辅助函数（建环境加账本、建设备）就在 `routes_test.go` 里 |
| `hub/alert/p2_03_env_test.go` | 新建 | 包 `alert_test` 的黑盒测试环境：在共享的 `hub/hubtest` 之上启动告警引擎并注册其路由，外加建设备、带截止时间的轮询两个辅助函数（`hubtest` 本身不改） |
| `hub/cmd/ovp-hub/serve.go`（`(*app).serve` 的 `// wire:alert` 段） | 修改 | 创建 `Ledger`、追加到 `a.reportSinks`、`ledger.RegisterRoutes(a.api)`、用 `a.background` 启动派生循环 |
| `hub/alert/scope.go` / `scope_test.go` | 新建 | `pickMostSpecific`：同一最具体层级上的全部规则 |
| `hub/alert/seed_v2.go` / `seed_v2_test.go` | 新建 | v0.3 默认规则种子（只写一次） |
| `hub/store/escalation.go` / `escalation_test.go` | 新建 | 升级用的查询与标记、规则的升级字段读写 |
| `hub/alert/escalate.go` / `escalate_test.go` | 新建 | `escalator` |
| `hub/alert/escalate_api.go` / `escalate_api_test.go` | 新建 | 规则负载中升级字段的校验 |
| `hub/alert/`（引擎与规则/告警路由，名称见 Task 0） | 修改 | 接入种子、无数据窗口、升级器、规则负载的两个新字段、告警的 `escalated_at`、读取可空的 `alerts.device_id` |
| `hub/alert/seed_v2_blackbox_test.go` | 新建 | 种子规则生效、同一指标两条全局规则同时触发的引擎级黑盒测试 |
| `hub/alert/nodata.go` / `nodata_test.go` | 新建 | `noDataWindow`：`3 × max(上报间隔, ExpectedInterval(metric))` |
| `hub/alert/nodata_blackbox_test.go` | 新建 | 慢指标在预期间隔内触发、真正过期仍算无数据的假时钟黑盒测试 |
| `hub/alert/p2_03_api_test.go` | 新建 | 规则负载、`escalated_at`、引擎运行升级器的黑盒测试 |
| `hub/alert/p2_03_channels_test.go` | 新建 | 新渠道密钥掩码的黑盒测试 |
| `hub/notify/vendor.go` / `vendor_test.go` | 新建 | 新渠道共用的 HTTP 与文案辅助函数 |
| `hub/notify/discord.go`、`slack.go`、`gotify.go`、`serverchan.go`、`pushplus.go`（各带 `_test.go`） | 新建 | 五个渠道 |
| `hub/notify/secretfields.go` | 新建 | 需要整体掩码的字段表 |
| `proto/openapi.yaml` | 修改 | 流量路由与结构、规则与告警的新字段、渠道类型 |

---

### Task 0: 复核前提

第 1 期和计划 1 的代码在本文写成时还不存在。本任务不写代码，只确认本计划依赖的符号和文件与实际一致。**任何一项不一致：停下，先对照差异修订本文对应任务（或回头修正前面的实现），再继续。** 把每项的实际结果记到 PR 描述里。

**Files:** 无（只读）

**Interfaces:**
- Consumes: 第 1 期规格第 19 节（含 19.1–19.3）的全部签名、9.2/9.3 的行为；其中路由测试装配包 `hub/hubtest`（第 1 期计划 4 建立）用 `go doc ./hub/hubtest` 确认。
- Produces: 一份「定位记录」，后续任务引用其中的名字（标为 **L1**–**L9**）。

- [ ] **Step 0: 确认计划 2（探测增强，`2026-12-10-p2-02-probes.md`）已经整体执行**

本计划在计划 2 **之后**执行：Task 10 的升级器直接调用计划 2 改过签名的 `silenced(silences []store.Silence, dev *store.Device, probeID int64, now time.Time) bool`，本文不提供第 1 期三参数签名的过渡写法。唯一的例外是本计划的 Task 1：计划 2 的 Task 0 要求在它的 Task 11 之前先执行本计划的 Task 1（`alerts.device_id` 可空），所以执行到这里时 Task 1 通常已经做完。

```bash
go doc -u ./hub/alert silenced
ls hub/store/migrations/
grep -n 'probe_results_1h\|alerts_new\|escalate_after_sec\|traffic_plans' hub/store/migrations/0003_v03.sql
grep -n 'TrafficUsed' proto/metrics/names.go
```

期望：第一条输出 `func silenced(silences []store.Silence, dev *store.Device, probeID int64, now time.Time) bool`；目录里有 `0001_*.sql`、`0002_v02.sql`、`0003_v03.sql`；`0003_v03.sql` 里有计划 2 的 `probe_results_1h`。若 `silenced` 还是第 1 期的 `silenced(silences, dev, nowMS int64)` 或 `0003_v03.sql` 不存在：停下，先执行计划 2。

若 `0003_v03.sql` 里已有 `alerts_new`、`escalate_after_sec`、`traffic_plans` 且 `names.go` 里已有 `TrafficUsed`（本计划的 Task 1 已随计划 2 执行），Task 1 不再重复写文件，只运行它 Step 5 和 Step 7 里的测试命令确认通过，然后从 Task 2 开始。

- [ ] **Step 1: 确认固定签名（第 1 期规格第 19 节）**

逐条运行，期望每条都有且只有一处匹配：

```bash
grep -n '^module github.com/tsix2019/omniviewplus$' go.mod
grep -n '^go 1.26' go.mod
grep -n 'getkin/kin-openapi' go.mod
grep -rn 'func NewFake(start time.Time) \*Fake' internal/clock
grep -rn 'func (f \*Fake) Advance(d time.Duration)' internal/clock
grep -rn 'NewTicker(d time.Duration) Ticker' internal/clock
grep -rn 'func Open(ctx context.Context, path string, clk clock.Clock) (\*Store, error)' hub/store
grep -rn 'func (s \*Store) Write(ctx context.Context, fn func(tx \*sql.Tx) error) error' hub/store
grep -rn 'func (s \*Store) Reader() \*sql.DB' hub/store
grep -rn 'ErrNotFound = errors.New' hub/store
grep -rn 'func (s \*Store) CreateDevice(ctx context.Context, name, group, tokenHash, fingerprint string) (int64, error)' hub/store
grep -rn 'func (s \*Store) GetDevice(ctx context.Context, id int64) (\*Device, error)' hub/store
grep -rn 'func (s \*Store) TouchDevice(id int64, tsMS int64)' hub/store
grep -rn 'func (s \*Store) AppendSamples(points \[\]SamplePoint)' hub/store
grep -rn 'func (s \*Store) Flush(ctx context.Context) error' hub/store
grep -rn 'func (s \*Store) LatestValue(deviceID int64, metric, label string) (Latest, bool)' hub/store
grep -rn 'OnReport .*func(deviceID int64, tsMS int64, samples \[\]\*ovpv1.Sample)' hub/ingest
grep -rn 'func New(o Options) \*Hub' hub/ingest
grep -rn 'func Open(dataDir string, envKey string) (\*Box, error)' hub/secret
grep -rn 'func NewBus() \*Bus' hub/stream
grep -rn 'func New(d Deps) \*Server' hub/api
grep -rn 'func (s \*Server) Handle(pattern string, min auth.Role, h HandlerFunc)' hub/api
grep -rn 'func (s \*Server) Handler() http.Handler' hub/api
grep -rn 'func WriteJSON(w http.ResponseWriter, status int, v any)' hub/api
grep -rn 'func Error(status int, code, message string) error' hub/api
grep -rn 'func DecodeJSON(r \*http.Request, v any) error' hub/api
grep -rn 'func (s \*Server) Audit(r \*http.Request, action, target string, detail any)' hub/api
grep -rn 'RoleViewer Role = "viewer"' hub/auth
grep -rn 'func Register(c Channel)' hub/notify
grep -rn 'func Get(typ string) (Channel, bool)' hub/notify
grep -rn 'func NewDispatcher(st \*store.Store, box \*secret.Box, clk clock.Clock) \*Dispatcher' hub/notify
grep -rn 'func (d \*Dispatcher) Send(channelIDs \[\]int64, msg Message)' hub/notify
grep -rn 'func (d \*Dispatcher) Test(ctx context.Context, channelID int64) error' hub/notify
grep -rn 'func NewEngine(st \*store.Store, ing \*ingest.Hub, n \*notify.Dispatcher, bus \*stream.Bus, clk clock.Clock, publicURL string) \*Engine' hub/alert
grep -rn 'func (e \*Engine) Run(ctx context.Context)' hub/alert
grep -rn 'func (e \*Engine) RegisterRoutes(s \*api.Server)' hub/alert
```

再确认共享的路由测试装配包（第 1 期规格 19.3，第 1 期计划 4 建立）：

```bash
go doc ./hub/hubtest
go doc ./hub/hubtest Env
go doc ./hub/hubtest Response
ls hub/internal/hubtest 2>/dev/null
```

期望 `go doc ./hub/hubtest` 列出的导出符号与规格 19.3 完全一致：常量 `Anonymous`、`ReadOnly`（类型 `auth.Role`）、`Password`、`Origin`、`RemoteAddr`、`StartMS`；`func New(t testing.TB, tweak ...func(*config.Config)) *Env`；`func SpecPath() string`；类型 `Env`（字段 `Server *api.Server`、`Handler http.Handler`、`Store *store.Store`、`Clock *clock.Fake`、`Bus *stream.Bus`、`Secret *secret.Box`、`Ingest *ingest.Hub`、`Config *config.Config`、`Dir string`；方法 `UserID(role auth.Role) int64`、`Token(role auth.Role) string`、`Do(role auth.Role, method, path string, body any) *Response`、`DoRaw(...)` 同签名）；类型 `Response`（字段 `Status int`、`Header http.Header`、`Body []byte`；方法 `JSON(v any)`、`ErrorCode() string`）。`Do` 按 `proto/openapi.yaml` 校验响应，`DoRaw` 不校验。最后一条 `ls` 必须没有输出：仓库里不得存在 `hub/internal/hubtest`。本计划只使用这些符号，**不创建平行的装配包，也不往 `hub/hubtest` 里加任何东西**。

本计划的测试环境还用到第 1 期计划 5 的三个符号（不在规格第 19 节里）：

```bash
grep -rn 'func (d \*Dispatcher) Close()' hub/notify
grep -rn 'func (e \*Engine) SetReportInterval(d time.Duration)' hub/alert
grep -rn 'func (s \*Store) ListSilences(ctx context.Context) (\[\]Silence, error)' hub/store
```

期望各有一处匹配，且引擎在没有调用 `SetReportInterval` 时的上报间隔是 30 秒（`grep -n 'reportInterval:' hub/alert/*.go`）。不是 30 秒时，在 Task 8 的 `newP2Env` 里紧跟 `alert.NewEngine(...)` 之后加一行 `eng.SetReportInterval(30 * time.Second)`。

`notify.Message` 必须有字段 `Event, Severity, Title, Body, Device, URL string` 和 `At time.Time`；`notify.Channel` 必须是 `Type() string`、`Validate(config json.RawMessage) error`、`Send(ctx context.Context, config json.RawMessage, msg Message) error`。运行 `go doc ./hub/notify Message` 和 `go doc ./hub/notify Channel` 核对。

- [ ] **Step 2: 确认计划 1 的指标名已存在**

```bash
grep -n '"smart.health"\|"pool.health"\|"svc.failed"\|"temp.celsius"' proto/metrics/names.go
```

期望：四行都在。同时记下该文件里常量的命名风格（例如 `SmartHealth = "smart.health"`）；Task 1 追加的常量沿用同一风格。

计划 1 还必须已经提供第 2 期规格 7.2.1 的函数（Task 8 依赖它）：

```bash
grep -rn 'func ExpectedInterval(name string) time.Duration' proto/metrics
go doc ./proto/metrics ExpectedInterval
```

期望：恰好一处定义。并用一个临时测试或 `go run` 确认它的取值与 7.2.1 的表一致：`smart.health` → 30 分钟、`pool.health` 与 `svc.failed` → 5 分钟、`pkg.updates`（或任一 `pkg.` 前缀的名字，表是按前缀匹配的）→ 6 小时、`traffic.quota_pct` → 1 分钟、`cpu.usage` → 0。不一致时停下，先修计划 1 的实现。

- [ ] **Step 3: 定位第 1 期的私有实现点（定位记录 L1–L9）**

下面每一项都要找到并记下**文件名和函数/类型名**：

| 编号 | 要找的东西 | 命令 | 用在 |
|---|---|---|---|
| L1 | 迁移目录与当前最高版本。从版本 2 起迁移是嵌入的 SQL 文件 `hub/store/migrations/000N_<name>.sql`：应有 `0001_*.sql`、`0002_v02.sql`（计划 1）和 `0003_v03.sql`（计划 2 已执行，Step 0）。迁移 2 若不是这个目录下的 SQL 文件，停下，先修计划 1 的实现 | `ls hub/store/migrations/`；`grep -n -A4 'func loadMigrations' hub/store/*.go` | Task 1 |
| L2 | 不是定位而是确认（第 1 期规格 19.2 定下的名字）：`hub/cmd/ovp-hub/serve.go` 的 `(*app).serve(ctx context.Context) error` 里有 `// wire:api`、`// wire:alert`、`// wire:update` 标记各一处，`// wire:alert` 段里有计划 5 的 `a.background(engine.Run)`；`app` 有成员 `st`、`clk`、`cfg`、`api`、`reportSinks []func(deviceID int64, tsMS int64, samples []*ovpv1.Sample)` 和方法 `background(fn func(ctx context.Context))`；`config.Config` 有 `ReportInterval time.Duration`。任何一项不符：停下，先修第 1 期 | `grep -n 'wire:api\|wire:alert\|wire:update\|a.background(engine.Run)\|reportSinks \[\]\|func (a \*app) background\|func (a \*app) serve' hub/cmd/ovp-hub/serve.go`；`grep -n 'ReportInterval *time.Duration' hub/config/*.go` | Task 5、7 |
| L3 | 第 1 期写入默认全局规则的函数及其调用点：`hub/alert/defaults.go` 的 `seedDefaultRules(ctx, st, nowMS)`，由 `hub/alert/engine.go` 的 `(*Engine).load` 第一行调用（第 1 期计划 5 Task 11、12）。不符时停下 | `grep -n 'func seedDefaultRules' hub/alert/defaults.go; grep -n 'func (e \*Engine) load' -A 3 hub/alert/engine.go` | Task 8 |
| L4 | 引擎里判定指标「无数据」的地方（第 1 期规格 9.2）：`hub/alert/eval.go` 的 `evalMetric` 里 `staleMS := (3 * e.reportInterval).Milliseconds()` 一行，上报间隔字段 `e.reportInterval`（第 1 期计划 5 Task 13）。不符时停下 | `grep -n 'staleMS :=' hub/alert/eval.go; grep -n 'reportInterval' hub/alert/engine.go` | Task 8 |
| L5 | 包 `alert` 的静默判断函数 `silenced`。计划 2 的 Task 12 把它的签名改成了 `silenced(silences []store.Silence, dev *store.Device, probeID int64, now time.Time) bool`（与探测无关的调用传 `probeID = 0`）。计划 2 已执行（Step 0），所以必须是这一版；若仍是第 1 期的 `silenced(silences, dev, nowMS int64)`，说明计划 2 没有执行完，停下 | `go doc -u ./hub/alert silenced`；`grep -n 'silenced(' hub/alert/*.go` | Task 10 |
| L6 | 规则接口的请求/响应结构体，以及创建、更新、列出规则的处理函数 | `grep -rn '/api/v1/rules' hub/alert` | Task 10 |
| L7 | 告警接口的响应结构体与查询 | `grep -rn '/api/v1/alerts' hub/alert` | Task 10 |
| L8 | 渠道配置的掩码函数与「提交掩码值表示不修改」的合并函数 | `grep -rn '\*\*\*\*\*\*\*\*' hub` | Task 13 |
| L9 | 第 1 期各渠道把 `Message.Event` 转成显示文字的地方 | `grep -rn '"repeat"' hub/notify` | Task 10 |

- [ ] **Step 4: 确认本计划对 REST 负载的假设**

打开 `proto/openapi.yaml`，核对下列假设。黑盒测试按这些形状写请求；**有出入时只改测试里的请求体，不改第 1 期的接口**。（A2–A4 原是自建测试装配对 `setup`、`login`、`users` 请求体的假设；改用 `hub/hubtest` 后不再需要，编号留空，其余编号不变。）

| 编号 | 假设 |
|---|---|
| A1 | 文件是 OpenAPI 3.0.x、路径写全（`/api/v1/...`）、有通用错误响应 `#/components/responses/Error`，需要登录的操作带 `x-min-role`（第 1 期规格 19.3；`head -3 proto/openapi.yaml`、`grep -c x-min-role proto/openapi.yaml`） |
| A5 | 规则对象的字段：`id, name, scope_type, scope_value, kind, metric, label, op, threshold, recover_threshold, duration_sec, severity, repeat_sec, channel_ids, enabled`；`GET /api/v1/rules` 返回 `{"items": [...]}` |
| A6 | 渠道对象的字段：`id, name, type, config, enabled, min_severity`；`GET /api/v1/channels` 返回 `{"items": [...]}`，其中 `config` 是掩码后的对象 |
| A7 | `GET /api/v1/alerts?state=firing` 返回 `{"items": [...]}`，告警对象含 `id` |
| A8 | 未登录访问需要登录的接口返回 401；角色不足返回 403 |
| A9 | 错误码：参数校验失败是 400 `bad_request`（第 1 期规格 19.3 定下的值，不是 `invalid_request`）；另外用到 `not_found`、`conflict`。确认命令：`grep -rhno 'Error([a-zA-Z.0-9]*, "[a-z_]*"' hub \| sed 's/.*"\(.*\)"/\1/' \| sort \| uniq -c`，三个码都应出现 |
| A10 | `alerts.kind` 列的取值与规则的 `kind` 相同（`offline`、`metric`、`probe`）：`grep -rn 'INSERT INTO alerts' hub` 查看写入处 |
| A11 | 引擎按第 1 期规格 9.1 的现行文字工作：最具体作用域层级上的**全部**启用规则各自独立求值（同一指标可以有 warning、critical 两条全局规则同时生效）。Task 8 的黑盒测试会验证这一点；若它失败，那是第 1 期的缺陷，回头修第 1 期，不在本计划里改 |

- [ ] **Step 5: 确认没有命名冲突**

```bash
ls hub/traffic hub/internal/hubtest 2>/dev/null
grep -rn 'type p2Env\|func newP2Env\|func newTrafficAPI' hub
grep -rn 'func vendor[A-Z]\|func pickMostSpecific\|func newEscalator\|func SeedRulesV2\|func SecretFields\|type TrafficPlan\|type EscalationRule' hub
```

期望：三条命令都没有输出（`hub/internal/hubtest` 不得存在：路由测试装配只有 `hub/hubtest` 一个）。

- [ ] **Step 6: 确认基线是绿的**

Run: `go build -tags nowebui ./... && go test -tags nowebui ./hub/... ./proto/... ./internal/clock/...`
Expected: 全部 `ok`，没有 `FAIL`。

---

### Task 1: 迁移 3（本计划部分）与指标名

**Files:**
- Create 或 Modify: `hub/store/migrations/0003_v03.sql`（定位记录 **L1**；文件已存在——计划 2 的迁移任务先执行的情况——就追加到它的末尾，不新建别的文件）
- Modify: `proto/metrics/names.go`
- Create: `hub/store/testdata/schema_v1.sql`
- Test: `hub/store/migrate_p2_03_test.go`
- Test: `proto/metrics/names_p2_03_test.go`

**Interfaces:**
- Consumes:
  - `store.Open(ctx context.Context, path string, clk clock.Clock) (*store.Store, error)`：打开时把数据库迁移到最新版本，版本记在 `PRAGMA user_version`。
  - `(*store.Store).Reader() *sql.DB`、`(*store.Store).Write(ctx, func(tx *sql.Tx) error) error`、`(*store.Store).Close() error`。
  - `clock.NewFake(start time.Time) *clock.Fake`。
  - `validate.MetricName(s string) bool`（`proto/validate`）。
- Produces:
  - 迁移文件 `hub/store/migrations/0003_v03.sql` 中本计划的部分（与计划 2 的部分顺序无关）。
  - 数据库列 `alert_rules.escalate_after_sec INTEGER NOT NULL DEFAULT 0`、`alert_rules.escalate_channel_ids TEXT NOT NULL DEFAULT '[]'`。
  - 重建后的 `alerts` 表（第 2 期规格第 6 节）：列与第 1 期相同，但 `device_id INTEGER REFERENCES devices(id) ON DELETE CASCADE` **可以为 NULL**（服务端执行的探测产生的告警没有所属设备），并新增 `escalated_at INTEGER`；索引 `alerts_firing`（`key` 在 `resolved_at IS NULL` 时唯一）和 `alerts_fired`（`fired_at`）保持原名原定义。此后所有读 `alerts.device_id` 的代码都必须能处理 NULL。
  - 数据库表 `traffic_plans`、`traffic_usage`（结构见 Step 4 的 SQL）。
  - 常量 `metrics.TrafficUsed = "traffic.used"`、`metrics.TrafficQuotaPct = "traffic.quota_pct"`、`metrics.TrafficDaysLeft = "traffic.days_left"`（包 `github.com/tsix2019/omniviewplus/proto/metrics`）。

**关于共享迁移：** 从版本 2 起，迁移是嵌入的 SQL 文件 `hub/store/migrations/000N_<name>.sql`：`loadMigrations()` 按文件名里的版本号升序读取，版本必须正好是 1..N，每个文件在一个事务里执行并把 `PRAGMA user_version` 推到 N。迁移 3 是 `hub/store/migrations/0003_v03.sql`，由计划 2 和本计划共同写成。规则：

1. `ls hub/store/migrations/` 里没有 `0003_*.sql`（计划 2 的迁移任务还没执行）：新建 `0003_v03.sql`，内容只有 Step 4 的 SQL。计划 2 之后把它的语句追加到**同一个文件**里。
2. 已经有 `0003_v03.sql`（计划 2 的迁移任务已执行）：把 Step 4 的 SQL 追加到该文件末尾，原有内容原样保留；**不要**新建 `0004_*.sql`。
3. 两份计划的语句**先后顺序无关**：计划 2 只动 `probes`、`probe_results_raw`、`probe_results_1h`、`silences`，本计划只动 `alert_rules`、`alerts`、`traffic_plans`、`traffic_usage`，涉及的表互不相交。`alerts` 表的重建（`device_id` 可空、新增 `escalated_at`）**归本计划独占**，计划 2 不对 `alerts` 写任何 DDL。
4. 两种情况下，已经用「只有半个迁移 3」跑过的开发库都要删掉重建；迁移 3 在 v0.3 发布前不对外，因此不需要补丁迁移。

- [ ] **Step 1: 生成第 1 期结构夹具**

夹具是第 1 期规格 8.3 节的建表语句原文。用下面的命令从规格中提取（不要手抄）：

```bash
mkdir -p hub/store/testdata
awk '/^### 8\.3 /{s=1} s&&/^```sql/{f=1;next} f&&/^```/{exit} f' \
  docs/superpowers/specs/2026-12-10-phase-1-core-spec.md > hub/store/testdata/schema_v1.sql
grep -c '^CREATE TABLE' hub/store/testdata/schema_v1.sql
```

Expected: 输出 `19`（users、sessions、api_tokens、audit_log、devices、enroll_tokens、device_inventory、series、samples_raw、samples_1m、samples_1h、probes、probe_results_raw、probe_results_1h、channels、alert_rules、alerts、silences、settings）。

Run: `head -1 hub/store/testdata/schema_v1.sql`
Expected: `CREATE TABLE users (`

- [ ] **Step 2: 写失败的迁移测试**

`hub/store/migrate_p2_03_test.go`：

```go
package store_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// openUpgraded builds a phase-1 (user_version=1) database containing one
// device, one rule and one firing alert, then opens it through store.Open so
// that every later migration runs against existing data.
func openUpgraded(t *testing.T) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ovp.db")
	schema, err := os.ReadFile("testdata/schema_v1.sql")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		string(schema),
		`PRAGMA user_version = 1`,
		`INSERT INTO devices (id, name, token_hash, created_at) VALUES (1, 'd1', 'h1', 1)`,
		`INSERT INTO alert_rules (id, name, scope_type, kind, metric, created_at)
		 VALUES (1, 'cpu', 'global', 'metric', 'cpu.usage', 1)`,
		`INSERT INTO alerts (id, rule_id, device_id, key, kind, severity, title, detail, fired_at)
		 VALUES (1, 1, 1, 'rule:1:dev:1:', 'metric', 'warning', 't', 'd', 1)`,
	} {
		if _, err := raw.Exec(q); err != nil {
			t.Fatalf("fixture: %v", err)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(context.Background(), path, clock.NewFake(time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatalf("open upgraded db: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestMigration3KeepsDataAndAddsEscalationColumns(t *testing.T) {
	st := openUpgraded(t)
	db := st.Reader()

	var after int64
	var chans string
	if err := db.QueryRow(`SELECT escalate_after_sec, escalate_channel_ids FROM alert_rules WHERE id = 1`).Scan(&after, &chans); err != nil {
		t.Fatal(err)
	}
	if after != 0 || chans != "[]" {
		t.Fatalf("rule defaults = (%d, %q), want (0, \"[]\")", after, chans)
	}

	var title string
	var esc sql.NullInt64
	if err := db.QueryRow(`SELECT title, escalated_at FROM alerts WHERE id = 1`).Scan(&title, &esc); err != nil {
		t.Fatal(err)
	}
	if title != "t" || esc.Valid {
		t.Fatalf("alert = (%q, escalated valid=%v), want (\"t\", false)", title, esc.Valid)
	}
}

// The alerts table is rebuilt: every phase-1 column value survives, device_id
// becomes nullable, and both indexes exist again with their original meaning.
func TestMigration3RebuildsAlerts(t *testing.T) {
	st := openUpgraded(t)
	ctx := context.Background()
	db := st.Reader()

	var (
		ruleID, deviceID, firedAt, lastNotified int64
		key, kind, severity, detail, ackedBy     string
		value                                    sql.NullFloat64
		resolvedAt, ackedAt                      sql.NullInt64
	)
	if err := db.QueryRow(`SELECT rule_id, device_id, key, kind, severity, detail, value, fired_at,
		resolved_at, last_notified_at, acked_by, acked_at FROM alerts WHERE id = 1`).Scan(
		&ruleID, &deviceID, &key, &kind, &severity, &detail, &value, &firedAt,
		&resolvedAt, &lastNotified, &ackedBy, &ackedAt); err != nil {
		t.Fatal(err)
	}
	if ruleID != 1 || deviceID != 1 || key != "rule:1:dev:1:" || kind != "metric" || severity != "warning" ||
		detail != "d" || value.Valid || firedAt != 1 || resolvedAt.Valid || lastNotified != 0 || ackedBy != "" || ackedAt.Valid {
		t.Fatal("the phase-1 alert row was not copied unchanged")
	}

	for _, name := range []string{"alerts_firing", "alerts_fired"} {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND tbl_name = 'alerts' AND name = ?`, name).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Errorf("index %s missing after the rebuild", name)
		}
	}
	var leftovers int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name = 'alerts_new'`).Scan(&leftovers); err != nil {
		t.Fatal(err)
	}
	if leftovers != 0 {
		t.Error("alerts_new still exists")
	}

	// device_id may now be NULL (alerts of probes run by the hub itself).
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO alerts (id, rule_id, device_id, key, kind, severity, title, detail, fired_at)
			VALUES (2, 1, NULL, 'probe:9', 'probe', 'critical', 'p', 'd', 2)`)
		return err
	}); err != nil {
		t.Fatalf("NULL device_id rejected: %v", err)
	}

	// alerts_firing is still unique per key among unresolved alerts ...
	err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO alerts (rule_id, device_id, key, kind, severity, title, detail, fired_at)
			VALUES (1, 1, 'rule:1:dev:1:', 'metric', 'warning', 't', 'd', 3)`)
		return err
	})
	if err == nil {
		t.Fatal("a second firing alert with the same key was accepted")
	}
	// ... and allows the key again once the first one is resolved.
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE alerts SET resolved_at = 4 WHERE id = 1`); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO alerts (id, rule_id, device_id, key, kind, severity, title, detail, fired_at)
			VALUES (3, 1, 1, 'rule:1:dev:1:', 'metric', 'warning', 't', 'd', 5)`)
		return err
	}); err != nil {
		t.Fatalf("re-firing after resolve rejected: %v", err)
	}

	// Deleting the device still removes its alerts and leaves device-less ones.
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM devices WHERE id = 1`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var ids string
	if err := st.Reader().QueryRow(`SELECT COALESCE(group_concat(id), '') FROM alerts`).Scan(&ids); err != nil {
		t.Fatal(err)
	}
	if ids != "2" {
		t.Fatalf("alerts left after deleting the device = %q, want \"2\"", ids)
	}
}

func TestMigration3TrafficTables(t *testing.T) {
	st := openUpgraded(t)
	ctx := context.Background()

	err := st.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO traffic_plans (device_id, cycle_kind, anchor_at, updated_at) VALUES (1, 'monthly', 5, 6)`); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO traffic_usage (device_id, cycle_start) VALUES (1, 5)`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	var iface, tz, direction, price string
	var day, days int
	var quota int64
	var expires sql.NullInt64
	if err := st.Reader().QueryRow(`SELECT iface, cycle_day, cycle_days, tz, quota_bytes, direction, expires_at, price
		FROM traffic_plans WHERE device_id = 1`).Scan(&iface, &day, &days, &tz, &quota, &direction, &expires, &price); err != nil {
		t.Fatal(err)
	}
	if iface != "" || day != 1 || days != 30 || tz != "UTC" || quota != 0 || direction != "both" || expires.Valid || price != "" {
		t.Fatalf("plan defaults wrong: %q %d %d %q %d %q %v %q", iface, day, days, tz, quota, direction, expires.Valid, price)
	}

	var rx, tx, adjRX, adjTX int64
	var lastRX, lastTX sql.NullFloat64
	if err := st.Reader().QueryRow(`SELECT rx, tx, adj_rx, adj_tx, last_rx_total, last_tx_total
		FROM traffic_usage WHERE device_id = 1 AND cycle_start = 5`).Scan(&rx, &tx, &adjRX, &adjTX, &lastRX, &lastTX); err != nil {
		t.Fatal(err)
	}
	if rx != 0 || tx != 0 || adjRX != 0 || adjTX != 0 || lastRX.Valid || lastTX.Valid {
		t.Fatal("usage defaults wrong")
	}

	// CHECK constraints reject unknown enum values.
	err = st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE traffic_plans SET cycle_kind = 'weekly' WHERE device_id = 1`)
		return err
	})
	if err == nil {
		t.Fatal("cycle_kind CHECK did not reject 'weekly'")
	}
	err = st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE traffic_plans SET direction = 'sum' WHERE device_id = 1`)
		return err
	})
	if err == nil {
		t.Fatal("direction CHECK did not reject 'sum'")
	}

	// Deleting the device cascades to both tables.
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM devices WHERE id = 1`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := st.Reader().QueryRow(`SELECT (SELECT COUNT(*) FROM traffic_plans) + (SELECT COUNT(*) FROM traffic_usage)`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("%d traffic rows survived device deletion", n)
	}
}
```

- [ ] **Step 3: 运行，确认失败**

Run: `go test ./hub/store/ -run 'TestMigration3' -v`
Expected: FAIL，错误含 `no such column: escalate_after_sec`（`0003_v03.sql` 还不存在时，也可能先在 `no such table: traffic_plans` 处失败）。

- [ ] **Step 4: 把本计划的 SQL 写进 `0003_v03.sql`**

按本任务开头的「关于共享迁移」规则，把下面的语句**原样**写入 `hub/store/migrations/0003_v03.sql`（文件不存在就新建，已存在就追加到末尾）。这是本计划在迁移 3 中的全部内容：

```sql
-- migration 3 (0003_v03.sql), part "plan p2-03": alert escalation + traffic ledger.
-- Plan p2-02 contributes the probes / probe_results / silences statements to this
-- same file. The two parts touch disjoint tables and may appear in either order.
-- The rebuild of alerts belongs to this part only.
ALTER TABLE alert_rules ADD COLUMN escalate_after_sec INTEGER NOT NULL DEFAULT 0;
ALTER TABLE alert_rules ADD COLUMN escalate_channel_ids TEXT NOT NULL DEFAULT '[]';

-- alerts: rebuilt so that device_id becomes nullable (probes run by the hub
-- have no device) and escalated_at is added. Same columns otherwise.
CREATE TABLE alerts_new (
  id INTEGER PRIMARY KEY,
  rule_id INTEGER,
  device_id INTEGER REFERENCES devices(id) ON DELETE CASCADE,
  key TEXT NOT NULL,
  kind TEXT NOT NULL, severity TEXT NOT NULL,
  title TEXT NOT NULL, detail TEXT NOT NULL,
  value REAL,
  fired_at INTEGER NOT NULL,
  resolved_at INTEGER,
  last_notified_at INTEGER NOT NULL DEFAULT 0,
  acked_by TEXT NOT NULL DEFAULT '', acked_at INTEGER,
  escalated_at INTEGER
);
INSERT INTO alerts_new (id, rule_id, device_id, key, kind, severity, title, detail, value,
                        fired_at, resolved_at, last_notified_at, acked_by, acked_at)
  SELECT id, rule_id, device_id, key, kind, severity, title, detail, value,
         fired_at, resolved_at, last_notified_at, acked_by, acked_at
  FROM alerts;
DROP TABLE alerts;
ALTER TABLE alerts_new RENAME TO alerts;
CREATE UNIQUE INDEX alerts_firing ON alerts(key) WHERE resolved_at IS NULL;
CREATE INDEX alerts_fired ON alerts(fired_at);

CREATE TABLE traffic_plans (
  device_id INTEGER PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
  iface TEXT NOT NULL DEFAULT '',
  cycle_kind TEXT NOT NULL CHECK (cycle_kind IN ('monthly','days','manual')),
  cycle_day INTEGER NOT NULL DEFAULT 1,
  cycle_days INTEGER NOT NULL DEFAULT 30,
  anchor_at INTEGER NOT NULL,
  tz TEXT NOT NULL DEFAULT 'UTC',
  quota_bytes INTEGER NOT NULL DEFAULT 0,
  direction TEXT NOT NULL DEFAULT 'both' CHECK (direction IN ('both','rx','tx','max')),
  expires_at INTEGER,
  price TEXT NOT NULL DEFAULT '',
  updated_at INTEGER NOT NULL
);

CREATE TABLE traffic_usage (
  device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  cycle_start INTEGER NOT NULL,
  rx INTEGER NOT NULL DEFAULT 0, tx INTEGER NOT NULL DEFAULT 0,
  adj_rx INTEGER NOT NULL DEFAULT 0, adj_tx INTEGER NOT NULL DEFAULT 0,
  last_rx_total REAL, last_tx_total REAL,
  PRIMARY KEY (device_id, cycle_start)
);
```

关于 `alerts` 重建的三点说明：

- 列清单与第 1 期规格 8.3 的 `alerts` 表逐列对照过；动手前先运行 `grep -n 'ALTER TABLE alerts' hub/store/migrations/*.sql`，若计划 1 或计划 2 已经给 `alerts` 加过别的列（按规格不应该有），把那些列同时加进 `alerts_new` 的定义和 `INSERT ... SELECT` 的两处列清单，否则数据会丢。
- `DROP TABLE alerts` 会连带删掉它的两个索引，所以最后两条 `CREATE INDEX` 不能省。没有任何表引用 `alerts`，所以在外键开启的情况下删表是安全的。
- 整个迁移文件必须在一个事务里执行（第 1 期的迁移框架就是这样；在 **L1** 处确认），中途失败时 `alerts` 原样保留。

`device_id` 变为可空后，第 1 期代码里凡是把 `alerts.device_id` 直接 `Scan` 进 `int64` 的地方，遇到 NULL 会报错。在本任务里一并找出来：

```bash
grep -rn 'device_id' hub/alert hub/store | grep -i 'alerts\|alert' 
```

对每一处读取 `alerts.device_id` 的查询，把 SQL 里的 `device_id`（或 `a.device_id`）改成 `COALESCE(device_id, 0)`（或 `COALESCE(a.device_id, 0)`），Go 侧仍用 `int64`，约定 **0 表示没有所属设备**（设备主键从 1 开始）。关联 `devices` 的查询若用的是 `JOIN devices`，改成 `LEFT JOIN devices`，设备名等列用 `COALESCE(d.name, '')`。写入侧不用改：第 1 期和本计划写入的告警都带设备；`device_id` 为 NULL 的告警由计划 2 的服务端探测写入。告警接口的 JSON 里，这类告警输出 `device_id: 0`、`device_name: ""`——两个字段照常输出，不省略（库里存 NULL，读取用 `COALESCE(device_id, 0)`），与计划 2 的约定一致。OpenAPI 里这两个字段的描述在 Task 10 Step 3 更新，`TestAlertListToleratesAlertWithoutDevice`（Task 10 Step 4）断言这个形状。

- [ ] **Step 5: 运行，确认通过**

Run: `go test ./hub/store/ -run 'TestMigration3' -v`
Expected: `--- PASS: TestMigration3KeepsDataAndAddsEscalationColumns`、`--- PASS: TestMigration3RebuildsAlerts`、`--- PASS: TestMigration3TrafficTables`、`ok`。

Run: `go test -tags nowebui ./hub/...`
Expected: 全部 `ok`（第 1 期和计划 1 的测试不受影响；这同时验证了上面对读取处的 `COALESCE` 修改没有破坏已有行为）。

- [ ] **Step 6: 写失败的指标名测试**

`proto/metrics/names_p2_03_test.go`：

```go
package metrics_test

import (
	"testing"

	"github.com/tsix2019/omniviewplus/proto/metrics"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

func TestTrafficMetricNames(t *testing.T) {
	want := map[string]string{
		metrics.TrafficUsed:     "traffic.used",
		metrics.TrafficQuotaPct: "traffic.quota_pct",
		metrics.TrafficDaysLeft: "traffic.days_left",
	}
	for got, w := range want {
		if got != w {
			t.Errorf("constant = %q, want %q", got, w)
		}
		if !validate.MetricName(got) {
			t.Errorf("%q is not a valid metric name", got)
		}
	}
}
```

Run: `go test ./proto/metrics/ -run TestTrafficMetricNames -v`
Expected: 编译失败，`undefined: metrics.TrafficUsed`。

（若 `proto/validate` 反过来依赖 `proto/metrics` 导致测试包循环导入，把测试里的 `validate.MetricName` 断言删掉，只保留字符串比较。）

- [ ] **Step 7: 追加指标名常量**

在 `proto/metrics/names.go` 末尾追加（常量名按 Task 0 Step 2 记下的风格；下面是默认风格）：

```go
// Derived by the hub traffic ledger (phase 2, v0.3). Label is always empty.
const (
	TrafficUsed     = "traffic.used"      // bytes used in the current billing cycle
	TrafficQuotaPct = "traffic.quota_pct" // percent of quota used; may exceed 100
	TrafficDaysLeft = "traffic.days_left" // days until the service expires; negative once expired
)
```

Run: `go test ./proto/metrics/ -run TestTrafficMetricNames -v`
Expected: `--- PASS: TestTrafficMetricNames`。

- [ ] **Step 8: 提交**

```bash
git add hub/store proto/metrics
git commit -m "feat(store): migration 3 escalation columns and traffic tables"
```

---

### Task 2: 流量表的存储方法

**Files:**
- Create: `hub/store/traffic.go`
- Test: `hub/store/traffic_test.go`

**Interfaces:**
- Consumes:
  - 表 `traffic_plans`、`traffic_usage`（Task 1）。
  - `(*Store).Reader() *sql.DB`、`(*Store).Write(ctx, func(tx *sql.Tx) error) error`、`store.ErrNotFound`、`(*Store).CreateDevice(ctx, name, group, tokenHash, fingerprint string) (int64, error)`。
- Produces（包 `store`）：

```go
type TrafficPlan struct {
	DeviceID   int64
	Iface      string  // "" = total of all non-excluded interfaces
	CycleKind  string  // monthly | days | manual
	CycleDay   int     // monthly: 1-31
	CycleDays  int     // days: cycle length
	AnchorAt   int64   // Unix ms; start reference for days / manual
	TZ         string  // IANA zone name
	QuotaBytes int64   // 0 = no quota
	Direction  string  // both | rx | tx | max
	ExpiresAt  *int64  // Unix ms; nil = no expiry
	Price      string
	UpdatedAt  int64
}

type TrafficUsage struct {
	DeviceID                 int64
	CycleStart               int64    // Unix ms
	RX, TX                   int64    // measured bytes in this cycle
	AdjRX, AdjTX             int64    // manual calibration offsets
	LastRXTotal, LastTXTotal *float64 // last counter values seen; nil = no baseline yet
}

func (s *Store) GetTrafficPlan(ctx context.Context, deviceID int64) (*TrafficPlan, error)        // ErrNotFound when absent
func (s *Store) ListTrafficPlans(ctx context.Context) ([]TrafficPlan, error)                     // ordered by device_id
func (s *Store) LatestTrafficUsage(ctx context.Context, deviceID int64) (*TrafficUsage, error)   // (nil, nil) when absent
// ListTrafficUsage returns cycles newest first; before <= 0 means no upper bound,
// otherwise only rows with cycle_start < before.
func (s *Store) ListTrafficUsage(ctx context.Context, deviceID, before int64, limit int) ([]TrafficUsage, error)

// Tx variants, for use inside (*Store).Write.
func GetTrafficPlanTx(ctx context.Context, tx *sql.Tx, deviceID int64) (*TrafficPlan, error)      // (nil, nil) when absent
func UpsertTrafficPlanTx(ctx context.Context, tx *sql.Tx, p *TrafficPlan) error
func DeleteTrafficPlanTx(ctx context.Context, tx *sql.Tx, deviceID int64) (bool, error)          // also deletes usage; false when no plan existed
func LatestTrafficUsageTx(ctx context.Context, tx *sql.Tx, deviceID int64) (*TrafficUsage, error) // (nil, nil) when absent
func SaveTrafficUsageTx(ctx context.Context, tx *sql.Tx, u *TrafficUsage) error                  // insert or replace by (device_id, cycle_start)
func ClearTrafficBaselineTx(ctx context.Context, tx *sql.Tx, deviceID int64) error               // sets last_*_total to NULL on every row of the device
```

- [ ] **Step 1: 写失败的测试**

`hub/store/traffic_test.go`：

```go
package store_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

func newTrafficStore(t *testing.T) (*store.Store, int64) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "ovp.db"), clock.NewFake(time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	dev, err := st.CreateDevice(ctx, "vps-1", "", "hash-1", "")
	if err != nil {
		t.Fatal(err)
	}
	return st, dev
}

func trafficF64(v float64) *float64 { return &v }
func trafficI64(v int64) *int64     { return &v }

func TestTrafficPlanRoundTrip(t *testing.T) {
	st, dev := newTrafficStore(t)
	ctx := context.Background()

	if _, err := st.GetTrafficPlan(ctx, dev); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing plan: err = %v, want ErrNotFound", err)
	}

	p := store.TrafficPlan{
		DeviceID: dev, Iface: "eth0", CycleKind: "monthly", CycleDay: 31, CycleDays: 30,
		AnchorAt: 1000, TZ: "Asia/Shanghai", QuotaBytes: 1 << 40, Direction: "max",
		ExpiresAt: trafficI64(9000), Price: "$5/mo", UpdatedAt: 2000,
	}
	if err := st.Write(ctx, func(tx *sql.Tx) error { return store.UpsertTrafficPlanTx(ctx, tx, &p) }); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetTrafficPlan(ctx, dev)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(*got, p) {
		t.Fatalf("got %+v, want %+v", *got, p)
	}

	// Upsert overwrites every column, including clearing expires_at.
	p.Iface, p.CycleKind, p.ExpiresAt, p.QuotaBytes, p.UpdatedAt = "", "manual", nil, 0, 3000
	if err := st.Write(ctx, func(tx *sql.Tx) error { return store.UpsertTrafficPlanTx(ctx, tx, &p) }); err != nil {
		t.Fatal(err)
	}
	got, err = st.GetTrafficPlan(ctx, dev)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(*got, p) {
		t.Fatalf("after upsert got %+v, want %+v", *got, p)
	}

	list, err := st.ListTrafficPlans(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || !reflect.DeepEqual(list[0], p) {
		t.Fatalf("list = %+v", list)
	}

	err = st.Write(ctx, func(tx *sql.Tx) error {
		inTx, err := store.GetTrafficPlanTx(ctx, tx, dev)
		if err != nil {
			return err
		}
		if inTx == nil || inTx.CycleKind != "manual" {
			t.Errorf("GetTrafficPlanTx = %+v", inTx)
		}
		missing, err := store.GetTrafficPlanTx(ctx, tx, dev+100)
		if err != nil {
			return err
		}
		if missing != nil {
			t.Errorf("GetTrafficPlanTx(missing) = %+v, want nil", missing)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTrafficUsageRoundTrip(t *testing.T) {
	st, dev := newTrafficStore(t)
	ctx := context.Background()

	if u, err := st.LatestTrafficUsage(ctx, dev); err != nil || u != nil {
		t.Fatalf("empty latest = (%+v, %v), want (nil, nil)", u, err)
	}

	rows := []store.TrafficUsage{
		{DeviceID: dev, CycleStart: 100, RX: 10, TX: 20, AdjRX: 1, AdjTX: -2, LastRXTotal: trafficF64(5), LastTXTotal: trafficF64(6)},
		{DeviceID: dev, CycleStart: 200, RX: 30, TX: 40},
		{DeviceID: dev, CycleStart: 300, RX: 50, TX: 60, LastRXTotal: trafficF64(7.5)},
	}
	err := st.Write(ctx, func(tx *sql.Tx) error {
		for i := range rows {
			if err := store.SaveTrafficUsageTx(ctx, tx, &rows[i]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	latest, err := st.LatestTrafficUsage(ctx, dev)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(*latest, rows[2]) {
		t.Fatalf("latest = %+v, want %+v", *latest, rows[2])
	}

	all, err := st.ListTrafficUsage(ctx, dev, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 || all[0].CycleStart != 300 || all[1].CycleStart != 200 || !reflect.DeepEqual(all[2], rows[0]) {
		t.Fatalf("list all = %+v", all)
	}
	page, err := st.ListTrafficUsage(ctx, dev, 300, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 1 || page[0].CycleStart != 200 {
		t.Fatalf("page = %+v", page)
	}

	// Saving an existing (device, cycle_start) replaces the row.
	rows[2].RX = 99
	err = st.Write(ctx, func(tx *sql.Tx) error {
		if err := store.SaveTrafficUsageTx(ctx, tx, &rows[2]); err != nil {
			return err
		}
		inTx, err := store.LatestTrafficUsageTx(ctx, tx, dev)
		if err != nil {
			return err
		}
		if inTx == nil || inTx.RX != 99 {
			t.Errorf("LatestTrafficUsageTx = %+v", inTx)
		}
		return store.ClearTrafficBaselineTx(ctx, tx, dev)
	})
	if err != nil {
		t.Fatal(err)
	}
	all, err = st.ListTrafficUsage(ctx, dev, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 {
		t.Fatalf("replace created a new row: %d rows", len(all))
	}
	for _, u := range all {
		if u.LastRXTotal != nil || u.LastTXTotal != nil {
			t.Fatalf("baseline not cleared: %+v", u)
		}
	}
}

func TestDeleteTrafficPlanRemovesUsage(t *testing.T) {
	st, dev := newTrafficStore(t)
	ctx := context.Background()
	p := store.TrafficPlan{DeviceID: dev, CycleKind: "manual", CycleDay: 1, CycleDays: 30, AnchorAt: 1, TZ: "UTC", Direction: "both", UpdatedAt: 1}
	u := store.TrafficUsage{DeviceID: dev, CycleStart: 1, RX: 5}
	var first, second bool
	err := st.Write(ctx, func(tx *sql.Tx) error {
		if err := store.UpsertTrafficPlanTx(ctx, tx, &p); err != nil {
			return err
		}
		if err := store.SaveTrafficUsageTx(ctx, tx, &u); err != nil {
			return err
		}
		var err error
		if first, err = store.DeleteTrafficPlanTx(ctx, tx, dev); err != nil {
			return err
		}
		second, err = store.DeleteTrafficPlanTx(ctx, tx, dev)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if !first || second {
		t.Fatalf("delete results = (%v, %v), want (true, false)", first, second)
	}
	if u, err := st.LatestTrafficUsage(ctx, dev); err != nil || u != nil {
		t.Fatalf("usage survived plan deletion: (%+v, %v)", u, err)
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./hub/store/ -run 'Traffic' -v`
Expected: 编译失败，`undefined: store.TrafficPlan`。

- [ ] **Step 3: 实现**

`hub/store/traffic.go`：

```go
package store

import (
	"context"
	"database/sql"
	"errors"
)

// TrafficPlan is one row of traffic_plans: the billing cycle and quota of a device.
type TrafficPlan struct {
	DeviceID   int64
	Iface      string // "" = total of all non-excluded interfaces
	CycleKind  string // monthly | days | manual
	CycleDay   int    // monthly: 1-31, clamped to the last day of short months
	CycleDays  int    // days: cycle length
	AnchorAt   int64  // Unix ms; start reference for days / manual
	TZ         string // IANA zone name
	QuotaBytes int64  // 0 = no quota
	Direction  string // both | rx | tx | max
	ExpiresAt  *int64 // Unix ms; nil = no expiry
	Price      string
	UpdatedAt  int64
}

// TrafficUsage is one row of traffic_usage: the bytes counted in one cycle.
type TrafficUsage struct {
	DeviceID                 int64
	CycleStart               int64
	RX, TX                   int64
	AdjRX, AdjTX             int64
	LastRXTotal, LastTXTotal *float64
}

const (
	trafficPlanCols  = `device_id, iface, cycle_kind, cycle_day, cycle_days, anchor_at, tz, quota_bytes, direction, expires_at, price, updated_at`
	trafficUsageCols = `device_id, cycle_start, rx, tx, adj_rx, adj_tx, last_rx_total, last_tx_total`
)

type trafficRow interface{ Scan(dest ...any) error }

// trafficQuerier is satisfied by both *sql.DB and *sql.Tx.
type trafficQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func scanTrafficPlan(r trafficRow) (*TrafficPlan, error) {
	var p TrafficPlan
	var expires sql.NullInt64
	if err := r.Scan(&p.DeviceID, &p.Iface, &p.CycleKind, &p.CycleDay, &p.CycleDays, &p.AnchorAt,
		&p.TZ, &p.QuotaBytes, &p.Direction, &expires, &p.Price, &p.UpdatedAt); err != nil {
		return nil, err
	}
	if expires.Valid {
		v := expires.Int64
		p.ExpiresAt = &v
	}
	return &p, nil
}

func scanTrafficUsage(r trafficRow) (*TrafficUsage, error) {
	var u TrafficUsage
	var lastRX, lastTX sql.NullFloat64
	if err := r.Scan(&u.DeviceID, &u.CycleStart, &u.RX, &u.TX, &u.AdjRX, &u.AdjTX, &lastRX, &lastTX); err != nil {
		return nil, err
	}
	if lastRX.Valid {
		v := lastRX.Float64
		u.LastRXTotal = &v
	}
	if lastTX.Valid {
		v := lastTX.Float64
		u.LastTXTotal = &v
	}
	return &u, nil
}

func getTrafficPlan(ctx context.Context, q trafficQuerier, deviceID int64) (*TrafficPlan, error) {
	p, err := scanTrafficPlan(q.QueryRowContext(ctx,
		`SELECT `+trafficPlanCols+` FROM traffic_plans WHERE device_id = ?`, deviceID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return p, err
}

func latestTrafficUsage(ctx context.Context, q trafficQuerier, deviceID int64) (*TrafficUsage, error) {
	u, err := scanTrafficUsage(q.QueryRowContext(ctx,
		`SELECT `+trafficUsageCols+` FROM traffic_usage WHERE device_id = ? ORDER BY cycle_start DESC LIMIT 1`, deviceID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return u, err
}

// GetTrafficPlan returns the plan of a device, or ErrNotFound.
func (s *Store) GetTrafficPlan(ctx context.Context, deviceID int64) (*TrafficPlan, error) {
	p, err := getTrafficPlan(ctx, s.Reader(), deviceID)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, ErrNotFound
	}
	return p, nil
}

// GetTrafficPlanTx returns (nil, nil) when the device has no plan.
func GetTrafficPlanTx(ctx context.Context, tx *sql.Tx, deviceID int64) (*TrafficPlan, error) {
	return getTrafficPlan(ctx, tx, deviceID)
}

// ListTrafficPlans returns every plan ordered by device id.
func (s *Store) ListTrafficPlans(ctx context.Context) ([]TrafficPlan, error) {
	rows, err := s.Reader().QueryContext(ctx, `SELECT `+trafficPlanCols+` FROM traffic_plans ORDER BY device_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TrafficPlan
	for rows.Next() {
		p, err := scanTrafficPlan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// UpsertTrafficPlanTx inserts the plan or overwrites every column of the existing one.
func UpsertTrafficPlanTx(ctx context.Context, tx *sql.Tx, p *TrafficPlan) error {
	var expires any
	if p.ExpiresAt != nil {
		expires = *p.ExpiresAt
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO traffic_plans (`+trafficPlanCols+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(device_id) DO UPDATE SET
		  iface = excluded.iface, cycle_kind = excluded.cycle_kind, cycle_day = excluded.cycle_day,
		  cycle_days = excluded.cycle_days, anchor_at = excluded.anchor_at, tz = excluded.tz,
		  quota_bytes = excluded.quota_bytes, direction = excluded.direction,
		  expires_at = excluded.expires_at, price = excluded.price, updated_at = excluded.updated_at`,
		p.DeviceID, p.Iface, p.CycleKind, p.CycleDay, p.CycleDays, p.AnchorAt, p.TZ,
		p.QuotaBytes, p.Direction, expires, p.Price, p.UpdatedAt)
	return err
}

// DeleteTrafficPlanTx removes the plan and all usage history of a device.
// It reports whether a plan existed.
func DeleteTrafficPlanTx(ctx context.Context, tx *sql.Tx, deviceID int64) (bool, error) {
	if _, err := tx.ExecContext(ctx, `DELETE FROM traffic_usage WHERE device_id = ?`, deviceID); err != nil {
		return false, err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM traffic_plans WHERE device_id = ?`, deviceID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// LatestTrafficUsage returns the newest cycle row, or (nil, nil) when there is none.
func (s *Store) LatestTrafficUsage(ctx context.Context, deviceID int64) (*TrafficUsage, error) {
	return latestTrafficUsage(ctx, s.Reader(), deviceID)
}

// LatestTrafficUsageTx is LatestTrafficUsage inside a write transaction.
func LatestTrafficUsageTx(ctx context.Context, tx *sql.Tx, deviceID int64) (*TrafficUsage, error) {
	return latestTrafficUsage(ctx, tx, deviceID)
}

// SaveTrafficUsageTx inserts the row or replaces the one with the same (device_id, cycle_start).
func SaveTrafficUsageTx(ctx context.Context, tx *sql.Tx, u *TrafficUsage) error {
	var lastRX, lastTX any
	if u.LastRXTotal != nil {
		lastRX = *u.LastRXTotal
	}
	if u.LastTXTotal != nil {
		lastTX = *u.LastTXTotal
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO traffic_usage (`+trafficUsageCols+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(device_id, cycle_start) DO UPDATE SET
		  rx = excluded.rx, tx = excluded.tx, adj_rx = excluded.adj_rx, adj_tx = excluded.adj_tx,
		  last_rx_total = excluded.last_rx_total, last_tx_total = excluded.last_tx_total`,
		u.DeviceID, u.CycleStart, u.RX, u.TX, u.AdjRX, u.AdjTX, lastRX, lastTX)
	return err
}

// ClearTrafficBaselineTx forgets the last seen counters, so the next report only sets a new baseline.
func ClearTrafficBaselineTx(ctx context.Context, tx *sql.Tx, deviceID int64) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE traffic_usage SET last_rx_total = NULL, last_tx_total = NULL WHERE device_id = ?`, deviceID)
	return err
}

// ListTrafficUsage returns cycles newest first. before <= 0 means no upper bound.
func (s *Store) ListTrafficUsage(ctx context.Context, deviceID, before int64, limit int) ([]TrafficUsage, error) {
	q := `SELECT ` + trafficUsageCols + ` FROM traffic_usage WHERE device_id = ?`
	args := []any{deviceID}
	if before > 0 {
		q += ` AND cycle_start < ?`
		args = append(args, before)
	}
	q += ` ORDER BY cycle_start DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.Reader().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TrafficUsage
	for rows.Next() {
		u, err := scanTrafficUsage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}
```

- [ ] **Step 4: 运行，确认通过**

Run: `go test ./hub/store/ -run 'Traffic' -v`
Expected: `--- PASS: TestTrafficPlanRoundTrip`、`--- PASS: TestTrafficUsageRoundTrip`、`--- PASS: TestDeleteTrafficPlanRemovesUsage`、`ok`。

- [ ] **Step 5: 提交**

```bash
git add hub/store/traffic.go hub/store/traffic_test.go
git commit -m "feat(store): traffic plan and usage access methods"
```

---

### Task 3: 周期计算（`hub/traffic/cycle.go`）

**Files:**
- Create: `hub/traffic/cycle.go`
- Test: `hub/traffic/cycle_test.go`

**Interfaces:**
- Consumes: `store.TrafficPlan`（Task 2；本任务只读它的 `CycleKind`、`CycleDay`、`CycleDays`、`AnchorAt`、`TZ` 字段）。
- Produces（包 `traffic`，路径 `github.com/tsix2019/omniviewplus/hub/traffic`）：

```go
// CycleStartMS returns the start (Unix ms) of the billing cycle that contains tMS.
func CycleStartMS(p *store.TrafficPlan, tMS int64) int64
// CycleEndMS returns the end (exclusive, Unix ms) of the cycle that contains tMS.
// ok is false for manual cycles, which have no scheduled end.
func CycleEndMS(p *store.TrafficPlan, tMS int64) (endMS int64, ok bool)
```

规则：

- `monthly`：在 `p.TZ` 时区里，周期从每月 `CycleDay` 日 00:00 开始；`CycleDay` 超过当月天数时取当月最后一天（31 日的套餐在 2 月从 28/29 日开始）。
- `days`：从 `AnchorAt` 起每 `CycleDays × 24 小时` 一个周期（按绝对时长计算，不受时区和夏令时影响）；`tMS` 早于 `AnchorAt` 时周期起点就是 `AnchorAt`；`CycleDays < 1` 按 30 处理。
- `manual`：起点恒为 `AnchorAt`，没有终点。
- 时区名无法加载时按 UTC 处理（接口层会在保存前校验，这里只是兜底）。包内空导入 `time/tzdata`，保证在没有系统时区库的环境（Windows、精简容器）也能加载。

- [ ] **Step 1: 写失败的测试**

`hub/traffic/cycle_test.go`：

```go
package traffic

import (
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

func mustMS(t *testing.T, s string) int64 {
	t.Helper()
	tm, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return tm.UnixMilli()
}

func fmtMS(ms int64) string { return time.UnixMilli(ms).UTC().Format(time.RFC3339) }

func TestCycleBounds(t *testing.T) {
	anchor := mustMS(t, "2027-01-01T00:00:00Z")
	monthly := func(day int, tz string) store.TrafficPlan {
		return store.TrafficPlan{CycleKind: "monthly", CycleDay: day, TZ: tz}
	}
	cases := []struct {
		name  string
		plan  store.TrafficPlan
		now   string
		start string
		end   string // "" = no scheduled end
	}{
		{"monthly day 1 utc", monthly(1, "UTC"), "2027-03-15T12:00:00Z", "2027-03-01T00:00:00Z", "2027-04-01T00:00:00Z"},
		{"monthly exactly on boundary", monthly(1, "UTC"), "2027-03-01T00:00:00Z", "2027-03-01T00:00:00Z", "2027-04-01T00:00:00Z"},
		{"monthly one ms before boundary", monthly(1, "UTC"), "2027-02-28T23:59:59.999Z", "2027-02-01T00:00:00Z", "2027-03-01T00:00:00Z"},
		{"day 31 before clamped february start", monthly(31, "UTC"), "2027-02-10T00:00:00Z", "2027-01-31T00:00:00Z", "2027-02-28T00:00:00Z"},
		{"day 31 on clamped february start", monthly(31, "UTC"), "2027-02-28T00:00:00Z", "2027-02-28T00:00:00Z", "2027-03-31T00:00:00Z"},
		{"day 31 leap year", monthly(31, "UTC"), "2028-02-29T10:00:00Z", "2028-02-29T00:00:00Z", "2028-03-31T00:00:00Z"},
		{"day 30 after clamped february", monthly(30, "UTC"), "2027-03-10T00:00:00Z", "2027-02-28T00:00:00Z", "2027-03-30T00:00:00Z"},
		{"year wrap backwards", monthly(15, "UTC"), "2027-01-05T00:00:00Z", "2026-12-15T00:00:00Z", "2027-01-15T00:00:00Z"},
		{"year wrap forwards", monthly(15, "UTC"), "2026-12-20T00:00:00Z", "2026-12-15T00:00:00Z", "2027-01-15T00:00:00Z"},
		{"shanghai after local midnight", monthly(1, "Asia/Shanghai"), "2027-02-28T16:30:00Z", "2027-02-28T16:00:00Z", "2027-03-31T16:00:00Z"},
		{"shanghai before local midnight", monthly(1, "Asia/Shanghai"), "2027-02-28T15:59:00Z", "2027-01-31T16:00:00Z", "2027-02-28T16:00:00Z"},
		{"new york across dst change", monthly(1, "America/New_York"), "2027-03-20T12:00:00Z", "2027-03-01T05:00:00Z", "2027-04-01T04:00:00Z"},
		{"unknown tz falls back to utc", monthly(1, "Mars/Olympus"), "2027-03-15T12:00:00Z", "2027-03-01T00:00:00Z", "2027-04-01T00:00:00Z"},
		{"cycle day 0 treated as 1", monthly(0, "UTC"), "2027-03-15T12:00:00Z", "2027-03-01T00:00:00Z", "2027-04-01T00:00:00Z"},
		{"days mid cycle", store.TrafficPlan{CycleKind: "days", CycleDays: 30, AnchorAt: anchor}, "2027-03-05T00:00:00Z", "2027-03-02T00:00:00Z", "2027-04-01T00:00:00Z"},
		{"days exactly on boundary", store.TrafficPlan{CycleKind: "days", CycleDays: 30, AnchorAt: anchor}, "2027-01-31T00:00:00Z", "2027-01-31T00:00:00Z", "2027-03-02T00:00:00Z"},
		{"days before anchor", store.TrafficPlan{CycleKind: "days", CycleDays: 30, AnchorAt: anchor}, "2026-12-25T00:00:00Z", "2027-01-01T00:00:00Z", "2027-01-31T00:00:00Z"},
		{"days zero length treated as 30", store.TrafficPlan{CycleKind: "days", CycleDays: 0, AnchorAt: anchor}, "2027-01-10T00:00:00Z", "2027-01-01T00:00:00Z", "2027-01-31T00:00:00Z"},
		{"manual", store.TrafficPlan{CycleKind: "manual", AnchorAt: anchor}, "2029-06-01T00:00:00Z", "2027-01-01T00:00:00Z", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			now := mustMS(t, c.now)
			if got := fmtMS(CycleStartMS(&c.plan, now)); got != c.start {
				t.Errorf("start = %s, want %s", got, c.start)
			}
			end, ok := CycleEndMS(&c.plan, now)
			if c.end == "" {
				if ok {
					t.Errorf("end = %s, want none", fmtMS(end))
				}
				return
			}
			if !ok || fmtMS(end) != c.end {
				t.Errorf("end = (%s, %v), want %s", fmtMS(end), ok, c.end)
			}
		})
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./hub/traffic/ -run TestCycleBounds -v`
Expected: 编译失败，`undefined: CycleStartMS`。

- [ ] **Step 3: 实现**

`hub/traffic/cycle.go`：

```go
// Package traffic implements the per-device traffic ledger: billing cycles,
// counter accumulation, calibration and the derived traffic.* metrics.
package traffic

import (
	"time"
	_ "time/tzdata" // the hub is a static binary and may run where no zoneinfo database exists

	"github.com/tsix2019/omniviewplus/hub/store"
)

const dayMS = int64(24 * time.Hour / time.Millisecond)

func location(tz string) *time.Location {
	if tz == "" {
		return time.UTC
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return time.UTC
	}
	return loc
}

// monthBoundary returns 00:00 on the given day of the month, clamping the day
// to the last day of short months. month may be 0 or 13; time.Date normalizes it.
func monthBoundary(year int, month time.Month, day int, loc *time.Location) time.Time {
	if day < 1 {
		day = 1
	}
	last := time.Date(year, month+1, 0, 0, 0, 0, 0, loc).Day()
	if day > last {
		day = last
	}
	return time.Date(year, month, day, 0, 0, 0, 0, loc)
}

func cycleSpanMS(p *store.TrafficPlan) int64 {
	if p.CycleDays < 1 {
		return 30 * dayMS
	}
	return int64(p.CycleDays) * dayMS
}

// CycleStartMS returns the start (Unix ms) of the billing cycle that contains tMS.
func CycleStartMS(p *store.TrafficPlan, tMS int64) int64 {
	switch p.CycleKind {
	case "monthly":
		loc := location(p.TZ)
		t := time.UnixMilli(tMS).In(loc)
		start := monthBoundary(t.Year(), t.Month(), p.CycleDay, loc)
		if t.Before(start) {
			start = monthBoundary(t.Year(), t.Month()-1, p.CycleDay, loc)
		}
		return start.UnixMilli()
	case "days":
		if tMS <= p.AnchorAt {
			return p.AnchorAt
		}
		span := cycleSpanMS(p)
		return p.AnchorAt + (tMS-p.AnchorAt)/span*span
	default: // manual
		return p.AnchorAt
	}
}

// CycleEndMS returns the end (exclusive, Unix ms) of the cycle that contains tMS.
// ok is false for manual cycles, which have no scheduled end.
func CycleEndMS(p *store.TrafficPlan, tMS int64) (endMS int64, ok bool) {
	switch p.CycleKind {
	case "monthly":
		loc := location(p.TZ)
		start := time.UnixMilli(CycleStartMS(p, tMS)).In(loc)
		return monthBoundary(start.Year(), start.Month()+1, p.CycleDay, loc).UnixMilli(), true
	case "days":
		return CycleStartMS(p, tMS) + cycleSpanMS(p), true
	default:
		return 0, false
	}
}
```

- [ ] **Step 4: 运行，确认通过**

Run: `go test ./hub/traffic/ -run TestCycleBounds -v`
Expected: 19 个子测试全部 `PASS`，`ok`。

- [ ] **Step 5: 提交**

```bash
git add hub/traffic/cycle.go hub/traffic/cycle_test.go
git commit -m "feat(traffic): billing cycle computation with timezone and month-end clamping"
```

---

### Task 4: 账本核心（`hub/traffic/ledger.go`）

**Files:**
- Create: `hub/traffic/ledger.go`
- Test: `hub/traffic/ledger_test.go`

**Interfaces:**
- Consumes:
  - `store.TrafficPlan`、`store.TrafficUsage`、`(*store.Store).GetTrafficPlan`（缺失时 `store.ErrNotFound`）、`ListTrafficPlans`、`LatestTrafficUsage`（缺失时 `(nil, nil)`）、`ListTrafficUsage(ctx, deviceID, before int64, limit int)`、`store.GetTrafficPlanTx`（缺失时 `(nil, nil)`）、`store.UpsertTrafficPlanTx`、`store.DeleteTrafficPlanTx(ctx, tx, deviceID) (bool, error)`、`store.LatestTrafficUsageTx`、`store.SaveTrafficUsageTx`、`store.ClearTrafficBaselineTx`（Task 2）。
  - `(*store.Store).Write(ctx, func(tx *sql.Tx) error) error`、`(*store.Store).CreateDevice(ctx, name, group, tokenHash, fingerprint string) (int64, error)`。
  - `CycleStartMS(p *store.TrafficPlan, tMS int64) int64`、`CycleEndMS(p *store.TrafficPlan, tMS int64) (int64, bool)`（Task 3）。
  - `clock.Clock`（`Now() time.Time`）、`clock.NewFake(start) *clock.Fake`、`(*clock.Fake).Advance(d)`。
  - `ovpv1.Sample`（`github.com/tsix2019/omniviewplus/proto/ovp/v1`，字段 `Metric string`、`Label string`、`Value float64`，访问器 `GetMetric()`、`GetLabel()`、`GetValue()`）。
- Produces（包 `traffic`）：

```go
var ErrNotResettable = errors.New("traffic: monthly cycles cannot be reset manually")

type Ledger struct{ /* ... */ }

func NewLedger(ctx context.Context, st *store.Store, clk clock.Clock) (*Ledger, error)
// Observe has the signature of ingest.Options.OnReport.
func (l *Ledger) Observe(deviceID int64, tsMS int64, samples []*ovpv1.Sample)
func (l *Ledger) SetPlan(ctx context.Context, p store.TrafficPlan) error
func (l *Ledger) DeletePlan(ctx context.Context, deviceID int64) (existed bool, err error)
func (l *Ledger) Calibrate(ctx context.Context, deviceID, usedBytes int64) error // store.ErrNotFound without a plan
func (l *Ledger) Reset(ctx context.Context, deviceID int64) error                // store.ErrNotFound, ErrNotResettable
func (l *Ledger) Status(ctx context.Context, deviceID int64) (*Status, error)    // store.ErrNotFound without a plan

type Status struct {
	Plan     store.TrafficPlan
	Usage    store.TrafficUsage // current cycle; zero counters when nothing was recorded yet
	CycleEnd *int64             // nil for manual cycles
	Used     int64              // merged by Plan.Direction
	QuotaPct *float64           // nil when QuotaBytes == 0
	DaysLeft *float64           // nil when ExpiresAt == nil
}

func Used(direction string, u *store.TrafficUsage) int64
func SplitCalibration(direction string, rx, tx, adjRX, adjTX, used int64) (newAdjRX, newAdjTX int64)

// unexported, used by Task 5 and Task 7 in the same package:
func buildStatus(p *store.TrafficPlan, latest *store.TrafficUsage, nowMS int64) *Status
func (l *Ledger) reloadLocked(ctx context.Context) error // caller holds l.mu
// fields: st *store.Store; clk clock.Clock; mu sync.RWMutex; plans map[int64]store.TrafficPlan
```

行为（规格 7.1 加上本文「规格澄清」第 3–6、13、14 条）：

- `Observe` 只处理有套餐的设备，只看标签等于 `plan.Iface` 的 `net.rx_total` / `net.tx_total`。
- 第一次看到某个计数器时只记基线，不计入用量。之后：新值 ≥ 旧值，增量 = 新值 − 旧值；新值 < 旧值（计数器重置），增量 = 新值。
- 当前周期 = `max(CycleStartMS(plan, 上报时间), 该设备已有的最新周期起点)`：迟到的旧报告不会让账本倒退。进入新周期时新建一行并继承 `last_*_total`，跨越边界的那一次增量记在新周期。
- 用量 = `max(rx + adj_rx, 0)`、`max(tx + adj_tx, 0)`，按 `direction` 合并：`both` 相加、`rx`、`tx`、`max` 取较大。
- 校准：输入一个数「本周期实际已用」，按方向换算成 `adj_rx`/`adj_tx`，使 `Used` 恰好等于输入值（见 `SplitCalibration`）。
- 重置：`manual` 和 `days` 把 `anchor_at` 设为当前时间并开始新周期（基线继承）；`monthly` 返回 `ErrNotResettable`。
- 修改套餐的 `iface` 时清空基线（旧网卡的计数与新网卡无关）。

- [ ] **Step 1: 写失败的测试**

`hub/traffic/ledger_test.go`：

```go
package traffic

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

var t0 = time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)

type ledgerEnv struct {
	l   *Ledger
	st  *store.Store
	clk *clock.Fake
	dev int64
}

func newLedgerEnv(t *testing.T) *ledgerEnv {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewFake(t0)
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	dev, err := st.CreateDevice(ctx, "vps-1", "", "hash-1", "")
	if err != nil {
		t.Fatal(err)
	}
	l, err := NewLedger(ctx, st, clk)
	if err != nil {
		t.Fatal(err)
	}
	return &ledgerEnv{l: l, st: st, clk: clk, dev: dev}
}

func (e *ledgerEnv) addDevice(t *testing.T, n int) int64 {
	t.Helper()
	id, err := e.st.CreateDevice(context.Background(), fmt.Sprintf("vps-%d", n), "", fmt.Sprintf("hash-%d", n), "")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (e *ledgerEnv) setPlan(t *testing.T, p store.TrafficPlan) {
	t.Helper()
	if p.DeviceID == 0 {
		p.DeviceID = e.dev
	}
	if p.Direction == "" {
		p.Direction = "both"
	}
	if p.TZ == "" {
		p.TZ = "UTC"
	}
	if p.CycleDay == 0 {
		p.CycleDay = 1
	}
	if p.CycleDays == 0 {
		p.CycleDays = 30
	}
	if err := e.l.SetPlan(context.Background(), p); err != nil {
		t.Fatal(err)
	}
}

// rows returns the device's usage rows, newest first.
func (e *ledgerEnv) rows(t *testing.T) []store.TrafficUsage {
	t.Helper()
	rows, err := e.st.ListTrafficUsage(context.Background(), e.dev, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func (e *ledgerEnv) status(t *testing.T) *Status {
	t.Helper()
	s, err := e.l.Status(context.Background(), e.dev)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func counters(label string, rx, tx float64) []*ovpv1.Sample {
	return []*ovpv1.Sample{
		{Metric: "cpu.usage", Label: "", Value: 12},
		{Metric: "net.rx_total", Label: label, Value: rx},
		{Metric: "net.tx_total", Label: label, Value: tx},
	}
}

func TestObserveCounterDeltas(t *testing.T) {
	e := newLedgerEnv(t)
	e.setPlan(t, store.TrafficPlan{CycleKind: "manual", AnchorAt: t0.UnixMilli()})
	steps := []struct {
		name           string
		rx, tx         float64
		wantRX, wantTX int64
	}{
		{"first report only sets the baseline", 1000, 500, 0, 0},
		{"normal growth", 1500, 700, 500, 200},
		{"no change", 1500, 700, 500, 200},
		{"agent restart: counters start again from zero", 100, 50, 600, 250},
		{"growth after restart", 400, 50, 900, 250},
		{"one counter resets to exactly zero", 0, 60, 900, 260},
	}
	ts := t0.UnixMilli()
	for _, s := range steps {
		ts += 30_000
		e.l.Observe(e.dev, ts, counters("", s.rx, s.tx))
		rows := e.rows(t)
		if len(rows) != 1 {
			t.Fatalf("%s: %d rows, want 1", s.name, len(rows))
		}
		if rows[0].RX != s.wantRX || rows[0].TX != s.wantTX {
			t.Fatalf("%s: rx/tx = %d/%d, want %d/%d", s.name, rows[0].RX, rows[0].TX, s.wantRX, s.wantTX)
		}
	}
}

func TestObserveFiltersByInterfaceAndPlan(t *testing.T) {
	e := newLedgerEnv(t)
	other := e.addDevice(t, 2)

	// A device without a plan is ignored entirely.
	e.l.Observe(other, t0.UnixMilli(), counters("", 1, 1))
	if rows, _ := e.st.ListTrafficUsage(context.Background(), other, 0, 10); len(rows) != 0 {
		t.Fatalf("device without plan got %d usage rows", len(rows))
	}

	e.setPlan(t, store.TrafficPlan{CycleKind: "manual", AnchorAt: t0.UnixMilli(), Iface: "eth0"})
	mixed := func(total, eth0 float64) []*ovpv1.Sample {
		return append(counters("", total, total), counters("eth0", eth0, eth0)...)
	}
	e.l.Observe(e.dev, t0.UnixMilli()+1000, mixed(90000, 1000))
	e.l.Observe(e.dev, t0.UnixMilli()+2000, mixed(99000, 1300))
	rows := e.rows(t)
	if len(rows) != 1 || rows[0].RX != 300 || rows[0].TX != 300 {
		t.Fatalf("rows = %+v, want one row with 300/300", rows)
	}

	// A report without the plan's interface changes nothing.
	e.l.Observe(e.dev, t0.UnixMilli()+3000, counters("wlan0", 5, 5))
	if rows := e.rows(t); rows[0].RX != 300 {
		t.Fatalf("foreign interface changed usage: %+v", rows[0])
	}

	// Only one direction present: the other baseline is untouched.
	e.l.Observe(e.dev, t0.UnixMilli()+4000, []*ovpv1.Sample{{Metric: "net.rx_total", Label: "eth0", Value: 1400}})
	rows = e.rows(t)
	if rows[0].RX != 400 || rows[0].TX != 300 || *rows[0].LastTXTotal != 1300 {
		t.Fatalf("single-direction report: %+v", rows[0])
	}
}

func TestCycleRollover(t *testing.T) {
	anchor := mustMS(t, "2027-01-01T00:00:00Z")
	cases := []struct {
		name          string
		plan          store.TrafficPlan
		before, after string // report times on each side of the boundary
		oldStart      string
		newStart      string
	}{
		{"utc month", store.TrafficPlan{CycleKind: "monthly", CycleDay: 1, TZ: "UTC"},
			"2027-02-28T23:59:30Z", "2027-03-01T00:00:30Z", "2027-02-01T00:00:00Z", "2027-03-01T00:00:00Z"},
		{"timezone: shanghai month starts at 16:00Z", store.TrafficPlan{CycleKind: "monthly", CycleDay: 1, TZ: "Asia/Shanghai"},
			"2027-02-28T15:59:30Z", "2027-02-28T16:00:30Z", "2027-01-31T16:00:00Z", "2027-02-28T16:00:00Z"},
		{"month end: day 31 clamps to feb 28", store.TrafficPlan{CycleKind: "monthly", CycleDay: 31, TZ: "UTC"},
			"2027-02-27T23:59:30Z", "2027-02-28T00:00:30Z", "2027-01-31T00:00:00Z", "2027-02-28T00:00:00Z"},
		{"fixed days", store.TrafficPlan{CycleKind: "days", CycleDays: 30, AnchorAt: anchor},
			"2027-01-30T23:59:30Z", "2027-01-31T00:00:30Z", "2027-01-01T00:00:00Z", "2027-01-31T00:00:00Z"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newLedgerEnv(t)
			e.setPlan(t, c.plan)
			before, after := mustMS(t, c.before), mustMS(t, c.after)

			e.l.Observe(e.dev, before, counters("", 1000, 1000))
			e.l.Observe(e.dev, before+10_000, counters("", 1400, 1100))
			e.l.Observe(e.dev, after, counters("", 2000, 1300))

			rows := e.rows(t)
			if len(rows) != 2 {
				t.Fatalf("%d rows, want 2", len(rows))
			}
			cur, old := rows[0], rows[1]
			if fmtMS(old.CycleStart) != c.oldStart || fmtMS(cur.CycleStart) != c.newStart {
				t.Fatalf("cycle starts = %s, %s; want %s, %s", fmtMS(old.CycleStart), fmtMS(cur.CycleStart), c.oldStart, c.newStart)
			}
			if old.RX != 400 || old.TX != 100 {
				t.Errorf("old cycle = %d/%d, want 400/100", old.RX, old.TX)
			}
			if cur.RX != 600 || cur.TX != 200 {
				t.Errorf("new cycle = %d/%d, want 600/200 (baseline inherited)", cur.RX, cur.TX)
			}

			// A late report stamped inside the old cycle is counted in the newest one.
			e.l.Observe(e.dev, before+20_000, counters("", 2100, 1300))
			rows = e.rows(t)
			if len(rows) != 2 || rows[0].RX != 700 || rows[1].RX != 400 {
				t.Errorf("late report: rows = %+v", rows)
			}
		})
	}
}

func TestUsed(t *testing.T) {
	u := &store.TrafficUsage{RX: 300, TX: 100, AdjRX: 50, AdjTX: -500}
	cases := map[string]int64{"both": 350, "rx": 350, "tx": 0, "max": 350, "": 350}
	for dir, want := range cases {
		if got := Used(dir, u); got != want {
			t.Errorf("Used(%q) = %d, want %d", dir, got, want)
		}
	}
}

func TestSplitCalibration(t *testing.T) {
	cases := []struct {
		name                    string
		direction               string
		rx, tx, adjRX, adjTX    int64
		used                    int64
		wantAdjRX, wantAdjTX    int64
	}{
		{"both splits proportionally", "both", 300, 100, 0, 0, 800, 300, 100},
		{"both replaces earlier adjustment", "both", 300, 100, 7, 9, 400, 0, 0},
		{"both with nothing measured splits in half", "both", 0, 0, 0, 0, 101, 50, 51},
		{"both calibrated down to zero", "both", 300, 100, 0, 0, 0, -300, -100},
		{"rx only touches rx", "rx", 300, 100, 0, 9, 1000, 700, 9},
		{"tx only touches tx", "tx", 300, 100, 7, 0, 50, 7, -50},
		{"max scales both directions", "max", 300, 100, 0, 0, 600, 300, 100},
		{"max with nothing measured", "max", 0, 0, 0, 0, 10, 10, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			gotRX, gotTX := SplitCalibration(c.direction, c.rx, c.tx, c.adjRX, c.adjTX, c.used)
			if gotRX != c.wantAdjRX || gotTX != c.wantAdjTX {
				t.Fatalf("adj = %d/%d, want %d/%d", gotRX, gotTX, c.wantAdjRX, c.wantAdjTX)
			}
			u := &store.TrafficUsage{RX: c.rx, TX: c.tx, AdjRX: gotRX, AdjTX: gotTX}
			if got := Used(c.direction, u); got != c.used {
				t.Fatalf("Used after calibration = %d, want %d", got, c.used)
			}
		})
	}
}

func TestCalibrate(t *testing.T) {
	ctx := context.Background()
	e := newLedgerEnv(t)

	if err := e.l.Calibrate(ctx, e.dev, 1); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("calibrate without plan: err = %v, want ErrNotFound", err)
	}

	e.setPlan(t, store.TrafficPlan{CycleKind: "manual", AnchorAt: t0.UnixMilli(), QuotaBytes: 1600})

	// Calibrating before any report creates the cycle row.
	if err := e.l.Calibrate(ctx, e.dev, 40); err != nil {
		t.Fatal(err)
	}
	if got := e.status(t).Used; got != 40 {
		t.Fatalf("used = %d, want 40", got)
	}

	e.l.Observe(e.dev, t0.UnixMilli()+1000, counters("", 1000, 1000))
	e.l.Observe(e.dev, t0.UnixMilli()+2000, counters("", 1300, 1100))
	if err := e.l.Calibrate(ctx, e.dev, 800); err != nil {
		t.Fatal(err)
	}
	s := e.status(t)
	if s.Used != 800 || *s.QuotaPct != 50 {
		t.Fatalf("after calibrate: used = %d, pct = %v; want 800, 50", s.Used, *s.QuotaPct)
	}

	// Later traffic keeps counting on top of the calibrated value.
	e.l.Observe(e.dev, t0.UnixMilli()+3000, counters("", 1400, 1100))
	if got := e.status(t).Used; got != 900 {
		t.Fatalf("used after more traffic = %d, want 900", got)
	}
}

func TestReset(t *testing.T) {
	ctx := context.Background()

	t.Run("without plan", func(t *testing.T) {
		e := newLedgerEnv(t)
		if err := e.l.Reset(ctx, e.dev); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
	})

	t.Run("monthly is rejected", func(t *testing.T) {
		e := newLedgerEnv(t)
		e.setPlan(t, store.TrafficPlan{CycleKind: "monthly"})
		if err := e.l.Reset(ctx, e.dev); !errors.Is(err, ErrNotResettable) {
			t.Fatalf("err = %v, want ErrNotResettable", err)
		}
	})

	for _, kind := range []string{"manual", "days"} {
		t.Run(kind+" starts a new cycle now", func(t *testing.T) {
			e := newLedgerEnv(t)
			e.setPlan(t, store.TrafficPlan{CycleKind: kind, AnchorAt: t0.UnixMilli()})
			e.l.Observe(e.dev, t0.UnixMilli()+1000, counters("", 1000, 1000))
			e.l.Observe(e.dev, t0.UnixMilli()+2000, counters("", 1500, 1000))

			e.clk.Advance(time.Hour)
			now := e.clk.Now().UnixMilli()
			if err := e.l.Reset(ctx, e.dev); err != nil {
				t.Fatal(err)
			}

			s := e.status(t)
			if s.Plan.AnchorAt != now || s.Usage.CycleStart != now || s.Used != 0 {
				t.Fatalf("after reset: anchor = %d, cycle = %d, used = %d; want %d, %d, 0", s.Plan.AnchorAt, s.Usage.CycleStart, s.Used, now, now)
			}
			rows := e.rows(t)
			if len(rows) != 2 || rows[1].RX != 500 || rows[0].LastRXTotal == nil || *rows[0].LastRXTotal != 1500 {
				t.Fatalf("rows after reset = %+v", rows)
			}

			// The first report after the reset counts only the bytes since the last report.
			e.l.Observe(e.dev, now+1000, counters("", 1800, 1000))
			rows = e.rows(t)
			if rows[0].RX != 300 || rows[1].RX != 500 {
				t.Fatalf("after reset + traffic: rows = %+v", rows)
			}
		})
	}
}

func TestSetPlanInterfaceChangeClearsBaseline(t *testing.T) {
	e := newLedgerEnv(t)
	e.setPlan(t, store.TrafficPlan{CycleKind: "manual", AnchorAt: t0.UnixMilli()})
	e.l.Observe(e.dev, t0.UnixMilli()+1000, append(counters("", 1000, 1000), counters("eth0", 5000, 5000)...))

	e.setPlan(t, store.TrafficPlan{CycleKind: "manual", AnchorAt: t0.UnixMilli(), Iface: "eth0"})
	e.l.Observe(e.dev, t0.UnixMilli()+2000, counters("eth0", 5200, 5000))
	if rows := e.rows(t); rows[0].RX != 0 {
		t.Fatalf("first report on the new interface was counted: %+v", rows[0])
	}
	e.l.Observe(e.dev, t0.UnixMilli()+3000, counters("eth0", 5800, 5000))
	if rows := e.rows(t); rows[0].RX != 600 {
		t.Fatalf("rx = %d, want 600", rows[0].RX)
	}

	// Saving the plan again without changing the interface keeps the baseline.
	e.setPlan(t, store.TrafficPlan{CycleKind: "manual", AnchorAt: t0.UnixMilli(), Iface: "eth0", QuotaBytes: 5})
	e.l.Observe(e.dev, t0.UnixMilli()+4000, counters("eth0", 5900, 5000))
	if rows := e.rows(t); rows[0].RX != 700 {
		t.Fatalf("rx = %d, want 700", rows[0].RX)
	}
}

func TestStatus(t *testing.T) {
	ctx := context.Background()
	e := newLedgerEnv(t)

	if _, err := e.l.Status(ctx, e.dev); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("status without plan: err = %v, want ErrNotFound", err)
	}

	expires := t0.Add(10 * 24 * time.Hour).UnixMilli()
	e.setPlan(t, store.TrafficPlan{CycleKind: "monthly", CycleDay: 1, QuotaBytes: 1000, ExpiresAt: &expires})

	// Nothing recorded yet: a zero row for the cycle that contains "now".
	s := e.status(t)
	if s.Usage.CycleStart != t0.UnixMilli() || s.Used != 0 || *s.QuotaPct != 0 || *s.DaysLeft != 10 {
		t.Fatalf("empty status = %+v", s)
	}
	if s.CycleEnd == nil || fmtMS(*s.CycleEnd) != "2027-04-01T00:00:00Z" {
		t.Fatalf("cycle end = %v", s.CycleEnd)
	}

	// Usage recorded in February must not be shown as the March cycle.
	feb := mustMS(t, "2027-02-10T00:00:00Z")
	e.l.Observe(e.dev, feb, counters("", 0, 0))
	e.l.Observe(e.dev, feb+1000, counters("", 250, 0))
	s = e.status(t)
	if s.Usage.CycleStart != t0.UnixMilli() || s.Used != 0 {
		t.Fatalf("stale cycle leaked into status: %+v", s.Usage)
	}

	e.l.Observe(e.dev, t0.UnixMilli()+1000, counters("", 500, 0))
	s = e.status(t)
	if s.Used != 250 || *s.QuotaPct != 25 {
		t.Fatalf("used = %d, pct = %v; want 250, 25", s.Used, *s.QuotaPct)
	}

	// No quota and no expiry: the optional values are absent.
	e.setPlan(t, store.TrafficPlan{CycleKind: "manual", AnchorAt: t0.UnixMilli()})
	s = e.status(t)
	if s.QuotaPct != nil || s.DaysLeft != nil || s.CycleEnd != nil {
		t.Fatalf("optional values present: %+v", s)
	}
}

func TestDeletePlanAndReload(t *testing.T) {
	ctx := context.Background()
	e := newLedgerEnv(t)
	e.setPlan(t, store.TrafficPlan{CycleKind: "manual", AnchorAt: t0.UnixMilli()})

	// A second ledger on the same store picks up existing plans.
	l2, err := NewLedger(ctx, e.st, e.clk)
	if err != nil {
		t.Fatal(err)
	}
	l2.Observe(e.dev, t0.UnixMilli()+1000, counters("", 10, 10))
	if len(e.rows(t)) != 1 {
		t.Fatal("reloaded ledger ignored the existing plan")
	}

	existed, err := e.l.DeletePlan(ctx, e.dev)
	if err != nil || !existed {
		t.Fatalf("delete = (%v, %v), want (true, nil)", existed, err)
	}
	existed, err = e.l.DeletePlan(ctx, e.dev)
	if err != nil || existed {
		t.Fatalf("second delete = (%v, %v), want (false, nil)", existed, err)
	}
	if len(e.rows(t)) != 0 {
		t.Fatal("usage survived plan deletion")
	}
	// l2 still has the plan cached, but the transaction re-checks the database.
	l2.Observe(e.dev, t0.UnixMilli()+2000, counters("", 20, 20))
	if len(e.rows(t)) != 0 {
		t.Fatal("observation recorded for a deleted plan")
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./hub/traffic/ -v`
Expected: 编译失败，`undefined: Ledger`、`undefined: NewLedger` 等。

- [ ] **Step 3: 实现**

`hub/traffic/ledger.go`：

```go
package traffic

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"math"
	"sync"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

const (
	metricRXTotal = "net.rx_total"
	metricTXTotal = "net.tx_total"
)

// ErrNotResettable is returned by Reset for monthly plans, whose cycles follow the calendar.
var ErrNotResettable = errors.New("traffic: monthly cycles cannot be reset manually")

// Ledger accumulates per-device traffic into billing cycles.
type Ledger struct {
	st  *store.Store
	clk clock.Clock

	// mu serializes plan mutations and cache reloads. Observe only takes the
	// read lock for a cheap "does this device have a plan" check; the write
	// transaction re-reads the plan, so a stale cache can never corrupt data.
	mu    sync.RWMutex
	plans map[int64]store.TrafficPlan
}

// NewLedger loads all existing plans.
func NewLedger(ctx context.Context, st *store.Store, clk clock.Clock) (*Ledger, error) {
	l := &Ledger{st: st, clk: clk, plans: map[int64]store.TrafficPlan{}}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.reloadLocked(ctx); err != nil {
		return nil, err
	}
	return l, nil
}

// reloadLocked replaces the plan cache with the database content. The caller holds l.mu.
func (l *Ledger) reloadLocked(ctx context.Context) error {
	list, err := l.st.ListTrafficPlans(ctx)
	if err != nil {
		return err
	}
	m := make(map[int64]store.TrafficPlan, len(list))
	for _, p := range list {
		m[p.DeviceID] = p
	}
	l.plans = m
	return nil
}

func (l *Ledger) hasPlan(deviceID int64) bool {
	l.mu.RLock()
	_, ok := l.plans[deviceID]
	l.mu.RUnlock()
	return ok
}

func hasCounters(samples []*ovpv1.Sample) bool {
	for _, s := range samples {
		if m := s.GetMetric(); m == metricRXTotal || m == metricTXTotal {
			return true
		}
	}
	return false
}

func pickCounters(samples []*ovpv1.Sample, iface string) (rx, tx *float64) {
	for _, s := range samples {
		if s.GetLabel() != iface {
			continue
		}
		switch s.GetMetric() {
		case metricRXTotal:
			v := s.GetValue()
			rx = &v
		case metricTXTotal:
			v := s.GetValue()
			tx = &v
		}
	}
	return rx, tx
}

// applyCounter adds the growth of one cumulative counter to acc and remembers the new value.
// The first value only sets the baseline; a value below the previous one means the
// counter restarted from zero, so the value itself is the growth.
func applyCounter(acc *int64, last **float64, cur *float64) {
	if cur == nil || *cur < 0 {
		return
	}
	v := *cur
	if *last != nil {
		if prev := **last; v >= prev {
			*acc += int64(math.Round(v - prev))
		} else {
			*acc += int64(math.Round(v))
		}
	}
	*last = &v
}

// currentUsageTx returns the usage row a report stamped tsMS belongs to. The row is
// not saved. A cycle never moves backwards: reports older than the newest cycle are
// counted in the newest cycle.
func currentUsageTx(ctx context.Context, tx *sql.Tx, p *store.TrafficPlan, tsMS int64) (*store.TrafficUsage, error) {
	latest, err := store.LatestTrafficUsageTx(ctx, tx, p.DeviceID)
	if err != nil {
		return nil, err
	}
	start := CycleStartMS(p, tsMS)
	if latest == nil {
		return &store.TrafficUsage{DeviceID: p.DeviceID, CycleStart: start}, nil
	}
	if latest.CycleStart >= start {
		return latest, nil
	}
	return &store.TrafficUsage{
		DeviceID: p.DeviceID, CycleStart: start,
		LastRXTotal: latest.LastRXTotal, LastTXTotal: latest.LastTXTotal,
	}, nil
}

// Observe feeds one agent report into the ledger. It has the signature of
// ingest.Options.OnReport; tsMS is the hub-side storage time of the report.
func (l *Ledger) Observe(deviceID int64, tsMS int64, samples []*ovpv1.Sample) {
	if !l.hasPlan(deviceID) || !hasCounters(samples) {
		return
	}
	ctx := context.Background()
	err := l.st.Write(ctx, func(tx *sql.Tx) error {
		p, err := store.GetTrafficPlanTx(ctx, tx, deviceID)
		if err != nil || p == nil {
			return err
		}
		rx, txv := pickCounters(samples, p.Iface)
		if rx == nil && txv == nil {
			return nil
		}
		u, err := currentUsageTx(ctx, tx, p, tsMS)
		if err != nil {
			return err
		}
		applyCounter(&u.RX, &u.LastRXTotal, rx)
		applyCounter(&u.TX, &u.LastTXTotal, txv)
		return store.SaveTrafficUsageTx(ctx, tx, u)
	})
	if err != nil {
		slog.Warn("traffic: record usage failed", "device_id", deviceID, "err", err)
	}
}

// SetPlan creates or replaces the plan of a device. Changing the interface drops
// the counter baseline, because the old interface's counters are unrelated.
func (l *Ledger) SetPlan(ctx context.Context, p store.TrafficPlan) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	err := l.st.Write(ctx, func(tx *sql.Tx) error {
		old, err := store.GetTrafficPlanTx(ctx, tx, p.DeviceID)
		if err != nil {
			return err
		}
		if err := store.UpsertTrafficPlanTx(ctx, tx, &p); err != nil {
			return err
		}
		if old != nil && old.Iface != p.Iface {
			return store.ClearTrafficBaselineTx(ctx, tx, p.DeviceID)
		}
		return nil
	})
	if err != nil {
		return err
	}
	l.plans[p.DeviceID] = p
	return nil
}

// DeletePlan removes the plan and its usage history.
func (l *Ledger) DeletePlan(ctx context.Context, deviceID int64) (existed bool, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	err = l.st.Write(ctx, func(tx *sql.Tx) error {
		var err error
		existed, err = store.DeleteTrafficPlanTx(ctx, tx, deviceID)
		return err
	})
	if err != nil {
		return false, err
	}
	delete(l.plans, deviceID)
	return existed, nil
}

// Calibrate sets the adjustment so that the current cycle's merged usage equals usedBytes.
func (l *Ledger) Calibrate(ctx context.Context, deviceID, usedBytes int64) error {
	now := l.clk.Now().UnixMilli()
	return l.st.Write(ctx, func(tx *sql.Tx) error {
		p, err := store.GetTrafficPlanTx(ctx, tx, deviceID)
		if err != nil {
			return err
		}
		if p == nil {
			return store.ErrNotFound
		}
		u, err := currentUsageTx(ctx, tx, p, now)
		if err != nil {
			return err
		}
		u.AdjRX, u.AdjTX = SplitCalibration(p.Direction, u.RX, u.TX, u.AdjRX, u.AdjTX, usedBytes)
		return store.SaveTrafficUsageTx(ctx, tx, u)
	})
}

// Reset starts a new cycle now. Only manual and fixed-days plans can be reset.
func (l *Ledger) Reset(ctx context.Context, deviceID int64) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clk.Now().UnixMilli()
	var updated store.TrafficPlan
	err := l.st.Write(ctx, func(tx *sql.Tx) error {
		p, err := store.GetTrafficPlanTx(ctx, tx, deviceID)
		if err != nil {
			return err
		}
		if p == nil {
			return store.ErrNotFound
		}
		if p.CycleKind == "monthly" {
			return ErrNotResettable
		}
		p.AnchorAt, p.UpdatedAt = now, now
		if err := store.UpsertTrafficPlanTx(ctx, tx, p); err != nil {
			return err
		}
		u, err := currentUsageTx(ctx, tx, p, now)
		if err != nil {
			return err
		}
		updated = *p
		return store.SaveTrafficUsageTx(ctx, tx, u)
	})
	if err != nil {
		return err
	}
	l.plans[deviceID] = updated
	return nil
}

// Status is the plan of a device together with its current-cycle usage.
type Status struct {
	Plan     store.TrafficPlan
	Usage    store.TrafficUsage // current cycle; zero counters when nothing was recorded yet
	CycleEnd *int64             // nil for manual cycles
	Used     int64              // merged by Plan.Direction
	QuotaPct *float64           // nil when QuotaBytes == 0
	DaysLeft *float64           // nil when ExpiresAt == nil
}

// Status returns store.ErrNotFound when the device has no plan.
func (l *Ledger) Status(ctx context.Context, deviceID int64) (*Status, error) {
	p, err := l.st.GetTrafficPlan(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	latest, err := l.st.LatestTrafficUsage(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	return buildStatus(p, latest, l.clk.Now().UnixMilli()), nil
}

func buildStatus(p *store.TrafficPlan, latest *store.TrafficUsage, nowMS int64) *Status {
	start := CycleStartMS(p, nowMS)
	u := store.TrafficUsage{DeviceID: p.DeviceID, CycleStart: start}
	if latest != nil && latest.CycleStart >= start {
		u = *latest
	}
	s := &Status{Plan: *p, Usage: u, Used: Used(p.Direction, &u)}
	if end, ok := CycleEndMS(p, nowMS); ok {
		s.CycleEnd = &end
	}
	if p.QuotaBytes > 0 {
		pct := float64(s.Used) / float64(p.QuotaBytes) * 100
		s.QuotaPct = &pct
	}
	if p.ExpiresAt != nil {
		days := float64(*p.ExpiresAt-nowMS) / float64(dayMS)
		s.DaysLeft = &days
	}
	return s
}

// Used merges both directions of a usage row according to the plan's direction.
func Used(direction string, u *store.TrafficUsage) int64 {
	rx := max(u.RX+u.AdjRX, 0)
	tx := max(u.TX+u.AdjTX, 0)
	switch direction {
	case "rx":
		return rx
	case "tx":
		return tx
	case "max":
		return max(rx, tx)
	default: // both
		return rx + tx
	}
}

// SplitCalibration converts "the provider says `used` bytes were consumed in this
// cycle" into per-direction adjustments, such that Used() returns exactly `used`:
//   - rx / tx: only that direction is adjusted, the other adjustment is kept;
//   - both: the total is split in the measured rx:tx ratio (half and half when nothing was measured);
//   - max: both directions are scaled by the same factor so the larger one equals `used`.
func SplitCalibration(direction string, rx, tx, adjRX, adjTX, used int64) (newAdjRX, newAdjTX int64) {
	switch direction {
	case "rx":
		return used - rx, adjTX
	case "tx":
		return adjRX, used - tx
	case "max":
		m := max(rx, tx)
		if m == 0 {
			return used, 0
		}
		scale := float64(used) / float64(m)
		return int64(math.Round(float64(rx)*scale)) - rx, int64(math.Round(float64(tx)*scale)) - tx
	default: // both
		sum := rx + tx
		if sum == 0 {
			half := used / 2
			return half, used - half
		}
		newRX := int64(math.Round(float64(rx) * float64(used) / float64(sum)))
		return newRX - rx, (used - newRX) - tx
	}
}
```

- [ ] **Step 4: 运行，确认通过**

Run: `go test ./hub/traffic/ -v`
Expected: `TestCycleBounds`、`TestObserveCounterDeltas`、`TestObserveFiltersByInterfaceAndPlan`、`TestCycleRollover`（4 个子测试）、`TestUsed`、`TestSplitCalibration`（8 个子测试）、`TestCalibrate`、`TestReset`（4 个子测试）、`TestSetPlanInterfaceChangeClearsBaseline`、`TestStatus`、`TestDeletePlanAndReload` 全部 `PASS`。

Run: `go vet ./hub/traffic/`
Expected: 无输出。

- [ ] **Step 5: 提交**

```bash
git add hub/traffic/ledger.go hub/traffic/ledger_test.go
git commit -m "feat(traffic): ledger with counter reset handling, rollover, calibration and reset"
```

---

### Task 5: 派生指标与服务端装配

**Files:**
- Create: `hub/traffic/derive.go`
- Test: `hub/traffic/derive_test.go`
- Modify: `hub/cmd/ovp-hub/serve.go`（`(*app).serve` 的 `// wire:alert` 段，见 Task 0 的 **L2**）

**Interfaces:**
- Consumes:
  - `Ledger` 的字段 `st *store.Store`、`clk clock.Clock`、`mu sync.RWMutex`、`plans map[int64]store.TrafficPlan`，方法 `reloadLocked(ctx) error`（调用方持有 `l.mu`），函数 `buildStatus(p *store.TrafficPlan, latest *store.TrafficUsage, nowMS int64) *Status`，`(*Ledger).Observe(deviceID int64, tsMS int64, samples []*ovpv1.Sample)`（Task 4）。
  - `Status{Used int64; QuotaPct *float64; DaysLeft *float64}`（Task 4）。
  - `(*store.Store).LatestTrafficUsage(ctx, deviceID) (*store.TrafficUsage, error)`（Task 2）。
  - `store.SamplePoint{DeviceID int64; Metric, Label string; TS int64; Value float64}`、`(*store.Store).AppendSamples(points []store.SamplePoint)`、`(*store.Store).Flush(ctx) error`、`(*store.Store).LatestValue(deviceID int64, metric, label string) (store.Latest, bool)`（`store.Latest` 有字段 `TS int64`、`Value float64`）。
  - `metrics.TrafficUsed`、`metrics.TrafficQuotaPct`、`metrics.TrafficDaysLeft`（Task 1）。
  - `clock.Clock.NewTicker(d time.Duration) clock.Ticker`，`clock.Ticker` 有 `C() <-chan time.Time` 和 `Stop()`。
  - `ingest.Options.OnReport func(deviceID int64, tsMS int64, samples []*ovpv1.Sample)`。
  - 第 1 期规格 19.2 的装配成员（`hub/cmd/ovp-hub/serve.go`）：`a.st *store.Store`、`a.clk clock.Clock`、`a.cfg *config.Config`（字段 `ReportInterval time.Duration`）、`a.reportSinks []func(deviceID int64, tsMS int64, samples []*ovpv1.Sample)`、`a.background(fn func(ctx context.Context))`、标记 `// wire:alert`（段内有计划 5 的 `a.background(engine.Run)`）。
- Produces（包 `traffic`）：

```go
// DeriveInterval returns how often derived metrics are written: once a minute,
// or once per report interval when that is shorter.
func DeriveInterval(report time.Duration) time.Duration
// WriteDerived writes traffic.used / traffic.quota_pct / traffic.days_left once
// for every device whose plan has a quota or an expiry date.
func (l *Ledger) WriteDerived(ctx context.Context) error
// Run calls WriteDerived on every tick until ctx is cancelled.
func (l *Ledger) Run(ctx context.Context, interval time.Duration)
```

派生指标（标签恒为空串，时间戳为当前时间）：

| 指标 | 何时写 | 值 |
|---|---|---|
| `traffic.used` | 套餐设了配额或到期日 | 当前周期合并后的已用字节 |
| `traffic.quota_pct` | `quota_bytes > 0` | `used / quota_bytes × 100`，不封顶（超额时大于 100） |
| `traffic.days_left` | `expires_at` 非空 | `(expires_at − now) / 86400000`，带小数，过期后为负 |

与第 2 期规格 7.2.1 的关系：该节的表把 `traffic.` 前缀的预期更新间隔定为 1 分钟，告警引擎的无数据窗口是 `3 × max(上报间隔, ExpectedInterval(metric))`（引擎改动在 Task 8），对 `traffic.*` 至少是 3 分钟。写入间隔取 `min(1 分钟, 上报间隔)`：它永远不超过 1 分钟，所以永远落在该窗口之内，与 7.2.1 一致；上报间隔短于 1 分钟时（默认 30 秒）派生指标随上报节奏更新，网页上的配额百分比不会比流量图慢一拍。规格 5.2 的「每分钟」读作更新间隔的上限。

- [ ] **Step 1: 写失败的测试**

`hub/traffic/derive_test.go`：

```go
package traffic

import (
	"context"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

func TestDeriveInterval(t *testing.T) {
	cases := map[time.Duration]time.Duration{
		30 * time.Second:  30 * time.Second,
		5 * time.Second:   5 * time.Second,
		time.Minute:       time.Minute,
		300 * time.Second: time.Minute,
		0:                 time.Minute,
	}
	for in, want := range cases {
		if got := DeriveInterval(in); got != want {
			t.Errorf("DeriveInterval(%v) = %v, want %v", in, got, want)
		}
	}
}

func TestWriteDerived(t *testing.T) {
	ctx := context.Background()
	e := newLedgerEnv(t)
	devQuota, devExpiry, devBoth, devNone := e.dev, e.addDevice(t, 2), e.addDevice(t, 3), e.addDevice(t, 4)
	in10d := t0.Add(10 * 24 * time.Hour).UnixMilli()
	expired := t0.Add(-36 * time.Hour).UnixMilli()

	// Quotas are chosen so the percentages are exactly representable as float64.
	e.setPlan(t, store.TrafficPlan{DeviceID: devQuota, CycleKind: "manual", AnchorAt: t0.UnixMilli(), QuotaBytes: 1200})
	e.setPlan(t, store.TrafficPlan{DeviceID: devExpiry, CycleKind: "manual", AnchorAt: t0.UnixMilli(), ExpiresAt: &expired})
	e.setPlan(t, store.TrafficPlan{DeviceID: devBoth, CycleKind: "manual", AnchorAt: t0.UnixMilli(), QuotaBytes: 200, ExpiresAt: &in10d, Direction: "rx"})
	e.setPlan(t, store.TrafficPlan{DeviceID: devNone, CycleKind: "manual", AnchorAt: t0.UnixMilli()})

	for _, dev := range []int64{devQuota, devExpiry, devBoth, devNone} {
		e.l.Observe(dev, t0.UnixMilli()+1000, counters("", 0, 0))
		e.l.Observe(dev, t0.UnixMilli()+2000, counters("", 250, 50))
	}

	e.clk.Advance(time.Minute)
	if err := e.l.WriteDerived(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.st.Flush(ctx); err != nil {
		t.Fatal(err)
	}

	now := e.clk.Now().UnixMilli()
	daysLeft := func(expiresMS int64) float64 { return float64(expiresMS-now) / 86400000 }
	type want struct {
		used, pct, days *float64
	}
	f := func(v float64) *float64 { return &v }
	cases := map[int64]want{
		devQuota:  {used: f(300), pct: f(25)},
		devExpiry: {used: f(300), days: f(daysLeft(expired))},
		devBoth:   {used: f(250), pct: f(125), days: f(daysLeft(in10d))},
		devNone:   {},
	}
	check := func(dev int64, metric string, want *float64) {
		t.Helper()
		got, ok := e.st.LatestValue(dev, metric, "")
		if want == nil {
			if ok {
				t.Errorf("device %d: %s = %v, want no series", dev, metric, got.Value)
			}
			return
		}
		if !ok || got.Value != *want || got.TS != now {
			t.Errorf("device %d: %s = (%v, ts %d, ok %v), want (%v, ts %d)", dev, metric, got.Value, got.TS, ok, *want, now)
		}
	}
	for dev, w := range cases {
		check(dev, "traffic.used", w.used)
		check(dev, "traffic.quota_pct", w.pct)
		check(dev, "traffic.days_left", w.days)
	}
	if v, _ := e.st.LatestValue(devExpiry, "traffic.days_left", ""); v.Value >= 0 {
		t.Errorf("expired plan: days_left = %v, want negative", v.Value)
	}
}

func TestWriteDerivedSeesPlansCreatedElsewhere(t *testing.T) {
	ctx := context.Background()
	e := newLedgerEnv(t)
	// Another ledger instance (same database) creates the plan; e.l has an empty cache.
	other, err := NewLedger(ctx, e.st, e.clk)
	if err != nil {
		t.Fatal(err)
	}
	if err := other.SetPlan(ctx, store.TrafficPlan{DeviceID: e.dev, CycleKind: "manual", CycleDay: 1, CycleDays: 30,
		AnchorAt: t0.UnixMilli(), TZ: "UTC", Direction: "both", QuotaBytes: 100}); err != nil {
		t.Fatal(err)
	}
	if err := e.l.WriteDerived(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.st.LatestValue(e.dev, "traffic.quota_pct", ""); !ok {
		t.Fatal("WriteDerived did not reload plans from the database")
	}
}

func TestRunWritesOnTick(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	e := newLedgerEnv(t)
	e.setPlan(t, store.TrafficPlan{CycleKind: "manual", AnchorAt: t0.UnixMilli(), QuotaBytes: 1000})

	done := make(chan struct{})
	go func() {
		e.l.Run(ctx, time.Minute)
		close(done)
	}()

	// Poll with a deadline: advance the fake clock until the loop goroutine has
	// created its ticker and handled a tick. This is not a fixed sleep.
	deadline := time.Now().Add(5 * time.Second)
	for {
		e.clk.Advance(time.Minute)
		if err := e.st.Flush(ctx); err != nil {
			t.Fatal(err)
		}
		if _, ok := e.st.LatestValue(e.dev, "traffic.used", ""); ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Run did not write derived metrics within 5s")
		}
		time.Sleep(time.Millisecond)
	}

	cancel()
	<-done // Run returns when the context is cancelled
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./hub/traffic/ -run 'Derive|TestRun' -v`
Expected: 编译失败，`undefined: DeriveInterval`。

- [ ] **Step 3: 实现**

`hub/traffic/derive.go`：

```go
package traffic

import (
	"context"
	"log/slog"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// DeriveInterval returns how often derived metrics are written: once a minute,
// or once per report interval when that is shorter. The alert engine treats a
// series as "no data" after 3 report intervals without an update, so derived
// series must never be refreshed more slowly than the agents report.
func DeriveInterval(report time.Duration) time.Duration {
	if report > 0 && report < time.Minute {
		return report
	}
	return time.Minute
}

// WriteDerived writes traffic.used / traffic.quota_pct / traffic.days_left once
// for every device whose plan has a quota or an expiry date. The samples go
// through the normal sample path, so they can be charted and alerted on.
func (l *Ledger) WriteDerived(ctx context.Context) error {
	l.mu.Lock()
	err := l.reloadLocked(ctx) // also drops plans of deleted devices (ON DELETE CASCADE)
	plans := make([]store.TrafficPlan, 0, len(l.plans))
	for _, p := range l.plans {
		plans = append(plans, p)
	}
	l.mu.Unlock()
	if err != nil {
		return err
	}

	now := l.clk.Now().UnixMilli()
	var points []store.SamplePoint
	for i := range plans {
		p := &plans[i]
		if p.QuotaBytes <= 0 && p.ExpiresAt == nil {
			continue
		}
		latest, err := l.st.LatestTrafficUsage(ctx, p.DeviceID)
		if err != nil {
			return err
		}
		s := buildStatus(p, latest, now)
		points = append(points, store.SamplePoint{DeviceID: p.DeviceID, Metric: metrics.TrafficUsed, TS: now, Value: float64(s.Used)})
		if s.QuotaPct != nil {
			points = append(points, store.SamplePoint{DeviceID: p.DeviceID, Metric: metrics.TrafficQuotaPct, TS: now, Value: *s.QuotaPct})
		}
		if s.DaysLeft != nil {
			points = append(points, store.SamplePoint{DeviceID: p.DeviceID, Metric: metrics.TrafficDaysLeft, TS: now, Value: *s.DaysLeft})
		}
	}
	if len(points) > 0 {
		l.st.AppendSamples(points)
	}
	return nil
}

// Run calls WriteDerived on every tick until ctx is cancelled.
func (l *Ledger) Run(ctx context.Context, interval time.Duration) {
	t := l.clk.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C():
			if err := l.WriteDerived(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("traffic: write derived metrics failed", "err", err)
			}
		}
	}
}
```

- [ ] **Step 4: 运行，确认通过**

Run: `go test ./hub/traffic/ -v`
Expected: 新增的 `TestDeriveInterval`、`TestWriteDerived`、`TestWriteDerivedSeesPlansCreatedElsewhere`、`TestRunWritesOnTick` 与 Task 3、4 的测试全部 `PASS`。

- [ ] **Step 5: 接入 `ovp-hub serve`**

装配在 `hub/cmd/ovp-hub/serve.go` 的 `(*app).serve(ctx context.Context) error` 里（第 1 期计划 3 建立，规格 19.2 的扩展点）。用到的都是第 1 期定下的 app 成员：`a.st`、`a.clk`、`a.cfg`（字段 `ReportInterval time.Duration`）、`a.api`（计划 4 在 `// wire:api` 处创建的 `*api.Server`）、`a.reportSinks`（`ingest` 的 `OnReport` 由 `a.onReport` 依次分发给其中每个函数；只能在 `listenAndServe` 之前追加）、`a.background(fn func(ctx context.Context))`。`ingest.New(...)` 本身**不改**。

1. 在 `serve.go` 的 import 块中新增 `"github.com/tsix2019/omniviewplus/hub/traffic"`。

2. 在 `// wire:alert` 段里，紧跟第 1 期计划 5 加入的 `a.background(engine.Run)` 那一行之后（仍在 `// wire:update` 之前）新增：

```go
	// Traffic ledger (phase-2 plan 3): counts every report, writes derived
	// traffic.* metrics periodically.
	ledger, err := traffic.NewLedger(ctx, a.st, a.clk)
	if err != nil {
		return fmt.Errorf("traffic ledger: %w", err)
	}
	a.reportSinks = append(a.reportSinks, ledger.Observe)
	a.background(func(ctx context.Context) {
		ledger.Run(ctx, traffic.DeriveInterval(a.cfg.ReportInterval))
	})
	// traffic:routes - Task 7 registers the traffic routes here.
```

`ledger.Observe` 的签名 `func(deviceID int64, tsMS int64, samples []*ovpv1.Sample)` 与 `a.reportSinks` 的元素类型一致，方法值可以直接追加。`err` 在 `serve` 里已由 `secret.Open` 那一行声明，`ledger, err :=` 引入了新变量 `ledger`，可以编译。追加发生在 `listenAndServe` 之前，满足 `reportSinks` 的约束。

（路由注册在 Task 7 Step 4 添加。）

- [ ] **Step 6: 构建并跑全部服务端测试**

Run: `go build -tags nowebui ./... && go vet -tags nowebui ./hub/... && go test -tags nowebui ./hub/...`
Expected: 构建成功，`vet` 无输出，测试全部 `ok`。

- [ ] **Step 7: 提交**

```bash
git add hub/traffic/derive.go hub/traffic/derive_test.go hub/cmd/ovp-hub
git commit -m "feat(traffic): derived traffic.* metrics and hub wiring"
```

---

### Task 6: 流量路由的接口描述（`proto/openapi.yaml`）

本计划的路由测试一律使用第 1 期计划 4 建立的共享装配包 `hub/hubtest`（第 1 期规格 19.3）。它的 `Do` 会按 `proto/openapi.yaml` 校验每个响应的路径、方法、状态码和响应体，不符合时 `t.Errorf`。所以**必须先把路径写进 `openapi.yaml`（本任务），再写基于 `Do` 的测试（Task 7）**。

本计划不创建任何测试装配包（规格 19.3 明令禁止 `hub/internal/hubtest` 这类平行的包），也不往 `hub/hubtest` 里加符号。`hubtest` 没有的辅助函数——建设备、带截止时间的轮询、启动告警引擎——放在使用方自己的 `_test.go` 里：Task 7 的 `hub/traffic/routes_test.go` 和 Task 8 的 `hub/alert/p2_03_env_test.go`。

**Files:**
- Modify: `proto/openapi.yaml`

**Interfaces:**
- Consumes:
  - `proto/openapi.yaml`（第 1 期计划 4 建立）及其文件约定：OpenAPI 3.0，路径写全（`/api/v1/...`），公共组件 `#/components/schemas/Error`、`#/components/responses/Error`、`#/components/parameters/Limit`、`#/components/parameters/Cursor`；需要登录的操作写 `x-min-role`，公开操作写 `security: []`（第 1 期规格 19.3）。
  - `hub/hubtest` 自己的测试（`go test ./hub/hubtest/`）：它们经 `Do` 加载并校验整份 `openapi.yaml`，文档不合法时失败。
- Produces:
  - `proto/openapi.yaml` 中六个流量路由的路径项（各带 `x-min-role`），参数 `TrafficDeviceId`，结构 `TrafficPlan`、`TrafficPlanInput`、`TrafficCycle`、`TrafficUsage`、`TrafficStatus`、`TrafficCalibrateInput`、`TrafficHistory`。Task 7 的路由实现和测试按它写；**计划 6 的网页以它为准**。

- [ ] **Step 1: 追加接口描述**

在 `proto/openapi.yaml` 中做三处新增，遵守第 1 期计划 4 定下、由 `proto/openapi_test.go` 检查的文件约定（第 1 期规格 19.3）：路径带完整的 `/api/v1` 前缀；每个操作有全局唯一的 `operationId`；需要登录的操作写 `x-min-role`（本计划的六个操作都需要登录，没有公开路由，因此都不写 `security: []`）；`default` 响应引用第 1 期的通用错误响应 `#/components/responses/Error`，本计划不另外定义错误结构。

(a) 在 `paths:` 下新增：

```yaml
  /api/v1/devices/{id}/traffic:
    parameters:
      - $ref: '#/components/parameters/TrafficDeviceId'
    get:
      tags: [traffic]
      operationId: getDeviceTraffic
      summary: Traffic plan and current-cycle usage of a device
      x-min-role: viewer
      description: Minimum role viewer. `configured` is false (and `plan` / `usage` are absent) when the device has no plan.
      responses:
        '200':
          description: Plan and usage
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/TrafficStatus'
        default:
          $ref: '#/components/responses/Error'
    put:
      tags: [traffic]
      operationId: putDeviceTraffic
      summary: Create or replace the traffic plan of a device
      x-min-role: operator
      description: >-
        Minimum role operator. Full replacement: omitted fields take their defaults.
        When `anchor_at` is omitted or 0, an existing plan with the same `cycle_kind`
        keeps its anchor; otherwise the anchor is the current time.
        Changing `iface` drops the counter baseline (the next report is not counted).
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/TrafficPlanInput'
      responses:
        '200':
          description: The saved plan and its current usage
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/TrafficStatus'
        default:
          $ref: '#/components/responses/Error'
    delete:
      tags: [traffic]
      operationId: deleteDeviceTraffic
      summary: Delete the traffic plan and all recorded cycles of a device
      x-min-role: operator
      description: Minimum role operator. 404 when the device has no plan.
      responses:
        '204':
          description: Deleted
        default:
          $ref: '#/components/responses/Error'
  /api/v1/devices/{id}/traffic/calibrate:
    parameters:
      - $ref: '#/components/parameters/TrafficDeviceId'
    post:
      tags: [traffic]
      operationId: calibrateDeviceTraffic
      summary: Set the actual usage of the current cycle
      x-min-role: operator
      description: >-
        Minimum role operator. `used_bytes` is the total the provider reports for the
        current cycle, in the plan's `direction` semantics. The hub stores the difference
        as adjustments; traffic measured afterwards is added on top. 404 without a plan.
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/TrafficCalibrateInput'
      responses:
        '200':
          description: Plan and usage after calibration
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/TrafficStatus'
        default:
          $ref: '#/components/responses/Error'
  /api/v1/devices/{id}/traffic/reset:
    parameters:
      - $ref: '#/components/parameters/TrafficDeviceId'
    post:
      tags: [traffic]
      operationId: resetDeviceTraffic
      summary: Start a new cycle now
      x-min-role: operator
      description: >-
        Minimum role operator. Allowed for `manual` and `days` plans: `anchor_at` becomes
        the current time and a new cycle starts with zero usage. 409 for `monthly` plans,
        404 without a plan. No request body.
      responses:
        '200':
          description: Plan and usage after the reset
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/TrafficStatus'
        default:
          $ref: '#/components/responses/Error'
  /api/v1/devices/{id}/traffic/history:
    parameters:
      - $ref: '#/components/parameters/TrafficDeviceId'
    get:
      tags: [traffic]
      operationId: listDeviceTrafficHistory
      summary: Recorded billing cycles of a device, newest first
      x-min-role: viewer
      description: Minimum role viewer. The first item of the first page is the current cycle. Empty list when the device has no plan.
      parameters:
        - name: limit
          in: query
          schema: { type: integer, minimum: 1, maximum: 200, default: 50 }
        - name: cursor
          in: query
          description: '`next_cursor` of the previous page'
          schema: { type: string }
      responses:
        '200':
          description: Cycles
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/TrafficHistory'
        default:
          $ref: '#/components/responses/Error'
```

(b) 在 `components:` 下新增（并入已有的 `parameters:`、`schemas:` 两个键）：

```yaml
  parameters:
    TrafficDeviceId:
      name: id
      in: path
      required: true
      description: Device id
      schema: { type: integer, format: int64, minimum: 1 }
  schemas:
    TrafficPlan:
      type: object
      required: [iface, cycle_kind, cycle_day, cycle_days, anchor_at, tz, quota_bytes, direction, price, updated_at]
      properties:
        iface:
          type: string
          description: Interface whose counters are billed; empty string means the total of all non-virtual interfaces.
        cycle_kind:
          type: string
          enum: [monthly, days, manual]
        cycle_day:
          type: integer
          minimum: 1
          maximum: 31
          description: 'monthly: day of month the cycle starts on; clamped to the last day of shorter months.'
        cycle_days:
          type: integer
          minimum: 1
          maximum: 366
          description: 'days: cycle length in days.'
        anchor_at:
          type: integer
          format: int64
          description: 'Unix ms. days: start of the first cycle; manual: start of the current cycle. Unused for monthly.'
        tz:
          type: string
          description: IANA time zone used for monthly cycle boundaries.
          example: Asia/Shanghai
        quota_bytes:
          type: integer
          format: int64
          minimum: 0
          description: 0 means no quota.
        direction:
          type: string
          enum: [both, rx, tx, max]
          description: 'How rx and tx are merged into used_bytes: both = rx + tx, max = the larger one.'
        expires_at:
          type: integer
          format: int64
          description: Unix ms when the service expires. Absent when not set.
        price:
          type: string
          maxLength: 64
          description: Free-text note, e.g. "$5/mo".
        updated_at:
          type: integer
          format: int64
          description: Unix ms.
    TrafficPlanInput:
      type: object
      additionalProperties: false
      required: [cycle_kind]
      properties:
        iface: { type: string, maxLength: 128, default: '' }
        cycle_kind: { type: string, enum: [monthly, days, manual] }
        cycle_day: { type: integer, minimum: 1, maximum: 31, default: 1 }
        cycle_days: { type: integer, minimum: 1, maximum: 366, default: 30 }
        anchor_at:
          type: integer
          format: int64
          description: Unix ms, not in the future. Omit to keep the existing anchor (same cycle_kind) or use the current time.
        tz: { type: string, default: UTC }
        quota_bytes: { type: integer, format: int64, minimum: 0, default: 0 }
        direction: { type: string, enum: [both, rx, tx, max], default: both }
        expires_at:
          type: integer
          format: int64
          minimum: 1
          description: Unix ms. Omit for no expiry.
        price: { type: string, maxLength: 64, default: '' }
    TrafficCycle:
      type: object
      required: [cycle_start, rx_bytes, tx_bytes, adj_rx_bytes, adj_tx_bytes, used_bytes]
      properties:
        cycle_start: { type: integer, format: int64, description: Unix ms. }
        cycle_end:
          type: integer
          format: int64
          description: Unix ms, exclusive. For past cycles the start of the next recorded cycle; for the current cycle its scheduled end. Absent for the current cycle of a manual plan.
        rx_bytes: { type: integer, format: int64, description: Measured received bytes, without adjustment. }
        tx_bytes: { type: integer, format: int64, description: Measured sent bytes, without adjustment. }
        adj_rx_bytes: { type: integer, format: int64, description: Calibration offset for rx; may be negative. }
        adj_tx_bytes: { type: integer, format: int64, description: Calibration offset for tx; may be negative. }
        used_bytes: { type: integer, format: int64, minimum: 0, description: Adjusted usage merged by the plan's direction. }
    TrafficUsage:
      allOf:
        - $ref: '#/components/schemas/TrafficCycle'
        - type: object
          properties:
            quota_pct:
              type: number
              description: used_bytes / quota_bytes x 100; may exceed 100. Absent when the plan has no quota.
            days_left:
              type: number
              description: Fractional days until expires_at; negative once expired. Absent when the plan has no expiry.
    TrafficStatus:
      type: object
      required: [configured]
      properties:
        configured: { type: boolean }
        plan:
          $ref: '#/components/schemas/TrafficPlan'
        usage:
          $ref: '#/components/schemas/TrafficUsage'
    TrafficCalibrateInput:
      type: object
      additionalProperties: false
      required: [used_bytes]
      properties:
        used_bytes: { type: integer, format: int64, minimum: 0 }
    TrafficHistory:
      type: object
      required: [items, next_cursor]
      properties:
        items:
          type: array
          items:
            $ref: '#/components/schemas/TrafficCycle'
        next_cursor:
          type: string
          nullable: true
          description: Null on the last page.
```

(c) 若文件顶层有 `tags:` 列表，追加 `- name: traffic`。

派生指标不需要新的接口：`traffic.used`、`traffic.quota_pct`、`traffic.days_left`（标签为空串）通过第 1 期已有的 `GET /api/v1/devices/{id}/metrics?metric=traffic.used` 查询历史曲线。

- [ ] **Step 2: 确认文档仍然合法**

Run: `go test ./hub/hubtest/ ./proto/...`
Expected: 全部 `ok`。`hub/hubtest` 的测试经 `Do` 加载并校验整份 `openapi.yaml`；报 `proto/openapi.yaml: ...` 时是 Step 1 追加的内容缩进不对，或 `$ref` 指向了不存在的组件。

Run: `grep -c 'operationId: .*DeviceTraffic' proto/openapi.yaml`
Expected: `6`。

- [ ] **Step 3: 提交**

```bash
git add proto/openapi.yaml
git commit -m "docs(api): describe the traffic ledger routes"
```

---

### Task 7: 流量账本 REST 路由

**Files:**
- Create: `hub/traffic/routes.go`
- Test: `hub/traffic/routes_test.go`
- Modify: `hub/cmd/ovp-hub/serve.go`（`(*app).serve` 的 `// wire:alert` 段，见 Task 0 的 **L2**）

**Interfaces:**
- Consumes:
  - `(*Ledger)` 的字段 `st *store.Store`、`clk clock.Clock`；方法 `SetPlan(ctx, p store.TrafficPlan) error`、`DeletePlan(ctx, deviceID) (bool, error)`、`Calibrate(ctx, deviceID, usedBytes int64) error`（无套餐时 `store.ErrNotFound`）、`Reset(ctx, deviceID) error`（`store.ErrNotFound`、`ErrNotResettable`）、`Status(ctx, deviceID) (*Status, error)`（无套餐时 `store.ErrNotFound`）、`Observe(deviceID, tsMS int64, samples []*ovpv1.Sample)`；函数 `Used(direction string, u *store.TrafficUsage) int64`、`CycleEndMS(p *store.TrafficPlan, tMS int64) (int64, bool)`；类型 `Status{Plan store.TrafficPlan; Usage store.TrafficUsage; CycleEnd *int64; Used int64; QuotaPct, DaysLeft *float64}`（Task 3–5）。
  - `(*store.Store).GetDevice(ctx, id) (*store.Device, error)`（缺失时 `store.ErrNotFound`）、`GetTrafficPlan`、`ListTrafficUsage(ctx, deviceID, before int64, limit int) ([]store.TrafficUsage, error)`（新的在前）。
  - `api.Server.Handle(pattern string, min auth.Role, h api.HandlerFunc)`、`api.HandlerFunc = func(w http.ResponseWriter, r *http.Request) error`、`api.WriteJSON(w, status int, v any)`、`api.Error(status int, code, message string) error`、`api.DecodeJSON(r, v any) error`（拒绝未知字段）、`(*api.Server).Audit(r, action, target string, detail any)`、`auth.RoleViewer`、`auth.RoleOperator`。
  - `validate.CleanString(s string, max int) string`。
  - 共享路由测试装配包 `hub/hubtest`（第 1 期计划 4 建立，签名见第 1 期规格 19.3）：`hubtest.New(t testing.TB, tweak ...func(*config.Config)) *hubtest.Env`、字段 `Env.Server *api.Server`、`Env.Store`、`Env.Clock *clock.Fake`、`(*Env).Do(role auth.Role, method, path string, body any) *hubtest.Response`（按 `proto/openapi.yaml` 校验响应，不符合时 `t.Errorf`）、`(*Response).JSON(v any)`、字段 `Response.Status`、`Response.Body`；角色取值 `hubtest.Anonymous`、`auth.RoleViewer`、`hubtest.ReadOnly`、`auth.RoleOperator`。
  - Task 6 写进 `proto/openapi.yaml` 的六个路径——`Do` 靠它们校验，所以 Task 6 必须先于本任务。
  - 装配：`hub/cmd/ovp-hub/serve.go` 里 Task 5 Step 5 创建的局部变量 `ledger` 和占位注释 `// traffic:routes - Task 7 registers the traffic routes here.`；app 成员 `a.api *api.Server`（第 1 期计划 4 在 `// wire:api` 处创建）。
- Produces:
  - `func (l *Ledger) RegisterRoutes(s *api.Server)`
  - 六个路由及其 JSON 形状（下表；完整定义在 Task 6 Step 1 的 OpenAPI 片段里，**计划 6 的网页以它为准**）。
  - 测试辅助（只在 `hub/traffic/routes_test.go`，包 `traffic_test`）：`newTrafficAPI(t) (*hubtest.Env, *traffic.Ledger, int64)`（建环境、注册路由、经 `Store.CreateDevice` 建一台设备）、`call(t, env, role auth.Role, method, path string, body any, wantStatus int) *hubtest.Response`。

| 方法与路径 | 最低角色 | 请求体 | 成功响应 |
|---|---|---|---|
| `GET /api/v1/devices/{id}/traffic` | viewer | — | 200 `TrafficStatus` |
| `PUT /api/v1/devices/{id}/traffic` | operator | `TrafficPlanInput` | 200 `TrafficStatus` |
| `DELETE /api/v1/devices/{id}/traffic` | operator | — | 204 |
| `POST /api/v1/devices/{id}/traffic/calibrate` | operator | `{"used_bytes": 123}` | 200 `TrafficStatus` |
| `POST /api/v1/devices/{id}/traffic/reset` | operator | — | 200 `TrafficStatus` |
| `GET /api/v1/devices/{id}/traffic/history?limit=&cursor=` | viewer | — | 200 `{"items": [TrafficCycle], "next_cursor": null}`（还有下一页时为字符串游标） |

约定：

- 没有套餐时 `GET` 返回 200 `{"configured": false}`（不带 `plan`、`usage`），方便网页直接渲染「未配置」。
- `PUT` 是整体替换：省略的字段取默认值（`iface=""`、`cycle_day=1`、`cycle_days=30`、`tz="UTC"`、`quota_bytes=0`、`direction="both"`、无到期日、`price=""`）。`anchor_at` 省略或为 0 时：已有套餐且 `cycle_kind` 没变则保留原值，否则取当前时间。
- 可选字段不存在时**省略**，不输出 `null`：`plan.expires_at`、`usage.cycle_end`（manual 周期）、`usage.quota_pct`（无配额）、`usage.days_left`（无到期日）。
- 错误：设备不存在 404 `not_found`；参数非法 400 `bad_request`；对没有套餐的设备 `DELETE`/校准/重置 404 `not_found`；对 `monthly` 套餐重置 409 `conflict`。
- 审计动作：`traffic.update`、`traffic.delete`、`traffic.calibrate`、`traffic.reset`，目标 `device:<id>`。

- [ ] **Step 1: 写失败的测试**

`hub/traffic/routes_test.go`：

```go
package traffic_test

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/traffic"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

type cycleBody struct {
	CycleStart int64  `json:"cycle_start"`
	CycleEnd   *int64 `json:"cycle_end"`
	RXBytes    int64  `json:"rx_bytes"`
	TXBytes    int64  `json:"tx_bytes"`
	AdjRXBytes int64  `json:"adj_rx_bytes"`
	AdjTXBytes int64  `json:"adj_tx_bytes"`
	UsedBytes  int64  `json:"used_bytes"`
}

type statusBody struct {
	Configured bool `json:"configured"`
	Plan       *struct {
		Iface      string `json:"iface"`
		CycleKind  string `json:"cycle_kind"`
		CycleDay   int    `json:"cycle_day"`
		CycleDays  int    `json:"cycle_days"`
		AnchorAt   int64  `json:"anchor_at"`
		TZ         string `json:"tz"`
		QuotaBytes int64  `json:"quota_bytes"`
		Direction  string `json:"direction"`
		ExpiresAt  *int64 `json:"expires_at"`
		Price      string `json:"price"`
		UpdatedAt  int64  `json:"updated_at"`
	} `json:"plan"`
	Usage *struct {
		cycleBody
		QuotaPct *float64 `json:"quota_pct"`
		DaysLeft *float64 `json:"days_left"`
	} `json:"usage"`
}

type historyBody struct {
	Items      []cycleBody `json:"items"`
	NextCursor *string     `json:"next_cursor"`
}

// newTrafficAPI builds the shared route-test environment (hub/hubtest), adds a
// ledger with its routes and one device. hubtest has no device helper, so the
// device is created through the store here.
func newTrafficAPI(t *testing.T) (*hubtest.Env, *traffic.Ledger, int64) {
	t.Helper()
	env := hubtest.New(t)
	ctx := context.Background()
	l, err := traffic.NewLedger(ctx, env.Store, env.Clock)
	if err != nil {
		t.Fatal(err)
	}
	// Routes may be registered on env.Server until the first request is sent.
	l.RegisterRoutes(env.Server)
	dev, err := env.Store.CreateDevice(ctx, "vps-1", "", "p2-03-traffic-token-hash", "")
	if err != nil {
		t.Fatalf("create device: %v", err)
	}
	return env, l, dev
}

func totals(rx, tx float64) []*ovpv1.Sample {
	return []*ovpv1.Sample{
		{Metric: "net.rx_total", Label: "", Value: rx},
		{Metric: "net.tx_total", Label: "", Value: tx},
	}
}

// call sends the request as the role and requires the status. env.Do itself
// checks path, method, status and body against proto/openapi.yaml (t.Errorf).
func call(t *testing.T, env *hubtest.Env, role auth.Role, method, path string, body any, wantStatus int) *hubtest.Response {
	t.Helper()
	r := env.Do(role, method, path, body)
	if r.Status != wantStatus {
		t.Fatalf("%s %s as %q = %d %s, want %d", method, path, role, r.Status, r.Body, wantStatus)
	}
	return r
}

func TestTrafficRoutesFlowAndContract(t *testing.T) {
	env, l, dev := newTrafficAPI(t)
	base := fmt.Sprintf("/api/v1/devices/%d/traffic", dev)
	now := env.Clock.Now().UnixMilli()

	var st statusBody
	call(t, env, auth.RoleViewer, "GET", base, nil, 200).JSON(&st)
	if st.Configured || st.Plan != nil || st.Usage != nil {
		t.Fatalf("unconfigured device: %+v", st)
	}
	var hist historyBody
	call(t, env, auth.RoleViewer, "GET", base+"/history", nil, 200).JSON(&hist)
	if hist.Items == nil || len(hist.Items) != 0 || hist.NextCursor != nil {
		t.Fatalf("history of unconfigured device = %+v (items must be [], not null)", hist)
	}

	expires := now + 10*24*3600*1000
	st = statusBody{}
	call(t, env, auth.RoleOperator, "PUT", base, map[string]any{
		"cycle_kind": "manual", "quota_bytes": 1200, "expires_at": expires, "price": "$5/mo", "tz": "Asia/Shanghai",
	}, 200).JSON(&st)
	if !st.Configured || st.Plan == nil || st.Usage == nil {
		t.Fatalf("PUT response: %+v", st)
	}
	p := st.Plan
	if p.CycleKind != "manual" || p.CycleDay != 1 || p.CycleDays != 30 || p.AnchorAt != now || p.TZ != "Asia/Shanghai" ||
		p.QuotaBytes != 1200 || p.Direction != "both" || p.ExpiresAt == nil || *p.ExpiresAt != expires ||
		p.Price != "$5/mo" || p.Iface != "" || p.UpdatedAt != now {
		t.Fatalf("plan = %+v", *p)
	}
	u := st.Usage
	if u.CycleStart != now || u.CycleEnd != nil || u.UsedBytes != 0 || u.QuotaPct == nil || *u.QuotaPct != 0 ||
		u.DaysLeft == nil || *u.DaysLeft != 10 {
		t.Fatalf("usage = %+v", *u)
	}

	l.Observe(dev, now+1000, totals(1000, 1000))
	l.Observe(dev, now+2000, totals(1250, 1050))
	st = statusBody{}
	call(t, env, auth.RoleViewer, "GET", base, nil, 200).JSON(&st)
	if st.Usage.RXBytes != 250 || st.Usage.TXBytes != 50 || st.Usage.UsedBytes != 300 || *st.Usage.QuotaPct != 25 {
		t.Fatalf("usage after traffic = %+v", *st.Usage)
	}

	st = statusBody{}
	call(t, env, auth.RoleOperator, "POST", base+"/calibrate", map[string]any{"used_bytes": 600}, 200).JSON(&st)
	if st.Usage.UsedBytes != 600 || *st.Usage.QuotaPct != 50 || st.Usage.AdjRXBytes != 250 || st.Usage.AdjTXBytes != 50 {
		t.Fatalf("usage after calibrate = %+v", *st.Usage)
	}

	env.Clock.Advance(time.Hour)
	resetAt := env.Clock.Now().UnixMilli()
	st = statusBody{}
	call(t, env, auth.RoleOperator, "POST", base+"/reset", nil, 200).JSON(&st)
	if st.Plan.AnchorAt != resetAt || st.Usage.CycleStart != resetAt || st.Usage.UsedBytes != 0 {
		t.Fatalf("after reset: %+v / %+v", *st.Plan, *st.Usage)
	}

	hist = historyBody{}
	call(t, env, auth.RoleViewer, "GET", base+"/history", nil, 200).JSON(&hist)
	if len(hist.Items) != 2 || hist.NextCursor != nil {
		t.Fatalf("history = %+v", hist)
	}
	cur, old := hist.Items[0], hist.Items[1]
	if cur.CycleStart != resetAt || cur.CycleEnd != nil || cur.UsedBytes != 0 {
		t.Fatalf("current cycle in history = %+v", cur)
	}
	if old.CycleStart != now || old.CycleEnd == nil || *old.CycleEnd != resetAt || old.UsedBytes != 600 || old.RXBytes != 250 {
		t.Fatalf("previous cycle in history = %+v", old)
	}

	// Pagination: one item per page, cursor = cycle_start of the last item.
	hist = historyBody{}
	call(t, env, auth.RoleViewer, "GET", base+"/history?limit=1", nil, 200).JSON(&hist)
	if len(hist.Items) != 1 || hist.Items[0].CycleStart != resetAt || hist.NextCursor == nil || *hist.NextCursor != strconv.FormatInt(resetAt, 10) {
		t.Fatalf("page 1 = %+v", hist)
	}
	page2 := historyBody{}
	call(t, env, auth.RoleViewer, "GET", base+"/history?limit=1&cursor="+*hist.NextCursor, nil, 200).JSON(&page2)
	if len(page2.Items) != 1 || page2.Items[0].CycleStart != now || *page2.Items[0].CycleEnd != resetAt || page2.NextCursor != nil {
		t.Fatalf("page 2 = %+v", page2)
	}

	call(t, env, auth.RoleOperator, "DELETE", base, nil, 204)
	st = statusBody{}
	call(t, env, auth.RoleViewer, "GET", base, nil, 200).JSON(&st)
	if st.Configured {
		t.Fatal("plan still configured after DELETE")
	}
}

func TestTrafficRoutesRoles(t *testing.T) {
	env, _, dev := newTrafficAPI(t)
	base := fmt.Sprintf("/api/v1/devices/%d/traffic", dev)
	plan := map[string]any{"cycle_kind": "manual"}
	routes := []struct {
		method, path string
		body         any
		operatorOnly bool
	}{
		{"PUT", base, plan, true},
		{"GET", base, nil, false},
		{"GET", base + "/history", nil, false},
		{"POST", base + "/calibrate", map[string]any{"used_bytes": 1}, true},
		{"POST", base + "/reset", nil, true},
		{"DELETE", base, nil, true},
	}
	// The callers that change nothing come first, so the operator's PUT and
	// DELETE run last. Do checks every response, the 401s and 403s included,
	// against openapi.yaml.
	for _, role := range []auth.Role{hubtest.Anonymous, auth.RoleViewer, hubtest.ReadOnly, auth.RoleOperator} {
		for _, rt := range routes {
			r := env.Do(role, rt.method, rt.path, rt.body)
			switch {
			case role == hubtest.Anonymous:
				if r.Status != http.StatusUnauthorized {
					t.Errorf("anonymous %s %s = %d, want 401", rt.method, rt.path, r.Status)
				}
			case role == auth.RoleViewer && rt.operatorOnly:
				if r.Status != http.StatusForbidden {
					t.Errorf("viewer %s %s = %d, want 403", rt.method, rt.path, r.Status)
				}
			case role == hubtest.ReadOnly && rt.method != "GET":
				// The read-scope token belongs to the admin: only the scope stops it.
				if r.Status != http.StatusForbidden {
					t.Errorf("read-only token %s %s = %d, want 403", rt.method, rt.path, r.Status)
				}
			default:
				if r.Status < 200 || r.Status > 299 {
					t.Errorf("%s %s %s = %d %s, want 2xx", role, rt.method, rt.path, r.Status, r.Body)
				}
			}
		}
	}
}

func TestTrafficRoutesValidation(t *testing.T) {
	env, _, dev := newTrafficAPI(t)
	base := fmt.Sprintf("/api/v1/devices/%d/traffic", dev)
	future := env.Clock.Now().UnixMilli() + 1000

	bad := map[string]map[string]any{
		"missing cycle_kind":  {"quota_bytes": 1},
		"unknown cycle_kind":  {"cycle_kind": "weekly"},
		"cycle_day too large": {"cycle_kind": "monthly", "cycle_day": 32},
		"cycle_day negative":  {"cycle_kind": "monthly", "cycle_day": -1},
		"cycle_days too large": {"cycle_kind": "days", "cycle_days": 367},
		"unknown tz":          {"cycle_kind": "monthly", "tz": "Mars/Olympus"},
		"tz Local":            {"cycle_kind": "monthly", "tz": "Local"},
		"negative quota":      {"cycle_kind": "manual", "quota_bytes": -1},
		"unknown direction":   {"cycle_kind": "manual", "direction": "sum"},
		"anchor in future":    {"cycle_kind": "manual", "anchor_at": future},
		"negative expires_at": {"cycle_kind": "manual", "expires_at": -5},
		"unknown field":       {"cycle_kind": "manual", "colour": "red"},
	}
	for name, body := range bad {
		if r := env.Do(auth.RoleOperator, "PUT", base, body); r.Status != http.StatusBadRequest {
			t.Errorf("PUT %s = %d %s, want 400", name, r.Status, r.Body)
		}
	}

	// Unknown device and malformed id.
	for _, path := range []string{"/api/v1/devices/999999/traffic", "/api/v1/devices/999999/traffic/history"} {
		call(t, env, auth.RoleViewer, "GET", path, nil, 404)
	}
	call(t, env, auth.RoleOperator, "PUT", "/api/v1/devices/999999/traffic", map[string]any{"cycle_kind": "manual"}, 404)
	call(t, env, auth.RoleViewer, "GET", "/api/v1/devices/abc/traffic", nil, 400)

	// No plan yet.
	call(t, env, auth.RoleOperator, "POST", base+"/calibrate", map[string]any{"used_bytes": 1}, 404)
	call(t, env, auth.RoleOperator, "POST", base+"/reset", nil, 404)
	call(t, env, auth.RoleOperator, "DELETE", base, nil, 404)

	// Monthly plans cannot be reset; calibration input is validated.
	call(t, env, auth.RoleOperator, "PUT", base, map[string]any{"cycle_kind": "monthly", "cycle_day": 31}, 200)
	call(t, env, auth.RoleOperator, "POST", base+"/reset", nil, 409)
	call(t, env, auth.RoleOperator, "POST", base+"/calibrate", map[string]any{"used_bytes": -1}, 400)
	call(t, env, auth.RoleOperator, "POST", base+"/calibrate", map[string]any{}, 400)
	call(t, env, auth.RoleViewer, "GET", base+"/history?limit=0", nil, 400)
	call(t, env, auth.RoleViewer, "GET", base+"/history?cursor=abc", nil, 400)
}

func TestTrafficPutKeepsAnchorForSameCycleKind(t *testing.T) {
	env, _, dev := newTrafficAPI(t)
	base := fmt.Sprintf("/api/v1/devices/%d/traffic", dev)
	created := env.Clock.Now().UnixMilli()

	var st statusBody
	call(t, env, auth.RoleOperator, "PUT", base, map[string]any{"cycle_kind": "manual"}, 200).JSON(&st)
	if st.Plan.AnchorAt != created {
		t.Fatalf("anchor = %d, want %d", st.Plan.AnchorAt, created)
	}

	env.Clock.Advance(48 * time.Hour)
	st = statusBody{}
	call(t, env, auth.RoleOperator, "PUT", base, map[string]any{"cycle_kind": "manual", "quota_bytes": 5}, 200).JSON(&st)
	if st.Plan.AnchorAt != created {
		t.Fatalf("editing the quota moved the anchor: %d, want %d", st.Plan.AnchorAt, created)
	}

	later := env.Clock.Now().UnixMilli()
	st = statusBody{}
	call(t, env, auth.RoleOperator, "PUT", base, map[string]any{"cycle_kind": "days", "cycle_days": 7}, 200).JSON(&st)
	if st.Plan.AnchorAt != later {
		t.Fatalf("switching cycle kind: anchor = %d, want %d", st.Plan.AnchorAt, later)
	}

	explicit := later - 3600*1000
	st = statusBody{}
	call(t, env, auth.RoleOperator, "PUT", base, map[string]any{"cycle_kind": "days", "cycle_days": 7, "anchor_at": explicit}, 200).JSON(&st)
	if st.Plan.AnchorAt != explicit {
		t.Fatalf("explicit anchor ignored: %d, want %d", st.Plan.AnchorAt, explicit)
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./hub/traffic/ -run 'TestTraffic' -v`
Expected: 编译失败，`l.RegisterRoutes undefined`。

- [ ] **Step 3: 实现路由**

`hub/traffic/routes.go`：

```go
package traffic

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

type planJSON struct {
	Iface      string `json:"iface"`
	CycleKind  string `json:"cycle_kind"`
	CycleDay   int    `json:"cycle_day"`
	CycleDays  int    `json:"cycle_days"`
	AnchorAt   int64  `json:"anchor_at"`
	TZ         string `json:"tz"`
	QuotaBytes int64  `json:"quota_bytes"`
	Direction  string `json:"direction"`
	ExpiresAt  *int64 `json:"expires_at,omitempty"`
	Price      string `json:"price"`
	UpdatedAt  int64  `json:"updated_at"`
}

type cycleJSON struct {
	CycleStart int64  `json:"cycle_start"`
	CycleEnd   *int64 `json:"cycle_end,omitempty"`
	RXBytes    int64  `json:"rx_bytes"`
	TXBytes    int64  `json:"tx_bytes"`
	AdjRXBytes int64  `json:"adj_rx_bytes"`
	AdjTXBytes int64  `json:"adj_tx_bytes"`
	UsedBytes  int64  `json:"used_bytes"`
}

type usageJSON struct {
	cycleJSON
	QuotaPct *float64 `json:"quota_pct,omitempty"`
	DaysLeft *float64 `json:"days_left,omitempty"`
}

type statusJSON struct {
	Configured bool       `json:"configured"`
	Plan       *planJSON  `json:"plan,omitempty"`
	Usage      *usageJSON `json:"usage,omitempty"`
}

type historyJSON struct {
	Items      []cycleJSON `json:"items"`
	NextCursor *string     `json:"next_cursor"` // null on the last page
}

// planInput is the PUT body. Zero values mean "use the default".
type planInput struct {
	Iface      string `json:"iface"`
	CycleKind  string `json:"cycle_kind"`
	CycleDay   int    `json:"cycle_day"`
	CycleDays  int    `json:"cycle_days"`
	AnchorAt   int64  `json:"anchor_at"`
	TZ         string `json:"tz"`
	QuotaBytes int64  `json:"quota_bytes"`
	Direction  string `json:"direction"`
	ExpiresAt  *int64 `json:"expires_at"`
	Price      string `json:"price"`
}

type calibrateInput struct {
	UsedBytes *int64 `json:"used_bytes"`
}

func toCycleJSON(direction string, u *store.TrafficUsage, end *int64) cycleJSON {
	return cycleJSON{
		CycleStart: u.CycleStart, CycleEnd: end,
		RXBytes: u.RX, TXBytes: u.TX, AdjRXBytes: u.AdjRX, AdjTXBytes: u.AdjTX,
		UsedBytes: Used(direction, u),
	}
}

func toStatusJSON(s *Status) statusJSON {
	p := s.Plan
	return statusJSON{
		Configured: true,
		Plan: &planJSON{
			Iface: p.Iface, CycleKind: p.CycleKind, CycleDay: p.CycleDay, CycleDays: p.CycleDays,
			AnchorAt: p.AnchorAt, TZ: p.TZ, QuotaBytes: p.QuotaBytes, Direction: p.Direction,
			ExpiresAt: p.ExpiresAt, Price: p.Price, UpdatedAt: p.UpdatedAt,
		},
		Usage: &usageJSON{
			cycleJSON: toCycleJSON(p.Direction, &s.Usage, s.CycleEnd),
			QuotaPct:  s.QuotaPct,
			DaysLeft:  s.DaysLeft,
		},
	}
}

// normalizePlan applies defaults and validates a PUT body. old is the existing
// plan of the device, or nil.
func normalizePlan(in planInput, deviceID, nowMS int64, old *store.TrafficPlan) (store.TrafficPlan, error) {
	p := store.TrafficPlan{
		DeviceID: deviceID, Iface: validate.CleanString(in.Iface, 128),
		CycleKind: in.CycleKind, CycleDay: in.CycleDay, CycleDays: in.CycleDays,
		AnchorAt: in.AnchorAt, TZ: in.TZ, QuotaBytes: in.QuotaBytes, Direction: in.Direction,
		ExpiresAt: in.ExpiresAt, Price: validate.CleanString(in.Price, 64), UpdatedAt: nowMS,
	}
	switch p.CycleKind {
	case "monthly", "days", "manual":
	default:
		return p, errors.New("cycle_kind must be monthly, days or manual")
	}
	if p.CycleDay == 0 {
		p.CycleDay = 1
	}
	if p.CycleDay < 1 || p.CycleDay > 31 {
		return p, errors.New("cycle_day must be between 1 and 31")
	}
	if p.CycleDays == 0 {
		p.CycleDays = 30
	}
	if p.CycleDays < 1 || p.CycleDays > 366 {
		return p, errors.New("cycle_days must be between 1 and 366")
	}
	if p.TZ == "" {
		p.TZ = "UTC"
	}
	if p.TZ == "Local" {
		return p, errors.New("tz must be an IANA time zone name")
	}
	if _, err := time.LoadLocation(p.TZ); err != nil {
		return p, errors.New("tz must be an IANA time zone name")
	}
	if p.QuotaBytes < 0 {
		return p, errors.New("quota_bytes must not be negative")
	}
	switch p.Direction {
	case "":
		p.Direction = "both"
	case "both", "rx", "tx", "max":
	default:
		return p, errors.New("direction must be both, rx, tx or max")
	}
	if p.ExpiresAt != nil && *p.ExpiresAt <= 0 {
		return p, errors.New("expires_at must be a positive Unix millisecond timestamp")
	}
	if p.AnchorAt == 0 {
		if old != nil && old.CycleKind == p.CycleKind {
			p.AnchorAt = old.AnchorAt
		} else {
			p.AnchorAt = nowMS
		}
	}
	if p.AnchorAt < 0 || p.AnchorAt > nowMS {
		return p, errors.New("anchor_at must not be negative or in the future")
	}
	return p, nil
}

func badRequest(msg string) error {
	return api.Error(http.StatusBadRequest, "bad_request", msg)
}

func notFound(msg string) error {
	return api.Error(http.StatusNotFound, "not_found", msg)
}

// RegisterRoutes registers the traffic ledger routes (phase-2 spec 7.1 / 9.1).
func (l *Ledger) RegisterRoutes(s *api.Server) {
	audit := func(r *http.Request, action string, deviceID int64, detail any) {
		s.Audit(r, action, "device:"+strconv.FormatInt(deviceID, 10), detail)
	}

	s.Handle("GET /api/v1/devices/{id}/traffic", auth.RoleViewer, func(w http.ResponseWriter, r *http.Request) error {
		id, err := l.pathDevice(r)
		if err != nil {
			return err
		}
		return l.writeStatus(w, r, id)
	})

	s.Handle("PUT /api/v1/devices/{id}/traffic", auth.RoleOperator, func(w http.ResponseWriter, r *http.Request) error {
		id, err := l.pathDevice(r)
		if err != nil {
			return err
		}
		var in planInput
		if err := api.DecodeJSON(r, &in); err != nil {
			return err
		}
		old, err := l.st.GetTrafficPlan(r.Context(), id)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		p, err := normalizePlan(in, id, l.clk.Now().UnixMilli(), old)
		if err != nil {
			return badRequest(err.Error())
		}
		if err := l.SetPlan(r.Context(), p); err != nil {
			return err
		}
		audit(r, "traffic.update", id, map[string]any{
			"iface": p.Iface, "cycle_kind": p.CycleKind, "quota_bytes": p.QuotaBytes, "direction": p.Direction,
		})
		return l.writeStatus(w, r, id)
	})

	s.Handle("DELETE /api/v1/devices/{id}/traffic", auth.RoleOperator, func(w http.ResponseWriter, r *http.Request) error {
		id, err := l.pathDevice(r)
		if err != nil {
			return err
		}
		existed, err := l.DeletePlan(r.Context(), id)
		if err != nil {
			return err
		}
		if !existed {
			return notFound("traffic plan not configured")
		}
		audit(r, "traffic.delete", id, map[string]any{})
		w.WriteHeader(http.StatusNoContent)
		return nil
	})

	s.Handle("POST /api/v1/devices/{id}/traffic/calibrate", auth.RoleOperator, func(w http.ResponseWriter, r *http.Request) error {
		id, err := l.pathDevice(r)
		if err != nil {
			return err
		}
		var in calibrateInput
		if err := api.DecodeJSON(r, &in); err != nil {
			return err
		}
		if in.UsedBytes == nil || *in.UsedBytes < 0 {
			return badRequest("used_bytes is required and must not be negative")
		}
		if err := l.Calibrate(r.Context(), id, *in.UsedBytes); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return notFound("traffic plan not configured")
			}
			return err
		}
		audit(r, "traffic.calibrate", id, map[string]any{"used_bytes": *in.UsedBytes})
		return l.writeStatus(w, r, id)
	})

	s.Handle("POST /api/v1/devices/{id}/traffic/reset", auth.RoleOperator, func(w http.ResponseWriter, r *http.Request) error {
		id, err := l.pathDevice(r)
		if err != nil {
			return err
		}
		switch err := l.Reset(r.Context(), id); {
		case errors.Is(err, store.ErrNotFound):
			return notFound("traffic plan not configured")
		case errors.Is(err, ErrNotResettable):
			return api.Error(http.StatusConflict, "conflict", "monthly cycles follow the calendar and cannot be reset; use calibrate instead")
		case err != nil:
			return err
		}
		audit(r, "traffic.reset", id, map[string]any{})
		return l.writeStatus(w, r, id)
	})

	s.Handle("GET /api/v1/devices/{id}/traffic/history", auth.RoleViewer, l.handleHistory)
}

// pathDevice parses {id} and makes sure the device exists.
func (l *Ledger) pathDevice(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, badRequest("invalid device id")
	}
	if _, err := l.st.GetDevice(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return 0, notFound("device not found")
		}
		return 0, err
	}
	return id, nil
}

func (l *Ledger) writeStatus(w http.ResponseWriter, r *http.Request, deviceID int64) error {
	s, err := l.Status(r.Context(), deviceID)
	if errors.Is(err, store.ErrNotFound) {
		api.WriteJSON(w, http.StatusOK, statusJSON{Configured: false})
		return nil
	}
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, toStatusJSON(s))
	return nil
}

func (l *Ledger) handleHistory(w http.ResponseWriter, r *http.Request) error {
	id, err := l.pathDevice(r)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	limit := 50
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return badRequest("limit must be a positive integer")
		}
		limit = min(n, 200)
	}
	var before int64
	if v := q.Get("cursor"); v != "" {
		before, err = strconv.ParseInt(v, 10, 64)
		if err != nil || before <= 0 {
			return badRequest("invalid cursor")
		}
	}

	out := historyJSON{Items: []cycleJSON{}}
	p, err := l.st.GetTrafficPlan(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		api.WriteJSON(w, http.StatusOK, out)
		return nil
	}
	if err != nil {
		return err
	}
	rows, err := l.st.ListTrafficUsage(r.Context(), id, before, limit+1)
	if err != nil {
		return err
	}
	if len(rows) > limit {
		rows = rows[:limit]
		next := strconv.FormatInt(rows[limit-1].CycleStart, 10)
		out.NextCursor = &next
	}
	// A cycle ends where the next newer one starts. For the newest row there is
	// no newer one, so its end is the scheduled end of its cycle (none for manual).
	newerStart := before
	for i := range rows {
		u := &rows[i]
		var end *int64
		if newerStart > 0 {
			v := newerStart
			end = &v
		} else if v, ok := CycleEndMS(p, u.CycleStart); ok {
			end = &v
		}
		out.Items = append(out.Items, toCycleJSON(p.Direction, u, end))
		newerStart = u.CycleStart
	}
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}
```

- [ ] **Step 4: 在 `serve` 里注册路由**

在 `hub/cmd/ovp-hub/serve.go` 的 `(*app).serve` 里，把 Task 5 Step 5 留下的注释行 `// traffic:routes - Task 7 registers the traffic routes here.` 替换为下面一行（`a.api` 是第 1 期计划 4 在 `// wire:api` 处创建的 `*api.Server`；`ledger` 是 Task 5 Step 5 创建的变量；路由在 `listenAndServe` 之前注册）：

```go
	ledger.RegisterRoutes(a.api)
```

- [ ] **Step 5: 运行，确认通过**

Run: `go test ./hub/traffic/ -v`
Expected: `TestTrafficRoutesFlowAndContract`、`TestTrafficRoutesRoles`、`TestTrafficRoutesValidation`、`TestTrafficPutKeepsAnchorForSameCycleKind` 与此前的全部测试 `PASS`。

排查提示：
- `hubtest: ... the path is not described in proto/openapi.yaml`：Task 6 Step 1 的路径没有写进去，或与文件里其他路径的写法不一致（必须是完整的 `/api/v1/...`）。
- `hubtest: ... the response violates proto/openapi.yaml`：响应体与 Task 6 的结构不一致。`Do` 用 `t.Errorf` 报告后仍返回响应，同一个测试里可能连着出现几条；先修第一条。
- `unknown field` 用例返回的不是 400：`api.DecodeJSON` 的错误没有被 `Handle` 映射成 400——按第 1 期其他处理函数的做法包装（例如它们若写成 `return badRequest(err.Error())`，这里照做）。
- 401/403 用例的契约校验失败：第 1 期的错误响应体与第 1 期规格第 11 节的格式不一致，回头修第 1 期。

Run: `go build -tags nowebui ./... && go test -tags nowebui ./hub/...`
Expected: 全部 `ok`。若第 1 期有 OpenAPI 校验脚本（`grep -n openapi .github/workflows/ci.yml`），也运行它，期望通过。

- [ ] **Step 6: 提交**

```bash
git add hub/traffic/routes.go hub/traffic/routes_test.go hub/cmd/ovp-hub
git commit -m "feat(traffic): REST routes for plan, calibration, reset and history"
```

---

### Task 8: v0.3 默认规则种子与慢指标的无数据窗口

本任务做两件事：

1. **种子。** 规格 7.1、7.2 新增 7 条默认全局规则，其中 `traffic.quota_pct` 有两条（> 80 warning、> 95 critical）。第 1 期规格 9.1 规定：对每台设备、每种 `(kind, metric)`，取最具体的作用域层级（`device` > `group` > `global`）上的**全部**启用规则，各自独立求值。所以第 1 期的引擎本来就让这两条同时生效，**本任务不改规则选择逻辑**，只用一个黑盒测试确认（Task 0 的 A11）。
2. **无数据窗口（第 2 期规格 7.2.1）。** 第 1 期把「最新值超过 `3 × 上报间隔` 未更新」视为无数据，不触发也不恢复。`smart.*`（30 分钟采一次）这类慢指标按此规则永远是无数据，上面种下的 `smart.health`、`pool.health`、`svc.failed` 规则不会触发。本任务把窗口改为 `3 × max(上报间隔, metrics.ExpectedInterval(metric))`。

`pickMostSpecific` 是本任务产出的通用作用域选择函数，供 Task 9 的升级器按告警找回它的规则；它实现的就是 9.1 的层级选择，但**不**用来替换第 1 期引擎里已有的选择逻辑。

**Files:**
- Create: `hub/alert/scope.go`、`hub/alert/scope_test.go`
- Create: `hub/alert/seed_v2.go`、`hub/alert/seed_v2_test.go`
- Create: `hub/alert/p2_03_env_test.go`（包 `alert_test` 的测试环境，Task 10、13 复用）
- Create: `hub/alert/seed_v2_blackbox_test.go`
- Create: `hub/alert/nodata.go`、`hub/alert/nodata_test.go`
- Create: `hub/alert/nodata_blackbox_test.go`
- Modify: `hub/alert/` 中的引擎文件（定位记录 **L3**、**L4**）

**Interfaces:**
- Consumes:
  - `metrics.ExpectedInterval(name string) time.Duration`（包 `github.com/tsix2019/omniviewplus/proto/metrics`，计划 1 建立）：返回该指标的预期更新间隔，0 表示跟随上报间隔。按前缀取值：`smart.` 30 分钟；`pool.`、`svc.` 5 分钟；`pkg.` 6 小时；`traffic.` 1 分钟；其他 0。
  - 第 1 期引擎的无数据判定（定位记录 **L4**）：对 `metric` 规则，最新值的时间戳早于 `now − 3 × 上报间隔` 时既不触发也不恢复。
  - 引擎的上报间隔在没有调用 `(*Engine).SetReportInterval` 时是 30 秒（第 1 期计划 5；Task 0 Step 1 核对），`hub/hubtest` 的接入层也固定用 30 秒；引擎每 10 秒求值一次（第 1 期规格 9.2）。
  - `(*store.Store).Write(ctx, func(tx *sql.Tx) error) error`、`(*store.Store).Reader() *sql.DB`、`store.Open`、`(*store.Store).CreateDevice`、`(*store.Store).TouchDevice(id int64, tsMS int64)`、`(*store.Store).AppendSamples([]store.SamplePoint)`、`(*store.Store).Flush(ctx) error`。
  - 表 `alert_rules`（第 1 期规格 8.3 的列）、`settings(key TEXT PRIMARY KEY, value TEXT NOT NULL)`、`alerts`。
  - `clock.Clock`。
  - 共享路由测试装配包 `hub/hubtest`（第 1 期计划 4 建立，第 1 期规格 19.3）：`hubtest.New(t testing.TB, tweak ...func(*config.Config)) *hubtest.Env`，字段 `Env.Server *api.Server`、`Env.Store`、`Env.Clock *clock.Fake`、`Env.Bus`、`Env.Secret *secret.Box`、`Env.Ingest`。它**不**装配告警引擎，也没有建设备和轮询的辅助函数——这些由本任务的 `p2_03_env_test.go` 在包 `alert_test` 里补上。
  - `notify.NewDispatcher(st, box, clk) *notify.Dispatcher`、`(*notify.Dispatcher).Close()`（第 1 期计划 5）、`alert.NewEngine(st, ing, n, bus, clk, publicURL string) *alert.Engine`、`(*alert.Engine).RegisterRoutes(s *api.Server)`、`(*alert.Engine).Run(ctx)`（`ctx` 取消后返回）。
- Produces（包 `alert_test`，文件 `hub/alert/p2_03_env_test.go`；只是本包的测试辅助，不进入 `hub/hubtest`）：

```go
// p2Env is the shared hubtest environment plus a running alert engine.
type p2Env struct {
	*hubtest.Env                 // Server, Store, Clock, Do, DoRaw, ...
	Ctx          context.Context // cancelled at test cleanup, before the store closes
}

// newP2Env builds hubtest.New(t), registers the alert routes on env.Server and
// starts the engine. The engine seeds the default rules when it starts.
func newP2Env(t *testing.T) *p2Env
// CreateDevice inserts a device through the store and returns its id.
func (e *p2Env) CreateDevice(name string) int64
// Eventually polls cond (every 2ms, up to 5s of real time) and fails the test if it never holds.
func (e *p2Env) Eventually(what string, cond func() bool)
```

- Produces（包 `alert`）：

```go
// pickMostSpecific returns the rules that apply to a device at the most specific
// scope level that has any: device, then the device's group, then global.
// The relative order of rules is preserved.
func pickMostSpecific[R any](rules []R, scope func(R) (scopeType, scopeValue string), deviceID int64, group string) []R

// SeedRulesV2 inserts the v0.3 default global rules exactly once per database.
func SeedRulesV2(ctx context.Context, st *store.Store, clk clock.Clock) error

// noDataWindow is how old the latest value of a metric may be before the engine
// treats the series as having no data: 3 × max(report, metrics.ExpectedInterval(metric)).
func noDataWindow(report time.Duration, metric string) time.Duration
```

种子规则（全部 `scope_type='global'`、`kind='metric'`、`label='*'`、`repeat_sec=1800`、`channel_ids='[]'`、`enabled=1`）：

| name | metric | op | threshold | recover_threshold | duration_sec | severity |
|---|---|---|---|---|---|---|
| Traffic quota above 80% | `traffic.quota_pct` | `>` | 80 | NULL | 0 | warning |
| Traffic quota above 95% | `traffic.quota_pct` | `>` | 95 | NULL | 0 | critical |
| Service expires within 7 days | `traffic.days_left` | `<` | 7 | NULL | 0 | warning |
| Disk SMART health failed | `smart.health` | `<` | 1 | NULL | 0 | critical |
| Storage pool degraded | `pool.health` | `>` | 0 | NULL | 0 | critical |
| Failed system services | `svc.failed` | `>` | 0 | NULL | 300 | warning |
| Temperature high | `temp.celsius` | `>` | 85 | 80 | 300 | warning |

规格没有给流量规则和 `pool.health` 的持续时间，这里取 0（派生指标本身已是低频更新）。规则名用英文，与第 1 期计划 5 `defaultRules` 的写法一致（`Device offline`、`High CPU usage`、`Disk almost full` 等）。

种子标记：`settings` 表的键 `seed.rules.v2`（值为写入时的 Unix 毫秒）。逻辑在一个写事务内：

1. 标记已存在 → 什么都不做。这保证用户之后编辑或删除这些规则都不会被恢复或覆盖。
2. 否则，对每条种子规则：若已存在同一 `metric` 的 `global` + `metric` 规则（用户在升级前自己建的）→ 跳过该 `metric` 的全部种子规则；否则插入。
3. 写入标记。

以后再追加默认规则时用新的键（`seed.rules.v3`…），不改动已有键的含义。

- [ ] **Step 1: 写 `pickMostSpecific` 的失败测试**

`hub/alert/scope_test.go`：

```go
package alert

import (
	"reflect"
	"testing"
)

func TestPickMostSpecific(t *testing.T) {
	type rule struct {
		id         int
		typ, value string
	}
	scope := func(r rule) (string, string) { return r.typ, r.value }
	all := []rule{
		{1, "global", ""},
		{2, "global", ""},
		{3, "group", "edge"},
		{4, "group", "core"},
		{5, "device", "7"},
		{6, "device", "8"},
		{7, "device", "7"},
	}
	ids := func(rs []rule) []int {
		out := []int{}
		for _, r := range rs {
			out = append(out, r.id)
		}
		return out
	}
	cases := []struct {
		name     string
		rules    []rule
		deviceID int64
		group    string
		want     []int
	}{
		{"device level wins, all device rules kept", all, 7, "edge", []int{5, 7}},
		{"group level when no device rule", all, 9, "edge", []int{3}},
		{"global level when nothing more specific", all, 9, "lab", []int{1, 2}},
		{"empty group never matches a group rule", append([]rule{{8, "group", ""}}, all[:2]...), 9, "", []int{1, 2}},
		{"no rules", nil, 7, "edge", []int{}},
		{"only foreign device rules", all[5:6], 7, "edge", []int{}},
		{"no device (id 0) never matches a device rule", append([]rule{{9, "device", "0"}}, all[:2]...), 0, "", []int{1, 2}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ids(pickMostSpecific(c.rules, scope, c.deviceID, c.group))
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
}
```

Run: `go test ./hub/alert/ -run TestPickMostSpecific -v`
Expected: 编译失败，`undefined: pickMostSpecific`。

- [ ] **Step 2: 实现 `pickMostSpecific`**

`hub/alert/scope.go`：

```go
package alert

import "strconv"

// pickMostSpecific returns the rules that apply to a device at the most specific
// scope level that has any: device, then the device's group, then global.
// All rules of that level are returned, in their original order, so several
// rules on the same metric (e.g. a warning and a critical threshold) can coexist.
// deviceID 0 means "no device" (an alert whose device_id is NULL): then no
// device rule matches, and with an empty group only global rules are returned.
func pickMostSpecific[R any](rules []R, scope func(R) (scopeType, scopeValue string), deviceID int64, group string) []R {
	var device, grp, global []R
	id := strconv.FormatInt(deviceID, 10)
	for _, r := range rules {
		typ, value := scope(r)
		switch {
		case typ == "device" && deviceID != 0 && value == id:
			device = append(device, r)
		case typ == "group" && group != "" && value == group:
			grp = append(grp, r)
		case typ == "global":
			global = append(global, r)
		}
	}
	switch {
	case len(device) > 0:
		return device
	case len(grp) > 0:
		return grp
	default:
		return global
	}
}
```

Run: `go test ./hub/alert/ -run TestPickMostSpecific -v`
Expected: 7 个子测试 `PASS`。

- [ ] **Step 3: 写种子的失败测试**

`hub/alert/seed_v2_test.go`：

```go
package alert

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

func newP2Store(t *testing.T) (*store.Store, *clock.Fake) {
	t.Helper()
	clk := clock.NewFake(time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC))
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st, clk
}

func p2ExecSQL(t *testing.T, st *store.Store, q string, args ...any) int64 {
	t.Helper()
	var id int64
	err := st.Write(context.Background(), func(tx *sql.Tx) error {
		res, err := tx.Exec(q, args...)
		if err != nil {
			return err
		}
		id, _ = res.LastInsertId()
		return nil
	})
	if err != nil {
		t.Fatalf("exec %q: %v", q, err)
	}
	return id
}

const v2Metrics = `('traffic.quota_pct','traffic.days_left','smart.health','pool.health','svc.failed','temp.celsius')`

func countV2Rules(t *testing.T, st *store.Store, where string, args ...any) int {
	t.Helper()
	var n int
	q := `SELECT COUNT(*) FROM alert_rules WHERE metric IN ` + v2Metrics
	if where != "" {
		q += " AND " + where
	}
	if err := st.Reader().QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSeedRulesV2InsertsOnce(t *testing.T) {
	ctx := context.Background()
	st, clk := newP2Store(t)

	for i := 0; i < 2; i++ { // the second call must be a no-op
		if err := SeedRulesV2(ctx, st, clk); err != nil {
			t.Fatal(err)
		}
	}
	if n := countV2Rules(t, st, ""); n != 7 {
		t.Fatalf("%d seeded rules, want 7", n)
	}
	if n := countV2Rules(t, st, `scope_type = 'global' AND scope_value = '' AND kind = 'metric' AND label = '*'
		AND repeat_sec = 1800 AND channel_ids = '[]' AND enabled = 1 AND created_at = ?`, clk.Now().UnixMilli()); n != 7 {
		t.Fatalf("%d rules have the common column values, want 7", n)
	}

	type row struct {
		op        string
		threshold float64
		recover   sql.NullFloat64
		duration  int
		severity  string
	}
	want := []struct {
		metric string
		row
	}{
		{"traffic.quota_pct", row{">", 80, sql.NullFloat64{}, 0, "warning"}},
		{"traffic.quota_pct", row{">", 95, sql.NullFloat64{}, 0, "critical"}},
		{"traffic.days_left", row{"<", 7, sql.NullFloat64{}, 0, "warning"}},
		{"smart.health", row{"<", 1, sql.NullFloat64{}, 0, "critical"}},
		{"pool.health", row{">", 0, sql.NullFloat64{}, 0, "critical"}},
		{"svc.failed", row{">", 0, sql.NullFloat64{}, 300, "warning"}},
		{"temp.celsius", row{">", 85, sql.NullFloat64{Float64: 80, Valid: true}, 300, "warning"}},
	}
	for _, w := range want {
		var got row
		err := st.Reader().QueryRow(`SELECT op, threshold, recover_threshold, duration_sec, severity
			FROM alert_rules WHERE metric = ? AND severity = ?`, w.metric, w.severity).
			Scan(&got.op, &got.threshold, &got.recover, &got.duration, &got.severity)
		if err != nil {
			t.Fatalf("%s/%s: %v", w.metric, w.severity, err)
		}
		if got != w.row {
			t.Errorf("%s: got %+v, want %+v", w.metric, got, w.row)
		}
	}

	if v, ok, err := st.GetSetting(ctx, "seed.rules.v2"); err != nil || !ok || v == "" {
		t.Fatalf("marker = (%q, %v, %v)", v, ok, err)
	}
}

func TestSeedRulesV2NeverRestoresUserChanges(t *testing.T) {
	ctx := context.Background()
	st, clk := newP2Store(t)
	if err := SeedRulesV2(ctx, st, clk); err != nil {
		t.Fatal(err)
	}

	p2ExecSQL(t, st, `UPDATE alert_rules SET threshold = 70, enabled = 0 WHERE metric = 'temp.celsius'`)
	p2ExecSQL(t, st, `DELETE FROM alert_rules WHERE metric = 'pool.health'`)
	p2ExecSQL(t, st, `DELETE FROM alert_rules WHERE metric = 'traffic.quota_pct' AND severity = 'critical'`)

	if err := SeedRulesV2(ctx, st, clk); err != nil {
		t.Fatal(err)
	}
	if n := countV2Rules(t, st, ""); n != 5 {
		t.Fatalf("%d rules after re-seed, want 5 (deleted rules must stay deleted)", n)
	}
	if n := countV2Rules(t, st, `metric = 'temp.celsius' AND threshold = 70 AND enabled = 0`); n != 1 {
		t.Fatal("edited rule was overwritten")
	}
}

func TestSeedRulesV2SkipsMetricsTheUserAlreadyCovers(t *testing.T) {
	ctx := context.Background()
	st, clk := newP2Store(t)

	// Rules created by the user before upgrading to v0.3.
	p2ExecSQL(t, st, `INSERT INTO alert_rules (name, scope_type, kind, metric, threshold, created_at)
		VALUES ('my temp', 'global', 'metric', 'temp.celsius', 60, 1)`)
	p2ExecSQL(t, st, `INSERT INTO alert_rules (name, scope_type, kind, metric, threshold, created_at)
		VALUES ('my quota', 'global', 'metric', 'traffic.quota_pct', 50, 1)`)
	// A device-scoped rule does not count as covering the metric globally.
	p2ExecSQL(t, st, `INSERT INTO alert_rules (name, scope_type, scope_value, kind, metric, threshold, created_at)
		VALUES ('one box', 'device', '1', 'metric', 'svc.failed', 3, 1)`)

	if err := SeedRulesV2(ctx, st, clk); err != nil {
		t.Fatal(err)
	}
	if n := countV2Rules(t, st, `metric = 'temp.celsius'`); n != 1 {
		t.Errorf("%d temp.celsius rules, want only the user's", n)
	}
	if n := countV2Rules(t, st, `metric = 'traffic.quota_pct'`); n != 1 {
		t.Errorf("%d traffic.quota_pct rules, want only the user's (both seed rules skipped)", n)
	}
	if n := countV2Rules(t, st, `metric = 'svc.failed' AND scope_type = 'global'`); n != 1 {
		t.Errorf("%d global svc.failed rules, want 1 seeded", n)
	}
	if n := countV2Rules(t, st, `metric IN ('traffic.days_left','smart.health','pool.health')`); n != 3 {
		t.Errorf("%d of the uncovered metrics seeded, want 3", n)
	}
}
```

Run: `go test ./hub/alert/ -run TestSeedRulesV2 -v`
Expected: 编译失败，`undefined: SeedRulesV2`。

- [ ] **Step 4: 实现种子**

`hub/alert/seed_v2.go`：

```go
package alert

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// seedRulesV2Key marks that the v0.3 default rules were offered to this database.
// Later seed sets must use a new key (seed.rules.v3, ...) and never reuse this one.
const seedRulesV2Key = "seed.rules.v2"

type seedRule struct {
	name        string
	metric      string
	op          string
	threshold   float64
	recoverAt   *float64 // nil = same as threshold
	durationSec int
	severity    string
}

func seedRulesV2() []seedRule {
	tempRecover := 80.0
	return []seedRule{
		{"Traffic quota above 80%", "traffic.quota_pct", ">", 80, nil, 0, "warning"},
		{"Traffic quota above 95%", "traffic.quota_pct", ">", 95, nil, 0, "critical"},
		{"Service expires within 7 days", "traffic.days_left", "<", 7, nil, 0, "warning"},
		{"Disk SMART health failed", "smart.health", "<", 1, nil, 0, "critical"},
		{"Storage pool degraded", "pool.health", ">", 0, nil, 0, "critical"},
		{"Failed system services", "svc.failed", ">", 0, nil, 300, "warning"},
		{"Temperature high", "temp.celsius", ">", 85, &tempRecover, 300, "warning"},
	}
}

// SeedRulesV2 inserts the v0.3 default global rules exactly once per database.
// Once the marker is written, rules the user edits or deletes are never restored.
// A metric that already has a global rule (created by the user before the
// upgrade) is skipped, so no duplicate thresholds appear.
func SeedRulesV2(ctx context.Context, st *store.Store, clk clock.Clock) error {
	now := clk.Now().UnixMilli()
	return st.Write(ctx, func(tx *sql.Tx) error {
		var marker string
		err := tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, seedRulesV2Key).Scan(&marker)
		if err == nil {
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		covered := map[string]bool{}
		rows, err := tx.QueryContext(ctx, `SELECT DISTINCT metric FROM alert_rules WHERE scope_type = 'global' AND kind = 'metric'`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var m string
			if err := rows.Scan(&m); err != nil {
				rows.Close()
				return err
			}
			covered[m] = true
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()

		for _, r := range seedRulesV2() {
			if covered[r.metric] {
				continue
			}
			var recoverAt any
			if r.recoverAt != nil {
				recoverAt = *r.recoverAt
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO alert_rules
				(name, scope_type, scope_value, kind, metric, label, op, threshold, recover_threshold,
				 duration_sec, severity, repeat_sec, channel_ids, enabled, created_at)
				VALUES (?, 'global', '', 'metric', ?, '*', ?, ?, ?, ?, ?, 1800, '[]', 1, ?)`,
				r.name, r.metric, r.op, r.threshold, recoverAt, r.durationSec, r.severity, now); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)`,
			seedRulesV2Key, strconv.FormatInt(now, 10))
		return err
	})
}
```

Run: `go test ./hub/alert/ -run 'TestSeedRulesV2|TestPickMostSpecific' -v`
Expected: 全部 `PASS`。

- [ ] **Step 5: 写引擎层面的黑盒失败测试**

先建本包黑盒测试共用的环境。`hub/hubtest` 提供真实存储、假时钟、接口服务和按角色发请求，但不装配告警引擎，也没有建设备和轮询的辅助函数；规格 19.3 不允许往 `hubtest` 里加符号，所以它们放在这里。

`hub/alert/p2_03_env_test.go`：

```go
package alert_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/alert"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/notify"
)

// p2Env is the shared route-test environment (hub/hubtest) plus what the
// black-box tests of this package need on top of it: a running alert engine
// with its routes, a context, a device helper and a bounded poll.
type p2Env struct {
	*hubtest.Env
	Ctx context.Context // cancelled at test cleanup, before the store closes

	t       *testing.T
	devices int
}

// newP2Env builds hubtest.New(t), registers the alert routes on env.Server and
// starts the engine. The engine's report interval stays at its default of
// 30 seconds, the same value hubtest gives the ingest hub.
func newP2Env(t *testing.T) *p2Env {
	t.Helper()
	h := hubtest.New(t)
	ctx, cancel := context.WithCancel(context.Background())

	disp := notify.NewDispatcher(h.Store, h.Secret, h.Clock)
	eng := alert.NewEngine(h.Store, h.Ingest, disp, h.Bus, h.Clock, "")
	// Routes may be registered on h.Server until the first request is sent.
	eng.RegisterRoutes(h.Server)

	done := make(chan struct{})
	go func() {
		defer close(done)
		eng.Run(ctx)
	}()
	// Registered after hubtest's own cleanups, so it runs before the store closes.
	t.Cleanup(func() {
		cancel()
		<-done
		disp.Close()
	})
	return &p2Env{Env: h, Ctx: ctx, t: t}
}

// CreateDevice inserts a device through the store and returns its id.
func (e *p2Env) CreateDevice(name string) int64 {
	e.t.Helper()
	e.devices++
	id, err := e.Store.CreateDevice(e.Ctx, name, "", fmt.Sprintf("p2-03-token-hash-%d", e.devices), "")
	if err != nil {
		e.t.Fatalf("create device %s: %v", name, err)
	}
	return id
}

// Eventually polls cond (every 2ms, up to 5s of real time) and fails the test
// if it never holds. Use it only to wait for a goroutine that is driven by the
// fake clock; it is a bounded poll, not a fixed sleep.
func (e *p2Env) Eventually(what string, cond func() bool) {
	e.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			e.t.Fatalf("condition not met within 5s: %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}
```

`hub/alert/seed_v2_blackbox_test.go`：

```go
package alert_test

import (
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// At 96% quota both seeded global rules (warning > 80, critical > 95) must fire.
// This proves three things at once: the engine seeds the v0.3 rules at startup,
// it evaluates every rule of the most specific scope level (phase-1 spec 9.1),
// and hub-written derived metrics are evaluated like agent metrics.
func TestSeededQuotaRulesBothFire(t *testing.T) {
	env := newP2Env(t)
	dev := env.CreateDevice("vps-1")

	firing := func() (warning, critical int) {
		rows, err := env.Store.Reader().Query(
			`SELECT severity FROM alerts WHERE device_id = ? AND kind = 'metric' AND resolved_at IS NULL`, dev)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var sev string
			if err := rows.Scan(&sev); err != nil {
				t.Fatal(err)
			}
			switch sev {
			case "warning":
				warning++
			case "critical":
				critical++
			}
		}
		return warning, critical
	}

	env.Eventually("one warning and one critical quota alert firing", func() bool {
		// Each round: move the fake clock one evaluation period ahead and refresh
		// the sample so it never counts as stale.
		env.Clock.Advance(10 * time.Second)
		now := env.Clock.Now().UnixMilli()
		env.Store.TouchDevice(dev, now)
		env.Store.AppendSamples([]store.SamplePoint{{DeviceID: dev, Metric: "traffic.quota_pct", TS: now, Value: 96}})
		if err := env.Store.Flush(env.Ctx); err != nil {
			t.Fatal(err)
		}
		w, c := firing()
		return w == 1 && c == 1
	})
}
```

Run: `go test ./hub/alert/ -run TestSeededQuotaRulesBothFire -v`
Expected: FAIL，`condition not met within 5s: one warning and one critical quota alert firing`（引擎还没有调用种子）。

- [ ] **Step 6: 把种子接入引擎**

调用点（**L3**）是第 1 期计划 5 Task 12 的 `(*Engine).load`：它先调用 `seedDefaultRules(ctx, e.st, e.clk.Now().UnixMilli())`（只在 settings 里没有 `alert.defaults_seeded` 且规则表为空时写入），再用 `ListFiringAlerts` 恢复进行中的告警；`Run` 启动时调用它，失败时每个 `tick` 重试。本种子必须在第 1 期种子**之后**（第 1 期的种子以「规则表为空」为条件，先跑本种子会让它不再执行）、在恢复告警与首次求值**之前**。把 `hub/alert/engine.go` 里的 `load` 整个替换为（只多了 `SeedRulesV2` 那一段；`SeedRulesV2` 有自己的完成标记，重试时重复调用无副作用）：

```go
// load writes the default rules (first start only), then the v0.3 default
// rules (once), and rebuilds the firing states from the unresolved rows of the
// alerts table.
func (e *Engine) load(ctx context.Context) error {
	if err := seedDefaultRules(ctx, e.st, e.clk.Now().UnixMilli()); err != nil {
		return err
	}
	if err := SeedRulesV2(ctx, e.st, e.clk); err != nil {
		slog.Error("alert: seeding v0.3 default rules failed", "err", err)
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
```

（`load` 所在文件以 `grep -n "func (e \*Engine) load" hub/alert/*.go` 为准；第 1 期计划 5 写在引擎主文件里。）

Run: `go test ./hub/alert/ -run TestSeededQuotaRulesBothFire -v`
Expected: `PASS`。第 1 期的引擎按规格 9.1 对同一层级的两条规则分别求值，接上种子后两条告警都会触发。

若仍然 FAIL 且只有一条告警在触发：这是第 1 期引擎不符合规格 9.1 的缺陷。**停下，回到第 1 期修正引擎的规则选择**（让最具体层级上的全部启用规则各自求值），不要在本任务里另写一套选择逻辑。

- [ ] **Step 7: 写 `noDataWindow` 的失败测试**

`hub/alert/nodata_test.go`：

```go
package alert

import (
	"testing"
	"time"
)

func TestNoDataWindow(t *testing.T) {
	const report = 30 * time.Second
	cases := []struct {
		metric string
		report time.Duration
		want   time.Duration
	}{
		// Ordinary metrics follow the report interval, exactly as in phase 1.
		{"cpu.usage", report, 90 * time.Second},
		{"net.rx_bytes", 5 * time.Second, 15 * time.Second},
		// Slow metrics use their expected interval (phase-2 spec 7.2.1).
		{"smart.health", report, 90 * time.Minute},
		{"pool.health", report, 15 * time.Minute},
		{"svc.failed", report, 15 * time.Minute},
		{"pkg.updates", report, 18 * time.Hour},
		{"traffic.quota_pct", report, 3 * time.Minute},
		// The larger of the two wins.
		{"traffic.quota_pct", 5 * time.Minute, 15 * time.Minute},
		{"svc.failed", 10 * time.Minute, 30 * time.Minute},
	}
	for _, c := range cases {
		if got := noDataWindow(c.report, c.metric); got != c.want {
			t.Errorf("noDataWindow(%v, %q) = %v, want %v", c.report, c.metric, got, c.want)
		}
	}
}
```

Run: `go test ./hub/alert/ -run TestNoDataWindow -v`
Expected: 编译失败，`undefined: noDataWindow`。

- [ ] **Step 8: 实现 `noDataWindow`**

`hub/alert/nodata.go`：

```go
package alert

import (
	"time"

	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// noDataWindow is how old the latest value of a metric may be before the engine
// treats the series as having no data (the rule then neither fires nor resolves).
// Phase 1 used 3 × the report interval for every metric; slow collectors
// (SMART every 30 min, pools and services every 5 min, ...) would never be
// evaluated under that rule, so the window follows the metric's expected
// update interval when that is longer (phase-2 spec 7.2.1).
func noDataWindow(report time.Duration, metric string) time.Duration {
	return 3 * max(report, metrics.ExpectedInterval(metric))
}
```

Run: `go test ./hub/alert/ -run TestNoDataWindow -v`
Expected: `PASS`。

- [ ] **Step 9: 写引擎层面的黑盒失败测试**

两个测试都用假时钟，都依赖 Step 6 种下的全局规则 `smart.health < 1`（critical，持续时间 0）。`newP2Env` 里引擎的上报间隔是默认的 30 秒，所以旧窗口是 90 秒，新窗口对 `smart.health` 是 90 分钟。

`hub/alert/nodata_blackbox_test.go`：

```go
package alert_test

import (
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// smartAlerts counts the alerts of the seeded smart.health rule for a device:
// those still firing and all of them (firing or resolved).
func smartAlerts(t *testing.T, env *p2Env, dev int64) (firing, total int) {
	t.Helper()
	err := env.Store.Reader().QueryRow(`SELECT
			COALESCE(SUM(a.resolved_at IS NULL), 0), COUNT(*)
		FROM alerts a JOIN alert_rules r ON r.id = a.rule_id
		WHERE a.device_id = ? AND r.metric = 'smart.health'`, dev).Scan(&firing, &total)
	if err != nil {
		t.Fatal(err)
	}
	return firing, total
}

// writeSmart stores one smart.health sample whose timestamp is `age` in the past.
func writeSmart(t *testing.T, env *p2Env, dev int64, value float64, age time.Duration) {
	t.Helper()
	env.Store.AppendSamples([]store.SamplePoint{{
		DeviceID: dev, Metric: "smart.health", Label: "sda",
		TS: env.Clock.Now().Add(-age).UnixMilli(), Value: value,
	}})
	if err := env.Store.Flush(env.Ctx); err != nil {
		t.Fatal(err)
	}
}

// A failed SMART reading that is 10 minutes old is far beyond 3 × the report
// interval (90 s) but well inside the SMART collector's 30-minute cadence, so
// the seeded rule must fire.
func TestSlowMetricFiresWithinItsExpectedInterval(t *testing.T) {
	env := newP2Env(t)
	dev := env.CreateDevice("nas-1")

	env.Eventually("smart.health < 1 fires on a 10-minute-old sample", func() bool {
		env.Clock.Advance(10 * time.Second)
		env.Store.TouchDevice(dev, env.Clock.Now().UnixMilli()) // keep the device online
		writeSmart(t, env, dev, 0, 10*time.Minute)              // always exactly 10 minutes old
		firing, _ := smartAlerts(t, env, dev)
		return firing == 1
	})
}

// A reading older than 3 × 30 minutes is still "no data": the rule must not
// fire for it. The control device proves that the engine completed at least
// two more evaluation rounds (fire, then resolve) while the stale series stayed
// untouched.
func TestTrulyStaleSlowMetricIsStillNoData(t *testing.T) {
	env := newP2Env(t)
	stale := env.CreateDevice("nas-stale")
	control := env.CreateDevice("nas-control")

	// Written once, already past the 90-minute window, and only getting older.
	writeSmart(t, env, stale, 0, 91*time.Minute)

	round := func(controlValue float64, age time.Duration) {
		env.Clock.Advance(10 * time.Second)
		now := env.Clock.Now().UnixMilli()
		env.Store.TouchDevice(stale, now)
		env.Store.TouchDevice(control, now)
		writeSmart(t, env, control, controlValue, age)
	}

	env.Eventually("control device fires", func() bool {
		round(0, 10*time.Minute)
		firing, _ := smartAlerts(t, env, control)
		return firing == 1
	})
	env.Eventually("control device resolves", func() bool {
		round(1, 0)
		firing, total := smartAlerts(t, env, control)
		return firing == 0 && total == 1
	})

	if _, total := smartAlerts(t, env, stale); total != 0 {
		t.Fatalf("%d alerts for a series with no data for over 90 minutes, want 0", total)
	}
}
```

Run: `go test ./hub/alert/ -run 'TestSlowMetricFires|TestTrulyStale' -v`
Expected: 两个测试都 FAIL，报 `condition not met within 5s`——前一个停在 `smart.health < 1 fires on a 10-minute-old sample`，后一个停在 `control device fires`：引擎仍用 90 秒的窗口，10 分钟前的读数被当成无数据。

- [ ] **Step 10: 让引擎使用 `noDataWindow`**

无数据判定（**L4**）在第 1 期计划 5 Task 13 的 `hub/alert/eval.go` 的 `(*Engine).evalMetric(ctx, nowMS, dev, r, sil, live)` 里：上报间隔存在引擎字段 `e.reportInterval`（`time.Duration`，默认 30 秒，`SetReportInterval` 可改），判定是

```go
	staleMS := (3 * e.reportInterval).Milliseconds()
	for _, l := range series {
		…
		if nowMS-l.TS > staleMS {
			continue // no data: neither fire nor resolve
		}
```

只把 `staleMS` 那一行替换为下面这行（规则的指标名是 `r.Metric`），循环与 `>` 比较、跳过时既不触发也不恢复的行为一律不动：

```go
	staleMS := noDataWindow(e.reportInterval, r.Metric).Milliseconds()
```

只对 `kind == "metric"` 的规则有此判定；`offline` 与 `probe` 规则不读指标，不受影响。

Run: `go test ./hub/alert/ -run 'TestSlowMetricFires|TestTrulyStale|TestSeededQuotaRulesBothFire|TestNoDataWindow' -v`
Expected: 四个测试都 `PASS`。

Run: `go test ./hub/alert/`
Expected: `ok`。第 1 期关于无数据的测试（普通指标超过 90 秒不触发也不恢复）必须原样通过——`ExpectedInterval` 对普通指标返回 0，窗口不变。若有第 1 期测试失败，说明改动波及了普通指标，回头检查。

- [ ] **Step 11: 提交**

```bash
git add hub/alert
git commit -m "feat(alert): seed v0.3 default rules once; no-data window follows the metric's expected interval"
```

---

### Task 9: 告警升级的存储与升级器

**Files:**
- Create: `hub/store/escalation.go`、`hub/store/escalation_test.go`
- Create: `hub/alert/escalate.go`、`hub/alert/escalate_test.go`

**Interfaces:**
- Consumes:
  - 列 `alert_rules.escalate_after_sec`、`alert_rules.escalate_channel_ids`、`alerts.escalated_at`（Task 1）；表 `alert_rules`、`alerts`、`devices`（`devices.grp` 是分组列）。`alerts.device_id` 可以为 NULL（Task 1 重建了该表）。
  - `(*store.Store).Reader()`、`Write`、`store.ErrNotFound`、`store.Open`、`CreateDevice`。
  - `notify.Message{Event, Severity, Title, Body, Device, URL string; At time.Time}`。
  - `clock.Clock`（`Now()`、`NewTicker(d) clock.Ticker`）、`clock.NewFake`、`(*clock.Fake).Advance`。
  - `pickMostSpecific[R any](rules []R, scope func(R) (string, string), deviceID int64, group string) []R`（Task 8）。
  - 测试辅助 `newP2Store(t) (*store.Store, *clock.Fake)`、`p2ExecSQL(t, st, q string, args ...any) int64`（Task 8 的 `hub/alert/seed_v2_test.go`，同一个包）。
- Produces（包 `store`）：

```go
// EscalationCandidate is a firing alert that is neither acknowledged nor escalated yet.
type EscalationCandidate struct {
	AlertID     int64
	RuleID      int64 // 0 when the alert row has no rule_id
	DeviceID    int64  // 0 when the alert has no device (alerts.device_id IS NULL)
	DeviceName  string // "" when there is no device
	DeviceGroup string // "" when there is no device or the device has no group
	Key         string // dedup key of the alert; "probe:<probe id>" for probe alerts
	Kind        string // offline | metric | probe
	Severity    string
	Title       string
	Detail      string
	FiredAt     int64 // Unix ms
}

// EscalationRule is the part of an enabled alert rule the escalator needs.
type EscalationRule struct {
	ID         int64
	ScopeType  string
	ScopeValue string
	Kind       string
	Metric     string
	AfterSec   int64   // escalate_after_sec; 0 = never escalate
	ChannelIDs []int64 // escalate_channel_ids; never nil
}

// RuleEscalation is the escalation setting of one rule.
type RuleEscalation struct {
	AfterSec   int64
	ChannelIDs []int64 // never nil when read from the store
}

func (s *Store) ListEscalationCandidates(ctx context.Context) ([]EscalationCandidate, error) // ordered by alert id
func (s *Store) ListEscalationRules(ctx context.Context) ([]EscalationRule, error)           // enabled rules, ordered by id
// MarkAlertEscalated sets escalated_at unless the alert was resolved, acknowledged
// or escalated in the meantime; it reports whether the row was updated.
func (s *Store) MarkAlertEscalated(ctx context.Context, alertID, atMS int64) (bool, error)
func (s *Store) SetRuleEscalation(ctx context.Context, ruleID int64, e RuleEscalation) error // ErrNotFound for an unknown rule
func (s *Store) RuleEscalations(ctx context.Context) (map[int64]RuleEscalation, error)       // every rule id is present
```

- Produces（包 `alert`，未导出，供 Task 10 接入引擎）：

```go
type escalationSender interface {
	Send(channelIDs []int64, msg notify.Message) // implemented by *notify.Dispatcher
}

type escalator struct {
	// silenced reports whether notifications for the alert's device or probe are
	// currently silenced. nil means "never silenced". Set by the engine (Task 10),
	// which answers with the package function
	// silenced(silences, dev, probeID int64, now time.Time).
	// deviceID 0 means "alert without a device": device and group silences cannot
	// apply. probeID is 0 unless the alert is a probe alert.
	silenced func(ctx context.Context, deviceID, probeID int64) bool
	// other fields unexported
}

func newEscalator(st *store.Store, n escalationSender, clk clock.Clock, publicURL string) *escalator
func (x *escalator) tick(ctx context.Context) error // one pass
func (x *escalator) run(ctx context.Context)        // tick every 10 seconds until ctx is cancelled
```

行为（规格 7.3 加上「规格澄清」第 6 条）：

- 每 10 秒一轮（与引擎求值周期相同）。候选是「进行中、未确认、未升级过」的告警。
- 告警对应的规则：`alerts.rule_id` 非空时就是那条规则（规则已被禁用或删除则不升级）；为空时（探测自身触发等）取同 `kind`、`metric=''` 的启用规则中对该设备最具体的一条。
- 规则的 `escalate_after_sec > 0` 且 `now − fired_at ≥ escalate_after_sec × 1000` 时升级。
- 设备处于静默时本轮跳过且**不**标记；静默结束后若仍在触发且未确认，下一轮照常升级。静默判断带上探测 ID：探测告警（`kind='probe'`，去重键 `probe:<probe_id>`，第 1 期计划 5）传该探测的 ID，这样计划 2 的探测范围静默也能拦住升级；其他告警传 0。
- **没有所属设备的告警**（`alerts.device_id` 为 NULL，迁移 3 之后允许；由服务端执行的探测产生）：`DeviceID` 读作 0，`DeviceName`、`DeviceGroup` 为空串。这类告警照常升级——静默判断以设备 ID 0 调用（语义：设备与分组范围的静默对它不生效，只有全局静默和针对该探测的静默生效），通知的 `Device` 为空串；`rule_id` 为空时只有 `global` 规则能匹配。
- 先写库（`escalated_at`），写成功且确实更新了一行才发通知，因此每个告警最多升级一次，重启后也不会重发。
- 通知：`Event="escalated"`，`Severity`、`Title` 取自告警，`Body` 为告警详情加一行 `Firing for <时长> and not acknowledged.`，`Device` 为设备名，`URL` 为 `<public_url>/alerts`（`public_url` 为空时为空）。发往规则的 `escalate_channel_ids`；该数组为空时沿用第 1 期「空数组表示全部启用的渠道」的约定。

- [ ] **Step 1: 写存储层的失败测试**

`hub/store/escalation_test.go`：

```go
package store_test

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/store"
)

func escExec(t *testing.T, st *store.Store, q string, args ...any) int64 {
	t.Helper()
	var id int64
	err := st.Write(context.Background(), func(tx *sql.Tx) error {
		res, err := tx.Exec(q, args...)
		if err != nil {
			return err
		}
		id, _ = res.LastInsertId()
		return nil
	})
	if err != nil {
		t.Fatalf("exec %q: %v", q, err)
	}
	return id
}

func TestEscalationQueries(t *testing.T) {
	ctx := context.Background()
	st, dev := newTrafficStore(t) // fresh store with one device named "vps-1"
	escExec(t, st, `UPDATE devices SET grp = 'edge' WHERE id = ?`, dev)

	// Remove whatever default rules the store or engine may have seeded.
	escExec(t, st, `DELETE FROM alert_rules`)
	r1 := escExec(t, st, `INSERT INTO alert_rules (name, scope_type, kind, metric, escalate_after_sec, escalate_channel_ids, created_at)
		VALUES ('a', 'global', 'metric', 'cpu.usage', 600, '[7,8]', 1)`)
	r2 := escExec(t, st, `INSERT INTO alert_rules (name, scope_type, scope_value, kind, created_at)
		VALUES ('b', 'group', 'edge', 'probe', 1)`)
	escExec(t, st, `INSERT INTO alert_rules (name, scope_type, kind, metric, enabled, escalate_after_sec, created_at)
		VALUES ('disabled', 'global', 'metric', 'mem.usage', 0, 60, 1)`)

	rules, err := st.ListEscalationRules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []store.EscalationRule{
		{ID: r1, ScopeType: "global", Kind: "metric", Metric: "cpu.usage", AfterSec: 600, ChannelIDs: []int64{7, 8}},
		{ID: r2, ScopeType: "group", ScopeValue: "edge", Kind: "probe", ChannelIDs: []int64{}},
	}
	if !reflect.DeepEqual(rules, want) {
		t.Fatalf("rules = %+v\nwant   %+v", rules, want)
	}

	insertAlert := func(key string, ruleID any, extraCols, extraVals string) int64 {
		return escExec(t, st, `INSERT INTO alerts (rule_id, device_id, key, kind, severity, title, detail, fired_at`+extraCols+`)
			VALUES (?, ?, ?, 'metric', 'critical', 'CPU high', 'cpu.usage = 97', 1000`+extraVals+`)`, ruleID, dev, key)
	}
	open := insertAlert("k1", r1, "", "")
	noRule := insertAlert("k2", nil, "", "")
	insertAlert("k3", r1, ", resolved_at", ", 2000")
	insertAlert("k4", r1, ", acked_by, acked_at", ", 'op', 2000")
	insertAlert("k5", r1, ", escalated_at", ", 2000")
	// An alert without a device (raised for a probe the hub runs itself).
	noDevice := escExec(t, st, `INSERT INTO alerts (rule_id, device_id, key, kind, severity, title, detail, fired_at)
		VALUES (?, NULL, 'k6', 'probe', 'warning', 'Probe down', 'timeout', 1500)`, r2)

	cands, err := st.ListEscalationCandidates(ctx)
	if err != nil {
		t.Fatal(err)
	}
	wantCands := []store.EscalationCandidate{
		{AlertID: open, RuleID: r1, DeviceID: dev, DeviceName: "vps-1", DeviceGroup: "edge", Key: "k1", Kind: "metric",
			Severity: "critical", Title: "CPU high", Detail: "cpu.usage = 97", FiredAt: 1000},
		{AlertID: noRule, RuleID: 0, DeviceID: dev, DeviceName: "vps-1", DeviceGroup: "edge", Key: "k2", Kind: "metric",
			Severity: "critical", Title: "CPU high", Detail: "cpu.usage = 97", FiredAt: 1000},
		{AlertID: noDevice, RuleID: r2, DeviceID: 0, DeviceName: "", DeviceGroup: "", Key: "k6", Kind: "probe",
			Severity: "warning", Title: "Probe down", Detail: "timeout", FiredAt: 1500},
	}
	if !reflect.DeepEqual(cands, wantCands) {
		t.Fatalf("candidates = %+v\nwant         %+v", cands, wantCands)
	}

	ok, err := st.MarkAlertEscalated(ctx, open, 5000)
	if err != nil || !ok {
		t.Fatalf("first mark = (%v, %v), want (true, nil)", ok, err)
	}
	ok, err = st.MarkAlertEscalated(ctx, open, 6000)
	if err != nil || ok {
		t.Fatalf("second mark = (%v, %v), want (false, nil)", ok, err)
	}
	var at int64
	if err := st.Reader().QueryRow(`SELECT escalated_at FROM alerts WHERE id = ?`, open).Scan(&at); err != nil || at != 5000 {
		t.Fatalf("escalated_at = %d (%v), want 5000", at, err)
	}
	// Acknowledged in the meantime: not marked.
	escExec(t, st, `UPDATE alerts SET acked_by = 'op', acked_at = 1 WHERE id = ?`, noRule)
	if ok, err := st.MarkAlertEscalated(ctx, noRule, 7000); err != nil || ok {
		t.Fatalf("mark of acked alert = (%v, %v), want (false, nil)", ok, err)
	}
}

func TestRuleEscalationSettings(t *testing.T) {
	ctx := context.Background()
	st, _ := newTrafficStore(t)
	escExec(t, st, `DELETE FROM alert_rules`)
	r1 := escExec(t, st, `INSERT INTO alert_rules (name, scope_type, kind, created_at) VALUES ('a', 'global', 'offline', 1)`)
	r2 := escExec(t, st, `INSERT INTO alert_rules (name, scope_type, kind, created_at) VALUES ('b', 'global', 'probe', 1)`)

	if err := st.SetRuleEscalation(ctx, r1, store.RuleEscalation{AfterSec: 900, ChannelIDs: []int64{3}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetRuleEscalation(ctx, r2+100, store.RuleEscalation{}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown rule: err = %v, want ErrNotFound", err)
	}
	got, err := st.RuleEscalations(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := map[int64]store.RuleEscalation{
		r1: {AfterSec: 900, ChannelIDs: []int64{3}},
		r2: {AfterSec: 0, ChannelIDs: []int64{}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}

	// A nil slice is stored as "[]", never as "null".
	if err := st.SetRuleEscalation(ctx, r1, store.RuleEscalation{}); err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := st.Reader().QueryRow(`SELECT escalate_channel_ids FROM alert_rules WHERE id = ?`, r1).Scan(&raw); err != nil || raw != "[]" {
		t.Fatalf("stored channel ids = %q (%v), want \"[]\"", raw, err)
	}
}
```

Run: `go test ./hub/store/ -run 'Escalation' -v`
Expected: 编译失败，`undefined: store.EscalationRule`。

- [ ] **Step 2: 实现存储层**

`hub/store/escalation.go`：

```go
package store

import (
	"context"
	"database/sql"
	"encoding/json"
)

// EscalationCandidate is a firing alert that is neither acknowledged nor escalated yet.
type EscalationCandidate struct {
	AlertID     int64
	RuleID      int64 // 0 when the alert row has no rule_id
	DeviceID    int64  // 0 when the alert has no device (alerts.device_id IS NULL)
	DeviceName  string // "" when there is no device
	DeviceGroup string // "" when there is no device or the device has no group
	Key         string // dedup key of the alert; "probe:<probe id>" for probe alerts
	Kind        string
	Severity    string
	Title       string
	Detail      string
	FiredAt     int64
}

// EscalationRule is the part of an enabled alert rule the escalator needs.
type EscalationRule struct {
	ID         int64
	ScopeType  string
	ScopeValue string
	Kind       string
	Metric     string
	AfterSec   int64
	ChannelIDs []int64
}

// RuleEscalation is the escalation setting of one rule.
type RuleEscalation struct {
	AfterSec   int64
	ChannelIDs []int64
}

// decodeIDList parses a JSON array of ids. Anything unparsable yields an empty list.
func decodeIDList(raw string) []int64 {
	ids := []int64{}
	if err := json.Unmarshal([]byte(raw), &ids); err != nil || ids == nil {
		return []int64{}
	}
	return ids
}

// ListEscalationCandidates returns firing, unacknowledged, not yet escalated alerts ordered by id.
func (s *Store) ListEscalationCandidates(ctx context.Context) ([]EscalationCandidate, error) {
	rows, err := s.Reader().QueryContext(ctx, `
		SELECT a.id, COALESCE(a.rule_id, 0), COALESCE(a.device_id, 0), COALESCE(d.name, ''), COALESCE(d.grp, ''),
		       a.key, a.kind, a.severity, a.title, a.detail, a.fired_at
		FROM alerts a LEFT JOIN devices d ON d.id = a.device_id
		WHERE a.resolved_at IS NULL AND a.acked_at IS NULL AND a.escalated_at IS NULL
		ORDER BY a.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EscalationCandidate
	for rows.Next() {
		var c EscalationCandidate
		if err := rows.Scan(&c.AlertID, &c.RuleID, &c.DeviceID, &c.DeviceName, &c.DeviceGroup,
			&c.Key, &c.Kind, &c.Severity, &c.Title, &c.Detail, &c.FiredAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ListEscalationRules returns every enabled rule ordered by id.
func (s *Store) ListEscalationRules(ctx context.Context) ([]EscalationRule, error) {
	rows, err := s.Reader().QueryContext(ctx, `
		SELECT id, scope_type, scope_value, kind, metric, escalate_after_sec, escalate_channel_ids
		FROM alert_rules WHERE enabled = 1 ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EscalationRule
	for rows.Next() {
		var r EscalationRule
		var ids string
		if err := rows.Scan(&r.ID, &r.ScopeType, &r.ScopeValue, &r.Kind, &r.Metric, &r.AfterSec, &ids); err != nil {
			return nil, err
		}
		r.ChannelIDs = decodeIDList(ids)
		out = append(out, r)
	}
	return out, rows.Err()
}

// MarkAlertEscalated sets escalated_at unless the alert was resolved, acknowledged
// or escalated in the meantime; it reports whether the row was updated.
func (s *Store) MarkAlertEscalated(ctx context.Context, alertID, atMS int64) (bool, error) {
	var marked bool
	err := s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE alerts SET escalated_at = ?
			WHERE id = ? AND escalated_at IS NULL AND resolved_at IS NULL AND acked_at IS NULL`, atMS, alertID)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		marked = n == 1
		return err
	})
	return marked, err
}

// SetRuleEscalation stores the escalation setting of a rule.
func (s *Store) SetRuleEscalation(ctx context.Context, ruleID int64, e RuleEscalation) error {
	ids := e.ChannelIDs
	if ids == nil {
		ids = []int64{}
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE alert_rules SET escalate_after_sec = ?, escalate_channel_ids = ? WHERE id = ?`,
			e.AfterSec, string(raw), ruleID)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// RuleEscalations returns the escalation setting of every rule, keyed by rule id.
func (s *Store) RuleEscalations(ctx context.Context) (map[int64]RuleEscalation, error) {
	rows, err := s.Reader().QueryContext(ctx, `SELECT id, escalate_after_sec, escalate_channel_ids FROM alert_rules`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]RuleEscalation{}
	for rows.Next() {
		var id int64
		var e RuleEscalation
		var ids string
		if err := rows.Scan(&id, &e.AfterSec, &ids); err != nil {
			return nil, err
		}
		e.ChannelIDs = decodeIDList(ids)
		out[id] = e
	}
	return out, rows.Err()
}
```

Run: `go test ./hub/store/ -run 'Escalation' -v`
Expected: `--- PASS: TestEscalationQueries`、`--- PASS: TestRuleEscalationSettings`。

- [ ] **Step 3: 写升级器的失败测试**

`hub/alert/escalate_test.go`：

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
	"github.com/tsix2019/omniviewplus/internal/clock"
)

type sentEscalation struct {
	channels []int64
	msg      notify.Message
}

type escFakeSender struct{ sent []sentEscalation }

func (f *escFakeSender) Send(channelIDs []int64, msg notify.Message) {
	f.sent = append(f.sent, sentEscalation{channelIDs, msg})
}

type escEnv struct {
	t      *testing.T
	st     *store.Store
	clk    *clock.Fake
	sender *escFakeSender
	x      *escalator
	dev    int64
	alerts int
}

func newEscEnv(t *testing.T) *escEnv {
	t.Helper()
	st, clk := newP2Store(t)
	dev, err := st.CreateDevice(context.Background(), "web-1", "edge", "hash-1", "")
	if err != nil {
		t.Fatal(err)
	}
	p2ExecSQL(t, st, `DELETE FROM alert_rules`) // start without any seeded default rules
	sender := &escFakeSender{}
	return &escEnv{t: t, st: st, clk: clk, sender: sender, dev: dev,
		x: newEscalator(st, sender, clk, "https://mon.example.com/")}
}

func (e *escEnv) rule(scopeType, scopeValue, kind string, afterSec int, channels string) int64 {
	e.t.Helper()
	return p2ExecSQL(e.t, e.st, `INSERT INTO alert_rules
		(name, scope_type, scope_value, kind, escalate_after_sec, escalate_channel_ids, created_at)
		VALUES ('r', ?, ?, ?, ?, ?, 1)`, scopeType, scopeValue, kind, afterSec, channels)
}

// alert inserts a firing alert that fired "now". ruleID 0 means no rule id.
func (e *escEnv) alert(ruleID int64, kind string) int64 {
	e.t.Helper()
	e.alerts++
	var rid any
	if ruleID != 0 {
		rid = ruleID
	}
	return p2ExecSQL(e.t, e.st, `INSERT INTO alerts (rule_id, device_id, key, kind, severity, title, detail, fired_at)
		VALUES (?, ?, ?, ?, 'critical', 'CPU high', 'cpu.usage = 97 (> 90)', ?)`,
		rid, e.dev, fmt.Sprintf("key-%d", e.alerts), kind, e.clk.Now().UnixMilli())
}

func (e *escEnv) tick() {
	e.t.Helper()
	if err := e.x.tick(context.Background()); err != nil {
		e.t.Fatal(err)
	}
}

func (e *escEnv) escalatedAt(alertID int64) (int64, bool) {
	e.t.Helper()
	var at *int64
	if err := e.st.Reader().QueryRow(`SELECT escalated_at FROM alerts WHERE id = ?`, alertID).Scan(&at); err != nil {
		e.t.Fatal(err)
	}
	if at == nil {
		return 0, false
	}
	return *at, true
}

func TestEscalatesOnceAfterDelay(t *testing.T) {
	e := newEscEnv(t)
	r := e.rule("global", "", "metric", 600, "[7,8]")
	a := e.alert(r, "metric")
	firedAt := e.clk.Now()

	e.clk.Advance(599 * time.Second)
	e.tick()
	if len(e.sender.sent) != 0 {
		t.Fatalf("escalated after 599s: %+v", e.sender.sent)
	}
	if _, ok := e.escalatedAt(a); ok {
		t.Fatal("escalated_at set before the delay elapsed")
	}

	e.clk.Advance(time.Second)
	e.tick()
	if len(e.sender.sent) != 1 {
		t.Fatalf("%d messages after 600s, want 1", len(e.sender.sent))
	}
	got := e.sender.sent[0]
	want := notify.Message{
		Event: "escalated", Severity: "critical", Title: "CPU high",
		Body:   "cpu.usage = 97 (> 90)\nFiring for 10m0s and not acknowledged.",
		Device: "web-1", URL: "https://mon.example.com/alerts", At: firedAt.Add(600 * time.Second),
	}
	if !reflect.DeepEqual(got.channels, []int64{7, 8}) || got.msg != want {
		t.Fatalf("sent %+v to %v\nwant %+v to [7 8]", got.msg, got.channels, want)
	}
	if at, ok := e.escalatedAt(a); !ok || at != e.clk.Now().UnixMilli() {
		t.Fatalf("escalated_at = (%d, %v), want %d", at, ok, e.clk.Now().UnixMilli())
	}

	// Never a second time.
	e.clk.Advance(time.Hour)
	e.tick()
	if len(e.sender.sent) != 1 {
		t.Fatalf("escalated again: %d messages", len(e.sender.sent))
	}
}

func TestDoesNotEscalate(t *testing.T) {
	cases := []struct {
		name  string
		setup func(e *escEnv)
	}{
		{"rule without escalation", func(e *escEnv) {
			e.alert(e.rule("global", "", "metric", 0, "[7]"), "metric")
		}},
		{"acknowledged alert", func(e *escEnv) {
			a := e.alert(e.rule("global", "", "metric", 60, "[7]"), "metric")
			p2ExecSQL(e.t, e.st, `UPDATE alerts SET acked_by = 'op', acked_at = 1 WHERE id = ?`, a)
		}},
		{"resolved alert", func(e *escEnv) {
			a := e.alert(e.rule("global", "", "metric", 60, "[7]"), "metric")
			p2ExecSQL(e.t, e.st, `UPDATE alerts SET resolved_at = 1 WHERE id = ?`, a)
		}},
		{"rule disabled after the alert fired", func(e *escEnv) {
			r := e.rule("global", "", "metric", 60, "[7]")
			e.alert(r, "metric")
			p2ExecSQL(e.t, e.st, `UPDATE alert_rules SET enabled = 0 WHERE id = ?`, r)
		}},
		{"rule-less alert with no matching rule kind", func(e *escEnv) {
			e.rule("global", "", "offline", 60, "[7]")
			e.alert(0, "probe")
		}},
		{"rule-less alert: more specific rule without escalation wins", func(e *escEnv) {
			e.rule("global", "", "probe", 60, "[7]")
			e.rule("group", "edge", "probe", 0, "[]")
			e.alert(0, "probe")
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEscEnv(t)
			c.setup(e)
			e.clk.Advance(24 * time.Hour)
			e.tick()
			if len(e.sender.sent) != 0 {
				t.Fatalf("unexpected escalation: %+v", e.sender.sent)
			}
		})
	}
}

func TestEscalatesRuleLessAlertViaMostSpecificRule(t *testing.T) {
	e := newEscEnv(t)
	e.rule("global", "", "probe", 3600, "[1]")
	e.rule("group", "edge", "probe", 60, "[2]")
	e.rule("group", "edge", "metric", 60, "[3]") // other kind: ignored
	a := e.alert(0, "probe")

	e.clk.Advance(60 * time.Second)
	e.tick()
	if len(e.sender.sent) != 1 || !reflect.DeepEqual(e.sender.sent[0].channels, []int64{2}) {
		t.Fatalf("sent = %+v, want one message to channel 2", e.sender.sent)
	}
	if _, ok := e.escalatedAt(a); !ok {
		t.Fatal("escalated_at not set")
	}
}

func TestEscalationToAllChannelsWhenListEmpty(t *testing.T) {
	e := newEscEnv(t)
	e.alert(e.rule("global", "", "metric", 60, "[]"), "metric")
	e.clk.Advance(time.Minute)
	e.tick()
	if len(e.sender.sent) != 1 || len(e.sender.sent[0].channels) != 0 {
		t.Fatalf("sent = %+v, want one message with an empty channel list", e.sender.sent)
	}
}

func TestEscalationWaitsForSilenceToEnd(t *testing.T) {
	e := newEscEnv(t)
	a := e.alert(e.rule("global", "", "metric", 60, "[7]"), "metric")
	silenced := true
	e.x.silenced = func(_ context.Context, deviceID, probeID int64) bool {
		if probeID != 0 {
			t.Errorf("silence looked up for probe %d on a metric alert, want 0", probeID)
		}
		return silenced && deviceID == e.dev
	}

	e.clk.Advance(time.Hour)
	e.tick()
	if len(e.sender.sent) != 0 {
		t.Fatal("escalated while silenced")
	}
	if _, ok := e.escalatedAt(a); ok {
		t.Fatal("alert marked as escalated while silenced")
	}

	silenced = false
	e.tick()
	if len(e.sender.sent) != 1 {
		t.Fatalf("%d messages after the silence ended, want 1", len(e.sender.sent))
	}
}

// Alerts of probes run by the hub itself have device_id NULL (migration 3).
// They escalate like any other alert: no device name in the message, the
// silence check is asked about device 0 (and about the probe for a probe
// alert), and for rule-less alerts only global rules can match.
func TestEscalatesAlertWithoutDevice(t *testing.T) {
	e := newEscEnv(t)
	e.rule("device", "0", "probe", 60, "[9]") // must not match "no device"
	e.rule("group", "", "probe", 60, "[8]")   // must not match "no group"
	e.rule("global", "", "probe", 60, "[2]")  // the only rule that applies
	byRule := e.rule("global", "", "metric", 60, "[3]")
	insert := func(key string, ruleID any, kind string) int64 {
		return p2ExecSQL(t, e.st, `INSERT INTO alerts (rule_id, device_id, key, kind, severity, title, detail, fired_at)
			VALUES (?, NULL, ?, ?, 'critical', 'Probe down', 'timeout', ?)`, ruleID, key, kind, e.clk.Now().UnixMilli())
	}
	ruleLess := insert("probe:41", nil, "probe") // phase-1 dedup key of probe 41
	withRule := insert("nodev-2", byRule, "metric")

	// The silence check is asked about device 0, with the probe id for the
	// probe alert and 0 for the metric alert.
	globalSilence := true
	var probeIDs []int64
	e.x.silenced = func(_ context.Context, deviceID, probeID int64) bool {
		if deviceID != 0 {
			t.Errorf("silence looked up for device %d, want 0", deviceID)
		}
		probeIDs = append(probeIDs, probeID)
		return globalSilence
	}

	e.clk.Advance(time.Minute)
	e.tick()
	if len(e.sender.sent) != 0 {
		t.Fatalf("escalated during a global silence: %+v", e.sender.sent)
	}
	if !reflect.DeepEqual(probeIDs, []int64{41, 0}) {
		t.Fatalf("silence looked up for probes %v, want [41 0]", probeIDs)
	}
	globalSilence = false
	e.tick()
	if len(e.sender.sent) != 2 {
		t.Fatalf("%d messages, want 2", len(e.sender.sent))
	}
	if got := e.sender.sent[0]; !reflect.DeepEqual(got.channels, []int64{2}) || got.msg.Device != "" || got.msg.Event != "escalated" {
		t.Errorf("rule-less alert: sent %+v to %v, want an escalation without device to [2]", got.msg, got.channels)
	}
	if got := e.sender.sent[1]; !reflect.DeepEqual(got.channels, []int64{3}) || got.msg.Device != "" {
		t.Errorf("alert with rule: sent %+v to %v, want an escalation without device to [3]", got.msg, got.channels)
	}
	for _, id := range []int64{ruleLess, withRule} {
		if _, ok := e.escalatedAt(id); !ok {
			t.Errorf("alert %d not marked as escalated", id)
		}
	}
}

func TestEscalationMessageWithoutPublicURL(t *testing.T) {
	e := newEscEnv(t)
	e.x = newEscalator(e.st, e.sender, e.clk, "")
	a := e.alert(e.rule("global", "", "metric", 60, "[7]"), "metric")
	p2ExecSQL(t, e.st, `UPDATE alerts SET detail = '' WHERE id = ?`, a)
	e.clk.Advance(90 * time.Second)
	e.tick()
	if len(e.sender.sent) != 1 {
		t.Fatalf("%d messages, want 1", len(e.sender.sent))
	}
	m := e.sender.sent[0].msg
	if m.URL != "" || m.Body != "Firing for 1m30s and not acknowledged." {
		t.Fatalf("message = %+v", m)
	}
}

func TestEscalatorRunStopsOnCancel(t *testing.T) {
	e := newEscEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		e.x.run(ctx)
		close(done)
	}()
	cancel()
	<-done
}
```

Run: `go test ./hub/alert/ -run 'Escalat' -v`
Expected: 编译失败，`undefined: escalator`、`undefined: newEscalator`。

- [ ] **Step 4: 实现升级器**

`hub/alert/escalate.go`：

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
	"github.com/tsix2019/omniviewplus/internal/clock"
)

const escalationPeriod = 10 * time.Second

// escalationSender is the part of *notify.Dispatcher the escalator uses.
type escalationSender interface {
	Send(channelIDs []int64, msg notify.Message)
}

// escalator sends one "escalated" notification for alerts that keep firing
// unacknowledged for longer than their rule's escalate_after_sec. It works
// purely from the database, independent of the engine's in-memory state, so it
// behaves the same after a restart.
type escalator struct {
	st        *store.Store
	n         escalationSender
	clk       clock.Clock
	publicURL string

	// silenced reports whether notifications for the alert's device or probe
	// are currently silenced. nil means "never silenced". The engine answers
	// with silenced(silences, dev, probeID, now).
	// deviceID 0 means "alert without a device": device and group silences
	// cannot apply. probeID is 0 unless the alert is a probe alert.
	silenced func(ctx context.Context, deviceID, probeID int64) bool
}

func newEscalator(st *store.Store, n escalationSender, clk clock.Clock, publicURL string) *escalator {
	return &escalator{st: st, n: n, clk: clk, publicURL: publicURL}
}

// run ticks every escalationPeriod until ctx is cancelled.
func (x *escalator) run(ctx context.Context) {
	t := x.clk.NewTicker(escalationPeriod)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C():
			if err := x.tick(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("alert: escalation pass failed", "err", err)
			}
		}
	}
}

// tick performs one escalation pass.
func (x *escalator) tick(ctx context.Context) error {
	cands, err := x.st.ListEscalationCandidates(ctx)
	if err != nil || len(cands) == 0 {
		return err
	}
	rules, err := x.st.ListEscalationRules(ctx)
	if err != nil {
		return err
	}
	now := x.clk.Now()
	for _, c := range cands {
		r, ok := escalationRuleFor(c, rules)
		if !ok || r.AfterSec <= 0 {
			continue
		}
		if now.UnixMilli()-c.FiredAt < r.AfterSec*1000 {
			continue
		}
		// DeviceID is 0 for an alert without a device; then only a global
		// silence or one for the alert's probe can be in effect.
		if x.silenced != nil && x.silenced(ctx, c.DeviceID, candidateProbeID(c)) {
			continue // not marked: escalates once the silence ends, if still firing
		}
		// Database first: only a row we actually updated is notified, so an alert
		// is escalated at most once even across restarts.
		marked, err := x.st.MarkAlertEscalated(ctx, c.AlertID, now.UnixMilli())
		if err != nil {
			return err
		}
		if marked {
			x.n.Send(r.ChannelIDs, x.message(c, now))
		}
	}
	return nil
}

// escalationRuleFor finds the rule that governs an alert. Alerts raised without a
// rule id (e.g. by a probe itself) use the most specific enabled rule of the same
// kind with an empty metric. For an alert without a device (DeviceID 0, empty
// group) no device or group rule can match, so only global rules are considered.
func escalationRuleFor(c store.EscalationCandidate, rules []store.EscalationRule) (store.EscalationRule, bool) {
	if c.RuleID != 0 {
		for _, r := range rules {
			if r.ID == c.RuleID {
				return r, true
			}
		}
		return store.EscalationRule{}, false
	}
	var sameKind []store.EscalationRule
	for _, r := range rules {
		if r.Kind == c.Kind && r.Metric == "" {
			sameKind = append(sameKind, r)
		}
	}
	picked := pickMostSpecific(sameKind, func(r store.EscalationRule) (string, string) {
		return r.ScopeType, r.ScopeValue
	}, c.DeviceID, c.DeviceGroup)
	if len(picked) == 0 {
		return store.EscalationRule{}, false
	}
	return picked[0], true
}

// candidateProbeID returns the probe a probe alert belongs to, or 0 for any
// other alert. Probe alerts carry the dedup key "probe:<probe id>" (phase 1);
// a suffix after the id, if a later plan adds one, is ignored.
func candidateProbeID(c store.EscalationCandidate) int64 {
	rest, ok := strings.CutPrefix(c.Key, "probe:")
	if c.Kind != "probe" || !ok {
		return 0
	}
	if i := strings.IndexByte(rest, ':'); i >= 0 {
		rest = rest[:i]
	}
	id, err := strconv.ParseInt(rest, 10, 64)
	if err != nil || id < 0 {
		return 0
	}
	return id
}

func (x *escalator) message(c store.EscalationCandidate, now time.Time) notify.Message {
	firing := time.Duration(now.UnixMilli()-c.FiredAt) * time.Millisecond
	body := fmt.Sprintf("Firing for %s and not acknowledged.", firing.Round(time.Second))
	if c.Detail != "" {
		body = c.Detail + "\n" + body
	}
	link := ""
	if x.publicURL != "" {
		link = strings.TrimRight(x.publicURL, "/") + "/alerts"
	}
	return notify.Message{
		Event: "escalated", Severity: c.Severity, Title: c.Title,
		Body: body, Device: c.DeviceName, URL: link, At: now,
	}
}
```

- [ ] **Step 5: 运行，确认通过**

Run: `go test ./hub/alert/ -run 'Escalat' -v`
Expected: `TestEscalatesOnceAfterDelay`、`TestDoesNotEscalate`（6 个子测试）、`TestEscalatesRuleLessAlertViaMostSpecificRule`、`TestEscalationToAllChannelsWhenListEmpty`、`TestEscalationWaitsForSilenceToEnd`、`TestEscalatesAlertWithoutDevice`、`TestEscalationMessageWithoutPublicURL`、`TestEscalatorRunStopsOnCancel` 全部 `PASS`。

（`got.msg != want` 直接比较结构体，要求 `notify.Message` 的字段都是可比较类型；`time.Time` 的 `!=` 在两边都来自同一个假时钟、同为 UTC 时成立。若 `clock.Fake.Now()` 返回带单调时钟读数的时间导致比较失败，把断言改为逐字段比较并对 `At` 用 `Equal`。）

- [ ] **Step 6: 提交**

```bash
git add hub/store/escalation.go hub/store/escalation_test.go hub/alert/escalate.go hub/alert/escalate_test.go
git commit -m "feat(alert): database-driven escalation of unacknowledged firing alerts"
```

---

### Task 10: 升级接入引擎、规则负载与告警负载

**Files:**
- Create: `hub/alert/escalate_api.go`、`hub/alert/escalate_api_test.go`
- Create: `hub/alert/p2_03_api_test.go`
- Modify: `hub/alert/` 的引擎文件（`Engine` 结构体、`NewEngine`、`Run`；静默判断见定位记录 **L5**）
- Modify: `hub/alert/` 的规则路由（**L6**）与告警路由（**L7**）
- Modify: `hub/notify/` 中第 1 期各渠道的事件文字映射（**L9**）
- Modify: `proto/openapi.yaml`

**Interfaces:**
- Consumes:
  - `newEscalator(st *store.Store, n escalationSender, clk clock.Clock, publicURL string) *escalator`、`(*escalator).run(ctx context.Context)`、字段 `escalator.silenced func(ctx context.Context, deviceID int64) bool`（Task 9）；`*notify.Dispatcher` 满足 `escalationSender`。
  - `store.RuleEscalation{AfterSec int64; ChannelIDs []int64}`、`(*store.Store).SetRuleEscalation(ctx, ruleID int64, e store.RuleEscalation) error`（未知规则返回 `store.ErrNotFound`）、`(*store.Store).RuleEscalations(ctx) (map[int64]store.RuleEscalation, error)`（Task 9）。
  - 列 `alerts.escalated_at`（Task 1）。
  - `api.Error(status int, code, message string) error`。
  - 共享路由测试装配包 `hub/hubtest`（第 1 期计划 4，第 1 期规格 19.3）：`(*Env).Do(role auth.Role, method, path string, body any) *hubtest.Response`（按 `proto/openapi.yaml` 校验响应）、`(*Response).JSON(v any)`、字段 `Response.Status`、`Response.Body`；角色 `auth.RoleViewer`、`auth.RoleOperator`。
  - 测试环境 `newP2Env(t) *p2Env`（内嵌 `*hubtest.Env`，另有 `Ctx`、`CreateDevice(name) int64`、`Eventually(what, cond)`；Task 8 的 `hub/alert/p2_03_env_test.go`，同一个包 `alert_test`）。
  - `(*store.Store).ListSilences(ctx) ([]store.Silence, error)`、`(*store.Store).GetDevice(ctx, id) (*store.Device, error)`；包 `alert` 的 `func silenced(silences []store.Silence, dev *store.Device, probeID int64, now time.Time) bool`（第 1 期计划 5 建立，**计划 2 的 Task 12 把签名改成了这一版**：多了 `probeID`，时间从毫秒整数换成 `time.Time`；与探测无关的调用传 `probeID = 0`）。定位记录 **L5**。
  - REST：规则与告警接口的现有形状（Task 0 的 A5、A7）。
- Produces:
  - `func normalizeEscalation(afterSec int64, channelIDs []int64) (store.RuleEscalation, error)`（包 `alert`）。
  - 规则对象（`GET/POST /api/v1/rules`、`PUT /api/v1/rules/{id}` 的请求与响应）新增两个字段：

    | 字段 | 类型 | 说明 |
    |---|---|---|
    | `escalate_after_sec` | 整数，0–604800，请求中可省略（默认 0） | 告警持续触发且未确认超过该秒数后升级一次；0 表示不升级 |
    | `escalate_channel_ids` | 整数数组，最多 20 个，请求中可省略（默认 `[]`） | 升级消息发往的渠道 ID；空数组表示全部启用的渠道。响应中恒为数组，不为 `null` |

  - 告警对象（`GET /api/v1/alerts` 的条目、SSE `alert.fired`/`alert.resolved` 的数据）新增可选字段 `escalated_at`（Unix 毫秒；未升级时省略）。
  - 没有所属设备的告警（服务端自己执行的探测产生）在告警 JSON 里是 `device_id: 0`、`device_name: ""`——两个字段照常输出，不省略。库里 `device_id` 存 NULL，读取一律 `COALESCE(device_id, 0)`（Task 1 Step 4）。与计划 2 的约定一致。
  - 通知事件名新增 `escalated`（`notify.Message.Event`；通用 Webhook 渠道的请求体里会出现这个值）。
  - 测试辅助（`hub/alert/p2_03_api_test.go`，包 `alert_test`，Task 13 复用）：`func itemByName(t *testing.T, env *p2Env, path, name string) map[string]any`、`func require2xx(t *testing.T, what string, r *hubtest.Response)`、`func insertRow(t *testing.T, env *p2Env, q string, args ...any) int64`。

- [ ] **Step 1: 写 `normalizeEscalation` 的失败测试**

`hub/alert/escalate_api_test.go`：

```go
package alert

import (
	"reflect"
	"testing"
)

func TestNormalizeEscalation(t *testing.T) {
	many := make([]int64, 21)
	for i := range many {
		many[i] = int64(i + 1)
	}
	cases := []struct {
		name     string
		after    int64
		ids      []int64
		wantErr  bool
		wantIDs  []int64
	}{
		{"defaults", 0, nil, false, []int64{}},
		{"typical", 900, []int64{3, 4}, false, []int64{3, 4}},
		{"duplicates removed, order kept", 60, []int64{4, 3, 4}, false, []int64{4, 3}},
		{"upper bound", 604800, []int64{1}, false, []int64{1}},
		{"negative delay", -1, nil, true, nil},
		{"delay above one week", 604801, nil, true, nil},
		{"zero id", 60, []int64{0}, true, nil},
		{"negative id", 60, []int64{-2}, true, nil},
		{"too many ids", 60, many, true, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := normalizeEscalation(c.after, c.ids)
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, c.wantErr)
			}
			if err != nil {
				return
			}
			if got.AfterSec != c.after || !reflect.DeepEqual(got.ChannelIDs, c.wantIDs) {
				t.Fatalf("got %+v, want after=%d ids=%v", got, c.after, c.wantIDs)
			}
		})
	}
}
```

Run: `go test ./hub/alert/ -run TestNormalizeEscalation -v`
Expected: 编译失败，`undefined: normalizeEscalation`。

- [ ] **Step 2: 实现 `normalizeEscalation`**

`hub/alert/escalate_api.go`：

```go
package alert

import (
	"errors"

	"github.com/tsix2019/omniviewplus/hub/store"
)

const (
	maxEscalateAfterSec = 7 * 24 * 3600
	maxEscalateChannels = 20
)

// normalizeEscalation validates the escalation fields of a rule payload and
// returns the value to store. The channel list is de-duplicated and never nil.
func normalizeEscalation(afterSec int64, channelIDs []int64) (store.RuleEscalation, error) {
	if afterSec < 0 || afterSec > maxEscalateAfterSec {
		return store.RuleEscalation{}, errors.New("escalate_after_sec must be between 0 and 604800")
	}
	if len(channelIDs) > maxEscalateChannels {
		return store.RuleEscalation{}, errors.New("escalate_channel_ids must contain at most 20 ids")
	}
	ids := make([]int64, 0, len(channelIDs))
	seen := map[int64]bool{}
	for _, id := range channelIDs {
		if id <= 0 {
			return store.RuleEscalation{}, errors.New("escalate_channel_ids must contain positive channel ids")
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return store.RuleEscalation{AfterSec: afterSec, ChannelIDs: ids}, nil
}
```

Run: `go test ./hub/alert/ -run TestNormalizeEscalation -v`
Expected: 9 个子测试 `PASS`。

- [ ] **Step 3: 更新接口描述**

`hubtest` 的 `Do` 按 `proto/openapi.yaml` 校验每个响应，所以接口描述必须先于 Step 4 的黑盒测试改好；否则新增字段在 `additionalProperties: false` 的结构上、以及 `device_id: 0` 在带 `minimum: 1` 的结构上都会被判为违约。

在 `proto/openapi.yaml` 中：

(1) 规则的每个结构（响应用的和请求用的）的 `properties` 下新增：

```yaml
        escalate_after_sec:
          type: integer
          format: int64
          minimum: 0
          maximum: 604800
          default: 0
          description: >-
            When greater than 0: an alert of this rule that keeps firing and is not
            acknowledged for this many seconds is escalated once to escalate_channel_ids
            (notification event "escalated") and its escalated_at is set. 0 disables escalation.
        escalate_channel_ids:
          type: array
          maxItems: 20
          default: []
          description: Channel ids that receive the escalation message. Empty means all enabled channels. Always an array in responses.
          items:
            type: integer
            format: int64
            minimum: 1
```

并把这两个名字加进**响应**结构的 `required` 列表（请求结构里保持可选）。

(2) 告警结构的 `properties` 下新增（不加入 `required`）：

```yaml
        escalated_at:
          type: integer
          format: int64
          description: Unix ms when the alert was escalated. Absent when it was never escalated.
```

(3) 若文件里有通知事件名的枚举（搜索 `repeat`），加入 `escalated`。

(4) 告警结构的 `device_id`、`device_name`：没有所属设备的告警输出 `device_id: 0`、`device_name: ""`。若 `device_id` 带 `minimum: 1`，删掉这个约束（或改成 `minimum: 0`）；若 `device_name` 带 `minLength`，同样删掉。两个字段都保留在 `required` 里（恒输出，不省略），并把它们的 `description` 改成：

```yaml
        device_id:
          type: integer
          format: int64
          minimum: 0
          description: Device the alert belongs to. 0 for an alert without a device (a probe run by the hub itself).
        device_name:
          type: string
          description: Name of the device. Empty for an alert without a device.
```

其余属性（`type`、`format`）与文件里原有的写法保持一致；计划 2 若已经改过这两个字段，内容相同则不动。

Run: `go test ./hub/hubtest/ ./proto/...`
Expected: 全部 `ok`（文档仍然合法，`proto/openapi_test.go` 的文件约定检查通过）。

- [ ] **Step 4: 写黑盒失败测试**

`hub/alert/p2_03_api_test.go`：

```go
package alert_test

import (
	"database/sql"
	"fmt"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

// The environment (newP2Env, CreateDevice, Eventually) is in p2_03_env_test.go.
// Every env.Do below is checked against proto/openapi.yaml by hubtest itself.

func require2xx(t *testing.T, what string, r *hubtest.Response) {
	t.Helper()
	if r.Status < 200 || r.Status > 299 {
		t.Fatalf("%s: HTTP %d %s", what, r.Status, r.Body)
	}
}

// itemByName fetches a list endpoint as operator and returns the item with the given name.
func itemByName(t *testing.T, env *p2Env, path, name string) map[string]any {
	t.Helper()
	r := env.Do(auth.RoleOperator, "GET", path, nil)
	require2xx(t, "GET "+path, r)
	var list struct {
		Items []map[string]any `json:"items"`
	}
	r.JSON(&list)
	for _, it := range list.Items {
		if it["name"] == name {
			return it
		}
	}
	t.Fatalf("no item named %q in %s: %s", name, path, r.Body)
	return nil
}

func insertRow(t *testing.T, env *p2Env, q string, args ...any) int64 {
	t.Helper()
	var id int64
	err := env.Store.Write(env.Ctx, func(tx *sql.Tx) error {
		res, err := tx.Exec(q, args...)
		if err != nil {
			return err
		}
		id, _ = res.LastInsertId()
		return nil
	})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	return id
}

func baseRule(name string) map[string]any {
	return map[string]any{
		"name": name, "scope_type": "global", "scope_value": "", "kind": "metric",
		"metric": "load.15", "label": "*", "op": ">", "threshold": 50,
		"duration_sec": 0, "severity": "warning", "repeat_sec": 0,
		"channel_ids": []int64{}, "enabled": true,
	}
}

func assertEscalation(t *testing.T, rule map[string]any, wantAfter float64, wantIDs []any) {
	t.Helper()
	if rule["escalate_after_sec"] != wantAfter {
		t.Errorf("rule %v: escalate_after_sec = %v, want %v", rule["name"], rule["escalate_after_sec"], wantAfter)
	}
	if !reflect.DeepEqual(rule["escalate_channel_ids"], wantIDs) {
		t.Errorf("rule %v: escalate_channel_ids = %#v, want %#v", rule["name"], rule["escalate_channel_ids"], wantIDs)
	}
}

func TestRuleEscalationFields(t *testing.T) {
	env := newP2Env(t)

	rule := baseRule("esc-rule")
	rule["escalate_after_sec"] = 900
	rule["escalate_channel_ids"] = []int64{3, 4}
	require2xx(t, "create rule", env.Do(auth.RoleOperator, "POST", "/api/v1/rules", rule))

	got := itemByName(t, env, "/api/v1/rules", "esc-rule")
	assertEscalation(t, got, 900, []any{3.0, 4.0})
	id := int64(got["id"].(float64))

	// The values are in the columns the escalator reads.
	var after int64
	var ids string
	if err := env.Store.Reader().QueryRow(`SELECT escalate_after_sec, escalate_channel_ids FROM alert_rules WHERE id = ?`, id).
		Scan(&after, &ids); err != nil || after != 900 || ids != "[3,4]" {
		t.Fatalf("stored = (%d, %q, %v), want (900, \"[3,4]\")", after, ids, err)
	}

	// Update clears the escalation.
	rule["escalate_after_sec"] = 0
	rule["escalate_channel_ids"] = []int64{}
	path := fmt.Sprintf("/api/v1/rules/%d", id)
	require2xx(t, "update rule", env.Do(auth.RoleOperator, "PUT", path, rule))
	assertEscalation(t, itemByName(t, env, "/api/v1/rules", "esc-rule"), 0, []any{})

	// Update sets it again.
	rule["escalate_after_sec"] = 120
	rule["escalate_channel_ids"] = []int64{9}
	require2xx(t, "update rule", env.Do(auth.RoleOperator, "PUT", path, rule))
	assertEscalation(t, itemByName(t, env, "/api/v1/rules", "esc-rule"), 120, []any{9.0})

	// Both fields are optional in requests and default to 0 / [].
	require2xx(t, "create plain rule", env.Do(auth.RoleOperator, "POST", "/api/v1/rules", baseRule("plain-rule")))
	assertEscalation(t, itemByName(t, env, "/api/v1/rules", "plain-rule"), 0, []any{})

	// Every rule in the list, seeded defaults included, carries both fields.
	list := env.Do(auth.RoleViewer, "GET", "/api/v1/rules", nil)
	require2xx(t, "list rules", list)
	var all struct {
		Items []map[string]any `json:"items"`
	}
	list.JSON(&all)
	for _, it := range all.Items {
		if _, ok := it["escalate_after_sec"].(float64); !ok {
			t.Errorf("rule %v has no escalate_after_sec", it["name"])
		}
		if _, ok := it["escalate_channel_ids"].([]any); !ok {
			t.Errorf("rule %v: escalate_channel_ids is not an array: %#v", it["name"], it["escalate_channel_ids"])
		}
	}

	invalid := map[string]func(m map[string]any){
		"negative delay": func(m map[string]any) { m["escalate_after_sec"] = -1 },
		"delay too long": func(m map[string]any) { m["escalate_after_sec"] = 604801 },
		"zero id":        func(m map[string]any) { m["escalate_after_sec"] = 60; m["escalate_channel_ids"] = []int64{0} },
	}
	for name, mutate := range invalid {
		bad := baseRule("bad-" + name)
		mutate(bad)
		if r := env.Do(auth.RoleOperator, "POST", "/api/v1/rules", bad); r.Status != http.StatusBadRequest {
			t.Errorf("%s: POST = %d %s, want 400", name, r.Status, r.Body)
		}
	}
}

func TestAlertEscalatedAtExposed(t *testing.T) {
	env := newP2Env(t)
	dev := env.CreateDevice("web-1")
	now := env.Clock.Now().UnixMilli()
	const q = `INSERT INTO alerts (device_id, key, kind, severity, title, detail, fired_at, escalated_at)
		VALUES (?, ?, 'metric', 'warning', 'p2 test alert', 'd', ?, ?)`
	escalated := insertRow(t, env, q, dev, "p2-k1", now, int64(12345))
	plain := insertRow(t, env, q, dev, "p2-k2", now, nil)

	r := env.Do(auth.RoleViewer, "GET", "/api/v1/alerts?state=firing", nil)
	require2xx(t, "list alerts", r)
	var list struct {
		Items []map[string]any `json:"items"`
	}
	r.JSON(&list)
	seen := 0
	for _, it := range list.Items {
		switch int64(it["id"].(float64)) {
		case escalated:
			seen++
			if it["escalated_at"] != 12345.0 {
				t.Errorf("escalated alert: escalated_at = %v, want 12345", it["escalated_at"])
			}
		case plain:
			seen++
			if v, present := it["escalated_at"]; present {
				t.Errorf("plain alert: escalated_at = %v, want the field to be absent", v)
			}
		}
	}
	if seen != 2 {
		t.Fatalf("found %d of the 2 test alerts in %s", seen, r.Body)
	}
}

// After migration 3 an alert may have no device (device_id NULL in the
// database; alerts of probes the hub runs itself). The alert list must still
// answer, include that alert and render it as device_id 0 with an empty
// device_name; env.Do also checks that shape against openapi.yaml.
func TestAlertListToleratesAlertWithoutDevice(t *testing.T) {
	env := newP2Env(t)
	id := insertRow(t, env, `INSERT INTO alerts (device_id, key, kind, severity, title, detail, fired_at)
		VALUES (NULL, 'p2-nodev', 'probe', 'critical', 'p2 device-less alert', 'd', ?)`, env.Clock.Now().UnixMilli())

	r := env.Do(auth.RoleViewer, "GET", "/api/v1/alerts?state=firing", nil)
	require2xx(t, "list alerts with a device-less alert", r)
	var list struct {
		Items []map[string]any `json:"items"`
	}
	r.JSON(&list)
	for _, it := range list.Items {
		if int64(it["id"].(float64)) != id {
			continue
		}
		if v, present := it["device_id"]; !present || v != 0.0 {
			t.Errorf("device-less alert: device_id = %v (present: %v), want 0", v, present)
		}
		if v, present := it["device_name"]; !present || v != "" {
			t.Errorf("device-less alert: device_name = %#v (present: %v), want an empty string", v, present)
		}
		return
	}
	t.Fatalf("device-less alert %d missing from %s", id, r.Body)
}

// The engine must run the escalator: an alert firing longer than its rule's
// escalate_after_sec gets escalated_at set without any other trigger.
func TestEngineRunsEscalator(t *testing.T) {
	env := newP2Env(t)
	dev := env.CreateDevice("web-1")
	firedAt := env.Clock.Now().UnixMilli()
	ruleID := insertRow(t, env, `INSERT INTO alert_rules (name, scope_type, kind, metric, escalate_after_sec, created_at)
		VALUES ('p2 escalation test', 'global', 'metric', 'p2.test_metric', 60, ?)`, firedAt)
	alertID := insertRow(t, env, `INSERT INTO alerts (rule_id, device_id, key, kind, severity, title, detail, fired_at)
		VALUES (?, ?, 'p2-esc', 'metric', 'warning', 'p2 escalation', 'd', ?)`, ruleID, dev, firedAt)

	var at sql.NullInt64
	env.Eventually("engine sets escalated_at", func() bool {
		env.Clock.Advance(10 * time.Second)
		if err := env.Store.Reader().QueryRow(`SELECT escalated_at FROM alerts WHERE id = ?`, alertID).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at.Valid
	})
	if at.Int64 < firedAt+60_000 {
		t.Fatalf("escalated %d ms after firing, want at least 60000", at.Int64-firedAt)
	}
}
```

Run: `go test ./hub/alert/ -run 'TestRuleEscalationFields|TestAlertEscalatedAtExposed|TestEngineRunsEscalator' -v`
Expected: 三个测试都 FAIL——`TestRuleEscalationFields` 在创建规则处得到 400（`DecodeJSON` 拒绝未知字段 `escalate_after_sec`）；`TestAlertEscalatedAtExposed` 报 `escalated_at = <nil>`；`TestEngineRunsEscalator` 超时。第四个测试 `TestAlertListToleratesAlertWithoutDevice` 是回归保护，此时应当已经 `PASS`（Task 1 Step 4 改过读取处）；若它 FAIL（500，或条目缺失），说明告警列表的查询还在把 NULL 的 `device_id` 扫进 `int64` 或用了内连接，按 Step 7 的 (3) 修正；若它报的是 `hubtest: ... violates proto/openapi.yaml`，是 Step 3 的 (4) 没有做。

- [ ] **Step 5: 把升级器接入引擎**

在 `hub/alert` 的引擎文件里做三处**新增**：

(1) `Engine` 结构体新增字段：

```go
	esc *escalator
```

(2) `NewEngine` 中，在构造出引擎值（下面记作 `e`）之后、`return` 之前新增。升级器不自己实现静默规则，而是调用包里现成的 `silenced`（**L5**）；它的签名经计划 2 修改后是 `silenced(silences []store.Silence, dev *store.Device, probeID int64, now time.Time) bool`，已经包含周期性维护窗口和探测范围的静默。`probeID` 由升级器给出：探测告警是该探测的 ID，其他告警是 0。

```go
	e.esc = newEscalator(st, n, clk, publicURL)
	e.esc.silenced = func(ctx context.Context, deviceID, probeID int64) bool {
		silences, err := st.ListSilences(ctx)
		if err != nil {
			slog.Warn("alert: escalation could not load silences", "err", err)
			return true // skip this pass; the alert stays unmarked and is retried in 10 seconds
		}
		// An alert without a device (a probe the hub runs itself) is checked
		// against a stand-in with id 0 and no group: no device or group silence
		// can match it, only a global one or one for the probe.
		dev := &store.Device{Name: "hub"}
		if deviceID != 0 {
			if dev, err = st.GetDevice(ctx, deviceID); err != nil {
				slog.Warn("alert: escalation could not load the device", "device", deviceID, "err", err)
				return true
			}
		}
		return silenced(silences, dev, probeID, clk.Now())
	}
```

引擎文件若还没有导入 `log/slog`、`context`、`hub/store`，补上。`&store.Device{Name: "hub"}` 是计划 2 给服务端探测用的同一个替身（ID 0、分组为空）。

本计划要求计划 2 已经整体执行完毕（Task 0 Step 0），所以 `silenced` 此时一定是上面的四参数签名（Task 0 的 **L5** 已确认）。闭包把升级器给出的 `probeID` 原样传入，不能写死 0。

(3) `Run` 的第一条语句新增：

```go
	go e.esc.run(ctx)
```

Run: `go test ./hub/alert/ -run TestEngineRunsEscalator -v`
Expected: `PASS`。

- [ ] **Step 6: 规则负载新增两个字段**

在 **L6** 记下的规则路由代码里：

(1) 规则的 JSON 结构体（请求和响应若是两个结构体则都加）新增：

```go
	EscalateAfterSec   int64   `json:"escalate_after_sec"`
	EscalateChannelIDs []int64 `json:"escalate_channel_ids"`
```

(2) 创建规则的处理函数：在现有校验通过之后、写库之前新增校验；规则行写入成功拿到 `id` 之后新增保存（`in` 是解码出的请求结构体，`id` 是新规则的 ID，`st` 是存储；变量名按实际调整）：

```go
	esc, err := normalizeEscalation(in.EscalateAfterSec, in.EscalateChannelIDs)
	if err != nil {
		return api.Error(http.StatusBadRequest, "bad_request", err.Error())
	}
```

```go
	if err := st.SetRuleEscalation(r.Context(), id, esc); err != nil {
		return err
	}
```

(3) 更新规则的处理函数：同样先 `normalizeEscalation`（失败返回 400），在现有的更新写库成功之后调用 `st.SetRuleEscalation(r.Context(), id, esc)`；它返回 `store.ErrNotFound` 时按该处理函数对「规则不存在」的既有方式返回 404。

(4) 所有把规则写进响应的地方（列表、创建后的返回、更新后的返回）：填充两个字段。列表处先取一次全部设置再按 ID 填：

```go
	escalations, err := st.RuleEscalations(r.Context())
	if err != nil {
		return err
	}
	// for every rule DTO `out` with id `ruleID` that is written to the response:
	if e, ok := escalations[ruleID]; ok {
		out.EscalateAfterSec, out.EscalateChannelIDs = e.AfterSec, e.ChannelIDs
	}
	if out.EscalateChannelIDs == nil {
		out.EscalateChannelIDs = []int64{} // always an array in JSON, never null
	}
```

单条返回（创建、更新）处直接用刚保存的 `esc`：`out.EscalateAfterSec, out.EscalateChannelIDs = esc.AfterSec, esc.ChannelIDs`。

说明：升级设置与规则主体分两次写库。第二次写失败时接口返回 500，规则已存在但没有升级设置，用户重试保存即可；这比改动第 1 期的规则存储函数签名风险小。

- [ ] **Step 7: 告警负载新增 `escalated_at`**

在 **L7** 记下的告警路由代码里：

(1) 告警的响应结构体新增：

```go
	EscalatedAt *int64 `json:"escalated_at,omitempty"`
```

(2) 读取告警的 `SELECT` 列表末尾追加 `escalated_at`，`Scan` 时用 `sql.NullInt64` 接收并在 `Valid` 时赋给 `EscalatedAt`：

```go
	var escalatedAt sql.NullInt64
	// ... add &escalatedAt as the last Scan destination ...
	if escalatedAt.Valid {
		v := escalatedAt.Int64
		a.EscalatedAt = &v
	}
```

(3) 同一个查询里的 `device_id` 现在可能是 NULL（Task 1 重建了 `alerts`）。Task 1 Step 4 已经要求把读取处改成 `COALESCE(device_id, 0)`；在这里复核告警列表的查询确实改了，并且关联设备用的是 `LEFT JOIN`、设备名取 `COALESCE(d.name, '')`，否则没有设备的告警会让整个列表接口返回 500 或被悄悄漏掉。这类告警（服务端自己执行的探测产生）在 JSON 里输出 `device_id: 0`、`device_name: ""`：响应结构体的这两个字段**不能**带 `omitempty`（带了就去掉），`TestAlertListToleratesAlertWithoutDevice` 断言两个字段都在。

若告警的读取在 `hub/store` 里（存储层的告警结构体再转成响应结构体），就在存储层结构体加 `EscalatedAt *int64`，并在转换处带过去。SSE 的 `alert.fired` / `alert.resolved` 若序列化的是同一个结构体，不需要额外改动。

- [ ] **Step 8: 第 1 期渠道识别 `escalated` 事件**

在 **L9** 记下的事件文字映射处（第 1 期各渠道把 `fired`/`resolved`/`repeat`/`test`/`security` 转成显示文字的 `switch` 或 `map`），为 `"escalated"` 新增一项，放在 `"repeat"` 旁边，文字与现有风格一致：现有文字是英文时用 `ESCALATED`，是中文时用 `告警升级`。若第 1 期的通用 Webhook 渠道对事件名做了白名单校验，把 `escalated` 加进白名单。

Run: `grep -rn '"escalated"' hub/notify hub/alert --include='*.go' | grep -v _test.go`
Expected: 至少两行——`hub/alert/escalate.go` 一行，`hub/notify` 的映射处至少一行。

- [ ] **Step 9: 运行，确认通过**

Run: `go test ./hub/alert/ ./hub/notify/ ./hub/store/ -v -run 'Escalat|TestRuleEscalationFields|TestAlertEscalatedAtExposed|TestEngineRunsEscalator'`
Expected: 全部 `PASS`。

Run: `go test -tags nowebui ./hub/...`
Expected: 全部 `ok`（第 1 期的规则、告警契约测试在新增字段后仍通过；若第 1 期的测试对规则 JSON 做了逐字节比较，把新增的两个字段加进它们的期望值）。

- [ ] **Step 10: 提交**

```bash
git add hub/alert hub/notify proto/openapi.yaml
git commit -m "feat(alert): escalation settings on rules, escalated_at on alerts, escalated notify event"
```

---

### Task 11: 渠道公共辅助、Discord、Slack

**Files:**
- Create: `hub/notify/vendor.go`、`hub/notify/vendor_test.go`
- Create: `hub/notify/discord.go`、`hub/notify/discord_test.go`
- Create: `hub/notify/slack.go`、`hub/notify/slack_test.go`

**官方文档（2026-12 查阅）：**
- Discord「Execute Webhook」：<https://docs.discord.com/developers/resources/webhook#execute-webhook> —— `POST /webhooks/{webhook.id}/{webhook.token}`，JSON 字段 `content`（≤ 2000 字符）、`username`、`embeds`（≤ 10 个）、`allowed_mentions`；不带 `wait` 时成功返回 `204 No Content`。
- Discord「Embed Object / Embed Limits」：<https://docs.discord.com/developers/resources/message#embed-object> —— `title` ≤ 256 字符、`description` ≤ 4096 字符、`color` 为整数、`timestamp` 为 ISO8601；`allowed_mentions.parse` 为空数组时不解析任何提及。
- Slack「Sending messages using incoming webhooks」：<https://docs.slack.dev/messaging/sending-messages-using-incoming-webhooks/> —— `POST` Webhook 地址，`Content-type: application/json`，请求体 `{"text": "..."}`；成功返回 HTTP 200、正文 `ok`；失败返回 400/403/404 等并在正文给出错误标识（如 `invalid_payload`、`no_service`）。
- Slack「Formatting message text」：<https://docs.slack.dev/messaging/formatting-message-text/> —— 文本中的 `&`、`<`、`>` 必须转义为 `&amp;`、`&lt;`、`&gt;`；链接写作 `<url>`；粗体为 `*text*`。

**Interfaces:**
- Consumes（包 `notify`，第 1 期）：
  - `type Message struct { Event, Severity, Title, Body, Device, URL string; At time.Time }`，`Event` 取值 `fired | resolved | repeat | escalated | test | security`。
  - `type Channel interface { Type() string; Validate(config json.RawMessage) error; Send(ctx context.Context, config json.RawMessage, msg Message) error }`
  - `func Register(c Channel)`、`func Get(typ string) (Channel, bool)`。
- Produces（包 `notify`，未导出，Task 12 的三个渠道复用）：

```go
// vendorPost sends a POST and returns status and (size-limited) response body.
// Transport errors never contain the request URL.
func vendorPost(ctx context.Context, endpoint, contentType string, headers map[string]string, body []byte) (status int, respBody []byte, err error)
func vendorConfig(raw json.RawMessage, v any) error              // decode a channel config
func vendorCheckURL(field, raw string) error                     // http(s) URL with a host
func vendorEventTag(event string) string                         // fired -> "FIRING", escalated -> "ESCALATED", ...
func vendorTitle(msg Message) string                             // "[FIRING] <title>"
func vendorLines(msg Message, withTime, withURL bool) []string   // body lines, then Device / Severity / Time / URL lines
func vendorTrunc(s string, maxRunes int) string                  // rune-safe truncation ending in "…"
func vendorSnippet(b []byte) string                              // trimmed response excerpt for error messages
```

- Produces：渠道类型 `discord`（配置 `{"webhook": "https://discord.com/api/webhooks/<id>/<token>"}`）和 `slack`（配置 `{"webhook": "https://hooks.slack.com/services/T…/B…/…"}`），在 `init()` 中注册。
- Produces（`hub/notify/vendor_test.go`，包 `notify`，Task 12 的测试复用）：

```go
var vendorMsg Message // the sample alert used by all vendor tests
type vendorCapture struct { Method, Path, RawQuery, ContentType string; Header http.Header; Body []byte; Hits int }
func vendorServer(t *testing.T, status int, respBody string) (*httptest.Server, *vendorCapture)
func assertJSONBody(t *testing.T, got []byte, want string) // compares decoded JSON values
func cfg(t *testing.T, v any) json.RawMessage              // marshals a config value
```

- [ ] **Step 1: 写公共辅助的失败测试**

`hub/notify/vendor_test.go`：

```go
package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

// vendorMsg is the sample alert used by all vendor channel tests.
var vendorMsg = Message{
	Event: "fired", Severity: "critical", Title: "CPU high",
	Body:   "cpu.usage = 97.5 (> 90)",
	Device: "web-1", URL: "https://mon.example.com/alerts",
	At: time.Date(2027, 3, 1, 8, 30, 0, 0, time.UTC),
}

type vendorCapture struct {
	Method, Path, RawQuery, ContentType string
	Header                              http.Header
	Body                                []byte
	Hits                                int
}

// vendorServer starts a fake vendor endpoint that records the last request and
// answers with the given status and body.
func vendorServer(t *testing.T, status int, respBody string) (*httptest.Server, *vendorCapture) {
	t.Helper()
	c := &vendorCapture{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.Hits++
		c.Method, c.Path, c.RawQuery = r.Method, r.URL.Path, r.URL.RawQuery
		c.ContentType = r.Header.Get("Content-Type")
		c.Header = r.Header.Clone()
		c.Body, _ = io.ReadAll(r.Body)
		w.WriteHeader(status)
		io.WriteString(w, respBody)
	}))
	t.Cleanup(srv.Close)
	return srv, c
}

// assertJSONBody compares two JSON documents by value, so key order and the way
// encoding/json escapes "<", ">" and "&" as \u00XX sequences do not matter.
func assertJSONBody(t *testing.T, got []byte, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatalf("request body is not JSON: %v\n%s", err, got)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("bad expectation: %v", err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Fatalf("request body\n got: %s\nwant: %s", got, want)
	}
}

func cfg(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestVendorEventTagAndTitle(t *testing.T) {
	cases := map[string]string{
		"fired": "FIRING", "resolved": "RESOLVED", "repeat": "STILL FIRING",
		"escalated": "ESCALATED", "test": "TEST", "security": "SECURITY", "custom": "CUSTOM",
	}
	for event, want := range cases {
		if got := vendorEventTag(event); got != want {
			t.Errorf("vendorEventTag(%q) = %q, want %q", event, got, want)
		}
	}
	if got := vendorTitle(vendorMsg); got != "[FIRING] CPU high" {
		t.Errorf("vendorTitle = %q", got)
	}
}

func TestVendorLines(t *testing.T) {
	want := []string{
		"cpu.usage = 97.5 (> 90)", "Device: web-1", "Severity: critical",
		"Time: 2027-03-01T08:30:00Z", "https://mon.example.com/alerts",
	}
	if got := vendorLines(vendorMsg, true, true); !reflect.DeepEqual(got, want) {
		t.Errorf("all lines = %q", got)
	}
	if got := vendorLines(vendorMsg, false, false); !reflect.DeepEqual(got, want[:3]) {
		t.Errorf("without time and url = %q", got)
	}
	multi := Message{Body: "line 1\nline 2"}
	if got := vendorLines(multi, true, true); !reflect.DeepEqual(got, []string{"line 1", "line 2"}) {
		t.Errorf("empty fields are skipped, body is split: %q", got)
	}
}

func TestVendorTrunc(t *testing.T) {
	if got := vendorTrunc("héllo", 5); got != "héllo" {
		t.Errorf("no truncation needed: %q", got)
	}
	if got := vendorTrunc("héllo wörld", 6); got != "héllo…" {
		t.Errorf("truncated = %q, want %q", got, "héllo…")
	}
	if got := vendorSnippet([]byte("  " + strings.Repeat("x", 300) + "\n")); len([]rune(got)) != 200 {
		t.Errorf("snippet has %d runes, want 200", len([]rune(got)))
	}
}

func TestVendorCheckURL(t *testing.T) {
	for _, ok := range []string{"https://discord.com/api/webhooks/1/x", "http://127.0.0.1:8080/hook"} {
		if err := vendorCheckURL("webhook", ok); err != nil {
			t.Errorf("%q rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "discord.com/hook", "ftp://example.com/x", "https://", "://x"} {
		if err := vendorCheckURL("webhook", bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestVendorPost(t *testing.T) {
	srv, c := vendorServer(t, 201, "created")
	status, body, err := vendorPost(context.Background(), srv.URL+"/hook/secret-token?x=1", "text/plain",
		map[string]string{"X-Test": "1"}, []byte("payload"))
	if err != nil || status != 201 || string(body) != "created" {
		t.Fatalf("vendorPost = (%d, %q, %v)", status, body, err)
	}
	if c.Method != "POST" || c.Path != "/hook/secret-token" || c.RawQuery != "x=1" || c.ContentType != "text/plain" ||
		c.Header.Get("X-Test") != "1" || c.Header.Get("User-Agent") != "OmniViewPlus" || string(c.Body) != "payload" {
		t.Fatalf("captured request = %+v", c)
	}

	// Transport errors must not leak the URL (it contains the webhook secret).
	srv.Close()
	_, _, err = vendorPost(context.Background(), srv.URL+"/hook/secret-token", "text/plain", nil, nil)
	if err == nil {
		t.Fatal("no error from a closed server")
	}
	if strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("error leaks the URL: %v", err)
	}
}
```

Run: `go test ./hub/notify/ -run 'TestVendor' -v`
Expected: 编译失败，`undefined: vendorEventTag` 等。

- [ ] **Step 2: 实现公共辅助**

`hub/notify/vendor.go`：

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
	"strings"
	"time"
	"unicode/utf8"
)

// Helpers shared by the phase-2 vendor channels (discord, slack, gotify,
// serverchan, pushplus). The dispatcher already bounds every Send with a
// context deadline, so the client itself has no timeout.
var vendorHTTP = &http.Client{}

// vendorPost sends a POST and returns the status and up to 64 KiB of the
// response body. Transport errors are rewritten so they never contain the
// request URL: webhook URLs and send keys are secrets.
func vendorPost(ctx context.Context, endpoint, contentType string, headers map[string]string, body []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, nil, errors.New("invalid endpoint URL")
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("User-Agent", "OmniViewPlus")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := vendorHTTP.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			return 0, nil, fmt.Errorf("request failed: %w", ue.Err)
		}
		return 0, nil, errors.New("request failed")
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	return resp.StatusCode, b, nil
}

// vendorConfig decodes a channel config.
func vendorConfig(raw json.RawMessage, v any) error {
	if err := json.Unmarshal(raw, v); err != nil {
		return errors.New("config must be a JSON object")
	}
	return nil
}

// vendorCheckURL accepts only http(s) URLs with a host.
func vendorCheckURL(field, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return fmt.Errorf("%s must be an http(s) URL", field)
	}
	return nil
}

// vendorEventTag is the short label put in front of a title.
func vendorEventTag(event string) string {
	switch event {
	case "fired":
		return "FIRING"
	case "resolved":
		return "RESOLVED"
	case "repeat":
		return "STILL FIRING"
	case "escalated":
		return "ESCALATED"
	case "test":
		return "TEST"
	case "security":
		return "SECURITY"
	default:
		return strings.ToUpper(event)
	}
}

// vendorTitle returns "[FIRING] <title>".
func vendorTitle(msg Message) string {
	return "[" + vendorEventTag(msg.Event) + "] " + msg.Title
}

// vendorLines returns the message as plain-text lines: the body lines, then
// Device, Severity, optionally Time (UTC, RFC 3339) and the panel URL. Empty
// fields are skipped.
func vendorLines(msg Message, withTime, withURL bool) []string {
	var lines []string
	if msg.Body != "" {
		lines = append(lines, strings.Split(msg.Body, "\n")...)
	}
	if msg.Device != "" {
		lines = append(lines, "Device: "+msg.Device)
	}
	if msg.Severity != "" {
		lines = append(lines, "Severity: "+msg.Severity)
	}
	if withTime && !msg.At.IsZero() {
		lines = append(lines, "Time: "+msg.At.UTC().Format(time.RFC3339))
	}
	if withURL && msg.URL != "" {
		lines = append(lines, msg.URL)
	}
	return lines
}

// vendorTrunc shortens s to at most maxRunes runes, ending in "…" when cut.
func vendorTrunc(s string, maxRunes int) string {
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	r := []rune(s)
	return string(r[:maxRunes-1]) + "…"
}

// vendorSnippet is a short excerpt of a vendor response for error messages.
func vendorSnippet(b []byte) string {
	return vendorTrunc(strings.TrimSpace(string(b)), 200)
}
```

Run: `go test ./hub/notify/ -run 'TestVendor' -v`
Expected: `TestVendorEventTagAndTitle`、`TestVendorLines`、`TestVendorTrunc`、`TestVendorCheckURL`、`TestVendorPost` 全部 `PASS`。

- [ ] **Step 3: 写 Discord 的失败测试**

`hub/notify/discord_test.go`：

```go
package notify

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDiscordSend(t *testing.T) {
	srv, c := vendorServer(t, 204, "")
	conf := cfg(t, map[string]string{"webhook": srv.URL + "/api/webhooks/1/tok-secret"})

	if err := (discordChannel{}).Send(context.Background(), conf, vendorMsg); err != nil {
		t.Fatal(err)
	}
	if c.Method != "POST" || c.Path != "/api/webhooks/1/tok-secret" || c.RawQuery != "" || c.ContentType != "application/json" {
		t.Fatalf("request = %s %s?%s (%s)", c.Method, c.Path, c.RawQuery, c.ContentType)
	}
	assertJSONBody(t, c.Body, `{
		"username": "OmniViewPlus",
		"embeds": [{
			"title": "[FIRING] CPU high",
			"description": "cpu.usage = 97.5 (> 90)\nDevice: web-1\nSeverity: critical",
			"url": "https://mon.example.com/alerts",
			"color": 15026253,
			"timestamp": "2027-03-01T08:30:00Z"
		}],
		"allowed_mentions": {"parse": []}
	}`)
}

func TestDiscordColorsAndOptionalFields(t *testing.T) {
	cases := []struct {
		event, severity string
		color           float64
	}{
		{"fired", "critical", 15026253}, // 0xE5484D
		{"fired", "warning", 16098596},  // 0xF5A524
		{"fired", "info", 3900150},      // 0x3B82F6
		{"escalated", "warning", 16098596},
		{"resolved", "critical", 3187820}, // 0x30A46C
		{"test", "", 3900150},
	}
	for _, tc := range cases {
		srv, c := vendorServer(t, 204, "")
		msg := Message{Event: tc.event, Severity: tc.severity, Title: "t"} // no body, device, url or time
		if err := (discordChannel{}).Send(context.Background(), cfg(t, map[string]string{"webhook": srv.URL}), msg); err != nil {
			t.Fatal(err)
		}
		var got struct {
			Embeds []map[string]any `json:"embeds"`
		}
		if err := json.Unmarshal(c.Body, &got); err != nil || len(got.Embeds) != 1 {
			t.Fatalf("body = %s (%v)", c.Body, err)
		}
		e := got.Embeds[0]
		if e["color"] != tc.color {
			t.Errorf("%s/%s: color = %v, want %v", tc.event, tc.severity, e["color"], tc.color)
		}
		for _, absent := range []string{"url", "timestamp"} {
			if _, ok := e[absent]; ok {
				t.Errorf("%s/%s: %q present for an empty value", tc.event, tc.severity, absent)
			}
		}
	}
}

func TestDiscordTruncatesToEmbedLimits(t *testing.T) {
	srv, c := vendorServer(t, 204, "")
	msg := vendorMsg
	msg.Title = strings.Repeat("标", 300)
	msg.Body = strings.Repeat("体", 5000)
	if err := (discordChannel{}).Send(context.Background(), cfg(t, map[string]string{"webhook": srv.URL}), msg); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Embeds []struct {
			Title       string `json:"title"`
			Description string `json:"description"`
		} `json:"embeds"`
	}
	if err := json.Unmarshal(c.Body, &got); err != nil {
		t.Fatal(err)
	}
	if n := utf8.RuneCountInString(got.Embeds[0].Title); n != 256 {
		t.Errorf("title has %d runes, want 256", n)
	}
	if n := utf8.RuneCountInString(got.Embeds[0].Description); n != 4096 {
		t.Errorf("description has %d runes, want 4096", n)
	}
}

func TestDiscordErrors(t *testing.T) {
	srv, _ := vendorServer(t, 404, `{"message": "Unknown Webhook", "code": 10015}`)
	conf := cfg(t, map[string]string{"webhook": srv.URL + "/api/webhooks/1/tok-secret"})
	err := (discordChannel{}).Send(context.Background(), conf, vendorMsg)
	if err == nil || !strings.Contains(err.Error(), "404") || !strings.Contains(err.Error(), "Unknown Webhook") {
		t.Fatalf("err = %v, want HTTP 404 with the vendor message", err)
	}
	if strings.Contains(err.Error(), "tok-secret") {
		t.Fatalf("error leaks the webhook token: %v", err)
	}
}

func TestDiscordValidate(t *testing.T) {
	ch := discordChannel{}
	if ch.Type() != "discord" {
		t.Fatalf("Type = %q", ch.Type())
	}
	if err := ch.Validate(cfg(t, map[string]string{"webhook": "https://discord.com/api/webhooks/1/x"})); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	for name, raw := range map[string]string{
		"missing webhook": `{}`,
		"not a url":       `{"webhook": "discord"}`,
		"not json":        `nope`,
	} {
		if err := ch.Validate(json.RawMessage(raw)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if got, ok := Get("discord"); !ok || got.Type() != "discord" {
		t.Fatal("discord channel is not registered")
	}
}
```

Run: `go test ./hub/notify/ -run 'TestDiscord' -v`
Expected: 编译失败，`undefined: discordChannel`。

- [ ] **Step 4: 实现 Discord**

`hub/notify/discord.go`：

```go
package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Discord incoming webhook.
//
// Docs: https://docs.discord.com/developers/resources/webhook#execute-webhook
//   POST /webhooks/{webhook.id}/{webhook.token}; without ?wait the success
//   response is 204 No Content.
// Embed limits: https://docs.discord.com/developers/resources/message#embed-object
//   title 256 characters, description 4096 characters.
type discordChannel struct{}

type discordConfig struct {
	Webhook string `json:"webhook"`
}

type discordEmbed struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	URL         string `json:"url,omitempty"`
	Color       int    `json:"color"`
	Timestamp   string `json:"timestamp,omitempty"`
}

type discordMentions struct {
	Parse []string `json:"parse"`
}

type discordPayload struct {
	Username        string          `json:"username"`
	Embeds          []discordEmbed  `json:"embeds"`
	AllowedMentions discordMentions `json:"allowed_mentions"`
}

func init() { Register(discordChannel{}) }

func (discordChannel) Type() string { return "discord" }

func (discordChannel) Validate(raw json.RawMessage) error {
	var c discordConfig
	if err := vendorConfig(raw, &c); err != nil {
		return err
	}
	return vendorCheckURL("webhook", c.Webhook)
}

func discordColor(msg Message) int {
	if msg.Event == "resolved" {
		return 0x30A46C // green
	}
	switch msg.Severity {
	case "critical":
		return 0xE5484D // red
	case "warning":
		return 0xF5A524 // amber
	default:
		return 0x3B82F6 // blue
	}
}

func (discordChannel) Send(ctx context.Context, raw json.RawMessage, msg Message) error {
	var c discordConfig
	if err := vendorConfig(raw, &c); err != nil {
		return err
	}
	embed := discordEmbed{
		Title:       vendorTrunc(vendorTitle(msg), 256),
		Description: vendorTrunc(strings.Join(vendorLines(msg, false, false), "\n"), 4096),
		URL:         msg.URL,
		Color:       discordColor(msg),
	}
	if !msg.At.IsZero() {
		embed.Timestamp = msg.At.UTC().Format(time.RFC3339)
	}
	body, err := json.Marshal(discordPayload{
		Username: "OmniViewPlus",
		Embeds:   []discordEmbed{embed},
		// An empty parse list stops alert text from pinging @everyone or roles.
		AllowedMentions: discordMentions{Parse: []string{}},
	})
	if err != nil {
		return err
	}
	status, resp, err := vendorPost(ctx, c.Webhook, "application/json", nil, body)
	if err != nil {
		return fmt.Errorf("discord: %w", err)
	}
	if status < 200 || status > 299 {
		return fmt.Errorf("discord: HTTP %d: %s", status, vendorSnippet(resp))
	}
	return nil
}
```

Run: `go test ./hub/notify/ -run 'TestDiscord' -v`
Expected: 5 个测试 `PASS`。

- [ ] **Step 5: 写 Slack 的失败测试**

`hub/notify/slack_test.go`：

```go
package notify

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestSlackSend(t *testing.T) {
	srv, c := vendorServer(t, 200, "ok")
	conf := cfg(t, map[string]string{"webhook": srv.URL + "/services/T000/B000/hook-secret"})

	if err := (slackChannel{}).Send(context.Background(), conf, vendorMsg); err != nil {
		t.Fatal(err)
	}
	if c.Method != "POST" || c.Path != "/services/T000/B000/hook-secret" || c.ContentType != "application/json" {
		t.Fatalf("request = %s %s (%s)", c.Method, c.Path, c.ContentType)
	}
	assertJSONBody(t, c.Body, `{"text": "*[FIRING] CPU high*\ncpu.usage = 97.5 (&gt; 90)\nDevice: web-1\nSeverity: critical\nTime: 2027-03-01T08:30:00Z\n<https://mon.example.com/alerts>"}`)
}

func TestSlackEscapesControlCharacters(t *testing.T) {
	srv, c := vendorServer(t, 200, "ok")
	msg := Message{Event: "test", Title: "a <b> & c", Body: "x > y && y < z"}
	if err := (slackChannel{}).Send(context.Background(), cfg(t, map[string]string{"webhook": srv.URL}), msg); err != nil {
		t.Fatal(err)
	}
	assertJSONBody(t, c.Body, `{"text": "*[TEST] a &lt;b&gt; &amp; c*\nx &gt; y &amp;&amp; y &lt; z"}`)
}

func TestSlackErrors(t *testing.T) {
	srv, _ := vendorServer(t, 404, "no_service")
	conf := cfg(t, map[string]string{"webhook": srv.URL + "/services/T000/B000/hook-secret"})
	err := (slackChannel{}).Send(context.Background(), conf, vendorMsg)
	if err == nil || !strings.Contains(err.Error(), "404") || !strings.Contains(err.Error(), "no_service") {
		t.Fatalf("err = %v, want HTTP 404 no_service", err)
	}
	if strings.Contains(err.Error(), "hook-secret") {
		t.Fatalf("error leaks the webhook secret: %v", err)
	}
}

func TestSlackValidate(t *testing.T) {
	ch := slackChannel{}
	if ch.Type() != "slack" {
		t.Fatalf("Type = %q", ch.Type())
	}
	if err := ch.Validate(cfg(t, map[string]string{"webhook": "https://hooks.slack.com/services/T0/B0/x"})); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	for name, raw := range map[string]string{"missing webhook": `{}`, "not a url": `{"webhook": "slack"}`, "not json": `nope`} {
		if err := ch.Validate(json.RawMessage(raw)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if got, ok := Get("slack"); !ok || got.Type() != "slack" {
		t.Fatal("slack channel is not registered")
	}
}
```

Run: `go test ./hub/notify/ -run 'TestSlack' -v`
Expected: 编译失败，`undefined: slackChannel`。

- [ ] **Step 6: 实现 Slack**

`hub/notify/slack.go`：

```go
package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// Slack incoming webhook.
//
// Docs: https://docs.slack.dev/messaging/sending-messages-using-incoming-webhooks/
//   POST the webhook URL with Content-type application/json and {"text": "..."};
//   success is HTTP 200 with the body "ok".
// Escaping: https://docs.slack.dev/messaging/formatting-message-text/
//   & < > must be sent as &amp; &lt; &gt;. *text* is bold, <url> is a link.
type slackChannel struct{}

type slackConfig struct {
	Webhook string `json:"webhook"`
}

type slackPayload struct {
	Text string `json:"text"`
}

var slackEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

func init() { Register(slackChannel{}) }

func (slackChannel) Type() string { return "slack" }

func (slackChannel) Validate(raw json.RawMessage) error {
	var c slackConfig
	if err := vendorConfig(raw, &c); err != nil {
		return err
	}
	return vendorCheckURL("webhook", c.Webhook)
}

func (slackChannel) Send(ctx context.Context, raw json.RawMessage, msg Message) error {
	var c slackConfig
	if err := vendorConfig(raw, &c); err != nil {
		return err
	}
	var text strings.Builder
	text.WriteString("*" + slackEscaper.Replace(vendorTitle(msg)) + "*")
	for _, line := range vendorLines(msg, true, false) {
		text.WriteString("\n" + slackEscaper.Replace(line))
	}
	if msg.URL != "" {
		text.WriteString("\n<" + msg.URL + ">")
	}
	body, err := json.Marshal(slackPayload{Text: text.String()})
	if err != nil {
		return err
	}
	status, resp, err := vendorPost(ctx, c.Webhook, "application/json", nil, body)
	if err != nil {
		return fmt.Errorf("slack: %w", err)
	}
	if status != 200 {
		return fmt.Errorf("slack: HTTP %d: %s", status, vendorSnippet(resp))
	}
	return nil
}
```

- [ ] **Step 7: 运行，确认通过**

Run: `go test ./hub/notify/ -v -run 'TestVendor|TestDiscord|TestSlack'`
Expected: 全部 `PASS`。

Run: `go test ./hub/notify/`
Expected: `ok`（第 1 期八个渠道的测试不受影响）。若出现 `Register` 重复注册的 panic，说明第 1 期不是在各文件的 `init()` 里注册而是集中注册：删掉本任务两个文件里的 `func init()`，改为在第 1 期的集中注册处追加 `Register(discordChannel{})`、`Register(slackChannel{})`（Task 12 的三个渠道同理）。

- [ ] **Step 8: 提交**

```bash
git add hub/notify/vendor.go hub/notify/vendor_test.go hub/notify/discord.go hub/notify/discord_test.go hub/notify/slack.go hub/notify/slack_test.go
git commit -m "feat(notify): discord and slack channels"
```

---

### Task 12: Gotify、Server酱、PushPlus

**Files:**
- Create: `hub/notify/gotify.go`、`hub/notify/gotify_test.go`
- Create: `hub/notify/serverchan.go`、`hub/notify/serverchan_test.go`
- Create: `hub/notify/pushplus.go`、`hub/notify/pushplus_test.go`

**官方文档（2026-12 查阅）：**
- Gotify「Push messages」：<https://gotify.net/docs/pushmsg> —— `POST <server>/message`，应用令牌放在请求头 `X-Gotify-Key`；只有 `message` 必填，另有 `title`、`priority`。
- Gotify REST 接口描述（`createMessage`）：<https://github.com/gotify/server/blob/master/docs/spec.json> —— 接受 `application/json`；`priority` 为整数，省略时用应用的默认优先级；成功返回 200，令牌无效返回 401/403。
- Server酱 Turbo：<https://sct.ftqq.com/docs/> 与常见问题 <https://sct.ftqq.com/docs/getting-started/faq/> —— `POST https://sctapi.ftqq.com/<SendKey>.send`，参数 `title`（必填，不能含换行）、`desp`（正文，支持 Markdown）；响应 JSON 的 `code` 非 0 表示失败，`message` 说明原因。
- Server酱³：<https://doc.sc3.ft07.com/serverchan3/server/api> —— SendKey 形如 `sctp<uid>t…`，地址为 `https://<uid>.push.ft07.com/send/<sendkey>.send`，`uid` 用正则 `^sctp(\d+)t` 从 SendKey 中取出；POST 支持 `application/x-www-form-urlencoded`，参数 `title`、`desp`。
- PushPlus「发送消息接口」：<https://www.pushplus.plus/doc/guide/api.html> —— `POST https://www.pushplus.plus/send`，`Content-Type: application/json`，参数 `token`（必填）、`content`（必填）、`title`、`topic`（群组编码，不填只发给自己）、`template`（默认 `html`，可选 `txt` 等）；响应 `{"code": 200, "msg": "...", "data": "..."}`，`code` 为 200 表示服务端已受理。返回码：<https://www.pushplus.plus/doc/guide/code.html>（如 903 令牌无效、900 账号受限）。HTTPS 支持：<https://www.pushplus.plus/doc/help/https.html>。

文档没有覆盖、本计划按保守方式处理的点（也列在「规格澄清」第 11 条）：Server酱公开文档没有给出 `title` 的长度上限（历史文档为 32 个字符），这里截断到 32 个字符并把完整标题放在 `desp` 首行；Server酱³ 的文档没有给出响应格式，这里与 Turbo 相同处理（HTTP 非 2xx 为失败；能解析出 JSON 且 `code` 非 0 为失败）。两种 Server酱都用表单编码发送，因为它是两份文档都明确支持的格式。

**Interfaces:**
- Consumes（包 `notify`）：
  - `Message`、`Channel`、`Register`、`Get`（第 1 期）。
  - `vendorPost(ctx, endpoint, contentType string, headers map[string]string, body []byte) (int, []byte, error)`、`vendorConfig(raw json.RawMessage, v any) error`、`vendorCheckURL(field, raw string) error`、`vendorTitle(msg Message) string`、`vendorLines(msg Message, withTime, withURL bool) []string`、`vendorTrunc(s string, maxRunes int) string`、`vendorSnippet(b []byte) string`（Task 11）。
  - 测试辅助 `vendorMsg`、`vendorServer(t, status int, respBody string) (*httptest.Server, *vendorCapture)`（`vendorCapture` 有字段 `Method, Path, RawQuery, ContentType string`、`Header http.Header`、`Body []byte`、`Hits int`）、`assertJSONBody(t, got []byte, want string)`、`cfg(t, v any) json.RawMessage`（Task 11 的 `hub/notify/vendor_test.go`）。
- Produces：三个渠道类型，在 `init()` 中注册（若 Task 11 Step 7 改成了集中注册，这里照做）：

| 类型 | 配置 JSON | 说明 |
|---|---|---|
| `gotify` | `{"server": "https://gotify.example.com", "token": "A…", "priority": 5}` | `priority` 可省略（0–10）；省略时按级别映射：critical 8、warning 5、其他 2，恢复消息固定 2 |
| `serverchan` | `{"sendkey": "SCT…"}` 或 `{"sendkey": "sctp123t…"}` | 按前缀自动选择 Turbo 或 Server酱³ 的地址 |
| `pushplus` | `{"token": "…", "topic": ""}` | `topic` 可空 |

- [ ] **Step 1: 写 Gotify 的失败测试**

`hub/notify/gotify_test.go`：

```go
package notify

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestGotifySend(t *testing.T) {
	srv, c := vendorServer(t, 200, `{"id": 1}`)
	// A server URL with a sub-path and a trailing slash must still work.
	conf := cfg(t, map[string]any{"server": srv.URL + "/gotify/", "token": "app-token-secret"})

	if err := (gotifyChannel{}).Send(context.Background(), conf, vendorMsg); err != nil {
		t.Fatal(err)
	}
	if c.Method != "POST" || c.Path != "/gotify/message" || c.RawQuery != "" || c.ContentType != "application/json" {
		t.Fatalf("request = %s %s?%s (%s)", c.Method, c.Path, c.RawQuery, c.ContentType)
	}
	if got := c.Header.Get("X-Gotify-Key"); got != "app-token-secret" {
		t.Fatalf("X-Gotify-Key = %q", got)
	}
	assertJSONBody(t, c.Body, `{
		"title": "[FIRING] CPU high",
		"message": "cpu.usage = 97.5 (> 90)\nDevice: web-1\nSeverity: critical\nTime: 2027-03-01T08:30:00Z\nhttps://mon.example.com/alerts",
		"priority": 8
	}`)
}

func TestGotifyPriority(t *testing.T) {
	zero, ten := 0, 10
	cases := []struct {
		name            string
		event, severity string
		override        *int
		want            float64
	}{
		{"critical", "fired", "critical", nil, 8},
		{"warning", "fired", "warning", nil, 5},
		{"info", "fired", "info", nil, 2},
		{"escalated keeps the severity mapping", "escalated", "warning", nil, 5},
		{"resolved is quiet", "resolved", "critical", nil, 2},
		{"explicit priority wins", "resolved", "info", &ten, 10},
		{"explicit zero is respected", "fired", "critical", &zero, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, c := vendorServer(t, 200, `{}`)
			conf := map[string]any{"server": srv.URL, "token": "x"}
			if tc.override != nil {
				conf["priority"] = *tc.override
			}
			msg := Message{Event: tc.event, Severity: tc.severity, Title: "t"}
			if err := (gotifyChannel{}).Send(context.Background(), cfg(t, conf), msg); err != nil {
				t.Fatal(err)
			}
			var got map[string]any
			if err := json.Unmarshal(c.Body, &got); err != nil {
				t.Fatal(err)
			}
			if got["priority"] != tc.want {
				t.Fatalf("priority = %v, want %v", got["priority"], tc.want)
			}
		})
	}
}

func TestGotifyErrors(t *testing.T) {
	srv, _ := vendorServer(t, 401, `{"error": "Unauthorized", "errorCode": 401}`)
	conf := cfg(t, map[string]any{"server": srv.URL, "token": "app-token-secret"})
	err := (gotifyChannel{}).Send(context.Background(), conf, vendorMsg)
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("err = %v, want HTTP 401", err)
	}
	if strings.Contains(err.Error(), "app-token-secret") {
		t.Fatalf("error leaks the token: %v", err)
	}
}

func TestGotifyValidate(t *testing.T) {
	ch := gotifyChannel{}
	if ch.Type() != "gotify" {
		t.Fatalf("Type = %q", ch.Type())
	}
	valid := []string{
		`{"server": "https://gotify.example.com", "token": "A1"}`,
		`{"server": "http://10.0.0.2:8080/gotify", "token": "A1", "priority": 0}`,
		`{"server": "https://gotify.example.com", "token": "A1", "priority": 10}`,
	}
	for _, raw := range valid {
		if err := ch.Validate(json.RawMessage(raw)); err != nil {
			t.Errorf("%s rejected: %v", raw, err)
		}
	}
	invalid := map[string]string{
		"missing server":    `{"token": "A1"}`,
		"server not a url":  `{"server": "gotify", "token": "A1"}`,
		"missing token":     `{"server": "https://gotify.example.com"}`,
		"priority too high": `{"server": "https://gotify.example.com", "token": "A1", "priority": 11}`,
		"priority negative": `{"server": "https://gotify.example.com", "token": "A1", "priority": -1}`,
		"not json":          `nope`,
	}
	for name, raw := range invalid {
		if err := ch.Validate(json.RawMessage(raw)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if got, ok := Get("gotify"); !ok || got.Type() != "gotify" {
		t.Fatal("gotify channel is not registered")
	}
}
```

Run: `go test ./hub/notify/ -run 'TestGotify' -v`
Expected: 编译失败，`undefined: gotifyChannel`。

- [ ] **Step 2: 实现 Gotify**

`hub/notify/gotify.go`：

```go
package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Gotify.
//
// Docs: https://gotify.net/docs/pushmsg
//   POST <server>/message with the application token in the X-Gotify-Key header.
// API spec (createMessage): https://github.com/gotify/server/blob/master/docs/spec.json
//   application/json body {"title", "message", "priority"}; only message is required.
type gotifyChannel struct{}

type gotifyConfig struct {
	Server   string `json:"server"`
	Token    string `json:"token"`
	Priority *int   `json:"priority"` // nil = map from severity
}

type gotifyPayload struct {
	Title    string `json:"title"`
	Message  string `json:"message"`
	Priority int    `json:"priority"`
}

func init() { Register(gotifyChannel{}) }

func (gotifyChannel) Type() string { return "gotify" }

func (gotifyChannel) Validate(raw json.RawMessage) error {
	var c gotifyConfig
	if err := vendorConfig(raw, &c); err != nil {
		return err
	}
	if err := vendorCheckURL("server", c.Server); err != nil {
		return err
	}
	if c.Token == "" {
		return errors.New("token is required")
	}
	if c.Priority != nil && (*c.Priority < 0 || *c.Priority > 10) {
		return errors.New("priority must be between 0 and 10")
	}
	return nil
}

// gotifyPriority maps a message to a Gotify priority when none is configured:
// critical 8 (high), warning 5 (normal), anything else and all resolved messages 2 (low).
func gotifyPriority(msg Message) int {
	if msg.Event == "resolved" {
		return 2
	}
	switch msg.Severity {
	case "critical":
		return 8
	case "warning":
		return 5
	default:
		return 2
	}
}

func (gotifyChannel) Send(ctx context.Context, raw json.RawMessage, msg Message) error {
	var c gotifyConfig
	if err := vendorConfig(raw, &c); err != nil {
		return err
	}
	priority := gotifyPriority(msg)
	if c.Priority != nil {
		priority = *c.Priority
	}
	message := strings.Join(vendorLines(msg, true, true), "\n")
	if message == "" {
		message = msg.Title // message is the only required field
	}
	body, err := json.Marshal(gotifyPayload{Title: vendorTitle(msg), Message: message, Priority: priority})
	if err != nil {
		return err
	}
	endpoint := strings.TrimRight(c.Server, "/") + "/message"
	status, resp, err := vendorPost(ctx, endpoint, "application/json", map[string]string{"X-Gotify-Key": c.Token}, body)
	if err != nil {
		return fmt.Errorf("gotify: %w", err)
	}
	if status < 200 || status > 299 {
		return fmt.Errorf("gotify: HTTP %d: %s", status, vendorSnippet(resp))
	}
	return nil
}
```

Run: `go test ./hub/notify/ -run 'TestGotify' -v`
Expected: `TestGotifySend`、`TestGotifyPriority`（7 个子测试）、`TestGotifyErrors`、`TestGotifyValidate` 全部 `PASS`。

- [ ] **Step 3: 写 Server酱的失败测试**

`hub/notify/serverchan_test.go`：

```go
package notify

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"unicode/utf8"
)

const serverchanWantDesp = "**[FIRING] CPU high**\n\ncpu.usage = 97.5 (> 90)\n\nDevice: web-1\n\nSeverity: critical\n\n" +
	"Time: 2027-03-01T08:30:00Z\n\nhttps://mon.example.com/alerts"

func TestServerchanEndpoint(t *testing.T) {
	ok := map[string]string{
		"SCT123456TabcDEF":   "https://sctapi.ftqq.com/SCT123456TabcDEF.send",
		"sctp4567tabcdef012": "https://4567.push.ft07.com/send/sctp4567tabcdef012.send",
	}
	for key, want := range ok {
		got, err := serverchanEndpoint(key)
		if err != nil || got != want {
			t.Errorf("serverchanEndpoint(%q) = (%q, %v), want %q", key, got, err, want)
		}
	}
	for _, bad := range []string{"", "has space", "a/b", "x?y=1", "sctpXYZtabc", "sctp123"} {
		if got, err := serverchanEndpoint(bad); err == nil {
			t.Errorf("serverchanEndpoint(%q) = %q, want an error", bad, got)
		}
	}
}

func TestServerchanSendTurbo(t *testing.T) {
	srv, c := vendorServer(t, 200, `{"code": 0, "message": "", "data": {"pushid": "1"}}`)
	old := serverchanTurboBase
	serverchanTurboBase = srv.URL
	t.Cleanup(func() { serverchanTurboBase = old })

	conf := cfg(t, map[string]string{"sendkey": "SCT123456TabcDEF"})
	if err := (serverchanChannel{}).Send(context.Background(), conf, vendorMsg); err != nil {
		t.Fatal(err)
	}
	if c.Method != "POST" || c.Path != "/SCT123456TabcDEF.send" || c.RawQuery != "" ||
		c.ContentType != "application/x-www-form-urlencoded" {
		t.Fatalf("request = %s %s?%s (%s)", c.Method, c.Path, c.RawQuery, c.ContentType)
	}
	form, err := url.ParseQuery(string(c.Body))
	if err != nil {
		t.Fatal(err)
	}
	if len(form) != 2 || form.Get("title") != "[FIRING] CPU high" || form.Get("desp") != serverchanWantDesp {
		t.Fatalf("form = %q", form)
	}
}

func TestServerchanSendSC3(t *testing.T) {
	srv, c := vendorServer(t, 200, `{"code": 0}`)
	old := serverchanSC3Base
	var gotUID string
	serverchanSC3Base = func(uid string) string { gotUID = uid; return srv.URL }
	t.Cleanup(func() { serverchanSC3Base = old })

	conf := cfg(t, map[string]string{"sendkey": "sctp4567tabcdef012"})
	if err := (serverchanChannel{}).Send(context.Background(), conf, vendorMsg); err != nil {
		t.Fatal(err)
	}
	if gotUID != "4567" || c.Path != "/send/sctp4567tabcdef012.send" || c.ContentType != "application/x-www-form-urlencoded" {
		t.Fatalf("uid = %q, request = %s (%s)", gotUID, c.Path, c.ContentType)
	}
	form, _ := url.ParseQuery(string(c.Body))
	if form.Get("title") != "[FIRING] CPU high" || form.Get("desp") != serverchanWantDesp {
		t.Fatalf("form = %q", form)
	}
}

func TestServerchanTitleIsSingleLineAndShort(t *testing.T) {
	srv, c := vendorServer(t, 200, `{"code": 0}`)
	old := serverchanTurboBase
	serverchanTurboBase = srv.URL
	t.Cleanup(func() { serverchanTurboBase = old })

	msg := Message{Event: "fired", Title: "磁盘将满\n" + strings.Repeat("长", 60)}
	if err := (serverchanChannel{}).Send(context.Background(), cfg(t, map[string]string{"sendkey": "SCT1"}), msg); err != nil {
		t.Fatal(err)
	}
	form, _ := url.ParseQuery(string(c.Body))
	title := form.Get("title")
	if strings.Contains(title, "\n") || utf8.RuneCountInString(title) != 32 {
		t.Fatalf("title = %q (%d runes), want one line of 32 runes", title, utf8.RuneCountInString(title))
	}
	// The full title is kept in the body.
	if !strings.Contains(form.Get("desp"), strings.Repeat("长", 60)) {
		t.Fatal("desp does not contain the full title")
	}
}

func TestServerchanErrors(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		response string
		want     string
	}{
		{"application error", 200, `{"code": 40001, "message": "bad pushkey"}`, "40001"},
		{"http error", 429, `too many requests`, "429"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, _ := vendorServer(t, tc.status, tc.response)
			old := serverchanTurboBase
			serverchanTurboBase = srv.URL
			t.Cleanup(func() { serverchanTurboBase = old })

			err := (serverchanChannel{}).Send(context.Background(), cfg(t, map[string]string{"sendkey": "SCTsecretKEY1"}), vendorMsg)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to mention %s", err, tc.want)
			}
			if strings.Contains(err.Error(), "SCTsecretKEY1") {
				t.Fatalf("error leaks the sendkey: %v", err)
			}
		})
	}
}

func TestServerchanValidate(t *testing.T) {
	ch := serverchanChannel{}
	if ch.Type() != "serverchan" {
		t.Fatalf("Type = %q", ch.Type())
	}
	for _, raw := range []string{`{"sendkey": "SCT123456TabcDEF"}`, `{"sendkey": "sctp4567tabcdef012"}`} {
		if err := ch.Validate(json.RawMessage(raw)); err != nil {
			t.Errorf("%s rejected: %v", raw, err)
		}
	}
	for name, raw := range map[string]string{
		"missing sendkey":  `{}`,
		"path injection":   `{"sendkey": "a/../b"}`,
		"malformed sc3":    `{"sendkey": "sctpNOUIDtabc"}`,
		"not json":         `nope`,
	} {
		if err := ch.Validate(json.RawMessage(raw)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if got, ok := Get("serverchan"); !ok || got.Type() != "serverchan" {
		t.Fatal("serverchan channel is not registered")
	}
}
```

Run: `go test ./hub/notify/ -run 'TestServerchan' -v`
Expected: 编译失败，`undefined: serverchanEndpoint`。

- [ ] **Step 4: 实现 Server酱**

`hub/notify/serverchan.go`：

```go
package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// Server酱 (ServerChan): Turbo and Server酱³ (SC3) send keys.
//
// Turbo docs: https://sct.ftqq.com/docs/ and https://sct.ftqq.com/docs/getting-started/faq/
//   POST https://sctapi.ftqq.com/<SendKey>.send with title (required, single
//   line) and desp (Markdown body). A non-zero "code" in the JSON response is
//   an error explained by "message".
// SC3 docs: https://doc.sc3.ft07.com/serverchan3/server/api
//   Keys look like sctp<uid>t...; POST https://<uid>.push.ft07.com/send/<sendkey>.send
//   with the same title / desp parameters; form encoding is supported.
//
// The public docs state no title length limit; older Turbo docs said 32
// characters, so the title is cut to 32 and repeated in full in desp.
type serverchanChannel struct{}

type serverchanConfig struct {
	SendKey string `json:"sendkey"`
}

// Overridden in tests.
var (
	serverchanTurboBase = "https://sctapi.ftqq.com"
	serverchanSC3Base   = func(uid string) string { return "https://" + uid + ".push.ft07.com" }
)

var (
	serverchanKeyRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
	serverchanSC3Re = regexp.MustCompile(`^sctp(\d+)t`)
)

const serverchanTitleMax = 32

func init() { Register(serverchanChannel{}) }

func (serverchanChannel) Type() string { return "serverchan" }

// serverchanEndpoint returns the send URL for a key. The key becomes part of
// the URL path, so its character set is restricted.
func serverchanEndpoint(sendkey string) (string, error) {
	if !serverchanKeyRe.MatchString(sendkey) {
		return "", errors.New("sendkey is required and may only contain letters, digits, '-' and '_'")
	}
	if strings.HasPrefix(sendkey, "sctp") {
		m := serverchanSC3Re.FindStringSubmatch(sendkey)
		if m == nil {
			return "", errors.New("sendkey starts with sctp but has no uid (expected sctp<uid>t...)")
		}
		return serverchanSC3Base(m[1]) + "/send/" + sendkey + ".send", nil
	}
	return serverchanTurboBase + "/" + sendkey + ".send", nil
}

func (serverchanChannel) Validate(raw json.RawMessage) error {
	var c serverchanConfig
	if err := vendorConfig(raw, &c); err != nil {
		return err
	}
	_, err := serverchanEndpoint(c.SendKey)
	return err
}

func (serverchanChannel) Send(ctx context.Context, raw json.RawMessage, msg Message) error {
	var c serverchanConfig
	if err := vendorConfig(raw, &c); err != nil {
		return err
	}
	endpoint, err := serverchanEndpoint(c.SendKey)
	if err != nil {
		return fmt.Errorf("serverchan: %w", err)
	}
	fullTitle := vendorTitle(msg)
	title := vendorTrunc(strings.Join(strings.Fields(fullTitle), " "), serverchanTitleMax)
	// Markdown needs a blank line between paragraphs.
	paragraphs := append([]string{"**" + fullTitle + "**"}, vendorLines(msg, true, true)...)
	form := url.Values{"title": {title}, "desp": {strings.Join(paragraphs, "\n\n")}}

	status, resp, err := vendorPost(ctx, endpoint, "application/x-www-form-urlencoded", nil, []byte(form.Encode()))
	if err != nil {
		return fmt.Errorf("serverchan: %w", err)
	}
	if status < 200 || status > 299 {
		return fmt.Errorf("serverchan: HTTP %d: %s", status, vendorSnippet(resp))
	}
	var r struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if json.Unmarshal(resp, &r) == nil && r.Code != 0 {
		return fmt.Errorf("serverchan: code %d: %s", r.Code, vendorTrunc(r.Message, 200))
	}
	return nil
}
```

Run: `go test ./hub/notify/ -run 'TestServerchan' -v`
Expected: `TestServerchanEndpoint`、`TestServerchanSendTurbo`、`TestServerchanSendSC3`、`TestServerchanTitleIsSingleLineAndShort`、`TestServerchanErrors`（2 个子测试）、`TestServerchanValidate` 全部 `PASS`。

- [ ] **Step 5: 写 PushPlus 的失败测试**

`hub/notify/pushplus_test.go`：

```go
package notify

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func usePushplusServer(t *testing.T, status int, response string) *vendorCapture {
	t.Helper()
	srv, c := vendorServer(t, status, response)
	old := pushplusEndpoint
	pushplusEndpoint = srv.URL + "/send"
	t.Cleanup(func() { pushplusEndpoint = old })
	return c
}

func TestPushplusSend(t *testing.T) {
	if pushplusEndpoint != "https://www.pushplus.plus/send" {
		t.Fatalf("default endpoint = %q", pushplusEndpoint)
	}
	c := usePushplusServer(t, 200, `{"code": 200, "msg": "请求成功", "data": "3cbc5eab19fe512e80677540fbde332a"}`)

	conf := cfg(t, map[string]string{"token": "tok123secret", "topic": "ops"})
	if err := (pushplusChannel{}).Send(context.Background(), conf, vendorMsg); err != nil {
		t.Fatal(err)
	}
	if c.Method != "POST" || c.Path != "/send" || c.RawQuery != "" || c.ContentType != "application/json" {
		t.Fatalf("request = %s %s?%s (%s)", c.Method, c.Path, c.RawQuery, c.ContentType)
	}
	assertJSONBody(t, c.Body, `{
		"token": "tok123secret",
		"title": "[FIRING] CPU high",
		"content": "cpu.usage = 97.5 (> 90)\nDevice: web-1\nSeverity: critical\nTime: 2027-03-01T08:30:00Z\nhttps://mon.example.com/alerts",
		"template": "txt",
		"topic": "ops"
	}`)
}

func TestPushplusOmitsEmptyTopicAndNeverSendsEmptyContent(t *testing.T) {
	c := usePushplusServer(t, 200, `{"code": 200}`)
	msg := Message{Event: "test", Title: "hello"}
	if err := (pushplusChannel{}).Send(context.Background(), cfg(t, map[string]string{"token": "tok"}), msg); err != nil {
		t.Fatal(err)
	}
	assertJSONBody(t, c.Body, `{"token": "tok", "title": "[TEST] hello", "content": "[TEST] hello", "template": "txt"}`)
}

func TestPushplusErrors(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		response string
		want     string
	}{
		{"invalid token", 200, `{"code": 903, "msg": "无效的用户令牌"}`, "903"},
		{"rate limited", 200, `{"code": 900, "msg": "用户账号使用受限"}`, "900"},
		{"http error", 502, `bad gateway`, "502"},
		{"not json", 200, `<html>`, "unexpected response"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			usePushplusServer(t, tc.status, tc.response)
			err := (pushplusChannel{}).Send(context.Background(), cfg(t, map[string]string{"token": "tok123secret"}), vendorMsg)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to mention %q", err, tc.want)
			}
			if strings.Contains(err.Error(), "tok123secret") {
				t.Fatalf("error leaks the token: %v", err)
			}
		})
	}
}

func TestPushplusValidate(t *testing.T) {
	ch := pushplusChannel{}
	if ch.Type() != "pushplus" {
		t.Fatalf("Type = %q", ch.Type())
	}
	for _, raw := range []string{`{"token": "abc"}`, `{"token": "abc", "topic": "ops"}`, `{"token": "abc", "topic": ""}`} {
		if err := ch.Validate(json.RawMessage(raw)); err != nil {
			t.Errorf("%s rejected: %v", raw, err)
		}
	}
	for name, raw := range map[string]string{
		"missing token":  `{"topic": "ops"}`,
		"topic too long": `{"token": "abc", "topic": "` + strings.Repeat("x", 65) + `"}`,
		"not json":       `nope`,
	} {
		if err := ch.Validate(json.RawMessage(raw)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if got, ok := Get("pushplus"); !ok || got.Type() != "pushplus" {
		t.Fatal("pushplus channel is not registered")
	}
}
```

Run: `go test ./hub/notify/ -run 'TestPushplus' -v`
Expected: 编译失败，`undefined: pushplusEndpoint`。

- [ ] **Step 6: 实现 PushPlus**

`hub/notify/pushplus.go`：

```go
package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// PushPlus.
//
// Docs: https://www.pushplus.plus/doc/guide/api.html
//   POST https://www.pushplus.plus/send, Content-Type application/json, with
//   token (required), content (required), title, topic (group code; omitted =
//   only to the token owner) and template ("txt" for plain text).
//   Response: {"code": 200, "msg": "...", "data": "<serial>"}; code 200 means
//   the request was accepted.
// Return codes: https://www.pushplus.plus/doc/guide/code.html (903 invalid token, 900 restricted, ...)
type pushplusChannel struct{}

type pushplusConfig struct {
	Token string `json:"token"`
	Topic string `json:"topic"`
}

type pushplusPayload struct {
	Token    string `json:"token"`
	Title    string `json:"title"`
	Content  string `json:"content"`
	Template string `json:"template"`
	Topic    string `json:"topic,omitempty"`
}

// Overridden in tests.
var pushplusEndpoint = "https://www.pushplus.plus/send"

func init() { Register(pushplusChannel{}) }

func (pushplusChannel) Type() string { return "pushplus" }

func (pushplusChannel) Validate(raw json.RawMessage) error {
	var c pushplusConfig
	if err := vendorConfig(raw, &c); err != nil {
		return err
	}
	if c.Token == "" {
		return errors.New("token is required")
	}
	if len(c.Topic) > 64 {
		return errors.New("topic must be at most 64 characters")
	}
	return nil
}

func (pushplusChannel) Send(ctx context.Context, raw json.RawMessage, msg Message) error {
	var c pushplusConfig
	if err := vendorConfig(raw, &c); err != nil {
		return err
	}
	title := vendorTitle(msg)
	content := strings.Join(vendorLines(msg, true, true), "\n")
	if content == "" {
		content = title // content is required
	}
	body, err := json.Marshal(pushplusPayload{
		Token: c.Token, Title: title, Content: content, Template: "txt", Topic: c.Topic,
	})
	if err != nil {
		return err
	}
	status, resp, err := vendorPost(ctx, pushplusEndpoint, "application/json", nil, body)
	if err != nil {
		return fmt.Errorf("pushplus: %w", err)
	}
	if status < 200 || status > 299 {
		return fmt.Errorf("pushplus: HTTP %d: %s", status, vendorSnippet(resp))
	}
	var r struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := json.Unmarshal(resp, &r); err != nil {
		return errors.New("pushplus: unexpected response (not JSON)")
	}
	if r.Code != 200 {
		return fmt.Errorf("pushplus: code %d: %s", r.Code, vendorTrunc(r.Msg, 200))
	}
	return nil
}
```

- [ ] **Step 7: 运行，确认通过**

Run: `go test ./hub/notify/ -v -run 'TestGotify|TestServerchan|TestPushplus'`
Expected: 全部 `PASS`。

Run: `go vet ./hub/notify/ && go test ./hub/notify/`
Expected: `vet` 无输出，测试 `ok`。

- [ ] **Step 8: 提交**

```bash
git add hub/notify/gotify.go hub/notify/gotify_test.go hub/notify/serverchan.go hub/notify/serverchan_test.go hub/notify/pushplus.go hub/notify/pushplus_test.go
git commit -m "feat(notify): gotify, serverchan and pushplus channels"
```

---

### Task 13: 新渠道的密钥掩码、接口描述与收尾验证

第 1 期的掩码规则是：字段名为 `secret`、`password`、`key`、`bot_token`、`token` 的整体掩码，`webhook`/`url` 只掩码查询串。新渠道有三处不被这条规则覆盖：Discord 和 Slack 的密钥在 Webhook 地址的**路径**里；Server酱的字段名是 `sendkey`。Gotify 和 PushPlus 的 `token` 已被覆盖。

**Files:**
- Create: `hub/notify/secretfields.go`、`hub/notify/secretfields_test.go`
- Create: `hub/alert/p2_03_channels_test.go`
- Modify: 第 1 期的渠道配置掩码与合并函数（定位记录 **L8**）
- Modify: `proto/openapi.yaml`

**Interfaces:**
- Consumes:
  - 渠道类型 `discord`、`slack`、`gotify`、`serverchan`、`pushplus`（Task 11、12），经 `notify.Get(typ)` 取得。
  - REST：`GET/POST /api/v1/channels`、`PUT /api/v1/channels/{id}`、`POST /api/v1/channels/{id}/test`、`GET /api/v1/audit`（形状见 Task 0 的 A6）。
  - 共享路由测试装配包 `hub/hubtest`（`(*Env).Do(role auth.Role, method, path string, body any) *hubtest.Response`，按 `proto/openapi.yaml` 校验响应；角色 `auth.RoleOperator`、`auth.RoleAdmin`）、测试环境 `newP2Env(t) *p2Env`（Task 8 的 `hub/alert/p2_03_env_test.go`）与测试辅助 `itemByName(t, env *p2Env, path, name string) map[string]any`、`require2xx(t, what string, r *hubtest.Response)`（Task 10 的 `hub/alert/p2_03_api_test.go`）；都在包 `alert_test`。
- Produces（包 `notify`）：

```go
// SecretFields lists the config fields of a channel type that must be masked
// as a whole ("********") in API responses, in addition to the phase-1 rules.
func SecretFields(typ string) []string
```

- [ ] **Step 1: 写 `SecretFields` 的失败测试**

`hub/notify/secretfields_test.go`：

```go
package notify

import (
	"reflect"
	"testing"
)

func TestSecretFields(t *testing.T) {
	cases := map[string][]string{
		"discord":    {"webhook"},
		"slack":      {"webhook"},
		"serverchan": {"sendkey"},
		"gotify":     nil, // "token" is already covered by the phase-1 rules
		"pushplus":   nil,
		"feishu":     nil, // phase-1 types keep their phase-1 behavior
		"unknown":    nil,
	}
	for typ, want := range cases {
		if got := SecretFields(typ); !reflect.DeepEqual(got, want) {
			t.Errorf("SecretFields(%q) = %v, want %v", typ, got, want)
		}
	}
}

func TestPhase2ChannelsRegistered(t *testing.T) {
	for _, typ := range []string{"discord", "slack", "gotify", "serverchan", "pushplus"} {
		ch, ok := Get(typ)
		if !ok || ch.Type() != typ {
			t.Errorf("channel %q is not registered", typ)
		}
	}
}
```

Run: `go test ./hub/notify/ -run 'TestSecretFields|TestPhase2ChannelsRegistered' -v`
Expected: 编译失败，`undefined: SecretFields`。

- [ ] **Step 2: 实现 `SecretFields`**

`hub/notify/secretfields.go`：

```go
package notify

// SecretFields lists the config fields of a channel type that must be masked
// as a whole ("********") in API responses, in addition to the phase-1 rules
// (fields named secret / password / key / bot_token / token, and the query
// string of webhook / url).
//
// Discord and Slack webhook URLs carry their secret in the path, not in the
// query string, so the whole URL is a secret. Server酱 calls its secret "sendkey".
func SecretFields(typ string) []string {
	switch typ {
	case "discord", "slack":
		return []string{"webhook"}
	case "serverchan":
		return []string{"sendkey"}
	default:
		return nil
	}
}
```

Run: `go test ./hub/notify/ -run 'TestSecretFields|TestPhase2ChannelsRegistered' -v`
Expected: 两个测试 `PASS`。

- [ ] **Step 3: 更新接口描述**

接口描述先于 Step 4 的黑盒测试修改：`hubtest` 的 `Do` 按 `proto/openapi.yaml` 校验每个响应，渠道的 `type` 若是枚举，新类型不先加进去就会被判为违约。

在 `proto/openapi.yaml` 中找到渠道结构（搜索 `feishu`）：

(1) 若 `type` 字段有 `enum`，追加 `discord`、`slack`、`gotify`、`serverchan`、`pushplus`。

(2) 在渠道 `config` 字段的 `description` 末尾追加（保持该文件现有的写法；若各类型的配置是用 `oneOf` 分别建模的，则按下表为每个类型新增一个同样形状的结构）：

```yaml
            Phase 2 (v0.3) types:
            `discord`: `{"webhook": "https://discord.com/api/webhooks/<id>/<token>"}` — the whole URL is masked in responses.
            `slack`: `{"webhook": "https://hooks.slack.com/services/..."}` — the whole URL is masked in responses.
            `gotify`: `{"server": "https://gotify.example.com", "token": "<app token>", "priority": 5}` — `priority` (0-10) is optional; when omitted it is derived from the severity (critical 8, warning 5, otherwise 2; resolved messages 2). `token` is masked.
            `serverchan`: `{"sendkey": "SCT..."}` or `{"sendkey": "sctp<uid>t..."}` — `sendkey` is masked.
            `pushplus`: `{"token": "<token>", "topic": ""}` — `topic` is optional. `token` is masked.
```

Run: `go test ./hub/hubtest/ ./proto/...`
Expected: 全部 `ok`（文档仍然合法）。

- [ ] **Step 4: 写黑盒失败测试**

`hub/alert/p2_03_channels_test.go`：

```go
package alert_test

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
)

// Secrets of the new channel types must never come back from the API or reach
// the audit log, and saving a channel with the masked value must keep the
// stored secret.
func TestNewChannelSecretsAreMasked(t *testing.T) {
	var mu sync.Mutex
	var hits []string
	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits = append(hits, r.Method+" "+r.URL.Path)
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer vendor.Close()

	env := newP2Env(t) // hubtest + alert routes, see p2_03_env_test.go

	const hookPath = "/api/webhooks/42/very-secret-hook-token"
	discord := map[string]any{
		"name": "discord-ops", "type": "discord", "enabled": true, "min_severity": "info",
		"config": map[string]any{"webhook": vendor.URL + hookPath},
	}
	// env.Do checks every response against proto/openapi.yaml.
	require2xx(t, "create discord channel", env.Do(auth.RoleOperator, "POST", "/api/v1/channels", discord))

	serverchan := map[string]any{
		"name": "sc-ops", "type": "serverchan", "enabled": false, "min_severity": "info",
		"config": map[string]any{"sendkey": "SCTverysecretsendkey01"},
	}
	require2xx(t, "create serverchan channel", env.Do(auth.RoleOperator, "POST", "/api/v1/channels", serverchan))

	// Listing: no secret anywhere in the response; the fields show the mask.
	list := env.Do(auth.RoleOperator, "GET", "/api/v1/channels", nil)
	require2xx(t, "list channels", list)
	for _, secret := range []string{"very-secret-hook-token", "SCTverysecretsendkey01"} {
		if bytes.Contains(list.Body, []byte(secret)) {
			t.Fatalf("channel list leaks %q: %s", secret, list.Body)
		}
	}
	dc := itemByName(t, env, "/api/v1/channels", "discord-ops")
	if got := dc["config"].(map[string]any)["webhook"]; got != "********" {
		t.Fatalf("discord webhook in response = %v, want ********", got)
	}
	sc := itemByName(t, env, "/api/v1/channels", "sc-ops")
	if got := sc["config"].(map[string]any)["sendkey"]; got != "********" {
		t.Fatalf("serverchan sendkey in response = %v, want ********", got)
	}

	// Saving with the mask keeps the stored webhook: the test message still
	// arrives at the original secret path.
	id := int64(dc["id"].(float64))
	discord["config"] = map[string]any{"webhook": "********"}
	require2xx(t, "update discord channel with masked webhook",
		env.Do(auth.RoleOperator, "PUT", fmt.Sprintf("/api/v1/channels/%d", id), discord))
	require2xx(t, "send test message",
		env.Do(auth.RoleOperator, "POST", fmt.Sprintf("/api/v1/channels/%d/test", id), nil))
	mu.Lock()
	got := append([]string(nil), hits...)
	mu.Unlock()
	if len(got) != 1 || got[0] != "POST "+hookPath {
		t.Fatalf("vendor hits = %v, want exactly one POST %s", got, hookPath)
	}

	// The audit log records the changes without the secrets.
	audit := env.Do(auth.RoleAdmin, "GET", "/api/v1/audit", nil)
	require2xx(t, "read audit log", audit)
	for _, secret := range []string{"very-secret-hook-token", "SCTverysecretsendkey01"} {
		if bytes.Contains(audit.Body, []byte(secret)) {
			t.Fatalf("audit log leaks %q", secret)
		}
	}

	// Unknown channel types are still rejected.
	bogus := map[string]any{"name": "x", "type": "pagerduty", "enabled": true, "min_severity": "info", "config": map[string]any{}}
	if r := env.Do(auth.RoleOperator, "POST", "/api/v1/channels", bogus); r.Status != http.StatusBadRequest {
		t.Fatalf("unknown channel type: POST = %d, want 400", r.Status)
	}
}
```

Run: `go test ./hub/alert/ -run TestNewChannelSecretsAreMasked -v`
Expected: FAIL，`channel list leaks "very-secret-hook-token"`（第 1 期只掩码 Webhook 地址的查询串）。若在创建渠道处就失败（400，未知类型），说明第 1 期的渠道路由对类型做了枚举校验而不是查 `notify.Get`：把校验改为 `if _, ok := notify.Get(in.Type); !ok { 400 }`。

- [ ] **Step 5: 把 `SecretFields` 接入掩码与合并**

在 **L8** 记下的两个函数里各做一处新增（`typ` 是渠道类型，`cfg` 是解码成 `map[string]any` 的配置；变量名按实际调整）：

(1) **掩码**（接口返回渠道配置前调用的函数），在现有掩码逻辑之后新增：

```go
	for _, field := range notify.SecretFields(typ) {
		if s, ok := cfg[field].(string); ok && s != "" {
			cfg[field] = "********"
		}
	}
```

(2) **合并**（更新渠道时把「提交的掩码值」还原为已存值的函数；`incoming` 是请求里的配置，`stored` 是解密后的已存配置），在现有合并逻辑之后新增：

```go
	for _, field := range notify.SecretFields(typ) {
		if incoming[field] == "********" {
			incoming[field] = stored[field]
		}
	}
```

若第 1 期用一个「字段名是否是密钥」的谓词实现这两处（例如 `isSecretField(name string) bool`），等价的做法是给谓词加上渠道类型参数并在开头加一句 `if slices.Contains(notify.SecretFields(typ), name) { return true }`，两处调用点传入类型。

审计：确认渠道创建/更新写审计日志时用的是**掩码后**的配置或根本不含配置（`grep -n 'Audit(' ` 渠道路由文件）；若写入的是原始配置，改为写掩码后的配置。

（若这两个函数在 `hub/notify` 包内，去掉代码里的 `notify.` 前缀。）

- [ ] **Step 6: 运行，确认通过**

Run: `go test ./hub/alert/ -run TestNewChannelSecretsAreMasked -v`
Expected: `PASS`。

- [ ] **Step 7: 全量验证**

Run: `gofmt -l hub proto internal`
Expected: 无输出（有输出则对列出的文件运行 `gofmt -w`）。

Run: `go build -tags nowebui ./... && go vet -tags nowebui ./... && go test -tags nowebui ./...`
Expected: 全部 `ok`，没有 `FAIL`。

Run: `CGO_ENABLED=0 GOOS=linux GOARCH=arm go build -tags nowebui -o /dev/null ./hub/cmd/ovp-hub`
Expected: 成功（`time/tzdata` 不影响静态交叉编译）。

Run: `grep -rn 'very-secret\|tok-secret\|hook-secret' hub --include='*.go' | grep -v _test.go`
Expected: 无输出（测试用的假密钥没有混进产品代码）。

- [ ] **Step 8: 真实环境验证（手动，结果写进 PR 描述）**

按总体设计第 13 节「真实验证清单」的要求，下面每一项都在本地运行的服务端上实际走一遍；做不到的项在 PR 描述里明确写「未验证」及原因，不得写成已验证。

1. 五个新渠道：各建一个真实渠道，点「测试」，再让一条规则真实触发和恢复，确认收到三条消息且格式正常（Discord 嵌入卡片颜色随级别变化；Slack 粗体标题与可点击链接；Gotify 优先级；Server酱 Turbo 与 Server酱³ 各一个 SendKey；PushPlus 个人与带 `topic` 各一次）。
2. 流量账本（验收标准 5）：给一台真实设备设 `manual` 套餐，观察用量增长；重启该设备的采集端，确认 `GET /api/v1/devices/{id}/traffic` 的 `used_bytes` 不回退、也没有突增一个「开机以来累计」的量。
3. 派生指标：给套餐设配额和到期日，两分钟内 `GET /api/v1/devices/{id}/metrics?metric=traffic.quota_pct` 有数据点；把配额调到低于已用量，确认两条配额告警（warning、critical）先后触发。
4. 升级：建一条 `escalate_after_sec=60` 的规则，触发后不确认，一分钟后升级渠道收到 `ESCALATED` 消息且只收到一次；另一次在升级前点「确认」，确认不再升级。
5. 从 v0.2 的数据库升级：用 v0.2 版本生成的数据库（其中至少有一条进行中的告警和几条已恢复的告警）启动本版本，确认原有规则、告警都在且内容不变（`alerts` 表被重建过），进行中的告警仍能确认和恢复，新增 7 条默认规则；删掉其中一条后重启，确认它没有回来。
6. 慢指标告警：在一台装了计划 1 采集端的真实设备上，临时把 `smart.health` 规则改成必然触发的阈值（例如 `< 2`），确认在一次 SMART 采集之后告警触发，并且在两次采集之间（30 分钟内）不会因为「无数据」而卡住恢复；测完改回。

- [ ] **Step 9: 提交**

```bash
git add hub/notify/secretfields.go hub/notify/secretfields_test.go hub/alert/p2_03_channels_test.go hub/alert hub/notify proto/openapi.yaml
git commit -m "feat(notify): mask secrets of the new channel types and document their configs"
```

---

## 规格澄清

写计划时发现的规格歧义、矛盾和空白，以及本计划采用的读法。第 1、2、15–23 条已由规格修订或跨计划约定定案（标了「已定案」），本计划按定案后的内容实现；其余各条评审认可后请把结论回写到规格。

1. **同一指标的两条全局规则（已定案）。** 第 1 期 9.1 现在明确：取最具体作用域层级上的**全部**启用规则，各自独立求值。因此 `traffic.quota_pct` 的 > 80（warning）和 > 95（critical）两条默认全局规则同时生效是第 1 期引擎的既有行为，本计划**不改规则选择逻辑**，只保留黑盒测试 `TestSeededQuotaRulesBothFire`（Task 8 Step 5–6）；它失败时回头修第 1 期。96% 时两条告警同时处于触发状态。
2. **慢指标的无数据判定（已定案，第 2 期 7.2.1）。** 无数据窗口改为 `3 × max(上报间隔, metrics.ExpectedInterval(metric))`。`ExpectedInterval` 由计划 1 建立（Task 0 Step 2 复核），引擎改动在本计划 Task 8 Step 7–10：`noDataWindow` 加两个假时钟黑盒测试（10 分钟前的 `smart.health = 0` 会触发；超过 90 分钟的仍算无数据，不触发）。派生指标的写入间隔保持 `min(1 分钟, 上报间隔)`（Task 5）：它不超过 7.2.1 表中 `traffic.` 的 1 分钟，始终落在 3 分钟以上的窗口内。遗留的小问题：7.2.1 的表里 `container.` 是 `max(上报间隔, 10 秒)`，按公式等价于跟随上报间隔，本计划假定 `ExpectedInterval` 对它返回 0 或 10 秒都可以（两者在上报间隔 ≥ 10 秒时结果相同），没有为它写专门的测试。
3. **校准的输入。** 规格只说「用户输入本周期实际已用」，表结构却有 `adj_rx`、`adj_tx` 两列。本计划的接口只收一个数 `used_bytes`（服务商面板通常只显示一个数），按套餐的 `direction` 换算成两个调整量（`both` 按实测比例拆分，`max` 两个方向同比例缩放，`rx`/`tx` 只调对应方向），保证合并后的用量恰好等于输入值。
4. **「重置」对非 `manual` 周期的含义。** 规格只说 `manual` 周期在点击重置时切换。本计划：`manual` 和 `days` 重置时把 `anchor_at` 设为当前时间并开始新周期；`monthly` 返回 409（周期由日历决定，想清零可用校准）。
5. **`days` 周期与时区。** 按 `anchor_at` 起的绝对时长（`cycle_days × 24 小时`）计算，不受 `tz` 和夏令时影响；`tz` 只用于 `monthly`。
6. **升级的边界情况。** (a) `escalate_channel_ids` 为空时沿用第 1 期「空数组表示全部启用的渠道」；(b) 设备处于静默时不升级也不标记，静默结束后若仍在触发且未确认则升级（与第 1 期「静默结束时补发」一致）；静默判断用包里的 `silenced(silences, dev, probeID, now)`，探测告警传它的探测 ID，其余传 0（见第 18 条）；(c) `alerts.rule_id` 为空的告警按同 `kind` 的最具体启用规则取升级设置；(d) 规则被禁用或删除后其进行中的告警不再升级；(e) `escalate_after_sec` 上限定为 7 天，渠道数上限 20。
7. **派生指标的细节。** 标签为空串；`traffic.used` 在设了配额**或**到期日时写；`traffic.quota_pct` 不封顶（超额时 > 100）；`traffic.days_left` 是带小数的天数，过期后为负。
8. **没有套餐时的 `GET`。** 返回 200 `{"configured": false}` 而不是 404；历史接口返回空列表。
9. **`DELETE` 套餐同时删除该设备的全部周期记录**；已经写入的 `traffic.*` 序列按普通保留期自然过期。
10. **新渠道的掩码。** Discord/Slack 的密钥在 Webhook 地址的路径里，Server酱的密钥字段叫 `sendkey`，都不在第 1 期 9.3 的掩码规则内；本计划对这三个字段整体掩码（Task 13）。
11. **厂商文档的空白。** Server酱公开文档没有 `title` 长度上限（按历史值 32 截断）；Server酱³ 没有文档化响应格式（按 Turbo 的 `code` 约定处理，无法解析时以 HTTP 状态为准）；Gotify 的优先级含义没有官方数值定义，「按级别映射」取 critical 8 / warning 5 / 其他 2，恢复消息固定 2。
12. **默认规则的未指定项。** 流量规则与 `pool.health` 规则的持续时间取 0 秒；规则名用英文（Task 8 给出了中文备选）；升级前已存在同一指标全局规则的，跳过该指标的种子规则。
13. **首次看到计数器时只记基线。** 新建套餐后第一份报告不计入用量（无法知道其中多少属于本周期）。
14. **跨周期边界的那一次增量记在新周期。** 迟到的旧报告（时间戳早于最新周期起点）也记在最新周期，账本不回退。
15. **共享迁移 3 的协调方式（已定案）。** 从版本 2 起，迁移是嵌入的 SQL 文件 `hub/store/migrations/000N_<name>.sql`。计划 2 和本计划都往 `hub/store/migrations/0003_v03.sql` 里写语句，涉及的表互不相交，先后顺序无关（Task 1）；v0.3 发布前不为「半个迁移 3」的开发库提供补丁迁移。`alerts` 的重建（含 `device_id` 可空和 `escalated_at`）**归本计划独占**；计划 2 不对 `alerts` 写任何 DDL，只负责写入 `device_id` 为 NULL 的探测告警。
16. **`alerts.device_id` 可空（已定案，第 2 期第 6 节）及「没有设备」的表示（已定案，与计划 2 一致）。** 迁移 3 重建 `alerts`（新表 → 复制 → 删旧表 → 改名 → 重建 `alerts_firing`、`alerts_fired`）。库里存 NULL，读取一律 `COALESCE(device_id, 0)`，Go 里 **0 表示没有所属设备**；关联 `devices` 一律用 `LEFT JOIN`。服务端自己执行的探测产生的告警，在告警 JSON 里输出 `device_id: 0`、`device_name: ""`——两个字段照常输出，**不省略**（此前本文写的是「0 时省略，由计划 2 定义」，已改）。OpenAPI 里这两个字段的约束与描述在 Task 10 Step 3 更新，`TestAlertListToleratesAlertWithoutDevice` 断言这个形状并经 `hubtest.Do` 做契约校验。对升级的影响（Task 9）：无设备告警照常升级，通知的 `Device` 为空串，`rule_id` 为空时只匹配 `global` 规则，静默判断以设备 ID 0 的替身调用——设备与分组范围的静默对它不生效。
17. **路由测试装配（已定案，第 1 期规格 19.3）。** 路由测试装配包只有一个：第 1 期计划 4 建立的 `hub/hubtest`，导出接口以规格 19.3 为准（`New(t, tweak...)`、`Env{Server, Handler, Store, Clock, Bus, Secret, Ingest, Config, Dir}`、`Do`/`DoRaw(role auth.Role, method, path, body) *Response`、`UserID`/`Token`、`hubtest.Anonymous`/`hubtest.ReadOnly`）。本计划此前自建的 `hub/internal/hubtest` 及其任务已删除，原 Task 6 的位置改为「流量路由的接口描述」；全部黑盒测试改写到 `hub/hubtest` 上。`hubtest` 没有的东西放在使用方自己的 `_test.go` 里：`hub/traffic/routes_test.go` 的 `newTrafficAPI`（账本、建设备），`hub/alert/p2_03_env_test.go` 的 `p2Env`（启动引擎并注册路由、`CreateDevice`、`Eventually`）。因为 `Do` 按 `openapi.yaml` 校验每个响应，接口描述的步骤一律排在基于 `Do` 的测试之前（Task 6 → Task 7；Task 10 Step 3 → Step 4；Task 13 Step 3 → Step 4）。`hubtest` 用 Bearer 令牌发请求，假时钟起点是 `hubtest.StartMS`；本计划的黑盒测试只用相对时间，不依赖起点的具体日期。
18. **`silenced` 的签名（已定案，计划 2 的 Task 12）。** `silenced(silences []store.Silence, dev *store.Device, probeID int64, now time.Time) bool`。升级器的钩子相应带上探测 ID（`func(ctx, deviceID, probeID int64) bool`），探测告警的探测 ID 从第 1 期的去重键 `probe:<probe_id>` 解析（`candidateProbeID`，为此 `store.EscalationCandidate` 多了 `Key` 字段），其余告警传 0；引擎闭包把它原样传给 `silenced`（Task 10 Step 5）。这样计划 2 的探测范围静默也能拦住升级。本计划要求计划 2 先整体执行（Task 0 Step 0），因此不再给出第 1 期三参数签名的过渡写法。
19. **错误码（已定案，第 1 期规格 19.3）。** 参数校验失败统一是 400 `bad_request`；本计划另外使用 `not_found`（404）和 `conflict`（409）。
20. **OpenAPI 文件约定（已定案，第 1 期规格 19.3）。** 需要登录的操作写 `x-min-role`，公开操作写 `security: []` 且不带 `x-min-role`，`default` 响应引用通用的 `#/components/responses/Error`。本计划的六个流量操作都带 `x-min-role`，没有公开路由，因此用不到 `(*api.Server).HandlePublic`；也没有判断 HTTPS 的代码，用不到 `api.IsHTTPS`。
21. **列表的最后一页（已定案，第 1 期规格 19.3）。** `next_cursor` 在最后一页是 `null`，不是空串。流量历史的 `TrafficHistory.next_cursor` 是 `nullable: true` 的字符串，Go 里是 `*string`（Task 6、7）。
22. **服务端装配（已定案，第 1 期规格 19.2）。** 装配只用第 1 期定下的 app 成员和标记：在 `hub/cmd/ovp-hub/serve.go` 的 `// wire:alert` 段（计划 5 的 `a.background(engine.Run)` 之后）创建账本，`a.reportSinks = append(a.reportSinks, ledger.Observe)`，`a.background(...)` 启动派生指标协程，`ledger.RegisterRoutes(a.api)` 注册路由（Task 5 Step 5、Task 7 Step 4）。`ingest.New` 与第 1 期的 `OnReport` 分发函数 `a.onReport` 都不改。
23. **与计划 2 的执行顺序（已定案）。** 计划 2 先于本计划整体执行（Task 0 Step 0），所以 Task 10 只给出 `silenced` 四参数签名的调用。计划 2 自己的 Task 0 又要求在它的 Task 11 之前先执行本计划的 Task 1（`alerts.device_id` 可空），所以本计划的 Task 1 通常已随计划 2 完成；Task 0 Step 0 检查这一点，已完成时只复跑 Task 1 的测试。

## 规格之外本计划需要、但规格没有定义的东西

- **告警引擎的黑盒测试环境。** 共享的 `hub/hubtest`（第 1 期规格 19.3）不装配告警引擎，也没有建设备和轮询的辅助函数，规格又不允许往它里面加符号；本计划在包 `alert_test` 里用 `p2_03_env_test.go` 补上（Task 8），它依赖第 1 期计划 5 的 `(*notify.Dispatcher).Close()` 和引擎默认 30 秒的上报间隔（Task 0 Step 1 核对）。计划 4、5 的告警相关黑盒测试若需要同样的东西，各自在自己的 `_test.go` 里写，不要把它提升成公共包。
- **规则、渠道、告警对象的 JSON 字段名。** 第 1 期规格只说「完整字段定义在 `proto/openapi.yaml`」，本计划按数据库列名推定（Task 0 的 A5–A7）。
- **引擎内部的四个接入点**（默认规则种子的调用点、无数据判定及上报间隔的取法、静默判断函数、事件文字映射）是第 1 期计划 5 的私有实现，本计划只能在 Task 0 里定位后以「新增」或「替换一个表达式」的方式接入。其中 `alert.NewEngine` 的固定签名里没有上报间隔参数；第 1 期计划 5 用 `(*Engine).SetReportInterval` 传入、默认 30 秒，保存在字段 `e.reportInterval`；种子接在 `(*Engine).load` 里 `seedDefaultRules` 之后（Task 8 Step 6），无数据窗口替换 `evalMetric` 里的 `staleMS` 一行（Task 8 Step 10），Task 0 的 **L3**、**L4** 只做核对。
- **第 1 期代码里读取 `alerts.device_id` 的全部位置**。该列变为可空后它们都要改成容忍 NULL，但这些查询是第 1 期的私有实现，本计划只能给出查找命令和统一改法（Task 1 Step 4）。
- **错误码字符串。** `bad_request` 已由第 1 期规格 19.3 定为参数校验失败的统一错误码；`not_found`、`conflict` 沿用第 1 期已有的用法（Task 0 的 A9 核对）。

## Self-Review

**1. 规格覆盖**

| 规格条目 | 任务 |
|---|---|
| 6 迁移 3：`alert_rules` 两列、重建 `alerts`（`device_id` 可空、新增 `escalated_at`、重建两个索引）、`traffic_plans`、`traffic_usage` | Task 1（`TestMigration3RebuildsAlerts` 等） |
| 6 `alerts.device_id` 可空后读取方不出错 | Task 1 Step 4、Task 9（`TestEscalatesAlertWithoutDevice`）、Task 10（`TestAlertListToleratesAlertWithoutDevice`） |
| 7.2.1 无数据窗口 `3 × max(上报间隔, ExpectedInterval(metric))` | Task 0 Step 2（复核函数）、Task 8 Step 7–10（`TestNoDataWindow`、`TestSlowMetricFiresWithinItsExpectedInterval`、`TestTrulyStaleSlowMetricIsStillNoData`） |
| 第 1 期 9.1 同层多条规则各自求值（两条配额规则同时触发） | Task 8 Step 5–6（`TestSeededQuotaRulesBothFire`，只测试、不改引擎） |
| 7.1 计数器求差、重置时以新值为增量 | Task 4（`applyCounter`、`TestObserveCounterDeltas`） |
| 7.1 周期切换新建一行并继承 `last_*_total`；`manual` 只在重置时切换 | Task 3、4（`TestCycleRollover`、`TestReset`） |
| 7.1 用量按 `direction` 合并 | Task 4（`Used`） |
| 7.1 校准写 `adj_*` | Task 4（`SplitCalibration`、`Calibrate`） |
| 7.1 每分钟写 `traffic.used`/`quota_pct`/`days_left`，进入普通序列 | Task 1（常量）、Task 5 |
| 7.1 默认规则 quota > 80 / > 95、days_left < 7 | Task 8 |
| 7.1 六个接口 | Task 7 |
| 7.2 默认规则 `smart.health`、`pool.health`、`svc.failed`、`temp.celsius` | Task 8 |
| 7.2 探测 `value` 与剩余天数告警 | 不在本计划（计划 2 的探测告警路径） |
| 7.3 升级：字段、一次性 `escalated` 消息、`escalated_at` | Task 1、9、10 |
| 7.5 五个新渠道，对照官方文档并注明地址 | Task 11、12、13 |
| 9.1 流量路由的角色（viewer / operator） | Task 7（`TestTrafficRoutesRoles`） |
| 11 流量账本：计数器重置、周期切换（含月末、时区）、校准的表驱动测试 | Task 3（`TestCycleBounds`）、Task 4（`TestObserveCounterDeltas`、`TestCycleRollover`、`TestSplitCalibration`） |
| 11 迁移：从第 1 期结构（含数据）升级后数据完整 | Task 1（`openUpgraded`） |
| 12 验收 5：采集端重启后用量不回退、不重复计算 | Task 4（自动）、Task 13 Step 8（真实环境） |
| 第 1 期 17：每个路由有契约测试和角色测试；渠道用 `httptest` 断言请求体 | Task 6（接口描述）、Task 7、10、13（`hubtest.Do` 对每个响应做契约校验；`TestTrafficRoutesRoles` 含匿名、viewer、只读令牌、operator）、Task 11、12 |
| 第 1 期 19.3：共享的 `hub/hubtest`，不另建装配包；先写 `openapi.yaml` 再写基于 `Do` 的测试；`x-min-role`；400 `bad_request` | Task 0 Step 1（`go doc ./hub/hubtest`）、Task 6、Task 7、Task 8 Step 5、Task 10 Step 3–4、Task 13 Step 3–4 |

没有任务的规格条目：无（7.2 第一条属于计划 2，已标注）。

**2. 占位符扫描**

全文没有「TBD / TODO / 稍后实现 / 同 Task N」式的步骤；每个写代码的步骤都给出了完整文件内容。对第 1 期私有代码的接入里，Task 8 Step 6 与 Step 10 已按第 1 期计划 5 的正文写定（`(*Engine).load` 整体替换、`evalMetric` 里 `staleMS` 一行替换）；其余三处（Task 1 Step 4 的 `device_id` 读取处、Task 10 Step 5–8、Task 13 Step 5）以「在 Task 0 定位到的函数里新增以下代码」的形式给出：新增的代码是完整的，定位方法和验收测试（黑盒，不依赖私有名字）是确定的；其中出现的 `e.st`、`e.clk`、`Rule` 等是告警引擎内部的私有名字，不是待设计的内容。服务端装配（Task 5 Step 5、Task 7 Step 4）不在此列：它只用第 1 期规格 19.2 定下的 `a.st`、`a.clk`、`a.cfg`、`a.api`、`a.reportSinks`、`a.background` 和 `// wire:alert` 标记，没有「换成实际名字」的说明。Task 10 Step 5 的静默闭包不再是「按实际名字替换」：它调用的 `silenced(silences, dev, probeID, now)`、`ListSilences`、`GetDevice` 都是已定的签名，代码完整给出。测试代码里没有对已删除的自建装配（`hub/internal/hubtest`、`env.Start`、`env.API`、`AssertContract`、字符串角色）的残留引用。

**3. 类型与命名一致性**

- `store.TrafficPlan` / `store.TrafficUsage` 的字段在 Task 2 定义，Task 3、4、5、7 使用同一组名字（`CycleKind`、`CycleDay`、`CycleDays`、`AnchorAt`、`TZ`、`QuotaBytes`、`Direction`、`ExpiresAt`、`RX`、`TX`、`AdjRX`、`AdjTX`、`LastRXTotal`、`LastTXTotal`）。
- Tx 级函数统一为 `XxxTx(ctx, tx, …)`；「缺失」的约定：`(*Store).GetTrafficPlan` 返回 `ErrNotFound`，`GetTrafficPlanTx`、`LatestTrafficUsage`、`LatestTrafficUsageTx` 返回 `(nil, nil)`——Task 4、7 的调用与此一致。
- `CycleStartMS(p, tMS)`、`CycleEndMS(p, tMS) (int64, bool)` 在 Task 3 定义，Task 4（`currentUsageTx`、`buildStatus`）和 Task 7（`handleHistory`）按同一签名调用。
- `Ledger` 的 `Observe` 签名与 `ingest.Options.OnReport` 一致；`reloadLocked`、`buildStatus`、`Status` 的字段在 Task 4 定义、Task 5 和 7 使用。
- `pickMostSpecific` 在 Task 8 定义，Task 9 的 `escalationRuleFor` 按同一签名调用；「设备 ID 0 = 没有设备」的约定在 Task 1（读取）、Task 8（`pickMostSpecific` 不匹配 `device` 规则）、Task 9（`EscalationCandidate.DeviceID`、`silenced` 钩子）和 Task 10（引擎闭包用 `&store.Device{Name: "hub"}` 作替身）中一致；告警 JSON 里它输出为 `device_id: 0`、`device_name: ""`（Task 1 Step 4、Task 10 Step 3 与 Step 7、`TestAlertListToleratesAlertWithoutDevice`）。
- `noDataWindow(report time.Duration, metric string) time.Duration` 在 Task 8 定义并只在 Task 8 使用；它调用的 `metrics.ExpectedInterval` 签名与第 2 期规格 7.2.1 一致。
- `store.EscalationCandidate`、`EscalationRule`、`RuleEscalation`、`MarkAlertEscalated`、`SetRuleEscalation`、`RuleEscalations` 在 Task 9 定义，Task 10 使用。
- `escalator` 的 `silenced` 字段（`func(ctx context.Context, deviceID, probeID int64) bool`）、`newEscalator`、`run`、`tick`、`candidateProbeID` 在 Task 9 定义，Task 9 的两个测试闭包和 Task 10 Step 5 的引擎闭包都是这个三参数形状；引擎闭包调用的包级函数是 `silenced(silences []store.Silence, dev *store.Device, probeID int64, now time.Time) bool`（计划 2 的 Task 12 之后的签名），`probeID` 原样传入。`store.EscalationCandidate.Key` 在 Task 9 的 Produces、存储实现、`SELECT`/`Scan` 和存储测试的期望值四处一致。
- `hub/hubtest` 的用法与规格 19.3 一致：`hubtest.New(t)` 不带 `Start`；字段只用 `Server`、`Store`、`Clock`、`Bus`、`Secret`、`Ingest`；`Do` 的第一个参数是 `auth.Role`（`auth.RoleViewer`、`auth.RoleOperator`、`auth.RoleAdmin`、`hubtest.Anonymous`、`hubtest.ReadOnly`），返回 `*hubtest.Response`；`JSON(v)` 只有一个参数。`p2Env` 内嵌 `*hubtest.Env`，所以 `env.Do`、`env.Store`、`env.Clock` 直接可用，`env.Ctx`、`env.CreateDevice`、`env.Eventually` 是 `p2Env` 自己的（Task 8 定义，Task 8、10、13 使用）。
- 步骤顺序：流量路径在 Task 6 写进 `openapi.yaml`，Task 7 才有基于 `Do` 的测试；规则/告警的新字段在 Task 10 Step 3 写进去，Step 4 才是测试；渠道类型在 Task 13 Step 3 写进去，Step 4 才是测试。
- 渠道辅助函数统一 `vendor` 前缀（Task 11 定义，Task 12 使用）；渠道类型名 `discordChannel`、`slackChannel`、`gotifyChannel`、`serverchanChannel`、`pushplusChannel`；测试可覆盖的包级变量 `serverchanTurboBase`、`serverchanSC3Base`、`pushplusEndpoint`。
- 测试辅助：`hub/store`（包 `store_test`）用 `newTrafficStore`、`trafficF64`、`trafficI64`、`escExec`；`hub/alert`（包 `alert`）用 `newP2Store`、`p2ExecSQL`、`escFakeSender`；`hub/alert`（包 `alert_test`）用 `p2Env`、`newP2Env`、`itemByName`、`require2xx`、`insertRow`、`baseRule`；`hub/traffic`（包 `traffic_test`）用 `newTrafficAPI`、`call`、`totals`。名字都带了前缀以避开第 1 期测试里可能存在的同名辅助函数（Task 0 Step 5 只检查了产品代码；若测试辅助函数重名，编译器会在第一次运行时报 `redeclared`，改名即可）。
- JSON 字段：流量接口的字段名在 Task 7 的 Go 结构体标签、OpenAPI 片段和测试的解码结构体三处一致（`configured`、`plan`、`usage`、`iface`、`cycle_kind`、`cycle_day`、`cycle_days`、`anchor_at`、`tz`、`quota_bytes`、`direction`、`expires_at`、`price`、`updated_at`、`cycle_start`、`cycle_end`、`rx_bytes`、`tx_bytes`、`adj_rx_bytes`、`adj_tx_bytes`、`used_bytes`、`quota_pct`、`days_left`、`items`、`next_cursor`）；规则的 `escalate_after_sec`、`escalate_channel_ids` 和告警的 `escalated_at` 在 Task 10 的结构体标签、OpenAPI 片段和测试中一致。

自查中修正的问题：派生指标测试里把配额从 1000 改为 1200，使百分比（25、50、125）都能被 `float64` 精确表示，避免 `300/1000*100` 的浮点误差导致断言失败；测试辅助函数统一加了前缀。

与后续定案对齐时的修订（第 1 期规格 19.3、计划 2）：

- 删除自建的 `hub/internal/hubtest` 及其任务；原 Task 6 改为「流量路由的接口描述」（从 Task 7 移出），任务编号不变。Task 7、8、10、13 的黑盒测试全部改写到 `hub/hubtest` 上，引擎装配、建设备、轮询移到 `hub/alert/p2_03_env_test.go` 和 `hub/traffic/routes_test.go`。
- 接口描述步骤前移：Task 10 的原 Step 8 成为 Step 3（其后各步顺延），Task 13 的原 Step 5 成为 Step 3。
- 流量路径的 OpenAPI 片段补上 `x-min-role`，`default` 响应改引用通用的 `#/components/responses/Error`，删掉了自定义的 `TrafficError`。
- 角色测试增加只读令牌（`hubtest.ReadOnly`）：GET 放行，其余 403。
- 无设备告警的 JSON 定为 `device_id: 0`、`device_name: ""`（原文是「0 时省略，由计划 2 定义」）；`TestAlertListToleratesAlertWithoutDevice` 从「只保证不报错」改为断言这个形状。
- `silenced` 按计划 2 的新签名调用；升级器的钩子多了 `probeID`，`EscalationCandidate` 多了 `Key`。
- 迁移 3 的措辞统一为嵌入的 SQL 文件 `hub/store/migrations/0003_v03.sql`，与计划 2 顺序无关，`alerts` 的重建归本计划。
- 400 的错误码 `bad_request` 改为确定的陈述（Task 0 的 A9）。

- 流量历史接口的 `next_cursor` 在最后一页为 `null`（第 1 期规格 19.3、计划 4 的列表约定）：Task 6 的 `TrafficHistory.next_cursor` 是 `nullable: true` 的字符串，Task 7 的 `historyJSON.NextCursor` 与测试的 `historyBody.NextCursor` 都是 `*string`，测试断言最后一页为 `nil`。
- 服务端装配改用第 1 期规格 19.2 的事实名字（`a.st`、`a.clk`、`a.cfg.ReportInterval`、`a.api`、`a.reportSinks`、`a.background`、`// wire:alert`），删除了「换成实际变量名」的说明和 `apiServer`、`previousOnReport` 等占位；Task 0 的 L2 从「定位」改为「确认」。
- 删除 Task 10 Step 5 的三参数 `silenced` 过渡写法；Task 0 新增 Step 0，要求计划 2 先整体执行（并说明本计划 Task 1 可能已随计划 2 执行）。
- 构建与测试命令统一加 `-tags nowebui`（第 1 期约定：触及 `hub/cmd/ovp-hub` 或 `hub/webui` 的构建都带这个标签）。
