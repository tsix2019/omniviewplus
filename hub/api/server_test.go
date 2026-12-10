package api

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// registerTestRoutes adds routes that exercise the middleware. They live
// under testRoutePrefix, so the contract check skips them.
func registerTestRoutes(e *env) {
	e.srv.Handle("GET /api/v1/test/whoami", auth.RoleViewer, func(w http.ResponseWriter, r *http.Request) error {
		p := principal(r)
		WriteJSON(w, 200, map[string]any{"user": p.Username, "role": p.Role, "ip": clientIP(r)})
		return nil
	})
	e.srv.Handle("POST /api/v1/test/op", auth.RoleOperator, func(w http.ResponseWriter, r *http.Request) error {
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
	e.srv.Handle("POST /api/v1/test/audited", auth.RoleOperator, func(w http.ResponseWriter, r *http.Request) error {
		e.srv.Audit(r, "thing.create", "thing:9", map[string]any{"name": "x"})
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
	e.srv.Handle("POST /api/v1/test/fail", auth.RoleViewer, func(w http.ResponseWriter, r *http.Request) error {
		switch r.URL.Query().Get("kind") {
		case "notfound":
			return fmt.Errorf("load thing: %w", store.ErrNotFound)
		case "conflict":
			return store.ErrConflict
		case "api":
			return Error(http.StatusTeapot, "teapot", "short and stout")
		case "locked":
			return fmt.Errorf("login: %w", &auth.LockedError{Until: e.clk.Now().Add(90*time.Second + time.Millisecond)})
		case "locked-exact":
			return &auth.LockedError{Until: e.clk.Now().Add(15 * time.Minute)}
		case "locked-past":
			return &auth.LockedError{Until: e.clk.Now().Add(-time.Second)}
		case "lastadmin":
			return fmt.Errorf("demote user: %w", store.ErrLastAdmin)
		}
		return errors.New("database exploded: secret detail")
	})
	e.srv.handlePublic("POST /api/v1/test/decode", func(w http.ResponseWriter, r *http.Request) error {
		var body struct {
			Name string `json:"name"`
		}
		if err := DecodeJSON(r, &body); err != nil {
			return err
		}
		WriteJSON(w, 200, body)
		return nil
	})
}

func TestSecurityHeaders(t *testing.T) {
	e := newEnv(t)
	rec := e.do(t, nil, "GET", "/api/v1/nope", nil) // every response carries them, errors included
	wantError(t, rec, 404, "not_found")
	want := map[string]string{
		"Content-Security-Policy": "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; connect-src 'self'",
		"X-Frame-Options":         "DENY",
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "no-referrer",
		"Content-Type":            "application/json",
	}
	for k, v := range want {
		if got := rec.Header().Get(k); got != v {
			t.Errorf("%s = %q; want %q", k, got, v)
		}
	}
}

func TestUnknownAPIPathIsJSON404(t *testing.T) {
	e := newEnv(t)
	wantError(t, e.do(t, nil, "GET", "/api/v1/nope", nil), 404, "not_found")
	wantError(t, e.do(t, nil, "POST", "/api/v1/healthz", nil), 404, "not_found")
	// /healthz itself is served by ovp-hub's root mux, not by this package.
	if rec := e.do(t, nil, "GET", "/healthz", nil); rec.Code != 404 {
		t.Fatalf("/healthz = %d; want 404 (no fallback set)", rec.Code)
	}
}

func TestFallbackServesNonAPIPaths(t *testing.T) {
	e := newEnv(t)
	if rec := e.do(t, nil, "GET", "/devices/3", nil); rec.Code != 404 {
		t.Fatalf("without a fallback: status = %d; want 404", rec.Code)
	}
	e.srv.SetFallback(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "panel:"+r.URL.Path)
	}))
	rec := e.do(t, nil, "GET", "/devices/3", nil)
	if rec.Code != 200 || rec.Body.String() != "panel:/devices/3" {
		t.Fatalf("fallback: %d %q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatal("security headers missing on the fallback")
	}
	// API paths never reach the fallback.
	wantError(t, e.do(t, nil, "GET", "/api/v1/nope", nil), 404, "not_found")
}

// WarmAuth may be called more than once, and logins keep working after it.
func TestWarmAuth(t *testing.T) {
	e := newEnv(t)
	e.srv.WarmAuth()
	e.srv.WarmAuth()
	if _, err := e.srv.auth.Login(context.Background(), "ghost", "some-password", "", "192.0.2.1", "ua"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("unknown-user login after WarmAuth: err = %v; want ErrInvalidCredentials", err)
	}
}

func TestSetupGate(t *testing.T) {
	e := newBareEnv(t)
	registerTestRoutes(e)
	wantError(t, e.do(t, nil, "GET", "/api/v1/test/whoami", nil), 409, "setup_required")
	wantError(t, e.do(t, nil, "POST", "/api/v1/test/decode", map[string]string{"name": "x"}), 409, "setup_required")
	wantError(t, e.do(t, nil, "GET", "/api/v1/nope", nil), 404, "not_found")

	e.addUser(t, "root", auth.RoleAdmin)
	wantError(t, e.do(t, nil, "GET", "/api/v1/test/whoami", nil), 401, "unauthorized")
	wantStatus(t, e.do(t, nil, "POST", "/api/v1/test/decode", map[string]string{"name": "x"}), 200)
}

func TestAuthenticationAndRoles(t *testing.T) {
	e := newEnv(t)
	registerTestRoutes(e)
	viewer, operator := e.actor(t, auth.RoleViewer), e.actor(t, auth.RoleOperator)

	wantError(t, e.do(t, nil, "GET", "/api/v1/test/whoami", nil), 401, "unauthorized")
	wantError(t, e.do(t, &actor{cookie: "forged"}, "GET", "/api/v1/test/whoami", nil), 401, "unauthorized")
	wantError(t, e.do(t, &actor{token: "ovp_pat_forged"}, "GET", "/api/v1/test/whoami", nil), 401, "unauthorized")

	rec := e.do(t, viewer, "GET", "/api/v1/test/whoami", nil)
	wantStatus(t, rec, 200)
	got := decode[map[string]string](t, rec)
	if got["user"] != viewer.name || got["role"] != "viewer" {
		t.Fatalf("whoami = %v", got)
	}

	wantError(t, e.do(t, viewer, "POST", "/api/v1/test/op", nil), 403, "forbidden")
	wantStatus(t, e.do(t, operator, "POST", "/api/v1/test/op", nil), 204)
	wantStatus(t, e.do(t, e.actor(t, auth.RoleAdmin), "POST", "/api/v1/test/op", nil), 204)
}

func TestAPITokenScopes(t *testing.T) {
	e := newEnv(t)
	registerTestRoutes(e)
	read := e.tokenActor(t, auth.RoleOperator, "read")
	write := e.tokenActor(t, auth.RoleOperator, "write")

	wantStatus(t, e.do(t, read, "GET", "/api/v1/test/whoami", nil), 200)
	wantError(t, e.do(t, read, "POST", "/api/v1/test/op", nil), 403, "read_only_token")

	// A write token needs neither Origin nor a JSON content type.
	req := e.newReq(t, write, "POST", "/api/v1/test/op", nil)
	req.Header.Del("Origin")
	req.Header.Del("Content-Type")
	wantStatus(t, e.send(t, req), 204)

	// The token never exceeds its owner's role.
	viewerToken := e.tokenActor(t, auth.RoleViewer, "write")
	wantError(t, e.do(t, viewerToken, "POST", "/api/v1/test/op", nil), 403, "forbidden")
}

func TestCSRFRule(t *testing.T) {
	e := newEnv(t, func(c *config.Config) { c.PublicURL = "https://mon.example.com" })
	registerTestRoutes(e)
	op := e.actor(t, auth.RoleOperator)

	cases := []struct {
		name   string
		mutate func(r *http.Request)
		ok     bool
	}{
		{"origin matches host", func(r *http.Request) {}, true},
		{"no content type", func(r *http.Request) { r.Header.Del("Content-Type") }, false},
		{"form content type", func(r *http.Request) { r.Header.Set("Content-Type", "application/x-www-form-urlencoded") }, false},
		{"json with charset", func(r *http.Request) { r.Header.Set("Content-Type", "application/json; charset=utf-8") }, true},
		{"foreign origin", func(r *http.Request) { r.Header.Set("Origin", "http://evil.test") }, false},
		{"origin null", func(r *http.Request) { r.Header.Set("Origin", "null") }, false},
		{"no origin, no referer", func(r *http.Request) { r.Header.Del("Origin") }, false},
		{"referer matches host", func(r *http.Request) {
			r.Header.Del("Origin")
			r.Header.Set("Referer", "http://hub.test/settings/devices")
		}, true},
		{"foreign referer", func(r *http.Request) {
			r.Header.Del("Origin")
			r.Header.Set("Referer", "http://evil.test/hub.test")
		}, false},
		{"origin matches public_url", func(r *http.Request) { r.Header.Set("Origin", "https://mon.example.com") }, true},
		{"foreign origin wins over a matching referer", func(r *http.Request) {
			r.Header.Set("Origin", "http://evil.test")
			r.Header.Set("Referer", "http://hub.test/settings/devices")
		}, false},
		{"origin port differs from host", func(r *http.Request) { r.Header.Set("Origin", "http://hub.test:8080") }, false},
		{"origin port differs from public_url", func(r *http.Request) { r.Header.Set("Origin", "https://mon.example.com:8443") }, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := e.newReq(t, op, "POST", "/api/v1/test/op", nil)
			c.mutate(req)
			rec := e.send(t, req)
			if c.ok {
				wantStatus(t, rec, 204)
			} else {
				wantError(t, rec, 403, "csrf_failed")
			}
		})
	}

	// GET is never subject to the rule.
	req := e.newReq(t, op, "GET", "/api/v1/test/whoami", nil)
	req.Header.Set("Origin", "http://evil.test")
	wantStatus(t, e.send(t, req), 200)
}

func TestMustChangePasswordGate(t *testing.T) {
	e := newEnv(t)
	registerTestRoutes(e)
	a := e.actor(t, auth.RoleOperator)
	u, err := e.st.UserByID(context.Background(), a.id)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.SetUserPassword(context.Background(), a.id, u.PasswordHash, true); err != nil {
		t.Fatal(err)
	}

	wantError(t, e.do(t, a, "GET", "/api/v1/test/whoami", nil), 403, "password_change_required")
	wantError(t, e.do(t, a, "POST", "/api/v1/test/op", nil), 403, "password_change_required")
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/v1/me"}, {"POST", "/api/v1/me/password"}, {"POST", "/api/v1/auth/logout"},
	} {
		req := httptest.NewRequest(c.method, c.path, nil)
		if !allowedBeforePasswordChange(req) {
			t.Errorf("%s %s must stay reachable", c.method, c.path)
		}
	}
	if allowedBeforePasswordChange(httptest.NewRequest("PATCH", "/api/v1/me", nil)) {
		t.Error("PATCH /api/v1/me must be blocked")
	}
}

