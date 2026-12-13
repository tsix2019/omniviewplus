#!/bin/sh
# Assembles the OmniViewPlus agent package for Synology DSM 7 without the
# Synology toolkit. An .spk is an uncompressed tar holding INFO (first),
# package.tgz (the files installed to /var/packages/OmniViewPlusAgent/target:
# bin/ovp-agent, its install-type marker bin/.install-type, LICENSE, NOTICE),
# scripts/, conf/, WIZARD_UIFILES/, LICENSE and the two icons.
#
#   build.sh VERSION ARCH AGENT_BINARY OUT_DIR
#
# VERSION is x.y.z (DSM versions are numeric, so pre-releases such as
# 0.5.0-rc.1 are refused; the package version is VERSION-0001). ARCH is
# x86_64, aarch64 or armv7; AGENT_BINARY is the ovp-agent of the matching
# linux release archive (amd64, arm64, armv7). Writes
# OUT_DIR/omniviewplus-agent_VERSION_synology_ARCH.spk and prints its path.
# Exits with 2 on bad arguments.
#
# The output is reproducible: owners, modes, member order and times are
# fixed (times: SOURCE_DATE_EPOCH, default 0). Needs GNU tar (1.28 or later,
# for --sort), gzip and md5sum, so it runs on Linux, not with BSD tar.
set -eu
LC_ALL=C
export LC_ALL

usage() {
  echo "usage: $0 VERSION ARCH AGENT_BINARY OUT_DIR" >&2
  exit 2
}
[ $# -eq 4 ] || usage
VERSION=$1
ARCH=$2
BINARY=$3
OUT=$4

case "$VERSION" in
  *[!0-9.]* | .* | *. | *..*) VERSION_OK=no ;;
  *.*.*.*) VERSION_OK=no ;;
  *.*.*) VERSION_OK=yes ;;
  *) VERSION_OK=no ;;
esac
if [ "$VERSION_OK" != yes ]; then
  echo "build.sh: version must be x.y.z (no pre-releases), got '$VERSION'" >&2
  exit 2
fi
EPOCH=${SOURCE_DATE_EPOCH:-0}
case "$EPOCH" in
  '' | *[!0-9]*)
    echo "build.sh: SOURCE_DATE_EPOCH must be a number of seconds" >&2
    exit 2
    ;;
esac

# DSM matches the platform names of the "arch" key, not family names. These
# lists follow SynoCommunity spksrc (toolchain/syno-*-7.1) and the NetBird
# package; see the platform table in Synology's developer guide (not checked
# on hardware).
case "$ARCH" in
  x86_64)
    PLATFORMS="apollolake avoton braswell broadwell broadwellnk broadwellnkv2 broadwellntb broadwellntbap bromolow cedarview coffeelake denverton epyc7002 epyc7003 epyc7003ntb geminilake geminilakenk grantley icelaked kvmx64 purley r1000 r1000nk skylaked v1000 v1000nk"
    ;;
  aarch64)
    PLATFORMS="armada37xx rtd1296 rtd1619 rtd1619b"
    ;;
  armv7)
    PLATFORMS="alpine alpine4k armada370 armada375 armada38x armadaxp monaco"
    ;;
  *)
    echo "build.sh: unknown arch '$ARCH' (x86_64, aarch64 or armv7)" >&2
    exit 2
    ;;
esac
if [ ! -f "$BINARY" ]; then
  echo "build.sh: $BINARY not found" >&2
  exit 2
fi

HERE=$(cd "$(dirname "$0")" && pwd)
ROOT=$(cd "$HERE/../../.." && pwd)

umask 022
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT

# tarc DIR MEMBER... writes a reproducible tar of the members to stdout.
tarc() {
  (cd "$1" && shift && tar --format=gnu --sort=name --owner=0 --group=0 --numeric-owner \
    --mtime="@$EPOCH" -cf - "$@")
}

# package.tgz: extracted to /var/packages/OmniViewPlusAgent/target.
mkdir -p "$WORK/target/bin" "$WORK/spk"
cp "$BINARY" "$WORK/target/bin/ovp-agent"
# Decision P3-ac: the marker next to the binary tells the agent that the
# package owns it also when an administrator runs it from a shell, which
# lacks the service's OVP_INSTALL_TYPE=package; "update" then refuses.
printf 'package\n' >"$WORK/target/bin/.install-type"
cp "$ROOT/LICENSE" "$ROOT/NOTICE" "$WORK/target/"

cp -R "$HERE/scripts" "$HERE/conf" "$HERE/WIZARD_UIFILES" "$WORK/spk/"
cp "$HERE/PACKAGE_ICON.PNG" "$HERE/PACKAGE_ICON_256.PNG" "$WORK/spk/"
cp "$ROOT/LICENSE" "$WORK/spk/LICENSE"

# Fixed modes, whatever the checkout and the umask gave.
find "$WORK/target" "$WORK/spk" -type d -exec chmod 0755 {} +
find "$WORK/target" "$WORK/spk" -type f -exec chmod 0644 {} +
chmod 0755 "$WORK/target/bin/ovp-agent" "$WORK/spk/scripts/"*

tarc "$WORK/target" bin LICENSE NOTICE | gzip -n -9 >"$WORK/spk/package.tgz"

# extractsize: the size of the installed files in KiB, counted in bytes so
# that it does not depend on the build machine's file system.
BYTES=$(find "$WORK/target" -type f -exec cat {} + | wc -c)
EXTRACTSIZE=$(((BYTES + 1023) / 1024))
CHECKSUM=$(md5sum "$WORK/spk/package.tgz" | cut -d ' ' -f1)

cat >"$WORK/spk/INFO" <<EOF
package="OmniViewPlusAgent"
version="$VERSION-0001"
os_min_ver="7.0-40000"
displayname="OmniViewPlus Agent"
displayname_chs="OmniViewPlus 采集端"
description="Reports the metrics of this NAS to an OmniViewPlus hub. Runs as an unprivileged package user, so SMART data, container metrics and btrfs pool details are not available."
description_chs="把这台 NAS 的指标上报给 OmniViewPlus 服务端。以无特权的套件用户运行，因此读不到 SMART 数据、容器指标和 btrfs 存储池详情。"
arch="$PLATFORMS"
maintainer="tsix2019"
maintainer_url="https://github.com/tsix2019/omniviewplus"
support_url="https://github.com/tsix2019/omniviewplus/issues"
helpurl="https://tsix2019.github.io/omniviewplus/guide/install-synology"
ctl_stop="yes"
extractsize="$EXTRACTSIZE"
checksum="$CHECKSUM"
EOF
chmod 0644 "$WORK/spk/INFO" "$WORK/spk/package.tgz"

mkdir -p "$OUT"
SPK="$(cd "$OUT" && pwd)/omniviewplus-agent_${VERSION}_synology_${ARCH}.spk"
tarc "$WORK/spk" INFO package.tgz scripts conf WIZARD_UIFILES LICENSE PACKAGE_ICON.PNG PACKAGE_ICON_256.PNG >"$WORK/out.spk"
mv -f "$WORK/out.spk" "$SPK"
echo "$SPK"
