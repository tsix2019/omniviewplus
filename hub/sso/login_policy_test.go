package sso

import (
	"context"
	"net/http"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

// loggedIn reports a successful password login: 2xx and a session cookie.
func loggedIn(resp *hubtest.Response) bool {
	return resp.Status/100 == 2 && sessionCookie(resp.Header) != nil
}

func TestPasswordLoginRestrictedToAdmins(t *testing.T) {
	ctx := context.Background()
	e, svc := newFixture(t, hubtest.Origin, nil)
	// hubtest's users are named after their role and share hubtest.Password.

	// Unrestricted: everyone signs in with a password.
	if resp := passwordLogin(e, "viewer", hubtest.Password); !loggedIn(resp) {
		t.Fatalf("viewer before restriction = %d %s", resp.Status, resp.Body)
	}

	in := validSettings()
	in.DisablePasswordLogin = true
	if err := svc.Save(ctx, in); err != nil {
		t.Fatal(err)
	}

	resp := passwordLogin(e, "viewer", hubtest.Password)
	if resp.Status != http.StatusForbidden || resp.ErrorCode() != "password_login_disabled" {
		t.Fatalf("viewer under restriction = %d %s", resp.Status, resp.Body)
	}
	if sessionCookie(resp.Header) != nil {
		t.Fatal("a session was created for a restricted user")
	}
	if resp := passwordLogin(e, "operator", hubtest.Password); resp.Status != http.StatusForbidden {
		t.Fatalf("operator under restriction = %d %s", resp.Status, resp.Body)
	}
	// Admins keep password login so the hub cannot be locked.
	if resp := passwordLogin(e, "admin", hubtest.Password); !loggedIn(resp) {
		t.Fatalf("admin under restriction = %d %s", resp.Status, resp.Body)
	}
	// A wrong password, or an unknown user, gets the ordinary failure, not the
	// policy error: no account probing.
	for _, c := range []struct{ user, password string }{
		{"viewer", "wrong password 123"},
		{"nobody", hubtest.Password},
	} {
		resp := passwordLogin(e, c.user, c.password)
		if resp.Status != http.StatusUnauthorized || resp.ErrorCode() != "invalid_credentials" {
			t.Fatalf("%s / wrong credentials under restriction = %d %s", c.user, resp.Status, resp.Body)
		}
	}

	// Turning OIDC off lifts the restriction.
	in.Enabled, in.DisablePasswordLogin = false, false
	if err := svc.Save(ctx, in); err != nil {
		t.Fatal(err)
	}
	if resp := passwordLogin(e, "viewer", hubtest.Password); !loggedIn(resp) {
		t.Fatalf("viewer after lifting = %d %s", resp.Status, resp.Body)
	}
}

// The refusal comes after a correct password, so it does not count toward
// the lockout; it is audited as a failed sign-in of that user.
func TestPasswordLoginRestriction_NotALockoutFailure(t *testing.T) {
	ctx := context.Background()
	e, svc := newFixture(t, hubtest.Origin, nil)
	in := validSettings()
	in.DisablePasswordLogin = true
	if err := svc.Save(ctx, in); err != nil {
		t.Fatal(err)
	}
	for i := range 8 {
		if resp := passwordLogin(e, "viewer", hubtest.Password); resp.ErrorCode() != "password_login_disabled" {
			t.Fatalf("attempt %d = %d %s", i+1, resp.Status, resp.Body)
		}
	}
	if resp := passwordLogin(e, "admin", hubtest.Password); !loggedIn(resp) {
		t.Fatalf("admin from the same address = %d %s", resp.Status, resp.Body)
	}
	if err := e.Store.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := e.Store.Reader().QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'login.fail'
		AND user_id = ? AND detail LIKE '%password_login_disabled%'`, e.UserID(auth.RoleViewer)).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 8 {
		t.Fatalf("login.fail rows = %d, want 8", n)
	}
}

// A6-2: the flag is stored, but without public_url OIDC is off
// (/auth/providers says so), so the restriction must not apply either:
// otherwise non-admins would have no way to sign in.
func TestPasswordLoginRestriction_NeedsPublicURL(t *testing.T) {
	ctx := context.Background()
	e, _ := newFixture(t, "", nil)
	if err := e.Store.SetSettings(ctx, map[string]string{
		keyEnabled: "true", keyDisablePassword: "true",
	}); err != nil {
		t.Fatal(err)
	}
	if restricted, err := e.Store.PasswordLoginRestricted(ctx); err != nil || !restricted {
		t.Fatalf("stored restriction = %v, %v", restricted, err)
	}
	if resp := passwordLogin(e, "viewer", hubtest.Password); !loggedIn(resp) {
		t.Fatalf("viewer without public_url = %d %s", resp.Status, resp.Body)
	}
	resp := e.Do(hubtest.Anonymous, http.MethodGet, "/api/v1/auth/providers", nil)
	var p providersView
	resp.JSON(&p)
	if p.PasswordAdminOnly || p.OIDC.Enabled {
		t.Fatalf("providers = %+v", p)
	}
}

// The command-line rescue (ovp-hub user reset-password) sets a password
// through auth.Service.SetPassword. An admin that OIDC created has no
// password; after the rescue the admin signs in with a password even while
// password login is limited to admins.
func TestPasswordLoginRestriction_CLIRescueOfOIDCAdmin(t *testing.T) {
	ctx := context.Background()
	f := newFlowFixture(t, func(s *Settings) { s.DisablePasswordLogin = true })
	u, err := f.e.Store.CreateOIDCUser(ctx, "sso-admin", "admin", f.key("sub-root"), f.e.Clock.Now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	const temp = "abcde-fghij-klmno-pqrst"
	if resp := passwordLogin(f.e, "sso-admin", temp); resp.ErrorCode() != "invalid_credentials" {
		t.Fatalf("before the rescue = %d %s", resp.Status, resp.Body)
	}
	svc := auth.NewService(f.e.Store, nil, f.e.Clock) // as the CLI builds it
	if err := svc.ClearLockout(ctx, u.Username); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetPassword(ctx, u.ID, temp, true); err != nil {
		t.Fatal(err)
	}
	if resp := passwordLogin(f.e, "sso-admin", temp); !loggedIn(resp) {
		t.Fatalf("after the rescue = %d %s", resp.Status, resp.Body)
	}
}
