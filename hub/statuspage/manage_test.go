package statuspage

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// fxNow is where the status page tests put the clock: noon UTC, so that
// "today" consists of exactly twelve complete hours. The uptime numbers
// expected from the fixture (fixture_test.go) depend on it.
var fxNow = time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)

// newEnv is hubtest.New with the clock moved forward from hubtest.StartMS
// to fxNow.
func newEnv(t *testing.T) *hubtest.Env {
	t.Helper()
	env := hubtest.New(t)
	env.Clock.Advance(fxNow.Sub(env.Clock.Now()))
	return env
}

// decode JSON-decodes the response body into T or fails the test.
func decode[T any](t *testing.T, r *hubtest.Response) T {
	t.Helper()
	var v T
	r.JSON(&v)
	return v
}

func nowMS(env *hubtest.Env) int64 { return env.Clock.Now().UnixMilli() }

// execSQL runs one write statement through the store's writer.
func execSQL(t *testing.T, env *hubtest.Env, query string, args ...any) {
	t.Helper()
	ctx := context.Background()
	err := env.Store.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, query, args...)
		return err
	})
	if err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}

type pageBody struct {
	ID          int64  `json:"id"`
	Slug        string `json:"slug"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Domain      string `json:"domain"`
	Published   bool   `json:"published"`
	Items       []Item `json:"items"`
	Theme       string `json:"theme"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
}

type pageListBody struct {
	Items      []pageBody `json:"items"`
	NextCursor *string    `json:"next_cursor"` // always null: not paginated
}

type incidentBody struct {
	ID        int64  `json:"id"`
	PageID    int64  `json:"page_id"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	Body      string `json:"body"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

type incidentListBody struct {
	Items      []incidentBody `json:"items"`
	NextCursor *string        `json:"next_cursor"`
}

// countingInvalidator counts Invalidate calls. Handlers may call it
// concurrently; tests read n only after their requests have returned.
type countingInvalidator struct {
	mu sync.Mutex
	n  int
}

func (c *countingInvalidator) Invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n++
}

// testPublicURL is the hub's public URL in the management tests. Its host
// is what agents, the installer and push probes use (A11-2).
const testPublicURL = "https://Panel.Example.Test:8443/ovp"

// manageEnv registers the management routes and seeds device 5, its
// probe 8 and the hub-run probe 9 (no device).
func manageEnv(t *testing.T) (*hubtest.Env, *countingInvalidator) {
	t.Helper()
	env := newEnv(t)
	execSQL(t, env, `INSERT INTO devices(id, name, token_hash, created_at) VALUES (5, 'internal-device', 'h5', 1)`)
	execSQL(t, env, `INSERT INTO probes(id, device_id, name, kind, target, created_at) VALUES (8, 5, 'internal-probe', 'http', 'https://internal.example.test', 1)`)
	execSQL(t, env, `INSERT INTO probes(id, device_id, runner, name, kind, target, created_at) VALUES (9, NULL, 'hub', 'internal-hub-probe', 'http', 'https://hub-target.example.test', 1)`)
	inv := &countingInvalidator{}
	RegisterRoutes(env.Server, env.Store, env.Clock, inv, testPublicURL)
	return env, inv
}

func pageInput(slug string) map[string]any {
	return map[string]any{"slug": slug, "title": "Main", "items": []Item{
		{Type: ItemHeading, ID: 77, Name: "Core"},
		{Type: ItemDevice, ID: 5, Name: "Public API"},
		{Type: ItemProbe, ID: 8, Name: "Website"},
	}}
}

func createPage(t *testing.T, env *hubtest.Env, body any) pageBody {
	t.Helper()
	rec := env.Do(auth.RoleOperator, http.MethodPost, "/api/v1/status-pages", body)
	if rec.Status != http.StatusCreated {
		t.Fatalf("create page: %d %s", rec.Status, rec.Body)
	}
	return decode[pageBody](t, rec)
}

