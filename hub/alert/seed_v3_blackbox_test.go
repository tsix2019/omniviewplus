package alert_test

import (
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// A router whose WAN is down and whose other WAN loses half its packets for
// more than two minutes trips both seeded rules.
func TestSeededWANRulesFire(t *testing.T) {
	env := newP2Env(t)
	dev := env.CreateDevice("router-1")
	firing := func() map[string]string {
		rows, err := env.Store.Reader().Query(`SELECT r.metric, a.severity FROM alerts a
			JOIN alert_rules r ON r.id = a.rule_id
			WHERE a.device_id = ? AND a.kind = 'metric' AND a.resolved_at IS NULL`, dev)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[string]string{}
		for rows.Next() {
			var m, sev string
			if err := rows.Scan(&m, &sev); err != nil {
				t.Fatal(err)
			}
			out[m] = sev
		}
		return out
	}
	env.Eventually("wan.up critical and wan.loss_pct warning firing", func() bool {
		env.Clock.Advance(10 * time.Second)
		now := env.Clock.Now().UnixMilli()
		env.Store.TouchDevice(dev, now)
		env.Store.AppendSamples([]store.SamplePoint{
			{DeviceID: dev, Metric: "wan.up", Label: "wanb", TS: now, Value: 0},
			{DeviceID: dev, Metric: "wan.loss_pct", Label: "wan:223.5.5.5", TS: now, Value: 50},
		})
		if err := env.Store.Flush(env.Ctx); err != nil {
			t.Fatal(err)
		}
		f := firing()
		return f["wan.up"] == "critical" && f["wan.loss_pct"] == "warning"
	})
}
