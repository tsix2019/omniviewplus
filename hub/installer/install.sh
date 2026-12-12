#!/bin/sh
# OmniViewPlus agent installer for Linux and macOS.
# POSIX sh: runs under dash and busybox ash (OpenWrt, Alpine).
#
#   curl -fsSL https://<hub>/install.sh | sh -s -- --hub https://<hub> --token <token>
#
# https://github.com/tsix2019/omniviewplus
#
# This script runs as root. Every value that comes from the command line or
# the environment is only ever expanded inside double quotes and passed as a
# separate argument; nothing is eval'ed or built into a command string.
#
# What the downloads are checked against:
# - From the hub: the hub's /dl/SHA256SUMS. The hub generates it and does not
#   sign it, so the hub is trusted; give it an https address.
# - From GitHub: the release's SHA256SUMS. SHA256SUMS.sig cannot be checked
#   from sh, so this guards against broken transfers but not against a
#   dishonest --github-mirror, which serves both files. The agent checks the
#   signature for its own upgrades.
# - https downloads must verify the server's certificate, because the files
#   and their checksums come over the same connection. BusyBox wget does not
#   verify certificates (some builds hand TLS to a helper that does, but that
#   cannot be told from the outside), so for https it is used only when no
#   curl, GNU wget or uclient-fetch exists and --insecure-download is given.
#   Any wget whose --version does not say "GNU Wget" counts as BusyBox wget.
#
# Test hooks, for the repository's own tests only; never set them on a real
# install. Each one logs a line when it changes what the script does.
#   OVP_INSTALL_DIR  put the binary there and do not require root; with
#                    --uninstall only that binary is removed, and the service
#                    and /opt/ovp-agent are left alone
#   OVP_TEST_ROOT    with OVP_INSTALL_DIR and --uninstall: remove the service
#                    files and /opt/ovp-agent below this existing absolute
#                    directory (one that does not resolve to /) instead of
#                    below /
set -eu
umask 022
LC_ALL=C
export LC_ALL

# Filled in by the hub when it serves this script (the hub only fills in an
# address made of URL-safe characters); empty when run from a plain copy.
HUB_DEFAULT='@@HUB_URL@@'
case "$HUB_DEFAULT" in @@*) HUB_DEFAULT='' ;; esac

REPO='tsix2019/omniviewplus'
# Where --no-service puts the binary. When a service is registered,
# "ovp-agent install" copies itself to its own location instead
# (/opt/ovp-agent on systemd and OpenRC). Set after the system is detected.
INSTALL_DIR=''
BIN=''

HUB=''
# Taken from the environment unless --token or --enroll-token is given.
TOKEN="${OVP_TOKEN:-}"
ENROLL="${OVP_ENROLL_TOKEN:-}"
NAME=''
MIRROR=''
NO_SERVICE=0
# '' = not given (the agent keeps the stored choice), 1 = grant, 0 = revoke.
ENABLE_DOCKER=''
ENABLE_SMART=''
# Same three states for the probe_write setting.
PROBE_WRITE=''
UNINSTALL=0
DRY_RUN=0
INSECURE=0
TMP=''
OS=''
ARCH=''
INIT=''
FETCH_TOOL=''
HAVE_CURL=0
HAVE_UCLIENT=0
WGET_KIND=''
INSECURE_WARNED=0
PLACING=''
SHA_TOOL=''

log() { printf 'ovp-install: %s\n' "$*"; }
die() {
  printf 'ovp-install: error: %s\n' "$*" >&2
  exit 1
}

usage() {
  cat <<'EOF'
Usage: install.sh [options]

  --hub URL             hub address, e.g. https://mon.example.com
  --token TOKEN         device token
  --enroll-token TOKEN  enrollment token (one command for many machines)
  --name NAME           display name used when the device first registers
  --github-mirror URL   prefix for GitHub downloads when the hub has no binary
  --no-service          install the binary only, do not register a service
  --enable-docker       let the agent read the container runtime socket
                        (systemd only: the service joins the docker group)
  --enable-smart        let the agent read SMART data with smartctl
                        (systemd only: the service joins the disk group and
                        gets CAP_SYS_RAWIO and CAP_SYS_ADMIN)
                        Both make the agent's service user root-equivalent.
                        The choice is kept in the configuration file, so a
                        later run without them keeps it.
  --disable-docker      take the grant back (same as --enable-docker=false)
  --disable-smart       take the grant back (same as --enable-smart=false)
  --probe-write         let multistep probes send POST, PUT and DELETE
                        requests, request bodies and extracted values to the
                        targets the probe allowlist permits (off by default:
                        GET and HEAD only). Kept in the configuration file;
                        --probe-write=false turns it off again
  --uninstall           remove the service and the binary; the installed
                        binary is not run, and the configuration file, the
                        state directory and the service user are kept
  --insecure-download   allow https downloads with BusyBox (non-GNU) wget,
                        which does not verify TLS certificates (not
                        recommended)
  --dry-run             print what would be done without changing anything
  -h, --help            show this help

Tokens can also come from the environment:
  OVP_TOKEN             device token, used when --token is not given
  OVP_ENROLL_TOKEN      enrollment token, used when --enroll-token is not given

A token on any command line, "sudo OVP_TOKEN=<token> sh ..." included, can be
seen in the process list while the install runs. To avoid that, put it in
the environment first and let sudo pass it on (sudo 1.8.21 or later):
  read -rs OVP_TOKEN && export OVP_TOKEN; echo
  curl -fsSL <hub>/install.sh | sudo --preserve-env=OVP_TOKEN sh -s -- --hub <hub>
In a root shell, export it and run "sh -s -- --hub <hub>" without sudo.
"export OVP_TOKEN=<token>" also works but leaves the token in the shell history.
EOF
}

