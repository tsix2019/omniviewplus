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
- **Probe allowlist.** Each agent decides locally which targets it may probe; the default is the machine itself and private networks. The check is made on the resolved IP address, and the connection uses that address, to prevent DNS rebinding. It covers every connection a probe makes: `http`, `tcp`, `icmp` and `tls` probes, every step and every redirect of a `multistep` probe, and the server of a `dns` probe that names one. `process` and `container` probes only look at the local machine. A `dns` probe without a server of its own asks the system resolver, so the agent's resolver looks up names chosen on the hub. Neither the agent nor the hub uses a proxy from the environment for probes, as a proxy would hide the real destination.
- **Probes do not write by default.** A `multistep` probe sends only `GET` and `HEAD` requests without a body, and may not carry values from one response into a later request, unless the machine that runs it opts in: `probe_write` / `OVP_PROBE_WRITE=true` (install script: `--probe-write`) on an agent, `OVP_HUB_PROBE_WRITE=true` on the hub. A refused step is never sent. Even with the opt-in, variables cannot appear in the scheme or host of a URL, and hop-by-hop, `Proxy-*` and method-override headers cannot be set. Probe results never contain response content: failure details name the status, the size and the expectation that failed, and a failed JSON condition names only the type of the value found.
- **Probes the hub runs itself.** Operators can create probes that the hub runs (`runner` `hub`), limited by `OVP_HUB_PROBE_ALLOW` with the same address checks. Its default, `any`, reaches everything the hub can reach, including services on the hub's own loopback, such as its API on `127.0.0.1`, and its local network; set `local`, a list or `none` to narrow it. On the hub, `any` never covers the cloud-metadata ranges `169.254.0.0/16` and `fd00:ec2::/64`: they open only through an explicit address or CIDR entry, not through a host name that resolves into them. Results, latencies and short failure details (for example a status code, or the records a DNS lookup returned when they did not match) are visible to every user of the hub.
- **Heartbeat tokens.** A push probe's token is stored only as a SHA-256 hash and shown once. It is the only credential of `/api/v1/push/<token>`, which needs no login; an unknown token, a malformed one and the token of a disabled probe get the same `404`, and a token is limited to 60 requests a minute. The hub never logs the token, but it travels in the URL path, so a reverse proxy in front of the hub writes it to its access log.
- **Secrets in probe definitions.** URLs with credentials are refused. Header values and bodies of `multistep` steps are shown as `********` to viewers and `read`-scope API tokens; operators and administrators see them. They are stored unencrypted, because the agents need them, and a query string is shown as stored, so secrets belong in headers, not in URLs.
- **Domain lookups go to RDAP.** A `domain` probe asks `rdap.org`, which redirects to the registry's RDAP server, over HTTPS and to public addresses only. This tells them which domains you monitor. Only a date or a fixed error text from the lookup reaches the result.
- **Tokens are stored as hashes.** Device, enrollment and API tokens and session identifiers are stored only as hashes and are shown once.
- **Secrets are encrypted at rest.** Notification channel secrets and TOTP secrets are encrypted with a master key that is kept outside the database and outside database backups. Two-step verification recovery codes are stored as an HMAC-SHA256 under a key derived from that master key, not as plain hashes.
- **Verified self-updates.** `ovp-hub update` and `ovp-agent update` verify the Ed25519 signature of `SHA256SUMS` with a public key compiled into the binaries, then check the file against it. A build without an embedded key refuses to install anything downloaded from GitHub. The install scripts and `deploy/install-hub.sh` check `SHA256SUMS` only, not its signature.
- **Least privilege.** On systemd and OpenRC systems the agent runs as a dedicated user, on Windows as its own virtual service account `NT SERVICE\OmniViewPlusAgent`, and the hub Docker image runs as a non-root user. By default that user is unprivileged: the systemd unit has an empty capability bounding set and no supplementary groups. Two install options lift this on systemd, and both are off by default: `--enable-docker` adds the `docker` group, and `--enable-smart` adds the `disk` group and the capabilities `CAP_SYS_RAWIO` and `CAP_SYS_ADMIN`. Each of them makes the agent's service user root-equivalent: the Docker socket lets it start a privileged container, the `disk` group lets it read and write every disk, and `CAP_SYS_ADMIN` is close to full root. The same holds for an agent container that is given the host's Docker socket. Without these options the container and SMART collectors report their metrics as not supported. No option grants `CAP_NET_RAW`: ICMP probes use unprivileged ICMP sockets, which Linux allows for the groups in `net.ipv4.ping_group_range`, and an agent or hub that cannot open one simply does not run ICMP probes.
- **Fixed external commands.** The agent runs only commands whose names and arguments are compiled in (`smartctl`, `nvidia-smi`, `intel_gpu_top`, `zpool`, `btrfs`, `systemctl` and the package managers' list commands), without a shell, with a time limit and with an environment that does not contain the agent's tokens. The only outside input on a command line is a disk or pool name that the tool itself listed, or a btrfs mount point from `/proc/mounts`. The Docker Engine API is used with `GET` requests only. A container name from the hub, for container logs or a `container` probe, is checked against a strict pattern and used only in the request path. Probes run no external commands: ICMP uses sockets, not the `ping` program.
- **Container logs are operator data.** Opening a container log needs the operator role through a signed-in session or a `write`-scope API token; viewers and `read`-scope tokens are refused. Every opened log is written to the audit log. The hub passes log data through without storing it. An agent can refuse logs entirely with `OVP_CONTAINER_LOGS=false`.
- **Root does not run the service's binary.** The agent's service account may modify the agent's install directory, so that the agent can upgrade itself. The install scripts never run the installed binary with root or administrator rights: they run only a freshly downloaded, verified copy, and `--uninstall` / `-Uninstall` remove the service through the service manager. Run as root, `ovp-agent install`, `uninstall`, `update` and `diagnose` refuse a binary that root does not own or that others can write to, unless `--force` is given. On Windows the rule goes by location: run from an elevated prompt, they refuse to run from the agent's program directory, which the service account may modify, unless `--force` is given. The hub follows the same rule on Unix: a script install's `/opt/ovp-hub` belongs to the `ovp-hub` service user so that the hub can update itself, and run as root, `ovp-hub update`, `user`, `backup` and `doctor` refuse a binary, or a directory holding it, that root does not own or that others can write to, unless `--force` is given. `serve` is not checked, as the systemd unit runs it as the service user. The hub has no such check on Windows, and in Docker it already runs as a non-root user.
- **Login protection.** Five failed logins within 15 minutes lock that user name, and separately that address, for 15 minutes, and a security notification is sent to the notification channels. Two-step verification (TOTP) is available, and each code works only once.

## Known limitations

- **A compromised hub can push code to its agents.** An agent upgrade pushed from the hub is checked only against the SHA-256 and size that the hub announces, so an attacker who controls the hub can have agents install a binary of their choice. The agent still never executes arbitrary commands from the hub, but the upgrade path is a way to run new code. Closing this by forwarding the signed `SHA256SUMS` to agents is planned for phase 2. Until then, protect the hub as you would any system that manages your machines, and serve it over `https`.
- **The agent's service account can replace its own binary.** Self-upgrade needs write access to the install directory (`/opt/ovp-agent`, or `%ProgramFiles%\OmniViewPlus\agent` on Windows), so an attacker who takes over the agent service can also replace the agent binary there. The refusal described under "Root does not run the service's binary" runs inside that binary, so it guards the documented commands but cannot stop a binary that was already replaced: never run the installed binary as root or administrator, and use `--force` only with a copy you have verified yourself. The same holds for the hub's `/opt/ovp-hub` and the `ovp-hub` service user with a script install. A separate privileged update helper, which would let the install directory belong to root, is planned for phase 2. With `--enable-docker` or `--enable-smart` this matters more: whoever takes over such an agent is root-equivalent and can also replace the binary that keeps these rights.
- **`OVP_HUB_PROBE_WRITE` lets every operator write to whatever the hub reaches.** With it on and the default `OVP_HUB_PROBE_ALLOW=any`, any operator (not only an administrator) can create a hub-run `multistep` probe that sends `POST`, `PUT` and `DELETE` requests with bodies to everything the hub can reach: the internet, the hub's local network and services on the hub host's own loopback, where unauthenticated admin interfaces are common (a Docker API on `tcp://127.0.0.1:2375`, for example, is root on the hub host). Leave it off unless you need it, and when it is on, set `OVP_HUB_PROBE_ALLOW` to a narrow list of the targets those probes need.
- **`probe_write` lets the hub's operators write to the agent's neighbours.** With the opt-in on, a `multistep` probe defined on the hub can send `POST`, `PUT` and `DELETE` requests with bodies to every target the agent's allowlist permits, by default the machine itself and its private networks, where unauthenticated admin interfaces are common (a Docker API on `tcp://127.0.0.1:2375`, for example, is root on the host). A compromised hub can use it the same way. Turn it on only where that is acceptable, and keep the allowlist narrow.
- **The opt-in grants are kept until they are taken back.** `--enable-docker` and `--enable-smart` are stored in the agent's configuration file, and a later install without them keeps them. They are revoked only by re-running the install script with `--disable-docker` or `--disable-smart`. `probe_write` is kept the same way and turned off with `--probe-write=false`. An agent upgraded from v0.1 keeps its v0.1 service definition, without any grant, until the install script is run again.
