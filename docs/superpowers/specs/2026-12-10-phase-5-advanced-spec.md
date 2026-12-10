# 第 5 期详细规格：进阶

- 日期：2026-12-10
- 上位文档：[总体设计](2026-12-10-omniviewplus-design.md)（7.6 节）、[路线图](../../ROADMAP.md)
- 前置：第 1、2 期完成；按设备流量依赖第 3 期的 OpenWrt 包。
- 本期各项相互独立，按用户反馈决定先后；每一项可单独发布。
- **注意**：本文在代码写出之前编写，开工前对照实际代码复核。

## 1. 范围

| 项 | 说明 |
|---|---|
| A 系统日志查看 | 按需查看 systemd 日志（实时流，不集中存储） |
| B MCP 服务 | 只读，让 AI 助手查询设备、指标、告警 |
| C 异常检测 | 基于历史基线的偏离检测，作为可选的告警类型 |
| D 定期报告 | 周报与月报 |
| E 路由器按设备流量 | OpenWrt 上可选开启 |
| F FreeBSD 采集端 | |
| G 更多语言 | 繁体中文、日语；社区翻译流程 |

## 2. A：系统日志查看

- 复用第 2 期的日志流协议：`LogRequest.source` 新增 `journal`，`name` 为 systemd 单元名（空表示全部），新增字段 `string priority = 6`（`emerg`…`debug`，表示该级别及更高）。
- 采集端执行 `journalctl -o json --no-pager -n <tail> [-f] [-u <unit>] [-p <priority>]`（经 `agent/execx`，固定参数），逐行转为 `LogChunk`。能力字符串 `logs.journal`；`journalctl` 不存在时不声明。
- 采集端配置 `OVP_SYSTEM_LOGS`（默认 `false`，需要显式开启，因为系统日志可能含敏感信息）。systemd 安装时为专用用户加入 `systemd-journal` 组。
- 接口：`GET /api/v1/devices/{id}/logs/journal?unit=&priority=&tail=&follow=`（SSE，事件 `log`：`{ts, unit, priority, text}`），最低角色 operator，每次打开写审计日志。限流与时长上限同容器日志。
- 网页：设备详情新增「日志」标签页（单元下拉取自 `services` 快照与常用单元、级别筛选、关键字过滤、暂停、下载当前缓冲）。

## 3. B：MCP 服务

- 服务端提供 `POST /mcp`（Streamable HTTP 传输），用 `read` 范围的 API 令牌认证（`Authorization: Bearer ovp_pat_…`）。默认关闭，设置项 `mcp.enabled`（管理员在系统设置中开启）。
- 依赖：官方 Go SDK `github.com/modelcontextprotocol/go-sdk`（开工时核对其当前 API 与版本）。
- 只读工具：

| 工具 | 参数 | 返回 |
|---|---|---|
| `list_devices` | `group?`、`status?` | 设备列表与最新关键指标 |
| `get_device` | `device` | 详情、全部序列最新值、清单摘要 |
| `query_metric` | `device`、`metric`、`label?`、`range`（如 `24h`） | 降采样后的曲线（最多 200 点）与最小、最大、平均 |
| `list_alerts` | `state?`、`device?`、`limit?` | 告警 |
| `list_probes` | `device?`、`failing_only?` | 探测及状态 |
| `get_attention` | — | 「需要关注」条目 |
| `list_metrics` | `device` | 该设备可用的指标名与标签 |

- `device` 参数接受 ID 或名称（名称不唯一时返回候选并要求改用 ID）。
- 不提供任何写操作工具；不返回令牌、渠道配置、用户信息。
- 每个令牌每分钟最多 60 次调用；调用写审计日志（工具名与参数）。
- 实现约定（计划 1 定）：`read` 为最低范围，`write` 范围的 API 令牌也可用；不接受 Cookie 会话与采集端令牌。`/mcp` 挂在根路由上而不是 `api.Server`，未开启时返回 404 `mcp_disabled`。使用无状态、JSON 响应的传输方式；关闭 SDK 的本机/DNS 重绑定保护（否则反向代理后的服务端全部 403），改为校验 `Origin`：带 `Origin` 且不是服务端自身站点的请求返回 403。输出中的时间为 RFC 3339 UTC 字符串。
- 文档：在 Claude Desktop、Claude Code 等客户端中的配置示例。

## 4. C：异常检测

- `alert_rules.kind` 新增 `anomaly`（重建表以放宽 CHECK）。字段含义：`metric`、`label` 同前；`threshold` 为灵敏度（偏离的标准差倍数，默认 3）；`duration_sec` 为持续时间（默认 900）；`op` 为 `>`（只报偏高）、`<`（只报偏低）；新增列 `direction_both INTEGER NOT NULL DEFAULT 0`（为 1 时双向）。
- 基线（`hub/baseline`）：对每条被 `anomaly` 规则覆盖的序列，取 `samples_1h` 中过去 4 周**同一星期几、同一小时**的值（最多 4 个）以及相邻前后各 1 小时的值（共最多 12 个），计算均值 μ 与标准差 σ；σ 取 `max(σ, 0.05·|μ|, 指标最小噪声)`（最小噪声：百分比类 2，其余为 0）。样本不足 6 个时该序列不判定。
- 判定：当前值（最近 5 分钟的 1 分钟层平均）超出 `μ ± threshold·σ` 即进入 `pending`，持续 `duration_sec` 后触发；回到 `μ ± (threshold − 1)·σ` 以内恢复。
- 基线每小时计算一次并缓存在内存；不新增数据表。
- 告警详情中写明当前值、基线均值与范围。
- 默认不创建任何 `anomaly` 规则；界面上创建时提示需要至少 2 周历史。
- 测试：用合成的周期性序列验证不误报；注入阶跃与尖峰验证能触发与恢复。

