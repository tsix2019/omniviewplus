package auth

import (
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

func TestLimiterLocksAfterFiveFailures(t *testing.T) {
	clk := clock.NewFake(time.Unix(1_790_000_000, 0))
	l := NewLimiter(clk)

	for i := 1; i <= 4; i++ {
		if l.Fail("ip:1.2.3.4") {
			t.Fatalf("failure %d locked the key", i)
		}
		clk.Advance(time.Minute)
	}
	if _, locked := l.Locked("ip:1.2.3.4"); locked {
		t.Fatal("locked after 4 failures")
	}
	if !l.Fail("ip:1.2.3.4") {
		t.Fatal("5th failure did not lock the key")
	}
	until, locked := l.Locked("ip:1.2.3.4")
	if !locked || !until.Equal(clk.Now().Add(15*time.Minute)) {
		t.Fatalf("Locked = %v, %v; want now+15m", until, locked)
	}
	if l.Fail("ip:1.2.3.4") {
		t.Fatal("failure while locked reported a new lock")
	}
	if _, locked := l.Locked("ip:9.9.9.9"); locked {
		t.Fatal("unrelated key is locked")
	}

	clk.Advance(15*time.Minute - time.Second)
	if _, locked := l.Locked("ip:1.2.3.4"); !locked {
		t.Fatal("unlocked one second early")
	}
	clk.Advance(time.Second)
	if _, locked := l.Locked("ip:1.2.3.4"); locked {
		t.Fatal("still locked after 15 minutes")
	}
	// The counter starts from zero after a lock.
	for i := 1; i <= 4; i++ {
		if l.Fail("ip:1.2.3.4") {
			t.Fatalf("failure %d after unlock locked the key", i)
		}
	}
}

func TestLimiterWindowSlides(t *testing.T) {
	clk := clock.NewFake(time.Unix(1_790_000_000, 0))
	l := NewLimiter(clk)
	for i := 0; i < 4; i++ {
		l.Fail("user:root")
	}
	clk.Advance(15 * time.Minute) // the four failures are now outside the window
	if l.Fail("user:root") {
		t.Fatal("old failures still counted")
	}
	for i := 0; i < 3; i++ {
		if l.Fail("user:root") {
			t.Fatalf("locked after %d recent failures", i+2)
		}
	}
	if !l.Fail("user:root") {
		t.Fatal("5 failures inside the window did not lock")
	}
}

func TestLimiterReset(t *testing.T) {
	clk := clock.NewFake(time.Unix(1_790_000_000, 0))
	l := NewLimiter(clk)
	for i := 0; i < 4; i++ {
		l.Fail("user:root")
	}
	l.Reset("user:root")
	for i := 0; i < 4; i++ {
		if l.Fail("user:root") {
			t.Fatal("Reset did not clear the counter")
		}
	}
}

func TestLimiterPrunesStaleKeys(t *testing.T) {
	clk := clock.NewFake(time.Unix(1_790_000_000, 0))
	l := NewLimiter(clk)
	for i := 0; i < limiterMaxKeys; i++ {
		l.Fail("ip:" + time.Duration(i).String())
	}
	clk.Advance(16 * time.Minute)
	l.Fail("ip:fresh")
	l.mu.Lock()
	n := len(l.m)
	l.mu.Unlock()
	if n != 1 {
		t.Fatalf("map holds %d keys after pruning; want 1", n)
	}
}

func lockKey(l *Limiter, key string) {
	for i := 0; i < LoginMaxFailures; i++ {
		l.Fail(key)
	}
}

func TestLimiterPruneKeepsLockedAndLiveEntries(t *testing.T) {
	clk := clock.NewFake(time.Unix(1_790_000_000, 0))
	l := NewLimiter(clk)
	l.Fail("expired")
	clk.Advance(10 * time.Minute)
	l.Fail("live")
	lockKey(l, "locked")
	clk.Advance(6 * time.Minute) // expired is 16m old; locked is still locked

	l.mu.Lock()
	l.prune(clk.Now())
	_, hasExpired := l.m["expired"]
	_, hasLive := l.m["live"]
	_, hasLocked := l.m["locked"]
	n := len(l.m)
	l.mu.Unlock()
	if hasExpired || !hasLive || !hasLocked || n != 2 {
		t.Fatalf("after prune: expired=%v live=%v locked=%v n=%d", hasExpired, hasLive, hasLocked, n)
	}
	if _, locked := l.Locked("locked"); !locked {
		t.Fatal("prune released a locked key")
	}
}

func TestLimiterPruneIsRateLimited(t *testing.T) {
	clk := clock.NewFake(time.Unix(1_790_000_000, 0))
	l := NewLimiter(clk)
	for i := 0; i < limiterMaxKeys; i++ {
		l.Fail("ip:" + time.Duration(i).String())
	}
	clk.Advance(14*time.Minute + 59*time.Second)
	l.Fail("a") // over the threshold: scans, but nothing has expired yet
	clk.Advance(2 * time.Second)
	l.Fail("b") // the old keys are expired now, but the last scan was seconds ago
	l.mu.Lock()
	n := len(l.m)
	l.mu.Unlock()
	if n != limiterMaxKeys+2 {
		t.Fatalf("map holds %d keys; want %d (no second scan within a minute)", n, limiterMaxKeys+2)
	}
	clk.Advance(time.Minute)
	l.Fail("c")
	l.mu.Lock()
	n = len(l.m)
	l.mu.Unlock()
	if n != 3 {
		t.Fatalf("map holds %d keys after the interval; want 3 (a, b, c)", n)
	}
}

func TestLimiterFailAtExactUnlockTime(t *testing.T) {
	clk := clock.NewFake(time.Unix(1_790_000_000, 0))
	l := NewLimiter(clk)
	lockKey(l, "user:root")
	until, locked := l.Locked("user:root")
	if !locked {
		t.Fatal("not locked")
	}
	clk.Advance(until.Sub(clk.Now()))
	if l.Fail("user:root") {
		t.Fatal("first failure after the lock locked again")
	}
	if _, locked := l.Locked("user:root"); locked {
		t.Fatal("still locked at lockedUntil")
	}
	l.mu.Lock()
	n := len(l.m["user:root"].fails)
	l.mu.Unlock()
	if n != 1 {
		t.Fatalf("fail count = %d; want 1", n)
	}
}

func TestLimiterResetClearsLockedKey(t *testing.T) {
	clk := clock.NewFake(time.Unix(1_790_000_000, 0))
	l := NewLimiter(clk)
	lockKey(l, "user:root")
	l.Reset("user:root")
	if _, locked := l.Locked("user:root"); locked {
		t.Fatal("Reset left the key locked")
	}
}
