package ratelimit

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// TestFixedWindow: a client gets limit requests in the window that starts
// with its first request; the retry time is when that window ends.
func TestFixedWindow(t *testing.T) {
	clk := clock.NewFake(t0)
	l := NewFixed(clk, 3, time.Minute)
	for i := 1; i <= 3; i++ {
		if ok, _ := l.Allow("a"); !ok {
			t.Fatalf("request %d of 3 was refused", i)
		}
	}
	clk.Advance(20 * time.Second)
	if ok, retry := l.Allow("a"); ok || retry != 40*time.Second {
		t.Fatalf("4th request = %v, retry %v; want refused, 40s", ok, retry)
	}
	if ok, _ := l.Allow("b"); !ok {
		t.Fatal("key b was limited by key a")
	}
	clk.Advance(39 * time.Second)
	if ok, retry := l.Allow("a"); ok || retry != time.Second {
		t.Fatalf("request 1s before the window ends = %v, retry %v; want refused, 1s", ok, retry)
	}
	clk.Advance(time.Second) // t0+60s: a new window starts with this request
	for i := 1; i <= 3; i++ {
		if ok, _ := l.Allow("a"); !ok {
			t.Fatalf("request %d of the new window was refused", i)
		}
	}
	if ok, retry := l.Allow("a"); ok || retry != time.Minute {
		t.Fatalf("4th request of the new window = %v, retry %v; want refused, 60s", ok, retry)
	}
}

// TestFixedKeysIPv6ByPrefix: one /64 is one client (D20).
func TestFixedKeysIPv6ByPrefix(t *testing.T) {
	l := NewFixed(clock.NewFake(t0), 60, time.Minute)
	allowed := 0
	for i := 0; i < 5000; i++ {
		if ok, _ := l.Allow(fmt.Sprintf("2001:db8:1:2:%x:%x::1", i>>16, i&0xffff)); ok {
			allowed++
		}
	}
	if allowed != 60 {
		t.Errorf("one /64 got %d requests through, want 60", allowed)
	}
	if n := len(l.Buckets()); n != 1 {
		t.Errorf("one /64 holds %d keys, want 1", n)
	}
	if ok, _ := l.Allow("2001:db8:1:3::1"); !ok {
		t.Error("a different /64 was limited by its neighbour")
	}
}

// TestFixedForgetsExpiredKeys: the periodic sweep drops clients whose
// windows ended.
func TestFixedForgetsExpiredKeys(t *testing.T) {
	clk := clock.NewFake(t0)
	l := NewFixed(clk, 60, time.Minute)
	for i := 0; i < 1000; i++ {
		l.Allow(fmt.Sprintf("198.51.100.%d", i))
	}
	clk.Advance(61 * time.Second)
	l.Allow("fresh")
	if n := len(l.Buckets()); n != 1 {
		t.Fatalf("limiter holds %d keys after their windows ended, want 1", n)
	}
}

// TestFixedCapsKeys: past MaxKeys a new client is let through untracked;
// tracked clients keep their limit; space frees up when windows end.
func TestFixedCapsKeys(t *testing.T) {
	clk := clock.NewFake(t0)
	l := NewFixed(clk, 60, time.Minute)
	for i := 0; i < 60; i++ {
		l.Allow("198.51.100.1")
	}
	for i := 0; i < 3*MaxKeys; i++ {
		if ok, _ := l.Allow(fmt.Sprintf("2001:db8:%x:%x::1", i>>16, i&0xffff)); !ok {
			t.Fatalf("first request of client %d refused", i)
		}
		if n := len(l.Buckets()); n > MaxKeys {
			t.Fatalf("after %d clients the limiter holds %d keys, cap %d", i+1, n, MaxKeys)
		}
	}
	if ok, _ := l.Allow("198.51.100.1"); ok {
		t.Error("a tracked client escaped its limit because the table is full")
	}
	for i := 0; i < 100; i++ {
		if ok, _ := l.Allow("203.0.113.9"); !ok {
			t.Fatalf("untracked client refused on request %d while the table is full", i+1)
		}
	}
	if _, tracked := l.Buckets()["203.0.113.9"]; tracked {
		t.Error("an untracked client was recorded past the cap")
	}
	clk.Advance(time.Minute)
	if ok, _ := l.Allow("203.0.113.9"); !ok {
		t.Fatal("first request after the sweep refused")
	}
	if n := len(l.Buckets()); n != 1 {
		t.Errorf("after the windows ended the limiter holds %d keys, want 1", n)
	}
}

// TestFixedSweepsWhenFullAtMostOncePerSecond: the same extra-sweep rule as
// Window (C5), shared code.
func TestFixedSweepsWhenFullAtMostOncePerSecond(t *testing.T) {
	clk := clock.NewFake(t0)
	l := NewFixed(clk, 2, time.Minute)
	limited := func(client string) bool {
		t.Helper()
		l.Allow(client)
		l.Allow(client)
		ok, _ := l.Allow(client)
		return !ok
	}
	l.Allow("198.51.100.1")
	clk.Advance(30 * time.Second)
	for i := 1; i < MaxKeys; i++ {
		l.Allow(fmt.Sprintf("2001:db8:%x:%x::1", i>>16, i&0xffff))
	}
	clk.Advance(30 * time.Second)
	l.Allow("198.51.100.2")
	if n := len(l.Buckets()); n != MaxKeys {
		t.Fatalf("limiter holds %d keys, want the cap %d", n, MaxKeys)
	}
	clk.Advance(29*time.Second + 500*time.Millisecond)
	if limited("203.0.113.1") {
		t.Fatal("a new client was limited while the table was full of live keys")
	}
	clk.Advance(500 * time.Millisecond)
	if limited("203.0.113.2") {
		t.Fatal("extra sweeps ran more than once a second")
	}
	clk.Advance(500 * time.Millisecond)
	if !limited("203.0.113.3") {
		t.Fatal("a new client was let through untracked although stale keys filled the table")
	}
	if n := len(l.Buckets()); n != 2 {
		t.Errorf("after the extra sweep the limiter holds %d keys, want 2", n)
	}
}

// TestFixedConcurrent: run with -race. Each key lets exactly limit requests
// through.
func TestFixedConcurrent(t *testing.T) {
	const limit, keys, workers, perWorker = 60, 8, 32, 200
	l := NewFixed(clock.NewFake(t0), limit, time.Minute)
	var mu sync.Mutex
	allowed := map[string]int{}
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				client := fmt.Sprintf("2001:db8:%d::%x", (w+i)%keys, w*perWorker+i)
				if ok, retry := l.Allow(client); ok {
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
			t.Errorf("key %s let %d requests through, want %d", k, n, limit)
		}
	}
}

// TestConstructorsRefuseANonPositiveLimit: a limit below 1 is a programming
// error; it must fail at construction, not as an index panic in Allow.
func TestConstructorsRefuseANonPositiveLimit(t *testing.T) {
	for name, mk := range map[string]func(){
		"NewWindow(0)":     func() { NewWindow(clock.NewFake(t0), 0, time.Minute) },
		"NewWindow(-1)":    func() { NewWindow(clock.NewFake(t0), -1, time.Minute) },
		"NewFixed(0)":      func() { NewFixed(clock.NewFake(t0), 0, time.Minute) },
		"NewWindow(1, 0s)": func() { NewWindow(clock.NewFake(t0), 1, 0) },
		"NewFixed(1, 0s)":  func() { NewFixed(clock.NewFake(t0), 1, 0) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s did not panic", name)
				}
			}()
			mk()
		}()
	}
}
