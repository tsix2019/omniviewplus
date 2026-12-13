#!/bin/sh
# Builds the OmniViewPlus agent QPKGs for QNAP (x86_64 and arm_64) with
# QNAP's QDK. QDK runs in the container built from Dockerfile.qdk, without
# network access, so the build machine only needs Docker.
#
#   build.sh VERSION AMD64_AGENT ARM64_AGENT OUT_DIR
#
# VERSION is x.y.z with at most 10 characters (QPKG_VER; pre-releases are
# refused); the two agents are the ovp-agent binaries of the linux amd64 and
# arm64 release archives. Writes
# OUT_DIR/omniviewplus-agent_VERSION_qnap_x86_64.qpkg and
# OUT_DIR/omniviewplus-agent_VERSION_qnap_arm_64.qpkg and prints both paths.
# Exits with 2 on bad arguments, before running Docker.
#
# qbuild runs as root inside the container (decision P3-x): first every file
# of the package tree is given to root (0:0) and the time SOURCE_DATE_EPOCH
# (default 0), and TAR_OPTIONS makes GNU tar in the container record owner
# 0:0, that time and name order for whatever qbuild packs, so the archive
# says root owns every installed file and holds no build machine user or
# time. Then the tree is given back to the caller. Not covered: QDK's own
# QPKG header (it may record the build date) and how qbuild copies and
# compresses, so two builds may still differ in bytes (unverified until the
# first QDK run, decision P3-j).
#
# Not run with the real QDK yet (decision P3-j): the qbuild flags and the
# output file name come from QDK's documentation and are checked by the
# first CI run.
set -eu
LC_ALL=C
export LC_ALL

if [ $# -ne 4 ]; then
  echo "usage: $0 VERSION AMD64_AGENT ARM64_AGENT OUT_DIR" >&2
  exit 2
fi
VERSION=$1
AMD64=$2
ARM64=$3
OUT=$4

case "$VERSION" in
  *[!0-9.]* | .* | *. | *..* | *.*.*.*) VERSION_OK=no ;;
  *.*.*) VERSION_OK=yes ;;
  *) VERSION_OK=no ;;
esac
EPOCH=${SOURCE_DATE_EPOCH:-0}
case "$EPOCH" in
  '' | *[!0-9]*)
    echo "build.sh: SOURCE_DATE_EPOCH must be a number of seconds" >&2
    exit 2
    ;;
esac
if [ "$VERSION_OK" != yes ] || [ ${#VERSION} -gt 10 ]; then
  echo "build.sh: version must be x.y.z with at most 10 characters (QPKG_VER, no pre-releases), got '$VERSION'" >&2
  exit 2
fi
for f in "$AMD64" "$ARM64"; do
  if [ ! -f "$f" ]; then
    echo "build.sh: $f not found" >&2
    exit 2
  fi
done

HERE=$(cd "$(dirname "$0")" && pwd)
ROOT=$(cd "$HERE/../.." && pwd)
IMAGE=omniviewplus-qdk:2.5.4

# The Dockerfile needs no build context.
docker build --quiet --tag "$IMAGE" - <"$HERE/Dockerfile.qdk" >/dev/null

umask 022
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT
PKG="$WORK/OmniViewPlusAgent"
cp -R "$HERE/qpkg" "$PKG"
mkdir -p "$PKG/x86_64" "$PKG/arm_64"
cp "$AMD64" "$PKG/x86_64/ovp-agent"
cp "$ARM64" "$PKG/arm_64/ovp-agent"
cp "$ROOT/LICENSE" "$ROOT/NOTICE" "$PKG/shared/"
# Fixed modes, whatever the checkout and the umask gave.
find "$PKG" -type d -exec chmod 0755 {} +
find "$PKG" -type f -exec chmod 0644 {} +
chmod 0755 "$PKG/x86_64/ovp-agent" "$PKG/arm_64/ovp-agent" "$PKG/shared/OmniViewPlusAgent.sh"

# In the container: $1 epoch, $2 version, $3 the caller's uid:gid, $4 the
# package tree. The trap gives the tree back even when qbuild fails, so that
# the caller can delete it. Root in the container keeps only what this needs:
# CHOWN for the two chowns, DAC_OVERRIDE and FOWNER to read, write and touch
# files of the caller before they are root's. No MKNOD, no new privileges.
# shellcheck disable=SC2016 # expanded by the shell in the container
docker run --rm --network none --volume "$PKG:/build" --workdir /build \
  --cap-drop ALL --cap-add CHOWN --cap-add DAC_OVERRIDE --cap-add FOWNER \
  --security-opt no-new-privileges \
  --entrypoint /bin/sh "$IMAGE" -c '
    set -eu
    trap "chown -R -h \"\$3\" \"\$4\"" EXIT
    chown -R -h 0:0 "$4"
    find "$4" -exec touch -h -d "@$1" {} +
    TAR_OPTIONS="--owner=0 --group=0 --numeric-owner --mtime=@$1 --sort=name"
    export TAR_OPTIONS
    qbuild --build-version "$2" --build-dir "$4/out"
  ' sh "$EPOCH" "$VERSION" "$(id -u):$(id -g)" /build

mkdir -p "$OUT"
OUT=$(cd "$OUT" && pwd)
for arch in x86_64 arm_64; do
  src="$PKG/out/OmniViewPlusAgent_${VERSION}_${arch}.qpkg"
  if [ ! -f "$src" ]; then
    echo "build.sh: qbuild did not write $(basename "$src"); it wrote:" >&2
    ls -l "$PKG/out" >&2 || true
    exit 1
  fi
  cp "$src" "$OUT/omniviewplus-agent_${VERSION}_qnap_${arch}.qpkg"
  echo "$OUT/omniviewplus-agent_${VERSION}_qnap_${arch}.qpkg"
done
