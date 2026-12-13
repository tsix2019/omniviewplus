#!/usr/bin/env bash

# Copyright (c) 2021-2026 community-scripts ORG
# Author: tsix2019
# License: MIT | https://github.com/community-scripts/DevScripts/raw/main/LICENSE
# Source: https://github.com/tsix2019/omniviewplus

source /dev/stdin <<<"$FUNCTIONS_FILE_PATH"
color
verb_ip6
catch_errors
setting_up_container
network_check
update_os

fetch_and_deploy_gh_release "ovp-hub" "tsix2019/omniviewplus" "prebuild" "latest" "/opt/ovp-hub" "ovp-hub_*_linux_$(arch_resolve).tar.gz"

msg_info "Configuring OmniViewPlus"
mkdir -p /opt/ovp-hub/data
chmod 0700 /opt/ovp-hub/data
cat <<EOF >/opt/ovp-hub/.env
OVP_LISTEN=:4399
OVP_DATA_DIR=/opt/ovp-hub/data
OVP_INSTALL_TYPE=package
EOF
chmod 0600 /opt/ovp-hub/.env
echo "package" >/opt/ovp-hub/.install-type
chmod 0644 /opt/ovp-hub/.install-type
msg_ok "Configured OmniViewPlus"

msg_info "Creating Service"
cat <<EOF >/etc/systemd/system/ovp-hub.service
[Unit]
Description=OmniViewPlus Hub
After=network.target

[Service]
Type=simple
User=root
WorkingDirectory=/opt/ovp-hub
EnvironmentFile=/opt/ovp-hub/.env
ExecStart=/opt/ovp-hub/ovp-hub serve
Restart=on-failure
RestartSec=5

[Install]
WantedBy=multi-user.target
EOF
systemctl enable -q --now ovp-hub
msg_ok "Created Service"

motd_ssh
customize
cleanup_lxc
