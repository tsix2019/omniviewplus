#!/bin/sh
# Checks that the single OpenWrt packages a release attaches are the packages
# its signed feed lists. Run by .github/workflows/release.yml (openwrt-feed
# job) after packaging/openwrt/scripts/verify-feed.sh has checked every index
# signature against the committed public keys, and before the hashes of these
# files become the job output that the release key later signs.
#
# Usage: check-openwrt-assets.sh OUT
#   OUT  the directory packaging/openwrt/scripts/assemble-feed.sh made:
#        OUT/openwrt/<series>/<arch>/ and OUT/assets/
#
# Checks:
# - OUT/assets holds exactly one file for every package name of the feed,
#   named the way assemble-feed.sh names it (openwrt-<series>_<arch>_<file>,
#   openwrt-<series>_<file> for the luci-* packages and
#   omniviewplus-agent-clients, which every architecture of a series builds),
#   and nothing else;
# - each of them is byte for byte a package file of the feed with that name;
# - 24.10 (opkg): every .ipk of a feed directory has exactly one stanza in
#   that directory's signed Packages, with its file name and its SHA-256;
# - 25.12 (apk): for every feed directory, the index apk builds from its .apk
#   files (apk mkndx, in the pinned x86_64 SDK image of the series, in a
#   container without network or capabilities, read-only) lists the same
#   packages with the same hashes and sizes as the signed packages.adb. apk
#   indexes a package by a hash over its signed metadata and file hashes,
#   not by the SHA-256 of the file.
set -eu

here=$(cd "$(dirname "$0")/.." && pwd)

fail() {
  echo "check-openwrt-assets.sh: $*" >&2
  exit 1
}
hostpath() {
  if command -v cygpath >/dev/null 2>&1; then cygpath -m "$1"; else printf '%s\n' "$1"; fi
}

[ $# -eq 1 ] || fail "usage: check-openwrt-assets.sh OUT"
out=$1
feed=$out/openwrt
assets=$out/assets
for d in "$out" "$feed" "$assets"; do
  if [ ! -d "$d" ] || [ -L "$d" ]; then fail "$d is not a directory"; fi
done
if [ -n "$(find "$out" ! -type f ! -type d | head -n 1)" ]; then fail "$out holds links or special files"; fi

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# expected: "<asset name> <feed file>" for every package file of the feed.
: >"$work/expected"
n=0
for d in "$feed"/24.10/* "$feed"/25.12/*; do
  [ -e "$d" ] || continue
  [ -d "$d" ] || fail "$d is not a directory"
  arch=${d##*/}
  series=${d%/*}
  series=${series##*/}
  case "$series" in
    24.10) ext=ipk ;;
    *) ext=apk ;;
  esac
  found=0
  for p in "$d"/*."$ext"; do
    [ -f "$p" ] || continue
    base=${p##*/}
    case "$base" in
      luci-* | omniviewplus-agent-clients[-_]*) asset="openwrt-${series}_$base" ;;
      *) asset="openwrt-${series}_${arch}_$base" ;;
    esac
    printf '%s\n' "$asset" | grep -Eqx 'openwrt-[A-Za-z0-9._+~-]+' || fail "unexpected package file name $p"
    printf '%s %s\n' "$asset" "$p" >>"$work/expected"
    found=1
  done
  [ "$found" -eq 1 ] || fail "$d has no .$ext packages"
  n=$((n + 1))
done
[ "$n" -gt 0 ] || fail "$feed has no feed directories"

# The same names, once each.
cut -d ' ' -f 1 "$work/expected" | LC_ALL=C sort -u >"$work/want"
(cd "$assets" && find . -mindepth 1 -print | sed 's#^\./##' | LC_ALL=C sort) >"$work/have"
if ! diff "$work/want" "$work/have" >"$work/diff"; then
  cat "$work/diff" >&2
  fail "$assets does not hold exactly one file per package of the feed (< missing, > unexpected)"
fi

# Each asset is a feed file of its name.
while IFS= read -r name; do
  awk -v n="$name" '$1 == n { sub(/^[^ ]* /, ""); print }' "$work/expected" >"$work/candidates"
  ok=0
  while IFS= read -r p; do
    if cmp -s "$assets/$name" "$p"; then ok=1; fi
  done <"$work/candidates"
  [ "$ok" -eq 1 ] || fail "$name is not a package file of the feed"
