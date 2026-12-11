//go:build e2e

package e2e

import (
	"testing"
	"time"
)

// The hub disappears for six report intervals. Reports collected meanwhile
// must be buffered by the agent and stored with their original timestamps
// once the hub is back (acceptance criterion 5).
func TestBackfillAfterHubOutage(t *testing.T) {
	if testing.Short() {
		t.Skip("takes about a minute")
	}
	t.Parallel()
	hub, _, dev := startPair(t)
	waitFor(t, 60*time.Second, "two reports before the outage", func() bool {
		return len(hub.sampleTimes(dev.ID, "mem.usage")) >= 2
	})

	const outage = 6 * reportInterval
	hub.Kill()
	down := time.Now()
	waitFor(t, outage+10*time.Second, "the outage to last six report intervals", func() bool {
		return time.Since(down) >= outage
	})
	up := time.Now()
	hub.Start()

	// Samples timestamped well inside the outage can only come from the buffer.
	lo := down.Add(reportInterval).UnixMilli()
	hi := up.Add(-reportInterval).UnixMilli()
	waitFor(t, 2*time.Minute, "buffered reports to be stored with their original timestamps", func() bool {
		n := 0
		for _, ts := range hub.sampleTimes(dev.ID, "mem.usage") {
			if ts > lo && ts < hi {
				n++
			}
		}
		return n >= 2
	})
	waitFor(t, time.Minute, "live reporting to resume", func() bool {
		ts := hub.sampleTimes(dev.ID, "mem.usage")
		return len(ts) > 0 && ts[len(ts)-1] > up.UnixMilli()
	})

	// No hole in the curve. The reports in flight when the hub was killed may
	// be lost, so allow up to 3.5 intervals; without backfill the hole would
	// be the whole outage (6 intervals) plus the reconnect delay.
	maxGap := (7 * reportInterval / 2).Milliseconds()
	ts := hub.sampleTimes(dev.ID, "mem.usage")
	for i := 1; i < len(ts); i++ {
		if gap := ts[i] - ts[i-1]; gap > maxGap {
			t.Errorf("gap of %d ms between samples at %d and %d; the outage left a hole in the history", gap, ts[i-1], ts[i])
		}
	}
}
