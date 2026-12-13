// Package ratelimit holds the per-client rate limiting that the hub's public
// endpoints share (D20, p4-01 preflight B4): the status page and OIDC use
// Fixed, phone pairing uses Window, and all of them follow the same rules:
//
//   - clients are keyed by address, IPv6 per /64 (Key);
//   - a limiter tracks at most MaxKeys clients and lets a new client through
//     untracked while its table is full, because failing closed would turn
//     a flood of fresh addresses into a refusal for every new visitor;
//   - expired clients are swept once per window, plus at most once per
//     fullSweepEvery while the table is full, never on every request.
//
// Those rules live once, in table; the two limiters differ only in what
// they keep per client.
package ratelimit

import (
	"fmt"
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

// table is the bounded per-client state both limiters keep, with the D20
// sweep, cap and fail-open rules. The limiter that owns it holds its mutex.
type table[S any] struct {
	m           map[string]S
	stale       func(s S, now time.Time) bool // the client can be forgotten
	window      time.Duration
	sweptAt     time.Time // last periodic sweep
	fullSweptAt time.Time // last extra sweep of a full table
}

func newTable[S any](window time.Duration, stale func(S, time.Time) bool) table[S] {
	return table[S]{m: map[string]S{}, stale: stale, window: window}
}

// lookup returns the state kept for key. tracked is false when key is a new
// client and the table is full: the caller lets the request through without
// recording it. A new client that fits gets the zero S; the caller stores
// its state in t.m.
func (t *table[S]) lookup(key string, now time.Time) (s S, tracked bool) {
	// Together with MaxKeys this bounds the map, and the scan costs at most
	// MaxKeys steps a window, plus one extra scan a second while the table
	// is full (below).
	if now.Sub(t.sweptAt) >= t.window {
		t.sweep(now)
		t.sweptAt = now
	}
	if s, ok := t.m[key]; ok {
		return s, true
	}
	// A full table may hold clients that went stale after the last periodic
	// sweep: sweep again, at most once per fullSweepEvery, before failing
	// open.
	if len(t.m) >= MaxKeys && now.Sub(t.fullSweptAt) >= fullSweepEvery {
		t.sweep(now)
		t.fullSweptAt = now
	}
	var zero S
	return zero, len(t.m) < MaxKeys
}

func (t *table[S]) sweep(now time.Time) {
	for k, s := range t.m {
		if t.stale(s, now) {
			delete(t.m, k)
		}
	}
}

func checkArgs(kind string, limit int, window time.Duration) {
	if limit < 1 || window <= 0 {
		panic(fmt.Sprintf("ratelimit: %s needs limit >= 1 and window > 0, got %d and %v", kind, limit, window))
	}
}

// Bucket is what Fixed keeps for one client.
type Bucket struct {
	start time.Time // start of the client's current window
	n     int       // requests allowed in it
}

// Fixed is a fixed-window limiter: each client gets limit requests in the
// window that starts with its first request.
type Fixed struct {
	clk    clock.Clock
	limit  int
	window time.Duration

	mu  sync.Mutex
	tab table[*Bucket]
}

// NewFixed returns a fixed-window limiter. It panics unless limit >= 1 and
// window > 0.
func NewFixed(clk clock.Clock, limit int, window time.Duration) *Fixed {
	checkArgs("NewFixed", limit, window)
	return &Fixed{clk: clk, limit: limit, window: window,
		tab: newTable(window, func(b *Bucket, now time.Time) bool { return now.Sub(b.start) >= window })}
}

// Allow records one request for client. When the client is over its limit
// it returns false and the time until its window ends.
func (l *Fixed) Allow(client string) (bool, time.Duration) {
	key := Key(client)
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clk.Now()
	b, tracked := l.tab.lookup(key, now)
	switch {
	case !tracked:
		return true, 0 // full: let the client through untracked
	case b == nil:
		b = &Bucket{start: now}
		l.tab.m[key] = b
	case now.Sub(b.start) >= l.window:
		*b = Bucket{start: now}
	}
	if b.n >= l.limit {
		return false, b.start.Add(l.window).Sub(now)
	}
	b.n++
	return true, 0
}

// Buckets returns the live table of tracked clients, keyed by Key. It is
// for white-box tests that check the key cap: do not modify it, and do not
// read it while Allow may run. The map stays the same for the limiter's
// life.
func (l *Fixed) Buckets() map[string]*Bucket {
	return l.tab.m
}

// Window is a sliding-window limiter: a client gets at most limit hits in
// any span of one window.
type Window struct {
	clk    clock.Clock
	limit  int
	window time.Duration

	mu  sync.Mutex
	tab table[[]time.Time] // hits per client, oldest first, at most limit
}

// NewWindow returns a sliding-window limiter. It panics unless limit >= 1
// and window > 0.
func NewWindow(clk clock.Clock, limit int, window time.Duration) *Window {
	checkArgs("NewWindow", limit, window)
	return &Window{clk: clk, limit: limit, window: window,
		tab: newTable(window, func(hits []time.Time, now time.Time) bool {
			return len(hits) == 0 || now.Sub(hits[len(hits)-1]) >= window
		})}
}

// Allow records a hit for client. When the client already has limit hits in
// the window it refuses without recording the hit, and returns how long
// until the oldest one leaves the window.
func (l *Window) Allow(client string) (bool, time.Duration) {
	key := Key(client)
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clk.Now()
	hits, tracked := l.tab.lookup(key, now)
	if !tracked {
		return true, 0 // full: let the client through untracked
	}
	hits = l.live(hits, now)
	if len(hits) >= l.limit {
		l.tab.m[key] = hits
		return false, hits[0].Add(l.window).Sub(now)
	}
	l.tab.m[key] = append(hits, now)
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
