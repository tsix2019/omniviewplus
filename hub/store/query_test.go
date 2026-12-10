package store

import (
	"context"
	"database/sql"
	"reflect"
	"testing"
)

func seedSeries(t *testing.T, st *Store, id, dev int64, metric, label string) {
	t.Helper()
	mustExec(t, st, `INSERT INTO series(id, device_id, metric, label, last_ts) VALUES(?, ?, ?, ?, ?)`, id, dev, metric, label, t0)
}

func TestQueryRangePicksTableBySpan(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	seedSeries(t, st, 1, dev, "cpu.usage", "")
	mustExec(t, st, `INSERT INTO samples_raw(series_id, ts, value) VALUES(1, ?, 11)`, t0+1000)
	mustExec(t, st, `INSERT INTO samples_1m(series_id, ts, avg, max, n) VALUES(1, ?, 22, 23, 2)`, t0)
	mustExec(t, st, `INSERT INTO samples_1h(series_id, ts, avg, max, n) VALUES(1, ?, 33, 34, 60)`, t0)

	cases := []struct {
		name string
		span int64
		want Point
	}{
		{"1h reads raw", hourMS, Point{t0 + 1000, 11, 11}},
		{"exactly 2h reads raw", 2 * hourMS, Point{t0 + 1000, 11, 11}},
		{"just over 2h reads 1m", 2*hourMS + 1, Point{t0, 22, 23}},
		{"exactly 48h reads 1m", 48 * hourMS, Point{t0, 22, 23}},
		{"just over 48h reads 1h", 48*hourMS + 1, Point{t0, 33, 34}},
	}
	for _, c := range cases {
		got, err := st.QueryRange(ctx, []int64{dev}, []string{"cpu.usage"}, nil, t0, t0+c.span)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if len(got) != 1 || len(got[0].Points) != 1 || got[0].Points[0] != c.want {
			t.Errorf("%s: got %+v", c.name, got)
		}
	}

	// A range that starts in the middle of a bucket still includes that bucket.
	got, _ := st.QueryRange(ctx, []int64{dev}, []string{"cpu.usage"}, nil, t0+30000, t0+30000+6*hourMS)
	if len(got) != 1 || len(got[0].Points) != 1 {
		t.Errorf("mid-bucket start lost the first bucket: %+v", got)
	}
}

func TestQueryRangeFiltersAndOrder(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	d1, d2 := mustDevice(t, st, "a"), mustDevice(t, st, "b")
	seedSeries(t, st, 1, d1, "cpu.usage", "")
	seedSeries(t, st, 2, d1, "disk.usage", "/data")
	seedSeries(t, st, 3, d1, "disk.usage", "/")
	seedSeries(t, st, 4, d2, "cpu.usage", "")
	for id := 1; id <= 3; id++ {
		mustExec(t, st, `INSERT INTO samples_raw(series_id, ts, value) VALUES(?, ?, ?)`, id, t0+1000, float64(id))
	}
	from, to := t0, t0+hourMS

	got, err := st.QueryRange(ctx, []int64{d1}, []string{"disk.usage"}, nil, from, to)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Label != "/" || got[1].Label != "/data" || got[0].DeviceID != d1 || got[0].Metric != "disk.usage" {
		t.Fatalf("all labels: %+v", got)
	}

	root := "/"
	got, _ = st.QueryRange(ctx, []int64{d1}, []string{"disk.usage"}, &root, from, to)
	if len(got) != 1 || !reflect.DeepEqual(got[0].Points, []Point{{t0 + 1000, 3, 3}}) {
		t.Fatalf("label filter: %+v", got)
	}

	empty := ""
	got, _ = st.QueryRange(ctx, []int64{d1}, []string{"cpu.usage", "disk.usage"}, &empty, from, to)
	if len(got) != 1 || got[0].Metric != "cpu.usage" {
		t.Fatalf("empty-string label must match exactly: %+v", got)
	}

	got, _ = st.QueryRange(ctx, []int64{d2, d1}, []string{"cpu.usage"}, nil, from, to)
	if len(got) != 2 || got[0].DeviceID != d1 || got[1].DeviceID != d2 {
		t.Fatalf("multi-device order: %+v", got)
	}
	if got[1].Points == nil || len(got[1].Points) != 0 {
		t.Fatalf("a series without data in range must come back with an empty, non-nil Points: %#v", got[1].Points)
	}

	if got, _ := st.QueryRange(ctx, []int64{d1}, []string{"nope"}, nil, from, to); len(got) != 0 {
		t.Fatalf("unknown metric: %+v", got)
	}
	if got, err := st.QueryRange(ctx, nil, []string{"cpu.usage"}, nil, from, to); got != nil || err != nil {
		t.Fatalf("no devices: %+v, %v", got, err)
	}
	if got, err := st.QueryRange(ctx, []int64{d1}, []string{"cpu.usage"}, nil, to, from); got != nil || err != nil {
		t.Fatalf("inverted range: %+v, %v", got, err)
	}
}

func bulkAgg(t *testing.T, st *Store, table string, rows int, stepMS int64) {
	t.Helper()
	err := st.Write(context.Background(), func(tx *sql.Tx) error {
		for i := 0; i < rows; i++ {
			n := 1
			if i%2 == 1 {
				n = 3
			}
			if _, err := tx.Exec(`INSERT INTO `+table+`(series_id, ts, avg, max, n) VALUES(1, ?, ?, ?, ?)`,
				t0+int64(i)*stepMS, float64(i), float64(i)+0.5, n); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestQueryRangeCapsPoints(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	seedSeries(t, st, 1, dev, "cpu.usage", "")

	// 48 h of 1-minute rows = 2880 rows, capped to 1440 by merging pairs.
	bulkAgg(t, st, "samples_1m", 2880, minuteMS)
	got, err := st.QueryRange(ctx, []int64{dev}, []string{"cpu.usage"}, nil, t0, t0+48*hourMS)
	if err != nil {
		t.Fatal(err)
	}
	pts := got[0].Points
	if len(pts) != 1440 {
		t.Fatalf("1m points = %d, want 1440", len(pts))
	}
	// First merged bucket: (0*1 + 1*3) / 4 = 0.75, max(0.5, 1.5) = 1.5.
	if pts[0] != (Point{t0, 0.75, 1.5}) || pts[1].TS != t0+2*minuteMS {
		t.Fatalf("merged buckets = %+v, %+v", pts[0], pts[1])
	}

	// 1500 hourly rows, capped to at most 1000: pairs again, 750 points.
	bulkAgg(t, st, "samples_1h", 1500, hourMS)
	got, err = st.QueryRange(ctx, []int64{dev}, []string{"cpu.usage"}, nil, t0, t0+1500*hourMS)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(got[0].Points); n != 750 {
		t.Fatalf("1h points = %d, want 750", n)
	}

	// 24 h with both ends inclusive is 1441 rows: one over the cap, so they
	// are merged in pairs into 721 points.
	got, _ = st.QueryRange(ctx, []int64{dev}, []string{"cpu.usage"}, nil, t0, t0+24*hourMS)
	if n := len(got[0].Points); n != 721 {
		t.Fatalf("24h of 1m rows = %d points, want 721", n)
	}

	// Exactly at the cap nothing is merged.
	got, _ = st.QueryRange(ctx, []int64{dev}, []string{"cpu.usage"}, nil, t0, t0+24*hourMS-minuteMS)
	if n := len(got[0].Points); n != 1440 {
		t.Fatalf("1440 rows must come back unmerged, got %d points", n)
	}
}
