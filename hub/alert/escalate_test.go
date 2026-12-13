package alert

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

type sentEscalation struct {
	channels []int64
	msg      notify.Message
}

type escFakeSender struct{ sent []sentEscalation }

func (f *escFakeSender) Send(channelIDs []int64, msg notify.Message) {
	f.sent = append(f.sent, sentEscalation{channelIDs, msg})
}

type escEnv struct {
	t      *testing.T
	st     *store.Store
	clk    *clock.Fake
	sender *escFakeSender
	x      *escalator
	dev    int64
	alerts int
}

func newEscEnv(t *testing.T) *escEnv {
	t.Helper()
	st, clk := newP2Store(t)
	dev, err := st.CreateDevice(context.Background(), "web-1", "edge", "hash-1", "")
	if err != nil {
		t.Fatal(err)
	}
	p2ExecSQL(t, st, `DELETE FROM alert_rules`) // start without any seeded default rules
	sender := &escFakeSender{}
	return &escEnv{t: t, st: st, clk: clk, sender: sender, dev: dev,
		x: newEscalator(st, sender, clk, "https://mon.example.com/")}
}

func (e *escEnv) rule(scopeType, scopeValue, kind string, afterSec int, channels string) int64 {
	e.t.Helper()
	return p2ExecSQL(e.t, e.st, `INSERT INTO alert_rules
		(name, scope_type, scope_value, kind, escalate_after_sec, escalate_channel_ids, created_at)
		VALUES ('r', ?, ?, ?, ?, ?, 1)`, scopeType, scopeValue, kind, afterSec, channels)
}

// alert inserts a firing alert that fired "now". ruleID 0 means no rule id.
func (e *escEnv) alert(ruleID int64, kind string) int64 {
	e.t.Helper()
	e.alerts++
	var rid any
	if ruleID != 0 {
		rid = ruleID
	}
	return p2ExecSQL(e.t, e.st, `INSERT INTO alerts (rule_id, device_id, key, kind, severity, title, detail, fired_at)
		VALUES (?, ?, ?, ?, 'critical', 'CPU high', 'cpu.usage = 97 (> 90)', ?)`,
		rid, e.dev, fmt.Sprintf("key-%d", e.alerts), kind, e.clk.Now().UnixMilli())
}

func (e *escEnv) tick() {
	e.t.Helper()
	if err := e.x.tick(context.Background()); err != nil {
		e.t.Fatal(err)
	}
}

func (e *escEnv) escalatedAt(alertID int64) (int64, bool) {
	e.t.Helper()
	var at *int64
	if err := e.st.Reader().QueryRow(`SELECT escalated_at FROM alerts WHERE id = ?`, alertID).Scan(&at); err != nil {
		e.t.Fatal(err)
	}
	if at == nil {
		return 0, false
	}
	return *at, true
}

func TestEscalatesOnceAfterDelay(t *testing.T) {
	e := newEscEnv(t)
	r := e.rule("global", "", "metric", 600, "[7,8]")
	a := e.alert(r, "metric")
	firedAt := e.clk.Now()

	e.clk.Advance(599 * time.Second)
	e.tick()
	if len(e.sender.sent) != 0 {
		t.Fatalf("escalated after 599s: %+v", e.sender.sent)
	}
	if _, ok := e.escalatedAt(a); ok {
		t.Fatal("escalated_at set before the delay elapsed")
	}

	e.clk.Advance(time.Second)
	e.tick()
	if len(e.sender.sent) != 1 {
		t.Fatalf("%d messages after 600s, want 1", len(e.sender.sent))
	}
	got := e.sender.sent[0]
	want := notify.Message{
		Event: notify.EventEscalated, Severity: "critical", Title: "CPU high",
		Body:   "cpu.usage = 97 (> 90)\nFiring for 10m0s and not acknowledged.",
		Device: "web-1", URL: "https://mon.example.com/alerts", At: firedAt.Add(600 * time.Second),
		AlertID: a,
	}
	if !reflect.DeepEqual(got.channels, []int64{7, 8}) || got.msg != want {
		t.Fatalf("sent %+v to %v\nwant %+v to [7 8]", got.msg, got.channels, want)
	}
	if at, ok := e.escalatedAt(a); !ok || at != e.clk.Now().UnixMilli() {
		t.Fatalf("escalated_at = (%d, %v), want %d", at, ok, e.clk.Now().UnixMilli())
	}

	// Never a second time.
	e.clk.Advance(time.Hour)
	e.tick()
	if len(e.sender.sent) != 1 {
		t.Fatalf("escalated again: %d messages", len(e.sender.sent))
	}
}

