#!/usr/bin/env bash
# OmniViewPlus hub in a Proxmox VE LXC container.
#
# Run it as root in the shell of a Proxmox VE node. Take the script of a
# release tag, never of a branch, and read it before you run it:
#
#   curl -fsSLO https://raw.githubusercontent.com/tsix2019/omniviewplus/v0.5.0/packaging/proxmox/omniviewplus-lxc.sh
#   bash omniviewplus-lxc.sh            # see --help for the options
#
# What it does (decision P3-m):
#   1. Downloads the hub release on the Proxmox host over HTTPS, verifies the
#      signature of its SHA256SUMS with the release key embedded below and
#      the SHA-256 of the archive, the same rules as deploy/install-hub.sh
#      (D42, D43), but without exceptions: no key, no OpenSSL that verifies
#      Ed25519 or no valid signature means no install.
#   2. Creates an unprivileged Debian 13 container (pct) and copies the
#      verified archive into it.
#   3. Installs the hub in the container with the layout of
#      deploy/install-hub.sh: /opt/ovp-hub, data in /var/lib/ovp-hub,
#      settings in /etc/ovp-hub/ovp-hub.env, the ovp-hub.service unit from
#      the archive, service user ovp-hub.
#
# The hub in the container is a binary install on purpose (decision P3-z):
# OVP_INSTALL_TYPE is not set, so it keeps the signed self-update (D31-D33)
# like any install-hub.sh install. This script only creates the container and
# runs the standard install in it; no package manager owns the hub that a
# "package" install type would defer upgrades to. This is the one exception
# to the rule that platform packages set OVP_INSTALL_TYPE=package (spec 1, 5).
# Nothing it downloads is run as a script. The copy for the community-scripts
# project is in community/; SUBMITTING.md lists how the two differ.
set -euo pipefail

REPO='tsix2019/omniviewplus'
# The release tag always comes from --version or the API (D43).
GITHUB_API='https://api.github.com'
GITHUB_WEB='https://github.com'

# Release signing key (Ed25519, SubjectPublicKeyInfo PEM). Kept equal to
# internal/ghrelease/pubkey.go by packaging/proxmox/proxmox_test.go.
# BEGIN OVP RELEASE KEY
RELEASE_KEY_PEM='-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEAqxvBURMFv7+j62VpvVhCcizA2RokQ20SOs80nGYXEmA=
-----END PUBLIC KEY-----'
# END OVP RELEASE KEY

# The all-zero placeholder key of development builds. It is not a usable key:
# signatures can be forged for it, so it is refused, not "skipped".
PLACEHOLDER_KEY_PEM='-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=
-----END PUBLIC KEY-----'

# A known Ed25519 signature of SELFTEST_MSG made with a test key (the same
# vector as deploy/install-hub.sh). openssl is only trusted with the release
# key once it accepts this signature and rejects it for a changed message.
SELFTEST_KEY_PEM='-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEAA5AIPmOjU/HaZipcN4Zh+mrP7WBPCQFAjkL5kAyEmo8=
-----END PUBLIC KEY-----'
SELFTEST_MSG='OmniViewPlus install-hub.sh: this openssl verifies Ed25519 signatures'
SELFTEST_SIG_B64='k4lG9S8u42n0eiz1S9j1vfVWdxPR9hC2ozkrZtWOVXO6r7Cs4Dejv3jRoI4EmIZIkbGO+hy2TqXJA1TtVROEDQ=='

# Container defaults: Debian 13, unprivileged, 1 core, 512 MB, 4 GB.
CTID=''
CT_HOSTNAME='omniviewplus'
STORAGE='local-lvm'
TEMPLATE_STORAGE='local'
BRIDGE='vmbr0'
IP='dhcp'
GATEWAY=''
CORES=1
MEMORY=512
DISK=4
DEBIAN=13
OS_UPGRADE=1
KEEP_ON_FAILURE=0
VERSION=''
# CT_CREATED: this run created container $CTID; CT_DONE: the install finished.
CT_CREATED=0
CT_DONE=0
# RUN_MARKER: a random word this run writes into the description of the
# container it creates. Cleanup destroys $CTID only while it still carries
# it, never a container someone else created under the same ID meanwhile.
RUN_MARKER=''

