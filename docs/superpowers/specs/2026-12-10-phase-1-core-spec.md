# 第 1 期详细规格：核心

- 日期：2026-12-10
- 上位文档：[总体设计](2026-12-10-omniviewplus-design.md)、[路线图](../../ROADMAP.md)
- 本文是第 1 期所有实施计划的**唯一接口来源**：包名、消息、表结构、接口路径、配置项、指标名以这里为准。实施计划之间如有出入，以本文为准并回头修正计划。

## 1. 范围

第 1 期交付可公开发布的 v0.1：采集端、服务端、网页面板、告警与通知、安装与发布、检查更新、官网骨架和开源配套文件。

不在本期：温度/GPU/SMART/容器/systemd 采集器、ICMP/DNS/证书等探测、流量账本、状态页、自定义看板、OIDC、Prometheus 导出、S3 备份（第 2 期）；OpenWrt/NAS 安装包（第 3 期）；手机 App（第 4 期）。本期的接口设计要为它们留出位置，但不实现。

## 2. 全局约束

| 项 | 值 |
|---|---|
| GitHub 仓库 | `tsix2019/omniviewplus` |
| Go 模块 | `github.com/tsix2019/omniviewplus`（**仓库根目录单一模块**，不用 `go.work`；这是对总体设计 3.1 的细化） |
| Go 版本 | 1.26（`go.mod` 写 `go 1.26`） |
| 编译 | `CGO_ENABLED=0`，全部静态 |
| 许可证 | Apache-2.0；每个源文件不加许可证头，根目录放 `LICENSE` 和 `NOTICE` |
| 联系邮箱 | `tsix2019@gmail.com`，只在 `proto/meta/meta.go` 定义一次 |
| 默认端口 | 4399 |
| 环境变量前缀 | `OVP_` |
| 提交规范 | 约定式提交（`feat:`、`fix:`、`docs:` 等） |
| 语言 | 代码标识符、注释、提交信息、日志用英文；界面和文档中英双语 |
| Node | 22 LTS，pnpm 10 |

**Go 依赖白名单**（新增依赖需在计划中说明理由）：

| 依赖 | 用途 |
|---|---|
| `github.com/coder/websocket` | WebSocket |
| `github.com/shirou/gopsutil/v4` | 系统指标 |
| `modernc.org/sqlite` | 纯 Go SQLite |
| `google.golang.org/protobuf` | 协议编码 |
| `gopkg.in/yaml.v3` | 配置文件 |
| `golang.org/x/sys` | 平台调用、Windows 服务 |
| `github.com/getkin/kin-openapi`（仅测试） | 用 OpenAPI 描述校验接口响应 |

其余用标准库：`net/http`（方法模式路由）、`crypto/pbkdf2`、`crypto/aes`+`cipher`（GCM）、`crypto/ed25519`、`net/smtp`、`log/slog`、`embed`。TOTP 按 RFC 6238 自行实现（约 40 行），不引入依赖。

**前端依赖**：Vue 3、TypeScript、Vite、vue-router、Pinia、vue-i18n、ECharts、vite-plugin-pwa、Vitest、@vue/test-utils、openapi-typescript，以及生成二维码的 `uqr`（MIT、无运行时依赖；TOTP 绑定与手机配对共用）。不用 UI 组件库，不用 ESLint（类型检查与测试代替）。

## 3. 目录结构

```
/proto
  /meta/meta.go            项目元信息常量（名称、仓库、邮箱、版本变量）
  /ovp/v1/agent.proto      采集端协议
  /ovp/v1/agent.pb.go      生成的代码（入库，构建不需要 protoc）
  /validate/               入站消息校验与清洗
  /metrics/names.go        指标名常量
  openapi.yaml             REST 接口描述（接口的唯一来源）
/agent
  /cmd/ovp-agent/          入口、子命令、Windows 服务
  /config/                 配置加载（参数 > 环境变量 > 文件）
  /collector/              采集器注册表与各采集器
  /probe/                  探测执行与白名单
  /transport/              WebSocket 客户端、缓冲队列、重连
  /state/                  本地状态文件（设备令牌）
  /upgrade/                自升级与回滚
/hub
  /cmd/ovp-hub/            入口、子命令
  /config/                 配置加载
  /store/                  SQLite：迁移、各表读写、降采样、保留期
  /ingest/                 采集端接入、会话管理、限流
  /auth/                   密码、TOTP、会话、API 令牌、角色
  /api/                    REST 处理器
  /stream/                 SSE 事件总线
  /alert/                  规则求值与状态机
  /notify/                 渠道接口、各渠道、分发队列
  /secret/                 主密钥与加解密
  /maintenance/            降采样、清理、备份、磁盘保护
  /update/                 GitHub 检查更新、下载校验、采集端二进制仓库
  /installer/              install.sh、install.ps1 模板与下载端点
  /webui/                  embed 网页构建产物
/internal
  /ghrelease/              GitHub Releases 客户端与签名校验（hub 和 agent 共用）
  /semver/                 版本比较
  /e2e/                    端到端测试
  /sim/                    采集端模拟器（负载测试）
/web                       网页面板源码
/site                      VitePress 官网与文档
/scripts                   构建与开发脚本
/deploy                    Dockerfile、compose、systemd 单元、nginx 示例
/.github                   工作流、模板
```

依赖方向：`agent/*` 和 `hub/*` 只依赖 `proto/*` 和 `internal/*`，互不依赖。`hub/api` 依赖 `hub/store`、`hub/auth`、`hub/stream`；`hub/alert` 依赖 `hub/store`、`hub/notify`；`hub/store` 不依赖其他 hub 包。

## 4. 项目元信息（`proto/meta`）

```go
package meta

const (
    Name         = "OmniViewPlus"
    Repo         = "tsix2019/omniviewplus"
    RepoURL      = "https://github.com/tsix2019/omniviewplus"
    IssuesURL    = "https://github.com/tsix2019/omniviewplus/issues"
    SiteURL      = "https://tsix2019.github.io/omniviewplus/"
    ContactEmail = "tsix2019@gmail.com"
    License      = "Apache-2.0"
)

// 由 -ldflags "-X" 注入
var (
    Version = "dev"
    Commit  = "none"
    Date    = "unknown"
)
```

`ovp-hub version` 与 `ovp-agent version` 输出：

```
ovp-hub 0.1.0 (commit abc1234, built 2027-01-15)
OmniViewPlus · Apache-2.0 · https://github.com/tsix2019/omniviewplus
Contact: tsix2019@gmail.com
```

## 5. 指标模型

所有数值指标统一为「设备 + 指标名 + 标签」的序列。标签是单个字符串（挂载点、网卡名、核编号等），无标签时为空串。

| 指标名 | 标签 | 单位 | 说明 |
|---|---|---|---|
| `cpu.usage` | 空 | % | 总体使用率 |
| `cpu.core.usage` | 核编号（`0`、`1`…） | % | 每核使用率；超过 64 核时不上报 |
| `mem.used` / `mem.total` | 空 | 字节 | |
| `mem.usage` | 空 | % | |
| `swap.used` / `swap.total` | 空 | 字节 | |
| `load.1` / `load.5` / `load.15` | 空 | — | Windows 上声明为不支持 |
| `uptime` | 空 | 秒 | |
| `disk.used` / `disk.total` | 挂载点 | 字节 | 只含真实文件系统，排除 tmpfs、overlay、squashfs 等 |
| `disk.usage` | 挂载点 | % | |
| `diskio.read_bps` / `diskio.write_bps` | 设备名 | 字节/秒 | 只含整盘，不含分区 |
| `diskio.busy` | 设备名 | % | Windows、macOS 上声明为不支持 |
| `net.rx_bps` / `net.tx_bps` | 网卡名；空串表示合计 | 字节/秒 | 排除回环和虚拟网卡（`lo`、`docker*`、`veth*`、`br-*`）；合计只算未排除的 |
| `net.rx_total` / `net.tx_total` | 网卡名；空串表示合计 | 字节 | 自采集端启动以来的累计 |

- 指标名常量在 `proto/metrics/names.go`。
- 采集端在 `Hello` 中上报本机**不支持的指标名**列表；界面对这些指标显示「不支持」。
- 速率类指标由采集端用相邻两次计数差计算；首个样本不上报速率。
- 标签最长 128 字符；每设备序列数上限 2000，超过的新序列丢弃并记日志。

## 6. 采集端协议（`proto/ovp/v1/agent.proto`）

连接：`GET /ws/agent`，WebSocket 二进制帧，每帧一个 `AgentMessage` 或 `HubMessage`。子协议名 `ovp.v1`。单帧上限 1MiB。

认证（请求头，二选一）：

- `Authorization: Bearer ovp_dev_<43 字符>`：设备令牌。
- `X-OVP-Enroll: ovp_enr_<43 字符>` + `X-OVP-Fingerprint: <64 位十六进制>`：注册令牌 + 机器指纹。服务端按指纹查找已登记的设备，没有则新建，然后在 `Welcome` 中下发设备令牌；采集端写入状态文件，下次用设备令牌连接。

```proto
syntax = "proto3";
package ovp.v1;
option go_package = "github.com/tsix2019/omniviewplus/proto/ovp/v1;ovpv1";

// ---------- 采集端 → 服务端 ----------
message AgentMessage {
  oneof body {
    Hello hello = 1;
    Report report = 2;
    Hardware hardware = 3;
    NetInfo net_info = 4;
    UpgradeResult upgrade_result = 5;
  }
}

message Hello {
  uint32 protocol = 1;              // 当前为 1
  string agent_version = 2;
  string install_type = 3;          // binary | docker | package
  string hostname = 4;
  string os = 5;                    // linux | windows | darwin
  string arch = 6;                  // GOARCH
  string platform = 7;              // 例如 "ubuntu 24.04"、"openwrt 24.10"
  string kernel = 8;
  repeated string unsupported_metrics = 9;
  string name_hint = 10;            // 可选，OVP_NAME
}

message Sample {
  string metric = 1;
  string label = 2;
  double value = 3;
}

message ProbeResult {
  int64 probe_id = 1;
  int64 checked_at_ms = 2;
  bool ok = 3;
  uint32 latency_ms = 4;
  string detail = 5;                // 失败原因，最长 256 字符
}

message Report {
  int64 collected_at_ms = 1;        // 采集端时钟
  uint32 age_ms = 2;                // 发送时距采集的毫秒数，服务端据此换算入库时间
  repeated Sample samples = 3;
  repeated ProbeResult probe_results = 4;
}

message Hardware { bytes json = 1; }   // 硬件清单 JSON，上限 64KiB，结构见 6.1
message NetInfo  { bytes json = 1; }   // IP 信息 JSON，上限 8KiB，结构见 6.1

message UpgradeResult {
  string version = 1;
  bool ok = 2;
  string error = 3;
}

// ---------- 服务端 → 采集端 ----------
message HubMessage {
  oneof body {
    Welcome welcome = 1;
    Config config = 2;
    SetRate set_rate = 3;
    RefreshHardware refresh_hardware = 4;
    Upgrade upgrade = 5;
  }
}

message Welcome {
  int64 device_id = 1;
  string issued_token = 2;          // 仅注册令牌首次登记时非空
  string hub_version = 3;
}

message ProbeSpec {
  int64 id = 1;
  string kind = 2;                  // http | tcp | process
  string target = 3;
  uint32 interval_sec = 4;          // 10–3600
  uint32 timeout_sec = 5;           // 1–30
  string expect = 6;                // http：响应体关键字，可空
  uint32 expect_status = 7;         // http：期望状态码，0 表示 200–399
}

message Config {
  uint32 interval_sec = 1;          // 基础上报间隔，默认 30
  repeated ProbeSpec probes = 2;    // 全量替换
}

message SetRate {
  uint32 interval_sec = 1;          // 临时间隔，最小 1
  uint32 ttl_sec = 2;               // 到期后恢复基础间隔，最大 120
}

message RefreshHardware {}

message Upgrade {
  string version = 1;
  string url = 2;                   // 服务端 /dl/ 下的地址
  string sha256 = 3;
  uint64 size = 4;
}
```

