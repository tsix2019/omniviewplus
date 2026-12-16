package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// pathIDExempt lists the {id} routes this test does not hold to api.ParseID
// yet, with the reason. Keep it empty: an entry is a known bug.
var pathIDExempt = map[string]string{}

// Every registered route with an {id} wildcard answers a non-canonical id
// with the same JSON 404 as a missing resource, although the resource with
// the canonical id 1 exists, and before it looks at the request body.
func TestServeRefusesNonCanonicalPathIDs(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	routes := make(chan []api.Route, 2)
	testOnAPI = func(s *api.Server) { routes <- s.Routes() }
	t.Cleanup(func() { testOnAPI = nil })

	// First start: the administrator (user 1) and a channel (id 1), which
	// needs the hub's secret box.
	s := startServe(t, dir)
	<-routes
	base := "http://" + s.addr
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Timeout: waitTimeout}
	if code, body := send(t, c, base, "POST", "/api/v1/setup", setupJSON(t, dir)); code != 201 {
		t.Fatalf("POST /api/v1/setup = %d %s", code, body)
	}
	if code, body := send(t, c, base, "POST", "/api/v1/channels",
		`{"name":"sc","type":"serverchan","enabled":false,"min_severity":"info","config":{"sendkey":"SCTnotarealsendkey01"}}`); code != 201 {
		t.Fatalf("POST /api/v1/channels = %d %s", code, body)
	}
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}

	seedOneOfEach(t, dir)

	// Second start: the session cookie of the first one is still valid.
	s = startServe(t, dir)
	registered := <-routes
	base = "http://" + s.addr

	// Assumes every numeric path wildcard is named {id} and registered
	// through api.Server (openapi.yaml's other wildcards are names or tokens),
	// except {device_id} of an administrator's phone revoke, which always
	// names the seeded phone 2 (phone 1 goes to /me/mobile-devices/{id}).
	var withID []string
	for _, rt := range registered {
		if strings.Contains(rt.Pattern, "{id}") {
			withID = append(withID, rt.Pattern)
		}
	}
	sort.Strings(withID)
	if want := openapiIDOperations(t); strings.Join(withID, "\n") != strings.Join(want, "\n") {
		t.Fatalf("registered {id} routes:\n%s\nopenapi.yaml {id} operations:\n%s", strings.Join(withID, "\n"), strings.Join(want, "\n"))
	}

	bad := []string{"+1", "01", "1%20", "%201", "0", "-1", "1.0", "0x1", "9223372036854775808"}
	// canonical checks that the canonical id names an existing resource:
	// whatever the answer, it is not the malformed-id 404, so those 404s
	// come from the id rule.
	canonical := func(method, path, refused string) {
		t.Helper()
		p := strings.Replace(path, "{id}", "1", 1)
		if code, body := send(t, c, base, method, p, "{}"); code == http.StatusNotFound && body == refused {
			t.Errorf("%s %s = %d %s; the seeded resource 1 should exist", method, p, code, body)
		}
	}
	type pending struct{ path, refused string }
	var deletes []pending // checked last: they remove the resource
	for _, pattern := range withID {
		if reason, ok := pathIDExempt[pattern]; ok {
			t.Logf("skipped %s: %s", pattern, reason)
			continue
		}
		method, path, _ := strings.Cut(pattern, " ")
		path = strings.NewReplacer("{kind}", "containers", "{name}", "web", "{device_id}", "2").Replace(path)
		var refused string // the body of the 404 for a malformed id
		for _, id := range bad {
			p := strings.Replace(path, "{id}", id, 1)
			code, body := send(t, c, base, method, p, "{}")
			if code != http.StatusNotFound || errorCode(body) != "not_found" {
				t.Errorf("%s %s = %d %s; want 404 not_found", method, p, code, body)
			}
			refused = body
		}
		switch {
		case method == http.MethodDelete:
			deletes = append(deletes, pending{path, refused})
		case strings.HasSuffix(path, "/channels/{id}/test"): // would send a notification
		default:
			canonical(method, path, refused)
		}
	}
	// Deleting a device or a status page also removes what hangs below it
	// (traffic plan, probes, incidents), so those two go last.
	parent := func(p string) bool { return p == "/api/v1/devices/{id}" || p == "/api/v1/status-pages/{id}" }
	sort.SliceStable(deletes, func(i, j int) bool { return !parent(deletes[i].path) && parent(deletes[j].path) })
	for _, d := range deletes {
		canonical(http.MethodDelete, d.path, d.refused)
	}
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}
}

