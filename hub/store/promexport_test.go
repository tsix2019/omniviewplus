package store

import (
	"context"
	"database/sql"
	"testing"
)

func TestPromExportQueries(t *testing.T) {
	ctx := context.Background()
	st := openOIDCTestStore(t)
	now := oidcTestStart.UnixMilli()

	d1, err := st.CreateDevice(ctx, "alpha", "", "hash-1", "")
	if err != nil {
		t.Fatal(err)
	}
	d2, err := st.CreateDevice(ctx, "beta", "", "hash-2", "")
	if err != nil {
		t.Fatal(err)
	}
	st.AppendSamples([]SamplePoint{
		{DeviceID: d1, Metric: "cpu.usage", Label: "", TS: now, Value: 42.5},
		{DeviceID: d1, Metric: "disk.usage", Label: "/", TS: now - 1000, Value: 80},
		{DeviceID: d2, Metric: "cpu.usage", Label: "", TS: now - 2*3600*1000, Value: 7},
	})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}

	rows, err := st.LatestAll(ctx, now-3600*1000)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]LatestRow{}
	for _, r := range rows {
		got[r.Device+"|"+r.Metric+"|"+r.Label] = r
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v, want the two series newer than one hour", rows)
	}
	if r := got["alpha|cpu.usage|"]; r.DeviceID != d1 || r.Value != 42.5 || r.TS != now {
		t.Fatalf("alpha cpu row = %+v", r)
	}
	if r := got["alpha|disk.usage|/"]; r.Value != 80 || r.TS != now-1000 {
		t.Fatalf("alpha disk row = %+v", r)
	}
	if all, _ := st.LatestAll(ctx, 0); len(all) != 3 {
		t.Fatalf("LatestAll(0) = %d rows, want 3", len(all))
	}

	err = st.Write(ctx, func(tx *sql.Tx) error {
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO probes(id, device_id, name, kind, target, created_at) VALUES (1, ?, 'site', 'http', 'https://example.com', 1), (2, ?, 'db', 'tcp', '10.0.0.5:5432', 1)`, []any{d1, d1}},
			{`INSERT INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail) VALUES (1, ?, 1, 30, ''), (1, ?, 1, 12, ''), (2, ?, 0, 0, 'refused')`, []any{now - 60000, now, now}},
			{`INSERT INTO alerts(device_id, key, kind, severity, title, detail, fired_at) VALUES (?, 'k1', 'metric', 'warning', 't', 'd', ?), (?, 'k2', 'offline', 'critical', 't', 'd', ?), (?, 'k3', 'metric', 'critical', 't', 'd', ?)`, []any{d1, now, d1, now, d2, now}},
			{`INSERT INTO alerts(device_id, key, kind, severity, title, detail, fired_at, resolved_at) VALUES (?, 'k4', 'metric', 'info', 't', 'd', ?, ?)`, []any{d1, now, now}},
		} {
			if _, err := tx.Exec(q.sql, q.args...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	lat, err := st.LatestProbeLatencies(ctx)
	if err != nil || len(lat) != 2 || lat[1] != 12 || lat[2] != 0 {
		t.Fatalf("LatestProbeLatencies = %v, %v", lat, err)
	}
	firing, err := st.FiringAlertCountsBySeverity(ctx)
	if err != nil || firing["warning"] != 1 || firing["critical"] != 2 || firing["info"] != 0 {
		t.Fatalf("FiringAlertCountsBySeverity = %v, %v", firing, err)
	}

	// A8-2: system audit rows go through the existing InsertSystemAudit.
	if err := st.InsertSystemAudit(ctx, now, "backup.s3_upload_fail", "ovp-1.db", map[string]any{"error": "boom"}); err != nil {
		t.Fatal(err)
	}
	var username, detail string
	var userID sql.NullInt64
	var at int64
	if err := st.Reader().QueryRow(`SELECT at, user_id, username, detail FROM audit_log WHERE action = 'backup.s3_upload_fail' AND target = 'ovp-1.db'`).
		Scan(&at, &userID, &username, &detail); err != nil {
		t.Fatal(err)
	}
	if at != now || userID.Valid || username != "system" || detail != `{"error":"boom"}` {
		t.Fatalf("audit row = %d %v %q %q", at, userID, username, detail)
	}
}

// Probes run by the hub have a NULL device, and so do their alerts. They
// count like any other: the latency is keyed by probe id, the alert by
// severity. A probe without results has no latency entry.
func TestPromExportQueries_HubProbes(t *testing.T) {
	ctx := context.Background()
	st := openOIDCTestStore(t)
	now := oidcTestStart.UnixMilli()

	err := st.Write(ctx, func(tx *sql.Tx) error {
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO probes(id, device_id, name, kind, target, created_at, runner) VALUES (7, NULL, 'edge', 'icmp', '192.0.2.10', 1, 'hub'), (8, NULL, 'idle', 'icmp', '192.0.2.11', 1, 'hub')`, nil},
			{`INSERT INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail) VALUES (7, ?, 1, 4, ''), (7, ?, 1, 9, '')`, []any{now - 1000, now}},
			{`INSERT INTO alerts(device_id, key, kind, severity, title, detail, fired_at) VALUES (NULL, 'p7', 'probe', 'critical', 't', 'd', ?)`, []any{now}},
		} {
			if _, err := tx.Exec(q.sql, q.args...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	lat, err := st.LatestProbeLatencies(ctx)
	if err != nil || len(lat) != 1 || lat[7] != 9 {
		t.Fatalf("LatestProbeLatencies = %v, %v; want only probe 7 at 9 ms", lat, err)
	}
	firing, err := st.FiringAlertCountsBySeverity(ctx)
	if err != nil || len(firing) != 1 || firing["critical"] != 1 {
		t.Fatalf("FiringAlertCountsBySeverity = %v, %v", firing, err)
	}
}

// PromSnapshot returns, from one read transaction, what the individual
// queries return.
func TestPromSnapshot(t *testing.T) {
	ctx := context.Background()
	st := openOIDCTestStore(t)
	now := oidcTestStart.UnixMilli()
	d1, err := st.CreateDevice(ctx, "alpha", "", "hash-1", "")
	if err != nil {
		t.Fatal(err)
	}
	st.AppendSamples([]SamplePoint{
		{DeviceID: d1, Metric: "cpu.usage", TS: now, Value: 1},
		{DeviceID: d1, Metric: "uptime", TS: now - 2*3600*1000, Value: 2},
	})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	err = st.Write(ctx, func(tx *sql.Tx) error {
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO probes(id, device_id, name, kind, target, created_at, runner) VALUES (1, ?, 'site', 'http', 'https://example.com', 1, 'agent'), (2, NULL, 'edge', 'icmp', '192.0.2.10', 1, 'hub')`, []any{d1}},
			{`INSERT INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail) VALUES (1, ?, 1, 30, ''), (2, ?, 1, 7, '')`, []any{now, now}},
			{`INSERT INTO alerts(device_id, key, kind, severity, title, detail, fired_at) VALUES (?, 'k1', 'metric', 'warning', 't', 'd', ?)`, []any{d1, now}},
		} {
			if _, err := tx.Exec(q.sql, q.args...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	snap, err := st.PromSnapshot(ctx, now-3600*1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Series) != 1 || snap.Series[0].Metric != "cpu.usage" || snap.Series[0].Device != "alpha" {
		t.Fatalf("Series = %+v", snap.Series)
	}
	if len(snap.Devices) != 1 || snap.Devices[0].ID != d1 || snap.Devices[0].Name != "alpha" {
		t.Fatalf("Devices = %+v", snap.Devices)
	}
	if len(snap.Probes) != 2 || snap.Probes[0].ID != 1 || snap.Probes[0].DeviceID != d1 || snap.Probes[1].ID != 2 || snap.Probes[1].DeviceID != 0 {
		t.Fatalf("Probes = %+v", snap.Probes)
	}
	if len(snap.Latencies) != 2 || snap.Latencies[1] != 30 || snap.Latencies[2] != 7 {
		t.Fatalf("Latencies = %v", snap.Latencies)
	}
	if len(snap.Firing) != 1 || snap.Firing["warning"] != 1 {
		t.Fatalf("Firing = %v", snap.Firing)
	}
}
