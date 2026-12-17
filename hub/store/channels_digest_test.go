package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// TestMigration9AddsChannelDigest upgrades a schema-version-8 database that
// holds one channel and checks that migration 9 adds channels.digest_sec,
// 0 for the existing row, and that the column takes only the allowed periods.
func TestMigration9AddsChannelDigest(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ovp.db")
	ms, err := loadMigrations()
	if err != nil {
		t.Fatalf("load migrations: %v", err)
	}
	if len(ms) < 9 || ms[8].version != 9 || ms[8].name != "0009_v08.sql" {
		t.Fatalf("migration 9 is not 0009_v08.sql: %d migrations", len(ms))
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	for _, m := range ms[:8] {
		if _, err := db.ExecContext(ctx, m.sql); err != nil {
			t.Fatalf("apply %s: %v", m.name, err)
		}
	}
	for _, q := range []string{
		`PRAGMA user_version = 8`,
		`INSERT INTO channels(id, name, type, config_enc, enabled, min_severity, created_at) VALUES (4, 'ops', 'webhook', x'01', 1, 'warning', 7)`,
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
		t.Fatalf("open (upgrade from version 8): %v", err)
	}
	defer st.Close()

	c, err := st.GetChannel(ctx, 4)
	if err != nil {
		t.Fatalf("get channel: %v", err)
	}
	if c.DigestSec != 0 || c.MinSeverity != "warning" || c.CreatedAt != 7 {
		t.Fatalf("old channel after upgrade: %+v", c)
	}
	for _, sec := range []int{60, 300, 900, 1800, 0} {
		mustExec(t, st, `UPDATE channels SET digest_sec = ? WHERE id = 4`, sec)
	}
	err = st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE channels SET digest_sec = 120 WHERE id = 4`)
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "CHECK constraint failed") {
		t.Fatalf("digest_sec = 120: got %v, want a CHECK failure", err)
	}
}

func TestChannelDigestRoundTrip(t *testing.T) {
	st := p5Store(t)
	ctx := context.Background()

	id, err := st.CreateChannel(ctx, &Channel{Name: "ops", Type: "webhook", ConfigEnc: []byte{1}, Enabled: true, MinSeverity: "info", DigestSec: 300, CreatedAt: 1})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := st.GetChannel(ctx, id)
	if err != nil || got.DigestSec != 300 {
		t.Fatalf("get: %+v, %v", got, err)
	}
	got.DigestSec = 1800
	if err := st.UpdateChannel(ctx, got); err != nil {
		t.Fatalf("update: %v", err)
	}
	list, err := st.ListChannels(ctx)
	if err != nil || len(list) != 1 || list[0].DigestSec != 1800 {
		t.Fatalf("list: %+v, %v", list, err)
	}
	if _, err := st.CreateChannel(ctx, &Channel{Name: "bad", Type: "webhook", ConfigEnc: []byte{1}, Enabled: true, MinSeverity: "info", DigestSec: 120, CreatedAt: 1}); err == nil ||
		!strings.Contains(err.Error(), "CHECK constraint failed") {
		t.Fatalf("create with digest_sec 120: got %v, want a CHECK failure", err)
	}
	if InstallLocaleKey != "install.locale" {
		t.Fatalf("InstallLocaleKey = %q", InstallLocaleKey)
	}
}
