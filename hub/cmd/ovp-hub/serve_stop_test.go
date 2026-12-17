package main

import (
	"testing"
	"time"
)

// Decision P6-z: a graceful stop ends well inside Docker's default 10 s.
// The HTTP drain and the digest flush share stopBudget; the flush gets the
// rest of it, at most digestFlushGrace and at least minDigestFlush.
func TestStopBudgetFitsDockersDefault(t *testing.T) {
	if stopBudget > 8*time.Second || shutdownGrace+minDigestFlush > stopBudget || digestFlushGrace > 5*time.Second {
		t.Fatalf("stop budget %v, HTTP drain %v, flush %v..%v: the stop may outlast Docker's 10 s",
			stopBudget, shutdownGrace, minDigestFlush, digestFlushGrace)
	}
	began := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		after time.Duration // since the stop began, when the flush starts
		want  time.Duration
	}{
		{0, 5 * time.Second},                       // nothing to drain: the whole flush grace
		{2 * time.Second, 5 * time.Second},         // 6 s left, capped at 5 s
		{5 * time.Second, 3 * time.Second},         // the HTTP drain used its full 5 s
		{7500 * time.Millisecond, 1 * time.Second}, // almost nothing left: the minimum
		{20 * time.Second, 1 * time.Second},
	} {
		if got := digestFlushTime(began, began.Add(tc.after)); got != tc.want {
			t.Errorf("flush starting %v after the stop began: %v, want %v", tc.after, got, tc.want)
		}
	}
	if got := digestFlushTime(time.Time{}, began); got != digestFlushGrace {
		t.Errorf("unknown start: %v, want %v", got, digestFlushGrace)
	}
}
