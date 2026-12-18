---
layout: home
markdownStyles: false
title: OmniViewPlus
titleTemplate: 轻量的自托管服务器监控
ovp:
  hero:
    name: OmniViewPlus
    tagline: 轻量的自托管服务器监控
    text: >-
      自己部署的服务端，每台机器上一个小巧的采集端，加上实时更新的网页面板。
      为 1 到 100 台设备提供指标、硬件与容器状态、探测、告警、看板和状态页，不依赖外部数据库。
    primary:
      text: 快速开始
      link: /zh/guide/quick-start
    githubText: 在 GitHub 上查看
  install:
    title: 两条命令即可运行
    steps:
      - label: 1. 用 Docker 启动服务端
        code: 'docker run -d --name ovp-hub --restart unless-stopped -p 4399:4399 -v ovp-hub-data:/data ghcr.io/tsix2019/omniviewplus-hub:latest'
      - label: 2. 用浏览器打开 4399 端口，创建管理员账号，点击「添加设备」，在要监控的机器上执行面板生成的命令
        code: 'curl -fsSL https://mon.example.com/install.sh | sh -s -- --hub https://mon.example.com --token <token>'
    note: 面板会自动填入你的服务端地址和一次性令牌。mon.example.com 仅为示例。
  features:
    title: 功能
    items:
      - title: 主机指标与历史
        details: CPU（总体与每核）、内存、交换、负载、运行时间、各挂载点磁盘用量、磁盘 IO、各网卡流量。默认原始样本保留 24 小时，1 分钟均值保留 7 天，1 小时均值保留 1 年。
      - title: 硬件与容器
        details: 温度、风扇、GPU、SMART 磁盘健康，以及 ZFS、btrfs、mdraid 存储池。容器有自己的指标和实时日志，另有失败的 systemd 单元和待更新的软件包。访问 Docker 和 SMART 数据默认关闭，在安装时授予。SMART、GPU 和容器日志尚未在真实硬件上验证。
      - title: 服务探测
        details: HTTP（可带 JSON 条件）、TCP、进程、ICMP、DNS、TLS 证书、容器和多步骤检查由采集端在服务所在的机器上执行；服务端也可以自己执行探测，包括域名到期和心跳检查。采集端和服务端各自用白名单决定允许探测哪些目标。
      - title: 不反复抖动的告警
        details: 离线、指标阈值、探测失败三类规则，带持续时间和独立的恢复阈值；异常检测规则；三个级别，支持重复提醒、未确认告警的升级、静默和周期性维护窗口。容器异常退出、频繁重启和健康检查失败的默认规则，以及按渠道把低于 critical 的告警合并成摘要；二者都还没有在真实容器和真实通知服务上检查过。
      - title: 流量账本
        details: 按设备和计费周期统计流量，支持额度、到期时间和按服务商数据校准，并可对两者告警。
      - title: 十四种通知渠道
        details: 飞书、企业微信、钉钉、Bark、通用 Webhook、邮件（SMTP）、Telegram、ntfy、Discord、Slack、Gotify、Server酱、PushPlus（推送加），以及经推送中继推送到 OmniViewPlus App。渠道密钥加密后才入库。Discord、Slack、Gotify、Server酱和 PushPlus 尚未用真实服务验证，App 推送从未送达过真实手机。
      - title: 需要关注、看板与状态页
        details: 一个列表汇总近期需要处理的事项，例如将满的磁盘、将到期的证书和离线的采集端。看板由你自己排布。公开状态页带可用率、事件公告、徽章和可选的独立域名，只显示你选定的名称。
      - title: 每台机器一条命令
        details: 安装命令由面板生成。一个注册令牌可以登记多台机器，登记后每台机器获得各自的设备令牌。
      - title: 查看时实时更新
        details: 面板通过 SSE 接收更新。打开某台设备的详情页时，它的采集端改为每秒上报，之后恢复为默认的 30 秒。
      - title: 用户与权限
        details: 多用户，三种角色（管理员、操作员、只读），TOTP 两步验证，OpenID Connect 单点登录，API 令牌，审计日志。
      - title: 单个二进制，单个 SQLite 文件
        details: 服务端是内嵌网页面板的单个静态二进制，不需要 MongoDB、InfluxDB 或 Redis。内置定时本地备份，可上传到 S3 兼容存储。Prometheus 可以抓取服务端，也可以选择抓取每个采集端。
      - title: 手机 App
        details: v0.6.0 起提供安卓与 iPhone App，查看服务端、设备、告警、探测和桌面小组件，扫码配对。推送需要你自己运行的中继，项目不提供。App 尚未在设备上运行过。
      - title: 日志、报告与 AI 助手
        details: v0.7.0 起，可以实时查看 Linux 机器的 systemd 日志，按周或按月把报告发到邮件和聊天渠道，让 Claude Code 等 AI 助手通过只读的 MCP 服务读取你的数据，还可以查看 OpenWrt 路由器上每台设备的流量。这些都要你开启才生效，其中一部分尚未验证。
      - title: 经过校验的更新
        details: 服务端每天检查一次 GitHub Releases，有新版本时提示。`ovp-hub update`、`ovp-agent update` 以及收到推送升级的采集端都会校验校验和文件的签名。检查可以关闭。
      - title: 中文、英文与日语
        details: 面板和本文档同时维护简体中文和英文。繁体中文由简体中文自动转换，日语是机器翻译草稿，二者都尚待母语者审校。支持浅色与深色主题，手机浏览器可用，可安装为 PWA。
  screenshots:
    title: 截图
    note: 2026-12-18 在一个演示环境中截取（网页面板，深色主题）。web-01 是真实的采集端，监控几个 Docker 容器；其余五台设备是模拟的（ovp-sim）。截图中的界面为英文。
    items:
      - src: /screenshots/overview.png
        alt: 总览页：三个分组共六台设备，各自显示 CPU、内存和磁盘占用
        caption: 总览
      - src: /screenshots/device.png
        alt: db-01 的设备详情页：CPU、内存、负载和网络的历史图表
        caption: 设备详情
      - src: /screenshots/alerts.png
        alt: 告警页：正在触发的容器告警
        caption: 告警
  platforms:
    title: 支持的平台
    note: systemd 和 Docker 由 CI 与测试覆盖；Windows 服务、launchd、procd 和 OpenRC 路径在本版本中尚未在真实系统上测试，v0.5.0 新增的软件包（OpenWrt、NAS、Proxmox VE、Kubernetes、包管理器）也都没有，它们的页面标着「未验证」。v0.7.0 新增的 FreeBSD 采集端也还没有在 FreeBSD、pfSense 或 OPNsense 上运行过。欢迎反馈（见 README 的“已测试的平台”）。
    overview:
      text: 所有安装方式及其验证状态
      link: /zh/guide/install-overview
    items:
      - title: Linux 采集端
        details: amd64、arm64、armv7、386、riscv64、mipsle、mips。可作为 systemd、OpenRC 或 procd 服务运行。
      - title: Windows 与 macOS 采集端
        details: Windows（amd64、arm64）以 Windows 服务运行；macOS（amd64、arm64）以 launchd 守护进程运行。
      - title: 服务端
        details: Linux（amd64、arm64、armv7）、Windows（amd64）、macOS（amd64、arm64）。
      - title: Docker 镜像
        details: 服务端镜像支持 linux/amd64、linux/arm64、linux/arm/v7；采集端镜像另外支持 linux/386 和 linux/riscv64。
      - title: 路由器
        details: OpenWrt、ImmortalWrt 与 iStoreOS（v0.5.0 起）。采集端与 LuCI 应用软件包来自签名软件源，24.10 用 opkg，25.12 用 apk。
      - title: NAS
        details: 群晖 DSM 7、威联通、飞牛 fnOS、unRAID、CasaOS / ZimaOS、TrueNAS SCALE（v0.5.0 起）。服务端与采集端容器；群晖与威联通另有采集端软件包。
      - title: Proxmox VE 与 Kubernetes
        details: 服务端运行在 Proxmox VE 的 LXC 容器中，由先校验发布物的脚本创建；Helm chart 中服务端为 StatefulSet，采集端为 DaemonSet（v0.5.0 起）。
      - title: 包管理器
        details: 采集端可用 Homebrew（macOS 与 Linux，只提供命令行工具）、Scoop 和 WinGet（Windows）安装，v0.5.0 起。
      - title: FreeBSD
        details: FreeBSD amd64 上的采集端以 rc.d 服务运行；pfSense 与 OPNsense 另需一步设置开机启动（v0.7.0 起，未验证）。
  scope:
    title: 明确不做的事
    items:
      - 不提供远程终端、文件管理和远程命令执行，采集端从不执行服务端下发的命令。
      - 不做应用导航门户和第三方应用小组件，OmniViewPlus 只做监控。
      - 不建议在路由器上运行服务端，路由器只安装采集端。
      - 不依赖外部数据库。
    roadmapText: 后续计划见路线图
---

<OvpHome />
