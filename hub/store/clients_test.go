package store_test

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/store"
)

const (
	macA = "a4:83:e7:12:34:56"
	macB = "3c:22:fb:aa:bb:01"
)

func clientEnv(t *testing.T) (*hubtest.Env, int64, int64) {
	t.Helper()
	ctx := context.Background()
	env := hubtest.New(t)
	id, err := env.Store.CreateDevice(ctx, "router", "", "hash-router-1", "")
	if err != nil {
		t.Fatal(err)
	}
	now := env.Clock.Now().UnixMilli()
	env.Store.AppendSamples([]store.SamplePoint{
		{DeviceID: id, Metric: "cpu.usage", TS: now, Value: 7},
		{DeviceID: id, Metric: "client.rx_bps", Label: macA, TS: now, Value: 1e6},
		{DeviceID: id, Metric: "client.rx_total", Label: macA, TS: now, Value: 7e8},
	})
	if err := env.Store.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	snap := `{"clients":[{"mac":"` + macA + `","ip":"192.168.1.23","hostname":"alice-iphone"}],"total":1}`
	if err := env.Store.SaveInventory(ctx, id, "clients", []byte(snap)); err != nil {
		t.Fatalf("SaveInventory(clients) = %v; migration C missing?", err)
	}
	return env, id, now
}

