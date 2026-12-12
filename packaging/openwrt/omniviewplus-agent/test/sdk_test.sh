#!/bin/sh
# Builds the omniviewplus-agent package with the official OpenWrt SDK images
# (24.10: ipk, 25.12: apk) from a fake local release, then installs and
# checks it in the matching official rootfs image with procd running
# (rootfs_check.sh). Nothing is published.
#
# 1. Cross-compiles ovp-agent for the seven package architectures and packs
#    them like a release: ovp-agent_<VERSION>_linux_<arch>.tar.gz plus
#    SHA256SUMS.
# 2. Copies the package directory to WORK and rewrites the copy's version and
#    hashes with scripts/openwrthash. No PKG_* variable goes on the make
#    command line: through MAKEFLAGS it would also override the version and
#    hash of every dependency the SDK builds (p3-01 preflight C6).
# 3. Builds the package in each SDK and runs rootfs_check.sh on it.
#
# With OVP_SDK_ARCH set to another OpenWrt package architecture, such as
# mipsel_24kc, it builds the package for a real router of that architecture
# instead and skips step 3's rootfs check, which needs an x86_64 image
# (docs/verification/p3-openwrt-agent.md).
#
# Needs Go, Docker and network access to the OpenWrt feeds and download
# servers (SDK feeds, ca-certificates source, opkg/apk package feeds) and to
# the Go module proxy.
#
# Usage: sh packaging/openwrt/omniviewplus-agent/test/sdk_test.sh [WORK]
#   WORK  empty scratch directory outside the repository (default: mktemp -d)
# Environment:
#   OVP_TEST_VERSION   fake release version (default 0.5.0)
#   OVP_OPENWRT_TAGS   OpenWrt releases to test (default "24.10.8 25.12.6");
#                      images: see images.sh (pinned by tag and digest)
#   OVP_SDK_ARCH       OpenWrt package architecture of the SDK image
#                      (default x86_64; images.sh pins every targets.txt line)
# shellcheck shell=dash source-path=SCRIPTDIR
set -eu
version=${OVP_TEST_VERSION:-0.5.0}
tags=${OVP_OPENWRT_TAGS:-24.10.8 25.12.6}
sdk_arch=${OVP_SDK_ARCH:-x86_64}
case "$sdk_arch" in
'' | *[!a-z0-9_-]*)
	echo "OVP_SDK_ARCH must be an OpenWrt package architecture such as mipsel_24kc" >&2
	exit 2
	;;
esac
here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../../../.." && pwd)
work=${1:-$(mktemp -d)}
mkdir -p "$work"
work=$(cd "$work" && pwd)

# Under Git Bash on Windows, Go and Docker Desktop need E:/... paths, and
# docker needs MSYS_NO_PATHCONV so that -v SRC:DST is passed unchanged.
hostpath() {
	if command -v cygpath >/dev/null 2>&1; then cygpath -m "$1"; else printf '%s\n' "$1"; fi
}
log() { printf '== %s\n' "$*"; }
# shellcheck source=images.sh
. "$here/images.sh"
# The procd containers keep running until removed: remove them on any exit.
containers=""
cleanup() {
	for c in $containers; do
		MSYS_NO_PATHCONV=1 docker rm -f "$c" >/dev/null 2>&1 || true
	done
}
trap cleanup EXIT
trap 'exit 130' INT TERM

for d in rel stage dl pkg; do
	rm -rf "${work:?}/$d"
	mkdir -p "$work/$d"
done

# ---- 1. fake release ----
log "building ovp-agent $version for the package architectures"
cp "$repo/LICENSE" "$work/stage/LICENSE"
for arch in amd64 arm64 armv7 mipsle mips riscv64 386; do
	goarch=$arch
	[ "$arch" = armv7 ] && goarch=arm
	mkdir -p "$work/stage/$arch"
	(cd "$repo" && GOOS=linux GOARCH=$goarch GOARM=7 GOMIPS=softfloat CGO_ENABLED=0 \
		go build -trimpath -ldflags "-s -w -X github.com/tsix2019/omniviewplus/proto/meta.Version=$version" \
		-o "$(hostpath "$work/stage/$arch/ovp-agent")" ./agent/cmd/ovp-agent)
	cp "$work/stage/LICENSE" "$work/stage/$arch/LICENSE"
	tar -czf "$work/rel/ovp-agent_${version}_linux_${arch}.tar.gz" -C "$work/stage/$arch" ovp-agent LICENSE
