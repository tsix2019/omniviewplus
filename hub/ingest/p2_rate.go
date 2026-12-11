package ingest

import (
	"sync"
	"time"
)

type rateSlot struct {
	start time.Time
	n     int
}

// rateWindow is a fixed-window counter per key.
type rateWindow struct {
	limit  int
	window time.Duration

	mu    sync.Mutex
	slots map[string]*rateSlot
}

func newRateWindow(limit int, window time.Duration) *rateWindow {
	return &rateWindow{limit: limit, window: window, slots: map[string]*rateSlot{}}
}

// allow reports whether one more event for key fits into the current window.
func (r *rateWindow) allow(key string, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.slots[key]
	if s == nil || now.Before(s.start) || now.Sub(s.start) >= r.window {
		r.slots[key] = &rateSlot{start: now, n: 1}
		return true
	}
	if s.n >= r.limit {
		return false
	}
	s.n++
	return true
}
