# 路由器按设备流量、FreeBSD 采集端、更多语言 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 交付第 5 期规格的 E、F、G 三项：E. OpenWrt 路由器上可选开启的按设备（客户端）流量统计，严格按隐私要求只对 operator 及以上可见；F. FreeBSD（`freebsd/amd64`）采集端，可注册为 rc.d 服务；G. 网页、App、官网新增繁体中文（`zh-TW`）与日语（`ja`），以及社区翻译流程与 CI 检查。

**Architecture:** E 在采集端新增 `clients` 采集器：每 60 秒经 `agent/execx` 执行 `nlbw -c json -g mac`，与上次计数求差得到速率，按流量取前 64 个客户端上报四个以 MAC 为标签的指标，并发送 `clients` 快照（主机名取自 `/tmp/dhcp.leases`）。服务端采用「默认拒绝」：`hub/store` 的全部通用读取方法（最新值、序列列表、历史曲线、Prometheus 全量、清单、快照）一律排除客户端数据，只有新增的 `Client*` 读取方法返回它们，而这些方法只允许新包 `hub/clients` 调用（有守护测试），`hub/clients` 的路由最低角色为 operator，并负责「隐藏 MAC 后三段」与单独的保留期。F 只是让现有代码认识 FreeBSD：配置路径、机器 ID、磁盘与网卡过滤、rc.d 服务管理、发布物白名单、`install.sh`、CI 交叉编译与 FreeBSD 虚拟机任务。G 以英文为基准语言：`zh-TW` 由 OpenCC（`opencc-js`）从简体中文确定性转换生成，`ja` 由执行者起草；一个无依赖的 Node 脚本检查各语言包键集合（英文、简体中文缺失即失败，繁体、日语缺失只警告并回退英文）。E、F、G 互不依赖，可以各自单独发布。

**Tech Stack:** Go 1.26（`CGO_ENABLED=0`）、`github.com/shirou/gopsutil/v4`（沿用第 1 期固定版本）、SQLite（`modernc.org/sqlite`，经 `hub/store`）、OpenWrt 包（`include $(TOPDIR)/rules.mk` / `package.mk`）、LuCI JS 视图、Vue 3 + TypeScript + vue-i18n + Vitest、Expo（i18next 27.2.11 / react-i18next 18.0.3 / expo-localization ~58.0.5，沿用第 4 期）、VitePress 1.6.4、`opencc-js` 1.4.2（新增，仅官网目录的开发依赖）、GitHub Actions（`vmactions/freebsd-vm@v1`）。

- 规格：[第 5 期规格](../specs/2026-12-10-phase-5-advanced-spec.md) 第 6、7、8 节与验收标准 5–6；[第 3 期规格](../specs/2026-12-10-phase-3-packaging-spec.md) 第 2.3、3 节（OpenWrt 包、UCI、procd、LuCI、软件源、CI）；[第 1 期规格](../specs/2026-12-10-phase-1-core-spec.md) 第 5、7、8、10、14–16、19 节；[第 2 期规格](../specs/2026-12-10-phase-2-deep-monitoring-spec.md) 第 3、4、7.2.1、8.3、8.5 节。
- 依赖的计划（必须已执行完）：第 1 期全部；`p2-01`（`agent/execx`、快照、能力字符串、`hub/deep`）；E 的导出排除测试还需要 `p2-04`（状态页）与 `p2-05`（Prometheus 导出）；E 的 OpenWrt 部分需要第 3 期计划 1、2（`omniviewplus-agent`、`luci-app-omniviewplus`、`openwrt.yml`）；E、G 的网页部分需要 `p2-06`；G 的 App 部分需要 `p4-02`。
- **接缝来源**：OpenWrt 部分按 `p3-01-openwrt-agent.md`（Task 12 的路由器标签页、Task 13 的 `omniviewplus.init`）与 `p3-02-luci-feed.md`（Task 4 的 `settings.js`/菜单/ACL/ESLint/结构测试、Task 5 的翻译检查、Task 6 的 `set-versions.sh`/`assemble-feed.sh`、Task 9 的 `rootfs-test.sh`、Task 12 的 `openwrt.yml`）的实际内容编写；网页按 `p1-06-web.md`（`@/i18n`、`@/api/client`、`@/stores/auth`、`AuthFrame.vue`、`SetupView.vue`、`AccountView.vue`、`@/test/mount` 等，见其「给第 2 期网页计划的接口摘要」）编写；App 按 `p4-02-app-foundation.md` Task 8 与其「给后续 App 计划的接口摘要」编写；MCP 按 `p5-01-journal-mcp.md` Task 9、12 编写。`p2-06-web.md` 没有适配层，各计划直接引用 `p1-06` 模块：本计划只在确属第 2 期产物的地方引用它（`@/models/capabilities`、`@/components/deep/tabs` 的 `DEEP_TAB_COMPONENTS` 与 `visible(latest, device)` 签名），其余一律直接用 `p1-06` 的模块；Task 0 的 E23、E24 逐项核对。
- 交付分三部分：**E 按设备流量**（Task 1–12）、**F FreeBSD**（Task 13–18）、**G 更多语言**（Task 19–26）。Task 0 的清单也分 E、F、G 三张；只做其中一部分时只核对对应的那张。任何一部分的任务都不引用另外两部分产出的符号（G 的生成脚本会顺带处理 E 新增的文案，但不依赖它们存在）。

## Global Constraints

- Go 模块 `github.com/tsix2019/omniviewplus`，`go 1.26`，`CGO_ENABLED=0`，全部静态编译；端口 4399；环境变量前缀 `OVP_`；镜像 `ghcr.io/tsix2019/omniviewplus-hub` / `-agent`；官网 `https://tsix2019.github.io/omniviewplus/`；联系邮箱只在 `proto/meta/meta.go` 定义一次（`tsix2019@gmail.com`）。
- 文档正文用简体中文（官网英文页用英文）；代码、标识符、代码注释、日志、提交信息用英文；提交信息用约定式提交；源文件不加许可证头。
- 采集端与服务端的日志、命令行输出保持英文，不翻译（第 5 期规格 8 节）。
- 采集端执行外部命令只经 `agent/execx`，固定参数、不经 shell。
- 采集端安装目录 `/opt/ovp-agent`（服务账号拥有），`/usr/local/bin/ovp-agent` 为符号链接（systemd、OpenRC、rc.d 相同）。
- 时间一律经 `internal/clock`；测试不写固定时长的 `time.Sleep`。
- 路由测试只用共享装配包 `hub/hubtest`：`hubtest.New(t, tweak...)`、`(*Env).Do/DoRaw(role, method, path, body)`、`Response{Status, Header, Body}.JSON(v)/.ErrorCode()`、角色 `auth.RoleViewer/RoleOperator/RoleAdmin`、`hubtest.ReadOnly`、`hubtest.Anonymous`。`Do` 按 `proto/openapi.yaml` 校验响应，所以新路径必须**先**写进 `openapi.yaml` 再写 `Do` 测试；不得新建装配包或往 `hubtest` 加符号，额外辅助函数放本包 `_test.go`。
- OpenAPI 3.0，路径写全（`/api/v1/...`），错误用 `#/components/responses/Error`，需要登录的操作带 `x-min-role`。参数校验失败一律 400 `bad_request`；角色不足为 403 `forbidden`（`hub/api` 的 `Handle` 统一产生）；对象不存在 404 `not_found`。
- 迁移：`hub/store/migrations/000N_v0N.sql`，版本号连续；第 5 期各计划在**执行时**取下一个空闲编号（本计划只有一个迁移，下称「迁移 C」）。
- 涉及 `hub/webui`、`hub/cmd/ovp-hub` 的构建与测试带 `-tags nowebui`（本计划的命令已带上）。
- 服务端装配只用 `hub/cmd/ovp-hub` 的 app 字段 `a.cfg a.clk a.log a.box a.st a.ing a.bus a.api a.mux a.background(...) a.reportSinks a.probeSinks a.statusSinks`，在标记 `// wire:bus`、`// wire:api`、`// wire:alert`、`// wire:update`、`// cmd:extend`、`// app:fields` 处插入。
- 前端：Node 22、pnpm 10，命令写作 `pnpm --dir web …`、`pnpm --dir site …`，App 在 `mobile/` 目录下执行 `pnpm …`；网页不新增依赖；官网只新增 `opencc-js`（固定 `1.4.2`）。
- GitHub Actions 版本沿用已有工作流：`actions/checkout@v7`、`actions/setup-go@v7`、`actions/setup-node@v7`、`pnpm/action-setup@v6`；新增 `vmactions/freebsd-vm@v1`。
- **隐私（E）**：这是全项目唯一采集局域网客户端标识的功能。默认关闭；LuCI 开启时显示说明并要求确认；客户端数据只对 operator 及以上可见（在接口层强制）；公开状态页、MCP、Prometheus 导出（服务端与采集端本机）均不含客户端数据；可设置「隐藏 MAC 后三段」；保留期单独配置，默认 30 天（`720h`）。
- **翻译（G）**：`zh-TW` 是 OpenCC 机器转换、`ja` 是机器起草，二者都**需要母语者审校**；文档、CONTRIBUTING 与发布说明必须如实写明，不得声称经过人工翻译。

外部事实（实施时以这些来源为准，已于 2026-12-10 查阅）：

| 事实 | 来源 |
|---|---|
| `nlbw` 参数：`-c show/json/csv/list/commit`、`-g` 分组字段（前缀匹配）、`-o` 排序、`-t YYYY-MM-DD` 记账周期、`-n`、`-S` 套接字（默认 `/var/run/nlbwmon.sock`）；`-s` 是 CSV 分隔符 | https://raw.githubusercontent.com/jow-/nlbwmon/master/client.c 、`nlbwmon.c` |
| `nlbw -c json` 输出 `{"columns":[…],"data":[[…],…]}`；字段表顺序 `family,proto,port,mac,ip,conns,rx_bytes,rx_pkts,tx_bytes,tx_pkts,host,layer7`，只输出被分组的列加五个计数列，所以 `-g mac` 的列为 `["mac","conns","rx_bytes","rx_pkts","tx_bytes","tx_pkts"]`；`mac` 为字符串，计数为数字 | client.c `handle_json` |
| 计数在一个记账周期内累计，周期切换时清零（`database_archive` 重置）；默认周期 `option database_interval '1'`（每月 1 日开始），`refresh_interval 30s`，`commit_interval 24h`（守护进程重启时从上次提交的数据库恢复，计数可能回退） | https://raw.githubusercontent.com/jow-/nlbwmon/master/database.c 、https://raw.githubusercontent.com/openwrt/packages/master/net/nlbwmon/files/nlbwmon.config |
| `rx` 是局域网主机收到的字节（下载），`tx` 是发出的（上传）；LuCI 的 nlbw 页面把 rx 标为 Download、tx 标为 Upload | https://raw.githubusercontent.com/jow-/nlbwmon/master/nfnetlink.c 、https://raw.githubusercontent.com/openwrt/luci/master/applications/luci-app-nlbwmon/htdocs/luci-static/resources/view/nlbw/display.js |
| 包 `nlbwmon`：`DEPENDS:=+libubox +libnl-tiny +zlib +kmod-nf-conntrack-netlink`，24.10 软件源中存在 | https://github.com/openwrt/packages/blob/master/net/nlbwmon/Makefile 、https://github.com/openwrt/packages/tree/openwrt-24.10/net/nlbwmon |
| dnsmasq 租约文件每行 `<到期时间> <MAC> <IPv4> <主机名或*> <client-id 或*>`；IPv6 段以一行 `duid …` 开头，之后每行第二列是 IAID（可带 `T` 前缀），第三列是 IPv6 地址；OpenWrt 默认 `option leasefile '/tmp/dhcp.leases'` | dnsmasq `src/lease.c` `lease_update_file()`（镜像 https://raw.githubusercontent.com/imp/dnsmasq/master/src/lease.c ）、https://raw.githubusercontent.com/openwrt/openwrt/main/package/network/services/dnsmasq/files/dhcp.conf |
| 只含数据的 OpenWrt 包写法：`PKGARCH:=all`、空的 `Build/Compile`、`Package/<名>/install`、`Package/<名>/conffiles`；包内 `/etc/uci-defaults/*` 由 `default_postinst` 在安装时执行并删除 | https://raw.githubusercontent.com/openwrt/packages/master/net/adblock/Makefile 、https://raw.githubusercontent.com/openwrt/openwrt/main/package/base-files/files/lib/functions.sh 、https://raw.githubusercontent.com/openwrt/openwrt/main/include/package-pack.mk （openwrt.org 维基因反爬保护未能读取） |
| LuCI JS：`ui.showModal(title, children)` / `ui.hideModal()`；`form.AbstractValue` 的 `onchange(ev, section_id, value)` 与 `getUIElement(section_id)`（Flag 的界面元素 `setValue('0')` 取消勾选）；`uci.get(config, section, option)` 读 `uci.load` 已加载的配置（本计划用 `!= null` 判断选项是否存在）；`handleValueChange` 只在值变化时调用 `this.onchange.call(this, ev, section_id, value)`，Flag 的 `formvalue` 返回 `'1'`/`'0'` | https://raw.githubusercontent.com/openwrt/luci/master/modules/luci-base/htdocs/luci-static/resources/form.js 、https://openwrt.github.io/luci/jsapi/LuCI.ui.html 、https://openwrt.github.io/luci/jsapi/LuCI.form.AbstractValue.html 、https://openwrt.github.io/luci/jsapi/LuCI.uci.html |
| gopsutil v4 在 FreeBSD 上纯 Go（无 cgo）：`cpu.Times` 读 `kern.cp_times`；`mem` 读 `vm.stats.*`、`vm.swap_info`；`load.Avg` 读 `vm.loadavg`；`host` 读 `kern.boottime`、`kern.ostype`/`kern.osrelease`；`disk.IOCounters` 解析 `kern.devstat.all`（含 `ReadBytes`、`WriteBytes`、`IoTime`）；`net.IOCounters` 调用基础系统的 `netstat -ibdnW` | https://raw.githubusercontent.com/shirou/gopsutil/master/cpu/cpu_freebsd.go 、`mem/mem_freebsd.go`、`load/load_bsd.go`、`host/host_bsd.go`、`host/host_freebsd.go`、`disk/disk_freebsd.go`、`disk/disk_unix.go`、`net/net_freebsd.go` |
| rc.d 脚本骨架：`# PROVIDE`/`# REQUIRE: LOGIN`/`# KEYWORD: shutdown`、`. /etc/rc.subr`、`name`、`rcvar`、`load_rc_config`、`: ${x_enable:="NO"}`、`run_rc_command "$1"`；`/usr/local/etc/rc.d` 放第三方脚本 | https://docs.freebsd.org/en/articles/rc-scripting/ 、https://docs.freebsd.org/en/books/porters-handbook/special/#rc-scripts |
| `daemon(8)`：`-r` 退出后 1 秒重启、`-R 秒` 自定义重启延迟、`-P` 写监督进程 PID、`-p` 写子进程 PID、`-u 用户`、`-S` 输出进 syslog、`-T 标签` | https://man.freebsd.org/cgi/man.cgi?query=daemon&sektion=8 |
| `rc.subr` 的 `check_pidfile` 用 `procname`（默认等于 `command`）匹配 `ps` 第一列，匹配模式含 `${_procnamebn}:`，所以 `command=/usr/sbin/daemon` 配合 `-P` 写的监督进程 PID 能被识别（进程标题为 `daemon: …`） | https://cgit.freebsd.org/src/plain/libexec/rc/rc.subr （`_find_processes`、`check_pidfile`） |
| `sysrc` 写 `/etc/rc.conf`；`service x start/onestop` | https://man.freebsd.org/cgi/man.cgi?query=sysrc&sektion=8 、https://man.freebsd.org/cgi/man.cgi?query=service&sektion=8 |
| `pw useradd -n 名 -d 目录 -s shell -c 注释`（`/nonexistent`、`/usr/sbin/nologin` 是惯例，手册未列） | https://man.freebsd.org/cgi/man.cgi?query=pw&sektion=8 |
| FreeBSD 主机 UUID：`rc.d/hostid` 设置 sysctl `kern.hostuuid`（来自 SMBIOS 或 `uuidgen`），并保存到 `/etc/hostid` | https://cgit.freebsd.org/src/plain/libexec/rc/rc.d/hostid 、https://man.freebsd.org/cgi/man.cgi?query=rc.conf&sektion=5 |
| `sha256 -q 文件` 只输出哈希（13.x 起都有；14.0 起另有 `sha256sum`）；基础系统有 `fetch(1)`（`-q`、`-o 文件`） | https://man.freebsd.org/cgi/man.cgi?query=md5&sektion=1 、https://man.freebsd.org/cgi/man.cgi?query=fetch&sektion=1 |
| `vmactions/freebsd-vm@v1`（v1.6.0）：输入 `release`、`prepare`、`run`、`envs`、`sync`、`copyback`、`mem`、`cpu`；`usesh` 已弃用；支持 14.0–14.5、15.0、15.1；虚拟机内用 `pkg install -y go` 安装 Go（quarterly 分支为 1.26） | https://github.com/vmactions/freebsd-vm 、https://raw.githubusercontent.com/vmactions/freebsd-vm/main/action.yml 、https://www.freshports.org/lang/go/ 、https://www.freshports.org/lang/go126/ |
| pfSense CE 2.8/2.9 基于 FreeBSD 15.0/16.0-CURRENT 快照；`/usr/local/etc/rc.d/` 下以 `.sh` 结尾的可执行脚本开机执行。OPNsense 26.7 基于 FreeBSD 15.1；`/etc/rc.conf.d/<服务>` 中 `<服务>_enable="YES"` 的 rc.d 服务开机启动 | https://docs.netgate.com/pfsense/en/latest/releases/versions.html 、https://docs.netgate.com/pfsense/en/latest/development/boot-commands.html 、https://docs.opnsense.org/releases/CE_26.7.html 、https://docs.opnsense.org/development/backend/autorun.html |
| VitePress `locales`：键为目录名，`root` 为默认语言，每个语言可设 `label`、`lang`、`link`、`themeConfig` 等；最新 1.x 为 1.6.4 | https://vitepress.dev/guide/i18n 、https://registry.npmjs.org/vitepress |
| vue-i18n v11：`createI18n({ legacy: false, locale, fallbackLocale, messages, missingWarn, fallbackWarn })`；语言代码就是 `messages` 的键 | https://vue-i18n.intlify.dev/guide/essentials/started.html 、https://vue-i18n.intlify.dev/guide/essentials/fallback.html |
| `opencc-js` 1.4.2：`import * as OpenCC from 'opencc-js'`（README 写作默认导入）、`OpenCC.Converter({ from: 'cn', to: 'twp' })` 为简体到台湾正体并转换词汇（`s2twp`） | https://github.com/nk2028/opencc-js 、https://registry.npmjs.org/opencc-js/latest |
| expo-localization `getLocales()` 每项有 `languageTag`、`languageCode`、`regionCode`、`languageScriptCode`（Android 与 Web 上可能为 null）；配置插件 `supportedLocales` 可分别给 `ios`、`android` 数组 | https://docs.expo.dev/versions/latest/sdk/localization/ |

---

## 文件结构

`C` 新建，`M` 修改。

**E 按设备流量**

| 文件 | | 职责 | Task |
|---|---|---|---|
| `proto/metrics/names_p5_clients.go`、`names_p5_clients_test.go` | C | 四个客户端指标名、`IsClient`、上限 64 | 1 |
| `proto/capability/p5_clients.go`、`p5_clients_test.go` | C | `KindClients`、`SnapshotClients`，并把 `clients` 加进 `Kinds` | 1 |
| `proto/capability/capability_test.go` | M | `TestForSnapshotAndHas` 认识第五种快照 | 1 |
| `agent/collector/clients_parse.go`、`clients_parse_test.go` | C | 解析 `nlbw` JSON 与 dnsmasq 租约 | 2 |
| `agent/collector/testdata/nlbw/*.json`、`testdata/dhcp.leases` | C | 真实形态的夹具 | 2 |
| `agent/collector/clients.go`、`clients_test.go` | C | `clients` 采集器：差分速率、计数回退、前 64、快照 | 3 |
| `agent/collector/register_clients_linux.go`、`stub_clients.go` | C | 注册（Linux，含精简版）与其他平台的占位 | 3 |
| `agent/config/config.go`、`config_test.go` | M | `OVP_CLIENTS`、`OVP_CLIENTS_LEASES` | 4 |
| `agent/cmd/ovp-agent/clients.go`、`clients_test.go`，`run`/`diagnose` 启动处 | C/M | 把配置交给采集器 | 4 |
| `agent/metricsexport/metricsexport.go`、`clients_test.go` | M/C | 采集端本机 `/metrics` 不输出客户端指标 | 4 |
| `hub/store/migrations/000N_v0N.sql`（迁移 C） | C | `device_inventory.kind` 增加 `clients` | 5 |
| `hub/store/clients.go`、`hub/store/clients_test.go` | C | `ClientLatest`、`ClientRange`、`ClientSnapshot`、`DeleteClientDataBefore` | 5 |
| `hub/store/batch.go`、`query.go`、`promexport.go`、`snapshots.go`、`inventory`（`GetInventory` 所在文件） | M | 通用读取默认排除客户端数据 | 5 |
| `hub/config/config.go`、`config_test.go` | M | `Retention.Clients`（`OVP_RETENTION_CLIENTS`，默认 `720h`） | 6 |
| `hub/maintenance/maintenance.go`（`Runner.retention` 所在文件）、`clients_retention_test.go`；`hub/cmd/ovp-hub/serve.go` | M/C | 保留期步骤与装配 | 6 |
| `hub/deep/snapshots.go`、`hub/stream/bridge.go`、`hub/alert/routes_rules.go`、`hub/dashboard/layout.go` 及各自的新测试 | M/C | 通用路径不暴露客户端数据 | 7 |
| `hub/api/clients_privacy_test.go` | C | viewer/operator 在通用接口上都拿不到客户端数据 | 7 |
| `hub/clients/clients.go`、`mask.go`、`routes.go` 及测试 | C | 客户端接口（operator）、MAC 掩码、设置（admin） | 8 |
| `proto/openapi.yaml`、`hub/cmd/ovp-hub/serve.go`、`web/src/api/schema.d.ts`（生成） | M | 三条路径、装配、网页生成类型 | 8 |
| `hub/promexport/clients_test.go`、`hub/statuspage/clients_leak_test.go`、`hub/clients/guard_test.go` | C | 导出与公开页不含客户端数据；只有 `hub/clients` 能读客户端数据 | 9 |
| `packaging/openwrt/omniviewplus-agent-clients/Makefile`、`files/omniviewplus-clients.defaults` | C | 可选包：开关（默认关）与 `nlbwmon` 依赖 | 10 |
| `packaging/openwrt/omniviewplus-agent/files/omniviewplus.init`、`test/init_test.sh` | M | `start_service` 导出 `OVP_CLIENTS`；离线测试多两个用例 | 10 |
| `packaging/openwrt/luci-app-omniviewplus/htdocs/…/view/omniviewplus/settings.js`、`po/templates/omniviewplus.pot`、`po/zh_Hans/omniviewplus.po`、`tests/files.test.mjs` | M | 设置页里的开关与隐私说明（只在可选包装好时出现） | 10 |
| `packaging/openwrt/eslint.config.mjs` | M | 全局名加 `ui` | 10 |
| `packaging/openwrt/scripts/set-versions.sh`、`scripts/assemble-feed.sh` | M | 可选包随发布版本改版本号；与架构无关的包只发一份单包发布物 | 10 |
| `packaging/openwrt/tests/clients.sh`、`tests/rootfs-test.sh`、`.github/workflows/openwrt.yml` | C/M | 构建、lint 与 rootfs 安装检查 | 10 |
| `web/src/models/clients.ts`、`clients.test.ts` | C | 接口读取、标签页可见判定、曲线数据 | 11 |
| `web/src/components/deep/ClientsTab.vue`、`ClientsTab.test.ts` | C | 「客户端」标签页 | 11 |
| `web/src/models/capabilities.ts`、`components/deep/tabs.ts`、`i18n/en.json`、`zh-CN.json` | M | 登记标签页（往 `DEEP_TAB_COMPONENTS` 末尾追加一项，`visible` 用 `p2-06` 已有的 `device` 参数）与文案 | 11 |
| `site/guide/router-clients.md`、`site/zh/guide/router-clients.md`、`site/.vitepress/locales/en.ts`、`zh.ts`、`site/reference/*` | C/M | 文档 | 12 |
| `docs/verification/v0.5-clients.md` | C | 真机验证记录（内存、隐私） | 12 |

**F FreeBSD**

| 文件 | | 职责 | Task |
|---|---|---|---|
| `agent/config/config.go`、`config_test.go` | M | FreeBSD 的默认配置与状态路径 | 13 |
| `agent/state/machineid_freebsd.go`、`machineid_other.go`、`machineid_freebsd_test.go` | C/M | `kern.hostuuid` | 13 |
| `agent/collector/disk.go`、`diskio.go`、`agent/internal/nic/nic.go` 及测试 | M | FreeBSD 伪文件系统、整盘判定、虚拟网卡 | 13 |
| `agent/cmd/ovp-agent/service_unix.go`、`service_rcd.go`、`service_rcd_test.go` | M/C | rc.d 服务（`/usr/local/etc/rc.d/ovp_agent`） | 14 |
| `hub/update/repo.go`（`agentFileRe` 所在文件）、测试 | M | 发布物白名单接受 `freebsd` | 15 |
| `.goreleaser.yaml`、`scripts/bundleagent/main_test.go`、`.github/workflows/ci.yml`、`release.yml` | M | 构建、打包与计数 | 15 |
| `hub/installer/install.sh`、`hub/installer/installsh_freebsd_test.go` | M/C | 识别 FreeBSD | 16 |
| `.github/workflows/freebsd.yml` | C | FreeBSD 虚拟机中跑单元测试、`diagnose`、服务安装与端到端上线 | 17 |
| `site/guide/freebsd.md`、`site/guide/pfsense-opnsense.md` 及 `site/zh/` 对应页、侧栏 | C/M | 文档（pfSense/OPNsense 标注「未验证」） | 18 |

**G 更多语言**

| 文件 | | 职责 | Task |
|---|---|---|---|
| `scripts/i18n-check.mjs`、`scripts/i18n-check.test.mjs` | C | 键集合检查（必需语言失败、可选语言警告） | 19 |
| `.github/workflows/ci.yml`、`CONTRIBUTING.md` | M | `i18n` 任务；翻译指南 | 19 |
| `site/scripts/zh-tw.mjs`、`zh-tw.test.mjs`、`gen-zh-tw.mjs`、`site/package.json` | C/M | OpenCC 转换与生成命令 | 20 |
| `web/src/i18n/zh-TW.json`、`zh-TW.overrides.json`、`mobile/src/i18n/zh-TW.json`、`zh-TW.overrides.json` | C | 生成的繁体语言包与人工覆盖 | 20 |
| `hub/api`（`validLocale` 所在文件）、`proto/openapi.yaml`、测试、`web/src/api/schema.d.ts`（生成） | M | 接受 `zh-TW`、`ja` | 21 |
| `web/src/i18n/index.ts`、`i18n.test.ts`、`en.json`、`zh-CN.json`（`lang.zhTW`、`lang.ja`）、`web/src/components/layout/AuthFrame.vue`、`web/src/views/SetupView.vue`、`web/src/views/AccountView.vue`、`web/src/api/schema.d.ts`（生成） | M | 注册语言、浏览器语言识别、三处语言选择 | 22 |
| `web/src/i18n/ja.json` | C | 日语（Task 22 先建 `{}`，Task 23 起草） | 22、23 |
| `mobile/src/i18n/index.ts`、`ja.json`、`__tests__/*`、`mobile/src/stores/prefs.ts`、`mobile/app.config.ts` | M/C | App 语言 | 24 |
| `site/.vitepress/config.ts`、`locales/zh-tw.ts`、`locales/ja.ts`、`theme/i18n.ts`、`scripts/check-docs.mjs`、`.gitignore` | M/C | 官网语言、繁体页面生成、结构检查 | 25 |
| `site/ja/**`（6 页） | C | 日语核心页面 | 26 |

---

### Task 0: 复核前提

**Files:** 无改动（只记录结论）。

**Interfaces:**
- Consumes: 前述各计划的产出。
- Produces: 一份「已核对 / 有出入」记录（写在本计划执行记录或 PR 描述里）。有任何一项与下表不符，**停下**，先对照实际代码修正本计划中对应任务的代码，再继续。

- [ ] **Step 1: E 清单**

| # | 依赖 | 命令 | 期望 |
|---|---|---|---|
| E1 | 采集器接口 | `grep -n "type Collector interface" -A 10 agent/collector/collector.go` | `Name() string`、`Unsupported() []string`、`Collect(ctx context.Context, elapsed time.Duration, out []Sample) ([]Sample, error)`；`Sample{Metric, Label string; Value float64}` |
| E2 | 深度采集公共设施 | `grep -n "type Snapshotter interface\|type DeepOptions struct\|type deepBase struct\|func (b \*deepBase) opts\|type refresher struct\|func (r \*refresher) kick\|type unsupportedOnly struct" agent/collector/deep.go` | 七处都在；`refresher` 有字段 `interval time.Duration`，`kick(clk clock.Clock, inline bool, fn func(ctx context.Context))`；`DeepOptions` 有 `Runner execx.Runner`、`Clock clock.Clock`、`Inline bool` |
| E3 | `execx` | `grep -n "var ErrNotFound\|type Result struct\|type Runner interface" -A 4 agent/execx/execx.go`；`grep -n "func (f \*Fake) Set\|func New() \*Fake\|func (f \*Fake) Count" agent/execx/execxtest/fake.go` | `Result{Stdout []byte; ExitCode int; Truncated bool}`；`Runner.Run(ctx, name, args...)`；假实现 `Set(cmdline, stdout string, exitCode int)`，命令行键是 `"nlbw -c json -g mac"` 这种空格拼接 |
| E4 | 能力与快照种类 | `grep -n "var Kinds\|func ForSnapshot\|KindServices" proto/capability/capability.go`；`grep -n "func TestForSnapshotAndHas" -A 16 proto/capability/capability_test.go` | `var Kinds = []string{KindContainers, KindSmart, KindPools, KindServices}`；记下 `TestForSnapshotAndHas` 的现有内容，Task 1 会整体替换它 |
| E5 | 快照校验 | `grep -n "func SnapshotKind\|func Snapshot(" -A 8 proto/validate/p2.go` | `SnapshotKind` 遍历 `capability.Kinds`；`Snapshot` 要求 JSON 对象 |
| E6 | 测试夹具辅助 | `grep -n "func fixture\|func testClock\|func sampleValue\|func hasSample" agent/collector/*_test.go` | 四个都在 `agent/collector` 的测试文件里（`deep_test.go`）；记下 `sampleValue`、`hasSample` 的签名 |
| E7 | 采集端装配 | `grep -n "setupDeep(" agent/cmd/ovp-agent/*.go` | 至少两处（`run` 与 `diagnose`）；Task 4 在每一处之后加一行 |
| E8 | 采集端配置 | `grep -n "ContainerLogs\|container-logs\|OVP_CONTAINER_LOGS" agent/config/config.go` | 布尔项 `container_logs` 的四处写法（结构体字段、`newFlags`、环境变量、命令行）都在；Task 4 照抄 |
| E9 | 采集端本机导出 | `grep -n "^func Write" -A 30 agent/metricsexport/metricsexport.go` | 与 `p2-05` Task 9 一致（`items[i] = item{name: promtext.MetricName(s.Metric), s: s}` 的循环） |
| E10 | 存储读取函数 | `grep -n "func (s \*Store) LatestByDevice\|func (s \*Store) LatestValue\|func (s \*Store) LatestLabels\|func (s \*Store) QueryRange\|func (s \*Store) LatestAll\|func (s \*Store) GetInventory\|func (s \*Store) GetSnapshot\|func (s \*Store) ForgetDevice" hub/store/*.go` | 八个函数各一处；记下各自所在文件名（Task 5 替换它们）；`GetInventory` 的 SQL 是 `SELECT kind, json, updated_at FROM device_inventory WHERE device_id = ? ORDER BY kind` |
| E11 | 序列缓存 | `grep -n "cache map\[int64\]map\[seriesKey\]\*seriesEntry\|type seriesKey struct\|type seriesEntry struct" -A 3 hub/store/batch.go` | `s.b.cmu`（`sync.RWMutex`）保护 `s.b.cache`；`seriesKey{metric, label string}`；`seriesEntry{id, ts int64; value float64}` |
| E12 | 迁移 | `ls hub/store/migrations/` 与 `grep -rn "CHECK (kind IN ('hardware','netinfo','containers','smart','pools','services'))" hub/store/migrations/` | 记下最大编号 N−1（迁移 C 用 N）；CHECK 只在 `0002_v02.sql` 出现一次（之后没有别的迁移重建过 `device_inventory`；若有，以最新那次的列定义为准） |
| E13 | 删除触发器 | `grep -n "CREATE TRIGGER series_delete_samples" -A 5 hub/store/migrations/0001_*.sql` | 删除 `series` 行时删除其三张样本表的数据 |
| E14 | 服务端配置 | `grep -n "type Retention struct\|retention.alerts\|func (c \*Config) validate\|Retention: Retention{" hub/config/config.go`；`grep -n "want := Retention{" hub/config/config_test.go` | 与 `p1-03` Task 1 一致 |
| E15 | 维护保留期 | `grep -n "func (r \*Runner) retention\|RetentionAudit\s*time.Duration\|RetentionRaw:" hub/maintenance/*.go hub/cmd/ovp-hub/serve.go` | `Runner.retention(ctx, now)`；`Options` 有 `RetentionRaw … RetentionAudit`；`serve.go` 里有 `RetentionRaw: cfg.Retention.Raw,` |
| E16 | 快照路由 | `grep -n "func (s \*Service) getSnapshot" -A 20 hub/deep/snapshots.go` | 与本计划 Task 7 Step 3 「原文」一致 |
| E17 | SSE 桥 | `grep -n "func (b \*Bridge) OnReport" -A 8 hub/stream/bridge.go` | 循环 `for _, s := range samples { ev.Samples = append(ev.Samples, SampleEvent{…}) }` |
| E18 | 规则校验 | `grep -n "func (e \*Engine) buildRule" hub/alert/*.go`；`grep -n "switch r.Kind {" hub/alert/routes_rules.go` | `buildRule` 内有 `switch r.Kind {`，同文件有 `badRequest(` 辅助函数 |
| E19 | 看板校验 | `grep -n "func checkSeries" -A 10 hub/dashboard/layout.go` | 与 `p2-04` Task 9 一致 |
| E20 | Prometheus 导出 | `grep -n "func New(o Options)\|type Options struct\|func (e \*Exporter) Export" -A 4 hub/promexport/promexport.go` | `Options{Store, Clock, Online}` |
| E21 | 状态页测试夹具 | `grep -n "func publicEnv\|func publicResponses\|func assertNoLeak\|fxDeviceID\s*=\|func (p \*Public) Invalidate" hub/statuspage/*.go` | 都在（`publicEnv(t, published bool, domain string) (*hubtest.Env, *Public)`） |
| E22 | 装配标记 | `grep -n "// wire:api\|// wire:alert\|maintenance.Options{" hub/cmd/ovp-hub/serve.go` | 都在 |
| E23 | 网页标签页（`p2-06` Task 6，`p3-01` Task 12 与 `p5-01` Task 7 追加过项） | `grep -n "export const DEEP_TABS\|case 'traffic':\|export const CAP\|export function hasCap\|export type Device\b\|export type LatestValue" web/src/models/capabilities.ts`；`grep -n "export interface DeepTabEntry" -A 8 web/src/components/deep/tabs.ts`；`grep -n "DEEP_TAB_COMPONENTS" -A 12 web/src/components/deep/tabs.ts`；`grep -n "entry.visible" web/src/components/deep/DeviceDeepSection.vue` | `DEEP_TABS` 是 `as const` 数组，`deepTabState` 是无 `default` 的 `switch (tab)`；`hasCap(device, cap)`、`type Device`、`type LatestValue` 都从 `@/models/capabilities` 导出；`DeepTabEntry` 有 `visible?: (latest: LatestValue[], device: Device) => boolean`（`p2-06` Task 6）；`DeviceDeepSection.vue` 里恰好一处 `entry.visible(props.latest, props.device)`。记下 `DEEP_TABS` 与 `DEEP_TAB_COMPONENTS` 的当前完整内容（其他计划可能已追加 `traffic`、`router`、`journal`）。签名不是两个参数时停下，先按 `p2-06` Task 6 的现行版本更新，不要在本计划里改 |
| E24 | 网页公共件（`p1-06`） | `grep -n "export async function apiFetch" web/src/api/client.ts`；`grep -n "export function withQuery" web/src/api/query.ts`；`grep -n "export function rangeWindow\|export type RangeKey" web/src/models/metrics.ts`；`grep -n "export function formatBytes\|export function formatRate" web/src/utils/format.ts`；`grep -n "function atLeast\|function replaceUser" web/src/stores/auth.ts`；`grep -n "export function pushToast" web/src/components/toast.ts`；`grep -n "export interface ChartSeries" web/src/charts/options.ts`；`grep -n "export function mountOptions" web/src/test/mount.ts`；`ls web/src/components/GlassCard.vue web/src/components/RangeSelect.vue web/src/components/MetricChart.vue` | 前八条各命中一处、三个组件都在（全部是 `p1-06` 的产物，见其接口摘要） |
| E25 | OpenWrt 采集端包（`p3-01` Task 13） | `grep -n "config_load omniviewplus\|config_get_bool enabled main enabled 0\|procd_set_param env\|^add_env()\|add_env OVP_LOG_LEVEL\|procd_set_param file /etc/config/omniviewplus\|procd_close_instance" packaging/openwrt/omniviewplus-agent/files/omniviewplus.init`；`grep -n "^reset()\|^tc=\"triggers\"\|procd_append_param() { procd_set_param" packaging/openwrt/omniviewplus-agent/test/init_test.sh` | 第一条七处各一次：`start_service` 用 `config_load` + `config_get`/`config_get_bool` 读 UCI，用一次 `procd_set_param env` 建表、其余经 `add_env`（内部是 `procd_append_param env`）追加；第二条三处各一次。与 `p3-01` Task 13 Step 1–2 的原文一致时，Task 10 Step 2 整体替换 `start_service` 与 `reset`；不一致时停下对照 |
| E26 | OpenWrt 工作流与打包脚本（`p3-02` Task 6、9、12） | `grep -n "PACKAGES: omniviewplus-agent luci-app-omniviewplus\|cp -R packaging/openwrt/omniviewplus-agent packaging/openwrt/luci-app-omniviewplus feed-src/\|luci-i18n-omniviewplus-zh-cn\*\|packaging/openwrt/tests/rootfs-test.sh$\|name: Install, connect, query and uninstall" .github/workflows/openwrt.yml`；`grep -n 'sh "$here/set-luci-version.sh" "$version"' packaging/openwrt/scripts/set-versions.sh`；`grep -n "luci-\*) asset=" packaging/openwrt/scripts/assemble-feed.sh`；`grep -n '^step "the hub lists the device"\|^step "uninstall"' packaging/openwrt/tests/rootfs-test.sh` | 各命中一次（`openwrt.yml` 五处：构建步骤的 `PACKAGES`、`prepare` 作业复制包目录的一行、`Check the output` 的 `ls` 行、`lint` 作业 shellcheck 列表里的 `rootfs-test.sh`、`e2e` 作业的步骤名）。Task 10 Step 5、6 按这些位置修改 |
| E27 | MCP（`p5-01` Task 9、12） | `ls hub/mcpserver 2>/dev/null && grep -rhn "s.d.Store\.[A-Za-z]*(" hub/mcpserver/*.go \| grep -v _test \| grep -o "Store\.[A-Za-z]*" \| sort -u`；`grep -n "func (s \*Store) MCPInventory" -A 6 hub/store/mcp.go` | 目录存在时第一条列出的方法不超出 `ListDevices`、`LatestValue`、`LatestLabels`、`LatestByDevice`、`QueryRange`、`MCPInventory`、`MCPAlerts`、`MCPProbes`、`AppendAudit`：前四个读指标的方法由 Task 5 改为排除客户端数据；`MCPAlerts`/`MCPProbes` 只读 `alerts`/`probes`（Task 7 禁止对 `client.*` 建规则）；`MCPInventory` 是直接查 `device_inventory` 的 SQL，`p5-01` 已让它只接受 `hardware`、`netinfo` 两种 kind（第二条能看到 `mcpInventoryKinds`），因而读不到 `clients` 快照。出现其他方法、或 `MCPInventory` 没有该白名单时停下，按「默认拒绝」补齐后再继续。目录不存在时记「MCP 未实现」，Task 9 的守护测试照样覆盖将来的代码 |

- [ ] **Step 2: F 清单**

| # | 依赖 | 命令 | 期望 |
|---|---|---|---|
| F1 | 默认路径 | `grep -n "func defaultPath\|func defaultStateDir" -A 10 agent/config/config.go` | 与 `p1-02` Task 1 一致（`switch goos` 有 `windows`、`darwin`、`default`） |
| F2 | 机器 ID | `head -5 agent/state/machineid_other.go` | 第一行 `//go:build !linux && !windows && !darwin` |
| F3 | 磁盘与网卡 | `grep -n "var pseudoFS" -A 9 agent/collector/disk.go`；`grep -n "^func init" -A 18 agent/collector/diskio.go`；`grep -n "var virtualPrefixes" -A 4 agent/internal/nic/nic.go` | 与 `p1-02` Task 4–6 一致 |
| F4 | 服务安装 | `grep -n "func (s \*system) manager\|func binaryPath\|dedicatedUser := \|if mgr != mgrSystemd && mgr != mgrOpenRC\|func (s \*system) ensureUser\|func (s \*system) uninstall\|mgrLaunchd\s*=" agent/cmd/ovp-agent/service_unix.go` | 都在；`install` 里的 `switch mgr {` 以 `case mgrLaunchd:` 结尾；`removeBinary` 已被 `p3-04` 改为带包管理器标记的版本（Task 14 只替换它的第一行条件） |
| F5 | 安装测试装配 | `grep -n "func fakeSystem\|func testConfig\|func wantLines\|func wantCmds\|func readFile\|const testExe" agent/cmd/ovp-agent/service_unix_test.go` | 都在 |
| F6 | 发布物白名单 | `grep -rn "var agentFileRe" hub/update/` | `(linux|windows|darwin)` |
| F7 | GoReleaser | `grep -n "id: agent$\|ids:\|bundleagent add\|homebrew_casks\|scoops\|winget" .goreleaser.yaml` | agent 构建与归档、`p3-04` 追加的三个发布段都只引用 `ids: [agent]` |
| F8 | CI 计数 | `grep -n "eq 11\|eq 17\|eq 6\|-eq 4" .github/workflows/ci.yml .github/workflows/release.yml` | `snapshot` 任务与 `release.yml` 中的数字与 `p1-07`、`p3-04` 一致 |
| F9 | 交叉编译任务 | `grep -n "for t in linux/amd64 linux/arm64 linux/arm linux/386" .github/workflows/ci.yml` | 一处（`cross-compile` 任务） |
| F10 | install.sh | `grep -n "^detect_os\|^detect_arch\|^detect_init\|^fetch()\|^sha256_of()" hub/installer/install.sh` | 五个函数都在 |
| F11 | install.sh 测试 | `grep -n "func runInstallSh\|func render\|var installSh\|func fakeHub\|const fakeAgentSh" hub/installer/*.go` | 都在；记下 `installSh` 与 `render` 的确切名字 |
| F12 | 端到端 | `grep -n "func TestEnrollReportAndReEnroll" internal/e2e/*.go` | 存在 |
| F13 | 官网侧栏 | `grep -n "Install with the script\|脚本安装" site/.vitepress/locales/en.ts site/.vitepress/locales/zh.ts` | 各一处 |

- [ ] **Step 3: G 清单**

| # | 依赖 | 命令 | 期望 |
|---|---|---|---|
| G1 | 网页语言包（`p1-06` Task 5） | `ls web/src/i18n/`；`grep -n "export const LOCALES\|export const LOCALE_LABEL_KEYS\|export function pickLocale\|export function createAppI18n\|export const i18n\|export function setLocale\|export function currentLocale\|export function translate\|export function hasMessage\|export function browserLanguages" web/src/i18n/index.ts`；`grep -n '"zhCN": "简体中文"' web/src/i18n/en.json web/src/i18n/zh-CN.json` | 有 `index.ts`、`en.json`、`zh-CN.json`、`i18n.test.ts`、`no-cjk.test.ts`、`dynamic-keys.test.ts`；`index.ts` 十个导出各一处（`LOCALES = ['en', 'zh-CN'] as const`，`createI18n` 只在 `createAppI18n` 里调用一次）；两个语言包都有 `lang.zhCN` |
| G2 | 网页里写死两种语言的地方 | `grep -rn "=== 'zh-CN' ? 'zh-CN' : 'en'" web/src --include=*.vue`；`grep -n "LOCALE_LABEL_KEYS\['zh-CN'\]" web/src/views/AccountView.vue`；`grep -rn "createI18n(" web/src --include=*.ts --include=*.vue \| grep -v "\.test\."` | 第一条两处：`web/src/components/layout/AuthFrame.vue`（`lang` 的 getter）与 `web/src/views/SetupView.vue`（`auth.setup` 的 `locale`）；第二条一处（账户页 `<select>`）；第三条只有 `web/src/i18n/index.ts` 一处（第 2 期的 `mountOptions` 若自建实例，会多一处测试辅助文件，记下即可，Task 22 不改它）。多出的写死位置按 Task 22 同样的写法处理 |
| G3 | `App.vue` 的语言切换 | `grep -n "setLocale(pickLocale(" web/src/App.vue` | 一处（登录后按用户设置切换）；Task 22 改 `pickLocale` 本身，这里不用动 |
| G4 | 服务端语言校验 | `grep -rn "func validLocale\|locale must be" hub/api/` | `validLocale` 一处，错误文案两处（`setup`、`PATCH /me`） |
| G5 | OpenAPI 语言枚举 | `grep -n "enum: \[\"\", en, zh-CN\]\|Empty (follow the browser)" proto/openapi.yaml` | 两处枚举（`SetupRequest`、`PatchMeRequest`）与一处说明 |
| G6 | App 语言 | `grep -n "export type Language\|export const LANGUAGES\|export function detectLanguage\|export function resolveLanguage\|export function initI18n\|export async function applyLanguage\|initAsync: false" mobile/src/i18n/index.ts`；`grep -n "export type LanguagePref" mobile/src/stores/prefs.ts`；`grep -n "expo-localization" mobile/app.config.ts` | 与 `p4-02` Task 8 及其「给后续 App 计划的接口摘要」一致（`Language = 'zh-CN' \| 'en'`、`LANGUAGES = ['zh-CN', 'en']`、`LanguagePref = 'system' \| 'zh-CN' \| 'en'`，`initI18n` 用 `initAsync: false`）；记下 `app.config.ts` 中 `supportedLocales` 出现的次数 |
| G7 | App 测试 | `ls mobile/src/i18n/__tests__/` | `parity.test.ts`、`i18n.test.ts`、`sources.test.ts` |
| G8 | 官网 | `grep -n "locales: {" -A 3 site/.vitepress/config.ts`；`grep -n "\"build\"\|\"dev\"\|\"check\"" site/package.json`；`grep -n "const en = new Set" -B 8 -A 4 site/scripts/check-docs.mjs` | 与 `p1-08` Task 5、6 一致 |
| G9 | CONTRIBUTING | `grep -n "^## \|^### Languages" CONTRIBUTING.md` | 有 `## Rules for changes`、`### Languages`、`## License` |
| G10 | CI | `grep -n "^  [a-z-]*:$" .github/workflows/ci.yml` | 记下现有任务名；没有名为 `i18n` 的任务 |
| G11 | 其他语言相关表（只记录） | `grep -rn "\"zh-CN\"" hub/ --include=*.go \| grep -v _test.go` | 记下 `hub/report`、推送中继等处的语言表；本计划不改它们，`zh-TW`、`ja` 用户收到英文（已知限制，见规格澄清 9） |
| G12 | 网页生成类型的新鲜度检查 | `grep -n '"gen:api"\|"check:api"' web/package.json` | 两个脚本都在（`p1-06` Task 2）；改了 `proto/openapi.yaml` 的任务（Task 8、21）要运行 `gen:api` 并提交 `web/src/api/schema.d.ts`，否则网页测试里的新鲜度检查失败 |

- [ ] **Step 4: 记录**

把三张表的结论写进执行记录。全部相符后再开始对应部分的第一个任务。

另加两项 E 检查（Task 7、8 的测试据此决定是否手动登记路由）：

| # | 依赖 | 命令 | 期望 |
|---|---|---|---|
| E28 | `hubtest` 已登记的模块路由 | `grep -n "RegisterRoutes" hub/hubtest/*.go` | 记录结果；本计划的测试用「先探测 404 再登记」的写法，两种情况都能工作 |
| E29 | `hub/deep` 构造函数 | `grep -n "^func New" hub/deep/deep.go` | `func New(st *store.Store, logs LogOpener, clk clock.Clock) *Service`；若 `p5-01` 改了参数，按实际签名改 Task 7、9 测试中的那一行 |
| E30 | 规则请求体字段 | `grep -n "type ruleInput struct" -A 20 hub/alert/routes_rules.go` | JSON 字段含 `name`、`scope_type`、`scope_value`、`kind`、`metric`、`label`、`op`、`threshold`、`duration_sec`、`severity`、`repeat_sec`、`channel_ids`、`enabled`；有出入时按实际字段改 Task 7 测试里的 `rule(...)` 字面量（解码拒绝未知字段） |

---

# 第一部分 E：路由器按设备流量

### Task 1: 指标名与快照种类（`proto/metrics`、`proto/capability`）

**Files:**
- Create: `proto/metrics/names_p5_clients.go`、`proto/metrics/names_p5_clients_test.go`
- Create: `proto/capability/p5_clients.go`、`proto/capability/p5_clients_test.go`
- Create: `proto/validate/p5_clients_test.go`
- Modify: `proto/capability/capability_test.go`（整体替换 `TestForSnapshotAndHas`）

**Interfaces:**
- Consumes: `capability.Kinds`（`var []string`）、`capability.ForSnapshot(kind string) string`、`capability.Has(list []string, c string) bool`、`capability.SnapshotContainers/SnapshotSmart/SnapshotPools/SnapshotServices`（`p2-01` Task 1）；`validate.SnapshotKind(kind string) bool`、`validate.Snapshot(s *ovpv1.Snapshot) error`（`p2-01` Task 2）。
- Produces:
  ```go
  // package metrics
  const (
      ClientRxBPS   = "client.rx_bps"
      ClientTxBPS   = "client.tx_bps"
      ClientRxTotal = "client.rx_total"
      ClientTxTotal = "client.tx_total"
      ClientPrefix        = "client."
      MaxClientsPerDevice = 64
  )
  func ClientNames() []string        // the four names, in the order above
  func IsClient(name string) bool    // strings.HasPrefix(name, ClientPrefix)

  // package capability
  const (
      KindClients     = "clients"
      SnapshotClients = "snapshot.clients"
  )
  // Kinds gains "clients" (appended in init, after the four phase-2 kinds)
  ```

- [ ] **Step 1: 写失败的测试**

创建 `proto/metrics/names_p5_clients_test.go`：

```go
package metrics

import "testing"

func TestClientNames(t *testing.T) {
	want := []string{"client.rx_bps", "client.tx_bps", "client.rx_total", "client.tx_total"}
	got := ClientNames()
	if len(got) != len(want) {
		t.Fatalf("ClientNames() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("ClientNames()[%d] = %q, want %q", i, got[i], want[i])
		}
		if !IsClient(got[i]) {
			t.Errorf("IsClient(%q) = false", got[i])
		}
	}
	for _, n := range []string{"cpu.usage", "net.rx_bps", "container.rx_bps", "clients", "client", ""} {
		if IsClient(n) {
			t.Errorf("IsClient(%q) = true", n)
		}
	}
	if MaxClientsPerDevice != 64 {
		t.Errorf("MaxClientsPerDevice = %d, want 64 (phase 5 spec, section 6)", MaxClientsPerDevice)
	}
}
```

创建 `proto/capability/p5_clients_test.go`：

```go
package capability

import "testing"

func TestClientsKind(t *testing.T) {
	if KindClients != "clients" || SnapshotClients != "snapshot.clients" {
		t.Fatalf("constants = %q, %q", KindClients, SnapshotClients)
	}
	if ForSnapshot(KindClients) != SnapshotClients {
		t.Errorf("ForSnapshot(%q) = %q", KindClients, ForSnapshot(KindClients))
	}
	n := 0
	for _, k := range Kinds {
		if k == KindClients {
			n++
		}
	}
	if n != 1 {
		t.Errorf("Kinds = %v; want exactly one %q", Kinds, KindClients)
	}
}
```

创建 `proto/validate/p5_clients_test.go`：

```go
package validate

import (
	"testing"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func TestClientsSnapshotIsAccepted(t *testing.T) {
	if !SnapshotKind("clients") {
		t.Fatal(`SnapshotKind("clients") = false`)
	}
	s := &ovpv1.Snapshot{Kind: "clients", Json: []byte(`{"clients":[{"mac":"a4:83:e7:12:34:56","ip":"192.168.1.23","hostname":"alice-iphone"}],"total":1}`)}
	if err := Snapshot(s); err != nil {
		t.Fatalf("Snapshot(clients) = %v", err)
	}
	if err := Snapshot(&ovpv1.Snapshot{Kind: "clients", Json: []byte(`[]`)}); err == nil {
		t.Error("a clients snapshot that is not a JSON object was accepted")
	}
}
```

把 `proto/capability/capability_test.go` 中的 `TestForSnapshotAndHas` 整个替换为（快照种类由四种变为五种）：

```go
func TestForSnapshotAndHas(t *testing.T) {
	want := []string{SnapshotContainers, SnapshotSmart, SnapshotPools, SnapshotServices, SnapshotClients}
	if len(Kinds) != len(want) {
		t.Fatalf("Kinds = %v, want %d kinds", Kinds, len(want))
	}
	for i, k := range Kinds {
		if got := ForSnapshot(k); got != want[i] {
			t.Errorf("ForSnapshot(%q) = %q, want %q", k, got, want[i])
		}
	}
	if !Has([]string{ProbeICMP, SnapshotSmart}, SnapshotSmart) {
		t.Error("Has did not find a present capability")
	}
	if Has(nil, SnapshotSmart) || Has([]string{ProbeICMP}, SnapshotSmart) {
		t.Error("Has found a missing capability")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./proto/metrics/ ./proto/capability/ ./proto/validate/`
Expected: 编译失败，`undefined: ClientNames`、`undefined: KindClients`、`undefined: SnapshotClients`。

- [ ] **Step 3: 实现**

创建 `proto/metrics/names_p5_clients.go`：

```go
package metrics

import "strings"

// Per-client traffic of OpenWrt routers (phase 5, item E). The label is the
// client's MAC address in lower case. These are the only metrics in the
// project that identify devices on the user's LAN: the hub never returns
// them through its generic endpoints, only through hub/clients to operators
// and above.
const (
	ClientRxBPS   = "client.rx_bps"   // bytes/second received by the client (download)
	ClientTxBPS   = "client.tx_bps"   // bytes/second sent by the client (upload)
	ClientRxTotal = "client.rx_total" // bytes received in the current nlbwmon accounting period
	ClientTxTotal = "client.tx_total" // bytes sent in the current nlbwmon accounting period

	ClientPrefix        = "client."
	MaxClientsPerDevice = 64 // clients reported per router, by traffic
)

// ClientNames returns the four per-client metric names.
func ClientNames() []string {
	return []string{ClientRxBPS, ClientTxBPS, ClientRxTotal, ClientTxTotal}
}

// IsClient reports whether name is a per-client metric.
func IsClient(name string) bool { return strings.HasPrefix(name, ClientPrefix) }
```

创建 `proto/capability/p5_clients.go`：

```go
package capability

// Per-client traffic snapshot of OpenWrt routers (phase 5, item E).
const (
	KindClients     = "clients"
	SnapshotClients = "snapshot.clients"
)

func init() { Kinds = append(Kinds, KindClients) }
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./proto/...`
Expected: 全部 `ok`。

- [ ] **Step 5: 提交**

```bash
git add proto/metrics/names_p5_clients.go proto/metrics/names_p5_clients_test.go proto/capability/p5_clients.go proto/capability/p5_clients_test.go proto/capability/capability_test.go proto/validate/p5_clients_test.go
git commit -m "feat(proto): add per-client router metrics and the clients snapshot kind"
```

---

### Task 2: 解析 `nlbw` 输出与 dnsmasq 租约

**Files:**
- Create: `agent/collector/clients_parse.go`、`agent/collector/clients_parse_test.go`
- Create: `agent/collector/testdata/nlbw/t0.json`、`t1.json`、`reset.json`、`reordered.json`、`agent/collector/testdata/dhcp.leases`

**Interfaces:**
- Consumes: `validate.CleanString(s string, max int) string`（第 1 期）；测试辅助 `fixture(t *testing.T, name string) string`（`p2-01` Task 4，读 `testdata/<name>`）。
- Produces（包 `collector`，未导出，供 Task 3 使用）：
  ```go
  type nlbwClient struct {
      MAC     string // lower case, "aa:bb:cc:dd:ee:ff"
      RxBytes uint64 // received by the client in the current accounting period
      TxBytes uint64
  }
  func parseNlbw(b []byte) ([]nlbwClient, error)          // rows in output order; zero/invalid MACs skipped; duplicates summed
  type dhcpLease struct{ IP, Hostname string }
  func parseDHCPLeases(r io.Reader) map[string]dhcpLease   // keyed by normalized MAC; IPv4 leases only
  func readDHCPLeases(path string) map[string]dhcpLease    // empty map when the file cannot be read
  func normalizeMAC(s string) (string, bool)
  const maxLeasesBytes = 1 << 20
  ```

格式依据：`nlbw -c json -g mac` 输出 `{"columns":["mac","conns","rx_bytes","rx_pkts","tx_bytes","tx_pkts"],"data":[[…],…]}`（nlbwmon `client.c` 的 `handle_json`；列顺序由字段表决定，解析时仍按列名定位，不依赖位置）。租约文件每行 `<到期> <MAC> <IP> <主机名|*> <client-id|*>`，IPv6 段以 `duid` 行开头，其后第二列是 IAID 而不是 MAC（dnsmasq `lease.c`）。

- [ ] **Step 1: 写夹具**

创建 `agent/collector/testdata/nlbw/t0.json`（第一次读取；最后一行是 nlbwmon 查不到 MAC 时的全零地址，必须被跳过）：

```json
{"columns":["mac","conns","rx_bytes","rx_pkts","tx_bytes","tx_pkts"],"data":[["a4:83:e7:12:34:56",152,734003200,512345,52428800,210000],["3c:22:fb:aa:bb:01",37,125829120,98000,10485760,41000],["b8:27:eb:01:02:03",12,1048576,900,524288,700],["00:00:00:00:00:00",3,4096,4,2048,3]]}
```

创建 `agent/collector/testdata/nlbw/t1.json`（60 秒后：`a4…` 下载 60 000 000、上传 6 000 000 字节；`3c…` 下载 6 000 000、上传 600 000，且这一次以大写输出；`b8…` 没有流量；新出现 `f0…`）：

```json
{"columns":["mac","conns","rx_bytes","rx_pkts","tx_bytes","tx_pkts"],"data":[["a4:83:e7:12:34:56",160,794003200,560000,58428800,230000],["3C:22:FB:AA:BB:01",40,131829120,103000,11085760,43000],["b8:27:eb:01:02:03",12,1048576,900,524288,700],["f0:18:98:44:55:66",5,2000000,1800,1000000,900]]}
```

创建 `agent/collector/testdata/nlbw/reset.json`（又过 60 秒：记账周期切换，`a4…` 的计数从零重新开始；`3c…` 照常增长）：

```json
{"columns":["mac","conns","rx_bytes","rx_pkts","tx_bytes","tx_pkts"],"data":[["a4:83:e7:12:34:56",4,1000,10,500,6],["3c:22:fb:aa:bb:01",41,137829120,108000,11685760,45000]]}
```

创建 `agent/collector/testdata/nlbw/reordered.json`（同样的数据换一种列顺序，并含一个重复的 MAC 行，用来确认按列名解析、重复行相加）：

```json
{"columns":["conns","tx_bytes","mac","rx_bytes","tx_pkts","rx_pkts"],"data":[[1,100,"a4:83:e7:12:34:56",1000,1,1],[2,50,"a4:83:e7:12:34:56",500,1,1],[3,7,"not-a-mac",9,1,1]]}
```

创建 `agent/collector/testdata/dhcp.leases`（三条 IPv4 租约，其中一条主机名为 `*`；随后是 IPv6 段）：

```text
1767225600 a4:83:e7:12:34:56 192.168.1.23 Alice-iPhone 01:a4:83:e7:12:34:56
1767225600 3c:22:fb:aa:bb:01 192.168.1.40 * 01:3c:22:fb:aa:bb:01
1767229200 b8:27:eb:01:02:03 192.168.1.50 raspberrypi *
duid 00:01:00:01:2c:5f:1a:0b:3c:22:fb:aa:bb:01
1767225600 2343781 fd00::1:23 Alice-iPhone 00:04:aa:bb:cc:dd
```

- [ ] **Step 2: 写失败的测试**

创建 `agent/collector/clients_parse_test.go`：

```go
package collector

import (
	"strings"
	"testing"
)

func TestParseNlbwGroupedByMAC(t *testing.T) {
	rows, err := parseNlbw([]byte(fixture(t, "nlbw/t0.json")))
	if err != nil {
		t.Fatal(err)
	}
	want := []nlbwClient{
		{MAC: "a4:83:e7:12:34:56", RxBytes: 734003200, TxBytes: 52428800},
		{MAC: "3c:22:fb:aa:bb:01", RxBytes: 125829120, TxBytes: 10485760},
		{MAC: "b8:27:eb:01:02:03", RxBytes: 1048576, TxBytes: 524288},
	}
	if len(rows) != len(want) {
		t.Fatalf("rows = %+v, want %+v (the all-zero MAC must be skipped)", rows, want)
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Errorf("row %d = %+v, want %+v", i, rows[i], want[i])
		}
	}
}

func TestParseNlbwNormalizesMACs(t *testing.T) {
	rows, err := parseNlbw([]byte(fixture(t, "nlbw/t1.json")))
	if err != nil {
		t.Fatal(err)
	}
	if rows[1].MAC != "3c:22:fb:aa:bb:01" {
		t.Errorf("MAC = %q, want lower case", rows[1].MAC)
	}
}

func TestParseNlbwUsesColumnNamesAndSumsDuplicates(t *testing.T) {
	rows, err := parseNlbw([]byte(fixture(t, "nlbw/reordered.json")))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0] != (nlbwClient{MAC: "a4:83:e7:12:34:56", RxBytes: 1500, TxBytes: 150}) {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestParseNlbwErrors(t *testing.T) {
	for name, in := range map[string]string{
		"not json":       `nlbw: Unable to connect to ubus`,
		"missing column": `{"columns":["mac","conns"],"data":[]}`,
	} {
		if _, err := parseNlbw([]byte(in)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	rows, err := parseNlbw([]byte(`{"columns":["mac","rx_bytes","tx_bytes"],"data":[]}`))
	if err != nil || len(rows) != 0 {
		t.Errorf("empty data = %v, %v", rows, err)
	}
}

func TestParseDHCPLeases(t *testing.T) {
	got := parseDHCPLeases(strings.NewReader(fixture(t, "dhcp.leases")))
	want := map[string]dhcpLease{
		"a4:83:e7:12:34:56": {IP: "192.168.1.23", Hostname: "Alice-iPhone"},
		"3c:22:fb:aa:bb:01": {IP: "192.168.1.40", Hostname: ""},
		"b8:27:eb:01:02:03": {IP: "192.168.1.50", Hostname: "raspberrypi"},
	}
	if len(got) != len(want) {
		t.Fatalf("leases = %+v (IPv6 and duid lines must be skipped)", got)
	}
	for mac, l := range want {
		if got[mac] != l {
			t.Errorf("lease %s = %+v, want %+v", mac, got[mac], l)
		}
	}
	if len(readDHCPLeases("testdata/does-not-exist")) != 0 {
		t.Error("a missing lease file must give an empty map")
	}
}

func TestNormalizeMAC(t *testing.T) {
	for in, want := range map[string]string{
		"A4:83:E7:12:34:56": "a4:83:e7:12:34:56",
		"a4-83-e7-12-34-56": "a4:83:e7:12:34:56",
	} {
		if got, ok := normalizeMAC(in); !ok || got != want {
			t.Errorf("normalizeMAC(%q) = %q, %v", in, got, ok)
		}
	}
	for _, bad := range []string{"", "00:00:00:00:00:00", "2343781", "01:02:03:04:05:06:07:08", "zz:83:e7:12:34:56"} {
		if _, ok := normalizeMAC(bad); ok {
			t.Errorf("normalizeMAC(%q) accepted a bad address", bad)
		}
	}
}
```

- [ ] **Step 3: 运行测试确认失败**

Run: `go test ./agent/collector/ -run 'Nlbw|DHCP|NormalizeMAC'`
Expected: 编译失败，`undefined: parseNlbw`、`undefined: nlbwClient`、`undefined: parseDHCPLeases`。

- [ ] **Step 4: 实现**

创建 `agent/collector/clients_parse.go`：

```go
package collector

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"strconv"
	"strings"

	"github.com/tsix2019/omniviewplus/proto/validate"
)

const (
	maxLeasesBytes  = 1 << 20
	maxHostnameLen  = 63
	maxExactCounter = 1 << 53 // larger float64 values are not exact integers
)

// nlbwClient is one row of "nlbw -c json -g mac".
type nlbwClient struct {
	MAC     string
	RxBytes uint64
	TxBytes uint64
}

// parseNlbw reads the JSON written by "nlbw -c json -g mac":
// {"columns":["mac","conns","rx_bytes","rx_pkts","tx_bytes","tx_pkts"],"data":[[...],...]}.
// Columns are located by name. Rows with an unusable MAC (including the
// all-zero address nlbwmon uses when it cannot resolve one) are skipped and
// repeated MACs are summed.
func parseNlbw(b []byte) ([]nlbwClient, error) {
	var doc struct {
		Columns []string            `json:"columns"`
		Data    [][]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("nlbw: %w", err)
	}
	col := map[string]int{}
	for i, c := range doc.Columns {
		col[c] = i
	}
	mi, okM := col["mac"]
	ri, okR := col["rx_bytes"]
	ti, okT := col["tx_bytes"]
	if !okM || !okR || !okT {
		return nil, errors.New("nlbw: output lacks the mac, rx_bytes or tx_bytes column")
	}
	byMAC := map[string]*nlbwClient{}
	var order []string
	for _, row := range doc.Data {
		if len(row) != len(doc.Columns) {
			continue
		}
		var raw string
		if json.Unmarshal(row[mi], &raw) != nil {
			continue
		}
		mac, ok := normalizeMAC(raw)
		if !ok {
			continue
		}
		rx, okRx := nlbwCount(row[ri])
		tx, okTx := nlbwCount(row[ti])
		if !okRx || !okTx {
			continue
		}
		c := byMAC[mac]
		if c == nil {
			c = &nlbwClient{MAC: mac}
			byMAC[mac] = c
			order = append(order, mac)
		}
		c.RxBytes += rx
		c.TxBytes += tx
	}
	out := make([]nlbwClient, 0, len(order))
	for _, m := range order {
		out = append(out, *byMAC[m])
	}
	return out, nil
}

// nlbwCount reads a non-negative byte counter.
func nlbwCount(raw json.RawMessage) (uint64, bool) {
	s := string(bytes.TrimSpace(raw))
	if v, err := strconv.ParseUint(s, 10, 64); err == nil {
		return v, true
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || f < 0 || f > maxExactCounter {
		return 0, false
	}
	return uint64(f), true
}

// normalizeMAC returns an Ethernet address as "aa:bb:cc:dd:ee:ff". The
// all-zero address is rejected.
func normalizeMAC(s string) (string, bool) {
	hw, err := net.ParseMAC(strings.TrimSpace(s))
	if err != nil || len(hw) != 6 {
		return "", false
	}
	if bytes.Equal(hw, make(net.HardwareAddr, 6)) {
		return "", false
	}
	return hw.String(), true
}

// dhcpLease is what the dnsmasq lease file says about one client.
type dhcpLease struct {
	IP       string
	Hostname string
}

// parseDHCPLeases reads a dnsmasq lease file. IPv4 lines are
// "<expiry> <mac> <ip> <hostname|*> <client-id|*>"; the IPv6 section starts
// with a "duid" line and its lines carry an IAID instead of a MAC, so they
// fail the MAC check and are skipped.
func parseDHCPLeases(r io.Reader) map[string]dhcpLease {
	out := map[string]dhcpLease{}
	sc := bufio.NewScanner(io.LimitReader(r, maxLeasesBytes))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 4 || f[0] == "duid" {
			continue
		}
		mac, ok := normalizeMAC(f[1])
		if !ok {
			continue
		}
		ip := net.ParseIP(f[2])
		if ip == nil || ip.To4() == nil {
			continue
		}
		host := f[3]
		if host == "*" {
			host = ""
		}
		out[mac] = dhcpLease{IP: ip.String(), Hostname: validate.CleanString(host, maxHostnameLen)}
	}
	return out
}

// readDHCPLeases parses the lease file at path; an unreadable file gives an
// empty map (the router may not run dnsmasq).
func readDHCPLeases(path string) map[string]dhcpLease {
	f, err := os.Open(path)
	if err != nil {
		return map[string]dhcpLease{}
	}
	defer f.Close()
	return parseDHCPLeases(f)
}
```

- [ ] **Step 5: 运行测试确认通过**

Run: `go test ./agent/collector/ -run 'Nlbw|DHCP|NormalizeMAC' -v`
Expected: 五个测试 `PASS`。

- [ ] **Step 6: 提交**

```bash
git add agent/collector/clients_parse.go agent/collector/clients_parse_test.go agent/collector/testdata/nlbw agent/collector/testdata/dhcp.leases
git commit -m "feat(agent): parse nlbw per-MAC output and dnsmasq leases"
```

---

### Task 3: `clients` 采集器

**Files:**
- Create: `agent/collector/clients.go`、`agent/collector/clients_test.go`
- Create: `agent/collector/register_clients_linux.go`、`agent/collector/stub_clients.go`

**Interfaces:**
- Consumes: Task 1 的 `metrics.Client*`、`metrics.ClientNames()`、`metrics.MaxClientsPerDevice`、`capability.KindClients`；Task 2 的 `parseNlbw`、`readDHCPLeases`、`dhcpLease`；`p2-01` Task 4 的 `deepBase`（字段 `preset *DeepOptions`，方法 `opts() DeepOptions`）、`refresher{interval}` 与 `kick(clk, inline, fn)`、`unsupportedOnly{name, metrics}`、`Snapshotter`；`execx.ErrNotFound`、`execxtest.New/Set/SetMissing/Count`；`Register(c Collector)`。
- Produces:
  ```go
  // package collector
  type ClientsOptions struct {
      Enabled    bool   // OVP_CLIENTS (default false)
      LeasesFile string // OVP_CLIENTS_LEASES; "" means DefaultLeasesFile
  }
  const DefaultLeasesFile = "/tmp/dhcp.leases"
  func SetClientsOptions(o ClientsOptions)        // call before the first collector call, like SetDeepOptions
  func CurrentClientsOptions() ClientsOptions     // LeasesFile already defaulted
  // collector name "clients": Linux registers the real collector (also in ovp_lite builds);
  // other platforms register unsupportedOnly{name: "clients", metrics: metrics.ClientNames()}
  ```
  行为约定（Task 4、9、12 依赖）：
  - `nlbw` 不在 `PATH` 中：`Unsupported()` 返回四个指标名，不采集、不声明快照能力。
  - `nlbw` 存在但 `Enabled` 为假：`Unsupported()` 为空、不执行任何命令、不声明快照能力（默认关闭）。
  - 开启时每 60 秒执行一次 `nlbw -c json -g mac`；每次读取的样本只随**下一次** `Collect` 上报一次（加速上报期间不会每秒重复发送 256 个样本）。
  - 首次见到某个客户端只报累计量；与上次相比任一计数变小（记账周期切换、nlbwmon 从旧数据库恢复）时本轮不报该客户端的速率，并以新值为基线。
  - 按本轮速率之和降序（相同时按累计量之和降序、再按 MAC 升序）取前 64 个客户端上报；内存中最多跟踪 4096 个客户端的上次计数。
  - 快照 JSON：`{"clients":[{"mac":"…","ip":"…","hostname":"…"}],"total":<本轮客户端总数>}`，顺序与上报顺序相同，只含被上报的客户端。

- [ ] **Step 1: 写失败的测试**

创建 `agent/collector/clients_test.go`：

```go
package collector

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/execx/execxtest"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/capability"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

const nlbwCmd = "nlbw -c json -g mac"

func newTestClients(r *execxtest.Fake, clk clock.Clock, enabled bool) *clientsCollector {
	c := newClients()
	c.preset = &DeepOptions{Runner: r, Clock: clk, Inline: true}
	c.copts = &ClientsOptions{Enabled: enabled, LeasesFile: filepath.Join("testdata", "dhcp.leases")}
	return c
}

// clientValue finds one sample; ok is false when it is absent.
func clientValue(out []Sample, metric, label string) (float64, bool) {
	for _, s := range out {
		if s.Metric == metric && s.Label == label {
			return s.Value, true
		}
	}
	return 0, false
}

type testClientsSnap struct {
	Clients []struct {
		MAC      string `json:"mac"`
		IP       string `json:"ip"`
		Hostname string `json:"hostname"`
	} `json:"clients"`
	Total int `json:"total"`
}

func decodeClientsSnap(t *testing.T, b []byte) testClientsSnap {
	t.Helper()
	var s testClientsSnap
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatalf("snapshot %q: %v", b, err)
	}
	return s
}

func TestClientsOffByDefault(t *testing.T) {
	r, clk := execxtest.New(), testClock()
	r.Set(nlbwCmd, fixture(t, "nlbw/t0.json"), 0)
	c := newTestClients(r, clk, false)
	if u := c.Unsupported(); len(u) != 0 {
		t.Errorf("Unsupported() = %v; nlbw is present", u)
	}
	out, err := c.Collect(context.Background(), 0, nil)
	if err != nil || len(out) != 0 {
		t.Fatalf("Collect() = %v, %v; want nothing while disabled", out, err)
	}
	if c.SnapshotSupported() || c.SnapshotKind() != capability.KindClients {
		t.Errorf("SnapshotSupported() = %v, kind %q", c.SnapshotSupported(), c.SnapshotKind())
	}
	if n := r.Count("nlbw"); n != 0 {
		t.Errorf("nlbw ran %d times while disabled", n)
	}
}

func TestClientsUnsupportedWithoutNlbw(t *testing.T) {
	r, clk := execxtest.New(), testClock() // every command is missing
	c := newTestClients(r, clk, true)
	if got := strings.Join(c.Unsupported(), ","); got != strings.Join(metrics.ClientNames(), ",") {
		t.Errorf("Unsupported() = %q", got)
	}
	if out, _ := c.Collect(context.Background(), 0, nil); len(out) != 0 || c.SnapshotSupported() {
		t.Errorf("Collect() = %v, snapshot %v", out, c.SnapshotSupported())
	}
}

func TestClientsTotalsThenRates(t *testing.T) {
	ctx := context.Background()
	r, clk := execxtest.New(), testClock()
	r.Set(nlbwCmd, fixture(t, "nlbw/t0.json"), 0)
	c := newTestClients(r, clk, true)
	if !c.SnapshotSupported() {
		t.Fatal("SnapshotSupported() = false while enabled with nlbw present")
	}

	out, _ := c.Collect(ctx, 0, nil)
	if v, ok := clientValue(out, metrics.ClientRxTotal, "a4:83:e7:12:34:56"); !ok || v != 734003200 {
		t.Errorf("rx_total = %v, %v", v, ok)
	}
	if v, ok := clientValue(out, metrics.ClientTxTotal, "b8:27:eb:01:02:03"); !ok || v != 524288 {
		t.Errorf("tx_total = %v, %v", v, ok)
	}
	if _, ok := clientValue(out, metrics.ClientRxBPS, "a4:83:e7:12:34:56"); ok {
		t.Error("a rate was reported on the first reading")
	}
	if len(out) != 6 {
		t.Errorf("first round: %d samples, want 6 (3 clients x 2 totals)", len(out))
	}
	snap := decodeClientsSnap(t, c.Snapshot())
	if snap.Total != 3 || len(snap.Clients) != 3 {
		t.Fatalf("snapshot = %+v", snap)
	}
	if snap.Clients[0].MAC != "a4:83:e7:12:34:56" || snap.Clients[0].Hostname != "Alice-iPhone" || snap.Clients[0].IP != "192.168.1.23" {
		t.Errorf("first client = %+v", snap.Clients[0])
	}

	// The same reading is reported once only; nlbw is not run again before 60 s.
	if again, _ := c.Collect(ctx, 0, nil); len(again) != 0 {
		t.Errorf("second Collect within the interval returned %d samples", len(again))
	}
	if n := r.Count("nlbw"); n != 1 {
		t.Errorf("nlbw ran %d times, want 1", n)
	}

	clk.Advance(60 * time.Second)
	r.Set(nlbwCmd, fixture(t, "nlbw/t1.json"), 0)
	out, _ = c.Collect(ctx, 0, nil)
	for _, w := range []struct {
		metric, mac string
		want        float64
	}{
		{metrics.ClientRxBPS, "a4:83:e7:12:34:56", 1_000_000},
		{metrics.ClientTxBPS, "a4:83:e7:12:34:56", 100_000},
		{metrics.ClientRxBPS, "3c:22:fb:aa:bb:01", 100_000},
		{metrics.ClientTxBPS, "3c:22:fb:aa:bb:01", 10_000},
		{metrics.ClientRxBPS, "b8:27:eb:01:02:03", 0},
		{metrics.ClientRxTotal, "f0:18:98:44:55:66", 2_000_000},
	} {
		if v, ok := clientValue(out, w.metric, w.mac); !ok || v != w.want {
			t.Errorf("%s{%s} = %v, %v; want %v", w.metric, w.mac, v, ok, w.want)
		}
	}
	if _, ok := clientValue(out, metrics.ClientRxBPS, "f0:18:98:44:55:66"); ok {
		t.Error("a client seen for the first time got a rate")
	}
	order := decodeClientsSnap(t, c.Snapshot()).Clients
	if order[0].MAC != "a4:83:e7:12:34:56" || order[1].MAC != "3c:22:fb:aa:bb:01" {
		t.Errorf("snapshot order = %+v; want the busiest client first", order)
	}
}

func TestClientsCounterReset(t *testing.T) {
	ctx := context.Background()
	r, clk := execxtest.New(), testClock()
	c := newTestClients(r, clk, true)
	r.Set(nlbwCmd, fixture(t, "nlbw/t1.json"), 0)
	c.Collect(ctx, 0, nil)

	clk.Advance(60 * time.Second)
	r.Set(nlbwCmd, fixture(t, "nlbw/reset.json"), 0)
	out, _ := c.Collect(ctx, 0, nil)
	if _, ok := clientValue(out, metrics.ClientRxBPS, "a4:83:e7:12:34:56"); ok {
		t.Error("a rate was reported across a counter reset")
	}
	if v, _ := clientValue(out, metrics.ClientRxTotal, "a4:83:e7:12:34:56"); v != 1000 {
		t.Errorf("rx_total after reset = %v, want 1000", v)
	}
	if v, _ := clientValue(out, metrics.ClientRxBPS, "3c:22:fb:aa:bb:01"); v != 100_000 {
		t.Errorf("unaffected client rx_bps = %v, want 100000", v)
	}

	// The reset value is the new baseline.
	clk.Advance(60 * time.Second)
	r.Set(nlbwCmd, `{"columns":["mac","rx_bytes","tx_bytes"],"data":[["a4:83:e7:12:34:56",61000,6500]]}`, 0)
	out, _ = c.Collect(ctx, 0, nil)
	if v, _ := clientValue(out, metrics.ClientRxBPS, "a4:83:e7:12:34:56"); v != 1000 {
		t.Errorf("rx_bps after the reset = %v, want 1000", v)
	}
}

// nlbwRows builds nlbw JSON for n clients; client i has counters i*step.
func nlbwRows(n int, step uint64) string {
	var b strings.Builder
	b.WriteString(`{"columns":["mac","conns","rx_bytes","rx_pkts","tx_bytes","tx_pkts"],"data":[`)
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `["02:00:00:00:%02x:%02x",1,%d,1,%d,1]`, i/256, i%256, uint64(i)*step, uint64(i)*step/10)
	}
	b.WriteString("]}")
	return b.String()
}

func TestClientsTop64(t *testing.T) {
	ctx := context.Background()
	r, clk := execxtest.New(), testClock()
	c := newTestClients(r, clk, true)
	r.Set(nlbwCmd, nlbwRows(100, 1000), 0)
	c.Collect(ctx, 0, nil)
	clk.Advance(60 * time.Second)
	r.Set(nlbwCmd, nlbwRows(100, 7000), 0) // client i moved i*6000 bytes in, i*600 out
	out, _ := c.Collect(ctx, 0, nil)
	if len(out) != 64*4 {
		t.Fatalf("%d samples, want %d (64 clients x 4 metrics)", len(out), 64*4)
	}
	if _, ok := clientValue(out, metrics.ClientRxBPS, "02:00:00:00:00:24"); !ok { // client 36, the 64th busiest
		t.Error("client 36 is missing")
	}
	if _, ok := clientValue(out, metrics.ClientRxTotal, "02:00:00:00:00:23"); ok { // client 35
		t.Error("client 35 is reported although 64 clients are busier")
	}
	snap := decodeClientsSnap(t, c.Snapshot())
	if snap.Total != 100 || len(snap.Clients) != 64 || snap.Clients[0].MAC != "02:00:00:00:00:63" {
		t.Errorf("snapshot total %d, %d clients, first %+v", snap.Total, len(snap.Clients), snap.Clients[0])
	}
}

func TestClientsNlbwFailureReportsNothing(t *testing.T) {
	r, clk := execxtest.New(), testClock()
	r.Set(nlbwCmd, "", 1) // nlbwmon is not running: nlbw cannot reach its socket
	c := newTestClients(r, clk, true)
	if out, _ := c.Collect(context.Background(), 0, nil); len(out) != 0 {
		t.Errorf("Collect() = %v", out)
	}
	if len(c.Unsupported()) != 0 || !c.SnapshotSupported() {
		t.Error("a failing nlbwmon must not turn the collector into 'unsupported'")
	}
}

// TestClientsMemoryBudget bounds what the collector keeps between rounds.
// Acceptance criterion 5 allows about 3 MB more resident memory on the
// router; the collector's own retained state must stay far below that even
// with 2000 clients (the rest is checked on a real router, Task 12).
func TestClientsMemoryBudget(t *testing.T) {
	ctx := context.Background()
	r, clk := execxtest.New(), testClock()
	c := newTestClients(r, clk, true)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	for i := 1; i <= 20; i++ {
		r.Set(nlbwCmd, nlbwRows(2000, uint64(i)*1000), 0)
		c.Collect(ctx, 0, nil)
		clk.Advance(60 * time.Second)
	}
	r.Set(nlbwCmd, "", 1) // drop the last fake output so only the collector's state remains
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(c)
	retained := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	if retained > 1<<20 {
		t.Errorf("collector retains %d bytes with 2000 clients, want at most 1 MiB", retained)
	}
	if len(c.prev) != 2000 {
		t.Errorf("tracking %d clients, want 2000", len(c.prev))
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./agent/collector/ -run Clients`
Expected: 编译失败，`undefined: newClients`、`undefined: clientsCollector`、`undefined: ClientsOptions`。

- [ ] **Step 3: 实现采集器**

创建 `agent/collector/clients.go`：

```go
package collector

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/agent/execx"
	"github.com/tsix2019/omniviewplus/proto/capability"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// ClientsOptions configures the per-client traffic collector of OpenWrt
// routers. The feature collects LAN client identifiers, so it is off unless
// the operator enables it (OVP_CLIENTS, the "clients" UCI option).
type ClientsOptions struct {
	Enabled    bool
	LeasesFile string
}

// DefaultLeasesFile is where OpenWrt's dnsmasq keeps its leases.
const DefaultLeasesFile = "/tmp/dhcp.leases"

const (
	clientsInterval   = 60 * time.Second
	maxTrackedClients = 4096
)

var (
	clientsMu  sync.Mutex
	clientsOpt ClientsOptions
)

// SetClientsOptions configures the clients collector. Call it before the
// first collector call, next to SetDeepOptions.
func SetClientsOptions(o ClientsOptions) {
	clientsMu.Lock()
	clientsOpt = o
	clientsMu.Unlock()
}

// CurrentClientsOptions returns the options in effect, with defaults applied.
func CurrentClientsOptions() ClientsOptions {
	clientsMu.Lock()
	o := clientsOpt
	clientsMu.Unlock()
	return withClientsDefaults(o)
}

func withClientsDefaults(o ClientsOptions) ClientsOptions {
	if o.LeasesFile == "" {
		o.LeasesFile = DefaultLeasesFile
	}
	return o
}

type clientCounter struct{ rx, tx uint64 }

type clientEntry struct {
	MAC      string `json:"mac"`
	IP       string `json:"ip"`
	Hostname string `json:"hostname"`
}

type clientsSnapshot struct {
	Clients []clientEntry `json:"clients"`
	Total   int           `json:"total"`
}

// clientsCollector reads nlbwmon's per-MAC accounting every 60 seconds.
type clientsCollector struct {
	deepBase
	copts *ClientsOptions // tests; nil means SetClientsOptions

	once    sync.Once
	enabled bool
	present bool
	leases  string
	ref     refresher

	mu      sync.Mutex
	prev    map[string]clientCounter
	prevAt  time.Time
	samples []Sample
	snap    []byte
	fresh   bool // samples were not handed out yet
	dead    bool // nlbw disappeared: report nothing until restart
}

func newClients() *clientsCollector {
	return &clientsCollector{ref: refresher{interval: clientsInterval}}
}

func (c *clientsCollector) Name() string { return "clients" }

func (c *clientsCollector) detect() {
	c.once.Do(func() {
		o := CurrentClientsOptions()
		if c.copts != nil {
			o = withClientsDefaults(*c.copts)
		}
		c.enabled = o.Enabled
		c.leases = o.LeasesFile
		c.present = c.opts().Runner.Look("nlbw")
	})
}

// Unsupported lists the client metrics when nlbwmon is not installed. A
// router with nlbwmon but the feature turned off supports them; it just
// does not collect them.
func (c *clientsCollector) Unsupported() []string {
	c.detect()
	if c.present {
		return nil
	}
	return metrics.ClientNames()
}

func (c *clientsCollector) SnapshotKind() string { return capability.KindClients }

func (c *clientsCollector) SnapshotSupported() bool {
	c.detect()
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.enabled && c.present && !c.dead
}

func (c *clientsCollector) Snapshot() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snap
}

func (c *clientsCollector) Collect(_ context.Context, _ time.Duration, out []Sample) ([]Sample, error) {
	c.detect()
	if !c.enabled || !c.present {
		return out, nil
	}
	o := c.opts()
	c.ref.kick(o.Clock, o.Inline, c.refresh)
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.fresh {
		return out, nil
	}
	c.fresh = false
	return append(out, c.samples...), nil
}

func (c *clientsCollector) refresh(ctx context.Context) {
	o := c.opts()
	res, err := o.Runner.Run(ctx, "nlbw", "-c", "json", "-g", "mac")
	if errors.Is(err, execx.ErrNotFound) {
		c.mu.Lock()
		c.dead, c.samples, c.snap, c.fresh = true, nil, nil, false
		c.mu.Unlock()
		return
	}
	if err != nil || res.ExitCode != 0 || res.Truncated {
		return // nlbwmon not running or output cut short: nothing this round
	}
	rows, err := parseNlbw(res.Stdout)
	if err != nil {
		return
	}
	c.update(rows, readDHCPLeases(c.leases), o.Clock.Now())
}

type rankedClient struct {
	nlbwClient
	rx, tx float64
	rate   bool
}

// update turns one reading into samples and the snapshot.
func (c *clientsCollector) update(rows []nlbwClient, leases map[string]dhcpLease, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	dt := now.Sub(c.prevAt).Seconds()
	list := make([]rankedClient, 0, len(rows))
	for _, r := range rows {
		k := rankedClient{nlbwClient: r}
		// A smaller counter means a new accounting period or a restored
		// database: skip the rate this round and start from the new value.
		if p, ok := c.prev[r.MAC]; ok && dt > 0 && r.RxBytes >= p.rx && r.TxBytes >= p.tx {
			k.rx = float64(r.RxBytes-p.rx) / dt
			k.tx = float64(r.TxBytes-p.tx) / dt
			k.rate = true
		}
		list = append(list, k)
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if ar, br := a.rx+a.tx, b.rx+b.tx; ar != br {
			return ar > br
		}
		if at, bt := a.RxBytes+a.TxBytes, b.RxBytes+b.TxBytes; at != bt {
			return at > bt
		}
		return a.MAC < b.MAC
	})

	next := make(map[string]clientCounter, min(len(list), maxTrackedClients))
	for i, k := range list {
		if i == maxTrackedClients {
			break
		}
		next[k.MAC] = clientCounter{rx: k.RxBytes, tx: k.TxBytes}
	}
	c.prev, c.prevAt = next, now

	top := list[:min(len(list), metrics.MaxClientsPerDevice)]
	samples := make([]Sample, 0, 4*len(top))
	snap := clientsSnapshot{Clients: make([]clientEntry, 0, len(top)), Total: len(list)}
	for _, k := range top {
		samples = append(samples,
			Sample{Metric: metrics.ClientRxTotal, Label: k.MAC, Value: float64(k.RxBytes)},
			Sample{Metric: metrics.ClientTxTotal, Label: k.MAC, Value: float64(k.TxBytes)})
		if k.rate {
			samples = append(samples,
				Sample{Metric: metrics.ClientRxBPS, Label: k.MAC, Value: k.rx},
				Sample{Metric: metrics.ClientTxBPS, Label: k.MAC, Value: k.tx})
		}
		l := leases[k.MAC]
		snap.Clients = append(snap.Clients, clientEntry{MAC: k.MAC, IP: l.IP, Hostname: l.Hostname})
	}
	b, err := json.Marshal(snap)
	if err != nil {
		b = nil
	}
	c.samples, c.snap, c.fresh = samples, b, true
}
```

说明：`refresher.kick` 在 `Inline` 为真（测试、`diagnose`）时同步执行 `refresh`，否则在后台协程执行，结果在下一次 `Collect` 时上报；这与 `p2-01` 其他慢采集器的写法一致。`min` 是 Go 1.21 起的内建函数。

- [ ] **Step 4: 注册**

创建 `agent/collector/register_clients_linux.go`（不受 `ovp_lite` 影响：OpenWrt 的 MIPS、ARMv7 包用精简版，也需要它）：

```go
//go:build linux

package collector

func init() { Register(newClients()) }
```

创建 `agent/collector/stub_clients.go`：

```go
//go:build !linux

package collector

import "github.com/tsix2019/omniviewplus/proto/metrics"

// Per-client traffic needs nlbwmon, which only exists on Linux (OpenWrt).
func init() { Register(unsupportedOnly{name: "clients", metrics: metrics.ClientNames()}) }
```

- [ ] **Step 5: 运行测试确认通过**

Run: `go test ./agent/collector/ -run 'Clients|Nlbw|DHCP' -v && go test ./agent/... && go test -tags ovp_lite ./agent/collector/`
Expected: 全部 `ok`；`TestClientsMemoryBudget` 通过。若第 1、2 期有断言「已注册采集器的完整名单」的测试失败，把 `clients` 加进该名单（Linux 上为真实采集器，其他平台为 `unsupportedOnly`）。

Run: `GOOS=windows go vet ./agent/collector/ && GOOS=darwin go vet ./agent/collector/ && GOOS=freebsd go vet ./agent/collector/ && GOOS=linux GOARCH=mipsle go vet -tags ovp_lite ./agent/collector/`
Expected: 无输出。

- [ ] **Step 6: 提交**

```bash
git add agent/collector/clients.go agent/collector/clients_test.go agent/collector/register_clients_linux.go agent/collector/stub_clients.go
git commit -m "feat(agent): add the opt-in clients collector for per-client router traffic"
```

---

### Task 4: 采集端配置、装配与本机 `/metrics` 排除

**Files:**
- Modify: `agent/config/config.go`
- Create: `agent/config/config_clients_test.go`
- Create: `agent/cmd/ovp-agent/clients.go`、`agent/cmd/ovp-agent/clients_test.go`
- Modify: `agent/cmd/ovp-agent` 中调用 `setupDeep(` 的每一处（Task 0 E7）
- Modify: `agent/metricsexport/metricsexport.go`（整体替换 `Write`）
- Create: `agent/metricsexport/clients_test.go`

**Interfaces:**
- Consumes: Task 3 的 `collector.SetClientsOptions`、`collector.CurrentClientsOptions`、`collector.ClientsOptions`、`collector.DefaultLeasesFile`；Task 1 的 `metrics.IsClient`；`config.Load(args []string, getenv func(string) string) (*config.Config, error)`（第 1 期）；`metricsexport.Write(w io.Writer, samples []collector.Sample, atMS int64) error`、`promtext.MetricName`、`promtext.NewWriter`、`promtext.TypeFor`、`promtext.Label`（`p2-05` Task 7、9）。
- Produces:
  - 配置项：

    | 环境变量 | 参数 | 文件键 | 类型 | 默认 | 说明 |
    |---|---|---|---|---|---|
    | `OVP_CLIENTS` | `--clients` | `clients` | 布尔 | `false` | 在 OpenWrt 路由器上经 nlbwmon 采集按设备流量 |
    | `OVP_CLIENTS_LEASES` | `--clients-leases` | `clients_leases` | 字符串 | 空（即 `/tmp/dhcp.leases`） | 取客户端主机名的 dnsmasq 租约文件 |

  - `config.Config` 新字段 `Clients bool`、`ClientsLeases string`。
  - `agent/cmd/ovp-agent`（包 `main`）：`func setupClients(cfg *config.Config)`。
  - 采集端本机 `/metrics` 不输出 `client.*`。

- [ ] **Step 1: 写失败的测试**

创建 `agent/config/config_clients_test.go`：

```go
package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestClientsOptions(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	empty := write("empty.yaml", "")
	file := write("clients.yaml", "clients: true\nclients_leases: /tmp/other.leases\n")

	cases := []struct {
		name       string
		args       []string
		env        map[string]string
		wantOn     bool
		wantLeases string
		wantErr    bool
	}{
		{name: "default", args: []string{"--config", empty}},
		{name: "env", args: []string{"--config", empty}, env: map[string]string{"OVP_CLIENTS": "true", "OVP_CLIENTS_LEASES": "/var/dhcp.leases"}, wantOn: true, wantLeases: "/var/dhcp.leases"},
		{name: "file", args: []string{"--config", file}, wantOn: true, wantLeases: "/tmp/other.leases"},
		{name: "env over file", args: []string{"--config", file}, env: map[string]string{"OVP_CLIENTS": "false"}, wantOn: false, wantLeases: "/tmp/other.leases"},
		{name: "flag over env", args: []string{"--config", empty, "--clients=false"}, env: map[string]string{"OVP_CLIENTS": "true"}},
		{name: "flag on", args: []string{"--config", empty, "--clients", "--clients-leases", "/x.leases"}, wantOn: true, wantLeases: "/x.leases"},
		{name: "bad bool", args: []string{"--config", empty}, env: map[string]string{"OVP_CLIENTS": "maybe"}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, err := Load(tc.args, func(k string) string { return tc.env[k] })
			if tc.wantErr {
				if err == nil {
					t.Fatal("no error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if c.Clients != tc.wantOn || c.ClientsLeases != tc.wantLeases {
				t.Errorf("Clients = %v, ClientsLeases = %q; want %v, %q", c.Clients, c.ClientsLeases, tc.wantOn, tc.wantLeases)
			}
		})
	}
}
```

创建 `agent/cmd/ovp-agent/clients_test.go`：

```go
package main

import (
	"testing"

	"github.com/tsix2019/omniviewplus/agent/collector"
	"github.com/tsix2019/omniviewplus/agent/config"
)

func TestSetupClientsPassesTheConfiguration(t *testing.T) {
	t.Cleanup(func() { collector.SetClientsOptions(collector.ClientsOptions{}) })

	setupClients(&config.Config{Clients: true, ClientsLeases: "/var/run/x.leases"})
	if got := collector.CurrentClientsOptions(); !got.Enabled || got.LeasesFile != "/var/run/x.leases" {
		t.Errorf("options = %+v", got)
	}
	setupClients(&config.Config{})
	if got := collector.CurrentClientsOptions(); got.Enabled || got.LeasesFile != collector.DefaultLeasesFile {
		t.Errorf("default options = %+v", got)
	}
}
```

创建 `agent/metricsexport/clients_test.go`：

```go
package metricsexport

import (
	"bytes"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/agent/collector"
)

func TestWriteOmitsClientMetrics(t *testing.T) {
	var buf bytes.Buffer
	err := Write(&buf, []collector.Sample{
		{Metric: "cpu.usage", Value: 12.5},
		{Metric: "client.rx_bps", Label: "a4:83:e7:12:34:56", Value: 1e6},
		{Metric: "client.rx_total", Label: "a4:83:e7:12:34:56", Value: 7e8},
	}, 1_790_000_000_000)
	if err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "ovp_cpu_usage") {
		t.Fatalf("cpu.usage is missing:\n%s", out)
	}
	if strings.Contains(out, "client") || strings.Contains(out, "a4:83:e7") {
		t.Errorf("per-client data reached /metrics:\n%s", out)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./agent/config/ ./agent/cmd/ovp-agent/ ./agent/metricsexport/`
Expected: 编译失败（`c.Clients undefined`、`undefined: setupClients`），`metricsexport` 的测试 FAIL（输出含 `ovp_client_rx_bps`）。

- [ ] **Step 3: 配置项**

在 `agent/config/config.go` 中做以下四处修改（写法与已有的布尔项 `container_logs` 一致）：

1. `Config` 结构体中，在 `Path string \`yaml:"-"\`` 这一行之前加入：

```go
	// Per-client traffic of OpenWrt routers (phase 5). Off by default: it
	// collects LAN client identifiers.
	Clients       bool   `yaml:"clients"`
	ClientsLeases string `yaml:"clients_leases,omitempty"`
```

2. `options()` 返回的切片末尾加一行：

```go
		{"OVP_CLIENTS_LEASES", "clients-leases", "dnsmasq lease file that names router clients (default /tmp/dhcp.leases)", &c.ClientsLeases},
```

3. `flags` 结构体加字段 `clients *bool`；`newFlags` 中 `f.updateCheck = …` 之后加：

```go
	f.clients = f.set.Bool("clients", false, "collect per-client traffic on an OpenWrt router through nlbwmon [OVP_CLIENTS]")
```

4. `Load` 中，紧接 `OVP_UPDATE_CHECK` 的环境变量块之后加：

```go
	if v := getenv("OVP_CLIENTS"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return nil, fmt.Errorf("OVP_CLIENTS: invalid boolean %q", v)
		}
		c.Clients = b
	}
```

紧接 `if set["update-check"] { … }` 之后加：

```go
	if set["clients"] {
		c.Clients = *f.clients
	}
```

- [ ] **Step 4: 装配**

创建 `agent/cmd/ovp-agent/clients.go`：

```go
package main

import (
	"github.com/tsix2019/omniviewplus/agent/collector"
	"github.com/tsix2019/omniviewplus/agent/config"
)

// setupClients hands the per-client traffic settings to the clients
// collector. Like setupDeep it must run before the first collector call.
func setupClients(cfg *config.Config) {
	collector.SetClientsOptions(collector.ClientsOptions{Enabled: cfg.Clients, LeasesFile: cfg.ClientsLeases})
}
```

在 `agent/cmd/ovp-agent` 中每一处 `setupDeep(…)` 调用（`run` 与 `diagnose`，Task 0 E7）的下一行加入：

```go
	setupClients(cfg)
```

（两处函数里配置变量都叫 `cfg`；若某处不同，用该处的配置变量名。）

- [ ] **Step 5: 本机导出排除客户端指标**

把 `agent/metricsexport/metricsexport.go` 中的 `Write` 整个替换为（在文件导入中加入 `"github.com/tsix2019/omniviewplus/proto/metrics"`）：

```go
// Write renders samples in the Prometheus text format. Per-client router
// traffic (client.*) is never exported: it identifies devices on the LAN.
func Write(w io.Writer, samples []collector.Sample, atMS int64) error {
	type item struct {
		name string
		s    collector.Sample
	}
	items := make([]item, 0, len(samples))
	for _, s := range samples {
		if metrics.IsClient(s.Metric) {
			continue
		}
		items = append(items, item{name: promtext.MetricName(s.Metric), s: s})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].name != items[j].name {
			return items[i].name < items[j].name
		}
		return items[i].s.Label < items[j].s.Label
	})
	pw := promtext.NewWriter(w)
	prevName, prevLabel := "", ""
	for i, it := range items {
		if i == 0 || it.name != prevName {
			pw.Family(it.name, promtext.TypeFor(it.s.Metric), "OmniViewPlus metric "+it.s.Metric)
		} else if it.s.Label == prevLabel {
			continue
		}
		prevName, prevLabel = it.name, it.s.Label
		pw.Sample(it.name, []promtext.Label{{Name: "label", Value: it.s.Label}}, it.s.Value, atMS)
	}
	return pw.Flush()
}
```

（排序比较函数与 `p2-05` Task 9 的原文保持一致；若原文的 `sort.SliceStable` 比较函数不同，保留原文的比较函数，只采用上面新增的 `metrics.IsClient` 过滤与 `make([]item, 0, len(samples))`。）

- [ ] **Step 6: 运行测试确认通过**

Run: `go test ./agent/config/ ./agent/cmd/ovp-agent/ ./agent/metricsexport/ && go test ./agent/...`
Expected: 全部 `ok`。

Run（Linux 上手动核对，不要求在 CI 中）: `go run ./agent/cmd/ovp-agent diagnose --clients | grep -E "unsupported metrics|capabilities"`
Expected: 没有 `nlbw` 的机器上 `unsupported metrics` 一行含 `client.rx_bps`，`capabilities` 一行不含 `snapshot.clients`。

- [ ] **Step 7: 提交**

```bash
git add agent/config agent/cmd/ovp-agent agent/metricsexport
git commit -m "feat(agent): add OVP_CLIENTS and keep client data out of the local /metrics"
```

---

### Task 5: 迁移 C 与「默认拒绝」的存储读取

**Files:**
- Create: `hub/store/migrations/000N_v0N.sql`（迁移 C，N 为执行时下一个空闲编号，文件名用 `printf '%04d_v%02d.sql' N N` 得出）
- Create: `hub/store/clients.go`、`hub/store/clients_test.go`
- Modify: `hub/store/batch.go`（`LatestValue`、`LatestLabels`、`LatestByDevice`）、`hub/store/query.go`（`QueryRange`）、`hub/store/promexport.go`（`LatestAll`）、`hub/store/snapshots.go`（`GetSnapshot`）、`GetInventory` 所在文件（Task 0 E10 记录）

**Interfaces:**
- Consumes: Task 1 的 `metrics.IsClient`、`metrics.ClientRxBPS/ClientTxBPS`、`capability.KindClients`；第 1 期 `store` 内部：`s.b.cmu`、`s.b.cache`、`seriesKey{metric, label}`、`seriesEntry{id, ts, value}`、`s.r`（只读池）、`s.Reader()`、`s.Write(ctx, fn)`、`ErrNotFound`、`Latest`、`SeriesData`、`s.rawPoints`、`s.aggPoints`、`placeholders`、`rawRangeMS`、`m1RangeMS`、`minuteMS`、`hourMS`、`m1MaxPoints`、`h1MaxPoints`；触发器 `series_delete_samples`。
- Produces:
  ```go
  // Generic readers exclude per-client data (deny by default):
  //   LatestByDevice, LatestValue, LatestLabels, QueryRange, LatestAll, GetInventory, GetSnapshot.
  // Only these return it, and only hub/clients may call them (guard test in Task 9):
  func (s *Store) ClientLatest(deviceID int64) []Latest   // every client.* series of the device, from memory; sorted by label, then metric
  func (s *Store) ClientRange(ctx context.Context, deviceID int64, label string, fromMS, toMS int64) ([]SeriesData, error) // client.rx_bps and client.tx_bps of one MAC
  func (s *Store) ClientSnapshot(ctx context.Context, deviceID int64) ([]byte, int64, error) // ErrNotFound when none
  // Retention: deletes client samples older than cutoffMS and client series not updated since cutoffMS.
  func (s *Store) DeleteClientDataBefore(ctx context.Context, cutoffMS int64, batch int) (int64, error)
  ```
  `device_inventory.kind` 接受 `'clients'`。

- [ ] **Step 1: 写失败的测试**

创建 `hub/store/clients_test.go`（外部测试包，使用共享装配 `hubtest`）：

```go
package store_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/store"
)

const (
	macA = "a4:83:e7:12:34:56"
	macB = "3c:22:fb:aa:bb:01"
)

func clientEnv(t *testing.T) (*hubtest.Env, int64, int64) {
	t.Helper()
	ctx := context.Background()
	env := hubtest.New(t)
	id, err := env.Store.CreateDevice(ctx, "router", "", "hash-router-1", "")
	if err != nil {
		t.Fatal(err)
	}
	now := env.Clock.Now().UnixMilli()
	env.Store.AppendSamples([]store.SamplePoint{
		{DeviceID: id, Metric: "cpu.usage", TS: now, Value: 7},
		{DeviceID: id, Metric: "client.rx_bps", Label: macA, TS: now, Value: 1e6},
		{DeviceID: id, Metric: "client.rx_total", Label: macA, TS: now, Value: 7e8},
	})
	if err := env.Store.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	snap := `{"clients":[{"mac":"` + macA + `","ip":"192.168.1.23","hostname":"alice-iphone"}],"total":1}`
	if err := env.Store.SaveInventory(ctx, id, "clients", []byte(snap)); err != nil {
		t.Fatalf("SaveInventory(clients) = %v; migration C missing?", err)
	}
	return env, id, now
}

func TestGenericReadersExcludeClientData(t *testing.T) {
	ctx := context.Background()
	env, id, now := clientEnv(t)
	st := env.Store

	latest, err := st.LatestByDevice(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(latest) != 1 || latest[0].Metric != "cpu.usage" {
		t.Errorf("LatestByDevice = %+v; want cpu.usage only", latest)
	}
	if _, ok := st.LatestValue(id, "client.rx_bps", macA); ok {
		t.Error("LatestValue returned a client metric")
	}
	if _, ok := st.LatestValue(id, "cpu.usage", ""); !ok {
		t.Error("LatestValue lost cpu.usage")
	}
	if l := st.LatestLabels(id, "client.rx_bps"); len(l) != 0 {
		t.Errorf("LatestLabels = %+v", l)
	}
	data, err := st.QueryRange(ctx, []int64{id}, []string{"client.rx_bps", "cpu.usage"}, nil, now-60_000, now+1)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 1 || data[0].Metric != "cpu.usage" {
		t.Errorf("QueryRange = %+v; want cpu.usage only", data)
	}
	if data, _ := st.QueryRange(ctx, []int64{id}, []string{"client.rx_bps"}, nil, now-60_000, now+1); len(data) != 0 {
		t.Errorf("QueryRange(client.rx_bps) = %+v", data)
	}
	rows, err := st.LatestAll(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if strings.HasPrefix(r.Metric, "client.") {
			t.Errorf("LatestAll returned %+v", r)
		}
	}
	items, err := st.GetInventory(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Kind == "clients" {
			t.Error("GetInventory returned the clients snapshot")
		}
	}
	if _, _, err := st.GetSnapshot(ctx, id, "clients"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("GetSnapshot(clients) err = %v, want ErrNotFound", err)
	}
}

func TestClientReaders(t *testing.T) {
	ctx := context.Background()
	env, id, now := clientEnv(t)
	st := env.Store

	got := st.ClientLatest(id)
	if len(got) != 2 || got[0].Label != macA || got[0].Metric != "client.rx_bps" || got[1].Metric != "client.rx_total" {
		t.Errorf("ClientLatest = %+v", got)
	}
	data, err := st.ClientRange(ctx, id, macA, now-60_000, now+1)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 1 || data[0].Metric != "client.rx_bps" || len(data[0].Points) != 1 || data[0].Points[0].Avg != 1e6 {
		t.Errorf("ClientRange = %+v", data)
	}
	js, at, err := st.ClientSnapshot(ctx, id)
	if err != nil || !strings.Contains(string(js), "alice-iphone") || at == 0 {
		t.Errorf("ClientSnapshot = %s, %d, %v", js, at, err)
	}
	if _, _, err := st.ClientSnapshot(ctx, id+100); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("ClientSnapshot(unknown) err = %v", err)
	}
}

func TestDeleteClientDataBefore(t *testing.T) {
	ctx := context.Background()
	env, id, now := clientEnv(t)
	st := env.Store
	old := now - int64(40*24*time.Hour/time.Millisecond)
	st.AppendSamples([]store.SamplePoint{
		{DeviceID: id, Metric: "client.rx_bps", Label: macA, TS: old, Value: 5},
		{DeviceID: id, Metric: "client.rx_total", Label: macB, TS: old, Value: 9}, // a client gone for 40 days
		{DeviceID: id, Metric: "cpu.usage", TS: old, Value: 3},
	})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	count := func(q string) int {
		var n int
		if err := st.Reader().QueryRowContext(ctx, q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	cutoff := now - int64(30*24*time.Hour/time.Millisecond)
	n, err := st.DeleteClientDataBefore(ctx, cutoff, 2)
	if err != nil {
		t.Fatal(err)
	}
	if n < 1 {
		t.Errorf("deleted %d rows", n)
	}
	if c := count(`SELECT COUNT(*) FROM samples_raw r JOIN series s ON s.id = r.series_id WHERE s.metric = 'client.rx_bps' AND r.ts < ` + strconv.FormatInt(cutoff, 10)); c != 0 {
		t.Errorf("%d old client samples left", c)
	}
	if c := count(`SELECT COUNT(*) FROM samples_raw r JOIN series s ON s.id = r.series_id WHERE s.metric = 'client.rx_bps'`); c != 1 {
		t.Errorf("recent client samples = %d, want 1", c)
	}
	if c := count(`SELECT COUNT(*) FROM series WHERE label = '` + macB + `'`); c != 0 {
		t.Errorf("the stale client's series (and its MAC) survived: %d rows", c)
	}
	if c := count(`SELECT COUNT(*) FROM samples_raw r JOIN series s ON s.id = r.series_id WHERE s.metric = 'cpu.usage'`); c != 2 {
		t.Errorf("cpu.usage samples = %d, want 2 (other metrics keep their own retention)", c)
	}
	for _, l := range st.ClientLatest(id) {
		if l.Label == macB {
			t.Error("ClientLatest still returns the deleted series")
		}
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./hub/store/ -run 'Client|GenericReaders'`
Expected: 编译失败，`undefined: (*store.Store).ClientLatest` 等。

- [ ] **Step 3: 迁移 C**

Run: `ls hub/store/migrations/`，取最大编号加一为 N，创建 `hub/store/migrations/000N_v0N.sql`（例如 N=6 时为 `0006_v06.sql`，N=10 时为 `0010_v10.sql`）：

```sql
-- Migration C (phase 5, plan 3): device_inventory accepts the "clients"
-- snapshot of OpenWrt routers. SQLite cannot alter a CHECK constraint, so
-- the table is rebuilt (same pattern as migration 2).
CREATE TABLE device_inventory_new (
  device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK (kind IN ('hardware','netinfo','containers','smart','pools','services','clients')),
  json TEXT NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (device_id, kind)
);
INSERT INTO device_inventory_new (device_id, kind, json, updated_at)
  SELECT device_id, kind, json, updated_at FROM device_inventory;
DROP TABLE device_inventory;
ALTER TABLE device_inventory_new RENAME TO device_inventory;
```

若 Task 0 E12 发现已有更晚的迁移重建过 `device_inventory`，以那次的列定义为准，只在 CHECK 列表末尾加 `'clients'`。

- [ ] **Step 4: 通用读取默认排除客户端数据**

在 `hub/store/batch.go` 的导入中加入 `pmetrics "github.com/tsix2019/omniviewplus/proto/metrics"`，并把三个函数整个替换为：

```go
// LatestValue reads the newest committed value of one series from memory.
// Per-client series are never returned here; see ClientLatest.
func (s *Store) LatestValue(deviceID int64, metric, label string) (Latest, bool) {
	if pmetrics.IsClient(metric) {
		return Latest{}, false
	}
	s.b.cmu.RLock()
	defer s.b.cmu.RUnlock()
	e := s.b.cache[deviceID][seriesKey{metric, label}]
	if e == nil || e.ts == 0 {
		return Latest{}, false
	}
	return Latest{Metric: metric, Label: label, TS: e.ts, Value: e.value}, true
}

// LatestLabels reads the newest committed value of every label of a metric.
// Per-client metrics give nothing; see ClientLatest.
func (s *Store) LatestLabels(deviceID int64, metric string) []Latest {
	if pmetrics.IsClient(metric) {
		return nil
	}
	s.b.cmu.RLock()
	var out []Latest
	for k, e := range s.b.cache[deviceID] {
		if k.metric == metric && e.ts != 0 {
			out = append(out, Latest{Metric: metric, Label: k.label, TS: e.ts, Value: e.value})
		}
	}
	s.b.cmu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out
}

// LatestByDevice reads the newest value of every series of a device from
// the database, except per-client series (see ClientLatest).
func (s *Store) LatestByDevice(ctx context.Context, deviceID int64) ([]Latest, error) {
	rows, err := s.r.QueryContext(ctx,
		`SELECT metric, label, last_ts, last_value FROM series
		 WHERE device_id = ? AND last_ts > 0 AND substr(metric, 1, 7) <> 'client.'
		 ORDER BY metric, label`, deviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Latest
	for rows.Next() {
		var l Latest
		if err := rows.Scan(&l.Metric, &l.Label, &l.TS, &l.Value); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
```

（若 `LatestByDevice` 不在 `batch.go`，在 Task 0 E10 记录的文件里替换；三者若已被其他计划修改，保留那些修改，只加入上面的客户端判断与 SQL 条件。）

在 `hub/store/query.go` 的导入中加入 `pmetrics "github.com/tsix2019/omniviewplus/proto/metrics"`，把 `QueryRange` 整个替换为下面两个函数（`queryRange` 的函数体就是原 `QueryRange` 的函数体）：

```go
// QueryRange returns the history of every series matching the devices,
// metrics and (optional) label, reading the table that fits the range.
// Per-client metrics are dropped from the request; see ClientRange.
func (s *Store) QueryRange(ctx context.Context, deviceIDs []int64, metrics []string, label *string, fromMS, toMS int64) ([]SeriesData, error) {
	kept := make([]string, 0, len(metrics))
	for _, m := range metrics {
		if !pmetrics.IsClient(m) {
			kept = append(kept, m)
		}
	}
	return s.queryRange(ctx, deviceIDs, kept, label, fromMS, toMS)
}

func (s *Store) queryRange(ctx context.Context, deviceIDs []int64, metrics []string, label *string, fromMS, toMS int64) ([]SeriesData, error) {
	if len(deviceIDs) == 0 || len(metrics) == 0 || toMS < fromMS {
		return nil, nil
	}
	args := make([]any, 0, len(deviceIDs)+len(metrics)+1)
	for _, id := range deviceIDs {
		args = append(args, id)
	}
	for _, m := range metrics {
		args = append(args, m)
	}
	q := `SELECT id, device_id, metric, label FROM series WHERE device_id IN (` + placeholders(len(deviceIDs)) +
		`) AND metric IN (` + placeholders(len(metrics)) + `)`
	if label != nil {
		q += ` AND label = ?`
		args = append(args, *label)
	}
	q += ` ORDER BY device_id, metric, label`

	rows, err := s.r.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	var ids []int64
	var out []SeriesData
	for rows.Next() {
		var id int64
		var sd SeriesData
		if err := rows.Scan(&id, &sd.DeviceID, &sd.Metric, &sd.Label); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
		out = append(out, sd)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	span := toMS - fromMS
	for i, id := range ids {
		var pts []Point
		switch {
		case span <= rawRangeMS:
			pts, err = s.rawPoints(ctx, id, fromMS, toMS)
		case span <= m1RangeMS:
			pts, err = s.aggPoints(ctx, "samples_1m", id, fromMS, toMS, minuteMS, m1MaxPoints)
		default:
			pts, err = s.aggPoints(ctx, "samples_1h", id, fromMS, toMS, hourMS, h1MaxPoints)
		}
		if err != nil {
			return nil, err
		}
		out[i].Points = pts
	}
	return out, nil
}
```

（若原 `QueryRange` 已被其他计划修改，`queryRange` 采用修改后的函数体。）

把 `hub/store/promexport.go` 中 `LatestAll` 的 SQL 的 `WHERE` 子句改为（其余不变）：

```go
		WHERE s.last_ts > 0 AND s.last_ts >= ? AND substr(s.metric, 1, 7) <> 'client.'`, sinceMS)
```

并把它的注释改为 `// LatestAll returns the newest value of every series updated at or after sinceMS, except per-client series.`。

把 `GetInventory` 的 SQL 改为：

```go
		`SELECT kind, json, updated_at FROM device_inventory WHERE device_id = ? AND kind <> 'clients' ORDER BY kind`, deviceID)
```

把 `hub/store/snapshots.go` 中的 `GetSnapshot` 整个替换为（导入 `"github.com/tsix2019/omniviewplus/proto/capability"`）：

```go
// GetSnapshot returns the newest snapshot of a kind and when it was stored
// (Unix ms). The clients snapshot is only available through ClientSnapshot.
func (s *Store) GetSnapshot(ctx context.Context, deviceID int64, kind string) ([]byte, int64, error) {
	if kind == capability.KindClients {
		return nil, 0, ErrNotFound
	}
	return s.snapshotRow(ctx, deviceID, kind)
}
```

- [ ] **Step 5: 客户端专用读取与保留期**

创建 `hub/store/clients.go`：

```go
package store

import (
	"context"
	"database/sql"
	"errors"
	"sort"

	"github.com/tsix2019/omniviewplus/proto/capability"
	pmetrics "github.com/tsix2019/omniviewplus/proto/metrics"
)

// Per-client router traffic is private (phase 5 spec, section 6): the
// generic readers above leave it out, and only package hub/clients, which
// serves operators and above, may call the methods in this file. A guard
// test in hub/clients enforces that.

// snapshotRow reads one device_inventory row.
func (s *Store) snapshotRow(ctx context.Context, deviceID int64, kind string) ([]byte, int64, error) {
	var js string
	var at int64
	err := s.Reader().QueryRowContext(ctx,
		`SELECT json, updated_at FROM device_inventory WHERE device_id = ? AND kind = ?`,
		deviceID, kind).Scan(&js, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	return []byte(js), at, nil
}

// ClientLatest returns the newest value of every client.* series of a
// device from memory, sorted by label (MAC) and then metric.
func (s *Store) ClientLatest(deviceID int64) []Latest {
	s.b.cmu.RLock()
	var out []Latest
	for k, e := range s.b.cache[deviceID] {
		if pmetrics.IsClient(k.metric) && e.ts != 0 {
			out = append(out, Latest{Metric: k.metric, Label: k.label, TS: e.ts, Value: e.value})
		}
	}
	s.b.cmu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].Label != out[j].Label {
			return out[i].Label < out[j].Label
		}
		return out[i].Metric < out[j].Metric
	})
	return out
}

// ClientRange returns the receive and send rate history of one client.
func (s *Store) ClientRange(ctx context.Context, deviceID int64, label string, fromMS, toMS int64) ([]SeriesData, error) {
	return s.queryRange(ctx, []int64{deviceID}, []string{pmetrics.ClientRxBPS, pmetrics.ClientTxBPS}, &label, fromMS, toMS)
}

// ClientSnapshot returns the newest clients snapshot of a device.
func (s *Store) ClientSnapshot(ctx context.Context, deviceID int64) ([]byte, int64, error) {
	return s.snapshotRow(ctx, deviceID, capability.KindClients)
}

type clientSeriesRow struct {
	id, dev int64
	key     seriesKey
}

// DeleteClientDataBefore applies the separate retention of per-client data:
// it deletes client samples older than cutoffMS from all three sample tables
// and then the client series (with their MAC labels) that were not updated
// since cutoffMS. It returns the number of sample rows deleted directly.
func (s *Store) DeleteClientDataBefore(ctx context.Context, cutoffMS int64, batch int) (int64, error) {
	if batch <= 0 {
		batch = 1000
	}
	ids, err := s.clientSeriesIDs(ctx)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, table := range []string{"samples_raw", "samples_1m", "samples_1h"} {
		del := `DELETE FROM ` + table + ` WHERE series_id = ?1 AND ts IN
			(SELECT ts FROM ` + table + ` WHERE series_id = ?1 AND ts < ?2 ORDER BY ts LIMIT ?3)`
		for _, id := range ids {
			for {
				var n int64
				err := s.Write(ctx, func(tx *sql.Tx) error {
					res, err := tx.Exec(del, id, cutoffMS, batch)
					if err != nil {
						return err
					}
					n, err = res.RowsAffected()
					return err
				})
				if err != nil {
					return total, err
				}
				total += n
				if n < int64(batch) {
					break
				}
			}
		}
	}

	stale, err := s.staleClientSeries(ctx, cutoffMS)
	if err != nil {
		return total, err
	}
	for start := 0; start < len(stale); start += batch {
		part := stale[start:min(start+batch, len(stale))]
		// The series_delete_samples trigger removes whatever samples remain.
		err := s.Write(ctx, func(tx *sql.Tx) error {
			for _, r := range part {
				if _, err := tx.Exec(`DELETE FROM series WHERE id = ? AND last_ts < ?`, r.id, cutoffMS); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return total, err
		}
		s.b.cmu.Lock()
		for _, r := range part {
			if e := s.b.cache[r.dev][r.key]; e != nil && e.id == r.id && e.ts < cutoffMS {
				delete(s.b.cache[r.dev], r.key)
			}
		}
		s.b.cmu.Unlock()
	}
	return total, nil
}

func (s *Store) clientSeriesIDs(ctx context.Context) ([]int64, error) {
	rows, err := s.Reader().QueryContext(ctx,
		`SELECT id FROM series WHERE substr(metric, 1, 7) = 'client.' ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Store) staleClientSeries(ctx context.Context, cutoffMS int64) ([]clientSeriesRow, error) {
	rows, err := s.Reader().QueryContext(ctx,
		`SELECT id, device_id, metric, label FROM series
		 WHERE substr(metric, 1, 7) = 'client.' AND last_ts < ? ORDER BY id`, cutoffMS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []clientSeriesRow
	for rows.Next() {
		var r clientSeriesRow
		if err := rows.Scan(&r.id, &r.dev, &r.key.metric, &r.key.label); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
```

说明：删除陈旧序列与写协程的样本批次并发时，若某批次恰好还持有被删序列的 ID，`p1-03` 的批次写入会因 `UPDATE` 影响 0 行而丢弃那一个点并清掉缓存项，下一批次重新建序列——这是已有的容错路径，不需要额外处理。

- [ ] **Step 6: 运行测试确认通过**

Run: `go test ./hub/store/ -run 'Client|GenericReaders|Migration' -v && go test ./hub/store/`
Expected: 全部 `ok`。第 1、2 期已有的存储测试不受影响（它们没有 `client.*` 数据）。

- [ ] **Step 7: 全量服务端测试**

Run: `go test -tags nowebui ./hub/...`
Expected: 全部 `ok`。

- [ ] **Step 8: 提交**

```bash
git add hub/store
git commit -m "feat(hub): store client snapshots and keep per-client data out of generic readers"
```

---

### Task 6: 单独的保留期（`OVP_RETENTION_CLIENTS`，默认 30 天）

**Files:**
- Modify: `hub/config/config.go`、`hub/config/config_test.go`
- Create: `hub/config/config_clients_test.go`
- Modify: `hub/maintenance/`（`Options` 与 `Runner.retention` 所在文件，Task 0 E15）
- Create: `hub/maintenance/clients_retention_test.go`
- Modify: `hub/cmd/ovp-hub/serve.go`

**Interfaces:**
- Consumes: Task 5 的 `(*store.Store).DeleteClientDataBefore(ctx, cutoffMS int64, batch int) (int64, error)`；第 1 期 `config.Load(args, getenv) (*Config, []string, error)`、`keys`、`setDuration`、`defaults`、`(*Config).validate`；`maintenance.Options`、`(*Runner).retention(ctx, now)`、常量 `retentionBatch`；`store.Open(ctx, path string, clk clock.Clock) (*store.Store, error)`。
- Produces:
  - `config.Retention` 新字段 `Clients time.Duration`；配置键 `retention.clients` / `OVP_RETENTION_CLIENTS` / `--retention-clients`，默认 `720h`，最小 `1h`。
  - `maintenance.Options` 新字段 `RetentionClients time.Duration`（0 表示不执行该步骤）；维护协程每 5 分钟随其他保留期一起执行。

- [ ] **Step 1: 写失败的测试**

创建 `hub/config/config_clients_test.go`：

```go
package config

import (
	"testing"
	"time"
)

func TestRetentionClients(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	args := []string{"--data-dir", t.TempDir()}

	c, _, err := Load(args, env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.Retention.Clients != 720*time.Hour {
		t.Errorf("default = %v, want 720h (30 days)", c.Retention.Clients)
	}
	c, _, err = Load(args, env(map[string]string{"OVP_RETENTION_CLIENTS": "168h"}))
	if err != nil || c.Retention.Clients != 168*time.Hour {
		t.Errorf("OVP_RETENTION_CLIENTS=168h gave %v, %v", c.Retention.Clients, err)
	}
	c, _, err = Load(append(args, "--retention-clients", "48h"), env(map[string]string{"OVP_RETENTION_CLIENTS": "168h"}))
	if err != nil || c.Retention.Clients != 48*time.Hour {
		t.Errorf("--retention-clients=48h gave %v, %v", c.Retention.Clients, err)
	}
	if _, _, err := Load(args, env(map[string]string{"OVP_RETENTION_CLIENTS": "30m"})); err == nil {
		t.Error("a retention below 1h was accepted")
	}
}
```

创建 `hub/maintenance/clients_retention_test.go`：

```go
package maintenance

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

func TestRetentionDeletesOldClientData(t *testing.T) {
	ctx := context.Background()
	now := time.UnixMilli(1_790_000_000_000)
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "ovp.db"), clock.NewFake(now))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	id, err := st.CreateDevice(ctx, "router", "", "hash-r", "")
	if err != nil {
		t.Fatal(err)
	}
	old := now.Add(-40 * 24 * time.Hour).UnixMilli()
	st.AppendSamples([]store.SamplePoint{
		{DeviceID: id, Metric: "client.rx_total", Label: "a4:83:e7:12:34:56", TS: old, Value: 1},
		{DeviceID: id, Metric: "cpu.usage", TS: old, Value: 1},
	})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	long := 8760 * time.Hour
	r := &Runner{o: Options{
		Store:        st,
		RetentionRaw: long, RetentionM1: long, RetentionH1: long,
		RetentionAlerts: long, RetentionAudit: long,
		RetentionClients: 720 * time.Hour,
	}}
	if err := r.retention(ctx, now); err != nil {
		t.Fatal(err)
	}
	var clients, cpu int
	st.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM series WHERE metric LIKE 'client.%'`).Scan(&clients)
	st.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM samples_raw r JOIN series s ON s.id = r.series_id WHERE s.metric = 'cpu.usage'`).Scan(&cpu)
	if clients != 0 {
		t.Errorf("%d client series older than 30 days survived", clients)
	}
	if cpu != 1 {
		t.Errorf("cpu.usage samples = %d, want 1 (raw retention is a year here)", cpu)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./hub/config/ ./hub/maintenance/ -run 'RetentionClients|OldClientData'`
Expected: 编译失败，`c.Retention.Clients undefined`、`unknown field RetentionClients`。

- [ ] **Step 3: 配置**

在 `hub/config/config.go` 中：

1. 把 `type Retention struct{ Raw, M1, H1, Alerts, Audit time.Duration }` 替换为：

```go
type Retention struct{ Raw, M1, H1, Alerts, Audit, Clients time.Duration }
```

2. 在 `keys` 中 `retention.audit` 那一项之后加入：

```go
	{"retention.clients", "OVP_RETENTION_CLIENTS", "retention-clients", "retention of per-client router traffic (default 720h)", setDuration(func(c *Config) *time.Duration { return &c.Retention.Clients })},
```

3. 把 `defaults` 中的 `Retention: Retention{ … },` 块替换为：

```go
		Retention: Retention{
			Raw: 24 * time.Hour, M1: 168 * time.Hour, H1: 8760 * time.Hour,
			Alerts: 2160 * time.Hour, Audit: 4320 * time.Hour, Clients: 720 * time.Hour,
		},
```

4. 在 `validate` 中 `retention.alerts and retention.audit must be positive` 那个判断之后加入：

```go
	if c.Retention.Clients < time.Hour {
		return errors.New("retention.clients must be at least 1h")
	}
```

5. 在 `hub/config/config_test.go` 中比较默认值的 `want := Retention{…}` 字面量里加入 `Clients: 720 * time.Hour`。

- [ ] **Step 4: 维护步骤与装配**

在 `hub/maintenance` 的 `Options` 结构体中 `RetentionAudit` 字段之后加入：

```go
	// RetentionClients is the separate retention of per-client router
	// traffic (client.* series); 0 skips the step.
	RetentionClients time.Duration
```

在 `func (r *Runner) retention(ctx context.Context, now time.Time) error` 中最后一行 `return errors.Join(errs...)` 之前插入：

```go
	if r.o.RetentionClients > 0 {
		if _, err := st.DeleteClientDataBefore(ctx, cutoff(r.o.RetentionClients), retentionBatch); err != nil {
			errs = append(errs, fmt.Errorf("maintenance: retention clients: %w", err))
		}
	}
```

在 `hub/cmd/ovp-hub/serve.go` 构造 `maintenance.Options{…}` 的字面量中，`RetentionRaw: cfg.Retention.Raw,` 之后加入一行：

```go
		RetentionClients: cfg.Retention.Clients,
```

- [ ] **Step 5: 运行测试确认通过**

Run: `go test ./hub/config/ ./hub/maintenance/ && go build -tags nowebui ./hub/cmd/ovp-hub`
Expected: `ok`，构建无输出。

- [ ] **Step 6: 提交**

```bash
git add hub/config hub/maintenance hub/cmd/ovp-hub/serve.go
git commit -m "feat(hub): add a separate 30-day retention for per-client traffic"
```

---

### Task 7: 通用路径不暴露客户端数据

**Files:**
- Modify: `hub/deep/snapshots.go`（整体替换 `getSnapshot`）
- Modify: `hub/stream/bridge.go`（`OnReport` 的样本循环）
- Create: `hub/stream/clients_test.go`
- Modify: `hub/alert/routes_rules.go`（`buildRule`）
- Modify: `hub/dashboard/layout.go`（整体替换 `checkSeries`）
- Create: `hub/dashboard/clients_test.go`
- Create: `hub/clients/privacy_test.go`（包 `clients_test`；本任务只建测试文件，包 `hub/clients` 在 Task 8 建立，所以先在目录里放一个只含 `package clients` 与文档注释的 `doc.go`）
- Create: `hub/clients/doc.go`

**Interfaces:**
- Consumes: Task 1 的 `metrics.IsClient`、`capability.KindClients`；Task 5 的默认拒绝读取；`deep.New(st, logs, clk).RegisterRoutes(srv)`（Task 0 E29）；`stream.NewBus()`、`stream.NewBridge(bus, clk)`、`(*Bus).Subscribe(topics) (<-chan Event, func())`、`stream.DeviceTopic(id)`、`stream.MetricsEvent`；`alert.NewEngine(st, ing, n, bus, clk, publicURL)`、`(*Engine).RegisterRoutes(srv)`、`notify.NewDispatcher(st, box, clk)`；`hubtest`。
- Produces: 无新导出符号。行为：
  - `GET /api/v1/devices/{id}/snapshots/clients` 对任何角色返回 400 `bad_request`，消息指向 `/api/v1/devices/{id}/clients`。
  - SSE `device:<id>` 的 `metrics` 事件不含 `client.*` 样本（任何角色）。
  - 告警规则与看板组件不能引用 `client.*` 指标（400 `bad_request` / 布局校验错误）。
  - 设备详情、序列列表、历史曲线、多设备曲线、清单、总览对任何角色都不含客户端数据（Task 5 已在存储层保证，本任务加接口级测试）。

- [ ] **Step 1: 写失败的测试**

创建 `hub/clients/doc.go`：

```go
// Package clients serves the per-client traffic of OpenWrt routers to
// operators and above. It is the only package allowed to read client data
// from hub/store (ClientLatest, ClientRange, ClientSnapshot).
package clients
```

创建 `hub/clients/privacy_test.go`：

```go
package clients_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/deep"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/store"
)

const (
	privMAC  = "a4:83:e7:12:34:56"
	privHost = "alice-iphone-secret"
)

// seedClients creates a router with one ordinary and two per-client series
// and a clients snapshot.
func seedClients(t *testing.T, env *hubtest.Env) int64 {
	t.Helper()
	ctx := context.Background()
	id, err := env.Store.CreateDevice(ctx, "router", "", "hash-router-priv", "")
	if err != nil {
		t.Fatal(err)
	}
	now := env.Clock.Now().UnixMilli()
	env.Store.AppendSamples([]store.SamplePoint{
		{DeviceID: id, Metric: "cpu.usage", TS: now, Value: 3},
		{DeviceID: id, Metric: "client.rx_bps", Label: privMAC, TS: now, Value: 1e6},
		{DeviceID: id, Metric: "client.rx_total", Label: privMAC, TS: now, Value: 7e8},
	})
	if err := env.Store.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	snap := `{"clients":[{"mac":"` + privMAC + `","ip":"192.168.1.23","hostname":"` + privHost + `"}],"total":1}`
	if err := env.Store.SaveInventory(ctx, id, "clients", []byte(snap)); err != nil {
		t.Fatal(err)
	}
	return id
}

// ensureDeepRoutes registers the snapshot route unless hubtest already did:
// a registered route rejects an unknown kind with 400 before looking at the
// device; an unregistered path gives 404.
func ensureDeepRoutes(env *hubtest.Env) {
	if env.DoRaw(auth.RoleAdmin, http.MethodGet, "/api/v1/devices/1/snapshots/no-such-kind", nil).Status == http.StatusNotFound {
		deep.New(env.Store, nil, env.Clock).RegisterRoutes(env.Server)
	}
}

func assertNoClientData(t *testing.T, what string, body []byte) {
	t.Helper()
	s := string(body)
	for _, secret := range []string{privMAC, privHost, "client.rx", "client.tx"} {
		if strings.Contains(s, secret) {
			t.Errorf("%s leaks %q:\n%s", what, secret, s)
		}
	}
}

func TestGenericEndpointsNeverShowClientData(t *testing.T) {
	env := hubtest.New(t)
	ensureDeepRoutes(env)
	id := seedClients(t, env)
	paths := []string{
		"/api/v1/overview",
		fmt.Sprintf("/api/v1/devices/%d", id),
		fmt.Sprintf("/api/v1/devices/%d/series", id),
		fmt.Sprintf("/api/v1/devices/%d/metrics?metric=client.rx_bps&metric=cpu.usage", id),
		"/api/v1/metrics?metric=client.rx_bps",
		fmt.Sprintf("/api/v1/devices/%d/inventory", id),
	}
	for _, role := range []auth.Role{auth.RoleViewer, auth.RoleOperator, auth.RoleAdmin, hubtest.ReadOnly} {
		for _, p := range paths {
			r := env.Do(role, http.MethodGet, p, nil)
			if r.Status != http.StatusOK {
				t.Fatalf("%s GET %s = %d %s", role, p, r.Status, r.Body)
			}
			assertNoClientData(t, string(role)+" GET "+p, r.Body)
		}
		// Guard against a vacuous test: the ordinary series is there.
		if r := env.Do(role, http.MethodGet, fmt.Sprintf("/api/v1/devices/%d", id), nil); !strings.Contains(string(r.Body), "cpu.usage") {
			t.Fatalf("device detail lacks cpu.usage; the scan would prove nothing:\n%s", r.Body)
		}
		r := env.Do(role, http.MethodGet, fmt.Sprintf("/api/v1/devices/%d/snapshots/clients", id), nil)
		if r.Status != http.StatusBadRequest || r.ErrorCode() != "bad_request" {
			t.Errorf("%s GET snapshots/clients = %d %s", role, r.Status, r.Body)
		}
		assertNoClientData(t, string(role)+" GET snapshots/clients", r.Body)
	}
}
```

创建 `hub/stream/clients_test.go`：

```go
package stream

import (
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func TestMetricsEventsOmitClientSamples(t *testing.T) {
	bus := NewBus()
	b := NewBridge(bus, clock.NewFake(time.UnixMilli(1_790_000_000_000)))
	b.SetBooster(func(int64) {})
	events, cancel := bus.Subscribe([]string{DeviceTopic(7)})
	defer cancel()

	b.OnReport(7, 1_790_000_000_000, []*ovpv1.Sample{
		{Metric: "cpu.usage", Value: 12},
		{Metric: "client.rx_bps", Label: "a4:83:e7:12:34:56", Value: 1e6},
	})
	deadline := time.After(5 * time.Second) // failure guard only; the event is published synchronously
	for {
		select {
		case ev := <-events:
			if ev.Name != "metrics" {
				continue
			}
			data := string(ev.Data)
			if !strings.Contains(data, "cpu.usage") {
				t.Fatalf("metrics event lacks cpu.usage: %s", data)
			}
			if strings.Contains(data, "client.") || strings.Contains(data, "a4:83:e7") {
				t.Errorf("metrics event carries client data: %s", data)
			}
			return
		case <-deadline:
			t.Fatal("no metrics event")
		}
	}
}
```

创建 `hub/dashboard/clients_test.go`：

```go
package dashboard

import "testing"

func TestWidgetsCannotUseClientMetrics(t *testing.T) {
	if err := checkSeries("client.rx_bps", "a4:83:e7:12:34:56"); err == nil {
		t.Error("a dashboard widget may chart per-client traffic; viewers can create dashboards")
	}
	if err := checkSeries("cpu.usage", ""); err != nil {
		t.Errorf("cpu.usage rejected: %v", err)
	}
}
```

在 `hub/clients/privacy_test.go` 末尾再加入告警规则的测试：

```go
func TestAlertRulesCannotUseClientMetrics(t *testing.T) {
	env := hubtest.New(t)
	if env.DoRaw(auth.RoleViewer, http.MethodGet, "/api/v1/rules", nil).Status == http.StatusNotFound {
		alert.NewEngine(env.Store, env.Ingest, notify.NewDispatcher(env.Store, env.Secret, env.Clock), env.Bus, env.Clock, "").RegisterRoutes(env.Server)
	}
	rule := func(metric string) map[string]any {
		return map[string]any{
			"name": "busy client", "scope_type": "global", "scope_value": "", "kind": "metric",
			"metric": metric, "label": "*", "op": ">", "threshold": 1e6, "duration_sec": 60,
			"severity": "warning", "repeat_sec": 1800, "channel_ids": []int64{}, "enabled": true,
		}
	}
	// Control: the same body with an ordinary metric is accepted, so the
	// rejection below is about the metric and nothing else.
	if r := env.Do(auth.RoleOperator, http.MethodPost, "/api/v1/rules", rule("net.rx_bps")); r.Status >= 300 {
		t.Fatalf("control rule rejected: %d %s", r.Status, r.Body)
	}
	r := env.Do(auth.RoleOperator, http.MethodPost, "/api/v1/rules", rule("client.rx_bps"))
	if r.Status != http.StatusBadRequest || !strings.Contains(string(r.Body), "client traffic") {
		t.Errorf("client rule = %d %s; want 400 mentioning client traffic", r.Status, r.Body)
	}
}
```

并在该文件的导入中加入 `"github.com/tsix2019/omniviewplus/hub/alert"` 与 `"github.com/tsix2019/omniviewplus/hub/notify"`。

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./hub/clients/ ./hub/stream/ ./hub/dashboard/ -run 'Client|Generic'`
Expected: `TestGenericEndpointsNeverShowClientData` 在 `snapshots/clients` 处 FAIL（当前返回 404 `snapshot_not_found`）；`TestMetricsEventsOmitClientSamples`、`TestWidgetsCannotUseClientMetrics`、`TestAlertRulesCannotUseClientMetrics` FAIL。其余接口的断言已经通过（Task 5）。

- [ ] **Step 3: 快照路由**

把 `hub/deep/snapshots.go` 中的 `getSnapshot` 整个替换为（导入 `"github.com/tsix2019/omniviewplus/proto/capability"`）：

```go
func (s *Service) getSnapshot(w http.ResponseWriter, r *http.Request) error {
	kind := r.PathValue("kind")
	if kind == capability.KindClients {
		return api.Error(http.StatusBadRequest, "bad_request", "client data is served by GET /api/v1/devices/{id}/clients (operators and above)")
	}
	if !validate.SnapshotKind(kind) {
		return api.Error(http.StatusBadRequest, "bad_request", "kind must be one of containers, smart, pools, services")
	}
	id, err := s.deviceID(r)
	if err != nil {
		return err
	}
	data, at, err := s.st.GetSnapshot(r.Context(), id, kind)
	if errors.Is(err, store.ErrNotFound) {
		return api.Error(http.StatusNotFound, "snapshot_not_found", "the device has not reported this snapshot")
	}
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, snapshotResponse{Kind: kind, UpdatedAt: at, Data: data})
	return nil
}
```

（原文见 Task 0 E16；本次只新增了开头的 `KindClients` 判断。）

- [ ] **Step 4: SSE 桥**

在 `hub/stream/bridge.go` 的 `OnReport` 中，把构造 `metrics` 事件的循环：

```go
		for _, s := range samples {
			ev.Samples = append(ev.Samples, SampleEvent{Metric: s.Metric, Label: s.Label, Value: s.Value})
		}
```

替换为（导入 `"github.com/tsix2019/omniviewplus/proto/metrics"`）：

```go
		for _, s := range samples {
			if metrics.IsClient(s.Metric) {
				continue // per-client data is only served by hub/clients
			}
			ev.Samples = append(ev.Samples, SampleEvent{Metric: s.Metric, Label: s.Label, Value: s.Value})
		}
```

（若 `bridge.go` 已有名为 `metrics` 的局部变量或导入，用别名 `pmetrics`。）

- [ ] **Step 5: 告警规则与看板**

在 `hub/alert/routes_rules.go` 的 `func (e *Engine) buildRule(…)` 中，`switch r.Kind {` 这一行之前插入（导入 `"github.com/tsix2019/omniviewplus/proto/metrics"`，若已有同名标识符用别名 `pmetrics`）：

```go
	if metrics.IsClient(r.Metric) {
		// Alerts are visible to viewers and go out to channels.
		return r, badRequest("client traffic metrics cannot be used in alert rules")
	}
```

这一判断位于 `switch` 之前，因此同样覆盖 `p5-02` 新增的 `anomaly` 规则。

把 `hub/dashboard/layout.go` 中的 `checkSeries` 整个替换为（导入 `"github.com/tsix2019/omniviewplus/proto/metrics"`）：

```go
func checkSeries(metric, label string) error {
	if !validate.MetricName(metric) {
		return errors.New("metric: not a valid metric name")
	}
	if metrics.IsClient(metric) {
		return errors.New("metric: client traffic metrics cannot be shown on dashboards")
	}
	if utf8.RuneCountInString(label) > 128 {
		return errors.New("label: at most 128 characters")
	}
	return nil
}
```

- [ ] **Step 6: 运行测试确认通过**

Run: `go test ./hub/clients/ ./hub/stream/ ./hub/dashboard/ ./hub/deep/ ./hub/alert/ -v -run 'Client|Generic|Snapshot'`
Expected: 全部 `PASS`。

Run: `go test -tags nowebui ./hub/...`
Expected: 全部 `ok`。

- [ ] **Step 7: 提交**

```bash
git add hub/clients hub/deep/snapshots.go hub/stream hub/alert/routes_rules.go hub/dashboard
git commit -m "fix(hub): keep per-client data out of snapshots, SSE, rules and dashboards"
```

---

### Task 8: 客户端接口（`hub/clients`）

**Files:**
- Create: `hub/clients/clients.go`、`hub/clients/mask.go`、`hub/clients/mask_test.go`、`hub/clients/clients_test.go`
- Modify: `proto/openapi.yaml`（三条路径、六个结构）
- Modify（生成）: `web/src/api/schema.d.ts`（`pnpm --dir web run gen:api`）
- Modify: `hub/cmd/ovp-hub/serve.go`（`// wire:api`）

**Interfaces:**
- Consumes: Task 5 的 `ClientLatest`、`ClientRange`、`ClientSnapshot`；Task 1 的 `metrics.Client*`；`api.Server.Handle(pattern, min auth.Role, h api.HandlerFunc)`、`api.Error`、`api.WriteJSON`、`api.DecodeJSON`；`store.GetDevice`、`store.GetSetting(ctx, key) (string, bool, error)`、`store.SetSetting(ctx, key, value) error`、`store.ErrNotFound`。
- Produces:
  ```go
  package clients
  type Options struct {
      Store     *store.Store
      Clock     clock.Clock
      Retention time.Duration // cfg.Retention.Clients; reported by GET /api/v1/system/clients
  }
  type Service struct{ /* … */ }
  func New(o Options) *Service
  func (s *Service) RegisterRoutes(srv *api.Server)
  ```
  路由：

  | 方法与路径 | 最低角色 | 说明 |
  |---|---|---|
  | `GET /api/v1/devices/{id}/clients` | operator | 最近 24 小时出现过的客户端：`{mask_mac, updated_at, items: [{key, mac, ip, hostname, rx_bps, tx_bps, rx_total, tx_total, last_seen, active}]}`；速率在 3 分钟内没有更新时为 `null`、`active=false`；排序：活跃优先、速率和降序、累计量降序 |
  | `GET /api/v1/devices/{id}/clients/history?key=&from=&to=` | operator | 一个客户端的收发速率曲线 `{key, from, to, rx: [{ts, avg, max}], tx: […]}`；默认最近 24 小时，跨度最长 400 天 |
  | `GET` / `PUT /api/v1/system/clients` | admin | `{mask_mac, retention_hours}`；`PUT` 体 `{mask_mac}`（必填） |

  掩码开启时：`mac` 显示为前三段加 `:**:**:**`，`key` 为 `m-` 加 HMAC-SHA256（服务端随机密钥，存设置项 `clients.mask_key`）的前 16 个十六进制字符；用原始 MAC 作 `key` 查询历史返回 404。设置项 `clients.mask_mac` 为 `"1"` 表示开启，默认关闭。

- [ ] **Step 1: 写失败的测试**

创建 `hub/clients/mask_test.go`：

```go
package clients

import (
	"strings"
	"testing"
)

func TestMaskMAC(t *testing.T) {
	if got := maskMAC("a4:83:e7:12:34:56"); got != "a4:83:e7:**:**:**" {
		t.Errorf("maskMAC = %q", got)
	}
	if got := maskMAC("weird"); strings.Contains(got, "weird") {
		t.Errorf("maskMAC(weird) = %q", got)
	}
}

func TestMaskedKeyIsStableAndKeyed(t *testing.T) {
	k1 := []byte("0123456789abcdef0123456789abcdef")
	k2 := []byte("fedcba9876543210fedcba9876543210")
	a := maskedKey(k1, 1, "a4:83:e7:12:34:56")
	if a != maskedKey(k1, 1, "a4:83:e7:12:34:56") || !strings.HasPrefix(a, "m-") || len(a) != 18 {
		t.Errorf("maskedKey = %q", a)
	}
	if a == maskedKey(k2, 1, "a4:83:e7:12:34:56") || a == maskedKey(k1, 2, "a4:83:e7:12:34:56") || a == maskedKey(k1, 1, "a4:83:e7:12:34:57") {
		t.Error("maskedKey must depend on the key, the device and the MAC")
	}
}
```

创建 `hub/clients/clients_test.go`：

```go
package clients_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/clients"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/store"
)

const (
	cMACA = "a4:83:e7:12:34:56"
	cMACB = "3c:22:fb:aa:bb:01"
	cMACC = "b8:27:eb:01:02:03"
)

type clientItem struct {
	Key      string   `json:"key"`
	MAC      string   `json:"mac"`
	IP       string   `json:"ip"`
	Hostname string   `json:"hostname"`
	RxBPS    *float64 `json:"rx_bps"`
	TxBPS    *float64 `json:"tx_bps"`
	RxTotal  float64  `json:"rx_total"`
	TxTotal  float64  `json:"tx_total"`
	LastSeen int64    `json:"last_seen"`
	Active   bool     `json:"active"`
}

type clientList struct {
	MaskMAC   bool         `json:"mask_mac"`
	UpdatedAt int64        `json:"updated_at"`
	Items     []clientItem `json:"items"`
}

type point struct {
	TS  int64   `json:"ts"`
	Avg float64 `json:"avg"`
	Max float64 `json:"max"`
}

type history struct {
	Key string  `json:"key"`
	Rx  []point `json:"rx"`
	Tx  []point `json:"tx"`
}

func clientsEnv(t *testing.T) (*hubtest.Env, int64) {
	t.Helper()
	ctx := context.Background()
	env := hubtest.New(t)
	clients.New(clients.Options{Store: env.Store, Clock: env.Clock, Retention: 720 * time.Hour}).RegisterRoutes(env.Server)
	id, err := env.Store.CreateDevice(ctx, "router", "", "hash-router-c", "")
	if err != nil {
		t.Fatal(err)
	}
	now := env.Clock.Now().UnixMilli()
	tenMin := int64(10 * 60 * 1000)
	day := int64(24 * 3600 * 1000)
	env.Store.AppendSamples([]store.SamplePoint{
		{DeviceID: id, Metric: "client.rx_bps", Label: cMACA, TS: now, Value: 1e6},
		{DeviceID: id, Metric: "client.tx_bps", Label: cMACA, TS: now, Value: 1e5},
		{DeviceID: id, Metric: "client.rx_total", Label: cMACA, TS: now, Value: 7e8},
		{DeviceID: id, Metric: "client.tx_total", Label: cMACA, TS: now, Value: 5e7},
		{DeviceID: id, Metric: "client.rx_bps", Label: cMACB, TS: now - tenMin, Value: 5},
		{DeviceID: id, Metric: "client.rx_total", Label: cMACB, TS: now - tenMin, Value: 1.2e8},
		{DeviceID: id, Metric: "client.rx_total", Label: cMACC, TS: now - day - tenMin, Value: 1},
	})
	if err := env.Store.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	snap := `{"clients":[{"mac":"` + cMACA + `","ip":"192.168.1.23","hostname":"alice-iphone"},{"mac":"` + cMACB + `","ip":"192.168.1.40","hostname":""}],"total":2}`
	if err := env.Store.SaveInventory(ctx, id, "clients", []byte(snap)); err != nil {
		t.Fatal(err)
	}
	return env, id
}

func TestClientsRequireOperator(t *testing.T) {
	env, id := clientsEnv(t)
	list := fmt.Sprintf("/api/v1/devices/%d/clients", id)
	hist := fmt.Sprintf("/api/v1/devices/%d/clients/history?key=%s", id, cMACA)
	for _, p := range []string{list, hist} {
		if r := env.Do(auth.RoleViewer, http.MethodGet, p, nil); r.Status != http.StatusForbidden || r.ErrorCode() != "forbidden" {
			t.Errorf("viewer GET %s = %d %s", p, r.Status, r.Body)
		} else if strings.Contains(string(r.Body), cMACA) || strings.Contains(string(r.Body), "alice") {
			t.Errorf("the 403 body leaks client data: %s", r.Body)
		}
		if r := env.Do(hubtest.Anonymous, http.MethodGet, p, nil); r.Status != http.StatusUnauthorized {
			t.Errorf("anonymous GET %s = %d", p, r.Status)
		}
		for _, role := range []auth.Role{auth.RoleOperator, auth.RoleAdmin, hubtest.ReadOnly} {
			if r := env.Do(role, http.MethodGet, p, nil); r.Status != http.StatusOK {
				t.Errorf("%s GET %s = %d %s", role, p, r.Status, r.Body)
			}
		}
	}
}

func TestClientList(t *testing.T) {
	env, id := clientsEnv(t)
	r := env.Do(auth.RoleOperator, http.MethodGet, fmt.Sprintf("/api/v1/devices/%d/clients", id), nil)
	var l clientList
	r.JSON(&l)
	if l.MaskMAC || len(l.Items) != 2 {
		t.Fatalf("list = %+v (the client last seen 24h+ ago must be left out)", l)
	}
	a, b := l.Items[0], l.Items[1]
	if a.MAC != cMACA || a.Key != cMACA || a.Hostname != "alice-iphone" || a.IP != "192.168.1.23" || !a.Active ||
		a.RxBPS == nil || *a.RxBPS != 1e6 || a.TxBPS == nil || *a.TxBPS != 1e5 || a.RxTotal != 7e8 || a.TxTotal != 5e7 {
		t.Errorf("first item = %+v", a)
	}
	if b.MAC != cMACB || b.Active || b.RxBPS != nil || b.RxTotal != 1.2e8 {
		t.Errorf("second item = %+v; a rate older than 3 minutes is not current", b)
	}
	if l.UpdatedAt != env.Clock.Now().UnixMilli() {
		t.Errorf("updated_at = %d", l.UpdatedAt)
	}
	if r := env.Do(auth.RoleOperator, http.MethodGet, "/api/v1/devices/999/clients", nil); r.Status != http.StatusNotFound {
		t.Errorf("unknown device = %d", r.Status)
	}
}

func TestClientHistory(t *testing.T) {
	env, id := clientsEnv(t)
	now := env.Clock.Now().UnixMilli()
	p := fmt.Sprintf("/api/v1/devices/%d/clients/history?key=%s&from=%d&to=%d", id, cMACA, now-3_600_000, now+1)
	r := env.Do(auth.RoleOperator, http.MethodGet, p, nil)
	var h history
	r.JSON(&h)
	if h.Key != cMACA || len(h.Rx) != 1 || h.Rx[0].Avg != 1e6 || len(h.Tx) != 1 || h.Tx[0].Avg != 1e5 {
		t.Errorf("history = %+v", h)
	}
	for q, want := range map[string]int{
		"":                                        http.StatusBadRequest,
		"key=00:11:22:33:44:55":                   http.StatusNotFound,
		"key=" + cMACA + "&from=10&to=5":          http.StatusBadRequest,
		"key=" + cMACA + "&from=abc":              http.StatusBadRequest,
		fmt.Sprintf("key=%s&from=0&to=%d", cMACA, now): http.StatusBadRequest, // longer than 400 days
	} {
		// DoRaw: some of these requests violate the described parameters on purpose.
		if r := env.DoRaw(auth.RoleOperator, http.MethodGet, fmt.Sprintf("/api/v1/devices/%d/clients/history?%s", id, q), nil); r.Status != want {
			t.Errorf("?%s = %d, want %d", q, r.Status, want)
		}
	}
}

func TestMaskMACSetting(t *testing.T) {
	env, id := clientsEnv(t)
	const settings = "/api/v1/system/clients"
	if r := env.Do(auth.RoleOperator, http.MethodGet, settings, nil); r.Status != http.StatusForbidden {
		t.Errorf("operator GET settings = %d", r.Status)
	}
	if r := env.Do(auth.RoleOperator, http.MethodPut, settings, map[string]any{"mask_mac": true}); r.Status != http.StatusForbidden {
		t.Errorf("operator PUT settings = %d", r.Status)
	}
	if r := env.Do(hubtest.ReadOnly, http.MethodPut, settings, map[string]any{"mask_mac": true}); r.Status != http.StatusForbidden || r.ErrorCode() != "read_only_token" {
		t.Errorf("read-only PUT = %d %s", r.Status, r.Body)
	}
	if r := env.DoRaw(auth.RoleAdmin, http.MethodPut, settings, map[string]any{}); r.Status != http.StatusBadRequest {
		t.Errorf("PUT without mask_mac = %d", r.Status)
	}
	r := env.Do(auth.RoleAdmin, http.MethodPut, settings, map[string]any{"mask_mac": true})
	var s struct {
		MaskMAC        bool  `json:"mask_mac"`
		RetentionHours int64 `json:"retention_hours"`
	}
	r.JSON(&s)
	if r.Status != http.StatusOK || !s.MaskMAC || s.RetentionHours != 720 {
		t.Fatalf("PUT settings = %d %+v", r.Status, s)
	}

	r = env.Do(auth.RoleOperator, http.MethodGet, fmt.Sprintf("/api/v1/devices/%d/clients", id), nil)
	if strings.Contains(string(r.Body), cMACA) || strings.Contains(string(r.Body), cMACB) {
		t.Fatalf("masked list still shows full MACs:\n%s", r.Body)
	}
	var l clientList
	r.JSON(&l)
	a := l.Items[0]
	if !l.MaskMAC || a.MAC != "a4:83:e7:**:**:**" || !strings.HasPrefix(a.Key, "m-") || a.Hostname != "alice-iphone" {
		t.Errorf("masked item = %+v", a)
	}
	hist := func(key string) int {
		return env.Do(auth.RoleOperator, http.MethodGet, fmt.Sprintf("/api/v1/devices/%d/clients/history?key=%s", id, key), nil).Status
	}
	if got := hist(cMACA); got != http.StatusNotFound {
		t.Errorf("history by the raw MAC while masked = %d, want 404", got)
	}
	if got := hist(a.Key); got != http.StatusOK {
		t.Errorf("history by the masked key = %d", got)
	}

	env.Do(auth.RoleAdmin, http.MethodPut, settings, map[string]any{"mask_mac": false})
	if r := env.Do(auth.RoleOperator, http.MethodGet, fmt.Sprintf("/api/v1/devices/%d/clients", id), nil); !strings.Contains(string(r.Body), cMACA) {
		t.Error("turning masking off did not restore the MACs")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./hub/clients/`
Expected: 编译失败，`undefined: clients.New`、`undefined: maskMAC`。

- [ ] **Step 3: 接口描述**

在 `proto/openapi.yaml` 的 `paths:` 下加入：

```yaml
  /api/v1/devices/{id}/clients:
    get:
      operationId: listDeviceClients
      summary: Per-client traffic of a router (operators and above)
      description: >-
        Clients seen in the last 24 hours, busiest first. Rates older than
        3 minutes are null. Only available when the router runs the optional
        omniviewplus-agent-clients package with the feature turned on.
      x-min-role: operator
      parameters:
        - name: id
          in: path
          required: true
          schema: { type: integer, format: int64, minimum: 1 }
      responses:
        '200':
          description: The clients.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/ClientList' }
        '400': { $ref: '#/components/responses/Error' }
        '401': { $ref: '#/components/responses/Error' }
        '403': { $ref: '#/components/responses/Error' }
        '404': { $ref: '#/components/responses/Error' }
  /api/v1/devices/{id}/clients/history:
    get:
      operationId: getDeviceClientHistory
      summary: Receive and send rate history of one client (operators and above)
      x-min-role: operator
      parameters:
        - name: id
          in: path
          required: true
          schema: { type: integer, format: int64, minimum: 1 }
        - name: key
          in: query
          required: true
          description: The key of an item of GET /api/v1/devices/{id}/clients.
          schema: { type: string }
        - name: from
          in: query
          schema: { type: integer, format: int64 }
          description: Unix milliseconds; default 24 hours before "to".
        - name: to
          in: query
          schema: { type: integer, format: int64 }
          description: Unix milliseconds; default now. The range is at most 400 days.
      responses:
        '200':
          description: The history.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/ClientHistory' }
        '400': { $ref: '#/components/responses/Error' }
        '401': { $ref: '#/components/responses/Error' }
        '403': { $ref: '#/components/responses/Error' }
        '404': { $ref: '#/components/responses/Error' }
  /api/v1/system/clients:
    get:
      operationId: getClientSettings
      summary: Privacy settings of per-client traffic
      x-min-role: admin
      responses:
        '200':
          description: The settings.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/ClientSettings' }
        '401': { $ref: '#/components/responses/Error' }
        '403': { $ref: '#/components/responses/Error' }
    put:
      operationId: putClientSettings
      summary: Change the privacy settings of per-client traffic
      x-min-role: admin
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: '#/components/schemas/ClientSettingsUpdate' }
      responses:
        '200':
          description: The settings after the change.
          content:
            application/json:
              schema: { $ref: '#/components/schemas/ClientSettings' }
        '400': { $ref: '#/components/responses/Error' }
        '401': { $ref: '#/components/responses/Error' }
        '403': { $ref: '#/components/responses/Error' }
```

在 `components: schemas:` 下加入：

```yaml
    ClientItem:
      type: object
      required: [key, mac, ip, hostname, rx_bps, tx_bps, rx_total, tx_total, last_seen, active]
      properties:
        key:
          type: string
          description: Identifier for the history query; the MAC, or an opaque "m-…" value while MACs are masked.
        mac:
          type: string
          description: MAC address; the last three octets are "**" while masking is on.
        ip: { type: string, description: From the DHCP lease; empty when unknown. }
        hostname: { type: string, description: From the DHCP lease; empty when unknown. }
        rx_bps: { type: number, nullable: true, description: Bytes per second received by the client (download). }
        tx_bps: { type: number, nullable: true, description: Bytes per second sent by the client (upload). }
        rx_total: { type: number, description: Bytes received in the current nlbwmon accounting period (by default the current month). }
        tx_total: { type: number, description: Bytes sent in the current nlbwmon accounting period. }
        last_seen: { type: integer, format: int64 }
        active: { type: boolean }
    ClientList:
      type: object
      required: [mask_mac, updated_at, items]
      properties:
        mask_mac: { type: boolean }
        updated_at: { type: integer, format: int64 }
        items:
          type: array
          items: { $ref: '#/components/schemas/ClientItem' }
    ClientPoint:
      type: object
      required: [ts, avg, max]
      properties:
        ts: { type: integer, format: int64 }
        avg: { type: number }
        max: { type: number }
    ClientHistory:
      type: object
      required: [key, from, to, rx, tx]
      properties:
        key: { type: string }
        from: { type: integer, format: int64 }
        to: { type: integer, format: int64 }
        rx:
          type: array
          items: { $ref: '#/components/schemas/ClientPoint' }
        tx:
          type: array
          items: { $ref: '#/components/schemas/ClientPoint' }
    ClientSettings:
      type: object
      required: [mask_mac, retention_hours]
      properties:
        mask_mac: { type: boolean }
        retention_hours: { type: integer, description: OVP_RETENTION_CLIENTS in hours (read-only). }
    ClientSettingsUpdate:
      type: object
      required: [mask_mac]
      properties:
        mask_mac: { type: boolean }
```

- [ ] **Step 4: 实现**

创建 `hub/clients/mask.go`：

```go
package clients

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// maskMAC hides the last three octets (the part that identifies the device;
// the first three name the vendor).
func maskMAC(mac string) string {
	if len(mac) != len("aa:bb:cc:dd:ee:ff") {
		return "**:**:**:**:**:**"
	}
	return mac[:8] + ":**:**:**"
}

// maskedKey is a stable, unguessable stand-in for a MAC while masking is on,
// so that the panel can still ask for one client's history.
func maskedKey(key []byte, deviceID int64, mac string) string {
	m := hmac.New(sha256.New, key)
	fmt.Fprintf(m, "%d|%s", deviceID, mac)
	return "m-" + hex.EncodeToString(m.Sum(nil)[:8])
}
```

把 `hub/clients/doc.go` 保留不动，创建 `hub/clients/clients.go`：

```go
package clients

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

const (
	settingMaskMAC = "clients.mask_mac"
	settingMaskKey = "clients.mask_key"

	listWindow     = 24 * time.Hour
	activeWindow   = 3 * time.Minute
	defaultSpan    = 24 * time.Hour
	maxHistorySpan = 400 * 24 * time.Hour
)

// Options configures the service.
type Options struct {
	Store     *store.Store
	Clock     clock.Clock
	Retention time.Duration // retention.clients, shown read-only in the settings
}

// Service serves per-client router traffic.
type Service struct {
	o   Options
	mu  sync.Mutex
	key []byte
}

// New returns the service.
func New(o Options) *Service { return &Service{o: o} }

// RegisterRoutes adds the routes. Every route needs at least operator: the
// data identifies devices on the user's LAN.
func (s *Service) RegisterRoutes(srv *api.Server) {
	srv.Handle("GET /api/v1/devices/{id}/clients", auth.RoleOperator, s.list)
	srv.Handle("GET /api/v1/devices/{id}/clients/history", auth.RoleOperator, s.history)
	srv.Handle("GET /api/v1/system/clients", auth.RoleAdmin, s.getSettings)
	srv.Handle("PUT /api/v1/system/clients", auth.RoleAdmin, s.putSettings)
}

type clientJSON struct {
	Key      string   `json:"key"`
	MAC      string   `json:"mac"`
	IP       string   `json:"ip"`
	Hostname string   `json:"hostname"`
	RxBPS    *float64 `json:"rx_bps"`
	TxBPS    *float64 `json:"tx_bps"`
	RxTotal  float64  `json:"rx_total"`
	TxTotal  float64  `json:"tx_total"`
	LastSeen int64    `json:"last_seen"`
	Active   bool     `json:"active"`
}

type listJSON struct {
	MaskMAC   bool         `json:"mask_mac"`
	UpdatedAt int64        `json:"updated_at"`
	Items     []clientJSON `json:"items"`
}

type pointJSON struct {
	TS  int64   `json:"ts"`
	Avg float64 `json:"avg"`
	Max float64 `json:"max"`
}

type historyJSON struct {
	Key  string      `json:"key"`
	From int64       `json:"from"`
	To   int64       `json:"to"`
	Rx   []pointJSON `json:"rx"`
	Tx   []pointJSON `json:"tx"`
}

type settingsJSON struct {
	MaskMAC        bool  `json:"mask_mac"`
	RetentionHours int64 `json:"retention_hours"`
}

func badRequest(msg string) error { return api.Error(http.StatusBadRequest, "bad_request", msg) }

func (s *Service) device(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, badRequest("id must be a positive integer")
	}
	if _, err := s.o.Store.GetDevice(r.Context(), id); errors.Is(err, store.ErrNotFound) {
		return 0, api.Error(http.StatusNotFound, "not_found", "device not found")
	} else if err != nil {
		return 0, err
	}
	return id, nil
}

func (s *Service) masked(ctx context.Context) (bool, error) {
	v, ok, err := s.o.Store.GetSetting(ctx, settingMaskMAC)
	return ok && v == "1", err
}

// maskKey returns the HMAC key for masked client keys, creating it once.
func (s *Service) maskKey(ctx context.Context) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.key != nil {
		return s.key, nil
	}
	v, ok, err := s.o.Store.GetSetting(ctx, settingMaskKey)
	if err != nil {
		return nil, err
	}
	if ok {
		if b, err := hex.DecodeString(v); err == nil && len(b) == 32 {
			s.key = b
			return b, nil
		}
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	if err := s.o.Store.SetSetting(ctx, settingMaskKey, hex.EncodeToString(b)); err != nil {
		return nil, err
	}
	s.key = b
	return b, nil
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id, err := s.device(r)
	if err != nil {
		return err
	}
	masked, err := s.masked(ctx)
	if err != nil {
		return err
	}
	var key []byte
	if masked {
		if key, err = s.maskKey(ctx); err != nil {
			return err
		}
	}
	now := s.o.Clock.Now().UnixMilli()
	byMAC := map[string]*clientJSON{}
	for _, l := range s.o.Store.ClientLatest(id) {
		if now-l.TS > listWindow.Milliseconds() {
			continue
		}
		c := byMAC[l.Label]
		if c == nil {
			c = &clientJSON{MAC: l.Label}
			byMAC[l.Label] = c
		}
		c.LastSeen = max(c.LastSeen, l.TS)
		fresh := now-l.TS <= activeWindow.Milliseconds()
		v := l.Value
		switch l.Metric {
		case metrics.ClientRxTotal:
			c.RxTotal = v
		case metrics.ClientTxTotal:
			c.TxTotal = v
		case metrics.ClientRxBPS:
			if fresh {
				c.RxBPS = &v
			}
		case metrics.ClientTxBPS:
			if fresh {
				c.TxBPS = &v
			}
		}
	}
	if data, _, err := s.o.Store.ClientSnapshot(ctx, id); err == nil {
		var snap struct {
			Clients []struct {
				MAC      string `json:"mac"`
				IP       string `json:"ip"`
				Hostname string `json:"hostname"`
			} `json:"clients"`
		}
		if json.Unmarshal(data, &snap) == nil {
			for _, e := range snap.Clients {
				if c := byMAC[e.MAC]; c != nil {
					c.IP, c.Hostname = e.IP, e.Hostname
				}
			}
		}
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}

	out := listJSON{MaskMAC: masked, Items: make([]clientJSON, 0, len(byMAC))}
	for mac, c := range byMAC {
		c.Active = c.RxBPS != nil || c.TxBPS != nil
		out.UpdatedAt = max(out.UpdatedAt, c.LastSeen)
		if masked {
			c.Key, c.MAC = maskedKey(key, id, mac), maskMAC(mac)
		} else {
			c.Key = mac
		}
		out.Items = append(out.Items, *c)
	}
	rate := func(c clientJSON) float64 {
		var v float64
		if c.RxBPS != nil {
			v += *c.RxBPS
		}
		if c.TxBPS != nil {
			v += *c.TxBPS
		}
		return v
	}
	sort.Slice(out.Items, func(i, j int) bool {
		a, b := out.Items[i], out.Items[j]
		if a.Active != b.Active {
			return a.Active
		}
		if ra, rb := rate(a), rate(b); ra != rb {
			return ra > rb
		}
		if ta, tb := a.RxTotal+a.TxTotal, b.RxTotal+b.TxTotal; ta != tb {
			return ta > tb
		}
		return a.Key < b.Key
	})
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}

func (s *Service) history(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id, err := s.device(r)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	key := q.Get("key")
	if key == "" {
		return badRequest("key is required")
	}
	from, to, err := timeRange(q.Get("from"), q.Get("to"), s.o.Clock.Now().UnixMilli())
	if err != nil {
		return err
	}
	label, ok, err := s.resolve(ctx, id, key)
	if err != nil {
		return err
	}
	if !ok {
		return api.Error(http.StatusNotFound, "not_found", "no such client on this device")
	}
	data, err := s.o.Store.ClientRange(ctx, id, label, from, to)
	if err != nil {
		return err
	}
	out := historyJSON{Key: key, From: from, To: to, Rx: []pointJSON{}, Tx: []pointJSON{}}
	for _, sd := range data {
		pts := make([]pointJSON, 0, len(sd.Points))
		for _, p := range sd.Points {
			pts = append(pts, pointJSON{TS: p.TS, Avg: p.Avg, Max: p.Max})
		}
		switch sd.Metric {
		case metrics.ClientRxBPS:
			out.Rx = pts
		case metrics.ClientTxBPS:
			out.Tx = pts
		}
	}
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}

// resolve maps a key from the list back to the MAC label. While masking is
// on only masked keys resolve, so a guessed MAC gives nothing.
func (s *Service) resolve(ctx context.Context, id int64, key string) (string, bool, error) {
	masked, err := s.masked(ctx)
	if err != nil {
		return "", false, err
	}
	var mk []byte
	if masked {
		if mk, err = s.maskKey(ctx); err != nil {
			return "", false, err
		}
	}
	for _, l := range s.o.Store.ClientLatest(id) {
		if (masked && maskedKey(mk, id, l.Label) == key) || (!masked && l.Label == key) {
			return l.Label, true, nil
		}
	}
	return "", false, nil
}

func timeRange(fromS, toS string, nowMS int64) (int64, int64, error) {
	to := nowMS
	if toS != "" {
		v, err := strconv.ParseInt(toS, 10, 64)
		if err != nil {
			return 0, 0, badRequest("to must be Unix milliseconds")
		}
		to = v
	}
	from := to - defaultSpan.Milliseconds()
	if fromS != "" {
		v, err := strconv.ParseInt(fromS, 10, 64)
		if err != nil {
			return 0, 0, badRequest("from must be Unix milliseconds")
		}
		from = v
	}
	if from > to || to-from > maxHistorySpan.Milliseconds() {
		return 0, 0, badRequest("from must not be after to, and the range is at most 400 days")
	}
	return from, to, nil
}

func (s *Service) getSettings(w http.ResponseWriter, r *http.Request) error {
	masked, err := s.masked(r.Context())
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, settingsJSON{MaskMAC: masked, RetentionHours: int64(s.o.Retention / time.Hour)})
	return nil
}

func (s *Service) putSettings(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		MaskMAC *bool `json:"mask_mac"`
	}
	if err := api.DecodeJSON(r, &req); err != nil {
		return badRequest(err.Error())
	}
	if req.MaskMAC == nil {
		return badRequest("mask_mac is required")
	}
	v := "0"
	if *req.MaskMAC {
		v = "1"
	}
	if err := s.o.Store.SetSetting(r.Context(), settingMaskMAC, v); err != nil {
		return err
	}
	return s.getSettings(w, r)
}
```

（`Handle` 对状态变更请求自动写审计日志——第 1 期规格 19 节 `Handle` 的约定——因此 `PUT` 不再另调 `Audit`；若 Task 0 发现 `Handle` 不自动审计，在 `putSettings` 成功后加 `srv.Audit(r, "clients.settings", "system", map[string]any{"mask_mac": *req.MaskMAC})`，并把 `srv` 存进 `Service`。`api.DecodeJSON` 若已返回 400 形态的 `api.Error`，可直接 `return err`。）

- [ ] **Step 5: 装配**

在 `hub/cmd/ovp-hub/serve.go` 的 `// wire:api` 处（`a.api` 创建之后）加入，并导入 `"github.com/tsix2019/omniviewplus/hub/clients"`：

```go
	clients.New(clients.Options{Store: a.st, Clock: a.clk, Retention: a.cfg.Retention.Clients}).RegisterRoutes(a.api)
```

- [ ] **Step 6: 运行测试确认通过**

Run: `go test ./hub/clients/ -v`
Expected: `TestMaskMAC`、`TestMaskedKeyIsStableAndKeyed`、`TestClientsRequireOperator`、`TestClientList`、`TestClientHistory`、`TestMaskMACSetting`、Task 7 的两个测试全部 `PASS`。

Run: `go test -tags nowebui ./hub/... && go build -tags nowebui ./hub/cmd/ovp-hub`
Expected: 全部 `ok`（包括第 1 期「每条描述过的路由都有角色测试」一类的守护测试）。

Run: `pnpm --dir web run gen:api && pnpm --dir web run check:api`
Expected: `gen-api: wrote src/api/schema.d.ts`，随后 `check:api` 退出码 0（`p1-06` Task 2：网页测试会比较入库的生成类型与 `openapi.yaml`，不重新生成会让网页测试失败；Task 11 也用 `Schemas['ClientList']` 等类型）。

- [ ] **Step 7: 提交**

```bash
git add hub/clients proto/openapi.yaml hub/cmd/ovp-hub/serve.go web/src/api/schema.d.ts
git commit -m "feat(hub): serve per-client traffic to operators with optional MAC masking"
```

---

### Task 9: 导出与公开页不含客户端数据；只有 `hub/clients` 能读

**Files:**
- Create: `hub/promexport/clients_test.go`
- Create: `hub/statuspage/clients_leak_test.go`
- Create: `hub/clients/guard_test.go`

**Interfaces:**
- Consumes: `promexport.New(Options{Store, Clock, Online})`、`(*Exporter).Export(ctx, w)`（`p2-05`）；状态页测试夹具 `publicEnv`、`publicResponses`、`fxDeviceID`、`testDomain`、`(*Public).Invalidate()`（`p2-04` Task 12、14、15）；Task 5 的默认拒绝读取。
- Produces: 无新符号；三个测试守住验收标准 5 的隐私部分：
  - Prometheus 服务端导出不含 `client` 指标族与 MAC；
  - 公开状态页的全部响应（JSON、徽章、页面外壳、独立域名）不含 MAC 与主机名；
  - 仓库中除 `hub/store` 与 `hub/clients` 外，没有任何非测试代码调用 `ClientLatest`、`ClientRange`、`ClientSnapshot`。MCP（`hub/mcpserver`，`p5-01` Task 12）读指标只经 `hub/store` 的通用方法，Task 5 的测试证明这些方法不返回客户端数据；它唯一的直接 SQL `MCPInventory`（`p5-01` Task 9）有 kind 白名单与 `TestMCPInventoryDeniesOtherKinds`，读不到 `clients` 快照；本守护测试保证它将来也不会改用客户端专用方法——三者合起来就是「MCP 不含客户端数据」的测试（Task 0 E27 核对）。

- [ ] **Step 1: 写测试**

创建 `hub/promexport/clients_test.go`：

```go
package promexport

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/store"
)

func TestExportOmitsClientData(t *testing.T) {
	ctx := context.Background()
	env := hubtest.New(t)
	id, err := env.Store.CreateDevice(ctx, "router", "", "hash-router-prom", "")
	if err != nil {
		t.Fatal(err)
	}
	now := env.Clock.Now().UnixMilli()
	env.Store.AppendSamples([]store.SamplePoint{
		{DeviceID: id, Metric: "cpu.usage", TS: now, Value: 9},
		{DeviceID: id, Metric: "client.rx_bps", Label: "a4:83:e7:12:34:56", TS: now, Value: 1e6},
		{DeviceID: id, Metric: "client.tx_total", Label: "a4:83:e7:12:34:56", TS: now, Value: 5e7},
	})
	if err := env.Store.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	exp := New(Options{Store: env.Store, Clock: env.Clock, Online: func(int64) bool { return true }})
	var buf bytes.Buffer
	if err := exp.Export(ctx, &buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "ovp_cpu_usage") {
		t.Fatalf("cpu.usage is missing, the check below would prove nothing:\n%s", out)
	}
	if strings.Contains(out, "ovp_client_") || strings.Contains(out, "a4:83:e7") {
		t.Errorf("/metrics exports per-client data:\n%s", out)
	}
}
```

创建 `hub/statuspage/clients_leak_test.go`：

```go
package statuspage

import (
	"context"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/store"
)

func TestPublicResponsesDoNotLeakClientData(t *testing.T) {
	ctx := context.Background()
	env, pub := publicEnv(t, true, testDomain)
	const mac, host = "de:ad:be:ef:00:01", "secret-phone-x1"
	now := env.Clock.Now().UnixMilli()
	env.Store.AppendSamples([]store.SamplePoint{
		{DeviceID: fxDeviceID, Metric: "client.rx_bps", Label: mac, TS: now, Value: 1e6},
		{DeviceID: fxDeviceID, Metric: "client.rx_total", Label: mac, TS: now, Value: 7e8},
	})
	if err := env.Store.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	snap := `{"clients":[{"mac":"` + mac + `","ip":"192.168.1.99","hostname":"` + host + `"}],"total":1}`
	if err := env.Store.SaveInventory(ctx, fxDeviceID, "clients", []byte(snap)); err != nil {
		t.Fatal(err)
	}
	pub.Invalidate()
	for what, rec := range publicResponses(t, env) {
		body := rec.Body.String()
		for _, secret := range []string{mac, host, "192.168.1.99", "client."} {
			if strings.Contains(body, secret) {
				t.Errorf("%s leaks %q", what, secret)
			}
		}
	}
}
```

创建 `hub/clients/guard_test.go`：

```go
package clients_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Only hub/clients (operators and above) may read per-client data; every
// other consumer — MCP, Prometheus, status pages, reports, attention,
// dashboards — goes through the generic store readers, which leave it out.
var clientReaders = regexp.MustCompile(`\.(ClientLatest|ClientRange|ClientSnapshot)\(`)

func TestOnlyHubClientsReadsClientData(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("repository root not found at %s", root)
	}
	allowed := []string{
		filepath.Join(root, "hub", "clients") + string(filepath.Separator),
		filepath.Join(root, "hub", "store") + string(filepath.Separator),
	}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "web", "mobile", "site", "dist":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		for _, a := range allowed {
			if strings.HasPrefix(path, a) {
				return nil
			}
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if loc := clientReaders.FindIndex(b); loc != nil {
			t.Errorf("%s reads per-client data (%s); only hub/clients may", path, b[loc[0]:loc[1]])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
```

- [ ] **Step 2: 运行测试**

Run: `go test ./hub/promexport/ ./hub/statuspage/ ./hub/clients/ -run 'Client|OnlyHubClients' -v`
Expected: 三个测试 `PASS`（Task 5、8 已经实现了它们要求的行为；若 `TestExportOmitsClientData` 失败，检查 Task 5 对 `LatestAll` 的修改；若守护测试报出某个文件，把该处改为经 `hub/clients` 的接口取数据）。

为确认测试本身有效，临时把 `hub/store/promexport.go` 中新增的 `AND substr(s.metric, 1, 7) <> 'client.'` 删掉再跑 `go test ./hub/promexport/ -run Client`，Expected: FAIL（`/metrics exports per-client data`）；恢复后再次 PASS。

- [ ] **Step 3: 提交**

```bash
git add hub/promexport/clients_test.go hub/statuspage/clients_leak_test.go hub/clients/guard_test.go
git commit -m "test(hub): prove per-client data stays out of /metrics, status pages and MCP"
```

---

### Task 10: OpenWrt 可选包 `omniviewplus-agent-clients` 与 LuCI 开关

开关与隐私说明放进 `p3-02` 已有的设置页 `settings.js`（「服务 → OmniViewPlus」），不新建菜单项、页面、ACL 条目或 ubus 方法：`p3-02` 的 ACL 已允许读写整个 UCI 配置 `omniviewplus`，结构测试也要求菜单只有一项。开关只在 UCI 选项 `omniviewplus.main.clients` 存在时出现——这个选项由可选包的 uci-defaults 脚本加上（值为 `0`），卸载该包时删除，因此「装了可选包才有开关」不需要标记文件或额外的 rpcd 方法。

**Files:**
- Create: `packaging/openwrt/omniviewplus-agent-clients/Makefile`
- Create: `packaging/openwrt/omniviewplus-agent-clients/files/omniviewplus-clients.defaults`
- Modify: `packaging/openwrt/omniviewplus-agent/files/omniviewplus.init`（`start_service` 整个函数）
- Modify: `packaging/openwrt/omniviewplus-agent/test/init_test.sh`（`reset` 整个函数；新增两个用例）
- Modify: `packaging/openwrt/luci-app-omniviewplus/htdocs/luci-static/resources/view/omniviewplus/settings.js`（文件头的 `'require'` 列表；`render` 中新增一段）
- Modify: `packaging/openwrt/luci-app-omniviewplus/po/templates/omniviewplus.pot`、`po/zh_Hans/omniviewplus.po`
- Modify: `packaging/openwrt/luci-app-omniviewplus/tests/files.test.mjs`（末尾追加一个用例）
- Modify: `packaging/openwrt/eslint.config.mjs`（`luciGlobals` 整个对象）
- Modify: `packaging/openwrt/scripts/set-versions.sh`（整个文件）、`packaging/openwrt/scripts/assemble-feed.sh`（单包发布物的循环）
- Create: `packaging/openwrt/tests/clients.sh`
- Modify: `packaging/openwrt/tests/rootfs-test.sh`（在 `step "uninstall"` 之前插入一段）
- Modify: `.github/workflows/openwrt.yml`（`lint` 作业的 shellcheck 步骤；`prepare` 作业的版本改写步骤；`build` 作业的构建与检查两个步骤）

**Interfaces:**
- Consumes:
  - `p3-01` Task 13：UCI 节 `omniviewplus.main`（类型 `agent`）；`files/omniviewplus.init` 的 `start_service` 用 `config_load omniviewplus`、`config_get`/`config_get_bool` 读选项，`procd_set_param env` 建表一次，其余经 `add_env VAR VALUE`（值为空时不传，否则 `procd_append_param env "VAR=VALUE"`）追加；`service_triggers` 里 `procd_add_reload_trigger omniviewplus`。离线测试 `test/init_test.sh`：桩函数 `config_get` 从 `UCI_<选项>` 取值、`config_get_bool` 把 `1/on/true/yes/enabled` 记为 `1` 其余为 `0`，`procd_*` 把调用记成 `set <参数> <值>` 行；辅助函数 `has`（整行存在）、`hasnt`（子串不存在）、`reset`、变量 `tc`。
  - `p3-02` Task 4：`settings.js`（`'require uci'`；`load()` 里 `uci.load('omniviewplus')`；`render` 中 `const s = m.section(form.NamedSection, 'main', 'agent', _('Settings'))`、用 `let o` 逐项声明选项，最后一项是 `log_level`，其后是 `const statusNode = this.renderStatus(data[0], data[1]);`）；ACL 组 `luci-app-omniviewplus`（读写 UCI `omniviewplus`，本任务不改）；rpcd ucode 对象 `luci.omniviewplus`（`status`、`version`，本任务不改）；`tests/files.test.mjs`（常量 `settings` 为 `settings.js` 的文本）；`eslint.config.mjs`（`luciGlobals`；规则含 `no-undef`、`no-var`、`prefer-const`、`eqeqeq`（`null: 'ignore'`））。
  - `p3-02` Task 5：`tests/i18n.test.mjs` 收集 `htdocs/` 下全部 `_('…')` 单引号字面量，要求它们与 `po/templates/omniviewplus.pot` 的条目**完全相同**，且 `po/zh_Hans/omniviewplus.po` 每条都有译文。
  - `p3-02` Task 6：`scripts/set-versions.sh VERSION`、`scripts/set-luci-version.sh VERSION [MAKEFILE]`（只改 `PKG_VERSION:=` 一行，只接受 `X.Y.Z`）、`scripts/assemble-feed.sh`。
  - `p3-02` Task 9：`tests/rootfs-test.sh` 的变量 `HERE`（`packaging/openwrt` 的绝对路径）、`NAME`、`SERIES`，函数 `in_box`、`fail`、`step`；到 `step "uninstall"` 时采集端已由 `install.sh` 从本地软件源装好并连上服务端，软件源配置仍在（可以继续从它和官方源装包）。
  - `p3-02` Task 12：`openwrt.yml` 的作业 `lint`、`prepare`、`build`、`e2e`（`e2e` 只调用 `rootfs-test.sh`，本任务不改它）。
  - 本计划 Task 4：采集端环境变量 `OVP_CLIENTS`（`true`/`false`，默认 `false`）。
- Produces:
  - 包 `omniviewplus-agent-clients`（`PKGARCH:=all`，`DEPENDS:=+omniviewplus-agent +nlbwmon`，`PKG_VERSION` 由 `set-versions.sh` 改为发布版本）：只安装 `/etc/uci-defaults/90-omniviewplus-clients`（选项不存在时加 `omniviewplus.main.clients='0'`，**从不打开**）；卸载前删除该选项并重载服务。
  - `omniviewplus.init`：`omniviewplus.main.clients` 为真时传 `OVP_CLIENTS=true`，否则（含选项不存在）传 `OVP_CLIENTS=false`。
  - LuCI 设置页在该选项存在时多出 Flag「上报按设备流量」（`clients`）；勾选时弹出隐私说明，点「取消」恢复未勾选。
  - `packaging/openwrt/tests/clients.sh installed|removed`（在 rootfs 容器内运行）；`rootfs-test.sh` 多一个步骤 `optional per-client traffic package`。

依据：只含数据的包写法参照 `openwrt/packages` 的 `net/adblock/Makefile`（`PKGARCH:=all`、空 `Build/Compile`）；包内 `/etc/uci-defaults/*` 由 `default_postinst` 在安装时执行并在成功后删除（`package/base-files/files/lib/functions.sh`）；`procd_append_param env` 向已由 `procd_set_param env` 建立的表追加（`package/system/procd/files/procd.sh`，`p3-01` 外部事实表已引用）；`ui.showModal`/`ui.hideModal` 与 `AbstractValue.getUIElement(section_id)` 见 LuCI `luci-base` 的 `ui.js`、`form.js`（https://openwrt.github.io/luci/jsapi/LuCI.ui.html 、https://openwrt.github.io/luci/jsapi/LuCI.form.AbstractValue.html ）。

- [ ] **Step 1: 写 init 脚本的失败测试**

把 `packaging/openwrt/omniviewplus-agent/test/init_test.sh` 中的 `reset` 函数整个替换为（只多了 `UCI_clients`）：

```sh
reset() {
	unset UCI_enabled UCI_hub UCI_token UCI_enroll_token UCI_name UCI_collectors \
		UCI_probe_allow UCI_ca_file UCI_github_mirror UCI_wan_ping_targets UCI_log_level \
		UCI_clients
	rm -rf "$tmp/state"
	: >"$tmp/log"
}
```

在同一文件的 `tc="triggers"` 一行之前插入两个用例：

```sh
tc="clients off unless the option says so"
reset
UCI_enabled=1 UCI_hub=https://mon.example.com UCI_token=ovp_dev_x
start_service
has "set env OVP_CLIENTS=false"
hasnt "OVP_CLIENTS=true"

tc="clients on"
reset
UCI_enabled=1 UCI_hub=https://mon.example.com UCI_token=ovp_dev_x UCI_clients=1
start_service
has "set env OVP_CLIENTS=true"
hasnt "OVP_CLIENTS=false"
```

Run: `sh packaging/openwrt/omniviewplus-agent/test/init_test.sh`
Expected: 失败，含 `FAIL [clients off unless the option says so]: missing line: set env OVP_CLIENTS=false` 与 `FAIL [clients on]: missing line: set env OVP_CLIENTS=true`，末行 `2 failure(s)`。

- [ ] **Step 2: init 脚本导出开关**

把 `packaging/openwrt/omniviewplus-agent/files/omniviewplus.init` 的 `start_service` 整个替换为（与 `p3-01` Task 13 的版本相比，只多了 `clients` 的读取与 `OVP_CLIENTS` 的导出）：

```sh
start_service() {
	local enabled hub token enroll_token name collectors probe_allow
	local ca_file github_mirror wan_ping_targets log_level clients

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
	# Per-client traffic. The option exists only while the optional package
	# omniviewplus-agent-clients is installed; missing means off.
	config_get_bool clients main clients 0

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
	if [ "$clients" = 1 ]; then
		add_env OVP_CLIENTS true
	else
		add_env OVP_CLIENTS false
	fi
	procd_set_param file /etc/config/omniviewplus
	procd_set_param respawn 3600 5 0
	procd_set_param stdout 1
	procd_set_param stderr 1
	procd_close_instance
}
```

（`procd_set_param file /etc/config/omniviewplus` 让 procd 在配置文件变化时重启实例；`service_triggers` 不变。）

Run: `sh -n packaging/openwrt/omniviewplus-agent/files/omniviewplus.init && sh packaging/openwrt/omniviewplus-agent/test/init_test.sh`
Expected: 末行 `PASS: omniviewplus.init`。

Run（有 shellcheck 时）: `shellcheck -s sh packaging/openwrt/omniviewplus-agent/files/omniviewplus.init packaging/openwrt/omniviewplus-agent/test/init_test.sh`
Expected: 与 `p3-01` Task 13 Step 2 相同（无输出，或按那里的说明处理 `local` 的 SC3043）。

- [ ] **Step 3: 可选包**

创建 `packaging/openwrt/omniviewplus-agent-clients/Makefile`（配方行必须以制表符开头）：

```make
include $(TOPDIR)/rules.mk

PKG_NAME:=omniviewplus-agent-clients
# Replaced with the release version by packaging/openwrt/scripts/set-versions.sh
# in .github/workflows/openwrt.yml.
PKG_VERSION:=0.0.0
PKG_RELEASE:=1
PKG_LICENSE:=Apache-2.0

include $(INCLUDE_DIR)/package.mk

define Package/omniviewplus-agent-clients
  SECTION:=net
  CATEGORY:=Network
  TITLE:=OmniViewPlus agent: per-client traffic (optional)
  URL:=https://github.com/tsix2019/omniviewplus
  DEPENDS:=+omniviewplus-agent +nlbwmon
  PKGARCH:=all
endef

define Package/omniviewplus-agent-clients/description
 Lets the OmniViewPlus agent report the traffic of each device on the
 network (by MAC address), measured by nlbwmon. The feature stays off
 until it is enabled in LuCI (Services > OmniViewPlus, "Report per-client
 traffic") or with "uci set omniviewplus.main.clients=1; uci commit omniviewplus".
endef

define Build/Compile
endef

define Package/omniviewplus-agent-clients/install
	$(INSTALL_DIR) $(1)/etc/uci-defaults
	$(INSTALL_BIN) ./files/omniviewplus-clients.defaults $(1)/etc/uci-defaults/90-omniviewplus-clients
endef

define Package/omniviewplus-agent-clients/prerm
#!/bin/sh
[ -n "$${IPKG_INSTROOT}" ] && exit 0
uci -q delete omniviewplus.main.clients
uci -q commit omniviewplus
/etc/init.d/omniviewplus reload >/dev/null 2>&1
exit 0
endef

$(eval $(call BuildPackage,omniviewplus-agent-clients))
```

创建 `packaging/openwrt/omniviewplus-agent-clients/files/omniviewplus-clients.defaults`：

```sh
#!/bin/sh
# Adds the per-client traffic switch, turned off. It never turns the
# feature on: that is the administrator's decision (LuCI explains why).
# The switch appearing is also what makes LuCI show it.
uci -q get omniviewplus.main.clients >/dev/null || {
	uci -q set omniviewplus.main.clients='0'
	uci -q commit omniviewplus
}
exit 0
```

Run: `sh -n packaging/openwrt/omniviewplus-agent-clients/files/omniviewplus-clients.defaults && shellcheck -s sh packaging/openwrt/omniviewplus-agent-clients/files/omniviewplus-clients.defaults`
Expected: 无输出。

- [ ] **Step 4: LuCI 开关的失败测试**

在 `packaging/openwrt/luci-app-omniviewplus/tests/files.test.mjs` 末尾追加：

```js
test('the per-client traffic switch appears only with the optional package and asks before it turns on', () => {
  assert.match(settings, /^'require ui';$/m)
  assert.match(settings, /if \(uci\.get\('omniviewplus', 'main', 'clients'\) != null\) \{/)
  assert.match(settings, /s\.option\(form\.Flag, 'clients'/)
  assert.match(settings, /ui\.showModal\(_\('Report per-client traffic\?'\)/)
  assert.match(settings, /flag\.getUIElement\(sectionId\)\.setValue\('0'\)/)
})
```

Run: `node --test 'packaging/openwrt/luci-app-omniviewplus/tests/files.test.mjs'`
Expected: 新用例 FAIL（`The input did not match the regular expression /^'require ui';$/m`），其余用例通过。

- [ ] **Step 5: 设置页加入开关**

把 `settings.js` 文件头的 `'require'` 列表整体替换为（多了 `'require ui';`）：

```js
'use strict';
'require view';
'require form';
'require poll';
'require rpc';
'require uci';
'require ui';
'require omniviewplus.util as util';
```

在 `render` 中 `log_level` 选项的最后一行 `o.default = 'info';` 之后、`const statusNode = this.renderStatus(data[0], data[1]);` 之前插入：

```js
		// Per-client traffic exists only while the optional package
		// omniviewplus-agent-clients is installed: its uci-defaults script adds
		// the option (off) and removing the package deletes it again.
		if (uci.get('omniviewplus', 'main', 'clients') != null) {
			o = s.option(form.Flag, 'clients', _('Report per-client traffic'),
				_('Reports the traffic of each device on this network (by MAC address) to the OmniViewPlus hub. nlbwmon measures it from connection tracking; no packets are captured and no application protocols are identified.'));
			o.rmempty = false;
			o.default = '0';
			o.onchange = function(ev, sectionId, value) {
				if (value !== '1')
					return;
				const flag = this;
				ui.showModal(_('Report per-client traffic?'), [
					E('p', {}, _('This is the only OmniViewPlus feature that collects identifiers of the devices on your network: their MAC addresses, their IP addresses and host names (from the DHCP leases), and how much each of them downloads and uploads.')),
					E('p', {}, _('The hub shows this data to operators and administrators only. It never appears on public status pages, in the Prometheus export or through MCP. Administrators can hide the last three parts of every MAC address in the panel. The hub deletes it after 30 days unless OVP_RETENTION_CLIENTS says otherwise.')),
					E('p', {}, _('Only turn this on if you are allowed to monitor the devices on this network.')),
					E('div', { 'class': 'right' }, [
						E('button', {
							'class': 'btn',
							'click': function() {
								flag.getUIElement(sectionId).setValue('0');
								ui.hideModal();
							}
						}, _('Cancel')),
						' ',
						E('button', { 'class': 'btn cbi-button-positive', 'click': ui.hideModal }, _('Turn on'))
					])
				]);
			};
		}
```

（`o` 是 `render` 里已用 `let` 声明的变量；`!= null` 同时覆盖 `null` 与 `undefined`，ESLint 的 `eqeqeq` 对 `null` 放行。）

把 `packaging/openwrt/eslint.config.mjs` 的 `luciGlobals` 整个替换为（多了 `ui`）：

```js
const luciGlobals = {
  L: 'readonly',
  E: 'readonly',
  _: 'readonly',
  N_: 'readonly',
  baseclass: 'readonly',
  view: 'readonly',
  form: 'readonly',
  poll: 'readonly',
  rpc: 'readonly',
  uci: 'readonly',
  ui: 'readonly',
  util: 'readonly',
  document: 'readonly',
  window: 'readonly',
  Promise: 'readonly',
}
```

- [ ] **Step 6: 翻译**

`p3-02` 的 `tests/i18n.test.mjs` 要求模板与页面里的 `_('…')` 完全一致，所以本页新增的 8 个字符串（含 `Cancel`）都要进模板。在 `po/templates/omniviewplus.pot` 末尾加入：

```po
msgid "Report per-client traffic"
msgstr ""

msgid "Reports the traffic of each device on this network (by MAC address) to the OmniViewPlus hub. nlbwmon measures it from connection tracking; no packets are captured and no application protocols are identified."
msgstr ""

msgid "Report per-client traffic?"
msgstr ""

msgid "This is the only OmniViewPlus feature that collects identifiers of the devices on your network: their MAC addresses, their IP addresses and host names (from the DHCP leases), and how much each of them downloads and uploads."
msgstr ""

msgid "The hub shows this data to operators and administrators only. It never appears on public status pages, in the Prometheus export or through MCP. Administrators can hide the last three parts of every MAC address in the panel. The hub deletes it after 30 days unless OVP_RETENTION_CLIENTS says otherwise."
msgstr ""

msgid "Only turn this on if you are allowed to monitor the devices on this network."
msgstr ""

msgid "Cancel"
msgstr ""

msgid "Turn on"
msgstr ""
```

在 `po/zh_Hans/omniviewplus.po` 末尾加入：

```po
msgid "Report per-client traffic"
msgstr "上报按设备流量"

msgid "Reports the traffic of each device on this network (by MAC address) to the OmniViewPlus hub. nlbwmon measures it from connection tracking; no packets are captured and no application protocols are identified."
msgstr "把本网络中每台设备（按 MAC 地址）的流量上报给 OmniViewPlus 服务端。数据由 nlbwmon 根据连接跟踪统计，不抓包，也不识别应用层协议。"

msgid "Report per-client traffic?"
msgstr "要上报按设备流量吗？"

msgid "This is the only OmniViewPlus feature that collects identifiers of the devices on your network: their MAC addresses, their IP addresses and host names (from the DHCP leases), and how much each of them downloads and uploads."
msgstr "这是 OmniViewPlus 唯一会采集你网络中设备标识的功能：设备的 MAC 地址、IP 地址和主机名（来自 DHCP 租约），以及每台设备的下载量和上传量。"

msgid "The hub shows this data to operators and administrators only. It never appears on public status pages, in the Prometheus export or through MCP. Administrators can hide the last three parts of every MAC address in the panel. The hub deletes it after 30 days unless OVP_RETENTION_CLIENTS says otherwise."
msgstr "服务端只向 operator 和管理员显示这些数据；它不会出现在公开状态页、Prometheus 导出或 MCP 中。管理员可以在面板中隐藏每个 MAC 地址的后三段。服务端默认 30 天后删除这些数据（可用 OVP_RETENTION_CLIENTS 调整）。"

msgid "Only turn this on if you are allowed to monitor the devices on this network."
msgstr "只有在你有权监控本网络中的设备时才开启。"

msgid "Cancel"
msgstr "取消"

msgid "Turn on"
msgstr "开启"
```

Run: `node --test 'packaging/openwrt/luci-app-omniviewplus/tests/*.test.mjs'`
Expected: `ℹ fail 0`（`files.test.mjs` 比 `p3-02` 时多 1 个用例；`i18n.test.mjs` 的两个用例通过）。

Run: `cd packaging/openwrt && npx --yes eslint@10.16.0 luci-app-omniviewplus/htdocs; echo "exit=$?"; cd ../..`
Expected: 没有问题输出，`exit=0`。

Run: `msgfmt --check -o /dev/null packaging/openwrt/luci-app-omniviewplus/po/zh_Hans/omniviewplus.po && echo po-ok`
Expected: `po-ok`。

- [ ] **Step 7: 版本改写与单包发布物**

把 `packaging/openwrt/scripts/set-versions.sh` 整个替换为（多了最后一行）：

```sh
#!/bin/sh
# Writes a release version into the OpenWrt packages before an SDK build:
# the agent package through packaging/openwrt/update-hashes.sh (phase 3
# plan 1: verifies the release's signed SHA256SUMS, then rewrites
# PKG_VERSION, PKG_RELEASE and the per-architecture hashes), the LuCI app
# and the optional per-client traffic package through set-luci-version.sh.
# Needs Go, curl and network access.
# Usage: set-versions.sh VERSION
set -eu

here=$(cd "$(dirname "$0")" && pwd)
version=${1:-}
if [ -z "$version" ]; then
  echo "usage: set-versions.sh VERSION" >&2
  exit 2
fi
version=${version#v}
sh "$here/../update-hashes.sh" "$version"
sh "$here/set-luci-version.sh" "$version"
sh "$here/set-luci-version.sh" "$version" "$here/../omniviewplus-agent-clients/Makefile"
```

在 `packaging/openwrt/scripts/assemble-feed.sh` 中，把单包发布物的循环（`for p in "$dir"/*."$ext"; do` 到对应的 `done`）整个替换为（可选包与架构无关，和 `luci-*` 一样每个系列只发一份）：

```sh
  for p in "$dir"/*."$ext"; do
    base=${p##*/}
    case "$base" in
      luci-* | omniviewplus-agent-clients*) asset="openwrt-${series}_$base" ;;
      *) asset="openwrt-${series}_${arch}_$base" ;;
    esac
    [ -e "$out/assets/$asset" ] || cp "$p" "$out/assets/$asset"
  done
```

（采集端包的文件名是 `omniviewplus-agent_<版本>…` 或 `omniviewplus-agent-<版本>…`，不会匹配 `omniviewplus-agent-clients*`。）

Run: `sh packaging/openwrt/scripts/test.sh && shellcheck -s sh packaging/openwrt/scripts/*.sh && dash -n packaging/openwrt/scripts/set-versions.sh && dash -n packaging/openwrt/scripts/assemble-feed.sh`
Expected: `test.sh` 各行 `ok`（与 `p3-02` 时相同），shellcheck 无输出。

- [ ] **Step 8: rootfs 安装检查**

创建 `packaging/openwrt/tests/clients.sh`：

```sh
#!/bin/sh
# Checks of the optional omniviewplus-agent-clients package, run inside the
# OpenWrt rootfs container by packaging/openwrt/tests/rootfs-test.sh.
#   clients.sh installed   after installing omniviewplus-agent-clients
#                          (the agent is configured and running)
#   clients.sh removed     after removing omniviewplus-agent-clients
set -eu

fail() {
	echo "clients.sh: $*" >&2
	exit 1
}

# agent_env NAME prints the value procd passes to ovp-agent ("" when unset).
agent_env() {
	ubus call service list '{"name":"omniviewplus"}' | jsonfilter -e "@.omniviewplus.instances.*.env.$1" 2>/dev/null || true
}

# wait_env NAME VALUE waits up to 20 seconds for procd to restart the agent.
wait_env() {
	i=0
	until [ "$(agent_env "$1")" = "$2" ]; do
		i=$((i + 1))
		[ "$i" -le 20 ] || fail "the agent did not get $1=$2"
		sleep 1
	done
}

case "${1:-}" in
installed)
	[ "$(uci -q get omniviewplus.main.clients)" = 0 ] || fail "the switch must exist and be off after installation"
	[ ! -e /etc/uci-defaults/90-omniviewplus-clients ] || fail "the uci-defaults script did not run"
	command -v nlbw >/dev/null 2>&1 || fail "nlbwmon was not installed as a dependency"
	wait_env OVP_CLIENTS false
	uci set omniviewplus.main.clients=1
	uci commit omniviewplus
	/etc/init.d/omniviewplus reload
	wait_env OVP_CLIENTS true
	echo "clients.sh: installed checks passed"
	;;
removed)
	if uci -q get omniviewplus.main.clients >/dev/null; then
		fail "removing the package must delete the switch"
	fi
	wait_env OVP_CLIENTS false
	echo "clients.sh: removed checks passed"
	;;
*)
	fail "usage: clients.sh installed|removed"
	;;
esac
```

（`sleep 1` 是等待外部服务进程重启的轮询间隔，属于 shell 集成脚本，不是 Go 测试。`ubus call service list` 的回复里每个实例有 `env` 对象，`jsonfilter` 是 OpenWrt 基础系统自带的，`rootfs-test.sh` 也在用。）

在 `packaging/openwrt/tests/rootfs-test.sh` 中、`step "uninstall"` 一行之前插入：

```sh
step "optional per-client traffic package"
if [ "$SERIES" = 25.12 ]; then
  in_box 'apk update >/dev/null && apk add omniviewplus-agent-clients >/dev/null' || fail "could not install omniviewplus-agent-clients"
else
  in_box 'mkdir -p /var/lock && opkg update >/dev/null && opkg install omniviewplus-agent-clients >/dev/null' || fail "could not install omniviewplus-agent-clients"
fi
docker cp "$HERE/tests/clients.sh" "$NAME:/tmp/clients.sh"
in_box 'sh /tmp/clients.sh installed' || fail "per-client traffic checks after installation"
if [ "$SERIES" = 25.12 ]; then
  in_box 'apk del omniviewplus-agent-clients >/dev/null' || fail "could not remove omniviewplus-agent-clients"
else
  in_box 'opkg remove omniviewplus-agent-clients >/dev/null' || fail "could not remove omniviewplus-agent-clients"
fi
in_box 'sh /tmp/clients.sh removed' || fail "per-client traffic checks after removal"
```

（可选包来自 `install.sh` 刚配置的本地软件源，`nlbwmon` 及其依赖来自官方软件源——与 `p3-02` 的安装测试一样需要容器能访问网络。`kmod-nf-conntrack-netlink` 在容器里只被安装、不会加载进宿主内核，本检查只看包与环境变量，不启动 nlbwmon 统计。之后的 `uninstall` 步骤不变：`nlbwmon` 作为依赖留在容器里，不在它检查的文件列表中。）

Run: `sh -n packaging/openwrt/tests/clients.sh && shellcheck -s sh packaging/openwrt/tests/clients.sh packaging/openwrt/tests/rootfs-test.sh && dash -n packaging/openwrt/tests/rootfs-test.sh && echo clean`
Expected: `clean`（`rootfs-test.sh` 允许的 shellcheck 提示与 `p3-02` Task 9 Step 2 相同）。

- [ ] **Step 9: 接入 OpenWrt 工作流**

`.github/workflows/openwrt.yml` 的四处改动，每处给出整个步骤（以 `p3-02` Task 12 的原文为底；若某个步骤已被其他计划改过，保留那些改动，只加入下面多出的内容）：

1. `lint` 作业的 `shellcheck` 步骤整个替换为（多了两个文件）：

```yaml
      - name: shellcheck
        run: >-
          shellcheck -s sh
          packaging/openwrt/scripts/*.sh
          packaging/openwrt/tests/rootfs-test.sh
          packaging/openwrt/tests/clients.sh
          packaging/openwrt/omniviewplus-agent-clients/files/omniviewplus-clients.defaults
          packaging/openwrt/luci-app-omniviewplus/tests/rpcd/run.sh
          packaging/istore/check.sh
          packaging/istore/app-meta-omniviewplus/config.sh
          scripts/site-add-openwrt-feed.sh
          scripts/test-site-add-openwrt-feed.sh
```

2. `prepare` 作业的 `Write the release version into the packages` 步骤整个替换为（多复制一个包目录；版本由 Step 7 的 `set-versions.sh` 一并改写）：

```yaml
      # update-hashes.sh (phase 3 plan 1) verifies the release's signed
      # SHA256SUMS before it writes the hashes into the agent package.
      - name: Write the release version into the packages
        if: steps.meta.outputs.build == 'true'
        env:
          VERSION: ${{ steps.meta.outputs.version }}
        run: |
          set -eu
          sh packaging/openwrt/scripts/set-versions.sh "$VERSION"
          mkdir -p feed-src
          cp -R packaging/openwrt/omniviewplus-agent packaging/openwrt/luci-app-omniviewplus \
            packaging/openwrt/omniviewplus-agent-clients feed-src/
```

3. `build` 作业的 `Build with the OpenWrt SDK` 步骤整个替换为（`PACKAGES` 多一个包）：

```yaml
      - name: Build with the OpenWrt SDK
        uses: openwrt/gh-action-sdk@v11
        env:
          ARCH: ${{ matrix.arch }}-${{ matrix.sdk }}
          FEEDNAME: omniviewplus
          FEED_DIR: ${{ github.workspace }}/feed
          PACKAGES: omniviewplus-agent luci-app-omniviewplus omniviewplus-agent-clients
          INDEX: 1
          NO_REFRESH_CHECK: 1
          BUILD_LOG: 1
          V: s
```

4. `build` 作业的 `Check the output` 步骤整个替换为（`ls` 多列出可选包）：

```yaml
      - name: Check the output
        env:
          ARCH: ${{ matrix.arch }}
          FORMAT: ${{ matrix.format }}
        run: |
          set -eu
          d="bin/packages/$ARCH/omniviewplus"
          ls -l "$d"
          ls "$d"/omniviewplus-agent*."$FORMAT" "$d"/luci-app-omniviewplus*."$FORMAT" "$d"/luci-i18n-omniviewplus-zh-cn*."$FORMAT" \
            "$d"/omniviewplus-agent-clients*."$FORMAT"
          if [ "$FORMAT" = ipk ]; then test -s "$d/Packages.sig"; else test -s "$d/packages.adb"; fi
```

`e2e` 作业不改：它运行的 `rootfs-test.sh` 已包含 Step 8 的步骤；`push`/`pull_request` 的 `paths` 已含 `packaging/openwrt/**`。

Run: `go run github.com/rhysd/actionlint/cmd/actionlint@latest .github/workflows/openwrt.yml`
Expected: 无输出。

端到端在 CI 中运行（`p3-02` Task 9 Step 3 的本地运行方式同样适用）：`openwrt` 工作流的 `e2e` 作业日志中出现 `== optional per-client traffic package`、`clients.sh: installed checks passed`、`clients.sh: removed checks passed`，末行 `rootfs-test: PASS (24.10)` / `(25.12)`。

- [ ] **Step 10: 提交**

```bash
git add packaging/openwrt/omniviewplus-agent-clients packaging/openwrt/omniviewplus-agent packaging/openwrt/luci-app-omniviewplus packaging/openwrt/eslint.config.mjs packaging/openwrt/scripts/set-versions.sh packaging/openwrt/scripts/assemble-feed.sh packaging/openwrt/tests/clients.sh packaging/openwrt/tests/rootfs-test.sh .github/workflows/openwrt.yml
git commit -m "feat(openwrt): add the optional omniviewplus-agent-clients package and its LuCI switch"
```

---

### Task 11: 网页「客户端」标签页

标签页只在两个条件同时成立时出现在设备详情的深度监控标签栏里：该设备的能力列表含 `snapshot.clients`（采集端只在开关打开、`nlbw` 存在且可用时声明它，见 Task 3），并且当前用户至少是 operator。做法是使用 `p2-06` Task 6 给 `DEEP_TAB_COMPONENTS` 条目定义的可选 `visible(latest, device)` 判定：因为 Task 5、7 让设备的最新值与 SSE `metrics` 事件都不含 `client.*`，只看 `latest` 不够判断，本任务的判定用第二个参数 `device`（`p2-06` 已为此把签名定为 `(latest, device)`，`DeviceDeepSection.vue` 已传 `props.device`，本任务不改它们）。服务端仍然在接口层强制 operator（Task 8），标签页内部再检查一次，以防能力或角色在打开期间变化。

网页代码直接使用 `p1-06` 的模块（`@/api/client`、`@/api/query`、`@/models/metrics`、`@/utils/format`、`@/stores/auth`、`@/composables/useErrorText`、`GlassCard`、`RangeSelect`、`MetricChart`、`@/test/mount`）；只有 `@/models/capabilities`、`components/deep/tabs.ts`、`DeviceDeepSection.vue` 是第 2 期的产物（Task 0 E23、E24）。

**Files:**
- Create: `web/src/models/clients.ts`、`web/src/models/clients.test.ts`
- Create: `web/src/components/deep/ClientsTab.vue`、`web/src/components/deep/ClientsTab.test.ts`
- Create: `web/src/components/deep/tabs.clients.test.ts`
- Modify: `web/src/models/capabilities.ts`（`CAP`、`DEEP_TABS`、`deepTabState`）
- Modify: `web/src/components/deep/tabs.ts`（导入，`DEEP_TAB_COMPONENTS` 末尾追加一项；`DeepTabEntry` 不动）
- Modify: `web/src/i18n/en.json`、`zh-CN.json`（若 G 已执行，另有 `ja.json`；`zh-TW.json` 由生成命令更新）

**Interfaces:**
- Consumes:
  - Task 8 的三条接口与 OpenAPI 结构 `ClientItem`、`ClientList`、`ClientHistory`、`ClientSettings`（Task 8 Step 6 已运行 `gen:api`，`Schemas['ClientList']` 等可用）。
  - `p1-06`：`apiFetch<T>(method, path, body?, opts?)`（`@/api/client`）；`withQuery(path, params)`（`@/api/query`，`URLSearchParams` 编码）；`Schemas`、`type User`、`type Role`（`@/api/types`）；`type ChartSeries = { name: string; points: Array<[number, number | null]> }`（`@/charts/options`）；`RANGES`、`type RangeKey`、`rangeWindow(range, now): { from, to }`（`@/models/metrics`）；`DASH`、`formatBytes`、`formatRate`（`@/utils/format`）；`useAuthStore()` 的 `atLeast(min)`、`replaceUser(u)`（`@/stores/auth`）；`notifyError(err)`（`@/composables/useErrorText`）；组件 `GlassCard`（`title?`，插槽 `default`、`actions`）、`RangeSelect`（`v-model: RangeKey`、`label?`）、`MetricChart`（`title`、`series`、`unit`、`loading?`）；测试用 `mountOptions()`（`@/test/mount`，新的活动 Pinia + 英文 vue-i18n）；`common.loading` 文案。
  - 第 2 期：`CAP`、`hasCap(device, cap)`、`type Device`、`type LatestValue`、`DEEP_TABS`、`deepTabState`（`@/models/capabilities`）；`DeviceDeepSection.vue`（标签栏 `role="tab"`，标签文字为 `deep.tabs.<key>`）。
  - `p2-06` Task 6：`interface DeepTabEntry { key: DeepTab; component: Component; visible?: (latest: LatestValue[], device: Device) => boolean }`、`DEEP_TAB_COMPONENTS: DeepTabEntry[]`（`p2-06` Task 13、`p3-01` Task 12、`p5-01` Task 7 各在末尾追加过一项）；`DeviceDeepSection.vue` 按 `entry.visible(props.latest, props.device)` 过滤并保证选中项在可见列表里。
- Produces:
  ```ts
  // web/src/models/clients.ts
  export type ClientItem = Schemas['ClientItem']
  export type ClientList = Schemas['ClientList']
  export type ClientHistory = Schemas['ClientHistory']
  export type ClientSettings = Schemas['ClientSettings']
  export const CLIENTS_REFRESH_MS = 60_000
  export function clientsTabVisible(device: Pick<Device, 'capabilities'>, canOperate: boolean): boolean
  export function fetchClients(deviceId: number): Promise<ClientList>
  export function fetchClientHistory(deviceId: number, key: string, range: RangeKey, now?: number): Promise<ClientHistory>
  export function saveClientSettings(maskMac: boolean): Promise<ClientSettings>
  export function clientName(c: ClientItem): string        // hostname, else IP, else MAC
  export function historySeries(h: ClientHistory, rxName: string, txName: string): ChartSeries[]
  ```
  标签页键 `clients`（追加在 `DEEP_TAB_COMPONENTS` 末尾，`visible` = 有 `snapshot.clients` 能力且 `atLeast('operator')`），能力字符串 `CAP.snapshotClients = 'snapshot.clients'`，语言包顶层键 `clients` 与 `deep.tabs.clients`。

- [ ] **Step 1: 写失败的测试**

创建 `web/src/models/clients.test.ts`：

```ts
import { beforeEach, describe, expect, it, vi, type Mock } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/client')>()),
  apiFetch: vi.fn(),
}))

import { apiFetch } from '@/api/client'
import {
  clientName,
  clientsTabVisible,
  fetchClientHistory,
  fetchClients,
  historySeries,
  saveClientSettings,
  type ClientItem,
} from './clients'

const item = (over: Partial<ClientItem>): ClientItem => ({
  key: 'a4:83:e7:12:34:56', mac: 'a4:83:e7:12:34:56', ip: '', hostname: '',
  rx_bps: null, tx_bps: null, rx_total: 0, tx_total: 0, last_seen: 0, active: false, ...over,
})

describe('clients model', () => {
  beforeEach(() => (apiFetch as Mock).mockReset().mockResolvedValue({}))

  it('builds the request paths', async () => {
    await fetchClients(5)
    expect(apiFetch).toHaveBeenLastCalledWith('GET', '/api/v1/devices/5/clients')
    await fetchClientHistory(5, 'm-0011223344556677', '1h', 10_000_000)
    expect(apiFetch).toHaveBeenLastCalledWith('GET', '/api/v1/devices/5/clients/history?key=m-0011223344556677&from=6400000&to=10000000')
    await saveClientSettings(true)
    expect(apiFetch).toHaveBeenLastCalledWith('PUT', '/api/v1/system/clients', { mask_mac: true })
  })

  it('shows the tab only to operators on devices that report client data', () => {
    expect(clientsTabVisible({ capabilities: ['snapshot.clients'] }, true)).toBe(true)
    expect(clientsTabVisible({ capabilities: ['snapshot.clients'] }, false)).toBe(false)
    expect(clientsTabVisible({ capabilities: ['snapshot.services'] }, true)).toBe(false)
    expect(clientsTabVisible({ capabilities: [] }, true)).toBe(false)
  })

  it('names a client by host name, then IP, then MAC', () => {
    expect(clientName(item({ hostname: 'alice-iphone', ip: '192.168.1.23' }))).toBe('alice-iphone')
    expect(clientName(item({ ip: '192.168.1.23' }))).toBe('192.168.1.23')
    expect(clientName(item({ mac: 'a4:83:e7:**:**:**' }))).toBe('a4:83:e7:**:**:**')
  })

  it('turns a history into two chart series', () => {
    const s = historySeries({ key: 'k', from: 0, to: 2, rx: [{ ts: 1, avg: 10, max: 12 }], tx: [{ ts: 1, avg: 3, max: 4 }] }, 'Download', 'Upload')
    expect(s).toEqual([
      { name: 'Download', points: [[1, 10]] },
      { name: 'Upload', points: [[1, 3]] },
    ])
  })
})
```

创建 `web/src/components/deep/ClientsTab.test.ts`：

```ts
// @vitest-environment jsdom
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi, type Mock } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/client')>()),
  apiFetch: vi.fn(),
}))

import { apiFetch } from '@/api/client'
import type { Role, User } from '@/api/types'
import type { Device } from '@/models/capabilities'
import { useAuthStore } from '@/stores/auth'
import { mountOptions } from '@/test/mount'
import ClientsTab from './ClientsTab.vue'

const list = {
  mask_mac: false,
  updated_at: 1_790_000_000_000,
  items: [
    { key: 'a4:83:e7:12:34:56', mac: 'a4:83:e7:12:34:56', ip: '192.168.1.23', hostname: 'alice-iphone', rx_bps: 1_048_576, tx_bps: 1024, rx_total: 7e8, tx_total: 5e7, last_seen: 1, active: true },
    { key: '3c:22:fb:aa:bb:01', mac: '3c:22:fb:aa:bb:01', ip: '192.168.1.40', hostname: '', rx_bps: null, tx_bps: null, rx_total: 1.2e8, tx_total: 0, last_seen: 1, active: false },
  ],
}

function device(caps: string[]): Device {
  return { id: 5, capabilities: caps, unsupported: [], agent_version: '0.5.0' } as unknown as Device
}

function user(role: Role): User {
  return { id: 1, username: 'u', role, locale: '', totp_enabled: false, must_change_password: false, disabled: false, created_at: 1 } as User
}

function mountTab(role: Role, caps = ['snapshot.clients']) {
  const opts = mountOptions()
  useAuthStore().replaceUser(user(role))
  return mount(ClientsTab, {
    props: { device: device(caps), latest: [] },
    global: { ...opts.global, stubs: { ...opts.global.stubs, MetricChart: true, RangeSelect: true } },
  })
}

describe('ClientsTab', () => {
  beforeEach(() => {
    ;(apiFetch as Mock).mockReset().mockImplementation(async (method: string, path: string) => {
      if (path.endsWith('/clients')) return structuredClone(list)
      if (path.includes('/clients/history')) return { key: 'k', from: 0, to: 1, rx: [], tx: [] }
      if (path === '/api/v1/system/clients') return { mask_mac: true, retention_hours: 720 }
      throw new Error(`unexpected ${method} ${path}`)
    })
  })

  it('never asks the hub for viewers', async () => {
    const w = mountTab('viewer')
    await flushPromises()
    expect(w.text()).toContain('Per-client traffic is not available')
    expect(apiFetch).not.toHaveBeenCalled()
  })

  it('never asks the hub for devices without client data', async () => {
    const w = mountTab('operator', [])
    await flushPromises()
    expect(w.text()).toContain('Per-client traffic is not available')
    expect(apiFetch).not.toHaveBeenCalled()
  })

  it('ranks active clients and lists this month for operators', async () => {
    const w = mountTab('operator')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/devices/5/clients')
    const ranking = w.get('[data-test="clients-ranking"]').text()
    expect(ranking).toContain('alice-iphone')
    expect(ranking).not.toContain('192.168.1.40')
    const totals = w.get('[data-test="clients-totals"]').text()
    expect(totals).toContain('192.168.1.40')
    expect(totals).toContain('3c:22:fb:aa:bb:01')
    expect(w.find('[data-test="clients-mask"]').exists()).toBe(false)

    await w.get('[data-test="clients-ranking"] button').trigger('click')
    await flushPromises()
    expect((apiFetch as Mock).mock.calls.some(([, p]) => String(p).includes('/clients/history?key=a4%3A83%3Ae7%3A12%3A34%3A56'))).toBe(true)
  })

  it('lets admins hide MAC addresses', async () => {
    const w = mountTab('admin')
    await flushPromises()
    await w.get('[data-test="clients-mask"] input').setValue(true)
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('PUT', '/api/v1/system/clients', { mask_mac: true })
  })
})
```

创建 `web/src/components/deep/tabs.clients.test.ts`（检查真实登记表里那一项的判定）：

```ts
import { createPinia, setActivePinia } from 'pinia'
import { describe, expect, it } from 'vitest'
import type { Role, User } from '@/api/types'
import type { Device } from '@/models/capabilities'
import { useAuthStore } from '@/stores/auth'
import { DEEP_TAB_COMPONENTS } from './tabs'

function device(caps: string[]): Device {
  return { id: 5, capabilities: caps, unsupported: [], agent_version: '0.5.0' } as unknown as Device
}

function user(role: Role): User {
  return { id: 1, username: 'u', role, locale: '', totp_enabled: false, must_change_password: false, disabled: false, created_at: 1 } as User
}

describe('the clients tab entry', () => {
  it('is listed only for operators on devices that report client data', () => {
    setActivePinia(createPinia())
    const visible = DEEP_TAB_COMPONENTS.find((entry) => entry.key === 'clients')?.visible
    expect(visible).toBeTypeOf('function')
    const auth = useAuthStore()
    auth.replaceUser(user('viewer'))
    expect(visible!([], device(['snapshot.clients']))).toBe(false)
    auth.replaceUser(user('operator'))
    expect(visible!([], device(['snapshot.clients']))).toBe(true)
    expect(visible!([], device(['snapshot.services']))).toBe(false)
    auth.replaceUser(user('admin'))
    expect(visible!([], device(['snapshot.clients']))).toBe(true)
  })
})
```

（`DeviceDeepSection` 把 `device` 作为第二个参数传给 `visible` 这件事，已由 `p2-06` Task 6 的 `DeviceDeepSection.test.ts` 用例「passes the device to visible() as the second argument」覆盖，本任务不再另写组件测试。）

- [ ] **Step 2: 运行测试确认失败**

Run: `pnpm --dir web exec vitest run src/models/clients.test.ts src/components/deep/ClientsTab.test.ts src/components/deep/tabs.clients.test.ts`
Expected: FAIL——`Failed to resolve import "./clients"` 与 `"./ClientsTab.vue"`；`tabs.clients.test.ts` 失败（登记表里还没有 `clients`，`visible` 为 `undefined`）。

- [ ] **Step 3: 实现模型**

创建 `web/src/models/clients.ts`：

```ts
import { apiFetch } from '@/api/client'
import { withQuery } from '@/api/query'
import type { Schemas } from '@/api/types'
import type { ChartSeries } from '@/charts/options'
import { CAP, hasCap, type Device } from '@/models/capabilities'
import { rangeWindow, type RangeKey } from '@/models/metrics'

// Per-client router traffic (hub/clients). Every call needs the operator
// role; the hub answers 403 to viewers.

export type ClientItem = Schemas['ClientItem']
export type ClientList = Schemas['ClientList']
export type ClientHistory = Schemas['ClientHistory']
export type ClientSettings = Schemas['ClientSettings']

// The agent reads nlbwmon once a minute.
export const CLIENTS_REFRESH_MS = 60_000

// clientsTabVisible: the agent declares snapshot.clients only while the
// feature is on and nlbwmon works; the data is for operators and above.
export function clientsTabVisible(device: Pick<Device, 'capabilities'>, canOperate: boolean): boolean {
  return canOperate && hasCap(device, CAP.snapshotClients)
}

export function fetchClients(deviceId: number): Promise<ClientList> {
  return apiFetch<ClientList>('GET', `/api/v1/devices/${deviceId}/clients`)
}

export function fetchClientHistory(deviceId: number, key: string, range: RangeKey, now = Date.now()): Promise<ClientHistory> {
  const { from, to } = rangeWindow(range, now)
  return apiFetch<ClientHistory>('GET', withQuery(`/api/v1/devices/${deviceId}/clients/history`, { key, from, to }))
}

export function saveClientSettings(maskMac: boolean): Promise<ClientSettings> {
  return apiFetch<ClientSettings>('PUT', '/api/v1/system/clients', { mask_mac: maskMac })
}

export function clientName(c: ClientItem): string {
  return c.hostname || c.ip || c.mac
}

export function historySeries(h: ClientHistory, rxName: string, txName: string): ChartSeries[] {
  return [
    { name: rxName, points: h.rx.map((p): [number, number] => [p.ts, p.avg]) },
    { name: txName, points: h.tx.map((p): [number, number] => [p.ts, p.avg]) },
  ]
}
```

- [ ] **Step 4: 实现标签页**

创建 `web/src/components/deep/ClientsTab.vue`：

```vue
<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import GlassCard from '@/components/GlassCard.vue'
import MetricChart from '@/components/MetricChart.vue'
import RangeSelect from '@/components/RangeSelect.vue'
import { notifyError } from '@/composables/useErrorText'
import type { Device, LatestValue } from '@/models/capabilities'
import {
  CLIENTS_REFRESH_MS,
  clientName,
  clientsTabVisible,
  fetchClientHistory,
  fetchClients,
  historySeries,
  saveClientSettings,
  type ClientHistory,
  type ClientList,
} from '@/models/clients'
import type { RangeKey } from '@/models/metrics'
import { useAuthStore } from '@/stores/auth'
import { DASH, formatBytes, formatRate } from '@/utils/format'

const props = defineProps<{ device: Device; latest: LatestValue[] }>()
const { t } = useI18n()
const auth = useAuthStore()

// tabs.ts lists this tab only for operators on devices that report client
// data. The check repeats here because the role or the capability can change
// while the tab is open; the hub enforces the role on every request anyway.
const available = computed(() => clientsTabVisible(props.device, auth.atLeast('operator')))
const isAdmin = computed(() => auth.atLeast('admin'))

const list = ref<ClientList | null>(null)
const failed = ref(false)
const selected = ref<string | null>(null)
const range = ref<RangeKey>('24h')
const history = ref<ClientHistory | null>(null)
let timer: ReturnType<typeof setInterval> | undefined

async function load(): Promise<void> {
  try {
    list.value = await fetchClients(props.device.id)
    failed.value = false
  } catch {
    failed.value = true
  }
}

async function loadHistory(): Promise<void> {
  history.value = null
  if (!selected.value) return
  try {
    history.value = await fetchClientHistory(props.device.id, selected.value, range.value)
  } catch (e) {
    notifyError(e)
  }
}

function stop(): void {
  if (timer !== undefined) clearInterval(timer)
  timer = undefined
}

watch(
  [() => props.device.id, available],
  () => {
    stop()
    list.value = null
    selected.value = null
    if (!available.value) return
    void load()
    timer = setInterval(() => void load(), CLIENTS_REFRESH_MS)
  },
  { immediate: true },
)
watch([selected, range], () => void loadHistory())
onBeforeUnmount(stop)

const all = computed(() => list.value?.items ?? [])
const ranking = computed(() => all.value.filter((c) => c.active))
const selectedName = computed(() => {
  const c = all.value.find((x) => x.key === selected.value)
  return c ? clientName(c) : ''
})
const series = computed(() => (history.value ? historySeries(history.value, t('clients.download'), t('clients.upload')) : []))

async function toggleMask(ev: Event): Promise<void> {
  const on = (ev.target as HTMLInputElement).checked
  try {
    await saveClientSettings(on)
    selected.value = null
    await load()
  } catch (e) {
    notifyError(e)
  }
}
</script>

<template>
  <div class="clients">
    <p v-if="!available" class="muted">{{ t('clients.unavailable') }}</p>
    <template v-else>
      <p v-if="failed && !list" class="muted" role="alert">{{ t('clients.loadFailed') }}</p>
      <p v-else-if="!list" class="muted">{{ t('common.loading') }}</p>
      <template v-else>
        <GlassCard :title="t('clients.ranking')" data-test="clients-ranking">
          <template v-if="isAdmin" #actions>
            <label class="clients__mask" data-test="clients-mask">
              <input type="checkbox" :checked="list.mask_mac" @change="toggleMask" />
              {{ t('clients.maskMac') }}
            </label>
          </template>
          <p v-if="ranking.length === 0" class="muted">{{ t('clients.noActive') }}</p>
          <table v-else class="clients__table" :aria-label="t('clients.ranking')">
            <thead>
              <tr>
                <th scope="col">{{ t('clients.client') }}</th>
                <th scope="col" class="clients__num">{{ t('clients.download') }}</th>
                <th scope="col" class="clients__num">{{ t('clients.upload') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="c in ranking" :key="c.key">
                <th scope="row">
                  <button type="button" class="clients__name" @click="selected = c.key">{{ clientName(c) }}</button>
                </th>
                <td class="clients__num">{{ formatRate(c.rx_bps) }}</td>
                <td class="clients__num">{{ formatRate(c.tx_bps) }}</td>
              </tr>
            </tbody>
          </table>
        </GlassCard>

        <GlassCard v-if="selected" :title="t('clients.historyOf', { name: selectedName })">
          <template #actions>
            <RangeSelect v-model="range" />
          </template>
          <MetricChart :title="t('clients.historyOf', { name: selectedName })" :series="series" unit="bps" :loading="history === null" />
        </GlassCard>

        <GlassCard :title="t('clients.periodTotals')" data-test="clients-totals">
          <p class="muted">{{ t('clients.periodNote') }}</p>
          <table class="clients__table" :aria-label="t('clients.periodTotals')">
            <thead>
              <tr>
                <th scope="col">{{ t('clients.client') }}</th>
                <th scope="col">{{ t('clients.mac') }}</th>
                <th scope="col">{{ t('clients.ip') }}</th>
                <th scope="col" class="clients__num">{{ t('clients.download') }}</th>
                <th scope="col" class="clients__num">{{ t('clients.upload') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="c in all" :key="c.key">
                <th scope="row">
                  <button type="button" class="clients__name" @click="selected = c.key">{{ clientName(c) }}</button>
                </th>
                <td><code>{{ c.mac }}</code></td>
                <td>{{ c.ip || DASH }}</td>
                <td class="clients__num">{{ formatBytes(c.rx_total) }}</td>
                <td class="clients__num">{{ formatBytes(c.tx_total) }}</td>
              </tr>
            </tbody>
          </table>
        </GlassCard>
        <p class="muted">{{ t('clients.privacyNote') }}</p>
      </template>
    </template>
  </div>
</template>

<style scoped>
.clients {
  display: flex;
  flex-direction: column;
  gap: var(--ovp-space-4);
}
.clients__mask {
  display: inline-flex;
  align-items: center;
  gap: var(--ovp-space-2);
}
.clients__table {
  width: 100%;
  border-collapse: collapse;
}
.clients__table th,
.clients__table td {
  padding: var(--ovp-space-2);
  text-align: start;
}
.clients__num {
  text-align: end;
  font-variant-numeric: tabular-nums;
}
.clients__table .clients__num {
  text-align: end;
}
.clients__name {
  background: none;
  border: 0;
  padding: 0;
  color: inherit;
  font: inherit;
  text-decoration: underline;
  cursor: pointer;
}
</style>
```

（`--ovp-space-2`/`-4` 是 `p1-06` `tokens.css` 的间距变量，`AuthFrame.vue` 等处在用；若执行时名字不同，`grep -n "\-\-ovp-space" web/src/styles/tokens.css` 后照改。）

- [ ] **Step 5: 登记标签页**

在 `web/src/models/capabilities.ts` 中：

1. `CAP` 对象中加入一项：

```ts
  snapshotClients: 'snapshot.clients',
```

2. 在 `DEEP_TABS` 数组末尾加入 `'clients'`（保留其他计划已加的项，例如 `'router'`、`'traffic'`、`'journal'`）。
3. 在 `deepTabState` 的 `switch (tab)` 中加入：

```ts
    case 'clients':
      // The tab is only listed when the capability is present (tabs.ts);
      // this keeps the state honest if it is rendered anyway.
      return hasCap(device, CAP.snapshotClients) ? 'ok' : 'unsupported'
```

在 `web/src/components/deep/tabs.ts`（`p2-06` Task 6 建立）中只做两处追加，`DeepTabEntry`（`visible?: (latest: LatestValue[], device: Device) => boolean`，`p2-06` 已定义）、已有条目与 `DeviceDeepSection.vue` 都不动：

1. 在现有导入之后加入三行：

```ts
import { clientsTabVisible } from '@/models/clients'
import { useAuthStore } from '@/stores/auth'
import ClientsTab from './ClientsTab.vue'
```

2. 在 `DEEP_TAB_COMPONENTS` 数组的最后一项之后（当前最后一项是 `p5-01` Task 7 的 `{ key: 'journal', component: JournalTab }`；`p5-01` 未执行时是 `p3-01` 的 `router` 项）追加：

```ts
  // Phase 5 plan 3: listed only for operators on devices that report client data.
  { key: 'clients', component: ClientsTab, visible: (_latest, device) => clientsTabVisible(device, useAuthStore().atLeast('operator')) },
```

（`DeviceDeepSection.vue` 已按 `entry.visible(props.latest, props.device)` 过滤。`useAuthStore().atLeast` 读的是 Pinia 的响应式状态，所以角色变化时标签列表会重新计算，`p2-06` 的 `watch` 再把选中项移到仍然可见的标签上。）

- [ ] **Step 6: 文案**

在 `web/src/i18n/en.json` 的 `deep.tabs` 对象中加入 `"clients": "Clients"`，在顶层对象中加入：

```json
  "clients": {
    "ranking": "Current traffic",
    "client": "Client",
    "download": "Download",
    "upload": "Upload",
    "noActive": "No client is transferring data right now.",
    "historyOf": "Traffic of {name}",
    "periodTotals": "This month",
    "periodNote": "Totals since the start of nlbwmon's current accounting period, which begins on the first day of each month unless the router is configured otherwise.",
    "mac": "MAC address",
    "ip": "IP address",
    "maskMac": "Hide the last three parts of MAC addresses",
    "unavailable": "Per-client traffic is not available for this device or for your role.",
    "loadFailed": "Could not load the client list.",
    "privacyNote": "Per-client traffic identifies the devices on your network. Only operators and administrators can see it; it never appears on public status pages, in the Prometheus export or through MCP."
  }
```

在 `web/src/i18n/zh-CN.json` 的 `deep.tabs` 中加入 `"clients": "客户端"`，在顶层加入：

```json
  "clients": {
    "ranking": "当前流量",
    "client": "客户端",
    "download": "下载",
    "upload": "上传",
    "noActive": "目前没有客户端在传输数据。",
    "historyOf": "{name} 的流量",
    "periodTotals": "本月累计",
    "periodNote": "自 nlbwmon 当前记账周期开始以来的累计；除非路由器另有设置，记账周期从每月 1 日开始。",
    "mac": "MAC 地址",
    "ip": "IP 地址",
    "maskMac": "隐藏 MAC 地址后三段",
    "unavailable": "此设备或你的角色无法查看按设备流量。",
    "loadFailed": "无法加载客户端列表。",
    "privacyNote": "按设备流量会识别你网络中的设备，只有 operator 和管理员可以查看；它不会出现在公开状态页、Prometheus 导出或 MCP 中。"
  }
```

若 G 部分已经执行（`web/src/i18n/ja.json` 存在），在 `ja.json` 的 `deep.tabs` 中加入 `"clients": "クライアント"`，在顶层加入：

```json
  "clients": {
    "ranking": "現在のトラフィック",
    "client": "クライアント",
    "download": "ダウンロード",
    "upload": "アップロード",
    "noActive": "現在データを送受信しているクライアントはありません。",
    "historyOf": "{name} のトラフィック",
    "periodTotals": "今月の累計",
    "periodNote": "nlbwmon の現在の集計期間の開始からの累計です。ルーターで別の設定をしていない限り、集計期間は毎月 1 日に始まります。",
    "mac": "MAC アドレス",
    "ip": "IP アドレス",
    "maskMac": "MAC アドレスの後半 3 つを隠す",
    "unavailable": "このデバイスまたはあなたのロールでは、クライアント別トラフィックを表示できません。",
    "loadFailed": "クライアント一覧を読み込めませんでした。",
    "privacyNote": "クライアント別トラフィックはネットワーク上のデバイスを識別します。閲覧できるのはオペレーターと管理者だけで、公開ステータスページ、Prometheus エクスポート、MCP には含まれません。"
  }
```

并运行 `pnpm --dir site run zh-tw:json`（Task 20）重新生成 `web/src/i18n/zh-TW.json`。G 未执行时跳过这两步：G 的 Task 20、23 会覆盖这些键。

- [ ] **Step 7: 运行测试确认通过**

Run: `pnpm --dir web exec vitest run src/models/clients.test.ts src/components/deep/ClientsTab.test.ts src/components/deep/tabs.clients.test.ts`
Expected: 9 个用例全部通过。

Run: `pnpm --dir web run typecheck && pnpm --dir web run test && pnpm --dir web run build`
Expected: 无错误（含 `p1-06` 的 `i18n.test.ts` 键一致性与字面量键检查、`no-cjk.test.ts`、生成类型新鲜度检查，`p2-06` 的 `DeviceDeepSection.test.ts`，以及 `p3-01` 的 `DeviceDeepSection.router.test.ts`）。

- [ ] **Step 8: 提交**

```bash
git add web/src/models/clients.ts web/src/models/clients.test.ts web/src/components/deep web/src/models/capabilities.ts web/src/i18n
git commit -m "feat(web): add the router clients tab, shown to operators on routers that report client data"
```

---

### Task 12: 文档与真机验证

**Files:**
- Create: `site/guide/router-clients.md`、`site/zh/guide/router-clients.md`
- Modify: `site/.vitepress/locales/en.ts`、`site/.vitepress/locales/zh.ts`（侧栏）
- Modify: `site/reference/agent-config.md`、`site/zh/reference/agent-config.md`、`site/reference/hub-config.md`、`site/zh/reference/hub-config.md`
- Create: `docs/verification/v0.5-clients.md`

**Interfaces:**
- Consumes: Task 4、6、8、10 的配置项、接口与包名。
- Produces: 文档页 `/guide/router-clients`（中英）；真机验证记录（验收标准 5）。

- [ ] **Step 1: 英文页**

创建 `site/guide/router-clients.md`：

````markdown
# Per-client traffic on OpenWrt

OmniViewPlus can show how much each device on your network downloads and uploads, measured on an OpenWrt router by [nlbwmon](https://github.com/jow-/nlbwmon). nlbwmon counts bytes per connection from the kernel's connection tracking; it does not capture packets, and OmniViewPlus does not identify application protocols.

::: warning Privacy
This is the only OmniViewPlus feature that collects identifiers of devices on your network: MAC addresses, IP addresses and host names (from the DHCP leases). It is **off by default**. Only turn it on if you are allowed to monitor the devices on that network.
:::

## What is protected

- Only **operators and administrators** see client data. Viewers get `403` from the client endpoints, and no other endpoint (device detail, charts, dashboards, alerts, live updates) contains it.
- Public status pages, the Prometheus export (`/metrics` on the hub and on the agent) and the MCP server never contain client data.
- Administrators can **hide the last three parts of every MAC address** in the panel (Clients tab, checkbox at the top). The setting is `PUT /api/v1/system/clients`.
- Client data has its own retention, **30 days** by default: `OVP_RETENTION_CLIENTS` (hub). Clients that were not seen for that long are deleted together with their MAC address.

## Turn it on

1. Install the optional package (it pulls in `nlbwmon`):

   ```sh
   opkg update && opkg install omniviewplus-agent-clients   # OpenWrt 24.10
   apk update && apk add omniviewplus-agent-clients         # OpenWrt 25.12
   ```

2. In LuCI open **Services → OmniViewPlus**. With the package installed the settings include **Report per-client traffic**: tick it, read the explanation and confirm, then **Save & Apply**. Without LuCI:

   ```sh
   uci set omniviewplus.main.clients=1 && uci commit omniviewplus && /etc/init.d/omniviewplus reload
   ```

3. Within about two minutes the router's device page in the panel gets a **Clients** tab with the current ranking. The tab appears only for operators and administrators, and only on routers that report client data.

## What you see

| Metric | Meaning |
|---|---|
| `client.rx_bps` / `client.tx_bps` | Download / upload of the client in bytes per second (averaged over a minute) |
| `client.rx_total` / `client.tx_total` | Bytes in nlbwmon's current accounting period, which starts on the 1st of each month unless you changed `database_interval` in `/etc/config/nlbwmon` |

The agent reports the **64 busiest clients** of each router; host names come from `/tmp/dhcp.leases` (`OVP_CLIENTS_LEASES`).

## Turn it off

Untick the option in LuCI, or `uci set omniviewplus.main.clients=0`. Removing the package also turns it off. Data already on the hub is deleted by the retention period.

## Resource use

The agent runs `nlbw` once a minute; with the feature on its resident memory grows by at most about 3 MB (see the verification record in the repository).
````

- [ ] **Step 2: 中文页**

创建 `site/zh/guide/router-clients.md`：

````markdown
# OpenWrt 按设备流量

OmniViewPlus 可以显示网络中每台设备的下载量和上传量，数据由 OpenWrt 路由器上的 [nlbwmon](https://github.com/jow-/nlbwmon) 统计。nlbwmon 根据内核的连接跟踪按连接计数，不抓包；OmniViewPlus 也不识别应用层协议。

::: warning 隐私
这是 OmniViewPlus 唯一会采集你网络中设备标识的功能：MAC 地址、IP 地址和主机名（来自 DHCP 租约）。它**默认关闭**。只有在你有权监控该网络中的设备时才开启。
:::

## 保护措施

- 只有 **operator 和管理员** 能看到客户端数据。viewer 访问客户端接口得到 `403`，其他任何接口（设备详情、曲线、看板、告警、实时更新）都不含这些数据。
- 公开状态页、Prometheus 导出（服务端与采集端的 `/metrics`）和 MCP 服务都不含客户端数据。
- 管理员可以在面板中**隐藏每个 MAC 地址的后三段**（「客户端」标签页顶部的复选框），对应接口 `PUT /api/v1/system/clients`。
- 客户端数据有单独的保留期，默认 **30 天**：服务端配置 `OVP_RETENTION_CLIENTS`。超过保留期未出现的客户端连同其 MAC 地址一起删除。

## 开启

1. 安装可选包（会自动安装 `nlbwmon`）：

   ```sh
   opkg update && opkg install omniviewplus-agent-clients   # OpenWrt 24.10
   apk update && apk add omniviewplus-agent-clients         # OpenWrt 25.12
   ```

2. 在 LuCI 中打开 **服务 → OmniViewPlus**。装好该包后，设置中多出 **上报按设备流量**：勾选它，阅读说明并确认，然后 **保存并应用**。没有 LuCI 时：

   ```sh
   uci set omniviewplus.main.clients=1 && uci commit omniviewplus && /etc/init.d/omniviewplus reload
   ```

3. 大约两分钟内，面板中该路由器的设备页出现 **客户端** 标签页，显示当前排行。该标签页只对 operator 和管理员显示，且只出现在上报了客户端数据的路由器上。

## 显示的内容

| 指标 | 含义 |
|---|---|
| `client.rx_bps` / `client.tx_bps` | 该客户端的下载 / 上传速率（字节每秒，按分钟平均） |
| `client.rx_total` / `client.tx_total` | nlbwmon 当前记账周期内的字节数；除非修改了 `/etc/config/nlbwmon` 的 `database_interval`，周期从每月 1 日开始 |

每台路由器上报**流量最大的 64 个客户端**；主机名取自 `/tmp/dhcp.leases`（`OVP_CLIENTS_LEASES`）。

## 关闭

在 LuCI 中取消勾选，或执行 `uci set omniviewplus.main.clients=0`。卸载该包也会关闭此功能。服务端已有的数据按保留期删除。

## 资源占用

采集端每分钟执行一次 `nlbw`；开启后常驻内存最多增加约 3MB（见仓库中的验证记录）。
````

- [ ] **Step 3: 侧栏与配置参考**

在 `site/.vitepress/locales/en.ts` 侧栏 `Using OmniViewPlus` 组的 `items` 中、`FAQ` 之前加入 `{ text: 'Per-client traffic on OpenWrt', link: '/guide/router-clients' },`；在 `zh.ts` 侧栏 `使用` 组中、`常见问题` 之前加入 `{ text: 'OpenWrt 按设备流量', link: '/zh/guide/router-clients' },`。

在 `site/reference/agent-config.md` 的配置表末尾加入两行：

```markdown
| `OVP_CLIENTS` | `--clients` | `clients` | `false` | OpenWrt only: report per-client traffic measured by nlbwmon (needs the `omniviewplus-agent-clients` package). See [Per-client traffic](../guide/router-clients.md). |
| `OVP_CLIENTS_LEASES` | `--clients-leases` | `clients_leases` | `/tmp/dhcp.leases` | dnsmasq lease file used for client host names. |
```

`site/zh/reference/agent-config.md` 加入：

```markdown
| `OVP_CLIENTS` | `--clients` | `clients` | `false` | 仅 OpenWrt：上报由 nlbwmon 统计的按设备流量（需要 `omniviewplus-agent-clients` 包），见[按设备流量](../guide/router-clients.md)。 |
| `OVP_CLIENTS_LEASES` | `--clients-leases` | `clients_leases` | `/tmp/dhcp.leases` | 取客户端主机名的 dnsmasq 租约文件。 |
```

`site/reference/hub-config.md` 的配置表在 `OVP_RETENTION_AUDIT` 之后加入：

```markdown
| `OVP_RETENTION_CLIENTS` | `retention.clients` | `720h` | Retention of per-client router traffic (at least `1h`). |
```

`site/zh/reference/hub-config.md` 加入：

```markdown
| `OVP_RETENTION_CLIENTS` | `retention.clients` | `720h` | 按设备流量的保留期（至少 `1h`）。 |
```

（表格列数与各页现有表头一致；若现有表头列不同，按现有列填写同样的内容。）

Run: `pnpm --dir site run check && pnpm --dir site run build`
Expected: `check-docs: OK (…)`，构建成功。

- [ ] **Step 4: 真机验证记录**

创建 `docs/verification/v0.5-clients.md`：

```markdown
# v0.5 按设备流量：真机验证记录

对应第 5 期规格第 6 节与验收标准 5。每项填写设备型号、OpenWrt 版本、日期与结果；未做的项写「未验证」。

## 环境

| 项 | 值 |
|---|---|
| 路由器型号 / 架构 | |
| OpenWrt 版本 | |
| 采集端版本（完整版或精简版） | |
| nlbwmon 版本 | |
| 客户端数量 | |

## 内存（验收标准 5：增加不超过约 3MB）

1. 关闭功能（`omniviewplus.main.clients=0`），重启服务，运行 30 分钟后记录：`grep VmRSS /proc/$(pidof ovp-agent)/status`
2. 开启功能，重启服务，运行 60 分钟后再记录一次。
3. 差值 ≤ 3072 kB 为通过。

| 状态 | VmRSS（kB） |
|---|---|
| 关闭 | |
| 开启 | |
| 差值 | |

## 隐私

| 检查 | 方法 | 结果 |
|---|---|---|
| 默认关闭 | 安装 `omniviewplus-agent-clients` 后 `uci get omniviewplus.main.clients` 为 `0`，面板中该路由器没有「客户端」标签页 | |
| LuCI 说明 | 「服务 → OmniViewPlus」只在装了可选包后出现「上报按设备流量」；勾选时出现隐私说明，点「取消」后开关恢复未勾选；卸载该包后开关消失 | |
| viewer 不可见 | 开启后，用 viewer 账号打开该路由器的设备页，没有「客户端」标签页（operator 账号有）；`curl -H "Authorization: Bearer <viewer 令牌>" <hub>/api/v1/devices/<id>/clients` 返回 403 | |
| Prometheus 导出 | `curl -H "Authorization: Bearer <read 令牌>" <hub>/metrics \| grep -c client` 为 0 | |
| 公开状态页 | 把该路由器加入一个已发布的状态页，`curl <hub>/api/v1/public/status/<slug>` 中没有任何 MAC 与主机名 | |
| 隐藏 MAC 后三段 | 管理员勾选后，operator 看到的 MAC 形如 `aa:bb:cc:**:**:**` | |
| 保留期 | 用 `OVP_RETENTION_CLIENTS=1h` 启动测试服务端，客户端离线 1 小时后其序列消失 | |
```

- [ ] **Step 5: 提交**

```bash
git add site docs/verification/v0.5-clients.md
git commit -m "docs: document per-client traffic and its privacy rules"
```

---

# 第二部分 F：FreeBSD 采集端

F 部分的出发点：第 1 期代码已经能在 `GOOS=freebsd` 下编译（采集器只按 `runtime.GOOS` 分支，构建标签都有 `!X` 兜底），gopsutil v4 在 FreeBSD 上纯 Go 实现 `host`、`disk`、`diskio`、`net` 四个采集器用到的全部函数（`diskio` 的繁忙度来自 devstat 的 `IoTime`）。因此 F 不需要新的采集器代码，只补：FreeBSD 的默认路径与机器 ID、磁盘与网卡过滤、rc.d 服务管理、发布物、安装脚本与 CI。第 2 期深度采集器在 FreeBSD 上的支持情况沿用已有的注册规则：`sensors`、`pools`、`containers`、`services` 注册为「全部不支持」的占位，`gpu`、`smart` 在找不到 `nvidia-smi`、`smartctl` 时声明不支持；第 5 期的 `clients`、`journal` 只在 Linux 上注册真实采集器。

### Task 13: FreeBSD 平台细节（路径、机器 ID、磁盘与网卡过滤）

**Files:**
- Modify: `agent/config/config.go`（整体替换 `defaultPath`、`defaultStateDir`）
- Create: `agent/config/defaults_freebsd_test.go`
- Create: `agent/state/machineid_freebsd.go`、`agent/state/machineid_freebsd_test.go`
- Modify: `agent/state/machineid_other.go`（整个文件）
- Modify: `agent/collector/disk.go`（整体替换 `pseudoFS`）、`agent/collector/diskio.go`（整体替换 `init`，新增 `freebsdWholeDisk`）
- Create: `agent/collector/freebsd_test.go`
- Modify: `agent/internal/nic/nic.go`（整体替换 `virtualPrefixes` 与 `Virtual`）
- Create: `agent/internal/nic/freebsd_test.go`

**Interfaces:**
- Consumes: `p1-02` 的 `defaultPath(goos, programData string) string`、`defaultStateDir(goos, programData string) string`、`winBase`、`machineID() string`（按平台文件实现）、`realFS(fstype string) bool`、`diskioCollector{goos, counters, wholeDisk, prev}`、`linuxWholeDisk(sys string) func(string) bool`、`nic.Virtual(name string) bool`、`isLoN`；`golang.org/x/sys/unix`（白名单内）。
- Produces:
  - FreeBSD 默认配置文件 `/usr/local/etc/ovp-agent/config.yaml`、状态目录 `/var/db/ovp-agent`。
  - FreeBSD 机器 ID：sysctl `kern.hostuuid`，取不到时读 `/etc/hostid`，都没有时沿用随机 ID 回退。
  - `func freebsdWholeDisk(name string) bool`（包 `collector`）：`kern.devstat` 中的整盘（`ada0`、`da1`、`nvd0`、`nda0`、`vtbd0` 等），排除 `cd*`、`pass*`、`md*`。
  - 新的伪文件系统：`fdescfs`、`procfs`、`linprocfs`、`linsysfs`、`nullfs`、`mqueuefs`。
  - 新的虚拟网卡：前缀 `bridge`、`epair`、`tap`、`vm-`、`pflog`、`pfsync`、`ipfw`，以及名字 `enc0`。

- [ ] **Step 1: 写失败的测试**

创建 `agent/config/defaults_freebsd_test.go`：

```go
package config

import "testing"

func TestFreeBSDDefaults(t *testing.T) {
	if got := defaultPath("freebsd", ""); got != "/usr/local/etc/ovp-agent/config.yaml" {
		t.Errorf("defaultPath(freebsd) = %q", got)
	}
	if got := defaultStateDir("freebsd", ""); got != "/var/db/ovp-agent" {
		t.Errorf("defaultStateDir(freebsd) = %q", got)
	}
	if got := defaultPath("linux", ""); got != "/etc/ovp-agent/config.yaml" {
		t.Errorf("defaultPath(linux) changed: %q", got)
	}
}
```

创建 `agent/state/machineid_freebsd_test.go`：

```go
//go:build freebsd

package state

import "testing"

func TestMachineIDFreeBSD(t *testing.T) {
	id := machineID()
	if len(id) < 32 {
		t.Fatalf("machineID() = %q; want kern.hostuuid or /etc/hostid", id)
	}
	if id != machineID() {
		t.Error("machineID() is not stable")
	}
}
```

创建 `agent/collector/freebsd_test.go`：

```go
package collector

import "testing"

func TestFreeBSDWholeDisk(t *testing.T) {
	for _, n := range []string{"ada0", "ada12", "da1", "nvd0", "nda0", "vtbd0", "xbd0", "mmcsd0", "mfid0"} {
		if !freebsdWholeDisk(n) {
			t.Errorf("freebsdWholeDisk(%q) = false", n)
		}
	}
	for _, n := range []string{"cd0", "pass0", "pass3", "md0", "ada0p1", "da0s1", "nvd0p2", ""} {
		if freebsdWholeDisk(n) {
			t.Errorf("freebsdWholeDisk(%q) = true", n)
		}
	}
}

func TestFreeBSDPseudoFilesystems(t *testing.T) {
	for _, fs := range []string{"devfs", "fdescfs", "procfs", "linprocfs", "linsysfs", "nullfs", "mqueuefs", "tmpfs"} {
		if realFS(fs) {
			t.Errorf("realFS(%q) = true", fs)
		}
	}
	for _, fs := range []string{"ufs", "zfs", "msdosfs", "ext2fs"} {
		if !realFS(fs) {
			t.Errorf("realFS(%q) = false", fs)
		}
	}
}
```

创建 `agent/internal/nic/freebsd_test.go`：

```go
package nic

import "testing"

func TestVirtualFreeBSD(t *testing.T) {
	for _, n := range []string{"lo0", "bridge0", "epair0a", "epair3b", "tap0", "vm-public", "pflog0", "pfsync0", "ipfw0", "enc0"} {
		if !Virtual(n) {
			t.Errorf("Virtual(%q) = false", n)
		}
	}
	for _, n := range []string{"em0", "igb1", "ix0", "vtnet0", "re0", "ixl2", "lagg0", "vlan10", "wg0", "ovpns1", "encx0"} {
		if Virtual(n) {
			t.Errorf("Virtual(%q) = true", n)
		}
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./agent/config/ ./agent/collector/ ./agent/internal/nic/ -run 'FreeBSD'`
Expected: FAIL（`defaultPath(freebsd) = "/etc/ovp-agent/config.yaml"`；`undefined: freebsdWholeDisk`；`realFS("fdescfs") = true`；`Virtual("bridge0") = false`）。

- [ ] **Step 3: 实现**

把 `agent/config/config.go` 中的 `defaultPath` 与 `defaultStateDir` 整个替换为：

```go
func defaultPath(goos, programData string) string {
	switch goos {
	case "windows":
		return winBase(programData) + `\config.yaml`
	case "darwin", "freebsd":
		// Third-party software keeps its configuration under /usr/local/etc
		// on macOS (Homebrew convention) and FreeBSD (hier(7)).
		return "/usr/local/etc/ovp-agent/config.yaml"
	default:
		return "/etc/ovp-agent/config.yaml"
	}
}

func defaultStateDir(goos, programData string) string {
	switch goos {
	case "windows":
		return winBase(programData)
	case "darwin":
		return "/usr/local/var/ovp-agent"
	case "freebsd":
		return "/var/db/ovp-agent" // hier(7): persistent state of services
	default:
		return "/var/lib/ovp-agent"
	}
}
```

把 `agent/state/machineid_other.go` 整个替换为：

```go
//go:build !linux && !windows && !darwin && !freebsd

package state

func machineID() string { return "" }
```

创建 `agent/state/machineid_freebsd.go`：

```go
//go:build freebsd

package state

import (
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// machineID reads kern.hostuuid, which rc.d/hostid sets at boot from the
// SMBIOS UUID (or a generated UUID kept in /etc/hostid).
func machineID() string {
	if id, err := unix.Sysctl("kern.hostuuid"); err == nil {
		id = strings.TrimSpace(id)
		if id != "" && id != "00000000-0000-0000-0000-000000000000" {
			return id
		}
	}
	b, err := os.ReadFile("/etc/hostid")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
```

把 `agent/collector/disk.go` 中的 `pseudoFS` 整个替换为：

```go
// pseudoFS lists filesystem types that are not real storage.
var pseudoFS = map[string]bool{
	"tmpfs": true, "devtmpfs": true, "overlay": true, "overlayfs": true, "aufs": true,
	"squashfs": true, "ramfs": true, "rootfs": true, "proc": true, "sysfs": true,
	"devfs": true, "devpts": true, "cgroup": true, "cgroup2": true, "autofs": true,
	"debugfs": true, "tracefs": true, "securityfs": true, "pstore": true, "bpf": true,
	"configfs": true, "fusectl": true, "hugetlbfs": true, "mqueue": true,
	"binfmt_misc": true, "nsfs": true, "efivarfs": true, "rpc_pipefs": true,
	"selinuxfs": true, "fuse.lxcfs": true, "iso9660": true, "udf": true, "none": true,
	// FreeBSD: descriptor, process and Linux-emulation filesystems, message
	// queues, and nullfs re-mounts that would count a filesystem twice.
	"fdescfs": true, "procfs": true, "linprocfs": true, "linsysfs": true,
	"nullfs": true, "mqueuefs": true,
}
```

把 `agent/collector/diskio.go` 中的 `init` 整个替换为下面的内容，并在其后加入 `freebsdDisk` 与 `freebsdWholeDisk`（导入 `"regexp"`）：

```go
func init() {
	whole := func(string) bool { return true }
	switch runtime.GOOS {
	case "linux":
		sys := os.Getenv("HOST_SYS") // set when /sys of the host is mounted elsewhere (containers)
		if sys == "" {
			sys = "/sys"
		}
		whole = linuxWholeDisk(sys)
	case "freebsd":
		whole = freebsdWholeDisk
	}
	Register(&diskioCollector{
		goos: runtime.GOOS,
		counters: func(ctx context.Context) (map[string]disk.IOCountersStat, error) {
			return disk.IOCountersWithContext(ctx)
		},
		wholeDisk: whole,
		prev:      map[string]*ioState{},
	})
}

// freebsdDisk matches the disk drivers listed by kern.devstat. Optical
// drives (cd*), CAM pass-through devices (pass*) and memory disks (md*)
// appear there too but are not storage worth charting.
var freebsdDisk = regexp.MustCompile(`^(ada|da|nvd|nda|vtbd|xbd|mmcsd|mfid|mfisyspd|aacd|amrd|ipsd|twed)[0-9]+$`)

func freebsdWholeDisk(name string) bool { return freebsdDisk.MatchString(name) }
```

把 `agent/internal/nic/nic.go` 中的 `virtualPrefixes` 与 `Virtual` 整个替换为：

```go
// Prefixes of interface names that are virtual plumbing rather than links
// worth charting. docker*, veth* and br-* come from spec section 5; the rest
// are the same kind of interface on other stacks.
var virtualPrefixes = []string{
	"docker", "veth", "br-", "virbr", "cni", "flannel", "cali", "kube-ipvs",
	"dummy", "ifb", "gif", "stf", "awdl", "llw", "anpi",
	// FreeBSD: if_bridge, jail epair pairs, bhyve tap devices, vm-bhyve
	// switches, and the pf/ipfw logging and state-sync pseudo-interfaces.
	"bridge", "epair", "tap", "vm-", "pflog", "pfsync", "ipfw",
}

// virtualNames are virtual interfaces matched by their full name.
var virtualNames = map[string]bool{
	"enc0": true, // FreeBSD IPsec enc(4)
}

// Virtual reports whether name is a loopback or virtual interface.
func Virtual(name string) bool {
	n := strings.ToLower(name)
	if n == "lo" || isLoN(n) || virtualNames[n] || strings.Contains(n, "loopback") ||
		strings.Contains(n, "isatap") || strings.Contains(n, "teredo") {
		return true
	}
	for _, p := range virtualPrefixes {
		if strings.HasPrefix(n, p) {
			return true
		}
	}
	return false
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./agent/... && GOOS=freebsd GOARCH=amd64 go vet ./agent/... && GOOS=freebsd GOARCH=amd64 go build -o /dev/null ./agent/cmd/ovp-agent`
Expected: 全部 `ok`；`vet` 与 `build` 无输出。（`TestMachineIDFreeBSD` 只在 FreeBSD 上编译，由 Task 17 的虚拟机任务运行。）

- [ ] **Step 5: 提交**

```bash
git add agent/config agent/state agent/collector/disk.go agent/collector/diskio.go agent/collector/freebsd_test.go agent/internal/nic
git commit -m "feat(agent): FreeBSD paths, machine id, disk and interface filters"
```

---

### Task 14: rc.d 服务（`ovp-agent install` 支持 FreeBSD）

**Files:**
- Create: `agent/cmd/ovp-agent/service_rcd.go`、`agent/cmd/ovp-agent/service_rcd_test.go`
- Modify: `agent/cmd/ovp-agent/service_unix.go`

**Interfaces:**
- Consumes: Task 13 的 FreeBSD 默认路径；`p1-02` Task 19 的 `system{root, goos, euid, run, has}`、`s.manager()`、`s.install`、`s.uninstall`、`s.write`、`s.exists`、`s.path`、`s.link`、`binaryPath`、`ensureUser`、`removeBinary`（已被 `p3-04` Task 5 改写）、常量 `serviceName`、`serviceUser`、`ownedBinDir`、`ownedBinPath`、`localBinPath`、`mgrSystemd`、`mgrOpenRC`、`mgrProcd`、`mgrLaunchd`；测试装配 `fakeSystem(t, goos string, tools []string, markers ...string) (*system, *recorder)`、`testConfig()`、`readFile`、`wantLines`、`wantCmds`、`testExe`；`meta.Name`。
- Produces:
  ```go
  const (
      mgrRCD        = "rcd"
      rcdName       = "ovp_agent"                       // rc.d service and rc.conf variable prefix
      rcdScriptPath = "/usr/local/etc/rc.d/ovp_agent"
  )
  func usesOwnedDir(mgr string) bool                     // systemd, OpenRC, rc.d: /opt/ovp-agent + service user
  func rcdScript(exe, cfgPath string) string
  ```
  FreeBSD 上 `ovp-agent install`：用 `pw useradd` 建专用用户 `ovp-agent`，二进制放 `/opt/ovp-agent/ovp-agent`（服务账号拥有，`/usr/local/bin/ovp-agent` 为符号链接），写 rc.d 脚本，`sysrc ovp_agent_enable=YES`，`service ovp_agent stop`（忽略失败）后 `service ovp_agent start`。服务经 `daemon(8)` 运行：`-r -R 5` 退出后 5 秒重启（自升级以退出码 10 退出，依赖重启），`-P` 写监督进程 PID 供 `rc.subr` 判断，`-u ovp-agent` 降权，`-S -T ovp-agent` 输出进 syslog。`uninstall`：`service ovp_agent onestop`、`sysrc -x ovp_agent_enable`、删除脚本与 `/opt/ovp-agent`，保留配置、状态目录与用户。

- [ ] **Step 1: 写失败的测试**

创建 `agent/cmd/ovp-agent/service_rcd_test.go`：

```go
//go:build !windows

package main

import (
	"os"
	"testing"

	"github.com/tsix2019/omniviewplus/agent/config"
)

func freebsdConfig() *config.Config {
	cfg := testConfig()
	cfg.Path = "/usr/local/etc/ovp-agent/config.yaml"
	cfg.StateDir = "/var/db/ovp-agent"
	return cfg
}

func TestInstallRCD(t *testing.T) {
	s, rec := fakeSystem(t, "freebsd", nil)
	if _, err := s.install(freebsdConfig(), testExe); err != nil {
		t.Fatal(err)
	}
	wantLines(t, readFile(t, s, "/usr/local/etc/rc.d/ovp_agent"),
		"#!/bin/sh",
		"# PROVIDE: ovp_agent",
		"# REQUIRE: LOGIN NETWORKING",
		"# KEYWORD: shutdown",
		". /etc/rc.subr",
		`name="ovp_agent"`,
		`rcvar="ovp_agent_enable"`,
		"load_rc_config $name",
		`: ${ovp_agent_enable:="NO"}`,
		`: ${ovp_agent_config:="/usr/local/etc/ovp-agent/config.yaml"}`,
		`pidfile="/var/run/${name}.pid"`,
		`command="/usr/sbin/daemon"`,
		`command_args="-r -R 5 -P ${pidfile} -u ovp-agent -S -T ovp-agent /opt/ovp-agent/ovp-agent run --config ${ovp_agent_config}"`,
		`run_rc_command "$1"`,
	)
	if info, err := os.Stat(s.path("/usr/local/etc/rc.d/ovp_agent")); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("rc.d script mode = %v, %v; want 0755", info.Mode().Perm(), err)
	}
	if target, err := os.Readlink(s.path("/usr/local/bin/ovp-agent")); err != nil || target != "/opt/ovp-agent/ovp-agent" {
		t.Errorf("symlink = %q, %v", target, err)
	}
	wantCmds(t, rec,
		"id -u ovp-agent",
		"pw useradd -n ovp-agent -c OmniViewPlus agent -d /nonexistent -s /usr/sbin/nologin",
		"chown -R ovp-agent:ovp-agent "+s.path("/opt/ovp-agent"),
		"chown root:ovp-agent "+s.path("/usr/local/etc/ovp-agent/config.yaml"),
		"chown -R ovp-agent:ovp-agent "+s.path("/var/db/ovp-agent"),
		"sysrc ovp_agent_enable=YES",
		"service ovp_agent stop",
		"service ovp_agent start",
	)
}

func TestUninstallRCD(t *testing.T) {
	s, rec := fakeSystem(t, "freebsd", nil, "usr/local/etc/rc.d/ovp_agent", "opt/ovp-agent/ovp-agent")
	if _, err := s.uninstall(); err != nil {
		t.Fatal(err)
	}
	if s.exists("/usr/local/etc/rc.d/ovp_agent") || s.exists("/opt/ovp-agent") {
		t.Error("uninstall left the rc.d script or /opt/ovp-agent behind")
	}
	wantCmds(t, rec, "service ovp_agent onestop", "sysrc -x ovp_agent_enable")
}

func TestFreeBSDUsesRCD(t *testing.T) {
	// FreeBSD is recognised before any Linux marker is looked at.
	s, _ := fakeSystem(t, "freebsd", nil, "run/systemd/system")
	if mgr, err := s.manager(); err != nil || mgr != mgrRCD {
		t.Errorf("manager() = %q, %v; want rcd", mgr, err)
	}
	if binaryPath(mgrRCD) != "/opt/ovp-agent/ovp-agent" || !usesOwnedDir(mgrRCD) {
		t.Error("rc.d must run the binary from the service-owned /opt/ovp-agent")
	}
}
```

（`testConfig()` 返回 `*config.Config`，因此导入 `agent/config`。`fakeSystem` 的 `markers` 参数会在临时根目录下创建这些文件，`TestUninstallInitScripts` 也是这样用的；若 Task 0 F5 发现它只建空目录，改为先 `s.write("/usr/local/etc/rc.d/ovp_agent", "x", 0o755)`。）

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./agent/cmd/ovp-agent/ -run 'RCD|FreeBSDUsesRCD'`
Expected: 编译失败，`undefined: mgrRCD`、`undefined: usesOwnedDir`。

- [ ] **Step 3: 实现**

创建 `agent/cmd/ovp-agent/service_rcd.go`：

```go
//go:build !windows

package main

import "github.com/tsix2019/omniviewplus/proto/meta"

const (
	mgrRCD        = "rcd"
	rcdName       = "ovp_agent" // rc.d names cannot contain "-"
	rcdScriptPath = "/usr/local/etc/rc.d/" + rcdName
)

// usesOwnedDir reports whether the manager runs the agent as the dedicated
// user from the service-owned /opt/ovp-agent (needed by the self-upgrade).
func usesOwnedDir(mgr string) bool {
	return mgr == mgrSystemd || mgr == mgrOpenRC || mgr == mgrRCD
}

// rcdScript returns the FreeBSD rc.d script. daemon(8) supervises the agent:
// -r/-R restart it after it exits (the self-upgrade exits with code 10 and
// relies on that), -P writes the supervisor's pid for rc.subr (its process
// title starts with "daemon:", which check_pidfile accepts for
// procname=/usr/sbin/daemon), -u drops to the service user and -S/-T send
// the output to syslog. Paths with spaces are not supported here.
func rcdScript(exe, cfgPath string) string {
	return `#!/bin/sh
#
# PROVIDE: ` + rcdName + `
# REQUIRE: LOGIN NETWORKING
# KEYWORD: shutdown
#
# ` + meta.Name + ` agent. Enable with: sysrc ` + rcdName + `_enable=YES

. /etc/rc.subr

name="` + rcdName + `"
rcvar="` + rcdName + `_enable"

load_rc_config $name

: ${` + rcdName + `_enable:="NO"}
: ${` + rcdName + `_config:="` + cfgPath + `"}

pidfile="/var/run/${name}.pid"
command="/usr/sbin/daemon"
command_args="-r -R 5 -P ${pidfile} -u ` + serviceUser + ` -S -T ` + serviceName + ` ` + exe + ` run --config ${` + rcdName + `_config}"

run_rc_command "$1"
`
}
```

在 `agent/cmd/ovp-agent/service_unix.go` 中：

1. 把 `func (s *system) manager() (string, error)` 整个替换为：

```go
func (s *system) manager() (string, error) {
	switch {
	case s.goos == "darwin":
		return mgrLaunchd, nil
	case s.goos == "freebsd":
		return mgrRCD, nil
	case s.exists("/etc/openwrt_release"), s.exists("/sbin/procd"):
		return mgrProcd, nil
	case s.exists("/run/systemd/system"):
		return mgrSystemd, nil
	case s.exists("/sbin/openrc-run"), s.exists("/usr/sbin/openrc-run"):
		return mgrOpenRC, nil
	}
	return "", errors.New(`no supported service manager found (systemd, OpenRC, procd, launchd, rc.d); start "ovp-agent run" from your own supervisor instead`)
}
```

2. 在 `install` 中把 `dedicatedUser := mgr == mgrSystemd || mgr == mgrOpenRC` 替换为 `dedicatedUser := usesOwnedDir(mgr)`；在 `install` 的 `switch mgr {` 中、`case mgrLaunchd:` 之前插入：

```go
	case mgrRCD:
		if err := s.write(rcdScriptPath, rcdScript(exe, cfg.Path), 0o755); err != nil {
			return "", err
		}
		if err := s.run("sysrc", rcdName+"_enable=YES"); err != nil {
			return "", err
		}
		s.run("service", rcdName, "stop") // fails when it is not running; that is fine
		if err := s.run("service", rcdName, "start"); err != nil {
			return "", err
		}
```

3. 把 `binaryPath` 整个替换为：

```go
// binaryPath is where the service binary lives under the given manager.
func binaryPath(mgr string) string {
	switch mgr {
	case mgrSystemd, mgrOpenRC, mgrRCD:
		return ownedBinPath
	case mgrProcd:
		return openwrtBinPath
	}
	return localBinPath
}
```

4. 在 `removeBinary` 中把第一行条件 `if mgr != mgrSystemd && mgr != mgrOpenRC {` 替换为 `if !usesOwnedDir(mgr) {`（函数其余部分保持 `p3-04` 改写后的样子）。

5. 把 `ensureUser` 整个替换为：

```go
// ensureUser creates the unprivileged service account if it is missing.
func (s *system) ensureUser() error {
	if s.run("id", "-u", serviceUser) == nil {
		return nil
	}
	if s.goos == "freebsd" {
		// pw(8) also creates a group with the same name.
		return s.run("pw", "useradd", "-n", serviceUser, "-c", meta.Name+" agent",
			"-d", "/nonexistent", "-s", "/usr/sbin/nologin")
	}
	if s.has("useradd") {
		return s.run("useradd", "--system", "--user-group", "--no-create-home",
			"--home-dir", "/nonexistent", "--shell", "/usr/sbin/nologin", serviceUser)
	}
	// BusyBox (Alpine and other small systems).
	if err := s.run("addgroup", "-S", serviceUser); err != nil {
		return err
	}
	return s.run("adduser", "-S", "-D", "-H", "-h", "/nonexistent", "-s", "/sbin/nologin", "-G", serviceUser, serviceUser)
}
```

6. 在 `uninstall` 中，把选择定义文件的 `switch mgr { … }` 整个替换为：

```go
	file := initScriptPath
	switch mgr {
	case mgrSystemd:
		file = systemdUnitPath
	case mgrLaunchd:
		file = launchdPlistPath
	case mgrRCD:
		file = rcdScriptPath
	}
```

并在停止服务的 `switch mgr {` 中、`case mgrLaunchd:` 之前插入：

```go
	case mgrRCD:
		s.run("service", rcdName, "onestop")
		s.run("sysrc", "-x", rcdName+"_enable")
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./agent/cmd/ovp-agent/ && GOOS=freebsd go vet ./agent/cmd/ovp-agent/ && GOOS=linux go vet ./agent/cmd/ovp-agent/ && GOOS=darwin go vet ./agent/cmd/ovp-agent/`
Expected: `ok`，`vet` 无输出；第 1 期与 `p3-04` 的全部安装、卸载测试仍通过（它们的命令序列不变）。

- [ ] **Step 5: 提交**

```bash
git add agent/cmd/ovp-agent/service_rcd.go agent/cmd/ovp-agent/service_rcd_test.go agent/cmd/ovp-agent/service_unix.go
git commit -m "feat(agent): install as an rc.d service on FreeBSD"
```

---

### Task 15: 发布物：白名单、GoReleaser、CI 计数

**Files:**
- Modify: `hub/update/`（`agentFileRe` 所在文件，Task 0 F6）
- Create: `hub/update/freebsd_test.go`
- Create: `scripts/bundleagent/freebsd_test.go`
- Modify: `.goreleaser.yaml`、`.github/workflows/ci.yml`（`cross-compile` 与 `snapshot` 任务）、`.github/workflows/release.yml`

**Interfaces:**
- Consumes: `update.AgentFileName(version, goos, arch string) string`、`update.ParseAgentFileName(name string) (version, goos, arch string, ok bool)`（`p1-07` Task 7）；`scripts/bundleagent` 的 `parseTarget(target string) (goos, arch string, err error)`（`p1-07` Task 17）。
- Produces: 发布物新增 `ovp-agent_<version>_freebsd_amd64.tar.gz`；服务端压缩包与镜像内置的采集端增加 `agents/ovp-agent_<version>_freebsd_amd64`；`/dl/` 与推送升级接受 `freebsd`。计数：采集端压缩包 12、服务端压缩包 6、`SHA256SUMS` 18 行、服务端内置采集端 12 个。FreeBSD 构建使用独立的 build id 与 archive id `agent-freebsd`，因此 `p3-04` 的 Homebrew、Scoop、WinGet（只引用 `ids: [agent]`）不受影响。

- [ ] **Step 1: 写失败的测试**

创建 `hub/update/freebsd_test.go`：

```go
package update

import "testing"

func TestFreeBSDAgentFileName(t *testing.T) {
	name := AgentFileName("0.5.0", "freebsd", "amd64")
	if name != "ovp-agent_0.5.0_freebsd_amd64" {
		t.Fatalf("AgentFileName = %q", name)
	}
	v, goos, arch, ok := ParseAgentFileName(name)
	if !ok || v != "0.5.0" || goos != "freebsd" || arch != "amd64" {
		t.Errorf("ParseAgentFileName(%q) = %q %q %q %v", name, v, goos, arch, ok)
	}
	if _, _, _, ok := ParseAgentFileName("ovp-agent_0.5.0_freebsd_amd64.exe"); ok {
		t.Error(".exe accepted outside windows")
	}
	if _, _, _, ok := ParseAgentFileName("ovp-agent_0.5.0_netbsd_amd64"); ok {
		t.Error("an unsupported OS was accepted")
	}
}
```

创建 `scripts/bundleagent/freebsd_test.go`：

```go
package main

import "testing"

func TestParseTargetFreeBSD(t *testing.T) {
	goos, arch, err := parseTarget("freebsd_amd64_v1")
	if err != nil || goos != "freebsd" || arch != "amd64" {
		t.Errorf("parseTarget(freebsd_amd64_v1) = %q, %q, %v", goos, arch, err)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./hub/update/ -run FreeBSD`
Expected: FAIL，`ParseAgentFileName("ovp-agent_0.5.0_freebsd_amd64") = "" "" "" false`。（`TestParseTargetFreeBSD` 已经通过：`parseTarget` 不限制系统。）

- [ ] **Step 3: 白名单**

把 `agentFileRe` 一行替换为：

```go
var agentFileRe = regexp.MustCompile(`^ovp-agent_([0-9A-Za-z.+-]+)_(linux|windows|darwin|freebsd)_(amd64|arm64|armv7|386|riscv64|mipsle|mips)(\.exe)?$`)
```

Run: `go test ./hub/update/ ./scripts/bundleagent/`
Expected: `ok`。

- [ ] **Step 4: GoReleaser**

在 `.goreleaser.yaml` 的 `builds:` 中、`id: agent` 那一项之后加入（`ldflags` 与 `hooks` 与 `id: agent` 完全相同）：

```yaml
  - id: agent-freebsd
    main: ./agent/cmd/ovp-agent
    binary: ovp-agent
    env:
      - CGO_ENABLED=0
    flags:
      - -trimpath
    ldflags:
      - -s -w
      - -X github.com/tsix2019/omniviewplus/proto/meta.Version={{ .Version }}
      - -X github.com/tsix2019/omniviewplus/proto/meta.Commit={{ .ShortCommit }}
      - -X github.com/tsix2019/omniviewplus/proto/meta.Date={{ time "2006-01-02" }}
    goos:
      - freebsd
    goarch:
      - amd64
    hooks:
      post:
        # Same as the agent build: copy the binary to build/agents so the
        # hub archive and image bundle it.
        - cmd: go run ./scripts/bundleagent add -path "{{ .Path }}" -target "{{ .Target }}" -version "{{ .Version }}" -out build/agents
          env:
            - GOOS={{ .Runtime.Goos }}
            - GOARCH={{ .Runtime.Goarch }}
```

在 `archives:` 中、`id: agent` 那一项之后加入：

```yaml
  - id: agent-freebsd
    ids:
      - agent-freebsd
    name_template: "ovp-agent_{{ .Version }}_{{ .Os }}_{{ .Arch }}"
    formats:
      - tar.gz
    files:
      - LICENSE*
      - NOTICE*
```

- [ ] **Step 5: CI 与发布流水线**

在 `.github/workflows/ci.yml` 的 `cross-compile` 任务中，把采集端的循环头：

```yaml
          for t in linux/amd64 linux/arm64 linux/arm linux/386 linux/riscv64 linux/mipsle linux/mips \
                   windows/amd64 windows/arm64 darwin/amd64 darwin/arm64; do
```

替换为：

```yaml
          for t in linux/amd64 linux/arm64 linux/arm linux/386 linux/riscv64 linux/mipsle linux/mips \
                   windows/amd64 windows/arm64 darwin/amd64 darwin/arm64 freebsd/amd64; do
```

在 `snapshot` 任务的「Check the artifacts」步骤中，把三条计数与内置采集端计数替换为：

```yaml
          test "$(ls dist/ovp-agent_*.tar.gz dist/ovp-agent_*.zip | wc -l)" -eq 12
          test "$(ls dist/ovp-hub_*.tar.gz dist/ovp-hub_*.zip | wc -l)" -eq 6
          test "$(wc -l < dist/SHA256SUMS)" -eq 18
          ls dist/ovp-agent_*_freebsd_amd64.tar.gz
```

以及：

```yaml
          test "$(tar -tzf dist/ovp-hub_*_linux_amd64.tar.gz | grep -c '^agents/ovp-agent_')" -eq 12
          tar -tzf dist/ovp-hub_*_linux_amd64.tar.gz | grep -q '^agents/ovp-agent_.*_freebsd_amd64$'
```

在 `.github/workflows/release.yml` 的「Verify the published signature」步骤中，把 `test "$(wc -l < published/SHA256SUMS)" -eq 17` 替换为 `test "$(wc -l < published/SHA256SUMS)" -eq 18`。

- [ ] **Step 6: 本地验证**

Run: `goreleaser check && goreleaser release --snapshot --clean --skip=publish,sign,docker`（需要先 `sh scripts/embed-web.sh`；与 `p1-07` Task 17 的本地验证命令相同）
Expected: `dist/` 下有 12 个采集端压缩包（含 `ovp-agent_<v>_freebsd_amd64.tar.gz`）、6 个服务端压缩包；`dist/SHA256SUMS` 18 行；`dist/homebrew/Casks/ovp-agent.rb` 中 `sha256` 仍为 4 行。

Run: `go run github.com/rhysd/actionlint/cmd/actionlint@latest .github/workflows/ci.yml .github/workflows/release.yml`
Expected: 无输出。

- [ ] **Step 7: 提交**

```bash
git add hub/update .goreleaser.yaml scripts/bundleagent/freebsd_test.go .github/workflows/ci.yml .github/workflows/release.yml
git commit -m "build: publish a freebsd/amd64 agent"
```

---

### Task 16: `install.sh` 识别 FreeBSD

**Files:**
- Modify: `hub/installer/install.sh`（整体替换 `detect_os`、`detect_arch`、`detect_init`、`fetch`、`sha256_of`，以及第二行注释）
- Create: `hub/installer/installsh_freebsd_test.go`

**Interfaces:**
- Consumes: `p1-07` Task 11、13 的 `install.sh` 与测试辅助（Task 0 F11 记下的 `installSh` 变量与 `render(script, hubURL string)` 函数）。
- Produces: 在 FreeBSD 上：`OS=freebsd`、只接受 `amd64`、`INIT=rcd`；下载工具增加基础系统的 `/usr/bin/fetch`（脚本内的 shell 函数也叫 `fetch`，所以用绝对路径调用，避免与函数同名冲突）；校验工具增加 `sha256 -q`。

- [ ] **Step 1: 写失败的测试**

创建 `hub/installer/installsh_freebsd_test.go`：

```go
package installer

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// runWithUname runs install.sh with a fake uname that reports the given
// system and machine.
func runWithUname(t *testing.T, sys, machine string, args ...string) (string, error) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("install.sh does not run on Windows")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not found")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "fakebin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	uname := "#!/bin/sh\ncase \"$1\" in\n  -m) echo " + machine + " ;;\n  *) echo " + sys + " ;;\nesac\n"
	if err := os.WriteFile(filepath.Join(bin, "uname"), []byte(uname), 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "install.sh")
	if err := os.WriteFile(script, []byte(render(installSh, "https://hub.example.test")), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(sh, append([]string{script}, args...)...)
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "OVP_INSTALL_DIR="+filepath.Join(dir, "inst"))
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestInstallShRecognisesFreeBSD(t *testing.T) {
	out, err := runWithUname(t, "FreeBSD", "amd64", "--hub", "https://hub.example.test", "--enroll-token", "x", "--dry-run")
	if err != nil {
		t.Fatalf("dry run failed: %v\n%s", err, out)
	}
	for _, want := range []string{"system: freebsd/amd64, service manager: rcd", "freebsd_amd64"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestInstallShRejectsOtherFreeBSDArchitectures(t *testing.T) {
	out, err := runWithUname(t, "FreeBSD", "arm64", "--hub", "https://hub.example.test", "--enroll-token", "x", "--dry-run")
	if err == nil || !strings.Contains(out, "only amd64") {
		t.Errorf("arm64 FreeBSD: err %v, output:\n%s", err, out)
	}
}
```

（若 Task 0 F11 记下的名字不是 `installSh`、`render`，按实际名字改这一处。）

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./hub/installer/ -run FreeBSD -v`
Expected: FAIL，输出含 `unsupported operating system: FreeBSD`。

- [ ] **Step 3: 实现**

把 `hub/installer/install.sh` 第二行注释改为 `# OmniViewPlus agent installer for Linux, macOS and FreeBSD.`，并把五个函数整个替换为：

```sh
detect_os() {
  case "$(uname -s)" in
    Linux) OS=linux ;;
    Darwin) OS=darwin ;;
    FreeBSD) OS=freebsd ;;
    *) die "unsupported operating system: $(uname -s) (on Windows use install.ps1)" ;;
  esac
}
```

```sh
detect_arch() {
  machine=$(uname -m)
  case "$machine" in
    x86_64 | amd64) ARCH=amd64 ;;
    aarch64 | arm64) ARCH=arm64 ;;
    armv7* | armv8l) ARCH=armv7 ;;
    i386 | i486 | i586 | i686) ARCH=386 ;;
    riscv64) ARCH=riscv64 ;;
    mipsel | mipsle) ARCH=mipsle ;;
    mips)
      case "$(elf_endian)" in
        1) ARCH=mipsle ;;
        2) ARCH=mips ;;
        *) die "cannot tell whether this MIPS system is big or little endian" ;;
      esac
      ;;
    *) die "unsupported architecture: $machine" ;;
  esac
  if [ "$OS" = darwin ]; then
    case "$ARCH" in
      amd64 | arm64) ;;
      *) die "unsupported architecture on macOS: $machine" ;;
    esac
  fi
  if [ "$OS" = freebsd ] && [ "$ARCH" != amd64 ]; then
    die "unsupported architecture on FreeBSD: $machine (only amd64 is built)"
  fi
}
```

```sh
detect_init() {
  if [ "$OS" = darwin ]; then
    INIT=launchd
  elif [ "$OS" = freebsd ]; then
    INIT=rcd
  elif [ -d /run/systemd/system ]; then
    INIT=systemd
  elif [ -x /sbin/procd ] || [ -f /etc/openwrt_release ]; then
    INIT=procd
  elif command -v rc-service >/dev/null 2>&1 || [ -x /sbin/openrc-run ]; then
    INIT=openrc
  else
    INIT=none
  fi
}
```

```sh
# fetch URL DEST
# FreeBSD's fetch(1) is called by its full path: this function has the same name.
fetch() {
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL -o "$2" "$1"
  elif command -v wget >/dev/null 2>&1; then
    wget -q -O "$2" "$1"
  elif command -v uclient-fetch >/dev/null 2>&1; then
    uclient-fetch -q -O "$2" "$1"
  elif [ -x /usr/bin/fetch ]; then
    /usr/bin/fetch -q -o "$2" "$1"
  else
    die "need curl, wget, uclient-fetch or fetch to download files"
  fi
}
```

```sh
# sha256_of FILE
sha256_of() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | cut -d ' ' -f 1
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | cut -d ' ' -f 1
  elif command -v sha256 >/dev/null 2>&1; then
    sha256 -q "$1"
  elif command -v openssl >/dev/null 2>&1; then
    openssl dgst -sha256 "$1" | sed 's/^.*= *//'
  else
    die "need sha256sum, shasum, sha256 or openssl to verify downloads"
  fi
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./hub/installer/ -v -run "InstallSh|Render|FreeBSD"`
Expected: 全部 `PASS`（第 1 期的 `install.sh` 测试不受影响）。

Run: `shellcheck -s sh hub/installer/install.sh && dash -n hub/installer/install.sh && busybox sh -n hub/installer/install.sh`
Expected: 无输出。

- [ ] **Step 5: 提交**

```bash
git add hub/installer/install.sh hub/installer/installsh_freebsd_test.go
git commit -m "feat(install): recognise FreeBSD in install.sh"
```

---

### Task 17: CI 中的 FreeBSD 虚拟机任务

**Files:**
- Create: `scripts/freebsd-service-check.sh`
- Create: `.github/workflows/freebsd.yml`

**Interfaces:**
- Consumes: Task 13–16 的全部产出；`internal/e2e` 的 `TestEnrollReportAndReEnroll`（`p1-07` Task 20，构建标签 `e2e`，在本机构建并启动真实的服务端与采集端）。
- Produces: 工作流 `FreeBSD`（任务 `freebsd`），在 `vmactions/freebsd-vm@v1` 提供的 FreeBSD 14.3 虚拟机中：单元测试（`agent`、`internal`、`proto`、`hub/installer`、`hub/update`）、`ovp-agent diagnose`、真实安装为 rc.d 服务并检查进程、端到端上线测试。验收标准 6（「FreeBSD 上采集端可安装为服务并上线」）由服务检查与端到端测试共同覆盖。

- [ ] **Step 1: 服务检查脚本**

创建 `scripts/freebsd-service-check.sh`：

```sh
#!/bin/sh
# Installs the agent as an rc.d service on FreeBSD, checks that daemon(8)
# runs it as the service user and restarts it, then removes it again.
# Run as root inside the FreeBSD CI virtual machine:
#   sh scripts/freebsd-service-check.sh /path/to/ovp-agent
set -eu

bin=$1
fail() {
	echo "freebsd-service-check: $*" >&2
	exit 1
}

# wait_for SECONDS COMMAND...: retries COMMAND once a second.
wait_for() {
	n=$1
	shift
	i=0
	until "$@" >/dev/null 2>&1; do
		i=$((i + 1))
		[ "$i" -le "$n" ] || return 1
		sleep 1
	done
}

agent_pid() { pgrep -U ovp-agent -f '/opt/ovp-agent/ovp-agent run'; }

# The hub address is unreachable on purpose: the agent keeps retrying,
# which is enough to check the service itself.
"$bin" install --hub http://127.0.0.1:9 --token ovp_dev_0000000000000000000000000000000000000000000

[ -x /usr/local/etc/rc.d/ovp_agent ] || fail "the rc.d script is missing"
[ "$(sysrc -n ovp_agent_enable)" = YES ] || fail "ovp_agent_enable is not set in rc.conf"
[ "$(readlink /usr/local/bin/ovp-agent)" = /opt/ovp-agent/ovp-agent ] || fail "the /usr/local/bin symlink is missing"
[ "$(stat -f %Su /opt/ovp-agent/ovp-agent)" = ovp-agent ] || fail "the binary is not owned by ovp-agent"
[ "$(stat -f %Sg /usr/local/etc/ovp-agent/config.yaml)" = ovp-agent ] || fail "the config file is not readable by the service group"
[ "$(stat -f %Su /var/db/ovp-agent)" = ovp-agent ] || fail "the state directory is not owned by ovp-agent"
service ovp_agent status || fail "rc.subr does not see the service running"
wait_for 20 agent_pid || fail "no agent process runs as ovp-agent"

# daemon(8) must restart the agent: the self-upgrade exits and relies on it.
old=$(agent_pid)
kill "$old"
restarted() {
	new=$(agent_pid) && [ -n "$new" ] && [ "$new" != "$old" ]
}
wait_for 30 restarted || fail "daemon(8) did not restart the agent"

"$bin" uninstall
[ ! -e /usr/local/etc/rc.d/ovp_agent ] || fail "uninstall left the rc.d script"
[ ! -e /opt/ovp-agent ] || fail "uninstall left /opt/ovp-agent"
if pgrep -f '/opt/ovp-agent/ovp-agent run' >/dev/null; then
	fail "the agent still runs after uninstall"
fi
echo "freebsd-service-check: OK"
```

- [ ] **Step 2: 工作流**

创建 `.github/workflows/freebsd.yml`：

```yaml
name: FreeBSD

on:
  push:
    branches: [main]
  pull_request:
    paths:
      - 'agent/**'
      - 'internal/**'
      - 'proto/**'
      - 'hub/installer/**'
      - 'hub/update/**'
      - 'scripts/freebsd-service-check.sh'
      - 'go.mod'
      - 'go.sum'
      - '.github/workflows/freebsd.yml'
  workflow_dispatch:

permissions:
  contents: read

jobs:
  freebsd:
    name: FreeBSD 14.3 (amd64)
    runs-on: ubuntu-latest
    timeout-minutes: 60
    steps:
      - uses: actions/checkout@v7
      - name: Test, diagnose, install as a service and enroll in a FreeBSD VM
        uses: vmactions/freebsd-vm@v1
        with:
          release: "14.3"
          prepare: |
            pkg install -y go
          run: |
            set -eu
            export CGO_ENABLED=0 GOFLAGS=-buildvcs=false
            go version
            go vet ./agent/... ./internal/... ./proto/...
            go test ./agent/... ./internal/... ./proto/... ./hub/installer/... ./hub/update/...
            go build -trimpath -o /tmp/ovp-agent ./agent/cmd/ovp-agent
            /tmp/ovp-agent version
            /tmp/ovp-agent diagnose | tee /tmp/diagnose.txt
            grep -q '(freebsd/amd64)' /tmp/diagnose.txt
            grep -q 'cpu.usage' /tmp/diagnose.txt
            grep -q 'disk.usage' /tmp/diagnose.txt
            grep -q 'net.rx_total' /tmp/diagnose.txt
            sh scripts/freebsd-service-check.sh /tmp/ovp-agent
            go test -tags e2e -short -count=1 -run TestEnrollReportAndReEnroll ./internal/e2e/
```

说明：`actions/setup-go` 在宿主 Ubuntu 上运行，不进入虚拟机，所以 Go 在 `prepare` 中用 `pkg install -y go` 安装（FreeBSD quarterly 分支的 `lang/go` 为 1.26；若 `go.mod` 的 `toolchain` 行更新，Go 会按 `GOTOOLCHAIN=auto` 自动下载对应工具链）。`usesh` 已弃用，不写。

- [ ] **Step 3: 检查**

Run: `go run github.com/rhysd/actionlint/cmd/actionlint@latest .github/workflows/freebsd.yml && shellcheck -s sh scripts/freebsd-service-check.sh`
Expected: 无输出。

- [ ] **Step 4: 在 GitHub 上运行一次**

推送分支后在 Actions 页面手动触发 `FreeBSD`（`workflow_dispatch`）。
Expected: 任务成功，日志中依次出现 `ok` 的测试包、`ovp-agent … (freebsd/amd64)`、`freebsd-service-check: OK` 与 `ok  	github.com/tsix2019/omniviewplus/internal/e2e`。把运行链接记入 Task 18 的文档「验证状态」。

- [ ] **Step 5: 提交**

```bash
git add scripts/freebsd-service-check.sh .github/workflows/freebsd.yml
git commit -m "ci: run unit tests, the rc.d service check and enrollment on FreeBSD"
```

---

### Task 18: FreeBSD 与 pfSense/OPNsense 文档

**Files:**
- Create: `site/guide/freebsd.md`、`site/zh/guide/freebsd.md`
- Create: `site/guide/pfsense-opnsense.md`、`site/zh/guide/pfsense-opnsense.md`
- Modify: `site/.vitepress/locales/en.ts`、`zh.ts`（侧栏）、`site/reference/agent-config.md`、`site/zh/reference/agent-config.md`

**Interfaces:**
- Consumes: Task 13–17 的路径、服务名与 CI 结果。
- Produces: 文档页 `/guide/freebsd`、`/guide/pfsense-opnsense`（中英）；第 3 期规格第 6 节的固定结构（适用版本、安装、配置、升级、卸载、已知限制、验证状态）。

- [ ] **Step 1: FreeBSD 页（英文）**

创建 `site/guide/freebsd.md`：

````markdown
# FreeBSD

## Supported versions

FreeBSD 14 and 15 on **amd64**. Other architectures are not built.

## Install

Run as root (FreeBSD's base system has `fetch`; `curl` works too):

```sh
fetch -o - https://<hub>/install.sh | sh -s -- --hub https://<hub> --token <token>
```

The script downloads the `freebsd_amd64` agent from your hub (or GitHub Releases), verifies its SHA-256 and runs `ovp-agent install`, which:

- creates the user `ovp-agent` with `pw useradd`,
- copies the binary to `/opt/ovp-agent/ovp-agent` (owned by `ovp-agent`, so the agent can upgrade itself) with a symlink at `/usr/local/bin/ovp-agent`,
- writes `/usr/local/etc/ovp-agent/config.yaml` and the state directory `/var/db/ovp-agent`,
- installs the rc.d script `/usr/local/etc/rc.d/ovp_agent`, runs `sysrc ovp_agent_enable=YES` and starts the service.

The service runs the agent under `daemon(8)`, which restarts it when it exits and sends its output to syslog (tag `ovp-agent`, see `/var/log/messages`).

```sh
service ovp_agent status
service ovp_agent restart
```

## Configuration

Edit `/usr/local/etc/ovp-agent/config.yaml` (see [Agent configuration](../reference/agent-config.md)) and run `service ovp_agent restart`. To use another file, `sysrc ovp_agent_config=/path/to/config.yaml`.

## Metrics

CPU, memory, swap, load, uptime, disk usage, disk I/O (including busy time) and network traffic are collected. Temperatures, GPU, storage pools, containers and services are reported as **not supported**. SMART data needs `smartctl` (`pkg install smartmontools`).

## Upgrade

The hub can push upgrades, or run `ovp-agent update`.

## Uninstall

```sh
fetch -o - https://<hub>/install.sh | sh -s -- --uninstall
```

or `ovp-agent uninstall`. The configuration, the state directory and the user are kept; remove them with `rm -r /usr/local/etc/ovp-agent /var/db/ovp-agent && pw userdel ovp-agent`.

## Known limitations

- amd64 only.
- Jails: install the agent on the host; inside a jail most metrics describe the host anyway and `ovp-agent install` needs root on the host.

## Verification status

Tested on every change in CI: FreeBSD 14.3 amd64 virtual machine (unit tests, `ovp-agent diagnose`, installation as an rc.d service, enrollment with a hub). Real hardware: **not verified**.
````

- [ ] **Step 2: FreeBSD 页（中文）**

创建 `site/zh/guide/freebsd.md`：

````markdown
# FreeBSD

## 适用版本

**amd64** 上的 FreeBSD 14 与 15。其他架构没有构建。

## 安装

以 root 执行（FreeBSD 基础系统自带 `fetch`，也可以用 `curl`）：

```sh
fetch -o - https://<hub>/install.sh | sh -s -- --hub https://<hub> --token <token>
```

脚本从你的服务端（或 GitHub Releases）下载 `freebsd_amd64` 采集端，校验 SHA-256 后执行 `ovp-agent install`，它会：

- 用 `pw useradd` 创建用户 `ovp-agent`；
- 把二进制复制到 `/opt/ovp-agent/ovp-agent`（属主为 `ovp-agent`，以便自升级），并在 `/usr/local/bin/ovp-agent` 建符号链接；
- 写入配置 `/usr/local/etc/ovp-agent/config.yaml` 与状态目录 `/var/db/ovp-agent`；
- 安装 rc.d 脚本 `/usr/local/etc/rc.d/ovp_agent`，执行 `sysrc ovp_agent_enable=YES` 并启动服务。

服务经 `daemon(8)` 运行采集端：采集端退出后自动重启，输出进入 syslog（标签 `ovp-agent`，见 `/var/log/messages`）。

```sh
service ovp_agent status
service ovp_agent restart
```

## 配置

编辑 `/usr/local/etc/ovp-agent/config.yaml`（见[采集端配置](../reference/agent-config.md)）后执行 `service ovp_agent restart`。要使用其他文件：`sysrc ovp_agent_config=/path/to/config.yaml`。

## 指标

采集 CPU、内存、交换区、负载、运行时间、磁盘用量、磁盘读写（含繁忙度）与网络流量。温度、GPU、存储池、容器、系统服务显示为**不支持**。SMART 需要 `smartctl`（`pkg install smartmontools`）。

## 升级

可由服务端推送升级，或执行 `ovp-agent update`。

## 卸载

```sh
fetch -o - https://<hub>/install.sh | sh -s -- --uninstall
```

或 `ovp-agent uninstall`。配置、状态目录和用户会保留；如需删除：`rm -r /usr/local/etc/ovp-agent /var/db/ovp-agent && pw userdel ovp-agent`。

## 已知限制

- 只有 amd64。
- jail：请把采集端装在宿主上；jail 内多数指标反映的也是宿主，而且 `ovp-agent install` 需要宿主的 root 权限。

## 验证状态

每次改动都在 CI 中验证：FreeBSD 14.3 amd64 虚拟机（单元测试、`ovp-agent diagnose`、安装为 rc.d 服务、登记到服务端）。真实硬件：**未验证**。
````

- [ ] **Step 3: pfSense / OPNsense 页（英文）**

创建 `site/guide/pfsense-opnsense.md`：

````markdown
# pfSense and OPNsense

::: warning Not verified
These steps follow the vendors' documentation and the FreeBSD build, but **nobody has tested them on a real pfSense or OPNsense system yet**. Reports are welcome in the issue tracker. Installing third-party software on a firewall may not be supported by its vendor, and a firewall upgrade can remove it.
:::

## Supported versions

| System | Base | Status |
|---|---|---|
| OPNsense 26.7 | FreeBSD 15.1 | not verified |
| pfSense CE 2.8 / 2.9 | FreeBSD 15.0 / 16.0 development snapshots | not verified |

Only amd64.

## Install

Open a shell (console option 8, or SSH) as root and run the same command as on [FreeBSD](./freebsd.md):

```sh
fetch -o - https://<hub>/install.sh | sh -s -- --hub https://<hub> --token <token>
```

### Start at boot on OPNsense

OPNsense starts rc.d services that are enabled in `/etc/rc.conf.d/`:

```sh
sysrc -f /etc/rc.conf.d/ovp_agent ovp_agent_enable=YES
```

### Start at boot on pfSense

pfSense runs executable scripts ending in `.sh` in `/usr/local/etc/rc.d/` at boot:

```sh
printf '#!/bin/sh\n/usr/local/etc/rc.d/ovp_agent onestart\n' > /usr/local/etc/rc.d/ovp_agent_boot.sh
chmod 0755 /usr/local/etc/rc.d/ovp_agent_boot.sh
```

## Configuration, upgrade, uninstall

As on [FreeBSD](./freebsd.md). On pfSense also delete `/usr/local/etc/rc.d/ovp_agent_boot.sh` when uninstalling; on OPNsense delete `/etc/rc.conf.d/ovp_agent`.

## Known limitations

- Firewall interface names (`pflog0`, `pfsync0`, `enc0`) are treated as virtual and left out of the traffic totals.
- Per-client traffic (an OpenWrt feature) is not available.

## Verification status

**Not verified.** Sources: [pfSense versions](https://docs.netgate.com/pfsense/en/latest/releases/versions.html), [pfSense boot commands](https://docs.netgate.com/pfsense/en/latest/development/boot-commands.html), [OPNsense 26.7](https://docs.opnsense.org/releases/CE_26.7.html), [OPNsense autorun](https://docs.opnsense.org/development/backend/autorun.html).
````

- [ ] **Step 4: pfSense / OPNsense 页（中文）**

创建 `site/zh/guide/pfsense-opnsense.md`：

````markdown
# pfSense 与 OPNsense

::: warning 未验证
以下步骤依据厂商文档与 FreeBSD 构建编写，但**尚未在真实的 pfSense 或 OPNsense 上实测**，欢迎在问题跟踪中反馈。在防火墙上安装第三方软件可能不受厂商支持，防火墙升级也可能把它移除。
:::

## 适用版本

| 系统 | 基础 | 状态 |
|---|---|---|
| OPNsense 26.7 | FreeBSD 15.1 | 未验证 |
| pfSense CE 2.8 / 2.9 | FreeBSD 15.0 / 16.0 开发快照 | 未验证 |

只有 amd64。

## 安装

以 root 打开 shell（控制台菜单 8 或 SSH），执行与 [FreeBSD](./freebsd.md) 相同的命令：

```sh
fetch -o - https://<hub>/install.sh | sh -s -- --hub https://<hub> --token <token>
```

### OPNsense 开机启动

OPNsense 会启动在 `/etc/rc.conf.d/` 中开启的 rc.d 服务：

```sh
sysrc -f /etc/rc.conf.d/ovp_agent ovp_agent_enable=YES
```

### pfSense 开机启动

pfSense 开机时执行 `/usr/local/etc/rc.d/` 下以 `.sh` 结尾的可执行脚本：

```sh
printf '#!/bin/sh\n/usr/local/etc/rc.d/ovp_agent onestart\n' > /usr/local/etc/rc.d/ovp_agent_boot.sh
chmod 0755 /usr/local/etc/rc.d/ovp_agent_boot.sh
```

## 配置、升级、卸载

与 [FreeBSD](./freebsd.md) 相同。卸载时 pfSense 另删 `/usr/local/etc/rc.d/ovp_agent_boot.sh`，OPNsense 另删 `/etc/rc.conf.d/ovp_agent`。

## 已知限制

- 防火墙的 `pflog0`、`pfsync0`、`enc0` 等接口视为虚拟网卡，不计入流量合计。
- 按设备流量（OpenWrt 功能）不可用。

## 验证状态

**未验证。** 依据：[pfSense 版本](https://docs.netgate.com/pfsense/en/latest/releases/versions.html)、[pfSense 开机命令](https://docs.netgate.com/pfsense/en/latest/development/boot-commands.html)、[OPNsense 26.7](https://docs.opnsense.org/releases/CE_26.7.html)、[OPNsense 自动启动](https://docs.opnsense.org/development/backend/autorun.html)。
````

- [ ] **Step 5: 侧栏与配置参考**

在 `site/.vitepress/locales/en.ts` 侧栏 `Getting started` 组的 `items` 中、`Install with the script` 之后加入：

```ts
          { text: 'FreeBSD', link: '/guide/freebsd' },
          { text: 'pfSense and OPNsense (not verified)', link: '/guide/pfsense-opnsense' },
```

在 `zh.ts` 侧栏 `开始使用` 组中、`脚本安装` 之后加入：

```ts
          { text: 'FreeBSD', link: '/zh/guide/freebsd' },
          { text: 'pfSense 与 OPNsense（未验证）', link: '/zh/guide/pfsense-opnsense' },
```

在 `site/reference/agent-config.md` 说明配置文件默认路径的段落末尾加入一句：`On FreeBSD the defaults are /usr/local/etc/ovp-agent/config.yaml and the state directory /var/db/ovp-agent.`；`site/zh/reference/agent-config.md` 对应加入：`FreeBSD 上默认配置文件为 /usr/local/etc/ovp-agent/config.yaml，状态目录为 /var/db/ovp-agent。`

- [ ] **Step 6: 检查并提交**

Run: `pnpm --dir site run check && pnpm --dir site run build`
Expected: `check-docs: OK (…)`，构建成功。

```bash
git add site
git commit -m "docs: add FreeBSD and (unverified) pfSense/OPNsense installation guides"
```

---

# 第三部分 G：更多语言

G 部分的约定：

- 基准语言是英文（`en`）。**必需语言** `en`、`zh-CN`：键集合必须完全一致，缺一个就失败。**可选语言** `zh-TW`、`ja`：缺失的键在运行时回退英文，CI 只发警告；但多出来的键（英文里没有的）与占位符不一致仍然失败，避免拼错的键悄悄失效。
- `zh-TW` 由 OpenCC（`opencc-js` 1.4.2，`cn → twp`，即简体到台湾正体并转换常用词汇）从 `zh-CN` 确定性生成，人工修正写在 `zh-TW.overrides.json`，生成时覆盖；CI 检查提交的 `zh-TW.json` 与生成结果一致。官网的繁体页面在构建时从 `site/zh/` 生成，不入库。
- `ja` 由执行本计划的人（或代理）起草，标注为机器草稿；术语以下表为准：

| 英文 | 简体中文 | 日语 |
|---|---|---|
| hub | 服务端 | ハブ |
| agent | 采集端 | エージェント |
| device | 设备 | デバイス |
| probe | 探测 | プローブ |
| alert | 告警 | アラート |
| rule | 规则 | ルール |
| channel (notification) | 渠道 | 通知チャネル |
| silence | 静默 | サイレンス |
| dashboard | 看板 | ダッシュボード |
| status page | 状态页 | ステータスページ |
| enroll token | 注册令牌 | 登録トークン |
| API token | API 令牌 | API トークン |
| operator / viewer / admin | operator / viewer / 管理员 | オペレーター / 閲覧者 / 管理者 |
| unsupported | 不支持 | 非対応 |
| needs attention | 需要关注 | 要注意 |
| traffic ledger | 流量账本 | トラフィック台帳 |
| maintenance window | 维护窗口 | メンテナンス時間帯 |

### Task 19: 语言包检查脚本、CI 任务与翻译指南

**Files:**
- Create: `scripts/i18n-check.mjs`、`scripts/i18n-check.test.mjs`
- Modify: `.github/workflows/ci.yml`（新增任务 `i18n`）
- Modify: `CONTRIBUTING.md`（改写 `### Languages`，新增 `## Translations`）

**Interfaces:**
- Consumes: Node 22（无第三方依赖）；第 1 期 `ci.yml` 的结构。
- Produces:
  ```js
  // scripts/i18n-check.mjs (ES module; also a CLI)
  export const REQUIRED = ['en', 'zh-CN']
  export const OPTIONAL = ['zh-TW', 'ja']
  export function flatten(tree, prefix = '', out = {}) // nested objects -> { 'a.b': 'text' }; non-string leaves are reported as errors by check
  export function placeholders(text, style)            // style 'vue' ({name}) | 'i18next' ({{name}}); sorted unique names
  export function compare(base, other, { required, style, file }) // -> { errors: string[], warnings: string[] }
  export function checkDir(dir, style)                 // -> { errors: string[], warnings: string[] }
  // CLI: node scripts/i18n-check.mjs <dir> --placeholders vue|i18next
  //   prints "::warning file=<f>::…" and "::error file=<f>::…" lines, then a summary; exit 1 on any error
  ```

- [ ] **Step 1: 写失败的测试**

创建 `scripts/i18n-check.test.mjs`：

```js
import assert from 'node:assert/strict'
import { mkdtempSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { test } from 'node:test'
import { checkDir, compare, flatten, placeholders } from './i18n-check.mjs'

const en = { a: { title: 'Hello {name}', count: 'Count' }, b: 'Bye' }

function dirWith(files) {
  const dir = mkdtempSync(join(tmpdir(), 'i18n-'))
  for (const [name, body] of Object.entries(files)) writeFileSync(join(dir, name), JSON.stringify(body))
  return dir
}

test('flatten', () => {
  assert.deepEqual(flatten(en), { 'a.title': 'Hello {name}', 'a.count': 'Count', b: 'Bye' })
})

test('placeholders', () => {
  assert.deepEqual(placeholders('{b} and {a} and {a}', 'vue'), ['a', 'b'])
  assert.deepEqual(placeholders('{{ name }} {x}', 'i18next'), ['name'])
})

test('a required locale must match exactly', () => {
  const r = compare(flatten(en), flatten({ a: { title: '你好 {name}' }, b: '再见', c: 'extra' }), { required: true, style: 'vue', file: 'zh-CN.json' })
  assert.equal(r.errors.length, 2) // a.count missing, c extra
  assert.equal(r.warnings.length, 0)
})

test('an optional locale only warns about missing keys', () => {
  const r = compare(flatten(en), flatten({ a: { title: 'こんにちは {name}' } }), { required: false, style: 'vue', file: 'ja.json' })
  assert.equal(r.errors.length, 0)
  assert.equal(r.warnings.length, 2)
})

test('extra keys, empty strings and different placeholders always fail', () => {
  const r = compare(flatten(en), flatten({ a: { title: 'こんにちは {nom}', count: '' }, z: 'x' }), { required: false, style: 'vue', file: 'ja.json' })
  assert.equal(r.errors.length, 2) // placeholder mismatch, extra key z
  assert.equal(r.warnings.length, 2) // empty a.count counts as missing, b missing
})

test('checkDir: missing required file fails, missing optional file warns', () => {
  const dir = dirWith({ 'en.json': en })
  const r = checkDir(dir, 'vue')
  assert.ok(r.errors.some((e) => e.includes('zh-CN.json')))
  assert.ok(r.warnings.some((w) => w.includes('zh-TW.json')))
  assert.ok(r.warnings.some((w) => w.includes('ja.json')))
})

test('checkDir: a complete set passes', () => {
  const dir = dirWith({ 'en.json': en, 'zh-CN.json': en, 'zh-TW.json': en, 'ja.json': en })
  assert.deepEqual(checkDir(dir, 'vue'), { errors: [], warnings: [] })
})
```

- [ ] **Step 2: 运行测试确认失败**

Run: `node --test scripts/i18n-check.test.mjs`
Expected: FAIL，`Cannot find module '…/scripts/i18n-check.mjs'`。

- [ ] **Step 3: 实现**

创建 `scripts/i18n-check.mjs`：

```js
#!/usr/bin/env node
// Checks the locale files of one directory against en.json.
//
//   node scripts/i18n-check.mjs web/src/i18n --placeholders vue
//   node scripts/i18n-check.mjs mobile/src/i18n --placeholders i18next
//
// Required locales (en, zh-CN) must have exactly the keys of en.json.
// Optional locales (zh-TW, ja) may lack keys: those fall back to English at
// runtime and are reported as warnings. Extra keys, empty required strings,
// non-string values and placeholders that differ from English are errors
// in every locale.
import { existsSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { pathToFileURL } from 'node:url'

export const REQUIRED = ['en', 'zh-CN']
export const OPTIONAL = ['zh-TW', 'ja']

export function flatten(tree, prefix = '', out = {}) {
  for (const [k, v] of Object.entries(tree)) {
    const key = prefix ? `${prefix}.${k}` : k
    if (v !== null && typeof v === 'object' && !Array.isArray(v)) flatten(v, key, out)
    else out[key] = v
  }
  return out
}

const PATTERNS = {
  vue: /\{\s*([A-Za-z0-9_]+)\s*\}/g,
  i18next: /\{\{\s*([A-Za-z0-9_]+)\s*\}\}/g,
}

export function placeholders(text, style) {
  const re = new RegExp(PATTERNS[style].source, 'g')
  return [...new Set([...String(text).matchAll(re)].map((m) => m[1]))].sort()
}

export function compare(base, other, { required, style, file }) {
  const errors = []
  const warnings = []
  for (const [key, text] of Object.entries(base)) {
    const v = other[key]
    if (v === undefined || v === '') {
      const msg = `${file}: missing "${key}"`
      if (required) errors.push(msg)
      else warnings.push(`${msg} (falls back to English)`)
      continue
    }
    if (typeof v !== 'string') {
      errors.push(`${file}: "${key}" is not a string`)
      continue
    }
    const want = placeholders(text, style).join(',')
    const got = placeholders(v, style).join(',')
    if (want !== got) errors.push(`${file}: "${key}" has placeholders [${got}], English has [${want}]`)
  }
  for (const key of Object.keys(other)) {
    if (!(key in base)) errors.push(`${file}: "${key}" does not exist in en.json`)
  }
  return { errors, warnings }
}

function load(path) {
  return flatten(JSON.parse(readFileSync(path, 'utf8')))
}

export function checkDir(dir, style) {
  const errors = []
  const warnings = []
  const enPath = join(dir, 'en.json')
  if (!existsSync(enPath)) return { errors: [`${enPath}: missing`], warnings }
  const base = load(enPath)
  for (const [key, v] of Object.entries(base)) {
    if (typeof v !== 'string' || v === '') errors.push(`en.json: "${key}" must be a non-empty string`)
  }
  for (const locale of [...REQUIRED.filter((l) => l !== 'en'), ...OPTIONAL]) {
    const file = `${locale}.json`
    const path = join(dir, file)
    const required = REQUIRED.includes(locale)
    if (!existsSync(path)) {
      if (required) errors.push(`${file}: missing`)
      else warnings.push(`${file}: missing (the whole locale falls back to English)`)
      continue
    }
    const r = compare(base, load(path), { required, style, file })
    errors.push(...r.errors)
    warnings.push(...r.warnings)
  }
  return { errors, warnings }
}

function main(argv) {
  const dir = argv[0]
  const i = argv.indexOf('--placeholders')
  const style = i >= 0 ? argv[i + 1] : 'vue'
  if (!dir || !PATTERNS[style]) {
    console.error('usage: i18n-check.mjs <dir> --placeholders vue|i18next')
    return 2
  }
  const { errors, warnings } = checkDir(dir, style)
  for (const w of warnings) console.log(`::warning file=${join(dir, w.split(':')[0])}::${w}`)
  for (const e of errors) console.log(`::error file=${join(dir, e.split(':')[0])}::${e}`)
  console.log(`i18n-check ${dir}: ${errors.length} error(s), ${warnings.length} warning(s)`)
  return errors.length > 0 ? 1 : 0
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  process.exit(main(process.argv.slice(2)))
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `node --test scripts/i18n-check.test.mjs && node scripts/i18n-check.mjs web/src/i18n --placeholders vue`
Expected: 测试全部通过；第二条命令在 Task 20、22 之前输出两条 `::warning`（`zh-TW.json`、`ja.json` 缺失）与 `i18n-check web/src/i18n: 0 error(s), 2 warning(s)`，退出码 0。

- [ ] **Step 5: CI 任务**

在 `.github/workflows/ci.yml` 末尾加入任务（缩进与其他任务一致）：

```yaml
  i18n:
    name: Locale files (en and zh-CN must be complete; zh-TW and ja warn)
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-node@v7
        with:
          node-version: 22
      - run: node --test scripts/i18n-check.test.mjs
      - name: Web panel
        run: node scripts/i18n-check.mjs web/src/i18n --placeholders vue
      - name: Mobile app
        run: |
          if [ -d mobile/src/i18n ]; then
            node scripts/i18n-check.mjs mobile/src/i18n --placeholders i18next
          fi
```

Run: `go run github.com/rhysd/actionlint/cmd/actionlint@latest .github/workflows/ci.yml`
Expected: 无输出。

- [ ] **Step 6: 翻译指南**

把 `CONTRIBUTING.md` 中 `### Languages` 小节的第一段（以 `The web panel is bilingual.` 开头的那一段）替换为：

```markdown
- The web panel, the mobile app and the website are available in English, Simplified Chinese, Traditional Chinese and Japanese. English and Simplified Chinese are complete in every pull request; see [Translations](#translations) for the other two.
```

并在 `## License` 之前加入：

```markdown
## Translations

User interfaces are translated with plain JSON files; logs and command-line output of `ovp-hub` and `ovp-agent` stay in English.

| Part | Files | Placeholders |
|---|---|---|
| Web panel | `web/src/i18n/<locale>.json` | `{name}` |
| Mobile app | `mobile/src/i18n/<locale>.json` | `{{name}}` |
| Website | `site/<locale>/…` pages and `site/.vitepress/locales/` | — |

Locales: `en` (the source), `zh-CN`, `zh-TW`, `ja`.

**Rules checked by CI** (`node scripts/i18n-check.mjs`):

- `en` and `zh-CN` must contain exactly the same keys. A pull request that adds a string adds it to both.
- `zh-TW` and `ja` may lack keys; the app shows English for them and CI prints a warning. Keys that do not exist in `en.json`, empty strings and placeholders that differ from English fail.

**Traditional Chinese** is generated from Simplified Chinese with [OpenCC](https://github.com/nk2028/opencc-js) (Taiwan standard with phrase conversion). Do not edit `zh-TW.json` directly: put corrections in `zh-TW.overrides.json` next to it (same nesting, only the keys you correct) and run `pnpm --dir site run zh-tw:json`. Website pages under `site/zh-TW/` are generated from `site/zh/` at build time.

**Japanese** was drafted by machine translation. Corrections by native speakers are very welcome: edit `ja.json` or the pages under `site/ja/`. Pages that do not exist in `site/ja/` link to the English page.

**A new language**: open an issue first. It needs a locale file per part, an entry in the locale lists (`web/src/i18n/index.ts`, `mobile/src/i18n/index.ts`, `site/.vitepress/config.ts`, `scripts/i18n-check.mjs`) and the hub's accepted values for the account language.

Both generated and machine-drafted translations need review by native speakers; until a language has been reviewed, the release notes say so.
```

- [ ] **Step 7: 提交**

```bash
git add scripts/i18n-check.mjs scripts/i18n-check.test.mjs .github/workflows/ci.yml CONTRIBUTING.md
git commit -m "ci: check locale files and add a translation guide"
```

---

### Task 20: 繁体中文的 OpenCC 生成

**Files:**
- Create: `site/scripts/zh-tw.mjs`、`site/scripts/zh-tw.d.mts`、`site/scripts/zh-tw.test.mjs`、`site/scripts/gen-zh-tw.mjs`
- Modify: `site/package.json`（开发依赖与脚本）、`site/pnpm-lock.yaml`、`.gitignore`
- Create: `web/src/i18n/zh-TW.overrides.json`、`web/src/i18n/zh-TW.json`（生成）
- Create: `mobile/src/i18n/zh-TW.overrides.json`、`mobile/src/i18n/zh-TW.json`（生成；`mobile/` 不存在时跳过）
- Modify: `.github/workflows/ci.yml`（`i18n` 任务加一步）

**Interfaces:**
- Consumes: `opencc-js` 1.4.2（`Converter({ from: 'cn', to: 'twp' })`）。
- Produces:
  ```js
  // site/scripts/zh-tw.mjs
  export function toTW(text)                    // string -> Traditional Chinese (Taiwan, phrases)
  export function convertTree(value)            // deep copy with every string converted
  export function applyOverrides(tree, overrides) // deep merge; override strings win
  export function convertPage(markdown)         // a site/zh page -> a site/zh-TW page
  // site/scripts/gen-zh-tw.mjs (CLI): json | pages | check
  ```
  `pnpm --dir site run zh-tw:json` 生成 `web/src/i18n/zh-TW.json` 与 `mobile/src/i18n/zh-TW.json`；`zh-tw:pages` 生成 `site/zh-TW/`（被忽略，不入库）；`zh-tw:check` 在提交的 JSON 与生成结果不同时退出 1。

- [ ] **Step 1: 依赖**

Run: `pnpm --dir site add -D opencc-js@1.4.2`
Expected: `site/package.json` 的 `devDependencies` 出现 `"opencc-js": "1.4.2"`，锁文件更新。

- [ ] **Step 2: 写失败的测试**

创建 `site/scripts/zh-tw.test.mjs`：

```js
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { applyOverrides, convertPage, convertTree, toTW } from './zh-tw.mjs'

test('converts characters and Taiwan phrases', () => {
  assert.equal(toTW('简体中文'), '簡體中文')
  assert.equal(toTW('服务器'), '伺服器')
  assert.equal(toTW('OVP_PUBLIC_URL {name}'), 'OVP_PUBLIC_URL {name}')
})

test('converts every string of a tree and keeps keys', () => {
  assert.deepEqual(convertTree({ a: { b: '状态' }, n: 3 }), { a: { b: '狀態' }, n: 3 })
})

test('overrides win', () => {
  assert.deepEqual(applyOverrides({ a: { b: 'x', c: 'y' } }, { a: { c: 'z' } }), { a: { b: 'x', c: 'z' } })
})

test('pages get a notice and /zh/ links move to /zh-TW/', () => {
  const page = '---\ntitle: 快速开始\n---\n\n# 快速开始\n\n见[配置](/zh/reference/hub-config)。\n'
  const out = convertPage(page)
  assert.ok(out.startsWith('---\ntitle: 快速開始\n---\n'))
  assert.ok(out.includes('](/zh-TW/reference/hub-config)'))
  assert.ok(out.includes('::: info'))
  const home = convertPage('---\nlayout: home\n---\n')
  assert.ok(!home.includes('::: info'))
})
```

- [ ] **Step 3: 运行测试确认失败**

Run: `pnpm --dir site exec node --test scripts/zh-tw.test.mjs`
Expected: FAIL，`Cannot find module '…/zh-tw.mjs'`。

- [ ] **Step 4: 实现**

创建 `site/scripts/zh-tw.mjs`：

```js
// Simplified -> Traditional Chinese (Taiwan standard, with phrase
// conversion) through OpenCC. ASCII text, code and placeholders pass
// through unchanged because OpenCC only maps Chinese characters and words.
import * as OpenCCModule from 'opencc-js'

const OpenCC = OpenCCModule.default ?? OpenCCModule
const converter = OpenCC.Converter({ from: 'cn', to: 'twp' })

export function toTW(text) {
  return converter(text)
}

export function convertTree(value) {
  if (typeof value === 'string') return toTW(value)
  if (Array.isArray(value)) return value.map(convertTree)
  if (value !== null && typeof value === 'object') {
    return Object.fromEntries(Object.entries(value).map(([k, v]) => [k, convertTree(v)]))
  }
  return value
}

export function applyOverrides(tree, overrides) {
  const out = { ...tree }
  for (const [k, v] of Object.entries(overrides ?? {})) {
    out[k] = v !== null && typeof v === 'object' && !Array.isArray(v) && typeof out[k] === 'object'
      ? applyOverrides(out[k], v)
      : v
  }
  return out
}

const NOTICE =
  '::: info 自動轉換\n本頁由簡體中文版以 OpenCC 自動轉換為繁體中文，尚未經人工校對。歡迎在 GitHub 上協助修正。\n:::\n'

// convertPage turns a site/zh page into its site/zh-TW counterpart.
export function convertPage(markdown) {
  let text = toTW(markdown).replace(/\]\(\/zh\//g, '](/zh-TW/').replace(/(["'])\/zh\//g, '$1/zh-TW/')
  const fm = text.match(/^---\n[\s\S]*?\n---\n/)
  const head = fm ? fm[0] : ''
  if (/^layout:\s*home\s*$/m.test(head)) return text
  const body = text.slice(head.length).replace(/^\n+/, '')
  return `${head}${head ? '\n' : ''}${NOTICE}\n${body}`
}
```

创建 `site/scripts/zh-tw.d.mts`（供 `site/.vitepress` 的 TypeScript 引用）：

```ts
export function toTW(text: string): string
export function convertTree<T>(value: T): T
export function applyOverrides<T>(tree: T, overrides: unknown): T
export function convertPage(markdown: string): string
```

创建 `site/scripts/gen-zh-tw.mjs`：

```js
#!/usr/bin/env node
// Generates the Traditional Chinese locale from the Simplified one.
//   node scripts/gen-zh-tw.mjs json    web/ and mobile/ zh-TW.json (committed)
//   node scripts/gen-zh-tw.mjs pages   site/zh-TW/ from site/zh/ (ignored by git)
//   node scripts/gen-zh-tw.mjs check   exit 1 when a committed zh-TW.json is out of date
import { existsSync, mkdirSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs'
import { dirname, join, relative } from 'node:path'
import { fileURLToPath } from 'node:url'
import { applyOverrides, convertPage, convertTree } from './zh-tw.mjs'

const siteDir = fileURLToPath(new URL('..', import.meta.url))
const repo = join(siteDir, '..')
const LOCALE_DIRS = [join(repo, 'web', 'src', 'i18n'), join(repo, 'mobile', 'src', 'i18n')]

function generatedJSON(dir) {
  const zh = JSON.parse(readFileSync(join(dir, 'zh-CN.json'), 'utf8'))
  const overridesPath = join(dir, 'zh-TW.overrides.json')
  const overrides = existsSync(overridesPath) ? JSON.parse(readFileSync(overridesPath, 'utf8')) : {}
  return JSON.stringify(applyOverrides(convertTree(zh), overrides), null, 2) + '\n'
}

function json(checkOnly) {
  let stale = 0
  for (const dir of LOCALE_DIRS) {
    if (!existsSync(join(dir, 'zh-CN.json'))) continue
    const want = generatedJSON(dir)
    const target = join(dir, 'zh-TW.json')
    const have = existsSync(target) ? readFileSync(target, 'utf8') : ''
    if (have === want) continue
    if (checkOnly) {
      console.log(`::error file=${relative(repo, target)}::out of date; run pnpm --dir site run zh-tw:json`)
      stale++
    } else {
      writeFileSync(target, want)
      console.log(`wrote ${relative(repo, target)}`)
    }
  }
  return stale === 0 ? 0 : 1
}

function walk(dir, out = []) {
  for (const name of readdirSync(dir)) {
    const p = join(dir, name)
    if (statSync(p).isDirectory()) walk(p, out)
    else if (name.endsWith('.md')) out.push(p)
  }
  return out
}

function pages() {
  const src = join(siteDir, 'zh')
  const dst = join(siteDir, 'zh-TW')
  rmSync(dst, { recursive: true, force: true })
  const files = walk(src)
  for (const file of files) {
    const target = join(dst, relative(src, file))
    mkdirSync(dirname(target), { recursive: true })
    writeFileSync(target, convertPage(readFileSync(file, 'utf8')))
  }
  console.log(`zh-TW: ${files.length} page(s) generated`)
  return 0
}

const cmd = process.argv[2]
const code = cmd === 'json' ? json(false) : cmd === 'check' ? json(true) : cmd === 'pages' ? pages() : (console.error('usage: gen-zh-tw.mjs json|pages|check'), 2)
process.exit(code)
```

在 `site/package.json` 的 `scripts` 中加入三项，并把 `dev`、`build`、`check` 改为先生成繁体页面：

```json
    "zh-tw:json": "node scripts/gen-zh-tw.mjs json",
    "zh-tw:pages": "node scripts/gen-zh-tw.mjs pages",
    "zh-tw:check": "node scripts/gen-zh-tw.mjs check",
    "dev": "node scripts/sync-openapi.mjs && node scripts/gen-zh-tw.mjs pages && vitepress dev",
    "build": "node scripts/sync-openapi.mjs && node scripts/gen-zh-tw.mjs pages && vitepress build",
    "check": "node scripts/check-meta.mjs && node scripts/gen-zh-tw.mjs pages && node scripts/check-docs.mjs",
```

在根目录 `.gitignore` 中加入一行 `site/zh-TW/`。

创建 `web/src/i18n/zh-TW.overrides.json` 与 `mobile/src/i18n/zh-TW.overrides.json`（`mobile/` 存在时），内容都是：

```json
{}
```

- [ ] **Step 5: 生成并验证**

Run: `pnpm --dir site exec node --test scripts/zh-tw.test.mjs && pnpm --dir site run zh-tw:json && pnpm --dir site run zh-tw:check`
Expected: 测试通过；输出 `wrote web/src/i18n/zh-TW.json`（与 `mobile/…`）；`check` 退出码 0。

Run: `node scripts/i18n-check.mjs web/src/i18n --placeholders vue`
Expected: `zh-TW` 没有任何警告（只剩 `ja.json` 缺失的一条）。

抽查生成结果：`grep -c '伺服器\|裝置\|設定' web/src/i18n/zh-TW.json` 应大于 0；若发现明显不符合台湾用语的转换，把正确译文写进 `zh-TW.overrides.json` 后重新运行 `zh-tw:json`。

- [ ] **Step 6: CI**

在 `.github/workflows/ci.yml` 的 `i18n` 任务中、`- uses: actions/setup-node@v7` 之后加入：

```yaml
      - uses: pnpm/action-setup@v6
        with:
          version: 10
      - run: pnpm --dir site install --frozen-lockfile
      - name: zh-TW is generated from zh-CN
        run: pnpm --dir site run zh-tw:check
```

- [ ] **Step 7: 提交**

```bash
git add site/scripts site/package.json site/pnpm-lock.yaml .gitignore web/src/i18n/zh-TW.json web/src/i18n/zh-TW.overrides.json mobile/src/i18n .github/workflows/ci.yml
git commit -m "feat(i18n): generate Traditional Chinese from Simplified Chinese with OpenCC"
```

---

### Task 21: 服务端接受 `zh-TW` 与 `ja`

**Files:**
- Modify: `hub/api/`（`validLocale` 所在文件，Task 0 G4）
- Modify: `proto/openapi.yaml`
- Modify（生成）: `web/src/api/schema.d.ts`（`pnpm --dir web run gen:api`）
- Create: `hub/api/locale_external_test.go`（外部测试包 `api_test`）

**Interfaces:**
- Consumes: `PATCH /api/v1/me`、`POST /api/v1/setup`（第 1 期计划 4）；`hubtest`。
- Produces: 用户语言可取 `""`、`en`、`zh-CN`、`zh-TW`、`ja`；其他值仍为 400 `bad_request`。服务端生成的报告与推送文案不在本计划范围（见规格澄清 9）。

- [ ] **Step 1: 写失败的测试**

创建 `hub/api/locale_external_test.go`：

```go
package api_test

import (
	"net/http"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

func TestAccountLocales(t *testing.T) {
	env := hubtest.New(t)
	for _, l := range []string{"zh-TW", "ja", "zh-CN", "en", ""} {
		r := env.Do(auth.RoleViewer, http.MethodPatch, "/api/v1/me", map[string]any{"locale": l})
		if r.Status != http.StatusOK {
			t.Errorf("locale %q = %d %s", l, r.Status, r.Body)
			continue
		}
		var me struct {
			Locale string `json:"locale"`
		}
		env.Do(auth.RoleViewer, http.MethodGet, "/api/v1/me", nil).JSON(&me)
		if me.Locale != l {
			t.Errorf("after PATCH %q, GET /me says %q", l, me.Locale)
		}
	}
	r := env.DoRaw(auth.RoleViewer, http.MethodPatch, "/api/v1/me", map[string]any{"locale": "fr"})
	if r.Status != http.StatusBadRequest || r.ErrorCode() != "bad_request" {
		t.Errorf("fr = %d %s", r.Status, r.Body)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./hub/api/ -run TestAccountLocales`
Expected: FAIL，`locale "zh-TW" = 400`（以及 OpenAPI 校验报告枚举不含 `zh-TW`）。

- [ ] **Step 3: 实现**

把 `validLocale` 整个替换为：

```go
// validLocale reports whether l is a locale the panel ships ("" follows the browser).
func validLocale(l string) bool {
	switch l {
	case "", "en", "zh-CN", "zh-TW", "ja":
		return true
	}
	return false
}
```

把同一包中两处错误文案 `locale must be "", "en" or "zh-CN"` 都替换为 `locale must be "", "en", "zh-CN", "zh-TW" or "ja"`（保持外层引号写法不变）。

在 `proto/openapi.yaml` 中，把 `SetupRequest` 与 `PatchMeRequest` 的 `locale: { type: string, enum: ["", en, zh-CN] }` 都替换为：

```yaml
locale: { type: string, enum: ["", en, zh-CN, zh-TW, ja] }
```

把 `User` 的 `locale` 说明替换为：

```yaml
locale: { type: string, description: 'Empty (follow the browser), "en", "zh-CN", "zh-TW" or "ja".' }
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test -tags nowebui ./hub/...`
Expected: 全部 `ok`（第 1 期 `"fr"` 返回 400 的测试仍通过）。

Run: `pnpm --dir web run gen:api && pnpm --dir web run check:api`
Expected: `gen-api: wrote src/api/schema.d.ts`，`check:api` 退出码 0（`Schemas['PatchMeRequest']['locale']`、`Schemas['SetupRequest']['locale']` 随之包含 `zh-TW`、`ja`，Task 22 依赖这一点）。

- [ ] **Step 5: 提交**

```bash
git add hub/api proto/openapi.yaml web/src/api/schema.d.ts
git commit -m "feat(hub): accept zh-TW and ja as account languages"
```

---

### Task 22: 网页登记四种语言

`p1-06` Task 5 的 `web/src/i18n/index.ts` 是网页唯一的语言模块（`LOCALES`、`LOCALE_LABEL_KEYS`、`pickLocale`、`createAppI18n`、单例 `i18n`、`setLocale` 等），`App.vue` 登录后调用 `setLocale(pickLocale(user.locale, browserLanguages()))`，测试辅助 `mountOptions()` 用 `createAppI18n('en')`。本任务只扩展这个模块，不另建语言模块；再改三处把语言写死成两种的界面：登录/初始化页共用的 `AuthFrame.vue`（语言分段控件）、`SetupView.vue`（提交给 `/api/v1/setup` 的 `locale`）、`AccountView.vue`（账户语言下拉）。

**Files:**
- Modify: `web/src/i18n/index.ts`（整个文件）
- Modify: `web/src/i18n/i18n.test.ts`（整个文件）
- Modify: `web/src/i18n/en.json`、`web/src/i18n/zh-CN.json`（`lang` 整个对象）
- Create: `web/src/i18n/ja.json`（若不存在，内容为 `{}`；Task 23 填写）
- Modify: `web/src/components/layout/AuthFrame.vue`（`<script setup>` 整块）
- Modify: `web/src/views/SetupView.vue`（`auth.setup(…)` 一行）
- Modify: `web/src/views/AccountView.vue`（`@/i18n` 的导入行；语言 `<select>` 整块）

**Interfaces:**
- Consumes: `p1-06` Task 5 的 `@/i18n`（见上）与 `lang.label`/`lang.en`/`lang.zhCN` 文案；`p1-06` Task 13 的 `AuthFrame.vue`（`SegmentedControl` 的 `options` 由 `LOCALES` 生成，`lang` 计算属性）、`SetupView.vue`（`useI18n()` 的 `locale`）；`p1-06` Task 23 的 `AccountView.vue`（`localeChoice` 绑定的 `<select>`，第一项 `value=""` 为「跟随浏览器」，`PATCH /api/v1/me`）；Task 20 的 `web/src/i18n/zh-TW.json`；Task 21 的服务端语言值与重新生成的 `Schemas['SetupRequest']['locale']`、`Schemas['PatchMeRequest']['locale']`（含 `zh-TW`、`ja`）；vue-i18n v11 `createI18n` 选项 `missingWarn`、`fallbackWarn`。
- Produces（`@/i18n`，其余导出不变）：
  ```ts
  export const LOCALES = ['en', 'zh-CN', 'zh-TW', 'ja'] as const
  export type Locale = (typeof LOCALES)[number]
  export const LOCALE_LABEL_KEYS: Record<Locale, string>   // lang.en, lang.zhCN, lang.zhTW, lang.ja
  export function isLocale(v: string | null | undefined): v is Locale
  export function pickLocale(user: string | null | undefined, browser: readonly string[]): Locale
  ```
  规则：用户设置是四种之一时用它；否则依次看浏览器语言，第一个能识别的生效——中文先看书写系统（`Hant` → `zh-TW`，`Hans` → `zh-CN`），再看地区（`TW`、`HK`、`MO` → `zh-TW`），其余中文为 `zh-CN`；`ja*` → `ja`；`en*` → `en`；都不识别时英文。缺失的键回退英文（`fallbackLocale: 'en'`），不打印缺键警告。语言包新增 `lang.zhTW = "繁體中文"`、`lang.ja = "日本語"`（每种语言用其本身的名字，所有语言包相同）。

- [ ] **Step 1: 写失败的测试**

若 `web/src/i18n/ja.json` 不存在，创建它，内容为：

```json
{}
```

把 `web/src/i18n/i18n.test.ts` 整个替换为（保留 `p1-06` 原有的全部检查，增加可选语言与新 `pickLocale` 规则）：

```ts
// @vitest-environment node
import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'
import en from './en.json'
import { isLocale, LOCALE_LABEL_KEYS, LOCALES, pickLocale } from './index'
import ja from './ja.json'
import zh from './zh-CN.json'
import zhTW from './zh-TW.json'

type Tree = { [k: string]: string | Tree }

function flatten(tree: Tree, prefix = '', out = new Map<string, string>()): Map<string, string> {
  for (const [k, v] of Object.entries(tree)) {
    const key = prefix ? `${prefix}.${k}` : k
    if (typeof v === 'string') out.set(key, v)
    else flatten(v, key, out)
  }
  return out
}

const EN = flatten(en as unknown as Tree)
const ZH = flatten(zh as unknown as Tree)
// zh-TW (generated with OpenCC) and ja (machine-drafted) may lack keys: they
// fall back to English and the CI i18n job only warns (scripts/i18n-check.mjs).
const OPTIONAL: Array<[string, Map<string, string>]> = [
  ['zh-TW', flatten(zhTW as unknown as Tree)],
  ['ja', flatten(ja as unknown as Tree)],
]
const ALL = [EN, ZH, ...OPTIONAL.map(([, m]) => m)]
const placeholders = (s: string) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort()

const SRC = fileURLToPath(new URL('..', import.meta.url))
function sources(dir = SRC): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    const p = join(dir, e.name)
    if (e.isDirectory()) return sources(p)
    return /\.(ts|vue)$/.test(e.name) && !e.name.endsWith('.test.ts') ? [p] : []
  })
}

describe('message files', () => {
  it('en and zh-CN have exactly the same keys', () => {
    expect([...ZH.keys()].filter((k) => !EN.has(k)), 'only in zh-CN.json').toEqual([])
    expect([...EN.keys()].filter((k) => !ZH.has(k)), 'only in en.json').toEqual([])
  })

  it('zh-TW and ja have no keys that English lacks', () => {
    for (const [name, m] of OPTIONAL) expect([...m.keys()].filter((k) => !EN.has(k)), name).toEqual([])
  })

  it('have no empty messages', () => {
    for (const m of ALL) for (const [k, v] of m) expect(v.trim(), k).not.toBe('')
  })

  it('use the same placeholders in every language', () => {
    for (const [k, v] of EN) expect(placeholders(ZH.get(k) ?? ''), k).toEqual(placeholders(v))
    for (const [name, m] of OPTIONAL) {
      for (const [k, v] of m) expect(placeholders(v), `${name}: ${k}`).toEqual(placeholders(EN.get(k) ?? ''))
    }
  })

  it('avoid vue-i18n syntax characters outside {placeholders}', () => {
    for (const m of ALL) {
      for (const [k, v] of m) {
        expect(/[@|]/.test(v), `${k}: "@" and "|" are message syntax`).toBe(false)
        expect(/[{}]/.test(v.replace(/\{\w+\}/g, '')), `${k}: stray brace`).toBe(false)
      }
    }
  })

  it('name every language in the required files', () => {
    for (const key of Object.values(LOCALE_LABEL_KEYS)) {
      expect(EN.has(key), key).toBe(true)
      expect(ZH.has(key), key).toBe(true)
    }
  })
})

describe('keys used by the code', () => {
  it('exist for every literal key in the sources', () => {
    const patterns = [
      /\b(?:t|translate)\(\s*'([A-Za-z0-9_.]+)'/g,
      /\b(?:key|labelKey|titleKey):\s*'([A-Za-z]+\.[A-Za-z0-9_.]+)'/g,
      /:\s*'((?:range|lang)\.[A-Za-z0-9]+)'/g,
    ]
    const missing: string[] = []
    for (const file of sources()) {
      const text = readFileSync(file, 'utf8')
      for (const re of patterns) {
        for (const m of text.matchAll(re)) if (!EN.has(m[1]!)) missing.push(`${file.slice(SRC.length)}: ${m[1]}`)
      }
    }
    expect(missing).toEqual([])
  })
})

describe('locales', () => {
  it('registers four locales', () => {
    expect(LOCALES).toEqual(['en', 'zh-CN', 'zh-TW', 'ja'])
    expect(isLocale('ja')).toBe(true)
    expect(isLocale('zh-TW')).toBe(true)
    expect(isLocale('fr')).toBe(false)
    expect(isLocale('')).toBe(false)
    expect(isLocale(null)).toBe(false)
  })

  it('prefers the user setting, then the browser, then English', () => {
    expect(pickLocale('zh-CN', ['en-US'])).toBe('zh-CN')
    expect(pickLocale('ja', ['zh-CN'])).toBe('ja')
    expect(pickLocale('zh-TW', [])).toBe('zh-TW')
    expect(pickLocale('', ['zh-TW', 'en'])).toBe('zh-TW')
    expect(pickLocale(null, ['fr-FR', 'en-GB'])).toBe('en')
    expect(pickLocale(undefined, ['fr-FR'])).toBe('en')
    expect(pickLocale('de', [])).toBe('en')
    expect(pickLocale('fr', ['ja'])).toBe('ja')
  })

  it('splits Chinese by script first, then by region', () => {
    expect(pickLocale(null, ['zh-HK'])).toBe('zh-TW')
    expect(pickLocale(null, ['zh-MO'])).toBe('zh-TW')
    expect(pickLocale(null, ['zh-Hant'])).toBe('zh-TW')
    expect(pickLocale(null, ['zh-Hant-TW'])).toBe('zh-TW')
    expect(pickLocale(null, ['zh-Hans-HK'])).toBe('zh-CN')
    expect(pickLocale(null, ['zh-Hans-SG'])).toBe('zh-CN')
    expect(pickLocale(null, ['zh-CN'])).toBe('zh-CN')
    expect(pickLocale(null, ['zh'])).toBe('zh-CN')
    expect(pickLocale(null, ['ja-JP'])).toBe('ja')
    expect(pickLocale(null, ['fr-FR', 'ja'])).toBe('ja')
  })
})
```

- [ ] **Step 2: 运行测试确认失败**

Run: `pnpm --dir web exec vitest run src/i18n`
Expected: FAIL——`isLocale` 不是函数（`index.ts` 还没有导出它）；`LOCALES` 仍为 `['en', 'zh-CN']`；`pickLocale('', ['zh-TW', 'en'])` 得到 `zh-CN`。`no-cjk.test.ts` 与 `dynamic-keys.test.ts` 不受影响。

- [ ] **Step 3: 实现语言模块与文案**

把 `web/src/i18n/index.ts` 整个替换为：

```ts
import { createI18n } from 'vue-i18n'
import en from './en.json'
import ja from './ja.json'
import zhCN from './zh-CN.json'
import zhTW from './zh-TW.json'

// English is the source language. zh-TW is generated from zh-CN with OpenCC
// and ja is machine-drafted; both may lack keys, which fall back to English.
export const LOCALES = ['en', 'zh-CN', 'zh-TW', 'ja'] as const
export type Locale = (typeof LOCALES)[number]

// Each language is named in its own language, in every message file.
export const LOCALE_LABEL_KEYS: Record<Locale, string> = {
  en: 'lang.en',
  'zh-CN': 'lang.zhCN',
  'zh-TW': 'lang.zhTW',
  ja: 'lang.ja',
}

export function isLocale(v: string | null | undefined): v is Locale {
  return (LOCALES as readonly string[]).includes(v ?? '')
}

// browserLocale maps one BCP 47 tag. Chinese is split by script first
// (zh-Hans-HK is Simplified), then by region (zh-TW, zh-HK, zh-MO).
function browserLocale(tag: string): Locale | null {
  const parts = tag.toLowerCase().split('-')
  switch (parts[0]) {
    case 'zh':
      if (parts.includes('hant')) return 'zh-TW'
      if (parts.includes('hans')) return 'zh-CN'
      return parts.some((p) => p === 'tw' || p === 'hk' || p === 'mo') ? 'zh-TW' : 'zh-CN'
    case 'ja':
      return 'ja'
    case 'en':
      return 'en'
    default:
      return null
  }
}

// pickLocale: the user's setting first ("" follows the browser), then the
// browser languages in order, then English.
export function pickLocale(user: string | null | undefined, browser: readonly string[]): Locale {
  if (isLocale(user)) return user
  for (const tag of browser) {
    const l = browserLocale(tag)
    if (l) return l
  }
  return 'en'
}

export function browserLanguages(): readonly string[] {
  if (typeof navigator === 'undefined') return []
  return navigator.languages && navigator.languages.length > 0 ? navigator.languages : [navigator.language]
}

export function createAppI18n(locale: Locale) {
  return createI18n({
    legacy: false,
    locale,
    fallbackLocale: 'en',
    messages: { en, 'zh-CN': zhCN, 'zh-TW': zhTW, ja },
    // zh-TW and ja may lack keys on purpose: they fall back to English.
    missingWarn: false,
    fallbackWarn: false,
  })
}

export const i18n = createAppI18n(pickLocale(null, browserLanguages()))

export function setLocale(locale: Locale): void {
  i18n.global.locale.value = locale
  document.documentElement.lang = locale
}

export function currentLocale(): Locale {
  return i18n.global.locale.value
}

// translate is for code outside components (stores, router guards).
export function translate(key: string, params: Record<string, unknown> = {}): string {
  return i18n.global.t(key, params)
}

export function hasMessage(key: string): boolean {
  return i18n.global.te(key, 'en')
}
```

（与 `p1-06` 的版本相比：`LOCALES`、`LOCALE_LABEL_KEYS`、`messages` 各多两种语言，新增 `isLocale` 与 `browserLocale`，`createI18n` 关闭缺键警告；其余导出逐字未变。若 vue-tsc 因 `ja.json` 暂为 `{}` 而报消息结构不一致，把 `messages` 一行改为 `messages: { en, 'zh-CN': zhCN, 'zh-TW': zhTW, ja } as Record<Locale, typeof en>`。）

在 `web/src/i18n/en.json` 中把 `lang` 整个对象替换为：

```json
  "lang": {
    "label": "Language",
    "en": "English",
    "zhCN": "简体中文",
    "zhTW": "繁體中文",
    "ja": "日本語"
  },
```

在 `web/src/i18n/zh-CN.json` 中把 `lang` 整个对象替换为：

```json
  "lang": {
    "label": "语言",
    "en": "English",
    "zhCN": "简体中文",
    "zhTW": "繁體中文",
    "ja": "日本語"
  },
```

然后运行 `pnpm --dir site run zh-tw:json`（Task 20）重新生成 `web/src/i18n/zh-TW.json`。

- [ ] **Step 4: 三处语言选择**

把 `web/src/components/layout/AuthFrame.vue` 的 `<script setup lang="ts">` 整块替换为（模板不变；`lang` 的 getter 不再只认两种语言）：

```vue
<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { isLocale, LOCALE_LABEL_KEYS, LOCALES, type Locale } from '@/i18n'
import SegmentedControl from '../SegmentedControl.vue'

withDefaults(defineProps<{ title: string; subtitle?: string }>(), { subtitle: '' })
const { t, locale } = useI18n()
const options = computed(() => LOCALES.map((l) => ({ value: l, label: t(LOCALE_LABEL_KEYS[l]) })))
// Changes the language of this page only; after sign-in the user's own setting applies.
const lang = computed<Locale>({
  get: () => (isLocale(locale.value) ? locale.value : 'en'),
  set: (l) => {
    locale.value = l
    document.documentElement.lang = l
  },
})
</script>
```

在 `web/src/views/SetupView.vue` 中，把

```ts
    await auth.setup({ username: form.username, password: form.password, locale: locale.value === 'zh-CN' ? 'zh-CN' : 'en' })
```

替换为

```ts
    await auth.setup({ username: form.username, password: form.password, locale: isLocale(locale.value) ? locale.value : 'en' })
```

并在该文件的 `<script setup>` 导入中加入 `import { isLocale } from '@/i18n'`。

在 `web/src/views/AccountView.vue` 中，把 `import { LOCALE_LABEL_KEYS } from '@/i18n'` 替换为 `import { LOCALE_LABEL_KEYS, LOCALES } from '@/i18n'`，并把语言下拉整个替换为（保留「跟随浏览器」一项）：

```vue
          <select :id="f.id" v-model="localeChoice" class="select" :aria-describedby="f.describedby">
            <option value="">{{ t('account.languageAuto') }}</option>
            <option v-for="l in LOCALES" :key="l" :value="l">{{ t(LOCALE_LABEL_KEYS[l]) }}</option>
          </select>
```

`App.vue` 不用改：它调用的 `pickLocale` 已经认识四种语言（Task 0 G3）。Task 0 G2 若记录了其他写死 `'zh-CN' ? 'zh-CN' : 'en'` 的位置，同样改为 `isLocale(x) ? x : 'en'`。

- [ ] **Step 5: 运行测试确认通过**

Run: `pnpm --dir web exec vitest run src/i18n && pnpm --dir web run typecheck && pnpm --dir web run test && pnpm --dir web run build`
Expected: 全部通过。若 `LoginView.test.ts`、`SetupView.test.ts` 断言了语言选项的个数或文字（两种），把期望改为四种（`English`、`简体中文`、`繁體中文`、`日本語`），不要改实现。

手动检查：`pnpm --dir web run dev`；浏览器首选语言设为日语时登录页为日语（Task 23 之前多数文字仍是英文），语言分段控件有四项；账户页下拉出现四种语言，选「繁體中文」后界面立即切换，刷新后保持（`App.vue` 按用户设置切换）。

- [ ] **Step 6: 提交**

```bash
git add web/src
git commit -m "feat(web): register Traditional Chinese and Japanese"
```

---

### Task 23: 网页日语草稿

**Files:**
- Modify: `web/src/i18n/ja.json`

**Interfaces:**
- Consumes: `web/src/i18n/en.json`（执行时的完整内容）、本部分开头的术语表、Task 19 的检查脚本。
- Produces: 与 `en.json` 结构相同的日语语言包（机器起草，待母语者审校）。

本任务的译文内容取决于执行时 `en.json` 的全部键（由第 1–5 期各计划累积写入，本计划编写时尚不存在），因此这里给出的是必须遵守的规则与验收命令，而不是逐键译文（见规格澄清 7）。

- [ ] **Step 1: 起草**

以 `web/src/i18n/en.json` 为源、`zh-CN.json` 为参考，逐键写出日语，保存为 `web/src/i18n/ja.json`，规则：

1. 结构与键名和 `en.json` 完全相同（嵌套对象，同样的顺序）；不得新增键。
2. 占位符 `{name}` 原样保留，名字不变；可以调整它在句中的位置。
3. 术语按本部分开头的术语表；产品名 `OmniViewPlus`、`OpenWrt`、`Docker`、`Prometheus`、`MCP`、`TOTP`、`OIDC` 等专有名词不翻译；配置键、命令、路径（如 `OVP_PUBLIC_URL`、`ovp-agent install`）不翻译。
4. 文体：按钮、标签、表头用简短的名词或动词基本形（例：「保存」「削除」「再試行」）；说明与提示句用です・ます体。
5. 单位与数字格式不写在文案里（由 `Intl` 格式化）。
6. 拿不准的键宁可留空不写（运行时回退英文，CI 警告），不要写出意思不确定的译文。
7. `lang.en`、`lang.zhCN`、`lang.zhTW`、`lang.ja` 原样照抄 `en.json`（每种语言用其本身的名字，Task 22）；`lang.label` 照常翻译（「言語」）。

- [ ] **Step 2: 检查**

Run: `node scripts/i18n-check.mjs web/src/i18n --placeholders vue`
Expected: `0 error(s)`；警告只剩 Step 1 第 6 条有意留空的键（目标为 0）。

Run: `pnpm --dir web exec vitest run src/i18n && pnpm --dir web run build`
Expected: 通过。

手动检查：浏览器语言设为日语，逐页打开总览、设备详情、告警、设置、账户、关于；没有截断、没有占位符原样露出（如 `{name}`）。

- [ ] **Step 3: 提交**

```bash
git add web/src/i18n/ja.json
git commit -m "feat(web): add a machine-drafted Japanese translation (needs native review)"
```

---

### Task 24: App 登记四种语言

**Files:**
- Modify: `mobile/src/i18n/index.ts`（整个文件）、`mobile/src/stores/prefs.ts`（`LanguagePref`）、`mobile/app.config.ts`（`supportedLocales`）
- Modify: `mobile/src/i18n/__tests__/i18n.test.ts`、`parity.test.ts`（整个文件）
- Create: `mobile/src/i18n/ja.json`
- 若已有语言选择界面（第 4 期后续计划），在其中加入新语言

**Interfaces:**
- Consumes: Task 20 的 `mobile/src/i18n/zh-TW.json`；`p4-02` Task 8 的 `initI18n`、`applyLanguage`、`resolveLanguage`、`detectLanguage`、`API_ERROR_KEYS`；expo-localization `getLocales()` 的 `languageTag`、`languageCode`、`languageScriptCode`。
- Produces:
  ```ts
  export type Language = 'zh-CN' | 'zh-TW' | 'ja' | 'en';
  export const LANGUAGES: readonly Language[]                // ['zh-CN', 'zh-TW', 'ja', 'en']
  export const LANGUAGE_NAMES: Record<Language, string>
  export function detectLanguage(locales: readonly LocaleInfo[]): Language
  // LanguagePref = 'system' | Language
  ```
  繁体判定：先看脚本（`Hant` → 繁体，`Hans` → 简体，来自 `languageScriptCode` 或 `languageTag`），再看语言标签里的地区（`TW`、`HK`、`MO` → 繁体）；不使用设备的「地区」设置（`regionCode`），以免把在台湾使用简体中文的人判成繁体。

- [ ] **Step 1: 写失败的测试**

把 `mobile/src/i18n/__tests__/i18n.test.ts` 整个替换为：

```ts
import { getLocales } from 'expo-localization';

import { API_ERROR_KEYS } from '@/api/errorKey';

import i18n, { applyLanguage, detectLanguage, initI18n, LANGUAGE_NAMES, LANGUAGES, resolveLanguage } from '../index';

describe('language selection', () => {
  it('maps the first system locale', () => {
    expect(detectLanguage([{ languageCode: 'zh', languageTag: 'zh-Hans-CN' }])).toBe('zh-CN');
    expect(detectLanguage([{ languageCode: 'zh', languageTag: 'zh-Hant-HK' }])).toBe('zh-TW');
    expect(detectLanguage([{ languageCode: 'zh', languageTag: 'zh-TW' }])).toBe('zh-TW');
    expect(detectLanguage([{ languageCode: 'zh', languageTag: 'zh-CN', languageScriptCode: 'Hant' }])).toBe('zh-TW');
    expect(detectLanguage([{ languageCode: 'zh' }, { languageCode: 'en' }])).toBe('zh-CN');
    expect(detectLanguage([{ languageCode: 'ja', languageTag: 'ja-JP' }])).toBe('ja');
    expect(detectLanguage([{ languageCode: 'en' }, { languageCode: 'zh' }])).toBe('en');
    expect(detectLanguage([{ languageCode: 'fr' }])).toBe('en');
    expect(detectLanguage([{ languageCode: null }])).toBe('en');
    expect(detectLanguage([])).toBe('en');
  });

  it('resolves the preference', () => {
    expect(LANGUAGES).toEqual(['zh-CN', 'zh-TW', 'ja', 'en']);
    expect(Object.keys(LANGUAGE_NAMES).sort()).toEqual([...LANGUAGES].sort());
    expect(resolveLanguage('zh-TW')).toBe('zh-TW');
    expect(resolveLanguage('ja')).toBe('ja');
    expect(resolveLanguage('en')).toBe('en');
    (getLocales as jest.Mock).mockReturnValueOnce([{ languageTag: 'zh-Hans-CN', languageCode: 'zh' }]);
    expect(resolveLanguage('system')).toBe('zh-CN');
    expect(resolveLanguage('system')).toBe('en');
  });
});

describe('i18n instance', () => {
  it('initializes once and switches language', async () => {
    initI18n('en');
    expect(i18n.isInitialized).toBe(true);
    expect(i18n.t('tabs.overview')).toBe('Overview');

    initI18n('zh-CN');
    expect(i18n.language).toBe('en');

    await applyLanguage('zh-CN');
    expect(i18n.t('tabs.overview')).toBe('总览');
    expect(i18n.t('connect.reauthMessage', { name: 'Home' })).toContain('Home');

    await applyLanguage('zh-TW');
    expect(i18n.t('tabs.overview')).toBe('總覽');

    await applyLanguage('en');
    expect(i18n.t('tabs.overview')).toBe('Overview');
  });

  it('falls back to English for keys a language lacks', async () => {
    initI18n('en');
    await applyLanguage('ja');
    expect(i18n.t('tabs.overview')).not.toBe('tabs.overview');
    await applyLanguage('en');
  });

  it('has a message for every API error key in both complete languages', () => {
    initI18n('en');
    for (const key of API_ERROR_KEYS) {
      expect([key, i18n.exists(key, { lng: 'en' })]).toEqual([key, true]);
      expect([key, i18n.exists(key, { lng: 'zh-CN' })]).toEqual([key, true]);
    }
  });
});
```

把 `mobile/src/i18n/__tests__/parity.test.ts` 整个替换为：

```ts
import en from '../en.json';
import ja from '../ja.json';
import zhCN from '../zh-CN.json';
import zhTW from '../zh-TW.json';

type Tree = { [key: string]: string | Tree };

function flatten(tree: Tree, prefix = '', out: Record<string, string> = {}): Record<string, string> {
  for (const [k, v] of Object.entries(tree)) {
    const key = prefix ? `${prefix}.${k}` : k;
    if (typeof v === 'string') out[key] = v;
    else flatten(v, key, out);
  }
  return out;
}

function placeholders(text: string): string[] {
  return [...new Set([...text.matchAll(/\{\{\s*(\w+)\s*\}\}/g)].map((m) => m[1]))].sort();
}

const enFlat = flatten(en as Tree);
const zhFlat = flatten(zhCN as Tree);
const optional: Array<[string, Record<string, string>]> = [
  ['zh-TW', flatten(zhTW as Tree)],
  ['ja', flatten(ja as Tree)],
];

describe('language files', () => {
  it('en and zh-CN have exactly the same keys', () => {
    expect(Object.keys(zhFlat).sort()).toEqual(Object.keys(enFlat).sort());
  });

  it('have no empty strings in en and zh-CN', () => {
    for (const flat of [enFlat, zhFlat]) {
      for (const [key, text] of Object.entries(flat)) expect([key, text.length > 0]).toEqual([key, true]);
    }
  });

  it('use the same placeholders in every language', () => {
    for (const [, flat] of [['zh-CN', zhFlat] as const, ...optional]) {
      for (const [key, text] of Object.entries(flat)) {
        if (!(key in enFlat)) continue;
        expect([key, placeholders(text)]).toEqual([key, placeholders(enFlat[key])]);
      }
    }
  });

  it('zh-TW and ja contain no keys English lacks', () => {
    for (const [name, flat] of optional) {
      expect([name, Object.keys(flat).filter((k) => !(k in enFlat))]).toEqual([name, []]);
    }
  });

  it('name keys as area.name in lowerCamelCase', () => {
    for (const key of Object.keys(enFlat)) {
      expect(key).toMatch(/^[a-z][A-Za-z0-9]*\.[a-z][A-Za-z0-9]*$/);
    }
  });
});
```

（`p4-02` 原测试的第四条「键名格式」保留在上面最后一个用例中；若原文件还有其他用例，把它们原样追加到这个 `describe` 末尾。）

- [ ] **Step 2: 运行测试确认失败**

Run（在 `mobile/` 下）: `pnpm exec jest src/i18n`
Expected: FAIL，`Cannot find module '../ja.json'` 与 `LANGUAGE_NAMES` 未定义。

- [ ] **Step 3: 实现**

若 `mobile/src/i18n/ja.json` 不存在，先创建为 `{}`（Step 5 填写）。把 `mobile/src/i18n/index.ts` 整个替换为：

```ts
import { getLocales } from 'expo-localization';
import i18n from 'i18next';
import { initReactI18next } from 'react-i18next';

import type { LanguagePref } from '@/stores/prefs';

import en from './en.json';
import ja from './ja.json';
import zhCN from './zh-CN.json';
import zhTW from './zh-TW.json';

export type Language = 'zh-CN' | 'zh-TW' | 'ja' | 'en';

export const LANGUAGES: readonly Language[] = ['zh-CN', 'zh-TW', 'ja', 'en'];

/** Shown in the language menu in each language's own script. */
export const LANGUAGE_NAMES: Record<Language, string> = {
  'zh-CN': '简体中文',
  'zh-TW': '繁體中文',
  ja: '日本語',
  en: 'English',
};

const resources = {
  en: { translation: en },
  'zh-CN': { translation: zhCN },
  'zh-TW': { translation: zhTW },
  ja: { translation: ja },
};

type LocaleInfo = {
  languageCode: string | null;
  languageTag?: string | null;
  languageScriptCode?: string | null;
};

function isTraditional(l: LocaleInfo): boolean {
  const tag = (l.languageTag ?? '').toLowerCase();
  const script = (l.languageScriptCode ?? '').toLowerCase();
  if (script === 'hant' || /(^|-)hant(-|$)/.test(tag)) return true;
  if (script === 'hans' || /(^|-)hans(-|$)/.test(tag)) return false;
  return /-(tw|hk|mo)$/.test(tag);
}

/** The first system locale decides; Chinese is split by script, then by the region in the language tag. */
export function detectLanguage(locales: readonly LocaleInfo[]): Language {
  const l = locales[0];
  if (!l) return 'en';
  if (l.languageCode === 'zh') return isTraditional(l) ? 'zh-TW' : 'zh-CN';
  if (l.languageCode === 'ja') return 'ja';
  return 'en';
}

export function resolveLanguage(pref: LanguagePref): Language {
  return pref === 'system' ? detectLanguage(getLocales()) : pref;
}

/** Initializes i18next once, synchronously. Later calls do nothing; use applyLanguage to switch. */
export function initI18n(pref: LanguagePref): typeof i18n {
  if (i18n.isInitialized) return i18n;
  void i18n.use(initReactI18next).init({
    resources,
    lng: resolveLanguage(pref),
    fallbackLng: 'en', // zh-TW and ja may lack keys
    initAsync: false,
    interpolation: { escapeValue: false },
    react: { useSuspense: false },
  });
  return i18n;
}

export async function applyLanguage(pref: LanguagePref): Promise<void> {
  const language = resolveLanguage(pref);
  if (i18n.language !== language) await i18n.changeLanguage(language);
}

export default i18n;
```

在 `mobile/src/stores/prefs.ts` 中把 `export type LanguagePref = 'system' | 'zh-CN' | 'en';` 替换为：

```ts
export type LanguagePref = 'system' | 'zh-CN' | 'zh-TW' | 'ja' | 'en';
```

（持久化版本号不变：旧数据中的值仍然合法。）

在 `mobile/app.config.ts` 中把每一处（Task 0 G6 记录的次数）

```ts
['expo-localization', { supportedLocales: { ios: ['en', 'zh-Hans'], android: ['en', 'zh-CN'] } }]
```

替换为：

```ts
['expo-localization', { supportedLocales: { ios: ['en', 'zh-Hans', 'zh-Hant', 'ja'], android: ['en', 'zh-CN', 'zh-TW', 'ja'] } }]
```

若此时已有语言选择界面（`grep -rn "setLanguage(" mobile/app mobile/src --include=*.tsx`），把其中写死的选项改为遍历 `LANGUAGES`、显示 `LANGUAGE_NAMES[l]`，「跟随系统」一项保留。

- [ ] **Step 4: 运行测试确认通过**

Run（在 `mobile/` 下）: `pnpm exec jest src/i18n && pnpm typecheck && pnpm lint`
Expected: 全部通过（`sources.test.ts` 不受影响：`LANGUAGE_NAMES` 中的中日文字位于 `src/i18n` 内，该目录不在禁止 CJK 的范围）。

- [ ] **Step 5: 日语草稿**

按 Task 23 Step 1 的同样规则（占位符为 `{{name}}`），以 `mobile/src/i18n/en.json` 为源写出 `mobile/src/i18n/ja.json`。

Run（仓库根目录）: `node scripts/i18n-check.mjs mobile/src/i18n --placeholders i18next`
Expected: `0 error(s)`。

Run（在 `mobile/` 下）: `pnpm exec jest`
Expected: 全部通过。

- [ ] **Step 6: 提交**

```bash
git add mobile
git commit -m "feat(mobile): add Traditional Chinese and a machine-drafted Japanese translation"
```

---

### Task 25: 官网四种语言

**Files:**
- Modify: `site/.vitepress/config.ts`（导入、`search.options.locales`、`locales`）
- Create: `site/.vitepress/locales/zh-tw.ts`、`site/.vitepress/locales/ja.ts`
- Modify: `site/.vitepress/theme/i18n.ts`（整个文件）
- Modify: `site/scripts/check-docs.mjs`（双语配对部分）

**Interfaces:**
- Consumes: Task 20 的 `toTW`、`convertTree`、`zh-tw:pages`；`p1-08` 的 `en`、`zh`、`zhSearch`（`site/.vitepress/locales/en.ts`、`zh.ts`）、`themeStrings(lang)`、`check-docs.mjs` 的 `listMarkdown`、`problems`、`siteDir`。
- Produces: 语言 `zh-TW`（`/zh-TW/`，配置由 `zh` 经 OpenCC 转换得到，页面构建时生成）与 `ja`（`/ja/`，导航与侧栏由英文结构加日语标签得到；没有日语页面的条目链接到英文页）；文档结构检查认识四种语言。

- [ ] **Step 1: 繁体与日语的站点配置**

创建 `site/.vitepress/locales/zh-tw.ts`：

```ts
import type { DefaultTheme, LocaleSpecificConfig } from 'vitepress'
import { toTW } from '../../scripts/zh-tw.mjs'
import { zh, zhSearch } from './zh'

// zh-TW is zh with every string converted by OpenCC and every /zh/ link
// moved to /zh-TW/ (the pages themselves are generated the same way).
function convert<T>(value: T): T {
  if (typeof value === 'string') {
    if (value.startsWith('/zh/')) return ('/zh-TW/' + value.slice(4)) as T
    if (value.startsWith('^/zh/')) return ('^/zh-TW/' + value.slice(5)) as T
    return toTW(value) as T
  }
  if (Array.isArray(value)) return value.map(convert) as T
  if (value !== null && typeof value === 'object') {
    return Object.fromEntries(Object.entries(value).map(([k, v]) => [k, convert(v)])) as T
  }
  return value
}

export const zhTW: LocaleSpecificConfig<DefaultTheme.Config> = convert(zh)
export const zhTWSearch: Partial<Omit<DefaultTheme.LocalSearchOptions, 'locales'>> = convert(zhSearch)
```

创建 `site/.vitepress/locales/ja.ts`：

```ts
import { existsSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import type { DefaultTheme, LocaleSpecificConfig } from 'vitepress'
import { en } from './en'

const siteDir = fileURLToPath(new URL('../../', import.meta.url))

// Japanese labels of the English navigation; labels not listed stay English.
const LABELS: Record<string, string> = {
  Guide: 'ガイド',
  Reference: 'リファレンス',
  'Hub configuration': 'ハブの設定',
  'Agent configuration': 'エージェントの設定',
  'REST API': 'REST API',
  Contact: '連絡先',
  Project: 'プロジェクト',
  Roadmap: 'ロードマップ',
  Changelog: '変更履歴',
  Contributing: '貢献ガイド',
  'Getting started': 'はじめに',
  'Quick start': 'クイックスタート',
  'Install with Docker': 'Docker でインストール',
  'Install with the script': 'スクリプトでインストール',
  FreeBSD: 'FreeBSD',
  'pfSense and OPNsense (not verified)': 'pfSense と OPNsense（未検証）',
  'Using OmniViewPlus': '使い方',
  'Alerts and notifications': 'アラートと通知',
  'Update checks': '更新の確認',
  'Per-client traffic on OpenWrt': 'OpenWrt のクライアント別トラフィック',
  FAQ: 'よくある質問',
}

// A link goes to the Japanese page when it exists, otherwise to English.
function jaLink(link: string): string {
  if (!link.startsWith('/')) return link
  const page = link === '/' ? 'index' : link.slice(1).replace(/\/$/, '/index')
  return existsSync(`${siteDir}ja/${page}.md`) ? `/ja${link}` : link
}

function convert<T>(value: T): T {
  if (Array.isArray(value)) return value.map(convert) as T
  if (value !== null && typeof value === 'object') {
    const out: Record<string, unknown> = {}
    for (const [k, v] of Object.entries(value)) {
      if (k === 'text' && typeof v === 'string') out[k] = LABELS[v] ?? v
      else if (k === 'link' && typeof v === 'string') out[k] = jaLink(v)
      else if (k === 'activeMatch' && typeof v === 'string') out[k] = v.replace(/^\^\//, '^/(ja/)?')
      else out[k] = convert(v)
    }
    return out as T
  }
  return value
}

export const ja: LocaleSpecificConfig<DefaultTheme.Config> = {
  description:
    '軽量なセルフホスト型サーバー監視：Go のハブ、小さな Go エージェント、Web パネル。メトリクス、プローブ、アラート、通知を単一のバイナリで。',
  themeConfig: {
    ...convert(en.themeConfig),
    editLink: { pattern: en.themeConfig?.editLink?.pattern ?? '', text: 'GitHub でこのページを編集' },
    docFooter: { prev: '前のページ', next: '次のページ' },
    outline: { label: 'このページの内容' },
    lastUpdated: { text: '最終更新' },
    langMenuLabel: '言語を切り替え',
    returnToTopLabel: 'トップへ戻る',
    sidebarMenuLabel: 'メニュー',
    darkModeSwitchLabel: 'テーマ',
    lightModeSwitchTitle: 'ライトモードに切り替え',
    darkModeSwitchTitle: 'ダークモードに切り替え',
    skipToContentLabel: '本文へ移動',
    notFound: {
      title: 'ページが見つかりません',
      quote: 'リンクが古いか、ページが移動した可能性があります。',
      linkLabel: 'ホームへ戻る',
      linkText: 'ホームへ戻る',
    },
  },
}

export const jaSearch: Partial<Omit<DefaultTheme.LocalSearchOptions, 'locales'>> = {
  translations: {
    button: { buttonText: 'ドキュメントを検索', buttonAriaLabel: 'ドキュメントを検索' },
    modal: {
      displayDetails: '詳細を表示',
      resetButtonTitle: '検索をクリア',
      backButtonTitle: '検索を閉じる',
      noResultsText: '一致する結果がありません',
      footer: {
        selectText: '選択',
        selectKeyAriaLabel: 'Enter キー',
        navigateText: '移動',
        navigateUpKeyAriaLabel: '上矢印キー',
        navigateDownKeyAriaLabel: '下矢印キー',
        closeText: '閉じる',
        closeKeyAriaLabel: 'Esc キー',
      },
    },
  },
}
```

- [ ] **Step 2: 接入配置**

在 `site/.vitepress/config.ts` 中：

1. 在 `import { zh, zhSearch } from './locales/zh'` 之后加入：

```ts
import { ja, jaSearch } from './locales/ja'
import { zhTW, zhTWSearch } from './locales/zh-tw'
```

2. 把 `search.options.locales` 块替换为：

```ts
        locales: {
          zh: zhSearch,
          'zh-TW': zhTWSearch,
          ja: jaSearch,
        },
```

3. 把顶层 `locales` 块替换为：

```ts
  locales: {
    root: { label: 'English', lang: 'en-US', ...en },
    zh: { label: '简体中文', lang: 'zh-CN', link: '/zh/', ...zh },
    'zh-TW': { label: '繁體中文', lang: 'zh-TW', link: '/zh-TW/', ...zhTW },
    ja: { label: '日本語', lang: 'ja-JP', link: '/ja/', ...ja },
  },
```

本地搜索的分词函数 `tokenize` 用 `Intl.Segmenter` 的词粒度，它对中文与日文都按 ICU 词典切分，不需要改动。

- [ ] **Step 3: 主题文字**

把 `site/.vitepress/theme/i18n.ts` 整个替换为：

```ts
// Strings used by theme components (not by Markdown pages).
export interface ThemeStrings {
  footerLicense: string
  footerSource: string
  footerContact: string
  copy: string
  copied: string
}

const en: ThemeStrings = {
  footerLicense: 'License',
  footerSource: 'Source code on GitHub',
  footerContact: 'Contact',
  copy: 'Copy',
  copied: 'Copied',
}

const zh: ThemeStrings = {
  footerLicense: '许可证',
  footerSource: 'GitHub 源代码',
  footerContact: '联系',
  copy: '复制',
  copied: '已复制',
}

const zhTW: ThemeStrings = {
  footerLicense: '授權條款',
  footerSource: 'GitHub 原始碼',
  footerContact: '聯絡',
  copy: '複製',
  copied: '已複製',
}

const ja: ThemeStrings = {
  footerLicense: 'ライセンス',
  footerSource: 'GitHub のソースコード',
  footerContact: '連絡先',
  copy: 'コピー',
  copied: 'コピーしました',
}

// lang is the page language from useData(), e.g. "en-US", "zh-CN", "zh-TW" or "ja-JP".
export function themeStrings(lang: string): ThemeStrings {
  const l = lang.toLowerCase()
  if (l.startsWith('zh-tw') || l.startsWith('zh-hk') || l.startsWith('zh-hant')) return zhTW
  if (l.startsWith('zh')) return zh
  if (l.startsWith('ja')) return ja
  return en
}
```

- [ ] **Step 4: 文档结构检查认识四种语言**

在 `site/scripts/check-docs.mjs` 中，把双语配对部分（从 `const all = listMarkdown(siteDir)` 到两条 `for (const p of …)` 配对循环结束）整个替换为：

```js
const all = listMarkdown(siteDir)
const LOCALE_DIRS = ['zh/', 'zh-TW/', 'ja/']
const inLocale = (dir) => new Set(all.filter((p) => p.startsWith(dir)).map((p) => p.slice(dir.length)))
const en = new Set(all.filter((p) => !LOCALE_DIRS.some((d) => p.startsWith(d))))
const zh = inLocale('zh/')
const zhTW = inLocale('zh-TW/')
const ja = inLocale('ja/')
for (const p of en) if (!zh.has(p)) problems.push(`${p}: no Chinese counterpart at zh/${p}`)
for (const p of zh) if (!en.has(p)) problems.push(`zh/${p}: no English counterpart at ${p}`)
// zh-TW is generated from zh (scripts/gen-zh-tw.mjs pages) and mirrors it exactly.
for (const p of zh) if (!zhTW.has(p)) problems.push(`zh-TW/${p}: missing; run pnpm run zh-tw:pages`)
for (const p of zhTW) if (!zh.has(p)) problems.push(`zh-TW/${p}: stale; run pnpm run zh-tw:pages`)
// Japanese pages are optional one by one, but each translates an English page.
for (const p of ja) if (!en.has(p)) problems.push(`ja/${p}: no English counterpart at ${p}`)
```

并在该脚本的测试（`site/scripts/*.test.mjs` 中针对 `check-docs` 的那个文件；若没有，跳过）里加一个用例：建一个临时站点目录，含 `a.md`、`zh/a.md`、`zh-TW/a.md`、`ja/b.md`，期望报告 `ja/b.md: no English counterpart at b.md` 且不报告 `zh-TW/a.md`。

- [ ] **Step 5: 构建与检查**

Run: `pnpm --dir site test && pnpm --dir site run check && pnpm --dir site run build`
Expected: 测试通过；`check-docs: OK (…)`；构建成功，`site/.vitepress/dist/zh-TW/guide/quick-start.html` 存在且含「快速開始」，语言菜单含四项。

- [ ] **Step 6: 提交**

```bash
git add site/.vitepress site/scripts/check-docs.mjs site/scripts/*.test.mjs
git commit -m "feat(site): add Traditional Chinese and Japanese locales"
```

---

### Task 26: 官网日语核心页面

**Files:**
- Create: `site/ja/index.md`、`site/ja/guide/quick-start.md`、`site/ja/guide/install-docker.md`、`site/ja/guide/install-script.md`、`site/ja/guide/faq.md`、`site/ja/contact.md`
- Modify: `README.md`、`README.zh-CN.md`（语言说明一句）

**Interfaces:**
- Consumes: 同名英文页面（执行时的内容）；本部分开头的术语表；Task 25 的 `ja` 语言配置（有日语页面的条目自动链接到 `/ja/…`）。
- Produces: 六个日语页面（机器起草）；其余页面由侧栏链接到英文版。

同 Task 23：页面内容取决于执行时的英文页面，这里给出规则、固定的提示框与验收命令（见规格澄清 7）。

- [ ] **Step 1: 起草页面**

对上面六个文件，以同路径的英文页面为源写出日语版，规则：

1. 保留 frontmatter 的键与结构（首页的 `layout: home`、`hero`、`features` 等），只翻译其中的文字值；
2. 代码块、命令、配置键、URL、环境变量原样保留；
3. 站内链接：指向有日语版的页面时写 `/ja/…`，其余保持英文链接；
4. 术语按本部分开头的术语表；
5. 除 `site/ja/index.md` 外，每页正文第一行（标题之后）放入下面的提示框：

```markdown
::: info 機械翻訳
このページは英語版をもとに機械翻訳した下書きで、まだネイティブスピーカーの校正を受けていません。誤りを見つけたら GitHub で修正を提案してください。
:::
```

- [ ] **Step 2: README**

在 `README.md` 说明文档地址的那一段末尾加一句：`The website and the web panel are also available in Traditional Chinese (converted automatically from Simplified Chinese) and Japanese (machine-drafted); both still need review by native speakers.`；在 `README.zh-CN.md` 对应位置加：`官网与网页面板另提供繁体中文（由简体中文自动转换）与日语（机器翻译草稿），二者都尚待母语者审校。`

- [ ] **Step 3: 检查**

Run: `pnpm --dir site run check && pnpm --dir site run build`
Expected: `check-docs: OK (…)`；构建成功；`site/.vitepress/dist/ja/guide/quick-start.html` 存在。

Run: `grep -L "機械翻訳" site/ja/guide/*.md site/ja/contact.md`
Expected: 无输出（每页都有提示框）。

手动检查：`pnpm --dir site run dev`，切换到「日本語」，侧栏中有日语页的条目进入 `/ja/…`，其余进入英文页；页脚、复制按钮为日语。

- [ ] **Step 4: 提交**

```bash
git add site/ja README.md README.zh-CN.md
git commit -m "docs(site): add machine-drafted Japanese core pages"
```

---

## 规格澄清

以下各条是规格未写明或与已有计划存在张力的地方，本计划采用的解读如下；执行前若有异议，先改规格。

1. **「流量最大的前 64 个」**：按本轮（最近 60 秒）收发速率之和降序，相同时按记账周期累计量之和，再按 MAC。首次出现、或计数回退的客户端本轮速率按 0 参与排序。
2. **`client.rx_total` / `client.tx_total` 的含义**：nlbwmon 当前记账周期内的累计字节（默认周期从每月 1 日开始），不是第 1 期 `net.*_total` 那种「自采集端启动以来」的累计。网页「本月累计」直接显示它；路由器改了 `database_interval` 时，页面说明文字已注明以 nlbwmon 周期为准。`rx` 为客户端下载、`tx` 为上传（与 LuCI nlbw 页面一致）。
3. **计数回退**：nlbwmon 在周期切换时清零，守护进程重启时从上次提交（默认 24 小时一次）的数据库恢复，两种情况计数都会变小。本计划在任一计数变小时跳过该客户端本轮的速率，不把新值当增量（与流量账本「以新值本身作为增量」不同，因为恢复旧数据库时新值可能很大，会造成虚假尖峰）。
4. **快照结构**：规格写 `clients` 快照为 `[{mac, ip, hostname}]`，而第 2 期 `validate.Snapshot` 要求快照是 JSON 对象，因此包成 `{"clients":[{mac, ip, hostname}], "total": N}`，只含被上报的前 64 个客户端，顺序与上报相同。`nlbw -g mac` 不含 IP，IP 与主机名都取自 `/tmp/dhcp.leases`（只认 IPv4 租约）。
5. **「只对 operator 及以上可见」的落点**：采用「默认拒绝」——`hub/store` 的全部通用读取方法排除客户端数据，只有 `hub/clients`（路由最低 operator）调用客户端专用方法，并有守护测试。结果是：设备详情、序列列表、曲线、多设备曲线、清单、总览、SSE `metrics` 事件对**所有**角色都不含客户端数据（operator 也只在「客户端」标签页看到）；`GET /api/v1/devices/{id}/snapshots/clients` 对所有角色返回 400；告警规则与看板组件不能引用 `client.*`（告警会发往渠道且 viewer 可见，看板可由 viewer 创建）。SSE 的 `snapshot` 通知（`{kind:"clients", updated_at}`，不含数据）照常发出，标签页每 60 秒轮询，不依赖它。
6. **「隐藏 MAC 后三段」**：实现为服务端设置 `clients.mask_mac`（管理员在「客户端」标签页切换，默认关闭），作用于接口与面板的显示；服务端保存的标签仍是完整 MAC（采集端不改写），关闭后可以恢复。开启期间历史查询使用不可猜测的键（HMAC），用原始 MAC 查询返回 404。主机名与 IP 不隐藏（规格只要求 MAC）。
7. **「单独配置的保留期」**：服务端配置项 `OVP_RETENTION_CLIENTS` / `retention.clients`（默认 `720h`，最小 `1h`），与其他保留期一样只能在配置文件或环境变量中修改，`GET /api/v1/system/clients` 只读显示。到期时既删除样本，也删除长期未更新的客户端序列（连同 MAC 标签）。
8. **机器翻译内容无法逐键写进计划**：网页与 App 的 `ja.json`、官网日语页面的内容取决于执行时 `en.json` 与英文页面的全部内容（由第 1–5 期各计划累积，本计划编写时尚不存在）。Task 23、24、26 给出规则、术语表、固定提示框与验收命令，而不是逐键译文；这是对「每一步给出完整内容」的有意偏离。`zh-TW` 则完全由 OpenCC 确定性生成，没有这个问题。
9. **已知限制：服务端生成的文案对 `zh-TW`、`ja` 回退英文（协调方已决定）**：规格第 8 节只列网页、App、官网。服务端生成的报告（`p5-02` 的 `hub/report` 语言表）与推送文案（`p4-01`）只有 `en`、`zh-CN`；账户语言设为 `zh-TW` 或 `ja` 的用户收到的报告与推送是**英文**。这是有意保留的已知限制，不是遗漏：本计划不给它们加列（需要另外的母语审校），文档与发布说明应如实写明；`p2-06` 的公开状态页文案表同理不在本计划内。
10. **「客户端」标签页的可见范围**：标签页只在「设备能力含 `snapshot.clients`」且「当前用户至少是 operator」时出现，其他设备和 viewer 根本看不到这个标签页。实现用 `p2-06` Task 6 定义的标签页登记表可选判定 `visible(latest, device)`；由于 Task 5、7 让设备最新值与 SSE `metrics` 事件都不含 `client.*`，只看 `latest` 无法判断，所以判定用第二个参数 `device`（签名由 `p2-06` 为此预先定好，`DeviceDeepSection.vue` 已传 `props.device`；本计划只往登记表末尾追加一项，不改类型与组件）。采集端只在开关打开、`nlbw` 存在且可用时声明 `snapshot.clients`（Task 3），所以「设备上报了客户端数据」以这个能力为准。因此面板里不再有「如何开启」的提示：开启方法只写在文档（Task 12）里。服务端的 operator 校验（Task 8）不变，标签页内部也再检查一次。
11. **可选包的内容与 LuCI 开关的位置**：规格说 `omniviewplus-agent-clients`「只含配置开关与对 nlbwmon 的依赖」。本计划的包只含：在选项不存在时加 `omniviewplus.main.clients='0'` 的 uci-defaults 脚本（从不打开），以及卸载前删除该选项并重载服务的 `prerm`。开关与隐私说明放在 `p3-02` 已有的设置页 `settings.js`（「服务 → OmniViewPlus」）里，只在该 UCI 选项存在时显示——不新增菜单项、页面、ACL 条目或 rpcd 方法（`p3-02` 的 ACL 已允许读写整个 `omniviewplus` 配置，其结构测试要求菜单只有一项、ubus 方法只有 `status`、`version`）。`omniviewplus.init` 总是传 `OVP_CLIENTS`（选项不存在或为假时传 `false`）。包的版本号随发布改写（与 LuCI 包相同的 `set-luci-version.sh`），单包发布物与 `luci-*` 一样每个系列只发一份。**未核实**：opkg 与 apk 在**升级**同名包时是否执行旧包的 `prerm`。预期不执行（opkg 的升级路径不调用旧包的 `prerm`，apk 的删除脚本只在删除时运行），但本计划编写时没有查证 opkg-lede 与 OpenWrt apk 打包规则的源码；若真机验证（Task 12）发现升级后开关被删除再以 `0` 重建，改为在 `prerm` 中判断卸载与升级。
12. **MCP**：按 `p5-01` Task 9、12 的实际代码核对过：MCP 工具读指标只经 `LatestValue`、`LatestLabels`、`LatestByDevice`、`QueryRange`（Task 5 让它们排除 `client.*`），没有直接查 `series`/样本表的 SQL；`MCPAlerts`、`MCPProbes` 只读 `alerts`/`probes`（Task 7 禁止对 `client.*` 建规则）；唯一绕过通用读取方法的是 `MCPInventory` 对 `device_inventory` 的直接查询，`p5-01` 已为它加了 kind 白名单（只允许 `hardware`、`netinfo`）与测试，读不到 `clients` 快照。Task 0 E27 核对这一点。
13. **FreeBSD 路径**：二进制沿用全局约定 `/opt/ovp-agent`（服务账号拥有，自升级需要），配置与状态遵循 hier(7)：`/usr/local/etc/ovp-agent/config.yaml`、`/var/db/ovp-agent`。CI 选用 FreeBSD 14.3；pfSense/OPNsense 文档标注「未验证」。
14. **采集端「不支持」声明**：所有没有 `nlbw` 的 Linux 机器都会在 `unsupported_metrics` 中列出四个 `client.*` 指标（与 GPU、SMART 等的做法一致）；`diagnose` 的输出因此多一行内容，属预期。
15. **nlbwmon 版本**：JSON 形状核对的是 nlbwmon `master` 的 `client.c`；OpenWrt 24.10 软件源中的 nlbwmon 是 2024-02-21 的快照，未逐版本比对。解析按列名而非位置，降低了格式差异的风险；Task 12 的真机验证会实际覆盖 24.10 与 25.12。
16. **网页直接使用第 1 期模块**：`p2-06` 已去掉 `@/p2/seam` 适配层。本计划的网页代码直接使用 `p1-06` 的模块（`apiFetch`、`withQuery`、`rangeWindow`、`useAuthStore`、`notifyError`、`GlassCard`、`RangeSelect`、`MetricChart`、`mountOptions` 等），不使用 `p2-06` 的 `BaseChart`、`HintBox`、`chartOptions`、`p2-*` 样式类；只引用确属第 2 期的 `@/models/capabilities`、`components/deep/tabs.ts`（只追加一项），由 Task 0 E23、E24 核对。
17. **网页语言模块**：不新建 `locales.ts`，而是扩展 `p1-06` 的 `web/src/i18n/index.ts`（`LOCALES`、`LOCALE_LABEL_KEYS`、`pickLocale`、`createAppI18n`），语言选择沿用 `p1-06` 的三处（登录/初始化页的分段控件、初始化请求的 `locale`、账户页下拉），语言名用新键 `lang.zhTW`、`lang.ja`（各语言包都写该语言本身的名字）。浏览器语言 `zh-Hans-HK` 判为简体（先看书写系统再看地区），与 App（Task 24）的规则一致。

## 自查记录

- **规格覆盖**：第 6 节——可选包与 nlbwmon 依赖（Task 10）、`nlbw -c json -g mac` 每 60 秒与差分速率（Task 2、3）、四个指标与前 64（Task 1、3）、`clients` 快照与 `/tmp/dhcp.leases`（Task 2、3、5）、默认关闭与 LuCI 说明（Task 4、10）、operator 及以上可见（Task 5、7、8，含 viewer 测试）、公开状态页 / MCP / Prometheus 不含客户端数据（Task 4、9，服务端与采集端本机导出都有测试）、隐藏 MAC 后三段（Task 8、11）、单独保留期默认 30 天（Task 6）、「客户端」标签页的排行、单客户端曲线、本月累计（Task 11）、不做协议识别（文档说明）。第 7 节——`freebsd/amd64`（Task 13、15）、采集器与不支持声明（F 部分说明、Task 13）、rc.d 与 `ovp-agent install`（Task 14）、`install.sh`（Task 16）、CI 交叉编译与虚拟机单元测试和 `diagnose`（Task 15、17）、pfSense/OPNsense 文档「未验证」（Task 18）。第 8 节——三处界面新增 `zh-TW`、`ja`（Task 20–26）、普通 JSON 语言包与 `CONTRIBUTING.md` 翻译指南（Task 19）、CI 键集合检查（必需语言失败、可选语言警告并回退英文，Task 19、22、24）、采集端与服务端日志保持英文（Global Constraints）。验收标准 5（内存 ≤ 约 3MB、状态页与 Prometheus 无客户端数据）：Task 3 的内存测试、Task 9 的测试、Task 12 的真机记录；验收标准 6：Task 17。
- **占位符扫描**：全文没有 TBD/TODO/「类似 Task N」。OpenWrt、网页、App、MCP 的接缝已按 `p3-01`、`p3-02`、`p1-06`、`p4-02`、`p5-01` 的实际内容改写（Task 10、11、22 与规格澄清 9–12、16、17）；第 2 期网页的登记表与签名由 Task 0 E23、E24 核对；机器翻译内容的例外见规格澄清 8。
- **类型一致性**：核对了跨任务使用的名字——`metrics.ClientRxBPS/ClientTxBPS/ClientRxTotal/ClientTxTotal/ClientNames/IsClient/MaxClientsPerDevice`、`capability.KindClients/SnapshotClients`、`collector.ClientsOptions/SetClientsOptions/CurrentClientsOptions/DefaultLeasesFile`、`config.Config.Clients/ClientsLeases`、`store.ClientLatest/ClientRange/ClientSnapshot/DeleteClientDataBefore`、`config.Retention.Clients`、`maintenance.Options.RetentionClients`、`clients.New/Options/RegisterRoutes`、接口字段 `key/mac/ip/hostname/rx_bps/tx_bps/rx_total/tx_total/last_seen/active/mask_mac/retention_hours`、网页 `CAP.snapshotClients`、`clientsTabVisible/fetchClients/fetchClientHistory/saveClientSettings/clientName/historySeries`、`DeepTabEntry.visible(latest, device)`、`mgrRCD/rcdName/rcdScriptPath/usesOwnedDir/rcdScript`、`@/i18n` 的 `LOCALES/LOCALE_LABEL_KEYS/isLocale/pickLocale`（`lang.zhTW`、`lang.ja`）、App 的 `LANGUAGES/LANGUAGE_NAMES/detectLanguage`、`toTW/convertTree/applyOverrides/convertPage`——各处一致。
- **自查中修正的问题**：`hub/store` 测试里多余的整数转字符串辅助函数改为 `strconv.FormatInt`；快照路由是否已登记的探测改为「未知 kind 得 400 还是 404」；带有意违反参数描述的请求改用 `DoRaw`；嵌套代码块的文档页改用四个反引号围栏；OpenCC 测试改用不受词汇转换影响的词。修订时（前置计划写完之后）：procd 环境变量改为 `p3-01` 实际的 `config_get_bool` + `add_env` 写法并补了离线测试用例；LuCI 开关从「单独页面 + 菜单 + 标记文件」改为 `p3-02` 设置页里的条件选项（单独菜单会破坏 `p3-02` 的结构测试，`var` 与未声明的 `ui` 会被其 ESLint 配置拒绝，`Cancel` 必须进 `.pot` 才能通过其翻译测试）；安装检查脚本移到 `packaging/openwrt/tests/` 并接入 `rootfs-test.sh`；`openwrt.yml` 的改动对准 `PACKAGES`、包目录复制、产物检查与 shellcheck 四个步骤；网页去掉不存在的 `pnpm --dir web run lint`，改了 `openapi.yaml` 的任务补上 `gen:api`。

---

Plan complete and saved to `docs/superpowers/plans/2026-12-10-p5-03-clients-freebsd-i18n.md`. Two execution options:

1. **Subagent-Driven (recommended)** - I dispatch a fresh subagent per task, review between tasks, fast iteration
2. **Inline Execution** - Execute tasks in this session using executing-plans, batch execution with checkpoints

Which approach?
