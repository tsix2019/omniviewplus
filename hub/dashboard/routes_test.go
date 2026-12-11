package dashboard_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/dashboard"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

const validLayout = `{"cols":12,"widgets":[{"id":"w1","x":0,"y":0,"w":6,"h":4,"type":"chart","title":"CPU",` +
	`"options":{"devices":[1,2],"metric":"cpu.usage","label":"","range":"24h","stat":"avg"}}]}`

type dash struct {
	ID        int64           `json:"id"`
	Name      string          `json:"name"`
	OwnerID   int64           `json:"owner_id"`
	OwnerName string          `json:"owner_name"`
	Shared    bool            `json:"shared"`
	CanEdit   bool            `json:"can_edit"`
	Layout    json.RawMessage `json:"layout"`
	CreatedAt int64           `json:"created_at"`
	UpdatedAt int64           `json:"updated_at"`
}

type dashList struct {
	Items      []dash  `json:"items"`
	NextCursor *string `json:"next_cursor"` // always null: not paginated
}

func input(name string, shared bool, layout string) map[string]any {
	return map[string]any{"name": name, "shared": shared, "layout": json.RawMessage(layout)}
}

// sameJSON compares two JSON documents ignoring whitespace.
func sameJSON(t *testing.T, got json.RawMessage, want string) bool {
	t.Helper()
	var a, b any
	if err := json.Unmarshal(got, &a); err != nil {
		t.Fatalf("got is not JSON: %v", err)
	}
	if err := json.Unmarshal([]byte(want), &b); err != nil {
		t.Fatalf("want is not JSON: %v", err)
	}
	return reflect.DeepEqual(a, b)
}

// The tests create dashboards as the viewer. other is a signed-in user who
// is neither the owner nor an admin.
const (
	owner = auth.RoleViewer
	other = auth.RoleOperator
)

// decode JSON-decodes the response body into T or fails the test.
func decode[T any](t *testing.T, r *hubtest.Response) T {
	t.Helper()
	var v T
	r.JSON(&v)
	return v
}

func nowMS(env *hubtest.Env) int64 { return env.Clock.Now().UnixMilli() }

// setup returns an environment with the dashboard routes registered.
func setup(t *testing.T) *hubtest.Env {
	t.Helper()
	env := hubtest.New(t)
	dashboard.RegisterRoutes(env.Server, env.Store, env.Clock)
	return env
}

func create(t *testing.T, env *hubtest.Env, role auth.Role, name string, shared bool) dash {
	t.Helper()
	rec := env.Do(role, http.MethodPost, "/api/v1/dashboards", input(name, shared, validLayout))
	if rec.Status != http.StatusCreated {
		t.Fatalf("create %s: status %d, body %s", name, rec.Status, rec.Body)
	}
	return decode[dash](t, rec)
}

func path(id int64) string { return fmt.Sprintf("/api/v1/dashboards/%d", id) }

func TestDashboardLifecycle(t *testing.T) {
	env := setup(t)

	d := create(t, env, owner, "  Main  ", false)
	if d.Name != "Main" || d.OwnerID != env.UserID(owner) || d.OwnerName != "viewer" || d.Shared || !d.CanEdit ||
		!sameJSON(t, d.Layout, validLayout) || d.CreatedAt != nowMS(env) || d.UpdatedAt != nowMS(env) {
		t.Fatalf("created: %+v", d)
	}

	rec := env.Do(owner, http.MethodGet, path(d.ID), nil)
	if rec.Status != http.StatusOK || decode[dash](t, rec).Name != "Main" {
		t.Fatalf("get: %d %s", rec.Status, rec.Body)
	}
	rec = env.Do(owner, http.MethodGet, "/api/v1/dashboards", nil)
	if list := decode[dashList](t, rec); rec.Status != http.StatusOK || len(list.Items) != 1 || list.Items[0].ID != d.ID ||
		list.NextCursor != nil || !strings.Contains(string(rec.Body), `"next_cursor":null`) {
		t.Fatalf("list: %d %s", rec.Status, rec.Body)
	}

	rec = env.Do(owner, http.MethodPut, path(d.ID), input("Renamed", true, `{"cols":6,"widgets":[]}`))
	if rec.Status != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Status, rec.Body)
	}
	if u := decode[dash](t, rec); u.Name != "Renamed" || !u.Shared || !sameJSON(t, u.Layout, `{"cols":6,"widgets":[]}`) {
		t.Fatalf("updated: %+v", u)
	}

	if rec = env.Do(owner, http.MethodDelete, path(d.ID), nil); rec.Status != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Status, rec.Body)
	}
	if rec = env.Do(owner, http.MethodGet, path(d.ID), nil); rec.Status != http.StatusNotFound {
		t.Fatalf("get after delete: %d", rec.Status)
	}
}

