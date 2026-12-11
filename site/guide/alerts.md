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
- A **silence** covers all devices, one group or one device, from now or from a set time, for at most 366 days. Alerts inside a silence still change state and are recorded, but no notifications are sent. If an alert is still firing when the silence ends, one notification is sent then. An alert that fired and recovered entirely inside a silence is never announced.

Operators and administrators can acknowledge alerts and manage rules, probes, channels and silences. Viewers can see alerts, rules, silences and probes, but not the channels.

## Probes

Probes are checks an agent runs from its own machine. You add them in the **Probes** section of a device page.

| Kind | Target | Passes when |
|---|---|---|
| `http` | A URL | The response status is the expected one (by default any status from 200 to 399) and, if a keyword is set, the body contains it. Up to 5 redirects are followed |
| `tcp` | `host:port` | The connection succeeds |
| `process` | A process name without path | A process with exactly that name is running |

The interval can be 10 to 3600 seconds (default 60) and the timeout 1 to 30 seconds (default 10). Each probe has its own severity, which the default probe rule uses.

An agent only probes targets its local allowlist permits. By default that is the machine itself and private networks. A blocked probe fails with the detail `blocked by agent allowlist`. See `OVP_PROBE_ALLOW` in [Agent configuration](/reference/agent-config).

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
