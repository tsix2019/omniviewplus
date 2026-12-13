# 竞品调研报告：自托管监控面板

- 调研日期：2026-12-10
- 用途：为 OmniViewPlus 的功能范围和架构选型提供依据
- 方法：网络检索 + 阅读各项目 README、官方文档和发布说明。GitHub 星标数取自当天的 GitHub 搜索接口。
- 可信度约定：标注 **[未核实]** 的内容只有单一弱来源或来自记忆，采用前需对照一手资料确认。内存占用数字大多来自博客或单次测量，不是受控基准测试。

## 1. 三个总体结论

1. **多节点监控已收敛到同一种形态**：Beszel、Komari、哪吒、Pulse 都是「Go 单二进制 + SQLite + 采集端主动外连」。这条路线适合小团队，也是 OmniView 已经走过的路线。
2. **没有开源产品把软路由支持好**：OpenWrt 原生工具没有多设备总览；多节点工具把路由器当成普通 Linux 主机，看不到 WAN 质量和按设备流量。iStoreOS / ImmortalWrt 用户没有一个带 LuCI 页面、带手机伴侣的监控工具。
3. **没有开源产品有好用的官方手机 App**：推送和桌面小组件要么靠第三方 App（KumaAlert、Wuma），要么是商业产品（Datadog、群晖、UniFi、ServerCat）。Pulse 的移动中继已宣布停止。

## 2. 产品概览

### 2.1 多节点「采集端 + 中心」型

| 产品 | 定位 | 架构 | 技术栈 / 许可证 / 星标 | 亮点 | 资源占用 | 弱点 |
|---|---|---|---|---|---|---|
| **Beszel** | 轻量服务器监控，带历史、容器统计和告警 | 中心基于 PocketBase（SQLite）。采集端可监听 SSH 端口由中心拉取，也可主动通过 WebSocket 外连；通用注册令牌 + 机器指纹自动登记 | Go；MIT；约 2.8 万 | Docker/Podman 统计、GPU、SMART、ZFS、btrfs、systemd 服务状态与日志、Wi-Fi 信号、待更新软件包、带证书到期告警的网络探测、OIDC、多用户共享、S3 备份、REST API | 采集端约 8–15MB 内存；官方提供 MIPS 构建和 procd 脚本 | 日志只有 systemd；历史粒度为 1 分钟；没有手机 App |
| **哪吒监控** | 服务器与网站监控 + 运维工具，国内 VPS 用户常用 | Go 单二进制，网页与采集端 gRPC 同端口；SQLite；可选内置时序库 | Go；WTFPL **[许可证历史未核实]**；约 1.05 万 | HTTP/TCP/Ping 与证书监控、网页 SSH、文件管理、计划任务、DDNS、内网穿透、流量告警、主题生态 | 面板空闲 25–35MB；采集端二进制约 20MB | 远程终端和文件功能被当作远控木马滥用（Ontinue、LOLRMM 有通报）；大版本频繁变动 |
| **Komari** | 更轻、更聚焦监控的哪吒替代品 | Go + SQLite（WAL）；采集端保持 WebSocket，每秒上报 | Go；MIT；约 7500 | Ping 任务、离线与负载告警、**带计费周期的流量账本**、费用与续费提醒、主题与插件市场、OAuth | 很轻，无公开数字 | 内置反向 Shell 被滥用（Huntress 有通报）；内置通知渠道少 |
| **ServerStatus-Rust** | 经典多 VPS 探针 | Rust 客户端通过 HTTP/gRPC 推送 | Rust；许可证与星标 **[未核实]** | 按计费日统计月流量、多种告警渠道、mTLS | 很小 **[未核实]** | 历史和界面都很薄 |
| **Pulse** | 以 Proxmox 为核心，突出「哪里需要关注」 | 用只读令牌轮询 Proxmox API（免采集端）；可选统一采集端；Go 单二进制 + SQLite | Go + SolidJS；核心 MIT，另有商业版；约 7300 | 备份覆盖率检查、Ceph、TrueNAS 存储池、Kubernetes、多种探测、**自带大模型的 AI 巡检与 MCP 服务** | 空闲约 55MB | 开放核心：权限控制和审计日志属于付费版；移动中继已停止 |
| **Checkmate** | 可用性 + 基础设施监控 + 状态页 | Node.js + **MongoDB（必需）**；可选 Go 采集端 | React/Node/Mongo；AGPL-3.0；约 1.12 万 | 多种探测类型、心跳检查、PageSpeed、5 套状态页主题 | 323 个监控项时 MongoDB 约 398MB | MongoDB 对边缘设备太重 |
| **Netdata** | 每秒级可观测性 + 机器学习异常检测 | 自带分层时序库（秒/分/时）；父子节点流式汇聚；可选云端 | C 与 Go；采集端 GPL-3.0，**v2 界面闭源**；约 8.18 万 | 800+ 集成、1100+ 预置告警、设备端异常检测模型、MCP | 100–350MB（官方文档） | 闭源界面引发发行版社区反对；部分功能需登录；免费云端限 5 节点 |
| **Glances** | 跨平台 top/htop，带网页和 API | Python + psutil；多种导出目标 | Python；LGPL-3.0；约 3.41 万 | 传感器、GPU、RAID、SMART 覆盖很广；**内置 MCP 服务** | 50–100MB **[第三方数字]** | API 默认无认证；没有真正的多节点历史与告警；Python 对 MIPS 路由器太重 |
| **Grafana + Prometheus + node_exporter** | 自己组装的「黄金标准」 | Prometheus 拉取指标入时序库，Grafana 展示，Alertmanager 告警 | Go；Grafana AGPL-3.0、Prometheus Apache-2.0 | 灵活性无上限、PromQL、海量看板模板；OpenWrt 上的 `prometheus-node-exporter-lua` 有 Wi-Fi 客户端、NAT 流量、mwan3 采集器 | Grafana 空闲约 159MB；Prometheus 数百 MB 起 | 需要自己组装，学习曲线陡，手机上不好用 |
| **Datadog**（商业） | SaaS 全栈可观测 | 采集端推送到云端 | 闭源 | **手机 App 带桌面和锁屏小组件**、强提醒推送、值班排班 | **[未核实]** | 贵 |

### 2.2 可用性探测与状态页

| 产品 | 要点 |
|---|---|
| **Uptime Kuma**（约 9.54 万星；MIT；Vue 3 + Node） | 监控类型：HTTP(S)、关键字、JSON 查询、TCP、Ping、DNS、WebSocket、心跳推送、Docker、游戏服务器、SMTP。90+ 通知服务。多个状态页，每个可绑定独立域名。2.0 版因 SQLite 在数百监控项或库超过约 1.5GB 时变慢而增加 MariaDB。弱点：没有 REST API、没有网页推送和官方 App。 |
| **Gatus**（约 1.31 万星；Apache-2.0；Go） | YAML 配置即代码，条件表达式很强，例如 `[STATUS] == 200`、`[CERTIFICATE_EXPIRATION] > 48h`、`[DOMAIN_EXPIRATION]`。支持 HTTP、ICMP、TCP、UDP、DNS、SSH、TLS、WebSocket、gRPC 等。**外部端点**（心跳推送）、**套件**（多步骤检查）、维护窗口、公告、徽章、42 种告警渠道。 |
| **Kener / OpenStatus / Tianji** | Kener（MIT）的状态页最好看，带事件、订阅和权限。OpenStatus（AGPL）开源检查器只支持 HTTP/TCP/DNS。Tianji（Apache-2.0）把网站分析、可用性和服务器状态合在一起。 |

### 2.3 导航面板与起始页

| 产品 | 要点 |
|---|---|
| **Homepage**（约 3.4 万星；GPL-3.0） | YAML 或 **Docker 标签自动发现**；100+ 服务小组件，接口调用由服务端代理以隐藏密钥；40+ 语言。 |
| **Homarr**（Apache-2.0） | **不用 YAML，拖拽网格布局**；80+ 集成；用户、组与权限；OIDC/LDAP。 |
| **Dashy**（约 2.72 万星；MIT） | 状态检查、小组件、主题、界面内配置编辑、访客只读模式、PWA。 |
| **Glance**（约 3.86 万星；AGPL-3.0；Go） | 单二进制不到 20MB；以信息流为主；手机适配好；不自动刷新。 |
| **Dashdot** | 单机玻璃拟态实时视图；许可证与星标 **[未核实]**。 |

### 2.4 容器、存储与日志

