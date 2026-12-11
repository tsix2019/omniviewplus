package alert

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/hub/stream"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

func f64(v float64) *float64 { return &v }

func TestMetricStateMachine(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90, RecoverThreshold: f64(80), DurationSec: 300, RepeatSec: 1800})

	steps := []struct {
		note       string
		advance    time.Duration
		value      float64
		wantFiring int
		wantSent   []string
	}{
		{"breach starts pending", 0, 95, 0, nil},
		{"drop into the hysteresis band cancels pending", 100 * time.Second, 85, 0, nil},
		{"breach again restarts the clock", 10 * time.Second, 95, 0, nil},
		{"290s is not enough", 290 * time.Second, 96, 0, nil},
		{"300s fires", 10 * time.Second, 97, 1, []string{"fired"}},
		{"between recover and threshold stays firing", 10 * time.Second, 85, 1, nil},
		{"back over the threshold stays firing, no second alert", 10 * time.Second, 95, 1, nil},
		{"equal to the recover threshold is not recovered", 10 * time.Second, 80, 1, nil},
		{"below the recover threshold resolves", 10 * time.Second, 79, 0, []string{"resolved"}},
		{"stays quiet afterwards", 10 * time.Second, 50, 0, nil},
	}
	for _, s := range steps {
		e.clk.Advance(s.advance)
		e.sample(dev, "cpu.usage", "", s.value)
		e.tick()
		if got := len(e.firing()); got != s.wantFiring {
			t.Fatalf("%s: %d firing alerts, want %d", s.note, got, s.wantFiring)
		}
		if got := eventsOf(e.out.take()); !reflect.DeepEqual(got, append([]string{}, s.wantSent...)) {
			t.Fatalf("%s: sent %v, want %v", s.note, got, s.wantSent)
		}
	}
	if all := e.all(); len(all) != 1 || all[0].ResolvedAt == nil {
		t.Fatalf("want exactly one resolved alert, got %+v", all)
	}
}

func TestFiredAlertAndMessageContent(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	ruleID := e.rule(store.AlertRule{Name: "Disk almost full", Kind: "metric", Metric: "disk.usage", Label: "*", Threshold: 90, RecoverThreshold: f64(88), ChannelIDs: []int64{3, 5}})
	e.sample(dev, "disk.usage", "/", 50)
	e.sample(dev, "disk.usage", "/data", 95.456)
	e.tick()

	firing := e.firing()
	if len(firing) != 1 {
		t.Fatalf("firing: %+v", firing)
	}
	a := firing[0]
	now := e.clk.Now().UnixMilli()
	if a.Key != fmt.Sprintf("rule:%d:dev:%d:/data", ruleID, dev) || a.RuleID == nil || *a.RuleID != ruleID || a.DeviceID != dev ||
		a.Kind != "metric" || a.Severity != "warning" || a.Title != "Disk almost full: web-1 (/data)" ||
		a.Detail != "disk.usage{/data} = 95.46 (threshold > 90)" || a.Value == nil || *a.Value != 95.456 ||
		a.FiredAt != now || a.LastNotifiedAt != now {
		t.Fatalf("unexpected alert row: %+v", a)
	}

	sent := e.out.take()
	if len(sent) != 1 {
		t.Fatalf("sent: %+v", sent)
	}
	got := sent[0].Msg
	if !got.At.Equal(e.clk.Now()) {
		t.Fatalf("At = %v, want the current time", got.At)
	}
	got.At = time.Time{}
	want := notify.Message{Event: notify.EventFired, Severity: "warning", Title: "Disk almost full: web-1 (/data)",
		Body: "disk.usage{/data} = 95.46 (threshold > 90)", Device: "web-1",
		URL: fmt.Sprintf("https://mon.example.com/devices/%d", dev)}
	if got != want || !reflect.DeepEqual(sent[0].IDs, []int64{3, 5}) {
		t.Fatalf("message:\n got %+v (ids %v)\nwant %+v", got, sent[0].IDs, want)
	}

	ev := e.nextEvent()
	var payload struct {
		ID         int64  `json:"id"`
		DeviceName string `json:"device_name"`
		ResolvedAt *int64 `json:"resolved_at"`
	}
	if err := json.Unmarshal(ev.Data, &payload); err != nil {
		t.Fatal(err)
	}
	if ev.Topic != stream.TopicAlerts || ev.Name != "alert.fired" || payload.ID != a.ID || payload.DeviceName != "web-1" || payload.ResolvedAt != nil {
		t.Fatalf("event: %s %s %s", ev.Topic, ev.Name, ev.Data)
	}

	e.clk.Advance(20 * time.Second)
	e.sample(dev, "disk.usage", "/data", 70)
	e.tick()
	sent = e.out.take()
	if len(sent) != 1 || sent[0].Msg.Event != notify.EventResolved || sent[0].Msg.Body != "Recovered after 20s. disk.usage{/data} = 95.46 (threshold > 90)" {
		t.Fatalf("resolved message: %+v", sent)
	}
	if ev := e.nextEvent(); ev.Name != "alert.resolved" {
		t.Fatalf("event: %s", ev.Name)
	}
}

