package mobile

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

func isMobileRoute(pattern string) bool {
	_, path, _ := strings.Cut(pattern, " ")
	return strings.HasPrefix(path, "/api/v1/mobile/") || strings.HasPrefix(path, "/api/v1/me/mobile-devices") ||
		strings.HasPrefix(path, "/api/v1/users/{id}/mobile-devices")
}

// Every phone route is described, and the code and the description agree on
// who may call it (public vs x-min-role).
func TestMobileRoutesMatchOpenAPI(t *testing.T) {
	e := newTestEnv(t)
	doc, err := openapi3.NewLoader().LoadFromFile(hubtest.SpecPath())
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range e.Server.Routes() {
		if !isMobileRoute(r.Pattern) {
			continue
		}
		n++
		method, path, _ := strings.Cut(r.Pattern, " ")
		item := doc.Paths.Value(path)
		if item == nil || item.GetOperation(method) == nil {
			t.Errorf("%s is not described in proto/openapi.yaml", r.Pattern)
			continue
		}
		op := item.GetOperation(method)
		public := op.Security != nil && len(*op.Security) == 0
		role, _ := op.Extensions["x-min-role"].(string)
		if public != r.Public || (!public && role != string(r.Min)) {
			t.Errorf("%s: code says public=%v min=%q, openapi.yaml says public=%v x-min-role=%q", r.Pattern, r.Public, r.Min, public, role)
		}
	}
	if n != 10 {
		t.Fatalf("%d phone routes registered; want 10", n)
	}
	// And the other way round: every phone path in openapi.yaml is served.
	served := map[string]bool{}
	for _, r := range e.Server.Routes() {
		served[r.Pattern] = true
	}
	for path, item := range doc.Paths.Map() {
		for method := range item.Operations() {
			if p := method + " " + path; isMobileRoute(p) && !served[p] {
				t.Errorf("openapi.yaml describes %s, which no handler serves", p)
			}
		}
	}
}

func TestMobileRoutesWithoutCredentials(t *testing.T) {
	e := newTestEnv(t)
	users := "/api/v1/users/" + itoa(e.UserID(auth.RoleViewer)) + "/mobile-devices"
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/v1/mobile/pair/start"},
		{"PUT", "/api/v1/mobile/push"},
		{"DELETE", "/api/v1/mobile/self"},
		{"GET", "/api/v1/me/mobile-devices"},
		{"DELETE", "/api/v1/me/mobile-devices/1"},
		{"GET", users},
		{"DELETE", users + "/1"},
		{"GET", "/api/v1/mobile/summary"},
	} {
		if r := e.Do(hubtest.Anonymous, c.method, c.path, map[string]any{}); r.Status != 401 || r.ErrorCode() != "unauthorized" {
			t.Errorf("anonymous %s %s: %d %q; want 401 unauthorized", c.method, c.path, r.Status, r.ErrorCode())
		}
	}
	// The two sign-in routes are public: an empty body is a validation error, not a 401.
	for _, p := range []string{"/api/v1/mobile/pair/complete", "/api/v1/mobile/login"} {
		if r := e.Do(hubtest.Anonymous, "POST", p, map[string]any{}); r.Status != 400 || r.ErrorCode() != "bad_request" {
			t.Errorf("anonymous POST %s: %d %q; want 400 bad_request", p, r.Status, r.ErrorCode())
		}
	}
}

func TestMobileRoutesAndTokenScopes(t *testing.T) {
	e := newTestEnv(t)
	users := "/api/v1/users/" + itoa(e.UserID(auth.RoleViewer)) + "/mobile-devices"
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/v1/mobile/pair/start"},
		{"PUT", "/api/v1/mobile/push"},
		{"DELETE", "/api/v1/mobile/self"},
		{"DELETE", "/api/v1/me/mobile-devices/1"},
		{"DELETE", users + "/1"},
	} {
		if r := e.Do(hubtest.ReadOnly, c.method, c.path, map[string]any{}); r.Status != 403 || r.ErrorCode() != "read_only_token" {
			t.Errorf("read-only token %s %s: %d %q", c.method, c.path, r.Status, r.ErrorCode())
		}
	}
	// viewer is the lowest role of the caller's own phone routes.
	for _, role := range []auth.Role{auth.RoleViewer, auth.RoleOperator, auth.RoleAdmin} {
		if r := e.Do(role, "GET", "/api/v1/me/mobile-devices", nil); r.Status != http.StatusOK {
			t.Errorf("%s: GET /me/mobile-devices = %d", role, r.Status)
		}
	}
	// Another user's phones are for administrators only.
	for _, role := range []auth.Role{auth.RoleViewer, auth.RoleOperator} {
		for _, c := range []struct{ method, path string }{{"GET", users}, {"DELETE", users + "/1"}} {
			if r := e.Do(role, c.method, c.path, nil); r.Status != 403 || r.ErrorCode() != "forbidden" {
				t.Errorf("%s %s %s: %d %q; want 403 forbidden", role, c.method, c.path, r.Status, r.ErrorCode())
			}
		}
	}
	if r := e.Do(auth.RoleAdmin, "GET", users, nil); r.Status != http.StatusOK {
		t.Errorf("admin: GET %s = %d", users, r.Status)
	}
}

// The openapi pattern of ?devices= accepts exactly what the summary route
// accepts: no 0 and no leading zeros, which api.ParseID refuses.
func TestSummaryDevicesPatternMatchesTheServer(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromFile(hubtest.SpecPath())
	if err != nil {
		t.Fatal(err)
	}
	op := doc.Paths.Value("/api/v1/mobile/summary").Get
	param := op.Parameters.GetByInAndName("query", "devices")
	if param == nil {
		t.Fatal("no devices parameter")
	}
	re := regexp.MustCompile(param.Schema.Value.Pattern)
	f := newSummaryFixture(t)
	for _, q := range []string{"1", "1,2", "10,20,30,40", "0", "01", "1,02", "1,0", "007", "1,2,3,4,5", "1,"} {
		r := f.bearer(f.phone.WidgetToken, "GET", "/api/v1/mobile/summary?devices="+q, nil)
		if accepted := r.Status == http.StatusOK; accepted != re.MatchString(q) {
			t.Errorf("devices=%s: server status %d, pattern match %v", q, r.Status, re.MatchString(q))
		}
	}
}