func TestDoesNotEscalate(t *testing.T) {
	cases := []struct {
		name  string
		setup func(e *escEnv)
	}{
		{"rule without escalation", func(e *escEnv) {
			e.alert(e.rule("global", "", "metric", 0, "[7]"), "metric")
		}},
		{"acknowledged alert", func(e *escEnv) {
			a := e.alert(e.rule("global", "", "metric", 60, "[7]"), "metric")
			p2ExecSQL(e.t, e.st, `UPDATE alerts SET acked_by = 'op', acked_at = 1 WHERE id = ?`, a)
		}},
		{"resolved alert", func(e *escEnv) {
			a := e.alert(e.rule("global", "", "metric", 60, "[7]"), "metric")
			p2ExecSQL(e.t, e.st, `UPDATE alerts SET resolved_at = 1 WHERE id = ?`, a)
		}},
		{"rule disabled after the alert fired", func(e *escEnv) {
			r := e.rule("global", "", "metric", 60, "[7]")
			e.alert(r, "metric")
			p2ExecSQL(e.t, e.st, `UPDATE alert_rules SET enabled = 0 WHERE id = ?`, r)
		}},
		{"rule-less alert with no matching rule kind", func(e *escEnv) {
			e.rule("global", "", "offline", 60, "[7]")
			e.alert(0, "probe")
		}},
		{"rule-less alert: more specific rule without escalation wins", func(e *escEnv) {
			e.rule("global", "", "probe", 60, "[7]")
			e.rule("group", "edge", "probe", 0, "[]")
			e.alert(0, "probe")
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEscEnv(t)
			c.setup(e)
			e.clk.Advance(24 * time.Hour)
			e.tick()
			if len(e.sender.sent) != 0 {
				t.Fatalf("unexpected escalation: %+v", e.sender.sent)
			}
		})
	}
}

func TestEscalatesRuleLessAlertViaMostSpecificRule(t *testing.T) {
	e := newEscEnv(t)
	e.rule("global", "", "probe", 3600, "[1]")
	e.rule("group", "edge", "probe", 60, "[2]")
	e.rule("group", "edge", "metric", 60, "[3]") // other kind: ignored
	a := e.alert(0, "probe")

	e.clk.Advance(60 * time.Second)
	e.tick()
	if len(e.sender.sent) != 1 || !reflect.DeepEqual(e.sender.sent[0].channels, []int64{2}) {
		t.Fatalf("sent = %+v, want one message to channel 2", e.sender.sent)
	}
	if _, ok := e.escalatedAt(a); !ok {
		t.Fatal("escalated_at not set")
	}
}

func TestEscalationToAllChannelsWhenListEmpty(t *testing.T) {
	e := newEscEnv(t)
	e.alert(e.rule("global", "", "metric", 60, "[]"), "metric")
	e.clk.Advance(time.Minute)
	e.tick()
	if len(e.sender.sent) != 1 || len(e.sender.sent[0].channels) != 0 {
		t.Fatalf("sent = %+v, want one message with an empty channel list", e.sender.sent)
	}
}

func TestEscalationWaitsForSilenceToEnd(t *testing.T) {
	e := newEscEnv(t)
	a := e.alert(e.rule("global", "", "metric", 60, "[7]"), "metric")
	silenced := true
	e.x.silenced = func(_ context.Context, deviceID, probeID int64) bool {
		if probeID != 0 {
			t.Errorf("silence looked up for probe %d on a metric alert, want 0", probeID)
		}
		return silenced && deviceID == e.dev
	}

	e.clk.Advance(time.Hour)
	e.tick()
	if len(e.sender.sent) != 0 {
		t.Fatal("escalated while silenced")
	}
	if _, ok := e.escalatedAt(a); ok {
		t.Fatal("alert marked as escalated while silenced")
	}

	silenced = false
	e.tick()
	if len(e.sender.sent) != 1 {
		t.Fatalf("%d messages after the silence ended, want 1", len(e.sender.sent))
	}
}

