# Hub configuration

`ovp-hub` takes each setting from three places. From highest to lowest priority:

1. Command-line flag
2. Environment variable
3. YAML configuration file

The configuration file is `<data_dir>/config.yaml` by default. Use `ovp-hub serve --config <path>` to load a different file; a file named this way must exist. The default file is optional: with no file and no variables the hub starts with the defaults below. A key in the file that the hub does not know is an error, so typos do not go unnoticed.

Two things are not in the table below. `--config` is a flag only, and `OVP_INSTALL_TYPE` (see [Install type](#install-type)) is an environment variable only.

## Settings

Durations use Go syntax such as `30s`, `15m` or `24h`. There is no day unit: 7 days is `168h`, 90 days is `2160h`, 180 days is `4320h` and one year is `8760h`.

### Network

| Environment variable | File key | Flag | Default | Description |
|---|---|---|---|---|
| `OVP_LISTEN` | `listen` | `--listen` | `:4399` | Address and port to listen on |
| `OVP_PUBLIC_URL` | `public_url` | `--public-url` | empty | External address of the hub, an `http` or `https` URL without credentials, query or fragment (a path is allowed for a proxy that serves the hub under a sub-path). Used in generated install commands and in links inside notifications. When empty, notifications contain no link, and install commands are built from the `Host` header of the request (never from `X-Forwarded-Host`), which points at the wrong address behind a proxy that rewrites `Host`. Set it behind a reverse proxy |
| `OVP_TLS_CERT` | `tls_cert` | `--tls-cert` | empty | Certificate file. Must be set together with `OVP_TLS_KEY` to serve HTTPS directly |
| `OVP_TLS_KEY` | `tls_key` | `--tls-key` | empty | Private key file for `tls_cert` |
| `OVP_TRUSTED_PROXIES` | `trusted_proxies` | `--trusted-proxies` | empty | Comma-separated CIDR ranges or single IP addresses. `X-Forwarded-*` headers are trusted only when the request comes from one of them. Behind a reverse proxy or CDN you must set it, or every client looks like the proxy: logins are locked per proxy, and all visitors of the status pages share one rate limit |

### Storage and retention

| Environment variable | File key | Flag | Default | Description |
|---|---|---|---|---|
| `OVP_DATA_DIR` | `data_dir` | `--data-dir` | `/var/lib/ovp-hub` on Linux, `/data` in Docker, `/usr/local/var/ovp-hub` on macOS, `%ProgramData%\OmniViewPlus\hub` on Windows | Directory for the database, the master key, backups and agent binaries, and the one-time setup code until the first administrator exists |
| `OVP_RETENTION_RAW` | `retention.raw` | `--retention-raw` | `24h` | How long raw samples and raw probe results are kept. At least `2h` |
| `OVP_RETENTION_1M` | `retention.m1` | `--retention-1m` | `168h` | How long 1-minute averages are kept. At least `48h` |
| `OVP_RETENTION_1H` | `retention.h1` | `--retention-1h` | `8760h` | How long 1-hour averages are kept. Not shorter than `retention.m1` |
| `OVP_RETENTION_ALERTS` | `retention.alerts` | `--retention-alerts` | `2160h` | How long resolved alerts are kept. Must be greater than zero |
| `OVP_RETENTION_AUDIT` | `retention.audit` | `--retention-audit` | `4320h` | How long audit log entries are kept. Must be greater than zero |
| `OVP_MIN_FREE_MB` | `min_free_mb` | `--min-free-mb` | `200` | When free disk space falls below this many megabytes, the hub pauses writing samples. Device online status is still tracked. `0` turns the check off |

The minimums exist because charts for the last 2 hours read raw samples and charts for up to 48 hours read 1-minute averages.

### Agents

| Environment variable | File key | Flag | Default | Description |
|---|---|---|---|---|
| `OVP_REPORT_INTERVAL` | `report_interval` | `--report-interval` | `30s` | Base report interval sent to every agent. Allowed range: `5s` to `300s` |

### Probes run by the hub {#hub-probes}

| Environment variable | File key | Flag | Default | Description |
|---|---|---|---|---|
| `OVP_HUB_PROBE_ALLOW` | `hub_probe_allow` | `--hub-probe-allow` | `any` | Targets the hub may probe itself: `any`, `local`, `none` or a comma-separated list of CIDRs, addresses and host names, with the syntax of the agent's `OVP_PROBE_ALLOW`. On the hub, `any` never covers the cloud-metadata ranges `169.254.0.0/16` and `fd00:ec2::/64`; list them explicitly as CIDRs or addresses to probe them. A listed host name does not open them: under `any` every name is checked by the addresses it resolves to |
| `OVP_HUB_PROBE_WRITE` | `probe_write` | `--probe-write` | `false` | Lets multistep probes run by the hub send `POST`, `PUT` and `DELETE`, request bodies and values extracted from earlier steps. When off they send only `GET` and `HEAD` without a body. With it on, every operator can make the hub send write requests to everything `OVP_HUB_PROBE_ALLOW` permits, with `any` including unauthenticated admin interfaces on the hub host's own loopback (a Docker API on `127.0.0.1:2375` is root on the host): whenever it is on, narrow `OVP_HUB_PROBE_ALLOW` to the targets these probes need |

Operators create these probes through the API (`POST /api/v1/probes`); see [Probes](/guide/alerts#probes). With the default `any`, a hub probe can reach everything the hub itself can reach: services on the hub's own loopback, such as its API on `127.0.0.1`, and its local network. Only the cloud-metadata ranges are left out. Results, latency and short failure details are visible to every user, so set `local`, a list or `none` if operators should not be able to look around the hub's network. `domain` and `push` probes are not subject to `OVP_HUB_PROBE_ALLOW`: a `domain` probe talks to RDAP servers over HTTPS on public addresses only, and a `push` probe makes no connection.

ICMP probes from the hub use an unprivileged ICMP socket and need no extra privilege, but on Linux the hub's group must be inside `net.ipv4.ping_group_range`. The Docker image runs as UID/GID `10001`; Docker gives containers on a bridge network the full range, while with `network_mode: host` the host's setting applies. Without it, ICMP probes run by the hub fail with `icmp: not available on this host`.

`domain` probes do not use the `HTTP_PROXY` and `HTTPS_PROXY` environment variables, so a hub that reaches the internet only through a proxy cannot run them. Each lookup tells rdap.org and the domain's registry which domain is monitored.

### Backups

| Environment variable | File key | Flag | Default | Description |
|---|---|---|---|---|
| `OVP_BACKUP_DIR` | `backup.dir` | `--backup-dir` | `<data_dir>/backups` | Where scheduled backups are written |
| `OVP_BACKUP_INTERVAL` | `backup.interval` | `--backup-interval` | `24h` | Time between scheduled backups. `0` turns them off |
| `OVP_BACKUP_KEEP` | `backup.keep` | `--backup-keep` | `7` | Number of backups to keep. At least `1` |

### Secrets

| Environment variable | File key | Flag | Default | Description |
|---|---|---|---|---|
| `OVP_MASTER_KEY` | none (environment only) | none | empty | Base64 of a 32-byte master key. When empty, the hub uses `<data_dir>/master.key`, which it generates on first start. The file is private to the account running the hub (mode `0600` on Linux and macOS, a restricted ACL on Windows) |

### Updates and logging

| Environment variable | File key | Flag | Default | Description |
|---|---|---|---|---|
| `OVP_UPDATE_CHECK` | `update.check` | `--update-check` | `true` | Check GitHub Releases for new versions. With it off, the hub also serves agents only up to its own version. See [Update checks](/guide/update-checks) |
| `OVP_GITHUB_MIRROR` | `update.github_mirror` | `--github-mirror` | empty | Mirror prefix for downloads from GitHub |
| `OVP_LOG_LEVEL` | `log_level` | `--log-level` | `info` | `debug`, `info`, `warn` or `error` |

A boolean flag takes its value after an equals sign: `--update-check=false`.

### Install type

`OVP_INSTALL_TYPE` is `docker`, `package` or unset (a plain binary). The Docker image sets it to `docker`. For `docker` and `package` the hub never replaces its own binary, because the image or the package manager owns it, and the About page tells you to upgrade through them. A `docker` install also defaults `data_dir` to `/data`. You normally never set this yourself.

## Example file

```yaml
listen: ":4399"
public_url: https://mon.example.com
trusted_proxies: 127.0.0.1/32
hub_probe_allow: any
report_interval: 30s

retention:
  raw: 24h
  m1: 168h
  h1: 8760h
  alerts: 2160h
  audit: 4320h

min_free_mb: 200

backup:
  interval: 24h
  keep: 7

update:
  check: true

log_level: info
```

When the hub was installed with `deploy/install-hub.sh`, the service reads environment variables from `/etc/ovp-hub/ovp-hub.env` instead, with `OVP_DATA_DIR=/var/lib/ovp-hub` already set by the systemd unit. Restart the service after editing the file.

## Behind a reverse proxy

Set `OVP_PUBLIC_URL` and `OVP_TRUSTED_PROXIES` on the hub. Without `public_url`, install commands are built from the `Host` header the proxy forwards and notifications have no link. The panel also accepts state-changing requests whose `Origin` is the host of `public_url`, so with a proxy that rewrites `Host`, panel actions can be refused without it. Without `trusted_proxies`, the hub ignores `X-Forwarded-*` headers: it does not see that a request arrived over HTTPS and sees every client as the proxy. The public status pages then give all their visitors one budget of 60 requests a minute (see [Rate limit](/guide/status-pages#rate-limit)).

The proxy must also treat two paths specially:

- `/ws/agent` is a long-lived WebSocket connection. Pass the `Upgrade` and `Connection` headers and allow long idle times.
- `/api/v1/stream` carries live updates as server-sent events. Turn proxy buffering off for it.

A status page on a [custom domain](/guide/status-pages#custom-domains) is recognised by the `Host` header, which the proxy must pass unchanged; the hub never reads `X-Forwarded-Host`. The proxy also provides HTTPS for that domain.

The heartbeat URLs of push probes, `/api/v1/push/<token>`, carry their only credential in the path, so the proxy's access log records the tokens. Leave that path out of the access log, or keep the log as private as the tokens.

[`deploy/nginx.conf.example`](https://github.com/tsix2019/omniviewplus/blob/main/deploy/nginx.conf.example) in the repository is a complete nginx configuration with TLS that does all of this.

## The master key

Notification channel secrets and two-step verification secrets are encrypted with a master key before they are written to the database, so a leaked database file does not expose them.

- By default the key is the file `master.key` in the data directory.
- To keep the key out of the data directory, generate one and pass it in `OVP_MASTER_KEY`:

  ```sh
  openssl rand -base64 32
  ```

- The key is never included in database backups. Store a copy of it separately. If it is lost, the database still opens, but channel secrets have to be entered again and users have to set up two-step verification again. Until then, users with two-step verification cannot sign in at all: an administrator first turns it off for each of them with `ovp-hub user disable-totp <name>`.

## Backups

A backup is a consistent snapshot of the database named `ovp-YYYYMMDD-HHMMSS.db` (UTC). Scheduled backups go to the backup directory; the oldest are removed when there are more than `backup.keep`. Administrators can create and download backups under **Settings → System** (**Back up now**), and `ovp-hub backup <file>` writes one immediately, even while the hub is running.

## Commands

```
ovp-hub serve                        start the hub (default command)
ovp-hub version                      version and contact information
ovp-hub update                       check GitHub and upgrade this binary (--check only checks)
ovp-hub user reset-password <name>   reset a password; prints a one-time temporary password
ovp-hub user disable-totp <name>     turn off two-step verification for a user
ovp-hub backup <file>                write a database backup to a file now
ovp-hub doctor                       check the data directory, master key, database integrity, disk space and backups
```

For a script install, run `update`, `user`, `backup` and `doctor` as the `ovp-hub` service user, for example `sudo -u ovp-hub /opt/ovp-hub/ovp-hub user reset-password admin` or `sudo -u ovp-hub /opt/ovp-hub/ovp-hub update`. Give the full path: on RHEL and similar systems `sudo` looks commands up only in its `secure_path`, which leaves out `/usr/local/bin`, where the script puts the `ovp-hub` link. Without `sudo`, use `su -s /bin/sh ovp-hub -c '<command>'`, or `doas -u ovp-hub` where `doas` is set up to permit root. The service user owns `/opt/ovp-hub` so that the hub can update itself, so it could have replaced the binary: run as root, these commands refuse a binary that is not owned by root or that its group or others can write to (or whose directory is), unless `--force` is given. `serve` is not checked: the systemd unit runs it as the service user, so do not start it as root by hand. Run with `sudo -u`, the commands do not read `/etc/ovp-hub/ovp-hub.env`, which systemd passes only to the service. If you set `OVP_DATA_DIR`, `OVP_MASTER_KEY` or other settings there, pass them too, for example by reading that file first (the service user may read it): `sudo -u ovp-hub sh -c 'set -a; . /etc/ovp-hub/ovp-hub.env; exec /opt/ovp-hub/ovp-hub doctor'`. `backup` run as the service user needs a target file in a directory that user can write, such as the backup directory. In Docker the container already runs as a non-root user, so nothing is checked there.

The commands that read the configuration (`user`, `backup`, `doctor` and `update`) accept the flags of `serve`, so `--data-dir` and `--config` work there. `version` ignores its arguments. The `user`, `backup` and `doctor` commands open the data directory directly, so give them the same data directory as the running hub. In Docker that is already set; run, for example:

```sh
docker exec -it ovp-hub /opt/ovp-hub/ovp-hub user reset-password admin
```

`ovp-hub update` verifies the Ed25519 signature of the release's `SHA256SUMS` before it replaces the binary. Restart the service afterwards.

Everything else is managed in the web panel or through the [REST API](/api/).

## Endpoints worth knowing

| Path | Purpose |
|---|---|
| `/healthz` | Liveness check for load balancers and container health checks |
| `/ws/agent` | Where agents connect (WebSocket). A reverse proxy must allow the upgrade |
| `/api/v1/stream` | Live updates for the panel (server-sent events). A reverse proxy must not buffer it |
| `/api/v1/push/<token>` | Heartbeats of push probes (`GET` or `POST`, no login; `HEAD` gets `405`). See [Heartbeat probes](/guide/alerts#heartbeat-push-probes) |
| `/install.sh`, `/install.ps1` | Agent install scripts with the hub address filled in |
| `/dl/` | Agent binaries and `SHA256SUMS` for install scripts and agent upgrades. The checksum list is generated by the hub and is not signed, so give the hub an `https` address |
| `/status/<slug>`, `/api/v1/public/status/<slug>` | Published [status pages](/guide/status-pages) and their JSON and badges, without login. The JSON and badges are limited to 60 requests a minute per client |
