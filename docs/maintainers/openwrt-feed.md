# OpenWrt package feed: keys and secrets

The OpenWrt packages (`omniviewplus-agent`, `luci-app-omniviewplus` and the
optional `omniviewplus-agent-clients`) are served
from a signed package feed under <https://tsix2019.github.io/omniviewplus/openwrt/>.
`.github/workflows/release.yml` builds and signs it for every `vX.Y.Z` release
whose install.sh pins the feed keys (see "One-time setup"; pre-releases get
no OpenWrt packages), while the release is still a draft:
the feed is tested in OpenWrt rootfs containers, and `openwrt-feed.tar.gz` and
the single packages are added to the draft and to the signed `SHA256SUMS`
before the release is published. The site serves the feed of the release
with the highest version that has one, so a backport release never replaces
a newer feed. `.github/workflows/openwrt.yml` builds and tests the x86_64
packages for pull requests, with throwaway keys and no secrets.

Both private keys are secrets of the GitHub Environment `release`, which
admits only `v*` tags (decision P3-ab). docs/maintainers/release-secrets.md
lists every secret of the project and how to set up the environment.

| Feed | Package manager | Signature | Private key (secret) | Public key |
|---|---|---|---|---|
| `openwrt/24.10/<arch>/` | opkg (`.ipk`) | usign (Ed25519) over `Packages` | `OVP_OPENWRT_USIGN_KEY` | `packaging/openwrt/keys/omniviewplus-usign.pub` |
| `openwrt/25.12/<arch>/` | apk (`.apk`) | EC P-256, inside `packages.adb` | `OVP_OPENWRT_APK_KEY` | `packaging/openwrt/keys/omniviewplus-apk.pem` |

The feed root serves both public keys. `hub/installer/install.sh` pins them by
the SHA-256 of the key files: `FEED_USIGN_SHA256` and `FEED_APK_SHA256`. A
router that is offered any other key refuses the feed. The usign fingerprint
(the 16 hex digits `usign -F` prints) is not a pin: usign fills it with random
bytes, and anyone can copy it into a key of their own. It only names the key
file in `/etc/opkg/keys/`.

While a pin is all zeros (the placeholder), install.sh does not use the feed:
OpenWrt routers get the plain binary, and `--feed-url` stops with an error.
The hub serves the install.sh it was built with, so routers start using the
feed with the first release after the pins are set.

## Scripts

All five live in `packaging/openwrt/scripts/`.

| Script | What it does |
|---|---|
| `gen-keys.sh OUTDIR` | Makes both key pairs: `key-build` and `omniviewplus-usign.pub` (usign), `private-key.pem` and `omniviewplus-apk.pem` (EC P-256). |
| `pins.sh print` | Prints the two install.sh lines to replace and the values to put in their place, computed from the files in `packaging/openwrt/keys/`, and what `sha256sum` prints for the installed keys on a router. |
| `pins.sh check` | Fails unless install.sh pins exactly the key files in `packaging/openwrt/keys/`. `test.sh` runs it once those files exist. |
| `check-keys.sh` | Fails unless the secrets, given as the environment variables `OVP_OPENWRT_USIGN_KEY` and `OVP_OPENWRT_APK_KEY`, belong to the committed public keys, and runs `pins.sh check`. |
| `sdk-build.sh SERIES ARCH SRC DL OUT` | Builds the three packages (`omniviewplus-agent`, `luci-app-omniviewplus`, `omniviewplus-agent-clients`) for one line of `targets.txt` in the pinned OpenWrt SDK image, without any key, then signs the index in a separate container with the key of the series, given as `KEY_BUILD` (24.10) or `PRIVATE_KEY` (25.12). The agent archives come from `DL` and must match the hashes in the agent Makefile. Used by the workflows. |
| `verify-feed.sh FEED KEYS [COUNT]` | Verifies every index of an assembled feed against the public keys in `KEYS` (usign for 24.10, apk for 25.12, pinned SDK images, no network) and that each `Packages.gz` is its signed `Packages`. Used by the workflows before publishing. |

