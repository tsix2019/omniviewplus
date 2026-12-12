package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// TestMigration4AddsAlertFacts upgrades a schema-version-3 database holding
// one alert and checks that migration 4 adds alerts.facts, empty for the
// existing row (D40: appended to 0004_v04.sql), and that GetAlert reads it.
func TestMigration4AddsAlertFacts(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ovp.db")
	ms, err := loadMigrations()
	if err != nil {
		t.Fatalf("load migrations: %v", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	for _, m := range ms[:3] {
		if _, err := db.ExecContext(ctx, m.sql); err != nil {
			t.Fatalf("apply %s: %v", m.name, err)
		}
	}
	for _, q := range []string{
		`PRAGMA user_version = 3`,
		`INSERT INTO devices(id, name, token_hash, created_at) VALUES (9, 'kept-device', 'h9', 1)`,
		`INSERT INTO alerts(id, rule_id, device_id, key, kind, severity, title, detail, value, fired_at)
			VALUES (5, 2, 9, 'offline:dev:9', 'offline', 'critical', 'Device offline: kept-device', 'No report for 300s (threshold 90s)', NULL, 1000)`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("raw close: %v", err)
	}

	st, err := Open(ctx, path, clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatalf("open (upgrade from version 3): %v", err)
	}
	defer st.Close()

	if n := queryInt(t, st, `SELECT COUNT(*) FROM pragma_table_info('alerts') WHERE name = 'facts'`); n != 1 {
		t.Fatalf("alerts.facts missing after migration 4")
	}
	a, err := st.GetAlert(ctx, 5)
	if err != nil {
		t.Fatalf("get alert: %v", err)
	}
	if a.Facts != "" || a.Detail != "No report for 300s (threshold 90s)" {
		t.Fatalf("old alert after upgrade: facts %q, detail %q", a.Facts, a.Detail)
	}
}

// TestInsertAlertStoresFacts checks that the facts JSON round-trips through
// InsertAlert and every alert read.
func TestInsertAlertStoresFacts(t *testing.T) {
	ctx := context.Background()
	st, _ := openTest(t)
	const facts = `{"gap_sec":300,"threshold":90}`
	id, err := st.InsertAlert(ctx, &Alert{Key: "probe:1", Kind: "probe", Severity: "warning", Title: "t", Detail: "d", FiredAt: 1, Facts: facts})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	a, err := st.GetAlert(ctx, id)
	if err != nil || a.Facts != facts {
		t.Fatalf("get: %+v, %v", a, err)
	}
	firing, err := st.ListFiringAlerts(ctx)
	if err != nil || len(firing) != 1 || firing[0].Facts != facts {
		t.Fatalf("firing: %+v, %v", firing, err)
	}
	list, _, err := st.ListAlerts(ctx, AlertFilter{Limit: 10})
	if err != nil || len(list) != 1 || list[0].Facts != facts {
		t.Fatalf("list: %+v, %v", list, err)
	}
}
