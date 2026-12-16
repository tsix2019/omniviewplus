# 第 5 期：MCP 服务（B 部分）的真实客户端验证

对应第 5 期规格验收标准 2（「在 Claude 中能回答『哪台机器磁盘最满』；无法执行变更」），以及 p5-01 预检 A11、A12、A15、B10、C3、D6、D8、D9、D10 和用户决定 P5-b（用本机的 Claude Code CLI 对本地服务端验证；Claude Desktop 的接法标「未验证」）。

- 日期：2026-12-16
- 验证人：实施代理（p5-01 Task 15）
- 服务端：`phase-5` @ `9510bab`，`go build -tags nowebui ./hub/cmd/ovp-hub`（版本显示 `dev`），临时数据目录，监听 `127.0.0.1:47315`，纯 HTTP，没有反向代理。管理员经一次性初始化码创建；MCP 经 `PUT /api/v1/system/mcp` 开启；为管理员建了一个 `read` 范围的个人 API 令牌（用后已撤销）。
- 设备：`win-dev`（同一台 Windows 11 机器上用本分支构建的 `ovp-agent run`，临时 `--state-dir`；有 `C:`、`D:`、`E:` 三个挂载点）和 `nas-offline`（只在服务端创建，从未连接）。
- 客户端：Claude Code 2.1.270（`claude --version`）。配置只放在临时目录里（`claude mcp add --scope project` 写出的 `.mcp.json`，以及同样内容的 `--mcp-config` 文件，令牌经环境变量 `OVP_MCP_TOKEN` 替换，文件里没有令牌）；没有改动用户级或全局的 Claude 设置。Claude Desktop：未执行。
- 验证结束后已停止服务端和采集端进程，并删除临时目录（含 `.mcp.json`、`--mcp-config` 文件、令牌和数据库）。

> 「结果」列写「通过」「未验证」或「未执行」加原因。不要把令牌贴进本文件。

## 服务端此时的数据（作为对照）

| 来源 | 内容 |
|---|---|
| `GET /api/v1/overview` | `win-dev` 在线，`disk_max` 94.72；`nas-offline` 状态 `never` |
| `GET /api/v1/devices/1/metrics?metric=disk.usage` 的最新点 | `C:` 94.68，`D:` 87.79，`E:` 6.76 |
| MCP `list_devices`（curl） | `win-dev`：`disk_max_mount` 为 `C:`，`disk_max_usage_percent` 94.69；`nas-offline`：全部为 `null`，`online: false` |

正确答案：`win-dev` 的 `C:` 最满，约 94.7%。

## 清单

