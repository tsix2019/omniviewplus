//go:build !windows

package main

import (
	"errors"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/agent/deep"
)

// testExe is where the "running" binary sits before install copies it.
const testExe = "/tmp/dl/ovp-agent"

type recorder struct {
	cmds       []string
	userExists bool
	infos      map[string]pathInfo // owner and mode by full path; missing means root:0 0755
	groups     []string            // the system groups that "exist"; the real /etc/group is never read
	inspected  []string
}

// fakeSystem builds a system rooted in a temporary directory. markers are
// files to create (they drive service manager detection); tools are the
// commands "found" on PATH.
func fakeSystem(t *testing.T, goos string, tools []string, markers ...string) (*system, *recorder) {
	t.Helper()
	root := t.TempDir()
	put := func(rel, content string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range markers {
		put(m, "")
	}
	put(testExe, "agent binary")
	rec := &recorder{}
	return &system{
		root: root,
		goos: goos,
		euid: 0,
		run: func(name string, args ...string) error {
			rec.cmds = append(rec.cmds, strings.TrimSpace(name+" "+strings.Join(args, " ")))
			if name == "id" && !rec.userExists {
				return errors.New("no such user")
			}
			return nil
		},
		has:         func(name string) bool { return slices.Contains(tools, name) },
		groupExists: func(name string) bool { return slices.Contains(rec.groups, name) },
		chown: func(path, owner, group string) error {
			rec.cmds = append(rec.cmds, "lchown "+owner+":"+group+" "+path)
			return nil
		},
		fchown: func(f *os.File, owner, group string) error {
			name := tempSuffix.ReplaceAllString(f.Name(), ".*.new") // os.CreateTemp's random part
			rec.cmds = append(rec.cmds, "fchown "+owner+":"+group+" "+name)
			return nil
		},
		inspect: func(path string) (pathInfo, error) {
			rec.inspected = append(rec.inspected, path)
			if info, ok := rec.infos[path]; ok {
				return info, nil
			}
			return pathInfo{mode: 0o755}, nil
		},
		inspectFile: func(f *os.File) (pathInfo, error) {
			if info, ok := rec.infos[f.Name()]; ok {
				return info, nil
			}
			return pathInfo{mode: 0o755}, nil
		},
	}, rec
}

var tempSuffix = regexp.MustCompile(`\.[0-9]+\.new$`)

func testConfig() *config.Config {
	return &config.Config{
		Hub: "https://mon.example.com", EnrollToken: "ovp_enr_x", Name: "web 1",
		StateDir: "/var/lib/ovp-agent", Collectors: "all", ProbeAllow: "local",
		UpdateCheck: true, LogLevel: "info", Path: "/etc/ovp-agent/config.yaml",
	}
}

func readFile(t *testing.T, s *system, p string) string {
	t.Helper()
	b, err := os.ReadFile(s.path(p))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func wantLines(t *testing.T, text string, lines ...string) {
	t.Helper()
	for _, l := range lines {
		if !strings.Contains(text, l) {
			t.Errorf("missing %q in:\n%s", l, text)
		}
	}
}

func wantCmds(t *testing.T, rec *recorder, want ...string) {
	t.Helper()
	if !slices.Equal(rec.cmds, want) {
		t.Errorf("commands:\n  %s\nwant:\n  %s", strings.Join(rec.cmds, "\n  "), strings.Join(want, "\n  "))
	}
}

func TestInstallSystemd(t *testing.T) {
	s, rec := fakeSystem(t, "linux", []string{"useradd"}, "run/systemd/system")
	cfg := testConfig()
	note, err := s.install(cfg, testExe)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(note, "systemd") {
		t.Errorf("note = %q", note)
	}

	wantLines(t, readFile(t, s, "/etc/systemd/system/ovp-agent.service"),
		"User=ovp-agent",
		"Group=ovp-agent",
		`ExecStart="/opt/ovp-agent/ovp-agent" run --config "/etc/ovp-agent/config.yaml"`,
		"Restart=always",
		// Exit 10 (upgraded) and 11 (rolled back) are planned restarts, not failures.
		"SuccessExitStatus=10 11",
		"NoNewPrivileges=yes",
		"ProtectSystem=strict",
		"ProtectHome=read-only",
		// Root owns /opt/ovp-agent; upgrades go through the helper (D34).
		"\nReadWritePaths=/var/lib/ovp-agent\n",
		"\nEnvironment=OVP_UPGRADE_HELPER=/var/lib/ovp-agent/upgrade\n",
		"WantedBy=multi-user.target",
		// Without --enable-docker and --enable-smart the phase 1 hardening stays (D1).
		"\nCapabilityBoundingSet=\n",
		"\nAmbientCapabilities=\n",
	)
	unit := readFile(t, s, "/etc/systemd/system/ovp-agent.service")
	if strings.Contains(unit, "SupplementaryGroups") || strings.Contains(unit, "CAP_") {
		t.Errorf("the default unit grants privileges:\n%s", unit)
	}
	if problems := deep.CheckSystemdUnit(unit, deep.Privileges{}, s.groupExists); len(problems) != 0 {
		t.Errorf("default unit: %v", problems)
	}
	if strings.Contains(note, "root-equivalent") {
		t.Errorf("note = %q", note)
	}
	wantCmds(t, rec,
		"id -u ovp-agent",
		"useradd --system --user-group --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin ovp-agent",
		"lchown root:root "+s.path("/opt/ovp-agent"),
		"fchown root:root "+s.path("/opt/ovp-agent/ovp-agent.*.new"),
		"lchown root:ovp-agent "+s.path("/etc/ovp-agent/config.yaml"),
		"lchown ovp-agent:ovp-agent "+s.path("/var/lib/ovp-agent"),
		"fchown ovp-agent:ovp-agent "+s.path("/var/lib/ovp-agent/upgrade"),
		"systemctl daemon-reload",
		"systemctl enable --now ovp-agent-upgrade.path",
		"systemctl enable ovp-agent.service",
		"systemctl restart ovp-agent.service",
	)

	// The binary was copied into the root-owned directory and is reachable on PATH.
	if got := readFile(t, s, "/opt/ovp-agent/ovp-agent"); got != "agent binary" {
		t.Errorf("installed binary = %q", got)
	}
	if info, err := os.Stat(s.path("/opt/ovp-agent/ovp-agent")); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("installed binary mode = %v, %v; want 0755", info.Mode().Perm(), err)
	}
	if target, err := os.Readlink(s.path("/usr/local/bin/ovp-agent")); err != nil || target != "/opt/ovp-agent/ovp-agent" {
		t.Errorf("/usr/local/bin/ovp-agent -> %q, %v; want a symlink to /opt/ovp-agent/ovp-agent", target, err)
	}

	// The configuration was written where the service will read it, readable by the service group.
	saved, err := config.Load([]string{"--config", s.path("/etc/ovp-agent/config.yaml")}, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if saved.Hub != cfg.Hub || saved.EnrollToken != cfg.EnrollToken || saved.Name != "web 1" || saved.StateDir != "/var/lib/ovp-agent" {
		t.Errorf("saved config = %+v", saved)
	}
	if info, err := os.Stat(s.path("/etc/ovp-agent/config.yaml")); err != nil || info.Mode().Perm() != 0o640 {
		t.Errorf("config file mode = %v, %v; want 0640", info.Mode().Perm(), err)
	}
	if info, err := os.Stat(s.path("/var/lib/ovp-agent")); err != nil || !info.IsDir() {
		t.Errorf("state directory was not created: %v", err)
	}
}

// --enable-docker and --enable-smart (kept in the configuration file) extend
// the unit; a group is only named when it exists.
func TestInstallSystemdPrivileges(t *testing.T) {
	all := deep.Privileges{Docker: true, Smart: true}
	cases := []struct {
		name      string
		p         deep.Privileges
		groups    []string
		want      []string
		notWant   []string
		noteParts []string
	}{
		{"both, groups exist", all, []string{"docker", "disk"},
			[]string{"\nCapabilityBoundingSet=CAP_SYS_RAWIO CAP_SYS_ADMIN\n", "\nAmbientCapabilities=CAP_SYS_RAWIO CAP_SYS_ADMIN\n", "\nSupplementaryGroups=docker disk\n"},
			nil, []string{"root-equivalent"}},
		{"docker only", deep.Privileges{Docker: true}, []string{"docker", "disk"},
			[]string{"\nCapabilityBoundingSet=\n", "\nAmbientCapabilities=\n", "\nSupplementaryGroups=docker\n"},
			[]string{"CAP_", "disk"}, []string{"--enable-docker", "root-equivalent"}},
		{"smart only", deep.Privileges{Smart: true}, []string{"docker", "disk"},
			[]string{"\nAmbientCapabilities=CAP_SYS_RAWIO CAP_SYS_ADMIN\n", "\nSupplementaryGroups=disk\n"},
			[]string{"docker"}, []string{"--enable-smart"}},
		{"no groups yet", all, nil,
			[]string{"\nAmbientCapabilities=CAP_SYS_RAWIO CAP_SYS_ADMIN\n"},
			[]string{"SupplementaryGroups"}, []string{"docker group does not exist", "disk group does not exist"}},
		// --enable-journal (P5-a): the group only, and it is not root-equivalent.
		{"journal only", deep.Privileges{Journal: true}, []string{"docker", "disk", "systemd-journal"},
			[]string{"\nCapabilityBoundingSet=\n", "\nAmbientCapabilities=\n", "\nSupplementaryGroups=systemd-journal\n"},
			[]string{"CAP_", "docker", "disk"}, []string{"--enable-journal", "every system log", "OVP_SYSTEM_LOGS"}},
		{"journal, no group", deep.Privileges{Journal: true}, []string{"docker", "disk"},
			[]string{"\nCapabilityBoundingSet=\n"},
			[]string{"SupplementaryGroups"}, []string{"systemd-journal group does not exist"}},
		{"all three", deep.Privileges{Docker: true, Smart: true, Journal: true}, []string{"docker", "disk", "systemd-journal"},
			[]string{"\nSupplementaryGroups=docker disk systemd-journal\n"},
			nil, []string{"--enable-docker and --enable-smart make", "root-equivalent", "--enable-journal lets"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, rec := fakeSystem(t, "linux", []string{"useradd"}, "run/systemd/system")
			rec.groups = tc.groups
			cfg := testConfig()
			cfg.EnableDocker, cfg.EnableSmart, cfg.EnableJournal = tc.p.Docker, tc.p.Smart, tc.p.Journal
			note, err := s.install(cfg, testExe)
			if err != nil {
				t.Fatal(err)
			}
			unit := readFile(t, s, "/etc/systemd/system/ovp-agent.service")
			wantLines(t, unit, tc.want...)
			wantLines(t, unit, "\nReadWritePaths=/var/lib/ovp-agent\n", "NoNewPrivileges=yes")
			for _, n := range tc.notWant {
				if strings.Contains(unit, n) {
					t.Errorf("unit contains %q:\n%s", n, unit)
				}
			}
			if strings.Count(unit, "CapabilityBoundingSet=") != 1 || strings.Count(unit, "AmbientCapabilities=") != 1 {
				t.Errorf("the capability lines must replace the defaults, not be added:\n%s", unit)
			}
			if problems := deep.CheckSystemdUnit(unit, tc.p, s.groupExists); len(problems) != 0 {
				t.Errorf("unit breaks the opted-in collectors: %v\n%s", problems, unit)
			}
			wantLines(t, note, tc.noteParts...)
			// The choice is kept in the configuration file for the next install.
			saved, err := config.Load([]string{"--config", s.path(cfg.Path)}, func(string) string { return "" })
			if err != nil {
				t.Fatal(err)
			}
			if saved.EnableDocker != tc.p.Docker || saved.EnableSmart != tc.p.Smart || saved.EnableJournal != tc.p.Journal {
				t.Errorf("saved privileges = docker %v smart %v journal %v, want %+v", saved.EnableDocker, saved.EnableSmart, saved.EnableJournal, tc.p)
			}
			if !tc.p.Docker && !tc.p.Smart && strings.Contains(note, "root-equivalent") {
				t.Errorf("--enable-journal alone is not root-equivalent: %q", note)
			}
		})
	}
}

// The rendering never looks at the real system: groups come from the lookup
// passed in.
func TestSystemdUnitFileIsPure(t *testing.T) {
	asked := []string{}
	lookup := func(name string) bool { asked = append(asked, name); return true }
	unit := systemdUnitFile("/opt/ovp-agent/ovp-agent", "/etc/ovp-agent/config.yaml", "/var/lib/ovp-agent", deep.Privileges{Docker: true, Smart: true}, lookup)
	if !slices.Equal(asked, []string{"docker", "disk"}) || !strings.Contains(unit, "\nSupplementaryGroups=docker disk\n") {
		t.Errorf("asked %v; unit:\n%s", asked, unit)
	}
	asked = asked[:0]
	unit = systemdUnitFile("/opt/ovp-agent/ovp-agent", "/etc/ovp-agent/config.yaml", "/var/lib/ovp-agent", deep.Privileges{}, lookup)
	if len(asked) != 0 || strings.Contains(unit, "SupplementaryGroups") {
		t.Errorf("default unit asked %v; unit:\n%s", asked, unit)
	}
}

func TestInstallPrivilegesOutsideSystemd(t *testing.T) {
	for _, tc := range []struct {
		marker, want string
	}{
		{"sbin/openrc-run", "only apply to systemd"},
		{"etc/openwrt_release", "runs as root under procd"},
	} {
		s, rec := fakeSystem(t, "linux", nil, tc.marker)
		rec.groups = []string{"docker", "disk", "systemd-journal"}
		cfg := testConfig()
		cfg.EnableDocker, cfg.EnableSmart, cfg.EnableJournal = true, true, true
		note, err := s.install(cfg, testExe)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(note, tc.want) || !strings.Contains(note, "--enable-journal") {
			t.Errorf("%s: note = %q, want %q and --enable-journal", tc.marker, note, tc.want)
		}
		script := readFile(t, s, "/etc/init.d/ovp-agent")
		if strings.Contains(script, "docker") || strings.Contains(script, "systemd-journal") || strings.Contains(strings.ToLower(script), "cap_") {
			t.Errorf("%s: the init script grants privileges:\n%s", tc.marker, script)
		}
	}
}

func TestInstallSystemdKeepsExistingUser(t *testing.T) {
	s, rec := fakeSystem(t, "linux", []string{"useradd"}, "run/systemd/system")
	rec.userExists = true
	if _, err := s.install(testConfig(), testExe); err != nil {
		t.Fatal(err)
	}
	for _, c := range rec.cmds {
		if strings.HasPrefix(c, "useradd") || strings.HasPrefix(c, "adduser") {
			t.Errorf("user already exists, but ran %q", c)
		}
	}
}

// The install script drops the download at /usr/local/bin/ovp-agent and runs
// it from there; install must move it into /opt and leave a symlink behind.
func TestInstallSystemdFromLocalBin(t *testing.T) {
	s, rec := fakeSystem(t, "linux", []string{"useradd"}, "run/systemd/system")
	rec.userExists = true
	if err := os.MkdirAll(s.path("/usr/local/bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path("/usr/local/bin/ovp-agent"), []byte("fresh download"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := s.install(testConfig(), "/usr/local/bin/ovp-agent"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, s, "/opt/ovp-agent/ovp-agent"); got != "fresh download" {
		t.Errorf("installed binary = %q", got)
	}
	if info, err := os.Lstat(s.path("/usr/local/bin/ovp-agent")); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("/usr/local/bin/ovp-agent should now be a symlink: %v, %v", info.Mode(), err)
	}

	// Running install again from the installed location must not copy the file onto itself.
	if _, err := s.install(testConfig(), "/opt/ovp-agent/ovp-agent"); err != nil {
		t.Fatalf("reinstall: %v", err)
	}
	if got := readFile(t, s, "/opt/ovp-agent/ovp-agent"); got != "fresh download" {
		t.Errorf("binary after reinstall = %q", got)
	}
}

func TestInstallOpenRC(t *testing.T) {
	s, rec := fakeSystem(t, "linux", nil, "sbin/openrc-run") // no useradd: BusyBox tools
	if _, err := s.install(testConfig(), testExe); err != nil {
		t.Fatal(err)
	}
	wantLines(t, readFile(t, s, "/etc/init.d/ovp-agent"),
		"#!/sbin/openrc-run",
		`supervisor="supervise-daemon"`,
		`command="/opt/ovp-agent/ovp-agent"`,
		`command_args="run --config /etc/ovp-agent/config.yaml"`,
		`command_user="ovp-agent:ovp-agent"`,
	)
	if info, err := os.Stat(s.path("/etc/init.d/ovp-agent")); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("init script mode = %v, %v; want 0755", info.Mode().Perm(), err)
	}
	wantCmds(t, rec,
		"id -u ovp-agent",
		"addgroup -S ovp-agent",
		"adduser -S -D -H -h /nonexistent -s /sbin/nologin -G ovp-agent ovp-agent",
		"fchown ovp-agent:ovp-agent "+s.path("/opt/ovp-agent/ovp-agent.*.new"),
		"lchown ovp-agent:ovp-agent "+s.path("/opt/ovp-agent"),
		"lchown root:ovp-agent "+s.path("/etc/ovp-agent/config.yaml"),
		"lchown ovp-agent:ovp-agent "+s.path("/var/lib/ovp-agent"),
		"rc-update add ovp-agent default",
		"rc-service ovp-agent restart",
	)
}

func TestReinstallOpenRCDoesNotAddTwice(t *testing.T) {
	s, rec := fakeSystem(t, "linux", nil, "sbin/openrc-run", "etc/runlevels/default/ovp-agent")
	rec.userExists = true
	if _, err := s.install(testConfig(), testExe); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(rec.cmds, "rc-update add ovp-agent default") {
		t.Error("the service is already in the default runlevel; rc-update add must be skipped")
	}
	if !slices.Contains(rec.cmds, "rc-service ovp-agent restart") {
		t.Error("a reinstall must restart the service")
	}
}

func TestInstallProcd(t *testing.T) {
	s, rec := fakeSystem(t, "linux", nil, "etc/openwrt_release", "run/systemd/system") // procd wins
	cfg := testConfig()
	cfg.StateDir = config.DefaultStateDir()
	if _, err := s.install(cfg, testExe); err != nil {
		t.Fatal(err)
	}
	wantLines(t, readFile(t, s, "/etc/init.d/ovp-agent"),
		"#!/bin/sh /etc/rc.common",
		"USE_PROCD=1",
		"procd_set_param command '/usr/bin/ovp-agent' run --config '/etc/ovp-agent/config.yaml'",
		"procd_set_param respawn 3600 5 0",
	)
	// Root runs the agent on OpenWrt: no user is created and nothing is chowned.
	wantCmds(t, rec, "/etc/init.d/ovp-agent enable", "/etc/init.d/ovp-agent restart")
	if got := readFile(t, s, "/usr/bin/ovp-agent"); got != "agent binary" {
		t.Errorf("binary at /usr/bin/ovp-agent = %q", got)
	}

	// /var is a RAM disk on OpenWrt, so the default state directory moves to flash.
	saved, err := config.Load([]string{"--config", s.path("/etc/ovp-agent/config.yaml")}, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if saved.StateDir != "/etc/ovp-agent" {
		t.Errorf("state_dir = %q, want /etc/ovp-agent", saved.StateDir)
	}
}

// A reinstall removes the backup of an earlier upgrade, which would
// otherwise count as an upgrade awaiting confirmation.
func TestInstallRemovesAnUpgradeBackup(t *testing.T) {
	for _, tc := range []struct {
		name    string
		markers []string
		bin     string
	}{
		{"procd", []string{"etc/openwrt_release"}, "/usr/bin/ovp-agent"},
		{"openrc", []string{"sbin/openrc-run"}, "/opt/ovp-agent/ovp-agent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, rec := fakeSystem(t, "linux", nil, tc.markers...)
			rec.userExists = true
			if err := os.MkdirAll(filepath.Dir(s.path(tc.bin)), 0o755); err != nil {
				t.Fatal(err)
			}
			for _, suffix := range []string{".bak", ".failed"} {
				if err := os.WriteFile(s.path(tc.bin)+suffix, []byte("old"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := s.install(testConfig(), testExe); err != nil {
				t.Fatal(err)
			}
			for _, suffix := range []string{".bak", ".failed"} {
				if _, err := os.Lstat(s.path(tc.bin) + suffix); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("%s%s is still there: %v", tc.bin, suffix, err)
				}
			}
		})
	}
}

func TestInstallProcdKeepsCustomStateDir(t *testing.T) {
	s, _ := fakeSystem(t, "linux", nil, "sbin/procd")
	cfg := testConfig()
	cfg.StateDir = "/mnt/usb/ovp-agent"
	if _, err := s.install(cfg, testExe); err != nil {
		t.Fatal(err)
	}
	if cfg.StateDir != "/mnt/usb/ovp-agent" {
		t.Errorf("state_dir = %q, want the configured directory", cfg.StateDir)
	}
}

func TestInstallLaunchd(t *testing.T) {
	s, rec := fakeSystem(t, "darwin", nil)
	cfg := testConfig()
	cfg.Path = "/usr/local/etc/ovp-agent/config & co.yaml"
	if _, err := s.install(cfg, testExe); err != nil {
		t.Fatal(err)
	}
	const plist = "/Library/LaunchDaemons/com.tsix2019.omniviewplus.agent.plist"
	wantLines(t, readFile(t, s, plist),
		"<key>Label</key>",
		"<string>com.tsix2019.omniviewplus.agent</string>",
		"<string>/usr/local/bin/ovp-agent</string>",
		"<string>run</string>",
		"<string>/usr/local/etc/ovp-agent/config &amp; co.yaml</string>",
		"<key>KeepAlive</key>",
		"<key>RunAtLoad</key>",
	)
	wantCmds(t, rec,
		"launchctl bootout system/com.tsix2019.omniviewplus.agent",
		"launchctl bootstrap system "+plist,
	)
}

func TestInstallNeedsRoot(t *testing.T) {
	s, rec := fakeSystem(t, "linux", nil, "run/systemd/system")
	s.euid = 1000
	if _, err := s.install(testConfig(), testExe); err == nil || !strings.Contains(err.Error(), "root") {
		t.Errorf("err = %v, want a message about root", err)
	}
	if len(rec.cmds) != 0 {
		t.Errorf("nothing may run without root, got %v", rec.cmds)
	}
}

func TestInstallWithoutServiceManager(t *testing.T) {
	s, _ := fakeSystem(t, "linux", nil)
	if _, err := s.install(testConfig(), testExe); err == nil || !strings.Contains(err.Error(), "service manager") {
		t.Errorf("err = %v, want a message about the missing service manager", err)
	}
}

func TestUninstallSystemd(t *testing.T) {
	s, rec := fakeSystem(t, "linux", []string{"useradd"}, "run/systemd/system")
	if _, err := s.uninstall(); err == nil {
		t.Error("uninstall must fail when the service is not installed")
	}
	if _, err := s.install(testConfig(), testExe); err != nil {
		t.Fatal(err)
	}
	rec.cmds = nil
	note, err := s.uninstall()
	if err != nil {
		t.Fatal(err)
	}
	wantCmds(t, rec,
		"systemctl disable --now ovp-agent-upgrade.path",
		"systemctl stop ovp-agent-upgrade.service",
		"systemctl disable --now ovp-agent.service",
		"systemctl daemon-reload")
	for _, p := range []string{"/opt/ovp-agent", "/usr/local/bin/ovp-agent",
		"/etc/systemd/system/ovp-agent-upgrade.path", "/etc/systemd/system/ovp-agent-upgrade.service"} {
		if _, err := os.Lstat(s.path(p)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s should have been removed: %v", p, err)
		}
	}
	if _, err := os.Stat(s.path("/etc/systemd/system/ovp-agent.service")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the unit file is still there: %v", err)
	}
	if _, err := os.Stat(s.path("/etc/ovp-agent/config.yaml")); err != nil {
		t.Errorf("the configuration must be kept: %v", err)
	}
	if !strings.Contains(note, "kept") {
		t.Errorf("note = %q, want it to say what was kept", note)
	}
}

func TestUninstallInitScripts(t *testing.T) {
	cases := []struct {
		name, goos, marker, file, bin string
		want                          []string
	}{
		{"openrc", "linux", "sbin/openrc-run", "/etc/init.d/ovp-agent", "/opt/ovp-agent/ovp-agent",
			[]string{"rc-service ovp-agent stop", "rc-update del ovp-agent default"}},
		{"procd", "linux", "sbin/procd", "/etc/init.d/ovp-agent", "/usr/bin/ovp-agent",
			[]string{"/etc/init.d/ovp-agent stop", "/etc/init.d/ovp-agent disable"}},
		{"launchd", "darwin", "", "/Library/LaunchDaemons/com.tsix2019.omniviewplus.agent.plist", "/usr/local/bin/ovp-agent",
			[]string{"launchctl bootout system/com.tsix2019.omniviewplus.agent"}},
	}
	for _, c := range cases {
		var markers []string
		if c.marker != "" {
			markers = append(markers, c.marker)
		}
		s, rec := fakeSystem(t, c.goos, nil, markers...)
		rec.userExists = true
		if _, err := s.install(testConfig(), testExe); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if _, err := os.Stat(s.path(c.bin)); err != nil {
			t.Fatalf("%s: install did not put the binary at %s: %v", c.name, c.bin, err)
		}
		rec.cmds = nil
		if _, err := s.uninstall(); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		wantCmds(t, rec, c.want...)
		for _, p := range []string{c.file, c.bin} {
			if _, err := os.Stat(s.path(p)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s: %s is still there", c.name, p)
			}
		}
		if _, err := os.Stat(s.path("/etc/ovp-agent/config.yaml")); err != nil {
			t.Errorf("%s: the configuration must be kept: %v", c.name, err)
		}
	}
}

// The state directory holds the device token: only the service may enter it,
// whatever mode it had before.
func TestInstallRestrictsStateDir(t *testing.T) {
	s, rec := fakeSystem(t, "linux", []string{"useradd"}, "run/systemd/system")
	rec.userExists = true
	if err := os.MkdirAll(s.path("/var/lib/ovp-agent"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := s.install(testConfig(), testExe); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(s.path("/var/lib/ovp-agent")); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("state directory mode = %v, %v; want 0700", info.Mode().Perm(), err)
	}
}

// Under OpenRC the service user owns /opt/ovp-agent. A file it plants there
// must not make root write through it on the next install.
func TestInstallIgnoresPlantedTempFile(t *testing.T) {
	s, rec := fakeSystem(t, "linux", []string{"useradd"}, "sbin/openrc-run")
	rec.userExists = true
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(victim, []byte("untouched"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(s.path("/opt/ovp-agent"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, s.path("/opt/ovp-agent/ovp-agent.new")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.install(testConfig(), testExe); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(victim); err != nil || string(b) != "untouched" {
		t.Errorf("install wrote through a planted symlink: %q, %v", b, err)
	}
	if got := readFile(t, s, "/opt/ovp-agent/ovp-agent"); got != "agent binary" {
		t.Errorf("installed binary = %q", got)
	}
}

// Paths end up in service definitions; anything that could change their
// meaning there is refused before the system is touched.
func TestInstallRejectsUnsafePaths(t *testing.T) {
	cases := []struct {
		name, goos, marker string
		edit               func(*config.Config)
	}{
		{"relative config", "linux", "run/systemd/system", func(c *config.Config) { c.Path = "config.yaml" }},
		{"newline in config", "darwin", "", func(c *config.Config) { c.Path = "/etc/a\nb.yaml" }},
		{"quote in config", "linux", "run/systemd/system", func(c *config.Config) { c.Path = `/etc/a".yaml` }},
		{"specifier in config", "linux", "run/systemd/system", func(c *config.Config) { c.Path = "/etc/%h.yaml" }},
		{"variable in config", "linux", "sbin/openrc-run", func(c *config.Config) { c.Path = "/etc/$(reboot).yaml" }},
		{"space in state dir", "linux", "run/systemd/system", func(c *config.Config) { c.StateDir = "/var/lib/a b" }},
		{"relative state dir", "linux", "sbin/procd", func(c *config.Config) { c.StateDir = "state" }},
		{"top-level state dir", "linux", "run/systemd/system", func(c *config.Config) { c.StateDir = "/var" }},
		{"config inside state dir", "linux", "sbin/openrc-run", func(c *config.Config) { c.StateDir = "/etc/ovp-agent" }},
	}
	for _, c := range cases {
		var markers []string
		if c.marker != "" {
			markers = append(markers, c.marker)
		}
		s, rec := fakeSystem(t, c.goos, []string{"useradd"}, markers...)
		cfg := testConfig()
		c.edit(cfg)
		if _, err := s.install(cfg, testExe); err == nil {
			t.Errorf("%s: install accepted %q / %q", c.name, cfg.Path, cfg.StateDir)
		}
		if len(rec.cmds) != 0 {
			t.Errorf("%s: ran %v before refusing", c.name, rec.cmds)
		}
	}
}

// Only the state directory itself is private; parents install has to create
// for a custom location stay ordinary directories.
func TestInstallNestedStateDir(t *testing.T) {
	s, rec := fakeSystem(t, "linux", []string{"useradd"}, "run/systemd/system")
	rec.userExists = true
	cfg := testConfig()
	cfg.StateDir = "/srv/ovp/state"
	if _, err := s.install(cfg, testExe); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]os.FileMode{"/srv": 0o755, "/srv/ovp": 0o755, "/srv/ovp/state": 0o700} {
		if info, err := os.Stat(s.path(p)); err != nil || info.Mode().Perm() != want {
			t.Errorf("%s mode = %v, %v; want %v", p, info.Mode().Perm(), err, want)
		}
	}
	if !slices.Contains(rec.cmds, "lchown ovp-agent:ovp-agent "+s.path("/srv/ovp/state")) ||
		slices.Contains(rec.cmds, "lchown ovp-agent:ovp-agent "+s.path("/srv/ovp")) {
		t.Errorf("only the state directory itself goes to the service user: %v", rec.cmds)
	}
}

// Root runs only a binary that root owns and only root can write, in a
// directory of the same kind; anything else is refused unless --force is
// given, and then it is a warning.
func TestPreflight(t *testing.T) {
	const exe = "/opt/ovp-agent/ovp-agent"
	install := privCheck{cmd: "install", needAdmin: true}

	s, rec := fakeSystem(t, "linux", nil, "run/systemd/system")
	if warning, err := s.preflight(exe, install); err != nil || warning != "" {
		t.Errorf("root-owned binary: warning %q, err %v; want neither", warning, err)
	}
	if want := []string{s.path(exe), s.path("/opt/ovp-agent")}; !slices.Equal(rec.inspected, want) {
		t.Errorf("inspected %q, want %q", rec.inspected, want)
	}

	for _, c := range []struct {
		name, path string
		info       pathInfo
		why        string
	}{
		{"binary owned by the service user", exe, pathInfo{uid: 999, gid: 999, mode: 0o755}, "owned by uid 999"},
		{"directory owned by the service user", "/opt/ovp-agent", pathInfo{uid: 999, gid: 999, mode: 0o755}, "owned by uid 999"},
		{"group-writable binary", exe, pathInfo{mode: 0o775}, "writable by its group or others"},
		{"world-writable binary", exe, pathInfo{mode: 0o757}, "writable by its group or others"},
		{"world-writable directory", "/opt/ovp-agent", pathInfo{mode: 0o777}, "writable by its group or others"},
		{"group-writable directory of group root", "/opt/ovp-agent", pathInfo{mode: 0o775}, "writable by its group or others"},
	} {
		s, rec := fakeSystem(t, "linux", nil, "run/systemd/system")
		rec.infos = map[string]pathInfo{s.path(c.path): c.info}
		_, err := s.preflight(exe, install)
		if err == nil {
			t.Errorf("%s: no error", c.name)
			continue
		}
		for _, want := range []string{"refusing to run " + exe + " as root", c.path, c.why, "--force", "install.sh"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: error %q lacks %q", c.name, err, want)
			}
		}
		forced := install
		forced.force = true
		warning, err := s.preflight(exe, forced)
		if err != nil || !strings.HasPrefix(warning, "warning: --force: ") || !strings.Contains(warning, c.why) {
			t.Errorf("%s with --force: warning %q, err %v", c.name, warning, err)
		}
	}

	// Ownership that cannot be read counts as foreign.
	s, _ = fakeSystem(t, "linux", nil, "run/systemd/system")
	s.inspect = func(string) (pathInfo, error) { return pathInfo{}, errors.New("stat failed") }
	if _, err := s.preflight(exe, install); err == nil || !strings.Contains(err.Error(), "stat failed") {
		t.Errorf("unreadable owner: err = %v", err)
	}

	// On macOS /usr/local/bin is often writable by the admin group, whose
	// members can become root anyway.
	s, rec = fakeSystem(t, "darwin", nil)
	rec.infos = map[string]pathInfo{s.path("/usr/local/bin"): {gid: 80, mode: 0o775}}
	if warning, err := s.preflight("/usr/local/bin/ovp-agent", install); err != nil || warning != "" {
		t.Errorf("macOS admin-writable /usr/local/bin: warning %q, err %v; want neither", warning, err)
	}
	rec.infos = map[string]pathInfo{s.path("/usr/local/bin"): {gid: 20, mode: 0o775}}
	if _, err := s.preflight("/usr/local/bin/ovp-agent", install); err == nil {
		t.Error("macOS: a directory writable by the staff group was accepted")
	}

	// The advice fits the command. Under OpenRC the service user owns the
	// binary, so it is run as that user.
	s, rec = fakeSystem(t, "linux", []string{"sudo"}, "sbin/openrc-run")
	rec.infos = map[string]pathInfo{s.path(exe): {uid: 999, gid: 999, mode: 0o755}}
	for cmd, want := range map[string]string{
		"uninstall": "install.sh --uninstall",
		"update":    "sudo -u ovp-agent " + exe + " update",
		"diagnose":  "sudo -u ovp-agent " + exe + " diagnose",
	} {
		if _, err := s.preflight(exe, privCheck{cmd: cmd, needAdmin: cmd == "uninstall"}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want advice %q", cmd, err, want)
		}
	}

	// Without root, install and uninstall stop; update runs with the rights
	// of its user, who must already be able to write the binary.
	s, rec = fakeSystem(t, "linux", nil, "run/systemd/system")
	rec.infos = map[string]pathInfo{s.path(exe): {uid: 999, gid: 999, mode: 0o755}}
	s.euid = 999
	if _, err := s.preflight(exe, install); err == nil || !strings.Contains(err.Error(), "root") {
		t.Errorf("non-root install: err = %v, want a message about root", err)
	}
	if warning, err := s.preflight(exe, privCheck{cmd: "update"}); err != nil || warning != "" {
		t.Errorf("non-root update: warning %q, err %v; want neither", warning, err)
	}
	if warning, err := s.preflight(exe, privCheck{cmd: "diagnose"}); err != nil || warning != "" {
		t.Errorf("non-root diagnose: warning %q, err %v; want neither", warning, err)
	}
	if len(rec.cmds) != 0 || len(rec.inspected) != 0 {
		t.Errorf("preflight ran %v and inspected %v", rec.cmds, rec.inspected)
	}
}

// The real lchown resolves names; changing to one's own user and group is
// allowed without root. On a symlink it changes the link, not its target.
func TestLchownByName(t *testing.T) {
	u, err := user.Current()
	if err != nil {
		t.Skip(err)
	}
	g, err := user.LookupGroupId(u.Gid)
	if err != nil {
		t.Skip(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink("/nonexistent/target", link); err != nil {
		t.Fatal(err)
	}
	if err := lchown(link, u.Username, g.Name); err != nil {
		t.Fatal(err)
	}
	if err := lchown(link, "no-such-user-ovp", g.Name); err == nil {
		t.Error("an unknown user must be an error")
	}
}

// State files left by an earlier run as root go to the service user; a
// symlink planted in the service-owned directory is left alone.
func TestInstallHandsOverStateFiles(t *testing.T) {
	s, rec := fakeSystem(t, "linux", []string{"useradd"}, "run/systemd/system")
	rec.userExists = true
	stateDir := s.path("/var/lib/ovp-agent")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "state.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(victim, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, filepath.Join(stateDir, "machine-id")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.install(testConfig(), testExe); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(rec.cmds, "fchown ovp-agent:ovp-agent "+filepath.Join(stateDir, "state.json")) {
		t.Errorf("state.json was not handed over: %v", rec.cmds)
	}
	if info, err := os.Stat(filepath.Join(stateDir, "state.json")); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("state.json mode = %v, %v; want 0600", info.Mode().Perm(), err)
	}
	for _, c := range rec.cmds {
		if strings.Contains(c, "machine-id") {
			t.Errorf("the planted symlink was touched: %q", c)
		}
	}
	if info, err := os.Stat(victim); err != nil || info.Mode().Perm() != 0o644 {
		t.Errorf("symlink target mode = %v, %v; want it untouched", info.Mode().Perm(), err)
	}
}

// A hard link to a foreign file planted as state.json must not hand that
// file to the service user.
func TestInstallSkipsHardLinkedStateFile(t *testing.T) {
	s, rec := fakeSystem(t, "linux", []string{"useradd"}, "run/systemd/system")
	rec.userExists = true
	stateDir := s.path("/var/lib/ovp-agent")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	victim := s.path("/etc/shadow")
	if err := os.MkdirAll(filepath.Dir(victim), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(victim, []byte("secret"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(victim, filepath.Join(stateDir, "state.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.install(testConfig(), testExe); err != nil {
		t.Fatal(err)
	}
	for _, c := range rec.cmds {
		if strings.Contains(c, "state.json") || strings.Contains(c, "shadow") {
			t.Errorf("the hard link was touched: %q", c)
		}
	}
	if info, err := os.Stat(victim); err != nil || info.Mode().Perm() != 0o640 {
		t.Errorf("hard link target mode = %v, %v; want it untouched", info.Mode().Perm(), err)
	}
}

func TestInstallRefusesSymlinkedConfig(t *testing.T) {
	s, rec := fakeSystem(t, "linux", []string{"useradd"}, "run/systemd/system")
	if err := os.MkdirAll(s.path("/etc/ovp-agent"), 0o755); err != nil {
		t.Fatal(err)
	}
	target := s.path("/etc/target.yaml")
	if err := os.WriteFile(target, []byte("untouched"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, s.path("/etc/ovp-agent/config.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.install(testConfig(), testExe); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("err = %v, want a message about the symlink", err)
	}
	if len(rec.cmds) != 0 {
		t.Errorf("ran %v before refusing", rec.cmds)
	}
	if b, err := os.ReadFile(target); err != nil || string(b) != "untouched" {
		t.Errorf("symlink target = %q, %v; want it untouched", b, err)
	}
}

// Without sudo the advice names su, which root may always use, and doas
// only where there is no su (doas usually has no rule for root); the service
// user has no login shell, so su is given one.
func TestPreflightAdviceWithoutSudo(t *testing.T) {
	const exe = "/opt/ovp-agent/ovp-agent"
	for _, c := range []struct {
		tools []string
		want  string
	}{
		{[]string{"su", "doas"}, "su -s /bin/sh ovp-agent -c '" + exe + " diagnose'"},
		{[]string{"doas"}, "doas -u ovp-agent " + exe + " diagnose"},
		{nil, "su -s /bin/sh ovp-agent -c '" + exe + " diagnose'"},
	} {
		s, rec := fakeSystem(t, "linux", c.tools, "sbin/openrc-run")
		rec.infos = map[string]pathInfo{s.path(exe): {uid: 999, gid: 999, mode: 0o755}}
		if _, err := s.preflight(exe, privCheck{cmd: "diagnose"}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("tools %q: err = %v, want advice %q", c.tools, err, c.want)
		}
	}
}

// Where the agent runs as root (procd, launchd) or for any binary outside
// /opt/ovp-agent, the refusal does not point to the service user.
func TestPreflightAdviceWithoutServiceUser(t *testing.T) {
	for _, c := range []struct {
		name, goos, exe string
		markers         []string
	}{
		{"procd", "linux", "/usr/bin/ovp-agent", []string{"etc/openwrt_release"}},
		{"launchd", "darwin", "/usr/local/bin/ovp-agent", nil},
		{"systemd, binary elsewhere", "linux", "/home/me/ovp-agent", []string{"run/systemd/system"}},
	} {
		s, rec := fakeSystem(t, c.goos, []string{"sudo"}, c.markers...)
		rec.infos = map[string]pathInfo{s.path(c.exe): {uid: 501, gid: 20, mode: 0o755}}
		for _, cmd := range []string{"update", "diagnose"} {
			_, err := s.preflight(c.exe, privCheck{cmd: cmd})
			if err == nil || !strings.Contains(err.Error(), "without root") {
				t.Errorf("%s %s: err = %v, want advice to run it without root", c.name, cmd, err)
				continue
			}
			msg := err.Error()
			if c.name != "systemd, binary elsewhere" && (strings.Contains(msg, "service user") || strings.Contains(msg, "/opt/ovp-agent")) {
				t.Errorf("%s %s: the advice names the service user or /opt/ovp-agent: %v", c.name, cmd, err)
			}
			if strings.Contains(msg, "sudo -u") {
				t.Errorf("%s %s: the advice says sudo -u: %v", c.name, cmd, err)
			}
			// Without root the config file cannot be read, so diagnose is
			// pointed at an empty one.
			if want := `"` + c.exe + ` diagnose --config /dev/null"`; cmd == "diagnose" && !strings.Contains(msg, want) {
				t.Errorf("%s diagnose: the advice lacks %s: %v", c.name, want, err)
			}
		}
	}
}

// The advice quotes the binary's path for the shell, also inside su -c.
func TestPreflightAdviceQuotesThePath(t *testing.T) {
	s, rec := fakeSystem(t, "linux", []string{"sudo"}, "run/systemd/system")
	const odd = "/home/me/my agent/ovp-agent"
	rec.infos = map[string]pathInfo{s.path(odd): {uid: 501, gid: 20, mode: 0o755}}
	if _, err := s.preflight(odd, privCheck{cmd: "diagnose"}); err == nil ||
		!strings.Contains(err.Error(), `"'/home/me/my agent/ovp-agent' diagnose --config /dev/null"`) {
		t.Errorf("err = %v, want the path quoted", err)
	}

	s, rec = fakeSystem(t, "linux", nil, "sbin/openrc-run")
	const exe = "/opt/ovp-agent/ovp-agent"
	rec.infos = map[string]pathInfo{s.path(exe): {uid: 999, gid: 999, mode: 0o755}}
	if _, err := s.preflight(exe, privCheck{cmd: "update"}); err == nil ||
		!strings.Contains(err.Error(), `"su -s /bin/sh ovp-agent -c '/opt/ovp-agent/ovp-agent update'", then restart the service`) {
		t.Errorf("err = %v, want the su advice for update", err)
	}
}

// install copies exactly the file it checked: run as root, the open source
// file must still belong to root and be writable only by root, unless
// --force is given.
func TestInstallChecksTheOpenedBinary(t *testing.T) {
	s, rec := fakeSystem(t, "linux", nil, "run/systemd/system")
	rec.userExists = true
	rec.infos = map[string]pathInfo{s.path(testExe): {uid: 999, gid: 999, mode: 0o755}}
	if _, err := s.install(testConfig(), testExe); err == nil || !strings.Contains(err.Error(), "refusing to copy") {
		t.Errorf("err = %v, want a refusal to copy a binary root does not own", err)
	}
	if _, err := os.Stat(s.path(ownedBinPath)); !os.IsNotExist(err) {
		t.Errorf("the binary was copied: %v", err)
	}
	rec.infos = map[string]pathInfo{s.path(testExe): {mode: os.ModeNamedPipe | 0o755}}
	if _, err := s.install(testConfig(), testExe); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("err = %v, want a refusal of a FIFO", err)
	}

	s.force = true
	rec.infos = map[string]pathInfo{s.path(testExe): {uid: 999, gid: 999, mode: 0o775}}
	if _, err := s.install(testConfig(), testExe); err != nil {
		t.Fatalf("with --force: %v", err)
	}
	if b, err := os.ReadFile(s.path(ownedBinPath)); err != nil || string(b) != "agent binary" {
		t.Errorf("installed binary = %q, %v", b, err)
	}
}

// A FIFO planted where the binary should be is refused at once: opening it
// for reading would otherwise wait for a writer forever.
func TestInstallDoesNotHangOnAFIFO(t *testing.T) {
	s, _ := fakeSystem(t, "linux", nil, "run/systemd/system")
	s.inspectFile = func(f *os.File) (pathInfo, error) {
		fi, err := f.Stat()
		if err != nil {
			return pathInfo{}, err
		}
		return pathInfo{mode: fi.Mode()}, nil
	}
	fifo := s.path(testExe)
	if err := os.Remove(fifo); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(fifo, 0o755); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		f, err := s.openSource(testExe)
		if f != nil {
			f.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "not a regular file") {
			t.Errorf("err = %v, want a refusal of a FIFO", err)
		}
	case <-time.After(5 * time.Second):
		// Unblock the open so the goroutine ends.
		if w, err := os.OpenFile(fifo, os.O_WRONLY, 0); err == nil {
			w.Close()
		}
		t.Fatal("openSource hung on a FIFO")
	}
}

// ---------- systemd: root-owned binary and the upgrade helper (plan p2-07, D34-D36) ----------

const wantHelperPathUnit = `[Unit]
Description=OmniViewPlus agent upgrade requests
# The agent writes one request per upgrade, confirmation or rollback. If
# upgrades stop because ovp-agent-upgrade.path or .service failed with
# "trigger-limit-hit" or "start-limit-hit" (the spool was flooded or
# broken), fix the cause, wait a minute, then run:
#   systemctl reset-failed ovp-agent-upgrade.path ovp-agent-upgrade.service
#   systemctl start ovp-agent-upgrade.path

[Path]
PathExists=/var/lib/ovp-agent/upgrade/request
Unit=ovp-agent-upgrade.service
TriggerLimitIntervalSec=60s
TriggerLimitBurst=10

[Install]
WantedBy=multi-user.target
`

const wantHelperServiceUnit = `[Unit]
Description=OmniViewPlus agent upgrade helper
Documentation=https://github.com/tsix2019/omniviewplus
StartLimitIntervalSec=60s
StartLimitBurst=10
# The agent writes one request per upgrade, confirmation or rollback. If
# upgrades stop because ovp-agent-upgrade.path or .service failed with
# "trigger-limit-hit" or "start-limit-hit" (the spool was flooded or
# broken), fix the cause, wait a minute, then run:
#   systemctl reset-failed ovp-agent-upgrade.path ovp-agent-upgrade.service
#   systemctl start ovp-agent-upgrade.path

[Service]
Type=oneshot
ExecStartPre=/bin/sh -c 'd=/opt/ovp-agent; f=$$d/ovp-agent; for p in "$$d" "$$f"; do if [ -L "$$p" ]; then echo "refusing to run the upgrade helper: $$p is a symlink" >&2; exit 1; fi; set -- $$(stat -c "%%u %%a" "$$p"); if [ "$$1" != 0 ] || [ $$((0$$2 & 022)) -ne 0 ]; then echo "refusing to run the upgrade helper: $$p must belong to root and be writable only by root (owner uid $$1, mode $$2); run the install command again" >&2; exit 1; fi; done; [ -d "$$d" ] && [ -f "$$f" ]'
ExecStart="/opt/ovp-agent/ovp-agent" upgrade-helper --spool "/var/lib/ovp-agent/upgrade"
TimeoutStartSec=5min
UMask=0022
CapabilityBoundingSet=CAP_DAC_OVERRIDE
AmbientCapabilities=
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=read-only
PrivateTmp=yes
PrivateDevices=yes
PrivateNetwork=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectKernelLogs=yes
ProtectControlGroups=yes
ProtectClock=yes
ProtectHostname=yes
RestrictNamespaces=yes
RestrictRealtime=yes
RestrictSUIDSGID=yes
LockPersonality=yes
MemoryDenyWriteExecute=yes
SystemCallArchitectures=native
SystemCallFilter=@system-service
RestrictAddressFamilies=AF_UNIX
ReadWritePaths=/opt/ovp-agent /var/lib/ovp-agent
`

func TestInstallSystemdRootOwnedLayout(t *testing.T) {
	s, rec := fakeSystem(t, "linux", []string{"useradd"}, "run/systemd/system")
	rec.userExists = true
	if _, err := s.install(testConfig(), testExe); err != nil {
		t.Fatal(err)
	}
	// Root takes the directory before anything is put into it, and the
	// binary is root's before it is renamed into place.
	wantCmds(t, rec,
		"id -u ovp-agent",
		"lchown root:root "+s.path("/opt/ovp-agent"),
		"fchown root:root "+s.path("/opt/ovp-agent/ovp-agent.*.new"),
		"lchown root:ovp-agent "+s.path("/etc/ovp-agent/config.yaml"),
		"lchown ovp-agent:ovp-agent "+s.path("/var/lib/ovp-agent"),
		"fchown ovp-agent:ovp-agent "+s.path("/var/lib/ovp-agent/upgrade"),
		"systemctl daemon-reload",
		"systemctl enable --now ovp-agent-upgrade.path",
		"systemctl enable ovp-agent.service",
		"systemctl restart ovp-agent.service",
	)
	if got := readFile(t, s, "/etc/systemd/system/ovp-agent-upgrade.path"); got != wantHelperPathUnit {
		t.Errorf("ovp-agent-upgrade.path:\n%s\nwant:\n%s", got, wantHelperPathUnit)
	}
	if got := readFile(t, s, "/etc/systemd/system/ovp-agent-upgrade.service"); got != wantHelperServiceUnit {
		t.Errorf("ovp-agent-upgrade.service:\n%s\nwant:\n%s", got, wantHelperServiceUnit)
	}
	unit := readFile(t, s, "/etc/systemd/system/ovp-agent.service")
	if strings.Contains(unit, "ReadWritePaths=/opt") || strings.Contains(unit, " /opt/ovp-agent ") {
		t.Errorf("the service may still write /opt/ovp-agent:\n%s", unit)
	}
	wantLines(t, unit, "\nEnvironment=OVP_UPGRADE_HELPER=/var/lib/ovp-agent/upgrade\n")
	for p, want := range map[string]os.FileMode{
		"/opt/ovp-agent":                                os.ModeDir | 0o755,
		"/opt/ovp-agent/ovp-agent":                      0o755,
		"/var/lib/ovp-agent/upgrade":                    os.ModeDir | 0o700,
		"/etc/systemd/system/ovp-agent-upgrade.path":    0o644,
		"/etc/systemd/system/ovp-agent-upgrade.service": 0o644,
	} {
		if fi, err := os.Lstat(s.path(p)); err != nil || fi.Mode() != want {
			t.Errorf("%s: %v, %v; want %v", p, fi, err, want)
		}
	}
}

// Re-running the install converts an install of the old layout (D36): the
// service user's leftovers in /opt/ovp-agent are unlinked, never followed.
func TestInstallSystemdConvertsOldLayout(t *testing.T) {
	s, rec := fakeSystem(t, "linux", []string{"useradd"}, "run/systemd/system")
	rec.userExists = true
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(victim, []byte("untouched"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := s.path("/opt/ovp-agent")
	if err := os.MkdirAll(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	os.Chmod(dir, 0o777)
	for _, n := range []string{"ovp-agent", "ovp-agent.bak", "ovp-agent.failed", ".ovp-agent-upgrade-x", "ovp-agent.1.new", ".ovp-update-7"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("old "+n), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{".ovp-agent-upgrade-link", "ovp-agent.2.new"} {
		if err := os.Symlink(victim, filepath.Join(dir, n)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.install(testConfig(), testExe); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "ovp-agent" {
		t.Errorf("/opt/ovp-agent holds %v, want only the binary", entries)
	}
	if got := readFile(t, s, "/opt/ovp-agent/ovp-agent"); got != "agent binary" {
		t.Errorf("binary = %q", got)
	}
	if b, err := os.ReadFile(victim); err != nil || string(b) != "untouched" {
		t.Errorf("a symlink target was changed: %q, %v", b, err)
	}
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o755 {
		t.Errorf("/opt/ovp-agent mode = %v, %v; want 0755", fi.Mode().Perm(), err)
	}
}

// A symlink left at the binary's own name is replaced, not written through.
func TestInstallSystemdReplacesSymlinkedBinary(t *testing.T) {
	s, rec := fakeSystem(t, "linux", []string{"useradd"}, "run/systemd/system")
	rec.userExists = true
	victim := filepath.Join(t.TempDir(), "victim")
	os.WriteFile(victim, []byte("untouched"), 0o644)
	os.MkdirAll(s.path("/opt/ovp-agent"), 0o755)
	if err := os.Symlink(victim, s.path("/opt/ovp-agent/ovp-agent")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.install(testConfig(), testExe); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(victim); string(b) != "untouched" {
		t.Errorf("wrote through the symlink: %q", b)
	}
	if fi, err := os.Lstat(s.path("/opt/ovp-agent/ovp-agent")); err != nil || !fi.Mode().IsRegular() {
		t.Errorf("binary: %v, %v", fi, err)
	}
}

// Anything ovp-agent did not create stops the conversion, with the advice
// to remove it safely: a plain rm -rf as root of a directory the service
// user owns is the race of decision 2.
func TestInstallSystemdRefusesForeignEntry(t *testing.T) {
	s, rec := fakeSystem(t, "linux", []string{"useradd"}, "run/systemd/system")
	rec.userExists = true
	if err := os.MkdirAll(s.path("/opt/ovp-agent/x"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(s.path("/opt/ovp-agent/x/keep"), []byte("keep"), 0o644)
	_, err := s.install(testConfig(), testExe)
	if err == nil {
		t.Fatal("install accepted a foreign directory")
	}
	for _, want := range []string{"/opt/ovp-agent/x", "remove /opt/ovp-agent/x by hand", "not created by ovp-agent", "not with a plain rm -rf as root", "pkill -KILL -u ovp-agent"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
	if _, err := os.Stat(s.path("/opt/ovp-agent/x/keep")); err != nil {
		t.Errorf("the foreign directory was touched: %v", err)
	}
	for _, c := range rec.cmds {
		if strings.HasPrefix(c, "systemctl") {
			t.Errorf("ran %q after refusing", c)
		}
	}
}

func TestInstallSystemdRefusesSymlinkedBinDir(t *testing.T) {
	s, rec := fakeSystem(t, "linux", []string{"useradd"}, "run/systemd/system")
	rec.userExists = true
	target := t.TempDir()
	os.MkdirAll(s.path("/opt"), 0o755)
	if err := os.Symlink(target, s.path("/opt/ovp-agent")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.install(testConfig(), testExe); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Errorf("err = %v", err)
	}
	if entries, _ := os.ReadDir(target); len(entries) != 0 {
		t.Errorf("install wrote into the symlink target: %v", entries)
	}
	for _, c := range rec.cmds {
		if strings.Contains(c, "root:root") {
			t.Errorf("changed an owner through the symlink: %q", c)
		}
	}
}

// Root creates the spool inside the service user's state directory without
// following a symlink planted there (review A7-1).
func TestInstallSystemdSpoolIsNotFollowed(t *testing.T) {
	for _, inside := range []bool{false, true} {
		s, rec := fakeSystem(t, "linux", []string{"useradd"}, "run/systemd/system")
		rec.userExists = true
		state := s.path("/var/lib/ovp-agent")
		os.MkdirAll(state, 0o700)
		target := t.TempDir()
		if inside {
			target = filepath.Join(state, "elsewhere")
			os.Mkdir(target, 0o755)
		}
		os.Chmod(target, 0o755)
		if err := os.Symlink(target, filepath.Join(state, "upgrade")); err != nil {
			t.Fatal(err)
		}
		_, err := s.install(testConfig(), testExe)
		if err == nil || !strings.Contains(err.Error(), "/var/lib/ovp-agent/upgrade") {
			t.Errorf("inside=%v: err = %v, want a refusal naming the spool", inside, err)
		}
		if fi, _ := os.Stat(target); fi.Mode().Perm() != 0o755 {
			t.Errorf("inside=%v: the link target's mode changed to %v", inside, fi.Mode().Perm())
		}
		for _, c := range rec.cmds {
			if strings.Contains(c, "elsewhere") || strings.Contains(c, target) || strings.HasSuffix(c, "/upgrade") {
				t.Errorf("inside=%v: changed an owner through the symlink: %q", inside, c)
			}
		}
	}
}

// An existing spool, whatever its mode, goes back to 0700 and the service
// user, through its descriptor.
func TestInstallSystemdKeepsAndFixesSpool(t *testing.T) {
	s, rec := fakeSystem(t, "linux", []string{"useradd"}, "run/systemd/system")
	rec.userExists = true
	spool := s.path("/var/lib/ovp-agent/upgrade")
	os.MkdirAll(spool, 0o777)
	os.Chmod(spool, 0o777)
	os.WriteFile(filepath.Join(spool, "result"), []byte("{}"), 0o644)
	if _, err := s.install(testConfig(), testExe); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(spool); err != nil || fi.Mode() != os.ModeDir|0o700 {
		t.Errorf("spool: %v, %v", fi, err)
	}
	if !slices.Contains(rec.cmds, "fchown ovp-agent:ovp-agent "+spool) {
		t.Errorf("the spool was not handed to the service user: %v", rec.cmds)
	}
}

// sudo /opt/ovp-agent/ovp-agent install --force on an old layout runs the
// service user's file: it is still copied to a fresh root-owned file, never
// left in place (review A7-2).
func TestInstallSystemdCopiesEvenFromTheInstalledPath(t *testing.T) {
	s, rec := fakeSystem(t, "linux", []string{"useradd"}, "run/systemd/system")
	rec.userExists = true
	s.force = true
	os.MkdirAll(s.path("/opt/ovp-agent"), 0o755)
	os.WriteFile(s.path(ownedBinPath), []byte("service user's file"), 0o755)
	rec.infos = map[string]pathInfo{s.path(ownedBinPath): {uid: 990, gid: 990, mode: 0o755}}
	if _, err := s.install(testConfig(), ownedBinPath); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(rec.cmds, "fchown root:root "+s.path("/opt/ovp-agent/ovp-agent.*.new")) {
		t.Errorf("the binary was not copied to a root-owned file: %v", rec.cmds)
	}
	if got := readFile(t, s, ownedBinPath); got != "service user's file" {
		t.Errorf("binary = %q", got)
	}
}

// OpenRC keeps the phase 1 layout (D35): the service user owns the binary,
// and there is no helper.
func TestInstallOpenRCUnchanged(t *testing.T) {
	s, rec := fakeSystem(t, "linux", nil, "sbin/openrc-run")
	rec.userExists = true
	if _, err := s.install(testConfig(), testExe); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(rec.cmds, "lchown ovp-agent:ovp-agent "+s.path("/opt/ovp-agent")) ||
		!slices.Contains(rec.cmds, "fchown ovp-agent:ovp-agent "+s.path("/opt/ovp-agent/ovp-agent.*.new")) {
		t.Errorf("OpenRC must keep the service-owned binary: %v", rec.cmds)
	}
	for _, p := range []string{"/etc/systemd/system/ovp-agent-upgrade.path", "/etc/systemd/system/ovp-agent-upgrade.service", "/var/lib/ovp-agent/upgrade"} {
		if _, err := os.Lstat(s.path(p)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s exists under OpenRC: %v", p, err)
		}
	}
	if strings.Contains(readFile(t, s, "/etc/init.d/ovp-agent"), "OVP_UPGRADE_HELPER") {
		t.Error("the OpenRC script sets OVP_UPGRADE_HELPER")
	}
}

// An install of the old layout has no helper units; uninstall handles it.
func TestUninstallSystemdOldLayout(t *testing.T) {
	s, rec := fakeSystem(t, "linux", nil, "run/systemd/system")
	if err := os.MkdirAll(s.path("/etc/systemd/system"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(s.path(systemdUnitPath), []byte("[Unit]"), 0o644)
	os.MkdirAll(s.path("/opt/ovp-agent"), 0o755)
	if _, err := s.uninstall(); err != nil {
		t.Fatal(err)
	}
	wantCmds(t, rec, "systemctl disable --now ovp-agent.service", "systemctl daemon-reload")
}

func TestPreflightSystemdRootOwnedNeedsNoForce(t *testing.T) {
	s, _ := fakeSystem(t, "linux", []string{"sudo"}, "run/systemd/system")
	for _, cmd := range []string{"install", "uninstall", "update", "diagnose"} {
		if warning, err := s.preflight(ownedBinPath, privCheck{cmd: cmd, needAdmin: cmd == "install" || cmd == "uninstall"}); err != nil || warning != "" {
			t.Errorf("%s: warning %q, err %v", cmd, warning, err)
		}
	}
}

// An install of the old layout is pointed at the conversion, not at running
// the binary as the service user.
func TestPreflightSystemdOldLayoutAdvice(t *testing.T) {
	s, rec := fakeSystem(t, "linux", []string{"sudo"}, "run/systemd/system")
	rec.infos = map[string]pathInfo{s.path(ownedBinPath): {uid: 999, gid: 999, mode: 0o755}}
	for _, cmd := range []string{"install", "update", "diagnose"} {
		_, err := s.preflight(ownedBinPath, privCheck{cmd: cmd})
		if err == nil || !strings.Contains(err.Error(), "Run the install command again (install.sh) to switch to the root-owned layout") {
			t.Errorf("%s: err = %v", cmd, err)
			continue
		}
		if strings.Contains(err.Error(), "sudo -u") || strings.Contains(err.Error(), "su -s") {
			t.Errorf("%s: the advice runs the binary as the service user: %v", cmd, err)
		}
	}
	if _, err := s.preflight(ownedBinPath, privCheck{cmd: "uninstall", needAdmin: true}); err == nil || !strings.Contains(err.Error(), "install.sh --uninstall") {
		t.Errorf("uninstall: err = %v", err)
	}
}

// Homebrew provides only the command-line tool (P3-k): install refuses a
// binary from a Homebrew directory, with or without root, before it checks
// anything else, and points at install.sh. With --force the root checks of
// phase 2 still decide: the Caskroom belongs to the account that ran brew.
func TestPreflightRefusesHomebrewBinaries(t *testing.T) {
	install := privCheck{cmd: "install", needAdmin: true}
	forced := privCheck{cmd: "install", needAdmin: true, force: true}
	for _, exe := range []string{
		"/opt/homebrew/Caskroom/ovp-agent/1.2.3/ovp-agent",
		"/usr/local/Caskroom/ovp-agent/1.2.3/ovp-agent",
		"/opt/homebrew/Cellar/ovp-agent/1.2.3/bin/ovp-agent",
		"/home/linuxbrew/.linuxbrew/Cellar/ovp-agent/1.2.3/bin/ovp-agent",
	} {
		for _, euid := range []int{0, 501} {
			s, rec := fakeSystem(t, "darwin", nil)
			s.euid = euid
			_, err := s.preflight(exe, install)
			if err == nil {
				t.Errorf("%s as uid %d: no error", exe, euid)
				continue
			}
			for _, want := range []string{exe, "Homebrew", "install.sh", "--force"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("%s as uid %d: error %q lacks %q", exe, euid, err, want)
				}
			}
			if len(rec.inspected) != 0 {
				t.Errorf("%s: owners were checked before the refusal: %q", exe, rec.inspected)
			}
		}

		s, rec := fakeSystem(t, "darwin", nil)
		user := pathInfo{uid: 501, gid: 20, mode: 0o755}
		rec.infos = map[string]pathInfo{s.path(exe): user, s.path(filepath.Dir(exe)): user}
		if warning, err := s.preflight(exe, forced); err != nil || !strings.Contains(warning, "owned by uid 501") {
			t.Errorf("%s with --force: warning %q, err %v; want the root preflight's warning", exe, warning, err)
		}
		s.euid = 501
		if _, err := s.preflight(exe, forced); err == nil || !strings.Contains(err.Error(), "needs root") {
			t.Errorf("%s with --force, not root: err = %v", exe, err)
		}
	}

	// The other commands are not concerned: update prints the brew command.
	s, _ := fakeSystem(t, "darwin", nil)
	s.euid = 501
	if warning, err := s.preflight("/opt/homebrew/Caskroom/ovp-agent/1.2.3/ovp-agent", privCheck{cmd: "update"}); warning != "" || err != nil {
		t.Errorf("update: warning %q, err %v; want neither", warning, err)
	}
}

// On Intel Macs Homebrew links the cask's binary to /usr/local/bin/ovp-agent,
// the path of the launchd service's binary. install (also when install.sh
// runs it) leaves that link alone unless --force: replacing it would break
// brew upgrade, and the service must not run the user's file either.
func TestInstallLaunchdKeepsTheHomebrewLink(t *testing.T) {
	s, rec := fakeSystem(t, "darwin", nil)
	link := s.path(localBinPath)
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../Caskroom/ovp-agent/1.2.3/ovp-agent", link); err != nil {
		t.Fatal(err)
	}
	isLink := func() bool {
		fi, err := os.Lstat(link)
		return err == nil && fi.Mode()&os.ModeSymlink != 0
	}

	_, err := s.install(testConfig(), testExe)
	if err == nil || !strings.Contains(err.Error(), "brew uninstall --cask ovp-agent") || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("err = %v, want advice to remove the cask first", err)
	}
	if !isLink() {
		t.Error("install replaced the Homebrew link")
	}
	for _, p := range []string{launchdPlistPath, testConfig().Path} {
		if s.existsL(p) {
			t.Errorf("%s was written although install refused", p)
		}
	}
	if len(rec.cmds) != 0 {
		t.Errorf("commands ran although install refused: %v", rec.cmds)
	}

	// With --force the link gives way to the service's own copy.
	s.force = true
	if _, err := s.install(testConfig(), testExe); err != nil {
		t.Fatal(err)
	}
	if isLink() || readFile(t, s, localBinPath) != "agent binary" {
		t.Error("with --force the service binary should have replaced the link")
	}
}

// The advice names what owns the link: a cask or a formula.
func TestInstallLaunchdHomebrewLinkAdvice(t *testing.T) {
	for target, want := range map[string]string{
		"../Caskroom/ovp-agent/1.2.3/ovp-agent":      "brew uninstall --cask ovp-agent",
		"../Cellar/ovp-agent/1.2.3/bin/ovp-agent":    "brew uninstall ovp-agent",
		"/opt/homebrew/Cellar/my tool/1.0/ovp-agent": "brew uninstall 'my tool'",
	} {
		s, _ := fakeSystem(t, "darwin", nil)
		link := s.path(localBinPath)
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		_, err := s.install(testConfig(), testExe)
		if err == nil || !strings.Contains(err.Error(), `"`+want+`"`) {
			t.Errorf("link to %s: err = %v, want advice %q", target, err, want)
		}
	}
}

// launchd uninstall leaves Homebrew's link at /usr/local/bin/ovp-agent alone
// (brew may have put it back over the service's binary) and says so; the
// service definition goes.
func TestUninstallLaunchdKeepsTheHomebrewLink(t *testing.T) {
	s, _ := fakeSystem(t, "darwin", nil)
	if _, err := s.install(testConfig(), testExe); err != nil {
		t.Fatal(err)
	}
	link := s.path(localBinPath)
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../Caskroom/ovp-agent/1.2.3/ovp-agent", link); err != nil {
		t.Fatal(err)
	}
	note, err := s.uninstall()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(note, localBinPath+" is Homebrew's link") || !strings.Contains(note, "left alone") {
		t.Errorf("note = %q, want it to say the link was left alone", note)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("uninstall removed Homebrew's link: %v", err)
	}
	if s.existsL(launchdPlistPath) {
		t.Error("the service definition should be gone")
	}
}
