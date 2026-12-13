#!/bin/sh
# Starts and stops the OmniViewPlus agent on QNAP QTS and QuTS hero. QTS runs
# this script (QPKG_SERVICE_PROGRAM) as root with start, stop or restart, so
# the agent runs as root. The package only places the binary and the settings
# file. The agent is started with OVP_INSTALL_TYPE=package, so it reports new
# versions instead of replacing itself. QTS does not restart the agent if it
# exits.
CONF=/etc/config/qpkg.conf
QPKG_NAME=OmniViewPlusAgent
# The two OVP_TEST_* variables exist only for packaging/nas/qnap_test.go.
GETCFG="${OVP_TEST_GETCFG:-/sbin/getcfg}"
WEB_LINK_DIR="${OVP_TEST_WEB_LINK_DIR:-/home/httpd/cgi-bin/qpkg}"
QPKG_ROOT=$("$GETCFG" "$QPKG_NAME" Install_Path -f "$CONF")
BIN="$QPKG_ROOT/ovp-agent"
CONFIG="$QPKG_ROOT/config.yaml"
PID_FILE="$QPKG_ROOT/ovp-agent.pid"
LOG_FILE="$QPKG_ROOT/ovp-agent.log"
LOG_MAX_KB=1024
export QNAP_QPKG="$QPKG_NAME"

case "$QPKG_ROOT" in
  /?*) ;;
  *)
    echo "$QPKG_NAME: no Install_Path in $CONF" >&2
    exit 1
    ;;
esac

# agent_pid prints the agent's process ID and succeeds when the pid file
# names a live process running this package's binary. A stale or edited pid
# file is never acted on: "kill -TERM -1" as root would end every process,
# and a reused ID may belong to another program. An exited agent that has
# not been reaped has an empty command line.
agent_pid() {
  [ -f "$PID_FILE" ] || return 1
  pid=$(cat "$PID_FILE" 2>/dev/null) || return 1
  case "$pid" in
    '' | *[!0-9]*) return 1 ;;
  esac
  cmdline=$(tr '\000' ' ' 2>/dev/null <"/proc/$pid/cmdline") || return 1
  case "$cmdline" in
    *"$BIN run "*) printf '%s\n' "$pid" ;;
    *) return 1 ;;
  esac
}

# link_help_page publishes web/ (the page App Center's "Open" shows) through
# the QTS system web server. Only web/ is linked, never the directory that
# holds config.yaml. /home/httpd is rebuilt at boot, so every start links it
# again.
link_help_page() {
  mkdir -p "$WEB_LINK_DIR"
  ln -sfn "$QPKG_ROOT/web" "$WEB_LINK_DIR/$QPKG_NAME"
}

# say MESSAGE prints MESSAGE and appends it to the log.
say() {
  printf '%s: %s\n' "$QPKG_NAME" "$1" | tee -a "$LOG_FILE"
}

start() {
  enabled=$("$GETCFG" "$QPKG_NAME" Enable -u -d FALSE -f "$CONF")
  if [ "$enabled" != TRUE ]; then
    echo "$QPKG_NAME is disabled."
    return 1
  fi
  umask 027
  link_help_page
  if agent_pid >/dev/null; then
    return 0
  fi
  if [ ! -f "$CONFIG" ]; then
    say "$CONFIG is missing; reinstall the app."
    return 1
  fi
  # The placeholder line of config.yaml.example: the app is installed but
  # not set up yet. Succeed, so that App Center offers "Open" for the help
  # page. This compares the line literally; the agent parses the file.
  if grep -q '^hub: ""' "$CONFIG"; then
    say "set hub and a token in $CONFIG, then restart the app."
    return 0
  fi
  # A user name or password in the address would end up in logs and the
  # process environment; the agent signs in with its token (decision P3-r).
  # The value is not repeated.
  if grep -Eq '^[[:space:]]*hub:.*@' "$CONFIG"; then
    say "hub in $CONFIG must not contain a user name or password; the agent signs in with its token."
    return 1
  fi
  [ -d "$QPKG_ROOT/state" ] || mkdir -m 700 "$QPKG_ROOT/state"
  if [ -f "$LOG_FILE" ] && [ "$(du -k "$LOG_FILE" | cut -f1)" -gt "$LOG_MAX_KB" ]; then
    mv -f "$LOG_FILE" "$LOG_FILE.1"
  fi
  # The token stays in config.yaml (0600); only its path is on the command
  # line.
  OVP_INSTALL_TYPE=package OVP_STATE_DIR="$QPKG_ROOT/state" \
    nohup "$BIN" run --config "$CONFIG" >>"$LOG_FILE" 2>&1 </dev/null &
  echo $! >"$PID_FILE"
  sleep 2
  if ! agent_pid >/dev/null; then
    rm -f "$PID_FILE"
    echo "$QPKG_NAME: the agent stopped right after starting; see $LOG_FILE" >&2
    return 1
  fi
}

stop() {
  if ! pid=$(agent_pid); then
    rm -f "$PID_FILE"
    return 0
  fi
  kill -TERM "$pid" 2>/dev/null
  i=0
  while agent_pid >/dev/null && [ "$i" -lt 10 ]; do
    sleep 1
    i=$((i + 1))
  done
  if agent_pid >/dev/null; then
    kill -KILL "$pid" 2>/dev/null || true
  fi
  rm -f "$PID_FILE"
}

case "${1:-}" in
  start) start ;;
  stop) stop ;;
  restart)
    stop
    start
    ;;
  remove) ;;
  *)
    echo "Usage: $0 {start|stop|restart|remove}"
    exit 1
    ;;
esac
