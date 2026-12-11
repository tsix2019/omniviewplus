//go:build !windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/internal/selfupdate"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

const (
	serviceName  = "ovp-agent"
	serviceUser  = "ovp-agent"
	systemdUnit  = "ovp-agent.service"
	launchdLabel = "com.tsix2019.omniviewplus.agent"

	systemdUnitPath  = "/etc/systemd/system/" + systemdUnit
	initScriptPath   = "/etc/init.d/" + serviceName
	openrcRunlevel   = "/etc/runlevels/default/" + serviceName
	launchdPlistPath = "/Library/LaunchDaemons/" + launchdLabel + ".plist"

	// /var is a RAM disk on OpenWrt; the state file has to live on flash.
	openwrtStateDir = "/etc/ovp-agent"

	// Binary locations of spec section 7.7. Under systemd and OpenRC the
	// binary lives in a directory owned by the service user, so that the
	// self-upgrade can rename files there despite the hardening.
	ownedBinDir    = "/opt/ovp-agent"
	ownedBinPath   = ownedBinDir + "/ovp-agent"
	localBinPath   = "/usr/local/bin/ovp-agent" // launchd; a symlink under systemd and OpenRC
	openwrtBinPath = "/usr/bin/ovp-agent"
)

const (
	mgrSystemd = "systemd"
	mgrOpenRC  = "openrc"
	mgrProcd   = "procd"
	mgrLaunchd = "launchd"
)

func init() {
	installService = func(cfg *config.Config, exe string) (string, error) { return hostSystem().install(cfg, exe) }
	uninstallService = func() (string, error) { return hostSystem().uninstall() }
	checkPrivileges = func(exe string) (string, error) { return hostSystem().preflight(exe) }
}

// system is the host as seen by the installer. Tests point root at a
// temporary directory and record the commands instead of running them.
type system struct {
	root string // prefix for every file the installer touches; "" on a real host
	goos string
	euid int
	run  func(name string, args ...string) error
	has  func(name string) bool // is the command on PATH?
	// chown sets owner and group of path without following a symlink there.
	chown func(path, owner, group string) error
	// fchown sets owner and group of an open file.
	fchown func(f *os.File, owner, group string) error
	// owner returns the uid that owns path.
	owner func(path string) (uint32, error)
}

func hostSystem() *system {
	return &system{
		goos: runtime.GOOS,
		euid: os.Geteuid(),
		run: func(name string, args ...string) error {
			out, err := exec.Command(name, args...).CombinedOutput()
			if err != nil {
				return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
			}
			return nil
		},
		has: func(name string) bool {
			_, err := exec.LookPath(name)
			return err == nil
		},
		chown: lchown,
		fchown: func(f *os.File, owner, group string) error {
			uid, gid, err := lookupIDs(owner, group)
			if err != nil {
				return err
			}
			return f.Chown(uid, gid)
		},
		owner: func(path string) (uint32, error) {
			fi, err := os.Stat(path)
			if err != nil {
				return 0, err
			}
			st, ok := fi.Sys().(*syscall.Stat_t)
			if !ok {
				return 0, fmt.Errorf("%s: no owner information", path)
			}
			return st.Uid, nil
		},
	}
}

// lchown changes ownership by user and group name. It never follows a symlink:
// the service user can put one wherever it may write.
func lchown(path, owner, group string) error {
	uid, gid, err := lookupIDs(owner, group)
	if err != nil {
		return err
	}
	return os.Lchown(path, uid, gid)
}

func lookupIDs(owner, group string) (uid, gid int, err error) {
	u, err := user.Lookup(owner)
	if err != nil {
		return 0, 0, err
	}
	g, err := user.LookupGroup(group)
	if err != nil {
		return 0, 0, err
	}
	if uid, err = strconv.Atoi(u.Uid); err != nil {
		return 0, 0, err
	}
	if gid, err = strconv.Atoi(g.Gid); err != nil {
		return 0, 0, err
	}
	return uid, gid, nil
}

