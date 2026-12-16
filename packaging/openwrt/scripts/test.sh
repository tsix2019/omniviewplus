#!/bin/sh
# Tests for the OpenWrt packaging scripts.
# Run: sh packaging/openwrt/scripts/test.sh
set -eu

here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

fail() {
  echo "test.sh: FAIL: $*" >&2
  exit 1
}
ok() { echo "ok   $*"; }

# count PATTERN TEXT prints how many matrix entries contain the fixed string PATTERN.
count() {
  printf '%s' "$2" | sed 's/},{/}\
{/g' | grep -c -F -- "$1" || true
}

# --- matrix.sh
all=$(sh "$here/matrix.sh" all)
[ "$(count '"series"' "$all")" = 16 ] || fail "matrix all: $all"
[ "$(count '"series":"24.10","sdk":"24.10.8"' "$all")" = 8 ] || fail "matrix 24.10: $all"
[ "$(count '"series":"25.12","sdk":"25.12.6"' "$all")" = 8 ] || fail "matrix 25.12: $all"
[ "$(count '"format":"ipk"' "$all")" = 8 ] || fail "matrix ipk: $all"
[ "$(count '"format":"apk"' "$all")" = 8 ] || fail "matrix apk: $all"
[ "$(count '"series":"25.12","sdk":"25.12.6","arch":"riscv64_generic","format":"apk"' "$all")" = 1 ] || fail "matrix riscv64 25.12: $all"
[ "$(count '"series":"24.10","sdk":"24.10.8","arch":"riscv64_riscv64","format":"ipk"' "$all")" = 1 ] || fail "matrix riscv64 24.10: $all"
[ "$(count '"arch":"arm_cortex-a9_vfpv3-d16"' "$all")" = 2 ] || fail "matrix lacks the mvebu arm_cortex-a9_vfpv3-d16: $all"
# Targets whose release binary cannot run are not built (P3-s).
[ "$(count '"arch":"arm_cortex-a9"' "$all")" = 0 ] || fail "matrix has the FPU-less arm_cortex-a9: $all"
case "$all" in *legacy* | *geode* | *i386*) fail "matrix has an x86 target without SSE2: $all" ;; esac
x86=$(sh "$here/matrix.sh" x86_64)
[ "$x86" = '{"include":[{"series":"24.10","sdk":"24.10.8","arch":"x86_64","format":"ipk"},{"series":"25.12","sdk":"25.12.6","arch":"x86_64","format":"apk"}]}' ] || fail "matrix x86_64: $x86"
if sh "$here/matrix.sh" mips 2>/dev/null; then fail "matrix.sh accepted an unknown filter"; fi
# A bad targets.txt prints no JSON at all.
mkdir -p "$work/m/scripts"
cp "$here/matrix.sh" "$work/m/scripts/"
printf '24.10 24.10.8 x86_64\n23.05 23.05.5 x86_64\n' >"$work/m/targets.txt"
got=$(sh "$work/m/scripts/matrix.sh" all 2>"$work/m/err" || true)
[ -z "$got" ] || fail "matrix.sh printed JSON for a bad targets.txt: $got"
grep -q 'unknown feed series 23.05' "$work/m/err" || fail "matrix.sh: wrong reason: $(cat "$work/m/err")"
ok "matrix.sh"

# --- set-luci-version.sh
# shellcheck disable=SC2016
printf 'include $(TOPDIR)/rules.mk\nPKG_VERSION:=0.0.0\nPKG_RELEASE:=1\n' >"$work/Makefile"
sh "$here/set-luci-version.sh" 1.2.3 "$work/Makefile"
grep -qx 'PKG_VERSION:=1.2.3' "$work/Makefile" || fail "PKG_VERSION not set"
grep -qx 'PKG_RELEASE:=1' "$work/Makefile" || fail "PKG_RELEASE changed"
if sh "$here/set-luci-version.sh" 1.2.3-rc.1 "$work/Makefile" 2>"$work/err"; then fail "accepted a pre-release version"; fi
grep -q 'not MAJOR.MINOR.PATCH' "$work/err" || fail "set-luci-version.sh: wrong reason: $(cat "$work/err")"
nl=$(printf '1.2.3\nx')
if sh "$here/set-luci-version.sh" "$nl" "$work/Makefile" 2>/dev/null; then fail "accepted a version with a newline"; fi
grep -qx 'PKG_VERSION:=1.2.3' "$work/Makefile" || fail "PKG_VERSION changed by a rejected version"
# set-versions.sh also writes the version into the optional package.
# shellcheck disable=SC2016 # a literal line of set-versions.sh
grep -qx 'sh "$here/set-luci-version.sh" "$version" "$here/../omniviewplus-agent-clients/Makefile"' "$here/set-versions.sh" ||
  fail "set-versions.sh does not set the version of omniviewplus-agent-clients"
grep -qx 'PKG_VERSION:=0.0.0' "$here/../omniviewplus-agent-clients/Makefile" ||
  fail "omniviewplus-agent-clients/Makefile has no PKG_VERSION line for set-luci-version.sh"
# set-versions.sh checks the version before it rewrites anything.
if sh "$here/set-versions.sh" 1.2 2>"$work/err"; then fail "set-versions.sh accepted 1.2"; fi
grep -q 'not MAJOR.MINOR.PATCH' "$work/err" || fail "set-versions.sh: wrong reason: $(cat "$work/err")"
ok "set-luci-version.sh"

# --- assemble-feed.sh
art="$work/art"
mkdir -p "$art/pkgs-24.10-x86_64" "$art/pkgs-24.10-arm_cortex-a7_neon-vfpv4" "$art/pkgs-25.12-x86_64" "$work/keys"
echo pub >"$work/keys/omniviewplus-usign.pub"
echo pem >"$work/keys/omniviewplus-apk.pem"
for a in x86_64 arm_cortex-a7_neon-vfpv4; do
  d="$art/pkgs-24.10-$a"
  for f in Packages Packages.gz Packages.sig "omniviewplus-agent_1.2.3-r1_$a.ipk" luci-app-omniviewplus_1.2.3-r1_all.ipk \
    omniviewplus-agent-clients_1.2.3-r1_all.ipk; do
    echo "$f" >"$d/$f"
  done
done
for f in packages.adb omniviewplus-agent-1.2.3-r1.apk luci-app-omniviewplus-1.2.3-r1.apk omniviewplus-agent-clients-1.2.3-r1.apk; do
  echo "$f" >"$art/pkgs-25.12-x86_64/$f"
done
sh "$here/assemble-feed.sh" "$art" "$work/keys" "$work/out" >/dev/null
for f in openwrt/omniviewplus-usign.pub openwrt/omniviewplus-apk.pem \
  openwrt/24.10/x86_64/Packages.sig openwrt/24.10/arm_cortex-a7_neon-vfpv4/luci-app-omniviewplus_1.2.3-r1_all.ipk \
  openwrt/25.12/x86_64/packages.adb openwrt-feed.tar.gz; do
  [ -s "$work/out/$f" ] || fail "assemble-feed.sh did not produce $f"
