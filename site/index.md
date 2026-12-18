---
layout: home
markdownStyles: false
title: OmniViewPlus
titleTemplate: Lightweight self-hosted server monitoring
ovp:
  hero:
    name: OmniViewPlus
    tagline: Lightweight self-hosted server monitoring
    text: >-
      A hub you host yourself, a tiny agent on every machine, and a web panel that
      updates live. Metrics, hardware and container health, probes, alerts,
      dashboards and status pages for one to a hundred devices, without an
      external database.
    primary:
      text: Quick start
      link: /guide/quick-start
    githubText: View on GitHub
  install:
    title: Up and running in two commands
    steps:
      - label: 1. Start the hub with Docker
        code: 'docker run -d --name ovp-hub --restart unless-stopped -p 4399:4399 -v ovp-hub-data:/data ghcr.io/tsix2019/omniviewplus-hub:latest'
      - label: 2. Open port 4399 in a browser, create the admin account, click "Add device" and run the generated command on the machine you want to monitor
        code: 'curl -fsSL https://mon.example.com/install.sh | sh -s -- --hub https://mon.example.com --token <token>'
    note: The panel fills in your hub address and a one-time token. mon.example.com is only an example.
  features:
    title: What you get
    items:
      - title: Host metrics with history
        details: CPU (total and per core), memory, swap, load, uptime, disk usage per mount point, disk I/O and traffic per network interface. By default raw samples are kept for 24 hours, 1-minute averages for 7 days and 1-hour averages for 1 year.
      - title: Hardware and containers
        details: Temperatures, fans, GPUs, SMART disk health and ZFS, btrfs and mdraid pools. Containers with their own metrics and a live log view, failed systemd units and pending package updates. Access to Docker and to SMART data is off by default and granted at install time. SMART, GPU and container logs have not yet been checked on real hardware.
      - title: Service probes
        details: HTTP with JSON conditions, TCP, process, ICMP, DNS, TLS certificate, container and multistep checks run by the agent next to the services they watch, plus probes the hub runs itself, including domain expiry and heartbeat checks. Allowlists on each agent and on the hub decide what may be probed.
      - title: Alerts that do not flap
        details: Offline, metric threshold and probe failure rules with a hold duration and a separate recovery threshold, anomaly rules, three severities, repeat reminders, escalation of unacknowledged alerts, silences and recurring maintenance windows. Default rules for crashed, restarting and unhealthy containers, and digests that merge alerts below critical per channel; neither has been checked with real containers or real notification services yet.
      - title: Traffic ledger
        details: Traffic per device and billing cycle, with a quota, an expiry date and calibration to your provider's figure, and alerts on both.
      - title: Fourteen notification channels
        details: Feishu, WeCom, DingTalk, Bark, generic webhook, email (SMTP), Telegram, ntfy, Discord, Slack, Gotify, Server酱 (ServerChan), PushPlus, and push to the OmniViewPlus app through a push relay. Channel secrets are encrypted before they are stored. Discord, Slack, Gotify, Server酱 and PushPlus have not yet been checked against the real services, and app push has never reached a real phone.
      - title: Attention, dashboards and status pages
        details: One list of what needs a look soon, such as disks about to fill up, expiring certificates and offline agents. Dashboards you arrange yourself. Public status pages with uptime, incident notes, badges and an optional custom domain, showing only the names you choose.
      - title: One command per machine
        details: The panel generates the install command. One enrollment token can register many machines, and each machine then receives its own device token.
      - title: Live when you look
        details: The panel receives updates over server-sent events. While a device page is open its agent reports every second, then returns to the normal 30-second interval.
      - title: Users and access control
        details: Several users with three roles (admin, operator, viewer), TOTP two-step verification, single sign-on through OpenID Connect, API tokens and an audit log.
      - title: One binary, one SQLite file
        details: The hub is a single static binary with the web panel embedded. No MongoDB, InfluxDB or Redis. Scheduled local backups are built in and can be uploaded to S3-compatible storage. Prometheus can scrape the hub and, optionally, each agent.
      - title: Mobile app
        details: From v0.6.0, an Android and iPhone app with your servers, devices, alerts, probes and home screen widgets, paired by QR code. Push needs a relay you run yourself; none is provided. The app has not been run on a device yet.
      - title: Logs, reports and AI assistants
        details: From v0.7.0, follow a Linux machine's systemd journal live, send weekly or monthly reports to email and chat channels, let AI assistants such as Claude Code read your data through a read-only MCP server, and see the traffic of each device on an OpenWrt router. All of them are off until you turn them on, and parts of them are not verified yet.
      - title: Verified updates
        details: The hub checks GitHub Releases once a day and tells you when a new version exists. `ovp-hub update`, `ovp-agent update` and agents receiving a pushed upgrade verify the signature of the checksum file. The check can be turned off.
      - title: English, Chinese and Japanese
        details: The panel and this documentation are maintained in English and Simplified Chinese. Traditional Chinese is converted automatically from Simplified Chinese, and Japanese is a machine-translated draft; both still need review by native speakers. Light and dark themes, usable on phones, installable as a PWA.
  screenshots:
    title: Screenshots
    note: Taken from a demo setup on 2026-12-18 (web panel in the dark theme). web-01 is a real agent watching a few Docker containers; the other five devices are simulated (ovp-sim).
    items:
      - src: /screenshots/overview.png
        alt: The overview page with six devices in three groups, each with its CPU, memory and disk use
        caption: Overview
      - src: /screenshots/device.png
        alt: The detail page of db-01 with its CPU, memory, load and network history
        caption: Device detail
      - src: /screenshots/alerts.png
        alt: The alerts page with firing container alerts
        caption: Alerts
  platforms:
    title: Supported platforms
    note: systemd and Docker are exercised by CI and tests. The Windows service, launchd, procd and OpenRC paths are not yet tested on real systems for this release, nor is any of the packages new in v0.5.0 (OpenWrt, NAS, Proxmox VE, Kubernetes, package managers); their pages say "Not verified". Neither has the FreeBSD agent new in v0.7.0 run on FreeBSD, pfSense or OPNsense yet. Reports are welcome (see "Tested platforms" in the README).
    overview:
      text: Every way to install, with its verification status
      link: /guide/install-overview
    items:
      - title: Agent on Linux
        details: amd64, arm64, armv7, 386, riscv64, mipsle and mips. Runs as a service under systemd, OpenRC or procd.
      - title: Agent on Windows and macOS
        details: Windows (amd64, arm64) as a Windows service. macOS (amd64, arm64) as a launchd daemon.
      - title: Hub
        details: Linux (amd64, arm64, armv7), Windows (amd64) and macOS (amd64, arm64).
      - title: Docker images
        details: Hub image for linux/amd64, linux/arm64 and linux/arm/v7. The agent image also covers linux/386 and linux/riscv64.
      - title: Routers
        details: OpenWrt, ImmortalWrt and iStoreOS (from v0.5.0). Agent and LuCI app packages from a signed feed, with opkg on 24.10 and apk on 25.12.
      - title: NAS
        details: Synology DSM 7, QNAP, fnOS, unRAID, CasaOS / ZimaOS and TrueNAS SCALE (from v0.5.0). Containers for the hub and the agent; agent packages for Synology and QNAP.
      - title: Proxmox VE and Kubernetes
        details: The hub in a Proxmox VE LXC container, created by a script that verifies the release first. A Helm chart with the hub as a StatefulSet and the agent as a DaemonSet (from v0.5.0).
      - title: Package managers
        details: The agent with Homebrew (macOS and Linux, command-line tool only), Scoop and WinGet (Windows), from v0.5.0.
      - title: FreeBSD
        details: The agent on FreeBSD amd64 as an rc.d service, and on pfSense and OPNsense with a start-at-boot step (from v0.7.0, not verified).
  scope:
    title: What it deliberately does not do
    items:
      - No remote terminal, file manager or remote command execution. The agent never executes commands from the hub.
      - No application launcher or third-party app widgets. OmniViewPlus is a monitoring tool.
      - The hub is not meant to run on a router. Routers run only the agent.
      - No dependency on an external database.
    roadmapText: See the roadmap for what is planned next
---

<OvpHome />
