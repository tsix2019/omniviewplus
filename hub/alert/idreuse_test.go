package alert

import (
	"context"
	"fmt"
	"reflect"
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
