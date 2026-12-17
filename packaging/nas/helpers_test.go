package nas

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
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
// form of "ports", "volumes" and "env_file", so that these fields decode as
// below. checkCompose rejects every key that is not listed in
// allowedTopKeys or allowedServiceKeys.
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
	// StopGracePeriod is the hub's only: room for the graceful stop
	// (decision P6-z).
	StopGracePeriod string `yaml:"stop_grace_period"`
	// Not allowed in a file (see allowedServiceKeys). They are decoded so
	// that the struct-level checks name them if the allowlist ever grows.
	GroupAdd    []string `yaml:"group_add"`
	CapAdd      []string `yaml:"cap_add"`
	Devices     []string `yaml:"devices"`
	SecurityOpt []string `yaml:"security_opt"`
}

// allowedTopKeys and allowedServiceKeys are the only Compose keys a file in
// packaging/ may use, plus extension keys ("x-..."), which Compose ignores.
// Everything else fails: privileges (privileged, cap_add, devices, ipc,
// userns_mode, cgroup, sysctls, security_opt, group_add ...), other ways to
// pull in configuration (include, extends, volumes_from, "<<" merge keys) and
// command, entrypoint and labels, which could carry a token. A task that
// needs another key adds it here on purpose, with a check for it.
var (
	allowedTopKeys     = []string{"name", "services", "volumes"}
	allowedServiceKeys = []string{
		"image", "container_name", "restart", "user", "network_mode", "pid",
		"ports", "environment", "env_file", "volumes", "stop_grace_period",
	}
)

// loadCompose reads and decodes a Compose file and runs checkCompose on it,
// so every service of every Compose file in packaging/ is checked even if
// the caller only looks at one of them.
func loadCompose(t *testing.T, rel string) composeFile {
	t.Helper()
	c, doc, err := decodeCompose(readRepoFile(t, rel))
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	checkCompose(t, rel, c, doc)
	return c
}

// decodeCompose decodes a Compose file into composeFile and into a node tree
// for the key and secret checks. The file must hold exactly one YAML
// document: Compose merges every document of a file, but the checks would
// only see the first.
func decodeCompose(data []byte) (composeFile, *yaml.Node, error) {
	var c composeFile
	var doc yaml.Node
	dec := yaml.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&doc); err != nil {
		return c, nil, err
	}
	var next yaml.Node
	if err := dec.Decode(&next); !errors.Is(err, io.EOF) {
		return c, nil, fmt.Errorf("more than one YAML document (or trailing content): %v", err)
	}
	if err := doc.Decode(&c); err != nil {
		return c, nil, err
	}
	return c, &doc, nil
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
// TestAgentModelMatchesDeployCompose compares both with deploy/docker-compose.yml
// in both directions.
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

// Secrets. A Compose file in packaging/ never contains one: the value of a
// secret variable is empty, filled in by the platform's UI, or a ${VARIABLE}
// reference without a default, resolved from an .env file. No string in the
// file looks like an OmniViewPlus token.
var (
	// secretEnv are the agent and hub variables that carry a secret.
	secretEnv = []string{
		"OVP_TOKEN", "OVP_ENROLL_TOKEN",
		"OVP_MASTER_KEY", "OVP_BACKUP_S3_ACCESS_KEY", "OVP_BACKUP_S3_SECRET_KEY",
	}
	// secretName catches secret variables not listed in secretEnv.
	secretName = regexp.MustCompile(`TOKEN|SECRET|PASSWORD|PASSWD|PRIVATE`)
	// tokenShape finds an OmniViewPlus token anywhere in the file: a device,
	// enrollment or API token prefix followed by a token body (real bodies
	// are 43 base64url characters; 16 also catches a shortened one). A hint
	// that only names the prefix ("starts with ovp_enr_") is fine.
	tokenShape = regexp.MustCompile(`ovp_(dev|enr|pat)_[A-Za-z0-9_-]{16,}`)
	// keyLike is a run of characters that looks like a key or token; it
	// must not appear in the message of a ${NAME:?message} reference.
	keyLike = regexp.MustCompile(`[A-Za-z0-9+/=_-]{20,}`)
)

