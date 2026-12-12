#!/bin/sh
# Tests the rpcd ucode plugin luci.omniviewplus inside an OpenWrt rootfs
# container (no init system needed), e.g. with the image pinned in
# packaging/openwrt/omniviewplus-agent/test/images.sh:
#
#   docker run --rm -v "$PWD/packaging/openwrt/luci-app-omniviewplus:/app:ro" \
#     openwrt/rootfs:x86_64-v24.10.8 sh /app/tests/rpcd/run.sh
#
# The container is thrown away afterwards, so the test writes to the real
# status file path and installs a fake /usr/bin/ovp-agent.
set -eu

APP=/app
PLUGIN=$APP/root/usr/share/rpcd/ucode/luci.omniviewplus.uc
STATUS=/var/run/ovp-agent/status.json
STATE=/etc/omniviewplus/state.json

fail() {
  printf 'rpcd-test: FAIL: %s\n' "$*" >&2
  exit 1
}

# The official rootfs images ship ucode and its fs module; install them
# only on an image without them.
if ! command -v ucode >/dev/null 2>&1 || [ ! -e /usr/lib/ucode/fs.so ]; then
  mkdir -p /var/lock
  if command -v apk >/dev/null 2>&1; then
    apk update >/dev/null && apk add ucode ucode-mod-fs >/dev/null
  else
    opkg update >/dev/null && opkg install ucode ucode-mod-fs >/dev/null
  fi
fi

# call METHOD: prints the reply as JSON on one line.
call() {
  ucode "$APP/tests/rpcd/call.uc" "$PLUGIN" "$1" | tr -d '\n'
}

# squeeze METHOD: prints the reply with all whitespace removed, for replies
# whose strings hold no blanks.
squeeze() {
  call "$1" | tr -d ' \t'
}

# call_within SECONDS METHOD: like call, but fails when the plugin has not
# answered after SECONDS (busybox here has no timeout command).
call_within() {
  call "$2" > /tmp/call.out &
  cpid=$!
  i=0
  while kill -0 "$cpid" 2>/dev/null; do
    i=$((i + 1))
    [ "$i" -le "$1" ] || fail "$2 did not answer within $1 s"
    sleep 1
  done
  cat /tmp/call.out
}

# field JSON PATH
field() {
  printf '%s' "$1" | jsonfilter -e "@.$2" 2>/dev/null || true
}

ucode -c -o /dev/null "$PLUGIN" || fail "ucode -c reports a syntax error"
echo "ok   ucode -c"

mkdir -p /var/run/ovp-agent /tmp/fake
rm -f "$STATUS"
rm -rf /etc/omniviewplus
got=$(squeeze status)
[ "$got" = '{"running":false,"enrolled":false}' ] || fail "no status file: got $got"
echo "ok   status without a status file"

# A process whose /proc/<pid>/comm is "ovp-agent": a script of that name.
printf '#!/bin/sh\nsleep 120\n' > /tmp/fake/ovp-agent
chmod 755 /tmp/fake/ovp-agent
/tmp/fake/ovp-agent &
pid=$!
sleep 1
[ "$(cat "/proc/$pid/comm")" = ovp-agent ] || fail "the fake agent's comm is $(cat "/proc/$pid/comm")"

cat > "$STATUS" <<EOF
{"version": "0.5.0", "pid": $pid, "connected": true, "device_id": 12,
 "hub": "https://mon.example.com", "last_error": "<b>dial-tcp:timeout</b>", "last_report_at": 1790000000,
 "updated_at": 1790000005, "extra": "ignored"}
