package alert

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// SQLite reuses the highest id once that row is deleted. These tests delete a
// probe or device and recreate it with the same id inside one evaluation
// cycle, before the sweep could drop the old in-memory state.

// newProbe creates an http probe on dev through the store, stamped now.
func (e *engEnv) newProbe(dev int64, name string) int64 {
	e.t.Helper()
	id, err := e.st.CreateProbe(context.Background(), store.Probe{
		DeviceID: dev, Name: name, Kind: "http", Target: "https://example.com/",
		IntervalSec: 60, TimeoutSec: 10, Severity: "critical", Enabled: true,
	}, e.clk.Now().UnixMilli())
	if err != nil {
		e.t.Fatalf("create probe: %v", err)
	}
	return id
}

// firingProbeThenReuse fires an alert for a probe, deletes the probe and
// creates a new one that gets the same id. It returns the probe id and the
// id of the old alert row.
func firingProbeThenReuse(t *testing.T, e *engEnv) (probeID, oldAlert int64) {
	t.Helper()
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "Probe failed", Kind: "probe", Label: "*", Threshold: 1, RepeatSec: 1, ChannelIDs: []int64{4}})
	probeID = e.newProbe(dev, "old")
	e.clk.Advance(time.Second)
	e.probeResult(probeID, false)
	e.tick()
	firing := e.firing()
	if len(firing) != 1 {
		t.Fatalf("setup: firing %+v, want one alert", firing)
	}
	if got := eventsOf(e.out.take()); !reflect.DeepEqual(got, []string{"fired"}) {
		t.Fatalf("setup: sent %v, want [fired]", got)
	}
	oldAlert = firing[0].ID

	e.clk.Advance(time.Second) // still inside the cycle that fired the alert
	if err := e.st.DeleteProbe(context.Background(), probeID); err != nil {
		t.Fatal(err)
	}
	if again := e.newProbe(dev, "new"); again != probeID {
		t.Fatalf("recreated probe got id %d, want the reused id %d", again, probeID)
	}
	return probeID, oldAlert
}

func TestReusedProbeIDFailingFiresANewAlert(t *testing.T) {
	e := newEngEnv(t)
	probeID, oldAlert := firingProbeThenReuse(t, e)

	e.probeResult(probeID, false)
	e.tick()

	firing := e.firing()
	if len(firing) != 1 || firing[0].ID == oldAlert || firing[0].Key != fmt.Sprintf("probe:%d", probeID) {
		t.Fatalf("firing %+v, want one new alert row (old row %d)", firing, oldAlert)
	}
	if !strings.Contains(firing[0].Title, "new") {
		t.Fatalf("new alert title %q does not name the new probe", firing[0].Title)
	}
	sent := e.out.take()
	if got := eventsOf(sent); !reflect.DeepEqual(got, []string{"fired"}) {
		t.Fatalf("sent %v, want only [fired] for the new alert (no repeat of the old one)", got)
	}
}

func TestReusedProbeIDSucceedingSendsNothing(t *testing.T) {
	e := newEngEnv(t)
	probeID, _ := firingProbeThenReuse(t, e)

	e.probeResult(probeID, true)
	e.tick()

	if f := e.firing(); len(f) != 0 {
		t.Fatalf("firing %+v, want none", f)
	}
	if got := eventsOf(e.out.take()); len(got) != 0 {
		t.Fatalf("sent %v, want nothing for the deleted probe's alert", got)
	}
}

