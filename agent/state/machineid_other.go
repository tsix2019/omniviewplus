//go:build !linux && !windows && !darwin && !freebsd

package state

func machineID() string { return "" }
