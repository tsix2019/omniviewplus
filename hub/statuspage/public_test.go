package statuspage

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

const testDomain = "status.example.test"

var testWebFS = fstest.MapFS{
	"index.html":    {Data: []byte(`<!doctype html><html><head><title>OmniViewPlus</title></head><body><div id="app"></div></body></html>`)},
	"assets/app.js": {Data: []byte(`console.log("app")`)},
	"favicon.ico":   {Data: []byte{0, 0, 1, 0}},
}

// publicEnv seeds the fixture, registers the public and the management
// routes and serves everything through Public.Wrap around the real API
// server. hubtest's Do and DoRaw send their requests to env.Handler, so
// they pass through Wrap as well.
func publicEnv(t *testing.T, published bool, domain string) (*hubtest.Env, *Public) {
	t.Helper()
	env := newEnv(t)
	seedFixture(t, env, published, domain)
	pub := NewPublic(PublicOptions{Store: env.Store, Clock: env.Clock, WebFS: testWebFS})
	pub.RegisterRoutes(env.Server)
	RegisterRoutes(env.Server, env.Store, env.Clock, pub, "")
	env.Handler = pub.Wrap(env.Server.Handler())
	return env, pub
}

// panelStub stands in for the hub behind Wrap. The public status API is
// served by the real API server; everything else answers 418, so a 418
// proves that Wrap let a request through to the panel.
func panelStub(env *hubtest.Env) http.Handler {
	apiHandler := env.Server.Handler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, apiPrefix) {
			apiHandler.ServeHTTP(w, r)
			return
		}
		w.WriteHeader(http.StatusTeapot)
	})
}

// hubMux mirrors ovp-hub's root mux: routes of its own (/healthz,
// /ws/agent) and the API server on "/", whose fallback (the web panel)
// answers 418. Unlike panelStub it routes by the escaped path, exactly
// as the real hub does.
func hubMux(env *hubtest.Env) http.Handler {
	teapot := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) })
	env.Server.SetFallback(teapot)
	mux := http.NewServeMux()
	mux.Handle("GET /healthz", teapot)
	mux.Handle("GET /ws/agent", teapot)
	mux.Handle("/", env.Server.Handler())
	return mux
}

// newReq builds an anonymous request the way hubtest does (same origin
// and client address). host "" keeps the panel host "hub.test".
func newReq(method, host, path string, body io.Reader) *http.Request {
	req := httptest.NewRequest(method, hubtest.Origin+path, body)
	req.RemoteAddr = hubtest.RemoteAddr
	if host != "" {
		req.Host = host
	}
	return req
}

// serve sends req through env.Handler.
func serve(env *hubtest.Env, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	env.Handler.ServeHTTP(rec, req)
	return rec
}

// getOn sends an anonymous GET with the given Host header.
func getOn(env *hubtest.Env, host, path string) *httptest.ResponseRecorder {
	return serve(env, newReq(http.MethodGet, host, path, nil))
}

const (
	jsonPath  = "/api/v1/public/status/" + fxSlug
	badgePath = "/api/v1/public/status/" + fxSlug + "/badge/"
	shellMeta = `<meta name="ovp-status-slug" content="` + fxSlug + `"></head>`
)

func TestPublicStatusJSON(t *testing.T) {
	env, _ := publicEnv(t, true, "")
	rec := env.Do(hubtest.Anonymous, http.MethodGet, jsonPath, nil)
	if rec.Status != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Status, rec.Body)
	}
	v := decode[PublicView](t, rec)
	if v.Title != "Example Status" || v.Overall != StatusUp || len(v.Items) != 3 || len(v.Incidents) != 1 ||
		v.Items[1].Name != "Public API" || v.Items[1].Status != StatusUp || v.Items[2].Name != "Website" {
		t.Fatalf("view: %+v", v)
	}
	if got := rec.Header.Get("Cache-Control"); got != "public, max-age=30" {
		t.Errorf("Cache-Control = %q", got)
	}
	if got := rec.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q", got)
	}
	// Only GET is registered. DoRaw: the spec declares no POST operation
	// here, so there is no contract to check. The API server answers an
	// unregistered method with 404 or 405; either is fine.
	if rec = env.DoRaw(hubtest.Anonymous, http.MethodPost, jsonPath, map[string]any{}); rec.Status != http.StatusNotFound && rec.Status != http.StatusMethodNotAllowed {
		t.Errorf("POST = %d, want 404 or 405", rec.Status)
	}
}

// Phase-1 plan 4: a route registered with HandlePublic never authenticates
// (Server.serve returns h(w, r) before calling Authenticate), so credentials
// are ignored either way: a valid Bearer token is not required, and an
// invalid or malformed one is not rejected with 401.
func TestPublicRoutesNeedNoLoginButAcceptOne(t *testing.T) {
	env, _ := publicEnv(t, true, "")
	for _, role := range []auth.Role{hubtest.Anonymous, hubtest.ReadOnly, auth.RoleViewer, auth.RoleAdmin} {
		if rec := env.Do(role, http.MethodGet, jsonPath, nil); rec.Status != http.StatusOK {
			t.Errorf("GET as %q = %d, want 200", role, rec.Status)
		}
	}
	for _, header := range []string{"Bearer ovp_pat_not-a-real-token", "Bearer", "Basic Zm9vOmJhcg=="} {
		req := newReq(http.MethodGet, "", jsonPath, nil)
		req.Header.Set("Authorization", header)
		if rec := serve(env, req); rec.Code != http.StatusOK {
			t.Errorf("GET with Authorization %q = %d %s, want 200 (public routes ignore credentials)", header, rec.Code, rec.Body)
		}
	}
}

