#!/bin/sh
# OmniViewPlus hub installer for Linux with systemd.
#
#   curl -fsSL https://raw.githubusercontent.com/tsix2019/omniviewplus/main/deploy/install-hub.sh | sudo sh
#
# Downloads the latest release from GitHub, verifies the signature of its
# SHA256SUMS and the SHA-256 of the archive, installs it to /opt/ovp-hub and
# starts the ovp-hub service. Running it again upgrades.
set -eu

REPO='tsix2019/omniviewplus'
PREFIX=/opt/ovp-hub
DATA_DIR=/var/lib/ovp-hub
ENV_DIR=/etc/ovp-hub
UNIT=/etc/systemd/system/ovp-hub.service
LINK=/usr/local/bin/ovp-hub
# The release tag always comes from the API, never through a mirror (D43);
# the mirror only serves downloads.
GITHUB_API='https://api.github.com'
GITHUB_WEB='https://github.com'

MIRROR=''
VERSION=''
UNINSTALL=0
PURGE=0
DRY_RUN=0
TMP=''
STAGE=''
ARCH=''
TAG=''
BASE=''
file=''

# Release signing key (Ed25519, SubjectPublicKeyInfo PEM). Kept equal to
# internal/ghrelease/pubkey.go by deploy/install-hub_sig_test.go.
# BEGIN OVP RELEASE KEY
RELEASE_KEY_PEM='-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEAqxvBURMFv7+j62VpvVhCcizA2RokQ20SOs80nGYXEmA=
-----END PUBLIC KEY-----'
# END OVP RELEASE KEY

# The all-zero placeholder key of development builds: no signature verifies
# against it.
PLACEHOLDER_KEY_PEM='-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=
-----END PUBLIC KEY-----'

# A known Ed25519 signature of SELFTEST_MSG, made with a test key (not the
# release key), checked by deploy/install-hub_sig_test.go. openssl is only
# trusted with the release key once it accepts this signature and rejects
# it for a changed message.
SELFTEST_KEY_PEM='-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEAA5AIPmOjU/HaZipcN4Zh+mrP7WBPCQFAjkL5kAyEmo8=
-----END PUBLIC KEY-----'
SELFTEST_MSG='OmniViewPlus install-hub.sh: this openssl verifies Ed25519 signatures'
SELFTEST_SIG_B64='k4lG9S8u42n0eiz1S9j1vfVWdxPR9hC2ozkrZtWOVXO6r7Cs4Dejv3jRoI4EmIZIkbGO+hy2TqXJA1TtVROEDQ=='

WAYS_OUT='run without --github-mirror, install or upgrade to OpenSSL 3.0 or newer, or verify by hand and install the archive manually (see the docs)'

log() { printf 'ovp-install-hub: %s\n' "$*"; }
die() {
  printf 'ovp-install-hub: error: %s\n' "$*" >&2
  exit 1
}

usage() {
  cat <<'EOF'
Usage: install-hub.sh [options]

  --github-mirror URL   prefix for GitHub download URLs. The release is still
                        looked up at api.github.com, and SHA256SUMS.sig must
                        verify, which needs OpenSSL 3.0 or newer
  --version X.Y.Z       install this release instead of the latest (needed
                        with --github-mirror when api.github.com is unreachable)
  --uninstall           stop and remove the service and program files
  --purge               with --uninstall: also delete the data directory and the
                        whole settings directory /etc/ovp-hub (the ovp-hub user
                        and group are left in place)
  --dry-run             print what would be done without changing anything
  -h, --help            show this help
EOF
}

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

# size_of prints the size of a file in bytes.
size_of() {
  wc -c <"$1" | tr -d ' '
}

# valid_version: whether $1 is a release version X.Y.Z[-pre][+build], the
# part of a tag after "v".
valid_version() {
  case "$1" in
    '' | *[!0-9A-Za-z.+-]*) return 1 ;;
  esac
  printf '%s\n' "$1" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$'
}

# ossl_verify KEY MSG SIG: openssl's Ed25519 check of the file MSG against
# the binary signature SIG; only its exit status counts.
ossl_verify() {
  openssl pkeyutl -verify -pubin -inkey "$1" -rawin -in "$2" -sigfile "$3" >/dev/null 2>&1
}

