package store

import (
	"context"
	"database/sql"
	"math"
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

func TestQueryRangeOverflowAndNegative(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	seedSeries(t, st, 1, dev, "cpu.usage", "")
	mustExec(t, st, `INSERT INTO samples_raw(series_id, ts, value) VALUES(1, ?, 11)`, t0+1000)
	mustExec(t, st, `INSERT INTO samples_1h(series_id, ts, avg, max, n) VALUES(1, ?, 33, 34, 60)`, t0)

	want := Point{t0, 33, 34}
	for _, c := range []struct {
		name     string
		from, to int64
	}{
		{"min..max", math.MinInt64, math.MaxInt64},
		{"negative from", -1, math.MaxInt64},
		{"negative from, huge to", -hourMS, t0 + 3*hourMS},
		{"zero..max", 0, math.MaxInt64},
	} {
		got, err := st.QueryRange(ctx, []int64{dev}, []string{"cpu.usage"}, nil, c.from, c.to)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if len(got) != 1 || len(got[0].Points) != 1 || got[0].Points[0] != want {
			t.Errorf("%s: got %+v, want the 1h point", c.name, got)
		}
	}
	if got, err := st.QueryRange(ctx, []int64{dev}, []string{"cpu.usage"}, nil, math.MinInt64, -1); got != nil || err != nil {
		t.Fatalf("negative to: %+v, %v", got, err)
	}
}

func TestQueryRangeZeroLength(t *testing.T) {
	st, _ := openTest(t)
	dev := mustDevice(t, st, "a")
	seedSeries(t, st, 1, dev, "cpu.usage", "")
	mustExec(t, st, `INSERT INTO samples_raw(series_id, ts, value) VALUES(1, ?, 5)`, t0+1000)
	got, err := st.QueryRange(context.Background(), []int64{dev}, []string{"cpu.usage"}, nil, t0+1000, t0+1000)
	if err != nil || len(got) != 1 || !reflect.DeepEqual(got[0].Points, []Point{{t0 + 1000, 5, 5}}) {
		t.Fatalf("zero-length range must include the sample at the bound: %+v, %v", got, err)
	}
}

func TestRebucket(t *testing.T) {
	r := func(ts int64, avg, max float64, n int64) aggRow { return aggRow{ts, avg, max, n} }
	cases := []struct {
		name string
		rows []aggRow
		max  int
		want []Point
	}{
		{
			"weighted merge over several merged buckets, grid not anchored to first row",
			[]aggRow{r(10, 1, 1, 1), r(20, 3, 5, 3), r(30, 5, 5, 1), r(40, 7, 9, 1)}, 2,
			[]Point{{0, 2.5, 5}, {30, 6, 9}},
		},
		{
			"sparse buckets with gaps",
			[]aggRow{r(0, 2, 2, 1), r(10, 4, 4, 1), r(500, 9, 9, 1)}, 2,
			[]Point{{0, 3, 4}, {260, 9, 9}},
		},
		{
			"partial last bucket",
			[]aggRow{r(0, 1, 1, 1), r(10, 2, 2, 1), r(20, 3, 3, 1), r(30, 4, 4, 1), r(40, 5, 5, 1)}, 2,
			[]Point{{0, 2, 3}, {30, 4.5, 5}},
		},
		{
			"under the cap is untouched",
			[]aggRow{r(10, 1, 2, 1), r(30, 3, 4, 1)}, 2,
			[]Point{{10, 1, 2}, {30, 3, 4}},
		},
	}
	for _, c := range cases {
		got := rebucket(c.rows, 10, c.max)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
		if len(got) > c.max {
			t.Errorf("%s: %d points exceed cap %d", c.name, len(got), c.max)
		}
	}
}

func TestCountSeriesMatchesQueryRange(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	d1, d2 := mustDevice(t, st, "a"), mustDevice(t, st, "b")
	seedSeries(t, st, 1, d1, "cpu.usage", "")
	seedSeries(t, st, 2, d1, "disk.usage", "/data")
	seedSeries(t, st, 3, d1, "disk.usage", "/")
	seedSeries(t, st, 4, d2, "cpu.usage", "")
	root, empty := "/", ""

	cases := []struct {
		name    string
		devices []int64
		metrics []string
		label   *string
	}{
		{"one device one metric", []int64{d1}, []string{"disk.usage"}, nil},
		{"both devices", []int64{d1, d2}, []string{"cpu.usage"}, nil},
		{"label filter", []int64{d1}, []string{"disk.usage"}, &root},
		{"empty label", []int64{d1, d2}, []string{"cpu.usage", "disk.usage"}, &empty},
		{"no match", []int64{d1}, []string{"mem.usage"}, nil},
		{"no devices", nil, []string{"cpu.usage"}, nil},
		{"no metrics", []int64{d1}, nil, nil},
	}
	for _, c := range cases {
		n, err := st.CountSeries(ctx, c.devices, c.metrics, c.label)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		got, err := st.QueryRange(ctx, c.devices, c.metrics, c.label, t0, t0+hourMS)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if n != len(got) {
			t.Errorf("%s: CountSeries = %d; QueryRange returned %d series", c.name, n, len(got))
		}
	}
	if n, _ := st.CountSeries(ctx, []int64{d1, d2}, []string{"cpu.usage", "disk.usage"}, nil); n != 4 {
		t.Errorf("all series = %d; want 4", n)
	}
}
