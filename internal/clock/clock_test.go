package clock

import (
	"testing"
	"time"
)

var start = time.Date(2027, 1, 15, 8, 0, 0, 0, time.UTC)

// Compile-time checks: both implementations satisfy Clock.
var (
	_ Clock = Real()
	_ Clock = (*Fake)(nil)
)

func ready(ch <-chan time.Time) (time.Time, bool) {
	select {
	case v := <-ch:
		return v, true
	default:
		return time.Time{}, false
	}
}

func TestFakeNowAndAdvance(t *testing.T) {
	f := NewFake(start)
	if got := f.Now(); !got.Equal(start) {
		t.Fatalf("Now() = %v, want %v", got, start)
	}
	f.Advance(90 * time.Second)
	if got, want := f.Now(), start.Add(90*time.Second); !got.Equal(want) {
		t.Fatalf("Now() after Advance = %v, want %v", got, want)
	}
	f.Advance(0)
	if got, want := f.Now(), start.Add(90*time.Second); !got.Equal(want) {
		t.Fatalf("Now() after Advance(0) = %v, want %v", got, want)
	}
}

func TestFakeAdvanceNegativePanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("Advance(-1) did not panic")
		}
	}()
	NewFake(start).Advance(-1)
}

func TestFakeAfter(t *testing.T) {
	f := NewFake(start)
	ch := f.After(10 * time.Second)

	f.Advance(9 * time.Second)
	if _, ok := ready(ch); ok {
		t.Fatal("After(10s) fired after 9s")
	}
	f.Advance(time.Second)
	got, ok := ready(ch)
	if !ok {
		t.Fatal("After(10s) did not fire after 10s")
	}
	if want := start.Add(10 * time.Second); !got.Equal(want) {
		t.Fatalf("After delivered %v, want %v", got, want)
	}
	f.Advance(time.Hour)
	if _, ok := ready(ch); ok {
		t.Fatal("After fired twice")
	}
}

func TestFakeAfterNonPositive(t *testing.T) {
	f := NewFake(start)
	for _, d := range []time.Duration{0, -time.Second} {
		got, ok := ready(f.After(d))
		if !ok {
			t.Fatalf("After(%v) not ready immediately", d)
		}
		if !got.Equal(start) {
			t.Fatalf("After(%v) delivered %v, want %v", d, got, start)
		}
	}
}

func TestFakeAfterOrder(t *testing.T) {
	f := NewFake(start)
	late := f.After(30 * time.Second)
	early := f.After(10 * time.Second)
	f.Advance(time.Minute)

	gotEarly, ok := ready(early)
	if !ok || !gotEarly.Equal(start.Add(10*time.Second)) {
		t.Fatalf("early = %v, %v; want %v, true", gotEarly, ok, start.Add(10*time.Second))
	}
	gotLate, ok := ready(late)
	if !ok || !gotLate.Equal(start.Add(30*time.Second)) {
		t.Fatalf("late = %v, %v; want %v, true", gotLate, ok, start.Add(30*time.Second))
	}
	if got, want := f.Now(), start.Add(time.Minute); !got.Equal(want) {
		t.Fatalf("Now() = %v, want %v", got, want)
	}
}

func TestFakeTicker(t *testing.T) {
	f := NewFake(start)
	tk := f.NewTicker(10 * time.Second)

	f.Advance(9 * time.Second)
	if _, ok := ready(tk.C()); ok {
		t.Fatal("ticker fired before its period")
	}
	f.Advance(time.Second)
	for i := 1; i <= 3; i++ {
		got, ok := ready(tk.C())
		if !ok {
			t.Fatalf("tick %d missing", i)
		}
		if want := start.Add(time.Duration(i) * 10 * time.Second); !got.Equal(want) {
			t.Fatalf("tick %d = %v, want %v", i, got, want)
		}
		f.Advance(10 * time.Second)
	}
}

func TestFakeTickerDropsWhenSlow(t *testing.T) {
	f := NewFake(start)
	tk := f.NewTicker(time.Second)
	f.Advance(5 * time.Second) // five ticks due, buffer holds one

	got, ok := ready(tk.C())
	if !ok {
		t.Fatal("no tick delivered")
	}
	if want := start.Add(time.Second); !got.Equal(want) {
		t.Fatalf("kept tick = %v, want the first one %v", got, want)
	}
	if _, ok := ready(tk.C()); ok {
		t.Fatal("more than one tick buffered")
	}
	f.Advance(time.Second)
	if got, ok := ready(tk.C()); !ok || !got.Equal(start.Add(6*time.Second)) {
		t.Fatalf("next tick = %v, %v; want %v, true", got, ok, start.Add(6*time.Second))
	}
}

func TestFakeTickerStop(t *testing.T) {
	f := NewFake(start)
	tk := f.NewTicker(time.Second)
	tk.Stop()
	tk.Stop() // stopping twice is harmless
	f.Advance(time.Minute)
	if _, ok := ready(tk.C()); ok {
		t.Fatal("stopped ticker fired")
	}
}

func TestFakeNewTickerNonPositivePanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("NewTicker(0) did not panic")
		}
	}()
	NewFake(start).NewTicker(0)
}

// A goroutine waits on After; the test synchronises with BlockUntil instead
// of sleeping, then advances time.
func TestFakeBlockUntil(t *testing.T) {
	f := NewFake(start)
	done := make(chan time.Time)
	go func() {
		done <- <-f.After(5 * time.Second)
	}()
	f.BlockUntil(1)
	f.Advance(5 * time.Second)
	if got, want := <-done, start.Add(5*time.Second); !got.Equal(want) {
		t.Fatalf("goroutine saw %v, want %v", got, want)
	}
	f.BlockUntil(0) // already satisfied: must not block
}

func TestRealClock(t *testing.T) {
	c := Real()
	before := time.Now()
	got := c.Now()
	after := time.Now()
	if got.Before(before) || got.After(after) {
		t.Fatalf("Real().Now() = %v, want between %v and %v", got, before, after)
	}

	select {
	case <-c.After(time.Millisecond):
	case <-time.After(5 * time.Second):
		t.Fatal("Real().After(1ms) did not fire within 5s")
	}

	tk := c.NewTicker(time.Millisecond)
	defer tk.Stop()
	select {
	case <-tk.C():
	case <-time.After(5 * time.Second):
		t.Fatal("Real().NewTicker(1ms) did not tick within 5s")
	}
}
