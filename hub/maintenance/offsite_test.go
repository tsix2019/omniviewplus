package maintenance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

type offsiteCall struct {
	info   BackupInfo
	path   string
	exists bool
	ctxErr error
}

// useSyncOffsite makes the hook run inline so that "was not called" can be asserted without waiting.
func useSyncOffsite(t *testing.T) *[]offsiteCall {
	t.Helper()
	var calls []offsiteCall
	prevSpawn := offsiteSpawn
	offsiteSpawn = func(f func()) { f() }
	SetOffsite(func(ctx context.Context, info BackupInfo, path string) {
		_, err := os.Stat(path)
		calls = append(calls, offsiteCall{info: info, path: path, exists: err == nil, ctxErr: ctx.Err()})
	})
	t.Cleanup(func() {
		SetOffsite(nil)
		offsiteSpawn = prevSpawn
	})
	return &calls
}

func openStore(t *testing.T, clk clock.Clock) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestBackup_CallsOffsiteAfterSuccess(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	st := openStore(t, clk)
	calls := useSyncOffsite(t)
	dir := filepath.Join(t.TempDir(), "backups")

	// The request context is cancelled once the API handler returns; the hook must not inherit that.
	ctx, cancel := context.WithCancel(context.Background())
	info, err := Backup(ctx, st, dir, 7, clk)
	cancel()
	if err != nil {
		t.Fatalf("Backup: %v", err)
	}
	if len(*calls) != 1 {
		t.Fatalf("offsite calls = %d, want 1", len(*calls))
	}
	c := (*calls)[0]
	if c.info != info || c.path != filepath.Join(dir, info.Name) || !c.exists {
		t.Fatalf("offsite call = %+v, backup = %+v", c, info)
	}

	// A second backup triggers a second upload.
	clk.Advance(time.Hour)
	if _, err := Backup(context.Background(), st, dir, 7, clk); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 2 {
		t.Fatalf("offsite calls = %d, want 2", len(*calls))
	}
}

func TestBackup_OffsiteContextSurvivesCancellation(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	st := openStore(t, clk)
	prevSpawn := offsiteSpawn
	var run func()
	offsiteSpawn = func(f func()) { run = f } // capture instead of running
	var ctxErr error
	SetOffsite(func(ctx context.Context, _ BackupInfo, _ string) { ctxErr = ctx.Err() })
	t.Cleanup(func() { SetOffsite(nil); offsiteSpawn = prevSpawn })

	ctx, cancel := context.WithCancel(context.Background())
	if _, err := Backup(ctx, st, filepath.Join(t.TempDir(), "backups"), 7, clk); err != nil {
		t.Fatal(err)
	}
	cancel() // the HTTP request is over
	if run == nil {
		t.Fatal("offsite hook was not scheduled")
	}
	run()
	if ctxErr != nil {
		t.Fatalf("hook context is cancelled together with the request: %v", ctxErr)
	}
}

func TestBackup_NoOffsiteWhenLocalBackupFails(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	st := openStore(t, clk)
	calls := useSyncOffsite(t)

	// The backup "directory" is an existing regular file, so the local backup cannot be written.
	notDir := filepath.Join(t.TempDir(), "occupied")
	if err := os.WriteFile(notDir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Backup(context.Background(), st, notDir, 7, clk); err == nil {
		t.Fatal("Backup into a regular file succeeded")
	}
	if len(*calls) != 0 {
		t.Fatalf("offsite hook ran after a failed local backup: %+v", *calls)
	}
}

func TestBackup_WithoutOffsite(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	st := openStore(t, clk)
	SetOffsite(nil)
	if _, err := Backup(context.Background(), st, filepath.Join(t.TempDir(), "backups"), 7, clk); err != nil {
		t.Fatalf("Backup without an offsite hook: %v", err)
	}
}

// TestBackup_OffsiteAfterLocalPruneFailure: when the snapshot was written but
// pruning older local files failed, Backup returns the snapshot and the
// error; the snapshot is still handed to the hook (on Windows a prune can
// fail exactly because an upload still holds an older file open).
func TestBackup_OffsiteAfterLocalPruneFailure(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	st := openStore(t, clk)
	calls := useSyncOffsite(t)
	pruneErr := errors.New("maintenance: prune ovp-20270228-120000.db: in use")
	prev := backupLocalFn
	backupLocalFn = func(ctx context.Context, st *store.Store, dir string, keep int, clk clock.Clock) (BackupInfo, error) {
		info, err := prev(ctx, st, dir, keep, clk)
		if err != nil {
			return info, err
		}
		return info, pruneErr
	}
	t.Cleanup(func() { backupLocalFn = prev })

	dir := filepath.Join(t.TempDir(), "backups")
	info, err := Backup(context.Background(), st, dir, 7, clk)
	if !errors.Is(err, pruneErr) || info.Name == "" {
		t.Fatalf("Backup = %+v, %v; want the snapshot and the prune error", info, err)
	}
	if len(*calls) != 1 || (*calls)[0].info != info || !(*calls)[0].exists {
		t.Fatalf("offsite calls = %+v, want one for %+v", *calls, info)
	}
}
