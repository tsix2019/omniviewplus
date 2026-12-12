//go:build linux && !ovp_no_router

package main

import (
	"context"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// serve checks wan_ping_targets itself: the service may start it without
// runAgent's Validate (decision P3-p: only on Linux).
func TestServeRejectsBadWANPingTargets(t *testing.T) {
	resetDeep(t)
	_, errOut := capture(t)
	cfg := &config.Config{
		Hub: "https://mon.example.com", Token: "ovp_dev_x", StateDir: t.TempDir(),
		Collectors: "all", ProbeAllow: "local", LogLevel: "warn", WANPingTargets: "router.lan",
	}
	if code := serve(context.Background(), cfg, clock.Real(), func(int) {}); code != 2 {
		t.Errorf("exit code %d, want 2", code)
	}
	if !strings.Contains(errOut.String(), "wan_ping_targets") {
		t.Errorf("stderr = %q, want a message naming wan_ping_targets", errOut)
	}
}
