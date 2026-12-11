package api

import (
	"context"
	"crypto/tls"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
)

// tlsState marks a request as having arrived over TLS.
var tlsState = tls.ConnectionState{}

func TestSetupFlow(t *testing.T) {
	e := newBareEnv(t)
	code := e.prepareSetup(t)

	rec := e.do(t, nil, "GET", "/api/v1/setup", nil)
	wantStatus(t, rec, 200)
	if !decode[map[string]bool](t, rec)["required"] {
		t.Fatal("required = false on an empty database")
	}
	wantError(t, e.do(t, nil, "POST", "/api/v1/auth/login", map[string]string{"username": "a", "password": "b"}), 409, "setup_required")

	for name, body := range map[string]map[string]string{
		"short password": {"username": "root", "password": "too-short", "setup_code": code},
		"bad username":   {"username": "no spaces", "password": testPassword, "setup_code": code},
		"empty username": {"username": "", "password": testPassword, "setup_code": code},
		"bad locale":     {"username": "root", "password": testPassword, "locale": "fr", "setup_code": code},
	} {
		if rec := e.do(t, nil, "POST", "/api/v1/setup", body); rec.Code != 400 {
			t.Errorf("%s: status = %d; want 400", name, rec.Code)
		}
	}
	// The audit log names the hub, its agents and the CLI "system", "agent" and "cli".
	for _, name := range []string{"agent", "system", "cli", "System", "AGENT", "Cli"} {
		wantError(t, e.do(t, nil, "POST", "/api/v1/setup", map[string]string{"username": name, "password": testPassword, "setup_code": code}), 400, "bad_request")
	}

	rec = e.do(t, nil, "POST", "/api/v1/setup", map[string]string{"username": "root", "password": testPassword, "locale": "zh-CN", "setup_code": code})
	wantStatus(t, rec, 201)
	u := decode[userJSON](t, rec)
	if u.Username != "root" || u.Role != "admin" || u.Locale != "zh-CN" || u.TOTPEnabled || u.MustChangePassword || u.Disabled || u.CreatedAt != e.clk.Now().UnixMilli() {
		t.Fatalf("user = %+v", u)
	}
	c := sessionCookie(rec)
	if c == nil || len(c.Value) != 43 || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.MaxAge != 7*24*3600 {
		t.Fatalf("session cookie = %+v", c)
	}
	e.wantAudit(t, "setup.create_admin", "user:1", "root")
	// The session came from StartSession, which audited the sign-in first.
	var firstAction, firstTarget string
	if err := e.st.Reader().QueryRow(`SELECT action, target FROM audit_log ORDER BY id LIMIT 1`).Scan(&firstAction, &firstTarget); err != nil ||
		firstAction != "login.success" || firstTarget != "user:1" || e.auditCount(t) != 2 {
		t.Fatalf("first audit entry = %s %s (%v), %d entries; want login.success user:1 and 2 entries", firstAction, firstTarget, err, e.auditCount(t))
	}

	// The wizard signed us in.
	rec = e.do(t, &actor{cookie: c.Value}, "GET", "/api/v1/me", nil)
	wantStatus(t, rec, 200)

	rec = e.do(t, nil, "GET", "/api/v1/setup", nil)
	if decode[map[string]bool](t, rec)["required"] {
		t.Fatal("required = true after setup")
	}
	wantError(t, e.do(t, nil, "POST", "/api/v1/setup", map[string]string{"username": "evil", "password": testPassword, "setup_code": code}), 409, "already_initialized")
	if n, _ := e.st.CountUsers(context.Background()); n != 1 {
		t.Fatalf("%d users after a second setup attempt", n)
	}
}

func TestLoginAndLogout(t *testing.T) {
	e := newEnv(t)

	wantError(t, e.do(t, nil, "POST", "/api/v1/auth/login", map[string]string{"username": "root", "password": "wrong-password"}), 401, "invalid_credentials")
	e.wantAudit(t, "login.fail", "user:root", "root")
	wantError(t, e.do(t, nil, "POST", "/api/v1/auth/login", map[string]string{"username": "ghost", "password": testPassword}), 401, "invalid_credentials")

	rec := e.do(t, nil, "POST", "/api/v1/auth/login", map[string]string{"username": " root ", "password": testPassword})
	wantStatus(t, rec, 200)
	if u := decode[userJSON](t, rec); u.Username != "root" || u.Role != "admin" {
		t.Fatalf("user = %+v", u)
	}
	c := sessionCookie(rec)
	if c == nil || c.Secure {
		t.Fatalf("cookie = %+v (Secure must be off over plain HTTP)", c)
	}
	e.wantAudit(t, "login.success", "user:1", "root")
	me := &actor{cookie: c.Value}
	wantStatus(t, e.do(t, me, "GET", "/api/v1/me", nil), 200)

	rec = e.do(t, me, "POST", "/api/v1/auth/logout", nil)
	wantStatus(t, rec, 204)
	if c := sessionCookie(rec); c == nil || c.MaxAge >= 0 {
		t.Fatalf("logout did not clear the cookie: %+v", c)
	}
	e.wantAudit(t, "logout", "user:1", "root")
	wantError(t, e.do(t, me, "GET", "/api/v1/me", nil), 401, "unauthorized")

	// Logging out with an API token is a no-op that still answers 204.
	wantStatus(t, e.do(t, e.tokenActor(t, auth.RoleViewer, "write"), "POST", "/api/v1/auth/logout", nil), 204)
}

