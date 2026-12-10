package store

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

func TestAppendFlushAndLatest(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	st.AppendSamples([]SamplePoint{
		{dev, "cpu.usage", "", t0, 10},
		{dev, "cpu.usage", "", t0 + 1000, 20},
		{dev, "disk.usage", "/data", t0 + 1000, 70},
		{dev, "disk.usage", "/", t0 + 1000, 55},
	})
	if _, ok := st.LatestValue(dev, "cpu.usage", ""); ok {
		t.Fatal("the cache must only change once the batch is committed")
	}
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM samples_raw`); n != 4 {
		t.Fatalf("samples_raw = %d, want 4", n)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM series`); n != 3 {
		t.Fatalf("series = %d, want 3", n)
	}
	if got, ok := st.LatestValue(dev, "cpu.usage", ""); !ok || got != (Latest{"cpu.usage", "", t0 + 1000, 20}) {
		t.Fatalf("LatestValue = %+v, %v", got, ok)
	}
	wantLabels := []Latest{{"disk.usage", "/", t0 + 1000, 55}, {"disk.usage", "/data", t0 + 1000, 70}}
	if got := st.LatestLabels(dev, "disk.usage"); !reflect.DeepEqual(got, wantLabels) {
		t.Fatalf("LatestLabels = %+v", got)
	}
	if got := st.LatestLabels(dev, "net.rx_bps"); len(got) != 0 {
		t.Fatalf("LatestLabels for unknown metric = %+v", got)
	}
	all, err := st.LatestByDevice(ctx, dev)
	if err != nil {
		t.Fatal(err)
	}
	wantAll := append([]Latest{{"cpu.usage", "", t0 + 1000, 20}}, wantLabels...)
	if !reflect.DeepEqual(all, wantAll) {
		t.Fatalf("LatestByDevice = %+v", all)
	}
	if n := queryInt(t, st, `SELECT last_ts FROM series WHERE metric = 'cpu.usage'`); n != t0+1000 {
		t.Fatalf("series.last_ts = %d", n)
	}
}

func TestBatchThresholds(t *testing.T) {
	st, clk := openTest(t)
	dev := mustDevice(t, st, "a")
	mk := func(n int, base int64) []SamplePoint {
		out := make([]SamplePoint, n)
		for i := range out {
			out[i] = SamplePoint{dev, "cpu.usage", "", base + int64(i), float64(i)}
		}
		return out
	}
	// Any Write goes through the writer goroutine, which checks the
	// thresholds first, so it doubles as a synchronisation point.
	sync := func() { mustExec(t, st, `SELECT 1`) }
	count := func() int64 { return queryInt(t, st, `SELECT COUNT(*) FROM samples_raw`) }

	st.AppendSamples(mk(batchMax-1, t0))
	sync()
	if n := count(); n != 0 {
		t.Fatalf("committed %d rows below both thresholds", n)
	}
	clk.Advance(flushInterval)
	sync()
	if n := count(); n != batchMax-1 {
		t.Fatalf("age threshold: %d rows, want %d", n, batchMax-1)
	}
	st.AppendSamples(mk(batchMax, t0+100000))
	sync()
	if n := count(); n != 2*batchMax-1 {
		t.Fatalf("size threshold: %d rows, want %d", n, 2*batchMax-1)
	}
}

func TestCloseFlushesAndCacheReloads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ovp.db")
	clk := clock.NewFake(time.UnixMilli(t0))
	st, err := Open(context.Background(), path, clk)
	if err != nil {
		t.Fatal(err)
	}
	dev := mustDevice(t, st, "a")
	st.AppendSamples([]SamplePoint{{dev, "mem.usage", "", t0, 42}})
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st, err = Open(context.Background(), path, clk)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if got, ok := st.LatestValue(dev, "mem.usage", ""); !ok || got.Value != 42 || got.TS != t0 {
		t.Fatalf("after reopen LatestValue = %+v, %v", got, ok)
	}
}

