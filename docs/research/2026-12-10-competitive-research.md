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
- 哪吒当前许可证及其变更历史
- Expo 原生标签栏转为稳定版的时间
- F-Droid 对 FCM 的收录政策细节
- CasaOS 官方商店的提交流程
- 群晖 spk 在非 root 下能读取的指标范围
- 文中各产品的内存占用数字（多来自博客）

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
