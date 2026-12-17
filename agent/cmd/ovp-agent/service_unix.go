//go:build !windows

package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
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
	"github.com/tsix2019/omniviewplus/agent/deep"
	"github.com/tsix2019/omniviewplus/internal/childenv"
	"github.com/tsix2019/omniviewplus/internal/installtype"
	"github.com/tsix2019/omniviewplus/internal/selfupdate"
	"github.com/tsix2019/omniviewplus/internal/shellquote"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

const (
	serviceName  = "ovp-agent"
	serviceUser  = "ovp-agent"
	systemdUnit  = "ovp-agent.service"
	launchdLabel = "com.tsix2019.omniviewplus.agent"

	systemdUnitPath = "/etc/systemd/system/" + systemdUnit

	// The root upgrade helper of systemd installs (plan p2-07, D34): the
	// path unit watches <state_dir>/upgrade/request and starts the oneshot
	// service, which runs "ovp-agent upgrade-helper" as root.
	helperPath            = "ovp-agent-upgrade.path"
	helperService         = "ovp-agent-upgrade.service"
	helperPathUnitPath    = "/etc/systemd/system/" + helperPath
	helperServiceUnitPath = "/etc/systemd/system/" + helperService
	spoolName             = "upgrade"
	initScriptPath        = "/etc/init.d/" + serviceName
	openrcRunlevel        = "/etc/runlevels/default/" + serviceName
	launchdPlistPath      = "/Library/LaunchDaemons/" + launchdLabel + ".plist"

	// /var is a RAM disk on OpenWrt; the state file has to live on flash.
	openwrtStateDir = "/etc/ovp-agent"

	// Binary locations of spec section 7.7. Under systemd root owns the
	// directory and the binary, and upgrades go through the root helper
	// (plan p2-07, D34). Under OpenRC the directory belongs to the service
	// user, so that the self-upgrade can rename files there (D35).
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
	mgrRCD     = "rcd"
)

// rcdService is FreeBSD's rc.d service (package agent/internal/rcd). Only
// FreeBSD builds register it (service_rcd.go); elsewhere it stays nil, so
// that the rc.d code and text stay out of the router and Windows binaries.
var rcdService rcdServiceAPI

type rcdServiceAPI interface {
	ScriptPath() string
	CheckStateDir(dir string) error
	AddUser(run func(string, ...string) error, user string) error
	Install(write func(string, string, os.FileMode) error, run func(string, ...string) error, exe, cfgPath, user, tag string) error
	Remove(run func(string, ...string) error)
}

// usesOwnedDir reports whether the manager runs the agent as the dedicated
// user from /opt/ovp-agent. Under systemd root owns that directory and
// upgrades go through the root helper (D34); under OpenRC and rc.d the
// service user owns it, so that the self-upgrade can rename files there
// (D35; FreeBSD has no equivalent of the helper's path unit, preflight A11).
func usesOwnedDir(mgr string) bool {
	return mgr == mgrSystemd || mgr == mgrOpenRC || mgr == mgrRCD
}

func init() {
	installService = func(cfg *config.Config, exe string, force bool) (string, error) {
		s := hostSystem()
		s.force = force
		return s.install(cfg, exe)
	}
	uninstallService = func() (string, error) { return hostSystem().uninstall() }
	checkPrivileges = func(exe string, c privCheck) (string, error) { return hostSystem().preflight(exe, c) }
}

// system is the host as seen by the installer. Tests point root at a
// temporary directory and record the commands instead of running them.
type system struct {
	root string // prefix for every file the installer touches; "" on a real host
	goos string
	euid int
	run  func(name string, args ...string) error
	has  func(name string) bool // is the command on PATH?
	// groupExists reports whether a system group exists (the systemd unit
	// may only name existing groups).
	groupExists func(name string) bool
	// chown sets owner and group of path without following a symlink there.
	chown func(path, owner, group string) error
	// fchown sets owner and group of an open file.
	fchown func(f *os.File, owner, group string) error
	// inspect returns the owner and mode of path, following a symlink.
	inspect func(path string) (pathInfo, error)
	// inspectFile returns the owner and mode of an open file.
	inspectFile func(f *os.File) (pathInfo, error)
	// force is --force of install: placeBinary copies a binary that another
	// account may have modified.
	force bool
}

// pathInfo is what preflight needs to know about a file or directory.
type pathInfo struct {
	uid, gid uint32
	mode     os.FileMode
}