func TestReusedDeviceIDFiresNewAlerts(t *testing.T) {
	e := newEngEnv(t)
	e.rule(store.AlertRule{Name: "CPU", Kind: "metric", Metric: "cpu", Label: "", Threshold: 90, RepeatSec: 1, ChannelIDs: []int64{4}})
	e.rule(store.AlertRule{Name: "Offline", Kind: "offline", Label: "*", Threshold: 90, RepeatSec: 1, ChannelIDs: []int64{4}})
	dev := e.device("old", "")
	e.clk.Advance(startupGrace + time.Second)
	e.setLastSeen(dev, e.clk.Now().UnixMilli()-200_000)
	e.sample(dev, "cpu", "", 95)
	e.tick()
	old := e.firing()
	if len(old) != 2 {
		t.Fatalf("setup: firing %+v, want metric and offline alerts", old)
	}
	if got := eventsOf(e.out.take()); !reflect.DeepEqual(got, []string{"fired", "fired"}) {
		t.Fatalf("setup: sent %v", got)
	}

	if err := e.st.DeleteDevice(context.Background(), dev); err != nil {
		t.Fatal(err)
	}
	e.clk.Advance(time.Second)
	if again := e.device("new", ""); again != dev {
		t.Fatalf("recreated device got id %d, want the reused id %d", again, dev)
	}
	e.clk.Advance(time.Second)
	e.setLastSeen(dev, e.clk.Now().UnixMilli()-200_000)
	e.sample(dev, "cpu", "", 97)
	e.tick()

	firing := e.firing()
	if len(firing) != 2 {
		t.Fatalf("firing %+v, want new metric and offline alerts", firing)
	}
	for _, a := range firing {
		// The old rows went with the device, so the new ones may reuse their ids.
		if a.FiredAt <= old[0].FiredAt || !strings.Contains(a.Title, "new") {
			t.Fatalf("alert %+v belongs to the deleted device", a)
		}
	}
	if got := eventsOf(e.out.take()); !reflect.DeepEqual(got, []string{"fired", "fired"}) {
		t.Fatalf("sent %v, want two fresh [fired]", got)
	}
}

func TestReusedDeviceIDRestartsPending(t *testing.T) {
	e := newEngEnv(t)
	e.rule(store.AlertRule{Name: "CPU", Kind: "metric", Metric: "cpu", Label: "", Threshold: 90, DurationSec: 30})
	dev := e.device("old", "")
	e.clk.Advance(time.Second)
	e.sample(dev, "cpu", "", 95)
	e.tick() // pending since now

	if err := e.st.DeleteDevice(context.Background(), dev); err != nil {
		t.Fatal(err)
	}
	e.clk.Advance(20 * time.Second)
	if again := e.device("new", ""); again != dev {
		t.Fatalf("recreated device got id %d, want the reused id %d", again, dev)
	}
	e.clk.Advance(10 * time.Second)
	e.sample(dev, "cpu", "", 95)
	e.tick() // 30s after the old device's pending began, 10s into the new one's
	if f := e.firing(); len(f) != 0 {
		t.Fatalf("firing %+v: the new device inherited the old device's pending time", f)
	}
}

func TestUnchangedProbeAlertIsNotDisturbed(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "Probe failed", Kind: "probe", Label: "*", Threshold: 1, RepeatSec: 5, ChannelIDs: []int64{4}})
	probeID := e.newProbe(dev, "web")
	e.clk.Advance(time.Second)
	e.probeResult(probeID, false)
	e.tick()
	first := e.firing()
	if len(first) != 1 {
		t.Fatalf("firing %+v, want one", first)
	}
	e.out.take()

	e.probeResult(probeID, false) // 10s later: the repeat is due
	e.tick()
	again := e.firing()
	if len(again) != 1 || again[0].ID != first[0].ID {
		t.Fatalf("firing %+v, want the same row %d", again, first[0].ID)
	}
	if got := eventsOf(e.out.take()); !reflect.DeepEqual(got, []string{"repeat"}) {
		t.Fatalf("sent %v, want [repeat]", got)
	}
}

