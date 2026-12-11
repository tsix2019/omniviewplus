package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

func TestSnapshotFileWhileOpenAndReadOnly(t *testing.T) {
	ctx := context.Background()
	// A space and a '#' check the file: URI escaping.
	dir := filepath.Join(t.TempDir(), "data dir #1")
	src := filepath.Join(dir, "ovp.db")
	st, err := Open(ctx, src, clock.Real())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	mustExec(t, st, `INSERT INTO settings(key, value) VALUES('snap', 'before')`)

	latest, err := LatestSchemaVersion()
	if err != nil || latest < 1 {
		t.Fatalf("LatestSchemaVersion = %d, %v", latest, err)
	}
	if v, err := FileSchemaVersion(ctx, src); err != nil || v != latest {
		t.Fatalf("FileSchemaVersion = %d, %v; want %d", v, err, latest)
	}

	dst := filepath.Join(dir, "ovp.db.snap")
	if err := SnapshotFile(ctx, src, dst); err != nil {
		t.Fatal(err)
	}
	mustExec(t, st, `UPDATE settings SET value = 'after' WHERE key = 'snap'`)

	if v, err := FileSchemaVersion(ctx, dst); err != nil || v != latest {
		t.Fatalf("snapshot schema version = %d, %v; want %d", v, err, latest)
	}
	db, err := openReadOnly(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var got string
	if err := db.QueryRow(`SELECT value FROM settings WHERE key = 'snap'`).Scan(&got); err != nil || got != "before" {
		t.Fatalf("snapshot value = %q, %v; want \"before\"", got, err)
	}
	if _, err := db.Exec(`INSERT INTO settings(key, value) VALUES('x', 'y')`); err == nil {
		t.Fatal("a read-only connection accepted a write")
	}

	// dst exists now: SnapshotFile never overwrites.
	if err := SnapshotFile(ctx, src, dst); err == nil {
		t.Fatal("SnapshotFile overwrote an existing file")
	}
}

func TestFileSchemaVersionDoesNotCreateOrMigrate(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.db")
	if _, err := FileSchemaVersion(ctx, missing); err == nil {
		t.Fatal("FileSchemaVersion of a missing file succeeded")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("FileSchemaVersion created %s: %v", missing, err)
	}

	old := filepath.Join(dir, "old.db")
	raw, err := sql.Open("sqlite", old)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`CREATE TABLE marker(v); PRAGMA user_version = 0`); err != nil {
		t.Fatal(err)
	}
	raw.Close()
	if v, err := FileSchemaVersion(ctx, old); err != nil || v != 0 {
		t.Fatalf("FileSchemaVersion = %d, %v; want 0", v, err)
	}
	if v, err := FileSchemaVersion(ctx, old); err != nil || v != 0 {
		t.Fatalf("second FileSchemaVersion = %d, %v; want 0 (nothing migrated)", v, err)
	}
}
