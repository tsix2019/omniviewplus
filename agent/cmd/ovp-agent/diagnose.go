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
	"github.com/tsix2019/omniviewplus/proto/capability"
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
	// Also before any collector runs: the clients collector reads its
	// options once, at its first use.
	setupClients(cfg)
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
	printSamples(w, runner.Collect(ctx))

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
		case s.SnapshotKind() == capability.KindClients:
			// Users paste this output into public bug reports.
			fmt.Fprintf(w, "  %s\n", clientsSummary(data))
		default:
			printJSON(w, func() ([]byte, error) { return data, nil })
		}
	}
	// The same list as the Hello: the extension's and the probe kinds this
	// host can run (no allowlist needed to know which).
	probeRunner := probe.NewRunner(nil, clk, cfg.DockerHost, nil)
	fmt.Fprintf(w, "\ncapabilities: %s\n", orNone(append(ext.Capabilities(), probeRunner.Capabilities()...)))
	fmt.Fprintf(w, "system logs: %s\n", journalStatus(ds))
	return 0
}

// printSamples lists samples. Per-client router traffic (client.*) is only
// counted (see hiddenSample): users paste this output into public bug
// reports.
func printSamples(w io.Writer, samples []collector.Sample) {
	fmt.Fprintf(w, "\nsamples (%d):\n", len(samples))
	hidden := 0
	for _, s := range samples {
		if hiddenSample(s.Metric) {
			hidden++
			continue
		}
		name := s.Metric
		if s.Label != "" {
			name += "{" + s.Label + "}"
		}
		fmt.Fprintf(w, "  %-40s %s\n", name, strconv.FormatFloat(s.Value, 'f', -1, 64))
	}
	if hidden > 0 {
		fmt.Fprintf(w, "  %-40s %d samples, not shown (LAN device identifiers)\n", "client.*", hidden)
	}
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
