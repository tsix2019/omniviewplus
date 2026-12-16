#!/bin/sh
# End-to-end test of the OpenWrt packages in an official OpenWrt rootfs
# container. Boots /sbin/init (procd, ubus, rpcd), installs through
# hub/installer/install.sh from a local copy of the feed, checks that the
# agent connects to a real hub and that the LuCI backend answers over ubus,
# then checks that install.sh --uninstall --purge leaves nothing behind.
#
# Usage: rootfs-test.sh SERIES VERSION FEED_ROOT HUB_BIN
#   SERIES     24.10 or 25.12; the x86_64 line of packaging/openwrt/targets.txt
#              names the SDK release, and with it the rootfs image (pinned by
#              digest in omniviewplus-agent/test/images.sh)
#   VERSION    version of the packages in the feed, e.g. 0.5.0
#   FEED_ROOT  directory containing openwrt/ (an unpacked openwrt-feed.tar.gz,
#              see scripts/assemble-feed.sh) with the x86_64 packages of
#              omniviewplus-agent, luci-app-omniviewplus,
#              luci-i18n-omniviewplus-zh-cn and omniviewplus-agent-clients
#   HUB_BIN    ovp-hub binary for this machine (go build -tags nowebui
#              ./hub/cmd/ovp-hub is enough)
# Environment:
#   OVP_TEST_FEED_USIGN_SHA256, OVP_TEST_FEED_APK_SHA256
#              SHA-256 of FEED_ROOT/openwrt/omniviewplus-usign.pub and
#              omniviewplus-apk.pem when the feed is signed with throwaway
#              keys; passed to install.sh, which then trusts that key instead
#              of its pinned one (signatures are still checked). Unset for a
#              feed signed with the real keys.
#   OVP_TEST_HUB_ADDR
#              IPv4 address of this machine at which the container reaches
#              the hub, e.g. when this script itself runs in a container
#              (default on Linux: the address of docker's default bridge)
#
# The feed is served inside the container by uhttpd on 127.0.0.1, so
# install.sh runs with its test hook OVP_TEST_FEED_HTTP=1. The hub runs on
# this machine and the router reaches it as hub.test. The hub listens only
# on the one address the container uses (docker's bridge address on Linux,
# 127.0.0.1 with Docker Desktop), on a random free port, with an
# administrator password made for this run and never printed. The container
# name has this script's process id in it, so runs for 24.10 and 25.12 can
# go in parallel.
#
# Needs docker with privileged containers, curl, jq and network access to the
# official OpenWrt package feeds (the packages' dependencies and
# luci-i18n-base-zh-cn). Runs on Linux x86_64 (CI) and under Git Bash with
# Docker Desktop.
# shellcheck shell=dash source-path=SCRIPTDIR
# The single-quoted commands run inside the container and expand there.
# shellcheck disable=SC2016
set -eu

