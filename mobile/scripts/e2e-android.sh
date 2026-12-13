#!/usr/bin/env bash
# Installs an APK on the running Android emulator and runs the Maestro smoke
# flow against the hub that e2e-hub.sh started. Run from the repository root:
#   bash mobile/scripts/e2e-android.sh <apk> <e2e-hub work-dir>
# The flow's variables (server address, administrator, device name) come from
# <work-dir>/maestro.env, which e2e-hub.sh wrote; they are never echoed.
# MAESTRO is the path of the maestro binary (default: from PATH).
set -euo pipefail

APK=${1:?usage: e2e-android.sh <apk> <work-dir>}
WORK=${2:?usage: e2e-android.sh <apk> <work-dir>}
MAESTRO=${MAESTRO:-maestro}
ENV_FILE=$WORK/maestro.env
[ -f "$APK" ] || {
  echo "e2e-android: no such APK: $APK" >&2
  exit 1
}
[ -f "$ENV_FILE" ] || {
  echo "e2e-android: $ENV_FILE not found; run e2e-hub.sh first" >&2
  exit 1
}

# Each line is KEY=value; values hold no spaces or quotes.
args=()
while IFS= read -r line; do
  [ -n "$line" ] && args+=(-e "$line")
done <"$ENV_FILE"

adb wait-for-device
adb install -r "$APK"
"$MAESTRO" test "${args[@]}" mobile/maestro/smoke.yaml
