#!/bin/sh
# Checks the hub's built-in push relay URL (OVP_PUSH_RELAY_URL), which
# scripts/build.sh and .goreleaser.yaml put into an -ldflags string ("-X
# .../proto/meta.PushRelayURL=<value>"). Whitespace or quotes in it would
# split or change the linker flags, so the value must be empty (no built-in
# relay) or a plain http(s)://host[:port][/path] address: no user info, query,
# fragment, whitespace or quotes, and only these characters in the path:
# letters, digits and . _ ~ % + / -. The hub accepts more at run time
# (hub/notify/app.go validateRelayURL); this build-time rule is narrower.
# Used by scripts/build.sh and by the release job of
# .github/workflows/release.yml before GoReleaser. Tested by
# scripts/test-release-helpers.sh.
#
# Usage: check-relay-url.sh VALUE
set -eu

if [ $# -ne 1 ]; then
  echo "::error::usage: check-relay-url.sh VALUE" >&2
  exit 1
fi
v=$1
[ -z "$v" ] && exit 0

host='([A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?|\[[0-9A-Fa-f:.]+\])'
nl='
'
cr=$(printf '\r')
# Line ends first: grep matches line by line, and some greps drop a CR.
case "$v" in
  *"$nl"* | *"$cr"*) ok=false ;;
  *)
    if printf '%s\n' "$v" | grep -Eqx "https?://$host(:[0-9]{1,5})?(/[A-Za-z0-9._~%+/-]*)?"; then ok=true; else ok=false; fi
    ;;
esac
if [ "$ok" != true ]; then
  echo "::error::OVP_PUSH_RELAY_URL must be empty or an http(s)://host[:port][/path] address without user info, query, fragment, whitespace or quotes (scripts/check-relay-url.sh)" >&2
  exit 1
fi
