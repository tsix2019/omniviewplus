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

所有封装只做三件事：放置二进制或镜像、把平台配置转成 `OVP_*` 环境变量、注册服务。任何业务逻辑都不放在封装里。所有平台包设置 `OVP_INSTALL_TYPE=package`（Docker 类为 `docker`），不自升级，只提示新版本。例外（决定 P3-z）：本仓库的 Proxmox VE 脚本只是新建容器并在其中做标准的服务端安装（与 `install-hub.sh` 相同的布局），容器里的服务端是二进制安装，不设置 `OVP_INSTALL_TYPE`，保留带签名校验的自升级（D31–D33），见第 5 节。在登录 shell 中手动运行的命令看不到服务环境，所以群晖 spk、威联通 QPKG 和 Proxmox community-scripts 副本还在可执行文件旁安装标记文件 `<可执行文件目录>/.install-type`（内容 `package`；决定 P3-ac，按 5f9988f 的实现修订）。它的读取方式与 `.managed-by` 相同（lstat、不跟随符号链接、非阻塞打开、fstat、大小上限）；只在所在目录归 root 或可执行文件的所有者所有、且其他用户不可写，并且标记文件本身归 root 或该目录的所有者所有时才算数。放宽到「可执行文件的所有者」是因为 DSM 7 上套件文件归套件用户所有；可执行文件的所有者本来就能替换二进制，而标记只会增加限制。威联通 QPKG 与 Proxmox 副本仍全部归 root 所有。因此手动运行的命令同样识别包安装，`update` 拒绝替换二进制本身。

## 2. 采集端增量

### 2.1 精简构建

不新增精简版发布物（用户决定，2026-12-13）：实测精简版只比完整版小约 0.2 MB，OpenWrt 包在所有架构上都使用完整版采集端，文档写明需要的闪存空间。第 2 期的 `ovp_lite` 构建标签（排除 GPU、SMART、存储池、容器、服务采集器，保留路由器采集器）继续保留，供自行构建使用；`ovp-agent diagnose` 显示当前是 `full` 还是 `lite` 构建，发布的采集端一律为 `full`。闪存需求以 mips/mipsle 为准：二进制约 11.5 MB（体积检查上限 11,534,336 字节），软件包约 4.2 MB（第 3 期计划 1 Task 15 实测的 x86_64 包：ipk 4,224,501 字节、apk 4,198,866 字节）。

### 2.2 状态文件

新增配置 `OVP_STATUS_FILE`（默认空，不写）。设置后采集端每 30 秒及状态变化时原子写入：

```json
{"version": "0.5.0", "pid": 1234, "connected": true, "device_id": 12,
 "hub": "https://mon.example.com", "last_error": "", "last_report_at": 1790000000,
 "updated_at": 1790000005}
```

OpenWrt 上设为 `/var/run/ovp-agent/status.json`（内存盘，不写闪存），供 LuCI 页面读取。Windows 不支持：在 Windows 上设置了 `OVP_STATUS_FILE` 时只记录一条警告并忽略（决定 P3-p）。

- 文件权限 0644，不含机密：`hub` 与 `last_error` 中的地址去掉用户信息、查询与片段。服务端地址本身也不允许带用户信息（`user@`、`user:pass@`）：`Config.Validate` 在所有平台上拒绝，报错不回显地址（决定 P3-r）。
- `last_report_at` 是最近一次已发出的报告的采集时间（Unix 秒，首报前为 0）；它的变化不算状态变化，随下一次 30 秒写入落盘。
- 采集端正常退出时删除该文件。读取方的约定：文件不存在即「已停止」；文件存在但 `pid` 对应的进程已不存在，说明进程异常退出，同样显示「已停止」。`last_error` 只经过控制字符清理，读取方必须按纯文本显示。

### 2.3 路由器采集器 `router`

仅当 `/bin/ubus` 存在时启用。通过 `agent/execx` 调用 `ubus` 命令行（固定参数、JSON 输出），不解析 ubus 二进制协议。

