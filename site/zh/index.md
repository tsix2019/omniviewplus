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
      为 1 到 100 台设备提供指标、服务探测、告警与通知，不依赖外部数据库。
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
      - title: 服务探测
        details: HTTP、TCP 和进程检查由采集端在服务所在的机器上执行。每个采集端用本地白名单决定允许探测哪些目标。
      - title: 不反复抖动的告警
        details: 离线、指标阈值、探测失败三类规则，带持续时间和独立的恢复阈值，三个级别，支持重复提醒和静默。
      - title: 十三种通知渠道
        details: 飞书、企业微信、钉钉、Bark、通用 Webhook、邮件（SMTP）、Telegram、ntfy、Discord、Slack、Gotify、Server酱、PushPlus（推送加）。渠道密钥加密后才入库。
      - title: 每台机器一条命令
        details: 安装命令由面板生成。一个注册令牌可以登记多台机器，登记后每台机器获得各自的设备令牌。
      - title: 查看时实时更新
        details: 面板通过 SSE 接收更新。打开某台设备的详情页时，它的采集端改为每秒上报，之后恢复为默认的 30 秒。
      - title: 用户与权限
        details: 多用户，三种角色（管理员、操作员、只读），TOTP 两步验证，API 令牌，审计日志。
      - title: 单个二进制，单个 SQLite 文件
        details: 服务端是内嵌网页面板的单个静态二进制，不需要 MongoDB、InfluxDB 或 Redis。内置定时本地备份。
      - title: 经过校验的更新
        details: 服务端每天检查一次 GitHub Releases，有新版本时提示。`ovp-hub update`、`ovp-agent update` 以及收到推送升级的采集端都会校验校验和文件的签名。检查可以关闭。
      - title: 中英双语
        details: 面板和本文档同时维护简体中文和英文。支持浅色与深色主题，手机浏览器可用，可安装为 PWA。
  screenshots:
    title: 截图
    note: 以下为占位图片，v0.1 发布时替换为真实截图。
    items:
      - src: /screenshots/overview.svg
        alt: 总览页截图的占位图
        caption: 总览
      - src: /screenshots/device.svg
        alt: 设备详情页截图的占位图
        caption: 设备详情
      - src: /screenshots/alerts.svg
        alt: 告警页截图的占位图
        caption: 告警
  platforms:
    title: 支持的平台
    note: systemd 和 Docker 由 CI 与测试覆盖；Windows 服务、launchd、procd 和 OpenRC 路径在本版本中尚未在真实系统上测试，欢迎反馈（见 README 的“已测试的平台”）。
    items:
      - title: Linux 采集端
        details: amd64、arm64、armv7、386、riscv64、mipsle、mips。可作为 systemd、OpenRC 或 procd 服务运行。
      - title: Windows 与 macOS 采集端
        details: Windows（amd64、arm64）以 Windows 服务运行；macOS（amd64、arm64）以 launchd 守护进程运行。
      - title: 服务端
        details: Linux（amd64、arm64、armv7）、Windows（amd64）、macOS（amd64、arm64）。
      - title: Docker 镜像
        details: 服务端镜像支持 linux/amd64、linux/arm64、linux/arm/v7；采集端镜像另外支持 linux/386 和 linux/riscv64。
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
