# FreeBSD

The agent runs on FreeBSD as an rc.d service. There is no hub for FreeBSD: run the hub on a NAS, a server or in Docker (see the [quick start](/guide/quick-start)) and give the FreeBSD machine its address.

## Supported versions

- Available from OmniViewPlus v0.7.0.
- FreeBSD 14 and 15 on **amd64**. Other architectures (arm64 and so on) are not built, and the install script refuses them.
- FreeBSD 13 is not a target.

## Install

Run this as root. FreeBSD's base system has `fetch(1)` but no `curl`; the script uses `curl` if you have installed it and `fetch` otherwise. `fetch(3)` is documented to check certificates by default, but that has not been tried on a real system (see the [verification status](#verification-status)):

```sh
fetch -qo - https://mon.example.com/install.sh | sh -s -- --hub https://mon.example.com --token <token>
```

**Settings → Devices → Add device** in the panel gives you a complete command, but it starts with `curl`, which FreeBSD's base system does not have. Replace `curl -fsSL` with `fetch -qo -`, as above. The script:

1. Detects FreeBSD and the architecture. It stops on anything but amd64.
2. Downloads the `freebsd_amd64` agent from your hub (`/dl/`), or from GitHub Releases when that fails, and checks its SHA-256 with `sha256(1)`.
3. Checks that the file is a FreeBSD executable (ELF OS/ABI) before it runs it once.
4. Runs `ovp-agent install`, which:
   - creates the user and group `ovp-agent` with `pw useradd` (no home directory, shell `/usr/sbin/nologin`);
   - copies the binary to `/opt/ovp-agent/ovp-agent`, owned by `ovp-agent`, with a symbolic link at `/usr/local/bin/ovp-agent`;
   - writes `/usr/local/etc/ovp-agent/config.yaml` and creates the state directory `/var/db/ovp-agent`;
   - writes the rc.d script `/usr/local/etc/rc.d/ovp_agent`, runs `sysrc ovp_agent_enable=YES` and starts the service.

The service runs the agent under `daemon(8)`. It restarts the agent five seconds after it exits and sends its output to syslog under the tag `ovp-agent` (see `/var/log/messages`). Check and control it with `service`:

```sh
service ovp_agent status
service ovp_agent restart
```

### Who owns what

rc.d uses the same layout as OpenRC: the **service user owns `/opt/ovp-agent`**. That is what lets the agent replace its own binary when you upgrade it, because FreeBSD has no root helper like the one on systemd. There is also no systemd-style sandbox under rc.d: the agent runs as an ordinary unprivileged user, with no capability set and no filesystem restrictions beyond that.

`/usr/local/bin/ovp-agent` is on root's `PATH` and points into a directory that the service user owns. Anyone who gets control of the `ovp-agent` user could replace that binary. So **do not run `ovp-agent` as root** (for example `ovp-agent update` or `ovp-agent diagnose`): run it as the service user instead, `su -m ovp-agent -c 'ovp-agent diagnose'`. The installer's checks only protect a genuine binary.

The installer refuses a state directory or configuration path that contains anything other than letters, digits and `/ . _ - + @ ,` (the paths end up in a shell script). It also refuses to hand over shared system directories, such as `/var/db`, `/usr/local/etc`, `/usr/local/bin` and the directories that rc(8) runs as root (`/etc/rc.d`, `/etc/rc.conf.d`, `/usr/local/etc/rc.d`, `/usr/local/etc/rc.conf.d`).

## Configuration

Edit `/usr/local/etc/ovp-agent/config.yaml` (see [Agent configuration](/reference/agent-config)) and run `service ovp_agent restart`. The state directory is `/var/db/ovp-agent`. To use another configuration file, set it in `rc.conf`:

```sh
sysrc ovp_agent_config=/path/to/config.yaml
```

`ovp_agent_umask` (default `027`) is applied by rc.subr before the agent starts. The agent sets the modes of the files it writes itself, so they do not depend on it.

The installation flags `--enable-docker`, `--enable-smart` and `--enable-journal` grant nothing under rc.d. The choice is only kept in the configuration file; the agent user has no extra rights.

### What is collected

