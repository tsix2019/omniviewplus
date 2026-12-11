//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/selfupdate"
)

func bakGone(a *Agent) bool {
	bakPath := a.exe() + ".bak"
	_, err := os.Stat(bakPath)
	return os.IsNotExist(err)
}

// waitForExit waits until the agent exits by itself with the given code,
// discarding other exit codes seen on the way.
func waitForExit(t *testing.T, a *Agent, timeout time.Duration, want int) {
	t.Helper()
	waitFor(t, timeout, fmt.Sprintf("the agent to exit with code %d", want), func() bool {
		select {
		case code := <-a.Exits:
			return code == want
		default:
			return false
		}
	})
}

// A pushed upgrade replaces the agent and is confirmed once it reconnects; an
// upgrade that cannot reach the hub rolls itself back (spec 7.8).
func TestAgentUpgradeAndRollback(t *testing.T) {
	if testing.Short() {
		t.Skip("takes about three minutes: a rollback needs the agent's 60 second confirmation timeout")
	}
	t.Parallel()

	// A hub with a release version only imports and pushes agents up to its
	// own version while update checks are off (ImportUpTo and minVersion in
	// hub/update), so it cannot offer 0.0.2 or 0.0.3. The unversioned "dev"
	// hub has neither limit.
	hub := newHubFrom(t, bins.hubDev)
	hub.BundleAgent("0.0.2", bins.agentV2)
	hub.BundleAgent("0.0.3", bins.agentV3)
	hub.Start()
	hub.Setup()
	agent := NewAgent(t, hub, bins.agentV1, hub.EnrollToken())
	agent.Start()

	var dev deviceRow
	waitFor(t, 60*time.Second, "agent 0.0.1 to enroll", func() bool {
		ds := hub.devices()
		if len(ds) != 1 || ds[0].AgentVersion != "0.0.1" || ds[0].LastSeen == 0 {
			return false
		}
		dev = ds[0]
		return true
	})

	// ---- 0.0.1 -> 0.0.2: upgrade succeeds and is confirmed ----
	hub.Upgrade(dev.ID, "0.0.2")
	waitForExit(t, agent, 60*time.Second, selfupdate.ExitRestart)
	waitFor(t, 90*time.Second, "the agent to reconnect as 0.0.2", func() bool {
		ds := hub.devices()
		return len(ds) == 1 && ds[0].AgentVersion == "0.0.2"
	})
	waitFor(t, 30*time.Second, "the .bak file to be removed after the upgrade is confirmed", func() bool {
		return bakGone(agent)
	})
	if v := agent.Version(); !strings.Contains(v, "0.0.2") {
		t.Fatalf("binary on disk after upgrade reports: %s", v)
	}

	// ---- 0.0.2 -> 0.0.3 while the hub goes away: the agent rolls back ----
	hubKilled := make(chan struct{})
	agent.SetBeforeRestart(func(code int) {
		if code == selfupdate.ExitRestart {
			hub.Kill() // the new binary will never get a Welcome
			close(hubKilled)
		}
	})
	hub.Upgrade(dev.ID, "0.0.3")
	select {
	case <-hubKilled:
	case <-time.After(60 * time.Second):
		t.Fatal("the agent did not exit with code 10 after being told to upgrade to 0.0.3")
	}
	if v := agent.Version(); !strings.Contains(v, "0.0.3") {
		t.Fatalf("binary on disk during the trial period reports: %s", v)
	}

	// Exits holds the 10 from this upgrade first, then the 11 from the rollback.
	waitForExit(t, agent, 2*time.Minute, selfupdate.ExitRolledBack)
	agent.SetBeforeRestart(nil)
	if v := agent.Version(); !strings.Contains(v, "0.0.2") {
		t.Fatalf("binary on disk after rollback reports: %s", v)
	}
	if !bakGone(agent) {
		t.Error("the .bak file should be gone once it has been restored")
	}

	restarted := time.Now().UnixMilli()
	hub.Start()
	waitFor(t, 2*time.Minute, "the rolled-back agent to reconnect as 0.0.2", func() bool {
		ds := hub.devices()
		return len(ds) == 1 && ds[0].AgentVersion == "0.0.2" && ds[0].LastSeen > restarted
	})
}