done
if tar -tzf "$work/out/openwrt-feed.tar.gz" | grep -v '^openwrt/'; then fail "the archive has paths outside openwrt/"; fi
got=$(cd "$work/out/assets" && printf '%s\n' * | tr '\n' ' ')
want='openwrt-24.10_arm_cortex-a7_neon-vfpv4_omniviewplus-agent_1.2.3-r1_arm_cortex-a7_neon-vfpv4.ipk openwrt-24.10_luci-app-omniviewplus_1.2.3-r1_all.ipk openwrt-24.10_omniviewplus-agent-clients_1.2.3-r1_all.ipk openwrt-24.10_x86_64_omniviewplus-agent_1.2.3-r1_x86_64.ipk openwrt-25.12_luci-app-omniviewplus-1.2.3-r1.apk openwrt-25.12_omniviewplus-agent-clients-1.2.3-r1.apk openwrt-25.12_x86_64_omniviewplus-agent-1.2.3-r1.apk '
[ "$got" = "$want" ] || fail "assets: $got"
rm "$art/pkgs-24.10-x86_64/Packages.sig"
if sh "$here/assemble-feed.sh" "$art" "$work/keys" "$work/out2" 2>"$work/err"; then fail "accepted an unsigned ipk feed"; fi
grep -q 'has no Packages.sig' "$work/err" || fail "assemble-feed.sh: wrong reason: $(cat "$work/err")"
[ ! -e "$work/out2" ] || fail "a failed assemble-feed.sh left $work/out2 behind"
if sh "$here/assemble-feed.sh" "$art" "$work/keys" "$work/out" 2>"$work/err"; then fail "accepted an existing OUT"; fi
grep -q 'already exists' "$work/err" || fail "assemble-feed.sh: wrong reason: $(cat "$work/err")"
[ -s "$work/out/openwrt-feed.tar.gz" ] || fail "a refused run damaged the existing OUT"
mkdir "$work/badkeys"
cp "$work/keys/omniviewplus-usign.pub" "$work/badkeys/"
printf -- '-----BEGIN EC PRIVATE KEY-----\nxx\n-----END EC PRIVATE KEY-----\n' >"$work/badkeys/omniviewplus-apk.pem"
if sh "$here/assemble-feed.sh" "$art" "$work/badkeys" "$work/out3" 2>"$work/err"; then fail "published a private key"; fi
grep -q 'looks like a private key' "$work/err" || fail "assemble-feed.sh: wrong reason: $(cat "$work/err")"
[ ! -e "$work/out3" ] || fail "a refused private key left $work/out3 behind"
rm "$work/badkeys/omniviewplus-apk.pem"
if sh "$here/assemble-feed.sh" "$art" "$work/badkeys" "$work/out3" 2>"$work/err"; then fail "accepted a missing key"; fi
grep -q 'missing key' "$work/err" || fail "assemble-feed.sh: wrong reason: $(cat "$work/err")"
ok "assemble-feed.sh"

# --- pins.sh against a throwaway tree (only public-key-shaped test data)
tree="$work/tree"
tk="$tree/packaging/openwrt/keys"
mkdir -p "$tree/packaging/openwrt/scripts" "$tk" "$tree/hub/installer"
cp "$here/pins.sh" "$tree/packaging/openwrt/scripts/"
pins() { sh "$tree/packaging/openwrt/scripts/pins.sh" "$@"; }
sha() { sha256sum "$1" | cut -d ' ' -f 1; }
zeros=0000000000000000000000000000000000000000000000000000000000000000
# A usign public key file: a comment line and base64 of "Ed", the 8-byte
# keynum (fingerprint) and the 32-byte key.
usign_pub() { # KEYNUM_OCTAL KEYBYTE
  printf 'untrusted comment: test public key\n%s\n' \
    "$(printf "Ed$1%032d" "$2" | base64 | tr -d '\n')"
}
usign_pub '\001\043\105\147\211\253\315\357' 0 >"$tk/omniviewplus-usign.pub"
# An EC P-256 public key: the fixed SubjectPublicKeyInfo prefix and 64 point bytes.
p256='\060\131\060\023\006\007\052\206\110\316\075\002\001\006\010\052\206\110\316\075\003\001\007\003\102\000\004'
{
  echo '-----BEGIN PUBLIC KEY-----'
  printf "$p256%064d" 0 | base64 | tr -d '\n' | fold -w 64
  echo
  echo '-----END PUBLIC KEY-----'
} >"$tk/omniviewplus-apk.pem"
usum=$(sha "$tk/omniviewplus-usign.pub")
asum=$(sha "$tk/omniviewplus-apk.pem")
pinfile() { printf "x=1\nFEED_USIGN_SHA256='%s'\nFEED_APK_SHA256='%s'\ny=2\n" "$1" "$2" >"$tree/hub/installer/install.sh"; }

pinfile "$usum" "$asum"
pins check >"$work/out.txt" || fail "pins.sh rejected matching pins"
grep -qx 'pins.sh: install.sh pins the keys in packaging/openwrt/keys' "$work/out.txt" || fail "pins.sh check: $(cat "$work/out.txt")"
pins print >"$work/out.txt"
grep -q 'already pins' "$work/out.txt" || fail "pins.sh print, matching: $(cat "$work/out.txt")"

pinfile "$zeros" "$zeros"
pins print >"$work/out.txt"
[ "$(sed -n '/^with:$/{n;p;}' "$work/out.txt")" = "FEED_USIGN_SHA256='$usum'" ] || fail "pins.sh print: $(cat "$work/out.txt")"
[ "$(sed -n '/^with:$/{n;n;p;}' "$work/out.txt")" = "FEED_APK_SHA256='$asum'" ] || fail "pins.sh print: $(cat "$work/out.txt")"
grep -qx "FEED_USIGN_SHA256='$zeros'" "$work/out.txt" || fail "pins.sh print does not show the line to replace"
grep -q "sha256sum /etc/opkg/keys/0123456789abcdef" "$work/out.txt" || fail "pins.sh print: router key name: $(cat "$work/out.txt")"
if pins check 2>"$work/err"; then fail "pins.sh accepted the placeholder"; fi
grep -q 'placeholder' "$work/err" || fail "pins.sh: wrong reason: $(cat "$work/err")"

pinfile "$usum" "$zeros"
if pins check 2>"$work/err"; then fail "pins.sh accepted a placeholder apk pin"; fi
grep -q 'FEED_APK_SHA256' "$work/err" || fail "pins.sh: wrong reason: $(cat "$work/err")"

# The fingerprint is random and public, so a key that copies it must still
# fail the pin (P3-f).
mkdir "$work/forged"
cp "$tk/omniviewplus-usign.pub" "$work/forged/"
usign_pub '\001\043\105\147\211\253\315\357' 7 >"$tk/omniviewplus-usign.pub"
pinfile "$usum" "$asum"
if pins check 2>"$work/err"; then fail "pins.sh accepted a key that only shares the fingerprint"; fi
grep -q 'FEED_USIGN_SHA256' "$work/err" || fail "pins.sh: wrong reason: $(cat "$work/err")"
cp "$work/forged/omniviewplus-usign.pub" "$tk/"