func TestStatusPageLifecycle(t *testing.T) {
	env, inv := manageEnv(t)

	p := createPage(t, env, pageInput("main"))
	if p.Slug != "main" || p.Title != "Main" || p.Theme != "auto" || p.Published || p.Domain != "" ||
		len(p.Items) != 3 || p.Items[0].ID != 0 || p.Items[1].ID != 5 || p.CreatedAt != nowMS(env) {
		t.Fatalf("created: %+v", p)
	}

	rec := env.Do(auth.RoleOperator, http.MethodGet, "/api/v1/status-pages", nil)
	if list := decode[pageListBody](t, rec); rec.Status != http.StatusOK || len(list.Items) != 1 || list.Items[0].ID != p.ID ||
		list.NextCursor != nil || !strings.Contains(string(rec.Body), `"next_cursor":null`) {
		t.Fatalf("list: %d %s", rec.Status, rec.Body)
	}

	update := map[string]any{"slug": "renamed", "title": "Renamed", "description": "All systems", "domain": "Status.Example.Test",
		"published": true, "items": []Item{}, "theme": "dark"}
	rec = env.Do(auth.RoleOperator, http.MethodPut, fmt.Sprintf("/api/v1/status-pages/%d", p.ID), update)
	if rec.Status != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Status, rec.Body)
	}
	u := decode[pageBody](t, rec)
	if u.Slug != "renamed" || u.Title != "Renamed" || u.Description != "All systems" || u.Domain != "status.example.test" ||
		!u.Published || u.Items == nil || len(u.Items) != 0 || u.Theme != "dark" {
		t.Fatalf("updated: %+v", u)
	}

	if rec = env.Do(auth.RoleOperator, http.MethodDelete, fmt.Sprintf("/api/v1/status-pages/%d", p.ID), nil); rec.Status != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Status, rec.Body)
	}
	if rec = env.Do(auth.RoleOperator, http.MethodDelete, fmt.Sprintf("/api/v1/status-pages/%d", p.ID), nil); rec.Status != http.StatusNotFound {
		t.Fatalf("second delete: %d", rec.Status)
	}
	if inv.n != 3 {
		t.Fatalf("Invalidate called %d times, want 3 (create, update, delete)", inv.n)
	}
}

func TestStatusPageValidation(t *testing.T) {
	env, inv := manageEnv(t)
	with := func(key string, value any) map[string]any {
		in := pageInput("main")
		in[key] = value
		return in
	}
	cases := []struct {
		name string
		body any
	}{
		{"bad slug", with("slug", "Not A Slug")},
		{"blank title", with("title", "  ")},
		{"bad theme", with("theme", "neon")},
		{"domain with a port", with("domain", "status.example.test:8443")},
		{"domain equal to the panel host", with("domain", "hub.test")}, // the Host of hubtest.Origin
		{"domain equal to the panel host in another case", with("domain", "Hub.Test")},
		{"domain is an IP literal", with("domain", "10.0.0.5")},
		{"domain equal to the public_url host", with("domain", "panel.example.test")},
		{"domain equal to the public_url host in another case", with("domain", " PANEL.example.TEST ")},
		{"unknown item type", with("items", []Item{{Type: "group", ID: 1, Name: "x"}})},
		{"item without a name", with("items", []Item{{Type: ItemDevice, ID: 5, Name: ""}})},
		{"item name of only bidi controls", with("items", []Item{{Type: ItemDevice, ID: 5, Name: "\u202E\u2066"}})},
		{"device that does not exist", with("items", []Item{{Type: ItemDevice, ID: 999, Name: "Ghost"}})},
		{"probe that does not exist", with("items", []Item{{Type: ItemProbe, ID: 999, Name: "Ghost"}})},
		{"device id that is a probe id", with("items", []Item{{Type: ItemDevice, ID: 8, Name: "Mixed up"}})},
		{"too many items", with("items", func() []Item {
			many := make([]Item, MaxItems+1)
			for i := range many {
				many[i] = Item{Type: ItemHeading, Name: "h"}
			}
			return many
		}())},
		{"unknown field", with("owner", "me")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := env.Do(auth.RoleOperator, http.MethodPost, "/api/v1/status-pages", tc.body)
			if rec.Status != http.StatusBadRequest || rec.ErrorCode() != "bad_request" {
				t.Fatalf("POST = %d %q, want 400 bad_request; body %s", rec.Status, rec.ErrorCode(), rec.Body)
			}
		})
	}

	// The same rules hold on update.
	p := createPage(t, env, pageInput("main"))
	inv.n = 0
	for _, domain := range []string{"hub.test", "panel.example.test", "192.168.1.20"} {
		in := pageInput("main")
		in["domain"] = domain
		if rec := env.Do(auth.RoleOperator, http.MethodPut, fmt.Sprintf("/api/v1/status-pages/%d", p.ID), in); rec.Status != http.StatusBadRequest {
			t.Errorf("PUT domain %q = %d, want 400; body %s", domain, rec.Status, rec.Body)
		}
	}
	if inv.n != 0 {
		t.Fatalf("Invalidate called %d times after rejected requests", inv.n)
	}
}