func TestPublicUnpublishedOrMissingIs404(t *testing.T) {
	env, _ := publicEnv(t, false, "")
	for _, p := range []string{jsonPath, badgePath + "1.svg", "/api/v1/public/status/nope", "/api/v1/public/status/nope/badge/0.svg"} {
		rec := env.Do(hubtest.Anonymous, http.MethodGet, p, nil)
		if rec.Status != http.StatusNotFound || rec.ErrorCode() != "not_found" {
			t.Errorf("GET %s = %d %q, want 404 not_found", p, rec.Status, rec.ErrorCode())
		}
	}
	for _, p := range []string{"/status/" + fxSlug, "/status/nope", "/status/Not%20A%20Slug"} {
		if rec := env.DoRaw(hubtest.Anonymous, http.MethodGet, p, nil); rec.Status != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", p, rec.Status)
		}
	}

	// A draft and a slug that does not exist give the same answer.
	draft := env.DoRaw(hubtest.Anonymous, http.MethodGet, jsonPath, nil)
	missing := env.DoRaw(hubtest.Anonymous, http.MethodGet, "/api/v1/public/status/nope", nil)
	if string(draft.Body) != string(missing.Body) || draft.Header.Get("Content-Type") != missing.Header.Get("Content-Type") {
		t.Errorf("draft and missing page differ:\n%s %q\n%s %q", draft.Body, draft.Header.Get("Content-Type"), missing.Body, missing.Header.Get("Content-Type"))
	}
	if got := draft.Header.Get("Cache-Control"); got != "" {
		t.Errorf("a 404 carries Cache-Control %q", got)
	}
}

func TestPublicBadge(t *testing.T) {
	env, _ := publicEnv(t, true, "")

	rec := env.Do(hubtest.Anonymous, http.MethodGet, badgePath+"1.svg", nil)
	if rec.Status != http.StatusOK || !strings.HasPrefix(rec.Header.Get("Content-Type"), "image/svg+xml") {
		t.Fatalf("badge 1: %d %q", rec.Status, rec.Header.Get("Content-Type"))
	}
	if body := string(rec.Body); !strings.Contains(body, ">Public API</text>") || !strings.Contains(body, ">up</text>") {
		t.Fatalf("badge 1 body: %s", body)
	}
	for header, want := range map[string]string{
		"Content-Security-Policy": "default-src 'none'; style-src 'unsafe-inline'",
		"X-Content-Type-Options":  "nosniff",
		"Cache-Control":           "public, max-age=30",
	} {
		if got := rec.Header.Get(header); got != want {
			t.Errorf("badge %s = %q, want %q", header, got, want)
		}
	}
	rec = env.Do(hubtest.Anonymous, http.MethodGet, badgePath+"2.svg", nil)
	if rec.Status != http.StatusOK || !strings.Contains(string(rec.Body), ">Website</text>") {
		t.Fatalf("badge 2: %d %s", rec.Status, rec.Body)
	}

	// 0 is a heading, 3 is out of range, the rest are malformed.
	for _, name := range []string{"0.svg", "3.svg", "x.svg", "-1.svg", "1.png", "1", ".svg", "12345.svg", "1.svg/extra", "+1.svg", "01.svg.svg"} {
		if rec := env.DoRaw(hubtest.Anonymous, http.MethodGet, badgePath+name, nil); rec.Status != http.StatusNotFound {
			t.Errorf("GET badge/%s = %d, want 404", name, rec.Status)
		}
	}
}

// The badge index is a position in the public view's items, not in the
// stored items: buildView drops stored entries outside the public schema,
// and the index must still name what the JSON shows at that position.
func TestPublicBadgeIndexesTheBuiltView(t *testing.T) {
	env, _ := publicEnv(t, true, "")
	execSQL(t, env, `UPDATE status_pages SET items = ? WHERE slug = ?`, fmt.Sprintf(
		`[{"type":"heading","id":0,"name":"Core"},{"type":"bogus","id":1,"name":"Hidden"},{"type":"device","id":%d,"name":"Public API"},{"type":"probe","id":%d,"name":"Website"}]`,
		fxDeviceID, fxProbeID), fxSlug)

	v := decode[PublicView](t, env.Do(hubtest.Anonymous, http.MethodGet, jsonPath, nil))
	if len(v.Items) != 3 || v.Items[1].Name != "Public API" || v.Items[2].Name != "Website" {
		t.Fatalf("view items: %+v", v.Items)
	}
	for file, want := range map[string]string{"1.svg": ">Public API</text>", "2.svg": ">Website</text>"} {
		rec := env.Do(hubtest.Anonymous, http.MethodGet, badgePath+file, nil)
		if rec.Status != http.StatusOK || !strings.Contains(string(rec.Body), want) {
			t.Errorf("badge %s = %d %s, want %s", file, rec.Status, rec.Body, want)
		}
	}
	if rec := env.DoRaw(hubtest.Anonymous, http.MethodGet, badgePath+"3.svg", nil); rec.Status != http.StatusNotFound {
		t.Errorf("badge 3 = %d, want 404 (the view has three items)", rec.Status)
	}
}

func TestPublicCacheAndInvalidate(t *testing.T) {
	env, pub := publicEnv(t, true, "")
	title := func() string {
		t.Helper()
		rec := env.DoRaw(hubtest.Anonymous, http.MethodGet, jsonPath, nil)
		if rec.Status != http.StatusOK {
			t.Fatalf("status = %d, body %s", rec.Status, rec.Body)
		}
		return decode[PublicView](t, rec).Title
	}

	if got := title(); got != "Example Status" {
		t.Fatalf("title = %q", got)
	}
	// A change that bypasses the management API stays invisible for 30 seconds.
	execSQL(t, env, `UPDATE status_pages SET title = 'Changed' WHERE slug = ?`, fxSlug)
	if got := title(); got != "Example Status" {
		t.Fatalf("title right after the change = %q, want the cached one", got)
	}
	env.Clock.Advance(29 * time.Second)
	if got := title(); got != "Example Status" {
		t.Fatalf("title after 29s = %q, want the cached one", got)
	}
	env.Clock.Advance(1 * time.Second)
	if got := title(); got != "Changed" {
		t.Fatalf("title after 30s = %q, want Changed", got)
	}

	execSQL(t, env, `UPDATE status_pages SET title = 'Again' WHERE slug = ?`, fxSlug)
	pub.Invalidate()
	if got := title(); got != "Again" {
		t.Fatalf("title after Invalidate = %q, want Again", got)
	}

	// The management API invalidates on its own.
	rec := env.Do(auth.RoleOperator, http.MethodPost, "/api/v1/status-pages/1/incidents", map[string]any{"title": "Fresh incident", "status": "investigating"})
	if rec.Status != http.StatusCreated {
		t.Fatalf("create incident: %d %s", rec.Status, rec.Body)
	}
	v := decode[PublicView](t, env.DoRaw(hubtest.Anonymous, http.MethodGet, jsonPath, nil))
	if len(v.Incidents) != 2 || v.Incidents[0].Title != "Fresh incident" {
		t.Fatalf("incidents after a management change: %+v", v.Incidents)
	}
}

