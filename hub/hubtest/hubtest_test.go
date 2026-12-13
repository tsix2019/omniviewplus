package hubtest

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/config"
)

// spyTB records Errorf calls instead of failing, so a test can assert that
// the harness would have failed.
type spyTB struct {
	testing.TB
	errs []string
}

func (s *spyTB) Errorf(format string, args ...any) {
	s.errs = append(s.errs, fmt.Sprintf(format, args...))
}
func (s *spyTB) Helper() {}

func TestNewCreatesOneUserAndTokenPerRole(t *testing.T) {
	e := New(t)
	if e.Server == nil || e.Handler == nil || e.Store == nil || e.Bus == nil || e.Secret == nil || e.Ingest == nil || e.Config == nil {
		t.Fatalf("incomplete Env: %+v", e)
	}
	if e.Clock.Now().UnixMilli() != StartMS {
		t.Fatalf("clock starts at %d; want %d", e.Clock.Now().UnixMilli(), StartMS)
	}
	if e.UserID(auth.RoleAdmin) != 1 || e.UserID(ReadOnly) != 1 {
		t.Fatalf("admin id = %d, read-only owner = %d; want 1 and 1", e.UserID(auth.RoleAdmin), e.UserID(ReadOnly))
	}
	for _, role := range []auth.Role{auth.RoleViewer, auth.RoleOperator, auth.RoleAdmin} {
		var me struct {
			User struct {
				ID       int64  `json:"id"`
				Username string `json:"username"`
				Role     string `json:"role"`
			} `json:"user"`
			ViaToken bool `json:"via_token"`
			ReadOnly bool `json:"read_only"`
		}
		resp := e.Do(role, "GET", "/api/v1/me", nil)
		if resp.Status != 200 {
			t.Fatalf("%s: GET /me = %d %s", role, resp.Status, resp.Body)
		}
		resp.JSON(&me)
		if me.User.ID != e.UserID(role) || me.User.Username != string(role) || me.User.Role != string(role) || !me.ViaToken || me.ReadOnly {
			t.Fatalf("%s: /me = %+v", role, me)
		}
		if !strings.HasPrefix(e.Token(role), "ovp_pat_") {
			t.Fatalf("%s token = %q", role, e.Token(role))
		}
	}
	// The users can also sign in with Password.
	login := e.Do(Anonymous, "POST", "/api/v1/auth/login", map[string]string{"username": "operator", "password": Password})
	if login.Status != 200 {
		t.Fatalf("login = %d %s", login.Status, login.Body)
	}
}

func TestDoAppliesRolesAndScopes(t *testing.T) {
	e := New(t)
	newDevice := map[string]string{"name": "web-1"}

	if resp := e.Do(Anonymous, "GET", "/api/v1/overview", nil); resp.Status != 401 || resp.ErrorCode() != "unauthorized" {
		t.Fatalf("anonymous: %d %q", resp.Status, resp.ErrorCode())
	}
	if resp := e.Do(auth.RoleViewer, "POST", "/api/v1/devices", newDevice); resp.Status != 403 || resp.ErrorCode() != "forbidden" {
		t.Fatalf("viewer: %d %q", resp.Status, resp.ErrorCode())
	}
	if resp := e.Do(ReadOnly, "POST", "/api/v1/devices", newDevice); resp.Status != 403 || resp.ErrorCode() != "read_only_token" {
		t.Fatalf("read-only token: %d %q", resp.Status, resp.ErrorCode())
	}
	if resp := e.Do(ReadOnly, "GET", "/api/v1/users", nil); resp.Status != 200 {
		t.Fatalf("read-only token reading an admin route: %d %s", resp.Status, resp.Body)
	}
	resp := e.Do(auth.RoleOperator, "POST", "/api/v1/devices", newDevice)
	if resp.Status != 201 || resp.ErrorCode() != "" {
		t.Fatalf("operator: %d %s", resp.Status, resp.Body)
	}
	// Path parameters are matched against the description's templates.
	if resp := e.Do(auth.RoleViewer, "GET", "/api/v1/devices/1", nil); resp.Status != 200 {
		t.Fatalf("GET /devices/1 = %d %s", resp.Status, resp.Body)
	}
	if resp := e.Do(auth.RoleViewer, "GET", "/api/v1/devices/999", nil); resp.Status != 404 || resp.ErrorCode() != "not_found" {
		t.Fatalf("GET /devices/999 = %d %q", resp.Status, resp.ErrorCode())
	}
}

