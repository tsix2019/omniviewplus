# 第 5 期：路由器按设备流量（E 部分）的验证

对应第 5 期规格第 6 节与验收标准 5，以及 p5-03 预检 A5、A6、A14、A16、A18、B2、B3、B7、B9、C1、C2、D1、D2、D4 和决定 P5-i、P5-o、P5-p。

- 日期：2026-12-17
- 验证人：实施代理（p5-03 Task 12，文档任务），汇总 Task 1–11 实施者的记录并重跑了自动化测试
- 代码：`phase-5` @ `44440e9`。相关提交：`0c455bb`（指标与快照种类）、`b0b5aec`、`be8e3c1`（解析器）、`be7cb28`、`ed6fb14`（采集器，mips/mipsle 上限 12 MiB）、`5206b38`、`23a6454`、`e54ecc0`（采集端配置、本机 `/metrics` 排除、diagnose 脱敏）、`77a5e3b`、`fd07735`（迁移 8 与通用读取默认拒绝）、`7459eb7`（单独保留期）、`43e5492`（SSE、规则、看板排除）、`08aac68`、`9644dd7`（客户端接口、MAC 隐藏、只读令牌拒绝）、`88c9521`（只有 `hub/clients` 读取客户端数据的守护测试）、`7511ba1`（网页「客户端」标签页）、`844782e`（OpenWrt 可选包与 LuCI 开关）、`44440e9`（`install.sh --uninstall` 先卸载可选包）
- 环境：Windows 11、Go 1.26.12 windows/amd64（服务端用 `-tags nowebui`）、Docker（`golang:1.26`，Linux 与 `-race`；OpenWrt SDK 与根文件系统镜像）、Node 24。**没有路由器**，也没有在浏览器中打开过 LuCI 页面或网页标签页。

> 「结果」列写「通过」「未验证」或「未执行」加原因。不要把令牌、MAC 地址、主机名或真实 IP 地址写进本文件；需要举例时用 `aa:bb:cc:**:**:**` 这样的隐藏形式。

## 一、自动化测试（本机）

