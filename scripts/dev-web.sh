#!/bin/sh
# Web panel development: a local hub without the embedded panel (-tags nowebui)
# on 127.0.0.1:4399 with its own data directory, plus the Vite dev server on
# http://localhost:5173 that proxies /api and /ws to it.
# Needs Go, Node 22 and pnpm 10 on PATH. Stop with Ctrl+C.
set -eu
cd "$(dirname "$0")/.."

DATA="${OVP_DEV_DATA:-${TMPDIR:-/tmp}/ovp-dev-hub}"
mkdir -p "$DATA"

OVP_LISTEN=127.0.0.1:4399 OVP_DATA_DIR="$DATA" OVP_UPDATE_CHECK=false \
  go run -tags nowebui ./hub/cmd/ovp-hub serve &
HUB=$!
trap 'kill "$HUB" 2>/dev/null || true' EXIT INT TERM

echo "dev-web: hub data in $DATA; open http://localhost:5173/"
pnpm --dir web install --frozen-lockfile
pnpm --dir web dev
