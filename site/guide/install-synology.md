# Synology DSM

On a Synology NAS the **hub** runs as a Container Manager project. The **agent** runs either as the package `OmniViewPlusAgent` or as a Container Manager project. The package is the simpler install, but it runs as an unprivileged package user and reads less than the container (see [Known limitations](#known-limitations)). Install only one agent per NAS.

## Supported versions

- Available from OmniViewPlus v0.5.0.
- **Hub and agent as containers:** DSM 7.2 or later with Container Manager, on a model that Container Manager supports. The images exist for `amd64`, `arm64` and `arm/v7`.
- **Agent package:** DSM 7.0 or later. There are three builds:

| File | Processors |
|---|---|
| `omniviewplus-agent_<version>_synology_x86_64.spk` | Intel and AMD |
| `omniviewplus-agent_<version>_synology_aarch64.spk` | 64-bit ARM: Realtek RTD1296, RTD1619, RTD1619B, Marvell Armada 37xx |
| `omniviewplus-agent_<version>_synology_armv7.spk` | 32-bit ARM: Annapurna Alpine, Marvell Armada 370, 375, 38x, XP, STM Monaco |

The processor of your NAS is listed in Control Panel, Info Center. The package files are attached to each full release some time after it is published; pre-releases have none.

## Install

### Hub

1. Install **Container Manager** from Package Center.
2. Download [hub.yaml](https://github.com/tsix2019/omniviewplus/blob/main/packaging/synology/compose/hub.yaml).
3. In Container Manager create a project: name `omniviewplus-hub`, path a new folder such as `/volume1/docker/omniviewplus-hub`, source **Upload docker-compose.yml** with `hub.yaml`. Finish the wizard and let the project start.
4. Open `http://<NAS>:4399` and create the administrator. The setup wizard asks for a one-time setup code. Log in to the NAS with SSH and read it:

```sh
sudo docker logs ovp-hub
sudo docker exec ovp-hub cat /data/setup-code
```

The hub runs as user `10001`, not as root, and keeps its data in a Docker volume whose name ends in `ovp-hub-data`. Set `OVP_PUBLIC_URL` in the file before you upload it when the hub is reached through a name or a reverse proxy.

### Agent as a package

1. In the panel of your hub go to **Settings → Devices**. **Add device** gives a one-time device token for this NAS; **New enrollment token** is a separate button and gives an enrollment token that several devices can use. One of the two is enough.
2. Download the `.spk` file for your processor from the [latest release](https://github.com/tsix2019/omniviewplus/releases/latest).
3. In Package Center choose **Manual Install** and select the file. The package is not signed (DSM 7 has no signing for third-party packages), so Package Center may first ask you to allow packages from any publisher in its settings (**Trust Level**).
4. The installation wizard asks for the hub address, an optional display name and the enrollment token or the device token. The tokens are entered in password fields. Let the package start after the installation.

The NAS appears in the panel within a minute. The wizard checks the answers before anything is installed: the hub address must start with `http://` or `https://` and must not contain a user name or password, and a token may contain only letters, digits, `_` and `-`.

### Agent as a container

The container is the same as the agent service in [`deploy/docker-compose.yml`](https://github.com/tsix2019/omniviewplus/blob/main/deploy/docker-compose.yml): it runs as user `10001`, not privileged, in the host's network and process namespace, with read-only access to `/proc`, `/sys` and the root file system (`HOST_ROOT`). The Docker socket is not mounted (see [Install with Docker](/guide/install-docker#containers-and-the-docker-socket)).

1. Get a token as in step 1 above.
2. Log in with SSH and create the project folder with a `.env` file that holds the hub address and the token. The commands below ask for the token without echoing it and write the file with mode `0600`, readable by root only, so the token is not on a command line. Whether the shared folder's ACLs still give other users access to the new file has not been verified; keep the project folder in a shared folder that only administrators can open. Replace the address; for a device token write `OVP_TOKEN=` instead of `OVP_ENROLL_TOKEN=`:

```sh
sudo mkdir -p /volume1/docker/omniviewplus-agent
cd /volume1/docker/omniviewplus-agent
printf 'Token: '; read -rs OVP_T; echo
printf 'OVP_HUB=%s\nOVP_ENROLL_TOKEN=%s\n' 'https://mon.example.com' "$OVP_T" | sudo sh -c 'umask 077; cat > .env'
unset OVP_T
sudo ls -l .env
```

3. Download [agent.yaml](https://github.com/tsix2019/omniviewplus/blob/main/packaging/synology/compose/agent.yaml) and create a Container Manager project: name `omniviewplus-agent`, path `/volume1/docker/omniviewplus-agent` (the folder with `.env`), source **Upload docker-compose.yml** with `agent.yaml`.

The links above point to the files on `main`. For a given release, open the same path under its tag (for example `v0.5.0`), so that the file matches that release's images.

If creating the project fails with `required variable OVP_HUB is missing a value`, Container Manager did not read the `.env` file (not verified yet). Then replace the `${…}` values of `OVP_HUB` and of one token in the project's YAML editor instead, and delete the `.env` file.

After the first start the device token is kept in the volume whose name ends in `ovp-agent-state`, and you can remove the token line from `.env`. Anyone who can run `docker inspect` on the NAS can read the container's environment, including a token that is still set.

## Configuration

**Package.** The wizard writes `/var/packages/OmniViewPlusAgent/var/config.yaml` with mode `0600`, owned by the package user. To change a setting, edit it over SSH, then stop and run the package in Package Center:

```sh
sudo vi /var/packages/OmniViewPlusAgent/var/config.yaml
sudo tail -n 50 /var/packages/OmniViewPlusAgent/var/ovp-agent.log
```

The file holds the keys `hub`, `token` or `enroll_token`, and `name`. Any key of the [agent configuration](/reference/agent-config) can be added, but only those: a misspelt key stops the agent, and `ovp-agent.log` says why. The package sets `OVP_STATE_DIR` to `/var/packages/OmniViewPlusAgent/var/state`, which overrides a `state_dir` key; the device token is kept there.

**Containers.** Change the hub's settings in its project's YAML and build the project again; they are listed in the [hub configuration](/reference/hub-config). The agent reads `OVP_HUB`, `OVP_TOKEN`, `OVP_ENROLL_TOKEN` and `OVP_NAME` from `.env`; other [agent settings](/reference/agent-config) go into the `environment` section of its YAML. Keep `.env` at mode `0600`.

To stop a project, use **Stop**, not **Clean**. Container Manager's help says that Clean removes containers, networks, volumes and images; whether that includes the named volumes, which hold the hub's database and the agent's device token, has not been verified.

## Upgrade

The panel shows when a new version is out. Neither the package nor the containers replace themselves (`OVP_INSTALL_TYPE` is `package` and `docker`). The package also installs a marker file `.install-type` next to the agent binary, containing `package` and, like the binary, owned by the package user, so `ovp-agent` commands run by hand over SSH know it is a package install too, and `ovp-agent update` does not replace the binary.

- **Package:** download the new `.spk` and install it with **Manual Install** again. There is no wizard on an upgrade; `config.yaml` and the device token are kept.
- **Containers:** in the project's YAML change the image tag, for example `ghcr.io/tsix2019/omniviewplus-hub:latest` to `ghcr.io/tsix2019/omniviewplus-hub:0.5.0`, and build the project again. Over SSH, the following pulls a newer `latest`; whether DSM's Container Manager provides the `docker compose` command and accepts a project updated outside its interface has not been verified:

```sh
cd /volume1/docker/omniviewplus-hub
sudo docker compose pull
sudo docker compose up -d
```

## Uninstall

- **Package:** uninstall it in Package Center. The uninstall wizard asks whether to keep or delete the settings and the device token. Kept settings let a reinstalled package report as the same device, as long as the hub address stays the same.
- **Containers:** stop the project, then delete it. Check afterwards which volumes are left, and remove them only if you no longer need the data (the one ending in `ovp-hub-data` is the hub's database and master key):

```sh
sudo docker volume ls | grep ovp-
```

Delete the agent's `.env` file with the project folder. Finally delete the device in the panel under **Settings → Devices**.

## Known limitations

- **The package reads less.** It runs as its own unprivileged user (`run-as: package`). Expected to work: CPU, memory, load, network, disk I/O, disk usage of the volumes, temperatures where DSM exposes them, md arrays, failed systemd units, processes (some fields of other users' processes may be missing) and probes. Not available: SMART data, containers, btrfs pool usage and GPU metrics; they are reported as not supported. This list has not been measured on a NAS yet.
- **The container reads less than a host install, too.** The image has no `smartctl` or `btrfs`, so SMART data, btrfs pools and services are reported as not supported. Containers need the Docker socket, which makes the agent container root-equivalent on the host; `stat -c %g /var/run/docker.sock` gives the group to add (on DSM it may be `0`, not verified).
- **Read-only is not guaranteed for every file system.** The root file system is mounted read-only, but Docker makes the file systems mounted below it (the NAS's data volumes, for example) read-only only with Docker Engine 25.0 or later on Linux 5.12 or later. With an older kernel or engine they are mounted read-write inside the container from the start, so they are writable there wherever their permissions allow user `10001`. Many NAS kernels are older than 5.12. A file system mounted on the host after the agent started reaches the container with its own mount options too. The agent never writes there; the risk is a compromised agent. `uname -r` and `sudo docker version` on the NAS show the kernel and the engine version. Not verified on a NAS.
- **`rslave` on DSM is not verified.** The root mount uses `ro,rslave`, which needs `/` to be a shared mount. If the container does not start because of the mount propagation, change `ro,rslave` to `ro`; volumes mounted later then appear after a restart of the agent.
- **Not verified:** whether Container Manager reads `.env`, whether the shared folder's ACLs expose it, whether Clean deletes named volumes, and the upgrade over SSH.
- DSM does not restart the agent if it stops. Start the package again and read `ovp-agent.log`.
- Do not run `ovp-agent diagnose` as root on the package's binary, and do not use `--force`: run as root it refuses a binary that root does not own, which is the rule that keeps root from running a file the package user can change.
- There is no hub package; run the hub as a container.
- The `.spk` files are unsigned convenience files. They are attached after the release is published and are not listed in the signed `SHA256SUMS`, so `SHA256SUMS.sig` does not cover them. The agent binary inside is the release's own, checked against the signed `SHA256SUMS` when the package was built.

## Verification status

**Not verified.**

Nobody has gone through this page on a Synology NAS yet. The package is assembled and tested automatically on every change (its contents, the scripts under three shells, the installation wizard's checks), and the Compose files are checked against the reference Docker setup.
