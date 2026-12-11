package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/shellquote"
)

const installedHub = "/opt/ovp-hub/ovp-hub"

// fakeRoot is a root-run host where every path is root:root 0755 unless
// infos says otherwise (keys are slash-separated).
func fakeRoot(goos string, infos map[string]pathInfo) *rootCheck {
	return &rootCheck{euid: 0, goos: goos, inspect: func(p string) (pathInfo, error) {
		if info, ok := infos[filepath.ToSlash(p)]; ok {
			return info, nil
		}
		return pathInfo{mode: 0o755}, nil
	}, has: func(name string) bool { return name == "sudo" }}
}

// Root runs only a binary that root owns and only root can write, in a
// directory of the same kind; anything else is refused unless --force is
// given, and then it is a warning. Without root nothing is checked.
func TestRootCheck(t *testing.T) {
	serviceOwned := map[string]pathInfo{"/opt/ovp-hub": {uid: 998, gid: 998, mode: 0o755}, installedHub: {uid: 998, gid: 998, mode: 0o755}}

	if w, err := fakeRoot("linux", nil).check(installedHub, "update", nil, false); w != "" || err != nil {
		t.Errorf("root-owned binary: warning %q, err %v; want neither", w, err)
	}
	notRoot := fakeRoot("linux", serviceOwned)
	notRoot.euid = 998
	if w, err := notRoot.check(installedHub, "update", nil, false); w != "" || err != nil {
		t.Errorf("not root: warning %q, err %v; want no check", w, err)
	}

	for name, infos := range map[string]map[string]pathInfo{
		"binary owned by the service user":    {installedHub: {uid: 998, mode: 0o755}},
		"directory owned by the service user": {"/opt/ovp-hub": {uid: 998, mode: 0o755}},
		"group-writable binary":               {installedHub: {mode: 0o775}},
		"world-writable directory":            {"/opt/ovp-hub": {mode: 0o777}},
	} {
		_, err := fakeRoot("linux", infos).check(installedHub, "user", []string{"reset-password", "root"}, false)
		if err == nil || !strings.Contains(err.Error(), "refusing to run "+installedHub+" as root") ||
			!strings.Contains(err.Error(), `"sudo -u ovp-hub /opt/ovp-hub/ovp-hub user reset-password root"`) ||
			!strings.Contains(err.Error(), "--force") {
			t.Errorf("%s: err %v; want a refusal with the advice and --force", name, err)
		}
		w, err := fakeRoot("linux", infos).check(installedHub, "user", nil, true)
		if err != nil || !strings.HasPrefix(w, "warning: --force: running "+installedHub+" as root although") {
			t.Errorf("%s with --force: warning %q, err %v", name, w, err)
		}
	}

	_, err := fakeRoot("linux", serviceOwned).check(installedHub, "update", nil, false)
	if err == nil || !strings.Contains(err.Error(), `"sudo -u ovp-hub /opt/ovp-hub/ovp-hub update", then restart the service`) {
		t.Errorf("update: err %v; want the service-user advice with a restart", err)
	}
	_, err = fakeRoot("linux", map[string]pathInfo{"/home/me/ovp-hub": {uid: 1000, mode: 0o755}}).check("/home/me/ovp-hub", "doctor", nil, false)
	if err == nil || strings.Contains(err.Error(), "sudo -u") || !strings.Contains(err.Error(), "as the account that owns the file") {
		t.Errorf("a binary outside /opt/ovp-hub: err %v; want the owner advice", err)
	}

	failing := fakeRoot("linux", nil)
	failing.inspect = func(string) (pathInfo, error) { return pathInfo{}, errors.New("permission denied") }
	if _, err := failing.check(installedHub, "backup", nil, false); err == nil || !strings.Contains(err.Error(), "cannot be checked") {
		t.Errorf("uninspectable binary: err %v; want a refusal", err)
	}

	// On macOS the admin group may write a directory such as /usr/local/bin.
	adminDir := map[string]pathInfo{"/usr/local/bin": {gid: macAdminGID, mode: 0o775}}
	if _, err := fakeRoot("darwin", adminDir).check("/usr/local/bin/ovp-hub", "doctor", nil, false); err != nil {
		t.Errorf("macOS admin-writable directory: %v; want it accepted", err)
	}
	if _, err := fakeRoot("linux", adminDir).check("/usr/local/bin/ovp-hub", "doctor", nil, false); err == nil {
		t.Error("a group-writable directory on Linux was accepted")
	}
}

