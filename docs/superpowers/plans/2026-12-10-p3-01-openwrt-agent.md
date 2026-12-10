# 第 3 期计划 1：OpenWrt 采集端 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 让 `ovp-agent` 在 OpenWrt / ImmortalWrt / iStoreOS 上作为 `omniviewplus-agent` 包运行：精简构建发布物、内存盘上的状态文件、路由器采集器（WAN、多线、连接数、Wi-Fi 客户端数、DHCP 租约数）、两条新的默认告警规则、网页「路由器」标签页，以及预编译二进制的 OpenWrt 包与哈希更新工具。

**Architecture:** 采集端新增三个小包：`agent/status`（状态文件的原子写入与 30 秒刷新）、`agent/wanping`（绑定到 WAN 设备的 ICMP 发送器和独立于上报间隔的 30 秒探测循环）、以及 `agent/collector` 里的 `router` 采集器（经 `agent/execx` 以固定参数调用 `ubus` 命令行、解析 JSON，读 `/proc` 与 `/tmp/dhcp.leases`）。第 1 期的连接循环只加两个回调（断线、上报已发出），`serve` 只加几行装配。服务端只加一个一次性种子函数；网页在第 2 期的深度监控标签栏里加一个只在有路由器指标时出现的标签页。OpenWrt 包只放置二进制、把 UCI 配置转成 `OVP_*` 环境变量、注册 procd 服务，不含业务逻辑。

**Tech Stack:** Go 1.26（`CGO_ENABLED=0`）、`golang.org/x/net/icmp`（第 2 期白名单）、`golang.org/x/sys/unix`（`SO_BINDTODEVICE`）、GoReleaser v2（≥ 2.20）、OpenWrt 包 Makefile（`rules.mk` / `package.mk`，24.10 出 ipk，25.12 出 apk）、procd、POSIX sh、Vue 3 + TypeScript + Vitest（直接使用第 1 期网页模块与第 2 期网页公共件）。

**本计划依据：**
- [第 3 期规格](../specs/2026-12-10-phase-3-packaging-spec.md) 第 2 节（采集端增量）、3.1（`omniviewplus-agent`）、3.4（测试中与本包相关的部分）、8（验收）、9（拆分）。
- [第 1 期规格](../specs/2026-12-10-phase-1-core-spec.md) 第 5、7、13、14 节与 19–19.3。
- [第 2 期规格](../specs/2026-12-10-phase-2-deep-monitoring-spec.md) 第 4 节（`agent/execx`、`ovp_lite`）、5.1（ICMP）、7.2.1（`ExpectedInterval`）。
- [调研报告](../../research/2026-12-10-competitive-research.md) 6.1 与第 9 节。

**外部事实（编写本计划时已对照一手来源核实，2026-12-10）：**

| 事实 | 来源 |
|---|---|
| OpenWrt 25.12 用 apk-tools v3（ADB 格式），包版本为 `<PKG_VERSION>-r<PKG_RELEASE>`，只接受 `X.Y.Z` 形式的版本号；24.10 仍为 ipk | <https://openwrt.org/releases/25.12/changelog-25.12.0>、<https://github.com/meow-rs/meow-rs/pull/713> |
| 同一份包 Makefile 由 SDK 自动产出 ipk 或 apk；`Package/<名>/conffiles` 中**在包内不存在的路径**（例如目录 `/etc/omniviewplus/`）会被写进 `lib/upgrade/keep.d/<包名>`；apk 的 conffiles 校验和写进 `lib/apk/packages/<包名>.conffiles_static` | <https://raw.githubusercontent.com/openwrt/openwrt/openwrt-25.12/include/package-pack.mk> |
| `sysupgrade` 保留 `/etc/sysupgrade.conf` 与 `/lib/upgrade/keep.d/*` 里的路径（用 `find` 展开，目录会递归保留），另加「已修改的」包 conffiles | <https://raw.githubusercontent.com/openwrt/openwrt/openwrt-25.12/package/base-files/files/sbin/sysupgrade> |
| 预编译二进制包要设 `STRIP:=:`、`RSTRIP:=:`，否则 OpenWrt 的 `sstrip` 可能损坏已剥离的二进制；用自定义 `Build/Prepare` 解开不带顶层目录的 tar 包，`Build/Compile` 为空 | Beszel 的 OpenWrt 包 <https://github.com/vernette/beszel-agent-openwrt>（`beszel-agent/Makefile`）及其 PR #14 |
| Kconfig 符号 `arm_v7`、`x86_64`、`aarch64`、`mipsel`、`mips`、`riscv64`、`i386` 可用于 `DEPENDS:=@(...)`；`.config` 中的 `CONFIG_arm_v7` 在包 Makefile 解析时可用 | <https://raw.githubusercontent.com/openwrt/openwrt/openwrt-25.12/target/Config.in>、OpenWrt `golang-package.mk` 的 `GO_ARCH_DEPENDS` 写法 |
| procd：`procd_set_param env K=V …`（表，`procd_append_param env` 追加）、`respawn <阈值> <超时> <重试>`（重试 0 为无限）、`stdout 1`/`stderr 1` 进系统日志、`file <路径>`、`procd_add_reload_trigger <配置名>` | <https://raw.githubusercontent.com/openwrt/openwrt/openwrt-25.12/package/system/procd/files/procd.sh> |
| UCI 助手：`config_load <配置>`、`config_get <变量> <节> <选项> [默认]`、`config_get_bool`（`1/on/true/yes/enabled` 为真）；`default_postinst` 安装后对 `/etc/init.d/*` 执行 `enable` 与 `start`，`default_prerm` 执行 `stop` 与 `disable` | <https://raw.githubusercontent.com/openwrt/openwrt/openwrt-25.12/package/base-files/files/lib/functions.sh> |
| `ubus call network.interface dump` 形如 `{"interface":[{"interface":"wan","up":true,…}]}`；`up`、`pending`、`available`、`autostart`、`dynamic` 总是输出；`uptime`、`l3_device`、`ipv4-address`、`ipv6-address`、`route` 等只在接口处于 up 时输出；路由项含 `target`、`mask`、`nexthop`、`source` | <https://github.com/openwrt/netifd/blob/master/ubus.c>（`netifd_dump_status`、`netifd_handle_dump`） |
| `ubus call iwinfo assoclist '{"device":"<ifname>"}'` 返回 `{"results":[{…每个站点…}]}`（不带 `mac` 参数时）；`iwinfo` 对象由 `rpcd-mod-iwinfo` 提供 | <https://github.com/openwrt/rpcd/blob/master/iwinfo.c> |
| `ubus call network.wireless status` 按 radio 输出 `{up, pending, autostart, disabled, retry_setup_failed, config, interfaces:[{section, ifname, config:{mode, ssid, …}, vlans, stations}]}`；`ifname` 只在接口真正建好后出现 | <https://github.com/openwrt/netifd/issues/26>、<https://github.com/openwrt/openwrt/issues/24956> |
| `ubus call mwan3 status` 返回 `{"interfaces":{"wan":{"status":"online","enabled":true,"running":true,"tracking":"active","track_ip":[…]},…}}`；rpcd ucode 插件在状态文件为空时会输出非法 JSON `nan` | <https://github.com/FaserF/ha-openwrt/issues/205>、<https://github.com/openwrt/packages/issues/29653> |
| GoReleaser v2 构建项支持 `tags:`（构建标签）、`gomips`（默认 `hardfloat`）、`go386`（默认 `sse2`） | <https://goreleaser.com/customization/builds/go/> |
| iStoreOS 25.12（基于 OpenWrt 25.12.5，正式版 `25.12.5-20260911`）起用 apk；24.10 及更早为 ipk，且不支持保留配置从 24.10 升级到 25.12 | <https://github.com/istoreos/istoreos/discussions/3034>、<https://www.koolcenter.com/t/topic/28135> |
| Docker 镜像标签 `openwrt/rootfs:x86_64-v24.10.8`、`openwrt/rootfs:x86_64-v25.12.6` 存在；`openwrt/sdk` 用同样的命名，工作目录 `/builder` | <https://hub.docker.com/r/openwrt/rootfs/tags>、<https://github.com/openwrt/docker> |

**未亲测、由 Task 1 / Task 15 / Task 16 在执行时确认的：** nFPM 生成的 apk 在 25.12 上被拒（目前只有第三方报告「`v2 package format error`」）；`openwrt/sdk` 的上述两个标签可直接构建本包；四个 ubus 夹具与真机输出逐字段一致；`SO_BINDTODEVICE` 在真机多 WAN 下按接口出站。

## Global Constraints

- Go 模块 `github.com/tsix2019/omniviewplus`，单一模块；`go.mod` 写 `go 1.26`；编译一律 `CGO_ENABLED=0`。
- 依赖：本计划不引入白名单外的依赖。可用：标准库、`golang.org/x/net`（`icmp`、`ipv4`、`ipv6`，第 2 期规格第 2 节为 ICMP 列入白名单）、`golang.org/x/sys`（第 1 期已用）。
- 依赖方向：`agent/*` 只导入 `proto/*`、`internal/*` 与其他 `agent/*` 包，不得导入 `hub/*`。
- 外部命令只经 `agent/execx`：命令名与参数写死；唯一来自外部的参数是 `ubus` 自己列出的 Wi-Fi 接口名，经正则校验后用 `encoding/json` 编进 `{"device":"…"}`，不经 shell。
- 不采集任何客户端的 MAC、IP、主机名：解析结构体里不声明这些字段，测试扫描样本标签确认不含夹具中的 MAC。
- 路由器上运行期不写闪存：状态文件只写 `OVP_STATUS_FILE`（OpenWrt 上为 `/var/run/ovp-agent/status.json`，内存盘）；`/etc/omniviewplus` 只在首次登记（`state.json`、`machine-id`）时写入。
- 资源目标：MIPS / ARMv7 上常驻内存 ≤ 约 15MB；精简版二进制 ≤ 约 8MB（`-ldflags "-s -w"`）。
- 时间：所有调度经 `internal/clock`；测试不用固定 `sleep`（用通道、`(*clock.Fake).BlockUntil` 或有截止时间的轮询）。
- 规格数值（照抄规格第 2 节）：`OVP_STATUS_FILE` 默认空（不写）；设置后每 30 秒及状态变化时原子写入，键为 `version`、`pid`、`connected`、`device_id`、`hub`、`last_error`、`last_report_at`、`updated_at`；`OVP_WAN_PING_TARGETS` 默认 `223.5.5.5,1.1.1.1`；WAN 探测每 30 秒一次、与上报间隔无关、每目标 3 包；默认全局规则 `wan.up` < 1（critical）、`wan.loss_pct` > 20（warning，持续 120 秒）。
- 指标名与标签（规格 2.3）：`wan.up`（接口名）、`wan.latency_ms` / `wan.loss_pct`（`接口名:目标`）、`wan.mwan3_online`（接口名）、`conntrack.count`、`conntrack.max`、`wifi.clients`（`radio:ssid`）、`dhcp.leases`。
- 精简构建：发布物 `ovp-agent-lite_<version>_linux_<arch>.tar.gz`，构建标签 `ovp_lite`，`-ldflags "-s -w"`；架构 `armv7`、`mipsle`、`mips`、`riscv64`、`386`。OpenWrt 包在 `x86_64`、`aarch64` 用完整版，其余用精简版。
- OpenWrt 包（规格 3.1）：目录 `packaging/openwrt/omniviewplus-agent/`；`USE_PROCD=1`、`START=95`；`enabled` 为 0 或 `hub` 为空时不启动；固定 `OVP_INSTALL_TYPE=package`、`OVP_STATE_DIR=/etc/omniviewplus`、`OVP_STATUS_FILE=/var/run/ovp-agent/status.json`；`procd_set_param respawn 3600 5 0`；`procd_add_reload_trigger omniviewplus`；标准输出与错误输出进系统日志；conffiles 为 `/etc/config/omniviewplus`、`/etc/omniviewplus/`；依赖 `ca-bundle`；不在 SDK 内编译 Go。
- 网页：所有文案走语言包，`web/src/i18n/zh-CN.json` 与 `en.json` 键完全一致；直接使用第 1 期网页模块（`@/api/client`、`@/api/sse`、`@/components/GlassCard.vue`、`StatusPill.vue`、`RangeSelect.vue`、测试用 `@/test/mount`）与第 2 期网页的公共组件，不新增前端依赖。
- 后端测试或构建涉及 `hub/webui`、`hub/cmd/ovp-hub` 时带 `-tags nowebui`。
- 代码标识符、注释、日志、提交信息用英文；提交信息用约定式提交。每个源文件不加许可证头。
- 不在本计划：`luci-app-omniviewplus`、软件源与签名、OpenWrt SDK 的 CI 工作流、`install.sh` 的 OpenWrt 集成、iStore 材料（均为第 3 期计划 2）；OpenWrt 安装文档页 `site/guide/install-openwrt.md`（规格第 6 节归计划 2，见规格澄清 9）；NAS 与其他平台。

---

## 文件结构

`C` 新建，`M` 修改。

```
proto/metrics/
  names_p3.go                          C  路由器指标名常量与 Router()
  names_p3_test.go                     C

agent/
  execx/…                              C  仅当第 2 期计划 1 未执行时（Task 2）
  config/config.go                     M  StatusFile、WANPingTargets 字段；options()；Validate()；PingTargets()
  config/router_test.go                C
  status/status.go                     C  File、Write、Read、Writer（30 秒与变化时写入）
  status/status_test.go                C
  transport/client.go                  M  Options.OnDisconnect、Options.OnReportSent；writeReport、afterFailure
  transport/hooks_test.go              C
  wanping/wanping.go                   C  Job、Result、Pinger、常量
  wanping/prober.go                    C  Prober：每 30 秒一轮、结果过期
  wanping/echo.go                      C  ICMP 回显循环（与第 2 期 sockPinger 同语义）
  wanping/device_linux.go              C  NewDevicePinger：原始套接字 + SO_BINDTODEVICE
  wanping/device_other.go              C  非 Linux：返回 nil
  wanping/prober_test.go               C
  wanping/device_linux_test.go         C  回环口实测（无权限时跳过）
  collector/router_ubus.go             C  ubus JSON 解析（纯函数）
  collector/router_ubus_test.go        C
  collector/router.go                  C  routerCollector、RouterOptions、SetRouterOptions、注册
  collector/router_test.go             C
  collector/testdata/router/…          C  ubus 输出夹具、dhcp.leases
  collector/flavor_full.go             C  //go:build !ovp_lite   Flavor = "full"
  collector/flavor_lite.go             C  //go:build ovp_lite    Flavor = "lite"
  collector/flavor_test.go             C
  cmd/ovp-agent/router.go              C  setupRouter
  cmd/ovp-agent/run.go                 M  serve 中装配路由器选项与状态文件
  cmd/ovp-agent/diagnose.go            M  setupRouter（不发包）与构建类型一行
  cmd/ovp-agent/router_status_test.go  C

hub/alert/
  seed_v3.go                           C  SeedRulesV3（wan.up、wan.loss_pct）
  seed_v3_test.go                      C
  seed_v3_blackbox_test.go             C
  <引擎 load 所在文件>                  M  调用 SeedRulesV3

web/src/
  models/router.ts                     C  hasRouterMetrics、wanRows、wifiRows、conntrackUsage
  models/router.test.ts                C
  models/capabilities.ts               M  DEEP_TABS 加 'router'；deepTabState 加分支
  components/deep/RouterTab.vue        C
  components/deep/RouterTab.test.ts    C
  components/deep/tabs.ts              M  DEEP_TAB_COMPONENTS 末尾追加 router（带 visible）
  i18n/en.json、zh-CN.json             M  deep.tabs.router、routerTab.*

.goreleaser.yaml                       M  agent-lite 构建与压缩包

packaging/openwrt/
  omniviewplus-agent/Makefile          C
  omniviewplus-agent/files/omniviewplus.config  C
  omniviewplus-agent/files/omniviewplus.init    C
  omniviewplus-agent/test/init_test.sh C  procd 脚本的离线测试（打桩 procd 与 UCI 函数）
  update-hashes.sh                     C  下载并验签 SHA256SUMS，调用 openwrthash
scripts/openwrthash/main.go            C  改写 Makefile 的 PKG_VERSION、PKG_RELEASE 与逐架构哈希
scripts/openwrthash/main_test.go       C

site/reference/agent-config.md         M  两个新配置项、router 采集器
site/zh/reference/agent-config.md      M  同上（中文）
docs/research/2026-12-10-competitive-research.md  M  第 9 节结论（Task 1）
docs/verification/p3-openwrt-agent.md  C  真机验证清单与记录
```

设计要点（各任务的实现者只看得到自己的任务，这里是全局视图）：

1. **路由器采集器自成一体。** 它不依赖第 2 期 `deep.go` 的 `deepBase`、`refresher`、`unsupportedOnly`，因此本计划在第 2 期之前或之后执行都能编译。它有自己的选项结构 `RouterOptions` 与 `SetRouterOptions`，命名与第 2 期的 `DeepOptions` 不冲突。
2. **ubus 调用节流。** 采集器在加速上报期（1 秒间隔）也最多每 10 秒调用一次 `ubus`，其间回放上次的结果，避免在 MIPS 路由器上每秒起 5 个进程。`/proc` 与 `dhcp.leases` 每次都读（很便宜）。
3. **WAN 探测独立运行。** `wanping.Prober` 自己每 30 秒一轮（规格要求与上报间隔无关），采集器只把「当前 WAN 接口 × 目标」的任务表交给它，并在每次上报时取出未过期（≤ 90 秒）的结果。因此慢指标的无数据判定不需要给 `wan.` 增加 `ExpectedInterval`（规格澄清 4）。
4. **WAN 的识别是粘性的。** 接口一旦被认作 WAN（有默认路由、名为 `wan`、或被 mwan3 管理），在进程生命期内一直上报 `wan.up`；接口掉线时 netifd 不再输出它的路由，粘性保证此时上报的是 `wan.up=0` 而不是没有数据。
5. **状态文件与连接循环解耦。** 连接循环只调用两个新回调和已有的 `OnWelcome`；`status.Writer` 自己持有状态、自己按 30 秒节拍写文件，所有方法对 nil 接收者安全，未设置 `OVP_STATUS_FILE` 时 `serve` 里拿到的就是 nil。

---

### Task 0: 复核前提

本任务不产出代码，只确认本计划引用的既有符号与文件；结果记进本任务的「复核记录」（写在提交说明里即可）。**任一项与预期不符：停下，按「不一致时」一列处理后再继续。**

**Files:** 无。

**Interfaces:**
- Consumes：第 1 期全部 8 份计划的产物；第 2 期计划 1、2、3、6 的产物（可能尚未执行，见下表「不一致时」）。
- Produces：下表 R1–R20 的确认结果；对 R9、R10、R11、R16、R18 记下「已存在 / 需本计划补齐」。

- [ ] **Step 1: 逐项确认**

| # | 依赖 | 确认命令 | 预期 | 不一致时 |
|---|---|---|---|---|
| R1 | `agent/config.Config` 字段与 `options()`、`Validate()` | `grep -n 'func (c \*Config) options\|func (c \*Config) Validate\|PublicIPURL  string' agent/config/config.go` | 三处都能找到 | 停下，按实际写法调整 Task 3 |
| R2 | 采集器接口与注册 | `go doc ./agent/collector Collector; go doc ./agent/collector Register` | `Name() string`、`Unsupported() []string`、`Collect(ctx, elapsed, out []Sample) ([]Sample, error)`；`func Register(c Collector)` | 停下 |
| R3 | 状态文件与指纹文件名 | `grep -n '"state.json"\|"machine-id"' agent/state/*.go` | `state.json`、`machine-id` | 按实际文件名改 Task 13 的 init 脚本与 Task 16 的清单 |
| R4 | 连接循环选项与两个函数 | `grep -n 'OnWelcome   func\|func (c \*Client) writeReport\|func (c \*Client) afterFailure' agent/transport/client.go` | 三处都能找到 | 停下 |
| R5 | 测试夹具 | `grep -n 'func newHarness\|func (h \*harness) connect\|func (c \*hubConn) drop' agent/transport/fakehub_test.go` | 三处都能找到 | 停下 |
| R6 | `serve` 的装配锚点 | `grep -n 'probe.ParseAllowlist(cfg.ProbeAllow)\|collector.NewRunner(\|OnWelcome: func\|welcomeOnce.Do\|log.Info("starting"' agent/cmd/ovp-agent/run.go` | 五处都能找到 | 按实际位置调整 Task 9 Step 3 的插入点 |
| R7 | `diagnose` 的锚点 | `grep -n 'cols := collector.Enabled(cfg.Collectors)\|platform:   ' agent/cmd/ovp-agent/*.go` | 两处都能找到 | 同上 |
| R8 | 时钟 | `go doc ./internal/clock Fake.BlockUntil` | `func (f *Fake) BlockUntil(n int)` | 停下 |
| R9 | `agent/execx` | `go doc ./agent/execx Runner; go doc ./agent/execx/execxtest Fake.Set` | `Look`、`Run`、`Sample` 三个方法；`Set(cmdline string, stdout string, exitCode int)` | 不存在：执行 Task 2；存在但签名不同：停下 |
| R10 | `ovp_lite` 标签是否已有人使用 | `grep -rln 'go:build.*ovp_lite' agent/ \|\| echo NONE` | 第 2 期计划 1 已执行时列出 `stub_lite.go` 等；否则 `NONE` | `NONE` 时照常执行 Task 10（它新建的两个文件让标签生效） |
| R11 | `golang.org/x/net` | `grep -n 'golang.org/x/net ' go.mod \|\| echo NONE` | 有版本行，或 `NONE` | `NONE`：Task 6 Step 1 执行 `go get golang.org/x/net@latest` |
| R12 | 指标名校验 | `go doc ./proto/validate MetricName` | `func MetricName(s string) bool` | 停下 |
| R13 | `.goreleaser.yaml` 的采集端构建与压缩包 | `grep -nE '^\s+- id: agent$\|name_template: "ovp-agent_' .goreleaser.yaml` | `builds` 与 `archives` 各一个 `id: agent`；压缩包名模板 `ovp-agent_{{ .Version }}_{{ .Os }}_{{ .Arch }}{{ if .Arm }}v{{ .Arm }}{{ end }}` | 按实际模板调整 Task 10 的 lite 模板（保持同一写法，只把前缀换成 `ovp-agent-lite_`） |
| R14 | 签名校验命令 | `grep -n 'case "verify"' internal/ghrelease/cmd/relsign/main.go` | 能找到 | 停下（Task 14 的脚本依赖它） |
| R15 | 告警引擎的种子调用点 | `grep -n 'seedDefaultRules(ctx\|SeedRulesV2(ctx' hub/alert/*.go` | `load` 里有 `seedDefaultRules`；第 2 期计划 3 已执行时还有 `SeedRulesV2` | 停下 |
| R16 | `seed.rules.v3` 未被占用 | `grep -rn 'seed.rules.v3' hub/ \|\| echo FREE` | `FREE` | 被占用：Task 11 改用 `seed.rules.v4`（全任务一致替换） |
| R17 | `alert_rules` 列 | `grep -n 'CREATE TABLE alert_rules' -A 20 hub/store/migrations/0001_init.sql` | 含 `name, scope_type, scope_value, kind, metric, label, op, threshold, recover_threshold, duration_sec, severity, repeat_sec, channel_ids, enabled, created_at` | 按实际列改 Task 11 的 `INSERT` |
| R18 | 第 2 期网页的深度监控区 | `ls web/src/components/deep/tabs.ts web/src/components/deep/DeviceDeepSection.vue web/src/components/deep/MetricPanel.vue web/src/models/capabilities.ts web/src/test/mount.ts && grep -n "visible?: (latest: LatestValue\[\], device: Device) => boolean" web/src/components/deep/tabs.ts` | 五个文件都存在，`grep` 命中一行 | 不存在：Task 12 暂缓，等第 2 期计划 6 的 Task 1–6 合入后再做（其余任务不受影响）；在本计划 PR 描述里写明 |
| R19 | 采集端配置参考页 | `ls site/reference/agent-config.md site/zh/reference/agent-config.md` | 都存在 | 停下 |
| R20 | Docker 与 OpenWrt 镜像 | `docker version --format '{{.Server.Version}}'; docker manifest inspect openwrt/sdk:x86_64-v24.10.8 >/dev/null && echo SDK24 OK; docker manifest inspect openwrt/sdk:x86_64-v25.12.6 >/dev/null && echo SDK25 OK; docker manifest inspect openwrt/rootfs:x86_64-v24.10.8 >/dev/null && echo ROOT24 OK; docker manifest inspect openwrt/rootfs:x86_64-v25.12.6 >/dev/null && echo ROOT25 OK` | 四行 `OK` | 某标签不存在：到 <https://hub.docker.com/r/openwrt/sdk/tags> 选同一大版本的最新 `x86_64-v24.10.*` / `x86_64-v25.12.*`，在 Task 1、15 中全文替换；没有 Docker：Task 1 Step 3 与 Task 15 记为「未执行」并在 PR 描述中说明 |

- [ ] **Step 2: 全量基线**

Run: `go build ./... && go test ./agent/... ./proto/... && go test -tags nowebui ./hub/alert/...`
Expected: 全部 `ok`。基线不绿时先修好基线，不要在红的基线上开始。

---

### Task 1: 核实调研未决事项（OpenWrt 打包）并回写调研报告

规格要求「调研报告中标为未核实的打包事项必须在对应任务开头核实，结论回写到调研报告」。与本计划相关的是第 9 节前两项，以及 6.1 中关于 apk 打包与 Makefile 约定的判断。编写本计划时已查到的结论见文首「外部事实」表；本任务在执行时复查并写入调研报告。

**Files:**
- Modify: `docs/research/2026-12-10-competitive-research.md`（第 9 节）

**Interfaces:**
- Consumes：文首「外部事实」表中的 URL；Docker（可选）。
- Produces：调研报告第 9 节中两项改为「已核实」并附来源；新增一条「OpenWrt 预编译二进制包的 Makefile 约定」结论。后续 Task 13、15 依赖这些结论。

- [ ] **Step 1: 复查 iStoreOS 的切换版本**

打开 <https://github.com/istoreos/istoreos/discussions/3034>（25.12.5-20260911 更新日志）与 <https://github.com/istoreos/istoreos/discussions/3008>（25.12 测试与反馈）。
Expected：页面写明 25.12 基于 OpenWrt 25.12.x、包管理器为 apk、不支持保留配置从 24.10 升级。若已有更新的正式版，记下其版本号与日期（以最新正式版为准）。

- [ ] **Step 2: 复查 Makefile 约定**

打开 <https://raw.githubusercontent.com/openwrt/openwrt/openwrt-25.12/include/package-pack.mk>，搜索 `conffiles`、`keep.d`、`RSTRIP`。
Expected：能看到 conffiles 中不存在于包内的条目被写入 `lib/upgrade/keep.d/$(1)`；apk 分支生成 `.conffiles_static`；`$(RSTRIP) $$(IDIR_$(1))` 在打包前执行。再打开同分支的 `openwrt-24.10/include/package-pack.mk`（或 24.10 的 `include/package-ipkg.mk`），确认 24.10 的 ipk 路径对 conffiles 的处理相同（keep.d 逻辑存在）。若 24.10 没有 keep.d 逻辑，在 Task 13 的 Makefile 中改为显式安装 `/lib/upgrade/keep.d/omniviewplus-agent`（内容一行 `/etc/omniviewplus/`），并在本步骤的结论里写明。

- [ ] **Step 3: 实测 nFPM 的 apk 能否在 25.12 安装（需要 Docker）**

在一个新建的空目录里执行：

```bash
mkdir -p /tmp/nfpm-check && cd /tmp/nfpm-check
printf '#!/bin/sh\necho hello\n' > hello.sh
cat > nfpm.yaml <<'EOF'
name: ovp-nfpm-check
arch: x86_64
version: 1.0.0
release: 1
maintainer: check <check@example.invalid>
description: probe whether apk-tools v3 accepts an nFPM apk
contents:
  - src: ./hello.sh
    dst: /usr/bin/ovp-nfpm-check
    file_info:
      mode: 0755
EOF
go run github.com/goreleaser/nfpm/v2/cmd/nfpm@latest pkg --packager apk --target ./check.apk
docker run --rm -v /tmp/nfpm-check:/w:ro openwrt/rootfs:x86_64-v25.12.6 sh -c 'apk add --allow-untrusted /w/check.apk; echo "exit=$?"'
```

Expected：`apk add` 失败，输出含 `v2 package format error`（或同义的格式错误），末行 `exit=` 后非 0。若意外成功，把结论改为「nFPM 的 apk 可装」，并在 PR 描述里提醒计划 2 重新评估是否仍需 SDK 出 apk（本计划的包 Makefile 不受影响）。

- [ ] **Step 4: 回写调研报告第 9 节**

在 `docs/research/2026-12-10-competitive-research.md` 第 9 节，把前两条：

```markdown
- iStoreOS 切换到 apk 的具体版本
- nFPM 生成的 apk 能否在 OpenWrt 25.12 上安装
```

替换为（日期与版本号按 Step 1、3 的实际结果填写；下面是编写本计划时查到的值）：

```markdown
- ~~iStoreOS 切换到 apk 的具体版本~~ **已核实（2026-12-10）**：iStoreOS 25.12（基于 OpenWrt 25.12.5，正式版 25.12.5-20260911）起使用 apk，24.10 及更早为 ipk；官方不支持保留配置从 24.10 升级到 25.12。来源：<https://github.com/istoreos/istoreos/discussions/3034>、<https://www.koolcenter.com/t/topic/28135>
- ~~nFPM 生成的 apk 能否在 OpenWrt 25.12 上安装~~ **已核实（2026-12-10）**：不能。nFPM 产出 Alpine v2 格式（tar.gz 段 + `.PKGINFO`），OpenWrt 25.12 的 apk-tools 3.0.x 只接受 ADB 格式，安装时报 `v2 package format error`。apk 包用 OpenWrt SDK（或 apk-tools 3 的 `apk mkpkg`）构建。来源：<https://github.com/meow-rs/meow-rs/pull/713> 与本项目在 `openwrt/rootfs:x86_64-v25.12.6` 中的实测
- **OpenWrt 预编译二进制包的 Makefile 约定（2026-12-10 核实）**：同一份 Makefile 由 24.10 SDK 出 ipk、25.12 SDK 出 apk；版本号须为 `X.Y.Z`（apk 显示为 `X.Y.Z-rN`），预发布版本不出 OpenWrt 包；`STRIP:=:`、`RSTRIP:=:` 防止 `sstrip` 损坏已剥离的 Go 二进制；自定义 `Build/Prepare` 解开不带顶层目录的发布物，`Build/Compile` 为空；conffiles 中包内不存在的路径（如状态目录 `/etc/omniviewplus/`）会自动写进 `/lib/upgrade/keep.d/<包名>`，系统升级时整个目录被保留。来源：OpenWrt `include/package-pack.mk`、`package/base-files/files/sbin/sysupgrade`（openwrt-25.12 分支）、<https://github.com/vernette/beszel-agent-openwrt>
```

Step 3 没有 Docker 无法实测时，第二条的结论写为「第三方实测报告不能（来源同上），本项目未亲测」，并在 Task 15 有 Docker 的环境里补测。

- [ ] **Step 5: 提交**

```bash
git add docs/research/2026-12-10-competitive-research.md
git commit -m "docs(research): record OpenWrt apk and iStoreOS packaging findings"
```

---

### Task 2: 前置补齐：`agent/execx`（仅当 Task 0 的 R9 为「不存在」）

第 3 期规格第 9 节：`agent/execx` 若尚不存在则在本计划内建立，与第 2 期规格第 4 节的定义一致（固定参数不经 shell、超时 20 秒、输出上限 4MiB、命令不存在返回专用错误）。下面的代码与第 2 期计划 1 的 Task 3 逐字相同，因此第 2 期计划 1 之后执行时遇到这三个文件已存在，直接跳过它的 Task 3 即可。**R9 为「已存在」时跳过本任务。**

**Files:**
- Create: `agent/execx/execx.go`
- Create: `agent/execx/execx_test.go`
- Create: `agent/execx/execxtest/fake.go`

**Interfaces:**
- Consumes: 无（只用标准库）。
- Produces（包 `execx "github.com/tsix2019/omniviewplus/agent/execx"`）：
  - 常量 `DefaultTimeout = 20 * time.Second`、`DefaultMaxOutput = 4 << 20`
  - `var ErrNotFound = errors.New("execx: command not found")`
  - `type Result struct { Stdout []byte; ExitCode int; Truncated bool }`
  - `type Runner interface { Look(name string) bool; Run(ctx context.Context, name string, args ...string) (Result, error); Sample(ctx context.Context, d time.Duration, name string, args ...string) (Result, error) }`：`Run` 在命令不存在时返回 `ErrNotFound`；**非零退出码不是错误**（见 `Result.ExitCode`）；超时返回包装了 `context.DeadlineExceeded` 的错误
  - `type OS struct { Timeout time.Duration; MaxOutput int }`（零值用默认值）；`func Default() Runner`
- Produces（包 `execxtest`）：`type Fake`、`func New() *Fake`、`(*Fake).Set(cmdline string, stdout string, exitCode int)`（`cmdline` 为命令名与参数以单个空格连接）、`(*Fake).SetMissing(name string)`、`(*Fake).Count(prefix string) int`；未登记的命令名视为不存在。

- [ ] **Step 1: 写失败的测试**

Create `agent/execx/execx_test.go`:

