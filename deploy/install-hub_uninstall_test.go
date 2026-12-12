//go:build linux

package deploy

import (
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// removeOwnedDir runs install-hub.sh's remove_owned_dir on dir as the
// current user (root), through the OVP_INSTALL_HUB_LIB hook.
func removeOwnedDir(t *testing.T, dir string) (string, error) {
	t.Helper()
	script, err := filepath.Abs("install-hub.sh")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", `. "$1"; remove_owned_dir "$2"`, "t", script, dir)
	cmd.Env = append(os.Environ(), "OVP_INSTALL_HUB_LIB=1")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// --uninstall never lets root walk a tree the ovp-hub user owns ($PREFIX,
// and $DATA_DIR with --purge): the contents are deleted as ovp-hub and root
// only removes the empty directory, so a symlink the service user planted
// cannot make root delete files outside it. A root-owned leftover is named,
// with the safe ways to remove it by hand. Needs root and an ovp-hub user.
func TestInstallHubUninstallDeletesAsTheServiceUser(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	u, err := user.Lookup("ovp-hub")
	if err != nil {
		t.Skip("needs an ovp-hub user")
	}
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)

	setup := func(t *testing.T) (root, owned, victim string) {
		root = t.TempDir()
		for _, d := range []string{filepath.Dir(root), root} {
			if err := os.Chmod(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		// A root file outside the directory, reachable through a symlink
		// the service user put inside it.
		victim = filepath.Join(root, "etc", "victim")
		if err := os.MkdirAll(filepath.Dir(victim), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(victim, []byte("keep"), 0o644); err != nil {
			t.Fatal(err)
		}
		owned = filepath.Join(root, "opt", "ovp-hub")
		for _, rel := range []string{"ovp-hub", "agents/ovp-agent_1.0.0_linux_amd64", ".ovp-hub-update-1/ovp-hub", "..x"} {
			p := filepath.Join(owned, rel)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte("x"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Symlink(filepath.Dir(victim), filepath.Join(owned, "agents", "link")); err != nil {
			t.Fatal(err)
		}
		if err := filepath.Walk(owned, func(p string, _ os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			return os.Lchown(p, uid, gid)
		}); err != nil {
			t.Fatal(err)
		}
		return root, owned, victim
	}

	t.Run("removed", func(t *testing.T) {
		_, owned, victim := setup(t)
		out, err := removeOwnedDir(t, owned)
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if _, err := os.Lstat(owned); !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v\n%s", owned, err, out)
		}
		if _, err := os.Stat(victim); err != nil {
			t.Errorf("a file outside the directory was deleted through the symlink: %v", err)
		}
	})
	t.Run("root-owned leftover", func(t *testing.T) {
		_, owned, victim := setup(t)
		if err := os.MkdirAll(filepath.Join(owned, "pinned"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(owned, "pinned", "keep"), []byte("keep"), 0o644); err != nil {
			t.Fatal(err)
		}
		out, err := removeOwnedDir(t, owned)
		if err == nil || !strings.Contains(out, "could not remove everything") || !strings.Contains(out, "pinned") {
			t.Fatalf("err = %v, want a report of the leftover\n%s", err, out)
		}
		for _, want := range []string{"pkill -KILL -u ovp-hub", "pgrep -u ovp-hub", "empty it as the ovp-hub user",
			"rmdir", "not with a plain rm -rf as root"} {
			if !strings.Contains(out, want) {
				t.Errorf("the refusal lacks %q\n%s", want, out)
			}
		}
		if _, err := os.Stat(filepath.Join(owned, "pinned", "keep")); err != nil {
			t.Errorf("root deleted inside the service user's directory: %v", err)
		}
		if _, err := os.Lstat(filepath.Join(owned, "ovp-hub")); !os.IsNotExist(err) {
			t.Errorf("the service user's files were not removed: %v", err)
		}
		if _, err := os.Stat(victim); err != nil {
			t.Errorf("a file outside the directory was deleted through the symlink: %v", err)
		}
	})
	t.Run("root-owned directory", func(t *testing.T) {
		root := t.TempDir()
		env := filepath.Join(root, "etc", "ovp-hub")
		if err := os.MkdirAll(env, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(env, "ovp-hub.env"), []byte("OVP_LISTEN=:4399\n"), 0o640); err != nil {
			t.Fatal(err)
		}
		if out, err := removeOwnedDir(t, env); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if _, err := os.Lstat(env); !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v", env, err)
		}
	})
	t.Run("root-owned directory others can write to", func(t *testing.T) {
		root := t.TempDir()
		dir := filepath.Join(root, "opt", "ovp-hub")
		if err := os.MkdirAll(filepath.Join(dir, "agents"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Lchown(filepath.Join(dir, "agents"), uid, gid); err != nil {
			t.Fatal(err)
		}
		out, err := removeOwnedDir(t, dir)
		if err == nil || !strings.Contains(out, "another account can write to") {
			t.Fatalf("err = %v, want a refusal\n%s", err, out)
		}
		if _, err := os.Stat(filepath.Join(dir, "agents")); err != nil {
			t.Errorf("the directory was removed anyway: %v", err)
		}
	})
	t.Run("another owner", func(t *testing.T) {
		root := t.TempDir()
		dir := filepath.Join(root, "opt", "ovp-hub")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Lchown(dir, 4321, 4321); err != nil {
			t.Fatal(err)
		}
		out, err := removeOwnedDir(t, dir)
		if err == nil || !strings.Contains(out, "belongs neither to this account nor to the ovp-hub user") {
			t.Fatalf("err = %v, want a refusal\n%s", err, out)
		}
	})
	t.Run("symlink", func(t *testing.T) {
		root := t.TempDir()
		link := filepath.Join(root, "ovp-hub")
		if err := os.Symlink(root, link); err != nil {
			t.Fatal(err)
		}
		out, err := removeOwnedDir(t, link)
		if err == nil || !strings.Contains(out, "is a symlink") {
			t.Fatalf("err = %v, want a refusal\n%s", err, out)
		}
	})
}

// The uninstall steps go through remove_owned_dir; no rm -rf of the
// service user's directories is left in the script.
func TestInstallHubUninstallUsesRemoveOwnedDir(t *testing.T) {
	s := read(t, "install-hub.sh")
	for _, want := range []string{`remove_owned_dir "$PREFIX"`, `remove_owned_dir "$DATA_DIR"`, `remove_owned_dir "$ENV_DIR"`} {
		if !strings.Contains(s, want) {
			t.Errorf("install-hub.sh lacks %s", want)
		}
	}
	for _, bad := range []string{`rm -rf "$PREFIX"`, `rm -rf "$DATA_DIR"`} {
		if strings.Contains(s, bad) {
			t.Errorf("install-hub.sh still runs %s", bad)
		}
	}
}

// libCall runs one of install-hub.sh's functions through the
// OVP_INSTALL_HUB_LIB hook: sh -c '. script; <call>' with args as $2...
func libCall(t *testing.T, call string, env []string, args ...string) (string, error) {
	t.Helper()
	script, err := filepath.Abs("install-hub.sh")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", append([]string{"-c", `. "$1"; shift; ` + call, "t", script}, args...)...)
	cmd.Env = append(append(os.Environ(), "OVP_INSTALL_HUB_LIB=1"), env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// The check before root deletes a directory of its own ($ENV_DIR) stops at
// the first directory another account can write to: root does not walk into
// it. Runs as any user (world-writable directories match for everyone).
func TestInstallHubForeignDirsDoesNotDescend(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil { // whatever the umask made of it
		t.Fatal(err)
	}
	for _, rel := range []string{"open", "open/inner", "open/inner/deeper", "plain"} {
		p := filepath.Join(dir, rel)
		if err := os.Mkdir(p, 0o755); err != nil {
			t.Fatal(err)
		}
		mode := os.FileMode(0o755)
		if strings.HasPrefix(rel, "open") {
			mode = 0o777
		}
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
	}
	out, err := libCall(t, `foreign_dirs "$1" "$(id -u)"`, nil, dir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var printed []string
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if !strings.HasPrefix(l, "ovp-install-hub: ") { // the test hook's notice on stderr
			printed = append(printed, l)
		}
	}
	if got, want := strings.Join(printed, "\n"), filepath.Join(dir, "open"); got != want {
		t.Fatalf("foreign_dirs printed %q, want only %q", got, want)
	}
}

// On an upgrade the previous $PREFIX/agents is renamed into the root-owned
// stage. The tree still belongs to the ovp-hub user, whose processes may
// hold a directory in it open, so root does not walk it with rm -rf (BusyBox
// rm follows a swapped-in symlink): it is emptied as ovp-hub and root only
// removes the empty directory, then the stage. Needs root and an ovp-hub user.
func TestInstallHubRemoveStageDeletesOldAgentsAsTheServiceUser(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	u, err := user.Lookup("ovp-hub")
	if err != nil {
		t.Skip("needs an ovp-hub user")
	}
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)

	setup := func(t *testing.T) (stage, old, victim string) {
		root := t.TempDir()
		victim = filepath.Join(root, "etc", "victim")
		if err := os.MkdirAll(filepath.Dir(victim), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(victim, []byte("keep"), 0o644); err != nil {
			t.Fatal(err)
		}
		stage = filepath.Join(root, ".ovp-hub-stage.abc")
		if err := os.Mkdir(stage, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(stage, "ovp-hub"), []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
		old = filepath.Join(stage, "old-agents")
		for _, rel := range []string{"ovp-agent_1.0.0_linux_amd64", "sub/.hidden"} {
			p := filepath.Join(old, rel)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte("x"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Symlink(filepath.Dir(victim), filepath.Join(old, "sub", "link")); err != nil {
			t.Fatal(err)
		}
		if err := filepath.Walk(old, func(p string, _ os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			return os.Lchown(p, uid, gid)
		}); err != nil {
			t.Fatal(err)
		}
		return stage, old, victim
	}

	t.Run("removed", func(t *testing.T) {
		stage, _, victim := setup(t)
		out, err := libCall(t, `STAGE=$1; remove_stage; printf 'STAGE=[%s]\n' "$STAGE"`, nil, stage)
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if _, err := os.Lstat(stage); !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v\n%s", stage, err, out)
		}
		if !strings.Contains(out, "STAGE=[]") {
			t.Errorf("STAGE is not cleared, so the exit trap would delete it again\n%s", out)
		}
		if _, err := os.Stat(victim); err != nil {
			t.Errorf("a file outside the stage was deleted through the symlink: %v", err)
		}
	})
	t.Run("root-owned leftover is not deleted by root", func(t *testing.T) {
		stage, old, victim := setup(t)
		pinned := filepath.Join(old, "pinned")
		if err := os.Mkdir(pinned, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(pinned, "keep"), []byte("keep"), 0o644); err != nil {
			t.Fatal(err)
		}
		out, err := libCall(t, `STAGE=$1; remove_stage; printf 'STAGE=[%s]\n' "$STAGE"`, nil, stage)
		if err != nil {
			t.Fatalf("a leftover must not fail the install: %v\n%s", err, out)
		}
		if _, err := os.Stat(filepath.Join(pinned, "keep")); err != nil {
			t.Errorf("root deleted inside the service user's old tree: %v", err)
		}
		for _, want := range []string{"could not remove everything in " + old, "pinned", "pkill -KILL -u ovp-hub", "STAGE=[]"} {
			if !strings.Contains(out, want) {
				t.Errorf("output lacks %q\n%s", want, out)
			}
		}
		if _, err := os.Lstat(filepath.Join(old, "ovp-agent_1.0.0_linux_amd64")); !os.IsNotExist(err) {
			t.Errorf("the service user's files were not removed: %v", err)
		}
		if _, err := os.Stat(victim); err != nil {
			t.Errorf("a file outside the stage was deleted through the symlink: %v", err)
		}
	})
	t.Run("old agents as a symlink", func(t *testing.T) {
		stage, old, victim := setup(t)
		if err := os.RemoveAll(old); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Dir(victim), old); err != nil {
			t.Fatal(err)
		}
		if out, err := libCall(t, `STAGE=$1; remove_stage`, nil, stage); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if _, err := os.Lstat(stage); !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v", stage, err)
		}
		if _, err := os.Stat(victim); err != nil {
			t.Errorf("the symlink was followed: %v", err)
		}
	})
	t.Run("su not found", func(t *testing.T) {
		stage, old, _ := setup(t)
		out, err := libCall(t, `command() { return 1; }; STAGE=$1; remove_stage`, nil, stage)
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if want := "could not remove everything in " + old + " (su not found)"; !strings.Contains(out, want) {
			t.Errorf("output lacks %q\n%s", want, out)
		}
	})
	t.Run("no stage", func(t *testing.T) {
		if out, err := libCall(t, `STAGE=''; remove_stage`, nil); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	})
}

// Root never runs rm -rf on the stage while the old agents tree may still
// be in it: the install and the exit trap both go through remove_stage.
func TestInstallHubStageIsRemovedThroughRemoveStage(t *testing.T) {
	s := active(read(t, "install-hub.sh"))
	fn := func(name string) string {
		i := strings.Index(s, name+"() {")
		if i < 0 {
			t.Fatalf("install-hub.sh has no %s function", name)
		}
		body := s[i:]
		end := strings.Index(body, "\n}\n")
		if end < 0 {
			t.Fatalf("install-hub.sh: the %s function has no closing brace on its own line", name)
		}
		return body[:end]
	}
	body := fn("remove_stage")
	if n := strings.Count(s, `rm -rf "$STAGE"`); n != 1 || !strings.Contains(body, `rm -rf "$STAGE"`) {
		t.Errorf(`rm -rf "$STAGE" appears %d times; want it once, inside remove_stage after old-agents is gone`, n)
	}
	if !strings.Contains(fn("cleanup"), "remove_stage") {
		t.Error("the exit trap does not remove the stage through remove_stage")
	}
}
