package config

import (
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLoadRouterKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("status_file: /from/file.json\nwan_ping_targets: 9.9.9.9\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load([]string{"--config", path}, env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.StatusFile != "/from/file.json" || c.WANPingTargets != "9.9.9.9" {
		t.Fatalf("file values not loaded: %+v", c)
	}
	c, err = Load([]string{"--config", path, "--wan-ping-targets", "8.8.8.8"},
		env(map[string]string{"OVP_STATUS_FILE": "/from/env.json", "OVP_WAN_PING_TARGETS": "1.0.0.1"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.StatusFile != "/from/env.json" {
		t.Errorf("StatusFile = %q, want env to beat file", c.StatusFile)
	}
	if c.WANPingTargets != "8.8.8.8" {
		t.Errorf("WANPingTargets = %q, want flag to beat env", c.WANPingTargets)
	}
}

func TestRouterKeysDefaultEmpty(t *testing.T) {
	c, err := Load([]string{"--config", writeFile(t, "")}, env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.StatusFile != "" || c.WANPingTargets != "" {
		t.Fatalf("defaults must be empty: %+v", c)
	}
}

func TestPingTargets(t *testing.T) {
	addrs := func(ss ...string) []netip.Addr {
		var out []netip.Addr
		for _, s := range ss {
			out = append(out, netip.MustParseAddr(s))
		}
		return out
	}
	ok := map[string][]netip.Addr{
		"":                                addrs("223.5.5.5", "1.1.1.1"),
		" 8.8.8.8 , 2400:3200::1 ,":       addrs("8.8.8.8", "2400:3200::1"),
		"1.1.1.1,1.1.1.1":                 addrs("1.1.1.1"),
		"::ffff:9.9.9.9":                  addrs("9.9.9.9"),
		"1.1.1.1,8.8.8.8,9.9.9.9,1.0.0.1": addrs("1.1.1.1", "8.8.8.8", "9.9.9.9", "1.0.0.1"),
	}
	for spec, want := range ok {
		c := &Config{WANPingTargets: spec}
		got, err := c.PingTargets()
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("PingTargets(%q) = %v, %v; want %v", spec, got, err, want)
		}
	}
	bad := []string{"dns.google", "0.0.0.0", "::", "224.0.0.1", "1.1.1.1,2.2.2.2,3.3.3.3,4.4.4.4,5.5.5.5", "10.0.0.0/8"}
	for _, spec := range bad {
		c := &Config{WANPingTargets: spec}
		if _, err := c.PingTargets(); err == nil {
			t.Errorf("PingTargets(%q) should fail", spec)
		}
	}
}

func TestValidateChecksPingTargets(t *testing.T) {
	c := Config{Hub: "https://mon.example.com", LogLevel: "info", ProbeAllow: "local", WANPingTargets: "router.lan"}
	err := c.Validate()
	if err == nil || !strings.Contains(err.Error(), "wan_ping_targets") {
		t.Fatalf("Validate = %v, want an error naming wan_ping_targets", err)
	}
}
