# Alerts and notifications

The hub evaluates alert rules every 10 seconds. When a rule fires or recovers, the hub records it and sends a message to your notification channels.

In the panel, alerts are on the **Alerts** page (the **Firing** and **History** tabs). Rules, channels and silences are under **Settings**: **Alert rules**, **Channels** and **Silences**.

## Rules

A rule has these fields:

| Field | Meaning |
|---|---|
| Name | Shown in the alert and in notifications |
| Scope | `global` (all devices), `group` (one device group) or `device` (one device) |
| Kind | `offline`, `metric` or `probe` |
| Metric | For `metric` rules: the metric to watch, for example `cpu.usage` or `disk.usage` |
| Label | For metrics that have several series (mount points, network interfaces, disks, CPU cores). Empty means the total or unlabelled series. `*` evaluates every label separately |
| Operator | `>` or `<` |
| Threshold | The value that triggers the alert. For `offline` rules it is the number of seconds without a report; for `probe` rules it is the number of consecutive failures |
| Recovery threshold | The value the metric must cross before the alert resolves. Empty means the alert resolves as soon as the threshold is no longer crossed |
| Duration | How many seconds the condition must hold before the alert fires |
| Severity | `info`, `warning` or `critical` |
| Repeat | Seconds between reminders while the alert stays active. `0` sends one notification only. The default rules use 1800 |
| Channels | Which channels receive this rule's notifications. Empty means all enabled channels |
| Enabled | Disabled rules are not evaluated |

### Which rule applies

For each device and each combination of kind and metric, the rules at the most specific level take over completely: a `device` rule wins over a `group` rule, which wins over a `global` rule. To use a different CPU threshold on one machine, create a `device` rule for `cpu.usage` on that machine; the global rule then no longer applies to it.

Several rules at the same level are all evaluated, for example a `warning` rule at 80 and a `critical` rule at 95 on the same metric.

### Default rules

A fresh installation starts with these global rules. You can edit, disable or delete them; deleted defaults do not come back after a restart.

| Rule | Condition | Duration | Severity |
|---|---|---|---|
| Device offline | No report for more than 90 seconds | none | critical |
| High CPU usage | `cpu.usage` > 90, recovers below 80 | 300 seconds | warning |
| High memory usage | `mem.usage` > 90, recovers below 85 | 300 seconds | warning |
| Disk almost full | `disk.usage` > 90 on any mount point, recovers below 88 | 60 seconds | warning |
| Probe failed | 3 consecutive failures | none | the probe's own severity |

All of them repeat every 1800 seconds.

## How an alert moves through its states

Every combination of rule, device and label has its own state: **ok → pending → firing → ok**.

- **Metric rules** read the latest value of the metric. Crossing the threshold puts the alert in *pending*; when the condition has held for the rule's duration it becomes *firing*. A rule with no duration fires at once. If the condition stops before the duration is over, the alert goes back to ok. A firing alert resolves once the value has crossed the recovery threshold. Keeping the two thresholds apart stops an alert from firing and resolving over and over when a value hovers around the limit.
- If the latest value is older than three report intervals, the metric counts as having **no data**: the alert neither fires nor resolves.
- **Offline rules** fire when a device has not reported for longer than the threshold (90 seconds by default). The hub never uses less than three report intervals, so with a 60-second `report_interval` a device counts as offline after 180 seconds at the earliest. A device that has never connected does not trigger it. For the first 120 seconds after the hub starts, no device is declared offline, so agents have time to reconnect.
- **Probe rules** fire after the configured number of consecutive failures (3 by default) and resolve on the first success. Disabled probes are not evaluated.
- Deleting a device, a probe or a rule resolves its active alerts without sending a notification.

Firing alerts survive a restart of the hub. An alert that was still pending is evaluated again from the start.

### Acknowledge and silence

- **Acknowledging** an alert on the **Alerts** page records who is looking at it and stops the repeat notifications for that alert.
- A **silence** covers all devices, one group, one device or one probe (`scope_type` `global`, `group`, `device` or `probe`), from now or from a set time, for at most 366 days. Alerts inside a silence still change state and are recorded, but no notifications are sent. If an alert is still firing when the silence ends, one notification is sent then. An alert that fired and recovered entirely inside a silence is never announced. Deleting a device or a probe also deletes the silences that name it.

### Recurring maintenance windows

A silence can also repeat: `recur` `daily`, or `weekly` with `weekdays` (a bit mask, bit 0 = Monday … bit 6 = Sunday). The window opens at `start_minute` (minutes after midnight, 0 to 1439) and lasts `duration_min` minutes (1 to 1440). For a recurring silence `starts_at` and `ends_at` say when the rule applies; `ends_at` 0 means it never ends.

