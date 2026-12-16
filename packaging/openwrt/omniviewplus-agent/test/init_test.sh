#!/bin/sh
# Offline tests of files/omniviewplus.init. procd and the UCI helpers are
# stubbed, start_service, stop_service and service_triggers run, and the
# recorded procd calls are compared with phase 3 spec 3.1 and the p3-01
# corrections: tokens go to a root-only file, never into procd's env (C1).
# Needs a POSIX shell with ls -l; run it on Linux (CI) or in an OpenWrt
# container.
# Usage: sh packaging/openwrt/omniviewplus-agent/test/init_test.sh
# shellcheck shell=dash source-path=SCRIPTDIR
set -u
here=$(cd "$(dirname "$0")" && pwd)
init="$here/../files/omniviewplus.init"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fails=0
tc=""

# ---- stubs for /lib/functions.sh and /lib/functions/procd.sh ----
# UCI options live in files under $tmp/uci, one per option, so that no stub
# needs eval to pass values around.
uci() { # uci OPTION VALUE
	printf '%s' "$2" >"$tmp/uci/$1"
}
setvar() { # setvar NAME VALUE without eval: export assigns VALUE as plain data
	export "$1=$2"
}
config_load() { :; }
config_get() { # config_get VAR SECTION OPTION [DEFAULT]
	if [ -s "$tmp/uci/$3" ]; then
		setvar "$1" "$(cat "$tmp/uci/$3")"
	else
		setvar "$1" "${4-}"
	fi
}
config_get_bool() {
	_b=
	config_get _b "$2" "$3" "${4-}"
	case "$_b" in
	1 | on | true | yes | enabled) setvar "$1" 1 ;;
	*) setvar "$1" 0 ;;
	esac
}
procd_open_instance() { echo "open" >>"$tmp/log"; }
procd_close_instance() { echo "close" >>"$tmp/log"; }
procd_set_param() {
	_k=$1
	shift
	for _a in "$@"; do printf 'set %s %s\n' "$_k" "$_a" >>"$tmp/log"; done
}
procd_append_param() { procd_set_param "$@"; }
procd_add_reload_trigger() { echo "trigger $*" >>"$tmp/log"; }
logger() { echo "logger $*" >>"$tmp/log"; }
# ubus_out and ubus_rc are what "ubus call service list" prints and returns.
ubus() {
	echo "ubus $*" >>"$tmp/log"
	printf '%s\n' "$ubus_out"
	return "$ubus_rc"
}
ubus_out='{ }'
ubus_rc=0

fail() {
	echo "FAIL [$tc]: $1"
	fails=$((fails + 1))
}
has() { grep -qxF -- "$1" "$tmp/log" || fail "missing line: $1"; }
hasnt() { if grep -qF -- "$1" "$tmp/log"; then fail "unexpected: $1"; fi; }
secret_has() { grep -qxF -- "$1" "$SECRETS_FILE" 2>/dev/null || fail "secrets file lacks: $1"; }
reset() {
	rm -rf "${tmp:?}/uci" "${tmp:?}/state" "${tmp:?}/run"
	mkdir -p "$tmp/uci"
	: >"$tmp/log"
	legacy_enabled=1 # exit codes of the legacy stub: 1 = disabled
	legacy_running=1 # 1 = not running
}

# shellcheck source=../files/omniviewplus.init
. "$init"

