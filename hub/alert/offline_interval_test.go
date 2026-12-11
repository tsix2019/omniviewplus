package alert

import (
	"reflect"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// With a long report interval the gap between two reports is longer than
// the default 90s offline threshold. The effective threshold is at least
// three report intervals, so healthy devices do not flap offline.
func TestOfflineThresholdScalesWithReportInterval(t *testing.T) {
	e := newEngEnv(t)
	e.eng.SetReportInterval(120 * time.Second)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "Device offline", Kind: "offline", Label: "*", Threshold: 90, Severity: "critical"})
	e.clk.Advance(120 * time.Second) // past the startup grace

	e.setLastSeen(dev, e.clk.Now().UnixMilli()-150_000) // one report a little late
	e.tick()
	if n := len(e.firing()); n != 0 {
		t.Fatalf("%d firing after a 150s gap at a 120s interval; want 0", n)
	}
	e.setLastSeen(dev, e.clk.Now().UnixMilli()-360_000) // exactly three intervals
	e.tick()
	if n := len(e.firing()); n != 0 {
		t.Fatalf("%d firing at exactly three intervals; want 0", n)
	}
	if got := eventsOf(e.out.take()); len(got) != 0 {
		t.Fatalf("sent %v; want nothing", got)
	}

	e.setLastSeen(dev, e.clk.Now().UnixMilli()-361_000)
	e.tick()
	firing := e.firing()
	if len(firing) != 1 {
		t.Fatalf("%d firing past three intervals; want 1", len(firing))
	}
	if want := "No report for 361s (threshold 360s)"; firing[0].Detail != want {
		t.Fatalf("detail = %q; want %q", firing[0].Detail, want)
	}
	if got := eventsOf(e.out.take()); !reflect.DeepEqual(got, []string{"fired"}) {
		t.Fatalf("sent %v; want [fired]", got)
	}
}

// A rule threshold above three intervals is kept as it is.
func TestOfflineThresholdAboveFloorKept(t *testing.T) {
	e := newEngEnv(t)
	e.eng.SetReportInterval(10 * time.Second)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "Device offline", Kind: "offline", Label: "*", Threshold: 90, Severity: "critical"})
	e.clk.Advance(120 * time.Second)
	e.setLastSeen(dev, e.clk.Now().UnixMilli()-91_000)
	e.tick()
	firing := e.firing()
	if len(firing) != 1 || firing[0].Detail != "No report for 91s (threshold 90s)" {
		t.Fatalf("firing = %+v; want one alert at the rule's 90s threshold", firing)
	}
}
