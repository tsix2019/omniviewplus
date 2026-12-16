# Optional companion of omniviewplus-agent: per-client traffic (by MAC
# address), measured by nlbwmon. The package holds no program, only the
# uci-defaults script that adds the switch omniviewplus.main.clients, off.
# Installing it pulls in nlbwmon; the feature stays off until an
# administrator turns it on in LuCI or with uci. Removing it deletes the
# switch, and the agent stops reporting per-client traffic.

include $(TOPDIR)/rules.mk

PKG_NAME:=omniviewplus-agent-clients
# Replaced with the release version by packaging/openwrt/scripts/set-luci-version.sh
# (set-versions.sh, and the workflows openwrt.yml and release.yml).
PKG_VERSION:=0.0.0
PKG_RELEASE:=1

PKG_LICENSE:=Apache-2.0
PKG_MAINTAINER:=tsix2019 <tsix2019@gmail.com>

include $(INCLUDE_DIR)/package.mk

define Package/omniviewplus-agent-clients
  SECTION:=net
  CATEGORY:=Network
  TITLE:=OmniViewPlus agent: per-client traffic (optional)
  URL:=https://github.com/tsix2019/omniviewplus
  DEPENDS:=+omniviewplus-agent +nlbwmon
  PKGARCH:=all
endef

define Package/omniviewplus-agent-clients/description
 Lets the OmniViewPlus agent report the traffic of each device on the
 network (by MAC address), measured by nlbwmon. The feature stays off
 until it is enabled in LuCI (Services > OmniViewPlus, "Report per-client
 traffic") or with "uci set omniviewplus.main.clients=1; uci commit omniviewplus".
endef

define Build/Compile
endef

# default_postinst runs the script at installation and deletes it when it
# succeeds; in an image it runs at the first boot.
define Package/omniviewplus-agent-clients/install
	$(INSTALL_DIR) $(1)/etc/uci-defaults
	$(INSTALL_BIN) ./files/omniviewplus-clients.defaults $(1)/etc/uci-defaults/90-omniviewplus-clients
endef

# Removal deletes the switch. A running agent is reloaded so that it gets
# OVP_CLIENTS=false; a stopped one stays stopped. An upgrade keeps the switch:
# opkg runs the old package's prerm then too, with PKG_UPGRADE=1 (apk runs
# post-upgrade instead), and the uci-defaults script keeps an existing value.
define Package/omniviewplus-agent-clients/prerm
#!/bin/sh
[ -n "$${IPKG_INSTROOT}" ] && exit 0
[ "$${PKG_UPGRADE}" = 1 ] && exit 0
uci -q delete omniviewplus.main.clients
uci -q commit omniviewplus
if /etc/init.d/omniviewplus running >/dev/null 2>&1; then
	/etc/init.d/omniviewplus reload >/dev/null 2>&1
fi
exit 0
endef

$(eval $(call BuildPackage,omniviewplus-agent-clients))
