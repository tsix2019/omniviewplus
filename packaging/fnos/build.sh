#!/bin/sh
# Packs the two fnOS apps, omniviewplus-hub and omniviewplus-agent, with
# fnpack. Both are Docker apps: the packages hold a Compose file, lifecycle
# scripts, wizards and icons, but no binaries.
#
#   build.sh VERSION OUT_DIR
#
# VERSION is x.y.z (pre-releases are refused: the Compose files pull the
# image of exactly this version). FNPACK is the fnpack binary (default:
# fnpack on PATH); the caller verifies it against fnpack.sha256 first. When
# FNOS_DEVELOPER_KEY and FNOS_DEVELOPER_CRT both name the developer key and
# certificate files, the packages are signed; otherwise they are packed with
# --nosign and named *_unsigned.fpk (fnOS calls these local debug packages;
# decision P3-i: releases ship unsigned until a certificate exists). Writes
# OUT_DIR/omniviewplus-{hub,agent}_VERSION_fnos[_unsigned].fpk and prints
# both paths. Exits with 2 on bad arguments.
#
# Not run with the real fnpack yet (decision P3-j): its flags and where it
# writes the .fpk come from fnOS's documentation and are checked by the
# first CI run.
set -eu
LC_ALL=C
export LC_ALL

if [ $# -ne 2 ]; then
  echo "usage: $0 VERSION OUT_DIR" >&2
  exit 2
fi
VERSION=$1
OUT=$2
FNPACK=${FNPACK:-fnpack}

case "$VERSION" in
  *[!0-9.]* | .* | *. | *..* | *.*.*.*) VERSION_OK=no ;;
  *.*.*) VERSION_OK=yes ;;
  *) VERSION_OK=no ;;
esac
if [ "$VERSION_OK" != yes ]; then
  echo "build.sh: version must be x.y.z (no pre-releases), got '$VERSION'" >&2
  exit 2
fi
if [ -n "${FNOS_DEVELOPER_KEY:-}" ] && [ -n "${FNOS_DEVELOPER_CRT:-}" ]; then
  set -- --key "$FNOS_DEVELOPER_KEY" --cert "$FNOS_DEVELOPER_CRT"
  SUFFIX=""
else
  set -- --nosign
  SUFFIX="_unsigned"
fi

HERE=$(cd "$(dirname "$0")" && pwd)
umask 022
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT
mkdir -p "$OUT"
OUT=$(cd "$OUT" && pwd)

for app in hub agent; do
  stage="$WORK/omniviewplus-$app"
  cp -R "$HERE/$app" "$stage"
  # VERSION holds only digits and dots, so it is safe in the sed expression.
  for f in manifest app/docker/docker-compose.yaml; do
    sed "s/@VERSION@/$VERSION/g" "$stage/$f" >"$stage/$f.tmp"
    mv "$stage/$f.tmp" "$stage/$f"
  done
  # Fixed modes, whatever the checkout and the umask gave.
  find "$stage" -type d -exec chmod 0755 {} +
  find "$stage" -type f -exec chmod 0644 {} +
  chmod 0755 "$stage"/cmd/*
  (cd "$stage" && "$FNPACK" build "$@")
  fpk=$(find "$stage" "$WORK" -maxdepth 1 -name '*.fpk' | head -n 1)
  if [ -z "$fpk" ]; then
    echo "build.sh: fnpack wrote no .fpk for omniviewplus-$app" >&2
    exit 1
  fi
  dest="$OUT/omniviewplus-${app}_${VERSION}_fnos${SUFFIX}.fpk"
  mv "$fpk" "$dest"
  echo "$dest"
done
