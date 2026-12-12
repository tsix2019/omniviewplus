package alert

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/store"
)

func (e *engEnv) probe(id, dev int64, name, severity string, enabled bool) {
	e.t.Helper()
	e.exec(`INSERT INTO probes(id,device_id,name,kind,target,severity,enabled,created_at) VALUES(?,?,?,'http','https://example.com/',?,?,1)`,
		id, dev, name, severity, enabled)
}

// probeResult records one result at the current fake time, then moves the clock 10s on.
func (e *engEnv) probeResult(id int64, ok bool) {
	e.t.Helper()
	e.exec(`INSERT INTO probe_results_raw(probe_id,ts,ok,latency_ms,detail) VALUES(?,?,?,0,'')`, id, e.clk.Now().UnixMilli(), ok)
	e.clk.Advance(10 * time.Second)
}

func TestOffline(t *testing.T) {
	e := newEngEnv(t)
	never := e.device("never-seen", "")
	dev := e.device("web-2", "")
	ruleID := e.rule(store.AlertRule{Name: "Device offline", Kind: "offline", Label: "*", Threshold: 90, Severity: "critical"})
	start := e.clk.Now().UnixMilli()
	e.setLastSeen(dev, start-200_000)

	steps := []struct {
		note       string
		advance    time.Duration
		lastSeen   int64 // relative to now, in seconds; 0 = leave unchanged
		wantFiring int
		wantSent   []string
	}{
		{"startup grace: no verdict yet", 0, 0, 0, nil},
		{"still inside the 120s grace", 119 * time.Second, 0, 0, nil},
		{"grace over: judged on the real last_seen", time.Second, 0, 1, []string{"fired"}},
		{"still offline: one alert only", 10 * time.Second, 0, 1, nil},
		{"reported 1s ago: resolved", 10 * time.Second, -1, 0, []string{"resolved"}},
		{"89s later the gap is exactly the 90s threshold: not offline", 89 * time.Second, 0, 0, nil},
		{"one second past the threshold", time.Second, 0, 1, []string{"fired"}},
	}
	for _, s := range steps {
		e.clk.Advance(s.advance)
		if s.lastSeen != 0 {
			e.setLastSeen(dev, e.clk.Now().UnixMilli()+s.lastSeen*1000)
		}
		e.tick()
		if got := len(e.firing()); got != s.wantFiring {
			t.Fatalf("%s: %d firing, want %d", s.note, got, s.wantFiring)
		}
		if got := eventsOf(e.out.take()); !reflect.DeepEqual(got, append([]string{}, s.wantSent...)) {
			t.Fatalf("%s: sent %v, want %v", s.note, got, s.wantSent)
		}
	}

	all := e.all()
	first := all[len(all)-1]
	if first.Key != fmt.Sprintf("offline:dev:%d", dev) || first.Kind != "offline" || first.Severity != "critical" ||
		first.RuleID == nil || *first.RuleID != ruleID || first.Value != nil ||
		first.Title != "Device offline: web-2" || first.Detail != "No report for 320s (threshold 90s)" {
		t.Fatalf("unexpected offline alert: %+v", first)
	}
	for _, a := range all {
		if a.DeviceID == never {
			t.Fatalf("a device that never connected was reported offline: %+v", a)
		}
	}
}

