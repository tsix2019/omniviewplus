package alert

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/stream"
)

// apiEnv is an engEnv running on the shared hub test harness: real store, real
// API server with authentication, and a real dispatcher behind the routes.
type apiEnv struct {
	*engEnv
	h *hubtest.Env
}

func newAPIEnv(t *testing.T) *apiEnv {
	t.Helper()
	h := hubtest.New(t)
	events, cancel := h.Bus.Subscribe([]string{stream.TopicAlerts})
	t.Cleanup(cancel)
	// Registered after the harness's own cleanups, so it runs before the store closes.
	disp := notify.NewDispatcher(h.Store, h.Secret, h.Clock)
	t.Cleanup(disp.Close)

	out := &fakeSender{}
	eng := NewEngine(h.Store, h.Ingest, disp, h.Bus, h.Clock, "")
	eng.n = out
	eng.RegisterRoutes(h.Server)
	return &apiEnv{
		engEnv: &engEnv{t: t, st: h.Store, clk: h.Clock, bus: h.Bus, eng: eng, out: out, events: events},
		h:      h,
	}
}

// call performs a request as the given role. The harness authenticates with
// the role's API token and checks the response against proto/openapi.yaml.
func (e *apiEnv) call(role auth.Role, method, path string, body any) *hubtest.Response {
	e.t.Helper()
	return e.h.Do(role, method, path, body)
}

// into checks the status and decodes the JSON body.
func into[T any](t *testing.T, rec *hubtest.Response, wantStatus int) T {
	t.Helper()
	if rec.Status != wantStatus {
		t.Fatalf("status %d, want %d; body: %s", rec.Status, wantStatus, rec.Body)
	}
	var v T
	if err := json.Unmarshal(rec.Body, &v); err != nil {
		t.Fatalf("decode body: %v; body: %s", err, rec.Body)
	}
	return v
}

func (e *apiEnv) auditCount(action string) int {
	e.t.Helper()
	var n int
	if err := e.st.Reader().QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action=?`, action).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

type roleCase struct {
	method, path string
	body         any
	min          auth.Role
}

func denied(status int) bool {
	return status == http.StatusUnauthorized || status == http.StatusForbidden
}

// checkRoles asserts 401 without credentials, 403 below the minimum role and
// anything but 401/403 at the minimum role and above. A read-only token (it
// belongs to the admin) may read everything and change nothing.
func (e *apiEnv) checkRoles(cases []roleCase) {
	e.t.Helper()
	for _, c := range cases {
		if rec := e.call(hubtest.Anonymous, c.method, c.path, c.body); rec.Status != http.StatusUnauthorized {
			e.t.Errorf("%s %s without credentials: status %d, want 401", c.method, c.path, rec.Status)
		}
		for _, role := range []auth.Role{auth.RoleViewer, auth.RoleOperator, auth.RoleAdmin} {
			rec := e.call(role, c.method, c.path, c.body)
			allowed := role.AtLeast(c.min)
			if !allowed && rec.Status != http.StatusForbidden {
				e.t.Errorf("%s %s as %s: status %d, want 403", c.method, c.path, role, rec.Status)
			}
			if allowed && denied(rec.Status) {
				e.t.Errorf("%s %s as %s: status %d, want the request to be let through", c.method, c.path, role, rec.Status)
			}
		}
		rec := e.call(hubtest.ReadOnly, c.method, c.path, c.body)
		if c.method == http.MethodGet && denied(rec.Status) {
			e.t.Errorf("%s %s with a read-only token: status %d, want the request to be let through", c.method, c.path, rec.Status)
		}
		if c.method != http.MethodGet && rec.Status != http.StatusForbidden {
			e.t.Errorf("%s %s with a read-only token: status %d, want 403", c.method, c.path, rec.Status)
		}
	}
}
