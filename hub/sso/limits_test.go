package sso

import (
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

func TestRateLimiter(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	l := newRateLimiter(clk, 2, time.Minute)
	for i := range 2 {
		if ok, _ := l.allow("192.0.2.1"); !ok {
			t.Fatalf("request %d refused", i)
		}
	}
	if ok, retry := l.allow("192.0.2.1"); ok || retry != time.Minute {
		t.Fatalf("third = %v %v, want refused for a minute", ok, retry)
	}
	if ok, _ := l.allow("192.0.2.2"); !ok {
		t.Fatal("another client was refused")
	}
	// IPv6 clients share one budget per /64 (D20).
	l.allow("2001:db8::1")
	l.allow("2001:db8::2")
	if ok, _ := l.allow("2001:db8::ffff"); ok {
		t.Fatal("a third address in the same /64 was let through")
	}
	if ok, _ := l.allow("2001:db8:0:1::1"); !ok {
		t.Fatal("another /64 was refused")
	}
	clk.Advance(time.Minute)
	if ok, _ := l.allow("192.0.2.1"); !ok {
		t.Fatal("refused after the window")
	}
}

func TestUsedFlows(t *testing.T) {
	var u usedFlows
	if r := u.consume("a", 2000, 1000); r != flowFresh {
		t.Fatalf("first = %v", r)
	}
	if r := u.consume("a", 2000, 1500); r != flowReplayed {
		t.Fatalf("replay = %v", r)
	}
	// Full of live flows: refused (fail closed); expired ones are swept.
	u.exps = map[string]int64{}
	for i := range maxUsedFlows {
		u.exps[string(rune(i))+"x"] = 5000
	}
	if r := u.consume("b", 9000, 4000); r != flowLedgerFull {
		t.Fatalf("full = %v", r)
	}
	if r := u.consume("b", 9000, 6000); r != flowFresh || len(u.exps) != 1 {
		t.Fatalf("after expiry = %v, %d kept", r, len(u.exps))
	}
}

func TestLogThrottle(t *testing.T) {
	var th logThrottle
	now := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	if ok, _ := th.allow(now, time.Minute); !ok {
		t.Fatal("first line dropped")
	}
	for range 3 {
		if ok, _ := th.allow(now.Add(time.Second), time.Minute); ok {
			t.Fatal("line inside the interval let through")
		}
	}
	if ok, dropped := th.allow(now.Add(time.Minute), time.Minute); !ok || dropped != 3 {
		t.Fatalf("after the interval = %v, dropped %d", ok, dropped)
	}
}