func TestTweakChangesTheConfiguration(t *testing.T) {
	e := New(t, func(c *config.Config) { c.PublicURL = "https://mon.example.com" })
	var out struct {
		Install struct {
			Sh string `json:"sh"`
		} `json:"install"`
	}
	e.Do(auth.RoleOperator, "POST", "/api/v1/devices", map[string]string{"name": "web-1"}).JSON(&out)
	if !strings.Contains(out.Install.Sh, "https://mon.example.com/install.sh") {
		t.Fatalf("install command = %q", out.Install.Sh)
	}
}

// Routes registered by the test are served; Do insists on the description,
// DoRaw does not.
func TestDoRejectsWhatTheDescriptionDoesNotCover(t *testing.T) {
	spy := &spyTB{TB: t}
	e := New(spy)
	e.Server.Handle("GET /api/v1/test/ping", auth.RoleViewer, func(w http.ResponseWriter, r *http.Request) error {
		api.WriteJSON(w, 200, map[string]string{"pong": "ok"})
		return nil
	})

	if resp := e.DoRaw(auth.RoleViewer, "GET", "/api/v1/test/ping", nil); resp.Status != 200 || len(spy.errs) != 0 {
		t.Fatalf("DoRaw: %d, errors %v", resp.Status, spy.errs)
	}
	if resp := e.Do(auth.RoleViewer, "GET", "/api/v1/test/ping", nil); resp.Status != 200 {
		t.Fatalf("Do still returns the response; got %d", resp.Status)
	}
	if len(spy.errs) != 1 || !strings.Contains(spy.errs[0], "not described in proto/openapi.yaml") {
		t.Fatalf("undescribed path: errors = %v", spy.errs)
	}

	// A described path with an undescribed method.
	spy.errs = nil
	e.Do(auth.RoleViewer, "DELETE", "/api/v1/overview", nil)
	if len(spy.errs) != 1 || !strings.Contains(spy.errs[0], "DELETE /api/v1/overview is not described") {
		t.Fatalf("undescribed method: errors = %v", spy.errs)
	}
}

func TestValidateCatchesSchemaViolations(t *testing.T) {
	e := New(t)
	good := e.Do(auth.RoleViewer, "GET", "/api/v1/me", nil)
	req, _ := http.NewRequest("GET", Origin+"/api/v1/me", nil)

	if err := validate(req, good); err != nil {
		t.Fatalf("a real response was rejected: %v", err)
	}
	bad := &Response{Status: 200, Header: good.Header, Body: []byte(`{"user":{"id":"not-a-number"}}`)}
	if err := validate(req, bad); err == nil || !strings.Contains(err.Error(), "violates proto/openapi.yaml") {
		t.Fatalf("wrong body: err = %v", err)
	}
	teapot := &Response{Status: 418, Header: good.Header, Body: []byte(`{"teapot":true}`)}
	if err := validate(req, teapot); err == nil {
		t.Fatal("a body that is neither the 200 schema nor the error schema was accepted")
	}
}

