package alert

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/prober"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// hubProbe inserts a probe that the hub runs itself.
func (e *engEnv) hubProbe(id int64, kind, name, target string, lastValue any) {
	e.t.Helper()
	e.exec(`INSERT INTO probes(id,device_id,name,kind,target,severity,enabled,created_at,runner,last_value)
		VALUES(?,NULL,?,?,?,'critical',1,1,'hub',?)`, id, name, kind, target, lastValue)
}

func TestHubProbeAlert(t *testing.T) {
	e := newEngEnv(t)
	e.rule(store.AlertRule{Name: "Probe failed", Kind: "probe", Label: "*", Threshold: 3})
	e.hubProbe(31, "tls", "site cert", "example.com:443", 5)

	e.probeResult(31, false)
	e.probeResult(31, false)
	e.tick()
	if n := len(e.firing()); n != 0 {
		t.Fatalf("%d alerts after two failures, want 0", n)
	}
	e.probeResult(31, false)
	e.tick()

	firing := e.firing()
	if len(firing) != 1 {
		t.Fatalf("%d firing alerts, want 1", len(firing))
	}
	a := firing[0]
	if a.DeviceID != 0 || a.DeviceName != "" || a.Key != "probe:31" || a.Kind != "probe" || a.Severity != "critical" ||
		a.Title != "Probe failed: site cert @ hub" ||
		a.Detail != "tls probe example.com:443 failed 3 times in a row (days left: 5)" ||
		a.Value == nil || *a.Value != 5 {
		t.Fatalf("unexpected alert: %+v", a)
	}
	// The live event carries the same device fields as the REST API: 0 and "".
	ev := e.nextEvent()
	var fired alertJSON
	if err := json.Unmarshal(ev.Data, &fired); err != nil || ev.Name != "alert.fired" || fired.DeviceID != 0 || fired.DeviceName != "" {
		t.Fatalf("event %s %s: %+v, %v", ev.Name, ev.Data, fired, err)
	}
	sent := e.out.take()
	if len(sent) != 1 || sent[0].Msg.Event != notify.EventFired || sent[0].Msg.Device != "hub" ||
		sent[0].Msg.URL != "https://mon.example.com/probes" {
		t.Fatalf("notification: %+v", sent)
	}

	e.probeResult(31, true)
	e.tick()
	sent = e.out.take()
	if len(e.firing()) != 0 || len(sent) != 1 || sent[0].Msg.Event != notify.EventResolved || sent[0].Msg.Device != "hub" ||
		sent[0].Msg.URL != "https://mon.example.com/probes" {
		t.Fatalf("after a success: %d firing, sent %+v", len(e.firing()), sent)
	}
}

// An alert of a hub probe reloaded from the database (DeviceName "") is still
// announced as "hub" and links to the probes page, never to /devices/0.
func TestMessageOfReloadedHubAlert(t *testing.T) {
	e := newEngEnv(t)
	m := e.eng.message(notify.EventRepeat, &store.Alert{Key: "probe:31", Title: "t", Detail: "d"}, e.clk.Now().UnixMilli())
	if m.Device != "hub" || m.URL != "https://mon.example.com/probes" {
		t.Fatalf("message: %+v", m)
	}
	m = e.eng.message(notify.EventFired, &store.Alert{DeviceID: 7, DeviceName: "web-1"}, e.clk.Now().UnixMilli())
	if m.Device != "web-1" || m.URL != "https://mon.example.com/devices/7" {
		t.Fatalf("device message: %+v", m)
	}
}

func TestProbeAlertDetailByKind(t *testing.T) {
	e := newEngEnv(t)
	e.rule(store.AlertRule{Name: "Probe failed", Kind: "probe", Label: "*", Threshold: 1})
	e.hubProbe(1, "icmp", "gateway", "192.168.1.1", 100)
	e.hubProbe(2, "domain", "domain", "example.com", 12)
	e.hubProbe(3, "push", "nightly backup", "", nil)
	e.hubProbe(4, "tcp", "ssh", "example.com:22", nil)
	for id := int64(1); id <= 4; id++ {
		e.probeResult(id, false)
	}
	e.tick()

	want := map[string]string{
		"probe:1": "icmp probe 192.168.1.1 failed 1 times in a row (packet loss: 100%)",
		"probe:2": "domain probe example.com failed 1 times in a row (days left: 12)",
		"probe:3": "push probe failed 1 times in a row",
		"probe:4": "tcp probe example.com:22 failed 1 times in a row",
	}
	firing := e.firing()
	if len(firing) != len(want) {
		t.Fatalf("%d firing alerts, want %d", len(firing), len(want))
	}
	for _, a := range firing {
		if a.Detail != want[a.Key] {
			t.Errorf("%s: detail %q, want %q", a.Key, a.Detail, want[a.Key])
		}
	}
}