// The advice names the installed binary by its full path (sudo's
// secure_path may leave out /usr/local/bin), quotes the arguments for the
// shell, and falls back to su, then doas, where there is no sudo: doas
// usually has no rule that lets root use it, while root may always su.
func TestRootAdviceCommandLine(t *testing.T) {
	serviceOwned := map[string]pathInfo{installedHub: {uid: 998, mode: 0o755}}
	args := []string{"--data-dir", "/srv/ovp hub", "reset-password", "it's"}
	const line = `/opt/ovp-hub/ovp-hub user --data-dir '/srv/ovp hub' reset-password 'it'\''s'`
	for _, c := range []struct {
		tools []string
		want  string
	}{
		{[]string{"sudo", "doas"}, `"sudo -u ovp-hub ` + line + `"`},
		{[]string{"su", "doas"}, `"su -s /bin/sh ovp-hub -c ` + shellquote.Quote(line) + `"`},
		{[]string{"doas"}, `"doas -u ovp-hub ` + line + `"`},
		// su runs the line through sh -c, so the line is quoted once more.
		{nil, `"su -s /bin/sh ovp-hub -c ` + shellquote.Quote(line) + `"`},
	} {
		rc := fakeRoot("linux", serviceOwned)
		rc.has = func(name string) bool { return slices.Contains(c.tools, name) }
		_, err := rc.check(installedHub, "user", args, false)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("tools %q: err %v; want the advice %s", c.tools, err, c.want)
		}
	}
	rc := fakeRoot("linux", serviceOwned)
	rc.has = func(string) bool { return false }
	if _, err := rc.check(installedHub, "update", nil, false); err == nil ||
		!strings.Contains(err.Error(), `"su -s /bin/sh ovp-hub -c '/opt/ovp-hub/ovp-hub update'", then restart the service ("systemctl restart ovp-hub")`) {
		t.Errorf("update without sudo: err %v", err)
	}
}

// --force is taken out of the arguments, which go on to the command; a value
// that happens to read "--force" stays a value.
func TestTakeForce(t *testing.T) {
	for _, c := range []struct {
		args, rest    []string
		update        bool
		force, wantOK bool
	}{
		{nil, []string{}, false, false, true},
		{[]string{"--data-dir", "d", "doctor"}, []string{"--data-dir", "d", "doctor"}, false, false, true},
		{[]string{"--force", "reset-password", "root"}, []string{"reset-password", "root"}, false, true, true},
		{[]string{"reset-password", "root", "-force"}, []string{"reset-password", "root"}, false, true, true},
		{[]string{"--force=false", "f.db"}, []string{"f.db"}, false, false, true},
		{[]string{"--force=maybe"}, nil, false, false, false},
		{[]string{"--data-dir", "--force"}, []string{"--data-dir", "--force"}, false, false, true},
		{[]string{"--check", "--force"}, []string{"--check", "--force"}, false, false, true},
		{[]string{"--check", "--force"}, []string{"--check"}, true, true, true},
		{[]string{"--", "--force"}, []string{"--", "--force"}, false, false, true},
		{[]string{"---force"}, []string{"---force"}, false, false, true},
	} {
		rest, force, err := takeForce(c.args, c.update)
		if (err == nil) != c.wantOK || err == nil && (force != c.force || !slices.Equal(rest, c.rest)) {
			t.Errorf("takeForce(%q, %v) = %q, %v, %v; want %q, %v, ok %v", c.args, c.update, rest, force, err, c.rest, c.force, c.wantOK)
		}
	}
}

// update, user, backup and doctor run the check when run as root: a refusal
// stops them before they touch anything, and --force lets them go on with a
// warning. serve and version are not checked.
func TestRootRunCommandsAreChecked(t *testing.T) {
	old := hostRootCheck
	t.Cleanup(func() { hostRootCheck = old })
	// Whatever the test binary's path, it counts as writable by others.
	hostRootCheck = func() *rootCheck {
		rc := fakeRoot("linux", nil)
		rc.inspect = func(string) (pathInfo, error) { return pathInfo{uid: 998, mode: 0o755}, nil }
		return rc
	}

	dir := t.TempDir()
	for _, args := range [][]string{
		{"update", "--check"},
		{"user", "--data-dir", dir, "reset-password", "root"},
		{"backup", "--data-dir", dir, filepath.Join(dir, "b.db")},
		{"doctor", "--data-dir", dir},
	} {
		code, _, errOut := runCmd(t, args...)
		if code != 1 || !strings.Contains(errOut, "refusing to run") {
			t.Errorf("%v as root: exit %d, stderr %q; want the refusal", args, code, errOut)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("a refused command wrote to the data directory: %v", entries)
	}

	code, _, errOut := runCmd(t, "user", "--data-dir", dir, "--force", "reset-password", "root")
	if !strings.Contains(errOut, "warning: --force: running") || strings.Contains(errOut, "refusing") {
		t.Errorf("user --force: stderr %q; want the warning", errOut)
	}
	if code != 1 || !strings.Contains(errOut, "no database") {
		t.Errorf("user --force: exit %d, stderr %q; want the command itself to run", code, errOut)
	}

	if code, out, errOut := runCmd(t, "version"); code != 0 || errOut != "" || out == "" {
		t.Errorf("version as root: exit %d, stderr %q", code, errOut)
	}
}
