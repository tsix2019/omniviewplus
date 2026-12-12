package alert

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// Deleting a device cascades its alert rows, and SQLite gives the next insert
// the freed id (alerts.id has no AUTOINCREMENT). The engine still holds the
// deleted device's firing state until the sweep at the end of the next cycle.
// That sweep must resolve only the row the state was started from, never an
// unrelated alert that took over its id earlier in the same cycle.
func TestDeletedDeviceAlertIDReuseKeepsNewAlertFiring(t *testing.T) {
	e := newEngEnv(t)
	e.rule(store.AlertRule{Name: "Probe failed", Kind: "probe", Label: "*", Threshold: 1, RepeatSec: 3600, ChannelIDs: []int64{4}})
	devA := e.device("a", "")
	devB := e.device("b", "")
	probeA := e.newProbe(devA, "probe-a")
	probeB := e.newProbe(devB, "probe-b")
	e.clk.Advance(time.Second)

	e.probeResult(probeA, true)
	e.probeResult(probeB, false)
	e.tick()
	old := e.firing()
	if len(old) != 1 || old[0].Key != fmt.Sprintf("probe:%d", probeB) {
		t.Fatalf("setup: firing %+v, want only probe-b's alert", old)
	}
	e.out.take()
	e.drainEvents()

	// Decommission B: its alert row goes with it, and its id is free again.
	if err := e.st.DeleteDevice(context.Background(), devB); err != nil {
		t.Fatal(err)
	}

	e.clk.Advance(10 * time.Second)
	e.probeResult(probeA, false)
	e.tick()

	rows := e.all()
	if len(rows) != 1 || rows[0].Key != fmt.Sprintf("probe:%d", probeA) || rows[0].ID != old[0].ID {
		t.Fatalf("setup: rows %+v, want one probe-a row that reuses id %d", rows, old[0].ID)
	}
	firing := e.firing()
	if len(firing) != 1 || firing[0].Key != fmt.Sprintf("probe:%d", probeA) {
		t.Fatalf("firing %+v, want probe-a's alert still firing", firing)
	}
	if got := eventsOf(e.out.take()); !reflect.DeepEqual(got, []string{"fired"}) {
		t.Fatalf("sent %v, want only [fired] for probe-a", got)
	}
	// The panel matches live events by id: an alert.resolved for the deleted
	// row would remove probe-a's alert from its firing list.
	if got := e.drainEvents(); !reflect.DeepEqual(got, []string{fmt.Sprintf("alert.fired:%d", firing[0].ID)}) {
		t.Fatalf("published %v, want only probe-a's alert.fired", got)
	}

	// The engine's memory and the database agree: a further failing cycle
	// neither refires nor resolves it.
	e.clk.Advance(10 * time.Second)
	e.probeResult(probeA, false)
	e.tick()
	if again := e.firing(); len(again) != 1 || again[0].ID != firing[0].ID {
		t.Fatalf("firing %+v, want the same row %d", again, firing[0].ID)
	}
}

// drainEvents returns the alert events published so far as "name:id".
func (e *engEnv) drainEvents() []string {
	e.t.Helper()
	var out []string
	for {
		select {
		case ev := <-e.events:
			var a struct {
				ID int64 `json:"id"`
			}
			if err := json.Unmarshal(ev.Data, &a); err != nil {
				e.t.Fatalf("event %s: %v", ev.Name, err)
			}
			out = append(out, fmt.Sprintf("%s:%d", ev.Name, a.ID))
		default:
			return out
		}
	}
}
