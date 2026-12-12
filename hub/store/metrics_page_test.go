package store

import (
	"context"
	"reflect"
	"testing"
)

// walkPages reads every page of QueryRangePage and returns them concatenated
// along with the size of each page.
func walkPages(t *testing.T, st *Store, devices []int64, metrics []string, label *string, from, to int64, limit int) ([]SeriesData, []int) {
	t.Helper()
	var all []SeriesData
	var sizes []int
	var after *SeriesKey
	for range 100 {
		data, next, err := st.QueryRangePage(context.Background(), devices, metrics, label, from, to, after, limit)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, data...)
		sizes = append(sizes, len(data))
		if next == nil {
			return all, sizes
		}
		last := data[len(data)-1]
		if *next != (SeriesKey{last.DeviceID, last.Metric, last.Label}) {
			t.Fatalf("next = %+v; want the key of the last series returned %+v", *next, last)
		}
		after = next
	}
	t.Fatal("QueryRangePage never stopped returning a next key")
	return nil, nil
}

func TestQueryRangePageWalksAllSeries(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	devs := []int64{mustDevice(t, st, "a"), mustDevice(t, st, "b"), mustDevice(t, st, "c")}
	id := int64(0)
	for _, d := range devs {
		for _, label := range []string{"eth1", "eth0"} {
			id++
			seedSeries(t, st, id, d, "net.rx_bps", label)
			mustExec(t, st, `INSERT INTO samples_raw(series_id, ts, value) VALUES(?, ?, ?), (?, ?, ?)`,
				id, t0+1000, float64(id), id, t0+2000, float64(10*id))
		}
	}
	from, to := t0, t0+hourMS
	want, err := st.QueryRange(ctx, devs, []string{"net.rx_bps"}, nil, from, to)
	if err != nil || len(want) != 6 {
		t.Fatalf("QueryRange = %d series, %v", len(want), err)
	}

	first, next, err := st.QueryRangePage(ctx, devs, []string{"net.rx_bps"}, nil, from, to, nil, 4)
	if err != nil || len(first) != 4 || next == nil {
		t.Fatalf("first page = %d series, next %v, %v", len(first), next, err)
	}
	second, next, err := st.QueryRangePage(ctx, devs, []string{"net.rx_bps"}, nil, from, to, next, 4)
	if err != nil || len(second) != 2 || next != nil {
		t.Fatalf("second page = %d series, next %v, %v", len(second), next, err)
	}
	if got := append(first, second...); !reflect.DeepEqual(got, want) {
		t.Fatalf("pages = %+v\nQueryRange = %+v", got, want)
	}

	// The device filter and the label filter apply to every page.
	eth0 := "eth0"
	got, sizes := walkPages(t, st, []int64{devs[2], devs[0]}, []string{"net.rx_bps"}, &eth0, from, to, 1)
	if len(got) != 2 || got[0].DeviceID != devs[0] || got[1].DeviceID != devs[2] || got[0].Label != "eth0" || !reflect.DeepEqual(sizes, []int{1, 1}) {
		t.Fatalf("filtered walk = %+v, sizes %v", got, sizes)
	}

	// Nothing to read: no devices, no metrics, an inverted range.
	for name, c := range map[string]struct {
		devices  []int64
		metrics  []string
		from, to int64
	}{
		"no devices":     {nil, []string{"net.rx_bps"}, from, to},
		"no metrics":     {devs, nil, from, to},
		"inverted range": {devs, []string{"net.rx_bps"}, to, from},
	} {
		if data, next, err := st.QueryRangePage(ctx, c.devices, c.metrics, nil, c.from, c.to, nil, 4); data != nil || next != nil || err != nil {
			t.Errorf("%s: %+v, %v, %v", name, data, next, err)
		}
	}
}

