#!/bin/sh
# Checks the package manager manifests GoReleaser generated for a release
# (phase 3 plan 4, decision P3-l) against that release's SHA256SUMS:
#
#   sh scripts/check-pkg-manifests.sh SUMS TAG VERSION CASK SCOOP [WINGET_DIR]
#
# SUMS is the release's SHA256SUMS, whose signature the caller has already
# verified. TAG is the release tag (v0.5.0) and VERSION GoReleaser's version
# (0.5.0). CASK is Casks/ovp-agent.rb, SCOOP ovp-agent.json, and WINGET_DIR,
# if given, a directory with exactly one *.installer.yaml below it.
#
# Every download in a manifest must be one agent archive of this release,
# https://github.com/tsix2019/omniviewplus/releases/download/TAG/<archive>,
# each expected archive exactly once, and its hash must be the archive's line
# in SUMS. The archives are not byte-reproducible across re-runs (only the
# uncompressed agents are, D46), so this also catches manifests left by an
# earlier attempt of the release job. Used by release.yml (release and
# packages jobs) and ci.yml (snapshot job); tested by
# scripts/test-check-pkg-manifests.sh. Needs awk, grep, sed and jq.
set -eu

fail() {
	echo "check-pkg-manifests: FAIL: $*" >&2
	exit 1
}

[ "$#" -eq 5 ] || [ "$#" -eq 6 ] ||
	fail "usage: check-pkg-manifests.sh SUMS TAG VERSION CASK SCOOP [WINGET_DIR]"
sums=$1 tag=$2 version=$3 cask=$4 scoop=$5 winget=${6:-}

# Tag-like characters only: they end up in URLs and file names.
for v in "$tag" "$version"; do
	case "$v" in
	'' | *[!0-9A-Za-z.+-]*) fail "not a tag or version: $v" ;;
	esac
done
case "$tag" in
v*) ;;
*) fail "the tag must start with v: $tag" ;;
esac

regular() {
	if [ -L "$1" ] || [ ! -f "$1" ]; then
		fail "$1 is not a regular file"
	fi
}
regular "$sums"
regular "$cask"
regular "$scoop"

base="https://github.com/tsix2019/omniviewplus/releases/download/$tag"

# signed NAME: the SHA-256 of NAME in SUMS, which must have exactly one line
# for it, in GoReleaser's "<sha256>  <name>" format.
signed() {
	n=$(awk -v n="$1" 'substr($0, 67) == n' "$sums" | wc -l)
	[ "$n" -eq 1 ] || fail "SHA256SUMS has $n lines for $1, want 1"
	line=$(awk -v n="$1" 'substr($0, 67) == n' "$sums")
	printf '%s\n' "$line" | grep -Eqx '[0-9a-f]{64}  .+' || fail "malformed SHA256SUMS line for $1"
	printf '%s\n' "${line%% *}"
}

# match FILE NAME HASH: HASH (64 lowercase hex digits) is NAME's signed hash.
match() {
	printf '%s\n' "$3" | grep -Eqx '[0-9a-f]{64}' || fail "$1: not a SHA-256 for $2: $3"
	want=$(signed "$2")
	[ "$3" = "$want" ] || fail "$1: the hash of $2 is $3, but SHA256SUMS says $want"
	echo "ok $2 ($1)"
}

# --- Homebrew cask ---
# GoReleaser writes one sha256 line and then one url line per platform. The
# URL names the archive with #{version}, the cask's version.
[ "$(grep -c -F -x "  version \"$version\"" "$cask" || true)" -eq 1 ] ||
	fail "$cask: want exactly one line: version \"$version\""
[ "$(grep -c -E '^[[:space:]]*version[[:space:]]' "$cask" || true)" -eq 1 ] ||
	fail "$cask: more than one version line"
[ "$(grep -c -E '^[[:space:]]*sha256[[:space:]]' "$cask" || true)" -eq 4 ] ||
	fail "$cask: want 4 sha256 lines"
[ "$(grep -c -E '^[[:space:]]*url[[:space:]]' "$cask" || true)" -eq 4 ] ||
	fail "$cask: want 4 url lines"
