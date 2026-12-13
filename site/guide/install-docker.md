# Install with Docker

Two images are published on the GitHub Container Registry:

| Image | Platforms |
|---|---|
| `ghcr.io/tsix2019/omniviewplus-hub` | `linux/amd64`, `linux/arm64`, `linux/arm/v7` |
| `ghcr.io/tsix2019/omniviewplus-agent` | `linux/amd64`, `linux/arm64`, `linux/arm/v7`, `linux/386`, `linux/riscv64` |

## Hub

### Docker Compose

```yaml
services:
  ovp-hub:
    image: ghcr.io/tsix2019/omniviewplus-hub:latest
    container_name: ovp-hub
    restart: unless-stopped
    ports:
      - "4399:4399"
    volumes:
      - ovp-hub-data:/data
    environment:
      # The address users and agents use to reach the hub. Needed behind a
      # reverse proxy; remove the line if you reach the hub directly.
      OVP_PUBLIC_URL: "https://mon.example.com"

volumes:
  ovp-hub-data:
```

```sh
docker compose up -d
```

Then open port `4399` in a browser and follow the [quick start](/guide/quick-start) from step 2. The setup wizard asks for a one-time setup code; read it with `docker logs ovp-hub` (the warning that contains `setup_code=`) or `docker exec ovp-hub cat /data/setup-code`. The repository also contains this file as [`deploy/docker-compose.yml`](https://github.com/tsix2019/omniviewplus/blob/main/deploy/docker-compose.yml), with the agent service ready to uncomment.

### What the image does

- The hub runs as the unprivileged user `10001`.
- All state is under `/data`: the database, the master key file `master.key`, backups in `/data/backups` and, if you create one, `config.yaml`. Until the first administrator exists it also holds `setup-code`, the one-time code the setup wizard asks for.
- The container has a health check that calls `/healthz`.
- The image contains the agent binaries for every supported architecture, so install scripts can download the agent from your hub instead of from GitHub.

If you bind-mount a host directory instead of using a named volume, make it writable for user `10001`:

```sh
sudo mkdir -p /srv/ovp-hub
sudo chown -R 10001:10001 /srv/ovp-hub
```

### Settings

Every setting of the hub can be given as an environment variable. The full list is in [Hub configuration](/reference/hub-config). The ones most often used with Docker:

| Variable | Purpose |
|---|---|
| `OVP_PUBLIC_URL` | External address of the hub, used in install commands and notification links |
| `OVP_TRUSTED_PROXIES` | CIDR ranges of your reverse proxy, so the hub trusts its `X-Forwarded-*` headers |
| `OVP_MASTER_KEY` | Supply the master key yourself instead of keeping it in `/data/master.key` |
| `OVP_UPDATE_CHECK` | Set to `false` to turn off the daily update check |

### Behind a reverse proxy

When the hub sits behind nginx, Caddy, Traefik or similar, set both of these on the hub:

- `OVP_PUBLIC_URL`, for example `https://mon.example.com`. Without it, install commands are built from the `Host` header of each request (the hub never uses `X-Forwarded-Host`), which is wrong when the proxy rewrites `Host`, and notifications contain no link.
- `OVP_TRUSTED_PROXIES`, the address range of the proxy. The hub honours `X-Forwarded-Proto` and `X-Forwarded-For` only from these addresses; without them it sees every client as the proxy.

The proxy must also handle two paths specially:

- `/ws/agent` is a long-lived WebSocket connection, so the proxy has to pass the `Upgrade` and `Connection` headers.
- `/api/v1/stream` (live updates for the panel, server-sent events) must not be buffered.

A complete nginx example is in [`deploy/nginx.conf.example`](https://github.com/tsix2019/omniviewplus/blob/main/deploy/nginx.conf.example).

### Updating

A hub running in Docker does not replace its own binary. When the **About** page reports a new version, pull the new image and recreate the container:

```sh
docker compose pull
docker compose up -d
```

### Backups

The hub writes a consistent snapshot of the database to `/data/backups` every 24 hours and keeps the last 7. The master key is **not** part of those snapshots. Keep a copy of `/data/master.key` together with your backups. Without it, a restored database works, but notification channel secrets and two-step verification have to be set up again. Until then, users with two-step verification cannot sign in at all: turn it off for each of them first with `docker exec -it ovp-hub /opt/ovp-hub/ovp-hub user disable-totp <name>`.

## Agent

The install script is the recommended way to run the agent, because the agent reads host metrics directly. Use the container when you cannot or do not want to install a binary on the host.

```sh
docker run -d --name ovp-agent --restart unless-stopped \
  --network host --pid host \
  -v /proc:/host/proc:ro \
  -v /sys:/host/sys:ro \
  -v /:/host/root:ro,rslave \
  -v ovp-agent-state:/var/lib/ovp-agent \
  -e HOST_PROC=/host/proc -e HOST_SYS=/host/sys -e HOST_ETC=/host/root/etc \
  -e HOST_ROOT=/host/root \
  -e OVP_HUB=https://mon.example.com \
  -e OVP_ENROLL_TOKEN=<enrollment token> \
  ghcr.io/tsix2019/omniviewplus-agent:latest
```

Why each option is there:

| Option | Reason |
|---|---|
| `--network host` | Network metrics describe the host's interfaces, and probes can reach services on the host |
| `--pid host` | Process probes see the host's processes |
| `/proc`, `/sys` (read-only), `HOST_PROC`, `HOST_SYS` | CPU, memory, disk I/O and network counters of the host; the two variables tell the agent where they are mounted |
| `/` (read-only, `rslave`), `HOST_ROOT` | Disk usage of the host's file systems; `HOST_ROOT` tells the agent where the host root is mounted, so it reads the host's file systems instead of the container's, and `rslave` lets file systems the host mounts after the container started show up too |
| `ovp-agent-state` volume | Keeps the device token the hub issued, so a recreated container is the same device |

Read-only covers the file systems mounted below `/` only with Docker Engine 25.0 or later on Linux 5.12 or later, where read-only bind mounts are recursive. With an older kernel or engine, those file systems (data disks, for example) are mounted read-write inside the container, so they are writable there wherever their permissions allow user `10001`. A file system the host mounts after the container started reaches it through `rslave` with its own mount options. The agent never writes to them; the risk is a compromised agent. `uname -r` and `docker version` show the kernel and the engine version.

Instead of an enrollment token you can pass a device token with `OVP_TOKEN`. Anyone who can run `docker inspect` on the host can read environment variables of a container, so keep the token in a `.env` file or a Compose secret rather than in shell history. All settings are listed in [Agent configuration](/reference/agent-config); `deploy/docker-compose.yml` contains the same agent service as a commented-out block.

An agent running in Docker does not upgrade itself. Pull the new image and recreate the container.

### Containers and the Docker socket {#containers-and-the-docker-socket}

Without further options the agent in the container cannot see the host's containers, so the `containers` metrics are reported as not supported and container logs are not offered. To monitor the containers of this host, give the agent the Docker socket and the socket's group. The agent runs as user `10001`, so the group is needed as well as the mount:

```sh
docker run ... \
  -v /var/run/docker.sock:/var/run/docker.sock:ro \
  --group-add "$(stat -c %g /var/run/docker.sock)" \
  ...
```

`deploy/docker-compose.yml` contains the same two settings as commented-out lines in the agent service (`- /var/run/docker.sock:/var/run/docker.sock:ro` and `group_add`).

::: warning This makes the agent container root-equivalent on the host
Whoever can use the Docker socket can start a privileged container that mounts the host's `/`, so the agent container, and anyone who takes it over, then controls the host. `:ro` only makes the socket file read-only. It does not limit what can be done through the Docker API. The agent itself only sends `GET` requests. Mount the socket only if that is acceptable for this host.
:::

### What the v0.2 collectors can see in the container

| Collector | In the agent container |
|---|---|
| `sensors` | Works, from the host's `/sys` (`HOST_SYS`) |
| `gpu` | AMD from the host's `/sys`. Nvidia and Intel need `nvidia-smi` and `intel_gpu_top`, which the image does not contain |
| `smart` | Not supported: the image contains no `smartctl` |
| `pools` | Linux md arrays from the host's `/proc/mdstat`. ZFS and btrfs need `zpool` and `btrfs`, which the image does not contain |
| `containers` | Only with the Docker socket, see above |
| `services` | Not supported: in a container the agent cannot see the host's systemd units and packages, so `svc.failed` and `pkg.updates` are reported as not supported |

For SMART data, ZFS or btrfs pools and services, install the agent on the host with the [install script](/guide/install-script) instead.
