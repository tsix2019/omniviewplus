#!/bin/sh
# Official OpenWrt images used by sdk_test.sh and depends_test.sh, pinned by
# tag and digest. Sourced, not run. Another release falls back to the tag
# alone, with a warning on stderr.
# shellcheck shell=dash

# sdk_image RELEASE [ARCH] prints the openwrt/sdk image of RELEASE for the
# OpenWrt package architecture ARCH (default x86_64, e.g. mipsel_24kc).
# Only the x86_64 images are pinned by digest.
sdk_image() {
	case "${2:-x86_64}-$1" in
	x86_64-24.10.8) echo "openwrt/sdk:x86_64-v24.10.8@sha256:b28d5e4087dbd3f815a8bf5440a11e54e6bbd3d7400c3729d872e7940a4a77c1" ;;
	x86_64-25.12.6) echo "openwrt/sdk:x86_64-v25.12.6@sha256:a17d6436f7add9207513b6edd0370f5a1aeeceeedf3c9080de8909112892f261" ;;
	*)
		echo "warning: openwrt/sdk:${2:-x86_64}-v$1 is not pinned by digest" >&2
		echo "openwrt/sdk:${2:-x86_64}-v$1"
		;;
	esac
}

# rootfs_image RELEASE prints the openwrt/rootfs x86_64 image of RELEASE.
rootfs_image() {
	case "$1" in
	24.10.8) echo "openwrt/rootfs:x86_64-v24.10.8@sha256:9972a4b4747cd136abd597475d7b88c51a49fd849d0d53f069a2f4bf446061b9" ;;
	25.12.6) echo "openwrt/rootfs:x86_64-v25.12.6@sha256:14401c04218c2e0da0448f099710ada2460636a92395f353351cc616cf3f67af" ;;
	*)
		echo "warning: openwrt/rootfs:x86_64-v$1 is not pinned by digest" >&2
		echo "openwrt/rootfs:x86_64-v$1"
		;;
	esac
}
