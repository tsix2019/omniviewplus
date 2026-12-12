#!/bin/sh
# Generates app-meta-omniviewplus/logo.png (256x256 PNG, at most 50 KB, as
# iStore requires) from the project's own site/public/logo.svg. The conversion
# runs in a pinned Debian image, so nothing has to be installed on the host.
# Run from anywhere: sh packaging/istore/make-logo.sh
# Needs Docker. The output is committed; rerun only when logo.svg changes.
set -eu

image=debian@sha256:e67eeead736ff7bbe258ef088bff683635c561b1fcfefad0806c1df4ab49ce0e # debian:12-slim
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
tmp="$here/app-meta-omniviewplus/logo.png.tmp"
trap 'rm -f "$tmp"' EXIT

# The image reads the SVG from stdin and writes the PNG to stdout, so no
# host path is mounted (and Git Bash on Windows needs no path conversion).
docker run --rm -i "$image" sh -c '
  set -eu
  cat >/tmp/logo.svg
  apt-get update -qq >/dev/null 2>&1
  apt-get install -y -qq --no-install-recommends librsvg2-bin optipng >/dev/null 2>&1
  rsvg-convert -a -w 256 -h 256 -o /tmp/logo.png /tmp/logo.svg
  optipng -quiet -o7 /tmp/logo.png >/dev/null 2>&1
  cat /tmp/logo.png
' <"$root/site/public/logo.svg" >"$tmp"

mv "$tmp" "$here/app-meta-omniviewplus/logo.png"
ls -l "$here/app-meta-omniviewplus/logo.png"
