#!/bin/sh
# The checks of the mobile app's release jobs (.github/workflows/mobile.yml,
# decisions P4-a, P4-b and P4-r). Tested by scripts/test-release-helpers.sh.
#
#   mobile-release.sh gate PINFILE
#       PINFILE (mobile/release-cert.sha256) holds one line: the SHA-256 of
#       the certificate the release APK must be signed with, 64 lowercase hex
#       digits. All zeros (the placeholder, until the maintainer has a
#       keystore) prints "enabled=false" and a ::warning::: the release goes
#       on without the app. Any other value prints "enabled=true" and
#       "cert=<pin>": the APK and the IPA are then required, and the release
#       stays a draft if either fails. Anything else in the file fails, so a
#       typo never skips the app.
#   mobile-release.sh apk-cert CERTS PIN
#       CERTS is the output of "apksigner verify --print-certs" of the signed
#       APK. Fails unless it names exactly one signer, and that signer's
#       certificate SHA-256 is PIN (which must be set, not all zeros).
#   mobile-release.sh entitlements FILE
#       FILE is the XML plist of the entitlements an ad-hoc signed iOS app or
#       app extension carries (codesign -d --entitlements - --xml). Fails
#       unless its only entitlement is the App Group, with exactly the one
#       group group.com.tsix2019.omniviewplus (the widgets need it). Names
#       aps-environment and the time-sensitive entitlement in its error,
#       which a free Apple ID cannot sign (the published IPA is built without
#       OVP_IOS_PUSH, P4-r); any other entitlement fails too.
#   mobile-release.sh tools PINFILE DIR
#       PINFILE (mobile/android-build-tools.sha256, decision P4-v) pins the
#       files of the Android build tools the signing job runs or loads, in
#       "sha256sum -c" form with paths below the build-tools directory DIR:
#       one line "<sha256>  <path>" for each of apksigner,
#       lib/apksigner.jar, zipalign and lib64/libc++.so, in any order.
#       All hashes zero (the placeholder, until the first release has
#       printed them): prints those lines with the hashes of DIR's files, to
#       be pasted into PINFILE, and a ::warning::. All set: fails unless
#       every file in DIR has its pinned hash. Anything else fails.
#   mobile-release.sh tools PINFILE
#       Only checks the form of PINFILE (for pull requests, which have no
#       build tools).
#   mobile-release.sh maestro PINFILE [DIR]
#       The same for the Maestro CLI zip the pull request smoke test
#       downloads: PINFILE (mobile/maestro-cli.sha256) has the one line
#       "<sha256>  maestro.zip", DIR holds the downloaded maestro.zip.
#   mobile-release.sh app-changed FILE
#       FILE lists the paths a pull request (or push) changed, one per line.
#       Prints "app=true" if one of them is the app or what it is generated
#       from or tested against (the paths of mobile.yml other than the Go
#       code below), so the app's own jobs (the Android debug builds) run;
#       "app=false" if all are Go code that only the smoke test needs
#       (mobile/scripts/e2e-hub.sh builds the hub and the agent from hub/,
#       agent/, internal/, proto/, go.mod and go.sum). An empty FILE prints
#       "app=true". Keep app_paths below in step with mobile.yml's "paths"
#       (test-release-helpers.sh compares them).
#
# Messages go to standard error; standard output is only for the key=value
# lines of gate and app-changed, for $GITHUB_OUTPUT.
set -eu

fail() {
  echo "::error::$*" >&2
  exit 1
}

zeros=0000000000000000000000000000000000000000000000000000000000000000
group=group.com.tsix2019.omniviewplus
app_groups=com.apple.security.application-groups
# What the signing job executes or loads from the build-tools directory:
# the apksigner wrapper script, the jar it runs (with the runner's java), and
# zipalign with the C++ runtime it loads from lib64/.
tool_files='apksigner lib/apksigner.jar zipalign lib64/libc++.so'

