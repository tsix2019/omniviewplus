#!/bin/sh
# Builds omniviewplus-agent, luci-app-omniviewplus (with its zh-cn
# translation) and the optional omniviewplus-agent-clients for one OpenWrt
# package architecture in the official OpenWrt SDK image and signs the
# package index. Used by the build jobs of
# .github/workflows/release.yml (release keys) and openwrt.yml (throwaway
# keys).
#
# Usage: sdk-build.sh SERIES ARCH SRC DL OUT
#   SERIES  24.10 (ipk, index signed with usign) or 25.12 (apk, packages.adb
#           signed with EC P-256)
#   ARCH    OpenWrt package architecture; SERIES and ARCH must be a line of
#           packaging/openwrt/targets.txt, which gives the SDK release. The
#           image comes from omniviewplus-agent/test/images.sh.
#   SRC     directory holding omniviewplus-agent/, luci-app-omniviewplus/ and
#           omniviewplus-agent-clients/, whose versions and hashes are
#           already set (update-hashes.sh or scripts/openwrthash, and
#           set-luci-version.sh for the other two)
#   DL      directory holding the release archives
#           ovp-agent_<version>_linux_<arch>.tar.gz. The SDK finds them in its
#           download directory, so it never downloads them; this is how a
#           release that is still a draft gets built. The SDK does not check
#           a file it finds there, so this script does: each archive must have
#           the version and the hash (OVP_HASH_<arch>) of the agent Makefile.
#   OUT     output directory, must not exist yet; receives the contents of the
#           SDK's bin/packages/ARCH/omniviewplus/ (packages, signed index)
# Environment:
#   KEY_BUILD    usign secret key; needed for SERIES 24.10
#   PRIVATE_KEY  EC P-256 private key (PEM); needed for SERIES 25.12
#
# Two containers of the same pinned image, so that no build code ever runs
# next to a key:
#   1. The build container gets no key at all. It updates the feeds, builds
#      both packages with their dependencies and host tools (network access,
#      code of the feeds and of SRC), and writes the package index unsigned
#      (CONFIG_SIGNED_PACKAGES empty). The packages themselves are never
#      signed: checked in the 24.10.8 and 25.12.6 SDKs (24.10.8's apk branch
#      would sign them, but 24.10 builds ipk).
#   2. The signing container runs only the signing tool of the image
#      (/builder/staging_dir/host/bin/usign for 24.10, .../apk adbsign for
#      25.12). It has no network, no capabilities and no log. Its root file
#      system is read-only, and so is /builder (the image declares it a
#      volume: it is mounted as a read-only anonymous volume, filled from the
#      image). Its only bind mount is a directory holding nothing but a copy
#      of the index file (Packages, or packages.adb), so nothing the build
#      wrote can run there. Only the key SERIES needs goes in, over its
#      standard input: never in an argument or in the container's
#      environment. usign reads it from standard input; for apk it is written
#      to a tmpfs (memory, mode 0600, noexec) and removed after signing. The
#      key is never written to a file on disk; it is only in pipes and tmpfs,
#      whose memory may still be swapped out on a runner with swap. The other
#      key is never passed on.
#      Remaining trust while the key is present: apk-tools' ADB parser reads
#      the build-made packages.adb (limited to 1 MiB here) in the same
#      container as the key; usign only hashes Packages.
#
# Needs a local Docker daemon and network access (SDK feeds and the sources
# of LuCI's host tools).
# shellcheck shell=dash
set -eu
# Tracing would print the keys.
set +x

here=$(cd "$(dirname "$0")/.." && pwd)

fail() {
  echo "sdk-build.sh: $*" >&2
  exit 1
}
# Under Git Bash, Docker Desktop needs E:/... paths.
hostpath() {
  if command -v cygpath >/dev/null 2>&1; then cygpath -m "$1"; else printf '%s\n' "$1"; fi
}

# Keep the keys in unexported variables: no child process inherits them.
key_build=${KEY_BUILD:-}
private_key=${PRIVATE_KEY:-}
unset KEY_BUILD PRIVATE_KEY

[ $# -eq 5 ] || fail "usage: sdk-build.sh SERIES ARCH SRC DL OUT"
series=$1
arch=$2
src=$3
dl=$4
out=$5
case "$series" in
  24.10)
    format=ipk
    unsigned=Packages
    index=Packages.sig
    key=$key_build
    [ -n "$key" ] || fail "KEY_BUILD (the usign secret key) is empty"
    ;;
  25.12)
    format=apk
    unsigned=packages.adb
    index=packages.adb
    key=$private_key
    [ -n "$key" ] || fail "PRIVATE_KEY (the EC private key) is empty"
    ;;
  *) fail "SERIES must be 24.10 or 25.12" ;;
