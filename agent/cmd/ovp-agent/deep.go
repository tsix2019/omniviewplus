package main

import (
	"context"
	"log/slog"

	"github.com/tsix2019/omniviewplus/agent/collector"
	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/agent/deep"
	"github.com/tsix2019/omniviewplus/agent/execx"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// deepSettings carries the v0.2 configuration keys and, since phase 5, the
// system log switch.
type deepSettings struct {
	DockerHost    string // OVP_DOCKER_HOST
	Smartctl      string // OVP_SMARTCTL
	ContainerLogs bool   // OVP_CONTAINER_LOGS
	SystemLogs    bool   // OVP_SYSTEM_LOGS
	Inline        bool   // diagnose: refresh slow collectors synchronously
}

func deepSettingsFrom(cfg *config.Config, inline bool) deepSettings {
	return deepSettings{DockerHost: cfg.DockerHost, Smartctl: cfg.Smartctl, ContainerLogs: cfg.ContainerLogs,
		SystemLogs: cfg.SystemLogs, Inline: inline}
}

// setDeepOptions is collector.SetDeepOptions; tests replace it.
var setDeepOptions = collector.SetDeepOptions

// setupDeep configures the v0.2 collectors. It must run before the first
// call to any collector (Unsupported or Collect). ctx is the agent's
// shutdown context: background refreshes stop when it ends.
func setupDeep(ctx context.Context, s deepSettings, clk clock.Clock) {
	if s.DockerHost == "" {
		s.DockerHost = config.DefaultDockerHost
	}
	setDeepOptions(collector.DeepOptions{
		Runner:     execx.Default(),
		Clock:      clk,
		DockerHost: s.DockerHost,
		Smartctl:   s.Smartctl,
		Inline:     s.Inline,
		Context:    ctx,
	})
}

// newExtension builds the snapshot/log extension. Call it after setupDeep,
// with the same shutdown context. send must never block (see
// transport.Client.Send).
func newExtension(ctx context.Context, s deepSettings, enabled []collector.Collector, send deep.Sender, clk clock.Clock, log *slog.Logger) *deep.Extension {
	if s.DockerHost == "" {
		s.DockerHost = config.DefaultDockerHost
	}
	return deep.New(deep.Options{
		Collectors:    enabled,
		Send:          send,
		Clock:         clk,
		Logs:          logBackend(s.DockerHost),
		ContainerLogs: s.ContainerLogs,
		Journal:       journalBackend(),
		SystemLogs:    s.SystemLogs,
		Logger:        log,
		Context:       ctx,
	})
}

// journalStatus describes, for diagnose, whether system logs can be served.
func journalStatus(s deepSettings) string {
	if !s.SystemLogs {
		return "disabled (set OVP_SYSTEM_LOGS=true to enable)"
	}
	b := journalBackend()
	if b == nil {
		return "not available in this build (needs the full Linux agent)"
	}
	if st, ok := b.(interface{ Status() string }); ok {
		return st.Status()
	}
	if b.Available() {
		return "available"
	}
	return "unavailable"
}
