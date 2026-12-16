# Installation overview

OmniViewPlus has two programs. The **hub** (`ovp-hub`) is the central server with the web panel; you need exactly one. The **agent** (`ovp-agent`) runs on every machine you want to monitor. You can install them in different ways: for example the hub in Docker on a NAS and the agents through the package of each router or server.

If you are unsure, start with the [Quick start](/guide/quick-start): the hub in Docker, agents with the install script.

## Support matrix

| Platform | Hub | Agent | How | Upgrades | Status | Page |
|---|---|---|---|---|---|---|
| Any Linux host with Docker | Yes | Yes | Container images | New image | Automated tests only, see [Tested platforms](/guide/install-script#tested-platforms) | [Install with Docker](/guide/install-docker) |
| Linux, macOS, Windows | Yes (Linux service) | Yes | Install script and plain binaries | The programs replace themselves | systemd: automated tests only; the other service managers: not verified, see [Tested platforms](/guide/install-script#tested-platforms) | [Install with the script](/guide/install-script) |
| OpenWrt, ImmortalWrt, iStoreOS | No | Yes | `omniviewplus-agent` and `luci-app-omniviewplus` packages from a signed feed; the plain binary as a fallback | Router's package manager | Not verified | [OpenWrt](/guide/install-openwrt) |
| Synology DSM 7 | Yes (container) | Yes | Container Manager project; agent also as an unsigned package | New image, or a new package | Not verified | [Synology](/guide/install-synology) |
| QNAP | Yes (container) | Yes | Container Station; agent also as an app (QPKG) | New image, or a new app | Not verified | [QNAP](/guide/install-qnap) |
| fnOS | Yes | Yes | Unsigned fnOS app packages that start the Docker images, installed by hand | Install the new packages by hand | Not verified | [fnOS](/guide/install-fnos) |
| unRAID (`amd64`) | Yes | Yes | Container templates, added as user templates | unRAID Docker page | Not verified | [unRAID](/guide/install-unraid) |
| CasaOS, ZimaOS | Yes | Yes | Apps from the OmniViewPlus app store | App update in the store | Not verified | [CasaOS and ZimaOS](/guide/install-casaos) |
| TrueNAS SCALE 24.10 or later | Yes | Yes | Custom apps with Install via YAML | New image tag in the app | Not verified | [TrueNAS SCALE](/guide/install-truenas) |
| Proxmox VE | Yes (LXC container) | Yes (on the node, with the install script) | Script that verifies the release and creates the container | The hub replaces itself (`ovp-hub update`) | Not verified | [Proxmox VE](/guide/install-proxmox) |
| Kubernetes | Yes (StatefulSet) | Yes (DaemonSet) | Helm chart | New chart version | Not verified | [Kubernetes](/guide/install-kubernetes) |
| macOS, Linux (Homebrew); Windows (Scoop, WinGet) | No | Yes (Homebrew: command-line tool only) | Packages | The package manager | Not verified | [Package managers](/guide/install-packages) |
| FreeBSD (`amd64`) | No | Yes | Install script (`fetch`, rc.d service) | The agent replaces itself | Not verified | [FreeBSD](/guide/install-freebsd) |
| pfSense, OPNsense | No | Yes (the FreeBSD agent) | Install script, plus a start-at-boot step | The agent replaces itself | Not verified | [pfSense and OPNsense](/guide/install-pfsense-opnsense) |

Docker and the install script are available in every release. The other ways are available from OmniViewPlus v0.5.0 (FreeBSD and pfSense/OPNsense from v0.7.0); each page says what its release contains.

"Upgrades" says who replaces the program. The plain binaries of the install script and the hub in the Proxmox VE container replace themselves with signed releases. Every other way reports itself as a package or Docker install: the panel then shows when a new version is out, and `ovp-hub update` or `ovp-agent update` tells you how to upgrade on that platform instead of replacing anything.

## Verification status

The "Status" column repeats what each page says. Every platform page ends with a section that says whether the steps on that page have been carried out on a real device or an official image, and on which model or version. "Not verified" means exactly that: the packaging is built and checked automatically, but nobody has walked through the page on real hardware yet. Reports from your own setup are welcome as issues.

## Choosing a way to install

- **The hub needs to be always on** and reachable by all agents. A NAS, a home server, a Proxmox VE container or a small cloud machine all work. There is no hub package for routers: they rarely have the memory and storage that months of history need.
- **For the agent, prefer the platform's own package** where one exists. It registers the service the way the platform expects, and its settings and device identity are kept over system upgrades (on OpenWrt, a plain system upgrade removes the package itself, so install it again afterwards; see the OpenWrt page). Use the install script everywhere else. Homebrew provides only the command-line tool: to run the agent as a service on macOS or Linux, use the install script.
- **Install the agent only once per machine.** Two agents on the same machine identify as the same machine and get in each other's way.