func TestQueryRangePageLabelsWithSpecialChars(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	d1, d2 := mustDevice(t, st, "a"), mustDevice(t, st, "b")
	labels := []string{"", "it's", "100%", "a_b", "ab", "a%b", "磁盘", "Z", "z", "'; DROP TABLE series; --"}
	id := int64(0)
	for _, d := range []int64{d1, d2} {
		for _, l := range labels {
			id++
			seedSeries(t, st, id, d, "disk.usage", l)
		}
	}
	want, err := st.QueryRange(ctx, []int64{d1, d2}, []string{"disk.usage"}, nil, t0, t0+hourMS)
	if err != nil || len(want) != 2*len(labels) {
		t.Fatalf("QueryRange = %d series, %v", len(want), err)
	}
	for _, limit := range []int{1, 2, 3, 7, 20, 21} {
		got, _ := walkPages(t, st, []int64{d1, d2}, []string{"disk.usage"}, nil, t0, t0+hourMS, limit)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("limit %d: pages = %+v\nwant %+v", limit, got, want)
		}
	}
}

func TestQueryRangePageExactMultiple(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	d := mustDevice(t, st, "a")
	for i, l := range []string{"/", "/a", "/b", "/c"} {
		seedSeries(t, st, int64(i+1), d, "disk.usage", l)
	}
	got, sizes := walkPages(t, st, []int64{d}, []string{"disk.usage"}, nil, t0, t0+hourMS, 2)
	if len(got) != 4 || !reflect.DeepEqual(sizes, []int{2, 2}) {
		t.Fatalf("walk = %d series in pages %v; want 2 full pages and no third", len(got), sizes)
	}
	// A page that ends on the last series says so; a page after it is empty.
	data, next, err := st.QueryRangePage(ctx, []int64{d}, []string{"disk.usage"}, nil, t0, t0+hourMS, nil, 4)
	if err != nil || len(data) != 4 || next != nil {
		t.Fatalf("one page of exactly limit: %d series, next %v, %v", len(data), next, err)
	}
	after := SeriesKey{d, "disk.usage", "/c"}
	if data, next, err := st.QueryRangePage(ctx, []int64{d}, []string{"disk.usage"}, nil, t0, t0+hourMS, &after, 4); len(data) != 0 || next != nil || err != nil {
		t.Fatalf("after the last key: %+v, %v, %v", data, next, err)
	}
}

// A series inserted between two pages shows up only if it sorts after the
// cursor; the series that existed are neither repeated nor skipped.
func TestQueryRangePageInsertsWhilePaging(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	d1, d2 := mustDevice(t, st, "a"), mustDevice(t, st, "b")
	seedSeries(t, st, 1, d1, "disk.usage", "/b")
	seedSeries(t, st, 2, d1, "disk.usage", "/d")
	seedSeries(t, st, 3, d2, "disk.usage", "/b")
	seedSeries(t, st, 4, d2, "disk.usage", "/d")
	devs, m := []int64{d1, d2}, []string{"disk.usage"}

	first, next, err := st.QueryRangePage(ctx, devs, m, nil, t0, t0+hourMS, nil, 2)
	if err != nil || len(first) != 2 || next == nil || *next != (SeriesKey{d1, "disk.usage", "/d"}) {
		t.Fatalf("first page = %+v, next %v, %v", first, next, err)
	}
	seedSeries(t, st, 5, d1, "disk.usage", "/a") // sorts before the cursor
	seedSeries(t, st, 6, d2, "disk.usage", "/c") // sorts after it

	var rest []SeriesData
	for after := next; after != nil; {
		var data []SeriesData
		data, after, err = st.QueryRangePage(ctx, devs, m, nil, t0, t0+hourMS, after, 2)
		if err != nil {
			t.Fatal(err)
		}
		rest = append(rest, data...)
	}
	var got []SeriesKey
	for _, s := range append(first, rest...) {
		got = append(got, SeriesKey{s.DeviceID, s.Metric, s.Label})
	}
	want := []SeriesKey{
		{d1, "disk.usage", "/b"}, {d1, "disk.usage", "/d"},
		{d2, "disk.usage", "/b"}, {d2, "disk.usage", "/c"}, {d2, "disk.usage", "/d"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("walk = %v; want %v", got, want)
	}
}
