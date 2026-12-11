package ingest

import (
	"testing"
	"time"
)

func TestRateWindow(t *testing.T) {
	r := newRateWindow(3, time.Minute)
	t0 := time.UnixMilli(1790000000000)
	for i := 0; i < 3; i++ {
		if !r.allow("a", t0.Add(time.Duration(i)*time.Second)) {
			t.Fatalf("call %d rejected", i)
		}
	}
	if r.allow("a", t0.Add(59*time.Second)) {
		t.Fatal("4th call inside the window accepted")
	}
	if !r.allow("b", t0.Add(59*time.Second)) {
		t.Fatal("keys must be independent")
	}
	if !r.allow("a", t0.Add(60*time.Second)) {
		t.Fatal("a new window must start after 60s")
	}
	// A clock that jumps backwards starts a new window instead of blocking forever.
	if !r.allow("c", t0) || !r.allow("c", t0.Add(-time.Hour)) {
		t.Fatal("backwards clock must not block")
	}
}
