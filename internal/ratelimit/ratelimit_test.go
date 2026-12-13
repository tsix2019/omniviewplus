package ratelimit

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

var t0 = time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)

func TestKey(t *testing.T) {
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
		if got := Key(tc.in); got != tc.want {
			t.Errorf("Key(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestWindowSlides: a key gets limit hits in any window-long span. A
// refused hit is not recorded, and the retry time is when the oldest hit
// leaves the window.
func TestWindowSlides(t *testing.T) {
	clk := clock.NewFake(t0)
	l := NewWindow(clk, 3, time.Minute)
	for i := 0; i < 3; i++ {
		if ok, _ := l.Allow("a"); !ok {
			t.Fatalf("hit %d refused", i+1)
		}
		clk.Advance(10 * time.Second)
	}
	// t0+30s: hits at 0, 10, 20.
	if ok, retry := l.Allow("a"); ok || retry != 30*time.Second {
		t.Fatalf("4th hit = %v, retry %v; want refused, 30s", ok, retry)
	}
	if ok, _ := l.Allow("b"); !ok {
		t.Fatal("key b was limited by key a")
	}
	clk.Advance(30*time.Second - time.Millisecond)
	if ok, _ := l.Allow("a"); ok {
		t.Fatal("allowed before the oldest hit left the window")
	}
	clk.Advance(time.Millisecond) // t0+60s: the hit at t0 leaves
	if ok, _ := l.Allow("a"); !ok {
		t.Fatal("refused after the oldest hit left the window")
	}
	if ok, retry := l.Allow("a"); ok || retry != 10*time.Second {
		t.Fatalf("hit after the slot was reused = %v, retry %v; want refused, 10s", ok, retry)
	}
}

// TestWindowKeysIPv6ByPrefix: every address of one /64 shares one budget
// (D20), so rotating addresses inside it neither escapes the limit nor adds
// keys.
func TestWindowKeysIPv6ByPrefix(t *testing.T) {
	l := NewWindow(clock.NewFake(t0), 10, time.Minute)
	allowed := 0
	for i := 0; i < 5000; i++ {
		if ok, _ := l.Allow(fmt.Sprintf("2001:db8:1:2:%x:%x::1", i>>16, i&0xffff)); ok {
			allowed++
		}
	}
	if allowed != 10 {
		t.Errorf("one /64 got %d hits through, want 10", allowed)
	}
	if n := len(l.tab.m); n != 1 {
		t.Errorf("one /64 holds %d keys, want 1", n)
	}
	if ok, _ := l.Allow("2001:db8:1:3::1"); !ok {
		t.Error("a different /64 was limited by its neighbour")
	}
	for i := 0; i < 10; i++ {
		l.Allow("198.51.100.1")
	}
	if ok, _ := l.Allow("198.51.100.1"); ok {
		t.Error("11th hit of an IPv4 client allowed")
	}
	if ok, _ := l.Allow("198.51.100.2"); !ok {
		t.Error("an IPv4 neighbour was limited")
	}
}

// TestWindowCapsKeys: many distinct clients in one window never make the
// limiter hold more than MaxKeys keys. Past the cap a new client is let
// through untracked (D20: fail open); tracked clients keep their limit.
func TestWindowCapsKeys(t *testing.T) {
	clk := clock.NewFake(t0)
	l := NewWindow(clk, 10, time.Minute)
	for i := 0; i < 10; i++ {
		l.Allow("198.51.100.1")
	}
	for i := 0; i < 3*MaxKeys; i++ {
		if ok, _ := l.Allow(fmt.Sprintf("2001:db8:%x:%x::1", i>>16, i&0xffff)); !ok {
			t.Fatalf("first hit of client %d refused", i)
		}
		if n := len(l.tab.m); n > MaxKeys {
			t.Fatalf("after %d clients the limiter holds %d keys, cap %d", i+1, n, MaxKeys)
		}
	}
	if n := len(l.tab.m); n != MaxKeys {
		t.Fatalf("limiter holds %d keys, want the cap %d", n, MaxKeys)
	}
	if ok, _ := l.Allow("198.51.100.1"); ok {
		t.Error("a tracked client escaped its limit because the table is full")
	}
	for i := 0; i < 50; i++ {
		if ok, _ := l.Allow("203.0.113.9"); !ok {
			t.Fatalf("untracked client refused on hit %d while the table is full", i+1)
		}
	}
	if _, tracked := l.tab.m["203.0.113.9"]; tracked {
		t.Error("an untracked client was recorded past the cap")
	}

	clk.Advance(time.Minute) // every hit leaves the window; the next call sweeps
	if ok, _ := l.Allow("203.0.113.9"); !ok {
		t.Fatal("first hit after the sweep refused")
	}
	if n := len(l.tab.m); n != 1 {
		t.Errorf("after the windows ended the limiter holds %d keys, want 1", n)
	}
}

// TestWindowSweepsWhenFullAtMostOncePerSecond: the periodic sweep runs once
// per window, so a full table can hold keys whose hits have all left the
// window. A new client then triggers an extra sweep, at most once a second,
// instead of a scan on every request (preflight C5).
func TestWindowSweepsWhenFullAtMostOncePerSecond(t *testing.T) {
	clk := clock.NewFake(t0)
	l := NewWindow(clk, 2, time.Minute)
	limited := func(client string) bool {
		t.Helper()
		l.Allow(client)
		l.Allow(client)
		ok, _ := l.Allow(client)
		return !ok
	}

	l.Allow("198.51.100.1") // t0: the periodic sweep runs and is next due at t0+60s
	clk.Advance(30 * time.Second)
	for i := 1; i < MaxKeys; i++ { // t0+30s: the table fills up
		l.Allow(fmt.Sprintf("2001:db8:%x:%x::1", i>>16, i&0xffff))
	}
	clk.Advance(30 * time.Second) // t0+60s: the periodic sweep drops the first key only
	l.Allow("198.51.100.2")
	if n := len(l.tab.m); n != MaxKeys {
		t.Fatalf("limiter holds %d keys, want the cap %d", n, MaxKeys)
	}

	clk.Advance(29*time.Second + 500*time.Millisecond) // t0+89.5s: nothing has left yet
	if limited("203.0.113.1") {
		t.Fatal("a new client was limited while the table was full of live keys")
	}
	clk.Advance(500 * time.Millisecond) // t0+90s: 9,999 keys are stale, last extra sweep 0.5s ago
	if limited("203.0.113.2") {
		t.Fatal("extra sweeps ran more than once a second")
	}
	clk.Advance(500 * time.Millisecond) // t0+90.5s: the extra sweep is due
	if !limited("203.0.113.3") {
		t.Fatal("a new client was let through untracked although stale keys filled the table")
	}
	if n := len(l.tab.m); n != 2 {
		t.Errorf("after the extra sweep the limiter holds %d keys, want 2", n)
	}
}

// TestWindowHoldsAtMostLimitHitsPerKey: a key that keeps hitting does not
// grow its record past limit entries.
func TestWindowHoldsAtMostLimitHitsPerKey(t *testing.T) {
	clk := clock.NewFake(t0)
	l := NewWindow(clk, 5, time.Minute)
	for i := 0; i < 10000; i++ {
		l.Allow("a")
		clk.Advance(time.Second)
		if n := len(l.tab.m["a"]); n > 5 {
			t.Fatalf("after %d hits the key holds %d entries, limit 5", i+1, n)
		}
	}
}

// TestWindowConcurrent: run with -race. Each key lets exactly limit hits
// through, whatever the interleaving.
func TestWindowConcurrent(t *testing.T) {
	const limit, keys, workers, perWorker = 10, 8, 32, 200
	l := NewWindow(clock.NewFake(t0), limit, time.Minute)
	var mu sync.Mutex
	allowed := map[string]int{}
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				client := fmt.Sprintf("2001:db8:%d::%x", (w+i)%keys, w*perWorker+i)
				ok, retry := l.Allow(client)
				if ok {
					mu.Lock()
					allowed[Key(client)]++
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
			t.Errorf("key %s let %d hits through, want %d", k, n, limit)
		}
	}
}