// seedOneOfEach gives every resource an {id} route names a row with id 1
// (users and the default rules have one already).
func seedOneOfEach(t *testing.T, dir string) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(dir, "ovp.db"), clock.Real())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
	}()
	now := time.Now().UnixMilli()
	_, hash := ingest.NewToken(ingest.PrefixDevice)
	one := func(what string, id int64, err error) {
		t.Helper()
		if err != nil || id != 1 {
			t.Fatalf("seed %s: id %d, %v; want id 1", what, id, err)
		}
	}
	id, err := st.CreateDevice(ctx, "vps-1", "", hash, "")
	one("device", id, err)
	id, err = st.CreateProbe(ctx, store.Probe{DeviceID: 1, Name: "web", Kind: "http", Target: "https://example.com/",
		IntervalSec: 60, TimeoutSec: 10, Severity: "warning", Enabled: true}, now)
	one("probe", id, err)
	_, enrollHash := ingest.NewToken(ingest.PrefixEnroll)
	id, err = st.CreateEnrollToken(ctx, "e", enrollHash, "", nil, 0, now)
	one("enroll token", id, err)
	id, err = st.CreateAPIToken(ctx, 1, "pat", "pat-hash", "read", nil, now)
	one("api token", id, err)
	rule := int64(1)
	id, err = st.InsertAlert(ctx, &store.Alert{RuleID: &rule, DeviceID: 1, Key: "rule:1:dev:1:", Kind: "metric",
		Severity: "warning", Title: "t", Detail: "d", FiredAt: now})
	one("alert", id, err)
	id, err = st.CreateSilence(ctx, &store.Silence{ScopeType: "global", StartsAt: now, EndsAt: now + 3_600_000,
		Reason: "r", CreatedBy: "root", CreatedAt: now})
	one("silence", id, err)
	id, err = st.CreateDashboard(ctx, &store.Dashboard{Name: "d", OwnerID: 1, Layout: `{"cols":12,"widgets":[]}`}, now)
	one("dashboard", id, err)
	id, err = st.CreateStatusPage(ctx, &store.StatusPage{Slug: "s", Title: "S", Items: "[]", Theme: "auto"}, now)
	one("status page", id, err)
	id, err = st.CreateStatusIncident(ctx, &store.StatusIncident{PageID: 1, Title: "i", Status: "investigating"}, now)
	one("status incident", id, err)
	// Disabled, so that send-now answers 409 report_disabled and sends nothing.
	id, err = st.CreateReport(ctx, &store.Report{Name: "r", Period: "weekly", SendWeekday: 1, SendDay: 1, SendMinute: 540,
		TZ: "UTC", ScopeType: "global", Locale: "en", Enabled: false, CreatedAt: now})
	one("report", id, err)
	// Two phones of the administrator: 1 for /me/mobile-devices/{id}, 2 for
	// /users/{id}/mobile-devices/{device_id}; each route removes its own.
	for n := int64(1); n <= 2; n++ {
		_, tokHash := ingest.NewToken(ingest.PrefixMobile)
		_, wgtHash := ingest.NewToken(ingest.PrefixWidget)
		id, err = st.CreateMobileDevice(ctx, 1, "phone", "android", "0.6.0", tokHash, wgtHash, now)
		if err != nil || id != n {
			t.Fatalf("seed mobile device: id %d, %v; want id %d", id, err, n)
		}
	}
}

// openapiIDOperations lists "METHOD /path" for every operation of
// proto/openapi.yaml whose path has an {id} parameter, sorted.
func openapiIDOperations(t *testing.T) []string {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile(hubtest.SpecPath())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for path, item := range doc.Paths.Map() {
		if !strings.Contains(path, "{id}") {
			continue
		}
		for method := range item.Operations() {
			out = append(out, method+" "+path)
		}
	}
	sort.Strings(out)
	return out
}

// send makes a same-origin request with a JSON body and returns the status
// and body. A log stream is opened as the panel opens it.
func send(t *testing.T, c *http.Client, base, method, path, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, base+path, strings.NewReader(body))
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", base)
	if strings.HasSuffix(path, "/logs") || strings.HasSuffix(path, "/logs/journal") {
		req.Header.Set("Accept", "text/event-stream") // as the panel's EventSource
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, strings.TrimSpace(string(b))
}

func errorCode(body string) string {
	var e struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal([]byte(body), &e)
	return e.Error.Code
}
