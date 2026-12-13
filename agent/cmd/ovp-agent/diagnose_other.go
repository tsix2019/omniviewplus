//go:build !linux

package main

import "github.com/tsix2019/omniviewplus/agent/config"

// grantHint: the install script's grants exist only for systemd units, so on
// other systems diagnose names none (macOS launchd runs the agent as root;
// Windows has no such options), and their binaries carry no hint text.
func grantHint(string, *config.Config) string { return "" }
