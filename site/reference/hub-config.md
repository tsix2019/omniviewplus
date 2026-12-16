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
| `OVP_TRUSTED_PROXIES` | `trusted_proxies` | `--trusted-proxies` | empty | Comma-separated CIDR ranges or single IP addresses. `X-Forwarded-*` headers are trusted only when the request comes from one of them. Behind a reverse proxy or CDN you must set it, or every client looks like the proxy: logins are locked per proxy, and all visitors of the status pages share one rate limit. While it is empty the hub logs a warning at most twice per start: at startup when `public_url` is `https` and `tls_cert` is empty (TLS ends at a proxy in front of the hub), and at the first request that carries `X-Forwarded-For` or `X-Forwarded-Proto`, naming the address it came from. See the [FAQ](/guide/faq#trusted-proxies-warning) |

### Storage and retention

| Environment variable | File key | Flag | Default | Description |
|---|---|---|---|---|
| `OVP_DATA_DIR` | `data_dir` | `--data-dir` | `/var/lib/ovp-hub` on Linux, `/data` in Docker, `/usr/local/var/ovp-hub` on macOS, `%ProgramData%\OmniViewPlus\hub` on Windows | Directory for the database, the master key, backups and agent binaries, and the one-time setup code until the first administrator exists |
| `OVP_RETENTION_RAW` | `retention.raw` | `--retention-raw` | `24h` | How long raw samples and raw probe results are kept. At least `2h` |
| `OVP_RETENTION_1M` | `retention.m1` | `--retention-1m` | `168h` | How long 1-minute averages are kept. At least `48h` |
| `OVP_RETENTION_1H` | `retention.h1` | `--retention-1h` | `8760h` | How long 1-hour averages are kept. Not shorter than `retention.m1`. [Anomaly rules](/guide/alerts#anomaly-rules) need more than two weeks of them and [reports](/guide/reports#schedule) compare with the previous period, so below 15 days (`360h`) they may not have enough data and the hub logs a warning at startup |
| `OVP_RETENTION_ALERTS` | `retention.alerts` | `--retention-alerts` | `2160h` | How long resolved alerts are kept. Must be greater than zero |
| `OVP_RETENTION_AUDIT` | `retention.audit` | `--retention-audit` | `4320h` | How long audit log entries are kept. Must be greater than zero |
| `OVP_RETENTION_CLIENTS` | `retention.clients` | `--retention-clients` | `720h` | How long per-client router traffic is kept: the `client.*` series and the client list of a router. A client not seen for this long is deleted with its MAC address. At least `1h`. It can only shorten the history: the samples are never kept longer than `retention.raw`, `retention.m1` and `retention.h1` allow. See [Per-client traffic on OpenWrt](/guide/router-clients#retention) |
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

Operators create these probes on the panel's **Probes** page, choosing to run them on the hub, or through the API (`POST /api/v1/probes`); see [Probes](/guide/alerts#probes). With the default `any`, a hub probe can reach everything the hub itself can reach: services on the hub's own loopback, such as its API on `127.0.0.1`, and its local network. Only the cloud-metadata ranges are left out. Results, latency and short failure details are visible to every user, so set `local`, a list or `none` if operators should not be able to look around the hub's network. `domain` and `push` probes are not subject to `OVP_HUB_PROBE_ALLOW`: a `domain` probe talks to RDAP servers over HTTPS on public addresses only, and a `push` probe makes no connection.

ICMP probes from the hub use an unprivileged ICMP socket and need no extra privilege, but on Linux the hub's group must be inside `net.ipv4.ping_group_range`. The Docker image runs as UID/GID `10001`; Docker gives containers on a bridge network the full range, while with `network_mode: host` the host's setting applies. Without it, ICMP probes run by the hub fail with `icmp: not available on this host`.

`domain` probes do not use the `HTTP_PROXY` and `HTTPS_PROXY` environment variables, so a hub that reaches the internet only through a proxy cannot run them. Each lookup tells rdap.org and the domain's registry which domain is monitored.

### Backups

| Environment variable | File key | Flag | Default | Description |
|---|---|---|---|---|
| `OVP_BACKUP_DIR` | `backup.dir` | `--backup-dir` | `<data_dir>/backups` | Where scheduled backups are written |
| `OVP_BACKUP_INTERVAL` | `backup.interval` | `--backup-interval` | `24h` | Time between scheduled backups. `0` turns them off |
| `OVP_BACKUP_KEEP` | `backup.keep` | `--backup-keep` | `7` | Number of backups to keep. At least `1` |
| `OVP_BACKUP_S3_ENDPOINT` | `backup.s3.endpoint` | none | empty | S3-compatible endpoint, e.g. `https://s3.eu-central-1.amazonaws.com` or `https://minio.lan:9000`: scheme, host and port only. S3 backup is off while this and the bucket are empty. Plain `http` only for a loopback host, or with `s3_allow_http`. See [S3 backup](#s3-backup) |
| `OVP_BACKUP_S3_REGION` | `backup.s3.region` | none | empty | Region, if the provider needs one |
| `OVP_BACKUP_S3_BUCKET` | `backup.s3.bucket` | none | empty | Bucket name (must already exist) |
| `OVP_BACKUP_S3_PREFIX` | `backup.s3.prefix` | none | empty | Key prefix, e.g. `hub` stores `hub/ovp-YYYYMMDD-HHMMSS.db`. Empty stores the backups at the top of the bucket |
| `OVP_BACKUP_S3_ACCESS_KEY` | `backup.s3.access_key` | none | empty | Access key |
| `OVP_BACKUP_S3_SECRET_KEY` | `backup.s3.secret_key` | none | empty | Secret key. Prefer the environment variable over the config file |
| `OVP_BACKUP_S3_KEEP` | `backup.s3.keep` | none | `30` | Number of backups kept in the bucket. At least `1` |
| `OVP_S3_ALLOW_HTTP` | `s3_allow_http` | `--s3-allow-http` | `false` | Accept a plain `http` S3 endpoint on a host that is not loopback, such as a MinIO on the local network. The backups, the whole database, then travel unencrypted. While S3 is on and the endpoint is plain `http` to such a host, the hub logs a warning at every start |

The `backup.s3.*` settings have no command-line flags. They are read only from the configuration file and the environment: the panel and the API cannot change them, and the hub never stores the keys in its database.

### Secrets

| Environment variable | File key | Flag | Default | Description |
|---|---|---|---|---|
| `OVP_MASTER_KEY` | none (environment only) | none | empty | Base64 of a 32-byte master key. When empty, the hub uses `<data_dir>/master.key`, which it generates on first start. The file is private to the account running the hub (mode `0600` on Linux and macOS, a restricted ACL on Windows) |

### Updates and logging

| Environment variable | File key | Flag | Default | Description |
|---|---|---|---|---|
| `OVP_UPDATE_CHECK` | `update.check` | `--update-check` | `true` | Check GitHub Releases for new versions. With it off, the hub also serves agents only up to its own version, and cannot fetch the signed checksum lists that agents of v0.4 and later need for pushed upgrades. See [Update checks](/guide/update-checks) and [Where the hub gets the signed list](/guide/update-checks#signed-list) |
| `OVP_GITHUB_MIRROR` | `update.github_mirror` | `--github-mirror` | empty | Mirror prefix for downloads from GitHub |
| `OVP_LOG_LEVEL` | `log_level` | `--log-level` | `info` | `debug`, `info`, `warn` or `error` |

A boolean flag takes its value after an equals sign: `--update-check=false`.

### Install type

`OVP_INSTALL_TYPE` is `docker`, `package` or unset (a plain binary). The Docker image sets it to `docker`. For `docker` and `package` the hub never replaces its own binary, because the image or the package manager owns it, and the About page tells you to upgrade through them. A `docker` install also defaults `data_dir` to `/data`. You normally never set this yourself. When it is unset, a hub binary that lies in a package manager's directory (Homebrew's `Caskroom` or `Cellar`, Scoop's `scoop\apps`, WinGet's `WinGet\Packages` or `WinGet\Links`), or on Windows has a file `ovp-hub.exe.managed-by` naming Scoop or WinGet next to it, also counts as `package`. The hub is not published to these package managers, so this only matters if you put it there yourself. When it is unset, the hub also reads a marker file `.install-type` next to its executable, containing `package` (the file counts only if it is a regular file, owned by root or by the owner of its directory, in a directory that belongs to root or to the executable's owner and that other users cannot write); the copy of the Proxmox VE script prepared for community-scripts installs it, so that `ovp-hub update` there does not replace the program. The hub that the [Proxmox VE script](/guide/install-proxmox) of this repository installs is a plain binary install.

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

Set `OVP_PUBLIC_URL` and `OVP_TRUSTED_PROXIES` on the hub. Without `public_url`, install commands are built from the `Host` header the proxy forwards and notifications have no link. The panel also accepts state-changing requests whose `Origin` is the host of `public_url`, so with a proxy that rewrites `Host`, panel actions can be refused without it. Without `trusted_proxies`, the hub ignores `X-Forwarded-*` headers: it does not see that a request arrived over HTTPS and sees every client as the proxy. The public status pages then give all their visitors one budget of 60 requests a minute (see [Rate limit](/guide/status-pages#rate-limit)), and so do the [single sign-on](/guide/sso#rate-limits) routes.

The proxy must also treat two paths specially:

- `/ws/agent` is a long-lived WebSocket connection. Pass the `Upgrade` and `Connection` headers and allow long idle times.
- `/api/v1/stream` carries live updates as server-sent events. Turn proxy buffering off for it.

A status page on a [custom domain](/guide/status-pages#custom-domains) is recognised by the `Host` header, which the proxy must pass unchanged; the hub never reads `X-Forwarded-Host`. The proxy also provides HTTPS for that domain.

The heartbeat URLs of push probes, `/api/v1/push/<token>`, carry their only credential in the path, so the proxy's access log records the tokens. Leave that path out of the access log, or keep the log as private as the tokens.

[`deploy/nginx.conf.example`](https://github.com/tsix2019/omniviewplus/blob/main/deploy/nginx.conf.example) in the repository is a complete nginx configuration with TLS that does all of this.

## The master key

Notification channel secrets, two-step verification secrets and the OIDC client secret are encrypted with a master key before they are written to the database, so a leaked database file does not expose them.

- By default the key is the file `master.key` in the data directory.
- To keep the key out of the data directory, generate one and pass it in `OVP_MASTER_KEY`:

  ```sh
  openssl rand -base64 32
  ```

- The key is never included in database backups. Store a copy of it separately. If it is lost, the database still opens, but channel secrets and the OIDC client secret have to be entered again and users have to set up two-step verification again. Until then, users with two-step verification cannot sign in at all: an administrator first turns it off for each of them with `ovp-hub user disable-totp <name>`.
- The masked client keys of [per-client traffic](/guide/router-clients#mac-masking) are computed with a secret derived from the master key. With another master key they change, so a key a script saved earlier no longer works.

## Backups

A backup is a consistent snapshot of the database named `ovp-YYYYMMDD-HHMMSS.db` (UTC). Scheduled backups go to the backup directory; the oldest are removed when there are more than `backup.keep`. Administrators can create and download backups under **Settings → System** (**Back up now**), and `ovp-hub backup <file>` writes one immediately, even while the hub is running. With [S3 backup](#s3-backup) configured, each scheduled backup and each **Back up now** backup is also uploaded to a bucket; a file written by `ovp-hub backup <file>` is not.

## S3 backup {#s3-backup}

After every successful local backup, scheduled or started with **Back up now** (`POST /api/v1/system/backups`), the hub uploads the same file to an S3-compatible bucket, then deletes the older backups there so that the newest `backup.s3.keep` remain. Only objects named `ovp-YYYYMMDD-HHMMSS.db` directly under the prefix are ever deleted. If the upload fails, the local backup is unaffected; the failure is written to the log and to the audit log (`backup.s3_upload_fail`, or `backup.s3_prune_fail` when deleting old backups fails) and shown by `GET /api/v1/system/s3`.

`master.key` is not part of the backup. Keep a copy of it somewhere else, otherwise notification secrets, TOTP secrets and the OIDC client secret cannot be decrypted after a restore.

An example, with the keys in the environment (`OVP_BACKUP_S3_ACCESS_KEY`, `OVP_BACKUP_S3_SECRET_KEY`) rather than in the file:

```yaml
backup:
  interval: 24h
  keep: 7
  s3:
    endpoint: https://s3.eu-central-1.amazonaws.com
    region: eu-central-1
    bucket: ovp-backups
    prefix: hub
    keep: 30
```

### Settings and start-up checks

- S3 backup is off while `backup.s3.endpoint` and `backup.s3.bucket` are both empty. Once either is set, the hub checks the whole section at start-up and refuses to start, with a message naming the setting, when the endpoint is invalid or the endpoint, the bucket, the access key or the secret key is missing. If only the region, the prefix or the keys are set, S3 stays off and the hub logs a warning.
- The endpoint is `https://host[:port]`, or `host[:port]`, which also means HTTPS. It holds only scheme, host and port: no path, query or credentials. The bucket goes in `backup.s3.bucket`. Cloud-metadata addresses (`169.254.0.0/16`, `fd00:ec2::/64`) are refused, also when a host name resolves to one.
- Plain `http://` is accepted only for `localhost`, `127.0.0.0/8` and `::1`. For any other host, such as a MinIO on the local network, give the server TLS, or set `s3_allow_http` (`OVP_S3_ALLOW_HTTP=true`, `--s3-allow-http=true`). With it, the backup crosses the network unencrypted, and the hub logs a warning at every start while it is in use, that is while the endpoint is plain `http` to a host that is not loopback. (The secret key itself is never sent: requests are signed with AWS Signature Version 4.)
- The hub trusts the system's CA certificates and has no CA option for S3. For a server with a certificate from a private CA, add the CA to the system's trust store. On Linux you can instead point `SSL_CERT_FILE` at a PEM bundle; it replaces the system bundle, so include the public CAs too if the hub needs them for other connections.
- The hub uses the proxy from `HTTPS_PROXY`, `HTTP_PROXY` and `NO_PROXY` for S3. Through a proxy, the refusal of cloud-metadata addresses covers the proxy's address and metadata addresses written into the endpoint, not the addresses the proxy resolves the endpoint's name to.
- The object key is `<prefix>/ovp-YYYYMMDD-HHMMSS.db`. Slashes around the prefix are ignored; an empty prefix puts the backups at the top of the bucket. The bucket must already exist.

### Uploads

- Uploads run in the background, one at a time; a backup request does not wait for its upload. If backups finish while an upload is running, only the newest of them is uploaded next, and the hub logs that it skipped the others. When the hub shuts down, a running upload is cancelled and recorded as failed, and a waiting one is dropped with a log line. The local backup is kept in every case.
- Files up to 256 GiB are uploaded, files above 16 MiB in parts. One upload and the clean-up after it may take at most 2 hours, which is usually the tighter limit: at 100 Mbit/s about 90 GB (84 GiB) fit in 2 hours, and 256 GiB needs a sustained 300 Mbit/s or more.
- When an upload is cut off, for example because the hub was killed, the bucket can keep the parts uploaded so far. They do not appear in listings but are stored and billed. Add a lifecycle rule to the bucket that aborts incomplete multipart uploads (`AbortIncompleteMultipartUpload`, for example after 1 day).
- Error messages are cleaned and shortened, and the keys and the endpoint are replaced by `***` in them.

### Clean-up

After an upload, the hub lists the objects under the prefix and deletes the oldest backups beyond `backup.s3.keep`. It considers only keys that are exactly `<prefix>/ovp-YYYYMMDD-HHMMSS.db` with a valid date and time, and orders them by that time. Nested keys, other names and other prefixes are never touched, and the backup just uploaded is never deleted, even when objects with later names exist. When the listing returns more than 100,000 objects whose keys start with `<prefix>/ovp-`, the clean-up stops without deleting anything.

- **Use one prefix per hub.** Two hubs writing to the same bucket and prefix delete each other's backups: each keeps only the newest `backup.s3.keep` of all of them.
- **Versioned buckets** keep what the hub deletes as noncurrent versions, which are stored and billed until a lifecycle rule expires them (`NoncurrentVersionExpiration`).
- **Buckets with object lock** refuse the deletes. Uploads still work, but every clean-up fails and writes `backup.s3_prune_fail` to the audit log. Use a lifecycle rule instead and set `backup.s3.keep` high.

### Status

`GET /api/v1/system/s3` (administrators) returns `configured`, `endpoint` (scheme and host only), `region`, `bucket`, `prefix`, `keep`, `last_upload_at` (Unix milliseconds, `0` for never), `last_object` and `last_error` (empty after a success). It never returns the keys. While S3 is off, `configured` is `false` and endpoint, region, bucket and prefix are empty, but the `last_*` fields can still show an earlier run. The panel shows the same status, read only, in the **S3 backup** card under **Settings → System** (administrators): the settings without the keys, the last upload and object, and the last error. It marks a plain `http` endpoint as unencrypted.

### Recommendations

- The backup is the whole database: user names, password hashes, encrypted secrets, the audit log with client addresses, and all monitoring data. Use a private bucket with server-side encryption, and keys that may only list the bucket, put and delete objects and abort multipart uploads in it.
- Keep `backup.s3.secret_key` in the environment (`OVP_BACKUP_S3_SECRET_KEY`), for example in `/etc/ovp-hub/ovp-hub.env` for a script install, rather than in `config.yaml`.
- So far the upload has been tested only against the test S3 server in the test suite, not against AWS S3, MinIO or other providers. The client sends CRC32C checksums with each upload, which some S3-compatible stores may not accept; check that a first upload succeeds (`last_object` in the status) after you set it up.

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
| `/dl/` | Agent binaries and `SHA256SUMS` for install scripts and agent upgrades. The checksum list is generated by the hub and is not signed, so give the hub an `https` address. Agents of v0.4 and later check pushed upgrades against the release's signed list instead (see [Signed pushed upgrades](/guide/update-checks#signed-push)) |
| `/metrics` | Prometheus export of the latest values. Needs an API token. See [Prometheus](/guide/prometheus) |
| `/api/v1/auth/providers` | The sign-in options for the sign-in page, without login: whether password sign-in is limited to administrators and whether [single sign-on](/guide/sso) is on, with its button label |
| `/api/v1/auth/oidc/start`, `/api/v1/auth/oidc/callback` | [Single sign-on](/guide/sso). Register `<public_url>/api/v1/auth/oidc/callback` at the identity provider |
| `/status/<slug>`, `/api/v1/public/status/<slug>` | Published [status pages](/guide/status-pages) and their JSON and badges, without login. The JSON and badges are limited to 60 requests a minute per client |