| 产品 | 要点 |
|---|---|
| **cAdvisor** | 按容器的 cgroup 指标。已知吃 CPU 和内存：默认 1 秒采集一次，在树莓派上可能比被监控的容器还耗资源。教训：采集间隔要可调、默认要保守。 |
| **Dozzle**（约 1.51 万星；MIT；Go） | 无状态实时日志流，镜像约 7MB；正则和 SQL 查询日志；多主机采集端模式。不保存日志。 |
| **Portainer** | 3.0 起仅商业版并转向 Kubernetes，社区版停在 2.x；家庭用户正转向 Dockge、Komodo、Arcane。 |
| **Scrutiny**（约 8500 星；MIT；Go） | 每台主机一个 `smartctl` 采集器 + 中心 + InfluxDB。有历史和基于故障率的阈值。弱点：依赖 InfluxDB；RAID 卡需手动配置；NVMe 需要额外权限。 |

### 2.5 路由器与网络工具

| 产品 | 要点 |
|---|---|
| **luci-app-statistics**（collectd + rrdtool） | 数据放在内存盘以保护闪存；23.05.2 起有关机时备份选项。图表是静态的，没有告警。 |
| **nlbwmon** | 利用 **conntrack 计数器**按 MAC/IP 记账，不抓包，内存不到 10MB。按端口分类协议（大部分流量落进 HTTPS/QUIC）。数据库默认在内存盘，重启丢失。 |
| **vnStat 2.x** | 读取内核接口计数器，可设置计费日，JSON 输出。只有接口级，没有按设备。 |
| **prometheus-node-exporter-lua** | 9100 端口的拉取式导出器，带 Wi-Fi 客户端、NAT 流量、mwan3 采集器，占用极小。 |
| **ntopng** | nDPI 七层协议识别；需要 Redis，建议 2GB 内存。通常由路由器导出 NetFlow，ntopng 跑在 x86 上。 |
| **NetAlertX**（GPL-3.0；Python） | 设备发现；新设备、掉线、IP 变化告警；信任级别；MCP 服务。 |
| **iStoreOS** | 卡片式首页 + 按设备实时流量；软件中心有 Netdata 插件。**没有原生手机 App**。 |
| **社区 OpenWrt 手机 App** | LuCI Mobile、YALA、OpenWrt Manager 都是免采集端的 ubus JSON-RPC 客户端。OpenWrt 24.10 起用 ACL 限制 `file.read` 和 `file.exec`，偷懒的实现会失效。 |

### 2.6 手机 App 与商业设备

| 产品 | 要点 |
|---|---|
| **ServerBox**（约 9200 星；AGPL-3.0；Flutter） | 免采集端，通过 SSH 采集；终端、SFTP、容器管理。可选的服务端组件让推送、桌面小组件和手表在 App 关闭时也能工作。 |
| **ServerCat**（商业） | 纯 SSH，读取 `/proc`；有桌面小组件。 |
| **群晖 Active Insight** | NAS 采集端 + 云端 + 手机 App；基于全体设备数据的硬盘故障预测；定期 PDF 报告。 |
| **UniFi Network** | 小组件式仪表盘；WAN/运营商面板（延迟、丢包）；**客户端 24 小时时间线**，关联漫游、信号、延迟和应用使用。 |

## 3. 功能对比矩阵

✔ 强；◐ 部分支持或靠插件；– 没有。「OWrt」指 luci-app-statistics、nlbwmon、vnStat 合起来。

| 领域 | Beszel | 哪吒 | Komari | Netdata | Glances | Kuma | Gatus | Homepage/Homarr | Pulse | Prom+Graf | OWrt | ServerBox | Datadog |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| 主机指标 | ✔ | ✔ | ✔ | ✔ | ✔ | – | – | ◐ | ✔ | ✔ | ✔ | ✔ | ✔ |
| 按设备流量 | – | – | – | ◐ | – | – | – | – | – | ◐ | ✔ | – | ◐ |
| 流量配额/计费周期 | – | ✔ | ✔ | – | – | – | – | – | – | – | ✔ | – | – |
| WAN 质量 | ◐ | ◐ | ◐ | ◐ | – | ◐ | ◐ | – | – | ◐ | ◐ | – | ✔ |
| 容器 | ✔ | – | – | ✔ | ✔ | ◐ | – | ✔ | ✔ | ✔ | – | ✔ | ✔ |
| 虚拟机/Proxmox | ◐ | – | – | ✔ | ◐ | – | – | ◐ | ✔ | ◐ | – | – | ✔ |
| SMART/ZFS/RAID | ✔ | – | – | ✔ | ◐ | – | – | – | ✔ | ◐ | – | ✔ | ◐ |
| GPU/温度/风扇 | ✔ | ◐ | ◐ | ✔ | ✔ | – | – | – | ◐ | ✔ | ◐ | ✔ | ✔ |
| 服务探测 | ✔ | ✔ | ◐ | ◐ | – | ✔ | ✔✔ | ◐ | ✔ | ◐ | ◐ | – | ✔ |
| 日志 | ◐ | – | – | ✔ | – | – | – | – | – | ◐ | – | – | ✔ |
| 告警与渠道 | ✔ | ✔ | ◐ | ✔ | ◐ | ✔ | ✔ | – | ✔ | ✔ | – | ✔ | ✔ |
| 自定义看板 | ◐ | 主题 | 主题+插件 | ◐ | – | – | – | ✔✔ | ◐ | ✔✔ | – | – | ✔ |
| 应用书签与集成 | – | – | – | – | – | – | – | ✔✔ | – | – | – | – | – |
| 多节点 | ✔ | ✔ | ✔ | ✔ | ◐ | 不适用 | 不适用 | 不适用 | ✔ | ✔ | – | ✔ | ✔ |
| 公开状态页 | – | ✔ | ✔ | – | – | ✔ | ✔ | – | – | – | – | – | ◐ |
| 登录/SSO/权限 | OIDC、多用户 | ✔ | OAuth | 仅云端 | 密码 | 基础 | OIDC | OIDC/LDAP | SSO | ✔ | LuCI | – | ✔ |
| API/插件 | REST | API | 插件 | ✔ | REST | 仅 Socket.IO | YAML | 小组件 | ✔ | ✔✔ | UCI | – | ✔ |
| AI | – | – | – | ✔ | MCP | – | – | – | 巡检+MCP | – | – | AI 助手 | ✔ |
| 手机/推送/小组件 | – | – | – | – | – | 第三方 | – | PWA | – | Grafana App | 第三方 | ✔✔ | ✔✔ |

## 4. 基本功、差异点与空白

### 4.1 2026 年的基本功（没有就不合格）

- 带令牌的一行命令安装采集端
- CPU、内存、磁盘、网络、温度图表
- Docker 容器统计
- HTTP/TCP/Ping 探测 + 证书到期
- 阈值告警，渠道覆盖 Telegram、Discord、ntfy、Gotify、邮件、Webhook
- OIDC 登录、深色模式、ARM64 镜像、单二进制或单镜像、备份

### 4.2 值得借鉴的差异点

| 序号 | 差异点 | 来源 | OmniViewPlus 是否采用 |
|---|---|---|---|
| 1 | 通用注册令牌 + 机器指纹自动登记 | Beszel | 采用（第 1 期） |
| 2 | 带计费周期和校准的流量账本、续费提醒 | Komari | 采用（第 2 期） |
| 3 | 条件表达式、心跳推送端点、多步骤检查、维护窗口 | Gatus | 采用（第 2 期） |
| 4 | 分层时序存储（秒/分/时） | Netdata | 采用（第 1 期） |
| 5 | 「哪里需要关注」分诊视图 | Pulse | 采用（第 2 期） |
| 6 | MCP 服务，让 AI 助手查询监控数据 | Glances、Netdata、Pulse | 采用（第 5 期） |
| 7 | 拖拽式布局、不用 YAML | Homarr | 采用（第 2 期，自定义看板） |
| 8 | 桌面/锁屏小组件、强提醒推送、实时活动 | Datadog、KumaAlert | 采用（第 4 期） |
| 9 | 定期报告 | 群晖 Active Insight | 采用（第 5 期） |
| 10 | 设备端异常检测 | Netdata | 采用简化版（第 5 期） |
| 11 | 实时容器日志流 | Dozzle | 采用（第 2 期查看，不留存） |
| 12 | Docker 标签自动发现、第三方应用小组件 | Homepage | 不采用（不做导航门户） |
| 13 | 客户端时间线、新设备告警 | UniFi、NetAlertX | 暂不采用（超出运维监控定位） |
| 14 | 网页终端、文件管理、批量命令 | 哪吒、Komari | **明确不做**（安全风险） |

### 4.3 没有产品填好的空白（OmniViewPlus 的机会）

