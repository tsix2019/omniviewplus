//go:build !windows

package store

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// Even with a permissive umask, and with a database file left world-readable
// by an earlier run, ovp.db, -wal and -shm end up 0600.
func TestDatabaseFilesArePrivate(t *testing.T) {
	old := syscall.Umask(0)
	defer syscall.Umask(old)

	for _, existing := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "data", "ovp.db")
		if existing {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		st, err := Open(context.Background(), path, clock.NewFake(time.UnixMilli(t0)))
		if err != nil {
			t.Fatal(err)
		}
		mustExec(t, st, `INSERT INTO settings(key, value) VALUES('k', 'v')`)
		for _, p := range []string{path, path + "-wal", path + "-shm"} {
			fi, err := os.Stat(p)
			if err != nil {
				t.Fatal(err)
			}
			if m := fi.Mode().Perm(); m != 0o600 {
				t.Errorf("existing=%v: %s has mode %v, want 0600", existing, filepath.Base(p), m)
			}
		}
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// An existing data directory with a loose mode is tightened to 0700.
func TestOpenTightensDataDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	st, err := Open(context.Background(), filepath.Join(dir, "ovp.db"), clock.NewFake(time.UnixMilli(t0)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	fi, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if m := fi.Mode().Perm(); m != 0o700 {
		t.Fatalf("data dir mode %v, want 0700", m)
	}
}

// A snapshot holds credentials, so VacuumInto writes it with mode 0600 even
// under a permissive umask.
func TestVacuumIntoFileIsPrivate(t *testing.T) {
	old := syscall.Umask(0)
	defer syscall.Umask(old)

	st, _ := openTest(t)
	file := filepath.Join(t.TempDir(), "snap.db")
	if err := st.VacuumInto(context.Background(), file); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if m := fi.Mode().Perm(); m != 0o600 {
		t.Fatalf("snapshot has mode %v, want 0600", m)
	}
}
