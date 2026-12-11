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
	"github.com/tsix2019/omniviewplus/internal/clock"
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
	return 0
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
