package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// installEnv gives install a config file with a hub and a clean environment,
// and replaces the platform hooks. It returns the config file path.
func installEnv(t *testing.T, install func(*config.Config, string, bool) (string, error), uninstall func() (string, error)) string {
	t.Helper()
	for _, k := range []string{"OVP_HUB", "OVP_TOKEN", "OVP_TOKEN_FILE", "OVP_ENROLL_TOKEN", "OVP_NAME", "OVP_LOG_LEVEL", "OVP_PROBE_ALLOW"} {
		t.Setenv(k, "")
	}
	dir := t.TempDir()
	t.Setenv("OVP_STATE_DIR", dir)
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("hub: https://mon.example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	origInstall, origUninstall, origCheck := installService, uninstallService, checkPrivileges
	installService, uninstallService, checkPrivileges = install, uninstall, nil
	t.Cleanup(func() { installService, uninstallService, checkPrivileges = origInstall, origUninstall, origCheck })
	return path
}

func TestInstallPassesConfigAndExecutable(t *testing.T) {
	out, errOut := capture(t)
	var gotCfg *config.Config
	var gotExe string
	var gotForce bool
	path := installEnv(t, func(c *config.Config, exe string, force bool) (string, error) {
		gotCfg, gotExe, gotForce = c, exe, force
		return "service installed", nil
	}, nil)

	code := dispatch([]string{"install", "--config", path, "--enroll-token", "ovp_enr_x", "--name", "web 1"})
	if code != 0 {
		t.Fatalf("exit code %d, stderr: %s", code, errOut)
	}
	if gotCfg == nil || gotCfg.Hub != "https://mon.example.com" || gotCfg.EnrollToken != "ovp_enr_x" ||
		gotCfg.Name != "web 1" || gotCfg.Path != path {
		t.Errorf("config handed to the platform hook = %+v", gotCfg)
	}
	if !filepath.IsAbs(gotExe) {
		t.Errorf("executable path %q is not absolute", gotExe)
	}
	if gotForce {
		t.Error("force handed to the platform hook without --force")
	}
	if !strings.Contains(out.String(), "service installed") {
		t.Errorf("stdout = %q", out)
	}
	// The hook gets --force too: it checks the file it copies again.
	if code := dispatch([]string{"install", "--config", path, "--enroll-token", "ovp_enr_x", "--force"}); code != 0 || !gotForce {
		t.Errorf("install --force: exit code %d, force %v; stderr: %s", code, gotForce, errOut)
	}
}

func TestInstallNeedsCredentials(t *testing.T) {
	_, errOut := capture(t)
	called := false
	path := installEnv(t, func(*config.Config, string, bool) (string, error) {
		called = true
		return "", nil
	}, nil)
	if code := dispatch([]string{"install", "--config", path}); code != 2 {
		t.Errorf("exit code %d, want 2", code)
	}
	if called {
		t.Error("the service must not be installed without credentials")
	}
	if !strings.Contains(errOut.String(), "OVP_ENROLL_TOKEN") {
		t.Errorf("stderr = %q", errOut)
	}
}

func TestInstallReportsFailure(t *testing.T) {
	_, errOut := capture(t)
	path := installEnv(t, func(*config.Config, string, bool) (string, error) {
		return "", errors.New("installing a service needs root")
	}, nil)
	if code := dispatch([]string{"install", "--config", path, "--token", "ovp_dev_x"}); code != 1 {
		t.Errorf("exit code %d, want 1", code)
	}
	if !strings.Contains(errOut.String(), "needs root") {
		t.Errorf("stderr = %q", errOut)
	}
}

func TestInstallOnUnsupportedPlatform(t *testing.T) {
	_, errOut := capture(t)
	path := installEnv(t, nil, nil)
	if code := dispatch([]string{"install", "--config", path, "--token", "ovp_dev_x"}); code != 1 {
		t.Errorf("exit code %d, want 1", code)
	}
	if code := dispatch([]string{"uninstall"}); code != 1 {
		t.Errorf("uninstall: exit code %d, want 1", code)
	}
	if !strings.Contains(errOut.String(), "not supported") {
		t.Errorf("stderr = %q", errOut)
	}
}

func TestUninstall(t *testing.T) {
	out, errOut := capture(t)
	calls := 0
	installEnv(t, nil, func() (string, error) {
		calls++
		return "service removed", nil
	})
	if code := dispatch([]string{"uninstall"}); code != 0 || calls != 1 {
		t.Errorf("exit code %d after %d calls; stderr: %s", code, calls, errOut)
	}
	if !strings.Contains(out.String(), "service removed") {
		t.Errorf("stdout = %q", out)
	}
	if code := dispatch([]string{"uninstall", "extra"}); code != 2 || calls != 1 {
		t.Errorf("uninstall with arguments: exit code %d, calls %d; want 2 and no further call", code, calls)
	}
}

// A user without root hears that first, not about missing credentials.
func TestInstallChecksPrivilegesFirst(t *testing.T) {
	_, errOut := capture(t)
	called := false
	path := installEnv(t, func(*config.Config, string, bool) (string, error) {
		called = true
		return "", nil
	}, func() (string, error) {
		called = true
		return "", nil
	})
	checkPrivileges = func(string, privCheck) (string, error) {
		return "", errors.New("managing the service needs root; run the command again with sudo")
	}
	if code := dispatch([]string{"install", "--config", path}); code != 1 {
		t.Errorf("install: exit code %d, want 1", code)
	}
	if code := dispatch([]string{"uninstall"}); code != 1 {
		t.Errorf("uninstall: exit code %d, want 1", code)
	}
	if called {
		t.Error("a platform hook ran although the privilege check failed")
	}
	if !strings.Contains(errOut.String(), "needs root") || strings.Contains(errOut.String(), "no credentials") {
		t.Errorf("stderr = %q", errOut)
	}
}

func TestInstallPrintsPrivilegeWarning(t *testing.T) {
	out, errOut := capture(t)
	path := installEnv(t, func(*config.Config, string, bool) (string, error) {
		return "service installed", nil
	}, func() (string, error) {
		return "service removed", nil
	})
	var checked []string
	var checks []privCheck
	checkPrivileges = func(exe string, c privCheck) (string, error) {
		checked = append(checked, exe)
		checks = append(checks, c)
		return "warning: --force: binary not owned by root", nil
	}
	if code := dispatch([]string{"install", "--config", path, "--token", "ovp_dev_x", "--force"}); code != 0 {
		t.Errorf("install: exit code %d, stderr: %s", code, errOut)
	}
	if code := dispatch([]string{"uninstall", "--force"}); code != 0 {
		t.Errorf("uninstall: exit code %d, stderr: %s", code, errOut)
	}
	if len(checked) != 2 || !filepath.IsAbs(checked[0]) || !filepath.IsAbs(checked[1]) {
		t.Errorf("checked executables = %q, want two absolute paths", checked)
	}
	want := []privCheck{{cmd: "install", needAdmin: true, force: true}, {cmd: "uninstall", needAdmin: true, force: true}}
	if !slices.Equal(checks, want) {
		t.Errorf("checks = %+v, want %+v", checks, want)
	}
	if strings.Count(errOut.String(), "warning: --force: binary not owned by root") != 2 {
		t.Errorf("stderr = %q, want the warning from install and uninstall", errOut)
	}
	if !strings.Contains(out.String(), "service installed") || !strings.Contains(out.String(), "service removed") {
		t.Errorf("stdout = %q", out)
	}
}

// Without --force the check is asked to refuse, and its refusal stops the
// command before the platform hook runs.
func TestInstallRefusedWithoutForce(t *testing.T) {
	_, errOut := capture(t)
	called := false
	path := installEnv(t, func(*config.Config, string, bool) (string, error) {
		called = true
		return "", nil
	}, func() (string, error) {
		called = true
		return "", nil
	})
	var checks []privCheck
	checkPrivileges = func(_ string, c privCheck) (string, error) {
		checks = append(checks, c)
		if !c.force {
			return "", errors.New("refusing to run the binary as root")
		}
		return "", nil
	}
	if code := dispatch([]string{"install", "--config", path, "--token", "ovp_dev_x"}); code != 1 {
		t.Errorf("install: exit code %d, want 1", code)
	}
	if code := dispatch([]string{"uninstall"}); code != 1 {
		t.Errorf("uninstall: exit code %d, want 1", code)
	}
	if called {
		t.Error("a platform hook ran although the executable was refused")
	}
	want := []privCheck{{cmd: "install", needAdmin: true}, {cmd: "uninstall", needAdmin: true}}
	if !slices.Equal(checks, want) {
		t.Errorf("checks = %+v, want %+v", checks, want)
	}
	if strings.Count(errOut.String(), "refusing to run") != 2 {
		t.Errorf("stderr = %q", errOut)
	}
}

func TestUninstallFlags(t *testing.T) {
	_, errOut := capture(t)
	calls := 0
	installEnv(t, nil, func() (string, error) {
		calls++
		return "service removed", nil
	})
	for _, args := range [][]string{{"--force"}, {"-force"}, {"--force=true"}} {
		if code := dispatch(append([]string{"uninstall"}, args...)); code != 0 {
			t.Errorf("uninstall %v: exit code %d, stderr: %s", args, code, errOut)
		}
	}
	for _, args := range [][]string{{"--frobnicate"}, {"--force", "extra"}, {"--force=maybe"}} {
		if code := dispatch(append([]string{"uninstall"}, args...)); code != 2 {
			t.Errorf("uninstall %v: exit code %d, want 2", args, code)
		}
	}
	if calls != 3 {
		t.Errorf("%d calls, want 3", calls)
	}
}

// --force is taken out of the arguments of install, which go on to the
// configuration parser; a value that happens to read "--force" stays a value.
func TestTakeForce(t *testing.T) {
	for _, c := range []struct {
		args, rest []string
		force, ok  bool
	}{
		{nil, nil, false, true},
		{[]string{"--hub", "h"}, []string{"--hub", "h"}, false, true},
		{[]string{"--force", "--hub", "h"}, []string{"--hub", "h"}, true, true},
		{[]string{"--hub", "h", "-force"}, []string{"--hub", "h"}, true, true},
		{[]string{"--force=false", "--hub", "h"}, []string{"--hub", "h"}, false, true},
		{[]string{"--force=1"}, []string{}, true, true},
		{[]string{"--force=maybe"}, nil, false, false},
		{[]string{"--name", "--force"}, []string{"--name", "--force"}, false, true},
		{[]string{"--name=x", "--force"}, []string{"--name=x"}, true, true},
		{[]string{"--update-check", "--force"}, []string{"--update-check"}, true, true},
		{[]string{"--", "--force"}, []string{"--", "--force"}, false, true},
		// Like the flag package, only one or two dashes make a flag; the
		// configuration parser then rejects "---force".
		{[]string{"---force"}, []string{"---force"}, false, true},
		{[]string{"---force", "--hub", "h"}, []string{"---force", "--hub", "h"}, false, true},
		{[]string{"--update-check=false", "--force"}, []string{"--update-check=false"}, true, true},
	} {
		rest, force, err := takeForce(c.args)
		if (err == nil) != c.ok || err == nil && (force != c.force || !slices.Equal(rest, c.rest)) {
			t.Errorf("takeForce(%q) = %q, %v, %v; want %q, %v, ok %v", c.args, rest, force, err, c.rest, c.force, c.ok)
		}
	}
}

// Every configuration flag that takes no value is known to takeForce, so the
// argument after it is not taken for its value.
func TestTakeForceKnowsTheValuelessFlags(t *testing.T) {
	names := config.BoolFlags()
	if !slices.Contains(names, "update-check") {
		t.Errorf("config.BoolFlags() = %q, want update-check among them", names)
	}
	for _, name := range append(names, "help", "h") {
		rest, force, err := takeForce([]string{"--" + name, "--force"})
		if err != nil || !force || !slices.Equal(rest, []string{"--" + name}) {
			t.Errorf("takeForce(--%s --force) = %q, %v, %v; want --force taken", name, rest, force, err)
		}
	}
}

func TestInstallRejectsThreeDashForce(t *testing.T) {
	_, errOut := capture(t)
	called := false
	path := installEnv(t, func(*config.Config, string, bool) (string, error) {
		called = true
		return "", nil
	}, nil)
	if code := dispatch([]string{"install", "--config", path, "--token", "ovp_dev_x", "---force"}); code != 2 || called {
		t.Errorf("install ---force: exit code %d, hook called %v; want 2 and no call", code, called)
	}
	if !strings.Contains(errOut.String(), "---force") {
		t.Errorf("stderr = %q", errOut)
	}
}

// diagnose is checked like the commands that manage the service, without
// needing root: run as root, it refuses a binary another account may have
// modified unless --force is given.
func TestDiagnoseChecksPrivileges(t *testing.T) {
	_, errOut := capture(t)
	installEnv(t, nil, nil)
	ran := 0
	orig := diagnoseRun
	diagnoseRun = func(context.Context, io.Writer, *config.Config, clock.Clock) int {
		ran++
		return 0
	}
	t.Cleanup(func() { diagnoseRun = orig })
	var checks []privCheck
	checkPrivileges = func(_ string, c privCheck) (string, error) {
		checks = append(checks, c)
		if !c.force {
			return "", errors.New("refusing to run the binary as root")
		}
		return "warning: --force", nil
	}
	if code := dispatch([]string{"diagnose"}); code != 1 || ran != 0 {
		t.Errorf("diagnose: exit code %d, ran %d; want 1 and no run", code, ran)
	}
	if code := dispatch([]string{"diagnose", "--force"}); code != 0 || ran != 1 {
		t.Errorf("diagnose --force: exit code %d, ran %d; stderr: %s", code, ran, errOut)
	}
	want := []privCheck{{cmd: "diagnose"}, {cmd: "diagnose", force: true}}
	if !slices.Equal(checks, want) {
		t.Errorf("checks = %+v, want %+v", checks, want)
	}
	if !strings.Contains(errOut.String(), "refusing to run") || !strings.Contains(errOut.String(), "warning: --force") {
		t.Errorf("stderr = %q", errOut)
	}
}

// --enable-docker and --enable-smart are install-only switches. They are
// stored in the configuration file, so an install without them keeps the
// previous choice; --enable-x=false turns a grant off again.
func TestInstallPrivilegeFlags(t *testing.T) {
	_, errOut := capture(t)
	var got *config.Config
	var gotForce bool
	path := installEnv(t, func(c *config.Config, _ string, force bool) (string, error) {
		got, gotForce = c, force
		return "ok", nil
	}, nil)
	run := func(args ...string) {
		t.Helper()
		got = nil
		if code := dispatch(append([]string{"install", "--config", path, "--token", "ovp_dev_x"}, args...)); code != 0 || got == nil {
			t.Fatalf("install %q: exit code %d, stderr: %s", args, code, errOut)
		}
	}
	run()
	if got.EnableDocker || got.EnableSmart {
		t.Errorf("privileges granted without the flags: %+v", got)
	}
	run("--enable-docker", "--force", "--enable-smart")
	if !got.EnableDocker || !got.EnableSmart || !gotForce {
		t.Errorf("flags lost: docker %v smart %v force %v", got.EnableDocker, got.EnableSmart, gotForce)
	}
	// What a re-install reads back from the file it wrote.
	if err := os.WriteFile(path, []byte("hub: https://mon.example.com\nenable_docker: true\nenable_smart: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run()
	if !got.EnableDocker || !got.EnableSmart {
		t.Errorf("a re-install without the flags dropped the stored choice: %+v", got)
	}
	run("--enable-smart=false")
	if !got.EnableDocker || got.EnableSmart {
		t.Errorf("--enable-smart=false: docker %v smart %v", got.EnableDocker, got.EnableSmart)
	}
	// --enable-journal (P5-a) follows the same pattern and touches nothing else.
	if got.EnableJournal {
		t.Errorf("journal granted without the flag: %+v", got)
	}
	run("--enable-journal")
	if !got.EnableJournal || got.SystemLogs {
		t.Errorf("--enable-journal: %+v", got)
	}
	if err := os.WriteFile(path, []byte("hub: https://mon.example.com\nenable_journal: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run()
	if !got.EnableJournal {
		t.Errorf("a re-install without the flag dropped the stored journal choice: %+v", got)
	}
	run("--enable-journal=false")
	if got.EnableJournal {
		t.Errorf("--enable-journal=false kept the grant: %+v", got)
	}
	for _, bad := range [][]string{{"--enable-docker=maybe"}, {"--enable-journal=maybe"}} {
		if code := dispatch(append([]string{"install", "--config", path, "--token", "ovp_dev_x"}, bad...)); code != 2 {
			t.Errorf("install %q: exit code %d, want 2", bad, code)
		}
	}
	// They belong to install only.
	if code := dispatch([]string{"diagnose", "--config", path, "--enable-docker"}); code != 2 {
		t.Errorf("diagnose --enable-docker: exit code %d, want 2", code)
	}
	if code := dispatch([]string{"diagnose", "--config", path, "--enable-journal"}); code != 2 {
		t.Errorf("diagnose --enable-journal: exit code %d, want 2", code)
	}
}

func TestInstallHelpListsInstallFlags(t *testing.T) {
	out, _ := capture(t)
	if code := dispatch([]string{"install", "--help"}); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	for _, want := range []string{"-enable-docker", "-enable-smart", "-enable-journal", "systemd-journal", "--disable-journal", "root-equivalent", "-force", "-hub"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("install --help lacks %q:\n%s", want, out)
		}
	}
}

func TestTakeBool(t *testing.T) {
	for _, c := range []struct {
		args, rest []string
		value, set bool
		ok         bool
	}{
		{[]string{"--enable-docker", "--hub", "h"}, []string{"--hub", "h"}, true, true, true},
		{[]string{"--enable-docker=false"}, nil, false, true, true},
		{[]string{"--hub", "h"}, []string{"--hub", "h"}, false, false, true},
		{[]string{"--name", "--enable-docker"}, []string{"--name", "--enable-docker"}, false, false, true},
		{[]string{"--enable-smart", "--enable-docker"}, []string{"--enable-smart"}, true, true, true},
		{[]string{"--enable-docker=x"}, nil, false, false, false},
	} {
		rest, value, set, err := takeBool(c.args, "enable-docker")
		if (err == nil) != c.ok || err == nil && (value != c.value || set != c.set || !slices.Equal(rest, c.rest)) {
			t.Errorf("takeBool(%q) = %q, %v, %v, %v; want %q, %v, %v, ok %v", c.args, rest, value, set, err, c.rest, c.value, c.set, c.ok)
		}
	}
}

// usePackageMarker makes config.InstallType report "package" through the
// marker file the OpenWrt package installs (p3-01 preflight B6).
func usePackageMarker(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the marker is only read outside Windows")
	}
	t.Setenv("OVP_INSTALL_TYPE", "")
	marker := filepath.Join(t.TempDir(), "install-type")
	if err := os.WriteFile(marker, []byte("package\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	orig := config.PackageMarker
	config.PackageMarker = marker
	t.Cleanup(func() { config.PackageMarker = orig })
}

// A package-owned agent must not install a second service or delete the
// package's binary: the package manager owns both.
func TestInstallAndUninstallRefusedForPackage(t *testing.T) {
	_, errOut := capture(t)
	calls := 0
	path := installEnv(t, func(*config.Config, string, bool) (string, error) {
		calls++
		return "", nil
	}, func() (string, error) {
		calls++
		return "", nil
	})
	usePackageMarker(t)
	if code := dispatch([]string{"install", "--config", path, "--token", "ovp_dev_x"}); code != 1 {
		t.Errorf("install: exit code %d, want 1", code)
	}
	if code := dispatch([]string{"uninstall"}); code != 1 {
		t.Errorf("uninstall: exit code %d, want 1", code)
	}
	if calls != 0 {
		t.Errorf("%d platform hook calls, want none", calls)
	}
	if n := strings.Count(errOut.String(), "installed by a package manager"); n != 2 {
		t.Errorf("stderr says %q %d times, want 2: %q", "installed by a package manager", n, errOut)
	}
	// The procd instance's environment says the same.
	config.PackageMarker = filepath.Join(t.TempDir(), "absent")
	t.Setenv("OVP_INSTALL_TYPE", "package")
	if code := dispatch([]string{"uninstall"}); code != 1 || calls != 0 {
		t.Errorf("OVP_INSTALL_TYPE=package: exit code %d, %d calls", code, calls)
	}
}
