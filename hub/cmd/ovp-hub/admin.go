package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/hub/maintenance"
	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// cmdBackup implements `ovp-hub backup [flags] <file>`. It may run while the
// hub is serving: the snapshot is taken with VACUUM INTO.
func cmdBackup(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	cfg, rest, code, ok := loadConfig(args, stdout, stderr)
	if !ok {
		return code
	}
	if len(rest) != 1 {
		fmt.Fprintln(stderr, "usage: ovp-hub backup [flags] <file>")
		return 2
	}
	file := rest[0]
	if _, err := os.Stat(cfg.DBPath()); err != nil {
		fmt.Fprintf(stderr, "ovp-hub backup: no database at %s\n", cfg.DBPath())
		return 1
	}
	st, err := store.Open(ctx, cfg.DBPath(), clock.Real())
	if err != nil {
		fmt.Fprintf(stderr, "ovp-hub backup: %v\n", err)
		return 1
	}
	defer st.Close()
	if err := maintenance.BackupTo(ctx, st, file); err != nil {
		fmt.Fprintf(stderr, "ovp-hub backup: %v\n", err)
		return 1
	}
	var size int64
	if fi, err := os.Stat(file); err == nil {
		size = fi.Size()
	}
	fmt.Fprintf(stdout, "backup written to %s (%d bytes)\n", file, size)
	fmt.Fprintln(stdout, "note: master.key is not part of the backup. Keep it with the backup; without it")
	fmt.Fprintln(stdout, "notification channel secrets and two-factor settings must be configured again.")
	return 0
}

// report prints doctor findings and remembers whether any check failed.
type report struct {
	w      io.Writer
	failed bool
}

func (r *report) ok(check, format string, args ...any) {
	fmt.Fprintf(r.w, "[ok]   %s: %s\n", check, fmt.Sprintf(format, args...))
}

func (r *report) warn(check, format string, args ...any) {
	fmt.Fprintf(r.w, "[warn] %s: %s\n", check, fmt.Sprintf(format, args...))
}

func (r *report) fail(check, format string, args ...any) {
	r.failed = true
	fmt.Fprintf(r.w, "[fail] %s: %s\n", check, fmt.Sprintf(format, args...))
}

// cmdDoctor implements `ovp-hub doctor`: it checks the data directory, the
// master key, the database, free disk space and the backups. The exit code
// is 1 when a check failed; warnings do not fail.
func cmdDoctor(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	cfg, rest, code, ok := loadConfig(args, stdout, stderr)
	if !ok {
		return code
	}
	if len(rest) > 0 {
		fmt.Fprintf(stderr, "ovp-hub doctor: unexpected argument %q\n", rest[0])
		return 2
	}
	r := &report{w: stdout}
	if doctorDataDir(r, cfg) {
		doctorMasterKey(r, cfg)
		doctorDatabase(ctx, r, cfg)
		doctorDisk(r, cfg)
		doctorBackups(r, cfg)
	}
	if r.failed {
		return 1
	}
	return 0
}

func doctorDataDir(r *report, cfg *config.Config) bool {
	const check = "data directory"
	fi, err := os.Stat(cfg.DataDir)
	if err != nil || !fi.IsDir() {
		r.fail(check, "%s does not exist or is not a directory", cfg.DataDir)
		return false
	}
	f, err := os.CreateTemp(cfg.DataDir, ".doctor-*")
	if err != nil {
		r.fail(check, "%s is not writable: %v", cfg.DataDir, err)
		return false
	}
	f.Close()
	os.Remove(f.Name())
	r.ok(check, "%s is writable", cfg.DataDir)
	return true
}

func doctorMasterKey(r *report, cfg *config.Config) {
	const check = "master key"
	keyFile := filepath.Join(cfg.DataDir, "master.key")
	source := "OVP_MASTER_KEY"
	if cfg.MasterKey == "" {
		source = keyFile
		// secret.Open would generate a missing key file; doctor only looks.
		if _, err := os.Stat(keyFile); err != nil {
			r.warn(check, "%s does not exist yet; it is generated on first start", keyFile)
			return
		}
	}
	if _, err := secret.Open(cfg.DataDir, cfg.MasterKey); err != nil {
		r.fail(check, "%v", err)
		return
	}
	r.ok(check, "valid, from %s", source)
}

func doctorDatabase(ctx context.Context, r *report, cfg *config.Config) {
	const check = "database"
	if _, err := os.Stat(cfg.DBPath()); err != nil {
		r.warn(check, "%s does not exist yet; it is created on first start", cfg.DBPath())
		return
	}
	st, err := store.Open(ctx, cfg.DBPath(), clock.Real())
	if err != nil {
		r.fail(check, "cannot open %s: %v", cfg.DBPath(), err)
		return
	}
	defer st.Close()
	version, err := st.SchemaVersion(ctx)
	if err != nil {
		r.fail(check, "cannot read schema version: %v", err)
		return
	}
	problems, err := st.IntegrityCheck(ctx)
	if err != nil {
		r.fail(check, "integrity check did not run: %v", err)
		return
	}
	for _, p := range problems {
		r.fail(check, "integrity: %s", p)
	}
	if len(problems) == 0 {
		r.ok(check, "%s, schema version %d, integrity ok", cfg.DBPath(), version)
	}
}

func doctorDisk(r *report, cfg *config.Config) {
	const check = "disk space"
	free, err := maintenance.DiskFree(cfg.DataDir)
	if err != nil {
		r.warn(check, "cannot determine free space: %v", err)
		return
	}
	freeMB := free >> 20
	if cfg.MinFreeMB > 0 && freeMB < uint64(cfg.MinFreeMB) {
		r.fail(check, "%d MB free, below min_free_mb %d; sample writes are paused", freeMB, cfg.MinFreeMB)
		return
	}
	r.ok(check, "%d MB free (min_free_mb %d)", freeMB, cfg.MinFreeMB)
}

func doctorBackups(r *report, cfg *config.Config) {
	const check = "backups"
	list, err := maintenance.ListBackups(cfg.Backup.Dir)
	if err != nil {
		r.warn(check, "cannot read %s: %v", cfg.Backup.Dir, err)
		return
	}
	if len(list) == 0 {
		r.warn(check, "none in %s", cfg.Backup.Dir)
		return
	}
	r.ok(check, "%d in %s, newest %s", len(list), cfg.Backup.Dir, list[0].Name)
}
