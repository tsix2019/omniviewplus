package collector

import "time"

// counter remembers the previous value of a monotonically increasing counter.
type counter struct {
	prev uint64
	seen bool
}

// delta returns cur minus the previous value. ok is false for the first
// observation and when the counter went backwards (reset or wrap).
func (c *counter) delta(cur uint64) (d uint64, ok bool) {
	prev, seen := c.prev, c.seen
	c.prev, c.seen = cur, true
	if !seen || cur < prev {
		return 0, false
	}
	return cur - prev, true
}

// perSecond converts a delta over elapsed into a per-second rate.
func perSecond(delta uint64, elapsed time.Duration) (float64, bool) {
	if elapsed <= 0 {
		return 0, false
	}
	return float64(delta) / elapsed.Seconds(), true
}

func clampPct(v float64) float64 {
	switch {
	case v < 0:
		return 0
	case v > 100:
		return 100
	default:
		return v
	}
}
