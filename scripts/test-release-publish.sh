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

# --- The mobile app (decision P4-a): the APK and the IPA of mobile.yml join
# SHA256SUMS in the publish job like the OpenWrt files. MOBILE is the
# directory both mobile artifacts are downloaded into; MOBILE_LINES are the
# mobile jobs' "<sha256>  <name>" outputs (empty while
# mobile/release-cert.sha256 is all zeros).
# mobile_files VERSION DIR LINES: the two files and their lines.
mobile_files() {
  rm -rf "$2"
  mkdir -p "$2"
  echo "apk $1" >"$2/OmniViewPlus_$1_android.apk"
  echo "ipa $1" >"$2/OmniViewPlus_$1_ios_unsigned.ipa"
  (cd "$2" && sha256sum "OmniViewPlus_$1_android.apk" "OmniViewPlus_$1_ios_unsigned.ipa") | sed 's/ [ *]/  /' >"$3"
}

# 7. A draft with OpenWrt packages and the app, with an earlier attempt's
#    stale mobile file and line on the draft.
mkrel v0.9.0 "true false"
mobile_files 0.9.0 "$work/mobile" "$work/mlines"
echo old >"$FAKE/v0.9.0/assets/OmniViewPlus_0.9.0-old_android.apk"
printf '%s  OmniViewPlus_0.9.0-old_android.apk\n' "$(hash old)" >>"$FAKE/v0.9.0/assets/SHA256SUMS"
relsign sign -in "$FAKE/v0.9.0/assets/SHA256SUMS" -out "$FAKE/v0.9.0/assets/SHA256SUMS.sig"
[ "$(run v0.9.0 state "$work/lines" "$work/mlines" 2>/dev/null)" = published=false ] || fail "a draft with the app is not published=false"
run v0.9.0 sums "$work/openwrt" "$work/lines" "$work/mobile" "$work/mlines" "$work/m7" 2>/dev/null ||
  fail "sums with the app failed: $(run v0.9.0 sums "$work/openwrt" "$work/lines" "$work/mobile" "$work/mlines" "$work/m7x" 2>&1)"
[ "$(wc -l <"$work/m7/SHA256SUMS")" -eq 8 ] || fail "sums with the app: $(cat "$work/m7/SHA256SUMS")"
grep -q 'old' "$work/m7/SHA256SUMS" && fail "sums kept an earlier attempt's mobile line"
sed -n '4,6p' "$work/m7/SHA256SUMS" | cmp -s - "$work/lines" || fail "sums did not put the OpenWrt lines after GoReleaser's"
tail -n 2 "$work/m7/SHA256SUMS" | cmp -s - "$work/mlines" || fail "sums did not append the mobile lines last"
echo "ok   sums: GoReleaser's lines, the OpenWrt lines, then the APK and the IPA (8 lines)"
relsign sign -in "$work/m7/SHA256SUMS" -out "$work/m7/SHA256SUMS.sig"
run v0.9.0 upload "$work/openwrt" "$work/mobile" "$work/m7" 2>"$work/out" || fail "upload with the app: $(cat "$work/out")"
[ ! -e "$FAKE/v0.9.0/assets/OmniViewPlus_0.9.0-old_android.apk" ] || fail "upload left a stale mobile file"
cmp -s "$FAKE/v0.9.0/assets/OmniViewPlus_0.9.0_android.apk" "$work/mobile/OmniViewPlus_0.9.0_android.apk" || fail "upload did not upload the APK"
cmp -s "$FAKE/v0.9.0/assets/OmniViewPlus_0.9.0_ios_unsigned.ipa" "$work/mobile/OmniViewPlus_0.9.0_ios_unsigned.ipa" || fail "upload did not upload the IPA"
[ -e "$FAKE/v0.9.0/assets/openwrt-feed.tar.gz" ] || fail "upload with the app did not upload the OpenWrt files"
cmp -s "$FAKE/v0.9.0/assets/SHA256SUMS" "$work/m7/SHA256SUMS" || fail "upload with the app did not replace SHA256SUMS"
echo "ok   upload: the APK and the IPA, a stale mobile file deleted"
run v0.9.0 verify "$work/lines" "$work/mlines" 2>/dev/null || fail "verify with the app failed after upload"
echo "ok   verify with the app"
expect_fail "a release with the app checked without mobile lines" "not this run's mobile files" v0.9.0 verify "$work/lines" "$work/none"
expect_fail "a release with the app checked by the old form" "not this run's mobile files" v0.9.0 verify "$work/lines"
cp "$work/mobile/OmniViewPlus_0.9.0_android.apk" "$work/keep.apk"
echo tampered >"$FAKE/v0.9.0/assets/OmniViewPlus_0.9.0_android.apk"
expect_fail "an APK on the release that does not match SHA256SUMS" "does not match SHA256SUMS" v0.9.0 verify "$work/lines" "$work/mlines"
cp "$work/keep.apk" "$FAKE/v0.9.0/assets/OmniViewPlus_0.9.0_android.apk"
echo extra >"$FAKE/v0.9.0/assets/OmniViewPlus_0.9.0_extra.apk"
expect_fail "a mobile file on the release that SHA256SUMS does not name" "not those of SHA256SUMS" v0.9.0 verify "$work/lines" "$work/mlines"
rm "$FAKE/v0.9.0/assets/OmniViewPlus_0.9.0_extra.apk"
run v0.9.0 publish true 2>/dev/null
[ "$(run v0.9.0 state "$work/lines" "$work/mlines" 2>/dev/null)" = published=true ] || fail "a re-run with the app is not published=true"
echo "ok   state: published with this run's OpenWrt and mobile files"
mobile_files 0.9.0 "$work/mobile2" "$work/mlines2"
echo rebuilt >>"$work/mobile2/OmniViewPlus_0.9.0_android.apk"
(cd "$work/mobile2" && sha256sum OmniViewPlus_0.9.0_android.apk OmniViewPlus_0.9.0_ios_unsigned.ipa) | sed 's/ [ *]/  /' >"$work/mlines2"
expect_fail "a published release with another attempt's APK" "not this run's mobile files" v0.9.0 state "$work/lines" "$work/mlines2"
expect_fail "sums with the app on a published release" "not a draft any more" v0.9.0 sums "$work/openwrt" "$work/lines" "$work/mobile" "$work/mlines" "$work/m7b"
expect_fail "upload with the app on a published release" "not a draft any more" v0.9.0 upload "$work/openwrt" "$work/mobile" "$work/m7"

