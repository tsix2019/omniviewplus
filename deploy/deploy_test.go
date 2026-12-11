// Package deploy holds no code, only this test, which keeps the deployment
// files consistent with each other and with the values fixed by the spec.
package deploy

import (
	"os"
	"strings"
	"testing"
)

func read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func wantAll(t *testing.T, file, content string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(content, p) {
			t.Errorf("%s: missing %q", file, p)
		}
	}
}

func TestHubDockerfile(t *testing.T) {
	wantAll(t, "Dockerfile.hub", read(t, "Dockerfile.hub"),
		"FROM alpine:",
		"ARG TARGETPLATFORM",
		"COPY $TARGETPLATFORM/ovp-hub /opt/ovp-hub/ovp-hub",
		"COPY build/agents/ /opt/ovp-hub/agents/",
		"OVP_INSTALL_TYPE=docker",
		"OVP_DATA_DIR=/data",
		"USER 10001:10001",
		"VOLUME /data",
		"EXPOSE 4399",
		"HEALTHCHECK",
		"http://127.0.0.1:4399/healthz",
		`ENTRYPOINT ["/opt/ovp-hub/ovp-hub"]`,
	)
}

func TestAgentDockerfile(t *testing.T) {
	wantAll(t, "Dockerfile.agent", read(t, "Dockerfile.agent"),
		"FROM alpine:",
		"ARG TARGETPLATFORM",
		"COPY $TARGETPLATFORM/ovp-agent /usr/local/bin/ovp-agent",
		"OVP_INSTALL_TYPE=docker",
		"USER 10001:10001",
		`ENTRYPOINT ["/usr/local/bin/ovp-agent"]`,
	)
}

func TestSystemdUnitIsHardened(t *testing.T) {
	unit := read(t, "ovp-hub.service")
	wantAll(t, "ovp-hub.service", unit,
		"User=ovp-hub",
		"ExecStart=/opt/ovp-hub/ovp-hub serve",
		"Environment=OVP_DATA_DIR=/var/lib/ovp-hub",
		"EnvironmentFile=-/etc/ovp-hub/ovp-hub.env",
		"Restart=always",
		"NoNewPrivileges=true",
		"ProtectSystem=strict",
		"ProtectHome=true",
		"PrivateTmp=true",
		"PrivateDevices=true",
		"CapabilityBoundingSet=\n",
		"RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX",
		"SystemCallFilter=@system-service",
		"ReadWritePaths=/var/lib/ovp-hub /opt/ovp-hub",
	)
}

func TestInstallHubScriptMatchesUnit(t *testing.T) {
	wantAll(t, "install-hub.sh", read(t, "install-hub.sh"),
		"#!/bin/sh",
		"PREFIX=/opt/ovp-hub",
		"DATA_DIR=/var/lib/ovp-hub",
		"tsix2019/omniviewplus",
		"SHA-256 mismatch",
		"deploy/ovp-hub.service",
		"--github-mirror",
		"--uninstall",
		"--dry-run",
	)
}

func TestComposeAndNginxExamples(t *testing.T) {
	wantAll(t, "docker-compose.yml", read(t, "docker-compose.yml"),
		"ghcr.io/tsix2019/omniviewplus-hub",
		`"4399:4399"`,
		":/data",
	)
	wantAll(t, "nginx.conf.example", read(t, "nginx.conf.example"),
		"proxy_pass http://127.0.0.1:4399",
		"location /ws/agent",
		"proxy_set_header Upgrade $http_upgrade",
		"location /api/v1/stream",
		"proxy_buffering off",
	)
}