# ed25519_ok: whether this openssl verifies Ed25519 signatures (pkeyutl
# -rawin needs OpenSSL 3.0 or newer). The self-test signature must verify,
# and must not verify a changed message.
ed25519_ok() {
  command -v openssl >/dev/null 2>&1 || return 1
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

# The D44 refusals: with --github-mirror, a host whose openssl is missing or
# cannot verify Ed25519 is not let through.
NO_OPENSSL_MSG='--github-mirror needs a signature check, but openssl is not installed'
old_openssl_msg() {
  printf '%s' "--github-mirror needs a signature check, but this openssl cannot verify Ed25519 signatures (OpenSSL 3.0 or newer is needed; found: $(openssl version 2>&1 | head -n 1))"
}

# dry_run_openssl reports, for --dry-run with --github-mirror, whether this
# host would refuse the install.
dry_run_openssl() {
  if ! command -v openssl >/dev/null 2>&1; then
    log "[dry-run] this host would refuse: $NO_OPENSSL_MSG; $WAYS_OUT"
  elif ! ed25519_ok; then
    log "[dry-run] this host would refuse: $(old_openssl_msg); $WAYS_OUT"
  else
    log "[dry-run] this host's openssl verifies Ed25519 signatures"
  fi
}

# verify_sums_sig checks $BASE/SHA256SUMS.sig against $TMP/sums with the
# release key (D42, D44). With --github-mirror it must verify: the mirror is
# what the signature guards against. Without one, the files come from
# github.com over TLS, and a missing key or an openssl that cannot check
# Ed25519 leaves only the SHA-256 check, as before.
verify_sums_sig() {
  if [ "$RELEASE_KEY_PEM" = "$PLACEHOLDER_KEY_PEM" ]; then
    [ -z "$MIRROR" ] || die "release key not set: this install-hub.sh has no release signing key embedded, so downloads through --github-mirror cannot be verified; run it without --github-mirror"
    log "no release key is embedded in this script; skipping the SHA256SUMS signature check"
    return 0
  fi
  fetch "$BASE/SHA256SUMS.sig" "$TMP/sums.sig" || die "could not download SHA256SUMS.sig from $BASE"
  # Exactly 88 base64 characters (64 bytes, canonical padding) and at most
  # one final newline, as ghrelease.VerifySums accepts.
  case "$(size_of "$TMP/sums.sig")" in
    88) lines=0 ;;
    89) lines=1 ;;
    *) lines=x ;;
  esac
  if [ "$lines" = x ] || [ "$(wc -l <"$TMP/sums.sig" | tr -d ' ')" != "$lines" ] ||
    ! head -n 1 "$TMP/sums.sig" | grep -Eq '^[A-Za-z0-9+/]{85}[AQgw]==$'; then
    die "SHA256SUMS.sig is not a base64 Ed25519 signature: refusing to install"
  fi
  if ! command -v openssl >/dev/null 2>&1; then
    [ -z "$MIRROR" ] || die "$NO_OPENSSL_MSG; $WAYS_OUT"
    log "warning: openssl is not installed; SHA256SUMS is checked by its SHA-256 only"
    return 0
  fi
  if ! ed25519_ok; then
    [ -z "$MIRROR" ] || die "$(old_openssl_msg); $WAYS_OUT"
    log "warning: this openssl cannot verify Ed25519 signatures; SHA256SUMS is checked by its SHA-256 only"
    return 0
  fi
  printf '%s\n' "$RELEASE_KEY_PEM" >"$TMP/release.pem"
  if ! { openssl base64 -d -A -in "$TMP/sums.sig" -out "$TMP/sums.sig.bin" 2>/dev/null &&
    [ "$(size_of "$TMP/sums.sig.bin")" = 64 ]; }; then
    die "SHA256SUMS.sig is not a base64 Ed25519 signature: refusing to install"
  fi
  ossl_verify "$TMP/release.pem" "$TMP/sums" "$TMP/sums.sig.bin" ||
    die "SHA256SUMS.sig does not match SHA256SUMS: refusing to install"
  log "verified SHA256SUMS.sig with the release key"
}

