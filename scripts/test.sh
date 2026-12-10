#!/bin/sh
# Runs go vet and all Go tests. Extra arguments go to "go test",
# for example: sh scripts/test.sh -run TestCompare -v
set -eu
cd "$(dirname "$0")/.."

# The embedded panel needs web/dist, which the release build copies in.
go vet -tags nowebui ./...
go test -tags nowebui "$@" ./...
