package alert

import (
	"testing"

	"github.com/tsix2019/omniviewplus/hub/store"
)

const clientMAC = "a4:83:e7:12:34:56"

// A metric rule on a per-client metric (one stored before the API refused
// them, or written straight into the database) never fires: the engine reads
// latest values through LatestLabels and LatestValue, which deny client.*.
func TestMetricRulesNeverSeeClientData(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("router", "")
	e.rule(store.AlertRule{Name: "Client download", Kind: "metric", Metric: "client.rx_bps", Label: "*", Threshold: 0})
	e.rule(store.AlertRule{Name: "Alice download", Kind: "metric", Metric: "client.rx_bps", Label: clientMAC, Threshold: 0})
	e.rule(store.AlertRule{Name: "CPU", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 50})
	e.sample(dev, "client.rx_bps", clientMAC, 1e6)
	e.sample(dev, "cpu.usage", "", 90)
	e.tick()
	firing := e.firing()
	if len(firing) != 1 || firing[0].Title != "CPU: router" {
		t.Fatalf("firing = %+v; want the CPU alert only", firing)
	}
}

// The anomaly engine's prefetch never reads a per-client series: the label
// list (LatestLabels) is empty and the baseline and current-value reads
// (HourlyAvgAt, MinuteAvgs) return nothing, even with a step in the data.
func TestAnomalyPrefetchNeverSeesClientData(t *testing.T) {
	a := newAnomEnv(t)
	a.rule(store.AlertRule{Name: "Client anomaly (any)", Kind: "anomaly", Metric: "client.rx_bps", Label: "*",
		Op: ">", Threshold: 3, DurationSec: 60})
	a.rule(store.AlertRule{Name: "Client anomaly (one)", Kind: "anomaly", Metric: "client.rx_bps", Label: clientMAC,
		Op: ">", Threshold: 3, DurationSec: 60})
	a.bump(clientMAC, anomStep, anomStep+40, 40)
	a.load("client.rx_bps", clientMAC, 0, 4*anomWeekHour, anomStep-30, anomStep+90)

	if p := a.pendingAt(anomStep-10, anomStep+30, anomStep); p != -1 {
		t.Fatalf("a client series went pending %d minutes after the step", p)
	}
	if n := len(a.all()); n != 0 {
		t.Fatalf("%d alerts on client data, want 0", n)
	}
	if a.eng.base != nil && a.eng.base.Len() != 0 {
		t.Fatalf("the baseline cache holds %d client series", a.eng.base.Len())
	}
}
