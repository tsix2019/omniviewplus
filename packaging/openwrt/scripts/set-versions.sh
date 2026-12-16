#!/bin/sh
# Writes a release version into the OpenWrt packages before an SDK build:
# the agent package through packaging/openwrt/update-hashes.sh (verifies the
# release's signed SHA256SUMS, then rewrites PKG_VERSION, PKG_RELEASE and the
# per-architecture hashes), the LuCI app and the optional per-client traffic
# package omniviewplus-agent-clients through set-luci-version.sh.
# The version is checked first, so a bad one changes nothing.
# Needs Go, curl and network access.
# Usage: set-versions.sh VERSION
set -eu

here=$(cd "$(dirname "$0")" && pwd)
version=${1:-}
if [ -z "$version" ]; then
  echo "usage: set-versions.sh VERSION" >&2
  exit 2
fi
version=${version#v}
case "$version" in
  *[!0-9.]* | .* | *. | *..* | *.*.*.*) bad=1 ;;
  *.*.*) bad= ;;
  *) bad=1 ;;
esac
if [ -n "$bad" ]; then
  echo "set-versions.sh: version is not MAJOR.MINOR.PATCH" >&2
  exit 2
fi
sh "$here/../update-hashes.sh" "$version"
sh "$here/set-luci-version.sh" "$version"
sh "$here/set-luci-version.sh" "$version" "$here/../omniviewplus-agent-clients/Makefile"