// Unpublishing through the management API takes effect at once: the
// cached view is dropped and a 404 is not cached.
func TestPublicUnpublishIsImmediate(t *testing.T) {
	env, _ := publicEnv(t, true, "")
	if rec := env.Do(hubtest.Anonymous, http.MethodGet, jsonPath, nil); rec.Status != http.StatusOK {
		t.Fatalf("published = %d", rec.Status)
	}
	page := decode[pageListBody](t, env.Do(auth.RoleOperator, http.MethodGet, "/api/v1/status-pages", nil)).Items[0]
	in := PageInput{Slug: page.Slug, Title: page.Title, Description: page.Description, Domain: page.Domain,
		Published: false, Items: page.Items, Theme: page.Theme}
	if rec := env.Do(auth.RoleOperator, http.MethodPut, "/api/v1/status-pages/1", in); rec.Status != http.StatusOK {
		t.Fatalf("unpublish: %d %s", rec.Status, rec.Body)
	}
	for _, p := range []string{jsonPath, badgePath + "1.svg"} {
		if rec := env.Do(hubtest.Anonymous, http.MethodGet, p, nil); rec.Status != http.StatusNotFound {
			t.Errorf("GET %s after unpublishing = %d, want 404", p, rec.Status)
		}
	}
	if rec := env.DoRaw(hubtest.Anonymous, http.MethodGet, "/status/"+fxSlug, nil); rec.Status != http.StatusNotFound {
		t.Errorf("shell after unpublishing = %d, want 404", rec.Status)
	}
	execSQL(t, env, `UPDATE status_pages SET published = 1 WHERE slug = ?`, fxSlug)
	if rec := env.Do(hubtest.Anonymous, http.MethodGet, jsonPath, nil); rec.Status != http.StatusOK {
		t.Errorf("published again (no invalidation) = %d, want 200: a 404 must not be cached", rec.Status)
	}
}

func TestPublicRateLimit(t *testing.T) {
	env, _ := publicEnv(t, true, "")
	for i := 1; i <= 60; i++ {
		// Mix JSON and badge requests: they share one budget.
		p := jsonPath
		if i%2 == 0 {
			p = badgePath + "1.svg"
		}
		if rec := env.DoRaw(hubtest.Anonymous, http.MethodGet, p, nil); rec.Status != http.StatusOK {
			t.Fatalf("request %d = %d, want 200", i, rec.Status)
		}
	}
	rec := env.Do(hubtest.Anonymous, http.MethodGet, jsonPath, nil)
	if rec.Status != http.StatusTooManyRequests || rec.ErrorCode() != "rate_limited" || rec.Header.Get("Retry-After") != "60" {
		t.Fatalf("61st request = %d %q, Retry-After %q; want 429 rate_limited and 60", rec.Status, rec.ErrorCode(), rec.Header.Get("Retry-After"))
	}
	if rec := env.Do(hubtest.Anonymous, http.MethodGet, badgePath+"1.svg", nil); rec.Status != http.StatusTooManyRequests || rec.ErrorCode() != "rate_limited" {
		t.Fatalf("badge while limited = %d %q, want 429 rate_limited", rec.Status, rec.ErrorCode())
	}

	// Another client is not affected.
	other := newReq(http.MethodGet, "", jsonPath, nil)
	other.RemoteAddr = "198.51.100.9:40000"
	if rec := serve(env, other); rec.Code != http.StatusOK {
		t.Fatalf("other client = %d, want 200", rec.Code)
	}
	// The page shell is not rate limited.
	if rec := env.DoRaw(hubtest.Anonymous, http.MethodGet, "/status/"+fxSlug, nil); rec.Status != http.StatusOK {
		t.Fatalf("page shell while limited = %d, want 200", rec.Status)
	}

	env.Clock.Advance(time.Minute)
	if rec := env.DoRaw(hubtest.Anonymous, http.MethodGet, jsonPath, nil); rec.Status != http.StatusOK {
		t.Fatalf("after the window = %d, want 200", rec.Status)
	}
}

// Retry-After is a whole number of seconds, rounded up and at least 1.
func TestPublicRetryAfterIsWholeSeconds(t *testing.T) {
	env, _ := publicEnv(t, true, "")
	for i := 0; i < 60; i++ {
		env.DoRaw(hubtest.Anonymous, http.MethodGet, jsonPath, nil)
	}
	for _, step := range []struct {
		advance time.Duration
		want    string
	}{
		{30*time.Second + 400*time.Millisecond, "30"}, // 29.6 s left
		{29*time.Second + 500*time.Millisecond, "1"},  // 0.1 s left
		{99 * time.Millisecond, "1"},                  // 1 ms left
	} {
		env.Clock.Advance(step.advance)
		rec := env.Do(hubtest.Anonymous, http.MethodGet, jsonPath, nil)
		if rec.Status != http.StatusTooManyRequests || rec.Header.Get("Retry-After") != step.want {
			t.Errorf("after %v more: %d, Retry-After %q, want 429 and %q", step.advance, rec.Status, rec.Header.Get("Retry-After"), step.want)
		}
	}
}

func TestPublicClientIPOption(t *testing.T) {
	env := newEnv(t)
	seedFixture(t, env, true, "")
	pub := NewPublic(PublicOptions{Store: env.Store, Clock: env.Clock, WebFS: testWebFS,
		ClientIP: func(r *http.Request) string { return r.Header.Get("X-Test-Client") }})
	pub.RegisterRoutes(env.Server)
	env.Handler = pub.Wrap(env.Server.Handler())

	// 70 requests from 70 "clients" behind one RemoteAddr are all served.
	for i := 0; i < 70; i++ {
		req := newReq(http.MethodGet, "", jsonPath, nil)
		req.Header.Set("X-Test-Client", fmt.Sprintf("client-%d", i))
		if rec := serve(env, req); rec.Code != http.StatusOK {
			t.Fatalf("client %d = %d, want 200", i, rec.Code)
		}
	}
}