printf "FEED_USIGN_SHA256='%s'\nFEED_USIGN_SHA256='%s'\nFEED_APK_SHA256='%s'\n" "$usum" "$usum" "$asum" >"$tree/hub/installer/install.sh"
if pins check 2>"$work/err"; then fail "pins.sh accepted two FEED_USIGN_SHA256 lines"; fi
grep -q 'one FEED_USIGN_SHA256' "$work/err" || fail "pins.sh: wrong reason: $(cat "$work/err")"
pinfile "$usum" "$asum"

# Private keys are refused: a usign secret key (104 bytes) and an EC private key.
mv "$tk/omniviewplus-usign.pub" "$work/usign.pub"
printf 'untrusted comment: test secret key\n%s\n' "$(printf 'EdBK%0100d' 0 | base64 | tr -d '\n')" >"$tk/omniviewplus-usign.pub"
if pins print >/dev/null 2>"$work/err"; then fail "pins.sh accepted a usign secret key"; fi
grep -q 'not a usign public key' "$work/err" || fail "pins.sh: wrong reason: $(cat "$work/err")"
mv "$work/usign.pub" "$tk/omniviewplus-usign.pub"
mv "$tk/omniviewplus-apk.pem" "$work/apk.pem"
printf -- '-----BEGIN EC PRIVATE KEY-----\nxx\n-----END EC PRIVATE KEY-----\n' >"$tk/omniviewplus-apk.pem"
if pins check 2>"$work/err"; then fail "pins.sh accepted an EC private key"; fi
grep -q 'not an EC P-256 public key' "$work/err" || fail "pins.sh: wrong reason: $(cat "$work/err")"
rm "$tk/omniviewplus-apk.pem"
if pins check 2>"$work/err"; then fail "pins.sh accepted a missing key"; fi
grep -q 'missing' "$work/err" || fail "pins.sh: wrong reason: $(cat "$work/err")"
mv "$work/apk.pem" "$tk/omniviewplus-apk.pem"
pins check >/dev/null || fail "pins.sh rejected the restored keys"
if pins 2>/dev/null; then fail "pins.sh ran without a command"; fi
ok "pins.sh (throwaway tree)"

# --- gen-keys.sh and check-keys.sh: the refusals that come before any key is made
# (making keys needs docker and openssl: docs/maintainers/openwrt-feed.md)
gen() { sh "$here/gen-keys.sh" "$@"; }
# Not inside the repository, even in a directory that does not exist yet.
if gen "$here/gen-keys-test-out" 2>"$work/err"; then fail "gen-keys.sh wrote into the repository"; fi
grep -q 'inside the repository' "$work/err" || fail "gen-keys.sh: wrong reason: $(cat "$work/err")"
[ ! -e "$here/gen-keys-test-out" ] || fail "a refused gen-keys.sh created $here/gen-keys-test-out"
# Not inside any other git work tree.
mkdir -p "$work/g/.git" "$work/g/sub"
if gen "$work/g/sub/keys" 2>"$work/err"; then fail "gen-keys.sh wrote into a git work tree"; fi
grep -q 'inside the git work tree' "$work/err" || fail "gen-keys.sh: wrong reason: $(cat "$work/err")"
[ ! -e "$work/g/sub/keys" ] || fail "a refused gen-keys.sh created $work/g/sub/keys"
# Never over an existing file, a dangling symlink included.
mkdir "$work/ex"
echo keep >"$work/ex/private-key.pem"
if gen "$work/ex" 2>"$work/err"; then fail "gen-keys.sh overwrote a key"; fi
grep -q 'private-key.pem exists; refusing to overwrite a key' "$work/err" || fail "gen-keys.sh: wrong reason: $(cat "$work/err")"
[ "$(cat "$work/ex/private-key.pem")" = keep ] || fail "a refused gen-keys.sh changed private-key.pem"
[ "$(ls "$work/ex")" = private-key.pem ] || fail "a refused gen-keys.sh created files: $(ls "$work/ex")"
rm "$work/ex/private-key.pem"
ln -s "$work/nowhere" "$work/ex/key-build"
if gen "$work/ex" 2>"$work/err"; then fail "gen-keys.sh wrote through a symlink"; fi
grep -q 'key-build exists' "$work/err" || fail "gen-keys.sh: wrong reason: $(cat "$work/err")"
[ ! -e "$work/nowhere" ] || fail "gen-keys.sh wrote through a symlink"
if gen "$work/missing/keys" 2>"$work/err"; then fail "gen-keys.sh accepted a missing parent"; fi
grep -q 'does not exist' "$work/err" || fail "gen-keys.sh: wrong reason: $(cat "$work/err")"
[ ! -e "$work/missing" ] || fail "gen-keys.sh created a missing parent"
if gen 2>/dev/null; then fail "gen-keys.sh ran without OUTDIR"; fi
if (unset OVP_OPENWRT_USIGN_KEY OVP_OPENWRT_APK_KEY && sh "$here/check-keys.sh") 2>"$work/err"; then fail "check-keys.sh ran without secrets"; fi
grep -q 'OVP_OPENWRT_USIGN_KEY is empty' "$work/err" || fail "check-keys.sh: wrong reason: $(cat "$work/err")"
# Both scripts use the same pinned SDK image.
# shellcheck disable=SC2016 # a literal ${...} in the sed pattern
img() { sed -n 's/^sdk_image=\${OVP_SDK_IMAGE:-\(.*\)}$/\1/p' "$1"; }
[ "$(img "$here/gen-keys.sh")" = "$(img "$here/check-keys.sh")" ] ||
  fail "gen-keys.sh and check-keys.sh pin different SDK images"
img "$here/gen-keys.sh" | grep -Eq '^ghcr\.io/openwrt/sdk:x86_64-24\.10\.8@sha256:[0-9a-f]{64}$' ||
  fail "the SDK image is not pinned by tag and digest: $(img "$here/gen-keys.sh")"
# A symlink to a directory in the repository or in a work tree is no way round.
ln -s "$here" "$work/to-repo"
if gen "$work/to-repo" 2>"$work/err"; then fail "gen-keys.sh wrote into the repository through a symlink"; fi
grep -q 'inside the repository' "$work/err" || fail "gen-keys.sh: wrong reason: $(cat "$work/err")"
ln -s "$work/g/sub" "$work/to-tree"
if gen "$work/to-tree" 2>"$work/err"; then fail "gen-keys.sh wrote into a git work tree through a symlink"; fi
grep -q 'inside the git work tree' "$work/err" || fail "gen-keys.sh: wrong reason: $(cat "$work/err")"
ok "gen-keys.sh, check-keys.sh (refusals)"

# --- gen-keys.sh and check-keys.sh with a docker stub that prints a canned
# usign -G output; the EC key comes from the real openssl.
if command -v openssl >/dev/null 2>&1; then
  stub="$work/stub"
  mkdir "$stub"
  # Secret: "EdBK", 28 bytes, fingerprint, 32-byte seed, 32-byte public half.
  # Public: "Ed", fingerprint, the same 32 bytes.
  seed=$(printf '%032d' 0 | tr 0 S)
  half=$(printf '%032d' 0 | tr 0 P)
  {
    echo 'untrusted comment: OmniViewPlus OpenWrt feed public key'
    printf 'EdBK%028dFPFPFPFP%s%s' 0 "$seed" "$half" | base64 | tr -d '\n'
    echo
    echo 'untrusted comment: OmniViewPlus OpenWrt feed public key'
    printf 'EdFPFPFPFP%s' "$half" | base64 | tr -d '\n'
    echo
  } >"$stub/gen"
  usign_secret=$(sed -n 2p "$stub/gen")
  cat >"$stub/docker" <<'EOF'