tc="constants"
[ "$USE_PROCD" = 1 ] || fail "USE_PROCD=$USE_PROCD"
[ "$START" = 95 ] || fail "START=$START"
[ "$PROG" = /usr/bin/ovp-agent ] || fail "PROG=$PROG"
[ "$STATE_DIR" = /etc/omniviewplus ] || fail "STATE_DIR=$STATE_DIR"
[ "$STATUS_FILE" = /var/run/ovp-agent/status.json ] || fail "STATUS_FILE=$STATUS_FILE"
[ "$SECRETS_FILE" = /var/run/ovp-agent/credentials.yaml ] || fail "SECRETS_FILE=$SECRETS_FILE"
[ "$LEGACY_INIT" = /etc/init.d/ovp-agent ] || fail "LEGACY_INIT=$LEGACY_INIT"
[ "$NO_EXPORT" = 1 ] || fail "NO_EXPORT=$NO_EXPORT"
# The remaining cases must not touch the real /etc or /var.
STATE_DIR="$tmp/state"
RUN_DIR="$tmp/run"
SECRETS_FILE="$tmp/run/credentials.yaml"
LEGACY_INIT="$tmp/legacy-init"
cat >"$LEGACY_INIT" <<EOF
#!/bin/sh
case "\$1" in
enabled) exit \$(cat "$tmp/legacy-enabled") ;;
running) exit \$(cat "$tmp/legacy-running") ;;
esac
exit 2
EOF
chmod +x "$LEGACY_INIT"
start() {
	echo "$legacy_enabled" >"$tmp/legacy-enabled"
	echo "$legacy_running" >"$tmp/legacy-running"
	start_service
}

tc="disabled"
reset
uci hub https://mon.example.com
uci token ovp_dev_x
start
hasnt "open"
[ ! -e "$SECRETS_FILE" ] || fail "secrets file written while disabled"

tc="no hub"
reset
uci enabled 1
uci token ovp_dev_x
start
hasnt "open"
has "logger -t omniviewplus not starting: option hub is empty"

tc="no credentials"
reset
uci enabled 1
uci hub https://mon.example.com
start
hasnt "open"
has "logger -t omniviewplus not starting: set option token or enroll_token"

tc="script install still enabled"
reset
uci enabled 1
uci hub https://mon.example.com
uci token ovp_dev_x
legacy_enabled=0
start
hasnt "open"
legacy_msg="logger -t omniviewplus not starting: the script install $LEGACY_INIT is still enabled or running; run install.sh again to move it to this package, or by hand: copy its state.json (if any) and machine-id to $STATE_DIR, set option token to the token: line of /etc/ovp-agent/config.yaml if it has one, then run: $LEGACY_INIT stop; $LEGACY_INIT disable; /etc/init.d/omniviewplus start"
has "$legacy_msg"
[ ! -e "$SECRETS_FILE" ] || fail "secrets file written for a refused start"

tc="script install disabled but still running"
reset
uci enabled 1
uci hub https://mon.example.com
uci token ovp_dev_x
legacy_running=0
start
hasnt "open"
has "$legacy_msg"

tc="hub with user info"
for hub in https://user:s3cret@mon.example.com https://s3cret@mon.example.com; do
	reset
	uci enabled 1
	uci hub "$hub"
	uci token ovp_dev_x
	start
	hasnt "open"
	has "logger -t omniviewplus not starting: option hub must not contain a user name or password"
	hasnt "s3cret"
	[ ! -e "$SECRETS_FILE" ] || fail "secrets file written for a refused start"
done

tc="hub without scheme"
reset
uci enabled 1
uci hub mon.example.com
uci token ovp_dev_x
start
hasnt "open"
has "logger -t omniviewplus not starting: option hub must start with http:// or https://"

tc="symlinked run directory"
reset
mkdir -p "$tmp/elsewhere"
ln -s "$tmp/elsewhere" "$RUN_DIR"
uci enabled 1
uci hub https://mon.example.com
uci token ovp_dev_x
start
hasnt "open"
has "logger -t omniviewplus not starting: cannot write $SECRETS_FILE"
[ -z "$(ls -A "$tmp/elsewhere")" ] || fail "a file was written through the symlink"
rm -f "$RUN_DIR"

tc="device token"
reset
uci enabled 1
uci hub https://mon.example.com
uci token ovp_dev_x
uci name "Living room router"
start
for line in "open" "set command /usr/bin/ovp-agent" "set command run" "set command --config" \
	"set command $SECRETS_FILE" \
	"set env OVP_INSTALL_TYPE=package" "set env OVP_STATE_DIR=$STATE_DIR" \
	"set env OVP_STATUS_FILE=/var/run/ovp-agent/status.json" "set env OVP_HUB=https://mon.example.com" \
	"set env OVP_NAME=Living room router" \
	"set env OVP_COLLECTORS=all" "set env OVP_PROBE_ALLOW=local" "set env OVP_LOG_LEVEL=info" \
	"set file /etc/config/omniviewplus" "set respawn 3600" "set respawn 5" \
	"set stdout 1" "set stderr 1" "close"; do
	has "$line"