### 6.1 清单 JSON 结构

`Hardware.json`：

```json
{
  "host": {"os": "linux", "platform": "ubuntu", "platform_version": "24.04", "kernel": "6.8.0", "virtualization": "kvm"},
  "cpu": {"model": "Intel N100", "cores": 4, "threads": 4, "mhz": 3400},
  "memory": {"total": 16777216000, "swap_total": 2147483648},
  "disks": [{"name": "nvme0n1", "model": "…", "size": 512110190592, "rotational": false,
             "partitions": [{"name": "nvme0n1p2", "mount": "/", "fstype": "ext4", "size": 511000000000}]}],
  "nics": [{"name": "eth0", "mac": "aa:bb:cc:dd:ee:ff", "mtu": 1500, "speed_mbps": 2500, "addrs": ["192.168.1.10/24"]}],
  "board": {"vendor": "…", "product": "…", "bios_version": "…"}
}
```

不读取任何序列号。`NetInfo.json`：`{"private_ips": ["192.168.1.10"], "public_ip": "203.0.113.5", "public_ip_source": "https://…"}`；公网 IP 查询默认关闭，配置了 `OVP_PUBLIC_IP_URL` 才查。

### 6.2 时序与行为

1. 连接建立后采集端立即发 `Hello`；服务端回 `Welcome`，随后发 `Config`。
2. 采集端收到 `Welcome` 后发 `Hardware` 和 `NetInfo`；之后 `NetInfo` 每 5 分钟发一次，`Hardware` 仅在收到 `RefreshHardware` 或重连时发。
3. 采集端按当前间隔发 `Report`。探测结果随下一次 `Report` 发送。
4. 心跳：WebSocket Ping 每 25 秒，10 秒无响应视为断开。
5. 断开后指数退避重连：1、2、4…最大 60 秒，带 ±20% 抖动。
6. 断线期间 `Report` 进入内存环形队列，容量 `max(120, 600 / 间隔秒)` 条；重连后按时间顺序补发，每条带正确的 `age_ms`。
7. 服务端入库时间 = 收到时间 − `age_ms`；`age_ms` 超过 1 小时的报告丢弃。
8. 自适应：有浏览器或 App 订阅某设备的实时流时，服务端每 60 秒向该采集端发一次 `SetRate{1, 90}`；订阅结束后不再发送，采集端在 `ttl_sec` 到期后自行恢复。
9. 协议版本：`Hello.protocol` 大于服务端支持的版本时，服务端以关闭码 4001 断开；采集端收到 4001 后停止重连并记录错误。
10. 关闭码：4001 协议不兼容，4003 令牌无效，4008 被新连接顶替，4029 限流。收到 4003 后采集端每 5 分钟才重试一次。

### 6.3 入站校验与限流（`proto/validate`）

- 字符串去除控制字符，按字段上限截断（主机名 255、平台 128、标签 128、详情 256）。
- 数值非有限数（NaN、Inf）丢弃该样本；百分比钳制到 0–100。
- 指标名必须匹配 `^[a-z][a-z0-9_.]{0,63}$`。
- 每帧样本数上限 4000，探测结果上限 500。
- 每连接限流：`Report` 每秒最多 2 帧，`Hardware` 每分钟 2 帧，`NetInfo` 每分钟 4 帧；连续超限 30 秒以 4029 断开。

## 7. 采集端

### 7.1 命令

```
ovp-agent run            前台运行（默认子命令）
ovp-agent version        版本与联系方式
ovp-agent update         从 GitHub 检查并升级自身（--check 只检查）
ovp-agent install        注册为系统服务（systemd/procd/OpenRC/launchd/Windows 服务）
ovp-agent uninstall      移除系统服务
ovp-agent diagnose       打印各采集器的一次采集结果与不支持项，便于排障
```

### 7.2 配置

优先级：命令行参数 > 环境变量 > 配置文件。配置文件默认路径：Linux `/etc/ovp-agent/config.yaml`，Windows `%ProgramData%\OmniViewPlus\agent\config.yaml`，macOS `/usr/local/etc/ovp-agent/config.yaml`。

| 环境变量 | 参数 | 文件键 | 默认 | 说明 |
|---|---|---|---|---|
| `OVP_HUB` | `--hub` | `hub` | 无（必填） | 服务端地址，如 `https://mon.example.com` |
| `OVP_TOKEN` | `--token` | `token` | 空 | 设备令牌 |
| `OVP_TOKEN_FILE` | `--token-file` | `token_file` | 空 | 从文件读令牌 |
| `OVP_ENROLL_TOKEN` | `--enroll-token` | `enroll_token` | 空 | 注册令牌 |
| `OVP_NAME` | `--name` | `name` | 空 | 首次登记时的显示名 |
| `OVP_STATE_DIR` | `--state-dir` | `state_dir` | Linux `/var/lib/ovp-agent` | 状态文件目录 |
| `OVP_COLLECTORS` | `--collectors` | `collectors` | `all` | 逗号分隔；`-name` 表示禁用，如 `all,-diskio` |
| `OVP_PROBE_ALLOW` | `--probe-allow` | `probe_allow` | `local` | `local`（本机 + 私有网段）、`any`、`none`，或逗号分隔的 CIDR/主机名列表 |
| `OVP_CA_FILE` | `--ca-file` | `ca_file` | 空 | 自签证书的 CA |
| `OVP_PUBLIC_IP_URL` | `--public-ip-url` | `public_ip_url` | 空 | 公网 IP 查询地址 |
| `OVP_UPDATE_CHECK` | `--update-check` | `update_check` | `true` | 允许服务端推送升级和本机检查 |
| `OVP_GITHUB_MIRROR` | `--github-mirror` | `github_mirror` | 空 | GitHub 下载镜像前缀 |
| `OVP_LOG_LEVEL` | `--log-level` | `log_level` | `info` | `debug`/`info`/`warn`/`error` |

`OVP_TOKEN`、`OVP_TOKEN_FILE`、`OVP_ENROLL_TOKEN`、状态文件中至少要有一个令牌来源，否则启动失败并提示。

### 7.3 采集器接口

```go
package collector

type Sample struct {
    Metric string
    Label  string
    Value  float64
}

type Collector interface {
    Name() string                      // host | disk | diskio | net
    // Unsupported 返回本平台该采集器不支持的指标名
    Unsupported() []string
    // Collect 追加样本；elapsed 是距上次调用的时间，首次为 0
    Collect(ctx context.Context, elapsed time.Duration, out []Sample) ([]Sample, error)
}

func Register(c Collector)             // 各采集器在 init() 中注册
func Enabled(spec string) []Collector  // 按 OVP_COLLECTORS 过滤
```

本期采集器：`host`（cpu、mem、swap、load、uptime）、`disk`、`diskio`、`net`。单个采集器出错不影响其他采集器，错误按采集器限频记日志（每分钟最多一条）。硬件清单和 IP 信息是独立的 `inventory` 包函数，不是 `Collector`。

### 7.4 探测

```go
package probe

type Result struct {
    OK        bool
    LatencyMS uint32
    Detail    string
}

type Allowlist interface{ Allowed(kind, target string) bool }

func Run(ctx context.Context, spec *ovpv1.ProbeSpec, allow Allowlist) Result
```

- `http`：GET，跟随最多 5 次重定向，读取响应体最多 1MiB；`expect` 非空时要求响应体包含该关键字。
- `tcp`：`target` 为 `host:port`，连接成功即通过。
- `process`：按进程名精确匹配（不含路径），存在即通过；不受白名单限制。
- 白名单在**解析 DNS 之后**对实际 IP 判断，并且连接时固定使用已判断的 IP，防止 DNS 重绑定。`local` 模式允许：回环、RFC 1918、RFC 4193（`fd00:ec2::/64` 除外）、IPv6 链路本地 `fe80::/10`。**不含** IPv4 链路本地 `169.254.0.0/16` 与 `fd00:ec2::/64`：各家云的元数据与凭据服务都在这些范围（AWS 169.254.169.254、169.254.170.x、fd00:ec2::254，腾讯云 169.254.0.23 等），否则被攻破的服务端可借带关键字的 HTTP 探测逐步猜出云主机凭据。确需探测时由运维在列表中显式写出地址或网段。
- 被白名单拒绝时 `OK=false`，`Detail="blocked by agent allowlist"`。
- 每个探测独立定时，同时运行的探测数上限 16。

### 7.5 状态文件

`<state_dir>/state.json`，权限 0600（原子写入并刷盘；Windows 上状态目录设为受保护的访问控制列表，只允许 SYSTEM、Administrators、LocalService 与所有者访问；状态目录须为采集端专用目录）：`{"device_id": 12, "token": "ovp_dev_…", "hub": "https://…"}`。只在首次登记和令牌变更时写入。记录的 `hub` 与当前配置不同时忽略状态文件中的令牌。

### 7.6 机器指纹

SHA-256(`machine-id` + 主网卡 MAC) 的十六进制。`machine-id` 来源：Linux `/etc/machine-id`，Windows 注册表 `MachineGuid`，macOS `IOPlatformUUID`；都取不到时在状态目录生成并保存一个随机值。

### 7.7 服务安装

`ovp-agent install` 把当前配置写入配置文件并注册服务：

| 系统 | 方式 | 运行身份 |
|---|---|---|
| systemd | `/etc/systemd/system/ovp-agent.service`，带加固选项 | 专用用户 `ovp-agent` |
| OpenRC | `/etc/init.d/ovp-agent` | 专用用户 |
| procd | `/etc/init.d/ovp-agent`（`USE_PROCD=1`，respawn） | root（OpenWrt 惯例） |
| launchd | `/Library/LaunchDaemons/com.tsix2019.omniviewplus.agent.plist` | root |
| Windows | 服务名 `OmniViewPlusAgent` | 虚拟账户 `NT SERVICE\OmniViewPlusAgent`（见 10.1） |

**安装目录与自升级权限**：自升级要在二进制所在目录内改名替换，而加固后的服务账号默认写不了系统目录。因此二进制安装在服务账号自己拥有的目录里（systemd 自 v0.4 起除外，见下表）：

| 系统 | 二进制位置 | 说明 |
|---|---|---|
| systemd | `/opt/ovp-agent/ovp-agent`，root 所有；升级经特权助手（第 2 期计划 7） | 目录与程序属主为 root、权限 `0755`；`/usr/local/bin/ovp-agent` 是指向它的符号链接；主单元只有 `ReadWritePaths=<state_dir>`。推送的升级由 `ovp-agent-upgrade.path` 触发以 root 运行的 `ovp-agent-upgrade.service`（`ovp-agent upgrade-helper`），投递目录为 `<state_dir>/upgrade`。已有安装重跑 `install.sh` 时转换（D34–D36、D47） |
| OpenRC | `/opt/ovp-agent/ovp-agent` | 目录属主为 `ovp-agent` 用户；`/usr/local/bin/ovp-agent` 是指向它的符号链接（第 1 期布局，D35） |
| procd、launchd | `/usr/local/bin/ovp-agent`（OpenWrt 为 `/usr/bin/ovp-agent`） | 以 root 运行，无需调整 |
| Windows | `%ProgramFiles%\OmniViewPlus\agent\ovp-agent.exe` | 安装时授予服务的虚拟账户对该目录的修改权限，并移除早期版本授予 LocalService 的权限 |

`ovp-agent install` 负责把自身复制到上述位置并设置属主与权限；`install.sh`、`install.ps1` 只负责下载、校验并调用它。服务端二进制同理安装在 `/opt/ovp-hub/`。

