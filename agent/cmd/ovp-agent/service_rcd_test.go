//go:build !windows

package main

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/agent/internal/rcd"
)

// rcdSystem is fakeSystem for a FreeBSD host. Release builds link the rc.d
// service only on FreeBSD (service_rcd.go); the test registers it for its
// own duration, so that the Linux tests keep the Linux behaviour.
func rcdSystem(t *testing.T, tools []string, markers ...string) (*system, *recorder) {
	t.Helper()
	setRCD(t, rcd.Service{})
	return fakeSystem(t, "freebsd", tools, markers...)
}

func setRCD(t *testing.T, svc rcdServiceAPI) {
	saved := rcdService
	rcdService = svc
	t.Cleanup(func() { rcdService = saved })
}

func freebsdConfig() *config.Config {
	cfg := testConfig()
	cfg.Path = "/usr/local/etc/ovp-agent/config.yaml"
	cfg.StateDir = "/var/db/ovp-agent"
	return cfg
}

func TestInstallRCD(t *testing.T) {
	s, rec := rcdSystem(t, nil)
	if _, err := s.install(freebsdConfig(), testExe); err != nil {
		t.Fatal(err)
	}
	wantLines(t, readFile(t, s, "/usr/local/etc/rc.d/ovp_agent"),
		"#!/bin/sh",
		"# PROVIDE: ovp_agent",
		"# REQUIRE: LOGIN NETWORKING",
		"# KEYWORD: shutdown",
		". /etc/rc.subr",
		`name="ovp_agent"`,
		`rcvar="ovp_agent_enable"`,
		"load_rc_config $name",
		`: "${ovp_agent_enable:=NO}"`,
		`: "${ovp_agent_config:=/usr/local/etc/ovp-agent/config.yaml}"`,
		`pidfile="/var/run/${name}.pid"`,
		`command="/usr/sbin/daemon"`,
		`command_args="-r -R 5 -P ${pidfile} -u ovp-agent -S -T ovp-agent /opt/ovp-agent/ovp-agent run --config ${ovp_agent_config}"`,
		`run_rc_command "$1"`,
	)
	if info, err := os.Stat(s.path("/usr/local/etc/rc.d/ovp_agent")); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("rc.d script mode = %v, %v; want 0755", info.Mode().Perm(), err)
	}
	if target, err := os.Readlink(s.path("/usr/local/bin/ovp-agent")); err != nil || target != "/opt/ovp-agent/ovp-agent" {
		t.Errorf("symlink = %q, %v", target, err)
	}
	if got := readFile(t, s, "/opt/ovp-agent/ovp-agent"); got != "agent binary" {
		t.Errorf("installed binary = %q", got)
	}
	// The same modes as under OpenRC: the token-holding config file is
	// root:ovp-agent 0640, the state directory the service user's 0700.
	for p, want := range map[string]os.FileMode{"/usr/local/etc/ovp-agent/config.yaml": 0o640, "/var/db/ovp-agent": 0o700} {
		if info, err := os.Stat(s.path(p)); err != nil || info.Mode().Perm() != want {
			t.Errorf("%s mode = %v, %v; want %v", p, info.Mode().Perm(), err, want)
		}
	}
	// rc.d keeps OpenRC's layout (D35): the service user owns /opt/ovp-agent
	// and the binary, so that the self-upgrade can rename files there.
	wantCmds(t, rec,
		"id -u ovp-agent",
		"pw useradd -n ovp-agent -c OmniViewPlus agent -d /nonexistent -s /usr/sbin/nologin",
		"fchown ovp-agent:ovp-agent "+s.path("/opt/ovp-agent/ovp-agent.*.new"),
		"lchown ovp-agent:ovp-agent "+s.path("/opt/ovp-agent"),
		"lchown root:ovp-agent "+s.path("/usr/local/etc/ovp-agent/config.yaml"),
		"lchown ovp-agent:ovp-agent "+s.path("/var/db/ovp-agent"),
		"sysrc ovp_agent_enable=YES",
		"service ovp_agent stop",
		"service ovp_agent start",
	)
	// No systemd upgrade helper or spool under rc.d.
	for _, p := range []string{"/etc/systemd/system/ovp-agent-upgrade.path", "/var/db/ovp-agent/upgrade"} {
		if _, err := os.Lstat(s.path(p)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s exists under rc.d: %v", p, err)
		}
	}
}

