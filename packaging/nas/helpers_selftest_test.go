package nas

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// recorder is a testing.TB that collects what the check helpers report.
// Fatal, FailNow and Skip are recorded too and end only the goroutine that
// record runs the helper in, never the real test.
type recorder struct {
	testing.TB
	errs []string
}

func (r *recorder) Helper()           {}
func (r *recorder) Error(args ...any) { r.errs = append(r.errs, fmt.Sprint(args...)) }
func (r *recorder) Fatal(args ...any) { r.Error(args...); runtime.Goexit() }
func (r *recorder) FailNow()          { r.Error("FailNow"); runtime.Goexit() }
func (r *recorder) Skip(args ...any)  { r.Error(append([]any{"Skip: "}, args...)...); runtime.Goexit() }
func (r *recorder) SkipNow()          { r.Error("SkipNow"); runtime.Goexit() }
func (r *recorder) Fail()             { r.Error("Fail") }
func (r *recorder) Errorf(f string, a ...any) {
	r.errs = append(r.errs, fmt.Sprintf(f, a...))
}
func (r *recorder) Fatalf(f string, a ...any) { r.Errorf(f, a...); runtime.Goexit() }
func (r *recorder) Skipf(f string, a ...any)  { r.Errorf("Skip: "+f, a...); runtime.Goexit() }

// record runs fn with a recorder in its own goroutine and returns what it
// reported.
func record(t *testing.T, fn func(testing.TB)) []string {
	r := &recorder{TB: t}
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn(r)
	}()
	<-done
	return r.errs
}

func TestRecorderContainsFatal(t *testing.T) {
	errs := record(t, func(tb testing.TB) {
		tb.Fatalf("stop %d", 1)
		tb.Errorf("not reached")
	})
	if !slices.Equal(errs, []string{"stop 1"}) {
		t.Errorf("recorded %q", errs)
	}
}

func TestIsEnvRef(t *testing.T) {
	for v, want := range map[string]bool{
		"${OVP_TOKEN}":            true,
		"${OVP_TOKEN:-}":          true,
		"${OVP_HUB:?set OVP_HUB}": true,
		"${OVP_NAME-nas}":         true,
		"":                        false,
		"ovp_enr_abc":             false,
		"${OVP_TOKEN}x":           false,
		"x${OVP_TOKEN}":           false,
		"$OVP_TOKEN":              false,
	} {
		if got := isEnvRef(v); got != want {
			t.Errorf("isEnvRef(%q) = %v, want %v", v, got, want)
		}
	}
	for v, want := range map[string]bool{
		"":                             true,
		"${OVP_TOKEN}":                 true,
		"${OVP_TOKEN:-}":               true,
		"${OVP_TOKEN-}":                true,
		"${OVP_TOKEN:?set it in .env}": true,
		"${OVP_TOKEN:-abc}":            false,
		"${OVP_TOKEN:?" + strings.Repeat("Ab1", 8) + "}": false,
		"${X:-${Y:-tok}}": false,
		"abc":             false,
	} {
		if got := isSecretValueOK(v); got != want {
			t.Errorf("isSecretValueOK(%q) = %v, want %v", v, got, want)
		}
	}
}

// goodCompose follows the P3-g model with both services in one file.
const goodCompose = `services:
  agent:
    image: ghcr.io/tsix2019/omniviewplus-agent:latest
    restart: unless-stopped
    user: "10001:10001"
    network_mode: host
    pid: host
    environment:
      OVP_INSTALL_TYPE: docker
      OVP_HUB: "${OVP_HUB:?set OVP_HUB}"
      OVP_ENROLL_TOKEN: "${OVP_ENROLL_TOKEN:-}"
      OVP_TOKEN_FILE: /run/secrets/token
      HOST_PROC: /host/proc
      HOST_SYS: /host/sys
      HOST_ETC: /host/root/etc
      HOST_ROOT: /host/root
    volumes:
      - /proc:/host/proc:ro
      - /sys:/host/sys:ro
      - /:/host/root:ro,rslave
      - state:/var/lib/ovp-agent
    x-casaos:
      envs:
        - container: OVP_HUB
  hub:
    image: ghcr.io/tsix2019/omniviewplus-hub:latest
    restart: unless-stopped
    stop_grace_period: 30s
    ports:
      - "4399:4399"
    environment:
      OVP_INSTALL_TYPE: docker
      OVP_MASTER_KEY: ""
      SMTP_PASSWORD_FILE: /run/secrets/smtp
    volumes:
      - data:/data
volumes:
  state:
  data:
x-casaos:
  title: OmniViewPlus
  tips: Paste the token that starts with ovp_enr_ or ovp_dev_ from the panel.
`

