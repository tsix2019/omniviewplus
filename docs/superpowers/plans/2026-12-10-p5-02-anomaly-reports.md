# 第 5 期计划 2：异常检测、定期报告 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 给 `ovp-hub` 加上两个互相独立、可分别发布的功能：基于历史基线的异常检测告警类型（`anomaly` 规则），以及按时区定时发送的周报与月报（`reports`），并在网页面板中提供对应的规则表单字段与报告管理页面。

**Architecture:** 异常检测：新包 `hub/baseline` 用 `samples_1h` 中过去 4 周同星期同小时及相邻小时的最多 12 个值计算均值与标准差，按小时缓存在内存；`hub/alert` 的引擎为 `anomaly` 规则新增一个求值函数，复用第 1 期的状态机（`pending → firing → ok`）、去重键、静默与通知路径。定期报告：新包 `hub/report` 由纯函数的调度计算（时区、DST、6 小时补发）、从现有存储查询拼出的类型化报告模型 `Doc`、`html/template` 渲染的 HTML 邮件与纯文本摘要、每分钟一次的调度循环和六条 REST 路由组成；通知沿用第 1 期的 `notify.Dispatcher`，只给 `notify.Message` 增加一个可选的 `HTML` 字段供邮件渠道使用。

**Tech Stack:** Go 1.26、标准库（`html/template`、`time/tzdata`、`math`、`mime/multipart`）、`modernc.org/sqlite`（经 `hub/store`）、`internal/clock`、`github.com/getkin/kin-openapi`（仅测试，经 `hub/hubtest`）；网页：Vue 3、TypeScript、vue-i18n、Vitest。

本文是第 5 期计划 2/3。规格来源：[第 5 期规格](../specs/2026-12-10-phase-5-advanced-spec.md) 第 4 节（C 异常检测）、第 5 节（D 定期报告）、第 9 节验收标准 3、4；并依赖 [第 1 期规格](../specs/2026-12-10-phase-1-core-spec.md) 第 5、8、9、11、19 节与 [第 2 期规格](../specs/2026-12-10-phase-2-deep-monitoring-spec.md) 第 6、7、8.1 节。前置：第 1、2 期全部完成。

## Global Constraints

- Go 模块 `github.com/tsix2019/omniviewplus`，仓库根目录单一模块，`go 1.26`，`CGO_ENABLED=0`，全部静态编译。
- **不新增任何 Go 依赖，也不新增前端依赖。** `html/template`、`time/tzdata`、`mime/multipart` 都在标准库；`kin-openapi` 已在白名单内且只经 `hub/hubtest` 用于测试。
- 代码标识符、注释、提交信息、日志用英文；提交信息用约定式提交（`feat:`、`fix:`、`test:`、`docs:`）。本文说明文字用简体中文。
- 数据库时间一律为 Unix 毫秒整数；REST 的 JSON 字段一律 snake_case，时间一律 Unix 毫秒。
- 所有写操作经 `store.Store.Write`（单一写协程）；读用 `store.Store.Reader()`。
- 所有依赖时间的逻辑通过 `internal/clock.Clock` 注入；测试中不使用固定 `sleep` 等待（出现的 `time.After(5 * time.Second)` 只是「超时即失败」的保护）。
- REST 错误格式 `{"error": {"code": "...", "message": "..."}}`，经 `api.Error(status, code, message)` 返回；本计划使用错误码 `bad_request`（400，第 1 期规格明确「不使用 `invalid_request`」）、`not_found`（404）。
- 每个 REST 路由至少一个用 `hub/hubtest` 的 `Do`（自动对照 `proto/openapi.yaml`）校验响应的契约测试，且有角色限制测试；每个变更操作写审计日志。
- 没有网页构建产物时后端需要构建标签：本文所有 `go build` / `go test` / `go vet` 命令都带 `-tags nowebui`。
- 界面文案全部走语言包，`web/src/i18n/zh-CN.json` 与 `en.json` 的键集合必须一致。服务端生成的告警文字用英文（沿用第 1 期计划 5 的约定）；**报告**按 `reports.locale` 本地化（`en`、`zh-CN`）。
- 规格 C 的固定数值（原样引用）：基线取「过去 4 周同一星期几、同一小时的值（最多 4 个）以及相邻前后各 1 小时的值（共最多 12 个）」；`σ` 取 `max(σ, 0.05·|μ|, 指标最小噪声)`，「最小噪声：百分比类 2，其余为 0」；「样本不足 6 个时该序列不判定」；当前值为「最近 5 分钟的 1 分钟层平均」；`threshold` 默认 3，`duration_sec` 默认 900；恢复带为 `μ ± (threshold − 1)·σ`。
- 规格 D 的固定数值（原样引用）：`send_weekday` 1–7（周一为 1），`send_day` 1–28，`send_minute` 默认 540；「启动后 6 小时内补发一次，超过则跳过」；面板可查看「最近 12 份」，键为 `report:<id>:<period_start>`；邮件为「内联样式、无外部资源、无图片」。
- **两部分独立发布**：Task 1–6 是 C（异常检测），Task 7–14 是 D（定期报告）。两部分没有任何互相依赖的符号；可以只做其中一部分，或以任一顺序做。Task 0 是两部分共用的复核，其中每一项都标了它属于哪一部分。
- **迁移编号**（第 1 期规格 19.3）：迁移文件一律命名为 `hub/store/migrations/000N_v0N.sql`（两位以上时照写，例如 `0010_v10.sql`）。分配：2–4 = 第 2 期，5 = 第 4 期手机端，6 起按第 5 期各计划**实际执行顺序**取下一个空闲编号。本计划有两个迁移，文中称「迁移 A」（C：重建 `alert_rules`）和「迁移 R」（D：新建 `reports`）；C、D 分开发布时**各取各的下一个空闲编号**（例如先做 C 则迁移 A 是 `0006_v06.sql`、之后做 D 时迁移 R 是 `0007_v07.sql`；反过来也一样）。迁移执行器要求编号恰好为 `1..N`，所以**不能跳号、不能占用 5**；确认方法见 Task 0 Step 2。下文用 `000N_v0N.sql` 指代实际文件名。
- 本计划不做：系统日志、MCP（计划 1）；路由器按设备流量、FreeBSD、更多语言（计划 3）。计划 3 新增语言时只需给 `hub/report/locale.go` 的表加一列。

## 文件结构

**C：异常检测**

| 文件 | 动作 | 职责 |
|---|---|---|
| `hub/store/migrations/000N_v0N.sql`（N = 执行时的下一个空闲编号） | 新建 | 迁移 A：重建 `alert_rules`，`kind` 允许 `anomaly`，新增 `direction_both` |
| `hub/store/migrate_p5_02_test.go` | 新建 | 迁移 A 的升级测试（从第 1 期结构带数据升级） |
| `hub/store/alert_rules.go` | 修改 | `AlertRule.DirectionBoth` 及其读写 |
| `hub/store/baseline_queries.go` / `baseline_queries_test.go` | 新建 | 基线与当前值用到的两个只读查询 |
| `hub/baseline/baseline.go` / `baseline_test.go` | 新建 | 取样时刻、均值/标准差/下限、按小时缓存 |
| `hub/alert/anomaly.go` / `anomaly_test.go` | 新建 | 判定纯函数、`evalAnomaly`、告警详情文字；合成序列测试 |
| `hub/alert/`（引擎文件，见 Task 0 的 **L2**） | 修改 | `Engine` 加一个字段，`evalOnce` 的 `switch` 加一个分支 |
| `hub/alert/anomaly_api.go` / `anomaly_api_test.go` | 新建 | 规则负载中 `anomaly` 的校验与默认值 |
| `hub/alert/`（规则路由，见 **L3**） | 修改 | 规则 JSON 加 `direction_both`，`buildRule` 加 `anomaly` 分支 |
| `hub/alert/anomaly_routes_test.go` | 新建 | 规则接口的契约与角色测试（包 `alert`，复用第 1 期的 `newAPIEnv`） |
| `proto/openapi.yaml` | 修改 | `Rule`、`RuleInput`、`Alert` 的 `kind` 枚举与 `direction_both` |
| `web/src/views/anomaly/anomalyRule.ts` / `anomalyRule.test.ts` | 新建 | 表单字段模型、方向换算、校验 |
| `web/src/views/anomaly/AnomalyRuleFields.vue` | 新建 | 规则表单中 `anomaly` 专用的字段与「至少 2 周历史」提示 |
| `web/src/models/rules.ts`、`web/src/components/settings/RuleDialog.vue`（见 **W2**）、`rules.test.ts`、`stores/settings.test.ts`、`api/schema.d.ts`、`web/src/i18n/zh-CN.json`、`en.json` | 修改 | 类型加「异常检测」，挂载上面的组件，条件文案，夹具补 `direction_both` |

**D：定期报告**

| 文件 | 动作 | 职责 |
|---|---|---|
| `hub/store/migrations/000N_v0N.sql`（N = 执行时的下一个空闲编号） | 新建 | 迁移 R：`reports` 表 |
| `hub/store/reports.go` / `reports_test.go` | 新建 | `reports` 读写；报告历史（`settings` 表，保留 12 份）；按时间段统计告警 |
| `hub/report/schedule.go` / `schedule_test.go` | 新建 | 本地时刻换算（DST）、最近一次应发时刻、报告周期 |
| `hub/report/model.go` | 新建 | 报告模型 `Doc` 及各行类型（JSON 即历史存储格式与接口响应） |
| `hub/report/build.go` / `build_test.go` | 新建 | 从存储拼出 `Doc`（手算例为测试） |
| `hub/report/fixture_test.go` | 新建 | 手算例的 SQL 夹具（Task 9、12、13 共用） |
| `hub/report/locale.go` | 新建 | 报告文案表（`en`、`zh-CN`） |
| `hub/report/format.go` / `format_test.go` | 新建 | 数字、字节、时长、日期的排版函数 |
| `hub/report/render.go` / `render_test.go` | 新建 | HTML 邮件与纯文本摘要 |
| `hub/report/testdata/weekly_en.golden.html`、`weekly_zh-CN.golden.html` | 新建 | HTML 金样 |
| `hub/notify/notify.go`、`format.go`、`dispatcher.go`、`email.go` | 修改 | `Message.HTML`、事件 `report`、邮件 `multipart/alternative`、报告不受 `min_severity` 过滤 |
| `hub/notify/report_test.go` | 新建 | 上述四处改动的测试 |
| `hub/statuspage/uptime_export.go` | 新建 | 导出 `DeviceUptime`（转调第 2 期的 `deviceUptime`，保证报告与公开状态页同一算法） |
| `hub/report/service.go` / `service_test.go` | 新建 | `Service`：生成并入历史、投递、每分钟调度、补发规则 |
| `hub/report/routes.go` / `routes_test.go` | 新建 | 六条路由、请求校验 |
| `hub/report/consistency_test.go` | 新建 | 报告数字与接口返回一致的测试 |
| `hub/cmd/ovp-hub/`（含 `// wire:alert` 的文件） | 修改 | 装配 `report.Service` |
| `proto/openapi.yaml` | 修改 | 报告路由与结构 |
| `web/src/views/reports/reportsApi.ts` | 新建 | 报告接口的请求封装（第 1 期 `@/api/client` 的 `apiFetch`） |
| `web/src/views/reports/reportModel.ts` / `reportModel.test.ts` | 新建 | 表单模型、校验、时刻与日期排版 |
| `web/src/views/reports/ReportsView.vue` / `ReportsView.test.ts` | 新建 | 报告列表、编辑对话框、立即发送、删除 |
| `web/src/views/reports/ReportHistoryView.vue` / `ReportHistoryView.test.ts` | 新建 | 历史报告查看 |
| `web/src/router.ts`、`web/src/components/layout/nav.ts`、`nav.test.ts`（见 **W3**）、两份语言包 | 修改 | 路由、设置导航入口、文案 |

---

### Task 0: 复核前提

第 1–2 期的代码在本文写成时还不存在，本文引用的名字来自各期规格与计划。本任务不写代码，只确认它们与实际一致。**任何一项不一致：停下，先对照差异修订本文对应任务（或回头修正前面的实现），再继续。** 把每项的实际结果记到 PR 描述里。只做 C 或只做 D 时，只需核对标了相应字母的项（标「C D」的两边都要）。

**Files:** 无（只读）

**Interfaces:**
- Consumes: 第 1 期规格第 19 节的全部签名；第 1 期计划 3、4、5 与第 2 期计划 3、4 产出的存储方法与引擎内部结构。
- Produces: 一份「定位记录」，后续任务引用其中的名字：后端 **L1**–**L7**，网页 **W1**–**W4**。

- [ ] **Step 1: 确认固定签名**

逐条运行，期望每条恰好一处匹配：

```bash
# C D —— 公共
grep -n '^module github.com/tsix2019/omniviewplus$' go.mod
grep -rn 'func NewFake(start time.Time) \*Fake' internal/clock
grep -rn 'func (f \*Fake) Advance(d time.Duration)' internal/clock
grep -rn 'func (f \*Fake) BlockUntil(n int)' internal/clock
grep -rn 'func Open(ctx context.Context, path string, clk clock.Clock) (\*Store, error)' hub/store
grep -rn 'func (s \*Store) Write(ctx context.Context, fn func(tx \*sql.Tx) error) error' hub/store
grep -rn 'func (s \*Store) Reader() \*sql.DB' hub/store
grep -rn 'ErrNotFound = errors.New' hub/store
grep -rn 'func (s \*Store) CreateDevice(ctx context.Context, name, group, tokenHash, fingerprint string) (int64, error)' hub/store
grep -rn 'func (s \*Store) ListDevices(ctx context.Context) (\[\]Device, error)' hub/store
grep -rn 'func (s \*Server) Handle(pattern string, min auth.Role, h HandlerFunc)' hub/api
grep -rn 'func WriteJSON(w http.ResponseWriter, status int, v any)' hub/api
grep -rn 'func Error(status int, code, message string) error' hub/api
grep -rn 'func DecodeJSON(r \*http.Request, v any) error' hub/api
grep -rn 'func (s \*Server) Audit(r \*http.Request, action, target string, detail any)' hub/api
grep -rn 'func New(t testing.TB, tweak ...func(\*config.Config)) \*Env' hub/hubtest
grep -rn 'func (e \*Env) Do(role auth.Role, method, path string, body any) \*Response' hub/hubtest
grep -rn 'func (r \*Response) JSON(v any)' hub/hubtest
grep -rn 'func (r \*Response) ErrorCode() string' hub/hubtest
grep -rn 'func NewDispatcher(st \*store.Store, box \*secret.Box, clk clock.Clock) \*Dispatcher' hub/notify
grep -rn 'func (d \*Dispatcher) Send(channelIDs \[\]int64, msg Message)' hub/notify
grep -rn 'func (d \*Dispatcher) Close()' hub/notify
grep -rn 'func NewEngine(st \*store.Store, ing \*ingest.Hub, n \*notify.Dispatcher, bus \*stream.Bus, clk clock.Clock, publicURL string) \*Engine' hub/alert
grep -rn 'func (e \*Engine) RegisterRoutes(s \*api.Server)' hub/alert

# C
grep -rn 'func IsPercent(name string) bool' proto/metrics
grep -rn 'func MetricName(s string) bool' proto/validate
grep -rn 'func (s \*Store) LatestLabels(deviceID int64, metric string) \[\]Latest' hub/store
grep -rn 'func (s \*Store) AppendSamples(points \[\]SamplePoint)' hub/store
grep -rn 'func (s \*Store) Flush(ctx context.Context) error' hub/store
grep -rn 'func (s \*Store) CreateAlertRule(ctx context.Context, r \*AlertRule) (int64, error)' hub/store
grep -rn 'func (s \*Store) ListFiringAlerts(ctx context.Context) (\[\]Alert, error)' hub/store

# D
grep -rn 'func (s \*Store) QueryRange(ctx context.Context, deviceIDs \[\]int64, metrics \[\]string, label \*string, fromMS, toMS int64) (\[\]SeriesData, error)' hub/store
grep -rn 'func (s \*Store) OfflineIntervals(ctx context.Context, deviceID, fromMS, toMS int64) (\[\]DownInterval, error)' hub/store
grep -rn 'func (s \*Store) ListExpiryProbes(ctx context.Context) (\[\]ExpiryProbe, error)' hub/store
grep -rn 'func (s \*Store) ListTrafficPlans(ctx context.Context) (\[\]TrafficPlan, error)' hub/store
grep -rn 'func (s \*Store) ListTrafficUsage(ctx context.Context, deviceID, before int64, limit int) (\[\]TrafficUsage, error)' hub/store
grep -rn 'func (s \*Store) ListChannels(ctx context.Context) (\[\]Channel, error)' hub/store
grep -rn 'func (s \*Store) CreateChannel(ctx context.Context, c \*Channel) (int64, error)' hub/store
grep -rn 'func (d \*Dispatcher) SealConfig(cfg json.RawMessage) (\[\]byte, error)' hub/notify
grep -rn 'func Used(direction string, u \*store.TrafficUsage) int64' hub/traffic
grep -rn 'func DaysUntilFull(points \[\]store.Point, nowMS int64) (days float64, ok bool)' hub/attention
grep -rn 'func deviceUptime(down \[\]store.DownInterval, createdAt, fromMS, toMS int64) \*float64' hub/statuspage
grep -rn 'func (s \*Store) GetDevice(ctx context.Context, id int64) (\*Device, error)' hub/store
grep -rn 'func (r Role) AtLeast(min Role) bool' hub/auth
grep -n 'CPUUsage\|MemUsage\|DiskUsage' proto/metrics/names.go
```

再用 `go doc` 核对字段：

| 命令 | 必须看到 | 部分 |
|---|---|---|
| `go doc ./hub/store AlertRule` | 字段 `ID, Name, ScopeType, ScopeValue, Kind, Metric, Label, Op, Threshold, RecoverThreshold *float64, DurationSec int, Severity, RepeatSec int, ChannelIDs []int64, Enabled bool, CreatedAt` | C |
| `go doc ./hub/store Alert` | 字段 `ID, RuleID *int64, DeviceID int64, DeviceName, Key, Kind, Severity, Title, Detail, Value *float64, FiredAt, ResolvedAt *int64` | C |
| `go doc ./hub/store Device` | 字段 `ID, Name, Group, LastSeen, CreatedAt` | D |
| `go doc ./hub/store Point`、`SeriesData` | `Point{TS int64; Avg, Max float64}`、`SeriesData{DeviceID int64; Metric, Label string; Points []Point}` | D |
| `go doc ./hub/store DownInterval`、`ExpiryProbe`、`TrafficPlan`、`TrafficUsage` | `DownInterval{From, To int64}`（`To == 0` 表示仍离线）；`ExpiryProbe{ID, DeviceID int64; Name, Kind string; DaysLeft float64}`；`TrafficPlan` 含 `DeviceID, Direction, QuotaBytes`；`TrafficUsage` 含 `CycleStart` | D |
| `go doc ./hub/notify Message` | 字段 `Event, Severity, Title, Body, Device, URL string` 和 `At time.Time` | D |
| `go doc ./hub/hubtest Env` | 导出字段 `Server *api.Server`、`Store`、`Clock *clock.Fake`、`Bus`、`Secret`、`Ingest`；`Response` 有 `Status int`、`Body []byte` | C D |

`QueryRange` 的两条行为本计划 D 部分直接依赖，读它的实现确认：跨度（`toMS − fromMS`）大于 48 小时时读 `samples_1h`；聚合表的取数条件是 `ts >= fromMS − fromMS % 3600000 AND ts <= toMS`，点数不超过 1000 时逐行原样返回（`Avg`、`Max` 即该行的 `avg`、`max` 列）。

- [ ] **Step 2: 确认迁移机制与下一个空闲编号（C D）**

```bash
ls hub/store/migrations/
grep -n 'breaks the 1..N sequence' hub/store/migrate.go
grep -rn 'alert_rules' hub/store/migrations/
```

期望：文件名形如 `0001_init.sql`，编号连续；`migrate.go` 里有 `1..N` 连续性检查（因此新迁移只能取「现有最大编号 + 1」）。把最大编号记为 **L1**。第三条命令的输出里，对 `alert_rules` 的改动只应有第 1 期的 `CREATE TABLE` 和第 2 期迁移 3 的两条 `ALTER TABLE ... ADD COLUMN escalate_after_sec / escalate_channel_ids`；**若还有别的列、索引或触发器**，Task 1 的重建语句要把它们一并带上（见 Task 1 Step 3 的说明）。

编号 5 按第 1 期规格 19.3 留给第 4 期手机端。若 **L1** 是 4（第 4 期尚未合入）：**停下**，不要占用 5，先与协调者确认（让第 4 期先合入，或由协调者书面改动编号分配）。**L1** ≥ 5 时，本计划下一个迁移的编号就是 **L1** + 1；文件名 `000N_v0N.sql`（例如 L1 = 5 → `0006_v06.sql`，L1 = 9 → `0010_v10.sql`）。已发布的迁移编号不能再改，所以第 5 期各计划之间以**先合入主干**的为准。

- [ ] **Step 3: 定位后端私有实现点（定位记录 L2–L7）**

| 编号 | 要找的东西 | 命令 | 期望 | 用在 |
|---|---|---|---|---|
| L2 | 引擎的求值循环、状态机入口与测试辅助 | `grep -n 'case "metric":\|func (e \*Engine) step(\|func (e \*Engine) evalMetric(\|type input struct\|func fmtNum(\|func metricTitle(' hub/alert/*.go`；`grep -n 'func newEngEnv\|func (e \*engEnv) \(device\|sample\|rule\|tick\|firing\|all\|exec\)\|func eventsOf\|func f64' hub/alert/*_test.go` | `evalOnce` 里有 `switch r.Kind`，分支形如 `e.evalMetric(ctx, nowMS, dev, r, sil, live)`；`step(ctx context.Context, nowMS int64, in input)`；`input` 有字段 `key, dev, rule, kind, severity, title, detail, value, breach, recovered, silenced`；`fmtNum(v float64) string`、`metricTitle(r *store.AlertRule, dev *store.Device, label string) string`；测试辅助 `newEngEnv(t)` 及其方法都在，`engEnv` 有字段 `st, clk, eng, out` | Task 4 |
| L3 | 规则路由的结构体、构造函数与接口测试辅助 | `grep -n 'type ruleJSON struct\|type ruleInput struct\|func toRuleJSON\|func (e \*Engine) buildRule\|func badRequest' hub/alert/*.go`；`grep -n 'func newAPIEnv\|func (e \*apiEnv) \(call\|auditCount\|checkRoles\)\|func into\[\|type roleCase struct' hub/alert/*_test.go` | 五处都在；`badRequest` 是 `func badRequest(format string, args ...any) error`；`buildRule` 里有 `switch r.Kind` 和 `default:` 报错分支；测试辅助 `newAPIEnv(t) *apiEnv`、`call(role, method, path, body) *hubtest.Response`、`into[T](t, rec, wantStatus) T`、`auditCount(action) int`、`checkRoles([]roleCase)`、`roleCase{method, path, body, min}` 都在 | Task 5 |
| L4 | `alert_rules` 的读写语句 | `grep -n 'alertRuleCols\|func scanAlertRule' hub/store/alert_rules.go` | 常量 `alertRuleCols` 与 `scanAlertRule` 都在；记下第 2 期有没有往这些语句里加列（`grep -n 'escalate' hub/store/alert_rules.go`，按第 2 期计划 3 应当没有——升级字段走单独的 `escalation.go`） | Task 1 |
| L5 | 通知的四个改动点 | `grep -n 'func (m Message) Subject() string\|EventSecurity *=' hub/notify/*.go`；`grep -n 'SeverityAtLeast(msg.Severity' hub/notify/dispatcher.go`；`grep -n 'func buildEmail(c emailConfig, msg Message) \[\]byte' hub/notify/email.go` | `Subject` 里有按 `m.Event` 的 `switch`；`Send` 里有一行 `if msg.Event != EventSecurity && !SeverityAtLeast(msg.Severity, c.MinSeverity) {`；`buildEmail` 在 | Task 11 |
| L6 | `serve` 的装配点 | `grep -rn 'wire:alert' hub/cmd/ovp-hub/`；在该文件里 `grep -n 'notify.NewDispatcher\|a.background(' <文件>` | 标记恰好一处；其后有 `disp := notify.NewDispatcher(a.st, a.box, a.clk)`（第 1 期计划 5 的写法，变量名 `disp`；不符即停止）和 `a.background(...)` 的用法；`a.api`、`a.cfg.PublicURL` 可用 | Task 13 |
| L7 | 时区数据是否已内嵌 | `grep -rn '"time/tzdata"' --include='*.go' .` | 有或没有都可以；Task 8 无论如何会在 `hub/report` 里再匿名导入一次（重复导入无害） | Task 8 |

再确认两条接口行为（C D）：

```bash
grep -rhno 'Error([a-zA-Z.0-9]*, "[a-z_]*"' hub | sed 's/.*"\(.*\)"/\1/' | sort | uniq -c
```

期望：输出包含 `bad_request` 与 `not_found`。若第 1 期用了别的名字，本文代码里的这两个码相应替换。

- [ ] **Step 4: 定位网页实现点（定位记录 W1–W4）**

网页任务（Task 6、Task 14）直接改第 1 期网页（`2026-12-10-p1-06-web.md`）与第 2 期网页（`2026-12-10-p2-06-web.md`）建立的文件，没有适配层。下面逐项确认这些文件与两份计划写的一致；不一致时停下，先对照那两份计划。

| 编号 | 要确认的东西 | 命令 | 期望 / 用在 |
|---|---|---|---|
| W1 | 语言包与键一致性测试 | `head -5 web/src/i18n/en.json; ls web/src/i18n/i18n.test.ts web/src/i18n/dynamic-keys.test.ts; grep -n 'RULE_KINDS.map' web/src/i18n/dynamic-keys.test.ts` | 语言包是**嵌套对象**；`i18n.test.ts` 检查两份语言包键集合一致；`dynamic-keys.test.ts`（p1-06 Task 21）用 `RULE_KINDS.map((k) => \`rules.kind.${k}\`)` 检查运行时拼出的键（所以 Task 6 给 `RULE_KINDS` 加 `anomaly` 时要同时加 `rules.kind.anomaly`）。Task 6、14 |
| W2 | 告警规则的模型与对话框 | `grep -n 'export const RULE_KINDS\|export interface RuleForm\|export function formToRuleInput\|export function ruleToForm\|export function validateRuleForm\|export function ruleCondition\|escalate_after_sec' web/src/models/rules.ts; grep -n 'const form = reactive<RuleForm>\|store.saveRule(formToRuleInput(form)\|v-if="form.kind === .metric.\|EscalationFields' web/src/components/settings/RuleDialog.vue` | 模型在 `web/src/models/rules.ts`（p1-06 Task 20，p2-06 Task 15 Step 7.1 加了升级字段）；对话框是 `web/src/components/settings/RuleDialog.vue`：表单是 `const form = reactive<RuleForm>(…)`（字段 `kind`、`metric`、`label`、`op`、`threshold`/`recover`/`duration_sec` 为字符串），类型下拉框按 `RULE_KINDS` 渲染 `t(\`rules.kind.${k}\`)`，`<template v-if="form.kind === 'metric'">` 包着指标、标签、比较符、阈值、恢复阈值，`submit()` 里 `await store.saveRule(formToRuleInput(form), props.rule?.id)`；列表 `SettingsRulesView.vue` 用 `ruleCondition(r)` 描述条件。Task 6 |
| W3 | 路由表与设置导航 | `grep -n "name: 'settings-rules'\|name: 'settings-status-pages'" web/src/router.ts; grep -n 'export const SETTINGS_NAV' -A 10 web/src/components/layout/nav.ts; grep -n 'SETTINGS_NAV' web/src/components/layout/nav.test.ts` | 设置页是父路由 `/settings`（`SettingsLayout.vue`）下的 `children`，子路由写法 `{ path: 'rules', name: 'settings-rules', component: () => import('./views/SettingsRulesView.vue'), meta: { minRole: 'operator', titleKey: 'settings.nav.rules' } }`；设置导航是 `nav.ts` 的 `SETTINGS_NAV`（p2-06 Task 20 Step 7 的八项版本，`SettingsNav.vue` 按它渲染），`nav.test.ts` 断言它的内容。Task 14 |
| W4 | 页面外壳与卡片 | `ls web/src/components/GlassCard.vue web/src/components/Dialog.vue; grep -n '^\.btn {\|^\.input {\|^\.select {\|^\.muted {\|^\.stack {' web/src/styles/base.css` | 卡片用默认导入的 `@/components/GlassCard.vue`，对话框用 `@/components/Dialog.vue`（本地名 `AppDialog`），按钮与输入框用第 1 期 `base.css` 的 `btn`、`btn--primary`、`input`、`select`、`muted`、`stack`。Task 6、14 |
| W5 | 第 1 期网页模块与第 2 期测试辅助 | `grep -n 'export async function apiFetch\|export class ApiError' web/src/api/client.ts; grep -n 'export type Schemas' web/src/api/types.ts; grep -n 'export function pushToast' web/src/components/toast.ts; grep -n 'export function confirmAction' web/src/composables/useConfirm.ts; grep -n 'export function formatPercent\|export function formatBytes\|export function formatDateTime' web/src/utils/format.ts; grep -n 'export function timeZones\|export function localTimeZone' web/src/utils/timezones.ts; grep -n 'function ensureLoaded\|function deviceName' web/src/stores/overview.ts; grep -n 'export function mountOptions' web/src/test/mount.ts; grep -n 'export function signInAs' web/src/test/session.ts` | 每条都有输出。Task 14 的网页代码直接用这些名字：`apiFetch<T>(method, path, body?)`（非 2xx 抛 `ApiError`）、`type Schemas`、`pushToast({ kind, message })`、`confirmAction({ title, message, confirmLabel?, danger? })`、`formatPercent(n, digits = 1)`、`formatBytes(n)`、`formatDateTime(ms, locale?)`、`timeZones()`、`localTimeZone()`、`useOverviewStore()` 的 `devices`、`groups`、`ensureLoaded()`、`deviceName(id: number)`；测试 `vi.mock('@/api/client', …)` 替换 `apiFetch`，挂载用 `mountOptions()`。Task 14 |

测试命令：`grep -n '"scripts"' -A 10 web/package.json`，期望有 `test`（`vitest run`）、`typecheck`、`build`、`gen:api`，**没有** `lint`。Task 6 按 `pnpm --dir web test` / `pnpm --dir web typecheck` 书写；Task 14 按第 2 期网页计划的写法 `pnpm --dir web exec vitest run <文件>`、`pnpm --dir web run typecheck`、`pnpm --dir web run gen:api` 书写，两者指同一组脚本。

- [ ] **Step 5: 确认没有命名冲突**

```bash
ls hub/baseline hub/report web/src/views/anomaly web/src/views/reports 2>/dev/null
grep -rn 'func (s \*Store) HourlyAvgAt\|func (s \*Store) MinuteAvgs\|type Report struct\|func (s \*Store) AlertCountsFired\|EventReport\|func (e \*Engine) evalAnomaly\|func normalizeAnomaly\|func DeviceUptime' hub
grep -n '/api/v1/reports\|direction_both' proto/openapi.yaml
grep -n '"anomaly"\|"reports"' web/src/i18n/en.json
```

期望：四条命令都没有输出。

- [ ] **Step 6: 确认基线是绿的**

Run: `go build -tags nowebui ./... && go test -tags nowebui ./hub/... ./proto/... ./internal/clock/...`
Expected: 全部 `ok`，没有 `FAIL`。

Run: `pnpm --dir web test && pnpm --dir web typecheck`
Expected: 全部通过。

---

## C：异常检测（Task 1–6）

统计定义（本部分所有任务共用；两位实现者必须得到完全相同的数字）：

1. **取样时刻。** 设求值时刻为 `now`（Unix 毫秒），`H = now − now mod 3600000`（当前小时的起点，UTC）。对 `w ∈ {4,3,2,1}`、`d ∈ {−1,0,+1}`，取样时刻为 `H − w·604800000 + d·3600000`，共 12 个，按升序排列。全部按 UTC 计算，不随时区或夏令时调整。
2. **取样 SQL。** 值为这些时刻在 `samples_1h` 中该序列的 `avg` 列：

   ```sql
   SELECT h.avg FROM series AS s JOIN samples_1h AS h ON h.series_id = s.id
   WHERE s.device_id = ? AND s.metric = ? AND s.label = ? AND h.ts IN (?,?,?,?,?,?,?,?,?,?,?,?)
   ORDER BY h.ts
   ```

   某个时刻没有行（设备当时离线、历史不足、已过保留期）就少一个样本，**不插值、不补零**。
3. **均值与标准差。** 设取到 `n` 个值 `x₁…xₙ`（按 `ts` 升序，求和也按这个顺序）。`n < 6` 时该序列本小时不判定。否则 `μ = (Σxᵢ)/n`，`s = sqrt(Σ(xᵢ−μ)²/(n−1))`（样本标准差，除以 `n−1`），`σ = max(s, 0.05·|μ|, floor)`，其中 `floor = 2`（当 `metrics.IsPercent(metric)` 为真）或 `0`。
4. **当前值。** 设 `M = now − now mod 60000`。取 `samples_1m` 中该序列 `M − 300000 <= ts < M` 的行（即当前分钟之前的 5 个完整分钟），当前值 `c` 为这些行 `avg` 列的算术平均（不按 `n` 加权，按 `ts` 升序求和）。一行都没有时视为无数据：本周期对该序列什么都不做（不触发、不恢复、`pending` 原样保留）。
5. **判定。** 设规则灵敏度为 `T`（`threshold`）。偏高侧启用当且仅当 `direction_both = 1` 或 `op = '>'`；偏低侧启用当且仅当 `direction_both = 1` 或 `op = '<'`。
   - 越界（进入 `pending`）：偏高侧启用且 `c > μ + T·σ`，或偏低侧启用且 `c < μ − T·σ`。
   - 已恢复：每个启用的一侧都回到恢复带内，即（偏高侧未启用或 `c <= μ + (T−1)·σ`）且（偏低侧未启用或 `c >= μ − (T−1)·σ`）。
   - 介于两者之间：保持原状态（`firing` 不恢复；`pending` 因不再越界而取消，与第 1 期指标规则一致）。
6. **缓存。** 每个 `(设备, 指标, 标签)` 的 `(μ, σ, n)` 在第一次用到时计算，在同一个 `H` 内复用；`H` 变化时整张缓存丢弃。计算出「不判定」的结果同样缓存到该小时结束；查询出错不缓存。

**手算例**（Task 3 用作测试用例）。指标 `cpu.usage`（百分比类），12 个时刻取到 10 个值（第 2 周的 `+1h` 和第 4 周的 `−1h` 没有数据）：

| 周 | `−1h` | `0` | `+1h` |
|---|---|---|---|
| 4 周前 | — | 43 | 47 |
| 3 周前 | 36 | 40 | 44 |
| 2 周前 | 40 | 44 | — |
| 1 周前 | 38 | 42 | 46 |

`Σx = 43+47+36+40+44+40+44+38+42+46 = 420`，`n = 10`，`μ = 42`。偏差为 `1, 5, −6, −2, 2, −2, 2, −4, 0, 4`，平方和 `1+25+36+4+4+4+4+16+0+16 = 110`，`s = sqrt(110/9) = sqrt(12.2222…) = 3.4960295`。`0.05·|μ| = 2.1`，`floor = 2`，所以 `σ = 3.4960295`。`T = 3` 时触发带为 `42 ± 10.4880885 = [31.5119115, 52.4880885]`，恢复带为 `42 ± 6.9920590 = [35.0079410, 48.9920590]`。于是：`c = 52.5` 越界；`c = 50` 不越界也未恢复；`c = 48.99` 已恢复；`c = 31` 只在偏低侧启用时越界。

第二个例子（下限起作用）：6 个值 `50, 50, 51, 49, 50, 50`，`μ = 50`，平方和 `2`，`s = sqrt(2/5) = 0.6324555`，`0.05·|μ| = 2.5`，所以 `σ = 2.5`，`T = 3` 的触发带为 `[42.5, 57.5]`。

---

### Task 1: 迁移 A 与 `AlertRule.DirectionBoth`

**Files:**
- Create: `hub/store/migrations/000N_v0N.sql`（N = 执行本任务时的 **L1** + 1，见 Task 0 Step 2；例如 `0006_v06.sql`）
- Create: `hub/store/migrate_p5_02_test.go`
- Create（若不存在）: `hub/store/testdata/schema_v1.sql`
- Modify: `hub/store/alert_rules.go`
- Test: `hub/store/alert_rules_p5_02_test.go`

**Interfaces:**
- Consumes:
  - `store.Open(ctx context.Context, path string, clk clock.Clock) (*store.Store, error)`：打开时把数据库迁移到最新版本；迁移文件为 `hub/store/migrations/000N_v0N.sql`（执行器只解析第一个 `_` 之前的数字），每个文件在一个事务里执行，编号必须连续。
  - `(*store.Store).Reader() *sql.DB`、`(*store.Store).Write(ctx, func(tx *sql.Tx) error) error`、`(*store.Store).Close() error`、`store.ErrNotFound`。
  - `clock.NewFake(start time.Time) *clock.Fake`。
  - 第 2 期之后的 `alert_rules` 列：第 1 期的 16 列（`id, name, scope_type, scope_value, kind, metric, label, op, threshold, recover_threshold, duration_sec, severity, repeat_sec, channel_ids, enabled, created_at`）加 `escalate_after_sec INTEGER NOT NULL DEFAULT 0`、`escalate_channel_ids TEXT NOT NULL DEFAULT '[]'`。
  - `store.AlertRule`、`CreateAlertRule`、`UpdateAlertRule`、`GetAlertRule`、`ListAlertRules`（第 1 期计划 5）。
- Produces:
  - `alert_rules.kind` 的 CHECK 为 `kind IN ('offline','metric','probe','anomaly')`；新列 `alert_rules.direction_both INTEGER NOT NULL DEFAULT 0`。
  - `store.AlertRule` 新增字段 `DirectionBoth bool`（只对 `Kind == "anomaly"` 有意义）；`CreateAlertRule`、`UpdateAlertRule` 写入它，`GetAlertRule`、`ListAlertRules` 读出它。签名不变。
  - 测试辅助（`hub/store/migrate_p5_02_test.go`，包 `store_test`）：`func p502OpenFromV1(t *testing.T, fixture ...string) *store.Store`——建一个第 1 期结构（`user_version = 1`）的库，执行 `fixture` 中的语句，再用 `store.Open` 打开（于是之后的全部迁移都在已有数据上执行）。

- [ ] **Step 1: 准备第 1 期结构夹具**

第 2 期计划 3 已经建过这个文件；没有时用同一条命令从规格提取（不要手抄）：

```bash
test -f hub/store/testdata/schema_v1.sql || {
  mkdir -p hub/store/testdata
  awk '/^### 8\.3 /{s=1} s&&/^```sql/{f=1;next} f&&/^```/{exit} f' \
    docs/superpowers/specs/2026-12-10-phase-1-core-spec.md > hub/store/testdata/schema_v1.sql
}
grep -c '^CREATE TABLE' hub/store/testdata/schema_v1.sql
```

Expected: 输出 `19`。

- [ ] **Step 2: 写失败的测试**

写入 `hub/store/migrate_p5_02_test.go`：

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

// p502OpenFromV1 builds a phase-1 database (user_version = 1), runs the
// fixture statements on it and then opens it through store.Open, so every
// later migration runs against existing data.
func p502OpenFromV1(t *testing.T, fixture ...string) *store.Store {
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
	for _, q := range append([]string{string(schema), `PRAGMA user_version = 1`}, fixture...) {
		if _, err := raw.Exec(q); err != nil {
			t.Fatalf("fixture %q: %v", q, err)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(context.Background(), path, clock.NewFake(time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatalf("open upgraded db: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func p502Exec(t *testing.T, st *store.Store, query string, args ...any) error {
	t.Helper()
	return st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(query, args...)
		return err
	})
}

func TestMigrationAnomalyRebuildsAlertRules(t *testing.T) {
	st := p502OpenFromV1(t,
		`INSERT INTO alert_rules (id, name, scope_type, scope_value, kind, metric, label, op, threshold,
		   recover_threshold, duration_sec, severity, repeat_sec, channel_ids, enabled, created_at)
		 VALUES (7, 'High CPU usage', 'group', 'edge', 'metric', 'cpu.usage', '', '>', 90,
		   80, 300, 'critical', 600, '[3,5]', 0, 1234)`,
		`INSERT INTO alert_rules (id, name, scope_type, kind, created_at) VALUES (9, 'Device offline', 'global', 'offline', 1235)`)
	db := st.Reader()

	var (
		name, scopeType, scopeValue, kind, metric, label, op, severity, channels, escChannels string
		threshold                                                                             float64
		recover                                                                               sql.NullFloat64
		duration, repeat, enabled, created, escAfter, both                                    int64
	)
	if err := db.QueryRow(`SELECT name, scope_type, scope_value, kind, metric, label, op, threshold, recover_threshold,
		duration_sec, severity, repeat_sec, channel_ids, enabled, created_at, escalate_after_sec, escalate_channel_ids,
		direction_both FROM alert_rules WHERE id = 7`).Scan(&name, &scopeType, &scopeValue, &kind, &metric, &label, &op,
		&threshold, &recover, &duration, &severity, &repeat, &channels, &enabled, &created, &escAfter, &escChannels, &both); err != nil {
		t.Fatal(err)
	}
	if name != "High CPU usage" || scopeType != "group" || scopeValue != "edge" || kind != "metric" || metric != "cpu.usage" ||
		label != "" || op != ">" || threshold != 90 || !recover.Valid || recover.Float64 != 80 || duration != 300 ||
		severity != "critical" || repeat != 600 || channels != "[3,5]" || enabled != 0 || created != 1234 {
		t.Fatal("the phase-1 rule row was not copied unchanged")
	}
	if escAfter != 0 || escChannels != "[]" || both != 0 {
		t.Fatalf("new column defaults = (%d, %q, %d), want (0, \"[]\", 0)", escAfter, escChannels, both)
	}

	// Column defaults survive the rebuild.
	if err := db.QueryRow(`SELECT label, op, recover_threshold, severity, repeat_sec, enabled FROM alert_rules WHERE id = 9`).
		Scan(&label, &op, &recover, &severity, &repeat, &enabled); err != nil {
		t.Fatal(err)
	}
	if label != "*" || op != ">" || recover.Valid || severity != "warning" || repeat != 1800 || enabled != 1 {
		t.Fatalf("defaults of rule 9 changed: %q %q %v %q %d %d", label, op, recover.Valid, severity, repeat, enabled)
	}

	// kind 'anomaly' is accepted now and ids continue after the copied rows.
	if err := p502Exec(t, st, `INSERT INTO alert_rules (name, scope_type, kind, metric, label, threshold, duration_sec, direction_both, created_at)
		VALUES ('CPU anomaly', 'global', 'anomaly', 'cpu.usage', '', 3, 900, 1, 2000)`); err != nil {
		t.Fatalf("kind 'anomaly' rejected: %v", err)
	}
	var id int64
	if err := db.QueryRow(`SELECT id FROM alert_rules WHERE kind = 'anomaly'`).Scan(&id); err != nil || id != 10 {
		t.Fatalf("anomaly rule id = %d (%v), want 10", id, err)
	}

	// The other CHECK constraints are still in force.
	for what, q := range map[string]string{
		"kind":       `INSERT INTO alert_rules (name, scope_type, kind, created_at) VALUES ('x', 'global', 'bogus', 1)`,
		"scope_type": `INSERT INTO alert_rules (name, scope_type, kind, created_at) VALUES ('x', 'planet', 'metric', 1)`,
		"op":         `INSERT INTO alert_rules (name, scope_type, kind, op, created_at) VALUES ('x', 'global', 'metric', '=', 1)`,
		"severity":   `INSERT INTO alert_rules (name, scope_type, kind, severity, created_at) VALUES ('x', 'global', 'metric', 'fatal', 1)`,
	} {
		if err := p502Exec(t, st, q); err == nil {
			t.Errorf("the %s CHECK accepted an invalid value", what)
		}
	}

	var leftovers int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name = 'alert_rules_new'`).Scan(&leftovers); err != nil {
		t.Fatal(err)
	}
	if leftovers != 0 {
		t.Error("alert_rules_new still exists")
	}
}
```

写入 `hub/store/alert_rules_p5_02_test.go`：

```go
package store_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

func TestAlertRuleDirectionBothRoundTrip(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "ovp.db"), clock.NewFake(time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	r := store.AlertRule{Name: "CPU anomaly", ScopeType: "global", Kind: "anomaly", Metric: "cpu.usage", Label: "",
		Op: ">", Threshold: 3, DurationSec: 900, Severity: "warning", RepeatSec: 1800, Enabled: true, CreatedAt: 1, DirectionBoth: true}
	id, err := st.CreateAlertRule(ctx, &r)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := st.GetAlertRule(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != "anomaly" || !got.DirectionBoth || got.Threshold != 3 || got.DurationSec != 900 {
		t.Fatalf("round trip: %+v", got)
	}

	got.DirectionBoth, got.Op = false, "<"
	if err := st.UpdateAlertRule(ctx, got); err != nil {
		t.Fatal(err)
	}
	list, err := st.ListAlertRules(ctx)
	if err != nil || len(list) != 1 || list[0].DirectionBoth || list[0].Op != "<" {
		t.Fatalf("after update: %v %+v", err, list)
	}
}
```

- [ ] **Step 3: 运行，确认失败**

Run: `go test -tags nowebui ./hub/store/ -run 'TestMigrationAnomaly|TestAlertRuleDirectionBoth' -v`
Expected: 编译失败，`unknown field DirectionBoth in struct literal of type store.AlertRule`。

- [ ] **Step 4: 写迁移 A**

先重新确认编号：`ls hub/store/migrations/ | tail -1`，N = 它的编号 + 1（必须 ≥ 6）。写入 `hub/store/migrations/000N_v0N.sql`（例如 `0006_v06.sql`）：

```sql
-- alert_rules: rebuilt because SQLite cannot alter a CHECK constraint.
--   kind gains 'anomaly'; direction_both is new (1 = report deviations in both directions).
-- Every other column, default and constraint is unchanged.
CREATE TABLE alert_rules_new (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  scope_type TEXT NOT NULL CHECK (scope_type IN ('global','group','device')),
  scope_value TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL CHECK (kind IN ('offline','metric','probe','anomaly')),
  metric TEXT NOT NULL DEFAULT '',
  label TEXT NOT NULL DEFAULT '*',
  op TEXT NOT NULL DEFAULT '>' CHECK (op IN ('>','<')),
  threshold REAL NOT NULL DEFAULT 0,
  recover_threshold REAL,
  duration_sec INTEGER NOT NULL DEFAULT 0,
  severity TEXT NOT NULL DEFAULT 'warning' CHECK (severity IN ('info','warning','critical')),
  repeat_sec INTEGER NOT NULL DEFAULT 1800,
  channel_ids TEXT NOT NULL DEFAULT '[]',
  enabled INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL,
  escalate_after_sec INTEGER NOT NULL DEFAULT 0,
  escalate_channel_ids TEXT NOT NULL DEFAULT '[]',
  direction_both INTEGER NOT NULL DEFAULT 0
);
INSERT INTO alert_rules_new (id, name, scope_type, scope_value, kind, metric, label, op, threshold, recover_threshold,
                             duration_sec, severity, repeat_sec, channel_ids, enabled, created_at,
                             escalate_after_sec, escalate_channel_ids)
  SELECT id, name, scope_type, scope_value, kind, metric, label, op, threshold, recover_threshold,
         duration_sec, severity, repeat_sec, channel_ids, enabled, created_at,
         escalate_after_sec, escalate_channel_ids
  FROM alert_rules;
DROP TABLE alert_rules;
ALTER TABLE alert_rules_new RENAME TO alert_rules;
```

三点说明：

- 列清单与第 1 期规格 8.3 的 `alert_rules` 加第 2 期规格第 6 节迁移 3 的两列逐列对照过。**若 Task 0 Step 2 发现 `alert_rules` 还有别的列**：把它们同时加进 `alert_rules_new` 的定义和 `INSERT ... SELECT` 的两处列清单，否则数据会丢。若发现它有索引或触发器：`DROP TABLE` 会连带删掉它们，在文件末尾按原定义重建。
- 没有任何表以外键引用 `alert_rules`（`alerts.rule_id` 是普通整数列），所以在 `foreign_keys=ON` 下删表是安全的，`alerts` 里的 `rule_id` 因为 `id` 原样拷贝而继续有效。
- 迁移执行器把整个文件放在一个事务里执行，中途失败时 `alert_rules` 原样保留。

- [ ] **Step 5: 让 `AlertRule` 读写 `direction_both`**

在 `hub/store/alert_rules.go` 中做四处修改（**L4**）。下面给出的是第 1 期计划 5 的原文加上 `direction_both`；若第 2 期在这些语句里加过别的列，保留它们，只追加 `direction_both`。

1. 结构体 `AlertRule` 末尾追加一个字段：

```go
	DirectionBoth    bool // kind "anomaly" only: report deviations above and below the baseline
```

并把 `Kind` 字段的注释改为 `// offline | metric | probe | anomaly`。

2. `alertRuleCols` 与 `scanAlertRule` 整体替换为：

```go
const alertRuleCols = `id,name,scope_type,scope_value,kind,metric,label,op,threshold,recover_threshold,` +
	`duration_sec,severity,repeat_sec,channel_ids,enabled,created_at,direction_both`

func scanAlertRule(sc interface{ Scan(dest ...any) error }) (AlertRule, error) {
	var r AlertRule
	var ids string
	err := sc.Scan(&r.ID, &r.Name, &r.ScopeType, &r.ScopeValue, &r.Kind, &r.Metric, &r.Label, &r.Op, &r.Threshold,
		&r.RecoverThreshold, &r.DurationSec, &r.Severity, &r.RepeatSec, &ids, &r.Enabled, &r.CreatedAt, &r.DirectionBoth)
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
```

3. `CreateAlertRule` 整体替换为：

```go
func (s *Store) CreateAlertRule(ctx context.Context, r *AlertRule) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO alert_rules(name,scope_type,scope_value,kind,metric,label,op,threshold,recover_threshold,
				duration_sec,severity,repeat_sec,channel_ids,enabled,created_at,direction_both)
			 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			r.Name, r.ScopeType, r.ScopeValue, r.Kind, r.Metric, r.Label, r.Op, r.Threshold, r.RecoverThreshold,
			r.DurationSec, r.Severity, r.RepeatSec, channelIDsJSON(r.ChannelIDs), r.Enabled, r.CreatedAt, r.DirectionBoth)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}
```

4. `UpdateAlertRule` 整体替换为：

```go
// UpdateAlertRule overwrites every column except id and created_at.
func (s *Store) UpdateAlertRule(ctx context.Context, r *AlertRule) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`UPDATE alert_rules SET name=?,scope_type=?,scope_value=?,kind=?,metric=?,label=?,op=?,threshold=?,
				recover_threshold=?,duration_sec=?,severity=?,repeat_sec=?,channel_ids=?,enabled=?,direction_both=? WHERE id=?`,
			r.Name, r.ScopeType, r.ScopeValue, r.Kind, r.Metric, r.Label, r.Op, r.Threshold, r.RecoverThreshold,
			r.DurationSec, r.Severity, r.RepeatSec, channelIDsJSON(r.ChannelIDs), r.Enabled, r.DirectionBoth, r.ID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}
```

`UpdateAlertRule` 不写 `escalate_*` 两列，所以第 2 期的升级设置在更新规则时保持不变（它们由 `SetRuleEscalation` 单独写）。

- [ ] **Step 6: 运行，确认通过**

Run: `go test -tags nowebui ./hub/store/ -run 'TestMigrationAnomaly|TestAlertRuleDirectionBoth' -v`
Expected: `--- PASS: TestMigrationAnomalyRebuildsAlertRules`、`--- PASS: TestAlertRuleDirectionBothRoundTrip`。

Run: `go test -tags nowebui ./hub/...`
Expected: 全部 `ok`。若某个旧测试断言了「最高迁移版本等于某个数」而失败（`grep -rn 'user_version\|SchemaVersion' hub --include='*_test.go'` 可找到），把那个数改成新的最大编号——这是迁移增加后的预期变化，不是缺陷。

- [ ] **Step 7: 提交**

```bash
git add hub/store/migrations hub/store/testdata hub/store/migrate_p5_02_test.go hub/store/alert_rules.go hub/store/alert_rules_p5_02_test.go
git commit -m "feat(store): allow anomaly alert rules and add direction_both"
```

---

### Task 2: 基线与当前值的存储查询

**Files:**
- Create: `hub/store/baseline_queries.go`
- Test: `hub/store/baseline_queries_test.go`

**Interfaces:**
- Consumes:
  - `(*Store).Reader() *sql.DB`、`(*Store).Write(ctx, func(tx *sql.Tx) error) error`、`store.Open`、`(*Store).CreateDevice(ctx, name, group, tokenHash, fingerprint string) (int64, error)`。
  - 表 `series(id, device_id, metric, label, …)`，`(device_id, metric, label)` 唯一；`samples_1h(series_id, ts, avg, max, n)`（`ts` 为小时起点）；`samples_1m(series_id, ts, avg, max, n)`（`ts` 为分钟起点）。两张样本表对 `series_id` 没有外键。
- Produces（包 `store`）：

```go
// HourlyAvgAt returns the avg column of the samples_1h rows of one series
// whose ts is one of tss, ordered by ts ascending. Hours without a row are
// simply absent from the result; an unknown series yields an empty result.
func (s *Store) HourlyAvgAt(ctx context.Context, deviceID int64, metric, label string, tss []int64) ([]float64, error)

// MinuteAvgs returns the avg column of the samples_1m rows of one series with
// fromMS <= ts < toMS, ordered by ts ascending.
func (s *Store) MinuteAvgs(ctx context.Context, deviceID int64, metric, label string, fromMS, toMS int64) ([]float64, error)
```

- [ ] **Step 1: 写失败的测试**

写入 `hub/store/baseline_queries_test.go`：

```go
package store_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

func p502Store(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"),
		clock.NewFake(time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func p502MustExec(t *testing.T, st *store.Store, query string, args ...any) {
	t.Helper()
	if err := st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(query, args...)
		return err
	}); err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}

func TestHourlyAvgAtAndMinuteAvgs(t *testing.T) {
	st := p502Store(t)
	ctx := context.Background()
	dev, err := st.CreateDevice(ctx, "web-1", "", "hash-web-1", "")
	if err != nil {
		t.Fatal(err)
	}
	other, err := st.CreateDevice(ctx, "web-2", "", "hash-web-2", "")
	if err != nil {
		t.Fatal(err)
	}
	p502MustExec(t, st, `INSERT INTO series (id, device_id, metric, label) VALUES (11, ?, 'disk.usage', '/')`, dev)
	p502MustExec(t, st, `INSERT INTO series (id, device_id, metric, label) VALUES (12, ?, 'disk.usage', '/data')`, dev)
	p502MustExec(t, st, `INSERT INTO series (id, device_id, metric, label) VALUES (13, ?, 'disk.usage', '/')`, other)

	const hour, minute = int64(3_600_000), int64(60_000)
	base := int64(1_800_000_000_000) - int64(1_800_000_000_000)%hour
	for _, r := range []struct {
		series int64
		ts     int64
		avg    float64
	}{
		{11, base + 2*hour, 30}, {11, base, 10}, {11, base + hour, 20}, {11, base + 5*hour, 60},
		{12, base, 99}, {13, base, 77},
	} {
		p502MustExec(t, st, `INSERT INTO samples_1h (series_id, ts, avg, max, n) VALUES (?, ?, ?, ?, 60)`, r.series, r.ts, r.avg, r.avg+1)
	}
	for i, avg := range []float64{1, 2, 3, 4, 5, 6, 7} {
		p502MustExec(t, st, `INSERT INTO samples_1m (series_id, ts, avg, max, n) VALUES (11, ?, ?, ?, 2)`, base+int64(i)*minute, avg, avg)
	}
	p502MustExec(t, st, `INSERT INTO samples_1m (series_id, ts, avg, max, n) VALUES (12, ?, 500, 500, 2)`, base+minute)

	// Only the requested hours of exactly this series, ordered by ts; the hour
	// base+3h has no row and is simply missing.
	got, err := st.HourlyAvgAt(ctx, dev, "disk.usage", "/", []int64{base + 5*hour, base + 3*hour, base, base + 2*hour})
	if err != nil || !reflect.DeepEqual(got, []float64{10, 30, 60}) {
		t.Fatalf("HourlyAvgAt = %v (%v), want [10 30 60]", got, err)
	}
	if got, err := st.HourlyAvgAt(ctx, dev, "disk.usage", "/nope", []int64{base}); err != nil || len(got) != 0 {
		t.Fatalf("unknown series = %v (%v), want empty", got, err)
	}
	if got, err := st.HourlyAvgAt(ctx, dev, "disk.usage", "/", nil); err != nil || len(got) != 0 {
		t.Fatalf("no timestamps = %v (%v), want empty", got, err)
	}

	// fromMS is inclusive, toMS exclusive.
	got, err = st.MinuteAvgs(ctx, dev, "disk.usage", "/", base+minute, base+6*minute)
	if err != nil || !reflect.DeepEqual(got, []float64{2, 3, 4, 5, 6}) {
		t.Fatalf("MinuteAvgs = %v (%v), want [2 3 4 5 6]", got, err)
	}
	if got, err := st.MinuteAvgs(ctx, dev, "disk.usage", "/", base+100*minute, base+105*minute); err != nil || len(got) != 0 {
		t.Fatalf("empty window = %v (%v), want empty", got, err)
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/store/ -run TestHourlyAvgAtAndMinuteAvgs -v`
Expected: 编译失败，`st.HourlyAvgAt undefined`。

- [ ] **Step 3: 实现**

写入 `hub/store/baseline_queries.go`：

```go
package store

import (
	"context"
	"strings"
)

// HourlyAvgAt returns the avg column of the samples_1h rows of one series
// whose ts is one of tss, ordered by ts ascending. Hours without a row are
// simply absent from the result; an unknown series yields an empty result.
func (s *Store) HourlyAvgAt(ctx context.Context, deviceID int64, metric, label string, tss []int64) ([]float64, error) {
	if len(tss) == 0 {
		return nil, nil
	}
	args := make([]any, 0, len(tss)+3)
	args = append(args, deviceID, metric, label)
	for _, ts := range tss {
		args = append(args, ts)
	}
	q := `SELECT h.avg FROM series AS s JOIN samples_1h AS h ON h.series_id = s.id
		WHERE s.device_id = ? AND s.metric = ? AND s.label = ? AND h.ts IN (` +
		strings.TrimSuffix(strings.Repeat("?,", len(tss)), ",") + `) ORDER BY h.ts`
	return s.floatColumn(ctx, q, args...)
}

// MinuteAvgs returns the avg column of the samples_1m rows of one series with
// fromMS <= ts < toMS, ordered by ts ascending.
func (s *Store) MinuteAvgs(ctx context.Context, deviceID int64, metric, label string, fromMS, toMS int64) ([]float64, error) {
	return s.floatColumn(ctx, `SELECT m.avg FROM series AS s JOIN samples_1m AS m ON m.series_id = s.id
		WHERE s.device_id = ? AND s.metric = ? AND s.label = ? AND m.ts >= ? AND m.ts < ? ORDER BY m.ts`,
		deviceID, metric, label, fromMS, toMS)
}

func (s *Store) floatColumn(ctx context.Context, query string, args ...any) ([]float64, error) {
	rows, err := s.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []float64
	for rows.Next() {
		var v float64
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
```

- [ ] **Step 4: 运行，确认通过**

Run: `go test -tags nowebui ./hub/store/ -run TestHourlyAvgAtAndMinuteAvgs -v`
Expected: `--- PASS: TestHourlyAvgAtAndMinuteAvgs`。

- [ ] **Step 5: 提交**

```bash
git add hub/store/baseline_queries.go hub/store/baseline_queries_test.go
git commit -m "feat(store): add hourly and per-minute average lookups for baselines"
```

---

### Task 3: 基线计算与按小时缓存（`hub/baseline`）

**Files:**
- Create: `hub/baseline/baseline.go`
- Test: `hub/baseline/baseline_test.go`

**Interfaces:**
- Consumes: 无（本包不导入任何 hub 包；数据来源通过接口 `Source` 注入，Task 2 的 `*store.Store` 满足它）。
- Produces（包 `baseline`，路径 `github.com/tsix2019/omniviewplus/hub/baseline`）：

```go
const (
	HourMS        = int64(3_600_000)
	WeekMS        = 7 * 24 * HourMS
	Weeks         = 4   // how many past weeks are sampled
	MinSamples    = 6   // fewer samples: the series is not judged
	RelativeFloor = 0.05
	PercentFloor  = 2.0
)

// Baseline is the expected value of a series for one hour of the week.
type Baseline struct {
	Mean  float64
	Sigma float64 // effective: max(sample stddev, RelativeFloor*|Mean|, noise floor)
	N     int     // number of samples used
}
// Band returns Mean ∓ k*Sigma.
func (b Baseline) Band(k float64) (lo, hi float64)

// SlotTimes returns the 12 hour-bucket timestamps the baseline of nowMS is built from, ascending.
func SlotTimes(nowMS int64) []int64
// Compute returns the baseline of values (in ascending time order). ok is false with fewer than MinSamples values.
func Compute(values []float64, percent bool) (b Baseline, ok bool)

type Source interface {
	HourlyAvgAt(ctx context.Context, deviceID int64, metric, label string, tss []int64) ([]float64, error)
}
// Cache computes each series' baseline once per hour and keeps it in memory. Safe for concurrent use.
type Cache struct{ /* … */ }
func NewCache(src Source, percent func(metric string) bool) *Cache
// Get returns the baseline of the series for the hour containing nowMS.
// ok is false when the series has too little history; such a result is cached for the hour too.
func (c *Cache) Get(ctx context.Context, deviceID int64, metric, label string, nowMS int64) (b Baseline, ok bool, err error)
func (c *Cache) Len() int // entries cached for the current hour
```

定义见本部分开头「统计定义」第 1、3、6 条。

- [ ] **Step 1: 写失败的测试**

写入 `hub/baseline/baseline_test.go`：

```go
package baseline

import (
	"context"
	"errors"
	"math"
	"reflect"
	"testing"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestSlotTimes(t *testing.T) {
	// 2027-03-10 14:25:30 UTC; the hour bucket starts at 14:00:00.
	const now = int64(1_804_688_730_000)
	const h = int64(1_804_687_200_000)
	if now-now%HourMS != h {
		t.Fatal("test constant h is not the hour bucket of now")
	}
	want := []int64{
		h - 4*WeekMS - HourMS, h - 4*WeekMS, h - 4*WeekMS + HourMS,
		h - 3*WeekMS - HourMS, h - 3*WeekMS, h - 3*WeekMS + HourMS,
		h - 2*WeekMS - HourMS, h - 2*WeekMS, h - 2*WeekMS + HourMS,
		h - 1*WeekMS - HourMS, h - 1*WeekMS, h - 1*WeekMS + HourMS,
	}
	if got := SlotTimes(now); !reflect.DeepEqual(got, want) {
		t.Fatalf("SlotTimes = %v\nwant %v", got, want)
	}
	if got := SlotTimes(h); !reflect.DeepEqual(got, want) {
		t.Fatal("SlotTimes must not depend on the position inside the hour")
	}
}

func TestComputeWorkedExample(t *testing.T) {
	// The example worked by hand in the plan: 10 of the 12 slots have data.
	b, ok := Compute([]float64{43, 47, 36, 40, 44, 40, 44, 38, 42, 46}, true)
	if !ok || b.N != 10 || b.Mean != 42 || !near(b.Sigma, 3.4960295) {
		t.Fatalf("baseline = %+v ok=%v, want mean 42 sigma 3.4960295 n 10", b, ok)
	}
	lo, hi := b.Band(3)
	if !near(lo, 31.5119115) || !near(hi, 52.4880885) {
		t.Fatalf("Band(3) = [%v, %v], want [31.5119115, 52.4880885]", lo, hi)
	}
	lo, hi = b.Band(2)
	if !near(lo, 35.0079410) || !near(hi, 48.9920590) {
		t.Fatalf("Band(2) = [%v, %v], want [35.0079410, 48.9920590]", lo, hi)
	}
}

func TestComputeFloors(t *testing.T) {
	flat := []float64{50, 50, 51, 49, 50, 50} // sample stddev 0.6324555
	if b, ok := Compute(flat, true); !ok || b.Mean != 50 || b.Sigma != 2.5 {
		t.Fatalf("relative floor: %+v ok=%v, want sigma 2.5 (5%% of the mean)", b, ok)
	}
	low := []float64{10, 10, 11, 9, 10, 10} // 5% of the mean is 0.5
	if b, _ := Compute(low, true); b.Sigma != 2 {
		t.Fatalf("percent floor: sigma = %v, want 2", b.Sigma)
	}
	if b, _ := Compute(low, false); !near(b.Sigma, 0.6324555) {
		t.Fatalf("non-percent metric: sigma = %v, want the sample stddev 0.6324555", b.Sigma)
	}
	zeros := []float64{0, 0, 0, 0, 0, 0}
	if b, ok := Compute(zeros, false); !ok || b.Mean != 0 || b.Sigma != 0 {
		t.Fatalf("all-zero non-percent series: %+v ok=%v, want sigma 0", b, ok)
	}
	negative := []float64{-40, -40, -40, -40, -40, -40} // the relative floor uses |mean|
	if b, _ := Compute(negative, false); b.Sigma != 2 {
		t.Fatalf("negative mean: sigma = %v, want 2", b.Sigma)
	}
}

func TestComputeNeedsSixSamples(t *testing.T) {
	if b, ok := Compute([]float64{1, 2, 3, 4, 5}, true); ok || b.N != 5 {
		t.Fatalf("five samples: %+v ok=%v, want not ok", b, ok)
	}
	if _, ok := Compute([]float64{1, 2, 3, 4, 5, 6}, true); !ok {
		t.Fatal("six samples must be enough")
	}
	if _, ok := Compute(nil, true); ok {
		t.Fatal("no samples must not be ok")
	}
}

type fakeSource struct {
	values map[string][]float64
	calls  []string
	slots  [][]int64
	err    error
}

func (f *fakeSource) HourlyAvgAt(_ context.Context, deviceID int64, metric, label string, tss []int64) ([]float64, error) {
	f.calls = append(f.calls, metric+"{"+label+"}")
	f.slots = append(f.slots, tss)
	if f.err != nil {
		return nil, f.err
	}
	return f.values[metric+"{"+label+"}"], nil
}

func TestCacheComputesOncePerHour(t *testing.T) {
	src := &fakeSource{values: map[string][]float64{
		"cpu.usage{}":  {43, 47, 36, 40, 44, 40, 44, 38, 42, 46},
		"disk.usage{/}": {1, 2, 3},
	}}
	c := NewCache(src, func(metric string) bool { return metric == "cpu.usage" })
	ctx := context.Background()
	const h = int64(1_804_687_200_000)

	for i := 0; i < 3; i++ {
		b, ok, err := c.Get(ctx, 1, "cpu.usage", "", h+int64(i)*60_000)
		if err != nil || !ok || b.Mean != 42 || !near(b.Sigma, 3.4960295) {
			t.Fatalf("Get #%d = %+v %v %v", i, b, ok, err)
		}
	}
	// Too little history is cached for the hour as well.
	for i := 0; i < 2; i++ {
		if _, ok, err := c.Get(ctx, 1, "disk.usage", "/", h+1); ok || err != nil {
			t.Fatalf("short history: ok=%v err=%v", ok, err)
		}
	}
	if !reflect.DeepEqual(src.calls, []string{"cpu.usage{}", "disk.usage{/}"}) {
		t.Fatalf("source calls = %v, want one per series", src.calls)
	}
	if !reflect.DeepEqual(src.slots[0], SlotTimes(h)) {
		t.Fatal("the cache did not ask for SlotTimes(now)")
	}
	if c.Len() != 2 {
		t.Fatalf("Len = %d, want 2", c.Len())
	}

	// A new hour drops everything and recomputes with the new slots.
	b, ok, err := c.Get(ctx, 1, "cpu.usage", "", h+HourMS)
	if err != nil || !ok || b.Mean != 42 {
		t.Fatalf("next hour: %+v %v %v", b, ok, err)
	}
	if len(src.calls) != 3 || !reflect.DeepEqual(src.slots[2], SlotTimes(h+HourMS)) || c.Len() != 1 {
		t.Fatalf("next hour: calls=%v len=%d", src.calls, c.Len())
	}
}

func TestCacheDoesNotCacheErrors(t *testing.T) {
	src := &fakeSource{err: errors.New("database is locked")}
	c := NewCache(src, func(string) bool { return false })
	if _, _, err := c.Get(context.Background(), 1, "load.1", "", 1_804_687_200_000); err == nil {
		t.Fatal("error swallowed")
	}
	src.err = nil
	src.values = map[string][]float64{"load.1{}": {1, 1, 1, 1, 1, 1}}
	if b, ok, err := c.Get(context.Background(), 1, "load.1", "", 1_804_687_200_000); err != nil || !ok || b.Mean != 1 {
		t.Fatalf("after the error cleared: %+v %v %v", b, ok, err)
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/baseline/ -v`
Expected: 编译失败，`undefined: SlotTimes`。

- [ ] **Step 3: 实现**

写入 `hub/baseline/baseline.go`：

```go
// Package baseline derives the expected value of a series for one hour of the
// week from its own history (phase 5 spec, section 4).
package baseline

import (
	"context"
	"math"
	"sync"
)

const (
	HourMS        = int64(3_600_000)
	WeekMS        = 7 * 24 * HourMS
	Weeks         = 4   // how many past weeks are sampled
	MinSamples    = 6   // fewer samples: the series is not judged
	RelativeFloor = 0.05
	PercentFloor  = 2.0
)

// Baseline is the expected value of a series for one hour of the week.
type Baseline struct {
	Mean  float64
	Sigma float64 // effective: max(sample stddev, RelativeFloor*|Mean|, noise floor)
	N     int     // number of samples used
}

// Band returns Mean ∓ k*Sigma.
func (b Baseline) Band(k float64) (lo, hi float64) {
	return b.Mean - k*b.Sigma, b.Mean + k*b.Sigma
}

// SlotTimes returns the hour-bucket timestamps the baseline of nowMS is built
// from: the same hour of the same weekday in each of the past four weeks plus
// the hour before and after it, 12 in total, ascending. All in UTC.
func SlotTimes(nowMS int64) []int64 {
	h := nowMS - nowMS%HourMS
	out := make([]int64, 0, 3*Weeks)
	for w := int64(Weeks); w >= 1; w-- {
		for d := int64(-1); d <= 1; d++ {
			out = append(out, h-w*WeekMS+d*HourMS)
		}
	}
	return out
}

// Compute returns the baseline of values, which must be in ascending time
// order (sums are taken in that order). ok is false with fewer than
// MinSamples values. percent selects the noise floor of percentage metrics.
func Compute(values []float64, percent bool) (Baseline, bool) {
	n := len(values)
	if n < MinSamples {
		return Baseline{N: n}, false
	}
	var sum float64
	for _, v := range values {
		sum += v
	}
	mean := sum / float64(n)
	var ss float64
	for _, v := range values {
		d := v - mean
		ss += d * d
	}
	sigma := math.Sqrt(ss / float64(n-1)) // sample standard deviation
	if f := RelativeFloor * math.Abs(mean); f > sigma {
		sigma = f
	}
	if percent && sigma < PercentFloor {
		sigma = PercentFloor
	}
	return Baseline{Mean: mean, Sigma: sigma, N: n}, true
}

// Source supplies hourly averages; *store.Store implements it.
type Source interface {
	HourlyAvgAt(ctx context.Context, deviceID int64, metric, label string, tss []int64) ([]float64, error)
}

type seriesKey struct {
	device        int64
	metric, label string
}

type entry struct {
	b  Baseline
	ok bool
}

// Cache computes each series' baseline once per hour and keeps it in memory.
// When the hour changes every entry is dropped, so its size is bounded by the
// number of series evaluated in the current hour.
type Cache struct {
	src     Source
	percent func(metric string) bool

	mu      sync.Mutex
	hour    int64
	entries map[seriesKey]entry
}

func NewCache(src Source, percent func(metric string) bool) *Cache {
	return &Cache{src: src, percent: percent, entries: map[seriesKey]entry{}}
}

// Get returns the baseline of the series for the hour containing nowMS.
// ok is false when the series has too little history; that result is cached
// for the rest of the hour too. Errors of the source are not cached.
func (c *Cache) Get(ctx context.Context, deviceID int64, metric, label string, nowMS int64) (Baseline, bool, error) {
	hour := nowMS - nowMS%HourMS
	k := seriesKey{deviceID, metric, label}

	c.mu.Lock()
	if hour != c.hour {
		c.hour, c.entries = hour, map[seriesKey]entry{}
	}
	if e, hit := c.entries[k]; hit {
		c.mu.Unlock()
		return e.b, e.ok, nil
	}
	c.mu.Unlock()

	values, err := c.src.HourlyAvgAt(ctx, deviceID, metric, label, SlotTimes(nowMS))
	if err != nil {
		return Baseline{}, false, err
	}
	b, ok := Compute(values, c.percent(metric))

	c.mu.Lock()
	if hour == c.hour {
		c.entries[k] = entry{b, ok}
	}
	c.mu.Unlock()
	return b, ok, nil
}

// Len returns the number of entries cached for the current hour.
func (c *Cache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}
```

- [ ] **Step 4: 运行，确认通过**

Run: `go test -tags nowebui ./hub/baseline/ -v`
Expected: `TestSlotTimes`、`TestComputeWorkedExample`、`TestComputeFloors`、`TestComputeNeedsSixSamples`、`TestCacheComputesOncePerHour`、`TestCacheDoesNotCacheErrors` 全部 PASS。

- [ ] **Step 5: 提交**

```bash
git add hub/baseline
git commit -m "feat(baseline): add weekly-seasonal baseline with hourly cache"
```

---

### Task 4: 引擎接入 `anomaly` 规则

**Files:**
- Create: `hub/alert/anomaly.go`
- Modify: `hub/alert/` 的引擎文件（**L2**：`Engine` 结构体所在文件与 `evalOnce` 所在文件，按第 1 期计划 5 是 `engine.go` 与 `eval.go`）
- Test: `hub/alert/anomaly_test.go`

**Interfaces:**
- Consumes:
  - Task 1：`store.AlertRule` 的字段 `Kind`（可为 `"anomaly"`）、`Metric`、`Label`（`"*"` 表示每个标签分别求值）、`Op`、`Threshold`（灵敏度 `T`）、`DurationSec`、`DirectionBoth`、`Severity`、`Name`。
  - Task 2：`(*store.Store).HourlyAvgAt`、`(*store.Store).MinuteAvgs(ctx, deviceID int64, metric, label string, fromMS, toMS int64) ([]float64, error)`。
  - Task 3：`baseline.NewCache(src baseline.Source, percent func(string) bool) *baseline.Cache`、`(*Cache).Get(ctx, deviceID int64, metric, label string, nowMS int64) (baseline.Baseline, bool, error)`、`(*Cache).Len() int`、`baseline.Baseline{Mean, Sigma float64; N int}`、`(Baseline).Band(k float64) (lo, hi float64)`。
  - `metrics.IsPercent(name string) bool`（包 `proto/metrics`）。
  - 第 1 期引擎（包 `alert`，**L2**）：`Engine` 的字段 `st *store.Store`、`mu sync.Mutex`、`states map[string]*state`；`(*Engine).step(ctx context.Context, nowMS int64, in input)`（调用方持有 `e.mu`）；`type input struct{ key string; dev *store.Device; rule *store.AlertRule; kind, severity, title, detail string; value *float64; breach, recovered, silenced bool }`；`evalOnce` 中的 `live map[string]bool`（本周期仍有归属的去重键，未出现在其中的状态会被清理）；`fmtNum(v float64) string`（四舍五入到两位小数、去掉尾随零）；`metricTitle(r *store.AlertRule, dev *store.Device, label string) string`（`"<规则名>: <设备名>"`，有标签时追加 `" (<标签>)"`）；`(*store.Store).LatestLabels(deviceID int64, metric string) []store.Latest`（读内存缓存，`Latest` 有字段 `Label`）。
  - 状态机行为（第 1 期规格 9.2）：`breach` 为真进入 `pending`（`DurationSec == 0` 直接触发），持续 `DurationSec` 后触发；`pending` 时 `breach` 为假则取消；`firing` 时 `recovered` 为真则恢复。触发时写 `alerts` 行（`kind` 取 `input.kind`，非 `probe` 时带 `rule_id`），去重键即 `input.key`。
  - 测试辅助（`hub/alert/testutil_test.go`，包 `alert`）：`newEngEnv(t) *engEnv`（字段 `st *store.Store`、`clk *clock.Fake`、`eng *Engine`、`out *fakeSender`；假时钟起点 `time.UnixMilli(1_800_000_000_000)`，即 2027-01-15 08:00:00 UTC，周五），方法 `device(name, group string) int64`、`sample(dev int64, metric, label string, v float64)`、`rule(r store.AlertRule) int64`、`tick()`、`firing() []store.Alert`、`all() []store.Alert`；`(*fakeSender).take() []sentMsg`（`sentMsg.Msg` 是 `notify.Message`）。
- Produces（包 `alert`）：
  - `func anomalyVerdict(cur float64, b baseline.Baseline, threshold float64, op string, both bool) (breach, recovered bool)`
  - `func anomalyDetail(r *store.AlertRule, label string, cur float64, b baseline.Baseline) string`
  - `func (e *Engine) evalAnomaly(ctx context.Context, nowMS int64, dev *store.Device, r *store.AlertRule, sil bool, live map[string]bool)`
  - `Engine` 新字段 `base *baseline.Cache`（首次使用时创建，受 `e.mu` 保护）。
  - `anomaly` 规则产生的告警：`alerts.kind = "anomaly"`，去重键 `rule:<rule_id>:dev:<device_id>:<label>`（与指标规则同一格式），`value` 为当前值，`title` 同指标规则，`detail` 形如 `cpu.usage = 93.39 (baseline mean 51.25, expected 32.96 to 69.54, sensitivity 3)`。

判定规则见本部分开头「统计定义」第 4、5 条。另有三条引擎层面的规定：

- 基线不可用（样本不足 6 个）或当前值无数据时，本周期不调用 `step`，但仍把该键记入 `live`——已触发的告警因此既不恢复也不会被当作孤儿清理。
- 规则 `label = "*"` 时，标签集合取 `LatestLabels`（按标签排序），并把该规则名下已有的状态键都记入 `live`（与指标规则相同）。
- `effectiveRules` 按 `(kind, metric)` 选规则，所以同一指标上的 `metric` 规则与 `anomaly` 规则互不覆盖，可以并存。

测试用的合成序列（验收标准 3）：以 `anomT0 = 2027-01-18 00:00:00 UTC`（周一，Unix 毫秒 `1800230400000`）为原点，第 `idx` 分钟的值为

```
v(idx) = 40 + amp · sin(2π · (idx mod 1440) / 1440) + ((idx · 7919) mod 5 − 2)
amp = 30（周一至周五）或 15（周六、周日）；星期由 (idx div 1440) mod 7 得到，0 为周一
```

即带日夜周期、周末振幅减半、并叠加 `±2` 确定性噪声的 CPU 曲线。前 4 周只写小时层（每小时 60 个分钟值的平均），第 5 周写分钟层。用本文作者的参考实现按上述定义逐分钟模拟第 5 周全程，`|c − μ| / σ` 的最大值为 `0.81`，远小于 3；在第 5 周周三 10:00 起叠加 40 分钟、幅度 `+40` 的阶跃时，第 2 分钟进入 `pending`，第 17 分钟触发，第 44 分钟恢复。测试对后两个数字留了余量（15–20、40–46）。

- [ ] **Step 1: 写失败的测试**

写入 `hub/alert/anomaly_test.go`：

```go
package alert

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/baseline"
	"github.com/tsix2019/omniviewplus/hub/store"
)

func TestAnomalyVerdict(t *testing.T) {
	// The baseline of the worked example: mean 42, sigma 3.4960295.
	// Trigger band (T=3) [31.5119, 52.4881]; recovery band (T-1=2) [35.0079, 48.9921].
	b := baseline.Baseline{Mean: 42, Sigma: 3.4960294939, N: 10}
	cases := []struct {
		name          string
		cur, t        float64
		op            string
		both          bool
		breach, recov bool
	}{
		{"high: above the trigger band", 52.5, 3, ">", false, true, false},
		{"high: between the bands", 50, 3, ">", false, false, false},
		{"high: inside the recovery band", 48.99, 3, ">", false, false, true},
		{"high: a drop is ignored", 31, 3, ">", false, false, true},
		{"low: below the trigger band", 31, 3, "<", false, true, false},
		{"low: between the bands", 33, 3, "<", false, false, false},
		{"low: inside the recovery band", 36, 3, "<", false, false, true},
		{"low: a rise is ignored", 52.5, 3, "<", false, false, true},
		{"both: high side", 52.5, 3, "<", true, true, false},
		{"both: low side", 31, 3, ">", true, true, false},
		{"both: normal", 42, 3, ">", true, false, true},
		{"both: between the bands on the high side", 50, 3, "<", true, false, false},
		{"T=1: breach just above one sigma", 45.5, 1, ">", false, true, false},
		{"T=1: recovery needs the mean", 43, 1, ">", false, false, false},
		{"T=1: at the mean", 42, 1, ">", false, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			breach, recov := anomalyVerdict(c.cur, b, c.t, c.op, c.both)
			if breach != c.breach || recov != c.recov {
				t.Fatalf("verdict = (breach %v, recovered %v), want (%v, %v)", breach, recov, c.breach, c.recov)
			}
		})
	}
}

func TestAnomalyDetail(t *testing.T) {
	b := baseline.Baseline{Mean: 42, Sigma: 3.4960294939, N: 10}
	r := &store.AlertRule{Metric: "cpu.usage", Threshold: 3}
	if got, want := anomalyDetail(r, "", 52.5, b), "cpu.usage = 52.5 (baseline mean 42, expected 31.51 to 52.49, sensitivity 3)"; got != want {
		t.Fatalf("detail = %q\n  want %q", got, want)
	}
	r = &store.AlertRule{Metric: "disk.usage", Threshold: 2.5}
	if got, want := anomalyDetail(r, "/data", 60.123, b), "disk.usage{/data} = 60.12 (baseline mean 42, expected 33.26 to 50.74, sensitivity 2.5)"; got != want {
		t.Fatalf("detail = %q\n  want %q", got, want)
	}
}

const (
	anomT0       = int64(1_800_230_400_000) // Monday 2027-01-18 00:00:00 UTC
	anomMinMS    = int64(60_000)
	anomHourMS   = int64(3_600_000)
	anomWeekMin  = 7 * 1440
	anomWeekHour = 7 * 24
	// Wednesday 10:00 of the fifth week, as a minute index.
	anomStep = 4*anomWeekMin + 2*1440 + 600
)

// anomSynth is the synthetic CPU curve: a daily sine wave whose amplitude is
// halved at weekends, plus deterministic noise in [-2, 2].
func anomSynth(idx int) float64 {
	amp := 30.0
	if (idx/1440)%7 >= 5 {
		amp = 15
	}
	return 40 + amp*math.Sin(2*math.Pi*float64(idx%1440)/1440) + float64((idx*7919)%5-2)
}

type anomEnv struct {
	*engEnv
	dev   int64
	extra map[string]map[int]float64 // label -> minute index -> value added to the curve
}

func newAnomEnv(t *testing.T) *anomEnv {
	t.Helper()
	e := newEngEnv(t)
	return &anomEnv{engEnv: e, dev: e.device("web-1", ""), extra: map[string]map[int]float64{}}
}

// bump adds delta to the minutes [from, to) of one label.
func (a *anomEnv) bump(label string, from, to int, delta float64) {
	if a.extra[label] == nil {
		a.extra[label] = map[int]float64{}
	}
	for i := from; i < to; i++ {
		a.extra[label][i] += delta
	}
}

func (a *anomEnv) value(label string, idx int) float64 { return anomSynth(idx) + a.extra[label][idx] }

// load registers the series through the normal sample path (so the in-memory
// label cache knows it), then writes hourly rows for the hours
// [fromHour, toHour) and per-minute rows for the minutes [fromMin, toMin),
// all counted from anomT0. Call bump before load.
func (a *anomEnv) load(metric, label string, fromHour, toHour, fromMin, toMin int) {
	a.t.Helper()
	a.sample(a.dev, metric, label, 0)
	var sid int64
	if err := a.st.Reader().QueryRow(`SELECT id FROM series WHERE device_id=? AND metric=? AND label=?`,
		a.dev, metric, label).Scan(&sid); err != nil {
		a.t.Fatalf("series id: %v", err)
	}
	err := a.st.Write(context.Background(), func(tx *sql.Tx) error {
		for h := fromHour; h < toHour; h++ {
			var sum, peak float64
			for i := 0; i < 60; i++ {
				v := a.value(label, h*60+i)
				sum += v
				if i == 0 || v > peak {
					peak = v
				}
			}
			if _, err := tx.Exec(`INSERT OR REPLACE INTO samples_1h(series_id, ts, avg, max, n) VALUES(?,?,?,?,60)`,
				sid, anomT0+int64(h)*anomHourMS, sum/60, peak); err != nil {
				return err
			}
		}
		for m := fromMin; m < toMin; m++ {
			v := a.value(label, m)
			if _, err := tx.Exec(`INSERT OR REPLACE INTO samples_1m(series_id, ts, avg, max, n) VALUES(?,?,?,?,2)`,
				sid, anomT0+int64(m)*anomMinMS, v, v); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		a.t.Fatalf("load: %v", err)
	}
}

// goTo moves the fake clock to the start of minute idx (never backwards).
func (a *anomEnv) goTo(idx int) {
	a.t.Helper()
	d := time.UnixMilli(anomT0 + int64(idx)*anomMinMS).Sub(a.clk.Now())
	if d < 0 {
		a.t.Fatalf("goTo(%d) would move the clock backwards", idx)
	}
	if d > 0 {
		a.clk.Advance(d)
	}
}

// run ticks once per minute over [from, to) and returns, relative to origin,
// the minute of the first "fired" and of the first "resolved" notification
// (-1 if none) plus every notification event in order.
func (a *anomEnv) run(from, to, origin int) (firedAt, resolvedAt int, events []string) {
	a.t.Helper()
	firedAt, resolvedAt = -1, -1
	for m := from; m < to; m++ {
		a.goTo(m)
		a.tick()
		for _, s := range a.out.take() {
			events = append(events, s.Msg.Event)
			if s.Msg.Event == "fired" && firedAt < 0 {
				firedAt = m - origin
			}
			if s.Msg.Event == "resolved" && resolvedAt < 0 {
				resolvedAt = m - origin
			}
		}
	}
	return firedAt, resolvedAt, events
}

// Acceptance 3: a series with a clear day/night cycle raises nothing for a week.
func TestAnomalyNoFalsePositivesOverAWeek(t *testing.T) {
	a := newAnomEnv(t)
	a.rule(store.AlertRule{Name: "CPU anomaly", Kind: "anomaly", Metric: "cpu.usage", Label: "",
		Threshold: 3, DurationSec: 900, DirectionBoth: true})
	a.load("cpu.usage", "", 0, 4*anomWeekHour, 4*anomWeekMin-10, 5*anomWeekMin)

	for m := 4 * anomWeekMin; m < 5*anomWeekMin; m += 5 {
		a.goTo(m)
		a.tick()
		if len(a.eng.states) != 0 {
			t.Fatalf("minute %d of week 5: the series left the baseline band (states: %d)", m-4*anomWeekMin, len(a.eng.states))
		}
	}
	if n := len(a.all()); n != 0 {
		t.Fatalf("%d alerts over a normal week, want 0", n)
	}
	if sent := a.out.take(); len(sent) != 0 {
		t.Fatalf("notifications over a normal week: %+v", sent)
	}
	if a.eng.base == nil || a.eng.base.Len() != 1 {
		t.Fatal("the baseline cache was never used: the test proved nothing")
	}
}

// Acceptance 3: an injected step fires after duration_sec and recovers.
func TestAnomalyStepFiresAndRecovers(t *testing.T) {
	a := newAnomEnv(t)
	ruleID := a.rule(store.AlertRule{Name: "CPU anomaly", Kind: "anomaly", Metric: "cpu.usage", Label: "",
		Op: ">", Threshold: 3, DurationSec: 900})
	a.bump("", anomStep, anomStep+40, 40)
	a.load("cpu.usage", "", 0, 4*anomWeekHour, anomStep-30, anomStep+90)

	firedAt, resolvedAt, events := a.run(anomStep-10, anomStep+70, anomStep)
	if !reflect.DeepEqual(events, []string{"fired", "resolved"}) {
		t.Fatalf("notifications = %v, want [fired resolved]", events)
	}
	if firedAt < 15 || firedAt > 20 {
		t.Fatalf("fired %d minutes after the step began, want 15-20 (duration_sec is 900)", firedAt)
	}
	if resolvedAt < 40 || resolvedAt > 46 {
		t.Fatalf("resolved %d minutes after the step began, want 40-46 (the step lasts 40 minutes)", resolvedAt)
	}

	all := a.all()
	if len(all) != 1 {
		t.Fatalf("%d alert rows, want 1", len(all))
	}
	al := all[0]
	if al.Kind != "anomaly" || al.RuleID == nil || *al.RuleID != ruleID || al.DeviceID != a.dev ||
		al.Key != fmt.Sprintf("rule:%d:dev:%d:", ruleID, a.dev) || al.Title != "CPU anomaly: web-1" ||
		al.Severity != "warning" || al.Value == nil || *al.Value < 80 || al.ResolvedAt == nil {
		t.Fatalf("unexpected alert row: %+v", al)
	}
	detail := regexp.MustCompile(`^cpu\.usage = \d+(\.\d+)? \(baseline mean \d+(\.\d+)?, expected \d+(\.\d+)? to \d+(\.\d+)?, sensitivity 3\)$`)
	if !detail.MatchString(al.Detail) {
		t.Fatalf("detail %q does not state the current value, the baseline mean and the range", al.Detail)
	}
}

// A spike shorter than duration_sec goes pending and is dropped again.
func TestAnomalyShortSpikeDoesNotFire(t *testing.T) {
	a := newAnomEnv(t)
	a.rule(store.AlertRule{Name: "CPU anomaly", Kind: "anomaly", Metric: "cpu.usage", Label: "",
		Op: ">", Threshold: 3, DurationSec: 900})
	a.bump("", anomStep, anomStep+3, 60)
	a.load("cpu.usage", "", 0, 4*anomWeekHour, anomStep-30, anomStep+60)

	sawPending := false
	for m := anomStep - 10; m < anomStep+30; m++ {
		a.goTo(m)
		a.tick()
		for _, s := range a.eng.states {
			if s.phase == phasePending {
				sawPending = true
			}
		}
	}
	if !sawPending {
		t.Fatal("the spike never entered pending")
	}
	if len(a.eng.states) != 0 || len(a.all()) != 0 || len(a.out.take()) != 0 {
		t.Fatal("a 3-minute spike must not produce an alert with duration_sec = 900")
	}
}

// op selects the watched side; two rules of the same level are independent.
func TestAnomalyDirection(t *testing.T) {
	a := newAnomEnv(t)
	a.rule(store.AlertRule{Name: "CPU high", Kind: "anomaly", Metric: "cpu.usage", Label: "", Op: ">", Threshold: 3, DurationSec: 900})
	low := a.rule(store.AlertRule{Name: "CPU low", Kind: "anomaly", Metric: "cpu.usage", Label: "", Op: "<", Threshold: 3, DurationSec: 900})
	a.bump("", anomStep, anomStep+40, -40)
	a.load("cpu.usage", "", 0, 4*anomWeekHour, anomStep-30, anomStep+90)

	_, _, events := a.run(anomStep-10, anomStep+70, anomStep)
	if !reflect.DeepEqual(events, []string{"fired", "resolved"}) {
		t.Fatalf("notifications = %v, want one fired and one resolved", events)
	}
	all := a.all()
	if len(all) != 1 || all[0].RuleID == nil || *all[0].RuleID != low || all[0].Title != "CPU low: web-1" {
		t.Fatalf("want exactly one alert of the low-side rule, got %+v", all)
	}
}

// With fewer than six baseline samples the series is not judged.
func TestAnomalyNeedsHistory(t *testing.T) {
	a := newAnomEnv(t)
	a.rule(store.AlertRule{Name: "CPU anomaly", Kind: "anomaly", Metric: "cpu.usage", Label: "", Op: ">", Threshold: 3, DurationSec: 900})
	a.bump("", anomStep, anomStep+40, 40)
	a.load("cpu.usage", "", 3*anomWeekHour, 4*anomWeekHour, anomStep-30, anomStep+90) // one week of history: 3 samples

	_, _, events := a.run(anomStep-10, anomStep+70, anomStep)
	if len(events) != 0 || len(a.all()) != 0 || len(a.eng.states) != 0 {
		t.Fatalf("a series with one week of history was judged: events %v", events)
	}
}

// Without per-minute data a firing alert neither resolves nor is swept away.
func TestAnomalyNoDataKeepsFiring(t *testing.T) {
	a := newAnomEnv(t)
	a.rule(store.AlertRule{Name: "CPU anomaly", Kind: "anomaly", Metric: "cpu.usage", Label: "", Op: ">", Threshold: 3, DurationSec: 900})
	a.bump("", anomStep, anomStep+60, 40)
	a.load("cpu.usage", "", 0, 4*anomWeekHour, anomStep-30, anomStep+25) // the device stops reporting at +25

	firedAt, _, events := a.run(anomStep-10, anomStep+50, anomStep)
	if firedAt < 15 || firedAt > 20 || !reflect.DeepEqual(events, []string{"fired"}) {
		t.Fatalf("fired at %d with notifications %v, want fired once at 15-20", firedAt, events)
	}
	if len(a.firing()) != 1 {
		t.Fatal("the alert was resolved although there was no data")
	}
}

// label "*" evaluates every label of the metric on its own.
func TestAnomalyWildcardLabel(t *testing.T) {
	a := newAnomEnv(t)
	ruleID := a.rule(store.AlertRule{Name: "Disk anomaly", Kind: "anomaly", Metric: "disk.usage", Label: "*", Op: ">", Threshold: 3, DurationSec: 900})
	a.bump("/data", anomStep, anomStep+40, 40)
	a.load("disk.usage", "/", 0, 4*anomWeekHour, anomStep-30, anomStep+30)
	a.load("disk.usage", "/data", 0, 4*anomWeekHour, anomStep-30, anomStep+30)

	a.run(anomStep-10, anomStep+25, anomStep)
	firing := a.firing()
	if len(firing) != 1 || firing[0].Key != fmt.Sprintf("rule:%d:dev:%d:/data", ruleID, a.dev) ||
		firing[0].Title != "Disk anomaly: web-1 (/data)" || !strings.HasPrefix(firing[0].Detail, "disk.usage{/data} = ") {
		t.Fatalf("want one firing alert for /data only, got %+v", firing)
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/alert/ -run 'TestAnomaly' -v`
Expected: 编译失败，`undefined: anomalyVerdict`、`a.eng.base undefined`。

- [ ] **Step 3: 实现判定与求值**

写入 `hub/alert/anomaly.go`：

```go
package alert

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/tsix2019/omniviewplus/hub/baseline"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// anomalyWindow is how far back the current value of an anomaly rule looks:
// the five complete minutes before the current one.
const anomalyWindow = 5 * time.Minute

// anomalyVerdict compares the current value with the baseline. The high side
// is watched when op is ">" or both is set, the low side when op is "<" or
// both is set. A watched side is breached strictly beyond mean ± threshold
// sigma and has recovered once the value is back within mean ± (threshold-1)
// sigma, inclusive. In between neither holds.
func anomalyVerdict(cur float64, b baseline.Baseline, threshold float64, op string, both bool) (breach, recovered bool) {
	lo, hi := b.Band(threshold)
	rlo, rhi := b.Band(math.Max(threshold-1, 0))
	high := both || op != "<"
	low := both || op == "<"
	breach = (high && cur > hi) || (low && cur < lo)
	recovered = (!high || cur <= rhi) && (!low || cur >= rlo)
	return breach, recovered
}

// anomalyDetail states the current value, the baseline mean and the expected range.
func anomalyDetail(r *store.AlertRule, label string, cur float64, b baseline.Baseline) string {
	name := r.Metric
	if label != "" {
		name += "{" + label + "}"
	}
	lo, hi := b.Band(r.Threshold)
	return fmt.Sprintf("%s = %s (baseline mean %s, expected %s to %s, sensitivity %s)",
		name, fmtNum(cur), fmtNum(b.Mean), fmtNum(lo), fmtNum(hi), fmtNum(r.Threshold))
}

// anomalyCurrent returns the mean of the per-minute averages of the five
// complete minutes before nowMS. ok is false when that window holds no data.
func (e *Engine) anomalyCurrent(ctx context.Context, deviceID int64, metric, label string, nowMS int64) (float64, bool, error) {
	end := nowMS - nowMS%60_000
	vals, err := e.st.MinuteAvgs(ctx, deviceID, metric, label, end-anomalyWindow.Milliseconds(), end)
	if err != nil || len(vals) == 0 {
		return 0, false, err
	}
	var sum float64
	for _, v := range vals {
		sum += v
	}
	return sum / float64(len(vals)), true, nil
}

// evalAnomaly evaluates one anomaly rule on one device, once per label. The
// caller holds e.mu. A series without a usable baseline or without recent
// data is left alone: it neither fires nor resolves, and stays alive.
func (e *Engine) evalAnomaly(ctx context.Context, nowMS int64, dev *store.Device, r *store.AlertRule, sil bool, live map[string]bool) {
	if e.base == nil {
		e.base = baseline.NewCache(e.st, metrics.IsPercent)
	}
	prefix := fmt.Sprintf("rule:%d:dev:%d:", r.ID, dev.ID)
	var labels []string
	if r.Label == "*" {
		for _, l := range e.st.LatestLabels(dev.ID, r.Metric) {
			labels = append(labels, l.Label)
		}
		sort.Strings(labels)
		// A state whose series is missing from the cache still belongs to this rule.
		for key := range e.states {
			if strings.HasPrefix(key, prefix) {
				live[key] = true
			}
		}
	} else {
		labels = []string{r.Label}
	}
	for _, label := range labels {
		key := prefix + label
		live[key] = true
		b, ok, err := e.base.Get(ctx, dev.ID, r.Metric, label, nowMS)
		if err != nil {
			slog.Error("alert: reading the anomaly baseline failed", "key", key, "err", err)
			continue
		}
		if !ok {
			continue // fewer than baseline.MinSamples samples: not judged
		}
		cur, ok, err := e.anomalyCurrent(ctx, dev.ID, r.Metric, label, nowMS)
		if err != nil {
			slog.Error("alert: reading the current value failed", "key", key, "err", err)
			continue
		}
		if !ok {
			continue // no data in the last five minutes
		}
		breach, recovered := anomalyVerdict(cur, b, r.Threshold, r.Op, r.DirectionBoth)
		v := cur
		e.step(ctx, nowMS, input{
			key: key, dev: dev, rule: r, kind: "anomaly", severity: r.Severity,
			title: metricTitle(r, dev, label), detail: anomalyDetail(r, label, cur, b), value: &v,
			breach: breach, recovered: recovered, silenced: sil,
		})
	}
}
```

- [ ] **Step 4: 把它接进引擎（两处修改，L2）**

1. 在 `Engine` 结构体（`hub/alert/engine.go`）的 `states map[string]*state` 一行之后加入一个字段：

```go
	base *baseline.Cache // anomaly baselines; created on first use, guarded by mu
```

并在该文件的导入块加入 `"github.com/tsix2019/omniviewplus/hub/baseline"`。`NewEngine` 不需要改（字段留空，`evalAnomaly` 首次调用时创建）。

2. 在 `evalOnce`（`hub/alert/eval.go`）遍历生效规则的 `switch r.Kind` 里，紧跟 `case "metric":` 分支之后加入一个分支：

```go
			case "anomaly":
				e.evalAnomaly(ctx, nowMS, dev, r, sil, live)
```

这里的 `ctx`、`nowMS`、`dev`、`r`、`sil`、`live` 就是相邻 `case "metric":` 分支传给 `e.evalMetric` 的那几个变量；若第 2 期改过它们的名字，照 `evalMetric` 那一行的实参填写。

- [ ] **Step 5: 运行，确认通过**

Run: `go test -tags nowebui ./hub/alert/ -run 'TestAnomaly' -v`
Expected: `TestAnomalyVerdict`（15 个子测试）、`TestAnomalyDetail`、`TestAnomalyNoFalsePositivesOverAWeek`、`TestAnomalyStepFiresAndRecovers`、`TestAnomalyShortSpikeDoesNotFire`、`TestAnomalyDirection`、`TestAnomalyNeedsHistory`、`TestAnomalyNoDataKeepsFiring`、`TestAnomalyWildcardLabel` 全部 PASS。整组耗时应在 30 秒以内（一周的用例跑 2016 个求值周期）。

排障提示：

- `TestAnomalyNoFalsePositivesOverAWeek` 报「the baseline cache was never used」：`evalOnce` 的 `switch` 没走到新分支（Step 4 第 2 处），或 `effectiveRules` 过滤掉了未知的 `kind`——后者是第 1 期的缺陷（它应当只按作用域筛选），回头修第 1 期。
- 阶跃用例不触发：先确认 `samples_1m` 里确实有行（`SELECT COUNT(*) FROM samples_1m`），再确认 `anomalyCurrent` 的窗口是 `[M−5min, M)` 而不是包含当前分钟。

Run: `go test -tags nowebui ./hub/alert/`
Expected: `ok`（第 1、2 期的引擎测试不受影响）。

- [ ] **Step 6: 提交**

```bash
git add hub/alert/anomaly.go hub/alert/anomaly_test.go hub/alert/engine.go hub/alert/eval.go
git commit -m "feat(alert): evaluate anomaly rules against the weekly baseline"
```

---

### Task 5: 规则接口与 OpenAPI 接受 `anomaly`

**Files:**
- Create: `hub/alert/anomaly_api.go`
- Modify: `hub/alert/routes_rules.go`（**L3**：`ruleJSON`、`ruleInput`、`toRuleJSON`、`buildRule`）
- Modify: `proto/openapi.yaml`
- Test: `hub/alert/anomaly_api_test.go`、`hub/alert/anomaly_routes_test.go`

**Interfaces:**
- Consumes:
  - Task 1：`store.AlertRule.DirectionBoth bool`，`CreateAlertRule` / `UpdateAlertRule` / `GetAlertRule` / `ListAlertRules` 会读写它；数据库 `kind` 的 CHECK 已允许 `anomaly`。
  - 第 1 期规则路由（包 `alert`，**L3**）：`type ruleJSON struct`（规则的响应体）、`type ruleInput struct`（`POST`/`PUT` 的请求体，含 `Kind string`、`Metric`、`Label`、`Op`、`Threshold float64`、`RecoverThreshold *float64`、`DurationSec int`）、`func toRuleJSON(r *store.AlertRule) ruleJSON`、`func (e *Engine) buildRule(ctx context.Context, in *ruleInput) (store.AlertRule, error)`（先填默认值：`Op` 空串改为 `">"`，`Severity` 空串改为 `"warning"`；再 `switch r.Kind` 分类校验，`default:` 分支返回 `badRequest("kind must be offline, metric or probe")`；之后统一校验 `duration_sec` 0–86400、`repeat_sec`、`severity`、`channel_ids`）、`func badRequest(format string, args ...any) error`（400 `bad_request`）。
  - `validate.MetricName(s string) bool`（包 `proto/validate`）。
  - 测试辅助（包 `alert` 的测试文件，**L3**）：`newAPIEnv(t) *apiEnv`、`(*apiEnv).call(role auth.Role, method, path string, body any) *hubtest.Response`（响应不符合 `proto/openapi.yaml` 时自动 `t.Errorf`）、`into[T any](t, rec, wantStatus) T`、`(*apiEnv).auditCount(action string) int`、`(*apiEnv).checkRoles(cases []roleCase)`、`roleCase{method, path string; body any; min auth.Role}`；`(*hubtest.Response).ErrorCode() string`；`(*engEnv).device(name, group string) int64`。
- Produces:
  - `func normalizeAnomaly(r *store.AlertRule) error`（包 `alert`）：校验并就地填默认值。
  - REST：`POST /api/v1/rules`、`PUT /api/v1/rules/{id}` 接受 `kind: "anomaly"` 与 `direction_both`；所有规则响应带 `direction_both`（非 `anomaly` 规则恒为 `false`）。
  - OpenAPI：`Rule`、`RuleInput`、`Alert` 的 `kind` 枚举含 `anomaly`；`Rule.direction_both`（必有）、`RuleInput.direction_both`（可选，默认 `false`）。

`kind=anomaly` 的校验与默认值（不通过返回 400 `bad_request`）：

| 字段 | 规则 |
|---|---|
| `metric` | 须通过 `validate.MetricName` |
| `label` | 最长 128 字节；`"*"` 表示每个标签分别求值，空串表示无标签序列 |
| `op` | `>`（只报偏高，缺省）或 `<`（只报偏低）；`direction_both = true` 时两侧都报，`op` 仍须合法但不起作用 |
| `threshold` | 灵敏度（几倍标准差）。`0`（即未填）改为 `3`；否则须在 `1`–`10` 之间，可以是小数 |
| `duration_sec` | `0`（即未填）改为 `900`；否则须在 `60`–`86400` 之间（当前值是 5 分钟滑动平均，小于一个求值周期的持续时间没有意义） |
| `recover_threshold` | 忽略并存为 NULL（恢复带固定为 `threshold − 1`） |
| `direction_both` | 布尔，缺省 `false`。其他 `kind` 的规则忽略该字段并存 `false` |

- [ ] **Step 1: 写失败的测试**

写入 `hub/alert/anomaly_api_test.go`：

```go
package alert

import (
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/store"
)

func TestNormalizeAnomaly(t *testing.T) {
	rt := 80.0
	r := store.AlertRule{Kind: "anomaly", Metric: "cpu.usage", Op: ">", RecoverThreshold: &rt}
	if err := normalizeAnomaly(&r); err != nil {
		t.Fatal(err)
	}
	if r.Threshold != 3 || r.DurationSec != 900 || r.RecoverThreshold != nil {
		t.Fatalf("defaults not applied: %+v", r)
	}

	r = store.AlertRule{Kind: "anomaly", Metric: "disk.usage", Label: "*", Op: "<", Threshold: 2.5, DurationSec: 60, DirectionBoth: true}
	if err := normalizeAnomaly(&r); err != nil || r.Threshold != 2.5 || r.DurationSec != 60 || !r.DirectionBoth {
		t.Fatalf("explicit values changed: %+v (%v)", r, err)
	}

	bad := []struct {
		name string
		r    store.AlertRule
		want string
	}{
		{"metric", store.AlertRule{Metric: "CPU usage!", Op: ">"}, "metric"},
		{"label", store.AlertRule{Metric: "cpu.usage", Label: strings.Repeat("x", 129), Op: ">"}, "label"},
		{"op", store.AlertRule{Metric: "cpu.usage", Op: ">="}, "op"},
		{"threshold low", store.AlertRule{Metric: "cpu.usage", Op: ">", Threshold: 0.5}, "threshold"},
		{"threshold high", store.AlertRule{Metric: "cpu.usage", Op: ">", Threshold: 10.5}, "threshold"},
		{"threshold negative", store.AlertRule{Metric: "cpu.usage", Op: ">", Threshold: -3}, "threshold"},
		{"duration short", store.AlertRule{Metric: "cpu.usage", Op: ">", DurationSec: 59}, "duration_sec"},
		{"duration negative", store.AlertRule{Metric: "cpu.usage", Op: ">", DurationSec: -1}, "duration_sec"},
	}
	for _, c := range bad {
		t.Run(c.name, func(t *testing.T) {
			err := normalizeAnomaly(&c.r)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want one mentioning %q", err, c.want)
			}
		})
	}
}
```

写入 `hub/alert/anomaly_routes_test.go`：

```go
package alert

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
)

func TestAnomalyRuleAPI(t *testing.T) {
	e := newAPIEnv(t)

	// Defaults: sensitivity 3, 15 minutes, high side only.
	created := into[ruleJSON](t, e.call(auth.RoleOperator, http.MethodPost, "/api/v1/rules", map[string]any{
		"name": "CPU anomaly", "scope_type": "global", "kind": "anomaly", "metric": "cpu.usage", "threshold": 0,
		"recover_threshold": 50,
	}), http.StatusCreated)
	if created.Kind != "anomaly" || created.Metric != "cpu.usage" || created.Op != ">" || created.Threshold != 3 ||
		created.DurationSec != 900 || created.DirectionBoth || created.RecoverThreshold != nil || created.Severity != "warning" {
		t.Fatalf("created rule: %+v", created)
	}
	if e.auditCount("rule.create") != 1 {
		t.Fatal("rule.create was not audited")
	}

	// The stored row matches the response.
	stored, err := e.st.GetAlertRule(context.Background(), created.ID)
	if err != nil || stored.Kind != "anomaly" || stored.Threshold != 3 || stored.DurationSec != 900 || stored.DirectionBoth {
		t.Fatalf("stored rule: %+v (%v)", stored, err)
	}

	// Full replacement through PUT, both directions.
	path := fmt.Sprintf("/api/v1/rules/%d", created.ID)
	updated := into[ruleJSON](t, e.call(auth.RoleOperator, http.MethodPut, path, map[string]any{
		"name": "Disk anomaly", "scope_type": "global", "kind": "anomaly", "metric": "disk.usage", "label": "*",
		"op": "<", "threshold": 2.5, "duration_sec": 600, "direction_both": true, "severity": "critical",
	}), http.StatusOK)
	if updated.Metric != "disk.usage" || updated.Label != "*" || updated.Op != "<" || updated.Threshold != 2.5 ||
		updated.DurationSec != 600 || !updated.DirectionBoth || updated.Severity != "critical" {
		t.Fatalf("updated rule: %+v", updated)
	}

	// The list carries direction_both for every rule.
	list := into[listJSON[ruleJSON]](t, e.call(auth.RoleViewer, http.MethodGet, "/api/v1/rules", nil), http.StatusOK)
	found := false
	for _, r := range list.Items {
		if r.ID == created.ID {
			found = r.DirectionBoth && r.Kind == "anomaly"
		}
	}
	if !found {
		t.Fatalf("the anomaly rule is missing from the list or lost direction_both: %+v", list.Items)
	}

	// Other kinds ignore direction_both.
	metric := into[ruleJSON](t, e.call(auth.RoleOperator, http.MethodPost, "/api/v1/rules", map[string]any{
		"name": "CPU high", "scope_type": "global", "kind": "metric", "metric": "cpu.usage", "threshold": 90,
		"direction_both": true,
	}), http.StatusCreated)
	if metric.DirectionBoth {
		t.Fatal("direction_both must be false for a metric rule")
	}
}

func TestAnomalyRuleAPIValidation(t *testing.T) {
	e := newAPIEnv(t)
	base := func(over map[string]any) map[string]any {
		body := map[string]any{"name": "CPU anomaly", "scope_type": "global", "kind": "anomaly", "metric": "cpu.usage", "threshold": 3}
		for k, v := range over {
			body[k] = v
		}
		return body
	}
	for name, body := range map[string]map[string]any{
		"metric missing":     base(map[string]any{"metric": ""}),
		"op":                 base(map[string]any{"op": "="}),
		"threshold too low":  base(map[string]any{"threshold": 0.5}),
		"threshold too high": base(map[string]any{"threshold": 11}),
		"duration too short": base(map[string]any{"duration_sec": 30}),
		"duration too long":  base(map[string]any{"duration_sec": 86401}),
		"unknown kind":       base(map[string]any{"kind": "forecast"}),
	} {
		rec := e.call(auth.RoleOperator, http.MethodPost, "/api/v1/rules", body)
		if rec.Status != http.StatusBadRequest || rec.ErrorCode() != "bad_request" {
			t.Errorf("%s: status %d code %q, want 400 bad_request; body: %s", name, rec.Status, rec.ErrorCode(), rec.Body)
		}
	}
	if n := e.auditCount("rule.create"); n != 0 {
		t.Fatalf("%d rules were created by invalid requests", n)
	}
}

func TestAnomalyRuleAPIRoles(t *testing.T) {
	e := newAPIEnv(t)
	e.checkRoles([]roleCase{
		{http.MethodPost, "/api/v1/rules", map[string]any{
			"name": "CPU anomaly", "scope_type": "global", "kind": "anomaly", "metric": "cpu.usage", "threshold": 3,
		}, auth.RoleOperator},
	})
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/alert/ -run 'TestNormalizeAnomaly|TestAnomalyRuleAPI' -v`
Expected: 编译失败，`undefined: normalizeAnomaly`、`created.DirectionBoth undefined`。

- [ ] **Step 3: 实现校验**

写入 `hub/alert/anomaly_api.go`：

```go
package alert

import (
	"errors"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// Defaults and bounds of anomaly rules (phase 5 spec, section 4).
const (
	anomalyDefaultThreshold = 3.0
	anomalyDefaultDuration  = 900
	anomalyMinDuration      = 60
)

// normalizeAnomaly validates the fields of an anomaly rule and fills in its
// defaults in place. r.Op must already carry its default.
func normalizeAnomaly(r *store.AlertRule) error {
	if !validate.MetricName(r.Metric) {
		return errors.New("metric is not a valid metric name")
	}
	if len(r.Label) > 128 {
		return errors.New("label must be at most 128 bytes")
	}
	if r.Op != ">" && r.Op != "<" {
		return errors.New("op must be > or <")
	}
	if r.Threshold == 0 {
		r.Threshold = anomalyDefaultThreshold
	}
	if !(r.Threshold >= 1 && r.Threshold <= 10) {
		return errors.New("threshold must be between 1 and 10 standard deviations for anomaly rules")
	}
	if r.DurationSec == 0 {
		r.DurationSec = anomalyDefaultDuration
	}
	if r.DurationSec < anomalyMinDuration {
		return errors.New("duration_sec must be at least 60 for anomaly rules")
	}
	r.RecoverThreshold = nil // the recovery band is always threshold-1
	return nil
}
```

- [ ] **Step 4: 修改规则路由（四处，L3）**

在 `hub/alert/routes_rules.go` 中：

1. `type ruleJSON struct`：在 `DurationSec` 字段之后加一行

```go
	DirectionBoth    bool     `json:"direction_both"`
```

2. `type ruleInput struct`：在 `DurationSec` 字段之后加一行

```go
	DirectionBoth    bool     `json:"direction_both"`
```

3. `func toRuleJSON`：在返回的 `ruleJSON{…}` 字面量里加上 `DirectionBoth: r.DirectionBoth,`。

4. `func (e *Engine) buildRule`：在 `switch r.Kind` 中、`default:` 分支之前加入一个分支，并把 `default:` 分支的文字补上新类型：

```go
	case "anomaly":
		r.DirectionBoth = in.DirectionBoth
		if err := normalizeAnomaly(&r); err != nil {
			return r, badRequest("%s", err.Error())
		}
	default:
		return r, badRequest("kind must be offline, metric, probe or anomaly")
```

`default:` 分支里若第 2 期已经列了别的类型（例如 `traffic`），保留它们，只在末尾补 `anomaly`。`r.DirectionBoth` **只在这个分支里赋值**，其他类型的规则因此恒为 `false`。`duration_sec` 的上限（86400）由 `switch` 之后的既有校验负责，不用重复。

- [ ] **Step 5: 修改 OpenAPI**

在 `proto/openapi.yaml` 的 `components.schemas` 里改三个结构（都是加法）：

1. `Alert`、`Rule`、`RuleInput` 的 `kind` 属性：在 `enum` 列表末尾加上 `anomaly`。以第 1 期的写法为例，改后是

```yaml
        kind: { type: string, enum: [offline, metric, probe, anomaly] }
```

（第 2 期若已往枚举里加过值，保留它们，把 `anomaly` 加在最后。）

2. `Rule`：`required` 列表加上 `direction_both`，`properties` 里 `duration_sec` 之后加上

```yaml
        direction_both: { type: boolean, description: Anomaly rules only. true reports deviations on both sides of the baseline; false reports the side selected by op. Always false for other kinds. }
```

并把 `threshold` 属性的描述补一句（若该属性没有 `description`，加上）：`For anomaly rules: the sensitivity in standard deviations (1-10, default 3).`

3. `RuleInput`：`properties` 里 `duration_sec` 之后加上

```yaml
        direction_both: { type: boolean, default: false, description: Anomaly rules only; ignored for other kinds. }
```

`RuleInput.duration_sec` 的描述补一句：`Anomaly rules: 0 means the default of 900; otherwise at least 60.`

- [ ] **Step 6: 运行，确认通过**

Run: `go test -tags nowebui ./hub/alert/ -run 'TestNormalizeAnomaly|TestAnomalyRuleAPI' -v`
Expected: `TestNormalizeAnomaly`（含 8 个子测试）、`TestAnomalyRuleAPI`、`TestAnomalyRuleAPIValidation`、`TestAnomalyRuleAPIRoles` 全部 PASS，且输出里没有 OpenAPI 校验报错（`hubtest` 发现响应与 `openapi.yaml` 不符时会 `t.Errorf`）。

Run: `go test -tags nowebui ./hub/... ./proto/...`
Expected: 全部 `ok`。第 1 期的规则接口测试若有逐字段比较整个 JSON 的断言，会因为多出 `direction_both` 而失败——那是预期内的，给那条断言补上 `"direction_both": false`。

- [ ] **Step 7: 提交**

```bash
git add hub/alert/anomaly_api.go hub/alert/anomaly_api_test.go hub/alert/anomaly_routes_test.go hub/alert/routes_rules.go proto/openapi.yaml
git commit -m "feat(alert): accept anomaly rules in the rule API"
```

---

### Task 6: 网页规则表单支持 `anomaly`

**Files:**
- Create: `web/src/views/anomaly/anomalyRule.ts`
- Create: `web/src/views/anomaly/AnomalyRuleFields.vue`
- Modify: `web/src/models/rules.ts`、`web/src/models/rules.test.ts`、`web/src/stores/settings.test.ts`、`web/src/components/settings/RuleDialog.vue`（**W2**；p1-06 Task 19–20 建立，p2-06 Task 15 Step 7 改过）、`web/src/api/schema.d.ts`（重新生成）、`web/src/i18n/zh-CN.json`、`web/src/i18n/en.json`
- Test: `web/src/views/anomaly/anomalyRule.test.ts`

**Interfaces:**
- Consumes:
  - Task 5 的接口：规则对象有 `kind`（可为 `"anomaly"`）、`metric`、`label`、`op`（`">"`/`"<"`）、`threshold`（灵敏度，1–10）、`duration_sec`（60–86400）、`direction_both`（布尔，响应里必有）。`POST`/`PUT /api/v1/rules` 的请求体同名字段（`direction_both` 可选）。
  - 既有网页（**W1**、**W2**、**W4**）：`vue-i18n` 的 `useI18n()`；`@/models/rules` 的 `RULE_KINDS`、`interface RuleForm`、`emptyRuleForm`、`ruleToForm`、`formToRuleInput`、`validateRuleForm`、`ruleCondition`、`metricLabelKey`；`RuleDialog.vue` 的 `const form = reactive<RuleForm>(…)`、`watch(() => props.open, …)`、`submit()`；`@/utils/format` 的 `formatDuration`；`pnpm --dir web run gen:api`。
- Produces:
  - `web/src/views/anomaly/anomalyRule.ts` 导出：`type Direction = 'high' | 'low' | 'both'`；`interface AnomalyFields { threshold: number; duration_sec: number; op: '>' | '<'; direction_both: boolean }`；`ANOMALY_DEFAULTS`；`usesMetric(kind: string): boolean`；`directionOf(f)`；`withDirection(f, d)`；`fieldsFromRule(rule)`；`type AnomalyError = 'threshold' | 'duration'`；`validateAnomaly(f): AnomalyError[]`。
  - 组件 `AnomalyRuleFields.vue`：`v-model` 绑定一个 `AnomalyFields`；自身不发请求。
  - 语言包顶层键 `anomaly`（两份语言包键集合相同），以及 `rules.kind.anomaly`。
  - `@/models/rules`：`RULE_KINDS` 含 `'anomaly'`；`RuleForm.metric`/`label`/`op` 对 `anomaly` 也生效；`formToRuleInput` 输出 `direction_both: false`（异常规则由对话框覆盖为专用字段）；`ruleCondition` 对 `anomaly` 返回 `{ key: 'anomaly.condition', params: { metric, label, sensitivity, duration } }`。

- [ ] **Step 1: 写失败的测试**

写入 `web/src/views/anomaly/anomalyRule.test.ts`：

```ts
import { describe, expect, it } from 'vitest'
import {
  ANOMALY_DEFAULTS,
  directionOf,
  fieldsFromRule,
  usesMetric,
  validateAnomaly,
  withDirection,
} from './anomalyRule'

describe('anomaly rule fields', () => {
  it('has the defaults of the spec', () => {
    expect(ANOMALY_DEFAULTS).toEqual({ threshold: 3, duration_sec: 900, op: '>', direction_both: false })
  })

  it('maps op and direction_both to a direction and back', () => {
    expect(directionOf({ ...ANOMALY_DEFAULTS })).toBe('high')
    expect(directionOf({ ...ANOMALY_DEFAULTS, op: '<' })).toBe('low')
    expect(directionOf({ ...ANOMALY_DEFAULTS, op: '<', direction_both: true })).toBe('both')

    expect(withDirection(ANOMALY_DEFAULTS, 'low')).toEqual({ ...ANOMALY_DEFAULTS, op: '<', direction_both: false })
    expect(withDirection(ANOMALY_DEFAULTS, 'both')).toEqual({ ...ANOMALY_DEFAULTS, op: '>', direction_both: true })
    expect(withDirection({ ...ANOMALY_DEFAULTS, op: '<', direction_both: true }, 'high')).toEqual(ANOMALY_DEFAULTS)
    // withDirection never mutates its argument.
    expect(ANOMALY_DEFAULTS.direction_both).toBe(false)
  })

  it('reads the fields of an existing rule', () => {
    expect(fieldsFromRule({ threshold: 2.5, duration_sec: 600, op: '<', direction_both: true })).toEqual({
      threshold: 2.5,
      duration_sec: 600,
      op: '<',
      direction_both: true,
    })
    // A rule of another kind that is being switched to anomaly gets the defaults.
    expect(fieldsFromRule({ threshold: 90, duration_sec: 0, op: '>' })).toEqual(ANOMALY_DEFAULTS)
  })

  it('validates sensitivity and duration', () => {
    expect(validateAnomaly(ANOMALY_DEFAULTS)).toEqual([])
    expect(validateAnomaly({ ...ANOMALY_DEFAULTS, threshold: 1, duration_sec: 60 })).toEqual([])
    expect(validateAnomaly({ ...ANOMALY_DEFAULTS, threshold: 10, duration_sec: 86400 })).toEqual([])
    expect(validateAnomaly({ ...ANOMALY_DEFAULTS, threshold: 0.9 })).toEqual(['threshold'])
    expect(validateAnomaly({ ...ANOMALY_DEFAULTS, threshold: 10.1 })).toEqual(['threshold'])
    expect(validateAnomaly({ ...ANOMALY_DEFAULTS, threshold: Number.NaN })).toEqual(['threshold'])
    expect(validateAnomaly({ ...ANOMALY_DEFAULTS, duration_sec: 59 })).toEqual(['duration'])
    expect(validateAnomaly({ ...ANOMALY_DEFAULTS, duration_sec: 86401 })).toEqual(['duration'])
    expect(validateAnomaly({ ...ANOMALY_DEFAULTS, duration_sec: 90.5 })).toEqual(['duration'])
    expect(validateAnomaly({ ...ANOMALY_DEFAULTS, threshold: 0, duration_sec: 0 })).toEqual(['threshold', 'duration'])
  })

  it('knows which kinds need a metric and a label', () => {
    expect(usesMetric('metric')).toBe(true)
    expect(usesMetric('anomaly')).toBe(true)
    expect(usesMetric('offline')).toBe(false)
    expect(usesMetric('probe')).toBe(false)
  })
})
```

- [ ] **Step 2: 运行，确认失败**

Run: `pnpm --dir web test -- src/views/anomaly/anomalyRule.test.ts`
Expected: 失败，`Failed to resolve import "./anomalyRule"`。

- [ ] **Step 3: 实现字段模型**

写入 `web/src/views/anomaly/anomalyRule.ts`：

```ts
// Field model of anomaly alert rules (phase 5 spec, section 4).

export type Direction = 'high' | 'low' | 'both'

export interface AnomalyFields {
  /** Sensitivity in standard deviations, 1-10. */
  threshold: number
  /** How long the value must stay outside the band, 60-86400 seconds. */
  duration_sec: number
  op: '>' | '<'
  direction_both: boolean
}

export const ANOMALY_DEFAULTS: Readonly<AnomalyFields> = Object.freeze({
  threshold: 3,
  duration_sec: 900,
  op: '>',
  direction_both: false,
})

/** Kinds whose rules name a metric and a label. */
export function usesMetric(kind: string): boolean {
  return kind === 'metric' || kind === 'anomaly'
}

export function directionOf(f: Pick<AnomalyFields, 'op' | 'direction_both'>): Direction {
  if (f.direction_both) return 'both'
  return f.op === '<' ? 'low' : 'high'
}

export function withDirection(f: AnomalyFields, d: Direction): AnomalyFields {
  return { ...f, op: d === 'low' ? '<' : '>', direction_both: d === 'both' }
}

/**
 * Reads the anomaly fields of a rule. Values outside the anomaly ranges (a
 * rule of another kind that is being switched over) fall back to the defaults.
 */
export function fieldsFromRule(rule: {
  threshold: number
  duration_sec: number
  op: string
  direction_both?: boolean
}): AnomalyFields {
  const f: AnomalyFields = {
    threshold: rule.threshold,
    duration_sec: rule.duration_sec,
    op: rule.op === '<' ? '<' : '>',
    direction_both: rule.direction_both === true,
  }
  const errors = validateAnomaly(f)
  if (errors.includes('threshold')) f.threshold = ANOMALY_DEFAULTS.threshold
  if (errors.includes('duration')) f.duration_sec = ANOMALY_DEFAULTS.duration_sec
  return f
}

export type AnomalyError = 'threshold' | 'duration'

export function validateAnomaly(f: AnomalyFields): AnomalyError[] {
  const errors: AnomalyError[] = []
  if (!(f.threshold >= 1 && f.threshold <= 10)) errors.push('threshold')
  if (!Number.isInteger(f.duration_sec) || f.duration_sec < 60 || f.duration_sec > 86400) errors.push('duration')
  return errors
}
```

- [ ] **Step 4: 运行，确认通过**

Run: `pnpm --dir web test -- src/views/anomaly/anomalyRule.test.ts`
Expected: 5 个用例全部通过。

- [ ] **Step 5: 加语言包文案**

在 `web/src/i18n/en.json` 的顶层对象里加入键 `anomaly`（**W1**：扁平键的语言包把它拍平为 `anomaly.kind` 等）：

```json
  "anomaly": {
    "kind": "Anomaly detection",
    "sensitivity": "Sensitivity",
    "sensitivityHelp": "How many standard deviations from the usual value count as abnormal (1–10). Lower is more sensitive; the default is 3.",
    "sensitivityInvalid": "Sensitivity must be between 1 and 10.",
    "duration": "For at least (minutes)",
    "durationHelp": "The value must stay outside the usual range this long before the alert fires. The default is 15 minutes.",
    "durationInvalid": "The duration must be between 1 and 1440 minutes.",
    "direction": "Direction",
    "directionHigh": "Unusually high only",
    "directionLow": "Unusually low only",
    "directionBoth": "Both directions",
    "historyHint": "Needs at least 2 weeks of history. The baseline is built from the same hour of the same weekday over the past 4 weeks; a series with less data is not evaluated and raises no alert.",
    "condition": "{metric} {label} outside its usual range (sensitivity {sensitivity}) for {duration}"
  }
```

并在已有的 `rules.kind` 对象（`label`、`metric`、`offline`、`probe`）末尾追加一项（前一项后面补逗号）：

```json
"anomaly": "Anomaly detection"
```

在 `web/src/i18n/zh-CN.json` 的顶层对象里加入同样的键：

```json
  "anomaly": {
    "kind": "异常检测",
    "sensitivity": "灵敏度",
    "sensitivityHelp": "偏离平时水平多少倍标准差算异常（1–10）。数值越小越敏感，默认 3。",
    "sensitivityInvalid": "灵敏度必须在 1 到 10 之间。",
    "duration": "持续时间（分钟）",
    "durationHelp": "数值持续超出平时范围这么久才触发告警，默认 15 分钟。",
    "durationInvalid": "持续时间必须在 1 到 1440 分钟之间。",
    "direction": "方向",
    "directionHigh": "只报偏高",
    "directionLow": "只报偏低",
    "directionBoth": "两个方向都报",
    "historyHint": "需要至少 2 周历史数据。基线取过去 4 周同一星期几、同一小时的数据；历史不足的序列不会判定，也不会告警。",
    "condition": "{metric} {label} 超出平时范围（灵敏度 {sensitivity}），持续 {duration}"
  }
```

并在已有的 `rules.kind` 对象末尾追加：

```json
"anomaly": "异常检测"
```

- [ ] **Step 6: 写字段组件**

写入 `web/src/views/anomaly/AnomalyRuleFields.vue`：

```vue
<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { directionOf, validateAnomaly, withDirection, type AnomalyFields, type Direction } from './anomalyRule'

const props = defineProps<{ modelValue: AnomalyFields }>()
const emit = defineEmits<{ 'update:modelValue': [value: AnomalyFields] }>()
const { t } = useI18n()

const errors = computed(() => validateAnomaly(props.modelValue))
const direction = computed(() => directionOf(props.modelValue))
const minutes = computed(() => props.modelValue.duration_sec / 60)

function onSensitivity(e: Event) {
  emit('update:modelValue', { ...props.modelValue, threshold: Number((e.target as HTMLInputElement).value) })
}

function onMinutes(e: Event) {
  const m = Number((e.target as HTMLInputElement).value)
  emit('update:modelValue', { ...props.modelValue, duration_sec: Math.round(m * 60) })
}

function onDirection(e: Event) {
  emit('update:modelValue', withDirection(props.modelValue, (e.target as HTMLSelectElement).value as Direction))
}
</script>

<template>
  <div class="anomaly-fields">
    <p class="anomaly-hint" role="note">{{ t('anomaly.historyHint') }}</p>

    <label class="anomaly-field">
      <span>{{ t('anomaly.sensitivity') }}</span>
      <input
        type="number"
        min="1"
        max="10"
        step="0.5"
        :value="modelValue.threshold"
        :aria-invalid="errors.includes('threshold')"
        data-test="anomaly-sensitivity"
        @input="onSensitivity"
      />
      <small v-if="errors.includes('threshold')" class="anomaly-error">{{ t('anomaly.sensitivityInvalid') }}</small>
      <small v-else>{{ t('anomaly.sensitivityHelp') }}</small>
    </label>

    <label class="anomaly-field">
      <span>{{ t('anomaly.duration') }}</span>
      <input
        type="number"
        min="1"
        max="1440"
        step="1"
        :value="minutes"
        :aria-invalid="errors.includes('duration')"
        data-test="anomaly-duration"
        @input="onMinutes"
      />
      <small v-if="errors.includes('duration')" class="anomaly-error">{{ t('anomaly.durationInvalid') }}</small>
      <small v-else>{{ t('anomaly.durationHelp') }}</small>
    </label>

    <label class="anomaly-field">
      <span>{{ t('anomaly.direction') }}</span>
      <select :value="direction" data-test="anomaly-direction" @change="onDirection">
        <option value="high">{{ t('anomaly.directionHigh') }}</option>
        <option value="low">{{ t('anomaly.directionLow') }}</option>
        <option value="both">{{ t('anomaly.directionBoth') }}</option>
      </select>
    </label>
  </div>
</template>

<style scoped>
.anomaly-fields {
  display: grid;
  gap: 12px;
}
.anomaly-hint {
  margin: 0;
  padding: 8px 12px;
  border-radius: 8px;
  border: 1px solid color-mix(in srgb, currentColor 20%, transparent);
  font-size: 0.875rem;
}
.anomaly-field {
  display: grid;
  gap: 4px;
}
.anomaly-field small {
  opacity: 0.75;
}
.anomaly-field .anomaly-error {
  opacity: 1;
  color: #d92d20;
}
</style>
```

- [ ] **Step 7: 接进规则模型与规则对话框（W2）**

7.1 重新生成接口类型（Task 5 改了 `Rule`、`RuleInput`、`Alert` 的 `kind` 枚举并给 `Rule` 加了必有的 `direction_both`），让 `Rule['kind']` 含 `'anomaly'`：

Run: `pnpm --dir web run gen:api && grep -c "direction_both" web/src/api/schema.d.ts`
Expected: 打印 `gen-api: wrote src/api/schema.d.ts`；计数不小于 `2`（`Rule` 与 `RuleInput` 各有一个 `direction_both` 属性）。

7.2 `Rule` 响应里 `direction_both` 是必有字段，第 1 期测试里写成 `Rule` 字面量的两个夹具要补上它（p2-06 Task 15 Step 7.2、7.3 的版本各加一项，其余不变）：

- `web/src/models/rules.test.ts` 的 `const rule: Rule = { … }` 里，在 `escalate_after_sec: 900, escalate_channel_ids: [3],` 之后加 `direction_both: false,`；同文件第一个用例 `it('round-trips a metric rule', …)` 的 `toEqual({ … })` 期望对象里，在 `escalate_after_sec: 900, escalate_channel_ids: [3],` 之后同样加 `direction_both: false,`。
- `web/src/stores/settings.test.ts` 的 `const rule: Rule = { … }` 里，在 `escalate_after_sec: 0, escalate_channel_ids: [],` 之后加 `direction_both: false,`。

7.3 `web/src/models/rules.ts`（p2-06 Task 15 Step 7.1 的版本）：

（1）在 `import { intInRange, … } from './validation'` 之后加：

```ts
import { usesMetric } from '@/views/anomaly/anomalyRule'
```

（2）把 `export const RULE_KINDS: readonly RuleKind[] = ['metric', 'offline', 'probe']` 替换为：

```ts
// 'anomaly' (phase 5) uses metric and label like 'metric'; its own fields live in AnomalyRuleFields.
export const RULE_KINDS: readonly RuleKind[] = ['metric', 'offline', 'probe', 'anomaly']
```

（3）`ruleToForm` 里 `metric: r.kind === 'metric' ? r.metric : 'cpu.usage',` 这一行替换为：

```ts
    metric: usesMetric(r.kind) ? r.metric : 'cpu.usage',
```

（4）`formToRuleInput` 整体替换为：

```ts
export function formToRuleInput(f: RuleForm): RuleInput {
  const metric = usesMetric(f.kind)
  return {
    name: f.name.trim(),
    scope_type: f.scope_type,
    scope_value: f.scope_type === 'global' ? '' : f.scope_value.trim(),
    kind: f.kind,
    metric: metric ? f.metric : '',
    label: metric ? f.label.trim() : '',
    op: metric ? f.op : '>',
    threshold: Number(f.threshold),
    recover_threshold: f.kind === 'metric' && f.recover.trim() !== '' ? Number(f.recover) : null,
    duration_sec: Number(f.duration_sec),
    severity: f.severity,
    repeat_sec: Number(f.repeat_sec),
    channel_ids: [...f.channel_ids],
    enabled: f.enabled,
    escalate_after_sec: f.escalate_after_sec,
    escalate_channel_ids: f.escalate_after_sec > 0 ? [...f.escalate_channel_ids] : [],
    // RuleDialog overrides threshold, duration_sec, op and direction_both for anomaly rules.
    direction_both: false,
  }
}
```

（5）`validateRuleForm` 里 `if (f.kind === 'metric') {` 那一整块替换为（指标与标签对异常规则同样必填；恢复阈值只属于指标规则）：

```ts
  if (usesMetric(f.kind)) {
    const metric = required(f.metric)
    if (metric) e.metric = metric
    const label = maxLength(f.label.trim(), 128)
    if (label) e.label = label
  }
  if (f.kind === 'metric' && f.recover.trim() !== '') {
    const recover = numberValue(f.recover)
    if (recover) e.recover = recover
  }
```

（异常规则的灵敏度与持续时间由 `validateAnomaly` 校验；`form.threshold`、`form.duration_sec` 对它只是隐藏的旧值，仍按原规则校验，默认值与 `ruleToForm` 的结果都能通过。）

（6）`ruleCondition` 整体替换为：

```ts
export function ruleCondition(r: Rule): { key: string; params: Record<string, string> } {
  const duration = formatDuration(r.duration_sec)
  if (r.kind === 'offline') return { key: 'rules.cond.offline', params: { threshold: formatDuration(r.threshold), duration } }
  if (r.kind === 'probe') return { key: 'rules.cond.probe', params: { threshold: String(r.threshold), duration } }
  if (r.kind === 'anomaly') {
    return { key: 'anomaly.condition', params: { metric: metricLabelKey(r.metric), label: r.label, sensitivity: String(r.threshold), duration } }
  }
  return {
    key: 'rules.cond.metric',
    params: { metric: metricLabelKey(r.metric), label: r.label, op: r.op, threshold: formatValue(metricUnit(r.metric), r.threshold), duration },
  }
}
```

（`SettingsRulesView.vue` 的 `conditionText` 已经先翻译 `params.metric` 再套用 `key`，不用改。）

7.4 `web/src/components/settings/RuleDialog.vue`（p1-06 Task 20，p2-06 Task 15 Step 7.4 改过）：

（1）在 p2-06 加的 `import { validateEscalation } from '@/models/escalation'` 之后加：

```ts
import AnomalyRuleFields from '@/views/anomaly/AnomalyRuleFields.vue'
import { ANOMALY_DEFAULTS, fieldsFromRule, usesMetric, validateAnomaly, type AnomalyFields } from '@/views/anomaly/anomalyRule'
```

（2）在 `const unitKey = computed(() => \`rules.unit.${metricUnit(form.metric)}\`)` 之后加：

```ts
const anomaly = ref<AnomalyFields>({ ...ANOMALY_DEFAULTS })
```

（3）打开对话框的 `watch(() => props.open, …)` 整块替换为（多了最后一行赋值）：

```ts
watch(
  () => props.open,
  (open) => {
    if (!open) return
    Object.assign(form, props.rule ? ruleToForm(props.rule) : emptyRuleForm())
    tried.value = false
    error.value = ''
    anomaly.value = props.rule?.kind === 'anomaly' ? fieldsFromRule(props.rule) : { ...ANOMALY_DEFAULTS }
  },
  { immediate: true },
)
```

（4）`submit()` 整体替换为：

```ts
async function submit(): Promise<void> {
  tried.value = true
  error.value = ''
  if (hasErrors(validateRuleForm(form)) || validateEscalation(form.escalate_after_sec, form.escalate_channel_ids).length > 0) return
  // AnomalyRuleFields already shows what is wrong.
  if (form.kind === 'anomaly' && validateAnomaly(anomaly.value).length > 0) return
  busy.value = true
  try {
    const input = formToRuleInput(form)
    if (form.kind === 'anomaly') Object.assign(input, anomaly.value, { recover_threshold: null })
    await store.saveRule(input, props.rule?.id)
    pushToast({ kind: 'success', message: t('common.saved') })
    emit('update:open', false)
  } catch (e) {
    error.value = errorText(e)
  } finally {
    busy.value = false
  }
}
```

（5）模板里把指标类型那一块的开头

```vue
      <template v-if="form.kind === 'metric'">
        <div class="grid rule__two">
```

替换为下面这段：指标与标签对 `metric`、`anomaly` 都显示，比较符、阈值、恢复阈值只对 `metric` 显示，`anomaly` 换成专用字段。

```vue
      <template v-if="usesMetric(form.kind)">
        <div class="grid rule__two">
```

再把同一块里的 `<div class="grid rule__three">`（比较符、阈值、恢复阈值三格所在的那个，位于标签输入框之后）替换为：

```vue
        <AnomalyRuleFields v-if="form.kind === 'anomaly'" v-model="anomaly" />
        <div v-else class="grid rule__three">
```

（块后面的 `<FormField v-else-if="form.kind === 'offline'" …>` 与 `<FormField v-else …>` 不变：`anomaly` 走第一个分支，不会落到「探测」的阈值输入框。）

（6）通用的「持续时间」输入框对异常规则隐藏（异常规则在专用字段里按分钟填写）。把

```vue
        <FormField v-slot="f" :label="t('rules.duration')" :hint="t('rules.durationHint')" :error="fe(errors.duration_sec)">
```

替换为：

```vue
        <FormField v-if="form.kind !== 'anomaly'" v-slot="f" :label="t('rules.duration')" :hint="t('rules.durationHint')" :error="fe(errors.duration_sec)">
```

类型下拉框按 `RULE_KINDS` 渲染 `t(\`rules.kind.${k}\`)`，Step 5 已加 `rules.kind.anomaly`，不用改。

- [ ] **Step 8: 运行检查**

Run: `pnpm --dir web test && pnpm --dir web typecheck`
Expected: 全部通过（含 `i18n.test.ts` 的「两份语言包键集合一致」与 `dynamic-keys.test.ts` 对 `rules.kind.anomaly` 的检查）。

手工冒烟（有可运行的面板时）：新建规则 → 类型选「异常检测」→ 出现「需要至少 2 周历史数据」提示、灵敏度（默认 3）、持续时间（默认 15）、方向三个字段；保存后列表显示该规则，重新打开编辑时三个字段的值与保存时一致；切换界面语言为 English 后提示变为 “Needs at least 2 weeks of history…”。

- [ ] **Step 9: 提交**

```bash
git add web/src/views/anomaly web/src/models/rules.ts web/src/models/rules.test.ts web/src/stores/settings.test.ts \
  web/src/components/settings/RuleDialog.vue web/src/api/schema.d.ts web/src/i18n/zh-CN.json web/src/i18n/en.json
git commit -m "feat(web): add anomaly fields to the alert rule form"
```

C 部分到此完成，可以单独发布。

---

## D：定期报告（Task 7–14）

本部分共用的定义（每个任务的 Interfaces 里会重复它用到的那几条）：

1. **报告周期。** 周报的周期是报告时区（`reports.tz`）里**发送时刻所在那一周之前的那个完整自然周**，周一 00:00 起、下周一 00:00 止（左闭右开）；月报是发送时刻所在月份之前的那个完整自然月，1 日 00:00 起、下月 1 日 00:00 止。「上一周期」是紧挨着它之前的那一个自然周/月。周期的起止与 `send_weekday`、`send_day`、`send_minute` 无关——周三发的周报仍然覆盖上周一到上周日。
2. **本地时刻换算。** 把「时区里某年某月某日的第 `m` 分钟」换成时间点时：这个本地时刻存在且唯一，取它；因夏令时回拨而出现两次，取**较早**的那次；因夏令时拨快而不存在，取**顺延缺口长度之后**的时刻（例如纽约 02:30 不存在的那天取 03:30）。这与 `java.time` 的规则相同；Go 的 `time.Date` 在这两种情况下的结果没有保证，所以不直接用它。
3. **应发时刻。** 周报在每个本地星期 `send_weekday`（1 = 周一 … 7 = 周日）的第 `send_minute` 分钟；月报在每月 `send_day` 日（1–28）的第 `send_minute` 分钟。
4. **补发。** 调度每分钟检查一次。设 `due` 为不晚于现在的最近一次应发时刻，`ref = max(created_at, last_sent_at)`（`last_sent_at` 为 NULL 时按 0）。`due <= ref` 说明这一期已经发过（或报告是在这个时刻之后才创建的），不发；`now − due > 6 小时` 说明错过太久，跳过；否则生成、记 `last_sent_at = now`、投递。「立即发送」不改 `last_sent_at`，不影响下一次定时发送。
5. **数字口径。** 报告里的每个数字都与面板同一时间段看到的一致：指标来自 `store.QueryRange`（即 `GET /api/v1/devices/{id}/metrics` 背后的查询），平均值是返回的各点 `avg` 的算术平均（不按样本数加权），峰值是各点 `max` 的最大值；可用率与公开状态页用同一算法；告警数是 `fired_at` 落在周期内的 `alerts` 行数。

---

### Task 7: 迁移 R 与报告存储

**Files:**
- Create: `hub/store/migrations/000N_v0N.sql`（N = 执行本任务时现有最大编号 + 1，见 Global Constraints；先做 C 时通常是 `0007_v07.sql`，只做 D 或先做 D 时通常是 `0006_v06.sql`）
- Create: `hub/store/reports.go`
- Test: `hub/store/reports_test.go`

**Interfaces:**
- Consumes:
  - `store.Open(ctx, path string, clk clock.Clock) (*Store, error)`（打开时执行全部迁移）、`(*Store).Write(ctx, func(tx *sql.Tx) error) error`、`(*Store).Reader() *sql.DB`、`store.ErrNotFound`、`(*Store).CreateDevice(ctx, name, group, tokenHash, fingerprint string) (int64, error)`、`clock.NewFake(start time.Time) *clock.Fake`。
  - 表 `settings(key TEXT PRIMARY KEY, value TEXT NOT NULL)`；表 `alerts`（列 `device_id INTEGER`——第 2 期计划 3 重建后可空，NULL 表示服务端自己运行的探测，读取一律 `COALESCE(device_id, 0)`——以及 `key`、`kind`、`severity`、`title`、`detail`、`fired_at`、`resolved_at`）。
  - 迁移执行器：`hub/store/migrations/` 下文件编号必须恰好为 `1..N`，每个文件在一个事务里执行。
- Produces（包 `store`）：

```go
// Report is a scheduled weekly or monthly report.
type Report struct {
	ID          int64
	Name        string
	Period      string // "weekly" | "monthly"
	SendWeekday int    // weekly: 1-7, Monday is 1
	SendDay     int    // monthly: 1-28
	SendMinute  int    // minute of the day, 0-1439
	TZ          string // IANA zone name
	ScopeType   string // "global" | "group" | "device"
	ScopeValue  string
	ChannelIDs  []int64 // empty: every enabled channel
	Locale      string  // "en" | "zh-CN"
	Enabled     bool
	LastSentAt  *int64 // Unix ms of the last scheduled send; nil if never
	CreatedAt   int64
}

const ReportHistoryKeep = 12 // generated reports kept per report

func (s *Store) CreateReport(ctx context.Context, r *Report) (int64, error) // LastSentAt is ignored (stored as NULL)
func (s *Store) UpdateReport(ctx context.Context, r *Report) error          // keeps last_sent_at and created_at; ErrNotFound
func (s *Store) DeleteReport(ctx context.Context, id int64) error           // also deletes its history; ErrNotFound
func (s *Store) GetReport(ctx context.Context, id int64) (*Report, error)   // ErrNotFound
func (s *Store) ListReports(ctx context.Context) ([]Report, error)          // ordered by id
func (s *Store) SetReportSent(ctx context.Context, id, atMS int64) error    // ErrNotFound

// ReportDoc is one generated report as stored in the settings table.
type ReportDoc struct {
	PeriodStart int64  // Unix ms, the start of the period the report covers
	JSON        string // the document exactly as it was saved
}
// SaveReportDoc stores (or replaces) the document of one period under the
// settings key "report:<id>:<period_start>" and deletes all but the
// ReportHistoryKeep documents with the largest period_start.
func (s *Store) SaveReportDoc(ctx context.Context, reportID, periodStart int64, doc string) error
// ListReportDocs returns the stored documents of a report, newest period first.
func (s *Store) ListReportDocs(ctx context.Context, reportID int64) ([]ReportDoc, error)

// AlertCount is the number of alerts of one severity fired on one device.
type AlertCount struct {
	DeviceID int64 // 0: alerts without a device (hub-run probes)
	Severity string
	N        int
}
// AlertCountsFired counts the alerts with fromMS <= fired_at < toMS, grouped
// by COALESCE(device_id, 0) and severity, ordered by device id and severity.
func (s *Store) AlertCountsFired(ctx context.Context, fromMS, toMS int64) ([]AlertCount, error)
```

- [ ] **Step 1: 写失败的测试**

写入 `hub/store/reports_test.go`：

```go
package store_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

func reportStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"),
		clock.NewFake(time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func reportExec(st *store.Store, query string, args ...any) error {
	return st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(query, args...)
		return err
	})
}

func TestReportsTableDefaultsAndChecks(t *testing.T) {
	st := reportStore(t)
	if err := reportExec(st, `INSERT INTO reports (name, period, scope_type, created_at) VALUES ('Weekly', 'weekly', 'global', 1)`); err != nil {
		t.Fatalf("minimal insert: %v", err)
	}
	var (
		weekday, day, minute, enabled int
		tz, scopeValue, channels, loc string
		lastSent                      sql.NullInt64
	)
	if err := st.Reader().QueryRow(`SELECT send_weekday, send_day, send_minute, tz, scope_value, channel_ids, locale, enabled, last_sent_at FROM reports`).
		Scan(&weekday, &day, &minute, &tz, &scopeValue, &channels, &loc, &enabled, &lastSent); err != nil {
		t.Fatal(err)
	}
	if weekday != 1 || day != 1 || minute != 540 || tz != "UTC" || scopeValue != "" || channels != "[]" || loc != "en" || enabled != 1 || lastSent.Valid {
		t.Fatalf("defaults: weekday=%d day=%d minute=%d tz=%q scope_value=%q channel_ids=%q locale=%q enabled=%d last_sent_at=%v",
			weekday, day, minute, tz, scopeValue, channels, loc, enabled, lastSent)
	}
	for _, q := range []string{
		`INSERT INTO reports (name, period, scope_type, created_at) VALUES ('x', 'daily', 'global', 1)`,
		`INSERT INTO reports (name, period, scope_type, created_at) VALUES ('x', 'weekly', 'everything', 1)`,
	} {
		if err := reportExec(st, q); err == nil {
			t.Errorf("accepted by the CHECK constraints: %s", q)
		}
	}
}

func TestReportCRUD(t *testing.T) {
	st := reportStore(t)
	ctx := context.Background()
	in := store.Report{
		Name: "Weekly ops", Period: "weekly", SendWeekday: 3, SendDay: 1, SendMinute: 510, TZ: "Asia/Shanghai",
		ScopeType: "group", ScopeValue: "prod", ChannelIDs: []int64{4, 2}, Locale: "zh-CN", Enabled: true, CreatedAt: 1000,
	}
	id, err := st.CreateReport(ctx, &in)
	if err != nil || id <= 0 {
		t.Fatalf("create: id=%d err=%v", id, err)
	}
	want := in
	want.ID = id
	got, err := st.GetReport(ctx, id)
	if err != nil || !reflect.DeepEqual(*got, want) {
		t.Fatalf("get = %+v (%v)\nwant %+v", got, err, want)
	}

	if err := st.SetReportSent(ctx, id, 5000); err != nil {
		t.Fatal(err)
	}
	// Update replaces the editable fields and keeps last_sent_at and created_at.
	upd := store.Report{
		ID: id, Name: "Monthly", Period: "monthly", SendWeekday: 1, SendDay: 28, SendMinute: 0, TZ: "UTC",
		ScopeType: "global", ScopeValue: "", ChannelIDs: nil, Locale: "en", Enabled: false, CreatedAt: 999_999,
	}
	if err := st.UpdateReport(ctx, &upd); err != nil {
		t.Fatal(err)
	}
	got, err = st.GetReport(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Monthly" || got.Period != "monthly" || got.SendDay != 28 || got.SendMinute != 0 || got.TZ != "UTC" ||
		got.ScopeType != "global" || len(got.ChannelIDs) != 0 || got.Locale != "en" || got.Enabled ||
		got.CreatedAt != 1000 || got.LastSentAt == nil || *got.LastSentAt != 5000 {
		t.Fatalf("after update: %+v", got)
	}

	second, err := st.CreateReport(ctx, &store.Report{Name: "B", Period: "weekly", SendWeekday: 1, SendDay: 1, SendMinute: 540,
		TZ: "UTC", ScopeType: "global", Locale: "en", Enabled: true, CreatedAt: 2000})
	if err != nil {
		t.Fatal(err)
	}
	list, err := st.ListReports(ctx)
	if err != nil || len(list) != 2 || list[0].ID != id || list[1].ID != second || list[1].LastSentAt != nil {
		t.Fatalf("list = %+v (%v)", list, err)
	}

	if err := st.DeleteReport(ctx, id); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"get":    func() error { _, err := st.GetReport(ctx, id); return err }(),
		"update": st.UpdateReport(ctx, &upd),
		"delete": st.DeleteReport(ctx, id),
		"sent":   st.SetReportSent(ctx, id, 1),
	} {
		if !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s of a deleted report: err = %v, want ErrNotFound", name, err)
		}
	}
}

func TestReportDocsKeepTwelveNewest(t *testing.T) {
	st := reportStore(t)
	ctx := context.Background()
	// Force the ids 5 and 50: "report:5:" must not match the keys of report 50.
	if err := reportExec(st, `INSERT INTO reports (id, name, period, scope_type, created_at) VALUES (5, 'five', 'weekly', 'global', 1), (50, 'fifty', 'weekly', 'global', 1)`); err != nil {
		t.Fatal(err)
	}

	// 14 periods saved out of order; 999 and 1000 check that the order is numeric, not lexical.
	starts := []int64{1000, 999, 3000, 2000, 5000, 4000, 7000, 6000, 9000, 8000, 11000, 10000, 13000, 12000}
	for _, ps := range starts {
		if err := st.SaveReportDoc(ctx, 5, ps, fmt.Sprintf(`{"period_start":%d}`, ps)); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SaveReportDoc(ctx, 50, 999, `{"other":true}`); err != nil {
		t.Fatal(err)
	}
	// Saving the same period again replaces the document.
	if err := st.SaveReportDoc(ctx, 5, 13000, `{"period_start":13000,"v":2}`); err != nil {
		t.Fatal(err)
	}

	docs, err := st.ListReportDocs(ctx, 5)
	if err != nil {
		t.Fatal(err)
	}
	var got []int64
	for _, d := range docs {
		got = append(got, d.PeriodStart)
	}
	want := []int64{13000, 12000, 11000, 10000, 9000, 8000, 7000, 6000, 5000, 4000, 3000, 2000}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("kept periods = %v\nwant %v", got, want)
	}
	if docs[0].JSON != `{"period_start":13000,"v":2}` {
		t.Fatalf("newest document = %s", docs[0].JSON)
	}
	if other, err := st.ListReportDocs(ctx, 50); err != nil || len(other) != 1 || other[0].JSON != `{"other":true}` {
		t.Fatalf("report 50 lost its document: %+v (%v)", other, err)
	}
	var keys int
	if err := st.Reader().QueryRow(`SELECT COUNT(*) FROM settings WHERE key LIKE 'report:%'`).Scan(&keys); err != nil || keys != 13 {
		t.Fatalf("%d report keys in settings, want 13 (12 + 1)", keys)
	}

	// Deleting a report removes its history and nothing else.
	if err := st.DeleteReport(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if err := st.Reader().QueryRow(`SELECT COUNT(*) FROM settings WHERE key LIKE 'report:%'`).Scan(&keys); err != nil || keys != 1 {
		t.Fatalf("%d report keys after deleting report 5, want 1", keys)
	}
}

func TestAlertCountsFired(t *testing.T) {
	st := reportStore(t)
	ctx := context.Background()
	a, err := st.CreateDevice(ctx, "web-1", "", "hash-a", "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := st.CreateDevice(ctx, "web-2", "", "hash-b", "")
	if err != nil {
		t.Fatal(err)
	}
	rows := []struct {
		dev   any // nil: an alert of a hub-run probe (device_id NULL)
		sev   string
		fired int64
	}{
		{a, "critical", 1000}, // from is inclusive
		{a, "critical", 1500},
		{a, "warning", 1999},
		{a, "warning", 2000}, // to is exclusive
		{a, "info", 999},
		{b, "info", 1200},
		{nil, "warning", 1700},
	}
	for i, r := range rows {
		if err := reportExec(st, `INSERT INTO alerts (device_id, key, kind, severity, title, detail, fired_at, resolved_at)
			VALUES (?, ?, 'metric', ?, 't', 'd', ?, ?)`, r.dev, fmt.Sprintf("k%d", i), r.sev, r.fired, r.fired+1); err != nil {
			t.Fatal(err)
		}
	}
	got, err := st.AlertCountsFired(ctx, 1000, 2000)
	want := []store.AlertCount{
		{DeviceID: 0, Severity: "warning", N: 1},
		{DeviceID: a, Severity: "critical", N: 2},
		{DeviceID: a, Severity: "warning", N: 1},
		{DeviceID: b, Severity: "info", N: 1},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("AlertCountsFired = %+v (%v)\nwant %+v", got, err, want)
	}
	if got, err := st.AlertCountsFired(ctx, 5000, 6000); err != nil || len(got) != 0 {
		t.Fatalf("empty range = %+v (%v)", got, err)
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/store/ -run 'TestReport|TestAlertCountsFired' -v`
Expected: 编译失败，`undefined: store.Report`。

- [ ] **Step 3: 写迁移 R**

先确认编号：`ls hub/store/migrations/ | tail -1`，N = 它的编号 + 1（必须 ≥ 6；是 5 说明第 4 期未合入，按 Task 0 Step 2 处理）。写入 `hub/store/migrations/000N_v0N.sql`（例如 `0006_v06.sql` 或 `0007_v07.sql`；内容与第 5 期规格第 5 节逐字一致）：

```sql
CREATE TABLE reports (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  period TEXT NOT NULL CHECK (period IN ('weekly','monthly')),
  send_weekday INTEGER NOT NULL DEFAULT 1,   -- weekly: 1-7, Monday is 1
  send_day INTEGER NOT NULL DEFAULT 1,       -- monthly: 1-28
  send_minute INTEGER NOT NULL DEFAULT 540,  -- minute of the day; 540 is 09:00
  tz TEXT NOT NULL DEFAULT 'UTC',
  scope_type TEXT NOT NULL CHECK (scope_type IN ('global','group','device')),
  scope_value TEXT NOT NULL DEFAULT '',
  channel_ids TEXT NOT NULL DEFAULT '[]',
  locale TEXT NOT NULL DEFAULT 'en',
  enabled INTEGER NOT NULL DEFAULT 1,
  last_sent_at INTEGER,
  created_at INTEGER NOT NULL
);
```

- [ ] **Step 4: 实现存储**

写入 `hub/store/reports.go`：

```go
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Report is a scheduled weekly or monthly report.
type Report struct {
	ID          int64
	Name        string
	Period      string // "weekly" | "monthly"
	SendWeekday int    // weekly: 1-7, Monday is 1
	SendDay     int    // monthly: 1-28
	SendMinute  int    // minute of the day, 0-1439
	TZ          string // IANA zone name
	ScopeType   string // "global" | "group" | "device"
	ScopeValue  string
	ChannelIDs  []int64 // empty: every enabled channel
	Locale      string  // "en" | "zh-CN"
	Enabled     bool
	LastSentAt  *int64 // Unix ms of the last scheduled send; nil if never
	CreatedAt   int64
}

// ReportHistoryKeep is how many generated reports are kept per report.
const ReportHistoryKeep = 12

const reportCols = `id, name, period, send_weekday, send_day, send_minute, tz, scope_type, scope_value,
	channel_ids, locale, enabled, last_sent_at, created_at`

func reportChannelIDs(ids []int64) string {
	if len(ids) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(ids)
	return string(b)
}

func reportFlag(b bool) int {
	if b {
		return 1
	}
	return 0
}

func scanReport(row interface{ Scan(dest ...any) error }) (Report, error) {
	var (
		r        Report
		channels string
		enabled  int
		lastSent sql.NullInt64
	)
	if err := row.Scan(&r.ID, &r.Name, &r.Period, &r.SendWeekday, &r.SendDay, &r.SendMinute, &r.TZ, &r.ScopeType,
		&r.ScopeValue, &channels, &r.Locale, &enabled, &lastSent, &r.CreatedAt); err != nil {
		return r, err
	}
	if err := json.Unmarshal([]byte(channels), &r.ChannelIDs); err != nil {
		return r, fmt.Errorf("report %d: channel_ids: %w", r.ID, err)
	}
	if len(r.ChannelIDs) == 0 {
		r.ChannelIDs = nil
	}
	r.Enabled = enabled != 0
	if lastSent.Valid {
		v := lastSent.Int64
		r.LastSentAt = &v
	}
	return r, nil
}

// CreateReport inserts a report and returns its id. LastSentAt is ignored.
func (s *Store) CreateReport(ctx context.Context, r *Report) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO reports (name, period, send_weekday, send_day, send_minute, tz,
			scope_type, scope_value, channel_ids, locale, enabled, created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
			r.Name, r.Period, r.SendWeekday, r.SendDay, r.SendMinute, r.TZ, r.ScopeType, r.ScopeValue,
			reportChannelIDs(r.ChannelIDs), r.Locale, reportFlag(r.Enabled), r.CreatedAt)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// UpdateReport replaces the editable fields of a report; last_sent_at and
// created_at are kept.
func (s *Store) UpdateReport(ctx context.Context, r *Report) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE reports SET name=?, period=?, send_weekday=?, send_day=?, send_minute=?,
			tz=?, scope_type=?, scope_value=?, channel_ids=?, locale=?, enabled=? WHERE id=?`,
			r.Name, r.Period, r.SendWeekday, r.SendDay, r.SendMinute, r.TZ, r.ScopeType, r.ScopeValue,
			reportChannelIDs(r.ChannelIDs), r.Locale, reportFlag(r.Enabled), r.ID)
		return reportAffected(res, err)
	})
}

// DeleteReport deletes a report together with its stored history.
func (s *Store) DeleteReport(ctx context.Context, id int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM reports WHERE id=?`, id)
		if err := reportAffected(res, err); err != nil {
			return err
		}
		lo, hi := reportDocRange(id)
		_, err = tx.ExecContext(ctx, `DELETE FROM settings WHERE key >= ? AND key < ?`, lo, hi)
		return err
	})
}

func (s *Store) GetReport(ctx context.Context, id int64) (*Report, error) {
	r, err := scanReport(s.Reader().QueryRowContext(ctx, `SELECT `+reportCols+` FROM reports WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// ListReports returns every report ordered by id.
func (s *Store) ListReports(ctx context.Context) ([]Report, error) {
	rows, err := s.Reader().QueryContext(ctx, `SELECT `+reportCols+` FROM reports ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Report
	for rows.Next() {
		r, err := scanReport(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SetReportSent records the time of the last scheduled send.
func (s *Store) SetReportSent(ctx context.Context, id, atMS int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE reports SET last_sent_at=? WHERE id=?`, atMS, id)
		return reportAffected(res, err)
	})
}

func reportAffected(res sql.Result, err error) error {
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
}

// ReportDoc is one generated report as stored in the settings table.
type ReportDoc struct {
	PeriodStart int64  // Unix ms, the start of the period the report covers
	JSON        string // the document exactly as it was saved
}

// reportDocRange returns the half-open key range holding the documents of one
// report: every key that starts with "report:<id>:". ';' is the byte after ':'.
func reportDocRange(id int64) (lo, hi string) {
	p := "report:" + strconv.FormatInt(id, 10)
	return p + ":", p + ";"
}

type reportQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// reportDocs returns the stored documents of a report, newest period first.
// The order is numeric: the key suffix is parsed, not compared as text.
func reportDocs(ctx context.Context, q reportQuerier, id int64) ([]ReportDoc, error) {
	lo, hi := reportDocRange(id)
	rows, err := q.QueryContext(ctx, `SELECT key, value FROM settings WHERE key >= ? AND key < ?`, lo, hi)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ReportDoc
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, err
		}
		ps, err := strconv.ParseInt(strings.TrimPrefix(key, lo), 10, 64)
		if err != nil {
			continue // not a key written by SaveReportDoc
		}
		out = append(out, ReportDoc{PeriodStart: ps, JSON: value})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PeriodStart > out[j].PeriodStart })
	return out, nil
}

// SaveReportDoc stores (or replaces) the document of one period under the
// settings key "report:<id>:<period_start>" and deletes all but the
// ReportHistoryKeep documents with the largest period_start.
func (s *Store) SaveReportDoc(ctx context.Context, reportID, periodStart int64, doc string) error {
	lo, _ := reportDocRange(reportID)
	return s.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, lo+strconv.FormatInt(periodStart, 10), doc); err != nil {
			return err
		}
		docs, err := reportDocs(ctx, tx, reportID)
		if err != nil {
			return err
		}
		for i := ReportHistoryKeep; i < len(docs); i++ {
			if _, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`,
				lo+strconv.FormatInt(docs[i].PeriodStart, 10)); err != nil {
				return err
			}
		}
		return nil
	})
}

// ListReportDocs returns the stored documents of a report, newest period first.
func (s *Store) ListReportDocs(ctx context.Context, reportID int64) ([]ReportDoc, error) {
	return reportDocs(ctx, s.Reader(), reportID)
}

// AlertCount is the number of alerts of one severity fired on one device.
type AlertCount struct {
	DeviceID int64 // 0: alerts without a device (hub-run probes)
	Severity string
	N        int
}

// AlertCountsFired counts the alerts with fromMS <= fired_at < toMS, grouped
// by COALESCE(device_id, 0) and severity, ordered by device id and severity.
func (s *Store) AlertCountsFired(ctx context.Context, fromMS, toMS int64) ([]AlertCount, error) {
	rows, err := s.Reader().QueryContext(ctx, `SELECT COALESCE(device_id, 0) AS dev, severity, COUNT(*) FROM alerts
		WHERE fired_at >= ? AND fired_at < ? GROUP BY dev, severity ORDER BY dev, severity`, fromMS, toMS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AlertCount
	for rows.Next() {
		var c AlertCount
		if err := rows.Scan(&c.DeviceID, &c.Severity, &c.N); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
```

- [ ] **Step 5: 运行，确认通过**

Run: `go test -tags nowebui ./hub/store/ -run 'TestReport|TestAlertCountsFired' -v`
Expected: `TestReportsTableDefaultsAndChecks`、`TestReportCRUD`、`TestReportDocsKeepTwelveNewest`、`TestAlertCountsFired` 全部 PASS。

Run: `go test -tags nowebui ./hub/store/`
Expected: `ok`。若既有的「迁移后 `user_version` 等于某个数」之类的断言因为多了一个迁移而失败，把期望值加 1。

- [ ] **Step 6: 提交**

```bash
git add hub/store/migrations hub/store/reports.go hub/store/reports_test.go
git commit -m "feat(store): add reports table, report history and alert counts"
```

---

### Task 8: 调度计算（时区、夏令时、报告周期）

**Files:**
- Create: `hub/report/schedule.go`
- Test: `hub/report/schedule_test.go`

**Interfaces:**
- Consumes: 标准库 `time`、`time/tzdata`（把 IANA 时区数据编进二进制；`ovp-hub` 以静态二进制运行在可能没有 `/usr/share/zoneinfo` 的精简容器里，所以必须内嵌。体积增加约 450 KB）。Task 7 的 `store.Report`（字段 `Period`、`SendWeekday`、`SendDay`、`SendMinute`、`TZ`）。
- Produces（包 `report`，路径 `github.com/tsix2019/omniviewplus/hub/report`）：

```go
// Schedule says when a report is due.
type Schedule struct {
	Period  string         // "weekly" | "monthly"
	Weekday int            // weekly: 1-7, Monday is 1
	Day     int            // monthly: 1-28
	Minute  int            // minute of the local day, 0-1439
	Loc     *time.Location
}
// ScheduleOf builds the schedule of a stored report; it fails if the time zone is unknown.
func ScheduleOf(r *store.Report) (Schedule, error)
// LastDue returns the latest scheduled send time that is not after now.
func (s Schedule) LastDue(now time.Time) time.Time

// Period is the time range a report covers: [Start, End). PrevStart is the
// start of the period right before it, which ends at Start.
type Period struct{ Start, End, PrevStart time.Time }
// PeriodBefore returns the last complete calendar week (Monday to Monday) or
// calendar month in the schedule's zone that ended at or before at.
func (s Schedule) PeriodBefore(at time.Time) Period
```

规则见 D 部分开头的定义 1–3。测试里的期望值都用独立工具（Python `zoneinfo`）核对过；所有时区规则取 2027 年的现行规则：纽约 3 月 14 日 02:00 拨快、11 月 7 日 02:00 回拨；柏林 3 月 28 日 02:00 拨快、10 月 31 日 03:00 回拨；豪勋爵岛（`Australia/Lord_Howe`）10 月 3 日 02:00 拨快 **30 分钟**；上海、加尔各答（UTC+5:30）无夏令时。

- [ ] **Step 1: 写失败的测试**

写入 `hub/report/schedule_test.go`：

```go
package report

import (
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

func mustLoc(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("load %s: %v (time/tzdata must be linked in)", name, err)
	}
	return loc
}

func TestLastDue(t *testing.T) {
	cases := []struct {
		name string
		s    Schedule
		tz   string
		now  int64 // Unix ms
		want int64
	}{
		// Shanghai, Mondays 09:00. 2027-03-01 is a Monday; 09:00 CST is 01:00 UTC.
		{"one minute early: last week's slot", Schedule{Period: "weekly", Weekday: 1, Minute: 540}, "Asia/Shanghai", 1803862800000 - 60_000, 1803258000000},
		{"exactly on time", Schedule{Period: "weekly", Weekday: 1, Minute: 540}, "Asia/Shanghai", 1803862800000, 1803862800000},
		{"three days later", Schedule{Period: "weekly", Weekday: 1, Minute: 540}, "Asia/Shanghai", 1803862800000 + 3*86_400_000, 1803862800000},

		// New York, Sundays 02:30. On 2027-03-14 the clocks jump from 02:00 to
		// 03:00: 02:30 does not exist and the slot moves to 03:30 EDT (07:30 UTC).
		{"spring gap: one second before the shifted slot", Schedule{Period: "weekly", Weekday: 7, Minute: 150}, "America/New_York", 1805009399000, 1804404600000},
		{"spring gap: at the shifted slot", Schedule{Period: "weekly", Weekday: 7, Minute: 150}, "America/New_York", 1805009400000, 1805009400000},

		// New York, Sundays 01:30. On 2027-11-07 01:30 happens twice; the first
		// one (EDT, 05:30 UTC) is the slot, and the second one does not produce another.
		{"autumn overlap: before the first 01:30", Schedule{Period: "weekly", Weekday: 7, Minute: 90}, "America/New_York", 1825565400000 - 1000, 1824960600000},
		{"autumn overlap: first 01:30", Schedule{Period: "weekly", Weekday: 7, Minute: 90}, "America/New_York", 1825565400000, 1825565400000},
		{"autumn overlap: second 01:30", Schedule{Period: "weekly", Weekday: 7, Minute: 90}, "America/New_York", 1825569000000, 1825565400000},

		// Berlin, Sundays 02:30: gap on 2027-03-28, overlap on 2027-10-31.
		{"Berlin gap", Schedule{Period: "weekly", Weekday: 7, Minute: 150}, "Europe/Berlin", 1806197400000, 1806197400000},
		{"Berlin overlap: second 02:30", Schedule{Period: "weekly", Weekday: 7, Minute: 150}, "Europe/Berlin", 1824946200000, 1824942600000},

		// Lord Howe Island moves its clocks by 30 minutes: 02:05 on 2027-10-03
		// does not exist and becomes 02:35 (+11:00).
		{"half-hour gap", Schedule{Period: "weekly", Weekday: 7, Minute: 125}, "Australia/Lord_Howe", 1822491300000, 1822491300000},
		{"half-hour gap: one second earlier", Schedule{Period: "weekly", Weekday: 7, Minute: 125}, "Australia/Lord_Howe", 1822491300000 - 1000, 1821886500000},

		// Monthly, New York.
		{"monthly: on the 1st", Schedule{Period: "monthly", Day: 1, Minute: 540}, "America/New_York", 1825074000000, 1825074000000},
		{"monthly: the 28th of February", Schedule{Period: "monthly", Day: 28, Minute: 540}, "America/New_York", 1803823200000, 1803823200000},
		{"monthly: one second before the 28th", Schedule{Period: "monthly", Day: 28, Minute: 540}, "America/New_York", 1803823200000 - 1000, 1801144800000},

		// UTC, Mondays 09:00, asked on Monday 2026-09-21 14:13:20 UTC.
		{"UTC", Schedule{Period: "weekly", Weekday: 1, Minute: 540}, "UTC", 1790000000000, 1789981200000},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.s.Loc = mustLoc(t, c.tz)
			got := c.s.LastDue(time.UnixMilli(c.now)).UnixMilli()
			if got != c.want {
				t.Fatalf("LastDue = %d (%s), want %d (%s)", got, time.UnixMilli(got).In(c.s.Loc),
					c.want, time.UnixMilli(c.want).In(c.s.Loc))
			}
		})
	}
}

func TestPeriodBefore(t *testing.T) {
	cases := []struct {
		name                 string
		period, tz           string
		at                   int64
		start, end, prevFrom int64
	}{
		// Sent Monday 2027-03-01 09:00 CST: covers Mon 02-22 00:00 to Mon 03-01 00:00 CST.
		{"weekly Shanghai", "weekly", "Asia/Shanghai", 1803862800000, 1803225600000, 1803830400000, 1802620800000},
		// A report sent on a Wednesday covers the same calendar week.
		{"weekly Shanghai, sent mid-week", "weekly", "Asia/Shanghai", 1803862800000 + 2*86_400_000, 1803225600000, 1803830400000, 1802620800000},
		// Sent Monday 2027-03-15 09:00 EDT: the week of 03-08 contains the
		// spring-forward night and is 167 hours long.
		{"weekly New York across the spring change", "weekly", "America/New_York", 1805115600000, 1804482000000, 1805083200000, 1803877200000},
		// Half-hour zone: periods start at 18:30 UTC.
		{"weekly Kolkata", "weekly", "Asia/Kolkata", 1803871800000, 1803234600000, 1803839400000, 1802629800000},
		// Sent 2027-11-01 09:00 EDT: covers October, measured in local midnights.
		{"monthly New York", "monthly", "America/New_York", 1825074000000, 1822363200000, 1825041600000, 1819771200000},
		// Sent 2027-02-28: still covers January, not February.
		{"monthly New York, sent on the 28th", "monthly", "America/New_York", 1803823200000, 1798779600000, 1801458000000, 1796101200000},
		// The harness clock of the route tests: Monday 2026-09-21 14:13:20 UTC.
		{"weekly UTC", "weekly", "UTC", 1790000000000, 1789344000000, 1789948800000, 1788739200000},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := Schedule{Period: c.period, Weekday: 1, Day: 1, Minute: 540, Loc: mustLoc(t, c.tz)}
			p := s.PeriodBefore(time.UnixMilli(c.at))
			if p.Start.UnixMilli() != c.start || p.End.UnixMilli() != c.end || p.PrevStart.UnixMilli() != c.prevFrom {
				t.Fatalf("period = [%d, %d) prev %d\n   want [%d, %d) prev %d",
					p.Start.UnixMilli(), p.End.UnixMilli(), p.PrevStart.UnixMilli(), c.start, c.end, c.prevFrom)
			}
		})
	}
	// The week with the spring change really is one hour short.
	s := Schedule{Period: "weekly", Weekday: 1, Minute: 540, Loc: mustLoc(t, "America/New_York")}
	if p := s.PeriodBefore(time.UnixMilli(1805115600000)); p.End.Sub(p.Start) != 167*time.Hour {
		t.Fatalf("week length = %s, want 167h", p.End.Sub(p.Start))
	}
	// November in New York has the autumn change: 30 days and one hour.
	s = Schedule{Period: "monthly", Day: 1, Minute: 540, Loc: mustLoc(t, "America/New_York")}
	if p := s.PeriodBefore(time.UnixMilli(1827637200000)); p.Start.UnixMilli() != 1825041600000 || p.End.Sub(p.Start) != 30*24*time.Hour+time.Hour {
		t.Fatalf("November = [%d, +%s)", p.Start.UnixMilli(), p.End.Sub(p.Start))
	}
}

func TestScheduleOf(t *testing.T) {
	s, err := ScheduleOf(&store.Report{Period: "weekly", SendWeekday: 3, SendDay: 9, SendMinute: 61, TZ: "Asia/Shanghai"})
	if err != nil || s.Period != "weekly" || s.Weekday != 3 || s.Day != 9 || s.Minute != 61 || s.Loc.String() != "Asia/Shanghai" {
		t.Fatalf("ScheduleOf = %+v (%v)", s, err)
	}
	for _, tz := range []string{"Mars/Olympus_Mons", "", "Local"} {
		if _, err := ScheduleOf(&store.Report{Period: "weekly", SendWeekday: 1, TZ: tz}); err == nil {
			t.Errorf("time zone %q was accepted", tz)
		}
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/report/ -run 'TestLastDue|TestPeriodBefore|TestScheduleOf' -v`
Expected: 编译失败，`undefined: Schedule`。

- [ ] **Step 3: 实现**

写入 `hub/report/schedule.go`：

```go
// Package report builds, renders, schedules and serves the periodic reports
// (phase 5 spec, section 5).
package report

import (
	"fmt"
	"time"
	_ "time/tzdata" // the hub runs as a static binary, often without /usr/share/zoneinfo

	"github.com/tsix2019/omniviewplus/hub/store"
)

// localInstant converts "minute minuteOfDay of the local day y-m-d in loc" to
// an instant. A local time that occurs twice (clocks set back) resolves to
// the earlier occurrence; a local time that does not exist (clocks set
// forward) is moved forward by the length of the gap. d may be out of range;
// it is normalised like time.Date does.
func localInstant(y int, m time.Month, d, minuteOfDay int, loc *time.Location) time.Time {
	// The wall-clock reading, written down as if it were UTC.
	wall := time.Date(y, m, d, 0, minuteOfDay, 0, 0, time.UTC)
	// The zone offsets in effect one day before and one day after it.
	_, before := wall.Add(-24 * time.Hour).In(loc).Zone()
	_, after := wall.Add(24 * time.Hour).In(loc).Zone()
	a := wall.Add(-time.Duration(before) * time.Second)
	if before == after {
		return a
	}
	b := wall.Add(-time.Duration(after) * time.Second)
	aOK, bOK := readsAs(a, loc, wall), readsAs(b, loc, wall)
	switch {
	case aOK && bOK: // the local time occurs twice
		if b.Before(a) {
			return b
		}
		return a
	case bOK:
		return b
	default:
		// Either only a is valid, or neither is: the local time falls into a
		// gap, and the old offset moves it forward by the length of the gap.
		return a
	}
}

// readsAs reports whether t, shown on a clock in loc, reads the same as wall.
func readsAs(t time.Time, loc *time.Location, wall time.Time) bool {
	l := t.In(loc)
	return l.Year() == wall.Year() && l.YearDay() == wall.YearDay() && l.Hour() == wall.Hour() && l.Minute() == wall.Minute()
}

// isoWeekday returns 1 for Monday through 7 for Sunday.
func isoWeekday(t time.Time) int {
	return (int(t.Weekday())+6)%7 + 1
}

// Schedule says when a report is due.
type Schedule struct {
	Period  string // "weekly" | "monthly"
	Weekday int    // weekly: 1-7, Monday is 1
	Day     int    // monthly: 1-28
	Minute  int    // minute of the local day, 0-1439
	Loc     *time.Location
}

// ScheduleOf builds the schedule of a stored report; it fails if the time
// zone is unknown. "" and "Local" are rejected: they would silently mean
// UTC or the server's zone.
func ScheduleOf(r *store.Report) (Schedule, error) {
	if r.TZ == "" || r.TZ == "Local" {
		return Schedule{}, fmt.Errorf("report %d: time zone %q is not an IANA zone name", r.ID, r.TZ)
	}
	loc, err := time.LoadLocation(r.TZ)
	if err != nil {
		return Schedule{}, fmt.Errorf("report %d: %w", r.ID, err)
	}
	return Schedule{Period: r.Period, Weekday: r.SendWeekday, Day: r.SendDay, Minute: r.SendMinute, Loc: loc}, nil
}

// onDay reports whether the schedule has a slot on the calendar day of day.
func (s Schedule) onDay(day time.Time) bool {
	if s.Period == "monthly" {
		return day.Day() == s.Day
	}
	return isoWeekday(day) == s.Weekday
}

// LastDue returns the latest scheduled send time that is not after now. It
// returns the zero time if the schedule never matches (invalid weekday or day).
func (s Schedule) LastDue(now time.Time) time.Time {
	y, m, d := now.In(s.Loc).Date()
	// A month has at most 31 days, so 35 local days back always contain a slot.
	for i := 0; i <= 35; i++ {
		day := time.Date(y, m, d-i, 0, 0, 0, 0, time.UTC) // a calendar date, not an instant
		if !s.onDay(day) {
			continue
		}
		if t := localInstant(day.Year(), day.Month(), day.Day(), s.Minute, s.Loc); !t.After(now) {
			return t
		}
	}
	return time.Time{}
}

// Period is the time range a report covers: [Start, End). PrevStart is the
// start of the period right before it, which ends at Start.
type Period struct{ Start, End, PrevStart time.Time }

// periodStart returns the local midnight that starts the calendar week
// (Monday) or calendar month containing t.
func (s Schedule) periodStart(t time.Time) time.Time {
	l := t.In(s.Loc)
	y, m, d := l.Date()
	if s.Period == "monthly" {
		return localInstant(y, m, 1, 0, s.Loc)
	}
	return localInstant(y, m, d-(isoWeekday(l)-1), 0, s.Loc)
}

// PeriodBefore returns the last complete calendar week (Monday to Monday) or
// calendar month in the schedule's zone that ended at or before at.
func (s Schedule) PeriodBefore(at time.Time) Period {
	end := s.periodStart(at)
	start := s.periodStart(end.Add(-time.Second))
	return Period{Start: start, End: end, PrevStart: s.periodStart(start.Add(-time.Second))}
}
```

- [ ] **Step 4: 运行，确认通过**

Run: `go test -tags nowebui ./hub/report/ -run 'TestLastDue|TestPeriodBefore|TestScheduleOf' -v`
Expected: `TestLastDue`（16 个子测试）、`TestPeriodBefore`（7 个子测试）、`TestScheduleOf` 全部 PASS。

再确认时区数据确实编进了二进制（Linux 上系统自带 zoneinfo，测试通过并不能说明这一点）：

Run: `go list -tags nowebui -deps ./hub/cmd/ovp-hub | grep -c '^time/tzdata$'`
Expected: 本任务结束时输出 `0` 或 `1` 都可能（`hub/report` 要到 Task 13 才被 `ovp-hub` 引用）；改查 `go list -tags nowebui -deps ./hub/report | grep -c '^time/tzdata$'`，期望 `1`。Task 13 装配之后第一条命令也应输出 `1`。

- [ ] **Step 5: 提交**

```bash
git add hub/report/schedule.go hub/report/schedule_test.go
git commit -m "feat(report): compute report schedules and periods across DST changes"
```

---

### Task 9: 报告模型与统计（`Build`）

**Files:**
- Create: `hub/statuspage/uptime_export.go`
- Create: `hub/report/model.go`
- Create: `hub/report/build.go`
- Test: `hub/report/fixture_test.go`（测试夹具，Task 10、12、13 复用）、`hub/report/build_test.go`

**Interfaces:**
- Consumes:
  - Task 7：`store.Report`、`(*store.Store).AlertCountsFired(ctx, fromMS, toMS int64) ([]store.AlertCount, error)`（`AlertCount{DeviceID int64; Severity string; N int}`，`DeviceID == 0` 表示服务端自己运行的探测）。
  - Task 8：`Schedule`、`Period{Start, End, PrevStart time.Time}`、`(Schedule).PeriodBefore(at time.Time) Period`。
  - 第 1 期存储：`(*store.Store).ListDevices(ctx) ([]store.Device, error)`（`Device{ID, Name, Group, LastSeen, CreatedAt}`）、`(*store.Store).QueryRange(ctx, deviceIDs []int64, metrics []string, label *string, fromMS, toMS int64) ([]store.SeriesData, error)`（`label == nil` 表示所有标签；跨度大于 48 小时读 `samples_1h`；聚合表取 `ts >= fromMS − fromMS % 3600000 AND ts <= toMS`——**`toMS` 是闭区间**）、`(*store.Store).CreateDevice(ctx, name, group, tokenHash, fingerprint string) (int64, error)`、`(*store.Store).Write`。
  - 第 2 期：`(*store.Store).OfflineIntervals(ctx, deviceID, fromMS, toMS int64) ([]store.DownInterval, error)`（`key = 'offline:dev:<id>'` 的告警，与窗口相交的，按开始排序，不裁剪）；`(*store.Store).ListExpiryProbes(ctx) ([]store.ExpiryProbe, error)`（`ExpiryProbe{ID, DeviceID int64; Name, Kind string; DaysLeft float64}`，只含启用的、有 `last_value` 的 `tls`/`domain` 探测）；`(*store.Store).ListTrafficPlans(ctx) ([]store.TrafficPlan, error)`、`(*store.Store).ListTrafficUsage(ctx, deviceID, before int64, limit int) ([]store.TrafficUsage, error)`（新周期在前；`before <= 0` 不设上界）；`traffic.Used(direction string, u *store.TrafficUsage) int64`；`attention.DaysUntilFull(points []store.Point, nowMS int64) (days float64, ok bool)`（少于 48 点或不增长时 `ok == false`）；`hub/statuspage` 包内的 `deviceUptime(down []store.DownInterval, createdAt, fromMS, toMS int64) *float64`（公开状态页的可用率算法：窗口起点不早于 `createdAt`，结果保留两位小数，设备当时不存在时为 nil）。
  - 表结构（只在夹具里直接写）：`series(id, device_id, metric, label, last_ts)`、`samples_1h(series_id, ts, avg, max, n)`、`alerts(device_id 可空, "key", kind, severity, title, detail, fired_at, resolved_at)`、`probes(id, device_id 可空, name, kind, target, created_at, runner, last_value)`（`CHECK ((runner = 'agent') = (device_id IS NOT NULL))`）、`traffic_plans(device_id, cycle_kind, anchor_at, quota_bytes, direction, updated_at, …)`、`traffic_usage(device_id, cycle_start, rx, tx, …)`。
- Produces:
  - 包 `statuspage`：`func DeviceUptime(down []store.DownInterval, createdAt, fromMS, toMS int64) *float64`（转调 `deviceUptime`）。
  - 包 `report`：`const DocVersion = 1`；类型 `Doc`、`AvailabilityRow`、`AlertSummary`、`AlertDeviceRow`、`Stat`、`ResourceRow`、`ForecastRow`、`ExpiryRow`、`TrafficRow`（字段与 JSON 名见 Step 4，JSON 即历史存储格式与接口响应）；`func Build(ctx context.Context, st *store.Store, r *store.Report, p Period, now time.Time) (*Doc, error)`。
  - 测试辅助（包 `report`，`fixture_test.go`）：`const hourMS`、`type fixture struct{ web, db, edge int64; start, end, prev int64; now time.Time }`、`func openStore(t) *store.Store`、`func fxExec(t, st, query, args...) int64`、`func seedFixture(t, st) fixture`；（`build_test.go`）`func f64(v float64) *float64`、`func wantGlobal(f fixture) *Doc`、`func weeklyUTC() Schedule`、`func showDoc(d *Doc) string`。

**统计口径**（D 部分定义 5 的细化；接口一致性测试（Task 13）按同样的口径从接口数据独立重算）：

1. **范围。** `global`：全部设备，另含服务端自己运行的探测与它们的告警（`device_id` 为 NULL / 0）；`group`：`Device.Group == scope_value`；`device`：`id` 的十进制串等于 `scope_value`。设备按名称、再按 id 排序。
2. **可用率排名。** 每台设备 `statuspage.DeviceUptime(OfflineIntervals(id, start, end), CreatedAt, start, end)`；结果为 nil（周期内设备不存在）的不列出；按百分比升序（最差在前），相同时保持名称顺序。
3. **告警次数。** `AlertCountsFired(start, end)` 中属于范围的行；`critical`、`warning`、`info` 分别相加，`total` 是三者之和。「按设备前 5」只含真实设备（不含 0），按 `total` 降序、`critical` 降序、名称升序、id 升序取前 5。
4. **CPU、内存、磁盘。** 当前周期用 `QueryRange(ids, [cpu.usage, mem.usage, disk.usage], nil, start, end − 1)`，上一周期用 `QueryRange(…, prevStart, start − 1)`（减 1 是因为 `toMS` 闭区间，与 `GET /api/v1/devices/{id}/metrics?from=start&to=end−1` 完全相同）。一条序列的平均值 = 各点 `Avg` 按时间顺序求和除以点数（不按样本数加权），峰值 = 各点 `Max` 的最大值。`cpu.usage`、`mem.usage` 只取空标签序列；磁盘取该设备**所有挂载点中最大的平均值**与**所有挂载点中最大的峰值**（「最满的挂载点」）。变化 = 当前值 − 上一周期值（百分点），用未舍入的值相减。平均、峰值、变化都按 `math.Round(v·100)/100` 保留两位；没有数据为 null。当前周期没有任何数据的设备不列出。
5. **磁盘将满预测。** `QueryRange(ids, [disk.usage], nil, end − 7 天, end)`，对每条序列 `attention.DaysUntilFull(points, end)`；`ok` 且天数 ≤ 14 的列出（与「需要关注」的窗口和期限相同，但以**周期结束**而不是当前时刻为准），天数保留一位，按天数升序。
6. **即将到期。** `ListExpiryProbes` 中 `DaysLeft < 30` 且属于范围的（服务端探测只在 `global` 中），天数保留一位（可为负，表示已过期），按天数升序。取的是**最近一次检查**的值。
7. **流量。** 有套餐（`traffic_plans`）且属于范围的设备，取最新一个周期（`ListTrafficUsage(id, 0, 1)`）的 `traffic.Used(plan.Direction, …)`；有额度时占比 = 已用 ÷ 额度 × 100 保留两位。取的是**当前计费周期**，与报告周期无关（账本只按计费周期记账）。

**手算例**（夹具 `seedFixture` 写入这些数据，`TestBuildHandWorkedExample` 断言下面每个数）。时区 UTC，周报，当前周期 `[2027-02-22 00:00, 2027-03-01 00:00)`，即 `start = 1803254400000`、`end = 1803859200000`，上一周期从 `prev = 1802649600000` 开始；生成时刻 2027-03-01 09:00 UTC。设备 `web-1`、`db-1`（分组 `prod`，2027-02-01 创建）与 `edge-1`（分组 `edge`，`end` 之后 1 小时才创建）。`h` 为 1 小时。

| 项目 | 数据 | 结果 |
|---|---|---|
| web-1 可用率 | 离线告警 `start+24h` 到 `start+30h`（6 小时） | `(604800000 − 21600000) / 604800000 = 96.428571…%` → **96.43** |
| db-1 可用率 | 无离线 | **100** |
| edge-1 可用率 | 周期内不存在 | 不列出 |
| web-1 CPU | 本期 `avg` 10、20、30、40，`max` 15、35、50、45；上期 `avg` 20、20，`max` 30、25 | 平均 `100/4 = 25`，峰值 50；上期 20、30 → 变化 **+5**、**+20** |
| web-1 内存 | 本期 `avg` 33.3、33.4、33.4，`max` 34、35、36.004；上期无 | 平均 `100.1/3 = 33.3666…` → **33.37**，峰值 36.004 → **36**，变化 null |
| web-1 磁盘 | `/`：本期 `avg` 50、60，`max` 55、70；上期 50/52。`/data`：本期 80、82 / 81、90；上期 79/80 | 各挂载点平均 55、81，取 **81**；峰值 70、90，取 **90**；上期 max(50, 79) = 79、max(52, 80) = 80 → 变化 **+2**、**+10** |
| db-1 磁盘 | `/var` 在 `end − k·h`（k = 72…1）处 `avg = max = 90 − k/24` | 平均 `90 − 36.5/24 = 88.479…` → **88.48**；峰值 `90 − 1/24 = 89.958…` → **89.96**；CPU、内存为 null |
| 磁盘预测 | 同上：每天涨 1 个百分点，`end` 时刻为 90 | `(100 − 90) / 1 =` **10** 天（≤ 14，列出）；web-1 每个挂载点只有 2 点（< 48），不预测 |
| 告警 | web-1：离线 critical 1 + warning 2（另有 1 条 warning 在上一周期）；db-1：info 1；服务端探测：warning 1 | 合计 **5**（critical 1、warning 3、info 1）；前 5：web-1（3：1/2/0）、db-1（1：0/0/1） |
| 到期 | db cert（tls，12.34 天）、example.org（domain，45 天）、example.com（服务端，domain，3 天）、edge cert（tls，5 天） | 按天数：example.com **3**、edge cert **5**、db cert **12.3**；example.org 超过 30 天不列出 |
| 流量 | db-1 额度 1 TiB、方向 both；最新周期（`cycle_start = end`）rx 300 GiB、tx 100 GiB；更早一个周期 rx = tx = 1 | 已用 400 GiB = **429496729600** 字节，占比 `400/1024 = 39.0625%` → **39.06** |

范围为分组 `prod` 时：设备 2 台；服务端探测的 warning 和它的 example.com、edge-1 的 edge cert 都不在内 → 告警合计 4（warning 2），到期只剩 db cert。

本任务的代码与上表的数值已在一个替身存储上实际运行核对过（Go 1.24，见文末「规格澄清」最后一条）。

- [ ] **Step 1: 写测试夹具**

写入 `hub/report/fixture_test.go`：

```go
package report

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

const hourMS = int64(3_600_000)

// fixture describes the data written by seedFixture (the hand-worked example
// of Task 9).
type fixture struct {
	web, db, edge    int64     // web-1 and db-1 (group "prod"), edge-1 (group "edge")
	start, end, prev int64     // the week [start, end) = 2027-02-22..28 UTC, and [prev, start) the week before
	now              time.Time // Monday 2027-03-01 09:00 UTC
}

// openStore opens an empty store whose clock reads 2027-02-01 00:00 UTC.
func openStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"),
		clock.NewFake(time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

// fxExec runs one statement through the single writer and returns the last insert id.
func fxExec(t *testing.T, st *store.Store, query string, args ...any) int64 {
	t.Helper()
	var id int64
	err := st.Write(context.Background(), func(tx *sql.Tx) error {
		res, err := tx.Exec(query, args...)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return id
}

type fxPoint struct {
	ts       int64
	avg, max float64
}

// seedFixture writes the data of the hand-worked example into st, which must
// not contain devices yet (an empty store or a fresh hubtest environment).
func seedFixture(t *testing.T, st *store.Store) fixture {
	t.Helper()
	ctx := context.Background()
	end := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	f := fixture{end: end, start: end - 7*24*hourMS, prev: end - 14*24*hourMS, now: time.UnixMilli(end + 9*hourMS)}
	start, prev, h := f.start, f.prev, hourMS

	device := func(name, group string) int64 {
		id, err := st.CreateDevice(ctx, name, group, "hash-"+name, "")
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	f.web, f.db, f.edge = device("web-1", "prod"), device("db-1", "prod"), device("edge-1", "edge")
	fxExec(t, st, `UPDATE devices SET created_at = ? WHERE id IN (?, ?)`, end-28*24*h, f.web, f.db)
	fxExec(t, st, `UPDATE devices SET created_at = ? WHERE id = ?`, end+h, f.edge) // enrolled after the period

	series := func(dev int64, metric, label string, points ...fxPoint) {
		id := fxExec(t, st, `INSERT INTO series (device_id, metric, label, last_ts) VALUES (?, ?, ?, ?)`, dev, metric, label, end)
		for _, p := range points {
			fxExec(t, st, `INSERT INTO samples_1h (series_id, ts, avg, max, n) VALUES (?, ?, ?, ?, 60)`, id, p.ts, p.avg, p.max)
		}
	}
	series(f.web, "cpu.usage", "",
		fxPoint{prev + h, 20, 30}, fxPoint{prev + 2*h, 20, 25},
		fxPoint{start + h, 10, 15}, fxPoint{start + 2*h, 20, 35}, fxPoint{start + 3*h, 30, 50}, fxPoint{start + 4*h, 40, 45})
	series(f.web, "mem.usage", "", fxPoint{start + h, 33.3, 34}, fxPoint{start + 2*h, 33.4, 35}, fxPoint{start + 3*h, 33.4, 36.004})
	series(f.web, "disk.usage", "/", fxPoint{prev + h, 50, 52}, fxPoint{start + h, 50, 55}, fxPoint{start + 2*h, 60, 70})
	series(f.web, "disk.usage", "/data", fxPoint{prev + h, 79, 80}, fxPoint{start + h, 80, 81}, fxPoint{start + 2*h, 82, 90})
	var growing []fxPoint // db-1 /var grows by one point per day and stands at 90 at the end of the period
	for k := int64(72); k >= 1; k-- {
		v := 90 - float64(k)/24
		growing = append(growing, fxPoint{end - k*h, v, v})
	}
	series(f.db, "disk.usage", "/var", growing...)

	alert := func(dev any, key, kind, severity string, fired, resolved int64) {
		fxExec(t, st, `INSERT INTO alerts (device_id, "key", kind, severity, title, detail, fired_at, resolved_at)
			VALUES (?, ?, ?, ?, 'title', 'detail', ?, ?)`, dev, key, kind, severity, fired, resolved)
	}
	alert(f.web, fmt.Sprintf("offline:dev:%d", f.web), "offline", "critical", start+24*h, start+30*h) // offline 6 h
	alert(f.web, "a1", "metric", "warning", start+48*h, start+49*h)
	alert(f.web, "a2", "metric", "warning", start+72*h, start+73*h)
	alert(f.web, "a3", "metric", "warning", start-h, start-h+1) // the week before
	alert(f.db, "a4", "metric", "info", start+120*h, start+121*h)
	alert(nil, "a5", "probe", "warning", start+96*h, start+97*h) // a hub-run probe: device_id NULL

	probe := func(id int64, dev any, name, kind string, daysLeft float64) {
		runner := "agent"
		if dev == nil {
			runner = "hub"
		}
		fxExec(t, st, `INSERT INTO probes (id, device_id, name, kind, target, created_at, runner, last_value)
			VALUES (?, ?, ?, ?, ?, 1, ?, ?)`, id, dev, name, kind, name, runner, daysLeft)
	}
	probe(10, f.db, "db cert", "tls", 12.34)
	probe(11, f.db, "example.org", "domain", 45) // more than 30 days left
	probe(12, nil, "example.com", "domain", 3)
	probe(13, f.edge, "edge cert", "tls", 5)

	fxExec(t, st, `INSERT INTO traffic_plans (device_id, cycle_kind, anchor_at, quota_bytes, direction, updated_at)
		VALUES (?, 'monthly', 0, ?, 'both', 1)`, f.db, int64(1)<<40)
	fxExec(t, st, `INSERT INTO traffic_usage (device_id, cycle_start, rx, tx) VALUES (?, ?, 1, 1)`, f.db, end-28*24*h)
	fxExec(t, st, `INSERT INTO traffic_usage (device_id, cycle_start, rx, tx) VALUES (?, ?, ?, ?)`, f.db, end, int64(300)<<30, int64(100)<<30)
	return f
}
```

- [ ] **Step 2: 写失败的测试**

写入 `hub/report/build_test.go`：

```go
package report

import (
	"context"
	"encoding/json"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

func f64(v float64) *float64 { return &v }

// wantGlobal is the hand-worked example of Task 9 for the global scope.
func wantGlobal(f fixture) *Doc {
	return &Doc{
		Version: DocVersion, ReportID: 7, Name: "Weekly ops", Period: "weekly", TZ: "UTC", Locale: "en",
		ScopeType: "global", ScopeValue: "",
		PeriodStart: f.start, PeriodEnd: f.end, PrevStart: f.prev, GeneratedAt: f.now.UnixMilli(),
		DeviceCount: 3,
		Availability: []AvailabilityRow{
			{DeviceID: f.web, DeviceName: "web-1", Percent: 96.43},
			{DeviceID: f.db, DeviceName: "db-1", Percent: 100},
		},
		Alerts: AlertSummary{Total: 5, Critical: 1, Warning: 3, Info: 1, TopDevices: []AlertDeviceRow{
			{DeviceID: f.web, DeviceName: "web-1", Total: 3, Critical: 1, Warning: 2},
			{DeviceID: f.db, DeviceName: "db-1", Total: 1, Info: 1},
		}},
		Resources: []ResourceRow{
			{DeviceID: f.db, DeviceName: "db-1", Disk: Stat{Avg: f64(88.48), Peak: f64(89.96)}},
			{DeviceID: f.web, DeviceName: "web-1",
				CPU:  Stat{Avg: f64(25), Peak: f64(50), AvgChange: f64(5), PeakChange: f64(20)},
				Mem:  Stat{Avg: f64(33.37), Peak: f64(36)},
				Disk: Stat{Avg: f64(81), Peak: f64(90), AvgChange: f64(2), PeakChange: f64(10)}},
		},
		DiskForecasts: []ForecastRow{{DeviceID: f.db, DeviceName: "db-1", Mount: "/var", Days: 10}},
		Expiring: []ExpiryRow{
			{ProbeID: 12, Name: "example.com", Kind: "domain", DaysLeft: 3},
			{ProbeID: 13, Name: "edge cert", Kind: "tls", DeviceID: f.edge, DeviceName: "edge-1", DaysLeft: 5},
			{ProbeID: 10, Name: "db cert", Kind: "tls", DeviceID: f.db, DeviceName: "db-1", DaysLeft: 12.3},
		},
		Traffic: []TrafficRow{{DeviceID: f.db, DeviceName: "db-1", CycleStart: f.end, UsedBytes: 429496729600,
			QuotaBytes: 1099511627776, Percent: f64(39.06)}},
	}
}

func weeklyUTC() Schedule {
	return Schedule{Period: "weekly", Weekday: 1, Day: 1, Minute: 540, Loc: time.UTC}
}

func showDoc(d *Doc) string {
	b, _ := json.MarshalIndent(d, "", "  ")
	return string(b)
}

func TestBuildHandWorkedExample(t *testing.T) {
	st := openStore(t)
	f := seedFixture(t, st)
	r := &store.Report{ID: 7, Name: "Weekly ops", Period: "weekly", TZ: "UTC", Locale: "en", ScopeType: "global"}
	p := weeklyUTC().PeriodBefore(f.now)
	if p.Start.UnixMilli() != f.start || p.End.UnixMilli() != f.end || p.PrevStart.UnixMilli() != f.prev {
		t.Fatalf("period = %+v", p)
	}
	got, err := Build(context.Background(), st, r, p, f.now)
	if err != nil {
		t.Fatal(err)
	}
	if want := wantGlobal(f); !reflect.DeepEqual(got, want) {
		t.Fatalf("doc =\n%s\nwant\n%s", showDoc(got), showDoc(want))
	}
}

func TestBuildScopes(t *testing.T) {
	st := openStore(t)
	f := seedFixture(t, st)
	p := weeklyUTC().PeriodBefore(f.now)

	// Group "prod" holds web-1 and db-1: the hub's own alert and probe and
	// edge-1's certificate are left out.
	r := &store.Report{ID: 7, Name: "Weekly ops", Period: "weekly", TZ: "UTC", Locale: "en", ScopeType: "group", ScopeValue: "prod"}
	got, err := Build(context.Background(), st, r, p, f.now)
	if err != nil {
		t.Fatal(err)
	}
	want := wantGlobal(f)
	want.ScopeType, want.ScopeValue, want.ScopeName, want.DeviceCount = "group", "prod", "prod", 2
	want.Alerts.Total, want.Alerts.Warning = 4, 2
	want.Expiring = want.Expiring[2:]
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("group doc =\n%s\nwant\n%s", showDoc(got), showDoc(want))
	}

	// A single device.
	r = &store.Report{ID: 7, Name: "Weekly ops", Period: "weekly", TZ: "UTC", Locale: "en", ScopeType: "device",
		ScopeValue: strconv.FormatInt(f.web, 10)}
	got, err = Build(context.Background(), st, r, p, f.now)
	if err != nil {
		t.Fatal(err)
	}
	if got.DeviceCount != 1 || got.ScopeName != "web-1" || len(got.Availability) != 1 || got.Alerts.Total != 3 || len(got.Resources) != 1 ||
		got.Resources[0].DeviceID != f.web || len(got.DiskForecasts) != 0 || len(got.Expiring) != 0 || len(got.Traffic) != 0 {
		t.Fatalf("device doc =\n%s", showDoc(got))
	}

	// A group without devices still produces a complete, empty document.
	r = &store.Report{ID: 7, Name: "Weekly ops", Period: "weekly", TZ: "UTC", Locale: "en", ScopeType: "group", ScopeValue: "nobody"}
	got, err = Build(context.Background(), st, r, p, f.now)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(got)
	var generic map[string]any
	if err := json.Unmarshal(raw, &generic); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"availability", "resources", "disk_forecasts", "expiring", "traffic"} {
		if list, ok := generic[key].([]any); !ok || len(list) != 0 {
			t.Errorf("%s = %v, want []", key, generic[key])
		}
	}
	if top, ok := generic["alerts"].(map[string]any)["top_devices"].([]any); !ok || len(top) != 0 {
		t.Errorf("alerts.top_devices = %v, want []", generic["alerts"])
	}
}

// TestBuildMonthly checks a calendar-month period: it contains both
// fixture weeks and compares against January, which has no data.
func TestBuildMonthly(t *testing.T) {
	st := openStore(t)
	f := seedFixture(t, st)
	r := &store.Report{ID: 7, Name: "Monthly ops", Period: "monthly", TZ: "UTC", Locale: "en", ScopeType: "global"}
	sch := Schedule{Period: "monthly", Day: 1, Minute: 540, Loc: time.UTC}
	p := sch.PeriodBefore(f.now) // February 2027; both test weeks lie inside it
	got, err := Build(context.Background(), st, r, p, f.now)
	if err != nil {
		t.Fatal(err)
	}
	if got.PeriodStart != time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC).UnixMilli() || got.PeriodEnd != f.end {
		t.Fatalf("period = [%d, %d)", got.PeriodStart, got.PeriodEnd)
	}
	// web-1's CPU: the six points of both weeks, mean (20+20+10+20+30+40)/6 = 23.33, peak 50, nothing in January.
	var web *ResourceRow
	for i := range got.Resources {
		if got.Resources[i].DeviceID == f.web {
			web = &got.Resources[i]
		}
	}
	if web == nil || *web.CPU.Avg != 23.33 || *web.CPU.Peak != 50 || web.CPU.AvgChange != nil {
		t.Fatalf("monthly resources =\n%s", showDoc(got))
	}
	// The week before also holds one warning of web-1.
	if got.Alerts.Total != 6 || got.Alerts.Warning != 4 {
		t.Fatalf("monthly alerts = %+v", got.Alerts)
	}
}
```

- [ ] **Step 3: 运行，确认失败**

Run: `go test -tags nowebui ./hub/report/ -run 'TestBuild' -v`
Expected: 编译失败，`undefined: Doc`、`undefined: Build`。

- [ ] **Step 4: 导出可用率算法**

写入 `hub/statuspage/uptime_export.go`（第 2 期计划 4 的包；只新增这一个文件，不改它已有的代码）：

```go
package statuspage

import "github.com/tsix2019/omniviewplus/hub/store"

// DeviceUptime is the availability algorithm of the public status pages,
// exported so that the periodic reports (hub/report) use exactly the same
// numbers: the share of [fromMS, toMS) the device was not offline, as a
// percentage rounded to two decimals; the window starts no earlier than
// createdAt; nil when the device did not exist during the window.
func DeviceUptime(down []store.DownInterval, createdAt, fromMS, toMS int64) *float64 {
	return deviceUptime(down, createdAt, fromMS, toMS)
}
```

确认没有导入环：`go list -tags nowebui -deps ./hub/statuspage ./hub/attention ./hub/traffic | grep -c 'hub/report$'`，期望输出 `0`（这三个包都不能依赖 `hub/report`）。

- [ ] **Step 5: 写报告模型**

写入 `hub/report/model.go`：

```go
package report

// DocVersion is the version of the Doc layout. Stored documents keep the
// version they were generated with.
const DocVersion = 1

// Doc is one generated report. Its JSON form is what the settings table
// stores under "report:<id>:<period_start>" and what the history API returns.
// Every slice is non-nil so that it encodes as [] rather than null.
type Doc struct {
	Version       int               `json:"version"`
	ReportID      int64             `json:"report_id"`
	Name          string            `json:"name"`
	Period        string            `json:"period"` // "weekly" | "monthly"
	TZ            string            `json:"tz"`
	Locale        string            `json:"locale"`
	ScopeType     string            `json:"scope_type"`
	ScopeValue    string            `json:"scope_value"`
	ScopeName     string            `json:"scope_name"`   // group name, device name, or "" for the global scope
	PeriodStart   int64             `json:"period_start"` // Unix ms, inclusive
	PeriodEnd     int64             `json:"period_end"`   // Unix ms, exclusive
	PrevStart     int64             `json:"prev_start"`   // start of the previous period, which ends at PeriodStart
	GeneratedAt   int64             `json:"generated_at"`
	DeviceCount   int               `json:"device_count"`
	Availability  []AvailabilityRow `json:"availability"`
	Alerts        AlertSummary      `json:"alerts"`
	Resources     []ResourceRow     `json:"resources"`
	DiskForecasts []ForecastRow     `json:"disk_forecasts"`
	Expiring      []ExpiryRow       `json:"expiring"`
	Traffic       []TrafficRow      `json:"traffic"`
}

// AvailabilityRow is one device of the availability ranking (lowest first).
type AvailabilityRow struct {
	DeviceID   int64   `json:"device_id"`
	DeviceName string  `json:"device_name"`
	Percent    float64 `json:"percent"` // two decimals, as on the status pages
}

// AlertSummary counts the alerts fired during the period.
type AlertSummary struct {
	Total      int              `json:"total"`
	Critical   int              `json:"critical"`
	Warning    int              `json:"warning"`
	Info       int              `json:"info"`
	TopDevices []AlertDeviceRow `json:"top_devices"` // at most 5
}

// AlertDeviceRow is the alert count of one device.
type AlertDeviceRow struct {
	DeviceID   int64  `json:"device_id"`
	DeviceName string `json:"device_name"`
	Total      int    `json:"total"`
	Critical   int    `json:"critical"`
	Warning    int    `json:"warning"`
	Info       int    `json:"info"`
}

// Stat is the average and peak of a percentage metric over the period and
// their change against the previous period, in percentage points. Values are
// rounded to two decimals; nil means no data.
type Stat struct {
	Avg        *float64 `json:"avg"`
	Peak       *float64 `json:"peak"`
	AvgChange  *float64 `json:"avg_change"`
	PeakChange *float64 `json:"peak_change"`
}

// ResourceRow holds CPU, memory and disk usage of one device. Disk is the
// fullest mount point: the largest per-mount average and the largest peak.
type ResourceRow struct {
	DeviceID   int64  `json:"device_id"`
	DeviceName string `json:"device_name"`
	CPU        Stat   `json:"cpu"`
	Mem        Stat   `json:"mem"`
	Disk       Stat   `json:"disk"`
}

// ForecastRow is a mount point predicted to reach 100% within 14 days of the
// end of the period.
type ForecastRow struct {
	DeviceID   int64   `json:"device_id"`
	DeviceName string  `json:"device_name"`
	Mount      string  `json:"mount"`
	Days       float64 `json:"days"` // one decimal
}

// ExpiryRow is a TLS certificate or domain that expires within 30 days.
type ExpiryRow struct {
	ProbeID    int64   `json:"probe_id"`
	Name       string  `json:"name"`
	Kind       string  `json:"kind"`        // "tls" | "domain"
	DeviceID   int64   `json:"device_id"`   // 0 for probes run by the hub
	DeviceName string  `json:"device_name"` // "" for probes run by the hub
	DaysLeft   float64 `json:"days_left"`   // one decimal; negative when already expired
}

// TrafficRow is the traffic used in the current billing cycle of a device
// that has a traffic plan.
type TrafficRow struct {
	DeviceID   int64    `json:"device_id"`
	DeviceName string   `json:"device_name"`
	CycleStart int64    `json:"cycle_start"`
	UsedBytes  int64    `json:"used_bytes"`
	QuotaBytes int64    `json:"quota_bytes"` // 0: no quota
	Percent    *float64 `json:"percent"`     // two decimals; nil without a quota
}
```

- [ ] **Step 6: 写统计**

写入 `hub/report/build.go`：

```go
package report

import (
	"context"
	"math"
	"sort"
	"strconv"
	"time"

	"github.com/tsix2019/omniviewplus/hub/attention"
	"github.com/tsix2019/omniviewplus/hub/statuspage"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/hub/traffic"
)

// Metric names read by the report (phase 1 spec, section 5).
const (
	metricCPU  = "cpu.usage"
	metricMem  = "mem.usage"
	metricDisk = "disk.usage"
)

// The same limits as the attention list (phase 2, plan 4), so that the report
// and the panel flag the same disks, certificates and domains.
const (
	forecastWindow   = 7 * 24 * time.Hour
	forecastHorizon  = 14.0 // days
	expiryWithinDays = 30.0
	topAlertDevices  = 5
)

// round rounds v to the given number of decimals.
func round(v float64, decimals int) float64 {
	p := math.Pow(10, float64(decimals))
	return math.Round(v*p) / p
}

func ptr(v float64) *float64 { return &v }

// inScope returns the devices a report covers, ordered by name and id, and
// whether the hub's own probes and alerts belong to it (global scope only).
func inScope(all []store.Device, r *store.Report) (devices []store.Device, withHub bool) {
	for _, d := range all {
		switch r.ScopeType {
		case "global":
			devices = append(devices, d)
		case "group":
			if d.Group == r.ScopeValue {
				devices = append(devices, d)
			}
		case "device":
			if strconv.FormatInt(d.ID, 10) == r.ScopeValue {
				devices = append(devices, d)
			}
		}
	}
	sort.Slice(devices, func(i, j int) bool {
		if devices[i].Name != devices[j].Name {
			return devices[i].Name < devices[j].Name
		}
		return devices[i].ID < devices[j].ID
	})
	return devices, r.ScopeType == "global"
}

// seriesStat returns the arithmetic mean of the points' Avg (in point order,
// not weighted by sample count) and the largest Max. ok is false without points.
func seriesStat(points []store.Point) (avg, peak float64, ok bool) {
	if len(points) == 0 {
		return 0, 0, false
	}
	var sum float64
	peak = math.Inf(-1)
	for _, p := range points {
		sum += p.Avg
		peak = math.Max(peak, p.Max)
	}
	return sum / float64(len(points)), peak, true
}

// rawStat is an unrounded average and peak.
type rawStat struct {
	avg, peak float64
	ok        bool
}

// merge keeps the larger average and the larger peak (used for the mounts of a disk).
func (a rawStat) merge(avg, peak float64) rawStat {
	if !a.ok {
		return rawStat{avg, peak, true}
	}
	return rawStat{math.Max(a.avg, avg), math.Max(a.peak, peak), true}
}

// statsByDevice reduces query results to one rawStat per device and metric.
func statsByDevice(series []store.SeriesData) map[int64]map[string]rawStat {
	out := map[int64]map[string]rawStat{}
	for _, sd := range series {
		avg, peak, ok := seriesStat(sd.Points)
		if !ok {
			continue
		}
		if (sd.Metric == metricCPU || sd.Metric == metricMem) && sd.Label != "" {
			continue
		}
		m := out[sd.DeviceID]
		if m == nil {
			m = map[string]rawStat{}
			out[sd.DeviceID] = m
		}
		m[sd.Metric] = m[sd.Metric].merge(avg, peak)
	}
	return out
}

// stat rounds the current values and computes the change against prev.
func stat(cur, prev rawStat) Stat {
	if !cur.ok {
		return Stat{}
	}
	s := Stat{Avg: ptr(round(cur.avg, 2)), Peak: ptr(round(cur.peak, 2))}
	if prev.ok {
		s.AvgChange = ptr(round(cur.avg-prev.avg, 2))
		s.PeakChange = ptr(round(cur.peak-prev.peak, 2))
	}
	return s
}

// Build assembles the report r for period p from the store. now is the
// generation time; it is only recorded, every number depends on p alone,
// except the certificate and domain expiry, which is the value of the most
// recent check, and the traffic, which is the current billing cycle.
func Build(ctx context.Context, st *store.Store, r *store.Report, p Period, now time.Time) (*Doc, error) {
	start, end, prevStart := p.Start.UnixMilli(), p.End.UnixMilli(), p.PrevStart.UnixMilli()
	doc := &Doc{
		Version: DocVersion, ReportID: r.ID, Name: r.Name, Period: r.Period, TZ: r.TZ, Locale: r.Locale,
		ScopeType: r.ScopeType, ScopeValue: r.ScopeValue,
		PeriodStart: start, PeriodEnd: end, PrevStart: prevStart, GeneratedAt: now.UnixMilli(),
		Availability: []AvailabilityRow{}, Alerts: AlertSummary{TopDevices: []AlertDeviceRow{}},
		Resources: []ResourceRow{}, DiskForecasts: []ForecastRow{}, Expiring: []ExpiryRow{}, Traffic: []TrafficRow{},
	}

	all, err := st.ListDevices(ctx)
	if err != nil {
		return nil, err
	}
	devices, withHub := inScope(all, r)
	doc.DeviceCount = len(devices)
	switch r.ScopeType {
	case "group":
		doc.ScopeName = r.ScopeValue
	case "device":
		doc.ScopeName = r.ScopeValue // the id, if the device no longer exists
		if len(devices) == 1 {
			doc.ScopeName = devices[0].Name
		}
	}
	ids := make([]int64, 0, len(devices))
	names := make(map[int64]string, len(devices))
	for _, d := range devices {
		ids = append(ids, d.ID)
		names[d.ID] = d.Name
	}

	// Availability: the status page algorithm over [start, end).
	for _, d := range devices {
		down, err := st.OfflineIntervals(ctx, d.ID, start, end)
		if err != nil {
			return nil, err
		}
		if pct := statuspage.DeviceUptime(down, d.CreatedAt, start, end); pct != nil {
			doc.Availability = append(doc.Availability, AvailabilityRow{DeviceID: d.ID, DeviceName: d.Name, Percent: *pct})
		}
	}
	sort.SliceStable(doc.Availability, func(i, j int) bool {
		return doc.Availability[i].Percent < doc.Availability[j].Percent // devices are already ordered by name
	})

	// Alerts fired during the period.
	counts, err := st.AlertCountsFired(ctx, start, end)
	if err != nil {
		return nil, err
	}
	byDevice := map[int64]*AlertDeviceRow{}
	for _, c := range counts {
		_, known := names[c.DeviceID]
		if !known && !(c.DeviceID == 0 && withHub) {
			continue
		}
		row := byDevice[c.DeviceID]
		if row == nil {
			row = &AlertDeviceRow{DeviceID: c.DeviceID, DeviceName: names[c.DeviceID]}
			byDevice[c.DeviceID] = row
		}
		switch c.Severity {
		case "critical":
			row.Critical += c.N
			doc.Alerts.Critical += c.N
		case "warning":
			row.Warning += c.N
			doc.Alerts.Warning += c.N
		case "info":
			row.Info += c.N
			doc.Alerts.Info += c.N
		default:
			continue
		}
		row.Total += c.N
		doc.Alerts.Total += c.N
	}
	for id, row := range byDevice {
		if id != 0 {
			doc.Alerts.TopDevices = append(doc.Alerts.TopDevices, *row)
		}
	}
	sort.Slice(doc.Alerts.TopDevices, func(i, j int) bool {
		a, b := doc.Alerts.TopDevices[i], doc.Alerts.TopDevices[j]
		if a.Total != b.Total {
			return a.Total > b.Total
		}
		if a.Critical != b.Critical {
			return a.Critical > b.Critical
		}
		if a.DeviceName != b.DeviceName {
			return a.DeviceName < b.DeviceName
		}
		return a.DeviceID < b.DeviceID
	})
	if len(doc.Alerts.TopDevices) > topAlertDevices {
		doc.Alerts.TopDevices = doc.Alerts.TopDevices[:topAlertDevices]
	}

	if len(ids) > 0 {
		// CPU, memory, disk: the same query as GET /api/v1/devices/{id}/metrics
		// with from=start and to=end-1 (QueryRange includes to).
		metrics := []string{metricCPU, metricMem, metricDisk}
		cur, err := st.QueryRange(ctx, ids, metrics, nil, start, end-1)
		if err != nil {
			return nil, err
		}
		prev, err := st.QueryRange(ctx, ids, metrics, nil, prevStart, start-1)
		if err != nil {
			return nil, err
		}
		curStats, prevStats := statsByDevice(cur), statsByDevice(prev)
		for _, d := range devices {
			c, ok := curStats[d.ID]
			if !ok {
				continue
			}
			pv := prevStats[d.ID]
			doc.Resources = append(doc.Resources, ResourceRow{
				DeviceID: d.ID, DeviceName: d.Name,
				CPU:  stat(c[metricCPU], pv[metricCPU]),
				Mem:  stat(c[metricMem], pv[metricMem]),
				Disk: stat(c[metricDisk], pv[metricDisk]),
			})
		}

		// Disk-full forecasts as of the end of the period.
		disks, err := st.QueryRange(ctx, ids, []string{metricDisk}, nil, end-forecastWindow.Milliseconds(), end)
		if err != nil {
			return nil, err
		}
		for _, sd := range disks {
			days, ok := attention.DaysUntilFull(sd.Points, end)
			if !ok || days > forecastHorizon {
				continue
			}
			doc.DiskForecasts = append(doc.DiskForecasts, ForecastRow{
				DeviceID: sd.DeviceID, DeviceName: names[sd.DeviceID], Mount: sd.Label, Days: round(days, 1)})
		}
		sort.SliceStable(doc.DiskForecasts, func(i, j int) bool { return doc.DiskForecasts[i].Days < doc.DiskForecasts[j].Days })
	}

	// Certificates and domains, as of their most recent check.
	probes, err := st.ListExpiryProbes(ctx)
	if err != nil {
		return nil, err
	}
	for _, pr := range probes {
		_, known := names[pr.DeviceID]
		if pr.DaysLeft >= expiryWithinDays || !(known || (pr.DeviceID == 0 && withHub)) {
			continue
		}
		doc.Expiring = append(doc.Expiring, ExpiryRow{ProbeID: pr.ID, Name: pr.Name, Kind: pr.Kind,
			DeviceID: pr.DeviceID, DeviceName: names[pr.DeviceID], DaysLeft: round(pr.DaysLeft, 1)})
	}
	sort.SliceStable(doc.Expiring, func(i, j int) bool { return doc.Expiring[i].DaysLeft < doc.Expiring[j].DaysLeft })

	// Traffic of the current billing cycle.
	plans, err := st.ListTrafficPlans(ctx)
	if err != nil {
		return nil, err
	}
	for _, pl := range plans {
		if _, known := names[pl.DeviceID]; !known {
			continue
		}
		usage, err := st.ListTrafficUsage(ctx, pl.DeviceID, 0, 1)
		if err != nil {
			return nil, err
		}
		if len(usage) == 0 {
			continue
		}
		row := TrafficRow{DeviceID: pl.DeviceID, DeviceName: names[pl.DeviceID], CycleStart: usage[0].CycleStart,
			UsedBytes: traffic.Used(pl.Direction, &usage[0]), QuotaBytes: pl.QuotaBytes}
		if pl.QuotaBytes > 0 {
			row.Percent = ptr(round(float64(row.UsedBytes)/float64(pl.QuotaBytes)*100, 2))
		}
		doc.Traffic = append(doc.Traffic, row)
	}
	sort.SliceStable(doc.Traffic, func(i, j int) bool {
		if doc.Traffic[i].DeviceName != doc.Traffic[j].DeviceName {
			return doc.Traffic[i].DeviceName < doc.Traffic[j].DeviceName
		}
		return doc.Traffic[i].DeviceID < doc.Traffic[j].DeviceID
	})
	return doc, nil
}
```

- [ ] **Step 7: 运行，确认通过**

Run: `go test -tags nowebui ./hub/report/ ./hub/statuspage/ -v -run 'TestBuild|TestDeviceUptime'`
Expected: `TestBuildHandWorkedExample`、`TestBuildScopes`、`TestBuildMonthly`、`TestDeviceUptime` 全部 PASS。

`TestBuildHandWorkedExample` 失败时，输出里有完整的实际 JSON 与期望 JSON；逐项对照上面的手算表找出差异，**改代码，不改期望值**（期望值就是规格口径）。

- [ ] **Step 8: 提交**

```bash
git add hub/statuspage/uptime_export.go hub/report/model.go hub/report/build.go hub/report/fixture_test.go hub/report/build_test.go
git commit -m "feat(report): build the report document from stored metrics, alerts, probes and traffic"
```

---

### Task 10: 报告文案、排版与渲染（HTML 邮件、纯文本摘要）

**Files:**
- Create: `hub/report/locale.go`
- Create: `hub/report/format.go`
- Create: `hub/report/render.go`
- Test: `hub/report/format_test.go`、`hub/report/render_test.go`
- Create（由测试生成）: `hub/report/testdata/weekly_en.golden.html`、`hub/report/testdata/weekly_zh-CN.golden.html`

**Interfaces:**
- Consumes: Task 9 的 `Doc` 及各行类型、`DocVersion`、`round(v float64, decimals int) float64`（包内，`build.go`）。标准库 `html/template`（自动转义）、`time`（`time/tzdata` 已由 Task 8 的 `schedule.go` 匿名导入）。
- Produces（包 `report`）：
  - `type Rendered struct{ Title, Text, HTML string }`；`func Render(doc *Doc, panelURL string) (Rendered, error)`——按 `doc.Locale` 渲染（未知语言退回英文），时间按 `doc.TZ` 显示；`panelURL` 为空时不出现链接。`Title` 用作邮件主题和聊天消息的标题；`Text` 是几行纯文本摘要（不含链接，链接由 `notify.Message.URL` 承载）；`HTML` 是完整的邮件正文。
  - `func Locales() []string`（`["en", "zh-CN"]`，接口校验 `locale` 用）。
  - 包内：`type texts struct{…}`、`var locales map[string]*texts`、`func textsFor(locale string) *texts`；排版函数 `fmtFixed`、`fmtPct`、`fmtOptPct`、`fmtChange`、`fmtBytes`、`fmtDays`、`fmtDate`、`fmtDateTime`、`fmtRange`。
  - 测试辅助（`render_test.go`）：`func goldenDoc(locale string) *Doc`（手算例的全局报告）、`const goldenURL`。

邮件的约束（规格 D「内联样式、无外部资源、无图片」）由 `TestRenderEmailRules` 逐条检查：不得出现 `<img`、`<script`、`<link`、`<style`、`<iframe`、`<object`、`<svg`、`src=`、`url(`、`@import`、`background-image`；唯一的链接是面板链接；`table`、`td`、`th`、`h1`、`h2`、`p`、`ul`、`li`、`a`、`body` 每个元素都带自己的 `style` 属性（很多邮件客户端会丢掉 `<style>` 块）；用户数据（设备名等）经 `html/template` 转义。排版用表格布局、最大宽度 640px、系统字体栈（含 `PingFang SC`、`Microsoft YaHei` 以便中文显示），不依赖任何网络字体。

数字格式：可用率两位小数加 `%`（`96.43%`、`100.00%`）；CPU/内存/磁盘一位小数加 `%`；变化一位小数带符号（`+5.0`、`-0.8`、`0.0`，舍入后为 0 时不带符号也不出现 `-0.0`）；字节用二进制单位一位小数（`400.0 GiB`，小于 1 KiB 时 `512 B`）；天数一位小数（`12.3 days` / `12.3 天`）；日期 `2006-01-02`；周期写作首日与末日（`end − 1ms` 所在的那天）：`2027-02-22 – 2027-02-28`；生成时间 `2006-01-02 15:04 MST`。缺值一律 `—`。两种语言的数字格式相同，只有文字不同。

- [ ] **Step 1: 写失败的测试**

写入 `hub/report/format_test.go`：

```go
package report

import (
	"testing"
	"time"
)

func TestFormatters(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	cases := []struct{ got, want string }{
		{fmtPct(96.4321, 2), "96.43%"},
		{fmtPct(100, 2), "100.00%"},
		{fmtOptPct(f(33.37)), "33.4%"},
		{fmtOptPct(nil), "—"},
		{fmtChange(f(5)), "+5.0"},
		{fmtChange(f(-0.8)), "-0.8"},
		{fmtChange(f(-0.04)), "0.0"},
		{fmtChange(f(0.04)), "0.0"},
		{fmtChange(nil), "—"},
		{fmtBytes(512), "512 B"},
		{fmtBytes(1536), "1.5 KiB"},
		{fmtBytes(429496729600), "400.0 GiB"},
		{fmtBytes(1099511627776), "1.0 TiB"},
		{fmtDays(12.34, textsFor("en")), "12.3 days"},
		{fmtDays(-1, textsFor("zh-CN")), "-1.0 天"},
		{fmtRange(1803254400000, 1803859200000, time.UTC), "2027-02-22 – 2027-02-28"},
		{fmtDateTime(1803891600000, time.UTC), "2027-03-01 09:00 UTC"},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
	sh, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	// The same period seen from Shanghai starts and ends eight hours later on the clock.
	if got := fmtRange(1803225600000, 1803830400000, sh); got != "2027-02-22 – 2027-02-28" {
		t.Errorf("Shanghai range = %q", got)
	}
}

func TestTextsHaveEveryField(t *testing.T) {
	for name, tx := range locales {
		for _, s := range []string{tx.Lang, tx.Weekly, tx.Monthly, tx.TitleFmt, tx.PeriodFmt, tx.ScopeGlobal, tx.ScopeGroupFmt,
			tx.ScopeDevFmt, tx.DevicesFmt, tx.LowestFmt, tx.AllUp, tx.AlertsFmt, tx.ForecastsFmt, tx.ExpiringFmt,
			tx.Availability, tx.AvailabilityNone, tx.Alerts, tx.TopDevices, tx.NoAlerts, tx.Critical, tx.Warning, tx.Info,
			tx.Total, tx.Resources, tx.ResourcesNote, tx.Device, tx.CPU, tx.Mem, tx.Disk, tx.Avg, tx.Peak, tx.Change,
			tx.Forecasts, tx.Mount, tx.DaysLeft, tx.DaysFmt, tx.Expiring, tx.Name, tx.Kind, tx.KindTLS, tx.KindDomain,
			tx.Hub, tx.Traffic, tx.CycleStart, tx.Used, tx.Quota, tx.Share, tx.NoQuota, tx.None, tx.OpenPanel, tx.FooterFmt} {
			if s == "" {
				t.Errorf("locale %s has an empty text", name)
			}
		}
	}
	if textsFor("fr") != locales["en"] {
		t.Error("an unknown locale must fall back to English")
	}
	if got := Locales(); len(got) != len(locales) {
		t.Errorf("Locales() = %v, but %d locales are defined", got, len(locales))
	}
}
```

写入 `hub/report/render_test.go`：

```go
package report

import (
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata/")

// goldenDoc is the report of the hand-worked example (see Task 9): week
// 2027-02-22 to 2027-02-28 in UTC, generated on Monday 2027-03-01 09:00 UTC.
func goldenDoc(locale string) *Doc {
	f := func(v float64) *float64 { return &v }
	return &Doc{
		Version: DocVersion, ReportID: 7, Name: "Weekly ops", Period: "weekly", TZ: "UTC", Locale: locale,
		ScopeType: "global", PeriodStart: 1803254400000, PeriodEnd: 1803859200000, PrevStart: 1802649600000,
		GeneratedAt: 1803891600000, DeviceCount: 3,
		Availability: []AvailabilityRow{{DeviceID: 1, DeviceName: "web-1", Percent: 96.43}, {DeviceID: 2, DeviceName: "db-1", Percent: 100}},
		Alerts: AlertSummary{Total: 5, Critical: 1, Warning: 3, Info: 1, TopDevices: []AlertDeviceRow{
			{DeviceID: 1, DeviceName: "web-1", Total: 3, Critical: 1, Warning: 2},
			{DeviceID: 2, DeviceName: "db-1", Total: 1, Info: 1},
		}},
		Resources: []ResourceRow{
			{DeviceID: 2, DeviceName: "db-1", Disk: Stat{Avg: f(88.48), Peak: f(89.96)}},
			{DeviceID: 1, DeviceName: "web-1",
				CPU:  Stat{Avg: f(25), Peak: f(50), AvgChange: f(5), PeakChange: f(20)},
				Mem:  Stat{Avg: f(33.37), Peak: f(36)},
				Disk: Stat{Avg: f(81), Peak: f(90), AvgChange: f(2), PeakChange: f(10)}},
		},
		DiskForecasts: []ForecastRow{{DeviceID: 2, DeviceName: "db-1", Mount: "/var", Days: 10}},
		Expiring: []ExpiryRow{
			{ProbeID: 12, Name: "example.com", Kind: "domain", DaysLeft: 3},
			{ProbeID: 13, Name: "edge cert", Kind: "tls", DeviceID: 3, DeviceName: "edge-1", DaysLeft: 5},
			{ProbeID: 10, Name: "db cert", Kind: "tls", DeviceID: 2, DeviceName: "db-1", DaysLeft: 12.3},
		},
		Traffic: []TrafficRow{{DeviceID: 2, DeviceName: "db-1", CycleStart: 1803859200000, UsedBytes: 429496729600,
			QuotaBytes: 1099511627776, Percent: f(39.06)}},
	}
}

const goldenURL = "https://ovp.example.com/settings/reports/7/history?period=1803254400000"

func TestRenderText(t *testing.T) {
	en, err := Render(goldenDoc("en"), goldenURL)
	if err != nil {
		t.Fatal(err)
	}
	if en.Title != "Weekly report: Weekly ops (2027-02-22 – 2027-02-28)" {
		t.Errorf("en title = %q", en.Title)
	}
	wantEN := "Devices: 3 · All devices\n" +
		"Lowest availability: web-1 96.43%\n" +
		"Alerts: 5 (critical 1, warning 3, info 1)\n" +
		"Disks predicted to be full within 14 days: 1\n" +
		"Certificates and domains expiring within 30 days: 3"
	if en.Text != wantEN {
		t.Errorf("en text =\n%s\nwant\n%s", en.Text, wantEN)
	}

	zh, err := Render(goldenDoc("zh-CN"), goldenURL)
	if err != nil {
		t.Fatal(err)
	}
	if zh.Title != "周报：Weekly ops（2027-02-22 – 2027-02-28）" {
		t.Errorf("zh-CN title = %q", zh.Title)
	}
	wantZH := "设备数：3 · 全部设备\n" +
		"最低可用率：web-1 96.43%\n" +
		"告警：5 次（严重 1，警告 3，提示 1）\n" +
		"预计 14 天内写满的磁盘：1 个\n" +
		"30 天内到期的证书与域名：3 个"
	if zh.Text != wantZH {
		t.Errorf("zh-CN text =\n%s\nwant\n%s", zh.Text, wantZH)
	}

	// Monthly wording, a group scope and an empty report.
	d := goldenDoc("en")
	d.Period, d.ScopeType, d.ScopeValue, d.ScopeName = "monthly", "group", "prod", "prod"
	d.Availability, d.DiskForecasts, d.Expiring = []AvailabilityRow{}, []ForecastRow{}, []ExpiryRow{}
	d.Alerts = AlertSummary{TopDevices: []AlertDeviceRow{}}
	r, err := Render(d, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(r.Title, "Monthly report: ") || !strings.Contains(r.Text, "Group prod") ||
		!strings.Contains(r.Text, "No device existed during this period.") || !strings.Contains(r.Text, "Alerts: 0 (critical 0, warning 0, info 0)") {
		t.Errorf("monthly empty report:\n%s\n%s", r.Title, r.Text)
	}
	if strings.Contains(r.HTML, "<a ") {
		t.Error("the panel link must be left out when there is no public URL")
	}
}

func TestRenderGolden(t *testing.T) {
	for _, locale := range []string{"en", "zh-CN"} {
		t.Run(locale, func(t *testing.T) {
			r, err := Render(goldenDoc(locale), goldenURL)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join("testdata", "weekly_"+locale+".golden.html")
			if *update {
				if err := os.MkdirAll("testdata", 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(r.HTML), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("%v (run the test once with -update to create it)", err)
			}
			if r.HTML != string(want) {
				t.Errorf("HTML differs from %s; if the change is intended, rerun with -update and review the diff", path)
			}
		})
	}
}

// TestRenderEmailRules checks the email constraints of the spec: inline
// styles, no external resources, no images.
func TestRenderEmailRules(t *testing.T) {
	for _, locale := range Locales() {
		r, err := Render(goldenDoc(locale), goldenURL)
		if err != nil {
			t.Fatal(err)
		}
		lower := strings.ToLower(r.HTML)
		for _, banned := range []string{"<img", "<script", "<link", "<style", "<iframe", "<object", "<svg", "src=", "url(", "@import", "background-image"} {
			if strings.Contains(lower, banned) {
				t.Errorf("%s: the email contains %q", locale, banned)
			}
		}
		// The only link is the panel link.
		hrefs := regexp.MustCompile(`href="([^"]*)"`).FindAllStringSubmatch(r.HTML, -1)
		if len(hrefs) != 1 || hrefs[0][1] != goldenURL {
			t.Errorf("%s: links = %v, want only the panel link", locale, hrefs)
		}
		// Every visible block element carries its own style.
		for _, tag := range regexp.MustCompile(`<(?:table|td|th|h1|h2|p|ul|li|a|body)\b[^>]*>`).FindAllString(r.HTML, -1) {
			if !strings.Contains(tag, ` style="`) {
				t.Errorf("%s: element without inline style: %s", locale, tag)
			}
		}
		if !strings.Contains(r.HTML, `<html lang="`+locale+`">`) {
			t.Errorf("%s: missing <html lang>", locale)
		}
		// Values are escaped.
		d := goldenDoc(locale)
		d.Availability[0].DeviceName = `<b>"x"</b>`
		esc, err := Render(d, goldenURL)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(esc.HTML, `<b>"x"</b>`) || !strings.Contains(esc.HTML, "&lt;b&gt;&#34;x&#34;&lt;/b&gt;") {
			t.Errorf("%s: a device name was not escaped", locale)
		}
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/report/ -run 'TestFormatters|TestTexts|TestRender' -v`
Expected: 编译失败，`undefined: fmtPct`、`undefined: Render`。

- [ ] **Step 3: 写文案表**

写入 `hub/report/locale.go`：

```go
package report

// texts is the wording of one report language. Plan 3 of phase 5 adds
// languages by adding entries to the locales map.
type texts struct {
	Lang          string // value of <html lang>
	Weekly        string
	Monthly       string
	TitleFmt      string // kind, report name, date range
	PeriodFmt     string // date range, time zone
	ScopeGlobal   string
	ScopeGroupFmt string // group name
	ScopeDevFmt   string // device name
	DevicesFmt    string // number of devices
	LowestFmt     string // device name, percentage
	AllUp         string
	AlertsFmt     string // total, critical, warning, info
	ForecastsFmt  string // number of disks
	ExpiringFmt   string // number of certificates and domains

	Availability     string
	AvailabilityNone string
	Alerts           string
	TopDevices       string
	NoAlerts         string
	Critical         string
	Warning          string
	Info             string
	Total            string
	Resources        string
	ResourcesNote    string
	Device           string
	CPU              string
	Mem              string
	Disk             string
	Avg              string
	Peak             string
	Change           string
	Forecasts        string
	Mount            string
	DaysLeft         string
	DaysFmt          string // number of days, already formatted
	Expiring         string
	Name             string
	Kind             string
	KindTLS          string
	KindDomain       string
	Hub              string
	Traffic          string
	CycleStart       string
	Used             string
	Quota            string
	Share            string
	NoQuota          string
	None             string
	OpenPanel        string
	FooterFmt        string // generation time
}

var locales = map[string]*texts{
	"en": {
		Lang:          "en",
		Weekly:        "Weekly report",
		Monthly:       "Monthly report",
		TitleFmt:      "%s: %s (%s)",
		PeriodFmt:     "%s (%s)",
		ScopeGlobal:   "All devices",
		ScopeGroupFmt: "Group %s",
		ScopeDevFmt:   "Device %s",
		DevicesFmt:    "Devices: %d",
		LowestFmt:     "Lowest availability: %s %s",
		AllUp:         "Every device was available all the time.",
		AlertsFmt:     "Alerts: %d (critical %d, warning %d, info %d)",
		ForecastsFmt:  "Disks predicted to be full within 14 days: %d",
		ExpiringFmt:   "Certificates and domains expiring within 30 days: %d",

		Availability:     "Availability",
		AvailabilityNone: "No device existed during this period.",
		Alerts:           "Alerts",
		TopDevices:       "Devices with the most alerts",
		NoAlerts:         "No alerts fired.",
		Critical:         "Critical",
		Warning:          "Warning",
		Info:             "Info",
		Total:            "Total",
		Resources:        "CPU, memory and disk",
		ResourcesNote:    "Disk is the fullest mount point. Change is in percentage points against the previous period.",
		Device:           "Device",
		CPU:              "CPU",
		Mem:              "Memory",
		Disk:             "Disk",
		Avg:              "avg",
		Peak:             "peak",
		Change:           "change",
		Forecasts:        "Disks predicted to be full within 14 days",
		Mount:            "Mount point",
		DaysLeft:         "Days left",
		DaysFmt:          "%s days",
		Expiring:         "Certificates and domains expiring within 30 days",
		Name:             "Name",
		Kind:             "Type",
		KindTLS:          "Certificate",
		KindDomain:       "Domain",
		Hub:              "Hub",
		Traffic:          "Traffic in the current billing cycle",
		CycleStart:       "Cycle start",
		Used:             "Used",
		Quota:            "Quota",
		Share:            "Share",
		NoQuota:          "No quota",
		None:             "None.",
		OpenPanel:        "Open this report in the panel",
		FooterFmt:        "Generated by OmniViewPlus at %s.",
	},
	"zh-CN": {
		Lang:          "zh-CN",
		Weekly:        "周报",
		Monthly:       "月报",
		TitleFmt:      "%s：%s（%s）",
		PeriodFmt:     "%s（%s）",
		ScopeGlobal:   "全部设备",
		ScopeGroupFmt: "分组 %s",
		ScopeDevFmt:   "设备 %s",
		DevicesFmt:    "设备数：%d",
		LowestFmt:     "最低可用率：%s %s",
		AllUp:         "所有设备全程可用。",
		AlertsFmt:     "告警：%d 次（严重 %d，警告 %d，提示 %d）",
		ForecastsFmt:  "预计 14 天内写满的磁盘：%d 个",
		ExpiringFmt:   "30 天内到期的证书与域名：%d 个",

		Availability:     "可用率",
		AvailabilityNone: "本周期内没有设备。",
		Alerts:           "告警",
		TopDevices:       "告警最多的设备",
		NoAlerts:         "没有触发告警。",
		Critical:         "严重",
		Warning:          "警告",
		Info:             "提示",
		Total:            "合计",
		Resources:        "CPU、内存与磁盘",
		ResourcesNote:    "磁盘取最满的挂载点。变化为与上一周期相比的百分点差。",
		Device:           "设备",
		CPU:              "CPU",
		Mem:              "内存",
		Disk:             "磁盘",
		Avg:              "平均",
		Peak:             "峰值",
		Change:           "变化",
		Forecasts:        "预计 14 天内写满的磁盘",
		Mount:            "挂载点",
		DaysLeft:         "剩余天数",
		DaysFmt:          "%s 天",
		Expiring:         "30 天内到期的证书与域名",
		Name:             "名称",
		Kind:             "类型",
		KindTLS:          "证书",
		KindDomain:       "域名",
		Hub:              "服务端",
		Traffic:          "当前计费周期的流量",
		CycleStart:       "周期开始",
		Used:             "已用",
		Quota:            "额度",
		Share:            "占比",
		NoQuota:          "不限",
		None:             "无。",
		OpenPanel:        "在面板中查看此报告",
		FooterFmt:        "由 OmniViewPlus 生成于 %s。",
	},
}

// Locales lists the supported report languages.
func Locales() []string { return []string{"en", "zh-CN"} }

// textsFor returns the wording of a language, falling back to English.
func textsFor(locale string) *texts {
	if t, ok := locales[locale]; ok {
		return t
	}
	return locales["en"]
}
```

- [ ] **Step 4: 写排版函数**

写入 `hub/report/format.go`：

```go
package report

import (
	"fmt"
	"math"
	"strconv"
	"time"
)

// dash stands for a missing value.
const dash = "—"

// fmtFixed formats v with the given number of decimals and never shows "-0".
func fmtFixed(v float64, decimals int) string {
	v = round(v, decimals)
	if v == 0 {
		v = 0 // turns -0 into 0
	}
	return strconv.FormatFloat(v, 'f', decimals, 64)
}

// fmtPct formats a percentage: fmtPct(96.4321, 2) == "96.43%".
func fmtPct(v float64, decimals int) string { return fmtFixed(v, decimals) + "%" }

// fmtOptPct formats an optional percentage with one decimal, or a dash.
func fmtOptPct(v *float64) string {
	if v == nil {
		return dash
	}
	return fmtPct(*v, 1)
}

// fmtChange formats a change in percentage points with an explicit sign:
// +5.0, -0.8, 0.0, or a dash.
func fmtChange(v *float64) string {
	if v == nil {
		return dash
	}
	s := fmtFixed(*v, 1)
	if round(*v, 1) > 0 {
		s = "+" + s
	}
	return s
}

// fmtBytes formats a byte count with binary units: 512 B, 1.5 KiB, 400.0 GiB.
func fmtBytes(n int64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}
	v := math.Abs(float64(n))
	i := 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	sign := ""
	if n < 0 {
		sign = "-"
	}
	if i == 0 {
		return fmt.Sprintf("%s%d B", sign, int64(v))
	}
	return sign + strconv.FormatFloat(v, 'f', 1, 64) + " " + units[i]
}

// fmtDays formats a number of days with one decimal in the report language.
func fmtDays(v float64, t *texts) string { return fmt.Sprintf(t.DaysFmt, fmtFixed(v, 1)) }

// fmtDate formats the calendar date of ms in loc as 2006-01-02.
func fmtDate(ms int64, loc *time.Location) string {
	return time.UnixMilli(ms).In(loc).Format("2006-01-02")
}

// fmtDateTime formats ms in loc as 2006-01-02 15:04 MST.
func fmtDateTime(ms int64, loc *time.Location) string {
	return time.UnixMilli(ms).In(loc).Format("2006-01-02 15:04 MST")
}

// fmtRange formats a period as its first and last calendar day: the end is
// exclusive, so the last day is the one containing end-1ms.
func fmtRange(start, end int64, loc *time.Location) string {
	return fmtDate(start, loc) + " – " + fmtDate(end-1, loc)
}
```

- [ ] **Step 5: 写渲染**

写入 `hub/report/render.go`：

```go
package report

import (
	"bytes"
	"fmt"
	"html/template"
	"strings"
	"time"
)

// Rendered is a report ready to be sent.
type Rendered struct {
	Title string // the email subject and the first line of chat messages
	Text  string // plain-text summary for chat channels and the text part of emails
	HTML  string // the email body: inline styles only, no external resources, no images
}

// lowAvailability is the percentage below which availability is shown in red.
const lowAvailability = 99.0

type availView struct {
	Name, Pct string
	Low       bool
}

type alertView struct {
	Name                           string
	Total, Critical, Warning, Info int
}

type resView struct {
	Name                          string
	CPUAvg, CPUPeak, CPUChange    string
	MemAvg, MemPeak, MemChange    string
	DiskAvg, DiskPeak, DiskChange string
}

type forecastView struct{ Name, Mount, Days string }

type expiryView struct{ Name, Kind, Device, Days string }

type trafficView struct{ Name, Cycle, Used, Quota, Share string }

type page struct {
	T            *texts
	Title        string
	PeriodLine   string
	ScopeLine    string
	Summary      []string
	URL          string
	Availability []availView
	Alerts       AlertSummary
	TopDevices   []alertView
	Resources    []resView
	Forecasts    []forecastView
	Expiring     []expiryView
	Traffic      []trafficView
	Footer       string
}

// Render renders doc in doc.Locale. panelURL links to the report in the
// panel; an empty panelURL leaves the link out.
func Render(doc *Doc, panelURL string) (Rendered, error) {
	t := textsFor(doc.Locale)
	loc, err := time.LoadLocation(doc.TZ)
	if err != nil {
		return Rendered{}, err
	}
	p := page{T: t, URL: panelURL}

	kind := t.Weekly
	if doc.Period == "monthly" {
		kind = t.Monthly
	}
	dates := fmtRange(doc.PeriodStart, doc.PeriodEnd, loc)
	p.Title = fmt.Sprintf(t.TitleFmt, kind, doc.Name, dates)
	p.PeriodLine = fmt.Sprintf(t.PeriodFmt, dates, doc.TZ)
	p.ScopeLine = scopeLine(doc, t)
	p.Footer = fmt.Sprintf(t.FooterFmt, fmtDateTime(doc.GeneratedAt, loc))
	p.Summary = summary(doc, t)
	p.Alerts = doc.Alerts

	for _, a := range doc.Availability {
		p.Availability = append(p.Availability, availView{Name: a.DeviceName, Pct: fmtPct(a.Percent, 2), Low: a.Percent < lowAvailability})
	}
	for _, a := range doc.Alerts.TopDevices {
		p.TopDevices = append(p.TopDevices, alertView{Name: a.DeviceName, Total: a.Total, Critical: a.Critical, Warning: a.Warning, Info: a.Info})
	}
	for _, r := range doc.Resources {
		p.Resources = append(p.Resources, resView{
			Name:   r.DeviceName,
			CPUAvg: fmtOptPct(r.CPU.Avg), CPUPeak: fmtOptPct(r.CPU.Peak), CPUChange: fmtChange(r.CPU.AvgChange),
			MemAvg: fmtOptPct(r.Mem.Avg), MemPeak: fmtOptPct(r.Mem.Peak), MemChange: fmtChange(r.Mem.AvgChange),
			DiskAvg: fmtOptPct(r.Disk.Avg), DiskPeak: fmtOptPct(r.Disk.Peak), DiskChange: fmtChange(r.Disk.AvgChange),
		})
	}
	for _, f := range doc.DiskForecasts {
		p.Forecasts = append(p.Forecasts, forecastView{Name: f.DeviceName, Mount: f.Mount, Days: fmtDays(f.Days, t)})
	}
	for _, e := range doc.Expiring {
		v := expiryView{Name: e.Name, Kind: t.KindTLS, Device: e.DeviceName, Days: fmtDays(e.DaysLeft, t)}
		if e.Kind == "domain" {
			v.Kind = t.KindDomain
		}
		if e.DeviceID == 0 {
			v.Device = t.Hub
		}
		p.Expiring = append(p.Expiring, v)
	}
	for _, tr := range doc.Traffic {
		v := trafficView{Name: tr.DeviceName, Cycle: fmtDate(tr.CycleStart, loc), Used: fmtBytes(tr.UsedBytes), Quota: t.NoQuota, Share: dash}
		if tr.QuotaBytes > 0 {
			v.Quota = fmtBytes(tr.QuotaBytes)
		}
		if tr.Percent != nil {
			v.Share = fmtPct(*tr.Percent, 1)
		}
		p.Traffic = append(p.Traffic, v)
	}

	var b bytes.Buffer
	if err := emailTemplate.Execute(&b, p); err != nil {
		return Rendered{}, err
	}
	return Rendered{Title: p.Title, Text: strings.Join(p.Summary, "\n"), HTML: b.String()}, nil
}

func scopeLine(doc *Doc, t *texts) string {
	switch doc.ScopeType {
	case "group":
		return fmt.Sprintf(t.ScopeGroupFmt, doc.ScopeName)
	case "device":
		return fmt.Sprintf(t.ScopeDevFmt, doc.ScopeName)
	}
	return t.ScopeGlobal
}

// summary is the short version used by chat channels, one fact per line.
func summary(doc *Doc, t *texts) []string {
	lines := []string{fmt.Sprintf(t.DevicesFmt, doc.DeviceCount) + " · " + scopeLine(doc, t)}
	switch {
	case len(doc.Availability) == 0:
		lines = append(lines, t.AvailabilityNone)
	case doc.Availability[0].Percent < 100:
		lines = append(lines, fmt.Sprintf(t.LowestFmt, doc.Availability[0].DeviceName, fmtPct(doc.Availability[0].Percent, 2)))
	default:
		lines = append(lines, t.AllUp)
	}
	a := doc.Alerts
	lines = append(lines,
		fmt.Sprintf(t.AlertsFmt, a.Total, a.Critical, a.Warning, a.Info),
		fmt.Sprintf(t.ForecastsFmt, len(doc.DiskForecasts)),
		fmt.Sprintf(t.ExpiringFmt, len(doc.Expiring)))
	return lines
}

// The email layout. Every element carries its own style attribute because
// many mail clients drop <style> blocks; there are no images, scripts,
// stylesheets or other external resources.
var emailTemplate = template.Must(template.New("email").Parse(`<!DOCTYPE html>
<html lang="{{.T.Lang}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
</head>
<body style="margin:0;padding:0;background-color:#f3f4f6;color:#111827;font-family:-apple-system,'Segoe UI',Roboto,Arial,'PingFang SC','Microsoft YaHei',sans-serif;">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background-color:#f3f4f6;border-collapse:collapse;">
<tr><td align="center" style="padding:24px 12px;">
<table role="presentation" width="640" cellpadding="0" cellspacing="0" style="width:100%;max-width:640px;background-color:#ffffff;border:1px solid #e5e7eb;border-collapse:separate;border-radius:8px;">
<tr><td style="padding:24px;">
<h1 style="margin:0 0 4px 0;font-size:20px;line-height:28px;color:#111827;">{{.Title}}</h1>
<p style="margin:0 0 16px 0;font-size:13px;line-height:20px;color:#6b7280;">{{.PeriodLine}} · {{.ScopeLine}}</p>
<ul style="margin:0 0 16px 0;padding:0 0 0 20px;font-size:14px;line-height:22px;">
{{- range .Summary}}
<li style="margin:0;">{{.}}</li>
{{- end}}
</ul>
{{- if .URL}}
<p style="margin:0 0 8px 0;font-size:14px;line-height:22px;"><a href="{{.URL}}" style="color:#2563eb;text-decoration:underline;">{{.T.OpenPanel}}</a></p>
{{- end}}

<h2 style="margin:24px 0 8px 0;font-size:16px;line-height:24px;color:#111827;">{{.T.Availability}}</h2>
{{- if .Availability}}
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="width:100%;border-collapse:collapse;font-size:13px;line-height:20px;">
<tr><th style="text-align:left;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Device}}</th><th style="text-align:right;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Availability}}</th></tr>
{{- range .Availability}}
<tr><td style="text-align:left;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Name}}</td>{{if .Low}}<td style="text-align:right;padding:6px 8px;border-bottom:1px solid #f3f4f6;color:#b91c1c;font-weight:600;">{{.Pct}}</td>{{else}}<td style="text-align:right;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Pct}}</td>{{end}}</tr>
{{- end}}
</table>
{{- else}}
<p style="margin:0;font-size:13px;line-height:20px;color:#6b7280;">{{.T.AvailabilityNone}}</p>
{{- end}}

<h2 style="margin:24px 0 8px 0;font-size:16px;line-height:24px;color:#111827;">{{.T.Alerts}}</h2>
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="width:100%;border-collapse:collapse;font-size:13px;line-height:20px;">
<tr><th style="text-align:left;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Total}}</th><th style="text-align:left;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Critical}}</th><th style="text-align:left;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Warning}}</th><th style="text-align:left;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Info}}</th></tr>
<tr><td style="text-align:left;padding:6px 8px;border-bottom:1px solid #f3f4f6;font-weight:600;">{{.Alerts.Total}}</td><td style="text-align:left;padding:6px 8px;border-bottom:1px solid #f3f4f6;color:#b91c1c;">{{.Alerts.Critical}}</td><td style="text-align:left;padding:6px 8px;border-bottom:1px solid #f3f4f6;color:#b45309;">{{.Alerts.Warning}}</td><td style="text-align:left;padding:6px 8px;border-bottom:1px solid #f3f4f6;color:#1d4ed8;">{{.Alerts.Info}}</td></tr>
</table>
{{- if .TopDevices}}
<p style="margin:12px 0 4px 0;font-size:13px;line-height:20px;font-weight:600;">{{.T.TopDevices}}</p>
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="width:100%;border-collapse:collapse;font-size:13px;line-height:20px;">
<tr><th style="text-align:left;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Device}}</th><th style="text-align:right;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Total}}</th><th style="text-align:right;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Critical}}</th><th style="text-align:right;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Warning}}</th><th style="text-align:right;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Info}}</th></tr>
{{- range .TopDevices}}
<tr><td style="text-align:left;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Name}}</td><td style="text-align:right;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Total}}</td><td style="text-align:right;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Critical}}</td><td style="text-align:right;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Warning}}</td><td style="text-align:right;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Info}}</td></tr>
{{- end}}
</table>
{{- else}}
<p style="margin:12px 0 0 0;font-size:13px;line-height:20px;color:#6b7280;">{{.T.NoAlerts}}</p>
{{- end}}

<h2 style="margin:24px 0 8px 0;font-size:16px;line-height:24px;color:#111827;">{{.T.Resources}}</h2>
{{- if .Resources}}
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="width:100%;border-collapse:collapse;font-size:12px;line-height:18px;">
<tr><th style="text-align:left;padding:6px 4px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Device}}</th><th colspan="3" style="text-align:center;padding:6px 4px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.CPU}}</th><th colspan="3" style="text-align:center;padding:6px 4px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Mem}}</th><th colspan="3" style="text-align:center;padding:6px 4px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Disk}}</th></tr>
<tr><th style="padding:0 4px 6px 4px;border-bottom:1px solid #e5e7eb;"></th>
{{- range $i := .ResourceColumns}}<th style="text-align:right;padding:0 4px 6px 4px;border-bottom:1px solid #e5e7eb;color:#9ca3af;font-weight:400;">{{$i}}</th>{{end}}</tr>
{{- range .Resources}}
<tr><td style="text-align:left;padding:6px 4px;border-bottom:1px solid #f3f4f6;">{{.Name}}</td><td style="text-align:right;padding:6px 4px;border-bottom:1px solid #f3f4f6;">{{.CPUAvg}}</td><td style="text-align:right;padding:6px 4px;border-bottom:1px solid #f3f4f6;">{{.CPUPeak}}</td><td style="text-align:right;padding:6px 4px;border-bottom:1px solid #f3f4f6;color:#6b7280;">{{.CPUChange}}</td><td style="text-align:right;padding:6px 4px;border-bottom:1px solid #f3f4f6;">{{.MemAvg}}</td><td style="text-align:right;padding:6px 4px;border-bottom:1px solid #f3f4f6;">{{.MemPeak}}</td><td style="text-align:right;padding:6px 4px;border-bottom:1px solid #f3f4f6;color:#6b7280;">{{.MemChange}}</td><td style="text-align:right;padding:6px 4px;border-bottom:1px solid #f3f4f6;">{{.DiskAvg}}</td><td style="text-align:right;padding:6px 4px;border-bottom:1px solid #f3f4f6;">{{.DiskPeak}}</td><td style="text-align:right;padding:6px 4px;border-bottom:1px solid #f3f4f6;color:#6b7280;">{{.DiskChange}}</td></tr>
{{- end}}
</table>
<p style="margin:8px 0 0 0;font-size:12px;line-height:18px;color:#6b7280;">{{.T.ResourcesNote}}</p>
{{- else}}
<p style="margin:0;font-size:13px;line-height:20px;color:#6b7280;">{{.T.None}}</p>
{{- end}}

<h2 style="margin:24px 0 8px 0;font-size:16px;line-height:24px;color:#111827;">{{.T.Forecasts}}</h2>
{{- if .Forecasts}}
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="width:100%;border-collapse:collapse;font-size:13px;line-height:20px;">
<tr><th style="text-align:left;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Device}}</th><th style="text-align:left;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Mount}}</th><th style="text-align:right;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.DaysLeft}}</th></tr>
{{- range .Forecasts}}
<tr><td style="text-align:left;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Name}}</td><td style="text-align:left;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Mount}}</td><td style="text-align:right;padding:6px 8px;border-bottom:1px solid #f3f4f6;color:#b91c1c;font-weight:600;">{{.Days}}</td></tr>
{{- end}}
</table>
{{- else}}
<p style="margin:0;font-size:13px;line-height:20px;color:#6b7280;">{{.T.None}}</p>
{{- end}}

<h2 style="margin:24px 0 8px 0;font-size:16px;line-height:24px;color:#111827;">{{.T.Expiring}}</h2>
{{- if .Expiring}}
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="width:100%;border-collapse:collapse;font-size:13px;line-height:20px;">
<tr><th style="text-align:left;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Name}}</th><th style="text-align:left;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Kind}}</th><th style="text-align:left;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Device}}</th><th style="text-align:right;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.DaysLeft}}</th></tr>
{{- range .Expiring}}
<tr><td style="text-align:left;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Name}}</td><td style="text-align:left;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Kind}}</td><td style="text-align:left;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Device}}</td><td style="text-align:right;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Days}}</td></tr>
{{- end}}
</table>
{{- else}}
<p style="margin:0;font-size:13px;line-height:20px;color:#6b7280;">{{.T.None}}</p>
{{- end}}

<h2 style="margin:24px 0 8px 0;font-size:16px;line-height:24px;color:#111827;">{{.T.Traffic}}</h2>
{{- if .Traffic}}
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="width:100%;border-collapse:collapse;font-size:13px;line-height:20px;">
<tr><th style="text-align:left;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Device}}</th><th style="text-align:left;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.CycleStart}}</th><th style="text-align:right;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Used}}</th><th style="text-align:right;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Quota}}</th><th style="text-align:right;padding:6px 8px;border-bottom:1px solid #e5e7eb;color:#6b7280;font-weight:600;">{{.T.Share}}</th></tr>
{{- range .Traffic}}
<tr><td style="text-align:left;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Name}}</td><td style="text-align:left;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Cycle}}</td><td style="text-align:right;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Used}}</td><td style="text-align:right;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Quota}}</td><td style="text-align:right;padding:6px 8px;border-bottom:1px solid #f3f4f6;">{{.Share}}</td></tr>
{{- end}}
</table>
{{- else}}
<p style="margin:0;font-size:13px;line-height:20px;color:#6b7280;">{{.T.None}}</p>
{{- end}}
</td></tr>
</table>
<p style="margin:12px 0 0 0;font-size:12px;line-height:18px;color:#9ca3af;">{{.Footer}}</p>
</td></tr>
</table>
</body>
</html>
`))

// ResourceColumns are the sub-headings under CPU, memory and disk.
func (p page) ResourceColumns() []string {
	t := p.T
	return []string{t.Avg, t.Peak, t.Change, t.Avg, t.Peak, t.Change, t.Avg, t.Peak, t.Change}
}
```

- [ ] **Step 6: 生成并审阅金样**

Run: `go test -tags nowebui ./hub/report/ -run TestRenderGolden -update -v`
Expected: `--- PASS: TestRenderGolden/en`、`--- PASS: TestRenderGolden/zh-CN`，并生成两个文件。

审阅（金样一旦提交就是约定，后续改动都会让测试失败）：用浏览器打开两个文件，逐条确认——
1. 标题 `Weekly report: Weekly ops (2027-02-22 – 2027-02-28)` / `周报：Weekly ops（2027-02-22 – 2027-02-28）`；副标题 `2027-02-22 – 2027-02-28 (UTC) · All devices` / `…（UTC） · 全部设备`。
2. 摘要五行与 `TestRenderText` 的期望完全一致；其下是链接「Open this report in the panel」/「在面板中查看此报告」。
3. 可用率表两行：web-1 `96.43%`（红色加粗，低于 99%）、db-1 `100.00%`。
4. 告警：合计 5、严重 1、警告 3、提示 1；前 5 表 web-1（3/1/2/0）、db-1（1/0/0/1）。
5. 资源表：db-1 `— — — | — — — | 88.5% 90.0% —`；web-1 `25.0% 50.0% +5.0 | 33.4% 36.0% — | 81.0% 90.0% +2.0`；表下有「Disk is the fullest mount point…」说明。
6. 预测：db-1 `/var` `10.0 days` / `10.0 天`。
7. 到期：example.com（Domain / 域名，设备列为 Hub / 服务端）`3.0 days`、edge cert `5.0 days`、db cert `12.3 days`。
8. 流量：db-1、周期开始 `2027-03-01`、已用 `400.0 GiB`、额度 `1.0 TiB`、占比 `39.1%`。
9. 页脚 `Generated by OmniViewPlus at 2027-03-01 09:00 UTC.` / `由 OmniViewPlus 生成于 2027-03-01 09:00 UTC。`
10. 用 `grep -c '<img\|<style\|<script\|src=' hub/report/testdata/*.golden.html` 确认两个文件都输出 `0`。

任何一条不符：改代码，删掉两个金样，重新执行本步。

- [ ] **Step 7: 运行，确认通过**

Run: `go test -tags nowebui ./hub/report/ -v`
Expected: Task 8–10 的全部测试 PASS（不带 `-update`）。

- [ ] **Step 8: 提交**

```bash
git add hub/report/locale.go hub/report/format.go hub/report/render.go hub/report/format_test.go hub/report/render_test.go hub/report/testdata
git commit -m "feat(report): render reports as inline-styled HTML email and plain-text summary"
```

---

### Task 11: 通知支持报告（`Message.HTML`、事件 `report`、多部分邮件）

**Files:**
- Modify: `hub/notify/notify.go`（事件常量块、`Message` 结构体）
- Modify: `hub/notify/format.go`（`Subject`）
- Modify: `hub/notify/dispatcher.go`（`Send`）
- Modify: `hub/notify/email.go`（`buildEmail` 与 import）
- Test: `hub/notify/report_test.go`

**Interfaces:**
- Consumes（第 1 期计划 5，位置见 Task 0 的 **L5**）：`notify.Message{Event, Severity, Title, Body, Device, URL string; At time.Time}`（第 4 期计划 1 可能已加 `AlertID`）；事件常量 `EventFired`、`EventResolved`、`EventRepeat`、`EventTest`、`EventSecurity`；`(Message).Subject()`、`(Message).Details()`、`(Message).Text()`（`Subject + "\n" + Details`，`URL` 非空时再加一行）；`(*Dispatcher).Send(channelIDs []int64, msg Message)`；`buildEmail(c emailConfig, msg Message) []byte`（`emailConfig{Host, Port, Username, Password, From, To, TLS}`）；测试辅助 `newDispEnv(t) *dispEnv`（字段 `d *Dispatcher`、`fake *fakeChannel`）、`(*dispEnv).addChannel(name string, enabled bool, minSeverity string) int64`、`fakeChannel.calls chan fakeCall`（`fakeCall{Name string; Msg Message}`）、`recv[T](t, ch) T`。
- Produces:
  - `const EventReport = "report"`；`Message.HTML string`（可选的 HTML 正文，只有邮件渠道使用）。
  - `Subject()` 对 `EventReport` 直接返回 `Title`（报告标题里已有「周报」「Weekly report」字样，不再加英文方括号标签）；其他事件不变。
  - `Send` 对 `EventReport` 与 `EventSecurity` 一样**不按渠道的最低级别过滤**（报告的级别是 `info`，否则设置为「只收严重」的渠道永远收不到报告）。
  - `buildEmail`：`msg.HTML` 非空时生成 `multipart/alternative`（先纯文本 `msg.Text()`，后 `text/html`，两部分都用 quoted-printable）；`msg.HTML` 为空时与原来逐字节相同。
  - 其他渠道（Webhook、Telegram、飞书、企业微信、钉钉、Bark 等）不改：它们照旧发送 `msg.Text()`，即「标题 + 摘要 + 面板链接」，这正是规格要求的「精简文本摘要并附面板中的报告链接」。

- [ ] **Step 1: 写失败的测试**

写入 `hub/notify/report_test.go`：

```go
package notify

import (
	"bytes"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"
	"time"
)

func TestReportSubjectIsTheTitle(t *testing.T) {
	m := Message{Event: EventReport, Severity: "info", Title: "Weekly report: ops (2027-02-22 – 2027-02-28)"}
	if got := m.Subject(); got != m.Title {
		t.Fatalf("report subject = %q, want the title", got)
	}
	if got := (Message{Event: EventFired, Severity: "warning", Title: "x"}).Subject(); got != "[WARNING] x" {
		t.Fatalf("alert subject changed: %q", got)
	}
}

func reportMessage() Message {
	return Message{
		Event: EventReport, Severity: "info", Title: "周报：ops（2027-02-22 – 2027-02-28）",
		Body: "设备数：3 · 全部设备\n告警：5 次", URL: "https://ovp.example.com/settings/reports/1/history?period=1803254400000",
		HTML: `<!DOCTYPE html><html lang="zh-CN"><body style="margin:0;"><p style="color:#111827;">周报 – a line that is long enough to need a soft line break in quoted-printable encoding, which wraps at 76 characters</p></body></html>`,
		At:   time.Date(2027, 3, 1, 9, 0, 0, 0, time.UTC),
	}
}

func TestBuildEmailMultipartAlternative(t *testing.T) {
	c := emailConfig{From: "ovp@example.com", To: []string{"ops@example.com", "boss@example.com"}}
	msg := reportMessage()
	raw := buildEmail(c, msg)

	if bytes.Contains(bytes.ReplaceAll(raw, []byte("\r\n"), nil), []byte("\n")) {
		t.Fatal("the message has a bare LF line ending")
	}
	m, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
	if err != nil || subject != msg.Title {
		t.Fatalf("subject = %q (%v)", subject, err)
	}
	mediaType, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/alternative" || params["boundary"] == "" {
		t.Fatalf("content type = %q (%v)", m.Header.Get("Content-Type"), err)
	}

	mr := multipart.NewReader(m.Body, params["boundary"])
	want := []struct{ contentType, body string }{
		{"text/plain; charset=utf-8", msg.Text()},
		{"text/html; charset=utf-8", msg.HTML},
	}
	for i, w := range want {
		p, err := mr.NextPart() // decodes quoted-printable transparently
		if err != nil {
			t.Fatalf("part %d: %v", i, err)
		}
		if got := p.Header.Get("Content-Type"); got != w.contentType {
			t.Errorf("part %d content type = %q", i, got)
		}
		body, err := io.ReadAll(p)
		if err != nil {
			t.Fatal(err)
		}
		// Quoted-printable text mode writes line breaks as CRLF.
		if got := strings.ReplaceAll(string(body), "\r\n", "\n"); got != w.body {
			t.Errorf("part %d body =\n%q\nwant\n%q", i, got, w.body)
		}
	}
	if _, err := mr.NextPart(); err != io.EOF {
		t.Fatalf("a third part or a broken end: %v", err)
	}
}

func TestBuildEmailWithoutHTMLIsPlainText(t *testing.T) {
	msg := reportMessage()
	msg.HTML = ""
	raw := string(buildEmail(emailConfig{From: "ovp@example.com", To: []string{"ops@example.com"}}, msg))
	if !strings.Contains(raw, "\r\nContent-Type: text/plain; charset=utf-8\r\n") || strings.Contains(raw, "multipart") {
		t.Fatalf("plain message:\n%s", raw)
	}
}

func TestReportBypassesMinSeverity(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")
	b := e.addChannel("b", true, "critical")
	e.addChannel("c", false, "info") // disabled: never receives anything

	e.d.Send(nil, Message{Event: EventReport, Severity: "info", Title: "Weekly report", HTML: "<p>x</p>"})
	seen := map[string]Message{}
	for i := 0; i < 2; i++ {
		call := recv(t, e.fake.calls)
		seen[call.Name] = call.Msg
	}
	for _, name := range []string{"a", "b"} {
		if m, ok := seen[name]; !ok || m.Event != EventReport || m.HTML != "<p>x</p>" {
			t.Fatalf("channel %s: %+v (present=%v)", name, m, ok)
		}
	}

	// An info alert still respects min_severity: b gets only the report sent after it.
	e.d.Send([]int64{a, b}, Message{Event: EventFired, Severity: "info", Title: "disk"})
	e.d.Send([]int64{b}, Message{Event: EventReport, Severity: "info", Title: "Monthly report"})
	for i := 0; i < 2; i++ {
		call := recv(t, e.fake.calls)
		if call.Name == "b" && call.Msg.Event != EventReport {
			t.Fatalf("channel b (min critical) received an info alert: %+v", call.Msg)
		}
	}
}
```

`TestReportBypassesMinSeverity` 用到的 `newDispEnv`、`addChannel`、`recv` 是第 1 期计划 5 的测试辅助（同一个包）。

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/notify/ -run 'TestReport|TestBuildEmail' -v`
Expected: 编译失败，`undefined: EventReport`、`unknown field HTML in struct literal of type Message`。

- [ ] **Step 3: 事件常量与 `Message`**

在 `hub/notify/notify.go` 中，把事件常量块与 `Message` 结构体整体替换为下面的内容。若第 4 期计划 1 已经给 `Message` 加了 `AlertID` 字段（`grep -n AlertID hub/notify/notify.go` 有输出），把那一行原样保留在 `URL` 之后。

```go
// Message events.
const (
	EventFired    = "fired"
	EventResolved = "resolved"
	EventRepeat   = "repeat"
	EventTest     = "test"
	EventSecurity = "security"
	EventReport   = "report"
)

// Message is one notification, independent of any channel format.
type Message struct {
	Event    string // fired | resolved | repeat | test | security | report
	Severity string
	Title    string
	Body     string // plain text, may span lines
	Device   string
	URL      string // link into the panel; empty when public_url is empty
	HTML     string // optional HTML body; only the email channel uses it (reports)
	At       time.Time
}
```

- [ ] **Step 4: `Subject`**

在 `hub/notify/format.go` 中把 `Subject` 整体替换为：

```go
// Subject is the one-line headline: a bracketed tag followed by the title.
// Reports carry their own wording in the title and get no tag.
func (m Message) Subject() string {
	var tag string
	switch m.Event {
	case EventReport:
		return m.Title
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
```

- [ ] **Step 5: `Send` 不过滤报告**

在 `hub/notify/dispatcher.go` 中把 `Send` 整体替换为（与第 1 期相比只改了最低级别判断那一行）：

```go
// Send queues msg for the given channels; an empty list means every enabled
// channel. It never blocks on the network. Security events and reports go
// out regardless of a channel's minimum severity.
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
		if msg.Event != EventSecurity && msg.Event != EventReport && !SeverityAtLeast(msg.Severity, c.MinSeverity) {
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
```

若实际的 `Send` 与第 1 期计划 5 的原文不同（第 2 期或第 4 期改过），保留那些改动，只把 `if msg.Event != EventSecurity && !SeverityAtLeast(...)` 这一个条件改成上面的样子。

- [ ] **Step 6: 多部分邮件**

在 `hub/notify/email.go` 的 import 块中加入 `"mime/multipart"` 与 `"net/textproto"`（`bytes`、`mime`、`mime/quotedprintable`、`strings`、`time` 已在），并把 `buildEmail` 整体替换为：

```go
// buildEmail renders the RFC 5322 message with CRLF line endings. A message
// with HTML (reports) becomes multipart/alternative: the plain text first,
// then the HTML, so that clients without HTML support show the text.
func buildEmail(c emailConfig, msg Message) []byte {
	var b bytes.Buffer
	header := func(k, v string) { b.WriteString(k + ": " + v + "\r\n") }
	subject := strings.NewReplacer("\r", " ", "\n", " ").Replace(msg.Subject())
	header("From", c.From)
	header("To", strings.Join(c.To, ", "))
	header("Subject", mime.QEncoding.Encode("utf-8", subject))
	header("Date", msg.At.UTC().Format(time.RFC1123Z))
	header("MIME-Version", "1.0")
	if msg.HTML == "" {
		header("Content-Type", "text/plain; charset=utf-8")
		header("Content-Transfer-Encoding", "quoted-printable")
		b.WriteString("\r\n")
		qp := quotedprintable.NewWriter(&b)
		_, _ = qp.Write([]byte(msg.Text()))
		_ = qp.Close()
		b.WriteString("\r\n")
		return b.Bytes()
	}

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	header("Content-Type", mime.FormatMediaType("multipart/alternative", map[string]string{"boundary": mw.Boundary()}))
	b.WriteString("\r\n")
	for _, part := range []struct{ contentType, content string }{
		{"text/plain; charset=utf-8", msg.Text()},
		{"text/html; charset=utf-8", msg.HTML},
	} {
		w, _ := mw.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {part.contentType},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		qp := quotedprintable.NewWriter(w)
		_, _ = qp.Write([]byte(part.content))
		_ = qp.Close()
	}
	_ = mw.Close()
	b.Write(body.Bytes())
	return b.Bytes()
}
```

`multipart.Writer` 生成随机分隔串并一律用 CRLF；quoted-printable 写入器的文本模式也把换行写成 CRLF，所以整封邮件没有裸 LF（测试检查这一点）。

- [ ] **Step 7: 运行，确认通过**

Run: `go test -tags nowebui ./hub/notify/ -v`
Expected: 新增的 `TestReportSubjectIsTheTitle`、`TestBuildEmailMultipartAlternative`、`TestBuildEmailWithoutHTMLIsPlainText`、`TestReportBypassesMinSeverity` 与第 1、2 期的全部通知测试 PASS（第 1 期断言纯文本邮件格式的测试不受影响，因为没有 `HTML` 时输出不变）。

Run: `go build -tags nowebui ./... && go test -tags nowebui ./hub/...`
Expected: 全部 `ok`。

- [ ] **Step 8: 提交**

```bash
git add hub/notify/notify.go hub/notify/format.go hub/notify/dispatcher.go hub/notify/email.go hub/notify/report_test.go
git commit -m "feat(notify): deliver reports as multipart email and bypass min severity for them"
```

---

### Task 12: 报告服务（生成、入历史、投递、每分钟调度、补发）

**Files:**
- Create: `hub/report/service.go`
- Test: `hub/report/service_test.go`

**Interfaces:**
- Consumes:
  - Task 7：`(*store.Store).ListReports`、`GetReport`、`CreateReport`、`UpdateReport`、`SetReportSent(ctx, id, atMS int64) error`、`SaveReportDoc(ctx, reportID, periodStart int64, doc string) error`、`ListReportDocs(ctx, reportID int64) ([]store.ReportDoc, error)`、`store.ErrNotFound`。
  - Task 8：`ScheduleOf(r *store.Report) (Schedule, error)`、`(Schedule).LastDue(now) time.Time`、`(Schedule).PeriodBefore(at) Period`；测试辅助 `mustLoc(t, name) *time.Location`（`schedule_test.go`）。
  - Task 9：`Build(ctx, st, r, p, now) (*Doc, error)`；测试辅助 `openStore`、`seedFixture`、`fixture`、`hourMS`。
  - Task 10：`Render(doc *Doc, panelURL string) (Rendered, error)`。
  - Task 11：`notify.Message`（含 `HTML`）、`notify.EventReport`。`*notify.Dispatcher` 的 `Send(channelIDs []int64, msg notify.Message)` 满足下面的 `Sender` 接口。
  - `internal/clock`：`Clock{Now(); NewTicker(d) Ticker; After(d)}`、`Ticker{C(); Stop()}`、`clock.NewFake(start) *clock.Fake`、`(*Fake).Advance(d)`、`(*Fake).BlockUntil(n int)`（阻塞到有 n 个 `After`/`Ticker` 等待者）。
- Produces（包 `report`）：
  - `const CatchUp = 6 * time.Hour`
  - `type Sender interface{ Send(channelIDs []int64, msg notify.Message) }`
  - `type Service struct{ st *store.Store; send Sender; clk clock.Clock; publicURL string; mu sync.Mutex }`（Task 13 的路由是 `Service` 的方法，直接用这些字段）
  - `func NewService(st *store.Store, send Sender, clk clock.Clock, publicURL string) *Service`
  - `func (s *Service) Tick(ctx context.Context)`、`func (s *Service) SendNow(ctx context.Context, id int64) (*Doc, error)`（报告不存在时返回 `store.ErrNotFound`）、`func (s *Service) Run(ctx context.Context)`（可直接交给 `a.background`）
  - 包内：`func decide(r *store.Report, s Schedule, now time.Time) (due time.Time, send bool)`、`func (s *Service) panelURL(reportID, periodStart int64) string`、`func (s *Service) prepare(ctx, r, p, now) (*Doc, notify.Message, error)`
  - 测试辅助（`service_test.go`）：`type sentMsg struct{ ids []int64; msg notify.Message }`、`type fakeSender struct{ ch chan sentMsg }`、`newFakeSender()`、`(*fakeSender).none(t)`、`(*fakeSender).one(t) sentMsg`。

行为（D 部分定义 3、4，加上两条本计划的细化）：

- 每分钟一次（`Run` 启动时先立刻检查一次——停机后错过的报告就是这一次补发的）。对每个启用的报告：`due = LastDue(now)`；`ref = max(created_at, last_sent_at)`；`due <= ref` 不发；`now − due > 6 小时` 不发（恰好 6 小时仍发）；**`last_sent_at` 所在时刻的 `PeriodBefore` 与 `due` 的 `PeriodBefore` 是同一个周期时不发**（细化 1：同一周期里改了发送时刻不会再发一次；夏令时回拨时同一本地时刻出现两次也只发一次）。
- 定时发送覆盖的周期是 `PeriodBefore(due)`，不是 `PeriodBefore(now)`：补发时 `now` 可能已经跨进下一个周期。
- 顺序：生成并写入历史（`SaveReportDoc`，同一周期覆盖）→ `SetReportSent(now)` → 投递。生成失败时记日志、不记 `last_sent_at`，下一分钟重试，直到超出 6 小时补发窗口；记录 `last_sent_at` 失败时不投递（下一分钟重试）。进程恰好在记录之后、投递之前崩溃，会丢一份报告而不是重复发送（细化 2）。
- 「立即发送」生成 `PeriodBefore(now)`（最近一个完整周期），写入历史并投递，不改 `last_sent_at`；报告停用时也可以立即发送。
- 消息：`Event = report`，`Severity = info`，`Title`、`Body`、`HTML` 取自 `Render`，`URL` 为 `<public_url>/settings/reports/<id>/history?period=<period_start>`（`public_url` 为空时 `URL` 为空、HTML 里也没有链接），`At = now`，渠道为报告的 `channel_ids`（空表示全部启用渠道，与告警规则一致）。
- `Tick` 与 `SendNow` 由 `s.mu` 串行化。

- [ ] **Step 1: 写失败的测试**

写入 `hub/report/service_test.go`：

```go
package report

import (
	"context"
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

func TestDecide(t *testing.T) {
	const (
		slot     = int64(1803862800000) // Monday 2027-03-01 09:00 Asia/Shanghai (01:00 UTC)
		lastWeek = slot - 7*24*hourMS
		minute   = int64(60_000)
	)
	i64 := func(v int64) *int64 { return &v }
	cases := []struct {
		name      string
		s         Schedule
		tz        string
		created   int64
		lastSent  *int64
		now       int64
		wantSend  bool
		wantDueMS int64
	}{
		{"on time", Schedule{Period: "weekly", Weekday: 1, Minute: 540}, "Asia/Shanghai", 0, nil, slot, true, slot},
		{"a minute early: last week's slot is too old", Schedule{Period: "weekly", Weekday: 1, Minute: 540}, "Asia/Shanghai", 0, nil, slot - minute, false, lastWeek},
		{"created after the slot", Schedule{Period: "weekly", Weekday: 1, Minute: 540}, "Asia/Shanghai", slot + 1, nil, slot + 2*minute, false, slot},
		{"already sent", Schedule{Period: "weekly", Weekday: 1, Minute: 540}, "Asia/Shanghai", 0, i64(slot + 30_000), slot + 5*minute, false, slot},
		{"sent last week", Schedule{Period: "weekly", Weekday: 1, Minute: 540}, "Asia/Shanghai", 0, i64(lastWeek + 10_000), slot, true, slot},
		{"catch-up after 5h59m", Schedule{Period: "weekly", Weekday: 1, Minute: 540}, "Asia/Shanghai", 0, i64(lastWeek), slot + 359*minute, true, slot},
		{"catch-up after exactly 6h", Schedule{Period: "weekly", Weekday: 1, Minute: 540}, "Asia/Shanghai", 0, i64(lastWeek), slot + 360*minute, true, slot},
		{"skipped after 6h01m", Schedule{Period: "weekly", Weekday: 1, Minute: 540}, "Asia/Shanghai", 0, i64(lastWeek), slot + 361*minute, false, slot},
		// Sent at 09:00, then the schedule was moved to 10:00 the same Monday:
		// the 10:00 slot covers the same week and is not sent again.
		{"schedule moved within the period", Schedule{Period: "weekly", Weekday: 1, Minute: 600}, "Asia/Shanghai", 0, i64(slot), slot + 60*minute, false, slot + 60*minute},
		// New York, Sundays 02:30: on 2027-03-14 the slot moves to 03:30 EDT.
		{"spring gap", Schedule{Period: "weekly", Weekday: 7, Minute: 150}, "America/New_York", 0, nil, 1805009400000, true, 1805009400000},
		// New York, Sundays 01:30 on 2027-11-07: sent at the first 01:30, not again at the second.
		{"autumn overlap", Schedule{Period: "weekly", Weekday: 7, Minute: 90}, "America/New_York", 0, i64(1825565400000), 1825569000000, false, 1825565400000},
		{"monthly on the 28th", Schedule{Period: "monthly", Day: 28, Minute: 540}, "America/New_York", 0, nil, 1803823200000, true, 1803823200000},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.s.Loc = mustLoc(t, c.tz)
			r := &store.Report{CreatedAt: c.created, LastSentAt: c.lastSent}
			due, send := decide(r, c.s, time.UnixMilli(c.now))
			if send != c.wantSend || due.UnixMilli() != c.wantDueMS {
				t.Fatalf("decide = (%d, %v), want (%d, %v)", due.UnixMilli(), send, c.wantDueMS, c.wantSend)
			}
		})
	}
}

type sentMsg struct {
	ids []int64
	msg notify.Message
}

// fakeSender records deliveries. Tick and SendNow call Send synchronously,
// so after they return every message is already in the channel.
type fakeSender struct{ ch chan sentMsg }

func newFakeSender() *fakeSender { return &fakeSender{ch: make(chan sentMsg, 16)} }

func (f *fakeSender) Send(ids []int64, msg notify.Message) { f.ch <- sentMsg{ids, msg} }

func (f *fakeSender) none(t *testing.T) {
	t.Helper()
	select {
	case m := <-f.ch:
		t.Fatalf("unexpected message: %+v", m.msg.Title)
	default:
	}
}

func (f *fakeSender) one(t *testing.T) sentMsg {
	t.Helper()
	select {
	case m := <-f.ch:
		return m
	case <-time.After(5 * time.Second):
		t.Fatal("no message was sent")
		return sentMsg{}
	}
}

// schedEnv is a store with the fixture data, one weekly report (Mondays
// 09:00 UTC, zh-CN, channels 4 and 2) and a service on a fake clock.
type schedEnv struct {
	st   *store.Store
	f    fixture
	clk  *clock.Fake
	out  *fakeSender
	svc  *Service
	id   int64
	slot time.Time // Monday 2027-03-01 09:00 UTC
}

func newSchedEnv(t *testing.T) *schedEnv {
	t.Helper()
	st := openStore(t)
	f := seedFixture(t, st)
	e := &schedEnv{st: st, f: f, out: newFakeSender(), slot: f.now}
	e.clk = clock.NewFake(e.slot.Add(-time.Minute))
	e.svc = NewService(st, e.out, e.clk, "https://ovp.example.com/")
	id, err := st.CreateReport(context.Background(), &store.Report{Name: "Weekly ops", Period: "weekly", SendWeekday: 1,
		SendDay: 1, SendMinute: 540, TZ: "UTC", ScopeType: "global", ChannelIDs: []int64{4, 2}, Locale: "zh-CN",
		Enabled: true, CreatedAt: f.end - 14*24*hourMS})
	if err != nil {
		t.Fatal(err)
	}
	e.id = id
	return e
}

func (e *schedEnv) lastSent(t *testing.T) *int64 {
	t.Helper()
	r, err := e.st.GetReport(context.Background(), e.id)
	if err != nil {
		t.Fatal(err)
	}
	return r.LastSentAt
}

func TestTickSendsOnSchedule(t *testing.T) {
	e := newSchedEnv(t)
	ctx := context.Background()

	e.svc.Tick(ctx) // 08:59
	e.out.none(t)

	e.clk.Advance(time.Minute) // 09:00
	e.svc.Tick(ctx)
	m := e.out.one(t)
	if !reflect.DeepEqual(m.ids, []int64{4, 2}) {
		t.Errorf("channels = %v", m.ids)
	}
	wantURL := "https://ovp.example.com/settings/reports/" + strconv.FormatInt(e.id, 10) + "/history?period=" + strconv.FormatInt(e.f.start, 10)
	if m.msg.Event != notify.EventReport || m.msg.Severity != "info" || m.msg.URL != wantURL ||
		m.msg.Title != "周报：Weekly ops（2027-02-22 – 2027-02-28）" || !m.msg.At.Equal(e.slot) ||
		!strings.Contains(m.msg.HTML, `<html lang="zh-CN">`) || !strings.HasPrefix(m.msg.Body, "设备数：3") {
		t.Fatalf("message = %+v", m.msg)
	}
	if got := e.lastSent(t); got == nil || *got != e.slot.UnixMilli() {
		t.Fatalf("last_sent_at = %v", got)
	}
	docs, err := e.st.ListReportDocs(ctx, e.id)
	if err != nil || len(docs) != 1 || docs[0].PeriodStart != e.f.start {
		t.Fatalf("history = %+v (%v)", docs, err)
	}
	var doc Doc
	if err := json.Unmarshal([]byte(docs[0].JSON), &doc); err != nil || doc.Alerts.Total != 5 || doc.Locale != "zh-CN" {
		t.Fatalf("stored doc = %+v (%v)", doc, err)
	}

	e.clk.Advance(time.Minute) // 09:01: already sent
	e.svc.Tick(ctx)
	e.out.none(t)
}

func TestTickCatchUpAndSkip(t *testing.T) {
	e := newSchedEnv(t)
	ctx := context.Background()
	e.clk.Advance(time.Minute)
	e.svc.Tick(ctx)
	e.out.one(t)

	// The hub was down over the next Monday 09:00 and comes back at 14:00: sent late.
	e.clk.Advance(7*24*time.Hour + 5*time.Hour)
	e.svc.Tick(ctx)
	m := e.out.one(t)
	if !strings.Contains(m.msg.URL, "period="+strconv.FormatInt(e.f.end, 10)) {
		t.Fatalf("catch-up covers the wrong week: %s", m.msg.URL)
	}
	sentLate := e.clk.Now().UnixMilli()

	// The week after, it comes back at 16:01, seven hours late: skipped for good.
	e.clk.Advance(7*24*time.Hour + 2*time.Hour + time.Minute)
	e.svc.Tick(ctx)
	e.out.none(t)
	if got := e.lastSent(t); got == nil || *got != sentLate {
		t.Fatalf("last_sent_at = %v, want %d", got, sentLate)
	}
	docs, _ := e.st.ListReportDocs(ctx, e.id)
	if len(docs) != 2 {
		t.Fatalf("%d documents in the history, want 2", len(docs))
	}
}

func TestTickSkipsDisabled(t *testing.T) {
	e := newSchedEnv(t)
	r, err := e.st.GetReport(context.Background(), e.id)
	if err != nil {
		t.Fatal(err)
	}
	r.Enabled = false
	if err := e.st.UpdateReport(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	e.clk.Advance(time.Minute)
	e.svc.Tick(context.Background())
	e.out.none(t)
}

func TestSendNowKeepsSchedule(t *testing.T) {
	e := newSchedEnv(t)
	// Saturday 08:59: the last complete week is the one before the fixture week.
	e.clk = clock.NewFake(e.slot.Add(-2*24*time.Hour - time.Minute))
	e.svc = NewService(e.st, e.out, e.clk, "https://ovp.example.com/")
	doc, err := e.svc.SendNow(context.Background(), e.id)
	if err != nil {
		t.Fatal(err)
	}
	if doc.PeriodStart != e.f.prev {
		t.Fatalf("send-now covered [%d, %d), want the week starting %d", doc.PeriodStart, doc.PeriodEnd, e.f.prev)
	}
	e.out.one(t)
	if got := e.lastSent(t); got != nil {
		t.Fatalf("send-now changed last_sent_at to %d", *got)
	}
	// The scheduled send still happens on Monday.
	e.clk.Advance(2*24*time.Hour + time.Minute)
	e.svc.Tick(context.Background())
	e.out.one(t)

	if _, err := e.svc.SendNow(context.Background(), e.id+100); err == nil {
		t.Fatal("send-now of a missing report succeeded")
	}
}

func TestRunChecksEveryMinute(t *testing.T) {
	e := newSchedEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.svc.Run(ctx); close(done) }()

	e.clk.BlockUntil(1) // the first check ran and the ticker is waiting
	e.out.none(t)
	e.clk.Advance(time.Minute)
	e.out.one(t)

	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/report/ -run 'TestDecide|TestTick|TestSendNow|TestRun' -v`
Expected: 编译失败，`undefined: decide`、`undefined: NewService`。

- [ ] **Step 3: 实现**

写入 `hub/report/service.go`：

```go
package report

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// CatchUp is how late a missed scheduled send may still go out (phase 5
// spec, section 5: "within 6 hours after start-up, otherwise skipped").
const CatchUp = 6 * time.Hour

// Sender delivers a notification; *notify.Dispatcher satisfies it.
type Sender interface {
	Send(channelIDs []int64, msg notify.Message)
}

// Service generates, stores, delivers and schedules the periodic reports.
type Service struct {
	st        *store.Store
	send      Sender
	clk       clock.Clock
	publicURL string
	mu        sync.Mutex // one generation at a time: the scheduler and send-now never race on a report
}

// NewService creates the report service. publicURL is the panel's public
// address (config PublicURL); without it messages carry no panel link.
func NewService(st *store.Store, send Sender, clk clock.Clock, publicURL string) *Service {
	return &Service{st: st, send: send, clk: clk, publicURL: strings.TrimRight(publicURL, "/")}
}

// decide reports whether the scheduled send of r is due at now and which
// slot it is for (definition 4 of part D):
//   - due is the latest slot not after now;
//   - nothing is sent when due <= max(created_at, last_sent_at), when the slot is
//     more than CatchUp in the past, or when the period of the slot was already
//     sent by an earlier slot (the schedule was edited in the middle of a period).
func decide(r *store.Report, s Schedule, now time.Time) (due time.Time, send bool) {
	due = s.LastDue(now)
	if due.IsZero() {
		return due, false
	}
	ref := r.CreatedAt
	if r.LastSentAt != nil && *r.LastSentAt > ref {
		ref = *r.LastSentAt
	}
	if due.UnixMilli() <= ref || now.Sub(due) > CatchUp {
		return due, false
	}
	if r.LastSentAt != nil && s.PeriodBefore(time.UnixMilli(*r.LastSentAt)).Start.Equal(s.PeriodBefore(due).Start) {
		return due, false
	}
	return due, true
}

// panelURL links to one stored report in the panel, or "" without a public URL.
func (s *Service) panelURL(reportID, periodStart int64) string {
	if s.publicURL == "" {
		return ""
	}
	return fmt.Sprintf("%s/settings/reports/%d/history?period=%d", s.publicURL, reportID, periodStart)
}

// prepare builds the report of period p, renders it and stores it in the
// history. It returns the document and the message to deliver. The caller
// holds s.mu.
func (s *Service) prepare(ctx context.Context, r *store.Report, p Period, now time.Time) (*Doc, notify.Message, error) {
	doc, err := Build(ctx, s.st, r, p, now)
	if err != nil {
		return nil, notify.Message{}, fmt.Errorf("report %d: build: %w", r.ID, err)
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, notify.Message{}, err
	}
	link := s.panelURL(r.ID, doc.PeriodStart)
	out, err := Render(doc, link)
	if err != nil {
		return nil, notify.Message{}, fmt.Errorf("report %d: render: %w", r.ID, err)
	}
	if err := s.st.SaveReportDoc(ctx, r.ID, doc.PeriodStart, string(raw)); err != nil {
		return nil, notify.Message{}, fmt.Errorf("report %d: save: %w", r.ID, err)
	}
	msg := notify.Message{
		Event: notify.EventReport, Severity: "info", Title: out.Title, Body: out.Text, URL: link, HTML: out.HTML, At: now,
	}
	return doc, msg, nil
}

// Tick runs one scheduling pass: every enabled report whose slot is due is
// generated, recorded as sent and delivered. A report that fails to build is
// logged and retried on the next pass until its catch-up window closes.
func (s *Service) Tick(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clk.Now()
	reports, err := s.st.ListReports(ctx)
	if err != nil {
		slog.Error("report: list reports", "err", err)
		return
	}
	for i := range reports {
		r := &reports[i]
		if !r.Enabled {
			continue
		}
		sch, err := ScheduleOf(r)
		if err != nil {
			slog.Error("report: bad schedule", "report", r.ID, "err", err)
			continue
		}
		due, ok := decide(r, sch, now)
		if !ok {
			continue
		}
		_, msg, err := s.prepare(ctx, r, sch.PeriodBefore(due), now)
		if err != nil {
			slog.Error("report: scheduled report failed", "report", r.ID, "err", err)
			continue // retried next minute until the catch-up window closes
		}
		// Recorded before delivery: a crash between the two loses one report
		// instead of sending it twice.
		if err := s.st.SetReportSent(ctx, r.ID, now.UnixMilli()); err != nil {
			slog.Error("report: record send", "report", r.ID, "err", err)
			continue
		}
		s.send.Send(r.ChannelIDs, msg)
	}
}

// SendNow generates the report of the last complete period and delivers it
// right away. It does not change last_sent_at, so the next scheduled send
// still happens.
func (s *Service) SendNow(ctx context.Context, id int64) (*Doc, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.st.GetReport(ctx, id)
	if err != nil {
		return nil, err
	}
	sch, err := ScheduleOf(r)
	if err != nil {
		return nil, err
	}
	now := s.clk.Now()
	doc, msg, err := s.prepare(ctx, r, sch.PeriodBefore(now), now)
	if err != nil {
		return nil, err
	}
	s.send.Send(r.ChannelIDs, msg)
	return doc, nil
}

// Run checks the schedules once right away (this is what sends the reports
// missed while the hub was down) and then every minute until ctx ends.
func (s *Service) Run(ctx context.Context) {
	s.Tick(ctx)
	t := s.clk.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C():
			s.Tick(ctx)
		}
	}
}
```

- [ ] **Step 4: 运行，确认通过**

Run: `go test -tags nowebui ./hub/report/ -v`
Expected: `TestDecide`（12 个子测试）、`TestTickSendsOnSchedule`、`TestTickCatchUpAndSkip`、`TestTickSkipsDisabled`、`TestSendNowKeepsSchedule`、`TestRunChecksEveryMinute` 与 Task 8–10 的测试全部 PASS。

Run: `go test -tags nowebui -count=20 ./hub/report/ -run 'TestRunChecksEveryMinute|TestTick'`
Expected: `ok`（连跑 20 次确认没有依赖时序的偶发失败；项目以 `CGO_ENABLED=0` 构建，`-race` 需要 cgo，这里不用）。

- [ ] **Step 5: 提交**

```bash
git add hub/report/service.go hub/report/service_test.go
git commit -m "feat(report): schedule reports every minute with a six-hour catch-up window"
```

---

### Task 13: 报告接口、OpenAPI、装配与「数字与面板一致」测试

**Files:**
- Modify: `proto/openapi.yaml`（**先**于基于 `Do` 的测试）
- Create: `hub/report/routes.go`
- Test: `hub/report/routes_test.go`、`hub/report/consistency_test.go`
- Modify: `hub/cmd/ovp-hub/` 中含 `// wire:alert` 的文件（**L6**）

**Interfaces:**
- Consumes:
  - 第 1 期接口层（规格 19、19.3）：`(*api.Server).Handle(pattern string, min auth.Role, h api.HandlerFunc)`（`HandlerFunc` 为 `func(w, r) error`，返回的错误由 `Handle` 渲染）、`api.WriteJSON(w, status, v)`、`api.Error(status int, code, message string) error`、`api.DecodeJSON(r, v) error`（失败时已是 400 错误）、`(*api.Server).Audit(r, action, target string, detail any)`；`auth.RoleViewer/RoleOperator/RoleAdmin`；`(*store.Store).GetDevice(ctx, id) (*store.Device, error)`、`ListChannels(ctx) ([]store.Channel, error)`、`CreateChannel(ctx, *store.Channel) (int64, error)`（`Channel{ID; Name, Type string; ConfigEnc []byte; Enabled bool; MinSeverity string; CreatedAt int64}`）。
  - `hub/hubtest`（只用这些名字）：`hubtest.New(t) *Env`（`Env.Server`、`Env.Store`、`Env.Clock *clock.Fake`）、`(*Env).Do(role, method, path, body) *Response`（按 `proto/openapi.yaml` 校验响应）、`Response{Status, Header, Body}`、`(*Response).ErrorCode()`、`hubtest.Anonymous`、`hubtest.ReadOnly`、`hubtest.StartMS`。表 `audit_log(action, …)`。
  - 第 1 期的 `GET /api/v1/devices/{id}/metrics?metric=&from=&to=`（`MetricsResponse{from, to, series[{device_id, metric, label, points[{ts, avg, max}]}]}`，`to` 闭区间，不传 `label` 即所有标签）与 `GET /api/v1/alerts?state=all&limit=200`（`items[{device_id, key, severity, fired_at, resolved_at, …}]`）。
  - Task 7–12：`store.Report` 及其存储方法；`Locales()`；`Service`（字段 `st`、`send`、`clk`、`publicURL`、`mu`）、`NewService`、`(*Service).SendNow`、`(*Service).Run`；`Doc`；测试辅助 `seedFixture`、`fixture`、`wantGlobal`、`showDoc`、`newFakeSender`、`(*fakeSender).one`。
  - 装配点（**L6**，第 1 期计划 5 写入）：`// wire:alert` 段里的 `disp := notify.NewDispatcher(a.st, a.box, a.clk)`、`a.background(engine.Run)`；可用成员 `a.st`、`a.clk`、`a.api`、`a.cfg.PublicURL`、`a.background(fn func(ctx context.Context))`。
- Produces:
  - `func (s *Service) RegisterRoutes(srv *api.Server)`，六条路由，**全部要求 operator**（规格第 5 节「（operator）」）：

| 路由 | 成功 | 说明 | 审计 |
|---|---|---|---|
| `GET /api/v1/reports` | 200 `ReportList` | 全部报告，按 id；不分页，`next_cursor` 为 `null` | — |
| `POST /api/v1/reports` | 201 `Report` | 校验见下表；`created_at` 为当前时刻 | `report.create` |
| `PUT /api/v1/reports/{id}` | 200 `Report` | 整体替换；`created_at`、`last_sent_at` 保留；不存在 404 | `report.update` |
| `DELETE /api/v1/reports/{id}` | 204 | 连同历史一起删除；不存在 404 | `report.delete` |
| `POST /api/v1/reports/{id}/send-now` | 200 `ReportDoc` | 生成最近一个完整周期并立即投递，写入历史，不改 `last_sent_at`；不存在 404 | `report.send_now` |
| `GET /api/v1/reports/{id}/history` | 200 `ReportHistory` | 最近 12 份，新周期在前；`items` 即存储的文档原样；不存在 404 | — |

  - 请求体校验（失败一律 400 `bad_request`）：

| 字段 | 规则 |
|---|---|
| `name` | 去掉首尾空白后 1–100 字节 |
| `period` | `weekly` 或 `monthly` |
| `send_weekday` | 0 或省略 → 1；否则 1–7 |
| `send_day` | 0 或省略 → 1；否则 1–28 |
| `send_minute` | 省略 → 540；否则 0–1439（0 是合法的午夜，所以用指针区分「省略」） |
| `tz` | 空或省略 → `UTC`；`time.LoadLocation` 能加载且不是 `Local` |
| `scope_type` / `scope_value` | 与告警规则相同：`global` 时值必须为空；`group` 时 1–64 字节；`device` 时是已存在设备的 id（规范化为十进制串） |
| `channel_ids` | 每个 id 都必须是已存在的渠道；省略或空数组表示全部启用渠道 |
| `locale` | 空或省略 → `en`；必须在 `Locales()` 中 |
| `enabled` | 省略 → `true` |

  - OpenAPI：四个路径、标签 `reports`、结构 `Report`、`ReportInput`、`ReportList`、`ReportStat`、`ReportDoc`、`ReportHistory`。
  - `ovp-hub serve` 启动后每分钟检查一次报告计划，六条路由可用。

- [ ] **Step 1: 写 OpenAPI**

在 `proto/openapi.yaml` 中：

1. 若顶层有 `tags:` 列表，在末尾追加一项 `  - name: reports`。
2. 在 `paths:` 的末尾（`components:` 之前）追加：

```yaml
  /api/v1/reports:
    get:
      tags: [reports]
      operationId: listReports
      summary: Periodic reports
      x-min-role: operator
      responses:
        "200":
          description: Reports, ordered by id (never paged; next_cursor is always null).
          content:
            application/json:
              schema: { $ref: "#/components/schemas/ReportList" }
        default: { $ref: "#/components/responses/Error" }
    post:
      tags: [reports]
      operationId: createReport
      summary: Create a weekly or monthly report
      x-min-role: operator
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/ReportInput" }
      responses:
        "201":
          description: Report created.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/Report" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/reports/{id}:
    parameters:
      - $ref: "#/components/parameters/Id"
    put:
      tags: [reports]
      operationId: updateReport
      summary: Replace a report definition (created_at and last_sent_at are kept)
      x-min-role: operator
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/ReportInput" }
      responses:
        "200":
          description: Updated report.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/Report" }
        default: { $ref: "#/components/responses/Error" }
    delete:
      tags: [reports]
      operationId: deleteReport
      summary: Delete a report and its stored history
      x-min-role: operator
      responses:
        "204": { description: Report deleted. }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/reports/{id}/send-now:
    parameters:
      - $ref: "#/components/parameters/Id"
    post:
      tags: [reports]
      operationId: sendReportNow
      summary: Generate the report of the last complete period and send it now
      description: Stores the document in the history (replacing a stored one of the same period). Does not change last_sent_at, so the next scheduled send still happens.
      x-min-role: operator
      responses:
        "200":
          description: The generated report.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/ReportDoc" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/reports/{id}/history:
    parameters:
      - $ref: "#/components/parameters/Id"
    get:
      tags: [reports]
      operationId: getReportHistory
      summary: The last 12 generated reports, newest period first
      x-min-role: operator
      responses:
        "200":
          description: Stored reports (never paged; next_cursor is always null).
          content:
            application/json:
              schema: { $ref: "#/components/schemas/ReportHistory" }
        default: { $ref: "#/components/responses/Error" }
```

3. 在 `components.schemas` 的末尾追加：

```yaml
    Report:
      type: object
      required: [id, name, period, send_weekday, send_day, send_minute, tz, scope_type, scope_value, channel_ids, locale, enabled, last_sent_at, created_at]
      properties:
        id: { type: integer, format: int64 }
        name: { type: string }
        period: { type: string, enum: [weekly, monthly] }
        send_weekday: { type: integer, minimum: 1, maximum: 7, description: Weekly reports, 1 is Monday. }
        send_day: { type: integer, minimum: 1, maximum: 28, description: Monthly reports, day of the month. }
        send_minute: { type: integer, minimum: 0, maximum: 1439, description: Minute of the local day; 540 is 09:00. }
        tz: { type: string, description: IANA time zone name. }
        scope_type: { type: string, enum: [global, group, device] }
        scope_value: { type: string, description: Empty for global, the group name, or the device id. }
        channel_ids:
          type: array
          description: Empty means every enabled channel.
          items: { type: integer, format: int64 }
        locale: { type: string, description: 'A language of hub/report/locale.go: "en" or "zh-CN".' }
        enabled: { type: boolean }
        last_sent_at: { type: integer, format: int64, nullable: true, description: Time of the last scheduled send; send-now does not change it. }
        created_at: { type: integer, format: int64 }

    ReportInput:
      type: object
      required: [name, period, scope_type]
      properties:
        name: { type: string, minLength: 1, maxLength: 100 }
        period: { type: string, enum: [weekly, monthly] }
        send_weekday: { type: integer, minimum: 0, maximum: 7, description: 0 or omitted means 1 (Monday). }
        send_day: { type: integer, minimum: 0, maximum: 28, description: 0 or omitted means 1. }
        send_minute: { type: integer, minimum: 0, maximum: 1439, description: Omitted means 540 (09:00). }
        tz: { type: string, description: IANA time zone name; empty or omitted means UTC. }
        scope_type: { type: string, enum: [global, group, device] }
        scope_value: { type: string }
        channel_ids:
          type: array
          items: { type: integer, format: int64 }
        locale: { type: string, description: '"en" or "zh-CN"; empty or omitted means "en".' }
        enabled: { type: boolean, default: true }

    ReportList:
      type: object
      required: [items, next_cursor]
      properties:
        items:
          type: array
          items: { $ref: "#/components/schemas/Report" }
        next_cursor: { type: string, nullable: true }

    ReportStat:
      type: object
      required: [avg, peak, avg_change, peak_change]
      properties:
        avg: { type: number, nullable: true }
        peak: { type: number, nullable: true }
        avg_change: { type: number, nullable: true, description: Percentage points against the previous period. }
        peak_change: { type: number, nullable: true }

    ReportDoc:
      type: object
      description: One generated report. Every number is computed from the same queries the panel uses for the same period.
      required: [version, report_id, name, period, tz, locale, scope_type, scope_value, scope_name, period_start, period_end, prev_start, generated_at, device_count, availability, alerts, resources, disk_forecasts, expiring, traffic]
      properties:
        version: { type: integer }
        report_id: { type: integer, format: int64 }
        name: { type: string }
        period: { type: string, enum: [weekly, monthly] }
        tz: { type: string }
        locale: { type: string }
        scope_type: { type: string, enum: [global, group, device] }
        scope_value: { type: string }
        scope_name: { type: string, description: Group or device name; empty for the global scope. }
        period_start: { type: integer, format: int64, description: Inclusive, Unix ms. }
        period_end: { type: integer, format: int64, description: Exclusive, Unix ms. }
        prev_start: { type: integer, format: int64, description: Start of the previous period, which ends at period_start. }
        generated_at: { type: integer, format: int64 }
        device_count: { type: integer }
        availability:
          type: array
          description: Lowest first; devices that did not exist during the period are left out.
          items:
            type: object
            required: [device_id, device_name, percent]
            properties:
              device_id: { type: integer, format: int64 }
              device_name: { type: string }
              percent: { type: number }
        alerts:
          type: object
          required: [total, critical, warning, info, top_devices]
          properties:
            total: { type: integer }
            critical: { type: integer }
            warning: { type: integer }
            info: { type: integer }
            top_devices:
              type: array
              maxItems: 5
              items:
                type: object
                required: [device_id, device_name, total, critical, warning, info]
                properties:
                  device_id: { type: integer, format: int64 }
                  device_name: { type: string }
                  total: { type: integer }
                  critical: { type: integer }
                  warning: { type: integer }
                  info: { type: integer }
        resources:
          type: array
          items:
            type: object
            required: [device_id, device_name, cpu, mem, disk]
            properties:
              device_id: { type: integer, format: int64 }
              device_name: { type: string }
              cpu: { $ref: "#/components/schemas/ReportStat" }
              mem: { $ref: "#/components/schemas/ReportStat" }
              disk: { $ref: "#/components/schemas/ReportStat" }
        disk_forecasts:
          type: array
          items:
            type: object
            required: [device_id, device_name, mount, days]
            properties:
              device_id: { type: integer, format: int64 }
              device_name: { type: string }
              mount: { type: string }
              days: { type: number }
        expiring:
          type: array
          items:
            type: object
            required: [probe_id, name, kind, device_id, device_name, days_left]
            properties:
              probe_id: { type: integer, format: int64 }
              name: { type: string }
              kind: { type: string, enum: [tls, domain] }
              device_id: { type: integer, format: int64, description: 0 for probes run by the hub. }
              device_name: { type: string }
              days_left: { type: number }
        traffic:
          type: array
          items:
            type: object
            required: [device_id, device_name, cycle_start, used_bytes, quota_bytes, percent]
            properties:
              device_id: { type: integer, format: int64 }
              device_name: { type: string }
              cycle_start: { type: integer, format: int64 }
              used_bytes: { type: integer, format: int64 }
              quota_bytes: { type: integer, format: int64 }
              percent: { type: number, nullable: true }

    ReportHistory:
      type: object
      required: [items, next_cursor]
      properties:
        items:
          type: array
          maxItems: 12
          items: { $ref: "#/components/schemas/ReportDoc" }
        next_cursor: { type: string, nullable: true }
```

Run: `go test ./proto/`
Expected: `ok`（第 1 期的 `TestOpenAPIIsValid`、`TestOpenAPIOperationConventions` 等检查通过：每个操作有 `operationId`、默认错误响应和 `x-min-role`，属性名全是 snake_case）。

- [ ] **Step 2: 写失败的测试**

写入 `hub/report/routes_test.go`：

```go
package report

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// routeEnv is a hubtest environment with the report routes registered.
type routeEnv struct {
	t   *testing.T
	h   *hubtest.Env
	svc *Service
	out *fakeSender
}

func newRouteEnv(t *testing.T) *routeEnv {
	t.Helper()
	h := hubtest.New(t)
	out := newFakeSender()
	svc := NewService(h.Store, out, h.Clock, "https://ovp.example.com")
	svc.RegisterRoutes(h.Server)
	return &routeEnv{t: t, h: h, svc: svc, out: out}
}

// do sends a request as role; hubtest checks the response against proto/openapi.yaml.
func (e *routeEnv) do(role auth.Role, method, path string, body any) *hubtest.Response {
	e.t.Helper()
	return e.h.Do(role, method, path, body)
}

// decodeAs checks the status and decodes the JSON body.
func decodeAs[T any](t *testing.T, res *hubtest.Response, status int) T {
	t.Helper()
	if res.Status != status {
		t.Fatalf("status %d, want %d; body: %s", res.Status, status, res.Body)
	}
	var v T
	if err := json.Unmarshal(res.Body, &v); err != nil {
		t.Fatalf("decode: %v; body: %s", err, res.Body)
	}
	return v
}

func (e *routeEnv) auditCount(action string) int {
	e.t.Helper()
	var n int
	if err := e.h.Store.Reader().QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = ?`, action).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

// moveClockTo advances the harness clock to at (hubtest starts at StartMS, in 2026).
func (e *routeEnv) moveClockTo(at time.Time) {
	e.t.Helper()
	d := at.Sub(e.h.Clock.Now())
	if d < 0 {
		e.t.Fatalf("cannot move the clock back to %s", at)
	}
	e.h.Clock.Advance(d)
}

func TestReportRoutesCRUD(t *testing.T) {
	e := newRouteEnv(t)
	ctx := context.Background()
	ch, err := e.h.Store.CreateChannel(ctx, &store.Channel{Name: "ops mail", Type: "email", ConfigEnc: []byte("sealed"),
		Enabled: true, MinSeverity: "info", CreatedAt: 1})
	if err != nil {
		t.Fatal(err)
	}
	dev, err := e.h.Store.CreateDevice(ctx, "web-1", "prod", "hash-web-1", "")
	if err != nil {
		t.Fatal(err)
	}

	// Only the required fields: every default of the reports table applies.
	minimal := decodeAs[reportJSON](t, e.do(auth.RoleOperator, http.MethodPost, "/api/v1/reports",
		map[string]any{"name": "  Weekly ops  ", "period": "weekly", "scope_type": "global"}), http.StatusCreated)
	want := reportJSON{ID: minimal.ID, Name: "Weekly ops", Period: "weekly", SendWeekday: 1, SendDay: 1, SendMinute: 540,
		TZ: "UTC", ScopeType: "global", ScopeValue: "", ChannelIDs: []int64{}, Locale: "en", Enabled: true,
		LastSentAt: nil, CreatedAt: hubtest.StartMS}
	if !reflect.DeepEqual(minimal, want) {
		t.Fatalf("created = %+v\nwant      %+v", minimal, want)
	}

	// Every field given; send_minute 0 (midnight) is kept, not replaced by the default.
	full := decodeAs[reportJSON](t, e.do(auth.RoleOperator, http.MethodPost, "/api/v1/reports", map[string]any{
		"name": "Monthly prod", "period": "monthly", "send_weekday": 7, "send_day": 28, "send_minute": 0,
		"tz": "Asia/Shanghai", "scope_type": "group", "scope_value": "prod", "channel_ids": []int64{ch},
		"locale": "zh-CN", "enabled": false,
	}), http.StatusCreated)
	if full.SendWeekday != 7 || full.SendDay != 28 || full.SendMinute != 0 || full.TZ != "Asia/Shanghai" ||
		full.ScopeValue != "prod" || !reflect.DeepEqual(full.ChannelIDs, []int64{ch}) || full.Locale != "zh-CN" || full.Enabled {
		t.Fatalf("full = %+v", full)
	}
	if n := e.auditCount("report.create"); n != 2 {
		t.Fatalf("report.create audited %d times", n)
	}

	res := e.do(auth.RoleOperator, http.MethodGet, "/api/v1/reports", nil)
	list := decodeAs[listJSON[reportJSON]](t, res, http.StatusOK)
	if len(list.Items) != 2 || list.Items[0].ID != minimal.ID || list.Items[1].ID != full.ID {
		t.Fatalf("list = %+v", list.Items)
	}
	if !bytes.Contains(res.Body, []byte(`"next_cursor":null`)) {
		t.Fatalf("next_cursor must be null: %s", res.Body)
	}

	// PUT replaces the definition and keeps created_at.
	e.h.Clock.Advance(time.Hour)
	path := fmt.Sprintf("/api/v1/reports/%d", minimal.ID)
	upd := decodeAs[reportJSON](t, e.do(auth.RoleOperator, http.MethodPut, path, map[string]any{
		"name": "web-1 weekly", "period": "weekly", "send_weekday": 3, "scope_type": "device",
		"scope_value": strconv.FormatInt(dev, 10), "tz": "Europe/Berlin",
	}), http.StatusOK)
	if upd.Name != "web-1 weekly" || upd.SendWeekday != 3 || upd.ScopeType != "device" || upd.TZ != "Europe/Berlin" ||
		upd.CreatedAt != hubtest.StartMS || !upd.Enabled {
		t.Fatalf("updated = %+v", upd)
	}
	if n := e.auditCount("report.update"); n != 1 {
		t.Fatalf("report.update audited %d times", n)
	}
	if res := e.do(auth.RoleOperator, http.MethodPut, "/api/v1/reports/9999", map[string]any{
		"name": "x", "period": "weekly", "scope_type": "global"}); res.Status != http.StatusNotFound || res.ErrorCode() != "not_found" {
		t.Fatalf("PUT unknown: %d %s", res.Status, res.ErrorCode())
	}

	// DELETE.
	delPath := fmt.Sprintf("/api/v1/reports/%d", full.ID)
	if res := e.do(auth.RoleOperator, http.MethodDelete, delPath, nil); res.Status != http.StatusNoContent {
		t.Fatalf("DELETE: %d %s", res.Status, res.Body)
	}
	if res := e.do(auth.RoleOperator, http.MethodDelete, delPath, nil); res.Status != http.StatusNotFound || res.ErrorCode() != "not_found" {
		t.Fatalf("second DELETE: %d %s", res.Status, res.ErrorCode())
	}
	if n := e.auditCount("report.delete"); n != 1 {
		t.Fatalf("report.delete audited %d times", n)
	}
}

func TestReportRoutesValidation(t *testing.T) {
	e := newRouteEnv(t)
	base := func(over map[string]any) map[string]any {
		body := map[string]any{"name": "Weekly ops", "period": "weekly", "scope_type": "global"}
		for k, v := range over {
			body[k] = v
		}
		return body
	}
	cases := map[string]map[string]any{
		"empty name":          base(map[string]any{"name": "   "}),
		"long name":           base(map[string]any{"name": strings.Repeat("x", 101)}),
		"period":              base(map[string]any{"period": "daily"}),
		"weekday 8":           base(map[string]any{"send_weekday": 8}),
		"weekday -1":          base(map[string]any{"send_weekday": -1}),
		"day 29":              base(map[string]any{"send_day": 29}),
		"minute 1440":         base(map[string]any{"send_minute": 1440}),
		"minute -1":           base(map[string]any{"send_minute": -1}),
		"unknown zone":        base(map[string]any{"tz": "Mars/Olympus_Mons"}),
		"Local zone":          base(map[string]any{"tz": "Local"}),
		"global with value":   base(map[string]any{"scope_value": "prod"}),
		"group without name":  base(map[string]any{"scope_type": "group"}),
		"device not a number": base(map[string]any{"scope_type": "device", "scope_value": "web-1"}),
		"device missing":      base(map[string]any{"scope_type": "device", "scope_value": "9999"}),
		"scope type":          base(map[string]any{"scope_type": "planet"}),
		"unknown channel":     base(map[string]any{"channel_ids": []int64{9999}}),
		"locale":              base(map[string]any{"locale": "fr"}),
	}
	for name, body := range cases {
		res := e.do(auth.RoleOperator, http.MethodPost, "/api/v1/reports", body)
		if res.Status != http.StatusBadRequest || res.ErrorCode() != "bad_request" {
			t.Errorf("%s: status %d code %q, want 400 bad_request; body: %s", name, res.Status, res.ErrorCode(), res.Body)
		}
	}
	if n := e.auditCount("report.create"); n != 0 {
		t.Fatalf("%d reports were created by invalid requests", n)
	}
}

func TestReportRoutesSendNowAndHistory(t *testing.T) {
	e := newRouteEnv(t)
	f := seedFixture(t, e.h.Store)
	e.moveClockTo(f.now)

	created := decodeAs[reportJSON](t, e.do(auth.RoleOperator, http.MethodPost, "/api/v1/reports",
		map[string]any{"name": "Weekly ops", "period": "weekly", "scope_type": "global"}), http.StatusCreated)
	sendPath := fmt.Sprintf("/api/v1/reports/%d/send-now", created.ID)

	got := decodeAs[Doc](t, e.do(auth.RoleOperator, http.MethodPost, sendPath, nil), http.StatusOK)
	want := wantGlobal(f)
	want.ReportID = created.ID
	if !reflect.DeepEqual(&got, want) {
		t.Fatalf("send-now doc =\n%s\nwant\n%s", showDoc(&got), showDoc(want))
	}
	m := e.out.one(t)
	if m.msg.Title != "Weekly report: Weekly ops (2027-02-22 – 2027-02-28)" ||
		m.msg.URL != fmt.Sprintf("https://ovp.example.com/settings/reports/%d/history?period=%d", created.ID, f.start) {
		t.Fatalf("message = %q %q", m.msg.Title, m.msg.URL)
	}
	if n := e.auditCount("report.send_now"); n != 1 {
		t.Fatalf("report.send_now audited %d times", n)
	}

	// Sending again replaces the stored document of the same period.
	decodeAs[Doc](t, e.do(auth.RoleOperator, http.MethodPost, sendPath, nil), http.StatusOK)
	e.out.one(t)
	histPath := fmt.Sprintf("/api/v1/reports/%d/history", created.ID)
	res := e.do(auth.RoleOperator, http.MethodGet, histPath, nil)
	hist := decodeAs[listJSON[Doc]](t, res, http.StatusOK)
	if len(hist.Items) != 1 || !reflect.DeepEqual(&hist.Items[0], want) {
		t.Fatalf("history = %+v", hist.Items)
	}
	if !bytes.Contains(res.Body, []byte(`"next_cursor":null`)) {
		t.Fatalf("next_cursor must be null: %s", res.Body)
	}

	// Send-now does not count as the scheduled send.
	list := decodeAs[listJSON[reportJSON]](t, e.do(auth.RoleOperator, http.MethodGet, "/api/v1/reports", nil), http.StatusOK)
	if list.Items[0].LastSentAt != nil {
		t.Fatalf("send-now set last_sent_at = %d", *list.Items[0].LastSentAt)
	}

	for _, p := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/reports/9999/send-now"},
		{http.MethodGet, "/api/v1/reports/9999/history"},
		{http.MethodGet, "/api/v1/reports/abc/history"},
	} {
		if res := e.do(auth.RoleOperator, p.method, p.path, nil); res.Status != http.StatusNotFound || res.ErrorCode() != "not_found" {
			t.Errorf("%s %s: %d %q", p.method, p.path, res.Status, res.ErrorCode())
		}
	}
}

// TestReportRoutesRoles: every report route needs the operator role; a
// read-only token may read but not change anything.
func TestReportRoutesRoles(t *testing.T) {
	e := newRouteEnv(t)
	created := decodeAs[reportJSON](t, e.do(auth.RoleOperator, http.MethodPost, "/api/v1/reports",
		map[string]any{"name": "Weekly ops", "period": "weekly", "scope_type": "global"}), http.StatusCreated)
	id := strconv.FormatInt(created.ID, 10)
	body := map[string]any{"name": "Weekly ops", "period": "weekly", "scope_type": "global"}
	cases := []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/api/v1/reports", nil},
		{http.MethodPost, "/api/v1/reports", body},
		{http.MethodPut, "/api/v1/reports/" + id, body},
		{http.MethodPost, "/api/v1/reports/" + id + "/send-now", nil},
		{http.MethodGet, "/api/v1/reports/" + id + "/history", nil},
		{http.MethodDelete, "/api/v1/reports/" + id, nil}, // last: it removes the report
	}
	for _, c := range cases {
		if res := e.do(hubtest.Anonymous, c.method, c.path, c.body); res.Status != http.StatusUnauthorized {
			t.Errorf("%s %s anonymous: %d, want 401", c.method, c.path, res.Status)
		}
		if res := e.do(auth.RoleViewer, c.method, c.path, c.body); res.Status != http.StatusForbidden {
			t.Errorf("%s %s as viewer: %d, want 403", c.method, c.path, res.Status)
		}
		ro := e.do(hubtest.ReadOnly, c.method, c.path, c.body)
		if c.method == http.MethodGet && ro.Status != http.StatusOK {
			t.Errorf("%s %s with a read-only token: %d, want 200", c.method, c.path, ro.Status)
		}
		if c.method != http.MethodGet && ro.Status != http.StatusForbidden {
			t.Errorf("%s %s with a read-only token: %d, want 403", c.method, c.path, ro.Status)
		}
		for _, role := range []auth.Role{auth.RoleOperator, auth.RoleAdmin} {
			if res := e.do(role, c.method, c.path, c.body); res.Status == http.StatusUnauthorized || res.Status == http.StatusForbidden {
				t.Errorf("%s %s as %s: %d", c.method, c.path, role, res.Status)
			}
		}
	}
}
```

写入 `hub/report/consistency_test.go`（验收标准 4「内容中的数字与面板一致」：报告取自 `send-now` 接口，比较值只从面板用的两个接口独立重算）：

```go
package report

import (
	"fmt"
	"math"
	"net/http"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
)

// The panel's view of the data, decoded from the public REST API.
type apiMetrics struct {
	Series []struct {
		DeviceID int64  `json:"device_id"`
		Metric   string `json:"metric"`
		Label    string `json:"label"`
		Points   []struct {
			TS  int64   `json:"ts"`
			Avg float64 `json:"avg"`
			Max float64 `json:"max"`
		} `json:"points"`
	} `json:"series"`
}

type apiAlerts struct {
	Items []struct {
		DeviceID   int64  `json:"device_id"`
		Key        string `json:"key"`
		Severity   string `json:"severity"`
		FiredAt    int64  `json:"fired_at"`
		ResolvedAt *int64 `json:"resolved_at"`
	} `json:"items"`
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// panelStat recomputes avg and peak of one metric of one device from the
// metrics API, the way a user reading the chart would: mean of the plotted
// averages, highest plotted maximum; for disks the fullest mount point.
func panelStat(t *testing.T, e *routeEnv, deviceID int64, metric string, from, to int64) (avg, peak float64, ok bool) {
	t.Helper()
	path := fmt.Sprintf("/api/v1/devices/%d/metrics?metric=%s&from=%d&to=%d", deviceID, metric, from, to)
	m := decodeAs[apiMetrics](t, e.do(auth.RoleViewer, http.MethodGet, path, nil), http.StatusOK)
	avg, peak = math.Inf(-1), math.Inf(-1)
	for _, s := range m.Series {
		if len(s.Points) == 0 || (metric != "disk.usage" && s.Label != "") {
			continue
		}
		var sum, top float64
		top = math.Inf(-1)
		for _, p := range s.Points {
			sum += p.Avg
			top = math.Max(top, p.Max)
		}
		avg, peak, ok = math.Max(avg, sum/float64(len(s.Points))), math.Max(peak, top), true
	}
	return avg, peak, ok
}

// TestReportNumbersMatchTheAPI is acceptance criterion 4 of the phase 5 spec:
// every number in a report equals what the panel shows for the same period.
// The report comes from POST /send-now; the comparison values are recomputed
// here from GET /devices/{id}/metrics and GET /alerts only.
func TestReportNumbersMatchTheAPI(t *testing.T) {
	e := newRouteEnv(t)
	f := seedFixture(t, e.h.Store)
	e.moveClockTo(f.now)
	created := decodeAs[reportJSON](t, e.do(auth.RoleOperator, http.MethodPost, "/api/v1/reports",
		map[string]any{"name": "Weekly ops", "period": "weekly", "scope_type": "global"}), http.StatusCreated)
	doc := decodeAs[Doc](t, e.do(auth.RoleOperator, http.MethodPost, fmt.Sprintf("/api/v1/reports/%d/send-now", created.ID), nil), http.StatusOK)
	if doc.PeriodStart != f.start || doc.PeriodEnd != f.end || len(doc.Resources) != 2 {
		t.Fatalf("unexpected report: %s", showDoc(&doc))
	}

	// CPU, memory and disk: the chart of the same period ("to" is inclusive in the API).
	for _, row := range doc.Resources {
		for _, c := range []struct {
			metric string
			stat   Stat
		}{{"cpu.usage", row.CPU}, {"mem.usage", row.Mem}, {"disk.usage", row.Disk}} {
			avg, peak, ok := panelStat(t, e, row.DeviceID, c.metric, doc.PeriodStart, doc.PeriodEnd-1)
			if !ok {
				if c.stat.Avg != nil || c.stat.Peak != nil {
					t.Errorf("%s %s: the report has values but the API has no data", row.DeviceName, c.metric)
				}
				continue
			}
			if c.stat.Avg == nil || *c.stat.Avg != round2(avg) || c.stat.Peak == nil || *c.stat.Peak != round2(peak) {
				t.Errorf("%s %s: report avg/peak %v/%v, API %v/%v", row.DeviceName, c.metric,
					showPtr(c.stat.Avg), showPtr(c.stat.Peak), round2(avg), round2(peak))
				continue
			}
			pAvg, pPeak, pOK := panelStat(t, e, row.DeviceID, c.metric, doc.PrevStart, doc.PeriodStart-1)
			switch {
			case !pOK && c.stat.AvgChange != nil:
				t.Errorf("%s %s: change without data in the previous period", row.DeviceName, c.metric)
			case pOK && (c.stat.AvgChange == nil || *c.stat.AvgChange != round2(avg-pAvg) ||
				c.stat.PeakChange == nil || *c.stat.PeakChange != round2(peak-pPeak)):
				t.Errorf("%s %s: report change %v/%v, API %v/%v", row.DeviceName, c.metric,
					showPtr(c.stat.AvgChange), showPtr(c.stat.PeakChange), round2(avg-pAvg), round2(peak-pPeak))
			}
		}
	}

	// Alerts and availability: the alert list of the panel.
	alerts := decodeAs[apiAlerts](t, e.do(auth.RoleViewer, http.MethodGet, "/api/v1/alerts?state=all&limit=200", nil), http.StatusOK)
	counts := map[string]int{}
	offline := map[int64]int64{} // device -> offline milliseconds inside the period
	for _, a := range alerts.Items {
		if a.FiredAt >= doc.PeriodStart && a.FiredAt < doc.PeriodEnd {
			counts[a.Severity]++
		}
		if a.Key == fmt.Sprintf("offline:dev:%d", a.DeviceID) {
			from, to := max(a.FiredAt, doc.PeriodStart), doc.PeriodEnd
			if a.ResolvedAt != nil {
				to = min(*a.ResolvedAt, doc.PeriodEnd)
			}
			if to > from {
				offline[a.DeviceID] += to - from
			}
		}
	}
	if doc.Alerts.Critical != counts["critical"] || doc.Alerts.Warning != counts["warning"] || doc.Alerts.Info != counts["info"] ||
		doc.Alerts.Total != counts["critical"]+counts["warning"]+counts["info"] {
		t.Errorf("report alerts %+v, API counts %v", doc.Alerts, counts)
	}
	span := float64(doc.PeriodEnd - doc.PeriodStart) // every device of the fixture existed for the whole period
	for _, a := range doc.Availability {
		up := float64(doc.PeriodEnd - doc.PeriodStart - offline[a.DeviceID])
		if want := math.Round(up/span*10000) / 100; a.Percent != want { // the rounding of the status pages
			t.Errorf("%s availability: report %v, from the alert list %v", a.DeviceName, a.Percent, want)
		}
	}
}

func showPtr(p *float64) string {
	if p == nil {
		return "null"
	}
	return fmt.Sprint(*p)
}
```

- [ ] **Step 3: 运行，确认失败**

Run: `go test -tags nowebui ./hub/report/ -run 'TestReportRoutes|TestReportNumbers' -v`
Expected: 编译失败，`s.RegisterRoutes undefined`、`undefined: reportJSON`、`undefined: listJSON`。

- [ ] **Step 4: 实现路由**

写入 `hub/report/routes.go`：

```go
package report

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// RegisterRoutes adds the report API (phase 5 spec, section 5). Every route
// needs the operator role.
func (s *Service) RegisterRoutes(srv *api.Server) {
	srv.Handle("GET /api/v1/reports", auth.RoleOperator, s.listReports)
	srv.Handle("POST /api/v1/reports", auth.RoleOperator, s.createReport(srv))
	srv.Handle("PUT /api/v1/reports/{id}", auth.RoleOperator, s.updateReport(srv))
	srv.Handle("DELETE /api/v1/reports/{id}", auth.RoleOperator, s.deleteReport(srv))
	srv.Handle("POST /api/v1/reports/{id}/send-now", auth.RoleOperator, s.sendNow(srv))
	srv.Handle("GET /api/v1/reports/{id}/history", auth.RoleOperator, s.history)
}

// listJSON is the list envelope; reports are never paged, so next_cursor is null.
type listJSON[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

type reportJSON struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Period      string  `json:"period"`
	SendWeekday int     `json:"send_weekday"`
	SendDay     int     `json:"send_day"`
	SendMinute  int     `json:"send_minute"`
	TZ          string  `json:"tz"`
	ScopeType   string  `json:"scope_type"`
	ScopeValue  string  `json:"scope_value"`
	ChannelIDs  []int64 `json:"channel_ids"`
	Locale      string  `json:"locale"`
	Enabled     bool    `json:"enabled"`
	LastSentAt  *int64  `json:"last_sent_at"`
	CreatedAt   int64   `json:"created_at"`
}

// reportInput is the body of POST and PUT. Omitted fields take the defaults
// of the reports table.
type reportInput struct {
	Name        string  `json:"name"`
	Period      string  `json:"period"`
	SendWeekday int     `json:"send_weekday"`
	SendDay     int     `json:"send_day"`
	SendMinute  *int    `json:"send_minute"`
	TZ          string  `json:"tz"`
	ScopeType   string  `json:"scope_type"`
	ScopeValue  string  `json:"scope_value"`
	ChannelIDs  []int64 `json:"channel_ids"`
	Locale      string  `json:"locale"`
	Enabled     *bool   `json:"enabled"`
}

func toReportJSON(r *store.Report) reportJSON {
	ids := r.ChannelIDs
	if ids == nil {
		ids = []int64{}
	}
	return reportJSON{ID: r.ID, Name: r.Name, Period: r.Period, SendWeekday: r.SendWeekday, SendDay: r.SendDay,
		SendMinute: r.SendMinute, TZ: r.TZ, ScopeType: r.ScopeType, ScopeValue: r.ScopeValue, ChannelIDs: ids,
		Locale: r.Locale, Enabled: r.Enabled, LastSentAt: r.LastSentAt, CreatedAt: r.CreatedAt}
}

func badRequest(format string, args ...any) error {
	return api.Error(http.StatusBadRequest, "bad_request", fmt.Sprintf(format, args...))
}

func notFound() error { return api.Error(http.StatusNotFound, "not_found", "report not found") }

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, notFound()
	}
	return id, nil
}

// buildReport validates the input and applies the defaults.
func (s *Service) buildReport(ctx context.Context, in *reportInput) (store.Report, error) {
	r := store.Report{
		Name: strings.TrimSpace(in.Name), Period: in.Period, SendWeekday: in.SendWeekday, SendDay: in.SendDay,
		SendMinute: 540, TZ: in.TZ, ScopeType: in.ScopeType, ScopeValue: in.ScopeValue, Locale: in.Locale, Enabled: true,
	}
	if r.Name == "" || len(r.Name) > 100 {
		return r, badRequest("name must be 1-100 bytes")
	}
	if r.Period != "weekly" && r.Period != "monthly" {
		return r, badRequest("period must be weekly or monthly")
	}
	if r.SendWeekday == 0 {
		r.SendWeekday = 1
	}
	if r.SendWeekday < 1 || r.SendWeekday > 7 {
		return r, badRequest("send_weekday must be 1 (Monday) to 7 (Sunday)")
	}
	if r.SendDay == 0 {
		r.SendDay = 1
	}
	if r.SendDay < 1 || r.SendDay > 28 {
		return r, badRequest("send_day must be 1 to 28")
	}
	if in.SendMinute != nil {
		r.SendMinute = *in.SendMinute
	}
	if r.SendMinute < 0 || r.SendMinute > 1439 {
		return r, badRequest("send_minute must be 0 to 1439")
	}
	if r.TZ == "" {
		r.TZ = "UTC"
	}
	if _, err := time.LoadLocation(r.TZ); err != nil || r.TZ == "Local" {
		return r, badRequest("tz %q is not an IANA time zone name", r.TZ)
	}
	switch r.ScopeType {
	case "global":
		if r.ScopeValue != "" {
			return r, badRequest("scope_value must be empty for the global scope")
		}
	case "group":
		if r.ScopeValue == "" || len(r.ScopeValue) > 64 {
			return r, badRequest("scope_value must be a group name of 1-64 bytes")
		}
	case "device":
		id, err := strconv.ParseInt(r.ScopeValue, 10, 64)
		if err != nil || id <= 0 {
			return r, badRequest("scope_value must be a device id")
		}
		if _, err := s.st.GetDevice(ctx, id); errors.Is(err, store.ErrNotFound) {
			return r, badRequest("device %d does not exist", id)
		} else if err != nil {
			return r, err
		}
		r.ScopeValue = strconv.FormatInt(id, 10)
	default:
		return r, badRequest("scope_type must be global, group or device")
	}
	if len(in.ChannelIDs) > 0 {
		channels, err := s.st.ListChannels(ctx)
		if err != nil {
			return r, err
		}
		for _, id := range in.ChannelIDs {
			if !slices.ContainsFunc(channels, func(c store.Channel) bool { return c.ID == id }) {
				return r, badRequest("channel %d does not exist", id)
			}
		}
		r.ChannelIDs = in.ChannelIDs
	}
	if r.Locale == "" {
		r.Locale = "en"
	}
	if !slices.Contains(Locales(), r.Locale) {
		return r, badRequest("locale must be one of %s", strings.Join(Locales(), ", "))
	}
	if in.Enabled != nil {
		r.Enabled = *in.Enabled
	}
	return r, nil
}

func (s *Service) listReports(w http.ResponseWriter, r *http.Request) error {
	reports, err := s.st.ListReports(r.Context())
	if err != nil {
		return err
	}
	out := listJSON[reportJSON]{Items: make([]reportJSON, 0, len(reports))}
	for i := range reports {
		out.Items = append(out.Items, toReportJSON(&reports[i]))
	}
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}

func (s *Service) createReport(srv *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		var in reportInput
		if err := api.DecodeJSON(r, &in); err != nil {
			return err
		}
		rep, err := s.buildReport(r.Context(), &in)
		if err != nil {
			return err
		}
		rep.CreatedAt = s.clk.Now().UnixMilli()
		id, err := s.st.CreateReport(r.Context(), &rep)
		if err != nil {
			return err
		}
		rep.ID = id
		srv.Audit(r, "report.create", strconv.FormatInt(id, 10), map[string]any{"name": rep.Name})
		api.WriteJSON(w, http.StatusCreated, toReportJSON(&rep))
		return nil
	}
}

func (s *Service) updateReport(srv *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		var in reportInput
		if err := api.DecodeJSON(r, &in); err != nil {
			return err
		}
		old, err := s.st.GetReport(r.Context(), id)
		if errors.Is(err, store.ErrNotFound) {
			return notFound()
		} else if err != nil {
			return err
		}
		rep, err := s.buildReport(r.Context(), &in)
		if err != nil {
			return err
		}
		rep.ID, rep.CreatedAt, rep.LastSentAt = id, old.CreatedAt, old.LastSentAt
		if err := s.st.UpdateReport(r.Context(), &rep); errors.Is(err, store.ErrNotFound) {
			return notFound()
		} else if err != nil {
			return err
		}
		srv.Audit(r, "report.update", strconv.FormatInt(id, 10), map[string]any{"name": rep.Name})
		api.WriteJSON(w, http.StatusOK, toReportJSON(&rep))
		return nil
	}
}

func (s *Service) deleteReport(srv *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		if err := s.st.DeleteReport(r.Context(), id); errors.Is(err, store.ErrNotFound) {
			return notFound()
		} else if err != nil {
			return err
		}
		srv.Audit(r, "report.delete", strconv.FormatInt(id, 10), nil)
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
}

func (s *Service) sendNow(srv *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		doc, err := s.SendNow(r.Context(), id)
		if errors.Is(err, store.ErrNotFound) {
			return notFound()
		} else if err != nil {
			return err
		}
		srv.Audit(r, "report.send_now", strconv.FormatInt(id, 10), map[string]any{"period_start": doc.PeriodStart})
		api.WriteJSON(w, http.StatusOK, doc)
		return nil
	}
}

func (s *Service) history(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.st.GetReport(r.Context(), id); errors.Is(err, store.ErrNotFound) {
		return notFound()
	} else if err != nil {
		return err
	}
	docs, err := s.st.ListReportDocs(r.Context(), id)
	if err != nil {
		return err
	}
	out := listJSON[json.RawMessage]{Items: make([]json.RawMessage, 0, len(docs))}
	for _, d := range docs {
		if json.Valid([]byte(d.JSON)) {
			out.Items = append(out.Items, json.RawMessage(d.JSON))
		}
	}
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}
```

- [ ] **Step 5: 运行，确认通过**

Run: `go test -tags nowebui ./hub/report/ -v`
Expected: `TestReportRoutesCRUD`、`TestReportRoutesValidation`、`TestReportRoutesSendNowAndHistory`、`TestReportRoutesRoles`、`TestReportNumbersMatchTheAPI` 与 Task 8–12 的测试全部 PASS；输出里没有 `hubtest` 报告的 OpenAPI 不符（`Do` 发现响应与 `openapi.yaml` 不符时会 `t.Errorf` 并指出字段）。

若 `TestReportNumbersMatchTheAPI` 失败：先看失败的是哪一项。指标项不一致通常是 `to` 的开闭区间或磁盘取最大值的口径与 Task 9 不一致；告警或可用率不一致通常是范围过滤（服务端探测只属于 `global`）。改 `build.go`，不改测试的重算逻辑——测试的重算就是「用户在面板上看到的值」。

- [ ] **Step 6: 装配到 `ovp-hub serve`**

在 **L6** 记录的文件里，`// wire:alert` 段中第 1 期计划 5 写的 `a.background(engine.Run)` 之后加入：

```go
	// Periodic reports (phase 5 plan 2): scheduled every minute, sent through
	// the same dispatcher as alerts.
	reports := report.NewService(a.st, disp, a.clk, a.cfg.PublicURL)
	reports.RegisterRoutes(a.api)
	a.background(reports.Run)
```

并在该文件的 import 块中加入 `"github.com/tsix2019/omniviewplus/hub/report"`。分发器变量就是第 1 期计划 5 在 `// wire:alert` 之后写的 `disp := notify.NewDispatcher(a.st, a.box, a.clk)`（**L6** 核对）。`reports.Run` 的签名是 `func(ctx context.Context)`；`a.background` 在进程退出时取消上下文并等待它返回。退出顺序无需特别处理：即使 `disp.Close()` 先执行，之后的 `Send` 也会因分发器的上下文已取消而直接返回（第 1 期 `Send` 的第一行）。

Run: `go build -tags nowebui ./... && go vet -tags nowebui ./hub/...`
Expected: 无输出，退出码 0。

Run: `go list -tags nowebui -deps ./hub/cmd/ovp-hub | grep -c '^time/tzdata$'`
Expected: `1`（时区数据已编进服务端二进制，见 Task 8）。

Run: `go test -tags nowebui ./hub/... ./proto/...`
Expected: 全部 `ok`；第 1 期的 `TestOnlyTestsImportHubtest`（`ovp-hub` 的依赖闭包不含 `hubtest` 与 `kin-openapi`）仍然通过——`hub/report` 只在 `_test.go` 里导入 `hubtest`。

- [ ] **Step 7: 冒烟验证（可选，有可运行的服务端时）**

```bash
OVP_DATA_DIR=$(mktemp -d) go run -tags nowebui ./hub/cmd/ovp-hub serve &
# 完成初始化并创建一个 operator 令牌后：
curl -s -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"name":"Weekly","period":"weekly","scope_type":"global","tz":"Asia/Shanghai"}' \
  http://127.0.0.1:4399/api/v1/reports
curl -s -X POST -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  http://127.0.0.1:4399/api/v1/reports/1/send-now | head -c 300
```

Expected: 第一条返回 201 的报告 JSON（`send_minute` 为 540）；第二条返回 `{"version":1,"report_id":1,…}`；配置了邮件渠道时收到一封 HTML 邮件，聊天渠道收到标题、五行摘要和面板链接。环境变量名以第 1 期规格 8.2 为准（`OVP_` 前缀）。

- [ ] **Step 8: 提交**

```bash
git add proto/openapi.yaml hub/report/routes.go hub/report/routes_test.go hub/report/consistency_test.go hub/cmd/ovp-hub
git commit -m "feat(report): add the report API and wire the scheduler into ovp-hub"
```

---

### Task 14: 网页报告页面（列表/编辑、立即发送、历史）

**Files:**
- Create: `web/src/views/reports/reportsApi.ts`
- Create: `web/src/views/reports/reportModel.ts`
- Create: `web/src/views/reports/ReportsView.vue`
- Create: `web/src/views/reports/ReportHistoryView.vue`
- Modify: `web/src/router.ts`、`web/src/components/layout/nav.ts`、`web/src/components/layout/nav.test.ts`（**W3**）、`web/src/i18n/en.json`、`web/src/i18n/zh-CN.json`
- Test: `web/src/views/reports/reportModel.test.ts`、`ReportsView.test.ts`、`ReportHistoryView.test.ts`

**Interfaces:**
- Consumes:
  - Task 13 的接口与 OpenAPI 结构（重新生成类型后为 `Schemas['Report']`、`Schemas['ReportInput']`、`Schemas['ReportList']`、`Schemas['ReportDoc']`、`Schemas['ReportHistory']`）；第 1 期的 `GET /api/v1/channels` → `Schemas['ChannelList']`（`items[{id, name, …}]`）。
  - 第 1 期网页（**W5**，直接使用，无适配层）：`@/api/client` 的 `apiFetch<T>(method, path, body?)`（非 2xx 抛 `ApiError`）与 `ApiError`；`@/api/types` 的 `type Schemas`；`@/components/toast` 的 `pushToast({ kind, message })`；`@/composables/useConfirm` 的 `confirmAction({ title, message, confirmLabel?, danger? }): Promise<boolean>`；默认导入 `@/components/GlassCard.vue` 与 `@/components/Dialog.vue`（本地名 `AppDialog`；属性 `open`、`title`，事件 `update:open`，插槽 `default`、`footer`）；`@/utils/format` 的 `formatPercent(n, digits = 1)`、`formatBytes(n)`、`formatDateTime(ms, locale?)`；`@/utils/timezones`（p2-06）的 `timeZones()`、`localTimeZone()`；`@/stores/overview` 的 `useOverviewStore()`（`devices`、`groups`、`ensureLoaded()`、`deviceName(id: number)`，数据来自 `GET /api/v1/overview`）；测试用 `@/test/mount` 的 `mountOptions()`（Pinia + 英文 vue-i18n + `RouterLink` 桩 + `teleport` 桩）；样式类 `btn`、`btn--primary`、`btn--sm`、`input`、`select`、`muted`、`stack`。
  - 路由表与设置导航（**W3**）：`/settings` 的 `children` 子路由写法；`nav.ts` 的 `SETTINGS_NAV`（p2-06 Task 20 的八项版本）。
- Produces:
  - `/settings` 的两个子路由：`settings-reports`（`/settings/reports`，报告列表）与 `settings-report-history`（`/settings/reports/:id/history?period=<period_start>`；`period` 即通知里面板链接带的参数），最低角色都是 operator。
  - 设置导航项 `{ name: 'settings-reports', labelKey: 'reports.nav', minRole: 'operator' }`（「定期报告 / Reports」），排在「告警规则」之后。
  - 语言包顶层键 `reports`（两份语言包键集合相同）。
  - `reportModel.ts` 导出：`REPORT_LOCALES`、`type ReportLocale`、`LOCALE_NAMES`、`type Period`、`type ScopeType`、`interface ReportForm`、`type FormError = 'name' | 'weekday' | 'day' | 'time' | 'tz' | 'scope'`、`isReportLocale`、`minuteToTime`、`timeToMinute`、`emptyForm(tz, uiLocale)`、`formFromReport(r)`、`toInput(f)`、`validateForm(f)`、`formatDay(ms, tz)`、`periodLabel(doc)`、`formatChange(v)`。

页面行为：

- 列表页进入时并行读取报告、渠道和设备目录；每行显示名称（周报/月报、未启用时注明「不按计划发送」）、发送时间（`周一 09:00 (Asia/Shanghai)` / `每月 28 日 09:00 (…)`）、范围、渠道（空表示「全部启用的渠道」）、上次定时发送时间（从未发送显示「从未」），以及「编辑」「立即发送」「历史」「删除」。删除前经第 1 期的 `confirmAction` 确认。
- 编辑对话框字段：名称、周期、发送日（周报为星期几，月报为 1–28 号）、时刻（`<input type="time">`）、时区（文本框 + IANA 时区 `datalist`，默认浏览器时区）、范围（全部/分组/设备，后两者从目录里选）、渠道（复选框，都不勾表示全部）、报告语言（English / 简体中文，默认当前界面语言）、是否按计划发送。前端校验与后端一致（名称 1–100 字节、1–28 号、HH:MM、时区非空、分组/设备必选），通过后才发请求；后端的 400 文案显示在对话框里。
- 「立即发送」成功后提示「已发送「名称」（2027-02-22 – 2027-02-28）。」，周期日期按报告时区显示。
- 历史页列出最近 12 份（下拉框按周期选择，默认最新的一份；带 `?period=` 时打开那一份），分节显示可用率、告警、CPU/内存/磁盘（平均、峰值、变化）、磁盘预测、到期、流量；文案按**当前界面语言**显示（邮件按报告自己的语言），数字与邮件一致。

- [ ] **Step 1: 重新生成接口类型**

Run: `pnpm --dir web run gen:api && grep -cE '^\s+Report(Doc|Input|List|History|Stat)?: \{' web/src/api/schema.d.ts`
Expected: 生成成功；第二条命令输出 `6`（`Report`、`ReportInput`、`ReportList`、`ReportStat`、`ReportDoc`、`ReportHistory`；生成文件是第 1 期的 `web/src/api/schema.d.ts`）。

- [ ] **Step 2: 写模型的失败测试**

写入 `web/src/views/reports/reportModel.test.ts`：

```ts
import { describe, expect, it } from 'vitest'
import {
  emptyForm,
  formFromReport,
  formatChange,
  formatDay,
  minuteToTime,
  periodLabel,
  timeToMinute,
  toInput,
  validateForm,
} from './reportModel'
import type { Report } from './reportsApi'

const stored: Report = {
  id: 7,
  name: 'Weekly ops',
  period: 'monthly',
  send_weekday: 3,
  send_day: 28,
  send_minute: 0,
  tz: 'America/New_York',
  scope_type: 'group',
  scope_value: 'prod',
  channel_ids: [4, 2],
  locale: 'zh-CN',
  enabled: false,
  last_sent_at: null,
  created_at: 1,
}

describe('report form model', () => {
  it('converts minutes of the day and times', () => {
    expect(minuteToTime(540)).toBe('09:00')
    expect(minuteToTime(0)).toBe('00:00')
    expect(minuteToTime(1439)).toBe('23:59')
    expect(timeToMinute('09:00')).toBe(540)
    expect(timeToMinute('23:59')).toBe(1439)
    expect(timeToMinute('24:00')).toBeNull()
    expect(timeToMinute('9:00')).toBeNull()
    expect(timeToMinute('')).toBeNull()
  })

  it('starts a new report with the defaults of the reports table', () => {
    expect(emptyForm('Asia/Shanghai', 'zh-CN')).toEqual({
      name: '',
      period: 'weekly',
      sendWeekday: 1,
      sendDay: 1,
      time: '09:00',
      tz: 'Asia/Shanghai',
      scopeType: 'global',
      scopeValue: '',
      channelIds: [],
      locale: 'zh-CN',
      enabled: true,
    })
    // An unsupported UI language and an unknown browser zone fall back.
    expect(emptyForm('', 'fr').locale).toBe('en')
    expect(emptyForm('', 'fr').tz).toBe('UTC')
  })

  it('round-trips a stored report through the form', () => {
    const form = formFromReport(stored)
    expect(form.time).toBe('00:00')
    expect(toInput(form)).toEqual({
      name: 'Weekly ops',
      period: 'monthly',
      send_weekday: 3,
      send_day: 28,
      send_minute: 0,
      tz: 'America/New_York',
      scope_type: 'group',
      scope_value: 'prod',
      channel_ids: [4, 2],
      locale: 'zh-CN',
      enabled: false,
    })
  })

  it('trims the name and drops a stale scope value for the global scope', () => {
    const f = { ...emptyForm('UTC', 'en'), name: '  Fleet  ', scopeValue: 'old-group' }
    expect(toInput(f)).toMatchObject({ name: 'Fleet', scope_type: 'global', scope_value: '' })
  })

  it('validates the fields', () => {
    const f = emptyForm('Asia/Shanghai', 'en')
    expect(validateForm(f)).toEqual(['name'])
    expect(validateForm({ ...f, name: 'x'.repeat(100) })).toEqual([])
    // 34 CJK characters are 102 bytes: over the 100-byte limit of the API.
    expect(validateForm({ ...f, name: '中'.repeat(34) })).toEqual(['name'])
    expect(validateForm({ ...f, name: 'x', time: '25:00', tz: ' ', scopeType: 'group' })).toEqual(['time', 'tz', 'scope'])
    expect(validateForm({ ...f, name: 'x', period: 'monthly', sendDay: 29 })).toEqual(['day'])
    // Only the field of the selected period is checked.
    expect(validateForm({ ...f, name: 'x', period: 'weekly', sendDay: 29, sendWeekday: 8 })).toEqual(['weekday'])
  })
})

describe('report formatting', () => {
  it('shows dates in the report time zone', () => {
    expect(formatDay(1803254400000, 'UTC')).toBe('2027-02-22')
    // Monday 00:00 in Shanghai is still Sunday in UTC.
    expect(formatDay(1803225600000, 'Asia/Shanghai')).toBe('2027-02-22')
    expect(formatDay(1803225600000, 'UTC')).toBe('2027-02-21')
  })

  it('labels a period with its first and last day', () => {
    expect(periodLabel({ period_start: 1803254400000, period_end: 1803859200000, tz: 'UTC' })).toBe('2027-02-22 – 2027-02-28')
    expect(periodLabel({ period_start: 1803225600000, period_end: 1803830400000, tz: 'Asia/Shanghai' })).toBe(
      '2027-02-22 – 2027-02-28',
    )
  })

  it('formats changes in percentage points', () => {
    expect(formatChange(5)).toBe('+5.0')
    expect(formatChange(-0.8)).toBe('-0.8')
    expect(formatChange(-0.04)).toBe('0.0')
    expect(formatChange(null)).toBe('—')
  })
})
```

Run: `pnpm --dir web exec vitest run src/views/reports/reportModel.test.ts`
Expected: FAIL，`Failed to resolve import "./reportModel"`。

- [ ] **Step 3: 写请求封装与模型**

写入 `web/src/views/reports/reportsApi.ts`：

```ts
// Requests of the report pages, through the phase 1 API client.
import { apiFetch } from '@/api/client'
import type { Schemas } from '@/api/types'

export type Report = Schemas['Report']
export type ReportInput = Schemas['ReportInput']
export type ReportDoc = Schemas['ReportDoc']
export type ChannelOption = { id: number; name: string }

export async function listReports(): Promise<Report[]> {
  return (await apiFetch<Schemas['ReportList']>('GET', '/api/v1/reports')).items
}

export function createReport(input: ReportInput): Promise<Report> {
  return apiFetch<Report>('POST', '/api/v1/reports', input)
}

export function updateReport(id: number, input: ReportInput): Promise<Report> {
  return apiFetch<Report>('PUT', `/api/v1/reports/${id}`, input)
}

export function deleteReport(id: number): Promise<void> {
  return apiFetch<void>('DELETE', `/api/v1/reports/${id}`)
}

export function sendReportNow(id: number): Promise<ReportDoc> {
  return apiFetch<ReportDoc>('POST', `/api/v1/reports/${id}/send-now`)
}

export async function reportHistory(id: number): Promise<ReportDoc[]> {
  return (await apiFetch<Schemas['ReportHistory']>('GET', `/api/v1/reports/${id}/history`)).items
}

/** Notification channels for the channel picker (GET /api/v1/channels, phase 1). */
export async function listChannelOptions(): Promise<ChannelOption[]> {
  const list = await apiFetch<Schemas['ChannelList']>('GET', '/api/v1/channels')
  return list.items.map((c) => ({ id: c.id, name: c.name }))
}
```

写入 `web/src/views/reports/reportModel.ts`：

```ts
// Form model and formatting helpers of the periodic reports (phase 5 spec, section 5).
import type { Report, ReportInput } from './reportsApi'

export const REPORT_LOCALES = ['en', 'zh-CN'] as const
export type ReportLocale = (typeof REPORT_LOCALES)[number]
/** Each language in its own name, as language pickers show them. */
export const LOCALE_NAMES: Record<ReportLocale, string> = { en: 'English', 'zh-CN': '简体中文' }
export type Period = 'weekly' | 'monthly'
export type ScopeType = 'global' | 'group' | 'device'

export interface ReportForm {
  name: string
  period: Period
  sendWeekday: number // 1 (Monday) to 7 (Sunday)
  sendDay: number // 1 to 28
  time: string // "HH:MM" in the report's time zone
  tz: string
  scopeType: ScopeType
  scopeValue: string
  channelIds: number[]
  locale: ReportLocale
  enabled: boolean
}

export type FormError = 'name' | 'weekday' | 'day' | 'time' | 'tz' | 'scope'

export function isReportLocale(s: string): s is ReportLocale {
  return (REPORT_LOCALES as readonly string[]).includes(s)
}

/** 540 -> "09:00" */
export function minuteToTime(m: number): string {
  const h = Math.floor(m / 60)
  return `${String(h).padStart(2, '0')}:${String(m % 60).padStart(2, '0')}`
}

/** "09:00" -> 540; anything that is not a valid HH:MM gives null. */
export function timeToMinute(s: string): number | null {
  const m = /^(\d{2}):(\d{2})$/.exec(s)
  if (!m) return null
  const h = Number(m[1])
  const min = Number(m[2])
  if (h > 23 || min > 59) return null
  return h * 60 + min
}

/** A new report: weekly on Monday 09:00 in the browser's zone, all devices, all channels. */
export function emptyForm(tz: string, uiLocale: string): ReportForm {
  return {
    name: '',
    period: 'weekly',
    sendWeekday: 1,
    sendDay: 1,
    time: '09:00',
    tz: tz || 'UTC',
    scopeType: 'global',
    scopeValue: '',
    channelIds: [],
    locale: isReportLocale(uiLocale) ? uiLocale : 'en',
    enabled: true,
  }
}

export function formFromReport(r: Report): ReportForm {
  return {
    name: r.name,
    period: r.period,
    sendWeekday: r.send_weekday,
    sendDay: r.send_day,
    time: minuteToTime(r.send_minute),
    tz: r.tz,
    scopeType: r.scope_type,
    scopeValue: r.scope_value,
    channelIds: [...r.channel_ids],
    locale: isReportLocale(r.locale) ? r.locale : 'en',
    enabled: r.enabled,
  }
}

/** The request body of POST/PUT /api/v1/reports. Call validateForm first. */
export function toInput(f: ReportForm): ReportInput {
  return {
    name: f.name.trim(),
    period: f.period,
    send_weekday: f.sendWeekday,
    send_day: f.sendDay,
    send_minute: timeToMinute(f.time) ?? 540,
    tz: f.tz.trim(),
    scope_type: f.scopeType,
    scope_value: f.scopeType === 'global' ? '' : f.scopeValue,
    channel_ids: [...f.channelIds],
    locale: f.locale,
    enabled: f.enabled,
  }
}

export function validateForm(f: ReportForm): FormError[] {
  const errors: FormError[] = []
  const name = f.name.trim()
  if (name === '' || new TextEncoder().encode(name).length > 100) errors.push('name')
  if (f.period === 'weekly' && !(Number.isInteger(f.sendWeekday) && f.sendWeekday >= 1 && f.sendWeekday <= 7)) {
    errors.push('weekday')
  }
  if (f.period === 'monthly' && !(Number.isInteger(f.sendDay) && f.sendDay >= 1 && f.sendDay <= 28)) errors.push('day')
  if (timeToMinute(f.time) === null) errors.push('time')
  if (f.tz.trim() === '') errors.push('tz')
  if (f.scopeType !== 'global' && f.scopeValue.trim() === '') errors.push('scope')
  return errors
}

/** The calendar date of ms in an IANA zone, as YYYY-MM-DD. */
export function formatDay(ms: number, tz: string): string {
  const parts = new Intl.DateTimeFormat('en-US', {
    timeZone: tz,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
  }).formatToParts(new Date(ms))
  const get = (type: string) => parts.find((p) => p.type === type)?.value ?? ''
  return `${get('year')}-${get('month')}-${get('day')}`
}

/** "2027-02-22 – 2027-02-28": the first and the last day of [start, end). */
export function periodLabel(doc: { period_start: number; period_end: number; tz: string }): string {
  return `${formatDay(doc.period_start, doc.tz)} – ${formatDay(doc.period_end - 1, doc.tz)}`
}

/** A change in percentage points: "+5.0", "-0.8", "0.0", or "—" without a value. */
export function formatChange(v: number | null | undefined): string {
  if (v === null || v === undefined || !Number.isFinite(v)) return '—'
  const r = Math.round(v * 10) / 10
  if (r === 0) return '0.0'
  return `${r > 0 ? '+' : ''}${r.toFixed(1)}`
}
```

Run: `pnpm --dir web exec vitest run src/views/reports/reportModel.test.ts`
Expected: 8 个测试通过。（这些函数已用 Node 24 的 `--experimental-strip-types` 对同样的输入实际跑过；`formatDay` 依赖 Node 自带的完整 ICU 时区数据，Node 13 起默认包含。）

- [ ] **Step 4: 加语言包文案**

在 `web/src/i18n/en.json` 的顶层对象里加入键 `reports`（**W1**：扁平键的语言包把它拍平为 `reports.title` 等）：

```json
  "reports": {
    "nav": "Reports",
    "title": "Periodic reports",
    "intro": "Weekly or monthly summaries of availability, alerts, CPU, memory and disk usage, disk forecasts, expiring certificates and domains, and traffic. Email channels receive the full report; other channels receive a short summary with a link to it here.",
    "new": "New report",
    "editTitle": "Edit report",
    "loading": "Loading…",
    "empty": "No reports yet.",
    "name": "Name",
    "schedule": "Schedule",
    "scope": "Scope",
    "channels": "Channels",
    "lastSent": "Last sent",
    "actions": "Actions",
    "weekly": "Weekly report",
    "monthly": "Monthly report",
    "disabled": "not sent on schedule",
    "never": "Never",
    "edit": "Edit",
    "sendNow": "Send now",
    "history": "History",
    "delete": "Delete",
    "confirmDelete": "Delete the report \"{name}\" and its stored history?",
    "deleted": "Report deleted.",
    "saved": "Report saved.",
    "sentNow": "\"{name}\" for {period} was sent.",
    "period": "Period",
    "periodHelp": "A weekly report covers the previous Monday-to-Sunday week, a monthly report the previous calendar month, whatever the sending day.",
    "sendWeekday": "Send on",
    "sendDay": "Day of the month (1–28)",
    "dayOfMonth": "Day {day} of the month,",
    "sendTime": "Time",
    "tz": "Time zone",
    "tzHelp": "The sending time and the report periods follow this time zone, including daylight saving changes.",
    "scopeGlobal": "All devices",
    "scopeGroup": "Group",
    "scopeDevice": "Device",
    "scopeGroupValue": "Group {group}",
    "scopeDeviceValue": "Device {device}",
    "allChannels": "All enabled channels",
    "channelsHelp": "Leave all unchecked to use every enabled channel.",
    "locale": "Report language",
    "enabled": "Send on schedule",
    "cancel": "Cancel",
    "save": "Save",
    "errName": "Enter a name of up to 100 bytes.",
    "errDay": "Choose a day from 1 to 28.",
    "errTime": "Enter a time as HH:MM.",
    "errTz": "Enter an IANA time zone such as Asia/Shanghai.",
    "errScope": "Choose a group or a device.",
    "weekday1": "Monday",
    "weekday2": "Tuesday",
    "weekday3": "Wednesday",
    "weekday4": "Thursday",
    "weekday5": "Friday",
    "weekday6": "Saturday",
    "weekday7": "Sunday",
    "historyPick": "Report for",
    "historyEmpty": "No report has been generated yet. Use “Send now” or wait for the next scheduled send; the last 12 are kept.",
    "generatedAt": "generated {time}",
    "availability": "Availability",
    "device": "Device",
    "alerts": "Alerts",
    "alertCounts": "{total} alerts (critical {critical}, warning {warning}, info {info})",
    "total": "Total",
    "critical": "Critical",
    "warning": "Warning",
    "info": "Info",
    "resources": "CPU, memory and disk",
    "metric": {
      "cpu": "CPU",
      "mem": "Memory",
      "disk": "Disk"
    },
    "avg": "Avg",
    "peak": "Peak",
    "change": "Change",
    "resourcesNote": "Disk is the fullest mount point. Change is in percentage points against the previous period.",
    "forecasts": "Disks predicted to be full within 14 days",
    "days": "{n} days",
    "expiring": "Certificates and domains expiring within 30 days",
    "kindTls": "certificate",
    "kindDomain": "domain",
    "hub": "hub",
    "traffic": "Traffic in the current billing cycle",
    "cycleStart": "Cycle start",
    "used": "Used",
    "quota": "Quota",
    "share": "Share",
    "noQuota": "No quota",
    "none": "None."
  }
```

在 `web/src/i18n/zh-CN.json` 的顶层对象里加入同样的键：

```json
  "reports": {
    "nav": "定期报告",
    "title": "定期报告",
    "intro": "按周或按月汇总可用率、告警、CPU/内存/磁盘使用、磁盘将满预测、即将到期的证书与域名以及流量。邮件渠道收到完整报告；其他渠道收到简短摘要和指向本页报告的链接。",
    "new": "新建报告",
    "editTitle": "编辑报告",
    "loading": "加载中…",
    "empty": "还没有报告。",
    "name": "名称",
    "schedule": "发送时间",
    "scope": "范围",
    "channels": "通知渠道",
    "lastSent": "上次发送",
    "actions": "操作",
    "weekly": "周报",
    "monthly": "月报",
    "disabled": "不按计划发送",
    "never": "从未",
    "edit": "编辑",
    "sendNow": "立即发送",
    "history": "历史",
    "delete": "删除",
    "confirmDelete": "删除报告「{name}」及其已保存的历史？",
    "deleted": "报告已删除。",
    "saved": "报告已保存。",
    "sentNow": "已发送「{name}」（{period}）。",
    "period": "周期",
    "periodHelp": "周报统计上一个完整的周一至周日，月报统计上一个完整的自然月，与哪天发送无关。",
    "sendWeekday": "发送日",
    "sendDay": "每月几号（1–28）",
    "dayOfMonth": "每月 {day} 日",
    "sendTime": "时刻",
    "tz": "时区",
    "tzHelp": "发送时刻与报告周期都按这个时区计算，包括夏令时切换。",
    "scopeGlobal": "全部设备",
    "scopeGroup": "分组",
    "scopeDevice": "设备",
    "scopeGroupValue": "分组 {group}",
    "scopeDeviceValue": "设备 {device}",
    "allChannels": "全部启用的渠道",
    "channelsHelp": "都不勾选表示发到全部启用的渠道。",
    "locale": "报告语言",
    "enabled": "按计划发送",
    "cancel": "取消",
    "save": "保存",
    "errName": "请输入不超过 100 字节的名称。",
    "errDay": "请选择 1 到 28 之间的日期。",
    "errTime": "请按 HH:MM 输入时刻。",
    "errTz": "请输入 IANA 时区名，例如 Asia/Shanghai。",
    "errScope": "请选择分组或设备。",
    "weekday1": "周一",
    "weekday2": "周二",
    "weekday3": "周三",
    "weekday4": "周四",
    "weekday5": "周五",
    "weekday6": "周六",
    "weekday7": "周日",
    "historyPick": "报告周期",
    "historyEmpty": "还没有生成过报告。可以点「立即发送」，或等待下一次定时发送；最多保留最近 12 份。",
    "generatedAt": "生成于 {time}",
    "availability": "可用率",
    "device": "设备",
    "alerts": "告警",
    "alertCounts": "告警 {total} 次（严重 {critical}，警告 {warning}，提示 {info}）",
    "total": "合计",
    "critical": "严重",
    "warning": "警告",
    "info": "提示",
    "resources": "CPU、内存与磁盘",
    "metric": {
      "cpu": "CPU",
      "mem": "内存",
      "disk": "磁盘"
    },
    "avg": "平均",
    "peak": "峰值",
    "change": "变化",
    "resourcesNote": "磁盘取最满的挂载点。变化为与上一周期相比的百分点差。",
    "forecasts": "预计 14 天内写满的磁盘",
    "days": "{n} 天",
    "expiring": "30 天内到期的证书与域名",
    "kindTls": "证书",
    "kindDomain": "域名",
    "hub": "服务端",
    "traffic": "当前计费周期的流量",
    "cycleStart": "周期开始",
    "used": "已用",
    "quota": "额度",
    "share": "占比",
    "noQuota": "不限",
    "none": "无。"
  }
```

- [ ] **Step 5: 写页面的失败测试**

写入 `web/src/views/reports/ReportsView.test.ts`：

```ts
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { apiFetch } from '@/api/client'
import { pushToast } from '@/components/toast'
import { mountOptions } from '@/test/mount'
import ReportsView from './ReportsView.vue'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/components/toast', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/components/toast')>()), pushToast: vi.fn() }))
vi.mock('@/utils/timezones', () => ({ timeZones: () => ['UTC', 'Asia/Shanghai'], localTimeZone: () => 'Asia/Shanghai' }))

const report = {
  id: 7,
  name: 'Weekly ops',
  period: 'weekly',
  send_weekday: 1,
  send_day: 1,
  send_minute: 540,
  tz: 'Asia/Shanghai',
  scope_type: 'global',
  scope_value: '',
  channel_ids: [],
  locale: 'en',
  enabled: true,
  last_sent_at: null,
  created_at: 1,
}

beforeEach(() => {
  vi.mocked(apiFetch).mockReset()
  vi.mocked(pushToast).mockReset()
  vi.mocked(apiFetch).mockImplementation(async (method: string, path: string, body?: unknown) => {
    if (method === 'GET' && path === '/api/v1/reports') return { items: [report], next_cursor: null }
    if (method === 'GET' && path === '/api/v1/channels') return { items: [{ id: 3, name: 'ops mail' }], next_cursor: null }
    if (method === 'GET' && path === '/api/v1/overview') {
      return { summary: {}, groups: ['prod'], devices: [{ id: 5, name: 'web-1', group: 'prod' }] }
    }
    if (method === 'POST' && path === '/api/v1/reports') return { ...report, ...(body as object), id: 8 }
    if (method === 'POST' && path === '/api/v1/reports/7/send-now') {
      return { period_start: 1803225600000, period_end: 1803830400000, tz: 'Asia/Shanghai' }
    }
    throw new Error(`unexpected request ${method} ${path}`)
  })
})

describe('ReportsView', () => {
  it('lists the reports with their schedule', async () => {
    const wrapper = mount(ReportsView, mountOptions())
    await flushPromises()
    const row = wrapper.get('[data-test="report-row-7"]').text()
    expect(row).toContain('Weekly ops')
    expect(row).toContain('Monday 09:00 (Asia/Shanghai)')
    expect(row).toContain('All devices')
    expect(row).toContain('All enabled channels')
    expect(row).toContain('Never')
  })

  it('creates a report with the defaults', async () => {
    const wrapper = mount(ReportsView, mountOptions())
    await flushPromises()
    await wrapper.get('[data-test="report-new"]').trigger('click')
    await wrapper.get('[data-test="report-name"]').setValue('Fleet weekly')
    await wrapper.get('[data-test="report-channel-3"]').setValue(true)
    await wrapper.get('[data-test="report-save"]').trigger('click')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('POST', '/api/v1/reports', {
      name: 'Fleet weekly',
      period: 'weekly',
      send_weekday: 1,
      send_day: 1,
      send_minute: 540,
      tz: 'Asia/Shanghai',
      scope_type: 'global',
      scope_value: '',
      channel_ids: [3],
      locale: 'en',
      enabled: true,
    })
    expect(pushToast).toHaveBeenCalledWith({ kind: 'success', message: 'Report saved.' })
  })

  it('does not send an invalid form', async () => {
    const wrapper = mount(ReportsView, mountOptions())
    await flushPromises()
    await wrapper.get('[data-test="report-new"]').trigger('click')
    await wrapper.get('[data-test="report-save"]').trigger('click')
    await flushPromises()
    expect(vi.mocked(apiFetch).mock.calls.filter(([method]) => method === 'POST')).toHaveLength(0)
    expect(wrapper.text()).toContain('Enter a name of up to 100 bytes.')
  })

  it('sends a report now and names the period', async () => {
    const wrapper = mount(ReportsView, mountOptions())
    await flushPromises()
    await wrapper.get('[data-test="report-send-7"]').trigger('click')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('POST', '/api/v1/reports/7/send-now')
    expect(pushToast).toHaveBeenCalledWith({ kind: 'success', message: '"Weekly ops" for 2027-02-22 – 2027-02-28 was sent.' })
  })
})
```

写入 `web/src/views/reports/ReportHistoryView.test.ts`：

```ts
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError, apiFetch } from '@/api/client'
import { mountOptions } from '@/test/mount'
import ReportHistoryView from './ReportHistoryView.vue'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

// The hand-worked example of the backend (Task 9), as the history API returns it.
const newest = {
  version: 1,
  report_id: 7,
  name: 'Weekly ops',
  period: 'weekly',
  tz: 'UTC',
  locale: 'en',
  scope_type: 'global',
  scope_value: '',
  scope_name: '',
  period_start: 1803254400000,
  period_end: 1803859200000,
  prev_start: 1802649600000,
  generated_at: 1803891600000,
  device_count: 3,
  availability: [
    { device_id: 1, device_name: 'web-1', percent: 96.43 },
    { device_id: 2, device_name: 'db-1', percent: 100 },
  ],
  alerts: {
    total: 5,
    critical: 1,
    warning: 3,
    info: 1,
    top_devices: [{ device_id: 1, device_name: 'web-1', total: 3, critical: 1, warning: 2, info: 0 }],
  },
  resources: [
    {
      device_id: 1,
      device_name: 'web-1',
      cpu: { avg: 25, peak: 50, avg_change: 5, peak_change: 20 },
      mem: { avg: 33.37, peak: 36, avg_change: null, peak_change: null },
      disk: { avg: 81, peak: 90, avg_change: 2, peak_change: 10 },
    },
  ],
  disk_forecasts: [{ device_id: 2, device_name: 'db-1', mount: '/var', days: 10 }],
  expiring: [{ probe_id: 12, name: 'example.com', kind: 'domain', device_id: 0, device_name: '', days_left: 3 }],
  traffic: [
    { device_id: 2, device_name: 'db-1', cycle_start: 1803859200000, used_bytes: 429496729600, quota_bytes: 1099511627776, percent: 39.06 },
  ],
}
const older = { ...newest, name: 'Older week', period_start: 1802649600000, period_end: 1803254400000, prev_start: 1802044800000 }

beforeEach(() => {
  vi.mocked(apiFetch).mockReset()
})

describe('ReportHistoryView', () => {
  it('shows the newest stored report', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ items: [newest, older], next_cursor: null })
    const wrapper = mount(ReportHistoryView, { ...mountOptions(), props: { id: 7 } })
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/reports/7/history')
    const text = wrapper.get('[data-test="history-doc"]').text()
    expect(text).toContain('Weekly report: Weekly ops')
    expect(text).toContain('2027-02-22 – 2027-02-28 (UTC)')
    expect(text).toContain('96.43%')
    expect(wrapper.get('[data-test="history-alerts"]').text()).toBe('5 alerts (critical 1, warning 3, info 1)')
    const resources = wrapper.get('[data-test="history-resources"]').text()
    expect(resources).toContain('25.0%')
    expect(resources).toContain('+5.0')
    expect(resources).toContain('—')
    expect(text).toContain('db-1 /var — 10.0 days')
    expect(text).toContain('example.com (domain, hub) — 3.0 days')
    expect(text).toContain('400.0 GiB')
  })

  it('opens the period named in the link of a notification', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ items: [newest, older], next_cursor: null })
    const wrapper = mount(ReportHistoryView, { ...mountOptions(), props: { id: 7, period: older.period_start } })
    await flushPromises()
    expect(wrapper.get('[data-test="history-doc"]').text()).toContain('Older week')
    expect((wrapper.get('[data-test="history-select"]').element as HTMLSelectElement).value).toBe(String(older.period_start))
  })

  it('explains an empty history and shows errors', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ items: [], next_cursor: null })
    const empty = mount(ReportHistoryView, { ...mountOptions(), props: { id: 7 } })
    await flushPromises()
    expect(empty.get('[data-test="history-empty"]').text()).toContain('the last 12 are kept')

    vi.mocked(apiFetch).mockRejectedValue(new ApiError(404, 'not_found', 'report not found'))
    const missing = mount(ReportHistoryView, { ...mountOptions(), props: { id: 9 } })
    await flushPromises()
    expect(missing.get('[role="alert"]').text()).toBe('report not found')
  })
})
```

Run: `pnpm --dir web exec vitest run src/views/reports/`
Expected: 两个新测试文件 FAIL，`Failed to resolve import "./ReportsView.vue"` / `"./ReportHistoryView.vue"`；`reportModel.test.ts` 仍通过。

- [ ] **Step 6: 写列表与编辑页面**

写入 `web/src/views/reports/ReportsView.vue`：

```vue
<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ApiError } from '@/api/client'
import AppDialog from '@/components/Dialog.vue'
import GlassCard from '@/components/GlassCard.vue'
import { pushToast } from '@/components/toast'
import { confirmAction } from '@/composables/useConfirm'
import { useOverviewStore } from '@/stores/overview'
import { formatDateTime } from '@/utils/format'
import { localTimeZone, timeZones } from '@/utils/timezones'
import {
  LOCALE_NAMES,
  REPORT_LOCALES,
  emptyForm,
  formFromReport,
  minuteToTime,
  periodLabel,
  toInput,
  validateForm,
  type FormError,
  type ReportForm,
} from './reportModel'
import {
  createReport,
  deleteReport,
  listChannelOptions,
  listReports,
  sendReportNow,
  updateReport,
  type ChannelOption,
  type Report,
} from './reportsApi'

const { t, locale } = useI18n()
const directory = useOverviewStore()

const reports = ref<Report[]>([])
const channels = ref<ChannelOption[]>([])
const loading = ref(true)
const loadError = ref('')

const dialogOpen = ref(false)
const editingId = ref<number | null>(null)
const form = ref<ReportForm>(emptyForm(localTimeZone(), locale.value))
const showErrors = ref(false)
const serverError = ref('')
const saving = ref(false)
const sendingId = ref<number | null>(null)
const zones = timeZones()

const errors = computed<FormError[]>(() => (showErrors.value ? validateForm(form.value) : []))

async function load(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    const [list, chans] = await Promise.all([listReports(), listChannelOptions(), directory.ensureLoaded()])
    reports.value = list
    channels.value = chans
  } catch (err) {
    loadError.value = err instanceof ApiError ? err.message : String(err)
  } finally {
    loading.value = false
  }
}

onMounted(load)

function weekdayName(n: number): string {
  return t(`reports.weekday${n}`)
}

function scheduleText(r: Report): string {
  const when = r.period === 'weekly' ? weekdayName(r.send_weekday) : t('reports.dayOfMonth', { day: r.send_day })
  return `${when} ${minuteToTime(r.send_minute)} (${r.tz})`
}

function scopeText(r: Report): string {
  if (r.scope_type === 'group') return t('reports.scopeGroupValue', { group: r.scope_value })
  if (r.scope_type === 'device') return t('reports.scopeDeviceValue', { device: directory.deviceName(Number(r.scope_value)) })
  return t('reports.scopeGlobal')
}

function channelText(r: Report): string {
  if (r.channel_ids.length === 0) return t('reports.allChannels')
  return r.channel_ids.map((id) => channels.value.find((c) => c.id === id)?.name ?? `#${id}`).join(', ')
}

function openCreate(): void {
  editingId.value = null
  form.value = emptyForm(localTimeZone(), locale.value)
  showErrors.value = false
  serverError.value = ''
  dialogOpen.value = true
}

function openEdit(r: Report): void {
  editingId.value = r.id
  form.value = formFromReport(r)
  showErrors.value = false
  serverError.value = ''
  dialogOpen.value = true
}

function toggleChannel(id: number, on: boolean): void {
  const ids = form.value.channelIds.filter((x) => x !== id)
  form.value.channelIds = on ? [...ids, id] : ids
}

async function save(): Promise<void> {
  showErrors.value = true
  if (validateForm(form.value).length > 0) return
  saving.value = true
  serverError.value = ''
  try {
    const input = toInput(form.value)
    if (editingId.value === null) {
      await createReport(input)
    } else {
      await updateReport(editingId.value, input)
    }
    dialogOpen.value = false
    pushToast({ kind: 'success', message: t('reports.saved') })
    reports.value = await listReports()
  } catch (err) {
    serverError.value = err instanceof ApiError ? err.message : String(err)
  } finally {
    saving.value = false
  }
}

async function sendNow(r: Report): Promise<void> {
  sendingId.value = r.id
  try {
    const doc = await sendReportNow(r.id)
    pushToast({ kind: 'success', message: t('reports.sentNow', { name: r.name, period: periodLabel(doc) }) })
  } catch (err) {
    pushToast({ kind: 'error', message: err instanceof ApiError ? err.message : String(err) })
  } finally {
    sendingId.value = null
  }
}

async function remove(r: Report): Promise<void> {
  const ok = await confirmAction({
    title: t('reports.delete'),
    message: t('reports.confirmDelete', { name: r.name }),
    confirmLabel: t('reports.delete'),
    danger: true,
  })
  if (!ok) return
  try {
    await deleteReport(r.id)
    reports.value = reports.value.filter((x) => x.id !== r.id)
    pushToast({ kind: 'success', message: t('reports.deleted') })
  } catch (err) {
    pushToast({ kind: 'error', message: err instanceof ApiError ? err.message : String(err) })
  }
}
</script>

<template>
  <div class="reports-page">
    <GlassCard>
      <header class="reports-head">
        <h1>{{ t('reports.title') }}</h1>
        <button type="button" data-test="report-new" @click="openCreate">{{ t('reports.new') }}</button>
      </header>
      <p class="reports-hint">{{ t('reports.intro') }}</p>

      <p v-if="loading">{{ t('reports.loading') }}</p>
      <p v-else-if="loadError" role="alert">{{ loadError }}</p>
      <p v-else-if="reports.length === 0" data-test="reports-empty">{{ t('reports.empty') }}</p>
      <table v-else class="reports-table">
        <thead>
          <tr>
            <th>{{ t('reports.name') }}</th>
            <th>{{ t('reports.schedule') }}</th>
            <th>{{ t('reports.scope') }}</th>
            <th>{{ t('reports.channels') }}</th>
            <th>{{ t('reports.lastSent') }}</th>
            <th>{{ t('reports.actions') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="r in reports" :key="r.id" :data-test="`report-row-${r.id}`">
            <td>
              {{ r.name }}
              <small>{{ r.period === 'weekly' ? t('reports.weekly') : t('reports.monthly') }}</small>
              <small v-if="!r.enabled">· {{ t('reports.disabled') }}</small>
            </td>
            <td>{{ scheduleText(r) }}</td>
            <td>{{ scopeText(r) }}</td>
            <td>{{ channelText(r) }}</td>
            <td>{{ r.last_sent_at ? formatDateTime(r.last_sent_at, locale) : t('reports.never') }}</td>
            <td class="reports-actions">
              <button type="button" :data-test="`report-edit-${r.id}`" @click="openEdit(r)">{{ t('reports.edit') }}</button>
              <button
                type="button"
                :disabled="sendingId === r.id"
                :data-test="`report-send-${r.id}`"
                @click="sendNow(r)"
              >
                {{ t('reports.sendNow') }}
              </button>
              <RouterLink :to="`/settings/reports/${r.id}/history`">{{ t('reports.history') }}</RouterLink>
              <button type="button" :data-test="`report-delete-${r.id}`" @click="remove(r)">{{ t('reports.delete') }}</button>
            </td>
          </tr>
        </tbody>
      </table>
    </GlassCard>

    <AppDialog
      :open="dialogOpen"
      :title="editingId === null ? t('reports.new') : t('reports.editTitle')"
      @update:open="dialogOpen = $event"
    >
      <form class="report-form" novalidate @submit.prevent="save">
        <label>
          <span>{{ t('reports.name') }}</span>
          <input v-model="form.name" type="text" maxlength="100" data-test="report-name" :aria-invalid="errors.includes('name')" />
          <small v-if="errors.includes('name')" class="report-error">{{ t('reports.errName') }}</small>
        </label>

        <label>
          <span>{{ t('reports.period') }}</span>
          <select v-model="form.period" data-test="report-period">
            <option value="weekly">{{ t('reports.weekly') }}</option>
            <option value="monthly">{{ t('reports.monthly') }}</option>
          </select>
          <small>{{ t('reports.periodHelp') }}</small>
        </label>

        <label v-if="form.period === 'weekly'">
          <span>{{ t('reports.sendWeekday') }}</span>
          <select v-model.number="form.sendWeekday" data-test="report-weekday">
            <option v-for="n in 7" :key="n" :value="n">{{ weekdayName(n) }}</option>
          </select>
        </label>
        <label v-else>
          <span>{{ t('reports.sendDay') }}</span>
          <input v-model.number="form.sendDay" type="number" min="1" max="28" step="1" data-test="report-day" :aria-invalid="errors.includes('day')" />
          <small v-if="errors.includes('day')" class="report-error">{{ t('reports.errDay') }}</small>
        </label>

        <label>
          <span>{{ t('reports.sendTime') }}</span>
          <input v-model="form.time" type="time" step="60" data-test="report-time" :aria-invalid="errors.includes('time')" />
          <small v-if="errors.includes('time')" class="report-error">{{ t('reports.errTime') }}</small>
        </label>

        <label>
          <span>{{ t('reports.tz') }}</span>
          <input v-model="form.tz" type="text" list="report-zones" data-test="report-tz" :aria-invalid="errors.includes('tz')" />
          <datalist id="report-zones">
            <option v-for="z in zones" :key="z" :value="z" />
          </datalist>
          <small v-if="errors.includes('tz')" class="report-error">{{ t('reports.errTz') }}</small>
          <small v-else>{{ t('reports.tzHelp') }}</small>
        </label>

        <label>
          <span>{{ t('reports.scope') }}</span>
          <select v-model="form.scopeType" data-test="report-scope-type" @change="form.scopeValue = ''">
            <option value="global">{{ t('reports.scopeGlobal') }}</option>
            <option value="group">{{ t('reports.scopeGroup') }}</option>
            <option value="device">{{ t('reports.scopeDevice') }}</option>
          </select>
        </label>
        <label v-if="form.scopeType === 'group'">
          <span>{{ t('reports.scopeGroup') }}</span>
          <select v-model="form.scopeValue" data-test="report-scope-group" :aria-invalid="errors.includes('scope')">
            <option v-for="g in directory.groups" :key="g" :value="g">{{ g }}</option>
          </select>
        </label>
        <label v-if="form.scopeType === 'device'">
          <span>{{ t('reports.scopeDevice') }}</span>
          <select v-model="form.scopeValue" data-test="report-scope-device" :aria-invalid="errors.includes('scope')">
            <option v-for="d in directory.devices" :key="d.id" :value="String(d.id)">{{ d.name }}</option>
          </select>
        </label>
        <small v-if="errors.includes('scope')" class="report-error">{{ t('reports.errScope') }}</small>

        <fieldset>
          <legend>{{ t('reports.channels') }}</legend>
          <small>{{ t('reports.channelsHelp') }}</small>
          <label v-for="c in channels" :key="c.id" class="report-check">
            <input
              type="checkbox"
              :checked="form.channelIds.includes(c.id)"
              :data-test="`report-channel-${c.id}`"
              @change="toggleChannel(c.id, ($event.target as HTMLInputElement).checked)"
            />
            {{ c.name }}
          </label>
        </fieldset>

        <label>
          <span>{{ t('reports.locale') }}</span>
          <select v-model="form.locale" data-test="report-locale">
            <option v-for="l in REPORT_LOCALES" :key="l" :value="l">{{ LOCALE_NAMES[l] }}</option>
          </select>
        </label>

        <label class="report-check">
          <input v-model="form.enabled" type="checkbox" data-test="report-enabled" />
          {{ t('reports.enabled') }}
        </label>

        <p v-if="serverError" role="alert" class="report-error">{{ serverError }}</p>
      </form>
      <template #footer>
        <button type="button" @click="dialogOpen = false">{{ t('reports.cancel') }}</button>
        <button type="button" :disabled="saving" data-test="report-save" @click="save">{{ t('reports.save') }}</button>
      </template>
    </AppDialog>
  </div>
</template>

<style scoped>
.reports-page {
  display: grid;
  gap: 16px;
}
.reports-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
}
.reports-hint {
  opacity: 0.75;
  margin-top: 0;
}
.reports-table {
  width: 100%;
  border-collapse: collapse;
}
.reports-table th,
.reports-table td {
  text-align: left;
  padding: 8px;
  vertical-align: top;
}
.reports-table small {
  display: block;
  opacity: 0.7;
}
.reports-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.report-form {
  display: grid;
  gap: 12px;
}
.report-form label {
  display: grid;
  gap: 4px;
}
.report-form .report-check {
  display: flex;
  align-items: center;
  gap: 8px;
}
.report-form small {
  opacity: 0.75;
}
.report-error {
  color: #d92d20;
  opacity: 1;
}
@media (max-width: 720px) {
  .reports-table thead {
    display: none;
  }
  .reports-table tr,
  .reports-table td {
    display: block;
  }
}
</style>
```

- [ ] **Step 7: 写历史页面**

写入 `web/src/views/reports/ReportHistoryView.vue`：

```vue
<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ApiError } from '@/api/client'
import GlassCard from '@/components/GlassCard.vue'
import { formatBytes, formatDateTime, formatPercent } from '@/utils/format'
import { formatChange, formatDay, periodLabel } from './reportModel'
import { reportHistory, type ReportDoc } from './reportsApi'

// Route: /settings/reports/:id/history?period=<period_start>; the router
// passes both as props.
const props = defineProps<{ id: number; period?: number | null }>()
const { t, locale } = useI18n()

const docs = ref<ReportDoc[]>([])
const selected = ref<number | null>(null)
const loading = ref(true)
const loadError = ref('')

const doc = computed<ReportDoc | null>(() => docs.value.find((d) => d.period_start === selected.value) ?? null)

onMounted(async () => {
  try {
    docs.value = await reportHistory(props.id)
    const wanted = docs.value.find((d) => d.period_start === props.period)
    selected.value = (wanted ?? docs.value[0])?.period_start ?? null
  } catch (err) {
    loadError.value = err instanceof ApiError ? err.message : String(err)
  } finally {
    loading.value = false
  }
})

function days(v: number): string {
  return t('reports.days', { n: v.toFixed(1) })
}

function scopeText(d: ReportDoc): string {
  if (d.scope_type === 'group') return t('reports.scopeGroupValue', { group: d.scope_name })
  if (d.scope_type === 'device') return t('reports.scopeDeviceValue', { device: d.scope_name })
  return t('reports.scopeGlobal')
}
</script>

<template>
  <div class="report-history">
    <GlassCard>
      <header class="history-head">
        <RouterLink to="/settings/reports">← {{ t('reports.title') }}</RouterLink>
        <label v-if="docs.length > 0">
          <span>{{ t('reports.historyPick') }}</span>
          <select v-model.number="selected" data-test="history-select">
            <option v-for="d in docs" :key="d.period_start" :value="d.period_start">{{ periodLabel(d) }}</option>
          </select>
        </label>
      </header>

      <p v-if="loading">{{ t('reports.loading') }}</p>
      <p v-else-if="loadError" role="alert">{{ loadError }}</p>
      <p v-else-if="!doc" data-test="history-empty">{{ t('reports.historyEmpty') }}</p>
      <article v-else data-test="history-doc">
        <h1>
          {{ doc.period === 'weekly' ? t('reports.weekly') : t('reports.monthly') }}: {{ doc.name }}
        </h1>
        <p class="history-sub">
          {{ periodLabel(doc) }} ({{ doc.tz }}) · {{ scopeText(doc) }} ·
          {{ t('reports.generatedAt', { time: formatDateTime(doc.generated_at, locale) }) }}
        </p>

        <h2>{{ t('reports.availability') }}</h2>
        <table v-if="doc.availability.length > 0" class="history-table">
          <thead>
            <tr>
              <th>{{ t('reports.device') }}</th>
              <th class="num">{{ t('reports.availability') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="a in doc.availability" :key="a.device_id">
              <td>{{ a.device_name }}</td>
              <td class="num" :class="{ low: a.percent < 99 }">{{ formatPercent(a.percent, 2) }}</td>
            </tr>
          </tbody>
        </table>
        <p v-else>{{ t('reports.none') }}</p>

        <h2>{{ t('reports.alerts') }}</h2>
        <p data-test="history-alerts">
          {{
            t('reports.alertCounts', {
              total: doc.alerts.total,
              critical: doc.alerts.critical,
              warning: doc.alerts.warning,
              info: doc.alerts.info,
            })
          }}
        </p>
        <table v-if="doc.alerts.top_devices.length > 0" class="history-table">
          <thead>
            <tr>
              <th>{{ t('reports.device') }}</th>
              <th class="num">{{ t('reports.total') }}</th>
              <th class="num">{{ t('reports.critical') }}</th>
              <th class="num">{{ t('reports.warning') }}</th>
              <th class="num">{{ t('reports.info') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="a in doc.alerts.top_devices" :key="a.device_id">
              <td>{{ a.device_name }}</td>
              <td class="num">{{ a.total }}</td>
              <td class="num">{{ a.critical }}</td>
              <td class="num">{{ a.warning }}</td>
              <td class="num">{{ a.info }}</td>
            </tr>
          </tbody>
        </table>

        <h2>{{ t('reports.resources') }}</h2>
        <table v-if="doc.resources.length > 0" class="history-table" data-test="history-resources">
          <thead>
            <tr>
              <th>{{ t('reports.device') }}</th>
              <th v-for="m in ['cpu', 'mem', 'disk']" :key="m" colspan="3">{{ t(`reports.metric.${m}`) }}</th>
            </tr>
            <tr>
              <th></th>
              <template v-for="m in ['cpu', 'mem', 'disk']" :key="m">
                <th class="num">{{ t('reports.avg') }}</th>
                <th class="num">{{ t('reports.peak') }}</th>
                <th class="num">{{ t('reports.change') }}</th>
              </template>
            </tr>
          </thead>
          <tbody>
            <tr v-for="r in doc.resources" :key="r.device_id">
              <td>{{ r.device_name }}</td>
              <template v-for="(s, i) in [r.cpu, r.mem, r.disk]" :key="i">
                <td class="num">{{ formatPercent(s.avg) }}</td>
                <td class="num">{{ formatPercent(s.peak) }}</td>
                <td class="num">{{ formatChange(s.avg_change) }}</td>
              </template>
            </tr>
          </tbody>
        </table>
        <p v-else>{{ t('reports.none') }}</p>
        <p class="history-note">{{ t('reports.resourcesNote') }}</p>

        <h2>{{ t('reports.forecasts') }}</h2>
        <ul v-if="doc.disk_forecasts.length > 0">
          <li v-for="f in doc.disk_forecasts" :key="`${f.device_id}:${f.mount}`">
            {{ f.device_name }} {{ f.mount }} — {{ days(f.days) }}
          </li>
        </ul>
        <p v-else>{{ t('reports.none') }}</p>

        <h2>{{ t('reports.expiring') }}</h2>
        <ul v-if="doc.expiring.length > 0">
          <li v-for="e in doc.expiring" :key="e.probe_id">
            {{ e.name }} ({{ e.kind === 'tls' ? t('reports.kindTls') : t('reports.kindDomain') }},
            {{ e.device_id === 0 ? t('reports.hub') : e.device_name }}) — {{ days(e.days_left) }}
          </li>
        </ul>
        <p v-else>{{ t('reports.none') }}</p>

        <h2>{{ t('reports.traffic') }}</h2>
        <table v-if="doc.traffic.length > 0" class="history-table">
          <thead>
            <tr>
              <th>{{ t('reports.device') }}</th>
              <th>{{ t('reports.cycleStart') }}</th>
              <th class="num">{{ t('reports.used') }}</th>
              <th class="num">{{ t('reports.quota') }}</th>
              <th class="num">{{ t('reports.share') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="tr in doc.traffic" :key="tr.device_id">
              <td>{{ tr.device_name }}</td>
              <td>{{ formatDay(tr.cycle_start, doc.tz) }}</td>
              <td class="num">{{ formatBytes(tr.used_bytes) }}</td>
              <td class="num">{{ tr.quota_bytes > 0 ? formatBytes(tr.quota_bytes) : t('reports.noQuota') }}</td>
              <td class="num">{{ formatPercent(tr.percent) }}</td>
            </tr>
          </tbody>
        </table>
        <p v-else>{{ t('reports.none') }}</p>
      </article>
    </GlassCard>
  </div>
</template>

<style scoped>
.history-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
}
.history-head label {
  display: flex;
  align-items: center;
  gap: 8px;
}
.history-sub,
.history-note {
  opacity: 0.75;
}
.history-table {
  width: 100%;
  border-collapse: collapse;
}
.history-table th,
.history-table td {
  text-align: left;
  padding: 6px 8px;
}
.history-table .num {
  text-align: right;
  font-variant-numeric: tabular-nums;
}
.history-table .low {
  color: #d92d20;
  font-weight: 600;
}
@media (max-width: 720px) {
  .history-table {
    display: block;
    overflow-x: auto;
  }
}
</style>
```

- [ ] **Step 8: 运行，确认通过**

Run: `pnpm --dir web exec vitest run src/views/reports/`
Expected: `reportModel.test.ts`（8）、`ReportsView.test.ts`（4）、`ReportHistoryView.test.ts`（3）全部通过。

- [ ] **Step 9: 路由与导航**

9.1 第 1 期的设置页是带 `children` 的父路由 `/settings`（`SettingsLayout.vue` 渲染设置导航与 `<RouterView>`）。在 `web/src/router.ts` 的 `children` 数组里、`settings-rules` 那一行之后加两个子路由（子路由名沿用 `settings-` 前缀）：

```ts
      { path: 'reports', name: 'settings-reports', component: () => import('./views/reports/ReportsView.vue'), meta: { minRole: 'operator', titleKey: 'reports.nav' } },
      {
        path: 'reports/:id(\\d+)/history',
        name: 'settings-report-history',
        component: () => import('./views/reports/ReportHistoryView.vue'),
        props: (route) => ({
          id: Number(route.params.id),
          period: typeof route.query.period === 'string' ? Number(route.query.period) : null,
        }),
        meta: { minRole: 'operator', titleKey: 'reports.title' },
      },
```

（页面里的链接 `/settings/reports/${r.id}/history` 与 `/settings/reports` 是完整路径，与这两个子路由对应；通知里面板链接的格式 `/settings/reports/<id>/history?period=<period_start>` 见 Task 12。）

9.2 `web/src/components/layout/nav.ts` 里把 `export const SETTINGS_NAV …` 整段（p2-06 Task 20 Step 7 的八项版本）替换为（`SettingsNav.vue` 按它渲染，无需修改）：

```ts
export const SETTINGS_NAV: readonly NavItem[] = [
  { name: 'settings-devices', labelKey: 'settings.nav.devices', minRole: 'operator', icon: 'gear' },
  { name: 'settings-rules', labelKey: 'settings.nav.rules', minRole: 'operator', icon: 'gear' },
  { name: 'settings-reports', labelKey: 'reports.nav', minRole: 'operator', icon: 'gear' },
  { name: 'settings-channels', labelKey: 'settings.nav.channels', minRole: 'operator', icon: 'gear' },
  { name: 'settings-silences', labelKey: 'settings.nav.silences', minRole: 'operator', icon: 'gear' },
  { name: 'settings-status-pages', labelKey: 'statusPages.nav', minRole: 'operator', icon: 'gear' },
  { name: 'settings-users', labelKey: 'settings.nav.users', minRole: 'admin', icon: 'gear' },
  { name: 'settings-audit', labelKey: 'settings.nav.audit', minRole: 'admin', icon: 'gear' },
  { name: 'settings-system', labelKey: 'settings.nav.system', minRole: 'admin', icon: 'gear' },
]
```

（若执行时 `SETTINGS_NAV` 已被更晚的计划加过别的项，保留它们，只在 `settings-rules` 之后插入 `settings-reports` 这一行。）

`web/src/components/layout/nav.test.ts` 里关于 `SETTINGS_NAV` 的两条断言改为：

```ts
    expect(visibleNav(SETTINGS_NAV, 'operator').map((i) => i.name)).toEqual([
      'settings-devices', 'settings-rules', 'settings-reports', 'settings-channels', 'settings-silences', 'settings-status-pages',
    ])
    expect(visibleNav(SETTINGS_NAV, 'admin')).toHaveLength(9)
```

Run: `pnpm --dir web exec vitest run src/components/layout src/router.test.ts`
Expected: 通过。

- [ ] **Step 10: 全量检查**

Run: `pnpm --dir web exec vitest run && pnpm --dir web run typecheck && pnpm --dir web run build`
Expected: 全部通过（含第 1 期「两份语言包键集合一致」的测试）；类型检查没有错误。

类型检查若在 `vi.mocked(apiFetch).mockImplementation(async (method: string, path: string, body?: unknown) => …)` 处报参数类型不兼容，把参数类型改为 `(method, path, body)` 让它自行推断——第 2 期网页计划的测试用的是同样的写法。

手工冒烟（有可运行的面板时）：以 operator 登录 → 设置导航出现「定期报告」→ 新建周报（默认周一 09:00、浏览器时区）→ 保存后列表显示「周一 09:00 (Asia/Shanghai)」→「立即发送」提示已发送 → 「历史」显示刚生成的一份，可用率、告警、资源各节有数据 → 切换界面语言为 English，历史页文案变为英文；用 viewer 登录时看不到该导航项，直接访问 `/settings/reports` 被路由守卫拦下。

- [ ] **Step 11: 提交**

```bash
git add web/src/views/reports web/src/router.ts web/src/components/layout/nav.ts web/src/components/layout/nav.test.ts \
  web/src/i18n/en.json web/src/i18n/zh-CN.json web/src/api
git commit -m "feat(web): add periodic report pages with history and send-now"
```

D 部分到此完成，可以单独发布。

---

## 规格澄清

以下是规格没有写死、本计划按「与规格最一致」的读法定下的地方。实施时若协调者另有决定，按决定修改对应任务。

**公共**

1. **迁移编号与文件名。** 按第 1 期规格 19.3：文件名 `000N_v0N.sql`，6 起按第 5 期各计划的实际执行顺序取下一个空闲编号。C（迁移 A）和 D（迁移 R）分开发布时各取各的号；5 留给第 4 期，第 4 期未合入时停下协调，不占用 5（Task 0 Step 2）。
2. **错误码。** 参数校验一律 400 `bad_request`，找不到资源 404 `not_found`（第 1 期规格 19.3），不使用 `invalid_request`。
3. **列表外壳。** `GET /api/v1/reports` 与 `…/history` 不分页，按协调约定返回 `next_cursor: null`（与第 1 期计划 5 的规则列表一致；OpenAPI 声明为可空字符串）。

**C：异常检测**

4. **「同一星期几、同一小时」按 UTC 计。** 取样时刻是 `H − w·7 天 + d·1 小时`，不随时区与夏令时调整（统计定义 1）。夏令时切换后的头几周，本地时间的日夜周期相对 UTC 平移 1 小时，相邻 ±1 小时的取样正好覆盖这一偏移。
5. **标准差用样本标准差（除以 n−1）**，下限 `max(s, 0.05·|μ|, 2 或 0)`；「百分比类」= `metrics.IsPercent`。
6. **当前值** = 当前分钟之前 5 个完整分钟的 1 分钟层 `avg` 的算术平均；一行都没有时本周期对该序列什么都不做（不触发、不恢复，`pending` 保留）。基线「不判定」时同样不调用状态机，但去重键记入 `live`，已触发的告警不会被当作孤儿清理。
7. **介于触发带与恢复带之间**：`firing` 保持，`pending` 取消（与第 1 期指标规则一致）。
8. **缓存。** 每个 `(设备, 指标, 标签)` 的基线在同一 UTC 小时内复用，「不判定」也缓存，查询出错不缓存；换小时整表丢弃。没有新数据表。
9. **字段含义与范围。** `threshold` 为灵敏度，0 视为未填取 3，允许 1–10（含小数）；`duration_sec` 0 取 900，最小 60（当前值是 5 分钟平均，更短无意义）；`recover_threshold` 对 `anomaly` 忽略并存 NULL（恢复带固定为 `threshold − 1`）；`direction_both = true` 时 `op` 仍须合法但不起作用；其他类型的规则 `direction_both` 恒为 `false`。
10. **告警形态。** `alerts.kind = "anomaly"`，去重键与指标规则同格式 `rule:<rule_id>:dev:<device_id>:<label>`；`effectiveRules` 按 `(kind, metric)` 选规则，同一指标的 `metric` 规则与 `anomaly` 规则可以并存。详情英文（第 1 期约定服务端告警文字用英文）：`cpu.usage = 93.39 (baseline mean 51.25, expected 32.96 to 69.54, sensitivity 3)`。
11. **「至少 2 周历史」的提示与「少于 6 个样本不判定」一致**：每周最多 3 个取样时刻，2 周正好 6 个。界面只提示，不阻止保存。
12. **重建 `alert_rules`** 时一并带上第 2 期迁移 3 的 `escalate_after_sec`、`escalate_channel_ids`；`UpdateAlertRule` 不写这两列（升级设置由第 2 期的 `SetRuleEscalation` 单独写）。

**D：定期报告**

13. **报告周期。** 「上一个完整周期」= 报告时区中发送时刻所在周（周一 00:00 起）/ 所在月之前的那个完整自然周 / 自然月，与 `send_weekday`、`send_day` 无关（周三发的周报仍覆盖上周一到上周日）。夏令时所在的周长 167 或 169 小时，按真实毫秒计算。
14. **本地时刻换算。** 夏令时回拨造成的重复时刻取较早的一次；拨快造成的不存在时刻顺延缺口长度（与 `java.time` 相同）。同一本地时刻出现两次时只发一次（Task 12 细化 1）。
15. **补发。** 「启动后 6 小时内补发一次，超过则跳过」实现为：每分钟检查一次（启动时立即检查一次），最近一次应发时刻距今不超过 6 小时（含恰好 6 小时）且本期未发过则发送；超过则跳过这一期，不再补。同一周期内修改了发送时刻也不会重复发送。
16. **至多一次。** 先写 `last_sent_at` 再投递；生成失败不写，下一分钟重试直到补发窗口关闭。投递本身经第 1 期分发器（重试、回退渠道、限流）。
17. **立即发送。** 生成最近一个完整周期，写入历史（同一周期覆盖），立即投递，不改 `last_sent_at`；停用的报告也可以立即发送。
18. **历史。** `settings` 键 `report:<id>:<period_start>`，按 `period_start` 保留最大的 12 份（不是按生成时间）；删除报告时一并删除历史。存的是生成时的 `Doc` JSON 原样（带 `version`），接口原样返回。
19. **「数字与面板一致」的口径。** 指标与 `GET /api/v1/devices/{id}/metrics?from=<start>&to=<end−1>` 完全相同（`to` 闭区间）；平均值是各小时点 `avg` 的算术平均（即图上各点的平均，不按样本数加权）；峰值是各点 `max` 的最大值。聚合表的下界取 `from` 所在小时的起点，所以 UTC+5:30 这类半小时时区的周期会包含开始前半小时的那个小时桶——与面板相同，接受。可用率用公开状态页的同一函数（`statuspage.DeviceUptime`，Task 9 导出）；告警数按 `fired_at ∈ [start, end)`。验收由 `TestReportNumbersMatchTheAPI` 从这两个接口独立重算对比。
20. **磁盘** 取「最满的挂载点」：各挂载点平均值的最大者与各挂载点峰值的最大者（两者可能来自不同挂载点）；**变化**为百分点差，平均与峰值都给。
21. **服务端运行的探测**（`device_id` NULL）的告警与证书/域名只计入 `global` 范围；「按设备前 5」不含它们，但它们计入告警合计。
22. **磁盘将满预测**以**周期结束**为「现在」，沿用「需要关注」的 7 天窗口与 14 天期限，因而同一份历史报告重算结果不变。
23. **即将到期的证书与域名**取各探测**最近一次检查**的剩余天数（`probes.last_value`，没有历史可回溯），阈值 30 天与「需要关注」相同。
24. **流量**取有套餐设备的**当前计费周期**已用量与额度占比——第 2 期的账本只按计费周期记账，无法切出报告周期内的用量。
25. **本地化。** 报告按 `reports.locale` 生成（`en`、`zh-CN`；第 5 期计划 3 增加语言时给 `hub/report/locale.go` 的表加一项即可，OpenAPI 的 `locale` 未用枚举）；数字格式两种语言相同。面板的历史页按**当前界面语言**显示同一份数据。
26. **投递形式。** 邮件渠道收到 `multipart/alternative`（纯文本 + HTML，内联样式、无外部资源、无图片）；其他渠道照旧发送 `Message.Text()`，即标题、五行摘要与面板链接（`<public_url>/settings/reports/<id>/history?period=<start>`；未配置 `public_url` 时无链接）。纯文本末尾第 1 期固有的 `Time: … UTC` 一行保留英文。报告事件 `report` 不受渠道最低级别过滤，主题不加 `[INFO]` 之类的标签。`channel_ids` 为空表示全部启用渠道（与告警规则一致）。
27. **权限。** 规格第 5 节的「（operator）」理解为六条路由全部要求 operator，包括两个 GET；只读令牌可以读、不能改。
28. **时区数据。** `hub/report` 匿名导入 `time/tzdata`，静态二进制在没有 `/usr/share/zoneinfo` 的精简容器里也能加载 IANA 时区（体积约 +450 KB）。Go 优先使用系统时区库，系统库缺失时才用内嵌数据，所以两种环境下规则可能因版本不同而略有差异；测试只用 2027 年的现行规则。参考：<https://pkg.go.dev/time/tzdata>、<https://pkg.go.dev/time#LoadLocation>。
29. **第 4 期的 `Message.AlertID`。** 第 4 期计划 1 计划给 `notify.Message` 加 `AlertID`；Task 11 整体替换结构体时保留它。报告消息不带告警 id。
30. **本计划实际运行过的部分。** 仓库里还没有产品代码，所以无法在真实仓库运行。写作时在一个临时模块中用 Go 1.24.1（windows/386）以与第 1、2 期计划签名相同的替身包（`store`、`statuspage`、`attention`、`traffic`、`notify`、`api`、`auth`、`clock`、`hubtest`）实际编译并运行了：Task 8 的全部测试（真实 IANA 时区、内嵌 tzdata）；Task 9 的 `Build` 与手算例（替身存储返回与 SQL 夹具相同的数据）；Task 10 的排版、渲染、金样生成与邮件约束检查；Task 11 的多部分邮件构造与解析；Task 12 的调度、补发与 `Run`（替身假时钟）。Task 13 的路由测试与一致性测试、Task 9 的 SQL 夹具、Task 11 的分发器测试只做了编译检查（依赖真实存储与 `hubtest`）。网页部分 `reportModel.ts` 的函数用 Node 24 `--experimental-strip-types` 跑过同样的输入；`.vue` 组件与其测试未运行（仓库尚无网页工程）。C 部分（Task 1–6）沿用前一位作者的内容，本次只核对了编号、错误码与 `hubtest` 用法。

## Self-Review

**规格覆盖（第 5 期规格第 4、5 节与验收标准 3、4）**

| 规格要求 | 任务 |
|---|---|
| `alert_rules.kind` 增加 `anomaly`（重建表放宽 CHECK）、`direction_both` 列 | Task 1 |
| `threshold` 灵敏度默认 3、`duration_sec` 默认 900、`op` 方向、双向 | Task 1、5、6 |
| 基线：过去 4 周同星期同小时及 ±1 小时最多 12 个值；σ 下限；少于 6 个不判定 | Task 2、3（手算例为测试） |
| 当前值 = 最近 5 分钟 1 分钟层平均；越界 pending、持续后触发；回到 `threshold − 1` 恢复 | Task 2、4 |
| 基线每小时计算、内存缓存、无新表 | Task 3 |
| 告警详情写明当前值、基线均值与范围 | Task 4 |
| 不创建默认 `anomaly` 规则；界面提示至少 2 周历史（中英文） | Task 4（未改默认规则）、Task 6 |
| 合成周期序列不误报；阶跃/尖峰触发与恢复（验收 3） | Task 4（`TestAnomalyNoFalsePositivesOverAWeek`、`TestAnomalyStepFiresAndRecovers`、`TestAnomalyShortSpikeDoesNotFire`） |
| `reports` 表（逐字） | Task 7 |
| 内容：可用率排名、告警（按级别、按设备前 5）、CPU/内存/磁盘平均与峰值及变化、磁盘将满预测、到期证书与域名、流量 | Task 9（手算例）、Task 10 |
| 邮件 HTML 内联样式、无外部资源、无图片；其他渠道精简摘要加面板链接 | Task 10（`TestRenderEmailRules`、金样）、Task 11 |
| 最近 12 份存于 `settings`，键 `report:<id>:<period_start>`，超出删除 | Task 7、12、13 |
| 六条接口（operator）与 OpenAPI | Task 13 |
| 按 `tz` 调度；停机错过 6 小时内补发一次、超过跳过；夏令时 | Task 8、12（真实时区表格测试、假时钟） |
| 周报按设定时区发送，数字与面板一致（验收 4） | Task 12（`TestTickSendsOnSchedule`）、Task 13（`TestReportNumbersMatchTheAPI`） |
| 网页：列表/编辑、历史、立即发送（中英文） | Task 14 |
| 不新增依赖 | 全部只用标准库与既有前端依赖 |
| C、D 可独立发布 | 两部分无共享符号；各自的迁移各取编号；Task 0 标注每项复核属于哪部分 |

**占位符扫描**：全文没有 `TBD`、`TODO`、`NNNN`、「类似 Task N」；每个代码步骤给出完整文件或完整函数；金样文件由 Task 10 Step 6 的命令生成，并给出逐条审阅清单。

**类型与名字一致性**（已逐项对过）：`store.Report` / `ReportDoc` / `AlertCount`（Task 7）→ `Build`、`Service`、路由（Task 9、12、13）；`Schedule`、`Period`、`ScheduleOf`、`LastDue`、`PeriodBefore`（Task 8）→ Task 9、12；`Doc` 及各行类型的 JSON 名（Task 9）= OpenAPI `ReportDoc`（Task 13）= 网页 `Schemas['ReportDoc']`（Task 14）；`Render`/`Rendered`（Task 10）→ Task 12；`notify.EventReport`、`Message.HTML`（Task 11）→ Task 12；测试辅助 `openStore`、`seedFixture`、`fixture`、`hourMS`、`wantGlobal`、`showDoc`、`f64`、`mustLoc`、`newFakeSender` 在同一个包 `report` 的测试文件中各定义一次，替身编译时确认没有重名。

**本次修正（就地完成）**：
1. 迁移文件名改为约定的 `000N_v0N.sql`，并写明 C、D 分开发布各取编号、不占用 5。
2. `AlertCountsFired` 改为 `COALESCE(device_id, 0)`：第 2 期起 `alerts.device_id` 可空，原写法扫描 NULL 会报错；测试增加一条服务端探测告警。
3. Task 7 测试的 `store.AlertCount` 字面量改为带字段名（`go vet` 的 composites 检查会拦下外部包结构体的无键字面量）。
4. 报告周期的指标查询用 `to = end − 1`：`QueryRange` 的上界是闭区间，用 `end` 会把下一周期的第一个小时算进来。
5. 定时发送覆盖 `PeriodBefore(due)` 而不是 `PeriodBefore(now)`，否则跨周补发会发错周期；并增加「同一周期只发一次」的判断。
6. 生成失败不写 `last_sent_at`（先生成、再记录、后投递），保证失败可在补发窗口内重试。
7. `Doc` 增加 `scope_name`，范围显示不再依赖可用率行。
8. 一致性测试的可用率舍入改为与状态页完全相同的 `round(x·10000)/100`，避免浮点路径不同导致的偶发差异。
9. 去掉需要 cgo 的 `-race` 步骤（项目 `CGO_ENABLED=0`），改为连跑 20 次。
