package config

import (
	"strings"
	"testing"
)

func TestValidateChecksPingTargets(t *testing.T) {
	c := Config{Hub: "https://mon.example.com", LogLevel: "info", ProbeAllow: "local", WANPingTargets: "router.lan"}
	err := c.Validate()
	if err == nil || !strings.Contains(err.Error(), "wan_ping_targets") {
		t.Fatalf("Validate = %v, want an error naming wan_ping_targets", err)
	}
}