if [ $# -ne 4 ]; then
  echo "usage: rootfs-test.sh SERIES VERSION FEED_ROOT HUB_BIN" >&2
  exit 2
fi
SERIES=$1
VERSION=$2
FEED_ROOT=$(cd "$3" 2>/dev/null && pwd) || {
  echo "rootfs-test: FAIL: FEED_ROOT $3 is not a directory" >&2
  exit 2
}
HUB_BIN=$(cd "$(dirname "$4")" && pwd)/$(basename "$4")
HERE=$(cd "$(dirname "$0")/.." && pwd)
REPO=$(cd "$HERE/../.." && pwd)
FEED_PORT=18080
FEED_URL="http://127.0.0.1:$FEED_PORT/openwrt"
NAME="ovp-rootfs-test-$(printf '%s' "$SERIES" | tr . -)-$$"
# Made for this run, only handed to jq and the hub's setup call.
PASSWORD=$(od -An -N24 -tx1 /dev/urandom | tr -d ' \n')
DEVICE=rootfs-test
# Every path docker gets is a container path or comes from hostpath, so
# Git Bash must not rewrite arguments that start with a slash.
MSYS_NO_PATHCONV=1
export MSYS_NO_PATHCONV
WORK=$(mktemp -d)
HUB_PID=''
ENROLL=''

fail() {
  printf 'rootfs-test: FAIL: %s\n' "$*" >&2
  exit 1
}
step() { printf '\n== %s\n' "$*"; }
ok() { printf 'ok    %s\n' "$*"; }
in_box() { docker exec "$NAME" sh -c "$1"; }
# Under Git Bash, Windows programs (docker's -v, a Windows ovp-hub) need
# E:/... paths.
hostpath() {
  if command -v cygpath >/dev/null 2>&1; then cygpath -m "$1"; else printf '%s\n' "$1"; fi
}

cleanup() {
  status=$?
  if [ "$status" -ne 0 ]; then
    echo "--- hub log (last 100 lines)"
    tail -n 100 "$WORK/hub.log" 2>/dev/null || true
    echo "--- router log (last 150 lines)"
    docker exec "$NAME" logread 2>/dev/null | tail -n 150 || true
    echo "--- container output (last 30 lines)"
    docker logs "$NAME" 2>&1 | tail -n 30 || true
  fi
  docker rm -f "$NAME" >/dev/null 2>&1 || true
  if [ -n "$HUB_PID" ]; then
    kill "$HUB_PID" 2>/dev/null || true
    wait "$HUB_PID" 2>/dev/null || true
  fi
  rm -rf "$WORK"
  exit "$status"
}
trap cleanup EXIT
trap 'exit 1' INT TERM

# wait_for SECONDS WHAT COMMAND... runs COMMAND once a second until it
# succeeds. COMMAND returns 99 when what it waits on is gone for good (the
# container or the hub died, docker exec itself failed): that fails the test
# at once, with a message.
wait_for() {
  limit=$1
  what=$2
  shift 2
  i=0
  until "$@" >/dev/null 2>&1; do
    [ "$?" -ne 99 ] || fail "while waiting for $what: the container or process is gone, or docker exec failed"
    i=$((i + 1))
    [ "$i" -lt "$limit" ] || fail "timed out after $limit s waiting for $what"
    sleep 1
  done
}

# The hub's CSRF rule: JSON body plus a same-origin Origin header.
api_post() {
  curl -fsS -X POST -b "$COOKIES" -c "$COOKIES" \
    -H 'Content-Type: application/json' -H "Origin: http://$HUB_HOST:$HUB_PORT" \
    --data-binary "$2" "http://$HUB_HOST:$HUB_PORT$1"
}
api_get() {
  curl -fsS -b "$COOKIES" "http://$HUB_HOST:$HUB_PORT$1"
}

# hub_up: our own hub process is alive and answers; 99 when it has died (a
# busy port, a failed bind), so that another listener on the port cannot
# stand in for it.
hub_up() {
  kill -0 "$HUB_PID" 2>/dev/null || return 99
  curl -fsS -m 2 "http://$HUB_HOST:$HUB_PORT/healthz"
}
# box_up COMMAND...: COMMAND in the container; 99 when the container is not
# running any more.
box_up() {
  [ "$(docker inspect -f '{{.State.Running}}' "$NAME" 2>/dev/null)" = true ] || return 99
  docker exec "$NAME" "$@"
}
# box_exit COMMAND: runs the shell command in the container, output dropped,
# and returns its exit status; 99 when docker exec itself failed, so that a
# dead container does not read as "the command failed".
box_exit() {
  r=$(docker exec "$NAME" sh -c "$1 >/dev/null 2>&1; echo \$?") || return 99
  case "$r" in '' | *[!0-9]*) return 99 ;; esac
  [ "$r" -ne 99 ] || r=98
  return "$r"
}
# agent_gone: ovp-agent is not running (pidof exits 1); anything but 0 and 1
# is an error.
agent_gone() {
  box_exit 'pidof ovp-agent' && return 1
  case $? in 1) return 0 ;; *) return 99 ;; esac
}
# ubus_object_gone: "ubus list" does not show luci.omniviewplus.
ubus_object_gone() {
  objs=$(docker exec "$NAME" ubus list) || return 99
  case "$objs" in *luci.omniviewplus*) return 1 ;; esac
  return 0
}

# no_token WHERE TEXT
no_token() {
  case "$2" in
    *"$ENROLL"*) fail "the enrollment token shows in $1" ;;
  esac
}