func TestLessThanRuleWithoutRecoverThreshold(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("db-1", "")
	e.rule(store.AlertRule{Name: "Low free memory", Kind: "metric", Metric: "mem.free_pct", Label: "", Op: "<", Threshold: 10})

	e.sample(dev, "mem.free_pct", "", 5)
	e.tick()
	if len(e.firing()) != 1 {
		t.Fatal("did not fire below the threshold")
	}
	e.clk.Advance(10 * time.Second)
	e.sample(dev, "mem.free_pct", "", 10) // no longer below: recovered
	e.tick()
	if len(e.firing()) != 0 {
		t.Fatal("did not resolve at the threshold")
	}
}

func TestNoDataNeitherFiresNorResolves(t *testing.T) {
	e := newEngEnv(t)
	e.eng.SetReportInterval(30 * time.Second)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90})

	e.sample(dev, "cpu.usage", "", 95)
	e.clk.Advance(91 * time.Second) // older than 3 x 30s
	e.tick()
	if len(e.firing()) != 0 {
		t.Fatal("fired on stale data")
	}

	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	if len(e.firing()) != 1 {
		t.Fatal("did not fire on fresh data")
	}
	e.clk.Advance(10 * time.Minute) // the device stopped reporting
	e.tick()
	if len(e.firing()) != 1 {
		t.Fatal("resolved without data")
	}
}

func TestDatabaseFirstTransitions(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90})
	realInsert, realResolve := e.eng.insertAlert, e.eng.resolveAlert

	e.eng.insertAlert = func(context.Context, *store.Alert) (int64, error) { return 0, errors.New("disk full") }
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	if len(e.eng.states) != 0 || len(e.out.take()) != 0 {
		t.Fatal("state changed or notification sent although the insert failed")
	}
	e.eng.insertAlert = realInsert
	e.tick()
	if len(e.firing()) != 1 || !reflect.DeepEqual(eventsOf(e.out.take()), []string{"fired"}) {
		t.Fatal("did not fire once the insert worked again")
	}

	e.eng.resolveAlert = func(context.Context, int64, int64) error { return errors.New("disk full") }
	e.clk.Advance(10 * time.Second)
	e.sample(dev, "cpu.usage", "", 10)
	e.tick()
	if len(e.eng.states) != 1 || len(e.out.take()) != 0 {
		t.Fatal("state changed or notification sent although the resolve failed")
	}
	e.eng.resolveAlert = realResolve
	e.tick()
	if len(e.firing()) != 0 || !reflect.DeepEqual(eventsOf(e.out.take()), []string{"resolved"}) {
		t.Fatal("did not resolve once the update worked again")
	}
}

