package alert

import (
	"context"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// seedRulesV3Key marks that the router default rules (phase 3 spec 2.3) were
// offered to this database. Later seed sets must use a new key.
const seedRulesV3Key = "seed.rules.v3"

func seedRulesV3() []seedRule {
	return []seedRule{
		// 60 s: a PPPoE redial does not alert.
		{"WAN down", metrics.WANUp, "<", 1, nil, 60, "critical"},
		{"WAN packet loss high", metrics.WANLossPct, ">", 20, nil, 120, "warning"},
	}
}

// SeedRulesV3 inserts the router default global rules exactly once per
// database. Rules the user edits or deletes afterwards are never restored, and
// a metric that already has a global metric rule is skipped. Names follow
// install.locale as in SeedRulesV2 (D39).
func SeedRulesV3(ctx context.Context, st *store.Store, clk clock.Clock) error {
	return seedOnce(ctx, st, clk, seedRulesV3Key, seedRulesV3())
}