# grant_value OPTION VALUE: sets GRANT to 1 or 0 for --enable-x=VALUE and
# --probe-write=VALUE.
GRANT=''
grant_value() {
  case "$2" in
    true | 1) GRANT=1 ;;
    false | 0) GRANT=0 ;;
    *) die "$1 takes true or false" ;;
  esac
}

need_value() {
  [ "$2" -ge 2 ] || die "$1 needs a value"
}

while [ $# -gt 0 ]; do
  case "$1" in
    --hub) need_value "$1" $#; HUB="$2"; shift 2 ;;
    --hub=*) HUB="${1#*=}"; shift ;;
    --token) need_value "$1" $#; TOKEN="$2"; shift 2 ;;
    --token=*) TOKEN="${1#*=}"; shift ;;
    --enroll-token) need_value "$1" $#; ENROLL="$2"; shift 2 ;;
    --enroll-token=*) ENROLL="${1#*=}"; shift ;;
    --name) need_value "$1" $#; NAME="$2"; shift 2 ;;
    --name=*) NAME="${1#*=}"; shift ;;
    --github-mirror) need_value "$1" $#; MIRROR="$2"; shift 2 ;;
    --github-mirror=*) MIRROR="${1#*=}"; shift ;;
    --no-service) NO_SERVICE=1; shift ;;
    --enable-docker) ENABLE_DOCKER=1; shift ;;
    --enable-docker=*) grant_value --enable-docker "${1#*=}"; ENABLE_DOCKER=$GRANT; shift ;;
    --disable-docker) ENABLE_DOCKER=0; shift ;;
    --enable-smart) ENABLE_SMART=1; shift ;;
    --enable-smart=*) grant_value --enable-smart "${1#*=}"; ENABLE_SMART=$GRANT; shift ;;
    --disable-smart) ENABLE_SMART=0; shift ;;
    --probe-write) PROBE_WRITE=1; shift ;;
    --probe-write=*) grant_value --probe-write "${1#*=}"; PROBE_WRITE=$GRANT; shift ;;
    --uninstall) UNINSTALL=1; shift ;;
    --dry-run) DRY_RUN=1; shift ;;
    --insecure-download) INSECURE=1; shift ;;
    -h | --help) usage; exit 0 ;;
    # Only the option name is shown: a mistyped option may carry a token.
    *) die "unknown option: ${1%%=*} (see --help)" ;;
  esac
done

[ -n "$HUB" ] || HUB="$HUB_DEFAULT"
HUB="${HUB%/}"
MIRROR="${MIRROR%/}"

detect_os() {
  case "$(uname -s)" in
    Linux) OS=linux ;;
    Darwin) OS=darwin ;;
    *) die "unsupported operating system: $(uname -s) (on Windows use install.ps1)" ;;
  esac
}

# file_head FILE
# Prints the first six bytes of FILE as decimal numbers separated by single
# spaces, e.g. "127 69 76 70 2 1" for a 64-bit little-endian ELF file.
file_head() {
  b=$(dd if="$1" bs=1 count=6 2>/dev/null | od -An -tu1 2>/dev/null) || b=''
  if [ -z "$b" ]; then
    b=$(dd if="$1" bs=1 count=6 2>/dev/null | hexdump -v -e '1/1 "%u "' 2>/dev/null) || b=''
  fi
  printf '%s\n' "$b" | tr -s ' \t\n' '   ' | sed 's/^ //; s/ $//'
}

# elf_data FILE
# Prints EI_DATA, byte 6 of FILE's ELF header (1 = little endian, 2 = big
# endian), or nothing when FILE does not start with a whole ELF identification.
elf_data() {
  hdr=$(file_head "$1") || hdr=''
  case "$hdr" in
    "127 69 76 70 "[0-9]*" "[0-9]*) printf '%s' "${hdr##* }" ;;
  esac
}