`gen-keys.sh` and `check-keys.sh` need a local Docker daemon and openssl.
Under Git Bash on Windows, run `gen-keys.sh` with `MSYS2_ARG_CONV_EXCL="/tmp;/bin/sh"`, or Git Bash rewrites the container paths it passes to `docker run`.
usign comes from the OpenWrt SDK image pinned by tag and digest in both
scripts, `ghcr.io/openwrt/sdk:x86_64-24.10.8@sha256:…` (the program the SDK
signs the feed with); the EC key is made with the openssl commands the
OpenWrt build system uses for its own apk key. `OVP_SDK_IMAGE` overrides the
image. To move to a newer SDK image, change the default in both scripts
(`test.sh` checks that they agree). `sdk-build.sh` takes its images from
`sdk_image` in `omniviewplus-agent/test/images.sh` instead: the same images
from Docker Hub (`openwrt/sdk:<arch>-v<release>`), every line of
`targets.txt` pinned by digest. It refuses an image without a digest, and
`test.sh` checks that every line of `targets.txt` has one. For a new SDK
release or architecture, add its digest there
(`docker buildx imagetools inspect openwrt/sdk:<arch>-v<release>`).

How the scripts keep the private keys private:

- `gen-keys.sh` writes the private keys only to OUTDIR, as new files of mode
  0600 (whatever the umask); it never overwrites a file and never prints a
  key. It refuses an OUTDIR inside this repository or inside any other git
  work tree, also through a symlink, and an existing OUTDIR that is not yours
  or that group or others can write to. If it fails, it removes the files it
  created. usign writes its secret key to standard output; the script holds it
  in shell variables while it checks it and then writes it to
  `OUTDIR/key-build`. usign runs in a container without network, with a
  read-only root file system and no container log.
- `check-keys.sh` writes neither key to disk, and does not pass the two
  environment variables on to the programs it runs. It pipes the apk key into
  openssl, and the usign key into usign in the same kind of container, where
  usign signs a test message that it then verifies with the committed public
  key.
- The usign secret key passes through the Docker daemon. Both scripts refuse
  a daemon that is not a local socket (a remote `DOCKER_HOST` or docker
  context). For the real keys, use the Docker daemon of the machine you are
  sitting at: `unset DOCKER_HOST` and `docker context use default`.
- Both scripts turn off shell tracing (`set +x`), so `sh -x` does not print
  the keys. `test.sh` checks the 0600 modes, the refusals, and that no key
  bytes appear in any output, with a stub in place of docker.
- `.gitignore` lists `key-build`, `private-key.pem` and `*.sec`.
  `.gitattributes` marks `packaging/openwrt/keys/*` as binary (`-text`), so
  git never rewrites the bytes the pins are computed from.

## One-time setup (maintainer only)

The pins in the install.sh of a release tag decide whether that release has
OpenWrt packages (decision P3-v). `release.yml` checks them first:

- Both pins all zeros (the placeholder): the release has no OpenWrt packages.
  The run shows the warning "OpenWrt packages skipped: the feed key pins in
  install.sh are placeholders", `SHA256SUMS` keeps GoReleaser's 30 lines, and
  the release is published as usual. Routers that install from its hub get
  the plain binary anyway.
- Both pins set: the OpenWrt packages are required. A missing or wrong
  secret, public keys that do not match the pins, or a failed build or
  rootfs test keeps the release an unpublished draft. A missing secret never
  makes the release skip the packages.
- Only one pin set: the release fails at once.

Pre-releases and versions with build metadata (`v1.0.0-rc.1`, `v1.0.0+x`)
never have OpenWrt packages; they are published as pre-releases.

So do all of the steps below, including the secrets, before you tag a
release with the new pins.

Do this once, on a trusted Linux or macOS machine with a local Docker daemon
and openssl, from a clean checkout of the repository. Keep the key directory
outside the repository; `gen-keys.sh` refuses anything else.

1. Make the keys and copy the two public keys into the repository:

   ```bash
   unset DOCKER_HOST
   docker context use default
   sh packaging/openwrt/scripts/gen-keys.sh ~/ovp-feed-keys
   cp ~/ovp-feed-keys/omniviewplus-usign.pub ~/ovp-feed-keys/omniviewplus-apk.pem packaging/openwrt/keys/
   ```

