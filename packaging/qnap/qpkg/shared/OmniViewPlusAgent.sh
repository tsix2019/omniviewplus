#!/bin/sh
# Starts and stops the OmniViewPlus agent on QNAP QTS and QuTS hero. QTS runs
# this script (QPKG_SERVICE_PROGRAM) as root with start, stop or restart, so
# the agent runs as root. The package only places the binary and the settings
# file. The agent is started with OVP_INSTALL_TYPE=package, so it reports new
# versions instead of replacing itself. QTS does not restart the agent if it
# exits.
#
# The start, stop and pid logic is the same as in the Synology package's
# scripts/start-stop-status. It is kept as two copies on purpose: each
# package installs only its own files, so neither can source the other's
# script (preflight C6). Change both together.
CONF=/etc/config/qpkg.conf
QPKG_NAME=OmniViewPlusAgent
# Fixed values. The installed script has no test hooks, because it runs as
# root; packaging/nas/qnap_test.go runs a copy in which it replaces exactly
# these three lines.
GETCFG=/sbin/getcfg
WEB_LINK_DIR=/home/httpd/cgi-bin/qpkg
ROOT_UID=0

QPKG_ROOT=$("$GETCFG" "$QPKG_NAME" Install_Path -f "$CONF")
LOG_MAX_KB=1024
export QNAP_QPKG="$QPKG_NAME"

case "$QPKG_ROOT" in
  /?*) ;;
  *)
    echo "$QPKG_NAME: no Install_Path in $CONF" >&2
    exit 1
    ;;
esac

# Every action works inside the install directory, entered once: the
# ownership check below examines this directory (".") and the agent is
# started through the same relative paths, so the path to the directory is
# not looked up again between the check and the exec.
cd -P -- "$QPKG_ROOT" 2>/dev/null || {
  echo "$QPKG_NAME: cannot enter $QPKG_ROOT" >&2
  exit 1
}
BIN=./ovp-agent
CONFIG=./config.yaml
PID_FILE=./ovp-agent.pid
LOG_FILE=./ovp-agent.log

# canon PATH prints PATH with its directory resolved (symbolic links, "..").
canon() {
  d=$(cd -P -- "$(dirname -- "$1")" 2>/dev/null && pwd -P) || return 1
  printf '%s/%s\n' "$d" "$(basename -- "$1")"
}

# agent_pid prints the agent's process ID and succeeds when the pid file
# names a live process running this package's binary: its command line
# holds ".../ovp-agent run", and that path (relative ones taken from the
# process's working directory) is this package's binary however it is
# spelt. A stale or edited pid file is never acted on: "kill -TERM -1"
# as root would end every process, and a reused ID may belong to another
# program. An exited agent that has not been reaped has an empty command
# line.
agent_pid() {
  [ -f "$PID_FILE" ] || return 1
  pid=$(cat "$PID_FILE" 2>/dev/null) || return 1
  case "$pid" in
    '' | *[!0-9]*) return 1 ;;
  esac
  prev='' exe=''
  while IFS= read -r arg; do
    case "$prev" in
      */ovp-agent) if [ "$arg" = run ]; then exe=$prev && break; fi ;;
    esac
    prev=$arg
  done <<EOF
$(tr '\000' '\n' 2>/dev/null <"/proc/$pid/cmdline")
EOF
  [ -n "$exe" ] || return 1
  case "$exe" in
    /*) ;;
    *) exe="$(cd -P "/proc/$pid/cwd" 2>/dev/null && pwd -P)/$exe" || return 1 ;;
  esac
  [ "$(canon "$exe")" = "$(canon "$BIN")" ] || return 1
  printf '%s\n' "$pid"
}

# root_owned succeeds when the install directory and the binary are no
# symbolic links, and nothing in the install directory (the current
# directory) belongs to anyone but root or is writable by group or others
# (decision P3-x; pkg_install sets this up). Otherwise whoever owns such a
# file could replace what root runs here. find does not follow symbolic
# links. It prints the first offending path.
root_owned() {
  if [ -L "$QPKG_ROOT" ] || [ ! -f "$BIN" ] || [ -L "$BIN" ]; then
    printf '%s\n' "$QPKG_ROOT/ovp-agent"
    return 1
  fi
  bad=$(find . \( ! -user "$ROOT_UID" -o \( ! -type l \( -perm -0020 -o -perm -0002 \) \) \) -print 2>/dev/null) || {
    printf '%s\n' "$QPKG_ROOT"
    return 1
  }
  if [ -n "$bad" ]; then
    bad=$(printf '%s\n' "$bad" | head -n 1)
    printf '%s/%s\n' "$QPKG_ROOT" "${bad#./}"
    return 1
  fi
}

# hub_value prints the value of the top-level hub key of config.yaml, without
# quotes or a trailing comment. It is a rough reading for the messages below;
# the agent parses the file itself and refuses a user name or password in the
# address on its own (Config.Validate), so a form this misses only gets the
# agent's message in ovp-agent.log instead.
hub_value() {
  v=$(sed -n 's/^hub:[[:space:]]*//p' "$CONFIG" | head -n 1)
  case "$v" in
    \"*)
      v=${v#\"}
      v=${v%%\"*}
      ;;
    \'*)
      v=${v#\'}
      v=${v%%\'*}
      ;;
    *) v=${v%%[[:space:]]#*} ;;
  esac
  while :; do
    case "$v" in
      *[[:space:]]) v=${v%?} ;;
      *) break ;;
    esac
  done
  printf '%s\n' "$v"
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
  # Checked before anything is written into the directory or linked from it.
  if ! bad=$(root_owned); then
    echo "$QPKG_NAME: not starting: $bad is not owned by root, is writable by others or is a symbolic link; reinstall the app (decision P3-x)." >&2
    return 1
  fi
  umask 027
  link_help_page
  if agent_pid >/dev/null; then
    return 0
  fi
  if [ ! -f "$CONFIG" ]; then
    say "$QPKG_ROOT/config.yaml is missing; reinstall the app."
    return 1
  fi
  hub=$(hub_value)
  # Not set up yet (config.yaml.example has hub: ""). Succeed, so that App
  # Center offers "Open" for the help page.
  if [ -z "$hub" ]; then
    say "set hub and a token in $QPKG_ROOT/config.yaml, then restart the app."
    return 0
  fi
  # A user name or password in the address would end up in logs and the
  # process environment; the agent signs in with its token (decision P3-r).
  # The value is not repeated.
  case "$hub" in
    *@*)
      say "hub in $QPKG_ROOT/config.yaml must not contain a user name or password; the agent signs in with its token."
      return 1
      ;;
  esac
  [ -d ./state ] || mkdir -m 700 ./state
  if [ -f "$LOG_FILE" ] && [ "$(du -k "$LOG_FILE" | cut -f1)" -gt "$LOG_MAX_KB" ]; then
    mv -f "$LOG_FILE" "$LOG_FILE.1"
  fi
  # The token stays in config.yaml (0600); only its path is on the command
  # line. The paths are relative to the checked directory, which is also
  # the agent's working directory.
  OVP_INSTALL_TYPE=package OVP_STATE_DIR=./state \
    nohup "$BIN" run --config "$CONFIG" >>"$LOG_FILE" 2>&1 </dev/null &
  echo $! >"$PID_FILE"
  sleep 2
  if ! agent_pid >/dev/null; then
    rm -f "$PID_FILE"
    echo "$QPKG_NAME: the agent stopped right after starting; see $QPKG_ROOT/ovp-agent.log" >&2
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