#!/bin/sh
env >>"$OVP_STUB_ENV"
case "$1" in
  context) echo "${OVP_STUB_ENDPOINT:-unix:///var/run/docker.sock}" ;;
  image | pull) ;;
  run)
    if [ -n "${OVP_STUB_FAIL:-}" ]; then echo 'stub: usign failed' >&2; exit 1; fi
    case "$*" in *' -i '*) cat >/dev/null ;; esac
    case "$*" in *' -G '*) cat "$OVP_STUB_GEN" ;; esac
    ;;
  *) exit 1 ;;
esac
EOF
  chmod 755 "$stub/docker"
  stubbed() { PATH="$stub:$PATH" OVP_STUB_GEN="$stub/gen" OVP_STUB_ENV="$work/stub-env" "$@"; }
  # nokeys FILE: FILE holds no line of either private key.
  nokeys() {
    if grep -q -F -e "$usign_secret" "$1"; then fail "the usign secret key appeared in $1"; fi
    sed '1d;$d' "$work/k/private-key.pem" >"$work/ec-body"
    if grep -q -F -f "$work/ec-body" "$1"; then fail "the EC private key appeared in $1"; fi
  }

  # Under a careless umask and with tracing on: 0600 keys, no key bytes in any output.
  (umask 000 && stubbed sh -x "$here/gen-keys.sh" "$work/k") >"$work/gen.out" 2>&1 || fail "gen-keys.sh: $(cat "$work/gen.out")"
  for f in key-build private-key.pem; do
    case $(ls -ln "$work/k/$f") in -rw-------*) ;; *) fail "$f is not 0600: $(ls -ln "$work/k/$f")" ;; esac
  done
  for f in omniviewplus-usign.pub omniviewplus-apk.pem; do
    case $(ls -ln "$work/k/$f") in -rw-r--r--*) ;; *) fail "$f is not 0644: $(ls -ln "$work/k/$f")" ;; esac
  done
  [ "$(sed -n 2p "$work/k/key-build")" = "$usign_secret" ] || fail "key-build does not hold the usign secret"
  sed -n 1p "$work/k/key-build" | grep -q 'secret key$' || fail "key-build does not say it is a secret key"
  sed -n 3,4p "$stub/gen" | cmp -s - "$work/k/omniviewplus-usign.pub" ||
    fail "omniviewplus-usign.pub is not the usign public key"
  openssl ec -in "$work/k/private-key.pem" -pubout 2>/dev/null | cmp -s - "$work/k/omniviewplus-apk.pem" ||
    fail "omniviewplus-apk.pem does not belong to private-key.pem"
  nokeys "$work/gen.out"

  # A failure removes what it created and nothing else.
  mkdir "$work/k2"
  if OVP_STUB_FAIL=1 stubbed sh "$here/gen-keys.sh" "$work/k2" 2>"$work/err"; then fail "gen-keys.sh ignored a failing usign"; fi
  [ -z "$(ls -A "$work/k2")" ] || fail "a failed gen-keys.sh left files: $(ls -A "$work/k2")"
  # No shared directory, no remote daemon.
  mkdir "$work/shared"
  chmod 777 "$work/shared"
  if stubbed sh "$here/gen-keys.sh" "$work/shared" 2>"$work/err"; then fail "gen-keys.sh wrote into a shared directory"; fi
  grep -q 'writable by group or others' "$work/err" || fail "gen-keys.sh: wrong reason: $(cat "$work/err")"
  [ -z "$(ls -A "$work/shared")" ] || fail "gen-keys.sh created files in a shared directory"
  if OVP_STUB_ENDPOINT=tcp://192.0.2.1:2375 stubbed sh "$here/gen-keys.sh" "$work/k3" 2>"$work/err"; then fail "gen-keys.sh used a remote Docker daemon"; fi
  grep -q 'use a local one' "$work/err" || fail "gen-keys.sh: wrong reason: $(cat "$work/err")"

  # check-keys.sh with tracing on: OK, no key bytes in any output, and no child
  # process (docker here) inherits the secrets.
  t2="$work/tree2"
  mkdir -p "$t2/packaging/openwrt/scripts" "$t2/packaging/openwrt/keys" "$t2/hub/installer"
  cp "$here/pins.sh" "$here/check-keys.sh" "$t2/packaging/openwrt/scripts/"
  cp "$work/k/omniviewplus-usign.pub" "$work/k/omniviewplus-apk.pem" "$t2/packaging/openwrt/keys/"
  printf "FEED_USIGN_SHA256='%s'\nFEED_APK_SHA256='%s'\n" "$zeros" "$zeros" >"$t2/hub/installer/install.sh"
  sh "$t2/packaging/openwrt/scripts/pins.sh" print | sed -n '/^with:$/{n;p;n;p;}' >"$work/pins"
  cp "$work/pins" "$t2/hub/installer/install.sh"
  : >"$work/stub-env"
  OVP_OPENWRT_USIGN_KEY=$(cat "$work/k/key-build") OVP_OPENWRT_APK_KEY=$(cat "$work/k/private-key.pem") \
    stubbed sh -x "$t2/packaging/openwrt/scripts/check-keys.sh" >"$work/check.out" 2>&1 || fail "check-keys.sh: $(cat "$work/check.out")"
  grep -qx 'check-keys.sh: OK' "$work/check.out" || fail "check-keys.sh: $(cat "$work/check.out")"
  nokeys "$work/check.out"
  if grep -q OVP_OPENWRT_ "$work/stub-env"; then fail "check-keys.sh passed the secrets on to docker"; fi
  nokeys "$work/stub-env"
  openssl ecparam -name prime256v1 -genkey -noout >"$work/other.pem" 2>/dev/null
  if OVP_OPENWRT_USIGN_KEY=$(cat "$work/k/key-build") OVP_OPENWRT_APK_KEY=$(cat "$work/other.pem") \
    stubbed sh "$t2/packaging/openwrt/scripts/check-keys.sh" 2>"$work/err"; then fail "check-keys.sh accepted an unrelated apk key"; fi
  grep -q 'OVP_OPENWRT_APK_KEY does not belong' "$work/err" || fail "check-keys.sh: wrong reason: $(cat "$work/err")"
  ok "gen-keys.sh, check-keys.sh (docker stub)"
else
  echo "skip gen-keys.sh, check-keys.sh (docker stub): no openssl"
fi

