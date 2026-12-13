package main

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/internal/installtype"
	"github.com/tsix2019/omniviewplus/internal/updatecmd"
)

// captureUpdate replaces updatecmd.Run and returns the options it received.
func captureUpdate(t *testing.T) *[]updatecmd.Options {
	t.Helper()
	var got []updatecmd.Options
	old := updateRun
	updateRun = func(_ context.Context, o updatecmd.Options) int {
		got = append(got, o)
		return 0
	}
	t.Cleanup(func() { updateRun = old })
	return &got
}

// With update checks disabled the command must stop before any network use.
func TestRunUpdateDisabled(t *testing.T) {
	t.Setenv("OVP_UPDATE_CHECK", "false")
	if code := runUpdate([]string{"--check"}); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
}

func TestRunUpdateRejectsUnknownFlag(t *testing.T) {
	t.Setenv("OVP_UPDATE_CHECK", "false")
	if code := runUpdate([]string{"--frobnicate"}); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
}

func TestRunUpdateRejectsPositionalArgument(t *testing.T) {
	got := captureUpdate(t)
	if code := runUpdate([]string{"--check", "now"}); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	if len(*got) != 0 {
		t.Fatal("updatecmd.Run was called despite the stray argument")
	}
}

func TestRunUpdateGitHubMirror(t *testing.T) {
	t.Setenv("OVP_UPDATE_CHECK", "")
	for _, tc := range []struct {
		env  string
		args []string
		want string
	}{
		{"", nil, ""},
		{"https://env.example/gh/", nil, "https://env.example/gh/"},
		{"", []string{"--github-mirror", "https://flag.example/gh/"}, "https://flag.example/gh/"},
		{"https://env.example/gh/", []string{"--github-mirror=https://flag.example/gh/"}, "https://flag.example/gh/"},
	} {
		t.Setenv("OVP_GITHUB_MIRROR", tc.env)
		got := captureUpdate(t)
		if code := runUpdate(tc.args); code != 0 || len(*got) != 1 {
			t.Fatalf("env %q, args %v: exit %d, %d calls", tc.env, tc.args, code, len(*got))
		}
		o := (*got)[0]
		if o.GitHub.Mirror != tc.want {
			t.Errorf("env %q, args %v: Mirror = %q, want %q", tc.env, tc.args, o.GitHub.Mirror, tc.want)
		}
		if o.Binary != "ovp-agent" || !o.Enabled || o.ExePath == "" {
			t.Errorf("env %q, args %v: options %+v", tc.env, tc.args, o)
		}
	}
}

// update replaces the binary it runs from, so run with root or administrator
// rights it is checked like install; --force is passed on.
func TestRunUpdateChecksTheExecutable(t *testing.T) {
	t.Setenv("OVP_UPDATE_CHECK", "")
	_, errOut := capture(t)
	got := captureUpdate(t)
	orig := checkPrivileges
	t.Cleanup(func() { checkPrivileges = orig })
	var checks []privCheck
	checkPrivileges = func(_ string, c privCheck) (string, error) {
		checks = append(checks, c)
		if !c.force {
			return "", errors.New("refusing to run the binary as root")
		}
		return "warning: --force", nil
	}
	if code := runUpdate([]string{"--check"}); code != 1 || len(*got) != 0 {
		t.Errorf("refused: exit %d after %d updates, want 1 and none", code, len(*got))
	}
	if code := runUpdate([]string{"--check", "--force"}); code != 0 || len(*got) != 1 {
		t.Errorf("--force: exit %d after %d updates, want 0 and one", code, len(*got))
	}
	want := []privCheck{{cmd: "update"}, {cmd: "update", force: true}}
	if !slices.Equal(checks, want) {
		t.Errorf("checks = %+v, want %+v", checks, want)
	}
	if !strings.Contains(errOut.String(), "refusing to run") || !strings.Contains(errOut.String(), "warning: --force") {
		t.Errorf("stderr = %q", errOut)
	}
}

// From an SSH shell on OpenWrt only the package's marker file tells update
// that the package manager owns the binary (p3-01 preflight B6).
func TestRunUpdateSeesThePackageMarker(t *testing.T) {
	t.Setenv("OVP_UPDATE_CHECK", "")
	usePackageMarker(t)
	got := captureUpdate(t)
	if code := runUpdate([]string{"--check"}); code != 0 || len(*got) != 1 {
		t.Fatalf("exit %d, %d calls", code, len(*got))
	}
	if it := (*got)[0].InstallType; it != "package" {
		t.Errorf("InstallType = %q, want package", it)
	}
	// The OpenWrt package names no package manager to suggest.
	if h := (*got)[0].UpgradeHint; h != "" {
		t.Errorf("UpgradeHint = %q, want empty", h)
	}
}

// useManager makes installtype.DetectManager report manager, as for a binary
// that Scoop, WinGet or Homebrew installed, and hides any OpenWrt marker.
func useManager(t *testing.T, manager string) {
	t.Helper()
	t.Setenv("OVP_INSTALL_TYPE", "")
	orig, origMarker := detectManager, config.PackageMarker
	detectManager = func() string { return manager }
	config.PackageMarker = filepath.Join(t.TempDir(), "absent")
	t.Cleanup(func() { detectManager, config.PackageMarker = orig, origMarker })
}

// A binary a package manager installed reports "package" and update names
// that package manager's upgrade command (p3-04 Task 4).
func TestRunUpdateSeesThePackageManager(t *testing.T) {
	t.Setenv("OVP_UPDATE_CHECK", "")
	useManager(t, installtype.ManagerScoop)
	got := captureUpdate(t)
	if code := runUpdate([]string{"--check"}); code != 0 || len(*got) != 1 {
		t.Fatalf("exit %d, %d calls", code, len(*got))
	}
	if o := (*got)[0]; o.InstallType != "package" || o.UpgradeHint != "scoop update ovp-agent" {
		t.Errorf("InstallType = %q, UpgradeHint = %q", o.InstallType, o.UpgradeHint)
	}
}

func TestInstallTypePrecedence(t *testing.T) {
	useManager(t, installtype.ManagerWinGet)
	if got := installType(); got != "package" {
		t.Errorf("package manager: %q, want package", got)
	}
	t.Setenv("OVP_INSTALL_TYPE", "docker")
	if got := installType(); got != "docker" {
		t.Errorf("OVP_INSTALL_TYPE must win over the package manager: %q", got)
	}
	t.Setenv("OVP_INSTALL_TYPE", "")
	detectManager = func() string { return "" }
	if got := installType(); got != "binary" {
		t.Errorf("no package manager: %q, want binary", got)
	}
}
