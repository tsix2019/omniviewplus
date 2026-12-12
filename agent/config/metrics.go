package config

import (
	"fmt"
	"net"
	"strconv"
)

// validateMetricsListen checks OVP_METRICS_LISTEN: empty (no listener) or host:port.
func validateMetricsListen(addr string) error {
	if addr == "" {
		return nil
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("metrics_listen: %w", err)
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("metrics_listen: invalid port %q", port)
	}
	return nil
}
