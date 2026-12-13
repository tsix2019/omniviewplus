#!/bin/sh
# Prints one SHA-256 over every regular file below DIR: its path relative to
# DIR and its content. Two directories have the same digest exactly when they
# hold the same files with the same bytes (directories themselves, modes and
# times are not counted).
#
# Used by .github/workflows/release.yml to bind an artifact to the job that
# made it: artifacts are writable by every job of the run, job outputs are
# not. The producing job publishes the digest of what it uploads as a job
# output, and every consuming job compares the digest of what it downloaded
# with that output before it uses a byte of it.
#
# Usage: tree-digest.sh DIR
# Fails on an empty DIR, on anything that is not a regular file or a
# directory (links, devices), and on hidden files and names with a newline or
# a backslash: actions/upload-artifact leaves hidden files out, and
# sha256sum escapes the other names, so neither could be bound reliably.
set -eu

fail() {
  echo "tree-digest.sh: $*" >&2
  exit 1
}

[ $# -eq 1 ] || fail "usage: tree-digest.sh DIR"
dir=$1
if [ ! -d "$dir" ] || [ -L "$dir" ]; then fail "$dir is not a directory"; fi
cd "$dir"
nl='
'
if [ -n "$(find . -mindepth 1 \( -name "*$nl*" -o -name '*\\*' \) -print | head -n 1)" ]; then
  fail "$dir has a name with a newline or a backslash"
fi
if [ -n "$(find . -mindepth 1 -name '.*' -print | head -n 1)" ]; then
  fail "$dir has hidden files, which artifacts leave out"
fi
if [ -n "$(find . -mindepth 1 ! -type f ! -type d -print | head -n 1)" ]; then
  fail "$dir has links or special files"
fi
[ -n "$(find . -type f -print | head -n 1)" ] || fail "$dir has no files"
sums=$(mktemp)
trap 'rm -f "$sums"' EXIT
find . -type f -print | LC_ALL=C sort | {
  while IFS= read -r f; do
    sha256sum "$f" || exit 1
  done
} >"$sums" || fail "cannot read every file of $dir"
sha256sum <"$sums" | cut -d ' ' -f 1
