#!/bin/sh
# The steps of the publish job of .github/workflows/release.yml that change
# or check the GitHub release. It never sees a private key: the job signs
# SHA256SUMS in a step of its own, between "sums" and "upload".
#
# Usage: release-publish.sh COMMAND [ARGS]
#
#   mobile-lines ENABLED ANDROID IOS OUT
#       Writes MOBILE_LINES (below) to OUT from the mobile job's outputs:
#       ENABLED ("true" when mobile/release-cert.sha256 is set) and the
#       "<sha256>  <name>" lines ANDROID and IOS. "true" requires both lines,
#       each one line, ANDROID the APK and IOS the IPA of this tag, so an
#       empty output fails even where "sums" would go on with the OpenWrt
#       lines alone (decision P4-a: with the pin set, the app is required).
#       "false" requires both to be empty and writes an empty OUT.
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

# verify_class PREFIX LABEL LINES DIR: one class of added files (openwrt-
# or OmniViewPlus_). DIR holds the downloaded, signature-verified SHA256SUMS
# and "names", the release's file names. The PREFIX lines of SHA256SUMS must
# be exactly LINES, and the release's PREFIX files exactly the files of LINES,
# with those hashes. LABEL names the class in messages.
verify_class() {
  vc_prefix=$1 vc_label=$2 vc_lines=$3 vc_dir="$4/$1"
  mkdir "$vc_dir"
  { grep -E "^[0-9a-f]{64}  $vc_prefix" "$4/SHA256SUMS" || true; } | LC_ALL=C sort >"$vc_dir/release"
  LC_ALL=C sort "$vc_lines" >"$vc_dir/wanted"
  if ! diff "$vc_dir/wanted" "$vc_dir/release" >&2; then
    fail "the $vc_prefix lines of SHA256SUMS of $tag are not this run's $vc_label files (< this run, > the release)"
  fi
  { grep "^$vc_prefix" "$4/names" || true; } | LC_ALL=C sort >"$vc_dir/have"
  cut -c 67- "$vc_dir/wanted" | LC_ALL=C sort >"$vc_dir/want"
  if ! diff "$vc_dir/want" "$vc_dir/have" >&2; then
    fail "the $vc_prefix files of $tag are not those of SHA256SUMS (< SHA256SUMS, > the release)"
  fi
  if [ -s "$vc_dir/want" ]; then
    mkdir "$vc_dir/files"
    gh release download "$tag" --repo "$repo" --pattern "$vc_prefix*" --dir "$vc_dir/files" >&2 ||
      fail "cannot download the $vc_prefix files of $tag"
    (cd "$vc_dir/files" && sha256sum -c --strict "$vc_dir/wanted") >&2 ||
      fail "an $vc_prefix file of $tag does not match SHA256SUMS"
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
  gh release view "$tag" --repo "$repo" --json assets --jq '.assets[].name' >"$d/names" ||
    fail "cannot list the files of $tag"
  verify_class openwrt- OpenWrt "$1" "$d"
  verify_class OmniViewPlus_ mobile "$2" "$d"
  say "SHA256SUMS of $tag: signature verified, $want GoReleaser lines, $(wc -l <"$1" | tr -d ' ') OpenWrt files and $(wc -l <"$2" | tr -d ' ') mobile files"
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

# artifact_path KIND NAME: where the file NAME of a line is in its artifact
# directory. The openwrt-feed artifact has openwrt-feed.tar.gz at the top and
# the single packages below assets/; the mobile files are at the top.
artifact_path() {
  if [ "$1" = openwrt ] && [ "$2" != openwrt-feed.tar.gz ]; then echo "assets/$2"; else echo "$2"; fi
}

# check_files KIND DIR LINES: the artifact directory DIR holds exactly the
# files of LINES, with their hashes, and no links or special files. KIND is
# openwrt (the openwrt-feed job's output) or mobile (the mobile jobs'
# outputs).
check_files() {
  cf_kind=$1 cf_dir=$2 cf_lines=$3
  case "$cf_kind" in
    openwrt) cf_what="the openwrt-feed artifact" cf_from="the openwrt-feed job's output" cf_job="the openwrt-feed job" ;;
    mobile) cf_what="the mobile artifact directory" cf_from="the mobile jobs' outputs" cf_job="the mobile job" ;;
    *) fail "check_files: unknown kind $cf_kind" ;;
  esac
  if [ ! -d "$cf_dir" ] || [ -L "$cf_dir" ]; then fail "$cf_dir is not a directory"; fi
  if [ -n "$(find "$cf_dir" ! -type f ! -type d | head -n 1)" ]; then
    fail "$cf_what holds links or special files"
  fi
  while IFS= read -r line; do
    artifact_path "$cf_kind" "${line#*  }"
  done <"$cf_lines" | LC_ALL=C sort >"$work/$cf_kind-want"
  (cd "$cf_dir" && find . -type f | sed 's#^\./##' | LC_ALL=C sort) >"$work/$cf_kind-have"
  if ! diff "$work/$cf_kind-want" "$work/$cf_kind-have" >&2; then
    fail "$cf_what does not hold exactly the files of $cf_from (< output, > artifact)"
  fi
  while IFS= read -r line; do
    name=${line#*  }
    [ "$(sha256sum "$cf_dir/$(artifact_path "$cf_kind" "$name")" | cut -d ' ' -f 1)" = "${line%%  *}" ] ||
      fail "$name in $cf_what does not match $cf_job's hash"
  done <"$cf_lines"
}

