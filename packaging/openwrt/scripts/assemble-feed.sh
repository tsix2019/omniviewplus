#!/bin/sh
# Assembles the OpenWrt package feed from the build artifacts. It only copies
# and archives: the indexes were signed by the SDK build, and this script
# never sees a private key.
# Usage: assemble-feed.sh ARTIFACTS KEYS OUT
#   ARTIFACTS  directory with one pkgs-<series>-<arch>/ directory per build,
#              each holding the contents of bin/packages/<arch>/omniviewplus/
#   KEYS       directory with omniviewplus-usign.pub and omniviewplus-apk.pem
#   OUT        output directory; must not exist yet
# Produces:
#   OUT/openwrt/<series>/<arch>/      packages, index and signature
#   OUT/openwrt/omniviewplus-usign.pub, OUT/openwrt/omniviewplus-apk.pem
#   OUT/openwrt-feed.tar.gz           OUT/openwrt as one archive (release asset)
#   OUT/assets/                       single packages with unique names (release assets):
#                                     openwrt-<series>_<arch>_<file>, and
#                                     openwrt-<series>_<file> for the packages
#                                     of architecture "all" that every build
#                                     of a series makes (luci-*,
#                                     omniviewplus-agent-clients)
set -eu

fail() {
  echo "assemble-feed.sh: $*" >&2
  exit 1
}

[ $# -eq 3 ] || fail "usage: assemble-feed.sh ARTIFACTS KEYS OUT"
art=$1
keys=$2
out=$3
[ ! -e "$out" ] || fail "$out already exists"
[ -d "$art" ] || fail "$art is not a directory"
for k in omniviewplus-usign.pub omniviewplus-apk.pem; do
  [ -s "$keys/$k" ] || fail "missing key $keys/$k"
  # Only public keys are published: refuse a mis-pointed KEYS directory.
  if grep -q -i -E 'PRIVATE KEY|secret key' "$keys/$k"; then
    fail "$keys/$k looks like a private key"
  fi
done

# From here on a failure must not leave a half-built OUT behind.
trap 'rm -rf "$out"' EXIT
mkdir -p "$out/openwrt" "$out/assets"
cp "$keys/omniviewplus-usign.pub" "$keys/omniviewplus-apk.pem" "$out/openwrt/"

count=0
for dir in "$art"/pkgs-*; do
  [ -d "$dir" ] || continue
  name=${dir##*/pkgs-}
  series=${name%%-*}
  arch=${name#*-}
  if [ -z "$arch" ] || [ "$arch" = "$name" ]; then
    fail "cannot read the architecture from $dir"
  fi
  case "$series" in
    24.10)
      index='Packages Packages.gz Packages.sig'
      ext=ipk
      ;;
    25.12)
      index='packages.adb'
      ext=apk
      ;;
    *) fail "unknown feed series in $dir" ;;
  esac
  for f in $index; do
    [ -s "$dir/$f" ] || fail "$dir has no $f (was the feed built with INDEX=1 and a signing key?)"
  done
  ls "$dir"/*."$ext" >/dev/null 2>&1 || fail "$dir has no .$ext packages"

  dest="$out/openwrt/$series/$arch"
  mkdir -p "$dest"
  cp "$dir"/* "$dest/"
  for p in "$dir"/*."$ext"; do
    base=${p##*/}
    # The agent's files are omniviewplus-agent_<version>... (ipk) and
    # omniviewplus-agent-<version>... (apk): never omniviewplus-agent-clients.
    case "$base" in
      luci-* | omniviewplus-agent-clients[-_]*) asset="openwrt-${series}_$base" ;;
      *) asset="openwrt-${series}_${arch}_$base" ;;
    esac
    [ -e "$out/assets/$asset" ] || cp "$p" "$out/assets/$asset"
  done
  count=$((count + 1))
done
[ "$count" -gt 0 ] || fail "no pkgs-* directories in $art"

tar -czf "$out/openwrt-feed.tar.gz" -C "$out" openwrt
trap - EXIT
echo "assemble-feed.sh: $count feed directories, $(find "$out/assets" -type f | wc -l | tr -d ' ') single packages"
