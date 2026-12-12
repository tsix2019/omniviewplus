#!/bin/sh
# Checks that the feed signing secrets belong to the public keys in
# packaging/openwrt/keys/ and that hub/installer/install.sh pins those keys
# (pins.sh check).
# Usage: OVP_OPENWRT_USIGN_KEY=... OVP_OPENWRT_APK_KEY=... check-keys.sh
# Needs a local Docker daemon (usign from the pinned OpenWrt SDK image;
# OVP_SDK_IMAGE overrides it; a remote DOCKER_HOST or docker context is
# refused, because the usign key passes through the daemon) and openssl.
#
# Neither private key is written to disk or printed. The apk key goes to
# openssl over a pipe; the usign key goes over a pipe into usign, which signs
# a test message in a container without network, with a read-only root file
# system and no log; usign then verifies that signature with the public key.
set -eu
# Tracing would print the keys.
set +x

here=$(cd "$(dirname "$0")/.." && pwd)
# Keep in sync with gen-keys.sh (test.sh checks this).
sdk_image=${OVP_SDK_IMAGE:-ghcr.io/openwrt/sdk:x86_64-24.10.8@sha256:b28d5e4087dbd3f815a8bf5440a11e54e6bbd3d7400c3729d872e7940a4a77c1}
usign=/builder/staging_dir/host/bin/usign
usign_pub="$here/keys/omniviewplus-usign.pub"
apk_pub="$here/keys/omniviewplus-apk.pem"

fail() {
  echo "check-keys.sh: $*" >&2
  exit 1
}

# Keep the keys in unexported variables, so that no child process inherits them.
usign_key=${OVP_OPENWRT_USIGN_KEY:-}
apk_key=${OVP_OPENWRT_APK_KEY:-}
unset OVP_OPENWRT_USIGN_KEY OVP_OPENWRT_APK_KEY
[ -n "$usign_key" ] || fail "OVP_OPENWRT_USIGN_KEY is empty"
[ -n "$apk_key" ] || fail "OVP_OPENWRT_APK_KEY is empty"
[ -s "$usign_pub" ] || fail "packaging/openwrt/keys/omniviewplus-usign.pub is missing"
[ -s "$apk_pub" ] || fail "packaging/openwrt/keys/omniviewplus-apk.pem is missing"
for tool in docker openssl; do
  command -v "$tool" >/dev/null 2>&1 || fail "$tool is not installed"
done
endpoint=$(docker context inspect --format '{{.Endpoints.docker.Host}}' 2>/dev/null) ||
  fail "cannot tell which Docker daemon docker uses"
case "$endpoint" in
  unix://* | npipe://*) ;;
  *) fail "docker uses the daemon at $endpoint; the usign key passes through the daemon, so use a local one (unset DOCKER_HOST, docker context use default)" ;;
esac

# apk: the public key derived from the secret must be the committed file.
# -passin keeps openssl from prompting when the key is encrypted.
derived=$(printf '%s\n' "$apk_key" | openssl ec -passin pass: -pubout 2>/dev/null) ||
  fail "OVP_OPENWRT_APK_KEY is not an unencrypted EC private key"
[ "$derived" = "$(cat "$apk_pub")" ] ||
  fail "OVP_OPENWRT_APK_KEY does not belong to keys/omniviewplus-apk.pem"

# usign: sign with the secret, verify with the committed public key.
if ! docker image inspect "$sdk_image" >/dev/null 2>&1; then
  docker pull "$sdk_image" >&2 || fail "could not pull $sdk_image"
fi
OVP_USIGN_PUB=$(cat "$usign_pub")
export OVP_USIGN_PUB
if ! res=$(printf '%s\n' "$usign_key" | docker run --rm -i --network none --read-only --tmpfs /tmp \
  --log-driver none --cap-drop ALL --security-opt no-new-privileges -e OVP_USIGN_PUB \
  --entrypoint /bin/sh "$sdk_image" -c \
  "set -eu; cd /tmp; printf '%s\n' \"\$OVP_USIGN_PUB\" >pub; echo 'omniviewplus key check' >msg
$usign -S -m msg -s - -x msg.sig && $usign -V -m msg -p pub -x msg.sig" 2>&1); then
  fail "OVP_OPENWRT_USIGN_KEY does not belong to keys/omniviewplus-usign.pub (usign: $(printf '%s' "$res" | tr '\n' ' '))"
fi

sh "$here/scripts/pins.sh" check
echo "check-keys.sh: OK"