done
hasnt "ovp_dev_x"
hasnt "OVP_TOKEN"
hasnt "OVP_ENROLL_TOKEN"
hasnt "OVP_CA_FILE"
hasnt "OVP_GITHUB_MIRROR"
hasnt "OVP_WAN_PING_TARGETS"
hasnt "OVP_PROBE_WRITE"
hasnt "set respawn 0" # retry 0 would restart a failing agent every 5 s for good
[ "$(grep -c '^set respawn 5$' "$tmp/log")" = 2 ] || fail "respawn is not 3600 5 5"
secret_has "token: 'ovp_dev_x'"
if grep -q enroll_token "$SECRETS_FILE"; then fail "enroll_token written without a value"; fi
# shellcheck disable=SC2012 # BusyBox may lack stat; ls -l is everywhere
mode=$(ls -l "$SECRETS_FILE" | cut -c1-10)
[ "$mode" = "-rw-------" ] || fail "secrets file mode $mode, want -rw-------"

tc="enrollment token only"
reset
uci enabled on
uci hub https://mon.example.com
uci enroll_token ovp_enr_y
start
has "open"
hasnt "ovp_enr_y"
secret_has "enroll_token: 'ovp_enr_y'"
if grep -q '^token:' "$SECRETS_FILE"; then fail "token written without a value"; fi

tc="token rewritten with a looser old file"
uci token ovp_dev_z
chmod 644 "$SECRETS_FILE"
start
secret_has "token: 'ovp_dev_z'"
# shellcheck disable=SC2012 # BusyBox may lack stat; ls -l is everywhere
mode=$(ls -l "$SECRETS_FILE" | cut -c1-10)
[ "$mode" = "-rw-------" ] || fail "secrets file mode $mode after a rewrite"
[ "$(ls -A "$RUN_DIR")" = credentials.yaml ] || fail "temporary files left: $(ls -A "$RUN_DIR")"

tc="saved device token only"
reset
mkdir -p "$STATE_DIR"
echo '{"device_id":12}' >"$STATE_DIR/state.json"
uci enabled 1
uci hub https://mon.example.com
start
has "open"
has "set command $SECRETS_FILE"
if grep -q 'token:' "$SECRETS_FILE"; then fail "a token line without a UCI token"; fi

tc="script install present but disabled"
reset
uci enabled 1
uci hub https://mon.example.com
uci token ovp_dev_x
legacy_enabled=1
start
has "open"

tc="malformed token"
reset
uci enabled 1
uci hub https://mon.example.com
uci token "ovp_dev_x' injected: 'y"
start
hasnt "open"
has "logger -t omniviewplus not starting: option token is not a token issued by the hub"
hasnt "injected"
[ ! -e "$SECRETS_FILE" ] || fail "secrets file written for a malformed token"

tc="malformed enrollment token"
reset
uci enabled 1
uci hub https://mon.example.com
uci enroll_token "ovp_enr_y
token: z"
start
hasnt "open"
has "logger -t omniviewplus not starting: option enroll_token is not a token issued by the hub"

tc="every option"
reset
uci enabled 1
uci hub https://mon.example.com
uci token ovp_dev_x
uci collectors all,-diskio
uci probe_allow none
uci probe_write 1
uci ca_file /etc/ssl/private-ca.pem
uci github_mirror https://mirror.example.com/
uci wan_ping_targets 223.5.5.5,1.1.1.1
uci log_level debug
start
for line in "set env OVP_COLLECTORS=all,-diskio" "set env OVP_PROBE_ALLOW=none" \
	"set env OVP_PROBE_WRITE=true" \
	"set env OVP_CA_FILE=/etc/ssl/private-ca.pem" "set env OVP_GITHUB_MIRROR=https://mirror.example.com/" \
	"set env OVP_WAN_PING_TARGETS=223.5.5.5,1.1.1.1" "set env OVP_LOG_LEVEL=debug"; do
	has "$line"
