#!/bin/sh
# Writes a release version into both OpenWrt packages before an SDK build:
# the agent package through packaging/openwrt/update-hashes.sh (verifies the
# release's signed SHA256SUMS, then rewrites PKG_VERSION, PKG_RELEASE and the
# per-architecture hashes), the LuCI app through set-luci-version.sh.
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
sh "$here/../update-hashes.sh" "$version"
sh "$here/set-luci-version.sh" "$version"
