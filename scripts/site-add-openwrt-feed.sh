#!/bin/sh
# Adds the OpenWrt package feed to the built site: downloads
# openwrt-feed.tar.gz from the published full release with the highest
# version that has one (scripts/release-version.sh: a backport such as
# v0.4.9, made after v0.5.0, never replaces v0.5.0's feed), checks
# it against that release's SHA256SUMS, and unpacks it to DIST/openwrt/
# (phase 3 spec, section 3.3). Used by .github/workflows/site.yml.
# Needs gh (with GH_TOKEN), sha256sum, tar and GITHUB_REPOSITORY.
# Usage: site-add-openwrt-feed.sh DIST
#
# If no release has the asset yet, the script only warns and leaves DIST as it
# is. Anything wrong with an asset that does exist (no checksum line, a
# mismatch, an unsafe archive) fails the run: a bad feed is never deployed and
# is never silently replaced by an older one.
set -eu

fail() {
  echo "site-add-openwrt-feed.sh: $*" >&2
  exit 1
}

[ $# -eq 1 ] || fail "usage: site-add-openwrt-feed.sh DIST"
dist=$1
repo=${GITHUB_REPOSITORY:-}
[ -n "$repo" ] || fail "GITHUB_REPOSITORY is not set"
[ -d "$dist" ] || fail "$dist is not a directory"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# The newest release may still be waiting for its feed, so look further back.
# The list is in creation order; release-version.sh sorts it by version and
# drops every tag that is not a full release.
tags=$(gh release list --repo "$repo" --limit 30 --exclude-drafts --exclude-pre-releases --json tagName --jq '.[].tagName') ||
  fail "cannot list the releases of $repo"
tags=$(printf '%s\n' "$tags" | sh "$(dirname "$0")/release-version.sh" sort)
found=''
for tag in $tags; do
  names=$(gh release view "$tag" --repo "$repo" --json assets --jq '.assets[].name') ||
    fail "cannot read the assets of release $tag"
  if printf '%s\n' "$names" | grep -qx 'openwrt-feed.tar.gz'; then
    found=$tag
    break
  fi
done
if [ -z "$found" ]; then
  echo "::warning::no release has openwrt-feed.tar.gz yet; the site is deployed without /openwrt/"
  exit 0
fi

mkdir "$work/dl"
gh release download "$found" --repo "$repo" --pattern openwrt-feed.tar.gz --pattern SHA256SUMS --dir "$work/dl" >/dev/null ||
  fail "cannot download openwrt-feed.tar.gz and SHA256SUMS of $found"
archive="$work/dl/openwrt-feed.tar.gz"
[ -f "$archive" ] || fail "release $found has no openwrt-feed.tar.gz"
[ -f "$work/dl/SHA256SUMS" ] || fail "release $found has no SHA256SUMS, so openwrt-feed.tar.gz cannot be verified"

# Verify before anything reads the archive: exactly one checksum line for it.
grep -E '^[0-9a-f]{64}  openwrt-feed\.tar\.gz$' "$work/dl/SHA256SUMS" >"$work/line" || true
[ "$(wc -l <"$work/line" | tr -d ' ')" -eq 1 ] ||
  fail "SHA256SUMS of $found must have exactly one line for openwrt-feed.tar.gz"
want=$(cut -d ' ' -f 1 "$work/line")
have=$(sha256sum "$archive" | cut -d ' ' -f 1)
[ "$want" = "$have" ] || fail "openwrt-feed.tar.gz of $found does not match its SHA256SUMS line"

# Only regular files and directories (the type is the first character of the
# verbose listing: '-' or 'd'; a symlink is 'l', a hard link 'h'), all below
# openwrt/, with no absolute path and no '..' component.
tar -tzf "$archive" >"$work/names" || fail "openwrt-feed.tar.gz of $found is not a tar.gz archive"
tar -tvzf "$archive" | cut -c1 >"$work/types" || fail "cannot list openwrt-feed.tar.gz of $found"
[ "$(wc -l <"$work/names" | tr -d ' ')" -eq "$(wc -l <"$work/types" | tr -d ' ')" ] ||
  fail "openwrt-feed.tar.gz of $found has an entry name that cannot be checked"
[ -s "$work/names" ] || fail "openwrt-feed.tar.gz of $found is empty"
if grep -qvE '^[-d]$' "$work/types"; then
  fail "openwrt-feed.tar.gz of $found has entries that are not regular files or directories (links?)"
fi
while IFS= read -r name; do
  case "$name" in
    /* | ../* | */../* | */.. | .. | *\\*) fail "openwrt-feed.tar.gz of $found has an unsafe path" ;;
    openwrt | openwrt/*) ;;
    *) fail "openwrt-feed.tar.gz of $found has paths outside openwrt/" ;;
  esac
done <"$work/names"

# Unpack next to the checks, then move into place, so a failed extraction
# leaves DIST untouched.
mkdir "$work/x"
tar -xzf "$archive" -C "$work/x" --no-same-owner --no-same-permissions
[ -d "$work/x/openwrt" ] || fail "openwrt-feed.tar.gz of $found has no openwrt/ directory"
# Defence in depth (some tar implementations list a hard link like a file).
if [ -n "$(find "$work/x" \( ! -type f ! -type d \) -o \( -type f -links +1 \) | head -n 1)" ]; then
  fail "openwrt-feed.tar.gz of $found unpacked to links or special files"
fi
rm -rf "$dist/openwrt"
mv "$work/x/openwrt" "$dist/openwrt"
echo "site-add-openwrt-feed.sh: added the feed of $found ($(find "$dist/openwrt" -type f | wc -l | tr -d ' ') files)"
