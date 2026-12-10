package selfupdate

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const helperEnv = "OVP_SELFUPDATE_TEST_OUTPUT"

func TestMain(m *testing.M) {
	if out := os.Getenv(helperEnv); out != "" {
		fmt.Println(out) // we are the "new binary" being test-run
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// fakeExe points the package at a pretend running executable containing "old".
func fakeExe(t *testing.T) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "ovp-agent"+exeSuffix())
	write(t, exe, "old")
	orig := executable
	executable = func() (string, error) { return exe, nil }
	t.Cleanup(func() { executable = orig })
	return exe
}

// newBinary puts a runnable file next to exe whose "version" output is out.
func newBinary(t *testing.T, exe, out string) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(filepath.Dir(exe), "new"+exeSuffix())
	if err := os.WriteFile(p, data, 0o644); err != nil { // Replace must add the exec bit itself
		t.Fatal(err)
	}
	t.Setenv(helperEnv, out)
	return p
}

func TestReplaceSwapsBinaries(t *testing.T) {
	exe := fakeExe(t)
	newPath := newBinary(t, exe, "ovp-agent 0.2.0 (commit abc1234, built 2027-01-15)")
	want := read(t, newPath)

	if Pending() {
		t.Fatal("Pending must be false before an upgrade")
	}
	if err := Replace(newPath, "v0.2.0"); err != nil {
		t.Fatalf("Replace: %v", err)
	}
	if read(t, exe) != want {
		t.Error("the executable is not the new binary")
	}
	if read(t, exe+".bak") != "old" {
		t.Error("the previous binary was not kept as .bak")
	}
	if exists(newPath) {
		t.Error("the new file should have been moved, not copied")
	}
	if !Pending() {
		t.Error("Pending must be true after Replace")
	}
}

func TestReplaceRejectsWrongVersion(t *testing.T) {
	exe := fakeExe(t)
	// 0.2.0 is a substring of 0.2.01, so this also checks that whole words are compared.
	newPath := newBinary(t, exe, "ovp-agent 0.2.01 (commit abc1234, built 2027-01-15)")
	err := Replace(newPath, "0.2.0")
	if err == nil || !strings.Contains(err.Error(), "0.2.0") {
		t.Fatalf("Replace = %v, want a version mismatch error", err)
	}
	if read(t, exe) != "old" || Pending() {
		t.Error("a rejected upgrade must leave the installation untouched")
	}
}

func TestReplaceRejectsBinaryThatDoesNotRun(t *testing.T) {
	exe := fakeExe(t)
	newPath := filepath.Join(filepath.Dir(exe), "new"+exeSuffix())
	write(t, newPath, "this is not an executable")
	if err := Replace(newPath, "0.2.0"); err == nil {
		t.Fatal("Replace must fail when the new file cannot be run")
	}
	if read(t, exe) != "old" || Pending() {
		t.Error("a rejected upgrade must leave the installation untouched")
	}
}

func TestReplaceRejectsEmptyVersion(t *testing.T) {
	exe := fakeExe(t)
	newPath := newBinary(t, exe, "ovp-agent 0.2.0")
	if err := Replace(newPath, ""); err == nil {
		t.Fatal("Replace must refuse an empty target version")
	}
}

func TestReplaceOverwritesStaleBackup(t *testing.T) {
	exe := fakeExe(t)
	write(t, exe+".bak", "ancient")
	write(t, exe+".failed", "junk")
	newPath := newBinary(t, exe, "ovp-agent 0.2.0")
	if err := Replace(newPath, "0.2.0"); err != nil {
		t.Fatalf("Replace: %v", err)
	}
	if read(t, exe+".bak") != "old" {
		t.Errorf(".bak = %q, want the binary that was just replaced", read(t, exe+".bak"))
	}
	if exists(exe + ".failed") {
		t.Error("a leftover .failed file should be removed")
	}
}

func TestConfirmRemovesBackup(t *testing.T) {
	exe := fakeExe(t)
	write(t, exe+".bak", "previous")
	write(t, exe+".failed", "junk")
	if err := Confirm(); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if Pending() || exists(exe+".failed") {
		t.Error("Confirm must remove .bak and .failed")
	}
	if read(t, exe) != "old" {
		t.Error("Confirm must not touch the executable")
	}
	if err := Confirm(); err != nil {
		t.Errorf("Confirm without a backup should be a no-op, got %v", err)
	}
}

func TestRollbackRestoresBackup(t *testing.T) {
	exe := fakeExe(t)
	write(t, exe+".bak", "previous")
	if err := Rollback(); err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	if read(t, exe) != "previous" {
		t.Errorf("executable = %q, want the restored backup", read(t, exe))
	}
	if Pending() {
		t.Error(".bak must be gone after a rollback")
	}
	if exists(exe + ".failed") {
		t.Error(".failed should be removed when nothing holds it open")
	}
}

func TestRollbackWithoutBackupFails(t *testing.T) {
	exe := fakeExe(t)
	if err := Rollback(); err == nil {
		t.Fatal("Rollback must fail when there is no backup")
	}
	if read(t, exe) != "old" {
		t.Error("a failed rollback must not touch the executable")
	}
}

func TestExecutableResolvesToAFile(t *testing.T) {
	p, err := Executable()
	if err != nil || !filepath.IsAbs(p) || !exists(p) {
		t.Errorf("Executable() = %q, %v", p, err)
	}
}

func TestReplaceRejectsOtherDirectory(t *testing.T) {
	exe := fakeExe(t)
	newPath := newBinary(t, exe, "ovp-agent 0.2.0")
	other := filepath.Join(t.TempDir(), filepath.Base(newPath))
	if err := os.Rename(newPath, other); err != nil {
		t.Fatal(err)
	}
	if err := Replace(other, "0.2.0"); err == nil {
		t.Fatal("Replace must reject a file from another directory")
	}
	if read(t, exe) != "old" || Pending() || !exists(other) {
		t.Error("a rejected upgrade must not touch anything")
	}
}

func TestReplacePreservesMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission bits are not meaningful on Windows")
	}
	exe := fakeExe(t)
	if err := os.Chmod(exe, 0o750); err != nil {
		t.Fatal(err)
	}
	newPath := newBinary(t, exe, "ovp-agent 0.2.0")
	if err := Replace(newPath, "0.2.0"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(exe)
	if err != nil || info.Mode().Perm() != 0o750 {
		t.Errorf("mode = %v, %v; want 0750", info.Mode().Perm(), err)
	}
}

func TestRollbackWhenBinaryMissing(t *testing.T) {
	exe := fakeExe(t)
	write(t, exe+".bak", "previous")
	if err := os.Remove(exe); err != nil {
		t.Fatal(err)
	}
	if err := Rollback(); err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	if read(t, exe) != "previous" || Pending() {
		t.Error("the backup must be restored even when the executable is gone")
	}
}