func TestDashboardPrivateIsHiddenFromOthers(t *testing.T) {
	env := setup(t)
	d := create(t, env, owner, "Private", false)

	// A higher role does not help: only the owner and admins see it.
	if rec := env.Do(other, http.MethodGet, path(d.ID), nil); rec.Status != http.StatusNotFound {
		t.Errorf("other GET = %d, want 404", rec.Status)
	}
	if rec := env.Do(other, http.MethodPut, path(d.ID), input("x", false, validLayout)); rec.Status != http.StatusNotFound {
		t.Errorf("other PUT = %d, want 404", rec.Status)
	}
	if rec := env.Do(other, http.MethodDelete, path(d.ID), nil); rec.Status != http.StatusNotFound {
		t.Errorf("other DELETE = %d, want 404", rec.Status)
	}
	if list := decode[dashList](t, env.Do(other, http.MethodGet, "/api/v1/dashboards", nil)); len(list.Items) != 0 {
		t.Errorf("other lists %d dashboards, want 0", len(list.Items))
	}

	// Admins see and may change every dashboard.
	rec := env.Do(auth.RoleAdmin, http.MethodGet, path(d.ID), nil)
	if rec.Status != http.StatusOK || !decode[dash](t, rec).CanEdit {
		t.Fatalf("admin GET: %d %s", rec.Status, rec.Body)
	}
	rec = env.Do(auth.RoleAdmin, http.MethodGet, "/api/v1/dashboards", nil)
	if list := decode[dashList](t, rec); len(list.Items) != 1 {
		t.Fatalf("admin lists %d dashboards, want 1", len(list.Items))
	}
}

func TestDashboardSharedIsReadOnlyForOthers(t *testing.T) {
	env := setup(t)
	d := create(t, env, owner, "Shared", true)

	rec := env.Do(other, http.MethodGet, path(d.ID), nil)
	if rec.Status != http.StatusOK {
		t.Fatalf("other GET: %d %s", rec.Status, rec.Body)
	}
	if got := decode[dash](t, rec); got.CanEdit || got.OwnerName != "viewer" {
		t.Fatalf("other sees: %+v", got)
	}
	rec = env.Do(other, http.MethodGet, "/api/v1/dashboards", nil)
	if list := decode[dashList](t, rec); len(list.Items) != 1 || list.Items[0].CanEdit {
		t.Fatalf("other list: %s", rec.Body)
	}
	if rec = env.Do(other, http.MethodPut, path(d.ID), input("Hijacked", true, validLayout)); rec.Status != http.StatusForbidden {
		t.Fatalf("other PUT = %d, want 403", rec.Status)
	}
	if rec = env.Do(other, http.MethodDelete, path(d.ID), nil); rec.Status != http.StatusForbidden {
		t.Fatalf("other DELETE = %d, want 403", rec.Status)
	}

	// An admin edit keeps the original owner.
	rec = env.Do(auth.RoleAdmin, http.MethodPut, path(d.ID), input("Fixed by admin", true, validLayout))
	if rec.Status != http.StatusOK {
		t.Fatalf("admin PUT: %d %s", rec.Status, rec.Body)
	}
	if got := decode[dash](t, rec); got.Name != "Fixed by admin" || got.OwnerID != env.UserID(owner) {
		t.Fatalf("after admin edit: %+v", got)
	}
}

func TestDashboardValidation(t *testing.T) {
	env := setup(t)
	d := create(t, env, owner, "Main", false)

	cases := []struct {
		name string
		body any
	}{
		{"empty name", input("   ", false, validLayout)},
		{"name too long", input(strings.Repeat("n", 81), false, validLayout)},
		{"widget wider than the grid", input("x", false, `{"cols":12,"widgets":[{"id":"a","x":8,"y":0,"w":6,"h":1,"type":"text","title":"","options":{"text":""}}]}`)},
		{"unknown widget type", input("x", false, `{"cols":12,"widgets":[{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"iframe","title":"","options":{}}]}`)},
		{"missing layout", map[string]any{"name": "x", "shared": false}},
		{"unknown field", map[string]any{"name": "x", "shared": false, "layout": json.RawMessage(validLayout), "owner_id": 1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if rec := env.Do(owner, http.MethodPost, "/api/v1/dashboards", tc.body); rec.Status != http.StatusBadRequest {
				t.Errorf("POST = %d, want 400; body %s", rec.Status, rec.Body)
			}
			if rec := env.Do(owner, http.MethodPut, path(d.ID), tc.body); rec.Status != http.StatusBadRequest {
				t.Errorf("PUT = %d, want 400; body %s", rec.Status, rec.Body)
			}
		})
	}
}