done

tc="shell metacharacters stay data"
reset
uci enabled 1
uci hub https://mon.example.com
uci token ovp_dev_x
# shellcheck disable=SC2016 # the expansions must reach the init script unexpanded
evil='a $(touch '"$tmp"'/pwned) `touch '"$tmp"'/pwned` "q" '"'s'"'; touch '"$tmp"'/pwned *'
uci name "$evil"
uci collectors "$evil"
start
has "set env OVP_NAME=$evil"
has "set env OVP_COLLECTORS=$evil"
[ ! -e "$tmp/pwned" ] || fail "a UCI value was run as a command"

tc="disabling removes the secrets file"
uci enabled 0
start
[ ! -e "$SECRETS_FILE" ] || fail "secrets file left after the service was disabled"

tc="stop removes the secrets file"
uci enabled 1
start
[ -e "$SECRETS_FILE" ] || fail "no secrets file after start"
stop_service
[ ! -e "$SECRETS_FILE" ] || fail "secrets file left after stop"

# stop_service replaces rc.common's procd_kill by a no-op, only when procd
# does not know the service (which would print "Command failed: ubus call
# service delete"). procd_kill is a stub that logs, as rc.common's is
# defined after the init script is sourced.
kill_calls() {
	procd_kill() { echo "kill" >>"$tmp/log"; }
	stop_service
	procd_kill
}
tc="stop: service unknown to procd, no procd_kill"
reset
uci enabled 1
ubus_out='{ }'
ubus_rc=0
kill_calls
has "ubus call service list {\"name\":\"omniviewplus\"}"
hasnt "kill"

tc="stop: service registered, procd_kill runs"
reset
ubus_out='{ "omniviewplus": { "instances": { } } }'
kill_calls
has "kill"

tc="stop: ubus fails, procd_kill runs and reports"
reset
ubus_out=''
ubus_rc=1
kill_calls
has "kill"
ubus_out='{ }'
ubus_rc=0

# Per-client traffic (omniviewplus-agent-clients): OVP_CLIENTS is always
# passed, true only when the option is a UCI true value.
tc="clients off unless the option says so"
reset
uci enabled 1
uci hub https://mon.example.com
uci token ovp_dev_x
start
has "set env OVP_CLIENTS=false"
hasnt "OVP_CLIENTS=true"

tc="clients option present but off"
reset
uci enabled 1
uci hub https://mon.example.com
uci token ovp_dev_x
uci clients 0
start
has "set env OVP_CLIENTS=false"
hasnt "OVP_CLIENTS=true"

tc="clients on"
for v in 1 on true yes; do
	reset
	uci enabled 1
	uci hub https://mon.example.com
	uci token ovp_dev_x
	uci clients "$v"
	start
	has "set env OVP_CLIENTS=true"
	hasnt "OVP_CLIENTS=false"
	[ "$(grep -c 'OVP_CLIENTS' "$tmp/log")" = 1 ] || fail "OVP_CLIENTS not passed exactly once for $v"
done

tc="clients value is only ever true or false"
reset
uci enabled 1
uci hub https://mon.example.com
uci token ovp_dev_x
# shellcheck disable=SC2016 # the expansions must reach the init script unexpanded
uci clients '1 $(touch '"$tmp"'/pwned); OVP_TOKEN=x'
start
has "set env OVP_CLIENTS=false"
hasnt "OVP_CLIENTS=true"
hasnt "OVP_TOKEN"
[ ! -e "$tmp/pwned" ] || fail "a UCI value was run as a command"

tc="clients on but the service disabled"
reset
uci hub https://mon.example.com
uci token ovp_dev_x
uci clients 1
start
hasnt "open"
hasnt "OVP_CLIENTS"

tc="triggers"
reset
service_triggers
has "trigger omniviewplus"

if [ "$fails" -eq 0 ]; then
	echo "PASS: omniviewplus.init"
else
	echo "$fails failure(s)"
	exit 1
fi
