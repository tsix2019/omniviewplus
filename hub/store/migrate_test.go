package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

func TestOpenRejectsNegativeSchemaVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ovp.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA user_version = -1`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	_, err = Open(context.Background(), path, clock.NewFake(time.UnixMilli(t0)))
	if err == nil || !strings.Contains(err.Error(), "schema version -1") {
		t.Fatalf("err = %v, want an invalid schema version error", err)
	}
}

func TestLoadMigrationsRejectsGaps(t *testing.T) {
	fsys := fstest.MapFS{
		"migrations/0001_a.sql": {Data: []byte("CREATE TABLE a (x);")},
		"migrations/0003_c.sql": {Data: []byte("CREATE TABLE c (x);")},
	}
	if _, err := loadMigrationsFrom(fsys); err == nil || !strings.Contains(err.Error(), "0003_c.sql") {
		t.Fatalf("err = %v, want a 1..N sequence error naming 0003_c.sql", err)
	}
	fsys["migrations/0002_b.sql"] = &fstest.MapFile{Data: []byte("CREATE TABLE b (x);")}
	ms, err := loadMigrationsFrom(fsys)
	if err != nil || len(ms) != 3 || ms[2].version != 3 {
		t.Fatalf("contiguous set: %v, %v", ms, err)
	}
}

// A second process can apply a migration between our read of user_version
// and our BEGIN IMMEDIATE; the migration must then be skipped, not re-run.
func TestApplySkipsMigrationsAppliedMeanwhile(t *testing.T) {
	st, _ := openTest(t)
	ms, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	err = st.Write(context.Background(), func(*sql.Tx) error { return nil }) // writer idle
	if err != nil {
		t.Fatal(err)
	}
	if err := applyMigrations(context.Background(), st.w, ms); err != nil {
		t.Fatalf("re-applying already applied migrations: %v", err)
	}
	if v := queryInt(t, st, `PRAGMA user_version`); v != int64(len(ms)) {
		t.Fatalf("user_version = %d, want %d", v, len(ms))
	}
}

func TestConcurrentOpenOfFreshDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ovp.db")
	var wg sync.WaitGroup
	errs := make([]error, 4)
	stores := make([]*Store, 4)
	for i := range stores {
		wg.Add(1)
		go func() {
			defer wg.Done()
			stores[i], errs[i] = Open(context.Background(), path, clock.NewFake(time.UnixMilli(t0)))
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("open %d: %v", i, err)
			continue
		}
		stores[i].Close()
	}
}