// envRef matches a whole-value Compose variable reference: ${NAME},
// ${NAME:-default}, ${NAME-default}, ${NAME:?message} or ${NAME?message}.
var envRef = regexp.MustCompile(`^\$\{[A-Za-z_][A-Za-z0-9_]*(:?[-?][^}]*)?\}$`)

func isEnvRef(v string) bool { return envRef.MatchString(v) }

// secretRef is envRef without a default value, so that a secret can't hide
// in ${OVP_TOKEN:-...}: ${NAME}, ${NAME:-}, ${NAME-} and ${NAME:?message}.
var secretRef = regexp.MustCompile(`^\$\{[A-Za-z_][A-Za-z0-9_]*(:?-|:?\?([^}]*))?\}$`)

// isSecretValueOK reports whether v may be the value of a secret variable.
func isSecretValueOK(v string) bool {
	if v == "" {
		return true
	}
	m := secretRef.FindStringSubmatch(v)
	return m != nil && !keyLike.MatchString(m[2])
}

func isSecretVar(k string) bool {
	// *_FILE variables (OVP_TOKEN_FILE, X_SECRET_FILE) hold a path.
	return slices.Contains(secretEnv, k) || (secretName.MatchString(k) && !strings.HasSuffix(k, "_FILE"))
}

// namedVolume matches the source of a named volume (not a host path).
var namedVolume = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

// checkCompose checks a whole Compose file:
//   - only allowed top-level and service keys (allowedTopKeys,
//     allowedServiceKeys, "x-..." extensions);
//   - top-level named volumes without options (driver_opts can bind any
//     host path);
//   - every service runs the hub or the agent image and passes checkHub or
//     checkAgent, and every named volume a service uses is declared;
//   - every hub service sets stop_grace_period: 30s (decision P6-z);
//   - no string anywhere looks like a token, and every secret variable of
//     every service is empty or a ${...} reference without a default.
//
// Check helpers report with Errorf only, so that a test can record them.
func checkCompose(t testing.TB, file string, c composeFile, doc *yaml.Node) {
	t.Helper()
	top := mappingNode(doc)
	if top == nil {
		t.Errorf("%s: not a YAML mapping", file)
		return
	}
	// Anchors and aliases could hide keys from the checks below: an alias
	// used as "services", or as a key whose anchor is named "x-...", is
	// resolved by Compose but not by checkKeys. No file in packaging/ needs
	// them.
	walkNodes(doc, func(n *yaml.Node) {
		if n.Kind == yaml.AliasNode || n.Anchor != "" {
			t.Errorf("%s:%d: YAML anchors and aliases are not allowed in packaging/ Compose files", file, n.Line)
		}
	})
	checkKeys(t, file, "top level", top, allowedTopKeys)
	if services := mapValue(top, "services"); services != nil && services.Kind != yaml.MappingNode {
		t.Errorf("%s: services is not a mapping", file)
	} else if services != nil {
		for i := 0; i+1 < len(services.Content); i += 2 {
			name := services.Content[i].Value
			if svc := services.Content[i+1]; svc.Kind == yaml.MappingNode {
				checkKeys(t, file, "service "+name, svc, allowedServiceKeys)
			} else {
				t.Errorf("%s: service %s is not a mapping", file, name)
			}
		}
	}
	walkScalars(doc, func(v string) {
		if tokenShape.MatchString(v) {
			t.Errorf("%s: a value contains something that looks like a token (ovp_dev_/ovp_enr_/ovp_pat_ and a token body)", file)
		}
	})
	for name, v := range c.Volumes {
		if m, ok := v.(map[string]any); v != nil && (!ok || len(m) > 0) {
			t.Errorf("%s: volume %s has options; declare named volumes without options", file, name)
		}
	}
	if len(c.Services) == 0 {
		t.Errorf("%s: no services", file)
	}
	for _, name := range slices.Sorted(maps.Keys(c.Services)) {
		s := c.Services[name]
		where := file + ": service " + name
		switch {
		case strings.HasPrefix(s.Image, hubImage):
			checkHub(t, where, s)
			// Room for the graceful stop past Docker's default 10 s
			// (decision P6-z). unRAID templates have no such field.
			if s.StopGracePeriod != "30s" {
				t.Errorf("%s: stop_grace_period = %q, want 30s", where, s.StopGracePeriod)
			}
		case strings.HasPrefix(s.Image, agentImage):
			checkAgent(t, where, s)
		default:
			t.Errorf("%s: image %q is neither %q nor %q", where, s.Image, hubImage, agentImage)
		}
		for _, v := range s.Volumes {
			if src, _, _ := strings.Cut(v, ":"); namedVolume.MatchString(src) {
				if _, ok := c.Volumes[src]; !ok {
					t.Errorf("%s: named volume %s is not declared", where, src)
				}
			}
		}
	}
}