# --- sdk-build.sh with a docker stub: the build container gets no key, the
# signing container gets only the series' key on standard input and sees only
# the index; the checks before the build and of what comes out.
sb="$work/sb"
mkdir -p "$sb/bin" "$sb/src/omniviewplus-agent/test" "$sb/src/luci-app-omniviewplus" "$sb/src/omniviewplus-agent-clients" "$sb/dl"
echo 'fake agent archive' >"$sb/dl/ovp-agent_1.2.3_linux_amd64.tar.gz"
sbhash=$(sha256sum "$sb/dl/ovp-agent_1.2.3_linux_amd64.tar.gz" | cut -d ' ' -f 1)
printf 'PKG_VERSION:=1.2.3\nPKG_RELEASE:=1\nOVP_HASH_amd64:=%s\nOVP_HASH_arm64:=%064d\n' "$sbhash" 0 >"$sb/src/omniviewplus-agent/Makefile"
printf 'PKG_VERSION:=1.2.3\n' >"$sb/src/luci-app-omniviewplus/Makefile"
printf 'PKG_VERSION:=1.2.3\n' >"$sb/src/omniviewplus-agent-clients/Makefile"
cat >"$sb/bin/docker" <<'STUB'
#!/bin/sh
# docker stub. "run" with --network none is the signing container: it
# records its standard input and its mount's contents and writes the signed
# index. Any other "run" is the build container: it writes the packages and
# the unsigned index into the /builder/bin mount. Every call records its
# arguments and whether a key is in docker's environment.
printf '%s\n' "$*" >>"$OVP_STUB_ARGS"
case "$1" in
  context) echo "${OVP_STUB_ENDPOINT:-unix:///var/run/docker.sock}" ;;
  run)
    echo "env KEY_BUILD=${KEY_BUILD:+set} PRIVATE_KEY=${PRIVATE_KEY:+set}" >>"$OVP_STUB_ENV"
    case " $* " in
      *' --network none '*)
        cat >"$OVP_STUB_STDIN"
        sign=''
        for a in "$@"; do
          case "$a" in *:/sign) sign=${a%:/sign} ;; esac
        done
        ls -A "$sign" >"$OVP_STUB_SIGNDIR"
        [ -z "${OVP_STUB_SIGNFAIL:-}" ] || exit 1
        if [ -f "$sign/Packages" ]; then
          out="$sign/Packages.sig"
          echo sig >"$out"
        else
          out="$sign/packages.adb"
          echo signed >>"$out"
        fi
        # The key's bytes, without its comment line, in the signed index.
        [ -z "${OVP_STUB_LEAK_BYTES:-}" ] || sed -n 2p "$OVP_STUB_STDIN" >>"$out"
        if [ -n "${OVP_STUB_SIGN_SYMLINK:-}" ]; then
          rm -f "$out"
          ln -s /etc/passwd "$out"
        fi
        ;;
      *)
        bin=''
        feed=''
        for a in "$@"; do
          case "$a" in
            *:/builder/bin) bin=${a%:/builder/bin} ;;
            *:/feed:ro) feed=${a%:/feed:ro} ;;
          esac
        done
        if [ -e "$feed/omniviewplus-agent/test" ]; then
          echo "stub: the package tests reached the feed" >&2
          exit 1
        fi
        [ -z "${OVP_STUB_FAIL:-}" ] || exit 1
        d="$bin/packages/$OVP_STUB_ARCH/omniviewplus"
        mkdir -p "$d"
        if [ "$OVP_STUB_FORMAT" = ipk ]; then
          : >"$d/omniviewplus-agent_1.2.3-r1_x86_64.ipk"
          : >"$d/luci-app-omniviewplus_1.2.3-r1_all.ipk"
          : >"$d/luci-i18n-omniviewplus-zh-cn_1.2.3_all.ipk"
          [ -n "${OVP_STUB_NOCLIENTS:-}" ] || : >"$d/omniviewplus-agent-clients_1.2.3-r1_all.ipk"
          [ -n "${OVP_STUB_NOINDEX:-}" ] || echo 'Package: omniviewplus-agent' >"$d/Packages"
        else
          : >"$d/omniviewplus-agent-1.2.3-r1.apk"
          : >"$d/luci-app-omniviewplus-1.2.3-r1.apk"
          : >"$d/luci-i18n-omniviewplus-zh-cn-1.2.3.apk"
          [ -n "${OVP_STUB_NOCLIENTS:-}" ] || : >"$d/omniviewplus-agent-clients-1.2.3-r1.apk"
          [ -n "${OVP_STUB_NOINDEX:-}" ] || echo adb >"$d/packages.adb"
        fi
        [ -z "${OVP_STUB_LEAK:-}" ] || echo key >"$d/key-build"
        [ -z "${OVP_STUB_SYMLINK:-}" ] || ln -s /etc/passwd "$d/omniviewplus-agent.link"
        ;;
    esac
    ;;
  *) exit 1 ;;
esac
STUB
chmod 755 "$sb/bin/docker"
sbkey_usign='untrusted comment: test secret key
RWRCSwAAAAtestusignsecretkeybytes'
sbkey_apk='-----BEGIN EC PRIVATE KEY-----
testecprivatekeybytes
-----END EC PRIVATE KEY-----'
# sdkb OUT SERIES [ARCH] runs sdk-build.sh with both keys set and tracing on.
sdkb() {
  : >"$sb/args"
  : >"$sb/env"
  : >"$sb/stdin"
  : >"$sb/signdir"
  PATH="$sb/bin:$PATH" OVP_STUB_ARGS="$sb/args" OVP_STUB_ENV="$sb/env" OVP_STUB_STDIN="$sb/stdin" \
    OVP_STUB_SIGNDIR="$sb/signdir" KEY_BUILD="$sbkey_usign" PRIVATE_KEY="$sbkey_apk" \
    sh -x "$here/sdk-build.sh" "$2" "${3:-x86_64}" "$sb/src" "$sb/dl" "$1"
}
# sbnokeys FILE: FILE holds no part of either key.
sbnokeys() {
  if grep -q -e testusignsecretkeybytes -e testecprivatekeybytes "$1"; then fail "a key appeared in $1"; fi
}
# sbruns: the build run first, then the signing run, nothing else; their
# docker options (before the image) in $sb/build-opts and $sb/sign-opts.
sbruns() {
  grep '^run ' "$sb/args" >"$sb/runs"
  [ "$(wc -l <"$sb/runs" | tr -d ' ')" = 2 ] || fail "sdk-build.sh: want two docker runs: $(cat "$sb/runs")"
  sed -n '1s/^run \(.*\) openwrt\/sdk:.*/\1/p' "$sb/runs" >"$sb/build-opts"
  sed -n '2s/^run \(.*\) openwrt\/sdk:.*/\1/p' "$sb/runs" >"$sb/sign-opts"
  if [ ! -s "$sb/build-opts" ] || [ ! -s "$sb/sign-opts" ]; then fail "sdk-build.sh: unexpected docker runs: $(cat "$sb/runs")"; fi
  for o in build sign; do
    if grep -q -E -- '(^| )(-e|--env|--env-file)( |=|$)' "$sb/$o-opts"; then
      fail "sdk-build.sh passed an environment variable to the $o container: $(cat "$sb/$o-opts")"
    fi
  done
  if grep -q -E -- '(^| )(-i|--interactive)( |$)' "$sb/build-opts"; then
    fail "the build container gets standard input: $(cat "$sb/build-opts")"
  fi
  for o in '--rm' '-i' '--network none' '--read-only' '--mount type=volume,dst=/builder,readonly' \
    '--log-driver none' '--cap-drop ALL' '--security-opt no-new-privileges' '--entrypoint /bin/sh'; do
    case " $(cat "$sb/sign-opts") " in
      *" $o "*) ;;
      *) fail "the signing container lacks $o: $(cat "$sb/sign-opts")" ;;
    esac
  done
  [ "$(grep -o -- ' -v ' "$sb/sign-opts" | wc -l | tr -d ' ')" = 1 ] || fail "the signing container has more than one mount: $(cat "$sb/sign-opts")"
  grep -qx 'env KEY_BUILD= PRIVATE_KEY=' "$sb/env" || fail "a key was in docker's environment: $(cat "$sb/env")"
  [ "$(grep -c -v -x 'env KEY_BUILD= PRIVATE_KEY=' "$sb/env" || true)" = 0 ] || fail "a key was in docker's environment: $(cat "$sb/env")"
}
OVP_STUB_ARCH=x86_64 OVP_STUB_FORMAT=ipk sdkb "$sb/out1" 24.10 >"$sb/log" 2>&1 || fail "sdk-build.sh 24.10: $(cat "$sb/log")"
for f in omniviewplus-agent_1.2.3-r1_x86_64.ipk luci-app-omniviewplus_1.2.3-r1_all.ipk luci-i18n-omniviewplus-zh-cn_1.2.3_all.ipk \
  omniviewplus-agent-clients_1.2.3-r1_all.ipk Packages Packages.sig; do
  [ -f "$sb/out1/$f" ] || fail "sdk-build.sh 24.10 did not copy $f"
