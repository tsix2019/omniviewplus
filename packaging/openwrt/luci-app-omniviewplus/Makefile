# SPDX-License-Identifier: Apache-2.0
#
# LuCI settings page for the OmniViewPlus agent.
# https://github.com/tsix2019/omniviewplus

include $(TOPDIR)/rules.mk

LUCI_TITLE:=LuCI support for the OmniViewPlus agent
LUCI_DESCRIPTION:=Settings and status page for omniviewplus-agent under Services, OmniViewPlus.
LUCI_DEPENDS:=+omniviewplus-agent +rpcd-mod-ucode +luci-base
LUCI_PKGARCH:=all
LUCI_URL:=https://github.com/tsix2019/omniviewplus
LUCI_MAINTAINER:=OmniViewPlus <tsix2019@gmail.com>

# Replaced with the release version by packaging/openwrt/scripts/set-luci-version.sh
# in .github/workflows/release.yml (and openwrt.yml).
PKG_VERSION:=0.0.0
PKG_RELEASE:=1
PKG_LICENSE:=Apache-2.0

# luci.mk copies the files with "cp -pR", keeping the modes of the checkout.
# rpcd skips a world-writable plugin, and nothing here should be writable by
# others, whatever the umask of the checkout was.
define Build/Prepare/luci-app-omniviewplus
	chmod -R go-w $(PKG_BUILD_DIR)/htdocs $(PKG_BUILD_DIR)/root
	chmod 0644 $(PKG_BUILD_DIR)/root/usr/share/rpcd/ucode/luci.omniviewplus.uc
endef

include $(TOPDIR)/feeds/luci/luci.mk

# call BuildPackage - OpenWrt buildroot signature
