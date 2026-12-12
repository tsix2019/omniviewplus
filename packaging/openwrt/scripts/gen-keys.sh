#!/bin/sh
# Generates the two signing key pairs of the OpenWrt package feed:
#   key-build       + omniviewplus-usign.pub  usign (Ed25519): signs the opkg feeds (24.10)
#   private-key.pem + omniviewplus-apk.pem    EC P-256: signs the apk feeds (25.12)
# Usage: gen-keys.sh OUTDIR
#   OUTDIR must lie outside every git work tree. It is created (mode 0700)
#   when missing; its parent must exist. No file in it is ever overwritten.
# The real keys are made once, by the maintainer (docs/maintainers/openwrt-feed.md);
# CI uses this for throwaway keys.
#
# Needs docker and openssl. usign comes from the pinned OpenWrt SDK image, the
# program that signs the feed (OVP_SDK_IMAGE overrides the image); the EC key
# is made with the openssl commands the OpenWrt build system uses for its apk
# key.
#
# The private keys are written only to OUTDIR, mode 0600, and never printed.
# usign writes its secret key to standard output, which goes straight into
# OUTDIR/key-build; its container has no network, a read-only root file
# system and no log (--log-driver none), so the key is not kept anywhere else.
set -eu

# Keep in sync with check-keys.sh (test.sh checks this).
sdk_image=${OVP_SDK_IMAGE:-ghcr.io/openwrt/sdk:x86_64-24.10.8@sha256:b28d5e4087dbd3f815a8bf5440a11e54e6bbd3d7400c3729d872e7940a4a77c1}
usign=/builder/staging_dir/host/bin/usign
comment='OmniViewPlus OpenWrt feed'
names='key-build omniviewplus-usign.pub private-key.pem omniviewplus-apk.pem'

fail() {
  echo "gen-keys.sh: $*" >&2
  exit 1
}

[ $# -eq 1 ] || fail "usage: gen-keys.sh OUTDIR"
[ -n "$1" ] || fail "usage: gen-keys.sh OUTDIR"
case "$1" in *'
'*) fail "OUTDIR must not contain a newline" ;; esac

# Resolve OUTDIR without creating anything yet.
if [ -d "$1" ]; then
  out=$(cd -P "$1" && pwd -P)
elif [ -e "$1" ] || [ -L "$1" ]; then
  fail "$1 exists and is not a directory"
else
  parent=$(dirname "$1")
  [ -d "$parent" ] || fail "$parent does not exist"
  out=$(cd -P "$parent" && pwd -P)
  out="${out%/}/$(basename "$1")"
fi
[ "$out" != / ] || fail "OUTDIR must not be /"

# A private key in a git work tree is one "git add" away from being published.
repo=$(cd -P "$(dirname "$0")/../../.." && pwd -P)
case "$out/" in
  "$repo/"*) fail "$out is inside the repository $repo; choose a directory outside it, for example \$HOME/ovp-feed-keys" ;;
esac
d=$out
while :; do
  [ ! -e "$d/.git" ] || fail "$out is inside the git work tree $d; choose a directory outside every git work tree"
  next=$(dirname "$d")
  [ "$next" != "$d" ] || break
  d=$next
done

for f in $names; do
  if [ -e "$out/$f" ] || [ -L "$out/$f" ]; then
    fail "$out/$f exists; refusing to overwrite a key"
  fi
done
for tool in docker openssl base64 od; do
  command -v "$tool" >/dev/null 2>&1 || fail "$tool is not installed"
done

umask 077
[ -d "$out" ] || mkdir "$out" || fail "could not create $out"

