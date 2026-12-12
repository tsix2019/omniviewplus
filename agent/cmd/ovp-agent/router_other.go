//go:build !linux || ovp_no_router

package main

import (
	"context"
	"log/slog"

	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// setupRouter does nothing: the router collector is built only on Linux
// (decision P3-a) and can be left out with -tags ovp_no_router. Outside
// Linux wan_ping_targets is neither read nor checked (decision P3-p).
func setupRouter(context.Context, *config.Config, clock.Clock, *slog.Logger, bool, func(func())) error {
	return nil
}
