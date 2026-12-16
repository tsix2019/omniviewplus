package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/agent/state"
	"github.com/tsix2019/omniviewplus/internal/installtype"
	"github.com/tsix2019/omniviewplus/internal/selfupdate"
)

// Platform hooks; each platform file sets them in init(). nil means that
// service installation is not supported on this platform.
var (
	// installService gets --force too: it checks the file it copies again.
	installService   func(cfg *config.Config, exe string, force bool) (note string, err error)
	uninstallService func() (note string, err error)
	// checkPrivileges runs before install, uninstall, update and diagnose:
	// an error stops them, a warning is printed and they go on. nil means no
	// check.
	checkPrivileges func(exe string, c privCheck) (warning string, err error)
)

// privCheck tells checkPrivileges which command is about to run.
//
// Root (or an administrator on Windows) must not run a binary that another
// account may have modified: the service account owns the install directory
// so that it can upgrade itself (spec 7.7), so a compromised service could
// have replaced the file, and running it with full rights would hand them to
// whoever controls the service. checkPrivileges refuses such a binary unless
// force is set, in which case it warns.
type privCheck struct {
	cmd       string // "install", "uninstall", "update" or "diagnose"; selects the advice
	needAdmin bool   // the command fails without root or administrator rights
	force     bool   // --force: run a binary another account may modify anyway
}

// takeForce removes --force (also -force and --force=<bool>) from args, for
// the commands that take the flags of the configuration. An argument that is
// the value of the flag before it stays: every flag of the configuration
// takes a value except those of config.BoolFlags and --help. Nothing after
// "--" is looked at. As in the flag package, a flag has one or two leading
// dashes; anything else ("---force") is left for the configuration parser,
// which rejects it.
func takeForce(args []string) (rest []string, force bool, err error) {
	rest, force, _, err = takeBool(args, "force")
	return rest, force, err
}

// installFlags are the switches install takes besides the flags of the
// configuration. They take no value, like --force.
var installFlags = []string{"force", "enable-docker", "enable-smart", "enable-journal"}

// takeBool removes the boolean flag name (--name, -name, --name=<bool>) from
// args, as takeForce describes; set reports whether it was given at all.
func takeBool(args []string, flagName string) (rest []string, value, set bool, err error) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			rest = append(rest, args[i:]...)
			break
		}
		name, v, hasValue, isFlag := parseFlag(a)
		if isFlag && name == flagName {
			value, set = true, true
			if hasValue {
				if value, err = strconv.ParseBool(v); err != nil {
					return nil, false, false, fmt.Errorf("invalid value %q for --%s", v, flagName)
				}
			}
			continue
		}
		rest = append(rest, a)
		if isFlag && !hasValue && !noValueFlag(name) && i+1 < len(args) {
			i++
			rest = append(rest, args[i])
		}
	}
	return rest, value, set, nil
}

// parseFlag splits a flag argument ("-name", "--name", "--name=value") the
// way the flag package reads it. isFlag is false for anything else.
func parseFlag(a string) (name, value string, hasValue, isFlag bool) {
	s, ok := strings.CutPrefix(a, "-")
	if !ok {
		return "", "", false, false
	}
	s = strings.TrimPrefix(s, "-")
	if s == "" || s[0] == '-' || s[0] == '=' {
		return "", "", false, false
	}
	name, value, hasValue = strings.Cut(s, "=")
	return name, value, hasValue, true
}

// noValueFlag reports whether the configuration flag name takes no value.
func noValueFlag(name string) bool {
	return name == "help" || name == "h" || slices.Contains(installFlags, name) || slices.Contains(config.BoolFlags(), name)
}

const errUnsupported = "ovp-agent: service installation is not supported on this platform"

// runInstall writes the effective configuration to the configuration file
// and registers the agent as a system service. It takes the flags of "run".
func runInstall(args []string) int {
	args, force, err := takeForce(args)
	if err != nil {
		fmt.Fprintln(stderr, "ovp-agent:", err)
		return 2
	}
	args, docker, dockerSet, err := takeBool(args, "enable-docker")
	if err != nil {
		fmt.Fprintln(stderr, "ovp-agent:", err)
		return 2
	}
	args, smart, smartSet, err := takeBool(args, "enable-smart")
	if err != nil {
		fmt.Fprintln(stderr, "ovp-agent:", err)
		return 2
	}
	args, journal, journalSet, err := takeBool(args, "enable-journal")
	if err != nil {
		fmt.Fprintln(stderr, "ovp-agent:", err)
		return 2
	}
	cfg, err := config.Load(args, os.Getenv)
	if errors.Is(err, flag.ErrHelp) {
		config.Usage(stdout)
		installUsage(stdout)
		return 0
	}
	if err != nil {
		fmt.Fprintln(stderr, "ovp-agent:", err)
		return 2
	}
	if packageOwned("install") {
		return 1
	}
	// Without the flag the value from the configuration file stays, so a
	// re-install keeps the earlier choice.
	if dockerSet {
		cfg.EnableDocker = docker
	}
	if smartSet {
		cfg.EnableSmart = smart
	}
	if journalSet {
		cfg.EnableJournal = journal
	}
	if err := cfg.Validate(); err != nil {
		fmt.Fprintln(stderr, "ovp-agent:", err)
		return 2
	}
	if installService == nil {
		fmt.Fprintln(stderr, errUnsupported)
		return 1
	}
	exe, ok := preflight(privCheck{cmd: "install", needAdmin: true, force: force})
	if !ok {
		return 1
	}
	if !hasCredentials(cfg) {
		fmt.Fprintln(stderr, "ovp-agent: no credentials: set OVP_TOKEN, OVP_TOKEN_FILE or OVP_ENROLL_TOKEN (or pass --token, --token-file, --enroll-token)")
		return 2
	}
	note, err := installService(cfg, exe, force)
	if err != nil {
		fmt.Fprintln(stderr, "ovp-agent: install:", err)
		return 1
	}
	fmt.Fprintln(stdout, note)
	if runtime.GOOS == "windows" && (cfg.EnableDocker || cfg.EnableSmart || cfg.EnableJournal) {
		fmt.Fprintln(stdout, "note: --enable-docker, --enable-smart and --enable-journal only apply to systemd services; they change nothing on Windows")
	}
	return 0
}

