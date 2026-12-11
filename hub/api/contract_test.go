package api

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/http/httptest"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
)

// TestMain enforces the rule "every REST route has at least one test whose
// response is validated against openapi.yaml": env.send records each route
// that produced a validated 2xx response, and after a full, green run every
// registered route must be in that set.
func TestMain(m *testing.M) {
	code := m.Run()
	if code == 0 && fullRun() {
		if missing := uncoveredRoutes(); len(missing) > 0 {
			fmt.Fprintf(os.Stderr, "FAIL: routes without a contract test (no validated 2xx response):\n  %s\n", strings.Join(missing, "\n  "))
			code = 1
		}
	}
	os.Exit(code)
}

// fullRun reports whether the whole package ran once in order (no -run, -skip or -list filter).
func fullRun() bool {
	for _, name := range []string{"test.run", "test.skip", "test.list"} {
		if f := flag.Lookup(name); f != nil && f.Value.String() != "" {
			return false
		}
	}
	return true
}

func uncoveredRoutes() []string {
	coveredMu.Lock()
	defer coveredMu.Unlock()
	var missing []string
	for pattern := range knownRoutes {
		if !covered[pattern] {
			missing = append(missing, pattern)
		}
	}
	sort.Strings(missing)
	return missing
}

// concretePath fills the wildcards of a route pattern.
func concretePath(pattern string) (method, path string) {
	method, path, _ = strings.Cut(pattern, " ")
	path = strings.ReplaceAll(path, "{id}", "1")
	path = strings.ReplaceAll(path, "{name}", "ovp-20270115-030000.db")
	if strings.Contains(path, "{") {
		panic("contract_test: teach concretePath about the wildcard in " + pattern)
	}
	return method, path
}

func apiRoutes(e *env) []Route {
	var out []Route
	for _, rt := range e.srv.Routes() {
		if e.isAPIRoute(rt.Pattern) {
			out = append(out, rt)
		}
	}
	return out
}

// Every route is described in openapi.yaml with the same access level.
func TestRoutesMatchOpenAPI(t *testing.T) {
	e := newEnv(t)
	doc := loadSpec(t)
	for _, rt := range apiRoutes(e) {
		_, op, _, _ := operationFor(doc, rt.Pattern)
		if op == nil {
			t.Errorf("%s is not described in proto/openapi.yaml", rt.Pattern)
			continue
		}
		public := op.Security != nil && len(*op.Security) == 0
		role, _ := op.Extensions["x-min-role"].(string)
		if public != rt.Public || role != string(rt.Min) {
			t.Errorf("%s: code says public=%v min=%q, openapi.yaml says public=%v x-min-role=%q",
				rt.Pattern, rt.Public, rt.Min, public, role)
		}
	}
}

func TestPublicRoutesAreExactlyTheExpectedOnes(t *testing.T) {
	e := newEnv(t)
	var got []string
	for _, rt := range apiRoutes(e) {
		if rt.Public {
			got = append(got, rt.Pattern)
		}
	}
	sort.Strings(got)
	want := []string{"GET /api/v1/setup", "POST /api/v1/auth/login", "POST /api/v1/setup"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("public routes = %v\nwant           %v", got, want)
	}
}

// The role table of spec section 10, checked for every route: anonymous
// callers get 401, roles below the route's minimum get 403, and the minimum
// role and everyone above it get past the access checks.
func TestRoleRestrictions(t *testing.T) {
	roles := []auth.Role{auth.RoleViewer, auth.RoleOperator, auth.RoleAdmin}
	for _, rt := range apiRoutes(newEnv(t)) {
		if rt.Public {
			continue
		}
		method, path := concretePath(rt.Pattern)
		t.Run(rt.Pattern, func(t *testing.T) {
			e := newEnv(t) // a fresh database per route: some of these requests delete things
			wantError(t, e.do(t, nil, method, path, nil), 401, "unauthorized")
			for _, role := range roles {
				rec := e.do(t, e.actor(t, role), method, path, nil)
				if !role.AtLeast(rt.Min) {
					wantError(t, rec, 403, "forbidden")
					continue
				}
				if rec.Code == 401 || rec.Code == 403 {
					t.Errorf("%s as %s: status = %d; the role is sufficient\nbody: %s", rt.Pattern, role, rec.Code, rec.Body.String())
				}
			}
		})
	}
}

