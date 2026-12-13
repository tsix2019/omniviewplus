#!/usr/bin/env bash
# Throwaway hub for the Maestro smoke flow (phase 4, Task 13).
#
# Builds ovp-hub (-tags nowebui) and ovp-agent, starts the hub on
# 127.0.0.1:$OVP_E2E_PORT (default 4399) from a scratch directory, creates an
# administrator, creates the device "maestro-device" and starts an agent for
# it, then waits until the overview shows the device online. An Android
# emulator reaches the host's loopback as 10.0.2.2.
#
#   bash mobile/scripts/e2e-hub.sh <work-dir>                 start, leave running
#   bash mobile/scripts/e2e-hub.sh --stop <work-dir>          stop and delete <work-dir>
#   bash mobile/scripts/e2e-hub.sh --run <work-dir> -- CMD..  start, run CMD, always clean up
#
# <work-dir> must be new or empty and outside the repository. Run from any
# directory; needs go, node, curl and openssl on PATH.
#
# Secrets: the administrator password is random per run and, like the device
# token and the hub's one-time setup code, lives only in files inside
# <work-dir> (mode 600). Nothing secret is printed. The flow's variables are
# written to <work-dir>/maestro.env as KEY=value lines for e2e-android.sh.
# The hub and the agent never contact GitHub (update checks are off).
set -euo pipefail

PORT=${OVP_E2E_PORT:-4399}
HUB="http://127.0.0.1:$PORT"
EMULATOR_HUB="http://10.0.2.2:$PORT"
DEVICE=maestro-device
MARKER=.ovp-e2e
CLEAN=
REPO=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd -P)

die() {
  echo "e2e-hub: $*" >&2
  exit 1
}

usage() {
  sed -n '10,12p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//' >&2
  exit 2
}

# True when process $1 is running the executable $2: a stale pid file must
# never make --stop signal an unrelated process. Unknown means no.
is_ours() {
  local pid=$1 expected=$2 image=
  if [ -e "/proc/$pid/exe" ]; then
    image=$(readlink -f "/proc/$pid/exe" 2>/dev/null || true)
  else
    image=$(ps -p "$pid" -o args= 2>/dev/null || true)
  fi
  case "$image" in
    "$expected" | "$expected "* | "$expected.exe" | "$expected.exe "*) return 0 ;;
  esac
  return 1
}

# Stops the processes recorded in <work-dir>/*.pid, if they are still ours.
stop_processes() {
  local work=$1 name pid
  for name in agent hub; do # the agent first
    [ -f "$work/$name.pid" ] || continue
    pid=$(cat "$work/$name.pid")
    if is_ours "$pid" "$work/ovp-$name" && kill "$pid" 2>/dev/null; then
      for _ in 1 2 3 4 5 6 7 8 9 10; do
        kill -0 "$pid" 2>/dev/null || break
        sleep 0.5
      done
      kill -9 "$pid" 2>/dev/null || true
    fi
    rm -f "$work/$name.pid"
  done
}

# Stops the processes and deletes <work-dir>, but only a directory this script
# made (it holds the marker file).
cleanup() {
  local work=$1
  [ -d "$work" ] || return 0
  [ -f "$work/$MARKER" ] || die "refusing to delete $work: it was not made by e2e-hub.sh"
  stop_processes "$work"
  rm -rf "$work"
}

# EXIT trap: removes what a failed or interrupted start made, keeping the
# original exit status whatever the cleanup does.
on_exit() {
  local rc=$?
  [ -z "$CLEAN" ] || (cleanup "$CLEAN") || true
  exit "$rc"
}