func TestInstallRCDKeepsExistingUser(t *testing.T) {
	s, rec := rcdSystem(t, nil)
	rec.userExists = true
	if _, err := s.install(freebsdConfig(), testExe); err != nil {
		t.Fatal(err)
	}
	for _, c := range rec.cmds {
		if strings.HasPrefix(c, "pw ") {
			t.Errorf("user already exists, but ran %q", c)
		}
	}
}

func TestUninstallRCD(t *testing.T) {
	s, rec := rcdSystem(t, nil, "usr/local/etc/rc.d/ovp_agent", "opt/ovp-agent/ovp-agent")
	if _, err := s.uninstall(); err != nil {
		t.Fatal(err)
	}
	if s.exists("/usr/local/etc/rc.d/ovp_agent") || s.exists("/opt/ovp-agent") {
		t.Error("uninstall left the rc.d script or /opt/ovp-agent behind")
	}
	wantCmds(t, rec, "service ovp_agent onestop", "sysrc -x ovp_agent_enable")
}

func TestUninstallRCDKeepsConfigAndState(t *testing.T) {
	s, rec := rcdSystem(t, nil)
	rec.userExists = true
	if _, err := s.install(freebsdConfig(), testExe); err != nil {
		t.Fatal(err)
	}
	rec.cmds = nil
	if _, err := s.uninstall(); err != nil {
		t.Fatal(err)
	}
	wantCmds(t, rec, "service ovp_agent onestop", "sysrc -x ovp_agent_enable")
	if _, err := os.Lstat(s.path("/usr/local/bin/ovp-agent")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the /usr/local/bin symlink is still there: %v", err)
	}
	for _, p := range []string{"/usr/local/etc/ovp-agent/config.yaml", "/var/db/ovp-agent"} {
		if !s.exists(p) {
			t.Errorf("%s must be kept", p)
		}
	}
}

func TestUninstallRCDNotInstalled(t *testing.T) {
	s, rec := rcdSystem(t, nil)
	if _, err := s.uninstall(); err == nil || !strings.Contains(err.Error(), "/usr/local/etc/rc.d/ovp_agent") {
		t.Errorf("err = %v, want the missing rc.d script named", err)
	}
	if len(rec.cmds) != 0 {
		t.Errorf("ran %v", rec.cmds)
	}
}

// A build without the rc.d service (any but FreeBSD) finds no manager on a
// FreeBSD host instead of failing later.
func TestFreeBSDWithoutRCD(t *testing.T) {
	setRCD(t, nil)
	s, rec := fakeSystem(t, "freebsd", nil)
	if mgr, err := s.manager(); err == nil {
		t.Errorf("manager() = %q, want an error", mgr)
	}
	if _, err := s.install(freebsdConfig(), testExe); err == nil || !strings.Contains(err.Error(), "no supported service manager") {
		t.Errorf("install: err = %v", err)
	}
	if len(rec.cmds) != 0 {
		t.Errorf("ran %v", rec.cmds)
	}
}

func TestFreeBSDUsesRCD(t *testing.T) {
	// FreeBSD is recognised before any Linux marker is looked at.
	s, _ := rcdSystem(t, nil, "run/systemd/system")
	if mgr, err := s.manager(); err != nil || mgr != mgrRCD {
		t.Errorf("manager() = %q, %v; want rcd", mgr, err)
	}
	if binaryPath(mgrRCD) != "/opt/ovp-agent/ovp-agent" || !usesOwnedDir(mgrRCD) {
		t.Error("rc.d must run the binary from the service-owned /opt/ovp-agent")
	}
	for _, mgr := range []string{mgrSystemd, mgrOpenRC} {
		if !usesOwnedDir(mgr) {
			t.Errorf("usesOwnedDir(%s) = false", mgr)
		}
	}
	for _, mgr := range []string{mgrProcd, mgrLaunchd} {
		if usesOwnedDir(mgr) {
			t.Errorf("usesOwnedDir(%s) = true", mgr)
		}
	}
}