```go
package execx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// TestMain doubles as a helper process: when EXECX_HELPER is set the test
// binary behaves like a small external command instead of running tests.
func TestMain(m *testing.M) {
	switch os.Getenv("EXECX_HELPER") {
	case "":
		os.Exit(m.Run())
	case "echo":
		fmt.Print(strings.Join(os.Args[1:], "|"))
		os.Exit(0)
	case "exit3":
		fmt.Print("partial")
		os.Exit(3)
	case "flood":
		chunk := strings.Repeat("x", 64<<10)
		for i := 0; i < 80; i++ { // 5 MiB
			fmt.Print(chunk)
		}
		os.Exit(0)
	case "hang":
		fmt.Println("tick")
		os.Stdout.Sync()
		time.Sleep(time.Hour) // helper process only; the test kills it
	case "locale":
		fmt.Print(os.Getenv("LC_ALL"))
		os.Exit(0)
	}
}

func self() string { return os.Args[0] }

func TestRunPassesArgsVerbatim(t *testing.T) {
	t.Setenv("EXECX_HELPER", "echo")
	res, err := OS{}.Run(context.Background(), self(), "a b", "$HOME;rm -rf /", "--x=1")
	if err != nil {
		t.Fatal(err)
	}
	if got := string(res.Stdout); got != "a b|$HOME;rm -rf /|--x=1" {
		t.Fatalf("args were altered: %q", got)
	}
	if res.ExitCode != 0 || res.Truncated {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestRunNonZeroExitIsNotAnError(t *testing.T) {
	t.Setenv("EXECX_HELPER", "exit3")
	res, err := OS{}.Run(context.Background(), self())
	if err != nil {
		t.Fatalf("non-zero exit must not be an error: %v", err)
	}
	if res.ExitCode != 3 || string(res.Stdout) != "partial" {
		t.Fatalf("unexpected result: code=%d out=%q", res.ExitCode, res.Stdout)
	}
}

func TestRunMissingCommand(t *testing.T) {
	r := OS{}
	if r.Look("ovp-definitely-missing-command") {
		t.Fatal("Look reported a missing command as present")
	}
	_, err := r.Run(context.Background(), "ovp-definitely-missing-command", "x")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	if !r.Look(self()) {
		t.Fatal("Look must accept an absolute path to an executable")
	}
}

func TestRunCapsOutput(t *testing.T) {
	t.Setenv("EXECX_HELPER", "flood")
	res, err := OS{MaxOutput: 1 << 20}.Run(context.Background(), self())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Stdout) != 1<<20 || !res.Truncated {
		t.Fatalf("len=%d truncated=%v, want 1MiB and truncated", len(res.Stdout), res.Truncated)
	}
}

func TestRunTimesOut(t *testing.T) {
	t.Setenv("EXECX_HELPER", "hang")
	_, err := OS{Timeout: 300 * time.Millisecond}.Run(context.Background(), self())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want deadline exceeded", err)
	}
}

func TestSampleReturnsPartialOutput(t *testing.T) {
	t.Setenv("EXECX_HELPER", "hang")
	res, err := OS{}.Sample(context.Background(), 500*time.Millisecond, self())
	if err != nil {
		t.Fatalf("Sample must not fail when it kills the command: %v", err)
	}
	if !strings.HasPrefix(string(res.Stdout), "tick") || res.ExitCode != -1 {
		t.Fatalf("unexpected result: code=%d out=%q", res.ExitCode, res.Stdout)
	}
}

func TestRunForcesCLocale(t *testing.T) {
	t.Setenv("EXECX_HELPER", "locale")
	t.Setenv("LC_ALL", "zh_CN.UTF-8")
	res, err := OS{}.Run(context.Background(), self())
	if err != nil {
		t.Fatal(err)
	}
	if string(res.Stdout) != "C" {
		t.Fatalf("LC_ALL = %q, want C", res.Stdout)
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./agent/execx/`
Expected: FAIL，`undefined: OS`。

- [ ] **Step 3: 实现 `execx.go`**

Create `agent/execx/execx.go`:

```go
// Package execx runs external helper commands for collectors. Commands are
// started directly (never through a shell) with fixed arguments, a timeout
// and an output cap.
package execx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"
)

const (
	DefaultTimeout   = 20 * time.Second
	DefaultMaxOutput = 4 << 20
)

// ErrNotFound is returned when the command does not exist. Collectors treat
// it as "unsupported until restart".
var ErrNotFound = errors.New("execx: command not found")

// Result is the outcome of a finished (or killed) command.
type Result struct {
	Stdout    []byte
	ExitCode  int  // -1 when the process was killed by Sample
	Truncated bool // output exceeded the cap and was cut
}

// Runner abstracts command execution so collectors can be tested with
// recorded outputs.
type Runner interface {
	// Look reports whether the command exists.
	Look(name string) bool
	// Run executes the command. A non-zero exit code is not an error.
	Run(ctx context.Context, name string, args ...string) (Result, error)
	// Sample runs a command that does not exit on its own for at most d,
	// kills it and returns the output captured so far.
	Sample(ctx context.Context, d time.Duration, name string, args ...string) (Result, error)
}

// OS runs real processes. The zero value uses the default limits.
type OS struct {
	Timeout   time.Duration
	MaxOutput int
}

// Default returns the Runner used in production.
func Default() Runner { return OS{} }

func (o OS) Look(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func (o OS) Run(ctx context.Context, name string, args ...string) (Result, error) {
	limit := o.Timeout
	if limit <= 0 {
		limit = DefaultTimeout
	}
	return o.run(ctx, limit, false, name, args)
}

func (o OS) Sample(ctx context.Context, d time.Duration, name string, args ...string) (Result, error) {
	return o.run(ctx, d, true, name, args)
}

func (o OS) run(parent context.Context, limit time.Duration, killOK bool, name string, args []string) (Result, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		return Result{}, ErrNotFound
	}
	max := o.MaxOutput
	if max <= 0 {
		max = DefaultMaxOutput
	}
	ctx, cancel := context.WithTimeout(parent, limit)
	defer cancel()

	out := &capWriter{max: max}
	cmd := exec.CommandContext(ctx, path, args...)
	// Parsers rely on untranslated output.
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	cmd.Stdout = out
	cmd.WaitDelay = 2 * time.Second
	runErr := cmd.Run()

	res := Result{Stdout: out.buf.Bytes(), Truncated: out.truncated}
	if runErr == nil {
		return res, nil
	}
	if ctx.Err() != nil {
		if killOK && parent.Err() == nil {
			res.ExitCode = -1
			return res, nil
		}
		return res, fmt.Errorf("execx: %s: %w", name, ctx.Err())
	}
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) {
		res.ExitCode = exitErr.ExitCode()
		return res, nil
	}
	return res, fmt.Errorf("execx: %s: %w", name, runErr)
}

// capWriter keeps at most max bytes and silently discards the rest so the
// child never blocks on a full pipe.
type capWriter struct {
	buf       bytes.Buffer
	max       int
	truncated bool
}

func (w *capWriter) Write(p []byte) (int, error) {
	room := w.max - w.buf.Len()
	if room <= 0 {
		w.truncated = w.truncated || len(p) > 0
		return len(p), nil
	}
	if len(p) > room {
		w.buf.Write(p[:room])
		w.truncated = true
		return len(p), nil
	}
	w.buf.Write(p)
	return len(p), nil
}
```

- [ ] **Step 4: 运行测试**

Run: `go test ./agent/execx/ -v`
Expected: 七个测试全部 PASS。

- [ ] **Step 5: 实现测试用假 Runner**

Create `agent/execx/execxtest/fake.go`:

```go
// Package execxtest provides a scripted execx.Runner for collector tests.
package execxtest

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/agent/execx"
)

// Fake answers commands with outputs registered through Set.
type Fake struct {
	mu      sync.Mutex
	outputs map[string]execx.Result
	names   map[string]bool
	missing map[string]bool
	calls   []string
}

// New returns an empty Fake: every command is missing until Set is called.
func New() *Fake {
	return &Fake{outputs: map[string]execx.Result{}, names: map[string]bool{}, missing: map[string]bool{}}
}

// Set registers the output for an exact command line ("name arg1 arg2").
func (f *Fake) Set(cmdline string, stdout string, exitCode int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.outputs[cmdline] = execx.Result{Stdout: []byte(stdout), ExitCode: exitCode}
	f.names[strings.SplitN(cmdline, " ", 2)[0]] = true
}

// SetMissing makes the command disappear.
func (f *Fake) SetMissing(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.missing[name] = true
}

// Count returns how many executed command lines start with prefix.
func (f *Fake) Count(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func (f *Fake) Look(name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.names[name] && !f.missing[name]
}

func (f *Fake) Run(_ context.Context, name string, args ...string) (execx.Result, error) {
	cmdline := strings.TrimSpace(name + " " + strings.Join(args, " "))
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.names[name] || f.missing[name] {
		return execx.Result{}, execx.ErrNotFound
	}
	f.calls = append(f.calls, cmdline)
	res, ok := f.outputs[cmdline]
	if !ok {
		return execx.Result{}, fmt.Errorf("execxtest: unexpected command: %s", cmdline)
	}
	return res, nil
}

func (f *Fake) Sample(ctx context.Context, _ time.Duration, name string, args ...string) (execx.Result, error) {
	return f.Run(ctx, name, args...)
}
```

- [ ] **Step 6: 确认可编译并提交**

Run: `go vet ./agent/execx/...`
Expected: 无输出。

```bash
git add agent/execx
git commit -m "feat(agent): add execx runner for external helper commands"
```

---

### Task 3: 路由器指标名与两个新配置项

**Files:**
- Create: `proto/metrics/names_p3.go`、`proto/metrics/names_p3_test.go`
- Modify: `agent/config/config.go`（`Config` 结构体、`options()`、`Validate()`，新增 `PingTargets()` 与两个常量）
- Create: `agent/config/router_test.go`

**Interfaces:**
- Consumes：`validate.MetricName(s string) bool`；第 1 期 `config.Load(args []string, getenv func(string) string) (*Config, error)`、`(*Config).Validate() error`、`(*Config).Save(path string) error`。
- Produces（包 `metrics`）：常量 `WANUp = "wan.up"`、`WANLatencyMS = "wan.latency_ms"`、`WANLossPct = "wan.loss_pct"`、`WANMwan3Online = "wan.mwan3_online"`、`ConntrackCount = "conntrack.count"`、`ConntrackMax = "conntrack.max"`、`WiFiClients = "wifi.clients"`、`DHCPLeases = "dhcp.leases"`；`func Router() []string`（按上列顺序的新切片）。
- Produces（包 `config`）：
  - `Config` 新字段 `StatusFile string`（YAML `status_file`，环境变量 `OVP_STATUS_FILE`，参数 `--status-file`，默认空）与 `WANPingTargets string`（YAML `wan_ping_targets`，环境变量 `OVP_WAN_PING_TARGETS`，参数 `--wan-ping-targets`，默认空表示用 `DefaultWANPingTargets`）
  - `const DefaultWANPingTargets = "223.5.5.5,1.1.1.1"`、`const MaxWANPingTargets = 4`
  - `func (c *Config) PingTargets() ([]netip.Addr, error)`：空串 → 默认两个地址；逗号分隔、去空白、去重；只接受 IP 字面量（不接受主机名，见规格澄清 3），拒绝未指定地址与组播地址；超过 4 个报错
  - `Validate()` 额外调用 `PingTargets()`，错误原样返回

- [ ] **Step 1: 写指标名的失败测试**

Create `proto/metrics/names_p3_test.go`:

```go
package metrics_test

import (
	"reflect"
	"testing"

	"github.com/tsix2019/omniviewplus/proto/metrics"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

func TestRouterMetricNames(t *testing.T) {
	want := []string{
		"wan.up", "wan.latency_ms", "wan.loss_pct", "wan.mwan3_online",
		"conntrack.count", "conntrack.max", "wifi.clients", "dhcp.leases",
	}
	got := metrics.Router()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Router() = %v, want %v", got, want)
	}
	for _, n := range got {
		if !validate.MetricName(n) {
			t.Errorf("%q is rejected by validate.MetricName", n)
		}
	}
	got[0] = "mutated"
	if metrics.Router()[0] != metrics.WANUp {
		t.Error("Router must return a fresh slice")
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./proto/metrics/ -run TestRouterMetricNames`
Expected: FAIL，`undefined: metrics.Router`。

- [ ] **Step 3: 实现**

Create `proto/metrics/names_p3.go`:

```go
package metrics

// Router metrics (phase 3 spec 2.3), reported by the agent's router collector
// on OpenWrt. The label of each metric is noted on the right.
const (
	WANUp          = "wan.up"           // logical interface, e.g. "wan"; 1 up, 0 down
	WANLatencyMS   = "wan.latency_ms"   // "<interface>:<target>"; average round trip in ms
	WANLossPct     = "wan.loss_pct"     // "<interface>:<target>"; percent of echo requests lost
	WANMwan3Online = "wan.mwan3_online" // logical interface; 1 when mwan3 reports it online
	ConntrackCount = "conntrack.count"  // no label
	ConntrackMax   = "conntrack.max"    // no label
	WiFiClients    = "wifi.clients"     // "<radio>:<ssid>"; associated stations
	DHCPLeases     = "dhcp.leases"      // no label; lines in /tmp/dhcp.leases
)

// Router returns the router metric names in a fixed order.
func Router() []string {
	return []string{
		WANUp, WANLatencyMS, WANLossPct, WANMwan3Online,
		ConntrackCount, ConntrackMax, WiFiClients, DHCPLeases,
	}
}
```

Run: `go test ./proto/metrics/`
Expected: `ok`。

- [ ] **Step 4: 写配置的失败测试**

Create `agent/config/router_test.go`:

```go
package config

import (
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLoadRouterKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("status_file: /from/file.json\nwan_ping_targets: 9.9.9.9\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load([]string{"--config", path}, env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.StatusFile != "/from/file.json" || c.WANPingTargets != "9.9.9.9" {
		t.Fatalf("file values not loaded: %+v", c)
	}
	c, err = Load([]string{"--config", path, "--wan-ping-targets", "8.8.8.8"},
		env(map[string]string{"OVP_STATUS_FILE": "/from/env.json", "OVP_WAN_PING_TARGETS": "1.0.0.1"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.StatusFile != "/from/env.json" {
		t.Errorf("StatusFile = %q, want env to beat file", c.StatusFile)
	}
	if c.WANPingTargets != "8.8.8.8" {
		t.Errorf("WANPingTargets = %q, want flag to beat env", c.WANPingTargets)
	}
}

func TestRouterKeysDefaultEmpty(t *testing.T) {
	c, err := Load([]string{"--config", writeFile(t, "")}, env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.StatusFile != "" || c.WANPingTargets != "" {
		t.Fatalf("defaults must be empty: %+v", c)
	}
}

func TestPingTargets(t *testing.T) {
	addrs := func(ss ...string) []netip.Addr {
		var out []netip.Addr
		for _, s := range ss {
			out = append(out, netip.MustParseAddr(s))
		}
		return out
	}
	ok := map[string][]netip.Addr{
		"":                            addrs("223.5.5.5", "1.1.1.1"),
		" 8.8.8.8 , 2400:3200::1 ,":   addrs("8.8.8.8", "2400:3200::1"),
		"1.1.1.1,1.1.1.1":             addrs("1.1.1.1"),
		"::ffff:9.9.9.9":              addrs("9.9.9.9"),
		"1.1.1.1,8.8.8.8,9.9.9.9,1.0.0.1": addrs("1.1.1.1", "8.8.8.8", "9.9.9.9", "1.0.0.1"),
	}
	for spec, want := range ok {
		c := &Config{WANPingTargets: spec}
		got, err := c.PingTargets()
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("PingTargets(%q) = %v, %v; want %v", spec, got, err, want)
		}
	}
	bad := []string{"dns.google", "0.0.0.0", "::", "224.0.0.1", "1.1.1.1,2.2.2.2,3.3.3.3,4.4.4.4,5.5.5.5", "10.0.0.0/8"}
	for _, spec := range bad {
		c := &Config{WANPingTargets: spec}
		if _, err := c.PingTargets(); err == nil {
			t.Errorf("PingTargets(%q) should fail", spec)
		}
	}
}

func TestValidateChecksPingTargets(t *testing.T) {
	c := Config{Hub: "https://mon.example.com", LogLevel: "info", ProbeAllow: "local", WANPingTargets: "router.lan"}
	err := c.Validate()
	if err == nil || !strings.Contains(err.Error(), "wan_ping_targets") {
		t.Fatalf("Validate = %v, want an error naming wan_ping_targets", err)
	}
}
```

- [ ] **Step 5: 运行，确认失败**

Run: `go test ./agent/config/ -run 'Router|PingTargets'`
Expected: 编译失败，`c.StatusFile undefined`。

- [ ] **Step 6: 修改 `agent/config/config.go`**

1）在导入列表里加 `"net/netip"`。

2）把 `Config` 结构体替换为下面的完整定义。**第 1 期之后的计划若已在结构体里加了字段（例如第 2 期计划 1 的 `DockerHost`、`Smartctl`、`ContainerLogs`），原样保留它们**，只新增最后两个字段：

```go
// Config holds every agent setting from spec section 7.2 plus later additions.
type Config struct {
	Hub          string `yaml:"hub"`
	Token        string `yaml:"token,omitempty"`
	TokenFile    string `yaml:"token_file,omitempty"`
	EnrollToken  string `yaml:"enroll_token,omitempty"`
	Name         string `yaml:"name,omitempty"`
	StateDir     string `yaml:"state_dir"`
	Collectors   string `yaml:"collectors"`
	ProbeAllow   string `yaml:"probe_allow"`
	CAFile       string `yaml:"ca_file,omitempty"`
	PublicIPURL  string `yaml:"public_ip_url,omitempty"`
	UpdateCheck  bool   `yaml:"update_check"`
	GitHubMirror string `yaml:"github_mirror,omitempty"`
	LogLevel     string `yaml:"log_level"`

	// Phase 3 (spec 2.2, 2.3).
	StatusFile     string `yaml:"status_file,omitempty"`      // OVP_STATUS_FILE; empty: no status file
	WANPingTargets string `yaml:"wan_ping_targets,omitempty"` // OVP_WAN_PING_TARGETS; empty: DefaultWANPingTargets

	// Path is the config file path in effect. It is never written to the file.
	Path string `yaml:"-"`
}
```

3）把 `options()` 替换为下面的完整函数（同样保留其他计划已追加的条目，本计划只追加最后两条）：

```go
func (c *Config) options() []option {
	return []option{
		{"OVP_HUB", "hub", "hub URL, e.g. https://mon.example.com (required)", &c.Hub},
		{"OVP_TOKEN", "token", "device token", &c.Token},
		{"OVP_TOKEN_FILE", "token-file", "read the device token from this file", &c.TokenFile},
		{"OVP_ENROLL_TOKEN", "enroll-token", "enrollment token", &c.EnrollToken},
		{"OVP_NAME", "name", "display name used at first enrollment", &c.Name},
		{"OVP_STATE_DIR", "state-dir", "directory for the state file", &c.StateDir},
		{"OVP_COLLECTORS", "collectors", "comma-separated collectors; -name disables one, e.g. all,-diskio", &c.Collectors},
		{"OVP_PROBE_ALLOW", "probe-allow", "probe targets: local, any, none, or CIDR/hostname list", &c.ProbeAllow},
		{"OVP_CA_FILE", "ca-file", "CA bundle for a hub with a private certificate", &c.CAFile},
		{"OVP_PUBLIC_IP_URL", "public-ip-url", "URL returning this host's public IP (off when empty)", &c.PublicIPURL},
		{"OVP_GITHUB_MIRROR", "github-mirror", "GitHub download mirror prefix", &c.GitHubMirror},
		{"OVP_LOG_LEVEL", "log-level", "debug, info, warn or error", &c.LogLevel},
		{"OVP_STATUS_FILE", "status-file", "write the agent status as JSON to this file (off when empty)", &c.StatusFile},
		{"OVP_WAN_PING_TARGETS", "wan-ping-targets", "router collector: comma-separated IPs pinged through every WAN (default " + DefaultWANPingTargets + ")", &c.WANPingTargets},
	}
}
```

4）把 `Validate()` 替换为下面的完整函数（只在末尾加了 `PingTargets` 检查；其他计划若在此函数里加过检查，保留在 `return nil` 之前）：

```go
// Validate checks the settings that every subcommand talking to a hub needs.
func (c *Config) Validate() error {
	if c.Hub == "" {
		return errors.New("hub address is required (--hub, OVP_HUB or `hub:` in the config file)")
	}
	u, err := url.Parse(c.Hub)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("hub address %q must look like https://mon.example.com", c.Hub)
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("log level %q must be debug, info, warn or error", c.LogLevel)
	}
	if strings.TrimSpace(c.ProbeAllow) == "" {
		return errors.New("probe_allow must not be empty (use none to disable probes)")
	}
	if _, err := c.PingTargets(); err != nil {
		return err
	}
	return nil
}
```

5）在文件末尾追加：

```go
// DefaultWANPingTargets are pinged through every WAN when wan_ping_targets
// is empty (phase 3 spec 2.3).
const DefaultWANPingTargets = "223.5.5.5,1.1.1.1"

// MaxWANPingTargets bounds the work of one WAN probe round.
const MaxWANPingTargets = 4

// PingTargets parses WANPingTargets: comma-separated IP literals, at most
// MaxWANPingTargets after removing duplicates. Host names are not accepted:
// resolving them would itself depend on one particular WAN.
func (c *Config) PingTargets() ([]netip.Addr, error) {
	spec := strings.TrimSpace(c.WANPingTargets)
	if spec == "" {
		spec = DefaultWANPingTargets
	}
	var out []netip.Addr
	seen := map[netip.Addr]bool{}
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		addr, err := netip.ParseAddr(part)
		if err != nil {
			return nil, fmt.Errorf("wan_ping_targets: %q is not an IP address", part)
		}
		addr = addr.Unmap()
		if addr.IsUnspecified() || addr.IsMulticast() || addr.Zone() != "" {
			return nil, fmt.Errorf("wan_ping_targets: %q cannot be pinged", part)
		}
		if seen[addr] {
			continue
		}
		seen[addr] = true
		out = append(out, addr)
	}
	if len(out) == 0 {
		return nil, errors.New("wan_ping_targets: no address given")
	}
	if len(out) > MaxWANPingTargets {
		return nil, fmt.Errorf("wan_ping_targets: %d addresses, at most %d", len(out), MaxWANPingTargets)
	}
	return out, nil
}
```

- [ ] **Step 7: 运行配置包全部测试**

Run: `go test ./agent/config/`
Expected: `ok`（第 1 期的 `TestLoadAllEnvKeys`、`TestSaveRoundTrip` 用结构体相等比较，新字段为零值，照常通过）。

- [ ] **Step 8: 提交**

```bash
git add proto/metrics/names_p3.go proto/metrics/names_p3_test.go agent/config/config.go agent/config/router_test.go
git commit -m "feat(agent): add router metric names, status file and WAN ping target settings"
```

---

### Task 4: 状态文件（`agent/status`）

规格 2.2：设置 `OVP_STATUS_FILE` 后每 30 秒及状态变化时原子写入一个 JSON 文件。「状态变化」指 `connected`、`device_id`、`last_error` 任一改变；`last_report_at` 每次上报都变，不算状态变化，随下一次 30 秒写入落盘（否则加速上报期间每秒写一次）。进程正常退出时删除该文件，供 LuCI 判断「已停止」（见规格澄清 2）。

**Files:**
- Create: `agent/status/status.go`
- Test: `agent/status/status_test.go`

**Interfaces:**
- Consumes：`clock.Clock`（`Now`、`NewTicker`）、`clock.NewFake`、`(*clock.Fake).Advance`、`(*clock.Fake).BlockUntil`；`validate.CleanString(s string, max int) string`。
- Produces（包 `status "github.com/tsix2019/omniviewplus/agent/status"`）：
  - `const Interval = 30 * time.Second`
  - `type File struct { Version string; PID int; Connected bool; DeviceID int64; Hub string; LastError string; LastReportAt int64; UpdatedAt int64 }`，JSON 键依次为 `version`、`pid`、`connected`、`device_id`、`hub`、`last_error`、`last_report_at`、`updated_at`；时间为 Unix 秒，`last_report_at` 在首次上报前为 0
  - `func Write(path string, f File) error`：同目录临时文件 + 改名，权限 0644，目录不存在时创建（0755）
  - `func Read(path string) (File, error)`
  - `type Writer`；`func New(path, version, hub string, clk clock.Clock, log *slog.Logger) *Writer`（`path` 为空返回 nil）
  - `(*Writer).Connected(deviceID int64)`、`(*Writer).Disconnected(err error)`、`(*Writer).Reported(at time.Time)`、`(*Writer).Start(ctx context.Context) (stop func())`；**全部对 nil 接收者安全**；`stop` 取消写入协程、等它删除文件后返回，可重复调用

- [ ] **Step 1: 写失败的测试**

Create `agent/status/status_test.go`:

```go
package status

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

var t0 = time.Unix(1_790_000_000, 0)

func nextWrite(t *testing.T, ch <-chan File) File {
	t.Helper()
	select {
	case f := <-ch:
		return f
	case <-time.After(5 * time.Second): // only fails a stuck test
		t.Fatal("timed out waiting for a status write")
	}
	return File{}
}

func TestWriteIsAtomicAndUsesTheSpecKeys(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run", "ovp-agent") // does not exist yet
	path := filepath.Join(dir, "status.json")
	in := File{Version: "0.3.0", PID: 1234, Connected: true, DeviceID: 12, Hub: "https://mon.example.com",
		LastReportAt: 1790000000, UpdatedAt: 1790000005}
	if err := Write(path, in); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	want := []string{"connected", "device_id", "hub", "last_error", "last_report_at", "pid", "updated_at", "version"}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("keys = %v, want %v", keys, want)
	}
	if out, err := Read(path); err != nil || out != in {
		t.Fatalf("Read = %+v, %v; want %+v", out, err, in)
	}
	if err := Write(path, File{Version: "0.3.1"}); err != nil {
		t.Fatal(err)
	}
	if out, _ := Read(path); out.Version != "0.3.1" {
		t.Fatalf("overwrite failed: %+v", out)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("directory holds %d entries (%v), want only status.json", len(entries), err)
	}
}

func TestWriterLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "status.json")
	clk := clock.NewFake(t0)
	w := New(path, "0.3.0", "https://mon.example.com", clk, slog.New(slog.DiscardHandler))
	writes := make(chan File, 16)
	w.onWrite = func(f File) { writes <- f }
	stop := w.Start(context.Background())
	t.Cleanup(stop)

	first := nextWrite(t, writes)
	want := File{Version: "0.3.0", PID: os.Getpid(), Hub: "https://mon.example.com", UpdatedAt: t0.Unix()}
	if first != want {
		t.Fatalf("first write = %+v, want %+v", first, want)
	}
	if onDisk, err := Read(path); err != nil || onDisk != first {
		t.Fatalf("file = %+v, %v", onDisk, err)
	}
	clk.BlockUntil(1) // the 30-second ticker is armed

	w.Connected(12)
	if f := nextWrite(t, writes); !f.Connected || f.DeviceID != 12 || f.UpdatedAt != t0.Unix() {
		t.Fatalf("after Connected: %+v", f)
	}

	// A sent report is not a state change: it appears with the next periodic write.
	w.Reported(t0.Add(5 * time.Second))
	clk.Advance(Interval)
	if f := nextWrite(t, writes); f.LastReportAt != t0.Unix()+5 || f.UpdatedAt != t0.Unix()+30 {
		t.Fatalf("periodic write = %+v", f)
	}

	refused := errors.New("dial tcp 192.0.2.1:443: connect: connection refused")
	w.Disconnected(refused)
	if f := nextWrite(t, writes); f.Connected || f.DeviceID != 12 || f.LastError != refused.Error() {
		t.Fatalf("after Disconnected: %+v", f)
	}

	// The same failure again changes nothing, so the next write is the periodic one.
	w.Disconnected(refused)
	clk.Advance(Interval)
	if f := nextWrite(t, writes); f.UpdatedAt != t0.Unix()+60 {
		t.Fatalf("unexpected write: %+v", f)
	}

	w.Connected(12)
	if f := nextWrite(t, writes); !f.Connected || f.LastError != "" {
		t.Fatalf("after reconnect: %+v", f)
	}

	stop()
	stop() // idempotent
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("status file left behind after stop: %v", err)
	}
}

func TestDisconnectedCutsLongErrors(t *testing.T) {
	w := New(filepath.Join(t.TempDir(), "s.json"), "v", "h", clock.NewFake(t0), nil)
	w.Disconnected(errors.New(strings.Repeat("x", 1000) + "\nsecond line"))
	w.mu.Lock()
	got := w.cur.LastError
	w.mu.Unlock()
	if n := len([]rune(got)); n > maxErrorLen || strings.Contains(got, "\n") {
		t.Fatalf("LastError has %d runes / newline: %q", n, got)
	}
}

func TestNilWriterIsSafe(t *testing.T) {
	w := New("", "0.3.0", "https://h", nil, nil)
	if w != nil {
		t.Fatal("New with an empty path must return nil")
	}
	w.Connected(1)
	w.Disconnected(errors.New("x"))
	w.Reported(t0)
	stop := w.Start(context.Background())
	stop()
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./agent/status/`
Expected: 编译失败，`undefined: Write`、`undefined: New`。

- [ ] **Step 3: 实现**

Create `agent/status/status.go`:

```go
// Package status writes the agent's connection state to a small JSON file
// for local tools such as the LuCI page (phase 3 spec 2.2). On OpenWrt the
// file lives on a RAM disk, so the periodic rewrite costs no flash wear.
package status

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// Interval is how often the file is rewritten when nothing changed.
const Interval = 30 * time.Second

// maxErrorLen bounds last_error.
const maxErrorLen = 256

// File is the JSON document. Times are Unix seconds; LastReportAt stays 0
// until the first report has been sent.
type File struct {
	Version      string `json:"version"`
	PID          int    `json:"pid"`
	Connected    bool   `json:"connected"`
	DeviceID     int64  `json:"device_id"`
	Hub          string `json:"hub"`
	LastError    string `json:"last_error"`
	LastReportAt int64  `json:"last_report_at"`
	UpdatedAt    int64  `json:"updated_at"`
}

// Write replaces path atomically: readers see the old or the new document,
// never a partial one. The directory is created when missing.
func Write(path string, f File) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(f)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".status-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	fail := func(err error) error {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		return fail(err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

// Read loads a status file.
func Read(path string) (File, error) {
	var f File
	b, err := os.ReadFile(path)
	if err != nil {
		return f, err
	}
	err = json.Unmarshal(b, &f)
	return f, err
}

// Writer keeps the current state and writes it every Interval and whenever
// connected, device_id or last_error change. A nil *Writer ignores all calls,
// which is what New returns when no status file is configured.
type Writer struct {
	path string
	clk  clock.Clock
	log  *slog.Logger

	mu   sync.Mutex
	cur  File
	wake chan struct{}

	lastErr string     // owned by the run goroutine: last write error, logged once
	onWrite func(File) // test hook, called after every successful write
}

// New returns nil when path is empty.
func New(path, version, hub string, clk clock.Clock, log *slog.Logger) *Writer {
	if path == "" {
		return nil
	}
	if clk == nil {
		clk = clock.Real()
	}
	if log == nil {
		log = slog.Default()
	}
	return &Writer{
		path: path,
		clk:  clk,
		log:  log,
		cur:  File{Version: version, PID: os.Getpid(), Hub: hub},
		wake: make(chan struct{}, 1),
	}
}

// Connected records a Welcome from the hub.
func (w *Writer) Connected(deviceID int64) {
	if w == nil {
		return
	}
	w.update(func(f *File) {
		f.Connected = true
		f.DeviceID = deviceID
		f.LastError = ""
	})
}

// Disconnected records a failed connection attempt or a lost connection.
// The device ID of the last session is kept.
func (w *Writer) Disconnected(err error) {
	if w == nil {
		return
	}
	msg := "connection closed"
	if err != nil {
		msg = validate.CleanString(err.Error(), maxErrorLen)
	}
	w.update(func(f *File) {
		f.Connected = false
		f.LastError = msg
	})
}

// Reported records when the last sent report was collected. It does not
// trigger a write by itself.
func (w *Writer) Reported(at time.Time) {
	if w == nil {
		return
	}
	w.mu.Lock()
	w.cur.LastReportAt = at.Unix()
	w.mu.Unlock()
}

func (w *Writer) update(fn func(*File)) {
	w.mu.Lock()
	before := w.cur
	fn(&w.cur)
	changed := before != w.cur
	w.mu.Unlock()
	if changed {
		select {
		case w.wake <- struct{}{}:
		default: // a write is already pending
		}
	}
}

// Start writes the file at once and then keeps it current until ctx is
// done or stop is called. stop waits until the file has been removed.
func (w *Writer) Start(ctx context.Context) (stop func()) {
	if w == nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.run(ctx)
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			cancel()
			<-done
		})
	}
}

func (w *Writer) run(ctx context.Context) {
	t := w.clk.NewTicker(Interval)
	defer t.Stop()
	w.write()
	for {
		select {
		case <-ctx.Done():
			// A missing file tells local tools that the agent is not running.
			if err := os.Remove(w.path); err != nil && !errors.Is(err, os.ErrNotExist) {
				w.log.Warn("cannot remove the status file", "path", w.path, "err", err)
			}
			return
		case <-w.wake:
			w.write()
		case <-t.C():
			w.write()
		}
	}
}

func (w *Writer) write() {
	w.mu.Lock()
	f := w.cur
	w.mu.Unlock()
	f.UpdatedAt = w.clk.Now().Unix()
	if err := Write(w.path, f); err != nil {
		if msg := err.Error(); msg != w.lastErr {
			w.lastErr = msg
			w.log.Warn("cannot write the status file", "path", w.path, "err", err)
		}
		return
	}
	w.lastErr = ""
	if w.onWrite != nil {
		w.onWrite(f)
	}
}
```

- [ ] **Step 4: 运行测试**

Run: `go test -race ./agent/status/`（本机没有 C 编译器时去掉 `-race`）
Expected: `ok`，四个测试通过。

- [ ] **Step 5: 提交**

```bash
git add agent/status
git commit -m "feat(agent): write the agent status file every 30 seconds and on changes"
```

---

### Task 5: 连接循环的两个回调

