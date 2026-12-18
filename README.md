# OmniViewPlus

English | [简体中文](README.zh-CN.md)

Lightweight self-hosted server monitoring for individuals and small teams (1 to 100 devices). A hub you host yourself, a tiny agent on every machine, and a web panel that updates live.

- **Hub** (`ovp-hub`): one static Go binary with the web panel embedded and SQLite for storage. No external database.
- **Agent** (`ovp-agent`): one static Go binary per machine. It connects out to the hub and listens on no port, unless you turn on its optional local Prometheus endpoint.
- **Web panel**: Vue 3, in English, Simplified Chinese, Traditional Chinese and Japanese (the last two still need review by native speakers), light and dark, works on phones, installable as a PWA.
- **Mobile app** (from v0.6.0, **not verified on a device**): an Android and iPhone app built with Expo. It pairs with your hub by QR code. Optional push goes through a relay, `ovp-relay`, that you run yourself.

Documentation: <https://tsix2019.github.io/omniviewplus/> ([中文](https://tsix2019.github.io/omniviewplus/zh/)) The website and the web panel are also available in Traditional Chinese (converted automatically from Simplified Chinese) and Japanese (machine-drafted); both still need review by native speakers.

## Screenshots

![The overview page with six devices in three groups](site/public/screenshots/overview.png)

| Device detail | Alerts |
|---|---|
| ![The detail page of db-01 with its history charts](site/public/screenshots/device.png) | ![The alerts page with firing container alerts](site/public/screenshots/alerts.png) |

Taken from a demo setup: web-01 is a real agent watching a few Docker containers, the other five devices are simulated with `ovp-sim`.

## Features

