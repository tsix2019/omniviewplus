package upgrade

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// failedStartEnv makes the test binary act as a freshly upgraded agent that
// cannot start: it calls RollBackFailedStart with the real selfupdate
// functions and exits 11 after a rollback, 2 otherwise.
const failedStartEnv = "OVP_UPGRADE_TEST_FAILED_START"

func TestMain(m *testing.M) {
	if os.Getenv(failedStartEnv) == "1" {
		if RollBackFailedStart(context.Background(), "", slog.New(slog.DiscardHandler)) {
			os.Exit(11)
		}
		os.Exit(2)
	}
	os.Exit(m.Run())
}

// copyTestBinary copies this test binary to dir/ovp-agent, so that a run of
// the copy finds its backup next to it as the real agent does.
func copyTestBinary(t *testing.T, dir string) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	name := "ovp-agent"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	exe := filepath.Join(dir, name)
	src, err := os.Open(self)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	dst, err := os.OpenFile(exe, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		t.Fatal(err)
	}
	if err := dst.Close(); err != nil {
		t.Fatal(err)
	}
	return exe
}

func runFailedStart(t *testing.T, exe string) int {
	t.Helper()
	cmd := exec.Command(exe, "-test.run=^$")
	cmd.Env = append(os.Environ(), failedStartEnv+"=1")
	err := cmd.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Fatalf("run %s: %v", exe, err)
	}
	return exit.ExitCode()
}

// RollBackFailedStart as wired to internal/selfupdate: the backup next to the
// running executable is put back in its place (review of Task 16, Minor 5).
func TestRollBackFailedStartRestoresTheBackupNextToTheExecutable(t *testing.T) {
	dir := t.TempDir()
	exe := copyTestBinary(t, dir)
	if err := os.WriteFile(exe+".bak", []byte("previous binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if code := runFailedStart(t, exe); code != 11 {
		t.Fatalf("exit code %d, want 11", code)
	}
	if b, err := os.ReadFile(exe); err != nil || string(b) != "previous binary" {
		t.Errorf("the executable was not replaced by its backup (err %v)", err)
	}
	if _, err := os.Stat(exe + ".bak"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the backup is still there: %v", err)
	}
}

func TestRollBackFailedStartWithoutBackupChangesNothing(t *testing.T) {
	dir := t.TempDir()
	exe := copyTestBinary(t, dir)
	before, err := os.Stat(exe)
	if err != nil {
		t.Fatal(err)
	}
	if code := runFailedStart(t, exe); code != 2 {
		t.Fatalf("exit code %d, want 2", code)
	}
	after, err := os.Stat(exe)
	if err != nil || after.Size() != before.Size() {
		t.Errorf("the executable changed without a backup (err %v)", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("files next to the executable: %d, want only the executable", len(entries))
	}
}