pairs=$(awk -v base="$base" '
	function bad(m) { print "BAD " m; exit }
	/^[[:space:]]*sha256[[:space:]]/ {
		if (sha != "") bad("two sha256 lines without a url between them")
		if (!match($0, /^[[:space:]]*sha256 "[0-9a-f]+"$/)) bad("malformed: " $0)
		sha = $0; sub(/^[[:space:]]*sha256 "/, "", sha); sub(/"$/, "", sha)
		next
	}
	/^[[:space:]]*url[[:space:]]/ {
		if (sha == "") bad("a url line without a sha256 line before it")
		u = $0; sub(/^[[:space:]]*url "/, "", u)
		if (u == $0 || substr(u, length(u)) != "\"") bad("malformed: " $0)
		u = substr(u, 1, length(u) - 1)
		p = base "/ovp-agent_#{version}_"
		if (substr(u, 1, length(p)) != p) bad("not an archive of this release: " u)
		rest = substr(u, length(p) + 1)
		if (rest !~ /^(darwin|linux)_(amd64|arm64)\.tar\.gz$/) bad("not an expected archive: " u)
		print sha, rest
		sha = ""
	}
	END { if (sha != "") print "BAD a sha256 line without a url line" }
' "$cask")
case "$pairs" in
*BAD*) fail "$cask: $(printf '%s\n' "$pairs" | sed -n 's/^.*BAD //p' | head -n 1)" ;;
esac
got=$(printf '%s\n' "$pairs" | awk '{ print $2 }' | LC_ALL=C sort | tr '\n' ' ')
[ "$got" = "darwin_amd64.tar.gz darwin_arm64.tar.gz linux_amd64.tar.gz linux_arm64.tar.gz " ] ||
	fail "$cask: want each of darwin and linux, amd64 and arm64 once, got: $got"
printf '%s\n' "$pairs" | while read -r sha rest; do
	match "$cask" "ovp-agent_${version}_$rest" "$sha"
done

# --- Scoop manifest ---
# Only the keys GoReleaser v2.20.6 writes for this config; anything else
# (installer scripts, autoupdate, a second download) is refused.
jq -e --arg v "$version" '
	type == "object" and
	(keys - ["architecture", "description", "homepage", "license", "post_install", "version"]) == [] and
	.version == $v and
	(.architecture | type == "object" and keys == ["64bit", "arm64"]) and
	all(.architecture[]; type == "object" and
		(keys - ["bin", "hash", "url"]) == [] and
		(.url | type == "string") and (.hash | type == "string"))
' "$scoop" >/dev/null || fail "$scoop: unexpected structure, keys or version"
for a in 64bit:amd64 arm64:arm64; do
	key=${a%%:*} arch=${a#*:}
	name="ovp-agent_${version}_windows_$arch.zip"
	url=$(jq -r --arg k "$key" '.architecture[$k].url' "$scoop")
	[ "$url" = "$base/$name" ] || fail "$scoop: $key url is $url, want $base/$name"
	match "$scoop" "$name" "$(jq -r --arg k "$key" '.architecture[$k].hash' "$scoop")"
done

# --- WinGet installer manifest (kept for the manual pull request) ---
if [ -n "$winget" ]; then
	if [ -L "$winget" ] || [ ! -d "$winget" ]; then
		fail "$winget is not a directory"
	fi
	n=$(find "$winget" -name '*.installer.yaml' | wc -l)
	[ "$n" -eq 1 ] || fail "$winget: want one *.installer.yaml, found $n"
	inst=$(find "$winget" -name '*.installer.yaml')
	regular "$inst"
	[ "$(grep -c -F -x "PackageVersion: $version" "$inst" || true)" -eq 1 ] ||
		fail "$inst: want PackageVersion: $version"
	[ "$(grep -c -E '^[[:space:]]*InstallerUrl:' "$inst" || true)" -eq 2 ] ||
		fail "$inst: want 2 InstallerUrl lines"
	[ "$(grep -c -E '^[[:space:]]*InstallerSha256:' "$inst" || true)" -eq 2 ] ||
		fail "$inst: want 2 InstallerSha256 lines"
	pairs=$(awk -v base="$base" '
		function bad(m) { print "BAD " m; exit }
		/^[[:space:]]*InstallerUrl:/ {
			if (u != "") bad("two InstallerUrl lines without an InstallerSha256 between them")
			u = $0; sub(/^[[:space:]]*InstallerUrl: /, "", u)
			p = base "/"
			if (substr(u, 1, length(p)) != p) bad("not an archive of this release: " u)
			u = substr(u, length(p) + 1)
			next
		}
		/^[[:space:]]*InstallerSha256:/ {
			if (u == "") bad("an InstallerSha256 line without an InstallerUrl line before it")
			s = $0; sub(/^[[:space:]]*InstallerSha256: /, "", s)
			print s, u
			u = ""
		}
		END { if (u != "") print "BAD an InstallerUrl line without an InstallerSha256 line" }
	' "$inst")
	case "$pairs" in
	*BAD*) fail "$inst: $(printf '%s\n' "$pairs" | sed -n 's/^.*BAD //p' | head -n 1)" ;;
	esac
	got=$(printf '%s\n' "$pairs" | awk '{ print $2 }' | LC_ALL=C sort | tr '\n' ' ')
	[ "$got" = "ovp-agent_${version}_windows_amd64.zip ovp-agent_${version}_windows_arm64.zip " ] ||
		fail "$inst: want the windows amd64 and arm64 archives once each, got: $got"
	printf '%s\n' "$pairs" | while read -r sha name; do
		match "$inst" "$name" "$sha"
	done
fi

echo "check-pkg-manifests: OK"
