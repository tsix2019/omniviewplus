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

docker run --rm --network none --user "$(id -u):$(id -g)" --env HOME=/tmp \
  --volume "$PKG:/build" --workdir /build \
  "$IMAGE" --build-version "$VERSION" --build-dir /build/out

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
