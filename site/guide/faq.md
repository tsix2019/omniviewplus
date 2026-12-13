# FAQ

## Is there a remote terminal, a file manager or a way to run commands on my machines?

No, and there will not be. The agent reports metrics and runs the probes you configured; it does not execute commands sent by the hub. A remote shell in a monitoring agent is exactly what attackers look for, and tools that include one have been abused as remote-access trojans. Leaving the feature out means there is no command channel to abuse. An agent upgrade pushed from the hub is a different path: from v0.4 on, the agent installs it only when it is a newer release signed with the project's release key (see [Signed pushed upgrades](/guide/update-checks#signed-push)), so a hub cannot push a binary of its own. Protect your hub anyway, as it manages your machines.

## Which ports do I have to open?

Only the hub's port, `4399` by default. Agents connect out to the hub over WebSocket and do not listen on any port, unless you turn on an agent's optional [local Prometheus endpoint](/reference/agent-config#metrics) (`metrics_listen`).

## How do I run the hub behind a reverse proxy?

Proxy everything to port `4399` and make sure the proxy passes WebSocket connections (`/ws/agent`) and does not buffer the event stream (`/api/v1/stream`). Then set:

- `OVP_PUBLIC_URL` to the external address, for example `https://mon.example.com`
- `OVP_TRUSTED_PROXIES` to the proxy's address range, so the hub trusts its `X-Forwarded-*` headers

The repository's [`deploy/` directory](https://github.com/tsix2019/omniviewplus/tree/main/deploy) has an nginx example. The hub can also serve TLS itself with `OVP_TLS_CERT` and `OVP_TLS_KEY`. See [Hub configuration](/reference/hub-config) for the details.

## Why does the hub log a warning about trusted proxies? {#trusted-proxies-warning}

Because `OVP_TRUSTED_PROXIES` is empty, so the hub ignores `X-Forwarded-*` headers and takes every request's address as the client's. Behind a reverse proxy every visitor then looks like the proxy: a lockout after failed logins locks out everyone, and the status pages and single sign-on share one rate limit for all visitors. The hub warns in two cases, each at most once per start:

- At startup, when `OVP_PUBLIC_URL` starts with `https://` but `OVP_TLS_CERT` is empty, which means a proxy in front of the hub handles TLS: "public_url is https but the hub serves plain http and trusts no proxy".
- At the first request that carries `X-Forwarded-For` or `X-Forwarded-Proto`, with the address it came from: "a request carried X-Forwarded-* headers, which are ignored because no proxy is trusted".

If the hub is behind a proxy, set `OVP_TRUSTED_PROXIES` to the proxy's address or range (`127.0.0.1/32` when it runs on the same machine) and restart. If it is not, the second warning means that some client sent those headers itself; anyone can do that, the hub ignores them, and you can ignore the warning.

## My hub uses a self-signed certificate. How do I make the agent trust it?

Point the agent at your CA certificate with `OVP_CA_FILE` (or `--ca-file`). The certificate is trusted in addition to the system's own. See [Agent configuration](/reference/agent-config).

## A device stays offline after installing the agent. What do I check?

1. On the machine, run `ovp-agent diagnose`. With systemd or OpenRC, run it as the agent's service user, which sees what the service sees: `sudo -u ovp-agent /opt/ovp-agent/ovp-agent diagnose`. As your own user, add `--config /dev/null`: only root and the service user may read the configuration file, and `diagnose` needs no token. Under OpenRC, and on a systemd install that was made before v0.4 and not yet converted, do not run it as root: like `install`, `uninstall` and `update`, `diagnose` run as root refuses the installed binary there, which the service user could have replaced. Do not add `--force` for that binary; see [Running the agent as root](/guide/install-script#root-and-force). On systemd from v0.4 on, root owns the binary and `sudo /opt/ovp-agent/ovp-agent diagnose` works as well, but the service user still shows best what the service can reach. It prints one collection run, the metrics this platform cannot provide and the hardware inventory. It does not contact the hub, so it tells you whether collection works, not whether the connection does.
2. Check the agent's log (`journalctl -u ovp-agent` with systemd). If the hub rejected the token, the agent logs it and tries again only every 5 minutes.
3. Make sure the machine can reach the hub address given in `OVP_HUB`, and that the hub's certificate is trusted (see the previous question).
4. If you rotated the device token or deleted the device, install again with a new token, or restart the agent after correcting its configuration.

## Why does a metric show "Not supported" instead of a number?

The agent tells the hub which metrics its platform cannot provide, and the panel shows those as not supported rather than as zero. Load averages are not available on Windows, and disk busy time is not available on Windows and macOS. Temperatures, GPUs, SMART, pools, containers and services need hardware, tools or permissions that many machines lack; containers and SMART in particular stay not supported under systemd until you allow them at install time (see [Access to containers and SMART data](/reference/agent-config#privileges)). `ovp-agent diagnose` (run as in the previous question) lists what your machine cannot provide, and why.

## I forgot my password or lost my authenticator.

Anyone who can run commands on the hub machine can reset it from the command line. For a script install, run the commands as the `ovp-hub` service user:

```sh
sudo -u ovp-hub /opt/ovp-hub/ovp-hub user reset-password <name>   # prints a one-time temporary password
sudo -u ovp-hub /opt/ovp-hub/ovp-hub user disable-totp <name>     # turns off two-step verification for that user
```

The service user owns `/opt/ovp-hub` so that the hub can update itself, so it could have replaced the binary. Run as root, `ovp-hub update`, `user`, `backup` and `doctor` therefore refuse that binary unless you add `--force`. Give the full path `/opt/ovp-hub/ovp-hub`: on RHEL and similar systems `sudo` looks commands up only in its `secure_path`, which leaves out `/usr/local/bin`. Without `sudo`, use `su -s /bin/sh ovp-hub -c '<command>'`, or `doas -u ovp-hub <command>` where `doas` is set up to permit root.

`reset-password` shows the temporary password once, ends all sessions of that user, lifts any sign-in lockout of the user name, and requires a new password at the next sign-in. `disable-totp` lifts the lockout as well. Both take effect at once, also in a hub that is running. The commands open the data directory directly, so run them with the same settings as the hub (for example `--data-dir`). Run with `sudo -u`, they do not read `/etc/ovp-hub/ovp-hub.env`, which systemd passes only to the service. If you set `OVP_DATA_DIR` or `OVP_MASTER_KEY` there, pass them too, for example by reading that file first (the service user may read it): `sudo -u ovp-hub sh -c 'set -a; . /etc/ovp-hub/ovp-hub.env; exec /opt/ovp-hub/ovp-hub user reset-password <name>'`. With Docker, run them inside the container:

```sh
docker exec -it ovp-hub /opt/ovp-hub/ovp-hub user reset-password <name>
```

If you can still sign in, you can turn two-step verification off in the panel with your password and a current code or recovery code. A code you have just used to sign in does not count again: wait for the next one.

## Why is my sign-in locked?

Five failed sign-ins within 15 minutes lock that user name for 15 minutes, and the same limit applies to each IP address. While a user name is locked, even the correct password is refused until the time is up, unless an administrator lifts the lock: `ovp-hub user reset-password` and `ovp-hub user disable-totp` (see the previous question) lift it at once, also in a running hub, and so does resetting the user's password under **Settings → Users**. No command or panel action lifts the lock of an IP address: it lasts its 15 minutes. All locks, of user names and of IP addresses alike, are kept only in the running hub's memory, so restarting the hub lifts every one of them. A lock sends a security notification to all enabled notification channels (see [Alerts and notifications](/guide/alerts)).

## Why is my verification code rejected?

Each two-step verification code works only once. The code you enter to confirm setting up two-step verification cannot then be used to sign in, and a code older than the last one accepted is refused. A code you have just used to sign in cannot be used again, not even to turn two-step verification off. Wait until the authenticator shows the next code (up to 30 seconds) and try again. Recovery codes are one-time as well.

## Where do I find the setup code?

The setup wizard asks for a one-time code so that only someone with access to the hub's machine can create the first administrator. While no administrator exists, the hub logs the code at startup (a warning that contains `setup_code=`) and writes it to `setup-code` in its data directory: `docker logs ovp-hub` or `docker exec ovp-hub cat /data/setup-code` with Docker, `journalctl -u ovp-hub` or `sudo cat /var/lib/ovp-hub/setup-code` for a script install. Each restart makes a new code, so use the newest one. If the wizard says "Too many failed attempts…", there were 5 failed attempts (setup codes or sign-ins) from your address within 15 minutes, and it is locked for 15 minutes. The lock is per address. Behind a reverse proxy, set `trusted_proxies` (`OVP_TRUSTED_PROXIES`) to the proxy's address range: otherwise every visitor has the proxy's address and they all share one lock. The lock is kept only in the hub's memory, so restarting the hub lifts it; the restart also makes a new code. See the [quick start](/guide/quick-start).

## Which user names cannot be used?

`agent`, `system` and `cli` are reserved names: the audit log uses them for enrolling agents, the hub itself and the `ovp-hub` command line. The setup wizard and **Settings → Users** refuse them in any letter case (`Agent` or `CLI`, say). Users that already exist are not affected.

## How long is data kept?

By default raw samples are kept for 24 hours, 1-minute averages for 7 days and 1-hour averages for 1 year. Resolved alerts are kept for 90 days and the audit log for 180 days. All of it is configurable; see [Hub configuration](/reference/hub-config).

## How do I back up and restore?

The hub writes a snapshot of its database to the backup directory (`OVP_BACKUP_DIR`) every 24 hours (`OVP_BACKUP_INTERVAL`) and keeps the last 7 (`OVP_BACKUP_KEEP`). Administrators can also press **Back up now** and download a file under **Settings → System**, or run `ovp-hub backup <file>`.

There is no restore command. A backup is a complete SQLite database file, so restoring is a file copy:

1. Stop the hub.
2. Copy the backup file over `ovp.db` in the data directory, and delete `ovp.db-wal` and `ovp.db-shm` next to it if they exist. Keep the file's owner and permissions the same as before.
3. Make sure `master.key` is still in the data directory (or that `OVP_MASTER_KEY` is set).
4. Start the hub. `ovp-hub doctor` checks the data directory, the key and the database.

Restore a backup into the same or a newer hub version only: a hub upgrades the database when it starts, but an older hub cannot read a database written by a newer one.

Back up `master.key` as well. It is deliberately not inside the database snapshots. If you restore a database without it, you have to enter notification channel secrets and the OIDC client secret again, and users have to set up two-step verification again. Until then, users with two-step verification cannot sign in at all: an administrator first turns it off for each of them with `ovp-hub user disable-totp <name>`.

## What happens when the hub's disk is almost full?

When free space drops below `OVP_MIN_FREE_MB` (200 MB by default) the hub stops writing metric samples and probe results, but keeps tracking which devices are online. It writes again once free space is back above the limit by a margin (a tenth of it, at least 50 MB). Scheduled backups are skipped while writes are paused. Setting it to `0` turns the guard off.

## Can the hub run on my router?

It is not meant to. A router's flash and memory are a poor fit for storing history. Run the hub on a server, NAS, mini PC or in Docker, and install only the agent on the router.

## Does OmniViewPlus phone home?

No. The hub contacts only the places that you, or its update check, point it to:

- GitHub, and only while update checks are on: for the daily [update check](/guide/update-checks) and, when you upgrade, to download release files. Those requests carry no device or user information, and `OVP_UPDATE_CHECK=false` turns them off.
- The notification channels you configure, including the fixed service hosts some of them use when their server field is empty (listed in [SECURITY.md](https://github.com/tsix2019/omniviewplus/blob/main/SECURITY.md)).
- The targets of probes that the hub runs itself (`runner` `hub`), within `OVP_HUB_PROBE_ALLOW`. A `domain` probe asks `rdap.org`, which refers the hub to the domain registry's own RDAP server, so both learn which domains you monitor.
- Your OpenID Connect provider, while [single sign-on](/guide/sso) is enabled.
- Your S3-compatible storage, while [S3 backup](/reference/hub-config#s3-backup) is configured.

Agents contact the hub, the targets of their own probes and, when you run `ovp-agent update`, GitHub. Looking up a machine's public IP address is off unless you set `OVP_PUBLIC_IP_URL` on the agent.

On a router, the `router` collector (on by default, with `collectors 'all'`) also pings `223.5.5.5` (AliDNS) and `1.1.1.1` (Cloudflare) through every WAN interface every 30 seconds, 3 packets each, to measure latency and packet loss. The pings carry no data, but those operators see your WAN addresses. Choose other targets with `wan_ping_targets` (**WAN probe targets** in LuCI, `OVP_WAN_PING_TARGETS` elsewhere), or leave `router` out of the collectors to stop the pings. A router that uses the OpenWrt packages also downloads the package feed from GitHub Pages (`tsix2019.github.io`), during the install and whenever `opkg update` or `apk update` runs.

## Can I change how often agents report?

Yes. `OVP_REPORT_INTERVAL` on the hub sets the base interval for all agents (5 to 300 seconds, default 30). While someone has a device page open, that device temporarily reports every second.

## I used OmniView. Can I migrate?

OmniViewPlus is a separate rewrite and does not reuse OmniView's code. Install the new agents on your machines; historical data from OmniView is not migrated.

## Where is the list of planned features?

In the [roadmap](https://github.com/tsix2019/omniviewplus/blob/main/docs/ROADMAP.md). This documentation only describes what the current release does.