- **官方开源手机 App**：真推送、小组件、离线缓存。
- **软路由一等公民**：ipk/apk 包 + LuCI 页面 + 能在 128MB 内存 MIPS 设备上运行的采集端。
- **路由器感知**：WAN 延迟/丢包历史、多 WAN 状态。
- **闪存友好**：路由器上不落盘，历史全部存到中心。
- **安全的默认值**：不提供远程执行通道，避免被当作远控工具。
- **中文生态**：飞书、企业微信、钉钉、Server酱等渠道 + iStore、飞牛等平台。

## 5. 适合低资源设备的架构模式

- **采集端语言**：Go 可交叉编译到 mips/mipsle（`GOMIPS=softfloat`），Beszel 和哪吒已这样做；代价是 8–15MB 常驻内存和 10–20MB 二进制，`-ldflags="-s -w"` 和 UPX 可减小体积（UPX 可能触发杀毒误报并拖慢启动）。Rust/C 可做到 1–3MB，但开发成本更高。
- **复用路由器已有数据源**：ubus/rpcd（接口、Wi-Fi 客户端）、conntrack 记账、`/proc` 与 `/sys/class/hwmon`。遵守 24.10 起的 ACL，不用 `file.exec`。
- **边缘存储**：内存环形缓冲保存最近数据；不频繁写闪存。采用「瘦边缘、胖中心」：路由器只保留短时缓冲，中心保存长期历史。
- **中心存储**：SQLite（WAL）足够家庭和小团队规模；从第一天就规划降采样和保留期（Uptime Kuma 的教训）；避免依赖 MongoDB、InfluxDB、Redis。
- **传输**：采集端主动外连的长连接（适应 NAT）；紧凑编码；有人查看时加快上报、平时放慢；断线缓存补传；另暴露 Prometheus 端点。
- **手机端**：中心侧推送中继 + 给小组件用的摘要接口 + 只读范围令牌。

## 6. 平台打包调研

### 6.1 OpenWrt / ImmortalWrt / iStoreOS

- **包格式**：OpenWrt 25.12 起用 apk-tools v3（`.apk`）取代 opkg（`.ipk`）；24.10 及更早仍用 ipk。两种都要出。nFPM 生成的 apk 在 OpenWrt 25.12.6（apk-tools 3.0.5）上用 `--allow-untrusted` 可以安装（2026-12-13 实测，见第 9 节；此前「装不上」的判断不成立），但仍未验证签名、conffiles 与升级路径，所以 OpenWrt 包仍以 SDK 构建为准。iStoreOS 自 25.12（基于 OpenWrt 25.12.5）起使用 apk，详见第 9 节。
- **LuCI 应用结构**（纯 JS，不用 Lua）：`htdocs/luci-static/resources/view/<app>/*.js` 视图、`menu.d` 菜单、`acl.d` 权限，可选 ucode 的 rpcd 后端。
- **采集端包**：`/etc/config/<app>`（UCI 配置）、`/etc/init.d/<app>`（procd 脚本，带自动重启和配置变更重载）。
- **分发方式**：自建签名软件源（GitHub Pages）；GitHub Releases + 一键脚本；iStore 应用商店（需向 `linkease/istore-repo` 和 `linkease/openwrt-app-meta` 各提一个 PR）；官方软件源（慢）。
- **持续集成**：`openwrt/gh-action-sdk`，按架构和 SDK 版本做矩阵。Go 采集端可以先交叉编译，SDK 只负责打包。
- **目标架构**：x86_64、aarch64、arm（v7）、mipsel（MT7621）、mips（ath79）、riscv64。
- **硬件下限**：OpenWrt 推荐至少 16MB 闪存 / 128MB 内存。

### 6.2 NAS 及其他平台

| 平台 | 格式 | 约束 | 做法 |
|---|---|---|---|
| 群晖 DSM 7 | `.spk` | 第三方包只能以包用户身份运行，root 权限需要群晖签名 | 主路径用 Container Manager 项目；另出未签名 spk 供手动安装；需实测无 root 时能读到哪些指标 |
| 威联通 | `.qpkg` | 未签名应用需用户手动允许 | 先用 Container Station，qpkg 可选 |
| unRAID | Community Applications 模板 | 需要公开仓库和开源许可证 | 中心和采集端各一个模板 |
| TrueNAS SCALE | 应用目录（Compose） | 向社区目录提 PR | 先在文档中写「用 YAML 安装」，之后再提交 |
| 飞牛 fnOS | `.fpk` | 开发者证书签名后提交审核 | 基于 Docker 的 fpk |
| CasaOS / ZimaOS | 带 `x-casaos` 的 Compose | 官方商店提交流程 **[未核实]** | 先发布自有商店仓库 |
| Proxmox VE | community-scripts 脚本 | 新脚本要先提交到开发仓库 | 提交中心的 LXC 脚本 |
| Kubernetes | Helm chart + DaemonSet | 仅 k8s 用户需要 | 低优先级 |
| Linux 裸机 | 一键脚本 | 需要校验和与国内镜像选项 | 采集端主路径 |
| Windows / macOS | WinGet、Scoop、Homebrew | Windows 需要服务封装 | 参考 Beszel |

**经验**：成功的项目自己只维护三样东西——Docker 镜像、安装脚本、二进制；各小众平台由薄封装承载。所以采集端的配置方式（环境变量、命令行、单一配置文件）要让所有封装都保持很薄。

## 7. 手机端「液态玻璃」调研

- **iOS 26 原生**：SwiftUI 的 `.glassEffect`、`GlassEffectContainer`；用 Xcode 26 构建时，系统 `TabView` 和 `NavigationStack` 自动带玻璃效果。
- **安卓**：没有对等物。Material 3 Expressive 增加了动效和模糊；应用内可用 Haze（模糊）或 Kyant 的 Backdrop 库（带折射）。旧系统需要纯色回退。

| 技术路线 | iOS 真玻璃 | 说明 |
|---|---|---|
| **Expo / React Native**（已选定） | 是 | Expo Router 原生标签栏使用系统 UITabBar；`expo-glass-effect` 提供 `GlassView`，带可用性检测和模糊回退；`expo-widgets` 可用 React 写 iOS 小组件和实时活动。原生标签栏何时转为稳定版 **[未核实]**。 |
| Compose Multiplatform | 是（靠原生外壳） | 安卓体验最好，但互操作代码多，小组件仍需各端原生编写。 |
| Flutter | 尚无官方支持 | 目前只能用着色器近似。 |
| Capacitor / Tauri | 仅外框 | 内容仍是网页。 |
| PWA + CSS `backdrop-filter` | 否 | 只能模糊，不能折射；适合作为网页面板的视觉近似。 |

**推送**：iOS 绕不开 APNs，自托管的中心无法各自持有推送密钥，通行做法是项目方运营一个小型推送中继（内容最小化或端到端加密，用户可关闭）。同时内置 ntfy、Bark、Gotify、Webhook、Telegram 等渠道，让用户可以完全不经过中继。

**分发成本**：Apple 开发者账号 99 美元/年（个人开源项目不能减免）；Google Play 25 美元一次，个人新账号的每个新应用需要 12 名测试者连续 14 天封闭测试；同时在 GitHub Releases 提供 APK。F-Droid 收录细节 **[未核实]**。

## 8. 文档站与开源规范调研

| 工具 | 多语言 | 版本化 | 首页 | 状态 |
|---|---|---|---|---|
| **VitePress**（已选定） | 内置 | 无（需手动） | 内置首页布局，可用 Vue 组件自定义 | 1.6 稳定 |
| Astro Starlight | 内置 | 插件 | 最灵活 | 活跃 |
| Docusaurus | 最成熟 | 官方支持 | React 页面 | 3.10 |
| MkDocs Material | 插件 | mike | 有限 | 已进入维护模式，不建议新项目使用 |

选 VitePress 的理由：网页面板用 Vue，可复用组件和样式；监控类工具通常只维护「最新版」文档，不需要多版本。

**许可证**：Beszel、Uptime Kuma、Komari 用 MIT；Netdata 采集端 GPL-3.0 而界面闭源，受到批评。Apache-2.0（已选定）与 MIT 一样利于被应用商店和固件收录，并带明确的专利授权。

**发布自动化**：release-please（由约定式提交生成发布 PR 和更新日志）+ GoReleaser（交叉编译、deb/rpm/ipk、多架构镜像、校验和与签名）+ 单独的 OpenWrt SDK、NAS 包和手机端流水线。

## 9. 尚未核实的事项

