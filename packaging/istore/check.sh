#!/bin/sh
# Static checks of the iStore metadata in packaging/istore/app-meta-omniviewplus
# (rules from the linkease/openwrt-app-meta README).
# Run: sh packaging/istore/check.sh
set -eu

here=$(cd "$(dirname "$0")" && pwd)
app="$here/app-meta-omniviewplus"

fail() {
  echo "istore-check: FAIL: $*" >&2
  exit 1
}

[ -f "$app/Makefile" ] || fail "missing $app/Makefile"
for v in META_TITLE META_TITLE.en META_DESCRIPTION META_DESCRIPTION.en META_AUTHOR META_DEPENDS META_ARCH \
  META_LUCI_ENTRY META_WEBSITE META_TUTORIAL META_AUTOCONF META_UCI PKG_VERSION PKG_RELEASE; do
  grep -q "^$v:=." "$app/Makefile" || fail "Makefile has no $v"
done
# The README of openwrt-app-meta has no META_TAGS: do not invent it.
if grep -q '^META_TAGS' "$app/Makefile"; then
  fail "META_TAGS is not a variable of openwrt-app-meta"
fi
# PKG_VERSION is a placeholder until SUBMITTING.md step 1; PKG_RELEASE must be a number.
grep -Eq '^PKG_VERSION:=[0-9]+(\.[0-9]+)*$' "$app/Makefile" || fail "PKG_VERSION must be dotted numbers"
grep -Eq '^PKG_RELEASE:=[0-9]+$' "$app/Makefile" || fail "PKG_RELEASE must be a number"
grep -qx 'META_DEPENDS:=+luci-app-omniviewplus +omniviewplus-agent +luci-i18n-omniviewplus-zh-cn' "$app/Makefile" ||
  fail "META_DEPENDS must list exactly the three OmniViewPlus packages, the LuCI app first"
grep -qx 'META_ARCH:=x86_64 aarch64' "$app/Makefile" || fail "istore-repo only takes x86_64 and aarch64"
grep -qx 'META_LUCI_ENTRY:=/cgi-bin/luci/admin/services/omniviewplus' "$app/Makefile" || fail "META_LUCI_ENTRY"
grep -qx 'include ../../meta.mk' "$app/Makefile" || fail "the Makefile must include ../../meta.mk"

# logo.png: a PNG of at most 256x256 pixels and 50 KB.
[ -f "$app/logo.png" ] || fail "missing logo.png"
[ "$(od -An -tx1 -N8 "$app/logo.png" | tr -d ' \n')" = 89504e470d0a1a0a ] || fail "logo.png is not a PNG"
# shellcheck disable=SC2046 # eight numbers, split on purpose
set -- $(od -An -tu1 -j16 -N8 "$app/logo.png")
width=$((($1 << 24) + ($2 << 16) + ($3 << 8) + $4))
height=$((($5 << 24) + ($6 << 16) + ($7 << 8) + $8))
if [ "$width" -gt 256 ] || [ "$height" -gt 256 ]; then fail "logo.png is ${width}x${height}, at most 256x256"; fi
size=$(wc -c <"$app/logo.png" | tr -d ' ')
[ "$size" -le 51200 ] || fail "logo.png has $size bytes, at most 51200"

[ -f "$app/config.sh" ] || fail "missing config.sh"
sh -n "$app/config.sh"
echo "istore-check: PASS"