| 指标（标签） | 来源 |
|---|---|
| `wan.up`（接口名）：1 或 0 | `ubus call network.interface dump`；哪些接口算 WAN 见下文（决定 P3-q） |
| `wan.latency_ms`、`wan.loss_pct`（`接口名:目标`） | 绑定到该接口向 `OVP_WAN_PING_TARGETS` 发 ICMP（每目标 3 包） |
| `wan.mwan3_online`（接口名） | `ubus call mwan3 status`（存在时） |
| `conntrack.count`、`conntrack.max` | `/proc/sys/net/netfilter/nf_conntrack_count`、`nf_conntrack_max` |
| `wifi.clients`（`radio:ssid`） | `ubus call iwinfo assoclist`（按 `ubus call network.wireless status` 列出的接口） |
| `dhcp.leases` | `/tmp/dhcp.leases` 行数 |

- WAN 的判定（决定 P3-q，取代计划 1 的规格澄清 4）：采集端启动以来带过默认路由的接口算作 WAN，之后断开仍以 0 上报；启动以来还没有任何接口带过默认路由时，名为 `wan` 的接口也上报；mwan3 管理但从未带过默认路由的备用线路不上报；被人为关闭的接口（netifd 显示 `autostart` 为 false，即 `ifdown` 或 `option auto '0'`）在重新启用前不上报。状态只在内存中。作为接入点的路由器若 `lan` 没有网关，闲置的 `wan` 会一直以 0 上报，文档要求删除该接口或设 `option auto '0'`。
- `OVP_WAN_PING_TARGETS` 默认 `223.5.5.5,1.1.1.1`，只接受 IP 字面量，最多 4 个，只在 Linux 上校验（决定 P3-p）；WAN 探测每 30 秒一次，与上报间隔无关；探测经 `SO_BINDTODEVICE` 绑定到各 WAN 的三层设备发出。
- 不采集任何客户端的 MAC、IP、主机名（按设备流量是第 5 期的可选功能）。
- 新增默认全局规则：`wan.up` < 1（critical，持续 60 秒）、`wan.loss_pct` > 20（warning，持续 120 秒）。
- 设备详情页新增「路由器」标签页（WAN 状态、延迟与丢包曲线、连接数、Wi-Fi 客户端数）。

## 3. OpenWrt 包

### 3.1 `omniviewplus-agent`

目录 `packaging/openwrt/omniviewplus-agent/`：

| 文件 | 内容 |
|---|---|
| `Makefile` | 预编译二进制包：按 `ARCH` 映射到发布物文件名，`PKG_SOURCE_URL` 指向 GitHub Releases，逐架构 `PKG_HASH`；不在 SDK 内编译 Go |
| `files/omniviewplus.config` | 安装为 `/etc/config/omniviewplus` |
| `files/omniviewplus.init` | 安装为 `/etc/init.d/omniviewplus` |
| `files/install-type` | 安装为 `/usr/share/ovp-agent/install-type`，内容 `package`：`OVP_INSTALL_TYPE` 未设置时采集端读取它，因此在登录 shell 中运行的 `ovp-agent update` 也不替换包管理的二进制，`ovp-agent install`、`uninstall` 拒绝运行 |

架构映射：

| OpenWrt `ARCH` | 发布物 |
|---|---|
| `x86_64` | `ovp-agent_…_linux_amd64` |
| `aarch64` | `ovp-agent_…_linux_arm64` |
| `arm`（v7，带 FPU） | `ovp-agent_…_linux_armv7` |
| `mipsel` | `ovp-agent_…_linux_mipsle` |
| `mips` | `ovp-agent_…_linux_mips` |
| `riscv64` | `ovp-agent_…_linux_riscv64` |
| `i386`（仅 `x86/generic`） | `ovp-agent_…_linux_386` |

不支持的目标（决定 P3-s）：armv7 发布物需要 VFPv3 FPU（`GOARM=7`），386 发布物需要 SSE2（`GO386=sse2`），因此 `DEPENDS:=@(x86_64||aarch64||(arm_v7&&HAS_FPU)||mipsel||mips||riscv64||(i386&&TARGET_x86_generic)) +ca-bundle`：没有 FPU 的 ARMv7 目标（例如 `bcm53xx`）、`x86/legacy` 与 `x86/geode` 上不出这个包；ARMv5/v6 目标同样没有。OpenWrt 安装文档页（计划 2）必须列出这些目标。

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
	option probe_write '0'
	option ca_file ''
	option github_mirror ''
	option wan_ping_targets '223.5.5.5,1.1.1.1'
	option log_level 'info'