2. Pin them:

   ```bash
   sh packaging/openwrt/scripts/pins.sh print
   ```

   In `hub/installer/install.sh`, replace the two lines it shows under
   "Replace these lines" with the two lines under "with:".

3. Check that the keys, the public files and the pins belong together, before
   anything is uploaded, and run the tests:

   ```bash
   OVP_OPENWRT_USIGN_KEY="$(cat ~/ovp-feed-keys/key-build)" \
   OVP_OPENWRT_APK_KEY="$(cat ~/ovp-feed-keys/private-key.pem)" \
     sh packaging/openwrt/scripts/check-keys.sh
   sh packaging/openwrt/scripts/test.sh
   go test ./hub/installer/ -run OpenWrt -count=1
   ```

   Expected: `check-keys.sh: OK`; `test.sh` prints
   `pins.sh: install.sh pins the keys in packaging/openwrt/keys` and
   `ok   pins.sh`; `go test` prints `ok`.

4. Store the private keys as secrets of the `release` environment (Settings,
   Environments, `release`, Environment secrets), never as repository
   secrets: a repository secret can be read by a workflow pushed to any
   branch, an environment secret only by the release jobs of a `v*` tag. If
   the environment does not exist yet, create it first as described in
   docs/maintainers/release-secrets.md. With the GitHub CLI, name the
   repository, so that a checkout whose default remote is a fork does not
   send the keys there:

   ```bash
   gh secret set OVP_OPENWRT_USIGN_KEY --env release --repo tsix2019/omniviewplus < ~/ovp-feed-keys/key-build
   gh secret set OVP_OPENWRT_APK_KEY --env release --repo tsix2019/omniviewplus < ~/ovp-feed-keys/private-key.pem
   gh secret list --env release --repo tsix2019/omniviewplus
   ```

   `gh secret list` must show both names. GitHub never shows a secret again,
   so the backup in step 6 is the only copy you can read. If an older setup
   stored them as repository secrets, delete those
   (`gh secret delete OVP_OPENWRT_USIGN_KEY --repo tsix2019/omniviewplus`, the
   same for `OVP_OPENWRT_APK_KEY`).

5. Commit only the public parts:

   ```bash
   git status --short
   git add packaging/openwrt/keys/omniviewplus-usign.pub packaging/openwrt/keys/omniviewplus-apk.pem hub/installer/install.sh
   git commit -m "build(openwrt): add the feed signing public keys and pin them"
   ```

   `git status --short` must list only the two public keys and install.sh.

6. Copy `~/ovp-feed-keys/key-build` and `~/ovp-feed-keys/private-key.pem` to an
   offline backup (for example an encrypted USB stick), then delete
   `~/ovp-feed-keys`.

The hub serves the install.sh it was built with, so routers start using the
feed with the first hub release after this commit.

## The optional package `omniviewplus-agent-clients`

Per-client traffic (site page `guide/router-clients.md`) ships as a third
package, `packaging/openwrt/omniviewplus-agent-clients/`. It holds no
program: only `/etc/uci-defaults/90-omniviewplus-clients`, which adds
`omniviewplus.main.clients='0'` when the option is missing and never turns
the feature on. `DEPENDS:=+omniviewplus-agent +nlbwmon`, `PKGARCH:=all`.

- nlbwmon comes from OpenWrt's own `packages` feed, not from ours. The SDKs
  have no `packages` feed and warn that the dependency does not exist; the
  dependency still lands in the package metadata, and nlbwmon is not built.
- Being architecture independent, it is one single file per series, named
  like the LuCI packages: `openwrt-<series>_omniviewplus-agent-clients…`
  (`assemble-feed.sh` and `scripts/check-openwrt-assets.sh` share the rule).
  A release with OpenWrt packages therefore has `builds + 3*series + 1`
  OpenWrt assets (the `+ 1` is `openwrt-feed.tar.gz`); `openwrt.yml` and
  `release.yml` check that count.