// fakeToken has the shape of an enrollment token (prefix and 43 base64url
// characters). It is not a token any hub issued.
const fakeToken = "ovp_enr_AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-_Abcde"

func checkComposeText(t *testing.T, text string) []string {
	t.Helper()
	c, doc, err := decodeCompose([]byte(text))
	if err != nil {
		return []string{"decode: " + err.Error()}
	}
	return record(t, func(tb testing.TB) { checkCompose(tb, "test.yaml", c, doc) })
}

// TestCheckComposeRejectsBadFiles makes sure checkCompose, and through it
// checkHub and checkAgent, fail on keys outside the allowlist, extra
// services, extra mounts and secrets anywhere in the file.
func TestCheckComposeRejectsBadFiles(t *testing.T) {
	if errs := checkComposeText(t, goodCompose); len(errs) > 0 {
		t.Fatalf("checkCompose rejected the P3-g model: %v", errs)
	}

	const pidLine = "    pid: host\n"
	const stateLine = "      - state:/var/lib/ovp-agent\n"
	const dataLine = "      - data:/data\n"
	const hubEnv = "      OVP_MASTER_KEY: \"\"\n"
	const topVolumes = "volumes:\n  state:\n  data:\n"
	after := func(anchor, add string) func(string) string {
		return func(s string) string { return strings.Replace(s, anchor, anchor+add, 1) }
	}
	replace := func(old, new string) func(string) string {
		return func(s string) string { return strings.Replace(s, old, new, 1) }
	}
	cases := map[string]func(string) string{
		// Keys outside the allowlist.
		"privileged":          after(pidLine, "    privileged: true\n"),
		"cap_add":             after(pidLine, "    cap_add:\n      - SYS_ADMIN\n"),
		"devices":             after(pidLine, "    devices:\n      - /dev/sda:/dev/sda\n"),
		"security_opt":        after(pidLine, "    security_opt:\n      - apparmor=unconfined\n"),
		"group_add":           after(pidLine, "    group_add:\n      - \"0\"\n"),
		"ipc host":            after(pidLine, "    ipc: host\n"),
		"userns_mode host":    after(pidLine, "    userns_mode: host\n"),
		"cgroup host":         after(pidLine, "    cgroup: host\n"),
		"uts host":            after(pidLine, "    uts: host\n"),
		"sysctls":             after(pidLine, "    sysctls:\n      net.ipv4.ip_forward: \"1\"\n"),
		"device_cgroup_rules": after(pidLine, "    device_cgroup_rules:\n      - \"c 1:3 mr\"\n"),
		"volumes_from":        after(pidLine, "    volumes_from:\n      - other\n"),
		"extends":             after(pidLine, "    extends:\n      file: other.yaml\n      service: x\n"),
		"labels":              after(pidLine, "    labels:\n      a: b\n"),
		"command with token":  after(pidLine, "    command: [run, --token, abc]\n"),
		"entrypoint":          after(pidLine, "    entrypoint: [/bin/sh]\n"),
		"merge key":           func(s string) string { return "x-c: &c\n  privileged: true\n" + after(pidLine, "    <<: *c\n")(s) },
		"top-level include":   func(s string) string { return "include:\n  - other.yaml\n" + s },
		"top-level networks":  func(s string) string { return s + "networks:\n  n:\n" },
		// Services.
		"privileged sidecar": replace(topVolumes, "  sidecar:\n    image: alpine\n    privileged: true\n"+topVolumes),
		"second agent as root": replace(topVolumes,
			"  agent2:\n    image: ghcr.io/tsix2019/omniviewplus-agent:latest\n    user: \"0:0\"\n"+topVolumes),
		// Mounts and volumes.
		"writable root":      after(stateLine, "      - /:/host/rw\n"),
		"/dev":               after(stateLine, "      - /dev:/dev\n"),
		"/run":               after(stateLine, "      - /run:/host/run\n"),
		"/var/run":           after(stateLine, "      - /var/run:/hostrun\n"),
		"docker socket":      after(stateLine, "      - "+dockerSocketMount+"\n"),
		"containerd socket":  after(stateLine, "      - /run/containerd/containerd.sock:/c.sock\n"),
		"no rslave":          replace("      - /:/host/root:ro,rslave\n", "      - /:/host/root:ro\n"),
		"second state":       after(stateLine, "      - state2:/var/lib/ovp-agent\n"),
		"bind state":         replace(stateLine, "      - ./state:/var/lib/ovp-agent\n"),
		"hub extra mount":    after(dataLine, "      - /:/host:ro\n"),
		"hub bind data":      replace(dataLine, "      - ./data:/data\n"),
		"hub extra port":     replace("      - \"4399:4399\"\n", "      - \"4399:4399\"\n      - \"22:22\"\n"),
		"agent port":         after("    network_mode: host\n", "    ports:\n      - \"9101:9101\"\n"),
		"volume driver_opts": replace(topVolumes, "volumes:\n  state:\n    driver_opts:\n      type: none\n      o: bind\n      device: /\n  data:\n"),
		"undeclared volume":  replace(topVolumes, "volumes:\n  data:\n"),
		"other image":        replace("image: ghcr.io/tsix2019/omniviewplus-hub:latest", "image: alpine:3"),
		// Secrets.
		"inline enroll token":   replace(`"${OVP_ENROLL_TOKEN:-}"`, fakeToken),
		"token as default":      replace(`"${OVP_ENROLL_TOKEN:-}"`, `"${OVP_ENROLL_TOKEN:-abc}"`),
		"token in :? message":   replace(`"${OVP_ENROLL_TOKEN:-}"`, `"${OVP_ENROLL_TOKEN:?`+fakeToken+`}"`),
		"key in :? message":     replace(hubEnv, "      OVP_MASTER_KEY: \"${OVP_MASTER_KEY:?Zm9vYmFyYmF6cXV4cXV1eHh4eA==}\"\n"),
		"hub master key":        replace(hubEnv, "      OVP_MASTER_KEY: abc\n"),
		"hub S3 secret":         after(hubEnv, "      OVP_BACKUP_S3_SECRET_KEY: abc\n"),
		"other password":        after(hubEnv, "      SMTP_PASSWORD: hunter2\n"),
		"token in x-casaos":     func(s string) string { return s + "  description: " + fakeToken + "\n" },
		"token in hub variable": after(hubEnv, "      OVP_PUBLIC_URL: https://x/?t="+fakeToken+"\n"),
		// Ways around the key checks (re-review 1, R1).
		"services alias": func(s string) string {
			return "x-s: &s\n  agent:\n    image: ghcr.io/tsix2019/omniviewplus-agent:latest\n    ipc: host\nservices: *s\n"
		},
		"alias key named x-": func(s string) string { return "x-k: &x-k userns_mode\n" + after(pidLine, "    *x-k : host\n")(s) },
		"second document":    func(s string) string { return s + "---\nservices:\n  agent:\n    privileged: true\n" },
		"services null":      func(string) string { return "services:\nvolumes:\n  state:\n" },

		// Hub settings.
		"hub without stop_grace_period": replace("    stop_grace_period: 30s\n", ""),
	}
	// The reason each case must fail for: a substring of one reported error.
	notAllowed := func(key string) string { return `key "` + key + `" is not allowed` }
	const mountNotAllowed, secretValue, token = "is not allowed; the agent gets exactly", "holds a value", "looks like a token"
	reasons := map[string]string{
		"privileged": notAllowed("privileged"), "cap_add": notAllowed("cap_add"), "devices": notAllowed("devices"),
		"security_opt": notAllowed("security_opt"), "group_add": notAllowed("group_add"), "ipc host": notAllowed("ipc"),
		"userns_mode host": notAllowed("userns_mode"), "cgroup host": notAllowed("cgroup"), "uts host": notAllowed("uts"),
		"sysctls": notAllowed("sysctls"), "device_cgroup_rules": notAllowed("device_cgroup_rules"),
		"volumes_from": notAllowed("volumes_from"), "extends": notAllowed("extends"), "labels": notAllowed("labels"),
		"command with token": notAllowed("command"), "entrypoint": notAllowed("entrypoint"),
		"merge key": "anchors and aliases", "top-level include": notAllowed("include"),
		"top-level networks": notAllowed("networks"),
		"privileged sidecar": "is neither", "second agent as root": `user = "0:0"`,
		"writable root": mountNotAllowed, "/dev": mountNotAllowed, "/run": mountNotAllowed, "/var/run": mountNotAllowed,
		"docker socket": "runtime socket", "containerd socket": "runtime socket", "no rslave": mountNotAllowed,
		"second state": "2 named volumes", "bind state": mountNotAllowed,
		"hub extra mount": "want exactly one named volume on /data", "hub bind data": "want exactly one named volume on /data",
		"hub extra port": "want one mapping to container port 4399", "agent port": "publishes nothing",
		"volume driver_opts": "has options", "undeclared volume": "is not declared", "other image": "is neither",
		"inline enroll token": token, "token as default": secretValue, "token in :? message": token,
		"key in :? message": secretValue, "hub master key": secretValue, "hub S3 secret": secretValue,
		"other password": secretValue, "token in x-casaos": token, "token in hub variable": token,
		"services alias": "anchors and aliases", "alias key named x-": "anchors and aliases",
		"second document": "more than one YAML document", "services null": "services is not a mapping",
		"hub without stop_grace_period": "want 30s",
	}
	for name, mutate := range cases {
		text := mutate(goodCompose)
		if text == goodCompose {
			t.Errorf("%s: the mutation changed nothing", name)
			continue
		}
		reason, ok := reasons[name]
		if !ok {
			t.Errorf("%s: no expected reason listed", name)
			continue
		}
		errs := checkComposeText(t, text)
		if !slices.ContainsFunc(errs, func(e string) bool { return strings.Contains(e, reason) }) {
			t.Errorf("%s: want an error containing %q, got %q", name, reason, errs)
		}
	}
	if len(reasons) != len(cases) {
		t.Errorf("%d reasons for %d cases", len(reasons), len(cases))
	}
}

