package statuspage

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// forbidden lists every internal value of the fixture. None may appear
// anywhere in a public response.
var forbidden = []string{
	strconv.FormatInt(fxDeviceID, 10),
	strconv.FormatInt(fxProbeID, 10),
	fxDeviceName,
	fxHostname,
	"leak-host-zz91",
	fxIP,
	fxPrivateIP,
	fxProbeName,
	fxTarget,
	"secret-target",
}

// assertNoLeak scans the body and every header value of a response. No
// public response may set a cookie either (A14-2).
func assertNoLeak(t *testing.T, what string, rec *httptest.ResponseRecorder) {
	t.Helper()
	assertNoneOf(t, what, rec, forbidden)
}

// assertNoneOf is assertNoLeak with its own list of secrets.
func assertNoneOf(t *testing.T, what string, rec *httptest.ResponseRecorder, secrets []string) {
	t.Helper()
	text := rec.Body.String()
	for name, values := range rec.Header() {
		text += "\n" + name + ": " + strings.Join(values, ", ")
	}
	for _, secret := range secrets {
		if strings.Contains(text, secret) {
			t.Errorf("%s leaks %q:\n%s", what, secret, text)
		}
	}
	if c := rec.Header().Values("Set-Cookie"); len(c) != 0 {
		t.Errorf("%s sets cookies %q", what, c)
	}
}

// publicResponses fetches every public representation of the fixture
// page, on the panel host and on the custom domain.
func publicResponses(t *testing.T, env *hubtest.Env) map[string]*httptest.ResponseRecorder {
	t.Helper()
	out := map[string]*httptest.ResponseRecorder{}
	for _, host := range []string{"", testDomain} {
		for _, p := range []string{jsonPath, badgePath + "1.svg", badgePath + "2.svg", "/status/" + fxSlug} {
			rec := getOn(env, host, p)
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s (Host %q) = %d, want 200; body %s", p, host, rec.Code, rec.Body)
			}
			out[fmt.Sprintf("GET %s (Host %q)", p, host)] = rec
		}
	}
	out["GET / (custom domain)"] = getOn(env, testDomain, "/")
	return out
}

func TestPublicResponsesDoNotLeakInternals(t *testing.T) {
	env, pub := publicEnv(t, true, testDomain)

	// Guard against a vacuous test: the management API does expose the
	// ids, so the scan is able to find them.
	manage := env.Do(auth.RoleOperator, http.MethodGet, "/api/v1/status-pages", nil)
	if body := string(manage.Body); !strings.Contains(body, forbidden[0]) || !strings.Contains(body, forbidden[1]) {
		t.Fatalf("management API does not show the fixture ids; the leak scan would prove nothing:\n%s", body)
	}

	for what, rec := range publicResponses(t, env) {
		assertNoLeak(t, what, rec)
	}

	// Take the device and the probe down. Alert titles and details carry
	// internal names; they must not surface either.
	now := nowMS(env)
	execSQL(t, env, `UPDATE devices SET last_seen = ? WHERE id = ?`, now-3_600_000, fxDeviceID)
	execSQL(t, env, `INSERT INTO alerts(rule_id, device_id, key, kind, severity, title, detail, fired_at)
		VALUES (NULL, ?, ?, 'offline', 'critical', ?, ?, ?)`,
		fxDeviceID, fmt.Sprintf("offline:dev:%d", fxDeviceID), fxDeviceName+" is offline", "last address "+fxIP, now-3_500_000)
	execSQL(t, env, `UPDATE probes SET last_ok = 0 WHERE id = ?`, fxProbeID)
	execSQL(t, env, `INSERT INTO alerts(rule_id, device_id, key, kind, severity, title, detail, fired_at)
		VALUES (NULL, ?, ?, 'probe', 'warning', ?, ?, ?)`,
		fxDeviceID, fmt.Sprintf("probe:%d", fxProbeID), fxProbeName+" failed", "GET "+fxTarget+": connection refused", now-600_000)
	pub.Invalidate()

	responses := publicResponses(t, env)
	for what, rec := range responses {
		assertNoLeak(t, what+" while down", rec)
	}
	var v PublicView
	if err := json.Unmarshal(responses[fmt.Sprintf("GET %s (Host %q)", jsonPath, "")].Body.Bytes(), &v); err != nil {
		t.Fatalf("decode the public view: %v", err)
	}
	if v.Overall != StatusDown || v.Items[1].Status != StatusDown || v.Items[2].Status != StatusDown {
		t.Fatalf("the down state did not reach the public view: %+v", v)
	}

	// Error responses are scanned too.
	for _, p := range []string{badgePath + "0.svg", badgePath + "9.svg", "/api/v1/public/status/nope", "/status/nope"} {
		assertNoLeak(t, "GET "+p, getOn(env, "", p))
	}
}