- ~~iStoreOS 切换到 apk 的具体版本~~ **已核实（2026-12-13 复查，原结论 2026-12-10）**：iStoreOS 25.12（基于 OpenWrt 25.12.5，正式版 25.12.5-20260911）起使用 apk，24.10 及更早为 ipk；官方不支持保留配置从 24.10 升级到 25.12（讨论 3008 另给出备份、恢复出厂、只恢复配置、再保留配置升级的变通办法）。复查时没有发现更新的正式版。来源：<https://github.com/istoreos/istoreos/discussions/3034>、<https://github.com/istoreos/istoreos/discussions/3008>、<https://www.koolcenter.com/t/topic/28135>
- ~~nFPM 生成的 apk 能否在 OpenWrt 25.12 上安装~~ **已核实（2026-12-13），结论与此前第三方报告相反：能装**。实测：nFPM v2.49.2（`go run github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.49.2 pkg --packager apk`）生成的最小包，在 `openwrt/rootfs:x86_64-v25.12.6`（apk-tools 3.0.5）中 `apk add --allow-untrusted` 成功（退出码 0，`apk info -L` 列出文件，安装的脚本可运行）。此前引用的 <https://github.com/meow-rs/meow-rs/pull/713> 称会报 `v2 package format error`，本次未能复现，可能与 nFPM 或 apk-tools 的版本有关。限制：仅测了 x86_64 单文件包；没有测签名（未带 `--allow-untrusted` 时会因无签名被拒是预期行为）、conffiles、maintainer 脚本、升级与卸载。因此 OpenWrt 采集端包仍按计划用 SDK 构建（与 24.10 共用同一份 Makefile），nFPM 路线留作后备，计划 2 可据此重新评估。
- **OpenWrt 预编译二进制包的 Makefile 约定（2026-12-13 核实）**：同一份 Makefile 由 24.10 SDK 出 ipk、25.12 SDK 出 apk；版本号须为 `X.Y.Z`（apk 显示为 `X.Y.Z-rN`），预发布版本不出 OpenWrt 包；`STRIP:=:`、`RSTRIP:=:` 防止 `sstrip` 损坏已剥离的 Go 二进制（`include/package-pack.mk` 在打包前执行 `$(RSTRIP) $(IDIR_<包>)`，两个分支都有）；自定义 `Build/Prepare` 解开不带顶层目录的发布物，`Build/Compile` 为空；conffiles 中包内不存在的路径（如状态目录 `/etc/omniviewplus/`）会自动写进 `/lib/upgrade/keep.d/<包名>`，系统升级时整个目录被保留。已核对 openwrt-25.12 与 openwrt-24.10 两个分支的 `include/package-pack.mk`：keep.d 逻辑在两个分支都存在（`[ -f "$(IDIR)/$x" ] || keepfiles+=...`，写入 `lib/upgrade/keep.d/<包名>`），因此 Task 13 的 Makefile 不必显式安装 keep.d 文件；25.12 的 apk 分支另外生成 `lib/apk/packages/<包名>.conffiles_static`。来源：OpenWrt `include/package-pack.mk`（openwrt-25.12 与 openwrt-24.10 分支）、<https://github.com/vernette/beszel-agent-openwrt>（未重新查看）
- **OpenWrt 软件源与 LuCI 核实记录（2026-12-13，第 3 期计划 2 Task 1）**。凡写「已实测」的，都是在本机 Docker Desktop（WSL2）里用官方 `openwrt/*` 镜像按标签固定运行的结果；「文档核对」是读公开页面或源码；写「未实测」的写明原因。
  - **gh-action-sdk（文档核对）**：标签最新为 `v11`（另有 v10 至 v3），输入环境变量 `KEY_BUILD`、`PRIVATE_KEY`、`INDEX`、`PACKAGES`、`NO_REFRESH_CHECK`、`ARCH`、`CONTAINER`、`ARTIFACTS_DIR`、`FEED_DIR`、`BUILD_LOG` 与计划一致，没有破坏性变化。注意：默认 SDK 容器仓库是 `ghcr.io/openwrt/sdk`，镜像标签由 `ARCH` 拼成，该仓库自己的测试用 `x86_64-25.12.5` 这种**不带 `v`** 的写法。`FEED_DIR` 和 `ARTIFACTS_DIR` 由 `action.yml` 挂载为容器内 `/feed` 与 `/artifacts`，不是 `entrypoint.sh` 的变量。来源：<https://github.com/openwrt/gh-action-sdk>（`action.yml`、`entrypoint.sh`、`Dockerfile`、tags）
  - **签名密钥处理（文档核对，源码 `entrypoint.sh`）**：`KEY_BUILD` 被写成 SDK 根目录（`/builder`）下的 `key-build`，`PRIVATE_KEY` 写成 `private-key.pem`，任一存在都会设 `CONFIG_SIGNED_PACKAGES=y`；脚本不删除这两个文件，但最后只把 `bin/` 与 `logs/` 移到 `/artifacts`，所以密钥不会进入构建物，只留在一次性容器里（`docker run --rm`）。25.12 的 `package/Makefile` 在 `CONFIG_SIGNED_PACKAGES` 下用 `apk mkndx --sign private-key.pem` 签 `packages.adb`，因此 25.12 必须提供 `PRIVATE_KEY`；24.10 的 `Packages` 由 `usign -S -s key-build` 签名。多行机密在日志里是否逐行打码：未实测（需要 GitHub Actions）。来源：<https://raw.githubusercontent.com/openwrt/openwrt/openwrt-25.12/package/Makefile>、`openwrt-24.10` 同名文件
  - **SDK 镜像标签（已实测，`docker manifest inspect`）**：16 个架构与版本组合（24.10.8、25.12.6）在 `ghcr.io/openwrt/sdk` 和 Docker Hub `openwrt/sdk` 上都存在，**带 `v` 与不带 `v` 的标签都有**（共 64 次查询全部通过）。24.10 的 RISC-V 为 `riscv64_riscv64`，25.12 为 `riscv64_generic`，与计划一致。最新补丁版本：<https://downloads.openwrt.org/releases/> 上 24.10 为 24.10.8、25.12 为 25.12.6（2026-12-13 核对）。gh-action-sdk 的 `ARCH` 应写 `<架构>-<版本>`（不带 `v`，走默认的 ghcr.io 仓库），无需设 `CONTAINER`。第 1 期计划的本机测试脚本用的是 Docker Hub 的 `openwrt/sdk:<架构>-v<版本>`，两者是同一发行版本的不同标签写法；两个仓库的镜像内容是否逐字节相同：未实测。
  - **SDK 内的 usign 与指纹（已实测，`openwrt/sdk:x86_64-v24.10.8` 与 `x86_64-v25.12.6`）**：工作目录（`pwd`）是 `/builder`（用户 `buildbot`）；`staging_dir/host/bin/usign` 存在，是一个包装脚本（226 字节，通过 `ld-linux` 启动 `.usign.bin`）。`usign -G` 生成的公钥第二行 base64 解码后共 42 字节；`usign -F -p 公钥` 输出的 16 位十六进制，与 `sed -n 2p 公钥 | base64 -d | od -An -tx1 -j2 -N8 | tr -d ' \n'` 的结果**完全相同**（两个镜像各一次：`4875f3f7ad371a2e`、`192ac9d6250082dc`），无需倒序。24.10 的 SDK 里**没有** `staging_dir/host/bin/apk`；25.12 的 SDK 里有（apk-tools 3.0.5）。
  - **usign 指纹不是由公钥派生的（文档核对，源码）**：`usign` 的 `main.c` 在生成密钥时用 `fread` 从 `/dev/urandom` 读 8 字节写入 `skey.fingerprint`，再原样复制到公钥（`pkey.fingerprint`）；`-F` 只是把文件里的这 8 字节按 `%016PRIx64` 打印。因此指纹可被任何人在自己的公钥文件里随意填写，**不能用来固定公钥**，要固定公钥文件的 SHA-256（决定 P3-f）。来源：<https://github.com/openwrt/usign>（`main.c` 的 `generate()` 与 `fingerprint()`）
  - **rootfs 容器以 `/sbin/init` 启动（已实测，`openwrt/rootfs:x86_64-v24.10.8` 与 `x86_64-v25.12.6`）**：在 Dockerfile 里先 `rm -f /etc/rc.d/S*network /etc/rc.d/K*network /etc/rc.d/S*firewall /etc/rc.d/K*firewall`、`CMD ["/sbin/init"]`，用 `docker run -d --privileged` 启动，等 18 至 20 秒：`ubus call system board` 返回对应版本的 JSON；PID 1 是 procd，ubusd、rpcd、logd、uhttpd、dropbear 都在运行；`ubus list session` 存在。**补充（第 3 期计划 2 Task 9 实测）**：容器里 `/sbin/init` 还需要把 `/lib/preinit/00_preinit.conf` 里的 `pi_preinit_no_failsafe` 改成 `y`，否则 preinit 会为 failsafe 拉起 eth0，再清空其地址并关闭网卡（`preinit_ip_deconfig`），容器失去网络；上面只检查 ubus 与进程，没有碰到这一点。镜像里已预装：`/www/luci-static/resources`、`ucode`（`/usr/bin/ucode`）、`/usr/lib/ucode/fs.so`、`usign`、`jsonfilter`、`uclient-fetch`（`/usr/bin/wget` 是它的符号链接）、`ca-certificates.crt`，`/usr/share/rpcd/ucode/` 里有 LuCI 自带的 `luci` 插件。24.10.8：有 `opkg`（`/etc/opkg.conf` 默认含 `option check_signature`），没有 `apk`；25.12.6：有 `apk`、`apk --print-arch` 输出 `x86_64`，没有 `opkg` 命令（但有 `/etc/opkg/keys/` 目录）。两者 `DISTRIB_ARCH='x86_64'`；容器内核是宿主 WSL2 的 5.15，不影响结论。
  - **rpcd ucode 插件（已实测，两个版本的 rootfs 容器）**：把一个返回 `{ 'luci.ovpt': { status, version } }` 的 `.uc` 文件放进 `/usr/share/rpcd/ucode/`，`ucode -c -o /dev/null` 能通过；`/etc/init.d/rpcd restart` 后 `ubus list luci.ovpt` 出现该对象；`readfile()` 读不到文件时返回空，可据此返回 `{running:false}`；`fs.popen('/bin/echo hello','r')` 与 `p.read('all')` 可用（`version` 返回 `hello`）；状态文件写入后 `status` 返回解析后的 JSON。把插件文件设为 `chmod 666`（所有人可写）后，rpcd 不再加载它（`ubus call` 报 `Not found`），与「rpcd 跳过所有人可写的文件」一致，所以包里的文件权限必须是 0644。`loadfile` 在两个版本的 ucode 里类型都是 `function`。
  - **apk 读取 `repositories.d/*.list`（已实测，`openwrt/rootfs:x86_64-v25.12.6`）**：自建 `/etc/apk/repositories.d/ovp-check.list` 写入 `http://127.0.0.1:9/ovp-check/packages.adb` 后执行 `apk update`，输出里出现该地址（`WARNING: updating and opening http://127.0.0.1:9/ovp-check/packages.adb: unexpected end of file`），说明 apk 读了自建的 `.list` 文件；默认的 `customfeeds.list`、`distfeeds.list` 同在该目录，`/etc/apk/keys/` 里只有官方的 `openwrt-25.12.pem`，`/etc/apk/arch` 为 `x86_64`。未实测：用自己的密钥签名的 `packages.adb` 能否通过校验（需要先用 SDK 构建出索引，留给 Task 9 与 CI）。
  - **`uci commit` 的文件权限（已实测，`openwrt/rootfs:x86_64-v25.12.6`）**：`uci` 不能凭空创建 `/etc/config/<名称>`（`uci set` 报 `Entry not found`），要先 `touch`。`uci commit` 保留已存在文件的权限：umask 022 下 `touch` 得到 0644，提交后仍为 0644（令牌会所有用户可读）；umask 077 或事先 `chmod 600` 的文件提交后仍为 0600。结论：创建配置文件时必须先设 umask 077 或事后 `chmod 600`，不能依赖 `uci commit`。`uci -q batch` 经标准输入写入带空格的值（`'a b'`）可用。
  - **luci.mk 与 LuCI JS（文档核对）**：`luci.mk`（openwrt-25.12）自动生成 `luci-i18n-<基本名>-<语言>` 包，用 `po2lmo` 编译 `po/` 下的翻译；`ucode/` 目录装到 `/usr/share/ucode/luci`（不是 rpcd 插件目录，rpcd 插件要放在包的 `root/usr/share/rpcd/ucode/`）；包的安装后脚本会执行 `/etc/init.d/rpcd reload`。`form.js`（openwrt-25.12 与 24.10）有 `MultiValue`、`Flag`、`DynamicList`、`ListValue`、`NamedSection`、`DummyValue`；`poll.add` 的间隔单位是秒（`luci.js` 文档：The poll interval in seconds）；`rpc.declare` 支持 `expect` 与 `filter`。SDK 里不先构建 `luci-base` 时有没有 `po2lmo`：未实测（需要 SDK 构建，留给 CI）。来源：<https://raw.githubusercontent.com/openwrt/luci/openwrt-25.12/luci.mk>、<https://github.com/openwrt/luci>
  - **iStore 上架（文档核对，两个 README 2026-12-13 读取）**：`linkease/openwrt-app-meta`（分支 `main`，经 fork 与临时分支提交 PR）的 `applications/app-meta-*/` 含 `Makefile`、`logo.png`（只支持 PNG、不超过 256x256、不超过 50 KB）与可选 `config.sh`；`Makefile` 变量有 `META_TITLE`、`META_DESCRIPTION`、`META_AUTHOR`、`META_DEPENDS`（第一个应是主包）、`META_ARCH`（取值 `x86_64`、`x86`、`aarch64`、`arm`，与架构无关可不写）、`PKG_VERSION`、`PKG_RELEASE`（必须是数字）、`META_WEBSITE`、`META_TUTORIAL`、`META_AUTOCONF`、`META_UCI`，另有 `.en` 后缀的英文标题与描述；README **没有** `META_TAGS`，计划里写它的地方要去掉。`linkease/istore-repo` 的 PR 目标分支是 `pending`（`main` 受保护），ipk 放 `bin/packages/<架构>/`、apk 放 `bin/apks/<架构>/`，文件名必须带版本号且不得重名，只收 aarch64 与 x86_64（aarch64 的 ipk 用 `aarch64_cortex-a53`、apk 用 `aarch64_generic`），开源软件须在 PR 里给出仓库地址，不得提交 OpenWrt 官方仓库已有的包。iStoreOS 25.12 起用 apk、不支持保留配置从 24.10 升级：沿用上一条的结论（2026-12-13 复查，未发现更新的正式版）。
  - **GitHub 平台行为（文档核对）**：发布后的不可变 release 里资产「不能修改或删除」，文档推荐先建草稿、传完全部资产再发布；是否允许向已发布的不可变 release 追加新资产，文档没有明说，按「不允许」处理，与决定 P3-e（在草稿阶段上传）一致。`GITHUB_TOKEN` 触发的事件不会产生新的工作流运行，例外是 `workflow_dispatch` 与 `repository_dispatch`；`workflow_run` 只在工作流文件位于默认分支时触发。标签推送触发的上游运行里 `workflow_run.head_branch` 是否为标签名、PAT 创建的标签能否触发 `workflow_run`：文档页没有写明，未实测（需要 GitHub Actions），如果采用 P3-e 的方案（OpenWrt 作业放进 `release.yml`）就不依赖它。工作流构建物下载需要仓库读权限（公开仓库是否允许匿名下载没有写明；API 下载需要登录），默认保留 90 天。GitHub Pages：站点不超过 1 GB，软带宽 100 GB/月，部署超过 10 分钟超时；16 个架构的软件源体积是否在限额内：未实测（需要真实构建）。`gh` 2.95.0 的命令行：`gh release list --exclude-drafts --exclude-pre-releases --json`、`gh release download --pattern --dir --clobber`、`gh release upload --clobber`（先删除再上传同名资产）、`gh workflow run` 都存在。
  - **未实测**：（1）23.05 与 ImmortalWrt 能否用 24.10 的包（依赖名、`rpcd-mod-ucode` 是否存在）：没有对应镜像也没有真机，且 openwrt.org 的发布说明页被反爬虫拦截（Anubis），文档核对不成；（2）iStoreOS 保留配置升级时是否保留软件包：需要真机；（3）上述 GitHub Actions 行为与多行机密打码：需要在 GitHub 上运行；（4）MIPS、ARMv7 上的内存与闪存占用：需要真机，取第 1 期的实测值。
