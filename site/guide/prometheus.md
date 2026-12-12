# Prometheus

The hub exports the latest value of every series at `GET /metrics` in the Prometheus text format, so a Prometheus server can scrape the whole fleet from one place. An agent can also serve its own samples locally; see [Local Prometheus endpoint](/reference/agent-config#metrics) in the agent configuration.

## Scraping the hub

`/metrics` needs an API token. Any scope works; a token with the `read` scope is enough. Create one under **Account → API tokens**. A request with a signed-in browser session gets `403` `token_required`, and one without credentials gets `401`.

```yaml
scrape_configs:
  - job_name: omniviewplus
    metrics_path: /metrics
    honor_timestamps: false   # see "Sample timestamps" below
    scrape_interval: 60s
    authorization:
      type: Bearer
      credentials: ovp_pat_...
    static_configs:
      - targets: ["mon.example.com:4399"]
```

Add `scheme: https` when the hub is served over HTTPS, and put the path prefix in `metrics_path` when a proxy serves the hub under a sub-path. `/metrics` is not served on a [status page's custom domain](/guide/status-pages#custom-domains).

## What is exported

| Family | Labels | Value |
|---|---|---|
| `ovp_<metric>` | `device`, `device_id`, `label` | The latest sample of each series, with the time it was collected |
| `ovp_device_up` | `device`, `device_id` | `1` while the device's agent is connected, else `0` |
| `ovp_probe_up` | `probe`, `probe_id`, `kind`, `device`, `device_id` | Result of the most recent check: `1` passed, `0` failed |
| `ovp_probe_latency_ms` | as `ovp_probe_up` | Latency of the most recent check in milliseconds |
| `ovp_alerts_firing` | `severity` | Number of firing alerts, one line each for `info`, `warning` and `critical` |

- `<metric>` is the metric name with every character other than letters, digits and `_` replaced by `_`: `cpu.usage` becomes `ovp_cpu_usage`, `net.rx_total` becomes `ovp_net_rx_total`.
- `label` is the series label, such as a mount point, interface, disk, GPU, container or pool name, and `""` for a machine-wide value.
- Only series updated in the last 24 hours are exported. A device that has been offline longer disappears from the series families but stays in `ovp_device_up`.
- Only enabled probes that have a result are exported. Probes the hub runs itself have `device=""` and `device_id=""`.
- The four fixed families carry no timestamp.

### Types

The type of a family depends only on its exported name: `ovp_net_rx_total` and `ovp_net_tx_total` (bytes since the agent started, reset when it restarts) are `counter`, other names ending in `_total` are `untyped`, and everything else is a `gauge`. When an agent sends two metric names that export alike, such as `net.rx_total` and `net_rx.total`, the family keeps that type, and the odd name can only replace that device's own series.

`promtool check metrics` reports naming hints for `ovp_probe_latency_ms`, `ovp_smart_power_on_hours` and `ovp_traffic_days_left`, because their units are not base units. The names are kept so that they match the panel and the API.

### Totals and their parts

Some families hold a total and its parts side by side. `ovp_net_rx_total{label=""}` is the sum of all interfaces of a device, so `sum(ovp_net_rx_total)` counts every byte twice. Use `ovp_net_rx_total{label=""}` for the device, or `sum(ovp_net_rx_total{label!=""})` for its interfaces. The same holds for `ovp_net_tx_total` and for every other metric whose `""` series is a total.

### Sample timestamps

Series samples carry the time the agent collected them, in milliseconds. Prometheus refuses samples that are older than its current head block, roughly one to two hours, as out of bounds. Metrics collected rarely, such as `pkg.updates` every 6 hours and SMART data every 30 minutes, then show gaps or are missing. With `honor_timestamps: false` Prometheus stamps every sample with the scrape time instead. The cost is that a value stops changing rather than disappearing when an agent goes offline, until the 24-hour cut-off; use `ovp_device_up` to tell the two apart.

## What the export reveals

Anyone with an API token of any user can read `/metrics`. It contains device names and ids, probe names, ids and kinds, and the label values of the series: mount points, interface, disk, GPU, container and pool names. It does not contain IP addresses, host names (other than what a device is named), probe targets or settings, alert texts or tokens. Give Prometheus a token of its own, of a viewer with the `read` scope, so it can be revoked on its own.

## Cost of a scrape

Each scrape reads the latest value of every series in one database read: it goes through the whole series table, and the hub renders the full answer in memory, about 100 bytes per series. A fleet of 500 devices with about 1000 series each costs tens of megabytes per scrape. Scrapes that arrive while another is being built share that build, so several Prometheus servers scraping at the same moment cost one. There is no cache: each scrape that does not overlap another pays in full, so prefer a `scrape_interval` of 30 to 60 seconds for large fleets. A build that takes longer than 60 seconds is cut off, and that scrape fails.

## Tested

The format is checked by a strict parser in the test suite. `promtool check metrics` and a scrape by a real Prometheus server have not yet been run against this release.