func TestCustomDomainHidesThePanel(t *testing.T) {
	env, _ := publicEnv(t, true, testDomain)

	// withToken is a request for the custom domain carrying a valid API token.
	withToken := func(role auth.Role, path string) *http.Request {
		req := newReq(http.MethodGet, testDomain, path, nil)
		req.Header.Set("Authorization", "Bearer "+env.Token(role))
		return req
	}

	// On the panel host the token works...
	if rec := env.Do(auth.RoleViewer, http.MethodGet, "/api/v1/me", nil); rec.Status != http.StatusOK {
		t.Fatalf("GET /api/v1/me on the panel host = %d, want 200", rec.Status)
	}
	// ...and the very same request on the custom domain finds nothing.
	if rec := serve(env, withToken(auth.RoleViewer, "/api/v1/me")); rec.Code != http.StatusNotFound {
		t.Fatalf("GET /api/v1/me on the custom domain = %d, want 404", rec.Code)
	}

	for _, p := range []string{"/login", "/setup", "/settings/status-pages", "/api/v1/setup", "/api/v1/overview",
		"/api/v1/status-pages", "/api/v1/attention", "/api/v1/dashboards", "/api/v1/stream?topics=overview"} {
		if rec := serve(env, withToken(auth.RoleAdmin, p)); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s on the custom domain = %d, want 404", p, rec.Code)
		}
	}

	// Correct credentials do not help either: the login route is not there.
	login := newReq(http.MethodPost, testDomain, "/api/v1/auth/login",
		strings.NewReader(`{"username":"admin","password":"`+hubtest.Password+`"}`))
	login.Header.Set("Content-Type", "application/json")
	if rec := serve(env, login); rec.Code != http.StatusNotFound {
		t.Errorf("POST /api/v1/auth/login on the custom domain = %d, want 404", rec.Code)
	}
}

// jsonFields returns the JSON names of a struct's fields.
func jsonFields(v any) []string {
	t := reflect.TypeOf(v)
	out := make([]string, 0, t.NumField())
	for i := 0; i < t.NumField(); i++ {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// TestPublicViewFieldAllowlist fails when someone adds a field to the
// public structs. Adding one is a privacy decision: extend the allowlist
// only after checking the field against the information-minimisation
// rule of the phase 2 spec, section 8.3.
func TestPublicViewFieldAllowlist(t *testing.T) {
	cases := []struct {
		name string
		got  []string
		want []string
	}{
		{"PublicView", jsonFields(PublicView{}), []string{"description", "generated_at", "incidents", "items", "overall", "theme", "title"}},
		{"PublicItem", jsonFields(PublicItem{}), []string{"history", "name", "status", "type", "uptime_24h", "uptime_30d", "uptime_7d"}},
		{"PublicIncident", jsonFields(PublicIncident{}), []string{"body", "created_at", "status", "title", "updated_at"}},
	}
	for _, tc := range cases {
		if !slices.Equal(tc.got, tc.want) {
			t.Errorf("%s JSON fields = %v, want exactly %v", tc.name, tc.got, tc.want)
		}
	}
}

// --- Beyond the brief -------------------------------------------------

// fxHubProbeID is a hub-run probe (no device) that some tests add.
const fxHubProbeID = int64(765432198)

// everyPublicResponse fetches the JSON, the badges 0..badges, the page
// shell on both hosts and "/" on the custom domain, whatever their status.
func everyPublicResponse(env *hubtest.Env, badges int) map[string]*httptest.ResponseRecorder {
	out := map[string]*httptest.ResponseRecorder{}
	for _, host := range []string{"", testDomain} {
		paths := []string{jsonPath, "/status/" + fxSlug}
		for i := 0; i <= badges; i++ {
			paths = append(paths, badgePath+strconv.Itoa(i)+".svg")
		}
		for _, p := range paths {
			out[fmt.Sprintf("GET %s (Host %q)", p, host)] = getOn(env, host, p)
		}
	}
	out["GET / (custom domain)"] = getOn(env, testDomain, "/")
	return out
}

// publicView decodes the public JSON from the panel host.
func publicView(t *testing.T, env *hubtest.Env) PublicView {
	t.Helper()
	rec := getOn(env, "", jsonPath)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s = %d %s", jsonPath, rec.Code, rec.Body)
	}
	var v PublicView
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode the public view: %v", err)
	}
	return v
}