| # | 内容 | 依据 | 结果 |
|---|---|---|---|
| 1 | `nlbw -c json -g mac` 输出与 dnsmasq 租约文件的解析：按列名找列、坏行跳过、文档级格式错误报错、MAC 规范化与去重、每次最多 4096 个 MAC、行长与文件大小上限；错误信息不含 MAC 和主机名 | `agent/collector` 的解析器测试；`FuzzParseNlbw`、`FuzzParseDHCPLeases` | 通过（2026-12-17 各模糊测试 10 秒，无崩溃；Task 2 时各 30 秒，约 180 万次执行） |
| 2 | 速率计算：首次只有累计值；计数回退（新周期、nlbwmon 崩溃后恢复）、溢出、读取失败、客户端消失后再出现；前 64 名按流量选出；基线最多 4096 个 | `TestClients*`（Task 3 的 19 个测试与 Task 4 的 `TestClientsUpdateKeepsAtMostMaxTrackedClients`） | 通过 |
| 3 | 默认关闭：关闭时 `nlbw` 执行 0 次、不声明快照能力；只经 `execx` 执行固定命令（子进程环境去掉 `OVP_*`） | `TestClientsOffByDefault`、`TestClientsRunsOnlyTheFixedCommand` | 通过 |
| 4 | 采集器保留的内存（堆，GC 之后） | `TestClientsMemoryAtTheCap` 等；2,000 个客户端约 211 KB，4096 上限约 406 KB（Windows），Docker `-race` 下相近 | 通过（只是堆，不是路由器上的 RSS，见 U3） |
| 5 | 配置：`OVP_CLIENTS` / `--clients` / `clients`、`OVP_CLIENTS_LEASES` / `--clients-leases` / `clients_leases`；默认值不写入配置文件（B3，旧版采集端仍能读取） | `agent/config`：`TestClientsOptions`、`TestSaveOmitsDefaultClientsSettings` | 通过 |
| 6 | 采集端本机 `/metrics`（`OVP_METRICS_LISTEN`）不含 `client.*` | `agent/metricsexport`：`TestWriteOmitsClientMetrics` | 通过 |
| 7 | `ovp-agent diagnose` 只显示数量，不显示 MAC、IP、主机名；脱敏与采集器的构建标签一致 | `agent/cmd/ovp-agent` 的 clients 测试（子进程测试只在 Linux 上运行，Docker 中通过）、`TestClientsRedactionFollowsTheCollector` | 通过 |
| 8 | 服务端所有通用读取路径拒绝客户端数据：设备详情、序列列表、`GET /api/v1/devices/{id}/metrics`、分页的 `GET /api/v1/metrics`（A1/C2）、`CountSeries`、Prometheus 导出、基线与异常检测、报告、需要关注、MCP、清单、快照接口（`clients` 返回 400）、SSE 快照通知（A18） | `hub/store`、`hub/api`、`hub/deep`、`hub/promexport`、`hub/report`、`hub/attention`、`hub/baseline`、`hub/mcpserver` 的 clients 测试 | 通过 |
| 9 | SSE `metrics` 事件不含客户端样本（viewer 端到端）；告警规则与异常规则拒绝 `client.*`（400）；看板组件拒绝 `client.*` | `hub/clients`：`privacy_test.go`；`hub/stream`、`hub/dashboard` 的 clients 测试 | 通过 |
| 10 | 公开状态页（JSON、徽章、页面外壳、自定义域名）不含客户端数据 | `hub/statuspage`：`TestPublicResponsesDoNotLeakClientData` | 通过 |
| 11 | 客户端接口：operator 及以上；viewer 403；只读令牌 403 `read_only_token`（P5-p）；非法或未知 id 404（B4）；列表最近 24 小时、最多 256 项、活跃优先；历史最长 400 天；MAC 隐藏（`aa:bb:cc:**:**:**`，`m-` 标识只在隐藏时有效，其他情况 404）；隐藏密钥由主密钥派生、数据库中不保存（B9、C8）；审计 `clients.view`、`clients.history`（每用户、设备、凭据、地址 15 分钟去重）、`clients.settings`，审计记录不含 MAC | `hub/clients`：`clients_test.go`、`mask_test.go`；`hub/cmd/ovp-hub`：`serve_clients_test.go` | 通过 |
| 12 | 只有 `hub/clients` 调用 `ClientLatest`、`ClientRange`、`ClientSnapshot`，`hub/store` 之外没有直接读样本表的 SQL | `hub/clients`：`guard_test.go`（AST）与其自检 | 通过 |
| 13 | 保留期：`retention.clients` 默认 720h、至少 1h；删除三层样本、序列、缓存与过期的客户端快照，不动普通序列；每台设备的客户端序列单独上限 1024（C1），塞满后普通序列仍能写入 | `hub/config`、`hub/maintenance`：`clients_retention_test.go`；`hub/store`：`clients_cap_test.go` | 通过 |
| 14 | 网页「客户端」标签页：只对 operator 显示且要有 `snapshot.clients` 能力；未开启时的说明；每分钟轮询、页面隐藏时暂停、403 停止；主机名按文本显示；管理员的隐藏卡片；隐藏切换时关闭曲线；历史 404 提示 | `web`：`ClientsTab.test.ts` 等 | 通过 |
| 15 | LuCI 开关：只在装了可选包时出现；勾选时弹出隐私说明；「取消」恢复未勾选且下次勾选仍会提示；文字不作为 HTML 解析 | `packaging/openwrt/luci-app-omniviewplus/tests/*.test.mjs`（替身环境，不是浏览器） | 通过 |
| 16 | init 脚本：`config_get_bool` 把任何值映射为 `OVP_CLIENTS=true` 或 `false`，注入的值不会执行；令牌仍不进入 procd 环境（A5） | `packaging/openwrt/omniviewplus-agent/test/init_test.sh`（busybox sh 与 dash，Docker） | 通过（Task 10） |
| 17 | 2026-12-17 重跑 | 见下 | 见下 |

第 17 项的命令与结果（2026-12-17，`44440e9`）：