// preflight runs before install and uninstall do anything else. Besides
// requiring root it warns when root is about to run a binary that someone
// else can modify: under systemd and OpenRC the installed binary and its
// directory belong to the service user, so a compromised service could have
// replaced the file that "sudo ovp-agent" now executes.
func (s *system) preflight(exe string) (warning string, err error) {
	if s.euid != 0 {
		return "", errors.New("managing the service needs root; run the command again with sudo")
	}
	for _, p := range []string{exe, filepath.Dir(exe)} {
		if uid, err := s.owner(s.path(p)); err == nil && uid != 0 {
			return fmt.Sprintf("warning: running %s as root although %s is not owned by root, so another account "+
				"(such as the %s service user) may have modified it; prefer a freshly downloaded copy, e.g. through install.sh", exe, p, serviceUser), nil
		}
	}
	return "", nil
}

func (s *system) path(p string) string { return filepath.Join(s.root, p) }

func (s *system) exists(p string) bool {
	_, err := os.Stat(s.path(p))
	return err == nil
}

// manager detects the service manager. OpenWrt is checked before systemd and
// OpenRC because it is identified by its own marker files.
func (s *system) manager() (string, error) {
	switch {
	case s.goos == "darwin":
		return mgrLaunchd, nil
	case s.exists("/etc/openwrt_release"), s.exists("/sbin/procd"):
		return mgrProcd, nil
	case s.exists("/run/systemd/system"):
		return mgrSystemd, nil
	case s.exists("/sbin/openrc-run"), s.exists("/usr/sbin/openrc-run"):
		return mgrOpenRC, nil
	}
	return "", errors.New(`no supported service manager found (systemd, OpenRC, procd, launchd); start "ovp-agent run" from your own supervisor instead`)
}

func (s *system) write(p, content string, mode os.FileMode) error {
	full := s.path(p)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(full, []byte(content), mode); err != nil {
		return err
	}
	return os.Chmod(full, mode) // WriteFile keeps the mode of an existing file
}

func (s *system) install(cfg *config.Config, exe string) (string, error) {
	if s.euid != 0 {
		return "", errors.New("installing a service needs root; run the command again with sudo")
	}
	mgr, err := s.manager()
	if err != nil {
		return "", err
	}
	dedicatedUser := mgr == mgrSystemd || mgr == mgrOpenRC
	if mgr == mgrProcd && cfg.StateDir == config.DefaultStateDir() {
		cfg.StateDir = openwrtStateDir
	}
	if err := checkPaths(mgr, cfg.Path, cfg.StateDir); err != nil {
		return "", err
	}
	// Saving through a symlink would write the token wherever it points.
	if fi, err := os.Lstat(s.path(cfg.Path)); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("the configuration file %s is a symlink; replace it with a regular file or pass the target with --config", cfg.Path)
	}
	if dedicatedUser {
		if err := s.ensureUser(); err != nil {
			return "", fmt.Errorf("create the %s user: %w", serviceUser, err)
		}
	}

	// Binary: copy ourselves to the location the service runs from.
	bin := binaryPath(mgr)
	binOwner := ""
	if dedicatedUser {
		binOwner = serviceUser
	}
	if err := s.placeBinary(exe, bin, binOwner); err != nil {
		return "", fmt.Errorf("install the binary to %s: %w", bin, err)
	}
	if dedicatedUser {
		// Only what install made is handed over; the service creates the rest.
		if err := s.chown(s.path(ownedBinDir), serviceUser, serviceUser); err != nil {
			return "", err
		}
		if err := s.link(ownedBinPath, localBinPath); err != nil {
			return "", err
		}
	}
	exe = bin

	// Configuration and state directory.
	cfgFile := s.path(cfg.Path)
	if err := cfg.Save(cfgFile); err != nil {
		return "", err
	}
	// Missing parents of a custom state directory are ordinary directories;
	// only the state directory itself is private.
	stateDir := s.path(cfg.StateDir)
	if err := os.MkdirAll(filepath.Dir(stateDir), 0o755); err != nil {
		return "", err
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return "", err
	}
	if dedicatedUser {
		// The file holds a token: root owns it, the service group may read it.
		if err := os.Chmod(cfgFile, 0o640); err != nil {
			return "", err
		}
		if err := s.chown(cfgFile, "root", serviceUser); err != nil {
			return "", err
		}
		// The state directory holds the device token; only the service enters it.
		if err := os.Chmod(stateDir, 0o700); err != nil {
			return "", err
		}
		if err := s.chown(stateDir, serviceUser, serviceUser); err != nil {
			return "", err
		}
		if err := s.handOverStateFiles(stateDir); err != nil {
			return "", err
		}
	}

	switch mgr {
	case mgrSystemd:
		if err := s.write(systemdUnitPath, systemdUnitFile(exe, cfg.Path, cfg.StateDir), 0o644); err != nil {
			return "", err
		}
		for _, args := range [][]string{{"daemon-reload"}, {"enable", systemdUnit}, {"restart", systemdUnit}} {
			if err := s.run("systemctl", args...); err != nil {
				return "", err
			}
		}
	case mgrOpenRC:
		if err := s.write(initScriptPath, openrcScript(exe, cfg.Path), 0o755); err != nil {
			return "", err
		}
		if !s.exists(openrcRunlevel) {
			if err := s.run("rc-update", "add", serviceName, "default"); err != nil {
				return "", err
			}
		}
		if err := s.run("rc-service", serviceName, "restart"); err != nil {
			return "", err
		}
	case mgrProcd:
		if err := s.write(initScriptPath, procdScript(exe, cfg.Path), 0o755); err != nil {
			return "", err
		}
		for _, action := range []string{"enable", "restart"} {
			if err := s.run(initScriptPath, action); err != nil {
				return "", err
			}
		}
	case mgrLaunchd:
		if err := s.write(launchdPlistPath, launchdPlist(exe, cfg.Path), 0o644); err != nil {
			return "", err
		}
		s.run("launchctl", "bootout", "system/"+launchdLabel) // fails when not loaded yet; that is fine
		if err := s.run("launchctl", "bootstrap", "system", launchdPlistPath); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("ovp-agent is installed and started as a %s service; configuration: %s", mgr, cfg.Path), nil
}

