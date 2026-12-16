package maintenance

import (
	"context"
	"errors"
	"testing"
)

// TestHourlyRollupMark: the exported reader sees exactly the watermark the
// runner records for the hourly sample rollup (the report service relies on
// it, decision P5-h).
func TestHourlyRollupMark(t *testing.T) {
	st, clk := newStore(t)
	ctx := context.Background()
	if _, ok, err := HourlyRollupMark(ctx, st); err != nil || ok {
		t.Fatalf("before any rollup: ok = %v, err = %v", ok, err)
	}
	seed(t, st, 10_000, 1)
	r := newRunner(t, st, clk, nil)
	if err := r.Tick(ctx, at(t0+2*hourMS+30_000)); err != nil {
		t.Fatal(err)
	}
	mark, ok, err := HourlyRollupMark(ctx, st)
	if err != nil || !ok || mark != t0+2*hourMS {
		t.Fatalf("mark = %d, %v, %v; want %d", mark, ok, err, t0+2*hourMS)
	}
	if err := st.SetSetting(ctx, keyRollup1h, "garbage"); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := HourlyRollupMark(ctx, st); err != nil || ok {
		t.Fatalf("garbage mark: ok = %v, err = %v", ok, err)
	}
}

// TestFirstRollup: FirstRollup is closed by the first Tick, after its
// rollups have recorded the watermark, and also when a rollup fails.
func TestFirstRollup(t *testing.T) {
	st, clk := newStore(t)
	ctx := context.Background()
	r := newRunner(t, st, clk, nil)
	select {
	case <-r.FirstRollup():
		t.Fatal("FirstRollup is closed before any Tick")
	default:
	}
	if err := r.Tick(ctx, at(t0+2*hourMS+30_000)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-r.FirstRollup():
	default:
		t.Fatal("FirstRollup is still open after the first Tick")
	}
	if _, ok, err := HourlyRollupMark(ctx, st); err != nil || !ok {
		t.Fatalf("no watermark when FirstRollup closed: ok = %v, err = %v", ok, err)
	}
	if err := r.Tick(ctx, at(t0+3*hourMS)); err != nil { // a second Tick does not close it again (no panic)
		t.Fatal(err)
	}

	failing := newRunner(t, st, clk, nil)
	failing.roll1m = func(context.Context, int64, int64) error { return errors.New("injected") }
	if err := failing.Tick(ctx, at(t0+4*hourMS)); err == nil {
		t.Fatal("the injected rollup failure was not returned")
	}
	select {
	case <-failing.FirstRollup():
	default:
		t.Fatal("FirstRollup is still open after a Tick whose rollup failed")
	}
}
