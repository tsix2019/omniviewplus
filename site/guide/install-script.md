# Install with the script

The hub serves two install scripts for the agent, with its own address already filled in:

- `https://<hub>/install.sh` for Linux, macOS and FreeBSD (POSIX `sh`)
- `https://<hub>/install.ps1` for Windows (PowerShell)

The easiest way to get a complete command is **Settings → Devices → Add device** in the panel.

## Agent on Linux and macOS

```sh
curl -fsSL https://mon.example.com/install.sh | sh -s -- --hub https://mon.example.com --token <token>
```

Run it as root. The script:

1. Detects the operating system, CPU architecture and service manager.
2. Downloads the matching agent from your hub (`/dl/`). If that fails it falls back to GitHub Releases.
3. Verifies the SHA-256 checksum of the download.
4. Runs the downloaded agent once to make sure it works on this machine.
5. Runs `ovp-agent install`, which copies the agent to its final location, writes the configuration file and registers the service.

On OpenWrt the script installs the packages `omniviewplus-agent` and, with LuCI, `luci-app-omniviewplus` from the signed OmniViewPlus package feed by default, and falls back to the steps above when it cannot. `--no-feed` asks for the steps above directly. See [OpenWrt, ImmortalWrt and iStoreOS](/guide/install-openwrt).

### What the checksum protects against

- From your hub, the script checks the file against the hub's `/dl/SHA256SUMS`. The hub generates that list itself and does not sign it, so this guards against damaged downloads but trusts the hub. Give the hub an `https` address (`OVP_PUBLIC_URL`), otherwise anyone on the network path can swap both files.
- From GitHub, the script checks the release's `SHA256SUMS`. The signature file `SHA256SUMS.sig` is not checked by the script, so a download mirror you pass with `--github-mirror` has to be one you trust. `ovp-agent update` does check the signature, and so does an agent of v0.4 or later for an upgrade pushed from the panel (see [Signed pushed upgrades](/guide/update-checks#signed-push)).
- For `https`, the script uses `curl`, GNU `wget` or `uclient-fetch`, which verify certificates. It refuses BusyBox `wget` unless you pass `--insecure-download`, which accepts the risk of an unverified connection.

### Tested platforms

