package relay

import (
	"math"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// MaxLimiterKeys caps the buckets one Limiter holds (D20, p4-01 preflight
// B4). Unlike the hub's public-endpoint limiters, a full table fails
// closed: a key that arrives while it is full is refused, so a flood of
// distinct tokens or addresses can neither grow memory without bound nor
// slip past the limits.
const MaxLimiterKeys = 10000

// limiterFullSweepEvery spaces the extra sweeps a full table triggers: a
// sweep scans every bucket, and a flood of new keys must not run one per
// event.
const limiterFullSweepEvery = time.Second

// Limiter is an in-memory token bucket per key.
type Limiter struct {
	clk       clock.Clock
	capacity  float64
	perSecond float64
	maxKeys   int

	mu          sync.Mutex
	buckets     map[string]*bucket
	lastSweep   time.Time // last periodic sweep
	lastFullSwp time.Time // last extra sweep of a full table
}

type bucket struct {
	tokens float64
	at     time.Time
}

// NewLimiter allows perMinute events per key, in bursts of up to perMinute.
func NewLimiter(clk clock.Clock, perMinute int) *Limiter {
	return &Limiter{
		clk:       clk,
		capacity:  float64(perMinute),
		perSecond: float64(perMinute) / 60,
		maxKeys:   MaxLimiterKeys,
		buckets:   map[string]*bucket{},
		lastSweep: clk.Now(),
	}
}

// Allow takes one token from the key's bucket and reports whether there was
// one. A new key is refused while the table holds MaxLimiterKeys buckets.
func (l *Limiter) Allow(key string) bool {
	now := l.clk.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.lastSweep) >= time.Minute {
		l.sweep(now)
		l.lastSweep = now
	}
	b, ok := l.buckets[key]
	if !ok {
		// A full table may hold buckets that refilled after the last
		// periodic sweep: sweep again, at most once per
		// limiterFullSweepEvery, before refusing.
		if len(l.buckets) >= l.maxKeys && now.Sub(l.lastFullSwp) >= limiterFullSweepEvery {
			l.sweep(now)
			l.lastFullSwp = now
		}
		if len(l.buckets) >= l.maxKeys {
			return false
		}
		b = &bucket{tokens: l.capacity, at: now}
		l.buckets[key] = b
	}
	level := l.level(b, now)
	if level < 1 {
		return false // a refused event costs nothing and leaves the bucket as it was
	}
	b.tokens, b.at = level-1, now
	return true
}

func (l *Limiter) level(b *bucket, now time.Time) float64 {
	return math.Min(l.capacity, b.tokens+now.Sub(b.at).Seconds()*l.perSecond)
}

// sweep drops the buckets that have refilled: they act like new ones.
// l.mu must be held.
func (l *Limiter) sweep(now time.Time) {
	for k, b := range l.buckets {
		if l.level(b, now) >= l.capacity {
			delete(l.buckets, k)
		}
	}
}

// Len returns the number of buckets held.
func (l *Limiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.buckets)
}
