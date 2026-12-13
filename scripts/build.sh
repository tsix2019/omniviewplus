#!/bin/sh
# Compiles every package, then builds the ovp-hub and ovp-agent binaries into
# bin/ for the current GOOS/GOARCH.
#
# Environment:
#   VERSION, COMMIT, DATE   values injected into proto/meta (defaults: dev,
#                           the short git commit, today's UTC date)
#   OVP_BUILD_TAGS          Go build tags, for example "nowebui"
#   OVP_PUSH_RELAY_URL      base URL of the push relay built into ovp-hub
#                           (proto/meta.PushRelayURL; default empty: none).
#                           ovp-agent never gets it, so its bytes do not
#                           depend on this variable. Checked first by
#                           scripts/check-relay-url.sh: empty or a plain
#                           http(s) URL, since it goes into -ldflags.
set -eu
cd "$(dirname "$0")/.."

VERSION="${VERSION:-dev}"
COMMIT="${COMMIT:-$(git rev-parse --short HEAD 2>/dev/null || echo none)}"
DATE="${DATE:-$(date -u +%Y-%m-%d)}"
TAGS="${OVP_BUILD_TAGS:-}"
PUSH_RELAY_URL="${OVP_PUSH_RELAY_URL:-}"
sh scripts/check-relay-url.sh "$PUSH_RELAY_URL"
META=github.com/tsix2019/omniviewplus/proto/meta
LDFLAGS="-s -w -X $META.Version=$VERSION -X $META.Commit=$COMMIT -X $META.Date=$DATE"
EXE="$(go env GOEXE)"

export CGO_ENABLED=0

go build -tags "$TAGS" ./...

built=0
for dir in hub/cmd/ovp-hub agent/cmd/ovp-agent; do
  if ls "$dir"/*.go >/dev/null 2>&1; then
    name="$(basename "$dir")"
    flags="$LDFLAGS"
    if [ "$name" = ovp-hub ]; then
      flags="$flags -X $META.PushRelayURL=$PUSH_RELAY_URL"
    fi
    go build -trimpath -tags "$TAGS" -ldflags "$flags" -o "bin/$name$EXE" "./$dir"
    echo "built bin/$name$EXE"
    built=$((built + 1))
  fi
done
if [ "$built" -eq 0 ]; then
  echo "no command packages yet: compiled all packages, built no binaries"
fi