// A wall clock that steps backward after a device was created leaves now
// before the device's created_at. The guard must not treat that as a new
// device: one breach is one "fired", and a duration rule still fires.
func TestClockStepBackDoesNotRefire(t *testing.T) {
	e := newEngEnv(t)
	e.rule(store.AlertRule{Name: "CPU", Kind: "metric", Metric: "cpu", Label: "", Threshold: 90, ChannelIDs: []int64{4}})
	e.rule(store.AlertRule{Name: "Load", Kind: "metric", Metric: "load", Label: "", Threshold: 5, DurationSec: 30, ChannelIDs: []int64{4}})
	dev := e.device("web-1", "")
	// The clock stepped back an hour after the device was created.
	e.exec(`UPDATE devices SET created_at=? WHERE id=?`, e.clk.Now().Add(time.Hour).UnixMilli(), dev)

	var sent []string
	for i := 0; i < 5; i++ {
		e.sample(dev, "cpu", "", 95)
		e.sample(dev, "load", "", 9)
		e.tick()
		sent = append(sent, eventsOf(e.out.take())...)
		e.clk.Advance(10 * time.Second)
	}
	if !reflect.DeepEqual(sent, []string{"fired", "fired"}) {
		t.Fatalf("sent %v, want one [fired] each for cpu and load", sent)
	}
	if all := e.all(); len(all) != 2 {
		t.Fatalf("alerts %+v, want one row per rule", all)
	}
	if f := e.firing(); len(f) != 2 {
		t.Fatalf("firing %+v, want cpu and load", f)
	}
}

// A rule deleted and recreated with the same id inside one cycle is a new
// rule: the old rule's state goes, and the new rule fires with its own title.
func TestReusedRuleIDFiresANewAlert(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	ruleID := e.rule(store.AlertRule{Name: "Old CPU", Kind: "metric", Metric: "cpu", Label: "", Threshold: 90, RepeatSec: 1,
		ChannelIDs: []int64{4}, CreatedAt: e.clk.Now().UnixMilli()})
	e.sample(dev, "cpu", "", 95)
	e.tick()
	old := e.firing()
	if len(old) != 1 {
		t.Fatalf("setup: firing %+v", old)
	}
	e.out.take()

	e.clk.Advance(time.Second)
	if err := e.st.DeleteAlertRule(context.Background(), ruleID); err != nil {
		t.Fatal(err)
	}
	again := e.rule(store.AlertRule{Name: "New CPU", Kind: "metric", Metric: "cpu", Label: "", Threshold: 80, RepeatSec: 1,
		ChannelIDs: []int64{4}, CreatedAt: e.clk.Now().UnixMilli()})
	if again != ruleID {
		t.Fatalf("recreated rule got id %d, want the reused id %d", again, ruleID)
	}
	e.clk.Advance(time.Second)
	e.sample(dev, "cpu", "", 95)
	e.tick()

	firing := e.firing()
	if len(firing) != 1 || firing[0].ID == old[0].ID || firing[0].Title != "New CPU: web-1" {
		t.Fatalf("firing %+v, want one new row titled by the new rule (old row %d)", firing, old[0].ID)
	}
	sent := e.out.take()
	if got := eventsOf(sent); !reflect.DeepEqual(got, []string{"fired"}) || sent[0].Msg.Title != "New CPU: web-1" {
		t.Fatalf("sent %+v, want one [fired] for the new rule", sent)
	}
}

// Editing a rule keeps its created_at, so its firing alert stays as it is.
func TestEditedRuleKeepsItsAlert(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	r := store.AlertRule{Name: "CPU", Kind: "metric", Metric: "cpu", Label: "", Threshold: 90, ChannelIDs: []int64{4},
		ScopeType: "global", Op: ">", Severity: "warning", Enabled: true, CreatedAt: e.clk.Now().UnixMilli()}
	r.ID = e.rule(r)
	e.sample(dev, "cpu", "", 95)
	e.tick()
	first := e.firing()
	e.out.take()

	e.clk.Advance(10 * time.Second)
	r.Threshold, r.CreatedAt = 80, 0 // UpdateAlertRule never writes created_at
	if err := e.st.UpdateAlertRule(context.Background(), &r); err != nil {
		t.Fatal(err)
	}
	e.sample(dev, "cpu", "", 95)
	e.tick()
	if again := e.firing(); len(first) != 1 || len(again) != 1 || again[0].ID != first[0].ID {
		t.Fatalf("firing %+v, want the same row as %+v", again, first)
	}
	if got := eventsOf(e.out.take()); len(got) != 0 {
		t.Fatalf("sent %v, want nothing", got)
	}
}