// The query string is sent with the request but plays no part in finding the
// operation; the last page of a list has next_cursor null.
func TestDoAcceptsAQueryString(t *testing.T) {
	spy := &spyTB{TB: t}
	e := New(spy)
	for _, name := range []string{"web-1", "web-2"} {
		e.Do(auth.RoleOperator, "POST", "/api/v1/devices", map[string]string{"name": name})
	}
	type page struct {
		Items      []json.RawMessage `json:"items"`
		NextCursor *string           `json:"next_cursor"`
	}
	var first, last page
	e.Do(auth.RoleAdmin, "GET", "/api/v1/audit?limit=1", nil).JSON(&first)
	if len(first.Items) != 1 || first.NextCursor == nil {
		t.Fatalf("page 1 = %d items, next_cursor %v", len(first.Items), first.NextCursor)
	}
	e.Do(auth.RoleAdmin, "GET", "/api/v1/audit?limit=1&cursor="+*first.NextCursor, nil).JSON(&last)
	if len(last.Items) != 1 || last.NextCursor != nil {
		t.Fatalf("page 2 = %d items, next_cursor %v; want 1 item and null", len(last.Items), last.NextCursor)
	}
	if len(spy.errs) != 0 {
		t.Fatalf("requests with a query string failed validation: %v", spy.errs)
	}
}

// redirectDoc describes one operation that may redirect and one that may not.
const redirectDoc = `openapi: 3.0.3
info: {title: redirects, version: "1"}
paths:
  /go:
    get:
      responses:
        "302": {description: Redirect to the identity provider.}
        default: {$ref: "#/components/responses/Error"}
  /stay:
    get:
      responses:
        "200":
          description: OK.
          content:
            application/json:
              schema: {type: object}
        default: {$ref: "#/components/responses/Error"}
components:
  responses:
    Error:
      description: Error.
      content:
        application/json:
          schema:
            type: object
            required: [error]
            properties:
              error: {type: object}
`

// A redirect only has to be declared: its HTML body is not checked.
func TestValidateRedirects(t *testing.T) {
	d, err := openapi3.NewLoader().LoadFromData([]byte(redirectDoc))
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Validate(context.Background()); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	http.Redirect(rec, httptest.NewRequest("GET", Origin+"/go", nil), "https://idp.example/auth", http.StatusFound)
	found := &Response{Status: rec.Code, Header: rec.Header(), Body: rec.Body.Bytes()}
	if !strings.HasPrefix(found.Header.Get("Content-Type"), "text/html") || len(found.Body) == 0 {
		t.Fatalf("http.Redirect wrote %q with %q", found.Header.Get("Content-Type"), found.Body)
	}

	req := httptest.NewRequest("GET", Origin+"/go?next=%2Fdevices", nil)
	if err := validateDoc(d, req, found); err != nil {
		t.Fatalf("a declared 302 with an HTML body was rejected: %v", err)
	}
	req = httptest.NewRequest("GET", Origin+"/stay", nil)
	if err := validateDoc(d, req, found); err == nil || !strings.Contains(err.Error(), "status 302 is not declared") {
		t.Fatalf("an undeclared 302: err = %v", err)
	}
}

// Do always talks plain HTTP to Origin. A test that needs HTTPS builds its
// own request with an https:// target: httptest then sets r.TLS, so
// api.IsHTTPS is true and StartSession sets a Secure cookie.
func TestHTTPSRequestsAndStartSession(t *testing.T) {
	e := New(t)
	if r := httptest.NewRequest("GET", Origin+"/api/v1/me", nil); r.TLS != nil || api.IsHTTPS(r) {
		t.Fatal("a request to Origin counts as HTTPS")
	}
	req := httptest.NewRequest("GET", "https://hub.test/api/v1/me", nil)
	if req.TLS == nil || !api.IsHTTPS(req) {
		t.Fatalf("https:// target: TLS = %v, IsHTTPS = %v", req.TLS, api.IsHTTPS(req))
	}

	rec := httptest.NewRecorder()
	if err := e.Server.StartSession(rec, req, e.UserID(auth.RoleViewer)); err != nil {
		t.Fatal(err)
	}
	var session *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.SessionCookie {
			session = c
		}
	}
	if session == nil || !session.Secure || !session.HttpOnly {
		t.Fatalf("session cookie = %+v", session)
	}

	// The cookie authenticates a request of its own.
	me := httptest.NewRequest("GET", "https://hub.test/api/v1/me", nil)
	me.AddCookie(session)
	rec = httptest.NewRecorder()
	e.Handler.ServeHTTP(rec, me)
	var body struct {
		User struct {
			Username string `json:"username"`
		} `json:"user"`
		ViaToken bool `json:"via_token"`
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &body) != nil || body.User.Username != "viewer" || body.ViaToken {
		t.Fatalf("GET /me with the cookie = %d %s", rec.Code, rec.Body)
	}
}

