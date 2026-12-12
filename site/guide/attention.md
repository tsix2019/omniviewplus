# Needs attention

The hub keeps a list of things that will need you soon: disks filling up, certificates and domains about to expire, failing disks and pools, agents that are offline or out of date, traffic quotas running out, pending package updates and alerts nobody has acknowledged.

In the panel, open **Attention** in the side navigation (`/attention`). The page groups the items by severity, can filter them by kind and links each item to where it is handled: the device page, the **Probes** page for certificates and domains checked by the hub, or the **Alerts** page for alerts. The overview shows how many items there are, with a link to the page; on a narrow screen, where the side navigation is hidden, that link is the way in. The page and the overview count share one copy of the list and fetch it again every minute while one of them is open; **Refresh** fetches it at once. The panel writes its own text from `kind` and `value`, in your language, and adds the hub's `detail` only for alerts and disk health, where it is the only account of the problem.

Scripts read the same list through the REST API: `GET /api/v1/attention` needs the viewer role, and `read`-scope API tokens may use it too. The answer is `{"items": [...], "generated_at": <ms>}`. The hub computes the list at most once every 60 seconds and gives every user the same copy; `generated_at` says when it was computed.

## Items

| Field | Meaning |
|---|---|
| `kind` | What the item is about, see the table below |
| `severity` | `critical`, `warning` or `info` |
| `device_id` | The device, or `null` for probes the hub runs itself and alerts without a device |
| `title` | The subject: the device name, `device: label` (a mount point, disk or pool), the probe name, or the alert title |
| `detail` | A short English sentence written by the hub, such as `projected to reach 100% in 9.5 days` |
| `value` | The number behind the item, or `null`: days left, minutes offline, a percentage, a count, or the alert's value |
| `link` | The panel page to open, such as `/devices/12`, `/probes` or `/alerts` |

`title` and `detail` are always one line: line breaks and tabs become spaces, and control and bidi characters are removed. A client that shows the list in another language should build its text from `kind` and `value` and treat `detail` as a fallback.

## Sources

| `kind` | When it is listed | Severity |
|---|---|---|
| `disk_forecast` | A mount point's `disk.usage` is projected to reach 100% within 14 days | `critical` at 3 days or less, otherwise `warning` |
| `cert_expiring` | An enabled `tls` probe last reported fewer than 30 days left | `critical` under 7 days, otherwise `warning` |
| `domain_expiring` | An enabled `domain` probe last reported fewer than 30 days left | `critical` under 7 days, otherwise `warning` |
| `smart_warning` | A disk has `smart.health` 0, or `smart.reallocated`, `smart.pending` or `smart.media_errors` above 0, or `smart.wear_pct` above 80. One item per disk lists every finding | `critical` when the health check failed, otherwise `warning` |
| `pool_degraded` | `pool.health` is above 0 (1 degraded, 2 or more faulted) | `critical` |
| `agent_offline` | The agent is not connected and the device's last report is more than 5 minutes old. A device that has never connected is not listed | `critical` |
| `agent_outdated` | The agent's version is older than the hub's. Development builds, whose version is not a release number, are not compared | `info` |
| `traffic_high` | `traffic.quota_pct` is above 80 | `critical` above 95, otherwise `warning` |
| `pkg_updates` | `pkg.updates` is above 0 | `info` |
| `firing_alert` | An alert is firing and nobody has acknowledged it (the newest 200) | The alert's own severity |

- **Disk forecast.** The hub fits a straight line (least squares) through the hourly averages of `disk.usage` of the last 7 days and needs at least 48 of them, so a new device gets forecasts after about two days. A mount point whose usage is flat or falling gets no item; one whose fitted line is already at 100% counts as 0 days. A series whose newest value is more than 24 hours old is skipped, so a device that stopped reporting is not extrapolated. A large cleanup inside the 7 days bends the line for a while.
- **Freshness.** The SMART, pool and package items read the latest value of each metric and ignore values older than 24 hours. `traffic.quota_pct` is written by the hub itself about once a minute, so it must be at most 10 minutes old; a plan that was deleted stops showing up after that.
- **No merging.** The same problem can appear twice from two sources: an offline device can show `agent_offline` and its offline alert as a `firing_alert`, and a failing disk can show `smart_warning` and the alert of a SMART rule. Alerts inside a silence or a maintenance window still fire, so they are listed until someone acknowledges them.

## Order

Items are sorted by severity (`critical`, `warning`, `info`), then by `kind` in the order of the table above, then by device id (items without a device first), then by title.
