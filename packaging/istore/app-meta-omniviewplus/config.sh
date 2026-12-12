#!/bin/sh
# iStore auto-configuration of OmniViewPlus (META_AUTOCONF=enable). iStore
# runs this after installing the packages. The agent needs a hub address and
# a token that only the user has, so the script never invents them: it
# enables and starts the agent only when /etc/config/omniviewplus already has
# them (for example after a reinstall) and ISTORE_DONT_START is not set.
# Otherwise the user fills them in under Services, OmniViewPlus.

[ -n "${ISTORE_CONF_DIR:-}" ] || exit 1

hub=$(uci -q get omniviewplus.main.hub)
token=$(uci -q get omniviewplus.main.token)
enroll=$(uci -q get omniviewplus.main.enroll_token)

if [ -z "$hub" ] || { [ -z "$token" ] && [ -z "$enroll" ] && [ ! -s /etc/omniviewplus/state.json ]; }; then
  echo "OmniViewPlus: enter the hub address and a token under Services, OmniViewPlus"
  exit 0
fi

if [ -n "${ISTORE_DONT_START:-}" ]; then
  uci set omniviewplus.main.enabled=0
  uci commit omniviewplus
  exit 0
fi

uci set omniviewplus.main.enabled=1
uci commit omniviewplus
/etc/init.d/omniviewplus enable
/etc/init.d/omniviewplus restart