- 哪吒当前许可证及其变更历史
- Expo 原生标签栏转为稳定版的时间
- F-Droid 对 FCM 的收录政策细节
- CasaOS 官方商店的提交流程（2026-12-13 已查到：向 `IceWhaleTech/CasaOS-AppStore` 提 PR，见下文「NAS 打包核实记录」；尚未提交）
- 群晖 spk 在非 root 下能读取的指标范围（2026-12-13 已草拟清单，见下文「NAS 打包核实记录」；仍待真机测量）
- 文中各产品的内存占用数字（多来自博客）

### NAS 打包核实记录（第 3 期计划 3）

- **群晖 DSM 7**（2026-12-13 核实，读官方页面，无真机）：spk 成员中「必需」的是 `INFO`、`package.tgz`、`scripts`、`conf`、`PACKAGE_ICON.PNG`、`PACKAGE_ICON_256.PNG`，`WIZARD_UIFILES`、`LICENSE` 为可选；官方介绍页没有写 spk 外层本身的格式（不压缩的 tar 来自 SynoCommunity 等第三方，未在官方页面核实）。`INFO` 的必需字段为 `package`、`version`、`os_min_ver`、`description`、`arch`、`maintainer`；DSM 7 的 `os_min_ver` 至少 `7.0-40000`；`version` 格式为「功能号-构建号」（如 `1.2.3-0001`），各段须为数字，所以 `0.5.0-rc.1` 这类预发布版本号不能直接用；`arch` 默认 `noarch`，取值见附录 A，官方建议不要把多个平台的二进制打进同一个 spk。`conf/privilege` 的 `run-as` 在官方页面上可写 `package` 或 `root`；权限机制概述页说 DSM 7.0 强制套件降低权限、以普通用户运行。「第三方套件要以 root 运行须经群晖签名或审核」官方页面没有明说，仍以第三方来源为准。签名页（toolkit/sign_package，标题注明仅 DSM 6.X）写明签名机制在 DSM 7.0 之后已废弃。FHS 页：`/var/packages/<包名>/var`、`etc`、`home` 在卸载和升级时都保留，`tmp`、`target` 会被删除。Container Manager「项目」帮助页：新建项目时填项目名、路径（项目工作目录），来源可「上传 docker-compose.yml」或在编辑器里写；「清理」对应 `docker-compose down`，页面写「删除容器、网络、卷和映像」，这句话与 Compose 自己对 `down` 的说明相同，而 `docker compose down` 不加 `--volumes` 时不删除命名卷，所以「清理」后命名卷（服务端数据、采集端设备令牌）是否保留未核实；「删除」会删除项目的全部容器和数据。帮助页没有提项目文件夹里的 `.env` 是否被读取（Compose 本身会读项目目录里的 `.env`）。以上三点（清理是否删卷、`.env`、手动安装未签名套件时要把信任级别设为「任何发行者」）都以第 3 期计划 3 任务 12 的真机结果为准。来源：help.synology.com/developer-guide（synology_package/introduction、synology_package/INFO_necessary_fields、privilege/preface、privilege/privilege_config、integrate_dsm/fhs、toolkit/sign_package）、kb.synology.com/en-global/DSM/help/ContainerManager/docker_project。
- **群晖 Container Manager 项目文件的容器模型（2026-12-13，第 3 期计划 3 任务 2）**：按决定 P3-g 与 `deploy/docker-compose.yml` 一致：采集端以用户 10001、非特权运行，挂载 `/proc`、`/sys`、`/`（只读，`/` 带 `rslave`）并设 `HOST_ROOT=/host/root`；Docker 套接字和 `group_add` 默认注释掉，附 D4 警告。`packaging/synology/compose/{hub,agent}.yaml` 已用 `docker:29.7.2-cli`（Docker Compose v5.5.0，按摘要固定）的 `docker compose config` 校验通过；未设 `OVP_HUB` 时 Compose 报错并给出提示。真机上未验证：DSM 的 `/` 是否为 shared 挂载（`rslave` 需要），以及 `docker.sock` 的属组（决定 `DOCKER_GID`，常见为 0）。
- **群晖 spk 在套件用户下能读取的指标（2026-12-13 草拟，第 3 期计划 3 任务 3；未在真机上测量）**：套件以 `run-as: package` 运行。预计可用：CPU、内存、负载、网络、磁盘 I/O、各存储空间的磁盘用量（statfs）、温度（hwmon 对普通用户可读时）、md 阵列（`/proc/mdstat`）、失败的 systemd 单元（`systemctl list-units` 不需要特权）、进程（其他用户进程的部分字段可能缺失）、探测。不可用：SMART（需要直接访问设备）、容器（需要 `docker.sock`）、btrfs 存储池用量（`btrfs filesystem usage` 需要 CAP_SYS_ADMIN）、GPU（DSM 上没有 `nvidia-smi`）。DSM 与 QTS 都不会重启退出的采集端。以 root 运行 `ovp-agent diagnose` 时会拒绝不属于 root 的套件程序（预检 A13），所以测量时不能对套件程序加 `--force`，要用从发布物核对过的、属于 root 的副本。以第 3 期计划 3 任务 12 的真机结果为准，结果写进 `site/guide/install-synology.md` 的已知限制。
- **威联通**（2026-12 核实；QDK 2.5.4 与两个 deb 摘要取自计划，未在实施时下载核对（决定 P3-j），首次 CI 运行时核实）：QNAP 未发布 QDK 的 Docker 镜像，官方的 Ubuntu 安装方式是 GitHub Releases 上的 deb（v2.5.4，amd64/arm64）；本项目在固定摘要的 Ubuntu 容器中安装该 deb，以 root 在 `--network none` 的容器里执行 `qbuild`（决定 P3-x），产出 `x86_64` 与 `arm_64` 两个 qpkg。QTS 以 root 运行应用的服务脚本，所以 QPKG 安装时把安装目录交给 0:0 并去掉组与其他用户的写权限，服务脚本在属主或权限不对时拒绝启动（失败即关闭）。未签名应用需在 App Center 的设置中允许安装没有有效数字签名的应用程序（「QTS 5.0.1 起固件更新后默认关闭」取自计划，未核实）。Container Station 3 的「应用程序」直接接受 Docker Compose YAML；它能否从变量或 `.env` 取值未核实。真机待核实：QTS busybox `find` 是否支持 `-user`、`-perm -NNNN`、`-type l`、`-exec … +`，`chown -h`，QDK 的 `CMD_CHOWN` 是否为单一路径，`qbuild` 是否遵循 `TAR_OPTIONS`，安装目录 `ls -ln` 的属主，QDK 头部是否记录构建日期（是否可复现），QTS 在安装后写入的文件会不会让启动检查拒绝启动，安装目录各级父目录的 `ls -ld`。来源：github.com/qnap-dev/QDK（README、docs/QDK-Developer-Guide.md）、qnap.com 的数字签名 FAQ 与 Container Station 3 教程。
- **飞牛 fnOS**（2026-12 核实；fnpack 未下载运行，目录结构、manifest 键、`TRIM_*` 变量、`--nosign` 均未核实（决定 P3-j）；`fnpack.sha256` 为全零占位，维护者记录真实校验和之前发布中没有 fpk）：fnpack 1.3.4 可在 Linux、Windows、macOS 上运行，`fnpack create <名> --template docker` 生成 Docker 应用骨架（`manifest`、`config/privilege`、`config/resource`、`cmd/`、`wizard/`、`app/docker/docker-compose.yaml`、图标）；`config/resource` 用 `docker-project` 声明 Compose 项目，Compose 中可用 `TRIM_SERVICE_PORT`、`TRIM_PKGVAR` 等变量。正式签名需在飞牛开发者中心申请证书（可选的维护者事项，决定 P3-i），`fnpack build --nosign` 的包只用于本地调试、不能提交上架。向导值以环境变量形式提供给生命周期脚本；是否也参与 Compose 变量替换文档未写明，本项目由安装脚本写入环境文件 `agent.env`（0600）再由 Compose 的 `env_file` 读取。`env_file` 中的值用单引号写入，已用 `docker:29.7.2-cli`（按摘要固定）实测按字面读取：`$HOME`、`${X:-y}`、`#1`、`"q"` 都原样保留。未签名包能否在应用中心界面手动安装以第 3 期计划 3 任务 12 的真机结果为准。来源：developer.fnnas.com（cli/fnpack、examples/docker、core-concepts 下的 manifest、framework、environment-variables、wizard、resource、app-entry、icon，quick-started/app-signing）。
- **unRAID（2026-12-13 核实，读源码与官方页面，无真机）**：
  - CA 现在通过 ca.unraid.net/submit 网页提交：Validate → Scan → 审核。要求：公开 GitHub 仓库，根目录有 OSI 许可证；每个应用一个 XML，放在 `templates/` 下；根目录 `ca_profile.xml` 的 `<Profile>` 非空；账号须开 2FA。
  - dockerMan 的 Path 访问模式只接受 `rw`/`ro` 及其 `,slave`/`,shared` 变体，其他值静默改成 `rw`。所以模板把 `/` 挂成 `ro`；`ro,slave` 要求 `/` 在 dockerd 的挂载命名空间里是 shared/slave，而 Unraid 只把 `/mnt` 设为 rshared，是否可行未核实。按决定 P3-y，`/mnt` 另以 `ro,slave` 挂到 `/host/root/mnt`，之后挂载的磁盘也能看到。
  - 采集端以镜像用户 10001 运行，状态放在命名卷 `omniviewplus-agent-state`（dockerMan 把非路径的主机值原样交给 `docker run -v`）；不用 99:100，因为 UID 99 与 SMB 来宾和大多数容器共用，加上 `--pid=host` 就能读取并向它们的进程发信号。服务端仍用 `--user 99:100`：新 appdata 目录在 Apply 时由 dockerMan 建为 99:100，权限 0777 减去 umask。
  - 采集端持有启动时已挂载的每个文件系统的副本：卸载 Unassigned Devices 磁盘或远程共享、`cryptsetup close`、导出存储池可能报「busy」，或界面显示已卸载而内核仍占用；应先停止采集端。之后经 slave 传播进入容器的挂载保留宿主机的挂载选项，只要文件权限允许用户 10001，在容器里很可能可写。
  - `TemplateURL` 不会用来刷新已安装的模板，副本须随主仓库更新。
  - 真机待核实：appdata 99:100、`/` 视图是否包括阵列和存储池、`/mnt` 的 slave 挂载、之后挂载的磁盘是否可写、「busy」的表现、dockerMan 是否留下名为 `omniviewplus-agent-state` 的空目录。