- Windows follow the wall clock of `tz`, an IANA time zone name written as in the time zone database, such as `Asia/Shanghai` (default `UTC`; `Local` is not accepted). The hub carries its own copy of the database.
- A window that runs past midnight belongs to the day it starts: with `weekly`, `weekdays` names the day a window opens.
- On the day clocks change for daylight saving time a window can be an hour shorter or longer. The part of a window that falls into the skipped hour does not happen, so a window that lies entirely inside that hour does not open that day. When the clock goes back, the repeated hour counts twice.

The panel creates one-shot silences only for now; recurring windows are created through the REST API (`POST /api/v1/silences`, operator role).

Operators and administrators can acknowledge alerts and manage rules, probes, channels and silences. Viewers can see alerts, rules, silences and probes, but not the channels.

## Probes

Probes check a service from the outside. Most of them run on an agent, from the agent's own machine. Some can also run on the hub itself (`runner` `hub`), and two kinds, `domain` and `push`, run on the hub only.

| Kind | Runs on | Target | Passes when | Value |
|---|---|---|---|---|
| `http` | agent, hub | A URL | The response status is the expected one (by default any status from 200 to 399), the body contains the keyword if one is set, and the JSON condition holds if one is set (see below). Up to 5 redirects are followed | |
| `tcp` | agent, hub | `host:port` | The connection succeeds | |
| `process` | agent | A process name without path | A process with exactly that name is running | |
| `icmp` | agent, hub | A host name or IP address | At least one of the echo requests (`count`, 4 by default, at most 10) is answered | Packet loss in percent |
| `dns` | agent, hub | A domain name | The lookup of `dns_type` (`A`, the default, `AAAA`, `CNAME`, `MX`, `TXT` or `NS`) returns records and, if `expect` is set, one of them contains it | |
| `tls` | agent, hub | `host:port` | The certificate chain is valid, matches the host name and has at least `min_days` days left | Days left |
| `container` | agent (Linux) | A container name | The container is running and its health check, if it has one, is not `unhealthy` | |
| `multistep` | agent, hub | (none; the URLs are in the steps) | Every step passes, in order, within the timeout | |
| `domain` | hub | A registered domain name | The registration has at least `min_days` days left, according to RDAP | Days left |
| `push` | hub | (none) | A heartbeat arrives within `interval_sec` plus `grace_sec` | |

The interval can be 10 to 3600 seconds (default 60) and the timeout 1 to 30 seconds (default 10). `push` probes accept intervals of up to 31 days, and `domain` probes ignore the interval: the hub looks a domain up every 12 hours, and 15 minutes after a failed lookup. Each probe has its own severity, which the default probe rule uses. Where a probe has a value, alert details include it, for example the days left of a certificate.

In the panel you add `http`, `tcp` and `process` probes in the **Probes** section of a device page. The other kinds, and probes run by the hub, are created through the [REST API](/api/) for now: `POST /api/v1/devices/{id}/probes` for an agent, `POST /api/v1/probes` for the hub (both need the operator role). `GET /api/v1/probes?runner=hub|agent|all` lists them.

### Which agents can run a probe

An agent tells the hub which of the newer kinds it can run, and the hub sends a probe only to an agent that can. A probe the agent cannot run shows `agent_supported: false` and gets no results. This is the case for agents older than v0.3, and for:

- `icmp` where the agent may not open an ICMP socket. On Linux the agent never gets `CAP_NET_RAW`; it uses unprivileged ICMP sockets, which need the agent's group to be inside `net.ipv4.ping_group_range` (`sysctl net.ipv4.ping_group_range`). systemd 243 and later allow every group by default; Alpine and other OpenRC systems ship `1 0`, which allows none. To allow all groups: `sysctl -w net.ipv4.ping_group_range="0 2147483647"`, kept across reboots in a file under `/etc/sysctl.d/`. An agent running as root (outside the service unit) uses a raw socket instead. On Windows ICMP needs no privilege but supports IPv4 targets only.
- `container` where the agent cannot use the container runtime socket: under systemd that needs `--enable-docker` (see [Agent configuration](/reference/agent-config#privileges)). Container probes exist on Linux only and not in the low-resource build.

### Allowlists

An agent only connects to targets its local allowlist `OVP_PROBE_ALLOW` permits; by default that is the machine itself and private networks. The check covers `http`, `tcp`, `icmp`, `tls`, every `multistep` step and every redirect, and `dns` probes that name a `dns_server`. A `dns` probe without `dns_server` asks the system resolver. A blocked probe fails with the detail `blocked by agent allowlist`. See [Agent configuration](/reference/agent-config#probe-allowlist).

Probes run by the hub follow `OVP_HUB_PROBE_ALLOW` the same way and fail with `blocked by hub allowlist`. Its default, `any`, reaches everything the hub can reach, including services on the hub's own loopback (such as its API on `127.0.0.1`) and its local network; only the cloud-metadata ranges are left out. See [Hub configuration](/reference/hub-config#hub-probes). `domain` and `push` probes are not subject to it.

### JSON conditions

An `http` probe or a `multistep` step can check a value in a JSON response. `json_path` selects the value: `$`, `.name`, `[n]` and `['name']`, for example `data.items[0].status`. `json_expect` is the condition: `== v`, `!= v`, `> n`, `>= n`, `< n`, `<= n`, `contains text` or `exists`; empty means `exists`. When a condition fails, the detail names the type of the value found (`a string`, `a number`, `null` and so on), never the value itself.

### Multistep probes

A `multistep` probe runs up to 8 HTTP steps in order, for example a login followed by a request to a protected page. Each step has a `method`, a `url`, optional `headers` and `body`, the same checks as an `http` probe (`expect_status`, `expect`, `json_path`, `json_expect`), and `extract`, which stores values from a JSON response as variables for later steps.

By default a step may only be a `GET` or `HEAD` request without a body, without `extract` and without variables. Write methods (`POST`, `PUT`, `DELETE`), bodies and variables need the local opt-in `probe_write`: `OVP_PROBE_WRITE=true` on the agent (or `--probe-write` with the install script), `OVP_HUB_PROBE_WRITE=true` on the hub. Without it such a step fails with a detail like `blocked by agent: method POST not allowed (probe_write is off)` and nothing is sent. This keeps the hub from using an agent to write to the services next to it, or to carry a value read from one service to another. On the hub, `OVP_HUB_PROBE_WRITE=true` lets every operator send write requests to everything `OVP_HUB_PROBE_ALLOW` permits, with the default `any` including unauthenticated admin interfaces on the hub host's own loopback: whenever it is on, narrow `OVP_HUB_PROBE_ALLOW` to the targets these probes need.

With `probe_write` on, a variable is written `{{name}}` and may appear in the path and query of a URL, in header values and in the body. It is never allowed in the scheme or the host of a URL, so a step cannot pick its destination at run time: a URL such as `{{base}}/health` is refused. The headers `Host`, `Connection`, `Transfer-Encoding`, `Content-Length` and the other hop-by-hop, `Proxy-*` and method-override headers cannot be set.

Failure details give the step number, the status, the response size and which expectation failed, but never response content.

### Secrets in probes

URLs with credentials (`https://user:pass@host/`) are refused. Put tokens and passwords in step headers or bodies instead of the URL: for viewers and `read`-scope API tokens, header values and bodies are shown as `********`, while URLs, query strings included, are shown as stored. Sending `********` back when you update a probe keeps the stored value, as long as that step's method and URL are unchanged. The values are stored in the database in plain text, because the agent needs them.

### DNS probes and the hosts file

Even with a `dns_server`, `A` and `AAAA` lookups are answered from the hosts file of the machine that runs the probe (`/etc/hosts`, or `%SystemRoot%\System32\drivers\etc\hosts` on Windows) when it lists the name. The other record types always come from the server.

### Domain expiry

A `domain` probe asks RDAP when a domain's registration expires, starting at `https://rdap.org/domain/<name>`, which redirects to the registry's own RDAP server. The lookup follows HTTPS redirects to public addresses only and ignores the `HTTP_PROXY` and `HTTPS_PROXY` environment variables, so a hub that can reach the internet only through a proxy cannot run domain probes. Every lookup tells rdap.org and the registry which domain you monitor. A registry that offers no RDAP makes the probe fail with `not found in RDAP`.

### Heartbeat (push) probes {#heartbeat-push-probes}

A `push` probe turns things around: your job reports to the hub. Creating one returns `push_url` and `push_token` once; the token cannot be shown again, so a lost token means deleting the probe and creating a new one. Call the URL at least every `interval_sec` seconds:

```sh
curl -fsS https://mon.example.com/api/v1/push/ovp_hb_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx
curl -fsS "https://mon.example.com/api/v1/push/ovp_hb_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx?status=down&msg=backup%20failed"
```

- `GET` and `POST` both work and need no login: the token in the path is the only credential. `HEAD` is answered with `405` and records nothing.
- `status=down` records a failure at once, with `msg` (up to 200 characters) as the detail.
- When no heartbeat has arrived for `interval_sec` plus `grace_sec` (0 to 7 days), the probe fails, and the failure is recorded again every `interval_sec`, or every 60 seconds if that is shorter, until the next heartbeat, so a probe rule fires within a few minutes. A probe that has never received a heartbeat gets a full window from the moment the hub first sees it, after it was created or after a restart.
- An unknown token, a malformed one and the token of a disabled probe get the same `404`. A token used more than 60 times in a minute gets `429`.
- The token is stored on the hub only as a hash, but it travels in the URL path, so a reverse proxy in front of the hub writes it to its access log. Leave `/api/v1/push/` out of the access log, or keep the log private.

### Alerts for probes run by the hub

Probes run by the hub belong to no device or group, so only `global` probe rules apply to them, and only `global` and `probe` silences cover them. Their alerts carry `device_id` 0 and name the device `hub`. They send no live updates to the panel; reload `GET /api/v1/probes` to see new results.

## Notification channels

Every channel has a name, a type, an enabled switch and a **minimum severity**. Messages below the minimum severity are not sent to that channel, which is how you route only critical alerts to a noisy channel.

Use **Send test** after creating a channel to send a test message. A test also works on a disabled channel, so you can try it before you enable it. A channel can be tested once every 10 seconds; a test sooner than that is refused with HTTP 429 and the code `rate_limited`.

### Channel types and their fields

| Type | Service | Fields |
|---|---|---|
| `feishu` | Feishu (Lark) custom bot | `webhook`; `secret` (optional, for signature verification) |
| `wecom` | WeCom group bot | `webhook` |
| `dingtalk` | DingTalk custom bot | `webhook`; `secret` (optional, for signing) |
| `bark` | Bark | `server` (default `https://api.day.app`); `key` |
| `webhook` | Any HTTP endpoint | `url`; `secret` (optional) |
| `email` | SMTP | `host`; `port`; `username`; `password`; `from`; `to` (a list of addresses); `tls` (`starttls`, the default, `tls` or `none`) |
| `telegram` | Telegram bot | `bot_token`; `chat_id`; `api_base` (default `https://api.telegram.org`) |
| `ntfy` | ntfy | `server` (default `https://ntfy.sh`); `topic`; `token` (optional) |

### Webhook request body

A `webhook` channel sends a `POST` request with `Content-Type: application/json; charset=utf-8` and a body like this:

```json
{"event":"fired","severity":"critical","title":"Device offline: web-1","body":"No report for 95s (threshold 90s)","device":"web-1","url":"https://mon.example.com/devices/12","at":1800000000000}
```

`event` is `fired`, `resolved`, `repeat`, `test` or `security` (later versions may add values; ignore the ones you do not know). `severity` is `info`, `warning` or `critical`. `device` and `url` can be empty. `at` is the time in Unix milliseconds.

### Verifying webhook requests

When a `webhook` channel has a `secret`, every request carries the header:

```
X-OVP-Signature: sha256=<hex>
```

The value is the HMAC-SHA256 of the raw request body, keyed with the secret. Compute the same value on your side and compare before trusting the request.

### What gets sent

| Event | When |
|---|---|
| Fired | An alert starts firing |
| Resolved | A firing alert recovers |
| Repeat | A reminder for an alert that is still firing and not acknowledged |
| Test | You clicked **Send test** |
| Security | A login was locked after repeated failures, or an administrator's password was reset. Sent to all enabled channels, whatever their minimum severity |

Messages contain a link to the device page when `OVP_PUBLIC_URL` is set.

### Delivery

- Each channel has its own queue, so a slow channel does not hold up the others.
- A send times out after 10 seconds and is retried 3 times, after 2, 8 and 30 seconds.
- A channel sends at most 20 messages per minute. Anything beyond that is merged into one summary message at the start of the next minute. Security events are summarised in a message of their own, so they do not get lost in "more alerts".
- If a message fails on all of the channels it was meant for, it is sent once to each of the other enabled channels whose minimum severity it meets, and the failure is written to the audit log.

### Secrets

Channel settings are encrypted with the hub's master key before they are stored. The panel and the API never show secrets again after saving: secret fields (`secret`, `password`, `key`, `bot_token`, `token`) are displayed as `********`, and in webhook addresses the credentials, the query string and the last path segment are masked the same way. The ntfy `topic` is not masked. Saving a form with the mask left in place keeps the stored value. If you change where a channel sends to (the address, host, port or user name), you have to enter its secret again.
