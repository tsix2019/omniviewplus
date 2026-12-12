# 第 3 期详细规格：平台打包

- 日期：2026-12-10
- 上位文档：[总体设计](2026-12-10-omniviewplus-design.md)、[路线图](../../ROADMAP.md)
- 前置：[第 1 期](2026-12-10-phase-1-core-spec.md) 完成；路由器采集器用到的 ICMP 代码和 `agent/execx` 来自[第 2 期](2026-12-10-phase-2-deep-monitoring-spec.md)。若第 3 期先于第 2 期开工，这两部分在本期内先行实现（见第 9 节）。
- **注意**：本文在代码写出之前编写；调研报告中标为「未核实」的打包事项必须在对应任务开头核实，结论回写到调研报告。

## 1. 范围

| 平台 | 交付物 |
|---|---|
| OpenWrt / ImmortalWrt / iStoreOS | `omniviewplus-agent`、`luci-app-omniviewplus`（ipk 与 apk）、签名软件源、路由器采集器、iStore 提交材料 |
| 群晖 DSM 7 | Container Manager 项目文件与文档；采集端 spk |
| 威联通 | Container Station 文档；采集端 qpkg |
| 飞牛 fnOS | 采集端与服务端 fpk |
| unRAID | 服务端、采集端两个模板 |
| CasaOS / ZimaOS | 自有应用商店仓库内容 |
| TrueNAS SCALE | YAML 安装文档与应用目录文件 |
| Proxmox VE | 服务端 LXC 脚本 |
| Kubernetes | Helm chart |
| 包管理器 | Homebrew、Scoop、WinGet |

所有封装只做三件事：放置二进制或镜像、把平台配置转成 `OVP_*` 环境变量、注册服务。任何业务逻辑都不放在封装里。所有平台包设置 `OVP_INSTALL_TYPE=package`（Docker 类为 `docker`），不自升级，只提示新版本。

## 2. 采集端增量

### 2.1 精简构建

发布物新增 `ovp-agent-lite_<version>_linux_<arch>.tar.gz`：带 `ovp_lite` 构建标签（排除 GPU、SMART、存储池、容器、服务采集器）并用 `-ldflags "-s -w"` 构建。OpenWrt 包在 `x86_64` 和 `aarch64_*` 上使用完整版，其余架构使用精简版。

### 2.2 状态文件

新增配置 `OVP_STATUS_FILE`（默认空，不写）。设置后采集端每 30 秒及状态变化时原子写入：

```json
{"version": "0.5.0", "pid": 1234, "connected": true, "device_id": 12,
 "hub": "https://mon.example.com", "last_error": "", "last_report_at": 1790000000,
 "updated_at": 1790000005}
```

OpenWrt 上设为 `/var/run/ovp-agent/status.json`（内存盘，不写闪存），供 LuCI 页面读取。Windows 不支持：在 Windows 上设置了 `OVP_STATUS_FILE` 时只记录一条警告并忽略（决定 P3-p）。

### 2.3 路由器采集器 `router`

仅当 `/bin/ubus` 存在时启用。通过 `agent/execx` 调用 `ubus` 命令行（固定参数、JSON 输出），不解析 ubus 二进制协议。

| 指标（标签） | 来源 |
|---|---|
| `wan.up`（接口名）：1 或 0 | `ubus call network.interface dump` 中带默认路由的接口 |
| `wan.latency_ms`、`wan.loss_pct`（`接口名:目标`） | 绑定到该接口向 `OVP_WAN_PING_TARGETS` 发 ICMP（每目标 3 包） |
| `wan.mwan3_online`（接口名） | `ubus call mwan3 status`（存在时） |
| `conntrack.count`、`conntrack.max` | `/proc/sys/net/netfilter/nf_conntrack_count`、`nf_conntrack_max` |
| `wifi.clients`（`radio:ssid`） | `ubus call iwinfo assoclist`（按 `ubus call network.wireless status` 列出的接口） |
| `dhcp.leases` | `/tmp/dhcp.leases` 行数 |