func TestRestartRecovery(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90, RepeatSec: 1800})
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	e.out.take()

	// A new engine on the same database plays the role of the restarted hub.
	eng2 := NewEngine(e.st, nil, nil, e.bus, e.clk, "")
	out2 := &fakeSender{}
	eng2.n = out2
	if err := eng2.load(context.Background()); err != nil {
		t.Fatalf("load: %v", err)
	}
	e.clk.Advance(10 * time.Second)
	e.sample(dev, "cpu.usage", "", 96)
	if err := eng2.evalOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(e.all()) != 1 || len(out2.take()) != 0 {
		t.Fatal("restart produced a duplicate alert or notification")
	}
	e.clk.Advance(10 * time.Second)
	e.sample(dev, "cpu.usage", "", 10)
	if err := eng2.evalOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	sent := out2.take()
	if len(e.firing()) != 0 || len(sent) != 1 || sent[0].Msg.Event != notify.EventResolved || sent[0].Msg.Device != "web-1" {
		t.Fatalf("recovered alert was not resolved after restart: %+v", sent)
	}
}

func TestLoadSeedsDefaultRulesOnce(t *testing.T) {
	e := newEngEnv(t)
	if err := e.eng.load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := e.eng.load(context.Background()); err != nil {
		t.Fatal(err)
	}
	rules, _ := e.st.ListAlertRules(context.Background())
	// The phase-1 defaults plus the v0.3 defaults, each set written once.
	if want := 5 + len(seedRulesV2()); len(rules) != want {
		t.Fatalf("%d rules after two loads, want %d", len(rules), want)
	}
}

func TestSilenceSuppressesAndCatchesUp(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "edge")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90, RepeatSec: 1800})
	now := e.clk.Now().UnixMilli()
	if _, err := e.st.CreateSilence(context.Background(), &store.Silence{ScopeType: "group", ScopeValue: "edge", StartsAt: now, EndsAt: now + 600_000, CreatedBy: "alice", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}

	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	firing := e.firing()
	if len(firing) != 1 || firing[0].LastNotifiedAt != 0 {
		t.Fatalf("alert must be recorded with last_notified_at=0 during a silence: %+v", firing)
	}
	if ev := e.nextEvent(); ev.Name != "alert.fired" {
		t.Fatalf("the panel must still see the alert: %s", ev.Name)
	}
	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("notified during a silence: %+v", sent)
	}

	e.clk.Advance(599 * time.Second)
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("notified during a silence: %+v", sent)
	}

	e.clk.Advance(time.Second) // the silence has ended; the alert is still firing
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	sent := e.out.take()
	if len(sent) != 1 || sent[0].Msg.Event != notify.EventFired || !sent[0].Msg.At.Equal(e.clk.Now()) {
		t.Fatalf("catch-up notification missing: %+v", sent)
	}
	if got := e.firing()[0].LastNotifiedAt; got != e.clk.Now().UnixMilli() {
		t.Fatalf("last_notified_at = %d", got)
	}

	e.clk.Advance(10 * time.Second)
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("caught up twice: %+v", sent)
	}
}

// An alert acknowledged while it was silenced gets no catch-up "fired" when
// the silence ends: the user has seen it already. Nor is it repeated.
func TestAckedDuringSilenceGetsNoCatchUp(t *testing.T) {
	e := newEngEnv(t)
	ctx := context.Background()
	dev := e.device("web-1", "edge")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90, RepeatSec: 60})
	now := e.clk.Now().UnixMilli()
	if _, err := e.st.CreateSilence(ctx, &store.Silence{ScopeType: "global", StartsAt: now, EndsAt: now + 600_000, CreatedBy: "alice", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	firing := e.firing()
	if len(firing) != 1 || firing[0].LastNotifiedAt != 0 {
		t.Fatalf("firing = %+v", firing)
	}

	// Acknowledge it as the ack route does: the row and the engine's copy.
	ackAt := e.clk.Now().UnixMilli()
	if err := e.st.AckAlert(ctx, firing[0].ID, "bob", ackAt); err != nil {
		t.Fatal(err)
	}
	e.eng.mu.Lock()
	for _, st := range e.eng.states {
		if st.alert != nil && st.alert.ID == firing[0].ID {
			st.alert.AckedBy, st.alert.AckedAt = "bob", &ackAt
		}
	}
	e.eng.mu.Unlock()

	e.clk.Advance(600 * time.Second) // the silence has ended; the alert is still firing
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("catch-up sent for an alert acknowledged during the silence: %+v", sent)
	}
	e.clk.Advance(120 * time.Second)
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("acknowledged alert notified later: %+v", sent)
	}
}

