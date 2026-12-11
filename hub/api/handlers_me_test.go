package api

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
)

type meJSON struct {
	User     userJSON `json:"user"`
	ViaToken bool     `json:"via_token"`
	ReadOnly bool     `json:"read_only"`
}

type apiTokenCreatedJSON struct {
	APIToken apiTokenJSON `json:"api_token"`
	Token    string       `json:"token"`
}

// enableTOTP turns two-step verification on for a through the service and
// returns the secret and the recovery codes.
func (e *env) enableTOTP(t *testing.T, a *actor) (string, []string) {
	t.Helper()
	ctx := context.Background()
	secretB32, _, err := e.srv.auth.BeginTOTP(ctx, a.id)
	if err != nil {
		t.Fatal(err)
	}
	code, err := auth.TOTPCode(secretB32, e.clk.Now())
	if err != nil {
		t.Fatal(err)
	}
	recovery, err := e.srv.auth.ConfirmTOTP(ctx, a.id, code)
	if err != nil {
		t.Fatal(err)
	}
	// A TOTP code works once: the confirming code is used up, so move on to
	// the next time step for currentTOTP.
	e.clk.Advance(30 * time.Second)
	return secretB32, recovery
}

// currentTOTP is the code an authenticator app shows for the secret right now.
func (e *env) currentTOTP(t *testing.T, secretB32 string) string {
	t.Helper()
	code, err := auth.TOTPCode(secretB32, e.clk.Now())
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// wrongTOTP returns a 6-digit code the secret does not accept right now.
func (e *env) wrongTOTP(t *testing.T, secretB32 string) string {
	t.Helper()
	for _, c := range []string{"000000", "111111", "222222", "333333"} {
		if !auth.VerifyTOTP(secretB32, c, e.clk.Now()) {
			return c
		}
	}
	t.Fatal("no wrong TOTP code found")
	return ""
}

func (e *env) totpEnabled(t *testing.T, id int64) bool {
	t.Helper()
	u, err := e.st.UserByID(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return u.TOTPSecretEnc != nil
}

func TestGetAndPatchMe(t *testing.T) {
	e := newEnv(t)
	a := e.actor(t, auth.RoleOperator)

	rec := e.do(t, a, "GET", "/api/v1/me", nil)
	wantStatus(t, rec, 200)
	me := decode[meJSON](t, rec)
	if me.User.ID != a.id || me.User.Username != a.name || me.User.Role != "operator" || me.ViaToken || me.ReadOnly {
		t.Fatalf("me = %+v", me)
	}
	rec = e.do(t, e.tokenActor(t, auth.RoleViewer, "read"), "GET", "/api/v1/me", nil)
	if me := decode[meJSON](t, rec); !me.ViaToken || !me.ReadOnly || me.User.Role != "viewer" {
		t.Fatalf("me via read token = %+v", me)
	}

	rec = e.do(t, a, "PATCH", "/api/v1/me", map[string]string{"locale": "zh-CN"})
	wantStatus(t, rec, 200)
	if u := decode[userJSON](t, rec); u.Locale != "zh-CN" {
		t.Fatalf("locale = %q", u.Locale)
	}
	e.wantAudit(t, "me.locale", fmt.Sprintf("user:%d", a.id), a.name)
	wantStatus(t, e.do(t, a, "PATCH", "/api/v1/me", map[string]string{"locale": ""}), 200)
	wantError(t, e.do(t, a, "PATCH", "/api/v1/me", map[string]string{"locale": "fr"}), 400, "bad_request")
	wantError(t, e.do(t, a, "PATCH", "/api/v1/me", map[string]string{}), 400, "bad_request")
	wantError(t, e.do(t, a, "PATCH", "/api/v1/me", map[string]string{"role": "admin"}), 400, "bad_request")
}

func TestChangeOwnPassword(t *testing.T) {
	e := newEnv(t)
	a := e.actor(t, auth.RoleViewer)
	ctx := context.Background()
	otherSession, _, err := e.srv.auth.CreateSession(ctx, a.id, "ip", "ua")
	if err != nil {
		t.Fatal(err)
	}
	u, err := e.st.UserByID(ctx, a.id)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.SetUserPassword(ctx, a.id, u.PasswordHash, true); err != nil { // forced change pending
		t.Fatal(err)
	}

	body := func(cur, next string) map[string]string {
		return map[string]string{"current_password": cur, "new_password": next}
	}
	wantError(t, e.do(t, a, "POST", "/api/v1/me/password", body("wrong-password", "brand-new-password")), 400, "invalid_password")
	wantError(t, e.do(t, a, "POST", "/api/v1/me/password", body(testPassword, "short")), 400, "bad_request")
	wantError(t, e.do(t, a, "POST", "/api/v1/me/password", body(testPassword, strings.Repeat("x", 257))), 400, "bad_request")

	wantStatus(t, e.do(t, a, "POST", "/api/v1/me/password", body(testPassword, "brand-new-password")), 204)
	e.wantAudit(t, "me.password", fmt.Sprintf("user:%d", a.id), a.name)

	rec := e.do(t, a, "GET", "/api/v1/me", nil) // the current session survives
	wantStatus(t, rec, 200)
	if decode[meJSON](t, rec).User.MustChangePassword {
		t.Fatal("must_change_password still set")
	}
	wantError(t, e.do(t, &actor{cookie: otherSession}, "GET", "/api/v1/me", nil), 401, "unauthorized")
	wantStatus(t, e.do(t, nil, "POST", "/api/v1/auth/login", map[string]string{"username": a.name, "password": "brand-new-password"}), 200)

	tok := e.tokenActor(t, auth.RoleViewer, "write")
	wantError(t, e.do(t, tok, "POST", "/api/v1/me/password", body(testPassword, "brand-new-password")), 403, "session_required")
}

func TestChangeOwnPasswordLockout(t *testing.T) {
	e := newEnv(t)
	var events [][2]string
	e.srv.OnSecurity(func(title, body string) { events = append(events, [2]string{title, body}) })
	a := e.actor(t, auth.RoleViewer)

	bad := map[string]string{"current_password": "wrong-password", "new_password": "brand-new-password"}
	for i := 0; i < auth.LoginMaxFailures-1; i++ {
		wantError(t, e.do(t, a, "POST", "/api/v1/me/password", bad), 400, "invalid_password")
	}
	rec := e.do(t, a, "POST", "/api/v1/me/password", bad)
	wantError(t, rec, 429, "locked")
	if got := rec.Header().Get("Retry-After"); got != "900" {
		t.Fatalf("Retry-After = %q; want 900", got)
	}
	e.wantAudit(t, "login.locked", "user:"+a.name, a.name)
	if len(events) != 1 || !strings.Contains(events[0][0], "Login locked") || !strings.Contains(events[0][1], a.name) {
		t.Fatalf("security events = %+v", events)
	}

	// The right password does not help while locked, and no second event fires.
	good := map[string]string{"current_password": testPassword, "new_password": "brand-new-password"}
	rec = e.do(t, a, "POST", "/api/v1/me/password", good)
	wantError(t, rec, 429, "locked")
	if got := rec.Header().Get("Retry-After"); got != "900" {
		t.Fatalf("Retry-After while locked = %q; want 900", got)
	}
	if len(events) != 1 {
		t.Fatalf("%d security events; want 1", len(events))
	}
	// The lockout is shared with sign-in.
	wantError(t, e.do(t, nil, "POST", "/api/v1/auth/login", map[string]string{"username": a.name, "password": testPassword}), 429, "locked")

	e.clk.Advance(auth.LoginLockout)
	wantStatus(t, e.do(t, a, "POST", "/api/v1/me/password", good), 204)
}

// A successful change does not reset the failure counters.
func TestChangeOwnPasswordSuccessDoesNotReset(t *testing.T) {
	e := newEnv(t)
	a := e.actor(t, auth.RoleViewer)
	const path = "/api/v1/me/password"

	for i := 0; i < auth.LoginMaxFailures-1; i++ {
		wantError(t, e.do(t, a, "POST", path, map[string]string{"current_password": "wrong-password", "new_password": "brand-new-password"}), 400, "invalid_password")
	}
	wantStatus(t, e.do(t, a, "POST", path, map[string]string{"current_password": testPassword, "new_password": "brand-new-password"}), 204)
	rec := e.do(t, a, "POST", path, map[string]string{"current_password": "wrong-password", "new_password": "even-newer-password"})
	wantError(t, rec, 429, "locked")
	if got := rec.Header().Get("Retry-After"); got != "900" {
		t.Fatalf("Retry-After = %q; want 900", got)
	}
	// The new password is still in place.
	e.clk.Advance(auth.LoginLockout)
	wantStatus(t, e.do(t, nil, "POST", "/api/v1/auth/login", map[string]string{"username": a.name, "password": "brand-new-password"}), 200)
}

func TestTOTPEnrolmentOverAPI(t *testing.T) {
	e := newEnv(t)
	a := e.actor(t, auth.RoleViewer)

	wantError(t, e.do(t, a, "POST", "/api/v1/me/totp/confirm", map[string]string{"code": "123456"}), 409, "totp_not_started")

	rec := e.do(t, a, "POST", "/api/v1/me/totp/begin", nil)
	wantStatus(t, rec, 200)
	begin := decode[map[string]string](t, rec)
	if len(begin["secret"]) != 32 || !strings.HasPrefix(begin["otpauth_uri"], "otpauth://totp/OmniViewPlus:"+a.name+"?") {
		t.Fatalf("begin = %v", begin)
	}
	wantError(t, e.do(t, a, "POST", "/api/v1/me/totp/confirm", map[string]string{"code": e.wrongTOTP(t, begin["secret"])}), 400, "invalid_totp")

	code := e.currentTOTP(t, begin["secret"])
	rec = e.do(t, a, "POST", "/api/v1/me/totp/confirm", map[string]string{"code": code})
	wantStatus(t, rec, 200)
	if codes := decode[map[string][]string](t, rec)["recovery_codes"]; len(codes) != 8 {
		t.Fatalf("recovery codes = %v", codes)
	}
	e.wantAudit(t, "me.totp.enable", fmt.Sprintf("user:%d", a.id), a.name)
	if !decode[meJSON](t, e.do(t, a, "GET", "/api/v1/me", nil)).User.TOTPEnabled {
		t.Fatal("totp_enabled = false after confirm")
	}
	wantError(t, e.do(t, a, "POST", "/api/v1/me/totp/begin", nil), 409, "totp_already_enabled")

	e.clk.Advance(30 * time.Second)
	off := map[string]string{"current_password": testPassword, "totp": e.currentTOTP(t, begin["secret"])}
	wantStatus(t, e.do(t, a, "POST", "/api/v1/me/totp/disable", off), 204)
	e.wantAudit(t, "me.totp.disable", fmt.Sprintf("user:%d", a.id), a.name)
	if decode[meJSON](t, e.do(t, a, "GET", "/api/v1/me", nil)).User.TOTPEnabled {
		t.Fatal("totp_enabled = true after disable")
	}

	tok := e.tokenActor(t, auth.RoleViewer, "write")
	wantError(t, e.do(t, tok, "POST", "/api/v1/me/totp/begin", nil), 403, "session_required")
	wantError(t, e.do(t, tok, "POST", "/api/v1/me/totp/confirm", map[string]string{"code": "1"}), 403, "session_required")
	wantError(t, e.do(t, tok, "POST", "/api/v1/me/totp/disable", off), 403, "session_required")
}

func TestDisableTOTPNeedsPasswordAndCode(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	a := e.actor(t, auth.RoleViewer)
	const path = "/api/v1/me/totp/disable"
	body := func(pw, code string) map[string]string {
		return map[string]string{"current_password": pw, "totp": code}
	}

	wantError(t, e.do(t, a, "POST", path, body(testPassword, "123456")), 409, "totp_not_enabled")

	secretB32, _ := e.enableTOTP(t, a)
	wantError(t, e.do(t, a, "POST", path, body("wrong-password", e.currentTOTP(t, secretB32))), 400, "invalid_password")
	wantError(t, e.do(t, a, "POST", path, body(testPassword, e.wrongTOTP(t, secretB32))), 400, "invalid_totp")
	wantError(t, e.do(t, a, "POST", path, body(testPassword, "")), 400, "invalid_totp")
	wantError(t, e.do(t, a, "POST", path, map[string]string{"current_password": testPassword}), 400, "invalid_totp")
	wantError(t, e.do(t, a, "POST", path, map[string]string{"current_password": testPassword, "totp": "1", "extra": "x"}), 400, "bad_request")
	if !e.totpEnabled(t, a.id) {
		t.Fatal("two-step verification was turned off by a failed request")
	}

	// An API token, even of the same user, cannot turn it off.
	plain, _, err := e.srv.auth.CreateAPIToken(ctx, a.id, "t", "write", nil)
	if err != nil {
		t.Fatal(err)
	}
	wantError(t, e.do(t, &actor{token: plain}, "POST", path, body(testPassword, e.currentTOTP(t, secretB32))), 403, "session_required")
	if !e.totpEnabled(t, a.id) {
		t.Fatal("two-step verification was turned off with an API token")
	}

	// Success ends the caller's other sessions and keeps the current one.
	other, _, err := e.srv.auth.CreateSession(ctx, a.id, "198.51.100.7", "other")
	if err != nil {
		t.Fatal(err)
	}
	bystander := e.actor(t, auth.RoleViewer) // someone else's session is untouched
	wantStatus(t, e.do(t, &actor{cookie: other}, "GET", "/api/v1/me", nil), 200)
	wantStatus(t, e.do(t, a, "POST", path, body(testPassword, e.currentTOTP(t, secretB32))), 204)
	e.wantAudit(t, "me.totp.disable", fmt.Sprintf("user:%d", a.id), a.name)
	if e.totpEnabled(t, a.id) {
		t.Fatal("two-step verification still on")
	}
	wantStatus(t, e.do(t, a, "GET", "/api/v1/me", nil), 200)
	wantError(t, e.do(t, &actor{cookie: other}, "GET", "/api/v1/me", nil), 401, "unauthorized")
	wantStatus(t, e.do(t, bystander, "GET", "/api/v1/me", nil), 200)

	wantError(t, e.do(t, a, "POST", path, body(testPassword, e.currentTOTP(t, secretB32))), 409, "totp_not_enabled")
}

func TestDisableTOTPWithRecoveryCode(t *testing.T) {
	e := newEnv(t)
	a := e.actor(t, auth.RoleViewer)
	_, recovery := e.enableTOTP(t, a)

	body := map[string]string{"current_password": testPassword, "totp": recovery[3]}
	wantStatus(t, e.do(t, a, "POST", "/api/v1/me/totp/disable", body), 204)
	if e.totpEnabled(t, a.id) {
		t.Fatal("two-step verification still on")
	}
	e.wantAudit(t, "me.totp.disable", fmt.Sprintf("user:%d", a.id), a.name)

	// The recovery codes died with the old secret.
	secretB32, _ := e.enableTOTP(t, a)
	wantError(t, e.do(t, a, "POST", "/api/v1/me/totp/disable", body), 400, "invalid_totp")
	body["totp"] = e.currentTOTP(t, secretB32)
	wantStatus(t, e.do(t, a, "POST", "/api/v1/me/totp/disable", body), 204)
}

func TestDisableTOTPLockout(t *testing.T) {
	e := newEnv(t)
	var events [][2]string
	e.srv.OnSecurity(func(title, body string) { events = append(events, [2]string{title, body}) })
	a := e.actor(t, auth.RoleViewer)
	secretB32, _ := e.enableTOTP(t, a)
	const path = "/api/v1/me/totp/disable"

	bad := map[string]string{"current_password": "wrong-password", "totp": e.currentTOTP(t, secretB32)}
	for i := 0; i < auth.LoginMaxFailures-1; i++ {
		wantError(t, e.do(t, a, "POST", path, bad), 400, "invalid_password")
	}
	rec := e.do(t, a, "POST", path, bad)
	wantError(t, rec, 429, "locked")
	if got := rec.Header().Get("Retry-After"); got != "900" {
		t.Fatalf("Retry-After = %q; want 900", got)
	}
	e.wantAudit(t, "login.locked", "user:"+a.name, a.name)
	if len(events) != 1 || !strings.Contains(events[0][0], "Login locked") || !strings.Contains(events[0][1], a.name) {
		t.Fatalf("security events = %+v", events)
	}

	good := map[string]string{"current_password": testPassword, "totp": e.currentTOTP(t, secretB32)}
	wantError(t, e.do(t, a, "POST", path, good), 429, "locked")
	if len(events) != 1 || !e.totpEnabled(t, a.id) {
		t.Fatalf("%d security events, totp enabled %v; want 1 and true", len(events), e.totpEnabled(t, a.id))
	}

	e.clk.Advance(auth.LoginLockout)
	good["totp"] = e.currentTOTP(t, secretB32)
	wantStatus(t, e.do(t, a, "POST", path, good), 204)
}

// Wrong codes with the right password are failures too.
func TestDisableTOTPWrongCodesLockOut(t *testing.T) {
	e := newEnv(t)
	a := e.actor(t, auth.RoleViewer)
	secretB32, _ := e.enableTOTP(t, a)
	const path = "/api/v1/me/totp/disable"

	bad := map[string]string{"current_password": testPassword, "totp": e.wrongTOTP(t, secretB32)}
	for i := 0; i < auth.LoginMaxFailures-1; i++ {
		wantError(t, e.do(t, a, "POST", path, bad), 400, "invalid_totp")
	}
	rec := e.do(t, a, "POST", path, bad)
	wantError(t, rec, 429, "locked")
	if got := rec.Header().Get("Retry-After"); got != "900" {
		t.Fatalf("Retry-After = %q; want 900", got)
	}
	e.wantAudit(t, "login.locked", "user:"+a.name, a.name)
	good := map[string]string{"current_password": testPassword, "totp": e.currentTOTP(t, secretB32)}
	wantError(t, e.do(t, a, "POST", path, good), 429, "locked")
	if !e.totpEnabled(t, a.id) {
		t.Fatal("two-step verification was turned off while locked")
	}
}

func TestOwnAPITokens(t *testing.T) {
	e := newEnv(t)
	a, other := e.actor(t, auth.RoleOperator), e.actor(t, auth.RoleOperator)

	rec := e.do(t, a, "GET", "/api/v1/me/tokens", nil)
	wantStatus(t, rec, 200)
	if got := strings.TrimSpace(rec.Body.String()); got != `{"items":[],"next_cursor":null}` {
		t.Fatalf("empty list = %s", got)
	}

	exp := e.clk.Now().Add(24 * time.Hour).UnixMilli()
	rec = e.do(t, a, "POST", "/api/v1/me/tokens", map[string]any{"name": "widget", "scope": "read", "expires_at": exp})
	wantStatus(t, rec, 201)
	created := decode[apiTokenCreatedJSON](t, rec)
	if !strings.HasPrefix(created.Token, "ovp_pat_") || len(created.Token) != 51 ||
		created.APIToken.Name != "widget" || created.APIToken.Scope != "read" ||
		created.APIToken.ExpiresAt == nil || *created.APIToken.ExpiresAt != exp || created.APIToken.LastUsedAt != nil {
		t.Fatalf("created = %+v", created)
	}
	e.wantAudit(t, "token.create", fmt.Sprintf("token:%d", created.APIToken.ID), a.name)
	if strings.Contains(e.lastAudit(t).Detail, created.Token) {
		t.Fatal("the plain token was written to the audit log")
	}

	// The new token works and is read-only.
	bearer := &actor{token: created.Token}
	wantStatus(t, e.do(t, bearer, "GET", "/api/v1/me", nil), 200)
	wantError(t, e.do(t, bearer, "PATCH", "/api/v1/me", map[string]string{"locale": "en"}), 403, "read_only_token")

	list := decode[list[apiTokenJSON]](t, e.do(t, a, "GET", "/api/v1/me/tokens", nil))
	if len(list.Items) != 1 || list.Items[0].ID != created.APIToken.ID || list.Items[0].LastUsedAt == nil || list.NextCursor != nil {
		t.Fatalf("list = %+v", list)
	}

	for name, body := range map[string]map[string]any{
		"no name":        {"name": "", "scope": "read"},
		"bad scope":      {"name": "x", "scope": "admin"},
		"expired":        {"name": "x", "scope": "read", "expires_at": e.clk.Now().UnixMilli()},
		"unknown fields": {"name": "x", "scope": "read", "role": "admin"},
	} {
		if rec := e.do(t, a, "POST", "/api/v1/me/tokens", body); rec.Code != 400 {
			t.Errorf("%s: status = %d; want 400", name, rec.Code)
		}
	}

	path := fmt.Sprintf("/api/v1/me/tokens/%d", created.APIToken.ID)
	wantError(t, e.do(t, other, "DELETE", path, nil), 404, "not_found") // not yours
	wantError(t, e.do(t, a, "DELETE", "/api/v1/me/tokens/abc", nil), 404, "not_found")
	wantStatus(t, e.do(t, a, "DELETE", path, nil), 204)
	e.wantAudit(t, "token.delete", fmt.Sprintf("token:%d", created.APIToken.ID), a.name)
	wantError(t, e.do(t, bearer, "GET", "/api/v1/me", nil), 401, "unauthorized")

	write := e.tokenActor(t, auth.RoleOperator, "write")
	wantError(t, e.do(t, write, "POST", "/api/v1/me/tokens", map[string]any{"name": "x", "scope": "write"}), 403, "session_required")
	wantError(t, e.do(t, write, "DELETE", path, nil), 403, "session_required")
}
