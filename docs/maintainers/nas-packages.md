# NAS packages

`.github/workflows/nas.yml` builds the NAS packages (phase 3 plan 3).

- **Check mode.** Pull requests and pushes to `main` that touch the NAS files
  under `packaging/` run it. It tests and lints every NAS file, renders the
  TrueNAS catalog apps with the catalog's `ci.py`, and builds all packages
  from the commit with version `0.0.0`. The packages are kept as the workflow
  artifact `nas-packages` for 7 days. Check mode uses no secrets and a
  read-only token.
- **Release mode.** `release.yml` calls it (job `nas`) after the `publish`
  job has published a full release. Pre-releases and versions with build
  metadata get no NAS packages, because the package formats need plain
  `x.y.z` versions.

shellcheck for every NAS script runs in `ci.yml` (job `scripts`). The Go tests
of `packaging/nas` and `packaging/icons` run in `ci.yml` on Linux, Windows and
macOS; the tests that run the build scripts skip outside Linux.

| File attached to the release | Built by |
|---|---|
| `omniviewplus-agent_<version>_synology_{x86_64,aarch64,armv7}.spk` | `packaging/synology/spk/build.sh` |
| `omniviewplus-agent_<version>_qnap_{x86_64,arm_64}.qpkg` | `packaging/qnap/build.sh` (QDK 2.5.4 in Docker) |
| `omniviewplus-{hub,agent}_<version>_fnos_unsigned.fpk` | `packaging/fnos/build.sh` (fnpack 1.3.4); skipped while `fnpack.sha256` is the placeholder, see below |
| `casaos-store.tar.gz` | `IceWhaleTech/build-appstore-action`, served by the site under `/casaos/` |

## What the release files are, and what they are not

- The spk and qpkg files contain the agent binaries of the release itself.
  They are taken from the release's `ovp-agent_<version>_linux_*.tar.gz`
  archives, and only after `SHA256SUMS.sig` (checked with the public key
  embedded in `relsign`) and each archive's line in `SHA256SUMS` were
  verified. The fpk files and the app store contain no binaries; they pull
  the release's container images.
- They are **unsigned convenience files** (decision P3-h). They are attached
  after the release is published, so they are **not** listed in the signed
  `SHA256SUMS`, and users cannot verify them with `SHA256SUMS.sig`. Say so
  wherever they are offered for download. The workflow never uploads,
  changes or deletes `SHA256SUMS` or its signature, so the line count that
  `release.yml` checks (`GORELEASER_SUMS`) does not change.
- A failure in `nas.yml` never holds back a release: the release is
  already published when it runs.

## How the workflow is locked down

These rules match `release.yml` and the "Rules for the workflow" in
[openwrt-feed.md](openwrt-feed.md). Keep them when you edit `nas.yml`.

- Top-level `permissions: {}`. The jobs that build, test or run vendor tools
  have `contents: read` and no secrets. Only the `upload` job has
  `contents: write`: it checks out nothing and runs only `gh`. Only the
  `site` job has `actions: write`, which it needs to start `site.yml`.
- `release.yml` passes no secrets to `nas.yml`, and never uses
  `secrets: inherit`. Only `GITHUB_TOKEN` is used. If a secret is ever
  needed, name it explicitly in `release.yml` and in `on.workflow_call.secrets`,
  and use it only in the step `env:` of a job that runs no vendor tool.
- qbuild (QDK) and fnpack run in containers without network
  (`--network none`). fnpack also runs without capabilities, with a
  read-only root file system, as the runner's user, and with the fnOS sources
  mounted read-only. Building the QDK image needs network: the pinned Ubuntu
  image, apt, and the QDK `.deb`, which is checked against its SHA-256.
- Every checkout uses `persist-credentials: false`. No job restores a cache
  (`setup-go` with `cache: false`). No step uses `set -x`.
- The `upload` job attaches files only to the release of the run's own tag,
  and only when:
  - the run's ref is that tag;
  - the release is published and is not a pre-release;
  - the tag still points at the commit the run built from;
  - the files are exactly the expected names and none is empty.

  It replaces files that already exist (`--clobber`) only when the run is a
  re-run for the same tag: a re-run attempt, or a manual run from the tag.
  Otherwise existing files make it fail.

## fnpack checksum (maintainer TODO)

`packaging/fnos/fnpack.sha256` is the all-zero placeholder. While it is,
`nas.yml` downloads nothing and skips the fnOS packages with a warning, and
releases have no `.fpk` files. `packaging/fnos/build.sh` refuses the
placeholder as well. Any other value that is not 64 hex digits fails the job,
and so does a download that does not match the value.

