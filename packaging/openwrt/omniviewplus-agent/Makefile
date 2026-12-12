# OmniViewPlus agent for OpenWrt. This package only repackages the prebuilt
# release binary: nothing is compiled in the SDK. The SDK of OpenWrt 24.10
# turns this Makefile into an .ipk, the SDK of 25.12 into an .apk.
#
# PKG_VERSION, PKG_RELEASE and the OVP_HASH_* lines are rewritten for every
# release by packaging/openwrt/update-hashes.sh (e.g. "update-hashes.sh 0.5.0").
# The all-zero hashes below make a build fail until that has been done.

include $(TOPDIR)/rules.mk

PKG_NAME:=omniviewplus-agent
PKG_VERSION:=0.0.0
PKG_RELEASE:=1

PKG_LICENSE:=Apache-2.0
PKG_LICENSE_FILES:=LICENSE
PKG_MAINTAINER:=tsix2019 <tsix2019@gmail.com>

# ovp-hashes-begin (rewritten by scripts/openwrthash; do not edit by hand)
OVP_HASH_amd64:=0000000000000000000000000000000000000000000000000000000000000000
OVP_HASH_arm64:=0000000000000000000000000000000000000000000000000000000000000000
OVP_HASH_armv7:=0000000000000000000000000000000000000000000000000000000000000000
OVP_HASH_mipsle:=0000000000000000000000000000000000000000000000000000000000000000
OVP_HASH_mips:=0000000000000000000000000000000000000000000000000000000000000000
OVP_HASH_riscv64:=0000000000000000000000000000000000000000000000000000000000000000
OVP_HASH_386:=0000000000000000000000000000000000000000000000000000000000000000
# ovp-hashes-end

# OpenWrt ARCH -> release architecture (phase 3 spec 3.1). Every
# architecture gets the full agent: there are no lite release assets.
ifeq ($(ARCH),x86_64)
  OVP_ARCH:=amd64
endif
ifeq ($(ARCH),aarch64)
  OVP_ARCH:=arm64
endif
ifeq ($(ARCH),arm)
  ifeq ($(CONFIG_arm_v7),y)
    OVP_ARCH:=armv7
  endif
endif
ifeq ($(ARCH),mipsel)
  OVP_ARCH:=mipsle
endif
ifeq ($(ARCH),mips)
  OVP_ARCH:=mips
endif
ifeq ($(ARCH),riscv64)
  OVP_ARCH:=riscv64
endif
ifeq ($(ARCH),i386)
  OVP_ARCH:=386
endif

PKG_SOURCE:=ovp-agent_$(PKG_VERSION)_linux_$(OVP_ARCH).tar.gz
PKG_SOURCE_URL:=https://github.com/tsix2019/omniviewplus/releases/download/v$(PKG_VERSION)/
PKG_HASH:=$(OVP_HASH_$(OVP_ARCH))

# The release binary is already stripped (-s -w); sstrip would damage it.
STRIP:=:
RSTRIP:=:

include $(INCLUDE_DIR)/package.mk

# The armv7 release binary needs a VFPv3 FPU (GOARM=7) and the 386 one SSE2
# (GO386=sse2), so targets without them get no package (P3-s): ARMv7 targets
# without the "fpu" feature, such as bcm53xx, and the x86 subtargets other
# than generic (legacy, geode).
define Package/omniviewplus-agent
  SECTION:=admin
  CATEGORY:=Administration
  TITLE:=OmniViewPlus monitoring agent
  URL:=https://tsix2019.github.io/omniviewplus/
  DEPENDS:=@(x86_64||aarch64||(arm_v7&&HAS_FPU)||mipsel||mips||riscv64||(i386&&TARGET_x86_generic)) +ca-bundle
endef

define Package/omniviewplus-agent/description
 Reports system and router metrics of this device to an OmniViewPlus hub:
 WAN state and latency, multi-WAN state, connection tracking, Wi-Fi client
 and DHCP lease counts. Configure it in /etc/config/omniviewplus. The agent
 binary needs about 11 MB of flash.
endef

# /etc/omniviewplus/ holds the device token and machine ID written at the
# first enrollment. It is not a file of the package, so the build system
# lists it in /lib/upgrade/keep.d/omniviewplus-agent and sysupgrade keeps it.
define Package/omniviewplus-agent/conffiles
/etc/config/omniviewplus
/etc/omniviewplus/
endef

# The archive has no top-level directory.
define Build/Prepare
	mkdir -p $(PKG_BUILD_DIR)
	tar -xzf $(DL_DIR)/$(PKG_SOURCE) -C $(PKG_BUILD_DIR)
endef

define Build/Compile
endef

# usr/share/ovp-agent/install-type tells "ovp-agent update", "install" and
# "uninstall" run from a login shell that the package owns the binary.
define Package/omniviewplus-agent/install
	$(INSTALL_DIR) $(1)/usr/bin
	$(INSTALL_BIN) $(PKG_BUILD_DIR)/ovp-agent $(1)/usr/bin/ovp-agent
	$(INSTALL_DIR) $(1)/usr/share/ovp-agent
	$(INSTALL_DATA) ./files/install-type $(1)/usr/share/ovp-agent/install-type
	$(INSTALL_DIR) $(1)/etc/config
	$(INSTALL_CONF) ./files/omniviewplus.config $(1)/etc/config/omniviewplus
	$(INSTALL_DIR) $(1)/etc/init.d
	$(INSTALL_BIN) ./files/omniviewplus.init $(1)/etc/init.d/omniviewplus
	$(INSTALL_DIR) $(1)/etc/omniviewplus
endef

$(eval $(call BuildPackage,omniviewplus-agent))
