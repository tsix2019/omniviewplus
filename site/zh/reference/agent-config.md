# 采集端配置

`ovp-agent` 的每项配置可以来自三个地方，优先级从高到低：

1. 命令行参数
2. 环境变量
3. 配置文件（YAML）

`ovp-agent install` 会把启动时使用的配置（包括令牌）写入配置文件，所以用安装脚本装好的机器通常不需要再手动修改。

## 配置文件位置

| 系统 | 路径 |
|---|---|
| Linux | `/etc/ovp-agent/config.yaml` |
| Windows | `%ProgramData%\OmniViewPlus\agent\config.yaml` |
| macOS | `/usr/local/etc/ovp-agent/config.yaml` |
| FreeBSD | `/usr/local/etc/ovp-agent/config.yaml` |

可以用参数 `--config <path>` 指定其他文件；用这种方式指定的文件必须存在，默认位置的文件则不是必需的。文件里出现采集端不认识的键会报错。`ovp-agent install` 创建的服务以 `run --config <path>` 启动采集端。

## 配置项

| 环境变量 | 参数 | 文件键 | 默认值 | 说明 |
|---|---|---|---|---|
| `OVP_HUB` | `--hub` | `hub` | 无，必填 | 服务端地址，`http` 或 `https` 地址，例如 `https://mon.example.com`。地址中不能带用户名或密码（`user:pass@`）：采集端用令牌认证，而地址会出现在日志和服务列表中 |
| `OVP_TOKEN` | `--token` | `token` | 空 | 设备令牌 |
| `OVP_TOKEN_FILE` | `--token-file` | `token_file` | 空 | 从这个文件读取设备令牌 |
| `OVP_ENROLL_TOKEN` | `--enroll-token` | `enroll_token` | 空 | 注册令牌，用于首次连接时登记本机 |
| `OVP_NAME` | `--name` | `name` | 空 | 设备首次登记时使用的显示名 |
| `OVP_STATE_DIR` | `--state-dir` | `state_dir` | Linux 为 `/var/lib/ovp-agent`，macOS 为 `/usr/local/var/ovp-agent`，FreeBSD 为 `/var/db/ovp-agent`，Windows 为 `%ProgramData%\OmniViewPlus\agent` | 采集端状态文件所在的目录。在 OpenWrt 上，`ovp-agent install` 改用 `/etc/ovp-agent`，因为那里的 `/var` 在内存中；OpenWrt 软件包 `omniviewplus-agent` 使用 `/etc/omniviewplus` |
| `OVP_COLLECTORS` | `--collectors` | `collectors` | `all` | 逗号分隔的采集器列表。名称前加 `-` 表示禁用，例如 `all,-diskio`。未知的名称会以警告提示 |
| `OVP_PROBE_ALLOW` | `--probe-allow` | `probe_allow` | `local` | 本采集端允许探测哪些目标，见[探测白名单](#探测白名单) |
| `OVP_CA_FILE` | `--ca-file` | `ca_file` | 空 | 包含额外 CA 证书的 PEM 文件，用于服务端使用私有或自签证书的情况。它会被加入系统信任的证书中，HTTPS 探测也会信任它 |
| `OVP_PUBLIC_IP_URL` | `--public-ip-url` | `public_ip_url` | 空 | 返回本机公网 IP 的地址。为空表示不查询公网 IP |
| `OVP_METRICS_LISTEN` | `--metrics-listen` | `metrics_listen` | 空 | 在该地址以 Prometheus 文本格式提供最近一次采集的样本，如 `127.0.0.1:9101`。默认不监听。该端点没有认证，请只监听回环地址或置于防火墙之后。见[本机 Prometheus 端点](#metrics) |
| `OVP_UPDATE_CHECK` | `--update-check` | `update_check` | `true` | 是否允许服务端推送升级以及本机检查更新。参数要写成 `--update-check=false` |
| `OVP_GITHUB_MIRROR` | `--github-mirror` | `github_mirror` | 空 | 从 GitHub 下载时使用的镜像前缀 |
| `OVP_LOG_LEVEL` | `--log-level` | `log_level` | `info` | `debug`、`info`、`warn` 或 `error` |
| `OVP_DOCKER_HOST` | `--docker-host` | `docker_host` | `unix:///var/run/docker.sock` | `containers` 采集器和容器日志使用的容器运行时套接字。Podman 请填它的兼容套接字，例如 `unix:///run/podman/podman.sock`（尚未用 Podman 验证） |
| `OVP_SMARTCTL` | `--smartctl` | `smartctl` | 空（在 `PATH` 中查找 `smartctl`） | `smart` 采集器使用的 `smartctl` 可执行文件路径 |
| `OVP_CONTAINER_LOGS` | `--container-logs` | `container_logs` | `true` | 设为 `false` 时采集端不提供容器日志，并拒绝服务端的日志请求 |
| `OVP_SYSTEM_LOGS` | `--system-logs` | `system_logs` | `false` | 允许服务端按需实时读取本机的 systemd 日志（设备详情页的「日志」标签页）。日志可能包含敏感信息，所以默认关闭。需要 Linux 上使用 systemd 的完整版（不是精简版）采集端。见[系统日志](#system-logs) |
| `OVP_PROBE_WRITE` | `--probe-write` | `probe_write` | `false` | 允许多步骤探测发送 `POST`、`PUT`、`DELETE` 请求、请求体以及从前面步骤提取的值，见[探测中的写请求](#probe-write) |
| `OVP_STATUS_FILE` | `--status-file` | `status_file` | 空 | 每 30 秒及状态变化时把采集端的连接状态以 JSON 写入该文件；为空时不写。OpenWrt 包设为 `/var/run/ovp-agent/status.json`。Windows 不支持：在 Windows 上该设置被忽略并记录一条警告。见[运行状态文件](#status-file) |
| `OVP_WAN_PING_TARGETS` | `--wan-ping-targets` | `wan_ping_targets` | `223.5.5.5,1.1.1.1` | 路由器采集器：每 30 秒经每个 WAN 接口 ping 这些 IP（最多 4 个，每个 3 包）；不接受主机名。只在 Linux 上使用和校验 |
| `OVP_CLIENTS` | `--clients` | `clients` | `false` | 用于 OpenWrt：上报网络中每台设备的流量，由 nlbwmon 统计。采集器只编进 Linux 版采集端，在有 `nlbw` 命令的 Linux 系统上运行，但只支持 OpenWrt。默认关闭，因为它会采集你网络中设备的 MAC 地址、IP 地址和主机名。使用 OpenWrt 软件包时，请安装 `omniviewplus-agent-clients` 并使用它在 LuCI 中的开关，而不是自己设置此项。在没有 `nlbw` 的系统上，`clients` 采集器把它的指标报告为不支持。见 [OpenWrt 按设备流量](/zh/guide/router-clients) |
| `OVP_CLIENTS_LEASES` | `--clients-leases` | `clients_leases` | `/tmp/dhcp.leases` | `OVP_CLIENTS` 用来给客户端命名（主机名和 IP 地址）的 dnsmasq 租约文件；必须是绝对路径（从 v0.8.0 起拒绝相对路径） |

表外还有两个开关。`--config` 只能用命令行参数设置（见上文）。`OVP_INSTALL_TYPE` 只能用环境变量设置：取值 `docker`、`package`，不设置表示直接使用二进制。Docker 镜像会把它设为 `docker`；取值为 `docker` 或 `package` 时，采集端不会替换自身的二进制，因为二进制归镜像或包管理器管理。通常不需要自己设置它。未设置时，采集端读取 `/usr/share/ovp-agent/install-type`：OpenWrt 包安装这个文件，内容为 `package`，因此在登录 shell 中运行的 `ovp-agent update` 也能识别包安装。同样，它读取自身可执行文件旁的标记文件 `.install-type`：即 `<可执行文件目录>/.install-type`，群晖套件和威联通应用安装这个文件，内容为 `package`；只有当它是普通文件、归 root 或所在目录的所有者所有，且所在目录归 root 或可执行文件的所有者所有、其他用户不可写时才算数（DSM 7 上套件文件归套件用户所有）。由这个文件得出 `package` 时，`ovp-agent update` 同样不替换二进制。由这个变量或该文件得出 `package` 时，`ovp-agent install` 与 `ovp-agent uninstall` 拒绝运行，因为服务与二进制归包管理器管理。除此之外，如果二进制位于包管理器的目录中（Homebrew 的 `Caskroom` 或 `Cellar`，Scoop 的 `scoop\apps`，WinGet 的 `WinGet\Packages` 或 `WinGet\Links`），或者在 Windows 上它旁边有文件 `ovp-agent.exe.managed-by`，采集端也算作 `package`，从不替换自身。从 Scoop 或 WinGet 的安装启动 `ovp-agent install` 时，它会在服务的副本旁边写入这个文件：这种情况下它照常注册服务，服务运行的就是那份副本。Homebrew 的二进制只是命令行工具，`ovp-agent install` 会拒绝它。见[包管理器](/zh/guide/install-packages)。

Docker 镜像读取宿主机指标所用的路径由另外的变量 `HOST_PROC`、`HOST_SYS`、`HOST_ETC` 和 `HOST_ROOT` 指定，见 [Docker 安装](/zh/guide/install-docker#采集端)。

### 容器与 SMART 数据的访问权限 {#privileges}

在 systemd 下，采集端以非特权用户 `ovp-agent` 运行，能力集为空。这时它访问不了容器运行时的套接字，也读不了 SMART 数据，所以 `containers` 和 `smart` 采集器把它们的指标报告为「不支持」。下面两个安装参数可以改变这一点，默认都关闭：

| 参数 | systemd 单元得到什么 | 作用 |
|---|---|---|
| `--enable-docker` | `SupplementaryGroups=docker`，仅当 `docker` 组存在时 | 采集端可以使用容器运行时的套接字：容器指标、容器快照和容器日志 |
| `--enable-smart` | `SupplementaryGroups=disk`（组存在时），以及同时写入 `AmbientCapabilities` 和 `CapabilityBoundingSet` 的 `CAP_SYS_RAWIO`、`CAP_SYS_ADMIN` | `smartctl` 可以打开磁盘。`CAP_SYS_RAWIO` 用于 SATA 和 SAS，`CAP_SYS_ADMIN` 用于 NVMe 的管理命令 |

::: warning 两个参数都会让采集端等同于 root
能使用 Docker 套接字的人可以启动特权容器，从而控制宿主机。`disk` 组可以直接读写所有磁盘，`CAP_SYS_ADMIN` 也接近完整的 root 权限。在 v0.4 之前安装、尚未转换的 systemd 安装中，采集端的服务用户还能替换自己的二进制（见[以 root 身份运行采集端](/zh/guide/install-script#root-and-force)），所以控制了采集端的人会一直保有这些权限；[转换](/zh/guide/install-script#switch-to-root-layout)后的安装中二进制属于 root。只在能接受这一点的机器上开启。
:::

- 安装脚本接受同样的参数并原样传递：`--enable-docker`、`--enable-smart`，以及用于收回授权的 `--disable-docker`、`--disable-smart`。`ovp-agent install` 也可以用 `--enable-docker=false`、`--enable-smart=false` 收回。
- 选择以 `enable_docker`、`enable_smart` 保存在配置文件里。之后不带参数重新安装会保留它，所以收回必须明确指定。以 root 身份运行时，`ovp-agent install` 会拒绝已安装的二进制（服务用户可能改动过它），所以授予和收回都请重新运行安装脚本，脚本以 root 运行新下载的副本。
- 它们只改 systemd 单元；OpenRC、procd、launchd、Windows 和 Docker 镜像都不受影响。在 OpenRC 下采集端没有这些权限，容器和 SMART 显示为「不支持」。在 procd（OpenWrt）和 launchd（macOS）下采集端本来就以 root 运行。Docker 中的情况见 [Docker 安装](/zh/guide/install-docker#containers-and-the-docker-socket)。
- 它们没有对应的环境变量，也不是 `run` 的参数，只有 `install` 读取它们。
- 对 NVMe 盘，采集端让 `smartctl` 查询命名空间块设备（`/dev/nvme0n1` 等），它和其他磁盘一样通常属于 `disk` 组；而不是查询 `smartctl --scan` 列出的控制器节点（`/dev/nvme0`），后者通常属于 `root`、权限为 `0600`。所以加了 `--enable-smart` 后，采集端不必以 root 运行也能读取 NVMe 盘。采集端从 `/sys/class/nvme/` 找到控制器自己的命名空间，所以在内核原生 NVMe 多路径下（块设备按子系统编号）也能选对设备；无法把命名空间对应到该控制器时，仍和以前一样查询控制器节点。这一点尚未在真实的 NVMe 硬件上验证。
- 如果先装采集端、后装 Docker，请带 `--enable-docker` 重新运行安装脚本：第一次安装时 `docker` 组还不存在，单元里没法写上它。脚本会重写单元并重启采集端。
- 用更早的开发版本（v0.4.0 是首个公开发布的版本）安装、再通过面板或 `ovp-agent update` 升级上来的采集端，仍使用当初安装时写的单元。要授予任一权限，请重新运行安装脚本，见[从开发版本升级采集端](/zh/guide/install-script#upgrade-from-v01)。

### 配置文件与旧版采集端 {#older-agents}

配置文件按严格模式检查：采集端遇到不认识的键会拒绝启动。v0.2 新增的键（`docker_host`、`smartctl`、`container_logs`、`enable_docker`、`enable_smart`）保持默认值时，`ovp-agent install` 不把它们写进文件，所以带这些键的开发构建写出的文件，在更早的开发构建里仍能加载。v0.3 新增的键 `probe_write` 也一样，为 `false` 时不写进文件；v0.4 新增的键 `metrics_listen` 为空时也不写进文件。一旦开启了某项授权，或者这些键中有一个不是默认值，旧版采集端就读不了这个文件，并以 `field ... not found` 报错退出。把采集端回退到 v0.4.0 之前的开发构建，或者把文件复制到装着旧版采集端的机器上时，请先删掉这些行。

### 令牌

采集端至少需要以下来源之一提供令牌，否则拒绝启动并给出提示。同时存在多个时，按以下顺序使用：

1. `OVP_TOKEN`（或同名的参数、文件键），然后是 `OVP_TOKEN_FILE`
2. 状态文件，其中保存着登记后服务端签发的设备令牌，且必须是同一个服务端地址签发的
3. `OVP_ENROLL_TOKEN`

把令牌写在命令行上，其他用户可以在进程列表中看到它。请优先使用环境变量、令牌文件或配置文件。

## 配置文件示例

```yaml
hub: https://mon.example.com
enroll_token: ovp_enr_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx
name: web-01
collectors: all,-diskio
probe_allow: local
log_level: info
```

## 采集器

| 采集器 | 指标 | 间隔 |
|---|---|---|
| `host` | CPU 使用率（总体与每核）、内存、交换、负载均值、运行时间 | 每次上报 |
| `disk` | 每个挂载点的已用空间、总空间和使用率。只包含真实文件系统，不含 tmpfs、overlay、squashfs 等 | 每次上报 |
| `diskio` | 每块整盘（不含分区）的读写速率和繁忙度 | 每次上报 |
| `net` | 每个网卡以及合计的收发速率和累计流量。不含回环和虚拟网卡（`lo`、`docker*`、`veth*`、`br-*` 等） | 每次上报 |
| `sensors` | 温度（`temp.celsius`）和风扇转速（`fan.rpm`）。Linux 上读取 `/sys/class/hwmon` 和 `/sys/class/thermal`。Windows 上只有温度，来自 ACPI 温度区（WMI `MSAcpi_ThermalZoneTemperature`），很多主板不提供。macOS 不支持 | 每次上报 |
| `gpu` | 每块 GPU 的利用率、已用与总显存、温度和功耗（`gpu.*`）。Nvidia 通过 `nvidia-smi`，AMD 读取 sysfs，Intel 通过 `intel_gpu_top`（只有利用率和功耗）。只用录制的工具输出测试过，尚未在真实 GPU 上验证 | 每次上报 |
| `smart` | 磁盘健康、温度、通电时间、重映射与待映射扇区、磨损、NVMe 介质错误（`smart.*`），另有一份包含每块盘详情的快照。需要 `smartctl`。只用录制的 `smartctl` 输出测试过，尚未在真实的 SATA 或 NVMe 盘上验证 | 30 分钟 |
| `pools` | ZFS 存储池（`zpool`）、btrfs 文件系统（`btrfs`）和 Linux md 阵列（`/proc/mdstat`，只有健康状态）的健康状态、已用与总空间（`pool.*`），另有一份快照。仅 Linux | 5 分钟 |
| `containers` | 每个容器的状态、CPU（占一个核的百分比，可能超过 100）、内存与上限、网络速率和重启次数（`container.*`），另有一份快照（名称、镜像、状态、健康状态、端口、重启次数）。为容器的[默认规则](/zh/guide/alerts#default-rules)还会上报是否异常退出（只计采集端启动前 24 小时以内及之后的结束；`container.crashed`，1 或 0）、健康检查（`container.health`：运行中的容器 1 健康、0 不健康，不在运行（已停止或已暂停）的为 1；只对配置了健康检查的容器）和最近 10 分钟的重启次数（`container.restarts_recent`）。一个运行中的容器最多有 10 个序列，服务端每台设备最多保存 2,000 个序列，所以容器约 180 个以上的主机会有新序列被丢弃（服务端记一条警告日志）。通过 `OVP_DOCKER_HOST` 所指套接字上的 Docker Engine API 获取；Podman 应能通过它的 Docker 兼容套接字使用，但尚未验证。最多 200 个容器，按名称排序；列表被截断时快照里会注明。仅 Linux | 每次上报，至少 10 秒 |
| `services` | 失败的 systemd 单元数（`svc.failed`）和可升级的软件包数（`pkg.updates`，来自 `apt`、`dnf`、`yum`、`apk`、`pacman` 或 `opkg`），另有一份列出失败单元的快照。仅 Linux | 5 分钟；软件包每 6 小时 |
| `router` | `wan.up`、`wan.latency_ms`、`wan.loss_pct`、`wan.mwan3_online`、`conntrack.count`、`conntrack.max`、`wifi.clients`、`dhcp.leases`。仅 OpenWrt（需要 `/bin/ubus`，仅 Linux），其他系统上报为不支持。哪些接口算作 WAN 见[路由器的 WAN](#router-wan)。`wan.mwan3_online` 显示 mwan3 对其管理的每个接口的判断，但 mwan3 不跟踪的接口（没有 `track_ip`）除外。探测经各 WAN 自己的设备发出：有 IPv4 地址的 WAN 探测 IPv4 目标，有 IPv6 地址的 WAN 探测 IPv6 目标；需要 root，或 Linux 5.7 及以上且采集端的组在 `net.ipv4.ping_group_range` 内；OpenWrt 服务以 root 运行。`wifi.clients` 按 radio 和 SSID 统计已连接的终端数，需要 ubus 对象 `iwinfo`：安装 LuCI 或 `rpcd-mod-iwinfo` 并重启采集端后启用，否则上报为不支持。`dhcp.leases` 需要 dnsmasq。不采集任何客户端的 MAC、IP 或主机名。只用录制的 `ubus` 输出测试过，尚未在真实路由器上验证 | 每次上报；`ubus` 最多每 10 秒调用一次；WAN 探测每 30 秒一次 |

采集端还会上报硬件清单（系统、CPU、内存、磁盘、网卡、主板）和本机 IP 地址，不读取任何序列号，`smartctl` 输出里的序列号也不读取。

平台无法提供的指标会以「不支持」上报，并在面板中如实显示：Windows 上的负载均值，Windows 和 macOS 上的磁盘繁忙度。超过 64 核的机器不上报每核 CPU 使用率。采集器所需的工具、sysfs 目录或套接字不存在或无权使用时，它的指标同样报告为「不支持」，不会用 0 代替。`ovp-agent diagnose` 会给出每一项的原因。

低资源构建（构建标签 `ovp_lite`）不包含 `gpu`、`smart`、`pools`、`containers` 和 `services`，它们的指标报告为「不支持」。它保留 `router`。`ovp-agent diagnose` 会显示是哪种构建（`build: full` 或 `build: lite`）。

`smart`、`pools`、`containers` 和 `services` 采集器还会发送快照，即整体的当前状态，例如容器列表。快照在内容变化时发送，且至少每 10 分钟一次。服务端保存每种快照的最新一份，通过 `GET /api/v1/devices/{id}/snapshots/{kind}` 返回（`containers`、`smart`、`pools` 或 `services`；viewer 角色即可）。设备在 `capabilities` 中声明自己发送哪些快照。

### 硬件与容器采集的前提

- 磁盘健康需要安装 smartmontools（7.0 或更新，提供 `smartctl --json`）。未安装时 `smart` 的指标显示为「不支持」。在 systemd 下采集端还需要 `--enable-smart`（见[容器与 SMART 数据的访问权限](#privileges)）。
- GPU：Nvidia 需要 `nvidia-smi`；AMD 读取内核 sysfs，无需额外工具；Intel 需要 `intel_gpu_top`（igt-gpu-tools）并以 root 运行采集端，而在 systemd 和 OpenRC 下采集端不是 root。没有 root 时，Intel GPU 的利用率和功耗没有数据。Intel 不提供显存和温度。
- 容器：采集端用户需要能访问容器运行时的套接字。在 systemd 下，这正是 `--enable-docker` 授予的权限。如果先装采集端、后装 Docker，请带 `--enable-docker` 重新运行安装脚本，它会用新出现的 `docker` 组重写单元并重启采集端。（采集端已有权限、套接字只是后来才出现时，它会自动开始采集；但服务端要等采集端下一次连接时，才得知容器日志、容器快照和容器探测可用，而采集端不会为此自动重连。想立即生效，请重启采集端，例如 `sudo systemctl restart ovp-agent`。套接字一旦出现过，这些能力就一直保持声明，直到采集端停止，即使 Docker 重启时套接字短暂消失也一样。）
- 能访问 Docker 套接字等同于拥有这台机器的 root 权限。不希望授予时，不要加 `--enable-docker`，或者把采集器 `containers` 关掉（`OVP_COLLECTORS=all,-containers`）。
- 采集端每 30 分钟读取一次 SMART 数据，这会唤醒处于休眠状态的硬盘。
- 失败单元的统计需要 systemd。在加固过的 systemd 单元下，`dnf` 和 `yum` 只读取已有的缓存（`-C`），所以 `pkg.updates` 的新旧取决于系统上一次刷新元数据的时间。`btrfs filesystem usage` 在没有 `CAP_SYS_ADMIN` 时能否工作，尚未在真实系统上验证。
- Docker 镜像中的采集端看不到宿主机的系统服务和软件包，所以那里不支持 `svc.failed` 和 `pkg.updates`。容器中哪些采集器可用，见 [Docker 安装](/zh/guide/install-docker#containers-and-the-docker-socket)。

### 路由器的 WAN {#router-wan}

`router` 采集器为每个 WAN 上报 `wan.up`（1 为连通，0 为断开）；`wan.up` 持续 60 秒低于 1 时，服务端默认的「WAN 断开」规则触发告警。采集端只在内存中记录这些状态，因此每次重启后重新判断。

- 采集端启动以来带过默认路由的接口算作 WAN。它之后断开仍是 WAN，以 0 上报。
- 采集端启动以来还没有任何接口带过默认路由时，名为 `wan` 的接口也会上报。因此路由器开机或采集端重启时上联已经断开，也会以 0 上报。
- 其他接口在带上默认路由之前都不算 WAN，由 mwan3 管理的也一样。空闲的备用线路不会触发告警。
- 作为无线接入点（AP）使用的路由器上，闲置的 `wan` 接口只要 `lan` 有网关（默认路由，手动设置或经 DHCP 获得）就不会触发告警。没有网关时，`wan` 接口会一直以 0 上报。请按 OpenWrt 的接入点指南删除闲置的 `wan` 接口，或给它设置 `option auto '0'`。接入点经 DHCP 获取 `lan` 地址、又比 DHCP 服务器先启动（例如停电后）时也一样：拿到租约之前 `wan` 以 0 上报，告警可能触发并一直保持。
- 被有意关闭的接口（`ifdown` 或 `option auto '0'`）在重新启用之前不上报。

多 WAN 路由器上的剩余限制：采集端启动时若一条上联断开、另一条正常，正常的那条带有默认路由，断开的那条要等它连通过一次之后才会上报。

接口停止上报时（`ifdown`，或从网络配置中删除），如果它的「WAN 断开」告警正在触发，该指标即为无数据，而无数据的告警既不触发也不恢复（见[告警](/zh/guide/alerts)）。告警会一直保持，直到该接口再次以连通上报；可以确认该告警以停止重复通知。

## 容器日志

`containers` 采集器正常工作、且 `OVP_CONTAINER_LOGS` 保持为 `true` 时，用户可以在服务端查看某个容器的实时日志：`GET /api/v1/devices/{id}/containers/{name}/logs` 返回 server-sent events。服务端向采集端请求，采集端从容器运行时读取日志并转发，服务端再转给浏览器。服务端不保存任何日志内容。到目前为止，日志只在开发机上以 Docker 容器运行的采集端测试过，还没有在真实主机上以 systemd 加 `--enable-docker` 安装的采集端上验证。

- 在面板中，打开设备详情页，在**硬件与容器**的**容器**标签页里点击一个容器。容器页显示它的信息和历史曲线，并向 operator 显示日志：开始时显示最近 100、500 或 1000 行，之后跟随新的输出，可以暂停、按关键字过滤、自动滚动，以及下载已收到的日志（最多 5000 行）。标签页隐藏 10 秒后面板关闭日志，再次显示时重新打开、从头开始；每次打开以及每次修改起始行数都会打开一路新的日志，并写一条新的审计日志。viewer 能看到容器页，但看不到日志。
- 打开日志需要 operator 角色，通过已登录的会话或带 `write` 权限的 API 令牌。viewer 和只有 `read` 权限的令牌会被拒绝（`403`）。已登录的会话只能在面板内使用：不是同站点事件流的会话请求会被拒绝（`403 event_stream_required`），所以脚本和 `curl` 要用带 `write` 权限的 API 令牌。日志里可能有机密信息，例如应用打印出来的连接字符串。
- 每次打开日志都会写一条审计日志（操作 `container.logs`，含容器名）。
- 一个采集端同时最多提供 4 路日志，每路最长 30 分钟，`tail` 最多先发送 1000 行已有的日志。日志被关闭后，采集端停止读取。
- 采集端只读：它只对 Docker Engine API 发送 `GET` 请求，服务端给出的容器名经过校验后才会出现在请求路径中。
- 设为 `OVP_CONTAINER_LOGS=false` 时，采集端不提供日志，服务端返回 `409 capability_missing`。

## 系统日志 {#system-logs}

设置 `OVP_SYSTEM_LOGS=true` 后，operator 可以在服务端实时查看一台机器的 systemd 日志：`GET /api/v1/devices/{id}/logs/journal` 返回 server-sent events，设备详情页在「日志」标签页里显示它们。采集端自己执行 `journalctl -o json --no-pager`（不经过 shell）并转发条目，服务端清洗后再转给浏览器，不保存任何内容。系统日志目前只在 Docker 容器里测试过，还没有在真实主机上验证，网页标签页也没有在浏览器里运行过（见[验证清单](https://github.com/tsix2019/omniviewplus/blob/main/docs/verification/p5-journal.md)）；需要真机的部分在清单里标为未验证。

- **默认关闭。** 不设 `OVP_SYSTEM_LOGS=true` 时采集端不提供系统日志（`ovp-agent diagnose` 输出 `system logs: disabled (set OVP_SYSTEM_LOGS=true to enable)`，能力里没有 `logs.journal`），服务端返回 `409 capability_missing`。这个设置由 `ovp-agent run` 读取，不能从服务端打开。
- **读取日志需要一个组。** 只有 root，或属于 `systemd-journal`、`adm`、`wheel` 任一组的用户才能读取系统日志（采集端的检查与 `journalctl` 一样，接受这几个组）。所以服务用户如果已在 `adm` 或 `wheel` 组里，就不需要 `--enable-journal`，`diagnose` 没有它也可能显示 `available`。安装时带上 `--enable-journal`（安装脚本接受 `--enable-journal`、`--enable-journal=<true|false>` 和 `--disable-journal`；`ovp-agent install` 接受 `--enable-journal` 和 `--enable-journal=false`），该组存在时会在 systemd 单元里加上 `SupplementaryGroups=systemd-journal`。选择以 `enable_journal` 保存在配置文件里，之后的安装会保留它，用 `--disable-journal` 收回。这和 `OVP_SYSTEM_LOGS` 是两项独立的授权：设置决定服务端能不能请求，组决定采集端读不读得到。没有这个组时，`diagnose` 输出 `system logs: the agent user may not read the system journal (it needs the systemd-journal group: …)`，并且不提供该能力。以 root 运行 `diagnose` 时，即使服务用户不在这个组里也会显示 `available`，所以请以该用户检查，或用 `systemctl cat ovp-agent` 查看单元。
- **这个组允许什么。** 这个组可以读取本机的所有系统日志，其中可能有密钥，例如命令行里的令牌或连接串。它不会像 `--enable-docker`、`--enable-smart` 那样让采集端等同于 root。这个参数只改 systemd 单元：OpenRC 下采集端不带这项权限，procd（OpenWrt）和 launchd 下采集端本来就以 root 运行。软件包安装和 Docker 镜像里，由软件包或容器的设置决定采集端能读什么，这些参数不适用。
- **不支持：** 精简版（`ovp_lite`），以及 Linux 以外系统上的采集端。这时 `diagnose` 输出 `system logs: not available in this build (needs the full Linux agent)`。机器上需要有 systemd 和 `journalctl`。
- **谁能打开。** operator 角色，通过已登录的会话或带 `write` 范围的 API 令牌；viewer 和 `read` 令牌会被拒绝（`403`）。和容器日志一样，会话只能从面板本身使用（否则 `403 event_stream_required`），脚本和 `curl` 要用 `write` 范围的令牌。每次打开都写入审计日志（动作 `journal.logs`，含 unit、priority、tail、follow）。
- **与容器日志共用的限制：** 每个采集端同时最多 4 个日志流，容器日志与系统日志合计（超出时 `429 too_many_streams`）；一个流最长 30 分钟；`tail` 最多先发送 1000 条已有的日志。流关闭后采集端停止读取。
- **过滤。** 查询参数 `unit`（单元名，例如 `ssh.service`）、`priority`（`emerg` 到 `debug`，表示该级别及更严重的级别）、`tail` 和 `follow`。单元名在服务端和采集端各按严格的规则检查一次，不可能变成 `journalctl` 的选项。
- 采集端需要带这个功能的版本（0.7 及以上），服务端也要是对应版本。`system_logs` 和 `enable_journal` 为 `false` 时不写进配置文件，和其他需要授权的键一样（见[配置文件与旧版采集端](#older-agents)）。

## 探测白名单

探测在服务端配置，但由采集端执行。`OVP_PROBE_ALLOW` 设置在采集端所在的机器上，限制它的探测会访问哪些目标，这样服务端无法通过探测功能让采集端去扫描任意地址。它适用于 `http`、`tcp`、`icmp` 和 `tls` 探测、`multistep` 探测的每一步，以及指定了 `dns_server` 的 `dns` 探测所用的服务器。

| 取值 | 允许的目标 |
|---|---|
| `local`（默认） | 本机和私有网段：回环、RFC 1918 与 RFC 4193 私有地址，以及 IPv6 链路本地地址（`fe80::/10`）。IPv4 链路本地 `169.254.0.0/16`（包含云实例元数据地址 `169.254.169.254`）和 AWS 的 `fd00:ec2::/64` 一律不包含 |
| `any` | 任意目标 |
| `none` | 任何探测都不能访问网络，不能与其他项组合 |
| 列表 | 逗号分隔的 CIDR 网段、IP 地址和主机名，例如 `10.0.0.0/8,status.example.com`。列表中也可以混入 `local` 和 `any` |

白名单针对域名解析后的实际 IP 判断，随后的连接固定使用这个 IP，所以第二次 DNS 应答无法把连接重定向。HTTP 重定向的每一跳也按同样方式检查。目标不被允许时探测失败，详情为 `blocked by agent allowlist`。`process` 和 `container` 探测只检查本机，不受白名单限制。没有指定 `dns_server` 的 `dns` 探测使用系统解析器，所以它查询的名字不经检查。取值不能为空；要关闭访问网络的探测请用 `none`。

### 探测中的写请求 {#probe-write}

`multistep` 探测执行服务端定义的一系列 HTTP 请求。默认情况下，采集端只发送不带请求体的 `GET` 和 `HEAD` 请求，并拒绝 `extract` 和 `{{变量}}`，这样服务端既不能让它向能访问到的服务写入数据，也不能把从一个服务读到的值带给另一个服务。这样的步骤会失败，详情类似 `blocked by agent: method POST not allowed (probe_write is off)`，并且不会发出任何请求。

`probe_write` 为本采集端开启 `POST`、`PUT`、`DELETE`、请求体和变量。只在可以接受「操作员在服务端定义的探测会改动本采集端白名单内的服务」的机器上开启。使用安装脚本时传 `--probe-write`，传 `--probe-write=false` 关闭；选择保存在配置文件里，之后不带这个参数重新安装会保留它。即使开启了 `probe_write`，变量也永远不能出现在 URL 的协议或主机部分。

### ICMP 与容器探测

- `icmp` 探测使用非特权 ICMP 套接字，采集端从不获得 `CAP_NET_RAW`。在 Linux 上，采集端所在的组必须落在 `net.ipv4.ping_group_range` 范围内。systemd 243 及以后的版本默认允许所有组；Alpine 等使用 OpenRC 的系统默认是 `1 0`，即不允许任何组。用 `sysctl -w net.ipv4.ping_group_range="0 2147483647"` 允许所有组，并把这项设置写进 `/etc/sysctl.d/` 下的文件。以 root 身份在服务单元之外运行的采集端改用原始套接字。Windows 上不需要特权，但只支持 IPv4 目标。修改设置后请重启采集端：它只在启动时检查一次能否发送 ICMP。
- `container` 探测用一次 `GET` 请求向 `OVP_DOCKER_HOST` 上的容器运行时查询一个容器的状态。它需要与 `containers` 采集器相同的访问权限（systemd 下为 `--enable-docker`），只在 Linux 上提供，低资源构建中没有。

不能执行 `icmp` 或 `container` 探测的采集端不会声明这两项能力，服务端也不会向它下发这类探测。`ovp-agent diagnose` 的最后一行列出能力，其中包括 `probe.*`。

## 本机 Prometheus 端点 {#metrics}

设置了 `metrics_listen`（`OVP_METRICS_LISTEN`、`--metrics-listen`）后，采集端在 `http://<metrics_listen>/metrics` 以 Prometheus 文本格式提供最近一次采集的样本，同一台机器或同一网络中的 Prometheus 可以直接抓取采集端。默认不开启。取值为 `主机:端口`；主机为空（`:9101`）表示监听所有地址。地址无法打开时，采集端在启动时以退出码 2 退出，并在错误中指明 `metrics_listen`。

```yaml
metrics_listen: 127.0.0.1:9101
```

提供的内容：

- 每个指标一个指标族，名为 `ovp_<指标名，字母、数字和 _ 以外的字符都换成 _>`，例如 `ovp_cpu_usage`、`ovp_net_rx_total`。每个样本只有一个标签 `label`：挂载点、网卡、磁盘、GPU、容器或存储池的名称，整机的值为 `""`。不带设备名称或 ID，因为采集端不知道自己在服务端叫什么。
- 每个样本都带采集时间。第一次采集之前页面为空。
- `ovp_net_rx_total` 和 `ovp_net_tx_total`（采集端启动以来的字节数）是 `counter`，其余以 `_total` 结尾的是 `untyped`，其他都是 `gauge`。
- 没有别的内容：不含令牌、探测结果、硬件清单和 IP 地址。

各网卡的累计值和整机累计值在同一个指标族里：`ovp_net_rx_total{label=""}` 是所有网卡之和，所以 `sum(ovp_net_rx_total)` 会把每个字节算两遍。整机用 `ovp_net_rx_total{label=""}`，各网卡之和用 `sum(ovp_net_rx_total{label!=""})`。`ovp_net_tx_total`，以及其他 `""` 序列是总计的指标，都是同样的情况。

::: warning 没有认证
该端点没有认证，也没有 TLS。请让它只监听回环地址，例如 `127.0.0.1:9101`。监听回环以外的地址（`0.0.0.0:9101`、`:9101`、局域网地址或主机名）时，采集端启动时会记录一条警告；请用防火墙限制该端口，只让 Prometheus 服务器访问。
:::

为了防止同一台机器上浏览器中的网页借 DNS 重绑定读取该端点，只有 `Host` 请求头（忽略端口、不区分大小写、允许一个结尾的点）是下列之一的请求才会得到回答：

- IP 地址；
- `localhost`；
- `metrics_listen` 中的主机部分；
- 监听范围超出回环地址时，本机主机名的完整形式或它的第一段。

其他情况返回 `403`，正文为 `Host not allowed: scrape by IP, localhost, the machine hostname, or the host in metrics_listen`；没有 `Host` 请求头或有两个时返回 `400`。如果 Prometheus 通过 DNS 别名抓取采集端，请改用 IP 地址抓取，或者把别名写进 `metrics_listen`。

该端点是一个内置的小型应答程序，不是完整的 Web 服务器。它只回答 `/metrics` 的 `GET` 和 `HEAD`（其他路径返回 `404`，其他方法返回 `405`），每个连接只处理一个请求，并带 `Connection: close`。同时最多处理 8 个连接，多出的连接立即关闭。发送请求很慢或根本不发送的客户端，最多占用一个名额约 16 秒（接收请求 5 秒、发送响应 10 秒、关闭 1 秒），所以 8 个这样的客户端可以反复让抓取在这段时间内进不来。这只影响该端点，不影响采集，也不影响与服务端的连接；这也是应当只监听回环地址或置于防火墙之后的又一个理由。

## 状态文件

`<state_dir>/state.json` 保存设备 ID、设备令牌及其所属的服务端地址。文件权限为 `0600`，只在设备首次登记或令牌变更时写入。如果文件中记录的服务端地址与当前配置不同，其中的令牌会被忽略。目录里还可能有一个 `machine-id` 文件：操作系统没有提供机器 ID 时，采集端用它来识别本机。在 systemd 上，其中还有[升级助手](/zh/guide/install-script#upgrade-helper)的投递目录 `upgrade/`（权限 `0700`，属于服务用户）。

## 运行状态文件 {#status-file}

设置 `OVP_STATUS_FILE` 后，采集端持续更新该文件，供 OpenWrt 的 LuCI 页面等本机工具读取：启动时、每 30 秒以及连接状态变化时写入。文件以原子方式替换，读取方不会看到写了一半的内容；所在目录不存在时会自动创建。文件对所有用户可读（权限 `0644`），不含机密：服务端地址中的用户名、密码、查询参数和片段都会去掉，`last_error` 中出现的地址也一样。时间为 Unix 秒；`last_report_at` 是最近一次已发出的上报的采集时间，首次上报前为 0。采集端正常停止时删除该文件，所以文件不存在表示采集端未运行；文件存在但 `pid` 对应的进程已不存在，表示它异常退出。Windows 不支持。

```json
{"version":"0.5.0","pid":1234,"connected":true,"device_id":12,"hub":"https://mon.example.com","last_error":"","last_report_at":1790000000,"updated_at":1790000005}
```

## 命令

```
ovp-agent run         前台运行（默认子命令）
ovp-agent version     版本与联系方式
ovp-agent update      从 GitHub 检查并升级（--check 只检查）
ovp-agent install     写入配置文件并注册为系统服务
ovp-agent uninstall   移除系统服务（配置和状态会保留）
ovp-agent diagnose    打印各采集器的一次采集结果和不支持的项
```

Linux 上还有 `ovp-agent upgrade-helper`，即由 `ovp-agent-upgrade.service` 以 root 身份运行的[升级助手](/zh/guide/install-script#upgrade-helper)；采集端的 systemd 单元把 `OVP_UPGRADE_HELPER` 设为投递目录，让采集端经它升级。两者都不应手动使用。

`install`、`diagnose` 和 `run` 接受上面的参数。`diagnose` 不会连接服务端。`install` 和 `uninstall` 需要 root 或管理员权限。以 root 或管理员身份运行时，`install`、`uninstall`、`update` 和 `diagnose` 会拒绝运行可能被其他账户改动过的二进制（例如 OpenRC 上已安装的那一份；v0.4 起的 systemd 上它属于 root），除非加上 `--force`；见[以 root 身份运行采集端](/zh/guide/install-script#root-and-force)。只有 root 和服务用户（Windows 上是管理员和服务）可以读取配置文件，所以以其他用户运行 `diagnose` 时需要一份空配置：`--config /dev/null`，Windows 上用 `--config NUL`。`diagnose` 不需要令牌。

## 连接行为

- 采集端主动连接 `<hub>/ws/agent`，断开后以 1 秒到 60 秒逐步加长的间隔重连，并带有少量随机抖动。
- 断线期间，最近的上报保存在内存中（默认间隔下为最近 120 条），重连后补发，所以短暂的断线不会在曲线上留下缺口。这个过程不写磁盘。
- 如果服务端拒绝了令牌，采集端每 5 分钟才重试一次。
- 服务端前面的反向代理必须放行 `/ws/agent` 的 WebSocket 升级，见[服务端配置](/zh/reference/hub-config#放在反向代理后面)。
