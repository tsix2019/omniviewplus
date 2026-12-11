package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// VacuumInto writes a consistent snapshot of the database to file, which
// must not exist yet. Buffered rows are committed first.
//
// The snapshot runs on a connection of its own, not on the writer
// goroutine: in WAL mode VACUUM INTO reads a consistent snapshot while
// writes go on committing, so a long backup never stalls logins, audit
// entries, alerts or sample batches. Callers serialise backups themselves.
//
// The name is made absolute, so SQLite never reads it as a URI ("file:...")
// or a special name (":memory:"). The file is created exclusively with mode
// 0600 before VACUUM INTO fills it: an existing file (even an empty one,
// which VACUUM INTO itself would accept) or a symlink is refused, and the
// snapshot, which holds credentials, is private on Unix. Validating where
// the snapshot may go is up to the caller.
func (s *Store) VacuumInto(ctx context.Context, file string) error {
	if file == "" {
		return errors.New("store: vacuum into: empty file name")
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		return fmt.Errorf("store: vacuum into: %w", err)
	}
	// Flush fails with ErrClosed once the store is closed.
	if err := s.Flush(ctx); err != nil {
		return fmt.Errorf("store: vacuum into: %w", err)
	}
	// A dedicated connection without query_only: the reader pool refuses
	// the writes VACUUM INTO makes to the output database.
	db, err := sql.Open("sqlite", s.path+"?"+basePragmas)
	if err != nil {
		return fmt.Errorf("store: vacuum into: %w", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	f, err := os.OpenFile(abs, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("store: vacuum into: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(abs)
		return fmt.Errorf("store: vacuum into: %w", err)
	}
	if s.beforeVacuum != nil {
		s.beforeVacuum()
	}
	if _, err := db.ExecContext(ctx, `VACUUM INTO ?`, abs); err != nil {
		_ = os.Remove(abs)
		return fmt.Errorf("store: vacuum into: %w", err)
	}
	// While the snapshot held its read transaction, checkpoints could not
	// get past it, so the WAL grew with every write meanwhile and would keep
	// that high-water size on disk. Truncate it now. The snapshot is done
	// either way: a checkpoint that fails (say, busy) is only logged.
	if err := s.submit(context.WithoutCancel(ctx), writeOp{checkpoint: true}); err != nil {
		s.log.Warn("store: could not truncate the WAL after a backup", "err", err)
	}
	return nil
}

// IntegrityCheck runs PRAGMA integrity_check and returns the problems it
// reports; the result is empty for a healthy database.
func (s *Store) IntegrityCheck(ctx context.Context) ([]string, error) {
	rows, err := s.r.QueryContext(ctx, `PRAGMA integrity_check`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var problems []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return nil, err
		}
		if line != "ok" {
			problems = append(problems, line)
		}
	}
	return problems, rows.Err()
}

// SchemaVersion returns PRAGMA user_version.
func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	var v int
	err := s.r.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&v)
	return v, err
}

// truncateWAL checkpoints the whole WAL into the database and truncates the
// WAL file to zero bytes. It runs on the writer goroutine, between
// transactions, so none of the store's own writes competes with it; readers
// are short, and busy_timeout bounds the wait for them.
func (s *Store) truncateWAL(ctx context.Context) error {
	var busy, logFrames, checkpointed int
	if err := s.w.QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &logFrames, &checkpointed); err != nil {
		return err
	}
	if busy != 0 {
		return errors.New("wal checkpoint was blocked by a reader")
	}
	return nil
}