// installUsage prints the switches only install takes.
func installUsage(w io.Writer) {
	fmt.Fprint(w, `
install also takes:
  -enable-docker
    	let the agent read the container runtime socket (systemd: adds the docker
    	group). Makes the agent's service user root-equivalent. Kept in the
    	configuration file
  -enable-smart
    	let smartctl read the disks (systemd: adds the disk group and
    	CAP_SYS_RAWIO, CAP_SYS_ADMIN). Makes the agent's service user
    	root-equivalent. Kept in the configuration file
  -enable-journal
    	let the agent read the system journal (systemd: adds the
    	systemd-journal group). The service user can then read every system
    	log; the hub may ask for them only with OVP_SYSTEM_LOGS=true. Kept in
    	the configuration file
  -force
    	run as root although another account may have modified this binary

To take a grant back, re-run the install script with --disable-docker,
--disable-smart or --disable-journal (or --enable-docker=false and so on): it
runs a fresh root-owned copy instead of the binary the service user may
replace.
`)
}

// preflight locates the running executable and runs checkPrivileges on it.
// It reports false after printing why the command cannot go on.
func preflight(c privCheck) (exe string, ok bool) {
	exe, err := selfupdate.Executable()
	if err != nil {
		fmt.Fprintln(stderr, "ovp-agent: cannot locate the executable:", err)
		return "", false
	}
	if checkPrivileges == nil {
		return exe, true
	}
	warning, err := checkPrivileges(exe, c)
	if err != nil {
		fmt.Fprintln(stderr, "ovp-agent:", err)
		return "", false
	}
	if warning != "" {
		fmt.Fprintln(stderr, "ovp-agent:", warning)
	}
	return exe, true
}

// hasCredentials reports whether the service would find a token source.
func hasCredentials(cfg *config.Config) bool {
	if cfg.Token != "" || cfg.TokenFile != "" || cfg.EnrollToken != "" {
		return true
	}
	st, err := state.Load(cfg.StateDir)
	return err == nil && st.TokenFor(cfg.Hub) != ""
}

func runUninstall(args []string) int {
	fs := flag.NewFlagSet("ovp-agent uninstall", flag.ContinueOnError)
	fs.SetOutput(stderr)
	force := fs.Bool("force", false, "run even though another account may have modified this binary (see the documentation)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(stderr, "ovp-agent: uninstall takes no arguments besides --force")
		return 2
	}
	if packageOwned("uninstall") {
		return 1
	}
	if uninstallService == nil {
		fmt.Fprintln(stderr, errUnsupported)
		return 1
	}
	if _, ok := preflight(privCheck{cmd: "uninstall", needAdmin: true, force: *force}); !ok {
		return 1
	}
	note, err := uninstallService()
	if err != nil {
		fmt.Fprintln(stderr, "ovp-agent: uninstall:", err)
		return 1
	}
	fmt.Fprintln(stdout, note)
	return 0
}

// detectManager is installtype.DetectManager; tests replace it.
var detectManager = installtype.DetectManager

// installType is how this agent was installed, as reported to the hub in
// Hello.install_type and used by "ovp-agent update": OVP_INSTALL_TYPE, the
// OpenWrt package's marker file or the marker a platform package (spk, QPKG)
// leaves next to the executable (config.InstallType), else "package" when a
// package manager owns the executable (a Homebrew, Scoop or WinGet path, or
// on Windows the marker next to the service's copy), else "binary".
// manager is that package manager, "" when OVP_INSTALL_TYPE or a marker
// decided.
//
// install and uninstall ask config.InstallType instead (packageOwned): a
// package manager's binary may still register a service, which runs a copy.
func installType() (typ, manager string) {
	if t := config.InstallType(os.Getenv); t != installtype.Binary {
		return t, ""
	}
	if m := detectManager(); m != "" {
		return installtype.Package, m
	}
	return installtype.Binary, ""
}

// packageOwned reports, after saying so, that a package manager installed
// this agent (OVP_INSTALL_TYPE or a package's marker file): its service and
// binary belong to the package, so install and uninstall leave them alone.
func packageOwned(cmd string) bool {
	if config.InstallType(os.Getenv) != installtype.Package {
		return false
	}
	fmt.Fprintf(stderr, "ovp-agent: %s: this agent was installed by a package manager; configure and remove it through its package (on OpenWrt: /etc/config/omniviewplus)\n", cmd)
	return true
}
