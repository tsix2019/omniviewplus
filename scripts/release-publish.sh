#!/bin/sh
# The steps of the publish job of .github/workflows/release.yml that change
# or check the GitHub release. It never sees a private key: the job signs
# SHA256SUMS in a step of its own, between "sums" and "upload".
#
# Usage: release-publish.sh COMMAND [ARGS]
#
#   state LINES [MOBILE_LINES]
#       Prints "published=false" if the release of the tag is a draft, and
#       "published=true" if it is already published for this tag and this
#       commit, with exactly what this run makes ("verify LINES
#       MOBILE_LINES"): a re-run
#       of the publish job (after a later step failed) then skips the steps
#       that change the release and goes on with the rest. A published
#       release that does not match this run fails: it is never changed.
#   sums OPENWRT LINES [MOBILE MOBILE_LINES] OUT
#       Draft only. Checks that the downloaded openwrt-feed artifact OPENWRT
#       holds exactly the files of LINES with those hashes (skipped when
#       LINES is empty and MOBILE_LINES is not), and that the directory
#       MOBILE, into which both mobile artifacts are downloaded, holds
#       exactly the files of MOBILE_LINES with those hashes. Verifies the
#       draft's SHA256SUMS against its signature, and writes OUT/SHA256SUMS:
#       GoReleaser's lines (an earlier attempt's openwrt- and OmniViewPlus_
#       lines dropped), followed by LINES, followed by MOBILE_LINES.
#   upload OPENWRT [MOBILE] OUT
#       Draft only. Uploads the OpenWrt files (if OUT/SHA256SUMS names
#       openwrt-feed.tar.gz) and the mobile files OUT/SHA256SUMS names (from
#       MOBILE), deletes openwrt- and OmniViewPlus_ files of an earlier
#       attempt that OUT/SHA256SUMS does not name, then uploads
#       OUT/SHA256SUMS and OUT/SHA256SUMS.sig.
#   verify LINES [MOBILE_LINES]
#       Downloads SHA256SUMS and its signature and checks the signature, that
#       it has GoReleaser's lines plus exactly LINES and MOBILE_LINES, and
#       that the release's openwrt- and OmniViewPlus_ files are exactly
#       those of LINES and MOBILE_LINES, with their hashes.
#   latest
#       Prints "latest=true" if this release is to be GitHub's Latest: a full
#       release whose version is not lower than that of any other published
#       full release. A backport (v0.4.9 after v0.5.0) and a pre-release print
#       "latest=false", so /releases/latest, which hub update checks and the
#       install scripts read, never moves back.
#   publish LATEST
#       Publishes the draft: a pre-release as a pre-release, never Latest; a
#       full release as Latest only if LATEST is "true".
#
# LINES is a file of "<sha256>  openwrt-<name>" lines, the output of the
# openwrt-feed job (empty for a release without OpenWrt packages); it always
# names openwrt-feed.tar.gz, the others are below assets/ in OPENWRT.
#
# MOBILE_LINES is a file of the "<sha256>  <name>" outputs of the mobile app's
# release jobs (.github/workflows/mobile.yml, decision P4-a): empty while
# mobile/release-cert.sha256 is all zeros, otherwise exactly the two lines of
# OmniViewPlus_<version>_android.apk and OmniViewPlus_<version>_ios_unsigned.ipa,
# <version> being the tag without its v. Left out, it is empty: the release
# then has no mobile line and no OmniViewPlus_ file.
#
# Environment: GITHUB_REPOSITORY, GITHUB_REF_NAME (the tag), GITHUB_SHA,
# GORELEASER_SUMS (the number of lines GoReleaser writes), gh with GH_TOKEN,
# and RELSIGN, the relsign command (default: go run
# ./internal/ghrelease/cmd/relsign), which verifies with the embedded public
# key. Messages go to standard error; standard output is only for the
# key=value lines above, for $GITHUB_OUTPUT.
set -eu

here=$(cd "$(dirname "$0")" && pwd)

fail() {
  echo "::error::$*" >&2
  exit 1
}
say() {
  echo "$*" >&2
}

repo=${GITHUB_REPOSITORY:?GITHUB_REPOSITORY is not set}
tag=${GITHUB_REF_NAME:?GITHUB_REF_NAME is not set}
relsign=${RELSIGN:-go run ./internal/ghrelease/cmd/relsign}
class=$(sh "$here/release-version.sh" class "$tag") || fail "$tag is not a release tag"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

