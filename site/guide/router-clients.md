# Per-client traffic on OpenWrt

OmniViewPlus can show how much each device on your network downloads and uploads, measured on an OpenWrt router by [nlbwmon](https://github.com/jow-/nlbwmon). nlbwmon counts bytes per connection from the kernel's connection tracking; it does not capture packets, and OmniViewPlus does not identify application protocols.

::: warning Privacy
This is the only OmniViewPlus feature that collects identifiers of devices on your network: MAC addresses, IP addresses and host names (from the DHCP leases). It is **off by default**. Only turn it on if you are allowed to monitor the devices on that network.
:::

It works on OpenWrt routers only (and systems based on OpenWrt, such as ImmortalWrt and iStoreOS), because it needs nlbwmon. Nothing of it has been tried on a real router yet; see [Verification status](#verification-status).

## What is protected

- Only **operators and administrators** see client data, in the panel and through the API. Viewers get `403` from the client endpoints.
- API tokens with the **read** scope are refused with `403` `read_only_token`, whatever their user's role, as for [system logs](/reference/agent-config#system-logs). Read tokens are the ones handed to integrations such as MCP clients. A script that really needs the data uses a token with the write scope.
- No other endpoint contains client data: not the device detail, charts and metric queries (`GET /api/v1/metrics`), the snapshot endpoint (`GET /api/v1/devices/{id}/snapshots/clients` answers `400`), the live updates (`GET /api/v1/stream`), dashboards, alert rules, anomaly detection, needs attention or periodic reports. Alert rules and dashboard widgets with a `client.*` metric are refused with `400`.
- Public status pages, the Prometheus export (`/metrics` on the hub, and the agent's own `OVP_METRICS_LISTEN` endpoint), the MCP server and the phone app never contain client data.
- Every view is written to the audit log: `clients.view` for the list and `clients.history` for a client's history, at most once every 15 minutes per user, router, credential and address, so that the tab's polling does not flood the log. The entries name the router only, never a MAC address. Changes of the masking setting are logged as `clients.settings`.
- Administrators can **hide the last three parts of every MAC address** (see [MAC address masking](#mac-masking)).
- Client data has its own retention, **30 days** by default (see [Retention](#retention)).
- Database backups (**Back up now**, scheduled and S3 backups) are complete copies of the database and therefore contain client data. Only administrators can download them.
- `ovp-agent diagnose` on the router prints only how many clients and samples there are, never a MAC address, IP address or host name.

## Turn it on

1. Install the optional package `omniviewplus-agent-clients` from the OmniViewPlus feed (it pulls in `nlbwmon`). The router must already have the agent from the feed (see [OpenWrt](/guide/install-openwrt)):

   ```sh
   opkg update && opkg install omniviewplus-agent-clients   # OpenWrt 24.10
   apk update && apk add omniviewplus-agent-clients         # OpenWrt 25.12
   ```

   Installing it does not turn anything on: it only adds the switch `omniviewplus.main.clients`, set to `0`.

2. In LuCI open **Services → OmniViewPlus**. With the package installed the settings include **Report per-client traffic**: tick it, read the explanation and choose **Turn on** (**Cancel** unticks it again), then **Save & Apply**. Without LuCI:

   ```sh
   uci set omniviewplus.main.clients=1 && uci commit omniviewplus && /etc/init.d/omniviewplus reload
   ```

3. Within about two minutes the router's device page in the panel gets a **Clients** tab with the current ranking. The first reading gives only the totals; rates appear from the second reading, one minute later. The tab appears only for operators and administrators, and only on routers that report client data.

An agent on OpenWrt that was installed as the plain binary (`--no-feed`) has no package switch: install `nlbwmon` yourself, set `OVP_CLIENTS=true` (`clients: true` in `/etc/ovp-agent/config.yaml`) and restart the agent. The settings are described in [Agent configuration](/reference/agent-config).

## What you see

The **Clients** tab of the router's device page has three parts:

- **Current traffic**: the clients that are transferring data, busiest first, with their download and upload rates. The tab refreshes it every minute while it is open.
- A client's **history**: click a client to see its download and upload rates over a time range you choose.
- **This month**: every client seen in the last 24 hours, with MAC address, IP address and the totals of nlbwmon's accounting period.

Clients are named by their host name, then their IP address, then their MAC address. Host names come from the DHCP leases in `/tmp/dhcp.leases` (`OVP_CLIENTS_LEASES`).

| Metric | Meaning |
|---|---|
| `client.rx_bps` / `client.tx_bps` | Download / upload of the client in bytes per second (averaged over a minute) |
| `client.rx_total` / `client.tx_total` | Bytes in nlbwmon's current accounting period, which starts on the 1st of each month unless you changed `database_interval` in `/etc/config/nlbwmon` |

The label of each series is the client's MAC address. These metrics can be read only through the client endpoints below.

### Accuracy and limits

- The agent runs `nlbw -c json -g mac` once a minute and computes the rates from the difference between two readings. nlbwmon itself updates its counters on its own schedule (`refresh_interval` in `/etc/config/nlbwmon`, 30 seconds by default), so a one-minute rate may jitter around the true average.
- When nlbwmon's counters go down (a new accounting period starts, or nlbwmon restarts and restores its last saved database), that client gets no rate for one reading, and counting starts again from the new value. A client that disappears and comes back starts again with totals only.
- Each reading reports the **64 busiest clients** of the router. The agent reads at most 4096 MAC addresses from one `nlbw` run, so the client count a router reports is at most 4096 as well.
- The hub stores at most 1024 client series per router (256 clients, four series each). Beyond that, the series of new clients are not stored until older clients expire (see [Retention](#retention)). Ordinary metrics of the router are not affected.
- The list holds the clients seen in the last 24 hours, at most 256, active ones first. A client whose last rate is older than 3 minutes counts as inactive.
- Clients are told apart by their MAC address. Phones and laptops with a private (randomized) Wi-Fi address use a new MAC address per network and may change it from time to time, so one device can appear as several clients. On a busy network such devices fill the 256-client and 1024-series limits faster.

## MAC address masking {#mac-masking}

Administrators find the switch **Hide the last three parts of MAC addresses** in the **MAC address masking** card of the **Clients** tab. Scripts use `GET /api/v1/system/clients` and `PUT /api/v1/system/clients` with `{"mask_mac": true}` (admin only); the answer also gives the retention in `retention_hours`.

- It applies to every user, in the panel and through the API: MAC addresses look like `aa:bb:cc:**:**:**`. The first three parts name the manufacturer.
- **Masking hides only the MAC address.** Host names and IP addresses stay visible, and a host name such as `alice-iphone` often identifies a device and its owner as well.
- The hub still stores the full addresses; masking changes only what it returns.
- While masking is on, each client is identified by a key such as `m-` followed by 16 hex digits instead of its MAC address. The history endpoint accepts these keys only while masking is on, and plain MAC addresses only while it is off; any other key gives `404`. Turning masking on or off therefore changes every key, and an open history chart closes.
- The keys are computed with a secret derived from the hub's [master key](/reference/hub-config#the-master-key); nothing about them is stored in the database. Without the master key, a key cannot be turned back into a MAC address. With it, a key can be: the visible first half of the MAC address leaves only about 16.7 million (2^24) possibilities per client to try. If the master key changes, all keys change.
- Masking does not protect the database: the database and every backup still hold the full MAC addresses.

## Retention {#retention}

Client data has its own retention, `OVP_RETENTION_CLIENTS` (`retention.clients`, `--retention-clients`) on the hub, **720 hours (30 days)** by default and at least `1h`. A client that was not seen for that long is deleted together with its MAC address, and so is the client list of a router that stopped reporting. The setting can only shorten the history: the samples of client series are never kept longer than the general retention of raw samples, 1-minute and 1-hour averages (`retention.raw`, `retention.m1`, `retention.h1`). See [Hub configuration](/reference/hub-config).

## API

| Method and path | Role | Answer |
|---|---|---|
| `GET /api/v1/devices/{id}/clients` | operator | The client list: `mask_mac`, `updated_at` and `items`, each with `key`, `mac`, `ip`, `hostname`, `rx_bps`, `tx_bps` (`null` when there is no recent rate), `rx_total`, `tx_total`, `last_seen` and `active` |
| `GET /api/v1/devices/{id}/clients/history?key=&from=&to=` | operator | Download (`rx`) and upload (`tx`) rates of one client, each point with `ts`, `avg` and `max`. Default range: the last 24 hours; at most 400 days |
| `GET /api/v1/system/clients` | admin | `mask_mac` and `retention_hours` |
| `PUT /api/v1/system/clients` | admin | Body `{"mask_mac": true}` or `false` |

Unknown or malformed router ids and unknown client keys give `404` `not_found`; a read-scope token gives `403` `read_only_token`; a bad time range gives `400`. The [REST API reference](/api/) has the full schemas.

## Turn it off

Untick the option in LuCI, or run `uci set omniviewplus.main.clients=0 && uci commit omniviewplus && /etc/init.d/omniviewplus reload`. Removing the package (`opkg remove omniviewplus-agent-clients`, or `apk del omniviewplus-agent-clients`) also turns it off. opkg keeps nlbwmon unless you add `--autoremove`; apk removes it too unless you installed it on its own. Upgrading the package keeps the switch as it was. Data already on the hub is deleted when the retention period runs out.

`ovp-agent diagnose` lists the `clients` collector as `ok` on a router with nlbwmon even while the feature is off; its section `snapshot clients:` then says `not supported`, which shows that nothing is reported.

## Resource use

The agent runs `nlbw` once a minute. With the feature on, its resident memory is expected to grow by at most about 3 MB; in tests the collector keeps about 0.2 MB for 2,000 clients and 0.4 MB at the 4096-client cap. This has not been measured on a router yet. Because the collector is part of every Linux build, the agent binary on mips and mipsle routers is about 11.5 MB (11,534,529 bytes when the collector was added); the size check allows 16 MiB for every target.

## Verification status

**Not verified.**

The parsers of the `nlbw` output and the lease file, the rate computation (counter resets, wraps, failed readings, the 4096 cap), the agent and hub privacy rules, the masking, the retention and the web tab are covered by automated tests, including fuzz tests of both parsers and race tests in Docker. The OpenWrt package was built with the OpenWrt 24.10 and 25.12 SDKs and tested in OpenWrt 24.10 and 25.12 root file system containers: installing it pulls in nlbwmon and leaves the switch off, the switch reaches the agent as `OVP_CLIENTS`, an upgrade keeps it and removal deletes it. Not checked: nlbwmon's real output and counters on a router, the agent's memory with the feature on and off, the LuCI switch and the **Clients** tab in a browser, and installing or upgrading from the published feed. The checklist is [docs/verification/p5-clients.md](https://github.com/tsix2019/omniviewplus/blob/main/docs/verification/p5-clients.md) (in Chinese).