```

`probe_write` 为 1 时导出 `OVP_PROBE_WRITE=true`（决定 P3-d；软件源安装路径上的 `--probe-write` 写入这个选项）。

procd 脚本要点：

- `USE_PROCD=1`、`START=95`；`NO_EXPORT=1`，使 `config_load` 不把 UCI 值（包括令牌）导出给脚本运行的子命令。
- 下列情况不启动，并写一条不含选项值的系统日志（`logger -t omniviewplus`）：`enabled` 为 0（不写日志）；旧的脚本安装 `/etc/init.d/ovp-agent` 仍启用或仍在运行（决定 P3-b，日志给出迁移步骤：复制 `state.json` 与 `machine-id` 到 `/etc/omniviewplus`，再 `stop`、`disable` 旧服务并启动本服务）；`hub` 为空、含 `@`（决定 P3-r）或不以 `http://`、`https://` 开头；`token`、`enroll_token` 都为空且 `/etc/omniviewplus/state.json` 不存在；令牌含 `[A-Za-z0-9_-]` 以外的字符。
- 令牌不进 procd 环境（`ubus call service list` 会显示实例环境）：脚本把 `token`、`enroll_token` 写入内存盘上的 `/var/run/ovp-agent/credentials.yaml`（`mktemp` 建立、0600、写完后改名替换；`/var/run/ovp-agent` 是符号链接时拒绝），以 `ovp-agent run --config /var/run/ovp-agent/credentials.yaml` 启动。显式的 `--config` 同时使采集端不读旧脚本安装的 `/etc/ovp-agent/config.yaml`。停用、拒绝启动和 `stop` 时删除该文件。
- 其余选项导出为 `OVP_*` 环境变量，空值不导出；固定设置 `OVP_INSTALL_TYPE=package`、`OVP_STATE_DIR=/etc/omniviewplus`、`OVP_STATUS_FILE=/var/run/ovp-agent/status.json`。
- `procd_set_param respawn 3600 5 5`（决定 P3-t）：采集端遇到网络问题不退出，只有配置错误或崩溃会退出；procd 在退出 5 秒后重启它，运行不足一小时的退出连续第 6 次时停止重启（运行超过一小时则计数清零），重启服务、改 UCI 后的重载或重新开机会再次尝试。
- `procd_set_param file /etc/config/omniviewplus`；`service_triggers` 中 `procd_add_reload_trigger omniviewplus`；标准输出与错误输出进系统日志。


- 包的 `conffiles`：`/etc/config/omniviewplus`、`/etc/omniviewplus/`（使系统升级时保留配置与设备令牌）。其中的 `state.json`、`machine-id` 不是包内文件，构建系统把 `/etc/omniviewplus/` 写进 `/lib/upgrade/keep.d/omniviewplus-agent`，24.10（ipk）与 25.12（apk）都已在 SDK 与 rootfs 容器中确认。`/etc/config/omniviewplus` 以 0600 安装。
- 卸载（`opkg remove`、`apk del`）保留 `/etc/omniviewplus/`（决定 P3-c）。
- 二进制已用 `-s -w` 去除符号，Makefile 设 `STRIP:=:`、`RSTRIP:=:`，避免 sstrip 损坏 Go 二进制。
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
| `root/usr/share/rpcd/ucode/luci.omniviewplus.uc` | ubus 对象 `luci.omniviewplus`，方法 `status`（读状态文件并返回，文件不存在时返回 `{running:false}`；另返回布尔值 `enrolled`，状态文件是非空普通文件时为真，从不返回文件内容，决定 P3-u）和 `version`（执行 `ovp-agent version` 取版本号） |
| `po/zh_Hans/omniviewplus.po`、`po/templates/omniviewplus.pot` | 中文翻译 |

设置页内容：

