package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// A backup snapshot can take minutes on a large database; writes (logins,
// audit entries, alerts, sample batches) must keep committing meanwhile.
func TestWriteNotBlockedByVacuumInto(t *testing.T) {
	st, clk := openTest(t)
	ctx := context.Background()
	mustDevice(t, st, "a")

	entered := make(chan struct{})
	release := make(chan struct{})
	st.beforeVacuum = func() {
		close(entered)
		<-release
	}
	file := filepath.Join(t.TempDir(), "snap.db")
	done := make(chan error, 1)
	go func() { done <- st.VacuumInto(ctx, file) }()

	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("VacuumInto never reached the snapshot")
	}
	// The writer may be stuck behind the snapshot, which ignores ctx once
	// queued, so the Write runs in a goroutine and the hook is always released.
	wrote := make(chan error, 1)
	go func() {
		wrote <- st.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.Exec(`INSERT INTO devices(name, token_hash, created_at) VALUES('b', 'hash-b', 1)`)
			return err
		})
	}()
	var werr error
	blocked := false
	select {
	case werr = <-wrote:
	case <-time.After(5 * time.Second):
		blocked = true
	}
	close(release)
	if blocked {
		<-wrote
		t.Fatal("Write did not complete while VacuumInto was in progress; the snapshot must not hold the writer")
	}
	if werr != nil {
		t.Fatalf("Write during VacuumInto: %v", werr)
	}
	if err := <-done; err != nil {
		t.Fatalf("VacuumInto: %v", err)
	}

	cp, err := Open(ctx, file, clock.Clock(clk))
	if err != nil {
		t.Fatal(err)
	}
	defer cp.Close()
	if problems, err := cp.IntegrityCheck(ctx); err != nil || len(problems) != 0 {
		t.Fatalf("snapshot IntegrityCheck = %v, %v", problems, err)
	}
	if n := queryInt(t, cp, `SELECT COUNT(*) FROM devices`); n < 1 {
		t.Fatalf("snapshot has %d devices", n)
	}
}

// VacuumInto on a closed store fails with ErrClosed instead of touching
// the database files.
func TestVacuumIntoAfterClose(t *testing.T) {
	st, _ := openTest(t)
	st.Close()
	file := filepath.Join(t.TempDir(), "snap.db")
	if err := st.VacuumInto(context.Background(), file); err == nil {
		t.Fatal("VacuumInto on a closed store must fail")
	}
}

// Writes that pile up while a backup snapshot holds its read transaction
// grow the WAL; it must not stay at that high-water size afterwards.
func TestVacuumIntoTruncatesWAL(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	wal := st.path + "-wal"
	blob := make([]byte, 64<<10)
	st.beforeVacuum = func() {
		for i := 0; i < 64; i++ { // about 4 MiB of WAL frames
			mustExec(t, st, `INSERT INTO settings(key, value) VALUES(?, ?)`, "bulk"+string(rune('a'+i%26))+time.Duration(i).String(), string(blob))
		}
	}
	if err := st.VacuumInto(ctx, filepath.Join(t.TempDir(), "snap.db")); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(wal)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() > 1<<20 {
		t.Fatalf("WAL is %d bytes after the backup; want it truncated", fi.Size())
	}
	// The store keeps working afterwards.
	mustExec(t, st, `INSERT INTO settings(key, value) VALUES('after', 'x')`)
}
