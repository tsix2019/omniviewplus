# OmniViewPlus

[English](README.md) | 简体中文

面向个人和小团队（1–100 台设备）的轻量自托管服务器监控。自己部署的服务端，每台机器上一个小巧的采集端，加上实时更新的网页面板。

- **服务端**（`ovp-hub`）：单个静态 Go 二进制，内嵌网页面板，用 SQLite 存储，不需要外部数据库。
- **采集端**（`ovp-agent`）：每台机器一个静态 Go 二进制，主动连到服务端，自身不监听任何端口。
- **网页面板**：Vue 3，简体中文和英文，浅色与深色主题，手机可用，可安装为 PWA。

文档：<https://tsix2019.github.io/omniviewplus/zh/>（[English](https://tsix2019.github.io/omniviewplus/)）

## 功能

- **主机指标与历史**：CPU（总体与每核）、内存、交换、负载、运行时间、各挂载点磁盘用量、磁盘 IO、各网卡流量。默认原始样本保留 24 小时，1 分钟均值保留 7 天，1 小时均值保留 1 年。
- **硬件清单**：系统、CPU、内存、磁盘、网卡、主板。不读取任何序列号。
- **服务探测**：HTTP（可带 JSON 条件）、TCP、进程、ICMP、DNS、TLS 证书、容器和多步骤检查，由采集端执行；服务端也可以自己执行探测，包括域名到期（RDAP）和心跳（push）检查。采集端和服务端各自用本地白名单限制可探测的目标。
- **告警**：离线、指标阈值、探测失败三类规则，带持续时间和独立的恢复阈值，三个级别，支持重复提醒、未确认告警的升级和静默（包括周期性维护窗口）。全局规则可以按分组或按设备覆盖。
- **流量账本**：按计费周期（按月、每 N 天或手动）统计每台设备的流量，支持额度、到期时间、按服务商数据校准，并可对两者告警。
- **十三种通知渠道**：飞书、企业微信、钉钉、Bark、通用 Webhook（HMAC 签名）、邮件（SMTP）、Telegram、ntfy、Discord、Slack、Gotify、Server酱、PushPlus（推送加）。渠道密钥加密存储。
- **登记简单**：面板生成一行安装命令；一个注册令牌可以登记多台机器。
- **实时更新**：面板通过 SSE 获得更新；打开设备详情页时，该设备的采集端每秒上报一次。
- **断线不丢数据**：断线期间的上报缓存在内存中，重连后补发。
- **用户与权限**：多用户，三种角色（管理员、操作员、只读），TOTP 两步验证，API 令牌，审计日志。
- **REST 接口**：以 OpenAPI 描述。
- **运维**：定时本地备份，保留期可配置，磁盘空间保护。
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
| 采集端服务管理 | systemd、OpenRC、procd、launchd、Windows 服务 |
| 服务端 | Linux：amd64、arm64、armv7。Windows：amd64。macOS：amd64、arm64 |
| 服务端 Docker 镜像 | `ghcr.io/tsix2019/omniviewplus-hub`：linux/amd64、linux/arm64、linux/arm/v7 |
| 采集端 Docker 镜像 | `ghcr.io/tsix2019/omniviewplus-agent`：linux/amd64、linux/arm64、linux/arm/v7、linux/386、linux/riscv64 |

### 已测试的平台

systemd 和 Docker 路径由 CI 与自动化测试覆盖。Windows 服务、launchd、procd 和 OpenRC 的安装路径，在本版本中尚未在真实系统上测试过，欢迎在这些平台上试用并反馈（请提交 issue）。

## 文档

- [快速开始](https://tsix2019.github.io/omniviewplus/zh/guide/quick-start.html)
- [Docker 安装](https://tsix2019.github.io/omniviewplus/zh/guide/install-docker.html)
- [脚本安装](https://tsix2019.github.io/omniviewplus/zh/guide/install-script.html)
- [服务端配置](https://tsix2019.github.io/omniviewplus/zh/reference/hub-config.html)与[采集端配置](https://tsix2019.github.io/omniviewplus/zh/reference/agent-config.html)
- [告警与通知](https://tsix2019.github.io/omniviewplus/zh/guide/alerts.html)
- [检查更新](https://tsix2019.github.io/omniviewplus/zh/guide/update-checks.html)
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