- `OVP_WAN_PING_TARGETS` 默认 `223.5.5.5,1.1.1.1`；WAN 探测每 30 秒一次，与上报间隔无关。
- 不采集任何客户端的 MAC、IP、主机名（按设备流量是第 5 期的可选功能）。
- 新增默认全局规则：`wan.up` < 1（critical）、`wan.loss_pct` > 20（warning，持续 120 秒）。
- 设备详情页新增「路由器」标签页（WAN 状态、延迟与丢包曲线、连接数、Wi-Fi 客户端数）。

## 3. OpenWrt 包

### 3.1 `omniviewplus-agent`

目录 `packaging/openwrt/omniviewplus-agent/`：

| 文件 | 内容 |
|---|---|
| `Makefile` | 预编译二进制包：按 `ARCH` 映射到发布物文件名，`PKG_SOURCE_URL` 指向 GitHub Releases，逐架构 `PKG_HASH`；不在 SDK 内编译 Go |
| `files/omniviewplus.config` | 安装为 `/etc/config/omniviewplus` |
| `files/omniviewplus.init` | 安装为 `/etc/init.d/omniviewplus` |

架构映射：

| OpenWrt `ARCH` | 发布物 |
|---|---|
| `x86_64` | `ovp-agent_…_linux_amd64` |
| `aarch64` | `ovp-agent_…_linux_arm64` |
| `arm`（v7） | `ovp-agent-lite_…_linux_armv7` |
| `mipsel` | `ovp-agent-lite_…_linux_mipsle` |
| `mips` | `ovp-agent-lite_…_linux_mips` |
| `riscv64` | `ovp-agent-lite_…_linux_riscv64` |
| `i386` | `ovp-agent-lite_…_linux_386` |

UCI 配置：

```
config agent 'main'
	option enabled '0'
	option hub ''
	option token ''
	option enroll_token ''
	option name ''
	option collectors 'all'
	option probe_allow 'local'
	option ca_file ''
	option github_mirror ''
	option wan_ping_targets '223.5.5.5,1.1.1.1'
	option log_level 'info'
```

procd 脚本要点：`USE_PROCD=1`、`START=95`；`enabled` 为 0 或 `hub` 为空时不启动；把各选项导出为 `OVP_*` 环境变量；固定设置 `OVP_INSTALL_TYPE=package`、`OVP_STATE_DIR=/etc/omniviewplus`、`OVP_STATUS_FILE=/var/run/ovp-agent/status.json`；`procd_set_param respawn 3600 5 0`；`service_triggers` 中 `procd_add_reload_trigger omniviewplus`；标准输出与错误输出进系统日志。

- 包的 `conffiles`：`/etc/config/omniviewplus`、`/etc/omniviewplus/`（使系统升级时保留配置与设备令牌）。
- 状态目录 `/etc/omniviewplus` 在闪存上，但只在首次登记时写一次令牌；运行期不写。
- 依赖：`ca-bundle`。

### 3.2 `luci-app-omniviewplus`

目录 `packaging/openwrt/luci-app-omniviewplus/`，纯 JS + ucode，架构无关：

| 文件 | 内容 |
|---|---|
| `Makefile` | `include $(TOPDIR)/feeds/luci/luci.mk`；依赖 `+omniviewplus-agent +rpcd-mod-ucode` |
| `htdocs/luci-static/resources/view/omniviewplus/settings.js` | 设置页 |
| `root/usr/share/luci/menu.d/luci-app-omniviewplus.json` | 菜单：服务 → OmniViewPlus |
| `root/usr/share/rpcd/acl.d/luci-app-omniviewplus.json` | 权限：读写 UCI `omniviewplus`、调用 `luci.omniviewplus` |
| `root/usr/share/rpcd/ucode/luci.omniviewplus.uc` | ubus 对象 `luci.omniviewplus`，方法 `status`（读状态文件并返回，文件不存在时返回 `{running:false}`）和 `version`（执行 `ovp-agent version` 取版本号） |
| `po/zh_Hans/omniviewplus.po`、`po/templates/omniviewplus.pot` | 中文翻译 |