- `go test -count=1 ./proto/metrics/ ./agent/collector/ ./agent/config/ ./agent/metricsexport/ ./agent/cmd/...`：五个包全部 `ok`。
- `go test -count=1 -tags nowebui ./hub/clients/ ./hub/store/ ./hub/maintenance/ ./hub/stream/ ./hub/dashboard/ ./hub/alert/ ./hub/deep/ ./hub/promexport/ ./hub/statuspage/ ./hub/mcpserver/ ./hub/config/ ./hub/report/ ./hub/ingest/ ./hub/cmd/...`：全部 `ok`，只有 `hub/deep` 的 `TestJournalCookieNeedsEventSource`（系统日志功能，与本功能无关）第一次失败一次（`http: read on closed response body`），随后整包重跑和该测试单独重跑 20 次都通过，属于偶发问题。
- Docker `golang:1.26`，`go test -race -count=1`：`proto/metrics`、`agent/collector`、`agent/config`、`agent/metricsexport`、`agent/cmd/ovp-agent`，以及 `-tags nowebui` 的 `hub/clients`、`hub/store`、`hub/maintenance`、`hub/stream`、`hub/dashboard`、`hub/promexport`、`hub/statuspage`：全部 `ok`。
- `pnpm --dir web exec vitest run src/components/deep src/models`：48 个文件、381 个测试通过。
- `node --test packaging/openwrt/luci-app-omniviewplus/tests/*.test.mjs`：47 个通过，0 个失败。

## 二、容器与交叉构建（Task 3、Task 10 的记录）

| # | 内容 | 结果 |
|---|---|---|
| C1 | 采集端体积（`go run ./internal/agentsize`，仓库外的临时目录）：mips、mipsle 加入采集器后为 11,534,529 字节，超出原 11 MiB 上限 193 字节，按决定 2 只为这两个目标放宽到 12 MiB（P5-o）；其他目标在上限内。windows/amd64 在 Task 4 之后余量为 0 字节 | 通过（未在 mips 路由器或 QEMU 中运行过这两个二进制，见 U9） |
| C2 | `go vet ./agent/... ./proto/...`：11 个发布目标加 freebsd/amd64，各自无标签、`ovp_lite`、`ovp_no_router` 三种 | 通过 |
| C3 | 用固定摘要的 OpenWrt 24.10 与 25.12 SDK 镜像（x86_64）构建：`omniviewplus-agent-clients_0.7.0-r1_all.ipk`（`Depends: libc, omniviewplus-agent, nlbwmon`）和 `omniviewplus-agent-clients-0.7.0-r1.apk`（noarch）。SDK 没有 `packages` 软件源，会警告 nlbwmon 依赖不存在，但依赖仍写入包的元数据 | 通过（只有 x86_64；24.10 第一次构建因 Windows 绑定挂载的目录消失而失败，重试通过） |
| C4 | `assemble-feed.sh` 产出 8 个单包，可选包命名为 `openwrt-24.10_omniviewplus-agent-clients_…` 和 `openwrt-25.12_omniviewplus-agent-clients-…`；`verify-feed.sh` 两个索引验证通过；`check-openwrt-assets.sh` 一致；发布文件数等于 `builds + 3*series + 1` | 通过（一次性测试密钥，不是发布密钥） |
| C5 | `rootfs-test.sh 24.10 0.7.0` 与 `rootfs-test.sh 25.12 0.7.0`（OpenWrt 根文件系统容器，procd 启动）：安装可选包时带上 nlbwmon、开关为 `0`、uci-defaults 脚本执行后删除、`/etc/config/omniviewplus` 仍为 0600、procd 环境 `OVP_CLIENTS=false`；`uci set …=1` 并 reload 后为 `OVP_CLIENTS=true` 且 ovp-agent 仍在运行；卸载后开关删除、nlbwmon 恢复到安装前的状态；原有卸载与 purge 的快照比较不变 | 通过，但有一处替代：本机没有 jq，自动模式下不允许安装 gojq，脚本用到的 jq 表达式由临时的 Python 替身（仓库外）执行。用真正的 jq 重跑一次后才算完全通过 |
| C6 | 升级与卸载（仓库外的临时脚本，用最终的 Makefile 在两个 SDK 中构建 0.7.0 与 0.7.1）：安装后为 `0`；设为 `1` 后升级到 0.7.1 仍为 `1`（opkg 升级时会执行旧包的 prerm，带 `PKG_UPGRADE=1`，prerm 因此提前退出；apk 不执行 pre-deinstall）；卸载后开关删除，配置文件仍为 0600 | 通过（容器中的本地软件包，不是正式发布的软件源，见 U7） |
| C7 | 容器中的 nlbwmon | 未验证：nlbwmon 能启动，日志里只有 netlink 缓冲区的警告；容器里没有真实的局域网客户端和转发流量，没有检查它的计数 |

