# 第 2 期计划 1：硬件与容器（v0.2）Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 为 OmniViewPlus 增加 v0.2 的六个采集器（温度/风扇、GPU、SMART、存储池、容器、系统服务）、状态快照和容器实时日志，覆盖协议、采集端和服务端（不含网页）。

**Architecture:** 协议只做向后兼容的新增（`Hello.capabilities`、`Snapshot`、`LogChunk`、`LogRequest`、`LogCancel`）。采集端的新采集器全部是普通 `collector.Collector`：慢采集器在内部用「到期才在后台刷新、每次上报回放缓存」的方式实现独立间隔，外部命令统一走 `agent/execx`，容器走自写的 `agent/dockerapi`（`net/http` over Unix 套接字）；快照发送和日志流由新包 `agent/deep` 负责，通过四个很窄的接缝接进第 1 期的连接循环。服务端在 `hub/ingest` 里以独立文件增加快照落库、限流和日志流登记，在新包 `hub/deep` 里提供两个 REST/SSE 路由。

**Tech Stack:** Go 1.26（`CGO_ENABLED=0`）、Protobuf、`github.com/coder/websocket`、`modernc.org/sqlite`、`github.com/shirou/gopsutil/v4`（仅 Windows 温度）、`github.com/getkin/kin-openapi`（仅测试）、标准库 `net/http`、`os/exec`。

## Global Constraints

- Go 模块：`github.com/tsix2019/omniviewplus`，仓库根目录单一模块，不用 `go.work`；`go.mod` 写 `go 1.26`。
- 编译：`CGO_ENABLED=0`，全部静态。
- 依赖白名单：本计划**不新增任何 Go 依赖**。容器采集不引入 Docker SDK；SMART 调用外部 `smartctl --json`；GPU 调用 `nvidia-smi` 或读 sysfs。
- 协议号仍为 1；本计划的协议改动全部是向后兼容的新增字段和消息。
- 环境变量前缀 `OVP_`；默认端口 4399。
- 代码标识符、注释、提交信息、日志用英文；提交信息用约定式提交（`feat:`、`fix:`、`test:`、`docs:`）。
- 每个源文件不加许可证头。
- 不读取任何序列号：`smartctl` 输出里的 `serial_number`、`wwn` 不得进入样本或快照。
- 采集端不执行服务端下发的任意命令：外部命令的命令名和参数全部写死在采集端代码里，唯一来自外部的参数是 `smartctl`/`zpool` 自己列出的设备名、池名，以及经 `validate.ContainerName` 校验的容器名（只用于 HTTP 路径，不进命令行）。
- 外部命令统一经 `agent/execx`：固定参数（不经 shell）、超时 20 秒、输出上限 4MiB、命令不存在时该采集器声明全部指标为不支持并不再重试（直到重启）。
- 所有依赖时间的逻辑用 `internal/clock`；测试不使用固定 `sleep`（等待用通道、`sync.WaitGroup` 或带截止时间的自旋）。
- REST：前缀 `/api/v1`，JSON 字段 snake_case，时间一律 Unix 毫秒整数，错误格式 `{"error": {"code": "...", "message": "..."}}`。`proto/openapi.yaml` 是接口的唯一来源。
- 限流（规格 3.2）：`Snapshot` 每种 `kind` 每分钟最多 6 帧；`LogChunk` 每个流每秒最多 20 帧；同一采集端同时最多 4 个日志流；单个日志流最长 30 分钟，到时服务端发 `LogCancel`。
- 大小上限：`Snapshot.json` 256KiB；`LogChunk.data` 64KiB；`LogRequest.tail` 最大 1000。
- 采集间隔（规格 4）：`sensors`、`gpu` 跟随上报间隔；`containers` 跟随上报间隔但最小 10 秒；`smart` 每 30 分钟；`pools` 每 5 分钟；`services` 每 5 分钟，其中 `pkg.updates` 每 6 小时。
- 快照：内容变化时发送，且至少每 10 分钟一次。容器数超过 200 时只上报前 200 个（按名称排序）并在快照中标注被截断。
- 低资源构建标签 `ovp_lite` 排除 `gpu`、`smart`、`pools`、`containers`、`services`。
- 不在本计划范围：新探测类型（计划 2）、流量/告警规则/渠道（计划 3，包括规格 7.2 的新增默认告警规则）、需要关注/看板/状态页（计划 4）、OIDC/Prometheus/S3（计划 5）、全部网页（计划 6）。

---

## 文件结构

新建（`C`）与修改（`M`）的文件及各自职责：

```
proto/
  ovp/v1/agent.proto                  M  追加 capabilities、Snapshot、LogChunk、LogRequest、LogCancel
  ovp/v1/agent.pb.go                  M  重新生成
  ovp/v1/p2_test.go                   C  新消息往返与向后兼容测试
  capability/capability.go            C  规格 3.1 的全部能力字符串常量、快照 kind 列表
  capability/capability_test.go       C
  metrics/names_p2.go                 C  v0.2 指标名常量、ExpectedInterval（规格 7.2.1）
  metrics/names_p2_test.go            C
  validate/p2.go                      C  Capabilities、SnapshotKind、Snapshot、LogChunk、LogRequest、ContainerName
  validate/p2_test.go                 C
  validate/<Hello 所在文件>            M  validate.Hello 里加一行清洗 capabilities
  openapi.yaml                        M  两个新路由、四种快照结构、设备 capabilities 字段

agent/
  execx/execx.go                      C  外部命令执行器（Runner 接口 + OS 实现）
  execx/execx_test.go                 C
  execx/execxtest/fake.go             C  测试用假 Runner（供各采集器测试）
  collector/deep.go                   C  DeepOptions、Snapshotter、deepBase、refresher、unsupportedOnly、指标列表、小工具
  collector/deep_test.go              C  refresher 测试 + 测试辅助函数
  collector/sensors_sysfs.go          C  hwmon / thermal_zone 读取（无构建标签，逻辑可在任何平台测试）
  collector/sensors_sysfs_test.go     C
  collector/sensors_windows.go        C  Windows：gopsutil 读取 MSAcpi_ThermalZoneTemperature
  collector/gpu.go                    C  nvidia-smi / AMD sysfs / intel_gpu_top
  collector/gpu_test.go               C
  collector/smart.go                  C  smartctl 扫描与解析、smart 快照
  collector/smart_test.go             C
  collector/pools.go                  C  zpool / btrfs / mdstat、pools 快照
  collector/pools_test.go             C
  collector/containers.go             C  容器指标与 containers 快照
  collector/containers_test.go        C
  collector/services.go               C  失败单元与可更新包数、services 快照
  collector/services_test.go          C
  collector/register_sensors_linux.go C  //go:build linux
  collector/register_full.go          C  //go:build !ovp_lite          （gpu、smart）
  collector/register_linux_full.go    C  //go:build linux && !ovp_lite （pools、containers、services）
  collector/stub_lite.go              C  //go:build ovp_lite           （五个「全部不支持」占位）
  collector/stub_nonlinux.go          C  //go:build !linux && !ovp_lite（pools、containers、services 占位）
  collector/stub_sensors.go           C  //go:build !linux && !windows
  collector/registry_p2_test.go       C  注册表完整性测试
  collector/registry_full_test.go     C  //go:build !ovp_lite
  collector/registry_lite_test.go     C  //go:build ovp_lite
  collector/testdata/…                C  录制的命令输出与 sysfs 目录样本
  dockerapi/client.go                 C  Docker Engine API 客户端（列表、详情、统计、日志）
  dockerapi/demux.go                  C  8 字节帧头解复用
  dockerapi/client_test.go            C
  dockerapi/dockertest/fake.go        C  httptest 假 Docker Engine API
  deep/tracker.go                     C  快照发送判定（变化即发、至少 10 分钟一次）
  deep/logs.go                        C  日志流管理（最多 4 路、30 分钟上限、取消）
  deep/deep.go                        C  Extension：能力列表、HubMessage 分发、快照循环
  deep/systemd.go                     C  systemd 单元追加行与加固冲突检查
  deep/*_test.go                      C
  config/<配置文件>                    M  OVP_DOCKER_HOST、OVP_SMARTCTL、OVP_CONTAINER_LOGS
  cmd/ovp-agent/deep.go               C  deepSettings、setupDeep、newExtension
  cmd/ovp-agent/deep_test.go          C
  cmd/ovp-agent/deep_full.go          C  //go:build linux && !ovp_lite：日志后端 = dockerapi 客户端
  cmd/ovp-agent/deep_other.go         C  //go:build !linux || ovp_lite：无日志后端
  cmd/ovp-agent/<run/install/diagnose> M  接入 Extension、单元文件追加行

hub/
  store/migrations/0002_v02.sql       C  迁移 2 的 SQL（嵌入文件，由计划 3 的 loadMigrations 按文件名发现）
  store/migration_0002_test.go        C
  store/snapshots.go                  C  GetSnapshot、SetDeviceCapabilities、DeviceCapabilities
  store/snapshots_test.go             C
  ingest/p2_rate.go                   C  固定窗口限流器
  ingest/p2_snapshot.go               C  快照校验、限流、落库、回调
  ingest/p2_logs.go                   C  日志流登记（logBroker、LogStream）
  ingest/p2_hub.go                    C  Hub 的新增方法与两个钩子函数
  ingest/p2_*_test.go                 C
  ingest/p2_ws_test.go                C  经真实 WebSocket 的集成测试
  ingest/<Hub、Options、New、Hello 处理、读循环> M  五处接入（Task 17）
  deep/deep.go                        C  Service、RegisterRoutes、SnapshotPublisher
  deep/snapshots.go                   C  GET /devices/{id}/snapshots/{kind}
  deep/logs.go                        C  GET /devices/{id}/containers/{name}/logs（SSE）
  deep/deep_test.go                   C  契约测试、角色测试、SSE 测试
  api/<设备详情处理器>                  M  响应增加 capabilities
  cmd/ovp-hub/serve.go                M  app:fields / wire:bus / wire:api 三处标记：注册路由（a.api）、接上 OnSnapshot（a.bus）

docs/verification/v0.2-hardware-containers.md  C  真机验证记录（验收标准 2、3）
site/…<采集端配置参考，中英各一页>              M  三个新配置项
```

设计要点（实现各任务前先读一遍）：

1. **独立采集间隔不改第 1 期的采集循环。** 第 1 期每个上报周期调用一次所有采集器的 `Collect`。慢采集器（`gpu`、`smart`、`pools`、`containers`、`services`）的 `Collect` 只做两件事：若距上次刷新已超过自己的间隔且没有刷新在跑，就在后台协程启动一次刷新；然后把**上一次刷新的缓存样本**追加到 `out`。这样序列的最新时间一直在更新（第 1 期告警把超过 3 个上报间隔未更新的值视为无数据），外部命令也不会阻塞上报。`sensors` 只读 sysfs，直接同步采集。回放缓存与规格 7.2.1 的 `metrics.ExpectedInterval`（Task 1）是两层保障：前者让序列在两次刷新之间不断档，后者让计划 3 的告警引擎在某次刷新失败、缓存被清空时仍按该指标自己的间隔（而不是上报间隔）判定无数据。
2. **「不支持」的判定是一次性的。** `Unsupported()` 首次被调用时探测一次（命令是否存在、sysfs 目录是否有内容、套接字文件是否存在），结果保持到进程退出；运行中发现命令消失（`execx.ErrNotFound`）则停止采集，不再重试。
3. **逻辑文件不带构建标签，只有注册文件带。** 解析和采集逻辑在任何平台都能编译、都能跑测试（开发机可能是 Windows）；`ovp_lite` 和非 Linux 平台只是不注册真实采集器、改注册「全部不支持」的占位采集器，未被引用的代码由链接器裁掉。
4. **日志是纯转发。** 采集端从 Docker 读到多少就发多少（单帧最多 32KiB，同一流两帧间隔不小于 100ms），不落盘不缓存；服务端每收到一帧 `LogChunk` 就向浏览器发一个 SSE `log` 事件。

## 快照 JSON 结构（计划 6 以此为准）

四种快照都是一个 JSON 对象，由采集端生成、服务端原样保存和返回（`GET /api/v1/devices/{id}/snapshots/{kind}` 响应的 `data` 字段）。数组字段永远是数组（没有元素时为 `[]`，不会是 `null`）。完整的 OpenAPI 定义在 Task 18。

`containers`：

```json
{
  "total": 3,
  "truncated": false,
  "containers": [
    {
      "id": "8dfafdbc3a40",
      "name": "web",
      "image": "nginx:1.27",
      "state": "running",
      "health": "healthy",
      "created_at": 1789000000000,
      "ports": [{"ip": "0.0.0.0", "private": 80, "public": 8080, "proto": "tcp"}],
      "restarts": 2
    }
  ]
}
```

- `total`：设备上的容器总数；`truncated` 为真时 `containers` 只含按名称排序的前 200 个。
- `id`：容器 ID 的前 12 位。`name`：不带前导 `/`，同时是 `container.*` 指标的标签和日志接口的 `{name}`。
- `state`：Docker 的状态原文，取值 `created`、`running`、`paused`、`restarting`、`removing`、`exited`、`dead`。
- `health`：`""`（没有健康检查）、`starting`、`healthy`、`unhealthy`。
- `ports[].public` 为 0 表示该端口未发布到宿主机，此时 `ip` 为空串。`proto` 为 `tcp`、`udp` 或 `sctp`。

`smart`：

```json
{
  "disks": [
    {
      "name": "sda",
      "model": "WDC WD40EFRX-68N32N0",
      "capacity": 4000787030016,
      "interface": "sata",
      "rpm": 5400,
      "supported": true,
      "passed": true,
      "attributes": [
        {"id": 5, "name": "Reallocated_Sector_Ct", "value": 200, "worst": 200, "thresh": 140, "raw": "8"}
      ]
    }
  ]
}
```

- `name`：设备名去掉 `/dev/` 前缀，同时是 `smart.*` 指标的标签。
- `interface`：`sata`、`nvme`、`scsi`，未知时为空串。`rpm`：0 表示固态盘或未知。
- `supported` 为假表示 `smartctl` 读不到该盘的 SMART 数据（虚拟盘、不认识的 USB 桥等）；此时 `passed` 为假、`attributes` 为空，且该盘没有任何 `smart.*` 样本。
- NVMe 盘没有 ATA 属性表，`attributes` 由健康日志合成：`id` 恒为 0，`value`、`worst`、`thresh` 恒为 0，`name` 为 `critical_warning`、`available_spare`、`available_spare_threshold`、`percentage_used`、`data_units_read`、`data_units_written`、`power_cycles`、`power_on_hours`、`unsafe_shutdowns`、`media_errors`、`num_err_log_entries`，`raw` 为十进制数字串。

`pools`：

```json
{
  "pools": [
    {
      "type": "zfs",
      "name": "tank",
      "health": "ok",
      "state": "ONLINE",
      "used": 2954937499648,
      "total": 7965066559488,
      "members": [{"name": "mirror-0", "state": "ONLINE"}, {"name": "sda", "state": "ONLINE"}]
    }
  ]
}
```

- `type`：`zfs`、`btrfs`、`md`。指标标签为 `<type>:<name>`（btrfs 的 `name` 是挂载点，md 的 `name` 形如 `md0`）。
- `health`：`ok`、`degraded`、`failed`，对应指标 `pool.health` 的 0、1、2。`state`：来源工具给出的原文（ZFS 的 `ONLINE`/`DEGRADED`/…，md 的 `active`/`inactive`，btrfs 为 `OK` 或 `MISSING DEVICE`）。
- `used`：字节；md 没有用量概念，恒为 0 且不产生 `pool.used` 样本。
- `members[].state`：ZFS 为 `zpool status` 的 STATE 列原文；md 为 `ONLINE`、`FAULTY`、`SPARE`；btrfs 为 `ONLINE`，有缺失设备时追加一项 `{"name": "missing", "state": "MISSING"}`。

`services`：

```json
{
  "failed_units": [{"unit": "nginx.service", "description": "A high performance web server and a reverse proxy server"}],
  "pkg_manager": "apt",
  "pkg_updates": 3
}
```

- `pkg_manager`：`apt`、`dnf`、`apk`、`opkg`，没有受支持的包管理器时为空串。
- `pkg_updates`：可更新包数；`-1` 表示未知（没有包管理器、尚未统计或统计失败）。

---

### Task 0: 复核前提

本计划在第 1 期代码写出之前编写。本任务不写产品代码，只确认第 1 期的实际代码与本计划的假设一致，并把找到的「接缝」位置记到本文件的表里。**任何一项对不上，先停下来与计划作者核对并修订本计划，不要带着猜测往下做。**

**Files:**
- Modify: `docs/superpowers/plans/2026-12-10-p2-01-hardware-containers.md`（只填本任务末尾的「接缝记录」表）

**Interfaces:**
- Consumes: 第 1 期规格第 19 节的全部签名。
- Produces: 填好的「接缝记录」表，供 Task 1、2、14、17、18 使用。

- [ ] **Step 1: 确认基线可构建、可测试**

Run: `go build -tags nowebui ./... && go vet -tags nowebui ./... && go test -tags nowebui ./...`
Expected: 全部通过（`ok` 或 `no test files`），没有 `FAIL`。

- [ ] **Step 2: 逐项确认第 19 节的符号存在且签名一致**

逐条运行，输出里的签名必须与右侧完全一致：

| 命令 | 期望输出包含 |
|---|---|
| `go doc ./proto/validate CleanString` | `func CleanString(s string, max int) string` |
| `go doc ./proto/validate MetricName` | `func MetricName(s string) bool` |
| `go doc ./proto/validate Hello` | `func Hello(h *ovpv1.Hello) error` |
| `go doc ./internal/clock Clock` | `Now() time.Time`、`NewTicker(d time.Duration) Ticker`、`After(d time.Duration) <-chan time.Time` |
| `go doc ./internal/clock Ticker` | `C() <-chan time.Time`、`Stop()` |
| `go doc ./internal/clock NewFake` | `func NewFake(start time.Time) *Fake` |
| `go doc ./internal/clock Fake.Advance` | `func (f *Fake) Advance(d time.Duration)` |
| `go doc ./agent/collector Collector` | `Name() string`、`Unsupported() []string`、`Collect(ctx context.Context, elapsed time.Duration, out []Sample) ([]Sample, error)` |
| `go doc ./agent/collector Sample` | 字段 `Metric string`、`Label string`、`Value float64` |
| `go doc ./agent/collector Register` | `func Register(c Collector)` |
| `go doc ./agent/collector Enabled` | `func Enabled(spec string) []Collector` |
| `go doc ./hub/store Open` | `func Open(ctx context.Context, path string, clk clock.Clock) (*Store, error)` |
| `go doc ./hub/store Store.Write` | `func (s *Store) Write(ctx context.Context, fn func(tx *sql.Tx) error) error` |
| `go doc ./hub/store Store.Reader` | `func (s *Store) Reader() *sql.DB` |
| `go doc ./hub/store ErrNotFound` | `var ErrNotFound` |
| `go doc ./hub/store Store.CreateDevice` | `func (s *Store) CreateDevice(ctx context.Context, name, group, tokenHash, fingerprint string) (int64, error)` |
| `go doc ./hub/store Store.GetDevice` | `func (s *Store) GetDevice(ctx context.Context, id int64) (*Device, error)` |
| `go doc ./hub/store Store.SaveInventory` | `func (s *Store) SaveInventory(ctx context.Context, deviceID int64, kind string, json []byte) error` |
| `go doc ./hub/ingest Options` | 字段 `Store`、`Clock`、`ReportInterval`、`HubVersion`、`OnReport`、`OnProbe`、`OnStatus` |
| `go doc ./hub/ingest New` | `func New(o Options) *Hub` |
| `go doc ./hub/ingest Hub.Online` | `func (h *Hub) Online(deviceID int64) bool` |
| `go doc ./hub/ingest Hub.SendUpgrade` | `func (h *Hub) SendUpgrade(deviceID int64, u *ovpv1.Upgrade) bool` |
| `go doc ./hub/ingest NewToken` | `func NewToken(prefix string) (plain string, hash string)` |
| `go doc ./hub/ingest HashToken` | `func HashToken(plain string) string` |
| `go doc ./hub/stream Bus.Publish` | `func (b *Bus) Publish(topic, name string, data any)` |
| `go doc ./hub/stream Bus.Subscribe` | `func (b *Bus) Subscribe(topics []string) (<-chan Event, func())` |
| `go doc ./hub/stream Event` | 字段 `Topic, Name string`、`Data []byte` |
| `go doc ./hub/auth Role` | 常量 `RoleViewer`、`RoleOperator`、`RoleAdmin` |
| `go doc ./hub/api Deps` | 字段 `Store`、`Ingest`、`Bus`、`Secret`、`Clock`、`Config` |
| `go doc ./hub/api Server.Handle` | `func (s *Server) Handle(pattern string, min auth.Role, h HandlerFunc)` |
| `go doc ./hub/api Server.Audit` | `func (s *Server) Audit(r *http.Request, action, target string, detail any)` |
| `go doc ./hub/api WriteJSON` | `func WriteJSON(w http.ResponseWriter, status int, v any)` |
| `go doc ./hub/api Error` | `func Error(status int, code, message string) error` |
| `go doc ./hub/secret Open` | `func Open(dataDir string, envKey string) (*Box, error)` |
| `go doc ./hub/config Load` | `func Load(args []string, getenv func(string) string) (*Config, []string, error)` |
| `go doc ./hub/store Store.SchemaVersion` | `func (s *Store) SchemaVersion(ctx context.Context) (int, error)` |
| `go doc ./hub/ingest PrefixDevice` | 常量 `PrefixDevice = "ovp_dev_"`、`PrefixEnroll = "ovp_enr_"`、`PrefixAPI = "ovp_pat_"` |
| `go doc ./proto/ovp/v1 Subprotocol` | 常量 `Subprotocol = "ovp.v1"`、`ProtocolVersion = 1` |
| `go doc ./proto/metrics IsPercent` | `func IsPercent(name string) bool`（同包还有 `All() []string`、`CPUUsage`、`DiskUsage`） |
| `go doc ./internal/clock Fake.BlockUntil` | `func (f *Fake) BlockUntil(n int)` |
| `go doc ./hub/hubtest` | `func New(t testing.TB, tweak ...func(*config.Config)) *Env`、`type Env struct`、`type Response struct`、常量 `Anonymous`、`ReadOnly`、`Password`、`Origin`、`StartMS`（第 1 期规格 19.3；计划 4 建立的路由测试装配，Task 18 的测试使用） |
| `go doc ./hub/hubtest Env` | 字段 `Server`、`Handler`、`Store`、`Clock`、`Bus`、`Secret`、`Ingest`、`Config`、`Dir`；方法 `Do(role auth.Role, method, path string, body any) *Response`、`DoRaw(...)`、`Token(role auth.Role) string`、`UserID(role auth.Role) int64` |

- [ ] **Step 3: 确认数据库结构与规格 8.3 一致**

Run: `grep -rn "CHECK (kind IN ('hardware','netinfo'))" hub/store/`
Expected: 恰好一处命中（迁移 1 里的 `device_inventory`）。

Run: `ls hub/store/migrations/ && grep -n "go:embed migrations/\*.sql\|func loadMigrations\|type migration struct" -A4 hub/store/migrate.go`
Expected: 目录里只有 `0001_init.sql`（按约定第 2 期计划 2、3 在本计划之后执行；若它们已先执行，还可能有 `0003_v03.sql`——此时迁移 2 缺失，`loadMigrations` 会报序列不连续，先执行本计划的 Task 15）；`migrate.go` 里有 `//go:embed migrations/*.sql`、`func loadMigrations() ([]migration, error)` 和 `type migration struct { version int; name string; sql string }`。这是第 1 期计划 3 的迁移执行器：按文件名 `NNNN_name.sql` 发现迁移，要求版本号正好是 1..N，每个迁移在一个事务里整段执行，成功后把 `PRAGMA user_version` 设为该版本（接缝 S7）。新增迁移只需要放一个 `.sql` 文件，不改 Go 代码。

- [ ] **Step 4: 定位接缝并填表**

用下面的命令找到每个接缝的实际位置，把文件名、函数名或标识符填进表的「实际」列。

| 接缝 | 查找命令 | 本计划的假设 |
|---|---|---|
| S1 协议生成（已由第 1 期规格 19.1 确定，只需确认） | `ls scripts/gen.sh`；`ls proto/ovp/v1/consts.go` | 协议代码用 buf 生成，入口 `scripts/gen.sh`（内部以 `go run` 调用 buf，不进入 `go.mod`）；`consts.go` 是手写文件，不会被生成覆盖 |
| S2 采集端配置 | `grep -n "PUBLIC_IP_URL\|UPDATE_CHECK" -r agent/config/` | 有一个配置结构体，字符串项（如 `public_ip_url`）和布尔项（如 `update_check`）各有成例可照抄；有对应的表驱动测试 |
| S3 Hello 构造 | `grep -rn "ovpv1.Hello{" agent/`；`grep -n "func buildHello\|buildHello(ctx" agent/cmd/ovp-agent/run.go` | 采集端只在一处构造 `Hello`：`agent/cmd/ovp-agent/run.go` 的 `buildHello(ctx, cfg, unsupported)`，由 `serve` 在 `transport.New` 之前调用（第 1 期计划 2 Task 18） |
| S4 采集端连接循环 | `grep -n "func (c \*Client) handleHub\|func (c \*Client) handleEvent\|func (c \*Client) afterFailure\|case \*ovpv1.HubMessage_Welcome:\|case evResult:\|hookPong \|OnUpgrade   func" agent/transport/*.go` | `agent/transport` 的 `(*Client).handleHub` 里有对 `HubMessage` 的分发 `switch`，`Welcome` 是第一个分支；断开统一走 `afterFailure`；`handleEvent` 有 `case evResult:`；`Options` 有 `OnUpgrade`，`Client` 有 Task 14 加的 `hookPong`。第 1 期**没有**对外的立即发送函数（`Hardware`、`NetInfo` 经内部事件 `evSend` 发送），Task 14 Step 6 补一个 `Send` |
| S5 systemd 单元模板 | `grep -rn "ReadWritePaths\|\[Service\]" agent/` | 采集端代码里有一段 systemd 单元文本模板和渲染它的函数，并有测试；二进制装在 `/opt/ovp-agent/ovp-agent`，单元里有 `ReadWritePaths=/opt/ovp-agent`（第 1 期规格的安装路径表；自更新要写这个目录——本计划追加指令时必须保留这一行） |
| S6 diagnose 命令 | `grep -n "func table() \[\]command" -A 30 -r agent/cmd/ovp-agent/` | 采集端子命令登记在 `func table() []command` 里（与服务端 `// cmd:extend` 处相同的 `command{name, summary, run}` 形式）；从表里的 `diagnose` 一项找到实现函数，它对每个启用的采集器调用一次 `Unsupported()` 和 `Collect()` 并打印 |
| S7 迁移执行器 | 见 Step 3 | 第 1 期计划 3 的 `hub/store/migrate.go`：嵌入 `migrations/*.sql`，`loadMigrations()` 按文件名里的版本号排序并要求 1..N 连续；从版本 2 起的所有迁移都是 `hub/store/migrations/000N_<名字>.sql`（N 为结构版本），不写成 Go 文件 |
| S8 服务端接入循环（第 1 期计划 3 Task 12/13 已定，只需确认） | `grep -n "func New(o Options) \*Hub\|^type Hub struct\|^type Options struct\|UpdateDeviceHello(ctx, deviceID, hello, remoteIP(r))\|s := &session{hub: h\|func (h \*Hub) get(deviceID int64) \*session" hub/ingest/hub.go`；`grep -n "func (s \*session) handle(now time.Time, m \*ovpv1.AgentMessage) (code int, reason string)" hub/ingest/frames.go`；`grep -n "func (s \*session) send(m \*ovpv1.HubMessage) bool\|code, reason := s.handle(" hub/ingest/session.go` | `hub/ingest/hub.go`：`type Options struct{Store; Clock; ReportInterval; HubVersion; OnReport; OnProbe; OnStatus}`、`type Hub struct`、`New(o Options) *Hub`（单条 `return &Hub{...}`）；`(*Hub).ServeHTTP` 中 `err = h.o.Store.UpdateDeviceHello(ctx, deviceID, hello, remoteIP(r))` 及其后的错误 `switch`，然后 `s := &session{...}`、`h.register(s)`、发送 `Welcome`、`h.sendConfig(s)`；局部变量名 `ctx`、`deviceID`、`hello`。`hub/ingest/frames.go`：读循环对每帧调用 `(*session).handle(now, m)`，其中的 `switch m.GetBody().(type)` 就是分发处，`default` 分支对未知帧直接返回 `0, ""`（不计限流）。`hub/ingest/session.go`：`(*session).send(m *ovpv1.HubMessage) bool`；按设备取会话用 `(*Hub).get(deviceID int64) *session`（不在线返回 `nil`）。没有 `h.send(deviceID, m)` 这样的函数——`SendUpgrade` 就是 `s := h.get(id); return s != nil && s.send(...)` |
| S9 设备详情与装配 | `grep -n '"GET /api/v1/devices/{id}", auth.RoleViewer, s.handleGetDevice\|^type deviceJSON struct\|^func (s \*Server) toDeviceJSON(d \*store.Device) deviceJSON' hub/api/handlers_devices_read.go`；`grep -n 's.toDeviceJSON(d)' hub/api/*.go`；`grep -rn "// app:fields\|// wire:bus\|// wire:api\|// wire:alert\|a.bus = stream.NewBus()\|a.api = api.New(\|a.ing = ingest.New(" hub/cmd/ovp-hub/` | 设备详情（第 1 期计划 4 Task 10/11 已定）：`hub/api/handlers_devices_read.go` 的 `(*Server).handleGetDevice` 输出 `{"device": s.toDeviceJSON(d), "latest": [...]}`；设备字段的结构体是 `deviceJSON`（OpenAPI schema `Device`），由 `(*Server).toDeviceJSON(d *store.Device) deviceJSON` 组装；`toDeviceJSON` 另有两处调用，都在 `hub/api/handlers_devices_write.go`：`handleCreateDevice`（schema `DeviceCreated.device`）与 `handlePatchDevice`（直接返回 `Device`）。第 1 期没有 `GET /api/v1/devices` 列表（概览用的是另一个结构 `deviceSummaryJSON`/`DeviceSummary`）。存储经 `s.d.Store`（`*store.Store`）访问。装配部分是跨计划约定的事实，无需记录名字：`hub/cmd/ovp-hub/serve.go` 的 app 字段 `a.cfg`、`a.clk`、`a.log`、`a.box`、`a.st`、`a.ing`、`a.bus`（`*stream.Bus`）、`a.api`（`*api.Server`）、`a.mux`、`a.background(fn)`，回调切片 `a.reportSinks`、`a.probeSinks`、`a.statusSinks`；标记 `// app:fields`、`// wire:bus`、`// wire:api`、`// wire:alert` 各一处；`a.bus = stream.NewBus()` 位于 `// wire:bus` 与 `a.ing = ingest.New(` 之间，`a.api = api.New(` 位于 `// wire:api` 与 `// wire:alert` 之间。任何一项对不上即停止（跨计划约定，不在本计划内改名） |
| S10 OpenAPI 公共部分 | `grep -n "^  schemas:\|^    Error:\|securitySchemes" proto/openapi.yaml`；`grep -n "/api/v1/devices/{id}:" -A 30 proto/openapi.yaml` | 有 `components.schemas.Error`（`{error: {code, message}}`）；设备详情响应引用一个设备结构（记下它的 schema 名）；全局 `security` 已声明，路径无需单独写 |
| S11 最小服务端配置（已由第 1 期规格 19.2 确定，只需确认） | `go doc ./hub/config Load` | `func Load(args []string, getenv func(string) string) (*Config, []string, error)`；测试里用 `config.Load(nil, func(string) string { return "" })` 得到全默认值的配置 |

- [ ] **Step 5: 确认两个运行时假设**

1. `clock.Fake` 的 `After` 和 `NewTicker` 在 `Advance` 跨过到期时间时触发。Run: `go doc -all ./internal/clock | grep -n -i "advance" -A 3`，阅读说明或实现确认。
2. `api.Server.Handle` 包装后的 `http.ResponseWriter` 能被 `http.NewResponseController(w).Flush()` 刷新（第 1 期的 `GET /api/v1/stream` 也走 `Handle`，因此必然成立）。Run: `grep -rn "NewResponseController\|http.Flusher" hub/api/`，Expected: 至少一处命中。

- [ ] **Step 6: 提交**

```bash
git add docs/superpowers/plans/2026-12-10-p2-01-hardware-containers.md
git commit -m "docs: record phase-1 seams for the v0.2 plan"
```

**接缝记录**（执行 Task 0 时填写「实际」列）：

| 接缝 | 实际（文件、函数或标识符） |
|---|---|
| S1 `scripts/gen.sh` 与 `consts.go` 是否存在（是/否） | |
| S2 采集端配置结构体、加载函数、测试文件 | |
| S3 `Hello` 构造位置 | |
| S4 `handleHub` / `afterFailure` / `handleEvent` 的 `case evResult:` 所在文件 | |
| S5 systemd 单元模板与渲染函数、其测试 | |
| S6 diagnose 实现位置 | |
| S7 `loadMigrations` 所在文件 / `migrations/` 目录现有文件 | |
| S8 `hub/ingest/frames.go` 的 `(*session).handle`、`hub/ingest/hub.go` 的 `ServeHTTP`（`UpdateDeviceHello` 之后）/ `(*Hub).get` + `(*session).send` 是否如上表（是/否） | |
| S9 `hub/api/handlers_devices_read.go` 的 `handleGetDevice`/`deviceJSON`/`toDeviceJSON` 与 `handlers_devices_write.go` 的两处调用是否如上表（是/否）/ `a.bus`、`a.api` 与四个标记是否如约定（是/否） | |
| S10 `Error` schema 名 / 设备详情响应的 schema 名 | |
| S11 `config.Load(nil, …)` 是否返回可用的默认配置（是/否） | |

---

### Task 1: 协议增量、能力常量、指标名

**Files:**
- Modify: `proto/ovp/v1/agent.proto`
- Modify: `proto/ovp/v1/agent.pb.go`（重新生成）
- Create: `proto/ovp/v1/p2_test.go`
- Create: `proto/capability/capability.go`
- Create: `proto/capability/capability_test.go`
- Create: `proto/metrics/names_p2.go`
- Create: `proto/metrics/names_p2_test.go`

**Interfaces:**
- Consumes: 第 1 期的 `proto/ovp/v1/agent.proto`（`Hello` 字段 1–10，`AgentMessage` oneof 1–5，`HubMessage` oneof 1–5）；`validate.MetricName(s string) bool`。
- Produces（生成的 Go 类型，包 `ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"`）：
  - `Hello.Capabilities []string`
  - `Snapshot{Kind string; Json []byte}`，`AgentMessage_Snapshot{Snapshot *Snapshot}`
  - `LogChunk{StreamId uint64; Data []byte; Eof bool; Error string}`，`AgentMessage_LogChunk{LogChunk *LogChunk}`
  - `LogRequest{StreamId uint64; Source string; Name string; Tail uint32; Follow bool}`，`HubMessage_LogRequest{LogRequest *LogRequest}`
  - `LogCancel{StreamId uint64}`，`HubMessage_LogCancel{LogCancel *LogCancel}`
- Produces（包 `capability "github.com/tsix2019/omniviewplus/proto/capability"`）：
  - 常量 `ProbeICMP`、`ProbeDNS`、`ProbeTLS`、`ProbeContainer`、`ProbeMultistep`、`ProbeHTTPJSON`、`SnapshotContainers`、`SnapshotSmart`、`SnapshotPools`、`SnapshotServices`、`LogsContainer`
  - 常量 `KindContainers = "containers"`、`KindSmart = "smart"`、`KindPools = "pools"`、`KindServices = "services"`；`var Kinds = []string{…}`
  - `func ForSnapshot(kind string) string`（返回 `"snapshot." + kind`）
  - `func Has(list []string, c string) bool`
- Produces（包 `metrics "github.com/tsix2019/omniviewplus/proto/metrics"`）：常量 `TempCelsius`、`FanRPM`、`GPUUsage`、`GPUMemUsed`、`GPUMemTotal`、`GPUTemp`、`GPUPower`、`SmartHealth`、`SmartTemp`、`SmartPowerOnHours`、`SmartReallocated`、`SmartPending`、`SmartWearPct`、`SmartMediaErrors`、`PoolHealth`、`PoolUsed`、`PoolTotal`、`ContainerState`、`ContainerCPU`、`ContainerMem`、`ContainerMemLimit`、`ContainerRxBps`、`ContainerTxBps`、`ContainerRestarts`、`SvcFailed`、`PkgUpdates`。
- Produces（同一个包，规格 7.2.1，供计划 3 的告警引擎计算无数据窗口）：`func ExpectedInterval(name string) time.Duration`。按指标名第一个 `.` 之前的整段前缀取值：`smart.` 30 分钟；`pool.`、`svc.` 5 分钟；`pkg.` 6 小时；`traffic.` 1 分钟；`container.` 10 秒；其余（含没有 `.` 的名字）返回 0，表示跟随上报间隔。

- [ ] **Step 1: 写失败的协议测试**

Create `proto/ovp/v1/p2_test.go`:

```go
package ovpv1_test

import (
	"testing"

	"google.golang.org/protobuf/proto"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func roundTripAgent(t *testing.T, in *ovpv1.AgentMessage) *ovpv1.AgentMessage {
	t.Helper()
	b, err := proto.Marshal(in)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	out := &ovpv1.AgentMessage{}
	if err := proto.Unmarshal(b, out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return out
}

func roundTripHub(t *testing.T, in *ovpv1.HubMessage) *ovpv1.HubMessage {
	t.Helper()
	b, err := proto.Marshal(in)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	out := &ovpv1.HubMessage{}
	if err := proto.Unmarshal(b, out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return out
}

func TestSnapshotRoundTrip(t *testing.T) {
	out := roundTripAgent(t, &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Snapshot{
		Snapshot: &ovpv1.Snapshot{Kind: "containers", Json: []byte(`{"containers":[]}`)},
	}})
	s := out.GetSnapshot()
	if s.GetKind() != "containers" || string(s.GetJson()) != `{"containers":[]}` {
		t.Fatalf("unexpected snapshot: %v", s)
	}
}

func TestLogChunkRoundTrip(t *testing.T) {
	out := roundTripAgent(t, &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_LogChunk{
		LogChunk: &ovpv1.LogChunk{StreamId: 7, Data: []byte("line\n"), Eof: true, Error: "boom"},
	}})
	c := out.GetLogChunk()
	if c.GetStreamId() != 7 || string(c.GetData()) != "line\n" || !c.GetEof() || c.GetError() != "boom" {
		t.Fatalf("unexpected chunk: %v", c)
	}
}

func TestLogRequestAndCancelRoundTrip(t *testing.T) {
	out := roundTripHub(t, &ovpv1.HubMessage{Body: &ovpv1.HubMessage_LogRequest{
		LogRequest: &ovpv1.LogRequest{StreamId: 9, Source: "container", Name: "web", Tail: 100, Follow: true},
	}})
	r := out.GetLogRequest()
	if r.GetStreamId() != 9 || r.GetSource() != "container" || r.GetName() != "web" || r.GetTail() != 100 || !r.GetFollow() {
		t.Fatalf("unexpected request: %v", r)
	}
	out = roundTripHub(t, &ovpv1.HubMessage{Body: &ovpv1.HubMessage_LogCancel{
		LogCancel: &ovpv1.LogCancel{StreamId: 9},
	}})
	if out.GetLogCancel().GetStreamId() != 9 {
		t.Fatalf("unexpected cancel: %v", out.GetLogCancel())
	}
}

// A phase-1 agent never sets field 11; the hub must see an empty list.
func TestHelloCapabilitiesBackwardCompatible(t *testing.T) {
	old, err := proto.Marshal(&ovpv1.Hello{Protocol: 1, Hostname: "old-agent"})
	if err != nil {
		t.Fatal(err)
	}
	h := &ovpv1.Hello{}
	if err := proto.Unmarshal(old, h); err != nil {
		t.Fatal(err)
	}
	if len(h.GetCapabilities()) != 0 {
		t.Fatalf("want no capabilities, got %v", h.GetCapabilities())
	}
	h.Capabilities = []string{"snapshot.containers", "logs.container"}
	b, err := proto.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	h2 := &ovpv1.Hello{}
	if err := proto.Unmarshal(b, h2); err != nil {
		t.Fatal(err)
	}
	if len(h2.GetCapabilities()) != 2 || h2.GetCapabilities()[1] != "logs.container" {
		t.Fatalf("capabilities lost: %v", h2.GetCapabilities())
	}
}
```

- [ ] **Step 2: 运行，确认编译失败**

Run: `go test ./proto/ovp/v1/`
Expected: FAIL，编译错误包含 `undefined: ovpv1.AgentMessage_Snapshot`。

- [ ] **Step 3: 修改 `agent.proto`**

在 `proto/ovp/v1/agent.proto` 中做以下四处**追加**（已有内容一律不动）：

(a) 在 `message Hello { … }` 内，`string name_hint = 10;` 之后加一行：

```proto
  repeated string capabilities = 11;   // capabilities supported by this agent, see proto/capability
```

(b) 在 `message AgentMessage` 的 `oneof body { … }` 内，`UpgradeResult upgrade_result = 5;` 之后加两行：

```proto
    Snapshot snapshot = 6;
    LogChunk log_chunk = 7;
```

(c) 在 `message HubMessage` 的 `oneof body { … }` 内，`Upgrade upgrade = 5;` 之后加两行：

```proto
    LogRequest log_request = 6;
    LogCancel log_cancel = 7;
```

(d) 在文件末尾追加四个消息：

```proto
// ---------- v0.2 additions ----------

// Snapshot carries a non-numeric state snapshot (agent → hub).
message Snapshot {
  string kind = 1;                     // containers | smart | pools | services
  bytes json = 2;                      // at most 256KiB
}

// LogChunk carries a piece of a log stream (agent → hub).
message LogChunk {
  uint64 stream_id = 1;
  bytes data = 2;                      // at most 64KiB
  bool eof = 3;
  string error = 4;
}

// LogRequest asks the agent to start a log stream (hub → agent).
message LogRequest {
  uint64 stream_id = 1;
  string source = 2;                   // container
  string name = 3;                     // container name
  uint32 tail = 4;                     // initial lines, at most 1000
  bool follow = 5;
}

// LogCancel stops a log stream (hub → agent).
message LogCancel { uint64 stream_id = 1; }
```

- [ ] **Step 4: 重新生成 `agent.pb.go`**

第 1 期用 buf 生成协议代码（经 `go run` 调用，不进入 `go.mod`），入口是 `scripts/gen.sh`（第 1 期规格 19.1）。在仓库根目录运行：

```bash
sh scripts/gen.sh
```

Run: `git status --short proto/`
Expected: 除了手改的 `agent.proto` 和新建的 `p2_test.go`，只有 `proto/ovp/v1/agent.pb.go` 一个文件变化；`git diff proto/ovp/v1/agent.pb.go | head -20` 显示文件头的生成器版本行没有变。手写的 `proto/ovp/v1/consts.go` 不得被改动。

- [ ] **Step 5: 运行协议测试**

Run: `go test ./proto/ovp/v1/ -v`
Expected: `TestSnapshotRoundTrip`、`TestLogChunkRoundTrip`、`TestLogRequestAndCancelRoundTrip`、`TestHelloCapabilitiesBackwardCompatible` 全部 PASS。

- [ ] **Step 6: 写能力常量的失败测试**

Create `proto/capability/capability_test.go`:

```go
package capability

import (
	"regexp"
	"testing"
)

func TestAllMatchSpec(t *testing.T) {
	want := []string{
		"probe.icmp", "probe.dns", "probe.tls", "probe.container", "probe.multistep", "probe.http_json",
		"snapshot.containers", "snapshot.smart", "snapshot.pools", "snapshot.services", "logs.container",
	}
	got := []string{
		ProbeICMP, ProbeDNS, ProbeTLS, ProbeContainer, ProbeMultistep, ProbeHTTPJSON,
		SnapshotContainers, SnapshotSmart, SnapshotPools, SnapshotServices, LogsContainer,
	}
	re := regexp.MustCompile(`^[a-z][a-z0-9_.]{0,63}$`)
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("constant %d = %q, want %q", i, got[i], want[i])
		}
		if !re.MatchString(got[i]) {
			t.Errorf("%q does not match the capability pattern", got[i])
		}
	}
}

func TestForSnapshotAndHas(t *testing.T) {
	for _, k := range Kinds {
		c := ForSnapshot(k)
		if !Has([]string{SnapshotContainers, SnapshotSmart, SnapshotPools, SnapshotServices}, c) {
			t.Errorf("ForSnapshot(%q) = %q is not a known capability", k, c)
		}
	}
	if Has(nil, LogsContainer) {
		t.Error("Has(nil, …) must be false")
	}
	if !Has([]string{"x", LogsContainer}, LogsContainer) {
		t.Error("Has must find an existing capability")
	}
}
```

- [ ] **Step 7: 运行，确认失败**

Run: `go test ./proto/capability/`
Expected: FAIL，`undefined: ProbeICMP`。

- [ ] **Step 8: 实现能力常量**

Create `proto/capability/capability.go`:

```go
// Package capability lists the capability strings an agent may declare in
// Hello.capabilities. The hub only sends a probe kind or a log request to
// agents that declared the matching capability.
package capability

const (
	ProbeICMP      = "probe.icmp"
	ProbeDNS       = "probe.dns"
	ProbeTLS       = "probe.tls"
	ProbeContainer = "probe.container"
	ProbeMultistep = "probe.multistep"
	ProbeHTTPJSON  = "probe.http_json"

	SnapshotContainers = "snapshot.containers"
	SnapshotSmart      = "snapshot.smart"
	SnapshotPools      = "snapshot.pools"
	SnapshotServices   = "snapshot.services"

	LogsContainer = "logs.container"
)

// Snapshot kinds carried by ovpv1.Snapshot.kind.
const (
	KindContainers = "containers"
	KindSmart      = "smart"
	KindPools      = "pools"
	KindServices   = "services"
)

// Kinds lists every snapshot kind.
var Kinds = []string{KindContainers, KindSmart, KindPools, KindServices}

// ForSnapshot returns the capability string for a snapshot kind.
func ForSnapshot(kind string) string { return "snapshot." + kind }

// Has reports whether list contains c.
func Has(list []string, c string) bool {
	for _, v := range list {
		if v == c {
			return true
		}
	}
	return false
}
```

- [ ] **Step 9: 写指标名的失败测试**

Create `proto/metrics/names_p2_test.go`:

```go
package metrics_test

import (
	"testing"

	"github.com/tsix2019/omniviewplus/proto/metrics"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

func TestP2MetricNames(t *testing.T) {
	want := map[string]string{
		metrics.TempCelsius: "temp.celsius", metrics.FanRPM: "fan.rpm",
		metrics.GPUUsage: "gpu.usage", metrics.GPUMemUsed: "gpu.mem_used", metrics.GPUMemTotal: "gpu.mem_total",
		metrics.GPUTemp: "gpu.temp", metrics.GPUPower: "gpu.power",
		metrics.SmartHealth: "smart.health", metrics.SmartTemp: "smart.temp",
		metrics.SmartPowerOnHours: "smart.power_on_hours", metrics.SmartReallocated: "smart.reallocated",
		metrics.SmartPending: "smart.pending", metrics.SmartWearPct: "smart.wear_pct",
		metrics.SmartMediaErrors: "smart.media_errors",
		metrics.PoolHealth: "pool.health", metrics.PoolUsed: "pool.used", metrics.PoolTotal: "pool.total",
		metrics.ContainerState: "container.state", metrics.ContainerCPU: "container.cpu",
		metrics.ContainerMem: "container.mem", metrics.ContainerMemLimit: "container.mem_limit",
		metrics.ContainerRxBps: "container.rx_bps", metrics.ContainerTxBps: "container.tx_bps",
		metrics.ContainerRestarts: "container.restarts",
		metrics.SvcFailed: "svc.failed", metrics.PkgUpdates: "pkg.updates",
	}
	if len(want) != 26 {
		t.Fatalf("want 26 distinct names, got %d (duplicate constant value?)", len(want))
	}
	for got, w := range want {
		if got != w {
			t.Errorf("constant = %q, want %q", got, w)
		}
		if !validate.MetricName(got) {
			t.Errorf("%q is rejected by validate.MetricName", got)
		}
	}
}

func TestExpectedInterval(t *testing.T) {
	cases := []struct {
		name string
		want time.Duration
	}{
		{metrics.SmartHealth, 30 * time.Minute},
		{metrics.SmartTemp, 30 * time.Minute},
		{metrics.PoolHealth, 5 * time.Minute},
		{metrics.PoolUsed, 5 * time.Minute},
		{metrics.SvcFailed, 5 * time.Minute},
		{metrics.PkgUpdates, 6 * time.Hour},
		{"traffic.used", time.Minute},
		{"traffic.days_left", time.Minute},
		{metrics.ContainerState, 10 * time.Second},
		{metrics.ContainerCPU, 10 * time.Second},
		// Everything else follows the report interval.
		{metrics.TempCelsius, 0},
		{metrics.FanRPM, 0},
		{metrics.GPUUsage, 0},
		{metrics.CPUUsage, 0},
		{metrics.DiskUsage, 0},
		{"probe.latency_ms", 0},
		{"", 0},
		// Only a whole first segment counts as the prefix.
		{"smart", 0},
		{"smartx.health", 0},
		{"pools.health", 0},
		{"containers.count", 0},
	}
	for _, c := range cases {
		if got := metrics.ExpectedInterval(c.name); got != c.want {
			t.Errorf("ExpectedInterval(%q) = %v, want %v", c.name, got, c.want)
		}
	}
}
```

`names_p2_test.go` 的导入列表因此是 `"testing"`、`"time"`、`metrics`、`validate` 四项。

- [ ] **Step 10: 运行，确认失败**

Run: `go test ./proto/metrics/`
Expected: FAIL，`undefined: metrics.TempCelsius`、`undefined: metrics.ExpectedInterval`。

- [ ] **Step 11: 实现指标名常量与 `ExpectedInterval`**

Create `proto/metrics/names_p2.go`:

```go
package metrics

// v0.2 metric names. The label of each metric is noted on the right.
const (
	TempCelsius = "temp.celsius" // sensor name, e.g. "coretemp/Package id 0"
	FanRPM      = "fan.rpm"      // fan name, e.g. "nct6798/fan1"

	GPUUsage    = "gpu.usage"     // "<index>:<short model>", percent
	GPUMemUsed  = "gpu.mem_used"  // bytes
	GPUMemTotal = "gpu.mem_total" // bytes
	GPUTemp     = "gpu.temp"      // °C
	GPUPower    = "gpu.power"     // watts

	SmartHealth       = "smart.health" // device name without /dev/; 1 healthy, 0 failing
	SmartTemp         = "smart.temp"   // °C
	SmartPowerOnHours = "smart.power_on_hours"
	SmartReallocated  = "smart.reallocated"  // ATA attribute 5 raw value
	SmartPending      = "smart.pending"      // ATA attribute 197 raw value
	SmartWearPct      = "smart.wear_pct"     // percent of rated life used
	SmartMediaErrors  = "smart.media_errors" // NVMe only

	PoolHealth = "pool.health" // "<type>:<name>"; 0 ok, 1 degraded, 2 failed
	PoolUsed   = "pool.used"   // bytes
	PoolTotal  = "pool.total"  // bytes

	ContainerState    = "container.state"     // container name; 1 running, 0 otherwise
	ContainerCPU      = "container.cpu"       // percent of one core, may exceed 100
	ContainerMem      = "container.mem"       // bytes
	ContainerMemLimit = "container.mem_limit" // bytes
	ContainerRxBps    = "container.rx_bps"    // bytes/second
	ContainerTxBps    = "container.tx_bps"    // bytes/second
	ContainerRestarts = "container.restarts"

	SvcFailed  = "svc.failed"  // no label; number of failed units
	PkgUpdates = "pkg.updates" // no label; number of upgradable packages
)

// expectedIntervals maps the first segment of a metric name to how often
// that metric is refreshed when it is slower than the report interval.
var expectedIntervals = map[string]time.Duration{
	"smart":     30 * time.Minute,
	"pool":      5 * time.Minute,
	"svc":       5 * time.Minute,
	"pkg":       6 * time.Hour,
	"traffic":   time.Minute,
	"container": 10 * time.Second,
}

// ExpectedInterval returns how often the named metric is expected to be
// updated. 0 means it follows the report interval. The alert engine treats a
// value as missing after 3 × max(report interval, ExpectedInterval(name)).
func ExpectedInterval(name string) time.Duration {
	prefix, _, ok := strings.Cut(name, ".")
	if !ok {
		return 0
	}
	return expectedIntervals[prefix]
}
```

该文件的 `package metrics` 行之后需要导入 `"strings"` 和 `"time"`：

```go
import (
	"strings"
	"time"
)
```

`container.` 的 10 秒对应规格 7.2.1 的 `max(上报间隔, 10 秒)`：函数只返回 10 秒，与上报间隔取大值由调用方（计划 3 的告警引擎）完成。`traffic.` 指标由计划 3 产生，这里只登记它的间隔。

- [ ] **Step 12: 运行全部 proto 测试**

Run: `go test ./proto/...`
Expected: 全部 `ok`。

- [ ] **Step 13: 提交**

```bash
git add proto/ovp/v1/agent.proto proto/ovp/v1/agent.pb.go proto/ovp/v1/p2_test.go proto/capability proto/metrics/names_p2.go proto/metrics/names_p2_test.go
git commit -m "feat(proto): add capabilities, snapshot and log stream messages for v0.2"
```

---

### Task 2: 校验增量（`proto/validate`）

**Files:**
- Create: `proto/validate/p2.go`
- Create: `proto/validate/p2_test.go`
- Modify: `proto/validate/` 中定义 `func Hello(h *ovpv1.Hello) error` 的文件（加一行）

**Interfaces:**
- Consumes: `validate.CleanString(s string, max int) string`；`validate.Hello(h *ovpv1.Hello) error`；Task 1 的 `ovpv1.Snapshot`、`ovpv1.LogChunk`、`ovpv1.LogRequest`、`capability.Kinds`。
- Produces（包 `validate`）：
  - 常量 `MaxSnapshotBytes = 256 << 10`、`MaxLogChunkBytes = 64 << 10`、`MaxLogTail = 1000`、`MaxCapabilities = 64`
  - `func Capabilities(in []string) []string`：丢弃不匹配 `^[a-z][a-z0-9_.]{0,63}$` 的项、去重、保序，最多保留 64 项；结果永不为 `nil`
  - `func SnapshotKind(kind string) bool`
  - `func ContainerName(s string) bool`：匹配 `^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`
  - `func Snapshot(s *ovpv1.Snapshot) error`
  - `func LogChunk(c *ovpv1.LogChunk) error`：就地清洗 `Error`（最长 256）
  - `func LogRequest(r *ovpv1.LogRequest) error`：就地把 `Tail` 钳到 1000
  - `validate.Hello` 现在会把 `h.Capabilities` 替换为 `Capabilities(h.Capabilities)`

- [ ] **Step 1: 写失败的测试**

Create `proto/validate/p2_test.go`:

```go
package validate

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func TestCapabilities(t *testing.T) {
	in := []string{"logs.container", "Bad Cap", "snapshot.smart", "logs.container", "", "probe.http_json", "x\x00y"}
	got := Capabilities(in)
	want := []string{"logs.container", "snapshot.smart", "probe.http_json"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := Capabilities(nil); got == nil || len(got) != 0 {
		t.Fatalf("Capabilities(nil) = %#v, want empty non-nil slice", got)
	}
	many := make([]string, 0, 100)
	for i := 0; i < 100; i++ {
		many = append(many, "cap."+strings.Repeat("a", i+1)[:1]+string(rune('a'+i%26))+string(rune('a'+i/26)))
	}
	if got := Capabilities(many); len(got) != MaxCapabilities {
		t.Fatalf("len = %d, want %d", len(got), MaxCapabilities)
	}
}

func TestSnapshotKindAndContainerName(t *testing.T) {
	for _, k := range []string{"containers", "smart", "pools", "services"} {
		if !SnapshotKind(k) {
			t.Errorf("SnapshotKind(%q) = false", k)
		}
	}
	for _, k := range []string{"", "hardware", "netinfo", "Containers"} {
		if SnapshotKind(k) {
			t.Errorf("SnapshotKind(%q) = true", k)
		}
	}
	for _, n := range []string{"web", "my-app_1", "a.b", "0db"} {
		if !ContainerName(n) {
			t.Errorf("ContainerName(%q) = false", n)
		}
	}
	for _, n := range []string{"", "/web", "a/b", "../x", "-web", "a b", "a?b", strings.Repeat("a", 129)} {
		if ContainerName(n) {
			t.Errorf("ContainerName(%q) = true", n)
		}
	}
}

func TestSnapshot(t *testing.T) {
	ok := &ovpv1.Snapshot{Kind: "smart", Json: []byte(`{"disks":[]}`)}
	if err := Snapshot(ok); err != nil {
		t.Fatalf("valid snapshot rejected: %v", err)
	}
	bad := []*ovpv1.Snapshot{
		nil,
		{Kind: "hardware", Json: []byte(`{}`)},
		{Kind: "smart", Json: nil},
		{Kind: "smart", Json: []byte(`{"disks":`)},
		{Kind: "smart", Json: []byte(`[1,2]`)},
		{Kind: "smart", Json: append([]byte(`{"a":"`), append(bytes.Repeat([]byte("x"), MaxSnapshotBytes), []byte(`"}`)...)...)},
	}
	for i, s := range bad {
		if err := Snapshot(s); err == nil {
			t.Errorf("case %d: invalid snapshot accepted", i)
		}
	}
}

func TestLogChunk(t *testing.T) {
	c := &ovpv1.LogChunk{StreamId: 1, Data: []byte("x"), Error: "bad\x00thing" + strings.Repeat("e", 400)}
	if err := LogChunk(c); err != nil {
		t.Fatalf("valid chunk rejected: %v", err)
	}
	if strings.ContainsRune(c.Error, 0) || len(c.Error) > 256 {
		t.Fatalf("error not cleaned: %q", c.Error)
	}
	if err := LogChunk(nil); err == nil {
		t.Error("nil chunk accepted")
	}
	if err := LogChunk(&ovpv1.LogChunk{StreamId: 0, Data: []byte("x")}); err == nil {
		t.Error("stream id 0 accepted")
	}
	big := &ovpv1.LogChunk{StreamId: 1, Data: bytes.Repeat([]byte("x"), MaxLogChunkBytes+1)}
	if err := LogChunk(big); err == nil {
		t.Error("oversized chunk accepted")
	}
}

func TestLogRequest(t *testing.T) {
	r := &ovpv1.LogRequest{StreamId: 3, Source: "container", Name: "web", Tail: 5000, Follow: true}
	if err := LogRequest(r); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
	if r.Tail != MaxLogTail {
		t.Fatalf("tail = %d, want %d", r.Tail, MaxLogTail)
	}
	bad := []*ovpv1.LogRequest{
		nil,
		{StreamId: 0, Source: "container", Name: "web"},
		{StreamId: 1, Source: "journal", Name: "web"},
		{StreamId: 1, Source: "container", Name: "../etc"},
	}
	for i, r := range bad {
		if err := LogRequest(r); err == nil {
			t.Errorf("case %d: invalid request accepted", i)
		}
	}
}

func TestHelloCleansCapabilities(t *testing.T) {
	h := &ovpv1.Hello{
		Protocol: 1, AgentVersion: "0.2.0", InstallType: "binary", Hostname: "box",
		Os: "linux", Arch: "amd64", Platform: "ubuntu 24.04", Kernel: "6.8.0",
		Capabilities: []string{"logs.container", "NOT VALID", "logs.container"},
	}
	if err := Hello(h); err != nil {
		t.Fatalf("Hello: %v", err)
	}
	if !reflect.DeepEqual(h.Capabilities, []string{"logs.container"}) {
		t.Fatalf("capabilities = %v", h.Capabilities)
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./proto/validate/ -run 'TestCapabilities|TestSnapshot|TestLogChunk|TestLogRequest|TestHelloCleansCapabilities'`
Expected: FAIL，`undefined: Capabilities`。

- [ ] **Step 3: 实现 `p2.go`**

Create `proto/validate/p2.go`:

```go
package validate

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"

	"github.com/tsix2019/omniviewplus/proto/capability"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

const (
	MaxSnapshotBytes = 256 << 10
	MaxLogChunkBytes = 64 << 10
	MaxLogTail       = 1000
	MaxCapabilities  = 64
)

var (
	capabilityRe    = regexp.MustCompile(`^[a-z][a-z0-9_.]{0,63}$`)
	containerNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)
)

// Capabilities drops malformed and duplicate entries, keeps order and caps
// the list at MaxCapabilities. The result is never nil.
func Capabilities(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, c := range in {
		if len(out) == MaxCapabilities {
			break
		}
		if seen[c] || !capabilityRe.MatchString(c) {
			continue
		}
		seen[c] = true
		out = append(out, c)
	}
	return out
}

// SnapshotKind reports whether kind is a known snapshot kind.
func SnapshotKind(kind string) bool {
	for _, k := range capability.Kinds {
		if k == kind {
			return true
		}
	}
	return false
}

// ContainerName reports whether s is a syntactically valid container name.
// It deliberately rejects slashes so the name is safe inside a URL path.
func ContainerName(s string) bool { return containerNameRe.MatchString(s) }

// Snapshot validates an inbound snapshot frame.
func Snapshot(s *ovpv1.Snapshot) error {
	if s == nil {
		return errors.New("validate: nil snapshot")
	}
	if !SnapshotKind(s.Kind) {
		return errors.New("validate: unknown snapshot kind")
	}
	if len(s.Json) == 0 || len(s.Json) > MaxSnapshotBytes {
		return errors.New("validate: snapshot size out of range")
	}
	trimmed := bytes.TrimSpace(s.Json)
	if len(trimmed) == 0 || trimmed[0] != '{' || !json.Valid(trimmed) {
		return errors.New("validate: snapshot is not a JSON object")
	}
	return nil
}

// LogChunk validates an inbound log chunk and cleans its error text in place.
func LogChunk(c *ovpv1.LogChunk) error {
	if c == nil {
		return errors.New("validate: nil log chunk")
	}
	if c.StreamId == 0 {
		return errors.New("validate: log chunk without stream id")
	}
	if len(c.Data) > MaxLogChunkBytes {
		return errors.New("validate: log chunk too large")
	}
	c.Error = CleanString(c.Error, 256)
	return nil
}

// LogRequest validates a log request received by the agent and clamps tail.
func LogRequest(r *ovpv1.LogRequest) error {
	if r == nil {
		return errors.New("validate: nil log request")
	}
	if r.StreamId == 0 {
		return errors.New("validate: log request without stream id")
	}
	if r.Source != "container" {
		return errors.New("validate: unsupported log source")
	}
	if !ContainerName(r.Name) {
		return errors.New("validate: invalid container name")
	}
	if r.Tail > MaxLogTail {
		r.Tail = MaxLogTail
	}
	return nil
}
```

- [ ] **Step 4: 在 `validate.Hello` 里清洗能力列表**

打开定义 `func Hello(h *ovpv1.Hello) error` 的文件。在该函数**成功返回之前**（最后一个 `return nil` 的上一行）加入：

```go
	h.Capabilities = Capabilities(h.Capabilities)
```

函数的其余部分不动。

- [ ] **Step 5: 运行测试**

Run: `go test ./proto/validate/ -v -run 'TestCapabilities|TestSnapshot|TestLogChunk|TestLogRequest|TestHelloCleansCapabilities'`
Expected: 六个测试全部 PASS。若 `TestHelloCleansCapabilities` 因第 1 期的 `Hello` 校验要求其他必填字段而失败，按报错补全测试里的 `Hello` 字段（只改测试输入，不改断言）。

Run: `go test ./proto/...`
Expected: 全部 `ok`。

- [ ] **Step 6: 提交**

```bash
git add proto/validate
git commit -m "feat(validate): validate snapshots, log frames and capability lists"
```

---

### Task 3: 外部命令执行器（`agent/execx`）

**Files:**
- Create: `agent/execx/execx.go`
- Create: `agent/execx/execx_test.go`
- Create: `agent/execx/execxtest/fake.go`

**Interfaces:**
- Consumes: 无（只用标准库）。
- Produces（包 `execx "github.com/tsix2019/omniviewplus/agent/execx"`）：
  - 常量 `DefaultTimeout = 20 * time.Second`、`DefaultMaxOutput = 4 << 20`
  - `var ErrNotFound = errors.New("execx: command not found")`
  - `type Result struct { Stdout []byte; ExitCode int; Truncated bool }`
  - `type Runner interface { Look(name string) bool; Run(ctx context.Context, name string, args ...string) (Result, error); Sample(ctx context.Context, d time.Duration, name string, args ...string) (Result, error) }`
    - `Look`：命令是否存在（`PATH` 查找，或绝对路径可执行）。
    - `Run`：命令不存在返回 `ErrNotFound`；超时或被取消返回包装了 `context.DeadlineExceeded`/`context.Canceled` 的错误；**非零退出码不是错误**（体现在 `Result.ExitCode`）；输出超过上限时截断并置 `Truncated`。
    - `Sample`：让一个不会自己退出的命令运行 `d` 后杀掉，返回已捕获的输出；被杀不算错误，此时 `ExitCode` 为 -1。
  - `type OS struct { Timeout time.Duration; MaxOutput int }`（零值用默认值），实现 `Runner`
  - `func Default() Runner`
- Produces（包 `execxtest "github.com/tsix2019/omniviewplus/agent/execx/execxtest"`）：
  - `type Fake struct{…}`，实现 `execx.Runner`
  - `func New() *Fake`
  - `func (f *Fake) Set(cmdline string, stdout string, exitCode int)`：`cmdline` 是命令名和参数用单个空格连接的字符串
  - `func (f *Fake) SetMissing(name string)`：之后 `Look(name)` 为假、`Run` 返回 `execx.ErrNotFound`
  - `func (f *Fake) Count(prefix string) int`：已执行的命令行中以 `prefix` 开头的条数
  - 未用 `Set` 登记过的命令名视为不存在；命令名存在但整条命令行未登记时 `Run` 返回非 `ErrNotFound` 的错误

- [ ] **Step 1: 写失败的测试**

测试用「测试二进制自己充当外部命令」的办法，在 Linux、macOS、Windows 上都能跑。

Create `agent/execx/execx_test.go`:

```go
package execx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// TestMain doubles as a helper process: when EXECX_HELPER is set the test
// binary behaves like a small external command instead of running tests.
func TestMain(m *testing.M) {
	switch os.Getenv("EXECX_HELPER") {
	case "":
		os.Exit(m.Run())
	case "echo":
		fmt.Print(strings.Join(os.Args[1:], "|"))
		os.Exit(0)
	case "exit3":
		fmt.Print("partial")
		os.Exit(3)
	case "flood":
		chunk := strings.Repeat("x", 64<<10)
		for i := 0; i < 80; i++ { // 5 MiB
			fmt.Print(chunk)
		}
		os.Exit(0)
	case "hang":
		fmt.Println("tick")
		os.Stdout.Sync()
		time.Sleep(time.Hour) // helper process only; the test kills it
	case "locale":
		fmt.Print(os.Getenv("LC_ALL"))
		os.Exit(0)
	}
}

func self() string { return os.Args[0] }

func TestRunPassesArgsVerbatim(t *testing.T) {
	t.Setenv("EXECX_HELPER", "echo")
	res, err := OS{}.Run(context.Background(), self(), "a b", "$HOME;rm -rf /", "--x=1")
	if err != nil {
		t.Fatal(err)
	}
	if got := string(res.Stdout); got != "a b|$HOME;rm -rf /|--x=1" {
		t.Fatalf("args were altered: %q", got)
	}
	if res.ExitCode != 0 || res.Truncated {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestRunNonZeroExitIsNotAnError(t *testing.T) {
	t.Setenv("EXECX_HELPER", "exit3")
	res, err := OS{}.Run(context.Background(), self())
	if err != nil {
		t.Fatalf("non-zero exit must not be an error: %v", err)
	}
	if res.ExitCode != 3 || string(res.Stdout) != "partial" {
		t.Fatalf("unexpected result: code=%d out=%q", res.ExitCode, res.Stdout)
	}
}

func TestRunMissingCommand(t *testing.T) {
	r := OS{}
	if r.Look("ovp-definitely-missing-command") {
		t.Fatal("Look reported a missing command as present")
	}
	_, err := r.Run(context.Background(), "ovp-definitely-missing-command", "x")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	if !r.Look(self()) {
		t.Fatal("Look must accept an absolute path to an executable")
	}
}

func TestRunCapsOutput(t *testing.T) {
	t.Setenv("EXECX_HELPER", "flood")
	res, err := OS{MaxOutput: 1 << 20}.Run(context.Background(), self())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Stdout) != 1<<20 || !res.Truncated {
		t.Fatalf("len=%d truncated=%v, want 1MiB and truncated", len(res.Stdout), res.Truncated)
	}
}

func TestRunTimesOut(t *testing.T) {
	t.Setenv("EXECX_HELPER", "hang")
	_, err := OS{Timeout: 300 * time.Millisecond}.Run(context.Background(), self())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want deadline exceeded", err)
	}
}

func TestSampleReturnsPartialOutput(t *testing.T) {
	t.Setenv("EXECX_HELPER", "hang")
	res, err := OS{}.Sample(context.Background(), 500*time.Millisecond, self())
	if err != nil {
		t.Fatalf("Sample must not fail when it kills the command: %v", err)
	}
	if !strings.HasPrefix(string(res.Stdout), "tick") || res.ExitCode != -1 {
		t.Fatalf("unexpected result: code=%d out=%q", res.ExitCode, res.Stdout)
	}
}

func TestRunForcesCLocale(t *testing.T) {
	t.Setenv("EXECX_HELPER", "locale")
	t.Setenv("LC_ALL", "zh_CN.UTF-8")
	res, err := OS{}.Run(context.Background(), self())
	if err != nil {
		t.Fatal(err)
	}
	if string(res.Stdout) != "C" {
		t.Fatalf("LC_ALL = %q, want C", res.Stdout)
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./agent/execx/`
Expected: FAIL，`undefined: OS`。

- [ ] **Step 3: 实现 `execx.go`**

Create `agent/execx/execx.go`:

```go
// Package execx runs external helper commands for collectors. Commands are
// started directly (never through a shell) with fixed arguments, a timeout
// and an output cap.
package execx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"
)

const (
	DefaultTimeout   = 20 * time.Second
	DefaultMaxOutput = 4 << 20
)

// ErrNotFound is returned when the command does not exist. Collectors treat
// it as "unsupported until restart".
var ErrNotFound = errors.New("execx: command not found")

// Result is the outcome of a finished (or killed) command.
type Result struct {
	Stdout    []byte
	ExitCode  int  // -1 when the process was killed by Sample
	Truncated bool // output exceeded the cap and was cut
}

// Runner abstracts command execution so collectors can be tested with
// recorded outputs.
type Runner interface {
	// Look reports whether the command exists.
	Look(name string) bool
	// Run executes the command. A non-zero exit code is not an error.
	Run(ctx context.Context, name string, args ...string) (Result, error)
	// Sample runs a command that does not exit on its own for at most d,
	// kills it and returns the output captured so far.
	Sample(ctx context.Context, d time.Duration, name string, args ...string) (Result, error)
}

// OS runs real processes. The zero value uses the default limits.
type OS struct {
	Timeout   time.Duration
	MaxOutput int
}

// Default returns the Runner used in production.
func Default() Runner { return OS{} }

func (o OS) Look(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func (o OS) Run(ctx context.Context, name string, args ...string) (Result, error) {
	limit := o.Timeout
	if limit <= 0 {
		limit = DefaultTimeout
	}
	return o.run(ctx, limit, false, name, args)
}

func (o OS) Sample(ctx context.Context, d time.Duration, name string, args ...string) (Result, error) {
	return o.run(ctx, d, true, name, args)
}

func (o OS) run(parent context.Context, limit time.Duration, killOK bool, name string, args []string) (Result, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		return Result{}, ErrNotFound
	}
	max := o.MaxOutput
	if max <= 0 {
		max = DefaultMaxOutput
	}
	ctx, cancel := context.WithTimeout(parent, limit)
	defer cancel()

	out := &capWriter{max: max}
	cmd := exec.CommandContext(ctx, path, args...)
	// Parsers rely on untranslated output.
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	cmd.Stdout = out
	cmd.WaitDelay = 2 * time.Second
	runErr := cmd.Run()

	res := Result{Stdout: out.buf.Bytes(), Truncated: out.truncated}
	if runErr == nil {
		return res, nil
	}
	if ctx.Err() != nil {
		if killOK && parent.Err() == nil {
			res.ExitCode = -1
			return res, nil
		}
		return res, fmt.Errorf("execx: %s: %w", name, ctx.Err())
	}
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) {
		res.ExitCode = exitErr.ExitCode()
		return res, nil
	}
	return res, fmt.Errorf("execx: %s: %w", name, runErr)
}

// capWriter keeps at most max bytes and silently discards the rest so the
// child never blocks on a full pipe.
type capWriter struct {
	buf       bytes.Buffer
	max       int
	truncated bool
}

func (w *capWriter) Write(p []byte) (int, error) {
	room := w.max - w.buf.Len()
	if room <= 0 {
		w.truncated = w.truncated || len(p) > 0
		return len(p), nil
	}
	if len(p) > room {
		w.buf.Write(p[:room])
		w.truncated = true
		return len(p), nil
	}
	w.buf.Write(p)
	return len(p), nil
}
```

- [ ] **Step 4: 运行测试**

Run: `go test ./agent/execx/ -v`
Expected: 七个测试全部 PASS。

- [ ] **Step 5: 实现测试用假 Runner**

Create `agent/execx/execxtest/fake.go`:

```go
// Package execxtest provides a scripted execx.Runner for collector tests.
package execxtest

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/agent/execx"
)

// Fake answers commands with outputs registered through Set.
type Fake struct {
	mu      sync.Mutex
	outputs map[string]execx.Result
	names   map[string]bool
	missing map[string]bool
	calls   []string
}

// New returns an empty Fake: every command is missing until Set is called.
func New() *Fake {
	return &Fake{outputs: map[string]execx.Result{}, names: map[string]bool{}, missing: map[string]bool{}}
}

// Set registers the output for an exact command line ("name arg1 arg2").
func (f *Fake) Set(cmdline string, stdout string, exitCode int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.outputs[cmdline] = execx.Result{Stdout: []byte(stdout), ExitCode: exitCode}
	f.names[strings.SplitN(cmdline, " ", 2)[0]] = true
}

// SetMissing makes the command disappear.
func (f *Fake) SetMissing(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.missing[name] = true
}

// Count returns how many executed command lines start with prefix.
func (f *Fake) Count(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func (f *Fake) Look(name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.names[name] && !f.missing[name]
}

func (f *Fake) Run(_ context.Context, name string, args ...string) (execx.Result, error) {
	cmdline := strings.TrimSpace(name + " " + strings.Join(args, " "))
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.names[name] || f.missing[name] {
		return execx.Result{}, execx.ErrNotFound
	}
	f.calls = append(f.calls, cmdline)
	res, ok := f.outputs[cmdline]
	if !ok {
		return execx.Result{}, fmt.Errorf("execxtest: unexpected command: %s", cmdline)
	}
	return res, nil
}

func (f *Fake) Sample(ctx context.Context, _ time.Duration, name string, args ...string) (execx.Result, error) {
	return f.Run(ctx, name, args...)
}
```

- [ ] **Step 6: 确认可编译并提交**

Run: `go vet ./agent/execx/...`
Expected: 无输出。

```bash
git add agent/execx
git commit -m "feat(agent): add execx runner for external helper commands"
```

---

### Task 4: 采集器公共设施（`agent/collector/deep.go`）

**Files:**
- Create: `agent/collector/deep.go`
- Create: `agent/collector/deep_test.go`

**Interfaces:**
- Consumes: 第 1 期 `collector.Sample{Metric, Label string; Value float64}`、`collector.Collector`；`clock.Clock`、`clock.NewFake`；Task 3 的 `execx.Runner`、`execx.Default()`；Task 1 的 `metrics.*` 常量。
- Produces（包 `collector`，后续采集器任务全部依赖）：
  - `type Snapshotter interface { SnapshotKind() string; SnapshotSupported() bool; Snapshot() []byte }`：`Snapshot` 返回最近一次生成的快照 JSON，尚无数据时返回 `nil`
  - `type DeepOptions struct { Runner execx.Runner; Clock clock.Clock; SysRoot, ProcRoot string; DockerHost string; Smartctl string; Inline bool }`
    - 默认值：`Runner = execx.Default()`、`Clock = clock.Real()`、`SysRoot = $HOST_SYS 或 "/sys"`、`ProcRoot = $HOST_PROC 或 "/proc"`、`DockerHost = "unix:///var/run/docker.sock"`、`Smartctl = "smartctl"`
    - `Inline` 为真时后台刷新改为在 `Collect` 里同步执行（供 `diagnose` 和测试使用）
  - `func SetDeepOptions(o DeepOptions)`：进程启动时调用一次，必须早于任何采集器的 `Unsupported`/`Collect`
  - 未导出、供同包采集器使用：
    - `type deepBase struct{ preset *DeepOptions; … }`，方法 `opts() DeepOptions`（测试里给 `preset` 赋值即可注入选项）
    - `type refresher struct{ interval time.Duration; … }`，方法 `kick(clk clock.Clock, inline bool, fn func(ctx context.Context))`：首次调用必定执行；之后距上次**开始**执行不足 `interval`、或上一次仍在执行时跳过；`inline` 为假时在新协程里执行
    - `type sampleCache struct{…}`，方法 `set(samples []Sample, snap []byte)`、`appendTo(out []Sample) []Sample`、`snapshot() []byte`、`kill()`、`isDead() bool`
    - `type unsupportedOnly struct{ name string; metrics []string }`，实现 `Collector`（`Collect` 不产生样本）
    - `var sensorsMetrics, gpuMetrics, smartMetrics, poolsMetrics, containersMetrics, servicesMetrics []string`
    - `func readTrim(path string) (string, bool)`、`func readNum(path string) (float64, bool)`、`func clipLabel(s string) string`（截到 128 个字符）
  - 测试辅助（`deep_test.go`，同包其他测试文件可直接用）：
    - `func sampleValue(t *testing.T, ss []Sample, metric, label string) float64`（找不到则 `t.Fatalf`）
    - `func hasSample(ss []Sample, metric, label string) bool`
    - `func near(a, b float64) bool`（差值小于 1e-6）
    - `func fixture(t *testing.T, name string) string`（读 `testdata/<name>`）
    - `func testClock() *clock.Fake`（起点 `time.UnixMilli(1790000000000)`）

- [ ] **Step 1: 写失败的测试**

Create `agent/collector/deep_test.go`:

```go
package collector

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

func sampleValue(t *testing.T, ss []Sample, metric, label string) float64 {
	t.Helper()
	for _, s := range ss {
		if s.Metric == metric && s.Label == label {
			return s.Value
		}
	}
	t.Fatalf("sample %s{%s} not found in %v", metric, label, ss)
	return 0
}

func hasSample(ss []Sample, metric, label string) bool {
	for _, s := range ss {
		if s.Metric == metric && s.Label == label {
			return true
		}
	}
	return false
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", filepath.FromSlash(name)))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	return string(b)
}

func testClock() *clock.Fake { return clock.NewFake(time.UnixMilli(1790000000000)) }

func TestRefresherHonoursInterval(t *testing.T) {
	clk := testClock()
	r := &refresher{interval: 10 * time.Second}
	n := 0
	fn := func(context.Context) { n++ }

	r.kick(clk, true, fn)
	r.kick(clk, true, fn)
	if n != 1 {
		t.Fatalf("after two immediate kicks n = %d, want 1", n)
	}
	clk.Advance(9 * time.Second)
	r.kick(clk, true, fn)
	if n != 1 {
		t.Fatalf("kick before the interval elapsed ran fn (n = %d)", n)
	}
	clk.Advance(time.Second)
	r.kick(clk, true, fn)
	if n != 2 {
		t.Fatalf("kick after the interval did not run fn (n = %d)", n)
	}
}

func TestRefresherZeroIntervalRunsEveryTime(t *testing.T) {
	clk := testClock()
	r := &refresher{}
	n := 0
	for i := 0; i < 3; i++ {
		r.kick(clk, true, func(context.Context) { n++ })
	}
	if n != 3 {
		t.Fatalf("n = %d, want 3", n)
	}
}

func TestRefresherSkipsWhileRunning(t *testing.T) {
	clk := testClock()
	r := &refresher{}
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	r.kick(clk, false, func(context.Context) {
		close(started)
		<-release
		close(done)
	})
	<-started
	ran := false
	r.kick(clk, false, func(context.Context) { ran = true }) // skipped: returns without starting anything
	close(release)
	<-done
	if ran {
		t.Fatal("a second refresh started while the first was still running")
	}
}

func TestSampleCache(t *testing.T) {
	var c sampleCache
	if got := c.appendTo(nil); len(got) != 0 || c.snapshot() != nil {
		t.Fatal("empty cache must yield nothing")
	}
	c.set([]Sample{{Metric: "m", Label: "l", Value: 1}}, []byte(`{}`))
	out := c.appendTo([]Sample{{Metric: "x"}})
	if len(out) != 2 || out[1].Metric != "m" {
		t.Fatalf("appendTo = %v", out)
	}
	if string(c.snapshot()) != `{}` {
		t.Fatalf("snapshot = %q", c.snapshot())
	}
	c.kill()
	if !c.isDead() || len(c.appendTo(nil)) != 0 || c.snapshot() != nil {
		t.Fatal("a dead cache must yield nothing")
	}
}

func TestDeepOptionsDefaults(t *testing.T) {
	t.Setenv("HOST_SYS", "")
	t.Setenv("HOST_PROC", "/host/proc")
	o := DeepOptions{}.withDefaults()
	if o.Runner == nil || o.Clock == nil {
		t.Fatal("Runner and Clock must default to non-nil")
	}
	if o.SysRoot != "/sys" || o.ProcRoot != "/host/proc" {
		t.Fatalf("roots = %q %q", o.SysRoot, o.ProcRoot)
	}
	if o.DockerHost != "unix:///var/run/docker.sock" || o.Smartctl != "smartctl" {
		t.Fatalf("defaults = %q %q", o.DockerHost, o.Smartctl)
	}
}

func TestUnsupportedOnly(t *testing.T) {
	u := unsupportedOnly{name: "gpu", metrics: gpuMetrics}
	if u.Name() != "gpu" || len(u.Unsupported()) != len(gpuMetrics) {
		t.Fatalf("stub = %v %v", u.Name(), u.Unsupported())
	}
	out, err := u.Collect(context.Background(), 0, nil)
	if err != nil || len(out) != 0 {
		t.Fatalf("Collect = %v, %v", out, err)
	}
}

func TestClipLabel(t *testing.T) {
	long := make([]rune, 200)
	for i := range long {
		long[i] = '温'
	}
	if got := []rune(clipLabel(string(long))); len(got) != 128 {
		t.Fatalf("len = %d, want 128", len(got))
	}
	if clipLabel("short") != "short" {
		t.Fatal("short labels must be unchanged")
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./agent/collector/ -run 'TestRefresher|TestSampleCache|TestDeepOptionsDefaults|TestUnsupportedOnly|TestClipLabel'`
Expected: FAIL，`undefined: refresher`。

- [ ] **Step 3: 实现 `deep.go`**

Create `agent/collector/deep.go`:

```go
package collector

import (
	"context"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/agent/execx"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// Snapshotter is implemented by collectors that also publish a non-numeric
// state snapshot (see ovpv1.Snapshot).
type Snapshotter interface {
	SnapshotKind() string
	// SnapshotSupported reports whether this collector can produce snapshots
	// on this machine at all.
	SnapshotSupported() bool
	// Snapshot returns the most recent snapshot JSON, or nil when none exists yet.
	Snapshot() []byte
}

// DeepOptions configures the v0.2 collectors. Zero fields get defaults.
type DeepOptions struct {
	Runner     execx.Runner
	Clock      clock.Clock
	SysRoot    string // default: $HOST_SYS or /sys
	ProcRoot   string // default: $HOST_PROC or /proc
	DockerHost string // default: unix:///var/run/docker.sock
	Smartctl   string // default: smartctl (looked up in PATH)
	Inline     bool   // run refreshes synchronously (diagnose, tests)
}

var (
	deepMu   sync.RWMutex
	deepOpts DeepOptions
)

// SetDeepOptions must be called once at start-up, before any collector runs.
func SetDeepOptions(o DeepOptions) {
	deepMu.Lock()
	deepOpts = o
	deepMu.Unlock()
}

func currentDeepOptions() DeepOptions {
	deepMu.RLock()
	defer deepMu.RUnlock()
	return deepOpts.withDefaults()
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func (o DeepOptions) withDefaults() DeepOptions {
	if o.Runner == nil {
		o.Runner = execx.Default()
	}
	if o.Clock == nil {
		o.Clock = clock.Real()
	}
	if o.SysRoot == "" {
		o.SysRoot = envOr("HOST_SYS", "/sys")
	}
	if o.ProcRoot == "" {
		o.ProcRoot = envOr("HOST_PROC", "/proc")
	}
	if o.DockerHost == "" {
		o.DockerHost = "unix:///var/run/docker.sock"
	}
	if o.Smartctl == "" {
		o.Smartctl = "smartctl"
	}
	return o
}

// deepBase resolves options lazily so collectors can be registered in init()
// before the configuration is known. Tests set preset.
type deepBase struct {
	preset *DeepOptions
	once   sync.Once
	o      DeepOptions
}

func (b *deepBase) opts() DeepOptions {
	b.once.Do(func() {
		if b.preset != nil {
			b.o = b.preset.withDefaults()
		} else {
			b.o = currentDeepOptions()
		}
	})
	return b.o
}

// refreshBudget bounds one background refresh (several external commands).
const refreshBudget = 2 * time.Minute

// refresher gives a collector its own interval, independent of how often
// Collect is called.
type refresher struct {
	interval time.Duration // 0: refresh on every kick

	mu      sync.Mutex
	last    time.Time
	ran     bool
	running bool
}

// kick runs fn when the interval has elapsed since the previous run started
// and no run is in flight. With inline=false fn runs in a new goroutine.
func (r *refresher) kick(clk clock.Clock, inline bool, fn func(ctx context.Context)) {
	now := clk.Now()
	r.mu.Lock()
	if r.running || (r.ran && now.Sub(r.last) < r.interval) {
		r.mu.Unlock()
		return
	}
	r.running, r.ran, r.last = true, true, now
	r.mu.Unlock()

	run := func() {
		ctx, cancel := context.WithTimeout(context.Background(), refreshBudget)
		defer cancel()
		fn(ctx)
		r.mu.Lock()
		r.running = false
		r.mu.Unlock()
	}
	if inline {
		run()
		return
	}
	go run()
}

// sampleCache holds the result of the latest refresh.
type sampleCache struct {
	mu      sync.Mutex
	samples []Sample
	snap    []byte
	dead    bool
}

func (c *sampleCache) set(samples []Sample, snap []byte) {
	c.mu.Lock()
	if !c.dead {
		c.samples, c.snap = samples, snap
	}
	c.mu.Unlock()
}

func (c *sampleCache) appendTo(out []Sample) []Sample {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append(out, c.samples...)
}

func (c *sampleCache) snapshot() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snap
}

// kill marks the collector as unsupported until restart and drops its data.
func (c *sampleCache) kill() {
	c.mu.Lock()
	c.dead, c.samples, c.snap = true, nil, nil
	c.mu.Unlock()
}

func (c *sampleCache) isDead() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.dead
}

// unsupportedOnly stands in for a collector that is compiled out or not
// available on this platform, so the panel shows "unsupported" instead of
// silently missing data.
type unsupportedOnly struct {
	name    string
	metrics []string
}

func (u unsupportedOnly) Name() string          { return u.name }
func (u unsupportedOnly) Unsupported() []string { return u.metrics }
func (u unsupportedOnly) Collect(_ context.Context, _ time.Duration, out []Sample) ([]Sample, error) {
	return out, nil
}

var (
	sensorsMetrics = []string{metrics.TempCelsius, metrics.FanRPM}
	gpuMetrics     = []string{metrics.GPUUsage, metrics.GPUMemUsed, metrics.GPUMemTotal, metrics.GPUTemp, metrics.GPUPower}
	smartMetrics   = []string{
		metrics.SmartHealth, metrics.SmartTemp, metrics.SmartPowerOnHours, metrics.SmartReallocated,
		metrics.SmartPending, metrics.SmartWearPct, metrics.SmartMediaErrors,
	}
	poolsMetrics      = []string{metrics.PoolHealth, metrics.PoolUsed, metrics.PoolTotal}
	containersMetrics = []string{
		metrics.ContainerState, metrics.ContainerCPU, metrics.ContainerMem, metrics.ContainerMemLimit,
		metrics.ContainerRxBps, metrics.ContainerTxBps, metrics.ContainerRestarts,
	}
	servicesMetrics = []string{metrics.SvcFailed, metrics.PkgUpdates}
)

func readTrim(path string) (string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(b)), true
}

func readNum(path string) (float64, bool) {
	s, ok := readTrim(path)
	if !ok {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil
}

// clipLabel cuts a label to the protocol limit of 128 characters.
func clipLabel(s string) string {
	r := []rune(s)
	if len(r) <= 128 {
		return s
	}
	return string(r[:128])
}
```

- [ ] **Step 4: 运行测试**

Run: `go test ./agent/collector/ -v -run 'TestRefresher|TestSampleCache|TestDeepOptionsDefaults|TestUnsupportedOnly|TestClipLabel'`
Expected: 七个测试全部 PASS。

- [ ] **Step 5: 提交**

```bash
git add agent/collector/deep.go agent/collector/deep_test.go
git commit -m "feat(agent): add shared infrastructure for interval-based collectors"
```

---

### Task 5: `sensors` 采集器（温度与风扇）

数据源（已核对）：Linux hwmon 的布局是 `/sys/class/hwmon/hwmonN/` 下的 `name`（芯片名）、`tempM_input`（毫摄氏度）、可选的 `tempM_label`、`fanM_input`（转/分）、可选的 `fanM_label`。没有 hwmon 温度时回退到 `/sys/class/thermal/thermal_zoneN/` 的 `type` 和 `temp`（毫摄氏度）。Windows 用 gopsutil v4 的 `sensors.TemperaturesWithContext`，它查询 `root/wmi` 命名空间的 `MSAcpi_ThermalZoneTemperature` 并把开尔文×10 换算成摄氏度（通常需要管理员权限，读不到时声明不支持）。

**Files:**
- Create: `agent/collector/sensors_sysfs.go`
- Create: `agent/collector/sensors_sysfs_test.go`
- Create: `agent/collector/sensors_windows.go`
- Create: `agent/collector/testdata/sysfs/pc/…`、`agent/collector/testdata/sysfs/sbc/…`、`agent/collector/testdata/sysfs/empty/.gitkeep`

**Interfaces:**
- Consumes（Task 4，包 `collector`）：`deepBase`（字段 `preset *DeepOptions`，方法 `opts() DeepOptions`）、`DeepOptions.SysRoot`、`readTrim(path) (string, bool)`、`readNum(path) (float64, bool)`、`clipLabel(s) string`、`sensorsMetrics`；测试辅助 `sampleValue`、`hasSample`、`near`。`metrics.TempCelsius = "temp.celsius"`、`metrics.FanRPM = "fan.rpm"`。
- Produces（包 `collector`）：
  - `type sensorsCollector struct{ deepBase; … }`，实现 `Collector`，`Name()` 返回 `"sensors"`；零值可用（Task 12 用 `&sensorsCollector{}` 注册）
  - 标签格式：hwmon 为 `<芯片名>/<label 文件内容，或 temp1、fan1 这样的基名>`；同名芯片第二个起为 `<芯片名>#2`、`#3`…；thermal zone 为 `thermal/<type>`
  - Windows 文件在 `init()` 里自行注册 `sensors` 采集器（Linux 与其他平台的注册在 Task 12）

- [ ] **Step 1: 创建 sysfs 夹具**

在仓库根目录运行（Git Bash 或任意 POSIX shell）：

```bash
d=agent/collector/testdata/sysfs
mkdir -p $d/pc/class/hwmon/hwmon0 $d/pc/class/hwmon/hwmon1 $d/pc/class/hwmon/hwmon2 $d/pc/class/hwmon/hwmon3
printf 'coretemp\n'     > $d/pc/class/hwmon/hwmon0/name
printf '45000\n'        > $d/pc/class/hwmon/hwmon0/temp1_input
printf 'Package id 0\n' > $d/pc/class/hwmon/hwmon0/temp1_label
printf '43000\n'        > $d/pc/class/hwmon/hwmon0/temp2_input
printf 'Core 0\n'       > $d/pc/class/hwmon/hwmon0/temp2_label
printf 'nct6798\n'      > $d/pc/class/hwmon/hwmon1/name
printf '38500\n'        > $d/pc/class/hwmon/hwmon1/temp1_input
printf '255000\n'       > $d/pc/class/hwmon/hwmon1/temp2_input
printf '1180\n'         > $d/pc/class/hwmon/hwmon1/fan1_input
printf '0\n'            > $d/pc/class/hwmon/hwmon1/fan2_input
printf 'nvme\n'         > $d/pc/class/hwmon/hwmon2/name
printf '36850\n'        > $d/pc/class/hwmon/hwmon2/temp1_input
printf 'Composite\n'    > $d/pc/class/hwmon/hwmon2/temp1_label
printf 'nvme\n'         > $d/pc/class/hwmon/hwmon3/name
printf '41850\n'        > $d/pc/class/hwmon/hwmon3/temp1_input
printf 'Composite\n'    > $d/pc/class/hwmon/hwmon3/temp1_label
mkdir -p $d/sbc/class/thermal/thermal_zone0
printf 'cpu-thermal\n'  > $d/sbc/class/thermal/thermal_zone0/type
printf '51234\n'        > $d/sbc/class/thermal/thermal_zone0/temp
mkdir -p $d/empty
: > $d/empty/.gitkeep
```

`pc` 模拟一台台式机（Intel CPU、Nuvoton 主板芯片、两块 NVMe）；`hwmon1/temp2_input` 的 255000 是主板上未接探头的引脚常见的假读数，应被丢弃。`sbc` 模拟只有 thermal zone 的 ARM 单板机。

- [ ] **Step 2: 写失败的测试**

Create `agent/collector/sensors_sysfs_test.go`:

```go
package collector

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/tsix2019/omniviewplus/proto/metrics"
)

func newTestSensors(root string) *sensorsCollector {
	c := &sensorsCollector{}
	c.preset = &DeepOptions{SysRoot: filepath.Join("testdata", "sysfs", root)}
	return c
}

func TestSensorsHwmon(t *testing.T) {
	c := newTestSensors("pc")
	if u := c.Unsupported(); len(u) != 0 {
		t.Fatalf("Unsupported = %v, want none", u)
	}
	out, err := c.Collect(context.Background(), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	temps := map[string]float64{
		"coretemp/Package id 0": 45,
		"coretemp/Core 0":       43,
		"nct6798/temp1":         38.5,
		"nvme/Composite":        36.85,
		"nvme#2/Composite":      41.85,
	}
	for label, want := range temps {
		if got := sampleValue(t, out, metrics.TempCelsius, label); !near(got, want) {
			t.Errorf("temp %q = %v, want %v", label, got, want)
		}
	}
	if got := sampleValue(t, out, metrics.FanRPM, "nct6798/fan1"); got != 1180 {
		t.Errorf("fan1 = %v", got)
	}
	if got := sampleValue(t, out, metrics.FanRPM, "nct6798/fan2"); got != 0 {
		t.Errorf("fan2 = %v (a stopped fan must be reported as 0)", got)
	}
	if hasSample(out, metrics.TempCelsius, "nct6798/temp2") {
		t.Error("bogus 255°C reading was not discarded")
	}
	if len(out) != 7 {
		t.Errorf("len(out) = %d, want 7: %v", len(out), out)
	}
}

func TestSensorsThermalZoneFallback(t *testing.T) {
	c := newTestSensors("sbc")
	if u := c.Unsupported(); !reflect.DeepEqual(u, []string{metrics.FanRPM}) {
		t.Fatalf("Unsupported = %v, want [fan.rpm]", u)
	}
	out, _ := c.Collect(context.Background(), 0, nil)
	if got := sampleValue(t, out, metrics.TempCelsius, "thermal/cpu-thermal"); !near(got, 51.234) {
		t.Errorf("temp = %v", got)
	}
	if len(out) != 1 {
		t.Errorf("len(out) = %d, want 1", len(out))
	}
}

func TestSensorsNothingFound(t *testing.T) {
	c := newTestSensors("empty")
	if u := c.Unsupported(); !reflect.DeepEqual(u, sensorsMetrics) {
		t.Fatalf("Unsupported = %v, want %v", u, sensorsMetrics)
	}
	out, err := c.Collect(context.Background(), 0, []Sample{{Metric: "keep"}})
	if err != nil || len(out) != 1 {
		t.Fatalf("Collect = %v, %v; existing samples must be preserved and nothing added", out, err)
	}
}
```

- [ ] **Step 3: 运行，确认失败**

Run: `go test ./agent/collector/ -run TestSensors`
Expected: FAIL，`undefined: sensorsCollector`。

- [ ] **Step 4: 实现 sysfs 读取**

Create `agent/collector/sensors_sysfs.go`:

```go
package collector

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// sensorsCollector reads temperatures and fan speeds from Linux sysfs.
// Reading sysfs is cheap, so it collects synchronously on every report.
type sensorsCollector struct {
	deepBase
	detect sync.Once
	unsup  []string
}

func (c *sensorsCollector) Name() string { return "sensors" }

func (c *sensorsCollector) read() []Sample {
	root := c.opts().SysRoot
	out := readHwmon(root)
	for _, s := range out {
		if s.Metric == metrics.TempCelsius {
			return out
		}
	}
	// Many ARM boards expose temperatures only as thermal zones.
	return append(out, readThermalZones(root)...)
}

func (c *sensorsCollector) Unsupported() []string {
	c.detect.Do(func() {
		temp, fan := false, false
		for _, s := range c.read() {
			switch s.Metric {
			case metrics.TempCelsius:
				temp = true
			case metrics.FanRPM:
				fan = true
			}
		}
		if !temp {
			c.unsup = append(c.unsup, metrics.TempCelsius)
		}
		if !fan {
			c.unsup = append(c.unsup, metrics.FanRPM)
		}
	})
	return c.unsup
}

func (c *sensorsCollector) Collect(_ context.Context, _ time.Duration, out []Sample) ([]Sample, error) {
	return append(out, c.read()...), nil
}

// numbered returns name for the first occurrence and name#2, name#3… after.
func numbered(seen map[string]int, name string) string {
	seen[name]++
	if n := seen[name]; n > 1 {
		return fmt.Sprintf("%s#%d", name, n)
	}
	return name
}

func readHwmon(sysRoot string) []Sample {
	dirs, _ := filepath.Glob(filepath.Join(sysRoot, "class", "hwmon", "hwmon*"))
	sort.Strings(dirs)
	seen := map[string]int{}
	var out []Sample
	for _, dir := range dirs {
		chip, ok := readTrim(filepath.Join(dir, "name"))
		if !ok || chip == "" {
			chip = filepath.Base(dir)
		}
		chip = numbered(seen, chip)
		out = appendHwmonInputs(out, dir, chip, "temp", metrics.TempCelsius, 1000)
		out = appendHwmonInputs(out, dir, chip, "fan", metrics.FanRPM, 1)
	}
	return out
}

func appendHwmonInputs(out []Sample, dir, chip, prefix, metric string, div float64) []Sample {
	files, _ := filepath.Glob(filepath.Join(dir, prefix+"*_input"))
	sort.Strings(files)
	for _, f := range files {
		raw, ok := readNum(f)
		if !ok {
			continue // sensors that are present but unreadable return an I/O error
		}
		v := raw / div
		if metric == metrics.TempCelsius && (v < -50 || v > 200) {
			continue // unconnected probe
		}
		base := strings.TrimSuffix(filepath.Base(f), "_input")
		label, ok := readTrim(filepath.Join(dir, base+"_label"))
		if !ok || label == "" {
			label = base
		}
		out = append(out, Sample{Metric: metric, Label: clipLabel(chip + "/" + label), Value: v})
	}
	return out
}

func readThermalZones(sysRoot string) []Sample {
	dirs, _ := filepath.Glob(filepath.Join(sysRoot, "class", "thermal", "thermal_zone*"))
	sort.Strings(dirs)
	seen := map[string]int{}
	var out []Sample
	for _, dir := range dirs {
		raw, ok := readNum(filepath.Join(dir, "temp"))
		if !ok {
			continue
		}
		v := raw / 1000
		if v < -50 || v > 200 {
			continue
		}
		typ, ok := readTrim(filepath.Join(dir, "type"))
		if !ok || typ == "" {
			typ = filepath.Base(dir)
		}
		out = append(out, Sample{Metric: metrics.TempCelsius, Label: clipLabel("thermal/" + numbered(seen, typ)), Value: v})
	}
	return out
}
```

- [ ] **Step 5: 运行测试**

Run: `go test ./agent/collector/ -v -run TestSensors`
Expected: `TestSensorsHwmon`、`TestSensorsThermalZoneFallback`、`TestSensorsNothingFound` 全部 PASS。

- [ ] **Step 6: 实现 Windows 采集器**

Create `agent/collector/sensors_windows.go`:

```go
//go:build windows

package collector

import (
	"context"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/sensors"

	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// winSensors reads ACPI thermal zones through WMI
// (root/wmi, MSAcpi_ThermalZoneTemperature) via gopsutil. Fan speed is not
// available on Windows without vendor drivers.
type winSensors struct {
	detect sync.Once
	unsup  []string
}

func (c *winSensors) Name() string { return "sensors" }

func (c *winSensors) read(ctx context.Context) []Sample {
	// gopsutil may return partial results together with a warnings error.
	stats, _ := sensors.TemperaturesWithContext(ctx)
	var out []Sample
	for _, s := range stats {
		if s.Temperature < -50 || s.Temperature > 200 {
			continue
		}
		out = append(out, Sample{Metric: metrics.TempCelsius, Label: clipLabel(s.SensorKey), Value: s.Temperature})
	}
	return out
}

func (c *winSensors) Unsupported() []string {
	c.detect.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		c.unsup = []string{metrics.FanRPM}
		if len(c.read(ctx)) == 0 {
			c.unsup = []string{metrics.TempCelsius, metrics.FanRPM}
		}
	})
	return c.unsup
}

func (c *winSensors) Collect(ctx context.Context, _ time.Duration, out []Sample) ([]Sample, error) {
	if len(c.Unsupported()) == 2 {
		return out, nil
	}
	return append(out, c.read(ctx)...), nil
}

func init() { Register(&winSensors{}) }
```

- [ ] **Step 7: 确认 Windows 与 Linux 都能编译**

Run: `GOOS=windows GOARCH=amd64 go vet ./agent/collector/ && GOOS=linux GOARCH=amd64 go vet ./agent/collector/`
Expected: 无输出。

- [ ] **Step 8: 提交**

```bash
git add agent/collector/sensors_sysfs.go agent/collector/sensors_sysfs_test.go agent/collector/sensors_windows.go agent/collector/testdata/sysfs
git commit -m "feat(agent): add sensors collector for temperatures and fans"
```

---

### Task 6: `gpu` 采集器

数据源（已核对）：

- Nvidia：`nvidia-smi --query-gpu=index,name,utilization.gpu,memory.used,memory.total,temperature.gpu,power.draw --format=csv,noheader,nounits`，每块显卡一行，逗号加空格分隔；显存单位 MiB，功耗单位 W；不支持的字段输出 `[N/A]` 或 `[Not Supported]`。
- AMD（Linux）：`/sys/class/drm/cardN/device/` 下 `vendor`（`0x1002`）、`gpu_busy_percent`（%）、`mem_info_vram_used`、`mem_info_vram_total`（字节）、`hwmon/hwmon*/temp1_input`（毫摄氏度）、`hwmon/hwmon*/power1_average`（微瓦；较新内核为 `power1_input`）。同目录下的 `card1-DP-1` 之类是显示接口，不是显卡。
- Intel：`intel_gpu_top -J -s 500 -o -` 持续输出、不会自行退出（没有「采样 N 次后退出」的通用选项），输出是一个不闭合的 JSON 数组，每个元素形如 `{"period": {…}, "rc6": {…}, "power": {"GPU": 1.84, "Package": 9.31, "unit": "W"}, "engines": {"Render/3D/0": {"busy": 18.5, "sema": 0, "wait": 0, "unit": "%"}, …}}`；第一个元素的周期很短、数值无意义；旧版本的 `power` 是 `{"value": …, "unit": "W"}`，也可能没有 `power`。因此用 `execx.Runner.Sample` 运行 1.5 秒后杀掉，取最后一个完整对象。

**Files:**
- Create: `agent/collector/gpu.go`
- Create: `agent/collector/gpu_test.go`
- Create: `agent/collector/testdata/nvidia-smi.csv`
- Create: `agent/collector/testdata/intel_gpu_top.json`
- Create: `agent/collector/testdata/sysfs/amdgpu/…`

**Interfaces:**
- Consumes（Task 4，包 `collector`）：`deepBase`、`DeepOptions{Runner, Clock, SysRoot, Inline}`、`refresher`（`kick(clk, inline, fn)`）、`sampleCache`（`set`、`appendTo`）、`readTrim`、`readNum`、`clipLabel`、`gpuMetrics`；测试辅助 `sampleValue`、`hasSample`、`near`、`fixture`、`testClock`。Task 3：`execx.Runner`（`Look`、`Run`、`Sample`）、`execx.ErrNotFound`、`execxtest.New()`、`(*execxtest.Fake).Set(cmdline, stdout string, exitCode int)`、`SetMissing(name)`。`metrics.GPUUsage`、`GPUMemUsed`、`GPUMemTotal`、`GPUTemp`、`GPUPower`。
- Produces（包 `collector`）：
  - `func newGPU() *gpuCollector`，实现 `Collector`，`Name()` 返回 `"gpu"`；刷新间隔 0（每次 `Collect` 触发一次后台刷新，上一次没跑完则跳过）
  - 标签：Nvidia 为 `<index>:<去掉 "NVIDIA "、"GeForce " 前缀的型号>`（如 `0:RTX 3080`）；AMD 为 `<card 编号>:Radeon`；Intel 为 `0:Intel`
  - `Unsupported()`：三种都没有时返回全部 5 个指标；只有 Intel 时返回 `gpu.mem_used`、`gpu.mem_total`、`gpu.temp`；否则为空

- [ ] **Step 1: 创建夹具**

Create `agent/collector/testdata/nvidia-smi.csv`:

```
0, NVIDIA GeForce RTX 3080, 37, 2143, 10240, 54, 112.35
1, Tesla T4, 0, 3, 15360, 41, [N/A]
```

Create `agent/collector/testdata/intel_gpu_top.json`（注意：文件故意在第三个对象中间截断，且数组没有闭合，这就是进程被杀时的真实输出形态）:

```
[
{
	"period": {
		"duration": 29.724667,
		"unit": "ms"
	},
	"frequency": {
		"requested": 0.000000,
		"actual": 0.000000,
		"unit": "MHz"
	},
	"interrupts": {
		"count": 0.000000,
		"unit": "irq/s"
	},
	"rc6": {
		"value": 0.000000,
		"unit": "%"
	},
	"power": {
		"GPU": 0.000000,
		"Package": 0.000000,
		"unit": "W"
	},
	"engines": {
		"Render/3D/0": {
			"busy": 0.000000,
			"sema": 0.000000,
			"wait": 0.000000,
			"unit": "%"
		},
		"Video/0": {
			"busy": 0.000000,
			"sema": 0.000000,
			"wait": 0.000000,
			"unit": "%"
		}
	}
},
{
	"period": {
		"duration": 500.711452,
		"unit": "ms"
	},
	"frequency": {
		"requested": 349.503212,
		"actual": 349.503212,
		"unit": "MHz"
	},
	"interrupts": {
		"count": 212.497741,
		"unit": "irq/s"
	},
	"rc6": {
		"value": 71.204418,
		"unit": "%"
	},
	"power": {
		"GPU": 1.840000,
		"Package": 9.310000,
		"unit": "W"
	},
	"engines": {
		"Render/3D/0": {
			"busy": 18.520000,
			"sema": 0.000000,
			"wait": 0.000000,
			"unit": "%"
		},
		"Blitter/0": {
			"busy": 0.000000,
			"sema": 0.000000,
			"wait": 0.000000,
			"unit": "%"
		},
		"Video/0": {
			"busy": 27.400000,
			"sema": 0.000000,
			"wait": 0.000000,
			"unit": "%"
		},
		"VideoEnhance/0": {
			"busy": 0.000000,
			"sema": 0.000000,
			"wait": 0.000000,
			"unit": "%"
		}
	}
},
{
	"period": {
		"duration": 12.1
```

创建 AMD sysfs 夹具（`card0` 是 Intel 核显，应被忽略；`card1` 是 AMD 独显；`card1-DP-1` 是显示接口）：

```bash
d=agent/collector/testdata/sysfs/amdgpu/class/drm
mkdir -p $d/card0/device $d/card1/device/hwmon/hwmon4 $d/card1-DP-1
printf '0x8086\n'     > $d/card0/device/vendor
printf '0x1002\n'     > $d/card1/device/vendor
printf '23\n'         > $d/card1/device/gpu_busy_percent
printf '1073741824\n' > $d/card1/device/mem_info_vram_used
printf '8589934592\n' > $d/card1/device/mem_info_vram_total
printf 'amdgpu\n'     > $d/card1/device/hwmon/hwmon4/name
printf '62000\n'      > $d/card1/device/hwmon/hwmon4/temp1_input
printf '85000000\n'   > $d/card1/device/hwmon/hwmon4/power1_average
printf 'connected\n'  > $d/card1-DP-1/status
```

- [ ] **Step 2: 写失败的测试**

Create `agent/collector/gpu_test.go`:

```go
package collector

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/tsix2019/omniviewplus/agent/execx/execxtest"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

const (
	nvidiaCmd = "nvidia-smi --query-gpu=index,name,utilization.gpu,memory.used,memory.total,temperature.gpu,power.draw --format=csv,noheader,nounits"
	intelCmd  = "intel_gpu_top -J -s 500 -o -"
)

func newTestGPU(r *execxtest.Fake, sysRoot string) *gpuCollector {
	c := newGPU()
	c.preset = &DeepOptions{Runner: r, Clock: testClock(), SysRoot: filepath.Join("testdata", "sysfs", sysRoot), Inline: true}
	return c
}

func TestParseNvidiaCSV(t *testing.T) {
	out := parseNvidiaCSV([]byte(fixture(t, "nvidia-smi.csv")))
	if got := sampleValue(t, out, metrics.GPUUsage, "0:RTX 3080"); got != 37 {
		t.Errorf("usage = %v", got)
	}
	if got := sampleValue(t, out, metrics.GPUMemUsed, "0:RTX 3080"); got != 2143*1048576 {
		t.Errorf("mem_used = %v", got)
	}
	if got := sampleValue(t, out, metrics.GPUMemTotal, "0:RTX 3080"); got != 10240*1048576 {
		t.Errorf("mem_total = %v", got)
	}
	if got := sampleValue(t, out, metrics.GPUTemp, "0:RTX 3080"); got != 54 {
		t.Errorf("temp = %v", got)
	}
	if got := sampleValue(t, out, metrics.GPUPower, "0:RTX 3080"); !near(got, 112.35) {
		t.Errorf("power = %v", got)
	}
	if got := sampleValue(t, out, metrics.GPUUsage, "1:Tesla T4"); got != 0 {
		t.Errorf("idle GPU usage = %v, want 0 (must be reported)", got)
	}
	if hasSample(out, metrics.GPUPower, "1:Tesla T4") {
		t.Error("[N/A] power must not produce a sample")
	}
	if len(out) != 9 {
		t.Errorf("len = %d, want 9", len(out))
	}
}

func TestGPUCollectorNvidia(t *testing.T) {
	r := execxtest.New()
	r.Set(nvidiaCmd, fixture(t, "nvidia-smi.csv"), 0)
	c := newTestGPU(r, "empty")
	if u := c.Unsupported(); len(u) != 0 {
		t.Fatalf("Unsupported = %v", u)
	}
	out, err := c.Collect(context.Background(), 0, nil)
	if err != nil || len(out) != 9 {
		t.Fatalf("Collect = %d samples, %v", len(out), err)
	}
}

func TestGPUCollectorAMD(t *testing.T) {
	c := newTestGPU(execxtest.New(), "amdgpu")
	if u := c.Unsupported(); len(u) != 0 {
		t.Fatalf("Unsupported = %v", u)
	}
	out, _ := c.Collect(context.Background(), 0, nil)
	want := map[string]float64{
		metrics.GPUUsage: 23, metrics.GPUMemUsed: 1073741824, metrics.GPUMemTotal: 8589934592,
		metrics.GPUTemp: 62, metrics.GPUPower: 85,
	}
	for m, w := range want {
		if got := sampleValue(t, out, m, "1:Radeon"); !near(got, w) {
			t.Errorf("%s = %v, want %v", m, got, w)
		}
	}
	if len(out) != 5 {
		t.Errorf("len = %d, want 5 (Intel card0 and connector dirs must be ignored): %v", len(out), out)
	}
}

func TestGPUCollectorIntel(t *testing.T) {
	r := execxtest.New()
	r.Set(intelCmd, fixture(t, "intel_gpu_top.json"), -1)
	c := newTestGPU(r, "empty")
	want := []string{metrics.GPUMemUsed, metrics.GPUMemTotal, metrics.GPUTemp}
	if u := c.Unsupported(); !reflect.DeepEqual(u, want) {
		t.Fatalf("Unsupported = %v, want %v", u, want)
	}
	out, _ := c.Collect(context.Background(), 0, nil)
	if got := sampleValue(t, out, metrics.GPUUsage, "0:Intel"); !near(got, 27.4) {
		t.Errorf("usage = %v, want the busiest engine of the last complete sample (27.4)", got)
	}
	if got := sampleValue(t, out, metrics.GPUPower, "0:Intel"); !near(got, 1.84) {
		t.Errorf("power = %v", got)
	}
}

func TestParseIntelTopOldPowerFormat(t *testing.T) {
	out := parseIntelTop([]byte(`[{"power":{"value":3.5,"unit":"W"},"engines":{"Render/3D":{"busy":12.5}}}`))
	if got := sampleValue(t, out, metrics.GPUPower, "0:Intel"); !near(got, 3.5) {
		t.Errorf("power = %v", got)
	}
	if got := sampleValue(t, out, metrics.GPUUsage, "0:Intel"); !near(got, 12.5) {
		t.Errorf("usage = %v", got)
	}
	if out := parseIntelTop([]byte(`[{"engines":`)); out != nil {
		t.Errorf("incomplete output must yield nothing, got %v", out)
	}
}

func TestGPUCollectorNone(t *testing.T) {
	c := newTestGPU(execxtest.New(), "empty")
	if u := c.Unsupported(); !reflect.DeepEqual(u, gpuMetrics) {
		t.Fatalf("Unsupported = %v, want all", u)
	}
	out, err := c.Collect(context.Background(), 0, nil)
	if err != nil || len(out) != 0 {
		t.Fatalf("Collect = %v, %v", out, err)
	}
}

func TestGPUCollectorCommandDisappears(t *testing.T) {
	r := execxtest.New()
	r.Set(nvidiaCmd, fixture(t, "nvidia-smi.csv"), 0)
	c := newTestGPU(r, "empty")
	if out, _ := c.Collect(context.Background(), 0, nil); len(out) != 9 {
		t.Fatalf("first Collect = %d samples", len(out))
	}
	r.SetMissing("nvidia-smi")
	if out, _ := c.Collect(context.Background(), 0, nil); len(out) != 0 {
		t.Fatalf("stale samples returned after the command disappeared: %v", out)
	}
	if u := c.Unsupported(); !reflect.DeepEqual(u, gpuMetrics) {
		t.Fatalf("Unsupported = %v, want all after the command disappeared", u)
	}
}
```

- [ ] **Step 3: 运行，确认失败**

Run: `go test ./agent/collector/ -run 'GPU|Nvidia|IntelTop'`
Expected: FAIL，`undefined: newGPU`。

- [ ] **Step 4: 实现 `gpu.go`**

Create `agent/collector/gpu.go`:

```go
package collector

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/agent/execx"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

var nvidiaArgs = []string{
	"--query-gpu=index,name,utilization.gpu,memory.used,memory.total,temperature.gpu,power.draw",
	"--format=csv,noheader,nounits",
}

// intel_gpu_top never exits on its own; it is sampled for this long.
const intelSampleFor = 1500 * time.Millisecond

var intelArgs = []string{"-J", "-s", "500", "-o", "-"}

type gpuCollector struct {
	deepBase
	ref   refresher
	cache sampleCache

	detect sync.Once
	mu     sync.Mutex
	nvidia bool
	amd    bool
	intel  bool
}

func newGPU() *gpuCollector { return &gpuCollector{} }

func (c *gpuCollector) Name() string { return "gpu" }

func (c *gpuCollector) vendors() (nvidia, amd, intel bool) {
	c.detect.Do(func() {
		o := c.opts()
		c.mu.Lock()
		c.nvidia = o.Runner.Look("nvidia-smi")
		c.amd = len(amdCards(o.SysRoot)) > 0
		c.intel = o.Runner.Look("intel_gpu_top")
		c.mu.Unlock()
	})
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.nvidia, c.amd, c.intel
}

func (c *gpuCollector) Unsupported() []string {
	nvidia, amd, intel := c.vendors()
	switch {
	case nvidia || amd:
		return nil
	case intel:
		return []string{metrics.GPUMemUsed, metrics.GPUMemTotal, metrics.GPUTemp}
	default:
		return gpuMetrics
	}
}

func (c *gpuCollector) Collect(_ context.Context, _ time.Duration, out []Sample) ([]Sample, error) {
	nvidia, amd, intel := c.vendors()
	if !nvidia && !amd && !intel {
		return out, nil
	}
	o := c.opts()
	c.ref.kick(o.Clock, o.Inline, c.refresh)
	return c.cache.appendTo(out), nil
}

func (c *gpuCollector) refresh(ctx context.Context) {
	o := c.opts()
	nvidia, amd, intel := c.vendors()
	var out []Sample
	if nvidia {
		res, err := o.Runner.Run(ctx, "nvidia-smi", nvidiaArgs...)
		switch {
		case errors.Is(err, execx.ErrNotFound):
			c.mu.Lock()
			c.nvidia = false
			c.mu.Unlock()
		case err == nil && res.ExitCode == 0:
			out = append(out, parseNvidiaCSV(res.Stdout)...)
		}
	}
	if amd {
		out = append(out, readAMD(o.SysRoot)...)
	}
	if intel {
		res, err := o.Runner.Sample(ctx, intelSampleFor, "intel_gpu_top", intelArgs...)
		switch {
		case errors.Is(err, execx.ErrNotFound):
			c.mu.Lock()
			c.intel = false
			c.mu.Unlock()
		case err == nil:
			out = append(out, parseIntelTop(res.Stdout)...)
		}
	}
	c.cache.set(out, nil)
}

// shortGPUName drops vendor prefixes so the label stays compact.
func shortGPUName(name string) string {
	name = strings.TrimSpace(name)
	for _, p := range []string{"NVIDIA ", "GeForce "} {
		name = strings.TrimPrefix(name, p)
	}
	return name
}

// parseNvidiaCSV parses "index, name, util, mem.used, mem.total, temp, power"
// rows. Fields that are not numbers ("[N/A]") produce no sample.
func parseNvidiaCSV(b []byte) []Sample {
	var out []Sample
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Split(line, ",")
		if len(f) != 7 {
			continue
		}
		for i := range f {
			f[i] = strings.TrimSpace(f[i])
		}
		label := clipLabel(f[0] + ":" + shortGPUName(f[1]))
		add := func(metric, raw string, scale float64) {
			v, err := strconv.ParseFloat(raw, 64)
			if err != nil {
				return
			}
			out = append(out, Sample{Metric: metric, Label: label, Value: v * scale})
		}
		add(metrics.GPUUsage, f[2], 1)
		add(metrics.GPUMemUsed, f[3], 1048576)
		add(metrics.GPUMemTotal, f[4], 1048576)
		add(metrics.GPUTemp, f[5], 1)
		add(metrics.GPUPower, f[6], 1)
	}
	return out
}

var drmCardRe = regexp.MustCompile(`^card(\d+)$`)

// amdCards lists /sys/class/drm/cardN directories whose PCI vendor is AMD.
func amdCards(sysRoot string) []string {
	dirs, _ := filepath.Glob(filepath.Join(sysRoot, "class", "drm", "card*"))
	sort.Strings(dirs)
	var out []string
	for _, d := range dirs {
		if !drmCardRe.MatchString(filepath.Base(d)) {
			continue
		}
		if v, ok := readTrim(filepath.Join(d, "device", "vendor")); ok && strings.EqualFold(v, "0x1002") {
			out = append(out, d)
		}
	}
	return out
}

func readAMD(sysRoot string) []Sample {
	var out []Sample
	for _, d := range amdCards(sysRoot) {
		label := drmCardRe.FindStringSubmatch(filepath.Base(d))[1] + ":Radeon"
		dev := filepath.Join(d, "device")
		add := func(metric, path string, div float64) bool {
			v, ok := readNum(path)
			if ok {
				out = append(out, Sample{Metric: metric, Label: label, Value: v / div})
			}
			return ok
		}
		add(metrics.GPUUsage, filepath.Join(dev, "gpu_busy_percent"), 1)
		add(metrics.GPUMemUsed, filepath.Join(dev, "mem_info_vram_used"), 1)
		add(metrics.GPUMemTotal, filepath.Join(dev, "mem_info_vram_total"), 1)
		hw, _ := filepath.Glob(filepath.Join(dev, "hwmon", "hwmon*"))
		if len(hw) > 0 {
			sort.Strings(hw)
			add(metrics.GPUTemp, filepath.Join(hw[0], "temp1_input"), 1000)
			if !add(metrics.GPUPower, filepath.Join(hw[0], "power1_average"), 1e6) {
				add(metrics.GPUPower, filepath.Join(hw[0], "power1_input"), 1e6)
			}
		}
	}
	return out
}

// lastJSONObject returns the last complete top-level {...} object in a
// stream such as `[ {...}, {...}, {"trunc` produced by a killed process.
func lastJSONObject(b []byte) []byte {
	depth, start := 0, -1
	inStr, esc := false, false
	var last []byte
	for i, ch := range b {
		if inStr {
			switch {
			case esc:
				esc = false
			case ch == '\\':
				esc = true
			case ch == '"':
				inStr = false
			}
			continue
		}
		switch ch {
		case '"':
			inStr = true
		case '{':
			if depth == 0 {
				start = i
			}
			depth++
		case '}':
			if depth > 0 {
				depth--
				if depth == 0 && start >= 0 {
					last = b[start : i+1]
				}
			}
		}
	}
	return last
}

// parseIntelTop extracts usage (busiest engine) and power from the last
// complete sample of `intel_gpu_top -J` output.
func parseIntelTop(b []byte) []Sample {
	obj := lastJSONObject(b)
	if obj == nil {
		return nil
	}
	var v struct {
		Engines map[string]struct {
			Busy float64 `json:"busy"`
		} `json:"engines"`
		Power *struct {
			GPU   *float64 `json:"GPU"`
			Value *float64 `json:"value"`
		} `json:"power"`
	}
	if err := json.Unmarshal(obj, &v); err != nil || len(v.Engines) == 0 {
		return nil
	}
	busy := 0.0
	for _, e := range v.Engines {
		if e.Busy > busy {
			busy = e.Busy
		}
	}
	const label = "0:Intel"
	out := []Sample{{Metric: metrics.GPUUsage, Label: label, Value: busy}}
	if v.Power != nil {
		switch {
		case v.Power.GPU != nil:
			out = append(out, Sample{Metric: metrics.GPUPower, Label: label, Value: *v.Power.GPU})
		case v.Power.Value != nil:
			out = append(out, Sample{Metric: metrics.GPUPower, Label: label, Value: *v.Power.Value})
		}
	}
	return out
}
```

- [ ] **Step 5: 运行测试**

Run: `go test ./agent/collector/ -v -run 'GPU|Nvidia|IntelTop'`
Expected: `TestParseNvidiaCSV`、`TestGPUCollectorNvidia`、`TestGPUCollectorAMD`、`TestGPUCollectorIntel`、`TestParseIntelTopOldPowerFormat`、`TestGPUCollectorNone`、`TestGPUCollectorCommandDisappears` 全部 PASS。

- [ ] **Step 6: 提交**

```bash
git add agent/collector/gpu.go agent/collector/gpu_test.go agent/collector/testdata/nvidia-smi.csv agent/collector/testdata/intel_gpu_top.json agent/collector/testdata/sysfs/amdgpu
git commit -m "feat(agent): add gpu collector for nvidia, amd and intel"
```

---

### Task 7: `smart` 采集器

数据源（已核对，smartmontools 7.x 的 JSON 输出）：

- `smartctl --scan --json` → `{"devices": [{"name": "/dev/sda", "info_name": "/dev/sda", "type": "scsi", "protocol": "SCSI"}, …]}`。Linux 上 SATA 盘在扫描结果里的类型是 `scsi`，这是正常的。
- `smartctl -a --json <dev>` 的顶层字段：`device.protocol`（`ATA`、`NVMe`、`SCSI`）、`model_name`、`serial_number`（**不得使用**）、`user_capacity.bytes`、`rotation_rate`（固态盘为 0）、`smart_status.passed`、`temperature.current`、`power_on_time.hours`；SATA 另有 `ata_smart_attributes.table[]`（每项 `id`、`name`、`value`、`worst`、`thresh`、`raw.value`、`raw.string`）；NVMe 另有 `nvme_smart_health_information_log`（`critical_warning`、`available_spare`、`available_spare_threshold`、`percentage_used`、`data_units_read`、`data_units_written`、`power_cycles`、`power_on_hours`、`unsafe_shutdowns`、`media_errors`、`num_err_log_entries` 等，均为整数）。
- `smartctl` 的退出码是位掩码，**非零不代表失败**（例如第 2 位表示某条日志读取失败，但健康数据仍然完整）。判断「该盘是否支持 SMART」只看 JSON 里有没有 `smart_status`。

指标规则：`smart.health` = `smart_status.passed` 为真取 1、否则 0；`smart.temp` = `temperature.current`；`smart.power_on_hours` = `power_on_time.hours`；SATA：`smart.reallocated` = 属性 5 的 `raw.value`，`smart.pending` = 属性 197 的 `raw.value`，`smart.wear_pct` = 100 − 属性 231、233、177、202 中第一个存在者的归一化 `value`（这四个属性的归一化值都表示剩余寿命百分比；机械盘没有这些属性，不产生该样本）；NVMe：`smart.wear_pct` = `percentage_used`，`smart.media_errors` = `media_errors`。

**Files:**
- Create: `agent/collector/smart.go`
- Create: `agent/collector/smart_test.go`
- Create: `agent/collector/testdata/smart-scan.json`、`smart-sata.json`、`smart-nvme.json`、`smart-unsupported.json`

**Interfaces:**
- Consumes（Task 4，包 `collector`）：`deepBase`、`DeepOptions{Runner, Clock, Smartctl, Inline}`、`refresher{interval}` 与 `kick(clk, inline, fn)`、`sampleCache`（`set`、`appendTo`、`snapshot`、`kill`、`isDead`）、`clipLabel`、`smartMetrics`、`Snapshotter`；测试辅助 `sampleValue`、`hasSample`、`fixture`、`testClock`。Task 3：`execx.ErrNotFound`、`execxtest.New()`、`Set(cmdline, stdout, exitCode)`、`Count(prefix) int`。`metrics.Smart*` 常量。`capability.KindSmart = "smart"`。
- Produces（包 `collector`）：
  - `func newSmart() *smartCollector`，实现 `Collector`（`Name()` 为 `"smart"`）和 `Snapshotter`（`SnapshotKind()` 为 `"smart"`）；刷新间隔 30 分钟
  - 快照结构见本文件开头「快照 JSON 结构」的 `smart` 一节
  - 执行的命令行固定为 `<Smartctl> --scan --json` 和 `<Smartctl> -a --json <设备名>`

- [ ] **Step 1: 创建夹具**

Create `agent/collector/testdata/smart-scan.json`:

```json
{
  "json_format_version": [1, 0],
  "smartctl": {
    "version": [7, 4],
    "pre_release": false,
    "svn_revision": "5530",
    "platform_info": "x86_64-linux-6.8.0-45-generic",
    "build_info": "(local build)",
    "argv": ["smartctl", "--scan", "--json"],
    "exit_status": 0
  },
  "devices": [
    {"name": "/dev/sda", "info_name": "/dev/sda", "type": "scsi", "protocol": "SCSI"},
    {"name": "/dev/sdc", "info_name": "/dev/sdc", "type": "scsi", "protocol": "SCSI"},
    {"name": "/dev/nvme0", "info_name": "/dev/nvme0", "type": "nvme", "protocol": "NVMe"}
  ]
}
```

Create `agent/collector/testdata/smart-sata.json`（西数红盘，有 8 个重映射扇区和 2 个待映射扇区）:

```json
{
  "json_format_version": [1, 0],
  "smartctl": {
    "version": [7, 4],
    "pre_release": false,
    "svn_revision": "5530",
    "platform_info": "x86_64-linux-6.8.0-45-generic",
    "build_info": "(local build)",
    "argv": ["smartctl", "-a", "--json", "/dev/sda"],
    "drive_database_version": {"string": "7.3/5528"},
    "exit_status": 0
  },
  "local_time": {"time_t": 1790000000, "asctime": "Tue Sep 22 03:33:20 2026 UTC"},
  "device": {"name": "/dev/sda", "info_name": "/dev/sda [SAT]", "type": "sat", "protocol": "ATA"},
  "model_family": "Western Digital Red",
  "model_name": "WDC WD40EFRX-68N32N0",
  "serial_number": "WD-WCC7K0AB1234",
  "wwn": {"naa": 5, "oui": 5358, "id": 10987654321},
  "firmware_version": "82.00A82",
  "user_capacity": {"blocks": 7814037168, "bytes": 4000787030016},
  "logical_block_size": 512,
  "physical_block_size": 4096,
  "rotation_rate": 5400,
  "form_factor": {"ata_value": 2, "name": "3.5 inches"},
  "trim": {"supported": false},
  "in_smartctl_database": true,
  "ata_version": {"string": "ACS-3 T13/2161-D revision 5", "major_value": 2046, "minor_value": 109},
  "sata_version": {"string": "SATA 3.1", "value": 127},
  "interface_speed": {
    "max": {"sata_value": 14, "string": "6.0 Gb/s", "units_per_second": 60, "bits_per_unit": 100000000},
    "current": {"sata_value": 3, "string": "6.0 Gb/s", "units_per_second": 60, "bits_per_unit": 100000000}
  },
  "smart_support": {"available": true, "enabled": true},
  "smart_status": {"passed": true},
  "ata_smart_attributes": {
    "revision": 16,
    "table": [
      {"id": 1, "name": "Raw_Read_Error_Rate", "value": 200, "worst": 200, "thresh": 51, "when_failed": "", "flags": {"value": 47, "string": "POSR-K ", "prefailure": true, "updated_online": true, "performance": true, "error_rate": true, "event_count": false, "auto_keep": true}, "raw": {"value": 0, "string": "0"}},
      {"id": 3, "name": "Spin_Up_Time", "value": 178, "worst": 172, "thresh": 21, "when_failed": "", "flags": {"value": 39, "string": "POS--K ", "prefailure": true, "updated_online": true, "performance": true, "error_rate": false, "event_count": false, "auto_keep": true}, "raw": {"value": 6075, "string": "6075"}},
      {"id": 4, "name": "Start_Stop_Count", "value": 100, "worst": 100, "thresh": 0, "when_failed": "", "flags": {"value": 50, "string": "-O--CK ", "prefailure": false, "updated_online": true, "performance": false, "error_rate": false, "event_count": true, "auto_keep": true}, "raw": {"value": 61, "string": "61"}},
      {"id": 5, "name": "Reallocated_Sector_Ct", "value": 200, "worst": 200, "thresh": 140, "when_failed": "", "flags": {"value": 51, "string": "PO--CK ", "prefailure": true, "updated_online": true, "performance": false, "error_rate": false, "event_count": true, "auto_keep": true}, "raw": {"value": 8, "string": "8"}},
      {"id": 7, "name": "Seek_Error_Rate", "value": 200, "worst": 200, "thresh": 0, "when_failed": "", "flags": {"value": 46, "string": "-OSR-K ", "prefailure": false, "updated_online": true, "performance": true, "error_rate": true, "event_count": false, "auto_keep": true}, "raw": {"value": 0, "string": "0"}},
      {"id": 9, "name": "Power_On_Hours", "value": 64, "worst": 64, "thresh": 0, "when_failed": "", "flags": {"value": 50, "string": "-O--CK ", "prefailure": false, "updated_online": true, "performance": false, "error_rate": false, "event_count": true, "auto_keep": true}, "raw": {"value": 26280, "string": "26280"}},
      {"id": 12, "name": "Power_Cycle_Count", "value": 100, "worst": 100, "thresh": 0, "when_failed": "", "flags": {"value": 50, "string": "-O--CK ", "prefailure": false, "updated_online": true, "performance": false, "error_rate": false, "event_count": true, "auto_keep": true}, "raw": {"value": 58, "string": "58"}},
      {"id": 194, "name": "Temperature_Celsius", "value": 116, "worst": 104, "thresh": 0, "when_failed": "", "flags": {"value": 34, "string": "-O---K ", "prefailure": false, "updated_online": true, "performance": false, "error_rate": false, "event_count": false, "auto_keep": true}, "raw": {"value": 34, "string": "34"}},
      {"id": 197, "name": "Current_Pending_Sector", "value": 200, "worst": 200, "thresh": 0, "when_failed": "", "flags": {"value": 50, "string": "-O--CK ", "prefailure": false, "updated_online": true, "performance": false, "error_rate": false, "event_count": true, "auto_keep": true}, "raw": {"value": 2, "string": "2"}}
    ]
  },
  "power_on_time": {"hours": 26280},
  "power_cycle_count": 58,
  "temperature": {"current": 34}
}
```

Create `agent/collector/testdata/smart-nvme.json`（退出码 4：错误日志读取失败，但健康数据完整，这是 NVMe 上常见的情况）:

```json
{
  "json_format_version": [1, 0],
  "smartctl": {
    "version": [7, 4],
    "pre_release": false,
    "svn_revision": "5530",
    "platform_info": "x86_64-linux-6.8.0-45-generic",
    "build_info": "(local build)",
    "argv": ["smartctl", "-a", "--json", "/dev/nvme0"],
    "messages": [
      {"string": "Read Error Information Log failed: NVMe admin command:0x02/page:0x01 is not supported", "severity": "error"}
    ],
    "exit_status": 4
  },
  "local_time": {"time_t": 1790000000, "asctime": "Tue Sep 22 03:33:20 2026 UTC"},
  "device": {"name": "/dev/nvme0", "info_name": "/dev/nvme0", "type": "nvme", "protocol": "NVMe"},
  "model_name": "Samsung SSD 970 EVO Plus 1TB",
  "serial_number": "S4EWNX0M123456A",
  "firmware_version": "2B2QEXM7",
  "nvme_pci_vendor": {"id": 5197, "subsystem_id": 5197},
  "nvme_ieee_oui_identifier": 9528,
  "nvme_total_capacity": 1000204886016,
  "nvme_unallocated_capacity": 0,
  "nvme_controller_id": 4,
  "nvme_version": {"string": "1.3", "value": 66304},
  "nvme_number_of_namespaces": 1,
  "nvme_namespaces": [
    {"id": 1, "size": {"blocks": 1953525168, "bytes": 1000204886016}, "capacity": {"blocks": 1953525168, "bytes": 1000204886016}, "utilization": {"blocks": 612389040, "bytes": 313543188480}, "formatted_lba_size": 512}
  ],
  "user_capacity": {"blocks": 1953525168, "bytes": 1000204886016},
  "logical_block_size": 512,
  "smart_support": {"available": true, "enabled": true},
  "smart_status": {"passed": true, "nvme": {"value": 0}},
  "nvme_smart_health_information_log": {
    "critical_warning": 0,
    "temperature": 38,
    "available_spare": 100,
    "available_spare_threshold": 10,
    "percentage_used": 3,
    "data_units_read": 18542117,
    "data_units_written": 24108863,
    "host_reads": 211457603,
    "host_writes": 402115790,
    "controller_busy_time": 1422,
    "power_cycles": 212,
    "power_on_hours": 4342,
    "unsafe_shutdowns": 37,
    "media_errors": 0,
    "num_err_log_entries": 512,
    "warning_temp_time": 0,
    "critical_comp_time": 0,
    "temperature_sensors": [38, 47]
  },
  "temperature": {"current": 38},
  "power_cycle_count": 212,
  "power_on_time": {"hours": 4342}
}
```

Create `agent/collector/testdata/smart-unsupported.json`（不认识的 USB 桥，读不到 SMART）:

```json
{
  "json_format_version": [1, 0],
  "smartctl": {
    "version": [7, 4],
    "pre_release": false,
    "svn_revision": "5530",
    "platform_info": "x86_64-linux-6.8.0-45-generic",
    "build_info": "(local build)",
    "argv": ["smartctl", "-a", "--json", "/dev/sdc"],
    "messages": [
      {"string": "/dev/sdc: Unknown USB bridge [0x152d:0x0583 (0x214)]", "severity": "error"},
      {"string": "Please specify device type with the -d option.", "severity": "error"}
    ],
    "exit_status": 1
  },
  "local_time": {"time_t": 1790000000, "asctime": "Tue Sep 22 03:33:20 2026 UTC"}
}
```

- [ ] **Step 2: 写失败的测试**

Create `agent/collector/smart_test.go`:

```go
package collector

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/execx/execxtest"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

func TestParseSmartSATA(t *testing.T) {
	d, ss, err := parseSmart("/dev/sda", []byte(fixture(t, "smart-sata.json")))
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "sda" || d.Model != "WDC WD40EFRX-68N32N0" || d.Capacity != 4000787030016 ||
		d.Interface != "sata" || d.RPM != 5400 || !d.Supported || !d.Passed {
		t.Fatalf("disk = %+v", d)
	}
	if len(d.Attributes) != 9 {
		t.Fatalf("attributes = %d, want 9", len(d.Attributes))
	}
	want5 := smartAttr{ID: 5, Name: "Reallocated_Sector_Ct", Value: 200, Worst: 200, Thresh: 140, Raw: "8"}
	if d.Attributes[3] != want5 {
		t.Fatalf("attribute 5 = %+v", d.Attributes[3])
	}
	want := map[string]float64{
		metrics.SmartHealth: 1, metrics.SmartTemp: 34, metrics.SmartPowerOnHours: 26280,
		metrics.SmartReallocated: 8, metrics.SmartPending: 2,
	}
	for m, w := range want {
		if got := sampleValue(t, ss, m, "sda"); got != w {
			t.Errorf("%s = %v, want %v", m, got, w)
		}
	}
	if hasSample(ss, metrics.SmartWearPct, "sda") || hasSample(ss, metrics.SmartMediaErrors, "sda") {
		t.Error("a hard disk must not report wear or media errors")
	}
}

func TestParseSmartNVMe(t *testing.T) {
	d, ss, err := parseSmart("/dev/nvme0", []byte(fixture(t, "smart-nvme.json")))
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "nvme0" || d.Interface != "nvme" || d.RPM != 0 || d.Capacity != 1000204886016 || !d.Supported || !d.Passed {
		t.Fatalf("disk = %+v", d)
	}
	if len(d.Attributes) != 11 {
		t.Fatalf("attributes = %d, want 11", len(d.Attributes))
	}
	if a := d.Attributes[3]; a.Name != "percentage_used" || a.Raw != "3" || a.ID != 0 {
		t.Fatalf("attribute[3] = %+v", a)
	}
	want := map[string]float64{
		metrics.SmartHealth: 1, metrics.SmartTemp: 38, metrics.SmartPowerOnHours: 4342,
		metrics.SmartWearPct: 3, metrics.SmartMediaErrors: 0,
	}
	for m, w := range want {
		if got := sampleValue(t, ss, m, "nvme0"); got != w {
			t.Errorf("%s = %v, want %v", m, got, w)
		}
	}
	if hasSample(ss, metrics.SmartReallocated, "nvme0") || hasSample(ss, metrics.SmartPending, "nvme0") {
		t.Error("NVMe must not report ATA-only metrics")
	}
}

func TestParseSmartUnsupported(t *testing.T) {
	d, ss, err := parseSmart("/dev/sdc", []byte(fixture(t, "smart-unsupported.json")))
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "sdc" || d.Supported || d.Passed || len(ss) != 0 {
		t.Fatalf("disk = %+v samples = %v", d, ss)
	}
	if d.Attributes == nil {
		t.Fatal("attributes must be an empty slice, not nil (JSON [] instead of null)")
	}
}

func TestParseSmartFailing(t *testing.T) {
	_, ss, err := parseSmart("/dev/sdb", []byte(`{"device":{"protocol":"ATA"},"smart_status":{"passed":false}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := sampleValue(t, ss, metrics.SmartHealth, "sdb"); got != 0 {
		t.Fatalf("health = %v, want 0", got)
	}
}

func TestAtaWear(t *testing.T) {
	if _, ok := ataWear([]ataAttr{{ID: 5, Value: 100}}); ok {
		t.Error("no wear attribute must yield ok=false")
	}
	if w, ok := ataWear([]ataAttr{{ID: 177, Value: 94}}); !ok || w != 6 {
		t.Errorf("177 → %v %v, want 6", w, ok)
	}
	if w, ok := ataWear([]ataAttr{{ID: 177, Value: 94}, {ID: 231, Value: 97}}); !ok || w != 3 {
		t.Errorf("231 must win over 177: %v %v", w, ok)
	}
	if w, _ := ataWear([]ataAttr{{ID: 233, Value: 253}}); w != 0 {
		t.Errorf("out-of-range value must clamp to 0, got %v", w)
	}
}

func newTestSmart(r *execxtest.Fake, clk clock.Clock) *smartCollector {
	c := newSmart()
	c.preset = &DeepOptions{Runner: r, Clock: clk, Inline: true}
	return c
}

func smartFake(t *testing.T) *execxtest.Fake {
	r := execxtest.New()
	r.Set("smartctl --scan --json", fixture(t, "smart-scan.json"), 0)
	r.Set("smartctl -a --json /dev/sda", fixture(t, "smart-sata.json"), 0)
	r.Set("smartctl -a --json /dev/sdc", fixture(t, "smart-unsupported.json"), 1)
	r.Set("smartctl -a --json /dev/nvme0", fixture(t, "smart-nvme.json"), 4)
	return r
}

func TestSmartCollector(t *testing.T) {
	r, clk := smartFake(t), testClock()
	c := newTestSmart(r, clk)
	if u := c.Unsupported(); len(u) != 0 {
		t.Fatalf("Unsupported = %v", u)
	}
	if !c.SnapshotSupported() || c.SnapshotKind() != "smart" {
		t.Fatal("snapshot must be supported with kind smart")
	}
	out, err := c.Collect(context.Background(), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 10 {
		t.Fatalf("samples = %d, want 10 (5 SATA + 5 NVMe): %v", len(out), out)
	}
	if got := sampleValue(t, out, metrics.SmartReallocated, "sda"); got != 8 {
		t.Errorf("reallocated = %v", got)
	}

	snap := c.Snapshot()
	var v smartSnapshot
	if err := json.Unmarshal(snap, &v); err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, d := range v.Disks {
		names = append(names, d.Name)
	}
	if !reflect.DeepEqual(names, []string{"nvme0", "sda", "sdc"}) {
		t.Fatalf("disks = %v, want sorted by name", names)
	}
	for _, secret := range []string{"WD-WCC7K0AB1234", "S4EWNX0M123456A", "serial", "wwn"} {
		if strings.Contains(string(snap), secret) {
			t.Errorf("snapshot leaks %q", secret)
		}
	}

	// Within 30 minutes Collect replays the cache without running smartctl.
	clk.Advance(29 * time.Minute)
	out, _ = c.Collect(context.Background(), time.Second, nil)
	if len(out) != 10 || r.Count("smartctl -a") != 3 {
		t.Fatalf("cache not replayed: samples=%d smartctl runs=%d", len(out), r.Count("smartctl -a"))
	}
	clk.Advance(time.Minute)
	c.Collect(context.Background(), time.Second, nil)
	if r.Count("smartctl -a") != 6 {
		t.Fatalf("no refresh after 30 minutes: smartctl runs=%d", r.Count("smartctl -a"))
	}
}

func TestSmartCollectorMissingCommand(t *testing.T) {
	c := newTestSmart(execxtest.New(), testClock())
	if u := c.Unsupported(); !reflect.DeepEqual(u, smartMetrics) {
		t.Fatalf("Unsupported = %v, want all", u)
	}
	if c.SnapshotSupported() {
		t.Fatal("snapshot must be unsupported without smartctl")
	}
	out, err := c.Collect(context.Background(), 0, nil)
	if err != nil || len(out) != 0 || c.Snapshot() != nil {
		t.Fatalf("Collect = %v, %v", out, err)
	}
}

func TestSmartCollectorCommandDisappears(t *testing.T) {
	r, clk := smartFake(t), testClock()
	c := newTestSmart(r, clk)
	c.Collect(context.Background(), 0, nil)
	r.SetMissing("smartctl")
	clk.Advance(30 * time.Minute)
	out, _ := c.Collect(context.Background(), 0, nil)
	if len(out) != 0 || c.Snapshot() != nil {
		t.Fatalf("data survived the command disappearing: %v", out)
	}
	if u := c.Unsupported(); !reflect.DeepEqual(u, smartMetrics) {
		t.Fatalf("Unsupported = %v, want all", u)
	}
}
```

- [ ] **Step 3: 运行，确认失败**

Run: `go test ./agent/collector/ -run 'Smart|AtaWear'`
Expected: FAIL，`undefined: parseSmart`。

- [ ] **Step 4: 实现 `smart.go`**

Create `agent/collector/smart.go`:

```go
package collector

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/agent/execx"
	"github.com/tsix2019/omniviewplus/proto/capability"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

const (
	smartInterval = 30 * time.Minute
	smartMaxDisks = 64
)

// Snapshot structures (see the plan's "snapshot JSON" section).
type smartAttr struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Value  int    `json:"value"`
	Worst  int    `json:"worst"`
	Thresh int    `json:"thresh"`
	Raw    string `json:"raw"`
}

type smartDisk struct {
	Name       string      `json:"name"`
	Model      string      `json:"model"`
	Capacity   int64       `json:"capacity"`
	Interface  string      `json:"interface"`
	RPM        int         `json:"rpm"`
	Supported  bool        `json:"supported"`
	Passed     bool        `json:"passed"`
	Attributes []smartAttr `json:"attributes"`
}

type smartSnapshot struct {
	Disks []smartDisk `json:"disks"`
}

// Subset of `smartctl -a --json` that is read. serial_number and wwn are
// deliberately absent.
type ataAttr struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Value  int    `json:"value"`
	Worst  int    `json:"worst"`
	Thresh int    `json:"thresh"`
	Raw    struct {
		Value  int64  `json:"value"`
		String string `json:"string"`
	} `json:"raw"`
}

type nvmeHealth struct {
	CriticalWarning         float64 `json:"critical_warning"`
	AvailableSpare          float64 `json:"available_spare"`
	AvailableSpareThreshold float64 `json:"available_spare_threshold"`
	PercentageUsed          float64 `json:"percentage_used"`
	DataUnitsRead           float64 `json:"data_units_read"`
	DataUnitsWritten        float64 `json:"data_units_written"`
	PowerCycles             float64 `json:"power_cycles"`
	PowerOnHours            float64 `json:"power_on_hours"`
	UnsafeShutdowns         float64 `json:"unsafe_shutdowns"`
	MediaErrors             float64 `json:"media_errors"`
	NumErrLogEntries        float64 `json:"num_err_log_entries"`
}

type smartInfo struct {
	Device struct {
		Protocol string `json:"protocol"`
	} `json:"device"`
	ModelName    string `json:"model_name"`
	UserCapacity struct {
		Bytes int64 `json:"bytes"`
	} `json:"user_capacity"`
	RotationRate int `json:"rotation_rate"`
	SmartStatus  *struct {
		Passed bool `json:"passed"`
	} `json:"smart_status"`
	Temperature *struct {
		Current float64 `json:"current"`
	} `json:"temperature"`
	PowerOnTime *struct {
		Hours float64 `json:"hours"`
	} `json:"power_on_time"`
	ATA *struct {
		Table []ataAttr `json:"table"`
	} `json:"ata_smart_attributes"`
	NVMe *nvmeHealth `json:"nvme_smart_health_information_log"`
}

func smartInterface(protocol string) string {
	switch protocol {
	case "ATA":
		return "sata"
	case "NVMe":
		return "nvme"
	case "SCSI":
		return "scsi"
	default:
		return strings.ToLower(protocol)
	}
}

// ataWear derives "percent of life used" from the first present attribute
// whose normalized value means "percent of life left".
func ataWear(table []ataAttr) (float64, bool) {
	for _, id := range []int{231, 233, 177, 202} {
		for _, a := range table {
			if a.ID != id {
				continue
			}
			w := 100 - float64(a.Value)
			if w < 0 {
				w = 0
			}
			if w > 100 {
				w = 100
			}
			return w, true
		}
	}
	return 0, false
}

func nvmeAttrs(n *nvmeHealth) []smartAttr {
	num := func(v float64) string { return strconv.FormatFloat(v, 'f', 0, 64) }
	rows := []struct {
		name string
		v    float64
	}{
		{"critical_warning", n.CriticalWarning},
		{"available_spare", n.AvailableSpare},
		{"available_spare_threshold", n.AvailableSpareThreshold},
		{"percentage_used", n.PercentageUsed},
		{"data_units_read", n.DataUnitsRead},
		{"data_units_written", n.DataUnitsWritten},
		{"power_cycles", n.PowerCycles},
		{"power_on_hours", n.PowerOnHours},
		{"unsafe_shutdowns", n.UnsafeShutdowns},
		{"media_errors", n.MediaErrors},
		{"num_err_log_entries", n.NumErrLogEntries},
	}
	out := make([]smartAttr, 0, len(rows))
	for _, r := range rows {
		out = append(out, smartAttr{Name: r.name, Raw: num(r.v)})
	}
	return out
}

// parseSmart converts one `smartctl -a --json <dev>` document into a snapshot
// entry and samples. A device without smart_status is reported as unsupported.
func parseSmart(dev string, b []byte) (smartDisk, []Sample, error) {
	var in smartInfo
	if err := json.Unmarshal(b, &in); err != nil {
		return smartDisk{}, nil, err
	}
	label := clipLabel(strings.TrimPrefix(dev, "/dev/"))
	d := smartDisk{
		Name:       label,
		Model:      in.ModelName,
		Capacity:   in.UserCapacity.Bytes,
		Interface:  smartInterface(in.Device.Protocol),
		RPM:        in.RotationRate,
		Attributes: []smartAttr{},
	}
	if in.SmartStatus == nil {
		return d, nil, nil
	}
	d.Supported, d.Passed = true, in.SmartStatus.Passed

	var out []Sample
	add := func(metric string, v float64) {
		out = append(out, Sample{Metric: metric, Label: label, Value: v})
	}
	if d.Passed {
		add(metrics.SmartHealth, 1)
	} else {
		add(metrics.SmartHealth, 0)
	}
	if in.Temperature != nil {
		add(metrics.SmartTemp, in.Temperature.Current)
	}
	if in.PowerOnTime != nil {
		add(metrics.SmartPowerOnHours, in.PowerOnTime.Hours)
	}
	if in.ATA != nil {
		for _, a := range in.ATA.Table {
			d.Attributes = append(d.Attributes, smartAttr{
				ID: a.ID, Name: a.Name, Value: a.Value, Worst: a.Worst, Thresh: a.Thresh, Raw: a.Raw.String,
			})
			switch a.ID {
			case 5:
				add(metrics.SmartReallocated, float64(a.Raw.Value))
			case 197:
				add(metrics.SmartPending, float64(a.Raw.Value))
			}
		}
		if w, ok := ataWear(in.ATA.Table); ok {
			add(metrics.SmartWearPct, w)
		}
	}
	if in.NVMe != nil {
		add(metrics.SmartWearPct, in.NVMe.PercentageUsed)
		add(metrics.SmartMediaErrors, in.NVMe.MediaErrors)
		d.Attributes = append(d.Attributes, nvmeAttrs(in.NVMe)...)
	}
	return d, out, nil
}

type smartCollector struct {
	deepBase
	ref   refresher
	cache sampleCache

	detect  sync.Once
	present bool
}

func newSmart() *smartCollector {
	return &smartCollector{ref: refresher{interval: smartInterval}}
}

func (c *smartCollector) Name() string { return "smart" }

func (c *smartCollector) available() bool {
	c.detect.Do(func() {
		o := c.opts()
		c.present = o.Runner.Look(o.Smartctl)
	})
	return c.present && !c.cache.isDead()
}

func (c *smartCollector) Unsupported() []string {
	if !c.available() {
		return smartMetrics
	}
	return nil
}

func (c *smartCollector) Collect(_ context.Context, _ time.Duration, out []Sample) ([]Sample, error) {
	if !c.available() {
		return out, nil
	}
	o := c.opts()
	c.ref.kick(o.Clock, o.Inline, c.refresh)
	return c.cache.appendTo(out), nil
}

func (c *smartCollector) SnapshotKind() string    { return capability.KindSmart }
func (c *smartCollector) SnapshotSupported() bool { return c.available() }
func (c *smartCollector) Snapshot() []byte        { return c.cache.snapshot() }

func (c *smartCollector) refresh(ctx context.Context) {
	o := c.opts()
	res, err := o.Runner.Run(ctx, o.Smartctl, "--scan", "--json")
	if errors.Is(err, execx.ErrNotFound) {
		c.cache.kill()
		return
	}
	if err != nil {
		return // keep the previous data; try again next interval
	}
	var scan struct {
		Devices []struct {
			Name string `json:"name"`
		} `json:"devices"`
	}
	if json.Unmarshal(res.Stdout, &scan) != nil {
		return
	}
	disks := []smartDisk{}
	var samples []Sample
	for i, dev := range scan.Devices {
		if i == smartMaxDisks {
			break
		}
		// The name goes back to smartctl as an argument: never let it look like an option.
		if dev.Name == "" || strings.HasPrefix(dev.Name, "-") {
			continue
		}
		r, err := o.Runner.Run(ctx, o.Smartctl, "-a", "--json", dev.Name)
		if errors.Is(err, execx.ErrNotFound) {
			c.cache.kill()
			return
		}
		if err != nil {
			continue
		}
		disk, ss, err := parseSmart(dev.Name, r.Stdout)
		if err != nil {
			continue
		}
		disks = append(disks, disk)
		samples = append(samples, ss...)
	}
	sort.Slice(disks, func(i, j int) bool { return disks[i].Name < disks[j].Name })
	snap, err := json.Marshal(smartSnapshot{Disks: disks})
	if err != nil {
		return
	}
	c.cache.set(samples, snap)
}
```

- [ ] **Step 5: 运行测试**

Run: `go test ./agent/collector/ -v -run 'Smart|AtaWear'`
Expected: `TestParseSmartSATA`、`TestParseSmartNVMe`、`TestParseSmartUnsupported`、`TestParseSmartFailing`、`TestAtaWear`、`TestSmartCollector`、`TestSmartCollectorMissingCommand`、`TestSmartCollectorCommandDisappears` 全部 PASS。

- [ ] **Step 6: 提交**

```bash
git add agent/collector/smart.go agent/collector/smart_test.go agent/collector/testdata/smart-scan.json agent/collector/testdata/smart-sata.json agent/collector/testdata/smart-nvme.json agent/collector/testdata/smart-unsupported.json
git commit -m "feat(agent): add smart collector based on smartctl json output"
```

---

### Task 8: `pools` 采集器（ZFS、btrfs、mdraid）

数据源：

- ZFS：`zpool list -Hp -o name,size,allocated,health`（`-H` 无表头、制表符分隔，`-p` 输出精确字节数；显式指定列，避免不同版本默认列不同），每池一行；成员来自 `zpool status <池名>` 的 `config:` 段（`NAME STATE READ WRITE CKSUM` 表头之后、空行之前，第一行是池本身）。
- btrfs：从 `<ProcRoot>/mounts` 找出文件系统类型为 `btrfs` 的挂载点（同一设备只取第一个），对每个挂载点运行 `btrfs filesystem usage -b <挂载点>`，读取 `Device size:`、`Device missing:`、`Used:` 三行和各段下以 `/dev/` 开头的成员行。
- mdraid：读 `<ProcRoot>/mdstat`。阵列行形如 `md0 : active raid1 sdb1[1] sda1[0]`，成员后缀 `(F)` 表示故障、`(S)` 表示热备；下一行形如 `976630464 blocks super 1.2 [2/2] [UU]`，块大小 1KiB，`[n/m]` 中 m < n 表示降级。

**Files:**
- Create: `agent/collector/pools.go`
- Create: `agent/collector/pools_test.go`
- Create: `agent/collector/testdata/zpool-list.txt`、`zpool-status-tank.txt`、`zpool-status-backup.txt`、`btrfs-usage.txt`
- Create: `agent/collector/testdata/proc/pools/mdstat`、`agent/collector/testdata/proc/pools/mounts`、`agent/collector/testdata/proc/none/.gitkeep`

**Interfaces:**
- Consumes（Task 4，包 `collector`）：`deepBase`、`DeepOptions{Runner, Clock, ProcRoot, Inline}`、`refresher{interval}`、`sampleCache`、`clipLabel`、`poolsMetrics`、`Snapshotter`；测试辅助 `sampleValue`、`hasSample`、`fixture`、`testClock`。Task 3：`execx.Runner`、`execx.ErrNotFound`、`execxtest`。`metrics.PoolHealth`、`PoolUsed`、`PoolTotal`。`capability.KindPools = "pools"`。
- Produces（包 `collector`）：
  - `func newPools() *poolsCollector`，实现 `Collector`（`Name()` 为 `"pools"`）和 `Snapshotter`（kind 为 `"pools"`）；刷新间隔 5 分钟
  - 标签 `<type>:<name>`，如 `zfs:tank`、`btrfs:/mnt/data`、`md:md0`
  - `Unsupported()`：三种来源都没有时返回全部 3 个指标；只有 mdraid 时返回 `[pool.used]`；否则为空
  - 快照结构见本文件开头「快照 JSON 结构」的 `pools` 一节

- [ ] **Step 1: 创建夹具**

Create `agent/collector/testdata/zpool-list.txt`（列之间是制表符；解析按任意空白切分，所以粘贴成空格也能通过）:

```
tank	7965066559488	2954937499648	ONLINE
backup	3985729650688	1217724571648	DEGRADED
```

Create `agent/collector/testdata/zpool-status-tank.txt`:

```
  pool: tank
 state: ONLINE
  scan: scrub repaired 0B in 05:12:44 with 0 errors on Sun Nov  8 05:36:45 2026
config:

	NAME        STATE     READ WRITE CKSUM
	tank        ONLINE       0     0     0
	  raidz1-0  ONLINE       0     0     0
	    sda     ONLINE       0     0     0
	    sdb     ONLINE       0     0     0
	    sdc     ONLINE       0     0     0

errors: No known data errors
```

Create `agent/collector/testdata/zpool-status-backup.txt`:

```
  pool: backup
 state: DEGRADED
status: One or more devices could not be used because the label is missing or
	invalid.  Sufficient replicas exist for the pool to continue
	functioning in a degraded state.
action: Replace the device using 'zpool replace'.
   see: https://openzfs.github.io/openzfs-docs/msg/ZFS-8000-4J
  scan: scrub repaired 0B in 02:11:35 with 0 errors on Sun Nov  8 02:35:36 2026
config:

	NAME                      STATE     READ WRITE CKSUM
	backup                    DEGRADED     0     0     0
	  mirror-0                DEGRADED     0     0     0
	    sdd                   ONLINE       0     0     0
	    9112233445566778899   UNAVAIL      0     0     0  was /dev/sde1

errors: No known data errors
```

Create `agent/collector/testdata/btrfs-usage.txt`:

```
Overall:
    Device size:		     8001563222016
    Device allocated:		     3238132056064
    Device unallocated:		     4763431165952
    Device missing:		                 0
    Device slack:		                 0
    Used:			     3229403725824
    Free (estimated):		     2385544093696	(min: 2385544093696)
    Free (statfs, df):		     2385543045120
    Data ratio:			              2.00
    Metadata ratio:		              2.00
    Global reserve:		         536870912	(used: 0)
    Multiple profiles:		                no

Data,RAID1: Size:1614907703296, Used:1611479334912 (99.79%)
   /dev/sdf	1614907703296
   /dev/sdg	1614907703296

Metadata,RAID1: Size:4158324736, Used:3222339584 (77.49%)
   /dev/sdf	   4158324736
   /dev/sdg	   4158324736

System,RAID1: Size:33554432, Used:245760 (0.73%)
   /dev/sdf	     33554432
   /dev/sdg	     33554432

Unallocated:
   /dev/sdf	2381715582976
   /dev/sdg	2381715582976
```

Create `agent/collector/testdata/proc/pools/mdstat`:

```
Personalities : [raid1] [raid6] [raid5] [raid4]
md0 : active raid1 sdb1[1] sda1[0]
      976630464 blocks super 1.2 [2/2] [UU]
      bitmap: 0/8 pages [0KB], 65536KB chunk

md1 : active raid5 sdj1[3](F) sdi1[1] sdh1[0]
      1953260544 blocks super 1.2 level 5, 512k chunk, algorithm 2 [3/2] [UU_]

md127 : inactive sdk1[0](S)
      976630464 blocks super 1.2

unused devices: <none>
```

Create `agent/collector/testdata/proc/pools/mounts`:

```
/dev/nvme0n1p2 / ext4 rw,relatime 0 0
proc /proc proc rw,nosuid,nodev,noexec,relatime 0 0
/dev/sdf /mnt/data btrfs rw,relatime,space_cache=v2,subvolid=5,subvol=/ 0 0
/dev/sdf /mnt/data/snapshots btrfs rw,relatime,space_cache=v2,subvolid=256,subvol=/snapshots 0 0
```

再创建一个空的 proc 目录占位：

```bash
mkdir -p agent/collector/testdata/proc/none && : > agent/collector/testdata/proc/none/.gitkeep
```

- [ ] **Step 2: 写失败的测试**

Create `agent/collector/pools_test.go`:

```go
package collector

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/execx/execxtest"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

func TestParseZpoolList(t *testing.T) {
	ps := parseZpoolList([]byte(fixture(t, "zpool-list.txt")))
	if len(ps) != 2 {
		t.Fatalf("pools = %d", len(ps))
	}
	if p := ps[0]; p.Type != "zfs" || p.Name != "tank" || p.Health != "ok" || p.State != "ONLINE" ||
		p.Total != 7965066559488 || p.Used != 2954937499648 {
		t.Errorf("tank = %+v", p)
	}
	if p := ps[1]; p.Name != "backup" || p.Health != "degraded" || p.State != "DEGRADED" {
		t.Errorf("backup = %+v", p)
	}
}

func TestParseZpoolStatus(t *testing.T) {
	got := parseZpoolStatus([]byte(fixture(t, "zpool-status-backup.txt")))
	want := []poolMember{
		{Name: "mirror-0", State: "DEGRADED"},
		{Name: "sdd", State: "ONLINE"},
		{Name: "9112233445566778899", State: "UNAVAIL"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("members = %+v", got)
	}
	if got := parseZpoolStatus([]byte(fixture(t, "zpool-status-tank.txt"))); len(got) != 4 {
		t.Fatalf("tank members = %+v, want raidz1-0 + 3 disks", got)
	}
}

func TestParseBtrfsUsage(t *testing.T) {
	p, ok := parseBtrfsUsage("/mnt/data", []byte(fixture(t, "btrfs-usage.txt")))
	if !ok {
		t.Fatal("not parsed")
	}
	if p.Type != "btrfs" || p.Name != "/mnt/data" || p.Health != "ok" || p.State != "OK" ||
		p.Total != 8001563222016 || p.Used != 3229403725824 {
		t.Errorf("pool = %+v", p)
	}
	want := []poolMember{{Name: "sdf", State: "ONLINE"}, {Name: "sdg", State: "ONLINE"}}
	if !reflect.DeepEqual(p.Members, want) {
		t.Errorf("members = %+v", p.Members)
	}

	missing := "Overall:\n    Device size:\t100\n    Device missing:\t50\n    Used:\t10\n\nData,RAID1: Size:1, Used:1\n   /dev/sdf\t1\n"
	p, ok = parseBtrfsUsage("/x", []byte(missing))
	if !ok || p.Health != "degraded" || p.State != "MISSING DEVICE" ||
		!reflect.DeepEqual(p.Members, []poolMember{{Name: "sdf", State: "ONLINE"}, {Name: "missing", State: "MISSING"}}) {
		t.Errorf("degraded pool = %+v", p)
	}
	if _, ok := parseBtrfsUsage("/x", []byte("ERROR: not a btrfs filesystem")); ok {
		t.Error("garbage must not parse")
	}
}

func TestBtrfsMounts(t *testing.T) {
	got := btrfsMounts([]byte(fixture(t, "proc/pools/mounts") + "\n/dev/sdz /mnt/my\\040disk btrfs rw 0 0\n"))
	if !reflect.DeepEqual(got, []string{"/mnt/data", "/mnt/my disk"}) {
		t.Fatalf("mounts = %q", got)
	}
}

func TestParseMdstat(t *testing.T) {
	ps := parseMdstat([]byte(fixture(t, "proc/pools/mdstat")))
	if len(ps) != 3 {
		t.Fatalf("arrays = %d", len(ps))
	}
	if p := ps[0]; p.Type != "md" || p.Name != "md0" || p.Health != "ok" || p.State != "active" || p.Total != 976630464*1024 ||
		!reflect.DeepEqual(p.Members, []poolMember{{Name: "sdb1", State: "ONLINE"}, {Name: "sda1", State: "ONLINE"}}) {
		t.Errorf("md0 = %+v", p)
	}
	if p := ps[1]; p.Name != "md1" || p.Health != "degraded" || p.Members[0] != (poolMember{Name: "sdj1", State: "FAULTY"}) {
		t.Errorf("md1 = %+v", p)
	}
	if p := ps[2]; p.Name != "md127" || p.Health != "failed" || p.State != "inactive" ||
		p.Members[0] != (poolMember{Name: "sdk1", State: "SPARE"}) {
		t.Errorf("md127 = %+v", p)
	}
}

func poolsFake(t *testing.T) *execxtest.Fake {
	r := execxtest.New()
	r.Set("zpool list -Hp -o name,size,allocated,health", fixture(t, "zpool-list.txt"), 0)
	r.Set("zpool status tank", fixture(t, "zpool-status-tank.txt"), 0)
	r.Set("zpool status backup", fixture(t, "zpool-status-backup.txt"), 0)
	r.Set("btrfs filesystem usage -b /mnt/data", fixture(t, "btrfs-usage.txt"), 0)
	return r
}

func newTestPools(r *execxtest.Fake, proc string) *poolsCollector {
	c := newPools()
	c.preset = &DeepOptions{Runner: r, Clock: testClock(), ProcRoot: filepath.Join("testdata", "proc", proc), Inline: true}
	return c
}

func TestPoolsCollector(t *testing.T) {
	r := poolsFake(t)
	c := newTestPools(r, "pools")
	if u := c.Unsupported(); len(u) != 0 {
		t.Fatalf("Unsupported = %v", u)
	}
	out, err := c.Collect(context.Background(), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	health := map[string]float64{
		"zfs:tank": 0, "zfs:backup": 1, "btrfs:/mnt/data": 0, "md:md0": 0, "md:md1": 1, "md:md127": 2,
	}
	for label, want := range health {
		if got := sampleValue(t, out, metrics.PoolHealth, label); got != want {
			t.Errorf("health %s = %v, want %v", label, got, want)
		}
	}
	if got := sampleValue(t, out, metrics.PoolUsed, "zfs:tank"); got != 2954937499648 {
		t.Errorf("used = %v", got)
	}
	if got := sampleValue(t, out, metrics.PoolTotal, "btrfs:/mnt/data"); got != 8001563222016 {
		t.Errorf("total = %v", got)
	}
	if hasSample(out, metrics.PoolUsed, "md:md0") {
		t.Error("md arrays have no usage")
	}
	if got := sampleValue(t, out, metrics.PoolTotal, "md:md0"); got != 976630464*1024 {
		t.Errorf("md0 total = %v", got)
	}

	var snap poolsSnapshot
	if err := json.Unmarshal(c.Snapshot(), &snap); err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, p := range snap.Pools {
		order = append(order, p.Type+":"+p.Name)
	}
	want := []string{"btrfs:/mnt/data", "md:md0", "md:md1", "md:md127", "zfs:backup", "zfs:tank"}
	if !reflect.DeepEqual(order, want) {
		t.Fatalf("snapshot order = %v", order)
	}
	if len(snap.Pools[5].Members) != 4 {
		t.Errorf("tank members = %+v", snap.Pools[5].Members)
	}

	// A second Collect inside 5 minutes replays the cache.
	c.Collect(context.Background(), time.Second, nil)
	if n := r.Count("zpool list"); n != 1 {
		t.Fatalf("zpool list ran %d times, want 1", n)
	}
}

func TestPoolsCollectorMdOnly(t *testing.T) {
	c := newTestPools(execxtest.New(), "pools")
	if u := c.Unsupported(); !reflect.DeepEqual(u, []string{metrics.PoolUsed}) {
		t.Fatalf("Unsupported = %v, want [pool.used]", u)
	}
	out, _ := c.Collect(context.Background(), 0, nil)
	if len(out) != 6 {
		t.Fatalf("samples = %d, want 6 (health + total for three arrays): %v", len(out), out)
	}
}

func TestPoolsCollectorNothing(t *testing.T) {
	c := newTestPools(execxtest.New(), "none")
	if u := c.Unsupported(); !reflect.DeepEqual(u, poolsMetrics) {
		t.Fatalf("Unsupported = %v, want all", u)
	}
	if c.SnapshotSupported() {
		t.Fatal("snapshot must be unsupported")
	}
	out, _ := c.Collect(context.Background(), 0, nil)
	if len(out) != 0 || c.Snapshot() != nil {
		t.Fatalf("unexpected data: %v", out)
	}
}
```

- [ ] **Step 3: 运行，确认失败**

Run: `go test ./agent/collector/ -run 'Pools|Zpool|Btrfs|Mdstat'`
Expected: FAIL，`undefined: parseZpoolList`。

- [ ] **Step 4: 实现 `pools.go`**

Create `agent/collector/pools.go`:

```go
package collector

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/agent/execx"
	"github.com/tsix2019/omniviewplus/proto/capability"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

const poolsInterval = 5 * time.Minute

type poolMember struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

type poolInfo struct {
	Type    string       `json:"type"`   // zfs | btrfs | md
	Name    string       `json:"name"`
	Health  string       `json:"health"` // ok | degraded | failed
	State   string       `json:"state"`  // raw state text from the tool
	Used    int64        `json:"used"`
	Total   int64        `json:"total"`
	Members []poolMember `json:"members"`

	hasUsed bool
}

type poolsSnapshot struct {
	Pools []poolInfo `json:"pools"`
}

var poolHealthValue = map[string]float64{"ok": 0, "degraded": 1, "failed": 2}

func zfsHealth(state string) string {
	switch state {
	case "ONLINE":
		return "ok"
	case "DEGRADED":
		return "degraded"
	default: // FAULTED, UNAVAIL, SUSPENDED, REMOVED, OFFLINE
		return "failed"
	}
}

// parseZpoolList parses `zpool list -Hp -o name,size,allocated,health`.
func parseZpoolList(b []byte) []poolInfo {
	var out []poolInfo
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		size, err1 := strconv.ParseInt(f[1], 10, 64)
		alloc, err2 := strconv.ParseInt(f[2], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		out = append(out, poolInfo{
			Type: "zfs", Name: f[0], Health: zfsHealth(f[3]), State: f[3],
			Used: alloc, Total: size, Members: []poolMember{}, hasUsed: true,
		})
	}
	return out
}

// parseZpoolStatus returns the vdevs and disks listed in the config section
// of `zpool status <pool>`, without the pool's own row.
func parseZpoolStatus(b []byte) []poolMember {
	out := []poolMember{}
	inTable, first := false, true
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if !inTable {
			if len(f) >= 2 && f[0] == "NAME" && f[1] == "STATE" {
				inTable = true
			}
			continue
		}
		if len(f) == 0 {
			break
		}
		if len(f) < 2 {
			continue // section titles such as "spares" or "cache"
		}
		if first {
			first = false
			continue
		}
		out = append(out, poolMember{Name: f[0], State: f[1]})
	}
	return out
}

// btrfsMounts returns one mount point per btrfs device from /proc/mounts.
func btrfsMounts(b []byte) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 || f[2] != "btrfs" || seen[f[0]] {
			continue
		}
		mp := strings.ReplaceAll(f[1], `\040`, " ")
		if !strings.HasPrefix(mp, "/") {
			continue
		}
		seen[f[0]] = true
		out = append(out, mp)
	}
	return out
}

func firstInt(s string) int64 {
	f := strings.Fields(s)
	if len(f) == 0 {
		return 0
	}
	n, _ := strconv.ParseInt(f[0], 10, 64)
	return n
}

// parseBtrfsUsage parses `btrfs filesystem usage -b <mount>`.
func parseBtrfsUsage(mount string, b []byte) (poolInfo, bool) {
	p := poolInfo{Type: "btrfs", Name: mount, Health: "ok", State: "OK", Members: []poolMember{}, hasUsed: true}
	var missing int64
	gotSize := false
	seen := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		t := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(t, "Device size:"):
			p.Total = firstInt(strings.TrimPrefix(t, "Device size:"))
			gotSize = true
		case strings.HasPrefix(t, "Device missing:"):
			missing = firstInt(strings.TrimPrefix(t, "Device missing:"))
		case strings.HasPrefix(t, "Used:"):
			p.Used = firstInt(strings.TrimPrefix(t, "Used:"))
		case strings.HasPrefix(t, "/dev/"):
			name := strings.TrimPrefix(strings.Fields(t)[0], "/dev/")
			if !seen[name] {
				seen[name] = true
				p.Members = append(p.Members, poolMember{Name: name, State: "ONLINE"})
			}
		}
	}
	if !gotSize {
		return p, false
	}
	if missing > 0 {
		p.Health, p.State = "degraded", "MISSING DEVICE"
		p.Members = append(p.Members, poolMember{Name: "missing", State: "MISSING"})
	}
	return p, true
}

var mdCountRe = regexp.MustCompile(`\[(\d+)/(\d+)\]`)

// parseMdstat parses /proc/mdstat.
func parseMdstat(b []byte) []poolInfo {
	lines := strings.Split(string(b), "\n")
	var out []poolInfo
	for i, line := range lines {
		name, rest, ok := strings.Cut(line, " : ")
		if !ok || !strings.HasPrefix(name, "md") {
			continue
		}
		f := strings.Fields(rest)
		if len(f) == 0 {
			continue
		}
		p := poolInfo{Type: "md", Name: name, Health: "ok", State: f[0], Members: []poolMember{}}
		if f[0] != "active" {
			p.Health = "failed"
		}
		for _, tok := range f[1:] {
			dev, flags, ok := strings.Cut(tok, "[")
			if !ok {
				continue // personality ("raid1") or "(auto-read-only)"
			}
			state := "ONLINE"
			switch {
			case strings.Contains(flags, "(F)"):
				state = "FAULTY"
			case strings.Contains(flags, "(S)"):
				state = "SPARE"
			}
			p.Members = append(p.Members, poolMember{Name: dev, State: state})
		}
		if i+1 < len(lines) {
			next := lines[i+1]
			if nf := strings.Fields(next); len(nf) >= 2 && nf[1] == "blocks" {
				if n, err := strconv.ParseInt(nf[0], 10, 64); err == nil {
					p.Total = n * 1024
				}
			}
			if m := mdCountRe.FindStringSubmatch(next); m != nil && p.Health == "ok" {
				want, _ := strconv.Atoi(m[1])
				have, _ := strconv.Atoi(m[2])
				if have < want {
					p.Health = "degraded"
				}
			}
		}
		out = append(out, p)
	}
	return out
}

type poolsCollector struct {
	deepBase
	ref   refresher
	cache sampleCache

	detect sync.Once
	mu     sync.Mutex
	zfs    bool
	btrfs  bool
	md     bool
}

func newPools() *poolsCollector {
	return &poolsCollector{ref: refresher{interval: poolsInterval}}
}

func (c *poolsCollector) Name() string { return "pools" }

func (c *poolsCollector) mdstatPath() string { return filepath.Join(c.opts().ProcRoot, "mdstat") }

func (c *poolsCollector) sources() (zfs, btrfs, md bool) {
	c.detect.Do(func() {
		o := c.opts()
		_, err := os.Stat(c.mdstatPath())
		c.mu.Lock()
		c.zfs = o.Runner.Look("zpool")
		c.btrfs = o.Runner.Look("btrfs")
		c.md = err == nil
		c.mu.Unlock()
	})
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.zfs, c.btrfs, c.md
}

func (c *poolsCollector) Unsupported() []string {
	zfs, btrfs, md := c.sources()
	switch {
	case zfs || btrfs:
		return nil
	case md:
		return []string{metrics.PoolUsed}
	default:
		return poolsMetrics
	}
}

func (c *poolsCollector) Collect(_ context.Context, _ time.Duration, out []Sample) ([]Sample, error) {
	if !c.SnapshotSupported() {
		return out, nil
	}
	o := c.opts()
	c.ref.kick(o.Clock, o.Inline, c.refresh)
	return c.cache.appendTo(out), nil
}

func (c *poolsCollector) SnapshotKind() string { return capability.KindPools }
func (c *poolsCollector) SnapshotSupported() bool {
	zfs, btrfs, md := c.sources()
	return zfs || btrfs || md
}
func (c *poolsCollector) Snapshot() []byte { return c.cache.snapshot() }

func (c *poolsCollector) refresh(ctx context.Context) {
	o := c.opts()
	zfs, btrfs, md := c.sources()
	pools := []poolInfo{}
	if zfs {
		ps, err := readZFS(ctx, o.Runner)
		if errors.Is(err, execx.ErrNotFound) {
			c.mu.Lock()
			c.zfs = false
			c.mu.Unlock()
		}
		pools = append(pools, ps...)
	}
	if btrfs {
		ps, err := readBtrfs(ctx, o.Runner, o.ProcRoot)
		if errors.Is(err, execx.ErrNotFound) {
			c.mu.Lock()
			c.btrfs = false
			c.mu.Unlock()
		}
		pools = append(pools, ps...)
	}
	if md {
		if b, err := os.ReadFile(c.mdstatPath()); err == nil {
			pools = append(pools, parseMdstat(b)...)
		}
	}
	sort.Slice(pools, func(i, j int) bool {
		if pools[i].Type != pools[j].Type {
			return pools[i].Type < pools[j].Type
		}
		return pools[i].Name < pools[j].Name
	})
	var samples []Sample
	for _, p := range pools {
		label := clipLabel(p.Type + ":" + p.Name)
		samples = append(samples, Sample{Metric: metrics.PoolHealth, Label: label, Value: poolHealthValue[p.Health]})
		if p.hasUsed {
			samples = append(samples, Sample{Metric: metrics.PoolUsed, Label: label, Value: float64(p.Used)})
		}
		if p.Total > 0 {
			samples = append(samples, Sample{Metric: metrics.PoolTotal, Label: label, Value: float64(p.Total)})
		}
	}
	snap, err := json.Marshal(poolsSnapshot{Pools: pools})
	if err != nil {
		return
	}
	c.cache.set(samples, snap)
}

func readZFS(ctx context.Context, r execx.Runner) ([]poolInfo, error) {
	res, err := r.Run(ctx, "zpool", "list", "-Hp", "-o", "name,size,allocated,health")
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 {
		return nil, nil // e.g. the zfs module is not loaded
	}
	pools := parseZpoolList(res.Stdout)
	for i := range pools {
		if strings.HasPrefix(pools[i].Name, "-") {
			continue // never pass something that looks like an option
		}
		st, err := r.Run(ctx, "zpool", "status", pools[i].Name)
		if errors.Is(err, execx.ErrNotFound) {
			return nil, err
		}
		if err == nil && st.ExitCode == 0 {
			pools[i].Members = parseZpoolStatus(st.Stdout)
		}
	}
	return pools, nil
}

func readBtrfs(ctx context.Context, r execx.Runner, procRoot string) ([]poolInfo, error) {
	mounts, err := os.ReadFile(filepath.Join(procRoot, "mounts"))
	if err != nil {
		return nil, nil
	}
	var out []poolInfo
	for _, mp := range btrfsMounts(mounts) {
		res, err := r.Run(ctx, "btrfs", "filesystem", "usage", "-b", mp)
		if errors.Is(err, execx.ErrNotFound) {
			return nil, err
		}
		if err != nil || res.ExitCode != 0 {
			continue
		}
		if p, ok := parseBtrfsUsage(mp, res.Stdout); ok {
			out = append(out, p)
		}
	}
	return out, nil
}
```

- [ ] **Step 5: 运行测试**

Run: `go test ./agent/collector/ -v -run 'Pools|Zpool|Btrfs|Mdstat'`
Expected: `TestParseZpoolList`、`TestParseZpoolStatus`、`TestParseBtrfsUsage`、`TestBtrfsMounts`、`TestParseMdstat`、`TestPoolsCollector`、`TestPoolsCollectorMdOnly`、`TestPoolsCollectorNothing` 全部 PASS。

- [ ] **Step 6: 提交**

```bash
git add agent/collector/pools.go agent/collector/pools_test.go agent/collector/testdata/zpool-list.txt agent/collector/testdata/zpool-status-tank.txt agent/collector/testdata/zpool-status-backup.txt agent/collector/testdata/btrfs-usage.txt agent/collector/testdata/proc
git commit -m "feat(agent): add pools collector for zfs, btrfs and mdraid"
```

---

### Task 9: Docker Engine API 客户端（`agent/dockerapi`）

接口（已对照 Docker Engine API v1.47 的 OpenAPI 描述核对；路径不带版本前缀，由守护进程用自己的默认版本应答，Podman 的兼容接口相同）：

- `GET /_ping` → 200。
- `GET /containers/json?all=1` → 数组，每项 `Id`（字符串）、`Names`（字符串数组，带前导 `/`）、`Image`、`State`（如 `running`、`exited`）、`Status`（人读文本，不使用）、`Created`（**Unix 秒整数**）、`Ports`（每项 `IP`、`PrivatePort`、`PublicPort`、`Type`；未发布的端口没有 `IP` 和 `PublicPort`）。
- `GET /containers/{id}/json` → `RestartCount`（整数）、`State.Status`、`State.Health.Status`（`none`、`starting`、`healthy`、`unhealthy`；没有健康检查时 `Health` 不存在）、`Config.Tty`（布尔）。`{id}` 可以是 ID 或名称。
- `GET /containers/{id}/stats?stream=false&one-shot=true` → 立即返回一次统计（`one-shot` 必须与 `stream=false` 同用，此时 `precpu_stats` 为空，所以 CPU 使用率要由调用方用两次采样的差值计算）：`cpu_stats.cpu_usage.total_usage`（纳秒）、`memory_stats.usage`、`memory_stats.limit`、`memory_stats.stats`（cgroup v2 用 `inactive_file`，cgroup v1 用 `total_inactive_file`）、`networks.<网卡>.rx_bytes` / `tx_bytes`（host 网络模式的容器没有 `networks`）。
- `GET /containers/{id}/logs?stdout=1&stderr=1&tail=N&follow=0|1` → 非 TTY 容器的响应体是多路复用流：每帧一个 8 字节头 `{STREAM_TYPE, 0, 0, 0, SIZE1, SIZE2, SIZE3, SIZE4}`（`STREAM_TYPE`：0 stdin、1 stdout、2 stderr；后 4 字节是大端的负载长度），后跟负载。TTY 容器（`Config.Tty` 为真）的响应体是不带帧头的原始流。
- 出错时状态码非 200，响应体 `{"message": "…"}`；容器不存在是 404。

**Files:**
- Create: `agent/dockerapi/client.go`
- Create: `agent/dockerapi/demux.go`
- Create: `agent/dockerapi/demux_test.go`
- Create: `agent/dockerapi/client_test.go`
- Create: `agent/dockerapi/dockertest/fake.go`

**Interfaces:**
- Consumes: 无（只用标准库）。
- Produces（包 `dockerapi "github.com/tsix2019/omniviewplus/agent/dockerapi"`）：
  - `var ErrNotFound = errors.New("dockerapi: no such container")`
  - `func New(host string) (*Client, error)`：接受 `unix:///path`、`tcp://host:port`、`http://host:port`；其他形式返回错误
  - `func (c *Client) SocketPath() string`：Unix 套接字路径，TCP/HTTP 主机返回空串
  - `func (c *Client) Ping(ctx context.Context) error`
  - `type Port struct { IP string; PrivatePort int; PublicPort int; Type string }`
  - `type Summary struct { ID string; Names []string; Image string; State string; Created int64; Ports []Port }`（`ID` 对应 JSON 的 `Id`）
  - `func (c *Client) List(ctx context.Context) ([]Summary, error)`
  - `type Inspect struct { RestartCount int; State struct{ Status string; Health *struct{ Status string } }; Config struct{ Tty bool } }`
  - `func (c *Client) Inspect(ctx context.Context, idOrName string) (*Inspect, error)`
  - `type Stats struct{…}`，方法 `CPUTotal() uint64`（纳秒）、`MemUsed() uint64`（`usage` 减去非活跃文件缓存）、`MemLimit() uint64`、`NetTotals() (rx, tx uint64, ok bool)`（没有 `networks` 时 `ok` 为假）
  - `func (c *Client) Stats(ctx context.Context, id string) (*Stats, error)`
  - `func (c *Client) Logs(ctx context.Context, name string, tail uint32, follow bool) (io.ReadCloser, error)`：返回已解复用的纯日志字节流（stdout 与 stderr 按到达顺序合并）；取消 `ctx` 或 `Close` 即停止
- Produces（包 `dockertest "github.com/tsix2019/omniviewplus/agent/dockerapi/dockertest"`，供本任务、Task 10、Task 13 的测试使用）：
  - `type LogFrame struct { Stream byte; Data string }`
  - `type Container struct { ID, Name, Image, State, Health string; Created int64; Ports []dockerapi.Port; RestartCount int; TTY bool; CPUTotal uint64; MemUsage, MemInactiveFile, MemLimit uint64; NoNetwork bool; Rx, Tx uint64; Logs []LogFrame }`
  - `func New(containers ...*Container) *Fake`、`func (f *Fake) Close()`
  - `func (f *Fake) Host() string`（形如 `tcp://127.0.0.1:41234`）、`func (f *Fake) Handler() http.Handler`
  - `func (f *Fake) Add(c *Container)`、`func (f *Fake) Update(name string, fn func(c *Container))`
  - `func (f *Fake) Push(name string, fr LogFrame)`：向该容器所有进行中的 follow 日志请求推送一帧
  - `func (f *Fake) Requests(prefix string) int`：收到的请求中路径以 `prefix` 开头的个数
  - `FollowStarted`、`FollowEnded`（`chan string`，容量 16）：follow 日志请求开始、结束时各写入一次容器名

- [ ] **Step 1: 写解复用的失败测试**

Create `agent/dockerapi/demux_test.go`:

```go
package dockerapi

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"testing"
)

func frame(stream byte, data string) []byte {
	hdr := [8]byte{stream}
	binary.BigEndian.PutUint32(hdr[4:], uint32(len(data)))
	return append(hdr[:], data...)
}

func TestDemuxMergesStreams(t *testing.T) {
	var in bytes.Buffer
	in.Write(frame(1, "hello\n"))
	in.Write(frame(2, "oops\n"))
	in.Write(frame(1, "")) // zero-length frames are legal
	in.Write(frame(1, "world\n"))
	d := &demuxReader{br: bufio.NewReader(&in)}
	got, err := io.ReadAll(d)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "hello\noops\nworld\n" {
		t.Fatalf("got %q", got)
	}
}

func TestDemuxSmallReadsAndLargeFrames(t *testing.T) {
	big := bytes.Repeat([]byte("x"), 100000)
	var in bytes.Buffer
	in.Write(frame(1, string(big)))
	in.Write(frame(2, "tail"))
	d := &demuxReader{br: bufio.NewReaderSize(&in, 16)}
	var out bytes.Buffer
	buf := make([]byte, 7)
	for {
		n, err := d.Read(buf)
		out.Write(buf[:n])
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if out.Len() != 100004 || !bytes.HasSuffix(out.Bytes(), []byte("xtail")) {
		t.Fatalf("len=%d suffix=%q", out.Len(), out.Bytes()[out.Len()-5:])
	}
}

func TestDemuxTruncatedHeaderIsEOF(t *testing.T) {
	in := bytes.NewBuffer(append(frame(1, "ok"), 1, 0, 0)) // stream cut inside a header
	d := &demuxReader{br: bufio.NewReader(in)}
	got, err := io.ReadAll(d)
	if err != nil || string(got) != "ok" {
		t.Fatalf("got %q, %v", got, err)
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./agent/dockerapi/`
Expected: FAIL，`undefined: demuxReader`。

- [ ] **Step 3: 实现 `demux.go`**

Create `agent/dockerapi/demux.go`:

```go
package dockerapi

import (
	"bufio"
	"encoding/binary"
	"io"
)

// demuxReader strips Docker's 8-byte multiplexing headers
// ({STREAM_TYPE, 0, 0, 0, SIZE1..SIZE4}, size big-endian) and yields the
// payload of stdout and stderr frames in arrival order.
type demuxReader struct {
	br     *bufio.Reader
	remain uint32 // payload bytes left in the current frame
}

func (d *demuxReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for d.remain == 0 {
		var hdr [8]byte
		if _, err := io.ReadFull(d.br, hdr[:]); err != nil {
			if err == io.ErrUnexpectedEOF {
				err = io.EOF
			}
			return 0, err
		}
		d.remain = binary.BigEndian.Uint32(hdr[4:])
	}
	if uint32(len(p)) > d.remain {
		p = p[:d.remain]
	}
	n, err := d.br.Read(p)
	d.remain -= uint32(n)
	return n, err
}

// demuxBody couples the demultiplexer with the response body's Close.
type demuxBody struct {
	demuxReader
	body io.Closer
}

func (b *demuxBody) Close() error { return b.body.Close() }
```

- [ ] **Step 4: 运行解复用测试**

Run: `go test ./agent/dockerapi/ -v -run TestDemux`
Expected: 三个测试全部 PASS。

- [ ] **Step 5: 实现假 Docker Engine API**

Create `agent/dockerapi/dockertest/fake.go`:

```go
// Package dockertest is an in-memory fake of the parts of the Docker Engine
// API used by the agent. It is only imported from tests.
package dockertest

import (
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"

	"github.com/tsix2019/omniviewplus/agent/dockerapi"
)

// LogFrame is one multiplexed log frame (Stream: 1 stdout, 2 stderr).
type LogFrame struct {
	Stream byte
	Data   string
}

// Container describes one fake container.
type Container struct {
	ID, Name, Image, State string
	Health                 string // "" means no health check
	Created                int64  // Unix seconds
	Ports                  []dockerapi.Port
	RestartCount           int
	TTY                    bool

	CPUTotal                            uint64 // nanoseconds
	MemUsage, MemInactiveFile, MemLimit uint64
	NoNetwork                           bool // host networking: stats carry no "networks"
	Rx, Tx                              uint64

	Logs []LogFrame
}

// Fake serves the fake API over HTTP.
type Fake struct {
	FollowStarted chan string
	FollowEnded   chan string

	mu         sync.Mutex
	containers []*Container
	requests   []string
	live       map[string][]chan LogFrame
	srv        *httptest.Server
}

// New starts a fake daemon holding the given containers.
func New(containers ...*Container) *Fake {
	f := &Fake{
		FollowStarted: make(chan string, 16),
		FollowEnded:   make(chan string, 16),
		containers:    containers,
		live:          map[string][]chan LogFrame{},
	}
	f.srv = httptest.NewServer(f.Handler())
	return f
}

func (f *Fake) Close() { f.srv.Close() }

// Host returns the address in OVP_DOCKER_HOST form.
func (f *Fake) Host() string { return "tcp://" + f.srv.Listener.Addr().String() }

func (f *Fake) Add(c *Container) {
	f.mu.Lock()
	f.containers = append(f.containers, c)
	f.mu.Unlock()
}

// Update mutates one container under the fake's lock.
func (f *Fake) Update(name string, fn func(c *Container)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c := f.find(name); c != nil {
		fn(c)
	}
}

// Push delivers a frame to every in-flight follow request of the container.
func (f *Fake) Push(name string, fr LogFrame) {
	f.mu.Lock()
	chans := append([]chan LogFrame(nil), f.live[name]...)
	f.mu.Unlock()
	for _, ch := range chans {
		ch <- fr
	}
}

// Requests counts received requests whose path starts with prefix.
func (f *Fake) Requests(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.requests {
		if strings.HasPrefix(r, prefix) {
			n++
		}
	}
	return n
}

// find must be called with f.mu held.
func (f *Fake) find(idOrName string) *Container {
	for _, c := range f.containers {
		if c.ID == idOrName || c.Name == idOrName {
			return c
		}
	}
	return nil
}

func (f *Fake) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /_ping", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("OK")) })
	mux.HandleFunc("GET /containers/json", f.list)
	mux.HandleFunc("GET /containers/{id}/json", f.inspect)
	mux.HandleFunc("GET /containers/{id}/stats", f.stats)
	mux.HandleFunc("GET /containers/{id}/logs", f.logs)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.requests = append(f.requests, r.URL.Path)
		f.mu.Unlock()
		mux.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func notFound(w http.ResponseWriter, id string) {
	writeJSON(w, http.StatusNotFound, map[string]string{"message": "No such container: " + id})
}

func truthy(v string) bool { return v == "1" || v == "true" }

func (f *Fake) list(w http.ResponseWriter, r *http.Request) {
	all := truthy(r.URL.Query().Get("all"))
	f.mu.Lock()
	out := []map[string]any{}
	for _, c := range f.containers {
		if !all && c.State != "running" {
			continue
		}
		ports := []map[string]any{}
		for _, p := range c.Ports {
			m := map[string]any{"PrivatePort": p.PrivatePort, "Type": p.Type}
			if p.PublicPort != 0 {
				m["IP"], m["PublicPort"] = p.IP, p.PublicPort
			}
			ports = append(ports, m)
		}
		out = append(out, map[string]any{
			"Id": c.ID, "Names": []string{"/" + c.Name}, "Image": c.Image, "ImageID": "sha256:0000",
			"Command": "/entrypoint.sh", "Created": c.Created, "State": c.State, "Status": "Up 2 hours",
			"Ports": ports, "Labels": map[string]string{},
		})
	}
	f.mu.Unlock()
	writeJSON(w, http.StatusOK, out)
}

func (f *Fake) inspect(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	f.mu.Lock()
	c := f.find(id)
	if c == nil {
		f.mu.Unlock()
		notFound(w, id)
		return
	}
	state := map[string]any{"Status": c.State, "Running": c.State == "running", "ExitCode": 0}
	if c.Health != "" {
		state["Health"] = map[string]any{"Status": c.Health, "FailingStreak": 0}
	}
	out := map[string]any{
		"Id": c.ID, "Name": "/" + c.Name, "Created": "2026-09-10T12:26:40.000000000Z",
		"RestartCount": c.RestartCount, "State": state,
		"Config": map[string]any{"Tty": c.TTY, "Image": c.Image},
	}
	f.mu.Unlock()
	writeJSON(w, http.StatusOK, out)
}

func (f *Fake) stats(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("stream") != "false" || q.Get("one-shot") != "true" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "fake requires stream=false&one-shot=true"})
		return
	}
	id := r.PathValue("id")
	f.mu.Lock()
	c := f.find(id)
	if c == nil {
		f.mu.Unlock()
		notFound(w, id)
		return
	}
	out := map[string]any{
		"read":         "2026-09-22T03:33:20.000000000Z",
		"cpu_stats":    map[string]any{"cpu_usage": map[string]any{"total_usage": c.CPUTotal}, "system_cpu_usage": 739306590000000, "online_cpus": 4},
		"precpu_stats": map[string]any{"cpu_usage": map[string]any{"total_usage": 0}},
		"memory_stats": map[string]any{"usage": c.MemUsage, "limit": c.MemLimit, "stats": map[string]any{"inactive_file": c.MemInactiveFile, "active_file": 4096}},
	}
	if !c.NoNetwork {
		out["networks"] = map[string]any{"eth0": map[string]any{"rx_bytes": c.Rx, "tx_bytes": c.Tx, "rx_packets": 10, "tx_packets": 10}}
	}
	f.mu.Unlock()
	writeJSON(w, http.StatusOK, out)
}

func (f *Fake) logs(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	q := r.URL.Query()
	f.mu.Lock()
	c := f.find(id)
	if c == nil {
		f.mu.Unlock()
		notFound(w, id)
		return
	}
	name, tty := c.Name, c.TTY
	frames := append([]LogFrame(nil), c.Logs...)
	var ch chan LogFrame
	follow := truthy(q.Get("follow"))
	if follow {
		ch = make(chan LogFrame, 64)
		f.live[name] = append(f.live[name], ch)
	}
	f.mu.Unlock()

	if n, err := strconv.Atoi(q.Get("tail")); err == nil && n < len(frames) {
		frames = frames[len(frames)-n:]
	}
	if tty {
		w.Header().Set("Content-Type", "application/vnd.docker.raw-stream")
	} else {
		w.Header().Set("Content-Type", "application/vnd.docker.multiplexed-stream")
	}
	w.WriteHeader(http.StatusOK)
	write := func(fr LogFrame) {
		if !tty {
			hdr := [8]byte{fr.Stream}
			binary.BigEndian.PutUint32(hdr[4:], uint32(len(fr.Data)))
			w.Write(hdr[:])
		}
		w.Write([]byte(fr.Data))
	}
	for _, fr := range frames {
		write(fr)
	}
	http.NewResponseController(w).Flush()
	if !follow {
		return
	}
	f.FollowStarted <- name
	for {
		select {
		case fr := <-ch:
			write(fr)
			http.NewResponseController(w).Flush()
		case <-r.Context().Done():
			f.FollowEnded <- name
			return
		}
	}
}
```

- [ ] **Step 6: 写客户端的失败测试**

Create `agent/dockerapi/client_test.go`:

```go
package dockerapi_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/dockerapi"
	"github.com/tsix2019/omniviewplus/agent/dockerapi/dockertest"
)

func web() *dockertest.Container {
	return &dockertest.Container{
		ID: "8dfafdbc3a40aabbccddeeff00112233445566778899aabbccddeeff0011223344", Name: "web", Image: "nginx:1.27",
		State: "running", Health: "healthy", Created: 1789000000, RestartCount: 2,
		Ports:    []dockerapi.Port{{IP: "0.0.0.0", PrivatePort: 80, PublicPort: 8080, Type: "tcp"}, {PrivatePort: 443, Type: "tcp"}},
		CPUTotal: 100_000_000_000, MemUsage: 52428800, MemInactiveFile: 10485760, MemLimit: 2147483648,
		Rx: 5000, Tx: 7000,
		Logs: []dockertest.LogFrame{{Stream: 1, Data: "hello\n"}, {Stream: 2, Data: "oops\n"}, {Stream: 1, Data: "world\n"}},
	}
}

func client(t *testing.T, f *dockertest.Fake) *dockerapi.Client {
	t.Helper()
	c, err := dockerapi.New(f.Host())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestListInspectStats(t *testing.T) {
	f := dockertest.New(web(), &dockertest.Container{ID: "1111", Name: "db", Image: "postgres:17", State: "exited", NoNetwork: true})
	defer f.Close()
	c, ctx := client(t, f), context.Background()

	if err := c.Ping(ctx); err != nil {
		t.Fatalf("Ping: %v", err)
	}
	list, err := c.List(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("List = %v, %v (stopped containers must be included)", list, err)
	}
	s := list[0]
	if s.ID != web().ID || s.Names[0] != "/web" || s.Image != "nginx:1.27" || s.State != "running" || s.Created != 1789000000 {
		t.Fatalf("summary = %+v", s)
	}
	if len(s.Ports) != 2 || s.Ports[0] != (dockerapi.Port{IP: "0.0.0.0", PrivatePort: 80, PublicPort: 8080, Type: "tcp"}) ||
		s.Ports[1] != (dockerapi.Port{PrivatePort: 443, Type: "tcp"}) {
		t.Fatalf("ports = %+v", s.Ports)
	}

	ins, err := c.Inspect(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	if ins.RestartCount != 2 || ins.State.Status != "running" || ins.State.Health == nil || ins.State.Health.Status != "healthy" || ins.Config.Tty {
		t.Fatalf("inspect = %+v", ins)
	}
	if ins, _ := c.Inspect(ctx, "db"); ins == nil || ins.State.Health != nil {
		t.Fatalf("a container without health check must have nil Health: %+v", ins)
	}

	st, err := c.Stats(ctx, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if st.CPUTotal() != 100_000_000_000 || st.MemUsed() != 52428800-10485760 || st.MemLimit() != 2147483648 {
		t.Fatalf("stats cpu=%d mem=%d limit=%d", st.CPUTotal(), st.MemUsed(), st.MemLimit())
	}
	if rx, tx, ok := st.NetTotals(); !ok || rx != 5000 || tx != 7000 {
		t.Fatalf("net = %d %d %v", rx, tx, ok)
	}
	st, _ = c.Stats(ctx, "db")
	if _, _, ok := st.NetTotals(); ok {
		t.Fatal("host-network container must report ok=false")
	}
}

func TestNotFound(t *testing.T) {
	f := dockertest.New()
	defer f.Close()
	c := client(t, f)
	if _, err := c.Inspect(context.Background(), "nope"); !errors.Is(err, dockerapi.ErrNotFound) {
		t.Fatalf("Inspect err = %v", err)
	}
	if _, err := c.Logs(context.Background(), "nope", 10, false); !errors.Is(err, dockerapi.ErrNotFound) {
		t.Fatalf("Logs err = %v", err)
	}
}

func TestLogsDemuxAndTail(t *testing.T) {
	f := dockertest.New(web())
	defer f.Close()
	c := client(t, f)
	rc, err := c.Logs(context.Background(), "web", 100, false)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(rc)
	rc.Close()
	if string(got) != "hello\noops\nworld\n" {
		t.Fatalf("logs = %q", got)
	}
	rc, _ = c.Logs(context.Background(), "web", 1, false)
	got, _ = io.ReadAll(rc)
	rc.Close()
	if string(got) != "world\n" {
		t.Fatalf("tail=1 logs = %q", got)
	}
}

func TestLogsTTYIsRaw(t *testing.T) {
	tty := web()
	tty.TTY = true
	f := dockertest.New(tty)
	defer f.Close()
	rc, err := client(t, f).Logs(context.Background(), "web", 100, false)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(rc)
	rc.Close()
	if string(got) != "hello\noops\nworld\n" {
		t.Fatalf("logs = %q", got)
	}
}

func waitName(t *testing.T, ch <-chan string) string {
	t.Helper()
	select {
	case s := <-ch:
		return s
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the fake daemon")
		return ""
	}
}

func TestLogsFollowStopsOnCancel(t *testing.T) {
	f := dockertest.New(web())
	defer f.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rc, err := client(t, f).Logs(ctx, "web", 1, true)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	buf := make([]byte, 64)
	if _, err := io.ReadFull(rc, buf[:6]); err != nil || string(buf[:6]) != "world\n" {
		t.Fatalf("first read = %q, %v", buf[:6], err)
	}
	waitName(t, f.FollowStarted)
	f.Push("web", dockertest.LogFrame{Stream: 2, Data: "live\n"})
	if _, err := io.ReadFull(rc, buf[:5]); err != nil || string(buf[:5]) != "live\n" {
		t.Fatalf("live read = %q, %v", buf[:5], err)
	}
	cancel()
	if got := waitName(t, f.FollowEnded); got != "web" {
		t.Fatalf("follow ended for %q", got)
	}
	if _, err := rc.Read(buf); err == nil {
		t.Fatal("Read must fail after cancellation")
	}
}

func TestUnixSocket(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix sockets are exercised on unix-like systems only")
	}
	dir, err := os.MkdirTemp("", "ovp")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "docker.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	f := dockertest.New(web())
	defer f.Close()
	srv := &http.Server{Handler: f.Handler()}
	go srv.Serve(l)
	defer srv.Close()

	c, err := dockerapi.New("unix://" + sock)
	if err != nil {
		t.Fatal(err)
	}
	if c.SocketPath() != sock {
		t.Fatalf("SocketPath = %q", c.SocketPath())
	}
	if list, err := c.List(context.Background()); err != nil || len(list) != 1 {
		t.Fatalf("List over unix socket = %v, %v", list, err)
	}
}

func TestNewRejectsUnknownScheme(t *testing.T) {
	for _, h := range []string{"", "ssh://host", "unix://", "/var/run/docker.sock"} {
		if _, err := dockerapi.New(h); err == nil {
			t.Errorf("New(%q) accepted", h)
		}
	}
	if c, err := dockerapi.New("tcp://127.0.0.1:2375"); err != nil || c.SocketPath() != "" {
		t.Errorf("tcp host: %v", err)
	}
}
```

- [ ] **Step 7: 运行，确认失败**

Run: `go test ./agent/dockerapi/`
Expected: FAIL，`undefined: dockerapi.New`（`dockertest` 包也因此编译失败）。

- [ ] **Step 8: 实现 `client.go`**

Create `agent/dockerapi/client.go`:

```go
// Package dockerapi is a minimal Docker Engine API client built on net/http.
// It talks to the daemon over a Unix socket (or TCP) and implements only the
// read-only calls the agent needs. Podman's compatibility API works too.
package dockerapi

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ErrNotFound is returned when the daemon answers 404.
var ErrNotFound = errors.New("dockerapi: no such container")

// callTimeout bounds one non-streaming API call.
const callTimeout = 10 * time.Second

type Client struct {
	hc     *http.Client
	base   string
	socket string
}

// New accepts unix:///path, tcp://host:port and http://host:port.
func New(host string) (*Client, error) {
	switch {
	case strings.HasPrefix(host, "unix://"):
		path := strings.TrimPrefix(host, "unix://")
		if path == "" {
			return nil, errors.New("dockerapi: empty unix socket path")
		}
		tr := &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", path)
			},
			MaxIdleConns:       4,
			IdleConnTimeout:    90 * time.Second,
			DisableCompression: true,
		}
		return &Client{hc: &http.Client{Transport: tr}, base: "http://docker", socket: path}, nil
	case strings.HasPrefix(host, "tcp://"):
		return newTCP("http://" + strings.TrimPrefix(host, "tcp://")), nil
	case strings.HasPrefix(host, "http://"):
		return newTCP(strings.TrimRight(host, "/")), nil
	default:
		return nil, fmt.Errorf("dockerapi: unsupported host %q", host)
	}
}

func newTCP(base string) *Client {
	tr := &http.Transport{MaxIdleConns: 4, IdleConnTimeout: 90 * time.Second, DisableCompression: true}
	return &Client{hc: &http.Client{Transport: tr}, base: base}
}

// SocketPath returns the Unix socket path, or "" for TCP hosts.
func (c *Client) SocketPath() string { return c.socket }

// get performs a GET and returns the response only for status 200.
func (c *Client) get(ctx context.Context, path string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusOK {
		return resp, nil
	}
	defer resp.Body.Close()
	var e struct {
		Message string `json:"message"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&e)
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrNotFound
	}
	return nil, fmt.Errorf("dockerapi: GET %s: %d %s", path, resp.StatusCode, e.Message)
}

func (c *Client) getJSON(ctx context.Context, path string, v any) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	resp, err := c.get(ctx, path)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(v)
}

func (c *Client) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	resp, err := c.get(ctx, "/_ping")
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// Port mirrors the Port object of the container list.
type Port struct {
	IP          string `json:"IP"`
	PrivatePort int    `json:"PrivatePort"`
	PublicPort  int    `json:"PublicPort"`
	Type        string `json:"Type"`
}

// Summary mirrors one entry of GET /containers/json.
type Summary struct {
	ID      string   `json:"Id"`
	Names   []string `json:"Names"`
	Image   string   `json:"Image"`
	State   string   `json:"State"`
	Created int64    `json:"Created"` // Unix seconds
	Ports   []Port   `json:"Ports"`
}

// List returns all containers, including stopped ones.
func (c *Client) List(ctx context.Context) ([]Summary, error) {
	var out []Summary
	err := c.getJSON(ctx, "/containers/json?all=1", &out)
	return out, err
}

// Inspect mirrors the fields used from GET /containers/{id}/json.
type Inspect struct {
	RestartCount int `json:"RestartCount"`
	State        struct {
		Status string `json:"Status"`
		Health *struct {
			Status string `json:"Status"`
		} `json:"Health"`
	} `json:"State"`
	Config struct {
		Tty bool `json:"Tty"`
	} `json:"Config"`
}

func (c *Client) Inspect(ctx context.Context, idOrName string) (*Inspect, error) {
	var out Inspect
	if err := c.getJSON(ctx, "/containers/"+url.PathEscape(idOrName)+"/json", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Stats mirrors the fields used from a one-shot stats response.
type Stats struct {
	CPU struct {
		Usage struct {
			Total uint64 `json:"total_usage"`
		} `json:"cpu_usage"`
	} `json:"cpu_stats"`
	Memory struct {
		Usage uint64             `json:"usage"`
		Limit uint64             `json:"limit"`
		Stats map[string]float64 `json:"stats"`
	} `json:"memory_stats"`
	Networks map[string]struct {
		RxBytes uint64 `json:"rx_bytes"`
		TxBytes uint64 `json:"tx_bytes"`
	} `json:"networks"`
}

// CPUTotal is the cumulative CPU time in nanoseconds.
func (s *Stats) CPUTotal() uint64 { return s.CPU.Usage.Total }

// MemUsed is usage minus inactive file cache, like `docker stats`.
func (s *Stats) MemUsed() uint64 {
	used := s.Memory.Usage
	for _, key := range []string{"total_inactive_file", "inactive_file"} { // cgroup v1, then v2
		if v, ok := s.Memory.Stats[key]; ok {
			if uint64(v) < used {
				used -= uint64(v)
			}
			break
		}
	}
	return used
}

func (s *Stats) MemLimit() uint64 { return s.Memory.Limit }

// NetTotals sums all interfaces. ok is false for host-network containers.
func (s *Stats) NetTotals() (rx, tx uint64, ok bool) {
	for _, n := range s.Networks {
		rx += n.RxBytes
		tx += n.TxBytes
		ok = true
	}
	return rx, tx, ok
}

// Stats takes a single stats sample without waiting for a second cycle.
func (c *Client) Stats(ctx context.Context, id string) (*Stats, error) {
	var out Stats
	if err := c.getJSON(ctx, "/containers/"+url.PathEscape(id)+"/stats?stream=false&one-shot=true", &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Logs opens the container's log stream and returns plain log bytes: for
// non-TTY containers the 8-byte frame headers are removed and stdout/stderr
// are merged in arrival order. Cancel ctx or Close to stop.
func (c *Client) Logs(ctx context.Context, name string, tail uint32, follow bool) (io.ReadCloser, error) {
	ins, err := c.Inspect(ctx, name)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	q.Set("stdout", "1")
	q.Set("stderr", "1")
	q.Set("tail", strconv.FormatUint(uint64(tail), 10))
	if follow {
		q.Set("follow", "1")
	} else {
		q.Set("follow", "0")
	}
	resp, err := c.get(ctx, "/containers/"+url.PathEscape(name)+"/logs?"+q.Encode())
	if err != nil {
		return nil, err
	}
	if ins.Config.Tty {
		return resp.Body, nil
	}
	return &demuxBody{demuxReader: demuxReader{br: bufio.NewReaderSize(resp.Body, 64<<10)}, body: resp.Body}, nil
}
```

- [ ] **Step 9: 运行全部测试**

Run: `go test ./agent/dockerapi/... -v`
Expected: `TestDemux*` 三个、`TestListInspectStats`、`TestNotFound`、`TestLogsDemuxAndTail`、`TestLogsTTYIsRaw`、`TestLogsFollowStopsOnCancel`、`TestNewRejectsUnknownScheme` PASS；`TestUnixSocket` 在 Linux/macOS 上 PASS，在 Windows 上 SKIP。

- [ ] **Step 10: 提交**

```bash
git add agent/dockerapi
git commit -m "feat(agent): add minimal docker engine api client with log demultiplexing"
```

---

### Task 10: `containers` 采集器

**Files:**
- Create: `agent/collector/containers.go`
- Create: `agent/collector/containers_test.go`

**Interfaces:**
- Consumes（Task 4，包 `collector`）：`deepBase`、`DeepOptions{Clock, DockerHost, Inline}`、`refresher{interval}`、`sampleCache`、`clipLabel`、`containersMetrics`、`Snapshotter`；测试辅助 `sampleValue`、`hasSample`、`near`、`testClock`。
- Consumes（Task 9）：`dockerapi.New(host string) (*Client, error)`、`(*Client).SocketPath() string`、`List(ctx) ([]Summary, error)`、`Inspect(ctx, idOrName) (*Inspect, error)`、`Stats(ctx, id) (*Stats, error)`；`Summary{ID string; Names []string; Image, State string; Created int64; Ports []Port}`；`Port{IP string; PrivatePort, PublicPort int; Type string}`；`Inspect{RestartCount int; State.Status string; State.Health *struct{Status string}}`；`(*Stats).CPUTotal() uint64`、`MemUsed() uint64`、`MemLimit() uint64`、`NetTotals() (rx, tx uint64, ok bool)`；`dockertest.New(containers...)`、`dockertest.Container{…}`、`(*Fake).Host()`、`Update(name, fn)`、`Add(c)`、`Requests(prefix) int`、`Close()`。
- Consumes：`metrics.Container*` 常量；`capability.KindContainers = "containers"`。
- Produces（包 `collector`）：
  - `func newContainers() *containersCollector`，实现 `Collector`（`Name()` 为 `"containers"`）和 `Snapshotter`（kind 为 `"containers"`）；刷新间隔 10 秒
  - 标签为容器名（不带 `/`）
  - `container.cpu` 是占单核的百分比（与 `docker stats` 一致，多核容器可超过 100），由相邻两次刷新的 CPU 时间差除以采集端时钟的间隔得出；`container.rx_bps`/`tx_bps` 同理；首次刷新和 host 网络容器不产生对应样本；只有 `running` 的容器有 CPU、内存、网络样本
  - 「是否支持」的判定：`DockerHost` 是 Unix 套接字且套接字文件不存在 → 全部指标不支持（直到重启）；文件存在但守护进程暂时不通 → 视为支持，下次刷新重试
  - 快照结构见本文件开头「快照 JSON 结构」的 `containers` 一节

- [ ] **Step 1: 写失败的测试**

Create `agent/collector/containers_test.go`:

```go
package collector

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/dockerapi"
	"github.com/tsix2019/omniviewplus/agent/dockerapi/dockertest"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

func fakeWeb() *dockertest.Container {
	return &dockertest.Container{
		ID: "8dfafdbc3a40aabbccddeeff00112233445566778899aabbccddeeff0011223344", Name: "web", Image: "nginx:1.27",
		State: "running", Health: "healthy", Created: 1789000000, RestartCount: 2,
		Ports:    []dockerapi.Port{{IP: "0.0.0.0", PrivatePort: 80, PublicPort: 8080, Type: "tcp"}},
		CPUTotal: 100_000_000_000, MemUsage: 52428800, MemInactiveFile: 10485760, MemLimit: 2147483648,
		Rx: 5000, Tx: 7000,
	}
}

func newTestContainers(host string, clk clock.Clock) *containersCollector {
	c := newContainers()
	c.preset = &DeepOptions{Clock: clk, DockerHost: host, Inline: true}
	return c
}

func TestContainersCollector(t *testing.T) {
	f := dockertest.New(fakeWeb(), &dockertest.Container{ID: "1111222233334444", Name: "db", Image: "postgres:17", State: "exited", Created: 1788000000})
	defer f.Close()
	clk := testClock()
	c := newTestContainers(f.Host(), clk)
	ctx := context.Background()

	if u := c.Unsupported(); len(u) != 0 {
		t.Fatalf("Unsupported = %v", u)
	}
	out, err := c.Collect(ctx, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	first := map[string]float64{
		metrics.ContainerState: 1, metrics.ContainerRestarts: 2,
		metrics.ContainerMem: 52428800 - 10485760, metrics.ContainerMemLimit: 2147483648,
	}
	for m, w := range first {
		if got := sampleValue(t, out, m, "web"); got != w {
			t.Errorf("%s = %v, want %v", m, got, w)
		}
	}
	if hasSample(out, metrics.ContainerCPU, "web") || hasSample(out, metrics.ContainerRxBps, "web") {
		t.Error("rates must not be reported on the first sample")
	}
	if got := sampleValue(t, out, metrics.ContainerState, "db"); got != 0 {
		t.Errorf("stopped container state = %v", got)
	}
	if hasSample(out, metrics.ContainerMem, "db") {
		t.Error("a stopped container must not report memory")
	}

	// Collect again within 10 seconds (1-second boost): cache replay, no API calls.
	clk.Advance(time.Second)
	out, _ = c.Collect(ctx, time.Second, nil)
	if n := f.Requests("/containers/json"); n != 1 {
		t.Fatalf("list called %d times within 10s, want 1", n)
	}
	if got := sampleValue(t, out, metrics.ContainerState, "web"); got != 1 {
		t.Errorf("cached state = %v", got)
	}

	// 10 seconds after the first refresh: 5s of CPU time and some traffic.
	f.Update("web", func(w *dockertest.Container) {
		w.CPUTotal += 5_000_000_000
		w.Rx += 10000
		w.Tx += 5000
	})
	clk.Advance(9 * time.Second)
	out, _ = c.Collect(ctx, time.Second, nil)
	if n := f.Requests("/containers/json"); n != 2 {
		t.Fatalf("list called %d times, want 2", n)
	}
	rates := map[string]float64{metrics.ContainerCPU: 50, metrics.ContainerRxBps: 1000, metrics.ContainerTxBps: 500}
	for m, w := range rates {
		if got := sampleValue(t, out, m, "web"); !near(got, w) {
			t.Errorf("%s = %v, want %v", m, got, w)
		}
	}

	var snap containersSnapshot
	if err := json.Unmarshal(c.Snapshot(), &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Total != 2 || snap.Truncated || len(snap.Containers) != 2 {
		t.Fatalf("snapshot = %+v", snap)
	}
	if snap.Containers[0].Name != "db" || snap.Containers[0].Health != "" || snap.Containers[0].State != "exited" {
		t.Errorf("containers[0] = %+v (must be sorted by name)", snap.Containers[0])
	}
	want := containerInfo{
		ID: "8dfafdbc3a40", Name: "web", Image: "nginx:1.27", State: "running", Health: "healthy",
		CreatedAt: 1789000000000, Restarts: 2,
		Ports: []containerPort{{IP: "0.0.0.0", Private: 80, Public: 8080, Proto: "tcp"}},
	}
	if !reflect.DeepEqual(snap.Containers[1], want) {
		t.Errorf("containers[1] = %+v", snap.Containers[1])
	}
}

func TestContainersSnapshotIsStable(t *testing.T) {
	f := dockertest.New(fakeWeb())
	defer f.Close()
	clk := testClock()
	c := newTestContainers(f.Host(), clk)
	c.Collect(context.Background(), 0, nil)
	a := string(c.Snapshot())
	f.Update("web", func(w *dockertest.Container) { w.CPUTotal += 1e9; w.MemUsage += 4096 })
	clk.Advance(10 * time.Second)
	c.Collect(context.Background(), 0, nil)
	if b := string(c.Snapshot()); a != b {
		t.Fatalf("snapshot changed although only metrics changed:\n%s\n%s", a, b)
	}
}

func TestContainersTruncatesAt200(t *testing.T) {
	f := dockertest.New()
	defer f.Close()
	for i := 204; i >= 0; i-- {
		f.Add(&dockertest.Container{ID: fmt.Sprintf("%064d", i), Name: fmt.Sprintf("c%03d", i), Image: "busybox", State: "exited"})
	}
	c := newTestContainers(f.Host(), testClock())
	out, _ := c.Collect(context.Background(), 0, nil)
	if len(out) != 400 {
		t.Fatalf("samples = %d, want 400 (state + restarts for 200 containers)", len(out))
	}
	var snap containersSnapshot
	json.Unmarshal(c.Snapshot(), &snap)
	if snap.Total != 205 || !snap.Truncated || len(snap.Containers) != 200 ||
		snap.Containers[0].Name != "c000" || snap.Containers[199].Name != "c199" {
		t.Fatalf("total=%d truncated=%v len=%d", snap.Total, snap.Truncated, len(snap.Containers))
	}
	if snap.Containers[0].Ports == nil {
		t.Fatal("ports must be [] rather than null")
	}
}

func TestContainersUnsupportedWithoutSocket(t *testing.T) {
	c := newTestContainers("unix:///nonexistent/ovp-test/docker.sock", testClock())
	if u := c.Unsupported(); !reflect.DeepEqual(u, containersMetrics) {
		t.Fatalf("Unsupported = %v, want all", u)
	}
	if c.SnapshotSupported() {
		t.Fatal("snapshot must be unsupported")
	}
	out, err := c.Collect(context.Background(), 0, nil)
	if err != nil || len(out) != 0 || c.Snapshot() != nil {
		t.Fatalf("Collect = %v, %v", out, err)
	}
}

func TestContainersDaemonDownKeepsSupport(t *testing.T) {
	f := dockertest.New(fakeWeb())
	clk := testClock()
	c := newTestContainers(f.Host(), clk)
	c.Collect(context.Background(), 0, nil)
	f.Close() // daemon goes away
	clk.Advance(10 * time.Second)
	out, _ := c.Collect(context.Background(), 0, nil)
	if len(out) != 0 {
		t.Fatalf("stale samples while the daemon is down: %v", out)
	}
	if len(c.Unsupported()) != 0 {
		t.Fatal("a temporarily unreachable daemon must not flip to unsupported")
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./agent/collector/ -run Containers`
Expected: FAIL，`undefined: newContainers`。

- [ ] **Step 3: 实现 `containers.go`**

Create `agent/collector/containers.go`:

```go
package collector

import (
	"context"
	"encoding/json"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/agent/dockerapi"
	"github.com/tsix2019/omniviewplus/proto/capability"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

const (
	containersInterval = 10 * time.Second // lower bound even during 1-second boosts
	maxContainers      = 200
)

type containerPort struct {
	IP      string `json:"ip"`
	Private int    `json:"private"`
	Public  int    `json:"public"`
	Proto   string `json:"proto"`
}

type containerInfo struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Image     string          `json:"image"`
	State     string          `json:"state"`
	Health    string          `json:"health"`
	CreatedAt int64           `json:"created_at"` // Unix milliseconds
	Ports     []containerPort `json:"ports"`
	Restarts  int             `json:"restarts"`
}

type containersSnapshot struct {
	Total      int             `json:"total"`
	Truncated  bool            `json:"truncated"`
	Containers []containerInfo `json:"containers"`
}

// ctrPrev is the previous counter reading of one container.
type ctrPrev struct {
	cpu, rx, tx uint64
	hasNet      bool
	at          time.Time
}

type containersCollector struct {
	deepBase
	ref   refresher
	cache sampleCache

	detect sync.Once
	cli    *dockerapi.Client
	usable bool

	prev map[string]ctrPrev // only touched by refresh, which never runs concurrently
}

func newContainers() *containersCollector {
	return &containersCollector{ref: refresher{interval: containersInterval}}
}

func (c *containersCollector) Name() string { return "containers" }

// client decides once whether a container runtime is present: a missing
// socket file means "unsupported until restart"; an existing socket with a
// temporarily unreachable daemon stays supported.
func (c *containersCollector) client() (*dockerapi.Client, bool) {
	c.detect.Do(func() {
		cli, err := dockerapi.New(c.opts().DockerHost)
		if err != nil {
			return
		}
		if p := cli.SocketPath(); p != "" {
			if _, err := os.Stat(p); err != nil {
				return
			}
		}
		c.cli, c.usable = cli, true
	})
	return c.cli, c.usable
}

func (c *containersCollector) Unsupported() []string {
	if _, ok := c.client(); !ok {
		return containersMetrics
	}
	return nil
}

func (c *containersCollector) Collect(_ context.Context, _ time.Duration, out []Sample) ([]Sample, error) {
	if _, ok := c.client(); !ok {
		return out, nil
	}
	o := c.opts()
	c.ref.kick(o.Clock, o.Inline, c.refresh)
	return c.cache.appendTo(out), nil
}

func (c *containersCollector) SnapshotKind() string { return capability.KindContainers }
func (c *containersCollector) SnapshotSupported() bool {
	_, ok := c.client()
	return ok
}
func (c *containersCollector) Snapshot() []byte { return c.cache.snapshot() }

func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

func containerName(s dockerapi.Summary) string {
	if len(s.Names) > 0 {
		return strings.TrimPrefix(s.Names[0], "/")
	}
	return shortID(s.ID)
}

func containerPorts(in []dockerapi.Port) []containerPort {
	out := make([]containerPort, 0, len(in))
	for _, p := range in {
		out = append(out, containerPort{IP: p.IP, Private: p.PrivatePort, Public: p.PublicPort, Proto: p.Type})
	}
	// The daemon does not guarantee an order; sort so the snapshot is stable.
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Private != b.Private {
			return a.Private < b.Private
		}
		if a.Proto != b.Proto {
			return a.Proto < b.Proto
		}
		if a.IP != b.IP {
			return a.IP < b.IP
		}
		return a.Public < b.Public
	})
	return out
}

func (c *containersCollector) refresh(ctx context.Context) {
	cli, _ := c.client()
	now := c.opts().Clock.Now()

	list, err := cli.List(ctx)
	if err != nil {
		// Daemon unreachable: drop the samples (the series go stale) but keep
		// the last snapshot; retry on the next interval.
		c.cache.set(nil, c.cache.snapshot())
		return
	}
	sort.Slice(list, func(i, j int) bool { return containerName(list[i]) < containerName(list[j]) })
	snap := containersSnapshot{Total: len(list), Containers: []containerInfo{}}
	if len(list) > maxContainers {
		list = list[:maxContainers]
		snap.Truncated = true
	}

	var samples []Sample
	next := make(map[string]ctrPrev, len(list))
	for _, s := range list {
		name := clipLabel(containerName(s))
		add := func(metric string, v float64) {
			samples = append(samples, Sample{Metric: metric, Label: name, Value: v})
		}
		info := containerInfo{
			ID: shortID(s.ID), Name: name, Image: s.Image, State: s.State,
			CreatedAt: s.Created * 1000, Ports: containerPorts(s.Ports),
		}
		running := s.State == "running"
		if running {
			add(metrics.ContainerState, 1)
		} else {
			add(metrics.ContainerState, 0)
		}
		if ins, err := cli.Inspect(ctx, s.ID); err == nil {
			info.Restarts = ins.RestartCount
			if h := ins.State.Health; h != nil && h.Status != "none" {
				info.Health = h.Status
			}
			add(metrics.ContainerRestarts, float64(ins.RestartCount))
		}
		if running {
			if st, err := cli.Stats(ctx, s.ID); err == nil {
				add(metrics.ContainerMem, float64(st.MemUsed()))
				add(metrics.ContainerMemLimit, float64(st.MemLimit()))
				rx, tx, hasNet := st.NetTotals()
				cur := ctrPrev{cpu: st.CPUTotal(), rx: rx, tx: tx, hasNet: hasNet, at: now}
				if p, ok := c.prev[s.ID]; ok {
					if dt := now.Sub(p.at).Seconds(); dt > 0 {
						if cur.cpu >= p.cpu {
							add(metrics.ContainerCPU, float64(cur.cpu-p.cpu)/1e9/dt*100)
						}
						if hasNet && p.hasNet && cur.rx >= p.rx && cur.tx >= p.tx {
							add(metrics.ContainerRxBps, float64(cur.rx-p.rx)/dt)
							add(metrics.ContainerTxBps, float64(cur.tx-p.tx)/dt)
						}
					}
				}
				next[s.ID] = cur
			}
		}
		snap.Containers = append(snap.Containers, info)
	}
	c.prev = next

	b, err := json.Marshal(snap)
	if err != nil {
		return
	}
	c.cache.set(samples, b)
}
```

- [ ] **Step 4: 运行测试**

Run: `go test ./agent/collector/ -v -run Containers`
Expected: `TestContainersCollector`、`TestContainersSnapshotIsStable`、`TestContainersTruncatesAt200`、`TestContainersUnsupportedWithoutSocket`、`TestContainersDaemonDownKeepsSupport` 全部 PASS。

- [ ] **Step 5: 提交**

```bash
git add agent/collector/containers.go agent/collector/containers_test.go
git commit -m "feat(agent): add containers collector on the docker engine api"
```

---

### Task 11: `services` 采集器（失败单元与可更新包数）

数据源：

- `systemctl list-units --state=failed --output=json --no-pager --no-legend --plain`。较新的 systemd 输出 JSON 数组，元素的键是表头的小写形式：`unit`、`load`、`active`、`sub`、`description`（systemctl 源码里表头即 `"unit", "load", "active", "sub", "job", "description"`）；没有失败单元时输出 `[]`。旧版 systemd 忽略 `--output=json`、输出文本表格，因此同时带上 `--no-legend --plain`，并在输出不是以 `[` 开头时按文本行解析（每行 `单元 load active sub 描述…`）。
- 机器不是由 systemd 引导的（容器内、OpenWrt）时 `systemctl` 即使存在也不可用；按 systemd 自己的判断办法检查目录 `/run/systemd/system` 是否存在。
- 可更新包数，按顺序取第一个存在的命令：
  - `apt list --upgradable`：每个可更新包一行，行内含 `[upgradable from: …]`（`execx` 强制 `LC_ALL=C`，不会被翻译）。
  - `dnf -q check-update`：退出码 0 表示没有更新，100 表示有更新；每个包一行三列（`名称.架构 版本 仓库`），`Obsoleting Packages` 之后的行不计。
  - `apk version -l '<'`：每个可更新包一行，行内含 ` < `（首行是表头 `Installed: Available:`）。`<` 作为普通参数直接传给 `apk`，不经 shell。
  - `opkg list-upgradable`：每个可更新包一行，形如 `名称 - 旧版本 - 新版本`。

**Files:**
- Create: `agent/collector/services.go`
- Create: `agent/collector/services_test.go`
- Create: `agent/collector/testdata/systemctl-failed.json`、`systemctl-failed-plain.txt`、`apt-upgradable.txt`、`dnf-check-update.txt`、`apk-version.txt`、`opkg-upgradable.txt`

**Interfaces:**
- Consumes（Task 4，包 `collector`）：`deepBase`、`DeepOptions{Runner, Clock, Inline}`、`refresher{interval}`、`servicesMetrics`、`Snapshotter`；测试辅助 `sampleValue`、`hasSample`、`fixture`、`testClock`。Task 3：`execx.Runner`、`execx.Result{Stdout []byte; ExitCode int}`、`execx.ErrNotFound`、`execxtest`。`metrics.SvcFailed`、`metrics.PkgUpdates`。`capability.KindServices = "services"`。
- Produces（包 `collector`）：
  - `func newServices() *servicesCollector`，实现 `Collector`（`Name()` 为 `"services"`）和 `Snapshotter`（kind 为 `"services"`）；失败单元每 5 分钟刷新，可更新包数每 6 小时刷新
  - 字段 `booted func() bool`（`nil` 时检查 `/run/systemd/system`；测试里可替换）
  - `svc.failed`、`pkg.updates` 的标签为空串
  - 快照结构见本文件开头「快照 JSON 结构」的 `services` 一节

- [ ] **Step 1: 创建夹具**

Create `agent/collector/testdata/systemctl-failed.json`:

```json
[{"unit":"nginx.service","load":"loaded","active":"failed","sub":"failed","description":"A high performance web server and a reverse proxy server"},{"unit":"backup.service","load":"loaded","active":"failed","sub":"failed","description":"Nightly backup"}]
```

Create `agent/collector/testdata/systemctl-failed-plain.txt`:

```
nginx.service  loaded failed failed A high performance web server and a reverse proxy server
backup.service loaded failed failed Nightly backup
```

Create `agent/collector/testdata/apt-upgradable.txt`:

```
Listing... Done
curl/noble-updates,noble-security 8.5.0-2ubuntu10.6 amd64 [upgradable from: 8.5.0-2ubuntu10.5]
libcurl4t64/noble-updates,noble-security 8.5.0-2ubuntu10.6 amd64 [upgradable from: 8.5.0-2ubuntu10.5]
openssl/noble-updates 3.0.13-0ubuntu3.5 amd64 [upgradable from: 3.0.13-0ubuntu3.4]
```

Create `agent/collector/testdata/dnf-check-update.txt`（首行是空行）:

```

kernel.x86_64                    6.11.5-300.fc41              updates
openssl-libs.x86_64              1:3.2.2-9.fc41               updates
Obsoleting Packages
grub2-tools.x86_64               1:2.12-10.fc41               updates
    grub2-tools.x86_64           1:2.06-123.fc40              @System
```

Create `agent/collector/testdata/apk-version.txt`:

```
Installed:                                Available:
busybox-1.36.1-r29                      < 1.36.1-r30
openssl-3.3.2-r0                        < 3.3.2-r1
```

Create `agent/collector/testdata/opkg-upgradable.txt`:

```
luci-base - 25.292.66247~75e41cb - 25.310.31921~f3b0d08
dnsmasq-full - 2.90-r3 - 2.90-r4
```

- [ ] **Step 2: 写失败的测试**

Create `agent/collector/services_test.go`:

```go
package collector

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/execx"
	"github.com/tsix2019/omniviewplus/agent/execx/execxtest"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

const systemctlCmd = "systemctl list-units --state=failed --output=json --no-pager --no-legend --plain"

func TestParseFailedUnits(t *testing.T) {
	want := []failedUnit{
		{Unit: "nginx.service", Description: "A high performance web server and a reverse proxy server"},
		{Unit: "backup.service", Description: "Nightly backup"},
	}
	if got := parseFailedUnits([]byte(fixture(t, "systemctl-failed.json"))); !reflect.DeepEqual(got, want) {
		t.Errorf("json: %+v", got)
	}
	if got := parseFailedUnits([]byte(fixture(t, "systemctl-failed-plain.txt"))); !reflect.DeepEqual(got, want) {
		t.Errorf("plain: %+v", got)
	}
	bullet := "● nginx.service loaded failed failed A high performance web server and a reverse proxy server\n"
	if got := parseFailedUnits([]byte(bullet)); len(got) != 1 || got[0].Unit != "nginx.service" {
		t.Errorf("bullet: %+v", got)
	}
	for _, empty := range []string{"[]", "", "\n", "0 loaded units listed.\n"} {
		if got := parseFailedUnits([]byte(empty)); got == nil || len(got) != 0 {
			t.Errorf("%q: got %#v, want empty non-nil slice", empty, got)
		}
	}
}

func TestCountPackages(t *testing.T) {
	cases := []struct {
		name    string
		count   func(execx.Result) int
		fixture string
		exit    int
		want    int
	}{
		{"apt", countApt, "apt-upgradable.txt", 0, 3},
		{"dnf updates", countDnf, "dnf-check-update.txt", 100, 2},
		{"dnf none", countDnf, "", 0, 0},
		{"dnf error", countDnf, "", 1, -1},
		{"apk", countApk, "apk-version.txt", 0, 2},
		{"opkg", countOpkg, "opkg-upgradable.txt", 0, 2},
	}
	for _, tc := range cases {
		out := ""
		if tc.fixture != "" {
			out = fixture(t, tc.fixture)
		}
		if got := tc.count(execx.Result{Stdout: []byte(out), ExitCode: tc.exit}); got != tc.want {
			t.Errorf("%s: got %d, want %d", tc.name, got, tc.want)
		}
	}
}

func newTestServices(r *execxtest.Fake, clk clock.Clock, booted bool) *servicesCollector {
	c := newServices()
	c.preset = &DeepOptions{Runner: r, Clock: clk, Inline: true}
	c.booted = func() bool { return booted }
	return c
}

func TestServicesCollector(t *testing.T) {
	r, clk := execxtest.New(), testClock()
	r.Set(systemctlCmd, fixture(t, "systemctl-failed.json"), 0)
	r.Set("apt list --upgradable", fixture(t, "apt-upgradable.txt"), 0)
	r.Set("opkg list-upgradable", fixture(t, "opkg-upgradable.txt"), 0) // apt comes first and wins
	c := newTestServices(r, clk, true)
	ctx := context.Background()

	if u := c.Unsupported(); len(u) != 0 {
		t.Fatalf("Unsupported = %v", u)
	}
	out, err := c.Collect(ctx, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := sampleValue(t, out, metrics.SvcFailed, ""); got != 2 {
		t.Errorf("svc.failed = %v", got)
	}
	if got := sampleValue(t, out, metrics.PkgUpdates, ""); got != 3 {
		t.Errorf("pkg.updates = %v", got)
	}
	var snap servicesSnapshot
	if err := json.Unmarshal(c.Snapshot(), &snap); err != nil {
		t.Fatal(err)
	}
	if len(snap.FailedUnits) != 2 || snap.FailedUnits[0].Unit != "nginx.service" || snap.PkgManager != "apt" || snap.PkgUpdates != 3 {
		t.Fatalf("snapshot = %+v", snap)
	}
	if r.Count("opkg") != 0 {
		t.Error("only the first available package manager may be used")
	}

	clk.Advance(5 * time.Minute)
	c.Collect(ctx, 0, nil)
	if r.Count("systemctl") != 2 || r.Count("apt") != 1 {
		t.Fatalf("after 5m: systemctl=%d apt=%d, want 2 and 1", r.Count("systemctl"), r.Count("apt"))
	}
	clk.Advance(6 * time.Hour)
	c.Collect(ctx, 0, nil)
	if r.Count("apt") != 2 {
		t.Fatalf("after 6h: apt=%d, want 2", r.Count("apt"))
	}
}

func TestServicesWithoutSystemd(t *testing.T) {
	r := execxtest.New()
	r.Set(systemctlCmd, "", 1) // binary exists but the machine was not booted with systemd
	r.Set("apk version -l <", fixture(t, "apk-version.txt"), 0)
	c := newTestServices(r, testClock(), false)
	if u := c.Unsupported(); !reflect.DeepEqual(u, []string{metrics.SvcFailed}) {
		t.Fatalf("Unsupported = %v, want [svc.failed]", u)
	}
	out, _ := c.Collect(context.Background(), 0, nil)
	if hasSample(out, metrics.SvcFailed, "") {
		t.Error("svc.failed reported without systemd")
	}
	if got := sampleValue(t, out, metrics.PkgUpdates, ""); got != 2 {
		t.Errorf("pkg.updates = %v", got)
	}
	var snap servicesSnapshot
	json.Unmarshal(c.Snapshot(), &snap)
	if snap.FailedUnits == nil || len(snap.FailedUnits) != 0 || snap.PkgManager != "apk" {
		t.Fatalf("snapshot = %+v", snap)
	}
}

func TestServicesNoPackageManager(t *testing.T) {
	r := execxtest.New()
	r.Set(systemctlCmd, "[]", 0)
	c := newTestServices(r, testClock(), true)
	if u := c.Unsupported(); !reflect.DeepEqual(u, []string{metrics.PkgUpdates}) {
		t.Fatalf("Unsupported = %v, want [pkg.updates]", u)
	}
	out, _ := c.Collect(context.Background(), 0, nil)
	if got := sampleValue(t, out, metrics.SvcFailed, ""); got != 0 {
		t.Errorf("svc.failed = %v, want 0", got)
	}
	var snap servicesSnapshot
	json.Unmarshal(c.Snapshot(), &snap)
	if snap.PkgManager != "" || snap.PkgUpdates != -1 {
		t.Fatalf("snapshot = %+v, want pkg_manager \"\" and pkg_updates -1", snap)
	}
}

func TestServicesNothing(t *testing.T) {
	c := newTestServices(execxtest.New(), testClock(), true)
	if u := c.Unsupported(); !reflect.DeepEqual(u, servicesMetrics) {
		t.Fatalf("Unsupported = %v, want all", u)
	}
	out, _ := c.Collect(context.Background(), 0, nil)
	if len(out) != 0 || c.Snapshot() != nil || c.SnapshotSupported() {
		t.Fatalf("unexpected data: %v", out)
	}
}
```

- [ ] **Step 3: 运行，确认失败**

Run: `go test ./agent/collector/ -run 'Services|FailedUnits|CountPackages'`
Expected: FAIL，`undefined: parseFailedUnits`。

- [ ] **Step 4: 实现 `services.go`**

Create `agent/collector/services.go`:

```go
package collector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/agent/execx"
	"github.com/tsix2019/omniviewplus/proto/capability"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

const (
	unitsInterval = 5 * time.Minute
	pkgInterval   = 6 * time.Hour
)

var systemctlArgs = []string{"list-units", "--state=failed", "--output=json", "--no-pager", "--no-legend", "--plain"}

type failedUnit struct {
	Unit        string `json:"unit"`
	Description string `json:"description"`
}

type servicesSnapshot struct {
	FailedUnits []failedUnit `json:"failed_units"`
	PkgManager  string       `json:"pkg_manager"`
	PkgUpdates  int          `json:"pkg_updates"` // -1: unknown
}

// parseFailedUnits accepts the JSON array of recent systemd versions and the
// plain table of older ones. The result is never nil.
func parseFailedUnits(b []byte) []failedUnit {
	out := []failedUnit{}
	trimmed := bytes.TrimSpace(b)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		var rows []failedUnit
		if json.Unmarshal(trimmed, &rows) == nil {
			out = append(out, rows...)
		}
		return out
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(strings.TrimLeft(line, "●* \t"))
		// unit load active sub description…
		if len(f) < 4 || !strings.Contains(f[0], ".") || f[2] != "failed" {
			continue
		}
		out = append(out, failedUnit{Unit: f[0], Description: strings.Join(f[4:], " ")})
	}
	return out
}

func countLines(b []byte, match func(line string) bool) int {
	n := 0
	for _, line := range strings.Split(string(b), "\n") {
		if match(line) {
			n++
		}
	}
	return n
}

func countApt(res execx.Result) int {
	return countLines(res.Stdout, func(l string) bool { return strings.Contains(l, "[upgradable from:") })
}

// countDnf: exit code 0 means no updates, 100 means updates are listed.
func countDnf(res execx.Result) int {
	switch res.ExitCode {
	case 0:
		return 0
	case 100:
	default:
		return -1
	}
	n := 0
	for _, line := range strings.Split(string(res.Stdout), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "Obsoleting") {
			break
		}
		if len(strings.Fields(line)) == 3 {
			n++
		}
	}
	return n
}

func countApk(res execx.Result) int {
	return countLines(res.Stdout, func(l string) bool { return strings.Contains(l, " < ") })
}

func countOpkg(res execx.Result) int {
	return countLines(res.Stdout, func(l string) bool { return strings.Count(l, " - ") >= 2 })
}

type pkgManager struct {
	name  string
	args  []string
	count func(execx.Result) int // -1: could not tell
}

// In order of preference; the first one found is used.
var pkgManagers = []pkgManager{
	{"apt", []string{"list", "--upgradable"}, countApt},
	{"dnf", []string{"-q", "check-update"}, countDnf},
	{"apk", []string{"version", "-l", "<"}, countApk},
	{"opkg", []string{"list-upgradable"}, countOpkg},
}

type servicesCollector struct {
	deepBase
	unitsRef refresher
	pkgRef   refresher

	// booted reports whether the machine was booted with systemd.
	booted func() bool

	detect sync.Once
	mu     sync.Mutex
	units  bool        // systemctl usable
	pm     *pkgManager // nil: none found

	haveUnits bool
	failed    []failedUnit
	pkgCount  int
}

func newServices() *servicesCollector {
	return &servicesCollector{
		unitsRef: refresher{interval: unitsInterval},
		pkgRef:   refresher{interval: pkgInterval},
		pkgCount: -1,
	}
}

func (c *servicesCollector) Name() string { return "services" }

func (c *servicesCollector) sources() (units bool, pm *pkgManager) {
	c.detect.Do(func() {
		o := c.opts()
		booted := c.booted
		if booted == nil {
			booted = func() bool {
				_, err := os.Stat("/run/systemd/system")
				return err == nil
			}
		}
		c.mu.Lock()
		c.units = booted() && o.Runner.Look("systemctl")
		for i := range pkgManagers {
			if o.Runner.Look(pkgManagers[i].name) {
				c.pm = &pkgManagers[i]
				break
			}
		}
		c.mu.Unlock()
	})
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.units, c.pm
}

func (c *servicesCollector) Unsupported() []string {
	units, pm := c.sources()
	var out []string
	if !units {
		out = append(out, metrics.SvcFailed)
	}
	if pm == nil {
		out = append(out, metrics.PkgUpdates)
	}
	return out
}

func (c *servicesCollector) Collect(_ context.Context, _ time.Duration, out []Sample) ([]Sample, error) {
	units, pm := c.sources()
	o := c.opts()
	if units {
		c.unitsRef.kick(o.Clock, o.Inline, c.refreshUnits)
	}
	if pm != nil {
		c.pkgRef.kick(o.Clock, o.Inline, c.refreshPkgs)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.units && c.haveUnits {
		out = append(out, Sample{Metric: metrics.SvcFailed, Value: float64(len(c.failed))})
	}
	if c.pm != nil && c.pkgCount >= 0 {
		out = append(out, Sample{Metric: metrics.PkgUpdates, Value: float64(c.pkgCount)})
	}
	return out, nil
}

func (c *servicesCollector) refreshUnits(ctx context.Context) {
	res, err := c.opts().Runner.Run(ctx, "systemctl", systemctlArgs...)
	c.mu.Lock()
	defer c.mu.Unlock()
	if errors.Is(err, execx.ErrNotFound) {
		c.units, c.haveUnits, c.failed = false, false, nil
		return
	}
	if err != nil || res.ExitCode != 0 {
		return // keep the previous list
	}
	c.failed, c.haveUnits = parseFailedUnits(res.Stdout), true
}

func (c *servicesCollector) refreshPkgs(ctx context.Context) {
	_, pm := c.sources()
	if pm == nil {
		return
	}
	res, err := c.opts().Runner.Run(ctx, pm.name, pm.args...)
	c.mu.Lock()
	defer c.mu.Unlock()
	if errors.Is(err, execx.ErrNotFound) {
		c.pm, c.pkgCount = nil, -1
		return
	}
	if err != nil {
		return
	}
	if n := pm.count(res); n >= 0 {
		c.pkgCount = n
	}
}

func (c *servicesCollector) SnapshotKind() string { return capability.KindServices }

func (c *servicesCollector) SnapshotSupported() bool {
	units, pm := c.sources()
	return units || pm != nil
}

func (c *servicesCollector) Snapshot() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.haveUnits && c.pkgCount < 0 {
		return nil
	}
	snap := servicesSnapshot{FailedUnits: []failedUnit{}, PkgUpdates: c.pkgCount}
	if c.haveUnits {
		snap.FailedUnits = c.failed
	}
	if c.pm != nil {
		snap.PkgManager = c.pm.name
	}
	b, err := json.Marshal(snap)
	if err != nil {
		return nil
	}
	return b
}
```

- [ ] **Step 5: 运行测试**

Run: `go test ./agent/collector/ -v -run 'Services|FailedUnits|CountPackages'`
Expected: `TestParseFailedUnits`、`TestCountPackages`、`TestServicesCollector`、`TestServicesWithoutSystemd`、`TestServicesNoPackageManager`、`TestServicesNothing` 全部 PASS。

- [ ] **Step 6: 运行整个包并提交**

Run: `go test ./agent/collector/`
Expected: `ok`。

```bash
git add agent/collector/services.go agent/collector/services_test.go agent/collector/testdata/systemctl-failed.json agent/collector/testdata/systemctl-failed-plain.txt agent/collector/testdata/apt-upgradable.txt agent/collector/testdata/dnf-check-update.txt agent/collector/testdata/apk-version.txt agent/collector/testdata/opkg-upgradable.txt
git commit -m "feat(agent): add services collector for failed units and package updates"
```

---

### Task 12: 采集器注册、平台占位与 `ovp_lite`

**Files:**
- Create: `agent/collector/register_sensors_linux.go`
- Create: `agent/collector/register_full.go`
- Create: `agent/collector/register_linux_full.go`
- Create: `agent/collector/stub_lite.go`
- Create: `agent/collector/stub_nonlinux.go`
- Create: `agent/collector/stub_sensors.go`
- Create: `agent/collector/registry_p2_test.go`
- Create: `agent/collector/registry_full_test.go`
- Create: `agent/collector/registry_lite_test.go`

**Interfaces:**
- Consumes（包 `collector`）：第 1 期 `Register(c Collector)`、`Enabled(spec string) []Collector`（`"all"` 返回全部，`"all,-name"` 排除指定采集器）；Task 4 的 `unsupportedOnly{name, metrics}`、`gpuMetrics`、`smartMetrics`、`poolsMetrics`、`containersMetrics`、`servicesMetrics`、`sensorsMetrics`、`Snapshotter`；Task 5 的 `sensorsCollector`（零值可用；Windows 文件已自行注册）；Task 6–11 的 `newGPU()`、`newSmart()`、`newPools()`、`newContainers()`、`newServices()`。
- Produces：任何平台、任何构建标签下，`Enabled("all")` 都包含名为 `sensors`、`gpu`、`smart`、`pools`、`containers`、`services` 的采集器各一个——要么是真实现，要么是把该采集器全部指标声明为不支持的占位。注册矩阵：

| 采集器 | linux | linux + `ovp_lite` | windows | windows + `ovp_lite` | 其他（darwin 等） |
|---|---|---|---|---|---|
| `sensors` | 真实（sysfs） | 真实（sysfs） | 真实（WMI） | 真实（WMI） | 占位 |
| `gpu` | 真实 | 占位 | 真实（只会探测到 Nvidia） | 占位 | 真实（`ovp_lite` 时占位） |
| `smart` | 真实 | 占位 | 真实 | 占位 | 真实（`ovp_lite` 时占位） |
| `pools`、`containers`、`services` | 真实 | 占位 | 占位 | 占位 | 占位 |

- [ ] **Step 1: 写失败的测试**

Create `agent/collector/registry_p2_test.go`:

```go
package collector

import "testing"

var deepNames = []string{"sensors", "gpu", "smart", "pools", "containers", "services"}

func registered(spec string) map[string]Collector {
	out := map[string]Collector{}
	for _, c := range Enabled(spec) {
		out[c.Name()] = c
	}
	return out
}

func TestDeepCollectorsRegistered(t *testing.T) {
	all := registered("all")
	for _, name := range deepNames {
		if all[name] == nil {
			t.Errorf("collector %q is not registered on this platform/build", name)
		}
	}
}

func TestDeepCollectorsCanBeDisabled(t *testing.T) {
	some := registered("all,-smart,-containers")
	if some["smart"] != nil || some["containers"] != nil {
		t.Error("-smart,-containers did not disable the collectors")
	}
	if some["gpu"] == nil {
		t.Error("gpu must stay enabled")
	}
}
```

Create `agent/collector/registry_full_test.go`:

```go
//go:build !ovp_lite

package collector

import "testing"

func TestFullBuildRegistersRealCollectors(t *testing.T) {
	all := registered("all")
	if _, ok := all["gpu"].(*gpuCollector); !ok {
		t.Errorf("gpu is %T, want *gpuCollector", all["gpu"])
	}
	if _, ok := all["smart"].(*smartCollector); !ok {
		t.Errorf("smart is %T, want *smartCollector", all["smart"])
	}
	if _, ok := all["smart"].(Snapshotter); !ok {
		t.Error("smart must implement Snapshotter")
	}
}
```

Create `agent/collector/registry_lite_test.go`:

```go
//go:build ovp_lite

package collector

import (
	"reflect"
	"testing"
)

func TestLiteBuildRegistersStubs(t *testing.T) {
	all := registered("all")
	want := map[string][]string{
		"gpu": gpuMetrics, "smart": smartMetrics, "pools": poolsMetrics,
		"containers": containersMetrics, "services": servicesMetrics,
	}
	for name, metrics := range want {
		c := all[name]
		if c == nil {
			t.Errorf("%s missing", name)
			continue
		}
		if _, ok := c.(unsupportedOnly); !ok {
			t.Errorf("%s is %T, want the unsupportedOnly stub", name, c)
		}
		if !reflect.DeepEqual(c.Unsupported(), metrics) {
			t.Errorf("%s Unsupported = %v", name, c.Unsupported())
		}
		if _, ok := c.(Snapshotter); ok {
			t.Errorf("%s stub must not produce snapshots", name)
		}
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./agent/collector/ -run 'TestDeepCollectors|TestFullBuild'`
Expected: FAIL，`collector "gpu" is not registered on this platform/build`（在 Linux 上还会报 `sensors`）。

- [ ] **Step 3: 创建注册文件与占位文件**

Create `agent/collector/register_sensors_linux.go`:

```go
//go:build linux

package collector

func init() { Register(&sensorsCollector{}) }
```

Create `agent/collector/register_full.go`:

```go
//go:build !ovp_lite

package collector

func init() {
	Register(newGPU())
	Register(newSmart())
}
```

Create `agent/collector/register_linux_full.go`:

```go
//go:build linux && !ovp_lite

package collector

func init() {
	Register(newPools())
	Register(newContainers())
	Register(newServices())
}
```

Create `agent/collector/stub_lite.go`:

```go
//go:build ovp_lite

package collector

// The low-resource build leaves out the heavier collectors. Stubs keep the
// panel honest: their metrics show up as "unsupported".
func init() {
	Register(unsupportedOnly{name: "gpu", metrics: gpuMetrics})
	Register(unsupportedOnly{name: "smart", metrics: smartMetrics})
	Register(unsupportedOnly{name: "pools", metrics: poolsMetrics})
	Register(unsupportedOnly{name: "containers", metrics: containersMetrics})
	Register(unsupportedOnly{name: "services", metrics: servicesMetrics})
}
```

Create `agent/collector/stub_nonlinux.go`:

```go
//go:build !linux && !ovp_lite

package collector

// pools, containers and services are Linux-only.
func init() {
	Register(unsupportedOnly{name: "pools", metrics: poolsMetrics})
	Register(unsupportedOnly{name: "containers", metrics: containersMetrics})
	Register(unsupportedOnly{name: "services", metrics: servicesMetrics})
}
```

Create `agent/collector/stub_sensors.go`:

```go
//go:build !linux && !windows

package collector

func init() { Register(unsupportedOnly{name: "sensors", metrics: sensorsMetrics}) }
```

- [ ] **Step 4: 运行测试（完整构建与精简构建）**

Run: `go test ./agent/collector/`
Expected: `ok`。

Run: `go test -tags ovp_lite ./agent/collector/`
Expected: `ok`（解析类测试照常运行；`TestLiteBuildRegistersStubs` 通过）。

- [ ] **Step 5: 交叉编译检查**

Run:

```bash
for target in linux/amd64 linux/arm64 linux/mipsle windows/amd64 darwin/arm64; do
  GOOS=${target%/*} GOARCH=${target#*/} CGO_ENABLED=0 go vet ./agent/... || echo "FAILED $target"
  GOOS=${target%/*} GOARCH=${target#*/} CGO_ENABLED=0 go vet -tags ovp_lite ./agent/... || echo "FAILED $target (lite)"
done
```

Expected: 没有任何 `FAILED` 行。

- [ ] **Step 6: 提交**

```bash
git add agent/collector/register_sensors_linux.go agent/collector/register_full.go agent/collector/register_linux_full.go agent/collector/stub_lite.go agent/collector/stub_nonlinux.go agent/collector/stub_sensors.go agent/collector/registry_p2_test.go agent/collector/registry_full_test.go agent/collector/registry_lite_test.go
git commit -m "feat(agent): register v0.2 collectors with platform stubs and ovp_lite tag"
```

---

### Task 13: 采集端扩展（`agent/deep`）：快照发送、日志流、能力列表

**Files:**
- Create: `agent/deep/tracker.go`
- Create: `agent/deep/logs.go`
- Create: `agent/deep/deep.go`
- Create: `agent/deep/systemd.go`
- Create: `agent/deep/deep_test.go`
- Create: `agent/deep/logs_test.go`
- Create: `agent/deep/systemd_test.go`

**Interfaces:**
- Consumes：
  - `collector.Collector`、`collector.Sample`（第 1 期）；`collector.Snapshotter{ SnapshotKind() string; SnapshotSupported() bool; Snapshot() []byte }`（Task 4）
  - `clock.Clock`（`Now()`、`NewTicker(d) Ticker`、`After(d) <-chan time.Time`）、`clock.NewFake`、`(*clock.Fake).Advance`
  - `ovpv1.AgentMessage_Snapshot{Snapshot: &ovpv1.Snapshot{Kind, Json}}`、`ovpv1.AgentMessage_LogChunk{LogChunk: &ovpv1.LogChunk{StreamId, Data, Eof, Error}}`、`ovpv1.HubMessage_LogRequest{LogRequest}`、`ovpv1.HubMessage_LogCancel{LogCancel}`（Task 1）
  - `capability.ForSnapshot(kind) string`、`capability.LogsContainer`、`capability.KindContainers`（Task 1）
  - `validate.LogRequest(r *ovpv1.LogRequest) error`、`validate.MaxSnapshotBytes`（Task 2）
  - 测试用：`dockerapi.New(host)`、`(*dockerapi.Client).Logs(ctx, name, tail, follow) (io.ReadCloser, error)`、`dockertest.New(...)`、`dockertest.Container`、`dockertest.LogFrame`（Task 9）
- Produces（包 `deep "github.com/tsix2019/omniviewplus/agent/deep"`）：
  - `type Sender func(m *ovpv1.AgentMessage) bool`：把一条消息立即写到当前连接；不在线或写失败返回 `false`；必须可并发调用
  - `type LogBackend interface { Logs(ctx context.Context, name string, tail uint32, follow bool) (io.ReadCloser, error) }`（`*dockerapi.Client` 满足它）
  - `type Options struct { Collectors []collector.Collector; Send Sender; Clock clock.Clock; Logs LogBackend; ContainerLogs bool; Logger *slog.Logger }`
  - `func New(o Options) *Extension`（必须在 `collector.SetDeepOptions` 之后调用）
  - `func (e *Extension) Capabilities() []string`：每个 `SnapshotSupported()` 为真的采集器贡献 `snapshot.<kind>`；当 `ContainerLogs` 为真、`Logs` 非 `nil` 且 `containers` 采集器可用时追加 `logs.container`
  - `func (e *Extension) OnConnected()`：收到 `Welcome` 后调用；之后的第一次 `Tick` 会重发全部快照
  - `func (e *Extension) OnDisconnected()`：连接断开时调用；停止全部日志流
  - `func (e *Extension) HandleHub(m *ovpv1.HubMessage) bool`：处理 `LogRequest`、`LogCancel` 并返回 `true`；其他消息返回 `false`
  - `func (e *Extension) Tick()`：检查一遍快照并发送到期的；`func (e *Extension) Run(ctx context.Context)`：每 5 秒调用一次 `Tick`，直到 `ctx` 结束
  - `func SystemdLines(groupExists func(name string) bool) []string`、`func GroupExists(name string) bool`、`func CheckSystemdUnit(unit string) []string`
- 行为常量：快照检查周期 5 秒；同一种快照两次发送至少间隔 15 秒（保证不超过服务端每分钟 6 帧的限制）；内容变化即发；距上次发送满 10 分钟必发；采集端同时最多 4 个日志流；单帧最多 32KiB；同一流两帧至少间隔 100ms；单个流最长 30 分钟。

- [ ] **Step 1: 写快照与能力的失败测试**

Create `agent/deep/deep_test.go`:

```go
package deep

import (
	"context"
	"io"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/collector"
	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// fakeSnap is a collector that also publishes a snapshot.
type fakeSnap struct {
	kind      string
	supported bool
	mu        sync.Mutex
	data      []byte
}

func (f *fakeSnap) Name() string          { return f.kind }
func (f *fakeSnap) Unsupported() []string { return nil }
func (f *fakeSnap) Collect(_ context.Context, _ time.Duration, out []collector.Sample) ([]collector.Sample, error) {
	return out, nil
}
func (f *fakeSnap) SnapshotKind() string    { return f.kind }
func (f *fakeSnap) SnapshotSupported() bool { return f.supported }
func (f *fakeSnap) Snapshot() []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.data
}
func (f *fakeSnap) set(s string) {
	f.mu.Lock()
	f.data = []byte(s)
	f.mu.Unlock()
}

// plain is a collector without snapshots.
type plain struct{}

func (plain) Name() string          { return "host" }
func (plain) Unsupported() []string { return nil }
func (plain) Collect(_ context.Context, _ time.Duration, out []collector.Sample) ([]collector.Sample, error) {
	return out, nil
}

// sink records sent messages.
type sink struct {
	mu   sync.Mutex
	msgs []*ovpv1.AgentMessage
	fail bool
}

func (s *sink) send(m *ovpv1.AgentMessage) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return false
	}
	s.msgs = append(s.msgs, m)
	return true
}

func (s *sink) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.msgs)
}

func (s *sink) last() *ovpv1.AgentMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.msgs) == 0 {
		return nil
	}
	return s.msgs[len(s.msgs)-1]
}

func (s *sink) setFail(v bool) {
	s.mu.Lock()
	s.fail = v
	s.mu.Unlock()
}

// eventually spins (without sleeping) until step reports true.
func eventually(t *testing.T, step func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !step() {
		if time.Now().After(deadline) {
			t.Fatal("condition not reached within 5s")
		}
		runtime.Gosched()
	}
}

func testClock() *clock.Fake { return clock.NewFake(time.UnixMilli(1790000000000)) }

// logBackendFunc adapts a function to LogBackend.
type logBackendFunc func(ctx context.Context, name string, tail uint32, follow bool) (io.ReadCloser, error)

func (f logBackendFunc) Logs(ctx context.Context, name string, tail uint32, follow bool) (io.ReadCloser, error) {
	return f(ctx, name, tail, follow)
}

func TestCapabilities(t *testing.T) {
	containers := &fakeSnap{kind: "containers", supported: true}
	smart := &fakeSnap{kind: "smart", supported: false}
	pools := &fakeSnap{kind: "pools", supported: true}
	cs := []collector.Collector{plain{}, containers, smart, pools}
	backend := logBackendFunc(func(context.Context, string, uint32, bool) (io.ReadCloser, error) { return nil, context.Canceled })

	e := New(Options{Collectors: cs, Logs: backend, ContainerLogs: true, Clock: testClock()})
	want := []string{"snapshot.containers", "snapshot.pools", "logs.container"}
	if got := e.Capabilities(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Capabilities = %v, want %v", got, want)
	}

	e = New(Options{Collectors: cs, Logs: backend, ContainerLogs: false, Clock: testClock()})
	if got := e.Capabilities(); !reflect.DeepEqual(got, []string{"snapshot.containers", "snapshot.pools"}) {
		t.Fatalf("OVP_CONTAINER_LOGS=false must drop logs.container: %v", got)
	}

	e = New(Options{Collectors: cs, Logs: nil, ContainerLogs: true, Clock: testClock()})
	if got := e.Capabilities(); !reflect.DeepEqual(got, []string{"snapshot.containers", "snapshot.pools"}) {
		t.Fatalf("no backend must drop logs.container: %v", got)
	}

	containers.supported = false
	e = New(Options{Collectors: cs, Logs: backend, ContainerLogs: true, Clock: testClock()})
	if got := e.Capabilities(); !reflect.DeepEqual(got, []string{"snapshot.pools"}) {
		t.Fatalf("no container runtime must drop both: %v", got)
	}

	e = New(Options{Collectors: []collector.Collector{plain{}}, Clock: testClock()})
	if got := e.Capabilities(); got == nil || len(got) != 0 {
		t.Fatalf("Capabilities = %#v, want empty non-nil", got)
	}
}

func TestTickSendsOnChangeAndAtLeastEveryTenMinutes(t *testing.T) {
	clk, out := testClock(), &sink{}
	snap := &fakeSnap{kind: "containers", supported: true}
	e := New(Options{Collectors: []collector.Collector{snap}, Send: out.send, Clock: clk})

	snap.set(`{"total":1}`)
	e.Tick()
	if out.count() != 0 {
		t.Fatal("nothing may be sent before OnConnected")
	}
	e.OnConnected()
	e.Tick()
	if out.count() != 1 {
		t.Fatalf("first Tick after connect sent %d", out.count())
	}
	s := out.last().GetSnapshot()
	if s.GetKind() != "containers" || string(s.GetJson()) != `{"total":1}` {
		t.Fatalf("snapshot = %v", s)
	}

	clk.Advance(5 * time.Second)
	e.Tick()
	if out.count() != 1 {
		t.Fatal("unchanged snapshot was resent")
	}

	snap.set(`{"total":2}`)
	clk.Advance(5 * time.Second) // 10s since the last send: inside the minimum gap
	e.Tick()
	if out.count() != 1 {
		t.Fatal("changed snapshot was sent inside the 15s minimum gap")
	}
	clk.Advance(5 * time.Second) // 15s
	e.Tick()
	if out.count() != 2 || string(out.last().GetSnapshot().GetJson()) != `{"total":2}` {
		t.Fatalf("changed snapshot not sent after the gap (count=%d)", out.count())
	}

	clk.Advance(10*time.Minute - time.Second)
	e.Tick()
	if out.count() != 2 {
		t.Fatal("unchanged snapshot resent before 10 minutes")
	}
	clk.Advance(time.Second)
	e.Tick()
	if out.count() != 3 {
		t.Fatal("unchanged snapshot not resent after 10 minutes")
	}
}

func TestTickResendsAfterReconnectAndRetriesFailedSends(t *testing.T) {
	clk, out := testClock(), &sink{}
	snap := &fakeSnap{kind: "smart", supported: true}
	snap.set(`{"disks":[]}`)
	e := New(Options{Collectors: []collector.Collector{snap}, Send: out.send, Clock: clk})
	e.OnConnected()

	out.setFail(true)
	e.Tick()
	out.setFail(false)
	e.Tick()
	if out.count() != 1 {
		t.Fatalf("a failed send must be retried on the next Tick (count=%d)", out.count())
	}

	e.OnDisconnected()
	e.Tick()
	if out.count() != 1 {
		t.Fatal("sent while disconnected")
	}
	e.OnConnected()
	e.Tick()
	if out.count() != 2 {
		t.Fatal("snapshot not resent after reconnect")
	}
}

func TestTickSkipsMissingUnsupportedAndOversized(t *testing.T) {
	clk, out := testClock(), &sink{}
	none := &fakeSnap{kind: "pools", supported: true} // no data yet
	unsup := &fakeSnap{kind: "smart", supported: false}
	unsup.set(`{"disks":[]}`)
	big := &fakeSnap{kind: "containers", supported: true}
	big.set(`{"x":"` + strings.Repeat("a", validate.MaxSnapshotBytes) + `"}`)
	e := New(Options{Collectors: []collector.Collector{none, unsup, big}, Send: out.send, Clock: clk})
	e.OnConnected()
	e.Tick()
	if out.count() != 0 {
		t.Fatalf("sent %d snapshots, want 0", out.count())
	}
}

func TestRunTicksEveryFiveSeconds(t *testing.T) {
	clk, out := testClock(), &sink{}
	snap := &fakeSnap{kind: "services", supported: true}
	snap.set(`{"failed_units":[]}`)
	e := New(Options{Collectors: []collector.Collector{snap}, Send: out.send, Clock: clk})
	e.OnConnected()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.Run(ctx); close(done) }()
	eventually(t, func() bool {
		clk.Advance(5 * time.Second)
		return out.count() >= 1
	})
	cancel()
	<-done
}

func TestHandleHub(t *testing.T) {
	out := &sink{}
	e := New(Options{Collectors: []collector.Collector{plain{}}, Send: out.send, Clock: testClock()})
	if e.HandleHub(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_SetRate{SetRate: &ovpv1.SetRate{IntervalSec: 1}}}) {
		t.Fatal("SetRate must be left to the core loop")
	}
	// Logs are not available in this extension: the request is answered with an error.
	req := &ovpv1.HubMessage{Body: &ovpv1.HubMessage_LogRequest{LogRequest: &ovpv1.LogRequest{StreamId: 4, Source: "container", Name: "web"}}}
	if !e.HandleHub(req) {
		t.Fatal("LogRequest must be consumed")
	}
	c := out.last().GetLogChunk()
	if c.GetStreamId() != 4 || !c.GetEof() || c.GetError() != "container logs are disabled" {
		t.Fatalf("chunk = %v", c)
	}
	if !e.HandleHub(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_LogCancel{LogCancel: &ovpv1.LogCancel{StreamId: 4}}}) {
		t.Fatal("LogCancel must be consumed")
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./agent/deep/`
Expected: FAIL，`undefined: New`。

- [ ] **Step 3: 实现 `tracker.go`**

Create `agent/deep/tracker.go`:

```go
package deep

import (
	"crypto/sha256"
	"sync"
	"time"
)

const (
	snapshotTick   = 5 * time.Second
	snapshotMinGap = 15 * time.Second // keeps well below the hub's 6 frames/minute per kind
	snapshotMaxAge = 10 * time.Minute
)

type sentState struct {
	sum [sha256.Size]byte
	at  time.Time
}

// tracker decides when a snapshot has to be (re)sent: when it was never
// sent on this connection, when its content changed, and at least every
// snapshotMaxAge.
type tracker struct {
	mu   sync.Mutex
	sent map[string]sentState
}

func newTracker() *tracker { return &tracker{sent: map[string]sentState{}} }

func (t *tracker) due(kind string, data []byte, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	s, ok := t.sent[kind]
	if !ok {
		return true
	}
	age := now.Sub(s.at)
	if age >= snapshotMaxAge {
		return true
	}
	return age >= snapshotMinGap && sha256.Sum256(data) != s.sum
}

func (t *tracker) mark(kind string, data []byte, now time.Time) {
	t.mu.Lock()
	t.sent[kind] = sentState{sum: sha256.Sum256(data), at: now}
	t.mu.Unlock()
}

// reset forgets everything so all snapshots are sent again (new connection).
func (t *tracker) reset() {
	t.mu.Lock()
	t.sent = map[string]sentState{}
	t.mu.Unlock()
}
```

- [ ] **Step 4: 写日志流的失败测试**

Create `agent/deep/logs_test.go`:

```go
package deep

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/dockerapi"
	"github.com/tsix2019/omniviewplus/agent/dockerapi/dockertest"
	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// pipeBackend hands out one io.Pipe per stream; tests write log data into it.
type pipeBackend struct {
	mu      sync.Mutex
	writers map[string]*io.PipeWriter
	args    map[string][2]uint32 // name → {tail, follow}
	err     error
}

func newPipeBackend() *pipeBackend {
	return &pipeBackend{writers: map[string]*io.PipeWriter{}, args: map[string][2]uint32{}}
}

func (p *pipeBackend) Logs(ctx context.Context, name string, tail uint32, follow bool) (io.ReadCloser, error) {
	if p.err != nil {
		return nil, p.err
	}
	r, w := io.Pipe()
	f := uint32(0)
	if follow {
		f = 1
	}
	p.mu.Lock()
	p.writers[name] = w
	p.args[name] = [2]uint32{tail, f}
	p.mu.Unlock()
	return r, nil
}

// writer waits until the stream for name has been opened.
func (p *pipeBackend) writer(t *testing.T, name string) *io.PipeWriter {
	t.Helper()
	var w *io.PipeWriter
	eventually(t, func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		w = p.writers[name]
		return w != nil
	})
	return w
}

// chanSink delivers sent messages on a channel.
type chanSink struct {
	ch chan *ovpv1.AgentMessage
	ok bool
}

func newChanSink() *chanSink { return &chanSink{ch: make(chan *ovpv1.AgentMessage, 256), ok: true} }

func (s *chanSink) send(m *ovpv1.AgentMessage) bool {
	if !s.ok {
		return false
	}
	s.ch <- m
	return true
}

func (s *chanSink) next(t *testing.T) *ovpv1.LogChunk {
	t.Helper()
	select {
	case m := <-s.ch:
		return m.GetLogChunk()
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for a log chunk")
		return nil
	}
}

func request(id uint64, name string) *ovpv1.LogRequest {
	return &ovpv1.LogRequest{StreamId: id, Source: "container", Name: name, Tail: 10, Follow: true}
}

func newTestManager(b LogBackend, s *chanSink, clk clock.Clock) *logManager {
	m := newLogManager(b, s.send, clk)
	m.minGap = 0
	return m
}

func TestLogStreamForwardsChunksAndEOF(t *testing.T) {
	b, s := newPipeBackend(), newChanSink()
	m := newTestManager(b, s, testClock())
	m.start(request(5, "web"))
	w := b.writer(t, "web")
	if got := b.args["web"]; got != [2]uint32{10, 1} {
		t.Fatalf("backend args = %v, want tail 10 follow true", got)
	}

	w.Write([]byte("hello\n"))
	c := s.next(t)
	if c.GetStreamId() != 5 || string(c.GetData()) != "hello\n" || c.GetEof() {
		t.Fatalf("chunk = %v", c)
	}
	w.Close() // the container's log stream ends
	c = s.next(t)
	if !c.GetEof() || c.GetError() != "" || len(c.GetData()) != 0 {
		t.Fatalf("eof chunk = %v", c)
	}
	m.wg.Wait()
	if m.active() != 0 {
		t.Fatal("stream not removed after EOF")
	}
}

func TestLogStreamCancelStopsReadingWithoutEOF(t *testing.T) {
	b, s := newPipeBackend(), newChanSink()
	m := newTestManager(b, s, testClock())
	m.start(request(5, "web"))
	w := b.writer(t, "web")
	w.Write([]byte("a"))
	s.next(t)

	m.cancel(5)
	m.wg.Wait()
	if _, err := w.Write([]byte("b")); err == nil {
		t.Fatal("the backend stream must be closed after cancel")
	}
	select {
	case msg := <-s.ch:
		t.Fatalf("unexpected message after cancel: %v", msg)
	default:
	}
	if m.active() != 0 {
		t.Fatal("stream not removed after cancel")
	}
}

func TestLogStreamErrorsAreReported(t *testing.T) {
	s := newChanSink()
	b := newPipeBackend()
	b.err = dockerapi.ErrNotFound
	m := newTestManager(b, s, testClock())
	m.start(request(7, "gone"))
	if c := s.next(t); !c.GetEof() || c.GetError() != dockerapi.ErrNotFound.Error() {
		t.Fatalf("chunk = %v", c)
	}

	m.start(&ovpv1.LogRequest{StreamId: 8, Source: "container", Name: "../etc"})
	if c := s.next(t); c.GetStreamId() != 8 || !c.GetEof() || c.GetError() != "invalid request" {
		t.Fatalf("chunk = %v", c)
	}
	m.wg.Wait()
}

func TestLogStreamLimitIsFour(t *testing.T) {
	b, s := newPipeBackend(), newChanSink()
	m := newTestManager(b, s, testClock())
	names := []string{"a", "b", "c", "d"}
	for i, n := range names {
		m.start(request(uint64(i+1), n))
	}
	m.start(request(9, "e"))
	if c := s.next(t); c.GetStreamId() != 9 || !c.GetEof() || c.GetError() != "too many streams" {
		t.Fatalf("chunk = %v", c)
	}
	if m.active() != 4 {
		t.Fatalf("active = %d, want 4", m.active())
	}
	m.cancelAll()
	m.wg.Wait()
	if m.active() != 0 {
		t.Fatal("cancelAll left streams behind")
	}
}

func TestLogStreamTimeLimit(t *testing.T) {
	b, s := newPipeBackend(), newChanSink()
	clk := testClock()
	m := newTestManager(b, s, clk)
	m.start(request(3, "web"))
	w := b.writer(t, "web")
	w.Write([]byte("x"))
	s.next(t)

	var c *ovpv1.LogChunk
	eventually(t, func() bool {
		clk.Advance(logMaxDuration)
		select {
		case msg := <-s.ch:
			c = msg.GetLogChunk()
			return true
		default:
			return false
		}
	})
	if !c.GetEof() || c.GetError() != "time limit reached" {
		t.Fatalf("chunk = %v", c)
	}
	m.wg.Wait()
}

func TestLogStreamStopsWhenSendFails(t *testing.T) {
	b, s := newPipeBackend(), newChanSink()
	s.ok = false // offline
	m := newTestManager(b, s, testClock())
	m.start(request(3, "web"))
	w := b.writer(t, "web")
	w.Write([]byte("x"))
	m.wg.Wait()
	if _, err := w.Write([]byte("y")); err == nil {
		t.Fatal("the backend stream must be closed once sending fails")
	}
}

func TestLogStreamSplitsLargeReads(t *testing.T) {
	b, s := newPipeBackend(), newChanSink()
	m := newTestManager(b, s, testClock())
	m.start(request(3, "web"))
	w := b.writer(t, "web")
	payload := bytes.Repeat([]byte("0123456789abcdef"), 100000/16*2) // 200000 bytes
	go func() {
		w.Write(payload)
		w.Close()
	}()
	var got []byte
	for {
		c := s.next(t)
		if len(c.GetData()) > logChunkBytes {
			t.Fatalf("chunk of %d bytes exceeds %d", len(c.GetData()), logChunkBytes)
		}
		got = append(got, c.GetData()...)
		if c.GetEof() {
			break
		}
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("payload corrupted: got %d bytes, want %d", len(got), len(payload))
	}
	m.wg.Wait()
}

func TestLogStreamPacing(t *testing.T) {
	b, s := newPipeBackend(), newChanSink()
	clk := testClock()
	m := newLogManager(b, s.send, clk) // default 100ms gap
	m.start(request(3, "web"))
	w := b.writer(t, "web")
	w.Write([]byte("a"))
	s.next(t)
	w.Write([]byte("b")) // read immediately, but held back until 100ms have passed
	select {
	case msg := <-s.ch:
		t.Fatalf("second chunk sent without waiting: %v", msg)
	default:
	}
	var c *ovpv1.LogChunk
	eventually(t, func() bool {
		clk.Advance(logMinGap)
		select {
		case msg := <-s.ch:
			c = msg.GetLogChunk()
			return true
		default:
			return false
		}
	})
	if string(c.GetData()) != "b" {
		t.Fatalf("chunk = %v", c)
	}
	m.cancelAll()
	m.wg.Wait()
}

// End to end against the fake Docker daemon: frames are demultiplexed.
func TestLogStreamWithDockerFake(t *testing.T) {
	f := dockertest.New(&dockertest.Container{
		ID: "abc", Name: "web", Image: "nginx", State: "running",
		Logs: []dockertest.LogFrame{{Stream: 1, Data: "hello\n"}, {Stream: 2, Data: "oops\n"}, {Stream: 1, Data: "world\n"}},
	})
	defer f.Close()
	cli, err := dockerapi.New(f.Host())
	if err != nil {
		t.Fatal(err)
	}
	s := newChanSink()
	m := newTestManager(cli, s, testClock())
	m.start(&ovpv1.LogRequest{StreamId: 1, Source: "container", Name: "web", Tail: 100, Follow: false})
	var got []byte
	for {
		c := s.next(t)
		got = append(got, c.GetData()...)
		if c.GetEof() {
			if c.GetError() != "" {
				t.Fatalf("error = %q", c.GetError())
			}
			break
		}
	}
	if string(got) != "hello\noops\nworld\n" {
		t.Fatalf("logs = %q", got)
	}
	m.wg.Wait()
}

func TestErrText(t *testing.T) {
	if got := errText(errors.New("short")); got != "short" {
		t.Fatalf("got %q", got)
	}
	long := errors.New(string(bytes.Repeat([]byte("e"), 500)))
	if got := errText(long); len(got) != 200 {
		t.Fatalf("len = %d, want 200", len(got))
	}
}
```

- [ ] **Step 5: 实现 `logs.go`**

Create `agent/deep/logs.go`:

```go
package deep

import (
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

const (
	maxLogStreams  = 4
	logChunkBytes  = 32 << 10
	logMinGap      = 100 * time.Millisecond // at most 10 chunks/second per stream (hub limit: 20)
	logMaxDuration = 30 * time.Minute
)

// LogBackend opens a container's log stream as plain bytes.
// *dockerapi.Client implements it.
type LogBackend interface {
	Logs(ctx context.Context, name string, tail uint32, follow bool) (io.ReadCloser, error)
}

// logManager runs the log streams requested by the hub. Nothing is buffered
// or written to disk: what is read is forwarded.
type logManager struct {
	backend LogBackend
	send    Sender
	clk     clock.Clock
	minGap  time.Duration

	mu      sync.Mutex
	streams map[uint64]context.CancelFunc
	wg      sync.WaitGroup
}

func newLogManager(b LogBackend, send Sender, clk clock.Clock) *logManager {
	return &logManager{backend: b, send: send, clk: clk, minGap: logMinGap, streams: map[uint64]context.CancelFunc{}}
}

func errText(err error) string {
	s := err.Error()
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

func sendEOF(send Sender, id uint64, msg string) {
	send(&ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_LogChunk{
		LogChunk: &ovpv1.LogChunk{StreamId: id, Eof: true, Error: msg},
	}})
}

func (m *logManager) active() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.streams)
}

func (m *logManager) start(req *ovpv1.LogRequest) {
	if err := validate.LogRequest(req); err != nil {
		if req.GetStreamId() != 0 {
			sendEOF(m.send, req.GetStreamId(), "invalid request")
		}
		return
	}
	m.mu.Lock()
	if _, dup := m.streams[req.StreamId]; dup {
		m.mu.Unlock()
		return
	}
	if len(m.streams) >= maxLogStreams {
		m.mu.Unlock()
		sendEOF(m.send, req.StreamId, "too many streams")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.streams[req.StreamId] = cancel
	m.wg.Add(1)
	m.mu.Unlock()
	go m.pump(ctx, req)
}

// cancel stops one stream; the pump removes it from the table.
func (m *logManager) cancel(id uint64) {
	m.mu.Lock()
	cancel := m.streams[id]
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (m *logManager) cancelAll() {
	m.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(m.streams))
	for _, c := range m.streams {
		cancels = append(cancels, c)
	}
	m.mu.Unlock()
	for _, c := range cancels {
		c()
	}
}

func (m *logManager) forget(id uint64) {
	m.mu.Lock()
	if cancel := m.streams[id]; cancel != nil {
		cancel()
		delete(m.streams, id)
	}
	m.mu.Unlock()
}

func (m *logManager) pump(ctx context.Context, req *ovpv1.LogRequest) {
	id := req.StreamId
	defer m.wg.Done()
	defer m.forget(id)

	rc, err := m.backend.Logs(ctx, req.Name, req.Tail, req.Follow)
	if err != nil {
		if ctx.Err() == nil {
			sendEOF(m.send, id, errText(err))
		}
		return
	}
	defer rc.Close()

	// Closing the stream unblocks Read on cancellation and at the time limit.
	var timedOut atomic.Bool
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		select {
		case <-m.clk.After(logMaxDuration):
			timedOut.Store(true)
			rc.Close()
		case <-ctx.Done():
			rc.Close()
		case <-stop:
		}
	}()

	buf := make([]byte, logChunkBytes)
	var last time.Time
	sent := false
	for {
		n, err := rc.Read(buf)
		if n > 0 {
			if sent && m.minGap > 0 {
				if wait := m.minGap - m.clk.Now().Sub(last); wait > 0 {
					select {
					case <-m.clk.After(wait):
					case <-ctx.Done():
						return
					}
				}
			}
			data := append([]byte(nil), buf[:n]...)
			ok := m.send(&ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_LogChunk{
				LogChunk: &ovpv1.LogChunk{StreamId: id, Data: data},
			}})
			if !ok {
				return // connection lost; the hub side is gone too
			}
			sent, last = true, m.clk.Now()
		}
		if err != nil {
			switch {
			case ctx.Err() != nil:
				// Cancelled by the hub or by a disconnect: nobody is listening.
			case timedOut.Load():
				sendEOF(m.send, id, "time limit reached")
			case errors.Is(err, io.EOF):
				sendEOF(m.send, id, "")
			default:
				sendEOF(m.send, id, errText(err))
			}
			return
		}
	}
}
```

- [ ] **Step 6: 实现 `deep.go`**

Create `agent/deep/deep.go`:

```go
// Package deep hosts the v0.2 agent features that are not plain collectors:
// sending state snapshots and streaming container logs on request.
package deep

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"

	"github.com/tsix2019/omniviewplus/agent/collector"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/capability"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// Sender writes one message to the live connection right away. It returns
// false when the agent is offline. It must be safe for concurrent use.
type Sender func(m *ovpv1.AgentMessage) bool

type Options struct {
	Collectors    []collector.Collector // the enabled collectors
	Send          Sender
	Clock         clock.Clock
	Logs          LogBackend // nil: container logs unavailable in this build
	ContainerLogs bool       // OVP_CONTAINER_LOGS
	Logger        *slog.Logger
}

type Extension struct {
	send  Sender
	clk   clock.Clock
	log   *slog.Logger
	snaps []collector.Snapshotter
	tr    *tracker
	logs  *logManager // nil when log streaming is off

	connected atomic.Bool
	warned    sync.Map // kind → struct{}: oversized snapshot already logged
}

// New must be called after collector.SetDeepOptions: it asks the collectors
// whether they are supported, which triggers their one-time detection.
func New(o Options) *Extension {
	if o.Clock == nil {
		o.Clock = clock.Real()
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if o.Send == nil {
		o.Send = func(*ovpv1.AgentMessage) bool { return false }
	}
	e := &Extension{send: o.Send, clk: o.Clock, log: o.Logger, tr: newTracker()}
	containers := false
	for _, c := range o.Collectors {
		s, ok := c.(collector.Snapshotter)
		if !ok {
			continue
		}
		e.snaps = append(e.snaps, s)
		if s.SnapshotKind() == capability.KindContainers && s.SnapshotSupported() {
			containers = true
		}
	}
	if o.ContainerLogs && o.Logs != nil && containers {
		e.logs = newLogManager(o.Logs, o.Send, o.Clock)
	}
	return e
}

// Capabilities is the list for Hello.capabilities. Never nil.
func (e *Extension) Capabilities() []string {
	out := []string{}
	for _, s := range e.snaps {
		if s.SnapshotSupported() {
			out = append(out, capability.ForSnapshot(s.SnapshotKind()))
		}
	}
	if e.logs != nil {
		out = append(out, capability.LogsContainer)
	}
	return out
}

// OnConnected is called once Welcome has been received.
func (e *Extension) OnConnected() {
	e.tr.reset()
	e.connected.Store(true)
}

// OnDisconnected is called when the connection is lost.
func (e *Extension) OnDisconnected() {
	e.connected.Store(false)
	if e.logs != nil {
		e.logs.cancelAll()
	}
}

// HandleHub consumes LogRequest and LogCancel. Other messages are left to
// the core loop (it returns false).
func (e *Extension) HandleHub(m *ovpv1.HubMessage) bool {
	switch b := m.GetBody().(type) {
	case *ovpv1.HubMessage_LogRequest:
		if e.logs == nil {
			if id := b.LogRequest.GetStreamId(); id != 0 {
				sendEOF(e.send, id, "container logs are disabled")
			}
			return true
		}
		e.logs.start(b.LogRequest)
		return true
	case *ovpv1.HubMessage_LogCancel:
		if e.logs != nil {
			e.logs.cancel(b.LogCancel.GetStreamId())
		}
		return true
	}
	return false
}

// Tick sends every snapshot that is due.
func (e *Extension) Tick() {
	if !e.connected.Load() {
		return
	}
	now := e.clk.Now()
	for _, s := range e.snaps {
		if !s.SnapshotSupported() {
			continue
		}
		data := s.Snapshot()
		if len(data) == 0 {
			continue
		}
		kind := s.SnapshotKind()
		if len(data) > validate.MaxSnapshotBytes {
			if _, seen := e.warned.LoadOrStore(kind, struct{}{}); !seen {
				e.log.Warn("snapshot too large, not sent", "kind", kind, "bytes", len(data))
			}
			continue
		}
		if !e.tr.due(kind, data, now) {
			continue
		}
		ok := e.send(&ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Snapshot{
			Snapshot: &ovpv1.Snapshot{Kind: kind, Json: data},
		}})
		if ok {
			e.tr.mark(kind, data, now)
		}
	}
}

// Run calls Tick every 5 seconds until ctx is done.
func (e *Extension) Run(ctx context.Context) {
	tk := e.clk.NewTicker(snapshotTick)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			if e.logs != nil {
				e.logs.cancelAll()
			}
			return
		case <-tk.C():
			e.Tick()
		}
	}
}
```

- [ ] **Step 7: 运行快照与日志测试**

Run: `go test ./agent/deep/ -v -run 'TestCapabilities|TestTick|TestRun|TestHandleHub|TestLogStream|TestErrText'`
Expected: 全部 PASS（`TestCapabilities`、`TestTickSendsOnChangeAndAtLeastEveryTenMinutes`、`TestTickResendsAfterReconnectAndRetriesFailedSends`、`TestTickSkipsMissingUnsupportedAndOversized`、`TestRunTicksEveryFiveSeconds`、`TestHandleHub`、九个 `TestLogStream*`、`TestErrText`）。

Run: `go test -race ./agent/deep/`
Expected: `ok`，没有 `DATA RACE`（Windows 上 `-race` 需要 CGO；没有 C 编译器时在 Linux/macOS 或 CI 上跑这一条）。

- [ ] **Step 8: 写 systemd 辅助函数的失败测试**

Create `agent/deep/systemd_test.go`:

```go
package deep

import (
	"reflect"
	"strings"
	"testing"
)

func TestSystemdLines(t *testing.T) {
	all := func(string) bool { return true }
	none := func(string) bool { return false }
	onlyDisk := func(g string) bool { return g == "disk" }

	if got := SystemdLines(all); !reflect.DeepEqual(got, []string{
		"AmbientCapabilities=CAP_SYS_RAWIO", "SupplementaryGroups=docker disk",
	}) {
		t.Errorf("all groups: %v", got)
	}
	if got := SystemdLines(none); !reflect.DeepEqual(got, []string{"AmbientCapabilities=CAP_SYS_RAWIO"}) {
		t.Errorf("no groups: %v", got)
	}
	if got := SystemdLines(onlyDisk); !reflect.DeepEqual(got, []string{
		"AmbientCapabilities=CAP_SYS_RAWIO", "SupplementaryGroups=disk",
	}) {
		t.Errorf("only disk: %v", got)
	}
}

const goodUnit = `[Unit]
Description=OmniViewPlus agent

[Service]
User=ovp-agent
ExecStart=/opt/ovp-agent/ovp-agent run
NoNewPrivileges=true
ProtectSystem=strict
ReadWritePaths=/opt/ovp-agent
CapabilityBoundingSet=CAP_SYS_RAWIO
AmbientCapabilities=CAP_SYS_RAWIO
SupplementaryGroups=docker disk
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX AF_NETLINK
`

func TestCheckSystemdUnit(t *testing.T) {
	if p := CheckSystemdUnit(goodUnit); len(p) != 0 {
		t.Fatalf("good unit reported problems: %v", p)
	}
	cases := map[string]string{
		"missing ambient capability": strings.Replace(goodUnit, "AmbientCapabilities=CAP_SYS_RAWIO\n", "", 1),
		"empty bounding set":         strings.Replace(goodUnit, "CapabilityBoundingSet=CAP_SYS_RAWIO", "CapabilityBoundingSet=", 1),
		"private devices":            goodUnit + "PrivateDevices=true\n",
		"private users":              goodUnit + "PrivateUsers=yes\n",
		"no unix sockets":            strings.Replace(goodUnit, " AF_UNIX", "", 1),
		"closed device policy":       goodUnit + "DevicePolicy=closed\n",
	}
	for name, unit := range cases {
		if p := CheckSystemdUnit(unit); len(p) != 1 {
			t.Errorf("%s: problems = %v, want exactly one", name, p)
		}
	}
	// No CapabilityBoundingSet and no RestrictAddressFamilies at all is fine.
	minimal := "[Service]\nAmbientCapabilities=CAP_SYS_RAWIO\n"
	if p := CheckSystemdUnit(minimal); len(p) != 0 {
		t.Errorf("minimal unit: %v", p)
	}
	// An explicit device allow-list for block devices makes a closed policy acceptable.
	allowed := goodUnit + "DevicePolicy=closed\nDeviceAllow=block-sd rw\nDeviceAllow=char-nvme rw\n"
	if p := CheckSystemdUnit(allowed); len(p) != 0 {
		t.Errorf("device allow-list: %v", p)
	}
}
```

- [ ] **Step 9: 运行，确认失败**

Run: `go test ./agent/deep/ -run 'Systemd'`
Expected: FAIL，`undefined: SystemdLines`。

- [ ] **Step 10: 实现 `systemd.go`**

Create `agent/deep/systemd.go`:

```go
package deep

import (
	"os/user"
	"strings"
)

// SystemdLines returns the lines to add to the [Service] section of the
// agent's unit so the dedicated user can read SMART data and reach the
// container runtime socket. Groups are only listed when they exist, because
// systemd refuses to start a unit that names an unknown group.
func SystemdLines(groupExists func(name string) bool) []string {
	lines := []string{"AmbientCapabilities=CAP_SYS_RAWIO"}
	var groups []string
	for _, g := range []string{"docker", "disk"} {
		if groupExists(g) {
			groups = append(groups, g)
		}
	}
	if len(groups) > 0 {
		lines = append(lines, "SupplementaryGroups="+strings.Join(groups, " "))
	}
	return lines
}

// GroupExists reports whether a system group exists.
func GroupExists(name string) bool {
	_, err := user.LookupGroup(name)
	return err == nil
}

func truthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "yes", "true", "on":
		return true
	}
	return false
}

// CheckSystemdUnit inspects a rendered unit file and reports hardening
// directives that would silently break the v0.2 collectors. An empty result
// means the unit is compatible.
func CheckSystemdUnit(unit string) []string {
	values := map[string][]string{}
	for _, line := range strings.Split(unit, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "[") {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			values[k] = append(values[k], strings.TrimSpace(v))
		}
	}
	contains := func(key, word string) bool {
		for _, v := range values[key] {
			if strings.Contains(v, word) {
				return true
			}
		}
		return false
	}
	any := func(key string, pred func(string) bool) bool {
		for _, v := range values[key] {
			if pred(v) {
				return true
			}
		}
		return false
	}

	var problems []string
	if !contains("AmbientCapabilities", "CAP_SYS_RAWIO") {
		problems = append(problems, "AmbientCapabilities must include CAP_SYS_RAWIO (SMART)")
	}
	if len(values["CapabilityBoundingSet"]) > 0 && !contains("CapabilityBoundingSet", "CAP_SYS_RAWIO") &&
		!any("CapabilityBoundingSet", func(v string) bool { return strings.HasPrefix(v, "~") }) {
		problems = append(problems, "CapabilityBoundingSet must include CAP_SYS_RAWIO")
	}
	if any("PrivateDevices", truthy) {
		problems = append(problems, "PrivateDevices hides the disks smartctl has to open")
	}
	if any("PrivateUsers", truthy) {
		problems = append(problems, "PrivateUsers removes the capabilities the agent needs")
	}
	if len(values["RestrictAddressFamilies"]) > 0 && !contains("RestrictAddressFamilies", "AF_UNIX") &&
		!any("RestrictAddressFamilies", func(v string) bool { return strings.HasPrefix(v, "~") }) {
		problems = append(problems, "RestrictAddressFamilies must include AF_UNIX (container runtime socket)")
	}
	strict := any("DevicePolicy", func(v string) bool { return v == "closed" || v == "strict" })
	if strict && !contains("DeviceAllow", "block-") {
		problems = append(problems, "DevicePolicy closes block devices; add DeviceAllow for the disks or drop it")
	}
	return problems
}
```

- [ ] **Step 11: 运行全部测试并提交**

Run: `go test ./agent/deep/ -v -run Systemd && go test ./agent/deep/`
Expected: `TestSystemdLines`、`TestCheckSystemdUnit` PASS；整个包 `ok`。

```bash
git add agent/deep
git commit -m "feat(agent): add snapshot sender and container log streaming extension"
```

---

### Task 14: 采集端接入（配置项、连接循环、systemd 单元、diagnose）

本任务把 Task 3–13 的成果接进第 1 期的采集端程序。新逻辑全部放在新文件里并带测试；对第 1 期文件的改动只有下面「接入点」表里的几行。接入点的具体位置取自 Task 0 的「接缝记录」表（S2–S6）。**如果某个接缝的实际形态与表中「前提」不符，停下来修订本任务，不要硬套。**

**Files:**
- Create: `agent/cmd/ovp-agent/deep.go`
- Create: `agent/cmd/ovp-agent/deep_full.go`
- Create: `agent/cmd/ovp-agent/deep_other.go`
- Create: `agent/cmd/ovp-agent/deep_test.go`
- Modify: 采集端配置结构体、加载函数及其测试（接缝 S2）
- Modify: `agent/cmd/ovp-agent/run.go` 的 `buildHello` 与 `serve`（S3）、`agent/transport` 的客户端文件（`Options`、`Client`、`handleEvent`、`handleHub`、`afterFailure`，S4）、systemd 单元模板及其测试（S5）、diagnose（S6）
- Create: `agent/transport/extension.go`、`agent/transport/extension_test.go`

**Interfaces:**
- Consumes：
  - `collector.SetDeepOptions(o collector.DeepOptions)`，`collector.DeepOptions{ Runner execx.Runner; Clock clock.Clock; SysRoot, ProcRoot string; DockerHost string; Smartctl string; Inline bool }`（Task 4；空字段取默认值）
  - `collector.Enabled(spec string) []collector.Collector`（第 1 期）
  - `execx.Default() execx.Runner`（Task 3）
  - `dockerapi.New(host string) (*dockerapi.Client, error)`（Task 9；`*Client` 有方法 `Logs(ctx, name string, tail uint32, follow bool) (io.ReadCloser, error)`）
  - `deep.New(o deep.Options) *deep.Extension`、`deep.Options{ Collectors; Send deep.Sender; Clock; Logs deep.LogBackend; ContainerLogs bool; Logger *slog.Logger }`、`(*Extension).Capabilities() []string`、`OnConnected()`、`OnDisconnected()`、`HandleHub(m *ovpv1.HubMessage) bool`、`Run(ctx)`、`Tick()`；`deep.SystemdLines(groupExists func(string) bool) []string`、`deep.GroupExists(name string) bool`、`deep.CheckSystemdUnit(unit string) []string`（Task 13）
- Produces：
  - 采集端配置新增三项（下表）；配置结构体新增字段 `DockerHost string`、`Smartctl string`、`ContainerLogs bool`
  - `agent/cmd/ovp-agent`（包 `main`）内部：`type deepSettings struct { DockerHost, Smartctl string; ContainerLogs, Inline bool }`、`func setupDeep(s deepSettings, clk clock.Clock)`、`func newExtension(s deepSettings, enabled []collector.Collector, send deep.Sender, clk clock.Clock, log *slog.Logger) *deep.Extension`、`func logBackend(host string) deep.LogBackend`
  - `agent/transport`：`Options` 新增 `OnConnected func()`、`OnDisconnected func()`、`HandleHub func(m *ovpv1.HubMessage) bool`；`func (c *Client) Send(m *ovpv1.AgentMessage) bool`（不阻塞；未收到 `Welcome`、已断开或循环忙时返回 `false`；不进断线缓冲队列）
  - `buildHello(ctx, cfg, unsupported, capabilities []string)`（多一个参数）
  - 运行时行为：`Hello.capabilities` 带上本机能力；连接建立后发送快照；响应 `LogRequest`/`LogCancel`

新配置项（优先级沿用第 1 期：命令行参数 > 环境变量 > 配置文件 > 默认值）：

| 环境变量 | 命令行参数 | 配置文件键 | 类型 | 默认值 | 含义 |
|---|---|---|---|---|---|
| `OVP_DOCKER_HOST` | `--docker-host` | `docker_host` | 字符串 | `unix:///var/run/docker.sock` | 容器运行时套接字；Podman 填它的兼容套接字，如 `unix:///run/podman/podman.sock` |
| `OVP_SMARTCTL` | `--smartctl` | `smartctl` | 字符串 | 空（在 `PATH` 中查找 `smartctl`） | `smartctl` 可执行文件的路径 |
| `OVP_CONTAINER_LOGS` | `--container-logs` | `container_logs` | 布尔 | `true` | 设为 `false` 时采集端不声明 `logs.container`，并拒绝日志请求 |

- [ ] **Step 1: 写 `newExtension` 的失败测试**

Create `agent/cmd/ovp-agent/deep_test.go`:

```go
package main

import (
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func TestNewExtensionWithoutCollectors(t *testing.T) {
	var sent []*ovpv1.AgentMessage
	send := func(m *ovpv1.AgentMessage) bool { sent = append(sent, m); return true }
	clk := clock.NewFake(time.UnixMilli(1790000000000))

	setupDeep(deepSettings{}, clk) // must accept the zero value
	ext := newExtension(deepSettings{ContainerLogs: true}, nil, send, clk, nil)

	if caps := ext.Capabilities(); caps == nil || len(caps) != 0 {
		t.Fatalf("Capabilities = %#v, want empty non-nil", caps)
	}
	// Without a containers collector, log requests are refused, not ignored.
	req := &ovpv1.HubMessage{Body: &ovpv1.HubMessage_LogRequest{
		LogRequest: &ovpv1.LogRequest{StreamId: 9, Source: "container", Name: "web"},
	}}
	if !ext.HandleHub(req) {
		t.Fatal("LogRequest must be consumed by the extension")
	}
	if len(sent) != 1 || !sent[0].GetLogChunk().GetEof() || sent[0].GetLogChunk().GetStreamId() != 9 {
		t.Fatalf("sent = %v", sent)
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./agent/cmd/ovp-agent/ -run TestNewExtension`
Expected: FAIL，`undefined: setupDeep`。

- [ ] **Step 3: 创建三个新文件**

Create `agent/cmd/ovp-agent/deep.go`:

```go
package main

import (
	"log/slog"

	"github.com/tsix2019/omniviewplus/agent/collector"
	"github.com/tsix2019/omniviewplus/agent/deep"
	"github.com/tsix2019/omniviewplus/agent/execx"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

const defaultDockerHost = "unix:///var/run/docker.sock"

// deepSettings carries the v0.2 configuration keys.
type deepSettings struct {
	DockerHost    string // OVP_DOCKER_HOST
	Smartctl      string // OVP_SMARTCTL
	ContainerLogs bool   // OVP_CONTAINER_LOGS
	Inline        bool   // diagnose: refresh slow collectors synchronously
}

// setupDeep configures the v0.2 collectors. It must run before the first
// call to any collector (Unsupported or Collect).
func setupDeep(s deepSettings, clk clock.Clock) {
	if s.DockerHost == "" {
		s.DockerHost = defaultDockerHost
	}
	collector.SetDeepOptions(collector.DeepOptions{
		Runner:     execx.Default(),
		Clock:      clk,
		DockerHost: s.DockerHost,
		Smartctl:   s.Smartctl,
		Inline:     s.Inline,
	})
}

// newExtension builds the snapshot/log extension. Call it after setupDeep.
func newExtension(s deepSettings, enabled []collector.Collector, send deep.Sender, clk clock.Clock, log *slog.Logger) *deep.Extension {
	if s.DockerHost == "" {
		s.DockerHost = defaultDockerHost
	}
	return deep.New(deep.Options{
		Collectors:    enabled,
		Send:          send,
		Clock:         clk,
		Logs:          logBackend(s.DockerHost),
		ContainerLogs: s.ContainerLogs,
		Logger:        log,
	})
}
```

Create `agent/cmd/ovp-agent/deep_full.go`:

```go
//go:build linux && !ovp_lite

package main

import (
	"github.com/tsix2019/omniviewplus/agent/deep"
	"github.com/tsix2019/omniviewplus/agent/dockerapi"
)

// logBackend returns the container log source, or nil when the configured
// host is unusable.
func logBackend(host string) deep.LogBackend {
	c, err := dockerapi.New(host)
	if err != nil {
		return nil // a nil interface, not a typed nil pointer
	}
	return c
}
```

Create `agent/cmd/ovp-agent/deep_other.go`:

```go
//go:build !linux || ovp_lite

package main

import "github.com/tsix2019/omniviewplus/agent/deep"

// Container logs are only available in the full Linux build.
func logBackend(string) deep.LogBackend { return nil }
```

- [ ] **Step 4: 运行测试**

Run: `go test ./agent/cmd/ovp-agent/ -run TestNewExtension && go test -tags ovp_lite ./agent/cmd/ovp-agent/ -run TestNewExtension`
Expected: 两次都是 `ok`。

- [ ] **Step 5: 增加三个配置项（接缝 S2）**

前提：配置结构体里已有一个字符串项（`public_ip_url`）和一个布尔项（`update_check`），各自有环境变量、命令行参数、配置文件键三种来源和表驱动测试。

1. 先写测试：在现有的配置表驱动测试里，仿照 `public_ip_url` 的全部用例为 `docker_host`、`smartctl` 各加一组，仿照 `update_check` 的全部用例为 `container_logs` 加一组。必须覆盖的断言：

| 场景 | 期望 |
|---|---|
| 什么都不设 | `DockerHost == "unix:///var/run/docker.sock"`、`Smartctl == ""`、`ContainerLogs == true` |
| `OVP_DOCKER_HOST=unix:///run/podman/podman.sock` | `DockerHost` 为该值 |
| 配置文件 `docker_host: tcp://127.0.0.1:2375`，同时 `OVP_DOCKER_HOST=unix:///a.sock` | `DockerHost == "unix:///a.sock"`（环境变量优先于文件） |
| `--docker-host unix:///b.sock`，同时 `OVP_DOCKER_HOST=unix:///a.sock` | `DockerHost == "unix:///b.sock"`（命令行优先） |
| `OVP_SMARTCTL=/usr/local/sbin/smartctl` | `Smartctl` 为该值 |
| `OVP_CONTAINER_LOGS=false` | `ContainerLogs == false` |
| 配置文件 `container_logs: false` | `ContainerLogs == false` |
| `OVP_CONTAINER_LOGS=maybe` | 加载返回错误（与 `update_check` 的非法值行为一致） |

2. Run: `go test ./agent/config/`，Expected: FAIL（字段不存在）。
3. 在配置结构体里加三个字段（名字必须是 `DockerHost`、`Smartctl`、`ContainerLogs`），在加载函数里仿照 `public_ip_url`/`update_check` 的写法接上三种来源和默认值。
4. Run: `go test ./agent/config/`，Expected: `ok`。

- [ ] **Step 6: 接入连接循环（接缝 S3、S4）**

第 1 期计划 2 的实际结构（Task 13、14、18）：`Hello` 只在 `agent/cmd/ovp-agent/run.go` 的 `buildHello(ctx, cfg, unsupported)` 里构造（S3），由 `serve` 在创建 `transport.Client` **之前**调用，`transport.New` 会克隆传入的 `Hello`，所以能力必须在 `transport.New` 之前写进 `Hello`；`ext` 在 `buildHello` 里不可见，因此改为由 `serve` 先建 `ext`，再把 `ext.Capabilities()` 作为参数传给 `buildHello`。连接循环在 `agent/transport`（S4）：`HubMessage` 的分发是 `(*Client).handleHub` 的 `switch`，`Welcome` 在它的第一个分支，断开统一走 `(*Client).afterFailure`；**第 1 期没有对外的立即发送函数**（`Hardware`、`NetInfo` 经内部事件 `evSend` 在循环里发送），所以本步骤给 `transport` 加一个 `Send` 方法和三个可选钩子。

6.1 先写传输层的失败测试。Create `agent/transport/extension_test.go`（沿用第 1 期 `fakehub_test.go` 的 `newHarness`、`fakeHub`、`recv`）：

```go
package transport

import (
	"testing"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func TestExtensionHooksAndSend(t *testing.T) {
	connected := make(chan struct{}, 4)
	disconnected := make(chan struct{}, 4)
	handled := make(chan *ovpv1.HubMessage, 4)
	h := newHarness(t, func(h *harness, o *Options) {
		o.Hello.Capabilities = []string{"snapshot.containers"}
		o.OnConnected = func() { connected <- struct{}{} }
		o.OnDisconnected = func() { disconnected <- struct{}{} }
		o.HandleHub = func(m *ovpv1.HubMessage) bool {
			if m.GetLogRequest() == nil {
				return false
			}
			handled <- m
			return true
		}
	})
	if h.c.Send(&ovpv1.AgentMessage{}) {
		t.Fatal("Send before Welcome must report false")
	}

	hc := h.hub.accept()
	hello := recv(t, hc.hellos, "Hello")
	if got := hello.GetCapabilities(); len(got) != 1 || got[0] != "snapshot.containers" {
		t.Fatalf("Hello.Capabilities = %v, want [snapshot.containers]", got)
	}
	hc.welcome("")
	recv(t, connected, "OnConnected")

	hc.send(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_LogRequest{
		LogRequest: &ovpv1.LogRequest{StreamId: 3, Source: "container", Name: "web"},
	}})
	if m := recv(t, handled, "HandleHub"); m.GetLogRequest().GetStreamId() != 3 {
		t.Fatalf("HandleHub got %v", m)
	}

	sent := &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Hardware{Hardware: &ovpv1.Hardware{Json: []byte(`{"hw":2}`)}}}
	if !h.c.Send(sent) {
		t.Fatal("Send after Welcome must report true")
	}
	// The Welcome also triggers the regular hardware inventory ({"hw":1}).
	for i := 0; ; i++ {
		hw := recv(t, hc.hardware, "the message passed to Send")
		if string(hw.GetJson()) == `{"hw":2}` {
			break
		}
		if i == 2 {
			t.Fatal("the message passed to Send never arrived")
		}
	}

	hc.drop()
	recv(t, disconnected, "OnDisconnected")
	if h.c.Send(sent) {
		t.Fatal("Send after a disconnect must report false")
	}
}
```

Run: `go test ./agent/transport/ -run TestExtensionHooksAndSend`
Expected: FAIL，编译错误 `o.OnConnected undefined`、`h.c.Send undefined`。

6.2 改 `agent/transport`（第 1 期计划 2 Task 13 建立、Task 14 改过的客户端文件；Task 14 已在其 import 块加入 `"sync/atomic"`。以 `grep -ln "func (c \*Client) handleHub" agent/transport/*.go` 找到它），只做下面五处追加：

（1）`type Options struct` 里，在 `OnUpgrade   func(u *ovpv1.Upgrade)` 之后加：

```go
	// v0.2 extension hooks, all optional. They run on the loop goroutine and
	// must not block. HandleHub returns true when it consumed the message.
	OnConnected    func()
	OnDisconnected func()
	HandleHub      func(m *ovpv1.HubMessage) bool
```

（2）`type Client struct` 里，在 Task 14 加的 `hookPong       func()                          // test hook` 之后加：

```go
	online atomic.Bool // mirrors ready for Send; written only by the loop
```

（3）`handleEvent` 的 `switch ev.kind` 里，在 `case evResult:` 分支（两行）之后加一个分支：

```go
	case evExtSend:
		c.handleExtSend(ctx, now, ev.out)
```

（4）`handleHub` 里，在 `switch b := m.GetBody().(type) {` 这一行**之前**加：

```go
	if c.o.HandleHub != nil && c.o.HandleHub(m) {
		return
	}
```

并在同一函数 `case *ovpv1.HubMessage_Welcome:` 分支里、`if c.o.OnWelcome != nil { c.o.OnWelcome(w) }` 这一块之后加：

```go
		c.online.Store(true)
		if c.o.OnConnected != nil {
			c.o.OnConnected()
		}
```

（5）把 `afterFailure` 整个替换为（多了 `online` 与 `OnDisconnected` 两处）：

```go
// afterFailure resets per-connection state and schedules the next dial.
func (c *Client) afterFailure(now time.Time, code websocket.StatusCode, err error) {
	c.ready = false
	c.online.Store(false)
	if c.o.OnDisconnected != nil {
		c.o.OnDisconnected()
	}
	c.gen++
	c.nextFlush, c.nextNetInfo = time.Time{}, time.Time{}
	c.welcomeDue, c.nextPing, c.pongDue = time.Time{}, time.Time{}, time.Time{}

	wait := c.retryDelay(code)
	c.nextDial = now.Add(wait)
	c.log.Warn("hub connection failed", "close_code", int(code), "err", err, "retry_in", wait)
	if c.hookDisconnect != nil {
		c.hookDisconnect(code)
	}
}
```

Create `agent/transport/extension.go`：

```go
package transport

import (
	"context"
	"time"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// evExtSend carries a message from Send to the loop. It is numbered apart
// from the core event kinds so the two lists cannot collide.
const evExtSend eventKind = 100

// Send writes m on the current connection once the hub has welcomed it. It
// is meant for messages that must not wait in the backfill queue (snapshots,
// log chunks). It reports false when the agent is offline, the loop has
// stopped or the loop's event queue is full. It never blocks, so the
// extension hooks may call it on the loop goroutine. Safe for concurrent use.
func (c *Client) Send(m *ovpv1.AgentMessage) bool {
	if !c.online.Load() {
		return false
	}
	select {
	case c.events <- event{kind: evExtSend, out: m}:
		return true
	case <-c.done:
		return false
	default:
		return false
	}
}

// handleExtSend writes a message posted by Send. It runs on the loop.
func (c *Client) handleExtSend(ctx context.Context, now time.Time, m *ovpv1.AgentMessage) {
	if !c.ready || c.conn == nil {
		return
	}
	if err := c.send(ctx, m); err != nil {
		c.disconnect(now, statusNone, err)
	}
}
```

Run: `go test -race ./agent/transport/`
Expected: `ok`（第 1 期计划 2 Task 12–14 的测试同样通过）。

6.3 改 `agent/cmd/ovp-agent/run.go`（第 1 期计划 2 Task 18）。把 `buildHello` 整个替换为（多了参数 `capabilities` 和字段 `Capabilities`）：

```go
// buildHello describes this agent to the hub.
func buildHello(ctx context.Context, cfg *config.Config, unsupported, capabilities []string) (*ovpv1.Hello, error) {
	hostname, _ := os.Hostname()
	platform, kernel := inventory.Platform(ctx)
	h := &ovpv1.Hello{
		Protocol:           ovpv1.ProtocolVersion,
		AgentVersion:       meta.Version,
		InstallType:        config.InstallType(os.Getenv),
		Hostname:           hostname,
		Os:                 runtime.GOOS,
		Arch:               runtime.GOARCH,
		Platform:           platform,
		Kernel:             kernel,
		UnsupportedMetrics: unsupported,
		Capabilities:       capabilities,
		NameHint:           cfg.Name,
	}
	if err := validate.Hello(h); err != nil {
		return nil, fmt.Errorf("cannot describe this host to the hub: %w", err)
	}
	return h, nil
}
```

再在 `serve` 里做三处改动（其余不动）：

（1）把

```go
	runner := collector.NewRunner(collector.Enabled(cfg.Collectors), clk, log)
	sched := probe.NewScheduler(allow, clk, log)
	hello, err := buildHello(ctx, cfg, runner.Unsupported())
	if err != nil {
		return fail(err)
	}
```

替换为（`setupDeep` 必须在第一次调用任何采集器——这里是 `runner.Unsupported()`——之前；`client` 提前声明，`ext` 的发送函数在客户端建好后才会被调用）：

```go
	ds := deepSettings{DockerHost: cfg.DockerHost, Smartctl: cfg.Smartctl, ContainerLogs: cfg.ContainerLogs}
	setupDeep(ds, clk)
	enabled := collector.Enabled(cfg.Collectors)
	runner := collector.NewRunner(enabled, clk, log)
	sched := probe.NewScheduler(allow, clk, log)
	var client *transport.Client
	ext := newExtension(ds, enabled, func(m *ovpv1.AgentMessage) bool {
		return client != nil && client.Send(m)
	}, clk, log)
	hello, err := buildHello(ctx, cfg, runner.Unsupported(), ext.Capabilities())
	if err != nil {
		return fail(err)
	}
```

（2）把随后的 `var ( … )` 块里的 `client      *transport.Client` 一行删掉（它已在上面声明），其余四行不变。

（3）在 `transport.Options{` 字面量里、`OnUpgrade: func(u *ovpv1.Upgrade) { … },` 之后加三行：

```go
		OnConnected:    ext.OnConnected,
		OnDisconnected: ext.OnDisconnected,
		HandleHub:      ext.HandleHub,
```

并在 `go sched.Run(ctx)` 之后加一行：

```go
	go ext.Run(ctx)
```

Run: `go build ./agent/... && go test ./agent/...`
Expected: 全部 `ok`。

- [ ] **Step 7: systemd 单元追加两行（接缝 S5）**

前提：有一个把单元文件渲染成字符串的函数和它的测试。

1. 在该测试里追加断言（`unit` 是渲染结果）：

```go
	if problems := deep.CheckSystemdUnit(unit); len(problems) != 0 {
		t.Fatalf("unit breaks the v0.2 collectors: %v", problems)
	}
	if !strings.Contains(unit, "\nAmbientCapabilities=CAP_SYS_RAWIO\n") {
		t.Fatal("unit lacks AmbientCapabilities=CAP_SYS_RAWIO")
	}
	// Self-update writes to the install directory; the v0.2 lines must not displace this.
	if !strings.Contains(unit, "\nReadWritePaths=/opt/ovp-agent\n") {
		t.Fatal("unit lost ReadWritePaths=/opt/ovp-agent")
	}
```

第 1 期把二进制装在 `/opt/ovp-agent/ovp-agent`（目录属主为 `ovp-agent` 用户，`/usr/local/bin/ovp-agent` 是指向它的符号链接），单元里的 `ReadWritePaths=/opt/ovp-agent` 是自更新所必需的。下面第 3 步只**追加**指令，不删除、不改写这一行，也不改 `ExecStart`。

2. Run: `go test ./agent/... -run <该测试名>`，Expected: FAIL，`AmbientCapabilities must include CAP_SYS_RAWIO (SMART)`。
3. 修改渲染函数：把 `strings.Join(deep.SystemdLines(deep.GroupExists), "\n")` 的结果插入 `[Service]` 段末尾（每行一条指令，后面保留换行）。如果模板里已有会被 `CheckSystemdUnit` 报告的加固指令，按报告逐条调整：`CapabilityBoundingSet` 加上 `CAP_SYS_RAWIO`；`RestrictAddressFamilies` 加上 `AF_UNIX`；删除 `PrivateDevices=true` 与 `PrivateUsers=true`；`DevicePolicy=closed` 改为删除该行。
4. Run: `go test ./agent/...`，Expected: `ok`。

`SupplementaryGroups` 只列出安装时已存在的组（systemd 拒绝启动引用了不存在的组的单元）。因此「先装采集端、后装 Docker」的机器需要重新执行一次 `ovp-agent install` 才能采到容器；这一点在 Task 19 的文档步骤里写明。

- [ ] **Step 8: diagnose（接缝 S6）**

在 diagnose 的实现里：

1. 调用任何采集器之前加 `setupDeep(deepSettings{DockerHost: cfg.DockerHost, Smartctl: cfg.Smartctl, ContainerLogs: cfg.ContainerLogs, Inline: true}, clk)`（`Inline: true` 让慢采集器在 `Collect` 里同步刷新，否则第一次 `Collect` 只会启动后台刷新、打印不出数据）。
2. 在现有输出之后追加能力列表：

```go
	ext := newExtension(ds, enabled, nil, clk, logger)
	fmt.Fprintf(out, "capabilities: %s\n", strings.Join(ext.Capabilities(), ", "))
```

（`ds` 是上一步的 `deepSettings` 值，`out` 是 diagnose 现有的输出目标。）

Run: `go build -o /tmp/ovp-agent ./agent/cmd/ovp-agent && /tmp/ovp-agent diagnose`
Expected: 输出里出现六个新采集器的段落；在装有 Docker 的 Linux 机器上 `containers` 段有 `container.state` 等样本，末行形如 `capabilities: snapshot.smart, snapshot.containers, snapshot.services, logs.container`（具体取决于本机）；在 Windows 上末行为 `capabilities: snapshot.smart`（装了 `smartctl` 时）或 `capabilities: `。

- [ ] **Step 9: 全量检查并提交**

Run: `go vet ./agent/... && go test ./agent/... && go test -tags ovp_lite ./agent/...`
Expected: 全部 `ok`。

```bash
git add agent
git commit -m "feat(agent): wire v0.2 collectors, snapshots and container logs into the agent"
```

---

### Task 15: 服务端存储（迁移 2、快照与能力的读写）

**Files:**
- Create: `hub/store/migrations/0002_v02.sql`
- Create: `hub/store/migration_0002_test.go`
- Create: `hub/store/snapshots.go`
- Create: `hub/store/snapshots_test.go`

迁移的形式（接缝 S7）：从版本 2 起，所有迁移都是嵌入的 SQL 文件 `hub/store/migrations/000N_<名字>.sql`，N 为结构版本；本计划的迁移 2 命名为 `0002_v02.sql`（计划 2、3 共用的迁移 3 是 `0003_v03.sql`）。第 1 期计划 3 的执行器用 `//go:embed migrations/*.sql` 收集文件，按文件名 `_` 之前的数字作为版本，因此**不需要改任何 Go 代码**，也没有「迁移列表」可改。不要创建 `migration_0002.go`。

**Interfaces:**
- Consumes（第 1 期计划 3，包 `store` 内部）：`func loadMigrations() ([]migration, error)`（按版本升序返回嵌入的 `migrations/NNNN_name.sql`，版本必须正好是 1..N）、`type migration struct { version int; name string; sql string }`；`migrate` 对每个迁移在一个事务里执行整段 SQL，成功后把 `PRAGMA user_version` 设为该迁移的版本。
- Consumes（第 1 期，包 `store`）：`Open(ctx context.Context, path string, clk clock.Clock) (*Store, error)`、`(*Store).Close() error`、`(*Store).Write(ctx, fn func(tx *sql.Tx) error) error`、`(*Store).Reader() *sql.DB`、`ErrNotFound`、`(*Store).CreateDevice(ctx, name, group, tokenHash, fingerprint string) (int64, error)`、`(*Store).SaveInventory(ctx, deviceID int64, kind string, json []byte) error`；迁移 1 的表结构（第 1 期规格 8.3）；SQLite 驱动名 `"sqlite"`（`modernc.org/sqlite`，`store` 包已导入）。
- Produces（包 `store`）：
  - 迁移 2：`device_inventory.kind` 允许 `hardware`、`netinfo`、`containers`、`smart`、`pools`、`services`；`devices` 新增列 `capabilities TEXT NOT NULL DEFAULT '[]'`
  - `func (s *Store) GetSnapshot(ctx context.Context, deviceID int64, kind string) (json []byte, updatedAt int64, err error)`：没有该行时返回 `ErrNotFound`；`updatedAt` 为 Unix 毫秒
  - `func (s *Store) SetDeviceCapabilities(ctx context.Context, id int64, caps []string) error`：设备不存在时返回 `ErrNotFound`
  - `func (s *Store) DeviceCapabilities(ctx context.Context, id int64) ([]string, error)`：永不返回 `nil` 切片；设备不存在时返回 `ErrNotFound`
  - 快照的写入沿用第 1 期的 `SaveInventory`（`kind` 为四种快照之一），不新增写方法

- [ ] **Step 1: 写迁移的失败测试**

Create `hub/store/migration_0002_test.go`:

```go
package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

// migration2SQL returns the embedded SQL of schema version 2
// (migrations/0002_v02.sql), as the migration runner would execute it.
func migration2SQL(t *testing.T) string {
	t.Helper()
	ms, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) < 2 {
		t.Fatalf("found %d migrations, want at least 2 (is migrations/0002_v02.sql there?)", len(ms))
	}
	if ms[1].version != 2 {
		t.Fatalf("second migration is %s with version %d, want version 2", ms[1].name, ms[1].version)
	}
	return ms[1].sql
}

// The parts of the version-1 schema that migration 2 touches (spec 8.3).
const v1Subset = `
CREATE TABLE devices (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  fingerprint TEXT NOT NULL DEFAULT '',
  grp TEXT NOT NULL DEFAULT '',
  note TEXT NOT NULL DEFAULT '',
  hostname TEXT NOT NULL DEFAULT '',
  os TEXT NOT NULL DEFAULT '', arch TEXT NOT NULL DEFAULT '',
  platform TEXT NOT NULL DEFAULT '', kernel TEXT NOT NULL DEFAULT '',
  agent_version TEXT NOT NULL DEFAULT '',
  install_type TEXT NOT NULL DEFAULT '',
  unsupported TEXT NOT NULL DEFAULT '[]',
  last_seen INTEGER NOT NULL DEFAULT 0,
  last_ip TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
);
CREATE TABLE device_inventory (
  device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK (kind IN ('hardware','netinfo')),
  json TEXT NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (device_id, kind)
);
INSERT INTO devices (id, name, token_hash, created_at) VALUES (1, 'nas', 'h1', 1000), (2, 'vps', 'h2', 2000);
INSERT INTO device_inventory (device_id, kind, json, updated_at) VALUES
  (1, 'hardware', '{"cpu":"x"}', 1111),
  (1, 'netinfo', '{"ipv4":"1.2.3.4"}', 2222);
`

func TestMigration0002KeepsDataAndWidensKinds(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "v1.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1) // PRAGMA foreign_keys is per connection
	if _, err := db.ExecContext(ctx, "PRAGMA foreign_keys = ON"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, v1Subset); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO device_inventory VALUES (1, 'containers', '{}', 1)`); err == nil {
		t.Fatal("precondition: version 1 must reject kind 'containers'")
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, migration2SQL(t)); err != nil {
		t.Fatalf("migration 2: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	// Existing rows survive.
	var js string
	var at int64
	if err := db.QueryRowContext(ctx,
		`SELECT json, updated_at FROM device_inventory WHERE device_id = 1 AND kind = 'hardware'`).Scan(&js, &at); err != nil {
		t.Fatal(err)
	}
	if js != `{"cpu":"x"}` || at != 1111 {
		t.Fatalf("hardware row = %q, %d", js, at)
	}
	var n int
	db.QueryRowContext(ctx, `SELECT count(*) FROM device_inventory`).Scan(&n)
	if n != 2 {
		t.Fatalf("rows = %d, want 2", n)
	}
	db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE name = 'device_inventory_new'`).Scan(&n)
	if n != 0 {
		t.Fatal("temporary table left behind")
	}

	// The four snapshot kinds are accepted, anything else is not.
	for _, kind := range []string{"containers", "smart", "pools", "services"} {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO device_inventory (device_id, kind, json, updated_at) VALUES (2, ?, '{}', 5)`, kind); err != nil {
			t.Errorf("kind %q rejected: %v", kind, err)
		}
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO device_inventory (device_id, kind, json, updated_at) VALUES (2, 'bogus', '{}', 5)`); err == nil {
		t.Error("kind 'bogus' accepted")
	}
	// The primary key still holds.
	if _, err := db.ExecContext(ctx,
		`INSERT INTO device_inventory (device_id, kind, json, updated_at) VALUES (1, 'hardware', '{}', 5)`); err == nil {
		t.Error("duplicate (device_id, kind) accepted")
	}

	// devices.capabilities exists with the default.
	var caps string
	if err := db.QueryRowContext(ctx, `SELECT capabilities FROM devices WHERE id = 1`).Scan(&caps); err != nil {
		t.Fatal(err)
	}
	if caps != "[]" {
		t.Fatalf("capabilities default = %q", caps)
	}

	// The foreign key still cascades.
	if _, err := db.ExecContext(ctx, `DELETE FROM devices WHERE id = 2`); err != nil {
		t.Fatal(err)
	}
	db.QueryRowContext(ctx, `SELECT count(*) FROM device_inventory WHERE device_id = 2`).Scan(&n)
	if n != 0 {
		t.Fatalf("inventory rows of a deleted device = %d, want 0", n)
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./hub/store/ -run TestMigration0002`
Expected: FAIL，`found 1 migrations, want at least 2 (is migrations/0002_v02.sql there?)`。

- [ ] **Step 3: 写迁移 SQL**

Create `hub/store/migrations/0002_v02.sql`（文件名里的 `0002` 就是结构版本，执行器靠它排序；整个文件在一个事务里执行）:

```sql
-- Migration 2 (v0.2): device_inventory also stores the four snapshot kinds,
-- and devices remember the capabilities announced in Hello.
-- SQLite cannot alter a CHECK constraint, so the table is rebuilt.
CREATE TABLE device_inventory_new (
  device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK (kind IN ('hardware','netinfo','containers','smart','pools','services')),
  json TEXT NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (device_id, kind)
);
INSERT INTO device_inventory_new (device_id, kind, json, updated_at)
  SELECT device_id, kind, json, updated_at FROM device_inventory;
DROP TABLE device_inventory;
ALTER TABLE device_inventory_new RENAME TO device_inventory;
ALTER TABLE devices ADD COLUMN capabilities TEXT NOT NULL DEFAULT '[]';
```

Run: `go test ./hub/store/ -run TestMigration0002`
Expected: PASS。

Run: `go test ./hub/store/`
Expected: `ok`。第 1 期的存储测试里若有断言「最新结构版本是 1」的用例，它现在会失败——把期望值改成 `len(loadMigrations())` 的结果或 2，这是迁移 2 带来的预期变化，不是回归。

- [ ] **Step 4: 写存储方法的失败测试**

Create `hub/store/snapshots_test.go`:

```go
package store

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

func openP2(t *testing.T) (*Store, *clock.Fake) {
	t.Helper()
	clk := clock.NewFake(time.UnixMilli(1790000000000))
	st, err := Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st, clk
}

func TestFreshDatabaseIsAtLeastVersion2(t *testing.T) {
	st, _ := openP2(t)
	v, err := st.SchemaVersion(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if v < 2 {
		t.Fatalf("schema version = %d, want >= 2 (is migrations/0002_v02.sql embedded?)", v)
	}
}

func TestSnapshotRoundTrip(t *testing.T) {
	ctx := context.Background()
	st, clk := openP2(t)
	id, err := st.CreateDevice(ctx, "nas", "", "hash-1", "")
	if err != nil {
		t.Fatal(err)
	}

	if _, _, err := st.GetSnapshot(ctx, id, "containers"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing snapshot: err = %v, want ErrNotFound", err)
	}

	first := []byte(`{"total":0,"truncated":false,"containers":[]}`)
	if err := st.SaveInventory(ctx, id, "containers", first); err != nil {
		t.Fatalf("SaveInventory(containers): %v", err)
	}
	got, at1, err := st.GetSnapshot(ctx, id, "containers")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(first) {
		t.Fatalf("json = %s", got)
	}
	if at1 <= 0 {
		t.Fatalf("updated_at = %d, want a Unix-millisecond time", at1)
	}

	clk.Advance(time.Minute)
	second := []byte(`{"total":1,"truncated":false,"containers":[]}`)
	if err := st.SaveInventory(ctx, id, "containers", second); err != nil {
		t.Fatal(err)
	}
	got, at2, err := st.GetSnapshot(ctx, id, "containers")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(second) || at2 <= at1 {
		t.Fatalf("after update: json = %s, updated_at %d -> %d", got, at1, at2)
	}

	for _, kind := range []string{"smart", "pools", "services"} {
		if err := st.SaveInventory(ctx, id, kind, []byte(`{}`)); err != nil {
			t.Errorf("SaveInventory(%s): %v", kind, err)
		}
	}
	if _, _, err := st.GetSnapshot(ctx, id+100, "containers"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown device: err = %v", err)
	}
}

func TestDeviceCapabilities(t *testing.T) {
	ctx := context.Background()
	st, _ := openP2(t)
	id, err := st.CreateDevice(ctx, "nas", "", "hash-1", "")
	if err != nil {
		t.Fatal(err)
	}

	caps, err := st.DeviceCapabilities(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if caps == nil || len(caps) != 0 {
		t.Fatalf("default capabilities = %#v, want empty non-nil", caps)
	}

	want := []string{"snapshot.containers", "logs.container"}
	if err := st.SetDeviceCapabilities(ctx, id, want); err != nil {
		t.Fatal(err)
	}
	if caps, _ = st.DeviceCapabilities(ctx, id); !reflect.DeepEqual(caps, want) {
		t.Fatalf("capabilities = %v", caps)
	}

	if err := st.SetDeviceCapabilities(ctx, id, nil); err != nil {
		t.Fatal(err)
	}
	if caps, _ = st.DeviceCapabilities(ctx, id); caps == nil || len(caps) != 0 {
		t.Fatalf("after clearing: %#v", caps)
	}

	if err := st.SetDeviceCapabilities(ctx, id+100, want); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown device: err = %v", err)
	}
	if _, err := st.DeviceCapabilities(ctx, id+100); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown device: err = %v", err)
	}
}
```

- [ ] **Step 5: 运行，确认失败**

Run: `go test ./hub/store/ -run 'TestFreshDatabase|TestSnapshotRoundTrip|TestDeviceCapabilities'`
Expected: 编译失败，`st.GetSnapshot undefined`。

- [ ] **Step 6: 实现存储方法**

Create `hub/store/snapshots.go`:

```go
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// GetSnapshot returns one stored state snapshot (or inventory document) of a
// device together with the time it was last written (Unix milliseconds).
func (s *Store) GetSnapshot(ctx context.Context, deviceID int64, kind string) ([]byte, int64, error) {
	var (
		js string
		at int64
	)
	err := s.Reader().QueryRowContext(ctx,
		`SELECT json, updated_at FROM device_inventory WHERE device_id = ? AND kind = ?`,
		deviceID, kind).Scan(&js, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	return []byte(js), at, nil
}

// SetDeviceCapabilities stores the capability list a device announced in Hello.
func (s *Store) SetDeviceCapabilities(ctx context.Context, id int64, caps []string) error {
	if caps == nil {
		caps = []string{}
	}
	js, err := json.Marshal(caps)
	if err != nil {
		return err
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE devices SET capabilities = ? WHERE id = ?`, string(js), id)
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

// DeviceCapabilities returns the stored capability list. Never nil.
func (s *Store) DeviceCapabilities(ctx context.Context, id int64) ([]string, error) {
	var js string
	err := s.Reader().QueryRowContext(ctx, `SELECT capabilities FROM devices WHERE id = ?`, id).Scan(&js)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	caps := []string{}
	if err := json.Unmarshal([]byte(js), &caps); err != nil || caps == nil {
		return []string{}, nil // a damaged value is treated as "no capabilities"
	}
	return caps, nil
}
```

- [ ] **Step 7: 确认执行器发现并应用了迁移 2（接缝 S7）**

不需要登记：`migrate.go` 的 `//go:embed migrations/*.sql` 在编译时把 `0002_v02.sql` 收进二进制，`loadMigrations()` 按文件名排序后得到版本 1、2，`Open` 对旧库依次应用、对新库从头应用。

Run: `ls hub/store/migrations/ && ls hub/store/migration_0002.go 2>/dev/null; go test ./hub/store/`
Expected: 目录里有 `0001_init.sql` 和 `0002_v02.sql`；没有 `migration_0002.go`；测试输出 `ok`（包括 `TestFreshDatabaseIsAtLeastVersion2` 和第 1 期原有的全部存储测试）。

- [ ] **Step 8: 提交**

```bash
git add hub/store
git commit -m "feat(hub): add migration 2 and snapshot/capability storage"
```

---

### Task 16: 服务端接入层的独立部件（限流、快照落库、日志流登记）

本任务的三个文件不引用 `Hub` 的任何字段，可独立编译和测试；Task 17 再把它们接进 `Hub`。

**Files:**
- Create: `hub/ingest/p2_rate.go`
- Create: `hub/ingest/p2_snapshot.go`
- Create: `hub/ingest/p2_logs.go`
- Create: `hub/ingest/p2_rate_test.go`
- Create: `hub/ingest/p2_snapshot_test.go`
- Create: `hub/ingest/p2_logs_test.go`

**Interfaces:**
- Consumes：
  - `clock.Clock`（`Now()`、`After(d)`、`NewTicker(d)`）、`clock.NewFake`、`(*clock.Fake).Advance`
  - `validate.Snapshot(s *ovpv1.Snapshot) error`（Task 2）
  - `ovpv1.Snapshot{Kind string; Json []byte}`、`ovpv1.LogChunk{StreamId uint64; Data []byte; Eof bool; Error string}`、`ovpv1.HubMessage_LogRequest{LogRequest: &ovpv1.LogRequest{StreamId, Source, Name, Tail, Follow}}`、`ovpv1.HubMessage_LogCancel{LogCancel: &ovpv1.LogCancel{StreamId}}`（Task 1）
- Produces（包 `ingest`）：
  - 未导出：`newRateWindow(limit int, window time.Duration) *rateWindow`、`(*rateWindow).allow(key string, now time.Time) bool`
  - 未导出：`type snapshotStore interface { SaveInventory(ctx context.Context, deviceID int64, kind string, json []byte) error; GetSnapshot(ctx context.Context, deviceID int64, kind string) ([]byte, int64, error) }`（`*store.Store` 满足它）；`type snapshotSink struct { st snapshotStore; clk clock.Clock; rate *rateWindow; on func(deviceID int64, kind string, updatedAtMS int64) }`；`(*snapshotSink).handle(ctx context.Context, deviceID int64, snap *ovpv1.Snapshot) bool`
  - 导出：`const MaxLogStreamsPerAgent = 4`、`const LogStreamMaxDuration = 30 * time.Minute`
  - 导出：`var ErrAgentOffline`、`var ErrTooManyStreams`、`var ErrNoCapability`
  - 导出：`type LogEvent struct { Data []byte; EOF bool; Err string }`
  - 导出：`type LogStream struct { ID uint64; DeviceID int64; C <-chan LogEvent; /* 未导出字段 */ }`。从 `C` 读事件；收到 `EOF` 为真的事件后（或流被关闭后）`C` 被关闭。外部测试可以用 `&ingest.LogStream{ID: 1, DeviceID: 7, C: ch}` 构造假流
  - 未导出：`newLogBroker(clk clock.Clock, send func(deviceID int64, m *ovpv1.HubMessage) bool, online func(deviceID int64) bool) *logBroker`；方法 `open(deviceID int64, name string, tail uint32, follow bool) (*LogStream, error)`、`close(s *LogStream)`、`chunk(deviceID int64, c *ovpv1.LogChunk)`、`dropDevice(deviceID int64, reason string)`
- 日志流的结束方式（`Err` 文本是固定的，Task 18 原样转给浏览器）：

| 原因 | 最后一个事件 | 是否向采集端发 `LogCancel` |
|---|---|---|
| 采集端发来 `eof` | `{Data: <该帧数据>, EOF: true, Err: <采集端给的错误，可为空>}` | 否 |
| 满 30 分钟 | `{EOF: true, Err: "time limit reached"}` | 是 |
| 采集端掉线（每 5 秒检查一次） | `{EOF: true, Err: "agent disconnected"}` | 否 |
| 采集端重连（新的 `Hello`） | `{EOF: true, Err: "agent reconnected"}` | 否 |
| 浏览器读得太慢，缓冲 256 帧已满 | `{EOF: true, Err: "client too slow"}` | 是 |
| 调用方 `close`（浏览器断开） | 无事件，`C` 直接关闭 | 是（流尚未结束时） |

- [ ] **Step 1: 写限流器的失败测试**

Create `hub/ingest/p2_rate_test.go`:

```go
package ingest

import (
	"testing"
	"time"
)

func TestRateWindow(t *testing.T) {
	r := newRateWindow(3, time.Minute)
	t0 := time.UnixMilli(1790000000000)
	for i := 0; i < 3; i++ {
		if !r.allow("a", t0.Add(time.Duration(i)*time.Second)) {
			t.Fatalf("call %d rejected", i)
		}
	}
	if r.allow("a", t0.Add(59*time.Second)) {
		t.Fatal("4th call inside the window accepted")
	}
	if !r.allow("b", t0.Add(59*time.Second)) {
		t.Fatal("keys must be independent")
	}
	if !r.allow("a", t0.Add(60*time.Second)) {
		t.Fatal("a new window must start after 60s")
	}
	// A clock that jumps backwards starts a new window instead of blocking forever.
	if !r.allow("c", t0) || !r.allow("c", t0.Add(-time.Hour)) {
		t.Fatal("backwards clock must not block")
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./hub/ingest/ -run TestRateWindow`
Expected: FAIL，`undefined: newRateWindow`。

- [ ] **Step 3: 实现限流器**

Create `hub/ingest/p2_rate.go`:

```go
package ingest

import (
	"sync"
	"time"
)

type rateSlot struct {
	start time.Time
	n     int
}

// rateWindow is a fixed-window counter per key.
type rateWindow struct {
	limit  int
	window time.Duration

	mu    sync.Mutex
	slots map[string]*rateSlot
}

func newRateWindow(limit int, window time.Duration) *rateWindow {
	return &rateWindow{limit: limit, window: window, slots: map[string]*rateSlot{}}
}

// allow reports whether one more event for key fits into the current window.
func (r *rateWindow) allow(key string, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.slots[key]
	if s == nil || now.Before(s.start) || now.Sub(s.start) >= r.window {
		r.slots[key] = &rateSlot{start: now, n: 1}
		return true
	}
	if s.n >= r.limit {
		return false
	}
	s.n++
	return true
}
```

Run: `go test ./hub/ingest/ -run TestRateWindow`
Expected: PASS。

- [ ] **Step 4: 写快照落库的失败测试**

Create `hub/ingest/p2_snapshot_test.go`:

```go
package ingest

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

type p2FakeSnapStore struct {
	clk  clock.Clock
	rows map[string][]byte
	at   map[string]int64
	fail bool
}

func newP2FakeSnapStore(clk clock.Clock) *p2FakeSnapStore {
	return &p2FakeSnapStore{clk: clk, rows: map[string][]byte{}, at: map[string]int64{}}
}

func (f *p2FakeSnapStore) SaveInventory(_ context.Context, deviceID int64, kind string, json []byte) error {
	if f.fail {
		return errors.New("disk full")
	}
	k := fmt.Sprintf("%d/%s", deviceID, kind)
	f.rows[k] = append([]byte(nil), json...)
	f.at[k] = f.clk.Now().UnixMilli()
	return nil
}

func (f *p2FakeSnapStore) GetSnapshot(_ context.Context, deviceID int64, kind string) ([]byte, int64, error) {
	k := fmt.Sprintf("%d/%s", deviceID, kind)
	if _, ok := f.rows[k]; !ok {
		return nil, 0, errors.New("not found")
	}
	return f.rows[k], f.at[k], nil
}

type p2SnapCall struct {
	device int64
	kind   string
	at     int64
}

func newP2Sink(t *testing.T) (*snapshotSink, *p2FakeSnapStore, *clock.Fake, *[]p2SnapCall) {
	t.Helper()
	clk := clock.NewFake(time.UnixMilli(1790000000000))
	st := newP2FakeSnapStore(clk)
	calls := &[]p2SnapCall{}
	sink := &snapshotSink{
		st: st, clk: clk, rate: newRateWindow(6, time.Minute),
		on: func(d int64, k string, at int64) { *calls = append(*calls, p2SnapCall{d, k, at}) },
	}
	return sink, st, clk, calls
}

func TestSnapshotSinkStoresAndNotifies(t *testing.T) {
	sink, st, _, calls := newP2Sink(t)
	ctx := context.Background()
	ok := sink.handle(ctx, 7, &ovpv1.Snapshot{Kind: "containers", Json: []byte(`{"total":1}`)})
	if !ok {
		t.Fatal("valid snapshot rejected")
	}
	if string(st.rows["7/containers"]) != `{"total":1}` {
		t.Fatalf("stored = %s", st.rows["7/containers"])
	}
	want := p2SnapCall{7, "containers", 1790000000000}
	if len(*calls) != 1 || (*calls)[0] != want {
		t.Fatalf("callback = %v, want %v", *calls, want)
	}
}

func TestSnapshotSinkRejectsInvalid(t *testing.T) {
	sink, st, _, calls := newP2Sink(t)
	ctx := context.Background()
	bad := []*ovpv1.Snapshot{
		nil,
		{Kind: "hardware", Json: []byte(`{}`)}, // not a snapshot kind
		{Kind: "containers", Json: []byte(`[1]`)},
		{Kind: "containers", Json: []byte(`{"a":`)},
		{Kind: "containers", Json: nil},
	}
	for i, s := range bad {
		if sink.handle(ctx, 7, s) {
			t.Errorf("case %d accepted", i)
		}
	}
	if len(st.rows) != 0 || len(*calls) != 0 {
		t.Fatal("invalid snapshots must not be stored or announced")
	}
}

func TestSnapshotSinkRateLimit(t *testing.T) {
	sink, _, clk, calls := newP2Sink(t)
	ctx := context.Background()
	snap := func(kind string) *ovpv1.Snapshot { return &ovpv1.Snapshot{Kind: kind, Json: []byte(`{}`)} }
	for i := 0; i < 6; i++ {
		if !sink.handle(ctx, 7, snap("smart")) {
			t.Fatalf("frame %d rejected", i)
		}
	}
	if sink.handle(ctx, 7, snap("smart")) {
		t.Fatal("7th frame within a minute accepted")
	}
	if !sink.handle(ctx, 7, snap("pools")) {
		t.Fatal("the limit is per kind")
	}
	if !sink.handle(ctx, 8, snap("smart")) {
		t.Fatal("the limit is per device")
	}
	clk.Advance(time.Minute)
	if !sink.handle(ctx, 7, snap("smart")) {
		t.Fatal("frame in the next minute rejected")
	}
	if len(*calls) != 9 {
		t.Fatalf("callbacks = %d, want 9", len(*calls))
	}
}

func TestSnapshotSinkStoreFailure(t *testing.T) {
	sink, st, _, calls := newP2Sink(t)
	st.fail = true
	if sink.handle(context.Background(), 7, &ovpv1.Snapshot{Kind: "smart", Json: []byte(`{}`)}) {
		t.Fatal("a failed write must report false")
	}
	if len(*calls) != 0 {
		t.Fatal("callback fired although nothing was stored")
	}
	sink.on = nil
	st.fail = false
	if !sink.handle(context.Background(), 7, &ovpv1.Snapshot{Kind: "smart", Json: []byte(`{}`)}) {
		t.Fatal("a nil callback must be tolerated")
	}
}
```

- [ ] **Step 5: 运行，确认失败**

Run: `go test ./hub/ingest/ -run TestSnapshotSink`
Expected: FAIL，`undefined: snapshotSink`。

- [ ] **Step 6: 实现快照落库**

Create `hub/ingest/p2_snapshot.go`:

```go
package ingest

import (
	"context"
	"strconv"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

const (
	snapshotsPerMinute = 6
	snapshotRateWindow = time.Minute
)

// snapshotStore is the part of *store.Store the sink needs.
type snapshotStore interface {
	SaveInventory(ctx context.Context, deviceID int64, kind string, json []byte) error
	GetSnapshot(ctx context.Context, deviceID int64, kind string) ([]byte, int64, error)
}

// snapshotSink validates, rate-limits and stores Snapshot frames.
type snapshotSink struct {
	st   snapshotStore
	clk  clock.Clock
	rate *rateWindow
	on   func(deviceID int64, kind string, updatedAtMS int64) // may be nil
}

// handle reports whether the snapshot was stored. Frames that are invalid
// or over the limit are dropped silently: they never close the connection.
func (s *snapshotSink) handle(ctx context.Context, deviceID int64, snap *ovpv1.Snapshot) bool {
	if err := validate.Snapshot(snap); err != nil {
		return false
	}
	key := strconv.FormatInt(deviceID, 10) + "/" + snap.Kind
	if !s.rate.allow(key, s.clk.Now()) {
		return false
	}
	if err := s.st.SaveInventory(ctx, deviceID, snap.Kind, snap.Json); err != nil {
		return false
	}
	if s.on != nil {
		_, at, err := s.st.GetSnapshot(ctx, deviceID, snap.Kind)
		if err != nil {
			at = s.clk.Now().UnixMilli()
		}
		s.on(deviceID, snap.Kind, at)
	}
	return true
}
```

Run: `go test ./hub/ingest/ -run TestSnapshotSink`
Expected: 四个测试 PASS。

- [ ] **Step 7: 写日志流登记的失败测试**

Create `hub/ingest/p2_logs_test.go`:

```go
package ingest

import (
	"errors"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// p2Link fakes the connection table: it records what would be sent to agents.
type p2Link struct {
	mu      sync.Mutex
	sent    []*ovpv1.HubMessage
	offline map[int64]bool
	broken  bool // send fails although the device looks online
}

func (l *p2Link) send(deviceID int64, m *ovpv1.HubMessage) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.broken || l.offline[deviceID] {
		return false
	}
	l.sent = append(l.sent, m)
	return true
}

func (l *p2Link) online(deviceID int64) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return !l.offline[deviceID]
}

func (l *p2Link) setOffline(deviceID int64) {
	l.mu.Lock()
	l.offline[deviceID] = true
	l.mu.Unlock()
}

func (l *p2Link) cancels() []uint64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	var ids []uint64
	for _, m := range l.sent {
		if c := m.GetLogCancel(); c != nil {
			ids = append(ids, c.GetStreamId())
		}
	}
	return ids
}

func (l *p2Link) requests() []*ovpv1.LogRequest {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []*ovpv1.LogRequest
	for _, m := range l.sent {
		if r := m.GetLogRequest(); r != nil {
			out = append(out, r)
		}
	}
	return out
}

func newP2Broker() (*logBroker, *p2Link, *clock.Fake) {
	clk := clock.NewFake(time.UnixMilli(1790000000000))
	link := &p2Link{offline: map[int64]bool{}}
	return newLogBroker(clk, link.send, link.online), link, clk
}

// p2Eventually spins (without sleeping) until step reports true.
func p2Eventually(t *testing.T, step func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !step() {
		if time.Now().After(deadline) {
			t.Fatal("condition not reached within 5s")
		}
		runtime.Gosched()
	}
}

// p2Recv reads the next event; ok is false when the channel was closed.
func p2Recv(t *testing.T, s *LogStream) (LogEvent, bool) {
	t.Helper()
	select {
	case ev, ok := <-s.C:
		return ev, ok
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for a log event")
		return LogEvent{}, false
	}
}

func p2Data(id uint64, s string) *ovpv1.LogChunk {
	return &ovpv1.LogChunk{StreamId: id, Data: []byte(s)}
}

func TestLogBrokerOpenAndDeliver(t *testing.T) {
	b, link, _ := newP2Broker()
	s, err := b.open(7, "web", 50, true)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close(s)
	reqs := link.requests()
	if len(reqs) != 1 {
		t.Fatalf("requests = %v", reqs)
	}
	r := reqs[0]
	if r.GetStreamId() != s.ID || s.ID == 0 || r.GetSource() != "container" || r.GetName() != "web" || r.GetTail() != 50 || !r.GetFollow() {
		t.Fatalf("LogRequest = %v (stream id %d)", r, s.ID)
	}
	if s.DeviceID != 7 {
		t.Fatalf("DeviceID = %d", s.DeviceID)
	}

	b.chunk(7, p2Data(s.ID, "hello\n"))
	ev, ok := p2Recv(t, s)
	if !ok || string(ev.Data) != "hello\n" || ev.EOF {
		t.Fatalf("event = %+v ok=%v", ev, ok)
	}

	// Chunks for unknown streams or from the wrong device are ignored.
	b.chunk(8, p2Data(s.ID, "spoofed"))
	b.chunk(7, p2Data(s.ID+100, "stray"))
	b.chunk(7, p2Data(s.ID, "")) // empty non-EOF chunk carries nothing
	select {
	case ev := <-s.C:
		t.Fatalf("unexpected event %+v", ev)
	default:
	}
}

func TestLogBrokerEOFFromAgent(t *testing.T) {
	b, link, _ := newP2Broker()
	s, _ := b.open(7, "web", 0, false)
	b.chunk(7, &ovpv1.LogChunk{StreamId: s.ID, Data: []byte("last"), Eof: true, Error: "No such container: web"})
	ev, ok := p2Recv(t, s)
	if !ok || !ev.EOF || string(ev.Data) != "last" || ev.Err != "No such container: web" {
		t.Fatalf("event = %+v", ev)
	}
	if _, ok := p2Recv(t, s); ok {
		t.Fatal("channel must be closed after EOF")
	}
	b.close(s) // closing a finished stream is a no-op
	if len(link.cancels()) != 0 {
		t.Fatalf("LogCancel sent for a stream the agent already ended: %v", link.cancels())
	}
	// The slot is free again.
	for i := 0; i < MaxLogStreamsPerAgent; i++ {
		if _, err := b.open(7, "web", 0, true); err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
	}
}

func TestLogBrokerCloseSendsCancel(t *testing.T) {
	b, link, _ := newP2Broker()
	s, _ := b.open(7, "web", 0, true)
	b.close(s)
	if got := link.cancels(); len(got) != 1 || got[0] != s.ID {
		t.Fatalf("cancels = %v, want [%d]", got, s.ID)
	}
	if _, ok := p2Recv(t, s); ok {
		t.Fatal("channel must be closed after close()")
	}
	b.close(s)
	if len(link.cancels()) != 1 {
		t.Fatal("second close sent another LogCancel")
	}
	b.chunk(7, p2Data(s.ID, "late")) // must not panic on a closed stream
	b.close(nil)
	b.close(&LogStream{ID: 99}) // a stream this broker never created
}

func TestLogBrokerLimitPerAgent(t *testing.T) {
	b, _, _ := newP2Broker()
	var open []*LogStream
	for i := 0; i < MaxLogStreamsPerAgent; i++ {
		s, err := b.open(7, "web", 0, true)
		if err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
		open = append(open, s)
	}
	if _, err := b.open(7, "web", 0, true); !errors.Is(err, ErrTooManyStreams) {
		t.Fatalf("5th stream: err = %v, want ErrTooManyStreams", err)
	}
	if _, err := b.open(8, "web", 0, true); err != nil {
		t.Fatalf("another agent must not be affected: %v", err)
	}
	b.close(open[0])
	if _, err := b.open(7, "web", 0, true); err != nil {
		t.Fatalf("slot not freed by close: %v", err)
	}
	// Stream ids are unique.
	seen := map[uint64]bool{}
	for _, s := range open {
		if seen[s.ID] {
			t.Fatalf("duplicate stream id %d", s.ID)
		}
		seen[s.ID] = true
	}
}

func TestLogBrokerOffline(t *testing.T) {
	b, link, _ := newP2Broker()
	link.setOffline(7)
	if _, err := b.open(7, "web", 0, true); !errors.Is(err, ErrAgentOffline) {
		t.Fatalf("err = %v, want ErrAgentOffline", err)
	}
	// Online according to the table, but the write fails: no stream may leak.
	link.broken = true
	for i := 0; i < MaxLogStreamsPerAgent+1; i++ {
		if _, err := b.open(8, "web", 0, true); !errors.Is(err, ErrAgentOffline) {
			t.Fatalf("attempt %d: err = %v, want ErrAgentOffline", i, err)
		}
	}
}

func TestLogBrokerTimeLimit(t *testing.T) {
	b, link, clk := newP2Broker()
	s, _ := b.open(7, "web", 0, true)
	var ev LogEvent
	p2Eventually(t, func() bool {
		clk.Advance(LogStreamMaxDuration)
		select {
		case ev = <-s.C:
			return true
		default:
			return false
		}
	})
	if !ev.EOF || ev.Err != "time limit reached" {
		t.Fatalf("event = %+v", ev)
	}
	p2Eventually(t, func() bool { return len(link.cancels()) == 1 })
	if link.cancels()[0] != s.ID {
		t.Fatalf("cancels = %v", link.cancels())
	}
}

func TestLogBrokerDetectsDisconnect(t *testing.T) {
	b, link, clk := newP2Broker()
	s, _ := b.open(7, "web", 0, true)
	link.setOffline(7)
	var ev LogEvent
	p2Eventually(t, func() bool {
		clk.Advance(5 * time.Second)
		select {
		case ev = <-s.C:
			return true
		default:
			return false
		}
	})
	if !ev.EOF || ev.Err != "agent disconnected" {
		t.Fatalf("event = %+v", ev)
	}
}

func TestLogBrokerDropDevice(t *testing.T) {
	b, link, _ := newP2Broker()
	s1, _ := b.open(7, "a", 0, true)
	s2, _ := b.open(7, "b", 0, true)
	other, _ := b.open(8, "c", 0, true)
	b.dropDevice(7, "agent reconnected")
	for _, s := range []*LogStream{s1, s2} {
		ev, ok := p2Recv(t, s)
		if !ok || !ev.EOF || ev.Err != "agent reconnected" {
			t.Fatalf("event = %+v ok=%v", ev, ok)
		}
	}
	if len(link.cancels()) != 0 {
		t.Fatal("dropDevice must not send LogCancel")
	}
	b.chunk(8, p2Data(other.ID, "x"))
	if ev, ok := p2Recv(t, other); !ok || string(ev.Data) != "x" {
		t.Fatal("streams of other devices must survive")
	}
}

func TestLogBrokerRateLimit(t *testing.T) {
	b, _, clk := newP2Broker()
	s, _ := b.open(7, "web", 0, true)
	for i := 0; i < 25; i++ {
		b.chunk(7, p2Data(s.ID, "x"))
	}
	if got := len(s.C); got != 20 {
		t.Fatalf("delivered %d chunks in one second, want 20", got)
	}
	clk.Advance(time.Second)
	b.chunk(7, p2Data(s.ID, "y"))
	if got := len(s.C); got != 21 {
		t.Fatalf("chunk in the next second not delivered (len = %d)", got)
	}
	// An EOF chunk is never rate limited.
	for i := 0; i < 25; i++ {
		b.chunk(7, p2Data(s.ID, "z"))
	}
	b.chunk(7, &ovpv1.LogChunk{StreamId: s.ID, Eof: true})
	var last LogEvent
	for ev := range s.C {
		last = ev
	}
	if !last.EOF {
		t.Fatal("EOF lost to the rate limit")
	}
}

func TestLogBrokerSlowClient(t *testing.T) {
	b, link, clk := newP2Broker()
	s, _ := b.open(7, "web", 0, true)
	sent := 0
	for sent < 300 { // nobody reads s.C
		for i := 0; i < 20; i++ {
			b.chunk(7, p2Data(s.ID, "x"))
			sent++
		}
		clk.Advance(time.Second)
	}
	data, eof := 0, LogEvent{}
	for ev := range s.C { // terminates: the broker closed the channel
		if ev.EOF {
			eof = ev
		} else {
			data++
		}
	}
	if data != 256 {
		t.Fatalf("buffered %d chunks, want 256", data)
	}
	if !eof.EOF || eof.Err != "client too slow" {
		t.Fatalf("eof = %+v", eof)
	}
	if got := link.cancels(); len(got) != 1 || got[0] != s.ID {
		t.Fatalf("cancels = %v", got)
	}
}
```

- [ ] **Step 8: 运行，确认失败**

Run: `go test ./hub/ingest/ -run TestLogBroker`
Expected: FAIL，`undefined: logBroker`。

- [ ] **Step 9: 实现日志流登记**

Create `hub/ingest/p2_logs.go`:

```go
package ingest

import (
	"errors"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

const (
	// MaxLogStreamsPerAgent is the number of concurrent log streams per agent.
	MaxLogStreamsPerAgent = 4
	// LogStreamMaxDuration is how long one log stream may stay open.
	LogStreamMaxDuration = 30 * time.Minute

	logChunksPerSecond = 20
	logBuffer          = 256 // chunks waiting for a slow browser
	logOnlinePoll      = 5 * time.Second
)

var (
	ErrAgentOffline   = errors.New("ingest: agent offline")
	ErrTooManyStreams = errors.New("ingest: too many log streams for this agent")
	ErrNoCapability   = errors.New("ingest: agent does not support this")
)

// LogEvent is one piece of a log stream. After an event with EOF set the
// stream's channel is closed.
type LogEvent struct {
	Data []byte
	EOF  bool
	Err  string // set together with EOF when the stream ended abnormally
}

// LogStream is an open log stream. Read events from C.
type LogStream struct {
	ID       uint64
	DeviceID int64
	C        <-chan LogEvent

	ch       chan LogEvent
	done     chan struct{}
	ended    bool
	winStart time.Time
	winCount int
}

// logBroker keeps the table of open log streams and routes LogChunk frames
// to them. Log data only passes through; nothing is stored.
type logBroker struct {
	clk    clock.Clock
	send   func(deviceID int64, m *ovpv1.HubMessage) bool
	online func(deviceID int64) bool

	mu      sync.Mutex
	next    uint64
	streams map[uint64]*LogStream
}

func newLogBroker(clk clock.Clock, send func(int64, *ovpv1.HubMessage) bool, online func(int64) bool) *logBroker {
	return &logBroker{clk: clk, send: send, online: online, streams: map[uint64]*LogStream{}}
}

func (b *logBroker) open(deviceID int64, name string, tail uint32, follow bool) (*LogStream, error) {
	if !b.online(deviceID) {
		return nil, ErrAgentOffline
	}
	b.mu.Lock()
	n := 0
	for _, s := range b.streams {
		if s.DeviceID == deviceID {
			n++
		}
	}
	if n >= MaxLogStreamsPerAgent {
		b.mu.Unlock()
		return nil, ErrTooManyStreams
	}
	b.next++
	// One extra slot is reserved for the final EOF event.
	ch := make(chan LogEvent, logBuffer+1)
	s := &LogStream{ID: b.next, DeviceID: deviceID, C: ch, ch: ch, done: make(chan struct{})}
	b.streams[s.ID] = s
	b.mu.Unlock()

	ok := b.send(deviceID, &ovpv1.HubMessage{Body: &ovpv1.HubMessage_LogRequest{
		LogRequest: &ovpv1.LogRequest{StreamId: s.ID, Source: "container", Name: name, Tail: tail, Follow: follow},
	}})
	if !ok {
		b.end(s, nil, false)
		return nil, ErrAgentOffline
	}
	go b.watch(s)
	return s, nil
}

// end finishes a stream exactly once. last, when not nil, is delivered as
// the final event. cancel tells the agent to stop sending.
func (b *logBroker) end(s *LogStream, last *LogEvent, cancel bool) {
	b.mu.Lock()
	if s.ended {
		b.mu.Unlock()
		return
	}
	s.ended = true
	delete(b.streams, s.ID)
	if last != nil {
		s.ch <- *last // never blocks: data events leave one slot free
	}
	close(s.ch)
	close(s.done)
	b.mu.Unlock()
	if cancel {
		b.send(s.DeviceID, &ovpv1.HubMessage{Body: &ovpv1.HubMessage_LogCancel{
			LogCancel: &ovpv1.LogCancel{StreamId: s.ID},
		}})
	}
}

// close is called by the consumer when it stops reading (browser gone).
func (b *logBroker) close(s *LogStream) {
	if s == nil || s.ch == nil {
		return
	}
	b.end(s, nil, true)
}

// chunk routes one LogChunk received from deviceID.
func (b *logBroker) chunk(deviceID int64, c *ovpv1.LogChunk) {
	now := b.clk.Now()
	b.mu.Lock()
	s := b.streams[c.GetStreamId()]
	if s == nil || s.DeviceID != deviceID {
		b.mu.Unlock()
		return
	}
	if c.GetEof() {
		b.mu.Unlock()
		b.end(s, &LogEvent{Data: c.GetData(), EOF: true, Err: c.GetError()}, false)
		return
	}
	if len(c.GetData()) == 0 {
		b.mu.Unlock()
		return
	}
	if now.Before(s.winStart) || now.Sub(s.winStart) >= time.Second {
		s.winStart, s.winCount = now, 0
	}
	if s.winCount >= logChunksPerSecond {
		b.mu.Unlock()
		return // over the limit: dropped
	}
	s.winCount++
	if len(s.ch) >= logBuffer {
		b.mu.Unlock()
		b.end(s, &LogEvent{EOF: true, Err: "client too slow"}, true)
		return
	}
	s.ch <- LogEvent{Data: c.GetData()}
	b.mu.Unlock()
}

// dropDevice ends all streams of a device, e.g. when its agent reconnects.
func (b *logBroker) dropDevice(deviceID int64, reason string) {
	b.mu.Lock()
	var list []*LogStream
	for _, s := range b.streams {
		if s.DeviceID == deviceID {
			list = append(list, s)
		}
	}
	b.mu.Unlock()
	for _, s := range list {
		b.end(s, &LogEvent{EOF: true, Err: reason}, false)
	}
}

// watch enforces the time limit and notices a vanished agent.
func (b *logBroker) watch(s *LogStream) {
	deadline := b.clk.After(LogStreamMaxDuration)
	tk := b.clk.NewTicker(logOnlinePoll)
	defer tk.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-deadline:
			b.end(s, &LogEvent{EOF: true, Err: "time limit reached"}, true)
			return
		case <-tk.C():
			if !b.online(s.DeviceID) {
				b.end(s, &LogEvent{EOF: true, Err: "agent disconnected"}, false)
				return
			}
		}
	}
}
```

- [ ] **Step 10: 运行测试并提交**

Run: `go test ./hub/ingest/ -run 'TestRateWindow|TestSnapshotSink|TestLogBroker' -v`
Expected: `TestRateWindow`、四个 `TestSnapshotSink*`、十个 `TestLogBroker*` 全部 PASS。

Run: `go test -race ./hub/ingest/ -run TestLogBroker`
Expected: `ok`，没有 `DATA RACE`（Windows 上没有 C 编译器时在 Linux/macOS 或 CI 上跑）。

```bash
git add hub/ingest/p2_rate.go hub/ingest/p2_snapshot.go hub/ingest/p2_logs.go hub/ingest/p2_rate_test.go hub/ingest/p2_snapshot_test.go hub/ingest/p2_logs_test.go
git commit -m "feat(hub): add snapshot sink and log stream broker to ingest"
```

---

### Task 17: 把快照与日志流接进 `ingest.Hub`

**Files:**
- Create: `hub/ingest/p2_hub.go`
- Create: `hub/ingest/p2_ws_test.go`
- Modify: `hub/ingest/hub.go`（`Options`、`Hub` 两个结构体，函数 `New`、`(*Hub).ServeHTTP`，接缝 S8）
- Modify: `hub/ingest/frames.go`（函数 `(*session).handle`，接缝 S8）

**Interfaces:**
- Consumes：
  - Task 16 的 `snapshotSink`、`newRateWindow`、`snapshotsPerMinute`、`snapshotRateWindow`、`newLogBroker`、`logBroker.open/close/chunk/dropDevice`、`LogStream`、`ErrNoCapability`
  - Task 15 的 `(*store.Store).SetDeviceCapabilities(ctx, id int64, caps []string) error`、`(*store.Store).DeviceCapabilities(ctx, id int64) ([]string, error)`、`GetSnapshot`
  - Task 1 的 `capability.LogsContainer`、`capability.Has(list []string, c string) bool`；Task 2 的 `validate.Capabilities(in []string) []string`、`validate.LogChunk(c *ovpv1.LogChunk) error`
  - 第 1 期计划 3 的 `hub/ingest`（Task 12/13）：`Options{Store *store.Store; Clock clock.Clock; ReportInterval time.Duration; HubVersion string; OnReport, OnProbe, OnStatus}`、`Hub{o Options; log *slog.Logger; lim limits; statusMu, mu sync.Mutex; sessions map[int64]*session; closed bool; onUpgrade func(...); frameDone func()}`、`New(o Options) *Hub`、`defaultLimits()`、`(*Hub).Online(deviceID int64) bool`、`(*Hub).ServeHTTP`、`(*Hub).authenticate`、`readHello`、`(*Hub).resolveDevice`、`remoteIP`、`(*Hub).register/unregister`、`(*Hub).sendConfig`、`(*Hub).get(deviceID int64) *session`、`session{hub *Hub; deviceID int64; conn *websocket.Conn; ctx context.Context; lim *limiter}`、`newLimiter`、`(*session).send(m *ovpv1.HubMessage) bool`、`(*session).pingLoop/readLoop`、`(*session).handle(now time.Time, m *ovpv1.AgentMessage) (code int, reason string)` 及其使用的 `frameKind`、`kindReport/kindHardware/kindNetInfo`、`(*session).handleUpgradeResult/handleReport/saveInventory`；`NewToken(prefix string) (plain, hash string)`
- Produces（包 `ingest`）：
  - `Options` 追加字段 `OnSnapshot func(deviceID int64, kind string, updatedAtMS int64)`（可为 `nil`；每存下一份快照调用一次，在该设备的读协程里同步调用，回调必须很快返回）
  - `func (h *Hub) OpenLog(ctx context.Context, deviceID int64, name string, tail uint32, follow bool) (*LogStream, error)`：错误为 `store.ErrNotFound`（设备不存在）、`ErrNoCapability`（采集端未声明 `logs.container`）、`ErrAgentOffline`、`ErrTooManyStreams` 之一，或存储层的其他错误
  - `func (h *Hub) CloseLog(s *LogStream)`：调用方不再读取时必须调用（可重复调用，可在流已结束后调用）
  - 行为：`Hello.capabilities` 写入 `devices.capabilities`；`Snapshot` 帧经校验、限流后存入 `device_inventory`；`LogChunk` 帧路由到对应的流；新的 `Hello` 会结束该设备的全部旧日志流

- [ ] **Step 1: 写经真实 WebSocket 的失败测试**

Create `hub/ingest/p2_ws_test.go`:

```go
package ingest_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

type p2Snap struct {
	device int64
	kind   string
	at     int64
}

type p2Agent struct {
	t   *testing.T
	ctx context.Context
	c   *websocket.Conn
}

func (a *p2Agent) send(m *ovpv1.AgentMessage) {
	a.t.Helper()
	raw, err := proto.Marshal(m)
	if err != nil {
		a.t.Fatal(err)
	}
	if err := a.c.Write(a.ctx, websocket.MessageBinary, raw); err != nil {
		a.t.Fatalf("write: %v", err)
	}
}

// until reads hub messages until match returns true, skipping the others
// (Config, SetRate, ...).
func (a *p2Agent) until(what string, match func(*ovpv1.HubMessage) bool) *ovpv1.HubMessage {
	a.t.Helper()
	for {
		_, raw, err := a.c.Read(a.ctx)
		if err != nil {
			a.t.Fatalf("waiting for %s: %v", what, err)
		}
		m := &ovpv1.HubMessage{}
		if err := proto.Unmarshal(raw, m); err != nil {
			a.t.Fatal(err)
		}
		if match(m) {
			return m
		}
	}
}

func p2Dial(t *testing.T, ctx context.Context, url, token string, caps []string) *p2Agent {
	t.Helper()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(url, "http"), &websocket.DialOptions{
		Subprotocols: []string{ovpv1.Subprotocol},
		HTTPHeader:   http.Header{"Authorization": {"Bearer " + token}},
	})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	a := &p2Agent{t: t, ctx: ctx, c: c}
	a.send(&ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Hello{Hello: &ovpv1.Hello{
		Protocol: ovpv1.ProtocolVersion, AgentVersion: "0.2.0", InstallType: "binary",
		Hostname: "nas", Os: "linux", Arch: "amd64", Platform: "debian 13", Kernel: "6.12.0",
		Capabilities: caps,
	}}})
	a.until("Welcome", func(m *ovpv1.HubMessage) bool { return m.GetWelcome() != nil })
	return a
}

func TestP2OverWebSocket(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "ovp.db"), clock.Real())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	plain, hash := ingest.NewToken(ingest.PrefixDevice)
	id, err := st.CreateDevice(ctx, "nas", "", hash, "")
	if err != nil {
		t.Fatal(err)
	}

	snaps := make(chan p2Snap, 8)
	hub := ingest.New(ingest.Options{
		Store: st, Clock: clock.Real(), ReportInterval: 3 * time.Second, HubVersion: "0.2.0-test",
		OnSnapshot: func(d int64, kind string, at int64) { snaps <- p2Snap{d, kind, at} },
	})
	srv := httptest.NewServer(hub)
	defer srv.Close()

	// Before the agent ever connected: no capability.
	if _, err := hub.OpenLog(ctx, id, "web", 10, true); !errors.Is(err, ingest.ErrNoCapability) {
		t.Fatalf("OpenLog before Hello: err = %v, want ErrNoCapability", err)
	}
	if _, err := hub.OpenLog(ctx, id+100, "web", 10, true); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("OpenLog for an unknown device: err = %v, want store.ErrNotFound", err)
	}

	caps := []string{"snapshot.containers", "logs.container", "Not A Capability"}
	agent := p2Dial(t, ctx, srv.URL, plain, caps)
	defer agent.c.Close(websocket.StatusNormalClosure, "")

	// 1. Capabilities from Hello are stored (malformed entries dropped).
	got, err := st.DeviceCapabilities(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"snapshot.containers", "logs.container"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("stored capabilities = %v, want %v", got, want)
	}

	// 2. A Snapshot frame is stored and announced.
	body := `{"total":1,"truncated":false,"containers":[]}`
	agent.send(&ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Snapshot{
		Snapshot: &ovpv1.Snapshot{Kind: "containers", Json: []byte(body)},
	}})
	var ev p2Snap
	select {
	case ev = <-snaps:
	case <-ctx.Done():
		t.Fatal("OnSnapshot was not called")
	}
	js, at, err := st.GetSnapshot(ctx, id, "containers")
	if err != nil {
		t.Fatal(err)
	}
	if string(js) != body {
		t.Fatalf("stored snapshot = %s", js)
	}
	if ev != (p2Snap{id, "containers", at}) {
		t.Fatalf("OnSnapshot(%+v), stored updated_at = %d", ev, at)
	}

	// 3. An invalid snapshot is dropped without closing the connection.
	agent.send(&ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Snapshot{
		Snapshot: &ovpv1.Snapshot{Kind: "bogus", Json: []byte(`{}`)},
	}})

	// 4. A log stream: LogRequest goes out, LogChunk comes back, LogCancel on close.
	stream, err := hub.OpenLog(ctx, id, "web", 10, true)
	if err != nil {
		t.Fatalf("OpenLog: %v", err)
	}
	req := agent.until("LogRequest", func(m *ovpv1.HubMessage) bool { return m.GetLogRequest() != nil }).GetLogRequest()
	if req.GetStreamId() != stream.ID || req.GetSource() != "container" || req.GetName() != "web" || req.GetTail() != 10 || !req.GetFollow() {
		t.Fatalf("LogRequest = %v", req)
	}
	agent.send(&ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_LogChunk{
		LogChunk: &ovpv1.LogChunk{StreamId: stream.ID, Data: []byte("hello\n")},
	}})
	select {
	case le := <-stream.C:
		if string(le.Data) != "hello\n" || le.EOF {
			t.Fatalf("log event = %+v", le)
		}
	case <-ctx.Done():
		t.Fatal("log chunk not delivered")
	}
	hub.CloseLog(stream)
	cancelMsg := agent.until("LogCancel", func(m *ovpv1.HubMessage) bool { return m.GetLogCancel() != nil })
	if cancelMsg.GetLogCancel().GetStreamId() != stream.ID {
		t.Fatalf("LogCancel = %v", cancelMsg.GetLogCancel())
	}
	hub.CloseLog(stream) // idempotent

	// 5. A reconnect ends the streams of the old connection.
	old, err := hub.OpenLog(ctx, id, "web", 0, true)
	if err != nil {
		t.Fatal(err)
	}
	agent2 := p2Dial(t, ctx, srv.URL, plain, []string{"snapshot.containers"})
	defer agent2.c.Close(websocket.StatusNormalClosure, "")
	select {
	case le := <-old.C:
		if !le.EOF || le.Err != "agent reconnected" {
			t.Fatalf("event after reconnect = %+v", le)
		}
	case <-ctx.Done():
		t.Fatal("old stream not ended on reconnect")
	}
	// The new connection did not announce logs.container.
	if _, err := hub.OpenLog(ctx, id, "web", 0, true); !errors.Is(err, ingest.ErrNoCapability) {
		t.Fatalf("OpenLog after capability loss: err = %v, want ErrNoCapability", err)
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./hub/ingest/ -run TestP2OverWebSocket`
Expected: 编译失败，`unknown field OnSnapshot in struct literal of type ingest.Options`、`hub.OpenLog undefined`。

- [ ] **Step 3: 实现 `p2_hub.go`**

Create `hub/ingest/p2_hub.go`:

```go
package ingest

import (
	"context"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/proto/capability"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// p2State holds what v0.2 adds to the Hub.
type p2State struct {
	st   *store.Store
	snap *snapshotSink
	logs *logBroker
}

// initP2 is called once from New.
func (h *Hub) initP2(o Options) {
	h.p2.st = o.Store
	h.p2.snap = &snapshotSink{
		st:   o.Store,
		clk:  o.Clock,
		rate: newRateWindow(snapshotsPerMinute, snapshotRateWindow),
		on:   o.OnSnapshot,
	}
	h.p2.logs = newLogBroker(o.Clock, h.sendHub, h.Online)
}

// onHelloP2 is called after a Hello was accepted and stored.
func (h *Hub) onHelloP2(ctx context.Context, deviceID int64, hello *ovpv1.Hello) {
	// A failed write only means the old capability list stays in place.
	_ = h.p2.st.SetDeviceCapabilities(ctx, deviceID, validate.Capabilities(hello.GetCapabilities()))
	h.p2.logs.dropDevice(deviceID, "agent reconnected")
}

// handleP2 consumes the v0.2 agent messages. It returns false for every
// other message so the caller continues with its own dispatch.
func (h *Hub) handleP2(ctx context.Context, deviceID int64, m *ovpv1.AgentMessage) bool {
	switch b := m.GetBody().(type) {
	case *ovpv1.AgentMessage_Snapshot:
		h.p2.snap.handle(ctx, deviceID, b.Snapshot)
		return true
	case *ovpv1.AgentMessage_LogChunk:
		if validate.LogChunk(b.LogChunk) == nil {
			h.p2.logs.chunk(deviceID, b.LogChunk)
		}
		return true
	}
	return false
}

// OpenLog asks the device's agent for a container's logs.
func (h *Hub) OpenLog(ctx context.Context, deviceID int64, name string, tail uint32, follow bool) (*LogStream, error) {
	caps, err := h.p2.st.DeviceCapabilities(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	if !capability.Has(caps, capability.LogsContainer) {
		return nil, ErrNoCapability
	}
	return h.p2.logs.open(deviceID, name, tail, follow)
}

// CloseLog must be called when the consumer stops reading the stream.
func (h *Hub) CloseLog(s *LogStream) { h.p2.logs.close(s) }
```

- [ ] **Step 4: 接入第 1 期的 `ingest`（接缝 S8）**

位置都来自第 1 期计划 3 Task 12（`hub/ingest/hub.go`）与 Task 13（`hub/ingest/frames.go`），Task 0 的 S8 已核对。下面每一处都给出整段替换后的完整代码；除此之外不动第 1 期的代码。

(1) `hub/ingest/hub.go`：把 `Options` 结构体整个替换为（末尾追加 `OnSnapshot`）：

```go
type Options struct {
	Store          *store.Store
	Clock          clock.Clock
	ReportInterval time.Duration
	HubVersion     string
	OnReport       func(deviceID int64, tsMS int64, samples []*ovpv1.Sample)
	OnProbe        func(deviceID int64, r *ovpv1.ProbeResult)
	OnStatus       func(deviceID int64, online bool)
	OnSnapshot     func(deviceID int64, kind string, updatedAtMS int64) // v0.2: a snapshot was stored
}
```

(2) `hub/ingest/hub.go`：把 `Hub` 结构体整个替换为（末尾追加 `p2`）：

```go
// Hub accepts agent connections and keeps the registry of live sessions.
type Hub struct {
	o   Options
	log *slog.Logger
	lim limits

	statusMu sync.Mutex // held across a registry change and its OnStatus call
	mu       sync.Mutex
	sessions map[int64]*session
	closed   bool
	onUpgrade func(deviceID int64, r *ovpv1.UpgradeResult)

	frameDone func() // test hook: called after each agent frame was handled

	p2 p2State // v0.2: capabilities, snapshots and container logs
}
```

(3) `hub/ingest/hub.go`：把函数 `New` 整个替换为（`initP2` 拿到的是已补好默认值的 `o`）：

```go
func New(o Options) *Hub {
	if o.Clock == nil {
		o.Clock = clock.Real()
	}
	if o.ReportInterval <= 0 {
		o.ReportInterval = 30 * time.Second
	}
	h := &Hub{o: o, log: slog.Default(), lim: defaultLimits(), sessions: make(map[int64]*session)}
	h.initP2(o)
	return h
}
```

(4) `hub/ingest/hub.go`：把 `(*Hub).ServeHTTP` 整个替换为下面的版本。唯一的改动是在 `UpdateDeviceHello` 的错误 `switch` 之后、创建 `session` 之前调用 `h.onHelloP2`——它在发送 `Welcome` 和 `h.sendConfig(s)` 之前，所以测试收到 `Welcome` 时能力已经写入，第 2 期计划 2 的 `sendConfig` 也能读到新能力：

```go
// ServeHTTP handles GET /ws/agent.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	cred, err := h.authenticate(r)
	if err != nil {
		h.log.Error("ingest: credential lookup failed", "err", err)
		http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
		return
	}
	// The upgrade happens even for bad credentials: only a WebSocket close
	// frame can carry the 4003 code the agent acts on.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{ovpv1.Subprotocol}})
	if err != nil {
		return // Accept has already written the HTTP error
	}
	defer conn.CloseNow()
	conn.SetReadLimit(validate.MaxFrameBytes)
	if conn.Subprotocol() != ovpv1.Subprotocol {
		conn.Close(websocket.StatusPolicyViolation, "subprotocol ovp.v1 required")
		return
	}
	if !cred.ok {
		conn.Close(ovpv1.CloseBadToken, "invalid token")
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	hello, err := readHello(ctx, conn)
	if err != nil {
		conn.Close(websocket.StatusPolicyViolation, "valid hello expected")
		return
	}
	if hello.GetProtocol() > ovpv1.ProtocolVersion {
		conn.Close(ovpv1.CloseProtocol, "unsupported protocol version")
		return
	}

	deviceID, issued, err := h.resolveDevice(ctx, cred, hello)
	if err == nil {
		err = h.o.Store.UpdateDeviceHello(ctx, deviceID, hello, remoteIP(r))
	}
	switch {
	case err == nil:
	case errors.Is(err, store.ErrNotFound), errors.Is(err, store.ErrEnrollExpired), errors.Is(err, store.ErrEnrollExhausted):
		conn.Close(ovpv1.CloseBadToken, "invalid token")
		return
	default:
		h.log.Error("ingest: handshake failed", "err", err)
		conn.Close(websocket.StatusInternalError, "internal error")
		return
	}

	// v0.2: store the announced capabilities and end the log streams of the
	// previous connection, before Welcome and Config go out.
	h.onHelloP2(ctx, deviceID, hello)

	s := &session{hub: h, deviceID: deviceID, conn: conn, ctx: ctx, lim: newLimiter(h.lim, h.o.Clock.Now())}
	if !h.register(s) {
		conn.Close(websocket.StatusGoingAway, "hub shutting down")
		return
	}
	defer h.unregister(s)

	welcome := &ovpv1.Welcome{DeviceId: deviceID, IssuedToken: issued, HubVersion: h.o.HubVersion}
	if !s.send(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_Welcome{Welcome: welcome}}) {
		return
	}
	if !h.sendConfig(s) {
		return
	}
	go s.pingLoop()
	s.readLoop()
}
```

(5) `hub/ingest/frames.go`：把 `(*session).handle` 整个替换为下面的版本。读循环 `(*session).readLoop` 不改：它对每一帧调用 `handle`，之后调用测试钩子 `frameDone`；把 v0.2 的分发放在 `handle` 的第一句，`Snapshot` 与 `LogChunk` 就不经过第 1 期的每连接限流（它们有自己的限流，超限只丢帧），`frameDone` 也照常触发：

```go
// handle processes one frame from the agent. A non-zero code asks the read
// loop to close the connection with that code and reason.
func (s *session) handle(now time.Time, m *ovpv1.AgentMessage) (code int, reason string) {
	// v0.2 frames (Snapshot, LogChunk) are rate limited by the p2 sinks themselves.
	if s.hub.handleP2(s.ctx, s.deviceID, m) {
		return 0, ""
	}

	var kind frameKind
	switch m.GetBody().(type) {
	case *ovpv1.AgentMessage_Report:
		kind = kindReport
	case *ovpv1.AgentMessage_Hardware:
		kind = kindHardware
	case *ovpv1.AgentMessage_NetInfo:
		kind = kindNetInfo
	case *ovpv1.AgentMessage_UpgradeResult:
		s.handleUpgradeResult(m.GetUpgradeResult())
		return 0, ""
	default:
		return 0, "" // a repeated Hello or an empty frame
	}

	ok, kick := s.lim.allow(kind, now)
	if kick {
		s.hub.log.Warn("ingest: rate limit exceeded, disconnecting", "device", s.deviceID)
		return ovpv1.CloseRateLimited, "rate limit exceeded"
	}
	if !ok {
		return 0, ""
	}

	switch kind {
	case kindReport:
		s.handleReport(now, m.GetReport())
	case kindHardware:
		if h := m.GetHardware(); h != nil {
			if err := validate.Hardware(h); err != nil {
				s.hub.log.Debug("ingest: invalid hardware inventory", "device", s.deviceID, "err", err)
				break
			}
			s.saveInventory("hardware", h.GetJson())
		}
	case kindNetInfo:
		if n := m.GetNetInfo(); n != nil {
			if err := validate.NetInfo(n); err != nil {
				s.hub.log.Debug("ingest: invalid netinfo", "device", s.deviceID, "err", err)
				break
			}
			s.saveInventory("netinfo", n.GetJson())
		}
	}
	return 0, ""
}
```

若执行时 `hub/ingest/hub.go` 或 `frames.go` 中这几个函数与上面「改动之外」的部分不一致（说明第 1 期之后有别的计划改过它们），保留现有代码，只把上面标了 `v0.2` 的几行加到同样的位置。

(6) 在 `p2_hub.go` 末尾加上向设备发送消息的函数。第 1 期没有「按设备 ID 发送」的私有函数，`SendUpgrade` 等都是 `h.get(deviceID)` 取会话再调用 `(*session).send`，这里照同样写法：

```go
// sendHub delivers one message to a connected device. It reports false when
// the device is offline or the write failed.
func (h *Hub) sendHub(deviceID int64, m *ovpv1.HubMessage) bool {
	s := h.get(deviceID)
	return s != nil && s.send(m)
}
```

- [ ] **Step 5: 运行测试**

Run: `go test ./hub/ingest/ -run TestP2OverWebSocket -v`
Expected: PASS。

Run: `go test -tags nowebui ./hub/...`
Expected: 全部 `ok`（第 1 期原有测试不受影响）。

- [ ] **Step 6: 提交**

```bash
git add hub/ingest
git commit -m "feat(hub): accept capabilities, snapshots and log chunks from agents"
```

---

### Task 18: REST 与 SSE 接口（`hub/deep`）、OpenAPI、装配

**Files:**
- Create: `hub/deep/deep.go`
- Create: `hub/deep/snapshots.go`
- Create: `hub/deep/logs.go`
- Create: `hub/deep/deep_test.go`
- Modify: `proto/openapi.yaml`
- Modify: `hub/api/handlers_devices_read.go`（结构体 `deviceJSON`，函数 `toDeviceJSON`、`handleGetDevice`；接缝 S9）
- Modify: `hub/api/handlers_devices_write.go`（函数 `handlePatchDevice`；接缝 S9）
- Create: `hub/api/device_caps.go`
- Modify: `hub/cmd/ovp-hub/serve.go`（`// app:fields`、`ingest.Options` 字面量、`// wire:bus`、`// wire:api` 四处；字段 `a.bus`、`a.api`、`a.st`、`a.ing`、`a.clk` 为跨计划约定）

**Interfaces:**
- Consumes：
  - 第 1 期 `api`：`New(d Deps) *Server`、`Deps{Store, Ingest, Bus, Secret, Clock, Config}`、`(*Server).Handler() http.Handler`、`(*Server).Handle(pattern string, min auth.Role, h HandlerFunc)`、`type HandlerFunc func(w http.ResponseWriter, r *http.Request) error`、`WriteJSON(w, status, v)`、`Error(status int, code, message string) error`、`(*Server).Audit(r *http.Request, action, target string, detail any)`；路径参数用 `r.PathValue("id")`（第 1 期的 `Handle` 基于 `net/http` 的模式路由）
  - 第 1 期计划 4 的测试装配 `hub/hubtest`（规格 19.3）：`hubtest.New(t testing.TB, tweak ...func(*config.Config)) *Env`、`Env{Server *api.Server; Handler http.Handler; Store *store.Store; Clock *clock.Fake; …}`、`(*Env).Do(role auth.Role, method, path string, body any) *Response`（按 `proto/openapi.yaml` 校验响应）、`(*Env).Token(role auth.Role) string`、`Response{Status int; Header http.Header; Body []byte}`、`(*Response).JSON(v any)`、`(*Response).ErrorCode() string`、`hubtest.Anonymous`、`hubtest.StartMS`
  - 第 1 期 `auth.RoleViewer`、`auth.RoleOperator`；`stream.NewBus()`、`(*stream.Bus).Publish(topic, name string, data any)`、`(*stream.Bus).Subscribe(topics []string) (<-chan stream.Event, func())`、`stream.Event{Topic, Name string; Data []byte}`；`secret.Open(dataDir, envKey string) (*secret.Box, error)`；`store.ErrNotFound`、`(*store.Store).GetDevice`、`CreateDevice`、`SaveInventory`、`Write`、`Reader`；`ingest.New`、`ingest.NewToken`
  - Task 15：`(*store.Store).GetSnapshot(ctx, deviceID int64, kind string) ([]byte, int64, error)`、`DeviceCapabilities`、`SetDeviceCapabilities`
  - Task 16/17：`ingest.LogStream{ID uint64; DeviceID int64; C <-chan ingest.LogEvent}`、`ingest.LogEvent{Data []byte; EOF bool; Err string}`、`ingest.ErrAgentOffline`、`ingest.ErrTooManyStreams`、`ingest.ErrNoCapability`、`(*ingest.Hub).OpenLog(ctx, deviceID int64, name string, tail uint32, follow bool) (*ingest.LogStream, error)`、`(*ingest.Hub).CloseLog(s *ingest.LogStream)`、`ingest.Options.OnSnapshot`
  - Task 2：`validate.SnapshotKind(kind string) bool`、`validate.ContainerName(s string) bool`、`validate.MaxLogTail`
  - 第 1 期计划 4 的 `hub/api` 内部（接缝 S9）：`type deviceJSON struct`（schema `Device`）、`(*Server).toDeviceJSON(d *store.Device) deviceJSON`、`(*Server).deviceFromPath(r *http.Request) (*store.Device, error)`、`(*Server).handleGetDevice`、`(*Server).handlePatchDevice`、`s.d.Store`（`*store.Store`）、`latestJSON`、`pathID`、`cleanText`、`badRequest`、`maxNameLen`、`maxGroupLen`、`maxNoteLen`、`deviceTarget`
- Produces（包 `api`，接缝 S9）：`func (s *Server) toDeviceJSONWithCaps(ctx context.Context, d *store.Device) (deviceJSON, error)`；`deviceJSON` 新增字段 ``Capabilities []string `json:"capabilities"` ``，所有输出 `Device` 的接口都带非 `null` 的 `capabilities`
- Produces（包 `deep "github.com/tsix2019/omniviewplus/hub/deep"`）：
  - `type LogOpener interface { OpenLog(ctx context.Context, deviceID int64, name string, tail uint32, follow bool) (*ingest.LogStream, error); CloseLog(s *ingest.LogStream) }`（`*ingest.Hub` 满足它）
  - `func New(st *store.Store, logs LogOpener, clk clock.Clock) *Service`
  - `func (s *Service) RegisterRoutes(srv *api.Server)`
  - `func SnapshotPublisher(bus *stream.Bus) func(deviceID int64, kind string, updatedAtMS int64)`：赋给 `ingest.Options.OnSnapshot`
- 对外接口（计划 6 以此为准；完整定义见 Step 2 的 OpenAPI）：

**`GET /api/v1/devices/{id}/snapshots/{kind}`**（最低角色 viewer）。`kind` 为 `containers`、`smart`、`pools`、`services`。

```json
{"kind": "containers", "updated_at": 1790000000000, "data": {"total": 0, "truncated": false, "containers": []}}
```

| 状态 | `error.code` | 何时 |
|---|---|---|
| 400 | `bad_request` | `kind` 不是四种之一 |
| 404 | `not_found` | 设备不存在 |
| 404 | `snapshot_not_found` | 设备存在，但还没收到过这种快照（采集端不支持，或尚未上报） |

网页判断「该不该显示某个标签页」用设备详情的 `capabilities`（含 `snapshot.<kind>` 才显示），不要靠 404 试探。

**`GET /api/v1/devices/{id}/containers/{name}/logs?tail=&follow=`**（最低角色 operator）。`tail`：0–1000 的整数，缺省 100；`follow`：`true`/`false`/`1`/`0`，缺省 `true`。成功时响应 `200`、`Content-Type: text/event-stream`，事件如下，另外每 20 秒有一条注释行 `: ping` 保活：

```
event: log
data: {"ts":1790000000000,"text":"2026-12-10 12:00:00 GET / 200\n"}

event: eof
data: {"error":""}
```

- `log`：`ts` 是服务端收到这段日志的时间（Unix 毫秒）；`text` 是一段原始日志文本，可能包含多行，也可能在行中间结束（下一个事件接着写），标准输出与标准错误已合并。网页应把各事件的 `text` 依次拼接后再按 `\n` 切行，保留 ANSI 转义序列由前端自行处理。
- `eof`：流结束，之后连接关闭。`error` 为空串表示正常结束（`follow=false` 读完，或容器日志流自己结束）；否则是原因：`time limit reached`（满 30 分钟）、`agent disconnected`、`agent reconnected`、`client too slow`、`too many streams`（采集端一侧达到上限）、`container logs are disabled`，或容器运行时返回的错误文本（如容器不存在）。
- 浏览器的 `EventSource` 在连接关闭后会自动重连；收到 `eof` 后网页必须主动 `close()`。

打开流之前的错误（普通 JSON 错误响应）：

| 状态 | `error.code` | 何时 |
|---|---|---|
| 400 | `bad_request` | 容器名不匹配 `^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`；`tail` 不是 0–1000 的整数；`follow` 不是 `true`/`false`/`1`/`0`（参数校验失败统一用 `bad_request`，第 1 期规格 19.3；具体原因在 `error.message` 里） |
| 404 | `not_found` | 设备不存在 |
| 409 | `capability_missing` | 采集端没有声明 `logs.container` |
| 409 | `agent_offline` | 采集端不在线 |
| 429 | `too_many_streams` | 该采集端已有 4 个日志流 |

每次成功打开写一条审计日志：`action` = `container.logs`，`target` = `device:<id>`，`detail` = `{"container": "<name>", "tail": <n>, "follow": <bool>}`。

**SSE 主题 `device:<id>` 新增事件 `snapshot`**（经第 1 期的 `GET /api/v1/stream`）：数据 `{"kind": "containers", "updated_at": 1790000000000}`。只是通知，网页收到后重新请求快照接口。

**设备详情 `GET /api/v1/devices/{id}`** 的响应增加 `capabilities`（字符串数组，永不为 `null`），内容是采集端最近一次 `Hello` 声明的能力。

- [ ] **Step 1: 确认两个前提**

Run: `grep -rn "PathValue(" hub/api/ | head -3`
Expected: 至少一处命中（第 1 期用 `r.PathValue` 取路径参数）。没有命中时，按第 1 期取路径参数的实际方式改写本任务里的三处 `r.PathValue`。

Run: `go doc ./hub/hubtest Env.Do`
Expected: `func (e *Env) Do(role auth.Role, method, path string, body any) *Response`（Task 0 已核对过整个包；本任务的路由测试全部经它发请求，契约校验由 `Do` 完成，本包不直接导入 `kin-openapi`，也不自建装配）。

- [ ] **Step 2: 写 OpenAPI（必须先于测试）**

`hubtest` 的 `Do` 按 `proto/openapi.yaml` 校验路径、方法、状态码和响应体；路径不在描述里时测试会以「the path is not described」失败。所以先写描述，再写测试。需要登录的操作必须带 `x-min-role`（第 1 期的描述一致性测试会检查）。

在 `proto/openapi.yaml` 的 `paths:` 下加入下面两个路径。`Error` 是第 1 期已有的错误结构名（接缝 S10；名字不同就替换全部 `#/components/schemas/Error`）。

```yaml
  /api/v1/devices/{id}/snapshots/{kind}:
    get:
      operationId: getDeviceSnapshot
      summary: Latest state snapshot of one kind reported by the device's agent
      description: Minimum role viewer.
      tags: [devices]
      x-min-role: viewer
      parameters:
        - name: id
          in: path
          required: true
          schema: { type: string }
        - name: kind
          in: path
          required: true
          schema: { type: string }
          description: One of containers, smart, pools, services.
      responses:
        '200':
          description: The snapshot.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/SnapshotResponse' }
        '400':
          description: 'bad_request: kind is not a snapshot kind.'
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Error' }
        '401':
          description: Not authenticated.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Error' }
        '404':
          description: 'not_found: no such device. snapshot_not_found: the device has not reported this kind.'
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Error' }
  /api/v1/devices/{id}/containers/{name}/logs:
    get:
      operationId: streamContainerLogs
      summary: Live log stream of one container (server-sent events)
      description: |
        Minimum role operator. Every opened stream is written to the audit log
        (action container.logs). The response is a text/event-stream with two
        event types: "log" (data: LogEvent) and "eof" (data: LogEof, then the
        connection is closed). A comment line ": ping" is sent every 20 seconds.
        A stream is closed by the server after 30 minutes.
      tags: [devices]
      x-min-role: operator
      parameters:
        - name: id
          in: path
          required: true
          schema: { type: string }
        - name: name
          in: path
          required: true
          schema: { type: string }
          description: Container name, ^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$
        - name: tail
          in: query
          required: false
          schema: { type: string }
          description: Number of existing lines to send first, 0 to 1000. Default 100.
        - name: follow
          in: query
          required: false
          schema: { type: string }
          description: true (default) keeps streaming new output; false ends after the existing lines.
      responses:
        '200':
          description: Event stream.
          content:
            text/event-stream:
              schema: { type: string }
        '400':
          description: 'bad_request: invalid container name, tail or follow.'
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Error' }
        '401':
          description: Not authenticated.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Error' }
        '403':
          description: The role is below operator.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Error' }
        '404':
          description: 'not_found: no such device.'
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Error' }
        '409':
          description: 'capability_missing: the agent does not offer container logs. agent_offline: the agent is not connected.'
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Error' }
        '429':
          description: 'too_many_streams: the agent already serves 4 log streams.'
          content:
            application/json:
              schema: { $ref: '#/components/schemas/Error' }
```

路径参数与查询参数的 `schema` 故意写成 `string`：取值范围由处理器校验并返回文档中列出的错误码，契约测试只校验响应。日志接口成功时的 `text/event-stream` 响应不经 `Do` 校验（事件流不在 `Do` 的校验范围内，第 1 期规格 19.3），由测试自己断言响应头和事件内容；它的各种 JSON 错误响应仍由 `Do` 校验。

在 `components.schemas:` 下加入：

```yaml
    SnapshotResponse:
      type: object
      required: [kind, updated_at, data]
      properties:
        kind:
          type: string
          enum: [containers, smart, pools, services]
        updated_at:
          type: integer
          format: int64
          description: When the hub stored this snapshot, Unix milliseconds.
        data:
          description: The document for this kind, exactly as the agent sent it.
          oneOf:
            - $ref: '#/components/schemas/ContainersSnapshot'
            - $ref: '#/components/schemas/SmartSnapshot'
            - $ref: '#/components/schemas/PoolsSnapshot'
            - $ref: '#/components/schemas/ServicesSnapshot'
    ContainersSnapshot:
      type: object
      required: [total, truncated, containers]
      properties:
        total:
          type: integer
          description: Number of containers on the device.
        truncated:
          type: boolean
          description: True when containers holds only the first 200 by name.
        containers:
          type: array
          items: { $ref: '#/components/schemas/ContainerInfo' }
    ContainerInfo:
      type: object
      required: [id, name, image, state, health, created_at, ports, restarts]
      properties:
        id:
          type: string
          description: First 12 characters of the container id.
        name:
          type: string
          description: Name without the leading slash. Label of the container.* metrics and the {name} of the log endpoint.
        image: { type: string }
        state:
          type: string
          description: created, running, paused, restarting, removing, exited or dead.
        health:
          type: string
          description: Empty (no health check), starting, healthy or unhealthy.
        created_at:
          type: integer
          format: int64
          description: Unix milliseconds.
        ports:
          type: array
          items: { $ref: '#/components/schemas/ContainerPort' }
        restarts: { type: integer }
    ContainerPort:
      type: object
      required: [ip, private, public, proto]
      properties:
        ip:
          type: string
          description: Host address the port is published on; empty when not published.
        private: { type: integer }
        public:
          type: integer
          description: Host port; 0 when not published.
        proto:
          type: string
          description: tcp, udp or sctp.
    SmartSnapshot:
      type: object
      required: [disks]
      properties:
        disks:
          type: array
          items: { $ref: '#/components/schemas/SmartDisk' }
    SmartDisk:
      type: object
      required: [name, model, capacity, interface, rpm, supported, passed, attributes]
      properties:
        name:
          type: string
          description: Device name without /dev/. Label of the smart.* metrics.
        model: { type: string }
        capacity:
          type: integer
          format: int64
          description: Bytes.
        interface:
          type: string
          description: sata, nvme, scsi, or empty when unknown.
        rpm:
          type: integer
          description: 0 for solid-state or unknown.
        supported:
          type: boolean
          description: False when SMART data could not be read; then passed is false and attributes is empty.
        passed: { type: boolean }
        attributes:
          type: array
          items: { $ref: '#/components/schemas/SmartAttribute' }
    SmartAttribute:
      type: object
      required: [id, name, value, worst, thresh, raw]
      properties:
        id:
          type: integer
          description: ATA attribute id; 0 for NVMe health-log entries.
        name: { type: string }
        value: { type: integer }
        worst: { type: integer }
        thresh: { type: integer }
        raw: { type: string }
    PoolsSnapshot:
      type: object
      required: [pools]
      properties:
        pools:
          type: array
          items: { $ref: '#/components/schemas/PoolInfo' }
    PoolInfo:
      type: object
      required: [type, name, health, state, used, total, members]
      properties:
        type:
          type: string
          enum: [zfs, btrfs, md]
        name:
          type: string
          description: Pool name, btrfs mount point, or md device name. The pool.* metric label is "<type>:<name>".
        health:
          type: string
          enum: [ok, degraded, failed]
        state:
          type: string
          description: State text as given by the tool (ONLINE, DEGRADED, active, ...).
        used:
          type: integer
          format: int64
          description: Bytes; 0 for md.
        total:
          type: integer
          format: int64
          description: Bytes.
        members:
          type: array
          items: { $ref: '#/components/schemas/PoolMember' }
    PoolMember:
      type: object
      required: [name, state]
      properties:
        name: { type: string }
        state: { type: string }
    ServicesSnapshot:
      type: object
      required: [failed_units, pkg_manager, pkg_updates]
      properties:
        failed_units:
          type: array
          items: { $ref: '#/components/schemas/FailedUnit' }
        pkg_manager:
          type: string
          description: apt, dnf, apk, opkg, or empty when none is supported.
        pkg_updates:
          type: integer
          description: Number of upgradable packages; -1 when unknown.
    FailedUnit:
      type: object
      required: [unit, description]
      properties:
        unit: { type: string }
        description: { type: string }
    LogEvent:
      type: object
      description: Data of the "log" event of the container log stream.
      required: [ts, text]
      properties:
        ts:
          type: integer
          format: int64
          description: When the hub received this piece, Unix milliseconds.
        text:
          type: string
          description: Raw log text. May hold several lines or end in the middle of one; concatenate the events, then split at newlines.
    LogEof:
      type: object
      description: Data of the "eof" event of the container log stream.
      required: [error]
      properties:
        error:
          type: string
          description: Empty on a normal end, otherwise the reason.
```

设备详情 `DeviceDetail.device`、新建设备 `DeviceCreated.device` 和 `PATCH /api/v1/devices/{id}` 的响应都引用第 1 期计划 4 的 `components.schemas.Device`（接缝 S9/S10）。把 `Device` 整个替换为下面的版本（`properties:` 末尾加 `capabilities`，并加进 `required`）；Step 6 保证三个接口都输出该字段（在 Step 6 完成之前，第 1 期的设备契约测试会因缺少 `capabilities` 而失败，这是预期的；Step 7 时全部通过）：

```yaml
    Device:
      type: object
      required: [id, name, group, note, hostname, os, arch, platform, kernel, agent_version, install_type,
                 unsupported, last_seen, last_ip, created_at, online, status, capabilities]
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
        capabilities:
          type: array
          items: { type: string }
          description: Capabilities announced by the agent in its last Hello, e.g. snapshot.containers, logs.container.
```

如果 `GET /api/v1/stream` 的说明里列有各主题的事件表，在 `device:<id>` 一行后补上事件 `snapshot`，数据 `{kind, updated_at}`。

- [ ] **Step 3: 写失败的测试**

测试经第 1 期计划 4 的 `hub/hubtest` 发请求：`e.Do(role, method, path, nil)` 用该角色的 API 令牌认证，并按 `proto/openapi.yaml` 校验响应（不符合时 `t.Errorf`）。`hubtest.New` 已建好 `admin`、`operator`、`viewer` 三个用户和令牌，测试不再自己往 `users`、`api_tokens` 插行。日志流要在连接还开着时逐条读事件，`Do`/`DoRaw` 都是等处理器返回后才给出完整响应，所以本文件自带一个辅助函数 `openSSE`：对同一个 `e.Handler` 起一个 `httptest.Server`，用 `e.Token(role)` 认证。

Create `hub/deep/deep_test.go`:

```go
package deep_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/deep"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/hub/stream"
)

// fakeLogs stands in for *ingest.Hub.
type fakeLogs struct {
	mu     sync.Mutex
	err    error
	ch     chan ingest.LogEvent
	opened []string // "<device>/<name>/<tail>/<follow>"
	closed int
}

func (f *fakeLogs) OpenLog(_ context.Context, deviceID int64, name string, tail uint32, follow bool) (*ingest.LogStream, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	f.opened = append(f.opened, fmt.Sprintf("%d/%s/%d/%t", deviceID, name, tail, follow))
	f.ch = make(chan ingest.LogEvent, 16)
	return &ingest.LogStream{ID: 1, DeviceID: deviceID, C: f.ch}, nil
}

func (f *fakeLogs) CloseLog(*ingest.LogStream) {
	f.mu.Lock()
	f.closed++
	f.mu.Unlock()
}

func (f *fakeLogs) state() (opened []string, closed int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.opened...), f.closed
}

func (f *fakeLogs) stream(t *testing.T) chan ingest.LogEvent {
	t.Helper()
	var ch chan ingest.LogEvent
	eventually(t, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		ch = f.ch
		return ch != nil
	})
	return ch
}

// env is a hubtest hub with the deep routes registered on it, one device and
// a fake log source. Ordinary requests go through Do, which authenticates
// with the role's API token and checks the response against openapi.yaml.
// Streaming requests go through srv, a real HTTP server on the same handler:
// Do and DoRaw record a response to its end and cannot read an event stream
// while it is still open.
type env struct {
	*hubtest.Env
	logs   *fakeLogs
	srv    *httptest.Server
	device int64
}

func eventually(t *testing.T, step func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !step() {
		if time.Now().After(deadline) {
			t.Fatal("condition not reached within 5s")
		}
		runtime.Gosched()
	}
}

func newEnv(t *testing.T) *env {
	t.Helper()
	h := hubtest.New(t)
	logs := &fakeLogs{}
	deep.New(h.Store, logs, h.Clock).RegisterRoutes(h.Server)
	srv := httptest.NewServer(h.Handler)
	t.Cleanup(srv.Close)

	_, devHash := ingest.NewToken(ingest.PrefixDevice)
	id, err := h.Store.CreateDevice(context.Background(), "nas", "", devHash, "")
	if err != nil {
		t.Fatal(err)
	}
	return &env{Env: h, logs: logs, srv: srv, device: id}
}

func TestSnapshotEndpoint(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	base := fmt.Sprintf("/api/v1/devices/%d/snapshots/", e.device)
	docs := map[string]string{
		"containers": `{"total":1,"truncated":false,"containers":[{"id":"8dfafdbc3a40","name":"web","image":"nginx:1.27","state":"running","health":"healthy","created_at":1789000000000,"ports":[{"ip":"0.0.0.0","private":80,"public":8080,"proto":"tcp"}],"restarts":2}]}`,
		"smart":      `{"disks":[{"name":"sda","model":"WDC WD40EFRX","capacity":4000787030016,"interface":"sata","rpm":5400,"supported":true,"passed":true,"attributes":[{"id":5,"name":"Reallocated_Sector_Ct","value":200,"worst":200,"thresh":140,"raw":"8"}]}]}`,
		"pools":      `{"pools":[{"type":"zfs","name":"tank","health":"ok","state":"ONLINE","used":1,"total":2,"members":[{"name":"sda","state":"ONLINE"}]}]}`,
		"services":   `{"failed_units":[{"unit":"nginx.service","description":"web server"}],"pkg_manager":"apt","pkg_updates":3}`,
	}
	for kind, doc := range docs {
		if err := e.Store.SaveInventory(ctx, e.device, kind, []byte(doc)); err != nil {
			t.Fatal(err)
		}
		resp := e.Do(auth.RoleViewer, "GET", base+kind, nil) // also checked against openapi.yaml
		if resp.Status != 200 {
			t.Fatalf("%s: status %d: %s", kind, resp.Status, resp.Body)
		}
		var got struct {
			Kind      string          `json:"kind"`
			UpdatedAt int64           `json:"updated_at"`
			Data      json.RawMessage `json:"data"`
		}
		resp.JSON(&got)
		if got.Kind != kind || got.UpdatedAt <= 0 || string(got.Data) != doc {
			t.Fatalf("%s: response = %s", kind, resp.Body)
		}
	}
}

func TestSnapshotEndpointErrors(t *testing.T) {
	e := newEnv(t)
	base := fmt.Sprintf("/api/v1/devices/%d/snapshots/", e.device)
	cases := []struct {
		path   string
		status int
		code   string
	}{
		{base + "containers", 404, "snapshot_not_found"},
		{base + "hardware", 400, "bad_request"},
		{base + "bogus", 400, "bad_request"},
		{"/api/v1/devices/99999/snapshots/smart", 404, "not_found"},
		{"/api/v1/devices/abc/snapshots/smart", 404, "not_found"},
	}
	for _, c := range cases {
		resp := e.Do(auth.RoleViewer, "GET", c.path, nil)
		if resp.Status != c.status || resp.ErrorCode() != c.code {
			t.Errorf("GET %s -> %d %s, want %d %s", c.path, resp.Status, resp.Body, c.status, c.code)
		}
	}
	if resp := e.Do(hubtest.Anonymous, "GET", base+"containers", nil); resp.Status != 401 {
		t.Errorf("unauthenticated: status %d, want 401", resp.Status)
	}
}

func TestLogsRequiresOperator(t *testing.T) {
	e := newEnv(t)
	path := fmt.Sprintf("/api/v1/devices/%d/containers/web/logs", e.device)
	if resp := e.Do(auth.RoleViewer, "GET", path, nil); resp.Status != 403 {
		t.Fatalf("viewer: status %d (%s), want 403", resp.Status, resp.Body)
	}
	if resp := e.Do(hubtest.Anonymous, "GET", path, nil); resp.Status != 401 {
		t.Fatalf("unauthenticated: status %d, want 401", resp.Status)
	}
	if opened, _ := e.logs.state(); len(opened) != 0 {
		t.Fatalf("a stream was opened without permission: %v", opened)
	}
}

func TestLogsRequestErrors(t *testing.T) {
	e := newEnv(t)
	base := fmt.Sprintf("/api/v1/devices/%d/containers/", e.device)
	cases := []struct {
		path   string
		open   error
		status int
		code   string
	}{
		{base + "-bad/logs", nil, 400, "bad_request"},
		{base + "a%20b/logs", nil, 400, "bad_request"},
		{base + "web/logs?tail=1001", nil, 400, "bad_request"},
		{base + "web/logs?tail=-1", nil, 400, "bad_request"},
		{base + "web/logs?tail=ten", nil, 400, "bad_request"},
		{base + "web/logs?follow=maybe", nil, 400, "bad_request"},
		{"/api/v1/devices/99999/containers/web/logs", nil, 404, "not_found"},
		{base + "web/logs", ingest.ErrNoCapability, 409, "capability_missing"},
		{base + "web/logs", ingest.ErrAgentOffline, 409, "agent_offline"},
		{base + "web/logs", ingest.ErrTooManyStreams, 429, "too_many_streams"},
		{base + "web/logs", store.ErrNotFound, 404, "not_found"},
	}
	for _, c := range cases {
		e.logs.mu.Lock()
		e.logs.err = c.open
		e.logs.mu.Unlock()
		resp := e.Do(auth.RoleOperator, "GET", c.path, nil)
		if resp.Status != c.status || resp.ErrorCode() != c.code {
			t.Errorf("GET %s -> %d %s, want %d %s", c.path, resp.Status, resp.Body, c.status, c.code)
		}
	}
	if opened, _ := e.logs.state(); len(opened) != 0 {
		t.Fatalf("streams opened by failing requests: %v", opened)
	}
	// Nothing is audited when no stream was opened.
	var n int
	if err := e.Store.Reader().QueryRow(`SELECT count(*) FROM audit_log WHERE action = 'container.logs'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("audit rows = %d, want 0", n)
	}
}

// sse is one parsed server-sent event; a comment line has Event == ":".
type sse struct{ Event, Data string }

// openSSE starts a streaming request as the given role and returns the
// response plus a channel of parsed events. The channel is closed when the
// body ends. Event streams are outside what hubtest's Do validates, so the
// tests assert the headers and events themselves.
func (e *env) openSSE(t *testing.T, ctx context.Context, role auth.Role, path string) (*http.Response, <-chan sse) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, "GET", e.srv.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+e.Token(role))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	out := make(chan sse, 64)
	go func() {
		defer close(out)
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
		var cur sse
		for sc.Scan() {
			line := sc.Text()
			switch {
			case strings.HasPrefix(line, ":"):
				out <- sse{Event: ":", Data: strings.TrimSpace(line[1:])}
			case strings.HasPrefix(line, "event: "):
				cur.Event = line[len("event: "):]
			case strings.HasPrefix(line, "data: "):
				cur.Data = line[len("data: "):]
			case line == "" && cur.Event != "":
				out <- cur
				cur = sse{}
			}
		}
	}()
	return resp, out
}

func next(t *testing.T, ch <-chan sse) (sse, bool) {
	t.Helper()
	select {
	case ev, ok := <-ch:
		return ev, ok
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for an SSE event")
		return sse{}, false
	}
}

func TestLogsStream(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	path := fmt.Sprintf("/api/v1/devices/%d/containers/web/logs", e.device)
	resp, events := e.openSSE(t, ctx, auth.RoleOperator, path)
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("Content-Type = %q", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("Cache-Control = %q", cc)
	}

	ch := e.logs.stream(t)
	if opened, _ := e.logs.state(); len(opened) != 1 || opened[0] != fmt.Sprintf("%d/web/100/true", e.device) {
		t.Fatalf("OpenLog args = %v, want defaults tail=100 follow=true", opened)
	}

	type logData struct {
		TS   int64  `json:"ts"`
		Text string `json:"text"`
	}
	readLog := func() logData {
		ev, ok := next(t, events)
		if !ok || ev.Event != "log" {
			t.Fatalf("event = %+v ok=%v, want a log event", ev, ok)
		}
		var d logData
		if err := json.Unmarshal([]byte(ev.Data), &d); err != nil {
			t.Fatalf("log data %q: %v", ev.Data, err)
		}
		return d
	}

	ch <- ingest.LogEvent{Data: []byte("hello\nworld\n")}
	if d := readLog(); d.Text != "hello\nworld\n" || d.TS != hubtest.StartMS {
		t.Fatalf("log = %+v", d)
	}

	// A multi-byte character split across two chunks is reassembled.
	zhong := "中" // 3 bytes in UTF-8
	ch <- ingest.LogEvent{Data: []byte("a" + zhong[:2])}
	if d := readLog(); d.Text != "a" {
		t.Fatalf("log = %+v, want the incomplete character held back", d)
	}
	ch <- ingest.LogEvent{Data: []byte(zhong[2:] + "\n")}
	if d := readLog(); d.Text != zhong+"\n" {
		t.Fatalf("log = %+v", d)
	}

	// Invalid bytes never break the JSON.
	ch <- ingest.LogEvent{Data: []byte("bad\xff\xfe\n")}
	if d := readLog(); d.Text != "bad"+string(rune(0xFFFD))+"\n" { // one replacement character for the invalid run
		t.Fatalf("log = %q", d.Text)
	}

	// The final chunk may carry data and the reason.
	ch <- ingest.LogEvent{Data: []byte("bye\n"), EOF: true, Err: "time limit reached"}
	if d := readLog(); d.Text != "bye\n" {
		t.Fatalf("log = %+v", d)
	}
	ev, ok := next(t, events)
	if !ok || ev.Event != "eof" || ev.Data != `{"error":"time limit reached"}` {
		t.Fatalf("event = %+v", ev)
	}
	if _, ok := next(t, events); ok {
		t.Fatal("the response must end after eof")
	}
	eventually(t, func() bool { _, closed := e.logs.state(); return closed == 1 })

	// One audit entry per opened stream.
	var action, target, detail string
	eventually(t, func() bool {
		err := e.Store.Reader().QueryRow(
			`SELECT action, target, detail FROM audit_log WHERE action = 'container.logs'`).Scan(&action, &target, &detail)
		return err == nil
	})
	if target != fmt.Sprintf("device:%d", e.device) {
		t.Fatalf("audit target = %q", target)
	}
	var d struct {
		Container string `json:"container"`
		Tail      int    `json:"tail"`
		Follow    bool   `json:"follow"`
	}
	if err := json.Unmarshal([]byte(detail), &d); err != nil || d.Container != "web" || d.Tail != 100 || !d.Follow {
		t.Fatalf("audit detail = %s", detail)
	}
}

func TestLogsQueryParameters(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	path := fmt.Sprintf("/api/v1/devices/%d/containers/my-app_1.web/logs?tail=0&follow=false", e.device)
	_, events := e.openSSE(t, ctx, auth.RoleOperator, path)
	ch := e.logs.stream(t)
	if opened, _ := e.logs.state(); opened[0] != fmt.Sprintf("%d/my-app_1.web/0/false", e.device) {
		t.Fatalf("OpenLog args = %v", opened)
	}
	close(ch) // the stream was ended without a final event
	if ev, ok := next(t, events); ok {
		t.Fatalf("unexpected event %+v", ev)
	}
}

func TestLogsClientDisconnectClosesStream(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	path := fmt.Sprintf("/api/v1/devices/%d/containers/web/logs", e.device)
	_, events := e.openSSE(t, ctx, auth.RoleOperator, path)
	ch := e.logs.stream(t)
	ch <- ingest.LogEvent{Data: []byte("x\n")}
	if ev, _ := next(t, events); ev.Event != "log" {
		t.Fatalf("event = %+v", ev)
	}
	cancel() // the browser goes away
	eventually(t, func() bool { _, closed := e.logs.state(); return closed == 1 })
}

func TestLogsKeepAlive(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	path := fmt.Sprintf("/api/v1/devices/%d/containers/web/logs", e.device)
	_, events := e.openSSE(t, ctx, auth.RoleOperator, path)
	e.logs.stream(t)
	var got sse
	eventually(t, func() bool {
		e.Clock.Advance(20 * time.Second)
		select {
		case got = <-events:
			return true
		default:
			return false
		}
	})
	if got.Event != ":" || got.Data != "ping" {
		t.Fatalf("event = %+v, want a ': ping' comment", got)
	}
}

func TestSnapshotPublisher(t *testing.T) {
	bus := stream.NewBus()
	events, cancel := bus.Subscribe([]string{"device:7"})
	defer cancel()
	deep.SnapshotPublisher(bus)(7, "smart", 1790000000123)
	select {
	case ev := <-events:
		if ev.Topic != "device:7" || ev.Name != "snapshot" || string(ev.Data) != `{"kind":"smart","updated_at":1790000000123}` {
			t.Fatalf("event = %+v data=%s", ev, ev.Data)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no event published")
	}
}

func TestDeviceDetailHasCapabilities(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	path := fmt.Sprintf("/api/v1/devices/%d", e.device)

	// Do checks both responses against the device schema in openapi.yaml,
	// where capabilities is now a required array of strings.
	resp := e.Do(auth.RoleViewer, "GET", path, nil)
	if resp.Status != 200 {
		t.Fatalf("status %d: %s", resp.Status, resp.Body)
	}
	if !strings.Contains(string(resp.Body), `"capabilities":[]`) {
		t.Fatalf("a device that never connected must have \"capabilities\":[] — got %s", resp.Body)
	}

	if err := e.Store.SetDeviceCapabilities(ctx, e.device, []string{"snapshot.containers", "logs.container"}); err != nil {
		t.Fatal(err)
	}
	resp = e.Do(auth.RoleViewer, "GET", path, nil)
	if !strings.Contains(string(resp.Body), `"capabilities":["snapshot.containers","logs.container"]`) {
		t.Fatalf("capabilities missing: %s", resp.Body)
	}
}
```

- [ ] **Step 4: 运行，确认失败**

Run: `go test ./hub/deep/`
Expected: 编译失败，`package github.com/tsix2019/omniviewplus/hub/deep is not in std` 或 `undefined: deep.New`。

- [ ] **Step 5: 实现 `hub/deep`**

Create `hub/deep/deep.go`:

```go
// Package deep serves the v0.2 device endpoints: state snapshots and live
// container logs.
package deep

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/hub/stream"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// LogOpener is the part of *ingest.Hub the log endpoint needs.
type LogOpener interface {
	OpenLog(ctx context.Context, deviceID int64, name string, tail uint32, follow bool) (*ingest.LogStream, error)
	CloseLog(s *ingest.LogStream)
}

type Service struct {
	st   *store.Store
	logs LogOpener
	clk  clock.Clock
	srv  *api.Server
}

func New(st *store.Store, logs LogOpener, clk clock.Clock) *Service {
	return &Service{st: st, logs: logs, clk: clk}
}

func (s *Service) RegisterRoutes(srv *api.Server) {
	s.srv = srv
	srv.Handle("GET /api/v1/devices/{id}/snapshots/{kind}", auth.RoleViewer, s.getSnapshot)
	srv.Handle("GET /api/v1/devices/{id}/containers/{name}/logs", auth.RoleOperator, s.containerLogs)
}

type snapshotEvent struct {
	Kind      string `json:"kind"`
	UpdatedAt int64  `json:"updated_at"`
}

// SnapshotPublisher returns the ingest.Options.OnSnapshot callback: it tells
// subscribers of the device topic that a snapshot changed.
func SnapshotPublisher(bus *stream.Bus) func(deviceID int64, kind string, updatedAtMS int64) {
	return func(deviceID int64, kind string, updatedAtMS int64) {
		bus.Publish("device:"+strconv.FormatInt(deviceID, 10), "snapshot", snapshotEvent{Kind: kind, UpdatedAt: updatedAtMS})
	}
}

func errDeviceNotFound() error {
	return api.Error(http.StatusNotFound, "not_found", "device not found")
}

// deviceID parses {id} and makes sure the device exists.
func (s *Service) deviceID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, errDeviceNotFound()
	}
	if _, err := s.st.GetDevice(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return 0, errDeviceNotFound()
		}
		return 0, err
	}
	return id, nil
}
```

Create `hub/deep/snapshots.go`:

```go
package deep

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

type snapshotResponse struct {
	Kind      string          `json:"kind"`
	UpdatedAt int64           `json:"updated_at"`
	Data      json.RawMessage `json:"data"`
}

func (s *Service) getSnapshot(w http.ResponseWriter, r *http.Request) error {
	kind := r.PathValue("kind")
	if !validate.SnapshotKind(kind) {
		return api.Error(http.StatusBadRequest, "bad_request", "kind must be one of containers, smart, pools, services")
	}
	id, err := s.deviceID(r)
	if err != nil {
		return err
	}
	data, at, err := s.st.GetSnapshot(r.Context(), id, kind)
	if errors.Is(err, store.ErrNotFound) {
		return api.Error(http.StatusNotFound, "snapshot_not_found", "the device has not reported this snapshot")
	}
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, snapshotResponse{Kind: kind, UpdatedAt: at, Data: data})
	return nil
}
```

Create `hub/deep/logs.go`:

```go
package deep

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

const (
	defaultLogTail = 100
	ssePing        = 20 * time.Second
)

type logEvent struct {
	TS   int64  `json:"ts"`
	Text string `json:"text"`
}

type eofEvent struct {
	Error string `json:"error"`
}

// splitUTF8 cuts b so that the first part does not end in the middle of a
// UTF-8 sequence. rest holds the at most three bytes of the unfinished one.
func splitUTF8(b []byte) (complete, rest []byte) {
	for i := 1; i < utf8.UTFMax && i <= len(b); i++ {
		c := b[len(b)-i]
		if !utf8.RuneStart(c) {
			continue // continuation byte: keep looking for its lead byte
		}
		need := 1
		switch {
		case c >= 0xF0:
			need = 4
		case c >= 0xE0:
			need = 3
		case c >= 0xC0:
			need = 2
		}
		if i < need {
			return b[:len(b)-i], b[len(b)-i:]
		}
		break
	}
	return b, nil
}

func parseLogQuery(r *http.Request) (tail uint32, follow bool, err error) {
	q := r.URL.Query()
	tail, follow = defaultLogTail, true
	if v := q.Get("tail"); v != "" {
		n, perr := strconv.ParseUint(v, 10, 32)
		if perr != nil || n > validate.MaxLogTail {
			return 0, false, api.Error(http.StatusBadRequest, "bad_request", "tail must be an integer between 0 and 1000")
		}
		tail = uint32(n)
	}
	switch q.Get("follow") {
	case "", "true", "1":
	case "false", "0":
		follow = false
	default:
		return 0, false, api.Error(http.StatusBadRequest, "bad_request", "follow must be true or false")
	}
	return tail, follow, nil
}

func (s *Service) containerLogs(w http.ResponseWriter, r *http.Request) error {
	name := r.PathValue("name")
	if !validate.ContainerName(name) {
		return api.Error(http.StatusBadRequest, "bad_request", "invalid container name")
	}
	tail, follow, err := parseLogQuery(r)
	if err != nil {
		return err
	}
	id, err := s.deviceID(r)
	if err != nil {
		return err
	}

	stream, err := s.logs.OpenLog(r.Context(), id, name, tail, follow)
	switch {
	case err == nil:
	case errors.Is(err, store.ErrNotFound):
		return errDeviceNotFound()
	case errors.Is(err, ingest.ErrNoCapability):
		return api.Error(http.StatusConflict, "capability_missing", "the agent does not support container logs")
	case errors.Is(err, ingest.ErrAgentOffline):
		return api.Error(http.StatusConflict, "agent_offline", "the agent is offline")
	case errors.Is(err, ingest.ErrTooManyStreams):
		return api.Error(http.StatusTooManyRequests, "too_many_streams", "this agent already serves 4 log streams")
	default:
		return err
	}
	defer s.logs.CloseLog(stream)

	s.srv.Audit(r, "container.logs", "device:"+strconv.FormatInt(id, 10),
		map[string]any{"container": name, "tail": tail, "follow": follow})

	// From here on the response is a stream: errors can no longer be
	// reported as JSON, so the handler always returns nil.
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{}) // a log stream outlives the server's write timeout
	w.WriteHeader(http.StatusOK)
	if rc.Flush() != nil {
		return nil
	}
	emit := func(event string, v any) bool {
		js, err := json.Marshal(v)
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, js); err != nil {
			return false
		}
		return rc.Flush() == nil
	}

	ping := s.clk.NewTicker(ssePing)
	defer ping.Stop()
	var carry []byte
	for {
		select {
		case <-r.Context().Done():
			return nil
		case <-ping.C():
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil || rc.Flush() != nil {
				return nil
			}
		case ev, ok := <-stream.C:
			if !ok {
				return nil
			}
			buf := append(carry, ev.Data...)
			text := buf
			carry = nil
			if !ev.EOF {
				var rest []byte
				text, rest = splitUTF8(buf)
				carry = append([]byte(nil), rest...)
			}
			if len(text) > 0 {
				out := logEvent{TS: s.clk.Now().UnixMilli(), Text: strings.ToValidUTF8(string(text), string(utf8.RuneError))}
				if !emit("log", out) {
					return nil
				}
			}
			if ev.EOF {
				emit("eof", eofEvent{Error: ev.Err})
				return nil
			}
		}
	}
}
```

- [ ] **Step 6: 设备详情增加 `capabilities`（接缝 S9）**

第 1 期计划 4 中输出 schema `Device` 的是 `hub/api/handlers_devices_read.go` 的结构体 `deviceJSON`，由 `(*Server).toDeviceJSON(d *store.Device) deviceJSON` 组装；它有三处调用：`handleGetDevice`（详情）、`handleCreateDevice`、`handlePatchDevice`（后两个在 `hub/api/handlers_devices_write.go`）。第 1 期没有设备列表接口（概览用 `deviceSummaryJSON`，不受影响）。改动如下：

(1) `hub/api/handlers_devices_read.go`：把结构体 `deviceJSON` 整个替换为（末尾加 `Capabilities`）：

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
	Capabilities []string `json:"capabilities"` // v0.2; never null
}
```

(2) 同一文件：把 `toDeviceJSON` 整个替换为（`Capabilities` 默认空数组，所以新建设备的响应也合乎 schema——新设备从未连接过，能力本来就为空）：

```go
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
		Online: online, Status: status, Capabilities: []string{},
	}
}
```

(3) 新建 `hub/api/device_caps.go`：

```go
package api

import (
	"context"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// toDeviceJSONWithCaps is toDeviceJSON plus the capabilities the agent
// announced in its last Hello (v0.2, devices.capabilities).
func (s *Server) toDeviceJSONWithCaps(ctx context.Context, d *store.Device) (deviceJSON, error) {
	out := s.toDeviceJSON(d)
	caps, err := s.d.Store.DeviceCapabilities(ctx, d.ID)
	if err != nil {
		return deviceJSON{}, err
	}
	out.Capabilities = caps // never nil (Task 15)
	return out, nil
}
```

(4) `hub/api/handlers_devices_read.go`：把 `handleGetDevice` 整个替换为：

```go
func (s *Server) handleGetDevice(w http.ResponseWriter, r *http.Request) error {
	d, err := s.deviceFromPath(r)
	if err != nil {
		return err
	}
	dev, err := s.toDeviceJSONWithCaps(r.Context(), d)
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
	WriteJSON(w, http.StatusOK, map[string]any{"device": dev, "latest": items})
	return nil
}
```

(5) `hub/api/handlers_devices_write.go`：把 `handlePatchDevice` 整个替换为（只有最后的输出改用 `toDeviceJSONWithCaps`）：

```go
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
	dev, err := s.toDeviceJSONWithCaps(r.Context(), d)
	if err != nil {
		return err
	}
	WriteJSON(w, http.StatusOK, dev)
	return nil
}
```

`handleCreateDevice` 不改（它用 `toDeviceJSON`，输出 `"capabilities":[]`）。若执行时这几个函数除上述改动外与第 1 期计划 4 的版本不同（说明之后有计划改过），保留现有代码，只做同样的三处替换：结构体加字段、`toDeviceJSON` 填 `[]string{}`、两个处理器改用 `toDeviceJSONWithCaps`。

- [ ] **Step 7: 运行测试**

Run: `go test ./hub/deep/ -v`
Expected: `TestSnapshotEndpoint`、`TestSnapshotEndpointErrors`、`TestLogsRequiresOperator`、`TestLogsRequestErrors`、`TestLogsStream`、`TestLogsQueryParameters`、`TestLogsClientDisconnectClosesStream`、`TestLogsKeepAlive`、`TestSnapshotPublisher`、`TestDeviceDetailHasCapabilities` 全部 PASS。

若 `TestLogsRequiresOperator` 得到的不是 403/401 而是别的状态码，说明第 1 期对「角色不足」「未登录」用了不同的状态码——以第 1 期规格为准核对，不要改测试去迁就实现。若失败信息以 `hubtest:` 开头并含 `violates proto/openapi.yaml`，是响应与 Step 2 的描述不一致：修处理器或描述，不要把 `Do` 换成 `DoRaw` 来绕过。

- [ ] **Step 8: 装配进 `ovp-hub serve`（接缝 S9）**

`hub/cmd/ovp-hub/serve.go` 的扩展点是注释标记，装配顺序为 `stream.NewBus` → `ingest.New` → `api.New` → …（第 1 期规格 19.2）。app 字段名是跨计划约定，原样使用：事件总线 `a.bus`（`*stream.Bus`，第 1 期计划 4 在 `// wire:bus` 之后创建）、REST 服务器 `a.api`（`*api.Server`，第 1 期计划 4 在 `// wire:api` 之后创建），以及 `a.st`、`a.ing`、`a.clk`。第 1 期把 `ingest.Options` 的回调接成「遍历回调切片」的形式（`a.reportSinks` 等，只能在开始监听前追加）；快照回调沿用同一做法。做四处改动：

1. 在 `// app:fields` 标记处（标记行保留，新行加在它上面）追加成员：

```go
	snapshotSinks []func(deviceID int64, kind string, updatedAtMS int64) // v0.2; append before listening
```

2. 在构造 `ingest.Options` 的字面量里追加字段（与 `OnReport` 遍历 `a.reportSinks` 的写法并列）：

```go
		OnSnapshot: func(deviceID int64, kind string, updatedAtMS int64) {
			for _, fn := range a.snapshotSinks {
				fn(deviceID, kind, updatedAtMS)
			}
		},
```

3. `// wire:bus` 段：在第 1 期计划 4 写在该标记之后的代码（`a.bus = stream.NewBus()` 等）之后、`a.ing = ingest.New(...)` 那一行的上一行追加（标记行保留）：

```go
	// deep (phase-2 plan 1): publish snapshot updates on the event bus.
	a.snapshotSinks = append(a.snapshotSinks, deep.SnapshotPublisher(a.bus))
```

4. `// wire:api` 段：在第 1 期计划 4 写在该标记之后的代码（`a.api = api.New(...)` 等）之后、`// wire:alert` 标记的上一行追加（标记行保留）：

```go
	// deep (phase-2 plan 1): snapshot and container-log routes.
	deep.New(a.st, a.ing, a.clk).RegisterRoutes(a.api)
```

导入 `"github.com/tsix2019/omniviewplus/hub/deep"`。计划 3、4 若也需要快照通知，向 `a.snapshotSinks` 追加即可，不必再改 `ingest.Options`。

Run: `go build -tags nowebui ./... && go vet -tags nowebui ./hub/... && go test -tags nowebui ./hub/...`
Expected: 全部 `ok`。第 1 期如果有「openapi.yaml 中的每个路径都有处理器、每个处理器都在 openapi.yaml 中」的全量契约测试，它此时也应通过——两个新路径两边都有。

- [ ] **Step 9: 提交**

```bash
git add hub/deep proto/openapi.yaml hub/api hub/cmd
git commit -m "feat(hub): add snapshot endpoint and container log stream"
```

---

### Task 19: 整体验证、真机验证记录、配置文档

**Files:**
- Create: `docs/verification/v0.2-hardware-containers.md`
- Modify: 文档站点里采集端配置参考页（中、英各一页；用 `grep -rln "OVP_PUBLIC_IP_URL" site/ docs/` 定位）

**Interfaces:**
- Consumes：Task 1–18 的全部成果；`ovp-agent diagnose`（Task 14）；`GET /api/v1/devices/{id}/snapshots/{kind}`、`GET /api/v1/devices/{id}/containers/{name}/logs`（Task 18）。
- Produces：验证记录文件（规格第 12 节验收标准 1、2、3、9 的证据）；三个新配置项的用户文档。

- [ ] **Step 1: 全量测试**

Run: `go build -tags nowebui ./... && go vet -tags nowebui ./... && go test -tags nowebui ./...`
Expected: 全部 `ok`，没有 `FAIL`。

Run: `go vet -tags ovp_lite ./agent/... && go test -tags ovp_lite ./agent/...`
Expected: 全部 `ok`。

Run（Linux 或 macOS，需要 C 编译器）: `CGO_ENABLED=1 go test -race ./agent/deep/ ./agent/collector/ ./agent/dockerapi/... ./hub/ingest/ ./hub/deep/`
Expected: 全部 `ok`，没有 `DATA RACE`。

- [ ] **Step 2: 交叉编译与精简构建体积**

Run:

```bash
for target in linux/amd64 linux/arm64 linux/arm linux/mipsle linux/riscv64 windows/amd64 darwin/arm64; do
  GOOS=${target%/*} GOARCH=${target#*/} CGO_ENABLED=0 go build -o /dev/null ./agent/cmd/ovp-agent || echo "FAILED agent $target"
  GOOS=${target%/*} GOARCH=${target#*/} CGO_ENABLED=0 go build -tags ovp_lite -o /dev/null ./agent/cmd/ovp-agent || echo "FAILED agent-lite $target"
done
for target in linux/amd64 linux/arm64; do
  GOOS=${target%/*} GOARCH=${target#*/} CGO_ENABLED=0 go build -tags nowebui -o /dev/null ./hub/cmd/ovp-hub || echo "FAILED hub $target"
done
```

Expected: 没有任何 `FAILED` 行。

Run:

```bash
GOOS=linux GOARCH=mipsle CGO_ENABLED=0 go build -ldflags "-s -w" -o /tmp/agent-full ./agent/cmd/ovp-agent
GOOS=linux GOARCH=mipsle CGO_ENABLED=0 go build -ldflags "-s -w" -tags ovp_lite -o /tmp/agent-lite ./agent/cmd/ovp-agent
ls -l /tmp/agent-full /tmp/agent-lite
```

Expected: `agent-lite` 不大于 `agent-full`。把两个字节数记进 Step 4 的验证记录。（`ovp_lite` 排除的五个采集器只用标准库和本仓库代码，体积差主要来自 `agent/dockerapi` 与各解析器，预期在几百 KiB 量级；若 `agent-lite` 反而更大，说明某个占位文件引入了不该有的依赖，回到 Task 12 检查。）

- [ ] **Step 3: 第 1 期采集端兼容性（验收标准 9）**

`TestP2OverWebSocket`（Task 17）里已覆盖「`Hello` 不带 `capabilities` 的采集端」：`OpenLog` 返回 `ErrNoCapability`，设备详情的 `capabilities` 为 `[]`。再做一次手工确认：用第 1 期发布的 `ovp-agent` 二进制连接本分支构建的 `ovp-hub`。

Expected: 设备正常上线、指标正常；`curl -H "Authorization: Bearer <token>" http://127.0.0.1:4399/api/v1/devices/<id>` 的输出含 `"capabilities":[]`；请求 `.../snapshots/containers` 返回 404 `snapshot_not_found`；请求 `.../containers/web/logs` 返回 409 `capability_missing`。

- [ ] **Step 4: 真机验证并写记录（验收标准 1、2、3）**

在真实机器上完成下面的检查，把结果写进新文件。Create `docs/verification/v0.2-hardware-containers.md`，内容如下，执行时把每个「结果」单元格和尖括号里的内容换成实际值（机器型号可以写大类，不写序列号、主机名、IP）：

```markdown
# v0.2 硬件与容器：真机验证记录

验证的提交：<git rev-parse --short HEAD>
验证日期：<YYYY-MM-DD>

## 1. 不支持的设备显示「不支持」（验收标准 1）

在一台没有 GPU、没有 Docker、没有 smartctl 的机器（或容器）上运行 `ovp-agent diagnose`。

| 检查 | 期望 | 结果 |
|---|---|---|
| `gpu`、`smart`、`containers` 段 | 全部指标列在 unsupported 下，没有值为 0 的样本，没有报错 | |
| 末行 `capabilities:` | 不含 `snapshot.smart`、`snapshot.containers`、`logs.container` | |
| `ovp_lite` 构建的 `diagnose` | `gpu`、`smart`、`pools`、`containers`、`services` 五段全部 unsupported | |

## 2. SMART（验收标准 2）

对每块盘比较 `sudo smartctl --json -a /dev/<盘>` 与面板/接口 `GET /api/v1/devices/<id>/snapshots/smart` 的输出。

| 盘类型 | 型号大类 | 健康结论一致 | 温度一致 | 通电时间一致 | 重映射/介质错误一致 | 结果 |
|---|---|---|---|---|---|---|
| SATA 机械盘 | <例如 WD Red 4TB> | | | | | |
| SATA 固态盘 | | | | | | |
| NVMe | | | | | | |

以专用用户 `ovp-agent`（systemd 单元，非 root）运行时的结果：

| 盘类型 | 能读到 SMART | 备注 |
|---|---|---|
| SATA | | |
| NVMe | | 见「规格澄清」第 7 条：NVMe 的管理命令可能需要 CAP_SYS_ADMIN |

未验证的型号与接口（如实列出）：USB 硬盘盒、SAS 盘、硬件 RAID 卡后的盘、<其他>。

## 3. GPU（验收标准 2）

| 机器 | 比较对象 | 利用率 | 显存 | 温度 | 功耗 | 结果 |
|---|---|---|---|---|---|---|
| Nvidia <型号大类> | `nvidia-smi` | | | | | |
| AMD（可选） | `/sys/class/drm/card*/device/gpu_busy_percent` | | | | | |
| Intel 核显（可选） | `intel_gpu_top` | | | | | |

未验证：<列出没有条件验证的厂商/型号；AMD 与 Intel 若未验证必须写在这里>。

## 4. 容器日志（验收标准 3）

准备：`docker run -d --name ovp-logtest busybox sh -c 'while true; do date; sleep 1; done'`

| 检查 | 方法 | 期望 | 结果 |
|---|---|---|---|
| 新输出延迟 | `curl -N -H "Authorization: Bearer <operator token>" "http://<hub>/api/v1/devices/<id>/containers/ovp-logtest/logs?tail=5"`，比较事件里容器打印的时间与本机时间 | 不超过 2 秒 | |
| 关闭后停止读取 | Ctrl-C 结束 curl，随后在设备上运行 `sudo ss -x \| grep docker.sock`（或观察采集端调试日志） | 5 秒内采集端到 Docker 的日志连接消失 | |
| 第 5 个并发流 | 同时开 5 个 curl | 第 5 个返回 429 `too_many_streams` | |
| viewer 角色 | 用 viewer 的令牌请求 | 403 | |
| 审计 | 管理员查看审计日志 | 每次打开有一条 `container.logs` | |
| `OVP_CONTAINER_LOGS=false` | 重启采集端后请求日志 | 409 `capability_missing` | |

清理：`docker rm -f ovp-logtest`

## 5. 精简构建体积（linux/mipsle，-s -w）

| 构建 | 字节数 |
|---|---|
| 完整 | |
| `ovp_lite` | |
```

各项检查的期望都满足后提交；有不满足的项，回到对应任务修复，不要带着失败项提交记录。没有条件验证的硬件（例如手头没有 Nvidia 机器）如实写在「未验证」里，并在合并请求描述中指出——验收标准 2 要求至少各一台，缺的那项是发布 v0.2 前必须补上的。

- [ ] **Step 5: 用户文档**

在采集端配置参考页（中、英两页）的配置表里，紧跟现有采集端配置项之后加三行，列的顺序与该表一致：

中文页：

| 环境变量 | 命令行参数 | 配置文件键 | 默认值 | 说明 |
|---|---|---|---|---|
| `OVP_DOCKER_HOST` | `--docker-host` | `docker_host` | `unix:///var/run/docker.sock` | 容器运行时的套接字地址。Podman 请填它的 Docker 兼容套接字，例如 `unix:///run/podman/podman.sock`。 |
| `OVP_SMARTCTL` | `--smartctl` | `smartctl` | 空（在 `PATH` 中查找） | `smartctl` 可执行文件的路径。未安装 smartmontools 时磁盘健康显示为「不支持」。 |
| `OVP_CONTAINER_LOGS` | `--container-logs` | `container_logs` | `true` | 设为 `false` 后，面板无法查看这台设备的容器日志。 |

英文页：

| Environment variable | Flag | Config key | Default | Description |
|---|---|---|---|---|
| `OVP_DOCKER_HOST` | `--docker-host` | `docker_host` | `unix:///var/run/docker.sock` | Socket of the container runtime. For Podman, use its Docker-compatible socket, e.g. `unix:///run/podman/podman.sock`. |
| `OVP_SMARTCTL` | `--smartctl` | `smartctl` | empty (looked up in `PATH`) | Path to the `smartctl` executable. Without smartmontools, disk health shows as "unsupported". |
| `OVP_CONTAINER_LOGS` | `--container-logs` | `container_logs` | `true` | Set to `false` to make this device's container logs unavailable in the panel. |

在同一页（中、英）配置表之后各加一段说明：

中文：

```markdown
### 硬件与容器采集的前提

- 磁盘健康需要安装 smartmontools（7.0 或更新，提供 `smartctl --json`）。
- GPU：Nvidia 需要 `nvidia-smi`；AMD 读取内核 sysfs，无需额外工具；Intel 需要 `intel_gpu_top`（igt-gpu-tools）并以 root 运行。
- 容器：采集端用户需要能访问容器运行时的套接字。`ovp-agent install` 会在 `docker`、`disk` 用户组存在时把采集端用户加入这两个组；如果是先安装采集端、后安装 Docker，请重新执行一次 `ovp-agent install`。
- 能访问 Docker 套接字等同于拥有这台机器的 root 权限。不希望授予时，把采集器 `containers` 关掉（`OVP_COLLECTORS=all,-containers`）。
- 采集端每 30 分钟读取一次 SMART 数据，这会唤醒处于休眠状态的硬盘。
```

英文：

```markdown
### Requirements for hardware and container collection

- Disk health needs smartmontools (7.0 or newer, which provides `smartctl --json`).
- GPU: Nvidia needs `nvidia-smi`; AMD is read from kernel sysfs and needs no extra tool; Intel needs `intel_gpu_top` (igt-gpu-tools) and the agent running as root.
- Containers: the agent's user must be able to reach the container runtime socket. `ovp-agent install` adds the agent's user to the `docker` and `disk` groups when they exist; if Docker was installed after the agent, run `ovp-agent install` again.
- Access to the Docker socket is equivalent to root on the machine. If you do not want to grant it, turn the `containers` collector off (`OVP_COLLECTORS=all,-containers`).
- The agent reads SMART data every 30 minutes, which wakes up disks that are in standby.
```

采集端配置参考页是第 1 期计划 8 建立的 `site/reference/agent-config.md`（英文）和 `site/zh/reference/agent-config.md`（中文）。「采集器开关」配置项在第 1 期计划 2 中名为 `OVP_COLLECTORS`（参数 `--collectors`，文件键 `collectors`，语法如 `all,-diskio`），上面两段说明直接使用这个名字。确认命令：`grep -n '"OVP_COLLECTORS", "collectors"' agent/config/config.go && ls site/reference/agent-config.md site/zh/reference/agent-config.md`，Expected：一行命中，两个文件都存在；任一不符即停止并先核对第 1 期计划 2/8 的执行结果。第 1 期计划 8 的 `check-docs` 若要求配置页列出全部采集端环境变量，新加的三个变量已在上面的表里。

- [ ] **Step 6: 提交**

```bash
git add docs/verification/v0.2-hardware-containers.md site docs README.md README.zh-CN.md 2>/dev/null
git commit -m "docs: add v0.2 hardware/container verification record and agent config reference"
```

---

## 规格澄清

编写本计划时，规格（第 2 期规格第 3、4、6、9、11 节，第 1 期规格第 19 节）有下列含糊或未定义之处。本计划按最一致的读法处理，规格文件未作修改；如需改动，请先改规格再改本计划。

1. **日志事件的 `ts` 与 `text`。** 规格只写了 `log` 事件数据为 `{ts, text}`。本计划定为：`ts` 是服务端收到该段日志的时间（采集端不解析 Docker 的时间戳，请求里也不带 `timestamps=1`）；`text` 是一段原始文本而非「一行」——一个事件可能含多行，也可能在行中间结束。跨帧被切开的 UTF-8 字符由服务端重新拼好，非法字节替换为 U+FFFD。
2. **`eof` 事件的数据。** 规格只写了「结束事件 `eof`」。本计划定为 `{"error": "<原因或空串>"}`，原因文本见 Task 18。
3. **超限的处理。** 规格 3.2 给了 `Snapshot`、`LogChunk` 的速率上限，没有说超限后怎么办。本计划：超限的帧直接丢弃，不计入第 1 期「连续超限 30 秒以 4029 断开」的计数；浏览器读得太慢导致服务端缓冲满（256 帧）时结束该流并发 `LogCancel`。
4. **快照最小发送间隔。** 规格说「内容变化时发送，且至少每 10 分钟一次」，同时服务端限制每种每分钟 6 帧。采集端因此对同一种快照设了 15 秒的最小发送间隔（每 5 秒检查一次变化）：容器状态变化最迟约 20 秒后反映到快照。
5. **快照与能力的存储位置。** 快照沿用 `device_inventory` 和第 1 期的 `SaveInventory`，不加新表。`devices.capabilities` 通过两个新的存储方法读写，没有改第 19 节的 `store.Device` 结构体，也没有改 `UpdateDeviceHello`。设备详情响应新增 `capabilities` 字段——规格第 9 节没有列出这一改动，但网页（计划 6）需要它来决定显示哪些标签页。
6. **「不支持」的界定。** 命令不存在、sysfs 无对应目录、容器运行时的套接字文件不存在 → 不支持（启动时判定一次，之后不再重试，直到采集端重启）。套接字文件存在但守护进程暂时连不上 → 仍算支持，只是这段时间没有样本。因此「先启动采集端、后安装 Docker」需要重启采集端才能采到容器。
7. **NVMe 的 SMART 与权限。** 规格只给专用用户 `CAP_SYS_RAWIO`（加 `disk` 组）。这对 SATA/SCSI 足够；NVMe 的管理命令（`NVME_IOCTL_ADMIN_CMD`）在多数内核上要求 `CAP_SYS_ADMIN`，专用用户可能读不到 NVMe 的 SMART。本计划按规格实现，不擅自扩大权限；Task 19 的真机验证会记录实际结果。如果确认读不到，需要在规格里决定：给 `CAP_SYS_ADMIN`、文档建议以 root 运行，还是接受 NVMe 在非 root 下显示为不支持。
8. **SMART 会唤醒休眠硬盘。** 规格要求每 30 分钟采集一次，没有提到休眠。本计划没有加 `smartctl -n standby`（加了之后休眠盘会长时间没有数据，告警会把它当成无数据），已在用户文档里说明。建议后续增加一个配置项。
9. **`container.cpu` 的单位。** 定为「占一个核的百分比」（与 `docker stats` 一致，4 核跑满是 400）。它是百分比但上限不是 100，计划 6 画图时不要把纵轴固定到 0–100。
10. **`pkg_updates` 为 -1。** 规格没有定义「不知道有多少可更新包」怎么表示。快照里用 `-1`；对应的 `pkg.updates` 指标此时不上报（没有包管理器时声明为不支持）。
11. **外部命令的具体参数。** 规格只写了命令名。本计划固定为：`smartctl --scan --json` 与 `smartctl -a --json <设备>`、`zpool list -Hp -o name,size,allocated,health`、`zpool status <池>`、`btrfs filesystem usage -b <挂载点>`（挂载点取自 `/proc/mounts`）、`systemctl list-units --state=failed --output=json --no-pager --no-legend --plain`、`apt list --upgradable`、`dnf -q check-update`、`apk version -l '<'`、`opkg list-upgradable`、`intel_gpu_top -J -s 500 -o -`（该工具不会自己退出，采样 1.5 秒后终止并取最后一个完整对象）；各命令的确切参数以 Task 6–11 的代码为准。外部命令的超时用的是真实时间（`context.WithTimeout`），不经过 `internal/clock`——进程的超时无法用假时钟驱动。
12. **Windows 温度。** 规格写「WMI `MSAcpi_ThermalZoneTemperature`」。本计划通过白名单内的 gopsutil（`sensors.TemperaturesWithContext`，其 Windows 实现读的正是该 WMI 类）获取，没有新增 WMI 依赖。多数消费级主板不提供该类，此时显示为不支持。
13. **`ovp_lite` 与非 Linux 平台。** 被排除的采集器不是简单地不存在，而是注册为「全部指标不支持」的占位，这样面板显示「不支持」而不是空白（验收标准 1）。
14. **能力常量的归属。** 规格 3.1 的全部能力字符串（包括计划 2 才实现的 `probe.*`）都已定义在 `proto/capability`。计划 2 应复用这些常量，并在采集端 `Hello.Capabilities` 的构造处把自己的能力追加到 `ext.Capabilities()` 的结果之后。
15. **容器序列数与每设备 2000 条序列上限。** 每个容器 7 条序列，200 个容器即 1400 条；容器频繁重建（名称带随机后缀）会不断产生新序列，可能触到第 1 期的每设备上限。本计划没有做序列回收，属于第 1 期存储层的职责；如成为问题需在规格里补充策略。
16. **迁移编号与形式。** 本计划只包含迁移 2。规格里迁移 3 由计划 2、3 共用，由先执行的那个计划创建。从版本 2 起所有迁移都是嵌入的 SQL 文件 `hub/store/migrations/000N_<名字>.sql`（N 为结构版本）：迁移 2 是 `0002_v02.sql`，由第 1 期计划 3 的 `loadMigrations()` 按文件名发现，不写 Go 文件、不登记列表（本计划早先的版本把它写成 `hub/store/migration_0002.go`，已改）。
17. **端到端测试。** 第 1 期的 `internal/e2e` 的测试工具在第 19 节里没有定义，本计划没有向它添加用例；采集端到服务端的整条链路由 `hub/ingest/p2_ws_test.go`（真实 WebSocket）、`agent/deep` 对假 Docker 的测试和 Task 19 的真机验证覆盖。计划 6 写网页端到端测试时应补一条「打开容器日志」的用例。
18. **路由测试装配与错误码（第 1 期规格 19.3）。** `hub/deep` 的路由测试用第 1 期计划 4 的 `hub/hubtest`（`hubtest.New`、`Do`），不自建装配，也不直接使用 `kin-openapi`；`Do` 负责契约校验，所以 OpenAPI 描述（Task 18 Step 2）写在测试之前，需要登录的操作带 `x-min-role`。日志流需要边读边写，`Do`/`DoRaw` 做不到，测试包里自带一个 `httptest.NewServer(e.Handler)` 的小辅助函数，令牌取自 `e.Token(role)`。规格 9 没有给这两个接口的 400 错误码；按 19.3「参数校验失败统一返回 400 `bad_request`」，`kind`、容器名、`tail`、`follow` 不合法时都是 `bad_request`，原因写在 `error.message`（早先的版本用过 `invalid_kind` 等四个专用错误码，已去掉）。本计划没有公开路由（两个接口都要登录），也没有自己判断 HTTPS 或建立会话的代码，19.3 的 `HandlePublic`、`api.IsHTTPS`、`StartSession` 不涉及；两个接口都不是列表接口，`next_cursor` 规则也不涉及。
19. **serve 装配用约定的字段名。** `hub/cmd/ovp-hub` 的装配直接使用跨计划约定的 `a.bus`（`*stream.Bus`）、`a.api`（`*api.Server`）、`a.st`、`a.ing`、`a.clk`，不在执行时另行记录变量名；快照回调沿用第 1 期「回调切片」的做法，新增 `a.snapshotSinks`。

## 需要第 1 期提供、但第 19 节没有定义的东西

Task 0 的 S1–S11 逐项核对它们；这里汇总，便于第 1 期实现时留意：

第 1 期规格 19.1–19.3 与计划 3 已经确定、本计划直接采用的：迁移执行器（嵌入的 `hub/store/migrations/NNNN_name.sql`，`loadMigrations()`）；路由测试装配 `hub/hubtest`；400 `bad_request`；OpenAPI 的 `x-min-role`；协议代码生成（`scripts/gen.sh`，buf）；`ovpv1.Subprotocol`、`ovpv1.ProtocolVersion` 等常量；`ingest.PrefixDevice`/`PrefixAPI`；`config.Load(args, getenv)`；`store.SchemaVersion`；`ovp-hub serve` 的扩展标记（`// app:fields`、`// wire:bus`、`// wire:api`、`// wire:alert`）与成员（`a.st`、`a.ing`、`a.clk`、`a.bus`、`a.api`、`a.background`、回调切片）；采集端子命令表 `func table() []command`；采集端装在 `/opt/ovp-agent`、单元含 `ReadWritePaths=/opt/ovp-agent`。

仍然没有定义、需要 Task 0 现场确认的：

- 采集端：配置结构体与加载函数的形态（19.2 只定义了服务端的 `config.Load`）；`Hello` 的构造位置；连接循环里 `HubMessage` 的分发点、收到 `Welcome` 的位置、断开的位置；一个「立即把 `AgentMessage` 写到当前连接、返回是否成功、可并发调用」的发送函数；systemd 单元模板的渲染函数名；diagnose 实现函数的内部结构。
- 服务端：`ingest.Hub` 读循环的分发点、`Hello` 的处理位置、向指定设备发送 `HubMessage` 的私有函数；设备详情处理器的响应结构体；`openapi.yaml` 里错误结构与设备结构的 schema 名；`api.Handle` 取路径参数的方式（本计划假设 `r.PathValue`）；`SaveInventory` 用存储层的时钟写 `updated_at`。

## 自检记录

按 writing-plans 的三项检查过一遍：

- **规格覆盖。** 3（协议增量）→ Task 1；3.1（能力）→ Task 1、13、17；3.2（校验与限流）→ Task 2、13、16；4 表中六个采集器 → Task 5–11；`agent/execx` → Task 3；独立间隔 → Task 4；快照「变化即发、至少 10 分钟」→ Task 13；`ovp_lite` → Task 12；新配置项与 systemd → Task 13、14；4.1（容器日志）→ Task 9、13、16、17、18；6 的迁移 2 → Task 15；9 的两个 v0.2 路由 → Task 18；11 的夹具与假 Docker → Task 5–11、9；11 的迁移数据完整性 → Task 15；12 的验收标准 1、2、3、9 → Task 12、19。7.2.1（慢指标的无数据判定）的 `metrics.ExpectedInterval` → Task 1；告警引擎改用它是计划 3 的事。规格 7.2 的新增默认告警规则属于计划 3，不在本计划内。
- **占位符。** 没有「以后实现」之类的步骤。凡是依赖第 1 期内部结构、无法给出逐字代码的地方（Task 14 的 Step 5–8、Task 17 的 Step 4、Task 18 的 Step 6 和 Step 8）都写明了前提、要加的确切代码行、放置位置和判定测试，并在 Task 0 里有对应的核对项。
- **类型一致性。** 核对过跨任务使用的名字：`collector.Snapshotter` 的三个方法（Task 4 定义，Task 7–11 实现，Task 13 使用）；`deep.LogBackend.Logs` 与 `dockerapi.Client.Logs` 的签名一致（`tail uint32`）；`ingest.LogStream`/`LogEvent` 的字段（Task 16 定义，Task 17、18 使用）；`store.GetSnapshot` 的三个返回值（Task 15 定义，Task 16、18 使用）；`validate.MaxLogTail`、`validate.MaxSnapshotBytes`；`capability.LogsContainer`、`capability.ForSnapshot`。
- **与后续决定对齐（修订）。** 按第 1 期计划 3 的迁移执行器和规格 19.3 重新核对过：迁移 2 改为嵌入文件 `hub/store/migrations/0002_v02.sql`（Task 0 的 S7、Task 15，全文不再出现 `migration_0002.go` 与「迁移列表」）；Task 18 的路由测试改用 `hub/hubtest` 的最终接口（`New`、`Do`、`Token`、`Response.JSON/ErrorCode`），OpenAPI 步骤挪到测试之前并补上 `x-min-role`；四个 400 专用错误码统一为 `bad_request`（接口表、处理器、测试、OpenAPI 四处一致）；Task 18 的步骤重新编号后，文内对「Step N」的引用已逐个核对。
- **跨计划约定对齐（第二次修订）。** Task 18 Step 8 的 serve 装配改用约定的 app 字段名 `a.bus`、`a.api`（以及 `a.st`、`a.ing`、`a.clk`），去掉「`bus`、`srv` 换成实际变量名」的说明；插入位置写死为「`a.bus = stream.NewBus()` 之后、`a.ing = ingest.New(` 之前」和「`a.api = api.New(` 之后、`// wire:alert` 之前」；Task 0 的 S9 改为核对这些约定而非记录变量名。涉及 `hub/cmd/ovp-hub` 的构建、vet、测试命令（Task 18 Step 8、Task 19 Step 1–2）加 `-tags nowebui`。迁移 2 仍是 `0002_v02.sql`（未变）。本计划没有列表接口，`next_cursor: null` 规则不涉及；也没有公开路由、会话或 HTTPS 判断，`HandlePublic`、`StartSession`、`api.IsHTTPS` 不涉及。
- **按已完成的第 1 期计划落实接缝（第三次修订）。** S8 按第 1 期计划 3 的 `hub/ingest` 写成确定代码：Task 17 Step 4 给出 `Options`、`Hub`、`New`、`ServeHTTP`（`UpdateDeviceHello` 之后调用 `onHelloP2`）和 `(*session).handle`（首句调用 `handleP2`）的完整替换，`sendHub` 用 `h.get(deviceID)` + `(*session).send`（第 1 期没有按设备 ID 发送的私有函数）。S9 按第 1 期计划 4 写定：`deviceJSON`/`toDeviceJSON`/`handleGetDevice`（`hub/api/handlers_devices_read.go`）与 `handlePatchDevice`（`handlers_devices_write.go`）；schema `Device` 同时被详情、新建、修改三个接口引用，所以 `toDeviceJSON` 默认输出 `capabilities: []`，详情与修改经新增的 `toDeviceJSONWithCaps` 填实际值。Task 19 Step 5 的文档页与 `OVP_COLLECTORS` 名称按第 1 期计划 2/8 写定。