func mappingNode(doc *yaml.Node) *yaml.Node {
	n := doc
	if n != nil && n.Kind == yaml.DocumentNode && len(n.Content) == 1 {
		n = n.Content[0]
	}
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	return n
}

func mapValue(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func checkKeys(t testing.TB, file, where string, m *yaml.Node, allowed []string) {
	t.Helper()
	for i := 0; i+1 < len(m.Content); i += 2 {
		k := m.Content[i].Value
		if !slices.Contains(allowed, k) && !strings.HasPrefix(k, "x-") {
			t.Errorf("%s: %s: key %q is not allowed in packaging/ Compose files", file, where, k)
		}
	}
}

// walkNodes calls fn with every node of the tree, keys included, once each,
// and follows aliases.
func walkNodes(n *yaml.Node, fn func(*yaml.Node)) {
	seen := map[*yaml.Node]bool{}
	var walk func(*yaml.Node)
	walk = func(n *yaml.Node) {
		if n == nil || seen[n] {
			return
		}
		seen[n] = true
		fn(n)
		walk(n.Alias)
		for _, c := range n.Content {
			walk(c)
		}
	}
	walk(n)
}

// walkScalars calls fn with every scalar of the tree, keys included.
func walkScalars(n *yaml.Node, fn func(string)) {
	walkNodes(n, func(n *yaml.Node) {
		if n.Kind == yaml.ScalarNode {
			fn(n.Value)
		}
	})
}

// checkUnprivileged checks what the hub and the agent services share: no
// privileged mode, no root user, no added capabilities, devices, groups or
// security options (the key allowlist already rejects these; the checks keep
// the reason visible), and no secret written into the environment.
func checkUnprivileged(t testing.TB, file string, s composeService) {
	t.Helper()
	for _, k := range slices.Sorted(maps.Keys(s.Environment)) {
		if isSecretVar(k) && !isSecretValueOK(s.Environment[k]) {
			t.Errorf("%s: %s holds a value; leave it empty or use a ${...} reference without a default", file, k)
		}
	}
	if s.Privileged {
		t.Errorf("%s: privileged: true; the containers run unprivileged (decision P3-g)", file)
	}
	if s.User != "" && s.User != imageUser {
		t.Errorf("%s: user = %q, want unset or %q (the image's user)", file, s.User, imageUser)
	}
	if len(s.CapAdd) > 0 || len(s.Devices) > 0 || len(s.SecurityOpt) > 0 || len(s.GroupAdd) > 0 {
		t.Errorf("%s: cap_add %v, devices %v, security_opt %v, group_add %v: want none",
			file, s.CapAdd, s.Devices, s.SecurityOpt, s.GroupAdd)
	}
}

// checkHub checks a hub service: the published image, the install type, the
// web port 4399 inside the container, exactly one volume (a named volume on
// /data) and no privileges.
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
	if len(s.Ports) != 1 || !strings.HasSuffix(s.Ports[0], ":4399") {
		t.Errorf("%s: ports %v, want one mapping to container port 4399", file, s.Ports)
	}
	if s.NetworkMode != "" || s.PID != "" {
		t.Errorf("%s: network_mode=%q pid=%q, want both unset", file, s.NetworkMode, s.PID)
	}
	if len(s.Volumes) != 1 || !isNamedVolumeOn(s.Volumes[0], "/data") {
		t.Errorf("%s: volumes %v, want exactly one named volume on /data", file, s.Volumes)
	}
	checkUnprivileged(t, file, s)
}