func TestHubProbeNeedsAGlobalRule(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "edge")
	e.rule(store.AlertRule{Name: "Edge probes", ScopeType: "group", ScopeValue: "edge", Kind: "probe", Label: "*", Threshold: 1})
	e.rule(store.AlertRule{Name: "web-1 probes", ScopeType: "device", ScopeValue: fmt.Sprint(dev), Kind: "probe", Label: "*", Threshold: 1})
	e.hubProbe(31, "tcp", "ssh", "example.com:22", nil)
	e.probeResult(31, false)
	e.tick()
	if n := len(e.firing()); n != 0 {
		t.Fatalf("%d alerts, want 0: group and device rules do not apply to hub probes", n)
	}

	// Of several global probe rules the strictest decides, as for devices.
	e.rule(store.AlertRule{Name: "Probe failed (5x)", Kind: "probe", Label: "*", Threshold: 5})
	e.rule(store.AlertRule{Name: "Probe failed (1x)", Kind: "probe", Label: "*", Threshold: 1})
	e.tick()
	firing := e.firing()
	if len(firing) != 1 || firing[0].Title != "Probe failed (1x): ssh @ hub" {
		t.Fatalf("firing: %+v", firing)
	}
}

// The hub's probe window is capped like a device's: a huge threshold reads
// at most maxProbeWindow results.
func TestHubProbeThresholdIsCapped(t *testing.T) {
	e := newEngEnv(t)
	e.rule(store.AlertRule{Name: "Probe failed", Kind: "probe", Label: "*", Threshold: 1e12})
	e.hubProbe(31, "tcp", "ssh", "example.com:22", nil)
	asked := e.recordProbeReads()
	e.probeResult(31, false)
	e.tick()
	if len(*asked) != 1 || (*asked)[0] != maxProbeWindow {
		t.Fatalf("asked for %v results, want [%d]", *asked, maxProbeWindow)
	}
}

func TestProbeScopedSilence(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "Probe failed", Kind: "probe", Label: "*", Threshold: 1})
	e.probe(41, dev, "api", "warning", true)
	e.probe(42, dev, "db", "warning", true)
	now := e.clk.Now().UnixMilli()
	if _, err := e.st.CreateSilence(context.Background(), &store.Silence{ScopeType: "probe", ScopeValue: "41",
		StartsAt: now, EndsAt: now + time.Hour.Milliseconds(), CreatedBy: "alice", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}

	e.probeResult(41, false)
	e.probeResult(42, false)
	e.tick()
	if n := len(e.firing()); n != 2 {
		t.Fatalf("%d firing alerts, want 2 (a silenced alert is still recorded)", n)
	}
	sent := e.out.take()
	if len(sent) != 1 || sent[0].Msg.Title != "Probe failed: db @ web-1" {
		t.Fatalf("only the alert of probe 42 may be announced: %+v", sent)
	}
}

