# MCP server

OmniViewPlus can act as a read-only [Model Context Protocol](https://modelcontextprotocol.io) server, so that AI assistants such as Claude Code and Claude Desktop can answer questions like "which machine has the fullest disk?" or "what alerted last night?" from your monitoring data.

- **Read only.** There is no tool that changes anything: no acknowledging, no deleting, no configuration.
- **Off by default.** An admin turns it on.
- **Authenticated.** Every request needs a personal API token (`ovp_pat_…`). The token's user does not need any special role.
- **Audited and limited.** Every tool call is written to the audit log with its parameters. Each token may make 60 tool calls per minute.
- **Kept out:** API tokens, users and sessions, notification channel settings, device notes, machine fingerprints, IP and MAC addresses, and the extra parameters of probes. Credentials and query strings in probe URLs are removed, also where a URL appears in alert or needs-attention text.

## Turn it on

1. As an admin, open **Settings → System**, find the **MCP server** card and switch it on. The card shows the endpoint, for example `https://mon.example.com/mcp` (built from `OVP_PUBLIC_URL`; without it, the address you opened the panel with followed by `/mcp`), and a ready-to-copy Claude Code command. The switch is stored as the setting `mcp.enabled`, takes effect at once without a restart, and each change is written to the audit log as `mcp.settings`. Scripts can use `GET /api/v1/system/mcp` and `PUT /api/v1/system/mcp` (admin only).
2. Open **Account → API tokens** and create a token with the **read** scope for each AI client. You can revoke it there at any time.
3. Configure the client as shown below.

Use HTTPS whenever the hub is reachable from other machines: the API token travels in every request.

### Endpoint

- The endpoint is exactly `/mcp` on the hub, for example `https://mon.example.com/mcp`. `/mcp/`, with a trailing slash, is the web panel, not the MCP server.
- It speaks the Streamable HTTP transport without sessions: every message is one `POST` with a JSON answer. `GET /mcp` (a server-sent event stream) answers `405`; clients then use `POST` only, as the MCP specification describes.
- It is not served on a [status page's custom domain](/guide/status-pages#custom-domains): there `/mcp` answers `404`.
- It is not part of the [REST API](/api/) and is not described in `proto/openapi.yaml`; its protocol is defined by the MCP specification.

### Tokens

- Only personal API tokens (`ovp_pat_…`) are accepted. Both scopes work, because every tool is read only; create a separate **read** token for each AI client so that you can revoke one without the others.
- Phone tokens (`ovp_mob_…`), widget tokens (`ovp_wgt_…`), device tokens and the panel's sign-in cookie are refused with `401`.
- A user who must change the password first is refused until the password has been changed in the panel.

## Claude Code

```bash
claude mcp add --transport http omniviewplus https://mon.example.com/mcp \
  --header "Authorization: Bearer ovp_pat_your_token"
```

This adds the server for the current project only (Claude Code's `local` scope). Add `--scope user` to make it available in all your projects. To share the setup with a project without sharing the token, put this in `.mcp.json` at the project root and set `OVP_MCP_TOKEN` in your environment. Claude Code replaces `${OVP_MCP_TOKEN}` when it connects, so the file holds no token:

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

`claude mcp add --scope project …` writes the same file. Claude Code asks you to approve the servers of a project's `.mcp.json` the first time you start `claude` there; until then `claude mcp get omniviewplus` says `Pending approval`.

For scripts, the same JSON can be kept in any file and passed with `--mcp-config <file>`. Add `--strict-mcp-config` to use only the servers in that file, and allow the tools with `--allowedTools mcp__omniviewplus`, for example `claude -p "Which machine's disk is fullest?" --mcp-config omniviewplus.json --strict-mcp-config --allowedTools mcp__omniviewplus`.

Check the connection with `claude mcp list` (it should say `Connected`) or with `/mcp` inside a session. A missing, wrong or revoked token makes the server show as failed.

## Claude Desktop

**Not verified.** Neither of the two ways below has been tried with OmniViewPlus. They follow Claude's and `mcp-remote`'s documentation; menu names may differ in your version of Claude Desktop. Please open an issue with your result.

### Hub reachable from the internet: custom connector

Claude connects to custom connectors from Anthropic's cloud, so this can only work when your hub is reachable over HTTPS on port 443 from the internet.

1. Pro and Max: **Customize → Connectors → + Add → Add custom connector**. Team and Enterprise: an owner adds it under **Organization settings → Connectors → Add → Custom → Web**.
2. Enter the endpoint URL.
3. Choose **API key** as the sign-in method, paste the token and choose **Authorization: Bearer** under **Send as**.

The hub accepts only a static bearer token. It offers no OAuth sign-in and publishes no OAuth metadata, so if your Claude plan only offers OAuth for custom connectors, use the local bridge below.

### Hub on your local network: local bridge

For a hub that is only reachable on your network, let Claude Desktop start the [mcp-remote](https://www.npmjs.com/package/mcp-remote) bridge on your computer (needs Node.js). `mcp-remote` is a third-party npm package, not part of OmniViewPlus or Claude; `npx` downloads and runs it, so the example pins version `0.18.1`. Edit `claude_desktop_config.json` (macOS: `~/Library/Application Support/Claude/`, Windows: `%APPDATA%\Claude\`):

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

Keep `Authorization:${OVP_AUTH_HEADER}` without spaces: Claude Desktop on Windows does not quote arguments that contain spaces. If the hub only speaks plain HTTP on your network, add `"--allow-http"` after the URL. Quit Claude Desktop completely and start it again after editing the file. The token is stored in plain text in this file; use a dedicated read token.

## Tools

| Tool | Parameters | What it returns |
|---|---|---|
| `list_devices` | `group?`, `status?` (`online` / `offline`) | Devices with online state, CPU and memory usage, the fullest disk (`disk_max_usage_percent`, `disk_max_mount`) and network rates; at most 500 |
| `get_device` | `device` | System information, the latest value of every metric (at most 300), a hardware summary |
| `query_metric` | `device`, `metric`, `label?`, `range` (`5m` … `365d`, e.g. `24h`, `7d`) | Up to 200 points (average and maximum) with min, max and average |
| `list_alerts` | `state?` (`firing`, `resolved`, `all`; default `firing`), `device?`, `limit?` (1–200, default 50) | Alerts, newest first |
| `list_probes` | `device?`, `failing_only?` | Probes and the result of their last check; at most 500 |
| `get_attention` | — | The needs-attention list from the overview page; at most 200 items |
| `list_metrics` | `device` | Metric names, units and labels of a device; at most 300 series |

`device` accepts the device ID or its name. When several devices share a name, the tool lists them and asks for the ID. Times are UTC (RFC 3339), percentages are 0–100, rates are bytes per second. A list that hits its cap says `truncated: true`; narrow it with the parameters. Every tool is marked read-only to the client, and there is no tool that writes: asking the assistant to delete a device or acknowledge alerts can only get the answer that it cannot.

## Limits and audit

- **Rate limit.** Each token may make 60 tool calls per minute (a sliding window). Only tool calls count, not the handshake or the tool list. The 61st call gets a tool error whose text contains `rate limit`; it is not run and not audited. The count is kept in memory and starts again when the hub restarts.
- **Audit log.** Every accepted tool call is written to the audit log (**Settings → Audit log**) as the action `mcp.call` with the target `mcp:<tool>`, for example `mcp:list_devices`. The entry names the token's user and the client address, and its detail holds the tool and its parameters (`{"tool": …, "params": …}`); parameters longer than 1024 bytes are cut and marked `"truncated": true`. The handshake, the tool list and refused requests are not written.
- **Requests.** One JSON-RPC message per `POST`, at most 256 KiB. Batches (a JSON array) are refused with `400` `bad_request`; a larger body gets `413` `too_large`.
- **Browsers.** A request with an `Origin` header from another site is refused with `403` `forbidden_origin`. Claude Code sends no such header; other desktop and command-line clients are expected not to either.

## Troubleshooting

| Symptom | Cause |
|---|---|
| HTTP 404 with `mcp_disabled` | The MCP server is switched off in the system settings. |
| HTTP 404 `page not found` | The request went to a status page's custom domain, which does not serve `/mcp`. |
| HTTP 401 | Missing, unknown, expired or revoked token; a phone, widget or device token instead of a personal API token; or the user must change the password first. |
| HTTP 403 with `forbidden_origin` | The request came from a web page on another site. |
| HTTP 400 with `bad_request` | A JSON-RPC batch; send one message per request. |
| HTTP 405 | A `GET`. Use `POST` to exactly `/mcp`. |
| The web panel answers instead of the MCP server | The URL ends in `/mcp/` with a trailing slash; use exactly `/mcp`. |
| A tool answers "rate limit" | More than 60 calls in a minute with this token. |
| It works locally but not through the reverse proxy | The proxy must forward `/mcp` with the `Authorization` header unchanged. |
| Claude Code: `Pending approval` | A project's `.mcp.json` server is not approved yet; start `claude` in that project and approve it. |

## Verification status

**Not verified.**

On 2026-12-16, Claude Code 2.1.270 on Windows 11 was connected to a local hub of this version over plain HTTP on `127.0.0.1`, with an `--mcp-config` file in the `.mcp.json` form above: it reported the server as connected and listed the seven tools, `${OVP_MCP_TOKEN}` was replaced from the environment, and a wrong token made the server show as failed. Whether a Claude model then answers "which machine's disk is fullest?" through the tools has not been checked, because the Claude Code installation on the test machine could not reach a model. The hub's side was checked with `curl` against the same hub: the answer data, the refusals, the rate limit and the audit entries behave as described on this page, except the items the checklist marks as not run (phone and widget tokens, the 256 KiB limit and the reverse proxy were not tried on the running hub; automated tests cover the first two). Claude Desktop (both ways), HTTPS, reverse proxies, `claude mcp list` (and its `Connected` status) and the `/mcp` command inside a Claude Code session have not been tried. The checklist is [docs/verification/p5-mcp.md](https://github.com/tsix2019/omniviewplus/blob/main/docs/verification/p5-mcp.md) (in Chinese).
