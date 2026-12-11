#!/bin/sh
# Builds the web panel and copies it to where hub/webui embeds it.
# Needs Node 22 and pnpm 10 on PATH.
set -eu
cd "$(dirname "$0")/.."

if [ ! -f web/package.json ]; then
  echo "embed-web: web/package.json not found; the web panel project is missing, so there is nothing to embed" >&2
  echo "embed-web: (backend-only builds use the placeholder page: go build -tags nowebui ./hub/cmd/ovp-hub)" >&2
  exit 1
fi

pnpm --dir web install --frozen-lockfile
pnpm --dir web run build
# Only replace the embedded copy once the build has produced a new one.
if [ ! -f web/dist/index.html ]; then
  echo "embed-web: the build did not produce web/dist/index.html; hub/webui/dist left unchanged" >&2
  exit 1
fi
rm -rf hub/webui/dist
cp -R web/dist hub/webui/dist
echo "embed-web: copied web/dist to hub/webui/dist"
