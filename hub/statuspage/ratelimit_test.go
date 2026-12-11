package statuspage

import (
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

func TestRateLimiter(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	l := newRateLimiter(clk, 3, time.Minute)

	for i := 1; i <= 3; i++ {
		if ok, _ := l.allow("a"); !ok {
			t.Fatalf("request %d of 3 was rejected", i)
		}
	}
	clk.Advance(20 * time.Second)
	ok, retry := l.allow("a")
	if ok || retry != 40*time.Second {
		t.Fatalf("4th request: ok = %v, retry = %v; want rejected with 40s left", ok, retry)
	}
	// Another key has its own budget.
	if ok, _ := l.allow("b"); !ok {
		t.Fatalf("key b was rejected because of key a")
	}

	clk.Advance(39 * time.Second)
	if ok, _ := l.allow("a"); ok {
		t.Fatalf("request allowed one second before the window ended")
	}
	clk.Advance(1 * time.Second)
	if ok, _ := l.allow("a"); !ok {
		t.Fatalf("request rejected after the window ended")
	}
}

func TestRateLimiterForgetsExpiredKeys(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	l := newRateLimiter(clk, 60, time.Minute)
	for i := 0; i < 1000; i++ {
		l.allow(fmt.Sprintf("198.51.100.%d", i))
	}
	clk.Advance(61 * time.Second)
	l.allow("fresh")
	if n := len(l.buckets); n != 1 {
		t.Fatalf("limiter holds %d keys after their windows ended, want 1", n)
	}
}

func TestRateKey(t *testing.T) {
	cases := []struct{ in, want string }{
		{"198.51.100.7", "198.51.100.7"},
		{"::ffff:198.51.100.7", "198.51.100.7"}, // IPv4-mapped is the IPv4 client
		{"2001:db8:1:2:aaaa:bbbb:cccc:dddd", "2001:db8:1:2::/64"},
		{"2001:0DB8:0001:0002::1", "2001:db8:1:2::/64"},
		{"2001:db8:1:3::1", "2001:db8:1:3::/64"},
		{"fe80::1%eth0", "fe80::/64"},
		{"::1", "::/64"},
		{"client-7", "client-7"}, // not an address: used as is
		{"", ""},
	}
	for _, tc := range cases {
		if got := rateKey(tc.in); got != tc.want {
			t.Errorf("rateKey(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestRateLimiterKeysIPv6ByPrefix: every address of one /64 shares one
// budget (D20), so rotating addresses inside it neither escapes the limit
// nor adds keys.
func TestRateLimiterKeysIPv6ByPrefix(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	l := newRateLimiter(clk, 60, time.Minute)
	allowed := 0
	for i := 0; i < 200000; i++ {
		addr := fmt.Sprintf("2001:db8:1:2:%x:%x::1", i>>16, i&0xffff)
		if ok, _ := l.allow(addr); ok {
			allowed++
		}
	}
	if allowed != 60 {
		t.Errorf("one /64 got %d requests through, want 60", allowed)
	}
	if n := len(l.buckets); n != 1 {
		t.Errorf("one /64 holds %d keys, want 1", n)
	}
	// The neighbouring /64 is another client.
	if ok, _ := l.allow("2001:db8:1:3::1"); !ok {
		t.Errorf("a different /64 was limited by its neighbour")
	}
	// IPv4 is still keyed per address.
	for i := 0; i < 60; i++ {
		l.allow("198.51.100.1")
	}
	if ok, _ := l.allow("198.51.100.1"); ok {
		t.Errorf("61st request of an IPv4 client allowed")
	}
	if ok, _ := l.allow("198.51.100.2"); !ok {
		t.Errorf("an IPv4 neighbour was limited")
	}
}

// TestRateLimiterCapsKeys: 200,000 clients in distinct /64s within one
// window never make the limiter hold more than rateMaxKeys keys. Clients
// beyond the cap are let through untracked; clients already tracked keep
// their limit, and space frees up once the windows end.
func TestRateLimiterCapsKeys(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	l := newRateLimiter(clk, 60, time.Minute)

	// A tracked client uses up its budget first.
	for i := 0; i < 60; i++ {
		l.allow("198.51.100.1")
	}

	rejected := 0
	for i := 0; i < 200000; i++ {
		addr := fmt.Sprintf("2001:db8:%x:%x::1", i>>16, i&0xffff)
		if ok, _ := l.allow(addr); !ok {
			rejected++
		}
		if n := len(l.buckets); n > rateMaxKeys {
			t.Fatalf("after %d clients the limiter holds %d keys, cap %d", i+1, n, rateMaxKeys)
		}
	}
	if rejected != 0 {
		t.Errorf("%d first requests were rejected", rejected)
	}
	if n := len(l.buckets); n != rateMaxKeys {
		t.Errorf("limiter holds %d keys, want the cap %d", n, rateMaxKeys)
	}

	// Full table: the tracked client is still limited ...
	if ok, _ := l.allow("198.51.100.1"); ok {
		t.Errorf("a tracked client escaped its limit because the table is full")
	}
	// ... and an untracked one is let through without being recorded.
	for i := 0; i < 100; i++ {
		if ok, _ := l.allow("203.0.113.9"); !ok {
			t.Fatalf("untracked client rejected on request %d while the table is full", i+1)
		}
	}
	if _, tracked := l.buckets["203.0.113.9"]; tracked {
		t.Errorf("an untracked client was recorded past the cap")
	}

	// Once the windows end, the next request sweeps and new clients are
	// tracked again.
	clk.Advance(time.Minute)
	if ok, _ := l.allow("203.0.113.9"); !ok {
		t.Fatalf("first request after the sweep rejected")
	}
	if n := len(l.buckets); n != 1 {
		t.Errorf("after the windows ended the limiter holds %d keys, want 1", n)
	}
	for i := 0; i < 59; i++ {
		l.allow("203.0.113.9")
	}
	if ok, _ := l.allow("203.0.113.9"); ok {
		t.Errorf("client not limited once the table had room again")
	}
}

// TestRateLimiterSweepsWhenFull: the periodic sweep runs once per window,
// so a full table can hold keys whose windows have already ended. A new
// client then triggers an extra sweep, at most once a second, before it
// is let through untracked.
func TestRateLimiterSweepsWhenFull(t *testing.T) {
	t0 := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	clk := clock.NewFake(t0)
	l := newRateLimiter(clk, 60, time.Minute)
	limited := func(client string) bool {
		t.Helper()
		for i := 0; i < 60; i++ {
			l.allow(client)
		}
		ok, _ := l.allow(client)
		return !ok
	}

	l.allow("198.51.100.1") // t0: the periodic sweep runs and is next due at t0+60s
	clk.Advance(30 * time.Second)
	for i := 1; i < rateMaxKeys; i++ { // t0+30s: the table fills up
		l.allow(fmt.Sprintf("2001:db8:%x:%x::1", i>>16, i&0xffff))
	}
	clk.Advance(30 * time.Second) // t0+60s: the periodic sweep drops the first key only
	l.allow("198.51.100.2")
	if n := len(l.buckets); n != rateMaxKeys {
		t.Fatalf("limiter holds %d keys, want the cap %d", n, rateMaxKeys)
	}

	// t0+89.5s: nothing has expired yet; the extra sweep finds nothing.
	clk.Advance(29*time.Second + 500*time.Millisecond)
	if limited("203.0.113.1") {
		t.Fatalf("a new client was limited while the table was full of live keys")
	}
	// t0+90s: 9,999 windows have ended, but the last extra sweep was only
	// half a second ago.
	clk.Advance(500 * time.Millisecond)
	if limited("203.0.113.2") {
		t.Fatalf("extra sweeps ran more than once a second")
	}
	// t0+90.5s: the extra sweep is due and frees the expired keys, so the
	// new client is tracked and limited.
	clk.Advance(500 * time.Millisecond)
	if !limited("203.0.113.3") {
		t.Fatalf("a new client was let through untracked although expired keys filled the table")
	}
	if n := len(l.buckets); n != 2 {
		t.Errorf("after the extra sweep the limiter holds %d keys, want 2", n)
	}
}

// TestRateLimiterConcurrent: the limiter is shared by every public request;
// run with -race. Each key lets exactly limit requests through.
func TestRateLimiterConcurrent(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	const limit, keys, workers, perWorker = 60, 8, 32, 200
	l := newRateLimiter(clk, limit, time.Minute)

	var mu sync.Mutex
	allowed := map[string]int{}
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				key := fmt.Sprintf("2001:db8:%d::%x", (w+i)%keys, w*perWorker+i)
				if ok, retry := l.allow(key); ok {
					mu.Lock()
					allowed[rateKey(key)]++
					mu.Unlock()
				} else if retry <= 0 || retry > time.Minute {
					t.Errorf("retry = %v", retry)
				}
			}
		}(w)
	}
	wg.Wait()
	if len(allowed) != keys {
		t.Fatalf("allowed keys = %v", allowed)
	}
	for k, n := range allowed {
		if n != limit {
			t.Errorf("key %s let %d requests through, want %d", k, n, limit)
		}
	}
}

// TestRateLimiterKeysOnAPIClientIP: the public handlers key the limiter
// on api.ClientIP, the address the login lockout uses. ovp-hub's realIP
// middleware has already rewritten RemoteAddr for OVP_TRUSTED_PROXIES, so
// a forwarded header from an untrusted peer changes nothing here.
func TestRateLimiterKeysOnAPIClientIP(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	l := newRateLimiter(clk, 2, time.Minute)
	req := func(remote, xff string) *http.Request {
		r, _ := http.NewRequest(http.MethodGet, "/api/v1/public/status/main", nil)
		r.RemoteAddr = remote
		if xff != "" {
			r.Header.Set("X-Forwarded-For", xff)
		}
		return r
	}
	for i, r := range []*http.Request{
		req("[2001:db8:5:6::1]:40000", ""),
		req("[2001:db8:5:6::2]:40001", "192.0.2.77"),
		req("[2001:db8:5:6:ffff::9]:40002", "192.0.2.78"),
	} {
		ok, _ := l.allow(api.ClientIP(r))
		if want := i < 2; ok != want {
			t.Errorf("request %d: ok = %v, want %v", i+1, ok, want)
		}
	}
	if ok, _ := l.allow(api.ClientIP(req("192.0.2.77:1", ""))); !ok {
		t.Errorf("the spoofed X-Forwarded-For address was charged")
	}
}
