//go:build e2e

package e2e

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// hasFastRun reports whether ts contains n consecutive samples newer than
// since whose spacing never exceeds maxGapMS.
func hasFastRun(ts []int64, since int64, n int, maxGapMS int64) bool {
	run := 1
	for i := 1; i < len(ts); i++ {
		if ts[i-1] > since && ts[i]-ts[i-1] <= maxGapMS {
			run++
			if run >= n {
				return true
			}
		} else {
			run = 1
		}
	}
	return false
}

// While someone watches a device's live stream the agent reports every
// second; after they leave it returns to the base interval within two
// minutes (acceptance criterion 7).
func TestAdaptiveRateWhileWatching(t *testing.T) {
	if testing.Short() {
		t.Skip("takes up to four minutes")
	}
	t.Parallel()
	hub, _, dev := startPair(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	watchStart := time.Now().UnixMilli()
	streamEnded := hub.OpenStream(ctx, fmt.Sprintf("device:%d", dev.ID))

	waitFor(t, 100*time.Second, "one-second reporting while the stream is open", func() bool {
		return hasFastRun(hub.sampleTimes(dev.ID, "mem.usage"), watchStart, 5, 2000)
	})

	cancel()
	select {
	case <-streamEnded:
	case <-time.After(10 * time.Second):
		t.Fatal("the stream did not end after cancelling the request")
	}
	closed := time.Now().UnixMilli()

	// The last SetRate{1, 90} may have been sent just before the viewer left,
	// so the fast rate can persist for up to 90 seconds.
	waitFor(t, 150*time.Second, "reporting to return to the base interval", func() bool {
		ts := hub.sampleTimes(dev.ID, "mem.usage")
		n := len(ts)
		return n >= 2 && ts[n-1] > closed && ts[n-1]-ts[n-2] >= (reportInterval-time.Second).Milliseconds()
	})
}
