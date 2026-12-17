#!/bin/sh
# OmniViewPlus agent installer for Linux, macOS and FreeBSD.
# POSIX sh: runs under dash and busybox ash (OpenWrt, Alpine).
#
#   curl -fsSL https://<hub>/install.sh | sh -s -- --hub https://<hub> --token <token>
#
# On OpenWrt the agent is installed from the signed OmniViewPlus package
# feed with opkg or apk; --no-feed installs the plain binary instead.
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
#   On FreeBSD, whose base system has neither curl nor wget, /usr/bin/fetch
#   is used: fetch(3) verifies certificates unless SSL_NO_VERIFY_PEER or
#   SSL_NO_VERIFY_HOSTNAME is set, and neither reaches it from here.
# - From the OpenWrt package feed: opkg and apk check every index and package
#   against the feed's public key, and that key is used only if its SHA-256
#   equals the value pinned in this script (FEED_USIGN_SHA256,
#   FEED_APK_SHA256). The trust is anchored in this script, not in the key
#   the feed serves.
#
# Test hooks, for the repository's own tests only; never set them on a real
# install. Each one logs a line when it changes what the script does.
#   OVP_INSTALL_DIR  put the binary there and do not require root; with
#                    --uninstall only that binary is removed, and the service
#                    and /opt/ovp-agent are left alone. Without OVP_TEST_ROOT
#                    OpenWrt is not looked for.
#   OVP_TEST_ROOT    with OVP_INSTALL_DIR: look for OpenWrt and the service
#                    manager, install from the feed and, with --uninstall,
#                    remove the service files, /opt/ovp-agent and the
#                    OpenWrt files below this existing absolute directory
#                    (one that does not resolve to /) instead of below /.
#                    FreeBSD's /usr/bin/fetch is looked for below it too.
#                    The tests put fake opkg, apk, uci, fetch and init
#                    scripts there and on PATH.
#   OVP_TEST_FEED_USIGN_SHA256, OVP_TEST_FEED_APK_SHA256
#                    trust the OpenWrt feed key with this SHA-256 instead of
#                    the pinned one, for feeds signed with throwaway keys
#                    (logged as a WARNING on stderr)
#   OVP_TEST_FEED_HTTP=1
#                    accept an http:// --feed-url, for a test feed on the
#                    local machine (logged as a WARNING on stderr)
set -eu
umask 022
LC_ALL=C
export LC_ALL
# Every variable this script sets, so that none keeps a value or the export
# flag from the caller's environment: an exported TOKEN or batch would
# otherwise carry the token to every command run below (m3).
unset ARCH BIN CARRIED CARRY_TOKEN CFG_MODE CFG_MOVED DRY_RUN ENABLE_DOCKER ENABLE_JOURNAL ENABLE_SMART \
  ENROLL FEED FEED_APK_SHA256 FEED_DEFAULT FEED_PENDING FEED_PIN \
  FEED_PLACEHOLDER FEED_URL FEED_URL_GIVEN FEED_USIGN_SHA256 FETCH_TOOL \
  GRANT HAVE_BSDFETCH HAVE_CURL HAVE_UCLIENT HUB HUB_DEFAULT INIT INSECURE INSECURE_WARNED \
  INSTALL_DIR KEY_FP LEGACY_ENABLED LEGACY_RUNNING LEGACY_STOPPED MIRROR \
  NAME NO_FEED NO_SERVICE OPENWRT OS PKG PKGS PKG_ARCH PLACING PM \
  PROBE_WRITE PURGE REPO ROLLBACK ROOT SERIES SHA_TOOL TAKEOVER TMP TOKEN \
  UNINSTALL WGET_KIND b back base batch bin brew_cmd brew_name c cfg \
  cleanup_rc conf d data dir f file foreign fp got gw h hdr helper_path \
  helper_service hook hook_value hub_authority info init initscript is_root \
  key lcfg left legacy line link_target lt m machine me mine n new old p pkgs \
  plist pm_bits rcd rnd root sig svc_uid unit v want wget_version ww

# Filled in by the hub when it serves this script (the hub only fills in an
# address made of URL-safe characters); empty when run from a plain copy.
HUB_DEFAULT='@@HUB_URL@@'
case "$HUB_DEFAULT" in @@*) HUB_DEFAULT='' ;; esac

REPO='tsix2019/omniviewplus'
FEED_DEFAULT='https://tsix2019.github.io/omniviewplus/openwrt'
# The pinned keys of the OpenWrt package feed (P3-f): the SHA-256 of the
# public key files omniviewplus-usign.pub (opkg) and omniviewplus-apk.pem
# (apk) in packaging/openwrt/keys/, which the feed serves from its root.
# All zeros is the placeholder until the maintainer generates the keys
# (docs/maintainers/openwrt-feed.md): no key matches it, so the feed is not
# used and OpenWrt gets the plain binary, or, with --feed-url, the script
# stops.
FEED_USIGN_SHA256='0000000000000000000000000000000000000000000000000000000000000000'
FEED_APK_SHA256='0000000000000000000000000000000000000000000000000000000000000000'
FEED_PLACEHOLDER='0000000000000000000000000000000000000000000000000000000000000000'
# Where --no-service puts the binary. When a service is registered,
# "ovp-agent install" copies itself to its own location instead
# (/opt/ovp-agent on systemd and OpenRC). Set after the system is detected.
INSTALL_DIR=''
BIN=''

HUB=''
# Taken from the environment unless --token or --enroll-token is given.
TOKEN="${OVP_TOKEN:-}"
ENROLL="${OVP_ENROLL_TOKEN:-}"
# The values are kept in TOKEN and ENROLL. Unset, they no longer reach every
# command this script runs (opkg, apk and their package scripts, uci); the
# agent gets them for its one "install" call below.
unset OVP_TOKEN OVP_ENROLL_TOKEN
NAME=''
MIRROR=''
FEED_URL=''
FEED_URL_GIVEN=0
NO_SERVICE=0
NO_FEED=0
PURGE=0
# '' = not given (the agent keeps the stored choice), 1 = grant, 0 = revoke.
ENABLE_DOCKER=''
ENABLE_SMART=''
ENABLE_JOURNAL=''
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
# FreeBSD's /usr/bin/fetch (pick_tools).
HAVE_BSDFETCH=0
WGET_KIND=''
INSECURE_WARNED=0
PLACING=''
SHA_TOOL=''
# Prefix of every system path that is looked at or changed: '' on a real
# system, the OVP_TEST_ROOT directory in the tests.
ROOT=''
OPENWRT=0
PM=''       # opkg or apk
SERIES=''   # feed directory: 24.10 (opkg) or 25.12 (apk)
PKG_ARCH='' # OpenWrt package architecture, e.g. mipsel_24kc
FEED=0      # 1: install from the OpenWrt package feed
FEED_PIN='' # SHA-256 the feed key must have
KEY_FP=''   # usign fingerprint of the feed key (opkg), names its key file
PKGS=''     # the packages to install from the feed
# The takeover of a script install (openwrt_leave_binary_install): what it
# moved aside, so that a failed package install can put it back.
TAKEOVER=''
ROLLBACK=0
LEGACY_ENABLED=0
LEGACY_RUNNING=0
LEGACY_STOPPED=0
CFG_MOVED=0
CFG_MODE=''
CARRIED=''
# The script install's device token, from the token: line of its
# config.yaml, for openwrt_configure to put into UCI (openwrt_legacy_token).
CARRY_TOKEN=''
# The feed was added by this run and is to be removed again if the run
# stops before the package's agent is installed.
FEED_PENDING=0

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
                        (on OpenWrt: not the packages either)
  --no-feed             OpenWrt: install the plain binary and its own service
                        instead of the packages from the OmniViewPlus feed
  --feed-url URL        OpenWrt: the package feed to use instead of
                        https://tsix2019.github.io/omniviewplus/openwrt
                        (its key must still be the pinned one)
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
  --enable-journal      let the agent read the system journal (systemd only:
                        the service joins the systemd-journal group, so it
                        can read every system log). The hub may ask for the
                        logs only where OVP_SYSTEM_LOGS=true is set. Kept in
                        the configuration file like the two above
  --disable-journal     take the grant back (same as --enable-journal=false)
  --probe-write         let multistep probes send POST, PUT and DELETE
                        requests, request bodies and extracted values to the
                        targets the probe allowlist permits (off by default:
                        GET and HEAD only). Kept in the configuration file
                        (on OpenWrt the UCI option probe_write);
                        --probe-write=false turns it off again
  --uninstall           remove the service and the binary; the installed
                        binary is not run, and the configuration file, the
                        state directory and the service user are kept.
                        OpenWrt: remove the packages and the feed, and keep
                        /etc/config/omniviewplus and /etc/omniviewplus
  --purge               OpenWrt, with --uninstall: remove those too, and
                        /etc/ovp-agent (the device token is lost)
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
    --feed-url) need_value "$1" $#; FEED_URL="$2"; FEED_URL_GIVEN=1; shift 2 ;;
    --feed-url=*) FEED_URL="${1#*=}"; FEED_URL_GIVEN=1; shift ;;
    --no-service) NO_SERVICE=1; shift ;;
    --no-feed) NO_FEED=1; shift ;;
    --enable-docker) ENABLE_DOCKER=1; shift ;;
    --enable-docker=*) grant_value --enable-docker "${1#*=}"; ENABLE_DOCKER=$GRANT; shift ;;
    --disable-docker) ENABLE_DOCKER=0; shift ;;
    --enable-smart) ENABLE_SMART=1; shift ;;
    --enable-smart=*) grant_value --enable-smart "${1#*=}"; ENABLE_SMART=$GRANT; shift ;;
    --disable-smart) ENABLE_SMART=0; shift ;;
    --enable-journal) ENABLE_JOURNAL=1; shift ;;
    --enable-journal=*) grant_value --enable-journal "${1#*=}"; ENABLE_JOURNAL=$GRANT; shift ;;
    --disable-journal) ENABLE_JOURNAL=0; shift ;;
    --probe-write) PROBE_WRITE=1; shift ;;
    --probe-write=*) grant_value --probe-write "${1#*=}"; PROBE_WRITE=$GRANT; shift ;;
    --uninstall) UNINSTALL=1; shift ;;
    --purge) PURGE=1; shift ;;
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
[ -n "$FEED_URL" ] || FEED_URL="$FEED_DEFAULT"
FEED_URL="${FEED_URL%/}"
if [ "$PURGE" -eq 1 ] && [ "$UNINSTALL" -eq 0 ]; then
  die "--purge goes with --uninstall"
