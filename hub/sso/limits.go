package sso

import (
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/ratelimit"
)

const (
	// flowRateLimit requests to /start and /callback together per client
	// key and flowRateWindow. A sign-in costs two; the limit bounds what
	// an anonymous client can make the hub do (a provider round trip, an
	// audit row) without getting in the way of people signing in.
	flowRateLimit  = 60
	flowRateWindow = time.Minute
	// maxUsedFlows caps the flows remembered as used. Each record lives
	// until its cookie would have expired (flowTTL).
	maxUsedFlows = 50000

	// anonLogEvery spaces the log lines about callbacks that carry no
	// usable flow cookie: anyone can send those, so they are logged, not
	// audited (A5-2), and not one line per request.
	anonLogEvery = time.Minute
)

// rateLimiter is a fixed-window limiter keyed by client address. It is
// ratelimit.Fixed, the one the status page uses too: IPv6 clients are
// counted per /64, at most ratelimit.MaxKeys clients are tracked and a new
// client is let through untracked while the table is full (D20).
type rateLimiter struct {
	f *ratelimit.Fixed
}

func newRateLimiter(clk clock.Clock, limit int, window time.Duration) *rateLimiter {
	return &rateLimiter{f: ratelimit.NewFixed(clk, limit, window)}
}

// allow records one request for client. Over the limit it returns false and
// the time until the client's window ends.
func (l *rateLimiter) allow(client string) (bool, time.Duration) {
	return l.f.Allow(client)
}

// usedFlows makes each flow cookie single-use on the server as well: the
// callback clears the cookie in the browser, and this remembers the flows
// already consumed until their cookies expire, so a copied cookie cannot be
// played again.
type usedFlows struct {
	mu      sync.Mutex
	exps    map[string]int64 // state -> ExpMS
	sweptMS int64            // last sweep of a full table
}

type consumeResult int

const (
	flowFresh consumeResult = iota
	flowReplayed
	flowLedgerFull
)

// consume marks the flow with this state as used. It fails closed when the
// table is full of unexpired flows: a sign-in then has to start again
// later, which is better than accepting a replay.
func (u *usedFlows) consume(state string, expMS, nowMS int64) consumeResult {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.exps == nil {
		u.exps = map[string]int64{}
	}
	if exp, ok := u.exps[state]; ok && exp > nowMS {
		return flowReplayed
	}
	if len(u.exps) >= maxUsedFlows && nowMS-u.sweptMS >= 1000 {
		u.sweptMS = nowMS
		for k, exp := range u.exps {
			if exp <= nowMS {
				delete(u.exps, k)
			}
		}
	}
	if len(u.exps) >= maxUsedFlows {
		return flowLedgerFull
	}
	u.exps[state] = expMS
	return flowFresh
}

// logThrottle lets one log line through per interval and counts the rest.
type logThrottle struct {
	mu      sync.Mutex
	next    time.Time
	dropped int
}

// allow reports whether to log now and how many lines were dropped since
// the last one.
func (t *logThrottle) allow(now time.Time, every time.Duration) (bool, int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if now.Before(t.next) {
		t.dropped++
		return false, 0
	}
	n := t.dropped
	t.dropped = 0
	t.next = now.Add(every)
	return true, n
}
