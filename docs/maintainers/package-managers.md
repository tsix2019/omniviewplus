# Package managers: Homebrew, Scoop and WinGet

Every release generates package-manager manifests for the agent. Only
`ovp-agent` is packaged; the hub is distributed as a Docker image, a release
archive and the platform packages.

| Manager | Manifest GoReleaser writes | Where it is published | Automatic |
|---|---|---|---|
| Homebrew (cask) | `dist/homebrew/Casks/ovp-agent.rb` | `Casks/ovp-agent.rb` in `tsix2019/omniviewplus-packages` | Yes, by the `packages` job, once the token below exists |
| Scoop | `dist/scoop/ovp-agent.json` | `ovp-agent.json` at the root of `tsix2019/omniviewplus-packages` | Yes, by the `packages` job, once the token below exists |
| WinGet | `dist/winget/manifests/t/tsix2019/OmniViewPlusAgent/<version>/` (three files) | the same path in `microsoft/winget-pkgs` | No. A maintainer opens the pull request |

The Homebrew cask installs the command-line tool only (decision P3-k): a cask
belongs to the user who ran `brew`, and the agent never registers a binary that
another account can replace as a root service. To run the agent as a service on
macOS or Linux, use `install.sh`. Scoop and WinGet installs can be registered as
a Windows service with `ovp-agent install`; the agent then records the package
manager next to the service copy, so it never replaces itself.

## How a release publishes them (decision P3-l)

1. **GoReleaser only generates the manifests.** In `.goreleaser.yaml`,
   `homebrew_casks`, `scoops` and `winget` all have `skip_upload: true`, and
   none of them has a token. GoReleaser writes the files to `dist/` during the
   `Build, sign and upload` step and pushes nothing. The manifests are not
   release assets and are not listed in `SHA256SUMS` (GoReleaser uploads and
   checksums only archives, binaries, checksums and signatures), so the signed
   count `GORELEASER_SUMS` in `release.yml` does not change. They point at the
   agent archives of the release, with their SHA-256.
2. **The release job checks them and keeps them as workflow artifacts.** Step
   `Check the package manager manifests` runs
   `scripts/check-pkg-manifests.sh`: every download in the cask, the Scoop
   manifest and the WinGet installer manifest must be an agent archive of this
   tag, each expected archive exactly once, with its hash in the `SHA256SUMS`
   just verified. A failure keeps the release a draft. Then it uploads:
   - `package-manifests`: `dist/homebrew` and `dist/scoop`, which must hold
     exactly `homebrew/Casks/ovp-agent.rb` and `scoop/ovp-agent.json`. Their
     SHA-256 values become the release job's output `manifests`.
   - `winget-manifests`: `dist/winget`. The SHA-256 of each of its files is
     written to the job summary of the release job.

   The uploads replace an artifact of the same name, so that "Re-run failed
   jobs" on the release job works. That is safe because nothing trusts an
   artifact by its name: `package-manifests` must match the `manifests` output
   of the same attempt and the signed `SHA256SUMS` (below), and
   `winget-manifests` must match the hashes in the same attempt's summary (see
   "Submitting to WinGet").
3. **A separate `packages` job pushes the cask and the Scoop manifest** to
   `tsix2019/omniviewplus-packages`. It runs after the `publish` job, so the
   download URLs in the manifests already work and the release has passed every
   check. It skips pre-releases with the same rule as the publish step: a
   version with a `-` or `+` part (`v1.0.0-rc.1`) is never pushed. Only this
   job gets `OVP_PKG_REPO_TOKEN`, and only in its last step, which runs nothing
   but `git push`. The job and the step that hold the signing key never see it,
   and GoReleaser never sees it.

Before the push step, without the token, the `packages` job:

- checks that the `package-manifests` artifact holds exactly the two files, with
  the hashes of the release job's `manifests` output (artifacts can be written
  by any job of the run; job outputs cannot);
- checks that the release of the tag is published, not a draft and not a
  pre-release, and that the tag still points at the commit of the run;
- downloads `SHA256SUMS` and `SHA256SUMS.sig` from the published release,
  verifies the signature, and runs `scripts/check-pkg-manifests.sh` against
  them again. The archives are not byte-reproducible across runs (only the
  uncompressed agents are, D46): if the release job was re-run, GoReleaser
  replaced the archives on the draft, and only the manifests of that same
  attempt match them;
- clones `tsix2019/omniviewplus-packages` anonymously (it is public) and
  refuses links where the two files go;
