package clock

import (
	"sync"
	"time"
)

// Fake is a manually driven Clock for tests. Time only moves when Advance is
// called. It is safe for concurrent use.
type Fake struct {
	mu      sync.Mutex
	cond    *sync.Cond
	now     time.Time
	waiters []*waiter
}

// waiter is a pending After call (period == 0) or a running ticker.
type waiter struct {
	when   time.Time
	period time.Duration
	ch     chan time.Time
}

// NewFake returns a Fake whose current time is start.
func NewFake(start time.Time) *Fake {
	f := &Fake{now: start}
	f.cond = sync.NewCond(&f.mu)
	return f
}

// Now returns the fake current time.
func (f *Fake) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

// After returns a channel that receives the fake time once it has advanced by
// at least d. If d <= 0 the channel is ready immediately.
func (f *Fake) After(d time.Duration) <-chan time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	ch := make(chan time.Time, 1)
	if d <= 0 {
		ch <- f.now
		return ch
	}
	f.add(&waiter{when: f.now.Add(d), ch: ch})
	return ch
}

// NewTicker returns a Ticker that ticks every d of fake time. Like
// time.Ticker it drops ticks when the receiver is slow, and it panics if
// d <= 0.
func (f *Fake) NewTicker(d time.Duration) Ticker {
	if d <= 0 {
		panic("clock: non-positive interval for NewTicker")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	w := &waiter{when: f.now.Add(d), period: d, ch: make(chan time.Time, 1)}
	f.add(w)
	return &fakeTicker{f: f, w: w}
}

// Advance moves the fake time forward by d and fires every After channel and
// ticker that becomes due, in chronological order. It panics if d < 0.
func (f *Fake) Advance(d time.Duration) {
	if d < 0 {
		panic("clock: negative duration for Advance")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	target := f.now.Add(d)
	for {
		i := f.nextDue(target)
		if i < 0 {
			break
		}
		w := f.waiters[i]
		f.now = w.when
		select {
		case w.ch <- w.when:
		default: // slow receiver: drop the tick
		}
		if w.period > 0 {
			w.when = w.when.Add(w.period)
		} else {
			f.waiters = append(f.waiters[:i], f.waiters[i+1:]...)
		}
	}
	f.now = target
}

// BlockUntil blocks until at least n waiters (pending After calls plus
// running tickers) are registered. Tests call it before Advance so that the
// goroutine under test has reached its wait, instead of sleeping.
func (f *Fake) BlockUntil(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for len(f.waiters) < n {
		f.cond.Wait()
	}
}

func (f *Fake) add(w *waiter) {
	f.waiters = append(f.waiters, w)
	f.cond.Broadcast()
}

// nextDue returns the index of the earliest waiter due at or before target,
// or -1. Ties go to the waiter registered first.
func (f *Fake) nextDue(target time.Time) int {
	best := -1
	for i, w := range f.waiters {
		if w.when.After(target) {
			continue
		}
		if best < 0 || w.when.Before(f.waiters[best].when) {
			best = i
		}
	}
	return best
}

func (f *Fake) remove(w *waiter) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, x := range f.waiters {
		if x == w {
			f.waiters = append(f.waiters[:i], f.waiters[i+1:]...)
			return
		}
	}
}

type fakeTicker struct {
	f *Fake
	w *waiter
}

func (t *fakeTicker) C() <-chan time.Time { return t.w.ch }

func (t *fakeTicker) Stop() { t.f.remove(t.w) }