// A rule deleted while the hub is down (or just before it stops) leaves no
// firing row behind: DeleteAlertRule resolves it, so a restarted engine does
// not load it and hand it to a new rule that reuses the id.
func TestRuleDeletedBeforeRestartDoesNotLeaveFiringRow(t *testing.T) {
	e := newEngEnv(t)
	ctx := context.Background()
	if err := e.eng.load(ctx); err != nil { // seeds the default rules first
		t.Fatal(err)
	}
	dev := e.device("web-1", "")
	ruleID := e.rule(store.AlertRule{Name: "Old CPU", Kind: "metric", Metric: "cpu", Label: "", Threshold: 90,
		ChannelIDs: []int64{4}, CreatedAt: e.clk.Now().UnixMilli()})
	e.sample(dev, "cpu", "", 95)
	e.tick()
	old := e.firing()
	if len(old) != 1 {
		t.Fatalf("setup: firing %+v", old)
	}

	// The hub stops right after the rule is deleted; no sweep runs.
	e.clk.Advance(time.Second)
	if err := e.st.DeleteAlertRule(ctx, ruleID); err != nil {
		t.Fatal(err)
	}
	if f := e.firing(); len(f) != 0 {
		t.Fatalf("firing after the delete: %+v", f)
	}

	eng2 := NewEngine(e.st, nil, nil, e.bus, e.clk, "")
	out2 := &fakeSender{}
	eng2.n = out2
	if err := eng2.load(ctx); err != nil {
		t.Fatal(err)
	}
	again := e.rule(store.AlertRule{Name: "New CPU", Kind: "metric", Metric: "cpu", Label: "", Threshold: 80,
		ChannelIDs: []int64{4}, CreatedAt: e.clk.Now().UnixMilli()})
	if again != ruleID {
		t.Fatalf("recreated rule got id %d, want the reused id %d", again, ruleID)
	}
	e.clk.Advance(time.Second)
	e.sample(dev, "cpu", "", 95)
	if err := eng2.evalOnce(ctx); err != nil {
		t.Fatal(err)
	}

	firing := e.firing()
	if len(firing) != 1 || firing[0].ID == old[0].ID || firing[0].Title != "New CPU: web-1" {
		t.Fatalf("firing %+v, want only a new row of the new rule (old row %d)", firing, old[0].ID)
	}
	if got := eventsOf(out2.take()); !reflect.DeepEqual(got, []string{"fired"}) {
		t.Fatalf("sent %v, want one [fired] for the new rule", got)
	}
}

// restart loads the firing alerts into a new engine, as a restarted hub does.
func (e *engEnv) restart() (*Engine, *fakeSender) {
	e.t.Helper()
	eng := NewEngine(e.st, nil, nil, e.bus, e.clk, "")
	out := &fakeSender{}
	eng.n = out
	if err := eng.load(context.Background()); err != nil {
		e.t.Fatal(err)
	}
	return eng, out
}