func TestFiredAndResolvedInsideSilenceStaysQuiet(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90})
	now := e.clk.Now().UnixMilli()
	if _, err := e.st.CreateSilence(context.Background(), &store.Silence{ScopeType: "global", StartsAt: now, EndsAt: now + 60_000, CreatedBy: "alice", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	e.clk.Advance(10 * time.Second)
	e.sample(dev, "cpu.usage", "", 10)
	e.tick()
	if all := e.all(); len(all) != 1 || all[0].ResolvedAt == nil {
		t.Fatalf("alert not recorded and resolved: %+v", all)
	}
	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("notified: %+v", sent)
	}

	// Fired during a silence, resolved after it but before any catch-up could
	// happen in the same tick: still no "resolved" for an alert nobody heard of.
	e.clk.Advance(10 * time.Second)
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	e.clk.Advance(60 * time.Second)
	e.sample(dev, "cpu.usage", "", 10)
	e.tick()
	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("resolved notification for a never-notified alert: %+v", sent)
	}
}

func TestRepeat(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90, RepeatSec: 1800})
	quiet := e.device("web-2", "")
	e.rule(store.AlertRule{Name: "High CPU usage", ScopeType: "device", ScopeValue: fmt.Sprint(quiet), Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90, RepeatSec: 0})

	feed := func() {
		e.sample(dev, "cpu.usage", "", 95)
		e.sample(quiet, "cpu.usage", "", 95)
		e.tick()
	}
	feed()
	if got := eventsOf(e.out.take()); !reflect.DeepEqual(got, []string{"fired", "fired"}) {
		t.Fatalf("sent %v", got)
	}
	e.clk.Advance(1790 * time.Second)
	feed()
	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("repeated too early: %+v", sent)
	}
	e.clk.Advance(10 * time.Second)
	feed()
	sent := e.out.take()
	if len(sent) != 1 || sent[0].Msg.Event != notify.EventRepeat || sent[0].Msg.Device != "web-1" ||
		sent[0].Msg.Body != "cpu.usage = 95 (threshold > 90)\nFiring since 2027-01-15 08:00:00 UTC" {
		t.Fatalf("repeat: %+v", sent)
	}
	e.clk.Advance(1790 * time.Second)
	feed()
	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("repeat interval not restarted: %+v", sent)
	}
}

// tickClock reports every NewTicker call so the Run test knows when the loop is ready.
type tickClock struct {
	*clock.Fake
	tickers chan struct{}
}

func (c *tickClock) NewTicker(d time.Duration) clock.Ticker {
	t := c.Fake.NewTicker(d)
	c.tickers <- struct{}{}
	return t
}