- **never rolls back.** It reads the version in the cask and in the Scoop
  manifest already there and compares them with the tag as
  MAJOR.MINOR.PATCH numbers. If either is newer (a re-run of an older
  release's job, or a backport tag such as v0.4.9 after v0.5.0), nothing is
  pushed and the job prints a notice. If both are the same version, the
  release is already done and nothing is pushed. A version there that is not
  MAJOR.MINOR.PATCH fails the job; fix the repository by hand;
- copies the files to `Casks/ovp-agent.rb` and `ovp-agent.json`, and commits
  only these two paths, as `github-actions[bot]` with the message
  `ovp-agent <version>`.

The push step gives the token to git through a credential helper set in
`GIT_CONFIG_*` environment variables, scoped to `https://github.com`; the
helper answers only for `protocol=https` and `host=github.com`. The token is
never on a command line, in a URL, in `.git/config` or in the log. The step
also guards against an environment that an earlier step of the job changed: it
runs under `sh`, not bash (so `BASH_ENV` is never sourced), empties `BASH_ENV`,
`ENV` and the `LD_*` loader variables, sets `PATH=/usr/bin:/bin`, removes every
other variable before git runs, calls `/usr/bin/git` with
`GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1`,
`core.hooksPath=/dev/null` and only the https protocol allowed, refuses a
`.git/config` that holds anything `git clone` does not write (such as
`url.*.insteadOf` or `include.path`), and pushes to the explicit
`https://github.com/tsix2019/omniviewplus-packages.git`. What it cannot defend
against: code that ran earlier in the same job reading the step's environment
through `/proc`. The earlier steps run only first-party actions, `gh` and this
repository's code.

**Re-running the job is always safe.** If the branch of the side repository
moved between the clone and the push, the push is rejected without force;
re-run the `packages` job. The re-run clones again, checks the versions again
and never replaces a newer version.

The `packages` job changes exactly two files, `Casks/ovp-agent.rb` and
`ovp-agent.json`. The repository is shared with the unRAID templates (`unraid/`
and `ca_profile.xml`, phase-3 plan 3), which it leaves alone.

## Secrets

| Secret | Used by | What it is |
|---|---|---|
| `OVP_PKG_REPO_TOKEN` | the `packages` job of `release.yml` only, through the `release` environment | Fine-grained personal access token with **Contents: Read and write** on `tsix2019/omniviewplus-packages`, and nothing else |

Store it as a secret of the `release` environment, not as a repository secret.
The `packages` and `chart` jobs run in that environment, and its deployment
rule admits only `v*` tags. A repository secret could be read by any workflow
that a person with write access pushes to any branch; an environment secret
only by jobs that run for a release tag. The release signing key and the
OpenWrt feed keys live in the same environment, for the same reason
(decision P3-ab); docs/maintainers/release-secrets.md lists every secret.

The default `GITHUB_TOKEN` of a workflow cannot push to another repository,
which is why a separate token is needed. Never add it to `.goreleaser.yaml`, to
a GoReleaser template or to the environment of the GoReleaser step:
GoReleaser may log templates, and that step holds the release signing key.
`internal/installtype/goreleaser_test.go` fails if the config names the token,
reads the environment in a template, lets a publisher push, or gains another
publisher.

## One-time setup

1. Create one public repository, `tsix2019/omniviewplus-packages`, with a first
   commit (tick "Add a README file", so the default branch exists). It holds
   the Homebrew cask in `Casks/`, the Scoop manifest at the root and the unRAID
   templates. Its name does not start with `homebrew-`, so users tap it with
   the full URL:
   `brew tap tsix2019/omniviewplus https://github.com/tsix2019/omniviewplus-packages`.
2. Create the token: GitHub, Settings, Developer settings, Fine-grained tokens.
   Repository access: only `tsix2019/omniviewplus-packages`. Permissions:
   Contents: Read and write. Give it an expiry date and put the date in your
   calendar.
3. Create the `release` environment: repository Settings, Environments, New
   environment, name `release`. Under "Deployment branches and tags", choose
   "Selected branches and tags", and add a rule of type Tag with the pattern
   `v*`. Add no branch rule. (The first release would also create the
   environment by itself, but without this rule.) Leave required reviewers
   off: the release, OpenWrt and publish jobs run in this environment too,
   and with reviewers each of them, every OpenWrt build included, would wait
   for its own approval (docs/maintainers/release-secrets.md).
4. Store the token as the secret `OVP_PKG_REPO_TOKEN` of that environment (the
   command prompts for the value, so it does not end up in your shell
   history):

   ```sh
   gh secret set OVP_PKG_REPO_TOKEN --env release --repo tsix2019/omniviewplus
   ```

   If an older setup stored it as a repository secret, delete that one:
   `gh secret delete OVP_PKG_REPO_TOKEN --repo tsix2019/omniviewplus`.

5. After the next full release, check that `tsix2019/omniviewplus-packages`
   received the cask and manifest commits, and that these work on a clean
   machine:

   ```sh
   brew tap tsix2019/omniviewplus https://github.com/tsix2019/omniviewplus-packages
   brew install --cask tsix2019/omniviewplus/ovp-agent && ovp-agent version
   ```

   ```powershell
   scoop bucket add omniviewplus https://github.com/tsix2019/omniviewplus-packages
   scoop install omniviewplus/ovp-agent
   ovp-agent version
   ```

   Then run `ovp-agent update --check` on each. It must name the package
   manager's upgrade command (`brew upgrade --cask ovp-agent`,
   `scoop update ovp-agent`) and must not offer to replace the binary.

