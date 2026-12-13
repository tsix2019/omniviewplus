package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"runtime"
	"time"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/installtype"
	"github.com/tsix2019/omniviewplus/internal/selfupdate"
	"github.com/tsix2019/omniviewplus/internal/updatecmd"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

// updateRun is updatecmd.Run; tests replace it.
var updateRun = updatecmd.Run

// runUpdate implements "ovp-agent update [--check] [--github-mirror URL]".
func runUpdate(args []string) int {
	fs := flag.NewFlagSet("ovp-agent update", flag.ContinueOnError)
	fs.SetOutput(stderr)
	check := fs.Bool("check", false, "only check whether a newer release exists")
	mirror := fs.String("github-mirror", os.Getenv("OVP_GITHUB_MIRROR"), "prefix for GitHub download URLs")
	force := fs.Bool("force", false, "run as root or administrator even though another account may have modified this binary")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "ovp-agent update: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	// selfupdate.Executable (in preflight) resolves the /usr/local/bin
	// symlink to the real file in /opt/ovp-agent, which is the one that must
	// be replaced. Run as root, that file is checked like for install.
	exe, ok := preflight(privCheck{cmd: "update", force: *force})
	if !ok {
		return 1
	}
	typ, manager := installType()
	return updateRun(context.Background(), updatecmd.Options{
		Binary:      "ovp-agent",
		Current:     meta.Version,
		CheckOnly:   *check,
		Enabled:     updatecmd.EnabledFromEnv(os.Getenv("OVP_UPDATE_CHECK")),
		InstallType: typ,
		UpgradeHint: upgradeHint(manager, exe),
		GitHub:      &ghrelease.Client{Repo: meta.Repo, Mirror: *mirror, HTTP: &http.Client{Timeout: 15 * time.Minute}},
		ExePath:     exe,
		GOOS:        runtime.GOOS,
		GOARCH:      runtime.GOARCH,
		Out:         stdout,
		Replace:     selfupdate.Replace,
	})
}

// upgradeHint is the command that upgrades the agent at exe with manager, or
// "". When exe is not the package manager's copy but the service's copy that
// "ovp-agent install" made from it (Windows, where the marker names the
// manager), the package manager does not touch exe: install has to copy the
// upgraded binary over it again.
func upgradeHint(manager, exe string) string {
	hint := installtype.UpgradeCommand(manager, "ovp-agent")
	if hint != "" && installtype.ManagerFromPath(exe) == "" {
		hint += "\n  then run `ovp-agent install` again as administrator to update the service"
	}
	return hint
}