# download_release downloads and verifies the ovp-hub archive for $ARCH into
# $TMP/$file.
#
# A valid signature only shows that the release key signed that SHA256SUMS
# once, not for which release, so a mirror could replay an older one (D43).
# The version comes from --version or from api.github.com, never through
# the mirror, and SHA256SUMS must list exactly ovp-hub_<version>_linux_<arch>.
# Only without a mirror, when the API cannot be reached, is the newest
# archive listed under releases/latest taken, as before.
download_release() {
  if [ -n "$VERSION" ]; then
    valid_version "$VERSION" || die "invalid --version: $VERSION (want X.Y.Z)"
    TAG="v$VERSION"
  elif fetch "$GITHUB_API/repos/$REPO/releases/latest" "$TMP/release.json"; then
    TAG=$(sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$TMP/release.json" | head -n 1)
    VERSION=${TAG#v}
    if [ "$TAG" != "v$VERSION" ] || ! valid_version "$VERSION"; then
      die "api.github.com named an invalid release tag for the latest release"
    fi
  elif [ -n "$MIRROR" ]; then
    die "could not ask api.github.com for the latest release, and --github-mirror is not trusted to name it; pin the release with --version X.Y.Z"
  else
    log "warning: could not ask api.github.com for the latest release; using the newest ovp-hub listed under releases/latest"
  fi
  if [ -n "$TAG" ]; then
    BASE="$GITHUB_WEB/$REPO/releases/download/$TAG"
  else
    BASE="$GITHUB_WEB/$REPO/releases/latest/download"
  fi
  if [ -n "$MIRROR" ]; then
    BASE="$MIRROR/$BASE"
  fi

  fetch "$BASE/SHA256SUMS" "$TMP/sums" || die "could not download SHA256SUMS from $BASE"
  verify_sums_sig
  if [ -n "$TAG" ]; then
    file="ovp-hub_${VERSION}_linux_${ARCH}.tar.gz"
    pattern="^[0-9a-f]{64}  $(printf '%s' "$file" | sed 's/[.+]/\\&/g')\$"
    n=$(grep -Ec "$pattern" "$TMP/sums") || n=0
    [ "$n" = 1 ] || die "the release $TAG lists no $file in its SHA256SUMS (or lists it more than once)"
    line=$(grep -E "$pattern" "$TMP/sums")
  else
    line=$(grep -E "^[0-9a-f]{64}  ovp-hub_[^ /]+_linux_${ARCH}\\.tar\\.gz\$" "$TMP/sums" | tail -n 1) || line=''
    [ -n "$line" ] || die "the latest release has no ovp-hub for linux_$ARCH"
  fi
  want=${line%% *}
  file=${line##* }
  fetch "$BASE/$file" "$TMP/$file" || die "could not download $file"
  got=$(sha256_of "$TMP/$file")
  [ "$got" = "$want" ] || die "SHA-256 mismatch for $file: want $want, got $got"
}

# SVC_USER owns $PREFIX (the hub updates itself in place) and $DATA_DIR.
SVC_USER=ovp-hub

# remove_owned_dir DIR: deletes DIR for --uninstall. $PREFIX and $DATA_DIR
# belong to the service user, who could hold a directory open inside them
# and swap an entry for a symlink while rm walks the tree; rm, which goes by
# path, would then delete through the link with root's rights. So root never
# walks such a tree: the contents are deleted with the rights of the service
# user, and root only removes the then empty DIR, which cannot be swapped
# (its parent is root's). Anything left is named. A directory owned by the
# account running this script ($ENV_DIR) is deleted directly, but only if no
# other account can write anywhere in it. (The same approach as
# remove_owned_dir in install.sh, phase-1 decision 2.)
remove_owned_dir() {
  if [ -L "$1" ]; then
    die "$1 is a symlink, not the hub's directory; remove it by hand"
  fi
  [ -d "$1" ] || return 0
  if [ "$DRY_RUN" -eq 1 ]; then
    log "[dry-run] remove $1 (the contents as the $SVC_USER user if it owns it, then the empty directory)"
    return 0
  fi
  me=$(id -u)
  mine=$(find "$1/." -prune -user "$me" -print) || die "could not check the owner of $1"
  if [ -n "$mine" ]; then
    foreign=$(foreign_dirs "$1" "$me") || die "could not check the directories in $1"
    if [ -n "$foreign" ]; then
      die "another account can write to $(printf '%s' "$foreign" | sed -n 1p) in $1. $(by_hand_hint "$1")"
    fi
    rm -rf "$1" || die "could not remove $1"
    return 0
  fi
  svc_uid=$(id -u "$SVC_USER" 2>/dev/null) || svc_uid=''
  if [ "$me" -ne 0 ] || [ -z "$svc_uid" ] || [ -z "$(find "$1/." -prune -user "$svc_uid" -print)" ]; then
    die "$1 belongs neither to this account nor to the $SVC_USER user; remove it by hand"
  fi
  command -v su >/dev/null 2>&1 || die "su is needed to remove $1 as the $SVC_USER user. $(by_hand_hint "$1")"
  # The command is a fixed string: su runs it in DIR, the working directory
  # it inherits from this subshell, so no path is put into it.
  (cd "$1" && su -s /bin/sh -c 'rm -rf -- ./* ./.[!.]* ./..?*' "$SVC_USER") ||
    log "removing the contents of $1 as the $SVC_USER user reported an error"
  if ! rmdir "$1" 2>/dev/null; then
    left=$(find "$1/." ! -name . -prune -print 2>/dev/null | sed 's|.*/||' | sed 5q | tr '\n' ' ')
    die "could not remove everything in $1 (left: $left). $(by_hand_hint "$1")"
  fi
}

# foreign_dirs DIR UID: prints the directories in DIR (DIR included) that
# UID does not own or that the group or others may write to. -prune stops at
# each one: root does not walk into a tree another account controls.
foreign_dirs() {
  find "$1" -type d \( ! -user "$2" -o -perm -0002 -o -perm -0020 \) -prune -print
}

# by_hand_hint DIR: how to remove a directory of the service user by hand
# without the race that remove_owned_dir avoids.
by_hand_hint() {
  printf '%s' "Remove it by hand, but not with a plain rm -rf as root while processes of the $SVC_USER user may run: they could swap a directory in $1 for a symlink, and rm would then delete files outside it. Either kill every process of that user (pkill -KILL -u $SVC_USER, then check that pgrep -u $SVC_USER prints nothing) and delete $1 as root, or empty it as the $SVC_USER user, who can only empty it, and then rmdir $1 as root."
}

# remove_stage: deletes $STAGE, the root-owned directory (mode 0700) the
# install prepares files in, and clears STAGE. On an upgrade it also holds
# old-agents, the previous $PREFIX/agents renamed out of the way. That tree
# still belongs to the service user, and a process of that user may hold a
# directory in it open from before the rename and swap an entry for a
# symlink while rm walks it. GNU rm guards against that, BusyBox rm does
# not. So, as in remove_owned_dir, root never walks it: the contents are
# deleted as the service user and root only removes the empty directory
# (its entry in $STAGE, which only root can change). The rest of $STAGE is
# what root put there. Anything left is named and the stage is kept, since
# the install itself has worked by then.
remove_stage() {
  [ -n "$STAGE" ] || return 0
  old="$STAGE/old-agents"
  if [ -L "$old" ] || { [ -e "$old" ] && [ ! -d "$old" ]; }; then
    rm -f "$old" # a link or a file: unlinked, never followed
  elif [ -d "$old" ]; then
    why=''
    if command -v su >/dev/null 2>&1; then
      # A fixed command, run in the directory su inherits: no path in it.
      (cd "$old" && su -s /bin/sh -c 'rm -rf -- ./* ./.[!.]* ./..?*' "$SVC_USER") ||
        log "removing the previous agents as the $SVC_USER user reported an error"
    else
      why=' (su not found)'
    fi
    if ! rmdir "$old" 2>/dev/null; then
      left=$(find "$old/." ! -name . -prune -print 2>/dev/null | sed 's|.*/||' | sed 5q | tr '\n' ' ')
      log "warning: could not remove everything in $old$why (left: $left). Remove $STAGE by hand, but not with a plain rm -rf as root while processes of the $SVC_USER user may run: stop the hub, kill every process of that user (pkill -KILL -u $SVC_USER, then check that pgrep -u $SVC_USER prints nothing), delete $STAGE as root and start the hub again."
      STAGE=''
      return 0
    fi
  fi
  rm -rf "$STAGE"
  STAGE=''
}

# set_version takes the value of --version, with or without a leading "v".
# An empty one is an error: it would quietly mean "the latest release".
set_version() {
  VERSION="${1#v}"
  [ -n "$VERSION" ] || die "--version needs a value (X.Y.Z)"
}

# Test hook: sourced with OVP_INSTALL_HUB_LIB=1, the script only defines its
# variables and functions (deploy/install-hub_sig_test.go) and changes
# nothing. It says so on stderr, so a run that inherited the variable by
# accident (sudo -E) does not pass for an install.
if [ "${OVP_INSTALL_HUB_LIB:-}" = 1 ]; then
  printf 'ovp-install-hub: OVP_INSTALL_HUB_LIB=1 is set: only defining functions (a test hook); nothing was done\n' >&2
  return 0
fi

while [ $# -gt 0 ]; do
  case "$1" in
    --github-mirror)
      [ $# -ge 2 ] || die "--github-mirror needs a value"
      MIRROR="$2"
      shift 2
      ;;
    --github-mirror=*) MIRROR="${1#*=}"; shift ;;
    --version)
      [ $# -ge 2 ] || die "--version needs a value (X.Y.Z)"
      set_version "$2"
      shift 2
      ;;
    --version=*) set_version "${1#*=}"; shift ;;
    --uninstall) UNINSTALL=1; shift ;;
    --purge) PURGE=1; shift ;;
    --dry-run) DRY_RUN=1; shift ;;
    -h | --help) usage; exit 0 ;;
    *) die "unknown option: $1 (see --help)" ;;
  esac