# 8. The app without OpenWrt packages (a pre-release, or feed pins still
#    zero): no openwrt-feed artifact is downloaded at all.
mkrel v0.9.1 "true false"
mobile_files 0.9.1 "$work/mobile" "$work/mlines"
[ "$(run v0.9.1 state "$work/none" "$work/mlines" 2>/dev/null)" = published=false ] || fail "state of the app without OpenWrt"
run v0.9.1 sums "$work/no-openwrt" "$work/none" "$work/mobile" "$work/mlines" "$work/m8" 2>"$work/out" ||
  fail "sums of the app without OpenWrt: $(cat "$work/out")"
[ "$(wc -l <"$work/m8/SHA256SUMS")" -eq 5 ] || fail "sums of the app without OpenWrt: $(cat "$work/m8/SHA256SUMS")"
tail -n 2 "$work/m8/SHA256SUMS" | cmp -s - "$work/mlines" || fail "sums of the app without OpenWrt did not append the mobile lines"
relsign sign -in "$work/m8/SHA256SUMS" -out "$work/m8/SHA256SUMS.sig"
run v0.9.1 upload "$work/no-openwrt" "$work/mobile" "$work/m8" 2>"$work/out" || fail "upload of the app without OpenWrt: $(cat "$work/out")"
if [ -n "$(find "$FAKE/v0.9.1/assets" -name 'openwrt-*')" ]; then fail "upload of the app without OpenWrt uploaded OpenWrt files"; fi
run v0.9.1 verify "$work/none" "$work/mlines" 2>/dev/null || fail "verify of the app without OpenWrt"
expect_fail "the app's release checked against OpenWrt lines" "not this run's OpenWrt files" v0.9.1 verify "$work/lines" "$work/mlines"
echo "ok   the app without OpenWrt packages (5 lines)"

