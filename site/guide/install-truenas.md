# TrueNAS SCALE

On TrueNAS the **hub** and the **agent** are installed as custom apps with **Install via YAML**, which takes a Docker Compose file. Apps for the TrueNAS community catalog are prepared in the repository but not submitted yet.

## Supported versions

- Available from OmniViewPlus v0.5.0.
- TrueNAS SCALE 24.10 (Electric Eel) or later, and TrueNAS Community Edition: the releases that run apps with Docker. Earlier releases ran apps on Kubernetes and are not supported.

## Install

TrueNAS gives these apps no variables: there is no `.env` file for them, so a `${…}` reference is replaced from an empty environment. It becomes empty, only a default written into it survives (as in `${DOCKER_GID:-999}`), and a required one makes the installation fail. So the files have empty values that you fill in before you save.

### Hub

1. Open **Apps → Discover Apps**, then the menu (three dots) next to **Custom App**, and choose **Install via YAML**.
2. Name: `omniviewplus-hub`. Custom Config: paste [hub.yaml](https://github.com/tsix2019/omniviewplus/blob/main/packaging/truenas/yaml/hub.yaml) (the link shows `main`; for a given release, take the file under its tag, for example `v0.5.0`). Fill in `OVP_PUBLIC_URL` if the hub is reached through a name or a reverse proxy. Save.
3. Open `http://<TrueNAS>:4399` and create the administrator. The setup wizard asks for a one-time setup code. Open a shell on TrueNAS (System, Shell, or SSH) and read it:

```sh
sudo docker logs ovp-hub
sudo docker exec ovp-hub cat /data/setup-code
```

The hub runs as user `10001`, not as root, and keeps its data in a Docker volume whose name ends in `ovp-hub-data`.

### Agent

1. In the panel of your hub go to **Settings → Devices**. **Add device** gives a one-time device token for this system; **New enrollment token** is a separate button and gives an enrollment token that several machines can use. One of the two is enough.
2. **Install via YAML** again. Name: `omniviewplus-agent`. Custom Config: paste [agent.yaml](https://github.com/tsix2019/omniviewplus/blob/main/packaging/truenas/yaml/agent.yaml). In the editor, type the hub address into `OVP_HUB` and the token into `OVP_TOKEN` (device token) or `OVP_ENROLL_TOKEN` (enrollment token), between the quotes. Save.

The system appears in the panel within a minute. The agent container is the same as the agent service in [`deploy/docker-compose.yml`](https://github.com/tsix2019/omniviewplus/blob/main/deploy/docker-compose.yml): it runs as user `10001`, not privileged, in the host's network and process namespace, with read-only access to `/proc`, `/sys` and the root file system (`HOST_ROOT`), so it reports the disk usage of the pools. The Docker socket is not mounted.

TrueNAS keeps the YAML with the token, and anyone who can read the app's configuration or run `docker inspect` can read it. Once the system appears in the panel, edit the app, empty the token value again and save; the device token stays in the volume whose name ends in `ovp-agent-state`.

## Configuration

Edit the app (its YAML) and change the environment. The settings are listed in the [hub configuration](/reference/hub-config) and the [agent configuration](/reference/agent-config). Type every value in directly; a `${…}` reference keeps only its default.

Container metrics are optional: uncomment the `docker.sock` line and the `group_add` lines in the agent's YAML. The group is `999`, the Docker group of the TrueNAS apps; check it with `stat -c %g /var/run/docker.sock`. Whoever can use the Docker socket controls the host, so this makes the agent container root-equivalent on the host.

## Upgrade

The panel shows when a new version is out; the apps do not replace themselves (`OVP_INSTALL_TYPE` is `docker`). Edit the app and change the image tag, for example `ghcr.io/tsix2019/omniviewplus-hub:latest` to `ghcr.io/tsix2019/omniviewplus-hub:0.5.0`, then save.

## Uninstall

Delete the apps under **Apps → Installed**. Then check which volumes are left, and remove them only if you no longer need the data (the one ending in `ovp-hub-data` is the hub's database and master key):

```sh
sudo docker volume ls | grep ovp-
```

Finally delete the device in the panel under **Settings → Devices**.

## Known limitations

- **The catalog apps are not submitted yet.** They are in `packaging/truenas/ix-dev` of the repository. Catalog apps may not mount the host's root file system, so the catalog agent turns the disk usage collector off (`OVP_COLLECTORS=all,-disk`): it reports no disk usage at all, and disk usage alerts do not fire for it. Disk I/O is still reported. For disk usage, use the YAML agent on this page.
- **Read-only is not guaranteed for every file system.** The root file system is mounted read-only, but Docker makes the file systems mounted below it (the pools' datasets, for example) read-only only with Docker Engine 25.0 or later on Linux 5.12 or later. With an older kernel or engine they are mounted read-write inside the container from the start, so they are writable there wherever their permissions allow user `10001`. A file system mounted on the host after the agent started reaches the container with its own mount options too. The agent never writes there; the risk is a compromised agent. `uname -r` and `sudo docker version` on TrueNAS show the kernel and the engine version. Not verified on a NAS.
- The agent container reads less than a host install: the image has no `smartctl` or `zpool`, so SMART data, ZFS pools and services are reported as not supported, and containers only with the Docker socket.
- TrueNAS checks only the YAML syntax of custom apps.
- **Not verified:** the installation end to end, the `rslave` root mount, the group of the Docker socket, and whether TrueNAS keeps the named volumes when an app is edited or deleted.

## Verification status

**Not verified.**

Nobody has gone through this page on TrueNAS yet. The YAML files are checked automatically on every change against the reference Docker setup; the catalog apps are checked statically. Rendering them with the catalog's own tooling in CI waits for a maintainer step, so it has not run yet.
