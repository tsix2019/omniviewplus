package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

func TestOpenCreatesCompleteSchema(t *testing.T) {
	st, _ := openTest(t)
	tables := []string{
		"users", "sessions", "api_tokens", "audit_log", "devices", "enroll_tokens",
		"device_inventory", "series", "samples_raw", "samples_1m", "samples_1h",
		"probes", "probe_results_raw", "probe_results_1h", "channels", "alert_rules",
		"alerts", "silences", "settings",
	}
	for _, name := range tables {
		if n := queryInt(t, st, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name); n != 1 {
			t.Errorf("table %s missing", name)
		}
	}
	for _, idx := range []string{"audit_at", "devices_fp", "alerts_firing", "alerts_fired"} {
		if n := queryInt(t, st, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?`, idx); n != 1 {
			t.Errorf("index %s missing", idx)
		}
	}
	if v, want := queryInt(t, st, `PRAGMA user_version`), latestVersion(t); v != want {
		t.Errorf("user_version = %d, want %d", v, want)
	}
}

func TestPragmas(t *testing.T) {
	st, _ := openTest(t)
	var mode string
	var fk int
	err := st.Write(context.Background(), func(tx *sql.Tx) error {
		if err := tx.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil {
			return err
		}
		return tx.QueryRow(`PRAGMA foreign_keys`).Scan(&fk)
	})
	if err != nil {
		t.Fatal(err)
	}
	if mode != "wal" || fk != 1 {
		t.Fatalf("writer: journal_mode=%s foreign_keys=%d", mode, fk)
	}
	if queryInt(t, st, `PRAGMA foreign_keys`) != 1 {
		t.Fatal("reader: foreign_keys is off")
	}
	if _, err := st.Reader().Exec(`INSERT INTO settings(key, value) VALUES('x', 'y')`); err == nil {
		t.Fatal("reader pool must be read-only")
	}
}

func TestReopenKeepsDataAndVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ovp.db")
	clk := clock.NewFake(time.UnixMilli(t0))
	st, err := Open(context.Background(), path, clk)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, st, `INSERT INTO settings(key, value) VALUES('k', 'v')`)
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st, err = Open(context.Background(), path, clk)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if queryInt(t, st, `SELECT COUNT(*) FROM settings WHERE key = 'k'`) != 1 {
		t.Fatal("row lost after reopen")
	}
	if queryInt(t, st, `PRAGMA user_version`) != latestVersion(t) {
		t.Fatal("user_version changed after reopen")
	}
}

func TestOpenRejectsNewerSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ovp.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA user_version = 99`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err := Open(context.Background(), path, clock.NewFake(time.UnixMilli(t0))); err == nil {
		t.Fatal("want error for a database newer than the binary")
	}
}

func TestConcurrentWritesAreSerialized(t *testing.T) {
	st, _ := openTest(t)
	mustExec(t, st, `INSERT INTO settings(key, value) VALUES('n', '0')`)
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := st.Write(context.Background(), func(tx *sql.Tx) error {
				_, err := tx.Exec(`UPDATE settings SET value = CAST(value AS INTEGER) + 1 WHERE key = 'n'`)
				return err
			})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := queryInt(t, st, `SELECT CAST(value AS INTEGER) FROM settings WHERE key = 'n'`); n != 50 {
		t.Fatalf("counter = %d, want 50", n)
	}
}

func TestWriteRollsBackOnErrorAndPanic(t *testing.T) {
	st, _ := openTest(t)
	boom := errors.New("boom")
	err := st.Write(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO settings(key, value) VALUES('a', '1')`); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
	err = st.Write(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO settings(key, value) VALUES('b', '1')`); err != nil {
			return err
		}
		panic("bad handler")
	})
	if err == nil {
		t.Fatal("want error from panicking write")
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM settings`); n != 0 {
		t.Fatalf("%d rows survived a rollback", n)
	}
	// The writer goroutine must still be alive.
	mustExec(t, st, `INSERT INTO settings(key, value) VALUES('c', '1')`)
}

func TestWriteHonoursCancelledContext(t *testing.T) {
	st, _ := openTest(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := st.Write(ctx, func(tx *sql.Tx) error { return nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestCloseIsIdempotentAndBlocksWrites(t *testing.T) {
	st, _ := openTest(t)
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	err := st.Write(context.Background(), func(tx *sql.Tx) error { return nil })
	if !errors.Is(err, ErrClosed) {
		t.Fatalf("err = %v, want ErrClosed", err)
	}
}

func TestDeletingDeviceRemovesItsSamplesAndProbeResults(t *testing.T) {
	st, _ := openTest(t)
	dev := mustDevice(t, st, "a")
	mustExec(t, st, `INSERT INTO series(id, device_id, metric) VALUES(7, ?, 'cpu.usage')`, dev)
	mustExec(t, st, `INSERT INTO samples_raw(series_id, ts, value) VALUES(7, 1, 1)`)
	mustExec(t, st, `INSERT INTO samples_1m(series_id, ts, avg, max, n) VALUES(7, 0, 1, 1, 1)`)
	mustExec(t, st, `INSERT INTO samples_1h(series_id, ts, avg, max, n) VALUES(7, 0, 1, 1, 1)`)
	mustExec(t, st, `INSERT INTO probes(id, device_id, name, kind, target, created_at) VALUES(3, ?, 'web', 'tcp', 'localhost:80', 0)`, dev)
	mustExec(t, st, `INSERT INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail) VALUES(3, 1, 1, 5, '')`)
	mustExec(t, st, `INSERT INTO probe_results_1h(probe_id, ts, ok_count, total, avg_latency_ms) VALUES(3, 0, 1, 1, 5)`)

	mustExec(t, st, `DELETE FROM devices WHERE id = ?`, dev)

	for _, table := range []string{"series", "samples_raw", "samples_1m", "samples_1h", "probes", "probe_results_raw", "probe_results_1h"} {
		if n := queryInt(t, st, `SELECT COUNT(*) FROM `+table); n != 0 {
			t.Errorf("%s still has %d rows after the device was deleted", table, n)
		}
	}
}
