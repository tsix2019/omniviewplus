// Package store is the hub's SQLite persistence layer. Every write goes
// through one writer goroutine; reads use a separate read-only pool.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/fsperm"
)

const (
	flushInterval = time.Second
	batchMax      = 5000
	readerConns   = 4

	// walSizeLimit is the writer's journal_size_limit: whenever the WAL is
	// restarted after a full checkpoint, a file grown beyond this (while a
	// backup or a long read held checkpoints back) is cut back to it. It
	// is about the size the default auto-checkpoint (1000 pages) lets the
	// WAL reach, so normal operation seldom truncates.
	walSizeLimit = 4 << 20 // the journal_size_limit in writerDSN

	busyTimeoutMS = 5000 // the busy_timeout in basePragmas
	basePragmas   = "_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)"
	writerDSN     = basePragmas + "&_pragma=synchronous(NORMAL)&_pragma=journal_size_limit(4194304)&_txlock=immediate" // WAL: see enableWAL
	readerDSN     = basePragmas + "&_pragma=query_only(1)"
)

var (
	ErrNotFound = errors.New("store: not found")
	ErrClosed   = errors.New("store: closed")
)

type Store struct {
	path string // database file, for VacuumInto's own connection
	clk  clock.Clock
	log  *slog.Logger
	w    *sql.DB // single connection, used only by the writer goroutine
	r    *sql.DB // read-only pool

	ops  chan writeOp
	wake chan struct{} // nudges the writer when a batch is full
	quit chan struct{}
	done chan struct{}

	closeOnce sync.Once
	closeErr  error

	b batch

	// beforeVacuum, when set by a test, runs right before VACUUM INTO.
	beforeVacuum func()
}

// writeOp is one unit of work for the writer goroutine. Exactly one of fn,
// flush and checkpoint is set.
type writeOp struct {
	ctx        context.Context
	fn         func(tx *sql.Tx) error // runs inside a transaction
	after      func()                 // with fn: runs on the writer goroutine once fn's transaction has committed
	flush      bool                   // force-commit the buffered batch
	checkpoint bool                   // truncate the WAL if no reader needs it (truncateWAL), outside a transaction
	res        chan error
}

// Open opens (creating and migrating if necessary) the database at path.
// The directory holding path must be dedicated to the hub: on Windows Open
// gives it a protected DACL (SYSTEM, Administrators and the owner only).
func Open(ctx context.Context, path string, clk clock.Clock) (*Store, error) {
	if err := protect(path); err != nil {
		return nil, err
	}
	w, err := sql.Open("sqlite", path+"?"+writerDSN)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	w.SetMaxOpenConns(1)
	if err := enableWAL(ctx, w); err != nil {
		_ = w.Close()
		return nil, err
	}
	if err := migrate(ctx, w); err != nil {
		_ = w.Close()
		return nil, err
	}

	r, err := sql.Open("sqlite", path+"?"+readerDSN)
	if err != nil {
		_ = w.Close()
		return nil, fmt.Errorf("store: %w", err)
	}
	r.SetMaxOpenConns(readerConns)

	s := &Store{
		path: path,
		clk:  clk,
		log:  slog.Default(),
		w:    w,
		r:    r,
		ops:  make(chan writeOp, 64),
		wake: make(chan struct{}, 1),
		quit: make(chan struct{}),
		done: make(chan struct{}),
	}
	if err := s.initBatch(ctx); err != nil {
		_ = r.Close()
		_ = w.Close()
		return nil, fmt.Errorf("store: %w", err)
	}
	go s.loop()
	return s, nil
}

// walAttempts bounds how often enableWAL retries; each retry first waits
// (through the busy handler, up to busy_timeout) for the competing locks.
const walAttempts = 10