// The default key is api.ClientIP (RemoteAddr after ovp-hub's realIP
// middleware), never a header the client controls, and IPv6 clients share
// one budget per /64 (D20).
func TestPublicDefaultClientIP(t *testing.T) {
	env, _ := publicEnv(t, true, "")
	for i := 0; i < 60; i++ {
		req := newReq(http.MethodGet, "", jsonPath, nil)
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("198.51.100.%d", i))
		req.Header.Set("X-Real-IP", fmt.Sprintf("198.51.100.%d", i))
		if rec := serve(env, req); rec.Code != http.StatusOK {
			t.Fatalf("request %d = %d", i, rec.Code)
		}
	}
	req := newReq(http.MethodGet, "", jsonPath, nil)
	req.Header.Set("X-Forwarded-For", "198.51.100.200")
	if rec := serve(env, req); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("forwarding headers changed the client: %d, want 429", rec.Code)
	}

	for i := 0; i < 60; i++ {
		req := newReq(http.MethodGet, "", jsonPath, nil)
		req.RemoteAddr = fmt.Sprintf("[2001:db8:1:2::%x]:443", i+1)
		if rec := serve(env, req); rec.Code != http.StatusOK {
			t.Fatalf("IPv6 request %d = %d", i, rec.Code)
		}
	}
	req = newReq(http.MethodGet, "", jsonPath, nil)
	req.RemoteAddr = "[2001:db8:1:2:ffff::1]:443"
	if rec := serve(env, req); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("another address in the same /64 = %d, want 429", rec.Code)
	}
}

// PublicOptions.Online is passed to buildView (A12-2): a device whose
// agent is connected is up although it has not reported for a while.
func TestPublicOnlineOption(t *testing.T) {
	for _, tc := range []struct {
		name   string
		online func(int64) bool
		want   string
	}{
		{"connected", func(id int64) bool { return id == fxDeviceID }, StatusUp},
		{"nil", nil, StatusDown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newEnv(t)
			seedFixture(t, env, true, "")
			execSQL(t, env, `UPDATE devices SET last_seen = ? WHERE id = ?`, nowMS(env)-10*60_000, fxDeviceID)
			pub := NewPublic(PublicOptions{Store: env.Store, Clock: env.Clock, Online: tc.online})
			pub.RegisterRoutes(env.Server)
			env.Handler = pub.Wrap(env.Server.Handler())
			v := decode[PublicView](t, env.Do(hubtest.Anonymous, http.MethodGet, jsonPath, nil))
			if v.Items[1].Status != tc.want {
				t.Errorf("device status = %q, want %q", v.Items[1].Status, tc.want)
			}
		})
	}
}

func TestStatusPageShellOnPanelHost(t *testing.T) {
	env, _ := publicEnv(t, true, "")
	rec := env.DoRaw(hubtest.Anonymous, http.MethodGet, "/status/"+fxSlug, nil)
	if rec.Status != http.StatusOK || !strings.HasPrefix(rec.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("shell: %d %q", rec.Status, rec.Header.Get("Content-Type"))
	}
	if !strings.Contains(string(rec.Body), shellMeta) {
		t.Fatalf("shell lacks the slug meta tag:\n%s", rec.Body)
	}
	for header, want := range map[string]string{
		"Content-Security-Policy": "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; connect-src 'self'",
		"X-Frame-Options":         "DENY",
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "no-referrer",
		"Cache-Control":           "no-cache",
	} {
		if got := rec.Header.Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
	for _, p := range []string{"/status/" + fxSlug + "/extra", "/status/"} {
		if rec := env.DoRaw(hubtest.Anonymous, http.MethodGet, p, nil); rec.Status != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", p, rec.Status)
		}
	}
	if rec := env.DoRaw(hubtest.Anonymous, http.MethodPost, "/status/"+fxSlug, nil); rec.Status != http.StatusNotFound {
		t.Errorf("POST shell = %d, want 404", rec.Status)
	}
	if rec := serve(env, newReq(http.MethodHead, "", "/status/"+fxSlug, nil)); rec.Code != http.StatusOK {
		t.Errorf("HEAD shell = %d, want 200", rec.Code)
	}
}

// A web build whose index.html has no </head> cannot carry the slug, and
// without it the app would start as the full panel: refuse to serve it.
func TestStatusPageShellNeedsAHead(t *testing.T) {
	env := newEnv(t)
	seedFixture(t, env, true, testDomain)
	pub := NewPublic(PublicOptions{Store: env.Store, Clock: env.Clock, WebFS: fstest.MapFS{
		"index.html": {Data: []byte(`<!doctype html><div id="app"></div>`)},
	}})
	env.Handler = pub.Wrap(panelStub(env))
	logged := captureLog(pub)
	const msg = "has no </head>"
	for i := 0; i < 3; i++ {
		for _, host := range []string{"", testDomain} {
			if rec := getOn(env, host, "/status/"+fxSlug); rec.Code == http.StatusOK || strings.Contains(rec.Body.String(), `id="app"`) {
				t.Errorf("shell without </head> (Host %q) = %d %s", host, rec.Code, rec.Body)
			}
		}
	}
	// Every request fails the same way; the log gets one line a second.
	if n := logged(msg); n != 1 {
		t.Fatalf("6 requests in the same instant logged %d times, want 1", n)
	}
	env.Clock.Advance(time.Second)
	getOn(env, "", "/status/"+fxSlug)
	if n := logged(msg); n != 2 {
		t.Fatalf("after a second: logged %d times, want 2", n)
	}
	if n := logged("suppressed=5"); n != 1 {
		t.Errorf("the second line does not count the 5 suppressed failures")
	}
}

