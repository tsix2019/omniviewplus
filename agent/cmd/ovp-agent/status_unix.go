//go:build !windows

package main

import (
	"log/slog"

	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/agent/status"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

// agentStatus writes the status file (OVP_STATUS_FILE). Its methods are
// safe on nil, which newAgentStatus returns when no file is configured.
type agentStatus = status.Writer

func newAgentStatus(cfg *config.Config, clk clock.Clock, log *slog.Logger) *agentStatus {
	// The status file is world-readable: no query or fragment either.
	return status.New(cfg.StatusFile, meta.Version, config.HubForLog(cfg.Hub), clk, log)
}