func TestOfflineAlertSurvivesRestartGrace(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-2", "")
	e.rule(store.AlertRule{Name: "Device offline", Kind: "offline", Label: "*", Threshold: 90, Severity: "critical"})
	e.setLastSeen(dev, e.clk.Now().UnixMilli()-200_000)
	e.clk.Advance(120 * time.Second)
	e.tick()
	if len(e.firing()) != 1 {
		t.Fatal("setup: device should be offline")
	}
	e.out.take()

	// Restart: the new engine is in its grace period and must leave the alert alone.
	eng2 := NewEngine(e.st, nil, nil, e.bus, e.clk, "")
	out2 := &fakeSender{}
	eng2.n = out2
	if err := eng2.load(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.setLastSeen(dev, e.clk.Now().UnixMilli()) // the agent reconnected at once
	if err := eng2.evalOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(e.firing()) != 1 || len(out2.take()) != 0 {
		t.Fatal("offline alert was touched during the startup grace")
	}
	e.clk.Advance(120 * time.Second)
	e.setLastSeen(dev, e.clk.Now().UnixMilli())
	if err := eng2.evalOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := eventsOf(out2.take()); len(e.firing()) != 0 || !reflect.DeepEqual(got, []string{"resolved"}) {
		t.Fatalf("offline alert not resolved after the grace: sent %v", got)
	}
}

func TestProbeConsecutiveFailures(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "Probe failed", Kind: "probe", Label: "*", Threshold: 3, Severity: "warning", ChannelIDs: []int64{4}})
	e.probe(11, dev, "web-http", "critical", true)
	e.probe(12, dev, "disabled-probe", "warning", false)
	for i := 0; i < 5; i++ {
		e.exec(`INSERT INTO probe_results_raw(probe_id,ts,ok,latency_ms,detail) VALUES(12,?,0,0,'')`, int64(i+1))
	}

	steps := []struct {
		note       string
		ok         bool
		wantFiring int
		wantSent   []string
	}{
		{"first failure", false, 0, nil},
		{"second failure", false, 0, nil},
		{"a success breaks the streak", true, 0, nil},
		{"failure 1 of a new streak", false, 0, nil},
		{"failure 2", false, 0, nil},
		{"failure 3 fires", false, 1, []string{"fired"}},
		{"failure 4: still one alert", false, 1, nil},
		{"one success resolves", true, 0, []string{"resolved"}},
		{"a single failure afterwards is not enough", false, 0, nil},
	}
	for _, s := range steps {
		e.probeResult(11, s.ok)
		e.tick()
		if got := len(e.firing()); got != s.wantFiring {
			t.Fatalf("%s: %d firing, want %d", s.note, got, s.wantFiring)
		}
		sent := e.out.take()
		if got := eventsOf(sent); !reflect.DeepEqual(got, append([]string{}, s.wantSent...)) {
			t.Fatalf("%s: sent %v, want %v", s.note, got, s.wantSent)
		}
		for _, m := range sent {
			if !reflect.DeepEqual(m.IDs, []int64{4}) {
				t.Fatalf("%s: channels %v, want the probe rule's [4]", s.note, m.IDs)
			}
		}
	}
	all := e.all()
	if len(all) != 1 {
		t.Fatalf("alerts: %+v", all)
	}
	a := all[0]
	if a.Key != "probe:11" || a.Kind != "probe" || a.RuleID != nil || a.Severity != "critical" ||
		a.Title != "Probe failed: web-http @ web-1" || a.Detail != "http probe https://example.com/ failed 3 times in a row" {
		t.Fatalf("unexpected probe alert: %+v", a)
	}
}

func TestStrictestOfflineAndProbeRuleDecides(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "Offline (slow)", Kind: "offline", Label: "*", Threshold: 300, Severity: "warning"})
	fast := e.rule(store.AlertRule{Name: "Offline (fast)", Kind: "offline", Label: "*", Threshold: 90, Severity: "critical"})
	e.rule(store.AlertRule{Name: "Probe failed (5x)", Kind: "probe", Label: "*", Threshold: 5})
	e.rule(store.AlertRule{Name: "Probe failed (2x)", Kind: "probe", Label: "*", Threshold: 2})
	e.probe(1, dev, "homepage", "warning", true)
	e.clk.Advance(120 * time.Second) // past the startup grace

	// Two failures in a row and 100s without a report: only the stricter rule of
	// each kind is over its threshold, and each kind yields exactly one alert.
	e.probeResult(1, false)
	e.probeResult(1, false)
	e.setLastSeen(dev, e.clk.Now().UnixMilli()-100_000)
	e.tick()

	firing := e.firing()
	if len(firing) != 2 {
		t.Fatalf("%d firing alerts, want one offline and one probe alert: %+v", len(firing), firing)
	}
	for _, a := range firing {
		switch a.Kind {
		case "offline":
			if a.RuleID == nil || *a.RuleID != fast || a.Severity != "critical" || a.Title != "Offline (fast): web-1" {
				t.Errorf("offline alert not driven by the stricter rule: %+v", a)
			}
		case "probe":
			if a.Title != "Probe failed (2x): homepage @ web-1" {
				t.Errorf("probe alert not driven by the stricter rule: %+v", a)
			}
		default:
			t.Errorf("unexpected alert: %+v", a)
		}
	}
	if got := eventsOf(e.out.take()); len(got) != 2 {
		t.Fatalf("sent %v, want two fired notifications", got)
	}
}

