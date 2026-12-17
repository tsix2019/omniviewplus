package alert

import (
	"context"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// seedRulesV4Key marks that the container default rules (phase 6 spec 2.2)
// were offered to this database. Later seed sets must use a new key.
const seedRulesV4Key = "seed.rules.v4"

func seedRulesV4() []seedRule {
	return []seedRule{
		// 60 s: a container that is started again within a minute does not alert.
		{"Container crashed", metrics.ContainerCrashed, ">", 0, nil, 60, "critical"},
		// The agent counts the restarts of the last 10 minutes: 3 or more alert.
		{"Container restarting repeatedly", metrics.ContainerRestartsRecent, ">", 2, nil, 0, "warning"},
		{"Container unhealthy", metrics.ContainerHealth, "<", 1, nil, 60, "warning"},
	}
}

// SeedRulesV4 inserts the container default global rules exactly once per
// database. Rules the user edits or deletes afterwards are never restored, and
// a metric that already has a global metric rule is skipped. Names follow
// install.locale as in SeedRulesV2 (D39).
func SeedRulesV4(ctx context.Context, st *store.Store, clk clock.Clock) error {
	return seedOnce(ctx, st, clk, seedRulesV4Key, seedRulesV4())
}
