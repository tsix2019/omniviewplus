package main

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/selfupdate"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

// oldDatabase writes <dir>/ovp.db as an older hub would leave it: schema
// version 0 (older than this binary's) and a table this binary knows nothing
// about, so a restore is easy to tell from a migrated database.
func oldDatabase(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "ovp.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{`PRAGMA journal_mode = WAL`, `CREATE TABLE old_marker(v TEXT)`, `INSERT INTO old_marker(v) VALUES('kept')`, `PRAGMA user_version = 0`} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

// schemaOf returns the schema version of <dir>/ovp.db and whether it still
// has the old marker row.
func schemaOf(t *testing.T, dir string) (version int, oldMarker bool) {
	t.Helper()
	path := filepath.Join(dir, "ovp.db")
	v, err := store.FileSchemaVersion(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path+"?_pragma=query_only(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var got string
	oldMarker = db.QueryRow(`SELECT v FROM old_marker`).Scan(&got) == nil && got == "kept"
	return v, oldMarker
}

func latestSchema(t *testing.T) int {
	t.Helper()
	n, err := store.LatestSchemaVersion()
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// snapshotFiles lists the pre-update snapshot files in dir.
func snapshotFiles(t *testing.T, dir string) []string {
	t.Helper()
	return newPreUpdate(filepath.Join(dir, "ovp.db"), meta.Version, nil).existing()
}

func mySnapshot(dir string) string {
	return newPreUpdate(filepath.Join(dir, "ovp.db"), meta.Version, nil).name()
}

// failServe runs serve on a port that is taken, so the start fails after
// the database has been opened and migrated, and returns the exit code.
func failServe(t *testing.T, dir string) (int, string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	code, _, errOut := runCmd(t, "serve", "--data-dir", dir, "--listen", ln.Addr().String(), "--backup-interval", "0")
	return code, errOut
}

// The whole flow: an update is pending, the new binary migrates the old
// database, fails to start and is rolled back; the old schema is back.
func TestServeRestoresDatabaseWhenPendingUpdateRollsBack(t *testing.T) {
	f := fakeUpdate(t, true)
	dir := t.TempDir()
	oldDatabase(t, dir)

	code, errOut := failServe(t, dir)
	if code != selfupdate.ExitRolledBack {
		t.Fatalf("exit code %d, want %d; stderr:\n%s", code, selfupdate.ExitRolledBack, errOut)
	}
	f.want(t, "after the failed start", 0, 1)
	if !strings.Contains(errOut, "restored the database from its pre-update snapshot") {
		t.Fatalf("no restore logged:\n%s", errOut)
	}
	if v, marker := schemaOf(t, dir); v != 0 || !marker {
		t.Fatalf("after the rollback: schema %d, old marker %v; want 0 and the marker", v, marker)
	}
	if got := snapshotFiles(t, dir); len(got) != 0 {
		t.Fatalf("snapshot files left behind: %v", got)
	}
}

// Once the listener is up the update is confirmed, the snapshot is deleted
// and the migrated database stays.
func TestServeDiscardsSnapshotWhenPendingUpdateIsConfirmed(t *testing.T) {
	f := fakeUpdate(t, true)
	dir := t.TempDir()
	oldDatabase(t, dir)

	s := startServe(t, dir)
	f.want(t, "after listening", 1, 0)
	if got := snapshotFiles(t, dir); len(got) != 0 {
		t.Fatalf("snapshot kept after the confirmation: %v", got)
	}
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}
	if v, _ := schemaOf(t, dir); v != latestSchema(t) {
		t.Fatalf("schema %d after a confirmed update, want %d", v, latestSchema(t))
	}
}

// A pending start that finds the snapshot of an earlier start of the same
// update (which migrated and then crashed) keeps it instead of copying the
// migrated database, and restores it on rollback. Another version's
// snapshot is stale and deleted.
func TestServeKeepsSnapshotOfEarlierStartOfSameUpdate(t *testing.T) {
	fakeUpdate(t, true)
	dir := t.TempDir()
	old := t.TempDir()
	oldDatabase(t, old)
	if err := os.Rename(filepath.Join(old, "ovp.db"), mySnapshot(dir)); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(dir, "ovp.db.pre-update-0.0.1")
	if err := os.WriteFile(stale, []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}
	createDatabase(t, dir) // the earlier start migrated it

	if code, errOut := failServe(t, dir); code != selfupdate.ExitRolledBack {
		t.Fatalf("exit code %d, want %d; stderr:\n%s", code, selfupdate.ExitRolledBack, errOut)
	}
	if v, marker := schemaOf(t, dir); v != 0 || !marker {
		t.Fatalf("after the rollback: schema %d, old marker %v; want the earlier snapshot", v, marker)
	}
	if got := snapshotFiles(t, dir); len(got) != 0 {
		t.Fatalf("snapshot files left behind: %v", got)
	}
}

// Without a pending update every snapshot is stale and deleted, and a start
// with nothing to migrate takes none.
func TestServeDeletesSnapshotsWithoutPendingUpdate(t *testing.T) {
	fakeUpdate(t, false)
	dir := t.TempDir()
	createDatabase(t, dir)
	for _, name := range []string{mySnapshot(dir), mySnapshot(dir) + ".tmp", filepath.Join(dir, "ovp.db.pre-update-0.0.1")} {
		if err := os.WriteFile(name, []byte("stale"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := startServe(t, dir)
	if got := snapshotFiles(t, dir); len(got) != 0 {
		t.Fatalf("stale snapshots kept: %v", got)
	}
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}

	// Pending, but the schema is current: no snapshot is needed.
	f := fakeUpdate(t, true)
	if code, errOut := failServe(t, dir); code != selfupdate.ExitRolledBack {
		t.Fatalf("exit code %d, want %d; stderr:\n%s", code, selfupdate.ExitRolledBack, errOut)
	}
	f.want(t, "after the failed start", 0, 1)
	if got := snapshotFiles(t, dir); len(got) != 0 {
		t.Fatalf("snapshot taken without a migration: %v", got)
	}
	if v, _ := schemaOf(t, dir); v != latestSchema(t) {
		t.Fatalf("schema %d, want %d", v, latestSchema(t))
	}
}

// When the snapshot cannot be written the start fails before migrating: the
// rolled-back binary finds the database untouched.
func TestServeDoesNotMigrateWithoutSnapshot(t *testing.T) {
	f := fakeUpdate(t, true)
	dir := t.TempDir()
	oldDatabase(t, dir)
	// A non-empty directory where the temporary snapshot goes can be
	// neither removed nor overwritten.
	block := filepath.Join(mySnapshot(dir)+".tmp", "x")
	if err := os.MkdirAll(block, 0o700); err != nil {
		t.Fatal(err)
	}

	code, errOut := failServe(t, dir)
	if code != selfupdate.ExitRolledBack {
		t.Fatalf("exit code %d, want %d; stderr:\n%s", code, selfupdate.ExitRolledBack, errOut)
	}
	f.want(t, "after the failed start", 0, 1)
	if !strings.Contains(errOut, "pre-update snapshot") {
		t.Fatalf("the snapshot failure is not the start error:\n%s", errOut)
	}
	if v, marker := schemaOf(t, dir); v != 0 || !marker {
		t.Fatalf("schema %d, old marker %v; want the untouched old database", v, marker)
	}
	if _, err := os.Stat(mySnapshot(dir)); err == nil {
		t.Fatal("a snapshot was left under the final name")
	}
}

// A pending start that fails before the database is opened (here the master
// key cannot be read, so prepare never runs) still restores the snapshot an
// earlier start of the same update kept: otherwise the rollback would put
// the old binary onto the database that earlier start migrated.
func TestServeRestoresKeptSnapshotWhenStartFailsBeforeOpening(t *testing.T) {
	f := fakeUpdate(t, true)
	dir := t.TempDir()
	old := t.TempDir()
	oldDatabase(t, old)
	if err := os.Rename(filepath.Join(old, "ovp.db"), mySnapshot(dir)); err != nil {
		t.Fatal(err)
	}
	createDatabase(t, dir) // the earlier start migrated it
	// A directory where the master key file belongs fails secret.Open.
	if err := os.MkdirAll(filepath.Join(dir, "master.key", "x"), 0o700); err != nil {
		t.Fatal(err)
	}

	code, errOut := failServe(t, dir)
	if code != selfupdate.ExitRolledBack {
		t.Fatalf("exit code %d, want %d; stderr:\n%s", code, selfupdate.ExitRolledBack, errOut)
	}
	f.want(t, "after the failed start", 0, 1)
	if !strings.Contains(errOut, "master.key") {
		t.Fatalf("the start did not fail at the master key:\n%s", errOut)
	}
	if v, marker := schemaOf(t, dir); v != 0 || !marker {
		t.Fatalf("after the rollback: schema %d, old marker %v; want the kept snapshot restored", v, marker)
	}
	if got := snapshotFiles(t, dir); len(got) != 0 {
		t.Fatalf("snapshot files left behind: %v", got)
	}
}

// newerDatabase writes <dir>/ovp.db with a schema newer than this binary's,
// as a newer hub leaves it.
func newerDatabase(t *testing.T, dir string) {
	t.Helper()
	createDatabase(t, dir)
	db, err := sql.Open("sqlite", filepath.Join(dir, "ovp.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, latestSchema(t)+1)); err != nil {
		t.Fatal(err)
	}
}

// An older binary that finds a database it cannot open (a newer hub
// migrated it) must not delete the snapshots next to it: they may be the
// only copy that binary can read. That holds both for a plain start of a
// manually restored old binary and for one started while the newer
// binary's .bak is still there (so an update looks pending).
func TestServeKeepsSnapshotsOnNewerSchema(t *testing.T) {
	for _, pending := range []bool{false, true} {
		t.Run(fmt.Sprintf("pending=%v", pending), func(t *testing.T) {
			fakeUpdate(t, pending)
			dir := t.TempDir()
			newerDatabase(t, dir)
			other := filepath.Join(dir, "ovp.db.pre-update-99.0.0")
			if err := os.WriteFile(other, []byte("the only readable copy"), 0o600); err != nil {
				t.Fatal(err)
			}

			code, errOut := failServe(t, dir)
			if code == 0 {
				t.Fatalf("serve on a newer schema exited 0:\n%s", errOut)
			}
			if _, err := os.Stat(other); err != nil {
				t.Fatalf("the snapshot was deleted by a binary that cannot open the database: %v\n%s", err, errOut)
			}
			if strings.Contains(errOut, "deleted a stale pre-update database snapshot") {
				t.Fatalf("a deletion was logged:\n%s", errOut)
			}
		})
	}
}