func TestSweepResolvesOrphansSilently(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	gone := e.device("gone-1", "")
	cpuRule := e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90})
	e.rule(store.AlertRule{Name: "High memory usage", Kind: "metric", Metric: "mem.usage", Label: "", Threshold: 90, DurationSec: 300})
	e.rule(store.AlertRule{Name: "Disk almost full", Kind: "metric", Metric: "disk.usage", Label: "*", Threshold: 90})
	e.rule(store.AlertRule{Name: "Probe failed", Kind: "probe", Label: "*", Threshold: 1})
	e.probe(21, dev, "deleted-later", "warning", true)
	e.probe(22, dev, "disabled-later", "warning", true)

	e.sample(dev, "cpu.usage", "", 95)
	e.sample(dev, "mem.usage", "", 95) // pending for 300s
	e.sample(dev, "disk.usage", "/data", 95)
	e.sample(gone, "cpu.usage", "", 95)
	e.exec(`INSERT INTO probe_results_raw(probe_id,ts,ok,latency_ms,detail) VALUES(21,1,0,0,''),(22,1,0,0,'')`)
	e.tick()
	if got := len(e.firing()); got != 5 {
		t.Fatalf("setup: %d firing alerts, want 5", got)
	}
	if got := len(e.eng.states); got != 6 {
		t.Fatalf("setup: %d states, want 6 (5 firing + 1 pending)", got)
	}
	e.out.take()
	for i := 0; i < 5; i++ {
		e.nextEvent()
	}

	// Nothing changed and the disk series went stale (no sample for 100s): nothing is swept.
	e.clk.Advance(100 * time.Second)
	e.sample(dev, "cpu.usage", "", 95)
	e.sample(dev, "mem.usage", "", 95)
	e.sample(gone, "cpu.usage", "", 95)
	e.tick()
	if got := len(e.firing()); got != 5 {
		t.Fatalf("a live alert was swept: %d firing", got)
	}

	e.exec(`DELETE FROM probes WHERE id=21`)
	e.exec(`UPDATE probes SET enabled=0 WHERE id=22`)
	e.exec(`DELETE FROM devices WHERE id=?`, gone)
	if err := e.st.DeleteAlertRule(context.Background(), cpuRule); err != nil {
		t.Fatal(err)
	}
	e.exec(`UPDATE alert_rules SET enabled=0 WHERE metric='mem.usage'`)
	e.tick()

	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("orphan cleanup must not notify: %+v", sent)
	}
	firing := e.firing()
	if len(firing) != 1 || firing[0].Title != "Disk almost full: web-1 (/data)" {
		t.Fatalf("firing after cleanup: %+v", firing)
	}
	if got := len(e.eng.states); got != 1 {
		t.Fatalf("%d states left, want only the disk alert", got)
	}
	resolved := 0
	for i := 0; i < 4; i++ {
		if ev := e.nextEvent(); ev.Name == "alert.resolved" {
			resolved++
		}
	}
	if resolved != 4 {
		t.Fatalf("%d alert.resolved events, want 4", resolved)
	}
}

