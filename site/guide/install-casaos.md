# CasaOS and ZimaOS

OmniViewPlus publishes its own third-party app store for CasaOS and ZimaOS, with two apps: **OmniViewPlus Hub** and **OmniViewPlus Agent**. Both run the official Docker images. The apps are not in IceWhaleTech's official store.

## Supported versions

- Available from OmniViewPlus v0.5.0. The store is built with each full release, so it exists from the first one on, and always installs the images of the newest release that has a store.
- ZimaOS with third-party app stores (store protocol v2), on `amd64` or `arm64`.
- CasaOS on `amd64` or `arm64`. CasaOS 0.4 adds stores from a zip address (the older v1 format); whether it can use this store has not been verified. If it cannot, use the custom installation described below.

## Install

### Add the store

In the app store, add a third-party source with this address:

```
https://tsix2019.github.io/omniviewplus/casaos/store.json
```

The site serves the store under `/casaos/`. A store named **OmniViewPlus** appears with the two apps.

### Hub

1. Install **OmniViewPlus Hub** and open it. The panel opens on port `4399`.
2. Create the administrator. The setup wizard asks for a one-time setup code. Log in to the device with SSH and read it:

```sh
sudo docker logs omniviewplus-hub
sudo docker exec omniviewplus-hub cat /data/setup-code
```

The hub runs as user `10001`, not as root, and keeps its data in a Docker volume.

### Agent

1. In the panel of your hub go to **Settings → Devices**. **Add device** gives a one-time device token for this device; **New enrollment token** is a separate button and gives an enrollment token that several devices can use. One of the two is enough.
2. Install **OmniViewPlus Agent**.
3. Open the app's settings, set `OVP_HUB` to the hub address and `OVP_TOKEN` (device token) or `OVP_ENROLL_TOKEN` (enrollment token) to the token, and save. Until then the container keeps restarting.

The device appears in the panel within a minute. The agent container is the same as the agent service in [`deploy/docker-compose.yml`](https://github.com/tsix2019/omniviewplus/blob/main/deploy/docker-compose.yml): it runs as user `10001`, not privileged, in the host's network and process namespace, with read-only access to `/proc`, `/sys` and the root file system (`HOST_ROOT`). The Docker socket is not mounted.

The app settings show the token in plain text, and anyone who can run `docker inspect` on the device can read it. Once the device appears in the panel, you can clear the token and save; the agent keeps its device token in its Docker volume.

### Custom installation (without the store)

Use the app store's custom installation and import a Compose file: [OmniViewPlusHub/docker-compose.yml](https://github.com/tsix2019/omniviewplus/blob/main/packaging/casaos/Apps/OmniViewPlusHub/docker-compose.yml) or [OmniViewPlusAgent/docker-compose.yml](https://github.com/tsix2019/omniviewplus/blob/main/packaging/casaos/Apps/OmniViewPlusAgent/docker-compose.yml). Replace `latest` in the `image:` line with the release you want, for example `0.5.0`. Then set the agent's variables as above. Use the file of the release you install: open the same path under its tag (for example `v0.5.0`) instead of `main`.

## Configuration

Change environment variables in the app's settings. The settings are listed in the [hub configuration](/reference/hub-config) and the [agent configuration](/reference/agent-config). Set `OVP_PUBLIC_URL` on the hub when it is reached through a name or a reverse proxy.

Container metrics are optional: add the volume `/var/run/docker.sock` (read-only) and the socket's group in the agent's settings (the group is the output of `stat -c %g /var/run/docker.sock`). Whoever can use the Docker socket controls the host, so this makes the agent container root-equivalent on the host.

## Upgrade

The panel shows when a new version is out; the apps do not replace themselves (`OVP_INSTALL_TYPE` is `docker`). After a release the store offers the new version as an app update. With a custom installation, change the image tag to the new version in the app's settings.

## Uninstall

Uninstall the apps. The data of the hub and the agent is in Docker volumes; check which are left and delete them when you no longer need the data:

```sh
sudo docker volume ls | grep omniviewplus
```

Finally delete the device in the panel under **Settings → Devices**.

## Known limitations

- The store has no signature. A third-party action builds it on each release; the release workflow and the site check it against this repository's source files before they publish it, but there is nothing for you to verify it with.
- **Read-only is not guaranteed for every file system.** The root file system is mounted read-only, but Docker makes the file systems mounted below it (the device's data disks, for example) read-only only with Docker Engine 25.0 or later on Linux 5.12 or later. With an older kernel or engine they are mounted read-write inside the container from the start, so they are writable there wherever their permissions allow user `10001`. Many device kernels are older than 5.12. A file system mounted on the host after the agent started reaches the container with its own mount options too. The agent never writes there; the risk is a compromised agent. `uname -r` and `sudo docker version` on the device show the kernel and the engine version. Not verified on a NAS.
- The agent container reads less than a host install: the image has no `smartctl`, `zpool` or `btrfs`, so SMART data, ZFS and btrfs pools and services are reported as not supported, and containers only with the Docker socket.
- The agent has no web page; its settings are environment variables in the app's settings, shown in plain text.
- The screenshot in the store is a placeholder until a real one exists.
- Not submitted to IceWhaleTech's official app store.
- **Not verified:** adding the store in ZimaOS and installing both apps, whether CasaOS can use the store, how the app settings show the named volumes, the `rslave` root mount (it needs `/` to be a shared mount), and the group of the Docker socket.

## Verification status

**Not verified.**

Nobody has gone through this page on CasaOS or ZimaOS yet. The store's source files are checked automatically on every change, and the built store is compared with them before it is published.
