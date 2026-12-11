package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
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
	// that high-water size on disk. Truncate it now if no reader is in the
	// way (truncateWAL never waits for one); otherwise journal_size_limit
	// cuts it back later. The snapshot is done either way, so a checkpoint
	// that fails is only logged.
	if err := s.submit(context.WithoutCancel(ctx), writeOp{checkpoint: true}); err != nil {
		s.log.Info("store: could not truncate the WAL after a backup", "err", err)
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

// truncateWAL checkpoints as much of the WAL as it can into the database
// and, if no reader still needs any of it, truncates the WAL file to zero
// bytes. It runs on the writer goroutine, between transactions, so none of
// the store's own writes competes with it.
//
// It never waits for readers: the busy handler is off for the checkpoint,
// so TRUNCATE does what PASSIVE does and then truncates only if that is
// possible right away (it returns busy otherwise). Waiting would stall
// every write behind the writer goroutine for up to busy_timeout. A WAL
// left large is cut back later by the writer's journal_size_limit, the
// next time the WAL restarts after a full checkpoint.
func (s *Store) truncateWAL(ctx context.Context) (err error) {
	conn, err := s.w.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() {
		// The writer must get its busy timeout back: another process (an
		// ovp-hub CLI command) may write to the same database. A
		// connection that cannot be restored is discarded instead.
		if _, rerr := conn.ExecContext(context.WithoutCancel(ctx), `PRAGMA busy_timeout = `+strconv.Itoa(busyTimeoutMS)); rerr != nil {
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
			err = errors.Join(err, rerr)
		}
		conn.Close()
	}()
	if _, err := conn.ExecContext(ctx, `PRAGMA busy_timeout = 0`); err != nil {
		return err
	}
	var busy, logFrames, checkpointed int
	if err := conn.QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &logFrames, &checkpointed); err != nil {
		return err
	}
	if busy != 0 {
		return errors.New("wal checkpoint was blocked by a reader; the WAL is cut back once it restarts")
	}
	return nil
}
