package statuspage

import (
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/ratelimit"
)

// rateMaxKeys caps the keys the limiter tracks (D20), as auth.Limiter does
// for sign-ins. A client that arrives while the table is full is let
// through untracked: every public request is a cache hit or one indexed
// lookup, so failing open is cheap, while failing closed would turn a
// flood of fresh addresses into a 429 for every new visitor. The cap and
// the sweep rules live in internal/ratelimit.
const rateMaxKeys = ratelimit.MaxKeys

// rateLimiter is a fixed-window limiter: each key gets limit requests in
// the window that starts with its first request. It is ratelimit.Fixed
// (D20, p4-01 preflight B4).
//
// Keys are client addresses (api.ClientIP, which honours
// OVP_TRUSTED_PROXIES through ovp-hub's realIP middleware). IPv6 clients
// are counted per /64, so rotating addresses inside one prefix shares one
// budget; see rateKey. Behind a reverse proxy or CDN without
// OVP_TRUSTED_PROXIES every visitor has the proxy's address and shares one
// budget.
type rateLimiter struct {
	f       *ratelimit.Fixed
	buckets map[string]*ratelimit.Bucket // f's live table, for the tests
}

func newRateLimiter(clk clock.Clock, limit int, window time.Duration) *rateLimiter {
	f := ratelimit.NewFixed(clk, limit, window)
	return &rateLimiter{f: f, buckets: f.Buckets()}
}

// rateKey maps a client address to the key it is counted under (D20): an
// IPv4 address (IPv4-mapped IPv6 included) as itself, an IPv6 address as
// its /64 with any zone dropped. Anything that is not an address is used
// as is.
func rateKey(client string) string {
	return ratelimit.Key(client)
}

// allow records one request for key. When the key is over its limit it
// returns false and the time until its window ends.
func (l *rateLimiter) allow(key string) (bool, time.Duration) {
	return l.f.Allow(key)
}
