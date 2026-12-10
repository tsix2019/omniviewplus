//go:build !linux && !windows && !darwin

package state

func machineID() string { return "" }