安全约束（维护者决定见 10.1）：程序目录归服务账户所有，意味着服务账户可以改写日后被 root 运行的程序（例如 `sudo ovp-agent uninstall`）。因此：`install.sh` 必须把下载放在 root 所有的临时目录，替换 `/usr/local/bin/ovp-agent` 与 `/opt/ovp-agent/ovp-agent` 只用改名，绝不顺着符号链接写入；安装脚本从不以 root 或管理员身份运行已安装的二进制，`install.sh --uninstall`、`install.ps1 -Uninstall` 自己通过服务管理器移除服务，`install.sh` 以服务用户身份清空 `/opt/ovp-agent`，root 只删除清空后的目录。以 root 身份运行 `install`、`uninstall`、`update`、`diagnose` 时，若可执行文件或其目录不归 root 所有、或可被所属组或其他用户写入，命令拒绝执行并给出替代做法，除非带 `--force`（此时只打印警告）。Windows 上的规则按位置判断：在管理员提示符下从程序目录运行这些命令会被拒绝，除非带 `--force`。「程序归 root、升级经特权助手」已由第 2 期计划 7 完成，范围只限 systemd（D34–D36）：systemd 下程序与目录归 root，上述 `--force` 规则对已安装的程序不再触发；OpenRC 与 Windows 保持本节所述的布局与规则，procd、launchd 本来以 root 运行，不变。

### 7.8 自升级

1. 收到 `Upgrade`（或本机 `update` 命令）且 `install_type=binary`、`update_check=true` 时执行；否则回 `UpgradeResult{ok:false, error:"managed install"}`。
2. 下载到同目录临时文件，校验大小与 SHA-256。
3. 运行 `新文件 version`，输出须包含目标版本号。
4. 当前文件改名为 `.bak`，新文件原子改名到位。
5. 以退出码 10 退出，由服务管理器重启。
6. 新进程启动时若存在 `.bak`：60 秒内成功收到 `Welcome` 则删除 `.bak` 并发 `UpgradeResult{ok:true}`；否则恢复 `.bak` 并以退出码 11 退出。

systemd 上（第 2 期计划 7，D34）采集端只负责下载和校验，把新文件、签名清单和请求放进投递目录 `<state_dir>/upgrade`。其余文件操作都由以 root 运行的特权助手完成：它自己重新验签，把新文件复制进 `/opt/ovp-agent` 并核对哈希（第 2 步），以 root 试运行 `新文件 version`（第 3 步），把当前文件改名为 `.bak` 并把新文件改名到位（第 4 步），以及第 6 步删除或恢复 `.bak`。退出码 10、11 与 60 秒的确认窗口不变。内置正式公钥的采集端还要求推送带有效签名（D33）。

## 8. 服务端

### 8.1 命令

```
ovp-hub serve            启动服务（默认子命令）
ovp-hub version          版本与联系方式
ovp-hub update           从 GitHub 检查并升级自身（--check 只检查）
ovp-hub user reset-password <name>   重置密码（输出一次性临时密码）
ovp-hub user disable-totp <name>     关闭两步验证
ovp-hub backup <file>    立即备份数据库到文件
ovp-hub doctor           检查数据目录、数据库完整性、磁盘空间
```

其余管理操作全部在网页或 API 完成，不再提供 OmniView 那样的大量命令行子命令。

### 8.2 配置

配置文件默认 `<data_dir>/config.yaml`（可用 `--config` 指定）。

| 环境变量 | 文件键 | 默认 | 说明 |
|---|---|---|---|
| `OVP_LISTEN` | `listen` | `:4399` | 监听地址 |
| `OVP_DATA_DIR` | `data_dir` | Linux `/var/lib/ovp-hub`；Docker `/data` | 数据目录 |
| `OVP_PUBLIC_URL` | `public_url` | 空 | 对外地址，用于安装命令和通知中的链接 |
| `OVP_TLS_CERT` / `OVP_TLS_KEY` | `tls_cert` / `tls_key` | 空 | 直接启用 TLS |
| `OVP_TRUSTED_PROXIES` | `trusted_proxies` | 空 | 逗号分隔 CIDR 或单个 IP（视为 /32、/128），只信任这些来源的 `X-Forwarded-*` |
| `OVP_REPORT_INTERVAL` | `report_interval` | `30s` | 下发给采集端的基础间隔（5s–300s） |
| `OVP_RETENTION_RAW` | `retention.raw` | `24h` | |
| `OVP_RETENTION_1M` | `retention.m1` | `168h` | |
| `OVP_RETENTION_1H` | `retention.h1` | `8760h` | |
| `OVP_RETENTION_ALERTS` | `retention.alerts` | `2160h` | 已恢复告警 |
| `OVP_RETENTION_AUDIT` | `retention.audit` | `4320h` | 审计日志 |
| `OVP_MIN_FREE_MB` | `min_free_mb` | `200` | 低于此值暂停写样本；回到「该值 + max(10%, 50MB)」以上才恢复 |
| `OVP_BACKUP_DIR` | `backup.dir` | `<data_dir>/backups` | |
| `OVP_BACKUP_INTERVAL` | `backup.interval` | `24h` | `0` 关闭 |
| `OVP_BACKUP_KEEP` | `backup.keep` | `7` | 保留份数 |
| `OVP_MASTER_KEY` | — | 空 | Base64 的 32 字节主密钥；为空时用 `<data_dir>/master.key`（首次启动生成，0600） |
| `OVP_UPDATE_CHECK` | `update.check` | `true` | |
| `OVP_GITHUB_MIRROR` | `update.github_mirror` | 空 | |
| `OVP_LOG_LEVEL` | `log_level` | `info` | |

### 8.3 数据库结构

SQLite，`journal_mode=WAL`、`synchronous=NORMAL`、`busy_timeout=5000`、`foreign_keys=ON`。迁移为顺序编号的只进脚本，版本记在 `PRAGMA user_version`。时间一律为 Unix 毫秒整数。

```sql
CREATE TABLE users (
  id INTEGER PRIMARY KEY,
  username TEXT NOT NULL UNIQUE,
  password_hash TEXT NOT NULL,          -- pbkdf2-sha256$600000$<salt b64>$<hash b64>
  role TEXT NOT NULL CHECK (role IN ('admin','operator','viewer')),
  totp_secret_enc BLOB,                 -- 加密；NULL 表示未启用
  must_change_password INTEGER NOT NULL DEFAULT 0,
  disabled INTEGER NOT NULL DEFAULT 0,
  locale TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
);

CREATE TABLE sessions (
  id_hash TEXT PRIMARY KEY,             -- 会话 ID 的 SHA-256
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  ip TEXT NOT NULL, user_agent TEXT NOT NULL
);

CREATE TABLE api_tokens (
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  scope TEXT NOT NULL CHECK (scope IN ('read','write')),
  expires_at INTEGER,                   -- NULL 永不过期
  last_used_at INTEGER,
  created_at INTEGER NOT NULL
);

CREATE TABLE audit_log (
  id INTEGER PRIMARY KEY,
  at INTEGER NOT NULL,
  user_id INTEGER, username TEXT NOT NULL,
  ip TEXT NOT NULL,
  action TEXT NOT NULL,                 -- 例如 device.create、rule.update、login.fail
  target TEXT NOT NULL,
  detail TEXT NOT NULL                  -- JSON，不含密钥
);
CREATE INDEX audit_at ON audit_log(at);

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
  unsupported TEXT NOT NULL DEFAULT '[]',   -- 不支持的指标名 JSON 数组
  last_seen INTEGER NOT NULL DEFAULT 0,
  last_ip TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
);
CREATE INDEX devices_fp ON devices(fingerprint) WHERE fingerprint <> '';

CREATE TABLE enroll_tokens (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  grp TEXT NOT NULL DEFAULT '',         -- 登记的设备自动进入的分组
  expires_at INTEGER,                   -- NULL 永不过期
  max_uses INTEGER NOT NULL DEFAULT 0,  -- 0 不限
  uses INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);

CREATE TABLE device_inventory (
  device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK (kind IN ('hardware','netinfo')),
  json TEXT NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (device_id, kind)
);

CREATE TABLE series (
  id INTEGER PRIMARY KEY,
  device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  metric TEXT NOT NULL,
  label TEXT NOT NULL DEFAULT '',
  last_ts INTEGER NOT NULL DEFAULT 0,
  last_value REAL NOT NULL DEFAULT 0,
  UNIQUE (device_id, metric, label)
);

CREATE TABLE samples_raw (
  series_id INTEGER NOT NULL, ts INTEGER NOT NULL, value REAL NOT NULL,
  PRIMARY KEY (series_id, ts)
) WITHOUT ROWID;

CREATE TABLE samples_1m (
  series_id INTEGER NOT NULL, ts INTEGER NOT NULL,   -- 分钟起点
  avg REAL NOT NULL, max REAL NOT NULL, n INTEGER NOT NULL,
  PRIMARY KEY (series_id, ts)
) WITHOUT ROWID;

CREATE TABLE samples_1h (
  series_id INTEGER NOT NULL, ts INTEGER NOT NULL,   -- 小时起点
  avg REAL NOT NULL, max REAL NOT NULL, n INTEGER NOT NULL,
  PRIMARY KEY (series_id, ts)
) WITHOUT ROWID;

CREATE TABLE probes (
  id INTEGER PRIMARY KEY,
  device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('http','tcp','process')),
  target TEXT NOT NULL,
  interval_sec INTEGER NOT NULL DEFAULT 60,
  timeout_sec INTEGER NOT NULL DEFAULT 10,
  expect TEXT NOT NULL DEFAULT '',
  expect_status INTEGER NOT NULL DEFAULT 0,
  severity TEXT NOT NULL DEFAULT 'warning',
  enabled INTEGER NOT NULL DEFAULT 1,
  last_ok INTEGER,                      -- NULL 未知
  last_checked_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);

CREATE TABLE probe_results_raw (
  probe_id INTEGER NOT NULL, ts INTEGER NOT NULL,
  ok INTEGER NOT NULL, latency_ms INTEGER NOT NULL, detail TEXT NOT NULL,
  PRIMARY KEY (probe_id, ts)
) WITHOUT ROWID;

CREATE TABLE probe_results_1h (
  probe_id INTEGER NOT NULL, ts INTEGER NOT NULL,
  ok_count INTEGER NOT NULL, total INTEGER NOT NULL, avg_latency_ms REAL NOT NULL,
  PRIMARY KEY (probe_id, ts)
) WITHOUT ROWID;

CREATE TABLE channels (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL UNIQUE,
  type TEXT NOT NULL,                   -- feishu|wecom|dingtalk|bark|webhook|email|telegram|ntfy
  config_enc BLOB NOT NULL,             -- 加密的 JSON
  enabled INTEGER NOT NULL DEFAULT 1,
  min_severity TEXT NOT NULL DEFAULT 'info',
  created_at INTEGER NOT NULL
);

CREATE TABLE alert_rules (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  scope_type TEXT NOT NULL CHECK (scope_type IN ('global','group','device')),
  scope_value TEXT NOT NULL DEFAULT '', -- 分组名或设备 ID 字符串
  kind TEXT NOT NULL CHECK (kind IN ('offline','metric','probe')),
  metric TEXT NOT NULL DEFAULT '',
  label TEXT NOT NULL DEFAULT '*',      -- '*' 表示该指标的每个标签分别求值
  op TEXT NOT NULL DEFAULT '>' CHECK (op IN ('>','<')),
  threshold REAL NOT NULL DEFAULT 0,
  recover_threshold REAL,               -- NULL 表示与 threshold 相同
  duration_sec INTEGER NOT NULL DEFAULT 0,
  severity TEXT NOT NULL DEFAULT 'warning' CHECK (severity IN ('info','warning','critical')),
  repeat_sec INTEGER NOT NULL DEFAULT 1800,
  channel_ids TEXT NOT NULL DEFAULT '[]',   -- 空数组表示全部启用的渠道
  enabled INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL
);

CREATE TABLE alerts (
  id INTEGER PRIMARY KEY,
  rule_id INTEGER,                      -- 探测自身触发时为 NULL
  device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  key TEXT NOT NULL,                    -- 去重键，见 9.2
  kind TEXT NOT NULL, severity TEXT NOT NULL,
  title TEXT NOT NULL, detail TEXT NOT NULL,
  value REAL,
  fired_at INTEGER NOT NULL,
  resolved_at INTEGER,                  -- NULL 表示进行中
  last_notified_at INTEGER NOT NULL DEFAULT 0,
  acked_by TEXT NOT NULL DEFAULT '', acked_at INTEGER
);
CREATE UNIQUE INDEX alerts_firing ON alerts(key) WHERE resolved_at IS NULL;
CREATE INDEX alerts_fired ON alerts(fired_at);

CREATE TABLE silences (
  id INTEGER PRIMARY KEY,
  scope_type TEXT NOT NULL CHECK (scope_type IN ('global','group','device')),
  scope_value TEXT NOT NULL DEFAULT '',
  starts_at INTEGER NOT NULL, ends_at INTEGER NOT NULL,
  reason TEXT NOT NULL DEFAULT '',
  created_by TEXT NOT NULL, created_at INTEGER NOT NULL
);

CREATE TABLE settings (
  key TEXT PRIMARY KEY, value TEXT NOT NULL
);
```