# Create the four files empty and exclusively (noclobber), so that each one
# is new and mode 0600 before any key byte is written. A failure from here on
# removes them again; nothing else is ever deleted.
created=''
done_ok=0
cleanup() {
  if [ "$done_ok" -ne 1 ]; then
    for f in $created; do rm -f "$out/$f"; done
  fi
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
for f in $names; do
  (set -C && : >"$out/$f") 2>/dev/null || fail "could not create $out/$f"
  created="$created $f"
done

# hexpart B64 SKIP COUNT: COUNT bytes from SKIP of the base64 B64, as hex.
hexpart() {
  printf '%s\n' "$1" | base64 -d 2>/dev/null | od -An -v -tx1 -j "$2" -N "$3" | tr -d ' \n'
}

if ! docker image inspect "$sdk_image" >/dev/null 2>&1; then
  docker pull "$sdk_image" >&2 || fail "could not pull $sdk_image"
fi
# Standard output: the secret key file (2 lines), then the public key file (2 lines).
gen=$(docker run --rm --network none --read-only --tmpfs /tmp --log-driver none \
  --cap-drop ALL --security-opt no-new-privileges --entrypoint /bin/sh "$sdk_image" -c \
  "set -eu; $usign -G -s - -p /tmp/pub -c '$comment public key'; cat /tmp/pub") ||
  fail "usign -G failed in $sdk_image"
[ "$(printf '%s\n' "$gen" | sed -n '$=')" = 4 ] || fail "unexpected usign output"
sec_b64=$(printf '%s\n' "$gen" | sed -n 2p)
pub_c=$(printf '%s\n' "$gen" | sed -n 3p)
pub_b64=$(printf '%s\n' "$gen" | sed -n 4p)
unset gen
# Secret: "Ed" "BK", rounds, salt, checksum, fingerprint (32..39), then the
# 64-byte key whose second half (72..103) is the public key. Public: "Ed",
# fingerprint (2..9), key (10..41). Only those public parts are compared.
[ "$(hexpart "$sec_b64" 0 4)" = 4564424b ] || fail "usign wrote an unexpected secret key format"
[ "$(printf '%s\n' "$sec_b64" | base64 -d 2>/dev/null | wc -c)" -eq 104 ] ||
  fail "usign wrote a secret key of unexpected length"
[ "$(printf '%s\n' "$pub_b64" | base64 -d 2>/dev/null | wc -c)" -eq 42 ] || fail "usign wrote a public key of unexpected length"
[ "$pub_c" = "untrusted comment: $comment public key" ] || fail "usign wrote an unexpected public key comment"
[ "$(hexpart "$sec_b64" 32 8)" = "$(hexpart "$pub_b64" 2 8)" ] ||
  fail "the usign secret and public keys have different fingerprints"
[ "$(hexpart "$sec_b64" 72 32)" = "$(hexpart "$pub_b64" 10 32)" ] ||
  fail "the usign secret and public keys do not belong together"
# The secret key's own comment says what it is, so that scripts that publish
# public keys (assemble-feed.sh) can recognise and refuse it. usign ignores it.
printf 'untrusted comment: %s secret key\n%s\n' "$comment" "$sec_b64" >>"$out/key-build"
printf '%s\n%s\n' "$pub_c" "$pub_b64" >>"$out/omniviewplus-usign.pub"
unset sec_b64

openssl ecparam -name prime256v1 -genkey -noout >>"$out/private-key.pem" 2>/dev/null ||
  fail "openssl could not generate the EC key"
openssl ec -in "$out/private-key.pem" -pubout >>"$out/omniviewplus-apk.pem" 2>/dev/null ||
  fail "openssl could not derive the EC public key"
[ "$(sed -n 1p "$out/omniviewplus-apk.pem")" = '-----BEGIN PUBLIC KEY-----' ] ||
  fail "openssl wrote an unexpected public key"

chmod 600 "$out/key-build" "$out/private-key.pem"
chmod 644 "$out/omniviewplus-usign.pub" "$out/omniviewplus-apk.pem"
for f in key-build private-key.pem; do
  case $(ls -ln "$out/$f") in
    -rw-------*) ;;
    *) fail "$out/$f is not mode 0600" ;;
  esac
done
done_ok=1

echo "gen-keys.sh: wrote to $out:"
echo "  key-build              usign secret key   (secret OVP_OPENWRT_USIGN_KEY; mode 0600)"
echo "  private-key.pem        EC P-256 private key (secret OVP_OPENWRT_APK_KEY; mode 0600)"
echo "  omniviewplus-usign.pub usign public key"
echo "  omniviewplus-apk.pem   EC P-256 public key"
echo "Never commit or share the two private keys. Next: docs/maintainers/openwrt-feed.md."
