# Alerts and notifications

The hub evaluates alert rules every 10 seconds. When a rule fires or recovers, the hub records it and sends a message to your notification channels.

In the panel, alerts are on the **Alerts** page (the **Firing** and **History** tabs). Rules, channels and silences are under **Settings**: **Alert rules**, **Channels** and **Silences**.

## Rules

A rule has these fields:

| Field | Meaning |
|---|---|
| Name | Shown in the alert and in notifications |
| Scope | `global` (all devices), `group` (one device group) or `device` (one device) |
| Kind | `offline`, `metric`, `probe` or `anomaly` (see [Anomaly rules](#anomaly-rules)) |
| Metric | For `metric` and `anomaly` rules: the metric to watch, for example `cpu.usage` or `disk.usage` |
| Label | For metrics that have several series (mount points, network interfaces, disks, CPU cores). Empty means the total or unlabelled series. `*` evaluates every label separately |
| Operator | `>` or `<`. For `anomaly` rules: `>` watches for unusually high values, `<` for unusually low ones; `direction_both` watches both |
| Threshold | The value that triggers the alert. For `offline` rules it is the number of seconds without a report; for `probe` rules it is the number of consecutive failures; for `anomaly` rules it is the sensitivity, 1 to 10 standard deviations (default 3) |
| Recovery threshold | The value the metric must cross before the alert resolves. Empty means the alert resolves as soon as the threshold is no longer crossed. `anomaly` rules have none: they recover at the sensitivity minus 1, or at half the sensitivity when it is below 2 |
| Duration | How many seconds the condition must hold before the alert fires |
| Severity | `info`, `warning` or `critical` |
| Repeat | Seconds between reminders while the alert stays active. `0` sends one notification only. The default rules use 1800 |
| Channels | Which channels receive this rule's notifications. Empty means all enabled channels |
| Escalate after | `escalate_after_sec`: seconds an alert may stay firing without acknowledgement before it is escalated, 0 to 604800 (7 days). `0`, the default, never escalates. See [Escalation](#escalation) |
| Escalation channels | `escalate_channel_ids`: the channels that receive the escalation, at most 20. Empty means all enabled channels |
| Enabled | Disabled rules are not evaluated |

### Which rule applies

For each device and each combination of kind and metric, the rules at the most specific level take over completely: a `device` rule wins over a `group` rule, which wins over a `global` rule. To use a different CPU threshold on one machine, create a `device` rule for `cpu.usage` on that machine; the global rule then no longer applies to it. Because the kind is part of the combination, a `metric` rule and an `anomaly` rule on the same metric do not replace each other: both are evaluated.

Several rules at the same level are all evaluated, for example a `warning` rule at 80 and a `critical` rule at 95 on the same metric.

Deleting a device also deletes the rules whose scope is that device (`scope_type` `device`), so a device added later that happens to get the same id does not inherit them.

### Default rules

A fresh installation starts with these global rules. You can edit, disable or delete them; deleted defaults do not come back after a restart. The names below are the English ones; see [Names of the default rules](#default-rule-names).

| Rule | Condition | Duration | Severity |
|---|---|---|---|
| Device offline | No report for more than 90 seconds | none | critical |
| High CPU usage | `cpu.usage` > 90, recovers below 80 | 300 seconds | warning |
| High memory usage | `mem.usage` > 90, recovers below 85 | 300 seconds | warning |
| Disk almost full | `disk.usage` > 90 on any mount point, recovers below 88 | 60 seconds | warning |
| Probe failed | 3 consecutive failures | none | the probe's own severity |

Version 0.3 adds seven more global rules, on new installations and once when an existing hub is upgraded. A metric that already has a global rule of yours is skipped, and a rule you edit or delete stays that way: the hub never adds them again.

| Rule | Condition | Duration | Severity |
|---|---|---|---|
| Traffic quota above 80% | `traffic.quota_pct` > 80 | none | warning |
| Traffic quota above 95% | `traffic.quota_pct` > 95 | none | critical |
| Service expires within 7 days | `traffic.days_left` < 7 | none | warning |
| Disk SMART health failed | `smart.health` < 1 on any disk | none | critical |
| Storage pool degraded | `pool.health` > 0 on any pool | none | critical |
| Failed system services | `svc.failed` > 0 | 300 seconds | warning |
| Temperature high | `temp.celsius` > 85 on any sensor, recovers below 80 | 300 seconds | warning |

All of them repeat every 1800 seconds. The two quota rules are at the same level, so at 96% both are firing. `traffic.days_left` turns negative once the service has expired, so the expiry reminder keeps repeating every 30 minutes until you change the plan's expiry date or the rule. The `traffic.*` metrics exist only for devices with a [traffic plan](#traffic-ledger), and the other four only where the agent collects them, so the new rules stay quiet on the other devices.

Version 0.8 adds three global rules for containers, in the same way: on new installations, and once when an existing hub is upgraded.

| Rule | Condition | Duration | Severity |
|---|---|---|---|
| Container crashed | `container.crashed` > 0 on any container | 60 seconds | critical |
| Container restarting repeatedly | `container.restarts_recent` > 2 on any container (3 or more restarts in 10 minutes) | none | warning |
| Container unhealthy | `container.health` < 1 on any container | 60 seconds | warning |

They repeat every 1800 seconds too and resolve as soon as the threshold is no longer crossed. The agent's `containers` collector computes the three metrics every 10 seconds, with the container name as the label, so each container alerts on its own (see [Collectors](/reference/agent-config#collectors)):

- `container.crashed` is 1 when a container that is not running, restarting or paused ended its last run abnormally: it was killed for running out of memory, or it exited with a code other than `0`, `137` and `143`. Those three are a normal end, `docker stop` (SIGTERM) and `docker kill` or a stop that timed out (SIGKILL), so a container you stop yourself does not alert. An end counts only if it was at most 24 hours before the agent started, or later, by the finish time Docker records: a container that ended abnormally longer before is 0, so upgrading or restarting the agent does not alert for containers that died long before. A container that crashes while the agent runs keeps alerting while it stays down, but only until the agent restarts: if the agent restarts more than 24 hours after the crash (an upgrade or a reboot), the crash no longer counts and the alert resolves, with a resolved notification, although the container is still down. A container that never started is 0, and so is one that its restart policy is restarting. An application that exits with another code when it is stopped (some return `1` on SIGTERM) does alert; edit the rule or create a more specific one for that machine (see [Which rule applies](#which-rule-applies)).
- `container.restarts_recent` is how often the container's restart count went up in the last 10 minutes. Docker raises that count when the restart policy restarts the container, not on `docker restart`. The agent keeps the counts in memory, so after the agent itself restarts it counts from 0 again (and a firing "Container restarting repeatedly" alert recovers). A container created in the last 10 minutes is counted from its creation, so a fast crash loop that restarts it before the agent first sees it still counts.
- `container.health` is 1 while a running container's health check passes and 0 while it fails. A running container without a health check, or whose check is still `starting`, has no value. A container that has a health check but is not running (stopped or paused) is 1: Docker marks the check of a stopped container as unhealthy, which is no failure. So stopping a container resolves its health alert and raises no new one; a container that stopped abnormally alerts through `container.crashed` instead.

When a container is removed (`docker rm`) while one of its alerts is firing, its metrics stop and the alert has **no data**: it neither fires nor resolves, also not after 24 hours (see [How an alert moves through its states](#how-an-alert-moves-through-its-states)). It keeps reminding until you acknowledge it, so acknowledge a container's alert when you remove the container. Agents older than 0.8 do not send the three metrics, so the rules stay quiet for them. Anomaly rules cannot use them (see [Anomaly rules](#anomaly-rules)).

**Not verified** with real containers: the collector and the rules are tested against a fake Docker API only. The steps for a real Docker host are in [docs/verification/p6-containers.md](https://github.com/tsix2019/omniviewplus/blob/main/docs/verification/p6-containers.md) (in Chinese).

### Names of the default rules {#default-rule-names}

The default rules are named in the language chosen in the setup wizard when the first administrator was created: English or Simplified Chinese (on a Chinese hub, for example, `High CPU usage` is called `CPU 使用率过高`). The hub records that language once, as `install.locale`; on a hub upgraded to v0.4 it takes the language of the administrator with the lowest id. It never changes afterwards, also not when that administrator changes their own language.

Default rules that existed before the language was known are renamed once. Only a global rule that still has exactly the default name, kind, metric, label, operator and threshold is renamed; changes to its severity, recovery threshold, duration, repeat interval, channels or enabled state do not count, so such a rule is renamed too, while a rule whose name or threshold you changed keeps its name. Rule names need not be unique, so a renamed default can end up with the same name as a rule of your own. Default rules added later, such as the v0.3 or v0.8 rules on an upgraded hub, are created in that language directly.

### Anomaly rules {#anomaly-rules}

From v0.7 a rule can also alert when a value is unusual for the time of the week, instead of when it crosses a fixed threshold. Such a rule has the kind `anomaly`. No anomaly rule exists by default; create one under **Settings → Alert rules** with the kind **Anomaly detection**, or through the REST API (`POST /api/v1/rules`, operator role).

**The baseline.** The hub learns what is usual from the series itself: its hourly averages at the same hour of the same weekday, and the hour before and after it, in each of the past 4 weeks, so at most 12 values. From them it takes the mean and the standard deviation. The hours are UTC hours, so where daylight saving time applies, the local hour moves by one at a clock change; the neighbouring hours soften this. The baseline is computed once an hour and kept in memory; nothing new is stored.

- A series needs at least 6 of these values before it is judged. One week gives at most 3, so a new series, or a new rule on a series without history, raises no alert for **about two weeks of hourly data**. Gaps in the history (a device that was off) make this longer.
- The hourly averages must be kept long enough. The baseline reaches 4 weeks back, and a series is judged only once it has hourly averages from 2 weeks + 1 hour back (about `337h`). With [`retention.h1`](/reference/hub-config#storage-and-retention) shorter than 15 days (`360h`), anomaly rules may never be judged: 15 days leaves a margin over those 2 weeks + 1 hour. The hub accepts such a value, because small devices may need it, but logs a warning at startup.
- The value that is judged is the mean of the last five complete minutes.
- **Sensitivity** (the `threshold`, 1 to 10, default 3) says how many standard deviations count as unusual. The alert goes to pending when the value is outside mean ± sensitivity × σ, fires once that has held for the rule's duration (`duration_sec`, at least 60 seconds, default 900), and recovers once the value is back within mean ± (sensitivity − 1) × σ. Below sensitivity 2 the recovery band is mean ± (sensitivity ÷ 2) × σ instead, so at sensitivity 1 it is mean ± 0.5 × σ and the alert can still recover. Between the two bands nothing changes. A lower sensitivity alerts more often.
- **Direction**: `op` `>` watches the high side only, `op` `<` the low side only, and `direction_both` `true` both sides. In the panel this is the **Direction** field (unusually high only, unusually low only, both directions).
- `recover_threshold` is not used and is stored empty. Label, scope, severity, repeat, channels, escalation, silences and acknowledgement work as for metric rules.
- With fewer than 6 values or no recent minute data, the series is not judged and its alert keeps its state: it neither fires nor resolves, as with **no data** for metric rules.

**The noise floor.** A series that is almost flat (idle load, an unused disk) has a standard deviation close to 0, and every tiny change would be unusual. So σ is never taken below 5% of the mean, nor below a floor that depends on the unit of the metric:

| Unit | Floor (σ at least) | Smallest unusual change at sensitivity 3 | Metrics |
|---|---|---|---|
| Percent | 2 points | 6 points | `cpu.usage`, `cpu.core.usage`, `mem.usage`, `disk.usage`, `diskio.busy`, `gpu.usage`, `container.cpu`, `wan.loss_pct`, `traffic.quota_pct` |
| Bytes | 64 MiB | 192 MiB | `mem.used`, `mem.total`, `swap.used`, `swap.total`, `disk.used`, `disk.total`, `gpu.mem_used`, `gpu.mem_total`, `pool.used`, `pool.total`, `container.mem`, `container.mem_limit` |
| Bytes per second | 128 KiB/s | 384 KiB/s (about 3 Mbit/s) | `diskio.read_bps`, `diskio.write_bps`, `net.rx_bps`, `net.tx_bps`, `container.rx_bps`, `container.tx_bps` |
| Load average | 0.5 | 1.5 | `load.1`, `load.5`, `load.15` |
| Count | 1 | 3 | `svc.failed`, `pkg.updates`, `smart.pending`, `conntrack.count`, `conntrack.max`, `wifi.clients`, `dhcp.leases` |
| Milliseconds | 5 ms | 15 ms | `wan.latency_ms` |
| °C | 2 °C | 6 °C | `temp.celsius`, `gpu.temp`, `smart.temp` |
| Watts | 5 W | 15 W | `gpu.power` |
| RPM | 100 rpm | 300 rpm | `fan.rpm` |
| Any other metric | 1 | 3 | metrics not in the hub's catalog |

The floors are deliberately coarse: anomaly rules are for real changes of behaviour, and small fixed limits are what metric rules are for. On small devices the byte floor can be larger than the whole range of the value: on a router with 128 MiB of memory, an anomaly rule on `mem.used` never fires. Use the percent metric (`mem.usage`, `disk.usage`) there.

**Metrics that cannot be judged.** The API refuses an anomaly rule with `400` `bad_request`, and the panel shows a field error, for metrics whose weekly baseline means nothing:

- states: `wan.up`, `wan.mwan3_online`, `smart.health`, `pool.health`, `container.state`, `container.crashed`, `container.health`;
- values that only grow or count down: `uptime`, `net.rx_total`, `net.tx_total`, `smart.power_on_hours`, `smart.reallocated`, `smart.media_errors`, `smart.wear_pct`, `container.restarts`, `traffic.used`, `traffic.days_left`;
- counts of recent events, which are 0 almost always: `container.restarts_recent`.

Use a metric rule for them. The panel's metric list is the same short list as for metric rules; other metrics can be watched through the API. Per-client router metrics (`client.*`) are refused for every kind of rule (see [Per-client traffic](/guide/router-clients#what-is-protected)).

**What an alert says.** An anomaly alert names the value, the expected range and the mean, for example `cpu.usage = 71.3 (baseline mean 42, expected 31.51 to 52.49, sensitivity 3)` in notifications. In the API its `facts` carry `sensitivity`, `mean`, `lo` and `hi` (rounded to two decimals) and `direction_both` when it is set, besides the metric, label, operator and duration; the **Alerts** page and the phone app phrase them in your language (see [Alert text and language](#alert-text)).

**Not verified.** The baseline, the bands, the noise floors and the refusals are covered by automated tests. Not checked: anomaly rules on a real week or more of data, a small router's `mem.used`, the rule dialog in a browser, anomaly alerts in the phone app on a phone, and the first week after a daylight saving change. The checklist is [docs/verification/p5-anomaly.md](https://github.com/tsix2019/omniviewplus/blob/main/docs/verification/p5-anomaly.md) (in Chinese).

## How an alert moves through its states

Every combination of rule, device and label has its own state: **ok → pending → firing → ok**.

- **Metric rules** read the latest value of the metric. Crossing the threshold puts the alert in *pending*; when the condition has held for the rule's duration it becomes *firing*. A rule with no duration fires at once. If the condition stops before the duration is over, the alert goes back to ok. A firing alert resolves once the value has crossed the recovery threshold. Keeping the two thresholds apart stops an alert from firing and resolving over and over when a value hovers around the limit.
- If the latest value is older than three times the metric's update interval, the metric counts as having **no data**: the alert neither fires nor resolves. The update interval is the report interval, or longer for metrics the agent collects less often: 30 minutes for `smart.*`, 5 minutes for `pool.*` and `svc.*`, 6 hours for `pkg.*`, 1 minute for `traffic.*`, and at least 10 seconds for `container.*`, so with a 5-second report interval a container metric has no data after 30 seconds, not 15. With the default 30-second report interval, `cpu.usage` has no data after 90 seconds and `smart.health` after 90 minutes.
- **Offline rules** fire when a device has not reported for longer than the threshold (90 seconds by default). The hub never uses less than three report intervals, so with a 60-second `report_interval` a device counts as offline after 180 seconds at the earliest. A device that has never connected does not trigger it. For the first 120 seconds after the hub starts, no device is declared offline, so agents have time to reconnect.
- **Probe rules** fire after the configured number of consecutive failures (3 by default) and resolve on the first success. Disabled probes are not evaluated.
- **Anomaly rules** compare the mean of the last five minutes with the series' weekly baseline; see [Anomaly rules](#anomaly-rules).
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

In the panel both kinds are on **Settings → Silences**. The upper table lists one-shot silences, and **New silence** creates one for all devices, a group or a device. The **Maintenance windows** card lists the recurring ones, and **Add window** creates one for all devices, a group, a device or a probe: daily or on chosen weekdays, a start time read in the time zone chosen in the form, a length in minutes, and optional valid-from and valid-until times in your browser's time zone. Each window shows **In window** or **Waiting**; the page reloads the list every minute. Through the REST API both kinds are created with `POST /api/v1/silences` (operator role).

### Escalation

A rule with `escalate_after_sec` above 0 escalates its alerts: when an alert has been firing for that many seconds and nobody has acknowledged it, the hub sends one extra message, with the event `escalated`, to the rule's escalation channels (`escalate_channel_ids`; empty means all enabled channels, and each channel's minimum severity still applies).

- Only alerts that are still firing, not acknowledged and not silenced are escalated. An alert inside a silence is escalated when the silence ends, if it is still firing and unacknowledged by then.
- Each alert is escalated at most once, also across restarts of the hub. If it resolves and fires again, the new alert can be escalated again.
- Alerts of a rule that has been disabled or deleted are not escalated. Probe alerts follow the probe rule the engine fired them with.
- Deleting a channel removes it from every escalation list. If it was the only escalation channel of a rule, the list becomes empty, which means **all** enabled channels: check such rules after deleting a channel.
- When `OVP_PUBLIC_URL` is set, the message links to the **Alerts** page (`/alerts`), or to the probes page for probes the hub runs itself.
- If a rule's stored channel list cannot be read (a damaged database), the rule does not escalate at all and the hub logs an error, rather than send to every channel.

The panel's rule dialog has an **Escalation** section: turn on **Escalate when an alert is not acknowledged**, set the delay in minutes (1 to 10080) and choose the channels; choosing none sends to every enabled channel. The dialog sends the escalation fields only when you change them. A delay set through the API that is not a whole number of minutes is shown in seconds, and is stored in whole minutes once you change it. The **Alerts** page marks an escalated alert **Escalated**. Escalation sends no live update, so the mark appears after the page next reloads its alerts.

Through the REST API (`POST /api/v1/rules`, `PUT /api/v1/rules/{id}`, operator role), a `PUT` that leaves out `escalate_after_sec` or `escalate_channel_ids`, or sends them as `null`, keeps the stored values, so saving a rule without touching its escalation never clears it. A `POST` without them creates a rule that does not escalate. In the API, an alert that was escalated carries the time in `escalated_at`.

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

So far `icmp`, `dns` and `domain` probes have been tested only in containers on a development network whose DNS proxy got in the way, not on ordinary networks, and the `domain` lookup could not be checked there at all. `icmp` and `container` probes have not yet been verified with an agent installed as a service (systemd on a physical Linux machine, or a Windows service). Reports are welcome.

In the panel, the **Probes** page (`/probes`, in the side navigation) lists every probe, those of the agents and those the hub runs, with their status, last value and last check; it can filter by where a probe runs, by kind and by name or target, and reloads the list every 30 seconds. **Details** shows a probe's last 6 hours and the detail of its newest failure, such as `probe_write is off` or an allowlist block. Operators create, edit and delete probes there with a wizard: first where the probe runs (the hub or a device) and its kind, then its settings, including the JSON condition, the DNS record type, the days for `tls` and `domain`, and the steps of a `multistep` probe. Kinds the chosen agent cannot run are shown but cannot be picked, with the reason (an agent upgrade, or a missing permission for `icmp` and `container`). A `push` probe shows its heartbeat URL once, right after it is created. The **Probes** section of a device page lists that device's probes and opens the same wizard. Through the [REST API](/api/), probes are created with `POST /api/v1/devices/{id}/probes` for an agent and `POST /api/v1/probes` for the hub (both need the operator role); `GET /api/v1/probes?runner=hub|agent|all` lists them.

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

Probes run by the hub belong to no device or group, so only `global` probe rules apply to them, and only `global` and `probe` silences cover them. Their alerts carry `device_id` 0 and name the device `hub`. They send no live updates to the panel: the **Probes** page reloads the list every 30 seconds, and scripts reload `GET /api/v1/probes`.

## Traffic ledger

For servers with a traffic allowance, such as a VPS plan, the hub can count a device's traffic per billing cycle. Give the device a plan: the hub then adds up the byte counters the agent reports (`net.rx_total` and `net.tx_total`) for the plan's interface, and writes `traffic.*` metrics that can be charted and alerted on like any other metric.

In the panel, the **Traffic** tab of a device page (under **Hardware and containers**) shows the current cycle as a ring of used against quota, with received, sent, days left and the expiry, and the last 12 cycles as bars. Operators set up, edit and delete the plan there, calibrate the usage and start a new cycle. The tab is there for every device, whatever its agent version, because the hub does the counting.

Through the REST API, reading needs the viewer role, and changes need the operator role and are written to the audit log:

| Request | What it does |
|---|---|
| `GET /api/v1/devices/{id}/traffic` | The plan and the usage of the current cycle. Without a plan the answer is `{"configured": false}` |
| `PUT /api/v1/devices/{id}/traffic` | Creates or replaces the plan |
| `DELETE /api/v1/devices/{id}/traffic` | Deletes the plan and every recorded cycle |
| `POST /api/v1/devices/{id}/traffic/calibrate` | Sets the usage of the current cycle to the figure your provider shows |
| `POST /api/v1/devices/{id}/traffic/reset` | Starts a new cycle now (`manual` and `days` plans) |
| `GET /api/v1/devices/{id}/traffic/history` | The billing cycles, newest first |

### The plan

| Field | Meaning |
|---|---|
| `iface` | The interface to count, for example `eth0`. It must be written exactly as the agent names it, which is the label of the device's `net.rx_total` series; a name that matches no interface counts nothing. Empty, the default, counts the total of all interfaces except virtual ones (loopback, Docker and other container interfaces and the like) |
| `cycle_kind` | `monthly`, `days` or `manual` |
| `cycle_day` | `monthly`: the day of the month a cycle starts on, 1 to 31 (default 1) |
| `cycle_days` | `days`: the length of a cycle, 1 to 366 days (default 30) |
| `anchor_at` | Unix milliseconds, not in the future. For `days` the start of the first cycle, for `manual` the start of the current one. Left out, a plan that keeps its `cycle_kind` keeps its anchor; otherwise the anchor is the current time |
| `tz` | The IANA time zone of `monthly` cycle boundaries, such as `Asia/Shanghai` (default `UTC`; `Local` is not accepted) |
| `quota_bytes` | The allowance in bytes, at most 2^53; `0` (default) means no quota |
| `direction` | Which traffic counts: `both` (received plus sent, the default), `rx` (received), `tx` (sent) or `max` (the larger of the two) |
| `expires_at` | Optional: Unix milliseconds when the service expires |
| `price` | Optional note, such as `$5/mo`, at most 64 bytes |

A `PUT` replaces the whole plan: fields you leave out take their defaults. After a change of `iface` the next report only sets the starting point and is not counted.

### Billing cycles

- `monthly`: a cycle starts at 00:00 in `tz` on `cycle_day`. In shorter months it starts on the last day instead, so `cycle_day` 31 starts on 30 April and on 28 or 29 February. Where a daylight-saving change skips midnight on that day, the cycle starts an hour early, at 23:00 the evening before; it still counts as that month's cycle. The cycle ends where the next one starts.
- `days`: cycles of exactly `cycle_days` × 24 hours from `anchor_at`, unaffected by `tz` and daylight saving.
- `manual`: one cycle from `anchor_at` until you reset it.
- **Reset** works for `manual` and `days` plans: the anchor becomes the current time and a new cycle starts at zero. A `monthly` plan answers `409` `conflict`, as its cycles follow the calendar; use calibration to correct its usage.

### How traffic is counted

- The first report after a plan is created only sets the starting point: the hub cannot know how much of the counter belongs to the current cycle.
- Every later report adds the growth of the counters. When a counter goes down, the agent has restarted (its counters start at zero), and the new value is counted. So a restarted agent neither resets the usage nor adds its whole history again. Traffic in the last seconds before an agent stops is not counted.
- A report that arrives after a cycle boundary counts in the new cycle, even when it was buffered and is stamped a little earlier: usage never moves back into a closed cycle.
- A report that has arrived but is not yet written when you reset, calibrate or change the plan is counted under the old state: in the cycle that ends, or as part of the figure you calibrate to.
- Reports stamped before the plan's anchor are not counted; they only move the starting point. If the hub's clock is stepped back by some amount Δ (by NTP, for example) after a plan was created or reset, up to Δ worth of traffic is not counted.
- Within a cycle each direction stops growing at 2^60 bytes.

### Calibration

Send `{"used_bytes": n}` with the usage your provider shows for the current cycle, counted the way the plan's `direction` counts it (at most 2^53). The hub stores the difference to its own measurement as an adjustment, so the usage of the current cycle becomes exactly `n`; traffic measured afterwards is added on top. With `both` the adjustment is split between received and sent traffic in proportion to what was measured, with `max` both directions are scaled by the same factor, and with `rx` or `tx` only that direction changes. The adjustments appear as `adj_rx_bytes` and `adj_tx_bytes` and may be negative.

### History

`GET /api/v1/devices/{id}/traffic/history` lists the cycles newest first. The first item of the first page is always the current cycle, with zero usage if nothing has been counted in it yet. `limit` is 1 to 200 (default 50); a larger value is refused with `400` `bad_request`. Pass `next_cursor` as `cursor` to get the next page; it is `null` on the last page.

### Traffic metrics

For every device whose plan has a quota or an expiry date, the hub writes these metrics every minute, or every report interval when that is shorter:

| Metric | Value | Written when |
|---|---|---|
| `traffic.used` | Bytes used in the current cycle | the plan has a quota or an expiry date |
| `traffic.quota_pct` | `used_bytes` / `quota_bytes` × 100; above 100 when the quota is exceeded | the plan has a quota |
| `traffic.days_left` | Days until `expires_at`, with fractions; negative once expired | the plan has an expiry date |

The default rules above alert on them. They are stored like every other metric and expire with the normal retention; deleting a plan does not delete them.

## Notification channels

Every channel has a name, a type, an enabled switch, a **minimum severity** and a **merge period** (see [Merging notifications](#digests)). Messages below the minimum severity are not sent to that channel, which is how you route only critical alerts to a noisy channel.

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
| `discord` | Discord webhook | `webhook` |
| `slack` | Slack incoming webhook | `webhook` |
| `gotify` | Gotify | `server`; `token` (application token); `priority` (optional, 0 to 10) |
| `serverchan` | Server酱 (ServerChan) | `sendkey` |
| `pushplus` | PushPlus | `token`; `topic` (optional) |
| `app` | OmniViewPlus phone app, through a push relay | `user_ids` (optional, empty means every user); `relay` (optional, administrators only) |

Notes on the newer types:

- `discord`: the webhook address from the channel's **Integrations → Webhooks**, `https://discord.com/api/webhooks/<id>/<token>`. Use it as it is: an address that ends in `/`, or Discord's Slack- and GitHub-compatible forms ending in `/slack` or `/github` (also when written with percent escapes such as `/sl%61ck`), is refused, because the token must be the last part of the address to be masked. Messages are embeds whose colour follows the severity (red critical, amber warning, blue info, green resolved), and they never mention anyone.
- `slack`: the incoming-webhook address, `https://hooks.slack.com/services/<T…>/<B…>/<secret>`; it may not end in `/` either. The title is bold and the panel link is clickable.
- `gotify`: `server` is your Gotify server, which may include a path prefix; messages go to `<server>/message`, with the application token in the `X-Gotify-Key` header. Without `priority` it follows the severity: 8 for critical, 5 for warning, 2 otherwise and for resolved messages.
- `serverchan`: the SendKey decides the service. A Server酱 Turbo key (`SCT…`) sends to `sctapi.ftqq.com`; a Server酱³ key (`sctp<uid>t…`) sends to `<uid>.push.ft07.com`. Keys may only contain letters, digits, `-` and `_`. The title is cut to 32 characters and repeated in full in the message body.
- `pushplus`: `token` is your PushPlus token. `topic` (optional, at most 64 characters) is a group code: without it the message goes to the token's owner only. Messages are sent as plain text.

The request formats of these five types follow each service's documentation and are covered by tests against simulated services. They have not yet been verified against real Discord, Slack, Gotify, Server酱 or PushPlus accounts; use **Send test** after setting one up.

The `app` type sends alerts as push notifications to the OmniViewPlus phone app of the users in `user_ids` (every user when it is empty), through a push relay ([`deploy/RELAY.md`](https://github.com/tsix2019/omniviewplus/blob/main/deploy/RELAY.md)). `relay` is the relay's base address, `http(s)://host[:port][/path]` without user info, query or fragment, and only an administrator may set it. Left empty, the hub uses its built-in relay, and v0.6.0 has none: the project does not run a public relay, so without a `relay` the channel cannot be saved (`push relay is not configured`). Use ntfy, Bark or another channel instead, or run your own relay as that guide describes. The `app` channel and the relay have only been tested against simulated APNs and FCM services; real delivery is not verified. How the app registers for push, and what a push contains, is in [Mobile app](/guide/mobile-app#push-notifications). [Periodic reports](/guide/reports) are never sent to `app` channels.

### Webhook request body

A `webhook` channel sends a `POST` request with `Content-Type: application/json; charset=utf-8` and a body like this:

```json
{"event":"fired","severity":"critical","title":"Device offline: web-1","body":"No report for 95s (threshold 90s)","device":"web-1","url":"https://mon.example.com/devices/12","at":1800000000000}
```

`event` is `fired`, `resolved`, `repeat`, `escalated`, `test`, `security`, from v0.7 `report` or, from v0.8, `digest` (later versions may add values; ignore the ones you do not know). A `digest` carries the highest severity among the alerts it merges, its `title` and `body` are described in [Merging notifications](#digests), its `device` is empty and, when `OVP_PUBLIC_URL` is set, its `url` links to the **Alerts** page. `severity` is `info`, `warning` or `critical`; a `report` is always `info`, its `title` is the report's title, its `body` the five-line summary and its `url` the link to the report in the panel (see [Reports](/guide/reports)); the HTML version is sent to email channels only. `device` and `url` can be empty. `at` is the time in Unix milliseconds.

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
| Escalated | An alert has been firing unacknowledged for longer than its rule's `escalate_after_sec` (see [Escalation](#escalation)); sent once, to the rule's escalation channels |
| Test | You clicked **Send test** |
| Security | A login was locked after repeated failures, or an administrator's password was reset. Sent to all enabled channels, whatever their minimum severity |
| Report | A weekly or monthly [report](/guide/reports) is due, or an operator chose **Send now**. Sent to the report's channels, whatever their minimum severity, but never to `app` channels |
| Digest | A channel's merge period has passed since the first alert it merged (see [Merging notifications](#digests)) |

Messages contain a link to the device page when `OVP_PUBLIC_URL` is set; escalation messages link to the **Alerts** page instead, or to the probes page for probes the hub runs itself.

### Alert text and language {#alert-text}

The **Alerts** page writes the description of each alert in your own language, from the alert's structured facts: the metric, label, operator, threshold and duration of a metric rule, how long an offline device has been silent, the probe kind, target and number of failures in a row, and for [anomaly rules](#anomaly-rules) the value, the expected range, the baseline mean and the sensitivity. Alerts that fired before v0.4 have no facts and show the hub's own text instead. Through the REST API the facts are the `facts` field of an alert (`null` for those older alerts); the metric, label and probe target in it come from users or agents, so show them as plain text.

The phone app shows anomaly alerts from v0.7, phrased the same way. Older versions of the app leave alerts of the kind `anomaly` out of their alert lists; push notifications, whose text comes from the hub, are not affected. The app's behaviour has only been checked with automated tests, not on a phone (**not verified**).

Everything else uses the hub's text, which is English: the messages sent to notification channels, and the alert entries of the [Attention](/guide/attention) page (their `detail`). Digests and rate-limit summaries are the exception: they are written in the language chosen when the hub was set up (see [Merging notifications](#digests)). The rule name in a message title is the rule's name as stored, so default rules appear in the language of the hub (see [Names of the default rules](#default-rule-names)).

### Merging notifications (digests) {#digests}

Each channel has a **merge period** (`digest_sec`): off (`0`, the default), 1, 5, 15 or 30 minutes (`60`, `300`, `900`, `1800`). Set it with **Merge notifications** in the channel form or with `PUT /api/v1/channels/{id}`; it takes the same role as editing the channel, and any other value is refused with HTTP 400.

When a period is set:

- Notifications of alerts below critical (fired, resolved, repeat and escalated) are not sent at once. The first one opens a digest; when the period has passed since then, the channel gets one message with all of them, and the next alert opens a new digest.
- Critical alerts are still sent at once and on their own, and so are their recovery and escalation messages. Security events, reports and test messages are never merged.
- The digest's title is `N alerts in the last M minutes` (`最近 M 分钟内 N 条告警` on a Chinese hub). Its body has one line per alert, oldest first: severity, title, device, `firing` or `resolved`, and the time as `HH:MM` in the hub's time zone. It lists at most 20 alerts and counts the rest as `and K more`. Its severity is the highest among the merged alerts, and with `OVP_PUBLIC_URL` set it links to the **Alerts** page.
- Digests are written in the language chosen when the hub was set up (`install.locale`): Chinese for `zh-CN`, English otherwise. Pushes to the phone app (`app` channels) keep their generic text in each user's own language; a digest is one push.
- Channels show a digest like a fired alert, tagged `[DIGEST]` (`[摘要]` on a Chinese hub). Webhooks receive it with the `event` `digest`.
- A digest takes one of the channel's 20 messages per minute; when the minute is full it waits for the next one. It is retried like any message. If every attempt fails, the failure is written to the audit log (`notify.failed`) and the digest is not sent to other channels. Alerts merged into a digest never cause that fallback either.
- Deleting a channel discards its open digest at once: nothing is sent, and one `notify.failed` entry is written to the audit log. Other messages still waiting for that channel fail at once too, with the usual audit entry and fallback. A channel created later never receives any of them, even if it gets the same id.
- Changing or turning off the period does not move a digest that is already open: it is sent at its original time, and the new period applies from the next digest.
- When the hub stops normally it sends every open digest at once (one attempt each, at most 5 seconds in all, so that it still exits within Docker's default 10-second stop timeout). Other notifications that are still being sent or waiting to retry at that moment are dropped: they are not written to the audit log and not sent to other channels (as before v0.8). If the hub crashes or is killed, open digests are lost.

**Not verified** with real notification services: digests are tested with simulated channels and test servers only, and the channel form has not been checked in a browser.

### Delivery

- Each channel has its own queue, so a slow channel does not hold up the others.
- A send times out after 10 seconds and is retried 3 times, after 2, 8 and 30 seconds.
- A channel sends at most 20 messages per minute. Anything beyond that is merged into one summary message at the start of the next minute; it lists the titles of up to 20 merged alerts and is written in the hub's language, like a [digest](#digests). Security events are summarised in a message of their own, so they do not get lost in "more alerts".
- If a message fails on all of the channels it was meant for, it is sent once to each of the other enabled channels whose minimum severity it meets, and the failure is written to the audit log.
- Reports are the exception to the last two rules: a report is never merged into a summary but waits for the next minute (at most 50 reports per channel; beyond that it fails and is written to the audit log), and a report that fails is not sent to other channels. Queued and waiting messages are kept in memory only, so they are lost when the hub stops; open digests are the exception when it stops normally (see [Merging notifications](#digests)).
- Redirects are never followed, so a channel address must be the final one. When a service reports an error, the error shown under **Send test** carries only its status and a short message the service (or the mail server) returned, cleaned of control characters and with the channel's secrets removed, never the raw response. This holds for every channel type.

### Secrets

Channel settings are encrypted with the hub's master key before they are stored. The panel and the API never show secrets again after saving: secret fields (`secret`, `password`, `key`, `bot_token`, `token`, `sendkey`) are displayed as `********`, and in webhook and server addresses the credentials, the query string and the last path segment are masked the same way. For Discord and Slack the last path segment is the token, so `https://discord.com/api/webhooks/42/********` is how a saved Discord webhook looks. The ntfy `topic`, the PushPlus `topic` and the `app` channel's `relay` are not masked, so never put credentials in them. Saving a form with the mask left in place keeps the stored value. If you change where a channel sends to (the address, host, port or user name), you have to enter its secret again.
