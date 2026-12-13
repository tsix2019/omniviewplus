#!/bin/sh
# Tests scripts/release-publish.sh with a fake gh (releases as directories)
# and a fake relsign (the "signature" is the SHA-256 of the file).
# Run: sh scripts/test-release-publish.sh
set -eu

here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

fail() {
  echo "test-release-publish: FAIL: $*" >&2
  exit 1
}

mkdir -p "$work/bin"
# Fake gh over $FAKE/<tag>/{state,assets/,tag}: state is "<draft> <prerelease>",
# tag is "<type> <sha>" of the tag ref. Every edit is appended to
# $FAKE/edits.
cat >"$work/bin/gh" <<'EOF'
#!/bin/sh
set -eu
case "$1 $2" in
  "release view")
    tag=$3
    d="$FAKE/$tag"
    [ -d "$d" ] || { echo "release not found" >&2; exit 1; }
    case "$*" in
      *"--json assets"*) ls "$d/assets" ;;
      *"--json tagName,isDraft,isPrerelease"*) echo "$tag $(cat "$d/state")" ;;
      *) echo "fake gh: unexpected: $*" >&2; exit 2 ;;
    esac
    ;;
  "release list")
    for d in "$FAKE"/*/; do
      [ -f "$d/state" ] || continue
      [ "$(cat "$d/state")" = "false false" ] && basename "$d"
    done
    true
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
    for f in "$FAKE/$tag/assets"/*; do
      [ -f "$f" ] || continue
      b=${f##*/}
      set -f
      for p in $pats; do
        # shellcheck disable=SC2254 # the pattern is a glob
        case "$b" in $p) cp "$f" "$dir/"; n=1 ;; esac
      done
      set +f
    done
    [ "$n" = 1 ] || { echo "no assets match the file pattern" >&2; exit 1; }
    ;;
  "release upload")
    tag=$3
    shift 3
    clobber=0
    for a in "$@"; do
      case "$a" in
        --clobber) clobber=1 ;;
        --repo | tsix2019/*) ;;
        *)
          b=${a##*/}
          if [ -e "$FAKE/$tag/assets/$b" ] && [ "$clobber" = 0 ]; then echo "exists: $b" >&2; exit 1; fi
          cp "$a" "$FAKE/$tag/assets/$b"
          ;;
      esac
    done
    ;;
  "release delete-asset")
    rm "$FAKE/$3/assets/$4"
    ;;
  "release edit")
    tag=$3
    echo "$*" >>"$FAKE/edits"
    pre=false
    case "$*" in *"--prerelease "* | *"--prerelease") pre=true ;; esac
    echo "false $pre" >"$FAKE/$tag/state"
    ;;
  "api repos/tsix2019/omniviewplus/git/ref/tags/"*)
    cat "$FAKE/${2##*/}/tag"
    ;;
  "api repos/tsix2019/omniviewplus/git/tags/"*)
    cat "$FAKE/objects/${2##*/}"
    ;;
  *)
    echo "fake gh: unexpected arguments: $*" >&2
    exit 2
    ;;
esac
EOF
cat >"$work/bin/relsign" <<'EOF'
#!/bin/sh
# relsign verify -in F -sig S | relsign sign -in F -out S
set -eu
case "$1" in
  verify) [ "$(cat "$5")" = "$(sha256sum <"$3" | cut -d ' ' -f 1)" ] || { echo "bad signature" >&2; exit 1; } ;;
  sign) sha256sum <"$3" | cut -d ' ' -f 1 >"$5" ;;
esac
EOF
chmod 755 "$work/bin/gh" "$work/bin/relsign"

PATH="$work/bin:$PATH"
FAKE="$work/rel"
GITHUB_REPOSITORY=tsix2019/omniviewplus
GITHUB_SHA=1111111111111111111111111111111111111111
GORELEASER_SUMS=3
RELSIGN=relsign
export PATH FAKE GITHUB_REPOSITORY GITHUB_SHA GORELEASER_SUMS RELSIGN