EOF
got=$(call status)
[ "$(field "$got" running)" = true ] || fail "running agent: $got"
[ "$(field "$got" connected)" = true ] || fail "connected: $got"
[ "$(field "$got" device_id)" = 12 ] || fail "device_id: $got"
[ "$(field "$got" version)" = 0.5.0 ] || fail "version: $got"
[ "$(field "$got" hub)" = https://mon.example.com ] || fail "hub: $got"
[ "$(field "$got" pid)" = "$pid" ] || fail "pid: $got"
[ "$(field "$got" last_error)" = '<b>dial-tcp:timeout</b>' ] || fail "last_error: $got"
[ "$(field "$got" last_report_at)" = 1790000000 ] || fail "last_report_at: $got"
[ "$(field "$got" updated_at)" = 1790000005 ] || fail "updated_at: $got"
[ -z "$(field "$got" extra)" ] || fail "unknown keys are passed on: $got"
[ "$(field "$got" enrolled)" = false ] || fail "enrolled without a state file: $got"
echo "ok   status of a running agent"

# A pid that now belongs to another program (pid reuse) is not the agent.
cat > "$STATUS" <<EOF
{"version": "0.5.0", "pid": $$, "connected": true, "device_id": 12}
EOF
got=$(call status)
[ "$(field "$got" running)" = false ] || fail "another process reported as the agent: $got"
[ "$(field "$got" connected)" = false ] || fail "another process reported as connected: $got"
echo "ok   status when the pid belongs to another program"

# Wrong types become 0 / "" / false.
cat > "$STATUS" <<EOF
{"version": 5, "pid": "$pid", "connected": "yes", "device_id": "12", "hub": [], "last_error": {}}
EOF
got=$(squeeze status)
[ "$got" = '{"running":false,"connected":false,"pid":0,"device_id":0,"version":"","hub":"","last_error":"","last_report_at":0,"updated_at":0,"enrolled":false}' ] ||
  fail "wrong types: $got"
echo "ok   status with wrong types"

kill "$pid"
wait "$pid" 2>/dev/null || true
cat > "$STATUS" <<EOF
{"version": "0.5.0", "pid": $pid, "connected": true, "device_id": 12}
EOF
got=$(call status)
[ "$(field "$got" running)" = false ] || fail "stopped agent reported as running: $got"
[ "$(field "$got" connected)" = false ] || fail "stopped agent reported as connected: $got"
echo "ok   status of a stopped agent with a stale file"

printf 'not json' > "$STATUS"
got=$(call status)
[ "$(field "$got" running)" = false ] || fail "invalid file: $got"
[ "$(field "$got" last_error)" = 'unreadable status file' ] || fail "invalid file: $got"
printf '[1,2]' > "$STATUS"
got=$(call status)
[ "$(field "$got" last_error)" = 'unreadable status file' ] || fail "JSON array: $got"
echo "ok   status with an unreadable file"

# Only a regular file is read: not a symlink (even to a valid status file),
# not a directory, not a FIFO (reading it would block rpcd), and not a file
# larger than the agent ever writes.
printf '{"version":"0.5.0","pid":1,"connected":true}' > /tmp/fake/status.json
for kind in symlink directory fifo oversized; do
  rm -rf "$STATUS"
  case $kind in
  symlink) ln -s /tmp/fake/status.json "$STATUS" ;;
  directory) mkdir "$STATUS" ;;
  fifo) mkfifo "$STATUS" ;;
  oversized)
    { printf '{"version":"0.5.0","pad":"'; head -c 70000 /dev/zero | tr '\0' x; printf '"}'; } > "$STATUS"
    ;;
  esac
  got=$(call_within 5 status)
  [ "$(field "$got" running)" = false ] || fail "$kind: $got"
  [ "$(field "$got" last_error)" = 'unreadable status file' ] || fail "$kind: $got"
  [ -z "$(field "$got" version)" ] || fail "$kind was read: $got"
  echo "ok   status refuses: $kind"
done
rm -rf "$STATUS"

# enrolled mirrors the init script's [ -s state.json ] without following a
# symlink, and never returns anything from the file.
enrolled_is() {
  got=$(call_within 5 status)
  [ "$(field "$got" enrolled)" = "$1" ] || fail "$2: enrolled in $got, want $1"
  case $got in
  *ovp_dev_SECRET*) fail "$2: the state file leaked: $got" ;;
  esac
  echo "ok   enrolled=$1 for $2"
}
mkdir -p /etc/omniviewplus
: > "$STATE"
enrolled_is false "an empty state file"
printf '{"device_id":12,"token":"ovp_dev_SECRETstate"}' > "$STATE"
enrolled_is true "a non-empty state file"
cp "$STATE" /tmp/fake/state.json
rm -f "$STATE"
ln -s /tmp/fake/state.json "$STATE"
enrolled_is false "a symlinked state file"
rm -f "$STATE"
mkdir "$STATE"
enrolled_is false "a state directory"
rm -rf "$STATE"
mkfifo "$STATE"
enrolled_is false "a state FIFO"
rm -f "$STATE"
printf '{"device_id":12,"token":"ovp_dev_SECRETstate"}' > "$STATE"
printf 'not json' > "$STATUS"
enrolled_is true "an unreadable status file"
rm -f "$STATUS"
enrolled_is true "no status file"
rm -rf /etc/omniviewplus

rm -f /usr/bin/ovp-agent
got=$(squeeze version)
[ "$got" = '{"version":""}' ] || fail "no agent binary: $got"
printf '#!/bin/sh\necho "ovp-agent 0.5.0 (commit abc1234, built 2027-01-15)"\necho "OmniViewPlus"\necho "Contact: tsix2019@gmail.com"\n' > /usr/bin/ovp-agent
chmod 755 /usr/bin/ovp-agent
got=$(squeeze version)
[ "$got" = '{"version":"0.5.0"}' ] || fail "version: $got"
# The version method passes no arguments and takes nothing from the request.
# shellcheck disable=SC2016 # $# and $1 belong to the fake agent
printf '#!/bin/sh\n[ "$#" = 1 ] && [ "$1" = version ] || exit 3\necho "ovp-agent 0.5.0-rc.1 (commit abc1234, built 2027-01-15)"\n' > /usr/bin/ovp-agent
got=$(squeeze version)
[ "$got" = '{"version":"0.5.0-rc.1"}' ] || fail "arguments of ovp-agent: $got"
# Output that is not a version line gives "".
printf '#!/bin/sh\necho "<script>alert(1)</script>"\n' > /usr/bin/ovp-agent
got=$(squeeze version)
[ "$got" = '{"version":""}' ] || fail "unexpected output: $got"
echo "ok   version"

echo "rpcd-test: PASS"
