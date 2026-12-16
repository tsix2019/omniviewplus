#!/bin/sh
# Tests the release workflow helpers: release-version.sh, tree-digest.sh,
# check-action-pins.sh, check-openwrt-assets.sh (with a fake docker; the
# apk comparison itself needs the real SDK image, see the script),
# check-relay-url.sh with build.sh (with a fake go), and mobile-release.sh.
# Run: sh scripts/test-release-helpers.sh
set -eu

here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

fail() {
  echo "test-release-helpers: FAIL: $*" >&2
  exit 1
}

# --- release-version.sh -----------------------------------------------------
v() {
  sh "$here/release-version.sh" "$@"
}
for t in v0.5.0 v1.0.0 v10.20.30 v0.0.0 v999999999.0.1; do
  [ "$(v class "$t")" = full ] || fail "class $t is not full"
done
for t in v1.0.0-rc.1 v1.0.0-alpha v1.0.0+build.5 v1.0.0-rc.1+x v1.0.0-0.3.7 v1.0.0-x-y; do
  [ "$(v class "$t")" = pre ] || fail "class $t is not pre"
done
for t in v1.2 v01.2.3 v1.02.3 1.2.3 v1.2.3.4 v1.2.3- v1.2.3+ v1.2.3-rc..1 'v1.2.3 ' V1.2.3 v1000000000.0.0 ''; do
  if v class "$t" >/dev/null 2>&1; then fail "class accepted '$t'"; fi
done
if v class "$(printf 'v1.2.3\nv1.2.4')" >/dev/null 2>&1; then fail "class accepted two lines"; fi
echo "ok   release-version.sh class"

v newer v0.10.0 v0.9.9 || fail "0.10.0 > 0.9.9"
v newer 1.0.0 v0.99.99 || fail "1.0.0 > 0.99.99"
v newer v0.5.1 v0.5.0 || fail "0.5.1 > 0.5.0"
if v newer v0.5.0 v0.5.0; then fail "0.5.0 > 0.5.0"; fi
if v newer v0.4.9 v0.5.0; then fail "0.4.9 > 0.5.0"; fi
set +e
v newer v0.5 v0.4.0 2>/dev/null
rc=$?
set -e
[ "$rc" -eq 2 ] || fail "newer of a malformed version exited $rc, want 2"
echo "ok   release-version.sh newer"

got=$(printf '%s\n' v0.4.9 v0.5.0 v0.10.0 v0.5.0-rc.1 v0.9.2 junk v01.0.0 v0.5.0 | v sort | tr '\n' ' ')
[ "$got" = "v0.10.0 v0.9.2 v0.5.0 v0.4.9 " ] || fail "sort: $got"
[ -z "$(printf '' | v sort)" ] || fail "sort of nothing"
[ -z "$(printf 'v1.0.0-rc.1\n' | v sort)" ] || fail "sort kept a pre-release"
echo "ok   release-version.sh sort"

# --- tree-digest.sh ---------------------------------------------------------
d() {
  sh "$here/tree-digest.sh" "$@"
}
mkdir -p "$work/t1/sub" "$work/t2/sub"
echo a >"$work/t1/a"
echo b >"$work/t1/sub/b c"
cp "$work/t1/a" "$work/t2/a"
cp "$work/t1/sub/b c" "$work/t2/sub/b c"
mkdir "$work/t2/empty"
d1=$(d "$work/t1")
printf '%s\n' "$d1" | grep -Eqx '[0-9a-f]{64}' || fail "not a SHA-256: $d1"
[ "$(d "$work/t2")" = "$d1" ] || fail "the same files gave another digest"
echo x >>"$work/t2/a"
[ "$(d "$work/t2")" != "$d1" ] || fail "changed content kept the digest"
cp "$work/t1/a" "$work/t2/a"
echo extra >"$work/t2/extra"
[ "$(d "$work/t2")" != "$d1" ] || fail "an extra file kept the digest"
rm "$work/t2/extra"
mv "$work/t2/sub/b c" "$work/t2/sub/b d"
[ "$(d "$work/t2")" != "$d1" ] || fail "a renamed file kept the digest"
mv "$work/t2/sub/b d" "$work/t2/sub/b c"
[ "$(d "$work/t2")" = "$d1" ] || fail "the restored tree has another digest"
echo "ok   tree-digest.sh binds names and content"
# refused DIR REASON
refused() {
  if d "$1" >"$work/out" 2>&1; then fail "tree-digest accepted $2"; fi
  grep -q "$3" "$work/out" || fail "tree-digest refused $2 for another reason: $(cat "$work/out")"
}
mkdir "$work/t3"
refused "$work/t3" "an empty directory" "no files"
echo h >"$work/t3/.hidden"
refused "$work/t3" "a hidden file" "hidden"
rm "$work/t3/.hidden"
echo a >"$work/t3/a"
if ln -s a "$work/t3/link" 2>/dev/null && [ -L "$work/t3/link" ]; then
  refused "$work/t3" "a symlink" "links or special"
  rm "$work/t3/link"
