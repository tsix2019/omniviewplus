#!/bin/sh
# Fails unless every action a workflow uses is pinned:
# - GitHub's own actions (actions/*) by tag;
# - every other action by a full 40-hex commit SHA, followed by a comment
#   naming the version, for example
#     uses: docker/login-action@8aa5831fb8d48d8f76594c7ddde61ae58019f550 # v4.8.0
# - a container action (docker://) by an image digest (@sha256:...);
# - local actions and reusable workflows (./...) as they are.
# A tag can be moved to other code at any time; a commit cannot. Dependabot
# (.github/dependabot.yml) updates the SHA and the comment together.
#
# Usage: check-action-pins.sh [FILE...]   (default: .github/workflows/*.yml
# and *.yaml, from the repository root)
set -eu

if [ $# -eq 0 ]; then
  cd "$(dirname "$0")/.."
  for f in .github/workflows/*.yml .github/workflows/*.yaml; do
    if [ -f "$f" ]; then set -- "$@" "$f"; fi
  done
fi
[ $# -gt 0 ] || {
  echo "check-action-pins.sh: no workflow files" >&2
  exit 1
}

tmp=$(mktemp)
trap 'rm -f "$tmp"' EXIT
bad=0
n=0
for f in "$@"; do
  # "uses:" as a key, also as the first key of a list item; the value may be
  # quoted.
  grep -n -E '^[[:space:]]*(-[[:space:]]+)?uses:' "$f" >"$tmp" || true
  while IFS= read -r line; do
    n=$((n + 1))
    lineno=${line%%:*}
    rest=$(printf '%s\n' "${line#*:}" | sed -E 's/^[[:space:]]*(-[[:space:]]+)?uses:[[:space:]]*//')
    ref=$(printf '%s\n' "$rest" | sed -E 's/^["'\'']?([^"'\''[:space:]#]*)["'\'']?.*$/\1/')
    comment=$(printf '%s\n' "$rest" | sed -n -E 's/^[^#]*#[[:space:]]*(.*)$/\1/p')
    ok=0
    case "$ref" in
      ./*) ok=1 ;;
      actions/*@?*) ok=1 ;;
      docker://*)
        if printf '%s\n' "$ref" | grep -Eqx 'docker://[^@[:space:]]+@sha256:[0-9a-f]{64}'; then ok=1; fi
        ;;
      *)
        if printf '%s\n' "$ref" | grep -Eqx '[A-Za-z0-9_.-]+/[A-Za-z0-9_./-]+@[0-9a-f]{40}' &&
          printf '%s\n' "$comment" | grep -Eq '^v[0-9]+(\.[0-9]+)*([^[:space:]]*)?([[:space:]]|$)'; then
          ok=1
        fi
        ;;
    esac
    if [ "$ok" -ne 1 ]; then
      echo "$f:$lineno: not pinned: $ref${comment:+ # $comment} (third-party actions need @<40-hex commit SHA> # vX.Y.Z)" >&2
      bad=$((bad + 1))
    fi
  done <"$tmp"
done
if [ "$bad" -ne 0 ]; then
  echo "check-action-pins.sh: $bad of $n uses lines are not pinned" >&2
  exit 1
fi
echo "check-action-pins.sh: all $n uses lines are pinned"