func TestSessionRenewalResendsCookie(t *testing.T) {
	e := newEnv(t)
	registerTestRoutes(e)
	a := e.actor(t, auth.RoleViewer)

	rec := e.do(t, a, "GET", "/api/v1/test/whoami", nil)
	if sessionCookie(rec) != nil {
		t.Fatal("cookie re-sent although the session is fresh")
	}
	e.clk.Advance(4 * 24 * time.Hour) // 3 days left: below half of 7 days
	rec = e.do(t, a, "GET", "/api/v1/test/whoami", nil)
	c := sessionCookie(rec)
	if c == nil {
		t.Fatal("cookie not re-sent on renewal")
	}
	if c.Value != a.cookie || c.MaxAge != 7*24*3600 || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Secure {
		t.Fatalf("cookie = %+v", c)
	}
	e.clk.Advance(6 * 24 * time.Hour) // would have expired without the renewal
	wantStatus(t, e.do(t, a, "GET", "/api/v1/test/whoami", nil), 200)
}

// The root handler of ovp-hub has already applied trusted_proxies to
// r.RemoteAddr; this package must use it as is and ignore X-Forwarded-For.
func TestClientIPIsRemoteAddr(t *testing.T) {
	e := newEnv(t)
	registerTestRoutes(e)
	a := e.actor(t, auth.RoleViewer)

	req := e.newReq(t, a, "GET", "/api/v1/test/whoami", nil)
	req.RemoteAddr = "198.51.100.7:5555"
	req.Header.Set("X-Forwarded-For", "1.1.1.1")
	rec := e.send(t, req)
	wantStatus(t, rec, 200)
	if got := decode[map[string]string](t, rec)["ip"]; got != "198.51.100.7" {
		t.Fatalf("ip = %s; want 198.51.100.7", got)
	}

	req = e.newReq(t, a, "GET", "/api/v1/test/whoami", nil)
	req.RemoteAddr = "[2001:db8::1]:5555"
	if got := decode[map[string]string](t, e.send(t, req))["ip"]; got != "2001:db8::1" {
		t.Fatalf("IPv6 ip = %s", got)
	}
}