- 状态区（每 5 秒刷新）：运行中/已停止、已连接/未连接、设备 ID、采集端版本、最近错误；「打开面板」按钮（链接到 `hub` 地址）。
- 表单：启用、服务端地址（校验为 `http(s)://`）、设备令牌、注册令牌（密码框显示；启用时二者至少填一个，但 `enrolled` 为真时两项都可以为空，与 init 脚本和采集端的行为一致，决定 P3-u）、显示名、采集器多选（`host`、`disk`、`diskio`、`net`、`sensors`、`router`）、探测白名单、探测写请求开关（`probe_write`，决定 P3-d）、CA 文件、下载镜像、WAN 探测目标、日志级别。
- 能写 UCI 的人可以把 `hub` 改到别处并拿到令牌，所以 OpenWrt 文档写明：这个页面的 LuCI 与 UCI 访问只给管理员（决定 P3-u）。
- 页脚：项目地址、联系邮箱 `tsix2019@gmail.com`。
- 不使用 `file.exec`；所有系统访问经上面的 ucode 对象，遵守 24.10 起的 ACL 限制。

### 3.3 构建与软件源

- 正式发布（`vX.Y.Z`，预发布不出 OpenWrt 包）由发布工作流 `.github/workflows/release.yml` 在草稿阶段构建（决定 P3-e）：用固定的官方 SDK 镜像按矩阵构建（`packaging/openwrt/scripts/sdk-build.sh`），签名软件源，在 rootfs 容器中测试，再把软件源归档和单包加进草稿和签名的 `SHA256SUMS`，之后才发布。按标签中 `install.sh` 的公钥固定值决定（决定 P3-v）：两个固定值都是全零时跳过 OpenWrt 包并输出 `::warning::`（由该标签构建的服务端照样直接安装二进制）；任一固定值已设置时必须构建 OpenWrt 包，构建失败则发布失败；只缺机密从不导致跳过。签名私钥只在 GitHub 环境 `release` 中（决定 P3-ab，见下）。拉取请求由 `.github/workflows/openwrt.yml` 用一次性密钥只构建并测试 `x86_64`，不使用任何机密。

| SDK | 包格式 | 架构 |
|---|---|---|
| 24.10 | ipk | `x86_64`、`aarch64_generic`、`aarch64_cortex-a53`、`arm_cortex-a7_neon-vfpv4`、`arm_cortex-a9_vfpv3-d16`（`mvebu`；没有 FPU 的 `arm_cortex-a9` 即 `bcm53xx` 不受支持，决定 P3-s）、`mipsel_24kc`、`mips_24kc`、`riscv64_riscv64` |
| 25.12 | apk | 同上，但 RISC-V 在 25.12 改名为 `riscv64_generic` |

构建矩阵只在 `packaging/openwrt/targets.txt` 中定义（计划 2）。软件源目录按包管理器选择：apk 用 `25.12/`，opkg 用 `24.10/`。

- 软件源目录结构：`openwrt/<24.10|25.12>/<架构>/`，含包文件、索引和签名。ipk 源用 usign 密钥签名，apk 源用 EC P-256 密钥签名；私钥存 GitHub Actions 机密 `OVP_OPENWRT_USIGN_KEY`、`OVP_OPENWRT_APK_KEY`，与发布签名私钥 `OVP_RELEASE_SIGNING_KEY` 一样放在只对 `v*` 标签开放的 GitHub 环境 `release` 中，用到它们的每个作业都声明 `environment: release`（决定 P3-ab），公钥放在 `packaging/openwrt/keys/` 并发布到软件源根目录。
- 软件源打包为发布物 `openwrt-feed.tar.gz`；`site.yml` 部署官网时下载最新发布的该文件并解压到站点的 `/openwrt/` 下，因此软件源地址为 `https://tsix2019.github.io/omniviewplus/openwrt/<版本>/<架构>/`。
- 同时把单个 ipk、apk 文件作为发布物上传，供手动安装。
- 一键脚本 `install.sh` 在检测到 OpenWrt 时：添加公钥和软件源并用包管理器安装（默认）；加 `--no-feed` 则按第 1 期方式直接放置二进制并写 procd 脚本；`--feed-url` 改用另一个软件源（公钥仍须是固定的那个）；`--uninstall --purge` 同时删除配置与设备令牌（决定 P3-c）。
- 软件源公钥只按脚本中固定的公钥文件 SHA-256 接受，不看 usign keynum（keynum 可伪造，决定 P3-f）。脚本中还没有固定值时，不经软件源，改为直接安装二进制（给了 `--feed-url` 时报错退出）；路由器上的 opkg 或 apk 签名检查被关闭或替换时拒绝使用软件源。
- 提交 iStore：`packaging/istore/` 下准备 `linkease/openwrt-app-meta` 所需的元数据（Makefile、`config.sh`、图标）和提交步骤清单；实际提交 PR 是需要维护者手动完成的步骤。

