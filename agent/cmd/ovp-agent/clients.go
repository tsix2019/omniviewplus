package main

import (
	"github.com/tsix2019/omniviewplus/agent/collector"
	"github.com/tsix2019/omniviewplus/agent/config"
)

// setupClients hands the per-client traffic settings to the clients
// collector. Like setupDeep it must run before the first collector call:
// the collector reads its options once, at its first use, so a later call
// would leave the feature off until the agent restarts.
func setupClients(cfg *config.Config) {
	collector.SetClientsOptions(collector.ClientsOptions{Enabled: cfg.Clients, LeasesFile: cfg.ClientsLeases})
}
