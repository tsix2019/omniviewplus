#!/bin/sh
# Generates every icon of the NAS packages from the project's own
# site/public/logo.svg (no third-party artwork). The rasterising runs in a
# pinned Debian image, so nothing has to be installed on the host; the image
# prints a tar stream and this script unpacks it over the repository.
# Run from anywhere: sh packaging/icons/make-icons.sh
# Needs Docker. The output is committed; rerun only when logo.svg or the list
# below changes. packaging/icons/icons_test.go checks formats and sizes.
set -eu

image=debian@sha256:e67eeead736ff7bbe258ef088bff683635c561b1fcfefad0806c1df4ab49ce0e # debian:12-slim, same as packaging/istore/make-logo.sh
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)

command -v docker >/dev/null 2>&1 || {
  echo "make-icons: Docker is required" >&2
  exit 1
}

out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT INT TERM

# The image reads the SVG from stdin and writes a tar to stdout, so no host
# path is mounted (Git Bash on Windows needs no path conversion).
docker run --rm -i "$image" sh -c '
  set -eu
  cat >/tmp/logo.svg
  apt-get update -qq >/dev/null 2>&1
  apt-get install -y -qq --no-install-recommends librsvg2-bin imagemagick optipng fonts-dejavu-core >/dev/null 2>&1

  w=/tmp/work
  mkdir -p "$w"

  # png SIZE DEST: transparent PNG, rendered at SIZE directly (not scaled).
  png() {
    mkdir -p "$w/$(dirname "$2")"
    rsvg-convert -a -w "$1" -h "$1" -o "$w/$2" /tmp/logo.svg
    optipng -quiet -o7 "$w/$2" >/dev/null 2>&1
  }
  # gif SIZE DEST [grey]: GIF has no partial transparency, so the logo is
  # flattened onto white (the App Center background).
  gif() {
    mkdir -p "$w/$(dirname "$2")"
    rsvg-convert -a -w "$1" -h "$1" -o /tmp/g.png /tmp/logo.svg
    if [ "${3:-}" = grey ]; then
      convert /tmp/g.png -background white -flatten -colorspace Gray -colors 256 "$w/$2"
    else
      convert /tmp/g.png -background white -flatten -colors 256 "$w/$2"
    fi
  }

  # Shared 256 px icon (unRAID, TrueNAS and the CA profile use its raw URL).
  png 256 packaging/icons/omniviewplus-256.png
  # Synology Package Center.
  png 64 packaging/synology/spk/PACKAGE_ICON.PNG
  png 256 packaging/synology/spk/PACKAGE_ICON_256.PNG
  # QNAP App Center: enabled 64, dialog 80, disabled 64.
  gif 64 packaging/qnap/qpkg/icons/OmniViewPlusAgent.gif
  gif 80 packaging/qnap/qpkg/icons/OmniViewPlusAgent_80.gif
  gif 64 packaging/qnap/qpkg/icons/OmniViewPlusAgent_gray.gif grey
  # fnOS: package icons and the desktop entry icons.
  png 64 packaging/fnos/hub/ICON.PNG
  png 256 packaging/fnos/hub/ICON_256.PNG
  png 64 packaging/fnos/hub/app/ui/images/icon_64.png
  png 256 packaging/fnos/hub/app/ui/images/icon_256.png
  png 64 packaging/fnos/agent/ICON.PNG
  png 256 packaging/fnos/agent/ICON_256.PNG
  # CasaOS / ZimaOS store.
  png 256 packaging/casaos/Apps/OmniViewPlusHub/icon.png
  png 256 packaging/casaos/Apps/OmniViewPlusAgent/icon.png

  # Screenshot stand-in: the logo and the word PLACEHOLDER on a pale
  # gradient, so that nobody takes it for the real panel.
  d=packaging/casaos/Apps/OmniViewPlusHub
  mkdir -p "$w/$d"
  {
    echo "<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"1280\" height=\"720\" viewBox=\"0 0 1280 720\">"
    echo "<defs><linearGradient id=\"bg\" x1=\"0\" y1=\"0\" x2=\"0\" y2=\"1\"><stop offset=\"0\" stop-color=\"#dbe7ff\"/><stop offset=\"1\" stop-color=\"#e6fbf6\"/></linearGradient></defs>"
    echo "<rect width=\"1280\" height=\"720\" fill=\"url(#bg)\"/>"
    echo "<g transform=\"translate(520 100) scale(2.5)\">"
    sed "1d;\$d" /tmp/logo.svg
    echo "</g>"
    echo "<text x=\"640\" y=\"560\" font-family=\"DejaVu Sans\" font-size=\"96\" font-weight=\"bold\" text-anchor=\"middle\" fill=\"#475569\">PLACEHOLDER</text>"
    echo "</svg>"
  } >/tmp/shot.svg
  rsvg-convert -o "$w/$d/screenshot-1.png" /tmp/shot.svg
  optipng -quiet -o7 "$w/$d/screenshot-1.png" >/dev/null 2>&1

  tar -C "$w" -cf - .
' <"$root/site/public/logo.svg" >"$out/icons.tar"

tar -xf "$out/icons.tar" -C "$root"
echo "make-icons: wrote $(tar -tf "$out/icons.tar" | grep -vc '/$') files"