esac
case "$arch" in
  '' | *[!a-z0-9_-]*) fail "ARCH must be an OpenWrt package architecture such as mipsel_24kc" ;;
esac
sdk=$(awk -v s="$series" -v a="$arch" '$1 == s && $3 == a && NF == 3 { print $2 }' "$here/targets.txt")
[ -n "$sdk" ] || fail "$series $arch is not a line of packaging/openwrt/targets.txt"
case "$sdk" in
  *[!0-9.]* | '') fail "bad SDK release $sdk in targets.txt" ;;
esac
for p in omniviewplus-agent luci-app-omniviewplus omniviewplus-agent-clients; do
  [ -f "$src/$p/Makefile" ] || fail "$src has no $p/Makefile"
done
ls "$dl"/ovp-agent_*_linux_*.tar.gz >/dev/null 2>&1 || fail "$dl has no ovp-agent_*_linux_*.tar.gz archives"
mk="$src/omniviewplus-agent/Makefile"
version=$(sed -n 's/^PKG_VERSION:=//p' "$mk")
case "$version" in
  *[!0-9.]* | '') fail "$mk has no plain PKG_VERSION" ;;
esac
for f in "$dl"/ovp-agent_*_linux_*.tar.gz; do
  name=${f##*/}
  a=${name##*_linux_}
  a=${a%.tar.gz}
  [ "$name" = "ovp-agent_${version}_linux_$a.tar.gz" ] || fail "$name is not an archive of version $version"
  case "$a" in
    '' | *[!a-z0-9]*) fail "$name: bad architecture" ;;
  esac
  want=$(sed -n "s/^OVP_HASH_$a:=//p" "$mk")
  [ -n "$want" ] || fail "$mk has no OVP_HASH_$a for $name"
  have=$(sha256sum "$f" | cut -d ' ' -f 1)
  [ "$have" = "$want" ] || fail "$name does not match OVP_HASH_$a in $mk"
done
if [ -e "$out" ] || [ -L "$out" ]; then fail "$out already exists"; fi
command -v docker >/dev/null 2>&1 || fail "docker is not installed"
endpoint=$(docker context inspect --format '{{.Endpoints.docker.Host}}' 2>/dev/null) ||
  fail "cannot tell which Docker daemon docker uses"
case "$endpoint" in
  unix://* | npipe://*) ;;
  *) fail "docker uses the daemon at $endpoint; the signing key passes through the daemon, so use a local one" ;;
esac
# shellcheck source=../omniviewplus-agent/test/images.sh disable=SC1091
. "$here/omniviewplus-agent/test/images.sh"
image=$(sdk_image "$sdk" "$arch" 2>/dev/null)
# The image gets the signing key: only an image pinned by digest.
case "$image" in
  *@sha256:*) ;;
  *) fail "the SDK image for $series $arch is not pinned by digest in omniviewplus-agent/test/images.sh: $image" ;;
esac
digest=${image##*@sha256:}
case "$digest" in
  *[!0-9a-f]*) fail "bad digest in $image" ;;
esac
[ "${#digest}" -eq 64 ] || fail "bad digest in $image"

work=$(mktemp -d)
cleanup() {
  # The SDK writes as its own user; the container opened up what it wrote.
  rm -rf "$work" 2>/dev/null || true
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
mkdir "$work/feed" "$work/dl" "$work/bin"
# Only the package files go into the feed; their tests stay behind.
for p in omniviewplus-agent luci-app-omniviewplus omniviewplus-agent-clients; do
  cp -R "$src/$p" "$work/feed/$p"
  rm -rf "$work/feed/$p/test" "$work/feed/$p/tests"
done
cp "$dl"/ovp-agent_*_linux_*.tar.gz "$work/dl/"
# The SDK images build as an unprivileged user.
chmod -R a+rX "$work/feed"
chmod -R a+rwX "$work/dl" "$work/bin"

unset key_build private_key

echo "sdk-build.sh: $series $arch in $image (build, no key)"
# The feeds come from GitHub's mirrors of git.openwrt.org, as in
# openwrt/gh-action-sdk.
# shellcheck disable=SC2016 # expanded by the container's shell
if ! MSYS_NO_PATHCONV=1 docker run --rm --log-driver none \
  -v "$(hostpath "$work/feed"):/feed:ro" \
  -v "$(hostpath "$work/dl"):/builder/dl" \
  -v "$(hostpath "$work/bin"):/builder/bin" \
  "$image" sh -c '
    set -eu
    trap "chmod -R a+rwX /builder/bin /builder/dl 2>/dev/null || true" EXIT
    [ -d ./scripts ] || ./setup.sh
    sed -e "s,https://git.openwrt.org/feed/,https://github.com/openwrt/," \
      -e "s,https://git.openwrt.org/openwrt/,https://github.com/openwrt/," \
      -e "s,https://git.openwrt.org/project/,https://github.com/openwrt/," \
      feeds.conf.default >feeds.conf
    echo "src-link omniviewplus /feed" >>feeds.conf
    ./scripts/feeds update base luci omniviewplus
    ./scripts/feeds install -p omniviewplus omniviewplus-agent luci-app-omniviewplus omniviewplus-agent-clients
    make defconfig
    make package/omniviewplus-agent/compile package/luci-app-omniviewplus/compile \
      package/omniviewplus-agent-clients/compile V=s
    make package/index V=s CONFIG_SIGNED_PACKAGES=
  ' </dev/null; then
  fail "the SDK build failed ($series $arch)"
fi

d="$work/bin/packages/$arch/omniviewplus"
# Nothing the containers wrote may lead the host elsewhere: no symlinks on the
# way to the output, and only regular files in it.
for p in "$work/bin/packages" "$work/bin/packages/$arch" "$d"; do
  if [ -L "$p" ] || [ ! -d "$p" ]; then fail "the SDK wrote no directory $p"; fi
done
for f in "$d"/* "$d"/.[!.]*; do
  [ -e "$f" ] || [ -L "$f" ] || continue
  if [ -L "$f" ] || [ ! -f "$f" ]; then fail "the SDK output ${f##*/} is not a regular file"; fi
