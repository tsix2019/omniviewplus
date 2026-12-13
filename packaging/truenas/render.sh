#!/bin/sh
# Renders both catalog apps with the catalog's own tooling: copies them into
# a checkout of https://github.com/truenas/apps and runs its CI script with
# --render-only for every test values file, then the port check. It needs
# the catalog's Python environment (in the checkout:
# python3 -m venv .venv && . .venv/bin/activate && pip install -e '.[test]').
# It runs in CI or on a maintainer's machine, not during development
# (decision P3-j); until it has run, the catalog apps are unverified.
#
#   render.sh APPS_CHECKOUT
set -eu

if [ $# -ne 1 ] || [ ! -f "$1/.github/scripts/ci.py" ]; then
  echo "usage: $0 APPS_CHECKOUT (a checkout of github.com/truenas/apps)" >&2
  exit 2
fi
HERE=$(cd -- "$(dirname -- "$0")" && pwd)
APPS=$(cd -- "$1" && pwd)

for app in omniviewplus-hub omniviewplus-agent; do
  rm -rf "$APPS/ix-dev/community/$app"
  cp -R "$HERE/ix-dev/community/$app" "$APPS/ix-dev/community/$app"
done

cd -- "$APPS"
for app in omniviewplus-hub omniviewplus-agent; do
  for values in "ix-dev/community/$app/templates/test_values/"*.yaml; do
    echo "== $app $(basename "$values")"
    python3 ./.github/scripts/ci.py --app "$app" --train community \
      --test-file "$(basename "$values")" --render-only=true
  done
done
python3 ./.github/scripts/port_validation.py
echo "render.sh: both apps rendered"
