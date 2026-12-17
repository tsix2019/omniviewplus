package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/maintenance"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// The report scheduler starts only after the maintenance runner's first
// rollup pass (decision P5-h): its first check, which sends the reports
// missed while the hub was down, must judge by this start's watermark and
// not by the one left from before. A new database has no hourly watermark
// until that pass, so the scheduler must find one in place when it starts.
func TestServeStartsReportsAfterTheFirstRollup(t *testing.T) {
	type seen struct {
		mark int64
		ok   bool
		err  error
	}
	got := make(chan seen, 1)
	testOnReportsStart = func(st *store.Store) {
		mark, ok, err := maintenance.HourlyRollupMark(context.Background(), st)
		select {
		case got <- seen{mark, ok, err}:
		default:
		}
	}
	t.Cleanup(func() { testOnReportsStart = nil })

	hour := time.Now().Truncate(time.Hour).UnixMilli()
	s := startServe(t, filepath.Join(t.TempDir(), "data"))
	var g seen
	select {
	case g = <-got:
	case <-time.After(waitTimeout):
		t.Fatalf("the report scheduler did not start:\n%s", s.logs.String())
	}
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}
	if g.err != nil || !g.ok {
		t.Fatalf("the report scheduler started without an hourly rollup watermark (ok=%v, err=%v): it did not wait for the first rollup pass", g.ok, g.err)
	}
	if g.mark < hour {
		t.Fatalf("hourly rollup watermark %d is before this start's hour %d", g.mark, hour)
	}
}