- `set-versions.sh`, `sdk-build.sh` (Makefile check, feed copy, `feeds
  install`, compile, output check), the `cp -R` and version steps of both
  workflows, `rootfs-test.sh` and `tests/clients.sh` all name the package.
  A new OpenWrt package must be added to the same places.
- The prerm deletes the switch on removal, but exits early on an opkg upgrade
  (`PKG_UPGRADE=1`: opkg runs the old package's prerm when upgrading, apk
  does not), so an upgrade keeps a switched-on `clients=1`.
- `install.sh --uninstall` removes it before `omniviewplus-agent`, which
  opkg and apk otherwise refuse to remove while it depends on the agent.
- The iStore meta package (`META_DEPENDS`) does not pull it in on purpose:
  the feature is opt-in and must not bring nlbwmon along.
- The upgrade path from a real published feed has not been tried (the
  rootfs tests use a feed with one version); see
  docs/verification/p5-clients.md.

## Rules for the workflow (binding)

These rules hold for `.github/workflows/release.yml`,
`.github/workflows/openwrt.yml` and any other workflow that touches the feed
keys. Anyone who edits those workflows must keep them.

- Top-level `permissions: {}`; each job grants itself only what it needs.
- The keys are secrets of the `release` environment. Every job that
  references one declares `environment: release` (in `release.yml`:
  `openwrt-prepare` and `openwrt-build`).
- Every third-party action is pinned by its full commit SHA, with the version
  in a comment; `scripts/check-action-pins.sh` (run by `ci.yml`) fails
  otherwise. GitHub's own `actions/*` are pinned by tag.
- The secrets `OVP_OPENWRT_USIGN_KEY` and `OVP_OPENWRT_APK_KEY` appear only in
  the step-level `env:` of exactly two kinds of step:
  - the step that runs `check-keys.sh`;
  - the SDK build step, which runs `scripts/sdk-build.sh`, and only the key
    of its own series: `KEY_BUILD` (the usign key) for 24.10, `PRIVATE_KEY`
    (the EC key) for 25.12, the other one empty.

  They never appear in workflow-level or job-level `env:`. They are never
  written to `$GITHUB_ENV`, `$GITHUB_OUTPUT`, step outputs, files in the
  workspace, caches or artifacts.
- Check mode (pull requests and other runs without the release secrets) never
  references `secrets.*`, not even in a step that an `if:` skips. Use
  separate steps for the two modes. In check mode, each build job makes its own
  throwaway keys with `gen-keys.sh` in `$RUNNER_TEMP`, and only the public keys
  are uploaded as artifacts. Throwaway private keys are never uploaded. The
  end-to-end test trusts the throwaway keys through the install.sh test hooks
  `OVP_TEST_FEED_USIGN_SHA256` and `OVP_TEST_FEED_APK_SHA256`.
- Jobs that hold a key use these settings:
  - `actions/checkout` with `persist-credentials: false`;
  - `actions/setup-go` (and any other setup action) with `cache: false`;
  - they restore no caches and run no npm code;
  - no third-party code runs in the same process tree or container as a key.
    The SDK build step does build third-party feed code, but only in the
    build container, which never gets a key (see `sdk-build.sh` below).

  This follows the hardening of `release.yml`.
- No job trusts an artifact by its name: artifacts are writable by every job
  of the run, job outputs are not. `openwrt-prepare` publishes the
  `scripts/tree-digest.sh` digests of `openwrt-feed-src`, `openwrt-feed-dl`
  and `openwrt-feed-keys` as job outputs, and the jobs that download them
  compare before use. The `openwrt-feed` job publishes `<sha256>  <name>` of
  `openwrt-feed.tar.gz` and of every single package as its output; the
  rootfs tests check the archive against it, and the `publish` job signs
  exactly these lines into `SHA256SUMS`, after checking that the artifact
  holds exactly these files with these hashes
  (`scripts/release-publish.sh`).
