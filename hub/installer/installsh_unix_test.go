//go:build unix

package installer

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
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

// Run as root, --uninstall deletes the contents of an /opt/ovp-agent that
// belongs to the service user with that user's rights, and then removes the
// empty directory: root never walks a tree that the service user could
// rearrange while rm goes through it. A root-owned directory planted in it
// stays, as the service user cannot delete it, and the script says so.
// Needs root and an ovp-agent user (CI creates one in its container).
func TestInstallShUninstallDeletesAsTheServiceUser(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	u, err := user.Lookup("ovp-agent")
	if err != nil {
		t.Skip("needs an ovp-agent user")
	}
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	lookSh(t)

	setup := func(t *testing.T, pinned bool) (root, owned string) {
		// The service user must be able to enter the temporary directories.
		root = t.TempDir()
		if err := os.Chmod(root, 0o755); err != nil {
			t.Fatal(err)
		}
		owned = filepath.Join(root, "opt", "ovp-agent")
		for _, rel := range []string{"ovp-agent", ".ovp-update-1/ovp-agent", "..x"} {
			p := filepath.Join(owned, rel)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte("x"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := filepath.Walk(owned, func(p string, _ os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			return os.Lchown(p, uid, gid)
		}); err != nil {
			t.Fatal(err)
		}
		if pinned {
			// Owned by root: the service user cannot empty it, root's rm could.
			if err := os.MkdirAll(filepath.Join(owned, "pinned"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(owned, "pinned", "keep"), []byte("keep"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return root, owned
	}

	t.Run("removed", func(t *testing.T) {
		root, owned := setup(t, false)
		out, err := uninstallIn(t, root)
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if _, err := os.Lstat(owned); !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v\n%s", owned, err, out)
		}
	})
	t.Run("root-owned leftover", func(t *testing.T) {
		root, owned := setup(t, true)
		out, err := uninstallIn(t, root)
		if err == nil || !strings.Contains(out, "could not remove everything") || !strings.Contains(out, "pinned") {
			t.Errorf("err = %v, want a report of the leftover\n%s", err, out)
		}
		// A plain rm -rf as root would bring the race back: the advice is to
		// kill the service user's processes first and check that none is
		// left, or to empty the directory as that user and rmdir it as root.
		for _, want := range []string{"pkill -KILL -u ovp-agent", "pgrep -u ovp-agent", "empty it as the ovp-agent user",
			"rmdir", "not with a plain rm -rf as root"} {
			if !strings.Contains(out, want) {
				t.Errorf("the refusal lacks %q", want)
			}
		}
		if t.Failed() {
			t.Errorf("the refusal lacks the safe ways to remove the directory\n%s", out)
		}
		if _, err := os.Stat(filepath.Join(owned, "pinned", "keep")); err != nil {
			t.Errorf("root deleted inside the service user's directory: %v", err)
		}
		if _, err := os.Lstat(filepath.Join(owned, "ovp-agent")); !os.IsNotExist(err) {
			t.Errorf("the service user's files were not removed: %v", err)
		}
	})
}

// Under systemd root owns /opt/ovp-agent (plan p2-07, D34). --uninstall run
// as root deletes such a directory directly; a file the service user left
// in it from before the conversion does not matter, as only directories
// others can write to could be swapped while rm walks the tree.
func TestInstallShUninstallRootOwnedDir(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	lookSh(t)
	root := t.TempDir()
	owned := filepath.Join(root, "opt", "ovp-agent")
	for _, rel := range []string{"ovp-agent", "ovp-agent.bak", ".ovp-agent-upgrade-1"} {
		p := filepath.Join(owned, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Lchown(filepath.Join(owned, ".ovp-agent-upgrade-1"), 4321, 4321); err != nil {
		t.Fatal(err)
	}
	out, err := uninstallIn(t, root)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, err := os.Lstat(owned); !os.IsNotExist(err) {
		t.Errorf("%s is still there: %v\n%s", owned, err, out)
	}
}