# 9. Skipped app (mobile/release-cert.sha256 all zeros): no mobile lines and
#    no OmniViewPlus_ file may be on the release.
mkrel v0.9.2 "true false"
[ "$(run v0.9.2 state "$work/none" "$work/none" 2>/dev/null)" = published=false ] || fail "state without the app"
run v0.9.2 verify "$work/none" "$work/none" 2>/dev/null || fail "verify without the app and without OpenWrt"
expect_fail "sums with neither OpenWrt nor mobile lines" "output is empty" v0.9.2 sums "$work/openwrt" "$work/none" "$work/mobile" "$work/none" "$work/m9"
echo stray >"$FAKE/v0.9.2/assets/OmniViewPlus_0.9.2_android.apk"
expect_fail "a skipped app with an APK on the release" "not those of SHA256SUMS" v0.9.2 verify "$work/none" "$work/none"
rm "$FAKE/v0.9.2/assets/OmniViewPlus_0.9.2_android.apk"
printf '%s  OmniViewPlus_0.9.2_android.apk\n' "$(hash stray)" >>"$FAKE/v0.9.2/assets/SHA256SUMS"
relsign sign -in "$FAKE/v0.9.2/assets/SHA256SUMS" -out "$FAKE/v0.9.2/assets/SHA256SUMS.sig"
expect_fail "a skipped app with a mobile line in SHA256SUMS" "not this run's mobile files" v0.9.2 verify "$work/none" "$work/none"
echo "ok   a skipped app: no mobile line and no mobile file"

# 10. When the pin is set, both files are required, named for this tag, and
#     the artifacts must be exactly the mobile jobs' outputs.
mkrel v0.9.3 "true false"
mobile_files 0.9.3 "$work/mobile" "$work/mlines"
m10() {
  expect_fail "$1" "$2" v0.9.3 sums "$work/openwrt" "$work/lines" "$3" "$4" "$work/m10"
}
head -n 1 "$work/mlines" >"$work/apkonly"
m10 "mobile lines without the IPA" "the APK and the IPA" "$work/mobile" "$work/apkonly"
tail -n 1 "$work/mlines" >"$work/ipaonly"
m10 "mobile lines without the APK" "the APK and the IPA" "$work/mobile" "$work/ipaonly"
sed 's/0\.9\.3/0.9.2/' "$work/mlines" >"$work/otherversion"
m10 "mobile lines of another version" "the APK and the IPA" "$work/mobile" "$work/otherversion"
cat "$work/mlines" "$work/mlines" >"$work/mtwice"
m10 "mobile lines that name a file twice" "the APK and the IPA" "$work/mobile" "$work/mtwice"
printf '%s  ../OmniViewPlus_0.9.3_android.apk\n' "$(hash x)" >"$work/mbad"
m10 "malformed mobile lines" "not all" "$work/mobile" "$work/mbad"
sed '1s/  /   /' "$work/mlines" >"$work/mbad"
m10 "a mobile line with three spaces" "not all" "$work/mobile" "$work/mbad"
cp -R "$work/mobile" "$work/mart"
rm "$work/mart/OmniViewPlus_0.9.3_ios_unsigned.ipa"
m10 "mobile artifacts without the IPA" "not hold exactly the files" "$work/mart" "$work/mlines"
cp "$work/mobile/OmniViewPlus_0.9.3_ios_unsigned.ipa" "$work/mart/"
echo extra >"$work/mart/OmniViewPlus_0.9.3_extra.apk"
m10 "mobile artifacts with an extra file" "not hold exactly the files" "$work/mart" "$work/mlines"
rm "$work/mart/OmniViewPlus_0.9.3_extra.apk"
mkdir "$work/mart/sub"
echo x >"$work/mart/sub/x"
m10 "mobile artifacts with a subdirectory" "not hold exactly the files" "$work/mart" "$work/mlines"
rm -r "$work/mart/sub"
echo swapped >"$work/mart/OmniViewPlus_0.9.3_android.apk"
m10 "a mobile artifact file with another hash" "does not match the mobile job's hash" "$work/mart" "$work/mlines"
m10 "a missing mobile artifact directory" "is not a directory" "$work/missing-mobile" "$work/mlines"
if ln -s "$work/mobile" "$work/mlink" 2>/dev/null && [ -L "$work/mlink" ]; then
  m10 "a mobile artifact directory that is a link" "is not a directory" "$work/mlink" "$work/mlines"
fi
rm "$work/mart/OmniViewPlus_0.9.3_android.apk"
if ln -s "$work/mobile/OmniViewPlus_0.9.3_android.apk" "$work/mart/OmniViewPlus_0.9.3_android.apk" 2>/dev/null &&
  [ -L "$work/mart/OmniViewPlus_0.9.3_android.apk" ]; then
  m10 "a mobile artifact file that is a link" "links or special files" "$work/mart" "$work/mlines"
fi
expect_fail "state with malformed mobile lines" "the APK and the IPA" v0.9.3 state "$work/lines" "$work/apkonly"
echo "ok   the mobile lines and artifacts are bound to this tag and the mobile jobs' outputs"