sha_line='[0-9a-f]{64}  [^ /]+'
openwrt_line='[0-9a-f]{64}  openwrt-[A-Za-z0-9._+~-]+'
mobile_line='[0-9a-f]{64}  OmniViewPlus_[A-Za-z0-9._+~-]+'
# Lines that are not GoReleaser's: the OpenWrt files and the mobile app.
added_lines='^[0-9a-f]{64}  (openwrt-|OmniViewPlus_)'
version=${tag#v}
: >"$work/no-mobile"

# goreleaser_sums: the GORELEASER_SUMS number, checked.
goreleaser_sums() {
  case "${GORELEASER_SUMS:-}" in
    '' | *[!0-9]*) fail "GORELEASER_SUMS must be a number" ;;
  esac
  printf '%s\n' "$GORELEASER_SUMS"
}

# release_state prints "<draft> <prerelease>" of the tag's release.
release_state() {
  s=$(gh release view "$tag" --repo "$repo" --json tagName,isDraft,isPrerelease \
    --jq '[.tagName, (.isDraft | tostring), (.isPrerelease | tostring)] | join(" ")') ||
    fail "cannot read the release of $tag"
  case "$s" in
    "$tag true true" | "$tag true false" | "$tag false true" | "$tag false false") printf '%s\n' "${s#"$tag" }" ;;
    *) fail "unexpected state of the release of $tag: $s" ;;
  esac
}

require_draft() {
  st=$(release_state)
  [ "${st%% *}" = true ] || fail "the release of $tag is not a draft any more; its files are not changed"
}

# tag_commit prints the commit the tag points at (an annotated tag is followed).
tag_commit() {
  obj=$(gh api "repos/$repo/git/ref/tags/$tag" --jq '.object.type + " " + .object.sha') ||
    fail "cannot read the tag $tag"
  i=0
  while [ "${obj%% *}" = tag ] && [ "$i" -lt 5 ]; do
    obj=$(gh api "repos/$repo/git/tags/${obj#* }" --jq '.object.type + " " + .object.sha') ||
      fail "cannot read the tag object of $tag"
    i=$((i + 1))
  done
  [ "${obj%% *}" = commit ] || fail "the tag $tag does not lead to a commit ($obj)"
  printf '%s\n' "${obj#* }"
}

# check_lines LINES: well-formed, each name once, openwrt-feed.tar.gz among
# them unless LINES is empty.
check_lines() {
  [ -f "$1" ] || fail "$1 does not exist"
  [ -s "$1" ] || return 0
  if grep -v -E -x "$openwrt_line" "$1" >&2; then
    fail "the OpenWrt lines (above) are not all \"<sha256>  openwrt-<name>\""
  fi
  if [ -n "$(cut -c 67- "$1" | LC_ALL=C sort | uniq -d)" ]; then
    fail "the OpenWrt lines name a file twice"
  fi
  [ "$(grep -c -E -x '[0-9a-f]{64}  openwrt-feed\.tar\.gz' "$1")" -eq 1 ] ||
    fail "the OpenWrt lines do not name openwrt-feed.tar.gz"
}

# check_mobile_lines MOBILE_LINES: empty, or exactly the APK and the IPA of
# this tag, each once.
check_mobile_lines() {
  [ -f "$1" ] || fail "$1 does not exist"
  [ -s "$1" ] || return 0
  if grep -v -E -x "$mobile_line" "$1" >&2; then
    fail "the mobile lines (above) are not all \"<sha256>  OmniViewPlus_<name>\""
  fi
  printf '%s\n' "OmniViewPlus_${version}_android.apk" "OmniViewPlus_${version}_ios_unsigned.ipa" |
    LC_ALL=C sort >"$work/mobile-names"
  if ! cut -c 67- "$1" | LC_ALL=C sort | diff "$work/mobile-names" - >&2; then
    fail "the mobile lines must name the APK and the IPA of $tag, each once (< wanted, > the lines)"
  fi
}

# download_sums DIR: SHA256SUMS and its signature, signature verified, every
# line in GoReleaser's format.
download_sums() {
  mkdir -p "$1"
  gh release download "$tag" --repo "$repo" --pattern SHA256SUMS --pattern SHA256SUMS.sig --dir "$1" >&2 ||
    fail "cannot download SHA256SUMS and SHA256SUMS.sig of $tag"
  # shellcheck disable=SC2086 # RELSIGN is a command with arguments
  $relsign verify -in "$1/SHA256SUMS" -sig "$1/SHA256SUMS.sig" >&2 ||
    fail "the signature of SHA256SUMS of $tag does not verify"
  if grep -v -E -x "$sha_line" "$1/SHA256SUMS" >&2; then
    fail "SHA256SUMS of $tag has lines (above) that are not \"<sha256>  <name>\""
  fi
}