# What install.sh and the packages may touch, listed so that the state after
# --uninstall --purge can be compared with the state before the install:
# every file name under /etc, /lib, /usr and /www, and the contents of the
# files that hold package feeds and keys.
snapshot() {
  in_box 'find /etc /lib /usr /www -xdev | sort
    for f in /etc/sysupgrade.conf /etc/opkg.conf /etc/opkg/customfeeds.conf \
      /etc/apk/repositories /etc/apk/repositories.d/*; do
      [ -f "$f" ] || continue
      echo "--- $f"
      cat "$f"
    done'
}

for tool in docker curl jq; do
  command -v "$tool" >/dev/null 2>&1 || fail "$tool is not installed"
done
case "$SERIES" in
  24.10) PM=opkg ;;
  25.12) PM=apk ;;
  *) fail "SERIES must be 24.10 or 25.12" ;;
esac
case "$VERSION" in
  *[!0-9.]* | .* | *. | *..* | *.*.*.*) fail "VERSION is not MAJOR.MINOR.PATCH" ;;
  *.*.*) ;;
  *) fail "VERSION is not MAJOR.MINOR.PATCH" ;;
esac
for v in OVP_TEST_FEED_USIGN_SHA256 OVP_TEST_FEED_APK_SHA256; do
  eval "val=\${$v:-}"
  # shellcheck disable=SC2154 # val is set by the eval above
  case "$val" in
    '') ;;
    *[!0-9a-f]*) fail "$v must be 64 lowercase hex digits" ;;
    *) [ "${#val}" -eq 64 ] || fail "$v must be 64 lowercase hex digits" ;;
  esac
done
HUB_ADDR=${OVP_TEST_HUB_ADDR:-host-gateway}
case "$HUB_ADDR" in
  '' | *[!0-9A-Za-z.:-]*) fail "OVP_TEST_HUB_ADDR must be an IP address or host-gateway" ;;
esac
# The hub listens on one address: the one the container reaches it at. Docker
# Engine on Linux sends host-gateway to the bridge's address; Docker Desktop
# forwards it to this machine's loopback.
case "$(uname -s)" in
  Linux)
    if [ "$HUB_ADDR" = host-gateway ]; then
      HUB_ADDR=$(docker network inspect bridge -f '{{(index .IPAM.Config 0).Gateway}}' 2>/dev/null) || HUB_ADDR=''
    fi
    case "$HUB_ADDR" in
      '' | *[!0-9.]*) fail "cannot tell an IPv4 address of this machine that the container reaches; set OVP_TEST_HUB_ADDR" ;;
    esac
    HUB_HOST=$HUB_ADDR
    ;;
  *) HUB_HOST=127.0.0.1 ;;
esac
[ -x "$HUB_BIN" ] || fail "$HUB_BIN is not an executable file"
SDK=$(awk -v s="$SERIES" '$1 == s && $3 == "x86_64" { print $2 }' "$HERE/targets.txt")
[ -n "$SDK" ] || fail "no x86_64 line for $SERIES in targets.txt"
# images.sh is checked on its own; shellcheck without -x cannot follow it.
# shellcheck source=../omniviewplus-agent/test/images.sh disable=SC1091
. "$HERE/omniviewplus-agent/test/images.sh"
IMAGE=$(rootfs_image "$SDK")
[ -d "$FEED_ROOT/openwrt/$SERIES/x86_64" ] || fail "$FEED_ROOT has no openwrt/$SERIES/x86_64"
for f in omniviewplus-agent luci-app-omniviewplus luci-i18n-omniviewplus-zh-cn omniviewplus-agent-clients; do
  ls "$FEED_ROOT/openwrt/$SERIES/x86_64/$f"[-_]* >/dev/null 2>&1 || fail "the feed has no $f package for $SERIES x86_64"
done

step "start the hub"
COOKIES=$(hostpath "$WORK/cookies")
mkdir "$WORK/hub"
# A random port; if the hub cannot bind it (it exits at once), another one.
attempt=0
while :; do
  attempt=$((attempt + 1))
  HUB_PORT=$((20000 + $(od -An -N2 -tu2 /dev/urandom | tr -d ' ') % 12000))
  HUB_URL="http://hub.test:$HUB_PORT"
  listen="$HUB_HOST:$HUB_PORT"
  OVP_LISTEN=$listen OVP_DATA_DIR=$(hostpath "$WORK/hub") OVP_UPDATE_CHECK=false OVP_BACKUP_INTERVAL=0 \
    OVP_LOG_LEVEL=debug "$HUB_BIN" serve >"$WORK/hub.log" 2>&1 &
  HUB_PID=$!
  sleep 1
  i=0
  while :; do
    rc=0
    hub_up >/dev/null 2>&1 || rc=$?
    [ "$rc" -ne 0 ] || break 2
    if [ "$rc" -eq 99 ]; then
      wait "$HUB_PID" 2>/dev/null || true
      HUB_PID=''
      [ "$attempt" -lt 5 ] || fail "the hub did not start on $listen (see the hub log)"
      continue 2
    fi
    i=$((i + 1))
    [ "$i" -lt 30 ] || fail "timed out after 30 s waiting for the hub"
    sleep 1
  done
done
# The one-time setup code the hub writes while no administrator exists.
wait_for 10 "the setup code" test -s "$WORK/hub/setup-code"
code=$(tr -d ' \r\n' <"$WORK/hub/setup-code")
api_post /api/v1/setup "$(jq -nc --arg u admin --arg p "$PASSWORD" --arg c "$code" \
  '{username: $u, password: $p, setup_code: $c}')" >/dev/null
api_post /api/v1/auth/login "$(jq -nc --arg u admin --arg p "$PASSWORD" '{username: $u, password: $p}')" >/dev/null
ENROLL=$(api_post /api/v1/enroll-tokens "$(jq -nc --arg n "$DEVICE" '{name: $n}')" | jq -r .token)
case "$ENROLL" in
  ovp_enr_*) ok "hub on $listen, administrator created, enrollment token issued" ;;
  *) fail "no enrollment token from the hub" ;;
esac

step "boot $IMAGE"
docker rm -f "$NAME" >/dev/null 2>&1 || true
# Docker provides the container's network, and nothing in OpenWrt may change
# it: the network and firewall services lose their rc.d links, and
# pi_preinit_no_failsafe=y keeps preinit from setting eth0 up for failsafe
# and then flushing its address and taking it down (preinit_ip_deconfig).
docker run -d --name "$NAME" --privileged --add-host "hub.test:$HUB_ADDR" \
  -v "$(hostpath "$FEED_ROOT/openwrt"):/srv/ovp-feed/openwrt:ro" \
  -v "$(hostpath "$REPO/hub/installer/install.sh"):/srv/ovp-install.sh:ro" \
  --entrypoint /bin/sh "$IMAGE" -c \
  'rm -f /etc/rc.d/S*network /etc/rc.d/K*network /etc/rc.d/S*firewall /etc/rc.d/K*firewall
  if ! grep -q "^pi_preinit_no_failsafe=" /lib/preinit/00_preinit.conf; then
    echo "rootfs-test: this image'"'"'s /lib/preinit/00_preinit.conf has no pi_preinit_no_failsafe line" >&2
    exit 1
  fi
  sed -i "s/^pi_preinit_no_failsafe=.*/pi_preinit_no_failsafe=y/" /lib/preinit/00_preinit.conf
  exec /sbin/init' \
  >/dev/null
wait_for 60 "procd and ubus" box_up ubus call system board
wait_for 30 "rpcd" box_up ubus list session
wait_for 30 "the hub from inside the router" box_up uclient-fetch -q -O /dev/null "$HUB_URL/healthz"
in_box "uhttpd -p 127.0.0.1:$FEED_PORT -h /srv/ovp-feed"
wait_for 15 "the feed server" box_up uclient-fetch -q -O /dev/null "$FEED_URL/$SERIES/x86_64/"
ok "$(in_box '. /etc/openwrt_release; echo "$DISTRIB_DESCRIPTION"'), procd, ubus and rpcd running"

step "LuCI and its Chinese translation"
# The image has LuCI. With LuCI's own zh-cn translation installed, install.sh
# also installs luci-i18n-omniviewplus-zh-cn.
in_box '[ -d /www/luci-static/resources ]' || fail "the image has no LuCI"
if [ "$PM" = apk ]; then
  in_box 'apk update >/dev/null && apk add luci-i18n-base-zh-cn >/dev/null'
else
  in_box 'mkdir -p /var/lock && opkg update >/dev/null && opkg install luci-i18n-base-zh-cn >/dev/null'
fi
in_box '[ -f /usr/lib/lua/luci/i18n/base.zh-cn.lmo ]' || fail "luci-i18n-base-zh-cn did not install base.zh-cn.lmo"
ok "luci-i18n-base-zh-cn installed"
before=$(snapshot) || fail "could not take the snapshot before the install"

step "install with install.sh from the feed"
set -- -e OVP_TEST_FEED_HTTP=1 -e OVP_ENROLL_TOKEN
[ -z "${OVP_TEST_FEED_USIGN_SHA256:-}" ] || set -- "$@" -e OVP_TEST_FEED_USIGN_SHA256
[ -z "${OVP_TEST_FEED_APK_SHA256:-}" ] || set -- "$@" -e OVP_TEST_FEED_APK_SHA256
# The token goes through the environment, so it is in no argv on either side.
if ! OVP_ENROLL_TOKEN=$ENROLL docker exec "$@" "$NAME" sh /srv/ovp-install.sh \
  --hub "$HUB_URL" --name "$DEVICE" --feed-url "$FEED_URL" >"$WORK/install.log" 2>&1; then
  cat "$WORK/install.log"
  fail "install.sh failed"
fi
cat "$WORK/install.log"
no_token "the output of install.sh" "$(cat "$WORK/install.log")"
if grep -q 'installing the plain binary' "$WORK/install.log"; then
  fail "install.sh installed the plain binary, not the packages"
fi

step "packages, configuration and service"
# installed_version PACKAGE prints the installed version, or nothing. opkg's
# status file is read directly: "opkg list-installed" fails while anything
# else holds opkg's lock (seen right after install.sh). A removed package
# whose changed conffile stayed can keep an entry there, but not with a
# Status that ends in " installed".
installed_version() {
  if [ "$PM" = apk ]; then
    iv=$(in_box "apk list -I $1") || return 1
    printf '%s\n' "$iv" | sed -n "s/^$1-\([0-9][^ ]*\) .*\[installed\]\$/\1/p"
  else
    in_box "awk -v p=$1 '
      /^Package: / { n = \$2; v = \"\"; st = \"\" }
      /^Version: / { v = \$2 }
      /^Status: / { st = \$0 }
      /^\$/ { if (n == p && st ~ / installed\$/) print v; n = \"\" }
      END { if (n == p && st ~ / installed\$/) print v }' /usr/lib/opkg/status"
  fi
}
for p in omniviewplus-agent luci-app-omniviewplus luci-i18n-omniviewplus-zh-cn; do
  got=$(installed_version "$p") || fail "could not read the state of $p in the container"
  case "$p:$got" in
    *:) fail "$p is not installed" ;;
    # luci.mk gives the translation package PKG_PO_VERSION, which the LuCI
    # Makefile sets to the release version, with no -rN.
    luci-i18n-*:"$VERSION") ;;
    luci-i18n-*) fail "$p $got is installed, want $VERSION" ;;
    *:"$VERSION"-r*) ;;
    *) fail "$p $got is installed, want $VERSION" ;;
  esac
  ok "$p $got installed"
