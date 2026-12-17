// Package selfupdate swaps the running executable for a new one and can undo
// the swap. It is shared by the agent's push upgrade and the update commands.
package selfupdate

import (
	"bytes"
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

	"github.com/tsix2019/omniviewplus/internal/childenv"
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

	trialWaitDelay = 2 * time.Second
	maxTrialOutput = 64 << 10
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
		cmd := exec.CommandContext(ctx, path, "version")
		cmd.Env = childenv.Scrub(os.Environ()) // the trial run needs no OVP_* settings or tokens
		w := &limitedWriter{max: maxTrialOutput}
		cmd.Stdout, cmd.Stderr = w, w
		cmd.WaitDelay = trialWaitDelay
		err := cmd.Run()
		return w.buf.String(), err
	}
)

// Executable returns the path of the running binary with symlinks resolved.
func Executable() (string, error) { return executable() }

// Replace test-runs "newPath version" (the output must contain wantVersion),
// renames the running executable to <exe>.bak and renames newPath into its
// place. newPath must be in the same directory as the executable.
//
// On Unix the backup is a hard link, so the install path is never empty: the
// final rename atomically replaces the binary. Windows cannot overwrite a
// running .exe but can rename it, so it uses two renames.
func Replace(newPath, wantVersion string) error {
	want := strings.TrimPrefix(wantVersion, "v")
	if want == "" {
		return errors.New("selfupdate: empty target version")
	}
	exe, err := executable()
	if err != nil {
		return fmt.Errorf("selfupdate: locate executable: %w", err)
	}
	if err := sameDir(newPath, exe); err != nil {
		return err
	}
	info, err := os.Stat(exe)
	if err != nil {
		return fmt.Errorf("selfupdate: %w", err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(newPath, info.Mode().Perm()); err != nil {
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
	if err := syncFile(newPath); err != nil {
		return fmt.Errorf("selfupdate: flush the new binary: %w", err)
	}

	bak := exe + bakSuffix
	os.Remove(exe + failedSuffix)
	if err := os.Remove(bak); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("selfupdate: remove stale backup: %w", err)
	}
	if !linkFile(exe, bak) {
		if err := os.Rename(exe, bak); err != nil {
			return fmt.Errorf("selfupdate: back up the current binary: %w", err)
		}
	}
	if err := os.Rename(newPath, exe); err != nil {
		if _, serr := os.Stat(exe); serr == nil {
			// exe is still in place (link path); drop the backup we made.
			os.Remove(bak)
			return fmt.Errorf("selfupdate: install the new binary: %w", err)
		}
		if undo := os.Rename(bak, exe); undo != nil {
			return fmt.Errorf("selfupdate: install failed (%v) and the backup could not be restored: %w", err, undo)
		}
		return fmt.Errorf("selfupdate: install the new binary: %w", err)
	}
	syncDir(filepath.Dir(exe))
	return nil
}

// sameDir checks that path lives in the same directory as exe.
func sameDir(path, exe string) error {
	a, err := os.Stat(filepath.Dir(path))
	if err != nil {
		return fmt.Errorf("selfupdate: %w", err)
	}
	b, err := os.Stat(filepath.Dir(exe))
	if err != nil {
		return fmt.Errorf("selfupdate: %w", err)
	}
	if !os.SameFile(a, b) {
		return fmt.Errorf("selfupdate: %s must be in the same directory as the executable", path)
	}
	return nil
}

// linkFile makes dst a hard link of src on platforms where the running
// binary can be overwritten by a rename; it reports whether it did.
func linkFile(src, dst string) bool {
	if runtime.GOOS == "windows" {
		return false
	}
	return os.Link(src, dst) == nil
}

// syncFile flushes a file's contents to stable storage.
func syncFile(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// syncDir flushes directory entries; errors are ignored because not every
// platform or filesystem supports it.
func syncDir(dir string) {
	if runtime.GOOS == "windows" {
		return
	}
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
}

// limitedWriter keeps at most max bytes and silently drops the rest.
type limitedWriter struct {
	buf bytes.Buffer
	max int
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	if room := w.max - w.buf.Len(); room > 0 {
		if len(p) < room {
			room = len(p)
		}
		w.buf.Write(p[:room])
	}
	return len(p), nil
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
	// Keep the failed binary under .failed without ever emptying the install
	// path: link where possible (the rename below then replaces exe
	// atomically), else move it aside.
	if !linkFile(exe, failed) {
		if err := os.Rename(exe, failed); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("selfupdate: move the failed binary aside: %w", err)
		}
	}
	if err := os.Rename(bak, exe); err != nil {
		if _, serr := os.Stat(exe); serr != nil {
			os.Rename(failed, exe) // best effort: keep something runnable in place
		}
		return fmt.Errorf("selfupdate: restore the backup: %w", err)
	}
	syncDir(filepath.Dir(exe))
	// On Windows the failed binary is still running and cannot be deleted
	// yet; the next Replace or Confirm removes it.
	os.Remove(failed)
	return nil
}