# Prints the byte order of /bin/sh: 1 = little endian, 2 = big endian.
elf_endian() {
  elf_data /bin/sh
}

# check_elf FILE
# On Linux the agent is an ELF executable; anything else is refused before
# it is run. On MIPS its byte order must match the one detected.
check_elf() {
  [ "$OS" = linux ] || return 0
  if ! command -v od >/dev/null 2>&1 && ! command -v hexdump >/dev/null 2>&1; then
    die "need od or hexdump to check the downloaded ovp-agent"
  fi
  data=$(elf_data "$1") || data=''
  [ -n "$data" ] || die "the downloaded ovp-agent is not an ELF executable"
  case "$ARCH" in
    mips) [ "$data" = 2 ] || die "the downloaded ovp-agent is not a big-endian MIPS executable" ;;
    mipsle) [ "$data" = 1 ] || die "the downloaded ovp-agent is not a little-endian MIPS executable" ;;
  esac
  return 0
}

detect_arch() {
  machine=$(uname -m)
  case "$machine" in
    x86_64 | amd64) ARCH=amd64 ;;
    aarch64 | arm64) ARCH=arm64 ;;
    armv7* | armv8l) ARCH=armv7 ;;
    i386 | i486 | i586 | i686) ARCH=386 ;;
    riscv64) ARCH=riscv64 ;;
    mipsel | mipsle) ARCH=mipsle ;;
    mips)
      case "$(elf_endian)" in
        1) ARCH=mipsle ;;
        2) ARCH=mips ;;
        *) die "cannot tell whether this MIPS system is big or little endian" ;;
      esac
      ;;
    *) die "unsupported architecture: $machine" ;;
  esac
  if [ "$OS" = darwin ]; then
    case "$ARCH" in
      amd64 | arm64) ;;
      *) die "unsupported architecture on macOS: $machine" ;;
    esac
  fi
}

detect_init() {
  if [ "$OS" = darwin ]; then
    INIT=launchd
  elif [ -d /run/systemd/system ]; then
    INIT=systemd
  elif [ -x /sbin/procd ] || [ -f /etc/openwrt_release ]; then
    INIT=procd
  elif command -v rc-service >/dev/null 2>&1 || [ -x /sbin/openrc-run ]; then
    INIT=openrc
  else
    INIT=none
  fi
}

# Finds the download and the SHA-256 tools up front, so that a missing tool
# stops the script before anything is downloaded. Verification is never skipped.
pick_tools() {
  if command -v curl >/dev/null 2>&1; then
    HAVE_CURL=1
  fi
  if command -v wget >/dev/null 2>&1; then
    # Only a wget that reports itself as GNU Wget is trusted to verify TLS
    # certificates; anything else (BusyBox, which may print nothing at all)
    # is treated as not verifying.
    wget_version=$(wget --version 2>&1) || true
    case "$wget_version" in
      *"GNU Wget"*) WGET_KIND=gnu ;;
      *) WGET_KIND=busybox ;;
    esac
  fi
  if command -v uclient-fetch >/dev/null 2>&1; then
    HAVE_UCLIENT=1
  fi
  if [ "$HAVE_CURL" -eq 0 ] && [ -z "$WGET_KIND" ] && [ "$HAVE_UCLIENT" -eq 0 ]; then
    die "need curl, wget or uclient-fetch to download files"
  fi
  if command -v sha256sum >/dev/null 2>&1; then
    SHA_TOOL=sha256sum
  elif command -v shasum >/dev/null 2>&1; then
    SHA_TOOL=shasum
  elif command -v openssl >/dev/null 2>&1; then
    SHA_TOOL=openssl
  else
    die "need sha256sum, shasum or openssl to verify downloads"
  fi
}

# choose_fetch URL
# Sets FETCH_TOOL for URL. For https only tools that verify the server's
# certificate are used: curl, GNU wget, then uclient-fetch (OpenWrt; it
# verifies through ustream-ssl and needs ca-certificates). BusyBox wget is
# refused for https unless --insecure-download is given.
choose_fetch() {
  case "$1" in
    https://*)
      if [ "$HAVE_CURL" -eq 1 ]; then
        FETCH_TOOL=curl
      elif [ "$WGET_KIND" = gnu ]; then
        FETCH_TOOL=wget
      elif [ "$HAVE_UCLIENT" -eq 1 ]; then
        FETCH_TOOL=uclient-fetch
      elif [ "$WGET_KIND" = busybox ] && [ "$INSECURE" -eq 1 ]; then
        FETCH_TOOL=wget-insecure
        if [ "$INSECURE_WARNED" -eq 0 ]; then
          INSECURE_WARNED=1
          printf '%s\n' \
            'ovp-install: WARNING: --insecure-download: this wget is not GNU Wget and does not verify TLS certificates.' \
            'ovp-install: WARNING: anyone on the network path can replace the agent, which then runs as root.' >&2
        fi
      else
        die "this wget is not GNU Wget and, like BusyBox wget, does not verify TLS certificates, so it cannot download over https safely. Install curl (or ca-certificates and uclient-fetch) and run this again, or pass --insecure-download to accept the risk"
      fi
      ;;
    *)
      if [ "$HAVE_CURL" -eq 1 ]; then
        FETCH_TOOL=curl
      elif [ -n "$WGET_KIND" ]; then
        FETCH_TOOL=wget
      else
        FETCH_TOOL=uclient-fetch
      fi
      ;;
  esac
}