done
[ "$(in_box 'uci -q get omniviewplus.main.enabled')" = 1 ] || fail "omniviewplus.main.enabled is not 1"
[ "$(in_box 'uci -q get omniviewplus.main.hub')" = "$HUB_URL" ] || fail "omniviewplus.main.hub is not $HUB_URL"
[ "$(in_box 'uci -q get omniviewplus.main.name')" = "$DEVICE" ] || fail "omniviewplus.main.name is not $DEVICE"
mode=$(in_box 'ls -l /etc/config/omniviewplus' | cut -c1-10)
[ "$mode" = '-rw-------' ] || fail "/etc/config/omniviewplus has mode $mode, want -rw-------"
ok "UCI omniviewplus: enabled=1, hub, name; /etc/config/omniviewplus is 0600"
in_box '/etc/init.d/omniviewplus enabled' || fail "the omniviewplus service is not enabled"
wait_for 30 "procd to run the omniviewplus instance" docker exec "$NAME" sh -c \
  'ubus call service list "{\"name\":\"omniviewplus\"}" | grep -q "\"running\": true"'
wait_for 30 "the ovp-agent process" docker exec "$NAME" pidof ovp-agent
ok "the service is enabled and procd runs ovp-agent (pid $(in_box 'pidof ovp-agent'))"

