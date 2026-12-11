package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// t0 is 2027-01-15T08:00:00Z, aligned to a full hour.
const t0 = int64(1_800_000_000_000)

func openTest(t *testing.T) (*Store, *clock.Fake) {
	t.Helper()
	clk := clock.NewFake(time.UnixMilli(t0))
	st, err := Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st, clk
}

func mustExec(t *testing.T, st *Store, q string, args ...any) {
	t.Helper()
	err := st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(q, args...)
		return err
	})
	if err != nil {
		t.Fatalf("exec %q: %v", q, err)
	}
}

func queryInt(t *testing.T, st *Store, q string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := st.Reader().QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("query %q: %v", q, err)
	}
	return n
}

func mustDevice(t *testing.T, st *Store, name string) int64 {
	t.Helper()
	mustExec(t, st, `INSERT INTO devices(name, token_hash, created_at) VALUES(?, ?, ?)`, name, "hash-"+name, t0)
	return queryInt(t, st, `SELECT id FROM devices WHERE name = ?`, name)
}

// latestVersion is the schema version Open migrates to: the number of
// embedded migrations.
func latestVersion(t *testing.T) int64 {
	t.Helper()
	ms, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	return int64(len(ms))
}