# fetch URL DEST
# curl keeps an https download on https across redirects (-g: IPv6 literals
# in brackets are not globs); wget and uclient-fetch cannot be told to, which
# the SHA-256 check covers for the binary itself.
fetch() {
  choose_fetch "$1"
  case "$FETCH_TOOL" in
    curl)
      case "$1" in
        https://*) curl -fsSLg --proto '=https' --proto-redir '=https' -o "$2" "$1" ;;
        *) curl -fsSLg --proto '=http,https' -o "$2" "$1" ;;
      esac
      ;;
    wget) wget -q -O "$2" "$1" ;;
    # Not quiet, so that the user sees what is happening.
    wget-insecure) wget -O "$2" "$1" ;;
    uclient-fetch) uclient-fetch -q -O "$2" "$1" ;;
    *) die "no download tool" ;;
  esac
}

# sha256_of FILE
# The file is read from stdin so that its name never reaches the output.
sha256_of() {
  case "$SHA_TOOL" in
    sha256sum) sha256sum <"$1" | cut -d ' ' -f 1 ;;
    shasum) shasum -a 256 <"$1" | cut -d ' ' -f 1 ;;
    openssl) openssl dgst -sha256 <"$1" | sed 's/^.*= *//' ;;
    *) die "no SHA-256 tool" ;;
  esac
}

# is_hex64 VALUE: exactly 64 lower-case hex digits.
is_hex64() {
  h=$1
  [ "${#h}" -eq 64 ] || return 1
  case "$h" in *[!0-9a-f]*) return 1 ;; esac
  return 0
}

# verify FILE WANT_HEX
# Exits on any failure: a download that does not verify is never used and
# never replaced by one from another source.
verify() {
  is_hex64 "$2" || die "invalid checksum for $(basename "$1")"
  got=$(sha256_of "$1") || got=''
  got=$(printf '%s' "$got" | tr 'A-F' 'a-f')
  is_hex64 "$got" || die "could not compute the SHA-256 of $(basename "$1") with $SHA_TOOL"
  [ "$got" = "$2" ] || die "SHA-256 mismatch for $(basename "$1"): want $2, got $got"
  return 0
}

# newest_name SUMS_FILE SUFFIX
# Prints the file name on the last well-formed "<hash>  ovp-agent_<version><SUFFIX>"
# line, i.e. the newest version (the hub lists versions in ascending order).
# A line is well formed when it is 64 lower-case hex digits, two spaces and a
# name of [A-Za-z0-9._+-] without "..". The suffix is compared as a string.
newest_name() {
  awk -v suf="$2" '
    length($0) > 66 && substr($0, 65, 2) == "  " {
      h = substr($0, 1, 64); n = substr($0, 67); p = "ovp-agent_"
      if (h ~ /[^0-9a-f]/ || n ~ /[^A-Za-z0-9._+-]/ || index(n, "..") > 0) next
      if (length(n) <= length(p) + length(suf)) next
      if (substr(n, 1, length(p)) != p || substr(n, length(n) - length(suf) + 1) != suf) next
      if (substr(n, length(p) + 1, length(n) - length(p) - length(suf)) ~ /_/) next
      name = n
    }
    END { if (name != "") print name }
  ' "$1"
}

# sum_for SUMS_FILE NAME
# Prints the hash of the one line whose file name equals NAME. Nothing is
# printed when NAME is missing or listed more than once.
sum_for() {
  awk -v want="$2" '
    length($0) > 66 && substr($0, 65, 2) == "  " && substr($0, 67) == want {
      count++; h = substr($0, 1, 64)
    }
    END { if (count == 1 && h !~ /[^0-9a-f]/) print h }
  ' "$1"
}

# The hub's /dl/SHA256SUMS is generated by the hub and not signed: it guards
# against broken transfers, and the hub itself is trusted (use an https
# address).
from_hub() {
  fetch "$HUB/dl/SHA256SUMS" "$TMP/hub.sums" 2>/dev/null || return 1
  file=$(newest_name "$TMP/hub.sums" "_${OS}_${ARCH}") || file=''
  [ -n "$file" ] || return 1
  want=$(sum_for "$TMP/hub.sums" "$file") || want=''
  [ -n "$want" ] || return 1
  if ! fetch "$HUB/dl/$file" "$TMP/ovp-agent"; then
    rm -f "$TMP/ovp-agent"
    return 1
  fi
  verify "$TMP/ovp-agent" "$want"
  log "downloaded $file from $HUB"
}