# cmd_verify LINES MOBILE_LINES
cmd_verify() {
  check_lines "$1"
  check_mobile_lines "$2"
  want=$(goreleaser_sums)
  d="$work/verify"
  download_sums "$d"
  grep -v -E "$added_lines" "$d/SHA256SUMS" >"$d/goreleaser" || true
  [ "$(wc -l <"$d/goreleaser" | tr -d ' ')" -eq "$want" ] ||
    fail "SHA256SUMS of $tag does not have GoReleaser's $want lines"
  grep -q -E '^[0-9a-f]{64}  ovp-agent_[^ /]+_linux_amd64$' "$d/goreleaser" ||
    fail "SHA256SUMS of $tag has no line for the linux/amd64 agent"
  grep -q -E '^[0-9a-f]{64}  ovp-agent_[^ /]+_windows_amd64\.exe$' "$d/goreleaser" ||
    fail "SHA256SUMS of $tag has no line for the windows/amd64 agent"
  { grep -E '^[0-9a-f]{64}  openwrt-' "$d/SHA256SUMS" || true; } | LC_ALL=C sort >"$d/openwrt"
  LC_ALL=C sort "$1" >"$d/wanted"
  if ! diff "$d/wanted" "$d/openwrt" >&2; then
    fail "the openwrt- lines of SHA256SUMS of $tag are not this run's OpenWrt files (< this run, > the release)"
  fi
  # The release's openwrt- files: exactly those, with these hashes.
  gh release view "$tag" --repo "$repo" --json assets --jq '.assets[].name' >"$d/names" ||
    fail "cannot list the files of $tag"
  { grep '^openwrt-' "$d/names" || true; } | LC_ALL=C sort >"$d/have"
  cut -c 67- "$d/wanted" | LC_ALL=C sort >"$d/want"
  if ! diff "$d/want" "$d/have" >&2; then
    fail "the openwrt- files of $tag are not those of SHA256SUMS (< SHA256SUMS, > the release)"
  fi
  if [ -s "$d/want" ]; then
    mkdir "$d/files"
    gh release download "$tag" --repo "$repo" --pattern 'openwrt-*' --dir "$d/files" >&2 ||
      fail "cannot download the openwrt- files of $tag"
    (cd "$d/files" && sha256sum -c --strict "$d/wanted") >&2 ||
      fail "an openwrt- file of $tag does not match SHA256SUMS"
  fi
  # The same for the mobile app: its lines, and the release's OmniViewPlus_
  # files, exactly those of this run, with their hashes.
  { grep -E '^[0-9a-f]{64}  OmniViewPlus_' "$d/SHA256SUMS" || true; } | LC_ALL=C sort >"$d/mobile"
  LC_ALL=C sort "$2" >"$d/mwanted"
  if ! diff "$d/mwanted" "$d/mobile" >&2; then
    fail "the OmniViewPlus_ lines of SHA256SUMS of $tag are not this run's mobile files (< this run, > the release)"
  fi
  { grep '^OmniViewPlus_' "$d/names" || true; } | LC_ALL=C sort >"$d/mhave"
  cut -c 67- "$d/mwanted" | LC_ALL=C sort >"$d/mwant"
  if ! diff "$d/mwant" "$d/mhave" >&2; then
    fail "the OmniViewPlus_ files of $tag are not those of SHA256SUMS (< SHA256SUMS, > the release)"
  fi
  if [ -s "$d/mwant" ]; then
    mkdir "$d/mfiles"
    gh release download "$tag" --repo "$repo" --pattern 'OmniViewPlus_*' --dir "$d/mfiles" >&2 ||
      fail "cannot download the OmniViewPlus_ files of $tag"
    (cd "$d/mfiles" && sha256sum -c --strict "$d/mwanted") >&2 ||
      fail "an OmniViewPlus_ file of $tag does not match SHA256SUMS"
  fi
  say "SHA256SUMS of $tag: signature verified, $want GoReleaser lines, $(wc -l <"$d/wanted" | tr -d ' ') OpenWrt files and $(wc -l <"$d/mwanted" | tr -d ' ') mobile files"
}

