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

	_ "modernc.org/sqlite"

	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/fsperm"
)

const (
	flushInterval = time.Second
	batchMax      = 5000
	readerConns   = 4

	basePragmas = "_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)"
	writerDSN   = basePragmas + "&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_txlock=immediate"
	readerDSN   = basePragmas + "&_pragma=query_only(1)"
)

var (
	ErrNotFound = errors.New("store: not found")
	ErrClosed   = errors.New("store: closed")
)

type Store struct {
	clk clock.Clock
	log *slog.Logger
	w   *sql.DB // single connection, used only by the writer goroutine
	r   *sql.DB // read-only pool

	ops  chan writeOp
	wake chan struct{} // nudges the writer when a batch is full
	quit chan struct{}
	done chan struct{}

	closeOnce sync.Once
	closeErr  error

	b batch
}

// writeOp is one unit of work for the writer goroutine. Exactly one of fn,
// raw and flush is set.
type writeOp struct {
	ctx   context.Context
	fn    func(tx *sql.Tx) error // runs inside a transaction
	raw   func(db *sql.DB) error // runs outside a transaction (VACUUM INTO)
	flush bool                   // force-commit the buffered batch
	res   chan error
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

// protect creates the directory holding path (0700) and restricts it on
// Windows, then makes sure the database file exists with mode 0600 before
// SQLite opens it: SQLite creates the -wal and -shm files with the mode of
// the database file, so none of them is readable by other users.
func protect(path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("store: %w", err)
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
	case op.raw != nil:
		if err := s.flush(true); err != nil {
			op.res <- err
			return
		}
		op.res <- op.raw(s.w)
	default:
		op.res <- s.runTx(op.ctx, op.fn)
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
