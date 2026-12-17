package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// Migration 10 adds the period of the scheduled send before the last one
// (phase 6 item 13). A report stored before it keeps its last send and
// period and has no previous one.
func TestMigration10AddsThePreviousReportPeriod(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ovp.db")
	clk := clock.NewFake(time.UnixMilli(1_800_000_000_000))
	st, err := Open(ctx, path, clk)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, st, `INSERT INTO reports (id, name, period, scope_type, last_sent_at, last_period_start, last_period_end, created_at)
		VALUES (1, 'kept', 'weekly', 'global', 5000, 400, 4000, 1)`)
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	// Back to the schema before migration 10.
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`ALTER TABLE reports DROP COLUMN prev_period_start`, `ALTER TABLE reports DROP COLUMN prev_period_end`,
		`PRAGMA user_version = 9`} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	st, err = Open(ctx, path, clk)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer st.Close()
	if v := queryInt(t, st, `PRAGMA user_version`); v != latestVersion(t) {
		t.Fatalf("user_version = %d, want %d", v, latestVersion(t))
	}
	r, err := st.GetReport(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if r.LastSentAt == nil || *r.LastSentAt != 5000 || r.LastPeriodStart == nil || *r.LastPeriodStart != 400 ||
		r.LastPeriodEnd == nil || *r.LastPeriodEnd != 4000 || r.PrevPeriodStart != nil || r.PrevPeriodEnd != nil {
		t.Fatalf("after the migration: %+v", r)
	}
}