func TestLoginSetsSecureCookieOverTLS(t *testing.T) {
	e := newEnv(t)
	req := e.newReq(t, nil, "POST", "/api/v1/auth/login", map[string]string{"username": "root", "password": testPassword})
	req.TLS = &tlsState
	rec := e.send(t, req)
	wantStatus(t, rec, 200)
	if c := sessionCookie(rec); c == nil || !c.Secure {
		t.Fatalf("cookie = %+v; want Secure over TLS", c)
	}
}

func TestLoginLockoutRaisesSecurityEvent(t *testing.T) {
	e := newEnv(t)
	var events [][2]string
	e.srv.OnSecurity(func(title, body string) { events = append(events, [2]string{title, body}) })

	bad := map[string]string{"username": "root", "password": "wrong-password"}
	for i := 0; i < 4; i++ {
		wantError(t, e.do(t, nil, "POST", "/api/v1/auth/login", bad), 401, "invalid_credentials")
	}
	rec := e.do(t, nil, "POST", "/api/v1/auth/login", bad)
	wantError(t, rec, 429, "locked")
	if got := rec.Header().Get("Retry-After"); got != "900" {
		t.Fatalf("Retry-After = %q; want 900", got)
	}
	e.wantAudit(t, "login.locked", "user:root", "root")
	if len(events) != 1 || !strings.Contains(events[0][0], "Login locked") || !strings.Contains(events[0][1], "root") {
		t.Fatalf("security events = %+v", events)
	}

	// The right password does not help while locked, and no second event fires.
	rec = e.do(t, nil, "POST", "/api/v1/auth/login", map[string]string{"username": "root", "password": testPassword})
	wantError(t, rec, 429, "locked")
	if len(events) != 1 {
		t.Fatalf("%d security events; want 1", len(events))
	}
	e.clk.Advance(10 * time.Minute)
	rec = e.do(t, nil, "POST", "/api/v1/auth/login", bad)
	if got := rec.Header().Get("Retry-After"); got != "300" {
		t.Fatalf("Retry-After after 10 minutes = %q; want 300", got)
	}
	e.clk.Advance(5 * time.Minute)
	wantStatus(t, e.do(t, nil, "POST", "/api/v1/auth/login", map[string]string{"username": "root", "password": testPassword}), 200)
}

func TestLoginWithTOTP(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	secretB32, _, err := e.srv.auth.BeginTOTP(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	code, _ := auth.TOTPCode(secretB32, e.clk.Now())
	recovery, err := e.srv.auth.ConfirmTOTP(ctx, 1, code)
	if err != nil {
		t.Fatal(err)
	}

	login := func(totp string) map[string]string {
		m := map[string]string{"username": "root", "password": testPassword}
		if totp != "" {
			m["totp"] = totp
		}
		return m
	}
	before := e.auditCount(t)
	wantError(t, e.do(t, nil, "POST", "/api/v1/auth/login", login("")), 401, "totp_required")
	if e.auditCount(t) != before {
		t.Fatal("totp_required must not be audited as a failure")
	}
	wantError(t, e.do(t, nil, "POST", "/api/v1/auth/login", login(e.wrongTOTP(t, secretB32))), 401, "invalid_totp")
	e.wantAudit(t, "login.fail", "user:root", "root")

	// The confirming code is used up (a code works once); the next step's works.
	wantError(t, e.do(t, nil, "POST", "/api/v1/auth/login", login(code)), 401, "invalid_totp")
	e.clk.Advance(30 * time.Second)
	code, _ = auth.TOTPCode(secretB32, e.clk.Now())
	rec := e.do(t, nil, "POST", "/api/v1/auth/login", login(code))
	wantStatus(t, rec, 200)
	if !decode[userJSON](t, rec).TOTPEnabled {
		t.Fatal("totp_enabled = false")
	}
	wantStatus(t, e.do(t, nil, "POST", "/api/v1/auth/login", login(recovery[0])), 200)
	wantError(t, e.do(t, nil, "POST", "/api/v1/auth/login", login(recovery[0])), 401, "invalid_totp")
}

// hasBidi reports whether s holds a bidi control character.
func hasBidi(s string) bool {
	return strings.ContainsAny(s, "\u202A\u202B\u202C\u202D\u202E\u2066\u2067\u2068\u2069")
}

// The user name a visitor types reaches the audit log and the lockout
// notification without bidi controls, which could disguise it there.
func TestAttackerChosenNamesDropBidiControls(t *testing.T) {
	e := newEnv(t)
	var events [][2]string
	e.srv.OnSecurity(func(title, body string) { events = append(events, [2]string{title, body}) })
	bad := map[string]string{"username": "mal\u202Eory\x07", "password": "wrong-password"}

	wantError(t, e.do(t, nil, "POST", "/api/v1/auth/login", bad), 401, "invalid_credentials")
	e.wantAudit(t, "login.fail", "user:malory", "malory")
	for i := 1; i < auth.LoginMaxFailures; i++ {
		e.do(t, nil, "POST", "/api/v1/auth/login", bad)
	}
	e.wantAudit(t, "login.locked", "user:malory", "malory")
	if len(events) != 1 || hasBidi(events[0][1]) || !strings.Contains(events[0][1], "User name: malory\n") {
		t.Fatalf("security events = %q; want the name without bidi controls", events)
	}

	b := newBareEnv(t)
	b.prepareSetup(t)
	wantError(t, b.do(t, nil, "POST", "/api/v1/setup", map[string]string{"username": bad["username"], "password": testPassword, "setup_code": "wrong"}), 400, "invalid_setup_code")
	b.wantAudit(t, "setup.fail", "setup", "malory")
}