## 三、未验证（需要路由器或浏览器）

### 环境

做以下各项时先填写：

| 项 | 值 |
|---|---|
| 路由器型号 / 架构 | |
| OpenWrt 版本 | |
| 采集端版本（完整版或精简版） | |
| nlbwmon 版本 | |
| 客户端数量 | |

### 项目

| # | 内容 | 做法 | 结果 |
|---|---|---|---|
| U1 | nlbwmon 的真实输出（D1）：`nlbw -c json -g mac` 的列名、数字类型、全零 MAC 行；24.10 与 25.12 软件源中的 nlbwmon 版本；不加 `-o` 时是否按 `rx_bytes` 从大到小排序（决定超过 4096 个 MAC 时丢掉哪些） | 在路由器上执行 `nlbw -c json -g mac`，与解析器测试中的样例对照（不要把输出贴进本文件） | **未验证**（没有路由器） |
| U2 | 计数行为（D2）：每月 1 日换周期时计数清零；`/etc/init.d/nlbwmon restart` 后从上次提交的数据库恢复（`commit_interval`）；速率随 `refresh_interval`（默认 30 秒）的波动幅度 | 跨月观察一次，重启 nlbwmon 一次，对照客户端历史曲线：不应出现负值或巨大尖峰；记录一分钟速率相对真实平均值的波动 | **未验证** |
| U3 | **内存（验收标准 5：增加不超过约 3MB）** | 见下面的步骤与表格 | **未验证** |
| U4 | 主机名与 IP：`/tmp/dhcp.leases` 中的主机名出现在列表里；静态地址、只有 IPv6 的客户端显示成什么 | 打开「客户端」标签页对照 LuCI 的 DHCP 租约页 | **未验证** |
| U5 | LuCI 开关在浏览器中的表现 | 见下面隐私表的「LuCI 说明」一行；同时检查中文界面（`luci-i18n-omniviewplus-zh-cn`）的文字 | **未验证**（只在替身环境中测试过逻辑；依赖的 LuCI 内部行为是从 24.10.8 和 25.12.6 镜像中的 form.js、ui.js 读出来的） |
| U6 | 网页「客户端」标签页在浏览器中的显示：排行、单客户端曲线、本月累计、管理员的隐藏卡片、隐藏切换后曲线关闭、页面隐藏时暂停轮询、窄屏布局 | 用 operator 和管理员账号分别打开开启了此功能的路由器的设备页 | **未验证**（只有 Vitest 组件测试） |
| U7 | 从正式发布的软件源安装与升级：`opkg install` / `apk add` 时 nlbwmon 能从 OpenWrt 官方 `packages` 软件源解析；从一个发布版本升级到下一个时开关保持原值；`install.sh --uninstall` 先卸载可选包（`44440e9`） | 在装了 0.7.0 软件源的路由器上安装可选包并开启，等下一个版本发布后 `opkg upgrade` / `apk upgrade`，检查 `uci get omniviewplus.main.clients`；最后运行 `install.sh --uninstall` | **未验证**（软件源只有一个版本；卸载顺序只有带替身的 Go 测试） |
| U8 | 隐私端到端 | 见下面的隐私表 | **未验证** |
| U9 | mips / mipsle 采集端（12 MiB）在真实路由器上运行，闪存与 `/tmp` 空间是否够用 | 在 ramips 或 ath79 路由器上安装完整版采集端，运行 `ovp-agent diagnose` | **未验证**（也没有用 QEMU 运行过） |
| U10 | 路由器上的 `ovp-agent diagnose`：开启时只显示「N clients reported (total M), not shown (LAN device identifiers)」和 `client.*  N samples, not shown …`；关闭时 `clients` 为 `ok` 而 `snapshot clients:` 为 `not supported` | 开启和关闭各运行一次 | **未验证** |