// A device silence still covers every probe of the device, and a probe
// silence mutes a hub probe as well.
func TestDeviceSilenceCoversItsProbesAndProbeSilenceHubProbes(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "Probe failed", Kind: "probe", Label: "*", Threshold: 1})
	e.probe(41, dev, "api", "warning", true)
	e.hubProbe(31, "tcp", "ssh", "example.com:22", nil)
	e.hubProbe(32, "tcp", "smtp", "example.com:25", nil)
	now := e.clk.Now().UnixMilli()
	for _, sl := range []store.Silence{{ScopeType: "device", ScopeValue: fmt.Sprint(dev)}, {ScopeType: "probe", ScopeValue: "31"}} {
		sl.StartsAt, sl.EndsAt, sl.CreatedBy, sl.CreatedAt = now, now+time.Hour.Milliseconds(), "alice", now
		if _, err := e.st.CreateSilence(context.Background(), &sl); err != nil {
			t.Fatal(err)
		}
	}
	e.probeResult(41, false)
	e.probeResult(31, false)
	e.probeResult(32, false)
	e.tick()
	if n := len(e.firing()); n != 3 {
		t.Fatalf("%d firing alerts, want 3", n)
	}
	if sent := e.out.take(); len(sent) != 1 || sent[0].Msg.Title != "Probe failed: smtp @ hub" {
		t.Fatalf("only the alert of hub probe 32 may be announced: %+v", sent)
	}
}

func TestRecurringWindowSilencesHubProbe(t *testing.T) {
	e := newEngEnv(t) // the clock starts at 2027-01-15T08:00:00Z
	e.rule(store.AlertRule{Name: "Probe failed", Kind: "probe", Label: "*", Threshold: 1})
	e.hubProbe(31, "tcp", "ssh", "example.com:22", nil)
	now := e.clk.Now().UnixMilli()
	// Every day 16:00-17:00 in Shanghai, which is 08:00-09:00 UTC.
	if _, err := e.st.CreateSilence(context.Background(), &store.Silence{ScopeType: "global", StartsAt: now, CreatedBy: "alice",
		CreatedAt: now, Recur: "daily", StartMinute: 16 * 60, DurationMin: 60, TZ: "Asia/Shanghai"}); err != nil {
		t.Fatal(err)
	}

	e.probeResult(31, false)
	e.tick()
	if len(e.firing()) != 1 || len(e.out.take()) != 0 {
		t.Fatal("inside the maintenance window the alert must be recorded without a notification")
	}

	// After the window the still-firing alert is announced (phase-1 catch-up).
	e.clk.Advance(time.Hour)
	e.tick()
	if sent := e.out.take(); len(sent) != 1 {
		t.Fatalf("after the window: %d notifications, want 1", len(sent))
	}
}

// Acceptance criterion 4: a push probe fires after its heartbeat is overdue
// and recovers with the next heartbeat. The hub's results reach the engine
// through the store only.
func TestPushProbeAlertLifecycle(t *testing.T) {
	e := newEngEnv(t)
	ctx := context.Background()
	e.rule(store.AlertRule{Name: "Probe failed", Kind: "probe", Label: "*", Threshold: 3})
	token, hash := ingest.NewToken("ovp_hb_")
	if _, err := e.st.AddProbe(ctx, &store.Probe{Name: "nightly backup", Kind: "push", IntervalSec: 300, TimeoutSec: 10,
		Severity: "critical", Enabled: true, Params: store.ProbeParams{GraceSec: 60}}, hash); err != nil {
		t.Fatal(err)
	}
	p := prober.New(prober.Options{Store: e.st, Clock: e.clk})
	round := func() {
		t.Helper()
		p.Tick(ctx)
		e.tick()
	}

	if err := p.Beat(ctx, token, false, ""); err != nil {
		t.Fatal(err)
	}
	round()
	e.clk.Advance(6*time.Minute + time.Second) // interval + grace exceeded: failure 1
	round()
	e.clk.Advance(time.Minute) // failure 2
	round()
	if n := len(e.firing()); n != 0 {
		t.Fatalf("%d alerts after two failures, want 0", n)
	}
	e.clk.Advance(time.Minute) // failure 3
	round()
	firing := e.firing()
	if len(firing) != 1 || firing[0].Title != "Probe failed: nightly backup @ hub" ||
		firing[0].Detail != "push probe failed 3 times in a row" {
		t.Fatalf("firing: %+v", firing)
	}
	if sent := e.out.take(); len(sent) != 1 || sent[0].Msg.Event != notify.EventFired {
		t.Fatalf("sent: %+v", sent)
	}

	e.clk.Advance(time.Second)
	if err := p.Beat(ctx, token, false, ""); err != nil {
		t.Fatal(err)
	}
	round()
	if sent := e.out.take(); len(e.firing()) != 0 || len(sent) != 1 || sent[0].Msg.Event != notify.EventResolved {
		t.Fatalf("after the heartbeat: %d firing, sent %+v", len(e.firing()), sent)
	}
}