fi

detect_os() {
  case "$(uname -s)" in
    Linux) OS=linux ;;
    Darwin) OS=darwin ;;
    FreeBSD) OS=freebsd ;;
    *) die "unsupported operating system: $(uname -s) (on Windows use install.ps1)" ;;
  esac
}

# file_head FILE [COUNT]
# Prints the first COUNT (default six) bytes of FILE as decimal numbers
# separated by single spaces, e.g. "127 69 76 70 2 1" for a 64-bit
# little-endian ELF file.
file_head() {
  n=${2:-6}
  b=$(dd if="$1" bs=1 count="$n" 2>/dev/null | od -An -tu1 2>/dev/null) || b=''
  if [ -z "$b" ]; then
    b=$(dd if="$1" bs=1 count="$n" 2>/dev/null | hexdump -v -e '1/1 "%u "' 2>/dev/null) || b=''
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
# On Linux and FreeBSD the agent is an ELF executable; anything else is
# refused before it is run. On MIPS its byte order must match the one
# detected. The OS ABI byte of the ELF identification (the eighth) tells the
# two systems' binaries apart: FreeBSD could run a Linux binary through its
# Linux emulation, and Linux does not look at the byte. Go marks FreeBSD
# binaries 9 and Linux ones 0 (System V); 3 (GNU) is Linux too.
check_elf() {
  case "$OS" in
    linux | freebsd) ;;
    *) return 0 ;;
  esac
  if ! command -v od >/dev/null 2>&1 && ! command -v hexdump >/dev/null 2>&1; then
    die "need od or hexdump to check the downloaded ovp-agent"
  fi
  data=$(elf_data "$1") || data=''
  [ -n "$data" ] || die "the downloaded ovp-agent is not an ELF executable"
  case "$ARCH" in
    mips) [ "$data" = 2 ] || die "the downloaded ovp-agent is not a big-endian MIPS executable" ;;
    mipsle) [ "$data" = 1 ] || die "the downloaded ovp-agent is not a little-endian MIPS executable" ;;
  esac
  # Magic, class (1 or 2: 32 or 64 bits), byte order, version 1, OS ABI.
  hdr=$(file_head "$1" 8) || hdr=''
  if [ "$OS" = freebsd ]; then
    # Only amd64 is built: 64 bits, little endian.
    [ "$hdr" = '127 69 76 70 2 1 1 9' ] || die "the downloaded ovp-agent is not a 64-bit FreeBSD executable"
  else
    case "$hdr" in
      '127 69 76 70 '[12]' '[12]' 1 '[03]) ;;
      *) die "the downloaded ovp-agent is not a Linux executable" ;;
    esac
  fi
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
  if [ "$OS" = freebsd ] && [ "$ARCH" != amd64 ]; then
    die "unsupported architecture on FreeBSD: $machine (only amd64 is built)"
  fi
}

# The files looked at are below ROOT, like OpenWrt's (A15).
detect_init() {
  if [ "$OS" = darwin ]; then
    INIT=launchd
  elif [ "$OS" = freebsd ]; then
    INIT=rcd
  elif [ -d "$ROOT/run/systemd/system" ]; then
    INIT=systemd
  elif [ -x "$ROOT/sbin/procd" ] || [ -f "$ROOT/etc/openwrt_release" ]; then
    INIT=procd
  elif command -v rc-service >/dev/null 2>&1 || [ -x "$ROOT/sbin/openrc-run" ]; then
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
  # FreeBSD's fetch(1), by its full path: "command -v fetch" would find the
  # shell function of that name below. ROOT is '' outside the tests.
  if [ "$OS" = freebsd ] && [ -f "$ROOT/usr/bin/fetch" ] && [ -x "$ROOT/usr/bin/fetch" ]; then
    HAVE_BSDFETCH=1
  fi
  if [ "$HAVE_CURL" -eq 0 ] && [ -z "$WGET_KIND" ] && [ "$HAVE_UCLIENT" -eq 0 ] && [ "$HAVE_BSDFETCH" -eq 0 ]; then
    if [ "$OS" = freebsd ]; then
      die "need curl, wget, uclient-fetch or fetch to download files"
    fi
    die "need curl, wget or uclient-fetch to download files"
  fi
  if command -v sha256sum >/dev/null 2>&1; then
    SHA_TOOL=sha256sum
  elif command -v shasum >/dev/null 2>&1; then
    SHA_TOOL=shasum
  elif [ "$OS" = freebsd ] && command -v sha256 >/dev/null 2>&1; then
    # FreeBSD's sha256(1); FreeBSD 14 also has sha256sum.
    SHA_TOOL=sha256
  elif command -v openssl >/dev/null 2>&1; then
    SHA_TOOL=openssl
  elif [ "$OS" = freebsd ]; then
    die "need sha256sum, shasum, sha256 or openssl to verify downloads"
  else
    die "need sha256sum, shasum or openssl to verify downloads"
  fi
}

# choose_fetch URL
# Sets FETCH_TOOL for URL. For https only tools that verify the server's
# certificate are used: curl, GNU wget, then uclient-fetch (OpenWrt; it
# verifies through ustream-ssl and needs ca-certificates), then FreeBSD's
# fetch (bsdfetch; fetch(3) verifies against the system's trust store by
# default). BusyBox wget is refused for https unless --insecure-download is
# given.
choose_fetch() {
  case "$1" in
    https://*)
      if [ "$HAVE_CURL" -eq 1 ]; then
        FETCH_TOOL=curl
      elif [ "$WGET_KIND" = gnu ]; then
        FETCH_TOOL=wget
      elif [ "$HAVE_UCLIENT" -eq 1 ]; then
        FETCH_TOOL=uclient-fetch
      elif [ "$HAVE_BSDFETCH" -eq 1 ]; then
        FETCH_TOOL=bsdfetch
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
      elif [ "$HAVE_UCLIENT" -eq 1 ]; then
        FETCH_TOOL=uclient-fetch
      else
        FETCH_TOOL=bsdfetch
      fi
      ;;
  esac
}

# fetch URL DEST
# curl keeps an https download on https across redirects (-g: IPv6 literals
# in brackets are not globs); wget, uclient-fetch and FreeBSD's fetch cannot
# be told to, which the SHA-256 check covers for the binary itself. fetch(1)
# runs without SSL_NO_VERIFY_PEER and SSL_NO_VERIFY_HOSTNAME, which would
# turn its certificate check off whatever their value.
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
    bsdfetch)
      (
        unset SSL_NO_VERIFY_PEER SSL_NO_VERIFY_HOSTNAME
        exec "$ROOT/usr/bin/fetch" -q -o "$2" "$1"
      )
      ;;
    *) die "no download tool" ;;
  esac
}

# sha256_of FILE
# The file is read from stdin so that its name never reaches the output.
sha256_of() {
  case "$SHA_TOOL" in
    sha256sum) sha256sum <"$1" | cut -d ' ' -f 1 ;;
    shasum) shasum -a 256 <"$1" | cut -d ' ' -f 1 ;;
    sha256) sha256 -q <"$1" ;;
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