// TestStatusPageWithoutPublicURL: with no public_url configured only the
// request host is refused.
func TestStatusPageWithoutPublicURL(t *testing.T) {
	env := newEnv(t)
	RegisterRoutes(env.Server, env.Store, env.Clock, nil, "")
	in := map[string]any{"slug": "main", "title": "Main", "domain": "panel.example.test"}
	if rec := env.Do(auth.RoleOperator, http.MethodPost, "/api/v1/status-pages", in); rec.Status != http.StatusCreated {
		t.Fatalf("POST = %d, want 201; body %s", rec.Status, rec.Body)
	}
	in = map[string]any{"slug": "other", "title": "Other", "domain": "hub.test"}
	if rec := env.Do(auth.RoleOperator, http.MethodPost, "/api/v1/status-pages", in); rec.Status != http.StatusBadRequest {
		t.Fatalf("POST request host = %d, want 400", rec.Status)
	}
}

// TestStatusPageCleansText: D2 on the public surface (A11-1). What is
// stored, and later published, carries no bidi or control characters;
// the description and incident bodies keep their line breaks.
func TestStatusPageCleansText(t *testing.T) {
	env, _ := manageEnv(t)
	p := createPage(t, env, map[string]any{
		"slug": "main", "title": "T\u202Egnp.exe", "description": "line1\r\nline2\u0007",
		"items": []Item{{Type: ItemHeading, Name: "Co\u2066re\u2069"}, {Type: ItemDevice, ID: 5, Name: "x\u202Ey\t"}},
	})
	if p.Title != "Tgnp.exe" || p.Description != "line1\nline2" || p.Items[0].Name != "Core" || p.Items[1].Name != "xy" {
		t.Fatalf("created: %+v", p)
	}
	stored, err := env.Store.GetStatusPage(context.Background(), p.ID)
	if err != nil {
		t.Fatalf("GetStatusPage: %v", err)
	}
	if stored.Title != "Tgnp.exe" || strings.ContainsAny(stored.Items, "\u202E\u2066\u2069\t") {
		t.Fatalf("stored: %+v", stored)
	}

	rec := env.Do(auth.RoleOperator, http.MethodPost, fmt.Sprintf("/api/v1/status-pages/%d/incidents", p.ID),
		map[string]any{"title": "Out\u202Eage", "status": "investigating", "body": "a\r\nb\u202E\x1b"})
	if in := decode[incidentBody](t, rec); rec.Status != http.StatusCreated || in.Title != "Outage" || in.Body != "a\nb" {
		t.Fatalf("incident: %d %s", rec.Status, rec.Body)
	}
}

// TestStatusPageHubProbeItem: a hub-run probe (no device) is a valid item
// (A11-3); the public view is covered in view_test.go.
func TestStatusPageHubProbeItem(t *testing.T) {
	env, _ := manageEnv(t)
	p := createPage(t, env, map[string]any{"slug": "main", "title": "Main",
		"items": []Item{{Type: ItemProbe, ID: 9, Name: "Checkout"}}})
	if len(p.Items) != 1 || p.Items[0] != (Item{Type: ItemProbe, ID: 9, Name: "Checkout"}) {
		t.Fatalf("items: %+v", p.Items)
	}
}

