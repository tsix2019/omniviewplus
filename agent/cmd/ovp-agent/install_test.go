package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/agent/config"
)

// installEnv gives install a config file with a hub and a clean environment,
// and replaces the platform hooks. It returns the config file path.
func installEnv(t *testing.T, install func(*config.Config, string) (string, error), uninstall func() (string, error)) string {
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
	path := installEnv(t, func(c *config.Config, exe string) (string, error) {
		gotCfg, gotExe = c, exe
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
	if !strings.Contains(out.String(), "service installed") {
		t.Errorf("stdout = %q", out)
	}
}

func TestInstallNeedsCredentials(t *testing.T) {
	_, errOut := capture(t)
	called := false
	path := installEnv(t, func(*config.Config, string) (string, error) {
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
	path := installEnv(t, func(*config.Config, string) (string, error) {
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
	path := installEnv(t, func(*config.Config, string) (string, error) {
		called = true
		return "", nil
	}, func() (string, error) {
		called = true
		return "", nil
	})
	checkPrivileges = func(string) (string, error) {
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
	path := installEnv(t, func(*config.Config, string) (string, error) {
		return "service installed", nil
	}, func() (string, error) {
		return "service removed", nil
	})
	var checked []string
	checkPrivileges = func(exe string) (string, error) {
		checked = append(checked, exe)
		return "warning: binary not owned by root", nil
	}
	if code := dispatch([]string{"install", "--config", path, "--token", "ovp_dev_x"}); code != 0 {
		t.Errorf("install: exit code %d, stderr: %s", code, errOut)
	}
	if code := dispatch([]string{"uninstall"}); code != 0 {
		t.Errorf("uninstall: exit code %d, stderr: %s", code, errOut)
	}
	if len(checked) != 2 || !filepath.IsAbs(checked[0]) || !filepath.IsAbs(checked[1]) {
		t.Errorf("checked executables = %q, want two absolute paths", checked)
	}
	if strings.Count(errOut.String(), "warning: binary not owned by root") != 2 {
		t.Errorf("stderr = %q, want the warning from install and uninstall", errOut)
	}
	if !strings.Contains(out.String(), "service installed") || !strings.Contains(out.String(), "service removed") {
		t.Errorf("stdout = %q", out)
	}
}
