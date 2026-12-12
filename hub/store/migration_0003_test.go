package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// schema2Database creates a database file the way a v0.2 hub leaves it
// (migrations 1 and 2 applied, WAL, user_version 2) with phase-1 and phase-2
// alert rows in it.
func schema2Database(t *testing.T, path string) {
	t.Helper()
	ms, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) < 3 {
		t.Fatalf("found %d migrations, want at least 3", len(ms))
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1) // PRAGMA foreign_keys is per connection
	for _, q := range []string{
		`PRAGMA journal_mode = WAL`, `PRAGMA foreign_keys = ON`,
		ms[0].sql, `PRAGMA user_version = 1`, ms[1].sql, `PRAGMA user_version = 2`,
		`INSERT INTO devices(id, name, token_hash, created_at) VALUES(1, 'nas', 'hash-1', 1000), (2, 'vps', 'hash-2', 2000)`,
		`INSERT INTO alert_rules(id, name, scope_type, kind, metric, threshold, created_at)
			VALUES(4, 'cpu', 'global', 'metric', 'cpu.usage', 90, 1000)`,
		// firing metric alert with a value, never notified
		`INSERT INTO alerts(id, rule_id, device_id, "key", kind, severity, title, detail, value, fired_at)
			VALUES(10, 4, 1, 'rule:4:dev:1:', 'metric', 'warning', 'CPU', 'cpu at 95', 95.5, 3000)`,
		// resolved, acknowledged offline alert
		`INSERT INTO alerts(id, rule_id, device_id, "key", kind, severity, title, detail, value, fired_at,
			resolved_at, last_notified_at, acked_by, acked_at)
			VALUES(11, 4, 2, 'offline:dev:2', 'offline', 'critical', 'vps offline', 'gone', NULL, 3100, 3200, 3150, 'alice', 3160)`,
		// firing probe alert of an agent probe (rule_id NULL)
		`INSERT INTO alerts(id, rule_id, device_id, "key", kind, severity, title, detail, fired_at, last_notified_at)
			VALUES(12, NULL, 2, 'probe:3', 'probe', 'critical', 'homepage', 'failed 3 times', 3300, 3300)`,
		// a resolved alert sharing the key of the firing one (alerts_firing is partial)
		`INSERT INTO alerts(id, rule_id, device_id, "key", kind, severity, title, detail, value, fired_at, resolved_at)
			VALUES(13, 4, 1, 'rule:4:dev:1:', 'metric', 'warning', 'CPU', 'cpu at 92', 92, 2000, 2500)`,
		// probes, their results and silences (the plan p2-02 part of migration 3)
		`INSERT INTO probes(id, device_id, name, kind, target, interval_sec, timeout_sec, expect, expect_status,
			severity, enabled, last_ok, last_checked_at, created_at)
			VALUES(3, 2, 'homepage', 'http', 'https://example.com/', 30, 5, 'ok', 200, 'critical', 1, 0, 3300, 1500),
			      (5, 1, 'ssh', 'tcp', '127.0.0.1:22', 60, 10, '', 0, 'warning', 0, NULL, 0, 1600),
			      (6, 2, 'nginx', 'process', 'nginx', 120, 10, '', 0, 'warning', 1, 1, 3200, 1700)`,
		`INSERT INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail)
			VALUES(3, 3200, 1, 12, 'fine'), (3, 3300, 0, 5000, 'timeout'), (6, 3200, 1, 0, '')`,
		`INSERT INTO probe_results_1h(probe_id, ts, ok_count, total, avg_latency_ms) VALUES(3, 0, 1, 2, 2506.0), (6, 0, 1, 1, 0)`,
		`INSERT INTO silences(id, scope_type, scope_value, starts_at, ends_at, reason, created_by, created_at)
			VALUES(7, 'device', '2', 100, 9000, 'disk swap', 'alice', 90), (8, 'global', '', 200, 300, '', 'bob', 95),
			      (9, 'group', 'edge', 400, 500, 'move', 'carol', 99)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%.60s: %v", q, err)
		}
	}
}

// schemaFacts describes the parts of a schema a table rebuild could lose.
type schemaFacts struct {
	objects map[string]string   // "index:<name>" / "trigger:<name>" -> SQL
	fks     map[string][]string // table -> foreign keys
}

func readSchemaFacts(t *testing.T, db *sql.DB) schemaFacts {
	t.Helper()
	f := schemaFacts{objects: map[string]string{}, fks: map[string][]string{}}
	rows, err := db.Query(`SELECT type, name, COALESCE(sql, '') FROM sqlite_master WHERE type IN ('index', 'trigger', 'table')`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var typ, name, ddl string
		if err := rows.Scan(&typ, &name, &ddl); err != nil {
			t.Fatal(err)
		}
		if typ == "table" {
			tables = append(tables, name)
			continue
		}
		f.objects[typ+":"+name] = ddl
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	for _, tbl := range tables {
		fkRows, err := db.Query(`SELECT "table", "from", "to", on_update, on_delete FROM pragma_foreign_key_list(?)`, tbl)
		if err != nil {
			t.Fatal(err)
		}
		for fkRows.Next() {
			var parent, from, to, onUpdate, onDelete string
			if err := fkRows.Scan(&parent, &from, &to, &onUpdate, &onDelete); err != nil {
				t.Fatal(err)
			}
			f.fks[tbl] = append(f.fks[tbl], fmt.Sprintf("%s -> %s(%s) ON UPDATE %s ON DELETE %s", from, parent, to, onUpdate, onDelete))
		}
		fkRows.Close()
	}
	return f
}

// alertRows dumps every phase-1 column of every alert, in id order.
func alertRows(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.Query(`SELECT id, quote(rule_id), quote(device_id), "key", kind, severity, title, detail, quote(value),
		fired_at, quote(resolved_at), last_notified_at, acked_by, quote(acked_at) FROM alerts ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var (
			id, firedAt, notified                        int64
			ruleID, deviceID, value, resolvedAt, ackedAt string
			key, kind, severity, title, detail, ackedBy  string
		)
		if err := rows.Scan(&id, &ruleID, &deviceID, &key, &kind, &severity, &title, &detail, &value,
			&firedAt, &resolvedAt, &notified, &ackedBy, &ackedAt); err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("%d|%s|%s|%s|%s|%s|%s|%s|%s|%d|%s|%d|%s|%s", id, ruleID, deviceID, key, kind,
			severity, title, detail, value, firedAt, resolvedAt, notified, ackedBy, ackedAt))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// p2Tables lists the tables plan p2-02 rebuilds or extends in migration 3,