TMP=''
ARCH=''
TAG=''
BASE=''
FILE=''
TEMPLATE=''

log() { printf 'ovp-proxmox: %s\n' "$*"; }
die() {
  printf 'ovp-proxmox: error: %s\n' "$*" >&2
  exit 1
}

usage() {
  cat <<'EOF'
Usage: omniviewplus-lxc.sh [options]

Creates an unprivileged Debian 13 LXC container and installs the OmniViewPlus
hub in it. Run as root on a Proxmox VE node.

  --version X.Y.Z        hub release to install (default: the latest release)
  --ctid N               container ID (default: the next free ID)
  --hostname NAME        container host name (default: omniviewplus)
  --storage NAME         storage for the root disk (default: local-lvm)
  --template-storage N   storage for the Debian template (default: local)
  --bridge NAME          network bridge (default: vmbr0)
  --ip CIDR|dhcp         IPv4 address, e.g. 192.168.1.50/24 (default: dhcp)
  --gateway ADDRESS      IPv4 gateway, with --ip CIDR
  --cores N              CPU cores (default: 1)
  --memory MB            memory in MB (default: 512)
  --disk GB              root disk size in GB (default: 4)
  --no-os-upgrade        do not run apt-get full-upgrade in the new container
  --keep-on-failure      keep the new container if the install fails (it is
                         destroyed by default)
  -h, --help             show this help
EOF
}

# need_value OPTION COUNT: an option that takes a value has one.
need_value() {
  [ "$2" -ge 2 ] || die "$1 needs a value (see --help)"
}

# check_value NAME VALUE REGEX: values end up in pct arguments, some of them
# in comma-separated lists (net0), so each one is checked against what it
# may contain before anything runs. A bash regex anchors at the ends of the
# whole value, so a value with a newline in it does not pass.
check_value() {
  [[ "$2" =~ ^($3)$ ]] || die "invalid $1: $2"
}

parse_args() {
  while [ $# -gt 0 ]; do
    case "$1" in
      --version) need_value "$1" $#; VERSION="${2#v}"; shift 2 ;;
      --ctid) need_value "$1" $#; CTID="$2"; shift 2 ;;
      --hostname) need_value "$1" $#; CT_HOSTNAME="$2"; shift 2 ;;
      --storage) need_value "$1" $#; STORAGE="$2"; shift 2 ;;
      --template-storage) need_value "$1" $#; TEMPLATE_STORAGE="$2"; shift 2 ;;
      --bridge) need_value "$1" $#; BRIDGE="$2"; shift 2 ;;
      --ip) need_value "$1" $#; IP="$2"; shift 2 ;;
      --gateway) need_value "$1" $#; GATEWAY="$2"; shift 2 ;;
      --cores) need_value "$1" $#; CORES="$2"; shift 2 ;;
      --memory) need_value "$1" $#; MEMORY="$2"; shift 2 ;;
      --disk) need_value "$1" $#; DISK="$2"; shift 2 ;;
      --no-os-upgrade) OS_UPGRADE=0; shift ;;
      --keep-on-failure) KEEP_ON_FAILURE=1; shift ;;
      -h | --help) usage; exit 0 ;;
      *) die "unknown option: $1 (see --help)" ;;
    esac
  done
  [ -z "$VERSION" ] || valid_version "$VERSION" || die "invalid --version: $VERSION (want X.Y.Z)"
  [ -z "$CTID" ] || check_value --ctid "$CTID" '[1-9][0-9]{2,8}'
  check_value --hostname "$CT_HOSTNAME" '[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?'
  check_value --storage "$STORAGE" '[A-Za-z][A-Za-z0-9._-]*'
  check_value --template-storage "$TEMPLATE_STORAGE" '[A-Za-z][A-Za-z0-9._-]*'
  check_value --bridge "$BRIDGE" '[A-Za-z][A-Za-z0-9._-]*'
  check_value --ip "$IP" 'dhcp|([0-9]{1,3}\.){3}[0-9]{1,3}/[0-9]{1,2}'
  [ -z "$GATEWAY" ] || check_value --gateway "$GATEWAY" '([0-9]{1,3}\.){3}[0-9]{1,3}'
  if [ -n "$GATEWAY" ] && [ "$IP" = dhcp ]; then
    die "--gateway needs --ip CIDR"
  fi
  check_value --cores "$CORES" '[1-9][0-9]{0,2}'
  check_value --memory "$MEMORY" '[1-9][0-9]{2,6}'
  check_value --disk "$DISK" '[1-9][0-9]{0,4}'
}

