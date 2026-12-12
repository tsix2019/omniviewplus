package alert

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
)

func TestFactsJSON(t *testing.T) {
	cases := []struct {
		name string
		f    Facts
		want string
	}{
		{"metric with label and duration",
			metricFacts(&store.AlertRule{Kind: "metric", Metric: "disk.usage", Op: ">", Threshold: 90, DurationSec: 60}, "/"),
			`{"metric":"disk.usage","label":"/","op":">","threshold":90,"duration_sec":60}`},
		{"metric without label, zero threshold, no duration",
			metricFacts(&store.AlertRule{Kind: "metric", Metric: "pool.health", Op: ">", Threshold: 0}, ""),
			`{"metric":"pool.health","op":">","threshold":0}`},
		{"offline", offlineFacts(320_999, 90), `{"threshold":90,"gap_sec":320}`},
		{"probe with target",
			probeFacts(&store.Probe{Kind: "http", Target: "https://example.com/"}, 3),
			`{"probe_kind":"http","probe_target":"https://example.com/","failures":3}`},
		{"probe without target", probeFacts(&store.Probe{Kind: "push"}, 1), `{"probe_kind":"push","failures":1}`},
	}
	for _, c := range cases {
		if got := encodeFacts(c.f); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}

func TestFiredAlertsCarryFacts(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	rule := store.AlertRule{Name: "Disk almost full", Kind: "metric", Metric: "disk.usage", Label: "*", Op: ">", Threshold: 90, RecoverThreshold: f64(88)}
	e.rule(rule)
	e.rule(store.AlertRule{Name: "Device offline", Kind: "offline", Label: "*", Threshold: 90, Severity: "critical"})
	e.rule(store.AlertRule{Name: "Probe failed", Kind: "probe", Label: "*", Threshold: 3})
	e.probe(11, dev, "web-http", "critical", true)
	e.setLastSeen(dev, e.clk.Now().UnixMilli()-200_000)
	e.clk.Advance(startupGrace)
	e.probeResult(11, false)
	e.probeResult(11, false)
	e.probeResult(11, false)
	e.sample(dev, "disk.usage", "/data", 95.456)
	e.tick()

	byKind := map[string]store.Alert{}
	for _, a := range e.firing() {
		byKind[a.Kind] = a
	}
	if len(byKind) != 3 {
		t.Fatalf("firing: %+v", e.firing())
	}
	want := map[string]string{
		"metric":  encodeFacts(metricFacts(&rule, "/data")),
		"offline": `{"threshold":90,"gap_sec":350}`,
		"probe":   `{"probe_kind":"http","probe_target":"https://example.com/","failures":3}`,
	}
	for kind, w := range want {
		if got := byKind[kind].Facts; got != w {
			t.Errorf("%s facts: got %s, want %s", kind, got, w)
		}
	}
	// The hub's own text is unchanged: notifications still send it (D38).
	if d := byKind["metric"].Detail; d != "disk.usage{/data} = 95.46 (threshold > 90)" {
		t.Errorf("metric detail %q", d)
	}
	if d := byKind["offline"].Detail; d != "No report for 350s (threshold 90s)" {
		t.Errorf("offline detail %q", d)
	}
	if d := byKind["probe"].Detail; d != "http probe https://example.com/ failed 3 times in a row" {
		t.Errorf("probe detail %q", d)
	}

	// The live event carries the facts as an object.
	for range 3 {
		ev := e.nextEvent()
		var payload struct {
			Kind  string          `json:"kind"`
			Facts json.RawMessage `json:"facts"`
		}
		if err := json.Unmarshal(ev.Data, &payload); err != nil || ev.Name != "alert.fired" || !sameFacts(t, payload.Facts, want[payload.Kind]) {
			t.Fatalf("event %s %s: %v", ev.Name, ev.Data, err)
		}
	}
}

func TestAlertsAPIFacts(t *testing.T) {
	e := newAPIEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90, DurationSec: 0})
	// An alert fired before the upgrade: facts is ''.
	e.exec(`INSERT INTO alerts(rule_id, device_id, key, kind, severity, title, detail, fired_at, resolved_at)
		VALUES (NULL, ?, 'offline:dev:1', 'offline', 'critical', 'Device offline: web-1', 'No report for 300s (threshold 90s)', 1, 2)`, dev)
	// A corrupt value reads as null too.
	e.exec(`INSERT INTO alerts(rule_id, device_id, key, kind, severity, title, detail, fired_at, resolved_at, facts)
		VALUES (NULL, ?, 'offline:dev:1', 'offline', 'critical', 'Device offline: web-1', 'x', 3, 4, '{not json')`, dev)
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	e.clk.Advance(time.Second)

	rec := e.call(auth.RoleViewer, "GET", "/api/v1/alerts", nil)
	list := into[struct {
		Items []map[string]json.RawMessage `json:"items"`
	}](t, rec, 200)
	if len(list.Items) != 3 {
		t.Fatalf("items: %s", rec.Body)
	}
	if got := list.Items[0]["facts"]; !sameFacts(t, got, `{"metric":"cpu.usage","op":">","threshold":90}`) {
		t.Errorf("new alert facts %s", got)
	}
	for _, it := range list.Items[1:] {
		if got := string(it["facts"]); got != "null" {
			t.Errorf("old alert facts %s, want null", got)
		}
	}
	id := string(list.Items[0]["id"])
	acked := into[map[string]json.RawMessage](t, e.call(auth.RoleOperator, "POST", "/api/v1/alerts/"+id+"/ack", nil), 200)
	if !sameFacts(t, acked["facts"], string(list.Items[0]["facts"])) {
		t.Errorf("ack response: facts %s", acked["facts"])
	}
}