step "the status file reports a connection"
wait_for 60 "connected=true in /var/run/ovp-agent/status.json" docker exec "$NAME" sh -c \
  '[ "$(jsonfilter -i /var/run/ovp-agent/status.json -e @.connected)" = true ]'
sf=$(in_box 'cat /var/run/ovp-agent/status.json')
printf '%s\n' "$sf"
[ "$(printf '%s' "$sf" | jq -r .connected)" = true ] || fail "status file: connected is not true"
DEVICE_ID=$(printf '%s' "$sf" | jq -r .device_id)
printf '%s' "$sf" | jq -e '.device_id > 0' >/dev/null || fail "status file: device_id is not positive"
[ "$(printf '%s' "$sf" | jq -r .version)" = "$VERSION" ] || fail "status file: version is not $VERSION"
[ "$(printf '%s' "$sf" | jq -r .hub)" = "$HUB_URL" ] || fail "status file: hub is not $HUB_URL"
no_token "the status file" "$sf"
out=$(in_box 'ps w') || fail "ps w failed in the container"
no_token "ps" "$out"
out=$(in_box 'ubus call service list') || fail "ubus call service list failed in the container"
no_token "ubus call service list" "$out"
ok "status file: connected=true, device_id=$DEVICE_ID, version $VERSION; the token is not in it, in ps or in procd's service list"

