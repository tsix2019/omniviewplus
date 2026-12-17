//go:build !windows

package main

import "testing"

// The service-manager commands "ovp-agent install" runs (systemctl,
// rc-service, pw, sysrc, service, ...) get no OVP_* variables: install runs
// with the tokens in its environment (phase 6 item 8). Other variables stay.
func TestHostRunDropsOVPVariables(t *testing.T) {
	t.Setenv("OVP_TOKEN", "secret-token")
	t.Setenv("OVP_ENROLL_TOKEN", "secret-enroll")
	t.Setenv("KEEP_ME", "kept")
	check := `[ -z "${OVP_TOKEN+x}" ] && [ -z "${OVP_ENROLL_TOKEN+x}" ] && [ "$KEEP_ME" = kept ]`
	if err := hostSystem().run("/bin/sh", "-c", check); err != nil {
		t.Fatalf("the service command saw the agent's OVP_* variables or lost others: %v", err)
	}
}