github_base() {
  base="https://github.com/$REPO/releases/latest/download"
  if [ -n "$MIRROR" ]; then
    base="$MIRROR/$base"
  fi
  printf '%s' "$base"
}

# The archive is checked against the release's SHA256SUMS. SHA256SUMS.sig
# cannot be checked from sh, so this guards against broken transfers but not
# against a dishonest GitHub mirror, which serves both files; the agent's own
# upgrades check the signature.
from_github() {
  base=$(github_base)
  fetch "$base/SHA256SUMS" "$TMP/gh.sums" || return 1
  file=$(newest_name "$TMP/gh.sums" "_${OS}_${ARCH}.tar.gz") || file=''
  [ -n "$file" ] || return 1
  want=$(sum_for "$TMP/gh.sums" "$file") || want=''
  [ -n "$want" ] || return 1
  fetch "$base/$file" "$TMP/$file" || return 1
  verify "$TMP/$file" "$want"
  mkdir "$TMP/x" || die "could not create $TMP/x"
  # Only the ovp-agent member is unpacked, and it must be a regular file.
  tar -xzf "$TMP/$file" -C "$TMP/x" ovp-agent || die "could not unpack $file"
  if [ -L "$TMP/x/ovp-agent" ] || [ ! -f "$TMP/x/ovp-agent" ]; then
    die "$file does not contain ovp-agent"
  fi
  rm -f "$TMP/ovp-agent"
  mv "$TMP/x/ovp-agent" "$TMP/ovp-agent" || die "could not move ovp-agent out of $file"
  log "downloaded $file from GitHub Releases"
}

# remove_known PATH: deletes PATH if it is a regular file or a symlink.
remove_known() {
  if [ -L "$1" ] || [ -f "$1" ]; then
    rm -f "$1" || die "could not remove $1"
  fi
}

# try CMD ARGS...: runs a step of the uninstall whose failure (the service is
# not running, not enabled, the tool is missing) does not stop it.
try() {
  "$@" || log "$* reported an error; continuing"
}

# remove_service ROOT: stops and removes the service that "ovp-agent install"
# registered, the same steps "ovp-agent uninstall" takes, under ROOT ("" on a
# real system). The installed ovp-agent is never run: under OpenRC, and under
# systemd in installs made before the root-owned layout, it belongs to the
# service user, who may have replaced it, and this script runs as root. The
# service definitions themselves are root's files. Under systemd the upgrade
# helper's path unit goes first, so that it cannot start the helper while the
# rest is removed.
remove_service() {
  unit="$1/etc/systemd/system/ovp-agent.service"
  helper_path="$1/etc/systemd/system/ovp-agent-upgrade.path"
  helper_service="$1/etc/systemd/system/ovp-agent-upgrade.service"
  initscript="$1/etc/init.d/ovp-agent"
  plist="$1/Library/LaunchDaemons/com.tsix2019.omniviewplus.agent.plist"
  if [ -f "$plist" ] || [ -L "$plist" ]; then
    try launchctl bootout system/com.tsix2019.omniviewplus.agent
    remove_known "$plist"
    log "removed the launchd service"
  fi
  if [ -f "$helper_path" ] || [ -L "$helper_path" ] || [ -f "$helper_service" ] || [ -L "$helper_service" ]; then
    try systemctl disable --now ovp-agent-upgrade.path
    try systemctl stop ovp-agent-upgrade.service
    remove_known "$helper_path"
    remove_known "$helper_service"
    log "removed the upgrade helper units"
  fi
  if [ -f "$unit" ] || [ -L "$unit" ]; then
    try systemctl disable --now ovp-agent.service
    remove_known "$unit"
    try systemctl daemon-reload
    log "removed the systemd service"
  fi
  if [ -f "$initscript" ] || [ -L "$initscript" ]; then
    # OpenWrt is told apart as "ovp-agent install" does, by procd's files.
    if [ -x "$1/sbin/procd" ] || [ -f "$1/etc/openwrt_release" ]; then
      if [ -f "$initscript" ] && [ ! -L "$initscript" ]; then
        try "$initscript" stop
        try "$initscript" disable
      fi
      remove_known "$initscript"
      log "removed the procd service"
    else
      try rc-service ovp-agent stop
      try rc-update del ovp-agent default
      remove_known "$initscript"
      log "removed the OpenRC service"
    fi
  fi
}