done
sbruns
[ "$(cat "$sb/stdin")" = "$sbkey_usign" ] || fail "the 24.10 signing container did not get exactly KEY_BUILD on standard input"
[ "$(cat "$sb/signdir")" = Packages ] || fail "the 24.10 signing container saw more than Packages: $(cat "$sb/signdir")"
grep -q 'usign -S -m Packages -s - -x Packages.sig' "$sb/args" || fail "the 24.10 signing container does not run usign on Packages"
grep -q 'openwrt/sdk:x86_64-v24.10.8@sha256:' "$sb/build-opts" "$sb/runs" || fail "sdk-build.sh did not use the pinned SDK image: $(cat "$sb/runs")"
sbnokeys "$sb/args"
sbnokeys "$sb/log"
OVP_STUB_ARCH=x86_64 OVP_STUB_FORMAT=apk sdkb "$sb/out2" 25.12 >"$sb/log" 2>&1 || fail "sdk-build.sh 25.12: $(cat "$sb/log")"
grep -qx signed "$sb/out2/packages.adb" || fail "sdk-build.sh 25.12 did not copy the signed packages.adb"
sbruns
[ "$(cat "$sb/stdin")" = "$sbkey_apk" ] || fail "the 25.12 signing container did not get exactly PRIVATE_KEY on standard input"
[ "$(cat "$sb/signdir")" = packages.adb ] || fail "the 25.12 signing container saw more than packages.adb: $(cat "$sb/signdir")"
grep -q 'apk adbsign --allow-untrusted --reset-signatures --sign-key /tmp/key packages.adb' "$sb/args" ||
  fail "the 25.12 signing container does not run apk adbsign on packages.adb"
sbnokeys "$sb/args"
sbnokeys "$sb/log"
# expect_sb OUT REASON SERIES [ARCH]: sdk-build.sh fails for REASON and
# creates no OUT.
expect_sb() {
  sbout=$1
  reason=$2
  shift 2
  existed=0
  [ ! -e "$sbout" ] || existed=1
  if OVP_STUB_ARCH=x86_64 OVP_STUB_FORMAT=ipk sdkb "$sbout" "$@" >"$sb/log" 2>&1; then
    fail "sdk-build.sh did not fail: $reason"
  fi
  grep -q -- "$reason" "$sb/log" || fail "sdk-build.sh: wrong reason, want '$reason': $(cat "$sb/log")"
  [ "$existed" = 1 ] || [ ! -e "$sbout" ] || fail "sdk-build.sh left $sbout after: $reason"
  sbnokeys "$sb/log"
}
expect_sb "$sb/x" 'SERIES must be 24.10 or 25.12' 23.05
expect_sb "$sb/x" 'is not a line of' 24.10 arm_cortex-a9
expect_sb "$sb/x" 'ARCH must be' 24.10 '../x86_64'
expect_sb "$sb/out1" 'already exists' 24.10
OVP_STUB_LEAK=1 expect_sb "$sb/x" 'looks like a private key' 24.10
OVP_STUB_LEAK_BYTES=1 expect_sb "$sb/x" 'holds the signing key' 24.10
OVP_STUB_NOINDEX=1 expect_sb "$sb/x" 'the SDK wrote no index Packages' 24.10
OVP_STUB_NOCLIENTS=1 expect_sb "$sb/x" 'the SDK built no omniviewplus-agent-clients .ipk' 24.10
[ ! -s "$sb/stdin" ] || fail "sdk-build.sh sent the key although the build lacked a package"
mv "$sb/src/omniviewplus-agent-clients/Makefile" "$sb/src/omniviewplus-agent-clients/Makefile.off"
expect_sb "$sb/x" 'has no omniviewplus-agent-clients/Makefile' 24.10
mv "$sb/src/omniviewplus-agent-clients/Makefile.off" "$sb/src/omniviewplus-agent-clients/Makefile"
[ ! -s "$sb/stdin" ] || fail "sdk-build.sh sent the key although the build wrote no index"
OVP_STUB_FAIL=1 expect_sb "$sb/x" 'the SDK build failed' 24.10
[ ! -s "$sb/stdin" ] || fail "sdk-build.sh sent the key after a failed build"
OVP_STUB_SIGNFAIL=1 expect_sb "$sb/x" 'signing failed' 24.10
# Nothing the containers wrote may lead the host elsewhere.
if ln -s /etc/passwd "$work/symlink-probe" 2>/dev/null; then
  rm "$work/symlink-probe"
  OVP_STUB_SYMLINK=1 expect_sb "$sb/x" 'is not a regular file' 24.10
  [ ! -s "$sb/stdin" ] || fail "sdk-build.sh sent the key although the build output had a symlink"
  OVP_STUB_SIGN_SYMLINK=1 expect_sb "$sb/x" 'the signing container wrote a symlink' 24.10
fi
OVP_STUB_ENDPOINT=tcp://192.0.2.1:2375 expect_sb "$sb/x" 'use a local one' 24.10
if grep -q '^run' "$sb/args"; then fail "sdk-build.sh ran docker with a remote daemon"; fi
# Without the key of its series, docker is not even asked.
: >"$sb/args"
if PATH="$sb/bin:$PATH" OVP_STUB_ARGS="$sb/args" OVP_STUB_ENV="$sb/env" OVP_STUB_STDIN="$sb/stdin" \
  OVP_STUB_SIGNDIR="$sb/signdir" KEY_BUILD='' PRIVATE_KEY="$sbkey_apk" \
  sh "$here/sdk-build.sh" 24.10 x86_64 "$sb/src" "$sb/dl" "$sb/x" 2>"$sb/err"; then
  fail "sdk-build.sh ran without KEY_BUILD"