// X-Forwarded-Proto counts only when the request's direct peer is a trusted
// proxy; the decision is made per request, before RemoteAddr is rewritten.
func TestIsHTTPS(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("fd00::/8")}
	cases := []struct {
		name    string
		target  string // an https:// target makes httptest set r.TLS
		peer    string
		proto   string
		trusted []netip.Prefix
		want    bool
	}{
		{"plain HTTP, no proxies configured", "http://hub.test/", "198.51.100.7:5555", "", nil, false},
		{"direct TLS", "https://hub.test/", "198.51.100.7:5555", "", nil, true},
		{"direct TLS wins over a forwarded http", "https://hub.test/", "10.0.0.2:5555", "http", trusted, true},
		{"header without any trusted proxy configured", "http://hub.test/", "10.0.0.2:5555", "https", nil, false},
		{"trusted proxy forwards https", "http://hub.test/", "10.0.0.2:5555", "https", trusted, true},
		{"trusted proxy, header in another case", "http://hub.test/", "10.0.0.2:5555", "HTTPS", trusted, true},
		{"trusted IPv6 proxy forwards https", "http://hub.test/", "[fd00::2]:5555", "https", trusted, true},
		{"trusted IPv4-mapped proxy forwards https", "http://hub.test/", "[::ffff:10.0.0.2]:5555", "https", trusted, true},
		{"trusted proxy forwards http", "http://hub.test/", "10.0.0.2:5555", "http", trusted, false},
		{"trusted proxy without the header", "http://hub.test/", "10.0.0.2:5555", "", trusted, false},
		{"proxies configured, but this request comes directly from an untrusted peer", "http://hub.test/", "198.51.100.7:5555", "https", trusted, false},
		{"unparsable peer address", "http://hub.test/", "garbage", "https", trusted, false},
	}
	for _, c := range cases {
		req := httptest.NewRequest("GET", c.target, nil)
		req.RemoteAddr = c.peer
		if c.proto != "" {
			req.Header.Set("X-Forwarded-Proto", c.proto)
		}
		if got := IsHTTPS(NoteForwardedProto(req, c.trusted)); got != c.want {
			t.Errorf("%s: IsHTTPS = %v; want %v", c.name, got, c.want)
		}
	}

	// Without the middleware's note the header alone never counts.
	req := httptest.NewRequest("GET", "http://hub.test/", nil)
	req.RemoteAddr = "10.0.0.2:5555"
	req.Header.Set("X-Forwarded-Proto", "https")
	if IsHTTPS(req) {
		t.Error("IsHTTPS read X-Forwarded-Proto itself")
	}
}

