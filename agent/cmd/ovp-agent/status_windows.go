package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// agentStatus is a no-op on Windows: the status file is for local tools on
// routers (LuCI), and leaving agent/status out keeps the Windows binary
// within its size limit (decision P3-p).
type agentStatus struct{}

func newAgentStatus(cfg *config.Config, _ clock.Clock, log *slog.Logger) *agentStatus {
	if cfg.StatusFile != "" {
		log.Warn("status_file is not available on Windows; ignoring it", "status_file", cfg.StatusFile)
	}
	return nil
}

func (*agentStatus) Connected(int64)                     {}
func (*agentStatus) Disconnected(error)                  {}
func (*agentStatus) Reported(time.Time)                  {}
func (*agentStatus) Start(context.Context) (stop func()) { return func() {} }
