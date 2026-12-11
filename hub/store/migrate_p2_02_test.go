package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// openAtVersion2 builds a database at schema version 2 with phase-1 data in
// it and returns its path. It applies the embedded migrations 1 and 2 by hand.
func openAtVersion2(t *testing.T) string {
	t.Helper()
	ms, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) < 3 {
		t.Fatalf("found %d migrations, want at least 3", len(ms))
	}
	path := filepath.Join(t.TempDir(), "ovp.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, m := range ms[:2] {
		if _, err := db.Exec(m.sql); err != nil {
			t.Fatalf("migration %s: %v", m.name, err)
		}
		if _, err := db.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, m.version)); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		`INSERT INTO devices(id, name, token_hash, created_at) VALUES(7, 'web-1', 'hash-web-1', 1)`,
		`INSERT INTO probes(id, device_id, name, kind, target, interval_sec, timeout_sec, expect, expect_status,
			severity, enabled, last_ok, last_checked_at, created_at)
			VALUES(3, 7, 'homepage', 'http', 'https://example.com/', 30, 5, 'ok', 200, 'critical', 0, 1, 1700, 1600)`,
		`INSERT INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail) VALUES(3, 1700, 1, 12, 'fine')`,
		`INSERT INTO probe_results_1h(probe_id, ts, ok_count, total, avg_latency_ms) VALUES(3, 0, 1, 1, 12)`,
		`INSERT INTO silences(id, scope_type, scope_value, starts_at, ends_at, reason, created_by, created_at)
			VALUES(4, 'device', '7', 100, 200, 'disk swap', 'alice', 90)`,
		`INSERT INTO alerts(id, rule_id, device_id, "key", kind, severity, title, detail, value, fired_at, resolved_at,
			last_notified_at, acked_by, acked_at)
			VALUES(5, NULL, 7, 'probe:3', 'probe', 'critical', 'homepage', 'failed 3 times', NULL, 1800, NULL, 1800, 'bob', 1900)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	return path
}

func migrateTo3(t *testing.T) *Store {
	t.Helper()
	st, err := Open(context.Background(), openAtVersion2(t), clock.NewFake(time.UnixMilli(t0)))
	if err != nil {
		t.Fatalf("Open (migrating to 3): %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func mig3Exec(t *testing.T, st *Store, q string, args ...any) error {
	t.Helper()
	return st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(q, args...)
		return err
	})
}

func TestMigration3KeepsPhase1Data(t *testing.T) {
	st := migrateTo3(t)
	db := st.Reader()

	var v int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil || v < 3 {
		t.Fatalf("user_version = %d, %v; want >= 3", v, err)
	}

	var (
		dev                        sql.NullInt64
		name, kind, target, expect string
		interval, timeout, status  int
		severity, runner, params   string
		enabled                    bool
		lastOK                     sql.NullBool
		checked, created           int64
		tokenHash                  sql.NullString
		lastValue                  sql.NullFloat64
	)
	err := db.QueryRow(`SELECT device_id, name, kind, target, interval_sec, timeout_sec, expect, expect_status,
		severity, enabled, last_ok, last_checked_at, created_at, runner, params, push_token_hash, last_value
		FROM probes WHERE id = 3`).Scan(&dev, &name, &kind, &target, &interval, &timeout, &expect, &status,
		&severity, &enabled, &lastOK, &checked, &created, &runner, &params, &tokenHash, &lastValue)
	if err != nil {
		t.Fatal(err)
	}
	if dev.Int64 != 7 || name != "homepage" || kind != "http" || target != "https://example.com/" ||
		interval != 30 || timeout != 5 || expect != "ok" || status != 200 || severity != "critical" ||
		enabled || !lastOK.Valid || !lastOK.Bool || checked != 1700 || created != 1600 {
		t.Errorf("phase-1 probe columns changed: dev=%v %s %s %s %d %d %s %d %s %v %v %d %d",
			dev, name, kind, target, interval, timeout, expect, status, severity, enabled, lastOK, checked, created)
	}
	if runner != "agent" || params != "{}" || tokenHash.Valid || lastValue.Valid {
		t.Errorf("new probe columns: runner=%q params=%q token=%v value=%v", runner, params, tokenHash, lastValue)
	}

	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM probe_results_raw WHERE probe_id = 3 AND detail = 'fine' AND value IS NULL`).Scan(&n); err != nil || n != 1 {
		t.Errorf("raw result lost or value not NULL: n=%d err=%v", n, err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM probe_results_1h WHERE probe_id = 3 AND avg_value IS NULL`).Scan(&n); err != nil || n != 1 {
		t.Errorf("hourly result lost or avg_value not NULL: n=%d err=%v", n, err)
	}

	var scope, value, reason, by, recur, tz string
	var starts, ends, weekdays, startMin, durMin int64
	err = db.QueryRow(`SELECT scope_type, scope_value, starts_at, ends_at, reason, created_by, recur, weekdays,
		start_minute, duration_min, tz FROM silences WHERE id = 4`).Scan(&scope, &value, &starts, &ends, &reason, &by,
		&recur, &weekdays, &startMin, &durMin, &tz)
	if err != nil {
		t.Fatal(err)
	}
	if scope != "device" || value != "7" || starts != 100 || ends != 200 || reason != "disk swap" || by != "alice" ||
		recur != "" || weekdays != 0 || startMin != 0 || durMin != 0 || tz != "UTC" {
		t.Errorf("silence = %s %s %d %d %s %s %q %d %d %d %s", scope, value, starts, ends, reason, by, recur, weekdays, startMin, durMin, tz)
	}

	// The alerts table belongs to plan p2-03; this only checks that the row survives.
	var alertDev sql.NullInt64
	var key, ackedBy string
	var ackedAt sql.NullInt64
	if err := db.QueryRow(`SELECT device_id, "key", acked_by, acked_at FROM alerts WHERE id = 5`).Scan(&alertDev, &key, &ackedBy, &ackedAt); err != nil {
		t.Fatal(err)
	}
	if alertDev.Int64 != 7 || key != "probe:3" || ackedBy != "bob" || ackedAt.Int64 != 1900 {
		t.Errorf("alert = dev %v key %s acked %s %v", alertDev, key, ackedBy, ackedAt)
	}
}

func TestMigration3NewConstraints(t *testing.T) {
	st := migrateTo3(t)

	ok := []string{
		`INSERT INTO probes(device_id, name, kind, target, runner, created_at) VALUES(NULL, 'cert', 'tls', 'example.com:443', 'hub', 1)`,
		`INSERT INTO probes(device_id, name, kind, target, runner, push_token_hash, created_at) VALUES(NULL, 'cron', 'push', '', 'hub', 'h1', 1)`,
		`INSERT INTO probes(device_id, name, kind, target, created_at) VALUES(7, 'ping', 'icmp', '192.168.1.1', 1)`,
		`INSERT INTO silences(scope_type, scope_value, starts_at, ends_at, created_by, created_at, recur, weekdays, start_minute, duration_min, tz)
			VALUES('probe', '3', 0, 0, 'alice', 1, 'weekly', 5, 120, 60, 'Asia/Shanghai')`,
		`INSERT INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail, value) VALUES(3, 1800, 1, 5, '', 42.5)`,
	}
	for _, q := range ok {
		if err := mig3Exec(t, st, q); err != nil {
			t.Errorf("must be accepted: %s: %v", q, err)
		}
	}
	bad := []string{
		`INSERT INTO probes(device_id, name, kind, target, runner, created_at) VALUES(NULL, 'x', 'tcp', 'h:1', 'agent', 1)`, // agent probe without a device
		`INSERT INTO probes(device_id, name, kind, target, runner, created_at) VALUES(7, 'x', 'tcp', 'h:1', 'hub', 1)`,      // hub probe with a device
		`INSERT INTO probes(device_id, name, kind, target, created_at) VALUES(7, 'x', 'ftp', 'h:1', 1)`,                     // unknown kind
		`INSERT INTO probes(device_id, name, kind, target, runner, created_at) VALUES(NULL, 'x', 'tcp', 'h:1', 'cloud', 1)`, // unknown runner
		`INSERT INTO probes(device_id, name, kind, target, runner, push_token_hash, created_at) VALUES(NULL, 'dup', 'push', '', 'hub', 'h1', 1)`,
		`INSERT INTO silences(scope_type, starts_at, ends_at, created_by, created_at, recur) VALUES('global', 0, 0, 'a', 1, 'monthly')`,
		`INSERT INTO silences(scope_type, starts_at, ends_at, created_by, created_at) VALUES('rule', 0, 0, 'a', 1)`,
	}
	for _, q := range bad {
		if err := mig3Exec(t, st, q); err == nil {
			t.Errorf("must be rejected: %s", q)
		}
	}
}

func TestMigration3KeepsCleanupAndCascade(t *testing.T) {
	st := migrateTo3(t)
	db := st.Reader()
	count := func(q string) int {
		var n int
		if err := db.QueryRow(q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// Deleting the device cascades to its probes and alerts; the trigger
	// then removes the probe results.
	if err := mig3Exec(t, st, `DELETE FROM devices WHERE id = 7`); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT COUNT(*) FROM probes`); n != 0 {
		t.Errorf("probes left after deleting the device: %d", n)
	}
	if n := count(`SELECT COUNT(*) FROM probe_results_raw`) + count(`SELECT COUNT(*) FROM probe_results_1h`); n != 0 {
		t.Errorf("probe results left after deleting the probe: %d (trigger probes_delete_results missing?)", n)
	}
	if n := count(`SELECT COUNT(*) FROM alerts`); n != 0 {
		t.Errorf("alerts left after deleting the device: %d", n)
	}
}

func TestMigration3FreshDatabase(t *testing.T) {
	st, err := Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clock.NewFake(time.UnixMilli(t0)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var ddl string
	if err := st.Reader().QueryRow(`SELECT sql FROM sqlite_master WHERE name = 'probes'`).Scan(&ddl); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ddl, "'push'") || strings.Contains(ddl, "probes_new") {
		t.Errorf("probes DDL after migration: %s", ddl)
	}
}