- **Host metrics with history**: CPU (total and per core), memory, swap, load, uptime, disk usage per mount point, disk I/O and traffic per network interface. Raw samples are kept for 24 hours, 1-minute averages for 7 days and 1-hour averages for 1 year by default.
- **Hardware inventory**: system, CPU, memory, disks, network interfaces and mainboard. No serial numbers are read.
- **Hardware health**: temperatures and fan speeds, GPU usage, memory, temperature and power (Nvidia and AMD; Intel usage and power only), disk health from SMART (`smartctl`), and ZFS, btrfs and mdraid pools.
- **Containers and services**: per-container state, CPU, memory, network and restarts through the Docker Engine API, a live log view for operators, failed systemd units and the number of pending package updates. From v0.8.0, default alert rules report a container that crashed, one that its restart policy keeps restarting and one whose health check fails. Access to the Docker socket and to SMART data is off by default and granted at install time.
- **Service probes**: HTTP (with JSON conditions), TCP, process, ICMP, DNS, TLS certificate, container and multistep checks run by the agent, and probes run by the hub itself, including domain expiry (RDAP) and heartbeat (push) checks. A local allowlist on each agent, and one on the hub, limits what they may probe.
- **Alerts**: offline, metric threshold and probe failure rules with a hold duration and a separate recovery threshold, (from v0.7.0) anomaly rules, three severities, repeat reminders, escalation of unacknowledged alerts, and silences, including recurring maintenance windows. Global rules can be overridden per group or per device. From v0.8.0 each channel can merge alerts below critical into one digest every 1 to 30 minutes. Anomaly rules learn what is usual for each hour of the week from the series' own history and alert when a value leaves that range.
- **Traffic ledger**: per-device traffic per billing cycle (monthly, every N days or manual) with a quota, an expiry date, calibration to the provider's figure and alerts on both.
- **Fourteen notification channels**: Feishu, WeCom, DingTalk, Bark, generic webhook (HMAC signed), email (SMTP), Telegram, ntfy, Discord, Slack, Gotify, Server酱 (ServerChan), PushPlus, and push to the OmniViewPlus app (`app`, through a push relay; see below). Channel secrets are encrypted at rest.
- **Easy enrollment**: the panel generates a one-line install command. One enrollment token can register many machines.
- **Live updates**: the panel is fed over server-sent events. While a device page is open its agent reports every second.
- **Resilient agents**: reports are buffered in memory during an outage and sent after reconnecting.
- **Needs attention**: one list of what needs a look soon: disks predicted to fill up, expiring certificates and domains, SMART warnings, degraded pools, offline or outdated agents, traffic quotas, pending updates and unacknowledged alerts.
- **Dashboards and status pages**: dashboards you arrange yourself with charts, values, status lists, alert lists and notes; public status pages with uptime history, incident notes, badges and an optional custom domain, showing only the names you choose.
- **Users and access control**: several users, three roles (admin, operator, viewer), TOTP two-step verification, single sign-on through OpenID Connect, API tokens and an audit log.
- **REST API** described with OpenAPI.
- **Integrations**: a Prometheus endpoint on the hub (an API token is required; `read` scope is enough) and an optional local one on each agent.
- **Operations**: scheduled local backups with optional upload to S3-compatible storage, configurable retention, disk-space protection.
- **Mobile app** (from v0.6.0): servers, devices and charts, alerts (with acknowledgement), probes, the attention list, home screen widgets, an app lock with biometrics, and verified in-app updates for the Android APK. Pairing uses a QR code or an 8-digit code from the web panel, and each phone gets its own revocable token. No analytics or tracking; see the [privacy policy](PRIVACY.md). **Push does not work out of the box**: the project runs no public push relay and release builds have no Firebase configuration or push entitlement, so the app hides its push switch. Use ntfy, Bark or Telegram, or run your own relay ([deploy/RELAY.md](deploy/RELAY.md)).
- **System logs** (from v0.7.0): operators can follow a Linux machine's systemd journal live in the panel. Off by default on each agent (`OVP_SYSTEM_LOGS`), needs `--enable-journal` at install, and nothing is stored on the hub.
- **MCP server** (from v0.7.0): a read-only [Model Context Protocol](https://modelcontextprotocol.io) endpoint, so that AI assistants such as Claude Code can answer questions about your devices, metrics, alerts and probes. Off by default, needs a personal API token, rate-limited and audited. What the assistant reads goes to its model provider; see the [privacy policy](PRIVACY.md).
- **Periodic reports** (from v0.7.0): weekly or monthly summaries of availability, alerts, CPU, memory and disk use, disks filling up, expiring certificates and domains, and traffic, sent to email and chat channels.
- **Per-client traffic on OpenWrt routers** (from v0.7.0): download and upload per device on the network, measured by nlbwmon. Off by default, because it collects other devices' MAC addresses, IP addresses and host names; only operators and administrators see it, and MAC addresses can be partly masked.
- **Verified updates**: update checks against GitHub Releases. `ovp-hub update`, `ovp-agent update` and agents receiving an upgrade pushed by the hub verify the Ed25519 signature of the checksum file; agent self-upgrade rolls back automatically. The check can be turned off.

### What it deliberately does not do

- No remote terminal, file manager or remote command execution. The agent never executes commands from the hub.
- No application launcher or third-party app widgets.
- The hub is not meant to run on a router. Routers run only the agent.
- No dependency on an external database.

What is planned next is in the [roadmap](docs/ROADMAP.md).

## Quick start

### 1. Start the hub with Docker

```sh
docker run -d --name ovp-hub --restart unless-stopped \
  -p 4399:4399 \
  -v ovp-hub-data:/data \
  ghcr.io/tsix2019/omniviewplus-hub:latest
```

Open `http://<hub address>:4399` and create the administrator account in the setup wizard.

A Compose file, and running the hub without Docker, are covered in the [documentation](https://tsix2019.github.io/omniviewplus/guide/install-docker.html).

### 2. Install an agent with the install script

In the panel go to **Settings → Devices → Add device** and run the generated command as root on the machine you want to monitor:

```sh
curl -fsSL https://mon.example.com/install.sh | sh -s -- --hub https://mon.example.com --token <token>
```

`mon.example.com` stands for your hub address; the panel fills in the address and the device token, which is shown only once. The script downloads the agent from your hub, verifies its checksum and registers it as a service (systemd, OpenRC, procd or launchd). For Windows the panel gives you a PowerShell command.

The device appears on the overview page shortly after the agent starts.

### 3. Add a notification channel

Default alert rules exist from the start. Add a channel under **Settings → Channels** and press **Send test**.

## Supported platforms

| Component | Platforms |
|---|---|
| Agent | Linux: amd64, arm64, armv7, 386, riscv64, mipsle, mips. Windows: amd64, arm64. macOS: amd64, arm64 |
| Agent service managers | systemd, OpenRC, procd, launchd, Windows service, FreeBSD rc.d (from v0.7.0) |
| Hub | Linux: amd64, arm64, armv7. Windows: amd64. macOS: amd64, arm64 |
| Hub Docker image | `ghcr.io/tsix2019/omniviewplus-hub`: linux/amd64, linux/arm64, linux/arm/v7 |
| Agent Docker image | `ghcr.io/tsix2019/omniviewplus-agent`: linux/amd64, linux/arm64, linux/arm/v7, linux/386, linux/riscv64 |
| OpenWrt, ImmortalWrt, iStoreOS (from v0.5.0) | Agent packages `omniviewplus-agent` and `luci-app-omniviewplus` from a signed feed (ipk for 24.10, apk for 25.12): x86_64, aarch64, ARMv7 with an FPU, MIPS (little and big endian), RISC-V. The plain binary as a fallback |
| NAS (from v0.5.0) | Synology DSM 7, QNAP, fnOS, unRAID, CasaOS / ZimaOS, TrueNAS SCALE: containers for the hub and the agent; agent packages for Synology and QNAP |
| Proxmox VE (from v0.5.0) | Hub in an LXC container, created by a script that verifies the release first; the agent on the node with the install script |
| Kubernetes (from v0.5.0) | Helm chart `oci://ghcr.io/tsix2019/charts/omniviewplus`: hub as a StatefulSet, agent as a DaemonSet |
| Package managers (from v0.5.0) | Agent: Homebrew (macOS and Linux, command-line tool only), Scoop and WinGet (Windows) |
| FreeBSD (from v0.7.0) | Agent: `amd64` as an rc.d service; pfSense and OPNsense with a start-at-boot step |
| Mobile app (from v0.6.0, not verified on a device) | Android APK (`direct` channel, attached to a release once the maintainer has set up app signing) and an unsigned iPhone IPA that you sign yourself. Not in any app store. Needs a hub of v0.6.0 or newer |
| Push relay (from v0.6.0) | `ovp-relay`: one Go binary and `deploy/Dockerfile.relay`, for people who build the app with their own Apple and Firebase credentials. No public relay is run |

### Tested platforms

The systemd and Docker paths are exercised by CI and automated tests. The Windows service, launchd, procd and OpenRC install paths have not yet been tested on real systems for this release. Several features are covered by automated tests only and have not yet been checked on real hardware or against the real services: SMART and GPU collection, container logs on a real host, Podman, the Discord, Slack, Gotify, Server酱 and PushPlus channels, ICMP, DNS and domain probes on real networks, single sign-on with a real identity provider, S3 uploads and Prometheus scrapes. The documentation marks them. Reports from those platforms and services are welcome: please open an issue.

The NAS packages and templates (from v0.5.0) have not been tested on a real NAS yet: the Synology package and Container Manager project, the QNAP app and Container Station application, the fnOS apps, the unRAID templates, the CasaOS / ZimaOS app store and the TrueNAS Install via YAML files. Their pages say "Not verified". The Synology package runs the agent as an unprivileged package user, the QNAP app runs it as root, and every agent container runs as the unprivileged user 10001, without the Docker socket by default. The `.spk`, `.qpkg` and `.fpk` files are unsigned convenience files that are not covered by `SHA256SUMS.sig`.

The other ways to install that are new in v0.5.0 have not been tested on real devices either, and their pages say "Not verified" too: the OpenWrt packages and the LuCI app (tested only in OpenWrt root file system containers on x86_64), the Proxmox VE script, the Helm chart, and the Homebrew, Scoop and WinGet packages. The OpenWrt feed goes live only once the maintainer has set its signing keys; until then the install script installs the plain binary on routers.

The FreeBSD agent (v0.7.0) and the pfSense and OPNsense steps have not run on a FreeBSD, pfSense or OPNsense machine: the rc.d service, `install.sh` on FreeBSD, self-upgrade and the metrics are checked only with cross-compiles, Linux tests and stubs. Their pages say "Not verified"; the checklist is `docs/verification/p5-freebsd.md`.

The other features new in v0.7.0 are covered by automated tests, but parts of them have not been checked for real yet, and their pages say "Not verified": system logs on a real systemd host, the MCP server with a model actually answering through it and with Claude Desktop, anomaly rules on real data, report emails in real mail clients and summaries in the chat apps, and per-client traffic on a real router. The Traditional Chinese and Japanese translations still need review by native speakers. The list of what is not verified is in `docs/verification/v0.7.0-release-notes.md` (in Chinese).

The container alert rules and alert digests of v0.8.0 are tested against a fake Docker API, simulated channels and test servers only: they **have not been checked with real containers or real notification services**, and the panel changes of v0.8.0 have not been checked in a browser. GitHub Actions did not run for v0.8.0, and some race and Linux-only tests are still to be run. The list is in `docs/verification/v0.8.0-release-notes.md` (in Chinese).

The mobile app (v0.6.0) has been checked with automated tests, type checks and `expo prebuild` only. It **has not run on any phone, emulator, iPhone or simulator yet**. This covers installing and updating the APK, signing the IPA, the widgets, the Live Activity, the app lock and push. The push relay has been tested only against simulated APNs and FCM servers. Delivery of a push within 30 seconds after the app was killed is **not verified**.

## Documentation

- [Quick start](https://tsix2019.github.io/omniviewplus/guide/quick-start.html)
- [Install with Docker](https://tsix2019.github.io/omniviewplus/guide/install-docker.html)
- [Installation overview](https://tsix2019.github.io/omniviewplus/guide/install-overview.html): every way to install, with its status
- [Install with the script](https://tsix2019.github.io/omniviewplus/guide/install-script.html)
- [OpenWrt, ImmortalWrt and iStoreOS](https://tsix2019.github.io/omniviewplus/guide/install-openwrt.html)
- NAS: [Synology](https://tsix2019.github.io/omniviewplus/guide/install-synology.html), [QNAP](https://tsix2019.github.io/omniviewplus/guide/install-qnap.html), [fnOS](https://tsix2019.github.io/omniviewplus/guide/install-fnos.html), [unRAID](https://tsix2019.github.io/omniviewplus/guide/install-unraid.html), [CasaOS and ZimaOS](https://tsix2019.github.io/omniviewplus/guide/install-casaos.html), [TrueNAS SCALE](https://tsix2019.github.io/omniviewplus/guide/install-truenas.html)
- [Proxmox VE](https://tsix2019.github.io/omniviewplus/guide/install-proxmox.html), [Kubernetes](https://tsix2019.github.io/omniviewplus/guide/install-kubernetes.html), [Package managers](https://tsix2019.github.io/omniviewplus/guide/install-packages.html) (Homebrew, Scoop, WinGet), [FreeBSD](https://tsix2019.github.io/omniviewplus/guide/install-freebsd.html), [pfSense and OPNsense](https://tsix2019.github.io/omniviewplus/guide/install-pfsense-opnsense.html)
- [Hub configuration](https://tsix2019.github.io/omniviewplus/reference/hub-config.html) and [agent configuration](https://tsix2019.github.io/omniviewplus/reference/agent-config.html)
- [Alerts and notifications](https://tsix2019.github.io/omniviewplus/guide/alerts.html), including probes, anomaly rules and the traffic ledger
- [Periodic reports](https://tsix2019.github.io/omniviewplus/guide/reports.html)
- [MCP server](https://tsix2019.github.io/omniviewplus/guide/mcp.html) for AI assistants
- [Per-client traffic on OpenWrt](https://tsix2019.github.io/omniviewplus/guide/router-clients.html)
- [Needs attention](https://tsix2019.github.io/omniviewplus/guide/attention.html)
- [Dashboards](https://tsix2019.github.io/omniviewplus/guide/dashboards.html)
- [Status pages](https://tsix2019.github.io/omniviewplus/guide/status-pages.html)
- [Single sign-on (OIDC)](https://tsix2019.github.io/omniviewplus/guide/sso.html)
- [Prometheus](https://tsix2019.github.io/omniviewplus/guide/prometheus.html)
- [Update checks](https://tsix2019.github.io/omniviewplus/guide/update-checks.html)
- [Mobile app](https://tsix2019.github.io/omniviewplus/guide/mobile-app.html), the [privacy policy](PRIVACY.md) and the [push relay](deploy/RELAY.md)
- [REST API](https://tsix2019.github.io/omniviewplus/api/)
- [FAQ](https://tsix2019.github.io/omniviewplus/guide/faq.html)
- [Changelog](CHANGELOG.md)

## Contributing

Bug reports, documentation fixes and code are welcome. Read [CONTRIBUTING.md](CONTRIBUTING.md) first; everyone taking part is expected to follow the [Code of Conduct](CODE_OF_CONDUCT.md).

## Security

Please do not report vulnerabilities in public issues. See [SECURITY.md](SECURITY.md).

## Contact

- Email: <tsix2019@gmail.com>
- Issues: <https://github.com/tsix2019/omniviewplus/issues>

## License

[Apache-2.0](LICENSE). See also [NOTICE](NOTICE).
