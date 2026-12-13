# unRAID

On unRAID the **hub** and the **agent** run as Docker containers, from the templates `omniviewplus-hub.xml` and `omniviewplus-agent.xml` in the repository. They are not listed in Community Applications yet, so you add them as user templates.

## Supported versions

- Available from OmniViewPlus v0.5.0.
- unRAID with the Docker service enabled, on `amd64`.

## Install

### Add the templates

Open a terminal on the server (the **>_** icon in the web interface, or SSH) and download both templates of the release you install into unRAID's folder for user templates. Take them from a release tag (`v0.5.0` here), not from a branch:

```sh
cd /boot/config/plugins/dockerMan/templates-user
wget -O my-omniviewplus-hub.xml https://raw.githubusercontent.com/tsix2019/omniviewplus/v0.5.0/packaging/unraid/omniviewplus-hub.xml
wget -O my-omniviewplus-agent.xml https://raw.githubusercontent.com/tsix2019/omniviewplus/v0.5.0/packaging/unraid/omniviewplus-agent.xml
```

### Hub

1. **Docker → Add Container**, choose the template `omniviewplus-hub` and apply it.
2. Open the web UI on port `4399` and create the administrator. The setup wizard asks for a one-time setup code; read it in the terminal:

```sh
cat /mnt/user/appdata/omniviewplus-hub/setup-code
```

The hub runs as `nobody:users` (`--user 99:100` in Extra Parameters), the owner unRAID gives a new appdata folder, and keeps its data in `/mnt/user/appdata/omniviewplus-hub`. A folder that already exists must belong to `99:100`. UID 99 is also the SMB guest user, so keep the appdata share private (not exported, not public): the database and the master key are mode `0600` but owned by user 99.

### Agent

1. In the panel of your hub go to **Settings → Devices**. **Add device** gives a one-time device token for this server; **New enrollment token** is a separate button and gives an enrollment token that several machines can use. One of the two is enough.
2. **Docker → Add Container**, choose the template `omniviewplus-agent`. Enter the hub address and the token in its field (**Device token** or **Enrollment token**; both are masked), and apply.

The server appears in the panel within a minute. Its disk usage should include the array and the pools (not verified yet).

What the template sets up:

- The agent runs as its image's own user `10001`, not privileged and not as `99:100`: with the host's process namespace, a UID shared with SMB guests and most containers could read and signal their processes.
- It uses the host's network and process namespace (`--pid=host`) and reads `/proc`, `/sys` and the root file system `/` read-only. `/mnt` is mounted a second time, read-only with slave propagation, so that disks mounted under `/mnt` later show up too.
- Its state, which holds the device token, is the Docker volume `omniviewplus-agent-state`, not an appdata folder.
- The Docker socket is not part of the template. The template's Additional Requirements describe how to add it, with the warning that it makes the container root-equivalent on the host.

Anyone who can run `docker inspect` on the server can read the container's environment, including the token. Unraid also saves the template with the token in plain text on the flash drive, in `/boot/config/plugins/dockerMan/templates-user/my-omniviewplus-agent.xml`; the flash drive is often shared on the network as the `flash` share, and the field being masked in the web UI does not change that. Once the server appears in the panel, edit the container, clear the token field and apply: that removes the token from the container and from the saved template, and the device token stays in the volume.

## Configuration

Edit the container and change or add variables. The settings are listed in the [hub configuration](/reference/hub-config) and the [agent configuration](/reference/agent-config). Set `OVP_PUBLIC_URL` on the hub when it is reached through a name or a reverse proxy.

## Upgrade

The panel shows when a new version is out; the containers do not replace themselves (`OVP_INSTALL_TYPE` is `docker`). With the `latest` tag, use **Check for Updates** on the Docker page and apply the update. With a version tag, edit the container and change the tag, for example to `0.5.0`.

unRAID does not refresh installed templates from the repository. When the templates change in a release, download them again as in the installation and apply the container once more.

## Uninstall

Remove the containers on the Docker page. Then delete the data if you do not want to keep it: the hub's appdata folder and the agent's volume.

```sh
rm -r /mnt/user/appdata/omniviewplus-hub
docker volume rm omniviewplus-agent-state
rm /boot/config/plugins/dockerMan/templates-user/my-omniviewplus-hub.xml /boot/config/plugins/dockerMan/templates-user/my-omniviewplus-agent.xml
```

Finally delete the device in the panel under **Settings → Devices**.

## Known limitations

- **Stop the agent before you unmount a disk.** The agent holds a copy of every file system that was mounted when it started. Unmounting or detaching an Unassigned Devices disk or a remote share, closing an encrypted disk or exporting a pool can then fail with "busy", or the disk is still in use after unRAID shows it as unmounted, which makes unplugging it unsafe. Stop the agent container first and start it again afterwards. The array is not affected, because Docker stops before the array.
- **Disks may be writable inside the container.** `/` and `/mnt` are mounted read-only, but Docker makes the file systems below them (the array, the pools, other disks) read-only only with Docker Engine 25.0 or later on Linux 5.12 or later. With an older engine, they are mounted read-write inside the container from the start, so they are writable there wherever their permissions allow user `10001`. A disk mounted under `/mnt` while the agent runs reaches the container with its own mount options in any case (for example an NTFS or exFAT disk mounted for everyone). The agent only reads; the risk is a compromised agent. `uname -r` and `docker version` on the server show the kernel and the engine version. With both new enough, restarting the agent after mounting a disk makes it read-only there too.
- `/` is mounted `ro`, not `ro,rslave`: unRAID's Docker manager has no `rslave` mode and turns unknown modes into read-write.
- The agent container reads less than a host install: the image has no `smartctl`, `zpool` or `btrfs`, so SMART data, ZFS and btrfs pools and services are reported as not supported, and containers only with the Docker socket.
- Deleting the Docker vDisk or directory deletes the agent's volume, and the agent then needs a token again.
- Not yet listed in Community Applications.
- **Not verified:** whether the disk usage includes the array and the pools, the `/mnt` slave mount, which disks are writable inside the container, the "busy" behaviour, and whether the Docker manager, which creates missing host paths, leaves a stray empty folder named `omniviewplus-agent-state` somewhere.

## Verification status

**Not verified.**

Nobody has gone through this page on unRAID yet. The templates are checked automatically on every change: they are turned into the `docker run` options unRAID builds from them and checked like every Compose file of the project.