### 8.4 写入路径

- 所有写操作经 `store` 的单一写协程（一个 `*sql.DB` 连接专用于写，`SetMaxOpenConns(1)`；另一个只读连接池用于查询）。
- 样本写入批量化：`ingest` 把样本放入通道，写协程每 1 秒或攒够 5000 条提交一次事务。
- `series` 的 `(device_id, metric, label) → id` 映射在内存缓存；`last_ts`、`last_value` 随批次更新，供总览和告警直接读取，避免扫描样本表。
- 磁盘保护触发时丢弃样本批次，但仍更新 `devices.last_seen`。

### 8.5 降采样与保留

维护协程每分钟运行：

1. 把上一个完整分钟的 `samples_raw` 聚合进 `samples_1m`（`INSERT OR REPLACE`，幂等）。
2. 每小时整点后把上一个完整小时的 `samples_1m` 聚合进 `samples_1h`（`avg` 按 `n` 加权）。
3. 每小时把上一个完整小时的 `probe_results_raw` 聚合进 `probe_results_1h`。
4. 每 5 分钟按保留期分批删除过期行（每批最多 20000 行，避免长事务）。
5. 启动时补算停机期间缺失的聚合（从各聚合表的最大 `ts` 起）。

查询范围到数据层的映射：

| 范围 | 表 | 返回点数上限 |
|---|---|---|
| ≤ 2 小时 | `samples_raw` | 原样 |
| ≤ 48 小时 | `samples_1m` | 1440（超出时按桶再平均） |
| > 48 小时 | `samples_1h` | 1000（超出时按桶再平均） |

### 8.6 备份

用 `VACUUM INTO` 生成一致性快照到 `backup.dir/ovp-YYYYMMDD-HHMMSS.db`，保留最近 `backup.keep` 份。`master.key` 不包含在备份中；文档说明恢复时需要同时保留它，否则渠道密钥和 TOTP 需要重新配置。

### 8.7 密钥（`hub/secret`）

```go
package secret

type Box struct{ /* AES-256-GCM */ }

func Open(dataDir string, envKey string) (*Box, error)   // 读取或生成主密钥
func (b *Box) Seal(plaintext []byte) ([]byte, error)      // 输出 nonce||密文
func (b *Box) Unseal(sealed []byte) ([]byte, error)
```

## 9. 告警

### 9.1 规则生效

对每台设备、每种 `(kind, metric)`，取最具体的作用域层级（`device` > `group` > `global`）上的**全部**启用规则；同一层级可以有多条（例如同一指标的 warning 与 critical 两档），各自独立求值；更低层级的规则被完全覆盖。`offline` 和 `probe` 类规则的 `metric` 为空；它们的去重键不含规则 ID，同一层级有多条时由阈值最低的一条决定（并列取 ID 最小的）。引擎内部供后续各期扩展的三个函数（包 `alert`）：`effectiveRules(rules []store.AlertRule, dev *store.Device) []store.AlertRule`、`seedDefaultRules(ctx, st, nowMS) error`、`silenced(silences []store.Silence, dev *store.Device, nowMS int64) bool`。首次启动时写入默认全局规则：

| 名称 | 条件 | 持续 | 级别 |
|---|---|---|---|
| 设备离线 | 超过 90 秒无上报 | — | critical |
| CPU 过高 | `cpu.usage` > 90，恢复 < 80 | 300 秒 | warning |
| 内存过高 | `mem.usage` > 90，恢复 < 85 | 300 秒 | warning |
| 磁盘将满 | `disk.usage`（每个挂载点）> 90，恢复 < 88 | 60 秒 | warning |
| 探测失败 | 连续 3 次失败 | — | 取探测自身的级别 |

### 9.2 状态机

求值周期 10 秒。每个 `(规则, 设备, 标签)` 或 `(探测)` 有独立状态：`ok → pending → firing → ok`。

- 去重键：`rule:<rule_id>:dev:<device_id>:<label>`、`offline:dev:<device_id>`、`probe:<probe_id>`。
- `metric`：读取 `series.last_value`；最新值超过 `3 × 上报间隔` 未更新则视为无数据，不触发也不恢复。越过 `threshold` 进入 `pending`，持续 `duration_sec` 后进入 `firing`；`firing` 状态下回到 `recover_threshold` 以内（对 `>` 是小于恢复阈值）即恢复。
- `offline`：`now − last_seen > 阈值秒`（规则的 `threshold`，默认 90）即触发；设备从未上线过不触发。服务端启动后的前 120 秒不判定离线（等待采集端重连），之后按真实 `last_seen` 计算。
- `probe`：连续失败次数达到规则 `threshold`（默认 3）触发，一次成功即恢复。禁用的探测不求值。
- 触发与恢复都先写库（`alerts` 表），写库成功后才更新内存状态并发通知；写库失败则保持原状态，下个周期重试。
- 重启恢复：启动时从 `alerts` 表加载未恢复的行作为 `firing` 状态。
- 静默：处于生效静默范围内的设备，状态照常流转并写库，但不发通知；静默结束时仍在触发的告警补发一次。
- 重发：`firing` 且距 `last_notified_at` 超过 `repeat_sec`（0 表示不重发）时重发。
- 设备或探测被删除时，其进行中的告警直接标记恢复，不发通知。

### 9.3 通知

```go
package notify

type Message struct {
    Event    string    // fired | resolved | repeat | test | security
    Severity string
    Title    string
    Body     string    // 纯文本，多行
    Device   string
    URL      string    // 面板中的链接；public_url 为空时为空
    At       time.Time
}

type Channel interface {
    Type() string
    Validate(config json.RawMessage) error
    Send(ctx context.Context, config json.RawMessage, msg Message) error
}

func Register(c Channel)
func Get(typ string) (Channel, bool)
```

各渠道配置（JSON 字段）：

| 类型 | 字段 |
|---|---|
| `feishu` | `webhook`、`secret`（可空，签名校验） |
| `wecom` | `webhook` |
| `dingtalk` | `webhook`、`secret`（可空，加签） |
| `bark` | `server`（默认 `https://api.day.app`）、`key` |
| `webhook` | `url`、`secret`（可空，`X-OVP-Signature: sha256=<hex>`，HMAC-SHA256 签请求体） |
| `email` | `host`、`port`、`username`、`password`、`from`、`to`（数组）、`tls`（`starttls`/`tls`/`none`） |
| `telegram` | `bot_token`、`chat_id`、`api_base`（默认 `https://api.telegram.org`） |
| `ntfy` | `server`（默认 `https://ntfy.sh`）、`topic`、`token`（可空） |

分发：

- 每个渠道一个队列（容量 200）和一个工作协程，互不阻塞。
- 每次发送超时 10 秒；失败按 2 秒、8 秒、30 秒重试 3 次。
- 限流：每个渠道每分钟最多 20 条；超出部分合并为一条「另有 N 条告警」摘要，在下一分钟发送。
- 某条消息在指定渠道全部失败时，改发到其余启用的渠道各一次，并写审计日志。
- 渠道的 `min_severity` 过滤低级别消息。
- 接口返回渠道配置时，密钥类字段（`secret`、`password`、`key`、`bot_token`、`token`，以及 `webhook`/`url` 中的查询串**和路径最后一段**——飞书的令牌在路径里）以 `********` 掩码；更新时提交的值与已存值的掩码形式完全相同表示不修改，含掩码但不完全相同则返回 400。
- 安全事件（登录被锁定、管理员密码被重置）以 `security` 事件发往全部启用渠道。

飞书、企业微信、钉钉的请求体格式必须对照各自官方文档编写，并在计划中安排真实机器人验证步骤。

## 10. 认证与权限

- **首次启动**：`users` 表为空时，面板进入初始化向导创建管理员；此时除 `/api/v1/setup` 外的接口返回 `409 setup_required`。向导只在表为空时可用。创建管理员须提供一次性安装码（见 10.1）：服务端每次启动时，只要还没有管理员，就生成新的安装码，以 WARN 级别写入日志（含 `setup_code=` 的那一行）并保存到 `<data_dir>/setup-code`；安装码错误返回 `400 invalid_setup_code`，错误次数与登录失败共用按地址计数的限流，管理员创建成功后安装码作废、文件删除。
- **密码**：最少 10 字符；PBKDF2-SHA256，600000 次迭代，16 字节盐。
- **会话**：登录成功后下发 `ovp_session` Cookie（32 字节随机值，HttpOnly、SameSite=Lax、HTTPS 下 Secure），有效期 7 天，每次请求后若剩余不足 3.5 天则续期。库中只存哈希。
- **TOTP**：RFC 6238，SHA-1、6 位、30 秒，允许 ±1 个时间窗。启用时生成 8 个一次性恢复码（存哈希，放在 `settings` 表的 `totp_recovery:<user_id>`）。
- **登录限流**：同一 IP 或同一用户名 15 分钟内失败 5 次则锁定 15 分钟，并发 `security` 通知。
- **API 令牌**：`Authorization: Bearer ovp_pat_<43 字符>`；`read` 只允许 GET，`write` 允许令牌所属用户角色的全部操作。用令牌访问时不需要 CSRF 校验。
- **CSRF**：Cookie 会话的状态变更请求必须带 `Content-Type: application/json` 且 `Origin`/`Referer` 与请求主机一致。
- **响应头**：`Content-Security-Policy: default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; connect-src 'self'`、`X-Frame-Options: DENY`、`X-Content-Type-Options: nosniff`、`Referrer-Policy: no-referrer`。

角色权限：

| 操作 | viewer | operator | admin |
|---|---|---|---|
| 查看设备、指标、探测、告警 | ✔ | ✔ | ✔ |
| 确认告警、创建静默 | – | ✔ | ✔ |
| 管理设备、探测、规则、渠道、注册令牌、推送采集端升级 | – | ✔ | ✔ |
| 管理自己的密码、TOTP、API 令牌 | ✔ | ✔ | ✔ |
| 管理用户、查看审计日志、系统设置、备份、检查更新 | – | – | ✔ |

### 10.1 第 1 期安全行为的维护者决定（2026-12-11）

以下各项由维护者于 2026-12-11 决定。标为「第 2 期」的各项已由第 2 期计划 7（2026-12-12）处理，括号中是该计划的决定编号：

