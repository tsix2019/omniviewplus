package store

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

func TestHourlyAvgAtAndMinuteAvgs(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "web-1")
	other := mustDevice(t, st, "web-2")
	mustExec(t, st, `INSERT INTO series (id, device_id, metric, label) VALUES (11, ?, 'disk.usage', '/')`, dev)
	mustExec(t, st, `INSERT INTO series (id, device_id, metric, label) VALUES (12, ?, 'disk.usage', '/data')`, dev)
	mustExec(t, st, `INSERT INTO series (id, device_id, metric, label) VALUES (13, ?, 'disk.usage', '/')`, other)

	const hour, minute = int64(3_600_000), int64(60_000)
	base := t0 - t0%hour
	for _, r := range []struct {
		series int64
		ts     int64
		avg    float64
	}{
		{11, base + 2*hour, 30}, {11, base, 10}, {11, base + hour, 20}, {11, base + 5*hour, 60},
		{12, base, 99}, {13, base, 77},
	} {
		mustExec(t, st, `INSERT INTO samples_1h (series_id, ts, avg, max, n) VALUES (?, ?, ?, ?, 60)`, r.series, r.ts, r.avg, r.avg+1)
	}
	for i, avg := range []float64{1, 2, 3, 4, 5, 6, 7} {
		mustExec(t, st, `INSERT INTO samples_1m (series_id, ts, avg, max, n) VALUES (11, ?, ?, ?, 2)`, base+int64(i)*minute, avg, avg)
	}
	mustExec(t, st, `INSERT INTO samples_1m (series_id, ts, avg, max, n) VALUES (12, ?, 500, 500, 2)`, base+minute)

	// base+hour is asked for neither time; base+3h has no row and is absent.
	got, err := st.HourlyAvgAt(ctx, dev, "disk.usage", "/", []int64{base + 5*hour, base + 3*hour, base, base + 2*hour})
	if err != nil || !reflect.DeepEqual(got, []float64{10, 30, 60}) {
		t.Fatalf("HourlyAvgAt = %v (%v), want [10 30 60]", got, err)
	}
	if got, err := st.HourlyAvgAt(ctx, dev, "disk.usage", "/nope", []int64{base}); err != nil || len(got) != 0 {
		t.Fatalf("unknown series = %v (%v), want empty", got, err)
	}
	if got, err := st.HourlyAvgAt(ctx, dev, "disk.usage", "/", nil); err != nil || len(got) != 0 {
		t.Fatalf("no timestamps = %v (%v), want empty", got, err)
	}

	// fromMS is inclusive, toMS exclusive.
	got, err = st.MinuteAvgs(ctx, dev, "disk.usage", "/", base+minute, base+6*minute)
	if err != nil || !reflect.DeepEqual(got, []float64{2, 3, 4, 5, 6}) {
		t.Fatalf("MinuteAvgs = %v (%v), want [2 3 4 5 6]", got, err)
	}
	if got, err := st.MinuteAvgs(ctx, dev, "disk.usage", "/", base+100*minute, base+105*minute); err != nil || len(got) != 0 {
		t.Fatalf("empty window = %v (%v), want empty", got, err)
	}
}

// P5-02 D8: the IN lookup on samples_1h searches its primary key rather than
// scanning the table.
func TestHourlyAvgAtUsesPrimaryKey(t *testing.T) {
	st, _ := openTest(t)
	rows, err := st.Reader().Query(`EXPLAIN QUERY PLAN `+hourlyAvgAtSQL(12), append([]any{1, "m", "l"}, make([]any, 12)...)...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	joined := strings.Join(plan, "\n")
	t.Log(joined)
	if strings.Contains(joined, "SCAN h") || strings.Contains(joined, "SCAN samples_1h") {
		t.Fatalf("samples_1h is scanned:\n%s", joined)
	}
}
