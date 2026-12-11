package alert_test

import (
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// At 96% quota both seeded global rules (warning > 80, critical > 95) must fire.
// This proves three things at once: the engine seeds the v0.3 rules at startup,
// it evaluates every rule of the most specific scope level (phase-1 spec 9.1),
// and hub-written derived metrics are evaluated like agent metrics.
func TestSeededQuotaRulesBothFire(t *testing.T) {
	env := newP2Env(t)
	dev := env.CreateDevice("vps-1")

	firing := func() (warning, critical int) {
		rows, err := env.Store.Reader().Query(
			`SELECT severity FROM alerts WHERE device_id = ? AND kind = 'metric' AND resolved_at IS NULL`, dev)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var sev string
			if err := rows.Scan(&sev); err != nil {
				t.Fatal(err)
			}
			switch sev {
			case "warning":
				warning++
			case "critical":
				critical++
			}
		}
		return warning, critical
	}

	env.Eventually("one warning and one critical quota alert firing", func() bool {
		// Each round: move the fake clock one evaluation period ahead and refresh
		// the sample so it never counts as stale.
		env.Clock.Advance(10 * time.Second)
		now := env.Clock.Now().UnixMilli()
		env.Store.TouchDevice(dev, now)
		env.Store.AppendSamples([]store.SamplePoint{{DeviceID: dev, Metric: "traffic.quota_pct", TS: now, Value: 96}})
		if err := env.Store.Flush(env.Ctx); err != nil {
			t.Fatal(err)
		}
		w, c := firing()
		return w == 1 && c == 1
	})
}
