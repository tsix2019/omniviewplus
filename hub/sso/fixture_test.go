package sso

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

// newFixture builds a hubtest hub whose public_url is publicURL and registers
// the sso routes on it. mut may adjust Options before New.
func newFixture(t *testing.T, publicURL string, mut func(*Options)) (*hubtest.Env, *Service) {
	t.Helper()
	e := hubtest.New(t, func(c *config.Config) { c.PublicURL = publicURL })
	o := Options{Store: e.Store, Secret: e.Secret, Clock: e.Clock, PublicURL: publicURL}
	if mut != nil {
		mut(&o)
	}
	svc := New(o)
	svc.RegisterRoutes(e.Server)
	return e, svc
}

// browserRequest builds a request the way a browser sends it: no
// Authorization header, the given cookies, an Origin header and, for
// state-changing methods, a JSON content type (the phase-1 CSRF rule for
// cookie sessions). A non-nil body is sent as JSON. Nil cookies are skipped.
func browserRequest(t *testing.T, method, path string, body any, cookies ...*http.Cookie) *http.Request {
	t.Helper()
	raw := ""
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		raw = string(b)
	}
	req := httptest.NewRequest(method, hubtest.Origin+path, strings.NewReader(raw))
	req.RemoteAddr = hubtest.RemoteAddr
	req.Header.Set("Origin", hubtest.Origin)
	if method != http.MethodGet && method != http.MethodHead {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		if c != nil {
			req.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
		}
	}
	return req
}

// browse sends a browser-style request through the hub's handler chain.
// hubtest's Do always authenticates with a bearer token and never sends
// cookies, so everything that depends on a cookie (the OIDC flow cookie, a
// browser session) goes through here. The response is not checked against
// openapi.yaml; use Do for that wherever a token or no credentials will do.
func browse(t *testing.T, e *hubtest.Env, method, path string, body any, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	e.Handler.ServeHTTP(rec, browserRequest(t, method, path, body, cookies...))
	return rec
}

// findCookie returns the cookie a response set, or nil. It takes the header
// so that it works for both hubtest.Response and httptest.ResponseRecorder.
func findCookie(h http.Header, name string) *http.Cookie {
	for _, c := range (&http.Response{Header: h}).Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// sessionCookie returns the ovp_session cookie a response set, or nil when
// there is none or it is being cleared.
func sessionCookie(h http.Header) *http.Cookie {
	c := findCookie(h, "ovp_session")
	if c == nil || c.Value == "" || c.MaxAge < 0 {
		return nil
	}
	return c
}

// passwordLogin posts the password form. Do sends it without credentials and
// checks the answer against openapi.yaml; a session cookie, if one was
// issued, is in the response headers.
func passwordLogin(e *hubtest.Env, username, password string) *hubtest.Response {
	return e.Do(hubtest.Anonymous, http.MethodPost, "/api/v1/auth/login",
		map[string]string{"username": username, "password": password})
}

// sessionOf signs in one of the three hubtest users (named after their role)
// with hubtest.Password and returns the browser session cookie.
func sessionOf(t *testing.T, e *hubtest.Env, role auth.Role) *http.Cookie {
	t.Helper()
	resp := passwordLogin(e, string(role), hubtest.Password)
	c := sessionCookie(resp.Header)
	if c == nil {
		t.Fatalf("password login of %s = %d %s", role, resp.Status, resp.Body)
	}
	return c
}

// errorCode returns error.code from a JSON error body, or "".
func errorCode(rec *httptest.ResponseRecorder) string {
	var v struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &v)
	return v.Error.Code
}

func decodeBody[T any](t *testing.T, body []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	return v
}

func validSettings() Settings {
	return Settings{
		Enabled:      true,
		Issuer:       "https://idp.example.com",
		ClientID:     "ovp",
		ClientSecret: "s3cr3t-value",
		Scopes:       "openid profile email",
		ButtonLabel:  "Company SSO",
		DefaultRole:  "viewer",
		RoleClaim:    "groups",
		RoleMap:      map[string]string{"ovp-admins": "admin"},
	}
}
