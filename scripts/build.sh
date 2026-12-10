#!/bin/sh
# Compiles every package, then builds the ovp-hub and ovp-agent binaries into
# bin/ for the current GOOS/GOARCH.
#
# Environment:
#   VERSION, COMMIT, DATE   values injected into proto/meta (defaults: dev,
#                           the short git commit, today's UTC date)
#   OVP_BUILD_TAGS          Go build tags, for example "nowebui"
set -eu
cd "$(dirname "$0")/.."

VERSION="${VERSION:-dev}"
COMMIT="${COMMIT:-$(git rev-parse --short HEAD 2>/dev/null || echo none)}"
DATE="${DATE:-$(date -u +%Y-%m-%d)}"
TAGS="${OVP_BUILD_TAGS:-}"
META=github.com/tsix2019/omniviewplus/proto/meta
LDFLAGS="-s -w -X $META.Version=$VERSION -X $META.Commit=$COMMIT -X $META.Date=$DATE"
EXE="$(go env GOEXE)"

export CGO_ENABLED=0

go build -tags "$TAGS" ./...

built=0
for dir in hub/cmd/ovp-hub agent/cmd/ovp-agent; do
  if ls "$dir"/*.go >/dev/null 2>&1; then
    name="$(basename "$dir")"
    go build -trimpath -tags "$TAGS" -ldflags "$LDFLAGS" -o "bin/$name$EXE" "./$dir"
    echo "built bin/$name$EXE"
    built=$((built + 1))
  fi
done
if [ "$built" -eq 0 ]; then
  echo "no command packages yet: compiled all packages, built no binaries"
fi