To enable the fnOS packages:

1. Download fnpack `FNPACK_VERSION` (see `nas.yml`) from
   `https://static2.fnnas.com/fnpack/fnpack-<version>-linux-amd64`, from a
   network you trust. Compare it with any checksum fnOS publishes; none was
   known when this was written.
2. Write its SHA-256 (64 lowercase hex digits, one line) to
   `packaging/fnos/fnpack.sha256` and commit it.
3. The next pull request that touches `packaging/` builds both fpk files in
   check mode. Check the `nas-packages` artifact before a release.

## Signing fnOS packages (not implemented)

The fnOS packages are built with `fnpack build --nosign` and named
`*_unsigned.fpk` (decision P3-i). fnOS treats them as local debug packages:
users install them by hand, and they cannot be submitted to the fnOS app
center. `nas.yml` holds no developer key, so it cannot sign them.

`packaging/fnos/build.sh` already signs when `FNOS_DEVELOPER_KEY` and
`FNOS_DEVELOPER_CRT` name the key and certificate files. To sign in CI, a
maintainer would:

1. Activate a developer account in the fnOS developer center.
2. Create the key and request, following
   <https://developer.fnnas.com/docs/quick-started/app-signing/>, on your own
   machine. Upload the request and download the certificate. Keep
   `developer.key` out of the repository, logs and chat.
3. Store the key and the certificate as the repository secrets
   `OVP_FNOS_DEVELOPER_KEY` and `OVP_FNOS_DEVELOPER_CRT` (PEM text).
4. Add a separate signing job to `nas.yml`. Declare the two secrets in
   `on.workflow_call.secrets` and pass them by name from `release.yml`. In the
   job, put the key only in a tmpfs file, and run fnpack (checked against
   `fnpack.sha256`) in a container without network. Then update the file
   names in `nas.yml`, the download pages of the site and this file.

## Packaging a release again

Actions, workflow "nas", Run workflow. Under "Use workflow from" choose the
release's **tag** (not a branch), and enter the same tag. A run from any other
ref fails, so the packages are always built by that tag's scripts. The run
replaces the attached NAS files (`--clobber`), rebuilds the app store and
redeploys the site.

To re-run a failed `nas` job of a release, use "Re-run failed jobs" on the
release run. That counts as a re-run, so existing files are replaced.

## The CasaOS / ZimaOS store on the site

The `casaos` job pins both apps to the release (`packaging/casaos/set-version.sh`),
builds the store and packs it as `casaos-store.tar.gz`, with every path below
`casaos/`. After the upload, the `site` job starts `site.yml` on `main`.
`site.yml` takes the archive of the newest full release that has one, checks
that it holds only regular files and directories below `casaos/`, and serves
it under `/casaos/`. Users add
`https://tsix2019.github.io/omniviewplus/casaos/store.json`.

A release with OpenWrt packages starts `site.yml` twice, once from
`release.yml` and once from `nas.yml`; the second deploy carries both.

## Updating the pinned tools

- QDK: version and the two `.deb` SHA-256 values in
  `packaging/qnap/Dockerfile.qdk`
  (`gh api repos/qnap-dev/QDK/releases/tags/vX.Y.Z --jq '.assets[] | "\(.name) \(.digest)"'`).
- fnpack: `FNPACK_VERSION` in `nas.yml` and `packaging/fnos/fnpack.sha256`,
  in the same commit.
- The Ubuntu image that fnpack runs in: `BUILD_IMAGE` in `nas.yml`. Keep the
  same digest as `packaging/qnap/Dockerfile.qdk`.
- TrueNAS catalog: `TRUENAS_APPS_REF` in `nas.yml`, and `lib_version` in both
  `app.yaml` files when the catalog moves to a new library.
- CasaOS store builder: the commit of `IceWhaleTech/build-appstore-action` in
  `nas.yml`.

## Not verified until the first real run

`nas.yml` has only been checked with `actionlint`. Its scripts were tested in
containers with stand-ins for `gh` and fnpack. Not one job has run on GitHub
yet. The first check-mode run and the first release run are the first real
test of:

- the QDK image build and qbuild;
- the fnpack download URL, its flags, and whether it works without network;
- the TrueNAS `ci.py` render (its Python packages and images);
- the store builder action's inputs and output;
- whether the GitHub API calls behave as written;
- `relsign verify`, which can pass only after the real release key replaced
  the placeholder.
