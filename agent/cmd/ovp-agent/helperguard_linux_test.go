//go:build linux

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// guardScript returns the shell script of the helper unit's ExecStartPre=,
// with systemd's $$ and %% escapes undone and /opt/ovp-agent moved to dir.
func guardScript(t *testing.T, dir string) string {
	t.Helper()
	for _, line := range strings.Split(helperServiceUnit("/var/lib/ovp-agent"), "\n") {
		if v, ok := strings.CutPrefix(line, "ExecStartPre=/bin/sh -c '"); ok {
			v = strings.TrimSuffix(v, "'")
			v = strings.NewReplacer("$$", "$", "%%", "%").Replace(v)
			return strings.ReplaceAll(v, ownedBinDir, dir)
		}
	}
	t.Fatal("the helper unit has no ExecStartPre=/bin/sh -c '...'")
	return ""
}

// The root oneshot must not run a binary that the service user may have
// replaced, whatever that binary says about itself: a fixed system tool
// checks the directory and the file before ExecStart (fix round 1).
func TestHelperUnitGuardRefusesForeignBinary(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root: the guard requires uid 0")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip(err)
	}
	cases := []struct {
		name   string
		mod    func(dir, file string)
		ok     bool
		reason bool // the guard names the reason
	}{
		{"root-owned 0755", func(dir, file string) {}, true, false},
		{"directory owned by the service user", func(dir, file string) { os.Chown(dir, 990, 990) }, false, true},
		{"binary owned by the service user", func(dir, file string) { os.Chown(file, 990, 990) }, false, true},
		{"group-writable directory", func(dir, file string) { os.Chmod(dir, 0o775) }, false, true},
		{"world-writable binary", func(dir, file string) { os.Chmod(file, 0o757) }, false, true},
		{"group-writable binary", func(dir, file string) { os.Chmod(file, 0o775) }, false, true},
		{"binary is a symlink", func(dir, file string) {
			os.Remove(file)
			os.Symlink("/bin/true", file)
		}, false, true},
		{"binary missing", func(dir, file string) { os.Remove(file) }, false, false},
		{"binary is a directory", func(dir, file string) {
			os.Remove(file)
			os.Mkdir(file, 0o755)
		}, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			base := t.TempDir()
			os.Chmod(base, 0o755)
			dir := filepath.Join(base, "opt-ovp-agent")
			file := filepath.Join(dir, "ovp-agent")
			if err := os.Mkdir(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte("#!/bin/sh\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			os.Chmod(dir, 0o755)
			c.mod(dir, file)
			out, err := exec.Command(sh, "-c", guardScript(t, dir)).CombinedOutput()
			if (err == nil) != c.ok {
				t.Errorf("guard: err = %v, want ok = %v\n%s", err, c.ok, out)
			}
			if c.reason && !strings.Contains(string(out), "refusing to run the upgrade helper") {
				t.Errorf("no reason given: %q", out)
			}
		})
	}
}
