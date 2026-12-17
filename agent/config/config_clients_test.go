package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClientsOptions(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	empty := write("empty.yaml", "")
	file := write("clients.yaml", "clients: true\nclients_leases: /tmp/other.leases\n")

	cases := []struct {
		name       string
		args       []string
		env        map[string]string
		wantOn     bool
		wantLeases string
		wantErr    bool
	}{
		{name: "default", args: []string{"--config", empty}},
		{name: "env", args: []string{"--config", empty}, env: map[string]string{"OVP_CLIENTS": "true", "OVP_CLIENTS_LEASES": "/var/dhcp.leases"}, wantOn: true, wantLeases: "/var/dhcp.leases"},
		{name: "file", args: []string{"--config", file}, wantOn: true, wantLeases: "/tmp/other.leases"},
		{name: "env over file", args: []string{"--config", file}, env: map[string]string{"OVP_CLIENTS": "false"}, wantOn: false, wantLeases: "/tmp/other.leases"},
		{name: "flag over env", args: []string{"--config", empty, "--clients=false"}, env: map[string]string{"OVP_CLIENTS": "true"}},
		{name: "flag on", args: []string{"--config", empty, "--clients", "--clients-leases", "/x.leases"}, wantOn: true, wantLeases: "/x.leases"},
		{name: "bad bool", args: []string{"--config", empty}, env: map[string]string{"OVP_CLIENTS": "maybe"}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, err := Load(tc.args, func(k string) string { return tc.env[k] })
			if tc.wantErr {
				if err == nil {
					t.Fatal("no error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if c.Clients != tc.wantOn || c.ClientsLeases != tc.wantLeases {
				t.Errorf("Clients = %v, ClientsLeases = %q; want %v, %q", c.Clients, c.ClientsLeases, tc.wantOn, tc.wantLeases)
			}
		})
	}
}

// Preflight B3: an agent rejects unknown keys, so a file saved with the
// clients settings at their defaults must not name them (rollback).
func TestSaveOmitsDefaultClientsSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	c := &Config{Hub: "https://h"}
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "clients") {
		t.Errorf("saved file names a clients setting at its default:\n%s", data)
	}

	c.Clients, c.ClientsLeases = true, "/var/dhcp.leases"
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	back, err := Load([]string{"--config", path}, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if !back.Clients || back.ClientsLeases != "/var/dhcp.leases" {
		t.Errorf("clients settings did not load back: %+v", back)
	}
}

// clients_leases is read by the collector running as root; a relative path
// would be resolved against the service's working directory, so only an
// absolute path is accepted (phase 6 item 7). Empty means the default.
func TestValidateClientsLeasesMustBeAbsolute(t *testing.T) {
	base := Config{Hub: "https://mon.example.com", LogLevel: "info", ProbeAllow: "local"}
	for _, p := range []string{"", "/tmp/dhcp.leases", "/var/lib/misc/dnsmasq.leases"} {
		c := base
		c.ClientsLeases = p
		if err := c.Validate(); err != nil {
			t.Errorf("clients_leases %q rejected: %v", p, err)
		}
	}
	for _, p := range []string{"dhcp.leases", "./dhcp.leases", "../tmp/dhcp.leases", "tmp/dhcp.leases"} {
		c := base
		c.ClientsLeases = p
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "absolute path") {
			t.Errorf("clients_leases %q: err = %v, want an absolute-path error", p, err)
		}
	}
}