# check_host: root on a Proxmox VE node with the tools this script uses.
check_host() {
  [ "$(id -u)" -eq 0 ] || die "please run as root on the Proxmox VE node"
  local tool
  for tool in pct pveam pvesh pvesm curl openssl sha256sum tar od; do
    command -v "$tool" >/dev/null 2>&1 || die "$tool not found: run this on a Proxmox VE node"
  done
}

host_arch() {
  case "$(uname -m)" in
    x86_64 | amd64) ARCH=amd64 ;;
    aarch64 | arm64) ARCH=arm64 ;;
    *) die "the hub is not built for $(uname -m) containers; supported: amd64, arm64" ;;
  esac
}

# fetch URL FILE: HTTPS only, also after redirects.
fetch() {
  curl -fsSL --proto '=https' --proto-redir '=https' --retry 2 -o "$2" "$1"
}

sha256_of() {
  sha256sum "$1" | cut -d ' ' -f 1
}

size_of() {
  wc -c <"$1" | tr -d ' '
}

# valid_version: whether $1 is a release version X.Y.Z[-pre][+build].
valid_version() {
  [[ "$1" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$ ]]
}

# ossl_verify KEY MSG SIG: openssl's Ed25519 check of the file MSG against
# the binary signature SIG; only its exit status counts.
ossl_verify() {
  openssl pkeyutl -verify -pubin -inkey "$1" -rawin -in "$2" -sigfile "$3" >/dev/null 2>&1
}

# ed25519_ok: whether this openssl verifies Ed25519 signatures (OpenSSL 3.0
# or newer). The self-test signature must verify and must not verify a
# changed message.
ed25519_ok() {
  printf '%s\n' "$SELFTEST_KEY_PEM" >"$TMP/st.pem" || return 1
  printf '%s' "$SELFTEST_MSG" >"$TMP/st.msg" || return 1
  printf '%s.' "$SELFTEST_MSG" >"$TMP/st.bad" || return 1
  printf '%s' "$SELFTEST_SIG_B64" | openssl base64 -d -A >"$TMP/st.sig" 2>/dev/null || return 1
  [ "$(size_of "$TMP/st.sig")" = 64 ] || return 1
  ossl_verify "$TMP/st.pem" "$TMP/st.msg" "$TMP/st.sig" || return 1
  if ossl_verify "$TMP/st.pem" "$TMP/st.bad" "$TMP/st.sig"; then
    return 1
  fi
  return 0
}

KEY_NOT_SET='release key not set: this copy of the script has no release signing key embedded, so the download cannot be verified. Use the script of a release tag (see the top of the file)'

