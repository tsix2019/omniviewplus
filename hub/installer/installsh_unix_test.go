//go:build unix

package installer

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// Run as root, --no-service leaves a root-owned binary that no one else can
// write, and refuses an install directory that others can write to.
func TestInstallShNoServiceAsRoot(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	agent := []byte(fakeAgentSh)
	name := "ovp-agent_9.9.9_" + platform()
	hub := fakeHub(t, map[string][]byte{"SHA256SUMS": []byte(hexSum(agent) + "  " + name + "\n"), name: agent})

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

	shared := filepath.Join(t.TempDir(), "shared")
	if err := os.Mkdir(shared, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(shared, 0o777); err != nil {
		t.Fatal(err)
	}
	r = runInstallShWith(t, shared, nil, hub.URL, "--no-service")
	if r.code == 0 || !strings.Contains(r.out, "writable") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if _, err := os.Stat(filepath.Join(shared, "ovp-agent")); !os.IsNotExist(err) {
		t.Error("installed into a directory others can write to")
	}
}