func TestSilencesAPIRecurring(t *testing.T) {
	e := newAPIEnv(t)
	// The harness clock starts on a Monday; move it to Friday 08:00 UTC,
	// which is 16:00 in Shanghai.
	friday8 := time.Date(2026, 9, 25, 8, 0, 0, 0, time.UTC)
	e.clk.Advance(friday8.Sub(e.clk.Now()))
	dev := e.device("web-1", "edge")
	e.probe(51, dev, "api", "warning", true)
	now := e.clk.Now().UnixMilli()
	day := 24 * time.Hour.Milliseconds()
	const friday = 1 << 4

	weekly := into[silenceJSON](t, e.call(auth.RoleOperator, "POST", "/api/v1/silences", map[string]any{
		"scope_type": "probe", "scope_value": "51", "recur": "weekly", "weekdays": friday,
		"start_minute": 16 * 60, "duration_min": 120, "tz": "Asia/Shanghai", "reason": "backup\u202e window"}), 201)
	if weekly.ID == 0 || weekly.ScopeType != "probe" || weekly.ScopeValue != "51" || weekly.Recur != "weekly" ||
		weekly.Weekdays != friday || weekly.StartMinute != 960 || weekly.DurationMin != 120 || weekly.TZ != "Asia/Shanghai" ||
		weekly.StartsAt != now || weekly.EndsAt != 0 || !weekly.Active || weekly.CreatedBy != "operator" ||
		weekly.Reason != "backup window" {
		t.Fatalf("weekly silence: %+v", weekly)
	}
	daily := into[silenceJSON](t, e.call(auth.RoleOperator, "POST", "/api/v1/silences", map[string]any{
		"scope_type": "global", "recur": "daily", "start_minute": 0, "duration_min": 60, "ends_at": now + 30*day}), 201)
	if daily.TZ != "UTC" || daily.Active || daily.EndsAt != now+30*day || daily.Weekdays != 0 {
		t.Fatalf("daily silence: %+v", daily)
	}
	oneShot := into[silenceJSON](t, e.call(auth.RoleOperator, "POST", "/api/v1/silences", map[string]any{
		"scope_type": "probe", "scope_value": "51", "ends_at": now + day}), 201)
	if oneShot.Recur != "" || !oneShot.Active || oneShot.TZ != "UTC" || oneShot.DurationMin != 0 {
		t.Fatalf("one-shot probe silence: %+v", oneShot)
	}

	bad := map[string]map[string]any{
		"unknown recur":                {"scope_type": "global", "recur": "monthly", "start_minute": 0, "duration_min": 60},
		"weekly without days":          {"scope_type": "global", "recur": "weekly", "start_minute": 0, "duration_min": 60},
		"weekly with an eighth day":    {"scope_type": "global", "recur": "weekly", "weekdays": 128, "start_minute": 0, "duration_min": 60},
		"daily with days":              {"scope_type": "global", "recur": "daily", "weekdays": 3, "start_minute": 0, "duration_min": 60},
		"start_minute out of range":    {"scope_type": "global", "recur": "daily", "start_minute": 1440, "duration_min": 60},
		"negative start_minute":        {"scope_type": "global", "recur": "daily", "start_minute": -1, "duration_min": 60},
		"no duration":                  {"scope_type": "global", "recur": "daily", "start_minute": 0},
		"duration over a day":          {"scope_type": "global", "recur": "daily", "start_minute": 0, "duration_min": 1441},
		"unknown time zone":            {"scope_type": "global", "recur": "daily", "start_minute": 0, "duration_min": 60, "tz": "Mars/Olympus"},
		"the server's local zone":      {"scope_type": "global", "recur": "daily", "start_minute": 0, "duration_min": 60, "tz": "Local"},
		"recurring ending in the past": {"scope_type": "global", "recur": "daily", "start_minute": 0, "duration_min": 60, "ends_at": now - 1},
		"recurring negative start":     {"scope_type": "global", "recur": "daily", "start_minute": 0, "duration_min": 60, "starts_at": -5},
		"window fields on a one-shot":  {"scope_type": "global", "ends_at": now + day, "duration_min": 60},
		"time zone on a one-shot":      {"scope_type": "global", "ends_at": now + day, "tz": "Asia/Shanghai"},
		"probe that is missing":        {"scope_type": "probe", "scope_value": "999", "ends_at": now + day},
		"probe id that is no number":   {"scope_type": "probe", "scope_value": "api", "ends_at": now + day},
		"probe scope without a value":  {"scope_type": "probe", "ends_at": now + day},
		"unknown scope":                {"scope_type": "tenant", "ends_at": now + day},
	}
	for name, body := range bad {
		rec := e.call(auth.RoleOperator, "POST", "/api/v1/silences", body)
		if rec.Status != 400 || !strings.Contains(string(rec.Body), `"bad_request"`) {
			t.Errorf("%s: status %d, want 400 bad_request; body: %s", name, rec.Status, string(rec.Body))
		}
	}
	// The silence scope message lists the probe scope.
	if rec := e.call(auth.RoleOperator, "POST", "/api/v1/silences", bad["unknown scope"]); !strings.Contains(string(rec.Body), "probe") {
		t.Errorf("unknown scope message does not mention probe: %s", rec.Body)
	}

	list := into[listJSON[silenceJSON]](t, e.call(auth.RoleViewer, "GET", "/api/v1/silences", nil), 200)
	if len(list.Items) != 3 || list.Items[0].ID != oneShot.ID || list.Items[2].ID != weekly.ID || !list.Items[2].Active {
		t.Fatalf("list: %+v", list.Items)
	}

	// A recurring silence without an end stays listed, and "active" follows the clock.
	e.clk.Advance(3 * time.Hour) // 19:00 in Shanghai: the weekly window is over, the one-shot still runs
	list = into[listJSON[silenceJSON]](t, e.call(auth.RoleViewer, "GET", "/api/v1/silences", nil), 200)
	if len(list.Items) != 3 || list.Items[2].Active || !list.Items[0].Active {
		t.Fatalf("list three hours later: %+v", list.Items)
	}
	e.clk.Advance(400 * 24 * time.Hour)
	list = into[listJSON[silenceJSON]](t, e.call(auth.RoleViewer, "GET", "/api/v1/silences", nil), 200)
	if len(list.Items) != 1 || list.Items[0].ID != weekly.ID {
		t.Fatalf("list 400 days later, want only the open-ended weekly silence: %+v", list.Items)
	}

	if rec := e.call(auth.RoleOperator, "DELETE", fmt.Sprintf("/api/v1/silences/%d", weekly.ID), nil); rec.Status != 204 {
		t.Fatalf("delete: status %d", rec.Status)
	}
	var detail string
	if err := e.st.Reader().QueryRow(`SELECT detail FROM audit_log WHERE action='silence.create' ORDER BY id LIMIT 1`).Scan(&detail); err != nil ||
		!strings.Contains(detail, `"recur":"weekly"`) {
		t.Fatalf("audit detail of the weekly silence: %q, %v", detail, err)
	}
}

