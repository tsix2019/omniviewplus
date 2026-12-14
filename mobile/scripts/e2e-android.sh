#!/usr/bin/env bash
# Installs an APK on the running Android emulator and runs the Maestro smoke
# flow against the hub that e2e-hub.sh started. Works from any directory:
#   bash mobile/scripts/e2e-android.sh <apk> <e2e-hub work-dir>
# The flow's variables (server address, administrator, device name) come from
# <work-dir>/maestro.env, which e2e-hub.sh wrote; they are never echoed.
# MAESTRO is the path of the maestro binary (default: from PATH). Set
# ANDROID_SERIAL when several devices or emulators are attached (the Maestro
# --device option is not verified, like the rest of the device run).
set -euo pipefail

APK=${1:?usage: e2e-android.sh <apk> <work-dir>}
WORK=${2:?usage: e2e-android.sh <apk> <work-dir>}
MAESTRO=${MAESTRO:-maestro}
FLOW=$(cd "$(dirname "${BASH_SOURCE[0]}")/../maestro" && pwd -P)/smoke.yaml
ENV_FILE=$WORK/maestro.env
[ -f "$APK" ] || {
  echo "e2e-android: no such APK: $APK" >&2
  exit 1
}
[ -f "$ENV_FILE" ] || {
  echo "e2e-android: $ENV_FILE not found; run e2e-hub.sh first" >&2
  exit 1
}

# Each line is KEY=value; values hold no spaces or quotes. The values go on
# Maestro's command line (-e) on purpose: Maestro has no env-file option, and
# the password is random per run, valid only for a throwaway loopback hub that
# is deleted afterwards, so its brief appearance in ps is accepted. Maestro
# also records resolved inputText values in its own test output either way.
args=()
while IFS= read -r line; do
  [ -n "$line" ] && args+=(-e "$line")
done <"$ENV_FILE"

adb_args=()
maestro_args=()
if [ -n "${ANDROID_SERIAL:-}" ]; then
  adb_args=(-s "$ANDROID_SERIAL")
  maestro_args=(--device "$ANDROID_SERIAL")
fi

adb ${adb_args[@]+"${adb_args[@]}"} wait-for-device
adb ${adb_args[@]+"${adb_args[@]}"} install -r "$APK"
if ! "$MAESTRO" ${maestro_args[@]+"${maestro_args[@]}"} test "${args[@]}" "$FLOW"; then
  # Maestro's debug output is not kept (it records the password), so print
  # what the screen showed: the text, id and description of each view,
  # leaving out password fields, and the app's JavaScript log.
  echo "e2e-android: the flow failed; the screen showed (text | id | description):" >&2
  adb ${adb_args[@]+"${adb_args[@]}"} exec-out uiautomator dump /dev/tty 2>/dev/null |
    tr '>' '\n' | grep -v 'password="true"' |
    sed -n 's/.* text="\([^"]*\)" resource-id="\([^"]*\)" .* content-desc="\([^"]*\)" .*/\1 | \2 | \3/p' |
    grep -v '^ |  | $' >&2 || true
  echo "e2e-android: the app's JavaScript log:" >&2
  adb ${adb_args[@]+"${adb_args[@]}"} logcat -d -s ReactNativeJS:V 2>/dev/null | tail -n 40 >&2 || true
  exit 1
fi