func TestStatusPageConflictsAndMissing(t *testing.T) {
	env, _ := manageEnv(t)
	a := pageInput("a")
	a["domain"] = "a.example.test"
	createPage(t, env, a)
	b := createPage(t, env, pageInput("b"))

	if rec := env.Do(auth.RoleOperator, http.MethodPost, "/api/v1/status-pages", pageInput("a")); rec.Status != http.StatusConflict {
		t.Fatalf("duplicate slug = %d, want 409", rec.Status)
	}
	dup := pageInput("c")
	dup["domain"] = "a.example.test"
	if rec := env.Do(auth.RoleOperator, http.MethodPost, "/api/v1/status-pages", dup); rec.Status != http.StatusConflict {
		t.Fatalf("duplicate domain = %d, want 409", rec.Status)
	}
	if rec := env.Do(auth.RoleOperator, http.MethodPut, fmt.Sprintf("/api/v1/status-pages/%d", b.ID), pageInput("a")); rec.Status != http.StatusConflict {
		t.Fatalf("update to a taken slug = %d, want 409", rec.Status)
	}
	if rec := env.Do(auth.RoleOperator, http.MethodPut, "/api/v1/status-pages/999", pageInput("z")); rec.Status != http.StatusNotFound {
		t.Fatalf("update missing page = %d, want 404", rec.Status)
	}
	if rec := env.Do(auth.RoleOperator, http.MethodPut, "/api/v1/status-pages/abc", pageInput("z")); rec.Status != http.StatusNotFound {
		t.Fatalf("update malformed id = %d, want 404", rec.Status)
	}
}

func TestStatusIncidents(t *testing.T) {
	env, inv := manageEnv(t)
	p := createPage(t, env, pageInput("main"))
	base := fmt.Sprintf("/api/v1/status-pages/%d/incidents", p.ID)
	inv.n = 0

	var ids []int64
	for _, title := range []string{"first", "second", "third"} {
		rec := env.Do(auth.RoleOperator, http.MethodPost, base, map[string]any{"title": title, "status": "investigating", "body": "We are looking into it."})
		if rec.Status != http.StatusCreated {
			t.Fatalf("create incident: %d %s", rec.Status, rec.Body)
		}
		in := decode[incidentBody](t, rec)
		if in.PageID != p.ID || in.Title != title || in.Status != "investigating" || in.CreatedAt != nowMS(env) {
			t.Fatalf("created incident: %+v", in)
		}
		ids = append(ids, in.ID)
	}

	rec := env.Do(auth.RoleOperator, http.MethodGet, base+"?limit=2", nil)
	first := decode[incidentListBody](t, rec)
	if rec.Status != http.StatusOK || len(first.Items) != 2 || first.Items[0].Title != "third" || first.NextCursor == nil || *first.NextCursor == "" {
		t.Fatalf("first page: %d %s", rec.Status, rec.Body)
	}
	rec = env.Do(auth.RoleOperator, http.MethodGet, base+"?limit=2&cursor="+*first.NextCursor, nil)
	second := decode[incidentListBody](t, rec)
	if len(second.Items) != 1 || second.Items[0].Title != "first" || second.NextCursor != nil ||
		!strings.Contains(string(rec.Body), `"next_cursor":null`) {
		t.Fatalf("second page: %s", rec.Body)
	}

	env.Clock.Advance(time.Minute)
	one := fmt.Sprintf("/api/v1/status-incidents/%d", ids[0])
	rec = env.Do(auth.RoleOperator, http.MethodPut, one, map[string]any{"title": "first", "status": "resolved", "body": "Fixed."})
	if rec.Status != http.StatusOK {
		t.Fatalf("update incident: %d %s", rec.Status, rec.Body)
	}
	if in := decode[incidentBody](t, rec); in.Status != "resolved" || in.Body != "Fixed." || in.UpdatedAt != nowMS(env) || in.CreatedAt == in.UpdatedAt {
		t.Fatalf("updated incident: %+v", in)
	}

	if rec = env.Do(auth.RoleOperator, http.MethodDelete, one, nil); rec.Status != http.StatusNoContent {
		t.Fatalf("delete incident: %d", rec.Status)
	}
	if rec = env.Do(auth.RoleOperator, http.MethodDelete, one, nil); rec.Status != http.StatusNotFound {
		t.Fatalf("second delete: %d", rec.Status)
	}
	if inv.n != 5 {
		t.Fatalf("Invalidate called %d times, want 5 (3 creates, update, delete)", inv.n)
	}

	bad := []struct {
		name, method, path string
		body               any
		want               int
	}{
		{"unknown status", http.MethodPost, base, map[string]any{"title": "x", "status": "closed"}, http.StatusBadRequest},
		{"blank title", http.MethodPost, base, map[string]any{"title": " ", "status": "resolved"}, http.StatusBadRequest},
		{"body too long", http.MethodPost, base, map[string]any{"title": "x", "status": "resolved", "body": strings.Repeat("b", 10001)}, http.StatusBadRequest},
		{"incident on a missing page", http.MethodPost, "/api/v1/status-pages/999/incidents", map[string]any{"title": "x", "status": "resolved"}, http.StatusNotFound},
		{"list on a missing page", http.MethodGet, "/api/v1/status-pages/999/incidents", nil, http.StatusNotFound},
		{"limit 0", http.MethodGet, base + "?limit=0", nil, http.StatusBadRequest},
		{"limit 201", http.MethodGet, base + "?limit=201", nil, http.StatusBadRequest},
		{"bad cursor", http.MethodGet, base + "?cursor=abc", nil, http.StatusBadRequest},
		{"update a missing incident", http.MethodPut, "/api/v1/status-incidents/999", map[string]any{"title": "x", "status": "resolved"}, http.StatusNotFound},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			if rec := env.Do(auth.RoleOperator, tc.method, tc.path, tc.body); rec.Status != tc.want {
				t.Fatalf("status = %d, want %d; body %s", rec.Status, tc.want, rec.Body)
			}
		})
	}
	if inv.n != 5 {
		t.Fatalf("Invalidate called %d times after rejected requests, want still 5", inv.n)
	}
}