done
MIRROR="${MIRROR%/}"
if [ -n "$VERSION" ]; then
  valid_version "$VERSION" || die "invalid --version: $VERSION (want X.Y.Z)"
fi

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
  remove_owned_dir "$PREFIX"
  if [ "$PURGE" -eq 1 ]; then
    remove_owned_dir "$DATA_DIR"
    remove_owned_dir "$ENV_DIR"
    log "ovp-hub and its data were removed"
  else
    log "ovp-hub was removed; data kept in $DATA_DIR (use --purge to delete it)"
  fi
  exit 0
fi

# Refused before anything is downloaded: through a mirror, only a signature
# can show the files are the release's.
if [ -n "$MIRROR" ] && [ "$RELEASE_KEY_PEM" = "$PLACEHOLDER_KEY_PEM" ]; then
  die "release key not set: this install-hub.sh has no release signing key embedded, so downloads through --github-mirror cannot be verified; run it without --github-mirror"
fi

cleanup() {
  [ -z "$TMP" ] || rm -rf "$TMP"
  remove_stage
}

if [ "$DRY_RUN" -eq 1 ]; then
  if [ -n "$VERSION" ]; then
    log "[dry-run] install release v$VERSION (--version)"
  else
    log "[dry-run] ask $GITHUB_API for the latest release (never through the mirror)"
  fi
  dl="$GITHUB_WEB/$REPO/releases/download/<tag>"
  [ -z "$MIRROR" ] || dl="$MIRROR/$dl"
  log "[dry-run] download $dl/SHA256SUMS and ovp-hub_<version>_linux_$ARCH.tar.gz"
  if [ "$RELEASE_KEY_PEM" = "$PLACEHOLDER_KEY_PEM" ]; then
    log "[dry-run] no release key is embedded in this script: SHA256SUMS.sig is not checked"
  elif [ -n "$MIRROR" ]; then
    log "[dry-run] verify SHA256SUMS.sig with the embedded release key and openssl (required with --github-mirror: OpenSSL 3.0 or newer)"
    # The self-test only writes into a private temporary directory.
    TMP=$(mktemp -d)
    trap cleanup EXIT
    dry_run_openssl
  else
    log "[dry-run] verify SHA256SUMS.sig with the embedded release key and openssl (skipped with a warning without OpenSSL 3.0 or newer)"
  fi
  log "[dry-run] verify SHA-256, install to $PREFIX, create user ovp-hub"
  log "[dry-run] install $UNIT, then: systemctl enable --now ovp-hub.service"
  exit 0
fi

TMP=$(mktemp -d)
trap cleanup EXIT
trap 'exit 1' INT TERM

download_release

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
  # replaced. The old one is renamed into the root-owned stage, out of the
  # service user's reach by path, and remove_stage deletes it there.
  if [ -e "$PREFIX/agents" ] || [ -L "$PREFIX/agents" ]; then
    mv -T "$PREFIX/agents" "$STAGE/old-agents"
  fi
  mv -T "$STAGE/agents" "$PREFIX/agents"
fi
remove_stage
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
