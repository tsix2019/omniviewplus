package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

type migration struct {
	version int
	name    string
	sql     string
}

// loadMigrations reads the embedded migrations/NNNN_name.sql files and checks
// that the versions are exactly 1..N.
func loadMigrations() ([]migration, error) { return loadMigrationsFrom(migrationFS) }

func loadMigrationsFrom(fsys fs.FS) ([]migration, error) {
	entries, err := fs.ReadDir(fsys, "migrations")
	if err != nil {
		return nil, err
	}
	var ms []migration
	for _, e := range entries {
		num, _, ok := strings.Cut(e.Name(), "_")
		if !ok {
			return nil, fmt.Errorf("store: bad migration file name %q", e.Name())
		}
		v, err := strconv.Atoi(num)
		if err != nil {
			return nil, fmt.Errorf("store: bad migration file name %q", e.Name())
		}
		data, err := fs.ReadFile(fsys, "migrations/"+e.Name())
		if err != nil {
			return nil, err
		}
		ms = append(ms, migration{version: v, name: e.Name(), sql: string(data)})
	}
	sort.Slice(ms, func(i, j int) bool { return ms[i].version < ms[j].version })
	for i, m := range ms {
		if m.version != i+1 {
			return nil, fmt.Errorf("store: migration %s breaks the 1..N sequence", m.name)
		}
	}
	return ms, nil
}

// migrate applies every migration newer than PRAGMA user_version, each in its
// own transaction. Migrations are forward-only.
func migrate(ctx context.Context, db *sql.DB) error {
	ms, err := loadMigrations()
	if err != nil {
		return err
	}
	return migrateTo(ctx, db, ms)
}

// migrateTo is migrate with the migrations this binary knows passed in, so
// tests can play an older binary. It refuses a database whose schema is
// newer than the last of ms.
func migrateTo(ctx context.Context, db *sql.DB, ms []migration) error {
	var cur int
	if err := db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&cur); err != nil {
		return fmt.Errorf("store: read schema version: %w", err)
	}
	if cur < 0 {
		return fmt.Errorf("store: invalid database schema version %d", cur)
	}
	if cur > len(ms) {
		return fmt.Errorf("store: database schema version %d is newer than this binary supports (%d)", cur, len(ms))
	}
	return applyMigrations(ctx, db, ms[cur:])
}

// applyMigrations runs each migration in its own BEGIN IMMEDIATE transaction
// (the writer DSN sets _txlock=immediate). It re-reads user_version inside the
// transaction and skips a migration that another process applied after our
// first read, so concurrent opens of a fresh database do not collide.
func applyMigrations(ctx context.Context, db *sql.DB, ms []migration) error {
	for _, m := range ms {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		var cur int
		if err := tx.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&cur); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("store: read schema version: %w", err)
		}
		if cur >= m.version {
			_ = tx.Rollback()
			continue
		}
		if _, err := tx.ExecContext(ctx, m.sql); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("store: migration %s: %w", m.name, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, m.version)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("store: migration %s: %w", m.name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("store: migration %s: %w", m.name, err)
		}
	}
	return nil
}
