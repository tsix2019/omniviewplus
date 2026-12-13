//go:build unix

package installtype

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// packageDir makes a directory holding an executable and returns the
// executable's path. The directory and the executable belong to the account
// running the test, as a package's files belong to the package user on DSM.
func packageDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "bin")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil { // whatever the umask gave
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "ovp-agent")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return exe
}

func writeTypeMarker(t *testing.T, exe, content string) string {
	t.Helper()
	path := filepath.Join(filepath.Dir(exe), TypeMarkerName)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// P3-ac: a platform package installs <exe dir>/.install-type holding
// "package", and commands run from a shell then see a package install.
func TestReadTypeMarker(t *testing.T) {
	exe := packageDir(t)
	if got := ReadTypeMarker(exe); got != "" {
		t.Errorf("ReadTypeMarker = %q without a marker, want empty", got)
	}
	writeTypeMarker(t, exe, "package\n")
	if got := ReadTypeMarker(exe); got != Package {
		t.Errorf("ReadTypeMarker = %q, want package", got)
	}
	// Only "package": the marker can never make an install less restricted,
	// and docker is for the image's environment variable.
	for _, content := range []string{"binary\n", "docker\n", "", "packages\n", "package manager\n"} {
		writeTypeMarker(t, exe, content)
		if got := ReadTypeMarker(exe); got != "" {
			t.Errorf("ReadTypeMarker = %q for %q, want empty", got, content)
		}
	}
	writeTypeMarker(t, exe, " Package \r\n")
	if got := ReadTypeMarker(exe); got != Package {
		t.Errorf("ReadTypeMarker = %q for a padded marker, want package", got)
	}
}

// Only the first maxMarkerSize bytes of a regular file are read, as for
// .managed-by.
func TestReadTypeMarkerNeedsASmallRegularFile(t *testing.T) {
	exe := packageDir(t)
	writeTypeMarker(t, exe, strings.Repeat(" ", maxMarkerSize)+"package\n")
	if got := ReadTypeMarker(exe); got != "" {
		t.Errorf("ReadTypeMarker = %q, want empty: only the first %d bytes are read", got, maxMarkerSize)
	}
	path := filepath.Join(filepath.Dir(exe), TypeMarkerName)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := ReadTypeMarker(exe); got != "" {
		t.Errorf("ReadTypeMarker = %q for a directory, want empty", got)
	}
}

func TestReadTypeMarkerDoesNotFollowSymlinks(t *testing.T) {
	exe := packageDir(t)
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(victim, []byte("package\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, filepath.Join(filepath.Dir(exe), TypeMarkerName)); err != nil {
		t.Fatal(err)
	}
	if got := ReadTypeMarker(exe); got != "" {
		t.Errorf("ReadTypeMarker = %q through a symbolic link, want empty", got)
	}
}

func TestReadTypeMarkerDoesNotHangOnAFIFO(t *testing.T) {
	exe := packageDir(t)
	if err := syscall.Mkfifo(filepath.Join(filepath.Dir(exe), TypeMarkerName), 0o644); err != nil {
		t.Fatal(err)
	}
	done := make(chan string, 1)
	go func() { done <- ReadTypeMarker(exe) }()
	select {
	case got := <-done:
		if got != "" {
			t.Errorf("ReadTypeMarker = %q for a FIFO, want empty", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ReadTypeMarker blocked on a FIFO")
	}
}

// A directory every account may write to (/tmp, sticky or not) holds no
// trusted marker: another account could plant one there.
func TestReadTypeMarkerIgnoresADirectoryOthersMayWrite(t *testing.T) {
	for _, mode := range []os.FileMode{0o777, 0o777 | os.ModeSticky, 0o757} {
		exe := packageDir(t)
		writeTypeMarker(t, exe, "package\n")
		if err := os.Chmod(filepath.Dir(exe), mode); err != nil {
			t.Fatal(err)
		}
		if got := ReadTypeMarker(exe); got != "" {
			t.Errorf("ReadTypeMarker = %q in a directory with mode %v, want empty", got, mode)
		}
	}
}

// The directory must belong to root or to the executable's owner, and the
// marker to root or to the directory's owner. Changing owners needs root.
func TestReadTypeMarkerOwners(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root to change owners")
	}
	const other, third = 12345, 23456
	for _, c := range []struct {
		name             string
		dir, exe, marker int
		want             string
	}{
		{"all root (QNAP, Proxmox)", 0, 0, 0, Package},
		{"package user (DSM)", other, other, other, Package},
		{"root directory, marker by root", 0, other, 0, Package},
		{"package user's directory, marker by root", other, other, 0, Package},
		{"directory of another account", other, 0, other, ""},
		{"directory of a third account", third, other, third, ""},
		{"marker of another account in root's directory", 0, 0, other, ""},
		{"marker of another account in the package user's directory", other, other, third, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			exe := packageDir(t)
			marker := writeTypeMarker(t, exe, "package\n")
			for path, uid := range map[string]int{filepath.Dir(exe): c.dir, exe: c.exe, marker: c.marker} {
				if err := os.Lchown(path, uid, uid); err != nil {
					t.Fatal(err)
				}
			}
			if got := ReadTypeMarker(exe); got != c.want {
				t.Errorf("ReadTypeMarker = %q, want %q", got, c.want)
			}
		})
	}
}

func TestDetectReadsTheTypeMarker(t *testing.T) {
	t.Setenv("OVP_INSTALL_TYPE", "")
	exe := packageDir(t)
	withExecutable(t, exe)
	if got := Detect(); got != Binary {
		t.Errorf("Detect() = %q without a marker, want binary", got)
	}
	if got := DetectTypeMarker(); got != Binary {
		t.Errorf("DetectTypeMarker() = %q without a marker, want binary", got)
	}
	writeTypeMarker(t, exe, "package\n")
	if got := Detect(); got != Package {
		t.Errorf("Detect() = %q with a marker, want package", got)
	}
	if got := DetectTypeMarker(); got != Package {
		t.Errorf("DetectTypeMarker() = %q with a marker, want package", got)
	}
	t.Setenv("OVP_INSTALL_TYPE", "docker")
	if got := Detect(); got != Docker {
		t.Errorf("Detect() = %q, want docker: the environment wins", got)
	}
}