# check_release_key refuses the placeholder key, also when it is written
# differently: the 32 key bytes of the PEM must not be all zero. It runs
# before anything is downloaded or created.
check_release_key() {
  [ "$RELEASE_KEY_PEM" != "$PLACEHOLDER_KEY_PEM" ] || die "$KEY_NOT_SET"
  command -v openssl >/dev/null 2>&1 || die "openssl is needed to verify the download"
  printf '%s\n' "$RELEASE_KEY_PEM" >"$TMP/release.pem"
  openssl pkey -pubin -in "$TMP/release.pem" -outform DER -out "$TMP/release.der" 2>/dev/null ||
    die "the embedded release key is not a public key PEM"
  [ "$(size_of "$TMP/release.der")" = 44 ] || die "the embedded release key is not an Ed25519 key"
  local key_hex
  key_hex=$(tail -c 32 "$TMP/release.der" | od -An -v -tx1 | tr -d ' \n')
  [ "$key_hex" != "$(printf '%064d' 0)" ] || die "$KEY_NOT_SET"
  ed25519_ok || die "this openssl cannot verify Ed25519 signatures (OpenSSL 3.0 or newer is needed; found: $(openssl version 2>&1 | head -n 1))"
}

# verify_sums_sig checks $BASE/SHA256SUMS.sig against $TMP/sums with the
# release key. Unlike deploy/install-hub.sh there is no fallback: a Proxmox
# VE node always has OpenSSL 3, so the signature is always required.
verify_sums_sig() {
  fetch "$BASE/SHA256SUMS.sig" "$TMP/sums.sig" || die "could not download SHA256SUMS.sig from $BASE"
  # Exactly 88 base64 characters (64 bytes) and at most one final newline,
  # as ghrelease.VerifySums accepts.
  local lines
  case "$(size_of "$TMP/sums.sig")" in
    88) lines=0 ;;
    89) lines=1 ;;
    *) lines=x ;;
  esac
  if [ "$lines" = x ] || [ "$(wc -l <"$TMP/sums.sig" | tr -d ' ')" != "$lines" ] ||
    ! grep -Eq '^[A-Za-z0-9+/]{85}[AQgw]==$' <<<"$(head -n 1 "$TMP/sums.sig")"; then
    die "SHA256SUMS.sig is not a base64 Ed25519 signature: refusing to install"
  fi
  if ! { openssl base64 -d -A -in "$TMP/sums.sig" -out "$TMP/sums.sig.bin" 2>/dev/null &&
    [ "$(size_of "$TMP/sums.sig.bin")" = 64 ]; }; then
    die "SHA256SUMS.sig is not a base64 Ed25519 signature: refusing to install"
  fi
  ossl_verify "$TMP/release.pem" "$TMP/sums" "$TMP/sums.sig.bin" ||
    die "SHA256SUMS.sig does not match SHA256SUMS: refusing to install"
  log "verified SHA256SUMS.sig with the release key"
}