- **程序目录归属（见 7.7）**：第 1 期保持现有布局，程序目录仍归服务账户所有；以 root 运行 `install`/`uninstall` 等命令时，若可执行文件不归 root 所有，命令拒绝执行，除非带 `--force`。Windows 服务以虚拟账户 `NT SERVICE\OmniViewPlusAgent` 运行。「程序归 root、升级经特权助手」留到第 2 期。**已完成（D34–D36、D47）**：只改 systemd，见 7.7。
- **推送升级的签名校验**：第 1 期中，服务端推送的升级只校验服务端公布的 sha256，只有 `ovp-agent update` 校验发布物签名；采集端侧的签名校验留到第 2 期。**已完成（D31–D33、D46）**：服务端在 `Upgrade` 中转发发布的 `SHA256SUMS` 与 `.sig`（清单也列出未压缩的采集端），内置正式公钥的采集端只接受验签通过的推送。
- **首个管理员**：创建首个管理员须提供一次性安装码（打印在服务端日志中）。
- **重新绑定设备**：重新绑定同一设备时，除原有校验外，还须出示同一分组下有效、未过期、未用尽的注册令牌。重新绑定和登记新机器一样占用令牌的一次使用次数（它同样签发一个可用的设备令牌，`max_uses` 因此限定一个注册令牌总共能签发多少设备令牌）；不满足条件时与无效令牌一样以 4003 拒绝。
- **`install-hub.sh` 的 `.sig` 校验**：暂不做，以后由解压出的 `ovp-hub` 自行校验。**已完成，做法改变（D42 (b)、D43、D44）**：脚本内嵌发布公钥，用 `openssl pkeyutl -verify -rawin`（OpenSSL 3.0 起）自己验签；版本号只向 `api.github.com` 查询；带 `--github-mirror` 时验签为强制。不让 `ovp-hub` 自己验签的原因见第 2 期规格 1.1。
- **指标接口的 300 序列上限**：第 1 期接受，第 2 期再评估。**已完成（D37、D45）**：`GET /api/v1/metrics` 改为按序列的游标分页（每页 300 条，`cursor` / `next_cursor`），网页最多取 3000 条。
- **告警标题本地化**：留到第 2 期。**已完成（D38–D40）**：告警带结构化的 `facts`，面板按读者语言生成说明；默认规则按 `install.locale` 命名；通知渠道仍发服务端文字。

## 11. REST 接口

前缀 `/api/v1`。请求和响应均为 JSON。错误格式：`{"error": {"code": "not_found", "message": "…"}}`。列表接口分页参数 `?limit=`（默认 50，最大 200）与 `?cursor=`，响应 `{"items": [...], "next_cursor": "…"}`。完整字段定义在 `proto/openapi.yaml`。

| 方法与路径 | 最低角色 | 说明 |
|---|---|---|
| `GET /healthz` | 公开 | 存活检查（不在 `/api/v1` 下） |
| `GET /api/v1/setup` | 公开 | `{"required": true/false}` |
| `POST /api/v1/setup` | 公开（仅未初始化时） | 创建管理员 |
| `POST /api/v1/auth/login` | 公开 | `{username, password, totp?}` |
| `POST /api/v1/auth/logout` | viewer | |
| `GET /api/v1/me` | viewer | 当前用户 |
| `PATCH /api/v1/me` | viewer | 改语言 |
| `POST /api/v1/me/password` | viewer | |
| `POST /api/v1/me/totp/begin`、`/confirm`、`DELETE /api/v1/me/totp` | viewer | |
| `GET/POST /api/v1/me/tokens`、`DELETE /api/v1/me/tokens/{id}` | viewer | API 令牌；创建时只返回一次明文 |
| `GET /api/v1/overview` | viewer | 汇总数字 + 设备列表（含最新关键指标、状态、探测与告警计数） |
| `GET /api/v1/devices/{id}` | viewer | 设备详情 + 全部序列的最新值 |
| `GET /api/v1/devices/{id}/series` | viewer | 该设备的序列列表 |
| `GET /api/v1/devices/{id}/metrics?metric=&label=&from=&to=` | viewer | 历史曲线；`metric` 可重复；`label` 缺省为全部标签 |
| `GET /api/v1/metrics?metric=&label=&from=&to=&device=` | viewer | 多设备同一指标（性能看板） |
| `GET /api/v1/devices/{id}/inventory` | viewer | 硬件与 IP 清单 |
| `POST /api/v1/devices/{id}/inventory/refresh` | operator | |
| `POST /api/v1/devices` | operator | 新建设备，返回一次性设备令牌和安装命令 |
| `PATCH /api/v1/devices/{id}`、`DELETE /api/v1/devices/{id}` | operator | |
| `POST /api/v1/devices/{id}/rotate-token` | operator | 轮换后断开现有连接 |
| `POST /api/v1/devices/{id}/upgrade` | operator | 推送采集端升级 |
| `GET/POST /api/v1/enroll-tokens`、`DELETE /api/v1/enroll-tokens/{id}` | operator | |
| `GET/POST /api/v1/devices/{id}/probes` | viewer / operator | |
| `PUT/DELETE /api/v1/probes/{id}` | operator | |
| `GET /api/v1/probes/{id}/history?from=&to=` | viewer | |
| `GET /api/v1/alerts?state=firing|resolved|all&device=` | viewer | |
| `POST /api/v1/alerts/{id}/ack` | operator | |
| `GET/POST /api/v1/rules`、`PUT/DELETE /api/v1/rules/{id}` | viewer / operator | |
| `GET/POST /api/v1/channels`、`PUT/DELETE /api/v1/channels/{id}` | operator | |
| `POST /api/v1/channels/{id}/test` | operator | |
| `GET/POST /api/v1/silences`、`DELETE /api/v1/silences/{id}` | viewer / operator | |
| `GET/POST /api/v1/users`、`PATCH/DELETE /api/v1/users/{id}` | admin | |
| `GET /api/v1/audit` | admin | |
| `GET /api/v1/system/about` | viewer | 版本、提交、构建日期、仓库、邮箱、最新版本信息 |
| `POST /api/v1/system/update-check` | admin | 立即检查更新 |
| `GET /api/v1/system/backups`、`POST /api/v1/system/backups`、`GET /api/v1/system/backups/{name}` | admin | 列出、立即备份、下载 |
| `GET /api/v1/stream?topics=` | viewer | SSE，见第 12 节 |

非 API 路径：

| 路径 | 说明 |
|---|---|
| `GET /ws/agent` | 采集端接入 |
| `GET /install.sh`、`GET /install.ps1` | 安装脚本（把服务端地址渲染进去） |
| `GET /dl/{file}` | 采集端二进制与 `SHA256SUMS`（白名单文件名） |
| 其余 | 内嵌的网页面板；未知路径回退到 `index.html` |

`GET /api/v1/system/about` 响应：

```json
{
  "name": "OmniViewPlus", "version": "0.1.0", "commit": "abc1234", "built": "2027-01-15",
  "repo_url": "https://github.com/tsix2019/omniviewplus",
  "issues_url": "https://github.com/tsix2019/omniviewplus/issues",
  "site_url": "https://tsix2019.github.io/omniviewplus/",
  "contact_email": "tsix2019@gmail.com",
  "license": "Apache-2.0",
  "install_type": "binary",
  "update": {"enabled": true, "checked_at": 1790000000000, "latest": "0.2.0",
             "available": true, "notes_url": "https://github.com/tsix2019/omniviewplus/releases/tag/v0.2.0"}
}
```

## 12. 实时通道（SSE）

`GET /api/v1/stream?topics=overview,alerts,device:12`，`Content-Type: text/event-stream`。每 20 秒发一条注释行保活。

| 主题 | 事件名 | 数据 |
|---|---|---|
| `overview` | `device.status` | `{id, online, last_seen}`（上线、离线时） |
| `overview` | `device.summary` | `{id, cpu, mem, disk_max, rx_bps, tx_bps}`（每台设备最多每 5 秒一条） |
| `device:<id>` | `metrics` | `{ts, samples: [{metric, label, value}]}`（每次上报一条） |
| `device:<id>` | `probe` | `{id, ok, latency_ms, checked_at}` |
| `alerts` | `alert.fired` / `alert.resolved` | 告警对象 |

- `hub/stream` 提供进程内发布订阅：`Publish(topic string, event string, data any)`、`Subscribe(topics []string) (<-chan Event, cancel func())`。订阅者缓冲 64 条，满了丢最旧的。
- 有 `device:<id>` 订阅者时触发 6.2 第 8 条的自适应上报。
- 单用户并发 SSE 连接上限 6。

## 13. 检查更新（`internal/ghrelease`、`hub/update`）

```go
package ghrelease

type Release struct {
    Version  string            // 不带 v 前缀
    NotesURL string
    Assets   map[string]string // 文件名 → 下载地址
}

type Client struct {
    Repo   string        // meta.Repo
    Mirror string        // OVP_GITHUB_MIRROR，可空
    HTTP   *http.Client
}

func (c *Client) Latest(ctx context.Context) (*Release, error)
// Download 下载 asset 并用已验证的 SHA256SUMS 校验
func (c *Client) Download(ctx context.Context, rel *Release, asset, dst string) error
func VerifySums(sums, sig []byte) error   // 用内置 Ed25519 公钥验证 SHA256SUMS.sig
```

- 最新版本取 `https://api.github.com/repos/tsix2019/omniviewplus/releases/latest`（该接口不返回预发布版本）。请求头只带 `User-Agent: OmniViewPlus`，不带版本号以外的任何标识。
- 镜像前缀只作用于下载地址（`<mirror>/<原始地址>`），API 请求不走镜像；API 不可达时记为检查失败，不影响运行。
- 每个发布包含 `SHA256SUMS` 和 `SHA256SUMS.sig`（Ed25519 签名）。公钥以常量内置在 `internal/ghrelease/pubkey.go`；私钥只存在于 GitHub Actions 机密 `OVP_RELEASE_SIGNING_KEY` 中。
- 服务端：启动 5 分钟后首次检查，之后每 24 小时一次；结果存 `settings` 表（`update.latest`、`update.checked_at`、`update.notes_url`），通过 `/system/about` 暴露。
- 采集端二进制仓库：`<data_dir>/agents/<version>/`。来源依次为：发布包或 Docker 镜像内置的 `agents/` 目录（启动时导入）；需要时从 GitHub 下载并校验。`/dl/` 只提供与服务端同版本或更新版本的采集端文件。
- `ovp-hub update` / `ovp-agent update`：检查 → 下载对应系统和架构的压缩包 → 验签校验 → 与 7.8 相同的替换与回滚流程。`install_type` 不是 `binary` 时只打印最新版本和升级指引。
- 安装类型判定：环境变量 `OVP_INSTALL_TYPE` 优先（Docker 镜像设为 `docker`，各平台包设为 `package`），否则为 `binary`。

发布物命名：

| 文件 | 内容 |
|---|---|
| `ovp-agent_<version>_<os>_<arch>.tar.gz`（Windows 为 `.zip`） | 采集端 |
| `ovp-hub_<version>_<os>_<arch>.tar.gz`（Windows 为 `.zip`） | 服务端（含 `agents/` 目录下全部架构的采集端） |
| `SHA256SUMS`、`SHA256SUMS.sig` | 校验和与签名 |

从 v0.4 起（第 2 期计划 7，D31），`SHA256SUMS` 也列出未压缩的采集端文件 `ovp-agent_<version>_<os>_<arch>[.exe]`，即服务端 `/dl/` 提供、推送给采集端的文件；它们不作为单独的发布物上传。

`<arch>` 取值：`amd64`、`arm64`、`armv7`、`386`、`riscv64`、`mipsle`、`mips`。服务端只构建 `linux/amd64`、`linux/arm64`、`linux/armv7`、`windows/amd64`、`darwin/amd64`、`darwin/arm64`。

## 14. 网页面板

### 14.1 结构

```
/web/src
  /api        由 openapi.yaml 生成的类型 + fetch 封装 + SSE 封装
  /stores     Pinia：auth、overview、device、alerts、settings、about
  /i18n       zh-CN.json、en.json
  /styles     tokens.css（设计变量）、glass.css、base.css
  /components 通用组件（GlassCard、StatTile、MetricChart、DataTable、Dialog、Toast…）
  /views      页面
  router.ts、main.ts、App.vue
```

### 14.2 路由

| 路径 | 页面 | 最低角色 |
|---|---|---|
| `/setup` | 初始化向导 | 公开 |
| `/login` | 登录（含 TOTP 步骤） | 公开 |
| `/` | 总览 | viewer |
| `/devices/:id` | 设备详情 | viewer |
| `/board` | 性能看板 | viewer |
| `/alerts` | 告警 | viewer |
| `/settings/devices` | 设备与注册令牌 | operator |
| `/settings/rules` | 告警规则 | operator |
| `/settings/channels` | 通知渠道 | operator |
| `/settings/silences` | 静默 | operator |
| `/settings/users` | 用户 | admin |
| `/settings/audit` | 审计日志 | admin |
| `/settings/system` | 备份、检查更新 | admin |
| `/account` | 密码、TOTP、API 令牌、语言 | viewer |
| `/about` | 关于：版本、检查更新、联系作者、仓库与反馈链接、许可证 | viewer |

