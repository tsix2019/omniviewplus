# Install with the script

The hub serves two install scripts for the agent, with its own address already filled in:

- `https://<hub>/install.sh` for Linux and macOS (POSIX `sh`)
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

### What the checksum protects against

- From your hub, the script checks the file against the hub's `/dl/SHA256SUMS`. The hub generates that list itself and does not sign it, so this guards against damaged downloads but trusts the hub. Give the hub an `https` address (`OVP_PUBLIC_URL`), otherwise anyone on the network path can swap both files.
- From GitHub, the script checks the release's `SHA256SUMS`. The signature file `SHA256SUMS.sig` is not checked by the script, so a download mirror you pass with `--github-mirror` has to be one you trust. `ovp-agent update` does check the signature. An upgrade pushed from the panel is checked only against the checksum the hub announces.
- For `https`, the script uses `curl`, GNU `wget` or `uclient-fetch`, which verify certificates. It refuses BusyBox `wget` unless you pass `--insecure-download`, which accepts the risk of an unverified connection.

### Tested platforms

The systemd and Docker paths are exercised by CI and automated tests. The Windows service, launchd, procd and OpenRC install paths have not yet been tested on real systems for this release. Reports are welcome: please open an issue.

### Script options

| Option | Meaning |
|---|---|
| `--hub <url>` | Address of the hub. Defaults to the hub that served the script |
| `--token <token>` | Device token, created with **Add device**. Also read from the `OVP_TOKEN` environment variable |
| `--enroll-token <token>` | Enrollment token, for registering many machines with one command. Also read from `OVP_ENROLL_TOKEN` |
| `--name <name>` | Display name used when the device registers for the first time |
| `--github-mirror <prefix>` | Download mirror prefix used when falling back to GitHub |
| `--no-service` | Install the binary but do not register a service |
| `--enable-docker` | Let the agent use the container runtime socket, for container metrics and logs. systemd only. Makes the agent root-equivalent; see [Access to containers and SMART data](/reference/agent-config#privileges) |
| `--enable-smart` | Let the agent read SMART data with `smartctl`. systemd only. Makes the agent root-equivalent; see [Access to containers and SMART data](/reference/agent-config#privileges) |
| `--disable-docker`, `--disable-smart` | Take a grant back. The choice is kept in the configuration file, so a run without any of these options keeps the earlier grant |
| `--probe-write` | Let multistep probes send `POST`, `PUT` and `DELETE` requests, request bodies and extracted values; without it they send only `GET` and `HEAD`. Applies on every service manager. `--probe-write=false` turns it off again; a run without the option keeps the stored choice. See [Write requests in probes](/reference/agent-config#probe-write) |
| `--insecure-download` | Allow `https` downloads with BusyBox `wget`, which does not verify certificates. Not recommended |
| `--dry-run` | Print what would be done without changing anything |
| `--uninstall` | Remove the service and the agent without running the installed binary. The configuration file, the state directory and the service user are kept |

### Containers and SMART data

Under systemd the agent runs as an unprivileged user and cannot reach the Docker socket or the disks, so containers and SMART are reported as not supported until you allow it. Both permissions are opt-in, because each makes the agent's service user root-equivalent:

```sh
curl -fsSL https://mon.example.com/install.sh | sh -s -- --hub https://mon.example.com --token <token> --enable-docker --enable-smart
```

To take them back, run the script again with `--disable-docker` and/or `--disable-smart`. Run without these options, the script keeps what the configuration file says. The options only change systemd units: under OpenRC the agent gets neither permission, and under procd and launchd it runs as root anyway. Details, including NVMe disks, are in [Access to containers and SMART data](/reference/agent-config#privileges).

### Upgrading an agent from v0.1 {#upgrade-from-v01}

An upgrade pushed from the panel, or `ovp-agent update`, replaces only the agent binary. The service definition stays as the v0.1 install wrote it. The new collectors run anyway, and those that need no extra permission, such as temperatures, most GPUs, pools and services, start reporting. For container metrics and logs, and for SMART data, re-run the install script on that machine with `--enable-docker` or `--enable-smart`. That is the only way to get the permissions into the systemd unit. The script asks for a token as on a first install (`--token`, `--enroll-token` or `OVP_TOKEN`); see [One command for many machines](#one-command-for-many-machines) for what a second run with an enrollment token does.

Keep this in mind if you later roll the agent back to v0.1: see [Configuration files and older agents](/reference/agent-config#older-agents).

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
| systemd | `/etc/systemd/system/ovp-agent.service`, with hardening options | dedicated user `ovp-agent` |
| OpenRC | `/etc/init.d/ovp-agent` | dedicated user `ovp-agent` |
| procd (OpenWrt) | `/etc/init.d/ovp-agent`, with respawn | `root` |
| launchd (macOS) | `/Library/LaunchDaemons/com.tsix2019.omniviewplus.agent.plist` | `root` |

### Where the files go

| System | Agent binary | Configuration file | State directory |
|---|---|---|---|
| systemd, OpenRC | `/opt/ovp-agent/ovp-agent` (also linked as `/usr/local/bin/ovp-agent`) | `/etc/ovp-agent/config.yaml` | `/var/lib/ovp-agent` |
| procd (OpenWrt) | `/usr/bin/ovp-agent` | `/etc/ovp-agent/config.yaml` | `/etc/ovp-agent` (so that it survives a reboot) |
| launchd (macOS) | `/usr/local/bin/ovp-agent` | `/usr/local/etc/ovp-agent/config.yaml` | `/usr/local/var/ovp-agent` |

The configuration file holds the token, so it is readable only by `root` and, on systemd and OpenRC, by the service user. If the system has no supported service manager, `ovp-agent install` stops with a message; run `ovp-agent run` from your own supervisor in that case.

### Running the agent as root {#root-and-force}

On systemd and OpenRC, `/opt/ovp-agent` and the binary in it belong to the `ovp-agent` service user, so that the agent can upgrade itself. This also means that an attacker who takes over the agent service can replace that binary, and if root runs it afterwards, the replacement runs as root. Never run the installed binary as root.

To help with that, `ovp-agent install`, `ovp-agent uninstall`, `ovp-agent update` and `ovp-agent diagnose` check the file they run from when they are started as root. (`diagnose` does not need root, but it runs the same binary.) The file and its directory must belong to root and must not be writable by their group or by other users. If they are not, the command stops and explains why. The installed `/opt/ovp-agent/ovp-agent` never passes this check, by design. Use these instead:

- To install, reinstall or repair the service, run the install script again. It downloads and verifies a fresh copy, which belongs to root, and runs that copy.
- To uninstall, use `install.sh --uninstall` (below). The script stops and removes the service itself and never runs the installed binary.
- To upgrade on the command line, run the update as the service user, which owns the binary, then restart the service: `sudo -u ovp-agent /opt/ovp-agent/ovp-agent update`, then `systemctl restart ovp-agent` or `rc-service ovp-agent restart`. Upgrades pushed from the panel need neither.
- To diagnose, run `diagnose` as the service user too: `sudo -u ovp-agent /opt/ovp-agent/ovp-agent diagnose`.

Give the full path `/opt/ovp-agent/ovp-agent`: on RHEL and similar systems `sudo` looks commands up only in its `secure_path`, which leaves out `/usr/local/bin`. Where `sudo` is not installed, use `su -s /bin/sh ovp-agent -c '<command>'` instead. The service user has no login shell, so `su` needs `-s /bin/sh`. `doas -u ovp-agent <command>` works too where `doas` is set up to permit root, which it usually is not by default.

`--force` turns the refusal into a warning. It exists for a binary you have checked yourself, for example a release you downloaded, verified against `SHA256SUMS` and unpacked as your own user, so that the file belongs to you rather than to root. Do not use it with the installed binary.

The check runs inside the binary, so it cannot stop a binary that has already been replaced. It makes sure that the commands and scripts documented here never run the service user's file as root. Under procd the agent runs as root, and its binary and directory belong to root, so the check passes. The same holds on macOS when `/usr/local/bin` belongs to root. A root-owned `/usr/local/bin` that the `admin` group can write to is accepted as well, because members of `admin` can become root anyway. With Homebrew on an Intel Mac, though, `/usr/local/bin` usually belongs to the user who installed Homebrew. The check then refuses the installed binary, so remove the agent with `install.sh --uninstall`. Keep in mind that this user can replace the binary that launchd runs as root.

### Uninstall

```sh
curl -fsSL https://mon.example.com/install.sh | sh -s -- --uninstall
```

The script stops and removes the service with the service manager (`systemctl`, `rc-service` and `rc-update`, the init script on OpenWrt, or `launchctl`), then deletes the binaries and `/opt/ovp-agent`. It does not run the installed `ovp-agent`. Root never walks through `/opt/ovp-agent`, because the service user owns it and could swap a directory in it for a symlink while it is being deleted. Instead, the script deletes the contents as the `ovp-agent` user (through `su`), so a swapped link can only reach files that user could delete anyway. Root then removes the empty directory. If anything is left, such as a file the service user cannot delete, the script names it and stops, and you remove it by hand. It stops the same way when `su` is missing. To remove the directory by hand, either kill every process of the `ovp-agent` user first (`pkill -KILL -u ovp-agent`, then check that `pgrep -u ovp-agent` prints nothing) and delete it as root, or empty it as the `ovp-agent` user, who can only empty it, not remove it, and then run `rmdir /opt/ovp-agent` as root. Do not run a plain `sudo rm -rf /opt/ovp-agent` while those processes may still run, because that brings the symlink race back.

## Agent on Windows

Open PowerShell as Administrator and run the command shown by **Add device** for Windows. It looks like this (the panel fills in your hub address and the token):

```powershell
& ([scriptblock]::Create((irm https://mon.example.com/install.ps1))) -Hub https://mon.example.com -Token <token>
```

The script installs the agent to `%ProgramFiles%\OmniViewPlus\agent\` and registers the Windows service `OmniViewPlusAgent`. The configuration file and the state directory are under `%ProgramData%\OmniViewPlus\agent\`. It offers the same functions as `install.sh`, with PowerShell-style parameters: `-Hub`, `-Token`, `-EnrollToken`, `-Name`, `-GithubMirror`, `-NoService`, `-Uninstall` and `-DryRun`. Windows agents are built for amd64 and arm64. Checksums are verified the same way as in `install.sh`. `install.ps1` has no counterpart of `--probe-write` yet: to allow write requests in multistep probes, add `probe_write: true` to the configuration file and restart the service.

The service runs as its own virtual account, `NT SERVICE\OmniViewPlusAgent`. Windows manages this account, and no other service shares it. It may modify the program directory, which the self-upgrade needs, read the configuration file and write the state directory. Ordinary users can do neither. Reinstalling over an agent from an earlier version, which ran as `LocalService`, moves the service to the new account and removes the `LocalService` permission from the program directory. An upgrade pushed from the panel does not change the account, so such an agent keeps running as `LocalService` until you run `install.ps1` again.

Because the service account may modify the program directory, the same rule as on Linux applies: from an elevated prompt, `ovp-agent.exe install`, `uninstall`, `update` and `diagnose` refuse to run from `%ProgramFiles%\OmniViewPlus\agent\` unless you pass `--force` (see [Running the agent as root](#root-and-force)). Run `diagnose` from a prompt that is not elevated instead. Only administrators and the service may read `config.yaml`, so point it at an empty configuration: `& 'C:\Program Files\OmniViewPlus\agent\ovp-agent.exe' diagnose --config NUL`. Run `install.ps1` again to reinstall or to get the newest agent from your hub. `-Uninstall` stops and deletes the service through the service manager and does not run the installed `ovp-agent.exe`.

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

The repository contains `deploy/install-hub.sh`, which installs `ovp-hub` as a systemd service on Linux (amd64, arm64 or armv7). Download it, read it, then run it as root:

```sh
curl -fsSLO https://raw.githubusercontent.com/tsix2019/omniviewplus/main/deploy/install-hub.sh
less install-hub.sh
sudo sh install-hub.sh
```

It downloads the latest release and checks the archive against the release's `SHA256SUMS`, installs it to `/opt/ovp-hub` with the data directory `/var/lib/ovp-hub`, creates the `ovp-hub` user, and starts the `ovp-hub` service. Settings go in `/etc/ovp-hub/ovp-hub.env`, which the script creates with commented-out examples; restart the service after editing it. Running the script again upgrades. The script checks only the SHA-256 list that comes from the same GitHub address as the archive; it does not verify `SHA256SUMS.sig`. Options:

| Option | Meaning |
|---|---|
| `--github-mirror URL` | Prefix for GitHub download URLs |
| `--uninstall` | Stop and remove the service and the program files |
| `--purge` | With `--uninstall`: also delete the data directory and the settings file |
| `--dry-run` | Print what would be done without changing anything |

When the script is done, open `http://<this-host>:4399` and create the administrator. The setup wizard asks for a one-time setup code: `sudo cat /var/lib/ovp-hub/setup-code`, or the line containing `setup_code=` in `journalctl -u ovp-hub`. The script prints both places when it finishes. Every restart makes a new code until the administrator exists; see the [FAQ](/guide/faq).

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

The archive also contains an `agents/` directory with the agent for every architecture. The hub imports it on start so install scripts can download agents from the hub.

The release also contains `SHA256SUMS.sig`, an Ed25519 signature of `SHA256SUMS`. `ovp-hub update` and `ovp-agent update` verify it. The install scripts and upgrades pushed by the hub do not.

By default the hub listens on `:4399` and keeps its data in `/var/lib/ovp-hub` on Linux. See [Hub configuration](/reference/hub-config) to change that, and the [`deploy/` directory](https://github.com/tsix2019/omniviewplus/tree/main/deploy) of the repository for a systemd unit and an nginx reverse-proxy example.

Behind a reverse proxy the hub needs `OVP_PUBLIC_URL` and `OVP_TRUSTED_PROXIES`, and the proxy has to allow the WebSocket upgrade on `/ws/agent` and not buffer `/api/v1/stream`. See [Behind a reverse proxy](/guide/install-docker#behind-a-reverse-proxy).
