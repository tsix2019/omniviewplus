//go:build !linux

package main

// The root upgrade helper is Linux only (plan p2-07, D35). With the constant
// false, table and run drop every use of it, so Windows builds do not grow.
const hasUpgradeHelper = false

func upgradeHelperCommand() command { return command{} }

func upgradeHelperSpool() string { return "" }
