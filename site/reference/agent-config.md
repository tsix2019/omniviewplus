# Agent configuration

`ovp-agent` takes each setting from three places. From highest to lowest priority:

1. Command-line flag
2. Environment variable
3. Configuration file (YAML)

`ovp-agent install` writes the settings it was started with, including the token, into the configuration file, so a machine set up by the install script normally needs no further editing.

## Configuration file location

| System | Path |
|---|---|
| Linux | `/etc/ovp-agent/config.yaml` |
| Windows | `%ProgramData%\OmniViewPlus\agent\config.yaml` |
| macOS | `/usr/local/etc/ovp-agent/config.yaml` |
| FreeBSD | `/usr/local/etc/ovp-agent/config.yaml` |

Use the flag `--config <path>` to load a different file. A file named this way must exist; the default file is optional. A key in the file that the agent does not know is an error. The service created by `ovp-agent install` starts the agent with `run --config <path>`.

## Settings

| Environment variable | Flag | File key | Default | Description |
|---|---|---|---|---|
| `OVP_HUB` | `--hub` | `hub` | none, required | Address of the hub, an `http` or `https` URL such as `https://mon.example.com`. It must not contain a user name or password (`user:pass@`): the agent authenticates with its token, and the address appears in logs and service listings |
| `OVP_TOKEN` | `--token` | `token` | empty | Device token |
| `OVP_TOKEN_FILE` | `--token-file` | `token_file` | empty | Read the device token from this file |
| `OVP_ENROLL_TOKEN` | `--enroll-token` | `enroll_token` | empty | Enrollment token, used to register the machine on first contact |
| `OVP_NAME` | `--name` | `name` | empty | Display name used when the device registers for the first time |
| `OVP_STATE_DIR` | `--state-dir` | `state_dir` | `/var/lib/ovp-agent` on Linux, `/usr/local/var/ovp-agent` on macOS, `/var/db/ovp-agent` on FreeBSD, `%ProgramData%\OmniViewPlus\agent` on Windows | Directory for the agent's state file. On OpenWrt, `ovp-agent install` uses `/etc/ovp-agent` instead, because `/var` is in RAM there, and the OpenWrt package `omniviewplus-agent` uses `/etc/omniviewplus` |
| `OVP_COLLECTORS` | `--collectors` | `collectors` | `all` | Comma-separated list of collectors. Prefix a name with `-` to disable it, for example `all,-diskio`. Unknown names are reported as a warning |
| `OVP_PROBE_ALLOW` | `--probe-allow` | `probe_allow` | `local` | Which targets this agent may probe. See [Probe allowlist](#probe-allowlist) |
| `OVP_CA_FILE` | `--ca-file` | `ca_file` | empty | PEM file with an additional CA certificate to trust, for a hub that uses a private or self-signed certificate. It is added to the system's trusted certificates, and HTTPS probes trust it too |
| `OVP_PUBLIC_IP_URL` | `--public-ip-url` | `public_ip_url` | empty | Address that answers with this machine's public IP. Empty means the public IP is not looked up |
| `OVP_METRICS_LISTEN` | `--metrics-listen` | `metrics_listen` | empty | Serve the samples of the latest collection as Prometheus text on this address, e.g. `127.0.0.1:9101`. Off by default. The endpoint has no authentication: keep it on a loopback address or behind a firewall. See [Local Prometheus endpoint](#metrics) |
| `OVP_UPDATE_CHECK` | `--update-check` | `update_check` | `true` | Allow upgrades pushed by the hub and local update checks. Write the flag as `--update-check=false` |
| `OVP_GITHUB_MIRROR` | `--github-mirror` | `github_mirror` | empty | Mirror prefix for downloads from GitHub |
| `OVP_LOG_LEVEL` | `--log-level` | `log_level` | `info` | `debug`, `info`, `warn` or `error` |
| `OVP_DOCKER_HOST` | `--docker-host` | `docker_host` | `unix:///var/run/docker.sock` | Container runtime socket for the `containers` collector and container logs. For Podman use its compatible socket, such as `unix:///run/podman/podman.sock` (not yet verified with Podman) |
| `OVP_SMARTCTL` | `--smartctl` | `smartctl` | empty (look up `smartctl` in `PATH`) | Path of the `smartctl` executable for the `smart` collector |
| `OVP_CONTAINER_LOGS` | `--container-logs` | `container_logs` | `true` | With `false` the agent does not offer container logs and refuses log requests from the hub |
| `OVP_SYSTEM_LOGS` | `--system-logs` | `system_logs` | `false` | Let the hub stream this machine's systemd journal on demand (the **Logs** tab of the device page). Off by default because logs can contain sensitive data. Needs a full (not lite) agent on Linux with systemd. See [System logs](#system-logs) |
| `OVP_PROBE_WRITE` | `--probe-write` | `probe_write` | `false` | Let multistep probes send `POST`, `PUT` and `DELETE` requests, request bodies and values extracted from earlier steps. See [Write requests in probes](#probe-write) |
| `OVP_STATUS_FILE` | `--status-file` | `status_file` | empty | Write the agent's connection status as JSON to this file every 30 seconds and whenever it changes. Empty: no file. The OpenWrt package sets `/var/run/ovp-agent/status.json`. Not available on Windows: there the setting is ignored with a warning. See [Status file](#status-file) |
| `OVP_WAN_PING_TARGETS` | `--wan-ping-targets` | `wan_ping_targets` | `223.5.5.5,1.1.1.1` | Router collector: up to 4 IP addresses pinged through every WAN interface every 30 seconds, 3 packets each. Host names are not accepted. Used and checked only on Linux |
| `OVP_CLIENTS` | `--clients` | `clients` | `false` | Meant for OpenWrt: report the traffic of each device on the network, measured by nlbwmon. The collector is built into Linux agents only and runs on those where the `nlbw` command exists, but only OpenWrt is supported. Off by default, because it collects the MAC addresses, IP addresses and host names of the devices on your network. With the OpenWrt packages, install `omniviewplus-agent-clients` and use its LuCI switch instead of setting this yourself. On a system without `nlbw` the `clients` collector reports its metrics as not supported. See [Per-client traffic on OpenWrt](/guide/router-clients) |
| `OVP_CLIENTS_LEASES` | `--clients-leases` | `clients_leases` | `/tmp/dhcp.leases` | dnsmasq lease file that names the clients (host names and IP addresses) for `OVP_CLIENTS`; an absolute path (from v0.8.0 a relative path is refused) |

Two more switches exist that are not in the table. `--config` is a flag only (see above). `OVP_INSTALL_TYPE` is an environment variable only: `docker`, `package` or unset for a plain binary. The Docker image sets it to `docker`; for `docker` and `package` the agent never replaces its own binary, because the image or the package manager owns it. You normally never set it yourself. When it is unset, the agent reads `/usr/share/ovp-agent/install-type`, which the OpenWrt package installs with the content `package`, so `ovp-agent update` run from a login shell knows about the package too. In the same way it reads a marker file `.install-type` next to its own executable, `<exe dir>/.install-type`, which the Synology package and the QNAP app install with the content `package`; the file counts only if it is a regular file, owned by root or by the owner of its directory, in a directory that belongs to root or to the executable's owner and that other users cannot write (on DSM 7 the package's files belong to the package user). With `package` from that file, `ovp-agent update` does not replace the binary either. For `package` from the variable or that file, `ovp-agent install` and `ovp-agent uninstall` refuse to run: the package manager owns the service and the binary. Otherwise the agent also counts as `package`, and never replaces itself, when its binary lies in the directory of a package manager (Homebrew's `Caskroom` or `Cellar`, Scoop's `scoop\apps`, WinGet's `WinGet\Packages` or `WinGet\Links`), or on Windows when the file `ovp-agent.exe.managed-by` lies next to it. `ovp-agent install` writes that file next to the service's copy when it was started from a Scoop or WinGet install: there it still registers the service, which runs that copy. A binary from Homebrew is the command-line tool only, and `ovp-agent install` refuses it. See [Package managers](/guide/install-packages).

The host paths that the Docker image reads metrics from are set with the separate variables `HOST_PROC`, `HOST_SYS`, `HOST_ETC` and `HOST_ROOT`. See [Install with Docker](/guide/install-docker#agent).

### Access to containers and SMART data {#privileges}

On systemd, the agent runs as the unprivileged user `ovp-agent` with an empty capability set. In that state it cannot reach the container runtime socket and cannot read SMART data, so the `containers` and `smart` collectors report their metrics as not supported. Two install options change this. Both are off by default:

| Option | What the systemd unit gets | Effect |
|---|---|---|
| `--enable-docker` | `SupplementaryGroups=docker`, only if the `docker` group exists | The agent can use the container runtime socket: container metrics, the container snapshot and container logs |
| `--enable-smart` | `SupplementaryGroups=disk`, if the group exists, and `CAP_SYS_RAWIO` and `CAP_SYS_ADMIN` as both `AmbientCapabilities` and `CapabilityBoundingSet` | `smartctl` can open the disks. `CAP_SYS_RAWIO` covers SATA and SAS, and `CAP_SYS_ADMIN` covers NVMe admin commands |

::: warning Both options make the agent root-equivalent
Whoever can use the Docker socket can start a privileged container and so control the host. The `disk` group can read and write every disk directly, and `CAP_SYS_ADMIN` is close to full root. On a systemd install made before v0.4 and not yet converted, the agent's service user can also replace its own binary (see [Running the agent as root](/guide/install-script#root-and-force)), so someone who takes over the agent keeps these rights; a [converted](/guide/install-script#switch-to-root-layout) install keeps the binary root's. Turn the options on only on machines where that is acceptable.
:::

- The install script takes the same options and passes them on: `--enable-docker`, `--enable-smart`, and `--disable-docker` and `--disable-smart` to take a grant back. `ovp-agent install` accepts `--enable-docker=false` and `--enable-smart=false` for the same purpose.
- The choice is stored in the configuration file as `enable_docker` and `enable_smart`. A later install without the option keeps it, so it has to be taken back explicitly. Run as root, `ovp-agent install` refuses the installed binary, which the service user may have modified, so grant and revoke by re-running the install script. The script runs a freshly downloaded copy as root.
- They only change systemd units. OpenRC, procd, launchd, Windows and the Docker image ignore them. Under OpenRC the agent runs without these rights, so containers and SMART are reported as not supported. Under procd (OpenWrt) and launchd (macOS) the agent already runs as root. In Docker, see [Install with Docker](/guide/install-docker#containers-and-the-docker-socket).
- They have no environment variable or flag of `run`. Only `install` reads them.
- For an NVMe drive the agent asks `smartctl` about the namespace block device (`/dev/nvme0n1` and so on), which usually belongs to the `disk` group like other disks, not about the controller node that `smartctl --scan` lists (`/dev/nvme0`), which usually belongs to `root` with mode `0600`. With `--enable-smart` the agent can therefore read NVMe drives without running as root. The agent finds the controller's namespace in `/sys/class/nvme/`, so it also picks the right device under native NVMe multipath, where the block device is numbered after the subsystem. When it cannot tie a namespace to the controller, it asks about the controller node as before. This has not yet been checked on real NVMe hardware.
- If Docker is installed after the agent, re-run the install script with `--enable-docker`: the `docker` group did not exist at the first install, so the unit could not name it. The script rewrites the unit and restarts the agent.
- An agent from an earlier development build (before v0.4.0, the first public release) that was upgraded through the panel or `ovp-agent update` keeps the unit of its earlier install. Re-run the install script to grant either option; see [Upgrading an agent from a development build](/guide/install-script#upgrade-from-v01).

### Configuration files and older agents {#older-agents}

A configuration file is checked strictly: an agent refuses a key it does not know. `ovp-agent install` leaves the v0.2 keys (`docker_host`, `smartctl`, `container_logs`, `enable_docker`, `enable_smart`) out of the file while they hold their defaults, so a file written by a development build with those keys still loads in an older development build. The same holds for the v0.3 key `probe_write`, which is left out while it is `false`, and the v0.4 key `metrics_listen`, which is left out while it is empty. Once a grant is on or one of these keys has another value, an older agent can no longer read the file and stops with `field ... not found`. This matters when you roll an agent back to a development build from before v0.4.0 or copy the file to a machine with an older agent. Remove those lines first.

### Tokens

The agent needs a token from at least one of these sources, otherwise it refuses to start and says so. When several are present they are used in this order:

1. `OVP_TOKEN` (or the flag or file key of the same name), then `OVP_TOKEN_FILE`
2. the state file, which holds the device token the hub issued after an enrollment, if it was issued by the same hub address
3. `OVP_ENROLL_TOKEN`

Passing a token on the command line makes it visible to other users in the process list. Prefer the environment variable, the token file, or the configuration file.

## Example file

```yaml
hub: https://mon.example.com
enroll_token: ovp_enr_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx
name: web-01
collectors: all,-diskio
probe_allow: local
log_level: info
```

## Collectors

| Collector | Metrics | Interval |
|---|---|---|
| `host` | CPU usage (total and per core), memory, swap, load averages, uptime | every report |
| `disk` | Used and total space and usage per mount point. Only real file systems are included; tmpfs, overlay, squashfs and similar are left out | every report |
| `diskio` | Read and write rate and busy time per whole disk, not per partition | every report |
| `net` | Receive and transmit rate and totals per interface and summed. Loopback and virtual interfaces (`lo`, `docker*`, `veth*`, `br-*` and similar) are left out | every report |
| `sensors` | Temperatures (`temp.celsius`) and fan speeds (`fan.rpm`). On Linux from `/sys/class/hwmon` and `/sys/class/thermal`. On Windows only temperatures, from the ACPI thermal zones (WMI `MSAcpi_ThermalZoneTemperature`), which many boards do not provide. Not on macOS | every report |
| `gpu` | Usage, memory used and total, temperature and power per GPU (`gpu.*`). Nvidia through `nvidia-smi`, AMD from sysfs, Intel through `intel_gpu_top` (usage and power only). Tested with recorded tool output only, not yet verified on real GPUs | every report |
| `smart` | Disk health, temperature, power-on hours, reallocated and pending sectors, wear, NVMe media errors (`smart.*`), plus a snapshot with the details of each disk. Needs `smartctl`. Tested with recorded `smartctl` output only, not yet verified on real SATA or NVMe disks | 30 minutes |
| `pools` | Health, used and total space of ZFS pools (`zpool`), btrfs file systems (`btrfs`) and Linux md arrays (`/proc/mdstat`, health only) (`pool.*`), plus a snapshot. Linux only | 5 minutes |
| `containers` | State, CPU (percent of one core, so it can exceed 100), memory and limit, network rates and restarts per container (`container.*`), plus a snapshot (name, image, state, health, ports, restarts). For the container [default rules](/guide/alerts#default-rules) also whether it crashed, counting ends from 24 hours before the agent started (`container.crashed`, 1 or 0), its health check (`container.health`: 1 healthy or 0 unhealthy for a running container, 1 for one that is not running, that is stopped or paused; only for containers with a health check) and its restarts in the last 10 minutes (`container.restarts_recent`). A running container has up to 10 series and the hub keeps at most 2,000 series per device, so on a host with about 180 containers or more some new series are dropped (the hub logs a warning). Through the Docker Engine API on the socket of `OVP_DOCKER_HOST`; Podman should work through its Docker-compatible socket, but this has not yet been verified. At most 200 containers, sorted by name; the snapshot says when the list was cut. Linux only | every report, at least 10 seconds |
| `services` | Number of failed systemd units (`svc.failed`) and of upgradable packages (`pkg.updates`, from `apt`, `dnf`, `yum`, `apk`, `pacman` or `opkg`), plus a snapshot with the failed units. Linux only | 5 minutes; packages every 6 hours |
| `router` | `wan.up`, `wan.latency_ms`, `wan.loss_pct`, `wan.mwan3_online`, `conntrack.count`, `conntrack.max`, `wifi.clients`, `dhcp.leases`. Only on OpenWrt (needs `/bin/ubus`, Linux only); reported as not supported elsewhere. Which interfaces count as WANs is described under [Router WANs](#router-wan). `wan.mwan3_online` shows mwan3's view of every interface it manages, except those it does not track (no `track_ip`). Pings go out through each WAN's own device, to the IPv4 targets on WANs with an IPv4 address and to the IPv6 targets on WANs with an IPv6 address; they need root, or Linux 5.7 or later with the agent's group inside `net.ipv4.ping_group_range`; the OpenWrt service runs as root. `wifi.clients` counts the stations per radio and SSID and needs the `iwinfo` ubus object: install LuCI or `rpcd-mod-iwinfo` and restart the agent to enable it, otherwise it is reported as not supported. `dhcp.leases` needs dnsmasq. No MAC address, IP address or host name of any client is collected. Tested with recorded `ubus` output only, not yet verified on a real router | every report; `ubus` at most every 10 seconds; WAN ping every 30 seconds |

The agent also sends a hardware inventory (system, CPU, memory, disks, network interfaces, mainboard) and its IP addresses. It does not read any serial numbers, including those in the `smartctl` output.

Metrics a platform cannot provide are reported as not supported and shown that way in the panel: load averages on Windows, and disk busy time on Windows and macOS. Per-core CPU usage is not reported on machines with more than 64 cores. A collector whose tool, sysfs directory or socket is missing, or which may not use it, reports its metrics as not supported too. It never sends zeros instead. `ovp-agent diagnose` names the reason for each one.

The low-resource build (build tag `ovp_lite`) leaves out `gpu`, `smart`, `pools`, `containers` and `services`. It reports their metrics as not supported. It keeps `router`. `ovp-agent diagnose` prints which build it is (`build: full` or `build: lite`).

The `smart`, `pools`, `containers` and `services` collectors also send a snapshot, the current state as a whole, such as the list of containers. It is sent when it changes and at least every 10 minutes. The hub keeps the latest snapshot of each kind and returns it at `GET /api/v1/devices/{id}/snapshots/{kind}` (`containers`, `smart`, `pools` or `services`; viewer role). A device announces which snapshots it sends in its `capabilities`.

### Requirements for hardware and container collection

- Disk health needs smartmontools 7.0 or newer, which provides `smartctl --json`. Without it the `smart` metrics show as not supported. Under systemd the agent also needs `--enable-smart` (see [Access to containers and SMART data](#privileges)).
- GPU: Nvidia needs `nvidia-smi`. AMD is read from kernel sysfs and needs no extra tool. Intel needs `intel_gpu_top` (igt-gpu-tools) and the agent running as root, which it does not under systemd and OpenRC. Without root, usage and power of an Intel GPU stay empty. Memory and temperature are not available for Intel.
- Containers: the agent's user must be able to reach the container runtime socket. Under systemd, that is what `--enable-docker` grants. If you install the agent first and Docker later, re-run the install script with `--enable-docker`; it rewrites the unit with the new `docker` group and restarts the agent. (A socket that only appears later while the agent already has access is picked up by itself for collection. The hub learns that container logs, the container snapshot and container probes are available only when the agent next connects to it, and the agent does not reconnect by itself for this. To apply it at once, restart the agent, for example `sudo systemctl restart ovp-agent`. Once the socket has been seen, these stay announced until the agent stops, even if the socket is briefly missing while Docker restarts.)
- Access to the Docker socket is equivalent to root on the machine. If you do not want to grant it, leave `--enable-docker` off, or turn the `containers` collector off (`OVP_COLLECTORS=all,-containers`).
- The agent reads SMART data every 30 minutes, which wakes up disks that are in standby.
- Failed units need systemd. Under the hardened systemd unit, `dnf` and `yum` read only their existing cache (`-C`), so `pkg.updates` is as fresh as the last metadata refresh done by the system. Whether `btrfs filesystem usage` works without `CAP_SYS_ADMIN` has not yet been checked on a real system.
- The agent in the Docker image cannot see the host's services and packages, so `svc.failed` and `pkg.updates` are not supported there. See [Install with Docker](/guide/install-docker#containers-and-the-docker-socket) for what works in the container.

### Router WANs {#router-wan}

The `router` collector reports `wan.up` (1 up, 0 down) for each WAN, and the hub's default "WAN down" rule fires when it stays below 1 for 60 seconds. The agent keeps this state in memory only, so it starts over whenever the agent restarts.

- An interface that has carried a default route since the agent started is a WAN. It stays one when it goes down, so a failed uplink is reported as 0.
- While no interface has carried a default route since the agent started, the interface named `wan` is reported too. An uplink that is already down when the router boots or the agent restarts is therefore reported as 0.
- Any other interface is not a WAN until it has carried a default route, also when mwan3 manages it. An idle backup line does not trigger the alert.
- On a router run as an access point, the unused `wan` interface does not trigger the alert as long as `lan` has a gateway (a default route), set by hand or by DHCP. Without one, the `wan` interface is reported as 0 for good. Delete the unused `wan` interface, as OpenWrt's guide for access points does, or set `option auto '0'` on it. The same applies when the access point gets its `lan` address by DHCP and comes up before the DHCP server, for example after a power cut: until the lease arrives, `wan` is reported as 0, and the alert can fire and stay firing.
- An interface taken down on purpose (`ifdown`, or `option auto '0'`) is not reported until it is up again.

Remaining limit on routers with several WANs: when the agent starts while one uplink is down and another works, the working one carries the default route, and the down one is not reported until it has been up once.

When an interface stops being reported (`ifdown`, or it is removed from the network configuration) while its "WAN down" alert is firing, the metric has no data, and an alert with no data neither fires nor resolves (see [Alerts](/guide/alerts)). The alert stays firing until the interface is reported up again; acknowledge it to stop the reminders.

## Container logs

With the `containers` collector working and `OVP_CONTAINER_LOGS` left at `true`, a user can follow a container's log from the hub: `GET /api/v1/devices/{id}/containers/{name}/logs` returns server-sent events. The hub asks the agent, the agent reads the log from the container runtime and passes it on, and the hub forwards it. Nothing is stored on the hub. So far logs have been tested only with an agent running in a Docker container on a development machine, not yet with an agent installed under systemd with `--enable-docker` on a real host.

- In the panel, open a device page, then a container in the **Containers** tab of **Hardware and containers**. The container page shows its details and history, and to operators its log: it starts with the last 100, 500 or 1000 lines and follows new output, and can pause, filter by keyword, scroll automatically and download the lines it holds (up to 5000). The panel closes the log 10 seconds after its tab is hidden and opens it again, with a fresh start, when the tab is shown; every opening, and every change of the number of lines, opens a new log and writes a new audit entry. Viewers see the container page without the log.
- Opening a log needs the operator role, through a signed-in session or an API token with the `write` scope. Viewers and tokens with the `read` scope are refused (`403`). A signed-in session works only from the panel itself: the hub refuses a session request that is not a same-site event stream (`403 event_stream_required`), so scripts and `curl` must use a `write`-scope API token. Logs can contain secrets, such as connection strings that an application prints.
- Every opened log is written to the audit log (action `container.logs`, with the container name).
- An agent serves at most 4 logs at a time, a log ends after 30 minutes, and `tail` sends at most 1000 existing lines first. The agent stops reading once the log is closed.
- The agent only reads. It uses `GET` requests of the Docker Engine API, and the container name from the hub only becomes part of the request path after it has been checked.
- With `OVP_CONTAINER_LOGS=false` the agent does not offer logs, and the hub answers `409 capability_missing`.

## System logs {#system-logs}

With `OVP_SYSTEM_LOGS=true` an operator can follow the systemd journal of a machine from the hub: `GET /api/v1/devices/{id}/logs/journal` returns server-sent events, and the device page shows them in its **Logs** tab. The agent runs `journalctl -o json --no-pager` itself, without a shell, and passes the entries on; the hub cleans them and forwards them to the browser. Nothing is stored on the hub. System logs have been tested only in Docker containers, not yet on a real host, and the web tab has not been run in a browser (see [the verification checklist](https://github.com/tsix2019/omniviewplus/blob/main/docs/verification/p5-journal.md)); the points that need a real machine are listed there as not verified.

- **Off by default.** Without `OVP_SYSTEM_LOGS=true` the agent does not offer the journal (`ovp-agent diagnose` prints `system logs: disabled (set OVP_SYSTEM_LOGS=true to enable)`, and the capability `logs.journal` is missing), and the hub answers `409 capability_missing`. The setting is read by `ovp-agent run`; there is no way to turn it on from the hub.
- **Reading the journal needs a group.** The `ovp-agent` service user may read the system journal only when it is root or in the `systemd-journal`, `adm` or `wheel` group (the agent's check accepts all of them, as `journalctl` does). A service user that is already in `adm` or `wheel` therefore needs no `--enable-journal`, and `diagnose` may report `available` without it. Install with `--enable-journal` (the install script takes `--enable-journal`, `--enable-journal=<true|false>` and `--disable-journal`; `ovp-agent install` takes `--enable-journal` and `--enable-journal=false`) to add `SupplementaryGroups=systemd-journal` to the systemd unit, if that group exists. The choice is stored in the configuration file as `enable_journal` and kept by later installs; take it back with `--disable-journal`. This is a separate grant from `OVP_SYSTEM_LOGS`: the setting lets the hub ask, the group lets the agent read. Without the group, `diagnose` prints `system logs: the agent user may not read the system journal (it needs the systemd-journal group: …)` and the capability is not offered. Run as root, `diagnose` reports `available` even when the service user lacks the group, so check it as that user or read the unit with `systemctl cat ovp-agent`.
- **What the group allows.** The group gives access to every system log of the machine, which can contain secrets such as tokens in command lines or connection strings. It does not make the agent root-equivalent, unlike `--enable-docker` and `--enable-smart`. The option only changes systemd units: under OpenRC the agent runs without it, and under procd (OpenWrt) and launchd it runs as root. For a package install or the Docker image the package or the container's settings decide what the agent may read; the options do not apply there.
- **Not supported:** the lite build (`ovp_lite`), and agents on any system other than Linux. `diagnose` then prints `system logs: not available in this build (needs the full Linux agent)`. The machine needs systemd and `journalctl`.
- **Who may open it.** The operator role, through a signed-in session or an API token with the `write` scope; viewers and `read` tokens are refused (`403`). As with container logs, a session works only from the panel itself (`403 event_stream_required` otherwise), so scripts and `curl` use a `write`-scope token. Every opened log is written to the audit log (action `journal.logs`, with unit, priority, tail and follow).
- **Limits shared with container logs:** an agent serves at most 4 log streams at a time, containers and system logs together (`429 too_many_streams`); a stream ends after 30 minutes; `tail` sends at most 1000 existing entries first. The agent stops reading once the stream is closed.
- **Filters.** Query parameters `unit` (a unit name such as `ssh.service`), `priority` (`emerg` to `debug`, meaning that level and more serious ones), `tail` and `follow`. A unit name is checked against a strict pattern on the hub and again on the agent, so it can never become an option of `journalctl`.
- The agent needs the version that has the feature (0.7 or later) and the hub the matching one. `system_logs` and `enable_journal` are left out of the configuration file while they are `false`, like the other opt-in keys (see [Configuration files and older agents](#older-agents)).

## Probe allowlist

Probes are configured on the hub but run on the agent. `OVP_PROBE_ALLOW` is set on the agent's own machine and limits which targets its probes will contact, so that the hub cannot use the probe feature to make an agent scan arbitrary addresses. It applies to `http`, `tcp`, `icmp` and `tls` probes, to every step of a `multistep` probe, and to the server of a `dns` probe that names a `dns_server`.

| Value | Allowed targets |
|---|---|
| `local` (default) | The machine itself and private networks: loopback, RFC 1918 and RFC 4193 private ranges, and IPv6 link-local (`fe80::/10`). IPv4 link-local `169.254.0.0/16` (which includes the cloud instance metadata address `169.254.169.254`) and AWS `fd00:ec2::/64` are never included |
| `any` | Any target |
| `none` | No probe may contact the network. Cannot be combined with other entries |
| a list | Comma-separated CIDR ranges, IP addresses and host names, for example `10.0.0.0/8,status.example.com`. `local` and `any` may be mixed into the list |

The check is made on the IP address a name resolves to, and the connection then uses exactly that address, so a second DNS answer cannot redirect it. HTTP redirects are checked the same way. A probe to a target that is not allowed fails with the detail `blocked by agent allowlist`. `process` and `container` probes look at the local machine only and are not affected by the allowlist. A `dns` probe without `dns_server` asks the system resolver, so the names it looks up are not checked. The value must not be empty; use `none` to turn network probes off.

### Write requests in probes {#probe-write}

A `multistep` probe runs a series of HTTP requests that the hub defines. By default the agent sends only `GET` and `HEAD` requests without a body, and refuses `extract` and `{{variables}}`, so the hub cannot make it write to the services it can reach, or carry a value read from one service to another. Such a step fails with a detail like `blocked by agent: method POST not allowed (probe_write is off)` and nothing is sent.

`probe_write` turns on `POST`, `PUT` and `DELETE`, request bodies and variables for this agent. Set it only where the probes that operators define on the hub may change things on the services this agent's allowlist permits. With the install script, pass `--probe-write`, and `--probe-write=false` to turn it off again; the choice is kept in the configuration file, and a later install without the option keeps it. Even with `probe_write`, a variable can never appear in the scheme or the host of a URL.

### ICMP and container probes

- `icmp` probes use unprivileged ICMP sockets; the agent never gets `CAP_NET_RAW`. On Linux the agent's group must be inside `net.ipv4.ping_group_range`. systemd 243 and later allow every group by default; Alpine and other OpenRC systems ship `1 0`, which allows none. Allow all groups with `sysctl -w net.ipv4.ping_group_range="0 2147483647"`, and keep the setting in a file under `/etc/sysctl.d/`. An agent run as root outside the service unit uses a raw socket instead. On Windows no privilege is needed, but only IPv4 targets are supported. Restart the agent after changing the setting: it checks once at start whether it can ping.
- `container` probes ask the container runtime at `OVP_DOCKER_HOST` for one container's state, with a single `GET` request. They need the same access as the `containers` collector (`--enable-docker` under systemd) and exist on Linux only, not in the low-resource build.

An agent that cannot run `icmp` or `container` probes does not announce them, and the hub does not send it such probes. `ovp-agent diagnose` prints the capabilities, including the `probe.*` ones, in its last line.

## Local Prometheus endpoint {#metrics}

With `metrics_listen` set (`OVP_METRICS_LISTEN`, `--metrics-listen`), the agent serves the samples of its latest collection at `http://<metrics_listen>/metrics` in the Prometheus text format, so a Prometheus server on the same machine or network can scrape the agent directly. It is off by default. The value is `host:port`; an empty host (`:9101`) listens on every address. If the address cannot be opened, the agent stops at start-up with exit code 2 and names `metrics_listen`.

```yaml
metrics_listen: 127.0.0.1:9101
```

What it serves:

- One family per metric, named `ovp_<metric with every character other than letters, digits and _ replaced by _>`, for example `ovp_cpu_usage` and `ovp_net_rx_total`. Each sample has a single label, `label`: the mount point, interface, disk, GPU, container or pool name, or `""` for a machine-wide value. There is no device name or id, because the agent does not know how the hub names it.
- Every sample carries the time of the collection. Before the first collection the page is empty.
- `ovp_net_rx_total` and `ovp_net_tx_total` (bytes since the agent started) are `counter`, other names ending in `_total` are `untyped`, everything else is `gauge`.
- Nothing else: no tokens, no probe results, no inventory and no IP addresses.

The interface totals and the machine total share one family: `ovp_net_rx_total{label=""}` is the sum of all interfaces, so `sum(ovp_net_rx_total)` counts every byte twice. Use `ovp_net_rx_total{label=""}` for the machine, or `sum(ovp_net_rx_total{label!=""})` for the interfaces. The same holds for `ovp_net_tx_total` and for every other metric whose `""` series is a total.

::: warning No authentication
The endpoint has no authentication and no TLS. Keep it on a loopback address such as `127.0.0.1:9101`. A bind beyond loopback (`0.0.0.0:9101`, `:9101`, a LAN address or a host name) logs a warning at start-up; firewall the port so that only the Prometheus server reaches it.
:::

To stop a web page in a browser on the same machine from reading the endpoint through DNS rebinding, a request is answered only when its `Host` header (port ignored, case-insensitive, one trailing dot allowed) is:

- an IP address;
- `localhost`;
- the host part of `metrics_listen`;
- when the bind reaches beyond loopback, the machine's host name in full or its first label.

Anything else gets `403` with the text `Host not allowed: scrape by IP, localhost, the machine hostname, or the host in metrics_listen`, and a request without a `Host` header, or with two, gets `400`. If Prometheus scrapes the agent through a DNS alias, scrape it by IP address or put the alias in `metrics_listen`.

The endpoint is a small built-in responder, not a full web server. It answers `GET` and `HEAD` for `/metrics` (`404` for other paths, `405` for other methods), one request per connection, with `Connection: close`. It serves at most 8 connections at once and closes further ones at once. A client that sends its request slowly or not at all holds a slot for at most about 16 seconds (5 seconds to receive the request, 10 to send the response and 1 to close), so 8 such clients can keep scrapes out for that long, again and again. That affects only this endpoint, not the agent's collection or its connection to the hub; it is one more reason to keep the port on loopback or behind a firewall.

## State file

`<state_dir>/state.json` holds the device id, the device token and the hub address it belongs to. It is created with file mode `0600` and written only when the device first registers or its token changes. If the hub address in the file differs from the configured one, the stored token is ignored. The directory may also hold a `machine-id` file, which the agent creates to recognise the machine when the operating system offers no machine id of its own. Under systemd it also holds `upgrade/`, the spool of the [upgrade helper](/guide/install-script#upgrade-helper) (mode `0700`, owned by the service user).

## Status file {#status-file}

When `OVP_STATUS_FILE` is set, the agent keeps this file current for local tools such as the OpenWrt LuCI page: at start, every 30 seconds and whenever the connection state changes. It replaces the file atomically, so a reader never sees a partial file, and creates the directory if needed. The file is readable by everyone (mode `0644`) and holds no secret: any user name, password, query or fragment is removed from the hub address, also where it appears in `last_error`. Times are Unix seconds; `last_report_at` is the collection time of the last report sent, 0 before the first one. The file is removed when the agent stops cleanly, so a missing file means the agent is not running; a file whose `pid` no longer exists means it stopped unexpectedly. Not available on Windows.

```json
{"version":"0.5.0","pid":1234,"connected":true,"device_id":12,"hub":"https://mon.example.com","last_error":"","last_report_at":1790000000,"updated_at":1790000005}
```

## Commands

```
ovp-agent run         run in the foreground (default command)
ovp-agent version     version and contact information
ovp-agent update      check GitHub and upgrade (--check only checks)
ovp-agent install     write the configuration file and register the agent as a system service
ovp-agent uninstall   remove the system service (configuration and state are kept)
ovp-agent diagnose    print one collection run of every collector and what is not supported
```

On Linux there is also `ovp-agent upgrade-helper`, the [upgrade helper](/guide/install-script#upgrade-helper) that `ovp-agent-upgrade.service` runs as root; the systemd unit of the agent sets `OVP_UPGRADE_HELPER` to the spool so that the agent upgrades through it. Neither is meant to be used by hand.

`install`, `diagnose` and `run` accept the flags above. `diagnose` does not contact the hub. `install` and `uninstall` need root or administrator rights. Run as root or administrator, `install`, `uninstall`, `update` and `diagnose` refuse a binary that another account may have modified, such as the installed one under OpenRC (under systemd root owns it from v0.4 on), unless `--force` is given; see [Running the agent as root](/guide/install-script#root-and-force). Only root and the service user (on Windows, administrators and the service) may read the configuration file, so `diagnose` run as another user needs an empty configuration: `--config /dev/null`, or `--config NUL` on Windows. `diagnose` needs no token.

## Connection behaviour

- The agent connects out to `<hub>/ws/agent` and reconnects with increasing delays from 1 up to 60 seconds, with a little random jitter.
- While disconnected it keeps the most recent reports in memory (the last 120 at the default interval) and sends them after reconnecting, so short outages leave no gap in the charts. Nothing is written to disk for this.
- If the hub rejects the token, the agent retries only every 5 minutes.
- A reverse proxy in front of the hub must allow the WebSocket upgrade on `/ws/agent`. See [Hub configuration](/reference/hub-config#behind-a-reverse-proxy).
