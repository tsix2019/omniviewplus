# OmniViewPlus

[English](README.md) | 简体中文

面向个人和小团队（1–100 台设备）的轻量自托管服务器监控。自己部署的服务端，每台机器上一个小巧的采集端，加上实时更新的网页面板。

- **服务端**（`ovp-hub`）：单个静态 Go 二进制，内嵌网页面板，用 SQLite 存储，不需要外部数据库。
- **采集端**（`ovp-agent`）：每台机器一个静态 Go 二进制，主动连到服务端，自身不监听任何端口，除非开启可选的本机 Prometheus 端点。
- **网页面板**：Vue 3，简体中文、英文、繁体中文和日语（后两种尚待母语者审校），浅色与深色主题，手机可用，可安装为 PWA。
- **手机 App**（v0.6.0 起，**未在设备上验证**）：用 Expo 构建的安卓与 iPhone App，扫描二维码与服务端配对。可选的推送经过你自己运行的推送中继 `ovp-relay`。

文档：<https://tsix2019.github.io/omniviewplus/zh/>（[English](https://tsix2019.github.io/omniviewplus/)）官网与网页面板另提供繁体中文（由简体中文自动转换）与日语（机器翻译草稿），二者都尚待母语者审校。

## 截图

![总览页：三个分组共六台设备](site/public/screenshots/overview.png)

| 设备详情 | 告警 |
|---|---|
| ![db-01 的设备详情页：历史图表](site/public/screenshots/device.png) | ![告警页：正在触发的容器告警](site/public/screenshots/alerts.png) |

截图来自一个演示环境：web-01 是真实的采集端，监控几个 Docker 容器；其余五台设备是用 `ovp-sim` 模拟的。界面为英文，面板也支持简体中文、繁体中文和日文。

## 功能