// A read-scope API token can call every GET route its owner may call and no other.
func TestReadOnlyTokenCannotChangeAnything(t *testing.T) {
	for _, rt := range apiRoutes(newEnv(t)) {
		if rt.Public {
			continue
		}
		method, path := concretePath(rt.Pattern)
		t.Run(rt.Pattern, func(t *testing.T) {
			e := newEnv(t)
			rec := e.do(t, e.tokenActor(t, auth.RoleAdmin, "read"), method, path, nil)
			if isMutating(method) {
				wantError(t, rec, 403, "read_only_token")
			} else if rec.Code == 401 || rec.Code == 403 {
				t.Errorf("read token refused on %s: %d %s", rt.Pattern, rec.Code, rec.Body.String())
			}
		})
	}
}

// Acceptance criterion 11: a viewer cannot change anything except their own
// account. Any new state-changing route open to viewers must be added here
// deliberately.
func TestViewerCanOnlyChangeOwnAccount(t *testing.T) {
	e := newEnv(t)
	var got []string
	for _, rt := range apiRoutes(e) {
		method, _, _ := strings.Cut(rt.Pattern, " ")
		if !rt.Public && rt.Min == auth.RoleViewer && isMutating(method) {
			got = append(got, rt.Pattern)
		}
	}
	sort.Strings(got)
	want := []string{
		"DELETE /api/v1/me/tokens/{id}",
		"PATCH /api/v1/me",
		"POST /api/v1/auth/logout",
		"POST /api/v1/me/password",
		"POST /api/v1/me/tokens",
		"POST /api/v1/me/totp/begin",
		"POST /api/v1/me/totp/confirm",
		"POST /api/v1/me/totp/disable",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("state-changing routes open to viewers = %v\nwant %v", got, want)
	}
}

// auditCase prepares one state-changing request that must succeed: it may
// create what the route needs and returns the path and body to send.
type auditCase func(t *testing.T, e *env, a *actor) (path string, body any)

// idAt returns the numeric "id" of a response body, or of its nested object key (key may be "").
func idAt(t *testing.T, rec *httptest.ResponseRecorder, key string) int64 {
	t.Helper()
	wantStatus(t, rec, 201)
	var m map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	raw := rec.Body.Bytes()
	if key != "" {
		raw = m[key]
	}
	var v struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(raw, &v); err != nil || v.ID == 0 {
		t.Fatalf("no id in %s: %v", rec.Body.String(), err)
	}
	return v.ID
}

func fixed(body any) auditCase {
	return func(t *testing.T, e *env, a *actor) (string, any) { return "", body }
}

