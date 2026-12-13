# NAS packages

`.github/workflows/nas.yml` builds the NAS packages (phase 3 plan 3).

- **Check mode.** Pull requests and pushes to `main` that touch the NAS files
  under `packaging/` run it. It tests and lints every NAS file and builds all
  packages from the commit with version `0.0.0`. On pull requests only, it
  also renders the TrueNAS catalog apps with the catalog's `ci.py`. The packages are kept as the workflow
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
- **Prerequisite: release immutability stays off.** GitHub's immutable
  releases (repository Settings, General, Releases) forbid adding assets to a
  published release, so with it on the `upload` job fails and no NAS file or
  app store is attached. Leave it off as long as the NAS files are attached
  after publication (the first-run checklist, docs/verification/p3-first-run.md,
  checks this before the first release).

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
- **Artifacts are writable by every job of the run.** Any action, and any
  code that reaches the runner's `ACTIONS_RUNTIME_TOKEN`, can replace an
  artifact of the run. So the `packages` job passes the SHA-256 of every
  package as a job output (`manifest`), and the `casaos` job does the same
  for the store (`sha256`). Other jobs cannot change job outputs.
- The `upload` job downloads each artifact into its own directory. It
  attaches the packages only if the `packages` job succeeded, and only the
  manifest's names and hashes. The manifest may name only this version's spk,
  qpkg and fpk files.
- It attaches the store only if the `store-check` job succeeded. The store
  must be `casaos-store.tar.gz` alone, and the `casaos` job's hash must be
  exactly one SHA-256. So neither job can add files to the other's set.
- Artifacts are uploaded with `overwrite: false`. The `casaos` job, which
  runs a third-party action, starts only after `packages` has finished.
  The TrueNAS job, which runs third-party Python code, does the same.
- In check mode, that TrueNAS job can still rewrite the pull request's
  `nas-packages` test artifact. Treat that artifact as untrusted, for
  example when testing on a NAS.
- The store may still be attached when `packages` failed. It does not depend
  on the packages, and it is bound to its own hash and checked on its own, so
  a QDK or fnpack outage does not hold it back.
- The TrueNAS catalog's Python packages are installed only from
  `packaging/truenas/ci-requirements.txt`, with `--require-hashes` and
  wheels only. That job runs on pull requests only, never on `main`. It runs
  on `ubuntu-24.04`, the Python (3.12) the lock is resolved for.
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

If the fnpack download fails (the fnOS server is down), only the fnOS packages
are skipped, with a warning. Run the workflow again from the tag later.

## TrueNAS render dependencies (maintainer TODO)

`packaging/truenas/ci-requirements.txt` does not exist yet. Until it does,
the `truenas` job skips the render with a warning. To create it, and again
whenever `TRUENAS_APPS_REF` changes:

1. Check out `https://github.com/truenas/apps` at `TRUENAS_APPS_REF`.
2. Run `sh packaging/truenas/lock-ci-requirements.sh <checkout>`. This
   needs Docker and network. It resolves the catalog project with its
   `test` extra and its build backend in the Ubuntu 24.04 image of
   `BUILD_IMAGE`, using pip-tools 7.4.1. It writes every package with its
   SHA-256.
3. Review the diff and commit the file.

If a package has no wheel, the install fails (`--only-binary :all:`). Decide
then whether to allow that package's sdist.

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

Never move a release tag. A run from a moved tag cannot detect the move: it
builds the new commit's scripts around the original signed binaries. If a
tag was moved, do not package that release again.

## The CasaOS / ZimaOS store on the site

The `casaos` job copies only the store files of `packaging/casaos` (`Apps/`,
`store-config.json`, `supported-languages.json`; not `storecheck/`, the
README or `set-version.sh`), pins both apps to the release
(`packaging/casaos/set-version.sh`), builds the store and packs it as `casaos-store.tar.gz`, with every path below
`casaos/`. After the upload, the `site` job starts `site.yml` on `main`.
`site.yml` takes the archive of the full release with the highest version
that has one, checks
that it holds only regular files and directories below `casaos/`, and serves
it under `/casaos/`. Users add
`https://tsix2019.github.io/omniviewplus/casaos/store.json`.

Unlike the OpenWrt feed, the store has no integrity anchor. It is not in
the signed `SHA256SUMS`, and a third-party action builds it. So the
`store-check` job checks it before the `upload` job may attach it. That job
runs only this repository's code. It checks the archive against the `casaos`
job's hash, then runs `packaging/casaos/storecheck`. storecheck compares the
store with `packaging/casaos` of the release's commit after `set-version.sh`
(its app files only: storecheck trusts nothing else in that directory),
so the store must do exactly what the pinned source does:

- Only regular files and directories with clean names below `casaos/` are
  allowed.
- Every `.yml`/`.yaml` file must sit at the path of a source app file and
  equal that file, compared as parsed YAML. The only differences allowed are
  the release version, and the removal of the service-level `x-casaos`
  blocks (the v2 build strips them; Compose ignores them). Changing those
  blocks is refused. So a store with a remote `build:`, `privileged: true`,
  another `entrypoint`, an extra mount, an extra service, or one app's file
  at the other app's path is refused.
- In the generated `.json` files:
  - a mapping with a `services` key, in any spelling, must equal a source
    Compose document in full, including the app-level `x-casaos` (hostname,
    scheme, index, port_map and every `*-cmd` field);
  - an `x-casaos` block must equal one of the source's;
  - keys that change what a container does (`build`, `privileged`,
    `entrypoint`, `command`, `volumes`, `devices`, ...) are refused anywhere
    else, in any spelling;
  - `hostname`, `scheme`, `index`, `port_map` and `*-cmd` keys elsewhere
    must carry the source's value.
- In every file:
  - no two keys of a mapping may differ only by case;
  - only the YAML core tags are allowed, so `!reset`, `!override` and other
    tags that Compose acts on are refused;
  - every `image` key (in any quoting style, and through escapes, aliases and
    merge keys; other spellings refused) must be
    `ghcr.io/tsix2019/omniviewplus-{hub,agent}:<version>`.
- Every URL must appear verbatim in the source, or start with
  `STORE_BASE_URL/` and stay below it after percent-decoding, with no dot
  segments. Protocol-relative (`//host`), `javascript:` and `data:` URLs are
  refused.
- Pictures must be PNG files (checked by their magic bytes) at the path of a
  source PNG, and byte-identical to it. SVG and every other file type are
  refused.

`site.yml` runs the same check again before it serves a store, the store of
the release with the highest version that has one (so a backport release
never replaces a newer store). It builds storecheck from the deployed
commit, before any npm code runs, and compares the store with
`packaging/casaos` of the release's tag. That guards against a bad release
asset; it is no boundary against the site's own npm dependencies, which run
in the same job and control every page it deploys anyway. A store attached
outside `nas.yml` is therefore not served unchecked. If a store fails a
check, the site deploys without `/casaos/` and the run shows a warning. The
step removes `/casaos/` from the build first, so a rejected store is never
served, not even from an earlier build.

If the real builder output trips one of these rules (another file type, a
re-encoded icon, a reshaped Compose file, a different file layout), the store is not attached. The
packages are still attached. Look at the output, then decide whether to
relax the rule.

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
- the TrueNAS lock file (`lock-ci-requirements.sh`), the wheels-only
  hashed install, and the `ci.py` render;
- whether the store's image check accepts the builder's real output;
- the store builder action's inputs and output;
- whether the GitHub API calls behave as written;
- `relsign verify`, which can pass only after the real release key replaced
  the placeholder.