func TestStatusManagementRoles(t *testing.T) {
	env, _ := manageEnv(t)
	p := createPage(t, env, pageInput("main"))
	rec := env.Do(auth.RoleOperator, http.MethodPost, fmt.Sprintf("/api/v1/status-pages/%d/incidents", p.ID), map[string]any{"title": "x", "status": "resolved"})
	in := decode[incidentBody](t, rec)

	pagePath := fmt.Sprintf("/api/v1/status-pages/%d", p.ID)
	incPath := fmt.Sprintf("/api/v1/status-incidents/%d", in.ID)
	calls := []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/api/v1/status-pages", nil},
		{http.MethodPost, "/api/v1/status-pages", pageInput("other")},
		{http.MethodPut, pagePath, pageInput("main")},
		{http.MethodGet, pagePath + "/incidents", nil},
		{http.MethodPost, pagePath + "/incidents", map[string]any{"title": "x", "status": "resolved"}},
		{http.MethodPut, incPath, map[string]any{"title": "x", "status": "resolved"}},
		{http.MethodDelete, incPath, nil},
		{http.MethodDelete, pagePath, nil},
	}
	for _, c := range calls {
		if rec := env.Do(auth.RoleViewer, c.method, c.path, c.body); rec.Status != http.StatusForbidden {
			t.Errorf("viewer %s %s = %d, want 403", c.method, c.path, rec.Status)
		}
		if rec := env.Do(hubtest.Anonymous, c.method, c.path, c.body); rec.Status != http.StatusUnauthorized {
			t.Errorf("anonymous %s %s = %d, want 401", c.method, c.path, rec.Status)
		}
		// A read-scope token (of the admin) may read but never write.
		rec := env.Do(hubtest.ReadOnly, c.method, c.path, c.body)
		if c.method == http.MethodGet {
			if rec.Status != http.StatusOK {
				t.Errorf("read-only %s %s = %d, want 200", c.method, c.path, rec.Status)
			}
		} else if rec.Status != http.StatusForbidden || rec.ErrorCode() != "read_only_token" {
			t.Errorf("read-only %s %s = %d %q, want 403 read_only_token", c.method, c.path, rec.Status, rec.ErrorCode())
		}
	}
	// Admins inherit operator rights.
	if rec := env.Do(auth.RoleAdmin, http.MethodGet, "/api/v1/status-pages", nil); rec.Status != http.StatusOK {
		t.Errorf("admin list = %d, want 200", rec.Status)
	}
	// Nothing changed through the refused calls.
	if rec := env.Do(auth.RoleOperator, http.MethodGet, pagePath+"/incidents", nil); len(decode[incidentListBody](t, rec).Items) != 1 {
		t.Errorf("incidents after refused calls: %s", rec.Body)
	}
}

