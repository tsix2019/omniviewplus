package maintenance

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/fsperm"
)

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

// Backup writes a consistent snapshot to dir/ovp-YYYYMMDD-HHMMSS.db (UTC)
// and then prunes all but the newest keep snapshots. Pruning only removes
// regular files whose names match the backup pattern exactly.
func Backup(ctx context.Context, st *store.Store, dir string, keep int, clk clock.Clock) (BackupInfo, error) {
	if err := ensurePrivateDir(dir); err != nil {
		return BackupInfo{}, fmt.Errorf("maintenance: %w", err)
	}
	now := clk.Now().UTC().Truncate(time.Second)
	name := "ovp-" + now.Format(backupLayout) + ".db"
	final := filepath.Join(dir, name)
	if _, err := os.Lstat(final); err == nil {
		return BackupInfo{}, fmt.Errorf("maintenance: backup %s already exists", name)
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

	if keep > 0 {
		list, err := ListBackups(dir)
		if err != nil {
			return info, err
		}
		for _, old := range list[min(keep, len(list)):] {
			_ = os.Remove(filepath.Join(dir, old.Name))
		}
	}
	return info, nil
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

// BackupTo writes a snapshot to file. It refuses to overwrite.
func BackupTo(ctx context.Context, st *store.Store, file string) error {
	if _, err := os.Lstat(file); err == nil {
		return fmt.Errorf("maintenance: %s already exists", file)
	}
	if dir := filepath.Dir(file); dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("maintenance: %w", err)
		}
	}
	if err := st.VacuumInto(ctx, file); err != nil {
		return fmt.Errorf("maintenance: backup: %w", err)
	}
	_ = os.Chmod(file, 0o600)
	return nil
}
