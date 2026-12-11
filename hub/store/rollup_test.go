package store

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

type aggOut struct {
	TS       int64
	Avg, Max float64
	N        int64
}

func readAgg(t *testing.T, st *Store, table string) []aggOut {
	t.Helper()
	rows, err := st.Reader().Query(`SELECT ts, avg, max, n FROM ` + table + ` ORDER BY series_id, ts`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []aggOut
	for rows.Next() {
		var a aggOut
		if err := rows.Scan(&a.TS, &a.Avg, &a.Max, &a.N); err != nil {
			t.Fatal(err)
		}
		out = append(out, a)
	}
	return out
}

func TestRollupRawTo1mIsIdempotent(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	st.AppendSamples([]SamplePoint{
		{dev, "cpu.usage", "", t0, 10},
		{dev, "cpu.usage", "", t0 + 20000, 20},
		{dev, "cpu.usage", "", t0 + 40000, 60},
		{dev, "cpu.usage", "", t0 + 60000, 100},
		{dev, "cpu.usage", "", t0 + 90000, 50},
		{dev, "cpu.usage", "", t0 + 120000, 1}, // outside the rolled-up range
	})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	want := []aggOut{{t0, 30, 60, 3}, {t0 + minuteMS, 75, 100, 2}}
	for round := 0; round < 3; round++ {
		if err := st.RollupRawTo1m(ctx, t0, t0+2*minuteMS); err != nil {
			t.Fatal(err)
		}
		if got := readAgg(t, st, "samples_1m"); !reflect.DeepEqual(got, want) {
			t.Fatalf("round %d: samples_1m = %+v", round, got)
		}
	}
}

func TestRollup1mTo1hWeightsByCount(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	mustExec(t, st, `INSERT INTO series(id, device_id, metric, last_ts) VALUES(1, ?, 'cpu.usage', ?)`, dev, t0+2*hourMS)
	mustExec(t, st, `INSERT INTO samples_1m(series_id, ts, avg, max, n) VALUES(1, ?, 10, 15, 1)`, t0)
	mustExec(t, st, `INSERT INTO samples_1m(series_id, ts, avg, max, n) VALUES(1, ?, 20, 90, 3)`, t0+minuteMS)
	mustExec(t, st, `INSERT INTO samples_1m(series_id, ts, avg, max, n) VALUES(1, ?, 5, 5, 2)`, t0+hourMS)
	want := []aggOut{{t0, 17.5, 90, 4}, {t0 + hourMS, 5, 5, 2}}
	for round := 0; round < 2; round++ {
		if err := st.Rollup1mTo1h(ctx, t0, t0+2*hourMS); err != nil {
			t.Fatal(err)
		}
		if got := readAgg(t, st, "samples_1h"); !reflect.DeepEqual(got, want) {
			t.Fatalf("round %d: samples_1h = %+v", round, got)
		}
	}
}

func TestRollupProbesTo1h(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	mustExec(t, st, `INSERT INTO probes(id, device_id, name, kind, target, created_at) VALUES(1, ?, 'web', 'tcp', 'localhost:80', 0)`, dev)
	mustExec(t, st, `INSERT INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail) VALUES(1, ?, 1, 10, '')`, t0+1000)
	mustExec(t, st, `INSERT INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail) VALUES(1, ?, 0, 0, 'refused')`, t0+2000)
	mustExec(t, st, `INSERT INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail) VALUES(1, ?, 1, 20, '')`, t0+3000)
	for round := 0; round < 2; round++ {
		if err := st.RollupProbesTo1h(ctx, t0, t0+hourMS); err != nil {
			t.Fatal(err)
		}
		var ts, okCount, total int64
		var avg float64
		if err := st.Reader().QueryRow(`SELECT ts, ok_count, total, avg_latency_ms FROM probe_results_1h`).Scan(&ts, &okCount, &total, &avg); err != nil {
			t.Fatal(err)
		}
		if ts != t0 || okCount != 2 || total != 3 || avg != 10 {
			t.Fatalf("round %d: got ts=%d ok=%d total=%d avg=%v", round, ts, okCount, total, avg)
		}
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM probe_results_1h`); n != 1 {
		t.Fatalf("probe_results_1h rows = %d", n)
	}
}

func TestDeleteSamplesBeforeInBatches(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	for id := int64(1); id <= 3; id++ {
		mustExec(t, st, `INSERT INTO series(id, device_id, metric, label) VALUES(?, ?, 'cpu.usage', ?)`, id, dev, id)
		for i := int64(0); i < 50; i++ {
			mustExec(t, st, `INSERT INTO samples_raw(series_id, ts, value) VALUES(?, ?, 1)`, id, t0-100000+i)
		}
		for i := int64(0); i < 5; i++ {
			mustExec(t, st, `INSERT INTO samples_raw(series_id, ts, value) VALUES(?, ?, 1)`, id, t0+i)
		}
	}
	// A batch size that does not divide the per-series counts exercises the
	// "stay on the same series in the next transaction" path.
	n, err := st.DeleteSamplesBefore(ctx, "samples_raw", t0, 7)
	if err != nil || n != 150 {
		t.Fatalf("deleted %d, %v; want 150", n, err)
	}
	if left := queryInt(t, st, `SELECT COUNT(*) FROM samples_raw`); left != 15 {
		t.Fatalf("%d rows left, want 15", left)
	}
	if left := queryInt(t, st, `SELECT COUNT(*) FROM samples_raw WHERE ts < ?`, t0); left != 0 {
		t.Fatalf("%d expired rows left", left)
	}
	if n, err := st.DeleteSamplesBefore(ctx, "samples_raw", t0, 7); err != nil || n != 0 {
		t.Fatalf("second pass deleted %d, %v", n, err)
	}

	mustExec(t, st, `INSERT INTO probes(id, device_id, name, kind, target, created_at) VALUES(1, ?, 'web', 'tcp', 'localhost:80', 0)`, dev)
	mustExec(t, st, `INSERT INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail) VALUES(1, ?, 1, 1, '')`, t0-1)
	mustExec(t, st, `INSERT INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail) VALUES(1, ?, 1, 1, '')`, t0+1)
	if n, err := st.DeleteSamplesBefore(ctx, "probe_results_raw", t0, 20000); err != nil || n != 1 {
		t.Fatalf("probe results deleted %d, %v; want 1", n, err)
	}

	if _, err := st.DeleteSamplesBefore(ctx, "users", t0, 10); err == nil {
		t.Fatal("unknown table must be rejected")
	}
}

func TestDeleteResolvedAlertsAndAudit(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	ins := `INSERT INTO alerts(device_id, key, kind, severity, title, detail, fired_at, resolved_at) VALUES(?, ?, 'metric', 'warning', 't', 'd', ?, ?)`
	mustExec(t, st, ins, dev, "k-firing", t0-1000, nil)
	mustExec(t, st, ins, dev, "k-old-1", t0-1000, t0-10)
	mustExec(t, st, ins, dev, "k-old-2", t0-1000, t0-5)
	mustExec(t, st, ins, dev, "k-recent", t0-1000, t0+10)
	n, err := st.DeleteResolvedAlertsBefore(ctx, t0, 1)
	if err != nil || n != 2 {
		t.Fatalf("alerts deleted %d, %v; want 2", n, err)
	}
	if left := queryInt(t, st, `SELECT COUNT(*) FROM alerts`); left != 2 {
		t.Fatalf("%d alerts left, want 2 (firing + recently resolved)", left)
	}

	for _, at := range []int64{t0 - 2, t0 - 1, t0 + 1} {
		mustExec(t, st, `INSERT INTO audit_log(at, username, ip, action, target, detail) VALUES(?, 'admin', '::1', 'login.ok', '', '{}')`, at)
	}
	n, err = st.DeleteAuditBefore(ctx, t0, 1)
	if err != nil || n != 2 {
		t.Fatalf("audit rows deleted %d, %v; want 2", n, err)
	}
	if left := queryInt(t, st, `SELECT COUNT(*) FROM audit_log`); left != 1 {
		t.Fatalf("%d audit rows left, want 1", left)
	}
}

func TestVacuumIntoIntegrityAndVersion(t *testing.T) {
	st, clk := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	st.AppendSamples([]SamplePoint{{dev, "cpu.usage", "", t0, 1}}) // still buffered

	file := filepath.Join(t.TempDir(), "copy.db")
	if err := st.VacuumInto(ctx, file); err != nil {
		t.Fatal(err)
	}
	if err := st.VacuumInto(ctx, file); err == nil {
		t.Fatal("VACUUM INTO an existing file must fail")
	}
	cp, err := Open(ctx, file, clock.Clock(clk))
	if err != nil {
		t.Fatal(err)
	}
	defer cp.Close()
	if n := queryInt(t, cp, `SELECT COUNT(*) FROM samples_raw`); n != 1 {
		t.Fatalf("snapshot has %d samples; buffered rows must be flushed first", n)
	}

	problems, err := st.IntegrityCheck(ctx)
	if err != nil || len(problems) != 0 {
		t.Fatalf("IntegrityCheck = %v, %v", problems, err)
	}
	if v, err := st.SchemaVersion(ctx); err != nil || int64(v) != latestVersion(t) {
		t.Fatalf("SchemaVersion = %d, %v", v, err)
	}
}

// A window that does not sit on bucket boundaries is widened to whole
// buckets, so a re-run never replaces a complete aggregate with one built
// from part of its bucket.
func TestRollupWidensWindowToWholeBuckets(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	st.AppendSamples([]SamplePoint{
		{dev, "cpu.usage", "", t0 + 10000, 10},
		{dev, "cpu.usage", "", t0 + 50000, 30},
	})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	want := []aggOut{{t0, 20, 30, 2}}
	if err := st.RollupRawTo1m(ctx, t0, t0+minuteMS); err != nil {
		t.Fatal(err)
	}
	if err := st.RollupRawTo1m(ctx, t0+30000, t0+minuteMS); err != nil {
		t.Fatal(err)
	}
	if got := readAgg(t, st, "samples_1m"); !reflect.DeepEqual(got, want) {
		t.Fatalf("samples_1m = %+v, want %+v", got, want)
	}

	if err := st.Rollup1mTo1h(ctx, t0+hourMS/2, t0+hourMS/2+1); err != nil {
		t.Fatal(err)
	}
	if got := readAgg(t, st, "samples_1h"); !reflect.DeepEqual(got, want) {
		t.Fatalf("samples_1h = %+v, want %+v", got, want)
	}
}

// Late raw samples are counted once: re-rolling the window rebuilds the
// bucket from samples_raw instead of adding to the stored aggregate.
func TestRollupLateSampleCountedOnce(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	st.AppendSamples([]SamplePoint{{dev, "cpu.usage", "", t0 + 5000, 10}})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if err := st.RollupRawTo1m(ctx, t0, t0+minuteMS); err != nil {
		t.Fatal(err)
	}
	st.AppendSamples([]SamplePoint{
		{dev, "cpu.usage", "", t0 + 2*minuteMS, 0}, // newer, moves last_ts on
		{dev, "cpu.usage", "", t0 + 1000, 30},      // late, inside the rolled-up minute
	})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	for round := 0; round < 2; round++ {
		if err := st.RollupRawTo1m(ctx, t0, t0+minuteMS); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := readAgg(t, st, "samples_1m"), []aggOut{{t0, 20, 30, 2}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("samples_1m = %+v, want %+v", got, want)
	}
}

// VacuumInto refuses any existing file, even an empty one (which VACUUM INTO
// itself would accept), and leaves it untouched.
func TestVacuumIntoRefusesExistingEmptyFile(t *testing.T) {
	st, _ := openTest(t)
	file := filepath.Join(t.TempDir(), "empty.db")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := st.VacuumInto(context.Background(), file); err == nil {
		t.Fatal("VACUUM INTO an existing empty file must fail")
	}
	if fi, err := os.Stat(file); err != nil || fi.Size() != 0 {
		t.Fatalf("existing file changed: %v, %v", fi, err)
	}
	if err := st.VacuumInto(context.Background(), ""); err == nil {
		t.Fatal("an empty file name must be rejected")
	}
}
