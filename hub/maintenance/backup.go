package maintenance

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/fsperm"
)

// ErrBackupExists is returned by Backup when the snapshot name (one-second
// resolution) is already taken.
var ErrBackupExists = errors.New("maintenance: a backup with this name already exists")

// backupMu serialises Backup so the scheduled runner and the API never share
// a temporary file.
var backupMu sync.Mutex

type BackupInfo struct {
	Name      string
	Size      int64
	CreatedAt int64 // Unix milliseconds, taken from the file name
}

const backupLayout = "20060102-150405"

var backupNameRE = regexp.MustCompile(`^ovp-(\d{8}-\d{6})\.db$`)

// ensurePrivateDir creates dir (0700 on Unix) and restricts it to the
// owner, SYSTEM and Administrators on Windows. Snapshots hold password hashes
// and sealed secrets, so the directory is protected like the data directory.
func ensurePrivateDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return fsperm.RestrictDir(dir, fsperm.PrivateDirSDDL)
}

// Backup writes a consistent snapshot into dir, keeps the newest keep files and,
// when an offsite hook is registered (SetOffsite), hands the new file to it.
// The hook runs in the background and cannot fail the local backup. It also
// runs when the snapshot was written but pruning older local files failed;
// that error is still returned.
func Backup(ctx context.Context, st *store.Store, dir string, keep int, clk clock.Clock) (BackupInfo, error) {
	info, err := backupLocalFn(ctx, st, dir, keep, clk)
	if info.Name != "" {
		runOffsite(ctx, info, dir)
	}
	return info, err
}

// backupLocalFn is a seam for tests.
var backupLocalFn = backupLocal

// backupLocal writes a consistent snapshot to dir/ovp-YYYYMMDD-HHMMSS.db (UTC)
// and then prunes all but the newest keep snapshots. Pruning only removes
// regular files whose names match the backup pattern exactly.
func backupLocal(ctx context.Context, st *store.Store, dir string, keep int, clk clock.Clock) (BackupInfo, error) {
	backupMu.Lock()
	defer backupMu.Unlock()
	if err := ensurePrivateDir(dir); err != nil {
		return BackupInfo{}, fmt.Errorf("maintenance: %w", err)
	}
	now := clk.Now().UTC().Truncate(time.Second)
	name := "ovp-" + now.Format(backupLayout) + ".db"
	final := filepath.Join(dir, name)
	if _, err := os.Lstat(final); err == nil {
		return BackupInfo{}, fmt.Errorf("%w: %s", ErrBackupExists, name)
	}
	tmp := final + ".tmp"
	_ = os.Remove(tmp)
	if err := st.VacuumInto(ctx, tmp); err != nil {
		_ = os.Remove(tmp)
		return BackupInfo{}, fmt.Errorf("maintenance: backup: %w", err)
	}
	_ = os.Chmod(tmp, 0o600)
	if err := os.Rename(tmp, final); err != nil {
		_ = os.Remove(tmp)
		return BackupInfo{}, fmt.Errorf("maintenance: backup: %w", err)
	}
	fi, err := os.Stat(final)
	if err != nil {
		return BackupInfo{}, fmt.Errorf("maintenance: backup: %w", err)
	}
	info := BackupInfo{Name: name, Size: fi.Size(), CreatedAt: now.UnixMilli()}

	if err := verifySnapshot(ctx, final); err != nil {
		_ = os.Remove(final)
		return BackupInfo{}, fmt.Errorf("maintenance: backup %s failed verification: %w", name, err)
	}

	if keep > 0 {
		list, err := ListBackups(dir)
		if err != nil {
			return info, err
		}
		var firstErr error
		for _, old := range list[min(keep, len(list)):] {
			if old.Name == name {
				continue // never prune the snapshot just written
			}
			if err := os.Remove(filepath.Join(dir, old.Name)); err != nil && firstErr == nil {
				firstErr = fmt.Errorf("maintenance: prune %s: %w", old.Name, err)
			}
		}
		return info, firstErr
	}
	return info, nil
}

// verifySnapshot is a seam for tests. It opens the snapshot read-only and
// immutable (no -wal/-shm files, no writes) and runs PRAGMA integrity_check.
var verifySnapshot = func(ctx context.Context, file string) error {
	abs, err := filepath.Abs(file)
	if err != nil {
		return err
	}
	u := filepath.ToSlash(abs)
	if !strings.HasPrefix(u, "/") {
		u = "/" + u
	}
	db, err := sql.Open("sqlite", "file:"+u+"?mode=ro&immutable=1")
	if err != nil {
		return err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `PRAGMA integrity_check`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return err
		}
		if line != "ok" {
			return fmt.Errorf("integrity_check: %s", line)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	var v int
	if err := db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	if v <= 0 {
		return fmt.Errorf("unexpected schema version %d", v)
	}
	return nil
}

// ListBackups returns the snapshots in dir, newest first. Only regular files
// (not symlinks or directories) with an exact backup name are listed.
func ListBackups(dir string) ([]BackupInfo, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("maintenance: %w", err)
	}
	var out []BackupInfo
	for _, e := range entries {
		m := backupNameRE.FindStringSubmatch(e.Name())
		if m == nil || !e.Type().IsRegular() {
			continue
		}
		at, err := time.ParseInLocation(backupLayout, m[1], time.UTC)
		if err != nil {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, BackupInfo{Name: e.Name(), Size: fi.Size(), CreatedAt: at.UnixMilli()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out, nil
}

// BackupTo writes a snapshot to file. It refuses to overwrite an existing
// file (checked up front; the final rename is not atomic against a concurrent
// creator). The snapshot is written inside a private temporary directory next
// to file and renamed into place, so it is never readable by others.
func BackupTo(ctx context.Context, st *store.Store, file string) error {
	if _, err := os.Lstat(file); err == nil {
		return fmt.Errorf("maintenance: %s already exists", file)
	}
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("maintenance: %w", err)
	}
	tmpDir, err := os.MkdirTemp(dir, ".ovp-backup-")
	if err != nil {
		return fmt.Errorf("maintenance: %w", err)
	}
	defer os.RemoveAll(tmpDir)
	if err := fsperm.RestrictDir(tmpDir, fsperm.PrivateDirSDDL); err != nil {
		return fmt.Errorf("maintenance: %w", err)
	}
	tmp := filepath.Join(tmpDir, "snapshot.db")
	if err := st.VacuumInto(ctx, tmp); err != nil {
		return fmt.Errorf("maintenance: backup: %w", err)
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return fmt.Errorf("maintenance: backup: %w", err)
	}
	if err := os.Rename(tmp, file); err != nil {
		return fmt.Errorf("maintenance: backup: %w", err)
	}
	return nil
}
