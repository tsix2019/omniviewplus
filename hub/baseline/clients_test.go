package baseline_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/baseline"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// With the real store as its source, the baseline of a per-client series is
// never usable, even with a full four weeks of hourly rows: HourlyAvgAt
// denies client.* metrics. The same rows give an ordinary metric a baseline.
func TestBaselineDeniesClientSeries(t *testing.T) {
	e := hubtest.New(t)
	ctx := context.Background()
	const mac = "a4:83:e7:12:34:56"
	id, err := e.Store.CreateDevice(ctx, "router", "", "hash-router", "")
	if err != nil {
		t.Fatal(err)
	}
	now := e.Clock.Now().UnixMilli()
	e.Store.AppendSamples([]store.SamplePoint{
		{DeviceID: id, Metric: "net.rx_bps", Label: "eth0", TS: now, Value: 1},
		{DeviceID: id, Metric: "client.rx_bps", Label: mac, TS: now, Value: 1},
	})
	if err := e.Store.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.Store.Write(ctx, func(tx *sql.Tx) error {
		for i, ts := range baseline.SlotTimes(now) {
			if _, err := tx.Exec(`INSERT INTO samples_1h(series_id, ts, avg, max, n) SELECT id, ?, ?, ?, 60 FROM series`,
				ts, float64(100+i), float64(100+i)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	c := baseline.NewCache(e.Store, func(string) bool { return false })
	if _, ok, err := c.Get(ctx, id, "net.rx_bps", "eth0", now); err != nil || !ok {
		t.Fatalf("net.rx_bps baseline = %v, %v; the fixture is broken", ok, err)
	}
	if b, ok, err := c.Get(ctx, id, "client.rx_bps", mac, now); err != nil || ok {
		t.Fatalf("client.rx_bps baseline = %+v, %v, %v; want none", b, ok, err)
	}
}