# remove_owned_dir DIR: deletes DIR, the agent's install directory
# (/opt/ovp-agent), with everything the self-upgrade left in it. Under
# OpenRC, and under systemd in installs made before the root-owned layout,
# it belongs to the service user, who could hold a directory open inside it
# and swap an entry for a symlink while rm walks the tree; rm, which goes by
# path, would then delete through the link with root's rights. So root never walks it: the contents are deleted with the
# rights of the service user, and root only removes the then empty DIR,
# which cannot be swapped (its parent is root's). A directory owned by the
# account running this script (root's under systemd, procd and launchd) is
# deleted directly, but only if no account but that one can write anywhere
# in it.
remove_owned_dir() {
  if [ -L "$1" ]; then
    die "$1 is a symlink, not the agent's directory; remove it by hand"
  fi
  [ -d "$1" ] || return 0
  me=$(id -u)
  mine=$(find "$1/." -prune -user "$me" -print) || die "could not check the owner of $1"
  if [ -n "$mine" ]; then
    foreign=$(find "$1" -type d \( ! -user "$me" -o -perm -0002 -o -perm -0020 \) -print) ||
      die "could not check the directories in $1"
    if [ -n "$foreign" ]; then
      die "another account can write to $(printf '%s' "$foreign" | sed -n 1p) in $1. $(by_hand_hint "$1")"
    fi
    rm -rf "$1" || die "could not remove $1"
    return 0
  fi
  svc_uid=$(id -u ovp-agent 2>/dev/null) || svc_uid=''
  if [ "$me" -ne 0 ] || [ -z "$svc_uid" ] || [ -z "$(find "$1/." -prune -user "$svc_uid" -print)" ]; then
    die "$1 belongs neither to this account nor to the ovp-agent user; remove it by hand"
  fi
  command -v su >/dev/null 2>&1 || die "su is needed to remove $1 as the ovp-agent user. $(by_hand_hint "$1")"
  # The command is a fixed string: su runs it in DIR, the working directory
  # it inherits from this subshell, so no path is put into it.
  (cd "$1" && su -s /bin/sh -c 'rm -rf -- ./* ./.[!.]* ./..?*' ovp-agent) ||
    log "removing the contents of $1 as the ovp-agent user reported an error"
  if ! rmdir "$1" 2>/dev/null; then
    left=$(find "$1/." ! -name . -prune -print 2>/dev/null | sed 's|.*/||' | sed 5q | tr '\n' ' ')
    die "could not remove everything in $1 (left: $left). $(by_hand_hint "$1")"
  fi
}

# by_hand_hint DIR: how to remove a directory of the ovp-agent user by hand
# without the race that remove_owned_dir avoids.
by_hand_hint() {
  printf '%s' "Remove it by hand, but not with a plain rm -rf as root while processes of the ovp-agent user may run: they could swap a directory in $1 for a symlink, and rm would then delete files outside it. Either kill every process of that user (pkill -KILL -u ovp-agent, then check that pgrep -u ovp-agent prints nothing) and delete $1 as root, or empty it as the ovp-agent user, who can only empty it, and then rmdir $1 as root."
}