// auditCases lists, for every state-changing route, how to make it succeed.
// Routes not listed here are sent as they are (no body).
var auditCases = map[string]auditCase{
	"POST /api/v1/devices":       fixed(map[string]string{"name": "web-2"}),
	"PATCH /api/v1/devices/{id}": fixed(map[string]string{"name": "web-renamed"}),
	"POST /api/v1/enroll-tokens": fixed(map[string]string{"name": "rollout"}),
	"DELETE /api/v1/enroll-tokens/{id}": func(t *testing.T, e *env, a *actor) (string, any) {
		id := idAt(t, e.do(t, a, "POST", "/api/v1/enroll-tokens", map[string]string{"name": "doomed"}), "enroll_token")
		return fmt.Sprintf("/api/v1/enroll-tokens/%d", id), nil
	},
	"PATCH /api/v1/me":         fixed(map[string]string{"locale": "zh-CN"}),
	"POST /api/v1/me/password": fixed(map[string]string{"current_password": testPassword, "new_password": "brand-new-password"}),
	"POST /api/v1/me/totp/confirm": func(t *testing.T, e *env, a *actor) (string, any) {
		var begin map[string]string
		rec := e.do(t, a, "POST", "/api/v1/me/totp/begin", nil)
		wantStatus(t, rec, 200)
		if err := json.Unmarshal(rec.Body.Bytes(), &begin); err != nil {
			t.Fatal(err)
		}
		return "", map[string]string{"code": e.currentTOTP(t, begin["secret"])}
	},
	"POST /api/v1/me/totp/disable": func(t *testing.T, e *env, a *actor) (string, any) {
		secretB32, _ := e.enableTOTP(t, a)
		return "", map[string]string{"current_password": testPassword, "totp": e.currentTOTP(t, secretB32)}
	},
	"POST /api/v1/me/tokens": fixed(map[string]string{"name": "widget", "scope": "read"}),
	"DELETE /api/v1/me/tokens/{id}": func(t *testing.T, e *env, a *actor) (string, any) {
		id := idAt(t, e.do(t, a, "POST", "/api/v1/me/tokens", map[string]string{"name": "doomed", "scope": "read"}), "api_token")
		return fmt.Sprintf("/api/v1/me/tokens/%d", id), nil
	},
	"POST /api/v1/devices/{id}/probes": fixed(map[string]any{"name": "ssh", "kind": "tcp", "target": "127.0.0.1:22"}),
	"PUT /api/v1/probes/{id}": func(t *testing.T, e *env, a *actor) (string, any) {
		id := idAt(t, e.do(t, a, "POST", "/api/v1/devices/1/probes", map[string]any{"name": "ssh", "kind": "tcp", "target": "127.0.0.1:22"}), "")
		return fmt.Sprintf("/api/v1/probes/%d", id), map[string]any{"name": "sshd", "kind": "tcp", "target": "127.0.0.1:2222"}
	},
	"POST /api/v1/probes": fixed(map[string]any{"name": "cert", "kind": "tls", "target": "example.com:443"}),
	"DELETE /api/v1/probes/{id}": func(t *testing.T, e *env, a *actor) (string, any) {
		id := idAt(t, e.do(t, a, "POST", "/api/v1/devices/1/probes", map[string]any{"name": "ssh", "kind": "tcp", "target": "127.0.0.1:22"}), "")
		return fmt.Sprintf("/api/v1/probes/%d", id), nil
	},
	"POST /api/v1/users": fixed(map[string]string{"username": "eve", "password": testPassword, "role": "viewer"}),
	"PATCH /api/v1/users/{id}": func(t *testing.T, e *env, a *actor) (string, any) {
		return fmt.Sprintf("/api/v1/users/%d", e.addUser(t, "eve", auth.RoleViewer)), map[string]any{"role": "operator"}
	},
	"DELETE /api/v1/users/{id}": func(t *testing.T, e *env, a *actor) (string, any) {
		return fmt.Sprintf("/api/v1/users/%d", e.addUser(t, "eve", auth.RoleViewer)), nil
	},
}

// Acceptance criterion 11, second half: every successful state-changing
// request leaves an audit entry. The handler tests check the specific
// actions; this sweeps all routes for one that slipped through.
func TestEveryChangeIsAudited(t *testing.T) {
	for _, rt := range apiRoutes(newEnv(t)) {
		method, path := concretePath(rt.Pattern)
		if rt.Public || !isMutating(method) {
			continue
		}
		t.Run(rt.Pattern, func(t *testing.T) {
			e := newEnv(t)
			e.addDevice(t, "web-1", "") // device 1, so {id}=1 exists where a device is expected
			a := e.actor(t, auth.RoleAdmin)
			var body any
			if prep := auditCases[rt.Pattern]; prep != nil {
				p, b := prep(t, e, a)
				if p != "" {
					path = p
				}
				body = b
			}
			before := e.auditCount(t)
			rec := e.do(t, a, method, path, body)
			after := e.auditCount(t)
			if rec.Code < 200 || rec.Code >= 300 {
				t.Fatalf("%s did not succeed (%d): give it a request in auditCases\nbody: %s", rt.Pattern, rec.Code, rec.Body.String())
			}
			if after == before {
				t.Errorf("%s succeeded (%d) without an audit entry", rt.Pattern, rec.Code)
			}
		})
	}
}
