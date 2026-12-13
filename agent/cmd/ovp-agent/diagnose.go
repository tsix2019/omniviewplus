package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/tsix2019/omniviewplus/agent/collector"
	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/agent/inventory"
	"github.com/tsix2019/omniviewplus/agent/probe"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/installtype"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

// diagnoseRun is diagnose; tests replace it.
var diagnoseRun = diagnose

// runDiagnose takes the flags of "run" and --force. Run as root (or as an
// administrator on Windows) it is checked like install, because it runs the
// same binary, which the service account may have replaced; it does not
// need those rights, though.
func runDiagnose(args []string) int {
	args, force, err := takeForce(args)
	if err != nil {
		fmt.Fprintln(stderr, "ovp-agent:", err)
		return 2
	}
	cfg, err := config.Load(args, os.Getenv)
	if errors.Is(err, flag.ErrHelp) {
		config.Usage(stdout)
		return 0
	}
	if err != nil {
		fmt.Fprintln(stderr, "ovp-agent:", err)
		return 2
	}
	if _, ok := preflight(privCheck{cmd: "diagnose", force: force}); !ok {
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return diagnoseRun(ctx, stdout, cfg, clock.Real())
}

// diagnose prints what the agent would report. It needs no hub and never
// contacts the network.
func diagnose(ctx context.Context, w io.Writer, cfg *config.Config, clk clock.Clock) int {
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))

	fmt.Fprintf(w, "ovp-agent %s (%s/%s)\n", meta.Version, runtime.GOOS, runtime.GOARCH)
	platform, kernel := inventory.Platform(ctx)
	fmt.Fprintf(w, "platform:   %s, kernel %s\n", platform, kernel)
	build := "full"
	if collector.Lite() {
		build = "lite"
	}
	fmt.Fprintf(w, "build:      %s\n", build)

	// Before any collector runs: the slow v0.2 collectors refresh inline here,
	// so that one run prints their data.
	ds := deepSettingsFrom(cfg, true)
	setupDeep(ctx, ds, clk)
	// diagnose never contacts the network: the router collector sends no
	// echo request.
	if err := setupRouter(ctx, cfg, clk, log, false, nil); err != nil {
		fmt.Fprintf(w, "router:     %v\n", err)
	}
	cols := collector.Enabled(cfg.Collectors)
	names := make([]string, len(cols))
	for i, c := range cols {
		names[i] = c.Name()
	}
	fmt.Fprintf(w, "collectors: %s\n", orNone(names))
	if unknown := collector.Unknown(cfg.Collectors); len(unknown) > 0 {
		fmt.Fprintf(w, "unknown collectors in %q: %s\n", cfg.Collectors, strings.Join(unknown, ", "))
	}
	runner := collector.NewRunner(cols, clk, log)
	fmt.Fprintf(w, "unsupported metrics on this platform: %s\n", orNone(runner.Unsupported()))
	ext := newExtension(ctx, ds, cols, nil, clk, log)
	fmt.Fprintln(w, "\ncollector status:")
	for _, c := range cols {
		fmt.Fprintf(w, "  %-11s %s\n", c.Name(), collectorStatus(c, cfg))
	}

	// Rates need two readings; take them one second apart.
	runner.Collect(ctx)
	select {
	case <-clk.After(time.Second):
	case <-ctx.Done():
		return 1
	}
	samples := runner.Collect(ctx)
	fmt.Fprintf(w, "\nsamples (%d):\n", len(samples))
	for _, s := range samples {
		name := s.Metric
		if s.Label != "" {
			name += "{" + s.Label + "}"
		}
		fmt.Fprintf(w, "  %-40s %s\n", name, strconv.FormatFloat(s.Value, 'f', -1, 64))
	}

	fmt.Fprintln(w, "\nhardware inventory:")
	printJSON(w, func() ([]byte, error) { return inventory.Hardware(ctx) })
	fmt.Fprintln(w, "\nnetwork addresses:")
	printJSON(w, func() ([]byte, error) { return inventory.NetInfo(ctx, "", nil) })

	for _, c := range cols {
		s, ok := c.(collector.Snapshotter)
		if !ok {
			continue
		}
		fmt.Fprintf(w, "\nsnapshot %s:\n", s.SnapshotKind())
		switch data := s.Snapshot(); {
		case !s.SnapshotSupported():
			fmt.Fprintln(w, "  not supported")
		case len(data) == 0:
			fmt.Fprintln(w, "  (none yet)")
		default:
			printJSON(w, func() ([]byte, error) { return data, nil })
		}
	}
	// The same list as the Hello: the extension's and the probe kinds this
	// host can run (no allowlist needed to know which).
	probeRunner := probe.NewRunner(nil, clk, cfg.DockerHost, nil)
	fmt.Fprintf(w, "\ncapabilities: %s\n", orNone(append(ext.Capabilities(), probeRunner.Capabilities()...)))
	return 0
}

// collectorStatus is "ok", or the unsupported metrics and why.
func collectorStatus(c collector.Collector, cfg *config.Config) string {
	unsup := c.Unsupported()
	if len(unsup) == 0 {
		return "ok"
	}
	why := "not available on this platform"
	if e, ok := c.(collector.Explainer); ok {
		if r := e.UnsupportedReason(); r != "" {
			why = r
		}
	}
	if d, ok := c.(collector.Denier); ok && d.AccessDenied() {
		if hint := grantHint(c.Name(), cfg); hint != "" {
			why += "; " + hint
		}
	}
	return fmt.Sprintf("unsupported %s: %s", strings.Join(unsup, ", "), why)
}

// systemdService reports whether the agent's service would be a systemd
// unit, the only kind --enable-docker and --enable-smart change: Linux booted
// with systemd, not the Docker install. Tests replace it. Only
// config.InstallType can say docker, so installType's package-manager lookup
// is skipped.
var systemdService = func() bool {
	if runtime.GOOS != "linux" || config.InstallType(os.Getenv) == installtype.Docker {
		return false
	}
	_, err := os.Stat("/run/systemd/system")
	return err == nil
}

// grantHint says what would give the service the rights a collector lacks.
// The grants exist only for systemd units; elsewhere (OpenRC, procd and
// launchd, which run the agent as root, Windows, Docker) it says nothing.
func grantHint(name string, cfg *config.Config) string {
	if !systemdService() {
		return ""
	}
	switch name {
	case "smart":
		if cfg.EnableSmart {
			return "the service has --enable-smart already; check that the disk devices (for NVMe the namespace devices, /dev/nvme*n*) belong to the disk group"
		}
		return "for the service, re-run the install script with --enable-smart (makes the agent root-equivalent)"
	case "containers":
		if cfg.EnableDocker {
			return "the service has --enable-docker already; check that the socket belongs to the docker group, and re-run the install script if Docker was installed after the agent"
		}
		return "for the service, re-run the install script with --enable-docker (makes the agent root-equivalent)"
	}
	return ""
}

func orNone(items []string) string {
	if len(items) == 0 {
		return "(none)"
	}
	return strings.Join(items, ", ")
}

func printJSON(w io.Writer, get func() ([]byte, error)) {
	b, err := get()
	if err != nil {
		fmt.Fprintf(w, "  error: %v\n", err)
		return
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, b, "  ", "  "); err != nil {
		fmt.Fprintf(w, "  %s\n", b)
		return
	}
	fmt.Fprintf(w, "  %s\n", pretty.Bytes())
}
