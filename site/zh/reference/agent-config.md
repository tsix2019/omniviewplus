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

可以用参数 `--config <path>` 指定其他文件；用这种方式指定的文件必须存在，默认位置的文件则不是必需的。文件里出现采集端不认识的键会报错。`ovp-agent install` 创建的服务以 `run --config <path>` 启动采集端。

## 配置项

| 环境变量 | 参数 | 文件键 | 默认值 | 说明 |
|---|---|---|---|---|
| `OVP_HUB` | `--hub` | `hub` | 无，必填 | 服务端地址，`http` 或 `https` 地址，例如 `https://mon.example.com` |
| `OVP_TOKEN` | `--token` | `token` | 空 | 设备令牌 |
| `OVP_TOKEN_FILE` | `--token-file` | `token_file` | 空 | 从这个文件读取设备令牌 |
| `OVP_ENROLL_TOKEN` | `--enroll-token` | `enroll_token` | 空 | 注册令牌，用于首次连接时登记本机 |
| `OVP_NAME` | `--name` | `name` | 空 | 设备首次登记时使用的显示名 |
| `OVP_STATE_DIR` | `--state-dir` | `state_dir` | Linux 为 `/var/lib/ovp-agent`，macOS 为 `/usr/local/var/ovp-agent`，Windows 为 `%ProgramData%\OmniViewPlus\agent` | 采集端状态文件所在的目录。在 OpenWrt 上，`ovp-agent install` 改用 `/etc/ovp-agent`，因为那里的 `/var` 在内存中 |
| `OVP_COLLECTORS` | `--collectors` | `collectors` | `all` | 逗号分隔的采集器列表。名称前加 `-` 表示禁用，例如 `all,-diskio`。未知的名称会以警告提示 |
| `OVP_PROBE_ALLOW` | `--probe-allow` | `probe_allow` | `local` | 本采集端允许探测哪些目标，见[探测白名单](#探测白名单) |
| `OVP_CA_FILE` | `--ca-file` | `ca_file` | 空 | 包含额外 CA 证书的 PEM 文件，用于服务端使用私有或自签证书的情况。它会被加入系统信任的证书中，HTTPS 探测也会信任它 |
| `OVP_PUBLIC_IP_URL` | `--public-ip-url` | `public_ip_url` | 空 | 返回本机公网 IP 的地址。为空表示不查询公网 IP |
| `OVP_UPDATE_CHECK` | `--update-check` | `update_check` | `true` | 是否允许服务端推送升级以及本机检查更新。参数要写成 `--update-check=false` |
| `OVP_GITHUB_MIRROR` | `--github-mirror` | `github_mirror` | 空 | 从 GitHub 下载时使用的镜像前缀 |
| `OVP_LOG_LEVEL` | `--log-level` | `log_level` | `info` | `debug`、`info`、`warn` 或 `error` |
| `OVP_DOCKER_HOST` | `--docker-host` | `docker_host` | `unix:///var/run/docker.sock` | `containers` 采集器和容器日志使用的容器运行时套接字。Podman 请填它的兼容套接字，例如 `unix:///run/podman/podman.sock` |
| `OVP_SMARTCTL` | `--smartctl` | `smartctl` | 空（在 `PATH` 中查找 `smartctl`） | `smart` 采集器使用的 `smartctl` 可执行文件路径 |
| `OVP_CONTAINER_LOGS` | `--container-logs` | `container_logs` | `true` | 设为 `false` 时采集端不提供容器日志，并拒绝服务端的日志请求 |

`ovp-agent install` 还接受 `--enable-docker` 和 `--enable-smart`（安装脚本会原样传递）。在 systemd 下，`--enable-docker` 把服务加入 `docker` 组，`--enable-smart` 把服务加入 `disk` 组并授予 `CAP_SYS_RAWIO` 和 `CAP_SYS_ADMIN`，`containers` 和 `smart` 采集器才能读到数据。两者都会让采集端的服务用户等同于 root，默认关闭。选择会以 `enable_docker`、`enable_smart` 保存在配置文件里，之后重新安装会保留。要收回授权，请带 `--disable-docker` 或 `--disable-smart`（也可写成 `--enable-docker=false`、`--enable-smart=false`）重新运行安装脚本；脚本以 root 运行新下载的副本，服务用户无法改动它。它们没有对应的环境变量，只对 systemd 单元生效。

表外还有两个开关。`--config` 只能用命令行参数设置（见上文）。`OVP_INSTALL_TYPE` 只能用环境变量设置：取值 `docker`、`package`，不设置表示直接使用二进制。Docker 镜像会把它设为 `docker`；取值为 `docker` 或 `package` 时，采集端不会替换自身的二进制，因为二进制归镜像或包管理器管理。通常不需要自己设置它。

Docker 镜像读取宿主机指标所用的路径由另外的变量 `HOST_PROC`、`HOST_SYS`、`HOST_ETC` 和 `HOST_ROOT` 指定，见 [Docker 安装](/zh/guide/install-docker#采集端)。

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

| 采集器 | 指标 |
|---|---|
| `host` | CPU 使用率（总体与每核）、内存、交换、负载均值、运行时间 |
| `disk` | 每个挂载点的已用空间、总空间和使用率。只包含真实文件系统，不含 tmpfs、overlay、squashfs 等 |
| `diskio` | 每块整盘（不含分区）的读写速率和繁忙度 |
| `net` | 每个网卡以及合计的收发速率和累计流量。不含回环和虚拟网卡（`lo`、`docker*`、`veth*`、`br-*` 等） |

采集端还会上报硬件清单（系统、CPU、内存、磁盘、网卡、主板）和本机 IP 地址，不读取任何序列号。

平台无法提供的指标会以「不支持」上报，并在面板中如实显示：Windows 上的负载均值，Windows 和 macOS 上的磁盘繁忙度。超过 64 核的机器不上报每核 CPU 使用率。

## 探测白名单

探测在服务端配置，但由采集端执行。`OVP_PROBE_ALLOW` 设置在采集端所在的机器上，限制它会访问哪些 HTTP 和 TCP 目标。这样服务端无法通过探测功能让采集端去扫描任意地址。

| 取值 | 允许的目标 |
|---|---|
| `local`（默认） | 本机和私有网段：回环、RFC 1918 与 RFC 4193 私有地址，以及 IPv6 链路本地地址（`fe80::/10`）。IPv4 链路本地 `169.254.0.0/16`（包含云实例元数据地址 `169.254.169.254`）和 AWS 的 `fd00:ec2::/64` 一律不包含 |
| `any` | 任意目标 |
| `none` | 不执行 HTTP 和 TCP 探测，不能与其他项组合 |
| 列表 | 逗号分隔的 CIDR 网段、IP 地址和主机名，例如 `10.0.0.0/8,status.example.com`。列表中也可以混入 `local` 和 `any` |

白名单针对域名解析后的实际 IP 判断，随后的连接固定使用这个 IP，所以第二次 DNS 应答无法把连接重定向。HTTP 重定向的每一跳也按同样方式检查。目标不被允许时探测失败，详情为 `blocked by agent allowlist`。进程探测不受白名单限制。取值不能为空；要关闭探测请用 `none`。

## 状态文件

`<state_dir>/state.json` 保存设备 ID、设备令牌及其所属的服务端地址。文件权限为 `0600`，只在设备首次登记或令牌变更时写入。如果文件中记录的服务端地址与当前配置不同，其中的令牌会被忽略。目录里还可能有一个 `machine-id` 文件：操作系统没有提供机器 ID 时，采集端用它来识别本机。

## 命令

```
ovp-agent run         前台运行（默认子命令）
ovp-agent version     版本与联系方式
ovp-agent update      从 GitHub 检查并升级（--check 只检查）
ovp-agent install     写入配置文件并注册为系统服务
ovp-agent uninstall   移除系统服务（配置和状态会保留）
ovp-agent diagnose    打印各采集器的一次采集结果和不支持的项
```

`install`、`diagnose` 和 `run` 接受上面的参数。`diagnose` 不会连接服务端。`install` 和 `uninstall` 需要 root 或管理员权限。以 root 或管理员身份运行时，`install`、`uninstall`、`update` 和 `diagnose` 会拒绝运行可能被其他账户改动过的二进制（例如已安装的那一份），除非加上 `--force`；见[以 root 身份运行采集端](/zh/guide/install-script#root-and-force)。只有 root 和服务用户（Windows 上是管理员和服务）可以读取配置文件，所以以其他用户运行 `diagnose` 时需要一份空配置：`--config /dev/null`，Windows 上用 `--config NUL`。`diagnose` 不需要令牌。

## 连接行为

- 采集端主动连接 `<hub>/ws/agent`，断开后以 1 秒到 60 秒逐步加长的间隔重连，并带有少量随机抖动。
- 断线期间，最近的上报保存在内存中（默认间隔下为最近 120 条），重连后补发，所以短暂的断线不会在曲线上留下缺口。这个过程不写磁盘。
- 如果服务端拒绝了令牌，采集端每 5 分钟才重试一次。
- 服务端前面的反向代理必须放行 `/ws/agent` 的 WebSocket 升级，见[服务端配置](/zh/reference/hub-config#放在反向代理后面)。
