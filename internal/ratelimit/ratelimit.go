// Package ratelimit holds the per-client rate limiting rules that the hub's
// public endpoints share (D20, p4-01 preflight B4):
//
//   - clients are keyed by address, IPv6 per /64 (Key);
//   - a limiter tracks at most MaxKeys clients and lets a new client through
//     untracked while its table is full, because failing closed would turn
//     a flood of fresh addresses into a refusal for every new visitor;
//   - expired clients are swept once per window, plus at most once per
//     fullSweepEvery while the table is full, never on every request.
package ratelimit

import (
	"net/netip"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// MaxKeys caps the clients one limiter tracks (D20).
const MaxKeys = 10000

// fullSweepEvery spaces the extra sweeps a full table triggers: a sweep
// scans up to MaxKeys entries, and a flood of new clients must not run one
// per request (p4-01 preflight C5).
const fullSweepEvery = time.Second

// Key maps a client address to the key it is counted under (D20): an IPv4
// address (IPv4-mapped IPv6 included) as itself, an IPv6 address as its /64
// with any zone dropped, so rotating addresses inside one prefix share one
// budget. Anything that is not an address is used as is.
func Key(client string) string {
	a, err := netip.ParseAddr(client)
	if err != nil {
		return client
	}
	a = a.Unmap()
	if a.Is4() {
		return a.String()
	}
	p, err := a.WithZone("").Prefix(64)
	if err != nil {
		return client
	}
	return p.String()
}

// Window is a sliding-window limiter: a client gets at most limit hits in
// any span of one window. Clients are keyed with Key.
type Window struct {
	clk    clock.Clock
	limit  int
	window time.Duration

	mu          sync.Mutex
	hits        map[string][]time.Time // oldest first, at most limit entries
	sweptAt     time.Time              // last periodic sweep
	fullSweptAt time.Time              // last extra sweep of a full table
}

// NewWindow returns a limiter that allows limit (at least 1) hits per client
// in any sliding window.
func NewWindow(clk clock.Clock, limit int, window time.Duration) *Window {
	return &Window{clk: clk, limit: limit, window: window, hits: map[string][]time.Time{}}
}

// Allow records a hit for client. When the client already has limit hits in
// the window it refuses without recording the hit, and returns how long
// until the oldest one leaves the window.
func (l *Window) Allow(client string) (bool, time.Duration) {
	key := Key(client)
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clk.Now()

	// Together with MaxKeys this bounds the map, and the scan costs at most
	// MaxKeys steps a window, plus one extra scan a second while the table
	// is full (below).
	if now.Sub(l.sweptAt) >= l.window {
		l.sweep(now)
		l.sweptAt = now
	}

	hits := l.live(l.hits[key], now)
	if len(hits) == 0 {
		delete(l.hits, key)
		// A full table may hold clients whose hits all left the window after
		// the last periodic sweep: sweep again, at most once per
		// fullSweepEvery, before failing open.
		if len(l.hits) >= MaxKeys && now.Sub(l.fullSweptAt) >= fullSweepEvery {
			l.sweep(now)
			l.fullSweptAt = now
		}
		if len(l.hits) >= MaxKeys {
			return true, 0 // full: let the client through untracked
		}
	}
	if len(hits) >= l.limit {
		l.hits[key] = hits
		return false, hits[0].Add(l.window).Sub(now)
	}
	l.hits[key] = append(hits, now)
	return true, 0
}

// live drops the hits that have left the window, in place, and returns the
// rest. l.mu must be held.
func (l *Window) live(hits []time.Time, now time.Time) []time.Time {
	i := 0
	for i < len(hits) && now.Sub(hits[i]) >= l.window {
		i++
	}
	if i == 0 {
		return hits
	}
	n := copy(hits, hits[i:])
	return hits[:n]
}

// sweep drops every client whose newest hit has left the window. l.mu must
// be held.
func (l *Window) sweep(now time.Time) {
	for k, hits := range l.hits {
		if len(hits) == 0 || now.Sub(hits[len(hits)-1]) >= l.window {
			delete(l.hits, k)
		}
	}
}
