# Update checks

OmniViewPlus looks for new versions on GitHub Releases. This page explains what is sent, how downloads are verified, how to use a mirror and how to turn the feature off.

## How it works

- The hub asks `https://api.github.com/repos/tsix2019/omniviewplus/releases/latest` for the latest release. The first check runs 5 minutes after the hub starts, then once every 24 hours.
- The result is shown on the **About** page of the panel: current version, latest version and a link to the release notes. Administrators also see a small marker in the navigation when a newer version exists, and can press **Check now** (at most once a minute; repeated presses inside that time show the cached result).
- Pre-release versions are not offered.
- The phone app (from v0.6.0) checks for its own updates, see [Mobile app](/guide/mobile-app#updates).
- If GitHub cannot be reached, the check is recorded as failed and nothing else is affected.

## Privacy

The check is a single ordinary HTTPS request to GitHub. The only identifying header is `User-Agent: OmniViewPlus`. No device, user or installation information is sent, and nothing is sent to the project's author. The phone app's check is the same kind of request; the [privacy policy](/privacy) describes everything the app sends.

## Verified downloads

Every release contains `SHA256SUMS` and its Ed25519 signature `SHA256SUMS.sig`. From v0.4 on, `SHA256SUMS` lists the uncompressed agent binaries `ovp-agent_<version>_<os>_<arch>` (`.exe` on Windows) as well as the archives: these are the files the hub serves under `/dl/` and pushes to agents. The public key is compiled into `ovp-hub` and `ovp-agent`. A build that has no release key embedded refuses to install anything it downloads from GitHub.

Whenever the hub or an agent downloads from GitHub (`ovp-hub update`, `ovp-agent update`, and the hub fetching an agent binary from GitHub for a push upgrade), the signature of `SHA256SUMS` is verified with the built-in key and the file's SHA-256 checksum is compared with the list. A file that fails either check is rejected.

Upgrades pushed from the panel are verified by the agent itself, see [Signed pushed upgrades](#signed-push). `deploy/install-hub.sh` verifies the signature with OpenSSL, see [Hub without Docker](/guide/install-script#hub-signature). The agent install scripts `install.sh` and `install.ps1` check SHA-256 only.

The Android app (from v0.6.0) checks its own updates the same way: it verifies the signature of `SHA256SUMS` with the release key built into the app, the same key as the hub's, and compares the downloaded `OmniViewPlus_<version>_android.apk` with the list before it opens the system installer. A build without the release key offers no install. See [Mobile app](/guide/mobile-app#updates); this is not verified on a device yet.

::: warning The release key is still a placeholder
The real release signing key was added to the source on 2026-12-18. Source from before that carries an all-zero placeholder key that no signature matches, and a build with it is a development build: `ovp-hub update` and `ovp-agent update` refuse every download, a pushed upgrade is checked against the hub's SHA-256 only (and under systemd it is not installed at all), and `install-hub.sh` skips the signature check and refuses `--github-mirror`. The release workflow refuses to publish without the real key (`relsign check`), so the protections on this page apply to releases signed with that key.
:::

## Upgrading the hub

| Installation | How to upgrade |
|---|---|
| Binary | Run `ovp-hub update`, as the service user for a script install (`sudo -u ovp-hub /opt/ovp-hub/ovp-hub update`, with the full path because `sudo`'s `secure_path` may leave out `/usr/local/bin`; run as root it refuses the binary the service user may have replaced, unless given `--force`). It checks, downloads the archive for your system, verifies it and replaces the binary, keeping the previous one as a `.bak` file. It does not restart the hub: restart the service afterwards (`sudo systemctl restart ovp-hub` for the systemd service). Before the new version migrates the database at its first start, it copies the database to `ovp.db.pre-update-<version>` next to it, which needs free disk space for a copy the size of the database; without it the start fails and the old binary is put back. If the new version fails to start, it puts the old binary back, restores the database from that copy, and exits with code 11. Once the new version is running, the copy is deleted. `ovp-hub update --check` only reports whether a newer version exists |
| Docker | Pull the new image and recreate the container. `ovp-hub update` only prints the latest version and the `docker pull` command to use |
| Package (`OVP_INSTALL_TYPE=package`, set by a platform package) | Upgrade through the package. `ovp-hub update` only prints the latest version and says to use the package manager |

The archive also contains the agent binaries for all architectures. The new hub offers them for upgrades from the panel.

## Upgrading agents

There are two ways:

- **From the panel.** An operator or administrator opens the device page and presses **Upgrade agent**. The button is available for agents that are online and were installed as a plain binary.
- **On the machine.** Run `ovp-agent update` (or `ovp-agent update --check`). This downloads from GitHub, or from your mirror, not from the hub, and does not restart the service by itself: restart it afterwards. Who runs it depends on who owns the binary:
  - systemd, with the root-owned layout of v0.4 (see [The upgrade helper on systemd](/guide/install-script#upgrade-helper)): as root, `sudo /opt/ovp-agent/ovp-agent update`, then `sudo systemctl restart ovp-agent`.
  - OpenRC, and systemd installs made before v0.4 that have not been converted: as the service user, which owns the binary: `sudo -u ovp-agent /opt/ovp-agent/ovp-agent update`. Run as root it refuses the binary unless you pass `--force`, see [Running the agent as root](/guide/install-script#root-and-force).
  - Windows: run `install.ps1` again instead.
  - Installed with a package manager (Homebrew, Scoop, WinGet) or as a platform package: `ovp-agent update` only prints how to upgrade with the package manager, see below.

For an upgrade from the panel, the agent downloads the new binary from your hub, runs it once to confirm it reports the expected version, keeps the old binary as a backup, and exits with code 10 so that the service manager starts the new version. The agent services installed by `ovp-agent install` are set up to restart on any exit. Under systemd the root-owned upgrade helper does the replacing, see [The upgrade helper on systemd](/guide/install-script#upgrade-helper).

The new binary then has 60 seconds to connect to the hub and be accepted. If it does not, the agent puts the old binary back and exits with code 11, and the service manager starts the old version again. Otherwise the backup is deleted. From v0.5.0 on, a new binary that cannot start does not wait: for example, it refuses the configuration the old one ran with, such as a hub address with a user name or password, which v0.5.0 refuses. It puts the old binary back at once and exits with code 11 too. A `metrics_listen` port that is still in use is the exception: the agent exits with code 2 and the service manager tries again.

An upgrade counts as waiting for confirmation as long as the backup `ovp-agent.bak` (`ovp-agent.exe.bak` on Windows) lies next to the binary. A backup left over from an earlier upgrade, for example after a confirmation that failed, therefore means that the binary goes back to it whenever it cannot start, also when you run `ovp-agent run` by hand with a wrong `--config`. Running the install command again (`install.sh`, `install.ps1` or `ovp-agent install`) removes such a backup.

An agent never downgrades, and never starts an upgrade while a previous one is still waiting for confirmation.

Agents that were installed with Docker do not replace themselves. They answer a pushed upgrade with "managed install", and you upgrade them by pulling the new image. Agents installed as a platform package or with a package manager do not replace themselves either, and the panel offers no upgrade for them: upgrade them with the package manager. On Windows, run `ovp-agent install` again from an elevated prompt after `scoop update` or `winget upgrade`, so that the service runs the new version; see [Package managers](/guide/install-packages#upgrade).

### Signed pushed upgrades {#signed-push}

From v0.4 on, an agent built with the release key accepts a pushed upgrade only when the hub sends the release's `SHA256SUMS` and `SHA256SUMS.sig` along with it. The agent verifies the signature with its own built-in key, looks up its file name, `ovp-agent_<version>_<os>_<arch>`, in the list, and checks the download against the hash listed there. The file name carries the version, the agent installs only that exact version and never a lower one, so a compromised hub can at most make it install a newer release that was really published, never a binary of its own or an old one. Such agents tell the hub so with the capability `upgrade.signed`.

- An agent refuses a push without a list, with an invalid signature, with a list that does not name its file, or with a hub hash that differs from the list. The agent logs the reason and reports it to the hub, which logs it as `agent upgrade failed` with the agent's error, for example "the hub sent no signed checksum list; upgrade the hub, or put SHA256SUMS and SHA256SUMS.sig of this release on it; a development build of the hub never sends one".
- **Upgrade the hub first.** A hub older than v0.4 sends no list, so every agent of v0.4 or later refuses its pushes.
- A development build of the hub (placeholder key) never stores, fetches or sends a list, even if you put the files on it, and does not answer `409` either: a release agent refuses its pushes with the message above. Run a release build of the hub.
- A development build of the agent (placeholder key) does not declare `upgrade.signed`. It checks the download against the SHA-256 the hub announces, as before v0.4, and logs that once. Under systemd it installs no pushed upgrade at all, because the upgrade helper requires the release key.
- Agents older than v0.4 never ask for a list. The hub pushes to them with the SHA-256 only, as before.

### Where the hub gets the signed list {#signed-list}

The hub keeps the list of each agent version next to the agent files, in `<data_dir>/agents/<version>/SHA256SUMS` and `SHA256SUMS.sig`. It gets them in one of three ways:

1. When it downloads an agent from GitHub, it stores the verified list of that release with it.
2. When you push a version for which it has no list and update checks are on, it fetches the two files of release `v<version>`: the release is looked up on `api.github.com`, the files come through your mirror if one is set, and the signature is verified before they are stored. After a failed attempt it does not ask GitHub about that version again for 10 minutes.
3. Offline, you put the two files there yourself (below), or next to the bundled agents in the `agents` directory beside the hub binary, from where the hub imports them at its next start.

The bundled agents of a hub release come without a list: the release's `SHA256SUMS` also lists the hub archive itself, so it cannot be inside that archive. A hub with update checks off therefore needs the offline copy before it can push to agents with `upgrade.signed`. Development builds from before v0.4.0 do not list the uncompressed agents, so their lists are not accepted; signed pushes start with v0.4.

To add the list by hand, download `SHA256SUMS` and `SHA256SUMS.sig` of the release from the releases page, then put them into the version's directory, owned by the hub's user and readable (mode `0644`). For a script install (`/var/lib/ovp-hub`) of version 0.4.0:

```sh
sudo install -d -o ovp-hub -g ovp-hub -m 0755 /var/lib/ovp-hub/agents/0.4.0
sudo install -o ovp-hub -g ovp-hub -m 0644 SHA256SUMS SHA256SUMS.sig /var/lib/ovp-hub/agents/0.4.0/
```

In Docker the data directory is `/data` and the hub's user is `10001:10001`. The hub reads the files at each push, so no restart is needed. It verifies them every time and ignores files that do not verify; if it cannot read them it logs a warning naming the version, with the hint "owner ovp-hub, mode 0644" for a permission error.

### Errors of a push

| Answer | Meaning | What to do |
|---|---|---|
| `409` `signature_unavailable` | The agent declared `upgrade.signed`, and the hub has no usable list for the version | Turn update checks on, or put `SHA256SUMS` and `SHA256SUMS.sig` of that release into `<data_dir>/agents/<version>/` (above) |
| `502` `signature_mismatch` | The hub's stored list does not name the agent file with the hash of the file the hub holds: the agent file on the hub is not the one the release published, or the list belongs to another release. The hub log names both hashes | Check that the list is the one of that release. Otherwise stop the hub, delete `<data_dir>/agents/<version>/` and start the hub again, which imports the bundled agents again, or downloads the release from GitHub at the next push |

Releases are built reproducibly: the build date in the binaries is the date of the release commit, so building a release again produces byte-identical agents, and a hub never meets `signature_mismatch` because a release was rebuilt.

### Which versions the hub can push

By default the hub offers the newest agent it has: the agents that came with the hub itself, or, when update checks are on, the latest GitHub release. It never offers an agent older than the hub.

With update checks off, the hub has no way to fetch anything. It offers only the agent binaries that came with it, in the `agents` directory next to the hub binary, which are the same version as the hub. To push a newer agent, upgrade the hub first, or turn update checks on so that the hub can fetch the release. Agents with `upgrade.signed` also need the release's list, see above.

## Using a download mirror

If GitHub downloads are slow or blocked on your network, set a mirror prefix:

| Component | Setting |
|---|---|
| Hub | `OVP_GITHUB_MIRROR`, `--github-mirror` or `update.github_mirror` in the configuration file |
| Agent (`ovp-agent update`) | `OVP_GITHUB_MIRROR` or `--github-mirror` (the configuration file is not read by this command) |
| Agent install scripts | `--github-mirror <prefix>`, `-GithubMirror <prefix>` (these scripts check SHA-256 only, not the signature, see [Install with the script](/guide/install-script)) |
| `deploy/install-hub.sh` | `--github-mirror <prefix>`: the signature must verify, which needs the real release key in the script and OpenSSL 3.0 or newer, see [Hub without Docker](/guide/install-script#hub-signature) |

The prefix is put in front of the original download address: `<mirror>/<original address>`. Only downloads use the mirror. The hub, `ovp-hub update`, `ovp-agent update` and `install-hub.sh` look up the version at `api.github.com` directly, so a mirror cannot pass off an older release as the latest one; the agent install scripts take whatever the mirror serves as the latest release. For `ovp-hub update`, `ovp-agent update`, the hub's agent downloads, the signed lists the hub fetches for pushed upgrades and `install-hub.sh`, the signature and checksum checks are unchanged, so a mirror cannot substitute a modified file.

## Turning it off

| Component | Setting | Effect |
|---|---|---|
| Hub | `OVP_UPDATE_CHECK=false`, `--update-check=false` or `update.check: false` | The hub makes no requests to GitHub. The panel says that update checks are turned off, and `ovp-hub update` does nothing |
| Agent | `OVP_UPDATE_CHECK=false`, `--update-check=false` or `update_check: false` | The agent refuses upgrades pushed by the hub, and `ovp-agent update` (which reads the environment variable) does nothing |
| Phone app | **Check once a day when the app starts** on the About page | The app checks only when you press **Check for updates**. Builds of the `store` channel never check |

The agent never contacts GitHub on its own; it only does when you run `ovp-agent update`.

See also [Hub configuration](/reference/hub-config) and [Agent configuration](/reference/agent-config).

## Release files

| File | Contents |
|---|---|
| `ovp-agent_<version>_<os>_<arch>.tar.gz` (`.zip` for Windows) | The agent |
| (listed in `SHA256SUMS` only) `ovp-agent_<version>_<os>_<arch>`, `.exe` for Windows | The uncompressed agents, as the hub serves them under `/dl/`. They are not uploaded as separate files; their hashes let agents verify pushed upgrades |
| `ovp-hub_<version>_<os>_<arch>.tar.gz` (`.zip` for Windows) | The hub, with the agents for all architectures in `agents/` |
| `OmniViewPlus_<version>_android.apk` | The Android app (from v0.6.0). Only in releases made after the maintainer has set up the app signing key, see [Mobile app](/guide/mobile-app#android) |
| `OmniViewPlus_<version>_ios_unsigned.ipa` | The iPhone app, unsigned, for signing it yourself (from v0.6.0, under the same condition as the APK). Not verified |
| `SHA256SUMS`, `SHA256SUMS.sig` | Checksums and their signature |
