#!/bin/sh
# Tests scripts/site-add-openwrt-feed.sh with a fake gh.
# Run: sh scripts/test-site-add-openwrt-feed.sh
set -eu

here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

fail() {
  echo "test-site-add-openwrt-feed: FAIL: $*" >&2
  exit 1
}

mkdir -p "$work/bin" "$work/assets" "$work/src/openwrt/24.10/x86_64" "$work/dist"
echo pkg >"$work/src/openwrt/24.10/x86_64/Packages"

cat >"$work/bin/gh" <<'EOF2'
#!/bin/sh
# Fake gh over the directory tree $FAKE_ASSETS/TAG/NAME. "release list" prints
# $FAKE_TAGS; "release view TAG" prints the asset names; "release download TAG
# --pattern P ... --dir D" copies the matching files or fails like gh does.
case "$1 $2" in
  "release list")
    # shellcheck disable=SC2086 # one tag per word
    printf '%s\n' $FAKE_TAGS
    ;;
  "release view")
    ls "$FAKE_ASSETS/$3" 2>/dev/null || true
    ;;
  "release download")
    tag=$3
    dir=''
    pats=''
    while [ $# -gt 0 ]; do
      [ "$1" = --dir ] && dir=$2
      [ "$1" = --pattern ] && pats="$pats $2"
      shift
    done
    n=0
    for p in $pats; do
      [ -f "$FAKE_ASSETS/$tag/$p" ] || continue
      cp "$FAKE_ASSETS/$tag/$p" "$dir/"
      n=1
    done
    [ "$n" = 1 ] || {
      echo "no assets match the file pattern" >&2
      exit 1
    }
    ;;
  *)
    echo "fake gh: unexpected arguments: $*" >&2
    exit 2
    ;;
esac
EOF2
chmod 755 "$work/bin/gh"
PATH="$work/bin:$PATH"
GITHUB_REPOSITORY=tsix2019/omniviewplus
FAKE_ASSETS="$work/assets"
export PATH GITHUB_REPOSITORY FAKE_ASSETS

# mkrel TAG ARCHIVE: release TAG with the archive and a matching SHA256SUMS.
mkrel() {
  mkdir -p "$work/assets/$1"
  cp "$2" "$work/assets/$1/openwrt-feed.tar.gz"
  (cd "$work/assets/$1" && echo "$(sha256sum openwrt-feed.tar.gz | cut -d ' ' -f 1)  openwrt-feed.tar.gz" >SHA256SUMS)
}

# expect_refused TAG WHAT REASON: the script must fail with a message matching
# REASON and leave dist as it was.
expect_refused() {
  echo old >"$work/dist/marker"
  if FAKE_TAGS="$1" sh "$here/site-add-openwrt-feed.sh" "$work/dist" >"$work/out" 2>&1; then
    fail "accepted $2: $(cat "$work/out")"
  fi
  grep -q "$3" "$work/out" || fail "$2 was refused for another reason: $(cat "$work/out")"
  [ "$(cat "$work/dist/marker")" = old ] || fail "$2 changed dist"
  [ ! -e "$work/dist/openwrt" ] || fail "$2 left openwrt/ in dist"
  if [ -e "$work/dist/index.html" ] || [ -e "$work/dist/evil" ]; then fail "$2 unpacked something"; fi
  echo "ok   refuses $2"
}

tar -czf "$work/good.tar.gz" -C "$work/src" openwrt
mkrel v0.5.0 "$work/good.tar.gz"
mkdir -p "$work/assets/v0.5.1" # a newer release without the feed yet

# The newest release has no feed yet: the one before it is used.
FAKE_TAGS='v0.5.1 v0.5.0' sh "$here/site-add-openwrt-feed.sh" "$work/dist" >"$work/out" || fail "the script failed: $(cat "$work/out")"
grep -q 'added the feed of v0.5.0' "$work/out" || fail "wrong release: $(cat "$work/out")"
[ "$(cat "$work/dist/openwrt/24.10/x86_64/Packages")" = pkg ] || fail "the feed was not unpacked"
echo "ok   uses the newest release that has a feed"

# A backport (v0.4.9, created after v0.5.0, so listed first) never replaces
# the feed of a higher version.
mkrel v0.4.9 "$work/good.tar.gz"
rm -rf "$work/dist/openwrt"
FAKE_TAGS='v0.4.9 v0.5.1 v0.5.0' sh "$here/site-add-openwrt-feed.sh" "$work/dist" >"$work/out" || fail "the script failed: $(cat "$work/out")"
grep -q 'added the feed of v0.5.0' "$work/out" || fail "picked a backport: $(cat "$work/out")"
FAKE_TAGS='v0.4.9 v0.10.0-rc.1 junk' sh "$here/site-add-openwrt-feed.sh" "$work/dist" >"$work/out" || fail "the script failed: $(cat "$work/out")"
grep -q 'added the feed of v0.4.9' "$work/out" || fail "did not skip tags that are not full releases: $(cat "$work/out")"
echo "ok   uses the highest version, not the newest release"