hash() {
  printf '%s' "$1" | sha256sum | cut -d ' ' -f 1
}

# mkrel TAG STATE: a release with GoReleaser's three files in a signed
# SHA256SUMS; the tag points at GITHUB_SHA.
mkrel() {
  d="$FAKE/$1"
  rm -rf "$d"
  mkdir -p "$d/assets"
  echo "$2" >"$d/state"
  echo "commit $GITHUB_SHA" >"$d/tag"
  v=${1#v}
  for n in "ovp-agent_${v}_linux_amd64" "ovp-agent_${v}_windows_amd64.exe" "ovp-hub_${v}_linux_amd64.tar.gz"; do
    printf '%s  %s\n' "$(hash "$n")" "$n"
  done >"$d/assets/SHA256SUMS"
  relsign sign -in "$d/assets/SHA256SUMS" -out "$d/assets/SHA256SUMS.sig"
}

# The openwrt-feed artifact of this run and its job output.
mkdir -p "$work/openwrt/assets"
echo feed >"$work/openwrt/openwrt-feed.tar.gz"
echo agent >"$work/openwrt/assets/openwrt-24.10_x86_64_omniviewplus-agent_0.5.0-r1_x86_64.ipk"
echo luci >"$work/openwrt/assets/openwrt-25.12_luci-app-omniviewplus-0.5.0-r1.apk"
(cd "$work/openwrt" && sha256sum openwrt-feed.tar.gz && cd assets && sha256sum -- *) |
  sed 's/ [ *]/  /' >"$work/lines"
: >"$work/none"

run() {
  GITHUB_REF_NAME=$1
  shift
  GITHUB_REF_NAME=$GITHUB_REF_NAME sh "$here/release-publish.sh" "$@"
}
# expect_fail WHAT REASON TAG ARGS...
expect_fail() {
  what=$1 reason=$2
  shift 2
  if run "$@" >"$work/out" 2>&1; then fail "accepted $what: $(cat "$work/out")"; fi
  grep -q -- "$reason" "$work/out" || fail "$what failed for another reason: $(cat "$work/out")"
  echo "ok   refuses $what"
}

# 1. A draft with OpenWrt packages, from start to end, with a stale file of an
#    earlier attempt on the draft.
mkrel v0.5.0 "true false"
echo old >"$FAKE/v0.5.0/assets/openwrt-25.12_luci-i18n-omniviewplus-zh-cn-0.4.0.apk"
printf '%s  openwrt-old\n' "$(hash old)" >>"$FAKE/v0.5.0/assets/SHA256SUMS"
relsign sign -in "$FAKE/v0.5.0/assets/SHA256SUMS" -out "$FAKE/v0.5.0/assets/SHA256SUMS.sig"
[ "$(run v0.5.0 state "$work/lines")" = published=false ] || fail "a draft is not published=false"
echo "ok   state: a draft"
run v0.5.0 sums "$work/openwrt" "$work/lines" "$work/signed" 2>/dev/null
[ "$(wc -l <"$work/signed/SHA256SUMS")" -eq 6 ] || fail "sums: $(cat "$work/signed/SHA256SUMS")"
grep -q 'openwrt-old' "$work/signed/SHA256SUMS" && fail "sums kept an earlier attempt's line"
tail -n 3 "$work/signed/SHA256SUMS" | cmp -s - "$work/lines" || fail "sums did not append this run's lines"
echo "ok   sums: GoReleaser's lines plus this run's"
relsign sign -in "$work/signed/SHA256SUMS" -out "$work/signed/SHA256SUMS.sig"
run v0.5.0 upload "$work/openwrt" "$work/signed" 2>"$work/out"
[ ! -e "$FAKE/v0.5.0/assets/openwrt-25.12_luci-i18n-omniviewplus-zh-cn-0.4.0.apk" ] || fail "upload left a stale file"
grep -q 'left by an earlier attempt' "$work/out" || fail "upload did not say what it deleted"
cmp -s "$FAKE/v0.5.0/assets/SHA256SUMS" "$work/signed/SHA256SUMS" || fail "upload did not replace SHA256SUMS"
echo "ok   upload: replaces SHA256SUMS, deletes a stale openwrt- file"
run v0.5.0 verify "$work/lines" 2>/dev/null || fail "verify failed after upload"
echo "ok   verify after upload"
[ "$(run v0.5.0 latest 2>/dev/null)" = latest=true ] || fail "the only release is not Latest"
run v0.5.0 publish true 2>/dev/null
grep -qx 'release edit v0.5.0 --repo tsix2019/omniviewplus --draft=false --prerelease=false --latest' "$FAKE/edits" ||
  fail "publish: $(cat "$FAKE/edits")"
echo "ok   latest and publish"

# 2. A re-run of the publish job after a later step failed.
[ "$(run v0.5.0 state "$work/lines" 2>/dev/null)" = published=true ] || fail "a re-run is not published=true"
echo "ok   state: published for this commit with this run's files"
expect_fail "sums on a published release" "not a draft any more" v0.5.0 sums "$work/openwrt" "$work/lines" "$work/s2"
expect_fail "upload on a published release" "not a draft any more" v0.5.0 upload "$work/openwrt" "$work/signed"
expect_fail "publish on a published release" "not a draft any more" v0.5.0 publish true

# 3. Published releases that do not match this run are never touched.
echo "commit 2222222222222222222222222222222222222222" >"$FAKE/v0.5.0/tag"
expect_fail "a published release whose tag moved" "not at this run's commit" v0.5.0 state "$work/lines"
echo "tag 3333333333333333333333333333333333333333" >"$FAKE/v0.5.0/tag"
mkdir -p "$FAKE/objects"
echo "commit $GITHUB_SHA" >"$FAKE/objects/3333333333333333333333333333333333333333"
[ "$(run v0.5.0 state "$work/lines" 2>/dev/null)" = published=true ] || fail "an annotated tag is not followed"
echo "ok   state follows an annotated tag"
sed '1s/^./0/' "$work/lines" >"$work/other"
if cmp -s "$work/other" "$work/lines"; then sed '1s/^./1/' "$work/lines" >"$work/other"; fi
expect_fail "a published release with other OpenWrt files" "not this run's OpenWrt files" v0.5.0 state "$work/other"
expect_fail "a published release without this run's OpenWrt files" "not this run's OpenWrt files" v0.5.0 state "$work/none"
echo "false true" >"$FAKE/v0.5.0/state"
expect_fail "a full release published as a pre-release" "marked as a pre-release" v0.5.0 state "$work/lines"
echo "false false" >"$FAKE/v0.5.0/state"
cp "$FAKE/v0.5.0/assets/SHA256SUMS" "$work/keep"
echo tampered >"$FAKE/v0.5.0/assets/openwrt-feed.tar.gz"
expect_fail "a release file that does not match SHA256SUMS" "does not match SHA256SUMS" v0.5.0 verify "$work/lines"
cp "$work/openwrt/openwrt-feed.tar.gz" "$FAKE/v0.5.0/assets/openwrt-feed.tar.gz"
echo extra >"$FAKE/v0.5.0/assets/openwrt-extra"
expect_fail "an openwrt- file that SHA256SUMS does not name" "not those of SHA256SUMS" v0.5.0 verify "$work/lines"
rm "$FAKE/v0.5.0/assets/openwrt-extra"
echo 0 >"$FAKE/v0.5.0/assets/SHA256SUMS.sig"
expect_fail "a bad signature" "does not verify" v0.5.0 verify "$work/lines"
relsign sign -in "$FAKE/v0.5.0/assets/SHA256SUMS" -out "$FAKE/v0.5.0/assets/SHA256SUMS.sig"

# 4. sums binds the artifact to the openwrt-feed job's output.
mkrel v0.6.0 "true false"
cp -R "$work/openwrt" "$work/art"
echo extra >"$work/art/assets/openwrt-extra"
expect_fail "an artifact with an extra file" "not hold exactly the files" v0.6.0 sums "$work/art" "$work/lines" "$work/s3"
rm "$work/art/assets/openwrt-extra"
echo swapped >"$work/art/openwrt-feed.tar.gz"
expect_fail "an artifact file with another hash" "does not match the openwrt-feed job's hash" v0.6.0 sums "$work/art" "$work/lines" "$work/s3"
expect_fail "empty OpenWrt lines" "output is empty" v0.6.0 sums "$work/openwrt" "$work/none" "$work/s3"
printf '%s  ../evil\n' "$(hash x)" >"$work/badlines"
expect_fail "malformed OpenWrt lines" "not all" v0.6.0 sums "$work/openwrt" "$work/badlines" "$work/s3"
grep -v openwrt-feed "$work/lines" >"$work/nofeed"
expect_fail "OpenWrt lines without the feed" "do not name openwrt-feed.tar.gz" v0.6.0 sums "$work/openwrt" "$work/nofeed" "$work/s3"
cat "$work/lines" "$work/lines" >"$work/twice"
expect_fail "OpenWrt lines that name a file twice" "name a file twice" v0.6.0 sums "$work/openwrt" "$work/twice" "$work/s3"
GORELEASER_SUMS=4 expect_fail "a draft without GoReleaser's lines" "GoReleaser's 4 lines" v0.6.0 sums "$work/openwrt" "$work/lines" "$work/s3"
GORELEASER_SUMS=3

# 5. Latest goes by version, not by creation date.
mkrel v0.4.9 "true false"
[ "$(run v0.4.9 latest 2>/dev/null)" = latest=false ] || fail "a backport became Latest"
run v0.4.9 publish false 2>/dev/null
grep -qx 'release edit v0.4.9 --repo tsix2019/omniviewplus --draft=false --prerelease=false --latest=false' "$FAKE/edits" ||
  fail "publish of a backport: $(cat "$FAKE/edits")"
echo "ok   a backport is published, not as Latest"
[ "$(run v0.6.0 latest 2>/dev/null)" = latest=true ] || fail "a newer release is not Latest"
[ "$(run v0.10.0 latest 2>/dev/null)" = latest=true ] || fail "versions are compared as strings"
echo "ok   a newer version is Latest (numbers, not strings)"
mkrel v0.7.0-rc.1 "true false"
[ "$(run v0.7.0-rc.1 latest 2>/dev/null)" = latest=false ] || fail "a pre-release became Latest"
run v0.7.0-rc.1 publish true 2>/dev/null
grep -qx 'release edit v0.7.0-rc.1 --repo tsix2019/omniviewplus --draft=false --prerelease --latest=false' "$FAKE/edits" ||
  fail "publish of a pre-release: $(cat "$FAKE/edits")"
echo "ok   a pre-release is published as one, never Latest"
expect_fail "publish without a latest value" "true or false" v0.6.0 publish maybe
expect_fail "a tag that is not a release tag" "not a release tag" v1.2 latest

# 6. A release without OpenWrt packages (empty LINES).
mkrel v0.8.0 "true false"
[ "$(run v0.8.0 state "$work/none" 2>/dev/null)" = published=false ] || fail "state without OpenWrt"
run v0.8.0 verify "$work/none" 2>/dev/null || fail "verify without OpenWrt"
echo "false false" >"$FAKE/v0.8.0/state"
[ "$(run v0.8.0 state "$work/none" 2>/dev/null)" = published=true ] || fail "re-run without OpenWrt"
expect_fail "a release without OpenWrt packages checked against OpenWrt lines" "not this run's OpenWrt files" v0.8.0 verify "$work/lines"
echo "ok   a release without OpenWrt packages"

echo "test-release-publish: PASS"
