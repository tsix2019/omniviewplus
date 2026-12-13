#!/usr/bin/env bash
_CS_DEFAULT_URL="https://raw.githubusercontent.com/community-scripts/DevScripts/main"
_cs_boot="${COMMUNITY_SCRIPTS_CORE_DIR:-$(dirname "${BASH_SOURCE[0]}")/../../core}/core/build.func"
source "$_cs_boot" 2>/dev/null || source <(curl -fsSL "${COMMUNITY_SCRIPTS_CORE_URL:-https://raw.githubusercontent.com/community-scripts/core/main}/core/build.func")
# Copyright (c) 2021-2026 community-scripts ORG
# Author: tsix2019
# License: MIT | https://github.com/community-scripts/DevScripts/raw/main/LICENSE
# Source: https://github.com/tsix2019/omniviewplus

APP="OmniViewPlus"
var_tags="${var_tags:-monitoring}"
var_cpu="${var_cpu:-1}"
var_ram="${var_ram:-512}"
var_disk="${var_disk:-4}"
var_os="${var_os:-debian}"
var_version="${var_version:-13}"
var_arm64="${var_arm64:-yes}"
var_unprivileged="${var_unprivileged:-1}"

header_info "$APP"
variables
color
catch_errors

function update_script() {
  header_info
  check_container_storage
  check_container_resources

  if [[ ! -d /opt/ovp-hub ]]; then
    msg_error "No OmniViewPlus Installation Found!"
    exit
  fi

  if check_for_gh_release "ovp-hub" "tsix2019/omniviewplus"; then
    msg_info "Stopping OmniViewPlus"
    systemctl stop ovp-hub
    msg_ok "Stopped OmniViewPlus"

    CLEAN_INSTALL=1 CLEAN_INSTALL_KEEP="data .env" fetch_and_deploy_gh_release "ovp-hub" "tsix2019/omniviewplus" "prebuild" "latest" "/opt/ovp-hub" "ovp-hub_*_linux_$(arch_resolve).tar.gz"
    echo "package" >/opt/ovp-hub/.install-type
    chmod 0644 /opt/ovp-hub/.install-type

    msg_info "Starting OmniViewPlus"
    systemctl start ovp-hub
    msg_ok "Started OmniViewPlus"
    msg_ok "Updated successfully!"
  fi
  exit
}

start
build_container
description

msg_ok "Completed Successfully!\n"
echo -e "${CREATING}${GN}OmniViewPlus setup has been successfully initialized!${CL}"
echo -e "${INFO}${YW}Access it using the following URL:${CL}"
echo -e "${TAB}${GATEWAY}${BGN}http://${IP}:4399${CL}"
