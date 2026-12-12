package sso

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

type flowFixture struct {
	e   *hubtest.Env
	svc *Service
	idp *testIDP
}

// newFlowFixture enables OIDC against a fresh test provider. mut may adjust the settings.
func newFlowFixture(t *testing.T, mut func(*Settings)) *flowFixture {
	t.Helper()
	var idp *testIDP
	e, svc := newFixture(t, hubtest.Origin, func(o *Options) {
		idp = newTestIDP(t, o.Clock)
		o.HTTPClient = idp.srv.Client()
	})
	cfg := Settings{Enabled: true, Issuer: idp.Issuer(), ClientID: idp.clientID, ClientSecret: idp.clientSecret}
	if mut != nil {
		mut(&cfg)
	}
	if err := svc.Save(context.Background(), cfg); err != nil {
		t.Fatalf("save settings: %v", err)
	}
	return &flowFixture{e: e, svc: svc, idp: idp}
}

// key is the stored subject of sub at the fixture's provider (D21).
func (f *flowFixture) key(sub string) string { return subjectKey(f.idp.Issuer(), sub) }

// redirectTo asserts a 302 and parses Location. It takes the status and the
// header so that it works for both hubtest.Response and httptest.ResponseRecorder.
func redirectTo(t *testing.T, status int, h http.Header) *url.URL {
	t.Helper()
	if status != http.StatusFound {
		t.Fatalf("status = %d, want 302 (Location %q)", status, h.Get("Location"))
	}
	u, err := url.Parse(h.Get("Location"))
	if err != nil {
		t.Fatalf("Location: %v", err)
	}
	return u
}

// start requests /start without credentials. Do checks the response against openapi.yaml.
func (f *flowFixture) start(t *testing.T) (string, *http.Cookie) {
	t.Helper()
	return f.startPath(t, "/api/v1/auth/oidc/start")
}

func (f *flowFixture) startPath(t *testing.T, path string) (string, *http.Cookie) {
	t.Helper()
	resp := f.e.Do(hubtest.Anonymous, http.MethodGet, path, nil)
	loc := redirectTo(t, resp.Status, resp.Header)
	ck := findCookie(resp.Header, flowCookieName)
	if ck == nil {
		t.Fatal("start did not set the flow cookie")
	}
	return loc.String(), ck
}

// callback plays the provider's redirect back to the hub, with the flow cookie
// the browser would send (nil sends none) and any other cookies.
func (f *flowFixture) callback(t *testing.T, q url.Values, flowCookie *http.Cookie, more ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	return browse(t, f.e, http.MethodGet, "/api/v1/auth/oidc/callback?"+q.Encode(), nil, append([]*http.Cookie{flowCookie}, more...)...)
}

// login runs a whole sign-in: start, the provider's login page, callback.
func (f *flowFixture) login(t *testing.T) *httptest.ResponseRecorder {
	t.Helper()
	authURL, ck := f.start(t)
	code, state := f.idp.Authorize(authURL)
	return f.callback(t, url.Values{"code": {code}, "state": {state}}, ck)
}