状态文件需要知道「连接断了、为什么」和「最近一次上报何时发出」。第 1 期的 `transport.Options` 只有 `OnWelcome`，本任务加 `OnDisconnect` 与 `OnReportSent`，都在循环协程里同步调用（不得阻塞；`status.Writer` 的方法只拿一把锁）。

**Files:**
- Modify: `agent/transport/client.go`（`Options` 结构体、`writeReport`、`afterFailure`）
- Test: `agent/transport/hooks_test.go`

**Interfaces:**
- Consumes：第 1 期测试夹具 `newHarness(t, mod func(h *harness, o *Options)) *harness`、`(*harness).connect() *hubConn`、`(*harness).advance(d) snapshot`、`(*hubConn).drop()`、通道 `hc.reports`、`h.disc`、泛型助手 `recv[T](t, ch, what) T`、变量 `t0`、包内常量 `defaultInterval`。
- Produces：`transport.Options` 新增字段
  - `OnDisconnect func(err error)`：每次连接尝试失败或连接中断时调用一次（与 `afterFailure` 同步），`err` 为原因
  - `OnReportSent func(at time.Time)`：每写出一帧 `Report`（实时或补传）调用一次，`at` 是该报告的采集时间

- [ ] **Step 1: 写失败的测试**

Create `agent/transport/hooks_test.go`:

```go
package transport

import (
	"testing"
	"time"
)

func TestHooksReportSentAndDisconnect(t *testing.T) {
	sent := make(chan time.Time, 16)
	lost := make(chan error, 16)
	h := newHarness(t, func(_ *harness, o *Options) {
		o.OnReportSent = func(at time.Time) { sent <- at }
		o.OnDisconnect = func(err error) { lost <- err }
	})
	hc := h.connect()

	// The report collected at start-up waited for Welcome and goes out now.
	recv(t, hc.reports, "the backfilled report")
	if at := recv(t, sent, "OnReportSent for the backfilled report"); !at.Equal(t0) {
		t.Errorf("OnReportSent(%v), want the collection time %v", at, t0)
	}

	// A live report.
	h.advance(defaultInterval)
	recv(t, hc.reports, "the live report")
	if at := recv(t, sent, "OnReportSent for the live report"); !at.Equal(t0.Add(defaultInterval)) {
		t.Errorf("OnReportSent(%v), want %v", at, t0.Add(defaultInterval))
	}

	hc.drop()
	if err := recv(t, lost, "OnDisconnect"); err == nil {
		t.Error("OnDisconnect must carry the error that ended the connection")
	}
	recv(t, h.disc, "the test hook after OnDisconnect")
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./agent/transport/ -run TestHooksReportSentAndDisconnect`
Expected: 编译失败，`o.OnReportSent undefined`。

- [ ] **Step 3: 修改 `agent/transport/client.go`**

1）`Options` 结构体替换为下面的完整定义（其他计划已追加的字段——例如第 2 期计划 1 可能加的 `Capabilities`、`OnConnected`、`OnDisconnected`、`HandleHub`——原样保留，放在 `OnUpgrade` 之后、本计划两个字段之前）：

```go
type Options struct {
	HubURL      string
	Token       string
	EnrollToken string
	Fingerprint string
	Hello       *ovpv1.Hello
	HTTPClient  *http.Client
	Clock       clock.Clock
	Log         *slog.Logger
	Rand        func() float64

	Collect     func(ctx context.Context) []*ovpv1.Sample
	DrainProbes func() []*ovpv1.ProbeResult
	SetProbes   func(specs []*ovpv1.ProbeSpec)
	Hardware    func(ctx context.Context) ([]byte, error)
	NetInfo     func(ctx context.Context) ([]byte, error)
	OnWelcome   func(w *ovpv1.Welcome)
	OnUpgrade   func(u *ovpv1.Upgrade)

	// OnDisconnect is called on the loop goroutine whenever a connection
	// attempt fails or an established connection ends. It must not block.
	OnDisconnect func(err error)
	// OnReportSent is called on the loop goroutine after a Report frame was
	// written; at is when that report was collected. It must not block.
	OnReportSent func(at time.Time)
}
```

2）`writeReport` 替换为：

```go
// writeReport sends one Report frame with the age it has right now. On a
// write error it drops the connection and reports false.
func (c *Client) writeReport(ctx context.Context, now time.Time, it item) bool {
	age := max(now.Sub(it.at), 0)
	if err := c.write(ctx, frameReport(it.body, uint32(age/time.Millisecond))); err != nil {
		c.disconnect(now, statusNone, err)
		return false
	}
	c.sent++
	if c.o.OnReportSent != nil {
		c.o.OnReportSent(it.at)
	}
	return true
}
```

3）`afterFailure` 替换为下面的完整函数（若其他计划在该函数里加过语句，原样保留；本计划只新增 `OnDisconnect` 的三行，位置在日志之后、测试钩子之前）：

```go
// afterFailure resets per-connection state and schedules the next dial.
func (c *Client) afterFailure(now time.Time, code websocket.StatusCode, err error) {
	c.ready = false
	c.gen++
	c.nextFlush, c.nextNetInfo = time.Time{}, time.Time{}
	c.welcomeDue, c.nextPing, c.pongDue = time.Time{}, time.Time{}, time.Time{}

	wait := c.retryDelay(code)
	c.nextDial = now.Add(wait)
	c.log.Warn("hub connection failed", "close_code", int(code), "err", err, "retry_in", wait)
	if c.o.OnDisconnect != nil {
		c.o.OnDisconnect(err)
	}
	if c.hookDisconnect != nil {
		c.hookDisconnect(code)
	}
}
```

- [ ] **Step 4: 运行传输层全部测试**

Run: `go test -race ./agent/transport/`
Expected: `ok`（新测试通过，第 1 期测试不受影响）。

- [ ] **Step 5: 提交**

```bash
git add agent/transport/client.go agent/transport/hooks_test.go
git commit -m "feat(agent): report disconnects and sent reports to the transport's caller"
```

---

### Task 6: 按 WAN 接口发 ICMP（`agent/wanping`）

规格 2.3：`wan.latency_ms`、`wan.loss_pct` 由「绑定到该接口向 `OVP_WAN_PING_TARGETS` 发 ICMP（每目标 3 包）」得到，每 30 秒一次，与上报间隔无关。第 2 期规格 5.1 的 ICMP 发送器（`internal/probe` 的 `Pinger`）按目的地址走系统路由，不能指定出口接口，多 WAN 路由器上测不出每条线路，因此本任务另写一个绑定设备（`SO_BINDTODEVICE`）的发送器，回显循环的语义与第 2 期一致（发送失败算丢包、只按收到的回复求平均、按随机负载匹配回复），见规格澄清 5。OpenWrt 上服务以 root 运行，可以打开原始 ICMP 套接字。

**Files:**
- Create: `agent/wanping/wanping.go`、`agent/wanping/prober.go`、`agent/wanping/echo.go`、`agent/wanping/device_linux.go`、`agent/wanping/device_other.go`
- Test: `agent/wanping/prober_test.go`、`agent/wanping/device_linux_test.go`
- Modify: `go.mod`、`go.sum`（仅当 Task 0 的 R11 为 `NONE`）

**Interfaces:**
- Consumes：`clock.Clock`（`Now`、`NewTicker`）、`clock.NewFake`、`(*clock.Fake).Advance`、`(*clock.Fake).BlockUntil`；`golang.org/x/net/icmp`、`ipv4`、`ipv6`；`golang.org/x/sys/unix`。
- Produces（包 `wanping "github.com/tsix2019/omniviewplus/agent/wanping"`）：
  - 常量 `Interval = 30 * time.Second`、`Count = 3`、`PerPacket = time.Second`、`MaxAge = 3 * Interval`
  - `type Job struct { Iface, Device string; Target netip.Addr }`（可比较，可作 map 键），`func (j Job) Label() string` 返回 `Iface + ":" + Target.String()`
  - `type Result struct { Job Job; Sent, Received int; Avg time.Duration; At time.Time }`，`func (r Result) LossPct() float64`、`func (r Result) LatencyMS() (float64, bool)`（没收到回复时为 `0, false`）
  - `type Pinger interface { Ping(ctx context.Context, device string, ip netip.Addr, count int, per time.Duration) (received int, avg time.Duration, err error) }`：只有打开或绑定套接字失败才返回错误；全部丢包返回 `0, 0, nil`
  - `func NewDevicePinger() Pinger`：Linux 上能打开原始 ICMP 套接字时返回实现，否则返回 nil；其他系统总是 nil
  - `type Prober`；`func NewProber(p Pinger, clk clock.Clock, log *slog.Logger) *Prober`；`(*Prober).SetJobs(jobs []Job)`（任务表变化且非空时立即触发一轮）；`(*Prober).Results(now time.Time) []Result`（按任务表顺序，只含 `At` 不早于 `now - MaxAge` 的结果）；`(*Prober).RoundNow(ctx)`（同步跑一轮，最多 4 个并发）；`(*Prober).Run(ctx)`（每 `Interval` 一轮，直到 `ctx` 结束）

- [ ] **Step 1: 依赖**

仅当 Task 0 的 R11 为 `NONE`：
Run: `go get golang.org/x/net@latest`
Expected: `go.mod` 出现 `golang.org/x/net vX.Y.Z`。

- [ ] **Step 2: 写失败的测试**

Create `agent/wanping/prober_test.go`:

```go
package wanping

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

var t0 = time.Unix(1_790_000_000, 0)

type call struct {
	device string
	ip     netip.Addr
	count  int
	per    time.Duration
}

type fakePinger struct {
	mu       sync.Mutex
	calls    chan call
	received int
	avg      time.Duration
	err      error
}

func (f *fakePinger) Ping(_ context.Context, device string, ip netip.Addr, count int, per time.Duration) (int, time.Duration, error) {
	f.calls <- call{device, ip, count, per}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.received, f.avg, f.err
}

func jobs() []Job {
	return []Job{
		{Iface: "wan", Device: "eth1", Target: netip.MustParseAddr("223.5.5.5")},
		{Iface: "wan", Device: "eth1", Target: netip.MustParseAddr("1.1.1.1")},
	}
}

func recvCall(t *testing.T, ch <-chan call) call {
	t.Helper()
	select {
	case c := <-ch:
		return c
	case <-time.After(5 * time.Second): // only fails a stuck test
		t.Fatal("timed out waiting for a ping")
	}
	return call{}
}

// eventually polls cond for at most 5 seconds of real time.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("condition not met: %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestProberRunsWhenJobsArriveAndEveryInterval(t *testing.T) {
	clk := clock.NewFake(t0)
	fp := &fakePinger{calls: make(chan call, 16), received: 3, avg: 12 * time.Millisecond}
	pr := NewProber(fp, clk, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go pr.Run(ctx)
	clk.BlockUntil(1) // ticker armed

	pr.SetJobs(jobs())
	for i := 0; i < 2; i++ {
		c := recvCall(t, fp.calls)
		if c.device != "eth1" || c.count != Count || c.per != PerPacket {
			t.Fatalf("ping = %+v", c)
		}
	}
	eventually(t, "two fresh results", func() bool { return len(pr.Results(clk.Now())) == 2 })

	// The same job list again must not start an extra round.
	pr.SetJobs(jobs())
	clk.Advance(Interval)
	recvCall(t, fp.calls)
	recvCall(t, fp.calls)
	eventually(t, "results of the periodic round", func() bool {
		rs := pr.Results(clk.Now())
		return len(rs) == 2 && rs[0].At.Equal(t0.Add(Interval)) && rs[1].At.Equal(t0.Add(Interval))
	})
	select {
	case c := <-fp.calls:
		t.Fatalf("unexpected extra ping %+v", c)
	default:
	}
}

func TestProberResultsFollowJobsAndExpire(t *testing.T) {
	clk := clock.NewFake(t0)
	fp := &fakePinger{calls: make(chan call, 16), received: 2, avg: 30 * time.Millisecond}
	pr := NewProber(fp, clk, slog.New(slog.DiscardHandler))
	pr.SetJobs(jobs())
	pr.RoundNow(context.Background())

	rs := pr.Results(t0)
	if len(rs) != 2 || rs[0].Job != jobs()[0] || rs[1].Job != jobs()[1] {
		t.Fatalf("results = %+v", rs)
	}
	if rs[0].Sent != Count || rs[0].Received != 2 {
		t.Fatalf("result = %+v", rs[0])
	}
	pr.SetJobs(jobs()[:1])
	if rs := pr.Results(t0); len(rs) != 1 {
		t.Fatalf("results after dropping a job = %+v", rs)
	}
	if rs := pr.Results(t0.Add(MaxAge)); len(rs) != 1 {
		t.Fatal("a result exactly MaxAge old must still count")
	}
	if rs := pr.Results(t0.Add(MaxAge + time.Second)); len(rs) != 0 {
		t.Fatalf("stale results returned: %+v", rs)
	}
}

func TestProberDropsFailedPings(t *testing.T) {
	clk := clock.NewFake(t0)
	fp := &fakePinger{calls: make(chan call, 16), err: errors.New("bind: operation not permitted")}
	pr := NewProber(fp, clk, slog.New(slog.DiscardHandler))
	pr.SetJobs(jobs())
	pr.RoundNow(context.Background())
	if rs := pr.Results(t0); len(rs) != 0 {
		t.Fatalf("a socket error must not look like packet loss: %+v", rs)
	}
}

func TestResultMath(t *testing.T) {
	r := Result{Sent: 3, Received: 2, Avg: 1500 * time.Microsecond}
	if got := r.LossPct(); math.Abs(got-100.0/3) > 1e-9 {
		t.Errorf("LossPct = %v", got)
	}
	if ms, ok := r.LatencyMS(); !ok || ms != 1.5 {
		t.Errorf("LatencyMS = %v %v", ms, ok)
	}
	lost := Result{Sent: 3}
	if lost.LossPct() != 100 {
		t.Errorf("LossPct = %v, want 100", lost.LossPct())
	}
	if _, ok := lost.LatencyMS(); ok {
		t.Error("no latency without replies")
	}
	j := Job{Iface: "wan6", Device: "eth1", Target: netip.MustParseAddr("2400:3200::1")}
	if j.Label() != "wan6:2400:3200::1" {
		t.Errorf("Label = %q", j.Label())
	}
}
```

Create `agent/wanping/device_linux_test.go`:

```go
//go:build linux

package wanping

import (
	"context"
	"net/netip"
	"testing"
	"time"
)

func TestDevicePingerLoopback(t *testing.T) {
	p := NewDevicePinger()
	if p == nil {
		t.Skip("raw ICMP sockets need CAP_NET_RAW; run as root to exercise this test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	got, _, err := p.Ping(ctx, "lo", netip.MustParseAddr("127.0.0.1"), 2, time.Second)
	if err != nil || got != 2 {
		t.Fatalf("Ping over lo = %d, %v; want 2 replies", got, err)
	}
	if _, _, err := p.Ping(ctx, "ovpnosuchdev0", netip.MustParseAddr("127.0.0.1"), 1, time.Second); err == nil {
		t.Fatal("binding to a missing device must fail")
	}
}
```

- [ ] **Step 3: 运行，确认失败**

Run: `go test ./agent/wanping/`
Expected: 编译失败，`undefined: NewProber`。

- [ ] **Step 4: 实现**

Create `agent/wanping/wanping.go`:

```go
// Package wanping measures latency and loss through each WAN interface of a
// router (phase 3 spec 2.3). Echo requests are bound to the WAN's network
// device, so every uplink of a multi-WAN router is measured on its own.
package wanping

import (
	"context"
	"net/netip"
	"time"
)

const (
	Interval  = 30 * time.Second // one round, independent of the report interval
	Count     = 3                // echo requests per target and round
	PerPacket = time.Second      // wait for each reply
	MaxAge    = 3 * Interval     // older results are not reported

	maxParallel = 4
)

// Job is one interface/target pair.
type Job struct {
	Iface  string     // logical interface, e.g. "wan"
	Device string     // network device to bind to, e.g. "pppoe-wan"
	Target netip.Addr
}

// Label is the metric label "<interface>:<target>".
func (j Job) Label() string { return j.Iface + ":" + j.Target.String() }

// Result of one job in one round.
type Result struct {
	Job      Job
	Sent     int
	Received int
	Avg      time.Duration // average round trip of the replies received
	At       time.Time
}

// LossPct is the share of echo requests without a reply, in percent.
func (r Result) LossPct() float64 {
	if r.Sent <= 0 {
		return 100
	}
	return float64(r.Sent-r.Received) * 100 / float64(r.Sent)
}

// LatencyMS is the average round trip in milliseconds; false without replies.
func (r Result) LatencyMS() (float64, bool) {
	if r.Received <= 0 {
		return 0, false
	}
	return float64(r.Avg) / float64(time.Millisecond), true
}

// Pinger sends count echo requests to ip out of the named network device and
// waits at most per for each reply. Only failing to open or bind the socket
// is an error; when every request is lost it returns 0, 0, nil.
type Pinger interface {
	Ping(ctx context.Context, device string, ip netip.Addr, count int, per time.Duration) (received int, avg time.Duration, err error)
}
```

Create `agent/wanping/prober.go`:

```go
package wanping

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// errorLogEvery limits the warning for a job whose socket cannot be opened.
const errorLogEvery = 10 * time.Minute

// Prober pings its jobs once per Interval and keeps the latest result of each.
type Prober struct {
	p   Pinger
	clk clock.Clock
	log *slog.Logger

	round sync.Mutex // one round at a time

	mu      sync.Mutex
	jobs    []Job
	results map[Job]Result
	logged  map[Job]time.Time
	wake    chan struct{}
}

func NewProber(p Pinger, clk clock.Clock, log *slog.Logger) *Prober {
	if clk == nil {
		clk = clock.Real()
	}
	if log == nil {
		log = slog.Default()
	}
	return &Prober{
		p:       p,
		clk:     clk,
		log:     log,
		results: map[Job]Result{},
		logged:  map[Job]time.Time{},
		wake:    make(chan struct{}, 1),
	}
}

// SetJobs replaces the job list. Results of removed jobs are dropped. A
// changed, non-empty list starts a round at once when Run is active.
func (pr *Prober) SetJobs(jobs []Job) {
	pr.mu.Lock()
	changed := !slices.Equal(pr.jobs, jobs)
	if changed {
		pr.jobs = slices.Clone(jobs)
		for j := range pr.results {
			if !slices.Contains(pr.jobs, j) {
				delete(pr.results, j)
			}
		}
	}
	pr.mu.Unlock()
	if changed && len(jobs) > 0 {
		select {
		case pr.wake <- struct{}{}:
		default:
		}
	}
}

// Results returns, in job order, the results that are at most MaxAge old.
func (pr *Prober) Results(now time.Time) []Result {
	pr.mu.Lock()
	defer pr.mu.Unlock()
	var out []Result
	for _, j := range pr.jobs {
		if r, ok := pr.results[j]; ok && now.Sub(r.At) <= MaxAge {
			out = append(out, r)
		}
	}
	return out
}

// RoundNow pings every job once, at most maxParallel at a time.
func (pr *Prober) RoundNow(ctx context.Context) {
	pr.round.Lock()
	defer pr.round.Unlock()
	pr.mu.Lock()
	jobs := slices.Clone(pr.jobs)
	pr.mu.Unlock()

	sem := make(chan struct{}, maxParallel)
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Add(1)
		sem <- struct{}{}
		go func(j Job) {
			defer wg.Done()
			defer func() { <-sem }()
			pctx, cancel := context.WithTimeout(ctx, Count*PerPacket+time.Second)
			received, avg, err := pr.p.Ping(pctx, j.Device, j.Target, Count, PerPacket)
			cancel()
			now := pr.clk.Now()

			pr.mu.Lock()
			defer pr.mu.Unlock()
			if err != nil {
				delete(pr.results, j)
				if last, ok := pr.logged[j]; !ok || now.Sub(last) >= errorLogEvery {
					pr.logged[j] = now
					pr.log.Warn("wan ping failed", "interface", j.Iface, "device", j.Device, "target", j.Target.String(), "err", err)
				}
				return
			}
			if !slices.Contains(pr.jobs, j) {
				return // the job was removed while it ran
			}
			pr.results[j] = Result{Job: j, Sent: Count, Received: received, Avg: avg, At: now}
		}(j)
	}
	wg.Wait()
}

// Run starts a round every Interval and whenever SetJobs changed the list.
func (pr *Prober) Run(ctx context.Context) {
	t := pr.clk.NewTicker(Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-pr.wake:
			pr.RoundNow(ctx)
		case <-t.C():
			pr.RoundNow(ctx)
		}
	}
}
```

Create `agent/wanping/echo.go`:

```go
package wanping

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"net"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
)

const (
	protoICMPv4 = 1  // protocol number for icmp.ParseMessage
	protoICMPv6 = 58 // idem, ICMPv6
)

// echo sends count echo requests over conn to dst and waits at most per for
// each reply. It follows the phase 2 ICMP probe: a failed send counts as a
// lost packet, avg is over the replies received, and replies are matched on
// a random payload because a raw socket also sees other processes' replies.
func echo(ctx context.Context, conn net.PacketConn, dst net.Addr, proto, count int, per time.Duration) (int, time.Duration, error) {
	var request, reply icmp.Type = ipv4.ICMPTypeEcho, ipv4.ICMPTypeEchoReply
	if proto == protoICMPv6 {
		request, reply = ipv6.ICMPTypeEchoRequest, ipv6.ICMPTypeEchoReply
	}
	token := make([]byte, 8)
	if _, err := rand.Read(token); err != nil {
		return 0, 0, err
	}
	id := int(binary.BigEndian.Uint16(token))
	buf := make([]byte, 1500)
	received := 0
	var total time.Duration
	for seq := 1; seq <= count && ctx.Err() == nil; seq++ {
		payload := append(append([]byte(nil), token...), byte(seq))
		msg := icmp.Message{Type: request, Code: 0, Body: &icmp.Echo{ID: id, Seq: seq, Data: payload}}
		wb, err := msg.Marshal(nil) // the kernel fills in the ICMPv6 checksum
		if err != nil {
			return received, 0, err
		}
		start := time.Now()
		if _, err := conn.WriteTo(wb, dst); err != nil {
			continue
		}
		deadline := start.Add(per)
		if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
			deadline = d
		}
		for {
			if err := conn.SetReadDeadline(deadline); err != nil {
				break
			}
			n, _, err := conn.ReadFrom(buf)
			if err != nil {
				break // timed out
			}
			rm, err := icmp.ParseMessage(proto, buf[:n])
			if err != nil || rm.Type != reply {
				continue
			}
			e, ok := rm.Body.(*icmp.Echo)
			if !ok || !bytes.Equal(e.Data, payload) {
				continue
			}
			received++
			total += time.Since(start)
			break
		}
	}
	if received == 0 {
		return 0, 0, nil
	}
	return received, total / time.Duration(received), nil
}
```

Create `agent/wanping/device_linux.go`:

```go
//go:build linux

package wanping

import (
	"context"
	"net"
	"net/netip"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// NewDevicePinger returns a Pinger that binds raw ICMP sockets to a network
// device (SO_BINDTODEVICE), or nil when this process may not open raw ICMP
// sockets. That needs CAP_NET_RAW; the OpenWrt service runs as root.
func NewDevicePinger() Pinger {
	c, err := net.ListenPacket("ip4:icmp", "0.0.0.0")
	if err != nil {
		return nil
	}
	c.Close()
	return devicePinger{}
}

type devicePinger struct{}

func (devicePinger) Ping(ctx context.Context, device string, ip netip.Addr, count int, per time.Duration) (int, time.Duration, error) {
	network, listen, proto := "ip4:icmp", "0.0.0.0", protoICMPv4
	if ip.Is6() {
		network, listen, proto = "ip6:ipv6-icmp", "::", protoICMPv6
	}
	lc := net.ListenConfig{Control: func(_, _ string, rc syscall.RawConn) error {
		var serr error
		if err := rc.Control(func(fd uintptr) {
			serr = unix.SetsockoptString(int(fd), unix.SOL_SOCKET, unix.SO_BINDTODEVICE, device)
		}); err != nil {
			return err
		}
		return serr
	}}
	conn, err := lc.ListenPacket(ctx, network, listen)
	if err != nil {
		return 0, 0, err
	}
	defer conn.Close()
	// For "ip4:icmp" the net package strips the IPv4 header on read, so echo
	// always parses a bare ICMP message.
	return echo(ctx, conn, &net.IPAddr{IP: ip.AsSlice()}, proto, count, per)
}
```

Create `agent/wanping/device_other.go`:

```go
//go:build !linux

package wanping

// NewDevicePinger returns nil: binding a socket to a network device is only
// implemented for Linux, the only platform where the router collector runs.
func NewDevicePinger() Pinger { return nil }
```

- [ ] **Step 5: 运行测试**

Run: `go test -race ./agent/wanping/`
Expected: `ok`。普通用户运行时 `TestDevicePingerLoopback` 为 SKIP；在 Linux 上用 root 再跑一次：`sudo -E env "PATH=$PATH" go test ./agent/wanping/ -run TestDevicePingerLoopback -v`，Expected: PASS。

Run: `for t in linux/mipsle linux/arm windows/amd64 darwin/arm64; do GOOS=${t%/*} GOARCH=${t#*/} CGO_ENABLED=0 go vet ./agent/wanping/ || echo "FAILED $t"; done`
Expected: 没有 `FAILED` 行。

- [ ] **Step 6: 提交**

```bash
git add go.mod go.sum agent/wanping
git commit -m "feat(agent): ping through each WAN device every 30 seconds"
```

---

### Task 7: ubus 输出解析与夹具

只写纯函数和夹具，不调用任何命令。夹具按一手源码描述的结构（见文首「外部事实」表）构造，地址一律用文档保留网段（`203.0.113.0/24`、`2001:db8::/32`），MAC 一律用 `02:00:5e:10:00:xx`；Task 16 在真机上抓取同样四条命令的输出，与夹具逐字段比对。

**Files:**
- Create: `agent/collector/router_ubus.go`
- Test: `agent/collector/router_ubus_test.go`
- Create: `agent/collector/testdata/router/interface_dump.json`、`interface_dump_wan6_down.json`、`wireless_status.json`、`assoclist_phy0-ap0.json`、`assoclist_phy1-ap0.json`、`assoclist_phy1-ap1.json`、`mwan3_status.json`、`mwan3_status_nan.json`、`ubus_list.txt`、`ubus_list_minimal.txt`、`dhcp.leases`

**Interfaces:**
- Consumes：标准库。
- Produces（包 `collector`，未导出，Task 8 使用）：
  - `type ubusInterface struct { Name string; Up bool; L3Device, Device string; IPv4, IPv6 []ubusAddr; Routes []ubusRoute }`；方法 `hasDefaultRoute() bool`、`pingDevice() (string, bool)`、`hasFamily(addr netip.Addr) bool`
  - `func parseInterfaceDump(b []byte) ([]ubusInterface, error)`
  - `type wifiAP struct { Radio, SSID, Ifname string }`；`func parseWirelessStatus(b []byte) ([]wifiAP, error)`（只含 `mode` 为 `ap` 且有合法 `ifname` 的接口，按 radio、ifname 排序）
  - `func parseAssocCount(b []byte) (int, error)`
  - `func parseMwan3Status(b []byte) (map[string]bool, error)`（接口名 → 是否 `online`；跳过 `disabled` 与 `enabled` 为假的接口；容忍 `nan`）
  - `func parseUbusList(b []byte) map[string]bool`
  - `func countLeases(b []byte) int`（非空行数，不含 dnsmasq 的 `duid` 行）
  - `func ifnameOK(s string) bool`（`^[A-Za-z0-9][A-Za-z0-9._+-]{0,14}$`）
  - 测试辅助 `func routerFixture(t *testing.T, name string) string`（读 `testdata/router/<name>`）

- [ ] **Step 1: 写夹具**

Create `agent/collector/testdata/router/interface_dump.json`:

```json
{
	"interface": [
		{
			"interface": "lan", "up": true, "pending": false, "available": true, "autostart": true, "dynamic": false,
			"uptime": 86012, "l3_device": "br-lan", "proto": "static", "device": "br-lan", "updated": ["addresses"],
			"metric": 0, "dns_metric": 0, "delegation": true,
			"ipv4-address": [{"address": "192.168.1.1", "mask": 24}],
			"ipv6-address": [], "ipv6-prefix": [],
			"ipv6-prefix-assignment": [{"address": "2001:db8:200::", "mask": 64, "local-address": {"address": "2001:db8:200::1", "mask": 64}}],
			"route": [], "dns-server": [], "dns-search": [], "neighbors": [],
			"inactive": {"ipv4-address": [], "ipv6-address": [], "route": [], "dns-server": [], "dns-search": [], "neighbors": []},
			"data": {}
		},
		{
			"interface": "loopback", "up": true, "pending": false, "available": true, "autostart": true, "dynamic": false,
			"uptime": 86020, "l3_device": "lo", "proto": "static", "device": "lo", "updated": ["addresses"],
			"metric": 0, "dns_metric": 0, "delegation": true,
			"ipv4-address": [{"address": "127.0.0.1", "mask": 8}],
			"ipv6-address": [], "ipv6-prefix": [], "ipv6-prefix-assignment": [],
			"route": [], "dns-server": [], "dns-search": [], "neighbors": [],
			"inactive": {"ipv4-address": [], "ipv6-address": [], "route": [], "dns-server": [], "dns-search": [], "neighbors": []},
			"data": {}
		},
		{
			"interface": "wan", "up": true, "pending": false, "available": true, "autostart": true, "dynamic": false,
			"uptime": 3600, "l3_device": "eth1", "proto": "dhcp", "device": "eth1", "updated": ["addresses", "routes", "data"],
			"metric": 0, "dns_metric": 0, "delegation": true,
			"ipv4-address": [{"address": "203.0.113.45", "mask": 24}],
			"ipv6-address": [], "ipv6-prefix": [], "ipv6-prefix-assignment": [],
			"route": [{"target": "0.0.0.0", "mask": 0, "nexthop": "203.0.113.1", "source": "203.0.113.45/32"}],
			"dns-server": ["203.0.113.1"], "dns-search": [], "neighbors": [],
			"inactive": {"ipv4-address": [], "ipv6-address": [], "route": [], "dns-server": [], "dns-search": [], "neighbors": []},
			"data": {"leasetime": 86400}
		},
		{
			"interface": "wan6", "up": true, "pending": false, "available": true, "autostart": true, "dynamic": false,
			"uptime": 3590, "l3_device": "eth1", "proto": "dhcpv6", "device": "eth1", "updated": ["addresses", "routes", "prefixes"],
			"metric": 0, "dns_metric": 0, "delegation": true,
			"ipv4-address": [],
			"ipv6-address": [{"address": "2001:db8:100::1a2b", "mask": 128, "preferred": 3400, "valid": 7000}],
			"ipv6-prefix": [{"address": "2001:db8:200::", "mask": 60, "preferred": 3400, "valid": 7000, "class": "wan6", "assigned": {"lan": {"address": "2001:db8:200::", "mask": 64}}}],
			"ipv6-prefix-assignment": [],
			"route": [
				{"target": "::", "mask": 0, "nexthop": "fe80::1", "metric": 512, "valid": 1700, "source": "2001:db8:100::1a2b/128"},
				{"target": "::", "mask": 0, "nexthop": "fe80::1", "metric": 512, "valid": 1700, "source": "2001:db8:200::/60"}
			],
			"dns-server": ["2001:db8:100::53"], "dns-search": [], "neighbors": [],
			"inactive": {"ipv4-address": [], "ipv6-address": [], "route": [], "dns-server": [], "dns-search": [], "neighbors": []},
			"data": {}
		},
		{
			"interface": "wanb", "up": false, "pending": false, "available": true, "autostart": true, "dynamic": false,
			"proto": "dhcp", "device": "eth2", "data": {}
		}
	]
}
```

Create `agent/collector/testdata/router/interface_dump_wan6_down.json`（`wan6` 掉线：netifd 只输出不依赖接口状态的字段）：

```json
{
	"interface": [
		{
			"interface": "lan", "up": true, "pending": false, "available": true, "autostart": true, "dynamic": false,
			"uptime": 86022, "l3_device": "br-lan", "proto": "static", "device": "br-lan", "updated": ["addresses"],
			"metric": 0, "dns_metric": 0, "delegation": true,
			"ipv4-address": [{"address": "192.168.1.1", "mask": 24}],
			"ipv6-address": [], "ipv6-prefix": [], "ipv6-prefix-assignment": [],
			"route": [], "dns-server": [], "dns-search": [], "neighbors": [],
			"inactive": {"ipv4-address": [], "ipv6-address": [], "route": [], "dns-server": [], "dns-search": [], "neighbors": []},
			"data": {}
		},
		{
			"interface": "wan", "up": true, "pending": false, "available": true, "autostart": true, "dynamic": false,
			"uptime": 3610, "l3_device": "eth1", "proto": "dhcp", "device": "eth1", "updated": ["addresses", "routes", "data"],
			"metric": 0, "dns_metric": 0, "delegation": true,
			"ipv4-address": [{"address": "203.0.113.45", "mask": 24}],
			"ipv6-address": [], "ipv6-prefix": [], "ipv6-prefix-assignment": [],
			"route": [{"target": "0.0.0.0", "mask": 0, "nexthop": "203.0.113.1", "source": "203.0.113.45/32"}],
			"dns-server": ["203.0.113.1"], "dns-search": [], "neighbors": [],
			"inactive": {"ipv4-address": [], "ipv6-address": [], "route": [], "dns-server": [], "dns-search": [], "neighbors": []},
			"data": {"leasetime": 86400}
		},
		{
			"interface": "wan6", "up": false, "pending": true, "available": true, "autostart": true, "dynamic": false,
			"proto": "dhcpv6", "device": "eth1", "data": {}
		},
		{
			"interface": "wanb", "up": false, "pending": false, "available": true, "autostart": true, "dynamic": false,
			"proto": "dhcp", "device": "eth2", "data": {}
		}
	]
}
```

