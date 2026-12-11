//go:build linux && !ovp_lite

package main

import (
	"github.com/tsix2019/omniviewplus/agent/deep"
	"github.com/tsix2019/omniviewplus/agent/dockerapi"
)

// logBackend returns the container log source, or nil when the configured
// host is unusable.
func logBackend(host string) deep.LogBackend {
	c, err := dockerapi.New(host)
	if err != nil {
		return nil // a nil interface, not a typed nil pointer
	}
	return c
}
