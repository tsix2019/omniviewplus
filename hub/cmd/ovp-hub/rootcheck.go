package main

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/tsix2019/omniviewplus/internal/selfupdate"
	"github.com/tsix2019/omniviewplus/internal/shellquote"
)

// Root-run commands (spec 7.7).
//
// /opt/ovp-hub belongs to the ovp-hub service user so that a self-update
// can replace the binary and settle its .bak file (deploy/ovp-hub.service).
// So a compromised service could have replaced the file that "sudo ovp-hub
// update" (or user, backup, doctor) then executes as root. Run as root,
// those commands refuse a binary that is not owned by root or is writable by
// group or others, or whose directory is, and say how to run them as the
// service user instead; --force turns the refusal into a warning. This
// mirrors the agent's preflight (agent/cmd/ovp-agent). Without root nothing
// is checked: the command runs with the rights of its user, which is how
// the Docker image runs it, and how the service user runs it. Windows has
// no such check.

const (
	hubServiceUser = "ovp-hub"
	hubOwnedBinDir = "/opt/ovp-hub"
)

// pathInfo is what the check needs to know about a file or directory.
type pathInfo struct {
	uid, gid uint32
	mode     uint32 // permission bits
}

// rootCheck is the host as the check sees it; tests build their own.
type rootCheck struct {
	euid    int
	goos    string
	inspect func(path string) (pathInfo, error) // follows symlinks
	has     func(name string) bool              // is the command on PATH?
}

// hostRootCheck returns the check for this host, or nil where there is
// none. rootcheck_unix.go sets it.
var hostRootCheck func() *rootCheck

// rootGuarded wraps a command that an administrator runs by hand: it takes
// --force out of the arguments and, run as root, refuses a binary that
// another account may have modified unless --force was given.
func rootGuarded(name string, run func(ctx context.Context, args []string, stdout, stderr io.Writer) int) func(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return func(ctx context.Context, args []string, stdout, stderr io.Writer) int {
		rest, force, err := takeForce(args, name == "update")
		if err != nil {
			fmt.Fprintf(stderr, "ovp-hub %s: %v\n", name, err)
			return 2
		}
		if hostRootCheck != nil {
			if rc := hostRootCheck(); rc != nil && rc.euid == 0 {
				exe, err := selfupdate.Executable()
				if err != nil {
					fmt.Fprintf(stderr, "ovp-hub %s: cannot locate the executable: %v\n", name, err)
					return 1
				}
				warning, err := rc.check(exe, name, rest, force)
				if err != nil {
					fmt.Fprintf(stderr, "ovp-hub %s: %v\n", name, err)
					return 1
				}
				if warning != "" {
					fmt.Fprintf(stderr, "ovp-hub %s: %s\n", name, warning)
				}
			}
		}
		return run(ctx, rest, stdout, stderr)
	}
}

// check runs for a root-run command cmd (with its arguments args, for the
// advice). It returns an error that refuses the run, or with force a
// warning, when exe may have been modified by another account than root.
func (rc *rootCheck) check(exe, cmd string, args []string, force bool) (warning string, err error) {
	if rc.euid != 0 {
		return "", nil
	}
	problem := rc.foreignWritable(exe)
	if problem == "" {
		return "", nil
	}
	if force {
		return fmt.Sprintf("warning: --force: running %s as root although %s", exe, problem), nil
	}
	who := "another account"
	asService := within(exe, hubOwnedBinDir)
	if asService {
		who = fmt.Sprintf("another account (such as the %s service user, which owns %s so that the hub can update itself)", hubServiceUser, hubOwnedBinDir)
	}
	return "", fmt.Errorf("refusing to run %s as root: %s, so %s may have replaced it, and whatever it holds now would run as root. %s "+
		"If you have checked this file yourself, run the command again with --force",
		exe, problem, who, rc.rootAdvice(exe, cmd, args, asService))
}

