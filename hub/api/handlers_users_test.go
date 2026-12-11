package api

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
)

func TestUserManagement(t *testing.T) {
	e := newEnv(t) // user 1 is "root" (admin)
	admin := e.actor(t, auth.RoleAdmin)

	rec := e.do(t, admin, "GET", "/api/v1/users", nil)
	wantStatus(t, rec, 200)
	if l := decode[list[userJSON]](t, rec); len(l.Items) != 2 || l.Items[0].Username != "root" || l.NextCursor != nil {
		t.Fatalf("list = %+v", l)
	}

	rec = e.do(t, admin, "POST", "/api/v1/users", map[string]string{"username": "eve", "password": testPassword, "role": "viewer"})
	wantStatus(t, rec, 201)
	eve := decode[userJSON](t, rec)
	if eve.Username != "eve" || eve.Role != "viewer" || !eve.MustChangePassword || eve.Disabled || eve.TOTPEnabled {
		t.Fatalf("created = %+v", eve)
	}
	e.wantAudit(t, "user.create", fmt.Sprintf("user:%d", eve.ID), admin.name)
	if strings.Contains(e.lastAudit(t).Detail, testPassword) {
		t.Fatal("the password was written to the audit log")
	}
	wantError(t, e.do(t, admin, "POST", "/api/v1/users", map[string]string{"username": "eve", "password": testPassword, "role": "viewer"}), 409, "conflict")
	for _, name := range []string{"agent", "system", "cli", "Agent", "SYSTEM", "CLI"} {
		rec := e.do(t, admin, "POST", "/api/v1/users", map[string]string{"username": name, "password": testPassword, "role": "viewer"})
		wantError(t, rec, 400, "bad_request")
		if !strings.Contains(rec.Body.String(), "reserved") {
			t.Fatalf("%s: %s; want the reason", name, rec.Body.String())
		}
	}
	for name, body := range map[string]map[string]string{
		"bad username":   {"username": "has space", "password": testPassword, "role": "viewer"},
		"short password": {"username": "bob", "password": "short", "role": "viewer"},
		"bad role":       {"username": "bob", "password": testPassword, "role": "root"},
		"missing role":   {"username": "bob", "password": testPassword},
	} {
		if rec := e.do(t, admin, "POST", "/api/v1/users", body); rec.Code != 400 {
			t.Errorf("%s: status = %d; want 400", name, rec.Code)
		}
	}

	// The new user can sign in but must change the password before doing anything else.
	rec = e.do(t, nil, "POST", "/api/v1/auth/login", map[string]string{"username": "eve", "password": testPassword})
	wantStatus(t, rec, 200)
	eveSession := &actor{cookie: sessionCookie(rec).Value}
	wantError(t, e.do(t, eveSession, "GET", "/api/v1/overview", nil), 403, "password_change_required")
	wantStatus(t, e.do(t, eveSession, "GET", "/api/v1/me", nil), 200)
	wantStatus(t, e.do(t, eveSession, "POST", "/api/v1/me/password", map[string]string{"current_password": testPassword, "new_password": "eve-picked-this-one"}), 204)
	wantStatus(t, e.do(t, eveSession, "GET", "/api/v1/overview", nil), 200)

	path := fmt.Sprintf("/api/v1/users/%d", eve.ID)
	rec = e.do(t, admin, "PATCH", path, map[string]any{"role": "operator"})
	wantStatus(t, rec, 200)
	if u := decode[userJSON](t, rec); u.Role != "operator" || u.Disabled {
		t.Fatalf("after role change = %+v", u)
	}
	e.wantAudit(t, "user.update", fmt.Sprintf("user:%d", eve.ID), admin.name)

	// Disabling ends the user's sessions at once.
	rec = e.do(t, admin, "PATCH", path, map[string]any{"disabled": true})
	if u := decode[userJSON](t, rec); !u.Disabled {
		t.Fatalf("after disable = %+v", u)
	}
	wantError(t, e.do(t, eveSession, "GET", "/api/v1/me", nil), 401, "unauthorized")
	wantError(t, e.do(t, nil, "POST", "/api/v1/auth/login", map[string]string{"username": "eve", "password": "eve-picked-this-one"}), 401, "invalid_credentials")
	wantStatus(t, e.do(t, admin, "PATCH", path, map[string]any{"disabled": false}), 200)

	// An administrator-set password must be changed at next sign-in.
	rec = e.do(t, admin, "PATCH", path, map[string]any{"password": "admin-chose-this-1"})
	wantStatus(t, rec, 200)
	if u := decode[userJSON](t, rec); !u.MustChangePassword {
		t.Fatalf("after password reset = %+v", u)
	}
	if strings.Contains(e.lastAudit(t).Detail, "admin-chose-this-1") {
		t.Fatal("the new password was written to the audit log")
	}
	wantStatus(t, e.do(t, nil, "POST", "/api/v1/auth/login", map[string]string{"username": "eve", "password": "admin-chose-this-1"}), 200)

	wantError(t, e.do(t, admin, "PATCH", path, map[string]any{}), 400, "bad_request")
	wantError(t, e.do(t, admin, "PATCH", path, map[string]any{"role": "root"}), 400, "bad_request")
	wantError(t, e.do(t, admin, "PATCH", path, map[string]any{"password": "short"}), 400, "bad_request")
	wantError(t, e.do(t, admin, "PATCH", path, map[string]any{"username": "x"}), 400, "bad_request")
	wantError(t, e.do(t, admin, "PATCH", "/api/v1/users/999", map[string]any{"role": "viewer"}), 404, "not_found")

	wantStatus(t, e.do(t, admin, "DELETE", path, nil), 204)
	e.wantAudit(t, "user.delete", fmt.Sprintf("user:%d", eve.ID), admin.name)
	wantError(t, e.do(t, admin, "DELETE", path, nil), 404, "not_found")
	wantError(t, e.do(t, admin, "DELETE", fmt.Sprintf("/api/v1/users/%d", admin.id), nil), 409, "cannot_delete_self")
}