func TestRulesAtTheSameLevelFireIndependently(t *testing.T) {
	e := newEngEnv(t)
	d1, d2 := e.device("web-1", ""), e.device("web-2", "")
	warn := e.rule(store.AlertRule{Name: "CPU warning", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 80, Severity: "warning"})
	crit := e.rule(store.AlertRule{Name: "CPU critical", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90, Severity: "critical"})
	own := e.rule(store.AlertRule{Name: "CPU on web-2", ScopeType: "device", ScopeValue: fmt.Sprint(d2),
		Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 95, Severity: "critical"})

	steps := []struct {
		note         string
		v1, v2       float64
		want1, want2 []int64 // ids of the rules with a firing alert on web-1 / web-2
		wantSent     []string
	}{
		{"below every threshold", 70, 70, nil, nil, nil},
		{"only the warning rule fires; web-2 follows its own rule", 85, 85, []int64{warn}, nil, []string{"fired"}},
		{"the critical rule fires as well, as a second alert", 92, 92, []int64{warn, crit}, nil, []string{"fired"}},
		{"the device rule fires on web-2; the global rules never do", 92, 96, []int64{warn, crit}, []int64{own}, []string{"fired"}},
		{"critical resolves on its own, warning stays", 85, 96, []int64{warn}, []int64{own}, []string{"resolved"}},
		{"everything resolves", 70, 70, nil, nil, []string{"resolved", "resolved"}},
	}
	for _, s := range steps {
		e.clk.Advance(10 * time.Second)
		e.sample(d1, "cpu.usage", "", s.v1)
		e.sample(d2, "cpu.usage", "", s.v2)
		e.tick()
		got := map[int64][]int64{}
		for _, a := range e.firing() {
			if a.RuleID == nil {
				t.Fatalf("%s: metric alert without a rule id: %+v", s.note, a)
			}
			got[a.DeviceID] = append(got[a.DeviceID], *a.RuleID)
		}
		if !reflect.DeepEqual(got[d1], s.want1) || !reflect.DeepEqual(got[d2], s.want2) {
			t.Fatalf("%s: firing rules web-1 %v web-2 %v, want %v and %v", s.note, got[d1], got[d2], s.want1, s.want2)
		}
		if sent := eventsOf(e.out.take()); fmt.Sprint(sent) != fmt.Sprint(s.wantSent) {
			t.Fatalf("%s: sent %v, want %v", s.note, sent, s.wantSent)
		}
	}
	// Three alerts were recorded in total, each under its own dedup key.
	keys := map[string]bool{}
	for _, a := range e.all() {
		keys[a.Key] = true
	}
	want := map[string]bool{
		fmt.Sprintf("rule:%d:dev:%d:", warn, d1): true,
		fmt.Sprintf("rule:%d:dev:%d:", crit, d1): true,
		fmt.Sprintf("rule:%d:dev:%d:", own, d2):  true,
	}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("alert keys %v, want %v", keys, want)
	}
}

func TestRunEvaluatesEveryTenSeconds(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90})
	e.sample(dev, "cpu.usage", "", 95)

	tc := &tickClock{Fake: e.clk, tickers: make(chan struct{}, 1)}
	eng := NewEngine(e.st, nil, nil, e.bus, tc, "")
	eng.n = e.out
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		eng.Run(ctx)
		close(done)
	}()
	recv(t, tc.tickers) // load finished, the ticker exists; nothing was evaluated yet
	if n := len(e.firing()); n != 0 {
		t.Fatalf("%d alerts before the first tick", n)
	}

	e.clk.Advance(evalInterval)
	if ev := e.nextEvent(); ev.Name != "alert.fired" {
		t.Fatalf("event: %s", ev.Name)
	}
	cancel()
	recv(t, done)
}

