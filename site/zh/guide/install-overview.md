# 安装总览

OmniViewPlus 有两个程序。**服务端**（`ovp-hub`）是带网页面板的中心服务，只需要一个；**采集端**（`ovp-agent`）运行在每一台要监控的机器上。两者可以用不同的方式安装，例如服务端用 Docker 跑在 NAS 上，采集端用各台路由器或服务器自己的软件包安装。

拿不准时，从[快速开始](/zh/guide/quick-start)入手：服务端用 Docker，采集端用安装脚本。

## 支持矩阵

| 平台 | 服务端 | 采集端 | 方式 | 由谁升级 | 状态 | 页面 |
|---|---|---|---|---|---|---|
| 任何装有 Docker 的 Linux 主机 | 支持 | 支持 | 容器镜像 | 换新镜像 | 仅自动化测试，见[已测试的平台](/zh/guide/install-script#已测试的平台) | [Docker 安装](/zh/guide/install-docker) |
| Linux、macOS、Windows | 支持（Linux 服务） | 支持 | 安装脚本与二进制 | 程序自行替换 | systemd：仅自动化测试；其他服务管理器：未验证，见[已测试的平台](/zh/guide/install-script#已测试的平台) | [脚本安装](/zh/guide/install-script) |
| OpenWrt、ImmortalWrt、iStoreOS | 不支持 | 支持 | 签名软件源中的 `omniviewplus-agent` 与 `luci-app-omniviewplus` 包；二进制作为后备 | 路由器的包管理器 | 未验证 | [OpenWrt](/zh/guide/install-openwrt) |
| 群晖 DSM 7 | 支持（容器） | 支持 | Container Manager 项目；采集端另有未签名套件 | 换新镜像或新套件 | 未验证 | [群晖](/zh/guide/install-synology) |
| 威联通 | 支持（容器） | 支持 | Container Station；采集端另有应用（QPKG） | 换新镜像或新应用 | 未验证 | [威联通](/zh/guide/install-qnap) |
| 飞牛 fnOS | 支持 | 支持 | 未签名的 fnOS 应用包，启动 Docker 镜像，手动安装 | 手动安装新的应用包 | 未验证 | [飞牛 fnOS](/zh/guide/install-fnos) |
| unRAID（`amd64`） | 支持 | 支持 | 容器模板，作为用户模板添加 | unRAID 的 Docker 页面 | 未验证 | [unRAID](/zh/guide/install-unraid) |
| CasaOS、ZimaOS | 支持 | 支持 | OmniViewPlus 应用商店中的应用 | 在商店中更新应用 | 未验证 | [CasaOS 与 ZimaOS](/zh/guide/install-casaos) |
| TrueNAS SCALE 24.10 或更新版本 | 支持 | 支持 | 用 Install via YAML 安装的自定义应用 | 在应用中换新镜像标签 | 未验证 | [TrueNAS SCALE](/zh/guide/install-truenas) |
| Proxmox VE | 支持（LXC 容器） | 支持（宿主机上用安装脚本） | 先校验发布、再创建容器的脚本 | 服务端自行替换（`ovp-hub update`） | 未验证 | [Proxmox VE](/zh/guide/install-proxmox) |
| Kubernetes | 支持（StatefulSet） | 支持（DaemonSet） | Helm chart | 新版本 chart | 未验证 | [Kubernetes](/zh/guide/install-kubernetes) |
| macOS、Linux（Homebrew）；Windows（Scoop、WinGet） | 不支持 | 支持（Homebrew 只有命令行工具） | 软件包 | 包管理器 | 未验证 | [包管理器](/zh/guide/install-packages) |
| FreeBSD（`amd64`） | 不支持 | 支持 | 安装脚本（`fetch`、rc.d 服务） | 采集端自行替换 | 未验证 | [FreeBSD](/zh/guide/install-freebsd) |
| pfSense、OPNsense | 不支持 | 支持（即 FreeBSD 采集端） | 安装脚本，外加开机启动的设置 | 采集端自行替换 | 未验证 | [pfSense 与 OPNsense](/zh/guide/install-pfsense-opnsense) |

Docker 和安装脚本在每个版本中都提供。其他方式自 OmniViewPlus v0.5.0 起提供（FreeBSD 与 pfSense/OPNsense 自 v0.7.0 起）；各页面写明了发布中包含哪些文件。

「由谁升级」指由谁替换程序。安装脚本放置的二进制和 Proxmox VE 容器中的服务端会用签名的发布替换自己；其他方式都把自己报告为软件包安装或 Docker 安装，面板只提示有新版本，`ovp-hub update` 和 `ovp-agent update` 只说明在该平台上如何升级，不替换任何东西。

## 验证状态

「状态」一列与各页面的说法一致。每个平台页的最后一节都写明该页的步骤是否在真实设备或官方镜像上走通过，以及用的是什么型号或版本。「未验证」就是字面意思：打包产物已自动构建和检查，但还没有人在真实硬件上按页面完整走过一遍。欢迎把你自己环境中的结果以 issue 的形式反馈。

## 怎么选

- **服务端需要一直在线**，并且所有采集端都能访问到它。NAS、家用服务器、Proxmox VE 容器或一台小云主机都可以。路由器没有服务端的包：它们很少有保存几个月历史数据所需的内存和存储。
- **采集端优先用平台自己的软件包**（如果有）。它按平台的方式注册服务，系统升级后设置和设备身份仍然保留（在 OpenWrt 上，普通的系统升级会删除软件包本身，升级后要重新安装，见 OpenWrt 页）。其他情况用安装脚本。Homebrew 只提供命令行工具：要在 macOS 或 Linux 上把采集端作为服务运行，请用安装脚本。
- **每台机器只装一个采集端。** 同一台机器上的两个采集端会被识别为同一台机器，互相干扰。