step "ubus call luci.omniviewplus"
in_box 'ubus -v list luci.omniviewplus'
st=$(in_box 'ubus call luci.omniviewplus status')
printf '%s\n' "$st"
[ "$(printf '%s' "$st" | jq -r .running)" = true ] || fail "status: running is not true"
[ "$(printf '%s' "$st" | jq -r .connected)" = true ] || fail "status: connected is not true"
[ "$(printf '%s' "$st" | jq -r .device_id)" = "$DEVICE_ID" ] || fail "status: device_id is not $DEVICE_ID"
[ "$(printf '%s' "$st" | jq -r .version)" = "$VERSION" ] || fail "status: version is not $VERSION"
[ "$(printf '%s' "$st" | jq -r .hub)" = "$HUB_URL" ] || fail "status: hub is not $HUB_URL"
[ "$(printf '%s' "$st" | jq -r .pid)" = "$(in_box 'pidof ovp-agent')" ] || fail "status: pid is not the agent's"
[ "$(printf '%s' "$st" | jq -r .last_error)" = '' ] || fail "status: last_error is not empty"
[ "$(printf '%s' "$st" | jq -r .enrolled)" = true ] || fail "status: enrolled is not true"
no_token "ubus call luci.omniviewplus status" "$st"
v=$(in_box 'ubus call luci.omniviewplus version' | jq -r .version)
[ "$v" = "$VERSION" ] || fail "version: got $v, want $VERSION"
ok "status: running, connected, device_id, version, hub, pid, enrolled; version: $v"

step "the hub knows the device"
wait_for 30 "the hub to show device $DEVICE_ID online" sh -c \
  "curl -fsS -b '$COOKIES' http://$HUB_HOST:$HUB_PORT/api/v1/devices/$DEVICE_ID | jq -e '.device.online' >/dev/null"
dev=$(api_get "/api/v1/devices/$DEVICE_ID")
[ "$(printf '%s' "$dev" | jq -r .device.name)" = "$DEVICE" ] || fail "the hub names device $DEVICE_ID $(printf '%s' "$dev" | jq -r .device.name), want $DEVICE"
[ "$(printf '%s' "$dev" | jq -r .device.agent_version)" = "$VERSION" ] || fail "the hub has agent version $(printf '%s' "$dev" | jq -r .device.agent_version), want $VERSION"
[ "$(printf '%s' "$dev" | jq -r .device.install_type)" = package ] || fail "the hub has install type $(printf '%s' "$dev" | jq -r .device.install_type), want package"
ok "device $DEVICE_ID: $(printf '%s' "$dev" | jq -c '.device | {name, online, agent_version, install_type, os, arch, platform}')"

# The optional package comes from the local feed install.sh set up, nlbwmon
# and its dependencies from the official feeds. Only the packages and the
# agent's environment are checked: nlbwmon counting real traffic needs a
# router (not verified here). Its removal takes nlbwmon and the other
# dependencies it brought along with it, so that the snapshot comparison
# after the uninstall still holds.
step "optional per-client traffic package"
nlbwmon_before=$(installed_version nlbwmon) || fail "could not read the state of nlbwmon in the container"
if [ "$PM" = apk ]; then
  in_box 'apk update >/dev/null && apk add omniviewplus-agent-clients >/dev/null' || fail "could not install omniviewplus-agent-clients"
else
  in_box 'mkdir -p /var/lock && opkg update >/dev/null && opkg install omniviewplus-agent-clients >/dev/null' || fail "could not install omniviewplus-agent-clients"