设置页内容：

- 状态区（每 5 秒刷新）：运行中/已停止、已连接/未连接、设备 ID、采集端版本、最近错误；「打开面板」按钮（链接到 `hub` 地址）。
- 表单：启用、服务端地址（校验为 `http(s)://`）、设备令牌、注册令牌（二者至少填一个，密码框显示）、显示名、采集器多选（`host`、`disk`、`diskio`、`net`、`router`）、探测白名单、CA 文件、下载镜像、WAN 探测目标、日志级别。
- 页脚：项目地址、联系邮箱 `tsix2019@gmail.com`。
- 不使用 `file.exec`；所有系统访问经上面的 ucode 对象，遵守 24.10 起的 ACL 限制。

### 3.3 构建与软件源

- 工作流 `.github/workflows/openwrt.yml`（由发布工作流在发布物上传后触发）：用 `openwrt/gh-action-sdk` 矩阵构建。

| SDK | 包格式 | 架构 |
|---|---|---|
| 24.10 | ipk | `x86_64`、`aarch64_generic`、`aarch64_cortex-a53`、`arm_cortex-a7_neon-vfpv4`、`arm_cortex-a9`、`mipsel_24kc`、`mips_24kc`、`riscv64_riscv64` |
| 25.12 | apk | 同上，但 RISC-V 在 25.12 改名为 `riscv64_generic` |

构建矩阵只在 `packaging/openwrt/targets.txt` 中定义（计划 2）。软件源目录按包管理器选择：apk 用 `25.12/`，opkg 用 `24.10/`。

- 软件源目录结构：`openwrt/<24.10|25.12>/<架构>/`，含包文件、索引和签名。ipk 源用 usign 密钥签名，apk 源用 EC P-256 密钥签名；私钥存 GitHub Actions 机密 `OVP_OPENWRT_USIGN_KEY`、`OVP_OPENWRT_APK_KEY`，公钥放在 `packaging/openwrt/keys/` 并发布到软件源根目录。
- 软件源打包为发布物 `openwrt-feed.tar.gz`；`site.yml` 部署官网时下载最新发布的该文件并解压到站点的 `/openwrt/` 下，因此软件源地址为 `https://tsix2019.github.io/omniviewplus/openwrt/<版本>/<架构>/`。
- 同时把单个 ipk、apk 文件作为发布物上传，供手动安装。
- 一键脚本 `install.sh` 在检测到 OpenWrt 时：添加公钥和软件源并用包管理器安装（默认）；加 `--no-feed` 则按第 1 期方式直接放置二进制并写 procd 脚本。
- 提交 iStore：`packaging/istore/` 下准备 `linkease/openwrt-app-meta` 所需的元数据（Makefile、`config.sh`、图标）和提交步骤清单；实际提交 PR 是需要维护者手动完成的步骤。

### 3.4 测试

- CI 中用 `openwrt/rootfs` 容器镜像（`x86_64`，24.10 与 25.12 各一）安装构建出的包，启动一个测试服务端，断言：服务启动、状态文件出现且 `connected=true`、`ubus call luci.omniviewplus status` 返回正确、卸载后文件清理干净。
- `settings.js` 用 ESLint 检查；ucode 脚本用 `ucode -c` 做语法检查。
- 发布前真机清单：一台 24.10 设备、一台 25.12 设备、其中至少一台为 MIPS 或 ARMv7；记录内存占用和运行 24 小时后的闪存写入量（`/proc/diskstats` 或 `ubinfo`）。

## 4. NAS

### 4.1 群晖 DSM 7