// The session cookie is Secure exactly when IsHTTPS says so.
func TestSessionCookieSecureFlag(t *testing.T) {
	e := newEnv(t)
	e.srv.handlePublic("POST /api/v1/test/cookie", func(w http.ResponseWriter, r *http.Request) error {
		e.srv.setSessionCookie(w, r, "sid")
		return nil
	})
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	for peer, want := range map[string]bool{"10.0.0.2:5555": true, "198.51.100.7:5555": false} {
		req := e.newReq(t, nil, "POST", "/api/v1/test/cookie", nil)
		req.RemoteAddr = peer
		req.Header.Set("X-Forwarded-Proto", "https")
		rec := e.send(t, NoteForwardedProto(req, trusted))
		c := sessionCookie(rec)
		if c == nil || c.Secure != want {
			t.Errorf("peer %s: cookie = %+v; want Secure=%v", peer, c, want)
		}
	}
}

// StartSession is the one way a browser session is handed out: session row
// with the client's address and User-Agent, cookie, audit entry "login.success".
func TestStartSession(t *testing.T) {
	e := newEnv(t)
	registerTestRoutes(e)
	a := e.actor(t, auth.RoleViewer)
	var target int64
	e.srv.handlePublic("POST /api/v1/test/start", func(w http.ResponseWriter, r *http.Request) error {
		return e.srv.StartSession(w, r, target)
	})

	for _, overTLS := range []bool{false, true} {
		target = a.id
		e.clk.Advance(time.Minute)
		req := e.newReq(t, nil, "POST", "/api/v1/test/start", nil)
		req.RemoteAddr = "198.51.100.23:6000"
		req.Header.Set("User-Agent", "start-session-test")
		if overTLS {
			req.TLS = &tls.ConnectionState{}
		}
		rec := e.send(t, req)
		wantStatus(t, rec, 200)
		c := sessionCookie(rec)
		if c == nil || len(c.Value) != 43 || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode ||
			c.MaxAge != int(auth.SessionTTL.Seconds()) || c.Secure != overTLS {
			t.Fatalf("TLS %v: cookie = %+v", overTLS, c)
		}
		se, err := e.st.SessionByHash(context.Background(), auth.HashSessionID(c.Value))
		if err != nil || se.UserID != a.id || se.IP != "198.51.100.23" || se.UserAgent != "start-session-test" ||
			se.CreatedAt != e.clk.Now().UnixMilli() {
			t.Fatalf("TLS %v: session row = %+v, %v", overTLS, se, err)
		}
		e.wantAudit(t, "login.success", fmt.Sprintf("user:%d", a.id), a.name)
		if got := e.lastAudit(t); got.UserID == nil || *got.UserID != a.id || got.IP != "198.51.100.23" {
			t.Fatalf("TLS %v: audit entry = %+v", overTLS, got)
		}
		// The cookie is a working session.
		me := decode[map[string]string](t, e.do(t, &actor{cookie: c.Value}, "GET", "/api/v1/test/whoami", nil))
		if me["user"] != a.name {
			t.Fatalf("TLS %v: whoami = %v", overTLS, me)
		}
	}

	// An unknown user gets no session, no cookie and no audit entry.
	target = 9999
	before := e.auditCount(t)
	rec := e.do(t, nil, "POST", "/api/v1/test/start", nil)
	wantError(t, rec, 404, "not_found")
	if sessionCookie(rec) != nil || e.auditCount(t) != before {
		t.Fatalf("unknown user: cookie %+v, audit entries %d -> %d", sessionCookie(rec), before, e.auditCount(t))
	}
}

