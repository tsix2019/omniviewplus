# Update checks

OmniViewPlus looks for new versions on GitHub Releases. This page explains what is sent, how downloads are verified, how to use a mirror and how to turn the feature off.

## How it works

- The hub asks `https://api.github.com/repos/tsix2019/omniviewplus/releases/latest` for the latest release. The first check runs 5 minutes after the hub starts, then once every 24 hours.
- The result is shown on the **About** page of the panel: current version, latest version and a link to the release notes. Administrators also see a small marker in the navigation when a newer version exists, and can press **Check now** (at most once a minute; repeated presses inside that time show the cached result).
- Pre-release versions are not offered.
- If GitHub cannot be reached, the check is recorded as failed and nothing else is affected.

## Privacy

The check is a single ordinary HTTPS request to GitHub. The only identifying header is `User-Agent: OmniViewPlus`. No device, user or installation information is sent, and nothing is sent to the project's author.

## Verified downloads

Every release contains `SHA256SUMS` and its Ed25519 signature `SHA256SUMS.sig`. The public key is compiled into `ovp-hub` and `ovp-agent`. A build that has no release key embedded refuses to install anything it downloads from GitHub.

Whenever the hub or an agent downloads from GitHub (`ovp-hub update`, `ovp-agent update`, and the hub fetching an agent binary from GitHub for a push upgrade), the signature of `SHA256SUMS` is verified with the built-in key and the file's SHA-256 checksum is compared with the list. A file that fails either check is rejected.

An agent that is upgraded from the panel does not talk to GitHub. It downloads the binary from your hub and checks it against the SHA-256 and size the hub announced, so it trusts the hub for that step. A compromised hub could therefore push a modified agent. This is a known limitation, planned to be closed in phase 2 by forwarding the signed checksums to agents. Give the hub an `https` address (`OVP_PUBLIC_URL`) so the download cannot be tampered with on the way.

## Upgrading the hub

| Installation | How to upgrade |
|---|---|
| Binary | Run `ovp-hub update`, as the service user for a script install (`sudo -u ovp-hub /opt/ovp-hub/ovp-hub update`, with the full path because `sudo`'s `secure_path` may leave out `/usr/local/bin`; run as root it refuses the binary the service user may have replaced, unless given `--force`). It checks, downloads the archive for your system, verifies it and replaces the binary, keeping the previous one as a `.bak` file. It does not restart the hub: restart the service afterwards (`sudo systemctl restart ovp-hub` for the systemd service). Before the new version migrates the database at its first start, it copies the database to `ovp.db.pre-update-<version>` next to it, which needs free disk space for a copy the size of the database; without it the start fails and the old binary is put back. If the new version fails to start, it puts the old binary back, restores the database from that copy, and exits with code 11. Once the new version is running, the copy is deleted. `ovp-hub update --check` only reports whether a newer version exists |
| Docker | Pull the new image and recreate the container. `ovp-hub update` only prints the latest version and the `docker pull` command to use |

The archive also contains the agent binaries for all architectures. The new hub offers them for upgrades from the panel.

## Upgrading agents

There are two ways:

- **From the panel.** An operator or administrator opens the device page and presses **Upgrade agent**. The button is available for agents that are online and were installed as a plain binary.
- **On the machine.** Run `ovp-agent update` (or `ovp-agent update --check`). This downloads from GitHub, or from your mirror, not from the hub, and does not restart the service by itself: restart it afterwards. On systemd and OpenRC, run it as the service user, which owns the binary: `sudo -u ovp-agent /opt/ovp-agent/ovp-agent update`. Run as root, or from an elevated prompt on Windows, it refuses to start from the installed binary unless you pass `--force`, see [Running the agent as root](/guide/install-script#root-and-force). On Windows, run `install.ps1` again instead.

For an upgrade from the panel, the agent downloads the new binary from your hub, runs it once to confirm it reports the expected version, keeps the old binary as a backup, and exits with code 10 so that the service manager starts the new version. The agent services installed by `ovp-agent install` are set up to restart on any exit.

The new binary then has 60 seconds to connect to the hub and be accepted. If it does not, the agent puts the old binary back and exits with code 11, and the service manager starts the old version again. Otherwise the backup is deleted.

An agent never downgrades, and never starts an upgrade while a previous one is still waiting for confirmation.

Agents that were installed with Docker do not replace themselves. They answer a pushed upgrade with "managed install", and you upgrade them by pulling the new image.

### Which versions the hub can push

By default the hub offers the newest agent it has: the agents that came with the hub itself, or, when update checks are on, the latest GitHub release. It never offers an agent older than the hub.

With update checks off, the hub has no way to fetch anything. It offers only the agent binaries that came with it, in the `agents` directory next to the hub binary, which are the same version as the hub. To push a newer agent, upgrade the hub first, or turn update checks on so that the hub can fetch the release.

## Using a download mirror

If GitHub downloads are slow or blocked on your network, set a mirror prefix:

| Component | Setting |
|---|---|
| Hub | `OVP_GITHUB_MIRROR`, `--github-mirror` or `update.github_mirror` in the configuration file |
| Agent (`ovp-agent update`) | `OVP_GITHUB_MIRROR` or `--github-mirror` (the configuration file is not read by this command) |
| Install script | `--github-mirror <prefix>` (the script does not verify the signature, see [Install with the script](/guide/install-script)) |

The prefix is put in front of the original download address: `<mirror>/<original address>`. Only downloads use the mirror; the version lookup still goes to `api.github.com`. For `ovp-hub update`, `ovp-agent update` and the hub's agent downloads, the signature and checksum checks are unchanged, so a mirror cannot substitute a modified file.

## Turning it off

| Component | Setting | Effect |
|---|---|---|
| Hub | `OVP_UPDATE_CHECK=false`, `--update-check=false` or `update.check: false` | The hub makes no requests to GitHub. The panel says that update checks are turned off, and `ovp-hub update` does nothing |
| Agent | `OVP_UPDATE_CHECK=false`, `--update-check=false` or `update_check: false` | The agent refuses upgrades pushed by the hub, and `ovp-agent update` (which reads the environment variable) does nothing |

The agent never contacts GitHub on its own; it only does when you run `ovp-agent update`.

See also [Hub configuration](/reference/hub-config) and [Agent configuration](/reference/agent-config).

## Release files

| File | Contents |
|---|---|
| `ovp-agent_<version>_<os>_<arch>.tar.gz` (`.zip` for Windows) | The agent |
| `ovp-hub_<version>_<os>_<arch>.tar.gz` (`.zip` for Windows) | The hub, with the agents for all architectures in `agents/` |
| `SHA256SUMS`, `SHA256SUMS.sig` | Checksums and their signature |
