# 第 2 期详细规格：深度监控

- 日期：2026-12-10
- 上位文档：[总体设计](2026-12-10-omniviewplus-design.md)、[路线图](../../ROADMAP.md)
- 前置：[第 1 期规格](2026-12-10-phase-1-core-spec.md) 全部完成。本文沿用其全局约束、命名和第 19 节的接口，只描述增量。
- **注意**：本文在第 1 期代码写出之前编写。开工前须对照第 1 期的实际代码复核本文引用的接口，有出入时先修订本文。

## 1. 范围与版本

| 版本 | 内容 |
|---|---|
| v0.2 硬件与容器 | 温度/风扇、GPU、SMART、存储池、容器、系统服务采集器；容器页面与实时日志 |
| v0.3 探测与流量 | ICMP、DNS、TLS、域名、容器、心跳、HTTP JSON 条件、多步骤；服务端执行探测；维护窗口；流量账本；告警升级；5 个新渠道 |
| v0.4 展示与集成 | 需要关注、自定义看板、公开状态页、OIDC、Prometheus 导出、S3 备份 |

> 修订（2026-12-12）：实施中做出的决定见文末[附录 A](#附录-a实施中的决定d1d50)，正文中受影响的段落已按决定改写并注明编号。另外两点：
>
> - 三个小版本不单独发布。第 1 期从未公开发布，第 1、2 期一起作为首次公开发布 **v0.4.0**（D49）。正文中「v0.2」「v0.3」「v0.4」仍指各项功能所属的小版本。
> - [路线图](../../ROADMAP.md)第 2 期中的「容器异常」告警（v0.2）和「告警合并摘要」（v0.3）不在本规格内，推迟到第 5 期，按反馈排序（D50）。现有的替代：`container` 探测可对单个容器的停止或 `unhealthy` 告警；通知渠道仍有第 1 期的每分钟 20 条合并。

## 1.1 第 1 期遗留、计划在第 2 期处理

以下事项由维护者于 2026-12-11 决定，第 1 期不做，列入第 2 期（最后一项不绑定期次）：

- **采集端校验推送的升级签名**：服务端在 `Upgrade` 消息中转发已签名的 `SHA256SUMS` 与 `.sig`，采集端用编译进程序的公钥校验。第 1 期只校验服务端公布的 sha256。**已由计划 7 完成（D31–D33、D46）**：`SHA256SUMS` 经 GoReleaser `checksum.extra_files` 也列出未压缩的采集端；服务端从 GitHub 下载时、按版本号补取时或由管理员离线放入 `<data_dir>/agents/<version>/` 取得清单；采集端只在内置正式公钥时声明能力 `upgrade.signed` 并要求有效签名；服务端拿不到清单时对这类设备返回 `409 signature_unavailable`，存的清单与文件不符时返回 `502 signature_mismatch`；发布构建可复现（`meta.Date` 取提交日期）。
- **特权更新助手**：使 `/opt/ovp-agent` 可归 root 所有而自升级仍可用（第 1 期规格 7.7）。第 1 期中，以 root 运行的命令在可执行文件不归 root 所有时拒绝执行，除非带 `--force`。**已由计划 7 完成（D34–D36、D47）**：只改 systemd：`/opt/ovp-agent` 归 root，`ovp-agent-upgrade.path` 触发以 root 运行的 `ovp-agent-upgrade.service`（`ovp-agent upgrade-helper`，自己验签，单元先用 `sh` 与 `stat` 核对程序归 root）；重跑 `install.sh` 时转换已有安装。OpenRC 与 Windows 不变。
- **指标接口的 300 序列上限**：为更大规模的设备群取消上限或加分页，供总览看板使用。**已由计划 7 完成（D37、D45）**：`GET /api/v1/metrics` 按 `(device_id, metric, label)` 键集分页，每页最多 300 条，响应带 `next_cursor`；性能看板与看板图表组件跟随游标，最多 3000 条并提示。单设备接口保持 300 上限。
- **告警标题本地化**：面板根据告警的类型、规则和数值生成告警文字；服务端按安装时选择的语言预置默认规则名。**已由计划 7 完成（D38–D40）**：告警新增 `facts`（追加在未发布的 `0004_v04.sql` 末尾），面板按读者语言生成说明；通知渠道与「需要关注」保留服务端文字；`install.locale` 取首个管理员的语言，只改名未修改过的默认规则。
- **不绑定期次，以后再做**：`deploy/install-hub.sh` 校验 `SHA256SUMS.sig`，做法是安装前让解压出的 `ovp-hub` 自行校验。**已由计划 7 完成，但没有按原文的做法（D42 (b)、D43、D44）**：让解压出的 `ovp-hub` 自己验签没有安全意义：被篡改的压缩包里的 `ovp-hub` 同样可以谎报「签名有效」，它只能发现传输损坏，而这已由 sha256 发现。因此改由脚本自己验签：脚本内嵌发布公钥（测试保证与 `internal/ghrelease/pubkey.go` 一致），先用内置的已知签名自检本机 `openssl`，再用 `openssl pkeyutl -verify -rawin`（OpenSSL 3.0 起）验证。版本号只向 `api.github.com` 查询（新增 `--version` 固定版本），清单中必须恰好有该版本的压缩包，以防镜像重放较旧的已签名发布（D43）。带 `--github-mirror` 时验签为强制，没有跳过的参数（D44）；不带镜像时缺少可用的 OpenSSL 3 只给出警告。

## 2. 依赖白名单增量

| 依赖 | 用途 | 进入的二进制 |
|---|---|---|
| `golang.org/x/net`（`icmp`、`ipv4`、`ipv6`） | ICMP 探测 | 采集端、服务端 |
| `github.com/coreos/go-oidc/v3`、`golang.org/x/oauth2` | OIDC | 服务端 |
| `github.com/minio/minio-go/v7` | S3 备份 | 服务端 |
| `grid-layout-plus`（前端） | 看板拖拽网格 | 网页 |

容器采集不引入 Docker SDK：直接用 `net/http` 通过 Unix 套接字调用 Docker Engine API（Podman 兼容同一接口）。SMART 调用外部 `smartctl --json`，GPU 调用 `nvidia-smi` 或读取 sysfs，均不引入库。

## 3. 协议增量

协议号仍为 1，全部为向后兼容的新增字段和消息。

```proto
message Hello {
  // …第 1 期字段 1–10
  repeated string capabilities = 11;   // 采集端支持的能力，见 3.1
}

message ProbeResult {
  // …第 1 期字段 1–5
  double value = 6;                    // 可选数值：tls/domain 为剩余天数，icmp 为丢包率 %
  bool has_value = 7;
}

message HttpStep {
  string method = 1;                   // GET | POST | PUT | DELETE | HEAD；默认只允许 GET、HEAD（D7、D12）
  string url = 2;                      // 可含 {{name}} 变量，但不能在协议和主机部分（D13）
  map<string,string> headers = 3;
  string body = 4;                     // 需开启 probe_write（D7）
  uint32 expect_status = 5;
  string expect = 6;                   // 响应体关键字
  string json_path = 7;                // 见 5.2
  string json_expect = 8;
  map<string,string> extract = 9;      // 变量名 → json_path，供后续步骤引用；需开启 probe_write（D11）
}

message ProbeSpec {
  // …第 1 期字段 1–7
  string json_path = 8;                // http：对响应 JSON 取值
  string json_expect = 9;              // http：期望条件，见 5.2
  repeated HttpStep steps = 10;        // kind=multistep
  uint32 min_days = 11;                // tls：剩余天数低于此值视为失败
  uint32 count = 12;                   // icmp：每次发包数，默认 4
  string dns_type = 13;                // dns：A | AAAA | CNAME | MX | TXT | NS
  string dns_server = 14;              // dns：可空，使用系统解析器
}

message Snapshot {                     // 非数值状态快照
  string kind = 1;                     // containers | smart | pools | services
  bytes json = 2;                      // 上限 256KiB
}

message LogChunk {
  uint64 stream_id = 1;
  bytes data = 2;                      // 上限 64KiB
  bool eof = 3;
  string error = 4;
}

message AgentMessage {
  oneof body {
    // …1–5
    Snapshot snapshot = 6;
    LogChunk log_chunk = 7;
  }
}

message LogRequest {
  uint64 stream_id = 1;
  string source = 2;                   // container
  string name = 3;                     // 容器名
  uint32 tail = 4;                     // 起始行数，最大 1000
  bool follow = 5;
}
message LogCancel { uint64 stream_id = 1; }

message HubMessage {
  oneof body {
    // …1–5
    LogRequest log_request = 6;
    LogCancel log_cancel = 7;
  }
}
```

### 3.1 能力字符串

`probe.icmp`、`probe.dns`、`probe.tls`、`probe.container`、`probe.multistep`、`probe.http_json`、`snapshot.containers`、`snapshot.smart`、`snapshot.pools`、`snapshot.services`、`logs.container`。服务端只向声明了对应能力的采集端下发相应探测或日志请求；界面对不具备能力的设备显示「需要升级采集端」。第 1 期采集端的能力列表为空。

### 3.2 校验与限流增量

`Snapshot` 每种 `kind` 每分钟最多 6 帧；`LogChunk` 每个流每秒最多 20 帧；同一采集端同时最多 4 个日志流；单个日志流最长 30 分钟，到时服务端发 `LogCancel`。

## 4. 采集器增量（v0.2）

| 采集器 | 指标（标签） | 数据源 | 平台 |
|---|---|---|---|
| `sensors` | `temp.celsius`（传感器名）、`fan.rpm`（风扇名） | Linux `/sys/class/hwmon`、`/sys/class/thermal`；Windows WMI `MSAcpi_ThermalZoneTemperature` | Linux、Windows |
| `gpu` | `gpu.usage`、`gpu.mem_used`、`gpu.mem_total`、`gpu.temp`、`gpu.power`（标签为 `索引:型号简称`） | `nvidia-smi --query-gpu=… --format=csv,noheader,nounits`；AMD 读 `/sys/class/drm/card*/device/gpu_busy_percent` 等；Intel 读 `intel_gpu_top -J`（存在时） | Linux、Windows（仅 Nvidia） |
| `smart` | `smart.health`（1 正常、0 异常）、`smart.temp`、`smart.power_on_hours`、`smart.reallocated`、`smart.pending`、`smart.wear_pct`、`smart.media_errors`（标签为设备名） | `smartctl --scan --json` + `smartctl -a --json <dev>` | Linux、Windows、macOS |
| `pools` | `pool.health`（0 正常、1 降级、2 故障）、`pool.used`、`pool.total`（标签为 `类型:名称`） | `zpool list -Hp` / `zpool status`、`btrfs filesystem usage -b`、`/proc/mdstat` | Linux |
| `containers` | `container.state`（1 运行、0 其他）、`container.cpu`、`container.mem`、`container.mem_limit`、`container.rx_bps`、`container.tx_bps`、`container.restarts`（标签为容器名） | Docker Engine API：`/containers/json?all=1`、`/containers/{id}/stats?stream=false&one-shot=true`、`/containers/{id}/json` | Linux |
| `services` | `svc.failed`（失败单元数）、`pkg.updates`（可更新包数） | `systemctl list-units --state=failed --output=json`；`apt list --upgradable`、`dnf check-update`、`apk version -l '<'`、`opkg list-upgradable`（存在哪个用哪个） | Linux |

规则：

- 采集间隔：`sensors`、`gpu`、`containers` 跟随上报间隔，但 `containers` 最小 10 秒（即使处于 1 秒加速期）；`smart` 每 30 分钟；`pools` 每 5 分钟；`services` 每 5 分钟，其中 `pkg.updates` 每 6 小时。
- 外部命令统一经 `agent/execx`：固定参数（不经 shell）、超时 20 秒、输出上限 4MiB、命令不存在时该采集器声明全部指标为不支持并不再重试（直到重启）。
- 快照：`containers`（列表：名称、镜像、状态、健康、创建时间、端口、重启次数）、`smart`（每盘：型号、容量、接口、关键属性表）、`pools`（每池：成员及状态）、`services`（失败单元名列表）。内容变化时发送，且至少每 10 分钟一次。
- 容器数超过 200 时只上报前 200 个（按名称排序）并在快照中标注被截断。
- 新增配置：`OVP_DOCKER_HOST`（默认 `unix:///var/run/docker.sock`）、`OVP_SMARTCTL`（默认在 `PATH` 中查找）、`OVP_CONTAINER_LOGS`（默认 `true`；`false` 时不声明 `logs.container` 能力）。
- 低资源构建标签 `ovp_lite` 排除 `gpu`、`smart`、`pools`、`containers`、`services`。
- 权限：读取 SMART 需要 root 或 `CAP_SYS_RAWIO`（NVMe 另需 `CAP_SYS_ADMIN`）。~~`ovp-agent install` 在 systemd 下为专用用户自动追加 `AmbientCapabilities=CAP_SYS_RAWIO` 和 `SupplementaryGroups=docker disk`。~~ 修订（D1、D5）：改为安装时选择、默认关闭。`ovp-agent install` 与 `install.sh` 的 `--enable-docker` 追加 `SupplementaryGroups=docker`（组存在时）；`--enable-smart` 追加 `SupplementaryGroups=disk` 以及同时写入 `AmbientCapabilities` 和 `CapabilityBoundingSet` 的 `CAP_SYS_RAWIO`、`CAP_SYS_ADMIN`。选择保存在配置文件中，用 `--disable-docker`、`--disable-smart` 收回。两项都使服务用户等同 root，文档须明说。未开启时 `containers`、`smart` 的指标为「不支持」。只改 systemd 单元；推送的升级只替换程序，第 1 期的设备须重跑安装脚本才能获得新单元。NVMe 盘通过命名空间块设备（`/dev/nvmeXnY`，属 `disk` 组）查询，而不是 `smartctl --scan` 给出的控制器节点（2026-12-12 最终修复）。

### 4.1 容器日志

`LogRequest` → 采集端调用 `/containers/{id}/logs?stdout=1&stderr=1&tail=N&follow=…`，解复用 Docker 的 8 字节帧头后按 `LogChunk` 转发；不落盘、不缓存。服务端接口见 9.1。

## 5. 探测增量（v0.3）

### 5.1 类型

探测执行代码从 `agent/probe` 迁到 `internal/probe`（采集端和服务端共用），`agent/probe` 只保留调度。

| 类型 | `target` | 通过条件 | `value` |
|---|---|---|---|
| `icmp` | 主机名或 IP | 丢包率 < 100% | 丢包率 %；`latency_ms` 为平均往返 |
| `dns` | 域名 | 解析成功；`expect` 非空时结果须包含它 | — |
| `tls` | `host:port` | 握手成功、证书链有效、剩余天数 ≥ `min_days` | 剩余天数 |
| `container` | 容器名 | 状态为 running 且健康检查不是 unhealthy | — |
| `multistep` | 空 | 所有步骤通过 | — |
| `domain` | 域名 | 注册剩余天数 ≥ `min_days`；**仅服务端执行**，经 RDAP（`https://rdap.org/domain/<name>`）查询，每 12 小时一次 | 剩余天数 |
| `push` | 空 | 在 `interval_sec + grace_sec` 内收到过心跳；**仅服务端判定** | — |

- ICMP：Linux 优先用非特权 ICMP 套接字（`udp4`/`udp6` 网络），失败则尝试原始套接字，都不可用时该设备不声明 `probe.icmp`。Windows 调用 `IcmpSendEcho`。修订（D9）：服务单元从不授予 `CAP_NET_RAW`，非特权套接字取决于 `net.ipv4.ping_group_range`；原始套接字只对单元之外以 root 运行的采集端有意义。
- 白名单规则与第 1 期相同，适用于 `icmp`、`dns`（仅当指定 `dns_server` 时检查服务器地址）、`tls`、`multistep` 的每一步。
- `multistep`：最多 8 步，总超时为 `timeout_sec`；`extract` 提取的变量可在后续步骤的 `url`、`headers`、`body` 中以 `{{name}}` 引用。修订（D7、D11、D13）：默认只发 `GET`、`HEAD` 且不带请求体，也不允许 `extract` 和变量；执行它的一方开启 `probe_write` 后才允许写方法、请求体和变量。被拒绝的步骤以明确的错误结果失败且不发送。变量在任何情况下都不能出现在 URL 的协议和主机部分，所以规格原先设想的 `{{base}}/health` 写法不可用。失败详情只有状态码、大小和未满足的条件，不含响应内容。
- 探测定义中的密钥（D10）：带凭据的 URL 仍被拒绝；`multistep` 的请求头值和请求体对 viewer 与 `read` 范围的令牌显示为 `********`。

### 5.2 JSON 条件

`json_path` 是点路径子集：`a.b[0].c`。`json_expect` 语法：`== 值`、`!= 值`、`> 数`、`>= 数`、`< 数`、`<= 数`、`contains 文本`、`exists`。值按 JSON 字面量解析，解析失败则按字符串比较。修订（D14）：条件不成立时，详情只说明取到的值的类型（字符串、数字、`null`、数组、对象、布尔值或不存在），不含值本身。

### 5.3 服务端执行

`probes.runner` 为 `hub` 时由服务端的 `hub/prober` 调度执行，`device_id` 为空。服务端执行的探测不受采集端白名单约束，但受服务端配置 `OVP_HUB_PROBE_ALLOW` 约束（默认 `any`）。修订（D8、D12、D15）：服务端的 `any` 不包括云元数据网段 `169.254.0.0/16` 与 `fd00:ec2::/64`，它们只能通过显式的 IP 或 CIDR 条目放行；显式列出的主机名也逐个地址检查，所以 `any,metadata.google.internal` 不会放行元数据地址。服务端执行的 `multistep` 遵守与采集端相同的写入规则，由服务端配置 `probe_write`（`OVP_HUB_PROBE_WRITE`，默认 `false`）控制。

### 5.4 心跳

创建 `push` 探测时生成令牌 `ovp_hb_<43 字符>`。`GET|POST /api/v1/push/<token>`（公开，按令牌限流每分钟 60 次）记录一次心跳；可带 `?status=down&msg=…` 主动报告失败。

## 6. 数据库增量

迁移 2（v0.2）、3（v0.3）、4（v0.4）。SQLite 不能修改 CHECK 约束，涉及约束变更的表按「新建 → 拷贝 → 删除 → 改名」重建。

```sql
-- 迁移 2
-- device_inventory：重建，kind 的 CHECK 放宽为
--   kind IN ('hardware','netinfo','containers','smart','pools','services')
ALTER TABLE devices ADD COLUMN capabilities TEXT NOT NULL DEFAULT '[]';

-- 迁移 3
-- probes：重建
--   device_id 可为 NULL（服务端执行）
--   kind 的 CHECK 放宽为 ('http','tcp','process','icmp','dns','tls','container','multistep','domain','push')
--   新增列：
--     runner TEXT NOT NULL DEFAULT 'agent' CHECK (runner IN ('agent','hub'))
--     params TEXT NOT NULL DEFAULT '{}'     -- json_path、json_expect、steps、min_days、count、dns_type、dns_server、grace_sec
--     push_token_hash TEXT                  -- 仅 push
--     last_value REAL
ALTER TABLE probe_results_raw ADD COLUMN value REAL;
ALTER TABLE probe_results_1h ADD COLUMN avg_value REAL;

-- silences：重建，scope_type 的 CHECK 增加 'probe'，并新增周期字段
--   recur TEXT NOT NULL DEFAULT '' CHECK (recur IN ('','daily','weekly'))
--   weekdays INTEGER NOT NULL DEFAULT 0     -- 位掩码，bit0=周一
--   start_minute INTEGER NOT NULL DEFAULT 0 -- 当天第几分钟
--   duration_min INTEGER NOT NULL DEFAULT 0
--   tz TEXT NOT NULL DEFAULT 'UTC'
-- recur 非空时 starts_at/ends_at 表示该周期规则的生效起止日期

ALTER TABLE alert_rules ADD COLUMN escalate_after_sec INTEGER NOT NULL DEFAULT 0;
ALTER TABLE alert_rules ADD COLUMN escalate_channel_ids TEXT NOT NULL DEFAULT '[]';
-- alerts：重建，device_id 改为可空（服务端执行的探测没有所属设备），并新增
--   escalated_at INTEGER

CREATE TABLE traffic_plans (
  device_id INTEGER PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
  iface TEXT NOT NULL DEFAULT '',            -- 空为合计
  cycle_kind TEXT NOT NULL CHECK (cycle_kind IN ('monthly','days','manual')),
  cycle_day INTEGER NOT NULL DEFAULT 1,      -- monthly：1–31，超过当月天数取月末
  cycle_days INTEGER NOT NULL DEFAULT 30,    -- days
  anchor_at INTEGER NOT NULL,                -- days/manual 的起点
  tz TEXT NOT NULL DEFAULT 'UTC',
  quota_bytes INTEGER NOT NULL DEFAULT 0,    -- 0 表示不设配额
  direction TEXT NOT NULL DEFAULT 'both' CHECK (direction IN ('both','rx','tx','max')),
  expires_at INTEGER,                        -- 服务到期日，可空
  price TEXT NOT NULL DEFAULT '',            -- 自由文本备注，如 "$5/月"
  updated_at INTEGER NOT NULL
);

CREATE TABLE traffic_usage (
  device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  cycle_start INTEGER NOT NULL,
  rx INTEGER NOT NULL DEFAULT 0, tx INTEGER NOT NULL DEFAULT 0,
  adj_rx INTEGER NOT NULL DEFAULT 0, adj_tx INTEGER NOT NULL DEFAULT 0,   -- 手动校准量
  last_rx_total REAL, last_tx_total REAL,                                  -- 上次看到的累计计数
  PRIMARY KEY (device_id, cycle_start)
);

-- 迁移 4
CREATE TABLE dashboards (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  owner_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  shared INTEGER NOT NULL DEFAULT 0,         -- 1：所有用户可见（只有所有者和管理员可改）
  layout TEXT NOT NULL,                      -- JSON，见 8.2
  created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
);

CREATE TABLE status_pages (
  id INTEGER PRIMARY KEY,
  slug TEXT NOT NULL UNIQUE,                 -- ^[a-z0-9-]{1,40}$
  title TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  domain TEXT NOT NULL DEFAULT '',           -- 绑定的独立域名，可空
  published INTEGER NOT NULL DEFAULT 0,
  items TEXT NOT NULL DEFAULT '[]',          -- JSON，见 8.3
  theme TEXT NOT NULL DEFAULT 'auto',
  created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
);
CREATE UNIQUE INDEX status_pages_domain ON status_pages(domain) WHERE domain <> '';

CREATE TABLE status_incidents (
  id INTEGER PRIMARY KEY,
  page_id INTEGER NOT NULL REFERENCES status_pages(id) ON DELETE CASCADE,
  title TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('investigating','identified','monitoring','resolved')),
  body TEXT NOT NULL,                        -- 纯文本
  created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
);

ALTER TABLE users ADD COLUMN oidc_subject TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX users_oidc ON users(oidc_subject) WHERE oidc_subject <> '';
```

## 7. 流量账本与告警增量（v0.3）

### 7.1 流量账本（`hub/traffic`）

- 每次收到设备的 `net.rx_total` / `net.tx_total`（按 `traffic_plans.iface`）时，与 `last_*_total` 求差并累加到当前周期的 `traffic_usage`；新值小于旧值（计数器重置）时以新值本身作为增量。
- 周期切换时新建一行，`last_*_total` 继承。`manual` 周期只在用户点击「重置」时切换。
- 用量 = `rx + adj_rx`、`tx + adj_tx`，按 `direction` 合并（`max` 取两者较大）。
- 校准：用户输入「本周期实际已用」，服务端据此写 `adj_*`。
- 每分钟为设了配额或到期日的设备写入派生指标（进入普通序列，可画图、可告警）：`traffic.used`（字节）、`traffic.quota_pct`（%）、`traffic.days_left`（距到期天数）。
- 新增默认全局规则：`traffic.quota_pct` > 80（warning）、> 95（critical）；`traffic.days_left` < 7（warning）。
- 接口：`GET/PUT/DELETE /api/v1/devices/{id}/traffic`、`POST /api/v1/devices/{id}/traffic/calibrate`、`POST /api/v1/devices/{id}/traffic/reset`、`GET /api/v1/devices/{id}/traffic/history`（各周期用量）。

### 7.2 其他派生告警

- 探测的 `value`：`tls`、`domain` 的剩余天数低于 `min_days` 即探测失败，沿用探测告警路径，告警详情中带剩余天数。
- 新增默认全局规则：`smart.health` < 1（critical，持续 0 秒）、`pool.health` > 0（critical）、`svc.failed` > 0（warning，持续 300 秒）、`temp.celsius` > 85（warning，持续 300 秒，恢复 < 80）。

### 7.2.1 慢指标的无数据判定

第 1 期规定「最新值超过 3 倍上报间隔未更新视为无数据」。第 2 期的慢指标采集间隔远大于上报间隔，按此规则永远处于无数据状态。因此 `proto/metrics` 新增：

```go
// ExpectedInterval 返回该指标的预期更新间隔；0 表示跟随上报间隔
func ExpectedInterval(name string) time.Duration
```

| 指标前缀 | 预期间隔 |
|---|---|
| `smart.` | 30 分钟 |
| `pool.`、`svc.` | 5 分钟 |
| `pkg.` | 6 小时 |
| `traffic.` | 1 分钟 |
| `container.` | `max(上报间隔, 10 秒)` |
| 其他 | 上报间隔 |

告警引擎的无数据窗口改为 `3 × max(上报间隔, ExpectedInterval(metric))`。该函数由计划 1 建立，引擎改动由计划 3 完成。

### 7.3 升级

规则的 `escalate_after_sec` > 0 时，告警持续触发超过该时长且未被确认，则向 `escalate_channel_ids` 发送一次 `Event="escalated"` 的消息并记录 `escalated_at`。修订（D18）：`PUT /api/v1/rules/{id}` 省略升级字段时保留已存的值；`POST` 省略时为 0 和 `[]`。

### 7.4 维护窗口

周期性静默按 `tz` 计算当天窗口：`recur=daily` 每天，`recur=weekly` 仅 `weekdays` 指定的日子；窗口为 `[start_minute, start_minute + duration_min)`，可跨午夜。`scope_type=probe` 时 `scope_value` 为探测 ID。

### 7.5 新渠道

| 类型 | 字段 |
|---|---|
| `discord` | `webhook` |
| `slack` | `webhook` |
| `gotify` | `server`、`token`、`priority`（默认按级别映射） |
| `serverchan` | `sendkey` |
| `pushplus` | `token`、`topic`（可空） |

请求格式对照各自官方文档编写并注明文档地址。

修订（D16、D17）：Discord、Slack 的 webhook 沿用第 1 期的做法，只对地址的最后一段路径打码，并拒绝以 `/` 结尾的地址；`sendkey` 按密钥字段处理（不区分大小写）。Discord embed 的标题与描述、Server酱的标题与 `desp` 会渲染 Markdown，告警文字中的 Markdown 特殊字符加反斜杠转义（在 D2 的控制字符清理之后）。

## 8. 展示增量（v0.4）

### 8.1 需要关注（`hub/attention`）

`GET /api/v1/attention` 返回按严重程度排序的条目列表 `{kind, severity, device_id, title, detail, value, link}`。条目来源：

| kind | 条件 |
|---|---|
| `disk_forecast` | 对每个挂载点最近 7 天的 `disk.usage`（小时层）做最小二乘线性拟合，预计 14 天内到 100%；样本不足 48 个点不计算 |
| `cert_expiring` / `domain_expiring` | `tls`/`domain` 探测的剩余天数 < 30 |
| `smart_warning` | `smart.health` = 0，或 `smart.reallocated`、`smart.pending`、`smart.media_errors` > 0，或 `smart.wear_pct` > 80 |
| `pool_degraded` | `pool.health` > 0 |
| `agent_offline` | 设备离线超过 5 分钟 |
| `agent_outdated` | 采集端版本低于服务端版本 |
| `traffic_high` | `traffic.quota_pct` > 80 |
| `pkg_updates` | `pkg.updates` > 0（severity=info） |
| `firing_alert` | 未确认的进行中告警 |

结果缓存 60 秒。总览页顶部显示条目计数并链接到 `/attention` 页面。

### 8.2 自定义看板

`layout` JSON：

```json
{"cols": 12, "widgets": [
  {"id": "w1", "x": 0, "y": 0, "w": 6, "h": 4, "type": "chart",
   "title": "CPU", "options": {"devices": [1, 2], "metric": "cpu.usage", "label": "", "range": "24h", "stat": "avg"}},
  {"id": "w2", "x": 6, "y": 0, "w": 3, "h": 2, "type": "stat",
   "title": "", "options": {"device": 1, "metric": "mem.usage", "label": ""}},
  {"id": "w3", "x": 6, "y": 2, "w": 6, "h": 4, "type": "status_list",
   "title": "", "options": {"group": "", "show": "devices"}},
  {"id": "w4", "x": 0, "y": 4, "w": 6, "h": 4, "type": "alert_list",
   "title": "", "options": {"state": "firing", "limit": 10}}
]}
```

组件类型：`chart`（多设备同一指标曲线）、`stat`（单值 + 迷你曲线）、`status_list`（设备或探测状态列表）、`alert_list`、`text`（纯文本备注）。服务端校验结构：组件数 ≤ 40，`x + w ≤ cols`。接口：`GET/POST /api/v1/dashboards`、`GET/PUT/DELETE /api/v1/dashboards/{id}`。viewer 可创建自己的看板。

### 8.3 公开状态页

- `items`：`[{"type": "device"|"probe"|"heading", "id": 12, "name": "对外显示名"}]`。
- 公开接口（无需登录，只对 `published=1` 的页面有效，否则 404）：
  - `GET /api/v1/public/status/{slug}`：`{title, description, theme, overall, items: [{name, type, status, uptime_24h, uptime_7d, uptime_30d, history: [每日可用率 × 30]}], incidents: [...]}`。
  - `GET /api/v1/public/status/{slug}/badge/{index}.svg`：状态徽章。
  - `GET /status/{slug}`：网页（单页应用的公开路由）。
- **信息最小化**：公开响应只包含对外显示名、状态（`up`/`down`/`degraded`/`unknown`）、可用率和事件公告；不包含设备 ID、主机名、IP、探测目标、指标值。接口实现从专门的公开视图结构体序列化，不复用内部结构体。
- 设备的可用率按在线时间计算（由离线告警记录推导）；探测的可用率取 `probe_results_1h`。
- 独立域名：请求的 `Host` 命中某页面的 `domain` 时，根路径直接显示该状态页，且该域名下除公开接口和静态资源外的所有路径返回 404（不暴露登录页和内部接口）。
- 管理接口：`GET/POST /api/v1/status-pages`、`PUT/DELETE /api/v1/status-pages/{id}`、`GET/POST /api/v1/status-pages/{id}/incidents`、`PUT/DELETE /api/v1/status-incidents/{id}`（operator）。
- 公开接口限流：每 IP 每分钟 60 次；响应缓存 30 秒。修订（D20）：按客户端地址计数，IPv6 按 /64 合并；计数表最多 10,000 个键，表满时未计数的客户端直接放行（文档说明这一代价）；在反向代理或 CDN 之后必须设置 `OVP_TRUSTED_PROXIES`，否则所有访客共用一份额度。
- 修订（D19）：删除设备或探测时，在同一事务中把它从所有状态页的 `items` 中去掉；删除设备时同时删除作用于它的告警规则，所以之后复用同一 id 的设备不会以旧名称公开。看板只对登录用户可见，保留已删除设备的 id，文档说明这一点。

### 8.4 OIDC

- 配置存 `settings` 表（管理员在界面配置）：`oidc.enabled`、`oidc.issuer`、`oidc.client_id`、`oidc.client_secret`（加密）、`oidc.scopes`（默认 `openid profile email`）、`oidc.button_label`、`oidc.auto_create`（默认 `false`）、`oidc.default_role`（默认 `viewer`）、`oidc.role_claim`（可空）、`oidc.role_map`（JSON：声明值 → 角色）、`oidc.disable_password_login`（默认 `false`）。
- 流程：`GET /api/v1/auth/oidc/start` → 授权码 + PKCE + `state`/`nonce`（存短期签名 Cookie）→ `GET /api/v1/auth/oidc/callback` → 校验 ID Token → 按 `sub` 找用户；找不到且 `auto_create` 为真则创建，否则拒绝 → 建立会话。修订（D21、D22、D25）：`users.oidc_subject` 存 `<issuer> <sub>`，不是单独的 `sub`；更换签发者后已有的绑定全部失效，需要重新绑定。签发者必须使用 `https`，只有回环地址可以用 `http`。经 OIDC 登录不再要求本地两步验证，多因素认证由身份提供方负责。
- 回调地址为 `<public_url>/api/v1/auth/oidc/callback`，因此启用 OIDC 要求已配置 `public_url`。
- `disable_password_login` 为真时，本地密码登录只对管理员保留（防止锁死）。
- `GET /api/v1/auth/providers`（公开）返回登录页需要的信息：`{password: true, password_admin_only: false, oidc: {enabled, label}}`。
- 已有本地用户绑定 OIDC 身份：`GET /api/v1/me/oidc`（是否已绑定）、`POST /api/v1/me/oidc/link`（发起一次绑定流程，回调后把 `sub` 写入当前用户）、`DELETE /api/v1/me/oidc`（解绑；没有本地密码的自动创建用户不能解绑）。修订（D24）：发起绑定需要登录的浏览器会话、当前密码，启用了两步验证时还需要验证码；回调必须回到持有同一用户会话的浏览器。
- 角色映射在创建用户时应用，之后每次登录按声明重新同步；最后一个管理员不会被降级。修订（D23）：设置了 `role_claim` 时每次登录都重新同步，没有匹配的映射值时回落到 `default_role`；`default_role` 不能是 `admin`（管理员只能经 `role_map` 授予），新增取值 `none`，拒绝没有匹配映射值的用户。
- 回调失败时 302 跳转到 `/login?oidc_error=<代码>`；OIDC 未启用时相关端点返回 404。修订（D29）：浏览器整页打开 `start` 或 `callback` 时，原本的 `429 rate_limited` 与 `404 oidc_disabled` 也改为 302 跳转到 `/login?oidc_error=rate_limited` 或 `oidc_disabled`；其他请求仍返回 404。
- `state`/`nonce`/PKCE 校验值存放在用 `secret.Box` 加密的短期 Cookie 中。

### 8.5 Prometheus 导出

- 服务端 `GET /metrics`：需要 `read` 范围的 API 令牌。输出每个序列的最新值：`ovp_<指标名下划线化>{device="名称",device_id="12",label="…"} 值 时间戳毫秒`，另有 `ovp_device_up`、`ovp_probe_up`、`ovp_probe_latency_ms`、`ovp_alerts_firing`。
- 采集端：设置 `OVP_METRICS_LISTEN`（如 `127.0.0.1:9101`）后提供本机 `/metrics`，输出最近一次采集的样本；默认不监听。修订（D26）：为了不超出采集端的体积上限，用一个最小的 HTTP/1.1 应答器实现，不用 `net/http` 的 `http.Server`。

### 8.6 S3 备份

配置 `backup.s3.endpoint`、`region`、`bucket`、`prefix`、`access_key`、`secret_key`（对应 `OVP_BACKUP_S3_*`）、`backup.s3.keep`（默认 30）。本地备份成功后上传同名对象，并按 `keep` 清理旧对象。上传失败只记日志和审计，不影响本地备份。S3 只通过配置文件或环境变量配置，界面不提供编辑；`GET /api/v1/system/s3`（admin）返回只读状态（是否启用、端点、桶、最近一次上传的时间与结果，不含密钥）。`ovp-hub backup <file>` 命令不触发上传。修订（D27）：端点默认必须使用 `https`；回环地址可以用 `http`，其他主机用 `http` 需显式开启 `s3_allow_http`（`OVP_S3_ALLOW_HTTP`），开启期间每次启动记一条警告。

## 9. 接口与实时通道增量

### 9.1 新增路由汇总

| 方法与路径 | 最低角色 | 版本 |
|---|---|---|
| `GET /api/v1/devices/{id}/snapshots/{kind}` | viewer | v0.2 |
| `GET /api/v1/devices/{id}/containers/{name}/logs?tail=&follow=`（SSE：事件 `log`，数据为 `{ts, text}`；结束事件 `eof`） | operator | v0.2 |
| `GET/POST /api/v1/probes`（服务端探测；`runner=hub`） | viewer / operator | v0.3 |
| `GET|POST /api/v1/push/{token}` | 公开 | v0.3 |
| 流量账本路由（7.1） | viewer / operator | v0.3 |
| `GET /api/v1/attention` | viewer | v0.4 |
| 看板路由（8.2） | viewer | v0.4 |
| 状态页管理与公开路由（8.3） | operator / 公开 | v0.4 |
| OIDC 路由（8.4）、`GET/PUT /api/v1/system/oidc` | 公开 / admin | v0.4 |
| `GET /metrics` | API 令牌 | v0.4 |
| `GET /api/v1/metrics` 新增查询参数 `cursor`（上一页的 `next_cursor`，最长 1200 字节），响应新增 `next_cursor`；不再以 400 拒绝超过 300 条序列的查询。格式错误的游标为 `400 bad_request`。`GET /api/v1/devices/{id}/metrics` 忽略 `cursor`，`next_cursor` 恒为 `null`（计划 7，D37、D45） | viewer | v0.4 |
| `POST /api/v1/devices/{id}/upgrade` 新增错误码 `409 signature_unavailable`、`502 signature_mismatch`（计划 7，D33） | operator | v0.4 |
| 告警响应新增字段 `facts`（对象或 `null`，计划 7，D38） | viewer | v0.4 |

路径中的数字 id 一律按规范的十进制形式解析（`api.ParseID`）：`+5`、`007` 等写法在所有路由上返回 `404`（计划 7 Task 13a）。

容器日志可能包含敏感信息，因此要求 operator；每次打开日志流写一条审计日志。修订（D3）：`read` 范围的 API 令牌即使属于 operator 也不能打开日志流（`403`）。

修订（D2）：采集端送来的新文本（快照 JSON 中的字符串、新指标的标签、容器名、`LogChunk.error`）在服务端入库前清除控制字符和双向控制字符，与第 1 期 `hub/display` 的处理相同。

### 9.2 SSE 增量

`device:<id>` 主题新增事件 `snapshot`（`{kind, updated_at}`，不带内容，客户端按需拉取）。

## 10. 网页增量

| 路径 | 页面 | 版本 |
|---|---|---|
| 设备详情新增标签页 | 传感器、GPU、磁盘健康（SMART + 存储池）、容器、服务 | v0.2 |
| `/devices/:id/containers/:name` | 容器详情与实时日志（自动滚动、暂停、关键字过滤、下载当前缓冲） | v0.2 |
| `/probes` | 全部探测（含服务端探测）列表与新建向导 | v0.3 |
| 设备详情新增标签页 | 流量账本（本周期用量环形图、历史周期柱状图、校准、重置） | v0.3 |
| `/settings/silences` | 增加周期性维护窗口 | v0.3 |
| `/attention` | 需要关注 | v0.4 |
| `/dashboards`、`/dashboards/:id` | 看板列表与编辑（编辑模式下可拖拽、缩放、增删组件） | v0.4 |
| `/settings/status-pages` | 状态页管理与事件公告 | v0.4 |
| `/status/:slug` | 公开状态页（无需登录，不加载内部接口） | v0.4 |
| `/settings/system` | 增加 OIDC 设置与 S3 备份状态（只读） | v0.4 |
| `/account` | 增加绑定/解绑 OIDC 身份 | v0.4 |

登录页根据 `/auth/providers` 显示 OIDC 按钮。所有新页面中英双语。

修订（D28、D30）：`/probes` 每行有「详情」对话框，显示最近 6 小时的结果（`GET /api/v1/probes/{id}/history`）和最近一次失败的详情。设备页改用新的探测向导编辑探测，保留第 2 期的参数，第 1 期的探测对话框不再使用。

## 11. 测试要求

- 各采集器用**录制的真实命令输出和 sysfs 目录样本**作为测试夹具（`agent/collector/testdata/`），覆盖 SATA、NVMe、无 SMART 支持、`smartctl` 不存在等情况。
- 容器采集与日志：用 `httptest` 模拟 Docker Engine API（含 8 字节帧头的日志流）。
- 每种新探测有通过、失败、被白名单拒绝的用例；`tls` 用测试内自签证书；`domain` 用模拟 RDAP 响应。
- 流量账本：计数器重置、周期切换（含月末、时区）、校准的表驱动测试。
- 状态页：公开响应的 JSON 中不得出现测试设备的主机名、IP、ID（用断言扫描响应文本）；未发布页面返回 404；独立域名下访问 `/api/v1/me` 返回 404。
- OIDC：用测试内实现的最小 OIDC 提供方（发现文档、JWKS、令牌端点）跑通完整流程；覆盖 `state` 不匹配、`nonce` 不匹配、未授权用户。
- 迁移：从第 1 期结构（含数据）升级到每个新版本后数据完整。

## 12. 验收标准

1. 每个新采集器在不支持的设备上显示「不支持」，不报错、不显示 0。
2. SMART 采集在至少一台 SATA 盘和一台 NVMe 盘的真实机器上验证；GPU 采集在至少一台 Nvidia 机器上验证；未验证的型号在文档中标明。（截至 2026-12-12 尚未在真实硬件上验证，官网文档已标明「尚未验证」；见 `docs/verification/v0.4-carryovers.md` 的完整核对清单。）
3. 打开容器日志后新输出在 2 秒内出现；关闭页面后采集端在 5 秒内停止读取该容器日志。
4. 证书剩余天数低于设定值时触发告警；心跳探测在超时后触发、收到心跳后恢复。
5. 流量账本在采集端重启（计数器归零）后用量不回退、不重复计算。
6. 公开状态页在未登录状态下不泄露任何未公开设备的信息；独立域名下无法访问登录页。
7. 用一个常见的 OIDC 提供方（如 Authentik 或 Keycloak）完成登录验证。
8. Prometheus 能抓取 `/metrics`；`promtool check metrics` 除三条已记录的命名建议（`ovp_probe_latency_ms`、`ovp_smart_power_on_hours`、`ovp_traffic_days_left`，为与面板指标名保持一致而保留）外无其他问题。超过 24 小时未更新的序列不导出。
9. 第 1 期的采集端连接第 2 期的服务端可正常工作（界面提示需要升级才能使用新功能）。

## 13. 实施计划拆分

| 序号 | 计划 | 版本 | 依赖 |
|---|---|---|---|
| 1 | 硬件与容器：协议增量、采集器、快照、容器日志（采集端与服务端） | v0.2 | 第 1 期 |
| 2 | 探测增强：新探测类型、`internal/probe` 迁移、服务端执行、心跳、维护窗口 | v0.3 | 1 |
| 3 | 流量账本、告警升级、派生规则、新渠道 | v0.3 | 1 |
| 4 | 需要关注、看板、状态页（服务端） | v0.4 | 2、3 |
| 5 | OIDC、Prometheus 导出、S3 备份 | v0.4 | 第 1 期 |
| 6 | 网页：第 2 期全部页面 | v0.2–v0.4 | 1–5 |

执行顺序：计划 1 → 计划 3 的 Task 1（重建 `alerts`，`device_id` 可空）→ 计划 2 → 计划 3 其余任务 → 计划 5 → 计划 4 → 计划 6。计划 2 的服务端探测依赖 `alerts.device_id` 可空，计划 3 的告警升级依赖计划 2 的四参数 `silenced`，所以计划 3 拆成两段执行。不分页的列表接口与第 1 期一致，也返回 `"next_cursor": null`。

## 附录 A：实施中的决定（D1–D50）

第 2 期实施时，每个计划开工前先对照实际代码做一次预检，遇到规格或计划无法照做、或有安全取舍的地方，由维护者（或按维护者「采纳推荐方案」的长期指示由主控）做出决定，按出现顺序编号。原始讨论记录在不入库的工作笔记中，这里逐条概括，作为唯一入库的出处。「改动」指本规格中按该决定改写的位置；没有写「改动」的决定只影响计划、实现或文档。

### 计划 1：硬件与容器（v0.2）

- **D1** 采集端访问 Docker 与 SMART 所需的特权改为安装时选择，默认关闭：`--enable-docker` 追加 `docker` 组，`--enable-smart` 追加 `disk` 组以及 `CAP_SYS_RAWIO`、`CAP_SYS_ADMIN`（NVMe）。默认的 systemd 单元保持第 1 期的加固（无附加组、空的能力边界集）。选择写入配置文件，重装时沿用。两项都使服务用户等同 root，文档与 `SECURITY.md` 须明说。未开启时相应采集器报告「不支持」。OpenRC 下没有对应做法，文档说明只适用于 systemd。改动 §4「权限」。
- **D2** 采集端送来、会显示给用户的新文本（快照中的字符串、新标签、容器名、`LogChunk.error`）在服务端入库前清除控制字符与双向控制字符。改动 §9.1 之后的说明。
- **D3** `read` 范围的 API 令牌不能打开容器日志流（`403`）；需要 operator 的登录会话或 `write` 范围的令牌。改动 §9.1。
- **D4** `deploy/docker-compose.yml` 附一行注释掉的 Docker 套接字挂载；文档说明启用它即让采集端容器等同宿主机 root。
- **D5** 第 1 期安装的设备要获得新的单元与权限，必须重跑安装脚本；面板推送的升级只替换程序。写进文档与发布说明。改动 §4「权限」。

### 计划 2：探测（v0.3）

- **D6** 计划 3 的 Task 1（重建 `alerts`，`device_id` 可空）提前、单独执行，排在计划 2 需要它的任务之前；迁移 3 只有一个文件，由两个计划共同追加。见 §13 的执行顺序。
- **D7** `multistep` 默认只发 `GET`、`HEAD` 且不带请求体。写方法与请求体需要在采集端本地开启 `probe_write`（`OVP_PROBE_WRITE`、`--probe-write`）；关闭时步骤以明确的错误结果失败，请求不发出。失败详情不含响应内容，只有状态、大小和未满足的条件。改动 §3 `HttpStep`、§5.1。
- **D8** 服务端的 `OVP_HUB_PROBE_ALLOW=any` 不包括云元数据网段（`169.254.0.0/16`、`fd00:ec2::/64`），除非显式列出。改动 §5.3。
- **D9** 不授予 `CAP_NET_RAW`。ICMP 用非特权套接字，取决于 `net.ipv4.ping_group_range`；不可用时结果为不支持或带明确原因的失败，不崩溃。改动 §5.1。
- **D10** 继续拒绝 URL 中的凭据；`multistep` 的请求头值与请求体对 viewer 和 `read` 令牌显示为 `********`，与渠道密钥的打码方式相同。改动 §5.1。
- **D11** `probe_write` 关闭时也拒绝 `extract` 与变量替换，防止用 `GET` 把从一个本地服务读到的值带到另一台主机。改动 §3、§5.1。
- **D12** 服务端执行的探测遵守同样的写入规则，由服务端配置 `probe_write`（`OVP_HUB_PROBE_WRITE`，默认 `false`）控制。改动 §5.3。
- **D13** 变量（`{{x}}`）在任何情况下都不能出现在步骤 URL 的协议与主机部分，以防 DNS 外传和在运行时选择主机；规格中的 `{{base}}/health` 写法因此不可用。变量只能用在路径、查询、请求头值和请求体中，且需开启 `probe_write`。改动 §3、§5.1。
- **D14** JSON 条件不成立时，详情说明取到的值的类型，但不含值本身。改动 §5.2。
- **D15** 在 `any` 下显式列出的主机名仍逐个地址检查，元数据网段只能通过显式的 IP 或 CIDR 条目放行；元数据网段的列表只在 `internal/probe` 中定义一次，服务端复用。改动 §5.3。

### 计划 3：流量账本、告警升级、新渠道（v0.3）

- **D16** Discord、Slack webhook 沿用第 1 期对地址最后一段路径的打码；`sendkey` 列为密钥字段（不区分大小写）；以 `/` 结尾的 webhook 地址被拒绝，因为那样令牌不会被打码。改动 §7.5。
- **D17** Discord embed 的标题与描述、Server酱的标题与 `desp` 中的 Markdown 特殊字符加反斜杠转义，在 D2 的清理之后进行。改动 §7.5。
- **D18** `PUT /api/v1/rules/{id}` 省略升级字段时保留已存的值；`POST` 省略时为 0 与 `[]`。改动 §7.3。

### 计划 4：需要关注、看板、状态页（v0.4）

- **D19** 删除设备或探测时，在同一事务中把它从所有状态页的 `items` 中去掉；删除设备时同时删除作用于该设备的告警规则。看板只对登录用户可见，保留已删除的 id，文档说明之后复用该 id 的设备会出现在旧组件中。改动 §8.3。
- **D20** 公开接口保持每个客户端每分钟 60 次；IPv6 按 /64 合并；计数表最多 10,000 个键，表满时未计数的客户端放行；文档说明在代理或 CDN 之后必须设置 `OVP_TRUSTED_PROXIES`。改动 §8.3。

### 计划 5：OIDC、Prometheus、S3（v0.4）

- **D21** `oidc_subject` 存 `<issuer> <sub>`；更换签发者后已有绑定失效，需要重新绑定。改动 §8.4。
- **D22** 签发者必须使用 `https`，只有回环地址可用 `http`。改动 §8.4。
- **D23** 设置 `role_claim` 时每次登录都重新同步角色，没有匹配值时回落到 `default_role`；`default_role` 不能是 `admin`；新增 `default_role: none`，拒绝没有匹配映射值的用户。改动 §8.4。
- **D24** 发起账号绑定需要当前密码，启用两步验证时还需要验证码；回调要求同一用户的会话 Cookie。改动 §8.4。
- **D25** OIDC 登录跳过本地两步验证，多因素认证由身份提供方负责；文档与 D24 一起说明。改动 §8.4。
- **D26** 采集端的 `/metrics` 用一个最小的 HTTP/1.1 应答器实现，不用 `net/http` 的 `http.Server`，使二进制留在体积上限内。改动 §8.5。
- **D27** S3 端点默认必须使用 `https`，回环地址可用 `http`。（之后又增加了显式开启的 `s3_allow_http`，供其他主机使用 `http`。）改动 §8.6。

### 计划 6：网页（v0.2–v0.4）

- **D28** `/probes` 的每一行有「详情」对话框，显示 `GET /api/v1/probes/{id}/history` 中最近 6 小时的结果和最近一次失败的详情，让服务端执行的探测的失败原因可见。改动 §10。
- **D29** 浏览器整页打开 `/api/v1/auth/oidc/start` 或 `/callback` 时，原本应返回 `429 rate_limited` 或 `404 oidc_disabled` 的情况改为跳转到 `/login?oidc_error=rate_limited` 或 `oidc_disabled`，面板显示本地化的提示。这是对计划 6「不改 Go 代码」的一次批准的例外。改动 §8.4。
- **D30** 设备页改用新的探测向导编辑探测，保留第 2 期的参数；第 1 期的探测对话框会丢失这些参数，不再使用。改动 §10。

### 计划 7：第 1 期遗留（v0.4）

完整原文在 `docs/superpowers/plans/2026-12-12-p2-07-carryovers.md` 的 USER DECISIONS 一节。

- **D31** 未压缩的采集端二进制经 GoReleaser `checksum.extra_files` 列入签名的 `SHA256SUMS`。
- **D32** 服务端与每个下载的版本一起保存清单与签名；内置版本按标签补取；离线安装可把它们放入 `<data_dir>/agents/<version>/`。
- **D33** 发布构建要求有效签名；开发构建（占位公钥）只校验 sha256。设备声明 `upgrade.signed` 而服务端没有清单时返回 `409`。旧采集端不受影响。
- **D34** 特权更新由 systemd 路径单元加一个以 root 运行的一次性服务完成，服务运行归 root 所有的 `upgrade-helper`，由它自己验签。
- **D35** 只改 systemd；OpenRC 与 Windows 保持第 1 期的布局和 `--force` 规则。
- **D36** 重跑 `install.sh` 把已有安装转换为 root 布局；推送的升级从不改变布局。
- **D37** `/api/v1/metrics` 按游标分页，每页 300 条序列；网页最多取 3000 条并提示。
- **D38** 面板根据告警的结构化 `facts` 用读者的语言生成告警说明；通知渠道与「需要关注」保留服务端的文字。
- **D39** `install.locale` 取首个管理员在向导中选择的语言；只重命名从未修改过的默认规则。
- **D40** 新列追加在尚未发布的 `0004_v04.sql` 末尾。
- **D41** `public_url` 为 `https`、未设 `tls_cert` 且 `trusted_proxies` 为空时启动时警告一次；第一次收到带 `X-Forwarded-*` 的请求时再警告一次。
- **D42** `install-hub.sh` 用脚本内嵌的发布公钥和 OpenSSL 验证签名，使用镜像时必须通过（方案 (b)：不让解压出的 `ovp-hub` 自行校验，见 §1.1）。

### 计划 7 的审查

- **D43** `install-hub.sh` 只向 `api.github.com` 查询版本标签（不经镜像），并要求清单中恰好有 `ovp-hub_<tag>_linux_<arch>.tar.gz`；使用镜像而 API 不可达时停止，除非用新增的 `--version` 固定版本。
- **D44** `--github-mirror` 安装要求 OpenSSL 3.0 或更新（`pkeyutl -rawin`），没有跳过的办法；错误提示列出出路：不用镜像安装、升级 OpenSSL 或手动校验。
- **D45** 指标游标的最大长度为 1200 字节而不是 512，因为实际游标可达 1146 字节。见 §9.1。
- **D46** `meta.Date` 取提交日期而不是构建日期，重跑同一个发布得到逐字节相同的采集端，与已签名的 `SHA256SUMS` 一致。
- **D47** 助手单元的 `ReadWritePaths` 写状态目录，而不是其中的 spool：spool 的目录项由服务用户控制，可能被换成符号链接。

### 最终审查（2026-12-12）

- **D48** 采集端 10 MiB 的上限是为小闪存的路由器和 NAS 设定的。macOS 是桌面平台，darwin/amd64 与 darwin/arm64 改用 11 MiB（11,534,336 字节），与 mips/mipsle 相同；其余目标仍为 10,485,760 字节。CI 构建并检查 GoReleaser 的全部 11 个采集端目标（修订 2026-12-16：p5-03 Task 15 加入 freebsd/amd64 后为 12 个，`internal/agentsize` 读取 `agent` 与 `agent-*` 全部构建；freebsd/amd64 用 10 MiB 上限）。总体设计 §4.4 与第 1 期规格第 18 节的验收标准 4 有对应的修订说明。
- **D49** 至今没有任何发布，release-please 会把第一个版本标成 0.1.0。首次公开发布定为 **v0.4.0**：发布时由维护者向 `main` 推送一个带 `Release-As: 0.4.0` 脚注的提交。这一步列入发布前核对清单，各验证记录中的发布说明要点合并为一份 v0.4.0 清单（`docs/verification/v0.4-carryovers.md`）。
- **D50** 路线图第 2 期的「容器异常」告警（v0.2）和「告警合并摘要」（v0.3）推迟到第 5 期，按反馈排序，本期不实现。见 §1 的修订说明与路线图。