// stateFiles are the files agent/state keeps in the state directory.
var stateFiles = []string{"state.json", "machine-id"}

// handOverStateFiles gives the service user the state files that a run as
// root may have left behind, so that the service can read its token. The
// service user owns the directory and could have put a symlink, a FIFO or a
// hard link to a foreign file there, so each file is opened without
// following symlinks or blocking, checked on the descriptor to be a regular
// file with a single link, and changed only through that descriptor.
func (s *system) handOverStateFiles(stateDir string) error {
	for _, name := range stateFiles {
		f, err := os.OpenFile(filepath.Join(stateDir, name), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if err != nil {
			continue
		}
		err = s.handOver(f)
		f.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *system) handOver(f *os.File) error {
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !fi.Mode().IsRegular() || !ok || uint64(st.Nlink) != 1 {
		return nil
	}
	if err := s.fchown(f, serviceUser, serviceUser); err != nil {
		return err
	}
	return f.Chmod(0o600)
}

// binaryPath is where the service binary lives under the given manager.
func binaryPath(mgr string) string {
	switch mgr {
	case mgrSystemd, mgrOpenRC:
		return ownedBinPath
	case mgrProcd:
		return openwrtBinPath
	}
	return localBinPath
}

// placeBinary copies the running executable to dst unless it already is dst.
// It writes a temporary file and renames it, because a binary that is being
// executed cannot be written to. The temporary file gets a fresh name and is
// created exclusively: the service user owns /opt/ovp-agent and could have
// planted a symlink under any fixed name. A non-empty owner gets the file
// through its descriptor before the rename.
func (s *system) placeBinary(exe, dst, owner string) error {
	if filepath.Clean(exe) == dst {
		return nil
	}
	data, err := os.ReadFile(s.path(exe))
	if err != nil {
		return err
	}
	full := s.path(dst)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(full), filepath.Base(full)+".*.new")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	var oerr error
	if owner != "" {
		oerr = s.fchown(tmp, owner, owner)
	}
	if err := errors.Join(werr, oerr, tmp.Chmod(0o755), tmp.Sync(), tmp.Close()); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), full); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

