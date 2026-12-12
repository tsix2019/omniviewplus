#!/bin/sh
# Runs inside an openwrt/rootfs container whose PID 1 is procd
# (docker run ... /sbin/init), started by sdk_test.sh. Installs the
# omniviewplus-agent package, checks its files, runs the procd service
# against an unreachable hub, checks that the token shows up nowhere but in
# the root-only credentials file, and removes the package again.
# Needs the OpenWrt package feeds (downloads.openwrt.org) for ca-bundle.
#
# Usage: sh rootfs_check.sh PACKAGE_FILE VERSION BINARY_SHA256
# shellcheck shell=dash
set -u
pkg=$1
version=$2
want_sha=$3

# A token as the hub issues it: prefix plus 43 base64url characters.
token=ovp_dev_AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-_abcde
creds=/var/run/ovp-agent/credentials.yaml
status=/var/run/ovp-agent/status.json
fails=0

ok() { echo "ok    $*"; }
bad() {
	echo "FAIL  $*"
	fails=$((fails + 1))
}
info() { echo "info  $*"; }
check() { # check DESCRIPTION COMMAND...
	_d=$1
	shift
	if "$@" >/dev/null 2>&1; then ok "$_d"; else bad "$_d"; fi
}
# shellcheck disable=SC2012 # BusyBox may lack stat; ls -l is everywhere
mode_of() { ls -ld "$1" 2>/dev/null | cut -c1-10; }
is() { # is DESCRIPTION GOT WANT
	if [ "$2" = "$3" ]; then ok "$1"; else bad "$1: got '$2', want '$3'"; fi
}
# wait_for SECONDS COMMAND... polls COMMAND once a second.
wait_for() {
	_n=$1
	shift
	while [ "$_n" -gt 0 ]; do
		"$@" >/dev/null 2>&1 && return 0
		sleep 1
		_n=$((_n - 1))
	done
	return 1
}
service_json() { ubus call service list '{"name":"omniviewplus"}' 2>/dev/null; }
running() { service_json | grep -q '"running": true'; }
not_running() { ! running; }
no_token_in() { # no_token_in DESCRIPTION TEXT
	case "$2" in
	*"$token"*) bad "token visible in $1" ;;
	*) ok "token not in $1" ;;
	esac
}

if command -v apk >/dev/null 2>&1; then
	pm=apk
	install_pkg() { apk add --allow-untrusted "$1"; }
	remove_pkg() { apk del omniviewplus-agent; }
	apk update >/dev/null 2>&1 || bad "apk update"
else
	pm=opkg
	install_pkg() { opkg install "$1"; }
	remove_pkg() { opkg remove omniviewplus-agent; }
	mkdir -p /var/lock
	opkg update >/dev/null 2>&1 || bad "opkg update"
fi
info "package manager $pm, package $(basename "$pkg")"
wait_for 30 ubus list service || bad "procd/ubus not up"

# ---- install ----
if install_pkg "$pkg" >/tmp/install.log 2>&1; then ok "install"; else
	bad "install"
	cat /tmp/install.log
fi
first=$(/usr/bin/ovp-agent version 2>&1 | head -n 1)
case "$first" in
"ovp-agent $version"*) ok "ovp-agent version: $first" ;;
*) bad "ovp-agent version: $first" ;;
esac
got_sha=$(sha256sum /usr/bin/ovp-agent | cut -d' ' -f1)
is "binary is the release binary, unstripped by the SDK" "$got_sha" "$want_sha"
is "uci enabled" "$(uci -q get omniviewplus.main.enabled)" 0
is "uci probe_write" "$(uci -q get omniviewplus.main.probe_write)" 0
is "uci wan_ping_targets" "$(uci -q get omniviewplus.main.wan_ping_targets)" 223.5.5.5,1.1.1.1
m=$(mode_of /etc/config/omniviewplus)
is "/etc/config/omniviewplus mode" "$m" "-rw-------"
check "/etc/omniviewplus is a directory" test -d /etc/omniviewplus
check "/etc/init.d/omniviewplus is executable" test -x /etc/init.d/omniviewplus
is "install-type marker" "$(cat /usr/share/ovp-agent/install-type 2>/dev/null)" package
if grep -qxF /etc/omniviewplus/ /lib/upgrade/keep.d/omniviewplus-agent 2>/dev/null; then
	ok "keep.d lists /etc/omniviewplus/"
