//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Enrollment with a shared token, regular reporting, and re-running the same
// install on the same machine (acceptance criteria 1 and 2).
func TestEnrollReportAndReEnroll(t *testing.T) {
	t.Parallel()
	hub, agent, dev := startPair(t)

	if dev.AgentVersion != "0.0.1" {
		t.Errorf("devices.agent_version = %q, want 0.0.1", dev.AgentVersion)
	}
	waitFor(t, 60*time.Second, "regular reports", func() bool {
		return len(hub.sampleTimes(dev.ID, "mem.usage")) >= 3
	})
	ts := hub.sampleTimes(dev.ID, "mem.usage")
	for i := 1; i < len(ts); i++ {
		if gap := time.Duration(ts[i]-ts[i-1]) * time.Millisecond; gap < reportInterval/2 || gap > 2*reportInterval {
			t.Errorf("gap between reports %d and %d is %s, want about %s", i-1, i, gap, reportInterval)
		}
	}

	// The hub issued a device token and the agent saved it.
	statePath := filepath.Join(agent.StateDir, "state.json")
	state, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("state file: %v", err)
	}
	if !strings.Contains(string(state), `"ovp_dev_`) || !strings.Contains(string(state), hub.URL) {
		t.Errorf("state.json should hold the issued device token and the hub address: %s", state)
	}

	// Same machine, same enrollment token, token lost: it must come back as
	// the same device (matched by fingerprint), not as a duplicate.
	agent.Stop()
	if err := os.Remove(statePath); err != nil {
		t.Fatal(err)
	}
	before := hub.devices()[0].LastSeen
	agent.Start()
	waitFor(t, 60*time.Second, "the re-enrolled agent to report", func() bool {
		ds := hub.devices()
		return len(ds) >= 1 && ds[0].LastSeen > before
	})
	if ds := hub.devices(); len(ds) != 1 || ds[0].ID != dev.ID {
		t.Fatalf("re-enrolling on the same machine produced %d device rows: %+v", len(ds), ds)
	}
	if state, err := os.ReadFile(statePath); err != nil || !strings.Contains(string(state), `"ovp_dev_`) {
		t.Errorf("a new device token should have been issued and saved: %s, %v", state, err)
	}
}
