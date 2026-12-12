// Command ovp-agent is the OmniViewPlus collection agent.
package main

import (
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"
)

// Output streams; tests replace them.
var (
	stdout io.Writer = os.Stdout
	stderr io.Writer = os.Stderr
)

type command struct {
	name    string
	summary string
	run     func(args []string) int // args without the subcommand name; returns the exit code
}

// table is the dispatch table. To add a subcommand, add one line here.
func table() []command {
	cmds := []command{
		{"run", "run in the foreground (default)", runAgent},
		{"version", "print version and contact information", runVersion},
		{"install", "write the configuration file and register the agent as a system service", runInstall},
		{"uninstall", "remove the system service (configuration and state are kept)", runUninstall},
		{"diagnose", "print one reading of every collector and what this platform lacks", runDiagnose},
		{"update", "check GitHub for a newer release and upgrade this binary: ovp-agent update [--check] [--github-mirror URL]", runUpdate},
	}
	// Linux only (plan p2-07, D35). The constant keeps it, and the
	// upgrade helper behind it, out of other builds entirely.
	if hasUpgradeHelper {
		cmds = append(cmds, upgradeHelperCommand())
	}
	return cmds
}

// dispatch runs the subcommand named by args[0]. Without a subcommand, or
// when the first argument is a flag, it runs "run".
func dispatch(args []string) int {
	name := "run"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		name, args = args[0], args[1:]
	}
	if name == "help" {
		usage(stdout)
		return 0
	}
	for _, c := range table() {
		if c.name == name {
			return c.run(args)
		}
	}
	fmt.Fprintf(stderr, "ovp-agent: unknown command %q\n\n", name)
	usage(stderr)
	return 2
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "Usage: ovp-agent <command> [flags]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Commands:")
	for _, c := range table() {
		fmt.Fprintf(w, "  %-10s %s\n", c.name, c.summary)
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, `Run "ovp-agent run --help" for the configuration flags.`)
}

func main() {
	// The agent's heap is tiny; collecting more often keeps resident memory
	// low on small routers at a negligible CPU cost.
	debug.SetGCPercent(50)
	os.Exit(dispatch(os.Args[1:]))
}