func TestGenericReadersExcludeClientData(t *testing.T) {
	ctx := context.Background()
	env, id, now := clientEnv(t)
	st := env.Store

	latest, err := st.LatestByDevice(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(latest) != 1 || latest[0].Metric != "cpu.usage" {
		t.Errorf("LatestByDevice = %+v; want cpu.usage only", latest)
	}
	if _, ok := st.LatestValue(id, "client.rx_bps", macA); ok {
		t.Error("LatestValue returned a client metric")
	}
	if _, ok := st.LatestValue(id, "cpu.usage", ""); !ok {
		t.Error("LatestValue lost cpu.usage")
	}
	if l := st.LatestLabels(id, "client.rx_bps"); len(l) != 0 {
		t.Errorf("LatestLabels = %+v", l)
	}
	data, err := st.QueryRange(ctx, []int64{id}, []string{"client.rx_bps", "cpu.usage"}, nil, now-60_000, now+1)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 1 || data[0].Metric != "cpu.usage" {
		t.Errorf("QueryRange = %+v; want cpu.usage only", data)
	}
	if data, _ := st.QueryRange(ctx, []int64{id}, []string{"client.rx_bps"}, nil, now-60_000, now+1); len(data) != 0 {
		t.Errorf("QueryRange(client.rx_bps) = %+v", data)
	}
	mac := macA
	if data, _ := st.QueryRange(ctx, []int64{id}, []string{"client.rx_bps"}, &mac, now-60_000, now+1); len(data) != 0 {
		t.Errorf("QueryRange(client.rx_bps, label) = %+v", data)
	}
	rows, err := st.LatestAll(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Errorf("LatestAll = %+v; want cpu.usage only", rows)
	}
	for _, r := range rows {
		if strings.HasPrefix(r.Metric, "client.") {
			t.Errorf("LatestAll returned %+v", r)
		}
	}
	items, err := st.GetInventory(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Kind == "clients" {
			t.Error("GetInventory returned the clients snapshot")
		}
	}
	if _, _, err := st.GetSnapshot(ctx, id, "clients"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("GetSnapshot(clients) err = %v, want ErrNotFound", err)
	}
	if _, _, ok, err := st.MCPInventory(ctx, id, "clients"); err == nil || ok {
		t.Errorf("MCPInventory(clients) = %v, %v; want refused", ok, err)
	}
}

// Preflight A1: the paged reader and the series count behind GET
// /api/v1/metrics deny per-client metrics like QueryRange does.
func TestPagedAndCountReadersExcludeClientData(t *testing.T) {
	ctx := context.Background()
	env, id, now := clientEnv(t)
	st := env.Store

	page, next, err := st.QueryRangePage(ctx, []int64{id}, []string{"client.rx_bps", "client.rx_total", "cpu.usage"}, nil, now-60_000, now+1, nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 1 || page[0].Metric != "cpu.usage" || next != nil {
		t.Errorf("QueryRangePage = %+v, next %+v; want cpu.usage only", page, next)
	}
	// Only client metrics: an empty page, even with a cursor that points into them.
	after := &store.SeriesKey{DeviceID: id, Metric: "client.", Label: ""}
	page, next, err = st.QueryRangePage(ctx, []int64{id}, []string{"client.rx_bps", "client.rx_total"}, nil, now-60_000, now+1, after, 10)
	if err != nil || len(page) != 0 || next != nil {
		t.Errorf("QueryRangePage(client only) = %+v, %+v, %v", page, next, err)
	}
	if n, err := st.CountSeries(ctx, []int64{id}, []string{"client.rx_bps", "client.rx_total", "cpu.usage"}, nil); err != nil || n != 1 {
		t.Errorf("CountSeries = %d, %v; want 1", n, err)
	}
	mac := macA
	if n, err := st.CountSeries(ctx, []int64{id}, []string{"client.rx_bps"}, &mac); err != nil || n != 0 {
		t.Errorf("CountSeries(client.rx_bps) = %d, %v; want 0", n, err)
	}
}

// The p5-02 anomaly baseline readers and the Prometheus snapshot deny
// per-client series too, even when rolled-up rows exist.
func TestBaselineAndPromReadersExcludeClientData(t *testing.T) {
	ctx := context.Background()
	env, id, now := clientEnv(t)
	st := env.Store
	hour := now - now%3_600_000 - 3_600_000
	minute := now - now%60_000 - 60_000
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		for _, q := range []string{
			`INSERT INTO samples_1h(series_id, ts, avg, max, n) SELECT id, ?1, 5, 5, 1 FROM series`,
			`INSERT INTO samples_1m(series_id, ts, avg, max, n) SELECT id, ?2, 5, 5, 1 FROM series`,
		} {
			if _, err := tx.Exec(q, hour, minute); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if v, err := st.HourlyAvgAt(ctx, id, "cpu.usage", "", []int64{hour}); err != nil || len(v) != 1 {
		t.Fatalf("HourlyAvgAt(cpu.usage) = %v, %v; the fixture is broken", v, err)
	}
	if v, err := st.HourlyAvgAt(ctx, id, "client.rx_bps", macA, []int64{hour}); err != nil || len(v) != 0 {
		t.Errorf("HourlyAvgAt(client.rx_bps) = %v, %v; want nothing", v, err)
	}
	if v, err := st.MinuteAvgs(ctx, id, "cpu.usage", "", minute, minute+60_000); err != nil || len(v) != 1 {
		t.Fatalf("MinuteAvgs(cpu.usage) = %v, %v; the fixture is broken", v, err)
	}
	if v, err := st.MinuteAvgs(ctx, id, "client.rx_bps", macA, minute, minute+60_000); err != nil || len(v) != 0 {
		t.Errorf("MinuteAvgs(client.rx_bps) = %v, %v; want nothing", v, err)
	}
	// Long ranges read the rollup tables: still nothing.
	if data, err := st.QueryRange(ctx, []int64{id}, []string{"client.rx_bps"}, nil, now-30*86_400_000, now); err != nil || len(data) != 0 {
		t.Errorf("QueryRange(client.rx_bps, 30 days) = %+v, %v", data, err)
	}

	d, err := st.PromSnapshot(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Series) != 1 || d.Series[0].Metric != "cpu.usage" {
		t.Errorf("PromSnapshot series = %+v; want cpu.usage only", d.Series)
	}
}

func TestClientReaders(t *testing.T) {
	ctx := context.Background()
	env, id, now := clientEnv(t)
	st := env.Store

	got := st.ClientLatest(id)
	if len(got) != 2 || got[0].Label != macA || got[0].Metric != "client.rx_bps" || got[1].Metric != "client.rx_total" {
		t.Errorf("ClientLatest = %+v", got)
	}
	data, err := st.ClientRange(ctx, id, macA, now-60_000, now+1)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 1 || data[0].Metric != "client.rx_bps" || len(data[0].Points) != 1 || data[0].Points[0].Avg != 1e6 {
		t.Errorf("ClientRange = %+v", data)
	}
	js, at, err := st.ClientSnapshot(ctx, id)
	if err != nil || !strings.Contains(string(js), "alice-iphone") || at == 0 {
		t.Errorf("ClientSnapshot = %s, %d, %v", js, at, err)
	}
	if _, _, err := st.ClientSnapshot(ctx, id+100); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("ClientSnapshot(unknown) err = %v", err)
	}
	// The generic snapshot reader still serves the other kinds.
	if err := st.SaveInventory(ctx, id, "services", []byte(`{"services":[]}`)); err != nil {
		t.Fatal(err)
	}
	if js, _, err := st.GetSnapshot(ctx, id, "services"); err != nil || string(js) != `{"services":[]}` {
		t.Errorf("GetSnapshot(services) = %s, %v", js, err)
	}
}

func TestDeleteClientDataBefore(t *testing.T) {
	ctx := context.Background()
	env, id, now := clientEnv(t)
	st := env.Store
	old := now - int64(40*24*time.Hour/time.Millisecond)
	st.AppendSamples([]store.SamplePoint{
		{DeviceID: id, Metric: "client.rx_bps", Label: macA, TS: old, Value: 5},
		{DeviceID: id, Metric: "client.rx_total", Label: macB, TS: old, Value: 9}, // a client gone for 40 days
		{DeviceID: id, Metric: "cpu.usage", TS: old, Value: 3},
	})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	count := func(q string) int {
		var n int
		if err := st.Reader().QueryRowContext(ctx, q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	cutoff := now - int64(30*24*time.Hour/time.Millisecond)
	n, err := st.DeleteClientDataBefore(ctx, cutoff, 2)
	if err != nil {
		t.Fatal(err)
	}
	if n < 1 {
		t.Errorf("deleted %d rows", n)
	}
	if c := count(`SELECT COUNT(*) FROM samples_raw r JOIN series s ON s.id = r.series_id WHERE s.metric = 'client.rx_bps' AND r.ts < ` + strconv.FormatInt(cutoff, 10)); c != 0 {
		t.Errorf("%d old client samples left", c)
	}
	if c := count(`SELECT COUNT(*) FROM samples_raw r JOIN series s ON s.id = r.series_id WHERE s.metric = 'client.rx_bps'`); c != 1 {
		t.Errorf("recent client samples = %d, want 1", c)
	}
	if c := count(`SELECT COUNT(*) FROM series WHERE label = '` + macB + `'`); c != 0 {
		t.Errorf("the stale client's series (and its MAC) survived: %d rows", c)
	}
	if c := count(`SELECT COUNT(*) FROM samples_raw r JOIN series s ON s.id = r.series_id WHERE s.metric = 'cpu.usage'`); c != 2 {
		t.Errorf("cpu.usage samples = %d, want 2 (other metrics keep their own retention)", c)
	}
	for _, l := range st.ClientLatest(id) {
		if l.Label == macB {
			t.Error("ClientLatest still returns the deleted series")
		}
	}

	// The stale client comes back: its series is created again.
	st.AppendSamples([]store.SamplePoint{{DeviceID: id, Metric: "client.rx_total", Label: macB, TS: now + 1000, Value: 11}})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, l := range st.ClientLatest(id) {
		if l.Label == macB && l.Value == 11 {
			found = true
		}
	}
	if !found {
		t.Errorf("a returning client is not recorded again: %+v", st.ClientLatest(id))
	}
}

// Migration C rebuilds device_inventory: existing rows survive, "clients"
// is accepted and unknown kinds are still refused.
func TestMigrationClientsInventoryKind(t *testing.T) {
	st := openUpgradedWith(t,
		`INSERT INTO devices (id, name, token_hash, created_at) VALUES (4, 'router', 'h4', 1)`,
		`INSERT INTO device_inventory (device_id, kind, json, updated_at) VALUES (4, 'hardware', '{"cpu":"x"}', 77)`)
	ctx := context.Background()
	items, err := st.GetInventory(ctx, 4)
	if err != nil || len(items) != 1 || items[0].Kind != "hardware" || items[0].JSON != `{"cpu":"x"}` || items[0].UpdatedAt != 77 {
		t.Fatalf("inventory after the upgrade = %+v, %v", items, err)
	}
	if err := st.SaveInventory(ctx, 4, "clients", []byte(`{"clients":[],"total":0}`)); err != nil {
		t.Fatalf("SaveInventory(clients) = %v", err)
	}
	if err := st.SaveInventory(ctx, 4, "bogus", []byte(`{}`)); err == nil {
		t.Error("SaveInventory(bogus) succeeded; the CHECK constraint is gone")
	}
	// The foreign key still cascades.
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM devices WHERE id = 4`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := st.Reader().QueryRow(`SELECT COUNT(*) FROM device_inventory`).Scan(&n); err != nil || n != 0 {
		t.Errorf("inventory rows after deleting the device = %d, %v", n, err)
	}
}
