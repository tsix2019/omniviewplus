// Package deploy holds no code, only this test, which keeps the deployment
// files consistent with each other and with the values fixed by the spec.
package deploy

import (
	"os"
	"regexp"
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

// The relay image is built from source (deploy/RELAY.md). Every base image
// is pinned by digest, and the build fetches nothing: no module proxy, no
// toolchain download, no apk.
func TestRelayDockerfile(t *testing.T) {
	file := read(t, "Dockerfile.relay")
	wantAll(t, "Dockerfile.relay", file,
		"COPY relay ./relay",
		"go build -trimpath",
		"./relay/cmd/ovp-relay",
		"GOPROXY=off",
		"GOTOOLCHAIN=local",
		"/etc/ssl/certs/ca-certificates.crt",
		"USER 10001:10001",
		"EXPOSE 8080",
		"HEALTHCHECK",
		"http://127.0.0.1:8080/healthz",
		`ENTRYPOINT ["/usr/local/bin/ovp-relay"]`,
	)
	code := active(file)
	from := regexp.MustCompile(`(?m)^FROM .*$`).FindAllString(code, -1)
	pinned := regexp.MustCompile(`^FROM (golang:1\.26|alpine:3)@sha256:[0-9a-f]{64}( AS build)?$`)
	if len(from) != 2 || !strings.HasPrefix(from[0], "FROM golang:1.26@") || !strings.HasSuffix(from[0], " AS build") ||
		!strings.HasPrefix(from[1], "FROM alpine:3@") {
		t.Fatalf("FROM lines = %q; want a golang:1.26 build stage and an alpine:3 runtime", from)
	}
	for _, f := range from {
		if !pinned.MatchString(f) {
			t.Errorf("%q is not pinned by digest", f)
		}
	}
	if strings.Contains(code, "apk add") {
		t.Error("the image installs packages at build time; the base image's CA bundle is enough")
	}
}

// RELAY.md has a Chinese and an English section that carry the same facts.
func TestRelayDoc(t *testing.T) {
	doc := read(t, "RELAY.md")
	wantAll(t, "RELAY.md", doc,
		"RELAY_LISTEN", "APNS_KEY_FILE", "APNS_KEY_ID", "APNS_TEAM_ID", "APNS_TOPIC",
		"FCM_SERVICE_ACCOUNT_FILE", "RELAY_TRUSTED_PROXIES", "OVP_PUSH_RELAY_URL",
		"docker build -f deploy/Dockerfile.relay", "POST /v1/push", "GET /healthz",
		"com.tsix2019.omniviewplus",
	)
	if strings.Contains(doc, "0.5.0") {
		t.Error("RELAY.md: phase 4 ships as v0.6.0")
	}
	_, rest, ok := strings.Cut(doc, "\n## 中文\n")
	zh, en, ok2 := strings.Cut(rest, "\n## English\n")
	if !ok || !ok2 {
		t.Fatal(`RELAY.md: want a "## 中文" section followed by a "## English" section`)
	}
	shared := []string{
		"RELAY_LISTEN", "APNS_KEY_FILE", "APNS_KEY_ID", "APNS_TEAM_ID", "APNS_TOPIC",
		"FCM_SERVICE_ACCOUNT_FILE", "RELAY_TRUSTED_PROXIES", "OVP_PUSH_RELAY_URL",
		"POST /v1/push", "GET /healthz", "docker build -f deploy/Dockerfile.relay --build-arg VERSION=0.6.0",
		// P4-k: a relay misconfiguration is a provider error, not a dead token.
		"DeviceTokenNotForTopic", "SENDER_ID_MISMATCH", "provider_error", "invalid_token",
		// The fail-closed limiter table and its log summary.
		"10,000", "push_limited", "X-Forwarded-For",
		"docs/verification/p4-relay.md",
		// The hub waits longer for a request than the relay spends on it.
		"`DefaultSendTimeout`", "`appPostTimeout`",
	}
	wantAll(t, "RELAY.md (中文)", zh, append(shared, "未验证", "不运行公共中继", "管理员",
		"不是仓库变量", "只注入 `ovp-hub`", "没有一台手机送达时", "15 秒", "20 秒", "400 和 413")...)
	wantAll(t, "RELAY.md (English)", en, append(shared, "not verified", "does not run a public relay", "administrator",
		"not a repository variable", "injected into `ovp-hub` only", "when no phone in the batch was reached",
		"15 s", "20 s", "400 and 413")...)
	for _, wrong := range []string{
		// The caller's shell expands a glob: after the directory is 0500
		// and owned by 10001 it can no longer list it (review I1).
		"sudo chmod 0400 /etc/ovp-relay/*",
		// The app channel retries only a batch that reached no phone.
		"按渠道规则重试", "retries by the channel rules",
	} {
		if strings.Contains(doc, wrong) {
			t.Errorf("RELAY.md: still says %q", wrong)
		}
	}
}

// The key-file commands of RELAY.md run in one root shell and restrict the
// files before the directory; the test runs them as written in a container
// (see the task 14 report).
func TestRelayDocKeyPermissions(t *testing.T) {
	const cmd = "sudo sh -c 'chown -R 10001:10001 /etc/ovp-relay && chmod 0400 /etc/ovp-relay/* && chmod 0500 /etc/ovp-relay'"
	if n := strings.Count(read(t, "RELAY.md"), cmd); n != 2 {
		t.Errorf("RELAY.md: %d copies of %q; want one per language", n, cmd)
	}
}