- **CasaOS / ZimaOS（2026-12-13 核实）**：
  - 商店改为 v2 协议：源文件为 `store-config.json`、`supported-languages.json`（字符串数组）和 `Apps/<应用>/docker-compose.yml`。
  - `x-casaos` 必需 `id`（反向域名）、`main`（服务名）、`icon`、`title`、`category`、`version`；有网页时还要 `port_map`（字符串）与 `index`。类别固定 9 个。服务级 `x-casaos` 是旧写法，v2 构建会去掉。
  - 由 `IceWhaleTech/build-appstore-action`（v1.1.3 = c9bb47f…）生成静态 `store.json`，构建时检查镜像架构。ZimaOS 按地址导入；本项目的商店地址为 `https://tsix2019.github.io/omniviewplus/casaos/store.json`，随每个正式版构建并由官网提供。
  - CasaOS 0.4.x 只支持 zip 地址（v1），能否读 v2 未确认。
  - 文档对命名卷、特权、host 网络、docker.sock 没有规定。官方商店的提交方式是向 `IceWhaleTech/CasaOS-AppStore` 提 PR（见其 `CONTRIBUTING.md`），属维护者手动步骤，尚未提交。
- **TrueNAS（2026-12-13 核实）**：
  - Install via YAML 入口：Apps → Discover → ⋮。中间件用 `docker compose -f <文件> -p ix-<应用> up` 运行，没有 `.env`、不指定项目目录，所以不做 `${…}` 替换：`${VAR}` 变成空值，`${VAR:?}` 导致安装失败。论坛上的功能请求尚未实现。因此 `packaging/truenas/yaml/agent.yaml` 留空值，由用户粘贴前填写。
  - 社区目录库最新为 2.3.23。`RESTRICTED_IN` 禁止挂载 `/` 与 `/mnt` 本身，`/proc`、`/sys` 可以只读挂载。所以目录版采集端没有 `HOST_ROOT`，按决定 P3-y 以 `OVP_COLLECTORS=all,-disk` 运行，完全不上报磁盘用量（磁盘 I/O 仍上报）。
  - 检测到但未声明的风险会报错。
  - `item.yaml`、`templates/library`，以及 `app.yaml` 中的 `lib_version_hash`、`capabilities`、`run_as_context`、`risks` 由工具生成。
  - 来源：github.com/truenas/apps、github.com/truenas/middleware（plugins/apps/compose_utils.py）、apps.truenas.com、forums.truenas.com/t/31134。