// TestStatusManagementAudit: every successful write leaves exactly one
// audit entry with a bare id as its target; rejected writes leave none.
func TestStatusManagementAudit(t *testing.T) {
	env, _ := manageEnv(t)
	p := createPage(t, env, pageInput("main"))
	pagePath := fmt.Sprintf("/api/v1/status-pages/%d", p.ID)
	env.Do(auth.RoleOperator, http.MethodPut, pagePath, pageInput("main"))
	rec := env.Do(auth.RoleOperator, http.MethodPost, pagePath+"/incidents", map[string]any{"title": "x", "status": "resolved"})
	in := decode[incidentBody](t, rec)
	incPath := fmt.Sprintf("/api/v1/status-incidents/%d", in.ID)
	env.Do(auth.RoleOperator, http.MethodPut, incPath, map[string]any{"title": "y", "status": "resolved"})
	env.Do(auth.RoleOperator, http.MethodDelete, incPath, nil)
	env.Do(auth.RoleOperator, http.MethodPost, "/api/v1/status-pages", pageInput("main")) // 409: no entry
	env.Do(auth.RoleOperator, http.MethodDelete, pagePath, nil)

	entries, err := env.Store.ListAudit(context.Background(), 0, 100)
	if err != nil {
		t.Fatalf("ListAudit: %v", err)
	}
	var got []string
	for _, e := range entries {
		if strings.HasPrefix(e.Action, "status_") {
			got = append(got, fmt.Sprintf("%s %s %s", e.Action, e.Target, e.Username))
		}
	}
	pid, iid := fmt.Sprint(p.ID), fmt.Sprint(in.ID)
	want := []string{
		"status_page.delete " + pid + " operator",
		"status_incident.delete " + iid + " operator",
		"status_incident.update " + iid + " operator",
		"status_incident.create " + iid + " operator",
		"status_page.update " + pid + " operator",
		"status_page.create " + pid + " operator",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("audit entries = %q, want %q (newest first)", got, want)
	}
}

func TestStatusPageLimit(t *testing.T) {
	env, _ := manageEnv(t)
	for i := 0; i < MaxPages; i++ {
		createPage(t, env, map[string]any{"slug": fmt.Sprintf("p%d", i), "title": "P"})
	}
	if rec := env.Do(auth.RoleOperator, http.MethodPost, "/api/v1/status-pages", map[string]any{"slug": "one-too-many", "title": "P"}); rec.Status != http.StatusConflict {
		t.Fatalf("51st page = %d, want 409", rec.Status)
	}
}

// writeRaceEnv is manageEnv with a hook that runs between the route's
// validation and its store write.
func writeRaceEnv(t *testing.T, hook func(env *hubtest.Env)) *hubtest.Env {
	t.Helper()
	env := newEnv(t)
	execSQL(t, env, `INSERT INTO devices(id, name, token_hash, created_at) VALUES (5, 'internal-device', 'h5', 1)`)
	m := newManager(env.Server, env.Store, env.Clock, nil, testPublicURL)
	m.beforeWrite = func() { hook(env) }
	m.register()
	return env
}