# uninstall_agent: the --uninstall steps. Test hooks (see the top of the
# script): with OVP_INSTALL_DIR only $BIN is removed and the service is left
# alone, unless OVP_TEST_ROOT is set too, which puts every system path below
# that directory.
uninstall_agent() {
  root=''
  if [ -n "${OVP_INSTALL_DIR:-}" ]; then
    remove_known "$BIN"
    if [ -z "${OVP_TEST_ROOT:-}" ]; then
      log "test hook OVP_INSTALL_DIR: only $BIN was removed; the service and /opt/ovp-agent were left alone"
      return 0
    fi
    case "$OVP_TEST_ROOT" in
      /*) ;;
      *) die "OVP_TEST_ROOT must be an absolute path" ;;
    esac
    # Resolve it, so that //, /./, /tmp/.. or a symlink cannot stand for /.
    root=$(cd -P -- "$OVP_TEST_ROOT" 2>/dev/null && pwd -P) ||
      die "OVP_TEST_ROOT must be an existing directory"
    case "$root" in
      *[!/]*) ;;
      *) die "OVP_TEST_ROOT must not be /" ;;
    esac
    log "test hook OVP_TEST_ROOT: removing the service and the files below $root"
  fi
  remove_service "$root"
  # Only the agent's own files and symlinks, at fixed paths, are removed.
  remove_known "$root/usr/local/bin/ovp-agent"
  remove_known "$root/usr/bin/ovp-agent"
  remove_owned_dir "$root/opt/ovp-agent"
}

# Creates the private temporary directory and sets TMP; the EXIT trap
# removes it. The downloaded binary only ever lives inside it.
make_tmp() {
  d=''
  if command -v mktemp >/dev/null 2>&1; then
    d=$(mktemp -d 2>/dev/null) || d=$(mktemp -d -t ovp-install.XXXXXX 2>/dev/null) || d=''
  fi
  if [ -z "$d" ]; then
    # No mktemp: an unguessable name, created atomically with mode 700.
    rnd=$(od -An -N16 -tx1 /dev/urandom 2>/dev/null | tr -d ' \n') || rnd=''
    [ "${#rnd}" -eq 32 ] || die "cannot create a temporary directory: neither mktemp nor /dev/urandom works"
    d="${TMPDIR:-/tmp}/ovp-install.$rnd"
    (umask 077 && mkdir "$d") || die "cannot create the temporary directory $d"
  fi
  if [ -L "$d" ] || [ ! -d "$d" ]; then
    die "the temporary directory $d is not a directory"
  fi
  TMP=$d
  chmod 700 "$TMP" || die "cannot make $TMP private"
}

cleanup() {
  if [ -n "$PLACING" ]; then
    rm -f "$PLACING"
  fi
  if [ -n "$TMP" ]; then
    rm -rf "$TMP"
  fi
}

# place_binary: copies the verified binary to $BIN with mode 0755; run as
# root it belongs to root:0. A directory every user can write to is refused,
# and so is one whose permissions cannot be checked.
place_binary() {
  mkdir -p "$INSTALL_DIR" || die "could not create $INSTALL_DIR"
  is_root=0
  [ "$(id -u)" -ne 0 ] || is_root=1
  if [ "$is_root" -eq 1 ]; then
    ww=$(find "$INSTALL_DIR/." -prune -perm -0002 -print) ||
      die "could not check the permissions of $INSTALL_DIR"
    if [ -n "$ww" ]; then
      die "$INSTALL_DIR is writable by every user; refusing to put a root-owned binary there"
    fi
    gw=$(find "$INSTALL_DIR/." -prune -perm -0020 -print) ||
      die "could not check the permissions of $INSTALL_DIR"
    if [ -n "$gw" ]; then
      # On macOS /usr/local/bin is often group-writable by "admin" (Homebrew),
      # whose members can become root anyway; elsewhere it is refused.
      if [ "$OS" = darwin ]; then
        log "warning: $INSTALL_DIR is group-writable; members of its group can replace $BIN"
      else
        die "$INSTALL_DIR is writable by its group; refusing to put a root-owned binary there"
      fi
    fi
  fi
  if [ -d "$BIN" ] && [ ! -L "$BIN" ]; then
    die "$BIN is a directory"
  fi
  # A leftover $BIN.new is removed first (rm unlinks a symlink without
  # following it); the file is then created exclusively (noclobber), so
  # anything that appears under that name in between stops the install
  # instead of being written through.
  rm -f "$BIN.new" || die "could not remove $BIN.new"
  (set -C && : >"$BIN.new") 2>/dev/null || die "could not create $BIN.new"
  if [ -L "$BIN.new" ] || [ ! -f "$BIN.new" ]; then
    die "$BIN.new is not a regular file"
  fi
  PLACING="$BIN.new"
  cat "$TMP/ovp-agent" >"$BIN.new" || die "could not copy the binary to $BIN.new"
  if [ "$is_root" -eq 1 ]; then
    chown 0:0 "$BIN.new" || die "could not give $BIN.new to root"
  fi
  chmod 0755 "$BIN.new" || die "could not make $BIN.new executable"
  # A symlink at $BIN (left by a service install) could point to a directory,
  # which mv would move the file into.
  if [ -L "$BIN" ]; then
    rm -f "$BIN" || die "could not remove the symlink $BIN"
  fi
  mv -f "$BIN.new" "$BIN" || die "could not move the binary to $BIN"
  PLACING=''
}

need_root() {
  if [ -z "${OVP_INSTALL_DIR:-}" ] && [ "$(id -u)" -ne 0 ]; then
    die "please run as root, for example: curl -fsSL $HUB/install.sh | sudo sh -s -- ..."
  fi
}

detect_os
detect_arch
detect_init
log "system: $OS/$ARCH, service manager: $INIT"

if [ -n "${OVP_INSTALL_DIR:-}" ]; then
  INSTALL_DIR="$OVP_INSTALL_DIR"
  log "test hook OVP_INSTALL_DIR: using $INSTALL_DIR, root is not required"
elif [ "$INIT" = procd ]; then
  INSTALL_DIR=/usr/bin
else
  INSTALL_DIR=/usr/local/bin
fi
BIN="$INSTALL_DIR/ovp-agent"

if [ "$UNINSTALL" -eq 1 ]; then
  if [ "$DRY_RUN" -eq 1 ]; then
    log "[dry-run] stop and remove the ovp-agent service (the installed binary is not run)"
    if [ "$INIT" = systemd ]; then
      log "[dry-run] stop and remove the upgrade helper units ovp-agent-upgrade.path and ovp-agent-upgrade.service"
    fi
    log "[dry-run] remove /usr/local/bin/ovp-agent, /usr/bin/ovp-agent and /opt/ovp-agent"
    log "[dry-run] keep the configuration file, the state directory and the service user"
    exit 0
  fi
  need_root
  uninstall_agent
  log "ovp-agent removed; the configuration file, the state directory and the service user were kept"
  exit 0
fi

[ -n "$HUB" ] || die "--hub is required"
case "$HUB" in
  http://* | https://*) ;;
  *) die "--hub must start with http:// or https://" ;;
esac
case "$MIRROR" in
  '' | http://* | https://*) ;;
  *) die "--github-mirror must start with http:// or https://" ;;
esac
if [ "$NO_SERVICE" -eq 0 ] && [ -z "$TOKEN" ] && [ -z "$ENROLL" ]; then
  die "one of --token or --enroll-token is required"
fi

if [ "$DRY_RUN" -eq 1 ]; then
  log "[dry-run] download $HUB/dl/SHA256SUMS and the newest ovp-agent for ${OS}_${ARCH}"
  log "[dry-run] if the hub cannot provide it: $(github_base)/"
  log "[dry-run] verify SHA-256"
  if [ "$NO_SERVICE" -eq 1 ]; then
    log "[dry-run] copy the binary to $BIN, skip service registration (--no-service)"
  else
    log "[dry-run] run the downloaded binary: ovp-agent install --hub $HUB (token not shown), service manager: $INIT"
    if [ "$INIT" = systemd ]; then
      log "[dry-run] make /opt/ovp-agent and the binary root's, and register the upgrade helper units ovp-agent-upgrade.path and ovp-agent-upgrade.service"
    fi
    if [ "$ENABLE_DOCKER" = 1 ] || [ "$ENABLE_SMART" = 1 ]; then
      log "[dry-run] grant the service the opted-in privileges (--enable-docker/--enable-smart; root-equivalent)"
    fi
    if [ "$ENABLE_DOCKER" = 0 ] || [ "$ENABLE_SMART" = 0 ]; then
      log "[dry-run] take back the privileges named by --disable-docker/--disable-smart"
    fi
    case "$PROBE_WRITE" in
      1) log "[dry-run] let multistep probes send write requests (--probe-write)" ;;
      0) log "[dry-run] limit multistep probes to GET and HEAD (--probe-write=false)" ;;
    esac
  fi
  exit 0
fi

need_root
pick_tools
# Refuses an unverified https download, or warns about it, before anything
# is fetched (the hub's SHA256SUMS is fetched with its errors hidden).
choose_fetch "$HUB/"

trap cleanup EXIT
trap 'exit 1' HUP INT TERM
make_tmp

if ! from_hub; then
  log "could not get ovp-agent for ${OS}_${ARCH} from the hub; trying GitHub"
  from_github || die "could not download ovp-agent for ${OS}_${ARCH}"
fi

check_elf "$TMP/ovp-agent"
chmod 0755 "$TMP/ovp-agent"
# tar run as root keeps the owner recorded in the archive, and "ovp-agent
# install" run as root refuses a binary that root does not own.
if [ "$(id -u)" -eq 0 ]; then
  chown 0:0 "$TMP/ovp-agent" || die "could not give the downloaded binary to root"
fi
OVP_TOKEN='' OVP_ENROLL_TOKEN='' "$TMP/ovp-agent" version >/dev/null 2>&1 ||
  die "the downloaded binary does not run here ($OS/$ARCH); if $TMP is mounted noexec, set TMPDIR to another directory"

if [ "$NO_SERVICE" -eq 1 ]; then
  place_binary
  log "installed $BIN; skipping service registration (--no-service)"
  exit 0
fi

# "ovp-agent install" copies the binary to its final location, sets the
# owner and registers the service. The tokens go through OVP_TOKEN and
# OVP_ENROLL_TOKEN, set for this one command only: unlike the command line,
# a process's environment is not visible to other users. An empty value
# counts as unset.
set -- install --hub "$HUB"
[ -z "$NAME" ] || set -- "$@" --name "$NAME"
[ -z "$MIRROR" ] || set -- "$@" --github-mirror "$MIRROR"
# Revoking goes through here too: this fresh, root-owned download is the
# trusted way to run "ovp-agent install" as root.
case "$ENABLE_DOCKER" in
  1) set -- "$@" --enable-docker ;;
  0) set -- "$@" --enable-docker=false ;;
esac
case "$ENABLE_SMART" in
  1) set -- "$@" --enable-smart ;;
  0) set -- "$@" --enable-smart=false ;;
esac
case "$PROBE_WRITE" in
  1) set -- "$@" --probe-write ;;
  0) set -- "$@" --probe-write=false ;;
esac
OVP_TOKEN="$TOKEN" OVP_ENROLL_TOKEN="$ENROLL" "$TMP/ovp-agent" "$@" ||
  die "ovp-agent install failed"
log "ovp-agent is registered with $INIT and will appear on the hub within 30 seconds"
