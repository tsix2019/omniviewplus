package alert

import (
	"context"

	"github.com/tsix2019/omniviewplus/hub/store"
)

const seededSettingKey = "alert.defaults_seeded"

// defaultRules are the global rules written on first start.
func defaultRules(nowMS int64) []store.AlertRule {
	f := func(v float64) *float64 { return &v }
	base := func(r store.AlertRule) store.AlertRule {
		r.ScopeType, r.Op, r.RepeatSec, r.Enabled, r.CreatedAt = "global", ">", 1800, true, nowMS
		return r
	}
	return []store.AlertRule{
		base(store.AlertRule{Name: "Device offline", Kind: "offline", Label: "*", Threshold: 90, Severity: "critical"}),
		base(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90, RecoverThreshold: f(80), DurationSec: 300, Severity: "warning"}),
		base(store.AlertRule{Name: "High memory usage", Kind: "metric", Metric: "mem.usage", Label: "", Threshold: 90, RecoverThreshold: f(85), DurationSec: 300, Severity: "warning"}),
		base(store.AlertRule{Name: "Disk almost full", Kind: "metric", Metric: "disk.usage", Label: "*", Threshold: 90, RecoverThreshold: f(88), DurationSec: 60, Severity: "warning"}),
		base(store.AlertRule{Name: "Probe failed", Kind: "probe", Label: "*", Threshold: 3, Severity: "warning"}),
	}
}

// seedDefaultRules writes the default rules once. A settings flag makes it
// one-shot, so defaults a user deleted do not come back on restart.
func seedDefaultRules(ctx context.Context, st *store.Store, nowMS int64) error {
	if _, done, err := st.GetSetting(ctx, seededSettingKey); err != nil || done {
		return err
	}
	existing, err := st.ListAlertRules(ctx)
	if err != nil {
		return err
	}
	if len(existing) == 0 {
		for _, r := range defaultRules(nowMS) {
			if _, err := st.CreateAlertRule(ctx, &r); err != nil {
				return err
			}
		}
	}
	return st.SetSetting(ctx, seededSettingKey, "1")
}