// A cached time zone gives the same answer as a fresh load, and a bad name
// is not cached.
func TestLoadLocationCache(t *testing.T) {
	for range 2 {
		loc, err := loadLocation("Asia/Shanghai")
		if err != nil || loc.String() != "Asia/Shanghai" {
			t.Fatalf("loadLocation = %v, %v", loc, err)
		}
	}
	if _, err := loadLocation("Mars/Olympus"); err == nil {
		t.Fatal("an unknown zone loaded")
	}
	locationsMu.RLock()
	_, ok := locations["Mars/Olympus"]
	locationsMu.RUnlock()
	if ok {
		t.Fatal("an unknown zone was cached")
	}
}

// The zone cache stops growing at its cap; zones past it still load.
func TestLoadLocationCacheIsCapped(t *testing.T) {
	locationsMu.Lock()
	saved, savedMax := locations, maxLocations
	locations, maxLocations = map[string]*time.Location{}, 2
	locationsMu.Unlock()
	t.Cleanup(func() {
		locationsMu.Lock()
		locations, maxLocations = saved, savedMax
		locationsMu.Unlock()
	})

	for _, name := range []string{"Asia/Shanghai", "Europe/Berlin", "America/New_York", "Asia/Tokyo"} {
		if loc, err := loadLocation(name); err != nil || loc.String() != name {
			t.Fatalf("loadLocation(%q) = %v, %v", name, loc, err)
		}
	}
	locationsMu.RLock()
	n := len(locations)
	locationsMu.RUnlock()
	if n != 2 {
		t.Fatalf("%d cached zones, want the cap of 2", n)
	}
}