done
(cd "$work/rel" && for f in ./*.tar.gz; do
	printf '%s  %s\n' "$(sha256sum <"$f" | cut -d' ' -f1)" "${f#./}"
done >SHA256SUMS)
bin_sha=$(sha256sum "$work/stage/amd64/ovp-agent" | cut -d' ' -f1)
# The SDK takes the archive of its own architecture from dl/.
cp "$work/rel/"*.tar.gz "$work/dl/"

# ---- 2. package copy with this release's version and hashes ----
cp -R "$repo/packaging/openwrt/omniviewplus-agent" "$work/pkg/"
(cd "$repo" && go run ./scripts/openwrthash -makefile "$(hostpath "$work/pkg/omniviewplus-agent/Makefile")" \
	-sums "$(hostpath "$work/rel/SHA256SUMS")" -version "$version")
grep -E '^(PKG_VERSION|PKG_RELEASE|OVP_HASH_amd64):=' "$work/pkg/omniviewplus-agent/Makefile"
# The SDK images build as an unprivileged user.
chmod -R a+rwX "$work"

fails=0
for tag in $tags; do
	out="$work/bin-$sdk_arch-$tag"
	rm -rf "$out"
	mkdir -p "$out"
	chmod a+rwx "$out"
	# ---- 3a. SDK build ----
	log "$(sdk_image "$tag" "$sdk_arch"): building"
	build="ovp-sdk-build-$sdk_arch-$tag"
	containers="$containers $build"
	if ! MSYS_NO_PATHCONV=1 docker run --rm --name "$build" \
		-v "$(hostpath "$work/pkg/omniviewplus-agent"):/builder/package/omniviewplus-agent:ro" \
		-v "$(hostpath "$work/dl"):/builder/dl" \
		-v "$(hostpath "$out"):/builder/bin" \
		"$(sdk_image "$tag" "$sdk_arch")" \
		sh -c '[ -d ./scripts ] || ./setup.sh
			set -e
			./scripts/feeds update base
			./scripts/feeds install ca-bundle
			make defconfig
			make package/omniviewplus-agent/compile V=s' \
		>"$work/build-$sdk_arch-$tag.log" 2>&1; then
		tail -n 40 "$work/build-$sdk_arch-$tag.log"
		echo "FAIL: SDK build $tag (log: $work/build-$sdk_arch-$tag.log)"
		fails=$((fails + 1))
		continue
	fi
	if grep -q 'Hash mismatch' "$work/build-$sdk_arch-$tag.log"; then
		echo "FAIL: Hash mismatch in $work/build-$sdk_arch-$tag.log"
		fails=$((fails + 1))
	fi
	pkgfile=$(find "$out" -type f \( -name 'omniviewplus-agent_*.ipk' -o -name 'omniviewplus-agent-*.apk' \) | head -n 1)
	if [ -z "$pkgfile" ]; then
		echo "FAIL: no package file under $out"
		fails=$((fails + 1))
		continue
	fi
	log "built ${pkgfile#"$work"/} ($(wc -c <"$pkgfile") bytes)"
	if [ "$sdk_arch" != x86_64 ]; then
		log "package for a $sdk_arch router: $pkgfile (no rootfs check for $sdk_arch)"
		continue
	fi

	# ---- 3b. install and check under procd ----
	name="ovp-rootfs-check-$tag"
	containers="$containers $name"
	MSYS_NO_PATHCONV=1 docker rm -f "$name" >/dev/null 2>&1 || true
	MSYS_NO_PATHCONV=1 docker run -d --name "$name" \
		-v "$(hostpath "$(dirname "$pkgfile")"):/pkgs:ro" \
		-v "$(hostpath "$here"):/t:ro" \
		"$(rootfs_image "$tag")" /sbin/init >/dev/null
	log "$(rootfs_image "$tag"): install and check"
	MSYS_NO_PATHCONV=1 docker exec "$name" sh /t/rootfs_check.sh "/pkgs/$(basename "$pkgfile")" "$version" "$bin_sha" \
		>"$work/rootfs-$sdk_arch-$tag.log" 2>&1 || true
	cat "$work/rootfs-$sdk_arch-$tag.log"
	grep -q "^PASS: rootfs_check" "$work/rootfs-$sdk_arch-$tag.log" || fails=$((fails + 1))
	MSYS_NO_PATHCONV=1 docker rm -f "$name" >/dev/null 2>&1 || true
done

if [ "$fails" -eq 0 ]; then
	echo "PASS: sdk_test ($sdk_arch: $tags; work dir $work)"
else
	echo "$fails failure(s); work dir $work"
	exit 1
fi
