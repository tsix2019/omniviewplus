#!/bin/sh
# Official OpenWrt images used by sdk_test.sh and depends_test.sh, pinned by
# tag and digest. Sourced, not run. Another release falls back to the tag
# alone, with a warning on stderr.
# shellcheck shell=dash

# sdk_image RELEASE [ARCH] prints the openwrt/sdk image of RELEASE for the
# OpenWrt package architecture ARCH (default x86_64, e.g. mipsel_24kc).
# Every line of packaging/openwrt/targets.txt is pinned by digest (the
# release build hands these images the feed signing keys; sdk-build.sh
# refuses an image without a digest). Digests from
# "docker buildx imagetools inspect openwrt/sdk:<ARCH>-v<RELEASE>".
sdk_image() {
	case "${2:-x86_64}-$1" in
	x86_64-24.10.8) echo "openwrt/sdk:x86_64-v24.10.8@sha256:b28d5e4087dbd3f815a8bf5440a11e54e6bbd3d7400c3729d872e7940a4a77c1" ;;
	aarch64_generic-24.10.8) echo "openwrt/sdk:aarch64_generic-v24.10.8@sha256:6e63408098ef89036bd7a49ff70101279affc4db212931a8d528b197f7a48681" ;;
	aarch64_cortex-a53-24.10.8) echo "openwrt/sdk:aarch64_cortex-a53-v24.10.8@sha256:193c2f64565573cfe8b4a746759cf8bb0efa95c1d7ee4318832323e608d4ef4f" ;;
	arm_cortex-a7_neon-vfpv4-24.10.8) echo "openwrt/sdk:arm_cortex-a7_neon-vfpv4-v24.10.8@sha256:510659b80f34308ef78a3019ed085fb87dab02e5f1fa86cfbafea591d1654bf4" ;;
	arm_cortex-a9_vfpv3-d16-24.10.8) echo "openwrt/sdk:arm_cortex-a9_vfpv3-d16-v24.10.8@sha256:2ecfd114d4442af1117dab04fa85affa0735946eae6d13b7ce2ea482bb573da1" ;;
	mipsel_24kc-24.10.8) echo "openwrt/sdk:mipsel_24kc-v24.10.8@sha256:da3b83b8adf7967259831bcde8b2306f33b868bd4d15d70caa378205305257b8" ;;
	mips_24kc-24.10.8) echo "openwrt/sdk:mips_24kc-v24.10.8@sha256:f74711f80a739b84d3a04fa5b42126d0aed76eba749004abe45852e0d5494e4b" ;;
	riscv64_riscv64-24.10.8) echo "openwrt/sdk:riscv64_riscv64-v24.10.8@sha256:acffc317fbfd5cb4fae4e5ba6fefcbb310b19df268450f09edd1d8c3b0464360" ;;
	x86_64-25.12.6) echo "openwrt/sdk:x86_64-v25.12.6@sha256:a17d6436f7add9207513b6edd0370f5a1aeeceeedf3c9080de8909112892f261" ;;
	aarch64_generic-25.12.6) echo "openwrt/sdk:aarch64_generic-v25.12.6@sha256:071f1f392e2723c14994c15c1ab1b7ea40fa217b9a0c2f69f5e4878dc57ffe6d" ;;
	aarch64_cortex-a53-25.12.6) echo "openwrt/sdk:aarch64_cortex-a53-v25.12.6@sha256:c0a7d32bc417f77bece0b77553b7c17835b7c60e6ffc6dd7fc6b8756d7bffb3f" ;;
	arm_cortex-a7_neon-vfpv4-25.12.6) echo "openwrt/sdk:arm_cortex-a7_neon-vfpv4-v25.12.6@sha256:a410ad8c6fdbcecb8de6203007ae2258070e7534e237b9059fa58d8e929245c9" ;;
	arm_cortex-a9_vfpv3-d16-25.12.6) echo "openwrt/sdk:arm_cortex-a9_vfpv3-d16-v25.12.6@sha256:e2a8ba059589599dafc10abfd8b743e6aa26e310865980affb60b1dad161f3a8" ;;
	mipsel_24kc-25.12.6) echo "openwrt/sdk:mipsel_24kc-v25.12.6@sha256:7f724b34a69eb3b5753a24bfe7536d5929f5b85df482c188ee0cb5eb52bbbd93" ;;
	mips_24kc-25.12.6) echo "openwrt/sdk:mips_24kc-v25.12.6@sha256:1ed87cd375e0728985d50bb829986d09fc8af654963a86818c1a4e148779db4d" ;;
	riscv64_generic-25.12.6) echo "openwrt/sdk:riscv64_generic-v25.12.6@sha256:98a8b805e54e2b8d46fbb2c503bc72345d1623929aad17e07038c65855ba65d8" ;;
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
