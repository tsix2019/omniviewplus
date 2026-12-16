#!/bin/sh
# Checks of the optional omniviewplus-agent-clients package, run inside the
# OpenWrt rootfs container by packaging/openwrt/tests/rootfs-test.sh.
#   clients.sh installed   after installing omniviewplus-agent-clients
#                          (the agent is configured and running): the switch
#                          is there and off, nlbwmon came with it, the agent
#                          gets OVP_CLIENTS=false, and turning the switch on
#                          gives it OVP_CLIENTS=true
#   clients.sh removed     after removing omniviewplus-agent-clients: the
#                          switch is gone and the agent is back to
#                          OVP_CLIENTS=false
# The agent's per-client data itself needs nlbwmon counting real traffic,
# which this container does not do (not verified here).
set -eu

fail() {
	echo "clients.sh: $*" >&2
	exit 1
}

# agent_env NAME prints the value procd passes to ovp-agent ("" when unset).
agent_env() {
	ubus call service list '{"name":"omniviewplus"}' 2>/dev/null |
		jsonfilter -e "@.omniviewplus.instances.*.env.$1" 2>/dev/null || true
}

# wait_env NAME VALUE waits up to 20 seconds for procd to run the agent with
# NAME=VALUE.
wait_env() {
	i=0
	until [ "$(agent_env "$1")" = "$2" ]; do
		i=$((i + 1))
		[ "$i" -le 20 ] || fail "the agent did not get $1=$2 (has: '$(agent_env "$1")')"
		sleep 1
	done
}

# config_private: uci commit keeps /etc/config/omniviewplus root-only (it
# holds the tokens).
config_private() {
	# shellcheck disable=SC2012 # BusyBox may lack stat; ls -l is everywhere
	mode=$(ls -l /etc/config/omniviewplus | cut -c1-10)
	[ "$mode" = '-rw-------' ] || fail "/etc/config/omniviewplus has mode $mode after $1, want -rw-------"
}

# agent_running waits up to 20 seconds for an ovp-agent process.
agent_running() {
	i=0
	until pidof ovp-agent >/dev/null; do
		i=$((i + 1))
		[ "$i" -le 20 ] || fail "ovp-agent is not running $1"
		sleep 1
	done
}

case "${1:-}" in
installed)
	[ "$(uci -q get omniviewplus.main.clients)" = 0 ] || fail "the switch must exist and be off after installation"
	[ ! -e /etc/uci-defaults/90-omniviewplus-clients ] || fail "the uci-defaults script did not run"
	command -v nlbw >/dev/null 2>&1 || fail "nlbwmon was not installed as a dependency"
	config_private "the installation"
	wait_env OVP_CLIENTS false
	uci set omniviewplus.main.clients=1
	uci commit omniviewplus
	/etc/init.d/omniviewplus reload
	wait_env OVP_CLIENTS true
	agent_running "with the switch on"
	config_private "turning the switch on"
	echo "clients.sh: installed checks passed"
	;;
removed)
	if uci -q get omniviewplus.main.clients >/dev/null; then
		fail "removing the package must delete the switch"
	fi
	wait_env OVP_CLIENTS false
	agent_running "after the removal"
	config_private "the removal"
	echo "clients.sh: removed checks passed"
	;;
*)
	fail "usage: clients.sh installed|removed"
	;;
esac
