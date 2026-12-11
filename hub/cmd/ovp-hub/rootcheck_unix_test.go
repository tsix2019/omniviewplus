//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The real inspection reports owner and mode, so a group-writable file and
// one owned by another account are refused when run as root.
func TestRootCheckInspectsRealFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "ovp-hub")
	if err := os.WriteFile(exe, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(exe, 0o775); err != nil {
		t.Fatal(err)
	}
	info, err := inspectPath(exe)
	if err != nil {
		t.Fatal(err)
	}
	if info.uid != uint32(os.Getuid()) || info.mode != 0o775 {
		t.Fatalf("inspectPath = %+v; want uid %d, mode 0775", info, os.Getuid())
	}
	rc := &rootCheck{euid: 0, goos: "linux", inspect: inspectPath}
	_, err = rc.check(exe, "doctor", nil, false)
	if err == nil {
		t.Fatal("a group-writable binary was accepted")
	}
	if os.Getuid() == 0 && !strings.Contains(err.Error(), "writable by its group or others (mode 0775)") {
		t.Fatalf("err %v; want the mode named", err)
	}
	if os.Getuid() == 0 {
		if err := os.Chmod(exe, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := rc.check(exe, "doctor", nil, false); err != nil {
			t.Fatalf("a root-owned 0755 binary in a root-owned 0755 directory: %v", err)
		}
		if err := os.Chown(exe, 1000, 1000); err != nil {
			t.Fatal(err)
		}
		if _, err := rc.check(exe, "doctor", nil, false); err == nil || !strings.Contains(err.Error(), "owned by uid 1000") {
			t.Fatalf("err %v; want the foreign owner named", err)
		}
	}
}