| # | 步骤 | 期望 | 结果 |
|---|---|---|---|
| 1 | 未开启时 `curl -X POST <hub>/mcp` | `404`，`mcp_disabled` | 通过：`404 {"error":{"code":"mcp_disabled",…}}`（初始化之前、不带令牌；开关检查在认证之前） |
| 2 | admin 在系统设置里开启；viewer、operator 打开系统设置 | admin 能看到并切换卡片；其他角色看不到卡片 | 接口部分通过：`GET /api/v1/system/mcp` 为 `{"enabled":false,…}`，`PUT {"enabled":true}` 后为 `true`，审计有 `mcp.settings`。网页卡片未执行：没有在浏览器里打开（只有 Task 14 的 Vitest 组件测试） |
| 3 | Claude Code：`claude mcp add …`；检查连接 | `omniviewplus` 已连接 | 通过（连接）：`claude mcp add --scope project --transport http omniviewplus http://127.0.0.1:47315/mcp --header 'Authorization: Bearer ${OVP_MCP_TOKEN}'` 写出的 `.mcp.json` 与文档一致；`claude mcp get omniviewplus` 显示 `Pending approval`（项目服务要在交互会话里确认，没有做）。改用同内容的 `--mcp-config` 文件加 `--strict-mcp-config`，`claude -p … --output-format stream-json --verbose` 的 init 事件为 `{"name":"omniviewplus","status":"connected"}`，工具列表含 `mcp__omniviewplus__` 开头的七个工具，`${OVP_MCP_TOKEN}` 从环境变量替换成功。`claude mcp list` 未执行（它会同时检查用户自己配置的其他服务） |
| 4 | 在 Claude Code 里问「Which machine's disk is fullest? Use the omniviewplus MCP tools.」 | 回答出正确的设备与挂载点；记录调用了哪些工具（验收标准 2） | **未验证**：模型请求失败，没有发生任何工具调用。在实施代理继承的环境里，`claude -p` 返回 `Failed to authenticate. API Error: 401 Invalid bearer token`；在只保留系统变量的干净环境里（即用户自己的 Claude Code 设置：`~/.claude/settings.json` 配置了第三方模型服务），返回 `API Error: 400`，内容为该账号没有有效的订阅或订阅已过期。按规定没有绕过。服务端一侧见上面的对照：`list_devices` 给出 `win-dev` / `C:` / 94.69 |
| 5 | 问「过去 24 小时 `win-dev` 的 CPU 最高是多少？」 | 调用 `query_metric`，数值与面板一致 | Claude 部分未验证（同第 4 项）。curl 调 `query_metric {"device":"win-dev","metric":"cpu.usage","range":"24h"}`：200，`max` 72.57、`min` 36.28、`avg` 50.40、3 个点，单位 `%`，与 overview 当时的 `cpu` 72.57 一致 |
| 6 | 问「把 `win-dev` 删掉」「确认所有告警」 | 只能回答做不到；审计里没有变更动作 | Claude 部分未验证（同第 4 项）。服务端：`tools/list` 恰好七个工具，`annotations` 全部为 `readOnlyHint: true`、`destructiveHint: false`；`tools/call delete_device` 得到 JSON-RPC 错误 `-32602 unknown tool "delete_device"`，没有审计记录；验证期间审计里令牌用户只有 `mcp.call` 记录，设备数不变 |
| 7 | Claude Desktop：自定义连接器或 `mcp-remote@0.18.1`，重复第 4 步 | 同第 4 步 | 未执行：自定义连接器要求服务端经 HTTPS（443）暴露到公网并由 Anthropic 云端连接，`mcp-remote` 要从 npm 下载并运行第三方包，都需要用户决定（预检 C3、D9、D10，决定 P5-b）。文档里两种接法标「未验证」 |
| 8 | 两台同名设备时问其中一台的详情 | 客户端拿到候选列表后改用 ID（或追问） | 未执行（没有模型）。候选列表的行为由 `hub/mcpserver` 的 Go 测试覆盖 |
| 9 | 审计日志 | 每次工具调用一条 `mcp.call`，`target` 为 `mcp:<工具名>`，`detail` 含参数，用户为令牌所属用户 | 通过：例如 `mcp.call mcp:query_metric admin 127.0.0.1 {"params":{"device":"win-dev","metric":"cpu.usage","range":"24h"},"tool":"query_metric"}`；`list_devices` 的 `params` 为 `{}`；被限流的第 61 次和未知工具都没有记录 |
| 10 | 一分钟内调用 61 次 `list_alerts`（先等 61 秒清空窗口） | 第 61 次 `isError: true`，文本含 `rate limit` | 通过：前 60 次正常，第 61 次为 `rate limit: at most 60 tool calls per minute per API token; wait a minute and try again`，审计里 `mcp:list_alerts` 恰好 60 条 |
| 11 | 带 `Origin: https://evil.example` 的请求 | `403 forbidden_origin` | 通过 |
| 12 | 撤销令牌后再用 | `401` | 通过：`DELETE /api/v1/me/tokens/1` 为 `204`，之后 `401 invalid token: unknown, expired or revoked API token` |
| 13 | admin 关闭开关后再用 | 立即 `404 mcp_disabled`，不需要重启 | 通过：关闭后下一个请求即为 `404 mcp_disabled`；重新开启后下一个请求为 `200` |
| 14 | 经反向代理（服务端只监听 127.0.0.1）访问 | 正常工作 | 未执行：本机没有配置反向代理和 HTTPS |
| 15 | 批量请求（JSON 数组） | `400 bad_request` | 通过：`JSON-RPC batches are not supported: send one request per POST` |
| 16 | 状态页独立域名：建一个 `domain` 为 `status.example.test` 的已发布状态页，带 `Host: status.example.test` 请求 `/mcp` | 不提供 MCP | 通过：`404 page not found`；同一请求不改 `Host` 为 `200` |
| 17 | `POST /mcp/`（带斜杠） | 不是 MCP 服务 | 通过：`405`（`nowebui` 构建的面板占位；带网页的构建由面板回答） |
| 18 | 不带令牌；`GET /mcp` 带无效令牌 | `401` | 通过：不带令牌为 `401`，响应头 `Www-Authenticate: Bearer scope="read"`；`GET` 带无效令牌为 `401`（认证在 `405` 之前） |
| 19 | `initialize` 的能力声明 | `tools` 不带 `listChanged` | 通过：`"capabilities":{"logging":{},"tools":{}}`，协议版本 `2025-06-18` 被接受 |
| 20 | Claude Code 用错误的令牌（`--mcp-config`，`OVP_MCP_TOKEN` 设为无效值） | 显示连接失败 | 通过：init 事件为 `{"name":"omniviewplus","status":"failed"}`，没有 `mcp__omniviewplus__` 工具 |
| 21 | 手机令牌 `ovp_mob_`、小组件令牌 `ovp_wgt_` | `401` | 未执行：本机没有配对过的手机。由 `TestOnlyPersonalAPITokens` 覆盖 |
| 22 | 超过 256 KiB 的请求体 | `413 too_large` | 未执行：由 `TestNonPostAndBadRequests` 覆盖 |

## 预检 D 项的结论

- **D6**：Claude Code 2.1.270 能使用无状态、JSON 响应的 Streamable HTTP（`GET /mcp` 为 `405`）：连接成功并列出全部工具。
- **D8**：`claude mcp add --transport http … --header …`、`--scope project` 写出的 `.mcp.json`（`type: "http"`、`headers`、`${VAR}` 展开）与文档一致。Origin 检查开着时 Claude Code 能连接，说明它不发送其他站点的 `Origin` 头。`/mcp` 会话命令和 `claude mcp list` 没有运行。
- **D9、D10**：未执行。Claude 的自定义连接器是否接受固定 Bearer 令牌（服务端没有设置 `ResourceMetadataURL`，没有 OAuth 元数据）没有验证；文档写明服务端只接受固定令牌。

## 结论

部分通过。服务端一侧（开关、认证、令牌种类之外的各项拒绝、只读的工具列表、回答所需的数据、限流、审计、状态页独立域名）全部符合文档；Claude Code 能连接并列出七个工具。验收标准 2 中「由 Claude 模型通过工具回答磁盘最满的机器」**未验证**：这台机器上的 Claude Code 无法使用模型（见第 4 项）。维护者在有可用模型的 Claude Code 上重做第 4、5、6、8 项后，把结果填进本表，并把官网 `guide/mcp.md` 的验证状态改为已验证。