// load stamps a restored state with its owner at once. A rule deleted and
// recreated with the same id in the first seconds after a restart, before
// any cycle ran, is then told apart: its breach fires a new alert instead of
// continuing the old state, whose row the delete already resolved.
func TestRuleReusedRightAfterRestartFiresANewAlert(t *testing.T) {
	e := newEngEnv(t)
	ctx := context.Background()
	if err := e.eng.load(ctx); err != nil { // seeds the default rules first
		t.Fatal(err)
	}
	dev := e.device("web-1", "")
	ruleID := e.rule(store.AlertRule{Name: "Old CPU", Kind: "metric", Metric: "cpu", Label: "", Threshold: 90,
		ChannelIDs: []int64{4}, CreatedAt: e.clk.Now().UnixMilli()})
	e.sample(dev, "cpu", "", 95)
	e.tick()
	old := e.firing()
	if len(old) != 1 {
		t.Fatalf("setup: firing %+v", old)
	}

	eng2, out2 := e.restart()
	e.clk.Advance(time.Second) // inside the first evaluation interval
	if err := e.st.DeleteAlertRule(ctx, ruleID); err != nil {
		t.Fatal(err)
	}
	again := e.rule(store.AlertRule{Name: "New CPU", Kind: "metric", Metric: "cpu", Label: "", Threshold: 80,
		ChannelIDs: []int64{4}, CreatedAt: e.clk.Now().UnixMilli()})
	if again != ruleID {
		t.Fatalf("recreated rule got id %d, want the reused id %d", again, ruleID)
	}
	e.clk.Advance(time.Second)
	e.sample(dev, "cpu", "", 95)
	if err := eng2.evalOnce(ctx); err != nil {
		t.Fatal(err)
	}

	firing := e.firing()
	if len(firing) != 1 || firing[0].ID == old[0].ID || firing[0].Title != "New CPU: web-1" {
		t.Fatalf("firing %+v, want one new row of the new rule (old row %d)", firing, old[0].ID)
	}
	if got := eventsOf(out2.take()); !reflect.DeepEqual(got, []string{"fired"}) {
		t.Fatalf("sent %v, want one [fired] for the new rule", got)
	}
}

// A firing row whose rule, device or probe is gone by the time the hub
// starts is resolved by load, without a notification; rows whose owners
// exist stay firing.
func TestLoadResolvesAlertsOfGoneOwners(t *testing.T) {
	e := newEngEnv(t)
	ctx := context.Background()
	if err := e.eng.load(ctx); err != nil {
		t.Fatal(err)
	}
	kept := e.device("kept", "")
	gone := e.device("gone", "")
	cpu := e.rule(store.AlertRule{Name: "CPU", Kind: "metric", Metric: "cpu", Label: "", Threshold: 90, CreatedAt: 1})
	mem := e.rule(store.AlertRule{Name: "Mem", Kind: "metric", Metric: "mem", Label: "", Threshold: 90, CreatedAt: 1})
	e.rule(store.AlertRule{Name: "Probe failed", Kind: "probe", Label: "*", Threshold: 1})
	e.probe(7, kept, "web", "warning", true)
	e.probe(8, kept, "api", "warning", true)
	e.probeResult(7, false)
	e.probeResult(8, false)
	for _, d := range []int64{kept, gone} {
		e.sample(d, "cpu", "", 95)
		e.sample(d, "mem", "", 95)
	}
	e.tick()
	if n := len(e.firing()); n != 6 {
		t.Fatalf("setup: %d firing, want 6: %+v", n, e.firing())
	}
	e.out.take()

	// While the hub is down: raw deletes, as an older hub or a restore
	// leaves them (DeleteAlertRule would resolve the rule's alerts itself).
	e.exec(`DELETE FROM alert_rules WHERE id=?`, mem)
	e.exec(`DELETE FROM probes WHERE id=8`)
	e.exec(`UPDATE alerts SET device_id=NULL WHERE device_id=?`, gone) // keep the rows past the cascade
	e.exec(`DELETE FROM devices WHERE id=?`, gone)

	eng2, out2 := e.restart()
	var keys []string
	for _, a := range e.firing() {
		keys = append(keys, a.Key)
	}
	sort.Strings(keys)
	want := []string{fmt.Sprintf("probe:%d", 7), fmt.Sprintf("rule:%d:dev:%d:", cpu, kept)}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("firing after load %v, want %v", keys, want)
	}
	if len(eng2.states) != 2 {
		t.Fatalf("states after load: %d, want 2", len(eng2.states))
	}
	if sent := out2.take(); len(sent) != 0 {
		t.Fatalf("load sent %+v", sent)
	}
}
