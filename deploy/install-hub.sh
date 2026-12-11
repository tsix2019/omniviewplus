#!/bin/sh
# OmniViewPlus hub installer for Linux with systemd.
#
#   curl -fsSL https://raw.githubusercontent.com/tsix2019/omniviewplus/main/deploy/install-hub.sh | sudo sh
#
# Downloads the latest release from GitHub, verifies its SHA-256, installs it
# to /opt/ovp-hub and starts the ovp-hub service. Running it again upgrades.
set -eu

REPO='tsix2019/omniviewplus'
PREFIX=/opt/ovp-hub
DATA_DIR=/var/lib/ovp-hub
ENV_DIR=/etc/ovp-hub
UNIT=/etc/systemd/system/ovp-hub.service
LINK=/usr/local/bin/ovp-hub

MIRROR=''
UNINSTALL=0
PURGE=0
DRY_RUN=0
TMP=''
STAGE=''
ARCH=''

log() { printf 'ovp-install-hub: %s\n' "$*"; }
die() {
  printf 'ovp-install-hub: error: %s\n' "$*" >&2
  exit 1
}

usage() {
  cat <<'EOF'
Usage: install-hub.sh [options]

  --github-mirror URL   prefix for GitHub download URLs
  --uninstall           stop and remove the service and program files
  --purge               with --uninstall: also delete the data directory and env file
                        (the ovp-hub user and group are left in place)
  --dry-run             print what would be done without changing anything
  -h, --help            show this help
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --github-mirror)
      [ $# -ge 2 ] || die "--github-mirror needs a value"
      MIRROR="$2"
      shift 2
      ;;
    --github-mirror=*) MIRROR="${1#*=}"; shift ;;
    --uninstall) UNINSTALL=1; shift ;;
    --purge) PURGE=1; shift ;;
    --dry-run) DRY_RUN=1; shift ;;
    -h | --help) usage; exit 0 ;;
    *) die "unknown option: $1 (see --help)" ;;
  esac
done
MIRROR="${MIRROR%/}"

run() {
  if [ "$DRY_RUN" -eq 1 ]; then
    log "[dry-run] $*"
  else
    "$@"
  fi
}

fetch() {
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL -o "$2" "$1"
  elif command -v wget >/dev/null 2>&1; then
    wget -q -O "$2" "$1"
  else
    die "need curl or wget to download files"
  fi
}

sha256_of() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | cut -d ' ' -f 1
  elif command -v openssl >/dev/null 2>&1; then
    openssl dgst -sha256 "$1" | sed 's/^.*= *//'
  else
    die "need sha256sum or openssl to verify downloads"
  fi
}

[ "$(uname -s)" = Linux ] || die "this installer supports Linux only; use Docker on other systems"
case "$(uname -m)" in
  x86_64 | amd64) ARCH=amd64 ;;
  aarch64 | arm64) ARCH=arm64 ;;
  armv7* | armv8l) ARCH=armv7 ;;
  *) die "the hub is not built for $(uname -m); supported: amd64, arm64, armv7" ;;
esac
if [ "$DRY_RUN" -eq 0 ]; then
  [ -d /run/systemd/system ] || die "systemd is required; use Docker on systems without it"
  [ "$(id -u)" -eq 0 ] || die "please run as root (for example with sudo)"
fi

if [ "$UNINSTALL" -eq 1 ]; then
  run systemctl disable --now ovp-hub.service || true
  run rm -f "$UNIT" "$LINK"
  run systemctl daemon-reload
  run rm -rf "$PREFIX"
  if [ "$PURGE" -eq 1 ]; then
    run rm -rf "$DATA_DIR" "$ENV_DIR"
    log "ovp-hub and its data were removed"
  else
    log "ovp-hub was removed; data kept in $DATA_DIR (use --purge to delete it)"
  fi
  exit 0
fi

BASE="https://github.com/$REPO/releases/latest/download"
if [ -n "$MIRROR" ]; then
  BASE="$MIRROR/$BASE"
fi

if [ "$DRY_RUN" -eq 1 ]; then
  log "[dry-run] download $BASE/SHA256SUMS and the newest ovp-hub for linux_$ARCH"
  log "[dry-run] verify SHA-256, install to $PREFIX, create user ovp-hub"
  log "[dry-run] install $UNIT, then: systemctl enable --now ovp-hub.service"
  exit 0
fi

cleanup() {
  [ -z "$TMP" ] || rm -rf "$TMP"
  [ -z "$STAGE" ] || rm -rf "$STAGE"
}
TMP=$(mktemp -d)
trap cleanup EXIT
trap 'exit 1' INT TERM

