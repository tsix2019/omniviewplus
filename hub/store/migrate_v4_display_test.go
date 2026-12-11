package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// TestMigration4DisplayUpgradeKeepsData builds a schema-version-3 database
// from migrations 1..3, adds rows, opens it with Open (which applies 4..N)
// and checks that migration 4 creates the display tables without touching
// existing rows.
func TestMigration4DisplayUpgradeKeepsData(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ovp.db")

	ms, err := loadMigrations()
	if err != nil {
		t.Fatalf("load migrations: %v", err)
	}
	if len(ms) < 4 || ms[3].name != "0004_v04.sql" {
		t.Fatalf("migration 4 must be hub/store/migrations/0004_v04.sql (found %d migrations)", len(ms))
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
		`INSERT INTO users(id, username, password_hash, role, created_at) VALUES (7, 'keeper', 'x', 'admin', 1)`,
		`INSERT INTO devices(id, name, token_hash, created_at) VALUES (9, 'kept-device', 'h9', 1)`,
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

	var version int
	if err := st.Reader().QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		t.Fatalf("user_version: %v", err)
	}
	if version != len(ms) {
		t.Fatalf("user_version = %d, want %d", version, len(ms))
	}
	for _, table := range []string{"dashboards", "status_pages", "status_incidents"} {
		var n int
		if err := st.Reader().QueryRowContext(ctx,
			`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&n); err != nil {
			t.Fatalf("sqlite_master: %v", err)
		}
		if n != 1 {
			t.Errorf("table %s missing after migration 4", table)
		}
	}
	var idx int
	if err := st.Reader().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'status_pages_domain'`).Scan(&idx); err != nil {
		t.Fatalf("sqlite_master: %v", err)
	}
	if idx != 1 {
		t.Errorf("index status_pages_domain missing")
	}

	var username, device string
	if err := st.Reader().QueryRowContext(ctx, `SELECT username FROM users WHERE id = 7`).Scan(&username); err != nil || username != "keeper" {
		t.Errorf("user row lost: %q, %v", username, err)
	}
	if err := st.Reader().QueryRowContext(ctx, `SELECT name FROM devices WHERE id = 9`).Scan(&device); err != nil || device != "kept-device" {
		t.Errorf("device row lost: %q, %v", device, err)
	}
}

// TestMigration4DisplayUpgradeFromPhase1 opens a phase-1 (user_version 1)
// database, so that migrations 2, 3 and 4 run in one Open, and checks that
// the display tables exist and the phase-1 rows survive.
func TestMigration4DisplayUpgradeFromPhase1(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ovp.db")
	schema, err := os.ReadFile("testdata/schema_v1.sql")
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	for _, q := range []string{
		string(schema),
		`PRAGMA user_version = 1`,
		`INSERT INTO users(id, username, password_hash, role, created_at) VALUES (7, 'keeper', 'x', 'admin', 1)`,
		`INSERT INTO devices(id, name, token_hash, created_at) VALUES (9, 'kept-device', 'h9', 1)`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("fixture: %v", err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("raw close: %v", err)
	}

	st, err := Open(ctx, path, clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatalf("open (upgrade from version 1): %v", err)
	}
	defer st.Close()

	if v := queryInt(t, st, `PRAGMA user_version`); v != latestVersion(t) || v < 4 {
		t.Fatalf("user_version = %d, want %d (at least 4)", v, latestVersion(t))
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM sqlite_master
		WHERE (type = 'table' AND name IN ('dashboards', 'status_pages', 'status_incidents'))
		   OR (type = 'index' AND name = 'status_pages_domain')`); n != 4 {
		t.Fatalf("display tables and index after upgrade from phase 1: %d of 4", n)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM users WHERE id = 7 AND username = 'keeper'`); n != 1 {
		t.Errorf("user row lost")
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM devices WHERE id = 9 AND name = 'kept-device'`); n != 1 {
		t.Errorf("device row lost")
	}
}