fi
refused "$work/missing" "a missing directory" "not a directory"
echo "ok   tree-digest.sh refuses what it cannot bind"

# --- check-action-pins.sh ---------------------------------------------------
cat >"$work/good.yml" <<'EOF'
jobs:
  a:
    uses: ./.github/workflows/nas.yml
  b:
    steps:
      - uses: actions/checkout@v7
      - uses: docker/login-action@8aa5831fb8d48d8f76594c7ddde61ae58019f550 # v4.8.0
      - name: x
        uses: "azure/setup-helm@2f5e7bc67f1f9972ab16657bb795f36d8f04de0e" # v5.1.0
      - uses: docker://alpine@sha256:4bcff63911fcb4448bd4fdacec207030997caf25e9bea4045fa6c8c44de311d1
EOF
sh "$here/check-action-pins.sh" "$work/good.yml" >/dev/null || fail "check-action-pins refused pinned uses"
# pin_refused LINE
pin_refused() {
  printf 'steps:\n  - uses: actions/checkout@v7\n  %s\n' "$1" >"$work/bad.yml"
  if sh "$here/check-action-pins.sh" "$work/bad.yml" >"$work/out" 2>&1; then
    fail "check-action-pins accepted: $1"
  fi
  grep -q 'not pinned' "$work/out" || fail "check-action-pins refused for another reason: $(cat "$work/out")"
}
pin_refused '- uses: docker/login-action@v4'
pin_refused '- uses: docker/login-action@v4.8.0 # v4.8.0'
pin_refused '- uses: docker/login-action@8aa5831fb8d48d8f76594c7ddde61ae58019f550'
pin_refused '- uses: docker/login-action@8aa5831fb8d48d8f76594c7ddde61ae58019f550 # latest'
pin_refused '- uses: docker/login-action@8aa5831 # v4.8.0'
pin_refused '- uses: docker/login-action@main # v4.8.0'
pin_refused '- uses: docker://alpine:3'
pin_refused '- uses: "pnpm/action-setup@v6"'
pin_refused '  uses: lycheeverse/lychee-action@v2'
echo "ok   check-action-pins.sh"

# --- check-openwrt-assets.sh (fake docker) ---------------------------------
mkdir -p "$work/bin"
cat >"$work/bin/docker" <<'EOF'
#!/bin/sh
echo "$*" >>"$FAKE_DOCKER_LOG"
exit "${FAKE_DOCKER_RC:-0}"
EOF
chmod 755 "$work/bin/docker"
FAKE_DOCKER_LOG="$work/docker.log"
export FAKE_DOCKER_LOG