Create `agent/collector/testdata/router/wireless_status.json`（radio1 上有一个客户端模式接口和一个尚未建好、没有 `ifname` 的接口，二者都不计入）：

```json
{
	"radio0": {
		"up": true, "pending": false, "autostart": true, "disabled": false, "retry_setup_failed": false,
		"config": {"path": "platform/soc/18000000.wifi", "band": "2g", "channel": "1", "htmode": "HE20", "cell_density": 0, "country": "CN"},
		"interfaces": [
			{"section": "default_radio0", "ifname": "phy0-ap0", "config": {"mode": "ap", "ssid": "OpenWrt", "encryption": "sae-mixed", "network": ["lan"]}, "vlans": [], "stations": []}
		]
	},
	"radio1": {
		"up": true, "pending": false, "autostart": true, "disabled": false, "retry_setup_failed": false,
		"config": {"path": "platform/soc/18000000.wifi+1", "band": "5g", "channel": "36", "htmode": "HE80", "cell_density": 0, "country": "CN"},
		"interfaces": [
			{"section": "default_radio1", "ifname": "phy1-ap0", "config": {"mode": "ap", "ssid": "OpenWrt_5G", "encryption": "sae-mixed", "network": ["lan"]}, "vlans": [], "stations": []},
			{"section": "guest", "ifname": "phy1-ap1", "config": {"mode": "ap", "ssid": "Guest", "encryption": "psk2", "network": ["guest"]}, "vlans": [], "stations": []},
			{"section": "wwan", "ifname": "phy1-sta0", "config": {"mode": "sta", "ssid": "Upstream", "encryption": "psk2", "network": ["wwan"]}, "vlans": [], "stations": []},
			{"section": "iot", "config": {"mode": "ap", "ssid": "IoT", "encryption": "psk2", "network": ["lan"]}, "vlans": [], "stations": []}
		]
	}
}
```

Create `agent/collector/testdata/router/assoclist_phy0-ap0.json`:

```json
{
	"results": [
		{
			"mac": "02:00:5E:10:00:01", "signal": -52, "signal_avg": -53, "noise": -95, "inactive": 1200, "connected_time": 3600, "thr": 0,
			"authorized": true, "authenticated": true, "preamble": "short", "wme": true, "mfp": true, "tdls": false,
			"rx": {"drop_misc": 0, "packets": 10421, "bytes": 2210133, "ht": false, "vht": false, "he": true, "eht": false, "mhz": 20, "rate": 143400, "mcs": 7, "nss": 1, "he_gi": 0, "he_dcm": 0},
			"tx": {"failed": 0, "retries": 12, "packets": 9811, "bytes": 13204411, "ht": false, "vht": false, "he": true, "eht": false, "mhz": 20, "rate": 143400, "mcs": 7, "nss": 1, "he_gi": 0, "he_dcm": 0}
		},
		{
			"mac": "02:00:5E:10:00:02", "signal": -67, "signal_avg": -66, "noise": -95, "inactive": 40, "connected_time": 812, "thr": 0,
			"authorized": true, "authenticated": true, "preamble": "short", "wme": true, "mfp": false, "tdls": false,
			"rx": {"drop_misc": 3, "packets": 2210, "bytes": 301221, "ht": true, "vht": false, "he": false, "eht": false, "mhz": 20, "rate": 65000, "mcs": 6, "40mhz": false, "short_gi": false},
			"tx": {"failed": 1, "retries": 30, "packets": 2001, "bytes": 1302231, "ht": true, "vht": false, "he": false, "eht": false, "mhz": 20, "rate": 72200, "mcs": 7, "40mhz": false, "short_gi": true}
		}
	]
}
```

Create `agent/collector/testdata/router/assoclist_phy1-ap0.json`:

```json
{
	"results": [
		{
			"mac": "02:00:5E:10:00:03", "signal": -58, "signal_avg": -58, "noise": -92, "inactive": 300, "connected_time": 20031, "thr": 0,
			"authorized": true, "authenticated": true, "preamble": "short", "wme": true, "mfp": true, "tdls": false,
			"rx": {"drop_misc": 0, "packets": 811234, "bytes": 1022331342, "ht": false, "vht": false, "he": true, "eht": false, "mhz": 80, "rate": 1201000, "mcs": 11, "nss": 2, "he_gi": 0, "he_dcm": 0},
			"tx": {"failed": 4, "retries": 801, "packets": 501234, "bytes": 61223122, "ht": false, "vht": false, "he": true, "eht": false, "mhz": 80, "rate": 1201000, "mcs": 11, "nss": 2, "he_gi": 0, "he_dcm": 0}
		}
	]
}
```

Create `agent/collector/testdata/router/assoclist_phy1-ap1.json`:

```json
{
	"results": []
}
```

Create `agent/collector/testdata/router/mwan3_status.json`:

```json
{
	"interfaces": {
		"wan": {
			"age": 2, "online": 3580, "offline": 0, "uptime": 3600, "score": 10, "lost": 0, "turn": 0,
			"status": "online", "enabled": true, "running": true, "tracking": "active", "up": true,
			"track_ip": [
				{"ip": "223.5.5.5", "status": "up", "latency": 8, "packetloss": 0},
				{"ip": "1.1.1.1", "status": "up", "latency": 41, "packetloss": 0}
			]
		},
		"wanb": {
			"age": 1, "online": 0, "offline": 120, "uptime": 0, "score": 0, "lost": 5, "turn": 0,
			"status": "offline", "enabled": true, "running": false, "tracking": "active", "up": false,
			"track_ip": [
				{"ip": "223.5.5.5", "status": "down", "latency": 0, "packetloss": 100}
			]
		},
		"wan6": {
			"status": "disabled", "enabled": false, "running": false, "tracking": "disabled", "up": true,
			"track_ip": []
		}
	}
}
```

Create `agent/collector/testdata/router/mwan3_status_nan.json`（rpcd ucode 插件在状态文件为空时输出的非法 JSON；`wanb` 用旧版 mwan3 的数字布尔）：

```json
{
	"interfaces": {
		"wan": {
			"age": nan, "online": nan, "offline": nan, "uptime": 3600, "score": nan, "lost": nan, "turn": nan,
			"status": "online", "enabled": true, "running": true, "tracking": "active", "up": true,
			"track_ip": []
		},
		"wanb": {
			"age": 0, "online": 0, "offline": 0, "uptime": 0, "score": 0, "lost": 0, "turn": 0,
			"status": "offline", "enabled": 1, "running": 0, "tracking": "active", "up": 0,
			"track_ip": []
		}
	}
}
```

Create `agent/collector/testdata/router/ubus_list.txt`:

```text
dhcp
dnsmasq
file
hostapd
hostapd.phy0-ap0
hostapd.phy1-ap0
hostapd.phy1-ap1
iwinfo
log
luci
luci-rpc
mwan3
network
network.device
network.interface
network.interface.lan
network.interface.loopback
network.interface.wan
network.interface.wan6
network.interface.wanb
network.rrdns
network.wireless
rc
service
session
system
uci
```

Create `agent/collector/testdata/router/ubus_list_minimal.txt`（没有 LuCI、没有无线、没有 mwan3 的精简固件）：

```text
dhcp
file
log
network
network.device
network.interface
network.interface.lan
network.interface.loopback
network.interface.wan
network.interface.wan6
rc
service
session
system
uci
```

Create `agent/collector/testdata/router/dhcp.leases`（dnsmasq 的租约文件格式：到期时间、MAC、IP、主机名、客户端 ID；最后一行是 dnsmasq 在启用 DHCPv6 时写的 `duid` 行，不是租约）：

```text
1790086400 02:00:5e:10:00:01 192.168.1.100 phone-a 01:02:00:5e:10:00:01
1790086400 02:00:5e:10:00:02 192.168.1.101 * *
1790090000 02:00:5e:10:00:03 192.168.1.102 laptop-b *

duid 00:01:00:01:2c:5a:11:22:02:00:5e:10:00:ff
```

- [ ] **Step 2: 写失败的测试**

Create `agent/collector/router_ubus_test.go`:

```go
package collector

import (
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func routerFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "router", name))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	return string(b)
}

func TestParseInterfaceDump(t *testing.T) {
	ifaces, err := parseInterfaceDump([]byte(routerFixture(t, "interface_dump.json")))
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]ubusInterface{}
	var names []string
	for _, i := range ifaces {
		byName[i.Name] = i
		names = append(names, i.Name)
	}
	if !reflect.DeepEqual(names, []string{"lan", "loopback", "wan", "wan6", "wanb"}) {
		t.Fatalf("names = %v", names)
	}
	wan, wan6, wanb, lan := byName["wan"], byName["wan6"], byName["wanb"], byName["lan"]
	if !wan.hasDefaultRoute() || !wan6.hasDefaultRoute() || lan.hasDefaultRoute() || wanb.hasDefaultRoute() {
		t.Error("default route detection is wrong")
	}
	if dev, ok := wan.pingDevice(); !ok || dev != "eth1" {
		t.Errorf("wan pingDevice = %q %v", dev, ok)
	}
	if dev, ok := wanb.pingDevice(); !ok || dev != "eth2" || wanb.Up {
		t.Errorf("wanb: device %q %v, up %v (a down interface has no l3_device)", dev, ok, wanb.Up)
	}
	v4, v6 := netip.MustParseAddr("223.5.5.5"), netip.MustParseAddr("2400:3200::1")
	if !wan.hasFamily(v4) || wan.hasFamily(v6) || wan6.hasFamily(v4) || !wan6.hasFamily(v6) {
		t.Error("address family detection is wrong")
	}
	if _, err := parseInterfaceDump([]byte(`{"interface": [`)); err == nil {
		t.Error("truncated JSON must fail")
	}
}

func TestPingDeviceRejectsOddNames(t *testing.T) {
	for _, dev := range []string{"@wan", "a;b", "eth 1", "", "abcdefghijklmnop", "-eth1"} {
		if _, ok := (ubusInterface{L3Device: dev}).pingDevice(); ok {
			t.Errorf("pingDevice accepted %q", dev)
		}
	}
	for _, dev := range []string{"eth1", "pppoe-wan", "br-lan.10", "wg0", "phy1-ap0"} {
		if !ifnameOK(dev) {
			t.Errorf("ifnameOK rejected %q", dev)
		}
	}
}

func TestParseWirelessStatus(t *testing.T) {
	aps, err := parseWirelessStatus([]byte(routerFixture(t, "wireless_status.json")))
	if err != nil {
		t.Fatal(err)
	}
	want := []wifiAP{
		{Radio: "radio0", SSID: "OpenWrt", Ifname: "phy0-ap0"},
		{Radio: "radio1", SSID: "OpenWrt_5G", Ifname: "phy1-ap0"},
		{Radio: "radio1", SSID: "Guest", Ifname: "phy1-ap1"},
	}
	if !reflect.DeepEqual(aps, want) {
		t.Fatalf("aps = %+v\nwant %+v", aps, want)
	}
}

func TestParseAssocCount(t *testing.T) {
	cases := map[string]int{"assoclist_phy0-ap0.json": 2, "assoclist_phy1-ap0.json": 1, "assoclist_phy1-ap1.json": 0}
	for name, want := range cases {
		n, err := parseAssocCount([]byte(routerFixture(t, name)))
		if err != nil || n != want {
			t.Errorf("%s: %d, %v; want %d", name, n, err, want)
		}
	}
	if _, err := parseAssocCount([]byte("Command failed: Not found")); err == nil {
		t.Error("non-JSON output must fail")
	}
}

func TestParseMwan3Status(t *testing.T) {
	got, err := parseMwan3Status([]byte(routerFixture(t, "mwan3_status.json")))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, map[string]bool{"wan": true, "wanb": false}) {
		t.Fatalf("status = %v", got)
	}
	got, err = parseMwan3Status([]byte(routerFixture(t, "mwan3_status_nan.json")))
	if err != nil {
		t.Fatalf("nan must be tolerated: %v", err)
	}
	if !reflect.DeepEqual(got, map[string]bool{"wan": true, "wanb": false}) {
		t.Fatalf("status with nan = %v", got)
	}
}

func TestParseUbusListAndLeases(t *testing.T) {
	objs := parseUbusList([]byte(routerFixture(t, "ubus_list.txt")))
	for _, o := range []string{"mwan3", "iwinfo", "network.wireless", "network.interface"} {
		if !objs[o] {
			t.Errorf("object %q missing", o)
		}
	}
	if parseUbusList([]byte(routerFixture(t, "ubus_list_minimal.txt")))["iwinfo"] {
		t.Error("minimal list has no iwinfo")
	}
	if n := countLeases([]byte(routerFixture(t, "dhcp.leases"))); n != 3 {
		t.Errorf("countLeases = %d, want 3", n)
	}
	if n := countLeases(nil); n != 0 {
		t.Errorf("countLeases(nil) = %d", n)
	}
}
```

- [ ] **Step 3: 运行，确认失败**

Run: `go test ./agent/collector/ -run 'TestParse|TestPingDevice'`
Expected: 编译失败，`undefined: parseInterfaceDump`。

- [ ] **Step 4: 实现**

Create `agent/collector/router_ubus.go`:

```go
package collector

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/netip"
	"regexp"
	"sort"
	"strings"
)

// Shapes follow netifd's ubus.c (network.interface dump), netifd's wireless
// status (network.wireless status), rpcd's iwinfo.c (iwinfo assoclist) and
// the mwan3 rpcd plugin (mwan3 status). Only the fields used here are
// declared, so station MACs, client IPs and host names are never decoded.

type ubusAddr struct {
	Address string `json:"address"`
}

type ubusRoute struct {
	Target string `json:"target"`
	Mask   int    `json:"mask"`
}

type ubusInterface struct {
	Name     string      `json:"interface"`
	Up       bool        `json:"up"`
	L3Device string      `json:"l3_device"`
	Device   string      `json:"device"`
	IPv4     []ubusAddr  `json:"ipv4-address"`
	IPv6     []ubusAddr  `json:"ipv6-address"`
	Routes   []ubusRoute `json:"route"`
}

func parseInterfaceDump(b []byte) ([]ubusInterface, error) {
	var doc struct {
		Interface []ubusInterface `json:"interface"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("network.interface dump: %w", err)
	}
	return doc.Interface, nil
}

// hasDefaultRoute reports an active IPv4 or IPv6 default route. netifd only
// lists routes while the interface is up.
func (i ubusInterface) hasDefaultRoute() bool {
	for _, r := range i.Routes {
		if r.Mask == 0 && (r.Target == "0.0.0.0" || r.Target == "::") {
			return true
		}
	}
	return false
}

// pingDevice is the network device pings are bound to: the layer 3 device
// (e.g. pppoe-wan), else the configured device.
func (i ubusInterface) pingDevice() (string, bool) {
	dev := i.L3Device
	if dev == "" {
		dev = i.Device
	}
	return dev, ifnameOK(dev)
}

// hasFamily reports whether the interface has an address of addr's family.
func (i ubusInterface) hasFamily(addr netip.Addr) bool {
	if addr.Is4() {
		return len(i.IPv4) > 0
	}
	return len(i.IPv6) > 0
}

// Linux interface names are at most 15 bytes. Aliases such as "@wan" are not
// real devices and are rejected.
var ifnameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,14}$`)

func ifnameOK(s string) bool { return ifnameRE.MatchString(s) }

type wifiAP struct {
	Radio, SSID, Ifname string
}

// parseWirelessStatus returns the access points that are set up (they have
// an ifname), sorted by radio and ifname.
func parseWirelessStatus(b []byte) ([]wifiAP, error) {
	var doc map[string]struct {
		Interfaces []struct {
			Ifname string `json:"ifname"`
			Config struct {
				Mode string `json:"mode"`
				SSID string `json:"ssid"`
			} `json:"config"`
		} `json:"interfaces"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("network.wireless status: %w", err)
	}
	var out []wifiAP
	for radio, r := range doc {
		for _, i := range r.Interfaces {
			if i.Config.Mode != "ap" || !ifnameOK(i.Ifname) {
				continue
			}
			out = append(out, wifiAP{Radio: radio, SSID: i.Config.SSID, Ifname: i.Ifname})
		}
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].Radio != out[b].Radio {
			return out[a].Radio < out[b].Radio
		}
		return out[a].Ifname < out[b].Ifname
	})
	return out, nil
}

// parseAssocCount counts the stations of an iwinfo assoclist reply. Each
// station is decoded into an empty struct: none of its fields are read.
func parseAssocCount(b []byte) (int, error) {
	var doc struct {
		Results []struct{} `json:"results"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return 0, fmt.Errorf("iwinfo assoclist: %w", err)
	}
	return len(doc.Results), nil
}

// The mwan3 rpcd plugin prints a bare nan when its state files are empty.
var nanRE = regexp.MustCompile(`(:\s*)-?(?:nan|inf)\b`)

func sanitizeUbusJSON(b []byte) []byte { return nanRE.ReplaceAll(b, []byte("${1}null")) }

// looseBool accepts true/false, 1/0 and their quoted forms (older mwan3
// versions use numbers). Anything else leaves it unset.
type looseBool struct{ set, v bool }

func (l *looseBool) UnmarshalJSON(b []byte) error {
	switch strings.Trim(string(b), `"`) {
	case "true", "1":
		l.set, l.v = true, true
	case "false", "0":
		l.set, l.v = true, false
	}
	return nil
}

// parseMwan3Status maps every interface mwan3 manages and has enabled to
// whether mwan3 reports it online.
func parseMwan3Status(b []byte) (map[string]bool, error) {
	var doc struct {
		Interfaces map[string]struct {
			Enabled looseBool `json:"enabled"`
			Status  string    `json:"status"`
		} `json:"interfaces"`
	}
	if err := json.Unmarshal(sanitizeUbusJSON(b), &doc); err != nil {
		return nil, fmt.Errorf("mwan3 status: %w", err)
	}
	out := map[string]bool{}
	for name, i := range doc.Interfaces {
		if i.Status == "disabled" || (i.Enabled.set && !i.Enabled.v) {
			continue
		}
		out[name] = i.Status == "online"
	}
	return out, nil
}

// parseUbusList turns the output of "ubus list" into a set of object paths.
func parseUbusList(b []byte) map[string]bool {
	out := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		if s := strings.TrimSpace(line); s != "" {
			out[s] = true
		}
	}
	return out
}

// countLeases counts the leases in a dnsmasq lease file. Only the number of
// lines is used; their content (MAC, IP, host name) is never parsed.
func countLeases(b []byte) int {
	n := 0
	for _, line := range bytes.Split(b, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 || bytes.HasPrefix(line, []byte("duid ")) {
			continue
		}
		n++
	}
	return n
}
```

- [ ] **Step 5: 运行测试**

Run: `go test ./agent/collector/ -run 'TestParse|TestPingDevice' -v`
Expected: 六个测试全部 PASS。

- [ ] **Step 6: 提交**

```bash
git add agent/collector/router_ubus.go agent/collector/router_ubus_test.go agent/collector/testdata/router
git commit -m "feat(agent): parse ubus interface, wireless, assoclist and mwan3 output"
```

---

### Task 8: 路由器采集器 `router`

规格 2.3：仅当 `/bin/ubus` 存在时启用；否则 `Unsupported()` 返回全部 8 个路由器指标（面板显示「不支持」）。WAN 的识别见文首设计要点 4；ubus 节流见设计要点 2；WAN 探测见设计要点 3。

**Files:**
- Create: `agent/collector/router.go`、`agent/collector/register_router.go`
- Test: `agent/collector/router_test.go`

**Interfaces:**
- Consumes：
  - Task 7 的 `parseInterfaceDump`、`ubusInterface`（`hasDefaultRoute`、`pingDevice`、`hasFamily`）、`parseWirelessStatus`、`wifiAP`、`parseAssocCount`、`parseMwan3Status`、`parseUbusList`、`countLeases`、测试辅助 `routerFixture`
  - Task 6 的 `wanping.Pinger`、`wanping.Job{Iface, Device, Target}`、`(wanping.Job).Label()`、`wanping.NewProber`、`(*wanping.Prober).SetJobs/Results/RoundNow/Run`、`(wanping.Result).LossPct()/LatencyMS()`
  - Task 3 的 `metrics.WANUp`、`WANLatencyMS`、`WANLossPct`、`WANMwan3Online`、`ConntrackCount`、`ConntrackMax`、`WiFiClients`、`DHCPLeases`、`metrics.Router()`
  - `execx.Runner`、`execx.Default()`；`execxtest.New()`、`(*execxtest.Fake).Set/Count`
  - 第 1 期 `collector.Register`、`Sample`；测试辅助 `find(samples, metric, label) (float64, bool)`、`mustFind(t, samples, metric, label) float64`（第 1 期 `collector_test.go`）
- Produces（包 `collector`）：
  - `type RouterOptions struct { Runner execx.Runner; Clock clock.Clock; Root string; Targets []netip.Addr; Pinger wanping.Pinger; NoPing bool; Inline bool; Log *slog.Logger }`：`Runner` 默认 `execx.Default()`，`Clock` 默认 `clock.Real()`，`Root` 默认 `/`，`Log` 默认 `slog.Default()`；`Pinger` 为 nil 或 `Targets` 为空时 `wan.latency_ms`、`wan.loss_pct` 不支持；`NoPing` 为真时支持判定照常但从不发包（`diagnose` 用）；`Inline` 为真时每次刷新 ubus 后在 `Collect` 里同步跑一轮探测、不启动后台协程（测试用）
  - `func SetRouterOptions(o RouterOptions)`：进程启动时调用一次，必须早于采集器的首次 `Unsupported`/`Collect`
  - 采集器名 `router`，在所有平台、所有构建标签（含 `ovp_lite`）下注册；可用构建标签 `ovp_no_router` 去掉（第 1 期的约定）

- [ ] **Step 1: 写失败的测试**

Create `agent/collector/router_test.go`:

```go
package collector

import (
	"context"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/execx/execxtest"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

type routerPinger struct {
	mu       sync.Mutex
	calls    []string
	received int
	avg      time.Duration
}

func (p *routerPinger) Ping(_ context.Context, device string, ip netip.Addr, count int, _ time.Duration) (int, time.Duration, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, device+">"+ip.String())
	return min(p.received, count), p.avg, nil
}

func (p *routerPinger) sortedCalls() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := append([]string(nil), p.calls...)
	sort.Strings(out)
	return out
}

type routerEnv struct {
	c      *routerCollector
	fake   *execxtest.Fake
	clk    *clock.Fake
	pinger *routerPinger
}

