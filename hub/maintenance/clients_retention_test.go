package maintenance

import (
	"context"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

func TestRetentionDeletesOldClientData(t *testing.T) {
	ctx := context.Background()
	now := time.UnixMilli(1_790_000_000_000)
	clk := clock.NewFake(now)
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	oldID, err := st.CreateDevice(ctx, "router-old", "", "hash-old", "")
	if err != nil {
		t.Fatal(err)
	}
	newID, err := st.CreateDevice(ctx, "router-new", "", "hash-new", "")
	if err != nil {
		t.Fatal(err)
	}
	old := now.Add(-40 * 24 * time.Hour).UnixMilli()
	fresh := now.Add(-time.Hour).UnixMilli()
	st.AppendSamples([]store.SamplePoint{
		{DeviceID: oldID, Metric: "client.rx_total", Label: "a4:83:e7:12:34:56", TS: old, Value: 1},
		{DeviceID: oldID, Metric: "cpu.usage", TS: old, Value: 1},
		{DeviceID: newID, Metric: "client.rx_total", Label: "3c:22:fb:aa:bb:01", TS: fresh, Value: 2},
	})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	// Old rollup rows of the client series in all three tiers, plus an old
	// cpu.usage rollup that only the general retention may touch.
	exec(t, st, `INSERT INTO samples_1m (series_id, ts, avg, max, n)
		SELECT id, ?, 1, 1, 1 FROM series WHERE metric = 'client.rx_total' AND device_id = ?`, old, newID)
	exec(t, st, `INSERT INTO samples_1h (series_id, ts, avg, max, n)
		SELECT id, ?, 1, 1, 1 FROM series WHERE metric = 'client.rx_total' AND device_id = ?`, old, newID)
	exec(t, st, `INSERT INTO samples_1m (series_id, ts, avg, max, n)
		SELECT id, ?, 1, 1, 1 FROM series WHERE metric = 'cpu.usage'`, old)
	// Clients snapshots: one stale, one fresh; plus an ordinary old snapshot.
	exec(t, st, `INSERT INTO device_inventory (device_id, kind, json, updated_at) VALUES (?, 'clients', '{}', ?)`, oldID, old)
	exec(t, st, `INSERT INTO device_inventory (device_id, kind, json, updated_at) VALUES (?, 'clients', '{}', ?)`, newID, fresh)
	exec(t, st, `INSERT INTO device_inventory (device_id, kind, json, updated_at) VALUES (?, 'hardware', '{}', ?)`, oldID, old)

	long := 8760 * time.Hour
	r := newRunner(t, st, clk, func(o *Options) {
		o.RetentionRaw, o.RetentionM1, o.RetentionH1 = long, long, long
		o.RetentionClients = 720 * time.Hour
	})
	if err := r.retention(ctx, now); err != nil {
		t.Fatal(err)
	}
	for q, want := range map[string]int64{
		`SELECT COUNT(*) FROM series WHERE metric LIKE 'client.%' AND device_id = ` + itoa(oldID):               0,
		`SELECT COUNT(*) FROM series WHERE metric LIKE 'client.%' AND device_id = ` + itoa(newID):               1,
		`SELECT COUNT(*) FROM samples_raw r JOIN series s ON s.id = r.series_id WHERE s.metric = 'cpu.usage'`:   1,
		`SELECT COUNT(*) FROM samples_1m r JOIN series s ON s.id = r.series_id WHERE s.metric = 'cpu.usage'`:    1,
		`SELECT COUNT(*) FROM samples_1m r JOIN series s ON s.id = r.series_id WHERE s.metric LIKE 'client.%'`:  0,
		`SELECT COUNT(*) FROM samples_1h r JOIN series s ON s.id = r.series_id WHERE s.metric LIKE 'client.%'`:  0,
		`SELECT COUNT(*) FROM samples_raw r JOIN series s ON s.id = r.series_id WHERE s.metric LIKE 'client.%'`: 1,
		`SELECT COUNT(*) FROM device_inventory WHERE kind = 'clients'`:                                          1,
		`SELECT COUNT(*) FROM device_inventory WHERE kind = 'hardware'`:                                           1,
	} {
		if got := count(t, st, q); got != want {
			t.Errorf("%s = %d, want %d", q, got, want)
		}
	}
	if _, _, err := st.ClientSnapshot(ctx, oldID); err == nil {
		t.Error("the stale clients snapshot survived")
	}
	if _, _, err := st.ClientSnapshot(ctx, newID); err != nil {
		t.Errorf("the fresh clients snapshot was removed: %v", err)
	}
}

func TestRetentionClientsZeroSkipsAndIsIndependent(t *testing.T) {
	ctx := context.Background()
	now := time.UnixMilli(1_790_000_000_000)
	clk := clock.NewFake(now)
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	id, err := st.CreateDevice(ctx, "router", "", "hash-r", "")
	if err != nil {
		t.Fatal(err)
	}
	old := now.Add(-40 * 24 * time.Hour).UnixMilli()
	st.AppendSamples([]store.SamplePoint{{DeviceID: id, Metric: "client.rx_total", Label: "a4:83:e7:12:34:56", TS: old, Value: 1}})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	// RetentionClients 0 skips the step; the 24h raw retention (the default of
	// newRunner) still removes the raw sample but never the series by itself.
	r := newRunner(t, st, clk, nil)
	if err := r.retention(ctx, now); err != nil {
		t.Fatal(err)
	}
	if n := count(t, st, `SELECT COUNT(*) FROM series WHERE metric LIKE 'client.%'`); n != 1 {
		t.Errorf("client series = %d with RetentionClients 0, want 1", n)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
