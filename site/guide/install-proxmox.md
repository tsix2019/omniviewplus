# Proxmox VE

A script for Proxmox VE creates a Debian LXC container and installs the hub in it. It runs on the Proxmox VE node, verifies the release before it creates anything, and gives the container the same layout as the [systemd install script](/guide/install-script#hub-without-docker). The Proxmox VE node itself is monitored by the regular agent.

## Supported versions

- Available from OmniViewPlus v0.5.0.
- Proxmox VE 8 or 9 on `amd64`. The node needs OpenSSL 3, which Proxmox VE 8 and newer have, and must offer a Debian 13 template: `pveam available --section system` must list a `debian-13-standard` template. On Proxmox VE 8, install the latest updates first.
- `arm64` nodes (the unofficial ARM ports of Proxmox VE) are accepted when `pveam` offers a Debian 13 template for `arm64` there.
- The container is unprivileged, runs Debian 13 and gets 1 CPU core, 512 MB of memory and a 4 GB disk unless you choose other values.

## Install

1. Open a shell on a Proxmox VE node as root: in the web interface select the node, then **Shell**, or connect with SSH.
2. Download the script of the release you install, read it, then run it. Always take it from a release tag (`v0.5.0` here), never from a branch:

   ```sh
   curl -fsSLO https://raw.githubusercontent.com/tsix2019/omniviewplus/v0.5.0/packaging/proxmox/omniviewplus-lxc.sh
   less omniviewplus-lxc.sh
   bash omniviewplus-lxc.sh --version 0.5.0
   ```

   `--version 0.5.0` installs the hub of the same release as the script. Without it the script installs the latest release, which may be newer than the script. To choose the container ID, a fixed address or more memory, add options (all of them are listed under Configuration):

   ```sh
   bash omniviewplus-lxc.sh --version 0.5.0 --ctid 120 --ip 192.168.1.50/24 --gateway 192.168.1.1 --memory 1024
   ```

   The root disk goes to the storage `local-lvm` by default. If your node has no storage of that name (for example a ZFS install, where it is usually `local-zfs`), name yours with `--storage`; `pvesm status` lists them.

3. The script ends with the address of the web panel, `http://<container address>:4399`, and the command that shows the one-time setup code. Open the panel and create the administrator account; the setup wizard asks for the code:

   ```sh
   pct exec <CTID> -- cat /var/lib/ovp-hub/setup-code
   ```

What the script does, in this order:

1. It checks every option, and that it runs as root on a Proxmox VE node.
2. It downloads `SHA256SUMS` and `SHA256SUMS.sig` of the release over HTTPS and verifies the signature with the release key written into the script, then downloads `ovp-hub_<version>_linux_<arch>.tar.gz` and checks its SHA-256 against the list. These are the checks of `install-hub.sh` (see [How the script verifies the release](/guide/install-script#hub-signature)), but without exceptions: without OpenSSL 3 or a valid signature it stops. Nothing is created before this step has passed.
3. It downloads the newest Debian 13 template with `pveam` if the template storage does not have it yet, and creates and starts the container with `pct`.
4. It updates the container's packages (`apt-get full-upgrade`; `--no-os-upgrade` skips this), copies the verified archive into the container and installs the hub there: the user `ovp-hub`, the program in `/opt/ovp-hub`, the data in `/var/lib/ovp-hub`, the settings file `/etc/ovp-hub/ovp-hub.env` and the systemd service `ovp-hub` from the release archive. It runs no script that it downloaded.

If a step after the container was created fails, the script stops and deletes that container again. `--keep-on-failure` keeps it for troubleshooting. A container that no longer carries the random marker the script wrote into its description is never deleted, even with the same ID.

### Monitor the Proxmox VE node

The container runs only the hub. To see the Proxmox VE node in the panel, install the agent on the node:

1. In the panel go to **Settings → Devices**, click **Add device** and copy the Linux command.
2. Run it in the shell of the Proxmox VE node, not inside the container. It installs the agent as the systemd service `ovp-agent` with the program in `/opt/ovp-agent`, running as the unprivileged user `ovp-agent`.
3. Repeat this on every node of a cluster. For many nodes, create an enrollment token and use one command everywhere, see [Install with the script](/guide/install-script).

To monitor a guest (a container or a virtual machine) as a device of its own, run the same command inside that guest.

## Configuration

Options of `omniviewplus-lxc.sh` (`--help` prints them):

| Option | Default | Meaning |
|---|---|---|
| `--version X.Y.Z` | the latest release | Hub release to install. The script asks `api.github.com` for the latest release otherwise |
| `--ctid N` | the next free ID | Container ID, 100 or higher. An existing container is never reused |
| `--hostname NAME` | `omniviewplus` | Host name of the container |
| `--storage NAME` | `local-lvm` | Storage for the root disk |
| `--template-storage NAME` | `local` | Storage for the Debian template |
| `--bridge NAME` | `vmbr0` | Network bridge |
| `--ip CIDR` | `dhcp` | IPv4 address with prefix length, for example `192.168.1.50/24`, or `dhcp`. The script configures IPv4 only |
| `--gateway ADDRESS` | none | IPv4 gateway, together with `--ip` |
| `--cores N` | `1` | CPU cores |
| `--memory MB` | `512` | Memory in MB, at least 100. The container also gets 512 MB of swap |
| `--disk GB` | `4` | Size of the root disk in GB |
| `--no-os-upgrade` | | Do not update the packages of the new container |
| `--keep-on-failure` | | Keep the new container if the install fails |

The container is created with `nesting=1`, which the sandboxing options of the hub's systemd service need, starts when the node boots and carries the tag `omniviewplus`.

Inside the container:

| Path | Content |
|---|---|
| `/opt/ovp-hub/ovp-hub` | The hub, owned by the `ovp-hub` user so that it can upgrade itself; linked as `/usr/local/bin/ovp-hub` |
| `/opt/ovp-hub/agents/` | Agent binaries that the hub offers to install commands and upgrades |
| `/etc/ovp-hub/ovp-hub.env` | Settings, as `OVP_*` environment variables, with commented-out examples |
| `/var/lib/ovp-hub/` | Database, backups, the master key `master.key` and, until the administrator exists, `setup-code` |
| `/etc/systemd/system/ovp-hub.service` | The service `ovp-hub`, running as the user `ovp-hub` |

Every hub setting has an environment variable, listed in [Hub configuration](/reference/hub-config). To change one, open the container's console with `pct enter <CTID>` on the node, edit `/etc/ovp-hub/ovp-hub.env`, then run `systemctl restart ovp-hub`. Set at least `OVP_PUBLIC_URL` when the hub is reachable under a name or behind a reverse proxy, so that install commands and notification links use that address:

```sh
OVP_PUBLIC_URL=https://mon.example.com
```

The hub writes a database backup to `/var/lib/ovp-hub/backups` once a day. A Proxmox VE backup of the container (`vzdump`) holds the data, the settings and the master key together.

## Upgrade

The hub in this container is a plain binary install, like one made with `install-hub.sh`: it does not set `OVP_INSTALL_TYPE`, and it upgrades itself with signed releases. The panel's **About** page tells you when a new version is out. To upgrade, run on the Proxmox VE node:

```sh
pct exec <CTID> -- runuser -u ovp-hub -- /opt/ovp-hub/ovp-hub update
pct exec <CTID> -- systemctl restart ovp-hub
```

`ovp-hub update` runs as the service user, which owns the program. It verifies the signature and the checksum of the new release, replaces the program and keeps the old one as a `.bak` file; the restart starts the new version. If it fails to start, the old version is put back. The details are in [Update checks](/guide/update-checks). Run this way, `ovp-hub update` does not read `/etc/ovp-hub/ovp-hub.env`: if you set `OVP_GITHUB_MIRROR` there, add the same address as `--github-mirror` to the command. Take a snapshot or a backup of the container first if you want to be able to go back by hand.

Running `install-hub.sh` inside the container also upgrades it, see [Hub without Docker](/guide/install-script#hub-without-docker). Do not run the Proxmox VE script again for an upgrade: it always creates a new container.

The agent on the Proxmox VE node is a normal script install. It upgrades itself when you start an upgrade from the panel, or with `ovp-agent update` on the node; see [Update checks](/guide/update-checks).

## Uninstall

The hub: on the Proxmox VE node stop and delete the container. This deletes all monitoring data with it.

```sh
pct stop <CTID>
pct destroy <CTID>
```

The Debian template stays on the template storage; remove it under **Storage → CT Templates** if nothing else uses it.

The agent on the node: download the install script from your hub, read it, and run it with `--uninstall`. It removes the service and the program without running the installed `ovp-agent`. Then delete the configuration and the state if you do not plan to install the agent again ([Uninstall](/guide/install-script#uninstall) has the details):

```sh
curl -fsSLO https://mon.example.com/install.sh
less install.sh
sh install.sh --uninstall
rm -rf /etc/ovp-agent /var/lib/ovp-agent
```

Finally delete the devices in the panel.

## Known limitations

- Take the script from the tag of the release it installs. Only that copy is known to match the release: a copy from a branch may carry changes that were never released, and until the maintainer commits the real release key it carries the placeholder key of development builds, which it refuses to install with. Once the real key is committed, a branch copy is not refused, so do not rely on that refusal.
- OmniViewPlus is not listed on community-scripts.org. The files in `packaging/proxmox/community/` of the repository are the copy prepared for that project. They follow its conventions and differ from this page: they do not verify the release signature, they load the community-scripts engine from its `main` branch, the hub runs as root with its files in `/opt/ovp-hub`, and it is upgraded with the `update` command in the container. They install the marker file `.install-type` (owned by root, containing `package`) next to `ovp-hub`, so the hub counts as a package install even in commands run by hand, and `ovp-hub update` refuses to replace the program. Do not run them from the repository. `packaging/proxmox/SUBMITTING.md` lists every difference.
- Only the hub has a container script. The agent on the node and in guests is installed with the regular install command.
- A hub on the same host cannot tell you that this host went down: it goes down with it. If you need that alert, run the hub on another machine.
- The hub's service uses systemd sandboxing in an unprivileged container with `nesting=1`. Whether every option works there depends on the Proxmox VE version; if the service does not start, `pct exec <CTID> -- journalctl -u ovp-hub` shows why.

## Verification status

**Not verified.**

The script has automated tests: shellcheck, and runs against stand-ins for `pct`, `pveam`, `pvesh`, `pvesm` and GitHub that cover a complete install and every refusal. Nobody has run it on a real Proxmox VE host yet. If you do, please open an issue with your Proxmox VE version and the result.