func TestSeriesLimitPerDevice(t *testing.T) {
	st, _ := openTest(t)
	dev := mustDevice(t, st, "a")
	pts := make([]SamplePoint, maxSeriesPerDevice+1)
	for i := range pts {
		pts[i] = SamplePoint{dev, "disk.usage", fmt.Sprintf("/mnt/%d", i), t0, 1}
	}
	st.AppendSamples(pts)
	if err := st.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	st.AppendSamples([]SamplePoint{{dev, "disk.usage", "/one-more", t0, 1}})
	if err := st.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM series`); n != maxSeriesPerDevice {
		t.Fatalf("series = %d, want %d", n, maxSeriesPerDevice)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM samples_raw`); n != maxSeriesPerDevice {
		t.Fatalf("samples_raw = %d, want %d", n, maxSeriesPerDevice)
	}
}

func TestSamplesForUnknownDeviceAreDropped(t *testing.T) {
	st, _ := openTest(t)
	st.AppendSamples([]SamplePoint{{999, "cpu.usage", "", t0, 1}})
	if err := st.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM series`) + queryInt(t, st, `SELECT COUNT(*) FROM samples_raw`); n != 0 {
		t.Fatalf("%d rows written for a device that does not exist", n)
	}
}

func TestPausedDropsSamplesButKeepsLastSeen(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	st.SetSampleWritesPaused(true)
	if !st.SampleWritesPaused() {
		t.Fatal("SampleWritesPaused = false")
	}
	st.AppendSamples([]SamplePoint{{dev, "cpu.usage", "", t0, 1}})
	st.TouchDevice(dev, t0+5000)
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM samples_raw`); n != 0 {
		t.Fatalf("samples_raw = %d while paused", n)
	}
	if n := queryInt(t, st, `SELECT last_seen FROM devices WHERE id = ?`, dev); n != t0+5000 {
		t.Fatalf("last_seen = %d, want %d", n, t0+5000)
	}
	st.SetSampleWritesPaused(false)
	st.AppendSamples([]SamplePoint{{dev, "cpu.usage", "", t0 + 1000, 2}})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM samples_raw`); n != 1 {
		t.Fatalf("samples_raw = %d after resume, want 1", n)
	}
}

func TestTouchDeviceKeepsMaximum(t *testing.T) {
	st, _ := openTest(t)
	dev := mustDevice(t, st, "a")
	st.TouchDevice(dev, t0+200)
	st.TouchDevice(dev, t0+100)
	if err := st.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	st.TouchDevice(dev, t0+50)
	if err := st.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := queryInt(t, st, `SELECT last_seen FROM devices WHERE id = ?`, dev); n != t0+200 {
		t.Fatalf("last_seen = %d, want %d", n, t0+200)
	}
}

func TestOlderSampleDoesNotRegressLatest(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	st.AppendSamples([]SamplePoint{{dev, "cpu.usage", "", t0 + 60000, 80}})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	// A backfilled report arrives later with an older timestamp.
	st.AppendSamples([]SamplePoint{{dev, "cpu.usage", "", t0, 5}})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.LatestValue(dev, "cpu.usage", ""); got.TS != t0+60000 || got.Value != 80 {
		t.Fatalf("LatestValue = %+v", got)
	}
	var ts int64
	var v float64
	if err := st.Reader().QueryRow(`SELECT last_ts, last_value FROM series`).Scan(&ts, &v); err != nil {
		t.Fatal(err)
	}
	if ts != t0+60000 || v != 80 {
		t.Fatalf("series row = %d, %v", ts, v)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM samples_raw`); n != 2 {
		t.Fatalf("samples_raw = %d, want 2 (the old sample is still stored)", n)
	}
}

