package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestParseTarget(t *testing.T) {
	for target, want := range map[string][2]string{
		"linux_amd64_v1":         {"linux", "amd64"},
		"linux_arm64_v8.0":       {"linux", "arm64"},
		"linux_arm_7":            {"linux", "armv7"},
		"linux_386_sse2":         {"linux", "386"},
		"linux_riscv64_rva20u64": {"linux", "riscv64"},
		"linux_mipsle_softfloat": {"linux", "mipsle"},
		"linux_mips_softfloat":   {"linux", "mips"},
		"windows_amd64_v1":       {"windows", "amd64"},
		"windows_arm64_v8.0":     {"windows", "arm64"},
		"darwin_amd64_v1":        {"darwin", "amd64"},
		"darwin_arm64":           {"darwin", "arm64"},
	} {
		goos, arch, err := parseTarget(target)
		if err != nil || goos != want[0] || arch != want[1] {
			t.Errorf("parseTarget(%q) = %q, %q, %v; want %q, %q", target, goos, arch, err, want[0], want[1])
		}
	}
	for _, bad := range []string{"", "linux", "linux_arm", "linux_arm_6"} {
		if _, _, err := parseTarget(bad); err == nil {
			t.Errorf("parseTarget(%q) should fail", bad)
		}
	}
}

func TestAddAndClean(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "build", "agents")
	bin := filepath.Join(dir, "ovp-agent")
	os.WriteFile(bin, []byte("binary"), 0o755)
	var stderr bytes.Buffer

	if code := run([]string{"add", "-path", bin, "-target", "linux_arm_7", "-version", "0.2.0", "-out", out}, &stderr); code != 0 {
		t.Fatalf("add: exit %d: %s", code, stderr.String())
	}
	if code := run([]string{"add", "-path", bin, "-target", "windows_amd64_v1", "-version", "0.2.0", "-out", out}, &stderr); code != 0 {
		t.Fatalf("add windows: exit %d: %s", code, stderr.String())
	}
	for _, name := range []string{"ovp-agent_0.2.0_linux_armv7", "ovp-agent_0.2.0_windows_amd64.exe"} {
		if b, err := os.ReadFile(filepath.Join(out, name)); err != nil || string(b) != "binary" {
			t.Errorf("%s: %q, %v", name, b, err)
		}
	}

	if code := run([]string{"add", "-path", bin, "-target", "plan9_amd64_v1", "-version", "0.2.0", "-out", out}, &stderr); code == 0 {
		t.Error("an unsupported platform must be rejected")
	}
	if code := run([]string{"add", "-path", bin, "-target", "linux_amd64_v1", "-version", "not-a-version", "-out", out}, &stderr); code == 0 {
		t.Error("an invalid version must be rejected")
	}

	if code := run([]string{"clean", "-out", out}, &stderr); code != 0 {
		t.Fatalf("clean: exit %d: %s", code, stderr.String())
	}
	entries, err := os.ReadDir(out)
	if err != nil || len(entries) != 0 {
		t.Errorf("after clean: %d entries, err %v; want an empty directory", len(entries), err)
	}
}

func TestUnknownCommand(t *testing.T) {
	var stderr bytes.Buffer
	if code := run([]string{"bogus"}, &stderr); code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
}

// add replaces an existing file of the same name and leaves no temporary
// files behind.
func TestAddReplaces(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "agents")
	bin := filepath.Join(dir, "ovp-agent")
	var stderr bytes.Buffer
	for _, content := range []string{"old", "new"} {
		if err := os.WriteFile(bin, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
		if code := run([]string{"add", "-path", bin, "-target", "linux_amd64_v1", "-version", "0.2.0", "-out", out}, &stderr); code != 0 {
			t.Fatalf("add %s: exit %d: %s", content, code, stderr.String())
		}
	}
	entries, err := os.ReadDir(out)
	if err != nil || len(entries) != 1 || entries[0].Name() != "ovp-agent_0.2.0_linux_amd64" {
		t.Fatalf("entries %v, err %v; want only ovp-agent_0.2.0_linux_amd64", entries, err)
	}
	if b, _ := os.ReadFile(filepath.Join(out, entries[0].Name())); string(b) != "new" {
		t.Errorf("content %q; want %q", b, "new")
	}
}

// A missing source binary fails and writes nothing.
func TestAddMissingSource(t *testing.T) {
	out := filepath.Join(t.TempDir(), "agents")
	if err := os.Mkdir(out, 0o755); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	if code := run([]string{"add", "-path", filepath.Join(out, "nope"), "-target", "linux_amd64_v1", "-version", "0.2.0", "-out", out}, &stderr); code == 0 {
		t.Fatal("a missing source must fail")
	}
	entries, err := os.ReadDir(out)
	if err != nil || len(entries) != 0 {
		t.Errorf("entries %v, err %v; want an empty directory", entries, err)
	}
}

// A copy that fails part-way removes its temporary file and leaves no agent
// file behind.
func TestAddCopyFailureRemovesTemp(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "agents")
	bin := filepath.Join(dir, "ovp-agent")
	if err := os.WriteFile(bin, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	orig := copyContents
	t.Cleanup(func() { copyContents = orig })
	copyContents = func(dst io.Writer, src io.Reader) (int64, error) {
		n, _ := io.CopyN(dst, src, 3) // a partial write, then a failure
		return n, errors.New("disk full")
	}
	var stderr bytes.Buffer
	if code := run([]string{"add", "-path", bin, "-target", "linux_amd64_v1", "-version", "0.2.0", "-out", out}, &stderr); code == 0 {
		t.Fatal("a failed copy must fail")
	}
	if !strings.Contains(stderr.String(), "disk full") {
		t.Errorf("stderr %q; want the copy error", stderr.String())
	}
	entries, err := os.ReadDir(out)
	if err != nil || len(entries) != 0 {
		t.Errorf("entries %v, err %v; want an empty directory", entries, err)
	}
}

