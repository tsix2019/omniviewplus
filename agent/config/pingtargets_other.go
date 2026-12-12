//go:build !linux

package config

// validatePingTargets accepts any wan_ping_targets: outside Linux nothing
// reads the setting (decision P3-p), and leaving PingTargets unreferenced
// keeps it out of the binary.
func (c *Config) validatePingTargets() error { return nil }
