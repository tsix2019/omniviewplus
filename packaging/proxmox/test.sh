#!/usr/bin/env bash
# Static checks for the Proxmox VE scripts. They only run on a Proxmox VE
# node, so this checks syntax, shellcheck, the trust rules of this
# repository's script (decision P3-m), the community-scripts rules that can
# be checked mechanically for the community copy, and that the community
# files agree with each other. packaging/proxmox/proxmox_test.go runs this
# repository's script against a fake GitHub and fake pct/pveam.
# Needs bash, grep, sed, shellcheck and jq.
set -euo pipefail
cd "$(dirname "$0")"

LXC=omniviewplus-lxc.sh
CT=community/ct/omniviewplus.sh
INSTALL=community/install/omniviewplus-install.sh
META=community/json/omniviewplus.json
ASSET='"ovp-hub" "tsix2019/omniviewplus" "prebuild" "latest" "/opt/ovp-hub" "ovp-hub_*_linux_$(arch_resolve).tar.gz"'

fail() {
  echo "proxmox-test: FAIL: $*" >&2
  exit 1
}
has() { grep -qF -- "$2" "$1" || fail "$1: missing: $2"; }
hasnt() {
  if grep -qE -- "$2" "$1"; then
    fail "$1: must not contain: $2"
  fi
}

for f in "$LXC" "$CT" "$INSTALL" "$META" SUBMITTING.md community/README.md; do
  [[ -f "$f" ]] || fail "$f does not exist"
done

bash -n "$LXC"
bash -n "$CT"
bash -n "$INSTALL"

# --- This repository's script (P3-m) ---

# Every warning counts here, style included.
shellcheck -s bash "$LXC"