done
for p in omniviewplus-agent luci-app-omniviewplus luci-i18n-omniviewplus-zh-cn omniviewplus-agent-clients; do
  ls "$d/$p"[-_]*."$format" >/dev/null 2>&1 || fail "the SDK built no $p .$format"
done
[ -s "$d/$unsigned" ] || fail "the SDK wrote no index $unsigned"
if [ ! -f "$d/$unsigned" ] || [ -L "$d/$unsigned" ]; then fail "$unsigned is not a regular file"; fi
rm -f "$d/Packages.sig"
if [ "$(wc -c <"$d/$unsigned" | tr -d ' ')" -gt 1048576 ]; then fail "$unsigned is implausibly large"; fi

# The signing container sees only a copy of the index file.
mkdir "$work/sign"
cp -P "$d/$unsigned" "$work/sign/$unsigned"
chmod a+rwx "$work/sign"
chmod a+rw "$work/sign/$unsigned"
if [ "$series" = 24.10 ]; then
  sign='cd /sign && exec /builder/staging_dir/host/bin/usign -S -m Packages -s - -x Packages.sig'
else
  sign='set -eu
    umask 077
    cat >/tmp/key
    exec </dev/null
    cd /sign
    /builder/staging_dir/host/bin/apk adbsign --allow-untrusted --reset-signatures --sign-key /tmp/key packages.adb
    rm -f /tmp/key'
fi
echo "sdk-build.sh: $series $arch: signing $unsigned in a separate container"
if ! printf '%s\n' "$key" | MSYS_NO_PATHCONV=1 docker run --rm -i --network none --read-only \
  --mount type=volume,dst=/builder,readonly \
  --tmpfs /tmp:rw,nosuid,nodev,noexec,size=1m --log-driver none --cap-drop ALL \
  --security-opt no-new-privileges \
  -v "$(hostpath "$work/sign"):/sign" \
  --entrypoint /bin/sh "$image" -c "$sign"; then
  fail "signing failed ($series $arch)"
fi
if [ -n "$(find "$work/sign" -type l | head -n 1)" ]; then fail "the signing container wrote a symlink"; fi
if [ ! -f "$work/sign/$index" ] || [ -L "$work/sign/$index" ] || [ ! -s "$work/sign/$index" ]; then
  fail "the signing container wrote no signed index $index"
fi
cp -P "$work/sign/$index" "$d/$index"

# Defence in depth: nothing that looks like a key leaves: no key file names,
# no PEM private key, and no line of the key itself (only uncompressed files
# can be searched; the key lines reach grep on a pipe, never as arguments).
if [ -n "$(find "$d" \( -name key-build -o -name 'private-key*' -o -name '*.sec' \) | head -n 1)" ] ||
  grep -r -q -E 'PRIVATE KEY|secret key' "$d"; then
  fail "the SDK output holds something that looks like a private key"
fi
if printf '%s\n' "$key" | grep -v -e '^untrusted comment:' -e '^-----' | awk 'length >= 16' |
  grep -r -q -F -f - "$d"; then
  fail "the SDK output holds the signing key"
fi
unset key
mkdir "$out"
cp -P "$d"/* "$out/"
echo "sdk-build.sh: $series $arch: $(find "$out" -type f | wc -l | tr -d ' ') files in $out"
ls -l "$out"
