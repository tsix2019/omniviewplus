package alert

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// captureChannel records what the dispatcher sends through channels of
// type "capture". It is added to one dispatcher with Use.
type captureChannel struct{ msgs chan notify.Message }

func (c *captureChannel) Type() string                   { return "capture" }
func (c *captureChannel) Validate(json.RawMessage) error { return nil }
func (c *captureChannel) Send(_ context.Context, _ json.RawMessage, m notify.Message) error {
	c.msgs <- m
	return nil
}

// TestDigestEndToEnd is acceptance criterion 5 of the phase-6 spec: on a
// channel set to a 5-minute digest, 10 warning alerts raised within 2
// minutes go out as one digest that lists all 10, while a critical alert
// raised meanwhile is sent at once, on its own.
func TestDigestEndToEnd(t *testing.T) {
	e := newEngEnv(t)
	ctx := context.Background()
	box, err := secret.Open(t.TempDir(), "")
	if err != nil {
		t.Fatalf("open secret box: %v", err)
	}
	disp := notify.NewDispatcher(e.st, box, e.clk)
	t.Cleanup(disp.Close) // registered after newEngEnv's cleanup: runs before the store closes
	capture := &captureChannel{msgs: make(chan notify.Message, 100)}
	disp.Use(capture)
	disp.SetPublicURL("https://mon.example.com")
	e.eng.n = disp

	enc, err := disp.SealConfig(json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	ch, err := e.st.CreateChannel(ctx, &store.Channel{Name: "ops", Type: "capture", ConfigEnc: enc, Enabled: true, MinSeverity: "info", DigestSec: 300, CreatedAt: 1})
	if err != nil {
		t.Fatal(err)
	}
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Threshold: 90, RepeatSec: 1800, ChannelIDs: []int64{ch}})
	e.rule(store.AlertRule{Name: "High memory usage", Kind: "metric", Metric: "mem.usage", Threshold: 90, Severity: "critical", RepeatSec: 1800, ChannelIDs: []int64{ch}})
	var devs []int64
	for i := 1; i <= 10; i++ {
		devs = append(devs, e.device(fmt.Sprintf("d%02d", i), ""))
	}
	db := e.device("db", "") // created last, so evaluated last

	// Minute 0: five warnings.
	for _, d := range devs[:5] {
		e.sample(d, "cpu.usage", "", 95)
	}
	e.tick()
	e.clk.BlockUntil(2) // the store's flush ticker and the digest timer, started at t0

	// Minute 1: five more warnings and a critical alert.
	e.clk.Advance(time.Minute)
	for _, d := range devs {
		e.sample(d, "cpu.usage", "", 95)
	}
	e.sample(db, "mem.usage", "", 99)
	e.tick()
	if n := len(e.firing()); n != 11 {
		t.Fatalf("firing alerts = %d, want 11", n)
	}

	// The critical alert went out at once, on its own. It was queued after
	// the ten warnings, so they have all been merged by now.
	crit := recv(t, capture.msgs)
	if crit.Event != notify.EventFired || crit.Severity != "critical" || crit.Title != "High memory usage: db" {
		t.Fatalf("unexpected immediate message: %+v", crit)
	}
	if len(capture.msgs) != 0 {
		t.Fatalf("%d warning(s) were sent on their own", len(capture.msgs))
	}

	e.clk.Advance(4 * time.Minute) // five minutes after the first warning
	dg := recv(t, capture.msgs)
	lines := strings.Split(dg.Body, "\n")
	if dg.Event != notify.EventDigest || dg.Severity != "warning" || dg.Title != "10 alerts in the last 5 minutes" ||
		dg.URL != "https://mon.example.com/alerts" || len(lines) != 10 {
		t.Fatalf("unexpected digest: %+v", dg)
	}
	for i, l := range lines {
		if want := fmt.Sprintf("WARNING · High CPU usage: d%02d · d%02d · firing · ", i+1, i+1); !strings.HasPrefix(l, want) {
			t.Fatalf("line %d = %q, want prefix %q", i, l, want)
		}
	}
	disp.Close()
	if len(capture.msgs) != 0 {
		t.Fatalf("%d extra message(s)", len(capture.msgs))
	}
}
