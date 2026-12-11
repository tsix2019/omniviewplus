package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHubProbeAllow(t *testing.T) {
	dir := t.TempDir()

	c, _, err := Load(nil, env(map[string]string{"OVP_DATA_DIR": dir}))
	if err != nil {
		t.Fatal(err)
	}
	if c.HubProbeAllow != "any" {
		t.Errorf("default HubProbeAllow = %q, want any", c.HubProbeAllow)
	}

	c, _, err = Load(nil, env(map[string]string{"OVP_DATA_DIR": dir, "OVP_HUB_PROBE_ALLOW": "local,10.8.0.0/16"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.HubProbeAllow != "local,10.8.0.0/16" {
		t.Errorf("HubProbeAllow = %q", c.HubProbeAllow)
	}

	c, _, err = Load([]string{"--hub-probe-allow", "none"}, env(map[string]string{"OVP_DATA_DIR": dir, "OVP_HUB_PROBE_ALLOW": "any"}))
	if err != nil || c.HubProbeAllow != "none" {
		t.Errorf("flag must win over env: %q, %v", c.HubProbeAllow, err)
	}

	_, _, err = Load(nil, env(map[string]string{"OVP_DATA_DIR": dir, "OVP_HUB_PROBE_ALLOW": "10.0.0.0/99"}))
	if err == nil || !strings.Contains(err.Error(), "OVP_HUB_PROBE_ALLOW") {
		t.Errorf("invalid allowlist: err = %v, want an error naming OVP_HUB_PROBE_ALLOW", err)
	}
}

func TestHubProbeWrite(t *testing.T) {
	dir := t.TempDir()

	c, _, err := Load(nil, env(map[string]string{"OVP_DATA_DIR": dir}))
	if err != nil {
		t.Fatal(err)
	}
	if c.ProbeWrite {
		t.Error("ProbeWrite must default to false")
	}

	c, _, err = Load(nil, env(map[string]string{"OVP_DATA_DIR": dir, "OVP_HUB_PROBE_WRITE": "true"}))
	if err != nil || !c.ProbeWrite {
		t.Errorf("env: ProbeWrite = %v, %v", c.ProbeWrite, err)
	}

	c, _, err = Load([]string{"--probe-write=false"}, env(map[string]string{"OVP_DATA_DIR": dir, "OVP_HUB_PROBE_WRITE": "true"}))
	if err != nil || c.ProbeWrite {
		t.Errorf("flag must win over env: %v, %v", c.ProbeWrite, err)
	}

	_, _, err = Load(nil, env(map[string]string{"OVP_DATA_DIR": dir, "OVP_HUB_PROBE_WRITE": "maybe"}))
	if err == nil || !strings.Contains(err.Error(), "OVP_HUB_PROBE_WRITE") {
		t.Errorf("invalid value: err = %v, want an error naming OVP_HUB_PROBE_WRITE", err)
	}
}

func TestHubProbeKeysInFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(file, []byte("hub_probe_allow: [local, 203.0.113.0/24]\nprobe_write: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, _, err := Load(nil, env(map[string]string{"OVP_DATA_DIR": dir}))
	if err != nil {
		t.Fatal(err)
	}
	if c.HubProbeAllow != "local,203.0.113.0/24" || !c.ProbeWrite {
		t.Errorf("from file: HubProbeAllow = %q, ProbeWrite = %v", c.HubProbeAllow, c.ProbeWrite)
	}
}