# check_artifact OPENWRT LINES: exactly the files of LINES, with their hashes.
check_artifact() {
  if [ ! -d "$1" ] || [ -L "$1" ]; then fail "$1 is not a directory"; fi
  [ -s "$2" ] || fail "no OpenWrt lines: the openwrt-feed job's output is empty"
  check_files openwrt "$1" "$2"
}

# check_mobile_artifact MOBILE MOBILE_LINES: exactly the files of
# MOBILE_LINES, with their hashes, directly in MOBILE.
check_mobile_artifact() {
  check_files mobile "$1" "$2"
}

# cmd_mobile_lines ENABLED ANDROID IOS OUT
cmd_mobile_lines() {
  ml_out=$4
  case "$1" in
    true)
      if [ -z "$2" ] || [ -z "$3" ]; then
        fail "the app is required (mobile/release-cert.sha256 is set), but the mobile job's android or ios output is empty"
      fi
      for ml_line in "$2" "$3"; do
        [ "$(printf '%s\n' "$ml_line" | wc -l | tr -d ' ')" -eq 1 ] ||
          fail "each of the mobile job's android and ios outputs must be one line"
      done
      case "$2" in
        *"  OmniViewPlus_${version}_android.apk") ;;
        *) fail "the android output is not the APK line of $tag: $2" ;;
      esac
      case "$3" in
        *"  OmniViewPlus_${version}_ios_unsigned.ipa") ;;
        *) fail "the ios output is not the IPA line of $tag: $3" ;;
      esac
      printf '%s\n%s\n' "$2" "$3" >"$work/mobile-lines"
      check_mobile_lines "$work/mobile-lines"
      cp "$work/mobile-lines" "$ml_out"
      ;;
    false)
      [ -z "$2$3" ] || fail "the app is skipped (mobile/release-cert.sha256 is all zeros), but the mobile job has android or ios outputs"
      : >"$ml_out"
      ;;
    *) fail "the mobile job's enabled output is neither true nor false: $1" ;;
  esac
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

[ $# -ge 1 ] || fail "usage: release-publish.sh mobile-lines|state|sums|upload|verify|latest|publish ..."
cmd=$1
shift
case "$cmd $#" in
  "state 1") cmd_state "$1" "$work/no-mobile" ;;
  "state 2") cmd_state "$1" "$2" ;;
  "mobile-lines 4") cmd_mobile_lines "$1" "$2" "$3" "$4" ;;
  "sums 3") cmd_sums "$1" "$2" "" "$work/no-mobile" "$3" ;;
  "sums 5") cmd_sums "$1" "$2" "$3" "$4" "$5" ;;
  "upload 2") cmd_upload "$1" "" "$2" ;;
  "upload 3") cmd_upload "$1" "$2" "$3" ;;
  "verify 1") cmd_verify "$1" "$work/no-mobile" ;;
  "verify 2") cmd_verify "$1" "$2" ;;
  "latest 0") cmd_latest ;;
  "publish 1") cmd_publish "$1" ;;
  *) fail "usage: release-publish.sh mobile-lines ENABLED ANDROID IOS OUT | state LINES [MOBILE_LINES] | sums OPENWRT LINES [MOBILE MOBILE_LINES] OUT | upload OPENWRT [MOBILE] OUT | verify LINES [MOBILE_LINES] | latest | publish LATEST" ;;
esac