// queryInt runs a one-value query on the store's reader.
func queryInt(t *testing.T, env *hubtest.Env, query string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := env.Store.Reader().QueryRowContext(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	return n
}

// A15-1 (decision D19): the fixture device and probe are deleted through
// the REST API and new ones get the same ids. The new objects were never
// published, so nothing of them may appear on the public page, and in
// particular not under the old public names "Public API" and "Website".
func TestPublicSurfaceAfterIDReuse(t *testing.T) {
	env, _ := publicEnv(t, true, testDomain)
	ctx := context.Background()
	now := nowMS(env)

	// SQLite gives a new row max(rowid)+1. Rows just below the fixture ids
	// make the next device and the next probe reuse exactly those ids.
	execSQL(t, env, `INSERT INTO devices(id, name, token_hash, created_at) VALUES (?, 'anchor', 'anchor-hash', ?)`, fxDeviceID-1, now)
	execSQL(t, env, `INSERT INTO probes(id, device_id, name, kind, target, created_at) VALUES (?, ?, 'anchor', 'tcp', 'anchor.test:1', ?)`,
		fxProbeID-1, fxDeviceID-1, now)

	before := publicView(t, env)
	if len(before.Items) != 3 || before.Items[1].Name != "Public API" || before.Items[2].Name != "Website" {
		t.Fatalf("fixture view: %+v", before.Items)
	}
	page, err := env.Store.StatusPageBySlug(ctx, fxSlug)
	if err != nil {
		t.Fatal(err)
	}
	oldItems := page.Items

	// The probe first (DeleteProbe), then the device (DeleteDevice): both
	// prune paths of D19 run. Neither route invalidates the public cache.
	for _, p := range []string{fmt.Sprintf("/api/v1/probes/%d", fxProbeID), fmt.Sprintf("/api/v1/devices/%d", fxDeviceID)} {
		if rec := env.Do(auth.RoleOperator, http.MethodDelete, p, nil); rec.Status != http.StatusNoContent {
			t.Fatalf("DELETE %s = %d %s", p, rec.Status, rec.Body)
		}
	}

	// New objects with the same ids, healthy, with fresh internal values.
	const (
		newName   = "reused-device-rr4"
		newHost   = "reused-host-rr4.internal"
		newIP     = "198.51.100.44"
		newProbe  = "reused-probe-rr4"
		newTarget = "https://reused-target.example/ping"
	)
	devID, err := env.Store.CreateDevice(ctx, newName, "", "reused-hash-rr4", "")
	if err != nil {
		t.Fatal(err)
	}
	if devID != fxDeviceID {
		t.Fatalf("new device id = %d, want the reused id %d", devID, fxDeviceID)
	}
	execSQL(t, env, `UPDATE devices SET hostname = ?, last_ip = ?, last_seen = ? WHERE id = ?`, newHost, newIP, now, devID)
	probeID, err := env.Store.CreateProbe(ctx, store.Probe{DeviceID: devID, Name: newProbe, Kind: "http", Target: newTarget,
		IntervalSec: 60, TimeoutSec: 10, Severity: "warning", Enabled: true}, now)
	if err != nil {
		t.Fatal(err)
	}
	if probeID != fxProbeID {
		t.Fatalf("new probe id = %d, want the reused id %d", probeID, fxProbeID)
	}
	execSQL(t, env, `UPDATE probes SET last_ok = 1 WHERE id = ?`, probeID)
	execSQL(t, env, `INSERT INTO probe_results_1h(probe_id, ts, ok_count, total, avg_latency_ms) VALUES (?, ?, 60, 60, 5)`,
		probeID, floorHour(now)-hourMS)

	// Non-vacuity: had the page kept its items, the new objects would
	// be published as "up" under the old names.
	if v, err := buildView(ctx, env.Store, &store.StatusPage{Published: true, Items: oldItems, Theme: "auto"}, env.Clock.Now(), nil); err != nil ||
		v.Items[1].Name != "Public API" || v.Items[1].Status != StatusUp || v.Items[2].Name != "Website" || v.Items[2].Status != StatusUp {
		t.Fatalf("the old items do not resolve to the new objects; the test would prove nothing: %+v, %v", v, err)
	}

	// D19 pruned the stored items inside the delete transactions.
	page, err = env.Store.StatusPageBySlug(ctx, fxSlug)
	if err != nil {
		t.Fatal(err)
	}
	if want := `[{"type":"heading","id":0,"name":"Core"}]`; page.Items != want {
		t.Errorf("stored items after the deletes = %s, want %s", page.Items, want)
	}

	// Let the cached view expire, as it would without any Invalidate.
	env.Clock.Advance(viewTTL)
	after := publicView(t, env)
	if len(after.Items) != 1 || after.Items[0].Type != ItemHeading || after.Overall != StatusUnknown {
		t.Fatalf("public items after the id reuse = %+v (overall %s), want only the heading", after.Items, after.Overall)
	}
	secrets := append(slices.Clone(forbidden), "Public API", "Website", newName, newHost, newIP, newProbe, newTarget,
		"reused-target", "reused-hash-rr4", `"up"`)
	for what, rec := range everyPublicResponse(env, 2) {
		assertNoneOf(t, what+" after the id reuse", rec, secrets)
	}
	for _, host := range []string{"", testDomain} {
		for _, b := range []string{"1.svg", "2.svg"} {
			if rec := getOn(env, host, badgePath+b); rec.Code != http.StatusNotFound {
				t.Errorf("badge %s (Host %q) after the id reuse = %d, want 404", b, host, rec.Code)
			}
		}
	}
}

// A hub-run probe (device NULL, A11-3/N3) is published under its public
// name only; its target, its internal name and its id never appear.
func TestPublicHubProbe(t *testing.T) {
	env, _ := publicEnv(t, true, testDomain)
	now := nowMS(env)
	const (
		hubName   = "internal-hub-probe-hh6"
		hubTarget = "https://hub-only-target-hh6.example/login"
	)
	execSQL(t, env, `INSERT INTO probes(id, device_id, runner, name, kind, target, enabled, last_ok, created_at)
		VALUES (?, NULL, 'hub', ?, 'http', ?, 1, 0, ?)`, fxHubProbeID, hubName, hubTarget, now-40*dayMS)
	execSQL(t, env, `INSERT INTO alerts(rule_id, device_id, key, kind, severity, title, detail, fired_at)
		VALUES (NULL, NULL, ?, 'probe', 'critical', ?, ?, ?)`,
		fmt.Sprintf("probe:%d", fxHubProbeID), hubName+" failed", "GET "+hubTarget+": 503", now-60_000)
	execSQL(t, env, `INSERT INTO probe_results_1h(probe_id, ts, ok_count, total, avg_latency_ms) VALUES (?, ?, 45, 60, 9)`,
		fxHubProbeID, floorHour(now)-hourMS)

	// Added through the management API, which also invalidates the cache.
	list := decode[pageListBody](t, env.Do(auth.RoleOperator, http.MethodGet, "/api/v1/status-pages", nil))
	if len(list.Items) != 1 {
		t.Fatalf("pages: %+v", list.Items)
	}
	p := list.Items[0]
	items := append(p.Items, Item{Type: ItemProbe, ID: fxHubProbeID, Name: "Checkout"})
	put := map[string]any{"slug": p.Slug, "title": p.Title, "description": p.Description, "domain": p.Domain,
		"published": p.Published, "items": items, "theme": p.Theme}
	if rec := env.Do(auth.RoleOperator, http.MethodPut, fmt.Sprintf("/api/v1/status-pages/%d", p.ID), put); rec.Status != http.StatusOK {
		t.Fatalf("PUT page = %d %s", rec.Status, rec.Body)
	}

	v := publicView(t, env)
	if len(v.Items) != 4 {
		t.Fatalf("items: %+v", v.Items)
	}
	hub := v.Items[3]
	if hub.Name != "Checkout" || hub.Type != ItemProbe || hub.Status != StatusDown || hub.Uptime24h == nil || *hub.Uptime24h != 75 {
		t.Fatalf("hub probe item = %+v, want Checkout, probe, down, 75%% in 24h", hub)
	}
	for _, host := range []string{"", testDomain} {
		rec := getOn(env, host, badgePath+"3.svg")
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Checkout") {
			t.Errorf("badge 3 (Host %q) = %d %s", host, rec.Code, rec.Body)
		}
	}
	secrets := append(slices.Clone(forbidden), hubName, hubTarget, "hub-only-target", strconv.FormatInt(fxHubProbeID, 10))
	for what, rec := range everyPublicResponse(env, 3) {
		assertNoneOf(t, what, rec, secrets)
	}
}

