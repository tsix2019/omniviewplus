# pfSense and OPNsense

pfSense and OPNsense are firewall distributions built on FreeBSD, so the [FreeBSD agent](/guide/install-freebsd) is the thing to install. The hub does not run on them: run it on a NAS, a server or in Docker.

::: warning Not verified
These steps follow the FreeBSD build and the vendors' documentation, but **nobody has tested them on a real pfSense or OPNsense system**. Installing third-party software on a firewall may not be supported by its vendor, and a firewall upgrade can remove it or reset its settings. Reports are welcome: please open an issue.
:::

## Supported versions

| System | Based on | Status |
|---|---|---|
| OPNsense 26.7 | FreeBSD 15.1 | Not verified |
| pfSense CE 2.8 / 2.9 | FreeBSD 15.0 / 16.0 development snapshots | Not verified |

Only amd64. The version numbers come from the vendors' release pages (see below) and may change. The agent is built for FreeBSD 14 and 15. pfSense CE 2.9 is based on a FreeBSD 16.0 development snapshot, which is outside that range: the agent may or may not run there, so prefer pfSense CE 2.8.

## Install

Open a shell as root (the console menu entry 8, or SSH) and run the command of the [FreeBSD page](/guide/install-freebsd), which also lists what the installer does and which files it creates:

```sh
fetch -qo - https://mon.example.com/install.sh | sh -s -- --hub https://mon.example.com --token <token>
```

The installer enables the service with `sysrc ovp_agent_enable=YES`. Both systems generate `/etc/rc.conf` themselves, so that line may not survive a reboot or a configuration change. Make the start at boot explicit as follows.

### Start at boot on OPNsense

According to the OPNsense documentation (not verified), OPNsense reads the enabled rc.d services from `/etc/rc.conf.d/`:

```sh
sysrc -f /etc/rc.conf.d/ovp_agent ovp_agent_enable=YES
service ovp_agent restart
```

### Start at boot on pfSense

According to the pfSense documentation (not verified), pfSense runs the executable scripts ending in `.sh` in `/usr/local/etc/rc.d/` when it starts:

```sh
printf '#!/bin/sh\n/usr/local/etc/rc.d/ovp_agent onestart\n' > /usr/local/etc/rc.d/ovp_agent_boot.sh
chmod 0755 /usr/local/etc/rc.d/ovp_agent_boot.sh
```

## Configuration

As on [FreeBSD](/guide/install-freebsd#configuration): `/usr/local/etc/ovp-agent/config.yaml`, then `service ovp_agent restart`. The firewall's own interfaces `pflog0`, `pfsync0`, `enc0` and the bridges count as virtual and are left out of the traffic totals.

## Upgrade

As on [FreeBSD](/guide/install-freebsd#upgrade). After a firewall upgrade check that `service ovp_agent status` still says the agent runs, and that the start-at-boot step above is still in place.

## Uninstall

As on [FreeBSD](/guide/install-freebsd#uninstall), and remove the start-at-boot step as well:

```sh
rm /etc/rc.conf.d/ovp_agent
rm /usr/local/etc/rc.d/ovp_agent_boot.sh
```

The first file exists on OPNsense, the second on pfSense; `rm` complains about the one you do not have.

## Known limitations

- Everything in the [FreeBSD limitations](/guide/install-freebsd#known-limitations) applies, in particular: do not run `ovp-agent` as root, and the rc.d service has no sandbox.
- The agent reports the host, not the firewall's rules, states, gateways or packages: there is no pfSense or OPNsense specific collector.
- The agent user cannot read the firewall's configuration, which is also what you want.
- Per-client traffic (an OpenWrt feature) is not available.
- Whether the firewall's boot process keeps the rc.d script, the `rc.conf.d` file and the service user over upgrades is not verified.

## Verification status

**Not verified.**

Nobody has gone through this page on pfSense or OPNsense. The agent it installs is the FreeBSD agent, and that is not verified on a FreeBSD machine either; see the [FreeBSD page](/guide/install-freebsd#verification-status). The checklist is `docs/verification/p5-freebsd.md` in the repository.

Sources of the version table and the boot steps: [pfSense versions](https://docs.netgate.com/pfsense/en/latest/releases/versions.html), [pfSense boot commands](https://docs.netgate.com/pfsense/en/latest/development/boot-commands.html), [OPNsense 26.7](https://docs.opnsense.org/releases/CE_26.7.html), [OPNsense autorun](https://docs.opnsense.org/development/backend/autorun.html).
