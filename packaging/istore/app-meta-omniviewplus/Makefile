# This is free software, licensed under the Apache License, Version 2.0 .

include $(TOPDIR)/rules.mk

# PKG_VERSION is a placeholder: SUBMITTING.md step 1 sets it to the released
# version before every submission.
PKG_VERSION:=0.0.0
PKG_RELEASE:=1
META_TITLE:=OmniViewPlus 监控采集端
META_TITLE.en:=OmniViewPlus agent
META_DEPENDS:=+luci-app-omniviewplus +omniviewplus-agent +luci-i18n-omniviewplus-zh-cn
META_DESCRIPTION:=把路由器的系统与网络状态（WAN 延迟与丢包、连接数、Wi-Fi 客户端数等）上报到自建的 OmniViewPlus 监控服务端
META_DESCRIPTION.en:=Reports this router's system and network metrics (WAN latency and loss, connections, Wi-Fi clients) to a self-hosted OmniViewPlus monitoring hub.
META_AUTHOR:=tsix2019
META_ARCH:=x86_64 aarch64
META_LUCI_ENTRY:=/cgi-bin/luci/admin/services/omniviewplus
META_WEBSITE:=https://tsix2019.github.io/omniviewplus/
META_TUTORIAL:=https://tsix2019.github.io/omniviewplus/zh/guide/install-openwrt.html
META_AUTOCONF:=enable
META_UCI:=omniviewplus

include ../../meta.mk

# call BuildPackage - OpenWrt buildroot signature
