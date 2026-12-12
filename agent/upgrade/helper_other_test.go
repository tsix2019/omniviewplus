//go:build !linux

package upgrade

import (
	"strings"
	"testing"
)

// OVP_UPGRADE_HELPER is set only by the systemd unit; elsewhere it is a
// mistake that must stop the agent rather than be ignored.
func TestHelperModeNeedsLinux(t *testing.T) {
	_, err := New(Options{HubURL: "https://hub.example", Helper: "/var/lib/ovp-agent/upgrade"})
	if err == nil || !strings.Contains(err.Error(), "the upgrade helper is only supported on Linux") {
		t.Errorf("New = %v", err)
	}
}