func TestMoreSpecificRuleReplacesAlert(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90})
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	e.out.take()

	// A device-level override with a higher threshold takes over: the old alert
	// ends quietly and the value no longer breaches.
	e.rule(store.AlertRule{Name: "High CPU usage (web-1)", ScopeType: "device", ScopeValue: fmt.Sprint(dev), Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 98})
	e.clk.Advance(10 * time.Second)
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	if len(e.firing()) != 0 || len(e.out.take()) != 0 {
		t.Fatal("alert of the superseded rule was not resolved quietly")
	}
	e.clk.Advance(10 * time.Second)
	e.sample(dev, "cpu.usage", "", 99)
	e.tick()
	sent := e.out.take()
	if len(sent) != 1 || sent[0].Msg.Event != notify.EventFired || sent[0].Msg.Title != "High CPU usage (web-1): web-1" {
		t.Fatalf("override rule did not fire: %+v", sent)
	}
}

func TestFailedReadSkipsTheSweep(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90})
	memRule := e.rule(store.AlertRule{Name: "High memory usage", Kind: "metric", Metric: "mem.usage", Label: "", Threshold: 90})
	e.rule(store.AlertRule{Name: "Device offline", Kind: "offline", Label: "*", Threshold: 90})
	e.rule(store.AlertRule{Name: "Probe failed", Kind: "probe", Label: "*", Threshold: 1})
	e.probe(1, dev, "homepage", "warning", true)
	e.clk.Advance(120 * time.Second) // past the startup grace
	e.setLastSeen(dev, e.clk.Now().UnixMilli()-200_000)
	e.probeResult(1, false)
	e.sample(dev, "cpu.usage", "", 95)
	e.sample(dev, "mem.usage", "", 95)
	e.tick()
	if got := len(e.firing()); got != 4 {
		t.Fatalf("setup: %d firing alerts, want 4", got)
	}
	e.out.take()
	for i := 0; i < 4; i++ {
		e.nextEvent()
	}

	// The memory alert is now an orphan; a sweep would resolve it. The row
	// goes without DeleteAlertRule, which would resolve the alert itself.
	e.exec(`DELETE FROM alert_rules WHERE id=?`, memRule)
	fail := errors.New("database is locked")
	realDevices, realSilences, realProbes := e.eng.listDevices, e.eng.listSilences, e.eng.listProbes
	breaks := []struct {
		name  string
		apply func()
	}{
		{"ListDevices", func() {
			e.eng.listDevices = func(context.Context) ([]store.Device, error) { return nil, fail }
		}},
		{"ListSilences", func() {
			e.eng.listSilences = func(context.Context) ([]store.Silence, error) { return nil, fail }
		}},
		{"ListProbes", func() {
			e.eng.listProbes = func(context.Context, int64) ([]store.Probe, error) { return nil, fail }
		}},
	}
	for _, b := range breaks {
		b.apply()
		e.clk.Advance(10 * time.Second)
		e.sample(dev, "cpu.usage", "", 95)
		if err := e.eng.evalOnce(context.Background()); !errors.Is(err, fail) {
			t.Fatalf("%s failed: evalOnce returned %v", b.name, err)
		}
		if got := len(e.firing()); got != 4 {
			t.Fatalf("%s failed: %d firing alerts left, want all 4", b.name, got)
		}
		if got := len(e.eng.states); got != 4 {
			t.Fatalf("%s failed: %d states left, want 4", b.name, got)
		}
		if sent := e.out.take(); len(sent) != 0 {
			t.Fatalf("%s failed: sent %+v", b.name, sent)
		}
		e.noEvent()
		e.eng.listDevices, e.eng.listSilences, e.eng.listProbes = realDevices, realSilences, realProbes
	}

	// The next complete cycle sweeps the orphan, and only the orphan.
	e.clk.Advance(10 * time.Second)
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	firing := e.firing()
	if len(firing) != 3 {
		t.Fatalf("after a complete cycle: %+v", firing)
	}
	for _, a := range firing {
		if a.RuleID != nil && *a.RuleID == memRule {
			t.Fatalf("orphan not swept: %+v", a)
		}
	}
	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("the sweep notified: %+v", sent)
	}
}