- While a secret is in scope, nothing may print or trace it:
  - no `set -x`;
  - no `echo`, `printf` or `cat` of a key;
  - no `env` or `printenv` dumps;
  - no debug steps.

  GitHub's masking of multi-line secrets has not been verified for these keys,
  so masking must not be relied on.
- Release builds run `check-keys.sh` before anything is built. A secret that
  does not match the committed public keys, or pins in install.sh that do not
  match those keys, stop the build.
- `sdk-build.sh` uses two containers of the same digest-pinned SDK image.
  The build container gets no key at all: it updates the feeds, builds the
  packages with their dependencies and host tools, and writes the package
  index unsigned. Then a separate signing container gets only the key of the
  series (`KEY_BUILD` for 24.10, `PRIVATE_KEY` for 25.12) over its standard
  input, never as an argument or in its environment. It has no network
  (`--network none`), no capabilities and no log. Its root file system is
  read-only, and so is `/builder`, which the image declares a volume: it is
  mounted as a read-only anonymous volume filled from the image
  (`--mount type=volume,dst=/builder,readonly`). Its only bind mount is a
  directory holding a copy of the index file alone (`Packages` or
  `packages.adb`, at most 1 MiB). It runs only the image's own signing tool:
  `usign -S`, which reads the key from standard input, for 24.10, or
  `apk adbsign` for 25.12, with the key in a tmpfs (memory, noexec) file that
  is removed afterwards. No build code ever runs next to a key, and the key
  is never written to a file on disk: it is only in pipes and tmpfs, whose
  memory a runner with swap may still page out. One piece of trust remains
  while the key is present: for 25.12, apk-tools' ADB parser reads the
  `packages.adb` that the build container wrote (usign only hashes
  `Packages`). The host refuses symlinks and anything but regular files from
  both containers and copies with `cp -P`. The packages themselves are not signed,
  only the index (checked in the 24.10.8 and 25.12.6 SDKs; 24.10.8's apk
  branch would sign packages, but 24.10 builds ipk). Only
  `bin/packages/<arch>/omniviewplus/` is copied out, and the script fails if
  that holds a key file, a PEM private key or any line of the key (searched
  with the key on a pipe, never as an argument). `test.sh` checks this with
  a docker stub.
- Before anything is published, `verify-feed.sh` checks every index of the
  assembled feed (all builds of `targets.txt`) against the committed public
  keys: `usign -V` for each 24.10 `Packages` and `Packages.sig`, `apk verify`
  for each 25.12 `packages.adb`, both from the pinned SDK images in
  containers without network, and that each `Packages.gz` decompresses to
  its signed `Packages`. Then `scripts/check-openwrt-assets.sh` checks that
  the single packages, which the release key signs into `SHA256SUMS`, are
  the packages those indexes list: one file per package name and nothing
  else, each byte for byte a file of the feed, with the SHA-256 that the
  24.10 `Packages` lists, or (25.12) with the hashes and sizes `apk mkndx`
  computes for it in the pinned SDK image, compared with `packages.adb`. Any
  failure stops the release.
- The workflows do not use `openwrt/gh-action-sdk`: it downloads the agent
  archive from the release URL, which does not work while the release is a
  draft, and it restores a GitHub Actions cache (its image build) in the job
  that holds the key. `sdk-build.sh` follows its build steps.

## Checking a router by hand

On a router, `sha256sum` of the installed key must equal the pin in the
install.sh your hub serves (`pins.sh print` shows both values):

- opkg (24.10): the key file is named after its fingerprint, which install.sh
  writes on the `# omniviewplus key` line of `/etc/opkg/customfeeds.conf`:
  `sha256sum /etc/opkg/keys/$(sed -n 's/^# omniviewplus key //p' /etc/opkg/customfeeds.conf)`;
  compare with `FEED_USIGN_SHA256`.
- apk (25.12): `sha256sum /etc/apk/keys/omniviewplus.pem`; compare with
  `FEED_APK_SHA256`.

## Rotating the keys

1. Make a new pair as in the one-time setup, replace the files in
   `packaging/openwrt/keys/`, update the pins in install.sh and both secrets
   of the `release` environment, and release.