// The added file is executable regardless of the source mode and the umask.
func TestAddSetsMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix permission bits only")
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "agents")
	bin := filepath.Join(dir, "ovp-agent")
	if err := os.WriteFile(bin, []byte("binary"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	if code := run([]string{"add", "-path", bin, "-target", "linux_amd64_v1", "-version", "0.2.0", "-out", out}, &stderr); code != 0 {
		t.Fatalf("add: exit %d: %s", code, stderr.String())
	}
	fi, err := os.Stat(filepath.Join(out, "ovp-agent_0.2.0_linux_amd64"))
	if err != nil || fi.Mode().Perm() != 0o755 {
		t.Errorf("mode %v, err %v; want 0755", fi.Mode(), err)
	}
}

// clean removes the temporary files an interrupted add leaves behind.
func TestCleanRemovesTempLeftovers(t *testing.T) {
	out := t.TempDir()
	for _, name := range []string{".tmp-ABCDEF", "ovp-agent_0.1.0_windows_amd64.exe"} {
		if err := os.WriteFile(filepath.Join(out, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var stderr bytes.Buffer
	if code := run([]string{"clean", "-out", out}, &stderr); code != 0 {
		t.Fatalf("clean: exit %d: %s", code, stderr.String())
	}
	entries, err := os.ReadDir(out)
	if err != nil || len(entries) != 0 {
		t.Errorf("entries %v, err %v; want an empty directory", entries, err)
	}
}

// clean only removes agent files: any other entry makes it fail and is left
// untouched, so it can never empty a directory it was pointed at by mistake.
func TestCleanRefusesForeignEntries(t *testing.T) {
	out := t.TempDir()
	for _, name := range []string{"ovp-agent_0.1.0_linux_amd64", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(out, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(out, "ovp-agent_0.1.0_linux_arm64"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "ovp-agent_0.1.0_linux_arm64", "keep"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	if code := run([]string{"clean", "-out", out}, &stderr); code == 0 {
		t.Fatal("clean must fail when the directory holds other entries")
	}
	for _, name := range []string{"notes.txt", filepath.Join("ovp-agent_0.1.0_linux_arm64", "keep")} {
		if _, err := os.Stat(filepath.Join(out, name)); err != nil {
			t.Errorf("%s was removed: %v", name, err)
		}
	}
}

// clean creates a missing output directory.
func TestCleanCreatesDir(t *testing.T) {
	out := filepath.Join(t.TempDir(), "build", "agents")
	var stderr bytes.Buffer
	if code := run([]string{"clean", "-out", out}, &stderr); code != 0 {
		t.Fatalf("clean: exit %d: %s", code, stderr.String())
	}
	if fi, err := os.Stat(out); err != nil || !fi.IsDir() {
		t.Fatalf("%s: %v", out, err)
	}
}

func symlinkOrSkip(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
}

// Symlinks inside the output directory are never followed: add replaces the
// link itself and clean removes the link, never what it points to.
func TestSymlinksAreNotFollowed(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "agents")
	if err := os.Mkdir(out, 0o755); err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(dir, "victim")
	if err := os.WriteFile(victim, []byte("precious"), 0o644); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, victim, filepath.Join(out, "ovp-agent_0.2.0_linux_amd64"))
	symlinkOrSkip(t, victim, filepath.Join(out, "ovp-agent_0.1.0_linux_amd64"))
	bin := filepath.Join(dir, "ovp-agent")
	if err := os.WriteFile(bin, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	if code := run([]string{"add", "-path", bin, "-target", "linux_amd64_v1", "-version", "0.2.0", "-out", out}, &stderr); code != 0 {
		t.Fatalf("add: exit %d: %s", code, stderr.String())
	}
	if fi, err := os.Lstat(filepath.Join(out, "ovp-agent_0.2.0_linux_amd64")); err != nil || !fi.Mode().IsRegular() {
		t.Errorf("added file: %v, %v; want a regular file", fi, err)
	}
	if code := run([]string{"clean", "-out", out}, &stderr); code != 0 {
		t.Fatalf("clean: exit %d: %s", code, stderr.String())
	}
	if entries, _ := os.ReadDir(out); len(entries) != 0 {
		t.Errorf("after clean: %v; want none", entries)
	}
	if b, err := os.ReadFile(victim); err != nil || string(b) != "precious" {
		t.Errorf("symlink target changed: %q, %v", b, err)
	}
}

// An output directory that is itself a symlink is refused.
func TestSymlinkedOutputDirIsRefused(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(real, "ovp-agent_0.1.0_linux_amd64"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "agents")
	symlinkOrSkip(t, real, out)
	bin := filepath.Join(dir, "ovp-agent")
	if err := os.WriteFile(bin, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	if code := run([]string{"clean", "-out", out}, &stderr); code == 0 {
		t.Error("clean must refuse a symlinked output directory")
	}
	if code := run([]string{"add", "-path", bin, "-target", "linux_amd64_v1", "-version", "0.2.0", "-out", out}, &stderr); code == 0 {
		t.Error("add must refuse a symlinked output directory")
	}
	if entries, _ := os.ReadDir(real); len(entries) != 1 {
		t.Errorf("symlink target directory changed: %v", entries)
	}
}
