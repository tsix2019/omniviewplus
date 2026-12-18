// Command ovp-sim runs a fleet of simulated agents against a real hub.
//
//	ovp-sim --hub http://127.0.0.1:4399 --data-dir /var/lib/ovp-hub
//	ovp-sim --hub https://hub.example.com --enroll-token ovp_enr_...
package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/sim"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("ovp-sim", flag.ContinueOnError)
	fs.SetOutput(stderr)
	hub := fs.String("hub", "http://127.0.0.1:4399", "hub base URL")
	enroll := fs.String("enroll-token", "", "enroll token (ovp_enr_...)")
	dataDir := fs.String("data-dir", "", "hub data directory on this machine: create an enroll token directly in its database (local testing only)")
	agents := fs.Int("agents", 500, "number of simulated agents")
	interval := fs.Duration("interval", 30*time.Second, "report interval")
	duration := fs.Duration("duration", 10*time.Minute, "how long to run")
	seed := fs.Int64("seed", 1, "seed for fingerprints and values; the same seed reuses the same devices")
	names := fs.String("names", "", "comma-separated host names for the first agents (default sim-0000, sim-0001, ...)")
	platform := fs.String("platform", "", `platform the agents report (default "simulator")`)
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	clk := clock.Real()

	token := *enroll
	if token == "" {
		if *dataDir == "" {
			fmt.Fprintln(stderr, "ovp-sim: --enroll-token or --data-dir is required")
			return 2
		}
		var err error
		if token, err = createEnrollToken(ctx, *dataDir, clk); err != nil {
			fmt.Fprintf(stderr, "ovp-sim: %v\n", err)
			return 1
		}
	}

	var hostNames []string
	if *names != "" {
		hostNames = strings.Split(*names, ",")
	}
	fleet, err := sim.Dial(ctx, sim.Options{URL: sim.AgentURL(*hub), Agents: *agents, EnrollToken: token, Seed: *seed,
		Names: hostNames, Platform: *platform})
	if err != nil {
		fmt.Fprintf(stderr, "ovp-sim: %v\n", err)
		return 1
	}
	defer fleet.Close()
	fmt.Fprintf(stdout, "%d agents connected, %d samples per report, reporting every %s for %s\n",
		*agents, fleet.SamplesPerReport(), *interval, *duration)

	runCtx, cancel := context.WithTimeout(ctx, *duration)
	defer cancel()
	err = fleet.Run(runCtx, clk, *interval)
	if err == nil {
		err = fleet.Err()
	}
	st := fleet.Stats()
	fmt.Fprintf(stdout, "reports sent: %d, samples sent: %d, agents still connected: %d of %d\n",
		st.Reports, st.Samples, st.Connected, st.Agents)
	if err != nil {
		fmt.Fprintf(stderr, "ovp-sim: FAILED: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, "ok: no errors")
	return 0
}

// createEnrollToken inserts an enroll token into the hub database in dataDir.
// It works while the hub is running (SQLite WAL allows a second process).
func createEnrollToken(ctx context.Context, dataDir string, clk clock.Clock) (string, error) {
	path := filepath.Join(dataDir, "ovp.db")
	if _, err := os.Stat(path); err != nil {
		return "", fmt.Errorf("no hub database at %s", path)
	}
	st, err := store.Open(ctx, path, clk)
	if err != nil {
		return "", err
	}
	defer st.Close()
	plain, hash := ingest.NewToken(ingest.PrefixEnroll)
	err = st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO enroll_tokens(name, token_hash, grp, max_uses, created_at)
			VALUES('ovp-sim', ?, 'sim', 0, ?)`, hash, clk.Now().UnixMilli())
		return err
	})
	return plain, err
}