func hostSystem() *system {
	return &system{
		goos: runtime.GOOS,
		euid: os.Geteuid(),
		run: func(name string, args ...string) error {
			// No OVP_* variables: install runs with the tokens in its
			// environment, and the service tools do not need them.
			cmd := exec.Command(name, args...)
			cmd.Env = childenv.Scrub(os.Environ())
			out, err := cmd.CombinedOutput()
			if err != nil {
				return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
			}
			return nil
		},
		has: func(name string) bool {
			_, err := exec.LookPath(name)
			return err == nil
		},
		groupExists: deep.GroupExists,
		chown:       lchown,
		fchown: func(f *os.File, owner, group string) error {
			uid, gid, err := lookupIDs(owner, group)
			if err != nil {
				return err
			}
			return f.Chown(uid, gid)
		},
		inspect: func(path string) (pathInfo, error) {
			fi, err := os.Stat(path)
			if err != nil {
				return pathInfo{}, err
			}
			return infoOf(path, fi)
		},
		inspectFile: func(f *os.File) (pathInfo, error) {
			fi, err := f.Stat()
			if err != nil {
				return pathInfo{}, err
			}
			return infoOf(f.Name(), fi)
		},
	}
}

func infoOf(path string, fi os.FileInfo) (pathInfo, error) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return pathInfo{}, fmt.Errorf("%s: no owner information", path)
	}
	return pathInfo{uid: st.Uid, gid: st.Gid, mode: fi.Mode()}, nil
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

// preflight runs before install, uninstall, update and diagnose do anything
// else. install and uninstall need root. Run as root, every one of them
// refuses a binary that another account may have modified (see privCheck)
// unless --force is given: under OpenRC and rc.d (and in systemd installs of
// the old layout) the installed binary and its directory belong to the
// service user, so a compromised service could have replaced the file that
// "sudo ovp-agent" now executes. Without root,
// update and diagnose run with the rights of their user and are not checked.
// Before all that, install refuses a binary from Homebrew unless --force:
// Homebrew provides only the command-line tool (P3-k).
func (s *system) preflight(exe string, c privCheck) (warning string, err error) {
	if c.cmd == "install" && !c.force && installtype.ManagerFromPath(exe) != "" {
		return "", fmt.Errorf("refusing to install %s as a service: Homebrew provides only the command-line tool, and its files belong to the account that runs brew. "+
			"To run the agent as a service, install it with install.sh, which downloads and verifies a root-owned copy that upgrades itself. "+
			"If you have checked this file yourself, run the command again with --force", exe)
	}
	if s.euid != 0 {
		if c.needAdmin {
			return "", errors.New("managing the service needs root; run the command again with sudo")
		}
		return "", nil
	}
	problem := s.foreignWritable(exe)
	if problem == "" {
		return "", nil
	}
	if c.force {
		return fmt.Sprintf("warning: --force: running %s as root although %s", exe, problem), nil
	}
	who := "another account"
	switch s.ownedLayout(exe) {
	case mgrOpenRC, mgrRCD:
		who = fmt.Sprintf("another account (such as the %s service user, which owns %s so that the agent can upgrade itself)", serviceUser, ownedBinDir)
	case mgrSystemd:
		who = fmt.Sprintf("another account (such as the %s service user, which owns %s in installs made before the root-owned layout)", serviceUser, ownedBinDir)
	}
	return "", fmt.Errorf("refusing to run %s as root: %s, so %s may have replaced it, and whatever it holds now would run as root. %s "+
		"If you have checked this file yourself, run the command again with --force",
		exe, problem, who, s.advice(c.cmd, exe))
}

// ownedLayout returns the service manager when exe is the binary of a
// service user install: mgrOpenRC or mgrRCD, where the service user owns
// /opt/ovp-agent, or mgrSystemd, where only installs made before the
// root-owned layout are so (plan p2-07, D36). Otherwise it returns "": the
// agent runs as root under procd and launchd, and other paths are not the
// service's.
func (s *system) ownedLayout(exe string) string {
	mgr, err := s.manager()
	if err != nil || !usesOwnedDir(mgr) || !within(filepath.Clean(exe), ownedBinDir) {
		return ""
	}
	return mgr
}

