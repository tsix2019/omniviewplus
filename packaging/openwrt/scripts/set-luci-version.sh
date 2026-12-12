#!/bin/sh
# Sets PKG_VERSION of luci-app-omniviewplus to the release version.
# Usage: set-luci-version.sh VERSION [MAKEFILE]
set -eu

version=${1:-}
mk=${2:-$(cd "$(dirname "$0")/.." && pwd)/luci-app-omniviewplus/Makefile}

fail() {
  echo "set-luci-version.sh: $*" >&2
  exit 1
}

[ -n "$version" ] || fail "usage: set-luci-version.sh VERSION [MAKEFILE]"
# apk (OpenWrt 25.12) only accepts digits and dots before the -rN release.
# case, not grep: a value with an embedded newline must not pass.
case "$version" in
  *[!0-9.]* | .* | *. | *..* | *.*.*.*) fail "version is not MAJOR.MINOR.PATCH" ;;
  *.*.*) ;;
  *) fail "version is not MAJOR.MINOR.PATCH" ;;
esac
grep -q '^PKG_VERSION:=' "$mk" || fail "$mk has no PKG_VERSION line"
if ! sed "s/^PKG_VERSION:=.*/PKG_VERSION:=$version/" "$mk" >"$mk.tmp"; then
  rm -f "$mk.tmp"
  fail "could not rewrite $mk"
fi
mv "$mk.tmp" "$mk"
