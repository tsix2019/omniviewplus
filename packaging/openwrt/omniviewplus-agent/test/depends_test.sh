#!/bin/sh
# Checks for which OpenWrt targets the omniviewplus-agent package can be
# selected (P3-s): the armv7 release binary needs an FPU and the 386 one
# SSE2, so bcm53xx and x86/legacy must not get the package while
# x86/generic and a hard-float ARMv7 target do. For every case the official
# per-target SDK is downloaded from downloads.openwrt.org, checked against
# that target's sha256sums, unpacked in the matching openwrt/sdk image, and
# "make defconfig" decides with the committed package Makefile.
# No feeds are needed: the +ca-bundle dependency does not decide selection.
#
# Usage: sh packaging/openwrt/omniviewplus-agent/test/depends_test.sh [WORK]
#   WORK  scratch directory outside the repository; downloads are kept there
#         (about 230 MB per SDK) and reused on the next run.
# Environment:
#   OVP_DEPENDS_CASES  "release target/subtarget y|n" entries, one per line
# shellcheck shell=dash source-path=SCRIPTDIR
set -eu
here=$(cd "$(dirname "$0")" && pwd)
work=${1:-$(mktemp -d)}
mkdir -p "$work/sdk"
work=$(cd "$work" && pwd)
cases=${OVP_DEPENDS_CASES:-"24.10.8 bcm53xx/generic n
24.10.8 x86/legacy n
24.10.8 x86/generic y
24.10.8 ipq40xx/generic y
25.12.6 bcm53xx/generic n
25.12.6 x86/legacy n
25.12.6 x86/generic y
25.12.6 ipq40xx/generic y"}

hostpath() {
	if command -v cygpath >/dev/null 2>&1; then cygpath -m "$1"; else printf '%s\n' "$1"; fi
}
# shellcheck source=images.sh
. "$here/images.sh"

fails=0
while read -r release target expect; do
	[ -n "$release" ] || continue
	base="https://downloads.openwrt.org/releases/$release/targets/$target"
	sums=$(curl -fsSL "$base/sha256sums")
	line=$(printf '%s\n' "$sums" | grep -E '[ *]openwrt-sdk-[^ ]*\.tar\.zst$' | head -n 1)
	want=${line%% *}
	file=${line##*[ *]}
	if [ -z "$file" ]; then
		echo "FAIL $release $target: no SDK in $base/sha256sums"
		fails=$((fails + 1))
		continue
	fi
	local_file="$work/sdk/$file"
	if [ ! -f "$local_file" ] || [ "$(sha256sum <"$local_file" | cut -d' ' -f1)" != "$want" ]; then
		curl -fsSL -o "$local_file" "$base/$file"
	fi
	if [ "$(sha256sum <"$local_file" | cut -d' ' -f1)" != "$want" ]; then
		echo "FAIL $release $target: sha256 of $file does not match sha256sums"
		fails=$((fails + 1))
		continue
	fi
	out=$(MSYS_NO_PATHCONV=1 docker run --rm \
		-v "$(hostpath "$local_file"):/sdk.tar.zst:ro" \
		-v "$(hostpath "$here/.."):/pkg:ro" \
		"$(sdk_image "$release")" \
		sh -c 'set -e
			mkdir /tmp/sdk && cd /tmp/sdk
			tar --zstd -xf /sdk.tar.zst --strip-components=1
			cp -R /pkg package/omniviewplus-agent
			rm -rf package/omniviewplus-agent/test
			make defconfig >/dev/null 2>&1
			grep -E "^(# )?CONFIG_(PACKAGE_omniviewplus-agent|HAS_FPU|arm_v7|i386|TARGET_x86_(generic|legacy|geode)|TARGET_ARCH_PACKAGES)[= ]" .config || true' 2>&1)
	got=n
	case "$out" in
	*CONFIG_PACKAGE_omniviewplus-agent=[ym]*) got=y ;;
	esac
	summary=$(printf '%s\n' "$out" | tr '\n' ' ')
	if [ "$got" = "$expect" ]; then
		echo "ok   $release $target: selectable=$got ($summary)"
	else
		echo "FAIL $release $target: selectable=$got, want $expect ($summary)"
		fails=$((fails + 1))
	fi
done <<EOF
$cases
EOF

if [ "$fails" -eq 0 ]; then
	echo "PASS: depends_test"
else
	echo "$fails failure(s)"
	exit 1
fi
