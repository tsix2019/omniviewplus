#!/bin/sh
# Pins the apps of the store source to one release: replaces the image tag
# "latest" and x-casaos.version "0.0.0" in every Apps/*/docker-compose.yml
# under STORE_DIR. Run it on a copy of packaging/casaos, never on the
# repository's own files.
#
#   set-version.sh VERSION STORE_DIR
#
# VERSION is a release without "v" and without a pre-release suffix (x.y.z):
# the images of pre-releases are not tagged "latest", and the store is only
# built for releases.
set -eu

if [ $# -ne 2 ]; then
  echo "usage: $0 VERSION STORE_DIR" >&2
  exit 2
fi
VERSION=$1
# The case rejects anything but digits and dots (a newline too, which grep
# would treat as a second line); grep then requires exactly x.y.z.
case $VERSION in
  '' | *[!0-9.]*) bad=1 ;;
  *) bad=0 ;;
esac
if [ "$bad" -ne 0 ] || ! printf '%s\n' "$VERSION" | grep -Eqx '[0-9]+\.[0-9]+\.[0-9]+'; then
  echo "set-version.sh: version must be x.y.z, got '$VERSION'" >&2
  exit 2
fi

found=0
for f in "$2"/Apps/*/docker-compose.yml; do
  [ -f "$f" ] || continue
  found=$((found + 1))
  sed -e "s#^\(    image: ghcr\.io/tsix2019/omniviewplus-[a-z]*\):latest\$#\1:$VERSION#" \
    -e "s#^  version: \"0\.0\.0\"\$#  version: \"$VERSION\"#" "$f" >"$f.tmp"
  mv "$f.tmp" "$f"
  if ! grep -q "^    image: ghcr\.io/tsix2019/omniviewplus-[a-z]*:$VERSION\$" "$f" ||
    ! grep -q "^  version: \"$VERSION\"\$" "$f" ||
    grep -q ':latest$' "$f"; then
    echo "set-version.sh: $f was not updated" >&2
    exit 1
  fi
  echo "$f: $VERSION"
done
if [ "$found" -eq 0 ]; then
  echo "set-version.sh: no Apps/*/docker-compose.yml under $2" >&2
  exit 1
fi