// Mutation-style check: every internal field the public surface could be
// built from carries a distinctive sentinel, the store is shown to hold
// each one, and none of them may appear in the public JSON, a badge or the
// page shell, on either host.
func TestPublicSurfaceHidesEverySentinel(t *testing.T) {
	env, _ := publicEnv(t, true, testDomain)
	now := nowMS(env)

	type planted struct{ table, column, value string }
	var sentinels []planted
	set := func(table, column, where string, key int64, value any) {
		t.Helper()
		execSQL(t, env, `UPDATE `+table+` SET `+column+` = ? WHERE `+where+` = ?`, value, key)
		sentinels = append(sentinels, planted{table, column, fmt.Sprint(value)})
	}
	inserted := func(table, column, value string) {
		sentinels = append(sentinels, planted{table, column, value})
	}

	// A hub-run multistep probe joins the page, next to the fixture's
	// agent probe.
	execSQL(t, env, `INSERT INTO probes(id, device_id, runner, name, kind, target, enabled, last_ok, created_at)
		VALUES (?, NULL, 'hub', 'x', 'multistep', 'x', 1, 1, ?)`, fxHubProbeID, now-40*dayMS)
	execSQL(t, env, `UPDATE status_pages SET items = ? WHERE slug = ?`, fmt.Sprintf(
		`[{"type":"heading","id":0,"name":"Core"},{"type":"device","id":%d,"name":"Public API"},{"type":"probe","id":%d,"name":"Website"},{"type":"probe","id":%d,"name":"Checkout"}]`,
		fxDeviceID, fxProbeID, fxHubProbeID), fxSlug)

	// The device: every column but its timestamps.
	for column, value := range map[string]string{
		"name": "sntl-dev-name", "token_hash": "sntl-token-hash-9f8e7d", "fingerprint": "sntl-fingerprint",
		"grp": "sntl-group", "note": "sntl-note", "hostname": "sntl-hostname.internal", "os": "sntl-os",
		"arch": "sntl-arch", "platform": "sntl-platform", "kernel": "sntl-kernel", "agent_version": "9.8.7-sntl",
		"install_type": "sntl-install", "last_ip": "198.51.100.201",
	} {
		set("devices", column, "id", fxDeviceID, value)
	}
	set("device_inventory", "json", "device_id", fxDeviceID,
		`{"private_ips":["10.99.88.77"],"public_ip":"198.51.100.202","hostname":"sntl-inventory-host"}`)
	for _, ip := range []string{"10.99.88.77", "198.51.100.202", "sntl-inventory-host"} {
		inserted("device_inventory", "json", ip)
	}

	// Both probes: name, target, expectation, multistep headers and body,
	// push token hash and last value.
	steps := `{"steps":[{"method":"POST","url":"https://sntl-step-url.example/api",` +
		`"headers":{"Authorization":"Bearer sntl-step-secret"},"body":"sntl-step-body"}]}`
	for i, id := range []int64{fxProbeID, fxHubProbeID} {
		set("probes", "name", "id", id, fmt.Sprintf("sntl-probe-name-%d", i))
		set("probes", "target", "id", id, fmt.Sprintf("https://sntl-probe-target-%d.example/health", i))
		set("probes", "expect", "id", id, fmt.Sprintf("sntl-expect-%d", i))
		set("probes", "params", "id", id, steps)
		set("probes", "push_token_hash", "id", id, fmt.Sprintf("sntl-push-hash-%d", i))
		set("probes", "last_value", "id", id, 9182.7364+float64(i))
	}
	for _, s := range []string{"sntl-step-url", "sntl-step-secret", "sntl-step-body"} {
		inserted("probes", "params", s)
	}
	execSQL(t, env, `INSERT INTO probe_results_raw(probe_id, ts, ok, latency_ms, detail) VALUES (?, ?, 1, 4711, 'sntl-result-detail')`,
		fxProbeID, now-1000)
	inserted("probe_results_raw", "detail", "sntl-result-detail")
	execSQL(t, env, `INSERT INTO probe_results_1h(probe_id, ts, ok_count, total, avg_latency_ms) VALUES (?, ?, 60, 60, 8273.6455)`,
		fxHubProbeID, floorHour(now)-hourMS)
	inserted("probe_results_1h", "avg_latency_ms", "8273.6455")

	// Firing alerts for the device and the hub probe, an active silence
	// and a metric series with a label and a value.
	execSQL(t, env, `INSERT INTO alerts(rule_id, device_id, key, kind, severity, title, detail, value, fired_at)
		VALUES (NULL, ?, ?, 'threshold', 'warning', 'sntl-alert-title-1', 'sntl-alert-detail-1', 6354.2817, ?)`,
		fxDeviceID, fmt.Sprintf("rule:1:dev:%d", fxDeviceID), now-60_000)
	execSQL(t, env, `INSERT INTO alerts(rule_id, device_id, key, kind, severity, title, detail, fired_at)
		VALUES (NULL, NULL, ?, 'probe', 'warning', 'sntl-alert-title-2', 'sntl-alert-detail-2', ?)`,
		fmt.Sprintf("probe:%d", fxHubProbeID), now-60_000)
	for _, i := range []string{"1", "2"} {
		inserted("alerts", "title", "sntl-alert-title-"+i)
		inserted("alerts", "detail", "sntl-alert-detail-"+i)
	}
	inserted("alerts", "value", "6354.2817")
	execSQL(t, env, `INSERT INTO silences(scope_type, scope_value, starts_at, ends_at, reason, created_by, created_at)
		VALUES ('device', ?, ?, ?, 'sntl-silence-reason', 'sntl-silence-author', ?)`,
		strconv.FormatInt(fxDeviceID, 10), now-3_600_000, now+3_600_000, now-3_600_000)
	inserted("silences", "reason", "sntl-silence-reason")
	inserted("silences", "created_by", "sntl-silence-author")
	execSQL(t, env, `INSERT INTO series(device_id, metric, label, last_ts, last_value) VALUES (?, 'disk.usage', 'sntl-mount-label', ?, 5463.1928)`,
		fxDeviceID, now)
	inserted("series", "label", "sntl-mount-label")
	inserted("series", "last_value", "5463.1928")

	// Non-vacuity: the store holds every sentinel where it was planted.
	for _, s := range sentinels {
		if n := queryInt(t, env, `SELECT COUNT(*) FROM `+s.table+` WHERE CAST(`+s.column+` AS TEXT) LIKE '%' || ? || '%'`, s.value); n == 0 {
			t.Fatalf("sentinel %q is not stored in %s.%s; the scan would prove nothing", s.value, s.table, s.column)
		}
	}
	// The ids are sentinels as well.
	secrets := []string{strconv.FormatInt(fxDeviceID, 10), strconv.FormatInt(fxProbeID, 10), strconv.FormatInt(fxHubProbeID, 10)}
	for _, s := range sentinels {
		secrets = append(secrets, s.value)
	}

	v := publicView(t, env)
	if len(v.Items) != 4 || v.Items[3].Name != "Checkout" || v.Items[3].Status != StatusUp {
		t.Fatalf("public items: %+v", v.Items)
	}
	responses := everyPublicResponse(env, 3)
	for _, b := range []int{1, 2, 3} {
		for _, host := range []string{"", testDomain} {
			if rec := responses[fmt.Sprintf("GET %s (Host %q)", badgePath+strconv.Itoa(b)+".svg", host)]; rec.Code != http.StatusOK {
				t.Errorf("badge %d (Host %q) = %d, want 200", b, host, rec.Code)
			}
		}
	}
	for what, rec := range responses {
		assertNoneOf(t, what, rec, secrets)
	}
}