func TestCachedRulesStillSweep(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90})
	other := e.rule(store.AlertRule{Name: "High memory usage", Kind: "metric", Metric: "mem.usage", Label: "", Threshold: 90})
	e.rule(store.AlertRule{Name: "Probe failed", Kind: "probe", Label: "*", Threshold: 1})
	e.probe(1, dev, "homepage", "warning", true)
	e.probeResult(1, false)
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	if got := len(e.firing()); got != 2 {
		t.Fatalf("setup: %d firing alerts, want 2", got)
	}
	e.out.take()

	// The rules cannot be read, so the cycle runs on the cached set. That is a
	// complete cycle: the deleted probe's alert is swept, the CPU alert stays.
	e.exec(`UPDATE alert_rules SET channel_ids='not json' WHERE id=?`, other)
	e.exec(`DELETE FROM probes WHERE id=1`)
	e.clk.Advance(10 * time.Second)
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	firing := e.firing()
	if len(firing) != 1 || firing[0].Title != "High CPU usage: web-1" {
		t.Fatalf("firing with the cached rules: %+v", firing)
	}
	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("the sweep notified: %+v", sent)
	}
}

func TestProbeReadErrorKeepsTheAlert(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "Probe failed", Kind: "probe", Label: "*", Threshold: 1})
	e.probe(31, dev, "unreadable", "warning", true)
	e.probe(32, dev, "disabled-later", "warning", true)
	e.probeResult(31, false)
	e.probeResult(32, false)
	e.tick()
	if got := len(e.firing()); got != 2 {
		t.Fatalf("setup: %d firing alerts, want 2", got)
	}
	e.out.take()

	realRecent := e.eng.recentProbeOK
	e.eng.recentProbeOK = func(ctx context.Context, id int64, n int) ([]bool, error) {
		if id == 31 {
			return nil, errors.New("database is locked")
		}
		return realRecent(ctx, id, n)
	}
	e.probeResult(31, true) // would resolve the alert, if it could be read
	e.exec(`UPDATE probes SET enabled=0 WHERE id=32`)
	e.tick()
	firing := e.firing()
	if len(firing) != 1 || firing[0].Key != "probe:31" {
		t.Fatalf("firing after the read error: %+v", firing)
	}
	if s := e.eng.states["probe:31"]; s == nil || s.phase != phaseFiring {
		t.Fatalf("state of the unreadable probe changed: %+v", s)
	}
	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("sent %+v", sent)
	}

	e.eng.recentProbeOK = realRecent
	e.tick()
	if got := eventsOf(e.out.take()); len(e.firing()) != 0 || !reflect.DeepEqual(got, []string{"resolved"}) {
		t.Fatalf("not resolved once the results read again: sent %v", got)
	}
}

func TestProbeWindow(t *testing.T) {
	cases := []struct {
		threshold float64
		want      int
	}{
		{math.NaN(), 1}, {math.Inf(-1), 1}, {-5, 1}, {0, 1}, {0.5, 1}, {1, 1}, {2.9, 2},
		{100, 100}, {101, 100}, {1e12, 100}, {math.Inf(1), 100},
	}
	for _, c := range cases {
		if got := probeWindow(c.threshold); got != c.want {
			t.Errorf("probeWindow(%v) = %d, want %d", c.threshold, got, c.want)
		}
	}
}

// recordProbeReads makes the engine record the n of every RecentProbeOK call.
func (e *engEnv) recordProbeReads() *[]int {
	var asked []int
	orig := e.eng.recentProbeOK
	e.eng.recentProbeOK = func(ctx context.Context, id int64, n int) ([]bool, error) {
		asked = append(asked, n)
		return orig(ctx, id, n)
	}
	return &asked
}