// The rc.d script is shell code: the configuration path lands in it, and
// the state directory is handed to the service user, so the same rules as
// for OpenRC apply (preflight A11), plus FreeBSD's shared directories and
// anything rc(8) runs or sources as root. Each case is refused for its own
// reason, before the system is touched.
func TestInstallRCDRejectsUnsafePaths(t *testing.T) {
	const (
		chars    = "may only contain"
		shared   = "shared system directory"
		rcRoot   = "rc(8) runs as root"
		separate = "must be separate"
	)
	// The shared-directory cases keep the configuration elsewhere, so that
	// the separation rule cannot refuse them first.
	elsewhere := func(c *config.Config, dir string) { c.Path = "/etc/ovp/config.yaml"; c.StateDir = dir }
	for _, c := range []struct {
		name, want string
		edit       func(*config.Config)
	}{
		{"dollar in config", chars, func(c *config.Config) { c.Path = "/usr/local/etc/$(reboot).yaml" }},
		{"backtick in config", chars, func(c *config.Config) { c.Path = "/usr/local/etc/`reboot`.yaml" }},
		{"space in config", chars, func(c *config.Config) { c.Path = "/usr/local/etc/a b.yaml" }},
		{"quote in config", chars, func(c *config.Config) { c.Path = `/usr/local/etc/a".yaml` }},
		{"semicolon in state dir", chars, func(c *config.Config) { c.StateDir = "/var/db/a;b" }},
		{"space in state dir", chars, func(c *config.Config) { c.StateDir = "/var/db/a b" }},
		{"shared /var/db", shared, func(c *config.Config) { elsewhere(c, "/var/db") }},
		{"shared /usr/local/etc", shared, func(c *config.Config) { elsewhere(c, "/usr/local/etc") }},
		{"root PATH /usr/local/bin", shared, func(c *config.Config) { elsewhere(c, "/usr/local/bin") }},
		{"root PATH /usr/local/sbin", shared, func(c *config.Config) { elsewhere(c, "/usr/local/sbin") }},
		{"root PATH /usr/local/libexec", shared, func(c *config.Config) { elsewhere(c, "/usr/local/libexec") }},
		{"/etc/rc.d", rcRoot, func(c *config.Config) { elsewhere(c, "/etc/rc.d") }},
		{"/etc/rc.conf.d", rcRoot, func(c *config.Config) { elsewhere(c, "/etc/rc.conf.d") }},
		{"under /etc/rc.conf.d", rcRoot, func(c *config.Config) { elsewhere(c, "/etc/rc.conf.d/ovp_agent") }},
		{"/usr/local/etc/rc.d", rcRoot, func(c *config.Config) { elsewhere(c, "/usr/local/etc/rc.d") }},
		{"under /usr/local/etc/rc.d", rcRoot, func(c *config.Config) { elsewhere(c, "/usr/local/etc/rc.d/x") }},
		{"under /usr/local/etc/rc.conf.d", rcRoot, func(c *config.Config) { elsewhere(c, "/usr/local/etc/rc.conf.d/ovp_agent") }},
		{"config inside state dir", separate, func(c *config.Config) { c.StateDir = "/usr/local/etc/ovp-agent" }},
		{"state dir inside /opt/ovp-agent", separate, func(c *config.Config) { c.StateDir = "/opt/ovp-agent/state" }},
	} {
		s, rec := rcdSystem(t, nil)
		cfg := freebsdConfig()
		c.edit(cfg)
		if _, err := s.install(cfg, testExe); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: install(%q, %q): err = %v, want %q", c.name, cfg.Path, cfg.StateDir, err, c.want)
		}
		if len(rec.cmds) != 0 {
			t.Errorf("%s: ran %v before refusing", c.name, rec.cmds)
		}
		if s.exists(rcd.ScriptPath) {
			t.Errorf("%s: the rc.d script was written", c.name)
		}
	}
}