# No release has a feed: warn and leave the site as it is.
rm -rf "$work/dist/openwrt"
FAKE_TAGS='v0.5.1' sh "$here/site-add-openwrt-feed.sh" "$work/dist" >"$work/out" || fail "must not fail without a feed"
grep -q '^::warning::' "$work/out" || fail "no warning: $(cat "$work/out")"
[ ! -e "$work/dist/openwrt" ] || fail "created openwrt/ without a feed"
echo "ok   no release has a feed"

# Verification against SHA256SUMS.
mkdir -p "$work/assets/v1.0.0"
cp "$work/good.tar.gz" "$work/assets/v1.0.0/openwrt-feed.tar.gz"
expect_refused v1.0.0 "a feed without SHA256SUMS" "has no SHA256SUMS"

(cd "$work/assets/v1.0.0" && echo "$(printf 'x' | sha256sum | cut -d ' ' -f 1)  other.tar.gz" >SHA256SUMS)
expect_refused v1.0.0 "a feed with no SHA256SUMS line" "exactly one line"

(cd "$work/assets/v1.0.0" && echo "$(printf 'x' | sha256sum | cut -d ' ' -f 1)  openwrt-feed.tar.gz" >SHA256SUMS)
expect_refused v1.0.0 "a feed that does not match SHA256SUMS" "does not match"

# A tampered archive after publication (checksum of the good one, other content).
mkdir -p "$work/evilsrc/openwrt"
echo evil >"$work/evilsrc/openwrt/Packages"
tar -czf "$work/assets/v1.0.0/openwrt-feed.tar.gz" -C "$work/evilsrc" openwrt
(cd "$work/assets/v1.0.0" && echo "$(sha256sum "$work/good.tar.gz" | cut -d ' ' -f 1)  openwrt-feed.tar.gz" >SHA256SUMS)
expect_refused v1.0.0 "a swapped archive" "does not match"

# Unsafe archives, each with a correct SHA256SUMS line.
mkdir -p "$work/bad"
echo x >"$work/bad/index.html"
tar -czf "$work/foreign.tar.gz" -C "$work/bad" index.html
mkrel v1.1.0 "$work/foreign.tar.gz"
expect_refused v1.1.0 "an archive with paths outside openwrt/" "outside openwrt/"

rm -rf "$work/bad" && mkdir -p "$work/bad/openwrt"
echo x >"$work/bad/openwrt/file"
ln -s /etc/passwd "$work/bad/openwrt/link"
tar -czf "$work/symlink.tar.gz" -C "$work/bad" openwrt
mkrel v1.2.0 "$work/symlink.tar.gz"
expect_refused v1.2.0 "an archive with a symlink" "not regular files"

rm -rf "$work/bad" && mkdir -p "$work/bad/openwrt"
echo x >"$work/bad/openwrt/file"
ln "$work/bad/openwrt/file" "$work/bad/openwrt/hard"
tar -czf "$work/hardlink.tar.gz" -C "$work/bad" openwrt
mkrel v1.3.0 "$work/hardlink.tar.gz"
expect_refused v1.3.0 "an archive with a hard link" "not regular files\|links or special"

rm -rf "$work/bad" && mkdir -p "$work/bad/openwrt"
echo x >"$work/bad/openwrt/file"
tar -czf "$work/dotdot.tar.gz" -C "$work/bad" --transform 's,^openwrt/,openwrt/../evil/,' openwrt/file
mkrel v1.4.0 "$work/dotdot.tar.gz"
expect_refused v1.4.0 "an archive with a .. path" "unsafe path"

tar -czPf "$work/abs.tar.gz" -C "$work/bad" --transform "s,^openwrt/,$work/evil/," openwrt/file
mkrel v1.5.0 "$work/abs.tar.gz"
expect_refused v1.5.0 "an archive with an absolute path" "unsafe path"

printf 'not a tar' >"$work/junk.tar.gz"
mkrel v1.6.0 "$work/junk.tar.gz"
expect_refused v1.6.0 "an archive that is not a tar.gz" "not a tar.gz"

echo "test-site-add-openwrt-feed: PASS"
