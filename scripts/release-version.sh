#!/bin/sh
# The one rule for release tags, shared by .github/workflows/release.yml,
# .github/workflows/site.yml and scripts/site-add-openwrt-feed.sh.
#
#   release-version.sh class TAG
#       Prints "full" for vMAJOR.MINOR.PATCH and "pre" for a pre-release
#       (v1.2.3-rc.1) or a version with build metadata (v1.2.3+x, which is
#       published like a pre-release). Each number is 0 or has no leading
#       zero, and at most 9 digits. Anything else (v1.2, v01.2.3, 1.2.3)
#       exits 1 with an error.
#   release-version.sh newer A B
#       Exits 0 if version A is greater than version B. Both are full
#       versions, with or without the leading v; anything else exits 2.
#   release-version.sh sort
#       Reads tags, one per line, and prints the full-release tags among them,
#       highest version first. Every other line is dropped. Release lists are
#       ordered by creation date, so a backport (v0.4.9 made after v0.5.0)
#       comes first there; here it does not.
set -eu

num='(0|[1-9][0-9]{0,8})'
ident='[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*'
full_re="v$num\\.$num\\.$num"

fail() {
  echo "release-version.sh: $*" >&2
  exit "${2:-1}"
}

is_full() {
  printf '%s\n' "$1" | grep -Eqx "$full_re"
}

# fields V prints "MAJOR MINOR PATCH" of the full version V (v optional).
fields() {
  v=${1#v}
  is_full "v$v" || fail "not a vMAJOR.MINOR.PATCH version: $1" 2
  printf '%s\n' "$v" | tr . ' '
}

[ $# -ge 1 ] || fail "usage: release-version.sh class TAG | newer A B | sort" 2
cmd=$1
shift
case "$cmd" in
  class)
    [ $# -eq 1 ] || fail "usage: release-version.sh class TAG" 2
    # One line only: a newline in TAG never matches.
    case "$1" in
      *'
'*) fail "the tag is not one line" ;;
    esac
    if is_full "$1"; then
      echo full
    elif printf '%s\n' "$1" | grep -Eqx "$full_re(-$ident)?(\\+$ident)?"; then
      echo pre
    else
      fail "$1 is not a release tag: vMAJOR.MINOR.PATCH, optionally with -PRERELEASE and +BUILD (numbers without leading zeros)"
    fi
    ;;
  newer)
    [ $# -eq 2 ] || fail "usage: release-version.sh newer A B" 2
    a=$(fields "$1")
    b=$(fields "$2")
    # $1 $2 $3: A; $4 $5 $6: B.
    # shellcheck disable=SC2086 # three numbers each
    set -- $a $b
    if [ "$1" -ne "$4" ]; then [ "$1" -gt "$4" ] && exit 0; exit 1; fi
    if [ "$2" -ne "$5" ]; then [ "$2" -gt "$5" ] && exit 0; exit 1; fi
    [ "$3" -gt "$6" ] && exit 0
    exit 1
    ;;
  sort)
    [ $# -eq 0 ] || fail "usage: release-version.sh sort" 2
    grep -Ex "$full_re" | sed 's/^v\([0-9]*\)\.\([0-9]*\)\.\([0-9]*\)$/\1 \2 \3 v\1.\2.\3/' |
      LC_ALL=C sort -u -t ' ' -k1,1nr -k2,2nr -k3,3nr | cut -d ' ' -f 4
    ;;
  *)
    fail "unknown command $cmd (class, newer, sort)" 2
    ;;
esac