func TestDashboardUnknownID(t *testing.T) {
	env := setup(t)
	for _, p := range []string{"/api/v1/dashboards/999", "/api/v1/dashboards/abc"} {
		if rec := env.DoRaw(auth.RoleAdmin, http.MethodGet, p, nil); rec.Status != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", p, rec.Status)
		}
	}
}

// TestDashboardStrictPathID checks that only the canonical decimal form of
// a positive id names a dashboard, like hub/api's pathID; every other
// spelling is 404.
func TestDashboardStrictPathID(t *testing.T) {
	env := setup(t)
	d := create(t, env, owner, "Main", true)
	if d.ID != 1 {
		t.Fatalf("id = %d, want 1", d.ID)
	}
	if rec := env.Do(owner, http.MethodGet, "/api/v1/dashboards/1", nil); rec.Status != http.StatusOK {
		t.Fatalf("GET /1 = %d", rec.Status)
	}
	for _, id := range []string{"+1", "01", "001", "0", "-1", "1.0", "1e0", "0x1", "9223372036854775808"} {
		for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
			var body any
			if method == http.MethodPut {
				body = input("x", false, validLayout)
			}
			if rec := env.DoRaw(owner, method, "/api/v1/dashboards/"+id, body); rec.Status != http.StatusNotFound {
				t.Errorf("%s /api/v1/dashboards/%s = %d, want 404", method, id, rec.Status)
			}
		}
	}
	if rec := env.Do(owner, http.MethodGet, "/api/v1/dashboards/1", nil); rec.Status != http.StatusOK || decode[dash](t, rec).Name != "Main" {
		t.Fatalf("dashboard changed through a non-canonical id: %d %s", rec.Status, rec.Body)
	}
}

// TestDashboardAdminDeletesOthers checks that an admin may delete another
// user's private dashboard, and that the entry is audited as the admin.
func TestDashboardAdminDeletesOthers(t *testing.T) {
	env := setup(t)
	d := create(t, env, owner, "Private", false)
	if rec := env.Do(auth.RoleAdmin, http.MethodDelete, path(d.ID), nil); rec.Status != http.StatusNoContent {
		t.Fatalf("admin DELETE = %d %s", rec.Status, rec.Body)
	}
	if rec := env.Do(owner, http.MethodGet, path(d.ID), nil); rec.Status != http.StatusNotFound {
		t.Fatalf("owner GET after admin delete = %d, want 404", rec.Status)
	}
	entries, err := env.Store.ListAudit(context.Background(), 0, 1)
	if err != nil || len(entries) != 1 || entries[0].Action != "dashboard.delete" || entries[0].Username != "admin" ||
		entries[0].Target != fmt.Sprint(d.ID) {
		t.Fatalf("last audit entry: %+v, %v", entries, err)
	}
}

func TestDashboardRequiresLogin(t *testing.T) {
	env := setup(t)
	d := create(t, env, owner, "Main", true)
	calls := []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/api/v1/dashboards", nil},
		{http.MethodPost, "/api/v1/dashboards", input("x", false, validLayout)},
		{http.MethodGet, path(d.ID), nil},
		{http.MethodPut, path(d.ID), input("x", false, validLayout)},
		{http.MethodDelete, path(d.ID), nil},
	}
	for _, c := range calls {
		if rec := env.Do(hubtest.Anonymous, c.method, c.path, c.body); rec.Status != http.StatusUnauthorized {
			t.Errorf("anonymous %s %s = %d, want 401", c.method, c.path, rec.Status)
		}
	}
}

func TestDashboardLimitPerOwner(t *testing.T) {
	env := setup(t)
	for i := 0; i < dashboard.MaxPerOwner; i++ {
		create(t, env, owner, fmt.Sprintf("d%d", i), false)
	}
	if rec := env.Do(owner, http.MethodPost, "/api/v1/dashboards", input("one too many", false, validLayout)); rec.Status != http.StatusConflict {
		t.Fatalf("51st dashboard = %d, want 409", rec.Status)
	}
	// The limit is per owner.
	create(t, env, other, "mine", false)
}

