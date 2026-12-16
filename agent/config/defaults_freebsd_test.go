package config

import "testing"

func TestFreeBSDDefaults(t *testing.T) {
	if got := defaultPath("freebsd", ""); got != "/usr/local/etc/ovp-agent/config.yaml" {
		t.Errorf("defaultPath(freebsd) = %q", got)
	}
	if got := defaultStateDir("freebsd", ""); got != "/var/db/ovp-agent" {
		t.Errorf("defaultStateDir(freebsd) = %q", got)
	}
	if got := defaultPath("linux", ""); got != "/etc/ovp-agent/config.yaml" {
		t.Errorf("defaultPath(linux) changed: %q", got)
	}
}