### U3：内存步骤

1. 关闭功能（`omniviewplus.main.clients=0`），重启服务，运行 30 分钟后记录：`grep VmRSS /proc/$(pidof ovp-agent)/status`
2. 开启功能，重启服务，运行 60 分钟后再记录一次。
3. 差值 ≤ 3072 kB 为通过。客户端很多时（几百个以上）再记一次，并写下客户端数量。

| 状态 | VmRSS（kB） |
|---|---|
| 关闭 | |
| 开启 | |
| 差值 | |

### U8：隐私

| 检查 | 方法 | 结果 |
|---|---|---|
| 默认关闭 | 安装 `omniviewplus-agent-clients` 后 `uci get omniviewplus.main.clients` 为 `0`，面板中该路由器没有「客户端」标签页 | **未验证**（容器中开关为 `0` 已确认，见 C5；面板未检查） |
| LuCI 说明 | 「服务 → OmniViewPlus」只在装了可选包后出现「上报按设备流量」；勾选时出现隐私说明，点「取消」后开关恢复未勾选，再次勾选仍会出现说明；卸载该包后开关消失 | **未验证** |
| viewer 不可见 | 开启后，用 viewer 账号打开该路由器的设备页，没有「客户端」标签页（operator 账号有）；`curl -H "Authorization: Bearer <viewer 令牌>" <hub>/api/v1/devices/<id>/clients` 返回 403 | **未验证**（接口一侧由第一节第 11 项覆盖） |
| 只读令牌（P5-p） | operator 的只读 API 令牌请求 `<hub>/api/v1/devices/<id>/clients` 返回 403 `read_only_token`；写入范围的令牌返回 200 | **未验证**（同上） |
| Prometheus 导出 | `curl -H "Authorization: Bearer <read 令牌>" <hub>/metrics \| grep -c client` 为 0；路由器上开启了 `OVP_METRICS_LISTEN` 时，本机端点中也没有 `client` | **未验证**（由第一节第 6、8 项覆盖） |
| 公开状态页 | 把该路由器加入一个已发布的状态页，`curl <hub>/api/v1/public/status/<slug>` 中没有任何 MAC 与主机名 | **未验证**（由第一节第 10 项覆盖） |
| 隐藏 MAC 后三段 | 管理员勾选后，operator 看到的 MAC 形如 `aa:bb:cc:**:**:**`，主机名和 IP 仍然显示；审计日志中有 `clients.settings` | **未验证** |
| 审计 | 打开标签页后审计日志中有 `clients.view`，打开曲线后有 `clients.history`，15 分钟内重复查看不再增加；记录中没有 MAC | **未验证** |
| 保留期 | 用 `OVP_RETENTION_CLIENTS=1h` 启动测试服务端，客户端离线 1 小时后其序列消失 | **未验证**（由第一节第 13 项的假时钟测试覆盖） |

## 结论

解析、速率计算、默认关闭、采集端与服务端的隐私规则、MAC 隐藏、保留期、网页标签页和 LuCI 开关的逻辑都由自动化测试覆盖并通过（Go 测试含 Docker `-race`、模糊测试、Vitest、LuCI 的 Node 测试）。OpenWrt 可选包在 24.10 和 25.12 的 SDK 中构建，并在根文件系统容器中完成了安装、开关、升级和卸载的检查（jq 由替身代替）。真实路由器上的 nlbwmon 数据与计数、内存增量（验收标准 5）、浏览器中的 LuCI 与网页、正式软件源的安装与升级、mips 二进制的运行（U1–U10）未验证。官网 `guide/router-clients.md` 的验证状态因此写「未验证」；维护者在路由器上完成 U1–U3、U5、U6、U8 后可以改写。
