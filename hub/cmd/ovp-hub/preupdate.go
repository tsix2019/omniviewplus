package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// Pre-update database snapshot.
//
// "ovp-hub update" swaps the binary and leaves the old one as .bak; the next
// start runs the new binary with the update pending until the listener is up
// (update.Settle). store.Open migrates the schema forward before that, and
// an old binary refuses a schema newer than it knows. So when a pending
// update fails to start and Settle rolls the binary back, the database must
// go back too, or the restored hub cannot open it.
//
// The design:
//
//   - Take: right before store.Open, and only while an update is pending and
//     the database is older than this binary's schema (a migration is about
//     to run), the hub writes <db>.pre-update-<version> with VACUUM INTO on a
//     read-only connection. Nothing has opened the database for writing at
//     that point, so the copy is the exact pre-migration state. It is
//     written to a ".tmp" name, flushed and renamed, so a crash never leaves
//     a half-written snapshot under the final name. If it cannot be taken
//     (disk full, say), the start fails before migrating; the binary is
//     rolled back and the untouched database still suits it.
//   - Keep: <version> names the binary that took the snapshot. A pending
//     start that finds its own snapshot (an earlier start of the same update
//     crashed or was stopped after migrating) keeps it rather than copying
//     the migrated database. A snapshot under another version is stale and
//     deleted, but only by a binary that can open the database (its schema
//     is not newer than this binary's): an old binary started on a newer
//     hub's database leaves every snapshot alone before store.Open refuses.
//   - Restore: only on a real rollback, that is when Settle is called with
//     the start error (never for a start interrupted by a stop signal,
//     which leaves the update pending). serve has returned by then, so no
//     connection is open: the -wal and -shm files of the migrated database
//     are deleted and the snapshot is renamed over the database. This runs
//     before the binary is rolled back; if it fails, the binary stays too.
//     A start that failed before prepare ran still restores a snapshot kept
//     from an earlier start of the same update.
//   - Discard: once the listener is up, Settle confirms the update and the
//     snapshot is deleted; the new binary's writes are kept from then on.
//     That happens even when confirming fails and the .bak stays: the new
//     binary has served, and restoring older data later would lose its
//     writes (Settle logs that the database is then not restorable). A
//     start without a pending update deletes every snapshot it finds, so
//     none outlives its update and grows disk usage, but only when it could
//     read the database's schema version and that version is not newer
//     than this binary's. Otherwise (an unreadable or corrupt database, or
//     an old binary started on a newer hub's database) it warns and leaves
//     the snapshots in place for a binary that can open the database.
type preUpdate struct {
	db      string // the database file
	version string // this binary's version, part of the snapshot name
	log     *slog.Logger
	taken   string // the snapshot this start relies on; "" if none
}

const preUpdateInfix = ".pre-update-"

func newPreUpdate(db, version string, log *slog.Logger) *preUpdate {
	return &preUpdate{db: db, version: version, log: log}
}

// name is this binary's snapshot file. The version is reduced to characters
// that are safe in a file name on every platform.
func (p *preUpdate) name() string {
	v := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			return r
		}
		return '_'
	}, p.version)
	return p.db + preUpdateInfix + v
}

// existing lists the snapshot files (including ".tmp" leftovers) next to the database.
func (p *preUpdate) existing() []string {
	entries, err := os.ReadDir(filepath.Dir(p.db))
	if err != nil {
		return nil
	}
	prefix := filepath.Base(p.db) + preUpdateInfix
	var out []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), prefix) {
			out = append(out, filepath.Join(filepath.Dir(p.db), e.Name()))
		}
	}
	return out
}

// prepare runs right before store.Open. With no update pending it deletes
// every snapshot; otherwise it keeps or takes this binary's snapshot when a
// migration is about to run. An error must fail the start.
//
// Snapshots are deleted only by a binary that can open the database: one
// whose schema is not newer than this binary's. An older binary started on
// a newer hub's database (restored by hand, or with that hub's .bak still in
// place) is about to be refused by store.Open, and the snapshots next to the
// database may be the only copy it could read.
func (p *preUpdate) prepare(ctx context.Context, pending bool) error {
	mine := p.name()
	latest, err := store.LatestSchemaVersion()
	if err != nil {
		return err
	}
	empty, cur, schemaErr := p.fileSchema(ctx)
	switch {
	case schemaErr != nil:
		p.log.Warn("could not read the database schema version; pre-update database snapshots are left in place", "file", p.db, "error", schemaErr)
	case cur > latest:
		p.log.Warn("the database schema is newer than this binary's; pre-update database snapshots are left in place", "file", p.db, "schema", cur, "supported", latest)
	default:
		p.deleteStale(pending, mine)
	}
	if !pending {
		return nil
	}
	if p.keep() {
		return nil
	}
	switch {
	case schemaErr != nil:
		return fmt.Errorf("pre-update snapshot: %w", schemaErr)
	case empty:
		// No data yet. An empty snapshot still matters: restoring it hands
		// the old binary a database it can initialise itself.
		if err := p.write(mine, func(tmp string) error { return createEmpty(tmp) }); err != nil {
			return err
		}
	case cur >= latest:
		return nil // nothing to migrate, so the old binary can still open it
	default:
		if err := p.write(mine, func(tmp string) error { return store.SnapshotFile(ctx, p.db, tmp) }); err != nil {
			return err
		}
	}
	p.taken = mine
	p.log.Info("an update is pending and the database schema will be migrated; took a snapshot to restore if the update is rolled back", "file", mine)
	return nil
}

