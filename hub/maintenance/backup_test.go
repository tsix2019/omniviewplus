package maintenance

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// t0 is 2027-01-15T08:00:00Z, aligned to a full hour.
const t0 = int64(1_800_000_000_000)

func newStore(t *testing.T) (*store.Store, *clock.Fake) {
	t.Helper()
	clk := clock.NewFake(time.UnixMilli(t0))
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st, clk
}

func TestBackupCreatesRestorableSnapshot(t *testing.T) {
	st, clk := newStore(t)
	ctx := context.Background()
	if err := st.SetSetting(ctx, "k", "v"); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "backups")

	info, err := Backup(ctx, st, dir, 7, clk)
	if err != nil {
		t.Fatal(err)
	}
	if info.Name != "ovp-20270115-080000.db" || info.CreatedAt != t0 || info.Size <= 0 {
		t.Fatalf("info = %+v", info)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != info.Name {
		t.Fatalf("backup dir must contain exactly the snapshot, got %v", entries)
	}

	// The snapshot is a complete database. Open a copy so the backup
	// directory itself stays untouched.
	data, err := os.ReadFile(filepath.Join(dir, info.Name))
	if err != nil {
		t.Fatal(err)
	}
	restored := filepath.Join(t.TempDir(), "restored.db")
	if err := os.WriteFile(restored, data, 0o600); err != nil {
		t.Fatal(err)
	}
	cp, err := store.Open(ctx, restored, clk)
	if err != nil {
		t.Fatal(err)
	}
	v, ok, err := cp.GetSetting(ctx, "k")
	cp.Close()
	if err != nil || !ok || v != "v" {
		t.Fatalf("restored setting = %q, %v, %v", v, ok, err)
	}

	if _, err := Backup(ctx, st, dir, 7, clk); err == nil {
		t.Fatal("a second backup within the same second must not overwrite the first")
	}
}

func TestBackupKeepsNewest(t *testing.T) {
	st, clk := newStore(t)
	ctx := context.Background()
	dir := t.TempDir()
	for i := 0; i < 3; i++ {
		if _, err := Backup(ctx, st, dir, 2, clk); err != nil {
			t.Fatal(err)
		}
		clk.Advance(time.Hour)
	}
	list, err := ListBackups(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Name != "ovp-20270115-100000.db" || list[1].Name != "ovp-20270115-090000.db" {
		t.Fatalf("kept %+v", list)
	}
	if _, err := os.Stat(filepath.Join(dir, "ovp-20270115-080000.db")); !os.IsNotExist(err) {
		t.Fatal("the oldest backup must be pruned")
	}
}

func TestBackupRotationOnlyTouchesBackupNames(t *testing.T) {
	st, clk := newStore(t)
	ctx := context.Background()
	dir := t.TempDir()
	// Old-looking files that do not match the exact pattern, plus a directory
	// and a symlink that do match it by name.
	keepers := []string{"notes.txt", "ovp-20200101-000000.db.tmp", "ovp-bad.db", "xovp-20200101-000000.db"}
	for _, name := range keepers {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "ovp-20200102-000000.db"), 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "outside.db")
	if err := os.WriteFile(target, []byte("precious"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "ovp-20200103-000000.db")
	if err := os.Symlink(target, link); err != nil {
		t.Logf("symlink unavailable: %v", err)
		link = ""
	}
	for i := 0; i < 3; i++ {
		if _, err := Backup(ctx, st, dir, 1, clk); err != nil {
			t.Fatal(err)
		}
		clk.Advance(time.Hour)
	}
	for _, name := range append(keepers, "ovp-20200102-000000.db") {
		if _, err := os.Lstat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("%s must survive rotation: %v", name, err)
		}
	}
	if link != "" {
		if _, err := os.Lstat(link); err != nil {
			t.Fatalf("symlink must survive rotation: %v", err)
		}
		if b, err := os.ReadFile(target); err != nil || string(b) != "precious" {
			t.Fatalf("symlink target touched: %q, %v", b, err)
		}
	}
	list, _ := ListBackups(dir)
	if len(list) != 1 || list[0].Name != "ovp-20270115-100000.db" {
		t.Fatalf("kept %+v", list)
	}
}

func TestListBackupsIgnoresOtherFiles(t *testing.T) {
	if list, err := ListBackups(filepath.Join(t.TempDir(), "missing")); err != nil || len(list) != 0 {
		t.Fatalf("missing dir: %v, %v", list, err)
	}
	dir := t.TempDir()
	for _, name := range []string{"notes.txt", "ovp-20270115-080000.db.tmp", "ovp-bad.db", "ovp-20270114-235959.db"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("12345"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "ovp-20270113-000000.db"), 0o700); err != nil {
		t.Fatal(err)
	}
	list, err := ListBackups(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2027, 1, 14, 23, 59, 59, 0, time.UTC).UnixMilli()
	if len(list) != 1 || list[0].Name != "ovp-20270114-235959.db" || list[0].Size != 5 || list[0].CreatedAt != want {
		t.Fatalf("list = %+v", list)
	}
}

func TestBackupTo(t *testing.T) {
	st, _ := newStore(t)
	ctx := context.Background()
	file := filepath.Join(t.TempDir(), "sub", "manual.db")
	if err := BackupTo(ctx, st, file); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(file); err != nil || fi.Size() == 0 {
		t.Fatalf("backup file: %v", err)
	}
	err := BackupTo(ctx, st, file)
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("err = %v, want an 'already exists' error", err)
	}
}
