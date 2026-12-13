//go:build linux

package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/collector"
	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/internal/installtype"
)

// fakeDenied is a collector that lacks rights.
type fakeDenied struct {
	name   string
	denied bool
}

func (f fakeDenied) Name() string              { return f.name }
func (f fakeDenied) Unsupported() []string     { return []string{f.name + ".x"} }
func (f fakeDenied) UnsupportedReason() string { return "permission denied" }
func (f fakeDenied) AccessDenied() bool        { return f.denied }
func (f fakeDenied) Collect(_ context.Context, _ time.Duration, out []collector.Sample) ([]collector.Sample, error) {
	return out, nil
}

func fakeSystemd(t *testing.T, on bool) {
	t.Helper()
	orig := systemdService
	systemdService = func() bool { return on }
	t.Cleanup(func() { systemdService = orig })
}

// diagnose suggests a grant only where one exists (a systemd service of a
// script install) and only for a permission problem.
func TestCollectorStatusGrantHints(t *testing.T) {
	useManager(t, "")
	cases := []struct {
		name    string
		systemd bool
		c       collector.Collector
		cfg     config.Config
		want    string
		notWant string
	}{
		{"smart, systemd, no grant", true, fakeDenied{"smart", true}, config.Config{}, "--enable-smart", ""},
		{"smart, systemd, granted", true, fakeDenied{"smart", true}, config.Config{EnableSmart: true}, "NVMe", "with --enable"},
		{"docker, systemd, no grant", true, fakeDenied{"containers", true}, config.Config{}, "--enable-docker", ""},
		{"docker, systemd, granted", true, fakeDenied{"containers", true}, config.Config{EnableDocker: true}, "docker group", "with --enable"},
		{"smart, other service manager", false, fakeDenied{"smart", true}, config.Config{}, "permission denied", "--enable"},
		{"not a permission problem", true, fakeDenied{"smart", false}, config.Config{}, "permission denied", "--enable"},
	}
	for _, tc := range cases {
		fakeSystemd(t, tc.systemd)
		got := collectorStatus(tc.c, &tc.cfg)
		if !strings.Contains(got, tc.want) || tc.notWant != "" && strings.Contains(got, tc.notWant) {
			t.Errorf("%s: status = %q, want %q and not %q", tc.name, got, tc.want, tc.notWant)
		}
	}
}

// A package (spk, qpkg, the OpenWrt package) or a container decides the
// agent's rights itself, so diagnose never names the install script's
// options there, not even on a systemd host such as DSM 7 (pre-flight B3).
func TestGrantHintsByInstallType(t *testing.T) {
	fakeSystemd(t, true)
	cases := []struct {
		name, env, marker, manager string
		exeMarker                  bool
		want                       string
	}{
		{"spk or qpkg service (OVP_INSTALL_TYPE=package)", "package", "", "", false, "the package"},
		// diagnose is run from a shell, which has only the marker (review I1).
		{"spk or qpkg from a shell (marker next to the executable)", "", "", "", true, "the package"},
		{"OpenWrt package marker", "", "package", "", false, "the package"},
		{"package manager", "", "", installtype.ManagerHomebrew, false, "the package"},
		{"container", "docker", "", "", false, "guide/install-docker.html"},
	}
	for _, tc := range cases {
		useManager(t, tc.manager)
		if tc.exeMarker {
			useExeMarker(t)
		}
		t.Setenv("OVP_INSTALL_TYPE", tc.env)
		if tc.marker != "" {
			config.PackageMarker = filepath.Join(t.TempDir(), "install-type")
			if err := os.WriteFile(config.PackageMarker, []byte(tc.marker+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		for _, name := range []string{"smart", "containers"} {
			for _, cfg := range []config.Config{{}, {EnableSmart: true, EnableDocker: true}} {
				got := collectorStatus(fakeDenied{name, true}, &cfg)
				if !strings.Contains(got, tc.want) || strings.Contains(got, "--enable") || strings.Contains(got, "install script") {
					t.Errorf("%s, %s, granted %v: status = %q, want %q and no install script option", tc.name, name, cfg.EnableSmart, got, tc.want)
				}
			}
			if got := collectorStatus(fakeDenied{name, false}, &config.Config{}); strings.Contains(got, ";") {
				t.Errorf("%s, %s: a hint without a permission problem: %q", tc.name, name, got)
			}
		}
		if got := grantHint("cpu", &config.Config{}); got != "" {
			t.Errorf("%s: hint for a collector without grants: %q", tc.name, got)
		}
	}
}

// The agent's Docker hint for SMART says what the panel says: the image has
// no smartctl, so no container setting helps (p3-03 B3 M3).
func TestDockerSmartHintMatchesThePanel(t *testing.T) {
	fakeSystemd(t, false)
	useManager(t, "")
	t.Setenv("OVP_INSTALL_TYPE", "docker")
	smart := grantHint("smart", &config.Config{})
	if !strings.Contains(smart, "has no smartctl") || strings.Contains(smart, "settings decide") {
		t.Errorf("smart hint = %q, want the image's missing smartctl", smart)
	}
	if containers := grantHint("containers", &config.Config{}); !strings.Contains(containers, "container's settings decide") {
		t.Errorf("containers hint = %q", containers)
	}
}
