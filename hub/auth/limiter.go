package auth

import (
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

const (
	// LoginMaxFailures failures within LoginWindow lock a key for LoginLockout.
	LoginMaxFailures = 5
	LoginWindow      = 15 * time.Minute
	LoginLockout     = 15 * time.Minute

	limiterMaxKeys = 10000
	// limiterPruneEvery bounds how often a full prune scan may run.
	limiterPruneEvery = time.Minute
)

// Limiter counts failed logins per key (an IP address or a user name) in memory.
type Limiter struct {
	clk clock.Clock
	mu  sync.Mutex
	m   map[string]*limiterEntry

	lastPrune time.Time
}

type limiterEntry struct {
	fails       []time.Time
	lockedUntil time.Time
}

// NewLimiter returns an empty Limiter that reads time from clk.
func NewLimiter(clk clock.Clock) *Limiter {
	return &Limiter{clk: clk, m: map[string]*limiterEntry{}}
}

// Locked reports whether key is locked and, if so, until when.
func (l *Limiter) Locked(key string) (until time.Time, locked bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.m[key]
	if e == nil || !l.clk.Now().Before(e.lockedUntil) {
		return time.Time{}, false
	}
	return e.lockedUntil, true
}

// Fail records one failure. It returns true when this failure is the one that locks the key.
func (l *Limiter) Fail(key string) (lockedNow bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clk.Now()
	if len(l.m) >= limiterMaxKeys && now.Sub(l.lastPrune) >= limiterPruneEvery {
		l.prune(now)
		l.lastPrune = now
	}
	e := l.m[key]
	if e == nil {
		e = &limiterEntry{}
		l.m[key] = e
	}
	if now.Before(e.lockedUntil) {
		return false
	}
	kept := e.fails[:0]
	for _, t := range e.fails {
		if now.Sub(t) < LoginWindow {
			kept = append(kept, t)
		}
	}
	e.fails = append(kept, now)
	if len(e.fails) >= LoginMaxFailures {
		e.fails = nil
		e.lockedUntil = now.Add(LoginLockout)
		return true
	}
	return false
}

// Reset forgets the failures of key (after a successful login).
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.m, key)
}

// prune drops entries that no longer influence any decision. Caller holds mu.
func (l *Limiter) prune(now time.Time) {
	for k, e := range l.m {
		if now.Before(e.lockedUntil) {
			continue
		}
		if n := len(e.fails); n > 0 && now.Sub(e.fails[n-1]) < LoginWindow {
			continue
		}
		delete(l.m, k)
	}
}
