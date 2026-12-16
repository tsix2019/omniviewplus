// Package rcd is the FreeBSD rc.d service of "ovp-agent install": the
// script, and the commands that enable, start, stop and disable it. Only
// FreeBSD builds of the agent link it in (agent/cmd/ovp-agent/service_rcd.go),
// so that its code and text stay out of the router and Windows binaries,
// which sit close to their size limits. The caller checks the paths first:
// they are written into shell code unquoted.
package rcd

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/tsix2019/omniviewplus/proto/meta"
)

const (
	// Name is the rc.d service name and the rc.conf variable prefix; rc.d
	// names cannot contain "-".
	Name = "ovp_agent"
	// ScriptPath is where third-party rc.d scripts live.
	ScriptPath = "/usr/local/etc/rc.d/" + Name
)

// Service implements the agent's rc.d hooks; it has no state.
type Service struct{}

// ScriptPath returns where the rc.d script is installed.
func (Service) ScriptPath() string { return ScriptPath }

// sharedDirs are FreeBSD directories that hold other software's files, or
// are on root's PATH (/usr/local is the ports prefix): none of them may
// become the state directory, which install hands to the service user.
var sharedDirs = []string{"/var/db", "/usr/local/etc", "/usr/local/bin", "/usr/local/sbin", "/usr/local/libexec"}

// rcDirs hold what rc(8) runs or sources as root: rc.d scripts, and the
// rc.conf.d files and directories that load_rc_config reads. The state
// directory may not lie anywhere in them.
var rcDirs = []string{"/etc/rc.d", "/etc/rc.conf.d", "/usr/local/etc/rc.d", "/usr/local/etc/rc.conf.d"}

// CheckStateDir refuses a state directory that would give the service user
// FreeBSD's shared files or root's boot scripts. dir is absolute and clean
// (the caller's checkPaths); the Linux shared directories are checked there.
func (Service) CheckStateDir(dir string) error {
	if slices.Contains(sharedDirs, dir) {
		return fmt.Errorf("the state directory %s is a shared system directory; use a directory of its own such as /var/db/ovp-agent", dir)
	}
	for _, d := range rcDirs {
		if dir == d || strings.HasPrefix(dir, d+"/") {
			return fmt.Errorf("the state directory %s lies in %s, whose files rc(8) runs as root; use a directory of its own such as /var/db/ovp-agent", dir, d)
		}
	}
	return nil
}

// AddUser creates the service account with pw(8), which also creates a
// group of the same name. The account has no password and no home.
func (Service) AddUser(run func(string, ...string) error, user string) error {
	return run("pw", "useradd", "-n", user, "-c", meta.Name+" agent", "-d", "/nonexistent", "-s", "/usr/sbin/nologin")
}

// Install writes the script (mode 0755), enables the service in rc.conf
// and (re)starts it. exe runs as user; tag is its syslog tag.
func (Service) Install(write func(string, string, os.FileMode) error, run func(string, ...string) error, exe, cfgPath, user, tag string) error {
	if err := write(ScriptPath, Script(exe, cfgPath, user, tag), 0o755); err != nil {
		return err
	}
	if err := run("sysrc", Name+"_enable=YES"); err != nil {
		return err
	}
	run("service", Name, "stop") // fails when it is not running; that is fine
	return run("service", Name, "start")
}

// Remove stops the service, even one that rc.conf no longer enables, and
// removes its rc.conf variable. Both may fail; uninstall goes on regardless.
func (Service) Remove(run func(string, ...string) error) {
	run("service", Name, "onestop")
	run("sysrc", "-x", Name+"_enable")
}

// Script returns the rc.d script. daemon(8) supervises the agent: -r/-R
// restart it five seconds after it exits (the self-upgrade exits with code
// 10 and relies on that), -P writes the supervisor's pid for rc.subr (its
// process title starts with "daemon:", which check_pidfile accepts for
// procname=/usr/sbin/daemon), -u drops to user and -S/-T send the output to
// syslog. ${name}_umask (027 by default), which rc.subr applies before it
// starts the command, keeps new files from other accounts. The paths are
// written unquoted: the caller keeps them to
// characters that mean nothing to sh.
func Script(exe, cfgPath, user, tag string) string {
	return `#!/bin/sh
#
# PROVIDE: ` + Name + `
# REQUIRE: LOGIN NETWORKING
# KEYWORD: shutdown
#
# ` + meta.Name + ` agent. Enable with: sysrc ` + Name + `_enable=YES

. /etc/rc.subr

name="` + Name + `"
rcvar="` + Name + `_enable"

load_rc_config $name

: "${` + Name + `_enable:=NO}"
: "${` + Name + `_config:=` + cfgPath + `}"
: "${` + Name + `_umask:=027}"

pidfile="/var/run/${name}.pid"
command="/usr/sbin/daemon"
command_args="-r -R 5 -P ${pidfile} -u ` + user + ` -S -T ` + tag + ` ` + exe + ` run --config ${` + Name + `_config}"

run_rc_command "$1"
`
}