CPU, memory, swap, load, uptime, disk usage, disk I/O (including busy time) and network traffic. Temperatures, GPU, storage pools, containers and services are reported as **not supported**. SMART data needs `smartctl` (`pkg install smartmontools`) and a user that may read the disks, which the agent user is not.

Network interfaces whose names start with `bridge`, `epair`, `tap`, `vm-`, `pflog`, `pfsync` or `ipfw`, and `enc0`, count as virtual and are left out of the traffic totals. This rule applies on FreeBSD only: the same names on Linux keep their meaning there. Disk I/O covers the whole disks that `kern.devstat` lists (`ada`, `da`, `nvd`, `nda`, `vtbd`, `xbd`, `mmcsd` and a few more), not partitions or optical drives. Pseudo file systems such as `devfs`, `fdescfs` and `linprocfs` are not counted as disks. The device identity comes from `kern.hostuuid` (or `/etc/hostid`).

## Upgrade

The agent replaces its own binary in place, because the service user owns the directory. Either upgrade it from the panel, which pushes a signed release, or run it as the service user:

```sh
su -m ovp-agent -c 'ovp-agent update'
service ovp_agent restart
```

The running agent keeps the old binary until the restart.

You can also run the install command again: the script downloads a fresh binary, runs that one (not the installed one), and `ovp-agent install` replaces the binary and restarts the service.

## Uninstall

```sh
fetch -qo - https://mon.example.com/install.sh | sh -s -- --uninstall
```

The script never runs the installed agent, which is why this is the way to uninstall: the installed binary belongs to the service user, and root should not run it. The script stops the service (`service ovp_agent onestop`), removes `ovp_agent_enable` from `rc.conf` (`sysrc -x`), and deletes the rc.d script, the symbolic link and the contents of `/opt/ovp-agent` (as the service user, with `su -f -m`). The configuration, the state directory and the user stay. To remove them too:

```sh
rm -r /usr/local/etc/ovp-agent /var/db/ovp-agent
pw userdel ovp-agent
```

Finally delete the device in the panel under **Settings → Devices**.

## Known limitations

- amd64 only.
- Install the agent on the host, not in a jail. Inside a jail most metrics describe the host anyway, and `ovp-agent install` needs root on the host. Whether a jail gets an identity of its own is not verified: a jail inherits `kern.hostuuid` from the host unless it is set, and the agent also uses the first physical interface's MAC address, so only a vnet jail with its own `epair` interface can be told apart from the host.
- `daemon -u` may reset the umask from the user's login class, so `027` might not reach the agent. This does not matter for the files the agent writes (their modes are set explicitly), but it is why the umask is not a security boundary here.
- The uninstall's cleanup runs `su -f -m ovp-agent -c …`, which uses root's own shell: `csh` up to FreeBSD 13, `sh` from 14.
- The agent's temperature, GPU, pool and service collectors are not available (shown as not supported).
- The `fetch(1)` download cannot be limited to https across redirects. The SHA-256 check covers the binary, but give the hub an https address.
- Per-client traffic (an OpenWrt feature) is not available.
- For pfSense and OPNsense see [pfSense and OPNsense](/guide/install-pfsense-opnsense).

## Verification status

**Not verified.**

Nobody has run this page on a FreeBSD machine. What has been checked is the code, on other systems:

- the agent cross-compiles for freebsd/amd64 (10,055,852 bytes; the size limit is 16 MiB) and its unit tests, including the rc.d installation with a fake system, run on Linux in Docker with `-race` and on Windows;
- the rc.d script passes `shellcheck` and runs correctly against a stub of `rc.subr`;
- `install.sh` is tested on Linux with stubs for `uname`, `fetch(1)`, `sha256(1)` and `su`, passes `shellcheck`, and checks the ELF OS/ABI bytes of the downloaded file against the release binaries. The v0.8.0 change to `--uninstall` (the rc.d service is removed on FreeBSD only) has not yet run in those Linux tests or through `shellcheck`; it was only tried by hand with stubs.

Not verified in particular: that `fetch(1)` checks certificates by default and finds a CA store, and the other steps listed under [Install](#install) that need a real FreeBSD system. The list of what is still open, with the manual steps, is in `docs/verification/p5-freebsd.md` in the repository. Reports from a FreeBSD machine are welcome: please open an issue.