# The paths of mobile.yml that need the app's own jobs ("case" patterns:
# "*" also matches "/", like "**" in the workflow's filters).
app_changed() {
  case "$1" in
    mobile/* | proto/openapi.yaml | proto/meta/* | internal/ghrelease/pubkey.go | \
      internal/ghrelease/testdata/* | internal/semver/testdata/* | web/scripts/gen-api.mjs | \
      web/package.json | web/pnpm-lock.yaml | site/scripts/check-meta.mjs | scripts/mobile-release.sh | \
      .github/workflows/mobile.yml) return 0 ;;
  esac
  return 1
}

cmd_app_changed() {
  [ -f "$1" ] || fail "$1 does not exist"
  if [ ! -s "$1" ]; then
    echo "no changed paths: running everything" >&2
    echo "app=true"
    return 0
  fi
  while IFS= read -r f; do
    if app_changed "$f"; then
      echo "$f is part of the app: the Android debug builds run" >&2
      echo "app=true"
      return 0
    fi
  done <"$1"
  echo "only Go code the smoke test builds changed: the Android debug builds are skipped" >&2
  echo "app=false"
}

cmd_gate() {
  [ -f "$1" ] || fail "$1 does not exist"
  # One line, newline-terminated, 64 lowercase hex digits; nothing else.
  if [ "$(wc -c <"$1" | tr -d ' ')" -ne 65 ] || [ "$(wc -l <"$1" | tr -d ' ')" -ne 1 ] ||
    ! grep -Eqx '[0-9a-f]{64}' "$1"; then
    fail "$1 must hold one line: the SHA-256 of the release APK's signing certificate, 64 lowercase hex digits (all zeros until the keystore exists; docs/maintainers/mobile.md)"
  fi
  pin=$(cat "$1")
  if [ "$pin" = "$zeros" ]; then
    echo "::warning::Mobile app skipped: $1 is the all-zeros placeholder, so this release has no APK and no IPA (docs/maintainers/mobile.md)" >&2
    echo "enabled=false"
    return 0
  fi
  echo "the APK certificate is pinned in $1: the APK and the IPA are required" >&2
  echo "enabled=true"
  echo "cert=$pin"
}

cmd_apk_cert() {
  certs=$1 pin=$2
  printf '%s\n' "$pin" | grep -Eqx '[0-9a-f]{64}' || fail "the pin is not one SHA-256"
  [ "$pin" != "$zeros" ] || fail "the APK certificate pin is not set (all zeros)"
  [ -f "$certs" ] || fail "$certs does not exist"
  cat "$certs" >&2
  n=$(grep -c -E '^Signer #[0-9]+ certificate SHA-256 digest: ' "$certs" || true)
  [ "$n" -eq 1 ] || fail "the APK must have exactly one signer, it has $n"
  have=$(sed -n 's/^Signer #1 certificate SHA-256 digest: //p' "$certs")
  [ "$have" = "$pin" ] ||
    fail "the APK is signed with the certificate $have, not the pinned $pin (mobile/release-cert.sha256): wrong keystore or wrong pin"
  echo "the APK is signed with the pinned certificate $pin" >&2
}

cmd_entitlements() {
  [ -f "$1" ] || fail "$1 does not exist"
  # The plist on one line without the whitespace between elements, whether
  # it came on one line or pretty-printed.
  flat=$(tr -d '\r\n\t' <"$1" | sed 's/> *</></g')
  keys=$(printf '%s\n' "$flat" | grep -o '<key>[^<]*</key>' | sed 's#</*key>##g' || true)
  echo "entitlements: $(printf '%s\n' "$keys" | tr '\n' ' ')" >&2
  if printf '%s\n' "$keys" | grep -qx -F 'aps-environment'; then
    fail "$1 has aps-environment: the published IPA must be built without OVP_IOS_PUSH (P4-r)"
  fi
  if printf '%s\n' "$keys" | grep -qx -F 'com.apple.developer.usernotifications.time-sensitive'; then
    fail "$1 has the time-sensitive entitlement: the published IPA must be built without OVP_IOS_PUSH (P4-r)"
  fi
  if ! printf '%s\n' "$keys" | grep -qx -F "$app_groups"; then
    fail "$1 does not have the App Group $group, which the widgets need"
  fi
  if [ "$keys" != "$app_groups" ]; then
    fail "$1 must have only the App Group entitlement; a free Apple ID may not sign the others"
  fi
  # The only key, so the only array: exactly the one group, compared as text.
  groups=${flat#*"<key>$app_groups</key>"}
  groups=${groups%%</array>*}
  if [ "$groups" != "<array><string>$group</string>" ]; then
    fail "$1 does not have exactly the App Group $group, which the widgets need"
  fi
}

# The pinned files of "tools" or "maestro": their names, and what they are
# called in messages.
pin_set() {
  case "$1" in
    tools) pin_files=$tool_files pin_label="the Android build tools" pin_is=are ;;
    maestro) pin_files=maestro.zip pin_label="the Maestro CLI" pin_is=is ;;
  esac
}

# check_tool_pins PINFILE: the form of the pin file, all zeros or all set.
check_tool_pins() {
  pins=$1
  [ -f "$pins" ] || fail "$pins does not exist"
  # shellcheck disable=SC2086 # one line per file name
  printf '%s\n' $pin_files | LC_ALL=C sort >"$tmp/want"
  # Every line "<64 lowercase hex>  <one of the files>", each file once, LF
  # line ends, nothing else.
  if grep -q "$(printf '\r')" "$pins" ||
    grep -v -E -x '[0-9a-f]{64}  [A-Za-z0-9+._/-]+' "$pins" >&2 ||
    ! cut -c 67- "$pins" | LC_ALL=C sort | diff "$tmp/want" - >&2; then
    fail "$pins must hold one line \"<sha256>  <path>\" for each of $pin_files (paths below the directory of $pin_label), and nothing else"
  fi
  n=$(cut -c 1-64 "$pins" | grep -c -x "$zeros" || true)
  if [ "$n" -ne 0 ] && [ "$n" -ne "$(wc -l <"$pins" | tr -d ' ')" ]; then
    fail "$pins must be all zeros or all set, not partly"
  fi
}

cmd_tools() {
  pins=$1 dir=$2
  check_tool_pins "$pins"
  if [ ! -d "$dir" ]; then fail "$dir is not a directory"; fi
  if [ "$(cut -c 1-64 "$pins" | grep -c -x "$zeros" || true)" -ne 0 ]; then
    cut -c 67- "$pins" | while IFS= read -r f; do
      [ -f "$dir/$f" ] || fail "$dir/$f is missing"
    done
    echo "::warning::$(printf '%s' "$pin_label" | sed 's/^t/T/') $pin_is not pinned: $pins is all zeros. The hashes of the files this run used follow; after checking them, commit them as $pins (docs/maintainers/mobile.md)." >&2
    # shellcheck disable=SC2046 # one argument per pinned path
    (cd "$dir" && sha256sum -- $(cut -c 67- "$pins")) | sed 's/ [ *]/  /'
    return 0
  fi
  abs="$(cd "$(dirname "$pins")" && pwd)/$(basename "$pins")"
  if ! (cd "$dir" && sha256sum -c --strict -- "$abs") >&2; then
    fail "$pin_label in $dir do not match $pins: not using them (docs/maintainers/mobile.md)"
  fi
  echo "$pin_label in $dir match $pins" >&2
}

usage="usage: mobile-release.sh gate PINFILE | apk-cert CERTS PIN | entitlements FILE | tools PINFILE [DIR] | maestro PINFILE [DIR] | app-changed FILE"
[ $# -ge 1 ] || fail "$usage"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cmd=$1
shift
case "$cmd $#" in
  "gate 1") cmd_gate "$1" ;;
  "apk-cert 2") cmd_apk_cert "$1" "$2" ;;
  "entitlements 1") cmd_entitlements "$1" ;;
  "app-changed 1") cmd_app_changed "$1" ;;
  "tools 1" | "maestro 1")
    pin_set "$cmd"
    check_tool_pins "$1" && echo "$1 is well-formed" >&2
    ;;
  "tools 2" | "maestro 2")
    pin_set "$cmd"
    cmd_tools "$1" "$2"
    ;;
  *) fail "$usage" ;;
esac
