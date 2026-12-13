package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

// signInEnv registers a public test route that runs CheckPasswordSignIn on
// the body and answers the user name it returns, without a session.
func signInEnv(t *testing.T, tweak ...func(*config.Config)) *hubtest.Env {
	t.Helper()
	e := hubtest.New(t, tweak...)
	e.Server.HandlePublic("POST /api/v1/test/signin", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Username, Password, TOTP string }
		if err := api.DecodeJSON(r, &in); err != nil {
			api.WriteError(w, r, err)
			return
		}
		u, err := e.Server.CheckPasswordSignIn(r, in.Username, in.Password, in.TOTP)
		if err != nil {
			api.WriteError(w, r, err)
			return
		}
		api.WriteJSON(w, http.StatusOK, map[string]string{"username": u.Username})
	})
	return e
}

func signIn(e *hubtest.Env, username, password string) *hubtest.Response {
	return e.DoRaw(hubtest.Anonymous, "POST", "/api/v1/test/signin", map[string]string{"username": username, "password": password})
}

func auditActions(t *testing.T, e *hubtest.Env) []string {
	t.Helper()
	entries, err := e.Store.ListAudit(context.Background(), 0, 200)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, a := range entries {
		out = append(out, a.Action+" "+a.Target+" "+a.Detail)
	}
	return out
}

// CheckPasswordSignIn is the web login's check without the session: the
// cleaned user name, the shared failure counter and lockout, the audit
// entries and the OIDC password policy.
func TestCheckPasswordSignIn(t *testing.T) {
	e := signInEnv(t)
	var security []string
	e.Server.OnSecurity(func(title, body string) { security = append(security, title) })

	var ok struct{ Username string }
	first := signIn(e, " viewer\u202e ", hubtest.Password)
	if first.Status != 200 {
		t.Fatalf("right password: %d %s", first.Status, first.Body)
	}
	if first.JSON(&ok); ok.Username != "viewer" || first.Header.Get("Set-Cookie") != "" {
		t.Fatalf("signed in as %q, Set-Cookie %q", ok.Username, first.Header.Get("Set-Cookie"))
	}
	if got := auditActions(t, e); len(got) != 0 {
		t.Fatalf("a successful check wrote audit entries %v; the caller records the sign-in", got)
	}

	if r := signIn(e, "operator", "wrong password"); r.Status != 401 || r.ErrorCode() != "invalid_credentials" {
		t.Fatalf("wrong password: %d %q", r.Status, r.ErrorCode())
	}
	if got := auditActions(t, e); len(got) != 1 || got[0] != `login.fail user:operator {"reason":"credentials"}` {
		t.Fatalf("audit = %v", got)
	}
	for i := 2; i < auth.LoginMaxFailures; i++ {
		signIn(e, "operator", "wrong password")
	}
	r := signIn(e, "operator", "wrong password")
	if r.Status != 429 || r.ErrorCode() != "locked" || r.Header.Get("Retry-After") == "" {
		t.Fatalf("failure %d: %d %q Retry-After %q", auth.LoginMaxFailures, r.Status, r.ErrorCode(), r.Header.Get("Retry-After"))
	}
	if len(security) != 1 || !strings.HasPrefix(auditActions(t, e)[0], "login.locked user:operator") {
		t.Fatalf("security events %v, audit %v", security, auditActions(t, e))
	}
	if web := e.Do(hubtest.Anonymous, "POST", "/api/v1/auth/login", map[string]string{"username": "operator", "password": hubtest.Password}); web.ErrorCode() != "locked" {
		t.Fatalf("web login after the lockout: %d %q", web.Status, web.ErrorCode())
	}
}

// The OIDC restriction applies only with public_url (A6-2), only to
// non-admins, and the refusal is audited like the web login's.
func TestCheckPasswordSignInFollowsThePasswordPolicy(t *testing.T) {
	restrict := func(e *hubtest.Env) {
		for k, v := range map[string]string{"oidc.enabled": "true", "oidc.disable_password_login": "true"} {
			if err := e.Store.SetSetting(context.Background(), k, v); err != nil {
				t.Fatal(err)
			}
		}
	}
	noURL := signInEnv(t)
	restrict(noURL)
	if r := signIn(noURL, "viewer", hubtest.Password); r.Status != 200 {
		t.Fatalf("without public_url the restriction must not apply: %d %q", r.Status, r.ErrorCode())
	}

	e := signInEnv(t, func(c *config.Config) { c.PublicURL = "https://mon.example.com" })
	restrict(e)
	if r := signIn(e, "viewer", hubtest.Password); r.Status != 403 || r.ErrorCode() != "password_login_disabled" {
		t.Fatalf("restricted viewer: %d %q", r.Status, r.ErrorCode())
	}
	if got := auditActions(t, e); len(got) != 1 || got[0] != `login.fail user:viewer {"reason":"password_login_disabled"}` {
		t.Fatalf("audit = %v", got)
	}
	if r := signIn(e, "admin", hubtest.Password); r.Status != 200 {
		t.Fatalf("admin under the restriction: %d %q", r.Status, r.ErrorCode())
	}
}