// advice says how to do cmd without running an untrusted binary as root.
// Only the installed binary of a service user install is run as that user,
// who may read the config file; any other file is run by the account that
// owns it, who may not, so diagnose (which needs no token) is pointed at an
// empty configuration. Command lines name exe by its full path, because
// sudo's secure_path may leave out /usr/local/bin, and are quoted for the
// shell.
func (s *system) advice(cmd, exe string) string {
	layout := s.ownedLayout(exe)
	asService := layout == mgrOpenRC || layout == mgrRCD
	switch {
	case cmd == "uninstall":
		return `Remove the agent with "install.sh --uninstall" instead, which does not run the installed binary.`
	case layout == mgrSystemd:
		return "Run the install command again (install.sh) to switch to the root-owned layout, in which only root can change the binary; it downloads and verifies a fresh copy."
	}
	switch cmd {
	case "update":
		if asService {
			return fmt.Sprintf(`Upgrade from the panel, or run the update as the service user instead: "%s", then restart the service.`, s.asServiceUser(shellquote.Join(exe, "update")))
		}
		return "Upgrade from the panel, or run the update without root, as the account that owns the file."
	case "diagnose":
		if asService {
			return fmt.Sprintf(`Run it as the service user instead: "%s".`, s.asServiceUser(shellquote.Join(exe, "diagnose")))
		}
		return fmt.Sprintf(`Run it without root, as the account that owns the file, with an empty configuration, since other accounts may not read the config file: "%s" (add --collectors if the config file sets them). `+
			"Or copy a verified binary to a directory only root can write and run that copy.", shellquote.Join(exe, "diagnose", "--config", "/dev/null"))
	}
	return "Install with install.sh instead, which downloads and verifies a fresh copy, or copy a verified binary to a directory only root can write."
}

// asServiceUser returns a command line that runs the shell command line cmd
// as the service user: through sudo, else su, which runs it with sh -c (the
// service user has no login shell), else doas. su comes before doas
// because root may always use su, while doas usually has no rule that
// permits root. With none of them found the su form is given. FreeBSD's su
// has no -s option: -m runs root's own shell as the service user instead.
func (s *system) asServiceUser(cmd string) string {
	switch {
	case s.has("sudo"):
		return "sudo -u " + serviceUser + " " + cmd
	case !s.has("su") && s.has("doas"):
		return "doas -u " + serviceUser + " " + cmd
	case s.goos == "freebsd":
		return "su -m " + serviceUser + " -c " + shellquote.Quote(cmd)
	}
	return "su -s /bin/sh " + serviceUser + " -c " + shellquote.Quote(cmd)
}

// foreignWritable describes why another account than root may have changed
// exe: it, or the directory it is in, is owned by another account or is
// writable by group or others. It returns "" when neither is the case.
func (s *system) foreignWritable(exe string) string {
	for _, p := range []string{exe, filepath.Dir(exe)} {
		info, err := s.inspect(s.path(p))
		if err != nil {
			return fmt.Sprintf("the owner of %s cannot be checked (%v)", p, err)
		}
		if problem := s.foreignInfo(p, info, p != exe); problem != "" {
			return problem
		}
	}
	return ""
}

// foreignInfo is foreignWritable for one file or directory p. On macOS a
// directory writable by the admin group (often /usr/local/bin, through
// Homebrew) is accepted: members of admin can become root anyway.
func (s *system) foreignInfo(p string, info pathInfo, isDir bool) string {
	if info.uid != 0 {
		return fmt.Sprintf("%s is owned by uid %d, not by root", p, info.uid)
	}
	perm := info.mode.Perm()
	if isDir && s.goos == "darwin" && (info.gid == 0 || info.gid == macAdminGID) && perm&0o002 == 0 {
		perm &^= 0o020
	}
	if perm&0o022 != 0 {
		return fmt.Sprintf("%s is writable by its group or others (mode %04o)", p, info.mode.Perm())
	}
	return ""
}

// macAdminGID is the group id of "admin" on macOS.
const macAdminGID = 80

func (s *system) path(p string) string { return filepath.Join(s.root, p) }

func (s *system) exists(p string) bool {
	_, err := os.Stat(s.path(p))
	return err == nil
}

// existsL is exists without following a symlink at p.
func (s *system) existsL(p string) bool {
	_, err := os.Lstat(s.path(p))
	return err == nil
}