func TestFindPathPrefersLiteralSegments(t *testing.T) {
	d, err := loadDoc()
	if err != nil {
		t.Fatal(err)
	}
	for reqPath, want := range map[string]string{
		"/api/v1/devices/12":                "/api/v1/devices/{id}",
		"/api/v1/devices/12/inventory":      "/api/v1/devices/{id}/inventory",
		"/api/v1/me/tokens/3":               "/api/v1/me/tokens/{id}",
		"/api/v1/me/totp/disable":           "/api/v1/me/totp/disable",
		"/api/v1/system/backups/ovp-1.db":   "/api/v1/system/backups/{name}",
		"/api/v1/nope":                      "",
		"/api/v1/devices/12/inventory/more": "",
	} {
		if got, _ := findPath(d, reqPath); got != want {
			t.Errorf("findPath(%q) = %q; want %q", reqPath, got, want)
		}
	}
}

// kin-openapi may only be linked into test binaries. hubtest is a regular
// package, so nothing but tests may import it.
func TestOnlyTestsImportHubtest(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("the go tool is not on PATH")
	}
	for _, main := range []string{"hub/cmd/ovp-hub", "agent/cmd/ovp-agent", "relay/cmd/ovp-relay"} {
		cmd := exec.Command("go", "list", "-tags", "nowebui", "-deps", "-f", "{{.ImportPath}}",
			"github.com/tsix2019/omniviewplus/"+main)
		cmd.Stderr = os.Stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("go list %s: %v", main, err)
		}
		for _, pkg := range strings.Fields(string(out)) {
			if strings.HasSuffix(pkg, "/hub/hubtest") || strings.HasPrefix(pkg, "github.com/getkin/kin-openapi") {
				t.Errorf("%s links %s; only _test.go files may import hub/hubtest", main, pkg)
			}
		}
	}
}

// An unknown user is answered with the same error as a wrong password; the
// harness runs it at the cheap hash cost.
func TestUnknownUserLogin(t *testing.T) {
	e := New(t)
	resp := e.Do(Anonymous, "POST", "/api/v1/auth/login", map[string]string{"username": "nobody", "password": Password})
	if resp.Status != 401 || resp.ErrorCode() != "invalid_credentials" {
		t.Fatalf("unknown user: %d %s", resp.Status, resp.Body)
	}
}

// Of two templates with the same number of literal segments the
// lexicographically smaller one wins, whatever the map order.
func TestFindPathTieIsDeterministic(t *testing.T) {
	d, err := openapi3.NewLoader().LoadFromData([]byte(`openapi: 3.0.3
info: {title: ties, version: "1"}
paths:
  /a/{x}/c: {get: {responses: {"200": {description: ok}}}}
  /a/b/{y}: {get: {responses: {"200": {description: ok}}}}
`))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50; i++ {
		if got, _ := findPath(d, "/a/b/c"); got != "/a/b/{y}" {
			t.Fatalf("findPath = %q; want /a/b/{y}", got)
		}
	}
}

// A "3XX" response key covers a 302; a 4xx is not covered by it.
func TestValidateRedirectWildcard(t *testing.T) {
	d, err := openapi3.NewLoader().LoadFromData([]byte(`openapi: 3.0.3
info: {title: wildcard, version: "1"}
paths:
  /go:
    get:
      responses:
        "3XX": {description: Redirect.}
`))
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", Origin+"/go", nil)
	if err := validateDoc(d, req, &Response{Status: 302, Header: http.Header{}, Body: []byte("<a>x</a>")}); err != nil {
		t.Fatalf("3XX did not cover 302: %v", err)
	}
	if err := validateDoc(d, req, &Response{Status: 404, Header: http.Header{}, Body: nil}); err == nil {
		t.Fatal("3XX covered a 404")
	}
}
