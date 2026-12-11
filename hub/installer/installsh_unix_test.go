//go:build unix

package installer

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

func init() {
	fileOwner = func(path string) string {
		info, err := os.Stat(path)
		if err != nil {
			return err.Error()
		}
		st := info.Sys().(*syscall.Stat_t)
		return fmt.Sprintf("uid=%d gid=%d mode=%04o", st.Uid, st.Gid, info.Mode().Perm())
	}
}

// "ovp-agent install", run as root, refuses a binary that root does not own
// or that others can write. tar, run as root, keeps the owner and mode
// recorded in the archive, so the binary unpacked from a GitHub archive is
// handed to root and made 0755 before it is run.
func TestInstallShRunsARootOwnedBinary(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	agent := fakeAgent(t)
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "ovp-agent", Mode: 0o775, Size: int64(len(agent)), Uid: 4321, Gid: 4321, Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(agent); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(tw.Close(), gz.Close()); err != nil {
		t.Fatal(err)
	}
	archive := buf.Bytes()
	archiveName := "ovp-agent_9.9.9_" + platform() + ".tar.gz"
	mirror := githubMirror(t, map[string][]byte{"SHA256SUMS": []byte(hexSum(archive) + "  " + archiveName + "\n"), archiveName: archive})
	hub := fakeHub(t, nil)

	ownerLog := filepath.Join(t.TempDir(), "owner.log")
	r := runInstallShWith(t, "", []string{"OVP_FAKE_OWNER_LOG=" + ownerLog}, hub.URL, "--token", "tok", "--github-mirror", mirror.URL+"/")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	b, err := os.ReadFile(ownerLog)
	if err != nil {
		t.Fatal(err)
	}
	if want := "install uid=0 gid=0 mode=0755\n"; !strings.Contains(string(b), want) {
		t.Errorf("the binary run for install: %q, want a line %q", b, want)
	}
}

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