fi
got=$(installed_version omniviewplus-agent-clients) || fail "could not read the state of omniviewplus-agent-clients in the container"
case "$got" in
  "$VERSION"-r*) ok "omniviewplus-agent-clients $got installed, nlbwmon $(installed_version nlbwmon)" ;;
  *) fail "omniviewplus-agent-clients '$got' is installed, want $VERSION" ;;
esac
# The script goes in on standard input: procd mounts a tmpfs over /tmp, which
# hides anything "docker cp" puts there.
docker exec -i "$NAME" sh -s installed <"$HERE/tests/clients.sh" || fail "per-client traffic checks after installation"
if [ "$PM" = apk ]; then
  in_box 'apk del omniviewplus-agent-clients >/dev/null' || fail "could not remove omniviewplus-agent-clients"
else
  in_box 'opkg remove --autoremove omniviewplus-agent-clients >/dev/null' || fail "could not remove omniviewplus-agent-clients"
  # opkg removes a package's files but not its directories: the empty one
  # nlbwmon leaves goes too (rmdir, so only when empty), as install.sh does
  # for its own.
  [ -n "$nlbwmon_before" ] || in_box 'rmdir /usr/share/nlbwmon 2>/dev/null || :'
fi
docker exec -i "$NAME" sh -s removed <"$HERE/tests/clients.sh" || fail "per-client traffic checks after removal"
[ -z "$(installed_version omniviewplus-agent-clients)" ] || fail "omniviewplus-agent-clients is still installed"
[ "$(installed_version nlbwmon)" = "$nlbwmon_before" ] || fail "removing omniviewplus-agent-clients left nlbwmon $(installed_version nlbwmon)"
ok "the switch came with the package and went with it, and OVP_CLIENTS followed it; nlbwmon is as before"

step "uninstall with --purge"
if ! in_box 'sh /srv/ovp-install.sh --uninstall --purge' >"$WORK/uninstall.log" 2>&1; then
  cat "$WORK/uninstall.log"
  fail "install.sh --uninstall --purge failed"
fi
cat "$WORK/uninstall.log"
wait_for 15 "ovp-agent to stop" agent_gone
wait_for 15 "the ubus object to go away" ubus_object_gone
svc=$(in_box 'ubus call service list') || fail "ubus call service list failed after the uninstall"
case "$svc" in
  *'"omniviewplus"'*) fail "procd still has the omniviewplus service" ;;
esac
for p in omniviewplus-agent luci-app-omniviewplus luci-i18n-omniviewplus-zh-cn; do
  got=$(installed_version "$p") || fail "could not read the state of $p in the container"
  [ -z "$got" ] || fail "$p is still installed"
done
for f in /usr/bin/ovp-agent /usr/share/ovp-agent /etc/init.d/omniviewplus /etc/config/omniviewplus \
  /etc/omniviewplus /etc/ovp-agent /var/run/ovp-agent /www/luci-static/resources/view/omniviewplus \
  /www/luci-static/resources/omniviewplus /usr/share/luci/menu.d/luci-app-omniviewplus.json \
  /usr/share/rpcd/acl.d/luci-app-omniviewplus.json /usr/share/rpcd/ucode/luci.omniviewplus.uc \
  /usr/lib/lua/luci/i18n/omniviewplus.zh-cn.lmo /etc/apk/keys/omniviewplus.pem \
  /etc/apk/repositories.d/omniviewplus.list; do
  in_box "[ ! -e $f ] && [ ! -L $f ]" || fail "$f is still there after --uninstall --purge"
done
rcd=$(in_box 'ls /etc/rc.d') || fail "could not list /etc/rc.d"
case "$rcd" in
  *omniviewplus*) fail "the service is still enabled in /etc/rc.d" ;;
esac
after=$(snapshot) || fail "could not take the snapshot after the uninstall"
if [ "$before" != "$after" ]; then
  printf '%s\n' "$before" >"$WORK/before"
  printf '%s\n' "$after" >"$WORK/after"
  diff "$WORK/before" "$WORK/after" || true
  fail "files, package feeds or keys differ from before the install (diff above: < before, > after)"
fi
ok "packages, service, files, UCI, state, feed lines, keys and sysupgrade lines are gone; /etc, /lib, /usr and /www are as before the install"

echo "rootfs-test: PASS ($SERIES)"