// sameFacts reports whether the JSON got decodes to the same facts as want.
// The API and the event stream escape HTML ("\u003e" for ">").
func sameFacts(t *testing.T, got json.RawMessage, want string) bool {
	t.Helper()
	var g, w Facts
	if err := json.Unmarshal(got, &g); err != nil || string(got) == "null" {
		return false
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("want %s: %v", want, err)
	}
	return reflect.DeepEqual(g, w)
}

// A probe the hub runs itself (key probe:<id>, no device) and a rule on a
// traffic.* metric of the traffic ledger store their facts like the others.
func TestHubProbeAndTrafficAlertsCarryFacts(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("vps-1", "")
	traffic := store.AlertRule{Name: "Traffic quota", Kind: "metric", Metric: "traffic.quota_pct", Label: "", Op: ">",
		Threshold: 90}
	e.rule(traffic)
	e.rule(store.AlertRule{Name: "Probe failed", Kind: "probe", Label: "*", Threshold: 2})
	e.hubProbe(31, "tls", "site cert", "example.com:443", 5)
	e.probeResult(31, false)
	e.probeResult(31, false)
	e.sample(dev, "traffic.quota_pct", "", 97.5)
	e.tick()

	byKey := map[string]store.Alert{}
	for _, a := range e.firing() {
		byKey[a.Key] = a
	}
	if len(byKey) != 2 {
		t.Fatalf("firing: %+v", e.firing())
	}
	hub, ok := byKey["probe:31"]
	if !ok || hub.DeviceID != 0 {
		t.Fatalf("hub probe alert: %+v", byKey)
	}
	if want := `{"probe_kind":"tls","probe_target":"example.com:443","failures":2}`; !sameFacts(t, json.RawMessage(hub.Facts), want) {
		t.Errorf("hub probe facts: got %s, want %s", hub.Facts, want)
	}
	tr, ok := byKey["rule:1:dev:1:"]
	if !ok {
		t.Fatalf("no traffic alert: %+v", byKey)
	}
	if want := `{"metric":"traffic.quota_pct","op":">","threshold":90}`; !sameFacts(t, json.RawMessage(tr.Facts), want) {
		t.Errorf("traffic facts: got %s, want %s", tr.Facts, want)
	}
	if tr.Value == nil || *tr.Value != 97.5 {
		t.Errorf("traffic value %v, want 97.5", tr.Value)
	}
}
