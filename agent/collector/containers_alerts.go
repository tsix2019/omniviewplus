package collector

import "time"

// The three metrics of the container default rules (phase 6 spec 2.1):
// container.crashed, container.health and container.restarts_recent. The
// hub's rules compare only the latest value, so the agent derives them.

// containerCrashedValue is container.crashed: 1 when a container that is not
// running (or restarting, or paused) ended its last run abnormally, that is
// killed for running out of memory or with an exit code other than 0, 137 and
// 143 (user decision 3: 137 and 143 are SIGKILL and SIGTERM, which a
// "docker stop" or "docker kill" sends). A container that never ran
// ("created") is 0. Decision P6-y (revised): only an exit that finished at or
// after (collector start - crashedWindow) counts, so upgrading the agent does
// not raise an alert for every long-dead container, while a crash alert keeps
// firing for as long as the container stays down. A zero finishedAt is old.
func containerCrashedValue(state string, oomKilled bool, exitCode int, finishedAt, start time.Time) float64 {
	switch state {
	case "running", "restarting", "paused", "created":
		return 0
	}
	if finishedAt.IsZero() || finishedAt.Before(start.Add(-crashedWindow)) {
		return 0
	}
	if oomKilled {
		return 1
	}
	switch exitCode {
	case 0, 137, 143:
		return 0
	}
	return 1
}

// crashedWindow is how far before the collector start an exit still counts.
const crashedWindow = 24 * time.Hour

// containerHealthValue is container.health (preflight C1, decision P6-a).
// For a running container: 1 for "healthy", 0 for "unhealthy", nothing for
// "starting" or no health check. For a container that is not running but has a
// health check (the daemon then reports "unhealthy"), it is 1, so that a firing
// health alert resolves when the container stops; an abnormal stop is covered
// by container.crashed. A container without a health check has no value.
func containerHealthValue(state, status string) (float64, bool) {
	switch status {
	case "healthy", "unhealthy", "starting":
	default: // "none", ""
		return 0, false
	}
	if state != "running" {
		return 1, true
	}
	switch status {
	case "healthy":
		return 1, true
	case "unhealthy":
		return 0, true
	}
	return 0, false
}

// restartWindow is how far back container.restarts_recent counts.
const restartWindow = 10 * time.Minute

type restartPoint struct {
	at    time.Time
	count int
}

// restartHistory holds the restart counts of one container that
// container.restarts_recent needs: the first reading, then one point per
// change, pruned to the last point at or before the window start plus the
// points inside the window. It lives in memory only, so it starts over when
// the agent restarts, and it is dropped with the container's other state
// when the container leaves the list.
type restartHistory []restartPoint

// newRestartHistory starts the history of a container seen for the first
// time at now. A container created inside the window had no restarts at its
// creation, so its history starts at zero then: a fast crash loop may restart
// it before the first reading, and those restarts must count. A container
// created earlier (or with no creation time) starts empty, so its first
// reading becomes the base and restarts from before the agent saw it do not.
func newRestartHistory(now, created time.Time) restartHistory {
	if created.Unix() <= 0 || created.After(now) || now.Sub(created) > restartWindow {
		return nil
	}
	return restartHistory{{at: created, count: 0}}
}

// observe records the restart count read at now and returns the updated
// history and how many restarts happened in the last restartWindow: count
// minus the count at the window start, or at the first reading if that is
// later. A count lower than the last one (a reset) starts the history over.
func (h restartHistory) observe(now time.Time, count int) (restartHistory, int) {
	if n := len(h); n > 0 && count < h[n-1].count {
		h = nil
	}
	if n := len(h); n == 0 || h[n-1].count != count {
		h = append(h, restartPoint{at: now, count: count})
	}
	start := now.Add(-restartWindow)
	i := 0
	for i+1 < len(h) && !h[i+1].at.After(start) {
		i++
	}
	h = h[i:]
	return h, count - h[0].count
}