func TestCorruptRuleKeepsTheLastGoodRuleSet(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90})
	other := e.rule(store.AlertRule{Name: "High memory usage", Kind: "metric", Metric: "mem.usage", Label: "", Threshold: 90})
	e.sample(dev, "cpu.usage", "", 50)
	e.tick() // the rule set is loaded; nothing fires
	if n := len(e.firing()); n != 0 {
		t.Fatalf("%d alerts before the breach", n)
	}

	e.exec(`UPDATE alert_rules SET channel_ids='not json' WHERE id=?`, other)
	if _, err := e.st.ListAlertRules(context.Background()); err == nil {
		t.Fatal("the corrupt row did not make ListAlertRules fail")
	}
	e.clk.Advance(10 * time.Second)
	e.sample(dev, "cpu.usage", "", 95)
	e.tick() // evaluates with the last good rule set
	if firing := e.firing(); len(firing) != 1 || firing[0].Title != "High CPU usage: web-1" {
		t.Fatalf("the engine stopped evaluating on a corrupt rule: %+v", firing)
	}
	if e.eng.lastRulesErrLog.IsZero() {
		t.Fatal("the read error was not logged")
	}

	// An engine that never loaded a rule set has nothing to fall back to.
	eng2 := NewEngine(e.st, nil, nil, e.bus, e.clk, "")
	eng2.n = &fakeSender{}
	if err := eng2.evalOnce(context.Background()); err == nil {
		t.Fatal("evalOnce without any good rule set did not report the error")
	}

	// Once the rules read again, the log rate limit starts over.
	e.exec(`UPDATE alert_rules SET channel_ids='[]' WHERE id=?`, other)
	e.clk.Advance(10 * time.Second)
	e.tick()
	if !e.eng.lastRulesErrLog.IsZero() {
		t.Fatal("the log rate limit was not reset after a successful read")
	}
}

// noEvent fails if an SSE event is waiting; Publish delivers synchronously.
func (e *engEnv) noEvent() {
	e.t.Helper()
	select {
	case ev := <-e.events:
		e.t.Fatalf("unexpected event %s %s", ev.Name, ev.Data)
	default:
	}
}

func TestInsertConflictAdoptsTheFiringRow(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	ruleID := e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90})
	key := fmt.Sprintf("rule:%d:dev:%d:", ruleID, dev)
	earlier := e.clk.Now().UnixMilli() - 60_000
	rowID, err := e.st.InsertAlert(context.Background(), &store.Alert{RuleID: &ruleID, DeviceID: dev, Key: key, Kind: "metric",
		Severity: "warning", Title: "High CPU usage: web-1", Detail: "cpu.usage = 95 (threshold > 90)", FiredAt: earlier, LastNotifiedAt: earlier})
	if err != nil {
		t.Fatal(err)
	}

	e.sample(dev, "cpu.usage", "", 95)
	e.tick() // the engine does not know the row: its insert conflicts
	if all := e.all(); len(all) != 1 || all[0].ID != rowID {
		t.Fatalf("want only the pre-existing row, got %+v", all)
	}
	s := e.eng.states[key]
	if s == nil || s.phase != phaseFiring || s.alert == nil || s.alert.ID != rowID || s.alert.FiredAt != earlier {
		t.Fatalf("existing row not adopted: %+v", s)
	}
	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("adoption notified: %+v", sent)
	}
	e.noEvent()

	e.clk.Advance(10 * time.Second)
	e.sample(dev, "cpu.usage", "", 10)
	e.tick()
	if all := e.all(); len(all) != 1 || all[0].ResolvedAt == nil || *all[0].ResolvedAt != e.clk.Now().UnixMilli() {
		t.Fatalf("adopted row not resolved: %+v", all)
	}
	if got := eventsOf(e.out.take()); !reflect.DeepEqual(got, []string{"resolved"}) {
		t.Fatalf("sent %v", got)
	}
	if ev := e.nextEvent(); ev.Name != "alert.resolved" {
		t.Fatalf("event: %s", ev.Name)
	}
}

func TestSetNotifiedFailureRetriesNextCycle(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90, RepeatSec: 60})
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	fired := e.clk.Now().UnixMilli()
	e.out.take()

	realSet := e.eng.setNotified
	e.eng.setNotified = func(context.Context, int64, int64) error { return errors.New("disk full") }
	e.clk.Advance(60 * time.Second)
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("sent although last_notified_at could not be written: %+v", sent)
	}
	if got := e.firing()[0].LastNotifiedAt; got != fired {
		t.Fatalf("last_notified_at = %d, want %d", got, fired)
	}

	e.eng.setNotified = realSet
	e.clk.Advance(10 * time.Second)
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	if got := eventsOf(e.out.take()); !reflect.DeepEqual(got, []string{"repeat"}) {
		t.Fatalf("sent %v, want the retried repeat", got)
	}
	if got := e.firing()[0].LastNotifiedAt; got != e.clk.Now().UnixMilli() {
		t.Fatalf("last_notified_at = %d", got)
	}
}