# Nothing downloaded is run as a script, and nothing is taken from a branch.
hasnt "$LXC" '\| *(ba|da|z)?sh\b|source +<\(|\. +<\(|bash +-c +"\$\(curl|eval '
hasnt "$LXC" 'build\.func|fetch_and_deploy_gh_release|community-scripts/core'
hasnt "$LXC" 'refs/heads|/(main|master)/'
# The only raw.githubusercontent.com URL is the usage line, and it names a tag.
while IFS= read -r url; do
  [[ "$url" =~ ^https://raw\.githubusercontent\.com/tsix2019/omniviewplus/v[0-9]+\.[0-9]+\.[0-9]+/packaging/proxmox/omniviewplus-lxc\.sh$ ]] ||
    fail "$LXC: $url is not this script at a release tag"
done < <(grep -oE 'https://raw\.githubusercontent\.com/[^ "]*' "$LXC")
# Downloads are HTTPS only, also after redirects.
has "$LXC" "curl -fsSL --proto '=https' --proto-redir '=https'"
[[ "$(grep -cE '^[^#]*\bcurl -' "$LXC")" -eq 1 ]] || fail "$LXC: every download must go through fetch()"
# The key block is where proxmox_test.go and the release process expect it,
# and the placeholder is refused before anything is downloaded.
has "$LXC" '# BEGIN OVP RELEASE KEY'
has "$LXC" '# END OVP RELEASE KEY'
has "$LXC" '[ "$RELEASE_KEY_PEM" != "$PLACEHOLDER_KEY_PEM" ] || die "$KEY_NOT_SET"'
main_body=$(sed -n '/^main() {$/,/^}$/p' "$LXC")
[[ "$main_body" == *$'check_release_key\n  download_release\n  pick_template\n  create_container'* ]] ||
  fail "$LXC: main must verify the release before it creates a container"
# The container is unprivileged; the hub is the archive's unit, not root.
has "$LXC" '--unprivileged 1'
has "$LXC" 'install -m 0644 "$x/deploy/ovp-hub.service" /etc/systemd/system/ovp-hub.service'
hasnt "$LXC" '--password|--ssh-public-keys|privileged 0|User=root'

# --- The community-scripts copy (community/) ---

# The copy says in place that it does not verify and where the verified
# script is (it may not carry comments of its own).
has community/README.md 'They do **not verify signatures**.'
has community/README.md '../omniviewplus-lxc.sh'

# SC1090/SC1091: the engine is sourced at run time. SC2034/SC2154: variables
# are read or set by the engine, not by these files.
shellcheck -s bash -S warning -e SC1090,SC1091,SC2034,SC2154 "$CT" "$INSTALL"
jq -e . "$META" >/dev/null

# The engine derives the install script name from APP.
app=$(sed -n 's/^APP="\(.*\)"$/\1/p' "$CT")
nsapp=$(printf '%s' "$app" | tr '[:upper:]' '[:lower:]' | tr -d ' ')
[[ "$nsapp" == "omniviewplus" ]] || fail "APP=\"$app\" does not map to omniviewplus"
[[ "$INSTALL" == "community/install/${nsapp}-install.sh" ]] || fail "install script name does not match APP"

# Line 2 is the scripts root of the DevScripts repository, where the files
# are submitted (SUBMITTING.md). The copy is not run from this repository.
[[ "$(sed -n 2p "$CT")" == '_CS_DEFAULT_URL="https://raw.githubusercontent.com/community-scripts/DevScripts/main"' ]] ||
  fail "$CT: line 2 must set _CS_DEFAULT_URL to the DevScripts repository"

# Structure required by community-scripts.
[[ "$(grep -cE '^(function [a-z_]+|[a-z_]+)\(\) \{' "$CT")" -eq 1 ]] || fail "$CT: exactly one function (update_script) is allowed"
has "$CT" 'function update_script() {'
has "$CT" 'if check_for_gh_release "ovp-hub" "tsix2019/omniviewplus"; then'
has "$CT" 'CLEAN_INSTALL=1 CLEAN_INSTALL_KEEP="data .env" fetch_and_deploy_gh_release '"$ASSET"
has "$CT" 'var_unprivileged="${var_unprivileged:-1}"'
has "$CT" 'var_os="${var_os:-debian}"'
has "$CT" 'http://${IP}:4399'
has "$CT" 'echo "package" >/opt/ovp-hub/.install-type'
[[ "$(grep -cE '^(function [a-z_]+|[a-z_]+)\(\) \{' "$INSTALL")" -eq 0 ]] || fail "$INSTALL: no functions are allowed"
has "$INSTALL" 'fetch_and_deploy_gh_release '"$ASSET"
has "$INSTALL" 'OVP_INSTALL_TYPE=package'
has "$INSTALL" 'echo "package" >/opt/ovp-hub/.install-type'
has "$INSTALL" 'OVP_DATA_DIR=/opt/ovp-hub/data'
has "$INSTALL" 'OVP_LISTEN=:4399'
has "$INSTALL" 'ExecStart=/opt/ovp-hub/ovp-hub serve'
has "$INSTALL" 'EnvironmentFile=/opt/ovp-hub/.env'
has "$INSTALL" 'systemctl enable -q --now ovp-hub'
[[ "$(tail -n 3 "$INSTALL")" == $'motd_ssh\ncustomize\ncleanup_lxc' ]] || fail "$INSTALL: must end with motd_ssh, customize, cleanup_lxc"

# Things community-scripts rejects.
for f in "$CT" "$INSTALL"; do
  hasnt "$f" 'apt-get|useradd|adduser|docker|sudo |git (clone|pull)|daemon-reload|\$\{?APP\}? (setup|Installation)'
done

# Metadata agrees with the scripts.
jq -e '.slug == "omniviewplus" and .type == "ct" and .interface_port == 4399
       and .updateable == true and .privileged == false
       and .install_methods[0].script == "ct/omniviewplus.sh"
       and .install_methods[0].config_path == "/opt/ovp-hub/.env"
       and (.notes | length) <= 3' "$META" >/dev/null || fail "$META: unexpected field values"
for pair in cpu:var_cpu ram:var_ram hdd:var_disk version:var_version; do
  want=$(sed -n "s/^${pair#*:}=\"\${${pair#*:}:-\(.*\)}\"\$/\1/p" "$CT")
  got=$(jq -r ".install_methods[0].resources.${pair%%:*}" "$META")
  [[ -n "$want" && "$want" == "$got" ]] || fail "$META: resources.${pair%%:*}=$got but $CT has ${pair#*:}=$want"
done
arm=$(sed -n 's/^var_arm64="${var_arm64:-\(.*\)}"$/\1/p' "$CT")
archs=$(jq -c '.architectures' "$META")
case "$arm:$archs" in
  'yes:["amd64","arm64"]' | 'no:["amd64"]') ;;
  *) fail "var_arm64=$arm does not agree with architectures=$archs" ;;
esac

# Both copies use the same container defaults.
for pair in CORES:var_cpu MEMORY:var_ram DISK:var_disk DEBIAN:var_version; do
  want=$(sed -n "s/^${pair#*:}=\"\${${pair#*:}:-\(.*\)}\"\$/\1/p" "$CT")
  got=$(sed -n "s/^${pair%%:*}=\(.*\)$/\1/p" "$LXC")
  [[ -n "$want" && "$want" == "$got" ]] || fail "$LXC: ${pair%%:*}=$got but $CT has ${pair#*:}=$want"
done

echo "proxmox-test: OK"
