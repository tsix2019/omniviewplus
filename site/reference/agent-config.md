# Agent configuration

`ovp-agent` takes each setting from three places. From highest to lowest priority:

1. Command-line flag
2. Environment variable
3. Configuration file (YAML)

`ovp-agent install` writes the settings it was started with, including the token, into the configuration file, so a machine set up by the install script normally needs no further editing.

## Configuration file location

| System | Path |
|---|---|
| Linux | `/etc/ovp-agent/config.yaml` |
| Windows | `%ProgramData%\OmniViewPlus\agent\config.yaml` |
| macOS | `/usr/local/etc/ovp-agent/config.yaml` |

Use the flag `--config <path>` to load a different file. A file named this way must exist; the default file is optional. A key in the file that the agent does not know is an error. The service created by `ovp-agent install` starts the agent with `run --config <path>`.

## Settings

| Environment variable | Flag | File key | Default | Description |
|---|---|---|---|---|
| `OVP_HUB` | `--hub` | `hub` | none, required | Address of the hub, an `http` or `https` URL such as `https://mon.example.com` |
| `OVP_TOKEN` | `--token` | `token` | empty | Device token |
| `OVP_TOKEN_FILE` | `--token-file` | `token_file` | empty | Read the device token from this file |
| `OVP_ENROLL_TOKEN` | `--enroll-token` | `enroll_token` | empty | Enrollment token, used to register the machine on first contact |
| `OVP_NAME` | `--name` | `name` | empty | Display name used when the device registers for the first time |
| `OVP_STATE_DIR` | `--state-dir` | `state_dir` | `/var/lib/ovp-agent` on Linux, `/usr/local/var/ovp-agent` on macOS, `%ProgramData%\OmniViewPlus\agent` on Windows | Directory for the agent's state file. On OpenWrt, `ovp-agent install` uses `/etc/ovp-agent` instead, because `/var` is in RAM there |
| `OVP_COLLECTORS` | `--collectors` | `collectors` | `all` | Comma-separated list of collectors. Prefix a name with `-` to disable it, for example `all,-diskio`. Unknown names are reported as a warning |
| `OVP_PROBE_ALLOW` | `--probe-allow` | `probe_allow` | `local` | Which targets this agent may probe. See [Probe allowlist](#probe-allowlist) |
| `OVP_CA_FILE` | `--ca-file` | `ca_file` | empty | PEM file with an additional CA certificate to trust, for a hub that uses a private or self-signed certificate. It is added to the system's trusted certificates, and HTTPS probes trust it too |
| `OVP_PUBLIC_IP_URL` | `--public-ip-url` | `public_ip_url` | empty | Address that answers with this machine's public IP. Empty means the public IP is not looked up |
| `OVP_UPDATE_CHECK` | `--update-check` | `update_check` | `true` | Allow upgrades pushed by the hub and local update checks. Write the flag as `--update-check=false` |
| `OVP_GITHUB_MIRROR` | `--github-mirror` | `github_mirror` | empty | Mirror prefix for downloads from GitHub |
| `OVP_LOG_LEVEL` | `--log-level` | `log_level` | `info` | `debug`, `info`, `warn` or `error` |
| `OVP_DOCKER_HOST` | `--docker-host` | `docker_host` | `unix:///var/run/docker.sock` | Container runtime socket for the `containers` collector and container logs. For Podman use its compatible socket, such as `unix:///run/podman/podman.sock` |
| `OVP_SMARTCTL` | `--smartctl` | `smartctl` | empty (look up `smartctl` in `PATH`) | Path of the `smartctl` executable for the `smart` collector |
| `OVP_CONTAINER_LOGS` | `--container-logs` | `container_logs` | `true` | With `false` the agent does not offer container logs and refuses log requests from the hub |

`ovp-agent install` also takes `--enable-docker` and `--enable-smart` (the install script passes them on). Under systemd, `--enable-docker` adds the service to the `docker` group, and `--enable-smart` adds it to the `disk` group and grants `CAP_SYS_RAWIO` and `CAP_SYS_ADMIN`, so that the `containers` and `smart` collectors can read their data. Both make the agent's service user root-equivalent; they are off by default. The choice is stored in the configuration file as `enable_docker` and `enable_smart`, so a later install keeps it. To take a grant back, re-run the install script with `--disable-docker` or `--disable-smart` (or `--enable-docker=false`, `--enable-smart=false`); the script runs a freshly downloaded copy as root, which the service user cannot have modified. They have no environment variable and only affect systemd units.

Two more switches exist that are not in the table. `--config` is a flag only (see above). `OVP_INSTALL_TYPE` is an environment variable only: `docker`, `package` or unset for a plain binary. The Docker image sets it to `docker`; for `docker` and `package` the agent never replaces its own binary, because the image or the package manager owns it. You normally never set it yourself.

The host paths that the Docker image reads metrics from are set with the separate variables `HOST_PROC`, `HOST_SYS`, `HOST_ETC` and `HOST_ROOT`. See [Install with Docker](/guide/install-docker#agent).

### Tokens

The agent needs a token from at least one of these sources, otherwise it refuses to start and says so. When several are present they are used in this order:

1. `OVP_TOKEN` (or the flag or file key of the same name), then `OVP_TOKEN_FILE`
2. the state file, which holds the device token the hub issued after an enrollment, if it was issued by the same hub address
3. `OVP_ENROLL_TOKEN`

Passing a token on the command line makes it visible to other users in the process list. Prefer the environment variable, the token file, or the configuration file.

## Example file

```yaml
hub: https://mon.example.com
enroll_token: ovp_enr_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx
name: web-01
collectors: all,-diskio
probe_allow: local
log_level: info
```

## Collectors

| Collector | Metrics |
|---|---|
| `host` | CPU usage (total and per core), memory, swap, load averages, uptime |
| `disk` | Used and total space and usage per mount point. Only real file systems are included; tmpfs, overlay, squashfs and similar are left out |
| `diskio` | Read and write rate and busy time per whole disk, not per partition |
| `net` | Receive and transmit rate and totals per interface and summed. Loopback and virtual interfaces (`lo`, `docker*`, `veth*`, `br-*` and similar) are left out |

The agent also sends a hardware inventory (system, CPU, memory, disks, network interfaces, mainboard) and its IP addresses. It does not read any serial numbers.

Metrics a platform cannot provide are reported as not supported and shown that way in the panel: load averages on Windows, and disk busy time on Windows and macOS. Per-core CPU usage is not reported on machines with more than 64 cores.

## Probe allowlist

Probes are configured on the hub but run on the agent. `OVP_PROBE_ALLOW` is set on the agent's own machine and limits which HTTP and TCP targets it will contact, so that the hub cannot use the probe feature to make an agent scan arbitrary addresses.

| Value | Allowed targets |
|---|---|
| `local` (default) | The machine itself and private networks: loopback, RFC 1918 and RFC 4193 private ranges, and IPv6 link-local (`fe80::/10`). IPv4 link-local `169.254.0.0/16` (which includes the cloud instance metadata address `169.254.169.254`) and AWS `fd00:ec2::/64` are never included |
| `any` | Any target |
| `none` | No HTTP or TCP probes. Cannot be combined with other entries |
| a list | Comma-separated CIDR ranges, IP addresses and host names, for example `10.0.0.0/8,status.example.com`. `local` and `any` may be mixed into the list |

The check is made on the IP address a name resolves to, and the connection then uses exactly that address, so a second DNS answer cannot redirect it. HTTP redirects are checked the same way. A probe to a target that is not allowed fails with the detail `blocked by agent allowlist`. Process probes are not affected by the allowlist. The value must not be empty; use `none` to turn probes off.

## State file

`<state_dir>/state.json` holds the device id, the device token and the hub address it belongs to. It is created with file mode `0600` and written only when the device first registers or its token changes. If the hub address in the file differs from the configured one, the stored token is ignored. The directory may also hold a `machine-id` file, which the agent creates to recognise the machine when the operating system offers no machine id of its own.

## Commands

```
ovp-agent run         run in the foreground (default command)
ovp-agent version     version and contact information
ovp-agent update      check GitHub and upgrade (--check only checks)
ovp-agent install     write the configuration file and register the agent as a system service
ovp-agent uninstall   remove the system service (configuration and state are kept)
ovp-agent diagnose    print one collection run of every collector and what is not supported
```

`install`, `diagnose` and `run` accept the flags above. `diagnose` does not contact the hub. `install` and `uninstall` need root or administrator rights. Run as root or administrator, `install`, `uninstall`, `update` and `diagnose` refuse a binary that another account may have modified, such as the installed one, unless `--force` is given; see [Running the agent as root](/guide/install-script#root-and-force). Only root and the service user (on Windows, administrators and the service) may read the configuration file, so `diagnose` run as another user needs an empty configuration: `--config /dev/null`, or `--config NUL` on Windows. `diagnose` needs no token.

## Connection behaviour

- The agent connects out to `<hub>/ws/agent` and reconnects with increasing delays from 1 up to 60 seconds, with a little random jitter.
- While disconnected it keeps the most recent reports in memory (the last 120 at the default interval) and sends them after reconnecting, so short outages leave no gap in the charts. Nothing is written to disk for this.
- If the hub rejects the token, the agent retries only every 5 minutes.
- A reverse proxy in front of the hub must allow the WebSocket upgrade on `/ws/agent`. See [Hub configuration](/reference/hub-config#behind-a-reverse-proxy).