// TestStatusPageItemDeletedBeforeWrite: a device deleted after the
// request was validated (its prune already committed, D19) must not end
// up on the page, where a new device reusing the id would appear.
func TestStatusPageItemDeletedBeforeWrite(t *testing.T) {
	deleted := false
	env := writeRaceEnv(t, func(env *hubtest.Env) {
		if !deleted {
			deleted = true
			if err := env.Store.DeleteDevice(context.Background(), 5); err != nil {
				t.Errorf("DeleteDevice: %v", err)
			}
		}
	})
	body := map[string]any{"slug": "main", "title": "Main", "items": []Item{{Type: ItemDevice, ID: 5, Name: "Public API"}}}
	rec := env.Do(auth.RoleOperator, http.MethodPost, "/api/v1/status-pages", body)
	if rec.Status != http.StatusBadRequest || rec.ErrorCode() != "bad_request" || !strings.Contains(string(rec.Body), "items[0]") {
		t.Fatalf("create = %d %s, want 400 naming items[0]", rec.Status, rec.Body)
	}

	execSQL(t, env, `INSERT INTO devices(id, name, token_hash, created_at) VALUES (5, 'internal-device', 'h5', 1)`)
	p := createPage(t, env, map[string]any{"slug": "main", "title": "Main"})
	deleted = false
	rec = env.Do(auth.RoleOperator, http.MethodPut, fmt.Sprintf("/api/v1/status-pages/%d", p.ID), body)
	if rec.Status != http.StatusBadRequest || !strings.Contains(string(rec.Body), "items[0]") {
		t.Fatalf("update = %d %s, want 400 naming items[0]", rec.Status, rec.Body)
	}
	stored, err := env.Store.GetStatusPage(context.Background(), p.ID)
	if err != nil || stored.Items != "[]" {
		t.Fatalf("stored page: %+v, %v", stored, err)
	}
}

// TestStatusPageLimitRace: a page created by someone else between the
// route's checks and its write still counts against MaxPages.
func TestStatusPageLimitRace(t *testing.T) {
	armed := false
	env := writeRaceEnv(t, func(env *hubtest.Env) {
		if !armed {
			return
		}
		armed = false
		if _, err := env.Store.CreateStatusPage(context.Background(),
			&store.StatusPage{Slug: "concurrent", Title: "C", Items: "[]", Theme: "auto"}, nowMS(env)); err != nil {
			t.Errorf("concurrent create: %v", err)
		}
	})
	for i := 0; i < MaxPages-1; i++ {
		createPage(t, env, map[string]any{"slug": fmt.Sprintf("p%d", i), "title": "P"})
	}
	armed = true // the hook takes the last free slot after the route's checks
	rec := env.Do(auth.RoleOperator, http.MethodPost, "/api/v1/status-pages", map[string]any{"slug": "last", "title": "P"})
	if rec.Status != http.StatusConflict || rec.ErrorCode() != "limit_reached" {
		t.Fatalf("create = %d %s, want 409 limit_reached", rec.Status, rec.Body)
	}
	if n, _ := env.Store.CountStatusPages(context.Background()); n != MaxPages {
		t.Fatalf("pages = %d, want %d", n, MaxPages)
	}
}

// TestStatusPageConcurrentCreatesKeepTheCap: concurrent POSTs never
// leave more than MaxPages pages.
func TestStatusPageConcurrentCreatesKeepTheCap(t *testing.T) {
	env, _ := manageEnv(t)
	for i := 0; i < MaxPages-5; i++ {
		createPage(t, env, map[string]any{"slug": fmt.Sprintf("p%d", i), "title": "P"})
	}
	const workers = 20
	statuses := make([]int, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses[i] = env.Do(auth.RoleOperator, http.MethodPost, "/api/v1/status-pages",
				map[string]any{"slug": fmt.Sprintf("c%d", i), "title": "C"}).Status
		}()
	}
	wg.Wait()
	created := 0
	for _, s := range statuses {
		if s == http.StatusCreated {
			created++
		} else if s != http.StatusConflict {
			t.Errorf("status %d", s)
		}
	}
	if n, _ := env.Store.CountStatusPages(context.Background()); created != 5 || n != MaxPages {
		t.Fatalf("created %d, pages %d; want 5, %d", created, n, MaxPages)
	}
}