// A draft, a slug that does not exist, a host that is not bound and a
// custom domain asked for anything but its own published page all get
// the same 404: byte-identical bodies and identical headers, one shape
// for the JSON API paths and one for everything else.
func TestPublicNotFoundIsUniform(t *testing.T) {
	const (
		draftDomain   = "draft.example.test"
		unknownDomain = "unknown.example.test"
		apiBase       = "/api/v1/public/status/"
	)
	env := newEnv(t)
	seedFixture(t, env, false, draftDomain) // "main" is a draft bound to draftDomain
	execSQL(t, env, `INSERT INTO status_pages(slug, title, domain, published, items, created_at, updated_at)
		VALUES ('pub', 'Published', ?, 1, '[]', 1, 1)`, testDomain)
	pub := NewPublic(PublicOptions{Store: env.Store, Clock: env.Clock, WebFS: testWebFS})
	pub.RegisterRoutes(env.Server)
	env.Handler = pub.Wrap(hubMux(env))

	// Sanity: the published page is served on its domain.
	if rec := getOn(env, testDomain, apiBase+"pub"); rec.Code != http.StatusOK {
		t.Fatalf("published page on its domain = %d %s", rec.Code, rec.Body)
	}

	type req struct{ host, path string }
	groups := map[string][]req{
		"API": {
			{"", apiBase + fxSlug},
			{"", apiBase + "nope"},
			{"", apiBase + "NOT_A_SLUG"},
			{"", apiBase + fxSlug + "/badge/1.svg"},
			{"", apiBase + "nope/badge/1.svg"},
			{unknownDomain, apiBase + fxSlug},
			{unknownDomain, apiBase + "nope"},
			{draftDomain, apiBase + fxSlug},
			{draftDomain, apiBase + fxSlug + "/badge/1.svg"},
			{draftDomain, apiBase + "nope"},
			{testDomain, apiBase + fxSlug},
			{testDomain, apiBase + "nope"},
			{testDomain, apiBase + fxSlug + "/badge/1.svg"},
		},
		"page": {
			{"", "/status/" + fxSlug},
			{"", "/status/nope"},
			{unknownDomain, "/status/" + fxSlug},
			{unknownDomain, "/status/nope"},
			{draftDomain, "/"},
			{draftDomain, "/status/" + fxSlug},
			{draftDomain, "/status/nope"},
			{draftDomain, "/assets/app.js"},
			{draftDomain, "/login"},
			{testDomain, "/status/" + fxSlug},
			{testDomain, "/status/nope"},
			{testDomain, "/login"},
		},
	}
	for name, reqs := range groups {
		var first *httptest.ResponseRecorder
		var firstReq req
		for _, rq := range reqs {
			rec := getOn(env, rq.host, rq.path)
			if rec.Code != http.StatusNotFound {
				t.Errorf("%s: GET %s (Host %q) = %d, want 404", name, rq.path, rq.host, rec.Code)
				continue
			}
			if c := rec.Header().Get("Cache-Control"); c != "" {
				t.Errorf("%s: GET %s (Host %q) carries Cache-Control %q", name, rq.path, rq.host, c)
			}
			if first == nil {
				first, firstReq = rec, rq
				continue
			}
			if rec.Body.String() != first.Body.String() {
				t.Errorf("%s: GET %s (Host %q) body %q differs from GET %s (Host %q) body %q",
					name, rq.path, rq.host, rec.Body, firstReq.path, firstReq.host, first.Body)
			}
			if !maps.EqualFunc(rec.Header(), first.Header(), slices.Equal) {
				t.Errorf("%s: GET %s (Host %q) headers %v differ from GET %s (Host %q) headers %v",
					name, rq.path, rq.host, rec.Header(), firstReq.path, firstReq.host, first.Header())
			}
		}
		if first != nil {
			t.Logf("%s 404: %v %q", name, first.Header(), first.Body)
		}
	}
}
