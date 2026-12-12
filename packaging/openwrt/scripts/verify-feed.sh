#!/bin/sh
# Verifies every package index of an assembled OpenWrt feed against the given
# public keys before the feed is published: each 24.10 (opkg) Packages
# against its Packages.sig with usign, and that Packages.gz decompresses to
# exactly that Packages; each 25.12 (apk) packages.adb with "apk verify".
# Used by .github/workflows/release.yml (the committed keys in
# packaging/openwrt/keys/) and openwrt.yml (the throwaway keys).
#
# Usage: verify-feed.sh FEED KEYS [COUNT]
#   FEED   the openwrt/ directory made by assemble-feed.sh:
#          FEED/<series>/<arch>/ for series 24.10 and 25.12
#   KEYS   directory with omniviewplus-usign.pub and omniviewplus-apk.pem
#   COUNT  if given, the number of <series>/<arch> directories there must be
#
# usign and apk come from the x86_64 SDK images of targets.txt, pinned by
# digest in omniviewplus-agent/test/images.sh. They run in containers without
# network, with read-only root and /builder, no capabilities and no log, and
# with FEED and KEYS mounted read-only. No private key is involved.
# shellcheck shell=dash
set -eu

here=$(cd "$(dirname "$0")/.." && pwd)

fail() {
  echo "verify-feed.sh: $*" >&2
  exit 1
}
hostpath() {
  if command -v cygpath >/dev/null 2>&1; then cygpath -m "$1"; else printf '%s\n' "$1"; fi
}

[ $# -eq 2 ] || [ $# -eq 3 ] || fail "usage: verify-feed.sh FEED KEYS [COUNT]"
feed=$1
keys=$2
want=${3:-}
case "$want" in
  *[!0-9]*) fail "COUNT must be a number" ;;
esac
if [ ! -d "$feed" ] || [ -L "$feed" ]; then fail "$feed is not a directory"; fi
for k in omniviewplus-usign.pub omniviewplus-apk.pem; do
  if [ ! -f "$keys/$k" ] || [ -L "$keys/$k" ] || [ ! -s "$keys/$k" ]; then fail "missing key $keys/$k"; fi
  if grep -q -i -E 'PRIVATE KEY|secret key' "$keys/$k"; then fail "$keys/$k looks like a private key"; fi
done
if [ -n "$(find "$feed" -type l | head -n 1)" ]; then fail "$feed holds symlinks"; fi
for s in "$feed"/*; do
  [ -e "$s" ] || continue
  case "${s##*/}" in
    24.10 | 25.12) [ -d "$s" ] || fail "$s is not a directory" ;;
    omniviewplus-usign.pub | omniviewplus-apk.pem) ;;
    *) fail "unexpected entry $s" ;;
  esac
done

# shellcheck source=../omniviewplus-agent/test/images.sh disable=SC1091
. "$here/omniviewplus-agent/test/images.sh"
# pinned SERIES prints the digest-pinned x86_64 SDK image of SERIES.
pinned() {
  sdk=$(awk -v s="$1" '$1 == s && $3 == "x86_64" && NF == 3 { print $2 }' "$here/targets.txt")
  [ -n "$sdk" ] || fail "no x86_64 line for $1 in targets.txt"
  img=$(sdk_image "$sdk" x86_64 2>/dev/null)
  case "$img" in
    *@sha256:*) printf '%s\n' "$img" ;;
    *) fail "the SDK image for $1 is not pinned by digest: $img" ;;
  esac
}
# check SERIES SCRIPT runs SCRIPT in the pinned image of SERIES; FEED/SERIES is
# /feed and KEYS is /keys there.
check() {
  image=$(pinned "$1")
  MSYS_NO_PATHCONV=1 docker run --rm --network none --read-only \
    --mount type=volume,dst=/builder,readonly --tmpfs /tmp:rw,nosuid,nodev,noexec,size=16m \
    --log-driver none --cap-drop ALL --security-opt no-new-privileges \
    -v "$(hostpath "$feed/$1"):/feed:ro" -v "$(hostpath "$keys"):/keys:ro" \
    --entrypoint /bin/sh "$image" -c "$2" </dev/null
}

n=0
if [ -d "$feed/24.10" ]; then
  for d in "$feed/24.10"/*; do
    [ -e "$d" ] || continue
    [ -d "$d" ] || fail "$d is not a directory"
    for f in Packages Packages.gz Packages.sig; do
      [ -f "$d/$f" ] || fail "$d has no $f"
    done
    gzip -dc "$d/Packages.gz" | cmp -s - "$d/Packages" || fail "$d/Packages.gz does not decompress to Packages"
    n=$((n + 1))
  done
  # shellcheck disable=SC2016 # expanded by the container's shell
  check 24.10 'set -eu
    for d in /feed/*/; do
      /builder/staging_dir/host/bin/usign -V -q -m "$d/Packages" -p /keys/omniviewplus-usign.pub -x "$d/Packages.sig" ||
        { echo "bad signature: 24.10/$(basename "$d")/Packages" >&2; exit 1; }
      echo "ok   24.10/$(basename "$d")"
    done' || fail "a 24.10 index is not signed with $keys/omniviewplus-usign.pub"
fi
if [ -d "$feed/25.12" ]; then
  for d in "$feed/25.12"/*; do
    [ -e "$d" ] || continue
    [ -d "$d" ] || fail "$d is not a directory"
    [ -f "$d/packages.adb" ] || fail "$d has no packages.adb"
    n=$((n + 1))
  done
  # shellcheck disable=SC2016 # expanded by the container's shell
  check 25.12 'set -eu
    for d in /feed/*/; do
      /builder/staging_dir/host/bin/apk verify --keys-dir /keys "$d/packages.adb" >/dev/null ||
        { echo "bad signature: 25.12/$(basename "$d")/packages.adb" >&2; exit 1; }
      echo "ok   25.12/$(basename "$d")"
    done' || fail "a 25.12 index is not signed with $keys/omniviewplus-apk.pem"
fi
[ "$n" -gt 0 ] || fail "$feed has no feed directories"
if [ -n "$want" ] && [ "$n" -ne "$want" ]; then fail "$n feed directories, want $want"; fi
echo "verify-feed.sh: $n indexes verified"