# verify FILE WANT_HEX [MESSAGE]
# MESSAGE replaces the error for a mismatch.
# Exits on any failure: a download that does not verify is never used and
# never replaced by one from another source.
verify() {
  is_hex64 "$2" || die "invalid checksum for $(basename "$1")"
  got=$(sha256_of "$1") || got=''
  got=$(printf '%s' "$got" | tr 'A-F' 'a-f')
  is_hex64 "$got" || die "could not compute the SHA-256 of $(basename "$1") with $SHA_TOOL"
  [ "$got" = "$2" ] || die "${3:-SHA-256 mismatch for $(basename "$1"): want $2, got $got}"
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

# brew_owner PATH: on macOS, when PATH is a symlink into Homebrew's tree
# (<prefix>/Caskroom/<cask>/... or <prefix>/Cellar/<formula>/...), prints
# the brew command that removes that cask or formula; fails otherwise. On an
# Intel Mac Homebrew links its ovp-agent at /usr/local/bin/ovp-agent, the
# agent's own path there, and that link is Homebrew's to replace or remove.
brew_owner() {
  [ "$OS" = darwin ] && [ -L "$1" ] || return 1
  link_target=$(readlink "$1") || return 1
  case "$link_target" in
    */Caskroom/*) brew_name=${link_target#*/Caskroom/}; brew_cmd='brew uninstall --cask' ;;
    */Cellar/*) brew_name=${link_target#*/Cellar/}; brew_cmd='brew uninstall' ;;
    *) return 1 ;;
  esac
  brew_name=${brew_name%%/*}
  case "$brew_name" in
    '' | *[!A-Za-z0-9@._+-]*) brew_name='<name>' ;;
  esac
  printf '%s %s\n' "$brew_cmd" "$brew_name"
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
# rest is removed. FreeBSD's rc.d script is stopped through service(8),
# which runs the script, root's file, and not the agent.
remove_service() {
  unit="$1/etc/systemd/system/ovp-agent.service"
  helper_path="$1/etc/systemd/system/ovp-agent-upgrade.path"
  helper_service="$1/etc/systemd/system/ovp-agent-upgrade.service"
  initscript="$1/etc/init.d/ovp-agent"
  plist="$1/Library/LaunchDaemons/com.tsix2019.omniviewplus.agent.plist"
  rcd="$1/usr/local/etc/rc.d/ovp_agent"
  # The rc.d script is FreeBSD's: elsewhere a file at that path is not the
  # agent's service, and service(8) and sysrc(8) are not run.
  if [ "$OS" = freebsd ] && { [ -f "$rcd" ] || [ -L "$rcd" ]; }; then
    # onestop stops it also when rc.conf no longer enables it.
    try service ovp_agent onestop
    try sysrc -x ovp_agent_enable
    remove_known "$rcd"
    log "removed the rc.d service"
  fi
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
  if [ "$OS" = freebsd ]; then
    # FreeBSD's su has no -s (it sets a MAC label there), and the service
    # user's shell is nologin: -m runs root's own shell instead, csh before
    # FreeBSD 14, and keeps the working directory; -f keeps csh from reading
    # root's .cshrc. So the command has no globs or quotes, and means the
    # same to sh and csh (csh passes {} on unchanged).
    (cd "$1" && su -f -m ovp-agent -c 'exec find . -mindepth 1 -maxdepth 1 -exec rm -rf -- {} +') ||
      log "removing the contents of $1 as the ovp-agent user reported an error"
  else
    (cd "$1" && su -s /bin/sh -c 'rm -rf -- ./* ./.[!.]* ./..?*' ovp-agent) ||
      log "removing the contents of $1 as the ovp-agent user reported an error"
  fi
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

# set_test_root: sets ROOT from the OVP_TEST_ROOT test hook, which counts
# only together with OVP_INSTALL_DIR (see the top of the script).
set_test_root() {
  [ -n "${OVP_INSTALL_DIR:-}" ] && [ -n "${OVP_TEST_ROOT:-}" ] || return 0
  case "$OVP_TEST_ROOT" in
    /*) ;;
    *) die "OVP_TEST_ROOT must be an absolute path" ;;
  esac
  # Resolve it, so that //, /./, /tmp/.. or a symlink cannot stand for /.
  ROOT=$(cd -P -- "$OVP_TEST_ROOT" 2>/dev/null && pwd -P) ||
    die "OVP_TEST_ROOT must be an existing directory"
  case "$ROOT" in
    *[!/]*) ;;
    *) die "OVP_TEST_ROOT must not be /" ;;
  esac
  log "test hook OVP_TEST_ROOT: the system files are below $ROOT"
}

# uninstall_agent: the --uninstall steps. Test hooks (see the top of the
# script): with OVP_INSTALL_DIR only $BIN is removed and the service is left
# alone, unless OVP_TEST_ROOT is set too, which puts every system path below
# that directory (ROOT).
uninstall_agent() {
  root="$ROOT"
  if [ -n "${OVP_INSTALL_DIR:-}" ]; then
    remove_known "$BIN"
    if [ -z "$root" ]; then
      log "test hook OVP_INSTALL_DIR: only $BIN was removed; the service and /opt/ovp-agent were left alone"
      return 0
    fi
    log "test hook OVP_TEST_ROOT: removing the service and the files below $root"
  fi
  remove_service "$root"
  # Only the agent's own files and symlinks, at fixed paths, are removed;
  # Homebrew's link on macOS is Homebrew's.
  if brew_owner "$root/usr/local/bin/ovp-agent" >/dev/null; then
    log "$root/usr/local/bin/ovp-agent is Homebrew's link to its ovp-agent and was left alone"
  else
    remove_known "$root/usr/local/bin/ovp-agent"
  fi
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
  cleanup_rc=$?
  # Nothing may cut the clean-up short, the rollback above all: a second
  # Ctrl-C would leave the old service down and the feed in place (RR-2).
  trap '' HUP INT TERM
  if [ -n "$PLACING" ]; then
    rm -f "$PLACING"
  fi
  # A takeover whose package install did not finish (see openwrt_install),
  # or a feed added by a run that stopped before the install.
  if [ "$ROLLBACK" -eq 1 ]; then
    openwrt_rollback
  elif [ "$FEED_PENDING" -eq 1 ]; then
    FEED_PENDING=0
    (openwrt_drop_feeds) || true
  fi
  if [ -n "$TMP" ]; then
    rm -rf "$TMP"
  fi
  exit "$cleanup_rc"
}

# place_binary: copies the verified binary to $BIN with mode 0755; run as
# root it belongs to root:0. A directory every user can write to is refused,
# and so is one whose permissions cannot be checked.
place_binary() {
  # Replacing Homebrew's link would break brew upgrade; there is no --force.
  if brew_cmd=$(brew_owner "$BIN"); then
    die "$BIN is Homebrew's link to its ovp-agent; remove it from Homebrew first ($brew_cmd; Homebrew provides only the command-line tool), then run this script again"
  fi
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

# ---------------------------------------------------------------- OpenWrt --
# On OpenWrt the packages omniviewplus-agent (and luci-app-omniviewplus when
# LuCI is installed) come from the OmniViewPlus feed: opkg on 24.10 and
# older, apk from 25.12 on. The feed directory is picked by the package
# manager, not by the release: the packages hold a static binary, scripts
# and JavaScript, so 23.05, ImmortalWrt and iStoreOS can use them too.
#
# The agent runs as root under procd, and every path used here
# (/etc/config/omniviewplus, /etc/omniviewplus, /etc/ovp-agent,
# /var/run/ovp-agent, /usr/bin) belongs to root: no service user owns
# anything that root deletes or reads below. If the package ever runs the
# agent as its own user, these steps must go through remove_owned_dir.

# Prints DISTRIB_ARCH from /etc/openwrt_release, which is not run.
openwrt_release_arch() {
  sed -n "s/^DISTRIB_ARCH=['\"]\{0,1\}\([^'\"]*\)['\"]\{0,1\}\$/\1/p" "$ROOT/etc/openwrt_release" | head -n 1
}

# openwrt_detect: sets OPENWRT, PM, SERIES and PKG_ARCH. PM stays empty
# when there is neither apk nor opkg.
openwrt_detect() {
  OPENWRT=1
  if command -v apk >/dev/null 2>&1 && [ -d "$ROOT/etc/apk" ]; then
    PM=apk
    SERIES=25.12
    PKG_ARCH=$(apk --print-arch 2>/dev/null) || PKG_ARCH=''
  elif command -v opkg >/dev/null 2>&1; then
    PM=opkg
    SERIES=24.10
  fi
  [ -n "$PKG_ARCH" ] || PKG_ARCH=$(openwrt_release_arch) || PKG_ARCH=''
  # It becomes part of a URL and of file contents.
  case "$PKG_ARCH" in
    *[!A-Za-z0-9_-]*) PKG_ARCH='' ;;
  esac
}

# openwrt_unsupported: the feed has no package for this target (P3-s): the
# package's DEPENDS leave out ARMv7 without an FPU and x86 without SSE2.
# OpenWrt names its ARM package architectures after the FPU: one without
# "_vfp" or "_neon" has none (arm_cortex-a9 of bcm53xx). i386_pentium-mmx
# is x86 legacy and geode. This only decides about the feed; whether the
# plain binary runs is checked on the CPU itself (openwrt_check_cpu).
openwrt_unsupported() {
  case "$PKG_ARCH" in
    arm_*_vfp* | arm_*_neon*) return 1 ;;
    arm_*) return 0 ;;
    i386_pentium-mmx) return 0 ;;
  esac
  return 1
}

# openwrt_pkg_owned: the omniviewplus-agent package is installed. Its
# marker file says so without asking the package manager; ovp-agent goes by
# the same file.
openwrt_pkg_owned() {
  m="$ROOT/usr/share/ovp-agent/install-type"
  [ -f "$m" ] && [ ! -L "$m" ] || return 1
  [ "$(cat "$m" 2>/dev/null)" = package ]
}

# openwrt_no_binary_over_package: the plain binary would replace the
# package's /usr/bin/ovp-agent and add a second service.
openwrt_no_binary_over_package() {
  if [ "$OPENWRT" -eq 1 ] && openwrt_pkg_owned; then
    die "the omniviewplus-agent package is installed, so the plain binary is not installed over it; update the package with ${PM:-the package manager}, or remove it first with install.sh --uninstall"
  fi
}

# is_state FILE: a non-empty regular file, not a symlink.
is_state() {
  [ -f "$1" ] && [ ! -L "$1" ] && [ -s "$1" ]
}

# openwrt_uci_token: /etc/config/omniviewplus holds a device token. The
# value is only tested for being empty, never shown.
openwrt_uci_token() {
  [ -f "$ROOT/etc/config/omniviewplus" ] && [ ! -L "$ROOT/etc/config/omniviewplus" ] || return 1
  [ -n "$(openwrt_uci get omniviewplus.main.token 2>/dev/null)" ]
}

# openwrt_legacy_token: the script install's /etc/ovp-agent/config.yaml,
# root's file, has a device token. "ovp-agent install" writes it as one
# top-level "token:" line, plain or quoted. It is read by the shell itself
# into CARRY_TOKEN, and only a value is_token accepts: openwrt_configure
# then puts it into UCI through its here-document, so it never reaches a
# command line or an environment. Only a regular file is read, without
# following a symlink; a file with two token lines counts as none.
openwrt_legacy_token() {
  CARRY_TOKEN=''
  lcfg="$ROOT/etc/ovp-agent/config.yaml"
  if [ -L "$ROOT/etc/ovp-agent" ] || [ -L "$lcfg" ] || [ ! -f "$lcfg" ] || [ ! -r "$lcfg" ]; then
    return 1
  fi
  lt=''
  n=0
  while IFS= read -r line || [ -n "$line" ]; do
    case "$line" in
      token:*)
        lt=${line#token:}
        n=$((n + 1))
        ;;
    esac
  done <"$lcfg"
  [ "$n" -eq 1 ] || return 1
  lt=${lt#"${lt%%[![:space:]]*}"}
  lt=${lt%"${lt##*[![:space:]]}"}
  case "$lt" in
    \"*\") lt=${lt#\"} && lt=${lt%\"} ;;
    \'*\') lt=${lt#\'} && lt=${lt%\'} ;;
  esac
  is_token "$lt" || return 1
  CARRY_TOKEN=$lt
}

# openwrt_enrolled: the router already has a device token (P3-u, I-1): the
# package's, in its state file (an enrollment token was used) or in
# /etc/config/omniviewplus (a device token was used), or else the script
# install's, which the package takes over: its state file, or the token:
# line of its config.yaml, which is then carried into UCI. The package's
# own token comes first, as openwrt_carry_state keeps the package's files.
# No token is ever shown.
openwrt_enrolled() {
  if is_state "$ROOT/etc/omniviewplus/state.json" || openwrt_uci_token; then
    return 0
  fi
  openwrt_legacy_token || is_state "$ROOT/etc/ovp-agent/state.json"
}

openwrt_feed_dir() {
  printf '%s/%s/%s' "$FEED_URL" "$SERIES" "$PKG_ARCH"
}

openwrt_index_name() {
  if [ "$PM" = apk ]; then
    printf 'packages.adb'
  else
    printf 'Packages.gz'
  fi
}

openwrt_key_name() {
  if [ "$PM" = apk ]; then
    printf 'omniviewplus-apk.pem'
  else
    printf 'omniviewplus-usign.pub'
  fi
}

# Prints the packages to install: the agent; the LuCI app when LuCI is
# installed; its Chinese translation when LuCI's Chinese translation is.
openwrt_packages() {
  pkgs='omniviewplus-agent'
  if [ -d "$ROOT/www/luci-static/resources" ]; then
    pkgs="$pkgs luci-app-omniviewplus"
    if [ -f "$ROOT/usr/lib/lua/luci/i18n/base.zh-cn.lmo" ]; then
      pkgs="$pkgs luci-i18n-omniviewplus-zh-cn"
    fi
  fi
  printf '%s' "$pkgs"
}

# pkg_installed NAME
pkg_installed() {
  if [ "$PM" = apk ]; then
    apk info -e "$1" >/dev/null 2>&1
  else
    opkg list-installed "$1" 2>/dev/null | grep -q "^$1 "
  fi
}

# keep_add PATH: keep PATH over a system upgrade (sysupgrade).
keep_add() {
  f="$ROOT/etc/sysupgrade.conf"
  [ -f "$f" ] || : >>"$f" || die "could not create $f"
  grep -qxF "$1" "$f" || printf '%s\n' "$1" >>"$f" || die "could not add $1 to $f"
}

# keep_remove PATH: the line keep_add added. The file is rewritten in place,
# so it keeps its owner and mode.
keep_remove() {
  f="$ROOT/etc/sysupgrade.conf"
  [ -f "$f" ] || return 0
  grep -qxF "$1" "$f" || return 0
  grep -vxF "$1" "$f" >"$TMP/keep" || true
  cat "$TMP/keep" >"$f" || die "could not rewrite $f"
}

# Removes our feed and key from opkg's configuration. The key file is named
# after its usign fingerprint, which a comment line just above the feed line
# records: exactly 16 hex digits, so that the name is never empty (C13).
openwrt_drop_feed_opkg() {
  conf="$ROOT/etc/opkg/customfeeds.conf"
  [ -f "$conf" ] || return 0
  # shellcheck disable=SC2013 # one fingerprint per line, no spaces
  for fp in $(sed -n 's/^# omniviewplus key \([0-9a-f]\{16\}\)$/\1/p' "$conf"); do
    remove_known "$ROOT/etc/opkg/keys/$fp"
    keep_remove "/etc/opkg/keys/$fp"
  done
  if grep -q -e '^# omniviewplus key ' -e '^src/gz omniviewplus ' "$conf"; then
    grep -v -e '^# omniviewplus key ' -e '^src/gz omniviewplus ' "$conf" >"$TMP/feeds" || true
    cat "$TMP/feeds" >"$conf" || die "could not rewrite $conf"
  fi
}

openwrt_drop_feed_apk() {
  remove_known "$ROOT/etc/apk/keys/omniviewplus.pem"
  remove_known "$ROOT/etc/apk/repositories.d/omniviewplus.list"
  keep_remove /etc/apk/keys/omniviewplus.pem
  keep_remove /etc/apk/repositories.d/omniviewplus.list
}

openwrt_drop_feeds() {
  openwrt_drop_feed_opkg
  openwrt_drop_feed_apk
}

# usign_fingerprint FILE: prints the fingerprint ("usign -F") of the usign
# public key in FILE: the 8-byte key number after "Ed" in the base64 line,
# in hex. It is picked at random when the key is made, so it only names the
# key file; the key itself is checked by its SHA-256 (P3-f, C1).
usign_fingerprint() {
  awk '
    NR == 1 && index($0, "untrusted comment: ") != 1 { exit 1 }
    NR == 2 {
      b = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
      # 42 bytes: "Ed", the key number and the 32-byte key.
      if (length($0) != 56) exit 1
      for (i = 1; i <= 56; i++) if (index(b, substr($0, i, 1)) == 0) exit 1
      n = 0
      for (i = 1; i <= 16; i += 4) {
        v = 0
        for (j = 0; j < 4; j++) v = v * 64 + index(b, substr($0, i + j, 1)) - 1
        by[n++] = int(v / 65536); by[n++] = int(v / 256) % 256; by[n++] = v % 256
      }
      if (by[0] != 69 || by[1] != 100) exit 1
      for (k = 2; k < 10; k++) fp = fp sprintf("%02x", by[k])
      print fp
      found = 1
      exit 0
    }
    END { if (!found) exit 1 }
  ' "$1"
}

# is_fp VALUE: exactly 16 lower-case hex digits.
is_fp() {
  f=$1
  [ "${#f}" -eq 16 ] || return 1
  case "$f" in *[!0-9a-f]*) return 1 ;; esac
  return 0
}

# openwrt_pick_pin: sets FEED_PIN, the SHA-256 the feed key must have, or
# leaves it empty when the feed cannot be checked and is not used. With
# --feed-url the user asked for the feed, so an unpinned one stops the
# script instead.
openwrt_pick_pin() {
  if [ "$PM" = apk ]; then
    hook=OVP_TEST_FEED_APK_SHA256
    hook_value=${OVP_TEST_FEED_APK_SHA256:-}
    FEED_PIN=$FEED_APK_SHA256
  else
    hook=OVP_TEST_FEED_USIGN_SHA256
    hook_value=${OVP_TEST_FEED_USIGN_SHA256:-}
    FEED_PIN=$FEED_USIGN_SHA256
  fi
  if [ -n "$hook_value" ]; then
    is_hex64 "$hook_value" || die "$hook must be 64 lower-case hex digits"
    printf 'ovp-install: WARNING: test hook %s: trusting the feed key with this SHA-256 instead of the key pinned in install.sh\n' "$hook" >&2
    FEED_PIN=$hook_value
    return 0
  fi
  if [ "$FEED_PIN" = "$FEED_PLACEHOLDER" ]; then
    FEED_PIN=''
    if [ "$FEED_URL_GIVEN" -eq 1 ]; then
      die "feed key not set: this install.sh has no pinned key for the OpenWrt package feed yet, so the packages from $FEED_URL cannot be verified; run it without --feed-url, or with --no-feed"
    fi
    log "this install.sh has no pinned feed key yet, so the OpenWrt package feed cannot be verified"
  fi
}

# openwrt_feed_unusable REASON: the feed cannot be used. With --feed-url
# the user asked for that feed, so the script stops; otherwise it says why
# and returns 1, and the plain binary is installed instead.
openwrt_feed_unusable() {
  if [ "$FEED_URL_GIVEN" -eq 1 ]; then
    die "$1; --feed-url was given, so the plain binary is not installed instead (run this with --no-feed for it)"
  fi
  log "$1"
  return 1
}

# openwrt_feed_ready: downloads the feed key into $TMP and checks it against
# FEED_PIN; dies when it does not match, since that is never a reason to
# trust another source more. Returns 1 (see openwrt_feed_unusable) when the
# feed cannot be reached or has no packages for this architecture. The
# index is only fetched to see whether it exists: opkg and apk check its
# signature.
openwrt_feed_ready() {
  # The key lies at the root of every feed: if it cannot be fetched, the
  # feed cannot be reached at all.
  key=$(openwrt_key_name)
  if ! fetch "$FEED_URL/$key" "$TMP/feed.key" 2>/dev/null; then
    openwrt_feed_unusable "could not download $FEED_URL/$key: the feed cannot be reached, or it is broken"
    return 1
  fi
  verify "$TMP/feed.key" "$FEED_PIN" "the key served by $FEED_URL does not match the key pinned in install.sh"
  dir=$(openwrt_feed_dir)
  if ! fetch "$dir/$(openwrt_index_name)" "$TMP/feed.index" 2>/dev/null; then
    openwrt_feed_unusable "the feed has no packages for $PKG_ARCH: $dir/"
    return 1
  fi
  if [ "$PM" = opkg ]; then
    KEY_FP=$(usign_fingerprint "$TMP/feed.key") || KEY_FP=''
    is_fp "$KEY_FP" || die "$FEED_URL/$key is not a usign public key"
  fi
  return 0
}

# openwrt_check_cpu: P3-s at run time, for the plain binary on OpenWrt.
# Go's runtime stops at once on an ARMv7 CPU without VFPv3 (GOARM=7) and on
# x86 without SSE2 (GO386=sse2); the kernel lists what the CPU has. When
# /proc/cpuinfo cannot be read, the check of the downloaded binary decides.
openwrt_check_cpu() {
  info="$ROOT/proc/cpuinfo"
  [ -r "$info" ] || return 0
  case "$ARCH" in
    armv7)
      if ! grep -Eq '^Features[[:space:]]*:(.*[[:space:]])?(vfpv3|vfpv4)([[:space:]]|$)' "$info"; then
        die "ovp-agent cannot run on this CPU: /proc/cpuinfo lists no VFPv3 floating point unit (Features: vfpv3 or vfpv4), which the ARMv7 build needs"
      fi
      ;;
    386)
      if ! grep -Eq '^flags[[:space:]]*:(.*[[:space:]])?sse2([[:space:]]|$)' "$info"; then
        die "ovp-agent cannot run on this CPU: /proc/cpuinfo lists no SSE2 (flags: sse2), which the x86 build needs"
      fi
      ;;
  esac
  return 0
}

# opkg checks signatures only with "option check_signature" in
# /etc/opkg.conf (the default); without it the pinned key would guard
# nothing.
openwrt_check_signatures() {
  if [ "$PM" = apk ]; then
    # apk 3.0.5 reads its long options from the file APK_CONFIG names, else
    # /etc/apk/config, else /lib/apk/config. In any of them, allow-untrusted
    # turns the signature check off, and keys-dir replaces /etc/apk/keys,
    # where the pinned key goes (both checked on 25.12.6). All three files
    # are looked at, whichever apk reads.
    for c in "${APK_CONFIG:-}" "$ROOT/etc/apk/config" "$ROOT/lib/apk/config"; do
      if [ -z "$c" ] || [ ! -f "$c" ]; then
        continue
      fi
      if grep -Eq '^[[:space:]]*(--)?(allow-untrusted|keys-dir)([[:space:]=]|$)' "$c"; then
        die "apk on this router accepts packages without a valid signature, or takes its keys from elsewhere ($c has an allow-untrusted or keys-dir line), so the packages from the feed could not be verified against the pinned key; remove that line, or run this with --no-feed"
      fi
    done
    return 0
  fi
  # opkg reads /etc/opkg.conf and /etc/opkg/*.conf. Checked on 24.10.8:
  # without a check_signature option (in either place; its value is
  # ignored) it checks no signature; force_checksum installs packages that
  # do not match the signed index; verify_program replaces the signature
  # check. force_signature is not a configuration option.
  sig=0
  for c in "$ROOT/etc/opkg.conf" "$ROOT"/etc/opkg/*.conf; do
    [ -f "$c" ] || continue
    if grep -Eq '^[[:space:]]*option[[:space:]]+(force_checksum|verify_program)([[:space:]]|$)' "$c"; then
      die "opkg on this router is set to skip or replace the package checks ($c sets force_checksum or verify_program), so the packages from the feed could not be verified; remove that option, or run this with --no-feed"
    fi
    if grep -Eq '^[[:space:]]*option[[:space:]]+check_signature([[:space:]]|$)' "$c"; then
      sig=1
    fi
  done
  if [ "$sig" -eq 0 ]; then
    die "opkg does not check package signatures on this router (no \"option check_signature\" line in /etc/opkg.conf or /etc/opkg/*.conf), so the packages from the feed could not be verified; add that line, or run this with --no-feed"
  fi
}

openwrt_add_feed() {
  if [ "$PM" = apk ]; then
    openwrt_drop_feed_apk
    mkdir -p "$ROOT/etc/apk/keys" "$ROOT/etc/apk/repositories.d" || die "could not create the apk directories"
    cp "$TMP/feed.key" "$ROOT/etc/apk/keys/omniviewplus.pem" || die "could not add the feed key"
    printf '%s/packages.adb\n' "$(openwrt_feed_dir)" >"$ROOT/etc/apk/repositories.d/omniviewplus.list" ||
      die "could not add the feed"
    # Neither file belongs to a package, so sysupgrade would drop them.
    keep_add /etc/apk/keys/omniviewplus.pem
    keep_add /etc/apk/repositories.d/omniviewplus.list
  else
    openwrt_drop_feed_opkg
    mkdir -p "$ROOT/etc/opkg/keys" || die "could not create $ROOT/etc/opkg/keys"
    # As "opkg-key add" does: the key file is named after its fingerprint.
    cp "$TMP/feed.key" "$ROOT/etc/opkg/keys/$KEY_FP" || die "could not add the feed key"
    printf '# omniviewplus key %s\nsrc/gz omniviewplus %s\n' "$KEY_FP" "$(openwrt_feed_dir)" \
      >>"$ROOT/etc/opkg/customfeeds.conf" || die "could not add the feed"
    # customfeeds.conf is a conffile of opkg; the key file is not.
    keep_add "/etc/opkg/keys/$KEY_FP"
  fi
  log "added the feed $(openwrt_feed_dir)/ and its key"
}

# uci_quote VALUE: VALUE as one single-quoted word for "uci batch". Only
# for values that are not secret: where printf is not a shell builtin, the
# value is on its command line.
uci_quote() {
  printf "'%s'" "$(printf '%s' "$1" | sed "s/'/'\\\\''/g")"
}

openwrt_uci() {
  uci -q -c "$ROOT/etc/config" "$@"
}

# has_ctrl VALUE: VALUE holds a control character, such as a line break,
# that would end a line of "uci batch".
has_ctrl() {
  case "$1" in
    *[[:cntrl:]]*) return 0 ;;
  esac
  return 1
}

# is_token VALUE: the characters the hub issues tokens of, and the only
# ones the init script accepts.
is_token() {
  case "$1" in
    '' | *[!A-Za-z0-9_-]*) return 1 ;;
  esac
  return 0
}

# openwrt_check_values: what /etc/config/omniviewplus and the init script
# accept. No value is echoed: a mistyped option may hold a token.
openwrt_check_values() {
  # The init script refuses any "@" in the hub address (P3-r).
  case "$HUB" in
    *@*) die "--hub must not contain \"@\" on OpenWrt: the service refuses an address that may hold a user name or password" ;;
  esac
  for v in "$HUB" "$NAME" "$MIRROR"; do
    if has_ctrl "$v"; then
      die "--hub, --name and --github-mirror must not contain control characters"
    fi
  done
  if [ -n "$TOKEN" ] && ! is_token "$TOKEN"; then
    die "the device token is not one the hub issues (letters, digits, _ and - only)"
  fi
  if [ -n "$ENROLL" ] && ! is_token "$ENROLL"; then
    die "the enrollment token is not one the hub issues (letters, digits, _ and - only)"
  fi
}

# openwrt_configure: writes the settings into /etc/config/omniviewplus, then
# enables and (re)starts the service. The tokens never reach a command line
# or an environment (C2): the shell itself writes the here-document that
# "uci batch" reads, and is_token has checked that a token needs no quoting.
# The file is made 0600 before any token goes in; uci keeps the mode.
openwrt_configure() {
  conf="$ROOT/etc/config/omniviewplus"
  if [ -L "$conf" ] || { [ -e "$conf" ] && [ ! -f "$conf" ]; }; then
    die "$conf is not a regular file"
  fi
  if [ ! -f "$conf" ]; then
    # uci does not create a configuration file.
    (umask 077 && mkdir -p "$ROOT/etc/config" && : >>"$conf") || die "could not create $conf"
  fi
  chmod 0600 "$conf" || die "could not make $conf private"
  batch="set omniviewplus.main=agent
set omniviewplus.main.hub=$(uci_quote "$HUB")"
  # A token given replaces the stored ones; without one (an enrolled
  # router, P3-u) both stay as they are.
  if [ -n "$TOKEN" ]; then
    batch="$batch
set omniviewplus.main.token='$TOKEN'"
  fi
  if [ -n "$ENROLL" ]; then
    batch="$batch
set omniviewplus.main.enroll_token='$ENROLL'"
  fi
  if [ -n "$TOKEN" ] && [ -z "$ENROLL" ]; then
    batch="$batch
delete omniviewplus.main.enroll_token"
  elif [ -z "$TOKEN" ] && [ -n "$ENROLL" ]; then
    batch="$batch
delete omniviewplus.main.token"
  elif [ -n "$CARRY_TOKEN" ]; then
    # The script install's device token (openwrt_legacy_token), which
    # is_token has checked; as with --token, it replaces a stored
    # enrollment token.
    batch="$batch
set omniviewplus.main.token='$CARRY_TOKEN'
delete omniviewplus.main.enroll_token"
  fi
  if [ -n "$NAME" ]; then
    batch="$batch
set omniviewplus.main.name=$(uci_quote "$NAME")"
  fi
  if [ -n "$MIRROR" ]; then
    batch="$batch
set omniviewplus.main.github_mirror=$(uci_quote "$MIRROR")"
  fi
  if [ -n "$PROBE_WRITE" ]; then
    batch="$batch
set omniviewplus.main.probe_write='$PROBE_WRITE'"
  fi
  batch="$batch
set omniviewplus.main.enabled='1'
commit omniviewplus"
  openwrt_uci batch <<EOF || die "uci batch failed"
$batch
EOF
  # "uci batch" succeeds even when a line fails, so check what it stored.
  if [ "$(openwrt_uci get omniviewplus.main.hub)" != "$HUB" ] ||
    [ "$(openwrt_uci get omniviewplus.main.enabled)" != 1 ]; then
    die "uci did not store the settings in $conf"
  fi
  if [ -n "$CARRY_TOKEN" ]; then
    openwrt_uci_token || die "uci did not store the device token in $conf; it is still the token: line of /etc/ovp-agent/config.yaml.replaced-by-package"
    log "carried the script install's device token from /etc/ovp-agent/config.yaml to /etc/config/omniviewplus"
  fi
  init="$ROOT/etc/init.d/omniviewplus"
  if [ ! -f "$init" ] || [ -L "$init" ]; then
    die "the omniviewplus-agent package did not install /etc/init.d/omniviewplus"
  fi
  "$init" enable || die "could not enable the omniviewplus service"
  "$init" restart || die "could not start the omniviewplus service"
}

# openwrt_carry_state: the script install kept the device token and the
# machine ID in /etc/ovp-agent, the package keeps them in /etc/omniviewplus
# (P3-b). They are copied, not moved, so that a failed install leaves the
# old ones; a file already in /etc/omniviewplus is kept. Only regular files
# are read, and the copies are created with mode 0600.
openwrt_carry_state() {
  old="$ROOT/etc/ovp-agent"
  new="$ROOT/etc/omniviewplus"
  if [ -L "$old" ] || [ ! -d "$old" ]; then
    return 0
  fi
  for f in state.json machine-id; do
    is_state "$old/$f" || continue
    if [ -e "$new/$f" ] || [ -L "$new/$f" ]; then
      continue
    fi
    if [ -L "$new" ] || { [ -e "$new" ] && [ ! -d "$new" ]; }; then
      die "$new is not a directory"
    fi
    (umask 077 && mkdir -p "$new") || die "could not create $new"
    CARRIED="$CARRIED $f"
    rm -f "$new/$f.new" || die "could not remove $new/$f.new"
    (umask 077 && set -C && cat "$old/$f" >"$new/$f.new") 2>/dev/null || die "could not copy $f to $new"
    mv -f "$new/$f.new" "$new/$f" || die "could not move $f into $new"
    log "copied /etc/ovp-agent/$f to /etc/omniviewplus, so that the router stays the same device"
  done
}

# perm_of FILE: the permission bits of FILE as a chmod argument such as
# u=rw,g=r,o= (BusyBox may have no stat). Fails for set-id or sticky bits.
perm_of() {
  # shellcheck disable=SC2012 # BusyBox may lack stat; the name is fixed
  pm_bits=$(ls -ld "$1" 2>/dev/null | cut -c2-10) || return 1
  [ "${#pm_bits}" -eq 9 ] || return 1
  case "$pm_bits" in *[!rwx-]*) return 1 ;; esac
  printf 'u=%s,g=%s,o=%s' "$(printf '%s' "$pm_bits" | cut -c1-3 | tr -d -)" \
    "$(printf '%s' "$pm_bits" | cut -c4-6 | tr -d -)" "$(printf '%s' "$pm_bits" | cut -c7-9 | tr -d -)"
}

# openwrt_leave_binary_install: an install made with --no-feed or "ovp-agent
# install" (/etc/init.d/ovp-agent, /usr/bin/ovp-agent, /etc/ovp-agent) is
# taken over by the package. It runs only once the package manager has
# confirmed it can install the agent (openwrt_prepare). Its service is
# stopped and disabled through its init script, which is root's; the init
# script and the binary are moved aside into $TMP, never run (A6), which
# also frees the flash the package needs. The package's service does not
# start while the old one is enabled (P3-b). The old config.yaml, which may
# hold the device token, is renamed and made 0600 (A14): the package is
# configured in UCI only. /etc/ovp-agent itself is kept. Until the
# package's agent is in place, ROLLBACK makes the EXIT trap put everything
# back (openwrt_rollback, I-1).
openwrt_leave_binary_install() {
  TAKEOVER="$TMP/takeover"
  mkdir -p "$TAKEOVER" || die "could not create $TAKEOVER"
  legacy="$ROOT/etc/init.d/ovp-agent"
  if [ -L "$legacy" ]; then
    remove_known "$legacy"
  elif [ -f "$legacy" ]; then
    log "moving the script install (/etc/init.d/ovp-agent) to the package"
    if "$legacy" enabled >/dev/null 2>&1; then
      LEGACY_ENABLED=1
    fi
    if "$legacy" running >/dev/null 2>&1; then
      LEGACY_RUNNING=1
    fi
    # Recorded before the service is touched: from here on, a stop (a
    # signal, a failed step) makes the rollback start it again (RR-1).
    ROLLBACK=1
    LEGACY_STOPPED=1
    try "$legacy" stop
    try "$legacy" disable
    mv -f "$legacy" "$TAKEOVER/init" || die "could not move $legacy aside"
  fi
  if ! openwrt_pkg_owned; then
    bin="$ROOT/usr/bin/ovp-agent"
    if [ -L "$bin" ]; then
      remove_known "$bin"
    elif [ -f "$bin" ]; then
      ROLLBACK=1
      mv -f "$bin" "$TAKEOVER/ovp-agent" || die "could not move $bin aside"
    fi
    # Left by the self-upgrade; only these exact names.
    remove_known "$ROOT/usr/bin/ovp-agent.bak"
    remove_known "$ROOT/usr/bin/ovp-agent.failed"
  fi
  openwrt_carry_state
  cfg="$ROOT/etc/ovp-agent/config.yaml"
  if [ ! -L "$ROOT/etc/ovp-agent" ] && [ -f "$cfg" ] && [ ! -L "$cfg" ]; then
    CFG_MODE=$(perm_of "$cfg") || CFG_MODE=''
    ROLLBACK=1
    CFG_MOVED=1
    mv -f "$cfg" "$cfg.replaced-by-package" || die "could not rename $cfg"
    chmod 0600 "$cfg.replaced-by-package" || die "could not make $cfg.replaced-by-package private"
    log "renamed /etc/ovp-agent/config.yaml to config.yaml.replaced-by-package: the package is configured in /etc/config/omniviewplus"
  fi
}

# openwrt_rollback: puts back what openwrt_leave_binary_install moved aside,
# when the script stops before the package's agent is installed. It runs
# from the EXIT trap, so it does not stop at the first error; it ends with
# what the user has to do.
openwrt_rollback() {
  ROLLBACK=0
  FEED_PENDING=0
  if openwrt_pkg_owned; then
    printf '%s\n' "ovp-install: the omniviewplus-agent package is partly installed, so the script install was not put back: remove the package with $PM, then run install.sh --no-feed with the same --hub; the device token is kept in /etc/ovp-agent" >&2
    return 0
  fi
  back=1
  if [ -f "$TAKEOVER/ovp-agent" ]; then
    mv -f "$TAKEOVER/ovp-agent" "$ROOT/usr/bin/ovp-agent" || back=0
  fi
  if [ -f "$TAKEOVER/init" ]; then
    mv -f "$TAKEOVER/init" "$ROOT/etc/init.d/ovp-agent" || back=0
  fi
  # config.yaml goes back before the service starts, which reads it.
  cfg="$ROOT/etc/ovp-agent/config.yaml"
  if [ "$CFG_MOVED" -eq 1 ] && [ -f "$cfg.replaced-by-package" ] && [ ! -e "$cfg" ]; then
    mv -f "$cfg.replaced-by-package" "$cfg" || back=0
  fi
  if [ "$CFG_MOVED" -eq 1 ] && [ -f "$cfg" ]; then
    if [ -n "$CFG_MODE" ]; then
      chmod "$CFG_MODE" "$cfg" || back=0
    else
      back=0
    fi
  fi
  for f in $CARRIED; do
    rm -f "$ROOT/etc/omniviewplus/$f" "$ROOT/etc/omniviewplus/$f.new" || back=0
  done
  # The service was stopped (and disabled) before its init script was
  # moved, or the run stopped in between: start it again wherever its init
  # script is now, and check that it runs (RR-1).
  init="$ROOT/etc/init.d/ovp-agent"
  if [ "$LEGACY_STOPPED" -eq 1 ]; then
    if [ -f "$init" ] && [ ! -L "$init" ]; then
      if [ "$LEGACY_ENABLED" -eq 1 ]; then
        "$init" enable || back=0
      fi
      if [ "$LEGACY_ENABLED" -eq 1 ] || [ "$LEGACY_RUNNING" -eq 1 ]; then
        "$init" start || back=0
      fi
      if [ "$LEGACY_RUNNING" -eq 1 ] && ! openwrt_legacy_runs "$init"; then
        back=0
      fi
    else
      back=0
    fi
  fi
  # In a subshell: a failure there must not end the trap.
  (openwrt_drop_feeds) || back=0
  if [ "$back" -eq 1 ]; then
    printf '%s\n' "ovp-install: the package install failed; the script install (/etc/init.d/ovp-agent) was put back as it was" >&2
  else
    printf '%s\n' "ovp-install: the package install failed, and the script install could not be put back completely: run install.sh --no-feed with the same --hub to install the plain binary again; the device token is kept in /etc/ovp-agent" >&2
  fi
}

# openwrt_legacy_runs INIT: procd runs the service again, within 5 seconds.
openwrt_legacy_runs() {
  n=0
  while [ "$n" -lt 5 ]; do
    if "$1" running >/dev/null 2>&1; then
      return 0
    fi
    sleep 1
    n=$((n + 1))
  done
  return 1
}

# openwrt_has_binary_install: what openwrt_leave_binary_install takes over.
openwrt_has_binary_install() {
  [ -f "$ROOT/etc/init.d/ovp-agent" ] || [ -L "$ROOT/etc/init.d/ovp-agent" ] ||
    { ! openwrt_pkg_owned && { [ -f "$ROOT/usr/bin/ovp-agent" ] || [ -L "$ROOT/usr/bin/ovp-agent" ]; }; }
}

# openwrt_uninstall_packages: stops the service and removes the packages,
# each before the ones it depends on: the optional omniviewplus-agent-clients
# (opkg refuses to remove omniviewplus-agent while it is installed, apk
# leaves omniviewplus-agent in place), then the LuCI translation. Like opkg and apk themselves, this keeps the
# changed /etc/config/omniviewplus and the device token in /etc/omniviewplus
# (P3-c); openwrt_purge removes them. The init script is the package's,
# root's file; ovp-agent is never run.
openwrt_uninstall_packages() {
  init="$ROOT/etc/init.d/omniviewplus"
  if [ -f "$init" ] && [ ! -L "$init" ]; then
    try "$init" stop
    try "$init" disable
  fi
  for p in omniviewplus-agent-clients luci-i18n-omniviewplus-zh-cn luci-app-omniviewplus omniviewplus-agent; do
    pkg_installed "$p" || continue
    if [ "$PM" = apk ]; then
      apk del "$p" || die "apk del $p failed"
    else
      opkg remove "$p" || die "opkg remove $p failed"
    fi
  done
  if openwrt_pkg_owned; then
    die "the omniviewplus-agent package is still installed; remove it with $PM and run this again"
  fi
  # opkg removes a package's files but not the directories that held them.
  # Only these exact, empty directories, with rmdir and no recursion: one
  # that has anything in it, or is a symlink, stays.
  for d in usr/share/ovp-agent www/luci-static/resources/view/omniviewplus www/luci-static/resources/omniviewplus; do
    if [ -d "$ROOT/$d" ] && [ ! -L "$ROOT/$d" ]; then
      rmdir "$ROOT/$d" 2>/dev/null || :
    fi
  done
  # A script install left next to the package.
  remove_service "$ROOT"
  # The status file and the credentials the service wrote on the RAM disk.
  remove_owned_dir "$ROOT/var/run/ovp-agent"
  # rpcd drops the removed luci.omniviewplus object.
  if [ -f "$ROOT/etc/init.d/rpcd" ] && [ ! -L "$ROOT/etc/init.d/rpcd" ]; then
    try "$ROOT/etc/init.d/rpcd" reload
  fi
  log "removed the omniviewplus packages"
}

# openwrt_purge: --purge. The configuration with the tokens, the state with
# the device token (the package's and the script install's) and the
# run-time files. All of them are root's on OpenWrt; remove_owned_dir
# checks that.
openwrt_purge() {
  for f in omniviewplus omniviewplus-opkg omniviewplus.apk-new; do
    remove_known "$ROOT/etc/config/$f"
  done
  remove_owned_dir "$ROOT/etc/omniviewplus"
  remove_owned_dir "$ROOT/etc/ovp-agent"
  remove_owned_dir "$ROOT/var/run/ovp-agent"
  log "--purge: removed /etc/config/omniviewplus, /etc/omniviewplus and /etc/ovp-agent with the device token"
}

# pm_update: refreshes the package lists; a failure of another feed must
# not stop the install.
pm_update() {
  if [ "$PM" = apk ]; then
    apk update || log "apk update reported errors; continuing"
  else
    opkg update || log "opkg update reported errors; continuing"
  fi
}

# pm_check PACKAGE...: the package manager could install them, with their
# dependencies (a dry run); its messages are shown when it could not.
pm_check() {
  if [ "$PM" = apk ]; then
    apk add -s "$@" >"$TMP/pm.log" 2>&1 && return 0
  else
    opkg install --noaction "$@" >"$TMP/pm.log" 2>&1 && return 0
  fi
  sed 's/^/  /' "$TMP/pm.log" >&2
  return 1
}

# pm_install PACKAGE...
pm_install() {
  if [ "$PM" = apk ]; then
    apk add "$@"
  else
    opkg install "$@"
  fi
}

# openwrt_prepare: adds the feed, refreshes the package lists and asks the
# package manager whether it can install the agent before anything of a
# script install is touched (I-1). Without that, the feed is removed again
# (see openwrt_feed_unusable). Sets PKGS; the LuCI packages are left out,
# with a warning, when they cannot be installed.
openwrt_prepare() {
  # An installed package keeps its feed whatever happens here.
  openwrt_pkg_owned || FEED_PENDING=1
  openwrt_add_feed
  pm_update
  if ! pm_check omniviewplus-agent; then
    if [ "$FEED_PENDING" -eq 1 ]; then
      openwrt_drop_feeds
      FEED_PENDING=0
    fi
    # The dry run counts the old binary's 11 MB as used (m11).
    if grep -Eqi 'only have [0-9]+ ?kb available|no space left|not enough (free )?space|insufficient (disk )?space' "$TMP/pm.log"; then
      if openwrt_has_binary_install; then
        openwrt_feed_unusable "there is not enough free flash for omniviewplus-agent while the script install's binary is still in place; free some space, or remove the script install first with install.sh --uninstall (its device token stays in /etc/ovp-agent) and run this again, or keep the plain binary with --no-feed"
      else
        openwrt_feed_unusable "there is not enough free flash for omniviewplus-agent (about 11 MB); free some space and run this again"
      fi
      return 1
    fi
    openwrt_feed_unusable "$PM cannot install omniviewplus-agent from $(openwrt_feed_dir)/ (its messages are above)"
    return 1
  fi
  PKGS=$(openwrt_packages)
  if [ "$PKGS" != omniviewplus-agent ]; then
    # shellcheck disable=SC2086 # the package list is meant to be split
    if ! pm_check $PKGS; then
      log "warning: $PM cannot install ${PKGS#omniviewplus-agent }; installing the agent without its LuCI page"
      PKGS=omniviewplus-agent
    fi
  fi
  return 0
}

# openwrt_install: takes over a script install, installs the packages,
# writes the configuration and starts the service. Runs with set -e.
openwrt_install() {
  openwrt_leave_binary_install
  pm_install omniviewplus-agent || die "$PM could not install omniviewplus-agent"
  # The package's agent is in place: nothing to put back any more.
  ROLLBACK=0
  FEED_PENDING=0
  if [ "$PKGS" != omniviewplus-agent ]; then
    # shellcheck disable=SC2086 # the package list is meant to be split
    pm_install ${PKGS#omniviewplus-agent } ||
      log "warning: $PM could not install ${PKGS#omniviewplus-agent }; the agent works without its LuCI page"
  fi
  openwrt_configure
  log "installed $PKGS; the omniviewplus service is running and the device will appear on the hub within 30 seconds (logread -e omniviewplus shows why it does not)"
}

detect_os
detect_arch
set_test_root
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

# OpenWrt is looked for on a real system and, in the tests, below
# OVP_TEST_ROOT; OVP_INSTALL_DIR alone never looks at the system.
if [ -f "$ROOT/etc/openwrt_release" ] && { [ -z "${OVP_INSTALL_DIR:-}" ] || [ -n "$ROOT" ]; }; then
  openwrt_detect
  if [ -n "$PM" ]; then
    log "OpenWrt: package manager $PM, package architecture ${PKG_ARCH:-unknown}"
  else
    log "OpenWrt without opkg or apk"
  fi
fi

if [ "$UNINSTALL" -eq 1 ]; then
  # Elsewhere the state directory belongs to the service user, and root
  # does not walk it.
  if [ "$PURGE" -eq 1 ] && [ "$OPENWRT" -eq 0 ]; then
    die "--purge is only supported on OpenWrt; elsewhere remove the configuration file and the state directory by hand (see the install guide)"
  fi
  PKG=0
  if [ "$OPENWRT" -eq 1 ] && openwrt_pkg_owned; then
    [ -n "$PM" ] || die "the omniviewplus-agent package is installed, but neither opkg nor apk was found"
    PKG=1
  fi
  if [ "$DRY_RUN" -eq 1 ]; then
    if [ "$PKG" -eq 1 ]; then
      log "[dry-run] stop the omniviewplus service and remove its packages with $PM (ovp-agent is not run)"
      log "[dry-run] remove /var/run/ovp-agent, and the script install's service if there is one"
    else
      log "[dry-run] stop and remove the ovp-agent service (the installed binary is not run)"
      if [ "$INIT" = systemd ]; then
        log "[dry-run] stop and remove the upgrade helper units ovp-agent-upgrade.path and ovp-agent-upgrade.service"
      elif [ "$INIT" = rcd ]; then
        log "[dry-run] stop the rc.d service ovp_agent (service ovp_agent onestop), take it out of rc.conf (sysrc -x ovp_agent_enable) and remove /usr/local/etc/rc.d/ovp_agent"
      fi
      log "[dry-run] remove /usr/local/bin/ovp-agent, /usr/bin/ovp-agent and /opt/ovp-agent"
    fi
    if [ "$OPENWRT" -eq 1 ]; then
      log "[dry-run] remove the OmniViewPlus feed and its key"
    fi
    if [ "$PURGE" -eq 1 ]; then
      log "[dry-run] --purge: remove /etc/config/omniviewplus, /etc/omniviewplus and /etc/ovp-agent, with the device token"
    elif [ "$OPENWRT" -eq 1 ]; then
      log "[dry-run] keep /etc/config/omniviewplus, /etc/omniviewplus and /etc/ovp-agent (--purge removes them)"
    else
      log "[dry-run] keep the configuration file, the state directory and the service user"
    fi
    exit 0
  fi
  need_root
  if [ "$OPENWRT" -eq 1 ]; then
    trap cleanup EXIT
    trap 'exit 1' HUP INT TERM
    make_tmp
  fi
  if [ "$PKG" -eq 1 ]; then
    openwrt_uninstall_packages
  else
    uninstall_agent
  fi
  if [ "$OPENWRT" -eq 1 ]; then
    # Left by the self-upgrade of a script install; only these exact names.
    remove_known "$ROOT/usr/bin/ovp-agent.bak"
    remove_known "$ROOT/usr/bin/ovp-agent.failed"
    openwrt_drop_feeds
  fi
  if [ "$PURGE" -eq 1 ]; then
    openwrt_purge
    log "ovp-agent removed with its configuration and state"
  elif [ "$OPENWRT" -eq 1 ]; then
    log "ovp-agent removed; /etc/config/omniviewplus, /etc/omniviewplus and /etc/ovp-agent were kept, so that a new install is the same device (--uninstall --purge removes them)"
  else
    log "ovp-agent removed; the configuration file, the state directory and the service user were kept"
  fi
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
# A user name or password in the address (P3-r): the hub authenticates with
# tokens, and the address reaches logs and the service's environment. The
# address is not shown.
hub_authority=${HUB#*://}
hub_authority=${hub_authority%%[/?#]*}
case "$hub_authority" in
  *@*) die "--hub must not contain a user name or password" ;;
esac
# https only (m1): opkg and apk check the signatures, but an http feed can
# be held back at an old signed state or blocked.
case "$FEED_URL" in
  https://*) ;;
  http://*)
    [ "${OVP_TEST_FEED_HTTP:-}" = 1 ] || die "--feed-url must start with https://"
    printf 'ovp-install: WARNING: test hook OVP_TEST_FEED_HTTP: accepting the http:// feed address\n' >&2
    ;;
  *) die "--feed-url must start with https://" ;;
esac
# It becomes a line of opkg's or apk's configuration.
case "$FEED_URL" in
  *[!A-Za-z0-9._~:/%+-]*) die "--feed-url may only hold letters, digits and . _ ~ : / % + -" ;;
esac

if [ "$OPENWRT" -eq 1 ]; then
  if [ "$NO_FEED" -eq 1 ]; then
    log "--no-feed: installing the plain binary"
  elif [ "$NO_SERVICE" -eq 1 ]; then
    log "--no-service: installing the plain binary, not the packages"
  elif [ -z "$PM" ] || [ -z "$PKG_ARCH" ]; then
    openwrt_feed_unusable "cannot use the package feed here: no opkg or apk, or no package architecture in /etc/openwrt_release" || true
  elif openwrt_unsupported; then
    # The feed has no package for a target without an FPU or SSE2 (P3-s);
    # whether the plain binary runs is checked on the CPU itself.
    openwrt_feed_unusable "the feed has no package for $PKG_ARCH, a target without an FPU (ARMv7) or SSE2 (x86)" || true
  else
    openwrt_pick_pin
    if [ -n "$FEED_PIN" ]; then
      FEED=1
    fi
  fi
  if [ "$FEED" -eq 0 ]; then
    [ "$NO_FEED" -eq 1 ] || [ "$NO_SERVICE" -eq 1 ] || log "installing the plain binary instead (as with --no-feed)"
    openwrt_no_binary_over_package
    openwrt_check_cpu
  fi
fi
if [ "$FEED" -eq 1 ]; then
  openwrt_check_values
  openwrt_check_signatures
  if [ -n "$ENABLE_DOCKER$ENABLE_SMART$ENABLE_JOURNAL" ]; then
    log "--enable-docker, --enable-smart, --enable-journal and their --disable forms do nothing on OpenWrt, where the agent runs as root"
  fi
fi
if [ "$NO_SERVICE" -eq 0 ] && [ -z "$TOKEN" ] && [ -z "$ENROLL" ]; then
  # An enrolled router keeps its device token (P3-u, I-1).
  if [ "$FEED" -eq 1 ] && openwrt_enrolled; then
    log "no token given: the agent keeps the device token this router already has, which works only with the hub that issued it"
  elif [ "$FEED" -eq 1 ]; then
    die "one of --token or --enroll-token is required: this router has no device token in /etc/config/omniviewplus or /etc/omniviewplus/state.json, nor a script install's in /etc/ovp-agent/state.json or the token: line of /etc/ovp-agent/config.yaml (root's files)"
  else
    die "one of --token or --enroll-token is required"
  fi
fi

if [ "$DRY_RUN" -eq 1 ]; then
  if [ "$FEED" -eq 1 ]; then
    log "[dry-run] check the feed key $FEED_URL/$(openwrt_key_name) against the SHA-256 pinned in install.sh"
    if openwrt_has_binary_install; then
      log "[dry-run] stop and remove the script install's service and binary (not run), copy state.json and machine-id to /etc/omniviewplus, rename /etc/ovp-agent/config.yaml"
    fi
    if [ -n "$CARRY_TOKEN" ]; then
      log "[dry-run] carry the script install's device token (not shown) from /etc/ovp-agent/config.yaml to /etc/config/omniviewplus"
    fi
    log "[dry-run] add the feed $(openwrt_feed_dir)/ and its key, keep both over sysupgrade"
    log "[dry-run] $PM: install $(openwrt_packages)"
    log "[dry-run] set omniviewplus.main.hub=$HUB (token not shown) in /etc/config/omniviewplus, enable and start the omniviewplus service"
    log "[dry-run] if the feed has no packages for $PKG_ARCH, install the plain binary:"
  fi
  log "[dry-run] download $HUB/dl/SHA256SUMS and the newest ovp-agent for ${OS}_${ARCH}"
  log "[dry-run] if the hub cannot provide it: $(github_base)/"
  log "[dry-run] verify SHA-256"
  if [ "$NO_SERVICE" -eq 1 ] && brew_cmd=$(brew_owner "$BIN"); then
    log "[dry-run] stop before copying: $BIN is Homebrew's link to its ovp-agent; remove it from Homebrew first ($brew_cmd)"
  elif [ "$NO_SERVICE" -eq 1 ]; then
    log "[dry-run] copy the binary to $BIN, skip service registration (--no-service)"
  else
    log "[dry-run] run the downloaded binary: ovp-agent install --hub $HUB (token not shown), service manager: $INIT"
    if [ "$INIT" = systemd ]; then
      log "[dry-run] make /opt/ovp-agent and the binary root's, and register the upgrade helper units ovp-agent-upgrade.path and ovp-agent-upgrade.service"
    elif [ "$INIT" = rcd ]; then
      log "[dry-run] ovp-agent install writes /usr/local/etc/rc.d/ovp_agent, enables it with sysrc ovp_agent_enable=YES and starts it; the agent runs as the ovp-agent user from /opt/ovp-agent"
    fi
    if [ "$INIT" = rcd ]; then
      # daemon(8) only drops to the service user: there is nothing to grant.
      if [ -n "$ENABLE_DOCKER$ENABLE_SMART$ENABLE_JOURNAL" ]; then
        log "[dry-run] --enable-docker, --enable-smart, --enable-journal and their --disable forms grant nothing under rc.d; the choice is only kept in the configuration file"
      fi
    else
      if [ "$ENABLE_DOCKER" = 1 ] || [ "$ENABLE_SMART" = 1 ]; then
        log "[dry-run] grant the service the opted-in privileges (--enable-docker/--enable-smart; root-equivalent)"
      fi
      if [ "$ENABLE_DOCKER" = 0 ] || [ "$ENABLE_SMART" = 0 ]; then
        log "[dry-run] take back the privileges named by --disable-docker/--disable-smart"
      fi
      case "$ENABLE_JOURNAL" in
        1) log "[dry-run] let the service read the system journal (--enable-journal: systemd-journal group)" ;;
        0) log "[dry-run] take back the system journal access (--disable-journal)" ;;
      esac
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
# is fetched (the hub's SHA256SUMS and the feed index are fetched with their
# errors hidden).
if [ "$FEED" -eq 1 ]; then
  choose_fetch "$FEED_URL/"
else
  choose_fetch "$HUB/"
fi

trap cleanup EXIT
trap 'exit 1' HUP INT TERM
make_tmp

if [ "$FEED" -eq 1 ]; then
  # openwrt_feed_ready and openwrt_prepare run as conditions, where set -e
  # does not apply: they handle each failure themselves. openwrt_install,
  # which takes over a script install, runs with set -e.
  if openwrt_feed_ready && openwrt_prepare; then
    openwrt_install
    exit 0
  fi
  log "installing the plain binary instead (as with --no-feed)"
  openwrt_no_binary_over_package
  openwrt_check_cpu
  if [ -z "$TOKEN" ] && [ -z "$ENROLL" ]; then
    die "one of --token or --enroll-token is required for the plain binary"
  fi
  choose_fetch "$HUB/"
fi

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
case "$ENABLE_JOURNAL" in
  1) set -- "$@" --enable-journal ;;
  0) set -- "$@" --enable-journal=false ;;
esac
case "$PROBE_WRITE" in
  1) set -- "$@" --probe-write ;;
  0) set -- "$@" --probe-write=false ;;
esac
OVP_TOKEN="$TOKEN" OVP_ENROLL_TOKEN="$ENROLL" "$TMP/ovp-agent" "$@" ||
  die "ovp-agent install failed"
log "ovp-agent is registered with $INIT and will appear on the hub within 30 seconds"