### 14.3 行为要求

- 总览：汇总数字（在线、离线、从未连接、进行中告警、失败探测）；按名称/主机名/IP 搜索；按分组和状态筛选；卡片与表格两种视图；排序；通过 SSE 实时更新。
- 设备详情：实时指标卡；历史曲线范围 1 小时、6 小时、24 小时、7 天、30 天、1 年；每核 CPU、每挂载点磁盘、每网卡、每磁盘 IO 的图表；探测列表与历史；最近告警；硬件清单。不支持的指标显示「不支持」。
- 「关于」页：显示 `/system/about` 的内容；有新版本时显示版本号与更新日志链接；管理员可点「立即检查」；邮箱为 `mailto:` 链接。有新版本时顶栏对管理员显示一个小提示点。
- SSE 断开时每 5 秒重试，重试期间以 15 秒轮询兜底，并显示「实时连接已断开」提示。
- 国际化：全部文案走语言包；语言取用户设置，其次浏览器语言，默认英文；提供测试确保两份语言包的键完全一致。
- 视觉：玻璃风格（半透明表面 + `backdrop-filter: blur()` + 细边框高光），设计变量集中在 `tokens.css`；浅色、深色、跟随系统；`@supports not (backdrop-filter: blur(1px))` 时回退为不透明表面；尊重 `prefers-reduced-transparency` 和 `prefers-reduced-motion`。
- 响应式：断点 720px 以下为单栏 + 底部标签栏。
- PWA：清单文件、图标、仅缓存静态外壳的 Service Worker（不缓存 API 响应）。
- 无障碍：对话框焦点陷阱、表头 `aria-sort`、图表提供表格化的文本替代。
- 构建产物不入库：`web/dist` 在 `.gitignore` 中；`hub/webui` 通过 `//go:embed all:dist` 嵌入由构建脚本复制过来的产物；没有产物时（纯后端开发）嵌入一个占位页面，由构建标签 `nowebui` 控制。

## 15. 安装与发布

### 15.1 安装脚本

- `install.sh`（POSIX sh）：检测系统与架构 → 从服务端 `/dl/` 下载采集端（失败则回退到 GitHub Releases，支持 `--github-mirror`）→ 校验 SHA-256 → 安装到 `/usr/local/bin/ovp-agent` → 执行 `ovp-agent install`。参数：`--hub`、`--token`、`--enroll-token`、`--name`、`--no-service`、`--uninstall`、`--dry-run`。支持 systemd、OpenRC、procd、launchd。
- `install.ps1`：同等功能，安装到 `%ProgramFiles%\OmniViewPlus\agent\`。参数为 PowerShell 写法，含 `-ProbeWrite`（对应 `--probe-write`；`-ProbeWrite:$false` 关闭，不写则保留已保存的选择；第 2 期计划 7 Task 14）。
- 面板「添加设备」对话框生成的命令：
  `curl -fsSL https://<hub>/install.sh | sh -s -- --hub https://<hub> --token <token>`
- 服务端安装：`deploy/install-hub.sh`（systemd）和 `docker-compose.yml`。

### 15.2 Docker

- `ghcr.io/tsix2019/omniviewplus-hub`：`linux/amd64`、`linux/arm64`、`linux/arm/v7`；基于 `alpine`；用户 10001；卷 `/data`；端口 4399；健康检查 `/healthz`；`OVP_INSTALL_TYPE=docker`；内置全部架构的采集端。
- `ghcr.io/tsix2019/omniviewplus-agent`：同上三种架构，另加 `linux/386`、`linux/riscv64`；文档给出需要的挂载（`/proc`、`/sys`、根文件系统只读）与 `--network host --pid host`。

### 15.3 CI 与发布

- `ci.yml`（每次推送和 PR）：Go `vet` + 测试（Linux、Windows、macOS）；全部目标交叉编译；mipsle 与 armv7 二进制在 QEMU 用户态下运行 `ovp-agent diagnose` 冒烟；前端类型检查、测试、构建；OpenAPI 描述校验；语言包键一致性检查；GoReleaser 快照构建。
- `release-please.yml`：维护发布 PR 与 `CHANGELOG.md`。
- `release.yml`（`v*` 标签）：构建前端 → GoReleaser 构建全部压缩包和镜像 → 用机密私钥签名 `SHA256SUMS` → 发布 GitHub Release。
- `site.yml`：构建并部署 `/site` 到 GitHub Pages。

## 16. 官网与开源配套

- `/site`（VitePress）：`/`（英文）和 `/zh/`（中文）两套；首页（特性、截图占位、支持平台、安装命令）；指南：快速开始、Docker 安装、脚本安装、配置参考（服务端、采集端）、告警与通知、检查更新、常见问题、联系；API 参考页由 `openapi.yaml` 渲染。页脚：许可证、GitHub 链接、联系邮箱。
- 根目录文件：`LICENSE`、`NOTICE`、`README.md`、`README.zh-CN.md`、`CONTRIBUTING.md`、`CODE_OF_CONDUCT.md`（Contributor Covenant，举报邮箱为联系邮箱）、`SECURITY.md`（漏洞发到联系邮箱，承诺 7 天内回复）、`CHANGELOG.md`、`.editorconfig`、`.gitattributes`（`* text=auto eol=lf`）、`.gitignore`。
- `.github`：问题模板（缺陷、功能建议）、PR 模板、`dependabot.yml`。

## 17. 测试要求

| 层 | 要求 |
|---|---|
| 单元 | 协议校验、采集器（速率计算、过滤规则）、探测白名单（含 DNS 重绑定用例）、存储（迁移、批量写、降采样幂等、保留期）、告警状态机（表驱动，使用可注入时钟）、通知各渠道（用 `httptest` 断言请求体）、认证（密码、TOTP 对照 RFC 测试向量、会话、限流）、版本比较与签名校验 |
| 接口契约 | 每个 REST 路由至少一个测试，用 `kin-openapi` 校验响应符合 `openapi.yaml`；每个路由的角色限制有测试 |
| 端到端 | `internal/e2e`：真实启动服务端与采集端进程，验证登记、上报、断线补传、自适应上报、告警触发与恢复、采集端升级与回滚 |
| 负载 | `internal/sim`：500 台模拟采集端、30 秒间隔、运行 10 分钟无错误（CI 中跑 50 台、1 分钟的缩小版） |
| 前端 | 数据模型与关键组件的 Vitest 测试；语言包键一致性 |

所有依赖时间的逻辑通过接口注入时钟，测试中不使用固定 `sleep` 等待。

## 18. 验收标准

1. 在 Linux、Windows、macOS 上用面板生成的一条命令装好采集端，30 秒内在总览上线。
2. 用一个注册令牌在两台机器上执行同一条命令，得到两台独立的设备；在同一台机器上重复执行不产生重复设备。
3. 500 台模拟采集端同时连接，服务端运行 24 小时，日志中没有 `SQLITE_BUSY`，内存占用稳定。
4. 采集端在 `linux/mipsle`（QEMU）上运行，常驻内存不超过约 15MB；二进制在 mips/mipsle 上不超过 11 MiB，其余平台不超过 10 MiB。

> 修订（2026-12-11）：二进制大小目标由约 8MB 改为 mips/mipsle ≤ 11 MiB、其余平台 ≤ 10 MiB，原因是在 mipsle 上实测为 10.06 MiB。常驻内存目标不变。

> 修订（2026-12-12）：darwin/amd64 与 darwin/arm64 的上限也改为 11 MiB（11,534,336 字节），与 mips/mipsle 相同；其余目标仍为 10 MiB（10,485,760 字节）。10 MiB 是为小闪存的路由器和 NAS 设定的，macOS 是桌面平台，darwin/amd64 在第 2 期结束时实测为 10,527,248 字节。CI 构建并检查 GoReleaser 的全部 11 个采集端目标（第 2 期决定 D48，见第 2 期规格附录 A）。

> 修订（2026-12-16）：linux/amd64 的上限也改为 11 MiB（11,534,336 字节）。第 5 期加入系统日志查看后，精简代码仍超出 10 MiB 162 字节（实测 10,485,922 字节，提交 d16ed8c）；linux/amd64 是服务器平台，不是小闪存设备。路由器目标（mips、mipsle、armv7）及其余目标不变（第 5 期决定 P5-j，见第 5 期规格附录 A）。

> 修订（2026-12-16）：linux/mips 与 linux/mipsle 的上限改为 12 MiB（12,582,912 字节）。加入路由器按设备流量采集后实测 11,534,529 字节，超出 11 MiB 193 字节；mips 构建的文件大小以 64 KiB 为单位增长，精简代码无法收回这一页（第 5 期决定 P5-o，见第 5 期规格附录 A）。其余目标不变。

> 修订（2026-12-17）：第 5 期加入 freebsd/amd64 作为第 12 个采集端目标，上限为 10 MiB（10,485,760 字节），实测 10,055,852 字节。CI 与 `internal/agentsize` 检查全部 12 个目标（第 2 期规格 D48 的修订说明也记了这一点）。

> 修订（2026-12-17，第 6 期）：全部 12 个采集端目标的上限统一为 16 MiB（16,777,216 字节；第 6 期用户决定 2），取代上面 10/11/12 MiB 三档（D48、P5-j、P5-o）。统一时最大的目标是 linux/mips 与 linux/mipsle，约 11.5 MB；小闪存路由器的实际占用以压缩后的软件包为准。见[第 6 期规格](2026-12-17-phase-6-alerting-polish-spec.md)第 4 节。

5. 断网 5 分钟后恢复，历史曲线无缺口。
6. 可以查看 30 天范围的磁盘用量、分网卡流量和磁盘 IO 历史。
7. 打开设备详情页时该设备曲线每秒更新；关闭页面 2 分钟内采集端恢复为 30 秒上报。
8. CPU 在阈值附近波动时不反复触发告警（滞回生效）。
9. 八种通知渠道的测试发送全部成功；飞书、企业微信、钉钉经真实机器人验证。
10. 数据库文件中搜索不到任何渠道密钥的明文。
11. 只读用户无法执行任何变更操作；每个变更操作在审计日志中有记录。
12. 界面可在中英文之间切换，无遗漏的硬编码文案。
13. 发布 v0.1.1 后，v0.1.0 的服务端在 24 小时内在「关于」页提示新版本；`ovp-hub update` 和 `ovp-agent update` 能完成升级；篡改过的发布文件被拒绝。
14. `ovp-hub version`、`ovp-agent version`、面板「关于」页、官网页脚都显示联系邮箱。
15. 官网在 `https://tsix2019.github.io/omniviewplus/` 可访问，中英文各有首页和快速开始。

## 19. 跨计划 Go 接口

各计划之间互相调用的签名在这里定死。计划内部的私有函数自行设计；这里列出的名字和类型不得改动。