func TestWrapPassesEverythingElseThroughOnPanelHost(t *testing.T) {
	env, pub := publicEnv(t, true, testDomain)
	env.Handler = pub.Wrap(panelStub(env))

	for _, p := range []string{"/", "/login", "/api/v1/me", "/assets/app.js", "/status", "/statusx/main", "/api/v1/public/statusx"} {
		if rec := getOn(env, "", p); rec.Code != http.StatusTeapot {
			t.Errorf("GET %s on the panel host = %d, want it passed to the next handler", p, rec.Code)
		}
	}
	// The public API is not Wrap's business on the panel host: it reaches
	// the route registered with HandlePublic.
	if rec := getOn(env, "", jsonPath); rec.Code != http.StatusOK {
		t.Errorf("public JSON on the panel host = %d, want 200", rec.Code)
	}
}

func TestCustomDomainRouting(t *testing.T) {
	env, pub := publicEnv(t, true, testDomain)
	// Behind Wrap everything but the public status API answers 418, which
	// proves that nothing else gets through on the custom domain.
	env.Handler = pub.Wrap(panelStub(env))
	execSQL(t, env, `INSERT INTO status_pages(slug, title, published, created_at, updated_at) VALUES ('other', 'Other', 1, 1, 1)`)
	pub.Invalidate()

	cases := []struct {
		path string
		want int
	}{
		{"/", http.StatusOK},
		{"/status/" + fxSlug, http.StatusOK},
		{jsonPath, http.StatusOK},
		{badgePath + "1.svg", http.StatusOK},
		{"/assets/app.js", http.StatusOK},
		{"/favicon.ico", http.StatusOK},

		{"/status/other", http.StatusNotFound},
		{"/api/v1/public/status/other", http.StatusNotFound},
		{"/api/v1/public/status/other/badge/0.svg", http.StatusNotFound},
		{jsonPath + "/", http.StatusNotFound},
		{jsonPath + "/badge", http.StatusNotFound},
		{badgePath + "x.svg", http.StatusNotFound},
		{badgePath + "1.svg/extra", http.StatusNotFound},
		{"/api/v1/public/status/" + fxSlug + "x", http.StatusNotFound},
		{"/index.html", http.StatusNotFound},
		{"/assets/", http.StatusNotFound},
		{"/assets/../index.html", http.StatusNotFound},
		{"/assets/missing.js", http.StatusNotFound},
		{"/login", http.StatusNotFound},
		{"/setup", http.StatusNotFound},
		{"/api/v1/me", http.StatusNotFound},
		{"/api/v1/setup", http.StatusNotFound},
		{"/api/v1/status-pages", http.StatusNotFound},
		{"/api/v1/auth/login", http.StatusNotFound},
		{"/api/v1/users", http.StatusNotFound},
		{"/api/v1/devices", http.StatusNotFound},
		{"/api/v1/stream", http.StatusNotFound},
		{"/healthz", http.StatusNotFound},
		{"/ws/agent", http.StatusNotFound},
		{"/install.sh", http.StatusNotFound},
		{"/metrics", http.StatusNotFound},
	}
	for _, host := range []string{testDomain, "STATUS.Example.Test:8443", testDomain + ".", "Status.Example.Test.:443"} {
		for _, tc := range cases {
			rec := getOn(env, host, tc.path)
			if rec.Code != tc.want {
				t.Errorf("GET %s with Host %s = %d, want %d", tc.path, host, rec.Code, tc.want)
			}
			if c := rec.Header().Values("Set-Cookie"); len(c) != 0 {
				t.Errorf("GET %s with Host %s sets cookies %q", tc.path, host, c)
			}
		}
	}

	root := getOn(env, testDomain, "/")
	if !strings.Contains(root.Body.String(), shellMeta) {
		t.Errorf("root of the custom domain lacks the slug meta tag:\n%s", root.Body)
	}
	// "other" is published, so it is reachable on the panel host only.
	if rec := getOn(env, "", "/api/v1/public/status/other"); rec.Code != http.StatusOK {
		t.Errorf("other page on the panel host = %d, want 200", rec.Code)
	}

	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch, http.MethodOptions} {
		for _, p := range []string{"/", "/api/v1/auth/login", "/api/v1/setup", jsonPath, "/status/" + fxSlug} {
			req := newReq(method, testDomain, p, strings.NewReader(`{}`))
			req.Header.Set("Content-Type", "application/json")
			if rec := serve(env, req); rec.Code != http.StatusNotFound {
				t.Errorf("%s %s on the custom domain = %d, want 404", method, p, rec.Code)
			}
		}
	}
	if rec := serve(env, newReq(http.MethodHead, testDomain, "/", nil)); rec.Code != http.StatusOK {
		t.Errorf("HEAD / on the custom domain = %d, want 200", rec.Code)
	}
}

// Credentials sent to a custom domain change nothing: the admin routes
// are still 404 and no session cookie is set or renewed.
func TestCustomDomainIgnoresCredentials(t *testing.T) {
	env, pub := publicEnv(t, true, testDomain)
	env.Handler = pub.Wrap(hubMux(env))
	for _, p := range []string{"/api/v1/me", "/api/v1/status-pages", "/api/v1/users", "/login", jsonPath} {
		req := newReq(http.MethodGet, testDomain, p, nil)
		req.Header.Set("Authorization", "Bearer "+env.Token(auth.RoleAdmin))
		rec := serve(env, req)
		want := http.StatusNotFound
		if p == jsonPath {
			want = http.StatusOK
		}
		if rec.Code != want {
			t.Errorf("GET %s as admin on the custom domain = %d, want %d", p, rec.Code, want)
		}
		if c := rec.Header().Values("Set-Cookie"); len(c) != 0 {
			t.Errorf("GET %s sets cookies %q", p, c)
		}
	}
}