# download_release downloads and verifies ovp-hub for $ARCH into $TMP/$FILE.
# A valid signature only shows that the release key signed that SHA256SUMS
# once, not for which release (D43), so the version comes from --version or
# from api.github.com and SHA256SUMS must list exactly
# ovp-hub_<version>_linux_<arch>.tar.gz.
download_release() {
  if [ -n "$VERSION" ]; then
    TAG="v$VERSION"
  else
    fetch "$GITHUB_API/repos/$REPO/releases/latest" "$TMP/release.json" ||
      die "could not ask api.github.com for the latest release; pin one with --version X.Y.Z"
    TAG=$(sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$TMP/release.json" | head -n 1)
    VERSION=${TAG#v}
    if [ "$TAG" != "v$VERSION" ] || ! valid_version "$VERSION"; then
      die "api.github.com named an invalid release tag for the latest release"
    fi
  fi
  BASE="$GITHUB_WEB/$REPO/releases/download/$TAG"
  fetch "$BASE/SHA256SUMS" "$TMP/sums" || die "could not download SHA256SUMS from $BASE"
  verify_sums_sig
  FILE="ovp-hub_${VERSION}_linux_${ARCH}.tar.gz"
  local pattern n line want got
  pattern="^[0-9a-f]{64}  $(printf '%s' "$FILE" | sed 's/[.+]/\\&/g')\$"
  n=$(grep -Ec "$pattern" "$TMP/sums") || n=0
  [ "$n" = 1 ] || die "the release $TAG lists no $FILE in its SHA256SUMS (or lists it more than once)"
  line=$(grep -E "$pattern" "$TMP/sums")
  want=${line%% *}
  fetch "$BASE/$FILE" "$TMP/$FILE" || die "could not download $FILE"
  got=$(sha256_of "$TMP/$FILE")
  [ "$got" = "$want" ] || die "SHA-256 mismatch for $FILE: want $want, got $got"
  check_archive
  log "downloaded and verified $FILE"
}

# check_archive checks that the verified archive holds the hub and its unit as
# regular files. Nothing is unpacked on the host but the unit, alone, into the
# private $TMP; the container unpacks the archive.
check_archive() {
  local names member
  names=$(tar -tzf "$TMP/$FILE") || die "could not list $FILE"
  for member in ovp-hub deploy/ovp-hub.service; do
    [ "$(grep -cxF "$member" <<<"$names")" = 1 ] || die "$FILE does not contain $member (exactly once)"
    [[ "$(tar -tvzf "$TMP/$FILE" "$member")" == -* ]] || die "$member in $FILE is not a regular file"
  done
  mkdir "$TMP/unit"
  tar -xzf "$TMP/$FILE" -C "$TMP/unit" deploy/ovp-hub.service || die "could not unpack deploy/ovp-hub.service from $FILE"
  if [ -L "$TMP/unit/deploy/ovp-hub.service" ] || [ ! -f "$TMP/unit/deploy/ovp-hub.service" ] ||
    ! grep -qx 'ExecStart=/opt/ovp-hub/ovp-hub serve' "$TMP/unit/deploy/ovp-hub.service"; then
    die "deploy/ovp-hub.service in $FILE is not the hub's unit"
  fi
  rm -rf "$TMP/unit"
}

# pick_template finds the newest Debian template for $ARCH and downloads it
# to $TEMPLATE_STORAGE unless it is there already (pveam checks its hash).
pick_template() {
  pveam update >/dev/null 2>&1 || log "warning: pveam update failed; using the template list as it is"
  TEMPLATE=$(pveam available --section system | awk '{print $2}' |
    grep -E "^debian-${DEBIAN}-standard_[0-9][0-9A-Za-z.~+-]*_${ARCH}\.tar\.(zst|xz|gz)\$" |
    sort -V | tail -n 1) || TEMPLATE=''
  [ -n "$TEMPLATE" ] || die "pveam lists no debian-${DEBIAN}-standard template for $ARCH"
  local have
  have=$(pveam list "$TEMPLATE_STORAGE" | awk '{print $1}') || die "pveam list $TEMPLATE_STORAGE failed (see --template-storage)"
  if ! grep -qxF "$TEMPLATE_STORAGE:vztmpl/$TEMPLATE" <<<"$have"; then
    log "downloading the template $TEMPLATE to $TEMPLATE_STORAGE"
    pveam download "$TEMPLATE_STORAGE" "$TEMPLATE" >/dev/null || die "pveam download $TEMPLATE_STORAGE $TEMPLATE failed"
  fi
}

create_container() {
  if [ -z "$CTID" ]; then
    CTID=$(pvesh get /cluster/nextid) || die "could not get a free container ID (pvesh get /cluster/nextid)"
    check_value "container ID from pvesh" "$CTID" '[1-9][0-9]{2,8}'
  elif pct status "$CTID" >/dev/null 2>&1; then
    die "container $CTID already exists; pick another --ctid"
  fi
  pvesm status --storage "$STORAGE" >/dev/null 2>&1 || die "storage $STORAGE not found (see --storage)"
  local net="name=eth0,bridge=$BRIDGE,ip=$IP"
  [ -z "$GATEWAY" ] || net="$net,gw=$GATEWAY"
  log "creating container $CTID ($CT_HOSTNAME)"
  # nesting=1: the unit's sandboxing (ProtectSystem, PrivateTmp, ...) needs
  # mount namespaces inside an unprivileged container.
  pct create "$CTID" "$TEMPLATE_STORAGE:vztmpl/$TEMPLATE" \
    --hostname "$CT_HOSTNAME" \
    --ostype debian \
    --unprivileged 1 \
    --features nesting=1 \
    --cores "$CORES" \
    --memory "$MEMORY" \
    --swap 512 \
    --rootfs "$STORAGE:$DISK" \
    --net0 "$net" \
    --onboot 1 \
    --tags omniviewplus \
    --description "OmniViewPlus hub (https://github.com/tsix2019/omniviewplus) $RUN_MARKER" >/dev/null ||
    die "pct create failed"
  CT_CREATED=1
  pct start "$CTID" || die "pct start $CTID failed"
}

# ct_ip waits up to a minute for the container's first IPv4 address.
ct_ip() {
  local i addr
  for i in $(seq 1 60); do
    addr=$(pct exec "$CTID" -- hostname -I 2>/dev/null | tr ' ' '\n' | grep -E '^([0-9]{1,3}\.){3}[0-9]{1,3}$' | head -n 1) || addr=''
    if [ -n "$addr" ]; then
      printf '%s\n' "$addr"
      return 0
    fi
    [ "$i" -eq 60 ] || sleep 1
  done
  return 1
}

# CT_INSTALL runs inside the new container as root, with the verified
# archive at /root/ovp-hub.tar.gz. It is a fixed string: no value from this
# script is put into it. The steps follow deploy/install-hub.sh; the
# container is new, so there is no earlier install to replace and no process
# of the ovp-hub user yet.
# shellcheck disable=SC2016 # expanded in the container, not here
CT_INSTALL='set -eu
[ ! -e /opt/ovp-hub ] || { echo "/opt/ovp-hub exists already" >&2; exit 1; }
umask 022
x=$(mktemp -d)
tar -xzf /root/ovp-hub.tar.gz -C "$x"
rm -f /root/ovp-hub.tar.gz
useradd --system --user-group --home-dir /var/lib/ovp-hub --no-create-home --shell /usr/sbin/nologin ovp-hub
mkdir -p /opt/ovp-hub /etc/ovp-hub /var/lib/ovp-hub
chmod 0700 /var/lib/ovp-hub
chown ovp-hub:ovp-hub /var/lib/ovp-hub
install -m 0755 -o ovp-hub -g ovp-hub "$x/ovp-hub" /opt/ovp-hub/ovp-hub
if [ -d "$x/agents" ]; then
  cp -R "$x/agents" /opt/ovp-hub/agents
  chown -R -h ovp-hub:ovp-hub /opt/ovp-hub/agents
fi
chown -h ovp-hub:ovp-hub /opt/ovp-hub
ln -sf /opt/ovp-hub/ovp-hub /usr/local/bin/ovp-hub
(
  umask 077
  cat >/etc/ovp-hub/ovp-hub.env <<'"'EOF'"'
# OmniViewPlus hub settings. Restart after editing: systemctl restart ovp-hub
# Full reference: https://tsix2019.github.io/omniviewplus/
#OVP_LISTEN=:4399
#OVP_PUBLIC_URL=https://mon.example.com
#OVP_TRUSTED_PROXIES=127.0.0.1/32
#OVP_UPDATE_CHECK=true
#OVP_GITHUB_MIRROR=
# Secret key for encrypting stored credentials; keep this file private.
#OVP_MASTER_KEY=
EOF
)
chmod 0640 /etc/ovp-hub/ovp-hub.env
chown root:ovp-hub /etc/ovp-hub/ovp-hub.env
install -m 0644 "$x/deploy/ovp-hub.service" /etc/systemd/system/ovp-hub.service
rm -rf "$x"
systemctl daemon-reload
systemctl enable --now ovp-hub.service'

install_in_container() {
  local i
  if [ "$OS_UPGRADE" -eq 1 ]; then
    log "updating the container's packages"
    if ! pct exec "$CTID" -- env DEBIAN_FRONTEND=noninteractive apt-get -qq update >/dev/null ||
      ! pct exec "$CTID" -- env DEBIAN_FRONTEND=noninteractive apt-get -qq -y full-upgrade >/dev/null; then
      log "warning: updating the container's packages failed; run apt-get update && apt-get full-upgrade in it later"
    fi
  fi
  pct push "$CTID" "$TMP/$FILE" /root/ovp-hub.tar.gz --perms 0600 || die "pct push $CTID failed"
  log "installing the hub in container $CTID"
  pct exec "$CTID" -- sh -c "$CT_INSTALL" || die "installing the hub in container $CTID failed"
  for i in $(seq 1 30); do
    if pct exec "$CTID" -- systemctl is-active --quiet ovp-hub.service; then
      return 0
    fi
    [ "$i" -eq 30 ] || sleep 1
  done
  die "ovp-hub.service did not start in container $CTID (see: pct exec $CTID -- journalctl -u ovp-hub)"
}

# cleanup runs on exit. A container this run created but did not finish is
# half installed (and would start at boot), so it is stopped and destroyed,
# unless --keep-on-failure asks to keep it for debugging.
cleanup() {
  [ -z "$TMP" ] || rm -rf "$TMP"
  if [ "$CT_CREATED" -eq 1 ] && [ "$CT_DONE" -ne 1 ]; then
    if [ "$KEEP_ON_FAILURE" -eq 1 ]; then
      log "keeping the unfinished container $CTID (--keep-on-failure); remove it with: pct stop $CTID; pct destroy $CTID"
    else
      local conf
      conf=$(pct config "$CTID" 2>/dev/null) || conf=''
      if [ -z "$RUN_MARKER" ] || ! grep -qF -- "$RUN_MARKER" <<<"$conf"; then
        log "warning: container $CTID does not carry this run's marker ($RUN_MARKER) any more; not destroying it"
        return 0
      fi
      log "removing the unfinished container $CTID"
      pct stop "$CTID" >/dev/null 2>&1 || true
      pct destroy "$CTID" >/dev/null 2>&1 ||
        log "warning: could not destroy container $CTID; remove it with: pct stop $CTID; pct destroy $CTID"
    fi
  fi
}

main() {
  parse_args "$@"
  check_host
  host_arch
  TMP=$(mktemp -d)
  trap cleanup EXIT
  RUN_MARKER="ovp-run-$(od -An -N8 -tx1 /dev/urandom | tr -d ' \n')"
  check_value "run marker" "$RUN_MARKER" 'ovp-run-[0-9a-f]{16}'
  trap 'exit 1' INT TERM
  # Everything is verified before a container is created.
  check_release_key
  download_release
  pick_template
  create_container
  local addr
  addr=$(ct_ip) || die "container $CTID got no IPv4 address within a minute (check --bridge and --ip)"
  install_in_container
  CT_DONE=1
  log "OmniViewPlus hub $VERSION is running in container $CTID."
  log "Open http://$addr:4399 and create the administrator."
  log "The setup wizard asks for a one-time setup code: pct exec $CTID -- cat /var/lib/ovp-hub/setup-code"
  log "Settings: /etc/ovp-hub/ovp-hub.env in the container (pct enter $CTID). Logs: journalctl -u ovp-hub"
}

# Test hook: sourced with OVP_PROXMOX_LIB=1, the script only defines its
# variables and functions (packaging/proxmox/proxmox_test.go) and changes
# nothing. It says so on stderr, so that a run that inherited the variable
# by accident does not pass for an install.
if [ "${OVP_PROXMOX_LIB:-}" = 1 ]; then
  printf 'ovp-proxmox: OVP_PROXMOX_LIB=1 is set: only defining functions (a test hook); nothing was done\n' >&2
  return 0
fi

main "$@"