done <"$work/want"

# 24.10: Filename and SHA256sum of each package in the signed Packages.
if [ -d "$feed/24.10" ]; then
  for d in "$feed"/24.10/*; do
    [ -d "$d" ] || continue
    [ -f "$d/Packages" ] || fail "$d has no Packages"
    awk '
      function emit() { if (f != "" || h != "") print h, f; f = ""; h = "" }
      /^$/ { emit(); next }
      /^Filename: / { f = substr($0, 11) }
      /^SHA256sum: / { h = substr($0, 12) }
      END { emit() }
    ' "$d/Packages" >"$work/listed"
    for p in "$d"/*.ipk; do
      base=${p##*/}
      lines=$(awk -v n="$base" '$2 == n' "$work/listed")
      [ "$(printf '%s\n' "$lines" | grep -c .)" -eq 1 ] ||
        fail "$d/Packages does not list $base exactly once"
      want=${lines%% *}
      have=$(sha256sum "$p" | cut -d ' ' -f 1)
      [ "$want" = "$have" ] || fail "$base does not have the SHA-256 that $d/Packages lists"
    done
  done
fi

# 25.12: apk's own hashes, compared in the pinned SDK image.
if [ -d "$feed/25.12" ]; then
  # shellcheck source=../packaging/openwrt/omniviewplus-agent/test/images.sh disable=SC1091
  . "$here/packaging/openwrt/omniviewplus-agent/test/images.sh"
  sdk=$(awk '$1 == "25.12" && $3 == "x86_64" && NF == 3 { print $2 }' "$here/packaging/openwrt/targets.txt")
  [ -n "$sdk" ] || fail "no x86_64 line for 25.12 in packaging/openwrt/targets.txt"
  image=$(sdk_image "$sdk" x86_64 2>/dev/null)
  case "$image" in
    *@sha256:*) ;;
    *) fail "the SDK image for 25.12 is not pinned by digest: $image" ;;
  esac
  # shellcheck disable=SC2016 # expanded by the container's shell
  MSYS_NO_PATHCONV=1 docker run --rm --network none --read-only \
    --mount type=volume,dst=/builder,readonly --tmpfs /tmp:rw,nosuid,nodev,noexec,size=16m \
    --log-driver none --cap-drop ALL --security-opt no-new-privileges \
    -v "$(hostpath "$feed/25.12"):/feed:ro" \
    --entrypoint /bin/sh "$image" -c 'set -eu
      apk=/builder/staging_dir/host/bin/apk
      # records ADB prints "name version hashes file-size" per package.
      records() {
        "$apk" adbdump "$1" | awk "
          function emit() { if (n != \"\") print n, v, h, s; n = v = h = s = \"\" }
          /^  - name: / { emit(); n = \$3; next }
          /^    version: / { v = \$2 }
          /^    hashes: / { h = \$2 }
          /^    file-size: / { s = \$2 }
          END { emit() }
        " | LC_ALL=C sort
      }
      for d in /feed/*/; do
        a=$(basename "$d")
        "$apk" mkndx --allow-untrusted -o "/tmp/$a.adb" "$d"*.apk >/dev/null
        records "$d/packages.adb" >/tmp/signed
        records "/tmp/$a.adb" >/tmp/files
        [ -s /tmp/files ] || { echo "25.12/$a: no packages" >&2; exit 1; }
        [ "$(wc -l </tmp/files)" -eq "$(ls "$d"*.apk | wc -l)" ] || { echo "25.12/$a: not every .apk was indexed" >&2; exit 1; }
        cmp -s /tmp/signed /tmp/files || { echo "25.12/$a: the packages do not match packages.adb" >&2; diff /tmp/signed /tmp/files >&2 || true; exit 1; }
        rm -f "/tmp/$a.adb"
        echo "ok   25.12/$a"
      done' </dev/null || fail "a 25.12 package is not the one its signed packages.adb lists"
fi

echo "check-openwrt-assets.sh: $(wc -l <"$work/want" | tr -d ' ') single packages match the signed feed"