func writeRootFile(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newRouterEnv builds a fake OpenWrt root. full adds conntrack, dnsmasq and a
// lease file; list is the ubus list fixture.
func newRouterEnv(t *testing.T, list string, full bool, pinger *routerPinger) *routerEnv {
	t.Helper()
	root := t.TempDir()
	writeRootFile(t, root, "bin/ubus", "")
	if full {
		writeRootFile(t, root, "proc/sys/net/netfilter/nf_conntrack_count", "345\n")
		writeRootFile(t, root, "proc/sys/net/netfilter/nf_conntrack_max", "16384\n")
		writeRootFile(t, root, "usr/sbin/dnsmasq", "")
		writeRootFile(t, root, "tmp/dhcp.leases", routerFixture(t, "dhcp.leases"))
	}
	fake := execxtest.New()
	fake.Set("ubus list", routerFixture(t, list), 0)
	fake.Set("ubus call network.interface dump", routerFixture(t, "interface_dump.json"), 0)
	fake.Set("ubus call mwan3 status", routerFixture(t, "mwan3_status.json"), 0)
	fake.Set("ubus call network.wireless status", routerFixture(t, "wireless_status.json"), 0)
	for _, dev := range []string{"phy0-ap0", "phy1-ap0", "phy1-ap1"} {
		fake.Set(`ubus call iwinfo assoclist {"device":"`+dev+`"}`, routerFixture(t, "assoclist_"+dev+".json"), 0)
	}
	clk := clock.NewFake(time.UnixMilli(1790000000000))
	opts := &RouterOptions{
		Runner:  fake,
		Clock:   clk,
		Root:    root,
		Targets: []netip.Addr{netip.MustParseAddr("223.5.5.5"), netip.MustParseAddr("1.1.1.1")},
		Inline:  true,
		Log:     slog.New(slog.DiscardHandler),
	}
	if pinger != nil {
		opts.Pinger = pinger
	}
	c := newRouter()
	c.preset = opts
	return &routerEnv{c: c, fake: fake, clk: clk, pinger: pinger}
}

func (e *routerEnv) collect(t *testing.T) []Sample {
	t.Helper()
	out, err := e.c.Collect(context.Background(), 0, nil)
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	return out
}

func TestRouterCollectsEverything(t *testing.T) {
	e := newRouterEnv(t, "ubus_list.txt", true, &routerPinger{received: 3, avg: 12 * time.Millisecond})
	if u := e.c.Unsupported(); len(u) != 0 {
		t.Fatalf("Unsupported = %v, want none", u)
	}
	got := e.collect(t)

	want := map[[2]string]float64{
		{metrics.WANUp, "wan"}:                   1,
		{metrics.WANUp, "wan6"}:                  1,
		{metrics.WANUp, "wanb"}:                  0, // known through mwan3, down
		{metrics.WANMwan3Online, "wan"}:          1,
		{metrics.WANMwan3Online, "wanb"}:         0,
		{metrics.WANLatencyMS, "wan:223.5.5.5"}:  12,
		{metrics.WANLossPct, "wan:223.5.5.5"}:    0,
		{metrics.WANLatencyMS, "wan:1.1.1.1"}:    12,
		{metrics.WANLossPct, "wan:1.1.1.1"}:      0,
		{metrics.WiFiClients, "radio0:OpenWrt"}:  2,
		{metrics.WiFiClients, "radio1:OpenWrt_5G"}: 1,
		{metrics.WiFiClients, "radio1:Guest"}:    0,
		{metrics.ConntrackCount, ""}:             345,
		{metrics.ConntrackMax, ""}:               16384,
		{metrics.DHCPLeases, ""}:                 3,
	}
	for k, v := range want {
		if g := mustFind(t, got, k[0], k[1]); g != v {
			t.Errorf("%s{%s} = %v, want %v", k[0], k[1], g, v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("%d samples, want %d: %v", len(got), len(want), got)
	}
	// Only the WAN that is up and has IPv4 is pinged with the IPv4 targets.
	if calls := e.pinger.sortedCalls(); !reflect.DeepEqual(calls, []string{"eth1>1.1.1.1", "eth1>223.5.5.5"}) {
		t.Errorf("pings = %v", calls)
	}
	// No client identifier from the fixtures may leak into a label.
	for _, s := range got {
		l := strings.ToLower(s.Label)
		for _, bad := range []string{"02:00:5e", "192.168.1.10", "phone-a", "laptop-b"} {
			if strings.Contains(l, bad) {
				t.Errorf("label %q leaks %q", s.Label, bad)
			}
		}
	}
}

func TestRouterUnsupportedOffOpenWrt(t *testing.T) {
	fake := execxtest.New()
	c := newRouter()
	c.preset = &RouterOptions{Runner: fake, Clock: clock.NewFake(time.Unix(0, 0)), Root: t.TempDir()}
	if got := c.Unsupported(); !reflect.DeepEqual(got, metrics.Router()) {
		t.Fatalf("Unsupported = %v, want every router metric", got)
	}
	out, err := c.Collect(context.Background(), 0, nil)
	if err != nil || len(out) != 0 {
		t.Fatalf("Collect = %v, %v; want nothing", out, err)
	}
	if n := fake.Count("ubus"); n != 0 {
		t.Fatalf("ubus ran %d times without /bin/ubus", n)
	}
}

func TestRouterPartialSupport(t *testing.T) {
	e := newRouterEnv(t, "ubus_list_minimal.txt", false, nil)
	got := append([]string(nil), e.c.Unsupported()...)
	sort.Strings(got)
	want := []string{metrics.ConntrackCount, metrics.ConntrackMax, metrics.DHCPLeases,
		metrics.WANLatencyMS, metrics.WANLossPct, metrics.WANMwan3Online, metrics.WiFiClients}
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Unsupported = %v, want %v", got, want)
	}
	out := e.collect(t)
	if len(out) != 2 || mustFind(t, out, metrics.WANUp, "wan") != 1 || mustFind(t, out, metrics.WANUp, "wan6") != 1 {
		t.Fatalf("samples = %v; want wan.up for wan and wan6 only (wanb is not a WAN without mwan3)", out)
	}
	if e.fake.Count("ubus call mwan3") != 0 || e.fake.Count("ubus call network.wireless") != 0 {
		t.Fatal("absent ubus objects must not be called")
	}
}

// rpcd-mod-iwinfo is not a package dependency: without the iwinfo ubus
// object wifi.clients is unsupported even when the wireless stack is present.
func TestRouterWifiNeedsIwinfo(t *testing.T) {
	e := newRouterEnv(t, "ubus_list.txt", true, &routerPinger{received: 3})
	list := strings.Replace(routerFixture(t, "ubus_list.txt"), "iwinfo\n", "", 1)
	if strings.Contains(list, "iwinfo") || !strings.Contains(list, "network.wireless") {
		t.Fatal("fixture edit failed")
	}
	e.fake.Set("ubus list", list, 0)
	if got := e.c.Unsupported(); !reflect.DeepEqual(got, []string{metrics.WiFiClients}) {
		t.Fatalf("Unsupported = %v, want only wifi.clients", got)
	}
	out := e.collect(t)
	for _, s := range out {
		if s.Metric == metrics.WiFiClients {
			t.Fatalf("unexpected sample %v", s)
		}
	}
	if e.fake.Count("ubus call iwinfo") != 0 || e.fake.Count("ubus call network.wireless") != 0 {
		t.Fatal("the wireless stack must not be queried without iwinfo")
	}
}

func TestRouterThrottlesUbus(t *testing.T) {
	e := newRouterEnv(t, "ubus_list.txt", true, &routerPinger{received: 3})
	first := e.collect(t)
	e.clk.Advance(9 * time.Second)
	second := e.collect(t)
	if n := e.fake.Count("ubus call network.interface dump"); n != 1 {
		t.Fatalf("dump ran %d times within 10 seconds, want 1", n)
	}
	if len(second) != len(first) {
		t.Fatalf("cached samples were not replayed: %d vs %d", len(second), len(first))
	}
	e.clk.Advance(time.Second)
	e.collect(t)
	if n := e.fake.Count("ubus call network.interface dump"); n != 2 {
		t.Fatalf("dump ran %d times after 10 seconds, want 2", n)
	}
}

func TestRouterKeepsReportingAWANThatWentDown(t *testing.T) {
	e := newRouterEnv(t, "ubus_list.txt", true, &routerPinger{received: 3})
	e.collect(t)
	e.fake.Set("ubus call network.interface dump", routerFixture(t, "interface_dump_wan6_down.json"), 0)
	e.clk.Advance(10 * time.Second)
	out := e.collect(t)
	if v := mustFind(t, out, metrics.WANUp, "wan6"); v != 0 {
		t.Fatalf("wan.up{wan6} = %v, want 0 after it lost its default route", v)
	}
	if v := mustFind(t, out, metrics.WANUp, "wan"); v != 1 {
		t.Fatalf("wan.up{wan} = %v", v)
	}
}

func TestRouterReportsLossWithoutReplies(t *testing.T) {
	e := newRouterEnv(t, "ubus_list.txt", true, &routerPinger{received: 0})
	out := e.collect(t)
	if v := mustFind(t, out, metrics.WANLossPct, "wan:223.5.5.5"); v != 100 {
		t.Fatalf("loss = %v, want 100", v)
	}
	if _, ok := find(out, metrics.WANLatencyMS, "wan:223.5.5.5"); ok {
		t.Fatal("no latency sample without replies")
	}
}

func TestRouterUbusFailure(t *testing.T) {
	e := newRouterEnv(t, "ubus_list.txt", true, &routerPinger{received: 3})
	e.fake.Set("ubus call network.interface dump", "", 4) // ubus: "Command failed: Not found"
	out, err := e.c.Collect(context.Background(), 0, nil)
	if err == nil {
		t.Fatal("a failing ubus call must be reported")
	}
	if _, ok := find(out, metrics.WANUp, "wan"); ok {
		t.Fatal("no WAN state without an interface dump")
	}
	if mustFind(t, out, metrics.ConntrackCount, "") != 345 || mustFind(t, out, metrics.WANMwan3Online, "wan") != 1 {
		t.Fatal("other sources must still be reported")
	}
}

func TestRouterIsRegistered(t *testing.T) {
	var found bool
	for _, c := range Enabled("all") {
		found = found || c.Name() == "router"
	}
	if !found {
		t.Fatal("the router collector is not registered")
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./agent/collector/ -run TestRouter`
Expected: 编译失败，`undefined: newRouter`、`undefined: RouterOptions`。

- [ ] **Step 3: 实现**

Create `agent/collector/router.go`:

```go
package collector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/agent/execx"
	"github.com/tsix2019/omniviewplus/agent/wanping"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

const (
	// routerUbusEvery bounds how often ubus is called, also while the hub
	// has asked for 1-second reports.
	routerUbusEvery  = 10 * time.Second
	routerCmdTimeout = 5 * time.Second
	routerMaxWANs    = 8
)

// RouterOptions configures the router collector. Zero fields get defaults.
type RouterOptions struct {
	Runner  execx.Runner   // default execx.Default()
	Clock   clock.Clock    // default clock.Real()
	Root    string         // filesystem root; default "/"
	Targets []netip.Addr   // pinged through every WAN
	Pinger  wanping.Pinger // nil: wan.latency_ms and wan.loss_pct unsupported
	NoPing  bool           // never send echo requests (diagnose)
	Inline  bool           // ping synchronously in Collect, no background goroutine (tests)
	Log     *slog.Logger   // default slog.Default()
}

var (
	routerMu   sync.RWMutex
	routerOpts RouterOptions
)

// SetRouterOptions must be called once at start-up, before the router
// collector is first used.
func SetRouterOptions(o RouterOptions) {
	routerMu.Lock()
	routerOpts = o
	routerMu.Unlock()
}

func (o RouterOptions) withDefaults() RouterOptions {
	if o.Runner == nil {
		o.Runner = execx.Default()
	}
	if o.Clock == nil {
		o.Clock = clock.Real()
	}
	if o.Root == "" {
		o.Root = "/"
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return o
}

// routerCollector reports WAN state and latency, mwan3 state, conntrack
// usage, Wi-Fi client counts and the DHCP lease count of an OpenWrt router.
type routerCollector struct {
	preset *RouterOptions // tests

	once                                          sync.Once
	o                                             RouterOptions
	enabled                                       bool
	unsupported                                   []string
	hasMwan3, hasWifi, hasConntrack, hasDHCP, ping bool
	prober                                        *wanping.Prober

	mu       sync.Mutex
	wans     map[string]bool // interfaces known as WAN since start-up
	lastUbus time.Time
	cached   []Sample // ubus-derived samples of the last refresh
}

func newRouter() *routerCollector { return &routerCollector{} }

func (c *routerCollector) Name() string { return "router" }

func (c *routerCollector) path(rel string) string {
	return filepath.Join(c.o.Root, filepath.FromSlash(rel))
}

func routerFileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// setup decides once what this machine supports.
func (c *routerCollector) setup() {
	c.once.Do(func() {
		if c.preset != nil {
			c.o = c.preset.withDefaults()
		} else {
			routerMu.RLock()
			c.o = routerOpts.withDefaults()
			routerMu.RUnlock()
		}
		c.wans = map[string]bool{}
		if !routerFileExists(c.path("bin/ubus")) {
			c.unsupported = metrics.Router()
			return
		}
		c.enabled = true
		objs := c.ubusObjects()
		c.hasMwan3 = objs["mwan3"]
		c.hasWifi = objs["iwinfo"] && objs["network.wireless"]
		c.hasConntrack = routerFileExists(c.path("proc/sys/net/netfilter/nf_conntrack_max"))
		c.hasDHCP = routerFileExists(c.path("usr/sbin/dnsmasq"))
		c.ping = c.o.Pinger != nil && len(c.o.Targets) > 0

		var u []string
		if !c.ping {
			u = append(u, metrics.WANLatencyMS, metrics.WANLossPct)
		}
		if !c.hasMwan3 {
			u = append(u, metrics.WANMwan3Online)
		}
		if !c.hasConntrack {
			u = append(u, metrics.ConntrackCount, metrics.ConntrackMax)
		}
		if !c.hasWifi {
			u = append(u, metrics.WiFiClients)
		}
		if !c.hasDHCP {
			u = append(u, metrics.DHCPLeases)
		}
		c.unsupported = u

		if c.ping {
			c.prober = wanping.NewProber(c.o.Pinger, c.o.Clock, c.o.Log)
			if !c.o.NoPing && !c.o.Inline {
				// Runs for the life of the process, like the collector itself.
				go c.prober.Run(context.Background())
			}
		}
	})
}

func (c *routerCollector) Unsupported() []string {
	c.setup()
	return c.unsupported
}

func (c *routerCollector) Collect(ctx context.Context, _ time.Duration, out []Sample) ([]Sample, error) {
	c.setup()
	if !c.enabled {
		return out, nil
	}
	now := c.o.Clock.Now()
	var errs []error

	c.mu.Lock()
	due := c.lastUbus.IsZero() || now.Sub(c.lastUbus) >= routerUbusEvery
	c.mu.Unlock()
	if due {
		samples, jobs, err := c.readUbus(ctx)
		c.mu.Lock()
		c.lastUbus, c.cached = now, samples
		c.mu.Unlock()
		if err != nil {
			errs = append(errs, err)
		}
		if c.prober != nil {
			c.prober.SetJobs(jobs)
			if c.o.Inline && !c.o.NoPing {
				c.prober.RoundNow(ctx)
			}
		}
	}

	c.mu.Lock()
	out = append(out, c.cached...)
	c.mu.Unlock()
	if c.prober != nil {
		for _, r := range c.prober.Results(now) {
			label := routerLabel(r.Job.Label())
			out = append(out, Sample{Metric: metrics.WANLossPct, Label: label, Value: r.LossPct()})
			if ms, ok := r.LatencyMS(); ok {
				out = append(out, Sample{Metric: metrics.WANLatencyMS, Label: label, Value: ms})
			}
		}
	}
	out = c.appendLocal(out)
	return out, errors.Join(errs...)
}

// readUbus queries netifd, mwan3 and the wireless stack. A failing source is
// reported in the error while the others are still used.
func (c *routerCollector) readUbus(ctx context.Context) ([]Sample, []wanping.Job, error) {
	var (
		out  []Sample
		jobs []wanping.Job
		errs []error
		mw   map[string]bool
	)
	if c.hasMwan3 {
		b, err := c.ubus(ctx, "call", "mwan3", "status")
		if err == nil {
			mw, err = parseMwan3Status(b)
		}
		if err != nil {
			errs = append(errs, err)
			mw = nil
		}
	}

	b, err := c.ubus(ctx, "call", "network.interface", "dump")
	if err == nil {
		var ifaces []ubusInterface
		if ifaces, err = parseInterfaceDump(b); err == nil {
			var wan []Sample
			wan, jobs = c.wanSamples(ifaces, mw)
			out = append(out, wan...)
		}
	}
	if err != nil {
		errs = append(errs, err)
	}

	for _, name := range routerSortedNames(mw) {
		out = append(out, Sample{Metric: metrics.WANMwan3Online, Label: routerLabel(name), Value: routerBool(mw[name])})
	}

	if c.hasWifi {
		wifi, err := c.wifiSamples(ctx)
		out = append(out, wifi...)
		if err != nil {
			errs = append(errs, err)
		}
	}
	return out, jobs, errors.Join(errs...)
}

// wanSamples emits wan.up for every interface known as WAN and returns the
// ping jobs: each WAN that is up, times each target of a family it has an
// address of.
func (c *routerCollector) wanSamples(ifaces []ubusInterface, mw map[string]bool) ([]Sample, []wanping.Job) {
	c.mu.Lock()
	defer c.mu.Unlock()
	byName := map[string]ubusInterface{}
	for _, i := range ifaces {
		if i.Name == "" || i.Name == "loopback" {
			continue
		}
		byName[i.Name] = i
		_, managed := mw[i.Name]
		if (i.hasDefaultRoute() || i.Name == "wan" || managed) && !c.wans[i.Name] && len(c.wans) < routerMaxWANs {
			c.wans[i.Name] = true
		}
	}
	var out []Sample
	var jobs []wanping.Job
	for _, name := range routerSortedNames(c.wans) {
		i, ok := byName[name]
		if !ok {
			delete(c.wans, name) // removed from the network configuration
			continue
		}
		out = append(out, Sample{Metric: metrics.WANUp, Label: routerLabel(name), Value: routerBool(i.Up)})
		dev, ok := i.pingDevice()
		if !i.Up || !ok {
			continue
		}
		for _, t := range c.o.Targets {
			if i.hasFamily(t) {
				jobs = append(jobs, wanping.Job{Iface: name, Device: dev, Target: t})
			}
		}
	}
	return out, jobs
}

// wifiSamples counts the stations of every access point, summed per
// "<radio>:<ssid>".
func (c *routerCollector) wifiSamples(ctx context.Context) ([]Sample, error) {
	b, err := c.ubus(ctx, "call", "network.wireless", "status")
	if err != nil {
		return nil, err
	}
	aps, err := parseWirelessStatus(b)
	if err != nil {
		return nil, err
	}
	counts := map[string]float64{}
	var order []string
	var errs []error
	for _, ap := range aps {
		arg, _ := json.Marshal(map[string]string{"device": ap.Ifname})
		b, err := c.ubus(ctx, "call", "iwinfo", "assoclist", string(arg))
		var n int
		if err == nil {
			n, err = parseAssocCount(b)
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		label := routerLabel(ap.Radio + ":" + ap.SSID)
		if _, seen := counts[label]; !seen {
			order = append(order, label)
		}
		counts[label] += float64(n)
	}
	out := make([]Sample, 0, len(order))
	for _, label := range order {
		out = append(out, Sample{Metric: metrics.WiFiClients, Label: label, Value: counts[label]})
	}
	return out, errors.Join(errs...)
}

// appendLocal reads the cheap file-based sources on every call.
func (c *routerCollector) appendLocal(out []Sample) []Sample {
	if c.hasConntrack {
		if v, ok := routerReadNum(c.path("proc/sys/net/netfilter/nf_conntrack_count")); ok {
			out = append(out, Sample{Metric: metrics.ConntrackCount, Value: v})
		}
		if v, ok := routerReadNum(c.path("proc/sys/net/netfilter/nf_conntrack_max")); ok {
			out = append(out, Sample{Metric: metrics.ConntrackMax, Value: v})
		}
	}
	if c.hasDHCP {
		n := 0
		if b, err := os.ReadFile(c.path("tmp/dhcp.leases")); err == nil {
			n = countLeases(b)
		}
		out = append(out, Sample{Metric: metrics.DHCPLeases, Value: float64(n)})
	}
	return out
}

// ubus runs the ubus CLI with fixed arguments and returns its JSON output.
func (c *routerCollector) ubus(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, routerCmdTimeout)
	defer cancel()
	res, err := c.o.Runner.Run(ctx, "ubus", args...)
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 {
		return nil, fmt.Errorf("ubus %s: exit status %d", strings.Join(args, " "), res.ExitCode)
	}
	return res.Stdout, nil
}

func (c *routerCollector) ubusObjects() map[string]bool {
	b, err := c.ubus(context.Background(), "list")
	if err != nil {
		c.o.Log.Warn("router collector: cannot list ubus objects", "err", err)
		return map[string]bool{}
	}
	return parseUbusList(b)
}

func routerReadNum(p string) (float64, bool) {
	b, err := os.ReadFile(p)
	if err != nil {
		return 0, false
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
	return v, err == nil
}

func routerSortedNames(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func routerBool(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// routerLabel cuts a label to the protocol limit of 128 characters.
func routerLabel(s string) string {
	if r := []rune(s); len(r) > metrics.MaxLabelLen {
		return string(r[:metrics.MaxLabelLen])
	}
	return s
}
```

Create `agent/collector/register_router.go`:

```go
//go:build !ovp_no_router

package collector

// The router collector is part of every build, including ovp_lite: OpenWrt
// devices are exactly what the lite build is for.
func init() { Register(newRouter()) }
```

- [ ] **Step 4: 运行测试（完整与精简构建）**

Run: `go test -race ./agent/collector/ -run 'TestRouter|TestParse|TestPingDevice' -v`
Expected: 全部 PASS。

Run: `go test ./agent/collector/ && go test -tags ovp_lite ./agent/collector/`
Expected: 两次都 `ok`（第 1、2 期的采集器测试不受影响）。

Run: `gofmt -l agent/collector`
Expected: 无输出（`want` 映射字面量的对齐由 `gofmt -w agent/collector/router_test.go` 修正）。

- [ ] **Step 5: 提交**

```bash
git add agent/collector/router.go agent/collector/register_router.go agent/collector/router_test.go
git commit -m "feat(agent): add the OpenWrt router collector"
```

---

### Task 9: 接入 `ovp-agent`，补配置参考

**Files:**
- Create: `agent/cmd/ovp-agent/router.go`
- Modify: `agent/cmd/ovp-agent/run.go`（`serve` 中四处新增）
- Modify: `agent/cmd/ovp-agent/diagnose.go`（`diagnose` 中一处新增；文件名以 Task 0 的 R7 为准）
- Test: `agent/cmd/ovp-agent/router_status_test.go`
- Modify: `site/reference/agent-config.md`、`site/zh/reference/agent-config.md`

**Interfaces:**
- Consumes：Task 3 的 `(*config.Config).PingTargets() ([]netip.Addr, error)`、字段 `StatusFile`、`WANPingTargets`；Task 4 的 `status.New(path, version, hub string, clk clock.Clock, log *slog.Logger) *status.Writer`、`(*status.Writer).Connected/Disconnected/Reported/Start`、`status.Read(path) (status.File, error)`；Task 5 的 `transport.Options.OnDisconnect func(error)`、`OnReportSent func(time.Time)`；Task 6 的 `wanping.NewDevicePinger() wanping.Pinger`；Task 8 的 `collector.SetRouterOptions(collector.RouterOptions{Clock, Targets, Pinger, NoPing, Log})`；第 1 期 `serve(ctx, cfg, clk, exit) int`、测试辅助 `capture(t)`、`newMiniHub(t)`（`srv`、`hellos`）、`wait[T](t, ch, what) T`；`meta.Version`。
- Produces（包 `main`）：`func setupRouter(cfg *config.Config, clk clock.Clock, log *slog.Logger, ping bool) error`。运行时行为：设置 `OVP_STATUS_FILE` 时写状态文件、正常退出时删除它；路由器采集器按配置的目标探测。

- [ ] **Step 1: 写失败的测试**

Create `agent/cmd/ovp-agent/router_status_test.go`:

```go
package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/agent/status"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

func TestServeWritesTheStatusFile(t *testing.T) {
	capture(t)
	hub := newMiniHub(t)
	dir := t.TempDir()
	statusPath := filepath.Join(dir, "run", "status.json")
	cfg := &config.Config{
		Hub: hub.srv.URL, EnrollToken: "ovp_enr_test", StateDir: dir,
		Collectors: "all", ProbeAllow: "local", LogLevel: "warn", StatusFile: statusPath,
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() { done <- serve(ctx, cfg, clock.Real(), func(int) {}) }()
	wait(t, hub.hellos, "Hello")

	// Bounded poll: the writer runs on its own goroutine with the real clock.
	deadline := time.Now().Add(30 * time.Second)
	for {
		f, err := status.Read(statusPath)
		if err == nil && f.Connected && f.DeviceID == 42 {
			if f.Hub != hub.srv.URL || f.PID != os.Getpid() || f.Version != meta.Version || f.LastError != "" {
				t.Errorf("status = %+v", f)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the status file never showed the connection: %+v, %v", f, err)
		}
		time.Sleep(20 * time.Millisecond)
	}

	cancel()
	wait(t, done, "serve to return")
	if _, err := os.Stat(statusPath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("status file left behind after a clean stop: %v", err)
	}
}

func TestServeRejectsBadWANPingTargets(t *testing.T) {
	_, errOut := capture(t)
	cfg := &config.Config{
		Hub: "https://mon.example.com", Token: "ovp_dev_x", StateDir: t.TempDir(),
		Collectors: "all", ProbeAllow: "local", LogLevel: "warn", WANPingTargets: "router.lan",
	}
	if code := serve(context.Background(), cfg, clock.Real(), func(int) {}); code != 2 {
		t.Errorf("exit code %d, want 2", code)
	}
	if !strings.Contains(errOut.String(), "wan_ping_targets") {
		t.Errorf("stderr = %q, want a message naming wan_ping_targets", errOut)
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./agent/cmd/ovp-agent/ -run 'TestServeWritesTheStatusFile|TestServeRejectsBadWANPingTargets'`
Expected: FAIL：第一个测试报 `the status file never showed the connection`，第二个报 `exit code 0, want 2`（或超时）。

- [ ] **Step 3: 实现**

Create `agent/cmd/ovp-agent/router.go`:

```go
package main

import (
	"log/slog"

	"github.com/tsix2019/omniviewplus/agent/collector"
	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/agent/wanping"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// setupRouter configures the router collector. It must run before any
// collector is first used. With ping=false (diagnose) support is still
// detected, but no echo request is ever sent.
func setupRouter(cfg *config.Config, clk clock.Clock, log *slog.Logger, ping bool) error {
	targets, err := cfg.PingTargets()
	if err != nil {
		return err
	}
	collector.SetRouterOptions(collector.RouterOptions{
		Clock:   clk,
		Targets: targets,
		Pinger:  wanping.NewDevicePinger(),
		NoPing:  !ping,
		Log:     log,
	})
	return nil
}
```

在 `agent/cmd/ovp-agent/run.go` 的导入列表加 `"github.com/tsix2019/omniviewplus/agent/status"`，然后在 `serve` 里做四处新增（锚点见 Task 0 的 R6；`fail`、`log`、`clk`、`ctx`、`cfg` 都是 `serve` 里已有的变量）：

1）紧接在 `allow, err := probe.ParseAllowlist(cfg.ProbeAllow)` 及其 `if err != nil { return fail(err) }` 之后、第一次使用采集器（`collector.Unknown` / `collector.NewRunner`）之前：

```go
	if err := setupRouter(cfg, clk, log, true); err != nil {
		return fail(err)
	}
	sw := status.New(cfg.StatusFile, meta.Version, cfg.Hub, clk, log) // nil without OVP_STATUS_FILE
```

2）`transport.Options{…}` 字面量里，`OnUpgrade` 字段之后加两个字段（`sw` 为 nil 时方法值照样安全，`status.Writer` 的方法对 nil 接收者是空操作）：

```go
		OnDisconnect: sw.Disconnected,
		OnReportSent: sw.Reported,
```

3）`OnWelcome` 回调里，`welcomeOnce.Do(func() { close(welcomed) })` 这一行之前加：

```go
			sw.Connected(w.GetDeviceId())
```

4）`log.Info("starting", …)` 这一行之前加：

```go
	stopStatus := sw.Start(ctx)
	defer stopStatus() // removes the status file after a clean stop
```

在 `diagnose` 函数里（R7），`cols := collector.Enabled(cfg.Collectors)` 之前加（`w` 是 diagnose 的输出目标，`log` 是它已有的日志器；`diagnose` 承诺不访问网络，所以 `ping` 为 false）：

```go
	if err := setupRouter(cfg, clk, log, false); err != nil {
		fmt.Fprintf(w, "router:     %v\n", err)
	}
```

- [ ] **Step 4: 运行测试**

Run: `go test -race ./agent/cmd/ovp-agent/`
Expected: `ok`（第 1 期的 `TestServe*`、`TestRunIsTheDefaultCommand` 照常通过）。

Run: `go build -o /tmp/ovp-agent ./agent/cmd/ovp-agent && /tmp/ovp-agent diagnose | grep -E 'unsupported metrics|wan\.'`
Expected：在普通 Linux / Windows / macOS 开发机上，`unsupported metrics on this platform:` 一行里出现全部 8 个路由器指标（`wan.up`、`wan.latency_ms`…`dhcp.leases`），没有任何 `wan.` 样本行。

- [ ] **Step 5: 补配置参考页**

`site/reference/agent-config.md` 的「Settings」表格末尾（`OVP_LOG_LEVEL` 那一行之后）追加两行：

```markdown
| `OVP_STATUS_FILE` | `--status-file` | `status_file` | empty | Write the agent's connection status as JSON to this file every 30 seconds and whenever it changes. Empty: no file. The OpenWrt package sets `/var/run/ovp-agent/status.json` |
| `OVP_WAN_PING_TARGETS` | `--wan-ping-targets` | `wan_ping_targets` | `223.5.5.5,1.1.1.1` | Router collector: up to 4 IP addresses pinged through every WAN interface every 30 seconds, 3 packets each. Host names are not accepted |
```

同一页的「Collectors」表格末尾追加：

```markdown
| `router` | `wan.up`, `wan.latency_ms`, `wan.loss_pct`, `wan.mwan3_online`, `conntrack.count`, `conntrack.max`, `wifi.clients`, `dhcp.leases`. Only on OpenWrt (needs `/bin/ubus`); reported as unsupported elsewhere. `wifi.clients` needs the `iwinfo` ubus object: install LuCI or `rpcd-mod-iwinfo` and restart the agent to enable it, otherwise it is reported as unsupported. No MAC address, IP address or host name of any client is collected |
```

并在页面末尾追加一节：

````markdown
## Status file

When `OVP_STATUS_FILE` is set, the agent keeps this file current (times are Unix seconds; `last_report_at` is 0 before the first report). The file is removed when the agent stops cleanly.

```json
{"version":"0.5.0","pid":1234,"connected":true,"device_id":12,"hub":"https://mon.example.com","last_error":"","last_report_at":1790000000,"updated_at":1790000005}
```
````

`site/zh/reference/agent-config.md` 做同样三处修改，文字为中文，代码块逐字相同：

```markdown
| `OVP_STATUS_FILE` | `--status-file` | `status_file` | 空 | 每 30 秒及状态变化时把采集端的连接状态以 JSON 写入该文件；为空时不写。OpenWrt 包设为 `/var/run/ovp-agent/status.json` |
| `OVP_WAN_PING_TARGETS` | `--wan-ping-targets` | `wan_ping_targets` | `223.5.5.5,1.1.1.1` | 路由器采集器：每 30 秒经每个 WAN 接口 ping 这些 IP（最多 4 个，每个 3 包）；不接受主机名 |
```

```markdown
| `router` | `wan.up`、`wan.latency_ms`、`wan.loss_pct`、`wan.mwan3_online`、`conntrack.count`、`conntrack.max`、`wifi.clients`、`dhcp.leases`。仅 OpenWrt（需要 `/bin/ubus`），其他系统上报为不支持。`wifi.clients` 需要 ubus 对象 `iwinfo`：安装 LuCI 或 `rpcd-mod-iwinfo` 并重启采集端后启用，否则上报为不支持。不采集任何客户端的 MAC、IP 或主机名 |
```

````markdown
## 状态文件

设置 `OVP_STATUS_FILE` 后，采集端持续更新该文件（时间为 Unix 秒；首次上报前 `last_report_at` 为 0），正常停止时删除它。

```json
{"version":"0.5.0","pid":1234,"connected":true,"device_id":12,"hub":"https://mon.example.com","last_error":"","last_report_at":1790000000,"updated_at":1790000005}
```
````

两页表格的列顺序与已有行一致（环境变量、参数、文件键、默认值、说明）；若中文页表头列顺序不同，按其顺序排列这两行的单元格。

Run: `cd site && node scripts/check-docs.mjs`
Expected: 退出码 0。

- [ ] **Step 6: 提交**

```bash
git add agent/cmd/ovp-agent site/reference/agent-config.md site/zh/reference/agent-config.md
git commit -m "feat(agent): wire the router collector and the status file into ovp-agent"
```

---

### Task 10: 精简构建 `ovp_lite` 与新发布物

规格 2.1：新增发布物 `ovp-agent-lite_<version>_linux_<arch>.tar.gz`，带 `ovp_lite` 标签、`-ldflags "-s -w"`。

**如何判断 `ovp_lite` 是否已由第 2 期建立：** Task 0 的 R10。`grep -rln 'go:build.*ovp_lite' agent/` 有输出（`stub_lite.go`、`registry_lite_test.go`、`deep_other.go` 等）说明第 2 期计划 1 已建立该标签，`ovp_lite` 构建会把 `gpu`、`smart`、`pools`、`containers`、`services` 换成「全部不支持」的占位；输出为空说明还没有任何文件使用它。两种情况本任务都执行：下面新建的 `flavor_*.go` 让标签在第 2 期之前也有实际效果（`diagnose` 显示构建类型），并用测试保证路由器采集器在两种构建里都存在。第 2 期计划 1 之后再执行时无需改动本任务的文件。

**Files:**
- Create: `agent/collector/flavor_full.go`、`agent/collector/flavor_lite.go`
- Test: `agent/collector/flavor_full_test.go`、`agent/collector/flavor_lite_test.go`
- Modify: `agent/cmd/ovp-agent/diagnose.go`（`diagnose` 中加一行输出）
- Modify: `.goreleaser.yaml`（`builds` 与 `archives` 各加一项）

**Interfaces:**
- Consumes：第 1 期 `.goreleaser.yaml`（R13）：构建 `id: agent`（带 `bundleagent` 钩子）、压缩包 `id: agent`、`checksum.name_template: SHA256SUMS`；Task 8 的 `router` 采集器。
- Produces：
  - `const collector.Flavor`：`"full"` 或 `"lite"`
  - `ovp-agent diagnose` 第三行 `build:      full|lite`
  - 发布物 `ovp-agent-lite_<version>_linux_{armv7,mipsle,mips,riscv64,386}.tar.gz`（内含 `ovp-agent`、`LICENSE*`、`NOTICE*`，无顶层目录），并列入 `SHA256SUMS`；Task 13、14 依赖这些文件名

- [ ] **Step 1: 写失败的测试**

Create `agent/collector/flavor_full_test.go`:

```go
//go:build !ovp_lite

package collector

import "testing"

func TestFlavorFull(t *testing.T) {
	if Flavor != "full" {
		t.Fatalf("Flavor = %q, want full", Flavor)
	}
	if !hasCollector("router") {
		t.Fatal("the full build must include the router collector")
	}
}

func hasCollector(name string) bool {
	for _, c := range Enabled("all") {
		if c.Name() == name {
			return true
		}
	}
	return false
}
```

Create `agent/collector/flavor_lite_test.go`:

```go
//go:build ovp_lite

package collector

import "testing"

func TestFlavorLite(t *testing.T) {
	if Flavor != "lite" {
		t.Fatalf("Flavor = %q, want lite", Flavor)
	}
	if !hasCollector("router") {
		t.Fatal("the lite build exists for routers: it must include the router collector")
	}
}

func hasCollector(name string) bool {
	for _, c := range Enabled("all") {
		if c.Name() == name {
			return true
		}
	}
	return false
}
```

Run: `go test ./agent/collector/ -run TestFlavor; go test -tags ovp_lite ./agent/collector/ -run TestFlavor`
Expected: 两次都编译失败，`undefined: Flavor`。

- [ ] **Step 2: 实现**

Create `agent/collector/flavor_full.go`:

```go
//go:build !ovp_lite

package collector

// Flavor names this build. The low-resource build made with -tags ovp_lite
// (phase 2 spec 4, phase 3 spec 2.1) reports "lite".
const Flavor = "full"
```

Create `agent/collector/flavor_lite.go`:

```go
//go:build ovp_lite

package collector

// Flavor names this build: the low-resource build for routers. It leaves
// out the GPU, SMART, storage pool, container and service collectors.
const Flavor = "lite"
```

在 `diagnose` 函数里，打印 `platform:   …` 的那一行之后加：

```go
	fmt.Fprintf(w, "build:      %s\n", collector.Flavor)
```

Run: `go test ./agent/collector/ && go test -tags ovp_lite ./agent/collector/ && go test ./agent/cmd/ovp-agent/`
Expected: 全部 `ok`。

- [ ] **Step 3: 修改 `.goreleaser.yaml`**

在 `builds:` 下、`- id: agent` 一项之后（`- id: hub` 之前）插入下面一项。它**没有** `hooks.post`：服务端的 `/dl/` 只分发完整版采集端，精简版不进 `build/agents`。

```yaml
  # Low-resource agent for routers (phase 3 spec 2.1). Not bundled into the
  # hub: the hub only serves full agents under /dl/.
  - id: agent-lite
    main: ./agent/cmd/ovp-agent
    binary: ovp-agent
    env:
      - CGO_ENABLED=0
    flags:
      - -trimpath
    tags:
      - ovp_lite
    ldflags:
      - -s -w
      - -X github.com/tsix2019/omniviewplus/proto/meta.Version={{ .Version }}
      - -X github.com/tsix2019/omniviewplus/proto/meta.Commit={{ .ShortCommit }}
      - -X github.com/tsix2019/omniviewplus/proto/meta.Date={{ time "2006-01-02" }}
    goos:
      - linux
    goarch:
      - arm
      - mipsle
      - mips
      - riscv64
      - "386"
    goarm:
      - "7"
    gomips:
      - softfloat
```

在 `archives:` 下、`- id: agent` 一项之后插入：

```yaml
  - id: agent-lite
    ids:
      - agent-lite
    name_template: "ovp-agent-lite_{{ .Version }}_{{ .Os }}_{{ .Arch }}{{ if .Arm }}v{{ .Arm }}{{ end }}"
    formats:
      - tar.gz
    files:
      - LICENSE*
      - NOTICE*
```

（若 R13 显示采集端压缩包的 `name_template` 写法不同，lite 的模板照它写，只把前缀 `ovp-agent_` 换成 `ovp-agent-lite_`。其他计划追加的 `homebrew_casks`、`scoops`、`winget`、`dockers_v2` 只引用 `ids: [agent]`，不受影响。）

- [ ] **Step 4: 校验配置并跑快照构建**

Run: `goreleaser check`
Expected: 末行 `1 configuration file(s) validated`，无弃用提示。报未知键时以提示和 <https://goreleaser.com/customization/builds/go/>、<https://goreleaser.com/customization/archive/> 的当前内容为准修正。

Run（与第 1 期计划 7 的快照命令相同；本地没有 Docker 时 `--skip=sign,docker`）:

```bash
goreleaser release --snapshot --clean --skip=sign,docker
ls dist/ovp-agent-lite_*_linux_*.tar.gz
for f in dist/ovp-agent-lite_*_linux_*.tar.gz; do tar -tzf "$f" | sort | tr '\n' ' '; echo; done
grep -c 'ovp-agent-lite_' dist/SHA256SUMS
tar -tzf dist/ovp-hub_*_linux_amd64.tar.gz | grep -c '^agents/'
find dist -path '*agent-lite*' -name ovp-agent -exec ls -l {} \;
```

Expected：
- 五个文件：`ovp-agent-lite_<ver>_linux_386.tar.gz`、`…_armv7.tar.gz`、`…_mips.tar.gz`、`…_mipsle.tar.gz`、`…_riscv64.tar.gz`（文件名里是 `armv7`、`mipsle`，没有 `arm_7`、`softfloat`）。
- 每个压缩包的清单是 `ovp-agent` 加上存在的 `LICENSE`、`NOTICE`，没有顶层目录。
- `SHA256SUMS` 中 `ovp-agent-lite_` 行数为 `5`。
- 服务端压缩包里 `agents/` 下仍是 11 个完整版文件（lite 没有混进去）。
- `mipsle` 精简版二进制不超过约 8MB（把字节数记进 Task 16 的验证记录）。

如本机有 QEMU 用户态（第 1 期 CI 用它做 mipsle/armv7 冒烟）：

Run: `qemu-mipsel-static "$(find dist -path '*agent-lite_linux_mipsle*' -name ovp-agent)" diagnose | sed -n '1,3p'`
Expected: 第三行为 `build:      lite`。

- [ ] **Step 5: 提交**

```bash
git add agent/collector/flavor_full.go agent/collector/flavor_lite.go agent/collector/flavor_full_test.go agent/collector/flavor_lite_test.go agent/cmd/ovp-agent .goreleaser.yaml
git commit -m "build: publish ovp_lite agent archives for routers"
```

---

### Task 11: 默认全局规则 `wan.up`、`wan.loss_pct`（服务端）

规格 2.3：新增默认全局规则 `wan.up` < 1（critical）、`wan.loss_pct` > 20（warning，持续 120 秒）。沿用第 2 期计划 3 的种子做法：`settings` 表里的标记键保证每个数据库只写一次，之后用户的编辑或删除都不会被恢复；升级前用户已为同一指标建过全局规则时跳过该指标。标记键用 `seed.rules.v3`（第 2 期计划 3 约定后续种子依次用新键）。

**Files:**
- Create: `hub/alert/seed_v3.go`
- Test: `hub/alert/seed_v3_test.go`、`hub/alert/seed_v3_blackbox_test.go`
- Modify: `hub/alert/` 中引擎的 `load` 方法所在文件（R15）

**Interfaces:**
- Consumes：`store.Open(ctx, path, clk)`、`(*store.Store).Write(ctx, fn func(*sql.Tx) error) error`、`Reader() *sql.DB`、`GetSetting(ctx, key) (string, bool, error)`、`CreateDevice(ctx, name, group, tokenHash, fingerprint string) (int64, error)`、`TouchDevice(id, tsMS int64)`、`AppendSamples([]store.SamplePoint)`、`Flush(ctx) error`；`clock.Clock`；表 `alert_rules`、`alerts`、`settings`（R17）；`hubtest.New(t)`（字段 `Store`、`Clock`、`Secret`、`Ingest`、`Bus`、`Server`）；`notify.NewDispatcher(st, box, clk)`、`(*notify.Dispatcher).Close()`；`alert.NewEngine(st, ing, n, bus, clk, publicURL)`、`(*alert.Engine).RegisterRoutes(s)`、`(*alert.Engine).Run(ctx)`。
- Produces（包 `alert`）：`func SeedRulesV3(ctx context.Context, st *store.Store, clk clock.Clock) error`；引擎启动时在已有种子之后调用它。

种子规则（`scope_type='global'`、`scope_value=''`、`kind='metric'`、`label='*'`、`recover_threshold=NULL`、`repeat_sec=1800`、`channel_ids='[]'`、`enabled=1`）：

| name | metric | op | threshold | duration_sec | severity |
|---|---|---|---|---|---|
| WAN down | `wan.up` | `<` | 1 | 60 | critical |
| WAN packet loss high | `wan.loss_pct` | `>` | 20 | 120 | warning |

规则名用英文；若 `grep -n '"cpu.usage"' -B2 -A2 hub/alert/*.go` 显示第 1 期默认规则的名字是中文，把两条名字换成「WAN 断开」「WAN 丢包率过高」。规格没有给 `wan.up` 的持续时间，按协调者决定取 60 秒，使 PPPoE 重拨这类短暂掉线不触发告警。

- [ ] **Step 1: 写失败的单元测试**

Create `hub/alert/seed_v3_test.go`:

```go
package alert

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

func newSeedV3Store(t *testing.T) (*store.Store, *clock.Fake) {
	t.Helper()
	clk := clock.NewFake(time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC))
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st, clk
}

func seedV3Exec(t *testing.T, st *store.Store, q string, args ...any) {
	t.Helper()
	if err := st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(q, args...)
		return err
	}); err != nil {
		t.Fatalf("exec %q: %v", q, err)
	}
}

func countRouterRules(t *testing.T, st *store.Store, where string, args ...any) int {
	t.Helper()
	q := `SELECT COUNT(*) FROM alert_rules WHERE metric IN ('wan.up','wan.loss_pct')`
	if where != "" {
		q += " AND " + where
	}
	var n int
	if err := st.Reader().QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSeedRulesV3InsertsOnce(t *testing.T) {
	ctx := context.Background()
	st, clk := newSeedV3Store(t)
	for i := 0; i < 2; i++ {
		if err := SeedRulesV3(ctx, st, clk); err != nil {
			t.Fatal(err)
		}
	}
	if n := countRouterRules(t, st, ""); n != 2 {
		t.Fatalf("%d router rules, want 2", n)
	}
	if n := countRouterRules(t, st, `scope_type = 'global' AND scope_value = '' AND kind = 'metric' AND label = '*'
		AND recover_threshold IS NULL AND repeat_sec = 1800 AND channel_ids = '[]' AND enabled = 1 AND created_at = ?`,
		clk.Now().UnixMilli()); n != 2 {
		t.Fatalf("%d rules have the common column values, want 2", n)
	}
	type row struct {
		op        string
		threshold float64
		duration  int
		severity  string
	}
	for metric, want := range map[string]row{
		"wan.up":       {"<", 1, 60, "critical"},
		"wan.loss_pct": {">", 20, 120, "warning"},
	} {
		var got row
		if err := st.Reader().QueryRow(`SELECT op, threshold, duration_sec, severity FROM alert_rules WHERE metric = ?`, metric).
			Scan(&got.op, &got.threshold, &got.duration, &got.severity); err != nil {
			t.Fatalf("%s: %v", metric, err)
		}
		if got != want {
			t.Errorf("%s: got %+v, want %+v", metric, got, want)
		}
	}
	if v, ok, err := st.GetSetting(ctx, "seed.rules.v3"); err != nil || !ok || v == "" {
		t.Fatalf("marker = (%q, %v, %v)", v, ok, err)
	}
}

func TestSeedRulesV3NeverRestoresUserChanges(t *testing.T) {
	ctx := context.Background()
	st, clk := newSeedV3Store(t)
	if err := SeedRulesV3(ctx, st, clk); err != nil {
		t.Fatal(err)
	}
	seedV3Exec(t, st, `UPDATE alert_rules SET threshold = 50, enabled = 0 WHERE metric = 'wan.loss_pct'`)
	seedV3Exec(t, st, `DELETE FROM alert_rules WHERE metric = 'wan.up'`)
	if err := SeedRulesV3(ctx, st, clk); err != nil {
		t.Fatal(err)
	}
	if n := countRouterRules(t, st, ""); n != 1 {
		t.Fatalf("%d rules after re-seed, want 1 (the deleted rule stays deleted)", n)
	}
	if n := countRouterRules(t, st, `metric = 'wan.loss_pct' AND threshold = 50 AND enabled = 0`); n != 1 {
		t.Fatal("the edited rule was overwritten")
	}
}

func TestSeedRulesV3SkipsMetricsTheUserAlreadyCovers(t *testing.T) {
	ctx := context.Background()
	st, clk := newSeedV3Store(t)
	seedV3Exec(t, st, `INSERT INTO alert_rules (name, scope_type, kind, metric, op, threshold, created_at)
		VALUES ('my wan', 'global', 'metric', 'wan.up', '<', 1, 1)`)
	seedV3Exec(t, st, `INSERT INTO alert_rules (name, scope_type, scope_value, kind, metric, threshold, created_at)
		VALUES ('one router', 'device', '7', 'metric', 'wan.loss_pct', 5, 1)`)
	if err := SeedRulesV3(ctx, st, clk); err != nil {
		t.Fatal(err)
	}
	if n := countRouterRules(t, st, `metric = 'wan.up'`); n != 1 {
		t.Errorf("%d wan.up rules, want only the user's", n)
	}
	if n := countRouterRules(t, st, `metric = 'wan.loss_pct' AND scope_type = 'global'`); n != 1 {
		t.Errorf("%d global wan.loss_pct rules, want 1 seeded (a device rule does not cover it)", n)
	}
}
```

Run: `go test ./hub/alert/ -run TestSeedRulesV3 -v`
Expected: 编译失败，`undefined: SeedRulesV3`。

- [ ] **Step 2: 实现种子**

Create `hub/alert/seed_v3.go`:

```go
package alert

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// seedRulesV3Key marks that the router default rules (phase 3 spec 2.3)
// were offered to this database. Never reuse it for another seed set.
const seedRulesV3Key = "seed.rules.v3"

type routerSeedRule struct {
	name        string
	metric      string
	op          string
	threshold   float64
	durationSec int
	severity    string
}

func seedRulesV3() []routerSeedRule {
	return []routerSeedRule{
		{"WAN down", "wan.up", "<", 1, 60, "critical"}, // 60 s: a PPPoE redial does not alert
		{"WAN packet loss high", "wan.loss_pct", ">", 20, 120, "warning"},
	}
}

// SeedRulesV3 inserts the router default global rules exactly once per
// database. Rules the user edits or deletes afterwards are never restored,
// and a metric that already has a global metric rule is skipped.
func SeedRulesV3(ctx context.Context, st *store.Store, clk clock.Clock) error {
	now := clk.Now().UnixMilli()
	return st.Write(ctx, func(tx *sql.Tx) error {
		var marker string
		err := tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, seedRulesV3Key).Scan(&marker)
		if err == nil {
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		covered := map[string]bool{}
		rows, err := tx.QueryContext(ctx, `SELECT DISTINCT metric FROM alert_rules WHERE scope_type = 'global' AND kind = 'metric'`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var m string
			if err := rows.Scan(&m); err != nil {
				rows.Close()
				return err
			}
			covered[m] = true
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()

		for _, r := range seedRulesV3() {
			if covered[r.metric] {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO alert_rules
				(name, scope_type, scope_value, kind, metric, label, op, threshold, recover_threshold,
				 duration_sec, severity, repeat_sec, channel_ids, enabled, created_at)
				VALUES (?, 'global', '', 'metric', ?, '*', ?, ?, NULL, ?, ?, 1800, '[]', 1, ?)`,
				r.name, r.metric, r.op, r.threshold, r.durationSec, r.severity, now); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)`,
			seedRulesV3Key, strconv.FormatInt(now, 10))
		return err
	})
}
```

Run: `go test ./hub/alert/ -run TestSeedRulesV3 -v`
Expected: 三个测试 PASS。

- [ ] **Step 3: 写引擎层面的失败测试**

Create `hub/alert/seed_v3_blackbox_test.go`:

```go
package alert_test

import (
	"context"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/alert"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// newRouterAlertEnv is hubtest plus a running alert engine (hubtest itself
// does not start one).
func newRouterAlertEnv(t *testing.T) (*hubtest.Env, context.Context) {
	t.Helper()
	h := hubtest.New(t)
	ctx, cancel := context.WithCancel(context.Background())
	disp := notify.NewDispatcher(h.Store, h.Secret, h.Clock)
	eng := alert.NewEngine(h.Store, h.Ingest, disp, h.Bus, h.Clock, "")
	eng.RegisterRoutes(h.Server)
	done := make(chan struct{})
	go func() {
		defer close(done)
		eng.Run(ctx)
	}()
	// Registered after hubtest's own cleanups, so it runs before the store closes.
	t.Cleanup(func() {
		cancel()
		<-done
		disp.Close()
	})
	return h, ctx
}

// A router whose WAN is down and whose other WAN loses half its packets for
// more than two minutes trips both seeded rules.
func TestSeededWANRulesFire(t *testing.T) {
	env, ctx := newRouterAlertEnv(t)
	dev, err := env.Store.CreateDevice(ctx, "router-1", "", "p3-01-token-hash-1", "")
	if err != nil {
		t.Fatal(err)
	}
	firing := func() map[string]string {
		rows, err := env.Store.Reader().Query(`SELECT r.metric, a.severity FROM alerts a
			JOIN alert_rules r ON r.id = a.rule_id
			WHERE a.device_id = ? AND a.kind = 'metric' AND a.resolved_at IS NULL`, dev)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[string]string{}
		for rows.Next() {
			var m, sev string
			if err := rows.Scan(&m, &sev); err != nil {
				t.Fatal(err)
			}
			out[m] = sev
		}
		return out
	}

	deadline := time.Now().Add(5 * time.Second) // real time; bounds a stuck test
	for {
		// Each round moves the fake clock one evaluation period ahead and
		// refreshes the samples so they never count as stale.
		env.Clock.Advance(10 * time.Second)
		now := env.Clock.Now().UnixMilli()
		env.Store.TouchDevice(dev, now)
		env.Store.AppendSamples([]store.SamplePoint{
			{DeviceID: dev, Metric: "wan.up", Label: "wanb", TS: now, Value: 0},
			{DeviceID: dev, Metric: "wan.loss_pct", Label: "wan:223.5.5.5", TS: now, Value: 50},
		})
		if err := env.Store.Flush(ctx); err != nil {
			t.Fatal(err)
		}
		f := firing()
		if f["wan.up"] == "critical" && f["wan.loss_pct"] == "warning" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("firing = %v; want wan.up critical and wan.loss_pct warning", f)
		}
		time.Sleep(2 * time.Millisecond)
	}
}
```

Run: `go test -tags nowebui ./hub/alert/ -run TestSeededWANRulesFire -v`
Expected: FAIL，`firing = map[]; want wan.up critical and wan.loss_pct warning`（引擎还没调用新种子）。

- [ ] **Step 4: 把种子接入引擎**

在引擎的 `load` 方法里（R15），紧接在已有的种子调用之后——第 2 期计划 3 已执行时是 `SeedRulesV2(ctx, e.st, e.clk)` 那段之后，否则是 `seedDefaultRules(ctx, e.st, …)` 那段之后——且在读取进行中告警（`ListFiringAlerts`）之前，加：

```go
	if err := SeedRulesV3(ctx, e.st, e.clk); err != nil {
		slog.Error("alert: seeding router default rules failed", "err", err)
	}
```

必须在第 1 期种子之后：第 1 期的种子以「规则表为空」为条件，先写入本种子会让它不再执行。`e.st`、`e.clk` 是第 1 期计划 5 `type Engine struct` 中存储（`*store.Store`）和时钟（`clock.Clock`）字段的名字；文件若还没导入 `log/slog`，加上导入。

Run: `go test -tags nowebui ./hub/alert/ -run 'TestSeedRulesV3|TestSeededWANRulesFire' -v`
Expected: 全部 PASS。

Run: `go test -tags nowebui ./hub/...`
Expected: 全部 `ok`。若第 1 期或第 2 期有断言「默认规则条数」的测试因多出两条而失败，把该断言的期望值加 2，并在提交说明里列出改了哪些测试。

- [ ] **Step 5: 提交**

```bash
git add hub/alert
git commit -m "feat(alert): seed default rules for WAN down and WAN packet loss"
```

---

### Task 12: 网页「路由器」标签页

规格 2.3：设备详情页新增「路由器」标签页（WAN 状态、延迟与丢包曲线、连接数、Wi-Fi 客户端数）。只在该设备有路由器指标（`wan.`、`conntrack.`、`wifi.`、`dhcp.` 任一前缀的最新值）时出现。按第 2 期计划 6 Task 6 的约定，本任务只往 `DEEP_TAB_COMPONENTS` 末尾追加一项，不替换 `tabs.ts`、不改 `DeviceDeepSection.vue`（它已按 `visible` 过滤），所以「路由器」排在已有标签页之后。**Task 0 的 R18 为「不存在」时本任务暂缓**（见 R18）。

**Files:**
- Create: `web/src/models/router.ts`、`web/src/models/router.test.ts`
- Create: `web/src/components/deep/RouterTab.vue`、`web/src/components/deep/RouterTab.test.ts`
- Create: `web/src/components/deep/DeviceDeepSection.router.test.ts`
- Modify: `web/src/models/capabilities.ts`（`DEEP_TABS`、`deepTabState`）
- Modify: `web/src/components/deep/tabs.ts`（加两行导入，数组末尾追加一项）
- Modify: `web/src/i18n/en.json`、`web/src/i18n/zh-CN.json`

**Interfaces:**
- Consumes（第 1 期网页 p1-06 与第 2 期计划 6）：`GlassCard`（默认导入 `@/components/GlassCard.vue`）；测试用 `@/test/mount` 的 `mountOptions()`，`@/api/client` 的 `apiFetch` 与 `@/api/sse` 的 `openStream`（测试里 `vi.mock`）；`@/models/metrics` 的 `type RangeKey`；组件 `RangeSelect`（`@/components/RangeSelect.vue`，`v-model: RangeKey`）、`StatusPill`（`@/components/StatusPill.vue`，属性 `tone: 'ok' | 'warn' | 'crit' | 'info' | 'muted' | 'accent'`）、`MetricPanel`（属性 `deviceId`、`metric`、`unit`、`title`、`range`、`label?`）；`@/models/chartOptions` 的 `formatUnit`、`type Unit`（`'percent' | 'bytes' | 'bps' | 'celsius' | 'rpm' | 'watt' | 'days' | 'none'`）；`@/models/metricHistory` 的 `valueOf(latest, metric, label)`；`@/models/capabilities` 的 `type Device`、`type LatestValue`（`{metric, label, ts, value}`）、`deepTabState`、`DEEP_TABS`；`@/components/deep/tabs` 的 `DEEP_TAB_COMPONENTS: DeepTabEntry[]`（`DeepTabEntry { key; component; visible?: (latest, device) => boolean }`）；`DeviceDeepSection` 现有的标签栏、`visible` 过滤与快照订阅（不改）；CSS 类 `stack`、`muted`、`p2-panel__title`、`p2-table`、`p2-grid`、`p2-tile`、`p2-tile__label`、`p2-tile__value`。
- Produces：
  - `@/models/router`：`ROUTER_PREFIXES`、`hasRouterMetrics(latest): boolean`、`splitLabel(label): [string, string]`、`type WanTarget = { target: string; latencyMs: number | null; lossPct: number | null }`、`type WanRow = { iface: string; up: boolean; mwan3Online: boolean | null; targets: WanTarget[] }`、`wanRows(latest): WanRow[]`、`type WifiRow = { radio: string; ssid: string; clients: number }`、`wifiRows(latest): WifiRow[]`、`wifiTotal(rows): number`、`conntrackUsage(latest): { count: number; max: number | null; pct: number | null } | null`、`formatMs(v): string`
  - `DeepTab` 增加 `'router'`；`deepTabState('router', …)` 有路由器指标时为 `'ok'`，否则 `'no_data'`
  - `DEEP_TAB_COMPONENTS` 末尾多一项 `{ key: 'router', component: RouterTab, visible: hasRouterMetrics }`
  - 组件 `RouterTab`（属性 `device`、`latest`）
  - 语言包：`deep.tabs.router`；顶层键 `routerTab.*`

- [ ] **Step 1: 写模型的失败测试**

Create `web/src/models/router.test.ts`:

```ts
import { describe, expect, it } from 'vitest'
import { deepTabState, type DeviceCaps, type LatestValue } from './capabilities'
import { conntrackUsage, formatMs, hasRouterMetrics, splitLabel, wanRows, wifiRows, wifiTotal } from './router'

const v = (metric: string, label: string, value: number): LatestValue => ({ metric, label, ts: 1, value })

const latest: LatestValue[] = [
  v('cpu.usage', '', 12),
  v('wan.up', 'wanb', 0),
  v('wan.up', 'wan', 1),
  v('wan.up', 'wan6', 1),
  v('wan.mwan3_online', 'wan', 1),
  v('wan.mwan3_online', 'wanb', 0),
  v('wan.latency_ms', 'wan:223.5.5.5', 8.4),
  v('wan.loss_pct', 'wan:223.5.5.5', 0),
  v('wan.loss_pct', 'wan:1.1.1.1', 100),
  v('wan.latency_ms', 'wan6:2400:3200::1', 21),
  v('wan.loss_pct', 'wan6:2400:3200::1', 33.3),
  v('wan.loss_pct', 'ghost:9.9.9.9', 5),
  v('conntrack.count', '', 345),
  v('conntrack.max', '', 16384),
  v('wifi.clients', 'radio1:Guest', 0),
  v('wifi.clients', 'radio0:OpenWrt', 2),
  v('wifi.clients', 'radio1:OpenWrt_5G', 1),
  v('dhcp.leases', '', 3),
]

describe('router model', () => {
  it('detects router metrics', () => {
    expect(hasRouterMetrics(latest)).toBe(true)
    expect(hasRouterMetrics([v('cpu.usage', '', 1), v('net.rx_bps', 'eth0', 1)])).toBe(false)
    expect(hasRouterMetrics([v('dhcp.leases', '', 0)])).toBe(true)
  })

  it('splits labels at the first colon only', () => {
    expect(splitLabel('wan6:2400:3200::1')).toEqual(['wan6', '2400:3200::1'])
    expect(splitLabel('radio0:My:SSID')).toEqual(['radio0', 'My:SSID'])
    expect(splitLabel('plain')).toEqual(['plain', ''])
  })

  it('groups WAN state, mwan3 and ping results per interface', () => {
    expect(wanRows(latest)).toEqual([
      {
        iface: 'wan', up: true, mwan3Online: true,
        targets: [
          { target: '1.1.1.1', latencyMs: null, lossPct: 100 },
          { target: '223.5.5.5', latencyMs: 8.4, lossPct: 0 },
        ],
      },
      { iface: 'wan6', up: true, mwan3Online: null, targets: [{ target: '2400:3200::1', latencyMs: 21, lossPct: 33.3 }] },
      { iface: 'wanb', up: false, mwan3Online: false, targets: [] },
    ])
  })

  it('lists Wi-Fi networks and the total', () => {
    const rows = wifiRows(latest)
    expect(rows).toEqual([
      { radio: 'radio0', ssid: 'OpenWrt', clients: 2 },
      { radio: 'radio1', ssid: 'Guest', clients: 0 },
      { radio: 'radio1', ssid: 'OpenWrt_5G', clients: 1 },
    ])
    expect(wifiTotal(rows)).toBe(3)
  })

  it('computes conntrack usage', () => {
    const c = conntrackUsage(latest)
    expect(c?.count).toBe(345)
    expect(c?.max).toBe(16384)
    expect(c?.pct).toBeCloseTo(2.1057, 3)
    expect(conntrackUsage([v('conntrack.count', '', 5)])).toEqual({ count: 5, max: null, pct: null })
    expect(conntrackUsage([])).toBeNull()
  })

  it('formats latency', () => {
    expect(formatMs(8.4)).toBe('8.4 ms')
    expect(formatMs(41.6)).toBe('42 ms')
  })

  it('shows the router tab only as ok when router metrics exist', () => {
    const d: DeviceCaps = { capabilities: [], unsupported: [], agent_version: '0.5.0' }
    expect(deepTabState('router', d, latest)).toBe('ok')
    expect(deepTabState('router', d, [v('cpu.usage', '', 1)])).toBe('no_data')
  })
})
```

Run: `pnpm --dir web exec vitest run src/models/router.test.ts`
Expected: FAIL，`Failed to resolve import "./router"`。

- [ ] **Step 2: 写模型并改能力判定**

Create `web/src/models/router.ts`:

```ts
import type { LatestValue } from '@/models/capabilities'

// Metric prefixes of the agent's router collector (phase 3 spec 2.3).
export const ROUTER_PREFIXES = ['wan.', 'conntrack.', 'wifi.', 'dhcp.'] as const

export function hasRouterMetrics(latest: LatestValue[]): boolean {
  return latest.some((v) => ROUTER_PREFIXES.some((prefix) => v.metric.startsWith(prefix)))
}

// splitLabel splits "<first>:<rest>" at the first colon, so IPv6 targets
// and SSIDs keep their own colons.
export function splitLabel(label: string): [string, string] {
  const i = label.indexOf(':')
  return i < 0 ? [label, ''] : [label.slice(0, i), label.slice(i + 1)]
}

export interface WanTarget {
  target: string
  latencyMs: number | null
  lossPct: number | null
}

export interface WanRow {
  iface: string
  up: boolean
  mwan3Online: boolean | null
  targets: WanTarget[]
}

const byText = (a: string, b: string): number => (a < b ? -1 : a > b ? 1 : 0)

export function wanRows(latest: LatestValue[]): WanRow[] {
  const rows = new Map<string, WanRow>()
  for (const v of latest) {
    if (v.metric === 'wan.up') rows.set(v.label, { iface: v.label, up: v.value >= 1, mwan3Online: null, targets: [] })
  }
  for (const v of latest) {
    if (v.metric === 'wan.mwan3_online') {
      const row = rows.get(v.label)
      if (row) row.mwan3Online = v.value >= 1
      continue
    }
    if (v.metric !== 'wan.latency_ms' && v.metric !== 'wan.loss_pct') continue
    const [iface, target] = splitLabel(v.label)
    const row = rows.get(iface)
    if (!row) continue
    let t = row.targets.find((x) => x.target === target)
    if (!t) {
      t = { target, latencyMs: null, lossPct: null }
      row.targets.push(t)
    }
    if (v.metric === 'wan.latency_ms') t.latencyMs = v.value
    else t.lossPct = v.value
  }
  const out = [...rows.values()].sort((a, b) => byText(a.iface, b.iface))
  for (const row of out) row.targets.sort((a, b) => byText(a.target, b.target))
  return out
}

export interface WifiRow {
  radio: string
  ssid: string
  clients: number
}

export function wifiRows(latest: LatestValue[]): WifiRow[] {
  return latest
    .filter((v) => v.metric === 'wifi.clients')
    .map((v) => {
      const [radio, ssid] = splitLabel(v.label)
      return { radio, ssid, clients: v.value }
    })
    .sort((a, b) => byText(a.radio, b.radio) || byText(a.ssid, b.ssid))
}

export function wifiTotal(rows: WifiRow[]): number {
  return rows.reduce((sum, row) => sum + row.clients, 0)
}

export function conntrackUsage(latest: LatestValue[]): { count: number; max: number | null; pct: number | null } | null {
  const count = latest.find((v) => v.metric === 'conntrack.count' && v.label === '')?.value
  if (count === undefined) return null
  const max = latest.find((v) => v.metric === 'conntrack.max' && v.label === '')?.value ?? null
  return { count, max, pct: max !== null && max > 0 ? Math.min((count / max) * 100, 100) : null }
}

export function formatMs(v: number): string {
  return `${v < 10 ? v.toFixed(1) : Math.round(v)} ms`
}
```

修改 `web/src/models/capabilities.ts`：

1）文件顶部导入区加：

```ts
import { hasRouterMetrics } from '@/models/router'
```

（`router.ts` 对本文件只有 `import type`，运行时不成环。）

2）把 `DEEP_TABS` 那一行替换为（在末尾加 `'router'`；若后续计划已在末尾加过别的键，保留它们，只把 `'router'` 加在最后）：

```ts
export const DEEP_TABS = ['sensors', 'gpu', 'disks', 'containers', 'services', 'traffic', 'router'] as const
```

3）把 `deepTabState` 整个函数替换为下面的版本（若第 2 期之后的计划给它加过分支，保留那些分支）：

```ts
export function deepTabState(tab: DeepTab, device: DeviceCaps, latest: LatestValue[]): TabState {
  switch (tab) {
    case 'router':
      // The tab is only listed when router metrics exist (see components/deep/tabs.ts).
      return hasRouterMetrics(latest) ? 'ok' : 'no_data'
    case 'sensors':
      return metricState(device, latest, ['temp.', 'fan.'], ['temp.celsius', 'fan.rpm'])
    case 'gpu':
      return metricState(device, latest, ['gpu.'], ['gpu.usage'])
    case 'disks':
      return snapshotState(device, latest, [CAP.snapshotSmart, CAP.snapshotPools])
    case 'containers':
      return snapshotState(device, latest, [CAP.snapshotContainers])
    case 'services':
      return snapshotState(device, latest, [CAP.snapshotServices])
    case 'traffic':
      return 'ok'
  }
}
```

Run: `pnpm --dir web exec vitest run src/models/router.test.ts src/models/capabilities.test.ts`
Expected: 全部通过。

- [ ] **Step 3: 写组件与标签栏的失败测试**

Create `web/src/components/deep/RouterTab.test.ts`:

```ts
import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { mountOptions } from '@/test/mount'
import type { Device, LatestValue } from '@/models/capabilities'
import RouterTab from './RouterTab.vue'

const device = { id: 9, capabilities: [], unsupported: [], agent_version: '0.5.0' } as unknown as Device
const v = (metric: string, label: string, value: number): LatestValue => ({ metric, label, ts: 1, value })

function mountTab(latest: LatestValue[]) {
  const options = mountOptions()
  return mount(RouterTab, {
    props: { device, latest },
    global: { ...options.global, stubs: { ...options.global.stubs, MetricPanel: true } },
  })
}

describe('RouterTab', () => {
  it('shows WAN state, ping results, connections, leases and Wi-Fi clients', () => {
    const w = mountTab([
      v('wan.up', 'wan', 1),
      v('wan.up', 'wanb', 0),
      v('wan.mwan3_online', 'wan', 1),
      v('wan.latency_ms', 'wan:223.5.5.5', 8.4),
      v('wan.loss_pct', 'wan:223.5.5.5', 0),
      v('conntrack.count', '', 345),
      v('conntrack.max', '', 16384),
      v('wifi.clients', 'radio0:OpenWrt', 2),
      v('wifi.clients', 'radio1:Guest', 0),
      v('dhcp.leases', '', 3),
    ])
    const text = w.text()
    for (const want of ['wanb', 'Up', 'Down', 'Online', '223.5.5.5', '8.4 ms', '345 / 16384', 'OpenWrt', 'Guest']) {
      expect(text).toContain(want)
    }
    const panels = w.findAllComponents({ name: 'MetricPanel' })
    expect(panels.map((p) => p.props('metric'))).toEqual(['wan.latency_ms', 'wan.loss_pct', 'conntrack.count', 'wifi.clients'])
    expect(panels[0].props('deviceId')).toBe(9)
  })

  it('explains what is missing', () => {
    const w = mountTab([v('dhcp.leases', '', 0)])
    expect(w.text()).toContain('No WAN interface reported.')
    expect(w.text()).toContain('No wireless network reported.')
    expect(w.findAllComponents({ name: 'MetricPanel' }).map((p) => p.props('metric'))).toEqual(['wan.latency_ms', 'wan.loss_pct'])
  })
})
```

Create `web/src/components/deep/DeviceDeepSection.router.test.ts`:

```ts
import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/api/sse', () => ({ openStream: vi.fn(() => vi.fn()) }))
vi.mock('./tabs', async () => {
  const { defineComponent, h } = await import('vue')
  const { hasRouterMetrics } = await import('@/models/router')
  const stub = (text: string) => defineComponent({ props: ['device', 'latest'], setup: () => () => h('div', { class: 'tab-body' }, text) })
  return {
    // Same shape as the real registry: the router entry is appended last.
    DEEP_TAB_COMPONENTS: [
      { key: 'sensors', component: stub('SENSORS') },
      { key: 'router', component: stub('ROUTER'), visible: hasRouterMetrics },
    ],
  }
})

import { mountOptions } from '@/test/mount'
import type { Device } from '@/models/capabilities'
import DeviceDeepSection from './DeviceDeepSection.vue'

const device = { id: 7, capabilities: ['snapshot.services'], unsupported: [], agent_version: '0.5.0' } as unknown as Device

describe('DeviceDeepSection with the router tab', () => {
  it('hides the router tab without router metrics', () => {
    const w = mount(DeviceDeepSection, { props: { device, latest: [{ metric: 'temp.celsius', label: 'cpu', ts: 1, value: 40 }] }, ...mountOptions() })
    const tabs = w.findAll('[role="tab"]')
    expect(tabs.map((t) => t.text())).toEqual(['Sensors'])
    expect(tabs[0]!.attributes('aria-selected')).toBe('true')
    expect(w.find('.tab-body').text()).toBe('SENSORS')
  })

  it('lists the router tab after the others when router metrics exist', async () => {
    const w = mount(DeviceDeepSection, { props: { device, latest: [{ metric: 'wan.up', label: 'wan', ts: 1, value: 1 }] }, ...mountOptions() })
    const tabs = w.findAll('[role="tab"]')
    expect(tabs.map((t) => t.text())).toEqual(['Sensors', 'Router'])
    await tabs[1]!.trigger('click')
    expect(w.find('.tab-body').text()).toBe('ROUTER')
  })
})
```

Run: `pnpm --dir web exec vitest run src/components/deep/RouterTab.test.ts src/components/deep/DeviceDeepSection.router.test.ts`
Expected: `RouterTab.test.ts` FAIL，`Failed to resolve import "./RouterTab.vue"`；`DeviceDeepSection.router.test.ts` 的 2 个用例在 Step 4 加入语言包键 `deep.tabs.router` 之前，第二个用例因标签文字不是 `Router` 而失败（`DeviceDeepSection` 的 `visible` 过滤已由第 2 期计划 6 Task 6 实现，本任务不改它）。

- [ ] **Step 4: 语言包**

`web/src/i18n/en.json`：在已有的 `deep.tabs` 对象里加一项 `"router": "Router"`；在顶层加：

```json
  "routerTab": {
    "wan": "WAN",
    "noWan": "No WAN interface reported.",
    "iface": "Interface",
    "status": "Status",
    "up": "Up",
    "down": "Down",
    "mwan3": "Multi-WAN (mwan3)",
    "online": "Online",
    "offline": "Offline",
    "probes": "Ping (target: latency / loss)",
    "notPinged": "Not pinged",
    "connections": "Connections",
    "dhcpLeases": "DHCP leases",
    "wifiClients": "Wi-Fi clients",
    "wifi": "Wireless networks",
    "radio": "Radio",
    "ssid": "SSID",
    "clients": "Clients",
    "noWifi": "No wireless network reported.",
    "latencyHistory": "WAN latency (ms)",
    "lossHistory": "WAN packet loss",
    "connectionsHistory": "Connections",
    "wifiHistory": "Wi-Fi clients"
  }
```

`web/src/i18n/zh-CN.json`：在 `deep.tabs` 里加 `"router": "路由器"`；顶层加：

```json
  "routerTab": {
    "wan": "WAN",
    "noWan": "没有上报 WAN 接口。",
    "iface": "接口",
    "status": "状态",
    "up": "已连接",
    "down": "已断开",
    "mwan3": "多线（mwan3）",
    "online": "在线",
    "offline": "离线",
    "probes": "探测（目标：延迟 / 丢包）",
    "notPinged": "未探测",
    "connections": "连接数",
    "dhcpLeases": "DHCP 租约",
    "wifiClients": "Wi-Fi 客户端",
    "wifi": "无线网络",
    "radio": "射频",
    "ssid": "SSID",
    "clients": "客户端",
    "noWifi": "没有上报无线网络。",
    "latencyHistory": "WAN 延迟（毫秒）",
    "lossHistory": "WAN 丢包率",
    "connectionsHistory": "连接数",
    "wifiHistory": "Wi-Fi 客户端数"
  }
```

先确认顶层键不冲突：`grep -n '^  "routerTab"' web/src/i18n/en.json web/src/i18n/zh-CN.json`（加入前应无输出）。

- [ ] **Step 5: 写组件、登记表与标签栏过滤**

Create `web/src/components/deep/RouterTab.vue`:

```vue
<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import GlassCard from '@/components/GlassCard.vue'
import RangeSelect from '@/components/RangeSelect.vue'
import StatusPill from '@/components/StatusPill.vue'
import type { Device, LatestValue } from '@/models/capabilities'
import { formatUnit } from '@/models/chartOptions'
import { valueOf } from '@/models/metricHistory'
import type { RangeKey } from '@/models/metrics'
import { conntrackUsage, formatMs, wanRows, wifiRows, wifiTotal } from '@/models/router'
import MetricPanel from './MetricPanel.vue'

const props = defineProps<{ device: Device; latest: LatestValue[] }>()
const { t } = useI18n()

const range = ref<RangeKey>('24h')
const wans = computed(() => wanRows(props.latest))
const wifi = computed(() => wifiRows(props.latest))
const conn = computed(() => conntrackUsage(props.latest))
const leases = computed(() => valueOf(props.latest, 'dhcp.leases', ''))

function connText(): string {
  const c = conn.value
  if (!c) return '—'
  return c.max === null ? String(Math.round(c.count)) : `${Math.round(c.count)} / ${Math.round(c.max)}`
}
</script>

<template>
  <div class="stack">
    <RangeSelect v-model="range" />

    <GlassCard>
      <h3 class="p2-panel__title">{{ t('routerTab.wan') }}</h3>
      <p v-if="wans.length === 0" class="muted">{{ t('routerTab.noWan') }}</p>
      <table v-else class="p2-table">
        <thead>
          <tr>
            <th scope="col">{{ t('routerTab.iface') }}</th>
            <th scope="col">{{ t('routerTab.status') }}</th>
            <th scope="col">{{ t('routerTab.mwan3') }}</th>
            <th scope="col">{{ t('routerTab.probes') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="w in wans" :key="w.iface">
            <td>{{ w.iface }}</td>
            <td>
              <StatusPill :tone="w.up ? 'ok' : 'crit'">{{ w.up ? t('routerTab.up') : t('routerTab.down') }}</StatusPill>
            </td>
            <td>
              <StatusPill v-if="w.mwan3Online !== null" :tone="w.mwan3Online ? 'ok' : 'warn'">
                {{ w.mwan3Online ? t('routerTab.online') : t('routerTab.offline') }}
              </StatusPill>
              <span v-else class="muted">—</span>
            </td>
            <td>
              <span v-if="w.targets.length === 0" class="muted">{{ t('routerTab.notPinged') }}</span>
              <div v-for="tg in w.targets" :key="tg.target">
                {{ tg.target }}: {{ tg.latencyMs === null ? '—' : formatMs(tg.latencyMs) }} /
                {{ tg.lossPct === null ? '—' : formatUnit(tg.lossPct, 'percent') }}
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </GlassCard>

    <GlassCard>
      <div class="p2-grid">
        <div class="p2-tile">
          <span class="p2-tile__label">{{ t('routerTab.connections') }}</span>
          <span class="p2-tile__value">{{ connText() }}</span>
        </div>
        <div class="p2-tile">
          <span class="p2-tile__label">{{ t('routerTab.dhcpLeases') }}</span>
          <span class="p2-tile__value">{{ leases === undefined ? '—' : Math.round(leases) }}</span>
        </div>
        <div class="p2-tile">
          <span class="p2-tile__label">{{ t('routerTab.wifiClients') }}</span>
          <span class="p2-tile__value">{{ wifi.length === 0 ? '—' : wifiTotal(wifi) }}</span>
        </div>
      </div>
    </GlassCard>

    <GlassCard>
      <h3 class="p2-panel__title">{{ t('routerTab.wifi') }}</h3>
      <p v-if="wifi.length === 0" class="muted">{{ t('routerTab.noWifi') }}</p>
      <table v-else class="p2-table">
        <thead>
          <tr>
            <th scope="col">{{ t('routerTab.radio') }}</th>
            <th scope="col">{{ t('routerTab.ssid') }}</th>
            <th scope="col">{{ t('routerTab.clients') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="row in wifi" :key="`${row.radio}:${row.ssid}`">
            <td>{{ row.radio }}</td>
            <td>{{ row.ssid }}</td>
            <td>{{ Math.round(row.clients) }}</td>
          </tr>
        </tbody>
      </table>
    </GlassCard>

    <GlassCard>
      <MetricPanel :device-id="device.id" metric="wan.latency_ms" unit="none" :title="t('routerTab.latencyHistory')" :range="range" />
      <MetricPanel :device-id="device.id" metric="wan.loss_pct" unit="percent" :title="t('routerTab.lossHistory')" :range="range" />
      <MetricPanel v-if="conn" :device-id="device.id" metric="conntrack.count" unit="none" :title="t('routerTab.connectionsHistory')" :range="range" />
      <MetricPanel v-if="wifi.length > 0" :device-id="device.id" metric="wifi.clients" unit="none" :title="t('routerTab.wifiHistory')" :range="range" />
    </GlassCard>
  </div>
</template>
```

登记标签页：在 `web/src/components/deep/tabs.ts`（第 2 期计划 6 Task 6 建立，Task 13 追加过 `traffic`）里只做两处追加，`DeepTabEntry` 与已有条目都不动。

1）在现有组件导入之后加两行：

```ts
import { hasRouterMetrics } from '@/models/router'
import RouterTab from './RouterTab.vue'
```

2）在 `DEEP_TAB_COMPONENTS` 数组的最后一项之后（当前最后一项是 `{ key: 'traffic', component: TrafficTab }`；若后续计划已追加过别的项，就放在它们之后）追加：

```ts
  // Phase 3 plan 1: listed only when the device reports router metrics.
  { key: 'router', component: RouterTab, visible: hasRouterMetrics },
```

（`hasRouterMetrics(latest)` 只声明一个参数，可以直接赋给 `visible?: (latest, device) => boolean`。`DeviceDeepSection.vue` 不改：它已按 `entry.visible(props.latest, props.device)` 过滤，并在选中项被隐藏时回到第一个可见项。）

- [ ] **Step 6: 运行测试、类型检查、构建**

Run: `pnpm --dir web exec vitest run src/models src/components/deep src/i18n`
Expected: 全部通过（含第 2 期原有的 `DeviceDeepSection.test.ts`——它 mock 了 `./tabs`，不受新增项影响；以及语言包键一致性测试）。

Run: `pnpm --dir web run typecheck && pnpm --dir web run build`
Expected: 无错误。

- [ ] **Step 7: 在浏览器里确认**

用第 1 期的开发方式启动服务端与网页。没有 OpenWrt 设备时，用一台已登记的设备的令牌，借助 `go run ./internal/sim`（第 1 期的模拟采集端，若它支持自定义样本）或直接在数据库里为该设备追加 `wan.up`、`wan.latency_ms` 样本（`hub/store` 的 `AppendSamples`，在一个临时 `_test.go` 里调用后删除）。打开设备详情：标签栏末尾出现「路由器」，点开后 WAN 表、三个数字卡片、无线网络表和四张曲线都显示；普通服务器设备上没有「路由器」标签。做不到时在提交说明里写「未做浏览器验证」，留给 Task 16 的真机清单。

- [ ] **Step 8: 提交**

```bash
git add web/src/models/router.ts web/src/models/router.test.ts web/src/models/capabilities.ts web/src/components/deep web/src/i18n
git commit -m "feat(web): add the router tab to the device page"
```

---

### Task 13: OpenWrt 包 `omniviewplus-agent`

规格 3.1。包只做三件事：放置发布物里的二进制、把 UCI 配置转成 `OVP_*` 环境变量、注册 procd 服务。同一份 Makefile 由 24.10 SDK 产出 ipk、由 25.12 SDK 产出 apk（Task 1 的结论）。

**Files:**
- Create: `packaging/openwrt/omniviewplus-agent/Makefile`
- Create: `packaging/openwrt/omniviewplus-agent/files/omniviewplus.config`
- Create: `packaging/openwrt/omniviewplus-agent/files/omniviewplus.init`
- Test: `packaging/openwrt/omniviewplus-agent/test/init_test.sh`

**Interfaces:**
- Consumes：Task 10 的发布物命名 `ovp-agent_<ver>_linux_{amd64,arm64}.tar.gz`、`ovp-agent-lite_<ver>_linux_{armv7,mipsle,mips,riscv64,386}.tar.gz`（压缩包根目录直接是 `ovp-agent`）；Task 3/4/8 的环境变量 `OVP_STATUS_FILE`、`OVP_WAN_PING_TARGETS`；第 1 期的 `OVP_HUB`、`OVP_TOKEN`、`OVP_ENROLL_TOKEN`、`OVP_NAME`、`OVP_COLLECTORS`、`OVP_PROBE_ALLOW`、`OVP_CA_FILE`、`OVP_GITHUB_MIRROR`、`OVP_LOG_LEVEL`、`OVP_STATE_DIR`、`OVP_INSTALL_TYPE`；状态目录里的 `state.json`（R3）。
- Produces（Task 14、15 与计划 2 依赖）：
  - 包名 `omniviewplus-agent`；安装 `/usr/bin/ovp-agent`、`/etc/config/omniviewplus`（0600）、`/etc/init.d/omniviewplus`、空目录 `/etc/omniviewplus`；系统升级时保留 `/etc/omniviewplus/`（经 `lib/upgrade/keep.d/omniviewplus-agent`）
  - Makefile 中可被 `scripts/openwrthash` 改写的行：`PKG_VERSION:=`、`PKG_RELEASE:=`、`OVP_HASH_<arch>:=`（`<arch>` 为 `amd64 arm64 armv7 mipsle mips riscv64 386`）；映射块每项为相邻两行 `OVP_ARCH:=<arch>`、`OVP_ASSET:=<ovp-agent|ovp-agent-lite>`
  - UCI 节 `omniviewplus.main`（类型 `agent`），选项与规格 3.1 完全一致；计划 2 的 LuCI 页面读写它

- [ ] **Step 1: 写 init 脚本的离线测试**

Create `packaging/openwrt/omniviewplus-agent/test/init_test.sh`:

```sh
#!/bin/sh
# Offline tests of files/omniviewplus.init. procd and UCI helpers are stubbed,
# start_service and service_triggers run, and the recorded procd calls are
# compared with phase 3 spec 3.1. Needs only a POSIX shell.
# Usage: sh packaging/openwrt/omniviewplus-agent/test/init_test.sh
set -u
here=$(cd "$(dirname "$0")" && pwd)
init="$here/../files/omniviewplus.init"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fails=0
tc=""

# ---- stubs for /lib/functions.sh and /lib/functions/procd.sh ----
config_load() { :; }
config_get() { # config_get VAR SECTION OPTION [DEFAULT]; values come from UCI_<option>
	eval "_v=\${UCI_$3-}"
	[ -n "$_v" ] || _v=${4-}
	eval "$1=\$_v"
}
config_get_bool() {
	config_get "$1" "$2" "$3" "${4-}"
	eval "_b=\$$1"
	case "$_b" in
	1 | on | true | yes | enabled) _b=1 ;;
	*) _b=0 ;;
	esac
	eval "$1=\$_b"
}
procd_open_instance() { echo "open" >>"$tmp/log"; }
procd_close_instance() { echo "close" >>"$tmp/log"; }
procd_set_param() {
	_k=$1
	shift
	for _a in "$@"; do echo "set $_k $_a" >>"$tmp/log"; done
}
procd_append_param() { procd_set_param "$@"; }
procd_add_reload_trigger() { echo "trigger $*" >>"$tmp/log"; }
logger() { echo "logger $*" >>"$tmp/log"; }

fail() {
	echo "FAIL [$tc]: $1"
	fails=$((fails + 1))
}
has() { grep -qxF "$1" "$tmp/log" || fail "missing line: $1"; }
hasnt() { if grep -qF "$1" "$tmp/log"; then fail "unexpected: $1"; fi; }
reset() {
	unset UCI_enabled UCI_hub UCI_token UCI_enroll_token UCI_name UCI_collectors \
		UCI_probe_allow UCI_ca_file UCI_github_mirror UCI_wan_ping_targets UCI_log_level
	rm -rf "$tmp/state"
	: >"$tmp/log"
}

# shellcheck source=../files/omniviewplus.init
. "$init"

tc="constants"
[ "$USE_PROCD" = 1 ] || fail "USE_PROCD=$USE_PROCD"
[ "$START" = 95 ] || fail "START=$START"
[ "$STATE_DIR" = /etc/omniviewplus ] || fail "STATE_DIR=$STATE_DIR"
[ "$STATUS_FILE" = /var/run/ovp-agent/status.json ] || fail "STATUS_FILE=$STATUS_FILE"
STATE_DIR="$tmp/state" # the remaining cases must not touch the real /etc

tc="disabled"
reset
UCI_hub=https://mon.example.com UCI_token=ovp_dev_x
start_service
hasnt "open"

tc="no hub"
reset
UCI_enabled=1 UCI_token=ovp_dev_x
start_service
hasnt "open"
has "logger -t omniviewplus not starting: option hub is empty"

tc="no credentials"
reset
UCI_enabled=1 UCI_hub=https://mon.example.com
start_service
hasnt "open"
has "logger -t omniviewplus not starting: set option token or enroll_token"

tc="device token"
reset
UCI_enabled=1 UCI_hub=https://mon.example.com UCI_token=ovp_dev_x UCI_name="Living room router"
start_service
for line in "open" "set command /usr/bin/ovp-agent" "set command run" \
	"set env OVP_INSTALL_TYPE=package" "set env OVP_STATE_DIR=$tmp/state" \
	"set env OVP_STATUS_FILE=/var/run/ovp-agent/status.json" "set env OVP_HUB=https://mon.example.com" \
	"set env OVP_TOKEN=ovp_dev_x" "set env OVP_NAME=Living room router" \
	"set env OVP_COLLECTORS=all" "set env OVP_PROBE_ALLOW=local" "set env OVP_LOG_LEVEL=info" \
	"set file /etc/config/omniviewplus" "set respawn 3600" "set respawn 5" "set respawn 0" \
	"set stdout 1" "set stderr 1" "close"; do
	has "$line"
done
hasnt "OVP_ENROLL_TOKEN"
hasnt "OVP_CA_FILE"
hasnt "OVP_GITHUB_MIRROR"
hasnt "OVP_WAN_PING_TARGETS"

tc="enrollment token only"
reset
UCI_enabled=on UCI_hub=https://mon.example.com UCI_enroll_token=ovp_enr_y
start_service
has "open"
has "set env OVP_ENROLL_TOKEN=ovp_enr_y"
hasnt "OVP_TOKEN="

tc="saved device token only"
reset
mkdir -p "$tmp/state"
echo '{"device_id":12}' >"$tmp/state/state.json"
UCI_enabled=1 UCI_hub=https://mon.example.com
start_service
has "open"

tc="every option"
reset
UCI_enabled=1 UCI_hub=https://mon.example.com UCI_token=ovp_dev_x UCI_collectors=all,-diskio \
	UCI_probe_allow=none UCI_ca_file=/etc/ssl/private-ca.pem UCI_github_mirror=https://mirror.example.com/ \
	UCI_wan_ping_targets=223.5.5.5,1.1.1.1 UCI_log_level=debug
start_service
for line in "set env OVP_COLLECTORS=all,-diskio" "set env OVP_PROBE_ALLOW=none" \
	"set env OVP_CA_FILE=/etc/ssl/private-ca.pem" "set env OVP_GITHUB_MIRROR=https://mirror.example.com/" \
	"set env OVP_WAN_PING_TARGETS=223.5.5.5,1.1.1.1" "set env OVP_LOG_LEVEL=debug"; do
	has "$line"
done

tc="triggers"
reset
service_triggers
has "trigger omniviewplus"

if [ "$fails" -eq 0 ]; then
	echo "PASS: omniviewplus.init"
else
	echo "$fails failure(s)"
	exit 1
fi
```

Run: `sh packaging/openwrt/omniviewplus-agent/test/init_test.sh`
Expected: 失败，`.: …/files/omniviewplus.init: not found`（或同义的「找不到文件」）。

- [ ] **Step 2: 写 init 脚本与 UCI 配置**

Create `packaging/openwrt/omniviewplus-agent/files/omniviewplus.init`:

```sh
#!/bin/sh /etc/rc.common
# OmniViewPlus agent. Every setting lives in /etc/config/omniviewplus and is
# handed to ovp-agent as an OVP_* environment variable.

# shellcheck disable=SC2034 # read by /etc/rc.common
USE_PROCD=1
# shellcheck disable=SC2034
START=95

PROG=/usr/bin/ovp-agent
STATE_DIR=/etc/omniviewplus
STATUS_FILE=/var/run/ovp-agent/status.json

# add_env VAR VALUE passes VALUE only when it is set, so the agent keeps its
# own default otherwise.
add_env() {
	[ -n "$2" ] || return 0
	procd_append_param env "$1=$2"
}

start_service() {
	local enabled hub token enroll_token name collectors probe_allow
	local ca_file github_mirror wan_ping_targets log_level

	config_load omniviewplus
	config_get_bool enabled main enabled 0
	config_get hub main hub ''
	config_get token main token ''
	config_get enroll_token main enroll_token ''
	config_get name main name ''
	config_get collectors main collectors 'all'
	config_get probe_allow main probe_allow 'local'
	config_get ca_file main ca_file ''
	config_get github_mirror main github_mirror ''
	config_get wan_ping_targets main wan_ping_targets ''
	config_get log_level main log_level 'info'

	[ "$enabled" = 1 ] || return 0
	if [ -z "$hub" ]; then
		logger -t omniviewplus "not starting: option hub is empty"
		return 0
	fi
	# Without any credential the agent would exit at once and procd would
	# restart it every few seconds.
	if [ -z "$token" ] && [ -z "$enroll_token" ] && [ ! -s "$STATE_DIR/state.json" ]; then
		logger -t omniviewplus "not starting: set option token or enroll_token"
		return 0
	fi

	procd_open_instance
	procd_set_param command "$PROG" run
	procd_set_param env \
		OVP_INSTALL_TYPE=package \
		OVP_STATE_DIR="$STATE_DIR" \
		OVP_STATUS_FILE="$STATUS_FILE" \
		OVP_HUB="$hub"
	add_env OVP_TOKEN "$token"
	add_env OVP_ENROLL_TOKEN "$enroll_token"
	add_env OVP_NAME "$name"
	add_env OVP_COLLECTORS "$collectors"
	add_env OVP_PROBE_ALLOW "$probe_allow"
	add_env OVP_CA_FILE "$ca_file"
	add_env OVP_GITHUB_MIRROR "$github_mirror"
	add_env OVP_WAN_PING_TARGETS "$wan_ping_targets"
	add_env OVP_LOG_LEVEL "$log_level"
	procd_set_param file /etc/config/omniviewplus
	procd_set_param respawn 3600 5 0
	procd_set_param stdout 1
	procd_set_param stderr 1
	procd_close_instance
}

service_triggers() {
	procd_add_reload_trigger omniviewplus
}
```

Create `packaging/openwrt/omniviewplus-agent/files/omniviewplus.config`（与规格 3.1 逐字一致，缩进为制表符）：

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

Run: `sh -n packaging/openwrt/omniviewplus-agent/files/omniviewplus.init && sh packaging/openwrt/omniviewplus-agent/test/init_test.sh`
Expected: 末行 `PASS: omniviewplus.init`。

Run（有 shellcheck 时）: `shellcheck -s sh packaging/openwrt/omniviewplus-agent/files/omniviewplus.init packaging/openwrt/omniviewplus-agent/test/init_test.sh`
Expected: 无输出。`local` 在 BusyBox ash 中可用，shellcheck 在 `-s sh` 下对它报 SC3043 时，在 init 脚本第二行加 `# shellcheck shell=dash` 后重跑。

- [ ] **Step 3: 写 Makefile**

Create `packaging/openwrt/omniviewplus-agent/Makefile`（配方行必须以制表符开头）：

```make
# OmniViewPlus agent for OpenWrt. This package only repackages the prebuilt
# release binary: nothing is compiled in the SDK. The SDK of OpenWrt 24.10
# turns this Makefile into an .ipk, the SDK of 25.12 into an .apk.
#
# PKG_VERSION, PKG_RELEASE and the OVP_HASH_* lines are rewritten for every
# release by packaging/openwrt/update-hashes.sh. The all-zero hashes below
# make a build fail until that has been done.

include $(TOPDIR)/rules.mk

PKG_NAME:=omniviewplus-agent
PKG_VERSION:=0.0.0
PKG_RELEASE:=1

PKG_LICENSE:=Apache-2.0
PKG_LICENSE_FILES:=LICENSE
PKG_MAINTAINER:=tsix2019 <tsix2019@gmail.com>

# ovp-hashes-begin (rewritten by scripts/openwrthash; do not edit by hand)
OVP_HASH_amd64:=0000000000000000000000000000000000000000000000000000000000000000
OVP_HASH_arm64:=0000000000000000000000000000000000000000000000000000000000000000
OVP_HASH_armv7:=0000000000000000000000000000000000000000000000000000000000000000
OVP_HASH_mipsle:=0000000000000000000000000000000000000000000000000000000000000000
OVP_HASH_mips:=0000000000000000000000000000000000000000000000000000000000000000
OVP_HASH_riscv64:=0000000000000000000000000000000000000000000000000000000000000000
OVP_HASH_386:=0000000000000000000000000000000000000000000000000000000000000000
# ovp-hashes-end

# OpenWrt ARCH -> release archive (phase 3 spec 3.1). x86_64 and aarch64 get
# the full agent, every other architecture the ovp_lite build.
ifeq ($(ARCH),x86_64)
  OVP_ARCH:=amd64
  OVP_ASSET:=ovp-agent
endif
ifeq ($(ARCH),aarch64)
  OVP_ARCH:=arm64
  OVP_ASSET:=ovp-agent
endif
ifeq ($(ARCH),arm)
  ifeq ($(CONFIG_arm_v7),y)
    OVP_ARCH:=armv7
    OVP_ASSET:=ovp-agent-lite
  endif
endif
ifeq ($(ARCH),mipsel)
  OVP_ARCH:=mipsle
  OVP_ASSET:=ovp-agent-lite
endif
ifeq ($(ARCH),mips)
  OVP_ARCH:=mips
  OVP_ASSET:=ovp-agent-lite
endif
ifeq ($(ARCH),riscv64)
  OVP_ARCH:=riscv64
  OVP_ASSET:=ovp-agent-lite
endif
ifeq ($(ARCH),i386)
  OVP_ARCH:=386
  OVP_ASSET:=ovp-agent-lite
endif

PKG_SOURCE:=$(OVP_ASSET)_$(PKG_VERSION)_linux_$(OVP_ARCH).tar.gz
PKG_SOURCE_URL:=https://github.com/tsix2019/omniviewplus/releases/download/v$(PKG_VERSION)/
PKG_HASH:=$(OVP_HASH_$(OVP_ARCH))

# The release binary is already stripped (-s -w); sstrip would damage it.
STRIP:=:
RSTRIP:=:

include $(INCLUDE_DIR)/package.mk

define Package/omniviewplus-agent
  SECTION:=admin
  CATEGORY:=Administration
  TITLE:=OmniViewPlus monitoring agent
  URL:=https://tsix2019.github.io/omniviewplus/
  DEPENDS:=@(x86_64||aarch64||arm_v7||mipsel||mips||riscv64||i386) +ca-bundle
endef

define Package/omniviewplus-agent/description
 Reports system and router metrics of this device to an OmniViewPlus hub:
 WAN state and latency, multi-WAN state, connection tracking, Wi-Fi client
 and DHCP lease counts. Configure it in /etc/config/omniviewplus.
endef

# /etc/omniviewplus/ holds the device token and machine ID written at the
# first enrollment. It is not a file of the package, so the build system
# lists it in /lib/upgrade/keep.d/omniviewplus-agent and sysupgrade keeps it.
define Package/omniviewplus-agent/conffiles
/etc/config/omniviewplus
/etc/omniviewplus/
endef

# The archive has no top-level directory.
define Build/Prepare
	mkdir -p $(PKG_BUILD_DIR)
	tar -xzf $(DL_DIR)/$(PKG_SOURCE) -C $(PKG_BUILD_DIR)
endef

define Build/Compile
endef

define Package/omniviewplus-agent/install
	$(INSTALL_DIR) $(1)/usr/bin
	$(INSTALL_BIN) $(PKG_BUILD_DIR)/ovp-agent $(1)/usr/bin/ovp-agent
	$(INSTALL_DIR) $(1)/etc/config
	$(INSTALL_CONF) ./files/omniviewplus.config $(1)/etc/config/omniviewplus
	$(INSTALL_DIR) $(1)/etc/init.d
	$(INSTALL_BIN) ./files/omniviewplus.init $(1)/etc/init.d/omniviewplus
	$(INSTALL_DIR) $(1)/etc/omniviewplus
endef

$(eval $(call BuildPackage,omniviewplus-agent))
```

若 Task 1 Step 2 发现 24.10 的 ipk 路径没有 keep.d 逻辑：在 `install` 末尾再加两行，并新建 `files/omniviewplus.keep`（内容一行 `/etc/omniviewplus/`）：

```make
	$(INSTALL_DIR) $(1)/lib/upgrade/keep.d
	$(INSTALL_DATA) ./files/omniviewplus.keep $(1)/lib/upgrade/keep.d/omniviewplus-agent
```

Run: `grep -nP '^ {2,}\$\(INSTALL|^ {2,}(mkdir|tar) ' packaging/openwrt/omniviewplus-agent/Makefile`
Expected: 无输出（配方行都以制表符开头）。

Makefile 的实际构建在 Task 15 用 SDK 验证；映射块与哈希行的结构在 Task 14 的测试里与 `scripts/openwrthash` 的表核对。

- [ ] **Step 4: 提交**

```bash
git add packaging/openwrt/omniviewplus-agent
git commit -m "feat(openwrt): add the omniviewplus-agent package with a procd service"
```

---

### Task 14: 从发布物的 `SHA256SUMS` 改写包的版本与哈希

**Files:**
- Create: `scripts/openwrthash/main.go`
- Test: `scripts/openwrthash/main_test.go`
- Create: `packaging/openwrt/update-hashes.sh`

**Interfaces:**
- Consumes：Task 13 的 Makefile 结构（`PKG_VERSION:=`、`PKG_RELEASE:=`、`OVP_HASH_<arch>:=`、相邻的 `OVP_ARCH:=` / `OVP_ASSET:=`）；Task 10 的发布物命名；第 1 期 `go run ./internal/ghrelease/cmd/relsign verify -in FILE -sig FILE`（R14，用内置公钥验签，失败时非零退出）；GoReleaser 的 `SHA256SUMS` 行格式 `<64 位十六进制>  <文件名>`。
- Produces：
  - 命令 `go run ./scripts/openwrthash -makefile PATH -sums FILE -version X.Y.Z`：成功退出 0；参数缺失退出 2；版本不是 `X.Y.Z`、`SHA256SUMS` 缺少某个发布物、Makefile 缺少某行时退出 1 且不改文件。版本变化时 `PKG_RELEASE` 重置为 1，版本不变时保留。
  - 脚本 `packaging/openwrt/update-hashes.sh VERSION [--sums FILE --sig FILE]`：不给文件时从 `https://github.com/tsix2019/omniviewplus/releases/download/v<VERSION>/` 下载 `SHA256SUMS` 与 `SHA256SUMS.sig`，先验签再改写。计划 2 的发布工作流调用它。

- [ ] **Step 1: 写失败的测试**

Create `scripts/openwrthash/main_test.go`:

```go
package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const sampleMakefile = `include $(TOPDIR)/rules.mk

PKG_NAME:=omniviewplus-agent
PKG_VERSION:=0.4.0
PKG_RELEASE:=3

# ovp-hashes-begin (rewritten by scripts/openwrthash; do not edit by hand)
OVP_HASH_amd64:=0000000000000000000000000000000000000000000000000000000000000000
OVP_HASH_arm64:=0000000000000000000000000000000000000000000000000000000000000000
OVP_HASH_armv7:=0000000000000000000000000000000000000000000000000000000000000000
OVP_HASH_mipsle:=0000000000000000000000000000000000000000000000000000000000000000
OVP_HASH_mips:=0000000000000000000000000000000000000000000000000000000000000000
OVP_HASH_riscv64:=0000000000000000000000000000000000000000000000000000000000000000
OVP_HASH_386:=0000000000000000000000000000000000000000000000000000000000000000
# ovp-hashes-end
`

// releaseSums returns a hash per expected archive plus unrelated files.
func releaseSums(version string) map[string]string {
	out := map[string]string{
		"ovp-hub_" + version + "_linux_amd64.tar.gz":  strings.Repeat("e", 64),
		"ovp-agent_" + version + "_windows_amd64.zip": strings.Repeat("f", 64),
	}
	for i, a := range assets {
		out[fmt.Sprintf("%s_%s_linux_%s.tar.gz", a.Asset, version, a.Arch)] = fmt.Sprintf("%064x", i+1)
	}
	return out
}

func TestRewriteNewVersion(t *testing.T) {
	sums := releaseSums("0.5.0")
	out, err := rewrite([]byte(sampleMakefile), "0.5.0", sums)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{"PKG_VERSION:=0.5.0\n", "PKG_RELEASE:=1\n", "PKG_NAME:=omniviewplus-agent\n"} {
		if !strings.Contains(s, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	for _, a := range assets {
		want := fmt.Sprintf("OVP_HASH_%s:=%s\n", a.Arch, sums[fmt.Sprintf("%s_0.5.0_linux_%s.tar.gz", a.Asset, a.Arch)])
		if !strings.Contains(s, want) {
			t.Errorf("output lacks %q", want)
		}
	}
}

func TestRewriteSameVersionKeepsRelease(t *testing.T) {
	out, err := rewrite([]byte(sampleMakefile), "0.4.0", releaseSums("0.4.0"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(out, []byte("PKG_RELEASE:=3\n")) {
		t.Error("PKG_RELEASE must be kept when the version does not change")
	}
}

func TestRewriteErrors(t *testing.T) {
	if _, err := rewrite([]byte(sampleMakefile), "0.5.0-rc.1", releaseSums("0.5.0-rc.1")); err == nil {
		t.Error("a pre-release version must be rejected")
	}
	missing := releaseSums("0.5.0")
	delete(missing, "ovp-agent-lite_0.5.0_linux_mips.tar.gz")
	if _, err := rewrite([]byte(sampleMakefile), "0.5.0", missing); err == nil || !strings.Contains(err.Error(), "linux_mips.tar.gz") {
		t.Errorf("err = %v, want the missing archive named", err)
	}
	noLine := strings.Replace(sampleMakefile, "OVP_HASH_riscv64:=", "# OVP_HASH_riscv64:=", 1)
	if _, err := rewrite([]byte(noLine), "0.5.0", releaseSums("0.5.0")); err == nil {
		t.Error("a missing hash line must be rejected")
	}
	twoVersions := sampleMakefile + "PKG_VERSION:=9.9.9\n"
	if _, err := rewrite([]byte(twoVersions), "0.5.0", releaseSums("0.5.0")); err == nil {
		t.Error("two PKG_VERSION lines must be rejected")
	}
}

func TestParseSums(t *testing.T) {
	h1, h2 := strings.Repeat("a", 64), strings.Repeat("B", 64)
	got, err := parseSums([]byte(h1 + "  ovp-agent_0.5.0_linux_amd64.tar.gz\n\n" + h2 + " *ovp-agent-lite_0.5.0_linux_mips.tar.gz\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got["ovp-agent_0.5.0_linux_amd64.tar.gz"] != h1 || got["ovp-agent-lite_0.5.0_linux_mips.tar.gz"] != strings.ToLower(h2) {
		t.Errorf("parseSums = %v", got)
	}
	if _, err := parseSums([]byte("not-a-hash  file\n")); err == nil {
		t.Error("a malformed line must be rejected")
	}
}

// The real package Makefile must agree with the table above.
func TestPackageMakefileMatchesAssets(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "packaging", "openwrt", "omniviewplus-agent", "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	pairs := regexp.MustCompile(`OVP_ARCH:=(\S+)\s+OVP_ASSET:=(\S+)`).FindAllSubmatch(b, -1)
	got := map[string]string{}
	for _, p := range pairs {
		got[string(p[1])] = string(p[2])
	}
	want := map[string]string{}
	for _, a := range assets {
		want[a.Arch] = a.Asset
		if !regexp.MustCompile(`(?m)^OVP_HASH_` + regexp.QuoteMeta(a.Arch) + `:=[0-9a-f]{64}$`).Match(b) {
			t.Errorf("Makefile has no OVP_HASH_%s line", a.Arch)
		}
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("Makefile mapping = %v, want %v", got, want)
	}
	if !bytes.Contains(b, []byte("PKG_SOURCE:=$(OVP_ASSET)_$(PKG_VERSION)_linux_$(OVP_ARCH).tar.gz")) {
		t.Error("PKG_SOURCE does not follow the release archive names")
	}
}

func TestRun(t *testing.T) {
	dir := t.TempDir()
	mk := filepath.Join(dir, "Makefile")
	sumsFile := filepath.Join(dir, "SHA256SUMS")
	os.WriteFile(mk, []byte(sampleMakefile), 0o644)
	var lines []string
	for name, h := range releaseSums("0.5.0") {
		lines = append(lines, h+"  "+name)
	}
	os.WriteFile(sumsFile, []byte(strings.Join(lines, "\n")+"\n"), 0o644)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"-makefile", mk, "-sums", sumsFile, "-version", "v0.5.0"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	b, _ := os.ReadFile(mk)
	if !bytes.Contains(b, []byte("PKG_VERSION:=0.5.0\n")) {
		t.Errorf("Makefile not rewritten:\n%s", b)
	}
	if code := run([]string{"-makefile", mk}, &stdout, &stderr); code != 2 {
		t.Errorf("missing flags: exit %d, want 2", code)
	}
	before, _ := os.ReadFile(mk)
	if code := run([]string{"-makefile", mk, "-sums", sumsFile, "-version", "0.6.0"}, &stdout, &stderr); code != 1 {
		t.Errorf("unknown release: exit %d, want 1", code)
	}
	if after, _ := os.ReadFile(mk); !bytes.Equal(before, after) {
		t.Error("a failed run must leave the Makefile unchanged")
	}
}
```

Run: `go test ./scripts/openwrthash/`
Expected: 编译失败，`undefined: rewrite`、`undefined: assets`。

- [ ] **Step 2: 实现**

Create `scripts/openwrthash/main.go`:

```go
// Command openwrthash rewrites PKG_VERSION, PKG_RELEASE and the
// per-architecture source hashes of the omniviewplus-agent OpenWrt package
// from a release's SHA256SUMS. packaging/openwrt/update-hashes.sh verifies
// the signature of SHA256SUMS before it calls this command.
//
//	openwrthash -makefile packaging/openwrt/omniviewplus-agent/Makefile -sums SHA256SUMS -version 0.5.0
package main

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

// assets is the architecture mapping of phase 3 spec 3.1: the release arch
// and the archive flavor the OpenWrt package uses for it.
var assets = []struct{ Arch, Asset string }{
	{"amd64", "ovp-agent"},
	{"arm64", "ovp-agent"},
	{"armv7", "ovp-agent-lite"},
	{"mipsle", "ovp-agent-lite"},
	{"mips", "ovp-agent-lite"},
	{"riscv64", "ovp-agent-lite"},
	{"386", "ovp-agent-lite"},
}

var (
	// apk-tools 3 only accepts plain X.Y.Z versions (shown as X.Y.Z-rN).
	versionRE    = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
	sumLineRE    = regexp.MustCompile(`^([0-9a-fA-F]{64})\s+\*?(\S+)$`)
	pkgVersionRE = regexp.MustCompile(`(?m)^PKG_VERSION:=(.*)$`)
	pkgReleaseRE = regexp.MustCompile(`(?m)^PKG_RELEASE:=.*$`)
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("openwrthash", flag.ContinueOnError)
	fs.SetOutput(stderr)
	makefile := fs.String("makefile", "packaging/openwrt/omniviewplus-agent/Makefile", "package Makefile to rewrite")
	sumsPath := fs.String("sums", "", "SHA256SUMS of the release, already verified")
	version := fs.String("version", "", "release version, e.g. 0.5.0")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *sumsPath == "" || *version == "" {
		fmt.Fprintln(stderr, "openwrthash: -sums and -version are required")
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintln(stderr, "openwrthash:", err)
		return 1
	}
	data, err := os.ReadFile(*sumsPath)
	if err != nil {
		return fail(err)
	}
	sums, err := parseSums(data)
	if err != nil {
		return fail(err)
	}
	mk, err := os.ReadFile(*makefile)
	if err != nil {
		return fail(err)
	}
	v := strings.TrimPrefix(*version, "v")
	out, err := rewrite(mk, v, sums)
	if err != nil {
		return fail(err)
	}
	if err := os.WriteFile(*makefile, out, 0o644); err != nil {
		return fail(err)
	}
	fmt.Fprintf(stdout, "openwrthash: %s now packages release %s\n", *makefile, v)
	return 0
}

// parseSums reads "<sha256>  <file>" lines (a "*" before the name is allowed).
func parseSums(b []byte) (map[string]string, error) {
	out := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		m := sumLineRE.FindStringSubmatch(line)
		if m == nil {
			return nil, fmt.Errorf("SHA256SUMS line %d is malformed: %q", n, line)
		}
		out[m[2]] = strings.ToLower(m[1])
	}
	return out, sc.Err()
}

// rewrite returns the Makefile for version with the hashes from sums. It
// fails without partial output when anything expected is missing.
func rewrite(mk []byte, version string, sums map[string]string) ([]byte, error) {
	if !versionRE.MatchString(version) {
		return nil, fmt.Errorf("version %q: OpenWrt packages are only built for final X.Y.Z releases", version)
	}
	versions := pkgVersionRE.FindAllSubmatch(mk, -1)
	if len(versions) != 1 {
		return nil, errors.New("the Makefile must contain exactly one PKG_VERSION:= line")
	}
	if n := len(pkgReleaseRE.FindAll(mk, -1)); n != 1 {
		return nil, errors.New("the Makefile must contain exactly one PKG_RELEASE:= line")
	}
	out := pkgVersionRE.ReplaceAllLiteral(mk, []byte("PKG_VERSION:="+version))
	if strings.TrimSpace(string(versions[0][1])) != version {
		out = pkgReleaseRE.ReplaceAllLiteral(out, []byte("PKG_RELEASE:=1"))
	}
	for _, a := range assets {
		name := fmt.Sprintf("%s_%s_linux_%s.tar.gz", a.Asset, version, a.Arch)
		h, ok := sums[name]
		if !ok || h == "" {
			return nil, fmt.Errorf("SHA256SUMS has no %s", name)
		}
		re := regexp.MustCompile(`(?m)^OVP_HASH_` + regexp.QuoteMeta(a.Arch) + `:=.*$`)
		if n := len(re.FindAll(out, -1)); n != 1 {
			return nil, fmt.Errorf("the Makefile has %d OVP_HASH_%s lines, want 1", n, a.Arch)
		}
		out = re.ReplaceAllLiteral(out, []byte("OVP_HASH_"+a.Arch+":="+h))
	}
	return out, nil
}
```

Run: `go test ./scripts/openwrthash/`
Expected: `ok  github.com/tsix2019/omniviewplus/scripts/openwrthash`。

- [ ] **Step 3: 写包装脚本**

Create `packaging/openwrt/update-hashes.sh`:

```sh
#!/bin/sh
# Rewrites PKG_VERSION, PKG_RELEASE and the per-architecture PKG_HASH values
# of the omniviewplus-agent OpenWrt package for a GitHub release. The
# release's SHA256SUMS is verified with the project's release key first.
#
# Usage: packaging/openwrt/update-hashes.sh VERSION [--sums FILE --sig FILE]
#   Without --sums/--sig both files are downloaded from the release.
set -eu
cd "$(dirname "$0")/../.."

usage() {
	echo "usage: $0 VERSION [--sums FILE --sig FILE]" >&2
	exit 2
}
[ $# -ge 1 ] || usage
version=${1#v}
shift
sums=""
sig=""
while [ $# -gt 0 ]; do
	case "$1" in
	--sums)
		[ $# -ge 2 ] || usage
		sums=$2
		shift 2
		;;
	--sig)
		[ $# -ge 2 ] || usage
		sig=$2
		shift 2
		;;
	*) usage ;;
	esac
done

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
if [ -z "$sums" ] && [ -z "$sig" ]; then
	base="https://github.com/tsix2019/omniviewplus/releases/download/v$version"
	curl -fsSL -o "$tmp/SHA256SUMS" "$base/SHA256SUMS"
	curl -fsSL -o "$tmp/SHA256SUMS.sig" "$base/SHA256SUMS.sig"
	sums=$tmp/SHA256SUMS
	sig=$tmp/SHA256SUMS.sig
fi
[ -n "$sums" ] && [ -n "$sig" ] || usage

go run ./internal/ghrelease/cmd/relsign verify -in "$sums" -sig "$sig"
go run ./scripts/openwrthash -makefile packaging/openwrt/omniviewplus-agent/Makefile -sums "$sums" -version "$version"
```

Run:

```bash
sh -n packaging/openwrt/update-hashes.sh && echo syntax-ok
sh packaging/openwrt/update-hashes.sh; echo "exit=$?"
sh packaging/openwrt/update-hashes.sh 0.5.0 --sums /tmp/x; echo "exit=$?"
```

Expected: `syntax-ok`；后两条各打印 `usage: …` 并输出 `exit=2`。完整流程（下载、验签、改写）要等第一个带 lite 发布物的正式发布存在后才能跑：届时执行 `sh packaging/openwrt/update-hashes.sh <版本>`，Expected 末行 `openwrthash: packaging/openwrt/omniviewplus-agent/Makefile now packages release <版本>`，`git diff` 只改了 `PKG_VERSION`、`PKG_RELEASE` 与七行 `OVP_HASH_*`。

- [ ] **Step 4: 提交**

```bash
git add scripts/openwrthash packaging/openwrt/update-hashes.sh
git commit -m "build(openwrt): regenerate package hashes from a release's SHA256SUMS"
```

---

### Task 15: 用 OpenWrt SDK 构建并在官方 rootfs 镜像里安装（24.10 ipk、25.12 apk）

需要 Docker（R20）。用本地交叉编译的二进制冒充一个版本号为 `9.9.9` 的发布物，借助命令行变量覆盖 `PKG_VERSION` 与 `PKG_HASH`（GNU make 的命令行变量优先于 Makefile 中的赋值），不改动入库的 Makefile。rootfs 容器里没有运行 procd 与 ubusd，所以这里只验证包的构建、安装、文件与卸载；服务真正启动并写出状态文件的验证在计划 2 的 CI 与 Task 16 的真机清单里。

**Files:** 无（只运行命令；结果记入 Task 16 的验证记录）。

**Interfaces:**
- Consumes：Task 13 的包目录；`openwrt/sdk:x86_64-v24.10.8`、`openwrt/sdk:x86_64-v25.12.6`、`openwrt/rootfs:x86_64-v24.10.8`、`openwrt/rootfs:x86_64-v25.12.6`（R20 确认或替换后的标签）。
- Produces：两个包文件的路径与清单，记入 `docs/verification/p3-openwrt-agent.md` 的「SDK 构建」一节。

- [ ] **Step 1: 准备假发布物**

```bash
set -eu
VERSION=9.9.9
WORK=$(mktemp -d)
mkdir -p "$WORK/dl" "$WORK/stage" "$WORK/bin24" "$WORK/bin25"
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$WORK/stage/ovp-agent" ./agent/cmd/ovp-agent
tar -czf "$WORK/dl/ovp-agent_${VERSION}_linux_amd64.tar.gz" -C "$WORK/stage" ovp-agent
HASH=$(sha256sum "$WORK/dl/ovp-agent_${VERSION}_linux_amd64.tar.gz" | cut -d' ' -f1)
chmod -R a+rwX "$WORK"
echo "$WORK $HASH"
```

Expected: 打印临时目录与 64 位哈希。后续步骤在同一个 shell 里执行。

- [ ] **Step 2: 用两个 SDK 构建**

```bash
for pair in 24.10.8:bin24 25.12.6:bin25; do
  tag=${pair%%:*}; out=${pair##*:}
  docker run --rm \
    -v "$PWD/packaging/openwrt/omniviewplus-agent:/builder/package/omniviewplus-agent:ro" \
    -v "$WORK/dl:/builder/dl" \
    -v "$WORK/$out:/builder/bin" \
    "openwrt/sdk:x86_64-v$tag" \
    sh -c "[ -d ./scripts ] || ./setup.sh; \
      ./scripts/feeds update base >/dev/null && ./scripts/feeds install ca-bundle >/dev/null && \
      make defconfig >/dev/null && \
      make package/omniviewplus-agent/compile V=s PKG_VERSION=$VERSION PKG_HASH=$HASH" \
    > "$WORK/build-$tag.log" 2>&1 || { tail -n 40 "$WORK/build-$tag.log"; exit 1; }
done
find "$WORK/bin24" "$WORK/bin25" -name 'omniviewplus-agent*'
```

Expected：
- `bin24` 下一个 `omniviewplus-agent_9.9.9-r1_x86_64.ipk`；
- `bin25` 下一个 `omniviewplus-agent-9.9.9-r1.apk`；
- 构建日志里没有 `Hash mismatch`、没有 `sstrip`。

失败时先看日志末尾：`Hash mismatch` 说明命令行变量没有覆盖到 `PKG_HASH`（确认 `make` 命令行里两个变量都在）；`has a dependency on 'ca-bundle', which does not exist` 说明 base feed 没装好（在容器里重跑 `./scripts/feeds update base`）；配方行报 `missing separator` 说明 Makefile 某行用了空格而不是制表符。

- [ ] **Step 3: 在 24.10 rootfs 里安装、检查、卸载**

```bash
docker run --rm -v "$WORK/bin24:/pkgs:ro" openwrt/rootfs:x86_64-v24.10.8 sh -c '
  mkdir -p /var/lock
  opkg update >/dev/null 2>&1
  opkg install "$(find /pkgs -name "omniviewplus-agent_*.ipk")" 2>&1 | tail -n 3
  /usr/bin/ovp-agent version | head -n 1
  uci get omniviewplus.main.enabled
  uci get omniviewplus.main.wan_ping_targets
  ls -l /etc/config/omniviewplus | cut -c1-10
  cat /lib/upgrade/keep.d/omniviewplus-agent
  [ -d /etc/omniviewplus ] && echo "state dir present"
  opkg remove omniviewplus-agent >/dev/null 2>&1
  [ ! -e /usr/bin/ovp-agent ] && echo "binary removed"'
```

Expected（`opkg install` 之后的输出可能含 `Failed to connect to ubus` 之类的提示：容器里没有 ubusd，`/etc/init.d/omniviewplus start` 在 `enabled=0` 时本来也什么都不启动，可以忽略）：

```
ovp-agent 9.9.9…（第一行以 ovp-agent 开头；版本号是本地构建注入的值）
0
223.5.5.5,1.1.1.1
-rw-------
/etc/omniviewplus/
state dir present
binary removed
```

- [ ] **Step 4: 在 25.12 rootfs 里安装、检查、卸载**

```bash
docker run --rm -v "$WORK/bin25:/pkgs:ro" openwrt/rootfs:x86_64-v25.12.6 sh -c '
  apk update >/dev/null 2>&1
  apk add --allow-untrusted "$(find /pkgs -name "omniviewplus-agent-*.apk")" 2>&1 | tail -n 3
  /usr/bin/ovp-agent version | head -n 1
  uci get omniviewplus.main.enabled
  ls -l /etc/config/omniviewplus | cut -c1-10
  cat /lib/upgrade/keep.d/omniviewplus-agent
  cat /lib/apk/packages/omniviewplus-agent.conffiles
  [ -d /etc/omniviewplus ] && echo "state dir present"
  apk del omniviewplus-agent >/dev/null 2>&1
  [ ! -e /usr/bin/ovp-agent ] && echo "binary removed"'
```

Expected：
```
ovp-agent 9.9.9…
0
-rw-------
/etc/omniviewplus/
/etc/config/omniviewplus
/etc/omniviewplus/
state dir present
binary removed
```

若 `/lib/upgrade/keep.d/omniviewplus-agent` 不存在：说明该版本的打包规则没有把目录型 conffile 写进 keep.d，回到 Task 13 Step 3 采用「显式安装 keep.d 文件」的写法，重新执行本任务。

- [ ] **Step 5: 记录**

把两个包的文件名、大小（`ls -l`）、Step 3/4 的输出摘要记进 Task 16 的 `docs/verification/p3-openwrt-agent.md`「SDK 构建与安装」一节（Task 16 一并提交）。清理：`rm -rf "$WORK"`。

---

### Task 16: 真机验证清单与收尾

规格 3.4 末条与第 8 节验收标准 2、3、4 需要真实设备。本任务写出清单文件、做全量检查；清单的「结果」列在拿到设备后填写（至少一台 24.10、一台 25.12，其中至少一台 MIPS 或 ARMv7）。计划 2 合入 LuCI 与软件源后，同一份清单追加 LuCI 部分。

**Files:**
- Create: `docs/verification/p3-openwrt-agent.md`

**Interfaces:**
- Consumes：前面全部任务的产物；Task 15 的构建结果。
- Produces：`docs/verification/p3-openwrt-agent.md`（真机验证记录，计划 2 与发布前检查引用它）。

- [ ] **Step 1: 写清单**

Create `docs/verification/p3-openwrt-agent.md`:

````markdown
# 第 3 期：OpenWrt 采集端真机验证

对应第 3 期规格 3.4 末条与第 8 节验收标准 2、3、4。每项填写「结果」与日期；未做的项写「未做」及原因。命令在路由器的 SSH 里执行，除非另有说明。

## 设备

| # | 型号 | 架构（`grep DISTRIB_ARCH /etc/openwrt_release`） | 系统版本 | 内存 / 闪存 | 包格式 |
|---|---|---|---|---|---|
| A | | | OpenWrt 24.10.x | | ipk |
| B | | | OpenWrt 25.12.x（或 iStoreOS 25.12） | | apk |

至少一台是 `mipsel_24kc`、`mips_24kc` 或 `arm_cortex-a7*` / `arm_cortex-a9*`。

## SDK 构建与安装（计划 1 Task 15）

| 项 | 结果 |
|---|---|
| 24.10 SDK 产出的 ipk 文件名与大小 | |
| 25.12 SDK 产出的 apk 文件名与大小 | |
| rootfs 中安装、`/etc/config/omniviewplus` 权限 0600、keep.d 含 `/etc/omniviewplus/`、卸载干净 | |
| `mipsle` 精简版二进制大小（Task 10） | |

## 安装与启动

1. 把与设备架构对应的包复制到 `/tmp`，安装：24.10 `opkg install /tmp/omniviewplus-agent_*.ipk`；25.12 `apk add --allow-untrusted /tmp/omniviewplus-agent-*.apk`。
2. `uci set omniviewplus.main.hub='https://<服务端>'; uci set omniviewplus.main.enroll_token='<注册令牌>'; uci set omniviewplus.main.enabled='1'; uci commit omniviewplus; /etc/init.d/omniviewplus restart`

| 项 | 命令 | 期望 | 结果 |
|---|---|---|---|
| 服务在运行 | `ubus call service list '{"name":"omniviewplus"}'` | 有 `instance1`，`running: true`，`env` 里有 `OVP_INSTALL_TYPE=package`、`OVP_STATE_DIR=/etc/omniviewplus`、`OVP_STATUS_FILE=/var/run/ovp-agent/status.json` | |
| 构建类型 | `ovp-agent diagnose \| sed -n 3p` | x86_64 / aarch64 为 `build:      full`，其他为 `build:      lite` | |
| 日志进系统日志 | `logread -e ovp-agent \| tail -n 5` | 有 `connected to hub` | |
| 状态文件 | `cat /var/run/ovp-agent/status.json; df /var/run \| tail -n 1` | `connected: true`、`device_id` 与面板一致；所在文件系统是 `tmpfs` | |
| 30 秒刷新 | 间隔 35 秒两次 `jsonfilter -i /var/run/ovp-agent/status.json -e '@.updated_at'` | 第二次比第一次大 30 左右 | |
| 自动重启 | `kill -9 $(pidof ovp-agent); sleep 7; pidof ovp-agent` | 有新的 PID | |
| 配置变更重载 | `uci set omniviewplus.main.log_level=debug; uci commit omniviewplus; reload_config; sleep 3; tr '\0' '\n' < /proc/$(pidof ovp-agent)/environ \| grep OVP_LOG_LEVEL` | `OVP_LOG_LEVEL=debug` | |
| 停用 | `uci set omniviewplus.main.enabled=0; uci commit omniviewplus; reload_config; sleep 3; pidof ovp-agent; ls /var/run/ovp-agent/` | 没有进程；状态文件已删除 | |
| 不支持的项 | `ovp-agent diagnose \| grep 'unsupported metrics'` | 只列出本机确实没有的（例如无 mwan3 时 `wan.mwan3_online`、无无线时 `wifi.clients`） | |

## ubus 输出与测试夹具比对

夹具在 `agent/collector/testdata/router/`。下列命令只打印结构字段，不打印 MAC 与地址。

| 项 | 命令 | 与夹具一致的地方 | 结果 |
|---|---|---|---|
| 接口名 | `ubus call network.interface dump \| jsonfilter -e '@.interface[*].interface'` | 每行一个逻辑接口名 | |
| WAN 的三层设备与默认路由 | `ubus call network.interface dump \| jsonfilter -e '@.interface[@.interface="wan"].l3_device' -e '@.interface[@.interface="wan"].route[*].target' -e '@.interface[@.interface="wan"].route[*].mask'` | 设备名（PPPoE 时为 `pppoe-wan`）、`0.0.0.0`、`0` | |
| 掉线接口的字段 | 拔掉 WAN 网线后 `ubus call network.interface dump \| jsonfilter -e '@.interface[@.interface="wan"]'` | 只有 `up:false` 等基本字段，没有 `route`、`l3_device` | |
| 无线接口 | `ubus call network.wireless status \| jsonfilter -e '@[*].interfaces[*].ifname' -e '@[*].interfaces[*].config.mode'` | `phyN-apM` 形式的接口名；`ap` | |
| 站点数 | `ubus call iwinfo assoclist '{"device":"phy0-ap0"}' \| jsonfilter -e '@.results[*].signal' \| wc -l` | 与 `ovp-agent diagnose` 中 `wifi.clients{radio0:<SSID>}` 相同 | |
| mwan3（有时） | `ubus call mwan3 status \| jsonfilter -e '@.interfaces[*].status'` | `online` / `offline` / `disabled` | |

字段名或层级与夹具不同时：用真机输出（先把 MAC、IP 替换为 `02:00:5e:10:00:xx`、文档网段）替换或新增夹具，修正 `router_ubus.go` 并补测试。

## 资源（验收标准 3）

| 项 | 命令 | 期望 | 结果 |
|---|---|---|---|
| 常驻内存，启动 10 分钟后 | `grep VmRSS /proc/$(pidof ovp-agent)/status` | MIPS / ARMv7 上 ≤ 约 15MB | |
| 常驻内存，运行 24 小时后 | 同上 | 与 10 分钟时相比没有持续增长 | |
| 二进制大小 | `ls -l /usr/bin/ovp-agent` | 精简版 ≤ 约 8MB | |

## 闪存写入（验收标准 2）

开始时：

```sh
touch /tmp/ovp-marker
cat /proc/diskstats > /tmp/diskstats.before
ubinfo -a 2>/dev/null | grep -i 'erase counter' > /tmp/ubi.before
```

24 小时后：

```sh
find /overlay/upper -newer /tmp/ovp-marker -type f 2>/dev/null
cat /proc/diskstats > /tmp/diskstats.after
ubinfo -a 2>/dev/null | grep -i 'erase counter' > /tmp/ubi.after
diff /tmp/ubi.before /tmp/ubi.after
```

| 项 | 期望 | 结果 |
|---|---|---|
| `find` 的输出 | 不含 `/overlay/upper/etc/omniviewplus/` 下的文件，也不含任何由采集端写入的文件（其他服务写的文件逐个记下来源） | |
| overlay 所在块设备在 `/proc/diskstats` 中的写入扇区数（第 10 列）之差 | 与未安装采集端时的 24 小时基线相近（先在同一台设备上记一次基线） | |
| UBI 擦除计数（NAND 设备） | 不变或与基线相同 | |

首次登记的一次写入（`/etc/omniviewplus/state.json`、`machine-id`）发生在开始计时之前。

## WAN 探测按接口进行

| 项 | 操作 | 期望 | 结果 |
|---|---|---|---|
| 单 WAN 延迟 | 面板「路由器」标签页 | `wan` 一行显示 `已连接`，两个目标都有延迟，丢包 0% | |
| 多 WAN（mwan3）分别测量 | 让 `wanb` 链路保持 up 但上游断开（例如拔掉光猫的光纤） | `wan.loss_pct{wanb:…}` 为 100，`wan` 的丢包仍为 0 | |
| WAN 掉线 | 拔掉 `wanb` 的网线 | 40 秒内 `wan.up{wanb}` 变为 0，`wanb` 不再出现探测结果；面板出现「WAN down」critical 告警 | |
| 丢包告警 | 用 `tc qdisc add dev <wan 设备> root netem loss 50%` 持续 3 分钟（结束后 `tc qdisc del dev <wan 设备> root`；需要 `kmod-sched` 与 `tc`） | 约 2 分钟后出现「WAN packet loss high」warning 告警 | |
| 不采集客户端信息 | 面板中该设备全部序列的标签 | 没有任何 MAC、客户端 IP、主机名 | |

## 系统升级保留身份（验收标准 4）

1. 面板里记下该路由器的设备 ID。
2. `sysupgrade -l | grep omniviewplus`：期望列出 `/etc/config/omniviewplus`（已修改过）、`/etc/omniviewplus/state.json`、`/etc/omniviewplus/machine-id`。
3. 保留配置升级（不加 `-n`）到同一大版本的另一固件。
4. 原版 OpenWrt 升级后不保留软件包：重新安装同一个包（配置与状态目录已被恢复，安装时不会覆盖）；iStoreOS 与内置了本包的固件（Image Builder / ASU）无需此步。
5. 期望：采集端自动连上，面板里仍是原来的设备 ID，没有新增设备。

| 设备 | 升级前后版本 | 是否需要重装包 | 设备 ID 前 / 后 | 结果 |
|---|---|---|---|---|
| A | | | | |
| B | | | | |

## 卸载

| 项 | 命令 | 期望 | 结果 |
|---|---|---|---|
| 卸载 | 24.10 `opkg remove omniviewplus-agent`；25.12 `apk del omniviewplus-agent` | 进程停止；`/usr/bin/ovp-agent`、`/etc/init.d/omniviewplus` 消失；`/var/run/ovp-agent/status.json` 消失 | |
````

- [ ] **Step 2: 全量检查**

Run:

```bash
go vet ./... && go test ./agent/... ./proto/... ./scripts/... && go test -tags ovp_lite ./agent/... && go test -tags nowebui ./hub/...
for t in linux/amd64 linux/arm64 linux/arm linux/mipsle linux/mips linux/riscv64 linux/386 windows/amd64 darwin/arm64; do
  GOOS=${t%/*} GOARCH=${t#*/} GOARM=7 GOMIPS=softfloat CGO_ENABLED=0 go build -o /dev/null ./agent/cmd/ovp-agent || echo "FAILED $t"
done
for t in linux/arm linux/mipsle linux/mips linux/riscv64 linux/386; do
  GOOS=${t%/*} GOARCH=${t#*/} GOARM=7 GOMIPS=softfloat CGO_ENABLED=0 go build -tags ovp_lite -o /dev/null ./agent/cmd/ovp-agent || echo "FAILED lite $t"
done
sh packaging/openwrt/omniviewplus-agent/test/init_test.sh
pnpm --dir web exec vitest run && pnpm --dir web run typecheck
```

Expected：全部 `ok`；没有 `FAILED` 行；`PASS: omniviewplus.init`；前端测试与类型检查通过（Task 12 暂缓时跳过最后一行）。

Run: `go list -deps ./agent/cmd/ovp-agent | grep -E '^(github.com|golang.org|google.golang.org|gopkg.in)/' | grep -v '^github.com/tsix2019/' | sort -u`
Expected：只出现依赖白名单里的模块（`github.com/coder/websocket`、`github.com/shirou/gopsutil/v4` 及其依赖、`golang.org/x/net`、`golang.org/x/sys`、`google.golang.org/protobuf`、`gopkg.in/yaml.v3`），没有新的第三方模块。

- [ ] **Step 3: 提交**

```bash
git add docs/verification/p3-openwrt-agent.md
git commit -m "docs: add the OpenWrt agent real-device verification checklist"
```

---

## 规格澄清

1. **不为 `wan.` 增加 `ExpectedInterval`（规格 7.2.1）。** WAN 探测每 30 秒一轮，但采集器每次上报都回放未过期（≤ 90 秒）的最近结果，ubus 派生的值也在两次刷新之间回放，所以这些序列的最新时间随上报间隔更新，按「3 × 上报间隔」判定无数据不会误判。探测停摆超过 90 秒时结果不再上报，此时判为无数据正是期望行为。
2. **状态文件的生命周期。** 规格只规定写入；本计划在采集端正常退出时删除该文件，`last_report_at` 是最近一次**已发出**的报告的采集时间（Unix 秒，首报前为 0），它的变化不算「状态变化」、随下一次 30 秒写入落盘。给计划 2 的约定：文件不存在即「已停止」；文件存在但 `pid` 已不存在（`/proc/<pid>` 缺失）说明进程异常退出，LuCI 同样显示「已停止」。
3. **`OVP_WAN_PING_TARGETS` 只接受 IP 字面量，最多 4 个。** 规格给的默认值是两个 IP；解析主机名本身要经某一条 WAN，会污染按接口测量。配置无效时 `Validate` 报错，采集端以退出码 2 退出。
4. **WAN 的识别。** 规格说「带默认路由的接口」，但接口掉线时 netifd 不再输出它的路由，按字面实现就永远报不出 `wan.up=0`。本计划把「有过默认路由的接口（进程生命期内粘性）」「名为 `wan` 的接口」「mwan3 管理且启用的接口」都算作 WAN，最多 8 个；只对处于 up、且有对应地址族地址的 WAN 发包（因此默认的两个 IPv4 目标不会经 `wan6` 发送）。开机时就掉线、名字又不是 `wan` 且没有 mwan3 的上联接口，在它第一次拿到默认路由之前不会被上报。
5. **ICMP 发送器没有复用第 2 期的 `internal/probe.Pinger`。** 后者按路由表出站，不能绑定接口。新的 `agent/wanping` 用原始套接字加 `SO_BINDTODEVICE`，回显匹配与统计语义与第 2 期相同；需要 root（OpenWrt 服务以 root 运行）。第 3 期规格第 9 节「ICMP 若不存在则建立」因此不再需要：本计划无论第 2 期计划 2 是否执行都不依赖 `internal/probe`，只依赖第 2 期白名单里的 `golang.org/x/net`。`agent/execx` 仍按规格在缺失时由 Task 2 建立。
6. **`wifi.clients` 需要 `rpcd-mod-iwinfo`。** 按协调者决定它**不是**包依赖（依赖仍只有 `ca-bundle`）；`iwinfo` 或 `network.wireless` 对象不存在时该指标声明为不支持（`TestRouterWifiNeedsIwinfo` 覆盖）。安装 LuCI 或单独安装 `rpcd-mod-iwinfo` 后重启采集端即可启用，配置参考页写明这一点（Task 9）。只统计 `mode` 为 `ap` 且已建好（有 `ifname`）的接口；同一 radio 上同名 SSID 的多个接口合并计数。
7. **`dhcp.leases` 需要 dnsmasq。** 只用 odhcpd 的系统没有 `/tmp/dhcp.leases`，此时声明为不支持（判据为 `/usr/sbin/dnsmasq` 存在）；dnsmasq 存在而文件缺失时报 0。dnsmasq 的 `duid` 行不计。
8. **procd 脚本在没有任何凭据时也不启动。** 规格只说「`enabled` 为 0 或 `hub` 为空时不启动」；若 `token`、`enroll_token` 都为空且 `/etc/omniviewplus/state.json` 不存在，采集端会立即以退出码 2 退出，`respawn 3600 5 0` 会让它每 5 秒重启一次并刷屏日志。因此脚本同样不启动并写一条系统日志。
9. **OpenWrt 安装文档页归计划 2。** 按第 3 期规格第 6 节，`site/guide/install-openwrt.md`、`site/zh/guide/install-openwrt.md` 及其在 `check-docs.mjs`、`install-overview.md` 中的登记由计划 2 负责；本计划不新建该页，只更新采集端配置参考页（Task 9），并提供真机清单 `docs/verification/p3-openwrt-agent.md`（Task 16）供计划 2 的文档页填写验证状态。
10. **系统升级后的「自动恢复」。** 原版 OpenWrt 保留配置升级时恢复的是配置文件与 keep.d 路径，不保留软件包；身份（`state.json`、`machine-id`）一定保留，重装包后采集端以原设备身份上线。iStoreOS 的保留配置升级同时保留软件包，内置本包的固件也无需重装，这两种情况下是真正的自动恢复。
11. **`wan.up` 规则的持续时间取 60 秒。** 规格未给；按协调者决定取 60 秒，使 PPPoE 重拨等短暂掉线不触发 critical 告警（Task 11 的种子与测试均为 60）。
12. **精简版只发 5 个架构，且不进服务端的 `/dl/`。** OpenWrt 包只在 `armv7`、`mipsle`、`mips`、`riscv64`、`386` 上用精简版；服务端发布包与镜像内置的采集端仍只有完整版。`ovp-agent update` 对 `install_type=package` 本来就不执行，精简版不会被自升级成完整版。
13. **架构边界。** `arm` 只支持 ARMv7（`CONFIG_arm_v7`），ARMv5/v6 目标上包不可见；`i386` 用 Go 默认的 `GO386=sse2`，`i386_pentium4` 可用，`i386_pentium-mmx`（geode 等）不可用；`mips` / `mipsel` 用 `GOMIPS=softfloat`。
14. **入库的 Makefile 默认不可构建。** `PKG_VERSION:=0.0.0` 加全零哈希，任何构建都会因哈希不符而失败（安全的默认）。计划 2 的发布工作流在发布物上传后先运行 `packaging/openwrt/update-hashes.sh <版本>`，再用 SDK 构建；是否把改写后的 Makefile 提交回仓库由计划 2 决定。
15. **路由器采集器在所有平台注册。** 非 OpenWrt 设备的 `Hello.unsupported_metrics` 因此多 8 个名字；第 2 期网页的「第 1 期采集端」判定只看 `temp.` 等深度监控前缀，不受影响。
16. **网页标签页的出现条件。** 「路由器」标签页只在最新值里有 `wan.`、`conntrack.`、`wifi.`、`dhcp.` 任一前缀时列出；做法是往第 2 期的标签页登记表 `DEEP_TAB_COMPONENTS` 末尾追加一项并带 `visible: hasRouterMetrics`（`visible` 过滤由第 2 期计划 6 Task 6 提供），不改 `tabs.ts` 的类型、`DeviceDeepSection.vue` 与其他标签页。规格没有规定标签顺序，按「只追加」的约定它排在最后。

## 自查记录

- **规格覆盖。** 2.1 精简构建与发布物 → Task 10；2.2 状态文件（`OVP_STATUS_FILE`、30 秒与变化时原子写入、键名、OpenWrt 路径）→ Task 3、4、5、9、13；2.3 路由器采集器（`/bin/ubus` 判定、`agent/execx` 固定参数、指标表 8 项、`OVP_WAN_PING_TARGETS` 默认值、30 秒探测与上报间隔无关、每目标 3 包、不采集客户端标识）→ Task 3、6、7、8、9；默认全局规则 → Task 11；「路由器」标签页 → Task 12；3.1 包目录、Makefile（`ARCH` 映射、`PKG_SOURCE_URL`、逐架构 `PKG_HASH`、不在 SDK 内编译）、UCI 配置、procd 要点（`USE_PROCD=1`、`START=95`、不启动条件、导出 `OVP_*`、三个固定变量、`respawn 3600 5 0`、`procd_add_reload_trigger omniviewplus`、输出进系统日志）、conffiles、依赖 `ca-bundle`、状态目录只在首次登记写入 → Task 13；哈希更新脚本 → Task 14；3.4 中与本包相关的部分（包能装上、文件正确、卸载干净；真机内存与 24 小时闪存写入）→ Task 15、16（CI 中的容器测试与 LuCI、ucode 检查属计划 2）；第 8 节验收 2、3、4 → Task 16 清单，验收 6（调研报告第 9 节打包事项）→ Task 1；第 9 节「`agent/execx` 与 ICMP 若不存在则建立」→ Task 2 与规格澄清 5。
- **占位扫描。** 全文没有 TBD / TODO / 「类似 Task N」。需要按实际代码对齐的地方（`serve`、`diagnose`、引擎 `load` 的插入点，其他计划可能追加的结构体字段）都给出了完整代码块与定位锚点（Task 0 的 R6、R7、R15），并说明了保留什么。
- **名称一致性。** `RouterOptions{Runner, Clock, Root, Targets, Pinger, NoPing, Inline, Log}` 在 Task 8 定义、Task 9 使用；`wanping.Pinger.Ping(ctx, device, ip netip.Addr, count, per)` 在 Task 6 定义，Task 8 测试的 `routerPinger` 与之同签名；`status.New/Connected/Disconnected/Reported/Start/Read` 在 Task 4 定义、Task 9 使用；`transport.Options.OnDisconnect func(error)`、`OnReportSent func(time.Time)` 在 Task 5 定义、Task 9 使用；`config.PingTargets()`、`StatusFile`、`WANPingTargets` 在 Task 3 定义、Task 9 使用；`metrics.Router()` 与 8 个常量在 Task 3 定义、Task 8 使用；`collector.Flavor` 在 Task 10 定义并只在 `diagnose` 使用；`SeedRulesV3` 与键 `seed.rules.v3` 在 Task 11 内一致；Makefile 的 `OVP_ARCH`/`OVP_ASSET`/`OVP_HASH_<arch>` 在 Task 13 定义、Task 14 的测试核对；网页 `hasRouterMetrics`、`DeepTabEntry.visible`、`routerTab.*` 键在 Task 12 内一致。
- **为避免与第 2 期同包符号冲突而改名的未导出函数：** `routerFixture`（不用 `fixture`）、`routerLabel`（不用 `clipLabel`）、`routerReadNum`（不用 `readNum`）、`routerSortedNames`、`routerBool`、`routerFileExists`、`routerSeedRule`（不用 `seedRule`）、`newSeedV3Store`（不用 `newP2Store`）。
