package config

// validatePingTargets checks wan_ping_targets. Only Linux has the WAN
// prober that reads it (decision P3-p).
func (c *Config) validatePingTargets() error {
	_, err := c.PingTargets()
	return err
}
