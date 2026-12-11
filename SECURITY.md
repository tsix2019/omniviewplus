# Security Policy

## Reporting a vulnerability

Please do not open a public issue for a security problem.

Send the details to **<tsix2019@gmail.com>**. You will receive a reply within 7 days.

A useful report contains:

- the affected component (hub, agent, web panel, install script, Docker image or release files) and its version (`ovp-hub version`, `ovp-agent version`)
- how it was installed (binary, install script or Docker) and on which operating system and architecture
- the steps to reproduce the problem, or a proof of concept
- what an attacker gains

Please give us a reasonable amount of time to release a fix before you publish details. We will keep you informed about progress and credit you in the release notes unless you prefer to stay anonymous.

## Supported versions

Security fixes are made for the latest released version. Please upgrade to the latest release before reporting.

## Scope

In scope:

- `ovp-hub`, `ovp-agent` and the web panel built from this repository
- the agent protocol and the REST API
- the install scripts served by the hub (`install.sh`, `install.ps1`) and `deploy/install-hub.sh`
- the official Docker images `ghcr.io/tsix2019/omniviewplus-hub` and `ghcr.io/tsix2019/omniviewplus-agent`
- the release and update mechanism: release files, `SHA256SUMS` and its signature

Out of scope:

- problems that require an attacker who already has an administrator account on the hub or root access to the machine
- weaknesses caused by a deployment's own configuration, such as exposing the hub without TLS or with a weak administrator password
- vulnerabilities in third-party software that OmniViewPlus does not ship
- denial of service by flooding a hub with network traffic
- reports produced by automated scanners without a demonstrated impact

## Security design

These properties are intentional. A way around any of them is a vulnerability we want to hear about.

- **No remote execution, by design.** OmniViewPlus has no remote terminal, no file manager and no remote command execution, and none will be added. The agent does not execute commands sent by the hub. (An agent upgrade pushed by the hub is a different path, see "Known limitations" below.)
- **Agents only connect out.** An agent opens a connection to the hub and does not listen on a port.
- **Probe allowlist.** Each agent decides locally which targets it may probe; the default is the machine itself and private networks. The check is made on the resolved IP address, and the connection uses that address, to prevent DNS rebinding.
- **Tokens are stored as hashes.** Device, enrollment and API tokens and session identifiers are stored only as hashes and are shown once.
- **Secrets are encrypted at rest.** Notification channel secrets and TOTP secrets are encrypted with a master key that is kept outside the database and outside database backups. Two-step verification recovery codes are stored as an HMAC-SHA256 under a key derived from that master key, not as plain hashes.
- **Verified self-updates.** `ovp-hub update` and `ovp-agent update` verify the Ed25519 signature of `SHA256SUMS` with a public key compiled into the binaries, then check the file against it. A build without an embedded key refuses to install anything downloaded from GitHub. The install scripts and `deploy/install-hub.sh` check `SHA256SUMS` only, not its signature.
- **Least privilege.** On systemd and OpenRC systems the agent runs as a dedicated user, on Windows as its own virtual service account `NT SERVICE\OmniViewPlusAgent`, and the hub Docker image runs as a non-root user. By default that user is unprivileged: the systemd unit has an empty capability bounding set and no supplementary groups. Two install options lift this on systemd, and both are off by default: `--enable-docker` adds the `docker` group, and `--enable-smart` adds the `disk` group and the capabilities `CAP_SYS_RAWIO` and `CAP_SYS_ADMIN`. Each of them makes the agent's service user root-equivalent: the Docker socket lets it start a privileged container, the `disk` group lets it read and write every disk, and `CAP_SYS_ADMIN` is close to full root. The same holds for an agent container that is given the host's Docker socket. Without these options the container and SMART collectors report their metrics as not supported.
- **Fixed external commands.** The agent runs only commands whose names and arguments are compiled in (`smartctl`, `nvidia-smi`, `intel_gpu_top`, `zpool`, `btrfs`, `systemctl` and the package managers' list commands), without a shell, with a time limit and with an environment that does not contain the agent's tokens. The only outside input on a command line is a disk or pool name that the tool itself listed, or a btrfs mount point from `/proc/mounts`. The Docker Engine API is used with `GET` requests only. A container name from the hub is checked against a strict pattern and used only in the request path.
- **Container logs are operator data.** Opening a container log needs the operator role through a signed-in session or a `write`-scope API token; viewers and `read`-scope tokens are refused. Every opened log is written to the audit log. The hub passes log data through without storing it. An agent can refuse logs entirely with `OVP_CONTAINER_LOGS=false`.
- **Root does not run the service's binary.** The agent's service account may modify the agent's install directory, so that the agent can upgrade itself. The install scripts never run the installed binary with root or administrator rights: they run only a freshly downloaded, verified copy, and `--uninstall` / `-Uninstall` remove the service through the service manager. Run as root, `ovp-agent install`, `uninstall`, `update` and `diagnose` refuse a binary that root does not own or that others can write to, unless `--force` is given. On Windows the rule goes by location: run from an elevated prompt, they refuse to run from the agent's program directory, which the service account may modify, unless `--force` is given. The hub follows the same rule on Unix: a script install's `/opt/ovp-hub` belongs to the `ovp-hub` service user so that the hub can update itself, and run as root, `ovp-hub update`, `user`, `backup` and `doctor` refuse a binary, or a directory holding it, that root does not own or that others can write to, unless `--force` is given. `serve` is not checked, as the systemd unit runs it as the service user. The hub has no such check on Windows, and in Docker it already runs as a non-root user.
- **Login protection.** Five failed logins within 15 minutes lock that user name, and separately that address, for 15 minutes, and a security notification is sent to the notification channels. Two-step verification (TOTP) is available, and each code works only once.

## Known limitations

- **A compromised hub can push code to its agents.** An agent upgrade pushed from the hub is checked only against the SHA-256 and size that the hub announces, so an attacker who controls the hub can have agents install a binary of their choice. The agent still never executes arbitrary commands from the hub, but the upgrade path is a way to run new code. Closing this by forwarding the signed `SHA256SUMS` to agents is planned for phase 2. Until then, protect the hub as you would any system that manages your machines, and serve it over `https`.
- **The agent's service account can replace its own binary.** Self-upgrade needs write access to the install directory (`/opt/ovp-agent`, or `%ProgramFiles%\OmniViewPlus\agent` on Windows), so an attacker who takes over the agent service can also replace the agent binary there. The refusal described under "Root does not run the service's binary" runs inside that binary, so it guards the documented commands but cannot stop a binary that was already replaced: never run the installed binary as root or administrator, and use `--force` only with a copy you have verified yourself. The same holds for the hub's `/opt/ovp-hub` and the `ovp-hub` service user with a script install. A separate privileged update helper, which would let the install directory belong to root, is planned for phase 2. With `--enable-docker` or `--enable-smart` this matters more: whoever takes over such an agent is root-equivalent and can also replace the binary that keeps these rights.
- **The opt-in grants are kept until they are taken back.** `--enable-docker` and `--enable-smart` are stored in the agent's configuration file, and a later install without them keeps them. They are revoked only by re-running the install script with `--disable-docker` or `--disable-smart`. An agent upgraded from v0.1 keeps its v0.1 service definition, without any grant, until the install script is run again.
