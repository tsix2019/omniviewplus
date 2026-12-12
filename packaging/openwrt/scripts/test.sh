#!/bin/sh
# Tests for the OpenWrt packaging scripts.
# Run: sh packaging/openwrt/scripts/test.sh
set -eu

here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

fail() {
  echo "test.sh: FAIL: $*" >&2
  exit 1
}
ok() { echo "ok   $*"; }

# count PATTERN TEXT prints how many matrix entries contain the fixed string PATTERN.
count() {
  printf '%s' "$2" | sed 's/},{/}\
{/g' | grep -c -F -- "$1" || true
}

# --- matrix.sh
all=$(sh "$here/matrix.sh" all)
[ "$(count '"series"' "$all")" = 16 ] || fail "matrix all: $all"
[ "$(count '"series":"24.10","sdk":"24.10.8"' "$all")" = 8 ] || fail "matrix 24.10: $all"
[ "$(count '"series":"25.12","sdk":"25.12.6"' "$all")" = 8 ] || fail "matrix 25.12: $all"
[ "$(count '"format":"ipk"' "$all")" = 8 ] || fail "matrix ipk: $all"
[ "$(count '"format":"apk"' "$all")" = 8 ] || fail "matrix apk: $all"
[ "$(count '"series":"25.12","sdk":"25.12.6","arch":"riscv64_generic","format":"apk"' "$all")" = 1 ] || fail "matrix riscv64 25.12: $all"
[ "$(count '"series":"24.10","sdk":"24.10.8","arch":"riscv64_riscv64","format":"ipk"' "$all")" = 1 ] || fail "matrix riscv64 24.10: $all"
[ "$(count '"arch":"arm_cortex-a9_vfpv3-d16"' "$all")" = 2 ] || fail "matrix lacks the mvebu arm_cortex-a9_vfpv3-d16: $all"
# Targets whose release binary cannot run are not built (P3-s).
[ "$(count '"arch":"arm_cortex-a9"' "$all")" = 0 ] || fail "matrix has the FPU-less arm_cortex-a9: $all"
case "$all" in *legacy* | *geode* | *i386*) fail "matrix has an x86 target without SSE2: $all" ;; esac
x86=$(sh "$here/matrix.sh" x86_64)
[ "$x86" = '{"include":[{"series":"24.10","sdk":"24.10.8","arch":"x86_64","format":"ipk"},{"series":"25.12","sdk":"25.12.6","arch":"x86_64","format":"apk"}]}' ] || fail "matrix x86_64: $x86"
if sh "$here/matrix.sh" mips 2>/dev/null; then fail "matrix.sh accepted an unknown filter"; fi
# A bad targets.txt prints no JSON at all.
mkdir -p "$work/m/scripts"
cp "$here/matrix.sh" "$work/m/scripts/"
printf '24.10 24.10.8 x86_64\n23.05 23.05.5 x86_64\n' >"$work/m/targets.txt"
got=$(sh "$work/m/scripts/matrix.sh" all 2>"$work/m/err" || true)
[ -z "$got" ] || fail "matrix.sh printed JSON for a bad targets.txt: $got"
grep -q 'unknown feed series 23.05' "$work/m/err" || fail "matrix.sh: wrong reason: $(cat "$work/m/err")"
ok "matrix.sh"

# --- set-luci-version.sh
# shellcheck disable=SC2016
printf 'include $(TOPDIR)/rules.mk\nPKG_VERSION:=0.0.0\nPKG_RELEASE:=1\n' >"$work/Makefile"
sh "$here/set-luci-version.sh" 1.2.3 "$work/Makefile"
grep -qx 'PKG_VERSION:=1.2.3' "$work/Makefile" || fail "PKG_VERSION not set"
grep -qx 'PKG_RELEASE:=1' "$work/Makefile" || fail "PKG_RELEASE changed"
if sh "$here/set-luci-version.sh" 1.2.3-rc.1 "$work/Makefile" 2>"$work/err"; then fail "accepted a pre-release version"; fi
grep -q 'not MAJOR.MINOR.PATCH' "$work/err" || fail "set-luci-version.sh: wrong reason: $(cat "$work/err")"
nl=$(printf '1.2.3\nx')
if sh "$here/set-luci-version.sh" "$nl" "$work/Makefile" 2>/dev/null; then fail "accepted a version with a newline"; fi
grep -qx 'PKG_VERSION:=1.2.3' "$work/Makefile" || fail "PKG_VERSION changed by a rejected version"
# set-versions.sh checks the version before it rewrites anything.
if sh "$here/set-versions.sh" 1.2 2>"$work/err"; then fail "set-versions.sh accepted 1.2"; fi
grep -q 'not MAJOR.MINOR.PATCH' "$work/err" || fail "set-versions.sh: wrong reason: $(cat "$work/err")"
ok "set-luci-version.sh"