// checkPaths refuses configuration and state paths that would change meaning
// inside a service definition or hand the wrong files to the service user.
// The paths are the only values from the configuration that reach the
// service definitions and the chown commands; hub, name and tokens never do.
func checkPaths(mgr, cfgPath, stateDir string) error {
	for _, p := range []struct{ what, path string }{{"configuration file", cfgPath}, {"state directory", stateDir}} {
		if !filepath.IsAbs(p.path) || filepath.Clean(p.path) != p.path {
			return fmt.Errorf("the %s path %q must be absolute and clean", p.what, p.path)
		}
		if !utf8.ValidString(p.path) || strings.ContainsFunc(p.path, unicode.IsControl) {
			return fmt.Errorf("the %s path %q contains control characters", p.what, p.path)
		}
		// systemd expands % and $ even inside quotes, and OpenRC scripts are
		// shell code; keep to characters that mean nothing to either.
		if (mgr == mgrSystemd || mgr == mgrOpenRC) && strings.ContainsFunc(p.path, unsafeServiceRune) {
			return fmt.Errorf("the %s path %q may only contain letters, digits and / . _ - + @ , under %s", p.what, p.path, mgr)
		}
	}
	if mgr != mgrSystemd && mgr != mgrOpenRC {
		return nil
	}
	// The state directory is made private to the service user, and uninstall
	// deletes /opt/ovp-agent: neither may be shared with anything else.
	if strings.Count(stateDir, "/") < 2 || sharedDirs[stateDir] {
		return fmt.Errorf("the state directory %s is a shared system directory; use a directory of its own such as %s", stateDir, config.DefaultStateDir())
	}
	if within(cfgPath, stateDir) || within(cfgPath, ownedBinDir) || within(stateDir, ownedBinDir) || within(ownedBinDir, stateDir) {
		return fmt.Errorf("the configuration file %s, the state directory %s and %s must be separate", cfgPath, stateDir, ownedBinDir)
	}
	return nil
}

func unsafeServiceRune(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		return false
	}
	return !strings.ContainsRune("/._-+@,", r)
}

// within reports whether p is dir or lies below it.
func within(p, dir string) bool { return p == dir || strings.HasPrefix(p, dir+"/") }

// sharedDirs are two-level directories that hold other software's files.
var sharedDirs = map[string]bool{
	"/var/lib": true, "/var/cache": true, "/var/log": true, "/var/tmp": true, "/var/run": true,
	"/usr/bin": true, "/usr/sbin": true, "/usr/lib": true, "/usr/local": true, "/usr/share": true,
	"/etc/init.d": true, "/etc/systemd": true, "/run/user": true,
}

// link makes linkName a symlink to target, replacing whatever is there (the
// install script may have put a regular file at linkName).
func (s *system) link(target, linkName string) error {
	full := s.path(linkName)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	if err := os.Remove(full); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Symlink(target, full)
}

// removeBinary deletes the binary copy made by install, and under systemd
// and OpenRC the whole service-owned directory plus the symlink to it.
func (s *system) removeBinary(mgr string) error {
	if mgr != mgrSystemd && mgr != mgrOpenRC {
		err := os.Remove(s.path(binaryPath(mgr)))
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if fi, err := os.Lstat(s.path(localBinPath)); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		if err := os.Remove(s.path(localBinPath)); err != nil {
			return err
		}
	}
	return os.RemoveAll(s.path(ownedBinDir))
}

// ensureUser creates the unprivileged service account if it is missing.
func (s *system) ensureUser() error {
	if s.run("id", "-u", serviceUser) == nil {
		return nil
	}
	if s.has("useradd") {
		return s.run("useradd", "--system", "--user-group", "--no-create-home",
			"--home-dir", "/nonexistent", "--shell", "/usr/sbin/nologin", serviceUser)
	}
	// BusyBox (Alpine and other small systems).
	if err := s.run("addgroup", "-S", serviceUser); err != nil {
		return err
	}
	return s.run("adduser", "-S", "-D", "-H", "-h", "/nonexistent", "-s", "/sbin/nologin", "-G", serviceUser, serviceUser)
}