```go
// ---------- proto/validate（计划 1）----------
package validate

const (
    MaxFrameBytes   = 1 << 20
    MaxSamples      = 4000
    MaxProbeResults = 500
)

func CleanString(s string, max int) string          // 去控制字符并截断
func MetricName(s string) bool
func Hello(h *ovpv1.Hello) error                    // 就地清洗；不可修复时返回错误
func Report(r *ovpv1.Report) error                  // 就地清洗并丢弃非法样本
func Hardware(h *ovpv1.Hardware) error
func NetInfo(n *ovpv1.NetInfo) error
func ProbeSpec(p *ovpv1.ProbeSpec) error

// ---------- internal/semver（计划 1）----------
package semver

func Compare(a, b string) int                       // -1/0/1；容忍 v 前缀；预发布低于正式版
func Valid(s string) bool

// ---------- internal/clock（计划 1）----------
package clock

type Clock interface {
    Now() time.Time
    NewTicker(d time.Duration) Ticker
    After(d time.Duration) <-chan time.Time
}
type Ticker interface { C() <-chan time.Time; Stop() }
func Real() Clock
type Fake struct{ /* … */ }                         // 测试用
func NewFake(start time.Time) *Fake
func (f *Fake) Advance(d time.Duration)

// ---------- internal/selfupdate（计划 2 建立；计划 7 的 update 命令复用）----------
package selfupdate

const (
    ExitRestart    = 10   // 升级后请服务管理器重启
    ExitRolledBack = 11
)
// Replace 试运行 newPath 的 version 子命令（输出须含 wantVersion），
// 把当前可执行文件改名为 .bak，再把 newPath 原子改名到位
func Replace(newPath, wantVersion string) error
func Pending() bool        // 当前可执行文件旁是否存在 .bak
func Confirm() error       // 删除 .bak
func Rollback() error      // 用 .bak 恢复

// ---------- hub/maintenance（计划 3 建立；计划 4 的备份路由与命令复用）----------
package maintenance

type BackupInfo struct{ Name string; Size int64; CreatedAt int64 }
func Backup(ctx context.Context, st *store.Store, dir string, keep int, clk clock.Clock) (BackupInfo, error)
func ListBackups(dir string) ([]BackupInfo, error)
func BackupTo(ctx context.Context, st *store.Store, file string) error   // ovp-hub backup <file>

// ---------- hub/store（计划 3 建立；计划 4、5、7 追加各自的表访问方法）----------
package store

type Store struct{ /* … */ }

func Open(ctx context.Context, path string, clk clock.Clock) (*Store, error)
func (s *Store) Close() error
// Write 在单一写协程中执行 fn；所有写操作都经过它
func (s *Store) Write(ctx context.Context, fn func(tx *sql.Tx) error) error
func (s *Store) Reader() *sql.DB                    // 只读连接池

var ErrNotFound = errors.New("store: not found")

type Device struct {
    ID                                  int64
    Name, Group, Note                   string
    Fingerprint                         string
    Hostname, OS, Arch, Platform, Kernel string
    AgentVersion, InstallType           string
    Unsupported                         []string
    LastSeen                            int64   // Unix 毫秒
    LastIP                              string
    CreatedAt                           int64
}

func (s *Store) CreateDevice(ctx context.Context, name, group, tokenHash, fingerprint string) (int64, error)
func (s *Store) DeviceByTokenHash(ctx context.Context, tokenHash string) (*Device, error)
func (s *Store) DeviceByFingerprint(ctx context.Context, fp string) (*Device, error)
func (s *Store) GetDevice(ctx context.Context, id int64) (*Device, error)
func (s *Store) ListDevices(ctx context.Context) ([]Device, error)
func (s *Store) UpdateDeviceHello(ctx context.Context, id int64, h *ovpv1.Hello, ip string) error
func (s *Store) TouchDevice(id int64, tsMS int64)   // 异步，合并进下一批写入

type SamplePoint struct {
    DeviceID int64
    Metric   string
    Label    string
    TS       int64   // Unix 毫秒
    Value    float64
}
func (s *Store) AppendSamples(points []SamplePoint) // 异步入队，批量提交
func (s *Store) Flush(ctx context.Context) error    // 测试与关闭时用

type Latest struct{ Metric, Label string; TS int64; Value float64 }
func (s *Store) LatestByDevice(ctx context.Context, deviceID int64) ([]Latest, error)
func (s *Store) LatestValue(deviceID int64, metric, label string) (Latest, bool)   // 读内存缓存
func (s *Store) LatestLabels(deviceID int64, metric string) []Latest               // 读内存缓存

type Point struct{ TS int64; Avg, Max float64 }
type SeriesData struct{ DeviceID int64; Metric, Label string; Points []Point }
func (s *Store) QueryRange(ctx context.Context, deviceIDs []int64, metrics []string, label *string, fromMS, toMS int64) ([]SeriesData, error)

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
func (s *Store) ListProbes(ctx context.Context, deviceID int64) ([]Probe, error)   // deviceID=0 表示全部
func (s *Store) AppendProbeResults(deviceID int64, rs []*ovpv1.ProbeResult, recvMS int64, ageMS uint32)

func (s *Store) SaveInventory(ctx context.Context, deviceID int64, kind string, json []byte) error
func (s *Store) GetSetting(ctx context.Context, key string) (string, bool, error)
func (s *Store) SetSetting(ctx context.Context, key, value string) error

// ---------- hub/ingest（计划 3）----------
package ingest

type Hub struct{ /* … */ }

type Options struct {
    Store          *store.Store
    Clock          clock.Clock
    ReportInterval time.Duration
    HubVersion     string
    OnReport       func(deviceID int64, tsMS int64, samples []*ovpv1.Sample)     // 计划 4 接到 SSE
    OnProbe        func(deviceID int64, r *ovpv1.ProbeResult)
    OnStatus       func(deviceID int64, online bool)
}
func New(o Options) *Hub
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request)   // 挂在 /ws/agent
func (h *Hub) Online(deviceID int64) bool
func (h *Hub) PushConfig(deviceID int64)                           // 探测变更后重新下发
func (h *Hub) Boost(deviceID int64)                                // 发一次 SetRate{1,90}
func (h *Hub) RefreshHardware(deviceID int64) bool
func (h *Hub) SendUpgrade(deviceID int64, u *ovpv1.Upgrade) bool
func (h *Hub) Disconnect(deviceID int64, code int)                 // 轮换令牌、删除设备时
func (h *Hub) OnUpgradeResult(fn func(deviceID int64, r *ovpv1.UpgradeResult))

// 令牌工具（设备、注册、API 令牌共用）
func NewToken(prefix string) (plain string, hash string)           // prefix: "ovp_dev_" | "ovp_enr_" | "ovp_pat_"
func HashToken(plain string) string                                // SHA-256 十六进制

// ---------- hub/secret（计划 3）----------  见 8.7

// ---------- hub/stream（计划 4）----------
package stream

type Event struct{ Topic, Name string; Data []byte }               // Data 为 JSON
type Bus struct{ /* … */ }
func NewBus() *Bus
func (b *Bus) Publish(topic, name string, data any)
func (b *Bus) Subscribe(topics []string) (<-chan Event, func())
func (b *Bus) HasSubscribers(topic string) bool

// ---------- hub/auth（计划 4）----------
package auth

type Role string
const ( RoleViewer Role = "viewer"; RoleOperator Role = "operator"; RoleAdmin Role = "admin" )
func (r Role) AtLeast(min Role) bool

type Principal struct {
    UserID    int64
    Username  string
    Role      Role
    ViaToken  bool
    ReadOnly  bool      // read 范围的 API 令牌
}
func FromContext(ctx context.Context) (*Principal, bool)

// ---------- hub/api（计划 4 建立；计划 5、7 注册各自路由）----------
package api

type Server struct{ /* … */ }
type Deps struct {
    Store   *store.Store
    Ingest  *ingest.Hub
    Bus     *stream.Bus
    Secret  *secret.Box
    Clock   clock.Clock
    Config  *config.Config
}
func New(d Deps) *Server
func (s *Server) Handler() http.Handler
// Handle 注册一个带角色校验、审计和统一错误处理的路由；pattern 形如 "GET /api/v1/rules"
func (s *Server) Handle(pattern string, min auth.Role, h HandlerFunc)
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error
func WriteJSON(w http.ResponseWriter, status int, v any)
func Error(status int, code, message string) error                 // 返回给 Handle 统一输出
func DecodeJSON(r *http.Request, v any) error                      // 限制 1MiB，拒绝未知字段
func (s *Server) Audit(r *http.Request, action, target string, detail any)

// ---------- hub/notify（计划 5）----------  接口见 9.3，另加：
type Dispatcher struct{ /* … */ }
func NewDispatcher(st *store.Store, box *secret.Box, clk clock.Clock) *Dispatcher
func (d *Dispatcher) Send(channelIDs []int64, msg Message)         // 空切片表示全部启用渠道
func (d *Dispatcher) Test(ctx context.Context, channelID int64) error

// ---------- hub/alert（计划 5）----------
package alert

type Engine struct{ /* … */ }
func NewEngine(st *store.Store, ing *ingest.Hub, n *notify.Dispatcher, bus *stream.Bus, clk clock.Clock, publicURL string) *Engine
func (e *Engine) Run(ctx context.Context)
func (e *Engine) RegisterRoutes(s *api.Server)                     // rules、channels、silences、alerts 路由
```

### 19.1 补充约定（编写计划 1 时确定）

```go
// ---------- proto/metrics（计划 1）----------
package metrics

const (
    CPUUsage, CPUCoreUsage                    = "cpu.usage", "cpu.core.usage"
    MemUsed, MemTotal, MemUsage               = "mem.used", "mem.total", "mem.usage"
    SwapUsed, SwapTotal                       = "swap.used", "swap.total"
    Load1, Load5, Load15, Uptime              = "load.1", "load.5", "load.15", "uptime"
    DiskUsed, DiskTotal, DiskUsage            = "disk.used", "disk.total", "disk.usage"
    DiskIOReadBPS, DiskIOWriteBPS, DiskIOBusy = "diskio.read_bps", "diskio.write_bps", "diskio.busy"
    NetRxBPS, NetTxBPS                        = "net.rx_bps", "net.tx_bps"
    NetRxTotal, NetTxTotal                    = "net.rx_total", "net.tx_total"

    MaxLabelLen        = 128
    MaxSeriesPerDevice = 2000
    MaxCPUCores        = 64
)
func All() []string
func IsPercent(name string) bool

// ---------- proto/meta（计划 1）----------
func VersionText(binary string) string        // 第 4 节的三行 version 输出

// ---------- proto/validate（计划 1）追加 ----------
var ErrInvalid = errors.New("validate: invalid")   // 所有校验错误都包装它
const (
    MaxHardwareBytes = 64 << 10
    MaxNetInfoBytes  = 8 << 10
    MinProbeIntervalSec, MaxProbeIntervalSec = 10, 3600
    MinProbeTimeoutSec, MaxProbeTimeoutSec   = 1, 30
)

// ---------- internal/clock（计划 1）追加 ----------
func (f *Fake) BlockUntil(n int)              // 阻塞到有 n 个等待者（After/Ticker）为止

// ---------- proto/ovp/v1/consts.go（手写，计划 1 建立；采集端与服务端共用）----------
package ovpv1

const (
    Subprotocol     = "ovp.v1"
    ProtocolVersion = 1

    CloseProtocol    = 4001   // 协议不兼容
    CloseBadToken    = 4003   // 令牌无效
    CloseReplaced    = 4008   // 被新连接顶替
    CloseRateLimited = 4029   // 限流

    PingInterval = 25 * time.Second
    PingTimeout  = 10 * time.Second

    HeaderEnroll      = "X-OVP-Enroll"
    HeaderFingerprint = "X-OVP-Fingerprint"
)
```

其他约定：

- 生成代码的字段名遵循 protoc-gen-go 的规则：`Hello.Os`、`ProbeResult.ProbeId`、`Welcome.DeviceId`、`Hardware.Json`、`Upgrade.Url`、`Upgrade.Sha256`、`SetRate.TtlSec`；oneof 包装类型为 `AgentMessage_Hello`、`HubMessage_SetRate` 等。
- `go.mod` 在 `go 1.26` 之外另写 `toolchain` 行；构建与生成脚本放在 `scripts/*.sh`，不使用 Makefile；协议代码用 buf 生成（`go run` 方式调用，不进入 `go.mod`）。
- `validate.Hello` 不把 `os` 限定为三种系统（为 FreeBSD 预留）；`validate.Report` 在超过帧上限时整帧报错；`validate.ProbeSpec` 对越界值报错而不是钳制，调用方须先填默认值（间隔 60、超时 10）。
- `semver.Compare` 对非法输入：非法版本低于任何合法版本，两个非法版本相等（因此 `dev` 低于任何发布版）。
- 限流（6.3 末条）和 `age_ms` 超过 1 小时丢弃（6.2 第 7 条）由 `hub/ingest` 实现，不在 `proto/validate`。
- `.gitignore`、`.gitattributes`、`.editorconfig` 由计划 1 建立，计划 8 不重复创建。`hub/webui/dist/` 被忽略；`nowebui` 构建标签下的占位页面放在 `hub/webui/placeholder/`（入库）。
- 硬件清单与 IP 信息的包为 `agent/inventory`。