The systemd and Docker paths are exercised by CI and automated tests. The Windows service, launchd, procd, OpenRC and FreeBSD rc.d install paths have not yet been tested on real systems for this release. On OpenWrt, this holds for both the install from the package feed, which an automated test runs in OpenWrt x86_64 containers, and the plain binary: neither has been tested on a real router (see [Verification status](/guide/install-openwrt#verification-status)). Reports are welcome: please open an issue.

### Script options

| Option | Meaning |
|---|---|
| `--hub <url>` | Address of the hub. Defaults to the hub that served the script |
| `--token <token>` | Device token, created with **Add device**. Also read from the `OVP_TOKEN` environment variable |
| `--enroll-token <token>` | Enrollment token, for registering many machines with one command. Also read from `OVP_ENROLL_TOKEN` |
| `--name <name>` | Display name used when the device registers for the first time |
| `--github-mirror <prefix>` | Download mirror prefix used when falling back to GitHub |
| `--no-service` | Install the binary but do not register a service (on OpenWrt: no packages either) |
| `--no-feed` | OpenWrt: install the plain binary and its own service `/etc/init.d/ovp-agent` instead of the packages from the OmniViewPlus feed |
| `--feed-url <url>` | OpenWrt: use this copy of the package feed instead of `https://tsix2019.github.io/omniviewplus/openwrt`. Only `https`; its key must still be the one pinned in the script, and the script stops instead of falling back to the plain binary |
| `--enable-docker` | Let the agent use the container runtime socket, for container metrics and logs. systemd only. Makes the agent root-equivalent; see [Access to containers and SMART data](/reference/agent-config#privileges) |
| `--enable-smart` | Let the agent read SMART data with `smartctl`. systemd only. Makes the agent root-equivalent; see [Access to containers and SMART data](/reference/agent-config#privileges) |
| `--disable-docker`, `--disable-smart` | Take a grant back. The choice is kept in the configuration file, so a run without any of these options keeps the earlier grant |
| `--enable-journal` | Let the agent's service user read the system journal (adds the `systemd-journal` group), for the Logs tab; the hub may ask for logs only if the agent also has `OVP_SYSTEM_LOGS=true`. systemd only. Gives access to every system log but does not make the agent root-equivalent; see [System logs](/reference/agent-config#system-logs). `--enable-journal=false` and `--disable-journal` take it back |
| `--probe-write` | Let multistep probes send `POST`, `PUT` and `DELETE` requests, request bodies and extracted values; without it they send only `GET` and `HEAD`. Applies on every service manager. `--probe-write=false` turns it off again; a run without the option keeps the stored choice. See [Write requests in probes](/reference/agent-config#probe-write) |
| `--insecure-download` | Allow `https` downloads with BusyBox `wget`, which does not verify certificates. Not recommended |
| `--dry-run` | Print what would be done without changing anything |
| `--uninstall` | Remove the service and the agent without running the installed binary. The configuration file, the state directory and the service user are kept. On OpenWrt it removes the packages, the feed and its key, and keeps `/etc/config/omniviewplus`, `/etc/omniviewplus` and `/etc/ovp-agent` |
| `--purge` | OpenWrt only, with `--uninstall`: also remove `/etc/config/omniviewplus`, `/etc/omniviewplus` and `/etc/ovp-agent`, with the device token. Elsewhere the script refuses it; remove the configuration file and the state directory by hand |

### Containers and SMART data

Under systemd the agent runs as an unprivileged user and cannot reach the Docker socket or the disks, so containers and SMART are reported as not supported until you allow it. Both permissions are opt-in, because each makes the agent's service user root-equivalent:

```sh
curl -fsSL https://mon.example.com/install.sh | sh -s -- --hub https://mon.example.com --token <token> --enable-docker --enable-smart
```

To take them back, run the script again with `--disable-docker` and/or `--disable-smart`. Run without these options, the script keeps what the configuration file says. The options only change systemd units: under OpenRC the agent gets neither permission, and under procd and launchd it runs as root anyway. Details, including NVMe disks, are in [Access to containers and SMART data](/reference/agent-config#privileges).

### Upgrading an agent from a development build {#upgrade-from-v01}

v0.4.0 is the first public release; a first install needs nothing from this section. It is for an agent installed from an earlier development build, built from source before the containers and SMART collectors were added. An upgrade pushed from the panel, or `ovp-agent update`, replaces only the agent binary. The service definition stays as that earlier install wrote it. The new collectors run anyway, and those that need no extra permission, such as temperatures, most GPUs, pools and services, start reporting. For container metrics and logs, and for SMART data, re-run the install script on that machine with `--enable-docker` or `--enable-smart`. That is the only way to get the permissions into the systemd unit. The script asks for a token as on a first install (`--token`, `--enroll-token` or `OVP_TOKEN`), but do not use the command of **Add device**, which would create a second device for the machine: use **New token** on the device's row or an enrollment token of the device's group, as described in [Switching an existing install](#switch-to-root-layout). See [One command for many machines](#one-command-for-many-machines) for what a second run with an enrollment token does.

Keep this in mind if you later roll the agent back to such a build: see [Configuration files and older agents](/reference/agent-config#older-agents).

### Keeping a token out of the process list

A token given as `--token` or `--enroll-token` is part of the command line, and other users on the machine can see command lines in the process list while the script runs. This is also true for `sudo OVP_TOKEN=<token> sh ...`, because sudo receives the token as an argument. The script itself hands the token to `ovp-agent install` through the environment, not through arguments.

To keep the token out of every command line, put it in your own environment and ask sudo to pass it on (sudo 1.8.21 or later):

```sh
read -rs OVP_TOKEN && export OVP_TOKEN; echo
curl -fsSL https://mon.example.com/install.sh | sudo --preserve-env=OVP_TOKEN sh -s -- --hub https://mon.example.com
```

`read -s` is a bash feature. In `sh`, `dash` or BusyBox `ash`, turn off the terminal echo yourself:

```sh
stty -echo; read -r OVP_TOKEN; stty echo; echo
export OVP_TOKEN
```

In a root shell, export `OVP_TOKEN` and run `sh -s -- --hub ...` without sudo. Typing `export OVP_TOKEN=<token>` works too but leaves the token in your shell history.

### Service managers

| System | Service definition | Runs as |
|---|---|---|
| systemd | `/etc/systemd/system/ovp-agent.service`, with hardening options, and the [upgrade helper](#upgrade-helper) units `ovp-agent-upgrade.path` and `ovp-agent-upgrade.service` | dedicated user `ovp-agent`; the upgrade helper runs as `root` |
| OpenRC | `/etc/init.d/ovp-agent` | dedicated user `ovp-agent` |
| procd (OpenWrt, plain binary) | `/etc/init.d/ovp-agent`, with respawn | `root` |
| procd (OpenWrt, package) | `/etc/init.d/omniviewplus` from the package `omniviewplus-agent`, with respawn | `root` |
| launchd (macOS) | `/Library/LaunchDaemons/com.tsix2019.omniviewplus.agent.plist` | `root` |
| rc.d (FreeBSD) | `/usr/local/etc/rc.d/ovp_agent`, which runs the agent under `daemon(8)`; see [FreeBSD](/guide/install-freebsd) | dedicated user `ovp-agent` |

### Where the files go

| System | Agent binary | Configuration file | State directory |
|---|---|---|---|
| systemd | `/opt/ovp-agent/ovp-agent`, owned by `root` (also linked as `/usr/local/bin/ovp-agent`) | `/etc/ovp-agent/config.yaml` | `/var/lib/ovp-agent`, with the upgrade helper's spool `/var/lib/ovp-agent/upgrade` |
| OpenRC | `/opt/ovp-agent/ovp-agent`, owned by the service user (also linked as `/usr/local/bin/ovp-agent`) | `/etc/ovp-agent/config.yaml` | `/var/lib/ovp-agent` |
| procd (OpenWrt, plain binary) | `/usr/bin/ovp-agent` | `/etc/ovp-agent/config.yaml` | `/etc/ovp-agent` (so that it survives a reboot) |
| procd (OpenWrt, package) | `/usr/bin/ovp-agent` | `/etc/config/omniviewplus` (UCI) | `/etc/omniviewplus` |
| launchd (macOS) | `/usr/local/bin/ovp-agent` | `/usr/local/etc/ovp-agent/config.yaml` | `/usr/local/var/ovp-agent` |
| rc.d (FreeBSD) | `/opt/ovp-agent/ovp-agent`, owned by the service user (also linked as `/usr/local/bin/ovp-agent`) | `/usr/local/etc/ovp-agent/config.yaml` | `/var/db/ovp-agent` |

The configuration file holds the token, so it is readable only by `root` and, on systemd and OpenRC, by the service user. If the system has no supported service manager, `ovp-agent install` stops with a message; run `ovp-agent run` from your own supervisor in that case.

### The upgrade helper on systemd {#upgrade-helper}

From v0.4 on, a systemd install keeps the agent's program out of the service user's reach: `/opt/ovp-agent` and `/opt/ovp-agent/ovp-agent` belong to `root` (mode `0755`), and the agent, which runs as `ovp-agent`, cannot change them. A pushed upgrade goes through a privileged helper instead:

1. The agent verifies the upgrade as usual (see [Signed pushed upgrades](/guide/update-checks#signed-push)), then puts the new binary, `SHA256SUMS`, `SHA256SUMS.sig` and a request into its spool, `<state_dir>/upgrade` (`/var/lib/ovp-agent/upgrade`, mode `0700`).
2. `ovp-agent-upgrade.path` notices the request and starts `ovp-agent-upgrade.service`, a root oneshot. Before anything else, that unit checks with `sh` and `stat` that `/opt/ovp-agent` and the binary belong to root, are not symlinks and are writable only by root; otherwise it refuses to run.
3. It runs the installed, root-owned binary as `ovp-agent upgrade-helper`. The helper trusts nothing in the spool: it verifies the signature with its own built-in key, accepts only the file of exactly the requested, newer version for this machine, copies it into `/opt/ovp-agent` and checks the hash of what it copied, then replaces the binary and keeps the old one as `ovp-agent.bak`.
4. The agent restarts into the new version. Its confirmation, or the rollback after 60 seconds without the hub's acceptance, goes through the helper the same way.

The helper unit has no network, only the capability `CAP_DAC_OVERRIDE` (to enter the spool) and may write only `/opt/ovp-agent` and the state directory. The helper needs the release key: a development build (placeholder key) installed under systemd receives no pushed upgrades at all, and the helper refuses every request to install one.

OpenRC and Windows keep the earlier layout, in which the service account owns the program directory and replaces the binary itself (see [Running the agent as root](#root-and-force)). procd and launchd run the agent as root anyway and are unchanged.

#### Switching an existing install {#switch-to-root-layout}

This applies only to an agent installed under systemd from a development build before v0.4.0, the first public release. Such an agent keeps its old layout after a pushed upgrade: a pushed upgrade never changes the layout. To switch, first upgrade the hub to v0.4.0 or later, then run the install command again on the machine. The script needs a token, and the command of **Add device** is the wrong one here: it creates a new device, so the machine would then appear twice. Use one of these instead:

- **New token** on the device's row under **Settings → Devices**. It issues a new token for this device and shows the install commands with it. The old token stops working at once, so the agent stays disconnected until you run the new command on the machine; run it right away.
- An enrollment token of the device's current group, with `--enroll-token`. The hub recognises the machine by its fingerprint and keeps the device; one use of the token is spent (see [One command for many machines](#one-command-for-many-machines)).

The same applies whenever this page says to run the install command again. The script downloads and verifies the agent from the hub and runs its `install`, which:

- makes `/opt/ovp-agent` root's and sets it to `0755`, then deletes only what the agent itself leaves there (`ovp-agent.bak`, `ovp-agent.failed` and temporary files); the binary is replaced with a fresh root-owned copy;
- creates the spool `<state_dir>/upgrade` for the service user without following symlinks;
- writes and enables the two helper units, and restarts the agent.

`--dry-run` says so: "make /opt/ovp-agent and the binary root's, and register the upgrade helper units". If `/opt/ovp-agent` holds anything else, for example a `.ovp-update-*` directory left by an interrupted `ovp-agent update`, the install stops and names it, with instructions to remove it by hand safely; do that, then run the install again.

- **Do not change the ownership of `/opt/ovp-agent` by hand** (for example with `chown -R root`): run the install command again. It converts the directory without walking through anything the service user could swap for a symlink, refuses what it did not create, and sets up the spool and the units, which a `chown` does not.
- **Do not run the install command of a hub from a development build before v0.4.0 on a machine with the root-owned layout.** The older installer gives `/opt/ovp-agent` back to the service user. The helper unit then refuses to run (its journal says that `/opt/ovp-agent` must belong to root), and pushed upgrades stop until you run the current install command again.

#### Troubleshooting

```sh
systemctl status ovp-agent-upgrade.path ovp-agent-upgrade.service
journalctl -u ovp-agent-upgrade
```

The helper logs every request and its result. A push that the helper does not answer within 2 minutes fails with "the upgrade helper did not answer within 2 minutes".

The path unit starts the helper at most 10 times a minute, and the helper service accepts at most 10 starts a minute. The agent writes one request per upgrade, confirmation or rollback, so these limits are only reached when the spool is flooded or broken, for example when its owner or mode was changed. The unit then fails with `trigger-limit-hit` or `start-limit-hit`, and pushed upgrades stop. While it is locked out, an upgrade the helper already made cannot be confirmed either: the agent keeps the backup, and every further push only restarts the agent, which then tries to confirm again, instead of upgrading it. To recover, fix the cause (running the install command again repairs the spool), wait a minute, then run:

```sh
systemctl reset-failed ovp-agent-upgrade.path ovp-agent-upgrade.service
systemctl start ovp-agent-upgrade.path
```

`systemctl cat ovp-agent-upgrade.path` shows the same steps. `reset-failed` alone, within that minute, does not clear the limit.

### Running the agent as root {#root-and-force}

Who owns the binary depends on the service manager:

- **systemd (v0.4 and later):** root owns `/opt/ovp-agent` and the binary, so the installed binary can be run as root: `install`, `uninstall`, `update` and `diagnose` work with `sudo /opt/ovp-agent/ovp-agent ...`.
- **OpenRC, and systemd installs made before v0.4 that have not been switched:** `/opt/ovp-agent` and the binary in it belong to the `ovp-agent` service user, so that the agent can upgrade itself. This also means that an attacker who takes over the agent service can replace that binary, and if root runs it afterwards, the replacement runs as root. Never run the installed binary as root there.

To help with that, `ovp-agent install`, `ovp-agent uninstall`, `ovp-agent update` and `ovp-agent diagnose` check the file they run from when they are started as root. (`diagnose` does not need root, but it runs the same binary.) The file and its directory must belong to root and must not be writable by their group or by other users. If they are not, the command stops and explains why. Under OpenRC, and in a systemd install that has not been switched, the installed `/opt/ovp-agent/ovp-agent` never passes this check, by design; under systemd the refusal tells you to run the install command again, which [switches](#switch-to-root-layout) the install to the root-owned layout. Use these instead:

- To install, reinstall or repair the service, run the install script again. It downloads and verifies a fresh copy, which belongs to root, and runs that copy.
- To uninstall, use `install.sh --uninstall` (below). The script stops and removes the service itself and never runs the installed binary.
- To upgrade on the command line under OpenRC, run the update as the service user, which owns the binary, then restart the service: `sudo -u ovp-agent /opt/ovp-agent/ovp-agent update`, then `rc-service ovp-agent restart`. Upgrades pushed from the panel need neither.
- To diagnose, run `diagnose` as the service user too: `sudo -u ovp-agent /opt/ovp-agent/ovp-agent diagnose`. That is also the way to see what the service sees under systemd.

Give the full path `/opt/ovp-agent/ovp-agent`: on RHEL and similar systems `sudo` looks commands up only in its `secure_path`, which leaves out `/usr/local/bin`. Where `sudo` is not installed, use `su -s /bin/sh ovp-agent -c '<command>'` instead. The service user has no login shell, so `su` needs `-s /bin/sh`. `doas -u ovp-agent <command>` works too where `doas` is set up to permit root, which it usually is not by default.

`--force` turns the refusal into a warning. It exists for a binary you have checked yourself, for example a release you downloaded, verified against `SHA256SUMS` and unpacked as your own user, so that the file belongs to you rather than to root. Do not use it with the installed binary.

The check runs inside the binary, so it cannot stop a binary that has already been replaced. It makes sure that the commands and scripts documented here never run the service user's file as root. Under procd the agent runs as root, and its binary and directory belong to root, so the check passes. The same holds on macOS when `/usr/local/bin` belongs to root. A root-owned `/usr/local/bin` that the `admin` group can write to is accepted as well, because members of `admin` can become root anyway. With Homebrew on an Intel Mac, though, `/usr/local/bin` usually belongs to the user who installed Homebrew. The check then refuses the installed binary, so remove the agent with `install.sh --uninstall`. Keep in mind that this user can replace the binary that launchd runs as root.

### Uninstall

```sh
curl -fsSL https://mon.example.com/install.sh | sh -s -- --uninstall
```

The script stops and removes the service with the service manager (`systemctl`, `rc-service` and `rc-update`, the init script on OpenWrt, or `launchctl`), then deletes the binaries and `/opt/ovp-agent`. Under systemd it stops and removes the upgrade helper units first. It does not run the installed `ovp-agent`. A root-owned `/opt/ovp-agent` (systemd from v0.4 on) is deleted directly, unless another account can write to a directory inside it; the script then stops and names it. Under OpenRC, and in a systemd install that has not been switched, root never walks through `/opt/ovp-agent`, because the service user owns it and could swap a directory in it for a symlink while it is being deleted. Instead, the script deletes the contents as the `ovp-agent` user (through `su`), so a swapped link can only reach files that user could delete anyway. Root then removes the empty directory. If anything is left, such as a file the service user cannot delete, the script names it and stops, and you remove it by hand. It stops the same way when `su` is missing. To remove the directory by hand, either kill every process of the `ovp-agent` user first (`pkill -KILL -u ovp-agent`, then check that `pgrep -u ovp-agent` prints nothing) and delete it as root, or empty it as the `ovp-agent` user, who can only empty it, not remove it, and then run `rmdir /opt/ovp-agent` as root. Do not run a plain `sudo rm -rf /opt/ovp-agent` while those processes may still run, because that brings the symlink race back.

On OpenWrt with the package installed, the script stops the service `/etc/init.d/omniviewplus` and removes the packages with opkg or apk, then the OmniViewPlus feed, its key and the lines it added to `/etc/sysupgrade.conf`, and a plain binary install next to it. On OpenWrt it keeps `/etc/config/omniviewplus`, `/etc/omniviewplus` and `/etc/ovp-agent`, so that a new install is the same device; `--uninstall --purge` removes them as well, with the device token. See [Uninstall](/guide/install-openwrt#uninstall) on the OpenWrt page.

### Moving to the OpenWrt package {#openwrt-package}

From v0.5.0 on, OpenWrt has a package, `omniviewplus-agent`. It is configured in `/etc/config/omniviewplus`, runs as the service `/etc/init.d/omniviewplus` and keeps its state in `/etc/omniviewplus`. An agent set up with this script with `--no-feed`, with an earlier version of this script or with `ovp-agent install` uses `/etc/init.d/ovp-agent` and `/etc/ovp-agent` instead. Two agents would report the router twice, so the package's service does not start while `/etc/init.d/ovp-agent` is enabled or still running; `logread -e omniviewplus` shows why.

The install script makes the move for you: run it again on the router with the same `--hub`, without `--no-feed`. It needs no token, because the router keeps its device token. It stops and disables the old service, copies `state.json` and `machine-id` to `/etc/omniviewplus`, renames `/etc/ovp-agent/config.yaml` to `config.yaml.replaced-by-package` and installs the package; if that fails, it puts the old install back. The details, including what to do when the flash is too small for both, are in [Moving from a script install](/guide/install-openwrt#from-script-install).

To move by hand instead, and keep the device and its history, run this before you install the package:

```sh
/etc/init.d/ovp-agent stop
mkdir -p /etc/omniviewplus
for f in state.json machine-id; do
  [ -f /etc/ovp-agent/$f ] && cp -p /etc/ovp-agent/$f /etc/omniviewplus/
done
/usr/bin/ovp-agent uninstall
```

`ovp-agent uninstall` removes `/etc/init.d/ovp-agent` and `/usr/bin/ovp-agent` and keeps `/etc/ovp-agent`. Then install the package and give it the same hub address as before, because the saved token only applies to that address:

```sh
uci set omniviewplus.main.hub='https://mon.example.com'
uci set omniviewplus.main.enabled='1'
uci commit omniviewplus
/etc/init.d/omniviewplus restart
```

If `/etc/ovp-agent/config.yaml` has a `token:` line, the agent used a device token rather than an enrollment token: set the same value with `uci set omniviewplus.main.token=...` as well. Once the device shows as online in the panel, delete `/etc/ovp-agent`.

If the package is already installed, `ovp-agent uninstall` refuses to run, because the binary now belongs to the package. Copy `state.json` and `machine-id` as above, then remove the old service by hand and start the package's service:

```sh
/etc/init.d/ovp-agent stop
/etc/init.d/ovp-agent disable
rm /etc/init.d/ovp-agent
/etc/init.d/omniviewplus start
```

The package is built for x86_64, aarch64, ARMv7 with an FPU, mipsel, mips, riscv64 and 32-bit x86 with SSE2 (the `x86/generic` target). There is none for ARMv7 targets without an FPU, such as `bcm53xx` (Netgear R7000, ASUS RT-AC68U and similar), nor for the `x86/legacy` and `x86/geode` targets: the agent binary cannot run on these processors. The agent binary takes about 11 MB of flash. The package feed holds only some of these package architectures; the list is on the [OpenWrt page](/guide/install-openwrt#supported-versions).

## Agent on Windows

Open PowerShell as Administrator and run the command shown by **Add device** for Windows. It looks like this (the panel fills in your hub address and the token):

```powershell
& ([scriptblock]::Create((irm https://mon.example.com/install.ps1))) -Hub https://mon.example.com -Token <token>
```

The script installs the agent to `%ProgramFiles%\OmniViewPlus\agent\` and registers the Windows service `OmniViewPlusAgent`. The configuration file and the state directory are under `%ProgramData%\OmniViewPlus\agent\`. It offers the same functions as `install.sh`, with PowerShell-style parameters: `-Hub`, `-Token`, `-EnrollToken`, `-Name`, `-GithubMirror`, `-NoService`, `-ProbeWrite`, `-Uninstall` and `-DryRun`. Windows agents are built for amd64 and arm64. Checksums are verified the same way as in `install.sh`.

`-ProbeWrite` is the counterpart of `--probe-write`: it lets multistep probes send write requests, `-ProbeWrite:$false` turns that off again, and leaving it out keeps the stored choice. With `-NoService` it has no effect and the script warns; set `probe_write` in `config.yaml` instead. Windows PowerShell 5.1 cannot pass `-ProbeWrite:$false` to a script started with `powershell -File install.ps1`; run the script as shown above, as a script block, or with PowerShell 7.

The service runs as its own virtual account, `NT SERVICE\OmniViewPlusAgent`. Windows manages this account, and no other service shares it. It may modify the program directory, which the self-upgrade needs, read the configuration file and write the state directory. Ordinary users can do neither. Reinstalling over an agent from an earlier version, which ran as `LocalService`, moves the service to the new account and removes the `LocalService` permission from the program directory. An upgrade pushed from the panel does not change the account, so such an agent keeps running as `LocalService` until you run `install.ps1` again.

The upgrade helper of systemd does not exist on Windows: the layout is unchanged. Because the service account may modify the program directory, the same rule as for OpenRC applies: from an elevated prompt, `ovp-agent.exe install`, `uninstall`, `update` and `diagnose` refuse to run from `%ProgramFiles%\OmniViewPlus\agent\` unless you pass `--force` (see [Running the agent as root](#root-and-force)). Run `diagnose` from a prompt that is not elevated instead. Only administrators and the service may read `config.yaml`, so point it at an empty configuration: `& 'C:\Program Files\OmniViewPlus\agent\ovp-agent.exe' diagnose --config NUL`. Run `install.ps1` again to reinstall or to get the newest agent from your hub. `-Uninstall` stops and deletes the service through the service manager and does not run the installed `ovp-agent.exe`.

A token typed into the command is stored in the PowerShell history and, where script block logging is on, in the event log. To avoid that, set it in the environment first and leave the parameter out:

```powershell
$env:OVP_TOKEN = Read-Host -Prompt 'device token'
& ([scriptblock]::Create((irm https://mon.example.com/install.ps1)))
```

## One command for many machines

1. Click **New enrollment token** under **Settings → Devices**. You can give it a validity in days (`0` never expires), a maximum number of uses (`0` is unlimited) and a group that new devices join.
2. Use the command with `--enroll-token` on every machine:

   ```sh
   curl -fsSL https://mon.example.com/install.sh | sh -s -- --hub https://mon.example.com --enroll-token <token>
   ```

On first contact the hub creates the device and issues it a device token of its own, which the agent stores in its state directory. The hub recognises a machine by a fingerprint, so running the command twice on one machine does not create a second device. Running it again on a machine the hub already knows needs a usable token of the device's current group, one that has not expired and has a use left, and it uses up one of the token's uses, like enrolling a new machine. A spent or expired token, or one of another group, is refused, and the agent then tries again only every 5 minutes. If the device was moved to another group, use a token of that group.

## Check an installation

```sh
ovp-agent version    # version and contact information
ovp-agent diagnose   # one collection run of every collector, and what this platform does not support
```

`ovp-agent diagnose` is the first thing to run when a metric is missing. On systemd and OpenRC, run it as the service user to see what the service sees: `sudo -u ovp-agent /opt/ovp-agent/ovp-agent diagnose`. Your own user cannot read the configuration file, which holds the token, so as that user point `diagnose` at an empty configuration: `ovp-agent diagnose --config /dev/null`. `diagnose` needs no token; add `--collectors` if your configuration file sets them. Run as root, it refuses the service user's binary (see [Running the agent as root](#root-and-force)). The agent's settings are described in [Agent configuration](/reference/agent-config).

## Hub without Docker

### With the systemd install script

The repository contains `deploy/install-hub.sh`, which installs `ovp-hub` as a systemd service on Linux (amd64, arm64 or armv7). Download it from a release tag (`v0.5.0` here; use the newest release), never from a branch, read it, then run it as root:

```sh
curl -fsSLO https://raw.githubusercontent.com/tsix2019/omniviewplus/v0.5.0/deploy/install-hub.sh
less install-hub.sh
sudo sh install-hub.sh
```

It downloads the latest release, verifies it (below), installs it to `/opt/ovp-hub` with the data directory `/var/lib/ovp-hub`, creates the `ovp-hub` user, and starts the `ovp-hub` service. Settings go in `/etc/ovp-hub/ovp-hub.env`, which the script creates with commented-out examples; restart the service after editing it. Running the script again upgrades. Options:

| Option | Meaning |
|---|---|
| `--github-mirror URL` | Prefix for GitHub download URLs. The release is still looked up at `api.github.com`, and the signature must verify (below) |
| `--version X.Y.Z` | Install this release instead of the latest; a leading `v` is accepted. Needed with `--github-mirror` when `api.github.com` cannot be reached |
| `--uninstall` | Stop and remove the service and the program files. `/opt/ovp-hub` belongs to the `ovp-hub` user, so the script deletes its contents as that user and then removes the emptied directory as root, and names anything it could not remove |
| `--purge` | With `--uninstall`: also delete the data directory, in the same way, and the whole settings directory `/etc/ovp-hub`, including any certificate, key or other file you put next to `ovp-hub.env` |
| `--dry-run` | Print what would be done without changing anything, including whether this host's OpenSSL could verify the signature for a mirror install |

When the script is done, open `http://<this-host>:4399` and create the administrator. The setup wizard asks for a one-time setup code: `sudo cat /var/lib/ovp-hub/setup-code`, or the line containing `setup_code=` in `journalctl -u ovp-hub`. The script prints both places when it finishes. Every restart makes a new code until the administrator exists; see the [FAQ](/guide/faq).

#### How the script verifies the release {#hub-signature}

1. It asks `https://api.github.com/repos/tsix2019/omniviewplus/releases/latest` for the latest release tag, directly and never through the mirror, unless `--version` names the release. Without a mirror, if the API cannot be reached, it warns and takes the newest hub archive listed under `releases/latest` instead; with a mirror it stops and asks for `--version`.
2. It downloads `SHA256SUMS` and `SHA256SUMS.sig` of that release (through the mirror if given) and verifies the Ed25519 signature with the release key embedded in the script, using `openssl pkeyutl -verify -rawin`. That needs OpenSSL 3.0 or newer; before trusting `openssl`, the script checks it against a built-in test signature.
3. `SHA256SUMS` must list exactly `ovp-hub_<version>_linux_<arch>.tar.gz` of the release from step 1, so a mirror cannot hand over an older signed release instead.
4. The archive must match its SHA-256 line.

What happens when the signature cannot be checked:

| Situation | Without `--github-mirror` | With `--github-mirror` |
|---|---|---|
| The script has no real release key yet (the placeholder) | Logs "no release key is embedded in this script; skipping the SHA256SUMS signature check" and installs, checking SHA-256 over HTTPS from github.com | Refuses: "release key not set". Until the maintainer has generated the real key, mirror installs are not possible |
| No `openssl`, or one older than 3.0 (OpenSSL 1.1.1 lacks `-rawin`: Debian 11, Ubuntu 20.04, RHEL 8 and its rebuilds; BusyBox and slim images have none) | Warns and checks SHA-256 only | Refuses, and names the ways out (below). There is no option to skip the check |
| The signature does not match | Refuses | Refuses |

OpenSSL 3 is installed by default on Debian 12, Ubuntu 22.04 and later and RHEL 9; on Alpine 3.17 or later, run `apk add openssl` first.

For a mirror install on a host that cannot verify, the ways out are: run without `--github-mirror`; install or upgrade to OpenSSL 3.0 or newer; or verify by hand on another machine and install the archive by hand, as follows.

1. On a machine with OpenSSL 3, download the release's `SHA256SUMS`, `SHA256SUMS.sig` and `ovp-hub_<version>_linux_<arch>.tar.gz`. Save the release public key as `release-key.pem`, taking `install-hub.sh` from the repository you trust, not from the mirror. The key is the value of `RELEASE_KEY_PEM` between `# BEGIN OVP RELEASE KEY` and `# END OVP RELEASE KEY`; strip the shell quoting (`RELEASE_KEY_PEM='` and the closing `'`), so that the file holds only the lines from `-----BEGIN PUBLIC KEY-----` to `-----END PUBLIC KEY-----`. This does it:

   ```sh
   sed -n "/^RELEASE_KEY_PEM='/,/-----END PUBLIC KEY-----'/{s/^RELEASE_KEY_PEM='//;s/'\$//;p;}" install-hub.sh > release-key.pem
   ```

   In a checkout of the release tag, `go run ./internal/ghrelease/cmd/relsign pem > release-key.pem` writes the same file.
2. Verify the signature, check that the list names the version you want, and check the archive:

   ```sh
   openssl base64 -d -A -in SHA256SUMS.sig -out SHA256SUMS.sig.bin
   openssl pkeyutl -verify -pubin -inkey release-key.pem -rawin -in SHA256SUMS -sigfile SHA256SUMS.sig.bin
   grep ' ovp-hub_<version>_linux_<arch>.tar.gz$' SHA256SUMS
   sha256sum --check --ignore-missing SHA256SUMS
   ```

   `pkeyutl` must print "Signature Verified Successfully" and exit with status 0, and `sha256sum` must report the archive as `OK`. Stop if any of them fails.
3. Copy the archive and `SHA256SUMS` to the hub machine. There, as root and in the directory that holds them, replace `<version>` and `<arch>` and run the block below as a whole: the parentheses run it in a subshell, so `set -e` stops the block at the first failing command without closing your shell. It copies the archive into a fresh temporary directory, checks the SHA-256 of that copy against `SHA256SUMS` and unpacks that same copy, so the file checked is the file installed; it stops if the archive lacks `ovp-hub` or `deploy/ovp-hub.service`, and the temporary directory is removed at the end. On a first install:

   ```sh
   (
   set -e
   f=ovp-hub_<version>_linux_<arch>.tar.gz
   [ ! -e /opt/ovp-hub ] || { echo "/opt/ovp-hub exists: use the upgrade steps" >&2; exit 1; }
   x=$(mktemp -d)
   trap 'rm -rf "$x"' EXIT
   cp "$f" "$x/$f"
   line=$(grep " $f\$" SHA256SUMS)
   printf '%s\n' "$line" | (cd "$x" && sha256sum -c -)
   tar -xzf "$x/$f" -C "$x"
   [ -f "$x/ovp-hub" ] && [ -f "$x/deploy/ovp-hub.service" ] || { echo "$f lacks ovp-hub or deploy/ovp-hub.service" >&2; exit 1; }
   id ovp-hub >/dev/null 2>&1 || useradd --system --user-group --home-dir /var/lib/ovp-hub --no-create-home --shell /usr/sbin/nologin ovp-hub
   mkdir -p /opt/ovp-hub /etc/ovp-hub /var/lib/ovp-hub
   chmod 0700 /var/lib/ovp-hub
   chown ovp-hub:ovp-hub /var/lib/ovp-hub
   install -m 0755 -o ovp-hub -g ovp-hub "$x/ovp-hub" /opt/ovp-hub/ovp-hub
   if [ -d "$x/agents" ]; then cp -R "$x/agents" /opt/ovp-hub/agents; fi
   chown -R -h ovp-hub:ovp-hub /opt/ovp-hub
   ln -sf /opt/ovp-hub/ovp-hub /usr/local/bin/ovp-hub
   install -m 0644 "$x/deploy/ovp-hub.service" /etc/systemd/system/ovp-hub.service
   systemctl daemon-reload
   systemctl enable --now ovp-hub.service
   )
   ```

   On Alpine without `useradd`, create the user with `addgroup -S ovp-hub` and `adduser -S -D -H -h /var/lib/ovp-hub -s /sbin/nologin -G ovp-hub ovp-hub`. Settings go into `/etc/ovp-hub/ovp-hub.env` as above (create it with mode `0640`, owner `root:ovp-hub`).

   To upgrade an existing install by hand, never copy into `/opt/ovp-hub`: the service user owns it and could have put a symlink there, which `cp` or `install` would follow. Do what the script does: prepare the files in a root-owned directory next to it, move them in by rename, and install the new systemd unit:

   ```sh
   (
   set -e
   f=ovp-hub_<version>_linux_<arch>.tar.gz
   x=$(mktemp -d)
   trap 'rm -rf "$x"' EXIT
   cp "$f" "$x/$f"
   line=$(grep " $f\$" SHA256SUMS)
   printf '%s\n' "$line" | (cd "$x" && sha256sum -c -)
   tar -xzf "$x/$f" -C "$x"
   [ -f "$x/ovp-hub" ] && [ -f "$x/deploy/ovp-hub.service" ] || { echo "$f lacks ovp-hub or deploy/ovp-hub.service" >&2; exit 1; }
   stage=$(mktemp -d /opt/.ovp-hub-stage.XXXXXX)
   trap 'rm -rf "$x" "$stage"' EXIT
   install -m 0755 -o ovp-hub -g ovp-hub "$x/ovp-hub" "$stage/ovp-hub"
   mv -fT "$stage/ovp-hub" /opt/ovp-hub/ovp-hub
   if [ -d "$x/agents" ]; then
     cp -R "$x/agents" "$stage/agents"
     chown -R -h ovp-hub:ovp-hub "$stage/agents"
     if [ -e /opt/ovp-hub/agents ] || [ -L /opt/ovp-hub/agents ]; then
       mv -T /opt/ovp-hub/agents "$stage/old-agents"
     fi
     mv -T "$stage/agents" /opt/ovp-hub/agents
   fi
   install -m 0644 "$x/deploy/ovp-hub.service" /etc/systemd/system/ovp-hub.service
   systemctl daemon-reload
   systemctl restart ovp-hub.service
   )
   ```

   Once a hub is installed, `ovp-hub update` verifies releases with its own built-in key, also through a mirror, so only the first install needs this.

The check guards against a mirror and against a changed download. It does not protect a host without a working OpenSSL 3 that installs without a mirror: there the script relies on HTTPS to github.com and SHA-256, as before v0.4, and says so in its warning. If that matters to you, install OpenSSL 3 or verify by hand.

### By hand

1. Download `ovp-hub_<version>_<os>_<arch>.tar.gz` (`.zip` for Windows) and `SHA256SUMS` from the [releases page](https://github.com/tsix2019/omniviewplus/releases). The hub is built for Linux (amd64, arm64, armv7), Windows (amd64) and macOS (amd64, arm64).
2. Verify the download:

   ```sh
   sha256sum --check --ignore-missing SHA256SUMS
   ```

3. Unpack it and start the hub. The default data directory needs write access; choose another one if you are not root:

   ```sh
   ./ovp-hub serve --data-dir ./data
   ```

   Until the administrator exists, the hub logs a one-time setup code at startup (the line containing `setup_code=`) and writes it to `setup-code` in the data directory, here `./data/setup-code`. The setup wizard asks for it.

The archive also contains an `agents/` directory with the agent for every architecture. The hub imports it on start so install scripts can download agents from the hub. These agents come without their signed list; see [Where the hub gets the signed list](/guide/update-checks#signed-list).

The release also contains `SHA256SUMS.sig`, an Ed25519 signature of `SHA256SUMS`. `ovp-hub update`, `ovp-agent update`, `install-hub.sh` and, from v0.4 on, agents receiving a pushed upgrade verify it; to verify it by hand, follow [How the script verifies the release](#hub-signature). The agent install scripts do not.

By default the hub listens on `:4399` and keeps its data in `/var/lib/ovp-hub` on Linux. See [Hub configuration](/reference/hub-config) to change that, and the [`deploy/` directory](https://github.com/tsix2019/omniviewplus/tree/main/deploy) of the repository for a systemd unit and an nginx reverse-proxy example.

Behind a reverse proxy the hub needs `OVP_PUBLIC_URL` and `OVP_TRUSTED_PROXIES`, and the proxy has to allow the WebSocket upgrade on `/ws/agent` and not buffer `/api/v1/stream`. See [Behind a reverse proxy](/guide/install-docker#behind-a-reverse-proxy).