else
	bad "keep.d lacks /etc/omniviewplus/"
fi
info "keep.d: $(tr '\n' ' ' </lib/upgrade/keep.d/omniviewplus-agent 2>/dev/null)"
for f in /usr/lib/opkg/info/omniviewplus-agent.conffiles /lib/apk/packages/omniviewplus-agent.conffiles \
	/lib/apk/packages/omniviewplus-agent.conffiles_static; do
	[ -e "$f" ] && info "$f: $(tr '\n' ' ' <"$f")"
done
check "the package enabled its service" /etc/init.d/omniviewplus enabled
check "no instance while enabled=0" not_running

# ---- commands from a login shell (no OVP_INSTALL_TYPE) ----
out=$(env -u OVP_INSTALL_TYPE /usr/bin/ovp-agent uninstall 2>&1)
rc=$?
case "$rc:$out" in
1:*"installed by a package manager"*) ok "ovp-agent uninstall refuses" ;;
*) bad "ovp-agent uninstall: exit $rc: $out" ;;
esac
check "binary still there after the refused uninstall" test -x /usr/bin/ovp-agent
out=$(env -u OVP_INSTALL_TYPE /usr/bin/ovp-agent install --hub http://127.0.0.1:9 --token "$token" 2>&1)
rc=$?
case "$rc:$out" in
1:*"installed by a package manager"*) ok "ovp-agent install refuses" ;;
*) bad "ovp-agent install: exit $rc: $out" ;;
esac
no_token_in "the refused install's output" "$out"

# ---- the service ----
uci set omniviewplus.main.enabled=1
uci set omniviewplus.main.hub=http://127.0.0.1:9
uci set omniviewplus.main.token="$token"
uci set omniviewplus.main.name='Test router'
uci commit omniviewplus
/etc/init.d/omniviewplus restart
if wait_for 15 running; then ok "service running"; else
	bad "service not running"
	logread 2>/dev/null | tail -n 20
fi
svc=$(service_json)
no_token_in "ubus call service list" "$svc"
case "$svc" in
*'"OVP_INSTALL_TYPE": "package"'*) ok "env OVP_INSTALL_TYPE=package" ;;
*) bad "env lacks OVP_INSTALL_TYPE=package" ;;
esac
case "$svc" in
*"\"--config\","*"\"$creds\""*) ok "command passes --config $creds" ;;
*) bad "command lacks --config $creds" ;;
esac
m=$(mode_of "$creds")
is "$creds mode" "$m" "-rw-------"
check "$creds holds the token" grep -qxF "token: '$token'" "$creds"
no_token_in "ps" "$(ps w 2>/dev/null)"
pid=$(pidof ovp-agent)
if [ -n "$pid" ]; then
	no_token_in "the agent's environment" "$(tr '\0' '\n' <"/proc/$pid/environ")"
else
	bad "no ovp-agent process"
fi
if wait_for 20 test -s "$status"; then
	ok "status file written"
	st=$(cat "$status")
	info "status: $st"
	no_token_in "the status file" "$st"
	case "$st" in
	*'"connected":false'* | *'"connected": false'*) ok "status connected=false (no hub)" ;;
	*) bad "status file without connected=false" ;;
	esac
else
	bad "no status file"
fi
sleep 2
no_token_in "logread" "$(logread 2>/dev/null)"
info "agent log: $(logread 2>/dev/null | grep -m 1 'ovp-agent' | cut -c1-200)"

# ---- a hub address with user info is refused (P3-r) ----
uci set omniviewplus.main.hub=http://user:s3cret@127.0.0.1:9
uci commit omniviewplus
/etc/init.d/omniviewplus restart
check "no instance for a hub with user info" wait_for 10 not_running
check "user-info refusal logged" sh -c "logread | grep -q 'not starting: option hub must not contain a user name or password'"
no_token_in "logread (token)" "$(logread 2>/dev/null)"
case "$(logread 2>/dev/null)$(service_json)" in
*s3cret*) bad "hub password visible in logread or ubus" ;;
*) ok "hub password not in logread or ubus" ;;
esac
uci set omniviewplus.main.hub=http://127.0.0.1:9
uci commit omniviewplus