- **只读绑定挂载的递归性（2026-12-13 核实，Docker 官方文档）**：只读绑定挂载对其下的子挂载也只读（递归只读）需要 Linux 5.12 及更新内核；更旧的内核上「submounts are automatically mounted as read-write by default」（docs.docker.com/engine/storage/bind-mounts）。Docker Engine 25.0.0 起才支持递归只读，并把只读绑定挂载默认改为递归只读（docs.docker.com/engine/release-notes/25.0）。所以在内核早于 5.12 或引擎早于 25.0 的 NAS 上，`/:/host/root:ro,rslave` 下已挂载的数据卷从一开始就在采集端容器里可写（只要权限或 ACL 允许 UID 10001）；DSM 7.x 常见 4.4 或 5.10 内核，许多 QTS 5 机型也早于 5.12（按机型未核实）。第 3 期计划 3 任务 12 的逐台清单须加入：`uname -r`；`docker version`（服务端引擎版本）；在采集端容器里以 UID 10001 做写入测试，例如 `docker exec ovp-agent touch /host/root/volume1/ovp-write-test`（群晖；威联通用 `/host/root/share/CACHEDEV1_DATA`，unRAID 用 `/host/root/mnt/user`，飞牛与 CasaOS 换成各自的数据卷与容器名 `omniviewplus-agent`），记录结果后在宿主机上删除测试文件。另加：群晖 `.env` 所在共享文件夹的 ACL 是否让其他用户能读到该文件；飞牛停止并启动应用是否会新建容器（`env_file` 只在创建时读取）。
- **官网平台页的写法（2026-12-13，第 3 期计划 3 任务 10）**：六个 NAS 页面一律标「未验证」。群晖页提醒用「停止」而不是「清理」（清理是否删除命名卷未核实），采集端容器的 `.env` 以 0600 权限写入且令牌不出现在命令行上；Container Manager 是否读取 `.env`、DSM 上的 `rslave`、`docker.sock` 的属组列为待核实。面板文字统一为：「添加设备」给出一次性的设备令牌，「新建注册令牌」是另一个按钮。

### Proxmox、Helm 与包管理器核实记录（第 3 期计划 4）

- **Proxmox VE（2026-12-13，第 3 期计划 4 任务 1；没有连接真实节点，也没有访问社区仓库）**：
  - 按决定 P3-m 分成两份。本仓库的 `packaging/proxmox/omniviewplus-lxc.sh` 不依赖社区引擎，也不下载或运行其他脚本：先用 OpenSSL 校验 `SHA256SUMS.sig`（Ed25519，公钥和自检向量与 `install-hub.sh` 相同，拒绝全零占位公钥，没有回退），再核对压缩包的 SHA-256，之后才执行 `pct create`。脚本只从标签地址下载运行（如 `…/v0.5.0/packaging/proxmox/omniviewplus-lxc.sh`），不用 `main`。
  - 容器是非特权的 Debian 13，带 `nesting=1`（服务单元的 systemd 沙箱需要），默认 1 核、512 MB 内存、4 GB 磁盘，目录布局与 `install-hub.sh` 相同。按决定 P3-z，容器中的服务端是二进制安装，不设 `OVP_INSTALL_TYPE`，用签名自升级。
  - `packaging/proxmox/community/` 是准备提交给 community-scripts 的副本，遵循社区引擎的约定：`fetch_and_deploy_gh_release`、不校验签名、引擎取自 `main`、安装类型为 `package`、用 `update` 升级。脚本第 2 行指向 `community-scripts/DevScripts/main`（开发仓库原名 `ProxmoxVED`）。两份的差异见 `packaging/proxmox/SUBMITTING.md`。
  - 未核实：与社区现行模板的比对（预检 D1）没有做，列为 `SUBMITTING.md` 中提交前的第一步。计划中关于社区引擎的说法（支持 PVE 8.0–8.9 与 9.0–9.2、收录门槛、容器内 `update` 先查询 community-scripts.org）都没有核实；本仓库的脚本不用该引擎，所以平台页没有写这个版本范围。`pct`、`pveam`、`pvesm` 的命令形式与输出列，PVE 8 和 arm64 移植版上是否提供 `debian-13-standard` 模板，以及加固的 `ovp-hub.service` 能否在带 `nesting=1` 的非特权容器中启动，都要在真机上确认。
