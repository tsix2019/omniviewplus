//go:build e2e

package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// agentState is the state file of spec 7.5.
type agentState struct {
	DeviceID int64  `json:"device_id"`
	Token    string `json:"token"`
	Hub      string `json:"hub"`
}

// readState returns the agent's state file, or ok == false while it cannot be
// read yet: missing, or briefly locked while the agent replaces it (Windows
// reports a sharing violation then). Content that does not parse fails the
// test, because the agent writes the file atomically.
func readState(t *testing.T, path string) (st agentState, ok bool) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			t.Logf("state file not readable yet: %v", err)
		}
		return st, false
	}
	if err := json.Unmarshal(data, &st); err != nil {
		t.Fatalf("state file %s: %v", data, err)
	}
	return st, true
}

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
	first, ok := readState(t, statePath)
	if !ok {
		t.Fatal("the agent did not write state.json after enrolling")
	}
	if !strings.HasPrefix(first.Token, "ovp_dev_") || first.Hub != hub.URL || first.DeviceID != dev.ID {
		t.Errorf("state.json should hold the issued device token, the hub address and device %d: %+v", dev.ID, first)
	}

	// Same machine, same enrollment token, token lost: it must come back as
	// the same device (matched by fingerprint), not as a duplicate.
	agent.Stop()
	if err := os.Remove(statePath); err != nil {
		t.Fatal(err)
	}
	// Samples of the old process may still be flushed after this point, but
	// they were all collected before it: anything stored with a later
	// timestamp comes from the new process.
	stopped := time.Now().UnixMilli()
	agent.Start()

	// The new state file appears only once the hub has accepted the
	// enrollment and issued a token (Welcome.issued_token).
	var second agentState
	waitFor(t, 60*time.Second, "the re-enrolled agent to save a new device token", func() bool {
		st, ok := readState(t, statePath)
		if !ok || !strings.HasPrefix(st.Token, "ovp_dev_") {
			return false
		}
		second = st
		return true
	})
	if second.DeviceID != dev.ID {
		t.Fatalf("re-enrolling on the same machine was given device %d, want %d", second.DeviceID, dev.ID)
	}
	if second.Token == first.Token {
		t.Errorf("re-enrolling should issue a new device token")
	}
	waitFor(t, 60*time.Second, "a sample from the re-enrolled agent", func() bool {
		ts := hub.sampleTimes(dev.ID, "mem.usage")
		return len(ts) > 0 && ts[len(ts)-1] > stopped
	})
	if ds := hub.devices(); len(ds) != 1 || ds[0].ID != dev.ID {
		t.Fatalf("re-enrolling on the same machine produced %d device rows: %+v", len(ds), ds)
	}
}