func isNamedVolumeOn(v, target string) bool {
	src, dst, ok := strings.Cut(v, ":")
	return ok && dst == target && namedVolume.MatchString(src)
}

// checkAgent checks an agent service against the container model of
// deploy/docker-compose.yml (decision P3-g): host network and PID namespace,
// the image's user 10001, not privileged, exactly the read-only host mounts
// of agentMounts plus one named volume on the state directory (the Docker
// socket stays an opt-in, commented out), HOST_* pointing at the mounts, no
// published ports and no token in the file.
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
	if len(s.Ports) > 0 {
		t.Errorf("%s: ports %v; the agent uses the host network and publishes nothing", file, s.Ports)
	}
	state := 0
	for _, v := range s.Volumes {
		switch {
		case slices.Contains(agentMounts, v):
		case isNamedVolumeOn(v, "/var/lib/ovp-agent"):
			state++
		case strings.Contains(v, ".sock"):
			t.Errorf("%s: volume %q mounts a runtime socket; the Docker socket is an opt-in left commented out (decisions D4, P3-g)", file, v)
		default:
			t.Errorf("%s: volume %q is not allowed; the agent gets exactly %v and a named state volume", file, v, agentMounts)
		}
	}
	for _, m := range agentMounts {
		if !slices.Contains(s.Volumes, m) {
			t.Errorf("%s: missing volume %q", file, m)
		}
	}
	if state != 1 {
		t.Errorf("%s: %d named volumes on /var/lib/ovp-agent, want 1 (it keeps the device token)", file, state)
	}
	checkUnprivileged(t, file, s)
}

// Patterns of the commented-out Docker socket opt-in (decision D4).
var (
	optInSocket   = regexp.MustCompile(`^(\s*)#\s?(\s*-\s*` + regexp.QuoteMeta(dockerSocketMount) + `\s*)$`)
	optInGroupAdd = regexp.MustCompile(`^(\s*)#\s?(\s*group_add:\s*)$`)
	optInGID      = regexp.MustCompile(`^(\s*)#\s?(\s*-\s*"\$\{DOCKER_GID[^}]*\}"\s*)$`)
	optInWarning  = "root-equivalent on the host"
	serviceAgent  = regexp.MustCompile(`^\s+agent:\s*$`)
	topLevelLine  = regexp.MustCompile(`^\S`)
)

// checkSocketOptIn checks that the agent service in a Compose file offers
// the Docker socket the way deploy/docker-compose.yml does (decision D4): a
// commented-out mount and group_add, with the warning that the socket makes
// the agent container root-equivalent on the host. Uncommenting exactly those
// lines must give a valid file in which the agent service has the socket
// mount and group_add, and the warning must sit inside that service's block.
func checkSocketOptIn(t *testing.T, rel string) {
	t.Helper()
	checkSocketOptInText(t, rel, string(readRepoFile(t, rel)))
}