### 3.4 测试

- CI 中用 `openwrt/rootfs` 容器镜像（`x86_64`，24.10 与 25.12 各一）安装构建出的包，启动一个测试服务端，断言：服务启动、状态文件出现且 `connected=true`、`ubus call luci.omniviewplus status` 返回正确、卸载后文件清理干净。
- `settings.js` 用 ESLint 检查；ucode 脚本用 `ucode -c` 做语法检查。
- 发布前真机清单：一台 24.10 设备、一台 25.12 设备、其中至少一台为 MIPS 或 ARMv7；记录内存占用和运行 24 小时后的闪存写入量（`/proc/diskstats` 或 `ubinfo`）。清单与记录见 `docs/verification/p3-openwrt-agent.md`。

## 4. NAS

NAS 包在正式发布之后作为未签名的便利文件附加到 release，不进签名的 `SHA256SUMS`；预发布不附加；CI 中显式列出所需机密，不用 `secrets: inherit`，拉取请求中的作业只读（决定 P3-h）。

### 4.1 群晖 DSM 7

- `packaging/synology/compose/`：`hub.yaml`、`agent.yaml`（Container Manager「项目」可直接导入），文档逐步说明。
- 采集端 spk（`packaging/synology/spk/`）：用脚本直接组装 spk（`INFO`、`package.tgz`、`scripts/`、`conf/privilege`、`conf/resource`、图标），不依赖群晖工具链。`conf/privilege` 使用 `"run-as": "package"`。提供 `x86_64`、`aarch64`、`armv7` 三个架构包。安装向导（`WIZARD_UIFILES/install_uifile`）询问服务端地址和令牌，写入 `/var/packages/OmniViewPlusAgent/var/config.yaml`。服务环境设置 `OVP_INSTALL_TYPE=package`，可执行文件旁另有 `.install-type` 标记（决定 P3-ac；DSM 7 上它与二进制一样归套件用户所有，按第 1 节的规则仍然有效）。
- **必须实测并写入文档**：非 root 下哪些指标可采集（预期主机、磁盘用量、网络可用；SMART 和容器不可用）。不可用的指标按「不支持」上报。需要完整指标的用户使用 Docker 方式（特权容器）。
- 未签名包需要用户在套件中心允许「任何发行者」，文档中说明。

### 4.2 威联通

- Container Station 的 compose 文件与文档（主）。
- 采集端 qpkg（`packaging/qnap/`）：用官方 QDK 的 Docker 镜像执行 `qbuild`；`x86_64` 与 `arm_64`。配置文件在 qpkg 安装目录下的 `config.yaml`，安装后在应用中心点开显示一个静态说明页（如何填写配置并重启）。服务环境设置 `OVP_INSTALL_TYPE=package`，可执行文件旁另有 `.install-type` 标记（决定 P3-ac；与安装目录一样归 root 所有，权限 0644）。
- 安装目录的所有权（决定 P3-x）：安装时把安装目录 chown 为 0:0 并去掉组和其他用户的写权限；服务脚本在安装目录或二进制不归 root 所有、或其他用户可写时拒绝启动；构建时在 `--network none` 容器中以 root 运行 `qbuild`，再把产物 chown 回构建用户。

### 4.3 飞牛 fnOS

- `packaging/fnos/hub/`、`packaging/fnos/agent/`：按 fnpack 的目录规范（`manifest`、`app/`、`cmd/`、`config/`、`wizard/`、`ui/`）组织，基于 Docker 运行。
- 任务开头先核实 fnpack 的当前文档与签名流程。签名需要飞牛开发者证书，属于维护者前置条件；没有证书时 CI 只产出未签名包并在文档中说明手动安装方法。

### 4.4 unRAID