// Alerts of probes run by the hub itself have device_id NULL (migration 3).
// They escalate like any other alert: the message names the "hub", the
// silence check is asked about device 0 (and about the probe for a probe
// alert), and for rule-less alerts only global rules can match.
func TestEscalatesAlertWithoutDevice(t *testing.T) {
	e := newEscEnv(t)
	// Rules for the test device and its group: they must not match an alert
	// without a device.
	e.rule("device", fmt.Sprint(e.dev), "probe", 60, "[9]")
	e.rule("group", "edge", "probe", 60, "[8]")
	e.rule("global", "", "probe", 60, "[2]") // the only rule that applies
	byRule := e.rule("global", "", "metric", 60, "[3]")
	insert := func(key string, ruleID any, kind string) int64 {
		return p2ExecSQL(t, e.st, `INSERT INTO alerts (rule_id, device_id, key, kind, severity, title, detail, fired_at)
			VALUES (?, NULL, ?, ?, 'critical', 'Probe down', 'timeout', ?)`, ruleID, key, kind, e.clk.Now().UnixMilli())
	}
	ruleLess := insert("probe:41", nil, "probe") // phase-1 dedup key of probe 41
	withRule := insert("nodev-2", byRule, "metric")

	// The silence check is asked about device 0, with the probe id for the
	// probe alert and 0 for the metric alert.
	globalSilence := true
	var probeIDs []int64
	e.x.silenced = func(_ context.Context, deviceID, probeID int64) bool {
		if deviceID != 0 {
			t.Errorf("silence looked up for device %d, want 0", deviceID)
		}
		probeIDs = append(probeIDs, probeID)
		return globalSilence
	}

	e.clk.Advance(time.Minute)
	e.tick()
	if len(e.sender.sent) != 0 {
		t.Fatalf("escalated during a global silence: %+v", e.sender.sent)
	}
	if !reflect.DeepEqual(probeIDs, []int64{41, 0}) {
		t.Fatalf("silence looked up for probes %v, want [41 0]", probeIDs)
	}
	globalSilence = false
	e.tick()
	if len(e.sender.sent) != 2 {
		t.Fatalf("%d messages, want 2", len(e.sender.sent))
	}
	// Like the engine's own messages, they name the device "hub" and link to
	// the probes page, as there is no device page.
	const probesURL = "https://mon.example.com/probes"
	if got := e.sender.sent[0]; !reflect.DeepEqual(got.channels, []int64{2}) || got.msg.Device != "hub" ||
		got.msg.Event != notify.EventEscalated || got.msg.URL != probesURL {
		t.Errorf("rule-less alert: sent %+v to %v, want an escalation for the hub to [2]", got.msg, got.channels)
	}
	if got := e.sender.sent[1]; !reflect.DeepEqual(got.channels, []int64{3}) || got.msg.Device != "hub" || got.msg.URL != probesURL {
		t.Errorf("alert with rule: sent %+v to %v, want an escalation for the hub to [3]", got.msg, got.channels)
	}
	for _, id := range []int64{ruleLess, withRule} {
		if _, ok := e.escalatedAt(id); !ok {
			t.Errorf("alert %d not marked as escalated", id)
		}
	}
}

func TestEscalationMessageWithoutPublicURL(t *testing.T) {
	e := newEscEnv(t)
	e.x = newEscalator(e.st, e.sender, e.clk, "")
	a := e.alert(e.rule("global", "", "metric", 60, "[7]"), "metric")
	p2ExecSQL(t, e.st, `UPDATE alerts SET detail = '' WHERE id = ?`, a)
	e.clk.Advance(90 * time.Second)
	e.tick()
	if len(e.sender.sent) != 1 {
		t.Fatalf("%d messages, want 1", len(e.sender.sent))
	}
	m := e.sender.sent[0].msg
	if m.URL != "" || m.Body != "Firing for 1m30s and not acknowledged." {
		t.Fatalf("message = %+v", m)
	}
}

