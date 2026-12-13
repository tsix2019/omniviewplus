package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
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
// that Scoop, WinGet or Homebrew installed, and hides any OpenWrt marker and
// any platform package's marker next to the executable.
func useManager(t *testing.T, manager string) {
	t.Helper()
	t.Setenv("OVP_INSTALL_TYPE", "")
	orig, origMarker, origExe := detectManager, config.PackageMarker, config.ExeMarker
	detectManager = func() string { return manager }
	config.PackageMarker = filepath.Join(t.TempDir(), "absent")
	config.ExeMarker = func() string { return installtype.Binary }
	t.Cleanup(func() { detectManager, config.PackageMarker, config.ExeMarker = orig, origMarker, origExe })
}

// useExeMarker makes config.InstallType see the marker that the Synology
// spk, the QNAP QPKG or the Proxmox community container installs next to the
// executable (P3-ac). Only the service gets OVP_INSTALL_TYPE=package; a
// command run from a shell sees just the marker.
func useExeMarker(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the marker is only read outside Windows")
	}
	useManager(t, "")
	config.ExeMarker = func() string { return installtype.Package }
}

// "sudo <QPKG_ROOT>/ovp-agent update" from a shell must not replace the
// package's binary (final review I1).
func TestRunUpdateSeesTheExecutableMarker(t *testing.T) {
	t.Setenv("OVP_UPDATE_CHECK", "")
	useExeMarker(t)
	got := captureUpdate(t)
	if code := runUpdate([]string{}); code != 0 || len(*got) != 1 {
		t.Fatalf("exit %d, %d calls", code, len(*got))
	}
	if o := (*got)[0]; o.InstallType != "package" || o.UpgradeHint != "" {
		t.Errorf("InstallType = %q, UpgradeHint = %q, want package and no hint", o.InstallType, o.UpgradeHint)
	}
}

// localManager is a package manager of this system, its upgrade command and
// a path it installs to.
func localManager() (manager, command, exe string) {
	if runtime.GOOS == "windows" {
		return installtype.ManagerScoop, "scoop update ovp-agent", `C:\Users\me\scoop\apps\ovp-agent\current\ovp-agent.exe`
	}
	return installtype.ManagerHomebrew, "brew upgrade --cask ovp-agent", "/opt/homebrew/Caskroom/ovp-agent/1.2.3/ovp-agent"
}

// A binary a package manager installed reports "package" and update names
// that package manager's upgrade command (p3-04 Task 4). The test binary is
// not at the package manager's path, so it counts as the service's copy.
func TestRunUpdateSeesThePackageManager(t *testing.T) {
	t.Setenv("OVP_UPDATE_CHECK", "")
	manager, command, _ := localManager()
	useManager(t, manager)
	got := captureUpdate(t)
	if code := runUpdate([]string{"--check"}); code != 0 || len(*got) != 1 {
		t.Fatalf("exit %d, %d calls", code, len(*got))
	}
	want := command + "\n  then run `ovp-agent install` again as administrator to update the service"
	if o := (*got)[0]; o.InstallType != "package" || o.UpgradeHint != want {
		t.Errorf("InstallType = %q, UpgradeHint = %q, want %q", o.InstallType, o.UpgradeHint, want)
	}
}

// The package manager upgrades its own copy; the service's copy that
// "ovp-agent install" made needs install to run again (review M4).
func TestUpgradeHint(t *testing.T) {
	manager, command, managed := localManager()
	service := "/opt/ovp-agent/ovp-agent"
	if runtime.GOOS == "windows" {
		service = `C:\Program Files\OmniViewPlus\agent\ovp-agent.exe`
	}
	if got := upgradeHint(manager, managed); got != command {
		t.Errorf("package manager's copy: %q, want %q", got, command)
	}
	if got := upgradeHint(manager, service); !strings.HasPrefix(got, command+"\n") || !strings.Contains(got, "ovp-agent install") {
		t.Errorf("service's copy: %q", got)
	}
	if got := upgradeHint("", service); got != "" {
		t.Errorf("no package manager: %q, want empty", got)
	}
}

func TestInstallTypePrecedence(t *testing.T) {
	useManager(t, installtype.ManagerWinGet)
	if typ, m := installType(); typ != "package" || m != installtype.ManagerWinGet {
		t.Errorf("package manager: %q, %q, want package, winget", typ, m)
	}
	t.Setenv("OVP_INSTALL_TYPE", "docker")
	if typ, m := installType(); typ != "docker" || m != "" {
		t.Errorf("OVP_INSTALL_TYPE must win over the package manager: %q, %q", typ, m)
	}
	t.Setenv("OVP_INSTALL_TYPE", "")
	if runtime.GOOS != "windows" {
		// The OpenWrt marker wins too, and names no package manager (review M7).
		marker := filepath.Join(t.TempDir(), "install-type")
		if err := os.WriteFile(marker, []byte("package\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		config.PackageMarker = marker
		if typ, m := installType(); typ != "package" || m != "" {
			t.Errorf("OpenWrt marker must win over the package manager: %q, %q", typ, m)
		}
		config.PackageMarker = filepath.Join(t.TempDir(), "absent")
	}
	detectManager = func() string { return "" }
	if typ, m := installType(); typ != "binary" || m != "" {
		t.Errorf("no package manager: %q, %q, want binary", typ, m)
	}
}
