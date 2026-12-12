#!/bin/sh
# Rewrites PKG_VERSION, PKG_RELEASE and the per-architecture PKG_HASH values
# of the omniviewplus-agent OpenWrt package for a GitHub release. The
# release's SHA256SUMS is verified with the project's release key first.
#
# Usage: packaging/openwrt/update-hashes.sh VERSION [--sums FILE --sig FILE]
#   e.g. packaging/openwrt/update-hashes.sh 0.5.0
#   Without --sums/--sig both files are downloaded from the release.
set -eu

usage() {
	echo "usage: $0 VERSION [--sums FILE --sig FILE]" >&2
	exit 2
}

# abs PATH prints PATH relative to the directory the script was started in.
abs() {
	case "$1" in
	/*) printf '%s\n' "$1" ;;
	*) printf '%s/%s\n' "$PWD" "$1" ;;
	esac
}

[ $# -ge 1 ] || usage
case "$1" in
-*) usage ;;
esac
version=${1#v}
shift
# OpenWrt packages exist only for final X.Y.Z releases (apk-tools 3); the
# version also ends up in the download URL, so check it first.
case "$version" in
"" | *[!0-9.]* | .* | *. | *..*) bad_version=1 ;;
*.*.*.*) bad_version=1 ;;
*.*.*) bad_version="" ;;
*) bad_version=1 ;;
esac
if [ -n "$bad_version" ]; then
	echo "$0: version $version is not X.Y.Z" >&2
	exit 2
fi
sums=""
sig=""
while [ $# -gt 0 ]; do
	case "$1" in
	--sums)
		[ $# -ge 2 ] || usage
		sums=$(abs "$2")
		shift 2
		;;
	--sig)
		[ $# -ge 2 ] || usage
		sig=$(abs "$2")
		shift 2
		;;
	*) usage ;;
	esac
done
if [ -n "$sums" ] || [ -n "$sig" ]; then
	if [ -z "$sums" ] || [ -z "$sig" ]; then usage; fi
fi

cd "$(dirname "$0")/../.."
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
if [ -z "$sums" ]; then
	base="https://github.com/tsix2019/omniviewplus/releases/download/v$version"
	curl -fsSL -o "$tmp/SHA256SUMS" "$base/SHA256SUMS"
	curl -fsSL -o "$tmp/SHA256SUMS.sig" "$base/SHA256SUMS.sig"
	sums=$tmp/SHA256SUMS
	sig=$tmp/SHA256SUMS.sig
fi

go run ./internal/ghrelease/cmd/relsign verify -in "$sums" -sig "$sig"
go run ./scripts/openwrthash -makefile packaging/openwrt/omniviewplus-agent/Makefile -sums "$sums" -version "$version"
