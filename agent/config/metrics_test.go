package config

import (
	"strings"
	"testing"
)

func TestValidateMetricsListen(t *testing.T) {
	for _, ok := range []string{"", "127.0.0.1:9101", "[::1]:9101", ":9101", "localhost:1"} {
		if err := validateMetricsListen(ok); err != nil {
			t.Errorf("%q rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{"9101", "127.0.0.1", "127.0.0.1:0", "127.0.0.1:70000", "127.0.0.1:http", "http://127.0.0.1:9101"} {
		if err := validateMetricsListen(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestLoad_MetricsListen(t *testing.T) {
	vars := map[string]string{
		"OVP_HUB":       "https://hub.example.com",
		"OVP_TOKEN":     "ovp_dev_0123456789012345678901234567890123456789012",
		"OVP_STATE_DIR": t.TempDir(),
	}
	empty := writeFile(t, "")

	cfg, err := Load([]string{"--config", empty}, env(vars))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.MetricsListen != "" {
		t.Fatalf("default MetricsListen = %q, want empty (no listener)", cfg.MetricsListen)
	}

	// The config file key.
	if cfg, err = Load([]string{"--config", writeFile(t, "metrics_listen: 127.0.0.1:9000\n")}, env(vars)); err != nil || cfg.MetricsListen != "127.0.0.1:9000" {
		t.Fatalf("from file: %+v, %v", cfg, err)
	}

	vars["OVP_METRICS_LISTEN"] = "127.0.0.1:9101"
	if cfg, err = Load([]string{"--config", empty}, env(vars)); err != nil || cfg.MetricsListen != "127.0.0.1:9101" {
		t.Fatalf("from env: %+v, %v", cfg, err)
	}
	// The command line wins over the environment.
	if cfg, err = Load([]string{"--config", empty, "--metrics-listen", "127.0.0.1:9200"}, env(vars)); err != nil || cfg.MetricsListen != "127.0.0.1:9200" {
		t.Fatalf("from flag: %+v, %v", cfg, err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate rejects a valid metrics_listen: %v", err)
	}

	// Load only merges (A9-2): an invalid value loads, so that commands
	// that do not serve (uninstall, status) still work, and Validate,
	// which run and install call, rejects it.
	vars["OVP_METRICS_LISTEN"] = "not-an-address"
	if cfg, err = Load([]string{"--config", empty}, env(vars)); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if err := cfg.Validate(); err == nil {
		t.Fatal("invalid OVP_METRICS_LISTEN accepted by Validate")
	}
}

// metrics_listen is left out of a saved file while empty, so the file
// still loads in an agent that does not know the key.
func TestSave_OmitsEmptyMetricsListen(t *testing.T) {
	path := writeFile(t, "")
	c := &Config{Hub: "https://h", StateDir: "sd", Collectors: "all", ProbeAllow: "local", LogLevel: "info", DockerHost: DefaultDockerHost, ContainerLogs: true}
	data, err := c.marshal()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "metrics_listen") {
		t.Fatalf("empty metrics_listen written:\n%s", data)
	}
	c.MetricsListen = "127.0.0.1:9101"
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	back, err := Load([]string{"--config", path}, env(nil))
	if err != nil || back.MetricsListen != "127.0.0.1:9101" {
		t.Fatalf("round trip: %+v, %v", back, err)
	}
}
