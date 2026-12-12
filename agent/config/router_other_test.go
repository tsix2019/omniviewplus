//go:build !linux

package config

import "testing"

// Decision P3-p: only Linux has a WAN prober, so other systems do not check
// a setting nothing reads.
func TestValidateIgnoresPingTargetsOffLinux(t *testing.T) {
	c := Config{Hub: "https://mon.example.com", LogLevel: "info", ProbeAllow: "local", WANPingTargets: "router.lan"}
	if err := c.Validate(); err != nil {
		t.Fatalf("Validate = %v, want nil outside Linux", err)
	}
}