func TestHandlePublic(t *testing.T) {
	bare := newBareEnv(t)
	register := func(e *env) {
		e.srv.HandlePublic("POST /api/v1/test/public", func(w http.ResponseWriter, r *http.Request) {
			if _, ok := auth.FromContext(r.Context()); ok {
				t.Error("a public route received a principal")
			}
			WriteJSON(w, http.StatusOK, map[string]bool{"public": true})
		})
	}
	register(bare)
	// Before the first user exists the setup gate still applies under /api/v1/.
	wantError(t, bare.do(t, nil, "POST", "/api/v1/test/public", nil), 409, "setup_required")

	e := newEnv(t)
	register(e)
	req := e.newReq(t, nil, "POST", "/api/v1/test/public", nil)
	req.Header.Del("Origin") // no CSRF rule on public routes
	req.Header.Del("Content-Type")
	before := e.auditCount(t)
	rec := e.send(t, req)
	wantStatus(t, rec, 200)
	if !decode[map[string]bool](t, rec)["public"] {
		t.Fatalf("body = %s", rec.Body.String())
	}
	if e.auditCount(t) != before {
		t.Error("a public route was audited automatically")
	}
	found := false
	for _, rt := range e.srv.Routes() {
		if rt.Pattern == "POST /api/v1/test/public" {
			found = rt.Public && rt.Min == ""
		}
	}
	if !found {
		t.Errorf("Routes() does not list the route as public: %+v", e.srv.Routes())
	}
}

