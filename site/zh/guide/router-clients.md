# OpenWrt 按设备流量

OmniViewPlus 可以显示网络中每台设备的下载量和上传量，数据由 OpenWrt 路由器上的 [nlbwmon](https://github.com/jow-/nlbwmon) 统计。nlbwmon 根据内核的连接跟踪按连接计数，不抓包；OmniViewPlus 也不识别应用层协议。

::: warning 隐私
这是 OmniViewPlus 唯一会采集你网络中设备标识的功能：MAC 地址、IP 地址和主机名（来自 DHCP 租约）。它**默认关闭**。只有在你有权监控该网络中的设备时才开启。
:::

它只适用于 OpenWrt 路由器（以及基于 OpenWrt 的系统，例如 ImmortalWrt 和 iStoreOS），因为它需要 nlbwmon。目前还没有在真实路由器上试过，见[验证状态](#验证状态)。

## 保护措施

- 只有 **operator 和管理员** 能在面板和接口中看到客户端数据。viewer 访问客户端接口得到 `403`。
- **只读**范围的 API 令牌一律被拒绝，返回 `403` `read_only_token`，与其用户的角色无关，这一点与[系统日志](/zh/reference/agent-config#system-logs)相同。只读令牌就是交给 MCP 客户端等集成使用的令牌。确实需要这些数据的脚本请使用带写入范围的令牌。
- 其他任何接口都不含客户端数据：设备详情、曲线和指标查询（`GET /api/v1/metrics`）、快照接口（`GET /api/v1/devices/{id}/snapshots/clients` 返回 `400`）、实时更新（`GET /api/v1/stream`）、看板、告警规则、异常检测、需要关注和定期报告都不含。使用 `client.*` 指标的告警规则和看板组件会被拒绝，返回 `400`。
- 公开状态页、Prometheus 导出（服务端的 `/metrics`，以及采集端自己的 `OVP_METRICS_LISTEN` 端点）、MCP 服务和手机 App 都不含客户端数据。
- 每次查看都记入审计日志：查看列表记为 `clients.view`，查看某个客户端的历史记为 `clients.history`；同一用户、路由器、凭据和地址每 15 分钟最多记一次，标签页的定时刷新不会刷屏。审计记录只写路由器，从不写 MAC 地址。修改隐藏设置记为 `clients.settings`。
- 管理员可以**隐藏每个 MAC 地址的后三段**（见 [MAC 地址隐藏](#mac-masking)）。
- 客户端数据有单独的保留期，默认 **30 天**（见[保留期](#保留期)）。
- 数据库备份（**立即备份**、定时备份和 S3 备份）是数据库的完整副本，因此包含客户端数据。只有管理员能下载备份。
- 路由器上的 `ovp-agent diagnose` 只显示客户端和样本的数量，从不显示 MAC 地址、IP 地址或主机名。

## 开启

1. 从 OmniViewPlus 软件源安装可选包 `omniviewplus-agent-clients`（会自动安装 `nlbwmon`）。路由器上必须已经装好来自该软件源的采集端（见 [OpenWrt](/zh/guide/install-openwrt)）：

   ```sh
   opkg update && opkg install omniviewplus-agent-clients   # OpenWrt 24.10
   apk update && apk add omniviewplus-agent-clients         # OpenWrt 25.12
   ```

   安装它不会开启任何功能，只是添加开关 `omniviewplus.main.clients`，值为 `0`。

2. 在 LuCI 中打开 **服务 → OmniViewPlus**。装好该包后，设置中多出 **上报按设备流量**：勾选它，阅读说明后选择 **开启**（选择 **取消** 会重新取消勾选），然后 **保存并应用**。没有 LuCI 时：

   ```sh
   uci set omniviewplus.main.clients=1 && uci commit omniviewplus && /etc/init.d/omniviewplus reload
   ```

3. 大约两分钟内，面板中该路由器的设备页出现 **客户端** 标签页，显示当前排行。第一次读取只有累计值；一分钟后的第二次读取开始才有速率。该标签页只对 operator 和管理员显示，且只出现在上报了客户端数据的路由器上。

在 OpenWrt 上以独立二进制方式（`--no-feed`）安装的采集端没有软件包开关：请自行安装 `nlbwmon`，设置 `OVP_CLIENTS=true`（`/etc/ovp-agent/config.yaml` 中为 `clients: true`），然后重启采集端。这些配置项见[采集端配置](/zh/reference/agent-config)。

## 显示的内容

路由器设备页的 **客户端** 标签页有三部分：

- **当前流量**：正在传输数据的客户端，按流量从大到小排列，显示下载和上传速率。标签页打开期间每分钟刷新一次。
- 单个客户端的**历史**：点击一个客户端，查看它在所选时间范围内的下载和上传速率。
- **本月累计**：最近 24 小时内出现过的所有客户端，显示 MAC 地址、IP 地址和 nlbwmon 记账周期内的累计值。

客户端的名称依次取主机名、IP 地址、MAC 地址。主机名取自 `/tmp/dhcp.leases` 中的 DHCP 租约（`OVP_CLIENTS_LEASES`）。

| 指标 | 含义 |
|---|---|
| `client.rx_bps` / `client.tx_bps` | 该客户端的下载 / 上传速率（字节每秒，按分钟平均） |
| `client.rx_total` / `client.tx_total` | nlbwmon 当前记账周期内的字节数；除非修改了 `/etc/config/nlbwmon` 的 `database_interval`，周期从每月 1 日开始 |

每个序列的标签是客户端的 MAC 地址。这些指标只能通过下面的客户端接口读取。

### 准确度与上限

- 采集端每分钟执行一次 `nlbw -c json -g mac`，用两次读取的差值计算速率。nlbwmon 自己按另一个节奏更新计数（`/etc/config/nlbwmon` 中的 `refresh_interval`，默认 30 秒），所以每分钟的速率可能在真实平均值上下波动。
- nlbwmon 的计数变小时（新的记账周期开始，或 nlbwmon 重启后恢复上次保存的数据库），该客户端有一次读取没有速率，之后从新的值重新计算。消失后又出现的客户端也从只有累计值开始。
- 每次读取上报该路由器**流量最大的 64 个客户端**。采集端从一次 `nlbw` 输出中最多读取 4096 个 MAC 地址，所以路由器上报的客户端总数最多也是 4096。
- 服务端为每台路由器最多保存 1024 个客户端序列（256 个客户端，每个四个序列）。超出后，新客户端的序列不再保存，直到较早的客户端过期（见[保留期](#保留期)）。路由器的普通指标不受影响。
- 列表包含最近 24 小时内出现过的客户端，最多 256 个，活跃的排在前面。最近一次速率早于 3 分钟的客户端算作不活跃。
- 客户端按 MAC 地址区分。使用私有（随机）Wi-Fi 地址的手机和电脑，在每个网络上用不同的 MAC 地址，还可能不时更换，所以一台设备可能显示为好几个客户端。在设备多的网络上，它们会更快占满 256 个客户端和 1024 个序列的上限。

## MAC 地址隐藏 {#mac-masking}

管理员在 **客户端** 标签页的 **MAC 地址隐藏** 卡片中找到开关 **隐藏 MAC 地址后三段**。脚本使用 `GET /api/v1/system/clients` 和 `PUT /api/v1/system/clients`，请求体为 `{"mask_mac": true}`（仅管理员）；应答中的 `retention_hours` 同时给出保留期。

- 它对所有用户生效，包括面板和接口：MAC 地址显示为 `aa:bb:cc:**:**:**`。前三段代表厂商。
- **隐藏只针对 MAC 地址。** 主机名和 IP 地址仍然可见，而像 `alice-iphone` 这样的主机名往往同样能识别出设备及其主人。
- 服务端仍保存完整的地址，隐藏只改变它返回的内容。
- 开启隐藏时，每个客户端用 `m-` 加 16 个十六进制数字这样的标识代替 MAC 地址。历史接口只在开启隐藏时接受这种标识，只在关闭隐藏时接受原始 MAC 地址，其他标识一律返回 `404`。因此开启或关闭隐藏会改变所有标识，已打开的历史曲线会随之关闭。
- 这些标识用从服务端[主密钥](/zh/reference/hub-config#主密钥)派生的密钥计算，数据库中不保存与之相关的任何内容。没有主密钥，无法把标识还原成 MAC 地址；有了主密钥就可以：MAC 地址可见的前半段使每个客户端只剩约 1670 万（2^24）种可能需要尝试。主密钥更换后，所有标识都会改变。
- 隐藏不保护数据库：数据库和每一份备份中仍有完整的 MAC 地址。

## 保留期

客户端数据有单独的保留期，即服务端配置 `OVP_RETENTION_CLIENTS`（`retention.clients`、`--retention-clients`），默认 **720 小时（30 天）**，至少 `1h`。超过这个时间没有出现的客户端连同其 MAC 地址一起删除；停止上报的路由器，其客户端列表也一样。这个配置只会缩短历史：客户端序列的样本保留时间不会超过原始样本、1 分钟均值和 1 小时均值的通用保留期（`retention.raw`、`retention.m1`、`retention.h1`）。见[服务端配置](/zh/reference/hub-config)。

## 接口

| 方法与路径 | 角色 | 应答 |
|---|---|---|
| `GET /api/v1/devices/{id}/clients` | operator | 客户端列表：`mask_mac`、`updated_at` 和 `items`；每项有 `key`、`mac`、`ip`、`hostname`、`rx_bps`、`tx_bps`（没有近期速率时为 `null`）、`rx_total`、`tx_total`、`last_seen` 和 `active` |
| `GET /api/v1/devices/{id}/clients/history?key=&from=&to=` | operator | 一个客户端的下载（`rx`）和上传（`tx`）速率，每个点有 `ts`、`avg` 和 `max`。默认范围为最近 24 小时，最长 400 天 |
| `GET /api/v1/system/clients` | admin | `mask_mac` 和 `retention_hours` |
| `PUT /api/v1/system/clients` | admin | 请求体 `{"mask_mac": true}` 或 `false` |

未知或格式不对的路由器 id 和未知的客户端标识返回 `404` `not_found`；只读令牌返回 `403` `read_only_token`；时间范围不对返回 `400`。完整的数据结构见 [REST API 参考](/zh/api/)。

## 关闭

在 LuCI 中取消勾选，或执行 `uci set omniviewplus.main.clients=0 && uci commit omniviewplus && /etc/init.d/omniviewplus reload`。卸载该包（`opkg remove omniviewplus-agent-clients` 或 `apk del omniviewplus-agent-clients`）也会关闭此功能。opkg 不加 `--autoremove` 时保留 nlbwmon；apk 会一并删除它，除非它是你单独安装的。升级该包时开关保持原值。服务端已有的数据在保留期到后删除。

在装有 nlbwmon 的路由器上，即使此功能关闭，`ovp-agent diagnose` 也把 `clients` 采集器显示为 `ok`；这时它的 `snapshot clients:` 一节显示 `not supported`，说明没有上报任何数据。

## 资源占用

采集端每分钟执行一次 `nlbw`。开启后，预计常驻内存最多增加约 3MB；测试中采集器在 2,000 个客户端时保留约 0.2MB，在 4096 个客户端的上限时约 0.4MB。这还没有在路由器上实测。由于该采集器编进了所有 Linux 版本，mips 和 mipsle 路由器上的采集端二进制约 11.5 MB（加入该采集器时实测 11,534,529 字节）；体积检查对所有目标的上限是 16 MiB。

## 验证状态

**未验证。**

`nlbw` 输出和租约文件的解析、速率计算（计数回退、溢出、读取失败、4096 上限）、采集端与服务端的隐私规则、MAC 隐藏、保留期和网页标签页都有自动化测试覆盖，其中包括两个解析器的模糊测试和在 Docker 中运行的竞态测试。OpenWrt 软件包用 OpenWrt 24.10 和 25.12 的 SDK 构建，并在 OpenWrt 24.10 和 25.12 的根文件系统容器中测试过：安装时会带上 nlbwmon 且开关保持关闭，开关以 `OVP_CLIENTS` 传给采集端，升级保留开关，卸载删除开关。没有检查的有：nlbwmon 在路由器上的真实输出和计数，开启与关闭此功能时采集端的内存，LuCI 开关和 **客户端** 标签页在浏览器中的显示，以及从正式发布的软件源安装和升级。检查清单见 [docs/verification/p5-clients.md](https://github.com/tsix2019/omniviewplus/blob/main/docs/verification/p5-clients.md)。