# --- assemble-feed.sh
art="$work/art"
mkdir -p "$art/pkgs-24.10-x86_64" "$art/pkgs-24.10-arm_cortex-a7_neon-vfpv4" "$art/pkgs-25.12-x86_64" "$work/keys"
echo pub >"$work/keys/omniviewplus-usign.pub"
echo pem >"$work/keys/omniviewplus-apk.pem"
for a in x86_64 arm_cortex-a7_neon-vfpv4; do
  d="$art/pkgs-24.10-$a"
  for f in Packages Packages.gz Packages.sig "omniviewplus-agent_1.2.3-r1_$a.ipk" luci-app-omniviewplus_1.2.3-r1_all.ipk; do
    echo "$f" >"$d/$f"
  done
done
for f in packages.adb omniviewplus-agent-1.2.3-r1.apk luci-app-omniviewplus-1.2.3-r1.apk; do
  echo "$f" >"$art/pkgs-25.12-x86_64/$f"
done
sh "$here/assemble-feed.sh" "$art" "$work/keys" "$work/out" >/dev/null
for f in openwrt/omniviewplus-usign.pub openwrt/omniviewplus-apk.pem \
  openwrt/24.10/x86_64/Packages.sig openwrt/24.10/arm_cortex-a7_neon-vfpv4/luci-app-omniviewplus_1.2.3-r1_all.ipk \
  openwrt/25.12/x86_64/packages.adb openwrt-feed.tar.gz; do
  [ -s "$work/out/$f" ] || fail "assemble-feed.sh did not produce $f"
done
if tar -tzf "$work/out/openwrt-feed.tar.gz" | grep -v '^openwrt/'; then fail "the archive has paths outside openwrt/"; fi
got=$(cd "$work/out/assets" && printf '%s\n' * | tr '\n' ' ')
want='openwrt-24.10_arm_cortex-a7_neon-vfpv4_omniviewplus-agent_1.2.3-r1_arm_cortex-a7_neon-vfpv4.ipk openwrt-24.10_luci-app-omniviewplus_1.2.3-r1_all.ipk openwrt-24.10_x86_64_omniviewplus-agent_1.2.3-r1_x86_64.ipk openwrt-25.12_luci-app-omniviewplus-1.2.3-r1.apk openwrt-25.12_x86_64_omniviewplus-agent-1.2.3-r1.apk '
[ "$got" = "$want" ] || fail "assets: $got"
rm "$art/pkgs-24.10-x86_64/Packages.sig"
if sh "$here/assemble-feed.sh" "$art" "$work/keys" "$work/out2" 2>"$work/err"; then fail "accepted an unsigned ipk feed"; fi
grep -q 'has no Packages.sig' "$work/err" || fail "assemble-feed.sh: wrong reason: $(cat "$work/err")"
[ ! -e "$work/out2" ] || fail "a failed assemble-feed.sh left $work/out2 behind"
if sh "$here/assemble-feed.sh" "$art" "$work/keys" "$work/out" 2>"$work/err"; then fail "accepted an existing OUT"; fi
grep -q 'already exists' "$work/err" || fail "assemble-feed.sh: wrong reason: $(cat "$work/err")"
[ -s "$work/out/openwrt-feed.tar.gz" ] || fail "a refused run damaged the existing OUT"
mkdir "$work/badkeys"
cp "$work/keys/omniviewplus-usign.pub" "$work/badkeys/"
printf -- '-----BEGIN EC PRIVATE KEY-----\nxx\n-----END EC PRIVATE KEY-----\n' >"$work/badkeys/omniviewplus-apk.pem"
if sh "$here/assemble-feed.sh" "$art" "$work/badkeys" "$work/out3" 2>"$work/err"; then fail "published a private key"; fi
grep -q 'looks like a private key' "$work/err" || fail "assemble-feed.sh: wrong reason: $(cat "$work/err")"
[ ! -e "$work/out3" ] || fail "a refused private key left $work/out3 behind"
rm "$work/badkeys/omniviewplus-apk.pem"
if sh "$here/assemble-feed.sh" "$art" "$work/badkeys" "$work/out3" 2>"$work/err"; then fail "accepted a missing key"; fi
grep -q 'missing key' "$work/err" || fail "assemble-feed.sh: wrong reason: $(cat "$work/err")"
ok "assemble-feed.sh"

# --- pins.sh (only once the maintainer has generated the keys, Task 8)
if [ -f "$here/../keys/omniviewplus-usign.pub" ] && [ -f "$here/pins.sh" ]; then
  sh "$here/pins.sh" check
  ok "pins.sh"
else
  echo "skip pins.sh: packaging/openwrt/keys/ has no keys yet"
fi

echo "test.sh: PASS"
