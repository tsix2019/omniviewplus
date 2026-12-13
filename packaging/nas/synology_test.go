package nas

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestSynologyCompose(t *testing.T) {
	const hubFile = "packaging/synology/compose/hub.yaml"
	hub := loadCompose(t, hubFile) // checks every service in the file
	if got := slices.Sorted(maps.Keys(hub.Services)); !slices.Equal(got, []string{"hub"}) {
		t.Errorf("%s: services %v, want [hub]", hubFile, got)
	}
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
	if got := slices.Sorted(maps.Keys(agent.Services)); !slices.Equal(got, []string{"agent"}) {
		t.Errorf("%s: services %v, want [agent]", agentFile, got)
	}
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

// deployAgent returns the commented-out agent service of
// deploy/docker-compose.yml with one level of comment markers removed (the
// socket opt-in stays commented), as a Compose file text and decoded.
func deployAgent(t *testing.T) (string, composeService, map[string]any) {
	t.Helper()
	const ref = "deploy/docker-compose.yml"
	var block []string
	in := false
	for _, l := range strings.Split(strings.ReplaceAll(string(readRepoFile(t, ref)), "\r\n", "\n"), "\n") {
		if l == "  # agent:" {
			in = true
		} else if in && !strings.HasPrefix(l, "  #") {
			break
		}
		if in {
			block = append(block, strings.TrimPrefix(strings.TrimPrefix(l, "  #"), " "))
		}
	}
	if len(block) < 10 {
		t.Fatalf("%s: no commented-out agent service found", ref)
	}
	// Indent the block under "services:", so it reads as a Compose file.
	text := "services:\n  " + strings.Join(block, "\n  ") + "\n"
	var c composeFile
	var raw struct {
		Services map[string]map[string]any `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(text), &c); err != nil {
		t.Fatalf("%s: agent block: %v", ref, err)
	}
	if err := yaml.Unmarshal([]byte(text), &raw); err != nil {
		t.Fatalf("%s: agent block: %v", ref, err)
	}
	return text, c.Services["agent"], raw.Services["agent"]
}

// TestAgentModelMatchesDeployCompose compares agentHostEnv, agentMounts, the
// allowed service keys and the socket opt-in with the commented-out agent
// service in deploy/docker-compose.yml, the reference the NAS files follow
// (decision P3-g), in both directions: a mount, HOST_* variable or key added
// to either side fails until the other follows.
func TestAgentModelMatchesDeployCompose(t *testing.T) {
	text, ref, raw := deployAgent(t)

	refHost := map[string]string{}
	for k, v := range ref.Environment {
		if strings.HasPrefix(k, "HOST_") {
			refHost[k] = v
		}
	}
	if !maps.Equal(refHost, agentHostEnv) {
		t.Errorf("HOST_* variables: deploy/docker-compose.yml has %v, agentHostEnv has %v", refHost, agentHostEnv)
	}

	var refMounts []string
	for _, v := range ref.Volumes {
		if !isNamedVolumeOn(v, "/var/lib/ovp-agent") {
			refMounts = append(refMounts, v)
		}
	}
	if !slices.Equal(slices.Sorted(slices.Values(refMounts)), slices.Sorted(slices.Values(agentMounts))) {
		t.Errorf("host mounts: deploy/docker-compose.yml has %v, agentMounts has %v", refMounts, agentMounts)
	}
	if !slices.ContainsFunc(ref.Volumes, func(v string) bool { return isNamedVolumeOn(v, "/var/lib/ovp-agent") }) {
		t.Errorf("deploy/docker-compose.yml: the agent has no named state volume")
	}
	if ref.NetworkMode != "host" || ref.PID != "host" || ref.Privileged || len(ref.Ports) > 0 {
		t.Errorf("deploy/docker-compose.yml agent: network_mode=%q pid=%q privileged=%v ports=%v",
			ref.NetworkMode, ref.PID, ref.Privileged, ref.Ports)
	}
	for k := range raw {
		if !slices.Contains(allowedServiceKeys, k) {
			t.Errorf("deploy/docker-compose.yml agent uses key %q, which allowedServiceKeys does not allow; update the NAS model", k)
		}
	}
	checkSocketOptInText(t, "deploy/docker-compose.yml (agent block)", text)
}