- `packaging/synology/compose/`：`hub.yaml`、`agent.yaml`（Container Manager「项目」可直接导入），文档逐步说明。
- 采集端 spk（`packaging/synology/spk/`）：用脚本直接组装 spk（`INFO`、`package.tgz`、`scripts/`、`conf/privilege`、`conf/resource`、图标），不依赖群晖工具链。`conf/privilege` 使用 `"run-as": "package"`。提供 `x86_64`、`aarch64`、`armv7` 三个架构包。安装向导（`WIZARD_UIFILES/install_uifile`）询问服务端地址和令牌，写入 `/var/packages/OmniViewPlusAgent/var/config.yaml`。
- **必须实测并写入文档**：非 root 下哪些指标可采集（预期主机、磁盘用量、网络可用；SMART 和容器不可用）。不可用的指标按「不支持」上报。需要完整指标的用户使用 Docker 方式（特权容器）。
- 未签名包需要用户在套件中心允许「任何发行者」，文档中说明。

### 4.2 威联通

- Container Station 的 compose 文件与文档（主）。
- 采集端 qpkg（`packaging/qnap/`）：用官方 QDK 的 Docker 镜像执行 `qbuild`；`x86_64` 与 `arm_64`。配置文件在 qpkg 安装目录下的 `config.yaml`，安装后在应用中心点开显示一个静态说明页（如何填写配置并重启）。

### 4.3 飞牛 fnOS

- `packaging/fnos/hub/`、`packaging/fnos/agent/`：按 fnpack 的目录规范（`manifest`、`app/`、`cmd/`、`config/`、`wizard/`、`ui/`）组织，基于 Docker 运行。
- 任务开头先核实 fnpack 的当前文档与签名流程。签名需要飞牛开发者证书，属于维护者前置条件；没有证书时 CI 只产出未签名包并在文档中说明手动安装方法。

### 4.4 unRAID

`packaging/unraid/omniviewplus-hub.xml`、`omniviewplus-agent.xml`（采集端使用 host 网络并挂载 `/proc`、`/sys`、Docker 套接字只读），以及 `ca_profile.xml`。提交 Community Applications 为手动步骤，附清单。

### 4.5 CasaOS / ZimaOS

`packaging/casaos/Apps/OmniViewPlusHub/`、`OmniViewPlusAgent/`：各含带 `x-casaos` 段的 `docker-compose.yml`、图标、截图占位。文档说明如何把本仓库的商店地址添加为第三方源。任务开头核实当前 `x-casaos` 规范与官方商店提交流程。

### 4.6 TrueNAS SCALE

文档提供「通过 YAML 安装」的 compose；`packaging/truenas/` 下准备社区目录所需的 `app.yaml`、`questions.yaml`、模板。提交为手动步骤。

## 5. 其他平台

- **Proxmox VE**：`packaging/proxmox/ct/omniviewplus.sh` 与 `install/omniviewplus-install.sh`，遵循 community-scripts 的约定（创建 Debian LXC、安装服务端二进制与 systemd 单元）。PVE 宿主机上的采集端用通用 `install.sh`。
- **Helm**：`packaging/helm/omniviewplus/`：服务端为 StatefulSet（一个副本、PVC、Service、可选 Ingress）；采集端为 DaemonSet（`hostNetwork`、`hostPID`、只读挂载宿主根目录，使用注册令牌，令牌来自 Secret）。`helm lint` 与 `helm template` 进 CI；chart 发布到仓库的 OCI 注册表 `ghcr.io/tsix2019/charts/omniviewplus`。
- **包管理器**：GoReleaser 生成 Homebrew cask、Scoop 清单、WinGet 清单。cask（`Casks/`）与 Scoop 清单（根目录）发布到同一个附属仓库 `tsix2019/omniviewplus-packages`，unRAID 模板的副本与 `ca_profile.xml` 也放在这里，需要维护者预先创建。仓库名不以 `homebrew-` 开头，用户需带地址添加：`brew tap tsix2019/omniviewplus https://github.com/tsix2019/omniviewplus-packages`、`scoop bucket add omniviewplus https://github.com/tsix2019/omniviewplus-packages`。Windows 下通过 Scoop/WinGet 安装的采集端仍用 `ovp-agent install` 注册服务。

