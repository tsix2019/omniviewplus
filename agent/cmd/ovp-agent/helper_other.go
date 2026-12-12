//go:build !linux

package main

// platformCommands are the subcommands only some builds have: the upgrade
// helper exists on Linux only (plan p2-07, D35).
func platformCommands() []command { return nil }
