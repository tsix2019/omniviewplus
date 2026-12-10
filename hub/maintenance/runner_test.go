package maintenance

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

func newRunner(t *testing.T, st *store.Store, clk *clock.Fake, mutate func(o *Options)) *Runner {
	t.Helper()
	o := Options{
		Store: st, Clock: clk, DataDir: t.TempDir(),
		FreeBytes:    func(string) (uint64, error) { return 1 << 40, nil },
		RetentionRaw: 24 * time.Hour, RetentionM1: 168 * time.Hour, RetentionH1: 8760 * time.Hour,
		RetentionAlerts: 2160 * time.Hour, RetentionAudit: 4320 * time.Hour,
	}
	if mutate != nil {
		mutate(&o)
	}
	return New(o)
}

func at(ms int64) time.Time { return time.UnixMilli(ms) }

func exec(t *testing.T, st *store.Store, q string, args ...any) {
	t.Helper()
	err := st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(q, args...)
		return err
	})
	if err != nil {
		t.Fatalf("exec %q: %v", q, err)
	}
}

func count(t *testing.T, st *store.Store, q string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := st.Reader().QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("query %q: %v", q, err)
	}
	return n
}

type agg struct {
	TS       int64
	Avg, Max float64
	N        int64
}

func readAgg(t *testing.T, st *store.Store, table string) []agg {
	t.Helper()
	rows, err := st.Reader().Query(`SELECT ts, avg, max, n FROM ` + table + ` ORDER BY series_id, ts`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []agg
	for rows.Next() {
		var a agg
		if err := rows.Scan(&a.TS, &a.Avg, &a.Max, &a.N); err != nil {
			t.Fatal(err)
		}
		out = append(out, a)
	}
	return out
}

// seed creates a device and commits cpu.usage samples given as (offset from t0 in ms, value) pairs.
func seed(t *testing.T, st *store.Store, pairs ...float64) int64 {
	t.Helper()
	ctx := context.Background()
	dev, err := st.CreateDevice(ctx, "a", "", "hash-a", "")
	if err != nil {
		t.Fatal(err)
	}
	add(t, st, dev, pairs...)
	return dev
}

func add(t *testing.T, st *store.Store, dev int64, pairs ...float64) {
	t.Helper()
	var pts []store.SamplePoint
	for i := 0; i+1 < len(pairs); i += 2 {
		pts = append(pts, store.SamplePoint{DeviceID: dev, Metric: "cpu.usage", TS: t0 + int64(pairs[i]), Value: pairs[i+1]})
	}
	st.AppendSamples(pts)
	if err := st.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestTickRollsUpCompleteMinutesIdempotently(t *testing.T) {
	st, clk := newStore(t)
	ctx := context.Background()
	seed(t, st, 0, 10, 30_000, 30, 60_000, 50, 130_000, 70)
	r := newRunner(t, st, clk, nil)

	now := at(t0 + 2*minuteMS + 10_000)
	want := []agg{{t0, 20, 30, 2}, {t0 + minuteMS, 50, 50, 1}}
	for round := 0; round < 2; round++ {
		if err := r.Tick(ctx, now); err != nil {
			t.Fatal(err)
		}
		if got := readAgg(t, st, "samples_1m"); !reflect.DeepEqual(got, want) {
			t.Fatalf("round %d: samples_1m = %+v (the running minute must not be aggregated)", round, got)
		}
	}
	if v, _, _ := st.GetSetting(ctx, "maint.rollup_1m"); v != strconv.FormatInt(t0+2*minuteMS, 10) {
		t.Fatalf("progress = %s", v)
	}

	if err := r.Tick(ctx, at(t0+3*minuteMS+1000)); err != nil {
		t.Fatal(err)
	}
	want = append(want, agg{t0 + 2*minuteMS, 70, 70, 1})
	if got := readAgg(t, st, "samples_1m"); !reflect.DeepEqual(got, want) {
		t.Fatalf("after the next minute: %+v", got)
	}
}

func TestLateSamplesAreRolledUpAgain(t *testing.T) {
	st, clk := newStore(t)
	ctx := context.Background()
	dev := seed(t, st, 10_000, 10)
	r := newRunner(t, st, clk, nil)
	if err := r.Tick(ctx, at(t0+5*minuteMS)); err != nil {
		t.Fatal(err)
	}
	if got := readAgg(t, st, "samples_1m"); !reflect.DeepEqual(got, []agg{{t0, 10, 10, 1}}) {
		t.Fatalf("before backfill: %+v", got)
	}
	// A reconnecting agent backfills a sample for a minute that is already aggregated.
	add(t, st, dev, 20_000, 30)
	if err := r.Tick(ctx, at(t0+6*minuteMS)); err != nil {
		t.Fatal(err)
	}
	if got := readAgg(t, st, "samples_1m"); !reflect.DeepEqual(got, []agg{{t0, 20, 30, 2}}) {
		t.Fatalf("after backfill: %+v", got)
	}
}

func TestHourlyRollupRunsAfterTheHour(t *testing.T) {
	st, clk := newStore(t)
	ctx := context.Background()
	dev := seed(t, st, 10_000, 10, 40*60_000, 30)
	exec(t, st, `INSERT INTO probes(id, device_id, name, kind, target, created_at) VALUES(1, ?, 'web', 'tcp', 'localhost:80', 0)`, dev)
	exec(t, st, `INSERT INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail) VALUES(1, ?, 1, 8, '')`, t0+1000)
	r := newRunner(t, st, clk, nil)

	if err := r.Tick(ctx, at(t0+59*minuteMS)); err != nil {
		t.Fatal(err)
	}
	if n := count(t, st, `SELECT COUNT(*) FROM samples_1h`) + count(t, st, `SELECT COUNT(*) FROM probe_results_1h`); n != 0 {
		t.Fatalf("%d hourly rows before the hour is complete", n)
	}
	for round := 0; round < 2; round++ {
		if err := r.Tick(ctx, at(t0+hourMS+30_000)); err != nil {
			t.Fatal(err)
		}
		if got := readAgg(t, st, "samples_1h"); !reflect.DeepEqual(got, []agg{{t0, 20, 30, 2}}) {
			t.Fatalf("round %d: samples_1h = %+v", round, got)
		}
		if n := count(t, st, `SELECT COUNT(*) FROM probe_results_1h WHERE ts = ? AND ok_count = 1 AND total = 1`, t0); n != 1 {
			t.Fatalf("round %d: probe_results_1h row missing", round)
		}
	}
}

func TestCatchUpAfterDowntime(t *testing.T) {
	st, clk := newStore(t)
	ctx := context.Background()
	seed(t, st, 10*60_000, 1, 3*3_600_000, 2)
	// The hub last ran at t0 and comes back five and a half hours later.
	if err := st.SetSetting(ctx, "maint.rollup_1m", strconv.FormatInt(t0, 10)); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(ctx, "maint.rollup_1h", strconv.FormatInt(t0, 10)); err != nil {
		t.Fatal(err)
	}
	r := newRunner(t, st, clk, nil)
	now := t0 + 5*hourMS + 30*minuteMS
	if err := r.Tick(ctx, at(now)); err != nil {
		t.Fatal(err)
	}
	if got := readAgg(t, st, "samples_1m"); !reflect.DeepEqual(got, []agg{{t0 + 10*minuteMS, 1, 1, 1}, {t0 + 3*hourMS, 2, 2, 1}}) {
		t.Fatalf("samples_1m = %+v", got)
	}
	if got := readAgg(t, st, "samples_1h"); !reflect.DeepEqual(got, []agg{{t0, 1, 1, 1}, {t0 + 3*hourMS, 2, 2, 1}}) {
		t.Fatalf("samples_1h = %+v", got)
	}
	if v, _, _ := st.GetSetting(ctx, "maint.rollup_1m"); v != strconv.FormatInt(now, 10) {
		t.Fatalf("1m progress = %s, want %d", v, now)
	}
	if v, _, _ := st.GetSetting(ctx, "maint.rollup_1h"); v != strconv.FormatInt(t0+5*hourMS, 10) {
		t.Fatalf("1h progress = %s", v)
	}
}

func TestRetentionRunsEveryFiveMinutes(t *testing.T) {
	st, clk := newStore(t)
	ctx := context.Background()
	dev, _ := st.CreateDevice(ctx, "a", "", "hash-a", "")
	exec(t, st, `INSERT INTO series(id, device_id, metric) VALUES(1, ?, 'cpu.usage')`, dev)
	day := int64(24 * 3_600_000)
	exec(t, st, `INSERT INTO samples_raw(series_id, ts, value) VALUES(1, ?, 1)`, t0-day-hourMS) // expired
	exec(t, st, `INSERT INTO samples_raw(series_id, ts, value) VALUES(1, ?, 1)`, t0-hourMS)     // kept
	exec(t, st, `INSERT INTO samples_1m(series_id, ts, avg, max, n) VALUES(1, ?, 1, 1, 1)`, t0-8*day)
	exec(t, st, `INSERT INTO samples_1m(series_id, ts, avg, max, n) VALUES(1, ?, 1, 1, 1)`, t0-6*day)
	exec(t, st, `INSERT INTO samples_1h(series_id, ts, avg, max, n) VALUES(1, ?, 1, 1, 1)`, t0-366*day)
	exec(t, st, `INSERT INTO samples_1h(series_id, ts, avg, max, n) VALUES(1, ?, 1, 1, 1)`, t0-364*day)
	alert := `INSERT INTO alerts(device_id, key, kind, severity, title, detail, fired_at, resolved_at) VALUES(?, ?, 'metric', 'warning', 't', 'd', ?, ?)`
	exec(t, st, alert, dev, "old", t0-100*day, t0-91*day)
	exec(t, st, alert, dev, "recent", t0-100*day, t0-89*day)
	exec(t, st, alert, dev, "firing", t0-100*day, nil)
	audit := `INSERT INTO audit_log(at, username, ip, action, target, detail) VALUES(?, 'admin', '::1', 'login.ok', '', '{}')`
	exec(t, st, audit, t0-181*day)
	exec(t, st, audit, t0-179*day)

	r := newRunner(t, st, clk, nil)
	if err := r.Tick(ctx, at(t0)); err != nil {
		t.Fatal(err)
	}
	for table, want := range map[string]int64{"samples_raw": 1, "samples_1m": 1, "samples_1h": 1, "alerts": 2, "audit_log": 1} {
		if n := count(t, st, `SELECT COUNT(*) FROM `+table); n != want {
			t.Errorf("%s: %d rows left, want %d", table, n, want)
		}
	}

	// Retention is not due again until five minutes have passed.
	exec(t, st, `INSERT INTO samples_raw(series_id, ts, value) VALUES(1, ?, 1)`, t0-2*day)
	if err := r.Tick(ctx, at(t0+minuteMS)); err != nil {
		t.Fatal(err)
	}
	if n := count(t, st, `SELECT COUNT(*) FROM samples_raw`); n != 2 {
		t.Fatalf("retention ran too early: %d rows", n)
	}
	if err := r.Tick(ctx, at(t0+5*minuteMS)); err != nil {
		t.Fatal(err)
	}
	if n := count(t, st, `SELECT COUNT(*) FROM samples_raw`); n != 1 {
		t.Fatalf("retention did not run after five minutes: %d rows", n)
	}
}

func TestDiskGuardPausesAndResumes(t *testing.T) {
	st, clk := newStore(t)
	ctx := context.Background()
	free := uint64(100 << 20)
	var freeErr error
	r := newRunner(t, st, clk, func(o *Options) {
		o.MinFreeMB = 200
		o.FreeBytes = func(string) (uint64, error) { return free, freeErr }
	})
	if err := r.Tick(ctx, at(t0)); err != nil {
		t.Fatal(err)
	}
	if !st.SampleWritesPaused() {
		t.Fatal("100 MB free with min_free_mb=200 must pause sample writes")
	}
	freeErr = errors.New("statfs failed")
	if err := r.Tick(ctx, at(t0+minuteMS)); err == nil {
		t.Fatal("a failing free-space check must be reported")
	}
	if !st.SampleWritesPaused() {
		t.Fatal("a failed check must not change the state")
	}
	free, freeErr = 1<<30, nil
	if err := r.Tick(ctx, at(t0+2*minuteMS)); err != nil {
		t.Fatal(err)
	}
	if st.SampleWritesPaused() {
		t.Fatal("writes must resume once space is back")
	}
}

func TestScheduledBackups(t *testing.T) {
	st, clk := newStore(t)
	ctx := context.Background()
	dir := t.TempDir()
	opts := func(o *Options) {
		o.BackupDir, o.BackupInterval, o.BackupKeep = dir, 24*time.Hour, 2
	}
	r := newRunner(t, st, clk, opts)
	names := func() []string {
		list, err := ListBackups(dir)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, b := range list {
			out = append(out, b.Name)
		}
		return out
	}
	tick := func(r *Runner) {
		t.Helper()
		if err := r.Tick(ctx, clk.Now()); err != nil {
			t.Fatal(err)
		}
	}

	tick(r) // no backup yet: take one immediately
	clk.Advance(time.Hour)
	tick(r) // not due
	if got := names(); !reflect.DeepEqual(got, []string{"ovp-20270115-080000.db"}) {
		t.Fatalf("after 1h: %v", got)
	}
	clk.Advance(23 * time.Hour)
	tick(r)
	clk.Advance(24 * time.Hour)
	tick(r)
	if got := names(); !reflect.DeepEqual(got, []string{"ovp-20270117-080000.db", "ovp-20270116-080000.db"}) {
		t.Fatalf("after 3 days with keep=2: %v", got)
	}

	// A restarted hub looks at the newest file instead of backing up again.
	clk.Advance(time.Hour)
	tick(newRunner(t, st, clk, opts))
	if got := names(); len(got) != 2 || got[0] != "ovp-20270117-080000.db" {
		t.Fatalf("restart must not trigger a backup: %v", got)
	}
}

func TestRunStopsWhenContextEnds(t *testing.T) {
	st, clk := newStore(t)
	r := newRunner(t, st, clk, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	go func() {
		r.Run(ctx)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second): // watchdog only; Run returns immediately
		t.Fatal("Run did not return after its context was cancelled")
	}
}

func TestRerollNeverRebuildsBucketsRetentionHasTrimmed(t *testing.T) {
	st, clk := newStore(t)
	ctx := context.Background()
	dev := seed(t, st, 10_000, 10, 40_000, 30, 40*60_000, 50)
	exec(t, st, `INSERT INTO probes(id, device_id, name, kind, target, created_at) VALUES(1, ?, 'web', 'tcp', 'localhost:80', 0)`, dev)
	exec(t, st, `INSERT INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail) VALUES(1, ?, 1, 8, '')`, t0+10_000)
	exec(t, st, `INSERT INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail) VALUES(1, ?, 0, 0, '')`, t0+40*minuteMS)
	if err := newRunner(t, st, clk, nil).Tick(ctx, at(t0+hourMS+30_000)); err != nil {
		t.Fatal(err)
	}
	want1m := []agg{{t0, 20, 30, 2}, {t0 + 40*minuteMS, 50, 50, 1}}
	want1h := []agg{{t0, 30, 50, 3}}
	check := func(stage string) {
		t.Helper()
		if got := readAgg(t, st, "samples_1m"); !reflect.DeepEqual(got, want1m) {
			t.Fatalf("%s: samples_1m = %+v, want %+v", stage, got, want1m)
		}
		if got := readAgg(t, st, "samples_1h"); !reflect.DeepEqual(got, want1h) {
			t.Fatalf("%s: samples_1h = %+v, want %+v", stage, got, want1h)
		}
		if n := count(t, st, `SELECT COUNT(*) FROM probe_results_1h WHERE probe_id = 1 AND ts = ? AND ok_count = 1 AND total = 2`, t0); n != 1 {
			t.Fatalf("%s: probe_results_1h for hour t0 is not the complete 1/2 aggregate", stage)
		}
	}
	check("complete aggregates")

	// The raw retention cutoff (24h) now falls 30 s into minute t0 (and into
	// hour t0), and retention has already removed the raw rows before it.
	// Progress pointing back at t0 must not rebuild those buckets from the
	// rows that are left.
	exec(t, st, `DELETE FROM samples_raw WHERE ts < ?`, t0+30_000)
	exec(t, st, `DELETE FROM probe_results_raw WHERE ts < ?`, t0+30_000)
	for _, k := range []string{keyRollup1m, keyRollupProbes} {
		if err := st.SetSetting(ctx, k, strconv.FormatInt(t0, 10)); err != nil {
			t.Fatal(err)
		}
	}
	if err := newRunner(t, st, clk, nil).Tick(ctx, at(t0+24*hourMS+30_000)); err != nil {
		t.Fatal(err)
	}
	check("raw cutoff inside the first bucket")

	// Same for the 1-minute tier: the 168h cutoff falls 30 min into hour t0.
	exec(t, st, `DELETE FROM samples_1m WHERE ts < ?`, t0+30*minuteMS)
	if err := st.SetSetting(ctx, keyRollup1h, strconv.FormatInt(t0, 10)); err != nil {
		t.Fatal(err)
	}
	if err := newRunner(t, st, clk, nil).Tick(ctx, at(t0+168*hourMS+30*minuteMS)); err != nil {
		t.Fatal(err)
	}
	if got := readAgg(t, st, "samples_1h"); !reflect.DeepEqual(got, want1h) {
		t.Fatalf("1m cutoff inside hour t0: samples_1h = %+v, want %+v", got, want1h)
	}
}

type window struct{ From, To int64 }

// recordWindows wraps a rollup so the test sees every window it is called with.
func recordWindows(dst *[]window, fn rollupFunc) rollupFunc {
	return func(ctx context.Context, from, to int64) error {
		*dst = append(*dst, window{from, to})
		return fn(ctx, from, to)
	}
}

func checkWindows(t *testing.T, name string, got []window, from, to, maxLen int64) {
	t.Helper()
	if len(got) == 0 {
		t.Fatalf("%s: no rollup calls", name)
	}
	if got[0].From != from || got[len(got)-1].To != to {
		t.Fatalf("%s: windows cover [%d, %d), want [%d, %d)", name, got[0].From, got[len(got)-1].To, from, to)
	}
	for i, w := range got {
		if w.To <= w.From || w.To-w.From > maxLen {
			t.Fatalf("%s: window %d = %+v is empty or longer than %d ms", name, i, w, maxLen)
		}
		if i > 0 && w.From != got[i-1].To {
			t.Fatalf("%s: window %d = %+v does not continue %+v", name, i, w, got[i-1])
		}
	}
}

func TestCatchUpRunsInBoundedWindows(t *testing.T) {
	st, clk := newStore(t)
	ctx := context.Background()
	for _, k := range []string{keyRollup1m, keyRollup1h, keyRollupProbes} {
		if err := st.SetSetting(ctx, k, strconv.FormatInt(t0, 10)); err != nil {
			t.Fatal(err)
		}
	}
	r := newRunner(t, st, clk, nil)
	var raw, m1, probes []window
	r.rollRaw = recordWindows(&raw, r.rollRaw)
	r.roll1m = recordWindows(&m1, r.roll1m)
	r.rollProbes = recordWindows(&probes, r.rollProbes)

	// Three days of downtime. Raw data older than 24h is gone, so the tiers
	// built from raw rows restart at the first whole bucket inside the
	// retention window.
	now := t0 + 72*hourMS + 30*minuteMS
	if err := r.Tick(ctx, at(now)); err != nil {
		t.Fatal(err)
	}
	checkWindows(t, "raw -> 1m", raw, t0+48*hourMS+30*minuteMS, now, hourMS)
	checkWindows(t, "1m -> 1h", m1, t0, t0+72*hourMS, 24*hourMS)
	checkWindows(t, "probes -> 1h", probes, t0+49*hourMS, t0+72*hourMS, 24*hourMS)
	if len(raw) != 24 || len(m1) != 3 {
		t.Fatalf("%d raw windows and %d 1m windows, want 24 and 3", len(raw), len(m1))
	}
}

func TestFailingStepDoesNotStopTheOthers(t *testing.T) {
	st, clk := newStore(t)
	ctx := context.Background()
	dev := seed(t, st, 10_000, 10, 40*60_000, 30)
	exec(t, st, `INSERT INTO probes(id, device_id, name, kind, target, created_at) VALUES(1, ?, 'web', 'tcp', 'localhost:80', 0)`, dev)
	exec(t, st, `INSERT INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail) VALUES(1, ?, 1, 8, '')`, t0+1000)
	dir := t.TempDir()
	r := newRunner(t, st, clk, func(o *Options) {
		o.BackupDir, o.BackupInterval, o.BackupKeep = dir, time.Hour, 5
	})
	clk.Advance(30 * time.Minute)
	if err := r.Tick(ctx, clk.Now()); err != nil { // minutes before t0+30m are aggregated
		t.Fatal(err)
	}

	// The raw rollup then fails for three hours.
	boom := errors.New("boom")
	rollRaw := r.rollRaw
	r.rollRaw = func(context.Context, int64, int64) error { return boom }
	exec(t, st, `INSERT INTO audit_log(at, username, ip, action, target, detail) VALUES(?, 'admin', '::1', 'login.ok', '', '{}')`, t0-181*24*hourMS)
	clk.Advance(2*time.Hour + 30*time.Minute + 30*time.Second)
	if err := r.Tick(ctx, clk.Now()); !errors.Is(err, boom) {
		t.Fatalf("Tick error = %v, want the rollup failure", err)
	}
	if n := count(t, st, `SELECT COUNT(*) FROM probe_results_1h WHERE ts = ?`, t0); n != 1 {
		t.Fatal("the probe rollup must run although the raw rollup failed")
	}
	if n := count(t, st, `SELECT COUNT(*) FROM audit_log`); n != 0 {
		t.Fatal("retention must run although the raw rollup failed")
	}
	if list, err := ListBackups(dir); err != nil || len(list) != 2 {
		t.Fatalf("the scheduled backup must run although the raw rollup failed: %v, %v", list, err)
	}
	// Hour t0 is complete by the clock, but its minutes after t0+30m are not
	// aggregated. Rolling it up now would build it from part of its data,
	// and as it is more than two hours old it would never be redone.
	if n := count(t, st, `SELECT COUNT(*) FROM samples_1h`); n != 0 {
		t.Fatalf("%d hourly rows built from incomplete 1-minute data", n)
	}

	r.rollRaw = rollRaw
	clk.Advance(time.Minute)
	if err := r.Tick(ctx, clk.Now()); err != nil {
		t.Fatal(err)
	}
	if got := readAgg(t, st, "samples_1h"); !reflect.DeepEqual(got, []agg{{t0, 20, 30, 2}}) {
		t.Fatalf("after recovery: samples_1h = %+v", got)
	}
}

func TestDiskGuardHysteresis(t *testing.T) {
	st, clk := newStore(t)
	ctx := context.Background()
	var freeMB uint64
	r := newRunner(t, st, clk, func(o *Options) {
		o.MinFreeMB = 200
		o.FreeBytes = func(string) (uint64, error) { return freeMB << 20, nil }
	})
	now := t0
	for _, step := range []struct {
		freeMB uint64
		paused bool
	}{
		{300, false},
		{199, true},
		{220, true}, // back above the threshold, but not by the margin
		{249, true},
		{250, false}, // threshold plus margin: resume
		{210, false}, // still above the threshold: keep writing
		{150, true},
	} {
		freeMB = step.freeMB
		if err := r.Tick(ctx, at(now)); err != nil {
			t.Fatal(err)
		}
		if got := st.SampleWritesPaused(); got != step.paused {
			t.Fatalf("%d MB free: paused = %v, want %v", step.freeMB, got, step.paused)
		}
		now += minuteMS
	}
}

func TestFailedBackupIsRetriedLater(t *testing.T) {
	st, clk := newStore(t)
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "backups")
	if err := os.WriteFile(dir, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := newRunner(t, st, clk, func(o *Options) {
		o.BackupDir, o.BackupInterval, o.BackupKeep = dir, 24*time.Hour, 2
	})
	if err := r.Tick(ctx, clk.Now()); err == nil {
		t.Fatal("a failed backup must be reported")
	}
	if v, ok, _ := st.GetSetting(ctx, keyRollup1m); !ok || v != strconv.FormatInt(t0, 10) {
		t.Fatalf("rollup progress = %q, %v: the other steps must still run", v, ok)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	clk.Advance(time.Minute)
	if err := r.Tick(ctx, clk.Now()); err != nil {
		t.Fatal(err)
	}
	if list, _ := ListBackups(dir); len(list) != 0 {
		t.Fatalf("backup retried a minute after a failure: %v", list)
	}
	clk.Advance(backupRetryDelay - time.Minute)
	if err := r.Tick(ctx, clk.Now()); err != nil {
		t.Fatal(err)
	}
	if list, _ := ListBackups(dir); len(list) != 1 {
		t.Fatalf("backup not retried after %v: %v", backupRetryDelay, list)
	}
}

func TestRunTicksAtStartAndNeverOverlaps(t *testing.T) {
	st, clk := newStore(t)
	started := make(chan struct{})
	release := make(chan struct{})
	r := newRunner(t, st, clk, func(o *Options) {
		o.MinFreeMB = 1
		o.FreeBytes = func(string) (uint64, error) { // the first step of every Tick
			started <- struct{}{}
			<-release
			return 1 << 40, nil
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		r.Run(ctx)
		close(done)
	}()

	<-started // the catch-up Tick runs right away
	// Five tick periods pass while the first Tick is still busy. The next
	// Tick must wait for it to return, and the missed ticks collapse into one.
	clk.Advance(5 * tickEvery)
	release <- struct{}{}
	<-started
	cancel()
	release <- struct{}{}
	// A third Tick would block on started forever and trip the watchdog.
	select {
	case <-done:
	case <-time.After(10 * time.Second): // watchdog only
		t.Fatal("Run kept ticking after its context was cancelled")
	}
}