# ---- a configuration error does not restart the agent for good ----
# The agent exits 2 on an invalid log level; procd stops restarting it at
# the 6th exit in a row (respawn 3600 5 5).
uci set omniviewplus.main.log_level=loud
uci commit omniviewplus
/etc/init.d/omniviewplus restart
if wait_for 90 sh -c "logread | grep -q 'omniviewplus.*crash loop'"; then
	ok "procd stopped restarting the failing agent: $(logread | grep -m 1 'omniviewplus.*crash loop' | cut -c1-160)"
	sleep 7
	check "no instance after the crash loop" not_running
else
	bad "procd still restarts the failing agent after 90 s"
fi
uci set omniviewplus.main.log_level=info
uci commit omniviewplus
/etc/init.d/omniviewplus restart
check "running again after the configuration was fixed" wait_for 15 running

# ---- the earlier script install still enabled or running (P3-b) ----
cat >/etc/init.d/ovp-agent <<'EOF2'
#!/bin/sh /etc/rc.common
USE_PROCD=1
START=95
STOP=10
start_service() {
	procd_open_instance
	procd_set_param command /bin/sleep 3600
	procd_close_instance
}
EOF2
chmod 755 /etc/init.d/ovp-agent
refusal='not starting: the script install /etc/init.d/ovp-agent is still enabled or running; copy its state.json and machine-id to /etc/omniviewplus, then run: /etc/init.d/ovp-agent stop; /etc/init.d/ovp-agent disable; /etc/init.d/omniviewplus start'
/etc/init.d/ovp-agent enable
/etc/init.d/ovp-agent start
/etc/init.d/omniviewplus restart
check "no instance while the script install is enabled" wait_for 10 not_running
check "refusal logged" sh -c "logread | grep -qF '$refusal'"
check "credentials file removed on refusal" test ! -e "$creds"
/etc/init.d/ovp-agent disable
/etc/init.d/omniviewplus restart
check "no instance while the script install is disabled but running" wait_for 10 not_running
n=$(logread | grep -cF "$refusal")
if [ "$n" -ge 2 ]; then ok "refusal logged for enabled and for running"; else bad "refusal logged $n times, want 2 or more"; fi
/etc/init.d/ovp-agent stop
rm -f /etc/init.d/ovp-agent
/etc/init.d/omniviewplus start
check "running again after the script install was stopped and disabled" wait_for 15 running

# ---- disable and stop ----
uci set omniviewplus.main.enabled=0
uci commit omniviewplus
/etc/init.d/omniviewplus reload
check "no instance after enabled=0 and reload" wait_for 10 not_running
check "credentials file removed after enabled=0" test ! -e "$creds"
uci set omniviewplus.main.enabled=1
uci commit omniviewplus
/etc/init.d/omniviewplus restart
wait_for 15 running || bad "service not running again"
/etc/init.d/omniviewplus stop
check "credentials file removed by stop" test ! -e "$creds"

# ---- remove; the state directory stays (P3-c) ----
echo '{"device_id":12}' >/etc/omniviewplus/state.json
if remove_pkg >/tmp/remove.log 2>&1; then ok "remove"; else
	bad "remove"
	cat /tmp/remove.log
fi
check "binary removed" test ! -e /usr/bin/ovp-agent
check "init script removed" test ! -e /etc/init.d/omniviewplus
check "marker removed" test ! -e /usr/share/ovp-agent/install-type
check "state.json kept" test -s /etc/omniviewplus/state.json
info "after remove: /etc/config/omniviewplus $([ -e /etc/config/omniviewplus ] && echo kept || echo removed); /etc/config: $(echo /etc/config/omniviewplus*)"

# ---- install over an unowned /usr/bin/ovp-agent (the script install's binary) ----
printf '#!/bin/sh\necho old\n' >/usr/bin/ovp-agent
chmod 755 /usr/bin/ovp-agent
if install_pkg "$pkg" >/tmp/clash.log 2>&1; then
	info "install over an unowned /usr/bin/ovp-agent: succeeded, binary now: $(/usr/bin/ovp-agent version 2>&1 | head -n 1)"
else
	info "install over an unowned /usr/bin/ovp-agent: failed: $(tail -n 3 /tmp/clash.log | tr '\n' ' ')"
fi

echo "--"
if [ "$fails" -eq 0 ]; then
	echo "PASS: rootfs_check ($pm)"
else
	echo "$fails failure(s) ($pm)"
	exit 1
fi