`packaging/unraid/omniviewplus-hub.xml`、`omniviewplus-agent.xml`，以及 `ca_profile.xml`。

- 服务端以 99:100（nobody:users）运行。
- 采集端（决定 P3-g、P3-y）：非特权，使用 host 网络与 PID 命名空间，以镜像自带的 UID 10001 运行（不用 99:100：UID 99 与 SMB 访客和许多容器共用，加上 `--pid=host` 后采集端能读取或向它们的进程发信号），状态放在命名卷 `omniviewplus-agent-state`；只读挂载 `/proc`、`/sys`、`/`，另把 `/mnt` 以只读加 slave 传播挂载到 `/host/root/mnt`。Docker 套接字默认不挂载，开启方法与 D4 警告写在模板说明中。文档写明采集端持有它启动时已挂载的每个文件系统的一份引用，并列入真机清单。

提交 Community Applications 为手动步骤，附清单。

### 4.5 CasaOS / ZimaOS

`packaging/casaos/Apps/OmniViewPlusHub/`、`OmniViewPlusAgent/`：各含带 `x-casaos` 段的 `docker-compose.yml`、图标、截图占位。文档说明如何把本仓库的商店地址添加为第三方源。任务开头核实当前 `x-casaos` 规范与官方商店提交流程。

### 4.6 TrueNAS SCALE

文档提供「通过 YAML 安装」的 compose；`packaging/truenas/` 下按 `ix-dev/community` 格式准备社区目录所需的 `app.yaml`、`questions.yaml`、模板。提交为手动步骤。目录版采集端无法以只读方式挂载宿主根目录并设置 `HOST_ROOT`，因此默认关闭磁盘用量（`OVP_COLLECTORS=all,-disk`），从不以宿主标签上报容器自身的数据；README 如实说明（决定 P3-y）。

## 5. 其他平台

- **Proxmox VE**（决定 P3-m、P3-z）：两个版本。
  - 本仓库版本 `packaging/proxmox/omniviewplus-lxc.sh`，从发布标签下载后在 PVE 宿主机上以 root 运行：经 HTTPS 下载服务端发布物，用内置的发布公钥以 OpenSSL 校验 `SHA256SUMS.sig`，再校验压缩包的 SHA-256（与 D42/D43 相同，但没有降级路径；占位公钥一律拒绝）。全部校验通过后才用 `pct` 新建非特权 Debian 13 容器，并在其中按 `install-hub.sh` 的布局安装（`/opt/ovp-hub`、`/var/lib/ovp-hub`、`/etc/ovp-hub/ovp-hub.env`、发布物中的 `ovp-hub.service`）。不运行任何下载来的脚本，也不取 `main` 分支上的文件。第 1 节规则的例外：容器里的服务端是二进制安装，不设置 `OVP_INSTALL_TYPE=package`，用带签名校验的自升级或在容器内重跑 `install-hub.sh` 升级（P3-z）。
  - 提交给 community-scripts 的副本在 `packaging/proxmox/community/`（`ct/`、`install/`、`json/`），遵循社区引擎的约定（`fetch_and_deploy_gh_release`，不校验签名，设置 `OVP_INSTALL_TYPE=package` 并在可执行文件旁安装 `.install-type` 标记（决定 P3-ac），用容器内社区脚本的 `update` 升级）。两者的差异写在 `packaging/proxmox/SUBMITTING.md`。
  - PVE 宿主机上的采集端用通用 `install.sh`。
