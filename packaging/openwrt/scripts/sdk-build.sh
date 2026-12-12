#!/bin/sh
# Builds omniviewplus-agent and luci-app-omniviewplus (with its zh-cn
# translation) for one OpenWrt package architecture in the official OpenWrt
# SDK image and signs the package index. Used by the build jobs of
# .github/workflows/release.yml (release keys) and openwrt.yml (throwaway
# keys).
#
# Usage: sdk-build.sh SERIES ARCH SRC DL OUT
#   SERIES  24.10 (ipk, index signed with usign) or 25.12 (apk, packages.adb
#           signed with EC P-256)
#   ARCH    OpenWrt package architecture; SERIES and ARCH must be a line of
#           packaging/openwrt/targets.txt, which gives the SDK release. The
#           image comes from omniviewplus-agent/test/images.sh.
#   SRC     directory holding omniviewplus-agent/ and luci-app-omniviewplus/,
#           whose versions and hashes are already set (update-hashes.sh or
#           scripts/openwrthash, and set-luci-version.sh)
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
#   Only the key SERIES needs is handed to the container, by name through
#   docker's environment (never in an argument). The container writes it to
#   the SDK directory inside its own file system and is removed afterwards
#   (--rm); nothing outside it gets the key: not DL, not OUT and no log
#   (--log-driver none). The other key is never passed on.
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

# Keep the keys in unexported variables: only docker run gets the one needed.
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
    index=Packages.sig
    [ -n "$key_build" ] || fail "KEY_BUILD (the usign secret key) is empty"
    ;;
  25.12)
    format=apk
    index=packages.adb
    [ -n "$private_key" ] || fail "PRIVATE_KEY (the EC private key) is empty"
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
for p in omniviewplus-agent luci-app-omniviewplus; do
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
image=$(sdk_image "$sdk" "$arch")

work=$(mktemp -d)
cleanup() {
  # The SDK writes as its own user; the container opened up what it wrote.
  rm -rf "$work" 2>/dev/null || true
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
mkdir "$work/feed" "$work/dl" "$work/bin"
# Only the package files go into the feed; their tests stay behind.
for p in omniviewplus-agent luci-app-omniviewplus; do
  cp -R "$src/$p" "$work/feed/$p"
  rm -rf "$work/feed/$p/test" "$work/feed/$p/tests"
done
cp "$dl"/ovp-agent_*_linux_*.tar.gz "$work/dl/"
# The SDK images build as an unprivileged user.
chmod -R a+rX "$work/feed"
chmod -R a+rwX "$work/dl" "$work/bin"

if [ "$series" = 24.10 ]; then
  KEY_BUILD=$key_build
  export KEY_BUILD
  keyvar=KEY_BUILD
else
  PRIVATE_KEY=$private_key
  export PRIVATE_KEY
  keyvar=PRIVATE_KEY
fi
unset key_build private_key

echo "sdk-build.sh: $series $arch in $image"
# The feeds come from GitHub's mirrors of git.openwrt.org, as in
# openwrt/gh-action-sdk. The key is written with umask 077 and leaves the
# shell's environment before anything else runs.
# shellcheck disable=SC2016 # expanded by the container's shell
MSYS_NO_PATHCONV=1 docker run --rm --log-driver none -e "$keyvar" \
  -v "$(hostpath "$work/feed"):/feed:ro" \
  -v "$(hostpath "$work/dl"):/builder/dl" \
  -v "$(hostpath "$work/bin"):/builder/bin" \
  "$image" sh -c '
    set -eu
    trap "chmod -R a+rwX /builder/bin /builder/dl 2>/dev/null || true" EXIT
    [ -d ./scripts ] || ./setup.sh
    (
      umask 077
      if [ -n "${KEY_BUILD:-}" ]; then printf "%s\n" "$KEY_BUILD" >key-build; fi
      if [ -n "${PRIVATE_KEY:-}" ]; then printf "%s\n" "$PRIVATE_KEY" >private-key.pem; fi
    )
    unset KEY_BUILD PRIVATE_KEY
    sed -e "s,https://git.openwrt.org/feed/,https://github.com/openwrt/," \
      -e "s,https://git.openwrt.org/openwrt/,https://github.com/openwrt/," \
      -e "s,https://git.openwrt.org/project/,https://github.com/openwrt/," \
      feeds.conf.default >feeds.conf
    echo "src-link omniviewplus /feed" >>feeds.conf
    ./scripts/feeds update base luci omniviewplus
    ./scripts/feeds install -p omniviewplus omniviewplus-agent luci-app-omniviewplus
    make defconfig
    make package/omniviewplus-agent/compile package/luci-app-omniviewplus/compile V=s
    make package/index V=s CONFIG_SIGNED_PACKAGES=y
  ' || fail "the SDK build failed ($series $arch)"

d="$work/bin/packages/$arch/omniviewplus"
[ -d "$d" ] || fail "the SDK wrote no $d"
for p in omniviewplus-agent luci-app-omniviewplus luci-i18n-omniviewplus-zh-cn; do
  ls "$d/$p"[-_]*."$format" >/dev/null 2>&1 || fail "the SDK built no $p .$format"
done
[ -s "$d/$index" ] || fail "the SDK wrote no signed index $index"
# Defence in depth: nothing that looks like a key leaves the build.
if [ -n "$(find "$d" \( -name key-build -o -name 'private-key*' -o -name '*.sec' \) | head -n 1)" ] ||
  grep -r -q -E 'PRIVATE KEY|secret key' "$d"; then
  fail "the SDK output holds something that looks like a private key"
fi
mkdir "$out"
cp "$d"/* "$out/"
echo "sdk-build.sh: $series $arch: $(find "$out" -type f | wc -l | tr -d ' ') files in $out"
ls -l "$out"