// TestDashboardLimitUnderConcurrentCreates fires concurrent creates by one
// owner: no interleaving may push the owner past MaxPerOwner.
func TestDashboardLimitUnderConcurrentCreates(t *testing.T) {
	env := setup(t)
	for i := 0; i < dashboard.MaxPerOwner-5; i++ {
		create(t, env, owner, fmt.Sprintf("d%d", i), false)
	}
	const tries = 40
	var wg sync.WaitGroup
	statuses := make(chan int, tries)
	for i := range tries {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses <- env.Do(owner, http.MethodPost, "/api/v1/dashboards", input(fmt.Sprintf("c%d", i), false, validLayout)).Status
		}()
	}
	wg.Wait()
	close(statuses)
	created := 0
	for st := range statuses {
		switch st {
		case http.StatusCreated:
			created++
		case http.StatusConflict:
		default:
			t.Errorf("concurrent create = %d, want 201 or 409", st)
		}
	}
	n, err := env.Store.CountDashboardsByOwner(context.Background(), env.UserID(owner))
	if err != nil || n != dashboard.MaxPerOwner || created != 5 {
		t.Fatalf("owner has %d dashboards (%v) after %d concurrent creates succeeded; want %d and 5", n, err, created, dashboard.MaxPerOwner)
	}
}

// TestDashboardCleansName covers decision D2 for the dashboard name, which
// every user sees once the dashboard is shared.
func TestDashboardCleansName(t *testing.T) {
	env := setup(t)
	d := create(t, env, owner, " Ops\u202egnp.exe\u0007 ", true)
	if d.Name != "Opsgnp.exe" {
		t.Fatalf("name = %q", d.Name)
	}
	rec := env.Do(owner, http.MethodPut, path(d.ID), input("\u2066Main\t", true, validLayout))
	if got := decode[dash](t, rec); rec.Status != http.StatusOK || got.Name != "Main" {
		t.Fatalf("update: %d %s", rec.Status, rec.Body)
	}
	// A name made only of characters that are removed is empty.
	if rec := env.Do(owner, http.MethodPost, "/api/v1/dashboards", input("\u202e\u0007 ", false, validLayout)); rec.Status != http.StatusBadRequest {
		t.Fatalf("name of control characters = %d, want 400", rec.Status)
	}
}

// TestDashboardHiddenLooksMissing checks that a dashboard the caller may
// not see gets exactly the answer of an id that does not exist.
func TestDashboardHiddenLooksMissing(t *testing.T) {
	env := setup(t)
	d := create(t, env, owner, "Private", false)
	missing := path(d.ID + 1000)
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		var body any
		if method == http.MethodPut {
			body = input("x", false, validLayout)
		}
		hidden := env.Do(other, method, path(d.ID), body)
		absent := env.Do(other, method, missing, body)
		if hidden.Status != http.StatusNotFound || absent.Status != http.StatusNotFound || !bytes.Equal(hidden.Body, absent.Body) {
			t.Errorf("%s: hidden %d %s, absent %d %s", method, hidden.Status, hidden.Body, absent.Status, absent.Body)
		}
	}
	// An invalid body does not reveal the dashboard either: visibility is
	// checked before the body.
	if rec := env.Do(other, http.MethodPut, path(d.ID), input("", false, `{"cols":0}`)); rec.Status != http.StatusNotFound {
		t.Errorf("invalid PUT on a hidden dashboard = %d, want 404", rec.Status)
	}
}