// A rule-less (probe) alert escalates under the rule the engine fired it
// with: of several probe rules at the most specific level, the one with the
// lowest threshold, and of equal thresholds the one with the lowest id.
func TestRuleLessAlertUsesTheEnginesProbeRule(t *testing.T) {
	cases := []struct {
		name  string
		rules []string // inserted in this order: "threshold escalate_after_sec channels"
		want  []int64  // channels of the single escalation, nil = none
	}{
		{"lowest threshold wins over lower id", []string{"3 0 []", "1 600 [9]"}, []int64{9}},
		{"lowest threshold without escalation", []string{"1 0 []", "3 600 [9]"}, nil},
		{"equal thresholds: lowest id", []string{"2 600 [4]", "2 600 [5]"}, []int64{4}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEscEnv(t)
			for _, r := range c.rules {
				var threshold, after int
				var channels string
				if _, err := fmt.Sscan(r, &threshold, &after, &channels); err != nil {
					t.Fatal(err)
				}
				p2ExecSQL(t, e.st, `INSERT INTO alert_rules
					(name, scope_type, kind, threshold, escalate_after_sec, escalate_channel_ids, created_at)
					VALUES ('r', 'global', 'probe', ?, ?, ?, 1)`, threshold, after, channels)
			}
			e.alert(0, "probe")
			e.clk.Advance(time.Hour)
			e.tick()
			switch {
			case c.want == nil && len(e.sender.sent) != 0:
				t.Fatalf("sent %+v, want no escalation", e.sender.sent)
			case c.want != nil && (len(e.sender.sent) != 1 || !reflect.DeepEqual(e.sender.sent[0].channels, c.want)):
				t.Fatalf("sent %+v, want one escalation to %v", e.sender.sent, c.want)
			}
		})
	}
}

