//go:build linux && !ovp_no_router

package main

import (
	"context"
	"log/slog"

	"github.com/tsix2019/omniviewplus/agent/collector"
	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/agent/wanping"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// setupRouter configures the router collector. It must run before any
// collector is first used. ctx is the agent's shutdown context: the WAN
// probe loop ends with it. With ping=false (diagnose) support is still
// detected, but no echo request is ever sent.
func setupRouter(ctx context.Context, cfg *config.Config, clk clock.Clock, log *slog.Logger, ping bool) error {
	targets, err := cfg.PingTargets()
	if err != nil {
		return err
	}
	collector.SetRouterOptions(collector.RouterOptions{
		Clock:   clk,
		Targets: targets,
		Pinger:  wanping.NewDevicePinger(),
		NoPing:  !ping,
		Log:     log,
		Context: ctx,
	})
	return nil
}
