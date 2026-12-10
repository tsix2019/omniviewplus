package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/agent/state"
	"github.com/tsix2019/omniviewplus/internal/selfupdate"
)

// Platform hooks; each platform file sets them in init(). nil means that
// service installation is not supported on this platform.
var (
	installService   func(cfg *config.Config, exe string) (note string, err error)
	uninstallService func() (note string, err error)
	// checkPrivileges runs before install and uninstall: an error stops them
	// (not root), a warning is printed and they go on. nil means no check.
	checkPrivileges func(exe string) (warning string, err error)
)

const errUnsupported = "ovp-agent: service installation is not supported on this platform"

// runInstall writes the effective configuration to the configuration file
// and registers the agent as a system service. It takes the flags of "run".
func runInstall(args []string) int {
	cfg, err := config.Load(args, os.Getenv)
	if errors.Is(err, flag.ErrHelp) {
		config.Usage(stdout)
		return 0
	}
	if err != nil {
		fmt.Fprintln(stderr, "ovp-agent:", err)
		return 2
	}
	if err := cfg.Validate(); err != nil {
		fmt.Fprintln(stderr, "ovp-agent:", err)
		return 2
	}
	if installService == nil {
		fmt.Fprintln(stderr, errUnsupported)
		return 1
	}
	exe, ok := preflight()
	if !ok {
		return 1
	}
	if !hasCredentials(cfg) {
		fmt.Fprintln(stderr, "ovp-agent: no credentials: set OVP_TOKEN, OVP_TOKEN_FILE or OVP_ENROLL_TOKEN (or pass --token, --token-file, --enroll-token)")
		return 2
	}
	note, err := installService(cfg, exe)
	if err != nil {
		fmt.Fprintln(stderr, "ovp-agent: install:", err)
		return 1
	}
	fmt.Fprintln(stdout, note)
	return 0
}

// preflight locates the running executable and runs checkPrivileges on it.
// It reports false after printing why the command cannot go on.
func preflight() (exe string, ok bool) {
	exe, err := selfupdate.Executable()
	if err != nil {
		fmt.Fprintln(stderr, "ovp-agent: cannot locate the executable:", err)
		return "", false
	}
	if checkPrivileges == nil {
		return exe, true
	}
	warning, err := checkPrivileges(exe)
	if err != nil {
		fmt.Fprintln(stderr, "ovp-agent:", err)
		return "", false
	}
	if warning != "" {
		fmt.Fprintln(stderr, "ovp-agent:", warning)
	}
	return exe, true
}

// hasCredentials reports whether the service would find a token source.
func hasCredentials(cfg *config.Config) bool {
	if cfg.Token != "" || cfg.TokenFile != "" || cfg.EnrollToken != "" {
		return true
	}
	st, err := state.Load(cfg.StateDir)
	return err == nil && st.TokenFor(cfg.Hub) != ""
}

func runUninstall(args []string) int {
	if len(args) > 0 {
		fmt.Fprintln(stderr, "ovp-agent: uninstall takes no arguments")
		return 2
	}
	if uninstallService == nil {
		fmt.Fprintln(stderr, errUnsupported)
		return 1
	}
	if _, ok := preflight(); !ok {
		return 1
	}
	note, err := uninstallService()
	if err != nil {
		fmt.Fprintln(stderr, "ovp-agent: uninstall:", err)
		return 1
	}
	fmt.Fprintln(stdout, note)
	return 0
}
