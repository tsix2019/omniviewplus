//go:build unix

package installer

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

// Run as root, --no-service leaves a root-owned binary that no one else can
// write, and refuses an install directory that others can write to (on
// Linux that includes its group).
func TestInstallShNoServiceAsRoot(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	hub, _ := agentHub(t)

	r := runInstallSh(t, hub.URL, "--no-service")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	info, err := os.Stat(filepath.Join(r.installDir, "ovp-agent"))
	if err != nil {
		t.Fatal(err)
	}
	st := info.Sys().(*syscall.Stat_t)
	if info.Mode().Perm() != 0o755 || st.Uid != 0 || st.Gid != 0 {
		t.Errorf("binary mode %v owner %d:%d, want 0755 root:0", info.Mode(), st.Uid, st.Gid)
	}

	modes := []os.FileMode{0o777}
	if runtime.GOOS == "linux" {
		modes = append(modes, 0o775)
	}
	for _, mode := range modes {
		shared := filepath.Join(t.TempDir(), "shared")
		if err := os.Mkdir(shared, mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(shared, mode); err != nil {
			t.Fatal(err)
		}
		r = runInstallShWith(t, shared, nil, hub.URL, "--no-service")
		if r.code == 0 || !strings.Contains(r.out, "writable") {
			t.Fatalf("mode %v: exit %d\n%s", mode, r.code, r.out)
		}
		if _, err := os.Stat(filepath.Join(shared, "ovp-agent")); !os.IsNotExist(err) {
			t.Errorf("mode %v: installed into a directory others can write to", mode)
		}
	}
}
