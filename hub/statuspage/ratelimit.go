package statuspage

import (
	"net/netip"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// rateMaxKeys caps the keys the limiter tracks (D20), as auth.Limiter does
// for sign-ins. A client that arrives while the table is full is let
// through untracked: every public request is a cache hit or one indexed
// lookup, so failing open is cheap, while failing closed would turn a
// flood of fresh addresses into a 429 for every new visitor.
const rateMaxKeys = 10000

// rateFullSweepEvery spaces the extra sweeps a full table triggers: a
// sweep scans up to rateMaxKeys entries, and a flood of new clients must
// not run one per request.
const rateFullSweepEvery = time.Second

// rateLimiter is a fixed-window limiter: each key gets limit requests in
// the window that starts with its first request.
//
// Keys are client addresses (api.ClientIP, which honours
// OVP_TRUSTED_PROXIES through ovp-hub's realIP middleware). IPv6 clients
// are counted per /64, so rotating addresses inside one prefix shares one
// budget; see rateKey. Behind a reverse proxy or CDN without
// OVP_TRUSTED_PROXIES every visitor has the proxy's address and shares one
// budget.
type rateLimiter struct {
	clk    clock.Clock
	limit  int
	window time.Duration

	mu          sync.Mutex
	buckets     map[string]*rateBucket
	sweptAt     time.Time // last periodic sweep
	fullSweptAt time.Time // last extra sweep of a full table
}

type rateBucket struct {
	start time.Time
	n     int
}

func newRateLimiter(clk clock.Clock, limit int, window time.Duration) *rateLimiter {
	return &rateLimiter{clk: clk, limit: limit, window: window, buckets: map[string]*rateBucket{}}
}

// rateKey maps a client address to the key it is counted under (D20): an
// IPv4 address (IPv4-mapped IPv6 included) as itself, an IPv6 address as
// its /64 with any zone dropped. Anything that is not an address is used
// as is.
func rateKey(client string) string {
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

// allow records one request for key. When the key is over its limit it
// returns false and the time until its window ends.
func (l *rateLimiter) allow(key string) (bool, time.Duration) {
	key = rateKey(key)
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clk.Now()

	// Drop expired keys once per window. Together with rateMaxKeys this
	// bounds the map, and the scan costs at most rateMaxKeys steps a window
	// (plus one extra scan a second while the table is full, below).
	if now.Sub(l.sweptAt) >= l.window {
		l.sweep(now)
		l.sweptAt = now
	}

	b := l.buckets[key]
	if b == nil {
		// A full table may hold keys whose windows ended after the last
		// periodic sweep: sweep again, at most once per
		// rateFullSweepEvery, before failing open.
		if len(l.buckets) >= rateMaxKeys && now.Sub(l.fullSweptAt) >= rateFullSweepEvery {
			l.sweep(now)
			l.fullSweptAt = now
		}
		if len(l.buckets) >= rateMaxKeys {
			return true, 0 // full: let the client through untracked
		}
		b = &rateBucket{start: now}
		l.buckets[key] = b
	} else if now.Sub(b.start) >= l.window {
		*b = rateBucket{start: now}
	}
	if b.n >= l.limit {
		return false, b.start.Add(l.window).Sub(now)
	}
	b.n++
	return true, 0
}

// sweep drops every key whose window has ended. l.mu must be held.
func (l *rateLimiter) sweep(now time.Time) {
	for k, b := range l.buckets {
		if now.Sub(b.start) >= l.window {
			delete(l.buckets, k)
		}
	}
}