func TestLessThanRuleHysteresis(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("db-1", "")
	e.rule(store.AlertRule{Name: "Low free memory", Kind: "metric", Metric: "mem.free_pct", Label: "", Op: "<", Threshold: 10, RecoverThreshold: f64(20)})

	steps := []struct {
		note       string
		value      float64
		wantFiring int
	}{
		{"not below the threshold", 10, 0},
		{"below the threshold fires", 5, 1},
		{"back over the threshold but under the recover threshold stays firing", 15, 1},
		{"equal to the recover threshold is not recovered", 20, 1},
		{"above the recover threshold resolves", 21, 0},
	}
	for _, s := range steps {
		e.clk.Advance(10 * time.Second)
		e.sample(dev, "mem.free_pct", "", s.value)
		e.tick()
		if got := len(e.firing()); got != s.wantFiring {
			t.Fatalf("%s: %d firing alerts, want %d", s.note, got, s.wantFiring)
		}
	}
}

func TestPendingSurvivesANoDataCycle(t *testing.T) {
	e := newEngEnv(t)
	e.eng.SetReportInterval(30 * time.Second)
	dev := e.device("web-1", "")
	ruleID := e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90, DurationSec: 120})
	key := fmt.Sprintf("rule:%d:dev:%d:", ruleID, dev)

	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	start := e.clk.Now().UnixMilli()
	e.clk.Advance(100 * time.Second) // older than 3 x 30s: no data
	e.tick()
	if s := e.eng.states[key]; s == nil || s.phase != phasePending || s.since != start {
		t.Fatalf("pending state not kept across a no-data cycle: %+v", s)
	}
	e.clk.Advance(20 * time.Second)
	e.sample(dev, "cpu.usage", "", 95)
	e.tick() // 120s since the pending clock started
	if len(e.firing()) != 1 {
		t.Fatal("the pending clock restarted after the no-data cycle")
	}
}

func TestRepeatSkippedForAckedAlert(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	ruleID := e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90, RepeatSec: 1800})
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	e.out.take()

	acked := e.clk.Now().UnixMilli()
	e.eng.states[fmt.Sprintf("rule:%d:dev:%d:", ruleID, dev)].alert.AckedAt = &acked
	e.clk.Advance(1800 * time.Second)
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("repeated an acknowledged alert: %+v", sent)
	}
}

func TestNotifiedAlertResolvedDuringSilenceStaysQuiet(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90})
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	if got := eventsOf(e.out.take()); !reflect.DeepEqual(got, []string{"fired"}) {
		t.Fatalf("sent %v", got)
	}
	if ev := e.nextEvent(); ev.Name != "alert.fired" {
		t.Fatalf("event: %s", ev.Name)
	}

	now := e.clk.Now().UnixMilli()
	if _, err := e.st.CreateSilence(context.Background(), &store.Silence{ScopeType: "global", StartsAt: now, EndsAt: now + 600_000, CreatedBy: "alice", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	e.clk.Advance(10 * time.Second)
	e.sample(dev, "cpu.usage", "", 10)
	e.tick()
	if all := e.all(); len(all) != 1 || all[0].ResolvedAt == nil {
		t.Fatalf("alert not resolved during the silence: %+v", all)
	}
	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("resolved notification sent during a silence: %+v", sent)
	}
	if ev := e.nextEvent(); ev.Name != "alert.resolved" {
		t.Fatalf("the panel must still see the resolution: %s", ev.Name)
	}
}