func TestErrorRendering(t *testing.T) {
	e := newEnv(t)
	registerTestRoutes(e)
	a := e.actor(t, auth.RoleViewer)
	wantError(t, e.do(t, a, "POST", "/api/v1/test/fail?kind=notfound", nil), 404, "not_found")
	wantError(t, e.do(t, a, "POST", "/api/v1/test/fail?kind=conflict", nil), 409, "conflict")
	wantError(t, e.do(t, a, "POST", "/api/v1/test/fail?kind=api", nil), 418, "teapot")
	rec := e.do(t, a, "POST", "/api/v1/test/fail", nil)
	wantError(t, rec, 500, "internal")
	if strings.Contains(rec.Body.String(), "secret detail") {
		t.Fatal("internal error details leaked to the client")
	}
	if got := rec.Header().Get("Retry-After"); got != "" {
		t.Errorf("Retry-After = %q on a 500", got)
	}

	// A lockout surfacing from any handler is 429 "locked" with Retry-After
	// in whole seconds from the server clock, rounded up, at least 1.
	for kind, want := range map[string]string{"locked": "91", "locked-exact": "900", "locked-past": "1"} {
		rec := e.do(t, a, "POST", "/api/v1/test/fail?kind="+kind, nil)
		wantError(t, rec, 429, "locked")
		if got := rec.Header().Get("Retry-After"); got != want {
			t.Errorf("%s: Retry-After = %q; want %q", kind, got, want)
		}
	}
	rec = e.do(t, a, "POST", "/api/v1/test/fail?kind=lastadmin", nil)
	wantError(t, rec, 409, "last_admin")
	if strings.Contains(rec.Body.String(), "demote user") {
		t.Fatal("wrapped error text leaked to the client")
	}
}

func TestRetryAfterSeconds(t *testing.T) {
	now := time.UnixMilli(1_790_000_000_000)
	for d, want := range map[time.Duration]int64{
		-time.Hour: 1, 0: 1, time.Nanosecond: 1, time.Second: 1,
		time.Second + time.Nanosecond: 2, 15 * time.Minute: 900,
	} {
		if got := retryAfterSeconds(now.Add(d), now); got != want {
			t.Errorf("retryAfterSeconds(now%+v) = %d; want %d", d, got, want)
		}
	}
	if got := retryAfterSeconds(time.Time{}, now); got != 1 {
		t.Errorf("zero Until = %d; want 1", got)
	}
}