- **Helm chart（2026-12-13，任务 2、3；在 Docker 中用固定版本的 helm 4.3.3、3.19.0 和 kubeconform v0.8.0 实测渲染，没有在集群上安装）**：
  - `helm lint --strict` 与 `helm template` 在 Helm 4.3.3 和 3.19.0 下都通过，kubeconform 校验无错误。chart 以 OCI 制品发布到 `ghcr.io/tsix2019/charts/omniviewplus`（规格第 5 节），打包用 `helm package --version X --app-version X`。平台页要求 Helm 3.8 或更新版本，因为 chart 以 OCI 制品分发。
  - 采集端 DaemonSet 要用 hostNetwork、hostPID 和 hostPath，所以命名空间须允许 Pod 安全标准的 `privileged` 级别，但没有一个容器是特权容器。kubelet 以 root、0755 创建 hostPath 目录，`fsGroup` 对 hostPath 不生效，所以由一个只带 `CHOWN` 能力的 init 容器接管这个空目录。状态目录按决定 P3-n 用 `/var/lib/ovp-agent-k8s`，避免与节点上的原生安装共用设备身份。
  - ICMP 探测能否工作取决于节点的 `net.ipv4.ping_group_range`；chart 不添加 `NET_RAW`。
  - StatefulSet 的 `volumeClaimTemplates` 不能修改，`helm upgrade` 改卷大小、StorageClass 或已有卷会失败。`--reuse-values` 重放已安装版本的取值、忽略新 chart 的默认值，所以文档改用 `-f ovp-values.yaml`。
  - `kubectl create secret generic --from-env-file` 写入的令牌不带结尾换行（kubectl v1.36.1 `--dry-run=client` 实测）；`--from-file=…=/dev/stdin` 在 Windows 上失败。
  - 未核实（需要集群）：只读根文件系统下的服务端、kubelet 创建的 hostPath 上的 chown、经 `HostToContainer` 传播挂载时 `HOST_ROOT` 下的指标、`ClusterFirstWithHostNet` 能否解析服务端的 Service。
- **包管理器（2026-12-13，任务 6；用按摘要固定的 GoReleaser v2.20.6 镜像离线跑快照构建实测）**：
  - 按决定 P3-l，`homebrew_casks`、`scoops`、`winget` 三段都设 `skip_upload: true`，只在 `dist/` 中生成清单，任何模板都不读取令牌；推送由正式发布之后单独的 `packages` 作业完成，跳过预发布。
  - `goreleaser jsonschema`：用到的键都存在，各段都是 `additionalProperties: false`；`winget` 必须填 `publisher`、`repository`、`short_description`、`license`，不上传也要填 `repository`。弃用项：`hooks.*.install` 改为 `install_steps`（v2.19 起），`binary` 改为 `binaries`。Homebrew cask 没有许可证字段。
  - 生成的 cask 有 4 个 `sha256`（macOS 与 Linux 各 arm、intel）。去隔离属性的钩子按 GoReleaser 文档写作 `{{ .StagedPath }}` 加 `run`，渲染为 `postflight_steps` 中的 `"{{staged_path}}/ovp-agent"`。Scoop 清单含 Windows `64bit` 与 `arm64` 两个 zip。WinGet 生成 3 个文件（清单版本 1.28.0），`InstallerType: zip`、`NestedInstallerType: portable`、`PortableCommandAlias: ovp-agent`。
  - 清单不是发布附件，也不进 `SHA256SUMS`：GoReleaser v2.20.6 源码中，上传和校验和都只取 `ReleaseUploadableTypes()`，其中没有 cask、Scoop 和 WinGet 类型。实测 `SHA256SUMS` 仍为 28 行，11 个未压缩的采集端二进制与改动前逐字节一致。
  - 压缩包不能逐字节复现（文件 mtime 和 gzip、zip 头每次都不同），重跑发布作业会得到哈希不同的压缩包，所以 `packages` 作业推送前用验签后的 `SHA256SUMS` 核对清单中的哈希。
  - Homebrew 的 Caskroom 属于普通用户，root 预检会拒绝用它注册服务。按决定 P3-k，Homebrew 只提供命令行工具，服务用 `install.sh` 安装；只有 Windows（Scoop、WinGet）写包管理器标记。计划中「`zap :not_required` 需要 Homebrew 7.0.11」的说法可疑（预检 D3），已从文档中删去。
  - 未核实（需要真机或账号）：Homebrew 是否替换 `{{staged_path}}`，`postflight_steps` 与 `zap :not_required` 在现行 Homebrew 上是否可用，Linux 上能否安装 cask；WinGet 清单能否通过 `winget-pkgs` 的校验，`--scope machine` 时便携包的路径；Scoop `--global` 是否装到 `%ProgramData%\scoop\apps`。
- **官网平台页的写法（2026-12-13，第 3 期计划 4 任务 8–10）**：Proxmox VE、Kubernetes、包管理器三个页面一律标「未验证」，写明「自 v0.5.0 起提供」。安装总览页的支持矩阵链接全部安装页面，并照抄各页的验证状态；`check-docs` 第 7 项检查保证每个平台页都在两种语言的总览页和侧边栏「安装」分组中出现。

## 10. 来源

**多节点监控**
- Beszel：https://github.com/henrygd/beszel · https://beszel.dev/guide/what-is-beszel · https://beszel.dev/guide/agent-installation · https://github.com/vernette/beszel-agent-openwrt
- 哪吒：https://github.com/nezhahq/nezha · https://nezha.wiki/en_US/guide/architecture.html · https://www.ontinue.com/resource/nezha-the-monitoring-tool-thats-also-a-perfect-rat/ · https://lolrmm.io/tools/nezha/
- Komari：https://github.com/komari-monitor/komari · https://www.komari.wiki/dev/agent · https://www.huntress.com/blog/komari-c2-agent-abuse
- ServerStatus-Rust：https://github.com/zdz/ServerStatus-Rust
- Pulse：https://github.com/rcourtman/Pulse
- Checkmate：https://github.com/bluewave-labs/Checkmate
- Netdata：https://github.com/netdata/netdata · https://isitreallyfoss.com/projects/netdata/ · https://learn.netdata.cloud/docs/netdata-ai/anomaly-detection/ml-configuration
- Glances：https://github.com/nicolargo/glances

**探测与状态页**
- Uptime Kuma：https://github.com/louislam/uptime-kuma · https://www.heise.de/en/news/Uptime-Kuma-2-0-Monitoring-tool-now-with-MariaDB-support-10793657.html · https://kumaalert.app/
- Gatus：https://github.com/TwiN/gatus

**导航面板**
- Homepage：https://github.com/gethomepage/homepage
- Homarr：https://github.com/homarr-labs/homarr
- Dashy：https://github.com/Lissy93/dashy
- Glance：https://github.com/glanceapp/glance
- Dashdot：https://github.com/MauriceNino/dashdot

**容器、存储、日志**
- Scrutiny：https://github.com/AnalogJ/scrutiny
- Dozzle：https://github.com/amir20/dozzle
- cAdvisor：https://github.com/google/cadvisor/issues/2045

**路由器与网络**
- https://openwrt.org/docs/guide-user/luci/luci_app_statistics
- https://github.com/jow-/nlbwmon
- https://humdi.net/vnstat/
- https://github.com/openwrt/packages/tree/master/utils/prometheus-node-exporter-lua
- https://www.ntop.org/products/traffic-analysis/ntopng/
- https://docs.netalertx.com/FEATURES/
- https://github.com/cogwheel0/luci-mobile · https://github.com/nightcodex7/yala

**OpenWrt 打包**
- https://openwrt.org/docs/guide-user/additional-software/apk
- https://www.helpnetsecurity.com/2026/03/09/openwrt-25-12-0-released/
- https://openwrt.org/supported_devices/864_warning
- https://github.com/openwrt/gh-action-sdk
- https://github.com/opengnb/luci-app-opengnb
- https://zhanzat.github.io/luci-js-cookbook/
- https://github.com/linkease/istore-repo · https://github.com/linkease/openwrt-app-meta/pull/702
- https://github.com/mineextremely/openwrt-feed

**NAS 及其他平台**
- https://help.synology.com/developer-guide/privilege/preface.html
- https://github.com/SynoCommunity/spksrc
- https://github.com/qnap-dev/containerized-qpkg
- https://ca.unraid.net/submit/new
- https://github.com/truenas/apps/blob/master/CONTRIBUTIONS.md
- https://github.com/ckcoding/fnnas-docs/blob/main/ALL_DOCS.md
- https://www.zimaspace.com/docs/developer/app-store-compose-x-casaos
- https://github.com/community-scripts/ProxmoxVE/blob/main/CONTRIBUTING.md

**手机端**
- https://github.com/conorluddy/LiquidGlassReference
- https://developer.apple.com/documentation/swiftui/glasseffectcontainer
- https://docs.expo.dev/router/advanced/native-tabs
- https://expo.dev/blog/ios-widgets-and-live-activities-in-expo
- https://kotlinlang.org/docs/multiplatform/ios-liquid-glass.html
- https://github.com/Kyant0/AndroidLiquidGlass
- https://github.com/flutter/flutter/issues/170310
- https://docs.ntfy.sh/config/
- https://docs.fastlane.tools/app-store-connect-api/
- https://github.com/lollipopkit/flutter_server_box
- https://docs.datadoghq.com/mobile/widgets/

**文档站与发布**
- https://github.com/vuejs/vitepress/discussions/5072
- https://squidfunk.github.io/mkdocs-material/changelog/
- https://goreleaser.com/customization/package/dockers_v2/