func TestProbeThresholdZeroReadsOneResult(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "Probe failed", Kind: "probe", Label: "*", Threshold: 0})
	e.probe(1, dev, "homepage", "warning", true)
	asked := e.recordProbeReads()
	e.probeResult(1, false)
	e.tick()
	firing := e.firing()
	if len(firing) != 1 || firing[0].Detail != "http probe https://example.com/ failed 1 times in a row" {
		t.Fatalf("a threshold of 0 did not fire on the first failure: %+v", firing)
	}
	if !reflect.DeepEqual(*asked, []int{1}) {
		t.Fatalf("asked for %v results, want [1]", *asked)
	}
}

func TestProbeThresholdHugeIsCapped(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "Probe failed", Kind: "probe", Label: "*", Threshold: 1e12})
	e.probe(1, dev, "homepage", "warning", true)
	asked := e.recordProbeReads()
	for i := 0; i < 99; i++ {
		e.exec(`INSERT INTO probe_results_raw(probe_id,ts,ok,latency_ms,detail) VALUES(1,?,0,0,'')`, int64(i+1))
	}
	e.tick()
	if len(e.firing()) != 0 {
		t.Fatal("fired before 100 failures")
	}
	e.probeResult(1, false)
	e.tick()
	firing := e.firing()
	if len(firing) != 1 || firing[0].Detail != "http probe https://example.com/ failed 100 times in a row" {
		t.Fatalf("a huge threshold did not fire at the cap of 100: %+v", firing)
	}
	if !reflect.DeepEqual(*asked, []int{100, 100}) {
		t.Fatalf("asked for %v results, want [100 100]", *asked)
	}
}

func TestRestartWithColdCacheKeepsStarLabelAlert(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	ruleID := e.rule(store.AlertRule{Name: "Disk almost full", Kind: "metric", Metric: "disk.usage", Label: "*", Threshold: 90})
	key := fmt.Sprintf("rule:%d:dev:%d:/data", ruleID, dev)
	e.sample(dev, "disk.usage", "/data", 95)
	e.tick()
	if firing := e.firing(); len(firing) != 1 || firing[0].Key != key {
		t.Fatalf("setup: %+v", firing)
	}

	// A restarted hub: load() restores the alert before the series cache knows
	// the label. store.Open warms the cache from the series table, so the cold
	// cache is made by dropping the device's cached series.
	e.st.ForgetDevice(dev)
	if got := e.st.LatestLabels(dev, "disk.usage"); len(got) != 0 {
		t.Fatalf("cache still warm: %+v", got)
	}
	eng2 := NewEngine(e.st, nil, nil, e.bus, e.clk, "")
	out2 := &fakeSender{}
	eng2.n = out2
	if err := eng2.load(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.clk.Advance(10 * time.Second)
	if err := eng2.evalOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if firing := e.firing(); len(firing) != 1 || firing[0].Key != key {
		t.Fatalf("the restored * label alert was swept on a cold cache: %+v", firing)
	}
	if s := eng2.states[key]; s == nil || s.phase != phaseFiring {
		t.Fatalf("restored state lost: %+v", s)
	}
	if sent := out2.take(); len(sent) != 0 {
		t.Fatalf("sent %+v", sent)
	}
}

func TestEqualOfflineThresholdsLowerIDDecides(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	first := e.rule(store.AlertRule{Name: "Offline (first)", Kind: "offline", Label: "*", Threshold: 90, Severity: "critical"})
	second := e.rule(store.AlertRule{Name: "Offline (second)", Kind: "offline", Label: "*", Threshold: 90, Severity: "warning"})
	if first >= second {
		t.Fatalf("setup: rule ids %d and %d", first, second)
	}
	e.clk.Advance(120 * time.Second) // past the startup grace
	e.setLastSeen(dev, e.clk.Now().UnixMilli()-100_000)
	e.tick()
	firing := e.firing()
	if len(firing) != 1 {
		t.Fatalf("%d firing alerts, want one offline alert: %+v", len(firing), firing)
	}
	a := firing[0]
	if a.RuleID == nil || *a.RuleID != first || a.Severity != "critical" || a.Title != "Offline (first): web-1" {
		t.Fatalf("offline alert not driven by the lower-id rule: %+v", a)
	}
}