// with their schema-2 columns.
var p2Tables = map[string][]string{
	"probes": {"id", "device_id", "name", "kind", "target", "interval_sec", "timeout_sec", "expect", "expect_status",
		"severity", "enabled", "last_ok", "last_checked_at", "created_at"},
	"probe_results_raw": {"probe_id", "ts", "ok", "latency_ms", "detail"},
	"probe_results_1h":  {"probe_id", "ts", "ok_count", "total", "avg_latency_ms"},
	"silences":          {"id", "scope_type", "scope_value", "starts_at", "ends_at", "reason", "created_by", "created_at"},
}

// tableRows dumps the given columns of every row of table (quote() keeps the
// SQL type visible), sorted.
func tableRows(t *testing.T, db *sql.DB, table string, cols []string) []string {
	t.Helper()
	exprs := make([]string, len(cols))
	for i, c := range cols {
		exprs[i] = "quote(" + c + ")"
	}
	rows, err := db.Query(`SELECT ` + strings.Join(exprs, ` || '|' || `) + ` FROM ` + table + ` ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func p2TableDump(t *testing.T, db *sql.DB) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for table, cols := range p2Tables {
		out[table] = tableRows(t, db, table, cols)
	}
	return out
}

// Opening a v0.2 database runs migration 3 against existing alerts: every
// row, index, trigger and foreign key survives, and the file stays sound.
func TestMigration0003UpgradesSchema2Database(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ovp.db")
	schema2Database(t, path)

	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	before := readSchemaFacts(t, raw)
	rowsBefore := alertRows(t, raw)
	p2Before := p2TableDump(t, raw)
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	if len(rowsBefore) != 4 {
		t.Fatalf("precondition: %d alert rows, want 4", len(rowsBefore))
	}
	if len(p2Before["probes"]) != 3 || len(p2Before["probe_results_raw"]) != 3 ||
		len(p2Before["probe_results_1h"]) != 2 || len(p2Before["silences"]) != 3 {
		t.Fatalf("precondition: probe/silence rows = %v", p2Before)
	}

	st, err := Open(ctx, path, clock.NewFake(time.UnixMilli(t0)))
	if err != nil {
		t.Fatalf("Open of a schema-2 database: %v", err)
	}
	defer st.Close()
	db := st.Reader()
	if v, err := st.SchemaVersion(ctx); err != nil || int64(v) != latestVersion(t) || v < 3 {
		t.Fatalf("SchemaVersion = %d, %v; want %d", v, err, latestVersion(t))
	}

	if got := alertRows(t, db); !reflect.DeepEqual(got, rowsBefore) {
		t.Fatalf("alert rows changed by the migration:\n got %q\nwant %q", got, rowsBefore)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM alerts WHERE escalated_at IS NOT NULL`); n != 0 {
		t.Errorf("%d migrated alerts have escalated_at set", n)
	}

	// The p2-02 part: every probe, probe result and silence keeps its schema-2
	// columns, and the new columns hold their defaults.
	if got := p2TableDump(t, db); !reflect.DeepEqual(got, p2Before) {
		t.Fatalf("probe/silence rows changed by the migration:\n got %q\nwant %q", got, p2Before)
	}
	for q, want := range map[string]int64{
		`SELECT COUNT(*) FROM probes WHERE runner = 'agent' AND params = '{}' AND push_token_hash IS NULL AND last_value IS NULL`:                 3,
		`SELECT COUNT(*) FROM probe_results_raw WHERE value IS NULL`:                                                                              3,
		`SELECT COUNT(*) FROM probe_results_1h WHERE avg_value IS NULL`:                                                                           2,
		`SELECT COUNT(*) FROM silences WHERE recur = '' AND weekdays = 0 AND start_minute = 0 AND duration_min = 0 AND tz = 'UTC'`:                3,
		`SELECT "notnull" FROM pragma_table_info('probes') WHERE name = 'device_id'`:                                                              0,
		`SELECT COUNT(*) FROM sqlite_master WHERE name IN ('probes_new', 'silences_new') OR sql LIKE '%probes_new%' OR sql LIKE '%silences_new%'`: 0,
	} {
		if n := queryInt(t, st, q); n != want {
			t.Errorf("%s = %d, want %d", q, n, want)
		}
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'probes_push_token'`); n != 1 {
		t.Error("index probes_push_token missing")
	}

	after := readSchemaFacts(t, db)
	// Every index and trigger of schema 2 is still there with the same definition.
	for name, ddl := range before.objects {
		if got, ok := after.objects[name]; !ok {
			t.Errorf("%s lost by migration 3", name)
		} else if got != ddl {
			t.Errorf("%s changed by migration 3:\n got %s\nwant %s", name, got, ddl)
		}
	}
	// Every foreign key of schema 2 survives (alerts -> devices included).
	for tbl, fks := range before.fks {
		if !reflect.DeepEqual(after.fks[tbl], fks) {
			t.Errorf("foreign keys of %s = %q, want %q", tbl, after.fks[tbl], fks)
		}
	}
	if want := []string{"device_id -> devices(id) ON UPDATE NO ACTION ON DELETE CASCADE"}; !reflect.DeepEqual(after.fks["alerts"], want) {
		t.Errorf("foreign keys of alerts = %q, want %q", after.fks["alerts"], want)
	}
	if want := []string{"device_id -> devices(id) ON UPDATE NO ACTION ON DELETE CASCADE"}; !reflect.DeepEqual(after.fks["probes"], want) {
		t.Errorf("foreign keys of probes = %q, want %q", after.fks["probes"], want)
	}
	var ddl string
	if err := db.QueryRow(`SELECT sql FROM sqlite_master WHERE type = 'table' AND name = 'alerts'`).Scan(&ddl); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(ddl, "alerts_new") {
		t.Errorf("alerts DDL still names the temporary table: %s", ddl)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM sqlite_master WHERE name = 'alerts_new'`); n != 0 {
		t.Error("alerts_new left behind")
	}
	if n := queryInt(t, st, `SELECT "notnull" FROM pragma_table_info('alerts') WHERE name = 'device_id'`); n != 0 {
		t.Error("alerts.device_id is still NOT NULL")
	}

	// The engine's reads work on the migrated rows.
	firing, err := st.ListFiringAlerts(ctx)
	if err != nil || len(firing) != 2 || firing[0].ID != 10 || firing[0].DeviceName != "nas" || firing[1].ID != 12 {
		t.Fatalf("ListFiringAlerts = %+v, %v", firing, err)
	}

	// An alert without a device (a probe run by the hub) can now be stored.
	mustExec(t, st, `INSERT INTO alerts(id, rule_id, device_id, "key", kind, severity, title, detail, fired_at)
		VALUES(20, NULL, NULL, 'probe:9', 'probe', 'critical', 'cert', 'expires soon', 4000)`)
	// The unique index on firing keys still holds, foreign keys are enforced.
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO alerts(device_id, "key", kind, severity, title, detail, fired_at)
			VALUES(1, 'rule:4:dev:1:', 'metric', 'warning', 't', 'd', 5000)`)
		return err
	}); err == nil {
		t.Error("a second firing alert with the same key was accepted")
	}
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO alerts(device_id, "key", kind, severity, title, detail, fired_at)
			VALUES(99, 'offline:dev:99', 'offline', 'critical', 't', 'd', 5000)`)
		return err
	}); err == nil {
		t.Error("an alert of a device that does not exist was accepted")
	}

	if n := queryInt(t, st, `SELECT COUNT(*) FROM pragma_foreign_key_check`); n != 0 {
		t.Errorf("foreign_key_check reports %d violations", n)
	}
	if problems, err := st.IntegrityCheck(ctx); err != nil || len(problems) != 0 {
		t.Fatalf("IntegrityCheck = %v, %v", problems, err)
	}

	// Deleting a device still cascades to its alerts only.
	mustExec(t, st, `DELETE FROM devices WHERE id = 2`)
	var ids string
	if err := db.QueryRow(`SELECT group_concat(id) FROM (SELECT id FROM alerts ORDER BY id)`).Scan(&ids); err != nil {
		t.Fatal(err)
	}
	if ids != "10,13,20" {
		t.Fatalf("alerts after deleting device 2 = %s, want 10,13,20", ids)
	}
	// ... and to its probes, whose results the probes_delete_results trigger removes.
	if err := db.QueryRow(`SELECT group_concat(id) FROM (SELECT id FROM probes ORDER BY id)`).Scan(&ids); err != nil {
		t.Fatal(err)
	}
	if ids != "5" {
		t.Fatalf("probes after deleting device 2 = %s, want 5", ids)
	}
	if n := queryInt(t, st, `SELECT (SELECT COUNT(*) FROM probe_results_raw) + (SELECT COUNT(*) FROM probe_results_1h)`); n != 0 {
		t.Fatalf("%d probe results left after their probes were deleted", n)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM silences`); n != 3 {
		t.Fatalf("silences after deleting device 2 = %d, want 3", n)
	}
}

// Every read of alerts copes with a NULL device_id: it reads as DeviceID 0
// with an empty device name, and per-device counts leave such alerts out.
func TestAlertWithoutDeviceReads(t *testing.T) {
	ctx := context.Background()
	st, _ := openTest(t)
	dev := mustDevice(t, st, "web-1")
	if _, err := st.InsertAlert(ctx, &Alert{DeviceID: dev, Key: "offline:dev:1", Kind: "offline", Severity: "critical",
		Title: "web-1 offline", Detail: "d", FiredAt: t0}); err != nil {
		t.Fatal(err)
	}
	mustExec(t, st, `INSERT INTO alerts(rule_id, device_id, "key", kind, severity, title, detail, fired_at)
		VALUES(NULL, NULL, 'probe:9', 'probe', 'critical', 'cert', 'expires soon', ?)`, t0+1)
	hubID := queryInt(t, st, `SELECT id FROM alerts WHERE "key" = 'probe:9'`)

	firing, err := st.ListFiringAlerts(ctx)
	if err != nil {
		t.Fatalf("ListFiringAlerts: %v", err)
	}
	if len(firing) != 2 || firing[0].DeviceID != dev || firing[0].DeviceName != "web-1" ||
		firing[1].ID != hubID || firing[1].DeviceID != 0 || firing[1].DeviceName != "" {
		t.Fatalf("ListFiringAlerts = %+v", firing)
	}
	a, err := st.GetAlert(ctx, hubID)
	if err != nil || a.DeviceID != 0 || a.DeviceName != "" || a.Key != "probe:9" {
		t.Fatalf("GetAlert = %+v, %v", a, err)
	}
	all, _, err := st.ListAlerts(ctx, AlertFilter{State: "all", Limit: 10})
	if err != nil || len(all) != 2 {
		t.Fatalf("ListAlerts = %+v, %v", all, err)
	}
	byDev, _, err := st.ListAlerts(ctx, AlertFilter{State: "all", DeviceID: dev, Limit: 10})
	if err != nil || len(byDev) != 1 || byDev[0].DeviceID != dev {
		t.Fatalf("ListAlerts(device) = %+v, %v", byDev, err)
	}
	if err := st.AckAlert(ctx, hubID, "alice", t0+2); err != nil {
		t.Fatalf("AckAlert: %v", err)
	}
	if err := st.ResolveAlert(ctx, AlertRef{ID: hubID, Key: "probe:9", FiredAt: t0 + 1}, t0+3); err != nil {
		t.Fatalf("ResolveAlert: %v", err)
	}
	mustExec(t, st, `INSERT INTO alerts(device_id, "key", kind, severity, title, detail, fired_at)
		VALUES(NULL, 'probe:10', 'probe', 'warning', 'dns', 'nxdomain', ?)`, t0+4)
	counts, err := st.FiringAlertCounts(ctx)
	if err != nil || !reflect.DeepEqual(counts, map[int64]int{dev: 1, 0: 1}) {
		t.Fatalf("FiringAlertCounts = %v, %v; want device %d and the hub (0) once each", counts, err, dev)
	}
}

// A v0.2 binary (it knows migrations 1 and 2) refuses a schema-3 database.
func TestSchema2BinaryRefusesSchema3(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ovp.db")
	st, err := Open(ctx, path, clock.NewFake(time.UnixMilli(t0)))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	ms, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	err = migrateTo(ctx, db, ms[:2])
	if err == nil || !strings.Contains(err.Error(), "newer than this binary supports (2)") {
		t.Fatalf("err = %v, want the newer-schema refusal", err)
	}
	if v, err := FileSchemaVersion(ctx, path); err != nil || int64(v) != latestVersion(t) {
		t.Fatalf("schema version after the refusal = %d, %v", v, err)
	}
}

// Migration 3 runs in one transaction: when it fails half-way (here after the
// alerts rebuild), the database stays at schema 2 with the old alerts table.
func TestMigration0003FailureLeavesSchema2Intact(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ovp.db")
	schema2Database(t, path)
	ms, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	broken := ms[2]
	broken.sql += "\nINSERT INTO no_such_table VALUES (1);\n"

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	before := alertRows(t, db)
	p2Before := p2TableDump(t, db)
	if err := migrateTo(ctx, db, []migration{ms[0], ms[1], broken}); err == nil || !strings.Contains(err.Error(), "no_such_table") {
		t.Fatalf("migrateTo = %v, want the failure of the broken migration", err)
	}
	var v, notNull int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil || v != 2 {
		t.Fatalf("user_version = %d, %v; want 2", v, err)
	}
	if err := db.QueryRow(`SELECT "notnull" FROM pragma_table_info('alerts') WHERE name = 'device_id'`).Scan(&notNull); err != nil || notNull != 1 {
		t.Fatalf("alerts.device_id notnull = %d, %v; want the schema-2 table", notNull, err)
	}
	if got := alertRows(t, db); !reflect.DeepEqual(got, before) {
		t.Fatalf("alert rows after the failed migration:\n got %q\nwant %q", got, before)
	}
	// The p2-02 rebuilds are rolled back too.
	if err := db.QueryRow(`SELECT "notnull" FROM pragma_table_info('probes') WHERE name = 'device_id'`).Scan(&notNull); err != nil || notNull != 1 {
		t.Fatalf("probes.device_id notnull = %d, %v; want the schema-2 table", notNull, err)
	}
	var newCols int
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM pragma_table_info('silences') WHERE name = 'tz')
		+ (SELECT COUNT(*) FROM pragma_table_info('probe_results_raw') WHERE name = 'value')`).Scan(&newCols); err != nil || newCols != 0 {
		t.Fatalf("%d p2-02 columns survived the failed migration (err %v)", newCols, err)
	}
	if got := p2TableDump(t, db); !reflect.DeepEqual(got, p2Before) {
		t.Fatalf("probe/silence rows after the failed migration:\n got %q\nwant %q", got, p2Before)
	}
}