### 19.2 补充约定（编写计划 3 时确定）

```go
// ---------- hub/config ----------
func Load(args []string, getenv func(string) string) (*Config, []string, error)   // 返回剩余参数
func (c *Config) DBPath() string                    // <data_dir>/ovp.db
// 字段：Listen、DataDir、PublicURL、TLSCert、TLSKey、TrustedProxies、ReportInterval、
//       Retention{Raw,M1,H1,Alerts,Audit}、MinFreeMB、Backup{Dir,Interval,Keep}、
//       Update{Check,GitHubMirror}、LogLevel
// 命令行参数名由配置键机械推导（--data-dir、--retention-raw…），另有 --config

// ---------- hub/store 追加 ----------
var ErrClosed, ErrEnrollExpired, ErrEnrollExhausted error
func (s *Store) EnrollDevice(ctx context.Context, p EnrollParams) (EnrollResult, error)
func (s *Store) ForgetDevice(id int64)              // 删除设备后清理内存缓存
func (s *Store) SetSampleWritesPaused(bool)
func (s *Store) VacuumInto(ctx context.Context, file string) error
func (s *Store) IntegrityCheck(ctx context.Context) ([]string, error) // 返回 integrity_check 的问题行，空切片表示完好
func (s *Store) SchemaVersion(ctx context.Context) (int, error)

// ---------- hub/ingest 追加 ----------
const ( PrefixDevice = "ovp_dev_"; PrefixEnroll = "ovp_enr_"; PrefixAPI = "ovp_pat_" )
func (h *Hub) Close()
```

- 数据库文件为 `<data_dir>/ovp.db`。
- 每次用注册令牌认证成功都会在 `Welcome.issued_token` 下发设备令牌：指纹已登记的设备令牌被轮换，并且（按 10.1 的决定）要求注册令牌未过期、未用尽且与该设备同一分组，同样消耗一次 `max_uses`。采集端只要收到非空的 `issued_token` 就覆盖本地保存的令牌。 因此「持有该设备所在分组的有效注册令牌 + 知道某设备的指纹」就能轮换该设备的令牌并挤掉它的采集端：指纹应视为敏感信息（不在界面、日志、公开状态页中显示完整指纹），注册令牌应设有效期或次数上限。
- `Report` 限流为令牌桶：每秒 2 帧、突发 600 帧（容纳断线补传）。
- 令牌无效时先完成 WebSocket 握手再以 4003 关闭（HTTP 状态码无法携带关闭码）。
- 删除设备或轮换令牌后，接口层须调用 `store.ForgetDevice(id)` 与 `ingest.Disconnect(id, ovpv1.CloseBadToken)`。
- 根中间件按 `trusted_proxies` 改写 `r.RemoteAddr`，处理器直接读取它作为客户端 IP。
- `hub/cmd/ovp-hub` 的扩展点以注释标记给出：`// cmd:extend`（追加子命令，形如 `command{name, summary, run func(ctx, args, stdout, stderr) int}`）、`// app:fields`、`// wire:bus`、`// wire:api`、`// wire:alert`、`// wire:update`。装配时可用的成员：`a.cfg`、`a.clk`、`a.log`、`a.box`、`a.st`、`a.ing`、`a.mux`（`*http.ServeMux`）、`a.background(fn func(ctx))`，以及回调切片 `a.reportSinks`、`a.probeSinks`、`a.statusSinks`（只能在开始监听前追加）。

### 19.3 补充约定（编写计划 4 时确定）

```go
// ---------- hub/api 追加 ----------
func (s *Server) OnSecurity(fn func(title, body string))   // 登录锁定等安全事件；计划 5 在 wire:alert 处接上 disp.Security
func (s *Server) SetFallback(h http.Handler)               // 非 /api/ 路径的回退（网页面板）
func (s *Server) Routes() []Route

// ---------- hub/stream 追加 ----------
const ( TopicOverview = "overview"; TopicAlerts = "alerts" )
func DeviceTopic(id int64) string
func ParseTopics(s string) ([]string, error)
func (b *Bus) Topics() []string
func (b *Bus) OnSubscribe(fn func(topic string))

// ---------- hub/store 追加 ----------
var ErrConflict error

// ---------- hub/hubtest（测试装配包，计划 4 建立；后续所有计划的路由测试共用）----------
const (
	Anonymous auth.Role = ""         // 不带凭据
	ReadOnly  auth.Role = "readonly" // 用 read 范围的令牌（属于 admin 用户）

	Password         = "correct-horse-battery" // New 创建的每个用户的密码
	Origin           = "http://hub.test"
	RemoteAddr       = "192.0.2.1:40000"
	StartMS    int64 = 1_790_000_000_000 // 假时钟起点（Unix 毫秒）
)

type Env struct {
	Server  *api.Server  // 发请求前可在其上注册更多路由
	Handler http.Handler // Server.Handler()
	Store   *store.Store
	Clock   *clock.Fake
	Bus     *stream.Bus
	Secret  *secret.Box
	Ingest  *ingest.Hub  // 真实对象，没有采集端连接：所有设备离线
	Config  *config.Config
	Dir     string       // 临时数据目录
}

type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

func New(t testing.TB, tweak ...func(*config.Config)) *Env
func (e *Env) UserID(role auth.Role) int64
func (e *Env) Token(role auth.Role) string
func (e *Env) Do(role auth.Role, method, path string, body any) *Response    // 按 proto/openapi.yaml 校验
func (e *Env) DoRaw(role auth.Role, method, path string, body any) *Response // 不校验
func (r *Response) JSON(v any)
func (r *Response) ErrorCode() string
func SpecPath() string
```

- `hubtest.New` 创建三个以角色命名的用户（`admin` 的 ID 为 1、`operator`、`viewer`），各有一个 write 范围的 API 令牌，另有一个属于 `admin` 的 read 范围令牌。`Do` 一律用 `Authorization: Bearer` 认证（因此不涉及 CSRF），非 GET/HEAD 请求自动带 `Content-Type: application/json`；`body` 可为 nil、`[]byte`、`string` 或可序列化为 JSON 的值。
- `Do` 校验路径、方法、状态码与响应体是否符合 `proto/openapi.yaml`，不符合时 `t.Errorf` 但仍返回响应。后续计划必须先把自己的路径写进 `openapi.yaml`，再写基于 `Do` 的测试。不在描述里的路径（测试路由、面板）和事件流用 `DoRaw`。
- 需要 Cookie 会话的测试用 `POST /api/v1/auth/login` 与 `hubtest.Password` 自行登录。需要在线设备或观察 `PushConfig`、`SendUpgrade` 调用的测试在各自的包内做，不经 `hubtest`。
- `hub/api` 包内测试因导入环不能使用 `hubtest`，保留自己的内部装配。
- `hub/hubtest` 与 `kin-openapi` 只允许被测试引用：`TestOnlyTestsImportHubtest` 检查 `ovp-hub` 的依赖闭包中不含这两者。
- 任何计划不得另建同类装配包（如 `hub/internal/hubtest`）或在本包中重复定义上述符号；需要额外辅助函数时放在各自包的 `_test.go` 里。

- 主程序里总线与接口服务的字段名为 `a.bus`、`a.api`。`api.Server.Handler()` 一次性挂在 `/` 上（接口、其余 `/api/` 路径的 JSON 404、面板回退）；`/healthz`、`/ws/agent`、`/install.sh`、`/dl/` 等以更具体的路径注册在根路由上。
- OpenAPI 为 3.0，路径写全（`/api/v1/...`），公共组件名为 `Error`、`Limit`、`Cursor`。
- HTTPS 的判定：`r.TLS != nil`，或该请求的直连对端在 `trusted_proxies` 内且 `X-Forwarded-Proto: https`（按请求判断，不是「只要配置了可信代理」）。不采信 `X-Forwarded-Host`。根中间件 `realIP` 在改写 `RemoteAddr` 之前调用 `api.NoteForwardedProto(r, trusted []netip.Prefix) *http.Request` 把结论写入请求上下文，`hub/api` 导出 `func IsHTTPS(r *http.Request) bool` 供其他包使用（它自己不读请求头）。
- 其他包需要为某个用户建立登录会话时（如 OIDC 回调），调用 `func (s *Server) StartSession(w http.ResponseWriter, r *http.Request, userID int64) error`（计划 4 提供）：创建会话、按 `IsHTTPS` 设置 Cookie 并写审计 `login.success`（`users` 表没有最后登录时间列，以会话的 `created_at` 与审计记录为准）。密码登录与初始化也走这一函数，成功登录的审计动作统一为 `login.success`。
- 迁移文件：`hub/store/migrations/000N_v0N.sql`，版本号必须连续。分配：2 = `0002_v02.sql`（第 2 期计划 1），3 = `0003_v03.sql`（第 2 期计划 2、3 共用，语句互不依赖），4 = `0004_v04.sql`（第 2 期计划 4、5 共用），5 = 第 4 期手机端，6 起按第 5 期计划执行顺序分配。共用同一文件的计划各自追加到末尾。
- 凭据不匹配的 400 保留专用错误码：`invalid_password`（当前密码错误）、`invalid_totp`（验证码错误）。
- 参数校验失败统一返回 400 `bad_request`（不使用 `invalid_request`）。
- 不需要登录的公开路由用 `func (s *Server) HandlePublic(pattern string, h http.HandlerFunc)` 注册（计划 4 提供）；`Handle` 传入非法角色会 panic。公开路由的 OpenAPI 操作写 `security: []` 且不带 `x-min-role`。
- `must_change_password` 为真时，除 `GET /me`、`POST /me/password`、登出外的接口返回 403 `password_change_required`。
- 修改密码、TOTP、API 令牌管理只接受 Cookie 会话，用 API 令牌访问返回 403 `session_required`。
- CSRF 规则同样适用于没有请求体的变更请求：Cookie 会话下的 DELETE 和空 POST 也必须带 `Content-Type: application/json`。
- 未初始化时，除 `/api/v1/setup` 外的全部 `/api/v1` 路由返回 409 `setup_required`。
- 探测历史：跨度不超过 6 小时用原始结果，更长用小时聚合。
- 订阅 `device:<id>` 时立即发一次加速指令，之后每 60 秒一次。
- 没有网页构建产物时，`hub/webui` 与 `hub/cmd/ovp-hub` 需要 `-tags nowebui` 才能编译；开发脚本和 CI 的后端任务默认带该标签。
- 通过命令行重置密码时服务不在运行，只写审计日志，不发通知。

`ovp-hub serve` 的装配顺序：`config` → `secret.Open` → `store.Open` → `stream.NewBus` → `ingest.New` → `api.New` → `notify.NewDispatcher` → `alert.NewEngine`（并 `RegisterRoutes`）→ `update`（并注册路由）→ `maintenance` → 启动 HTTP 服务。

## 20. 实施计划拆分

第 1 期拆成 8 份计划，按依赖顺序执行（同一行内可并行）：

| 序号 | 计划 | 依赖 |
|---|---|---|
| 1 | 基础：仓库、模块、元信息、协议、校验、CI 骨架 | 无 |
| 2 | 采集端 | 1 |
| 3 | 服务端存储与接入 | 1 |
| 4 | 服务端认证、接口与实时通道 | 3 |
| 5 | 告警与通知 | 3、4 |
| 6 | 网页面板 | 4（接口描述）、5 |
| 7 | 检查更新、安装与发布 | 2、4 |
| 8 | 官网与开源配套 | 1（可与 2–7 并行） |

`proto/openapi.yaml` 由计划 4 建立（含公共部分和它实现的路由）；计划 5、7 各自追加自己实现的路由。计划 3 建立全部数据表的迁移（8.3 的完整结构），后续计划只追加访问方法，不改表结构。
