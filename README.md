# OmniViewPlus

English | [简体中文](README.zh-CN.md)

Lightweight self-hosted server monitoring for individuals and small teams (1 to 100 devices). A hub you host yourself, a tiny agent on every machine, and a web panel that updates live.

- **Hub** (`ovp-hub`): one static Go binary with the web panel embedded and SQLite for storage. No external database.
- **Agent** (`ovp-agent`): one static Go binary per machine. It connects out to the hub and never listens on a port.
- **Web panel**: Vue 3, English and Simplified Chinese, light and dark, works on phones, installable as a PWA.

Documentation: <https://tsix2019.github.io/omniviewplus/> ([中文](https://tsix2019.github.io/omniviewplus/zh/))

## Features

- **Host metrics with history**: CPU (total and per core), memory, swap, load, uptime, disk usage per mount point, disk I/O and traffic per network interface. Raw samples are kept for 24 hours, 1-minute averages for 7 days and 1-hour averages for 1 year by default.
- **Hardware inventory**: system, CPU, memory, disks, network interfaces and mainboard. No serial numbers are read.
- **Service probes**: HTTP (with JSON conditions), TCP, process, ICMP, DNS, TLS certificate, container and multistep checks run by the agent, and probes run by the hub itself, including domain expiry (RDAP) and heartbeat (push) checks. A local allowlist on each agent, and one on the hub, limits what they may probe.
- **Alerts**: offline, metric threshold and probe failure rules with a hold duration and a separate recovery threshold, three severities, repeat reminders, escalation of unacknowledged alerts, and silences, including recurring maintenance windows. Global rules can be overridden per group or per device.
- **Traffic ledger**: per-device traffic per billing cycle (monthly, every N days or manual) with a quota, an expiry date, calibration to the provider's figure and alerts on both.
- **Thirteen notification channels**: Feishu, WeCom, DingTalk, Bark, generic webhook (HMAC signed), email (SMTP), Telegram, ntfy, Discord, Slack, Gotify, Server酱 (ServerChan) and PushPlus. Channel secrets are encrypted at rest.
- **Easy enrollment**: the panel generates a one-line install command. One enrollment token can register many machines.
- **Live updates**: the panel is fed over server-sent events. While a device page is open its agent reports every second.
- **Resilient agents**: reports are buffered in memory during an outage and sent after reconnecting.
- **Users and access control**: several users, three roles (admin, operator, viewer), TOTP two-step verification, API tokens and an audit log.
- **REST API** described with OpenAPI.
- **Operations**: scheduled local backups, configurable retention, disk-space protection.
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
| Agent service managers | systemd, OpenRC, procd, launchd, Windows service |
| Hub | Linux: amd64, arm64, armv7. Windows: amd64. macOS: amd64, arm64 |
| Hub Docker image | `ghcr.io/tsix2019/omniviewplus-hub`: linux/amd64, linux/arm64, linux/arm/v7 |
| Agent Docker image | `ghcr.io/tsix2019/omniviewplus-agent`: linux/amd64, linux/arm64, linux/arm/v7, linux/386, linux/riscv64 |

### Tested platforms

The systemd and Docker paths are exercised by CI and automated tests. The Windows service, launchd, procd and OpenRC install paths have not yet been tested on real systems for this release. Reports from those platforms are welcome: please open an issue.

## Documentation

- [Quick start](https://tsix2019.github.io/omniviewplus/guide/quick-start.html)
- [Install with Docker](https://tsix2019.github.io/omniviewplus/guide/install-docker.html)
- [Install with the script](https://tsix2019.github.io/omniviewplus/guide/install-script.html)
- [Hub configuration](https://tsix2019.github.io/omniviewplus/reference/hub-config.html) and [agent configuration](https://tsix2019.github.io/omniviewplus/reference/agent-config.html)
- [Alerts and notifications](https://tsix2019.github.io/omniviewplus/guide/alerts.html)
- [Update checks](https://tsix2019.github.io/omniviewplus/guide/update-checks.html)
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