// The FreeBSD refusals belong to rc.d: a Linux service manager keeps the
// Linux rules (the test registry does not leak into other managers).
func TestFreeBSDDirsAreRCDOnly(t *testing.T) {
	setRCD(t, rcd.Service{})
	if err := checkPaths(mgrSystemd, "/etc/ovp/config.yaml", "/usr/local/etc/rc.conf.d/x"); err != nil {
		t.Errorf("systemd: %v", err)
	}
	if err := checkPaths(mgrRCD, "/etc/ovp/config.yaml", "/usr/local/etc/rc.conf.d/x"); err == nil {
		t.Error("rc.d accepted a state directory in rc.conf.d")
	}
}

// A symlinked configuration file is refused under rc.d as everywhere else.
func TestInstallRCDRefusesSymlinkedConfig(t *testing.T) {
	s, rec := rcdSystem(t, nil)
	target := s.path("/tmp/elsewhere.yaml")
	if err := os.MkdirAll(s.path("/usr/local/etc/ovp-agent"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, s.path("/usr/local/etc/ovp-agent/config.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.install(freebsdConfig(), testExe); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("err = %v, want a refusal of the symlinked config", err)
	}
	if len(rec.cmds) != 0 {
		t.Errorf("ran %v before refusing", rec.cmds)
	}
}

// --enable-docker and friends grant nothing under rc.d, and the agent does
// not run as root there: the note must say so instead of "runs as root".
func TestInstallRCDPrivilegeNote(t *testing.T) {
	s, rec := rcdSystem(t, nil)
	rec.userExists = true
	cfg := freebsdConfig()
	cfg.EnableDocker, cfg.EnableSmart, cfg.EnableJournal = true, true, true
	note, err := s.install(cfg, testExe)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(note, "only apply to systemd; under rc.d") || strings.Contains(note, "runs as root") {
		t.Errorf("note = %q", note)
	}
	script := readFile(t, s, rcd.ScriptPath)
	if strings.Contains(script, "docker") || strings.Contains(strings.ToLower(script), "operator") {
		t.Errorf("the rc.d script grants privileges:\n%s", script)
	}
}

// Under rc.d the service user owns the installed binary, as under OpenRC:
// root refuses to run it and points to the service user. FreeBSD's su has
// no -s option; -m keeps root's shell for the service user's nologin.
func TestPreflightRCD(t *testing.T) {
	const exe = "/opt/ovp-agent/ovp-agent"
	for _, c := range []struct {
		tools []string
		want  string
	}{
		{[]string{"sudo"}, "sudo -u ovp-agent " + exe + " diagnose"},
		{[]string{"doas"}, "doas -u ovp-agent " + exe + " diagnose"},
		{nil, "su -m ovp-agent -c '" + exe + " diagnose'"},
	} {
		s, rec := rcdSystem(t, c.tools)
		rec.infos = map[string]pathInfo{s.path(exe): {uid: 1001, gid: 1001, mode: 0o755}}
		_, err := s.preflight(exe, privCheck{cmd: "diagnose"})
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "service user") {
			t.Errorf("tools %q: err = %v, want advice %q", c.tools, err, c.want)
		}
		if err != nil && strings.Contains(err.Error(), "su -s") {
			t.Errorf("tools %q: FreeBSD's su has no -s: %v", c.tools, err)
		}
	}
	s, rec := rcdSystem(t, nil)
	rec.infos = map[string]pathInfo{s.path(exe): {uid: 1001, gid: 1001, mode: 0o755}}
	if _, err := s.preflight(exe, privCheck{cmd: "uninstall", needAdmin: true}); err == nil || !strings.Contains(err.Error(), "install.sh --uninstall") {
		t.Errorf("uninstall: err = %v", err)
	}
}
