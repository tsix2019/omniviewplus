// Command ovp-hub is the OmniViewPlus server.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

// command is one subcommand. run returns the process exit code.
type command struct {
	name    string
	summary string
	run     func(ctx context.Context, args []string, stdout, stderr io.Writer) int
}

func commands() []command {
	return []command{
		{"serve", "start the hub (default command)", cmdServe},
		{"version", "print version and contact information", cmdVersion},
		// Commands an administrator runs by hand refuse, as root, a binary
		// that the service user may have replaced (rootcheck.go).
		{"backup", "back up the database now: ovp-hub backup [flags] <file>", rootGuarded("backup", cmdBackup)},
		{"doctor", "check data directory, database integrity and disk space", rootGuarded("doctor", cmdDoctor)},
		{"user", "account rescue: ovp-hub user [flags] reset-password|disable-totp <name>", rootGuarded("user", cmdUser)},
		{"update", "check GitHub for a newer release and upgrade this binary: ovp-hub update [--check] [flags]", rootGuarded("update", runUpdate)},
		// cmd:extend - later plans append their subcommands here
		// (plan 4: "user", plan 7: "update").
	}
}

// getenv is replaced in tests.
var getenv = os.Getenv

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	// After the first signal the default handling is restored, so a second
	// SIGINT/SIGTERM kills a shutdown that hangs.
	go func() {
		<-ctx.Done()
		stop()
	}()
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// run dispatches to a subcommand. Without one, or when the first argument is
// a flag, it runs serve.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	name := "serve"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		name, args = args[0], args[1:]
	}
	if name == "help" {
		usage(stdout)
		return 0
	}
	for _, c := range commands() {
		if c.name == name {
			return c.run(ctx, args, stdout, stderr)
		}
	}
	fmt.Fprintf(stderr, "ovp-hub: unknown command %q\n\n", name)
	usage(stderr)
	return 2
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "Usage: ovp-hub [command] [flags]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Commands:")
	for _, c := range commands() {
		fmt.Fprintf(w, "  %-9s %s\n", c.name, c.summary)
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Run as root, backup, doctor, user and update refuse a binary that another")
	fmt.Fprintln(w, "account (such as the ovp-hub service user) may modify. Run them as that user")
	fmt.Fprintln(w, "(sudo -u ovp-hub /opt/ovp-hub/ovp-hub <command>), or add --force once you")
	fmt.Fprintln(w, "have checked the file.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Flags (each can also be set by the environment variable in brackets")
	fmt.Fprintln(w, "or in <data_dir>/config.yaml; flags win over environment over file):")
	fmt.Fprint(w, config.FlagUsage())
}

// loadConfig reads flags, environment and config file. When ok is false the
// command must exit with code (help was printed or the configuration is
// invalid).
func loadConfig(args []string, stdout, stderr io.Writer) (cfg *config.Config, rest []string, code int, ok bool) {
	cfg, rest, err := config.Load(args, getenv)
	if errors.Is(err, flag.ErrHelp) {
		usage(stdout)
		return nil, nil, 0, false
	}
	if err != nil {
		fmt.Fprintf(stderr, "ovp-hub: %v\n", err)
		return nil, nil, 2, false
	}
	return cfg, rest, 0, true
}

func cmdVersion(_ context.Context, _ []string, stdout, _ io.Writer) int {
	fmt.Fprintln(stdout, strings.TrimRight(meta.VersionText("ovp-hub"), "\n"))
	return 0
}
