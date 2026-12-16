# MCP 服务

OmniViewPlus 可以作为只读的 [Model Context Protocol](https://modelcontextprotocol.io) 服务器，让 Claude Code、Claude Desktop 等 AI 助手根据你的监控数据回答「哪台机器磁盘最满」「昨晚有什么告警」这类问题。

- **只读。** 没有任何会修改数据的工具：不能确认告警、不能删除、不能改配置。
- **默认关闭。** 由管理员开启。
- **需要认证。** 每个请求都要带个人 API 令牌（`ovp_pat_…`），令牌所属用户不需要特别的角色。
- **审计与限流。** 每次工具调用连同参数写入审计日志；每个令牌每分钟最多调用 60 次。
- **不提供：** API 令牌、用户与会话、通知渠道配置、设备备注、机器指纹、IP 与 MAC 地址、探测的附加参数；探测地址里的用户名密码和查询串会被去掉，告警和「需要关注」文字里出现的地址也一样。

## 开启

1. 用管理员账号打开「设置 → 系统」，找到「MCP 服务」卡片并开启。卡片上会显示接入地址，例如 `https://mon.example.com/mcp`（由 `OVP_PUBLIC_URL` 生成；没有配置时，是你打开面板的地址加 `/mcp`），以及一条可直接复制的 Claude Code 命令。开关保存为设置项 `mcp.enabled`，立即生效、不需要重启，每次修改以 `mcp.settings` 写入审计日志。脚本可以用 `GET /api/v1/system/mcp` 和 `PUT /api/v1/system/mcp`（仅管理员）。
2. 打开「账户 → API 令牌」，为每个 AI 客户端创建一个 **read** 范围的令牌，随时可以在那里撤销。
3. 按下面的说明配置客户端。

服务端能被其他机器访问时请使用 HTTPS：每个请求都携带 API 令牌。

### 接入地址

- 接入地址就是服务端上的 `/mcp`，例如 `https://mon.example.com/mcp`。带斜杠的 `/mcp/` 是网页面板，不是 MCP 服务。
- 使用不带会话的 Streamable HTTP 传输：每条消息是一个 `POST`，响应为 JSON。`GET /mcp`（服务器推送的事件流）返回 `405`，客户端随后只用 `POST`，这是 MCP 规范规定的行为。
- [状态页的独立域名](/zh/guide/status-pages#custom-domains)上不提供该服务：在那里请求 `/mcp` 得到 `404`。
- 它不属于 [REST 接口](/zh/api/)，也不写在 `proto/openapi.yaml` 里；它的协议由 MCP 规范定义。

### 令牌

- 只接受个人 API 令牌（`ovp_pat_…`）。两种范围都可以用，因为所有工具都是只读的；请为每个 AI 客户端单独建一个 **read** 令牌，这样撤销其中一个不影响其他。
- 手机令牌（`ovp_mob_…`）、小组件令牌（`ovp_wgt_…`）、设备令牌和面板的登录 Cookie 都会被拒绝，返回 `401`。
- 需要先修改密码的用户会被拒绝，直到在面板里改完密码。

## Claude Code

```bash
claude mcp add --transport http omniviewplus https://mon.example.com/mcp \
  --header "Authorization: Bearer ovp_pat_your_token"
```

这样只在当前项目里添加（Claude Code 的 `local` 作用域）。加 `--scope user` 可在你所有的项目里使用。想把配置放进项目又不共享令牌，可在项目根目录的 `.mcp.json` 里写下面的内容，并在环境变量里设置 `OVP_MCP_TOKEN`。Claude Code 连接时才替换 `${OVP_MCP_TOKEN}`，所以文件里没有令牌：

```json
{
  "mcpServers": {
    "omniviewplus": {
      "type": "http",
      "url": "https://mon.example.com/mcp",
      "headers": {
        "Authorization": "Bearer ${OVP_MCP_TOKEN}"
      }
    }
  }
}
```

`claude mcp add --scope project …` 写出的就是这个文件。项目 `.mcp.json` 里的服务要在你第一次在该项目里启动 `claude` 时确认；确认之前，`claude mcp get omniviewplus` 显示 `Pending approval`。

在脚本里，可以把同样的 JSON 放进任意文件，用 `--mcp-config <文件>` 传入；加 `--strict-mcp-config` 只使用这个文件里的服务，并用 `--allowedTools mcp__omniviewplus` 允许这些工具，例如 `claude -p "Which machine's disk is fullest?" --mcp-config omniviewplus.json --strict-mcp-config --allowedTools mcp__omniviewplus`。

用 `claude mcp list`（应显示 `Connected`）或会话里的 `/mcp` 检查连接。令牌缺失、错误或已撤销时，该服务显示为连接失败。

## Claude Desktop

**未验证。** 下面两种接法都没有用 OmniViewPlus 实际试过，是按 Claude 和 `mcp-remote` 的文档写的；不同版本的 Claude Desktop 菜单名称可能不同。欢迎提交 issue 告诉我们结果。

### 服务端可从公网访问：自定义连接器

Claude 从 Anthropic 的云端连接自定义连接器，所以只有服务端能从公网经 HTTPS（443 端口）访问时才可能可用。

1. Pro、Max：「Customize → Connectors → + Add → Add custom connector」。Team、Enterprise：由所有者在「Organization settings → Connectors → Add → Custom → Web」添加。
2. 填入接入地址。
3. 登录方式选「API key」，粘贴令牌，「Send as」选「Authorization: Bearer」。

服务端只接受固定的 Bearer 令牌，不提供 OAuth 登录，也不发布 OAuth 元数据；如果你的 Claude 套餐的自定义连接器只能用 OAuth，请改用下面的本地桥接。

### 服务端只在局域网：本地桥接

服务端只在你的网络里可访问时，让 Claude Desktop 在本机启动 [mcp-remote](https://www.npmjs.com/package/mcp-remote) 桥接程序（需要 Node.js）。`mcp-remote` 是第三方 npm 包，不属于 OmniViewPlus 或 Claude；`npx` 会下载并运行它，所以示例固定了版本 `0.18.1`。编辑 `claude_desktop_config.json`（macOS：`~/Library/Application Support/Claude/`；Windows：`%APPDATA%\Claude\`）：

```json
{
  "mcpServers": {
    "omniviewplus": {
      "command": "npx",
      "args": [
        "-y",
        "mcp-remote@0.18.1",
        "https://mon.example.com/mcp",
        "--header",
        "Authorization:${OVP_AUTH_HEADER}"
      ],
      "env": {
        "OVP_AUTH_HEADER": "Bearer ovp_pat_your_token"
      }
    }
  }
}
```

`Authorization:${OVP_AUTH_HEADER}` 中间不要有空格：Windows 上的 Claude Desktop 不会给含空格的参数加引号。局域网里只有 HTTP 时，在地址后面加一项 `"--allow-http"`。改完后完全退出 Claude Desktop 再重新打开。令牌以明文保存在这个文件里，请使用专用的 read 令牌。

## 工具

| 工具 | 参数 | 返回 |
|---|---|---|
| `list_devices` | `group?`、`status?`（`online` / `offline`） | 设备及在线状态、CPU 与内存使用率、最满的磁盘（`disk_max_usage_percent`、`disk_max_mount`）、网络速率；最多 500 台 |
| `get_device` | `device` | 系统信息、全部指标的最新值（最多 300 条）、硬件摘要 |
| `query_metric` | `device`、`metric`、`label?`、`range`（`5m`…`365d`，如 `24h`、`7d`） | 最多 200 个点（平均与最大值）及最小、最大、平均 |
| `list_alerts` | `state?`（`firing`、`resolved`、`all`，默认 `firing`）、`device?`、`limit?`（1–200，默认 50） | 告警，从新到旧 |
| `list_probes` | `device?`、`failing_only?` | 探测及最近一次检查的结果；最多 500 个 |
| `get_attention` | — | 总览页的「需要关注」列表；最多 200 项 |
| `list_metrics` | `device` | 该设备的指标名、单位和标签；最多 300 条序列 |

`device` 可以是设备 ID 或名称；多台设备同名时，工具会列出它们并要求改用 ID。时间为 UTC（RFC 3339），百分比为 0–100，速率单位是字节/秒。列表达到上限时返回 `truncated: true`，请用参数缩小范围。所有工具都向客户端标明为只读，也没有任何写入的工具：让助手删除设备或确认告警，只能得到做不到的回答。

## 限流与审计

- **限流。** 每个令牌每分钟最多 60 次工具调用（滑动窗口）。只计工具调用，握手和工具列表不计。第 61 次调用得到文字含 `rate limit` 的工具错误，不会执行，也不写审计。计数保存在内存里，服务端重启后重新开始。
- **审计日志。** 每次被接受的工具调用都写入审计日志（「设置 → 审计日志」），动作为 `mcp.call`，对象为 `mcp:<工具名>`，例如 `mcp:list_devices`。记录里有令牌所属用户和客户端地址，详情是工具名和参数（`{"tool": …, "params": …}`）；参数超过 1024 字节时被截断并标 `"truncated": true`。握手、工具列表和被拒绝的请求不写审计。
- **请求。** 每个 `POST` 一条 JSON-RPC 消息，最大 256 KiB。批量请求（JSON 数组）返回 `400` `bad_request`；更大的请求体返回 `413` `too_large`。
- **浏览器。** 带有其他网站 `Origin` 头的请求返回 `403` `forbidden_origin`。Claude Code 不发送这个头；其他桌面和命令行客户端预计也不发送。

## 排查

| 现象 | 原因 |
|---|---|
| HTTP 404，`mcp_disabled` | 系统设置里没有开启 MCP 服务 |
| HTTP 404 `page not found` | 请求发到了状态页的独立域名，那里不提供 `/mcp` |
| HTTP 401 | 没有令牌，或令牌不存在、已过期、已撤销；用的是手机、小组件或设备令牌而不是个人 API 令牌；或该用户需要先修改密码 |
| HTTP 403，`forbidden_origin` | 请求来自其他网站的网页 |
| HTTP 400，`bad_request` | 批量 JSON-RPC 请求；每个请求只发一条消息 |
| HTTP 405 | 用了 `GET`。请向 `/mcp` 发 `POST` |
| 回答的是网页面板而不是 MCP 服务 | 地址末尾多了斜杠（`/mcp/`）；请使用 `/mcp` |
| 工具回答 rate limit | 这个令牌一分钟内调用超过 60 次 |
| 本机能用、经反向代理不行 | 反向代理必须转发 `/mcp`，并原样保留 `Authorization` 头 |
| Claude Code 显示 `Pending approval` | 项目 `.mcp.json` 里的服务还没有确认；在该项目里启动 `claude` 并确认 |

## 验证状态

**未验证。**

2026-12-16 在 Windows 11 上，用 Claude Code 2.1.270 经 `--mcp-config` 文件（内容即上面的 `.mcp.json` 写法）以纯 HTTP 连接 `127.0.0.1` 上本版本的服务端：它报告该服务已连接并列出七个工具，`${OVP_MCP_TOKEN}` 从环境变量替换成功，令牌错误时该服务显示为连接失败。之后由 Claude 模型通过这些工具回答「哪台机器磁盘最满」这一步没有验证，因为测试机上的 Claude Code 无法使用模型。服务端一侧用 `curl` 对同一个服务端检查过：回答所需的数据、各种拒绝、限流和审计记录都与本页描述一致，清单里标「未执行」的项目除外（手机与小组件令牌、256 KiB 上限和反向代理没有在运行中的服务端上试过；前两项有自动化测试覆盖）。Claude Desktop（两种接法）、HTTPS、反向代理、`claude mcp list`（及其 `Connected` 状态）和 Claude Code 会话里的 `/mcp` 命令都没有试过。检查清单见 [docs/verification/p5-mcp.md](https://github.com/tsix2019/omniviewplus/blob/main/docs/verification/p5-mcp.md)。