// rootAdvice says how to run cmd without running an untrusted binary as
// root. Only the installed binary is run as the service user; any other
// file is run by the account that owns it. The command line names exe by
// its full path, because sudo's secure_path may leave out /usr/local/bin,
// where the hub's link is, and quotes every word for the shell.
func (rc *rootCheck) rootAdvice(exe, cmd string, args []string, asService bool) string {
	if !asService {
		return "Run it without root, as the account that owns the file."
	}
	line := rc.asServiceUser(shellquote.Join(append([]string{exe, cmd}, args...)...))
	if cmd == "update" {
		restart := "systemctl restart ovp-hub"
		if rc.has("sudo") {
			restart = "sudo " + restart
		}
		return fmt.Sprintf(`Run it as the service user instead: "%s", then restart the service ("%s").`, line, restart)
	}
	return fmt.Sprintf(`Run it as the service user instead: "%s".`, line)
}

// asServiceUser returns a command line that runs the shell command line cmd
// as the service user: through sudo, else su, which runs it with sh -c (the
// service user has no login shell), else doas. su comes before doas
// because root may always use su, while doas usually has no rule that
// permits root. With none of them found the su form is given. The same
// order as the agent's advice.
func (rc *rootCheck) asServiceUser(cmd string) string {
	switch {
	case rc.has("sudo"):
		return "sudo -u " + hubServiceUser + " " + cmd
	case !rc.has("su") && rc.has("doas"):
		return "doas -u " + hubServiceUser + " " + cmd
	}
	return "su -s /bin/sh " + hubServiceUser + " -c " + shellquote.Quote(cmd)
}

// foreignWritable describes why another account than root may have changed
// exe: it, or the directory it is in, is owned by another account or is
// writable by group or others. It returns "" when neither is the case.
func (rc *rootCheck) foreignWritable(exe string) string {
	for _, p := range []string{exe, filepath.Dir(exe)} {
		info, err := rc.inspect(p)
		if err != nil {
			return fmt.Sprintf("the owner of %s cannot be checked (%v)", p, err)
		}
		if info.uid != 0 {
			return fmt.Sprintf("%s is owned by uid %d, not by root", p, info.uid)
		}
		perm := info.mode & 0o777
		// On macOS a directory writable by the admin group (often
		// /usr/local/bin, through Homebrew) is accepted: members of admin
		// can become root anyway.
		if p != exe && rc.goos == "darwin" && (info.gid == 0 || info.gid == macAdminGID) && perm&0o002 == 0 {
			perm &^= 0o020
		}
		if perm&0o022 != 0 {
			return fmt.Sprintf("%s is writable by its group or others (mode %04o)", p, info.mode&0o777)
		}
	}
	return ""
}

// macAdminGID is the group id of "admin" on macOS.
const macAdminGID = 80

// within reports whether p is dir or lies below it (slash-separated paths).
func within(p, dir string) bool {
	p = filepath.ToSlash(filepath.Clean(p))
	return p == dir || strings.HasPrefix(p, dir+"/")
}

// takeForce removes --force (also -force and --force=<bool>) from args.
// An argument that is the value of the flag before it stays: every hub flag
// takes a value except --help (and, for update, --check). Nothing after
// "--" is looked at.
func takeForce(args []string, update bool) (rest []string, force bool, err error) {
	rest = []string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			rest = append(rest, args[i:]...)
			break
		}
		// Flags as the flag package reads them: one or two dashes. Anything
		// else ("---force", say) goes on and is rejected there.
		isFlag := strings.HasPrefix(a, "-")
		body := strings.TrimPrefix(strings.TrimPrefix(a, "-"), "-")
		if body == "" || strings.HasPrefix(body, "-") {
			isFlag = false
		}
		name, value, hasValue := strings.Cut(body, "=")
		if isFlag && name == "force" {
			force = true
			if hasValue {
				if force, err = strconv.ParseBool(value); err != nil {
					return nil, false, fmt.Errorf("invalid value %q for --force", value)
				}
			}
			continue
		}
		rest = append(rest, a)
		noValue := name == "help" || name == "h" || update && name == "check"
		if isFlag && !hasValue && !noValue && i+1 < len(args) {
			i++
			rest = append(rest, args[i])
		}
	}
	return rest, force, nil
}
