#!/bin/sh
# Installs the agent as an rc.d service on FreeBSD, checks that daemon(8)
# runs it as the service user and restarts it, then removes it again.
# Run as root inside the FreeBSD CI virtual machine:
#   sh scripts/freebsd-service-check.sh /path/to/ovp-agent
# Not verified on a real FreeBSD machine yet (docs/verification/p5-freebsd.md).
set -eu

bin=$1
fail() {
	echo "freebsd-service-check: $*" >&2
	exit 1
}

# wait_for SECONDS COMMAND...: retries COMMAND once a second.
wait_for() {
	n=$1
	shift
	i=0
	until "$@" >/dev/null 2>&1; do
		i=$((i + 1))
		[ "$i" -le "$n" ] || return 1
		sleep 1
	done
}

agent_pid() { pgrep -U ovp-agent -f '/opt/ovp-agent/ovp-agent run'; }

# The hub address is unreachable on purpose: the agent keeps retrying,
# which is enough to check the service itself. The token is a dummy.
OVP_TOKEN=ovp_dummy_token_for_the_service_check "$bin" install --hub http://127.0.0.1:9

[ -x /usr/local/etc/rc.d/ovp_agent ] || fail "the rc.d script is missing"
[ "$(sysrc -n ovp_agent_enable)" = YES ] || fail "ovp_agent_enable is not set in rc.conf"
[ "$(readlink /usr/local/bin/ovp-agent)" = /opt/ovp-agent/ovp-agent ] || fail "the /usr/local/bin symlink is missing"
[ "$(stat -f %Su /opt/ovp-agent/ovp-agent)" = ovp-agent ] || fail "the binary is not owned by ovp-agent"
[ "$(stat -f %Sg /usr/local/etc/ovp-agent/config.yaml)" = ovp-agent ] || fail "the config file is not readable by the service group"
[ "$(stat -f %Su /var/db/ovp-agent)" = ovp-agent ] || fail "the state directory is not owned by ovp-agent"
service ovp_agent status || fail "rc.subr does not see the service running"
wait_for 20 agent_pid || fail "no agent process runs as ovp-agent"

# daemon(8) must restart the agent: the self-upgrade exits and relies on it.
old=$(agent_pid)
kill "$old"
restarted() {
	new=$(agent_pid) && [ -n "$new" ] && [ "$new" != "$old" ]
}
wait_for 30 restarted || fail "daemon(8) did not restart the agent"

"$bin" uninstall
[ ! -e /usr/local/etc/rc.d/ovp_agent ] || fail "uninstall left the rc.d script"
[ ! -e /opt/ovp-agent ] || fail "uninstall left /opt/ovp-agent"
if pgrep -f '/opt/ovp-agent/ovp-agent run' >/dev/null; then
	fail "the agent still runs after uninstall"
fi
echo "freebsd-service-check: OK"