cmd_state() {
  check_lines "$1"
  check_mobile_lines "$2"
  st=$(release_state)
  if [ "${st%% *}" = true ]; then
    say "the release of $tag is a draft"
    echo "published=false"
    return 0
  fi
  pre=${st#* }
  if [ "$class" = pre ] && [ "$pre" != true ]; then
    fail "$tag is a pre-release, but its published release is not marked as one; fix it by hand"
  fi
  if [ "$class" = full ] && [ "$pre" != false ]; then
    fail "$tag is a full release, but its published release is marked as a pre-release; fix it by hand"
  fi
  commit=$(tag_commit)
  [ "$commit" = "${GITHUB_SHA:?GITHUB_SHA is not set}" ] ||
    fail "the release of $tag is published, but the tag points at $commit, not at this run's commit $GITHUB_SHA"
  cmd_verify "$1" "$2"
  say "the release of $tag is already published for this commit, with this run's files: the steps that change it are skipped"
  echo "published=true"
}

# check_artifact OPENWRT LINES: exactly the files of LINES, with their hashes.
check_artifact() {
  dir=$1
  if [ ! -d "$dir" ] || [ -L "$dir" ]; then fail "$dir is not a directory"; fi
  [ -s "$2" ] || fail "no OpenWrt lines: the openwrt-feed job's output is empty"
  if [ -n "$(find "$dir" ! -type f ! -type d | head -n 1)" ]; then
    fail "the openwrt-feed artifact holds links or special files"
  fi
  while IFS= read -r line; do
    name=${line#*  }
    if [ "$name" = openwrt-feed.tar.gz ]; then echo "$name"; else echo "assets/$name"; fi
  done <"$2" | LC_ALL=C sort >"$work/artifact-want"
  (cd "$dir" && find . -type f | sed 's#^\./##' | LC_ALL=C sort) >"$work/artifact-have"
  if ! diff "$work/artifact-want" "$work/artifact-have" >&2; then
    fail "the openwrt-feed artifact does not hold exactly the files of the openwrt-feed job's output (< output, > artifact)"
  fi
  while IFS= read -r line; do
    name=${line#*  }
    if [ "$name" = openwrt-feed.tar.gz ]; then p="$dir/$name"; else p="$dir/assets/$name"; fi
    [ "$(sha256sum "$p" | cut -d ' ' -f 1)" = "${line%%  *}" ] ||
      fail "$name in the openwrt-feed artifact does not match the openwrt-feed job's hash"
  done <"$2"
}

# check_mobile_artifact MOBILE MOBILE_LINES: exactly the files of
# MOBILE_LINES, with their hashes, directly in MOBILE.
check_mobile_artifact() {
  dir=$1
  if [ ! -d "$dir" ] || [ -L "$dir" ]; then fail "$dir is not a directory"; fi
  if [ -n "$(find "$dir" ! -type f ! -type d | head -n 1)" ]; then
    fail "the mobile artifacts hold links or special files"
  fi
  cut -c 67- "$2" | LC_ALL=C sort >"$work/mobile-want"
  (cd "$dir" && find . -type f | sed 's#^\./##' | LC_ALL=C sort) >"$work/mobile-have"
  if ! diff "$work/mobile-want" "$work/mobile-have" >&2; then
    fail "the mobile artifacts do not hold exactly the files of the mobile jobs' outputs (< outputs, > artifacts)"
  fi
  while IFS= read -r line; do
    name=${line#*  }
    [ "$(sha256sum "$dir/$name" | cut -d ' ' -f 1)" = "${line%%  *}" ] ||
      fail "$name in the mobile artifacts does not match the mobile job's hash"
  done <"$2"
}

cmd_sums() {
  openwrt=$1 lines=$2 mobile=$3 mlines=$4 out=$5
  check_lines "$lines"
  check_mobile_lines "$mlines"
  require_draft
  # Without the app, the OpenWrt lines are what this step is for, so they
  # must be there; with it, a release without OpenWrt packages (a
  # pre-release, or feed key pins still zero) has none.
  if [ ! -s "$mlines" ] || [ -s "$lines" ]; then
    check_artifact "$openwrt" "$lines"
  fi
  if [ -s "$mlines" ]; then
    check_mobile_artifact "$mobile" "$mlines"
  fi
  want=$(goreleaser_sums)
  download_sums "$work/draft"
  mkdir -p "$out"
  grep -v -E "$added_lines" "$work/draft/SHA256SUMS" >"$out/SHA256SUMS" || true
  [ "$(wc -l <"$out/SHA256SUMS" | tr -d ' ')" -eq "$want" ] ||
    fail "the draft's SHA256SUMS does not have GoReleaser's $want lines"
  cat "$lines" "$mlines" >>"$out/SHA256SUMS"
  cat "$out/SHA256SUMS" >&2
}

cmd_upload() {
  openwrt=$1 mobile=$2 out=$3
  require_draft
  [ -s "$out/SHA256SUMS" ] && [ -s "$out/SHA256SUMS.sig" ] || fail "$out has no SHA256SUMS and SHA256SUMS.sig"
  sed -n 's/^[0-9a-f]\{64\}  //p' "$out/SHA256SUMS" >"$work/wanted-names"
  set --
  if grep -q -F -x openwrt-feed.tar.gz "$work/wanted-names"; then
    set -- "$openwrt/openwrt-feed.tar.gz"
    for f in "$openwrt"/assets/openwrt-*; do
      if [ -f "$f" ]; then set -- "$@" "$f"; fi
    done
  fi
  # The mobile files SHA256SUMS names ("sums" checked them against the
  # mobile jobs' outputs).
  while IFS= read -r name; do
    case "$name" in
      OmniViewPlus_*)
        if [ -z "$mobile" ] || [ ! -f "$mobile/$name" ] || [ -L "$mobile/$name" ]; then
          fail "$name is not in the mobile artifacts${mobile:+ ($mobile)}"
        fi
        set -- "$@" "$mobile/$name"
        ;;
    esac
  done <"$work/wanted-names"
  if [ $# -gt 0 ]; then
    gh release upload "$tag" --repo "$repo" --clobber "$@" >&2 || fail "cannot upload the OpenWrt and mobile files"
  fi
  gh release view "$tag" --repo "$repo" --json assets --jq '.assets[].name' >"$work/names" ||
    fail "cannot list the files of $tag"
  { grep -E '^(openwrt-|OmniViewPlus_)' "$work/names" || true; } >"$work/added-names"
  while IFS= read -r name; do
    if ! grep -q -F -x -- "$name" "$work/wanted-names"; then
      say "deleting $name, left by an earlier attempt"
      gh release delete-asset "$tag" "$name" --repo "$repo" --yes </dev/null >&2 || fail "cannot delete $name"
    fi
  done <"$work/added-names"
  gh release upload "$tag" --repo "$repo" --clobber "$out/SHA256SUMS" "$out/SHA256SUMS.sig" >&2 ||
    fail "cannot upload SHA256SUMS and SHA256SUMS.sig"
}

cmd_latest() {
  if [ "$class" = pre ]; then
    say "$tag is a pre-release: never Latest"
    echo "latest=false"
    return 0
  fi
  tags=$(gh release list --repo "$repo" --limit 100 --exclude-drafts --exclude-pre-releases \
    --json tagName --jq '.[].tagName') || fail "cannot list the releases of $repo"
  top=$(printf '%s\n' "$tags" | grep -v -F -x -- "$tag" | sh "$here/release-version.sh" sort | head -n 1)
  if [ -n "$top" ] && ! sh "$here/release-version.sh" newer "$tag" "$top"; then
    say "$top is a newer full release than $tag: $tag is not marked Latest, and nothing that follows Latest moves back"
    echo "latest=false"
    return 0
  fi
  say "$tag is the newest full release${top:+ (the one before is $top)}: it becomes Latest"
  echo "latest=true"
}

cmd_publish() {
  require_draft
  if [ "$class" = pre ]; then
    say "pre-release $tag: published as a pre-release, not marked Latest"
    gh release edit "$tag" --repo "$repo" --draft=false --prerelease --latest=false >&2
    return 0
  fi
  case "$1" in
    true) gh release edit "$tag" --repo "$repo" --draft=false --prerelease=false --latest >&2 ;;
    false) gh release edit "$tag" --repo "$repo" --draft=false --prerelease=false --latest=false >&2 ;;
    *) fail "publish needs true or false (the latest output), not $1" ;;
  esac
}

[ $# -ge 1 ] || fail "usage: release-publish.sh state|sums|upload|verify|latest|publish ..."
cmd=$1
shift
case "$cmd $#" in
  "state 1") cmd_state "$1" "$work/no-mobile" ;;
  "state 2") cmd_state "$1" "$2" ;;
  "sums 3") cmd_sums "$1" "$2" "" "$work/no-mobile" "$3" ;;
  "sums 5") cmd_sums "$1" "$2" "$3" "$4" "$5" ;;
  "upload 2") cmd_upload "$1" "" "$2" ;;
  "upload 3") cmd_upload "$1" "$2" "$3" ;;
  "verify 1") cmd_verify "$1" "$work/no-mobile" ;;
  "verify 2") cmd_verify "$1" "$2" ;;
  "latest 0") cmd_latest ;;
  "publish 1") cmd_publish "$1" ;;
  *) fail "usage: release-publish.sh state LINES [MOBILE_LINES] | sums OPENWRT LINES [MOBILE MOBILE_LINES] OUT | upload OPENWRT [MOBILE] OUT | verify LINES [MOBILE_LINES] | latest | publish LATEST" ;;
esac
