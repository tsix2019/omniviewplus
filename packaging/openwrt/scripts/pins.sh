#!/bin/sh
# Prints or checks the OpenWrt feed key pins in hub/installer/install.sh:
# FEED_USIGN_SHA256 and FEED_APK_SHA256, the SHA-256 of the public key files
# packaging/openwrt/keys/omniviewplus-usign.pub and omniviewplus-apk.pem
# (decision P3-f). The usign fingerprint is never the pin: usign fills it
# with random bytes, and anyone can copy it into a key of their own.
# Usage: pins.sh print|check
#   print  shows the two install.sh lines as they are and as they must be,
#          and what sha256sum prints for the installed keys on a router
#   check  exits non-zero unless install.sh pins exactly these key files
# It reads only public keys, and refuses a key file that is not one.
set -eu

here=$(cd "$(dirname "$0")/.." && pwd)
repo=$(cd "$here/../.." && pwd)
script="$repo/hub/installer/install.sh"
usign_pub="$here/keys/omniviewplus-usign.pub"
apk_pub="$here/keys/omniviewplus-apk.pem"
placeholder=0000000000000000000000000000000000000000000000000000000000000000
# DER prefix of an EC P-256 (prime256v1) SubjectPublicKeyInfo with an
# uncompressed point; the whole structure is 91 bytes.
p256_prefix=3059301306072a8648ce3d020106082a8648ce3d03010703420004

fail() {
  echo "pins.sh: $*" >&2
  exit 1
}

file_sha256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | cut -d ' ' -f 1
  else
    shasum -a 256 "$1" | cut -d ' ' -f 1
  fi
}

# hex_of: the bytes of base64 standard input as lower-case hex, one line.
hex_of() {
  base64 -d 2>/dev/null | od -An -v -tx1 | tr -d ' \n'
}

# A usign public key file is a comment line and one base64 line holding
# "Ed" (2 bytes), the 8-byte fingerprint and the 32-byte key (42 bytes).
# A secret key file has the same shape but 104 bytes, so it fails here.
# Prints the fingerprint.
usign_fingerprint() {
  [ "$(sed -n '$=' "$1")" = 2 ] || return 1
  sed -n 1p "$1" | grep -q '^untrusted comment: ' || return 1
  hex=$(sed -n 2p "$1" | hex_of) || return 1
  [ "${#hex}" -eq 84 ] || return 1
  case "$hex" in 4564*) ;; *) return 1 ;; esac
  fp=$(printf '%s' "$hex" | cut -c 5-20)
  printf '%s\n' "$fp" | grep -Eq '^[0-9a-f]{16}$' || return 1
  printf '%s' "$fp"
}

# An apk key is a PEM "PUBLIC KEY" holding an EC P-256 SubjectPublicKeyInfo.
check_apk_pub() {
  [ "$(sed -n 1p "$1")" = '-----BEGIN PUBLIC KEY-----' ] || return 1
  [ "$(sed -n '$p' "$1")" = '-----END PUBLIC KEY-----' ] || return 1
  [ "$(grep -c -e '-----' "$1")" = 2 ] || return 1
  hex=$(sed '1d;$d' "$1" | tr -d '\n' | hex_of) || return 1
  [ "${#hex}" -eq 182 ] || return 1
  case "$hex" in "$p256_prefix"*) return 0 ;; esac
  return 1
}

# current NAME: the value of the single NAME='...' line in install.sh.
current() {
  [ "$(grep -c "^$1=" "$script")" = 1 ] ||
    fail "hub/installer/install.sh must have exactly one $1= line"
  sed -n "s/^$1='\([0-9a-f]*\)'\$/\1/p" "$script"
}

case "${1:-}" in
  print | check) ;;
  *) fail "usage: pins.sh print|check" ;;
esac
[ $# -eq 1 ] || fail "usage: pins.sh print|check"

[ -s "$usign_pub" ] || fail "missing $usign_pub"
[ -s "$apk_pub" ] || fail "missing $apk_pub"
[ -f "$script" ] || fail "missing $script"
fp=$(usign_fingerprint "$usign_pub") || fail "$usign_pub is not a usign public key"
check_apk_pub "$apk_pub" || fail "$apk_pub is not an EC P-256 public key in PEM form"
want_usign=$(file_sha256 "$usign_pub")
want_apk=$(file_sha256 "$apk_pub")
got_usign=$(current FEED_USIGN_SHA256)
got_apk=$(current FEED_APK_SHA256)

case "$1" in
  print)
    if [ "$got_usign" = "$want_usign" ] && [ "$got_apk" = "$want_apk" ]; then
      echo "hub/installer/install.sh already pins these keys:"
    else
      echo "Replace these lines in hub/installer/install.sh:"
      grep -e '^FEED_USIGN_SHA256=' -e '^FEED_APK_SHA256=' "$script"
      echo "with:"
    fi
    printf "FEED_USIGN_SHA256='%s'\nFEED_APK_SHA256='%s'\n" "$want_usign" "$want_apk"
    echo
    echo "On a router, sha256sum of the installed keys prints the same values:"
    printf '  sha256sum /etc/opkg/keys/%s  ->  %s\n' "$fp" "$want_usign"
    printf '  sha256sum /etc/apk/keys/omniviewplus.pem  ->  %s\n' "$want_apk"
    ;;
  check)
    for pair in "FEED_USIGN_SHA256 $got_usign $want_usign omniviewplus-usign.pub" \
      "FEED_APK_SHA256 $got_apk $want_apk omniviewplus-apk.pem"; do
      # shellcheck disable=SC2086 # four words without spaces
      set -- $pair
      if [ "$2" = "$placeholder" ]; then
        fail "install.sh still has the placeholder $1; run pins.sh print and put the printed lines into hub/installer/install.sh"
      fi
      [ "$2" = "$3" ] || fail "install.sh pins $1='$2', but packaging/openwrt/keys/$4 has SHA-256 $3"
    done
    echo "pins.sh: install.sh pins the keys in packaging/openwrt/keys"
    ;;
esac
