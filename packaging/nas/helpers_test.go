package nas

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

// root is the repository root, relative to this package's directory.
const root = "../.."

// repoPath turns a slash-separated path relative to the repository root into
// a path usable from this package's directory.
func repoPath(rel string) string {
	return filepath.Join(root, filepath.FromSlash(rel))
}

func readRepoFile(t *testing.T, rel string) []byte {
	t.Helper()
	b, err := os.ReadFile(repoPath(rel))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// composeFile is the part of a Compose file the tests look at. Every Compose
// file in packaging/ uses the map form of "environment" and the short string
// form of "ports", "volumes", "env_file", "group_add", "cap_add" and
// "devices", so that these fields decode as below.
type composeFile struct {
	Name     string                    `yaml:"name"`
	Services map[string]composeService `yaml:"services"`
	Volumes  map[string]any            `yaml:"volumes"`
	XCasaOS  map[string]any            `yaml:"x-casaos"`
}

type composeService struct {
	Image         string            `yaml:"image"`
	ContainerName string            `yaml:"container_name"`
	Restart       string            `yaml:"restart"`
	NetworkMode   string            `yaml:"network_mode"`
	PID           string            `yaml:"pid"`
	Privileged    bool              `yaml:"privileged"`
	User          string            `yaml:"user"`
	Ports         []string          `yaml:"ports"`
	Environment   map[string]string `yaml:"environment"`
	EnvFile       []string          `yaml:"env_file"`
	Volumes       []string          `yaml:"volumes"`
	// Fields beyond the plan's list: the container model (decision P3-g)
	// forbids extra privileges, so the tests must be able to see them.
	GroupAdd    []string `yaml:"group_add"`
	CapAdd      []string `yaml:"cap_add"`
	Devices     []string `yaml:"devices"`
	SecurityOpt []string `yaml:"security_opt"`
}

func loadCompose(t *testing.T, rel string) composeFile {
	t.Helper()
	var c composeFile
	if err := yaml.Unmarshal(readRepoFile(t, rel), &c); err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	if len(c.Services) == 0 {
		t.Fatalf("%s: no services", rel)
	}
	return c
}

func service(t *testing.T, file string, c composeFile, name string) composeService {
	t.Helper()
	s, ok := c.Services[name]
	if !ok {
		t.Fatalf("%s: no service %q", file, name)
	}
	return s
}

const (
	hubImage   = "ghcr.io/tsix2019/omniviewplus-hub:"
	agentImage = "ghcr.io/tsix2019/omniviewplus-agent:"

	// imageUser is the user both images run as (deploy/Dockerfile.hub and
	// Dockerfile.agent). A service either leaves "user" unset, so the image's
	// USER applies, or names this user explicitly.
	imageUser = "10001:10001"

	// dockerSocketMount gives the agent container metrics and logs. It is an
	// opt-in (decisions D1, D4, P3-g): no file in packaging/ mounts it by
	// default, because whoever can use the socket controls the host.
	dockerSocketMount = "/var/run/docker.sock:/var/run/docker.sock:ro"
)

// agentHostEnv and agentMounts are how the agent container reads the host.
// They follow deploy/docker-compose.yml and site/guide/install-docker.md
// (decision P3-g): HOST_ROOT makes disk usage describe the host's file
// systems, and rslave lets file systems the host mounts later (a NAS volume
// that is unlocked after boot, a USB disk) show up in the container.
// TestAgentModelMatchesDeployCompose ties both to deploy/docker-compose.yml.
var (
	agentHostEnv = map[string]string{
		"HOST_PROC": "/host/proc",
		"HOST_SYS":  "/host/sys",
		"HOST_ETC":  "/host/root/etc",
		"HOST_ROOT": "/host/root",
	}
	agentMounts = []string{
		"/proc:/host/proc:ro",
		"/sys:/host/sys:ro",
		"/:/host/root:ro,rslave",
	}
)

// secretEnv are the agent variables that carry a token. A Compose file in
// packaging/ never contains a token: the value is empty, filled in by the
// platform's UI, or a ${VARIABLE} reference resolved from an .env file.
var secretEnv = []string{"OVP_TOKEN", "OVP_ENROLL_TOKEN"}

// envRef matches a whole-value Compose variable reference: ${NAME},
// ${NAME:-default}, ${NAME-default}, ${NAME:?message} or ${NAME?message}.
var envRef = regexp.MustCompile(`^\$\{[A-Za-z_][A-Za-z0-9_]*(:?[-?][^}]*)?\}$`)

func isEnvRef(v string) bool { return envRef.MatchString(v) }

// secretRef is envRef without a default value, so that a token can't hide in
// ${OVP_TOKEN:-...}. ${NAME}, ${NAME:-}, ${NAME-} and ${NAME:?message} match.
var secretRef = regexp.MustCompile(`^\$\{[A-Za-z_][A-Za-z0-9_]*(:?-|:?\?[^}]*)?\}$`)

// checkUnprivileged checks what the hub and the agent services share: no
// privileged mode, no root user, no added capabilities, devices or security
// options, and no Docker socket. The check helpers take testing.TB, so that
// TestCheckHelpersRejectBadServices can record what they report; callers pass
// their *testing.T as usual.
func checkUnprivileged(t testing.TB, file string, s composeService) {
	t.Helper()
	if s.Privileged {
		t.Errorf("%s: privileged: true; the containers run unprivileged (decision P3-g)", file)
	}
	if s.User != "" && s.User != imageUser {
		t.Errorf("%s: user = %q, want unset or %q (the image's user)", file, s.User, imageUser)
	}
	if len(s.CapAdd) > 0 || len(s.Devices) > 0 || len(s.SecurityOpt) > 0 {
		t.Errorf("%s: cap_add %v, devices %v, security_opt %v: want none", file, s.CapAdd, s.Devices, s.SecurityOpt)
	}
	if slices.ContainsFunc(s.Volumes, func(v string) bool { return strings.Contains(v, "docker.sock") }) {
		t.Errorf("%s: the Docker socket is mounted by default; it must be an opt-in (decisions D4, P3-g)", file)
	}
	if len(s.GroupAdd) > 0 {
		t.Errorf("%s: group_add %v is only needed with the opt-in Docker socket; leave it commented out", file, s.GroupAdd)
	}
}

// checkHub checks a hub service: the published image, the install type, the
// web port 4399 inside the container, persistent /data and no privileges.
func checkHub(t testing.TB, file string, s composeService) {
	t.Helper()
	if !strings.HasPrefix(s.Image, hubImage) {
		t.Errorf("%s: image %q does not start with %q", file, s.Image, hubImage)
	}
	if s.Environment["OVP_INSTALL_TYPE"] != "docker" {
		t.Errorf("%s: OVP_INSTALL_TYPE = %q, want docker", file, s.Environment["OVP_INSTALL_TYPE"])
	}
	if s.Restart != "unless-stopped" {
		t.Errorf("%s: restart = %q, want unless-stopped", file, s.Restart)
	}
	if !slices.ContainsFunc(s.Ports, func(p string) bool { return strings.HasSuffix(p, ":4399") }) {
		t.Errorf("%s: no port mapping to container port 4399 in %v", file, s.Ports)
	}
	if !slices.ContainsFunc(s.Volumes, func(v string) bool { return strings.HasSuffix(v, ":/data") }) {
		t.Errorf("%s: /data is not a volume in %v", file, s.Volumes)
	}
	checkUnprivileged(t, file, s)
}

// checkAgent checks an agent service against the container model of
// deploy/docker-compose.yml (decision P3-g): host network and PID namespace,
// the image's user 10001, not privileged, the read-only host mounts with
// HOST_ROOT and rslave, no Docker socket by default, no token in the file and
// a persistent state directory.
func checkAgent(t testing.TB, file string, s composeService) {
	t.Helper()
	if !strings.HasPrefix(s.Image, agentImage) {
		t.Errorf("%s: image %q does not start with %q", file, s.Image, agentImage)
	}
	if s.Environment["OVP_INSTALL_TYPE"] != "docker" {
		t.Errorf("%s: OVP_INSTALL_TYPE = %q, want docker", file, s.Environment["OVP_INSTALL_TYPE"])
	}
	for k, v := range agentHostEnv {
		if s.Environment[k] != v {
			t.Errorf("%s: %s = %q, want %q", file, k, s.Environment[k], v)
		}
	}
	if s.NetworkMode != "host" || s.PID != "host" {
		t.Errorf("%s: network_mode=%q pid=%q, want host, host", file, s.NetworkMode, s.PID)
	}
	if s.Restart != "unless-stopped" {
		t.Errorf("%s: restart = %q, want unless-stopped", file, s.Restart)
	}
	for _, m := range agentMounts {
		if !slices.Contains(s.Volumes, m) {
			t.Errorf("%s: missing volume %q", file, m)
		}
	}
	if !slices.ContainsFunc(s.Volumes, func(v string) bool { return strings.HasSuffix(v, ":/var/lib/ovp-agent") }) {
		t.Errorf("%s: the state directory /var/lib/ovp-agent is not a volume", file)
	}
	for _, k := range secretEnv {
		if v, ok := s.Environment[k]; ok && v != "" && !secretRef.MatchString(v) {
			t.Errorf("%s: %s holds a value; leave it empty or use a ${...} reference without a default", file, k)
		}
	}
	checkUnprivileged(t, file, s)
}

// checkSocketOptIn checks that a Compose file offers the Docker socket the
// way deploy/docker-compose.yml does (decision D4): as commented-out lines
// for the mount and group_add, with the warning that the socket makes the
// agent container root-equivalent on the host.
func checkSocketOptIn(t *testing.T, rel string) {
	t.Helper()
	text := string(readRepoFile(t, rel))
	for _, re := range []*regexp.Regexp{
		regexp.MustCompile(`(?m)^\s*#\s*-\s*` + regexp.QuoteMeta(dockerSocketMount) + `\s*$`),
		regexp.MustCompile(`(?m)^\s*#\s*group_add:\s*$`),
		regexp.MustCompile(`(?m)^\s*#\s*-\s*"\$\{DOCKER_GID[^}]*\}"\s*$`),
		regexp.MustCompile(`root-equivalent on the host`),
	} {
		if !re.MatchString(text) {
			t.Errorf("%s: no match for %s", rel, re)
		}
	}
}

// needShell skips a test that runs packaging shell scripts where they cannot
// run as on the target. The scripts target Linux NAS systems (DSM, QTS, fnOS)
// with GNU or BusyBox userlands; macOS has BSD tar and sed and no md5sum, and
// Windows has no POSIX shell. CI runs these tests on ubuntu.
func needShell(t *testing.T, tools ...string) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skipf("the packaging scripts target Linux, not %s; CI runs this test on Linux", runtime.GOOS)
	}
	for _, tool := range append([]string{"sh"}, tools...) {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not found", tool)
		}
	}
}

// scriptTimeout bounds one runScript call, so that a script that never
// returns fails the test instead of hanging CI.
const scriptTimeout = 2 * time.Minute

// runScript runs a script from the repository with extra environment
// variables and returns its combined output. A background process the script
// leaves running with the output pipes open does not block it for longer than
// WaitDelay.
func runScript(t *testing.T, env []string, rel string, args ...string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), scriptTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", append([]string{repoPath(rel)}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// fakeAgent stands in for ovp-agent: "run" writes its arguments and the
// variables the packages set to fake-agent.out next to itself, then waits
// until it is terminated.
const fakeAgent = `#!/bin/sh
[ "$1" = run ] || exit 2
printf 'args=%s\ninstall_type=%s\nstate_dir=%s\n' "$*" "$OVP_INSTALL_TYPE" "$OVP_STATE_DIR" >"$(dirname "$0")/fake-agent.out"
trap 'exit 0' TERM
while :; do sleep 1; done
`

func writeExecutable(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}