// Only canonical zone names are stored: a path variant that a zoneinfo
// directory would accept is refused, since it would not load on a hub that has
// only the embedded database.
func TestSilenceTimeZoneSyntax(t *testing.T) {
	e := newAPIEnv(t)
	window := func(tz string) map[string]any {
		return map[string]any{"scope_type": "global", "recur": "daily", "start_minute": 0, "duration_min": 60, "tz": tz}
	}
	for _, tz := range []string{"Asia//Shanghai", "Asia/./Shanghai", "./Asia/Shanghai", "/etc/x", "Asia/Shanghai/",
		"Asia/../Asia/Shanghai", "Asia/Shang hai", `Asia\Shanghai`} {
		if rec := e.call(auth.RoleOperator, "POST", "/api/v1/silences", window(tz)); rec.Status != 400 {
			t.Errorf("tz %q: status %d, want 400; body: %s", tz, rec.Status, rec.Body)
		}
	}
	for _, tz := range []string{"Etc/GMT+5", "America/Argentina/Buenos_Aires", "UTC"} {
		got := into[silenceJSON](t, e.call(auth.RoleOperator, "POST", "/api/v1/silences", window(tz)), 201)
		if got.TZ != tz {
			t.Errorf("tz %q stored as %q", tz, got.TZ)
		}
	}
}

// The web form sends every window field of a one-shot silence with its
// zero value and tz "UTC".
func TestOneShotSilenceWithWebFormDefaults(t *testing.T) {
	e := newAPIEnv(t)
	dev := e.device("web-1", "")
	endsAt := e.clk.Now().Add(time.Hour).UnixMilli()
	got := into[silenceJSON](t, e.call(auth.RoleOperator, "POST", "/api/v1/silences", map[string]any{
		"scope_type": "device", "scope_value": fmt.Sprint(dev), "starts_at": 0, "ends_at": endsAt, "reason": "",
		"recur": "", "weekdays": 0, "start_minute": 0, "duration_min": 0, "tz": "UTC"}), 201)
	if got.ScopeType != "device" || got.ScopeValue != fmt.Sprint(dev) || got.EndsAt != endsAt || got.Recur != "" ||
		got.TZ != "UTC" || !got.Active {
		t.Fatalf("silence: %+v", got)
	}
}

// A probe silence mutes that probe only: the offline and metric alerts of
// the probe's device are still announced, even when the probe id equals the
// device id.
func TestProbeSilenceLeavesDeviceAlerts(t *testing.T) {
	e := newEngEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "Offline", Kind: "offline", Label: "*", Threshold: 90, Severity: "critical"})
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90})
	e.rule(store.AlertRule{Name: "Probe failed", Kind: "probe", Label: "*", Threshold: 1})
	e.probe(dev, dev, "api", "warning", true)
	e.clk.Advance(120 * time.Second) // past the startup grace
	now := e.clk.Now().UnixMilli()
	if _, err := e.st.CreateSilence(context.Background(), &store.Silence{ScopeType: "probe", ScopeValue: fmt.Sprint(dev),
		StartsAt: now, EndsAt: now + time.Hour.Milliseconds(), CreatedBy: "alice", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}

	e.probeResult(dev, false)
	e.setLastSeen(dev, now-100_000)
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	if n := len(e.firing()); n != 3 {
		t.Fatalf("%d firing alerts, want offline, metric and probe", n)
	}
	var titles []string
	for _, m := range e.out.take() {
		titles = append(titles, m.Msg.Title)
	}
	sort.Strings(titles)
	if got := strings.Join(titles, " | "); got != "High CPU usage: web-1 | Offline: web-1" {
		t.Fatalf("announced %q, want the offline and metric alerts only", got)
	}
}
