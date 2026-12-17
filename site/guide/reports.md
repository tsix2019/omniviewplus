# Periodic reports

From v0.7 the hub can send a weekly or monthly summary of your devices to your notification channels: availability, alerts, CPU, memory and disk usage, disks that are filling up, expiring certificates and domains, and traffic. Email channels receive the full report; chat channels receive a short summary with a link to the report in the panel.

In the panel, reports are under **Settings → Reports** (`/settings/reports`). Operators and administrators can see and manage them; viewers cannot. Through the [REST API](/api/) the routes are listed [below](#rest-api).

## What a report contains

A report always covers the last **complete** period: a calendar week from Monday 00:00 to the next Monday 00:00, or a calendar month, in the report's time zone.

| Section | Content |
|---|---|
| Summary | The number of devices in the scope, the lowest availability (or that every device was available all the time), the number of alerts by severity, the number of disks predicted to be full within 14 days and the number of certificates and domains expiring within 30 days. These five lines are what chat channels receive |
| Availability | Every device in the scope, lowest first, in percent with two decimals. A device that has never connected, or that did not exist during the period, has no row |
| Alerts | Alerts that fired during the period, by severity, and the 5 devices with the most alerts. Alerts of probes the hub runs itself count in the `global` scope only |
| CPU, memory and disk | Per device the average and the peak of `cpu.usage`, `mem.usage` and `disk.usage` (the fullest mount point), and the change of the average against the previous period, in percentage points |
| Disks filling up | Disks predicted to be full within 14 days of the period end, as the [Needs attention](/guide/attention) page predicts them |
| Expiring | TLS certificates and domains with less than 30 days left, from the `tls` and `domain` probes. Probes the hub runs itself appear in the `global` scope only |
| Traffic | Devices with a [traffic plan](/guide/alerts#traffic-ledger): the current billing cycle, the usage and the share of the quota |

**The numbers are the panel's numbers.** Availability is computed like the [status pages](/guide/status-pages) and rounded down to two decimals, so 96.428…% shows as 96.42%. The averages and peaks are those of the device page's charts for the same time range, and the alerts those of the **Alerts** page. Some parts are read when the report is generated, not at the end of the period: which devices exist, the days left of certificates and domains, and the traffic cycle.

## Schedule

| Field | Meaning |
|---|---|
| `period` | `weekly` or `monthly` |
| `send_weekday` | Weekly reports: the day they are sent, 1 (Monday) to 7 (Sunday). Default 1 |
| `send_day` | Monthly reports: the day of the month they are sent, 1 to 28. Default 1 |
| `send_minute` | The time of day, in minutes after midnight, 0 to 1439. Default 540 (09:00) |
| `tz` | An IANA time zone name such as `Asia/Shanghai` (default `UTC`; `Local` is not accepted). The schedule, the period boundaries and the dates in the report follow it |

- The period does not depend on the send day: a weekly report sent on a Wednesday covers the week that ended on the Monday before it, and one sent on a Sunday covers the week that ended six days earlier.
- **Daylight saving time.** A send time that falls into the hour skipped when clocks go forward is moved forward by the length of the gap, so 02:30 becomes 03:30 that day. A send time that occurs twice when clocks go back is the earlier of the two, and the report is sent once. A week that contains a clock change is 167 or 169 hours long.
- **Not before the data is final.** A report is generated at the earliest 2 hours after its period ends, and only once the hub's hourly rollup has also moved 2 hours past the period end. Until then the send is postponed and tried again every minute. In practice a report scheduled for 00:30 on the first day of the new period goes out a little after 02:00, depending on the rollup (in zones with a half-hour offset up to 30 minutes later). These 2 hours are what makes the report equal the panel: the hub recomputes the last two hours of its hourly data.
- **Catch-up.** If the hub was not running at the send time, it sends the report once when it starts again, as long as that is within 6 hours of the send time; later than that, the report of that period is skipped and the hub logs a warning. After a start, reports wait for the hub's first maintenance pass. A report postponed by the rollup for more than 6 hours is skipped too, and the log line says that the maintenance runner is the cause. The hub remembers which period it reported last, so a late send never makes it skip the next period.
- **Keep enough hourly data.** A report reads the hourly averages of its period and of the period before it, for the change of the averages. A weekly report therefore needs about 15 days of them and a monthly report about two months. With a shorter [`retention.h1`](/reference/hub-config#storage-and-retention) the change against the previous period is missing, and part of the period itself may be too. Below 15 days (`360h`) the hub logs a warning at startup.
- Disabled reports are not sent on schedule, and **Send now** refuses them.

## Scope

`scope_type` is `global` (every device), `group` (`scope_value` is the group name) or `device` (`scope_value` is the device id). Deleting a device also deletes the reports whose scope is that device, together with their history, so a device added later that gets the same id does not inherit them.

## Channels and languages

`channel_ids` lists the channels that receive the report. An empty list means every enabled channel, except `app` channels.

- `app` (phone push) channels never receive reports. A list that names only `app` channels is refused with `400`.
- The channels' minimum severity does not apply: a report is always sent, with the severity `info`.
- A report that fails on its channels is not sent to other channels, and a report is never merged into a "more alerts" summary when a channel is over its 20 messages per minute; it waits for the next minute instead. See [Delivery](/guide/alerts#delivery).
- **When the last channel goes.** Deleting a channel removes it from every report. If it was the only channel of a report, or only app channels are left (the phone app never receives reports), the report is **disabled**; a list that became empty is left empty. Choose its channels again before you enable it: enabled with an empty list, it goes to every enabled channel, and a list of app channels only is refused. The panel asks you to choose channels, or to confirm every enabled channel, before it enables a report with an empty list.

`locale` is the language of the email and of the chat summary: `en` (default) or `zh-CN`. The panel shows stored reports in your own language, whatever the report's language.

**Email** channels receive one message with two versions of the report (`multipart/alternative`): a plain-text version with the summary, and an HTML version with every section. Both are UTF-8. The subject is the report's title, for example `Weekly report: Ops (2027-02-22 – 2027-02-28)`. The HTML uses inline styles only and has no images, scripts, style sheets or other external resources, so a mail client does not need to load anything.

**Chat** channels (Feishu, WeCom, DingTalk, Telegram, Bark, ntfy, Discord, Slack, Gotify, Server酱, PushPlus) receive the title, the five summary lines, the time and the link to the report in the panel. Some of them also show `Severity: info`. `webhook` channels receive the usual JSON body with `"event":"report"` (see [Webhook request body](/guide/alerts#webhook-request-body)). The link needs `OVP_PUBLIC_URL`; without it, messages carry no link.

How the email looks in real mail clients, and how the summary looks in the chat apps, has not been checked (see [Verification status](#verification-status)).

## Send now

**Send now** (`POST /api/v1/reports/{id}/send-now`) generates the report of the last complete period right away, sends it to the report's channels and stores it in the history, replacing a stored report of the same period. It does not change the schedule: the next scheduled send still happens, and **Last scheduled send** keeps its value.

| Answer | Meaning |
|---|---|
| `200` | The report was generated and handed over for sending; the answer is the report itself |
| `409` `rolling_up` | The last period ended less than about 2 hours ago (see [Schedule](#schedule)); the latest period's data is still being rolled up. Try again later |
| `409` `report_disabled` | The report is disabled. Enable it first; choose its channels again if it lost its last channel |
| `409` `report_changed` | The report was edited while it was being generated. Try again |
| `409` `invalid_schedule` | The stored schedule cannot be used (for example a time zone the hub no longer knows). Save the report again |
| `429` `rate_limited` | The report was sent on request less than a minute ago. Each report can be sent on request once a minute |
| `404` `not_found` | No such report |

Sending now can take a few seconds when a scheduled report is being generated at the same moment; so can saving or deleting a report.

## History

The hub keeps the last 12 generated reports of each report, one per period, newest first; older ones are deleted. **History** in the panel shows them section by section, and the link in a message opens the report of that period (`/settings/reports/<id>/history?period=<period start>`). Deleting a report deletes its history.

## Delivery

- **At most once.** A scheduled report is recorded as sent just before it is handed to the channels. If the hub stops between the two, the report of that period is lost rather than sent twice.
- The channels' queues, retries and the wait for the rate limit are kept in memory only. A report not yet delivered when the hub stops is lost and not sent again; it is still in the history.
- When a channel is over its rate limit, a report waits for the next minute; at most 50 reports wait per channel, and beyond that a report fails and the failure is written to the audit log.

## REST API {#rest-api}

All routes need the operator role. An operator's API token with the `read` scope can use the two `GET` routes.

| Request | What it does |
|---|---|
| `GET /api/v1/reports` | Lists the reports |
| `POST /api/v1/reports` | Creates a report. Answers `201` |
| `PUT /api/v1/reports/{id}` | Replaces a report; `last_sent_at` and `created_at` are kept |
| `DELETE /api/v1/reports/{id}` | Deletes a report and its history. Answers `204` |
| `POST /api/v1/reports/{id}/send-now` | Sends the last complete period now (see [Send now](#send-now)) |
| `GET /api/v1/reports/{id}/history` | The stored reports, newest period first |

A report has the fields of the tables above, plus `name` (1 to 100 bytes after control characters are removed), `enabled` (default `true`), `last_sent_at` (the last scheduled send in Unix milliseconds, `null` before the first) and `created_at`. Fields left out of a `POST` or `PUT` take their defaults. Invalid input is refused with `400` `bad_request`. Creating, changing, deleting and sending now are written to the audit log as `report.create`, `report.update`, `report.delete` and `report.send_now`. The full schema is in the [REST API reference](/api/).

```sh
curl -X POST -H "Authorization: Bearer $OVP_API_TOKEN" -H "Content-Type: application/json" \
  -d '{"name":"Ops","period":"weekly","send_weekday":1,"send_minute":540,"tz":"Asia/Shanghai","scope_type":"global","channel_ids":[],"locale":"en"}' \
  https://mon.example.com/api/v1/reports
```

## Verification status

**Not verified.**

The scheduling, the time zone and daylight saving rules, the content, the rendering and the delivery are covered by automated tests, including a test that the numbers of a report equal what the panel's routes return. On 2026-12-16 a report email was sent from a local hub to [Mailpit](https://mailpit.axllent.org/) running on the same machine and checked: one `multipart/alternative` message with a plain-text and an HTML part, both UTF-8, the subject encoded for English and Chinese titles, and no external resources. Not checked: how the HTML looks in real mail clients (Gmail, Outlook, Apple Mail, QQ Mail, 163 Mail, dark modes), delivery through real mail providers, the summary in the chat apps, the panel's report pages in a browser, and a report over a real week of data. The checklist is [docs/verification/p5-reports.md](https://github.com/tsix2019/omniviewplus/blob/main/docs/verification/p5-reports.md) (in Chinese).
