package statuspage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/store"
)

func TestDeviceStatus(t *testing.T) {
	const now = int64(10_000_000)
	connected := func(int64) bool { return true }
	disconnected := func(int64) bool { return false }
	cases := []struct {
		name   string
		st     store.StatusDeviceState
		online func(int64) bool
		want   string
	}{
		{"never connected", store.StatusDeviceState{LastSeen: 0}, nil, StatusUnknown},
		{"recently seen", store.StatusDeviceState{LastSeen: now - 30_000}, nil, StatusUp},
		{"offline alert firing", store.StatusDeviceState{LastSeen: now - 120_000, OfflineFiring: true}, nil, StatusDown},
		{"silent for more than five minutes without an alert", store.StatusDeviceState{LastSeen: now - 301_000}, nil, StatusDown},
		{"silent for exactly five minutes", store.StatusDeviceState{LastSeen: now - 300_000}, nil, StatusUp},
		// A12-2: a connected agent on a long report interval is up even
		// when its last report is older than five minutes.
		{"connected, last report six minutes ago", store.StatusDeviceState{ID: 7, LastSeen: now - 360_000}, connected, StatusUp},
		{"disconnected, last report six minutes ago", store.StatusDeviceState{ID: 7, LastSeen: now - 360_000}, disconnected, StatusDown},
		{"disconnected, recently seen", store.StatusDeviceState{ID: 7, LastSeen: now - 30_000}, disconnected, StatusUp},
		{"connected but the offline alert still fires", store.StatusDeviceState{ID: 7, LastSeen: now - 1_000, OfflineFiring: true}, connected, StatusDown},
		{"connected but never reported", store.StatusDeviceState{ID: 7}, connected, StatusUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := deviceStatus(&tc.st, now, tc.online); got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestProbeStatus(t *testing.T) {
	yes, no := true, false
	cases := []struct {
		name string
		st   store.StatusProbeState
		want string
	}{
		{"never checked", store.StatusProbeState{Enabled: true}, StatusUnknown},
		{"disabled", store.StatusProbeState{Enabled: false, LastOK: &yes}, StatusUnknown},
		{"last check passed", store.StatusProbeState{Enabled: true, LastOK: &yes}, StatusUp},
		{"failing, alert not yet firing", store.StatusProbeState{Enabled: true, LastOK: &no}, StatusDegraded},
		{"failing, alert firing", store.StatusProbeState{Enabled: true, LastOK: &no, AlertFiring: true}, StatusDown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := probeStatus(&tc.st); got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestOverall(t *testing.T) {
	item := func(typ, status string) PublicItem { return PublicItem{Type: typ, Status: status} }
	cases := []struct {
		name  string
		items []PublicItem
		want  string
	}{
		{"no items", nil, StatusUnknown},
		{"only headings", []PublicItem{item(ItemHeading, StatusUnknown)}, StatusUnknown},
		{"only unknown items", []PublicItem{item(ItemDevice, StatusUnknown)}, StatusUnknown},
		{"all up", []PublicItem{item(ItemDevice, StatusUp), item(ItemProbe, StatusUp)}, StatusUp},
		{"unknown items are ignored", []PublicItem{item(ItemDevice, StatusUp), item(ItemProbe, StatusUnknown)}, StatusUp},
		{"one down among several", []PublicItem{item(ItemDevice, StatusUp), item(ItemProbe, StatusDown)}, StatusDegraded},
		{"one degraded", []PublicItem{item(ItemDevice, StatusUp), item(ItemProbe, StatusDegraded)}, StatusDegraded},
		{"all down", []PublicItem{item(ItemDevice, StatusDown), item(ItemProbe, StatusDown)}, StatusDown},
		{"down and degraded", []PublicItem{item(ItemDevice, StatusDown), item(ItemProbe, StatusDegraded)}, StatusDegraded},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := overall(tc.items); got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestBuildViewFromFixture(t *testing.T) {
	env := newEnv(t)
	page := seedFixture(t, env, true, "")

	v, err := buildView(context.Background(), env.Store, page, env.Clock.Now(), nil)
	if err != nil {
		t.Fatalf("buildView: %v", err)
	}
	if v.Title != "Example Status" || v.Description != "Service health" || v.Theme != "auto" ||
		v.Overall != StatusUp || v.GeneratedAt != nowMS(env) || len(v.Items) != 3 {
		t.Fatalf("view: %+v", v)
	}

	h := v.Items[0]
	if h.Name != "Core" || h.Type != ItemHeading || h.Status != StatusUnknown ||
		h.Uptime24h != nil || h.History == nil || len(h.History) != 0 {
		t.Errorf("heading: %+v", h)
	}

	d := v.Items[1]
	if d.Name != "Public API" || d.Type != ItemDevice || d.Status != StatusUp {
		t.Errorf("device: %+v", d)
	}
	if got := fmt.Sprintf("%s %s %s", show(d.Uptime24h), show(d.Uptime7d), show(d.Uptime30d)); got != "100 96.42 99.16" {
		t.Errorf("device uptime = %s, want 100 96.42 99.16", got)
	}
	if len(d.History) != historyDays {
		t.Fatalf("device history has %d entries", len(d.History))
	}
	for i, p := range d.History {
		want := "100"
		if i == 28 {
			want = "75" // offline 00:00-06:00 UTC yesterday
		}
		if show(p) != want {
			t.Errorf("device history[%d] = %s, want %s", i, show(p), want)
		}
	}

	p := v.Items[2]
	if p.Name != "Website" || p.Type != ItemProbe || p.Status != StatusUp {
		t.Errorf("probe: %+v", p)
	}
	if got := fmt.Sprintf("%s %s %s", show(p.Uptime24h), show(p.Uptime7d), show(p.Uptime30d)); got != "97.91 99.7 99.93" {
		t.Errorf("probe uptime = %s, want 97.91 99.7 99.93", got)
	}
	if len(p.History) != historyDays {
		t.Fatalf("probe history has %d entries", len(p.History))
	}
	for i, q := range p.History {
		want := "100"
		if i == 29 {
			want = "95.83" // today: 12 buckets, one of them half failed
		}
		if show(q) != want {
			t.Errorf("probe history[%d] = %s, want %s", i, show(q), want)
		}
	}

	if len(v.Incidents) != 1 || v.Incidents[0] != (PublicIncident{Title: "Planned work", Status: "monitoring",
		Body: "Network maintenance.", CreatedAt: nowMS(env), UpdatedAt: nowMS(env)}) {
		t.Errorf("incidents: %+v", v.Incidents)
	}
}

func TestBuildViewUnknownItems(t *testing.T) {
	env := newEnv(t)
	execSQL(t, env, `INSERT INTO devices(id, name, token_hash, created_at) VALUES (5, 'never-connected', 'h5', 1)`)
	page := &store.StatusPage{ID: 1, Title: "T", Theme: "auto", Published: true, Items: `[
		{"type":"device","id":5,"name":"Never connected"},
		{"type":"device","id":404,"name":"Deleted device"},
		{"type":"probe","id":404,"name":"Deleted probe"}]`}

	v, err := buildView(context.Background(), env.Store, page, env.Clock.Now(), nil)
	if err != nil {
		t.Fatalf("buildView: %v", err)
	}
	if v.Overall != StatusUnknown || len(v.Items) != 3 || v.Incidents == nil || len(v.Incidents) != 0 {
		t.Fatalf("view: %+v", v)
	}
	for _, it := range v.Items {
		if it.Status != StatusUnknown || it.Uptime24h != nil || it.Uptime7d != nil || it.Uptime30d != nil {
			t.Errorf("%s: %+v", it.Name, it)
		}
		if len(it.History) != historyDays {
			t.Errorf("%s: history has %d entries, want %d nulls", it.Name, len(it.History), historyDays)
		}
		for i, p := range it.History {
			if p != nil {
				t.Errorf("%s: history[%d] = %v, want null", it.Name, i, *p)
			}
		}
	}
}

// TestBuildViewRefusesDrafts: an unpublished page never becomes a public
// view, whatever the caller checked before.
func TestBuildViewRefusesDrafts(t *testing.T) {
	env := newEnv(t)
	page := seedFixture(t, env, false, "")
	v, err := buildView(context.Background(), env.Store, page, env.Clock.Now(), nil)
	if !errors.Is(err, errNotPublished) || v != nil {
		t.Fatalf("buildView of a draft = %+v, %v; want nil, errNotPublished", v, err)
	}
}

// TestBuildViewUsesConnectionState (A12-2): the device's status follows
// the agent connection when one is known, like the panel does.
func TestBuildViewUsesConnectionState(t *testing.T) {
	env := newEnv(t)
	page := seedFixture(t, env, true, "")
	execSQL(t, env, `UPDATE devices SET last_seen = ? WHERE id = ?`, nowMS(env)-6*60_000, fxDeviceID)

	status := func(online func(int64) bool) string {
		t.Helper()
		v, err := buildView(context.Background(), env.Store, page, env.Clock.Now(), online)
		if err != nil {
			t.Fatalf("buildView: %v", err)
		}
		return v.Items[1].Status
	}
	var asked []int64
	connected := func(id int64) bool { asked = append(asked, id); return id == fxDeviceID }
	if got := status(connected); got != StatusUp || !slices.Equal(asked, []int64{fxDeviceID}) {
		t.Errorf("connected agent: status %s, asked %v", got, asked)
	}
	if got := status(func(int64) bool { return false }); got != StatusDown {
		t.Errorf("disconnected agent: status %s, want down", got)
	}
	if got := status(nil); got != StatusDown {
		t.Errorf("no connection state: status %s, want down (last_seen only)", got)
	}
}

// TestBuildViewHubProbe (A11-3): a hub-run probe (no device) is shown
// under its public name only.
func TestBuildViewHubProbe(t *testing.T) {
	env := newEnv(t)
	execSQL(t, env, `INSERT INTO probes(id, device_id, runner, name, kind, target, enabled, last_ok, created_at)
		VALUES (?, NULL, 'hub', ?, 'http', ?, 1, 0, 1)`, fxProbeID, fxProbeName, fxTarget)
	execSQL(t, env, `INSERT INTO probe_results_1h(probe_id, ts, ok_count, total, avg_latency_ms) VALUES (?, ?, 45, 60, 12)`,
		fxProbeID, floorHour(nowMS(env))-hourMS)
	items := fmt.Sprintf(`[{"type":"probe","id":%d,"name":"Checkout"}]`, fxProbeID)
	page := &store.StatusPage{ID: 1, Title: "T", Theme: "auto", Published: true, Items: items}

	v, err := buildView(context.Background(), env.Store, page, env.Clock.Now(), nil)
	if err != nil {
		t.Fatalf("buildView: %v", err)
	}
	it := v.Items[0]
	if it.Name != "Checkout" || it.Status != StatusDegraded || show(it.Uptime24h) != "75" || show(it.History[29]) != "75" ||
		v.Overall != StatusDegraded {
		t.Fatalf("hub probe item: %+v (overall %s)", it, v.Overall)
	}
	body, _ := json.Marshal(v)
	for _, s := range []string{fxProbeName, fxTarget, "secret-target", strconv.FormatInt(fxProbeID, 10)} {
		if strings.Contains(string(body), s) {
			t.Errorf("public view leaks %q: %s", s, body)
		}
	}
}

// TestBuildViewExposesNoInternals: the serialised view carries only the
// PublicStatus fields, and none of the fixture's internal values.
func TestBuildViewExposesNoInternals(t *testing.T) {
	env := newEnv(t)
	page := seedFixture(t, env, true, "")
	v, err := buildView(context.Background(), env.Store, page, env.Clock.Now(), nil)
	if err != nil {
		t.Fatalf("buildView: %v", err)
	}
	body, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, s := range []string{
		strconv.FormatInt(fxDeviceID, 10), strconv.FormatInt(fxProbeID, 10), fxDeviceName, fxHostname, fxIP,
		fxPrivateIP, fxProbeName, fxTarget, "secret-target", "leak-host", "is offline", "fx-hash",
	} {
		if strings.Contains(string(body), s) {
			t.Errorf("public view leaks %q", s)
		}
	}

	var top map[string]json.RawMessage
	var lists struct {
		Items     []map[string]json.RawMessage `json:"items"`
		Incidents []map[string]json.RawMessage `json:"incidents"`
	}
	if err := json.Unmarshal(body, &top); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if err := json.Unmarshal(body, &lists); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	keys := func(m map[string]json.RawMessage) string {
		return strings.Join(slices.Sorted(maps.Keys(m)), ",")
	}
	if got := keys(top); got != "description,generated_at,incidents,items,overall,theme,title" {
		t.Errorf("view keys = %s", got)
	}
	if len(lists.Items) != 3 || len(lists.Incidents) != 1 {
		t.Fatalf("view has %d items and %d incidents", len(lists.Items), len(lists.Incidents))
	}
	for i, it := range lists.Items {
		if got := keys(it); got != "history,name,status,type,uptime_24h,uptime_30d,uptime_7d" {
			t.Errorf("item %d keys = %s", i, got)
		}
	}
	for i, in := range lists.Incidents {
		if got := keys(in); got != "body,created_at,status,title,updated_at" {
			t.Errorf("incident %d keys = %s", i, got)
		}
	}
}

// TestBuildViewCleansStoredText: text stored by any path other than the
// management routes still reaches the public view without bidi or
// control characters (D2, defence in depth).
func TestBuildViewCleansStoredText(t *testing.T) {
	env := newEnv(t)
	ctx := context.Background()
	id, err := env.Store.CreateStatusPage(ctx, &store.StatusPage{
		Slug: "raw", Title: "T\u202Egnp.exe", Description: "a\r\nb\u2066\x07", Published: true, Theme: "auto",
		Items: `[{"type":"heading","id":0,"name":"x\u202Ey\t"}]`,
	}, nowMS(env))
	if err != nil {
		t.Fatalf("CreateStatusPage: %v", err)
	}
	if _, err := env.Store.CreateStatusIncident(ctx, &store.StatusIncident{PageID: id, Title: "Out\u202Eage",
		Status: "resolved", Body: "l1\r\nl2\x1b"}, nowMS(env)); err != nil {
		t.Fatalf("CreateStatusIncident: %v", err)
	}
	page, err := env.Store.GetStatusPage(ctx, id)
	if err != nil {
		t.Fatalf("GetStatusPage: %v", err)
	}
	v, err := buildView(ctx, env.Store, page, env.Clock.Now(), nil)
	if err != nil {
		t.Fatalf("buildView: %v", err)
	}
	if v.Title != "Tgnp.exe" || v.Description != "a\nb" || v.Items[0].Name != "xy" ||
		v.Incidents[0].Title != "Outage" || v.Incidents[0].Body != "l1\nl2" {
		t.Fatalf("view text not cleaned: %+v", v)
	}
}

// TestBuildViewTheme: the public theme is always one of the schema's
// values; anything else stored becomes "auto".
func TestBuildViewTheme(t *testing.T) {
	env := newEnv(t)
	for stored, want := range map[string]string{
		"auto": "auto", "light": "light", "dark": "dark", "": "auto", "neon": "auto", "Dark": "auto", "dark ": "auto",
	} {
		page := &store.StatusPage{ID: 1, Title: "T", Theme: stored, Published: true, Items: "[]"}
		v, err := buildView(context.Background(), env.Store, page, env.Clock.Now(), nil)
		if err != nil {
			t.Fatalf("buildView: %v", err)
		}
		if v.Theme != want {
			t.Errorf("stored theme %q: public theme %q, want %q", stored, v.Theme, want)
		}
	}
}