func (f *flowFixture) linkedUsers(t *testing.T) int {
	t.Helper()
	var n int
	if err := f.e.Store.Reader().QueryRow(`SELECT COUNT(*) FROM users WHERE oidc_subject <> ''`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (f *flowFixture) audits(t *testing.T, action string) int {
	t.Helper()
	if err := f.e.Store.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := f.e.Store.Reader().QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = ?`, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// wantLoginError asserts a failed sign-in: redirect to /login with the code and no session.
func wantLoginError(t *testing.T, status int, h http.Header, code string) {
	t.Helper()
	u := redirectTo(t, status, h)
	if u.Scheme+"://"+u.Host+u.Path != hubtest.Origin+"/login" || u.Query().Get("oidc_error") != code {
		t.Fatalf("Location = %s, want %s/login?oidc_error=%s", u, hubtest.Origin, code)
	}
	if sessionCookie(h) != nil {
		t.Fatal("a session was created on a failed sign-in")
	}
}

func TestOIDC_StartRedirectsWithPKCEStateNonce(t *testing.T) {
	f := newFlowFixture(t, func(s *Settings) { s.Scopes = "openid email" })
	authURL, ck := f.start(t)
	u, _ := url.Parse(authURL)
	q := u.Query()
	if !strings.HasPrefix(authURL, f.idp.Issuer()+"/authorize?") {
		t.Fatalf("auth URL = %s", authURL)
	}
	if q.Get("redirect_uri") != hubtest.Origin+"/api/v1/auth/oidc/callback" {
		t.Fatalf("redirect_uri = %q", q.Get("redirect_uri"))
	}
	if q.Get("scope") != "openid email" || q.Get("code_challenge_method") != "S256" ||
		len(q.Get("code_challenge")) != 43 || q.Get("client_id") != "ovp" {
		t.Fatalf("query = %v", q)
	}
	flow, err := f.svc.openFlow(ck.Value)
	if err != nil {
		t.Fatal(err)
	}
	if flow.State != q.Get("state") || flow.Nonce != q.Get("nonce") || flow.LinkUser != 0 {
		t.Fatalf("cookie and URL disagree: %+v vs %v", flow, q)
	}
	if strings.Contains(authURL, flow.Verifier) {
		t.Fatal("the PKCE verifier leaked into the authorization URL")
	}
	// hubtest sends plain-HTTP requests, so api.IsHTTPS is false and the cookie is not Secure.
	if ck.Secure || !ck.HttpOnly || ck.SameSite != http.SameSiteLaxMode || ck.Path != flowCookiePath {
		t.Fatalf("flow cookie = %+v", ck)
	}
}

func TestOIDC_FullFlow_AutoCreateAndRoleSync(t *testing.T) {
	ctx := context.Background()
	f := newFlowFixture(t, func(s *Settings) {
		s.AutoCreate = true
		s.DefaultRole = "viewer"
		s.RoleClaim = "groups"
		s.RoleMap = map[string]string{"ovp-ops": "operator", "ovp-admins": "admin"}
	})
	f.idp.Configure(func(p *testIDP) { p.Claims["groups"] = []any{"staff", "ovp-ops"} })
	loginsBefore := f.audits(t, "login.success")

	rec := f.login(t)
	if u := redirectTo(t, rec.Code, rec.Header()); u.String() != hubtest.Origin+"/" {
		t.Fatalf("Location = %s, want %s/", u, hubtest.Origin)
	}
	sess := sessionCookie(rec.Header())
	if sess == nil {
		t.Fatal("no ovp_session cookie after a successful sign-in")
	}
	if c := findCookie(rec.Header(), flowCookieName); c == nil || c.MaxAge >= 0 {
		t.Fatalf("flow cookie not cleared: %+v", c)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q", got)
	}

	u, err := f.e.Store.UserByOIDCSubject(ctx, f.key("sub-alice"))
	if err != nil || u.Username != "alice" || u.Role != "operator" || u.HasPassword {
		t.Fatalf("created user = %+v, %v", u, err)
	}
	// D21: the bare sub is not a key.
	if _, err := f.e.Store.UserByOIDCSubject(ctx, "sub-alice"); err == nil {
		t.Fatal("the bare sub was stored as the subject")
	}

	// The session works on a phase-1 route.
	me := browse(t, f.e, http.MethodGet, "/api/v1/me", nil, sess)
	if me.Code != http.StatusOK || !strings.Contains(me.Body.String(), `"alice"`) {
		t.Fatalf("/me with the new session = %d %s", me.Code, me.Body)
	}

	// Second sign-in: same user, role follows the claim.
	f.idp.Configure(func(p *testIDP) { p.Claims["groups"] = []any{"ovp-admins"} })
	if rec := f.login(t); sessionCookie(rec.Header()) == nil {
		t.Fatalf("second sign-in failed: %s", rec.Header().Get("Location"))
	}
	if n := f.linkedUsers(t); n != 1 {
		t.Fatalf("linked users = %d, want 1", n)
	}
	u, _ = f.e.Store.UserByOIDCSubject(ctx, f.key("sub-alice"))
	if u.Role != "admin" {
		t.Fatalf("role after sync = %q, want admin", u.Role)
	}

	// D23: removed from the mapped groups, the user falls back to default_role.
	f.idp.Configure(func(p *testIDP) { p.Claims["groups"] = []any{"staff"} })
	if rec := f.login(t); sessionCookie(rec.Header()) == nil {
		t.Fatalf("third sign-in failed: %s", rec.Header().Get("Location"))
	}
	u, _ = f.e.Store.UserByOIDCSubject(ctx, f.key("sub-alice"))
	if u.Role != "viewer" {
		t.Fatalf("role after leaving the admin group = %q, want viewer (default_role)", u.Role)
	}

	if n := f.audits(t, "login.oidc"); n != 3 {
		t.Fatalf("login.oidc audit rows = %d, want 3", n)
	}
	// Sessions come from (*api.Server).StartSession, which audits login.success.
	if n := f.audits(t, "login.success") - loginsBefore; n != 3 {
		t.Fatalf("new login.success audit rows = %d, want 3", n)
	}
	if n := f.audits(t, "user.oidc_create"); n != 1 {
		t.Fatalf("user.oidc_create audit rows = %d, want 1", n)
	}
	if n := f.audits(t, "user.oidc_role"); n != 2 {
		t.Fatalf("user.oidc_role audit rows = %d, want 2", n)
	}
	// The OIDC rows name the user as actor and "user:<id>" as target (A5-3).
	var bad int
	if err := f.e.Store.Reader().QueryRow(`SELECT COUNT(*) FROM audit_log
		WHERE action IN ('login.oidc', 'user.oidc_create', 'user.oidc_role')
		  AND (user_id IS NOT ? OR username <> 'alice' OR target <> ?)`, u.ID, userTarget(u.ID)).Scan(&bad); err != nil {
		t.Fatal(err)
	}
	if bad != 0 {
		t.Fatalf("%d OIDC audit rows are not attributed to alice", bad)
	}
}

func TestOIDC_AutoCreateUsesDefaultRole(t *testing.T) {
	f := newFlowFixture(t, func(s *Settings) { s.AutoCreate = true; s.DefaultRole = "operator" })
	if rec := f.login(t); sessionCookie(rec.Header()) == nil {
		t.Fatal("sign-in failed")
	}
	u, err := f.e.Store.UserByOIDCSubject(context.Background(), f.key("sub-alice"))
	if err != nil || u.Role != "operator" || u.HasPassword {
		t.Fatalf("user = %+v, %v", u, err)
	}
}

// Without role_claim an existing user's role is left alone.
func TestOIDC_NoRoleClaimKeepsRole(t *testing.T) {
	ctx := context.Background()
	f := newFlowFixture(t, func(s *Settings) { s.DefaultRole = "viewer" })
	operator := f.e.UserID(auth.RoleOperator)
	if err := f.e.Store.LinkOIDCSubject(ctx, operator, f.key("sub-alice")); err != nil {
		t.Fatal(err)
	}
	if rec := f.login(t); sessionCookie(rec.Header()) == nil {
		t.Fatalf("sign-in failed: %s", rec.Header().Get("Location"))
	}
	u, _ := f.e.Store.UserByOIDCSubject(ctx, f.key("sub-alice"))
	if u.Role != "operator" {
		t.Fatalf("role = %q, want operator", u.Role)
	}
}

// D23: default_role "none" refuses both sign-in and creation when nothing matches.
func TestOIDC_DefaultRoleNoneRefuses(t *testing.T) {
	ctx := context.Background()
	f := newFlowFixture(t, func(s *Settings) {
		s.AutoCreate = true
		s.DefaultRole = "none"
		s.RoleClaim = "groups"
		s.RoleMap = map[string]string{"ovp-ops": "operator"}
	})
	f.idp.Configure(func(p *testIDP) { p.Claims["groups"] = []any{"staff"} })
	rec := f.login(t)
	wantLoginError(t, rec.Code, rec.Header(), "not_authorized")
	if f.linkedUsers(t) != 0 {
		t.Fatal("a user was created although no group matched and default_role is none")
	}

	// A member is created; once out of the group, sign-in is refused.
	f.idp.Configure(func(p *testIDP) { p.Claims["groups"] = []any{"ovp-ops"} })
	if rec := f.login(t); sessionCookie(rec.Header()) == nil {
		t.Fatalf("member sign-in failed: %s", rec.Header().Get("Location"))
	}
	f.idp.Configure(func(p *testIDP) { p.Claims["groups"] = []any{"staff"} })
	rec = f.login(t)
	wantLoginError(t, rec.Code, rec.Header(), "not_authorized")
	u, err := f.e.Store.UserByOIDCSubject(ctx, f.key("sub-alice"))
	if err != nil || u.Role != "operator" {
		t.Fatalf("user after refusal = %+v, %v", u, err)
	}
}

// The last enabled admin is not demoted by a role sync (SyncOIDCRole's guard).
func TestOIDC_RoleSyncKeepsLastAdmin(t *testing.T) {
	ctx := context.Background()
	f := newFlowFixture(t, func(s *Settings) {
		s.RoleClaim = "groups"
		s.RoleMap = map[string]string{"ovp-admins": "admin"}
	})
	admin := f.e.UserID(auth.RoleAdmin)
	if err := f.e.Store.LinkOIDCSubject(ctx, admin, f.key("sub-alice")); err != nil {
		t.Fatal(err)
	}
	f.idp.Configure(func(p *testIDP) { p.Claims["groups"] = []any{"staff"} })
	if rec := f.login(t); sessionCookie(rec.Header()) == nil {
		t.Fatalf("sign-in failed: %s", rec.Header().Get("Location"))
	}
	u, _ := f.e.Store.UserByOIDCSubject(ctx, f.key("sub-alice"))
	if u.Role != "admin" {
		t.Fatalf("the last admin was demoted to %q", u.Role)
	}
}

func TestOIDC_ExistingLinkedUser(t *testing.T) {
	ctx := context.Background()
	f := newFlowFixture(t, nil) // auto_create off
	operator := f.e.UserID(auth.RoleOperator)
	if err := f.e.Store.LinkOIDCSubject(ctx, operator, f.key("sub-alice")); err != nil {
		t.Fatal(err)
	}
	rec := f.login(t)
	sess := sessionCookie(rec.Header())
	if sess == nil {
		t.Fatalf("sign-in failed: %s", rec.Header().Get("Location"))
	}
	// The session belongs to the linked user; nobody was created.
	if me := browse(t, f.e, http.MethodGet, "/api/v1/me", nil, sess); me.Code != http.StatusOK ||
		!strings.Contains(me.Body.String(), `"operator"`) || strings.Contains(me.Body.String(), `"alice"`) {
		t.Fatalf("/me = %d %s", me.Code, me.Body)
	}
	if n := f.linkedUsers(t); n != 1 {
		t.Fatalf("linked users = %d, want 1", n)
	}
}

// D25: the provider is responsible for the second factor; a linked user with
// TOTP enabled signs in through OIDC without a code.
func TestOIDC_SkipsLocalTOTP(t *testing.T) {
	ctx := context.Background()
	f := newFlowFixture(t, nil)
	operator := f.e.UserID(auth.RoleOperator)
	if err := f.e.Store.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE users SET totp_secret_enc = x'00' WHERE id = ?`, operator)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if resp := passwordLogin(f.e, "operator", hubtest.Password); resp.ErrorCode() != "totp_required" {
		t.Fatalf("password login without a code = %d %s, want totp_required", resp.Status, resp.Body)
	}
	if err := f.e.Store.LinkOIDCSubject(ctx, operator, f.key("sub-alice")); err != nil {
		t.Fatal(err)
	}
	if rec := f.login(t); sessionCookie(rec.Header()) == nil {
		t.Fatalf("sign-in failed: %s", rec.Header().Get("Location"))
	}
}

// D21: after the issuer changes, an account at the new provider whose sub
// equals a linked one does not sign in as that user.
func TestOIDC_IssuerChangeDoesNotReuseLinks(t *testing.T) {
	ctx := context.Background()
	f := newFlowFixture(t, nil)
	viewer := f.e.UserID(auth.RoleViewer)
	if err := f.e.Store.LinkOIDCSubject(ctx, viewer, f.key("sub-alice")); err != nil {
		t.Fatal(err)
	}
	idp1 := f.idp.Issuer()
	idp2 := newTestIDP(t, f.e.Clock) // same Subject "sub-alice"
	if err := f.svc.Save(ctx, Settings{Enabled: true, Issuer: idp2.Issuer(), ClientID: idp2.clientID, ClientSecret: idp2.clientSecret}); err != nil {
		t.Fatal(err)
	}
	f.idp = idp2
	rec := f.login(t)
	wantLoginError(t, rec.Code, rec.Header(), "not_authorized")

	// With auto_create the new provider's account becomes a new user.
	if err := f.svc.Save(ctx, Settings{Enabled: true, Issuer: idp2.Issuer(), ClientID: idp2.clientID,
		ClientSecret: idp2.clientSecret, AutoCreate: true}); err != nil {
		t.Fatal(err)
	}
	sess := sessionCookie(f.login(t).Header())
	if sess == nil {
		t.Fatal("auto-created sign-in failed")
	}
	me := browse(t, f.e, http.MethodGet, "/api/v1/me", nil, sess)
	if me.Code != http.StatusOK {
		t.Fatalf("/me = %d %s", me.Code, me.Body)
	}
	who := decodeBody[struct {
		User struct {
			ID       int64  `json:"id"`
			Username string `json:"username"`
		} `json:"user"`
	}](t, me.Body.Bytes()).User
	if who.Username != "alice" || who.ID == viewer {
		t.Fatalf("/me = %s, want the new user alice", me.Body)
	}
	got, err := f.e.Store.UserByOIDCSubject(ctx, subjectKey(idp2.Issuer(), "sub-alice"))
	if err != nil || got.ID != who.ID {
		t.Fatalf("new provider's subject = %+v, %v", got, err)
	}
	// The viewer's link to the old provider is untouched (dormant).
	old, err := f.e.Store.UserByOIDCSubject(ctx, subjectKey(idp1, "sub-alice"))
	if err != nil || old.ID != viewer {
		t.Fatalf("old link = %+v, %v", old, err)
	}
}

func TestOIDC_StateMismatch(t *testing.T) {
	f := newFlowFixture(t, func(s *Settings) { s.AutoCreate = true })
	authURL, ck := f.start(t)
	code, _ := f.idp.Authorize(authURL)
	rec := f.callback(t, url.Values{"code": {code}, "state": {"attacker-chosen"}}, ck)
	wantLoginError(t, rec.Code, rec.Header(), "state_mismatch")
	if f.idp.TokenCalls() != 0 {
		t.Fatal("the code was exchanged despite the state mismatch")
	}
	if f.linkedUsers(t) != 0 {
		t.Fatal("a user was created")
	}
	if n := f.audits(t, "login.oidc_fail"); n != 1 {
		t.Fatalf("login.oidc_fail audit rows = %d, want 1", n)
	}
}

func TestOIDC_NonceMismatch(t *testing.T) {
	f := newFlowFixture(t, func(s *Settings) { s.AutoCreate = true })
	f.idp.Configure(func(p *testIDP) { p.ForceNonce = "replayed-nonce" })
	rec := f.login(t)
	wantLoginError(t, rec.Code, rec.Header(), "nonce_mismatch")
	if f.linkedUsers(t) != 0 {
		t.Fatal("a user was created from a token with the wrong nonce")
	}
}

// ID tokens that go-oidc refuses (issuer, audience, expiry, signature) or
// that fail the hub's own checks (sub, azp, iat) give invalid_token, and the
// redirect carries no claim content.
func TestOIDC_InvalidTokens(t *testing.T) {
	cases := []struct {
		name   string
		claims func(now time.Time) map[string]any // now is the hub's (fake) clock
	}{
		{"other issuer", func(time.Time) map[string]any { return map[string]any{"iss": "https://evil.example"} }},
		{"other audience", func(time.Time) map[string]any { return map[string]any{"aud": "someone-else"} }},
		{"expired", func(now time.Time) map[string]any {
			return map[string]any{"exp": float64(now.Add(-time.Second).Unix())}
		}},
		{"empty sub", func(time.Time) map[string]any { return map[string]any{"sub": ""} }},
		{"sub with control characters", func(time.Time) map[string]any { return map[string]any{"sub": "a\nb"} }},
		{"overlong sub", func(time.Time) map[string]any { return map[string]any{"sub": strings.Repeat("s", 256)} }},
		{"several audiences without azp", func(time.Time) map[string]any { return map[string]any{"aud": []any{"ovp", "other"}} }},
		{"azp names another client", func(time.Time) map[string]any { return map[string]any{"azp": "other"} }},
		{"iat far in the future", func(now time.Time) map[string]any {
			return map[string]any{"iat": float64(now.Add(maxIssuedAtSkew + time.Minute).Unix())}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFlowFixture(t, func(s *Settings) { s.AutoCreate = true })
			claims := c.claims(f.e.Clock.Now())
			f.idp.Configure(func(p *testIDP) {
				for k, v := range claims {
					p.Claims[k] = v
				}
			})
			rec := f.login(t)
			wantLoginError(t, rec.Code, rec.Header(), "invalid_token")
			if strings.Contains(rec.Header().Get("Location"), "evil") || f.linkedUsers(t) != 0 {
				t.Fatalf("Location %q, linked %d", rec.Header().Get("Location"), f.linkedUsers(t))
			}
		})
	}

	// Several audiences with azp naming this client is accepted.
	f := newFlowFixture(t, func(s *Settings) { s.AutoCreate = true })
	f.idp.Configure(func(p *testIDP) { p.Claims["aud"] = []any{"ovp", "other"}; p.Claims["azp"] = "ovp" })
	if rec := f.login(t); sessionCookie(rec.Header()) == nil {
		t.Fatalf("azp sign-in failed: %s", rec.Header().Get("Location"))
	}
}

// Tokens with alg "none" or a symmetric algorithm are refused, even when the
// discovery document claims to support them: HS256 signed with the client
// secret (the classic key-confusion forgery) or with the provider's public
// key must not verify.
func TestOIDC_UnsafeAlgorithms(t *testing.T) {
	for _, c := range []struct {
		name, alg string
		advertise bool
	}{
		{"none", "none", false},
		{"none advertised", "none", true},
		{"HS256 with the client secret", "HS256", false},
		{"HS256 with the client secret, advertised", "HS256", true},
		{"HS256 with the public key", "HS256-pub", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFlowFixture(t, func(s *Settings) { s.AutoCreate = true })
			f.idp.Configure(func(p *testIDP) {
				p.Alg = c.alg
				if c.advertise {
					p.Discovery = map[string]any{"id_token_signing_alg_values_supported": []string{"none", "HS256", "RS256"}}
				}
			})
			rec := f.login(t)
			wantLoginError(t, rec.Code, rec.Header(), "invalid_token")
			if f.linkedUsers(t) != 0 {
				t.Fatal("a user was created from an unsigned or HMAC-signed token")
			}
		})
	}
}