- **主机指标与历史**：CPU（总体与每核）、内存、交换、负载、运行时间、各挂载点磁盘用量、磁盘 IO、各网卡流量。默认原始样本保留 24 小时，1 分钟均值保留 7 天，1 小时均值保留 1 年。
- **硬件清单**：系统、CPU、内存、磁盘、网卡、主板。不读取任何序列号。
- **硬件健康**：温度与风扇转速，GPU 使用率、显存、温度与功耗（Nvidia 与 AMD；Intel 只有使用率和功耗），通过 SMART（`smartctl`）读取的磁盘健康，以及 ZFS、btrfs、mdraid 存储池。
- **容器与系统服务**：通过 Docker Engine API 采集每个容器的状态、CPU、内存、网络与重启次数，操作员可实时查看容器日志；另有失败的 systemd 单元数和可更新的软件包数。v0.8.0 起，默认告警规则会报告异常退出的容器、被重启策略频繁重启的容器和健康检查失败的容器。访问 Docker 套接字和 SMART 数据默认关闭，在安装时授予。
- **服务探测**：HTTP（可带 JSON 条件）、TCP、进程、ICMP、DNS、TLS 证书、容器和多步骤检查，由采集端执行；服务端也可以自己执行探测，包括域名到期（RDAP）和心跳（push）检查。采集端和服务端各自用本地白名单限制可探测的目标。
- **告警**：离线、指标阈值、探测失败三类规则，带持续时间和独立的恢复阈值；（v0.7.0 起）异常检测规则；三个级别，支持重复提醒、未确认告警的升级和静默（包括周期性维护窗口）。全局规则可以按分组或按设备覆盖。v0.8.0 起，每个渠道可以把低于 critical 的告警合并成摘要，每 1 到 30 分钟发一次。异常检测规则从序列自己的历史中学习一周内每个小时的平时水平，数值离开这个范围时告警。
- **流量账本**：按计费周期（按月、每 N 天或手动）统计每台设备的流量，支持额度、到期时间、按服务商数据校准，并可对两者告警。
- **十四种通知渠道**：飞书、企业微信、钉钉、Bark、通用 Webhook（HMAC 签名）、邮件（SMTP）、Telegram、ntfy、Discord、Slack、Gotify、Server酱、PushPlus（推送加），以及推送到 OmniViewPlus App（`app`，经推送中继，见下文）。渠道密钥加密存储。
- **登记简单**：面板生成一行安装命令；一个注册令牌可以登记多台机器。
- **实时更新**：面板通过 SSE 获得更新；打开设备详情页时，该设备的采集端每秒上报一次。
- **断线不丢数据**：断线期间的上报缓存在内存中，重连后补发。
- **需要关注**：一个列表汇总近期需要处理的事项：预计将满的磁盘、将到期的证书和域名、SMART 预警、降级的存储池、离线或待升级的采集端、流量额度、待更新的软件包和未确认的告警。
- **看板与状态页**：自己排布的看板，可放图表、数值、状态列表、告警列表和备注；公开状态页，带可用率历史、事件公告、徽章和可选的独立域名，只显示你选定的名称。
- **用户与权限**：多用户，三种角色（管理员、操作员、只读），TOTP 两步验证，OpenID Connect 单点登录，API 令牌，审计日志。
- **REST 接口**：以 OpenAPI 描述。
- **集成**：服务端提供 Prometheus 端点（需要 API 令牌，`read` 范围即可），每个采集端可选开启本机端点。
- **运维**：定时本地备份，可选上传到 S3 兼容存储；保留期可配置；磁盘空间保护。
- **手机 App**（v0.6.0 起）：服务端、设备与曲线、告警（可确认）、探测、需要关注、桌面小组件、生物识别 App 锁，以及安卓 APK 的经过校验的应用内更新。用网页面板上的二维码或 8 位配对码配对，每台手机有自己的可吊销令牌。不含统计或跟踪代码，见[隐私政策](PRIVACY.md)。**推送默认不可用**：项目不运行公共推送中继，发布的构建没有 Firebase 配置，也没有推送权限，所以 App 隐藏推送开关。请改用 ntfy、Bark 或 Telegram，或自己运行中继（[deploy/RELAY.md](deploy/RELAY.md)）。
- **系统日志**（v0.7.0 起）：运营人员可以在面板中实时查看 Linux 机器的 systemd 日志。每个采集端默认关闭（`OVP_SYSTEM_LOGS`），安装时需要 `--enable-journal`，服务端不保存日志。
- **MCP 服务**（v0.7.0 起）：只读的 [Model Context Protocol](https://modelcontextprotocol.io) 端点，让 Claude Code 等 AI 助手回答关于设备、指标、告警和探测的问题。默认关闭，需要个人 API 令牌，有调用频率限制并写入审计日志。助手读到的内容会发给它的模型服务商，见[隐私政策](PRIVACY.md)。
- **定期报告**（v0.7.0 起）：按周或按月汇总可用率、告警、CPU/内存/磁盘使用、快写满的磁盘、即将到期的证书和域名以及流量，发到邮件和聊天渠道。
- **OpenWrt 路由器按设备流量**（v0.7.0 起）：由 nlbwmon 统计网络中每台设备的上下行流量。默认关闭，因为它会收集其他设备的 MAC 地址、IP 地址和主机名；只有运营人员和管理员能看到，MAC 地址可以部分隐藏。
- **经过校验的更新**：从 GitHub Releases 检查更新。`ovp-hub update`、`ovp-agent update` 以及收到服务端推送升级的采集端都会校验校验和文件的 Ed25519 签名；采集端自升级失败时自动回滚。检查更新可以关闭。

### 明确不做的事

- 不提供远程终端、文件管理和远程命令执行，采集端从不执行服务端下发的命令。
- 不做应用导航门户和第三方应用小组件。
- 不建议在路由器上运行服务端，路由器只安装采集端。
- 不依赖外部数据库。

后续计划见[路线图](docs/ROADMAP.md)。

## 快速开始

### 1. 用 Docker 启动服务端

```sh
docker run -d --name ovp-hub --restart unless-stopped \
  -p 4399:4399 \
  -v ovp-hub-data:/data \
  ghcr.io/tsix2019/omniviewplus-hub:latest
```

用浏览器打开 `http://<服务端地址>:4399`，在初始化向导中创建管理员账号。

Compose 文件以及不用 Docker 运行服务端的方法见[文档](https://tsix2019.github.io/omniviewplus/zh/guide/install-docker.html)。

### 2. 用安装脚本安装采集端

在面板中进入**设置 → 设备 → 添加设备**，在要监控的机器上以 root 身份执行面板生成的命令：

```sh
curl -fsSL https://mon.example.com/install.sh | sh -s -- --hub https://mon.example.com --token <token>
```

`mon.example.com` 代表你的服务端地址，面板会自动填入地址和设备令牌（令牌只显示一次）。脚本从你的服务端下载采集端、校验校验和，并注册为服务（systemd、OpenRC、procd 或 launchd）。Windows 机器使用面板给出的 PowerShell 命令。

采集端启动后不久，设备就会出现在总览页。

### 3. 添加通知渠道

默认告警规则一开始就存在。在**设置 → 通知渠道**中添加一个渠道，然后点击**测试发送**。

## 支持的平台

| 组件 | 平台 |
|---|---|
| 采集端 | Linux：amd64、arm64、armv7、386、riscv64、mipsle、mips。Windows：amd64、arm64。macOS：amd64、arm64 |
| 采集端服务管理 | systemd、OpenRC、procd、launchd、Windows 服务、FreeBSD rc.d（v0.7.0 起） |
| 服务端 | Linux：amd64、arm64、armv7。Windows：amd64。macOS：amd64、arm64 |
| 服务端 Docker 镜像 | `ghcr.io/tsix2019/omniviewplus-hub`：linux/amd64、linux/arm64、linux/arm/v7 |
| 采集端 Docker 镜像 | `ghcr.io/tsix2019/omniviewplus-agent`：linux/amd64、linux/arm64、linux/arm/v7、linux/386、linux/riscv64 |
| OpenWrt、ImmortalWrt、iStoreOS（v0.5.0 起） | 来自签名软件源的采集端软件包 `omniviewplus-agent` 与 `luci-app-omniviewplus`（24.10 用 ipk，25.12 用 apk）：x86_64、aarch64、带 FPU 的 ARMv7、MIPS（小端与大端）、RISC-V。纯二进制作为后备 |
| NAS（v0.5.0 起） | 群晖 DSM 7、威联通、飞牛 fnOS、unRAID、CasaOS / ZimaOS、TrueNAS SCALE：服务端与采集端容器；群晖与威联通另有采集端软件包 |
| Proxmox VE（v0.5.0 起） | 服务端运行在 LXC 容器中，由先校验发布物的脚本创建；节点上的采集端用安装脚本 |
| Kubernetes（v0.5.0 起） | Helm chart `oci://ghcr.io/tsix2019/charts/omniviewplus`：服务端为 StatefulSet，采集端为 DaemonSet |
| 包管理器（v0.5.0 起） | 采集端：Homebrew（macOS 与 Linux，只提供命令行工具）、Scoop 和 WinGet（Windows） |
| FreeBSD（v0.7.0 起） | 采集端：`amd64`，作为 rc.d 服务；pfSense 与 OPNsense 另需设置开机启动 |
| 手机 App（v0.6.0 起，未在设备上验证） | 安卓 APK（`direct` 渠道，维护者配置好 App 签名后随发布提供）和需要自己签名的未签名 iPhone IPA。不在任何应用商店上架。需要 v0.6.0 及以上的服务端 |
| 推送中继（v0.6.0 起） | `ovp-relay`：单个 Go 二进制和 `deploy/Dockerfile.relay`，供用自己的 Apple、Firebase 凭据构建 App 的人使用。项目不运行公共中继 |

### 已测试的平台

systemd 和 Docker 路径由 CI 与自动化测试覆盖。Windows 服务、launchd、procd 和 OpenRC 的安装路径，在本版本中尚未在真实系统上测试过。另有一些功能只有自动化测试覆盖，尚未在真实硬件或真实服务上验证：SMART 与 GPU 采集、真实主机上的容器日志、Podman、Discord、Slack、Gotify、Server酱和 PushPlus 渠道、真实网络中的 ICMP、DNS 与域名探测、真实身份提供方的单点登录、S3 上传和 Prometheus 抓取。文档中对它们有标注。欢迎在这些平台和服务上试用并反馈（请提交 issue）。

NAS 软件包和模板（v0.5.0 起）尚未在真实 NAS 上测试过：群晖套件与 Container Manager 项目、威联通应用与 Container Station 应用程序、飞牛应用、unRAID 模板、CasaOS / ZimaOS 应用商店，以及 TrueNAS 的 Install via YAML 文件。它们的页面都标着「未验证」。群晖套件以无特权的套件用户运行采集端，威联通应用以 root 运行采集端，所有采集端容器都以无特权用户 10001 运行，默认不挂载 Docker 套接字。`.spk`、`.qpkg` 和 `.fpk` 文件是未签名的便利文件，不在 `SHA256SUMS.sig` 的覆盖范围内。

v0.5.0 新增的其他安装方式同样没有在真实设备上测试过，页面同样标着「未验证」：OpenWrt 软件包与 LuCI 应用（只在 x86_64 的 OpenWrt 根文件系统容器中测试过）、Proxmox VE 脚本、Helm chart，以及 Homebrew、Scoop 与 WinGet 软件包。OpenWrt 软件源要等维护者设置好签名密钥后才上线；在此之前，安装脚本在路由器上安装纯二进制。

FreeBSD 采集端（v0.7.0）以及 pfSense 与 OPNsense 的步骤没有在 FreeBSD、pfSense 或 OPNsense 机器上运行过：rc.d 服务、FreeBSD 上的 `install.sh`、自升级和各项指标只用交叉编译、Linux 测试和替身检查过。它们的页面都标着「未验证」，清单见 `docs/verification/p5-freebsd.md`。

v0.7.0 的其他新功能由自动化测试覆盖，但有些部分还没有在真实环境中检查过，相关页面标着「未验证」：真实 systemd 主机上的系统日志、模型真正通过 MCP 服务作答以及 Claude Desktop 的接法、真实数据上的异常检测规则、报告邮件在真实邮件客户端中的显示和聊天应用中的摘要，以及真实路由器上的按设备流量。繁体中文和日语译文尚待母语者审校。未验证项的完整列表见 `docs/verification/v0.7.0-release-notes.md`。

v0.8.0 的容器告警规则和告警合并摘要只用模拟的 Docker 接口、模拟渠道和本地测试服务器测过，**没有在真实容器和真实通知服务上检查过**；v0.8.0 网页面板的改动没有在浏览器中检查过。v0.8.0 的 GitHub Actions 没有运行，部分竞态测试和只能在 Linux 上运行的测试还待补跑。列表见 `docs/verification/v0.8.0-release-notes.md`。

手机 App（v0.6.0）只经过自动化测试、类型检查和 `expo prebuild` 的检查，**还没有在任何手机、模拟器、iPhone 或 iOS 模拟器上运行过**，包括 APK 的安装与升级、IPA 的签名、小组件、实时活动、App 锁和推送。推送中继只在模拟的 APNs、FCM 服务上测试过。「App 被杀后 30 秒内收到推送」**未验证**。

## 文档

- [快速开始](https://tsix2019.github.io/omniviewplus/zh/guide/quick-start.html)
- [Docker 安装](https://tsix2019.github.io/omniviewplus/zh/guide/install-docker.html)
- [安装总览](https://tsix2019.github.io/omniviewplus/zh/guide/install-overview.html)：所有安装方式及其验证状态
- [脚本安装](https://tsix2019.github.io/omniviewplus/zh/guide/install-script.html)
- [OpenWrt、ImmortalWrt 与 iStoreOS](https://tsix2019.github.io/omniviewplus/zh/guide/install-openwrt.html)
- NAS：[群晖](https://tsix2019.github.io/omniviewplus/zh/guide/install-synology.html)、[威联通](https://tsix2019.github.io/omniviewplus/zh/guide/install-qnap.html)、[飞牛 fnOS](https://tsix2019.github.io/omniviewplus/zh/guide/install-fnos.html)、[unRAID](https://tsix2019.github.io/omniviewplus/zh/guide/install-unraid.html)、[CasaOS 与 ZimaOS](https://tsix2019.github.io/omniviewplus/zh/guide/install-casaos.html)、[TrueNAS SCALE](https://tsix2019.github.io/omniviewplus/zh/guide/install-truenas.html)
- [Proxmox VE](https://tsix2019.github.io/omniviewplus/zh/guide/install-proxmox.html)、[Kubernetes](https://tsix2019.github.io/omniviewplus/zh/guide/install-kubernetes.html)、[包管理器](https://tsix2019.github.io/omniviewplus/zh/guide/install-packages.html)（Homebrew、Scoop、WinGet）、[FreeBSD](https://tsix2019.github.io/omniviewplus/zh/guide/install-freebsd.html)、[pfSense 与 OPNsense](https://tsix2019.github.io/omniviewplus/zh/guide/install-pfsense-opnsense.html)
- [服务端配置](https://tsix2019.github.io/omniviewplus/zh/reference/hub-config.html)与[采集端配置](https://tsix2019.github.io/omniviewplus/zh/reference/agent-config.html)
- [告警与通知](https://tsix2019.github.io/omniviewplus/zh/guide/alerts.html)，包括探测、异常检测规则和流量账本
- [定期报告](https://tsix2019.github.io/omniviewplus/zh/guide/reports.html)
- [MCP 服务](https://tsix2019.github.io/omniviewplus/zh/guide/mcp.html)，供 AI 助手使用
- [OpenWrt 按设备流量](https://tsix2019.github.io/omniviewplus/zh/guide/router-clients.html)
- [需要关注](https://tsix2019.github.io/omniviewplus/zh/guide/attention.html)
- [看板](https://tsix2019.github.io/omniviewplus/zh/guide/dashboards.html)
- [状态页](https://tsix2019.github.io/omniviewplus/zh/guide/status-pages.html)
- [单点登录（OIDC）](https://tsix2019.github.io/omniviewplus/zh/guide/sso.html)
- [Prometheus](https://tsix2019.github.io/omniviewplus/zh/guide/prometheus.html)
- [检查更新](https://tsix2019.github.io/omniviewplus/zh/guide/update-checks.html)
- [手机 App](https://tsix2019.github.io/omniviewplus/zh/guide/mobile-app.html)、[隐私政策](PRIVACY.md)和[推送中继](deploy/RELAY.md)
- [REST 接口](https://tsix2019.github.io/omniviewplus/zh/api/)
- [常见问题](https://tsix2019.github.io/omniviewplus/zh/guide/faq.html)
- [更新日志](CHANGELOG.md)

## 参与贡献

欢迎提交缺陷报告、文档修正和代码。请先阅读 [CONTRIBUTING.md](CONTRIBUTING.md)；参与者需要遵守[行为准则](CODE_OF_CONDUCT.md)。

## 安全

请不要在公开的 Issue 中报告安全漏洞，见 [SECURITY.md](SECURITY.md)。

## 联系

- 邮箱：<tsix2019@gmail.com>
- 问题反馈：<https://github.com/tsix2019/omniviewplus/issues>

## 许可证

[Apache-2.0](LICENSE)，另见 [NOTICE](NOTICE)。
