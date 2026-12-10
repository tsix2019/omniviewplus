package ingest

import (
	"testing"
	"time"
)

var limBase = time.UnixMilli(1_800_000_000_000)

func strictLimits() limits {
	l := defaultLimits()
	l.reportBurst = 2
	return l
}

func TestReportBucketRefillsTwoPerSecond(t *testing.T) {
	m := newLimiter(strictLimits(), limBase)
	steps := []struct {
		at   time.Duration
		want bool
	}{
		{0, true}, {0, true}, {0, false},
		{499 * time.Millisecond, false},
		{500 * time.Millisecond, true}, {500 * time.Millisecond, false},
		{1500 * time.Millisecond, true}, {1500 * time.Millisecond, true}, {1500 * time.Millisecond, false},
		{time.Hour, true}, {time.Hour, true}, {time.Hour, false}, // the bucket never exceeds its burst
	}
	for i, s := range steps {
		if ok, _ := m.allow(kindReport, limBase.Add(s.at)); ok != s.want {
			t.Fatalf("step %d at %v: allow = %v, want %v", i, s.at, ok, s.want)
		}
	}
}

func TestDefaultReportBurstFitsABackfill(t *testing.T) {
	m := newLimiter(defaultLimits(), limBase)
	for i := 0; i < 600; i++ {
		if ok, _ := m.allow(kindReport, limBase); !ok {
			t.Fatalf("frame %d of a 600-frame backfill was rejected", i)
		}
	}
	if ok, _ := m.allow(kindReport, limBase); ok {
		t.Fatal("the 601st frame in the same instant must be rejected")
	}
}

func TestHardwareAndNetInfoPerMinute(t *testing.T) {
	m := newLimiter(defaultLimits(), limBase)
	count := func(k frameKind, at time.Duration, n int) int {
		ok := 0
		for i := 0; i < n; i++ {
			if a, _ := m.allow(k, limBase.Add(at)); a {
				ok++
			}
		}
		return ok
	}
	if n := count(kindHardware, 0, 5); n != 2 {
		t.Fatalf("hardware burst = %d, want 2", n)
	}
	if n := count(kindNetInfo, 0, 10); n != 4 {
		t.Fatalf("netinfo burst = %d, want 4", n)
	}
	if n := count(kindHardware, 30*time.Second, 5); n != 1 {
		t.Fatalf("hardware after 30s = %d, want 1", n)
	}
	if n := count(kindNetInfo, 30*time.Second, 5); n != 2 {
		t.Fatalf("netinfo after 30s = %d, want 2", n)
	}
	if n := count(kindReport, 30*time.Second, 1); n != 1 {
		t.Fatal("the kinds must not share a bucket")
	}
}

func TestKickAfterThirtySecondsOfContinuousOverLimit(t *testing.T) {
	l := defaultLimits()
	l.hardwareBurst = 0 // every hardware frame is over the limit
	m := newLimiter(l, limBase)
	for sec := 0; sec < 30; sec++ {
		ok, kick := m.allow(kindHardware, limBase.Add(time.Duration(sec)*time.Second))
		if ok || kick {
			t.Fatalf("second %d: ok=%v kick=%v", sec, ok, kick)
		}
	}
	if _, kick := m.allow(kindHardware, limBase.Add(30*time.Second)); !kick {
		t.Fatal("30 s of continuous over-limit frames must kick")
	}
}

func TestQuietGapStartsANewStreak(t *testing.T) {
	l := defaultLimits()
	l.hardwareBurst = 0
	m := newLimiter(l, limBase)
	m.allow(kindHardware, limBase)
	// More than 5 s without an over-limit frame: the streak restarts at 10 s.
	for sec := 10; sec < 40; sec += 2 {
		if _, kick := m.allow(kindHardware, limBase.Add(time.Duration(sec)*time.Second)); kick {
			t.Fatalf("kicked at %d s although the streak only began at 10 s", sec)
		}
	}
	if _, kick := m.allow(kindHardware, limBase.Add(40*time.Second)); !kick {
		t.Fatal("the streak that began at 10 s must kick at 40 s")
	}
}

func TestClockJumpingBackwardsNeverRefillsOrStalls(t *testing.T) {
	m := newLimiter(strictLimits(), limBase)
	m.allow(kindReport, limBase.Add(10*time.Second))
	m.allow(kindReport, limBase.Add(10*time.Second))
	// Jump back an hour: no tokens are credited.
	if ok, _ := m.allow(kindReport, limBase.Add(-time.Hour)); ok {
		t.Fatal("a backwards clock must not refill the bucket")
	}
	// Time moves forward again from the new anchor: refill resumes normally.
	if ok, _ := m.allow(kindReport, limBase.Add(-time.Hour+500*time.Millisecond)); !ok {
		t.Fatal("refill must resume after a backwards jump")
	}
	if m.buckets[kindReport].tokens < 0 {
		t.Fatal("tokens went negative")
	}
}