// enableWAL switches the database to WAL mode, which is persistent, so later
// connections (including the reader pool) use it without asking. The switch
// takes an exclusive lock without consulting the busy handler, so another
// connection that is reading or migrating a fresh database at the same time
// makes it fail with SQLITE_BUSY at once. On that error enableWAL waits with
// BEGIN EXCLUSIVE, which does use the busy handler, and tries again.
func enableWAL(ctx context.Context, db *sql.DB) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	defer conn.Close()
	for attempt := 1; ; attempt++ {
		var mode string
		err := conn.QueryRowContext(ctx, `PRAGMA journal_mode = WAL`).Scan(&mode)
		if err == nil {
			if mode != "wal" {
				return fmt.Errorf("store: journal_mode is %q, want wal", mode)
			}
			return nil
		}
		var se *sqlite.Error
		if !errors.As(err, &se) || se.Code()&0xff != sqlite3.SQLITE_BUSY || attempt == walAttempts {
			return fmt.Errorf("store: enable WAL: %w", err)
		}
		if _, err := conn.ExecContext(ctx, `BEGIN EXCLUSIVE`); err != nil {
			return fmt.Errorf("store: enable WAL: %w", err)
		}
		if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
			return fmt.Errorf("store: enable WAL: %w", err)
		}
	}
}

// protect creates the directory holding path, sets it to 0700 on Unix (if
// we own it) or gives it the protected DACL on Windows, then makes sure the
// database file exists with mode 0600 before SQLite opens it: SQLite creates
// the -wal and -shm files with the mode of the database file, so none of
// them is readable by other users.
func protect(path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	if err := tightenDir(dir); err != nil {
		return fmt.Errorf("store: protect data dir: %w", err)
	}
	if err := fsperm.RestrictDir(dir, fsperm.PrivateDirSDDL); err != nil {
		return fmt.Errorf("store: protect data dir: %w", err)
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Chmod(p, 0o600); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("store: %w", err)
		}
	}
	return nil
}

// Close flushes buffered rows, stops the writer and closes the database.
func (s *Store) Close() error {
	s.closeOnce.Do(func() {
		close(s.quit)
		<-s.done
		s.closeErr = errors.Join(s.r.Close(), s.w.Close())
	})
	return s.closeErr
}

// Reader returns the read-only connection pool.
func (s *Store) Reader() *sql.DB { return s.r }

// Write runs fn in a transaction on the writer goroutine. fn must not call
// Write (or any Store method that writes) itself.
func (s *Store) Write(ctx context.Context, fn func(tx *sql.Tx) error) error {
	return s.submit(ctx, writeOp{fn: fn})
}

// writeThen is Write with a function that runs on the writer goroutine right
// after the transaction committed, before the next batch commit. It is how a
// write changes the in-memory series cache: inner cache maps are only ever
// changed on the writer goroutine (see knownSeries).
func (s *Store) writeThen(ctx context.Context, fn func(tx *sql.Tx) error, after func()) error {
	return s.submit(ctx, writeOp{fn: fn, after: after})
}

func (s *Store) nowMS() int64 { return s.clk.Now().UnixMilli() }

func (s *Store) submit(ctx context.Context, op writeOp) error {
	op.ctx = ctx
	op.res = make(chan error, 1)
	select {
	case <-s.quit:
		return ErrClosed
	default:
	}
	select {
	case s.ops <- op:
	case <-ctx.Done():
		return ctx.Err()
	case <-s.quit:
		return ErrClosed
	}
	select {
	case err := <-op.res:
		return err
	case <-s.done:
		select {
		case err := <-op.res:
			return err
		default:
			return ErrClosed
		}
	}
}

func (s *Store) loop() {
	defer close(s.done)
	t := s.clk.NewTicker(flushInterval)
	defer t.Stop()
	for {
		select {
		case op := <-s.ops:
			_ = s.flush(false)
			s.handle(op)
		case <-t.C():
		case <-s.wake:
		case <-s.quit:
			for {
				select {
				case op := <-s.ops:
					s.handle(op)
					continue
				default:
				}
				break
			}
			_ = s.flush(true)
			return
		}
		_ = s.flush(false)
	}
}

func (s *Store) handle(op writeOp) {
	switch {
	case op.flush:
		op.res <- s.flush(true)
	case op.checkpoint:
		op.res <- s.truncateWAL(op.ctx)
	default:
		err := s.runTx(op.ctx, op.fn)
		if err == nil && op.after != nil {
			op.after()
		}
		op.res <- err
	}
}

// runTx must only be called on the writer goroutine.
func (s *Store) runTx(ctx context.Context, fn func(tx *sql.Tx) error) (err error) {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			err = fmt.Errorf("store: panic in write: %v", p)
		}
	}()
	if err = fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}