// TestCheckAgentRejectsBadServices calls checkAgent directly, the way
// later tasks do, on mutations of a good service.
func TestCheckAgentRejectsBadServices(t *testing.T) {
	c, _, err := decodeCompose([]byte(goodCompose))
	if err != nil {
		t.Fatal(err)
	}
	good := c.Services["agent"]
	if errs := record(t, func(tb testing.TB) { checkAgent(tb, "good", good) }); len(errs) > 0 {
		t.Fatalf("checkAgent rejected the P3-g model: %v", errs)
	}
	clone := func() composeService {
		s := good
		s.Environment = map[string]string{}
		for k, v := range good.Environment {
			s.Environment[k] = v
		}
		s.Volumes = slices.Clone(good.Volumes)
		return s
	}
	replaceVolume := func(s *composeService, old, new string) {
		i := slices.Index(s.Volumes, old)
		if i < 0 {
			t.Fatalf("no volume %q", old)
		}
		s.Volumes[i] = new
	}
	cases := map[string]func(*composeService){
		"privileged":     func(s *composeService) { s.Privileged = true },
		"root":           func(s *composeService) { s.User = "0:0" },
		"devices":        func(s *composeService) { s.Devices = []string{"/dev/sda"} },
		"security_opt":   func(s *composeService) { s.SecurityOpt = []string{"seccomp=unconfined"} },
		"cap_add":        func(s *composeService) { s.CapAdd = []string{"SYS_ADMIN"} },
		"group_add":      func(s *composeService) { s.GroupAdd = []string{"0"} },
		"pid private":    func(s *composeService) { s.PID = "" },
		"bridge network": func(s *composeService) { s.NetworkMode = "" },
		"no rslave":      func(s *composeService) { replaceVolume(s, "/:/host/root:ro,rslave", "/:/host/root:ro") },
		"no HOST_ROOT":   func(s *composeService) { delete(s.Environment, "HOST_ROOT") },
		"inline token":   func(s *composeService) { s.Environment["OVP_TOKEN"] = "abc" },
		"no state dir":   func(s *composeService) { replaceVolume(s, "state:/var/lib/ovp-agent", "/sys:/host/sys:ro") },
		"extra mount":    func(s *composeService) { s.Volumes = append(s.Volumes, "/etc:/host/etc:ro") },
		"docker socket":  func(s *composeService) { s.Volumes = append(s.Volumes, dockerSocketMount) },
	}
	for name, mutate := range cases {
		s := clone()
		mutate(&s)
		if errs := record(t, func(tb testing.TB) { checkAgent(tb, name, s) }); len(errs) == 0 {
			t.Errorf("checkAgent accepted a service with %s", name)
		}
	}

	hub := c.Services["hub"]
	if errs := record(t, func(tb testing.TB) { checkHub(tb, "hub", hub) }); len(errs) > 0 {
		t.Fatalf("checkHub rejected a plain hub: %v", errs)
	}
	hub.User = "0:0"
	if errs := record(t, func(tb testing.TB) { checkHub(tb, "hub as root", hub) }); len(errs) == 0 {
		t.Errorf("checkHub accepted a hub running as root")
	}
}

