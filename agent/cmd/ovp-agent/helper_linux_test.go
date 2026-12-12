//go:build linux

package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/agent/upgradehelper"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

func helperTestDeps(t *testing.T, s *system, ran **upgradehelper.Helper) helperDeps {
	t.Helper()
	return helperDeps{
		sys:        s,
		executable: func() (string, error) { return ownedBinPath, nil },
		lookupUID:  func(name string) (int, error) { return 990, nil },
		run: func(h *upgradehelper.Helper) error {
			*ran = h
			return nil
		},
	}
}

func TestUpgradeHelperNeedsRoot(t *testing.T) {
	_, errOut := capture(t)
	s, _ := fakeSystem(t, "linux", nil, "run/systemd/system")
	s.euid = 1000 // injected: tests often run as root in containers
	var ran *upgradehelper.Helper
	if code := upgradeHelper(helperTestDeps(t, s, &ran), []string{"--spool", "/var/lib/ovp-agent/upgrade"}); code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
	if !strings.Contains(errOut.String(), "upgrade-helper must run as root (it is started by ovp-agent-upgrade.service)") {
		t.Errorf("stderr = %q", errOut)
	}
	if ran != nil {
		t.Error("the helper ran without root")
	}
}

// The helper runs only from a binary that root owns, and there is no --force.
func TestUpgradeHelperRefusesForeignBinary(t *testing.T) {
	for _, args := range [][]string{
		{"--spool", "/var/lib/ovp-agent/upgrade"},
		{"--spool", "/var/lib/ovp-agent/upgrade", "--force"},
	} {
		_, errOut := capture(t)
		s, rec := fakeSystem(t, "linux", nil, "run/systemd/system")
		rec.infos = map[string]pathInfo{s.path(ownedBinPath): {uid: 990, gid: 990, mode: 0o755}}
		var ran *upgradehelper.Helper
		code := upgradeHelper(helperTestDeps(t, s, &ran), args)
		if ran != nil {
			t.Errorf("%q: the helper ran from a binary root does not own", args)
		}
		if len(args) == 2 && (code != 3 || !strings.Contains(errOut.String(), "owned by uid 990") || !strings.Contains(errOut.String(), "install.sh")) {
			t.Errorf("exit %d, stderr %q; want 3 and the reason", code, errOut)
		}
		if len(args) == 3 && code != 2 {
			t.Errorf("--force: exit %d, want 2 (no such flag)", code)
		}
	}
	// The directory counts as much as the file.
	_, _ = capture(t)
	s, rec := fakeSystem(t, "linux", nil, "run/systemd/system")
	rec.infos = map[string]pathInfo{s.path(ownedBinDir): {uid: 990, gid: 990, mode: 0o755}}
	var ran *upgradehelper.Helper
	if code := upgradeHelper(helperTestDeps(t, s, &ran), []string{"--spool", "/var/lib/ovp-agent/upgrade"}); code != 3 || ran != nil {
		t.Errorf("service-owned /opt/ovp-agent: exit %d, ran %v", code, ran != nil)
	}
}

func TestUpgradeHelperRunsWithTheRealParts(t *testing.T) {
	_, _ = capture(t)
	s, _ := fakeSystem(t, "linux", nil, "run/systemd/system")
	var ran *upgradehelper.Helper
	if code := upgradeHelper(helperTestDeps(t, s, &ran), []string{"--spool", "/var/lib/ovp-agent/upgrade"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if ran == nil || ran.Spool != "/var/lib/ovp-agent/upgrade" || ran.Owner != 990 || ran.Current != meta.Version ||
		ran.GOOS != "linux" || ran.Arch == "" || ran.Replace == nil || ran.Confirm == nil || ran.Rollback == nil || ran.Pending == nil {
		t.Errorf("helper = %+v", ran)
	}

	// An unusable spool is exit 1.
	deps := helperTestDeps(t, s, &ran)
	deps.run = func(*upgradehelper.Helper) error { return errors.New("spool is a symlink") }
	if code := upgradeHelper(deps, []string{"--spool", "/var/lib/ovp-agent/upgrade"}); code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	for _, args := range [][]string{nil, {"extra"}, {"--spool"}} {
		if code := upgradeHelper(deps, args); code != 2 {
			t.Errorf("%q: exit %d, want 2", args, code)
		}
	}
}

// The subcommand is listed (as internal) on Linux.
func TestUpgradeHelperIsACommand(t *testing.T) {
	out, _ := capture(t)
	dispatch([]string{"help"})
	if !strings.Contains(out.String(), "upgrade-helper") || !strings.Contains(out.String(), "internal: run by the ovp-agent-upgrade systemd unit") {
		t.Errorf("help:\n%s", out)
	}
}