// manager detects the service manager. macOS and FreeBSD are recognised by
// the operating system; OpenWrt is checked before systemd and OpenRC because
// it is identified by its own marker files.
func (s *system) manager() (string, error) {
	switch {
	case s.goos == "darwin":
		return mgrLaunchd, nil
	case s.goos == "freebsd" && rcdService != nil:
		return mgrRCD, nil
	case s.exists("/etc/openwrt_release"), s.exists("/sbin/procd"):
		return mgrProcd, nil
	case s.exists("/run/systemd/system"):
		return mgrSystemd, nil
	case s.exists("/sbin/openrc-run"), s.exists("/usr/sbin/openrc-run"):
		return mgrOpenRC, nil
	}
	return "", errors.New(`no supported service manager found (systemd, OpenRC, procd, launchd, rc.d); start "ovp-agent run" from your own supervisor instead`)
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
	if brew := s.homebrewLink(localBinPath); mgr == mgrLaunchd && !s.force && brew != "" {
		return "", fmt.Errorf("%s is Homebrew's link to its ovp-agent, and the service's binary goes there; "+
			`remove it from Homebrew first ("%s"; Homebrew provides only the command-line tool), or run the command again with --force to replace the link`, localBinPath, brew)
	}
	dedicatedUser := usesOwnedDir(mgr)
	rootOwned := mgr == mgrSystemd // plan p2-07, D34-D36; OpenRC and rc.d keep the phase 1 layout (D35)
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
	switch {
	case rootOwned:
		if err := s.convertToRootOwned(exe); err != nil {
			return "", err
		}
	case dedicatedUser:
		if err := s.placeBinary(exe, bin, serviceUser, false); err != nil {
			return "", fmt.Errorf("install the binary to %s: %w", bin, err)
		}
		// Only what install made is handed over; the service creates the rest.
		if err := s.chown(s.path(ownedBinDir), serviceUser, serviceUser); err != nil {
			return "", err
		}
	default:
		if err := s.placeBinary(exe, bin, "", false); err != nil {
			return "", fmt.Errorf("install the binary to %s: %w", bin, err)
		}
	}
	// A backup left by an earlier upgrade would count as an upgrade that
	// awaits confirmation: the installed binary would roll back to it if it
	// ever failed to start (upgrade.RollBackFailedStart). The root-owned
	// layout removed it above already. Unlinking never follows a symlink.
	if !rootOwned {
		os.Remove(s.path(bin) + ".bak")
		os.Remove(s.path(bin) + ".failed")
	}
	if dedicatedUser {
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
	if rootOwned {
		if err := s.makeSpool(stateDir, filepath.Join(cfg.StateDir, spoolName)); err != nil {
			return "", err
		}
	}

	priv := deep.Privileges{Docker: cfg.EnableDocker, Smart: cfg.EnableSmart, Journal: cfg.EnableJournal}
	switch mgr {
	case mgrSystemd:
		for _, u := range []struct{ path, text string }{
			{systemdUnitPath, systemdUnitFile(exe, cfg.Path, cfg.StateDir, priv, s.groupExists)},
			{helperServiceUnitPath, helperServiceUnit(cfg.StateDir)},
			{helperPathUnitPath, helperPathUnit(cfg.StateDir)},
		} {
			if err := s.write(u.path, u.text, 0o644); err != nil {
				return "", err
			}
		}
		for _, args := range [][]string{{"daemon-reload"}, {"enable", "--now", helperPath}, {"enable", systemdUnit}, {"restart", systemdUnit}} {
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
	case mgrRCD:
		if err := rcdService.Install(s.write, s.run, exe, cfg.Path, serviceUser, serviceName); err != nil {
			return "", err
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
	note := fmt.Sprintf("ovp-agent is installed and started as a %s service; configuration: %s", mgr, cfg.Path)
	for _, n := range s.privilegeNotes(mgr, priv) {
		note += "\n" + n
	}
	return note, nil
}

// privilegeNotes explains what --enable-docker, --enable-smart and
// --enable-journal did under mgr. Only the systemd unit grants anything:
// OpenRC gets none of them (the service user would have to join the groups
// system-wide, and capabilities depend on how OpenRC was built), nor does
// rc.d (daemon(8) only drops to the service user; FreeBSD has no
// per-service grants of this kind), and procd and launchd run the agent as
// root anyway.
func (s *system) privilegeNotes(mgr string, p deep.Privileges) []string {
	if !p.Docker && !p.Smart && !p.Journal {
		return nil
	}
	var flags []string
	if p.Docker {
		flags = append(flags, "--enable-docker")
	}
	if p.Smart {
		flags = append(flags, "--enable-smart")
	}
	rootEquivalent := strings.Join(flags, " and ")
	if p.Journal {
		flags = append(flags, "--enable-journal")
	}
	opts := strings.Join(flags, " and ")
	switch mgr {
	case mgrSystemd:
	case mgrOpenRC, mgrRCD:
		name := "OpenRC"
		if mgr == mgrRCD {
			name = "rc.d"
		}
		return []string{"note: " + opts + " only apply to systemd; under " + name + " the agent runs without these grants, so containers, SMART and the system journal are reported as unsupported"}
	default:
		return []string{"note: the agent runs as root under " + mgr + ", so " + opts + " change nothing"}
	}
	var notes []string
	if rootEquivalent != "" {
		notes = append(notes, "warning: "+rootEquivalent+" make the "+serviceUser+" service user root-equivalent")
	}
	if p.Journal {
		notes = append(notes, "warning: --enable-journal lets the "+serviceUser+" service user read every system log; the hub may ask for them only with OVP_SYSTEM_LOGS=true")
		if !s.groupExists("systemd-journal") {
			notes = append(notes, "note: the systemd-journal group does not exist, so system logs stay unavailable")
		}
	}
	if p.Docker && !s.groupExists("docker") {
		notes = append(notes, "note: the docker group does not exist, so containers stay unsupported; install Docker, then run the install script again")
	}
	if p.Smart && !s.groupExists("disk") {
		notes = append(notes, "note: the disk group does not exist; smartctl gets its capabilities but may not open the disks")
	}
	return notes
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
	case mgrSystemd, mgrOpenRC, mgrRCD:
		return ownedBinPath
	case mgrProcd:
		return openwrtBinPath
	}
	return localBinPath
}

// placeBinary copies the running executable to dst unless it already is dst
// and always is false. It writes a temporary file and renames it, because a
// binary that is being executed cannot be written to. The temporary file
// gets a fresh name and is created exclusively: under OpenRC the service
// user owns /opt/ovp-agent and could have planted a symlink under any fixed
// name. A non-empty owner gets the file through its descriptor before the
// rename. The source is opened once, checked on that descriptor (see
// openSource) and copied from it. With always, a binary already at dst is
// copied too, so that root never keeps a file the service user may have
// written (review A7-2).
func (s *system) placeBinary(exe, dst, owner string, always bool) error {
	if filepath.Clean(exe) == dst && !always {
		return nil
	}
	src, err := s.openSource(exe)
	if err != nil {
		return err
	}
	defer src.Close()
	full := s.path(dst)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(full), filepath.Base(full)+".*.new")
	if err != nil {
		return err
	}
	_, werr := io.Copy(tmp, src)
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

// homebrewLink returns the command that removes what p links to when p is a
// symlink into Homebrew's tree, even a dangling one, and "" otherwise. On
// Intel Macs Homebrew links its binaries into /usr/local/bin, where the
// launchd service's binary goes.
func (s *system) homebrewLink(p string) string {
	target, err := os.Readlink(s.path(p))
	if err != nil {
		return ""
	}
	return brewUninstall(target)
}

// brewUninstall returns the command that removes the cask or formula that
// owns target, a path in Homebrew's tree (<prefix>/Caskroom/<cask>/... or
// <prefix>/Cellar/<formula>/...), or "" for any other path.
func brewUninstall(target string) string {
	if _, rest, ok := strings.Cut(target, "/Caskroom/"); ok {
		name, _, _ := strings.Cut(rest, "/")
		return shellquote.Join("brew", "uninstall", "--cask", name)
	}
	if _, rest, ok := strings.Cut(target, "/Cellar/"); ok {
		name, _, _ := strings.Cut(rest, "/")
		return shellquote.Join("brew", "uninstall", name)
	}
	return ""
}

// convertToRootOwned gives /opt/ovp-agent and the binary in it to root,
// under systemd (plan p2-07, D36). The order matters:
//  1. The directory goes to root (lchown, never through a symlink), then
//     mode 0755. From then on the service user can no longer add, remove or
//     rename entries in it, so the following steps race with nothing.
//  2. Each entry is checked with Lstat. The binary stays for step 3; the
//     leftovers of earlier upgrades and installs (regular files or symlinks
//     under names ovp-agent creates) are unlinked, which never follows a
//     link; anything else, a directory included, stops the install, as
//     root must not walk a tree the service user may still rearrange.
//  3. The binary is copied to a fresh root-owned file and renamed into
//     place, even when this is that same binary.
func (s *system) convertToRootOwned(exe string) error {
	dir := s.path(ownedBinDir)
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	if fi, err := os.Lstat(dir); err != nil {
		return err
	} else if !fi.IsDir() {
		return fmt.Errorf("%s is not a directory (%v); remove it by hand", ownedBinDir, fi.Mode().Type())
	}
	if err := s.chown(dir, "root", "root"); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		fi, err := os.Lstat(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		fileOrLink := fi.Mode().IsRegular() || fi.Mode()&os.ModeSymlink != 0
		switch {
		case name == "ovp-agent" && fileOrLink:
			// replaced in step 3
		case fileOrLink && ovpLeftover(name):
			if err := os.Remove(filepath.Join(dir, name)); err != nil {
				return err
			}
		default:
			p := filepath.Join(ownedBinDir, name)
			return fmt.Errorf("remove %s by hand; it was not created by ovp-agent. Then run the install again. %s", p, byHandHint(p))
		}
	}
	if err := s.placeBinary(exe, ownedBinPath, "root", true); err != nil {
		return fmt.Errorf("install the binary to %s: %w", ownedBinPath, err)
	}
	return nil
}

// ovpLeftover reports whether name is one that ovp-agent itself leaves in
// /opt/ovp-agent: selfupdate's backup and failed binary, the push upgrade's
// and the update command's temporary files, and placeBinary's.
func ovpLeftover(name string) bool {
	switch {
	case name == "ovp-agent.bak", name == "ovp-agent.failed",
		strings.HasPrefix(name, ".ovp-agent-upgrade-"), strings.HasPrefix(name, ".ovp-update-"):
		return true
	}
	ok, _ := filepath.Match("ovp-agent.*.new", name)
	return ok
}

// byHandHint is install.sh's by_hand_hint: how to remove a directory of the
// service user without the race of a plain rm -rf as root.
func byHandHint(dir string) string {
	return "Remove it by hand, but not with a plain rm -rf as root while processes of the " + serviceUser + " user may run: they could swap a directory in " + dir +
		" for a symlink, and rm would then delete files outside it. Either kill every process of that user (pkill -KILL -u " + serviceUser +
		", then check that pgrep -u " + serviceUser + " prints nothing) and delete it as root, or empty it as the " + serviceUser + " user and remove the empty directory as root."
}

// makeSpool creates the upgrade helper's spool <state_dir>/upgrade, mode
// 0700, for the service user. The state directory is the service user's, and
// the old agent may still be running: the spool is made and checked through
// an os.Root of the state directory, must be a directory by Lstat, and the
// directory opened must be that one; owner and mode are then changed through
// its descriptor, never through a path a symlink could redirect (review A7-1).
// name is the spool's path for messages.
func (s *system) makeSpool(stateDir, name string) error {
	root, err := os.OpenRoot(stateDir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.Mkdir(spoolName, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("create %s: %w", name, err)
	}
	lfi, err := root.Lstat(spoolName)
	if err != nil {
		return err
	}
	if !lfi.IsDir() {
		return fmt.Errorf("%s is not a directory (%v); remove it and run the install again", name, lfi.Mode().Type())
	}
	f, err := root.Open(spoolName)
	if err != nil {
		return err
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil {
		return err
	} else if !os.SameFile(lfi, fi) {
		return fmt.Errorf("%s changed while it was opened; run the install again", name)
	}
	if err := s.fchown(f, serviceUser, serviceUser); err != nil {
		return err
	}
	return f.Chmod(0o700)
}

// openSource opens exe for copying. preflight checked the path, but the file
// found there may have changed since, through a directory further up that
// another account can write; so, run as root without --force, the open file
// itself must be a regular file that root owns and only root can write.
// It is opened with O_NONBLOCK, so that a FIFO planted there is refused at
// once instead of blocking the open until someone writes to it; for the
// regular file that is then required the flag changes nothing.
func (s *system) openSource(exe string) (*os.File, error) {
	f, err := os.OpenFile(s.path(exe), os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	info, err := s.inspectFile(f)
	switch {
	case err != nil:
		err = fmt.Errorf("check %s: %w", exe, err)
	case !info.mode.IsRegular():
		err = fmt.Errorf("%s is not a regular file", exe)
	case s.euid == 0 && !s.force:
		if problem := s.foreignInfo(exe, info, false); problem != "" {
			err = fmt.Errorf("refusing to copy %s as root: %s. If you have checked this file yourself, run the command again with --force", exe, problem)
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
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
		// systemd expands % and $ even inside quotes, and OpenRC and rc.d
		// scripts are shell code; keep to characters that mean nothing to
		// either (preflight A11 for rc.d).
		if usesOwnedDir(mgr) && strings.ContainsFunc(p.path, unsafeServiceRune) {
			return fmt.Errorf("the %s path %q may only contain letters, digits and / . _ - + @ , under %s", p.what, p.path, mgr)
		}
	}
	if !usesOwnedDir(mgr) {
		return nil
	}
	// The state directory is made private to the service user, and uninstall
	// deletes /opt/ovp-agent: neither may be shared with anything else.
	if strings.Count(stateDir, "/") < 2 || sharedDirs[stateDir] {
		return fmt.Errorf("the state directory %s is a shared system directory; use a directory of its own such as %s", stateDir, config.DefaultStateDir())
	}
	if mgr == mgrRCD && rcdService != nil {
		if err := rcdService.CheckStateDir(stateDir); err != nil {
			return err
		}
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
// rc.d checks FreeBSD's itself (rcdService.CheckStateDir).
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

// removeBinary deletes the binary copy made by install, and under systemd,
// OpenRC and rc.d the whole install directory plus the symlink to it.
// os.RemoveAll works through descriptors and never follows a symlink, so a
// directory the service user still owns (OpenRC, rc.d, or a systemd install
// of the old layout) is safe to remove.
func (s *system) removeBinary(mgr string) error {
	if !usesOwnedDir(mgr) {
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
	if s.goos == "freebsd" && rcdService != nil {
		return rcdService.AddUser(s.run, serviceUser)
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
	case mgrRCD:
		file = rcdService.ScriptPath()
	}
	if !s.exists(file) {
		return "", fmt.Errorf("the ovp-agent service is not installed (%s not found)", file)
	}

	// Stopping and disabling may fail when the service is not running or not
	// enabled; removal goes on regardless.
	switch mgr {
	case mgrSystemd:
		// The helper first, so that it cannot start while the rest goes.
		if s.existsL(helperPathUnitPath) || s.existsL(helperServiceUnitPath) {
			s.run("systemctl", "disable", "--now", helperPath)
			s.run("systemctl", "stop", helperService)
			for _, p := range []string{helperPathUnitPath, helperServiceUnitPath} {
				if err := os.Remove(s.path(p)); err != nil && !errors.Is(err, fs.ErrNotExist) {
					return "", err
				}
			}
		}
		s.run("systemctl", "disable", "--now", systemdUnit)
	case mgrOpenRC:
		s.run("rc-service", serviceName, "stop")
		s.run("rc-update", "del", serviceName, "default")
	case mgrProcd:
		s.run(initScriptPath, "stop")
		s.run(initScriptPath, "disable")
	case mgrRCD:
		rcdService.Remove(s.run)
	case mgrLaunchd:
		s.run("launchctl", "bootout", "system/"+launchdLabel)
	}
	if err := os.Remove(s.path(file)); err != nil {
		return "", err
	}
	if mgr == mgrSystemd {
		s.run("systemctl", "daemon-reload")
	}
	// Homebrew's link at the launchd binary's path is Homebrew's to remove.
	if mgr == mgrLaunchd && s.homebrewLink(localBinPath) != "" {
		return "the ovp-agent service was removed; " + localBinPath + " is Homebrew's link to its ovp-agent and was left alone; the configuration file and the state directory were kept", nil
	}
	if err := s.removeBinary(mgr); err != nil {
		return "", fmt.Errorf("remove the installed binary: %w", err)
	}
	return "the ovp-agent service and its binary were removed; the configuration file, the state directory and the service user were kept", nil
}

// ---------- service definitions ----------

// systemdUnitFile returns the hardened unit. The agent only needs to read
// /proc and /sys, talk to the network and write its state directory, which
// holds the upgrade helper's spool; root owns the install directory. The
// self-upgrade's exit codes are planned restarts, so they are not logged as
// failures. The paths are written unquoted in Environment=, whose quotes
// would have to enclose the whole assignment: checkPaths keeps them to
// characters that mean nothing to systemd. The capability
// and group lines come from deep.SystemdLines: empty by default, extended
// only by the opt-in privileges p. groupExists is passed in so that the
// rendering stays pure.
func systemdUnitFile(exe, cfgPath, stateDir string, p deep.Privileges, groupExists func(string) bool) string {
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
` + strings.Join(deep.SystemdLines(p, groupExists), "\n") + `
ReadWritePaths=` + stateDir + `
Environment=OVP_UPGRADE_HELPER=` + filepath.Join(stateDir, spoolName) + `

[Install]
WantedBy=multi-user.target
`
}

// helperPathUnit returns ovp-agent-upgrade.path, which starts the helper
// when the agent has written a request. The agent writes one request per
// upgrade, confirmation or rollback, so the trigger limit (and the start
// limit of the service) only stops a service user that floods the spool or
// breaks it: it disables its own upgrades. The path unit then stays failed
// until, a minute later, "systemctl reset-failed ovp-agent-upgrade.path
// ovp-agent-upgrade.service" and "systemctl start ovp-agent-upgrade.path"
// (or a new install) start it again.
func helperPathUnit(stateDir string) string {
	return `[Unit]
Description=` + meta.Name + ` agent upgrade requests
` + helperRecovery + `
[Path]
PathExists=` + filepath.Join(stateDir, spoolName, "request") + `
Unit=` + helperService + `
TriggerLimitIntervalSec=60s
TriggerLimitBurst=10

[Install]
WantedBy=multi-user.target
`
}

// helperRecovery is written into both helper units, so that "systemctl cat"
// shows how to recover from the limits (see helperPathUnit).
const helperRecovery = `# The agent writes one request per upgrade, confirmation or rollback. If
# upgrades stop because ovp-agent-upgrade.path or .service failed with
# "trigger-limit-hit" or "start-limit-hit" (the spool was flooded or
# broken), fix the cause, wait a minute, then run:
#   systemctl reset-failed ovp-agent-upgrade.path ovp-agent-upgrade.service
#   systemctl start ovp-agent-upgrade.path
`

// helperGuard is the shell script of the helper unit's ExecStartPre=, run by
// /bin/sh: it fails unless /opt/ovp-agent is a directory and its ovp-agent a
// regular file, neither a symlink, both owned by uid 0 and writable by
// neither group nor others. It uses only sh and stat, so it works on every
// systemd host (ExecCondition= needs systemd 243; RHEL 8 has 239). It is
// written with systemd's escapes: $$ for $ and %% for %, and it contains no
// single quote, as it is single-quoted in the unit.
const helperGuard = `d=` + ownedBinDir + `; f=$$d/ovp-agent; ` +
	`for p in "$$d" "$$f"; do ` +
	`if [ -L "$$p" ]; then echo "refusing to run the upgrade helper: $$p is a symlink" >&2; exit 1; fi; ` +
	`set -- $$(stat -c "%%u %%a" "$$p"); ` +
	`if [ "$$1" != 0 ] || [ $$((0$$2 & 022)) -ne 0 ]; then echo "refusing to run the upgrade helper: $$p must belong to root and be writable only by root (owner uid $$1, mode $$2); run the install command again" >&2; exit 1; fi; ` +
	`done; [ -d "$$d" ] && [ -f "$$f" ]`

// helperServiceUnit returns ovp-agent-upgrade.service, the root oneshot that
// runs the installed, root-owned binary as the upgrade helper. Root keeps
// only CAP_DAC_OVERRIDE, to enter the service user's 0700 spool; renaming,
// linking and chmod in its own /opt/ovp-agent need no capability. It has no
// network and may write only /opt/ovp-agent and the state directory.
//
// ReadWritePaths= names the state directory, not the spool in it (decision
// D47): systemd resolves symlinks in these paths when it sets up the
// namespace, and the spool's entry belongs to the service user, who could
// swap it for a symlink to /etc and so make /etc writable for the helper.
// The state directory's own entry lies in a root-owned directory. The
// helper itself works only in the spool, which it opens without following
// links (package upgradehelper).
//
// ExecStartPre= (helperGuard) checks with a fixed system tool, before the
// agent binary runs at all, that root owns /opt/ovp-agent and the binary and
// that no one else can write them. The binary's own check cannot be relied
// on: if the directory went back to the service user while these units stay
// enabled (an older installer run again, a chown, a restored backup), the
// file run here would be the service user's.
func helperServiceUnit(stateDir string) string {
	spool := filepath.Join(stateDir, spoolName)
	return `[Unit]
Description=` + meta.Name + ` agent upgrade helper
Documentation=` + meta.RepoURL + `
StartLimitIntervalSec=60s
StartLimitBurst=10
` + helperRecovery + `
[Service]
Type=oneshot
ExecStartPre=/bin/sh -c '` + helperGuard + `'
ExecStart=` + strconv.Quote(ownedBinPath) + ` upgrade-helper --spool ` + strconv.Quote(spool) + `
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
ReadWritePaths=` + ownedBinDir + ` ` + stateDir + `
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