// fileSchema reports whether the database is missing or empty and, if not,
// its schema version. It neither creates nor migrates the file.
func (p *preUpdate) fileSchema(ctx context.Context) (empty bool, version int, err error) {
	info, err := os.Stat(p.db)
	switch {
	case errors.Is(err, fs.ErrNotExist) || err == nil && info.Size() == 0:
		return true, 0, nil
	case err != nil:
		return false, 0, err
	}
	version, err = store.FileSchemaVersion(ctx, p.db)
	return false, version, err
}

// deleteStale deletes every snapshot except, while an update is pending,
// this binary's own.
func (p *preUpdate) deleteStale(pending bool, mine string) {
	for _, f := range p.existing() {
		if pending && f == mine {
			continue
		}
		switch err := os.Remove(f); {
		case err == nil:
			p.log.Info("deleted a stale pre-update database snapshot", "file", f)
		case !errors.Is(err, fs.ErrNotExist):
			p.log.Warn("could not delete a stale pre-update database snapshot", "file", f, "error", err)
		}
	}
}

// keep adopts this binary's snapshot when an earlier start of the same
// update took it (and then migrated, and crashed or was stopped): that is
// the pre-migration state, not the database as it is now.
func (p *preUpdate) keep() bool {
	mine := p.name()
	info, err := os.Lstat(mine)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	p.taken = mine
	p.log.Info("keeping the pre-update database snapshot of an earlier start of this update", "file", mine)
	return true
}

// write fills <final>.tmp with fill, flushes it and renames it to final.
func (p *preUpdate) write(final string, fill func(tmp string) error) error {
	tmp := final + ".tmp"
	if err := fill(tmp); err != nil {
		return fmt.Errorf("pre-update snapshot: %w", err)
	}
	if err := syncPath(tmp); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("pre-update snapshot: %w", err)
	}
	if err := os.Rename(tmp, final); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("pre-update snapshot: %w", err)
	}
	syncDirOf(final)
	return nil
}

// restore puts the snapshot back in place of the database. serve must have
// returned: no connection may be open.
//
// Settle calls it only while an update is pending. If this start failed
// before prepare ran (the data directory or the master key could not be
// opened, say), p.taken is empty although an earlier start of the same
// update may have kept a snapshot and migrated the database: restore looks
// for that snapshot itself, so the rollback never puts the old binary onto
// the migrated database.
func (p *preUpdate) restore() error {
	if p.taken == "" && !p.keep() {
		return nil
	}
	// The migrated database is being discarded, so its WAL goes first: a WAL
	// left next to the restored file would be replayed into it.
	for _, f := range []string{p.db + "-wal", p.db + "-shm"} {
		if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("restore the pre-update database snapshot: %w", err)
		}
	}
	if err := os.Rename(p.taken, p.db); err != nil {
		return fmt.Errorf("restore the pre-update database snapshot: %w", err)
	}
	syncDirOf(p.db)
	p.log.Warn("restored the database from its pre-update snapshot; changes made since the update started are discarded", "file", p.db)
	p.taken = ""
	return nil
}

// discard deletes the snapshot once the update is confirmed.
func (p *preUpdate) discard() {
	if p.taken == "" {
		return
	}
	if err := os.Remove(p.taken); err != nil && !errors.Is(err, fs.ErrNotExist) {
		p.log.Warn("could not delete the pre-update database snapshot; the next start without a pending update deletes it", "file", p.taken, "error", err)
		return
	}
	p.taken = ""
}

func createEmpty(path string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	return f.Close()
}

// syncPath flushes a file's contents to stable storage.
func syncPath(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// syncDirOf flushes the directory entry of path where the platform allows it.
func syncDirOf(path string) {
	if runtime.GOOS == "windows" {
		return
	}
	if d, err := os.Open(filepath.Dir(path)); err == nil {
		d.Sync()
		d.Close()
	}
}
