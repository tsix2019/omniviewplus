// Package baseline derives the expected value of a series for one hour of the
// week from its own history (phase 5 spec, section 4).
package baseline

import (
	"context"
	"math"
	"sync"
)

const (
	HourMS        = int64(3_600_000)
	WeekMS        = 7 * 24 * HourMS
	Weeks         = 4 // how many past weeks are sampled
	MinSamples    = 6 // fewer samples: the series is not judged
	RelativeFloor = 0.05
	PercentFloor  = 2.0
)

// Baseline is the expected value of a series for one hour of the week.
type Baseline struct {
	Mean  float64
	Sigma float64 // effective: max(sample stddev, RelativeFloor*|Mean|, noise floor)
	N     int     // number of samples used
}

// Band returns Mean ∓ k*Sigma.
func (b Baseline) Band(k float64) (lo, hi float64) {
	return b.Mean - k*b.Sigma, b.Mean + k*b.Sigma
}

// SlotTimes returns the hour-bucket timestamps the baseline of nowMS is built
// from: the same hour of the same weekday in each of the past four weeks plus
// the hour before and after it, 12 in total, ascending. All in UTC.
func SlotTimes(nowMS int64) []int64 {
	h := nowMS - nowMS%HourMS
	out := make([]int64, 0, 3*Weeks)
	for w := int64(Weeks); w >= 1; w-- {
		for d := int64(-1); d <= 1; d++ {
			out = append(out, h-w*WeekMS+d*HourMS)
		}
	}
	return out
}

// Compute returns the baseline of values, which must be in ascending time
// order (sums are taken in that order). ok is false with fewer than
// MinSamples values. percent selects the noise floor of percentage metrics.
func Compute(values []float64, percent bool) (Baseline, bool) {
	n := len(values)
	if n < MinSamples {
		return Baseline{N: n}, false
	}
	var sum float64
	for _, v := range values {
		sum += v
	}
	mean := sum / float64(n)
	var ss float64
	for _, v := range values {
		d := v - mean
		ss += d * d
	}
	sigma := math.Sqrt(ss / float64(n-1)) // sample standard deviation
	if f := RelativeFloor * math.Abs(mean); f > sigma {
		sigma = f
	}
	if percent && sigma < PercentFloor {
		sigma = PercentFloor
	}
	return Baseline{Mean: mean, Sigma: sigma, N: n}, true
}

// Source supplies hourly averages; *store.Store implements it. Hours without
// data are absent from the result, which is in ascending time order.
type Source interface {
	HourlyAvgAt(ctx context.Context, deviceID int64, metric, label string, tss []int64) ([]float64, error)
}

type seriesKey struct {
	device        int64
	metric, label string
}

type entry struct {
	b  Baseline
	ok bool
}

// Cache computes each series' baseline once per hour and keeps it in memory.
// When the hour changes every entry is dropped, so its size is bounded by the
// number of series evaluated in the current hour. Safe for concurrent use;
// the source is queried without the lock held, so two callers missing the same
// entry at once may both query it (the results are identical).
type Cache struct {
	src     Source
	percent func(metric string) bool

	mu      sync.Mutex
	hour    int64
	entries map[seriesKey]entry
}

// NewCache returns an empty cache reading from src. percent reports whether a
// metric is a percentage (metrics.IsPercent); nil means none is.
func NewCache(src Source, percent func(metric string) bool) *Cache {
	if percent == nil {
		percent = func(string) bool { return false }
	}
	return &Cache{src: src, percent: percent, entries: map[seriesKey]entry{}}
}

// Get returns the baseline of the series for the hour containing nowMS.
// ok is false when the series has too little history; that result is cached
// for the rest of the hour too. Errors of the source are not cached.
//
// A nowMS in the hour just before the one cached (a caller racing the hour
// boundary) is answered from the source without touching the cache. An
// earlier one means the clock was set back: the cache starts over at that
// hour, as it does when the hour moves forward.
func (c *Cache) Get(ctx context.Context, deviceID int64, metric, label string, nowMS int64) (Baseline, bool, error) {
	hour := nowMS - nowMS%HourMS
	k := seriesKey{deviceID, metric, label}

	c.mu.Lock()
	if hour > c.hour || hour < c.hour-HourMS {
		c.hour, c.entries = hour, map[seriesKey]entry{}
	}
	if hour == c.hour {
		if e, hit := c.entries[k]; hit {
			c.mu.Unlock()
			return e.b, e.ok, nil
		}
	}
	c.mu.Unlock()

	values, err := c.src.HourlyAvgAt(ctx, deviceID, metric, label, SlotTimes(nowMS))
	if err != nil {
		return Baseline{}, false, err
	}
	b, ok := Compute(values, c.percent(metric))

	c.mu.Lock()
	if hour == c.hour {
		c.entries[k] = entry{b, ok}
	}
	c.mu.Unlock()
	return b, ok, nil
}

// Len returns the number of entries cached for the current hour.
func (c *Cache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}
