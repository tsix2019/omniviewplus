# QNAP

On a QNAP NAS the **hub** runs as a Container Station application. The **agent** runs either as the app `OmniViewPlusAgent` (a QPKG) or as a Container Station application. The app runs the agent natively as root, like every QTS app service, so it reads more than the container (see [Known limitations](#known-limitations)). Install only one agent per NAS.

## Supported versions

- Available from OmniViewPlus v0.5.0.
- **Hub and agent as containers:** QTS 5 or QuTS hero h5 with Container Station 3. The images exist for `amd64`, `arm64` and `arm/v7`.
- **Agent app:** QTS 5.0 or later, or QuTS hero. There are two builds: `omniviewplus-agent_<version>_qnap_x86_64.qpkg` for Intel and AMD models and `omniviewplus-agent_<version>_qnap_arm_64.qpkg` for 64-bit ARM models. 32-bit ARM models have no app; use the container there if Container Station runs on them.

The app files are attached to each full release some time after it is published; pre-releases have none.

## Install

### Hub

1. Install **Container Station** from App Center.
2. Open [hub.yaml](https://github.com/tsix2019/omniviewplus/blob/main/packaging/qnap/compose/hub.yaml) and copy its content.
3. In Container Station create an application: name `omniviewplus-hub`, paste the YAML, validate it and create it.
4. Open `http://<NAS>:4399` and create the administrator. The setup wizard asks for a one-time setup code. Log in to the NAS with SSH and read it:

```sh
docker logs ovp-hub
docker exec ovp-hub cat /data/setup-code
```

The hub runs as user `10001`, not as root, and keeps its data in a Docker volume whose name ends in `ovp-hub-data`. Set `OVP_PUBLIC_URL` in the YAML when the hub is reached through a name or a reverse proxy.

### Agent as an app

1. In the panel of your hub go to **Settings → Devices**. **Add device** gives a one-time device token for this NAS; **New enrollment token** is a separate button and gives an enrollment token that several devices can use. One of the two is enough.
2. Download the `.qpkg` file for your processor from the [latest release](https://github.com/tsix2019/omniviewplus/releases/latest).
3. The app is not signed by QNAP. In App Center's settings, allow the installation of applications without a valid digital signature.
4. In App Center install the file manually and enable the app. Until it is set up, it starts nothing and only publishes a help page, which App Center's **Open** shows.
5. Log in to the NAS with SSH as `admin` (the file belongs to root and has mode `0600`) and open the settings file:

```sh
cd "$(/sbin/getcfg OmniViewPlusAgent Install_Path -f /etc/config/qpkg.conf)"
vi config.yaml
```

6. Fill in `hub` and one of the two tokens (`enroll_token` or `token`), and save. The token is typed into the file, never on a command line:

```yaml
hub: "https://mon.example.com"
enroll_token: "<enrollment token>"
token: ""
name: ""
```

7. Stop and start the app in App Center. The NAS appears in the panel within a minute; if it does not, read `ovp-agent.log` in the same directory.

### Agent as a container

The container is the same as the agent service in [`deploy/docker-compose.yml`](https://github.com/tsix2019/omniviewplus/blob/main/deploy/docker-compose.yml): it runs as user `10001`, not privileged, in the host's network and process namespace, with read-only access to `/proc`, `/sys` and the root file system (`HOST_ROOT`). The Docker socket is not mounted (see [Install with Docker](/guide/install-docker#containers-and-the-docker-socket)).

1. Get a token as in step 1 above.
2. Open [agent.yaml](https://github.com/tsix2019/omniviewplus/blob/main/packaging/qnap/compose/agent.yaml) and copy it.
3. Create a Container Station application `omniviewplus-agent` from it, as for the hub. In Container Station's YAML editor replace the `${…}` value of `OVP_HUB` with the hub address and that of `OVP_TOKEN` or `OVP_ENROLL_TOKEN` with the token. Whether Container Station can supply these values from variables instead has not been verified.

The links above point to the files on `main`. For a given release, open the same path under its tag (for example `v0.5.0`), so that the file matches that release's images.

After the first start the device token is kept in the volume whose name ends in `ovp-agent-state`. You can then remove the token from the YAML again and recreate the application. Container Station keeps the YAML, and anyone who can run `docker inspect` on the NAS can read the container's environment, including a token that is still set.

## Configuration

**App.** The settings are in `config.yaml` in the app's directory. The app creates it once, at the first installation, with mode `0600` and owner root, and upgrades leave it alone. Edit it as in the installation, then stop and start the app. To see the log and the owners of the files:

```sh
cd "$(/sbin/getcfg OmniViewPlusAgent Install_Path -f /etc/config/qpkg.conf)"
tail -n 50 ovp-agent.log
ls -ln
```

Any key of the [agent configuration](/reference/agent-config) can be added, but only those: a misspelt key stops the agent, and `ovp-agent.log` says why. The `hub` address must not contain a user name or password; the app refuses to start the agent then. The app sets `OVP_STATE_DIR` to the `state` directory next to `config.yaml`, which overrides a `state_dir` key; the device token is kept there.

The agent runs as root, so it can read SMART data (where the NAS has `smartctl`), the NAS's containers through the Docker socket and their logs without any opt-in. To stop it from offering container logs, add `container_logs: false`; to leave out collectors, use the `collectors` key.

**Containers.** Change the settings in the application's YAML and recreate it. They are listed in the [hub configuration](/reference/hub-config) and the [agent configuration](/reference/agent-config).

## Upgrade

The panel shows when a new version is out. Neither the app nor the containers replace themselves (`OVP_INSTALL_TYPE` is `package` and `docker`). The app also installs a marker file `.install-type` next to the agent binary, owned by root and containing `package`, so `ovp-agent` commands run by hand over SSH know it is a package install too, and `ovp-agent update` does not replace the binary.

- **App:** download the new `.qpkg` and install it manually again. `config.yaml` and the `state` directory are not part of the package, so the upgrade keeps them (not verified on a NAS yet).
- **Containers:** change the image tag in the application's YAML, for example `ghcr.io/tsix2019/omniviewplus-hub:latest` to `ghcr.io/tsix2019/omniviewplus-hub:0.5.0`, and recreate the application.

## Uninstall

- **App:** remove it in App Center. This removes the app's directory, including `config.yaml` and the device token. A reinstalled app needs a token again.
- **Containers:** remove the applications in Container Station. Check afterwards which volumes are left, and remove them only if you no longer need the data (the one ending in `ovp-hub-data` is the hub's database and master key):

```sh
docker volume ls | grep ovp-
```

Finally delete the device in the panel under **Settings → Devices**.

## Known limitations

- **The app checks who owns its files.** QTS runs the app's service script and the agent as root. At installation the app gives every file in its directory to root and removes write permission for group and others. Before every start the service script checks this again and refuses to start the agent if anything in the directory belongs to another user, is writable by group or others, or if the binary or the directory is a symbolic link. App Center then reports that the app did not start. Do not change owners or permissions in that directory; if it refuses, reinstall the app. If QTS itself writes such a file there after the installation, the agent does not start (not verified on a NAS yet). To see the reason, run the service script by hand in the app's directory:

```sh
cd "$(/sbin/getcfg OmniViewPlusAgent Install_Path -f /etc/config/qpkg.conf)"
sh ./OmniViewPlusAgent.sh restart
```

- **Read-only is not guaranteed for every file system.** The root file system is mounted read-only, but Docker makes the file systems mounted below it (the NAS's data volumes, for example) read-only only with Docker Engine 25.0 or later on Linux 5.12 or later. With an older kernel or engine they are mounted read-write inside the container from the start, so they are writable there wherever their permissions allow user `10001`. Many NAS kernels are older than 5.12. A file system mounted on the host after the agent started reaches the container with its own mount options too. The agent never writes there; the risk is a compromised agent. `uname -r` and `sudo docker version` on the NAS show the kernel and the engine version. Not verified on a NAS.
- **The container reads less.** The image has no `smartctl`, `zpool` or `btrfs`, so SMART data, ZFS and btrfs pools and services are reported as not supported in the container. Containers need the Docker socket, which makes the agent container root-equivalent on the host.
- The app has no settings page; the settings are edited in `config.yaml` over SSH.
- QTS does not restart the agent if it stops. Stop and start the app and read `ovp-agent.log`.
- There is no hub app; run the hub as a container.
- The `.qpkg` files are unsigned convenience files and need App Center's option for applications without a valid digital signature. They are attached after the release is published and are not listed in the signed `SHA256SUMS`, so `SHA256SUMS.sig` does not cover them. The agent binaries inside are the release's own, checked against the signed `SHA256SUMS` when the app was built.

## Verification status

**Not verified.**

Nobody has gone through this page on a QNAP NAS yet, and the app has not been built with QNAP's QDK outside CI. Its service script and installation routine are tested automatically on every change, including the ownership check, and the Compose files are checked against the reference Docker setup.
