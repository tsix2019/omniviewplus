//go:build linux

package main

import (
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/user"
	"runtime"
	"strconv"

	"github.com/tsix2019/omniviewplus/agent/upgradehelper"
	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/selfupdate"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

// hasUpgradeHelper: this build has the root upgrade helper (see table).
const hasUpgradeHelper = true

func upgradeHelperCommand() command {
	return command{"upgrade-helper", "internal: run by the ovp-agent-upgrade systemd unit", runUpgradeHelper}
}

// upgradeHelperSpool is the helper's spool when the agent runs under the
// systemd unit that root writes (plan p2-07, D34); it is not a
// configuration option.
func upgradeHelperSpool() string { return os.Getenv("OVP_UPGRADE_HELPER") }

func runUpgradeHelper(args []string) int {
	return upgradeHelper(helperDeps{
		sys:        hostSystem(),
		executable: selfupdate.Executable,
		lookupUID:  lookupUID,
		run:        (*upgradehelper.Helper).Run,
	}, args)
}

// helperDeps are upgradeHelper's links to the system; tests replace them.
type helperDeps struct {
	sys        *system
	executable func() (string, error)
	lookupUID  func(name string) (int, error)
	run        func(*upgradehelper.Helper) error
}

// upgradeHelper is "ovp-agent upgrade-helper --spool <dir>", which
// ovp-agent-upgrade.service runs as root when the agent has put a request
// into the spool (see package upgradehelper). Exit codes: 2 for a usage
// error or when not run as root, 3 when this binary is not root's own, 1 when
// the spool is unusable. A refused request is not a failure: the helper
// answers it in the spool and exits 0.
func upgradeHelper(d helperDeps, args []string) int {
	fs := flag.NewFlagSet("upgrade-helper", flag.ContinueOnError)
	fs.SetOutput(stderr)
	spool := fs.String("spool", "", "the upgrade spool, <state_dir>/upgrade")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *spool == "" {
		fmt.Fprintln(stderr, "usage: ovp-agent upgrade-helper --spool <state_dir>/upgrade")
		return 2
	}
	if d.sys.euid != 0 {
		fmt.Fprintln(stderr, "ovp-agent: upgrade-helper must run as root (it is started by ovp-agent-upgrade.service)")
		return 2
	}
	// The helper exists to run only a binary that root owns, so there is no
	// --force here.
	exe, err := d.executable()
	if err != nil {
		fmt.Fprintln(stderr, "ovp-agent: cannot locate the executable:", err)
		return 3
	}
	if problem := d.sys.foreignWritable(exe); problem != "" {
		fmt.Fprintf(stderr, "ovp-agent: refusing to act as the upgrade helper: %s. It only runs from a binary that root owns in a directory only root can write; run the install command again (install.sh) to switch to the root-owned layout\n", problem)
		return 3
	}
	uid, err := d.lookupUID(serviceUser)
	if err != nil {
		fmt.Fprintf(stderr, "ovp-agent: upgrade-helper: look up the %s user: %v\n", serviceUser, err)
		return 1
	}
	h := &upgradehelper.Helper{
		Spool:      *spool,
		Owner:      uid,
		Current:    meta.Version,
		GOOS:       runtime.GOOS,
		Arch:       ghrelease.ArchName(runtime.GOARCH),
		Executable: selfupdate.Executable,
		Replace:    selfupdate.Replace,
		Pending:    selfupdate.Pending,
		Confirm:    selfupdate.Confirm,
		Rollback:   selfupdate.Rollback,
		Log:        slog.New(slog.NewTextHandler(stderr, nil)),
	}
	if err := d.run(h); err != nil {
		fmt.Fprintln(stderr, "ovp-agent: upgrade-helper:", err)
		return 1
	}
	return 0
}

func lookupUID(name string) (int, error) {
	u, err := user.Lookup(name)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(u.Uid)
}