// TestCheckSocketOptIn checks the opt-in check on the Synology agent file
// and on copies where the commented lines or the warning sit elsewhere.
func TestCheckSocketOptIn(t *testing.T) {
	const rel = "packaging/synology/compose/agent.yaml"
	good := strings.ReplaceAll(string(readRepoFile(t, rel)), "\r\n", "\n")
	if errs := record(t, func(tb testing.TB) { checkSocketOptInText(tb, rel, good) }); len(errs) > 0 {
		t.Fatalf("rejected %s: %v", rel, errs)
	}
	sock := "      # - " + dockerSocketMount + "\n"
	cases := map[string]string{
		"socket line outside the agent": strings.Replace(good, sock, "", 1) + "  # - " + dockerSocketMount + "\n",
		"socket line missing":           strings.Replace(good, sock, "", 1),
		"group_add missing":             strings.Replace(good, "    # group_add:\n", "", 1),
		"warning missing":               strings.Replace(good, "root-equivalent on the host", "root", 1),
		"warning at the top only": strings.Replace(
			strings.Replace(good, "root-equivalent on the host", "root", 1),
			"# OmniViewPlus agent", "# root-equivalent on the host\n# OmniViewPlus agent", 1),
		"socket line at the wrong depth": strings.Replace(good, sock, "    # - "+dockerSocketMount+"\n", 1),
	}
	for name, text := range cases {
		if text == good {
			t.Errorf("%s: the mutation changed nothing", name)
			continue
		}
		if errs := record(t, func(tb testing.TB) { checkSocketOptInText(tb, rel, text) }); len(errs) == 0 {
			t.Errorf("checkSocketOptIn accepted %s", name)
		}
	}
}

// TestFakeAgent checks the stand-in ovp-agent that the package script tests
// of later tasks start and stop: it records its arguments and environment and
// exits on TERM.
func TestFakeAgent(t *testing.T) {
	needShell(t)
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin", "ovp-agent")
	writeExecutable(t, bin, fakeAgent)

	if err := exec.Command(bin, "version").Run(); err == nil {
		t.Error("the fake agent accepted a subcommand other than run")
	}

	cmd := exec.Command(bin, "run", "--config", "/x/config.yaml")
	cmd.Env = append(os.Environ(), "OVP_INSTALL_TYPE=package", "OVP_STATE_DIR=/x/state")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "bin", "fake-agent.out")
	want := "args=run --config /x/config.yaml\ninstall_type=package\nstate_dir=/x/state\n"
	deadline := time.Now().Add(10 * time.Second)
	for {
		b, _ := os.ReadFile(out)
		if string(b) == want {
			break
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			t.Fatalf("fake-agent.out = %q, want %q", b, want)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("the fake agent did not exit cleanly on TERM: %v", err)
		}
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("the fake agent ignored TERM")
	}
}