## 5. D：定期报告

- 新表：

```sql
CREATE TABLE reports (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  period TEXT NOT NULL CHECK (period IN ('weekly','monthly')),
  send_weekday INTEGER NOT NULL DEFAULT 1,   -- weekly：1–7（周一为 1）
  send_day INTEGER NOT NULL DEFAULT 1,       -- monthly：1–28
  send_minute INTEGER NOT NULL DEFAULT 540,  -- 当天第几分钟，默认 09:00
  tz TEXT NOT NULL DEFAULT 'UTC',
  scope_type TEXT NOT NULL CHECK (scope_type IN ('global','group','device')),
  scope_value TEXT NOT NULL DEFAULT '',
  channel_ids TEXT NOT NULL DEFAULT '[]',
  locale TEXT NOT NULL DEFAULT 'en',
  enabled INTEGER NOT NULL DEFAULT 1,
  last_sent_at INTEGER,
  created_at INTEGER NOT NULL
);
```

- 内容（上一个完整周期）：设备可用率排名；告警次数（按级别、按设备前 5）；CPU、内存、磁盘的平均值与峰值及相对上一周期的变化；磁盘将满预测；即将到期的证书与域名；流量用量（有账本的设备）。
- 输出：邮件渠道发送 HTML（内联样式、无外部资源、无图片）；其他渠道发送精简文本摘要并附面板中的报告链接。
- 面板可查看最近 12 份已生成的报告（`settings` 表中按 `report:<id>:<period_start>` 存 JSON，超出的删除）。
- 接口：`GET/POST /api/v1/reports`、`PUT/DELETE /api/v1/reports/{id}`、`POST /api/v1/reports/{id}/send-now`、`GET /api/v1/reports/{id}/history`（operator）。
- 调度按 `tz` 计算，服务端停机错过发送时间的，启动后 6 小时内补发一次，超过则跳过。

## 6. E：路由器按设备流量

- 独立的可选 OpenWrt 包 `omniviewplus-agent-clients`（只含配置开关与对 `nlbwmon` 的依赖），不装则没有此功能。
- 数据源：`nlbwmon`（基于 conntrack 记账，不抓包）。采集器 `clients` 每 60 秒执行 `nlbw -c json -g mac`，与上次结果求差得到速率。
- 指标（标签为 MAC 地址）：`client.rx_bps`、`client.tx_bps`、`client.rx_total`、`client.tx_total`。每台路由器只上报流量最大的前 64 个客户端。
- 快照 `clients`：`[{mac, ip, hostname}]`，主机名取自 `/tmp/dhcp.leases`。
- **隐私**：这是全项目唯一采集局域网客户端标识的功能。默认关闭；LuCI 页面开启时显示说明；面板中该数据只对 operator 及以上可见；公开状态页、MCP、Prometheus 导出均不包含客户端数据；可设置「隐藏 MAC 后三段」。保留期单独配置（默认 30 天）。
- 网页：路由器设备的「客户端」标签页（当前速率排行、单客户端历史曲线、本月累计）。
- 不做应用层协议识别。

## 7. F：FreeBSD 采集端

- 目标 `freebsd/amd64`；采集器 `host`、`disk`、`diskio`、`net`（gopsutil 支持范围内，不支持的指标声明为不支持）。
- 服务安装：`/usr/local/etc/rc.d/ovp_agent`（rc.d 脚本），`ovp-agent install` 支持。
- `install.sh` 识别 FreeBSD。
- CI：交叉编译；在 FreeBSD 虚拟机动作中运行单元测试与 `ovp-agent diagnose`。
- 适用于 pfSense、OPNsense 的说明文档，标注「未验证」直到有实测。

## 8. G：更多语言

- 网页、App、官网新增繁体中文（`zh-TW`）与日语（`ja`）。
- 翻译流程：语言包为普通 JSON；`CONTRIBUTING.md` 增加翻译指南；CI 检查各语言包键集合一致（缺失键回退英文并在 CI 中警告而不是失败，英文和简体中文缺失则失败）。
- 采集端、服务端的日志与命令行输出保持英文，不翻译。

## 9. 验收标准

1. 打开系统日志后新日志在 2 秒内出现；采集端未开启 `OVP_SYSTEM_LOGS` 时界面提示如何开启，且无法通过接口读取日志。
2. 在 Claude Desktop 或 Claude Code 中接入 MCP 服务，能回答「哪台机器磁盘最满」这类问题；MCP 无法执行任何变更。
3. 对有明显日夜周期的 CPU 序列启用异常检测，一周内不产生误报；人为制造的负载尖峰能触发并恢复。
4. 周报按设定时区的时间发送，内容中的数字与面板一致。
5. 开启按设备流量后，路由器采集端内存增加不超过约 3MB；公开状态页与 Prometheus 导出中没有客户端数据。
6. FreeBSD 上采集端可安装为服务并上线。

## 10. 实施计划拆分

| 序号 | 计划 | 依赖 |
|---|---|---|
| 1 | 系统日志查看、MCP 服务 | 第 2 期（日志流协议、需要关注） |
| 2 | 异常检测、定期报告 | 第 2 期 |
| 3 | 路由器按设备流量、FreeBSD 采集端、更多语言 | 第 3 期 |
