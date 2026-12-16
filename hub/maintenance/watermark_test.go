package maintenance

import (
	"context"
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