func TestLastAdminIsProtected(t *testing.T) {
	e := newEnv(t) // "root" (id 1) is the only administrator
	ctx := context.Background()
	sid, _, err := e.srv.auth.CreateSession(ctx, 1, "ip", "ua")
	if err != nil {
		t.Fatal(err)
	}
	root := &actor{id: 1, name: "root", cookie: sid}

	wantError(t, e.do(t, root, "PATCH", "/api/v1/users/1", map[string]any{"role": "operator"}), 409, "last_admin")
	wantError(t, e.do(t, root, "PATCH", "/api/v1/users/1", map[string]any{"disabled": true}), 409, "last_admin")
	wantStatus(t, e.do(t, root, "PATCH", "/api/v1/users/1", map[string]any{"role": "admin"}), 200) // no-op is fine

	// With a second administrator the first may be demoted or deleted — by the other one.
	second := e.actor(t, auth.RoleAdmin)
	wantStatus(t, e.do(t, second, "PATCH", "/api/v1/users/1", map[string]any{"role": "operator"}), 200)
	wantError(t, e.do(t, second, "PATCH", fmt.Sprintf("/api/v1/users/%d", second.id), map[string]any{"disabled": true}), 409, "last_admin")

	// A disabled administrator does not count as a remaining one.
	third := e.actor(t, auth.RoleAdmin)
	wantStatus(t, e.do(t, second, "PATCH", fmt.Sprintf("/api/v1/users/%d", third.id), map[string]any{"disabled": true}), 200)
	wantError(t, e.do(t, second, "PATCH", fmt.Sprintf("/api/v1/users/%d", second.id), map[string]any{"role": "viewer"}), 409, "last_admin")
	wantStatus(t, e.do(t, second, "DELETE", fmt.Sprintf("/api/v1/users/%d", third.id), nil), 204) // deleting a disabled admin is fine
}

func TestAdminPasswordResetRaisesSecurityEvent(t *testing.T) {
	e := newEnv(t)
	var events [][2]string
	e.srv.OnSecurity(func(title, body string) { events = append(events, [2]string{title, body}) })
	admin, viewer := e.actor(t, auth.RoleAdmin), e.actor(t, auth.RoleViewer)

	wantStatus(t, e.do(t, admin, "PATCH", fmt.Sprintf("/api/v1/users/%d", viewer.id), map[string]any{"password": "new-password-123"}), 200)
	if len(events) != 0 {
		t.Fatalf("resetting a viewer's password raised %+v", events)
	}
	wantStatus(t, e.do(t, admin, "PATCH", "/api/v1/users/1", map[string]any{"password": "new-password-123"}), 200)
	if len(events) != 1 || !strings.Contains(events[0][0], "password was reset") || !strings.Contains(events[0][1], "root") || !strings.Contains(events[0][1], admin.name) {
		t.Fatalf("security events = %+v", events)
	}
}