// Escaped paths do not sneak past the custom-domain check: Wrap decides on
// the decoded path, the hub's muxes route on the escaped one, so only
// unescaped API paths are passed on.
func TestCustomDomainEscapedPathsStayIsolated(t *testing.T) {
	env, pub := publicEnv(t, true, testDomain)
	env.Handler = pub.Wrap(hubMux(env))

	if rec := getOn(env, testDomain, jsonPath); rec.Code != http.StatusOK {
		t.Fatalf("own JSON = %d, want 200", rec.Code)
	}
	for _, p := range []string{
		"/api%2Fv1%2Fpublic%2Fstatus%2F" + fxSlug,
		"/api%2Fv1%2Fpublic%2Fstatus%2F" + fxSlug + "%2Fbadge%2F1.svg",
		"/api/v1/public/status/" + fxSlug + "%2Fbadge%2F1.svg",
		"/api/v1/public/status/" + fxSlug + "/badge%2F1.svg",
		"/api/v1/public/status/%6Dain",
		"/%61pi/v1/public/status/" + fxSlug,
		"//api/v1/public/status/" + fxSlug,
		"/api/v1/public/status/" + fxSlug + "/../../../../ws/agent",
		"/api/v1/public/status/" + fxSlug + "/badge/../../../../../healthz",
		"/ws%2Fagent",
		"/status%2F" + fxSlug + "%2F..%2F..%2Flogin",
		// Double encoding: decoded once, "%2F" stays literal text.
		"/api%252Fv1%252Fpublic%252Fstatus%252F" + fxSlug,
		"/api/v1/public/status/" + fxSlug + "%252Fbadge%252F1.svg",
		"/api/v1/public/status/%256Dain",
		"/status%252F" + fxSlug,
		"/assets%252Fapp.js",
	} {
		rec := getOn(env, testDomain, p)
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s on the custom domain = %d, want 404", p, rec.Code)
		}
	}
}

func TestCustomDomainOfUnpublishedPageStaysIsolated(t *testing.T) {
	env, pub := publicEnv(t, false, testDomain)
	env.Handler = pub.Wrap(panelStub(env))
	for _, p := range []string{"/", "/status/" + fxSlug, jsonPath, badgePath + "1.svg", "/login", "/api/v1/me", "/assets/app.js"} {
		if rec := getOn(env, testDomain, p); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", p, rec.Code)
		}
	}
}

func TestCustomDomainIsPickedUpAfterInvalidate(t *testing.T) {
	env, pub := publicEnv(t, true, "")
	env.Handler = pub.Wrap(panelStub(env))

	if rec := getOn(env, testDomain, "/login"); rec.Code != http.StatusTeapot {
		t.Fatalf("unbound host = %d, want pass-through", rec.Code)
	}
	execSQL(t, env, `UPDATE status_pages SET domain = ? WHERE slug = ?`, testDomain, fxSlug)
	if rec := getOn(env, testDomain, "/login"); rec.Code != http.StatusTeapot {
		t.Fatalf("domain table should still be cached, got %d", rec.Code)
	}
	env.Clock.Advance(30 * time.Second)
	if rec := getOn(env, testDomain, "/login"); rec.Code != http.StatusNotFound {
		t.Fatalf("after 30s the bound host = %d, want 404", rec.Code)
	}

	execSQL(t, env, `UPDATE status_pages SET domain = '' WHERE slug = ?`, fxSlug)
	pub.Invalidate()
	if rec := getOn(env, testDomain, "/login"); rec.Code != http.StatusTeapot {
		t.Fatalf("after unbinding and Invalidate = %d, want pass-through", rec.Code)
	}
}

// A domain stored in another case or with a trailing dot (rows written
// by any path other than the management routes) still matches.
func TestCustomDomainTableIsNormalised(t *testing.T) {
	env, pub := publicEnv(t, true, "")
	env.Handler = pub.Wrap(panelStub(env))
	execSQL(t, env, `UPDATE status_pages SET domain = ? WHERE slug = ?`, "Status.Example.TEST.", fxSlug)
	pub.Invalidate()
	for _, host := range []string{testDomain, "STATUS.example.test:80"} {
		if rec := getOn(env, host, "/login"); rec.Code != http.StatusNotFound {
			t.Errorf("GET /login with Host %s = %d, want 404", host, rec.Code)
		}
	}
}

func TestPublicWithoutWebFS(t *testing.T) {
	env := newEnv(t)
	seedFixture(t, env, true, testDomain)
	pub := NewPublic(PublicOptions{Store: env.Store, Clock: env.Clock})
	pub.RegisterRoutes(env.Server)
	env.Handler = pub.Wrap(env.Server.Handler())

	for _, host := range []string{"", testDomain} {
		if rec := getOn(env, host, jsonPath); rec.Code != http.StatusOK {
			t.Errorf("JSON without a web build (Host %q) = %d, want 200", host, rec.Code)
		}
	}
	for _, p := range []string{"/", "/assets/app.js"} {
		if rec := getOn(env, testDomain, p); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s without a web build = %d, want 404", p, rec.Code)
		}
	}
	var nilPublic *Public
	nilPublic.Invalidate() // must not panic
}

// A slow build of one page holds up neither other pages nor Invalidate,
// and a build that an Invalidate overtook is not cached.
func TestPublicSlowBuildBlocksNothingElse(t *testing.T) {
	env, pub := publicEnv(t, true, "")
	execSQL(t, env, `INSERT INTO status_pages(slug, title, published, created_at, updated_at) VALUES ('other', 'Other', 1, 1, 1)`)

	entered, release := make(chan struct{}), make(chan struct{})
	var first atomic.Bool
	first.Store(true)
	pub.afterBuild = func(slug string) {
		if slug == fxSlug && first.CompareAndSwap(true, false) {
			close(entered)
			<-release
		}
	}
	type result struct {
		code  int
		title string
	}
	done := make(chan result)
	go func() {
		rec := getOn(env, "", jsonPath)
		var v PublicView
		_ = json.Unmarshal(rec.Body.Bytes(), &v)
		done <- result{rec.Code, v.Title}
	}()
	<-entered

	if rec := getOn(env, "", "/api/v1/public/status/other"); rec.Code != http.StatusOK {
		t.Errorf("other page while main builds = %d, want 200", rec.Code)
	}
	execSQL(t, env, `UPDATE status_pages SET title = 'Changed' WHERE slug = ?`, fxSlug)
	pub.Invalidate() // must not wait for the build
	close(release)

	if r := <-done; r.code != http.StatusOK || r.title != "Example Status" {
		t.Fatalf("slow build = %d %q", r.code, r.title)
	}
	v := decode[PublicView](t, env.Do(hubtest.Anonymous, http.MethodGet, jsonPath, nil))
	if v.Title != "Changed" {
		t.Fatalf("title after the overtaken build = %q, want Changed (stale view cached)", v.Title)
	}
}