fi
grep -q 'KEY_BUILD (the usign secret key) is empty' "$sb/err" || fail "sdk-build.sh: wrong reason: $(cat "$sb/err")"
[ ! -s "$sb/args" ] || fail "sdk-build.sh called docker without KEY_BUILD"
# The SDK takes whatever it finds in dl/ unchecked, so the archives are
# checked against the agent Makefile first.
echo 'other bytes' >"$sb/dl/ovp-agent_1.2.3_linux_amd64.tar.gz"
expect_sb "$sb/x" 'does not match OVP_HASH_amd64' 24.10
echo 'fake agent archive' >"$sb/dl/ovp-agent_1.2.3_linux_amd64.tar.gz"
: >"$sb/dl/ovp-agent_1.2.4_linux_amd64.tar.gz"
expect_sb "$sb/x" 'is not an archive of version 1.2.3' 24.10
rm "$sb/dl/ovp-agent_1.2.4_linux_amd64.tar.gz"
: >"$sb/dl/ovp-agent_1.2.3_linux_mips.tar.gz"
expect_sb "$sb/x" 'has no OVP_HASH_mips' 24.10
rm "$sb/dl/ovp-agent_1.2.3_linux_mips.tar.gz"
# The images get the key, so they must be pinned by digest: every line of
# targets.txt is, and a line images.sh does not pin is refused.
# shellcheck source=../omniviewplus-agent/test/images.sh disable=SC1091
. "$here/../omniviewplus-agent/test/images.sh"
while read -r series sdk arch rest || [ -n "$series" ]; do
  case "$series" in '' | '#'*) continue ;; esac
  img=$(sdk_image "$sdk" "$arch" 2>/dev/null)
  printf '%s\n' "$img" | grep -Eq "^openwrt/sdk:$arch-v$sdk@sha256:[0-9a-f]{64}\$" ||
    fail "images.sh does not pin the SDK image of $series $arch by digest: $img"
done <"$here/../targets.txt"
tt="$work/sbtree/packaging/openwrt"
mkdir -p "$tt/scripts" "$tt/omniviewplus-agent/test"
cp "$here/sdk-build.sh" "$tt/scripts/"
cp "$here/../omniviewplus-agent/test/images.sh" "$tt/omniviewplus-agent/test/"
printf '24.10 24.10.8 x86_64\n24.10 24.10.8 mipsel_74kc\n' >"$tt/targets.txt"
: >"$sb/args"
if PATH="$sb/bin:$PATH" OVP_STUB_ARGS="$sb/args" OVP_STUB_ENV="$sb/env" OVP_STUB_STDIN="$sb/stdin" \
  OVP_STUB_SIGNDIR="$sb/signdir" KEY_BUILD="$sbkey_usign" \
  sh "$tt/scripts/sdk-build.sh" 24.10 mipsel_74kc "$sb/src" "$sb/dl" "$sb/x" >"$sb/log" 2>&1; then
  fail "sdk-build.sh used an SDK image without a digest"
fi
grep -q 'is not pinned by digest' "$sb/log" || fail "sdk-build.sh: wrong reason: $(cat "$sb/log")"
if grep -q '^run' "$sb/args"; then fail "sdk-build.sh ran an SDK image without a digest"; fi
ok "sdk-build.sh (docker stub)"

# --- verify-feed.sh with a docker stub: the host-side checks, the
# containers it starts, and that a failing verification fails it.
vf="$work/vf"
mkdir -p "$vf/bin" "$vf/keys" "$vf/feed/24.10/x86_64" "$vf/feed/24.10/mips_24kc" "$vf/feed/25.12/x86_64"
echo pub >"$vf/keys/omniviewplus-usign.pub"
echo pem >"$vf/keys/omniviewplus-apk.pem"
for a in x86_64 mips_24kc; do
  d="$vf/feed/24.10/$a"
  printf 'Package: omniviewplus-agent\nArchitecture: %s\n' "$a" >"$d/Packages"
  gzip -9nc "$d/Packages" >"$d/Packages.gz"
  echo sig >"$d/Packages.sig"
done
echo adb >"$vf/feed/25.12/x86_64/packages.adb"
cp "$vf/keys/"* "$vf/feed/"
cat >"$vf/bin/docker" <<'STUB'
#!/bin/sh
# docker stub for verify-feed.sh: records the arguments; a run fails when
# OVP_STUB_VERIFY_FAIL names the series mounted at /feed.
printf '%s\n' "$*" >>"$OVP_STUB_ARGS"
[ "$1" = run ] || exit 1
for a in "$@"; do
  case "$a" in */24.10:/feed:ro) s=24.10 ;; */25.12:/feed:ro) s=25.12 ;; esac
done
[ "${OVP_STUB_VERIFY_FAIL:-}" != "$s" ] || exit 1
echo "ok   $s (stub)"
STUB
chmod 755 "$vf/bin/docker"
vfy() {
  : >"$vf/args"
  PATH="$vf/bin:$PATH" OVP_STUB_ARGS="$vf/args" sh "$here/verify-feed.sh" "$@"
}
vfy "$vf/feed" "$vf/keys" 3 >"$vf/log" 2>&1 || fail "verify-feed.sh: $(cat "$vf/log")"
grep -qx 'verify-feed.sh: 3 indexes verified' "$vf/log" || fail "verify-feed.sh: $(cat "$vf/log")"
[ "$(grep -c '^run ' "$vf/args")" = 2 ] || fail "verify-feed.sh: want one container per series: $(cat "$vf/args")"
grep -q 'openwrt/sdk:x86_64-v24.10.8@sha256:' "$vf/args" || fail "verify-feed.sh: not the pinned 24.10 image: $(cat "$vf/args")"
grep -q 'openwrt/sdk:x86_64-v25.12.6@sha256:' "$vf/args" || fail "verify-feed.sh: not the pinned 25.12 image: $(cat "$vf/args")"
# shellcheck disable=SC2016 # literal container script
grep -q 'usign -V -q -m "$d/Packages" -p /keys/omniviewplus-usign.pub -x "$d/Packages.sig"' "$vf/args" ||
  fail "verify-feed.sh: no usign verification: $(cat "$vf/args")"
# shellcheck disable=SC2016 # literal container script
grep -q 'apk verify --keys-dir /keys "$d/packages.adb"' "$vf/args" || fail "verify-feed.sh: no apk verification: $(cat "$vf/args")"
grep '^run ' "$vf/args" | while IFS= read -r l; do
  for o in '--rm' '--network none' '--read-only' '--mount type=volume,dst=/builder,readonly' '--log-driver none' \
    '--cap-drop ALL' '--security-opt no-new-privileges' ':/feed:ro' ':/keys:ro'; do
    case "$l" in *"$o"*) ;; *) fail "verify-feed.sh container lacks $o: $l" ;; esac
  done
