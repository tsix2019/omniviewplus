package config

import (
	"testing"
	"time"
)

func TestRetentionClients(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	args := []string{"--data-dir", t.TempDir()}

	c, _, err := Load(args, env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.Retention.Clients != 720*time.Hour {
		t.Errorf("default = %v, want 720h (30 days)", c.Retention.Clients)
	}
	c, _, err = Load(args, env(map[string]string{"OVP_RETENTION_CLIENTS": "168h"}))
	if err != nil || c.Retention.Clients != 168*time.Hour {
		t.Errorf("OVP_RETENTION_CLIENTS=168h gave %v, %v", c.Retention.Clients, err)
	}
	c, _, err = Load(append(args, "--retention-clients", "48h"), env(map[string]string{"OVP_RETENTION_CLIENTS": "168h"}))
	if err != nil || c.Retention.Clients != 48*time.Hour {
		t.Errorf("--retention-clients=48h gave %v, %v", c.Retention.Clients, err)
	}
	if _, _, err := Load(args, env(map[string]string{"OVP_RETENTION_CLIENTS": "30m"})); err == nil {
		t.Error("a retention below 1h was accepted")
	}
	if _, _, err := Load(args, env(map[string]string{"OVP_RETENTION_CLIENTS": "0"})); err == nil {
		t.Error("a zero retention was accepted")
	}
	if _, _, err := Load(args, env(map[string]string{"OVP_RETENTION_CLIENTS": "-24h"})); err == nil {
		t.Error("a negative retention was accepted")
	}
	// The ordinary retention keys are independent of the clients one.
	c, _, err = Load(args, env(map[string]string{"OVP_RETENTION_RAW": "48h"}))
	if err != nil || c.Retention.Clients != 720*time.Hour || c.Retention.Raw != 48*time.Hour {
		t.Errorf("raw override leaked into clients: %+v, %v", c.Retention, err)
	}
}