func TestStaleCacheHealsAfterDeviceDeletion(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	st.AppendSamples([]SamplePoint{{dev, "cpu.usage", "", t0, 1}})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	// Deleted behind the cache's back; ForgetDevice is deliberately not called.
	mustExec(t, st, `DELETE FROM devices WHERE id = ?`, dev)
	st.AppendSamples([]SamplePoint{{dev, "cpu.usage", "", t0 + 1000, 2}})
	if err := st.Flush(ctx); err != nil {
		t.Fatalf("flush with a stale series id must not fail: %v", err)
	}
	if _, ok := st.LatestValue(dev, "cpu.usage", ""); ok {
		t.Fatal("stale cache entry was not evicted")
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM samples_raw`); n != 0 {
		t.Fatalf("samples_raw = %d, want 0", n)
	}
	// The same id comes back (SQLite reuses the highest rowid).
	mustExec(t, st, `INSERT INTO devices(id, name, token_hash, created_at) VALUES(?, 'b', 'hash-b', ?)`, dev, t0)
	st.AppendSamples([]SamplePoint{{dev, "cpu.usage", "", t0 + 2000, 3}})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if got, ok := st.LatestValue(dev, "cpu.usage", ""); !ok || got.Value != 3 {
		t.Fatalf("LatestValue after re-create = %+v, %v", got, ok)
	}
}

func TestForgetDevice(t *testing.T) {
	st, _ := openTest(t)
	dev := mustDevice(t, st, "a")
	st.AppendSamples([]SamplePoint{{dev, "cpu.usage", "", t0, 1}})
	if err := st.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	st.ForgetDevice(dev)
	if _, ok := st.LatestValue(dev, "cpu.usage", ""); ok {
		t.Fatal("ForgetDevice left the cache entry in place")
	}
}

func TestTakeRawDirtyMin(t *testing.T) {
	st, _ := openTest(t)
	dev := mustDevice(t, st, "a")
	if _, ok := st.TakeRawDirtyMin(); ok {
		t.Fatal("nothing written yet")
	}
	st.AppendSamples([]SamplePoint{{dev, "cpu.usage", "", t0 + 5000, 1}, {dev, "cpu.usage", "", t0 + 1000, 2}})
	if err := st.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ts, ok := st.TakeRawDirtyMin(); !ok || ts != t0+1000 {
		t.Fatalf("TakeRawDirtyMin = %d, %v", ts, ok)
	}
	if _, ok := st.TakeRawDirtyMin(); ok {
		t.Fatal("the mark must reset after it is taken")
	}
}

func TestReusedSeriesIDIsNotUpdated(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	a := mustDevice(t, st, "a")
	b := mustDevice(t, st, "b")
	st.AppendSamples([]SamplePoint{{a, "cpu.usage", "", t0, 1}})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	old := queryInt(t, st, `SELECT id FROM series WHERE device_id = ?`, a)
	// The series is deleted behind the cache's back (ForgetDevice is not
	// called) and its id is handed to a series of another device.
	mustExec(t, st, `DELETE FROM samples_raw WHERE series_id = ?`, old)
	mustExec(t, st, `DELETE FROM series WHERE id = ?`, old)
	mustExec(t, st, `INSERT INTO series(id, device_id, metric, label, last_ts, last_value) VALUES(?, ?, 'mem.usage', '', ?, 33)`, old, b, t0+500)
	mustExec(t, st, `INSERT INTO samples_raw(series_id, ts, value) VALUES(?, ?, 33)`, old, t0+500)

	st.AppendSamples([]SamplePoint{{a, "cpu.usage", "", t0 + 1000, 7}})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	var ts int64
	var v float64
	if err := st.Reader().QueryRow(`SELECT last_ts, last_value FROM series WHERE id = ?`, old).Scan(&ts, &v); err != nil {
		t.Fatal(err)
	}
	if ts != t0+500 || v != 33 {
		t.Fatalf("the series that reused the id was changed: last_ts = %d, last_value = %v", ts, v)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM samples_raw WHERE series_id = ?`, old); n != 1 {
		t.Fatalf("samples_raw rows of the reused id = %d, want 1", n)
	}
	if n := queryInt(t, st, `SELECT ts FROM samples_raw WHERE series_id = ?`, old); n != t0+500 {
		t.Fatalf("samples_raw row of the reused id has ts %d", n)
	}
	id := queryInt(t, st, `SELECT id FROM series WHERE device_id = ? AND metric = 'cpu.usage'`, a)
	if id == old {
		t.Fatal("the old key was not given a new series")
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM samples_raw WHERE series_id = ?`, id); n != 1 {
		t.Fatalf("samples_raw rows of the new series = %d, want 1", n)
	}
	if got, ok := st.LatestValue(a, "cpu.usage", ""); !ok || got != (Latest{"cpu.usage", "", t0 + 1000, 7}) {
		t.Fatalf("LatestValue = %+v, %v", got, ok)
	}
}

func TestForgetDeviceReloadsExistingSeries(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	st.AppendSamples([]SamplePoint{
		{dev, "cpu.usage", "", t0 + 60000, 80},
		{dev, "mem.usage", "", t0, 40},
		{dev, "disk.usage", "/", t0, 55},
	})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	st.ForgetDevice(dev)
	// One existing series (with an older, backfilled point) and one new one.
	st.AppendSamples([]SamplePoint{{dev, "cpu.usage", "", t0, 5}, {dev, "net.rx_bps", "", t0, 1000}})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	st.b.cmu.RLock()
	n := len(st.b.cache[dev])
	st.b.cmu.RUnlock()
	if n != 4 {
		t.Fatalf("cached series = %d, want 4 (all of them count against the cap)", n)
	}
	if got, ok := st.LatestValue(dev, "mem.usage", ""); !ok || got != (Latest{"mem.usage", "", t0, 40}) {
		t.Fatalf("untouched series: LatestValue = %+v, %v", got, ok)
	}
	if got, ok := st.LatestValue(dev, "cpu.usage", ""); !ok || got != (Latest{"cpu.usage", "", t0 + 60000, 80}) {
		t.Fatalf("existing series regressed: LatestValue = %+v, %v", got, ok)
	}
	if got, ok := st.LatestValue(dev, "net.rx_bps", ""); !ok || got != (Latest{"net.rx_bps", "", t0, 1000}) {
		t.Fatalf("new series: LatestValue = %+v, %v", got, ok)
	}
}

func TestSeriesLimitCountsExistingSeriesAfterForget(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	pts := make([]SamplePoint, maxSeriesPerDevice)
	for i := range pts {
		pts[i] = SamplePoint{dev, "disk.usage", fmt.Sprintf("/mnt/%d", i), t0, 1}
	}
	st.AppendSamples(pts)
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	st.ForgetDevice(dev)
	st.AppendSamples([]SamplePoint{{dev, "disk.usage", "/mnt/0", t0 + 1000, 2}, {dev, "disk.usage", "/one-more", t0, 1}})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM series`); n != maxSeriesPerDevice {
		t.Fatalf("series = %d, want %d", n, maxSeriesPerDevice)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM samples_raw`); n != maxSeriesPerDevice+1 {
		t.Fatalf("samples_raw = %d, want %d", n, maxSeriesPerDevice+1)
	}
	if got, ok := st.LatestValue(dev, "disk.usage", "/mnt/0"); !ok || got.TS != t0+1000 || got.Value != 2 {
		t.Fatalf("LatestValue = %+v, %v", got, ok)
	}
}

func TestFailedCommitLeavesCacheAndDirtyMarkUnchanged(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "a")
	st.AppendSamples([]SamplePoint{{dev, "cpu.usage", "", t0, 10}})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	st.TakeRawDirtyMin() // reset the mark
	mustExec(t, st, `CREATE TRIGGER fail_raw BEFORE INSERT ON samples_raw BEGIN SELECT RAISE(ABORT, 'injected failure'); END`)

	st.AppendSamples([]SamplePoint{{dev, "cpu.usage", "", t0 + 1000, 20}, {dev, "mem.usage", "", t0 + 1000, 30}})
	if err := st.Flush(ctx); err == nil {
		t.Fatal("Flush succeeded although the commit was made to fail")
	}
	if got, ok := st.LatestValue(dev, "cpu.usage", ""); !ok || got != (Latest{"cpu.usage", "", t0, 10}) {
		t.Fatalf("cache changed by a failed commit: LatestValue = %+v, %v", got, ok)
	}
	if got, ok := st.LatestValue(dev, "mem.usage", ""); ok {
		t.Fatalf("series of a failed commit was cached: %+v", got)
	}
	if ts, ok := st.TakeRawDirtyMin(); ok {
		t.Fatalf("dirty mark set by a failed commit: %d", ts)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM series`); n != 1 {
		t.Fatalf("series = %d after rollback, want 1", n)
	}
	if n := queryInt(t, st, `SELECT last_ts FROM series`); n != t0 {
		t.Fatalf("series.last_ts = %d after rollback, want %d", n, t0)
	}

	// The failed batch was dropped, not kept for a retry.
	mustExec(t, st, `DROP TRIGGER fail_raw`)
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM samples_raw`); n != 1 {
		t.Fatalf("samples_raw = %d, want 1", n)
	}
	if _, ok := st.TakeRawDirtyMin(); ok {
		t.Fatal("dirty mark set without a committed sample")
	}
}