func checkSocketOptInText(t testing.TB, rel, text string) {
	t.Helper()
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	agentStart, agentEnd := -1, len(lines)
	for i, l := range lines {
		if agentStart < 0 && serviceAgent.MatchString(l) {
			agentStart = i
		} else if agentStart >= 0 && i > agentStart && topLevelLine.MatchString(l) {
			agentEnd = i
			break
		}
	}
	if agentStart < 0 {
		t.Errorf("%s: no agent service", rel)
		return
	}
	found := map[string]int{}
	uncommented := slices.Clone(lines)
	for i, l := range lines {
		for name, re := range map[string]*regexp.Regexp{"socket": optInSocket, "group_add": optInGroupAdd, "DOCKER_GID": optInGID} {
			if m := re.FindStringSubmatch(l); m != nil {
				found[name]++
				uncommented[i] = m[1] + m[2]
				if i <= agentStart || i >= agentEnd {
					t.Errorf("%s:%d: the commented-out %s line is outside the agent service", rel, i+1, name)
				}
			}
		}
		if strings.Contains(l, optInWarning) && (i <= agentStart || i >= agentEnd || !strings.HasPrefix(strings.TrimSpace(l), "#")) {
			t.Errorf("%s:%d: the D4 warning is not a comment in the agent service", rel, i+1)
		}
	}
	for _, name := range []string{"socket", "group_add", "DOCKER_GID"} {
		if found[name] != 1 {
			t.Errorf("%s: %d commented-out %s lines, want 1", rel, found[name], name)
		}
	}
	if !strings.Contains(strings.Join(lines[agentStart:agentEnd], "\n"), optInWarning) {
		t.Errorf("%s: the agent service has no warning containing %q", rel, optInWarning)
	}
	var c composeFile
	if err := yaml.Unmarshal([]byte(strings.Join(uncommented, "\n")), &c); err != nil {
		t.Errorf("%s: the file with the socket opt-in uncommented is not valid: %v", rel, err)
		return
	}
	a := c.Services["agent"]
	if !slices.Contains(a.Volumes, dockerSocketMount) || len(a.GroupAdd) != 1 || !strings.HasPrefix(a.GroupAdd[0], "${DOCKER_GID") {
		t.Errorf("%s: with the opt-in uncommented the agent has volumes %v and group_add %v", rel, a.Volumes, a.GroupAdd)
	}
}

// needShell skips a test that runs packaging shell scripts where they cannot
// run as on the target. The scripts target Linux NAS systems (DSM, QTS, fnOS)
// with GNU or BusyBox userlands; macOS has BSD tar and sed and no md5sum, and
// Windows has no POSIX shell. CI runs these tests on ubuntu, and there (CI
// set, as GitHub Actions does) a missing tool fails the test instead of
// skipping it, so that a runner change can't turn coverage into skips.
func needShell(t *testing.T, tools ...string) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skipf("the packaging scripts target Linux, not %s; CI runs this test on Linux", runtime.GOOS)
	}
	for _, tool := range append([]string{"sh"}, tools...) {
		if _, err := exec.LookPath(tool); err != nil {
			if os.Getenv("CI") != "" {
				t.Fatalf("%s not found on this Linux CI runner; install it in the workflow", tool)
			}
			t.Skipf("%s not found", tool)
		}
	}
}

// scriptTimeout bounds one runScript call, so that a script that never
// returns fails the test instead of hanging CI.
var scriptTimeout = 2 * time.Minute

// runScript runs a script from the repository with extra environment
// variables and returns its combined output. See runFile.
func runScript(t *testing.T, env []string, rel string, args ...string) (string, error) {
	t.Helper()
	return runFile(t, env, repoPath(rel), args...)
}

// runFile runs a script with sh. The script runs in its own process group:
// on timeout the whole group is killed, including what the script started in
// the background, and the error says that it timed out. A script that exits
// but leaves a background process holding its output open returns
// exec.ErrWaitDelay after 5 s: scripts that start the agent must redirect its
// output (start scripts do that anyway, to a log file).
func runFile(t *testing.T, env []string, path string, args ...string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), scriptTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", append([]string{path}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	cmd.WaitDelay = 5 * time.Second
	ownProcessGroup(cmd)
	out, err := cmd.CombinedOutput()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		err = fmt.Errorf("%s timed out after %v: %w", path, scriptTimeout, err)
	}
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
