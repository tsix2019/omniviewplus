package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/installtype"
	"github.com/tsix2019/omniviewplus/internal/selfupdate"
	"github.com/tsix2019/omniviewplus/internal/updatecmd"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

// updateRun is updatecmd.Run; tests replace it.
var updateRun = updatecmd.Run

// runUpdate implements "ovp-hub update [--check[=bool]] [flags]". Everything
// except --check and --help is handed to config.Load, so the command sees the
// same configuration as "ovp-hub serve" (config file, OVP_* variables,
// --config and friends).
func runUpdate(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	check := false
	rest := make([]string, 0, len(args))
	for _, a := range args {
		switch {
		case a == "--check" || a == "-check":
			check = true
		case strings.HasPrefix(a, "--check=") || strings.HasPrefix(a, "-check="):
			v, err := strconv.ParseBool(a[strings.IndexByte(a, '=')+1:])
			if err != nil {
				fmt.Fprintf(stderr, "ovp-hub update: invalid value in %q: want true or false\n", a)
				return 2
			}
			check = v
		case a == "--help" || a == "-help" || a == "-h":
			updateUsage(stdout)
			return 0
		default:
			rest = append(rest, a)
		}
	}
	cfg, extra, code, ok := loadConfig(rest, stdout, stderr)
	if !ok {
		return code
	}
	if len(extra) > 0 {
		fmt.Fprintf(stderr, "ovp-hub update: unexpected argument %q\n", extra[0])
		return 2
	}
	// selfupdate.Executable resolves the /usr/local/bin symlink to the real
	// file in /opt/ovp-hub, which is the one that must be replaced.
	exe, err := selfupdate.Executable()
	if err != nil {
		fmt.Fprintln(stderr, "ovp-hub update: cannot locate the running executable:", err)
		return 1
	}
	return updateRun(ctx, updatecmd.Options{
		Binary:      "ovp-hub",
		Current:     meta.Version,
		CheckOnly:   check,
		Enabled:     cfg.Update.Check,
		InstallType: installtype.Detect(),
		GitHub:      &ghrelease.Client{Repo: meta.Repo, Mirror: cfg.Update.GitHubMirror, HTTP: &http.Client{Timeout: 15 * time.Minute}},
		ExePath:     exe,
		GOOS:        runtime.GOOS,
		GOARCH:      runtime.GOARCH,
		Out:         stdout,
		Replace:     selfupdate.Replace,
	})
}

func updateUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: ovp-hub update [--check] [flags]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Checks GitHub for a newer release and, unless --check is given, replaces")
	fmt.Fprintln(w, "this binary with it. Restart the service afterwards.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "  --check   only report whether a newer release exists (also --check=true|false)")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "The other flags are those of serve; each can also be set by the environment")
	fmt.Fprintln(w, "variable in brackets or in <data_dir>/config.yaml:")
	fmt.Fprint(w, config.FlagUsage())
}
