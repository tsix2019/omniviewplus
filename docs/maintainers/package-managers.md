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
2. **The release job keeps them as workflow artifacts** (`dist/homebrew`,
   `dist/scoop`, `dist/winget`; the WinGet one is named `winget-manifests`).
3. **A separate `packages` job pushes the cask and the Scoop manifest** to
   `tsix2019/omniviewplus-packages`. It runs after the `publish` job, so the
   download URLs in the manifests already work and the release has passed every
   check. It skips pre-releases with the same rule as the publish step: a
   version with a `-` or `+` part (`v1.0.0-rc.1`) is never pushed. Only this
   job gets `OVP_PKG_REPO_TOKEN`; the job and the step that hold the signing key
   never see it, and GoReleaser never sees it. The token is passed to git
   without being echoed.

The `packages` job changes exactly two files, `Casks/ovp-agent.rb` and
`ovp-agent.json`. The repository is shared with the unRAID templates (`unraid/`
and `ca_profile.xml`, phase-3 plan 3), which it must leave alone.

Before it pushes, the job should check every `sha256` in the two manifests
against the signed `SHA256SUMS` of the published release. The archives are not
byte-reproducible across runs (only the uncompressed agents are, D46): if the
release job is re-run, GoReleaser replaces the archives on the draft, and only
the manifests of that same attempt match them.

## Secrets

| Secret | Used by | What it is |
|---|---|---|
| `OVP_PKG_REPO_TOKEN` | the `packages` job of `release.yml` only | Fine-grained personal access token with **Contents: Read and write** on `tsix2019/omniviewplus-packages`, and nothing else |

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
3. Store it as the repository secret `OVP_PKG_REPO_TOKEN` of
   `tsix2019/omniviewplus` (the command prompts for the value, so it does not
   end up in your shell history):

   ```sh
   gh secret set OVP_PKG_REPO_TOKEN --repo tsix2019/omniviewplus
   ```

4. After the next full release, check that `tsix2019/omniviewplus-packages`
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

Without the secret a release still succeeds: the `packages` job pushes nothing,
and the manifests stay available as workflow artifacts.

## Submitting to WinGet

For every release you want in WinGet:

1. Download the `winget-manifests` artifact from the `release` workflow run of
   that tag and unpack it. It contains
   `manifests/t/tsix2019/OmniViewPlusAgent/<version>/` with three files.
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

Use a pinned GoReleaser (the one the release uses is "~> v2"; this was last
checked with v2.20.6) and a clean checkout:

```sh
goreleaser check
sh scripts/embed-web.sh
goreleaser release --snapshot --clean --skip=sign,docker,publish
ls dist/homebrew/Casks/ovp-agent.rb dist/scoop/ovp-agent.json
find dist/winget -name '*.yaml'
wc -l < dist/SHA256SUMS   # 28, as without the manifests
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