// Concurrent requests for one page share a single build.
func TestPublicConcurrentRequestsShareABuild(t *testing.T) {
	env, pub := publicEnv(t, true, "")
	var builds atomic.Int32
	entered, release := make(chan struct{}), make(chan struct{})
	pub.afterBuild = func(string) {
		if builds.Add(1) == 1 {
			close(entered)
			<-release
		}
	}
	const n = 8
	codes := make(chan int, n)
	go func() { codes <- getOn(env, "", jsonPath).Code }()
	<-entered
	for i := 1; i < n; i++ {
		go func() { codes <- getOn(env, "", jsonPath).Code }()
	}
	for pub.waiters(fxSlug) < n-1 {
		runtime.Gosched()
	}
	close(release)
	for i := 0; i < n; i++ {
		if c := <-codes; c != http.StatusOK {
			t.Errorf("request = %d, want 200", c)
		}
	}
	if got := builds.Load(); got != 1 {
		t.Errorf("builds = %d, want 1", got)
	}
}

// Management handlers call Invalidate concurrently with public requests;
// run under -race.
func TestPublicInvalidateIsConcurrencySafe(t *testing.T) {
	env, pub := publicEnv(t, true, testDomain)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				pub.Invalidate()
				for _, host := range []string{"", testDomain} {
					req := newReq(http.MethodGet, host, jsonPath, nil)
					req.RemoteAddr = fmt.Sprintf("198.51.100.%d:1", g*20+i)
					if c := serve(env, req).Code; c != http.StatusOK {
						t.Errorf("GET = %d", c)
					}
				}
				if c := getOn(env, testDomain, "/").Code; c != http.StatusOK {
					t.Errorf("shell = %d", c)
				}
			}
		}()
	}
	wg.Wait()
}

// waiters reports how many requests wait for the running build of slug.
func (p *Public) waiters(slug string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if f, ok := p.flights[slug]; ok {
		return f.waiters
	}
	return 0
}

// breakStatusPages makes every status page query fail until the returned
// function restores the table.
func breakStatusPages(t *testing.T, env *hubtest.Env) (restore func()) {
	t.Helper()
	execSQL(t, env, `ALTER TABLE status_pages RENAME TO status_pages_gone`)
	return func() {
		t.Helper()
		execSQL(t, env, `ALTER TABLE status_pages_gone RENAME TO status_pages`)
	}
}

// Invalidate only marks the domain table stale: while it cannot be
// reloaded, the last known custom domains stay isolated instead of
// falling through to the panel.
func TestCustomDomainStaysIsolatedWhenReloadFails(t *testing.T) {
	env, pub := publicEnv(t, true, testDomain)
	env.Handler = pub.Wrap(panelStub(env))
	captureLog(pub)
	if rec := getOn(env, testDomain, "/login"); rec.Code != http.StatusNotFound {
		t.Fatalf("bound host = %d, want 404", rec.Code)
	}
	restore := breakStatusPages(t, env)
	pub.Invalidate()
	for i := 0; i < 5; i++ {
		for _, p := range []string{"/login", "/api/v1/me", "/ws/agent"} {
			if rec := getOn(env, testDomain, p); rec.Code != http.StatusNotFound {
				t.Fatalf("request %d: GET %s after Invalidate with the reload failing = %d, want 404", i+1, p, rec.Code)
			}
		}
	}
	env.Clock.Advance(viewTTL)
	if rec := getOn(env, testDomain, "/login"); rec.Code != http.StatusNotFound {
		t.Fatalf("stale table with the reload failing = %d, want 404", rec.Code)
	}

	restore()
	execSQL(t, env, `UPDATE status_pages SET domain = '' WHERE slug = ?`, fxSlug)
	pub.Invalidate()
	if rec := getOn(env, testDomain, "/login"); rec.Code != http.StatusTeapot {
		t.Fatalf("after recovery and unbinding = %d, want pass-through", rec.Code)
	}
}

// Before any table has loaded, no host is a custom domain (accepted
// fail-open). PrimeDomains lets the hub load the table before it listens.
func TestPrimeDomains(t *testing.T) {
	env := newEnv(t)
	seedFixture(t, env, true, testDomain)
	pub := NewPublic(PublicOptions{Store: env.Store, Clock: env.Clock, WebFS: testWebFS})
	env.Handler = pub.Wrap(panelStub(env))
	captureLog(pub)

	restore := breakStatusPages(t, env)
	if err := pub.PrimeDomains(context.Background()); err == nil {
		t.Fatalf("PrimeDomains with the table missing = nil, want an error")
	}
	if rec := getOn(env, testDomain, "/login"); rec.Code != http.StatusTeapot {
		t.Fatalf("never loaded = %d, want pass-through (fail-open)", rec.Code)
	}
	restore()
	if err := pub.PrimeDomains(context.Background()); err != nil {
		t.Fatalf("PrimeDomains = %v", err)
	}
	if rec := getOn(env, testDomain, "/login"); rec.Code != http.StatusNotFound {
		t.Fatalf("after PrimeDomains = %d, want 404", rec.Code)
	}
}