// A token signed by another key (here: another provider's) is refused.
func TestOIDC_ForeignSignature(t *testing.T) {
	f := newFlowFixture(t, func(s *Settings) { s.AutoCreate = true })
	other := newTestIDP(t, f.e.Clock)
	f.idp.Configure(func(p *testIDP) { p.SignKey = other.key })
	rec := f.login(t)
	wantLoginError(t, rec.Code, rec.Header(), "invalid_token")
}

func TestOIDC_UnauthorizedUser(t *testing.T) {
	f := newFlowFixture(t, nil) // auto_create off, nobody linked
	rec := f.login(t)
	wantLoginError(t, rec.Code, rec.Header(), "not_authorized")
	if f.linkedUsers(t) != 0 {
		t.Fatal("a user was created although auto_create is off")
	}
}

// email (verified or not) is never used to find an account.
func TestOIDC_EmailDoesNotLink(t *testing.T) {
	f := newFlowFixture(t, nil)
	f.idp.Configure(func(p *testIDP) {
		p.Claims["email"] = "operator"
		p.Claims["email_verified"] = true
		p.Claims["preferred_username"] = "operator"
	})
	rec := f.login(t)
	wantLoginError(t, rec.Code, rec.Header(), "not_authorized")
}

func TestOIDC_DisabledUser(t *testing.T) {
	ctx := context.Background()
	f := newFlowFixture(t, func(s *Settings) { s.AutoCreate = true })
	f.login(t)
	u, err := f.e.Store.UserByOIDCSubject(ctx, f.key("sub-alice"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.e.Store.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE users SET disabled = 1 WHERE id = ?`, u.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	rec := f.login(t)
	wantLoginError(t, rec.Code, rec.Header(), "account_disabled")
}

func TestOIDC_FlowCookieMissingOrExpired(t *testing.T) {
	f := newFlowFixture(t, func(s *Settings) { s.AutoCreate = true })

	// No cookie at all. Sent with Do, so this is also the contract check of the
	// callback's 302 answer.
	authURL, _ := f.start(t)
	code, state := f.idp.Authorize(authURL)
	q := url.Values{"code": {code}, "state": {state}}
	resp := f.e.Do(hubtest.Anonymous, http.MethodGet, "/api/v1/auth/oidc/callback?"+q.Encode(), nil)
	wantLoginError(t, resp.Status, resp.Header, "flow_expired")

	// A cookie older than flowTTL.
	authURL, ck := f.start(t)
	code, state = f.idp.Authorize(authURL)
	f.e.Clock.Advance(flowTTL + time.Second)
	rec := f.callback(t, url.Values{"code": {code}, "state": {state}}, ck)
	wantLoginError(t, rec.Code, rec.Header(), "flow_expired")
	if f.idp.TokenCalls() != 0 {
		t.Fatal("a code was exchanged without a valid flow cookie")
	}
}

// A5-2: callbacks without a usable flow cookie are anonymous noise; they
// are answered but write no audit rows.
func TestOIDC_AnonymousCallbacksAreNotAudited(t *testing.T) {
	f := newFlowFixture(t, nil)
	garbage := &http.Cookie{Name: flowCookieName, Value: "not-a-flow"}
	for i := range 20 {
		var ck *http.Cookie
		if i%2 == 0 {
			ck = garbage
		}
		rec := f.callback(t, url.Values{"code": {"x"}, "state": {"y"}}, ck)
		wantLoginError(t, rec.Code, rec.Header(), "flow_expired")
	}
	if n := f.audits(t, "login.oidc_fail"); n != 0 {
		t.Fatalf("login.oidc_fail audit rows = %d, want 0", n)
	}
}

func TestOIDC_ProviderReportsError(t *testing.T) {
	f := newFlowFixture(t, func(s *Settings) { s.AutoCreate = true })
	authURL, ck := f.start(t)
	_, state := f.idp.Authorize(authURL)
	rec := f.callback(t, url.Values{"error": {"access_denied"}, "error_description": {"<script>alert(1)</script>"}, "state": {state}}, ck)
	wantLoginError(t, rec.Code, rec.Header(), "provider_error")
	if strings.Contains(rec.Header().Get("Location"), "script") {
		t.Fatalf("the provider's text reached the redirect: %s", rec.Header().Get("Location"))
	}
}

// The flow cookie is single-use on the server too: replaying it (with the
// same code, or any other) is refused before the provider is contacted.
func TestOIDC_ReplayedFlowCookie(t *testing.T) {
	f := newFlowFixture(t, func(s *Settings) { s.AutoCreate = true })
	authURL, ck := f.start(t)
	code, state := f.idp.Authorize(authURL)
	q := url.Values{"code": {code}, "state": {state}}
	if first := f.callback(t, q, ck); sessionCookie(first.Header()) == nil {
		t.Fatal("first use failed")
	}
	second := f.callback(t, q, ck)
	wantLoginError(t, second.Code, second.Header(), "flow_expired")
	if n := f.idp.TokenCalls(); n != 1 {
		t.Fatalf("token calls = %d, want 1", n)
	}
	// A failed attempt uses the cookie up as well.
	authURL, ck = f.start(t)
	code, state = f.idp.Authorize(authURL)
	f.callback(t, url.Values{"code": {code}, "state": {"wrong"}}, ck)
	rec := f.callback(t, url.Values{"code": {code}, "state": {state}}, ck)
	wantLoginError(t, rec.Code, rec.Header(), "flow_expired")
}

// When the used-flow table is full of live flows, a callback fails closed
// (flow_expired) before the provider is contacted, and writes no audit row.
func TestOIDC_UsedFlowTableFull(t *testing.T) {
	f := newFlowFixture(t, func(s *Settings) { s.AutoCreate = true })
	authURL, ck := f.start(t)
	code, state := f.idp.Authorize(authURL)
	live := f.e.Clock.Now().Add(flowTTL).UnixMilli()
	f.svc.used.mu.Lock()
	f.svc.used.exps = make(map[string]int64, maxUsedFlows)
	for i := range maxUsedFlows {
		f.svc.used.exps[strconv.Itoa(i)] = live
	}
	f.svc.used.mu.Unlock()
	rec := f.callback(t, url.Values{"code": {code}, "state": {state}}, ck)
	wantLoginError(t, rec.Code, rec.Header(), "flow_expired")
	if n := f.idp.TokenCalls(); n != 0 {
		t.Fatalf("token calls = %d, want 0", n)
	}
	if n := f.audits(t, "login.oidc_fail"); n != 0 {
		t.Fatalf("login.oidc_fail audit rows = %d, want 0", n)
	}
	if f.linkedUsers(t) != 0 {
		t.Fatal("a user was created")
	}
}

// The state is compared before the provider's error is read: a forged
// error response with the wrong state is a state mismatch.
func TestOIDC_WrongStateWithError(t *testing.T) {
	f := newFlowFixture(t, func(s *Settings) { s.AutoCreate = true })
	_, ck := f.start(t)
	rec := f.callback(t, url.Values{"error": {"access_denied"}, "state": {"attacker-chosen"}}, ck)
	wantLoginError(t, rec.Code, rec.Header(), "state_mismatch")
}

// The provider refuses a code it has already redeemed.
func TestOIDC_ReplayedCode(t *testing.T) {
	f := newFlowFixture(t, func(s *Settings) { s.AutoCreate = true })
	authURL, ck := f.start(t)
	code, state := f.idp.Authorize(authURL)
	if first := f.callback(t, url.Values{"code": {code}, "state": {state}}, ck); sessionCookie(first.Header()) == nil {
		t.Fatal("first use failed")
	}
	_, ck2 := f.start(t)
	flow, err := f.svc.openFlow(ck2.Value)
	if err != nil {
		t.Fatal(err)
	}
	rec := f.callback(t, url.Values{"code": {code}, "state": {flow.State}}, ck2)
	wantLoginError(t, rec.Code, rec.Header(), "provider_error")
}

func TestOIDC_ProviderUnreachable(t *testing.T) {
	f := newFlowFixture(t, nil)
	f.idp.srv.Close() // discovery now fails immediately (connection refused)
	resp := f.e.Do(hubtest.Anonymous, http.MethodGet, "/api/v1/auth/oidc/start", nil)
	wantLoginError(t, resp.Status, resp.Header, "provider_error")
	if findCookie(resp.Header, flowCookieName) != nil {
		t.Fatal("a flow cookie was set although the provider is unreachable")
	}
	if n := f.audits(t, "login.oidc_fail"); n != 0 {
		t.Fatalf("anonymous /start failures wrote %d audit rows", n)
	}
}

// A failed discovery is remembered for providerRetryAfter, so sign-ins do
// not each wait on a provider that is down; saving the settings retries.
func TestOIDC_ProviderFailureBackoff(t *testing.T) {
	f := newFlowFixture(t, nil)
	f.idp.Configure(func(p *testIDP) { p.Discovery = map[string]any{"issuer": "https://other.example"} })
	for range 3 {
		resp := f.e.Do(hubtest.Anonymous, http.MethodGet, "/api/v1/auth/oidc/start", nil)
		wantLoginError(t, resp.Status, resp.Header, "provider_error")
	}
	if n := f.idp.DiscoveryCalls(); n != 1 {
		t.Fatalf("discovery calls = %d, want 1 within the back-off", n)
	}
	f.idp.Configure(func(p *testIDP) { p.Discovery = nil })
	f.e.Clock.Advance(providerRetryAfter)
	f.start(t)
	if n := f.idp.DiscoveryCalls(); n != 2 {
		t.Fatalf("discovery calls = %d, want 2 after the back-off", n)
	}
	// Once discovered, the provider is cached until the settings change.
	f.start(t)
	cfg, _ := f.svc.Load(context.Background())
	if err := f.svc.Save(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	f.start(t)
	if n := f.idp.DiscoveryCalls(); n != 3 {
		t.Fatalf("discovery calls = %d, want 3 after a save", n)
	}
}

// The discovered endpoints must be https (http only on loopback), like the issuer (D22).
func TestOIDC_DiscoveredEndpointsMustBeHTTPS(t *testing.T) {
	for _, field := range []string{"authorization_endpoint", "token_endpoint", "jwks_uri"} {
		t.Run(field, func(t *testing.T) {
			f := newFlowFixture(t, nil)
			f.idp.Configure(func(p *testIDP) { p.Discovery = map[string]any{field: "http://idp.example.net/x"} })
			resp := f.e.Do(hubtest.Anonymous, http.MethodGet, "/api/v1/auth/oidc/start", nil)
			wantLoginError(t, resp.Status, resp.Header, "provider_error")
		})
	}
}

// wantRefused asserts that a flow route the hub will not serve sent the
// browser back to base/login with the code: a 302, no-store, no session.
func wantRefused(t *testing.T, status int, h http.Header, base, code string) {
	t.Helper()
	u := redirectTo(t, status, h)
	if want := base + "/login?oidc_error=" + code; u.String() != want {
		t.Fatalf("Location = %s, want %s", u, want)
	}
	if cc := h.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", cc)
	}
	if sessionCookie(h) != nil || findCookie(h, flowCookieName) != nil {
		t.Fatal("a refused request set a cookie")
	}
}

// Both routes are browser navigations, so while OIDC is off they send the
// browser back to the login page instead of answering JSON (D29). Anyone
// can send them, so they are not audited.
func TestOIDC_DisabledRedirects(t *testing.T) {
	e, svc := newFixture(t, hubtest.Origin, nil) // settings never saved: disabled
	f := &flowFixture{e: e, svc: svc}
	for _, path := range []string{"/api/v1/auth/oidc/start", "/api/v1/auth/oidc/callback?code=x&state=y"} {
		resp := e.Do(hubtest.Anonymous, http.MethodGet, path, nil)
		wantRefused(t, resp.Status, resp.Header, hubtest.Origin, "oidc_disabled")
	}
	if n := f.audits(t, "login.oidc_fail"); n != 0 {
		t.Fatalf("login.oidc_fail audit rows = %d, want 0", n)
	}
}

// Enabled settings but no public_url on the hub: the routes are off, and
// the redirect is relative to the host the browser used.
func TestOIDC_WithoutPublicURLRedirects(t *testing.T) {
	f := newFlowFixture(t, nil)
	f.svc.opt.PublicURL = ""
	resp := f.e.Do(hubtest.Anonymous, http.MethodGet, "/api/v1/auth/oidc/start", nil)
	wantRefused(t, resp.Status, resp.Header, "", "oidc_disabled")
}

// After sign-in the browser returns only to a local path of the hub.
func TestOIDC_ReturnPath(t *testing.T) {
	cases := map[string]string{
		"/devices/3?tab=disks": "/devices/3?tab=disks",
		"/alerts":              "/alerts",
		"//evil.example/x":     "/",
		"/\\evil.example":      "/",
		"https://evil.example": "/",
		"evil.example":         "/",
		"/%2F%2Fevil.example":  "/",
		"/api/v1/me":           "/",
		"/x/../api/v1/me":      "/",
		"/%2e%2e/api/v1/me":    "/",
		"/%2E%2E/api/v1/me":    "/",
		"/./api/v1/me":         "/",
		"/.//evil":             "/",
		"/devices/%2e":         "/",
		"/devices/":            "/",
		"/a b":                 "/",
		"/a\tb":                "/",
		"":                     "/",
	}
	f := newFlowFixture(t, func(s *Settings) { s.AutoCreate = true })
	for in, want := range cases {
		authURL, ck := f.startPath(t, "/api/v1/auth/oidc/start?"+url.Values{"redirect": {in}}.Encode())
		code, state := f.idp.Authorize(authURL)
		rec := f.callback(t, url.Values{"code": {code}, "state": {state}}, ck)
		if got := rec.Header().Get("Location"); got != hubtest.Origin+want {
			t.Errorf("redirect %q: Location = %q, want %q", in, got, hubtest.Origin+want)
		}
	}
}

// One client may send flowRateLimit requests a window to the two routes.
func TestOIDC_RateLimited(t *testing.T) {
	f := newFlowFixture(t, nil)
	for range flowRateLimit {
		f.start(t)
	}
	resp := f.e.Do(hubtest.Anonymous, http.MethodGet, "/api/v1/auth/oidc/callback?code=x&state=y", nil)
	wantRefused(t, resp.Status, resp.Header, hubtest.Origin, "rate_limited")
	if resp.Header.Get("Retry-After") == "" {
		t.Fatal("rate-limited redirect without Retry-After")
	}
	f.e.Clock.Advance(flowRateWindow)
	f.start(t)
}

// A throttled /start sends the browser back to the login page with a code
// the panel can show, instead of raw JSON (D29). The refusals are not
// audited, so a flood cannot write audit rows.
func TestOIDC_StartRateLimitedRedirects(t *testing.T) {
	f := newFlowFixture(t, nil)
	for range flowRateLimit {
		f.start(t)
	}
	for range 5 {
		resp := f.e.Do(hubtest.Anonymous, http.MethodGet, "/api/v1/auth/oidc/start", nil)
		wantRefused(t, resp.Status, resp.Header, hubtest.Origin, "rate_limited")
		if resp.Header.Get("Retry-After") == "" {
			t.Fatal("rate-limited redirect without Retry-After")
		}
	}
	if n := f.audits(t, "login.oidc_fail"); n != 0 {
		t.Fatalf("login.oidc_fail audit rows = %d, want 0", n)
	}
}

// The limit runs before anything else, so throttled requests cost no
// settings read; it applies while OIDC is disabled too.
func TestOIDC_RateLimitRunsFirst(t *testing.T) {
	e, _ := newFixture(t, hubtest.Origin, nil) // disabled
	for i := range flowRateLimit {
		path := "/api/v1/auth/oidc/start"
		if i%2 == 1 {
			path = "/api/v1/auth/oidc/callback?code=x&state=y"
		}
		resp := e.Do(hubtest.Anonymous, http.MethodGet, path, nil)
		wantRefused(t, resp.Status, resp.Header, hubtest.Origin, "oidc_disabled")
	}
	resp := e.Do(hubtest.Anonymous, http.MethodGet, "/api/v1/auth/oidc/start", nil)
	wantRefused(t, resp.Status, resp.Header, hubtest.Origin, "rate_limited")
}

// A hub served under a sub-path sends refused navigations to its own
// login page, under the same sub-path.
func TestOIDC_RefusalsFollowSubPathPublicURL(t *testing.T) {
	const base = "https://example.com/ovp"
	e, _ := newFixture(t, base, nil) // disabled
	for range flowRateLimit {
		resp := e.Do(hubtest.Anonymous, http.MethodGet, "/api/v1/auth/oidc/callback?code=x&state=y", nil)
		wantRefused(t, resp.Status, resp.Header, base, "oidc_disabled")
	}
	resp := e.Do(hubtest.Anonymous, http.MethodGet, "/api/v1/auth/oidc/start", nil)
	wantRefused(t, resp.Status, resp.Header, base, "rate_limited")
}

// A hub served under a sub-path scopes the flow cookie to it, so the
// browser sends it to the callback there.
func TestOIDC_FlowCookiePathFollowsPublicURL(t *testing.T) {
	s, _ := newFlowService(t, "https://example.com/ovp")
	f, _ := s.newFlow(0)
	rec := httptest.NewRecorder()
	if err := s.setFlowCookie(rec, httptest.NewRequest(http.MethodGet, "https://example.com/ovp/api/v1/auth/oidc/start", nil), f); err != nil {
		t.Fatal(err)
	}
	if ck := rec.Result().Cookies()[0]; ck.Path != "/ovp"+flowCookiePath {
		t.Fatalf("cookie path = %q", ck.Path)
	}
	if got := s.redirectURL(); got != "https://example.com/ovp/api/v1/auth/oidc/callback" {
		t.Fatalf("redirect URL = %q", got)
	}
}

func TestOIDC_LinkFlow(t *testing.T) {
	ctx := context.Background()
	f := newFlowFixture(t, nil)
	viewer := f.e.UserID(auth.RoleViewer)
	viewerSession := sessionOf(t, f.e, auth.RoleViewer)
	operatorSession := sessionOf(t, f.e, auth.RoleOperator)

	// Start a link flow for a user directly; Task 6 exposes this through POST /api/v1/me/oidc/link.
	startLink := func(userID int64) (string, *http.Cookie) {
		rec := httptest.NewRecorder()
		authURL, err := f.svc.begin(rec, browserRequest(t, http.MethodPost, "/api/v1/me/oidc/link", nil), userID)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		return authURL, findCookie(rec.Header(), flowCookieName)
	}
	linkCallback := func(userID int64, session *http.Cookie) *url.URL {
		authURL, ck := startLink(userID)
		code, state := f.idp.Authorize(authURL)
		rec := f.callback(t, url.Values{"code": {code}, "state": {state}}, ck, session)
		if c := sessionCookie(rec.Header()); c != nil {
			t.Fatal("linking must not create a session")
		}
		return redirectTo(t, rec.Code, rec.Header())
	}

	// D24: without a session, or with another user's session, nothing is linked.
	for name, sess := range map[string]*http.Cookie{"no session": nil, "another user's session": operatorSession} {
		u := linkCallback(viewer, sess)
		if u.Path != "/account" || u.Query().Get("oidc_error") != "not_authorized" {
			t.Fatalf("%s: Location = %s", name, u)
		}
		if f.linkedUsers(t) != 0 {
			t.Fatalf("%s: an identity was linked", name)
		}
	}
	if n := f.idp.TokenCalls(); n != 0 {
		t.Fatalf("token calls = %d: the code was exchanged for an unauthorised link", n)
	}

	u := linkCallback(viewer, viewerSession)
	if u.Path != "/account" || u.Query().Get("oidc_linked") != "1" {
		t.Fatalf("Location = %s", u)
	}
	got, err := f.e.Store.UserByOIDCSubject(ctx, f.key("sub-alice"))
	if err != nil || got.ID != viewer {
		t.Fatalf("linked user = %+v, %v", got, err)
	}
	if n := f.audits(t, "user.oidc_link"); n != 1 {
		t.Fatalf("user.oidc_link audit rows = %d, want 1", n)
	}

	// The same identity cannot be linked to a second user.
	u = linkCallback(f.e.UserID(auth.RoleOperator), operatorSession)
	if u.Path != "/account" || u.Query().Get("oidc_error") != "subject_in_use" {
		t.Fatalf("Location = %s", u)
	}
}
