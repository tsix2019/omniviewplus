#!/bin/sh
# Prints the OpenWrt build matrix of .github/workflows/release.yml (all) and
# openwrt.yml (x86_64) as JSON, read from
# packaging/openwrt/targets.txt. Nothing is printed unless the whole file is
# valid.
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
[ -r "$here/targets.txt" ] || {
  echo "matrix.sh: cannot read $here/targets.txt" >&2
  exit 1
}

body=
while read -r series sdk arch rest || [ -n "$series" ]; do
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
  [ -z "$body" ] || body="$body,"
  body="$body{\"series\":\"$series\",\"sdk\":\"$sdk\",\"arch\":\"$arch\",\"format\":\"$format\"}"
done <"$here/targets.txt"
printf '{"include":[%s]}\n' "$body"