2. Routers that installed from the feed still trust only the old key, and a
   hub that has not been upgraded still serves install.sh with the old pins,
   which stops at the re-signed feed with "does not match the key pinned in
   install.sh". Tell users in the release notes to upgrade the hub first and
   then run the install command from the panel again (it replaces the key and
   the feed line), or to follow the manual steps on the OpenWrt documentation
   page.

## If a private key leaks

opkg checks every feed's `Packages.sig` against every key in
`/etc/opkg/keys/`, and apk trusts every key in `/etc/apk/keys/` for every
repository. A router that trusts the OmniViewPlus key therefore accepts an
index signed with it for **any** feed it uses, including the official OpenWrt
feeds and their mirrors, not only ours. Anyone with the leaked key and a
network position between a router and any of its feeds, or control of a
mirror, can make the router install packages of their choice. Treat a leak as
urgent.

Maintainer steps:

1. Rotate at once. Generate new keys, replace the public keys and the pins,
   replace both secrets of the `release` environment, and delete any other
   copy of the leaked secret. Then make a hub release with the new pins and
   rebuild and republish the feed with the new key.
2. Find out how the key leaked, for example through workflow logs, a fork, a
   backup or a workstation, and close that path. If a workflow leaked it,
   review the rules above before the next release.
3. Publish a GitHub security advisory and put it in the release notes. It must
   state:
   - which key leaked;
   - its old SHA-256 values (`FEED_USIGN_SHA256` and `FEED_APK_SHA256` of the
     old install.sh);
   - the new values;
   - that every feed on an affected router is exposed, not only ours;
   - the user steps below.

User steps (for the advisory). Set `OLD` to the old SHA-256 from the advisory
that fits the router: the old `FEED_USIGN_SHA256` on an opkg router
(OpenWrt 24.10), the old `FEED_APK_SHA256` on an apk router (OpenWrt 25.12).
For example `OLD=0123…` with the full 64 hex digits.

1. At once, remove the old key from the router. Until it is gone, run
   `opkg update` or `apk update` only over a trusted network.
   - opkg (24.10): the key is `/etc/opkg/keys/` followed by its 16-hex-digit
     fingerprint. Find it by its SHA-256. This also finds keys that were added
     by hand with `opkg-key add`:

     ```sh
     if [ ${#OLD} -ne 64 ]; then echo "set OLD to the old FEED_USIGN_SHA256 first"; else
       found=0
       for f in /etc/opkg/keys/*; do
         [ "$(sha256sum "$f" | cut -d ' ' -f 1)" = "$OLD" ] && { echo "$f"; found=1; }
       done
       [ "$found" = 1 ] || echo "no key with this SHA-256: check OLD; the key may already be gone"
     fi
     ```

     Delete each file it prints (`rm -f`), and remove the line with the same
     path from `/etc/sysupgrade.conf`.
   - apk (25.12): the key is `/etc/apk/keys/omniviewplus.pem`. Check that
     `sha256sum /etc/apk/keys/omniviewplus.pem` prints `OLD`, then
     `rm -f /etc/apk/keys/omniviewplus.pem`. Also remove the lines
     `/etc/apk/keys/omniviewplus.pem` and
     `/etc/apk/repositories.d/omniviewplus.list` from `/etc/sysupgrade.conf`.
2. Upgrade the hub to the release named in the advisory. Only that hub serves
   an install.sh with the new pins. Fetch it from the hub's address exactly as
   the panel's install command uses it, with its scheme and port (for example
   `http://192.168.1.10:4399`):

   ```sh
   uclient-fetch -qO- "your hub URL/install.sh" | grep -E '^FEED_(USIGN|APK)_SHA256='
   ```

   Replace `your hub URL` with that address. The command must print the new
   values from the advisory.
3. Run the install command from the panel again. It installs the new key and
   the feed line.
4. Verify:
   - `sha256sum /etc/opkg/keys/* /etc/apk/keys/* 2>/dev/null | grep "$OLD"`
     prints nothing;
   - the installed key's SHA-256 equals the new pin (see "Checking a router by
     hand");
   - `opkg update` or `apk update` succeeds.