func TestAuditLogPaging(t *testing.T) {
	e := newEnv(t)
	admin, op := e.actor(t, auth.RoleAdmin), e.actor(t, auth.RoleOperator)
	for i := 0; i < 5; i++ {
		wantStatus(t, e.do(t, op, "POST", "/api/v1/devices", map[string]string{"name": fmt.Sprintf("dev-%d", i)}), 201)
	}
	wantError(t, e.do(t, nil, "POST", "/api/v1/auth/login", map[string]string{"username": "ghost", "password": "x"}), 401, "invalid_credentials")

	rec := e.do(t, admin, "GET", "/api/v1/audit?limit=4", nil)
	wantStatus(t, rec, 200)
	page1 := decode[list[auditJSON]](t, rec)
	if len(page1.Items) != 4 || page1.NextCursor == nil {
		t.Fatalf("page 1 = %d items, next %v", len(page1.Items), page1.NextCursor)
	}
	first := page1.Items[0]
	if first.Action != "login.fail" || first.Username != "ghost" || first.UserID != nil || first.IP != "192.0.2.1" ||
		string(first.Detail) != `{"reason":"credentials"}` || first.At != e.clk.Now().UnixMilli() {
		t.Fatalf("newest entry = %+v (%s)", first, first.Detail)
	}
	if second := page1.Items[1]; second.Action != "device.create" || second.Username != op.name || second.UserID == nil || *second.UserID != op.id {
		t.Fatalf("second entry = %+v", second)
	}

	rec = e.do(t, admin, "GET", "/api/v1/audit?limit=4&cursor="+*page1.NextCursor, nil)
	page2 := decode[list[auditJSON]](t, rec)
	if len(page2.Items) != 2 || page2.NextCursor != nil {
		t.Fatalf("page 2 = %d items, next %v; want the remaining 2 and no cursor", len(page2.Items), page2.NextCursor)
	}
	if page2.Items[0].ID >= page1.Items[3].ID {
		t.Fatal("page 2 does not continue below page 1")
	}

	wantError(t, e.do(t, admin, "GET", "/api/v1/audit?limit=0", nil), 400, "bad_request")
	wantError(t, e.do(t, admin, "GET", "/api/v1/audit?cursor=abc", nil), 400, "bad_request")
}

func TestLastAdminRaceGuard(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	a, b := e.actor(t, auth.RoleAdmin), e.actor(t, auth.RoleAdmin)
	// Root is demoted so that A and B are the only administrators.
	role := "viewer"
	if err := e.st.UpdateUserAdmin(ctx, 1, &role, nil); err != nil {
		t.Fatal(err)
	}
	// B is disabled behind the handler's back, so A is now the only enabled admin.
	yes := true
	if err := e.st.UpdateUserAdmin(ctx, b.id, nil, &yes); err != nil {
		t.Fatal(err)
	}
	wantError(t, e.do(t, a, "PATCH", fmt.Sprintf("/api/v1/users/%d", a.id), map[string]any{"disabled": true}), 409, "last_admin")
	u, err := e.st.UserByID(ctx, a.id)
	if err != nil {
		t.Fatal(err)
	}
	if u.Disabled || u.Role != "admin" {
		t.Fatalf("admin A changed despite 409: %+v", u)
	}
}

func TestAuditDetailAlwaysJSONObject(t *testing.T) {
	e := newEnv(t)
	admin := e.actor(t, auth.RoleAdmin)
	rec := e.do(t, admin, "GET", "/api/v1/audit", nil)
	wantStatus(t, rec, 200)
	if l := decode[list[auditJSON]](t, rec); l.Items == nil {
		t.Fatal("items must be [] not null")
	}
	// Rows with an empty or non-object detail must still render as an object.
	for _, d := range []string{"", "null", "[1]", "{broken"} {
		if err := e.st.AppendAudit(context.Background(), store.AuditEntry{At: 1, Username: "x", IP: "ip", Action: "t.detail", Target: "t", Detail: d}); err != nil {
			t.Fatal(err)
		}
	}
	rec = e.do(t, admin, "GET", "/api/v1/audit?limit=4", nil)
	wantStatus(t, rec, 200)
	for _, it := range decode[list[auditJSON]](t, rec).Items {
		if string(it.Detail) != "{}" {
			t.Errorf("detail = %s; want {}", it.Detail)
		}
	}
}

// An administrator's password reset in the panel lifts the user's sign-in
// lockout at once, like "ovp-hub user reset-password" does.
func TestAdminPasswordResetLiftsLockout(t *testing.T) {
	e := newEnv(t)
	admin, viewer := e.actor(t, auth.RoleAdmin), e.actor(t, auth.RoleViewer)
	login := func(password, ip string) *httptest.ResponseRecorder {
		req := e.newReq(t, nil, "POST", "/api/v1/auth/login", map[string]string{"username": viewer.name, "password": password})
		req.RemoteAddr = ip + ":5555"
		return e.send(t, req)
	}
	// Failures from different addresses lock the user name, not an address.
	for i := 0; i < auth.LoginMaxFailures; i++ {
		login("wrong-password", fmt.Sprintf("198.51.100.%d", i+1))
	}
	wantError(t, login("wrong-password", "198.51.100.50"), 429, "locked")

	wantStatus(t, e.do(t, admin, "PATCH", fmt.Sprintf("/api/v1/users/%d", viewer.id), map[string]any{"password": "admin-chose-this-1"}), 200)
	wantStatus(t, login("admin-chose-this-1", "198.51.100.51"), 200)
	if _, ok, err := e.st.GetSetting(context.Background(), "login_unlock:user:"+viewer.name); err != nil || ok {
		t.Fatalf("unlock record left behind (ok %v, err %v)", ok, err)
	}
}
