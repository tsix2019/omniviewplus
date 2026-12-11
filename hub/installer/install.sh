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
TOKEN=''
ENROLL=''
NAME=''
MIRROR=''
NO_SERVICE=0
UNINSTALL=0
DRY_RUN=0
TMP=''
OS=''
ARCH=''
INIT=''
FETCH_TOOL=''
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
  --uninstall           remove the service and the binary
  --dry-run             print what would be done without changing anything
  -h, --help            show this help
EOF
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
    --uninstall) UNINSTALL=1; shift ;;
    --dry-run) DRY_RUN=1; shift ;;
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

# Prints byte 6 of /bin/sh's ELF header: 1 = little endian, 2 = big endian.
elf_endian() {
  b=$(dd if=/bin/sh bs=1 skip=5 count=1 2>/dev/null | od -An -tu1 2>/dev/null | tr -d ' \n') || b=''
  if [ -z "$b" ]; then
    b=$(dd if=/bin/sh bs=1 skip=5 count=1 2>/dev/null | hexdump -e '1/1 "%d"' 2>/dev/null) || b=''
  fi
  printf '%s' "$b"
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

# Chooses the download and the SHA-256 tool up front, so that a missing tool
# stops the script before anything is downloaded. Verification is never skipped.
pick_tools() {
  if command -v curl >/dev/null 2>&1; then
    FETCH_TOOL=curl
  elif command -v wget >/dev/null 2>&1; then
    FETCH_TOOL=wget
  elif command -v uclient-fetch >/dev/null 2>&1; then
    FETCH_TOOL=uclient-fetch
  else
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

# fetch URL DEST
# curl keeps an https download on https across redirects; wget and
# uclient-fetch cannot be told to, which the SHA-256 check covers for the
# binary itself.
fetch() {
  case "$FETCH_TOOL" in
    curl)
      case "$1" in
        https://*) curl -fsSL --proto '=https' --proto-redir '=https' -o "$2" "$1" ;;
        *) curl -fsSL --proto '=http,https' -o "$2" "$1" ;;
      esac
      ;;
    wget) wget -q -O "$2" "$1" ;;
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

# Prints the path of an installed ovp-agent, if there is one.
find_installed() {
  if [ -n "${OVP_INSTALL_DIR:-}" ]; then
    set -- "$BIN"
  else
    set -- /opt/ovp-agent/ovp-agent /usr/local/bin/ovp-agent /usr/bin/ovp-agent
  fi
  for f in "$@"; do
    if [ -x "$f" ]; then
      printf '%s' "$f"
      return 0
    fi
  done
  return 1
}

# remove_known PATH: deletes PATH if it is a regular file or a symlink.
remove_known() {
  if [ -L "$1" ] || [ -f "$1" ]; then
    rm -f "$1" || die "could not remove $1"
  fi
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
  if [ -n "$TMP" ]; then
    rm -rf "$TMP"
  fi
}

# place_binary: copies the verified binary to $BIN with mode 0755; run as
# root it belongs to root:0. A directory every user can write to is refused.
place_binary() {
  mkdir -p "$INSTALL_DIR" || die "could not create $INSTALL_DIR"
  is_root=0
  [ "$(id -u)" -ne 0 ] || is_root=1
  if [ "$is_root" -eq 1 ]; then
    if [ -n "$(find "$INSTALL_DIR/." -prune -perm -0002 -print 2>/dev/null)" ]; then
      die "$INSTALL_DIR is writable by every user; refusing to put a root-owned binary there"
    fi
    if [ -n "$(find "$INSTALL_DIR/." -prune -perm -0020 -print 2>/dev/null)" ]; then
      log "warning: $INSTALL_DIR is group-writable; members of its group can replace $BIN"
    fi
  fi
  if [ -d "$BIN" ] && [ ! -L "$BIN" ]; then
    die "$BIN is a directory"
  fi
  rm -f "$BIN.new" || die "could not remove $BIN.new"
  cp "$TMP/ovp-agent" "$BIN.new" || die "could not copy the binary to $BIN.new"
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
elif [ "$INIT" = procd ]; then
  INSTALL_DIR=/usr/bin
else
  INSTALL_DIR=/usr/local/bin
fi
BIN="$INSTALL_DIR/ovp-agent"

if [ "$UNINSTALL" -eq 1 ]; then
  installed=$(find_installed) || installed=''
  if [ "$DRY_RUN" -eq 1 ]; then
    log "[dry-run] ${installed:-ovp-agent (not found)} uninstall"
    log "[dry-run] remove leftover ovp-agent files"
    exit 0
  fi
  need_root
  if [ -n "$installed" ]; then
    "$installed" uninstall || log "removing the service reported an error; continuing"
  fi
  # Only the agent's own files and symlinks, at fixed paths, are removed.
  if [ -n "${OVP_INSTALL_DIR:-}" ]; then
    remove_known "$BIN"
  else
    remove_known /usr/local/bin/ovp-agent
    remove_known /usr/bin/ovp-agent
    remove_known /opt/ovp-agent/ovp-agent
    remove_known /opt/ovp-agent/ovp-agent.bak
    rmdir /opt/ovp-agent 2>/dev/null || true
  fi
  log "ovp-agent removed"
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
  log "[dry-run] if the hub has none: $(github_base)/"
  log "[dry-run] verify SHA-256"
  if [ "$NO_SERVICE" -eq 1 ]; then
    log "[dry-run] copy the binary to $BIN, skip service registration (--no-service)"
  else
    log "[dry-run] run the downloaded binary: ovp-agent install --hub $HUB (token not shown), service manager: $INIT"
  fi
  exit 0
fi

need_root
pick_tools

trap cleanup EXIT
trap 'exit 1' HUP INT TERM
make_tmp

if ! from_hub; then
  log "the hub has no ovp-agent for ${OS}_${ARCH}; trying GitHub Releases"
  from_github || die "could not download ovp-agent for ${OS}_${ARCH}"
fi

chmod 0755 "$TMP/ovp-agent"
"$TMP/ovp-agent" version >/dev/null 2>&1 ||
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
# counts as unset, which also keeps a stale OVP_TOKEN in the caller's
# environment from being picked up.
set -- install --hub "$HUB"
[ -z "$NAME" ] || set -- "$@" --name "$NAME"
[ -z "$MIRROR" ] || set -- "$@" --github-mirror "$MIRROR"
OVP_TOKEN="$TOKEN" OVP_ENROLL_TOKEN="$ENROLL" "$TMP/ovp-agent" "$@" ||
  die "ovp-agent install failed"
log "ovp-agent is registered with $INIT and will appear on the hub within 30 seconds"