// TestDashboardViewerCannotEditOthers covers the lowest role as the
// non-owner: a viewer may read an operator's shared dashboard but not
// change it, and may not see a private one.
func TestDashboardViewerCannotEditOthers(t *testing.T) {
	env := setup(t)
	shared := create(t, env, auth.RoleOperator, "Ops shared", true)
	private := create(t, env, auth.RoleOperator, "Ops private", false)

	rec := env.Do(auth.RoleViewer, http.MethodGet, path(shared.ID), nil)
	if rec.Status != http.StatusOK || decode[dash](t, rec).CanEdit {
		t.Fatalf("viewer GET shared: %d %s", rec.Status, rec.Body)
	}
	if rec := env.Do(auth.RoleViewer, http.MethodPut, path(shared.ID), input("x", false, validLayout)); rec.Status != http.StatusForbidden {
		t.Errorf("viewer PUT shared = %d, want 403", rec.Status)
	}
	if rec := env.Do(auth.RoleViewer, http.MethodDelete, path(shared.ID), nil); rec.Status != http.StatusForbidden {
		t.Errorf("viewer DELETE shared = %d, want 403", rec.Status)
	}
	if rec := env.Do(auth.RoleViewer, http.MethodGet, path(private.ID), nil); rec.Status != http.StatusNotFound {
		t.Errorf("viewer GET private = %d, want 404", rec.Status)
	}
	rec = env.Do(auth.RoleOperator, http.MethodGet, path(shared.ID), nil)
	if got := decode[dash](t, rec); got.Name != "Ops shared" || got.Shared != true {
		t.Fatalf("shared dashboard changed: %+v", got)
	}
}

// TestDashboardReadOnlyToken covers read-scope tokens (phase-1 token
// semantics): a read token keeps its user's role for reads, so the admin's
// read token sees every dashboard, but can_edit is always false and every
// write is refused before the handler runs.
func TestDashboardReadOnlyToken(t *testing.T) {
	env := setup(t)
	private := create(t, env, owner, "Viewer private", false)
	shared := create(t, env, owner, "Viewer shared", true)
	own := create(t, env, auth.RoleAdmin, "Admin own", false)

	rec := env.Do(hubtest.ReadOnly, http.MethodGet, "/api/v1/dashboards", nil)
	list := decode[dashList](t, rec)
	if rec.Status != http.StatusOK || len(list.Items) != 3 {
		t.Fatalf("read token list: %d %s", rec.Status, rec.Body)
	}
	for _, d := range list.Items {
		if d.CanEdit {
			t.Errorf("read token may edit %+v", d)
		}
	}
	for _, d := range []dash{private, shared, own} {
		rec := env.Do(hubtest.ReadOnly, http.MethodGet, path(d.ID), nil)
		if rec.Status != http.StatusOK || decode[dash](t, rec).CanEdit {
			t.Errorf("read token GET %s: %d %s", d.Name, rec.Status, rec.Body)
		}
	}

	calls := []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/api/v1/dashboards", input("x", false, validLayout)},
		{http.MethodPut, path(own.ID), input("x", false, validLayout)},
		{http.MethodPut, path(private.ID), input("x", false, validLayout)},
		{http.MethodDelete, path(own.ID), nil},
		{http.MethodDelete, path(private.ID), nil},
	}
	for _, c := range calls {
		rec := env.Do(hubtest.ReadOnly, c.method, c.path, c.body)
		if rec.Status != http.StatusForbidden || rec.ErrorCode() != "read_only_token" {
			t.Errorf("read token %s %s = %d %s, want 403 read_only_token", c.method, c.path, rec.Status, rec.Body)
		}
	}
}

// TestDashboardWritesAreAudited checks one audit entry per successful
// write, with the dashboard id as the target, and none for refused writes.
func TestDashboardWritesAreAudited(t *testing.T) {
	env := setup(t)
	d := create(t, env, owner, "Main", false)
	if rec := env.Do(owner, http.MethodPut, path(d.ID), input("Main 2", true, validLayout)); rec.Status != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Status, rec.Body)
	}
	if rec := env.Do(other, http.MethodPut, path(d.ID), input("Hijacked", true, validLayout)); rec.Status != http.StatusForbidden {
		t.Fatalf("other PUT = %d, want 403", rec.Status)
	}
	if rec := env.Do(other, http.MethodDelete, path(d.ID), nil); rec.Status != http.StatusForbidden {
		t.Fatalf("other DELETE = %d, want 403", rec.Status)
	}
	if rec := env.Do(owner, http.MethodDelete, path(d.ID), nil); rec.Status != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Status, rec.Body)
	}

	entries, err := env.Store.ListAudit(context.Background(), 0, 100)
	if err != nil {
		t.Fatalf("ListAudit: %v", err)
	}
	var got []string
	for _, e := range entries {
		if strings.HasPrefix(e.Action, "dashboard.") {
			got = append(got, fmt.Sprintf("%s %s %s", e.Action, e.Target, e.Username))
		}
	}
	target := fmt.Sprint(d.ID)
	want := []string{"dashboard.delete " + target + " viewer", "dashboard.update " + target + " viewer", "dashboard.create " + target + " viewer"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("audit entries = %q, want %q (newest first)", got, want)
	}
}