# 11. GoReleaser's line count ignores the mobile lines, and still holds.
GORELEASER_SUMS=4 expect_fail "a draft without GoReleaser's lines (with the app)" "GoReleaser's 4 lines" v0.9.3 sums "$work/openwrt" "$work/lines" "$work/mobile" "$work/mlines" "$work/m11"
GORELEASER_SUMS=3
run v0.9.3 sums "$work/openwrt" "$work/lines" "$work/mobile" "$work/mlines" "$work/m11" 2>/dev/null || fail "sums of v0.9.3"
relsign sign -in "$work/m11/SHA256SUMS" -out "$work/m11/SHA256SUMS.sig"
run v0.9.3 upload "$work/openwrt" "$work/mobile" "$work/m11" 2>/dev/null || fail "upload of v0.9.3"
GORELEASER_SUMS=2 expect_fail "a release with one GoReleaser line too many (with the app)" "GoReleaser's 2 lines" v0.9.3 verify "$work/lines" "$work/mlines"
GORELEASER_SUMS=3
run v0.9.3 verify "$work/lines" "$work/mlines" 2>"$work/out" || fail "verify of v0.9.3"
grep -q '3 GoReleaser lines, 3 OpenWrt files and 2 mobile files' "$work/out" || fail "verify does not count the lines: $(cat "$work/out")"
echo "ok   line counts: 3 GoReleaser + 3 OpenWrt + 2 mobile"
expect_fail "upload with the old arguments of a SHA256SUMS that names mobile files" "not in" v0.9.3 upload "$work/openwrt" "$work/m11"
cp -R "$work/mobile" "$work/mlinked"
rm "$work/mlinked/OmniViewPlus_0.9.3_ios_unsigned.ipa"
if ln -s "$work/mobile/OmniViewPlus_0.9.3_ios_unsigned.ipa" "$work/mlinked/OmniViewPlus_0.9.3_ios_unsigned.ipa" 2>/dev/null &&
  [ -L "$work/mlinked/OmniViewPlus_0.9.3_ios_unsigned.ipa" ]; then
  expect_fail "upload of a mobile file that is a link" "not in the mobile artifacts" v0.9.3 upload "$work/openwrt" "$work/mlinked" "$work/m11"
fi

# 12. mobile-lines: the "This run's mobile files" step of the publish job.
#     With the app enabled (the pin set), both outputs are required: an empty
#     one fails here, even when OpenWrt lines would let "sums" go on.
apk_line=$(head -n 1 "$work/mlines")
ipa_line=$(tail -n 1 "$work/mlines")
run v0.9.3 mobile-lines true "$apk_line" "$ipa_line" "$work/ml" 2>"$work/out" || fail "mobile-lines with both lines: $(cat "$work/out")"
cmp -s "$work/ml" "$work/mlines" || fail "mobile-lines did not write the APK and the IPA lines: $(cat "$work/ml")"
run v0.9.3 mobile-lines false "" "" "$work/ml" 2>"$work/out" || fail "mobile-lines of a skipped app: $(cat "$work/out")"
[ -f "$work/ml" ] && [ ! -s "$work/ml" ] || fail "mobile-lines of a skipped app did not write an empty file"
echo "ok   mobile-lines: both lines with the app, nothing without it"
ml() {
  expect_fail "$1" "$2" v0.9.3 mobile-lines "$3" "$4" "$5" "$work/ml"
}
ml "an enabled app without the APK line" "the app is required" true "" "$ipa_line"
ml "an enabled app without the IPA line" "the app is required" true "$apk_line" ""
ml "an enabled app without any mobile line" "the app is required" true "" ""
ml "an enabled app with the lines swapped" "the APK line" true "$ipa_line" "$apk_line"
ml "an enabled app with two APK lines" "the IPA line" true "$apk_line" "$apk_line"
ml "an output of two lines" "one line" true "$(printf '%s\n%s' "$apk_line" "$ipa_line")" "$ipa_line"
ml "an enabled app with another version's lines" "the APK line" true "$(printf '%s' "$apk_line" | sed 's/0\.9\.3/0.9.2/')" "$ipa_line"
ml "a skipped app with mobile lines" "the app is skipped" false "$apk_line" "$ipa_line"
ml "an enabled output that is neither true nor false" "neither true nor false" "" "$apk_line" "$ipa_line"
echo "ok   mobile-lines refuses missing, swapped or extra mobile lines"

echo "test-release-publish: PASS"
