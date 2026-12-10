// Package selfupdate swaps the running executable for a new one and can undo
// the swap. It is shared by the agent's push upgrade and the update commands.
package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Exit codes that tell the service manager what happened.
const (
	ExitRestart    = 10 // upgraded; restart to run the new binary
	ExitRolledBack = 11 // the new binary failed; the old one is back in place
)

const (
	bakSuffix    = ".bak"
	failedSuffix = ".failed"
	trialTimeout = 10 * time.Second
)

// Seams for tests.
var (
	executable = func() (string, error) {
		p, err := os.Executable()
		if err != nil {
			return "", err
		}
		if resolved, err := filepath.EvalSymlinks(p); err == nil {
			p = resolved
		}
		return p, nil
	}
	tryVersion = func(path string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), trialTimeout)
		defer cancel()
		out, err := exec.CommandContext(ctx, path, "version").CombinedOutput()
		return string(out), err
	}
)

// Executable returns the path of the running binary with symlinks resolved.
func Executable() (string, error) { return executable() }

// Replace test-runs "newPath version" (the output must contain wantVersion),
// renames the running executable to <exe>.bak and renames newPath into its
// place. newPath must be on the same filesystem as the executable.
func Replace(newPath, wantVersion string) error {
	want := strings.TrimPrefix(wantVersion, "v")
	if want == "" {
		return errors.New("selfupdate: empty target version")
	}
	exe, err := executable()
	if err != nil {
		return fmt.Errorf("selfupdate: locate executable: %w", err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(newPath, 0o755); err != nil {
			return fmt.Errorf("selfupdate: %w", err)
		}
	}
	out, err := tryVersion(newPath)
	if err != nil {
		return fmt.Errorf("selfupdate: the new binary does not run: %w", err)
	}
	if !reportsVersion(out, want) {
		return fmt.Errorf("selfupdate: the new binary does not report version %s", want)
	}

	bak := exe + bakSuffix
	os.Remove(exe + failedSuffix)
	if err := os.Remove(bak); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("selfupdate: remove stale backup: %w", err)
	}
	if err := os.Rename(exe, bak); err != nil {
		return fmt.Errorf("selfupdate: back up the current binary: %w", err)
	}
	if err := os.Rename(newPath, exe); err != nil {
		if undo := os.Rename(bak, exe); undo != nil {
			return fmt.Errorf("selfupdate: install failed (%v) and the backup could not be restored: %w", err, undo)
		}
		return fmt.Errorf("selfupdate: install the new binary: %w", err)
	}
	return nil
}

// reportsVersion looks for want as a whole word in the version output.
func reportsVersion(out, want string) bool {
	for _, f := range strings.Fields(out) {
		if strings.TrimPrefix(f, "v") == want {
			return true
		}
	}
	return false
}

// Pending reports whether an upgrade awaits confirmation, that is, whether
// <exe>.bak exists.
func Pending() bool {
	exe, err := executable()
	if err != nil {
		return false
	}
	_, err = os.Stat(exe + bakSuffix)
	return err == nil
}

// Confirm deletes <exe>.bak: the new binary is accepted.
func Confirm() error {
	exe, err := executable()
	if err != nil {
		return fmt.Errorf("selfupdate: locate executable: %w", err)
	}
	os.Remove(exe + failedSuffix)
	if err := os.Remove(exe + bakSuffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("selfupdate: %w", err)
	}
	return nil
}

// Rollback puts <exe>.bak back in place of the running executable.
func Rollback() error {
	exe, err := executable()
	if err != nil {
		return fmt.Errorf("selfupdate: locate executable: %w", err)
	}
	bak, failed := exe+bakSuffix, exe+failedSuffix
	if _, err := os.Stat(bak); err != nil {
		return fmt.Errorf("selfupdate: nothing to roll back: %w", err)
	}
	os.Remove(failed)
	if err := os.Rename(exe, failed); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("selfupdate: move the failed binary aside: %w", err)
	}
	if err := os.Rename(bak, exe); err != nil {
		os.Rename(failed, exe) // best effort: keep something runnable in place
		return fmt.Errorf("selfupdate: restore the backup: %w", err)
	}
	// On Windows the failed binary is still running and cannot be deleted
	// yet; the next Replace or Confirm removes it.
	os.Remove(failed)
	return nil
}