# Resolves <work-dir> to an absolute path and checks it is safe to use.
resolve_work() {
  local dir=$1
  mkdir -p "$dir"
  dir=$(cd "$dir" && pwd -P)
  case "$dir/" in
    "$REPO"/*) die "the work directory must be outside the repository ($REPO)" ;;
  esac
  printf '%s' "$dir"
}

# Reads a JSON document on stdin and prints the top-level string property $1.
json_get() {
  node -e '
    let s = "";
    process.stdin.on("data", (d) => (s += d)).on("end", () => {
      const v = JSON.parse(s)[process.argv[1]];
      process.stdout.write(typeof v === "string" ? v : "");
    });' "$1"
}

# POST <path> <body on stdin>: JSON plus the same-origin Origin header the
# hub's CSRF rule needs. The body (which may hold a secret) never reaches argv.
post() {
  curl -fsS -X POST -b "$WORK/cookies" -c "$WORK/cookies" \
    -H 'Content-Type: application/json' -H "Origin: $HUB" \
    --data-binary @- "$HUB$1"
}

# The hub's log holds its one-time setup code: show it only without those lines.
show_logs() {
  local f
  for f in hub.log agent.log; do
    [ -f "$WORK/$f" ] || continue
    echo "--- $f (lines about the setup code are left out) ---" >&2
    grep -v -i 'setup' "$WORK/$f" | tail -n 30 >&2 || true
  done
}

wait_for() { # <seconds> <description> <command...>
  local limit=$1 what=$2 i=0
  shift 2
  until "$@"; do
    i=$((i + 1))
    if [ "$i" -ge "$limit" ]; then
      show_logs
      die "timed out after $limit s waiting for $what"
    fi
    sleep 1
  done
}

hub_alive() { curl -fsS "$HUB/healthz" >/dev/null 2>&1; }

device_online() {
  curl -fsS -b "$WORK/cookies" "$HUB/api/v1/overview" 2>/dev/null |
    node -e '
      let s = "";
      process.stdin.on("data", (d) => (s += d)).on("end", () => {
        const o = JSON.parse(s);
        const d = o.devices.find((x) => x.name === process.argv[1]);
        process.exit(d && d.status === "online" ? 0 : 1);
      });' "$DEVICE"
}

start() {
  WORK=$(resolve_work "$1")
  # Every check that can refuse comes before anything is claimed, so a refusal
  # never cleans up a directory or a hub that belongs to someone else.
  if [ -n "$(ls -A "$WORK")" ]; then
    die "$WORK is not empty; use a new directory"
  fi
  if hub_alive; then
    die "something already answers on $HUB; stop it or set OVP_E2E_PORT"
  fi
  touch "$WORK/$MARKER"
  CLEAN=$WORK # from here on a failure removes the work directory again

  (cd "$REPO" && go build -tags nowebui -o "$WORK/ovp-hub" ./hub/cmd/ovp-hub &&
    go build -o "$WORK/ovp-agent" ./agent/cmd/ovp-agent)

  # Neither binary may reach GitHub; the agent also must not auto-update.
  export OVP_UPDATE_CHECK=false
  (umask 077 && mkdir -p "$WORK/hub" "$WORK/agent")
  "$WORK/ovp-hub" serve --data-dir "$WORK/hub" --listen "127.0.0.1:$PORT" >"$WORK/hub.log" 2>&1 &
  echo $! >"$WORK/hub.pid"
  wait_for 60 "the hub" hub_alive

  # The one-time setup code the hub writes while no administrator exists.
  wait_for 10 "the setup code" test -s "$WORK/hub/setup-code"
  local password
  password=$(openssl rand -hex 16)
  (umask 077 && : >"$WORK/cookies")
  # The 201 reply of setup also sets the session cookie.
  E2E_USER=admin E2E_PASSWORD=$password E2E_CODE=$(tr -d ' \r\n' <"$WORK/hub/setup-code") \
    node -e 'process.stdout.write(JSON.stringify({username: process.env.E2E_USER, password: process.env.E2E_PASSWORD, setup_code: process.env.E2E_CODE}))' |
    post /api/v1/setup >/dev/null

  local token
  token=$(printf '{"name":"%s"}' "$DEVICE" | post /api/v1/devices | json_get token)
  case "$token" in
    ovp_dev_*) ;;
    *) die "the hub returned no device token" ;;
  esac
  (umask 077 && printf '%s' "$token" >"$WORK/agent/token")

  "$WORK/ovp-agent" run --hub "$HUB" --token-file "$WORK/agent/token" --state-dir "$WORK/agent" \
    --name "$DEVICE" >"$WORK/agent.log" 2>&1 &
  echo $! >"$WORK/agent.pid"
  wait_for 90 "$DEVICE to come online" device_online

  (umask 077 && printf 'HUB_URL=%s\nUSERNAME=admin\nPASSWORD=%s\nDEVICE=%s\n' \
    "$EMULATOR_HUB" "$password" "$DEVICE" >"$WORK/maestro.env")
  echo "e2e hub ready: $DEVICE is online ($HUB; the emulator uses $EMULATOR_HUB)"
  echo "flow variables: $WORK/maestro.env"
}

case "${1:-}" in
  '' | -h | --help) usage ;;
  --stop)
    [ $# -eq 2 ] || usage
    # Never create the directory: a missing one has nothing to stop.
    if [ -d "$2" ]; then
      cleanup "$(resolve_work "$2")"
      echo "e2e hub stopped"
    else
      echo "e2e hub: $2 does not exist, nothing to stop"
    fi
    ;;
  --run)
    if [ "$#" -lt 4 ] || [ "$3" != -- ]; then usage; fi
    WORK=$(resolve_work "$2")
    shift 3
    trap on_exit EXIT
    trap 'exit 130' INT TERM
    start "$WORK"
    # The command gets the work directory to find maestro.env.
    status=0
    OVP_E2E_WORK=$WORK "$@" || status=$?
    exit "$status"
    ;;
  -*) usage ;;
  *)
    [ $# -eq 1 ] || usage
    WORK=$(resolve_work "$1")
    trap on_exit EXIT
    trap 'exit 130' INT TERM
    start "$WORK"
    CLEAN= # success: leave the hub running
    ;;
esac
