# 需要关注

服务端维护一份近期需要处理的事项清单：快写满的磁盘、即将到期的证书和域名、出问题的硬盘和存储池、离线或版本过旧的采集端、快用完的流量额度、待安装的软件包更新，以及没人确认的告警。

面板目前还不显示这份清单，请通过 REST API 读取：`GET /api/v1/attention` 需要 viewer 角色，`read` 范围的 API 令牌也可以调用。响应是 `{"items": [...], "generated_at": <毫秒>}`。服务端最多每 60 秒计算一次，所有用户拿到的是同一份结果；`generated_at` 表示计算的时间。

## 条目

| 字段 | 含义 |
|---|---|
| `kind` | 条目的类型，见下表 |
| `severity` | `critical`、`warning` 或 `info` |
| `device_id` | 所属设备；服务端自己执行的探测和没有设备的告警为 `null` |
| `title` | 主体：设备名、`设备名: 标签`（挂载点、硬盘或存储池）、探测名或告警标题 |
| `detail` | 服务端生成的一句英文说明，例如 `projected to reach 100% in 9.5 days` |
| `value` | 条目背后的数值，可能为 `null`：剩余天数、离线分钟数、百分比、数量或告警的值 |
| `link` | 要打开的面板页面，例如 `/devices/12`、`/probes` 或 `/alerts` |

`title` 和 `detail` 总是单行：换行和制表符替换为空格，控制字符和双向文本控制字符被移除。用其他语言显示清单的客户端应根据 `kind` 和 `value` 自行组织文字，把 `detail` 作为兜底。

## 来源

| `kind` | 何时列出 | 严重程度 |
|---|---|---|
| `disk_forecast` | 某个挂载点的 `disk.usage` 预计在 14 天内达到 100% | 3 天及以内为 `critical`，否则为 `warning` |
| `cert_expiring` | 启用的 `tls` 探测最近一次报告的剩余天数少于 30 天 | 少于 7 天为 `critical`，否则为 `warning` |
| `domain_expiring` | 启用的 `domain` 探测最近一次报告的剩余天数少于 30 天 | 少于 7 天为 `critical`，否则为 `warning` |
| `smart_warning` | 硬盘的 `smart.health` 为 0，或 `smart.reallocated`、`smart.pending`、`smart.media_errors` 大于 0，或 `smart.wear_pct` 大于 80。每块硬盘一个条目，列出全部问题 | 健康检查失败为 `critical`，否则为 `warning` |
| `pool_degraded` | `pool.health` 大于 0（1 为降级，2 及以上为故障） | `critical` |
| `agent_offline` | 采集端未连接，且设备最后一次上报已超过 5 分钟。从未连接过的设备不列出 | `critical` |
| `agent_outdated` | 采集端版本比服务端旧。版本号不是正式版本号的开发构建不参与比较 | `info` |
| `traffic_high` | `traffic.quota_pct` 大于 80 | 大于 95 为 `critical`，否则为 `warning` |
| `pkg_updates` | `pkg.updates` 大于 0 | `info` |
| `firing_alert` | 正在触发且没人确认的告警（最新的 200 条） | 告警自身的严重程度 |

- **磁盘预测。** 服务端对最近 7 天 `disk.usage` 的每小时平均值做直线拟合（最小二乘），至少需要 48 个点，所以新设备大约两天后才有预测。用量持平或下降的挂载点不列出；拟合线在当前已达 100% 的算 0 天。最新值超过 24 小时的序列会被跳过，停止上报的设备不会被外推。7 天内做过一次大清理，会让拟合线在一段时间内偏斜。
- **时效。** SMART、存储池和软件包条目读取各指标的最新值，忽略超过 24 小时的值。`traffic.quota_pct` 由服务端自己大约每分钟写一次，所以必须在 10 分钟以内；删除流量套餐后，相应条目在此之后消失。
- **不合并。** 同一个问题可能从两个来源各出现一次：离线的设备会同时出现 `agent_offline` 和它的离线告警（`firing_alert`），出问题的硬盘会同时出现 `smart_warning` 和 SMART 规则的告警。静默和维护窗口内的告警照样触发，所以在有人确认之前都会列出。

## 排序

条目按严重程度（`critical`、`warning`、`info`）排序，其次按 `kind` 在上表中的顺序，再按设备 ID（没有设备的条目在前），最后按标题。