Without the secret a release still succeeds: the `packages` job prints a notice
and pushes nothing, and the manifests stay available in the
`package-manifests` artifact of the run (kept for 7 days). If the secret is set
but the repository does not exist, the job fails.

## Submitting to WinGet

For every release you want in WinGet:

1. Download the `winget-manifests` artifact from the `release` workflow run of
   that tag and unpack it. It contains
   `manifests/t/tsix2019/OmniViewPlusAgent/<version>/` with three files. The
   installer URLs and hashes in them were checked against the signed
   `SHA256SUMS` of that run, but any job of the run can replace an artifact,
   so check the files against the hashes in the summary of the run's `release`
   job (section "WinGet manifests"), which other jobs cannot change. Copy the
   three lines between the ```` ``` ```` fences into a file `winget.sha256`
   next to the unpacked directory, then, in Git Bash, WSL or Linux (on macOS,
   use `shasum -a 256 --check --strict` instead of `sha256sum --check --strict`):

   ```sh
   cd winget-manifests        # the unpacked artifact, which holds manifests/
   sha256sum --check --strict ../winget.sha256
   test "$(wc -l < ../winget.sha256)" -eq 3
   test "$(find . -type f | wc -l)" -eq 3 && echo "exactly the three files"
   ```

   Every line must say `OK`, and both counts must hold. Otherwise do not
   submit: download the artifact again or re-run the release job.
2. On a Windows machine, validate and test-install them:

   ```powershell
   winget validate --manifest .\manifests\t\tsix2019\OmniViewPlusAgent\<version>
   winget settings --enable LocalManifestFiles   # once, from an elevated prompt
   winget install --manifest .\manifests\t\tsix2019\OmniViewPlusAgent\<version>
   ovp-agent version
   ovp-agent update --check
   winget uninstall --id tsix2019.OmniViewPlusAgent
   ```

   `ovp-agent update --check` must print
   `winget upgrade --id tsix2019.OmniViewPlusAgent`. If it offers to replace
   the binary instead, the install directory does not match what
   `internal/installtype` expects: note the path that `where.exe ovp-agent` and
   the directory listing of `%LOCALAPPDATA%\Microsoft\WinGet\Packages` show,
   and fix `ManagerFromPath` and its test table before submitting.
3. Fork `microsoft/winget-pkgs`, copy the version directory to the same path in
   the fork, and open a pull request. The first one asks you to sign the
   Microsoft contributor license agreement. Their validation pipeline installs
   the package on a clean Windows image; fix what it reports.
4. Until the first pull request is merged, `winget install tsix2019.OmniViewPlusAgent`
   does not work for users, and the documentation says so. After it is merged,
   update the "Verification status" and "Known limitations" sections of
   `site/guide/install-packages.md` and `site/zh/guide/install-packages.md`.

The package identifier `tsix2019.OmniViewPlusAgent` is also compiled into the
agent (`wingetAgentID` in `internal/installtype/manager.go`), and the cask and
Scoop app are both named `ovp-agent`, the name in the upgrade commands the
agent prints. `internal/installtype/goreleaser_test.go` checks that they match.
Change both together or not at all.

## Checking the config locally

Use the GoReleaser version that `ci.yml` and `release.yml` pin (v2.20.6) and a
clean checkout. Change the pin in both workflows together, and run the snapshot
first: the cask hook and `scripts/check-pkg-manifests.sh` depend on what that
version writes.

```sh
goreleaser check
sh scripts/embed-web.sh
goreleaser release --snapshot --clean --skip=sign,docker,publish
ls dist/homebrew/Casks/ovp-agent.rb dist/scoop/ovp-agent.json
find dist/winget -name '*.yaml'
wc -l < dist/SHA256SUMS   # 30 (GORELEASER_SUMS in release.yml), as without the manifests
sh scripts/check-pkg-manifests.sh dist/SHA256SUMS "$(jq -r .tag dist/metadata.json)" \
  "$(jq -r .version dist/metadata.json)" dist/homebrew/Casks/ovp-agent.rb \
  dist/scoop/ovp-agent.json dist/winget
```

## macOS and code signing

The release binaries are not signed with an Apple developer certificate. The
cask removes the quarantine attribute after install so that macOS runs the
binary (the hook GoReleaser documents for unsigned casks). Apple may stop
honouring this in a future macOS release. The durable fix is to sign and
notarize the macOS binaries, which needs a paid Apple developer account; until
then, a report of "ovp-agent is damaged and cannot be opened" after
`brew install` means this hook stopped working.

## Rotating or revoking the token

Create a new token as in step 2, run the `gh secret set` command again, then
delete the old token on GitHub. If the token leaks, delete it first: it can
write to `tsix2019/omniviewplus-packages` and to nothing else. Then look
through that repository's commit history for commits that did not come from a
release.