// captureLog sends pub's log to a buffer and returns a counter of the
// lines that contain msg.
func captureLog(pub *Public) (count func(msg string) int) {
	var mu sync.Mutex
	var buf strings.Builder
	pub.log = slog.New(slog.NewTextHandler(writerFunc(func(b []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return buf.Write(b)
	}), nil))
	return func(msg string) int {
		mu.Lock()
		defer mu.Unlock()
		return strings.Count(buf.String(), msg)
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(b []byte) (int, error) { return f(b) }

// A failing domain-table reload is retried at most once a second, with
// one log line per retry; requests in between use the current table.
func TestDomainReloadBacksOff(t *testing.T) {
	env, pub := publicEnv(t, true, testDomain)
	env.Handler = pub.Wrap(panelStub(env))
	logged := captureLog(pub)
	const msg = "load custom domains"
	login := func() int { return getOn(env, testDomain, "/login").Code }

	if c := login(); c != http.StatusNotFound {
		t.Fatalf("bound host = %d, want 404", c)
	}
	restore := breakStatusPages(t, env)
	pub.Invalidate()
	for i := 0; i < 5; i++ {
		if c := login(); c != http.StatusNotFound {
			t.Fatalf("request %d = %d, want 404", i+1, c)
		}
	}
	if n := logged(msg); n != 1 {
		t.Fatalf("5 requests in the same instant logged %d failed loads, want 1", n)
	}
	env.Clock.Advance(999 * time.Millisecond)
	login()
	if n := logged(msg); n != 1 {
		t.Fatalf("a retry within the second: %d failed loads logged, want 1", n)
	}
	env.Clock.Advance(time.Millisecond)
	login()
	if n := logged(msg); n != 2 {
		t.Fatalf("after a second: %d failed loads logged, want 2", n)
	}

	// Recovery: the unbinding is picked up by the first retry that is due.
	restore()
	execSQL(t, env, `UPDATE status_pages SET domain = '' WHERE slug = ?`, fxSlug)
	env.Clock.Advance(999 * time.Millisecond)
	if c := login(); c != http.StatusNotFound {
		t.Fatalf("within the back-off = %d, want 404 from the stale table", c)
	}
	env.Clock.Advance(time.Millisecond)
	if c := login(); c != http.StatusTeapot {
		t.Fatalf("after the back-off = %d, want pass-through (domain unbound)", c)
	}
	if n := logged(msg); n != 2 {
		t.Fatalf("%d failed loads logged, want 2", n)
	}
}

// A view that keeps failing to build is logged at most once a second.
func TestBuildErrorsAreLoggedOncePerSecond(t *testing.T) {
	env, pub := publicEnv(t, true, "")
	logged := captureLog(pub)
	const msg = "build public view"
	execSQL(t, env, `ALTER TABLE status_incidents RENAME TO status_incidents_gone`)

	for _, p := range []string{jsonPath, jsonPath, badgePath + "1.svg", "/status/" + fxSlug, "/status/" + fxSlug} {
		if rec := getOn(env, "", p); rec.Code != http.StatusInternalServerError {
			t.Fatalf("GET %s = %d, want 500", p, rec.Code)
		}
	}
	if n := logged(msg); n != 1 {
		t.Fatalf("5 failures in the same instant logged %d times, want 1", n)
	}
	env.Clock.Advance(time.Second)
	getOn(env, "", jsonPath)
	if n := logged(msg); n != 2 {
		t.Fatalf("after a second: logged %d times, want 2", n)
	}
	if n := logged("suppressed=4"); n != 1 {
		t.Errorf("the second line does not count the 4 suppressed failures")
	}
}

// The shell's error answers on the panel host carry the same security
// headers as its 200 and as the custom-domain 404s.
func TestStatusPageShellErrorsCarrySecurityHeaders(t *testing.T) {
	env, pub := publicEnv(t, true, "")
	captureLog(pub)
	check := func(name string, rec *httptest.ResponseRecorder, wantCode int) {
		t.Helper()
		if rec.Code != wantCode {
			t.Errorf("%s = %d, want %d", name, rec.Code, wantCode)
		}
		for header, want := range map[string]string{
			"Content-Security-Policy": shellCSP,
			"X-Frame-Options":         "DENY",
			"X-Content-Type-Options":  "nosniff",
			"Referrer-Policy":         "no-referrer",
		} {
			if got := rec.Header().Get(header); got != want {
				t.Errorf("%s: %s = %q, want %q", name, header, got, want)
			}
		}
	}
	check("missing slug", getOn(env, "", "/status/nope"), http.StatusNotFound)
	check("malformed slug", getOn(env, "", "/status/Not%20A%20Slug"), http.StatusNotFound)
	check("POST", serve(env, newReq(http.MethodPost, "", "/status/"+fxSlug, nil)), http.StatusNotFound)

	noWeb := newEnv(t)
	seedFixture(t, noWeb, true, "")
	noWeb.Handler = NewPublic(PublicOptions{Store: noWeb.Store, Clock: noWeb.Clock}).Wrap(panelStub(noWeb))
	check("no web build", getOn(noWeb, "", "/status/"+fxSlug), http.StatusNotFound)

	execSQL(t, env, `ALTER TABLE status_incidents RENAME TO status_incidents_gone`)
	check("build failure", getOn(env, "", "/status/"+fxSlug), http.StatusInternalServerError)
}

// An asset path with a ".." segment is a 404 like any other unknown path,
// even when it cleans to an existing file (http.ServeFileFS would
// answer 400).
func TestCustomDomainAssetDotDotIs404(t *testing.T) {
	env, pub := publicEnv(t, true, testDomain)
	env.Handler = pub.Wrap(panelStub(env))
	for _, p := range []string{"/assets/../favicon.ico", "/x/../assets/app.js", "/assets/./../assets/app.js", "/..", "/assets/.."} {
		if rec := getOn(env, testDomain, p); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", p, rec.Code)
		}
	}
	for _, p := range []string{"/assets/app.js", "/favicon.ico"} {
		if rec := getOn(env, testDomain, p); rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", p, rec.Code)
		}
	}
}

// In an absolute-form request line ("GET http://host/path HTTP/1.1") the
// URL's host takes precedence over the Host header (net/http, RFC 9112
// section 3.2.2), so the custom-domain decision follows the request
// target. Isolation is a browser-origin boundary, not access control.
func TestCustomDomainAbsoluteFormRequest(t *testing.T) {
	env, pub := publicEnv(t, true, testDomain)
	env.Handler = pub.Wrap(panelStub(env))
	read := func(raw string) *http.Request {
		t.Helper()
		req, err := http.ReadRequest(bufio.NewReader(strings.NewReader(raw)))
		if err != nil {
			t.Fatal(err)
		}
		req.RemoteAddr = hubtest.RemoteAddr
		return req
	}
	if rec := serve(env, read("GET http://"+testDomain+"/login HTTP/1.1\r\nHost: hub.test\r\n\r\n")); rec.Code != http.StatusNotFound {
		t.Errorf("absolute form naming the custom domain, Host: panel = %d, want 404", rec.Code)
	}
	if rec := serve(env, read("GET http://hub.test/login HTTP/1.1\r\nHost: "+testDomain+"\r\n\r\n")); rec.Code != http.StatusTeapot {
		t.Errorf("absolute form naming the panel, Host: custom domain = %d, want pass-through", rec.Code)
	}
}