done
# expect_vf REASON ARGS...: verify-feed.sh fails for REASON.
expect_vf() {
  reason=$1
  shift
  if vfy "$@" >"$vf/log" 2>&1; then fail "verify-feed.sh did not fail: $reason"; fi
  grep -q -- "$reason" "$vf/log" || fail "verify-feed.sh: wrong reason, want '$reason': $(cat "$vf/log")"
}
expect_vf '3 feed directories, want 16' "$vf/feed" "$vf/keys" 16
OVP_STUB_VERIFY_FAIL=24.10 expect_vf 'a 24.10 index is not signed with' "$vf/feed" "$vf/keys"
OVP_STUB_VERIFY_FAIL=25.12 expect_vf 'a 25.12 index is not signed with' "$vf/feed" "$vf/keys"
cp "$vf/feed/24.10/mips_24kc/Packages.gz" "$vf/gz"
printf 'Package: evil\n' | gzip -9nc >"$vf/feed/24.10/mips_24kc/Packages.gz"
expect_vf 'Packages.gz does not decompress to Packages' "$vf/feed" "$vf/keys"
[ ! -s "$vf/args" ] || fail "verify-feed.sh started a container before the Packages.gz check"
cp "$vf/gz" "$vf/feed/24.10/mips_24kc/Packages.gz"
mv "$vf/feed/24.10/x86_64/Packages.sig" "$vf/sig"
expect_vf 'has no Packages.sig' "$vf/feed" "$vf/keys"
mv "$vf/sig" "$vf/feed/24.10/x86_64/Packages.sig"
ln -s /etc/passwd "$vf/feed/25.12/x86_64/link" 2>/dev/null && {
  expect_vf 'holds symlinks' "$vf/feed" "$vf/keys"
  rm "$vf/feed/25.12/x86_64/link"
}
mkdir "$vf/feed/23.05"
expect_vf 'unexpected entry' "$vf/feed" "$vf/keys"
rmdir "$vf/feed/23.05"
mkdir "$vf/privkeys"
echo pub >"$vf/privkeys/omniviewplus-usign.pub"
printf -- '-----BEGIN EC PRIVATE KEY-----\nx\n-----END EC PRIVATE KEY-----\n' >"$vf/privkeys/omniviewplus-apk.pem"
expect_vf 'looks like a private key' "$vf/feed" "$vf/privkeys"
vfy "$vf/feed" "$vf/keys" >/dev/null 2>&1 || fail "verify-feed.sh fails on the restored feed"
ok "verify-feed.sh (docker stub)"

# --- the release's OpenWrt file count: assemble-feed.sh on every line of
# targets.txt, as release.yml does, gives one agent package per build and one
# luci-app, one luci-i18n (PKG_PO_VERSION is the release version) and one
# omniviewplus-agent-clients package per series, plus openwrt-feed.tar.gz.
# shellcheck disable=SC2016 # a literal $(PKG_VERSION)
grep -qx 'PKG_PO_VERSION:=$(PKG_VERSION)' "$here/../luci-app-omniviewplus/Makefile" ||
  fail "luci-app-omniviewplus/Makefile does not set PKG_PO_VERSION to PKG_VERSION"
po_line=$(grep -n '^PKG_PO_VERSION:=' "$here/../luci-app-omniviewplus/Makefile" | cut -d: -f1)
mk_line=$(grep -n 'luci\.mk$' "$here/../luci-app-omniviewplus/Makefile" | cut -d: -f1)
[ "$po_line" -lt "$mk_line" ] || fail "PKG_PO_VERSION must come before the luci.mk include"
fa="$work/fa"
mkdir -p "$fa/art"
builds=0
series_seen=''
while read -r series sdk arch rest || [ -n "$series" ]; do
  case "$series" in '' | '#'*) continue ;; esac
  d="$fa/art/pkgs-$series-$arch"
  mkdir -p "$d"
  if [ "$series" = 24.10 ]; then
    for f in Packages Packages.gz Packages.sig "omniviewplus-agent_1.2.3-r1_$arch.ipk" \
      luci-app-omniviewplus_1.2.3-r1_all.ipk luci-i18n-omniviewplus-zh-cn_1.2.3_all.ipk \
      omniviewplus-agent-clients_1.2.3-r1_all.ipk; do
      echo "$arch $f" >"$d/$f"
    done
  else
    for f in packages.adb omniviewplus-agent-1.2.3-r1.apk luci-app-omniviewplus-1.2.3-r1.apk \
      luci-i18n-omniviewplus-zh-cn-1.2.3.apk omniviewplus-agent-clients-1.2.3-r1.apk; do
      echo "$arch $f" >"$d/$f"
    done
  fi
  builds=$((builds + 1))
  case " $series_seen " in *" $series "*) ;; *) series_seen="$series_seen $series" ;; esac
done <"$here/../targets.txt"
# shellcheck disable=SC2086 # one series per word
nseries=$(printf '%s\n' $series_seen | grep -c .)
sh "$here/assemble-feed.sh" "$fa/art" "$work/keys" "$fa/out" >/dev/null
files=$(($(find "$fa/out/assets" -type f | wc -l) + 1))
[ "$files" -eq $((builds + 3 * nseries + 1)) ] ||
  fail "$files OpenWrt release files for $builds builds in $nseries series, want $((builds + 3 * nseries + 1))"
for s in $series_seen; do
  [ "$(find "$fa/out/assets" -name "openwrt-${s}_luci-i18n-*" | wc -l)" -eq 1 ] || fail "not one luci-i18n asset for $s"
  [ "$(find "$fa/out/assets" -name "openwrt-${s}_luci-app-*" | wc -l)" -eq 1 ] || fail "not one luci-app asset for $s"
  [ "$(find "$fa/out/assets" -name "openwrt-${s}_omniviewplus-agent-clients[-_]*" | wc -l)" -eq 1 ] ||
    fail "not one omniviewplus-agent-clients asset for $s"
  [ "$(find "$fa/out/assets" -name "openwrt-${s}_*_omniviewplus-agent-clients*" | wc -l)" -eq 0 ] ||
    fail "omniviewplus-agent-clients named per architecture for $s"
done
# The count catches a translation package whose version differs per build.
mv "$fa/art/pkgs-24.10-mips_24kc/luci-i18n-omniviewplus-zh-cn_1.2.3_all.ipk" \
  "$fa/art/pkgs-24.10-mips_24kc/luci-i18n-omniviewplus-zh-cn_0.261212.1_all.ipk"
sh "$here/assemble-feed.sh" "$fa/art" "$work/keys" "$fa/out2" >/dev/null
[ "$(($(find "$fa/out2/assets" -type f | wc -l) + 1))" -ne $((builds + 3 * nseries + 1)) ] ||
  fail "the count did not notice a translation package with another version"
ok "OpenWrt release file count ($builds builds, $nseries series: $files files)"

# --- pins.sh (only once the maintainer has generated the keys, Task 8)
if [ -f "$here/../keys/omniviewplus-usign.pub" ] && [ -f "$here/pins.sh" ]; then
  sh "$here/pins.sh" check
  ok "pins.sh"
else
  echo "skip pins.sh: packaging/openwrt/keys/ has no keys yet"
fi

echo "test.sh: PASS"