// A client that disconnects as its change completes must not be able to
// suppress the audit entry: the write ignores the request's cancellation.
func TestAuditSurvivesClientDisconnect(t *testing.T) {
	e := newEnv(t)
	op := e.actor(t, auth.RoleOperator)
	var cancel context.CancelFunc
	e.srv.Handle("POST /api/v1/test/drop", auth.RoleOperator, func(w http.ResponseWriter, r *http.Request) error {
		cancel() // what net/http does when the client goes away
		if r.URL.Query().Get("explicit") != "" {
			e.srv.Audit(r, "thing.delete", "thing:7", nil)
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
	send := func(path string) {
		t.Helper()
		var ctx context.Context
		ctx, cancel = context.WithCancel(context.Background())
		defer cancel()
		req := e.newReq(t, op, "POST", path, nil).WithContext(ctx)
		wantStatus(t, e.send(t, req), 204)
	}

	send("/api/v1/test/drop")
	e.wantAudit(t, "http.post", "/api/v1/test/drop", op.name)

	send("/api/v1/test/drop?explicit=1")
	e.wantAudit(t, "thing.delete", "thing:7", op.name)
}

func TestDecodeJSON(t *testing.T) {
	e := newEnv(t)
	registerTestRoutes(e)
	post := func(contentType, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", testOrigin+"/api/v1/test/decode", strings.NewReader(body))
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		return e.send(t, req)
	}
	wantStatus(t, post("application/json", `{"name":"a"}`), 200)
	wantStatus(t, post("application/json; charset=utf-8", `{"name":"a"}`), 200)
	wantError(t, post("", `{"name":"a"}`), 415, "unsupported_media_type")
	wantError(t, post("text/plain", `{"name":"a"}`), 415, "unsupported_media_type")
	wantError(t, post("application/json", `{"name":"a","extra":1}`), 400, "bad_request")
	wantError(t, post("application/json", `{"name":`), 400, "bad_request")
	wantError(t, post("application/json", ``), 400, "bad_request")
	wantError(t, post("application/json", `{"name":"a"} {"name":"b"}`), 400, "bad_request")
	wantError(t, post("application/json", `{"name":"`+strings.Repeat("x", 1<<20)+`"}`), 413, "too_large")
}

func TestAuditExplicitAndAutomatic(t *testing.T) {
	e := newEnv(t)
	registerTestRoutes(e)
	op := e.actor(t, auth.RoleOperator)

	req := e.newReq(t, op, "POST", "/api/v1/test/audited", nil)
	req.RemoteAddr = "198.51.100.7:1234"
	wantStatus(t, e.send(t, req), 204)
	got := e.lastAudit(t)
	if got.Action != "thing.create" || got.Target != "thing:9" || got.Username != op.name ||
		got.UserID == nil || *got.UserID != op.id || got.IP != "198.51.100.7" ||
		got.Detail != `{"name":"x"}` || got.At != e.clk.Now().UnixMilli() {
		t.Fatalf("audit entry = %+v", got)
	}
	if n := e.auditCount(t); n != 1 {
		t.Fatalf("%d audit entries after an explicitly audited request; want 1", n)
	}

	// A handler that forgets to audit a change is covered by Handle.
	wantStatus(t, e.do(t, op, "POST", "/api/v1/test/op", nil), 204)
	e.wantAudit(t, "http.post", "/api/v1/test/op", op.name)

	// Reads, failures and rejected requests leave no trace.
	before := e.auditCount(t)
	e.do(t, op, "GET", "/api/v1/test/whoami", nil)
	e.do(t, op, "POST", "/api/v1/test/fail", nil)
	e.do(t, e.actor(t, auth.RoleViewer), "POST", "/api/v1/test/op", nil)
	if n := e.auditCount(t); n != before {
		t.Fatalf("audit log grew by %d for requests that changed nothing", n-before)
	}
}

func TestRoutesAndHandleValidation(t *testing.T) {
	e := newEnv(t)
	e.srv.Handle("GET /api/v1/test/x", auth.RoleAdmin, func(w http.ResponseWriter, r *http.Request) error { return nil })
	var found bool
	for _, rt := range e.srv.Routes() {
		if rt.Pattern == "GET /api/v1/test/x" {
			found = rt.Min == auth.RoleAdmin && !rt.Public
		}
	}
	if !found {
		t.Fatal("Routes() does not list the route registered through Handle")
	}
	defer func() {
		if recover() == nil {
			t.Fatal("Handle accepted an invalid role")
		}
	}()
	e.srv.Handle("GET /api/v1/test/y", auth.Role("root"), func(w http.ResponseWriter, r *http.Request) error { return nil })
}

func TestParamHelpers(t *testing.T) {
	req := func(q string) *http.Request { return httptest.NewRequest("GET", "/x?"+q, nil) }

	if l, c, err := pageParams(req("")); err != nil || l != 50 || c != "" {
		t.Errorf("defaults = %d %q %v", l, c, err)
	}
	if l, c, err := pageParams(req("limit=200&cursor=abc")); err != nil || l != 200 || c != "abc" {
		t.Errorf("explicit = %d %q %v", l, c, err)
	}
	for _, bad := range []string{"limit=0", "limit=201", "limit=x"} {
		if _, _, err := pageParams(req(bad)); err == nil {
			t.Errorf("pageParams(%s) accepted", bad)
		}
	}

	const now = int64(1_790_000_000_000)
	if f, to, err := rangeParams(req(""), now); err != nil || to != now || f != now-3600_000 {
		t.Errorf("default range = %d..%d %v", f, to, err)
	}
	if f, to, err := rangeParams(req("from=1000&to=5000"), now); err != nil || f != 1000 || to != 5000 {
		t.Errorf("explicit range = %d..%d %v", f, to, err)
	}
	for _, bad := range []string{"from=5000&to=1000", "from=5&to=5", "from=x", "to=x", "from=-5&to=10"} {
		if _, _, err := rangeParams(req(bad), now); err == nil {
			t.Errorf("rangeParams(%s) accepted", bad)
		}
	}
}
