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

// active returns content with comment lines (starting with #) removed.
func active(content string) string {
	var out []string
	for _, l := range strings.Split(content, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), "#") {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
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

// The closing message says where the one-time setup code is: the first
// administrator cannot be created without it.
func TestInstallHubScriptNamesTheSetupCode(t *testing.T) {
	wantAll(t, "install-hub.sh", active(read(t, "install-hub.sh")),
		`sudo cat $DATA_DIR/setup-code`,
		`journalctl -u ovp-hub | grep setup_code=`,
	)
}

func TestComposeAndNginxExamples(t *testing.T) {
	wantAll(t, "docker-compose.yml", read(t, "docker-compose.yml"),
		"ghcr.io/tsix2019/omniviewplus-hub",
		`"4399:4399"`,
		":/data",
		// The agent block reports the host's disks only with HOST_ROOT set
		// to where the host's / is mounted.
		"HOST_ROOT: /host/root",
		// rslave: host mounts made after the container started show up too.
		"- /:/host/root:ro,rslave",
		// Decision D4: the Docker socket is offered commented out, with the
		// warning that it makes the agent container root-equivalent.
		"#     # - /var/run/docker.sock:/var/run/docker.sock:ro",
		"root-equivalent on the host",
	)
	wantAll(t, "nginx.conf.example", read(t, "nginx.conf.example"),
		"proxy_pass http://127.0.0.1:4399",
		"location /ws/agent",
		"proxy_set_header Upgrade $http_upgrade",
		"location /api/v1/stream",
		"proxy_buffering off",
	)
}

func TestRestartPolicyAndStateDir(t *testing.T) {
	wantAll(t, "ovp-hub.service", active(read(t, "ovp-hub.service")),
		"SuccessExitStatus=10 11",
		"StateDirectoryMode=0700",
		"StartLimitIntervalSec=",
		"StartLimitBurst=",
	)
}

func TestInstallHubScriptProtectsSecrets(t *testing.T) {
	wantAll(t, "install-hub.sh", active(read(t, "install-hub.sh")),
		"umask 077",
		`if [ ! -e "$ENV_DIR/ovp-hub.env" ] && [ ! -L "$ENV_DIR/ovp-hub.env" ]; then`,
		`chmod 0700 "$DATA_DIR"`,
	)
}

// After the first install /opt/ovp-hub belongs to the service user, so a
// re-run must never write through a path in it as root: cp and chmod follow
// a planted symbolic link. Files are staged in a root-owned directory on the
// same filesystem and moved in with rename(2) only (spec 7.7).
func TestInstallHubScriptInstallsByRenameOnly(t *testing.T) {
	script := active(read(t, "install-hub.sh"))
	wantAll(t, "install-hub.sh", script,
		`STAGE=$(mktemp -d "$(dirname "$PREFIX")/.ovp-hub-stage.XXXXXX")`,
		`install -m 0755 -o ovp-hub -g ovp-hub "$TMP/x/ovp-hub" "$STAGE/ovp-hub"`,
		`mv -fT "$STAGE/ovp-hub" "$PREFIX/ovp-hub"`,
		`cp -R "$TMP/x/agents" "$STAGE/agents"`,
		`chown -R -h ovp-hub:ovp-hub "$STAGE/agents"`,
		`mv -T "$PREFIX/agents" "$STAGE/old-agents"`,
		`mv -T "$STAGE/agents" "$PREFIX/agents"`,
		`rm -rf "$STAGE"`,
		`chown -h ovp-hub:ovp-hub "$PREFIX"`,
	)
	for _, l := range strings.Split(script, "\n") {
		l = strings.TrimSpace(l)
		cmd, _, _ := strings.Cut(l, " ")
		switch cmd {
		case "cp", "chmod", "chown", "install", "tee", "touch", "mkdir":
			if strings.Contains(l, `"$PREFIX/`) {
				t.Errorf("install-hub.sh writes through a path in the service-owned $PREFIX: %s", l)
			}
		}
		if strings.Contains(l, `>"$PREFIX`) || strings.Contains(l, `> "$PREFIX`) {
			t.Errorf("install-hub.sh redirects into the service-owned $PREFIX: %s", l)
		}
		// rm as root inside the service-owned tree: old files are moved into
		// the root-owned stage and deleted there.
		if cmd == "rm" && strings.Contains(l, `"$PREFIX/`) {
			t.Errorf("install-hub.sh deletes inside the service-owned $PREFIX as root: %s", l)
		}
		if cmd == "chown" && strings.Contains(l, "-R") && strings.Contains(l, `"$PREFIX"`) {
			t.Errorf("install-hub.sh must not chown the service-owned $PREFIX recursively: %s", l)
		}
	}
}

// nginx inherits proxy_set_header from the server level only into locations
// that set none themselves. Every location that sets its own must repeat the
// forwarding headers, or the hub sees the proxy's address for its clients.
func TestNginxLocationsKeepForwardingHeaders(t *testing.T) {
	conf := active(read(t, "nginx.conf.example"))
	forwarding := []string{
		"proxy_set_header Host              $host;",
		"proxy_set_header X-Real-IP         $remote_addr;",
		"proxy_set_header X-Forwarded-For   $proxy_add_x_forwarded_for;",
		"proxy_set_header X-Forwarded-Proto $scheme;",
	}
	blocks := strings.Split(conf, "location ")[1:]
	if len(blocks) < 3 {
		t.Fatalf("found %d location blocks, want 3", len(blocks))
	}
	for _, b := range blocks {
		b, _, _ = strings.Cut(b, "}")
		name, _, _ := strings.Cut(b, " {")
		if !strings.Contains(b, "proxy_set_header") {
			continue
		}
		for _, h := range forwarding {
			if !strings.Contains(b, h) {
				t.Errorf("location %s sets its own headers but lacks %q", name, h)
			}
		}
	}
}