// The engine's silence check for escalation follows the same rules as its
// evaluation: device and group silences cover the device's alerts, a probe
// silence covers that probe only, and a device-less alert (a probe the hub
// runs itself) is covered only by a global silence or one for its probe.
// Recurring silences hold escalation inside their window only. Once a
// silence ends, the alert escalates.
func TestEngineEscalationHonoursSilences(t *testing.T) {
	ctx := context.Background()
	e := newEngEnv(t)
	e.exec(`DELETE FROM alert_rules`)
	quiet := e.device("quiet", "")
	grouped := e.device("grouped", "edge")
	loud := e.device("loud", "edge2")
	metric := e.rule(store.AlertRule{Name: "m", Kind: "metric", Metric: "cpu.usage", Threshold: 90, EscalateAfterSec: 60})
	e.rule(store.AlertRule{Name: "p", Kind: "probe", Threshold: 1, EscalateAfterSec: 60, EscalateChannelIDs: []int64{4}})
	now := e.clk.Now().UnixMilli()
	insert := func(dev any, key, kind string, ruleID any) int64 {
		var id int64
		err := e.st.Write(ctx, func(tx *sql.Tx) error {
			res, err := tx.Exec(`INSERT INTO alerts (rule_id, device_id, "key", kind, severity, title, detail, fired_at)
				VALUES (?, ?, ?, ?, 'critical', ?, 'd', ?)`, ruleID, dev, key, kind, key, now)
			if err != nil {
				return err
			}
			id, err = res.LastInsertId()
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	insert(quiet, "m-quiet", "metric", metric)
	insert(grouped, "m-grouped", "metric", metric)
	insert(loud, "m-loud", "metric", metric)
	insert(loud, "probe:7", "probe", nil) // probe 7 of a device, silenced by probe
	insert(nil, "probe:41", "probe", nil) // hub probe 41, silenced by probe
	insert(nil, "probe:42", "probe", nil) // hub probe 42: a group silence cannot cover it
	end := now + 10*60_000
	for _, s := range [][2]string{{"device", fmt.Sprint(quiet)}, {"group", "edge"}, {"probe", "7"}, {"probe", "41"}} {
		if _, err := e.st.CreateSilence(ctx, &store.Silence{ScopeType: s[0], ScopeValue: s[1], StartsAt: now, EndsAt: end,
			CreatedBy: "op", CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}

	titles := func() []string {
		var out []string
		for _, m := range e.out.take() {
			if m.Msg.Event != notify.EventEscalated {
				t.Errorf("event %q, want %q", m.Msg.Event, notify.EventEscalated)
			}
			out = append(out, m.Msg.Title)
		}
		return out
	}
	e.clk.Advance(2 * time.Minute)
	if err := e.eng.esc.tick(ctx); err != nil {
		t.Fatal(err)
	}
	if got := titles(); !reflect.DeepEqual(got, []string{"m-loud", "probe:42"}) {
		t.Fatalf("escalated during the silences: %v, want [m-loud probe:42]", got)
	}

	e.clk.Advance(10 * time.Minute) // every silence has ended
	if err := e.eng.esc.tick(ctx); err != nil {
		t.Fatal(err)
	}
	if got := titles(); !reflect.DeepEqual(got, []string{"m-quiet", "m-grouped", "probe:7", "probe:41"}) {
		t.Fatalf("escalated after the silences: %v, want [m-quiet m-grouped probe:7 probe:41]", got)
	}

	// A global silence covers device alerts and the hub's own probes alike.
	insert(loud, "m-global", "metric", metric)
	insert(nil, "probe:43", "probe", nil)
	at := e.clk.Now().UnixMilli()
	if _, err := e.st.CreateSilence(ctx, &store.Silence{ScopeType: "global", StartsAt: at, EndsAt: at + 10*60_000,
		CreatedBy: "op", CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
	e.clk.Advance(2 * time.Minute)
	if err := e.eng.esc.tick(ctx); err != nil {
		t.Fatal(err)
	}
	if got := titles(); len(got) != 0 {
		t.Fatalf("escalated during a global silence: %v", got)
	}
	e.clk.Advance(10 * time.Minute)
	if err := e.eng.esc.tick(ctx); err != nil {
		t.Fatal(err)
	}
	if got := titles(); !reflect.DeepEqual(got, []string{"m-global", "probe:43"}) {
		t.Fatalf("escalated after the global silence: %v, want [m-global probe:43]", got)
	}

	// Recurring (daily) silences, for a device and for a hub probe, hold
	// escalation inside their window only.
	insert(loud, "m-recur", "metric", metric)
	insert(nil, "probe:44", "probe", nil)
	local := e.clk.Now().UTC()
	at = e.clk.Now().UnixMilli()
	for _, s := range [][2]string{{"device", fmt.Sprint(loud)}, {"probe", "44"}} {
		if _, err := e.st.CreateSilence(ctx, &store.Silence{ScopeType: s[0], ScopeValue: s[1], StartsAt: at,
			CreatedBy: "op", CreatedAt: at, Recur: "daily", StartMinute: local.Hour()*60 + local.Minute(), DurationMin: 30,
			TZ: "UTC"}); err != nil {
			t.Fatal(err)
		}
	}
	e.clk.Advance(2 * time.Minute)
	if err := e.eng.esc.tick(ctx); err != nil {
		t.Fatal(err)
	}
	if got := titles(); len(got) != 0 {
		t.Fatalf("escalated inside a recurring silence window: %v", got)
	}
	e.clk.Advance(30 * time.Minute) // past today's window
	if err := e.eng.esc.tick(ctx); err != nil {
		t.Fatal(err)
	}
	if got := titles(); !reflect.DeepEqual(got, []string{"m-recur", "probe:44"}) {
		t.Fatalf("escalated after the recurring window: %v, want [m-recur probe:44]", got)
	}
}

// A rule whose escalation channel list is corrupt never escalates: an empty
// list would mean "every channel", so reading it as empty would broadcast.
// Its alert stays unmarked; the other rules escalate as usual.
func TestCorruptEscalationListNeverBroadcasts(t *testing.T) {
	// The corrupt rule is logged as an error; capture it, so the test output
	// stays clean and the rate limit (once per hour per rule) is checked.
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	e := newEscEnv(t)
	badRule := e.rule("global", "", "metric", 60, "not json")
	bad := e.alert(badRule, "metric")
	good := e.alert(e.rule("global", "", "offline", 60, "[7]"), "offline")
	e.clk.Advance(time.Hour)
	e.tick()
	e.tick()
	if len(e.sender.sent) != 1 || !reflect.DeepEqual(e.sender.sent[0].channels, []int64{7}) {
		t.Fatalf("sent %+v, want only the escalation of the valid rule to [7]", e.sender.sent)
	}
	if _, ok := e.escalatedAt(bad); ok {
		t.Error("alert of the corrupt rule marked as escalated")
	}
	if _, ok := e.escalatedAt(good); !ok {
		t.Error("alert of the valid rule not marked as escalated")
	}
	want := fmt.Sprintf("level=ERROR msg=\"alert: rule has a corrupt escalate_channel_ids, not escalating its alerts\" rule=%d", badRule)
	if n := strings.Count(logs.String(), want); n != 1 {
		t.Errorf("corrupt rule logged %d times over two ticks, want once (%q):\n%s", n, want, logs.String())
	}

	// Once the list is repaired, the held alert escalates to the repaired
	// list, exactly once.
	ch, err := e.st.CreateChannel(context.Background(), &store.Channel{Name: "ops", Type: "webhook",
		ConfigEnc: []byte("sealed"), Enabled: true, MinSeverity: "info"})
	if err != nil {
		t.Fatal(err)
	}
	p2ExecSQL(t, e.st, `UPDATE alert_rules SET escalate_channel_ids = ? WHERE id = ?`, fmt.Sprintf("[%d]", ch), badRule)
	e.tick()
	if len(e.sender.sent) != 2 || !reflect.DeepEqual(e.sender.sent[1].channels, []int64{ch}) {
		t.Fatalf("sent %+v, want a second escalation to [%d] after the repair", e.sender.sent, ch)
	}
	if _, ok := e.escalatedAt(bad); !ok {
		t.Error("alert of the repaired rule not marked as escalated")
	}
	e.tick()
	if len(e.sender.sent) != 2 {
		t.Fatalf("sent %d escalations after another tick, want still 2", len(e.sender.sent))
	}
}

// The escalator resolves the rule of a rule-less (probe) alert exactly as the
// engine picks the probe rule it fires with (effectiveRules, then stricter),
// for devices, groups and the hub's own probes (device ID 0, no group), on
// any rule set, including scopes the API refuses (device "0", group "") and
// probe rules with a metric, which the engine levels per (kind, metric).
func TestEscalationRuleMatchesEngine(t *testing.T) {
	ctx := context.Background()
	st, _ := newP2Store(t)
	p2ExecSQL(t, st, `DELETE FROM alert_rules`)
	rules := []struct {
		scopeType, scopeValue string
		threshold             float64
		enabled               bool
		metric                string
	}{
		{"global", "", 3, true, ""}, {"global", "", 2, true, ""}, {"global", "", 1, false, ""},
		{"group", "edge", 5, true, ""}, {"group", "edge", 4, true, ""}, {"group", "", 1, true, ""},
		{"device", "7", 9, true, ""}, {"device", "7", 9, true, ""}, {"device", "0", 1, true, ""}, {"device", "8", 1, false, ""},
		// A metric puts a probe rule in a level of its own: it neither
		// overrides nor is overridden by the rules without one.
		{"group", "core", 0.5, true, "x"}, // the strictest for device 8 in core
		{"device", "9", 7, true, "x"},     // device 9 still gets the global 2
		{"global", "", 0.25, false, "y"},  // disabled: ignored
	}
	for _, r := range rules {
		p2ExecSQL(t, st, `INSERT INTO alert_rules (name, scope_type, scope_value, kind, metric, threshold, enabled, created_at)
			VALUES ('r', ?, ?, 'probe', ?, ?, ?, 1)`, r.scopeType, r.scopeValue, r.metric, r.threshold, r.enabled)
	}
	all, err := st.ListAlertRules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	esc, err := st.ListEscalationRules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, dev := range []store.Device{
		{ID: 7, Group: "edge"}, {ID: 8, Group: "edge"}, {ID: 8, Group: "core"}, {ID: 9}, {Name: hubDeviceName},
	} {
		var engine *store.AlertRule
		eff := effectiveRules(all, &dev)
		for i := range eff {
			if eff[i].Kind == "probe" {
				engine = stricter(engine, &eff[i])
			}
		}
		got, ok := escalationRuleFor(store.EscalationCandidate{Kind: "probe", DeviceID: dev.ID, DeviceGroup: dev.Group}, esc)
		switch {
		case engine == nil && ok:
			t.Errorf("device %d group %q: escalator picked rule %d, engine none", dev.ID, dev.Group, got.ID)
		case engine != nil && (!ok || got.ID != engine.ID):
			t.Errorf("device %d group %q: escalator picked rule %d (%v), engine %d", dev.ID, dev.Group, got.ID, ok, engine.ID)
		}
	}
}
