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
      updates live. Metrics, service probes, alerts and notifications for one to a
      hundred devices, without an external database.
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
      - title: Service probes
        details: HTTP, TCP and process checks run by the agent, next to the services they watch. A local allowlist on each agent decides which targets it may probe.
      - title: Alerts that do not flap
        details: Offline, metric threshold and probe failure rules with a hold duration and a separate recovery threshold, three severities, repeat reminders and silences.
      - title: Thirteen notification channels
        details: Feishu, WeCom, DingTalk, Bark, generic webhook, email (SMTP), Telegram, ntfy, Discord, Slack, Gotify, Server酱 (ServerChan) and PushPlus. Channel secrets are encrypted before they are stored.
      - title: One command per machine
        details: The panel generates the install command. One enrollment token can register many machines, and each machine then receives its own device token.
      - title: Live when you look
        details: The panel receives updates over server-sent events. While a device page is open its agent reports every second, then returns to the normal 30-second interval.
      - title: Users and access control
        details: Several users with three roles (admin, operator, viewer), TOTP two-step verification, API tokens and an audit log.
      - title: One binary, one SQLite file
        details: The hub is a single static binary with the web panel embedded. No MongoDB, InfluxDB or Redis. Scheduled local backups are built in.
      - title: Verified updates
        details: The hub checks GitHub Releases once a day and tells you when a new version exists. `ovp-hub update`, `ovp-agent update` and agents receiving a pushed upgrade verify the signature of the checksum file. The check can be turned off.
      - title: English and Chinese
        details: The panel and this documentation are maintained in English and Simplified Chinese. Light and dark themes, usable on phones, installable as a PWA.
  screenshots:
    title: Screenshots
    note: These are placeholder images. Real screenshots are added when v0.1 is released.
    items:
      - src: /screenshots/overview.svg
        alt: Placeholder for the overview page screenshot
        caption: Overview
      - src: /screenshots/device.svg
        alt: Placeholder for the device detail page screenshot
        caption: Device detail
      - src: /screenshots/alerts.svg
        alt: Placeholder for the alerts page screenshot
        caption: Alerts
  platforms:
    title: Supported platforms
    note: systemd and Docker are exercised by CI and tests. The Windows service, launchd, procd and OpenRC paths are not yet tested on real systems for this release; reports are welcome (see "Tested platforms" in the README).
    items:
      - title: Agent on Linux
        details: amd64, arm64, armv7, 386, riscv64, mipsle and mips. Runs as a service under systemd, OpenRC or procd.
      - title: Agent on Windows and macOS
        details: Windows (amd64, arm64) as a Windows service. macOS (amd64, arm64) as a launchd daemon.
      - title: Hub
        details: Linux (amd64, arm64, armv7), Windows (amd64) and macOS (amd64, arm64).
      - title: Docker images
        details: Hub image for linux/amd64, linux/arm64 and linux/arm/v7. The agent image also covers linux/386 and linux/riscv64.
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
