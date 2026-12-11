package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

// execP4 runs raw SQL through the writer; tests use it to seed tables this plan only reads.
func execP4(t *testing.T, st *Store, query string, args ...any) {
	t.Helper()
	err := st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(query, args...)
		return err
	})
	if err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}

func countP4(t *testing.T, st *Store, query string, args ...any) int {
	t.Helper()
	var n int
	if err := st.Reader().QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", query, err)
	}
	return n
}

func TestAuditAppendAndList(t *testing.T) {
	st, _ := openP4Store(t)
	ctx := context.Background()
	if empty, err := st.ListAudit(ctx, 0, 10); err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty ListAudit = %#v, %v; want non-nil empty slice", empty, err)
	}
	uid := int64(7)
	for i := 1; i <= 5; i++ {
		e := AuditEntry{At: int64(i * 100), Username: "root", IP: "10.0.0.1", Action: "device.create", Target: "device:1", Detail: `{"n":1}`}
		if i%2 == 1 {
			e.UserID = &uid
		}
		if err := st.AppendAudit(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	page1, err := st.ListAudit(ctx, 0, 2)
	if err != nil || len(page1) != 2 || page1[0].At != 500 || page1[1].At != 400 {
		t.Fatalf("page1 = %+v, %v", page1, err)
	}
	if page1[0].UserID == nil || *page1[0].UserID != 7 || page1[1].UserID != nil {
		t.Fatalf("user ids = %v, %v", page1[0].UserID, page1[1].UserID)
	}
	if page1[0].Detail != `{"n":1}` || page1[0].Action != "device.create" || page1[0].Target != "device:1" || page1[0].IP != "10.0.0.1" {
		t.Fatalf("entry = %+v", page1[0])
	}
	page2, _ := st.ListAudit(ctx, page1[1].ID, 10)
	if len(page2) != 3 || page2[0].At != 300 || page2[2].At != 100 {
		t.Fatalf("page2 = %+v", page2)
	}
}

func TestEnrollTokensAdmin(t *testing.T) {
	st, _ := openP4Store(t)
	ctx := context.Background()
	if empty, err := st.ListEnrollTokens(ctx); err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty ListEnrollTokens = %#v, %v; want non-nil empty slice", empty, err)
	}
	exp := int64(9000)
	id, err := st.CreateEnrollToken(ctx, "lab", "h1", "rack-a", &exp, 5, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateEnrollToken(ctx, "dup", "h1", "", nil, 0, 100); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate hash err = %v; want ErrConflict", err)
	}
	st.CreateEnrollToken(ctx, "open", "h2", "", nil, 0, 200)
	list, err := st.ListEnrollTokens(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("ListEnrollTokens = %+v, %v", list, err)
	}
	a, b := list[0], list[1]
	if a.ID != id || a.Name != "lab" || a.Group != "rack-a" || a.ExpiresAt == nil || *a.ExpiresAt != 9000 || a.MaxUses != 5 || a.Uses != 0 || a.CreatedAt != 100 {
		t.Fatalf("first = %+v", a)
	}
	if b.ExpiresAt != nil || b.MaxUses != 0 {
		t.Fatalf("second = %+v", b)
	}
	if err := st.DeleteEnrollToken(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteEnrollToken(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete err = %v; want ErrNotFound", err)
	}
}

func TestDeviceAdmin(t *testing.T) {
	st, _ := openP4Store(t)
	ctx := context.Background()
	id, err := st.CreateDevice(ctx, "web-1", "prod", "tok-1", "")
	if err != nil {
		t.Fatal(err)
	}
	other, _ := st.CreateDevice(ctx, "web-2", "prod", "tok-2", "")

	if inv, err := st.GetInventory(ctx, id); err != nil || inv == nil || len(inv) != 0 {
		t.Fatalf("empty GetInventory = %#v, %v; want non-nil empty slice", inv, err)
	}

	name, note := "web-01", "rack 3"
	if err := st.UpdateDeviceMeta(ctx, id, &name, nil, &note); err != nil {
		t.Fatal(err)
	}
	d, _ := st.GetDevice(ctx, id)
	if d.Name != "web-01" || d.Group != "prod" || d.Note != "rack 3" {
		t.Fatalf("device = %+v", d)
	}
	if err := st.UpdateDeviceMeta(ctx, 999, &name, nil, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing device err = %v; want ErrNotFound", err)
	}

	if err := st.SetDeviceTokenHash(ctx, id, "tok-new"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DeviceByTokenHash(ctx, "tok-1"); !errors.Is(err, ErrNotFound) {
		t.Fatal("old token hash still resolves")
	}
	if got, err := st.DeviceByTokenHash(ctx, "tok-new"); err != nil || got.ID != id {
		t.Fatalf("new token hash = %+v, %v", got, err)
	}
	if err := st.SetDeviceTokenHash(ctx, 999, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing device token err = %v; want ErrNotFound", err)
	}

	if err := st.SaveInventory(ctx, id, "hardware", []byte(`{"cpu":{"cores":4}}`)); err != nil {
		t.Fatal(err)
	}
	inv, err := st.GetInventory(ctx, id)
	if err != nil || len(inv) != 1 || inv[0].Kind != "hardware" || inv[0].JSON != `{"cpu":{"cores":4}}` || inv[0].UpdatedAt == 0 {
		t.Fatalf("inventory = %+v, %v", inv, err)
	}

	execP4(t, st, `INSERT INTO alerts (device_id, key, kind, severity, title, detail, fired_at) VALUES (?, 'k1', 'offline', 'critical', 't', 'd', 1)`, id)
	execP4(t, st, `INSERT INTO alerts (device_id, key, kind, severity, title, detail, fired_at, resolved_at) VALUES (?, 'k2', 'metric', 'warning', 't', 'd', 1, 2)`, id)
	counts, err := st.FiringAlertCounts(ctx)
	if err != nil || counts[id] != 1 || counts[other] != 0 {
		t.Fatalf("FiringAlertCounts = %v, %v", counts, err)
	}

	// Seed rows in every table that has no foreign key to devices.
	for _, dev := range []int64{id, other} {
		execP4(t, st, `INSERT INTO series (id, device_id, metric) VALUES (?, ?, 'cpu.usage')`, dev*10, dev)
		execP4(t, st, `INSERT INTO samples_raw (series_id, ts, value) VALUES (?, 1, 1)`, dev*10)
		execP4(t, st, `INSERT INTO samples_1m (series_id, ts, avg, max, n) VALUES (?, 1, 1, 1, 1)`, dev*10)
		execP4(t, st, `INSERT INTO samples_1h (series_id, ts, avg, max, n) VALUES (?, 1, 1, 1, 1)`, dev*10)
		execP4(t, st, `INSERT INTO probes (id, device_id, name, kind, target, created_at) VALUES (?, ?, 'p', 'tcp', 'h:1', 1)`, dev*10, dev)
		execP4(t, st, `INSERT INTO probe_results_raw (probe_id, ts, ok, latency_ms, detail) VALUES (?, 1, 1, 1, '')`, dev*10)
		execP4(t, st, `INSERT INTO probe_results_1h (probe_id, ts, ok_count, total, avg_latency_ms) VALUES (?, 1, 1, 1, 1)`, dev*10)
	}
	if err := st.DeleteDevice(ctx, id); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"devices", "series", "samples_raw", "samples_1m", "samples_1h", "probes", "probe_results_raw", "probe_results_1h"} {
		if n := countP4(t, st, `SELECT COUNT(*) FROM `+table); n != 1 {
			t.Errorf("%s has %d rows after delete; want 1 (the other device's)", table, n)
		}
	}
	for _, table := range []string{"device_inventory", "alerts"} {
		if n := countP4(t, st, `SELECT COUNT(*) FROM `+table); n != 0 {
			t.Errorf("%s has %d rows after delete; want 0", table, n)
		}
	}
	if err := st.DeleteDevice(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete err = %v; want ErrNotFound", err)
	}
}

func TestProbesAdmin(t *testing.T) {
	st, _ := openP4Store(t)
	ctx := context.Background()
	dev, _ := st.CreateDevice(ctx, "web-1", "", "tok-1", "")

	id, err := st.CreateProbe(ctx, Probe{DeviceID: dev, Name: "site", Kind: "http", Target: "https://example.com",
		IntervalSec: 30, TimeoutSec: 5, Expect: "ok", ExpectStatus: 200, Severity: "critical", Enabled: true}, 100)
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.GetProbe(ctx, id)
	if err != nil || p.DeviceID != dev || p.Name != "site" || p.Kind != "http" || p.Target != "https://example.com" ||
		p.IntervalSec != 30 || p.TimeoutSec != 5 || p.Expect != "ok" || p.ExpectStatus != 200 ||
		p.Severity != "critical" || !p.Enabled || p.LastOK != nil || p.LastCheckedAt != 0 {
		t.Fatalf("GetProbe = %+v, %v", p, err)
	}
	if _, err := st.GetProbe(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing probe err = %v; want ErrNotFound", err)
	}

	execP4(t, st, `UPDATE probes SET last_ok = 1, last_checked_at = 50, last_value = 3 WHERE id = ?`, id)
	p.Name, p.Kind, p.Target, p.Enabled = "db", "tcp", "https://example.org", false
	if err := st.ReplaceProbe(ctx, p); err != nil {
		t.Fatal(err)
	}
	p, _ = st.GetProbe(ctx, id)
	if p.Name != "db" || p.Kind != "http" || p.Target != "https://example.org" || p.Enabled || p.LastOK != nil || p.LastCheckedAt != 0 || p.LastValue != nil {
		t.Fatalf("after update = %+v; want the kind kept and the last result reset", p)
	}
	if err := st.ReplaceProbe(ctx, &Probe{ID: 999, Name: "x", Kind: "tcp", Target: "h:1", IntervalSec: 60, TimeoutSec: 10, Severity: "info"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update of missing probe err = %v; want ErrNotFound", err)
	}

	const hour = int64(3600_000)
	execP4(t, st, `INSERT INTO probe_results_raw (probe_id, ts, ok, latency_ms, detail) VALUES (?, ?, 1, 12, ''), (?, ?, 0, 0, 'connection refused')`,
		id, 10*hour+1000, id, 10*hour+2000)
	execP4(t, st, `INSERT INTO probe_results_1h (probe_id, ts, ok_count, total, avg_latency_ms) VALUES (?, ?, 58, 60, 14.5)`, id, 9*hour)

	pts, res, err := st.ProbeHistory(ctx, id, 10*hour, 11*hour)
	if err != nil || res != "raw" || len(pts) != 2 {
		t.Fatalf("raw history = %+v, %q, %v", pts, res, err)
	}
	if pts[0] != (ProbePoint{TS: 10*hour + 1000, OKCount: 1, Total: 1, LatencyMS: 12}) ||
		pts[1] != (ProbePoint{TS: 10*hour + 2000, OKCount: 0, Total: 1, LatencyMS: 0, Detail: "connection refused"}) {
		t.Fatalf("raw points = %+v", pts)
	}
	pts, res, err = st.ProbeHistory(ctx, id, 0, 11*hour)
	if err != nil || res != "1h" || len(pts) != 1 || pts[0] != (ProbePoint{TS: 9 * hour, OKCount: 58, Total: 60, LatencyMS: 14.5}) {
		t.Fatalf("hourly history = %+v, %q, %v", pts, res, err)
	}
	pts, _, err = st.ProbeHistory(ctx, id, 20*hour, 21*hour)
	if err != nil || pts == nil || len(pts) != 0 {
		t.Fatalf("empty history = %#v, %v; want non-nil empty slice", pts, err)
	}

	if err := st.DeleteProbe(ctx, id); err != nil {
		t.Fatal(err)
	}
	if n := countP4(t, st, `SELECT (SELECT COUNT(*) FROM probe_results_raw) + (SELECT COUNT(*) FROM probe_results_1h)`); n != 0 {
		t.Fatalf("%d probe results left after delete", n)
	}
	if err := st.DeleteProbe(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete err = %v; want ErrNotFound", err)
	}
}