fetch "$BASE/SHA256SUMS" "$TMP/sums" || die "could not download SHA256SUMS from $BASE"
line=$(grep -E "^[0-9a-f]{64}  ovp-hub_[^ /]+_linux_${ARCH}\\.tar\\.gz\$" "$TMP/sums" | tail -n 1) || line=''
[ -n "$line" ] || die "the latest release has no ovp-hub for linux_$ARCH"
want=${line%% *}
file=${line##* }
fetch "$BASE/$file" "$TMP/$file" || die "could not download $file"
got=$(sha256_of "$TMP/$file")
[ "$got" = "$want" ] || die "SHA-256 mismatch for $file: want $want, got $got"

mkdir "$TMP/x"
tar -xzf "$TMP/$file" -C "$TMP/x"
[ -f "$TMP/x/ovp-hub" ] || die "$file does not contain ovp-hub"
[ -f "$TMP/x/deploy/ovp-hub.service" ] || die "$file does not contain deploy/ovp-hub.service"
log "downloaded and verified $file"

if ! id ovp-hub >/dev/null 2>&1; then
  if command -v useradd >/dev/null 2>&1; then
    useradd --system --user-group --home-dir "$DATA_DIR" --no-create-home --shell /usr/sbin/nologin ovp-hub
  else
    addgroup -S ovp-hub
    adduser -S -D -H -h "$DATA_DIR" -s /sbin/nologin -G ovp-hub ovp-hub
  fi
fi

mkdir -p "$PREFIX" "$ENV_DIR" "$DATA_DIR"
chmod 0700 "$DATA_DIR"
chown ovp-hub:ovp-hub "$DATA_DIR"

# $PREFIX belongs to the service user (the hub updates itself in place), so
# on a re-run nothing is written through a path in it: cp and chmod would
# follow a symbolic link planted there. Files are prepared in a root-owned
# directory on the same filesystem and moved in by rename(2), which replaces
# a link instead of following it; -T keeps mv from moving into a directory
# (or a link to one) that sits at the destination (spec 7.7).
STAGE=$(mktemp -d "$(dirname "$PREFIX")/.ovp-hub-stage.XXXXXX")
install -m 0755 -o ovp-hub -g ovp-hub "$TMP/x/ovp-hub" "$STAGE/ovp-hub"
if [ -d "$TMP/x/agents" ]; then
  cp -R "$TMP/x/agents" "$STAGE/agents"
  chown -R -h ovp-hub:ovp-hub "$STAGE/agents"
fi
mv -fT "$STAGE/ovp-hub" "$PREFIX/ovp-hub"
if [ -d "$STAGE/agents" ]; then
  # The hub imports the bundled agents into its data directory at start, but
  # only once a pending self-update has settled (been confirmed), so the
  # previous release's copies were imported long ago and this directory is
  # replaced. The old one is renamed into the stage first and deleted there,
  # where the service user cannot swap paths under rm.
  if [ -e "$PREFIX/agents" ] || [ -L "$PREFIX/agents" ]; then
    mv -T "$PREFIX/agents" "$STAGE/old-agents"
  fi
  mv -T "$STAGE/agents" "$PREFIX/agents"
fi
rm -rf "$STAGE"
STAGE=''
chown -h ovp-hub:ovp-hub "$PREFIX"
ln -sf "$PREFIX/ovp-hub" "$LINK"

if [ ! -e "$ENV_DIR/ovp-hub.env" ] && [ ! -L "$ENV_DIR/ovp-hub.env" ]; then
  # The file may hold OVP_MASTER_KEY: never create it world-readable.
  (
    umask 077
    cat >"$ENV_DIR/ovp-hub.env" <<'EOF'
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
  chmod 0640 "$ENV_DIR/ovp-hub.env"
  chown root:ovp-hub "$ENV_DIR/ovp-hub.env"
fi

cp "$TMP/x/deploy/ovp-hub.service" "$UNIT"
chmod 0644 "$UNIT"
systemctl daemon-reload
systemctl enable ovp-hub.service || die "systemctl enable ovp-hub.service failed"
systemctl restart ovp-hub.service || die "systemctl restart ovp-hub.service failed (see: journalctl -u ovp-hub)"

log "ovp-hub is running. Open http://<this-host>:4399 to create the administrator."
log "The setup wizard asks for a one-time setup code: sudo cat $DATA_DIR/setup-code,"
log "or journalctl -u ovp-hub | grep setup_code= (there is none once an administrator exists)."
log "Settings: $ENV_DIR/ovp-hub.env   Data: $DATA_DIR   Logs: journalctl -u ovp-hub"
