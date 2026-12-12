# Submitting OmniViewPlus to the iStore app store

iStore needs two pull requests, both made by hand by a maintainer. Nothing in
this repository opens or pushes them. Re-read the README of both repositories
first; if the process changed, follow the README and update this file.

- <https://github.com/linkease/openwrt-app-meta>: the app metadata (this directory).
- <https://github.com/linkease/istore-repo>: the prebuilt packages.

Do this for every release that should reach iStore users, after the
`release` and `openwrt` workflows have attached `openwrt-feed.tar.gz` to the
GitHub release. These facts come from the two READMEs as read on 2026-12-13
(see section 9 of `docs/research/2026-12-10-competitive-research.md`).

## 0. Checks before you start

- `sh packaging/istore/check.sh` prints `istore-check: PASS`.
- `logo.png` is generated from `site/public/logo.svg` by
  `sh packaging/istore/make-logo.sh` (Docker, pinned image). Rerun it only if the
  logo changes; the check enforces a PNG of at most 256x256 pixels and 50 KB.
- The OpenWrt documentation page and the release are public, because
  `META_TUTORIAL` and `META_WEBSITE` point at the site.

## 1. Metadata: linkease/openwrt-app-meta

1. Set `PKG_VERSION` in `app-meta-omniviewplus/Makefile` to the release version
   (for example `0.5.0`) and `PKG_RELEASE` to `1`. If only the metadata changes
   and the version stays, raise `PKG_RELEASE` instead. Both must be numbers.
   Do not commit the submitted version back unless you want it recorded here.
2. Run `sh packaging/istore/check.sh` again; it must print `istore-check: PASS`.
3. On GitHub, fork linkease/openwrt-app-meta (delete an old fork and fork again,
   as the README asks), sync `main`, and create a branch `add_app_omniviewplus`
   (or `update_app_omniviewplus`).
4. Copy `packaging/istore/app-meta-omniviewplus/` to
   `applications/app-meta-omniviewplus/` (`Makefile`, `config.sh`, `logo.png`),
   commit, push to your fork and open a pull request against `main`. In the
   description give the source repository <https://github.com/tsix2019/omniviewplus>
   and the documentation page
   <https://tsix2019.github.io/omniviewplus/zh/guide/install-openwrt.html>.
5. After the merge, delete the branch; do not reuse it.

The Makefile has no `META_TAGS`: the README does not define it. If a reviewer
asks for tags, follow what they say.

## 2. Packages: linkease/istore-repo

istore-repo only takes x86_64 and aarch64. The aarch64 ipk comes from the
`aarch64_cortex-a53` feed directory, the aarch64 apk from `aarch64_generic`.
Packages that already exist in the official OpenWrt feeds must not be submitted;
none of ours do.

1. Download `openwrt-feed.tar.gz` and `SHA256SUMS` from the GitHub release into
   a new, empty directory and check the archive before you unpack it:

   ```sh
   mkdir feed && cd feed
   gh release download v0.5.0 --repo tsix2019/omniviewplus --pattern openwrt-feed.tar.gz --pattern SHA256SUMS
   grep '  openwrt-feed.tar.gz$' SHA256SUMS | sha256sum -c -
   tar -tvzf openwrt-feed.tar.gz | grep -v '^[-d]'
   tar -xzf openwrt-feed.tar.gz --no-same-owner
   ```

   The `grep -v` line prints nothing when the archive has only regular files
   and directories; if it prints anything, stop and do not unpack.
2. The files you need are in `openwrt/<series>/<architecture>/`:
   - `openwrt/24.10/x86_64/`: the `.ipk` files
   - `openwrt/24.10/aarch64_cortex-a53/`: the `.ipk` files
   - `openwrt/25.12/x86_64/`: the `.apk` files
   - `openwrt/25.12/aarch64_generic/`: the `.apk` files

   In each directory take the three packages `omniviewplus-agent`,
   `luci-app-omniviewplus` and `luci-i18n-omniviewplus-zh-cn`. Do not take the
   index files (`Packages*`, `packages.adb`) or signatures. Keep the file names
   the SDK gave them; every name contains the version, as istore-repo requires.
3. Fork linkease/istore-repo, create a branch from `main`, and add:
   - `bin/packages/x86_64/`: the x86_64 agent ipk and both `luci-*` ipk files
   - `bin/packages/aarch64_cortex-a53/`: the aarch64_cortex-a53 agent ipk and both `luci-*` ipk files
   - `bin/apks/x86_64/`: the x86_64 agent apk and both `luci-*` apk files
   - `bin/apks/aarch64_generic/`: the aarch64_generic agent apk and both `luci-*` apk files

   Before adding the `luci-*` files to every architecture directory, look at how
   other LuCI apps in istore-repo are stored (`ls bin/packages/x86_64 | grep '^luci-app'`);
   if architecture-independent packages live in a separate directory, use that
   instead. File names must not repeat. Do not delete files of older versions;
   follow what the README says about cleanup.
4. Open the pull request against the `pending` branch (not `main`, which is
   protected) and give the source repository
   <https://github.com/tsix2019/omniviewplus> in the description.

## 3. After both are merged

Install OmniViewPlus from iStore on an iStoreOS device (24.10 for ipk, 25.12 for
apk), fill in the hub address and token under Services, OmniViewPlus, and check
that the device appears in the panel. Only then record the result in the
"Verification status" section of `site/guide/install-openwrt.md` and
`site/zh/guide/install-openwrt.md`, and in their iStore sections. Until a real
device has done this, the pages stay "Not verified".