- **Helm**：`packaging/helm/omniviewplus/`：服务端为 StatefulSet（一个副本、PVC、Service、可选 Ingress）；采集端为 DaemonSet（`hostNetwork`、`hostPID`、只读挂载宿主根目录并设置 `HOST_ROOT`，使用注册令牌，令牌来自 Secret；状态目录用 `/var/lib/ovp-agent-k8s`，避免与节点上的原生安装冲突，决定 P3-n）。`helm lint` 与 `helm template` 进 CI；chart 发布到仓库的 OCI 注册表 `ghcr.io/tsix2019/charts/omniviewplus`。
- **包管理器**：GoReleaser 生成 Homebrew cask、Scoop 清单、WinGet 清单。cask（`Casks/`）与 Scoop 清单（根目录）发布到同一个附属仓库 `tsix2019/omniviewplus-packages`，unRAID 模板的副本与 `ca_profile.xml` 也放在这里，需要维护者预先创建。仓库名不以 `homebrew-` 开头，用户需带地址添加：`brew tap tsix2019/omniviewplus https://github.com/tsix2019/omniviewplus-packages`、`scoop bucket add omniviewplus https://github.com/tsix2019/omniviewplus-packages`。Windows 下通过 Scoop/WinGet 安装的采集端仍用 `ovp-agent install` 注册服务。Homebrew 只提供命令行工具，`ovp-agent install` 拒绝用 Homebrew 装的副本注册服务，作为服务运行时用 `install.sh`（决定 P3-k）。GoReleaser 只生成清单；正式发布之后由单独的 `packages` 作业在 GitHub 环境 `release` 中带令牌推送到附属仓库，跳过预发布（决定 P3-l）。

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
| 生成 usign 与 apk 签名密钥，存入 GitHub 环境 `release`（只对 `v*` 标签开放；决定 P3-ab），并把公钥固定值写进 `install.sh` | OpenWrt 软件源 |
| 生成真正的发布签名密钥，私钥 `OVP_RELEASE_SIGNING_KEY` 存入环境 `release`（决定 P3-ab），公钥替换三处副本：`internal/ghrelease/pubkey.go`、`deploy/install-hub.sh`、`packaging/proxmox/omniviewplus-lxc.sh` | 发布物签名、自升级、Proxmox 脚本验签 |
| 创建附属仓库 `tsix2019/omniviewplus-packages` 与只对它有写权限的访问令牌（机密 `OVP_PKG_REPO_TOKEN`，在环境 `release` 中） | Homebrew、Scoop 清单与 unRAID 模板 |
| 飞牛开发者证书 | fpk 签名（可选） |
| 向 iStore、unRAID CA、TrueNAS、Proxmox community-scripts、WinGet 提交 PR | 上架（手动） |
| 可用于实测的设备：OpenWrt 24.10 与 25.12 各一台、群晖一台 | 验收 |

## 8. 验收标准

1. 在真实的 OpenWrt 24.10 和 25.12 设备上通过软件源安装两个包，在 LuCI 页面填入地址和令牌后，设备在面板上线，「路由器」标签页显示 WAN 状态与延迟。
2. 采集端在路由器上运行 24 小时，闪存写入量不增长（首次登记的一次写入除外）。
3. MIPS 或 ARMv7 设备上采集端常驻内存不超过约 15MB。
4. 路由器系统升级（保留配置）后重新安装本包（或刷入已包含 `omniviewplus-agent` 的固件；attended sysupgrade（ASU）与 Firmware Selector 只取官方软件源中的包，本包进入它们使用的软件源之前，唯一的办法是自建的 Image Builder 固件，尚未验证；通常的做法仍是升级后重新安装本包），采集端以原来的身份恢复连接，不产生重复设备；配置与设备令牌由 conffiles 与 keep.d 保留。普通 sysupgrade 只换固件，会删除第三方软件包（决定 P3-aa，改写原标准「升级后自动恢复连接」）。
5. 每个平台的安装文档在真实设备或官方镜像上走通，并标注验证状态；未能验证的平台明确标为「未验证」。
6. 调研报告第 9 节与打包相关的未核实事项全部有结论。
7. 群晖 spk 文档列出非 root 下实测可用与不可用的指标。

## 9. 实施计划拆分

| 序号 | 计划 | 依赖 |
|---|---|---|
| 1 | OpenWrt 采集端：状态文件、路由器采集器、`omniviewplus-agent` 包、「路由器」标签页 | 第 1 期；`agent/execx` 与 ICMP 若尚不存在则在本计划内建立（与第 2 期规格 4、5.1 的定义一致） |
| 2 | LuCI 应用、软件源、OpenWrt CI、安装脚本集成、iStore 材料 | 1 |
| 3 | NAS：群晖、威联通、飞牛、unRAID、CasaOS、TrueNAS | 第 1 期 |
| 4 | Proxmox、Helm、包管理器、各平台文档 | 第 1 期 |
