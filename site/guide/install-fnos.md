# fnOS

On fnOS (飞牛私有云) the **hub** and the **agent** are fnOS apps that run Docker containers: `omniviewplus-hub` and `omniviewplus-agent`. The packages hold a Compose file, lifecycle scripts, wizards and icons, but no programs; fnOS starts the official images of the same version.

## Supported versions

- Available from OmniViewPlus v0.5.0, as `omniviewplus-hub_<version>_fnos_unsigned.fpk` and `omniviewplus-agent_<version>_fnos_unsigned.fpk`.
- fnOS with Docker, on a device for which the images exist: `amd64`, `arm64` or `arm/v7`.
- The packages are not signed with an fnOS developer certificate (fnOS calls such packages local debug packages), so they are installed by hand and are not listed in the fnOS app center.
- The `.fpk` files are built only after the project maintainer has recorded the checksum of the pinned fnpack packaging tool. Until then a release has no `.fpk` files; run the hub and the agent with [Docker](/guide/install-docker) instead. Pre-releases never have them.

## Install

### Hub

1. Download `omniviewplus-hub_<version>_fnos_unsigned.fpk` from the [latest release](https://github.com/tsix2019/omniviewplus/releases/latest).
2. Install it by hand in the fnOS app center. How fnOS accepts an unsigned package (in the app center, or with its `appcenter-cli` command line tool over SSH) has not been verified yet.
3. Open the **OmniViewPlus** icon on the desktop. The panel opens on port `4399`. Create the administrator; the setup wizard asks for a one-time setup code. Log in with SSH and read it:

```sh
sudo docker logs omniviewplus-hub
sudo docker exec omniviewplus-hub cat /data/setup-code
```

The hub runs as user `10001`, not as root, and keeps its data in a Docker volume.

### Agent

1. In the panel of your hub go to **Settings → Devices**. **Add device** gives a one-time device token for this NAS; **New enrollment token** is a separate button and gives an enrollment token that several devices can use. One of the two is enough.
2. Download `omniviewplus-agent_<version>_fnos_unsigned.fpk` and install it the same way.
3. The installation wizard asks for the hub address, the enrollment token or the device token (in password fields) and an optional display name.

The device appears in the panel within a minute. The wizard checks the answers: the hub address must start with `http://` or `https://` and must not contain a user name or password, a token may contain only letters, digits, `_` and `-`, and the display name must not contain single quotes, backslashes or line breaks.

The agent container is the same as the agent service in [`deploy/docker-compose.yml`](https://github.com/tsix2019/omniviewplus/blob/main/deploy/docker-compose.yml): it runs as user `10001`, not privileged, in the host's network and process namespace, with read-only access to `/proc`, `/sys` and the root file system (`HOST_ROOT`). The Docker socket is not mounted.

The app writes the hub address and the token to `agent.env`, and Compose loads that file into the container's environment (`env_file`), so anyone who can run `docker inspect` on the NAS can read the token. Once the device appears in the panel, clear the token: open the app's settings, keep the hub address, leave both token fields empty and save. The app then writes `agent.env` without a token; the agent keeps its device token in its state volume. The container reads `agent.env` only when it is created, so stop and start the app afterwards and check that no token is left (the command prints only a count, `0` when the token is gone):

```sh
sudo docker inspect omniviewplus-agent | grep -c 'TOKEN='
```

If the count is not `0`, fnOS restarted the old container instead of creating a new one (not verified which it does); uninstalling and reinstalling the app with the same hub address and empty token fields creates it anew.

## Configuration

- **Agent:** open the app's settings in the app center. The same fields as in the installation wizard appear. With the same hub address the token fields may stay empty, because the agent keeps its device token in its state volume; a new hub address needs a token. The app writes the values to `agent.env` in its data directory, with mode `0600`, and Compose passes them to the container's environment when the container is created, so stop and start the app after a change. Every value is written in single quotes, so the container receives it exactly as typed.
- **Hub:** the hub app runs with the default settings and has no settings in the app center. To set [hub settings](/reference/hub-config) such as `OVP_PUBLIC_URL`, run the hub with [Docker](/guide/install-docker) instead.

## Upgrade

The panel shows when a new version is out; the apps do not replace themselves (`OVP_INSTALL_TYPE` is `docker`). Download the new `.fpk` files and install them over the old ones. Each package version starts the image of its own version. The agent keeps `agent.env` and its device token, the hub its data.

## Uninstall

Uninstall the apps in the app center. The device stays in the panel; delete it under **Settings → Devices**. The hub's data (database, `master.key` and backups) and the agent's state (its device token) are in Docker volumes. Check which are left after uninstalling, and remove them only if you no longer need the data, with the names the first command lists:

```sh
sudo docker volume ls | grep -i omniviewplus
sudo docker volume rm <volume name>
```

## Known limitations

- The packages are unsigned until the project has an fnOS developer certificate (an optional maintainer step), and they cannot be listed in the fnOS app center before that.
- The `.fpk` files are unsigned convenience files. They are attached after the release is published and are not listed in the signed `SHA256SUMS`, so `SHA256SUMS.sig` does not cover them. They contain no programs, only the Compose files that pull the release's images.
- **Read-only is not guaranteed for every file system.** The root file system is mounted read-only, but Docker makes the file systems mounted below it (the NAS's data volumes, for example) read-only only with Docker Engine 25.0 or later on Linux 5.12 or later. With an older kernel or engine they are mounted read-write inside the container from the start, so they are writable there wherever their permissions allow user `10001`. Many NAS kernels are older than 5.12. A file system mounted on the host after the agent started reaches the container with its own mount options too. The agent never writes there; the risk is a compromised agent. `uname -r` and `sudo docker version` on the NAS show the kernel and the engine version. Not verified on a NAS.
- The agent container reads less than a host install: the image has no `smartctl`, `zpool` or `btrfs`, so SMART data, ZFS and btrfs pools and services are reported as not supported, and containers are not reported because the Docker socket is not mounted. You can add the socket in the app's Compose file as described in its comments, but an app update replaces that file and undoes the change. The socket makes the agent container root-equivalent on the host.
- The hub's environment variables (for example `OVP_PUBLIC_URL`) cannot be set through the app center.
- The images are pulled from `ghcr.io`. Without access to it the apps cannot start.
- **Not verified:** the installation of an unsigned package, whether the wizard's answers reach the app's scripts, whether stopping and starting the app recreates the container, the names of the volumes after uninstalling, and the `rslave` root mount (it needs `/` to be a shared mount).

## Verification status

**Not verified.**

Nobody has gone through this page on fnOS yet, and the packages have not been built with fnpack outside CI. Their files, wizards and scripts are tested automatically on every change, and the Compose files are checked against the reference Docker setup.
