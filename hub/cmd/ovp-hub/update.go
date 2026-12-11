package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"time"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/installtype"
	"github.com/tsix2019/omniviewplus/internal/selfupdate"
	"github.com/tsix2019/omniviewplus/internal/updatecmd"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

// runUpdate implements "ovp-hub update [--check]". Everything except --check
// is handed to config.Load, so the command sees the same configuration as
// "ovp-hub serve" (config file, OVP_* variables, --config and friends).
func runUpdate(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	check := false
	rest := make([]string, 0, len(args))
	for _, a := range args {
		if a == "--check" || a == "-check" {
			check = true
			continue
		}
		rest = append(rest, a)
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
	return updatecmd.Run(ctx, updatecmd.Options{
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