## 6. 文档

官网「安装」栏新增每个平台一页（中英文）：OpenWrt/iStoreOS、群晖、威联通、飞牛、unRAID、CasaOS/ZimaOS、TrueNAS、Proxmox、Kubernetes、包管理器。每页固定结构：适用版本、安装步骤、配置、升级、卸载、该平台已知限制、**验证状态**（「已在 <型号/版本> 实测」或「未验证」）。

页面路径与标题写法（计划 4 在 `site/scripts/check-docs.mjs` 中强制检查，各计划必须一致）：

- 路径：`site/guide/install-<平台>.md`，中文页为 `site/zh/guide/install-<平台>.md`；平台名为 `openwrt`（计划 2）、`synology`、`qnap`、`fnos`、`unraid`、`casaos`、`truenas`（计划 3）、`proxmox`、`kubernetes`、`packages`、`overview`（计划 4）。
- 英文页依次为二级标题 `## Supported versions`、`## Install`、`## Configuration`、`## Upgrade`、`## Uninstall`、`## Known limitations`、`## Verification status`；验证状态一节首行为 `**Not verified.**` 或 `**Verified on <型号/版本>.**`。
- 中文页依次为 `## 适用版本`、`## 安装步骤`、`## 配置`、`## 升级`、`## 卸载`、`## 已知限制`、`## 验证状态`；首行为 `**未验证。**` 或 `**已在 <型号/版本> 实测。**`。
- 中英文页的代码块逐字一致。新平台页须同时加入 `check-docs.mjs` 的 `PAGES` 列表，并在 `install-overview.md`（中英文）的支持矩阵中链接。

## 7. 维护者前置条件

| 事项 | 用途 |
|---|---|
| 生成 usign 与 apk 签名密钥并存入仓库机密 | OpenWrt 软件源 |
| 创建附属仓库 `tsix2019/omniviewplus-packages` 与只对它有写权限的访问令牌（机密 `OVP_PKG_REPO_TOKEN`） | Homebrew、Scoop 清单与 unRAID 模板 |
| 飞牛开发者证书 | fpk 签名（可选） |
| 向 iStore、unRAID CA、TrueNAS、Proxmox community-scripts、WinGet 提交 PR | 上架（手动） |
| 可用于实测的设备：OpenWrt 24.10 与 25.12 各一台、群晖一台 | 验收 |

## 8. 验收标准

1. 在真实的 OpenWrt 24.10 和 25.12 设备上通过软件源安装两个包，在 LuCI 页面填入地址和令牌后，设备在面板上线，「路由器」标签页显示 WAN 状态与延迟。
2. 采集端在路由器上运行 24 小时，闪存写入量不增长（首次登记的一次写入除外）。
3. MIPS 或 ARMv7 设备上采集端常驻内存不超过约 15MB。
4. 路由器系统升级（保留配置）后采集端自动恢复连接，不产生重复设备。
5. 每个平台的安装文档在真实设备或官方镜像上走通，并标注验证状态；未能验证的平台明确标为「未验证」。
6. 调研报告第 9 节与打包相关的未核实事项全部有结论。
7. 群晖 spk 文档列出非 root 下实测可用与不可用的指标。

## 9. 实施计划拆分

| 序号 | 计划 | 依赖 |
|---|---|---|
| 1 | OpenWrt 采集端：精简构建、状态文件、路由器采集器、`omniviewplus-agent` 包、「路由器」标签页 | 第 1 期；`agent/execx` 与 ICMP 若尚不存在则在本计划内建立（与第 2 期规格 4、5.1 的定义一致） |
| 2 | LuCI 应用、软件源、OpenWrt CI、安装脚本集成、iStore 材料 | 1 |
| 3 | NAS：群晖、威联通、飞牛、unRAID、CasaOS、TrueNAS | 第 1 期 |
| 4 | Proxmox、Helm、包管理器、各平台文档 | 第 1 期 |
