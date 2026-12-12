#!/bin/sh
# Prints the build matrix of .github/workflows/openwrt.yml as JSON, read from
# packaging/openwrt/targets.txt.
# Usage: matrix.sh all|x86_64
set -eu

here=$(cd "$(dirname "$0")/.." && pwd)
filter=${1:-all}
case "$filter" in
  all | x86_64) ;;
  *)
    echo "usage: matrix.sh all|x86_64" >&2
    exit 2
    ;;
esac

first=1
printf '{"include":['
while read -r series sdk arch rest; do
  case "$series" in '' | '#'*) continue ;; esac
  if [ -n "$rest" ] || [ -z "$arch" ]; then
    echo "matrix.sh: bad line in targets.txt: $series $sdk $arch $rest" >&2
    exit 1
  fi
  [ "$filter" = all ] || [ "$arch" = "$filter" ] || continue
  case "$series" in
    24.10) format=ipk ;;
    25.12) format=apk ;;
    *)
      echo "matrix.sh: unknown feed series $series" >&2
      exit 1
      ;;
  esac
  [ "$first" -eq 1 ] || printf ','
  first=0
  printf '{"series":"%s","sdk":"%s","arch":"%s","format":"%s"}' "$series" "$sdk" "$arch" "$format"
done <"$here/targets.txt"
printf ']}\n'