func (s *system) uninstall() (string, error) {
	if s.euid != 0 {
		return "", errors.New("removing a service needs root; run the command again with sudo")
	}
	mgr, err := s.manager()
	if err != nil {
		return "", err
	}
	file := initScriptPath
	switch mgr {
	case mgrSystemd:
		file = systemdUnitPath
	case mgrLaunchd:
		file = launchdPlistPath
	}
	if !s.exists(file) {
		return "", fmt.Errorf("the ovp-agent service is not installed (%s not found)", file)
	}

	// Stopping and disabling may fail when the service is not running or not
	// enabled; removal goes on regardless.
	switch mgr {
	case mgrSystemd:
		s.run("systemctl", "disable", "--now", systemdUnit)
	case mgrOpenRC:
		s.run("rc-service", serviceName, "stop")
		s.run("rc-update", "del", serviceName, "default")
	case mgrProcd:
		s.run(initScriptPath, "stop")
		s.run(initScriptPath, "disable")
	case mgrLaunchd:
		s.run("launchctl", "bootout", "system/"+launchdLabel)
	}
	if err := os.Remove(s.path(file)); err != nil {
		return "", err
	}
	if mgr == mgrSystemd {
		s.run("systemctl", "daemon-reload")
	}
	if err := s.removeBinary(mgr); err != nil {
		return "", fmt.Errorf("remove the installed binary: %w", err)
	}
	return "the ovp-agent service and its binary were removed; the configuration file, the state directory and the service user were kept", nil
}

// ---------- service definitions ----------

// systemdUnitFile returns the hardened unit. The agent only needs to read
// /proc and /sys, talk to the network, write its state directory and, for
// the self-upgrade, its own install directory. The self-upgrade's exit codes
// are planned restarts, so they are not logged as failures.
func systemdUnitFile(exe, cfgPath, stateDir string) string {
	return `[Unit]
Description=` + meta.Name + ` agent
Documentation=` + meta.RepoURL + `
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=` + serviceUser + `
Group=` + serviceUser + `
ExecStart=` + strconv.Quote(exe) + ` run --config ` + strconv.Quote(cfgPath) + `
Restart=always
RestartSec=5
SuccessExitStatus=` + strconv.Itoa(selfupdate.ExitRestart) + ` ` + strconv.Itoa(selfupdate.ExitRolledBack) + `
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=read-only
PrivateTmp=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectControlGroups=yes
RestrictSUIDSGID=yes
RestrictNamespaces=yes
RestrictRealtime=yes
LockPersonality=yes
MemoryDenyWriteExecute=yes
SystemCallArchitectures=native
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX AF_NETLINK
CapabilityBoundingSet=
AmbientCapabilities=
ReadWritePaths=` + ownedBinDir + ` ` + stateDir + `

[Install]
WantedBy=multi-user.target
`
}

// openrcScript returns the OpenRC service script. supervise-daemon restarts
// the agent when it exits, which the self-upgrade relies on. Paths with
// shell syntax are refused by checkPaths.
func openrcScript(exe, cfgPath string) string {
	return `#!/sbin/openrc-run

name="` + serviceName + `"
description="` + meta.Name + ` agent"
supervisor="supervise-daemon"
command="` + exe + `"
command_args="run --config ` + cfgPath + `"
command_user="` + serviceUser + `:` + serviceUser + `"
respawn_delay=5
respawn_max=0

depend() {
	need net
	use dns
}
`
}

// procdScript returns the OpenWrt init script. "respawn 3600 5 0" restarts
// the agent five seconds after any exit, without a retry limit.
func procdScript(exe, cfgPath string) string {
	return `#!/bin/sh /etc/rc.common
# ` + meta.Name + ` agent

USE_PROCD=1
START=95
STOP=10

start_service() {
	procd_open_instance
	procd_set_param command ` + shQuote(exe) + ` run --config ` + shQuote(cfgPath) + `
	procd_set_param respawn 3600 5 0
	procd_set_param stdout 1
	procd_set_param stderr 1
	procd_close_instance
}
`
}

func launchdPlist(exe, cfgPath string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + launchdLabel + `</string>
	<key>ProgramArguments</key>
	<array>
		<string>` + xmlEscape(exe) + `</string>
		<string>run</string>
		<string>--config</string>
		<string>` + xmlEscape(cfgPath) + `</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>ThrottleInterval</key>
	<integer>5</integer>
	<key>StandardErrorPath</key>
	<string>/var/log/ovp-agent.log</string>
</dict>
</plist>
`
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

var xmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

func xmlEscape(s string) string { return xmlEscaper.Replace(s) }
