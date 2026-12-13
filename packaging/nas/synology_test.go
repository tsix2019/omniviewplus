package nas

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestSynologyCompose(t *testing.T) {
	const hubFile = "packaging/synology/compose/hub.yaml"
	hub := loadCompose(t, hubFile)
	h := service(t, hubFile, hub, "hub")
	checkHub(t, hubFile, h)
	if _, ok := hub.Volumes["ovp-hub-data"]; !ok {
		t.Errorf("%s: the named volume ovp-hub-data is not declared", hubFile)
	}
	// Same hub settings as deploy/docker-compose.yml (D20, D41).
	for _, k := range []string{"OVP_PUBLIC_URL", "OVP_TRUSTED_PROXIES", "OVP_UPDATE_CHECK"} {
		if _, ok := h.Environment[k]; !ok {
			t.Errorf("%s: %s is not listed", hubFile, k)
		}
	}

	const agentFile = "packaging/synology/compose/agent.yaml"
	agent := loadCompose(t, agentFile)
	a := service(t, agentFile, agent, "agent")
	checkAgent(t, agentFile, a)
	// The hub address and the tokens come from the project's .env file (or
	// are typed into Container Manager's editor), never from this file.
	for _, k := range []string{"OVP_HUB", "OVP_TOKEN", "OVP_ENROLL_TOKEN"} {
		if !isEnvRef(a.Environment[k]) || !strings.HasPrefix(a.Environment[k], "${"+k) {
			t.Errorf("%s: %s = %q, want a ${%s...} reference", agentFile, k, a.Environment[k], k)
		}
	}
	if _, ok := agent.Volumes["ovp-agent-state"]; !ok {
		t.Errorf("%s: the named volume ovp-agent-state is not declared", agentFile)
	}
	checkSocketOptIn(t, agentFile)

	// Container Manager names the project in its wizard.
	for file, c := range map[string]composeFile{hubFile: hub, agentFile: agent} {
		if c.Name != "" {
			t.Errorf("%s: top-level name %q; Container Manager sets the project name", file, c.Name)
		}
	}
}

// TestAgentModelMatchesDeployCompose ties agentHostEnv, agentMounts and the
// socket opt-in to the commented-out agent service in deploy/docker-compose.yml,
// the reference the NAS files follow (decision P3-g).
func TestAgentModelMatchesDeployCompose(t *testing.T) {
	const ref = "deploy/docker-compose.yml"
	text := string(readRepoFile(t, ref))
	for k, v := range agentHostEnv {
		if !strings.Contains(text, k+": "+v) {
			t.Errorf("%s has no %s: %s; agentHostEnv has drifted", ref, k, v)
		}
	}
	for _, m := range agentMounts {
		if !strings.Contains(text, "- "+m) {
			t.Errorf("%s has no mount %s; agentMounts has drifted", ref, m)
		}
	}
	if !strings.Contains(text, "# - "+dockerSocketMount) {
		t.Errorf("%s no longer offers %s commented out", ref, dockerSocketMount)
	}
}

func TestIsEnvRef(t *testing.T) {
	for v, want := range map[string]bool{
		"${OVP_TOKEN}":              true,
		"${OVP_TOKEN:-}":            true,
		"${OVP_HUB:?set OVP_HUB}":   true,
		"${OVP_NAME-nas}":           true,
		"":                          false,
		"ovp_enr_abc":               false,
		"${OVP_TOKEN}x":             false,
		"x${OVP_TOKEN}":             false,
		"$OVP_TOKEN":                false,
		"${OVP_TOKEN:-ovp_dev_abc}": true,
	} {
		if got := isEnvRef(v); got != want {
			t.Errorf("isEnvRef(%q) = %v, want %v", v, got, want)
		}
	}
}

// recorder is a testing.TB that collects what the check helpers report.
type recorder struct {
	testing.TB
	errs []string
}

func (r *recorder) Helper() {}
func (r *recorder) Errorf(format string, args ...any) {
	r.errs = append(r.errs, fmt.Sprintf(format, args...))
}

// TestCheckHelpersRejectBadServices makes sure checkHub and checkAgent catch
// the container model of the original plan (privileged root with the Docker
// socket) and a token written into the file, and accept the P3-g model.
func TestCheckHelpersRejectBadServices(t *testing.T) {
	good := composeService{
		Image:       agentImage + "latest",
		Restart:     "unless-stopped",
		NetworkMode: "host",
		PID:         "host",
		Environment: map[string]string{"OVP_INSTALL_TYPE": "docker", "OVP_ENROLL_TOKEN": "${OVP_ENROLL_TOKEN:-}"},
		Volumes:     append([]string{"ovp-agent-state:/var/lib/ovp-agent"}, agentMounts...),
	}
	for k, v := range agentHostEnv {
		good.Environment[k] = v
	}
	r := &recorder{TB: t}
	checkAgent(r, "good", good)
	if len(r.errs) > 0 {
		t.Fatalf("checkAgent rejected the P3-g model: %v", r.errs)
	}

	clone := func() composeService {
		s := good
		s.Environment = map[string]string{}
		for k, v := range good.Environment {
			s.Environment[k] = v
		}
		s.Volumes = append([]string(nil), good.Volumes...)
		return s
	}
	cases := map[string]func(*composeService){
		"privileged":     func(s *composeService) { s.Privileged = true },
		"root":           func(s *composeService) { s.User = "0:0" },
		"docker socket":  func(s *composeService) { s.Volumes = append(s.Volumes, dockerSocketMount) },
		"group_add":      func(s *composeService) { s.GroupAdd = []string{"0"} },
		"cap_add":        func(s *composeService) { s.CapAdd = []string{"SYS_ADMIN"} },
		"no rslave":      func(s *composeService) { s.Volumes[3] = "/:/host/root:ro" },
		"no HOST_ROOT":   func(s *composeService) { delete(s.Environment, "HOST_ROOT") },
		"inline token":   func(s *composeService) { s.Environment["OVP_TOKEN"] = "ovp_dev_abc" },
		"token default":  func(s *composeService) { s.Environment["OVP_ENROLL_TOKEN"] = "${OVP_ENROLL_TOKEN:-ovp_enr_abc}" },
		"no state dir":   func(s *composeService) { s.Volumes = s.Volumes[1:] },
		"bridge network": func(s *composeService) { s.NetworkMode = "" },
	}
	for name, mutate := range cases {
		s := clone()
		mutate(&s)
		r := &recorder{TB: t}
		checkAgent(r, name, s)
		if len(r.errs) == 0 {
			t.Errorf("checkAgent accepted a service with %s", name)
		}
	}

	hub := composeService{
		Image:       hubImage + "latest",
		Restart:     "unless-stopped",
		Ports:       []string{"4399:4399"},
		Environment: map[string]string{"OVP_INSTALL_TYPE": "docker"},
		Volumes:     []string{"ovp-hub-data:/data"},
	}
	r = &recorder{TB: t}
	checkHub(r, "hub", hub)
	if len(r.errs) > 0 {
		t.Fatalf("checkHub rejected a plain hub: %v", r.errs)
	}
	hub.User = "0:0"
	r = &recorder{TB: t}
	checkHub(r, "hub as root", hub)
	if len(r.errs) == 0 {
		t.Errorf("checkHub accepted a hub running as root")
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