# feed OUT: two 24.10 and one 25.12 architecture, as assemble-feed.sh lays
# them out; the luci package of 24.10 differs between architectures. The
# optional omniviewplus-agent-clients is, like luci-*, one asset per series.
feed() {
  o=$1
  rm -rf "$o"
  for a in x86_64 mipsel_24kc; do
    f="$o/openwrt/24.10/$a"
    mkdir -p "$f"
    echo "agent $a" >"$f/omniviewplus-agent_0.5.0-r1_$a.ipk"
    echo "luci $a" >"$f/luci-app-omniviewplus_0.5.0-r1_all.ipk"
    echo "clients $a" >"$f/omniviewplus-agent-clients_0.5.0-r1_all.ipk"
    for p in "$f"/*.ipk; do
      printf 'Package: %s\nVersion: 0.5.0-r1\nFilename: %s\nSize: 1\nSHA256sum: %s\nDescription: x\n\n' \
        "$(basename "$p" | cut -d _ -f 1)" "$(basename "$p")" "$(sha256sum "$p" | cut -d ' ' -f 1)"
    done >"$f/Packages"
  done
  f="$o/openwrt/25.12/x86_64"
  mkdir -p "$f" "$o/assets"
  echo adb >"$f/packages.adb"
  echo "agent apk" >"$f/omniviewplus-agent-0.5.0-r1.apk"
  echo "luci apk" >"$f/luci-app-omniviewplus-0.5.0-r1.apk"
  echo "clients apk" >"$f/omniviewplus-agent-clients-0.5.0-r1.apk"
  cp "$o/openwrt/24.10/x86_64/omniviewplus-agent_0.5.0-r1_x86_64.ipk" "$o/assets/openwrt-24.10_x86_64_omniviewplus-agent_0.5.0-r1_x86_64.ipk"
  cp "$o/openwrt/24.10/mipsel_24kc/omniviewplus-agent_0.5.0-r1_mipsel_24kc.ipk" "$o/assets/openwrt-24.10_mipsel_24kc_omniviewplus-agent_0.5.0-r1_mipsel_24kc.ipk"
  cp "$o/openwrt/24.10/mipsel_24kc/luci-app-omniviewplus_0.5.0-r1_all.ipk" "$o/assets/openwrt-24.10_luci-app-omniviewplus_0.5.0-r1_all.ipk"
  cp "$f/omniviewplus-agent-0.5.0-r1.apk" "$o/assets/openwrt-25.12_x86_64_omniviewplus-agent-0.5.0-r1.apk"
  cp "$f/luci-app-omniviewplus-0.5.0-r1.apk" "$o/assets/openwrt-25.12_luci-app-omniviewplus-0.5.0-r1.apk"
  cp "$o/openwrt/24.10/x86_64/omniviewplus-agent-clients_0.5.0-r1_all.ipk" "$o/assets/openwrt-24.10_omniviewplus-agent-clients_0.5.0-r1_all.ipk"
  cp "$f/omniviewplus-agent-clients-0.5.0-r1.apk" "$o/assets/openwrt-25.12_omniviewplus-agent-clients-0.5.0-r1.apk"
}
ca() {
  PATH="$work/bin:$PATH" sh "$here/check-openwrt-assets.sh" "$@"
}
# assets_refused WHAT REASON
assets_refused() {
  if ca "$work/out1" >"$work/out" 2>&1; then fail "check-openwrt-assets accepted $1"; fi
  grep -q -- "$2" "$work/out" || fail "check-openwrt-assets refused $1 for another reason: $(cat "$work/out")"
  echo "ok   check-openwrt-assets.sh refuses $1"
}
feed "$work/out1"
: >"$FAKE_DOCKER_LOG"
ca "$work/out1" >"$work/out" 2>&1 || fail "check-openwrt-assets refused a good feed: $(cat "$work/out")"
grep -q '7 single packages match' "$work/out" || fail "check-openwrt-assets: $(cat "$work/out")"
grep -q -- '--network none' "$FAKE_DOCKER_LOG" || fail "the apk check does not run without network"
grep -q 'openwrt/sdk:x86_64-v25.12.6@sha256:' "$FAKE_DOCKER_LOG" || fail "the apk check does not use the pinned image: $(cat "$FAKE_DOCKER_LOG")"
echo "ok   check-openwrt-assets.sh accepts a good feed"

echo tampered >>"$work/out1/assets/openwrt-24.10_x86_64_omniviewplus-agent_0.5.0-r1_x86_64.ipk"
assets_refused "an asset that is not the feed's file" "is not a package file of the feed"
feed "$work/out1"
echo x >"$work/out1/assets/openwrt-24.10_extra.ipk"
assets_refused "an extra asset" "not hold exactly one file per package"
feed "$work/out1"
rm "$work/out1/assets/openwrt-25.12_luci-app-omniviewplus-0.5.0-r1.apk"
assets_refused "a missing asset" "not hold exactly one file per package"
feed "$work/out1"
mv "$work/out1/assets/openwrt-25.12_omniviewplus-agent-clients-0.5.0-r1.apk" \
  "$work/out1/assets/openwrt-25.12_x86_64_omniviewplus-agent-clients-0.5.0-r1.apk"
assets_refused "omniviewplus-agent-clients named per architecture" "not hold exactly one file per package"
feed "$work/out1"
# Feed file and asset swapped together: only the signed index tells.
echo evil >"$work/out1/openwrt/24.10/x86_64/omniviewplus-agent_0.5.0-r1_x86_64.ipk"
cp "$work/out1/openwrt/24.10/x86_64/omniviewplus-agent_0.5.0-r1_x86_64.ipk" "$work/out1/assets/openwrt-24.10_x86_64_omniviewplus-agent_0.5.0-r1_x86_64.ipk"
assets_refused "a 24.10 package that its Packages does not list with its hash" "does not have the SHA-256"
feed "$work/out1"
sed -i '/^Filename: luci/d' "$work/out1/openwrt/24.10/x86_64/Packages"
assets_refused "a 24.10 package missing from Packages" "does not list"
feed "$work/out1"
FAKE_DOCKER_RC=1 assets_refused "a 25.12 package that packages.adb does not list" "packages.adb lists"
feed "$work/out1"
ln -s x "$work/out1/assets/link" 2>/dev/null || true
if [ -L "$work/out1/assets/link" ]; then
  assets_refused "a symlink" "links or special files"
fi

# --- check-relay-url.sh and build.sh (OVP_PUSH_RELAY_URL) -------------------
# The hub's built-in push relay goes into an -ldflags string, so it must be
# empty or a plain http(s) URL: whitespace would split it into more linker
# flags.
for u in '' https://relay.example.com https://relay.example.com/ http://127.0.0.1:8080/push \
  https://Relay-1.example.com:443/v1/push 'https://[::1]:8443/x' 'https://relay.example.com/a_b~c.d%2F+e'; do
  sh "$here/check-relay-url.sh" "$u" 2>"$work/out" || fail "check-relay-url.sh refused '$u': $(cat "$work/out")"
done
echo "ok   check-relay-url.sh accepts empty and http(s) URLs"
tab=$(printf '\t')
cr=$(printf '\r')
# The single-quoted '$(id)' below is a deliberate literal: the check must refuse it unexpanded.
# shellcheck disable=SC2016
for u in ftp://relay.example.com https:// https:///push relay.example.com HTTPS://relay.example.com \
  https://user@relay.example.com https://user:pw@relay.example.com/ https://relay.example.com/a@b \
  'https://relay.example.com/?q=1' 'https://relay.example.com/x?' 'https://relay.example.com/#f' \
  'https://relay.example.com/a b' ' https://relay.example.com' 'https://relay.example.com ' \
  "https://relay.example.com/${tab}x" "https://relay.example.com${cr}" "$(printf 'https://a.example.com\nhttps://b.example.com')" \
  'https://relay.example.com/x -X main.y=z' "https://relay.example.com/'x'" 'https://relay.example.com/$(id)' \
  'https://relay.example.com/"x"' 'https://relay.example.com:/x' 'https://relay.example.com:123456/' \
  'https://-relay.example.com/' 'https://relay.example.com\x'; do
  if sh "$here/check-relay-url.sh" "$u" >"$work/out" 2>&1; then fail "check-relay-url.sh accepted '$u'"; fi
  grep -q 'OVP_PUSH_RELAY_URL must be empty or' "$work/out" || fail "check-relay-url.sh refused '$u' for another reason: $(cat "$work/out")"
done
if sh "$here/check-relay-url.sh" >/dev/null 2>&1; then fail "check-relay-url.sh accepted no argument"; fi
echo "ok   check-relay-url.sh refuses user info, query, fragment, whitespace and other schemes"
# build.sh checks it before running go (a fake go logs its arguments).
mkdir -p "$work/gobin"
cat >"$work/gobin/go" <<'GO'
#!/bin/sh
printf '%s\n' "$*" >>"$GO_LOG"
GO
chmod 755 "$work/gobin/go"
GO_LOG="$work/go.log"
export GO_LOG
if PATH="$work/gobin:$PATH" OVP_PUSH_RELAY_URL='https://relay.example.com/x -X main.y=z' \
  sh "$here/build.sh" >"$work/out" 2>&1; then
  fail "build.sh accepted a relay URL with spaces"
fi
grep -q 'OVP_PUSH_RELAY_URL must be empty or' "$work/out" || fail "build.sh refused the relay URL for another reason: $(cat "$work/out")"
[ ! -e "$GO_LOG" ] || fail "build.sh ran go before checking the relay URL: $(cat "$GO_LOG")"
PATH="$work/gobin:$PATH" OVP_PUSH_RELAY_URL=https://relay.example.com/push sh "$here/build.sh" >"$work/out" 2>&1 ||
  fail "build.sh refused a valid relay URL: $(cat "$work/out")"
grep -q -- '-X github.com/tsix2019/omniviewplus/proto/meta.PushRelayURL=https://relay.example.com/push -o bin/ovp-hub' "$GO_LOG" ||
  fail "build.sh did not pass the relay URL to the hub: $(cat "$GO_LOG")"
if grep 'ovp-agent' "$GO_LOG" | grep -q PushRelayURL; then fail "build.sh passed the relay URL to the agent"; fi
echo "ok   build.sh checks OVP_PUSH_RELAY_URL before building, and gives it to the hub only"

# --- mobile-release.sh (decision P4-a, P4-b, P4-r) --------------------------
m() {
  sh "$here/mobile-release.sh" "$@"
}
# m_refused WHAT REASON ARGS...
m_refused() {
  what=$1 reason=$2
  shift 2
  if m "$@" >"$work/out" 2>&1; then fail "mobile-release.sh accepted $what: $(cat "$work/out")"; fi
  grep -q -- "$reason" "$work/out" || fail "mobile-release.sh refused $what for another reason: $(cat "$work/out")"
}
zeros=0000000000000000000000000000000000000000000000000000000000000000
cert=4f1c1ab0b2e7d3a9c1f00d6e5b8a7c6d5e4f3a2b1c0d9e8f7a6b5c4d3e2f1a0b
other=5f1c1ab0b2e7d3a9c1f00d6e5b8a7c6d5e4f3a2b1c0d9e8f7a6b5c4d3e2f1a0b

# gate: all zeros skips the app with a warning, a pin makes it required.
echo "$zeros" >"$work/pin"
m gate "$work/pin" >"$work/gate" 2>"$work/gate.err" || fail "gate refused the all-zeros placeholder: $(cat "$work/gate.err")"
[ "$(cat "$work/gate")" = "enabled=false" ] || fail "gate with zeros printed: $(cat "$work/gate")"
grep -q '^::warning::' "$work/gate.err" || fail "gate with zeros gave no ::warning::"
echo "$cert" >"$work/pin"
m gate "$work/pin" >"$work/gate" 2>/dev/null || fail "gate refused a pin"
[ "$(cat "$work/gate")" = "$(printf 'enabled=true\ncert=%s' "$cert")" ] || fail "gate with a pin printed: $(cat "$work/gate")"
echo "ok   mobile-release.sh gate: zeros skip with a warning, a pin makes the app required"
for bad in "$(echo "$cert" | tr a-f A-F)" "${cert%?}" "${cert}0" "$cert $cert" " $cert" "sha256:$cert" ""; do
  printf '%s\n' "$bad" >"$work/pin"
  m_refused "the pin '$bad'" "must hold one line" gate "$work/pin"
done
printf '%s\n%s\n' "$cert" "$cert" >"$work/pin"
m_refused "a pin file with two lines" "must hold one line" gate "$work/pin"
printf '%s\r\n' "$cert" >"$work/pin"
m_refused "a pin with a CRLF ending" "must hold one line" gate "$work/pin"
printf '%s' "$cert" >"$work/pin"
m_refused "a pin without a final newline" "must hold one line" gate "$work/pin"
m_refused "a missing pin file" "does not exist" gate "$work/missing-pin"
echo "ok   mobile-release.sh gate refuses a malformed pin"

# apk-cert: the output of "apksigner verify --print-certs" of the signed APK.
certs() {
  for c in "$@"; do
    n=${c%%:*}
    printf 'Signer #%s certificate DN: CN=OmniViewPlus\n' "$n"
    printf 'Signer #%s certificate SHA-256 digest: %s\n' "$n" "${c#*:}"
    printf 'Signer #%s certificate SHA-1 digest: 0123456789abcdef0123456789abcdef01234567\n' "$n"
  done
}
certs "1:$cert" >"$work/certs"
m apk-cert "$work/certs" "$cert" >/dev/null 2>&1 || fail "apk-cert refused the pinned certificate"
echo "ok   mobile-release.sh apk-cert accepts the pinned certificate"
m_refused "another certificate" "not the pinned" apk-cert "$work/certs" "$other"
certs "1:$other" >"$work/certs"
m_refused "an APK signed with another key" "not the pinned" apk-cert "$work/certs" "$cert"
certs "1:$cert" "2:$other" >"$work/certs"
m_refused "two signers" "exactly one signer" apk-cert "$work/certs" "$cert"
: >"$work/certs"
m_refused "an unsigned APK" "exactly one signer" apk-cert "$work/certs" "$cert"
certs "1:$cert" >"$work/certs"
m_refused "the all-zeros pin" "is not set" apk-cert "$work/certs" "$zeros"
m_refused "a malformed pin" "not one SHA-256" apk-cert "$work/certs" "x$cert"
certs "1:$(echo "$cert" | tr a-f A-F)" >"$work/certs"
m_refused "an uppercase digest" "not the pinned" apk-cert "$work/certs" "$cert"
echo "ok   mobile-release.sh apk-cert refuses another key, several signers and no signer"

# entitlements: the final entitlements of the ad-hoc signed app and widget
# extension (codesign -d --entitlements - --xml), as one line or pretty.
plist() {
  printf '<?xml version="1.0" encoding="UTF-8"?><!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd"><plist version="1.0"><dict>%s</dict></plist>' "$1"
}
group='<key>com.apple.security.application-groups</key><array><string>group.com.tsix2019.omniviewplus</string></array>'
plist "$group" >"$work/ent"
m entitlements "$work/ent" >/dev/null 2>&1 || fail "entitlements refused the App Group only"
plist "$group" | sed 's/></>\n</g' >"$work/ent"
m entitlements "$work/ent" >/dev/null 2>&1 || fail "entitlements refused a pretty-printed plist"
echo "ok   mobile-release.sh entitlements accepts the App Group without push"
plist "$group<key>aps-environment</key><string>production</string>" >"$work/ent"
m_refused "aps-environment" "aps-environment" entitlements "$work/ent"
plist "$group<key>com.apple.developer.usernotifications.time-sensitive</key><true/>" >"$work/ent"
m_refused "the time-sensitive entitlement" "time-sensitive" entitlements "$work/ent"
plist '' >"$work/ent"
m_refused "no App Group" "App Group" entitlements "$work/ent"
plist '<key>com.apple.security.application-groups</key><array><string>group.other</string></array>' >"$work/ent"
m_refused "another App Group" "App Group" entitlements "$work/ent"
: >"$work/ent"
m_refused "no entitlements at all" "App Group" entitlements "$work/ent"
m_refused "a missing file" "does not exist" entitlements "$work/missing-ent"
echo "ok   mobile-release.sh entitlements refuses push, time-sensitive and a missing App Group"
plist "$group<key>com.apple.developer.associated-domains</key><array><string>applinks:example.com</string></array>" >"$work/ent"
m_refused "another entitlement" "only the App Group" entitlements "$work/ent"
plist '<key>com.apple.security.application-groups</key><array><string>groupXcom.tsix2019.omniviewplus</string></array>' >"$work/ent"
m_refused "an App Group that only matches as a regular expression" "App Group" entitlements "$work/ent"
plist '<key>com.apple.security.application-groups</key><array><string>group.com.tsix2019.omniviewplus</string><string>group.other</string></array>' >"$work/ent"
m_refused "a second App Group" "App Group" entitlements "$work/ent"
plist '<key>com.apple.security.application-groups</key><array><string>group.com.tsix2019.omniviewplus.x</string></array>' >"$work/ent"
m_refused "an App Group with a suffix" "App Group" entitlements "$work/ent"
echo "ok   mobile-release.sh entitlements allows only the App Group, matched literally"

# tools: mobile/android-build-tools.sha256 pins the build tools the signing
# job runs (decision P4-v), in "sha256sum -c" form, paths below the
# build-tools directory.
tools="$work/build-tools"
mkdir -p "$tools/lib" "$tools/lib64"
echo 'apksigner wrapper' >"$tools/apksigner"
echo 'apksigner jar' >"$tools/lib/apksigner.jar"
echo 'zipalign' >"$tools/zipalign"
echo 'libc++' >"$tools/lib64/libc++.so"
tool_names="apksigner lib/apksigner.jar zipalign lib64/libc++.so"
# shellcheck disable=SC2086 # the names are separate arguments
(cd "$tools" && sha256sum $tool_names) | sed 's/ [ *]/  /' >"$work/tools-real"
for n in $tool_names; do printf '%s  %s\n' "$zeros" "$n"; done >"$work/tools-zero"
m tools "$work/tools-zero" "$tools" >"$work/tools-out" 2>"$work/tools-err" ||
  fail "tools refused the all-zeros placeholder: $(cat "$work/tools-err")"
cmp -s "$work/tools-out" "$work/tools-real" || fail "tools with zeros did not print the hashes to pin: $(cat "$work/tools-out")"
grep -q '^::warning::' "$work/tools-err" || fail "tools with zeros gave no ::warning::"
echo "ok   mobile-release.sh tools: zeros print the hashes to pin, with a warning"
m tools "$work/tools-real" "$tools" >"$work/tools-out" 2>&1 || fail "tools refused matching build tools: $(cat "$work/tools-out")"
if grep -q '::warning::' "$work/tools-out"; then fail "tools warned although the pins are set"; fi
tac "$work/tools-real" >"$work/tools-reordered" 2>/dev/null || sort -r "$work/tools-real" >"$work/tools-reordered"
m tools "$work/tools-reordered" "$tools" >/dev/null 2>&1 || fail "tools refused the pins in another order"
echo "ok   mobile-release.sh tools accepts the pinned build tools"
echo changed >>"$tools/zipalign"
m_refused "a changed zipalign" "do not match" tools "$work/tools-real" "$tools"
cp "$tools/zipalign" "$work/zipalign.keep"
echo 'zipalign' >"$tools/zipalign"
mv "$tools/lib64/libc++.so" "$work/libc.keep"
m_refused "a missing libc++.so" "do not match" tools "$work/tools-real" "$tools"
m_refused "a missing libc++.so with zero pins" "missing" tools "$work/tools-zero" "$tools"
mv "$work/libc.keep" "$tools/lib64/libc++.so"
m tools "$work/tools-real" "$tools" >/dev/null 2>&1 || fail "tools refused the restored build tools"
grep -v zipalign "$work/tools-real" >"$work/tools-bad"
m_refused "pins without zipalign" "must hold one line" tools "$work/tools-bad" "$tools"
{ cat "$work/tools-real"; printf '%s  aapt2\n' "$zeros"; } >"$work/tools-bad"
m_refused "pins with an extra file" "must hold one line" tools "$work/tools-bad" "$tools"
{ cat "$work/tools-real"; head -n 1 "$work/tools-real"; } >"$work/tools-bad"
m_refused "pins that name a file twice" "must hold one line" tools "$work/tools-bad" "$tools"
sed '1s/^[0-9a-f]\{64\}/'"$zeros"'/' "$work/tools-real" >"$work/tools-bad"
m_refused "pins that are partly zeros" "all zeros or all set" tools "$work/tools-bad" "$tools"
sed '1s/^\(.\{64\}\)  /\1 */' "$work/tools-real" >"$work/tools-bad"
m_refused "a pin in binary-mode form" "must hold one line" tools "$work/tools-bad" "$tools"
awk '{ print toupper($1) "  " $2 }' "$work/tools-real" >"$work/tools-bad"
m_refused "uppercase pins" "must hold one line" tools "$work/tools-bad" "$tools"
sed 's/$/\r/' "$work/tools-real" >"$work/tools-bad"
m_refused "pins with CRLF endings" "must hold one line" tools "$work/tools-bad" "$tools"
sed '1s#  apksigner$#  ../apksigner#' "$work/tools-real" >"$work/tools-bad"
m_refused "a pin outside the build-tools directory" "must hold one line" tools "$work/tools-bad" "$tools"
m_refused "a missing pin file" "does not exist" tools "$work/missing-tools" "$tools"
m_refused "a missing build-tools directory" "is not a directory" tools "$work/tools-real" "$work/missing-dir"
m tools "$work/tools-zero" >/dev/null 2>&1 || fail "tools refused the form of the all-zeros placeholder"
m tools "$work/tools-real" >/dev/null 2>&1 || fail "tools refused the form of set pins"
sed '1s/^[0-9a-f]\{64\}/'"$zeros"'/' "$work/tools-real" >"$work/tools-bad"
m_refused "the form of pins that are partly zeros" "all zeros or all set" tools "$work/tools-bad"
grep -v zipalign "$work/tools-real" >"$work/tools-bad"
m_refused "the form of pins without zipalign" "must hold one line" tools "$work/tools-bad"
echo "ok   mobile-release.sh tools refuses changed or missing tools and malformed pins"
# maestro: mobile/maestro-cli.sha256 pins the downloaded Maestro CLI zip in
# the same way (one line, "maestro.zip").
mkdir "$work/mz"
echo 'maestro zip' >"$work/mz/maestro.zip"
(cd "$work/mz" && sha256sum maestro.zip) | sed 's/ [ *]/  /' >"$work/mz-real"
printf '%s  maestro.zip\n' "$zeros" >"$work/mz-zero"
m maestro "$work/mz-zero" "$work/mz" >"$work/mz-out" 2>"$work/mz-err" || fail "maestro refused the all-zeros placeholder: $(cat "$work/mz-err")"
cmp -s "$work/mz-out" "$work/mz-real" || fail "maestro with zeros did not print the hash to pin: $(cat "$work/mz-out")"
grep -q '^::warning::The Maestro CLI is not pinned' "$work/mz-err" || fail "maestro with zeros gave no ::warning::"
m maestro "$work/mz-real" "$work/mz" >/dev/null 2>&1 || fail "maestro refused the pinned zip"
m maestro "$work/mz-real" >/dev/null 2>&1 || fail "maestro refused the form of a set pin"
echo changed >>"$work/mz/maestro.zip"
m_refused "a changed Maestro zip" "do not match" maestro "$work/mz-real" "$work/mz"
m_refused "build-tools pins as Maestro pins" "must hold one line" maestro "$work/tools-real" "$work/mz"
m_refused "a Maestro pin as build-tools pins" "must hold one line" tools "$work/mz-real" "$tools"
echo "ok   mobile-release.sh maestro: zeros print the hash, a set pin is enforced"
# app-changed: whether a pull request's changed paths need the app's own
# jobs (the Android debug builds), or only the smoke test (e2e), which builds
# the hub and the agent from hub/, agent/, internal/, proto/, go.mod, go.sum.
printf '%s\n' hub/notify/app.go agent/cmd/ovp-agent/main.go go.sum internal/store/x.go proto/hub/v1/hub.proto >"$work/changed"
[ "$(m app-changed "$work/changed" 2>/dev/null)" = app=false ] || fail "app-changed: Go-only changes need the app jobs"
printf '%s\n' hub/notify/app.go mobile/src/App.tsx >"$work/changed"
[ "$(m app-changed "$work/changed" 2>/dev/null)" = app=true ] || fail "app-changed: a mobile change does not need the app jobs"
for f in proto/openapi.yaml proto/meta/meta.go internal/ghrelease/pubkey.go internal/ghrelease/testdata/sums-vectors.json \
  internal/semver/testdata/vectors.json web/scripts/gen-api.mjs web/package.json web/pnpm-lock.yaml \
  site/scripts/check-meta.mjs scripts/mobile-release.sh .github/workflows/mobile.yml mobile/scripts/e2e-hub.sh; do
  printf '%s\n' "$f" >"$work/changed"
  [ "$(m app-changed "$work/changed" 2>/dev/null)" = app=true ] || fail "app-changed: $f does not need the app jobs"
done
: >"$work/changed"
[ "$(m app-changed "$work/changed" 2>/dev/null)" = app=true ] || fail "app-changed: no changed paths must run everything"
m_refused "app-changed of a missing file" "does not exist" app-changed "$work/missing-changed"
echo "ok   mobile-release.sh app-changed: Go-only changes run the smoke test only"
# mobile.yml's path filters are the same for pull requests and pushes, and
# every entry is either one app-changed knows (app=true) or one of the Go
# paths the smoke test builds (app=false), so the two lists cannot drift.
paths_of() {
  awk -v ev="$1" '
    $0 ~ "^  " ev ":$" { on = 1; next }
    on && /^  [a-z_]+:/ { on = 0 }
    on && /^      - "/ { gsub(/^      - "|"$/, ""); print }
  ' "$here/../.github/workflows/mobile.yml"
}
paths_of pull_request >"$work/pr-paths"
paths_of push >"$work/push-paths"
[ -s "$work/pr-paths" ] || fail "no pull_request paths found in mobile.yml"
cmp -s "$work/pr-paths" "$work/push-paths" || fail "mobile.yml's pull_request and push paths differ"
go_paths='hub/** agent/** internal/** proto/** go.mod go.sum'
set -f
for g in $go_paths; do
  grep -qx -F -- "$g" "$work/pr-paths" || fail "mobile.yml's paths do not have $g, which the smoke test builds"
done
set +f
while IFS= read -r p; do
  printf '%s\n' "$p" | sed 's#\*\*#x/y.txt#' >"$work/changed"
  got=$(m app-changed "$work/changed" 2>/dev/null)
  case " $go_paths " in
    *" $p "*) want=app=false ;;
    *) want=app=true ;;
  esac
  [ "$got" = "$want" ] || fail "mobile.yml path $p gives $got, want $want"
done <"$work/pr-paths"
echo "ok   mobile.yml's path filters match app-changed"
m_refused "an unknown command" "usage" frobnicate

echo "test-release-helpers: PASS"
