package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

// migration2SQL returns the embedded SQL of schema version 2
// (migrations/0002_v02.sql), as the migration runner would execute it.
func migration2SQL(t *testing.T) string {
	t.Helper()
	ms, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) < 2 {
		t.Fatalf("found %d migrations, want at least 2 (is migrations/0002_v02.sql there?)", len(ms))
	}
	if ms[1].version != 2 {
		t.Fatalf("second migration is %s with version %d, want version 2", ms[1].name, ms[1].version)
	}
	return ms[1].sql
}

// The parts of the version-1 schema that migration 2 touches (spec 8.3).
const v1Subset = `
CREATE TABLE devices (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  fingerprint TEXT NOT NULL DEFAULT '',
  grp TEXT NOT NULL DEFAULT '',
  note TEXT NOT NULL DEFAULT '',
  hostname TEXT NOT NULL DEFAULT '',
  os TEXT NOT NULL DEFAULT '', arch TEXT NOT NULL DEFAULT '',
  platform TEXT NOT NULL DEFAULT '', kernel TEXT NOT NULL DEFAULT '',
  agent_version TEXT NOT NULL DEFAULT '',
  install_type TEXT NOT NULL DEFAULT '',
  unsupported TEXT NOT NULL DEFAULT '[]',
  last_seen INTEGER NOT NULL DEFAULT 0,
  last_ip TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
);
CREATE TABLE device_inventory (
  device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK (kind IN ('hardware','netinfo')),
  json TEXT NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (device_id, kind)
);
INSERT INTO devices (id, name, token_hash, created_at) VALUES (1, 'nas', 'h1', 1000), (2, 'vps', 'h2', 2000);
INSERT INTO device_inventory (device_id, kind, json, updated_at) VALUES
  (1, 'hardware', '{"cpu":"x"}', 1111),
  (1, 'netinfo', '{"ipv4":"1.2.3.4"}', 2222);
`

func TestMigration0002KeepsDataAndWidensKinds(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "v1.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1) // PRAGMA foreign_keys is per connection
	if _, err := db.ExecContext(ctx, "PRAGMA foreign_keys = ON"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, v1Subset); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO device_inventory VALUES (1, 'containers', '{}', 1)`); err == nil {
		t.Fatal("precondition: version 1 must reject kind 'containers'")
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, migration2SQL(t)); err != nil {
		t.Fatalf("migration 2: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	// Existing rows survive.
	var js string
	var at int64
	if err := db.QueryRowContext(ctx,
		`SELECT json, updated_at FROM device_inventory WHERE device_id = 1 AND kind = 'hardware'`).Scan(&js, &at); err != nil {
		t.Fatal(err)
	}
	if js != `{"cpu":"x"}` || at != 1111 {
		t.Fatalf("hardware row = %q, %d", js, at)
	}
	var n int
	db.QueryRowContext(ctx, `SELECT count(*) FROM device_inventory`).Scan(&n)
	if n != 2 {
		t.Fatalf("rows = %d, want 2", n)
	}
	db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE name = 'device_inventory_new'`).Scan(&n)
	if n != 0 {
		t.Fatal("temporary table left behind")
	}

	// The four snapshot kinds are accepted, anything else is not.
	for _, kind := range []string{"containers", "smart", "pools", "services"} {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO device_inventory (device_id, kind, json, updated_at) VALUES (2, ?, '{}', 5)`, kind); err != nil {
			t.Errorf("kind %q rejected: %v", kind, err)
		}
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO device_inventory (device_id, kind, json, updated_at) VALUES (2, 'bogus', '{}', 5)`); err == nil {
		t.Error("kind 'bogus' accepted")
	}
	// The primary key still holds.
	if _, err := db.ExecContext(ctx,
		`INSERT INTO device_inventory (device_id, kind, json, updated_at) VALUES (1, 'hardware', '{}', 5)`); err == nil {
		t.Error("duplicate (device_id, kind) accepted")
	}

	// devices.capabilities exists with the default.
	var caps string
	if err := db.QueryRowContext(ctx, `SELECT capabilities FROM devices WHERE id = 1`).Scan(&caps); err != nil {
		t.Fatal(err)
	}
	if caps != "[]" {
		t.Fatalf("capabilities default = %q", caps)
	}

	// The foreign key still cascades.
	if _, err := db.ExecContext(ctx, `DELETE FROM devices WHERE id = 2`); err != nil {
		t.Fatal(err)
	}
	db.QueryRowContext(ctx, `SELECT count(*) FROM device_inventory WHERE device_id = 2`).Scan(&n)
	if n != 0 {
		t.Fatalf("inventory rows of a deleted device = %d, want 0", n)
	}
}
