package sso

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

const (
	meOIDCPath = "/api/v1/me/oidc"
	meLinkPath = "/api/v1/me/oidc/link"
)

type meOIDCBody struct {
	Enabled   bool `json:"enabled"`
	Linked    bool `json:"linked"`
	CanUnlink bool `json:"can_unlink"`
}

// meOIDC reads GET /api/v1/me/oidc with the role's API token; Do checks the contract.
func meOIDC(t *testing.T, e *hubtest.Env, role auth.Role) meOIDCBody {
	t.Helper()
	resp := e.Do(role, http.MethodGet, meOIDCPath, nil)
	if resp.Status != http.StatusOK {
		t.Fatalf("GET %s as %s = %d %s", meOIDCPath, role, resp.Status, resp.Body)
	}
	var got meOIDCBody
	resp.JSON(&got)
	return got
}

// linkBody is the body of POST /api/v1/me/oidc/link (D24).
func linkBody(password, totp string) map[string]string {
	b := map[string]string{"current_password": password}
	if totp != "" {
		b["totp"] = totp
	}
	return b
}

// startLink posts the link request from the browser session sess and, on
// success, returns the provider URL and the flow cookie.
func startLink(t *testing.T, f *flowFixture, sess *http.Cookie, body any) (string, *http.Cookie) {
	t.Helper()
	rec := browse(t, f.e, http.MethodPost, meLinkPath, body, sess)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST link = %d %s", rec.Code, rec.Body)
	}
	got := decodeBody[map[string]string](t, rec.Body.Bytes())
	authURL := got["redirect_url"]
	if len(got) != 1 || !strings.HasPrefix(authURL, f.idp.Issuer()+"/authorize?") {
		t.Fatalf("link response = %v", got)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}
	flowCk := findCookie(rec.Header(), flowCookieName)
	if flowCk == nil {
		t.Fatal("link did not set the flow cookie")
	}
	return authURL, flowCk
}

// auditDetails returns the detail JSON of every audit row with the action.
func auditDetails(t *testing.T, e *hubtest.Env, action string) []string {
	t.Helper()
	if err := e.Store.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	rows, err := e.Store.Reader().Query(`SELECT detail FROM audit_log WHERE action = ? ORDER BY id`, action)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			t.Fatal(err)
		}
		out = append(out, d)
	}
	return out
}

func TestMeOIDC_LinkThenSignInThenUnlink(t *testing.T) {
	ctx := context.Background()
	f := newFlowFixture(t, nil) // auto_create off
	viewer := f.e.UserID(auth.RoleViewer)

	// Not linked yet.
	if got := meOIDC(t, f.e, auth.RoleViewer); !got.Enabled || got.Linked || got.CanUnlink {
		t.Fatalf("before link = %+v", got)
	}

	// Start linking from a browser session (password login as the viewer).
	sess := sessionOf(t, f.e, auth.RoleViewer)
	authURL, flowCk := startLink(t, f, sess, linkBody(hubtest.Password, ""))
	if n := f.audits(t, "user.oidc_link_start"); n != 1 {
		t.Fatalf("user.oidc_link_start rows = %d, want 1", n)
	}

	code, state := f.idp.Authorize(authURL)
	cb := f.callback(t, url.Values{"code": {code}, "state": {state}}, flowCk, sess)
	if u := redirectTo(t, cb.Code, cb.Header()); u.Path != "/account" || u.Query().Get("oidc_linked") != "1" {
		t.Fatalf("callback Location = %s", u)
	}

	if got := meOIDC(t, f.e, auth.RoleViewer); !got.Linked || !got.CanUnlink {
		t.Fatalf("after link = %+v", got)
	}

	// The viewer can now sign in through the provider although auto_create is off.
	login := f.login(t)
	if sessionCookie(login.Header()) == nil {
		t.Fatalf("sign-in after link failed: %s", login.Header().Get("Location"))
	}
	if u, err := f.e.Store.UserByOIDCSubject(ctx, f.key("sub-alice")); err != nil || u.ID != viewer {
		t.Fatalf("linked user = %+v, %v", u, err)
	}

	// Unlink.
	resp := f.e.Do(auth.RoleViewer, http.MethodDelete, meOIDCPath, nil)
	if resp.Status != http.StatusOK {
		t.Fatalf("DELETE = %d %s", resp.Status, resp.Body)
	}
	var got meOIDCBody
	resp.JSON(&got)
	if got.Linked || got.CanUnlink {
		t.Fatalf("after unlink = %+v", got)
	}
	u, _ := f.e.Store.OIDCUserByID(ctx, viewer)
	if u.Subject != "" {
		t.Fatalf("subject after unlink = %q", u.Subject)
	}
	if n := f.audits(t, "user.oidc_unlink"); n != 1 {
		t.Fatalf("user.oidc_unlink rows = %d, want 1", n)
	}
	// The identity no longer signs in.
	again := f.login(t)
	wantLoginError(t, again.Code, again.Header(), "not_authorized")
}

func TestMeOIDC_LinkNeedsBrowserSession(t *testing.T) {
	f := newFlowFixture(t, nil)
	resp := f.e.Do(auth.RoleViewer, http.MethodPost, meLinkPath, linkBody(hubtest.Password, ""))
	if resp.Status != http.StatusForbidden || resp.ErrorCode() != "session_required" {
		t.Fatalf("link with API token = %d %s", resp.Status, resp.Body)
	}

	for _, c := range []struct{ method, path string }{
		{http.MethodGet, meOIDCPath},
		{http.MethodPost, meLinkPath},
		{http.MethodDelete, meOIDCPath},
	} {
		if resp := f.e.Do(hubtest.Anonymous, c.method, c.path, nil); resp.Status != http.StatusUnauthorized {
			t.Fatalf("anonymous %s %s = %d, want 401", c.method, c.path, resp.Status)
		}
	}
}

func TestMeOIDC_LinkWhenDisabled(t *testing.T) {
	e, _ := newFixture(t, hubtest.Origin, nil) // OIDC never enabled
	sess := sessionOf(t, e, auth.RoleViewer)
	out := browse(t, e, http.MethodPost, meLinkPath, linkBody(hubtest.Password, ""), sess)
	if out.Code != http.StatusNotFound || errorCode(out) != "oidc_disabled" {
		t.Fatalf("link while disabled = %d %s", out.Code, out.Body)
	}
	if got := meOIDC(t, e, auth.RoleViewer); got.Enabled || got.Linked {
		t.Fatalf("GET while disabled = %+v", got)
	}
	// The disabled check comes before the password: a wrong one is not counted.
	for range 6 {
		out = browse(t, e, http.MethodPost, meLinkPath, linkBody("wrong password 123", ""), sess)
		if out.Code != http.StatusNotFound {
			t.Fatalf("link while disabled, wrong password = %d %s", out.Code, out.Body)
		}
	}
	sessionOf(t, e, auth.RoleViewer) // not locked
}

func TestMeOIDC_UnlinkRefusedWhenItWouldLockOut(t *testing.T) {
	ctx := context.Background()

	// A user created by OIDC has no password: unlink is refused. That user has
	// no API token, so these two requests use its browser session.
	f := newFlowFixture(t, func(s *Settings) { s.AutoCreate = true })
	sess := sessionCookie(f.login(t).Header())
	if sess == nil {
		t.Fatal("sign-in failed")
	}
	rec := browse(t, f.e, http.MethodGet, meOIDCPath, nil, sess)
	if got := decodeBody[meOIDCBody](t, rec.Body.Bytes()); !got.Linked || got.CanUnlink {
		t.Fatalf("oidc-only user = %+v", got)
	}
	rec = browse(t, f.e, http.MethodDelete, meOIDCPath, map[string]any{}, sess)
	if rec.Code != http.StatusConflict || errorCode(rec) != "no_password" {
		t.Fatalf("unlink oidc-only user = %d %s", rec.Code, rec.Body)
	}

	// A non-admin with a password cannot unlink while password login is admin-only.
	// The operator's token is enough here, so Do also checks the 409 against the contract.
	f = newFlowFixture(t, func(s *Settings) { s.DisablePasswordLogin = true })
	if err := f.e.Store.LinkOIDCSubject(ctx, f.e.UserID(auth.RoleOperator), f.key("sub-alice")); err != nil {
		t.Fatal(err)
	}
	if got := meOIDC(t, f.e, auth.RoleOperator); !got.Linked || got.CanUnlink {
		t.Fatalf("operator under admin-only password login = %+v", got)
	}
	resp := f.e.Do(auth.RoleOperator, http.MethodDelete, meOIDCPath, nil)
	if resp.Status != http.StatusConflict || resp.ErrorCode() != "password_login_disabled" {
		t.Fatalf("unlink under admin-only password login = %d %s", resp.Status, resp.Body)
	}
	if u, _ := f.e.Store.OIDCUserByID(ctx, f.e.UserID(auth.RoleOperator)); u.Subject == "" {
		t.Fatal("the refused unlink removed the link")
	}

	// An admin keeps password login, so an admin may unlink under the restriction.
	if err := f.e.Store.LinkOIDCSubject(ctx, f.e.UserID(auth.RoleAdmin), f.key("sub-admin")); err != nil {
		t.Fatal(err)
	}
	if got := meOIDC(t, f.e, auth.RoleAdmin); !got.Linked || !got.CanUnlink {
		t.Fatalf("admin under admin-only password login = %+v", got)
	}
	if resp := f.e.Do(auth.RoleAdmin, http.MethodDelete, meOIDCPath, nil); resp.Status != http.StatusOK {
		t.Fatalf("admin unlink = %d %s", resp.Status, resp.Body)
	}
}

// D24: the link request needs the current password, and a wrong one counts
// toward the same lockout as a sign-in.
func TestMeOIDC_LinkNeedsCurrentPassword(t *testing.T) {
	f := newFlowFixture(t, nil)
	sess := sessionOf(t, f.e, auth.RoleViewer)

	for _, body := range []any{map[string]any{}, linkBody("", ""), linkBody("wrong password 123", "")} {
		rec := browse(t, f.e, http.MethodPost, meLinkPath, body, sess)
		if rec.Code != http.StatusBadRequest || errorCode(rec) != "invalid_password" {
			t.Fatalf("link with %v = %d %s", body, rec.Code, rec.Body)
		}
		if findCookie(rec.Header(), flowCookieName) != nil {
			t.Fatal("a refused link set the flow cookie")
		}
	}
	if n := f.audits(t, "user.oidc_link_start"); n != 0 {
		t.Fatalf("user.oidc_link_start rows = %d, want 0", n)
	}
	fails := auditDetails(t, f.e, "user.oidc_link_fail")
	if len(fails) != 3 {
		t.Fatalf("user.oidc_link_fail rows = %d, want 3", len(fails))
	}
	for _, d := range fails {
		if !strings.Contains(d, `"reason":"credentials"`) || strings.Contains(d, "wrong password") {
			t.Fatalf("failure detail = %s", d)
		}
	}

	// Two more failures lock the user name and the address (5 in 15 minutes).
	for range 2 {
		browse(t, f.e, http.MethodPost, meLinkPath, linkBody("wrong password 123", ""), sess)
	}
	rec := browse(t, f.e, http.MethodPost, meLinkPath, linkBody(hubtest.Password, ""), sess)
	if rec.Code != http.StatusTooManyRequests || errorCode(rec) != "locked" || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("link after 5 failures = %d %s", rec.Code, rec.Body)
	}
	if n := f.audits(t, "login.locked"); n != 1 {
		t.Fatalf("login.locked rows = %d, want 1", n)
	}
	// The lockout is the sign-in lockout.
	if resp := passwordLogin(f.e, "viewer", hubtest.Password); resp.Status != http.StatusTooManyRequests {
		t.Fatalf("password login after failed link attempts = %d %s", resp.Status, resp.Body)
	}
	f.e.Clock.Advance(auth.LoginLockout + time.Second)
	startLink(t, f, sess, linkBody(hubtest.Password, ""))
}

// D24: with two-step verification on, the link request also needs a current
// code, which is accepted once, as at sign-in.
func TestMeOIDC_LinkNeedsTOTP(t *testing.T) {
	f := newFlowFixture(t, nil)
	sess := sessionOf(t, f.e, auth.RoleViewer)

	begin := browse(t, f.e, http.MethodPost, "/api/v1/me/totp/begin", map[string]any{}, sess)
	if begin.Code != http.StatusOK {
		t.Fatalf("totp begin = %d %s", begin.Code, begin.Body)
	}
	secretB32 := decodeBody[map[string]string](t, begin.Body.Bytes())["secret"]
	code, err := auth.TOTPCode(secretB32, f.e.Clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	if rec := browse(t, f.e, http.MethodPost, "/api/v1/me/totp/confirm", map[string]string{"code": code}, sess); rec.Code != http.StatusOK {
		t.Fatalf("totp confirm = %d %s", rec.Code, rec.Body)
	}

	// No code, a wrong code, and the code that confirmed enrolment (a replay).
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	for _, c := range []string{"", wrong, code} {
		rec := browse(t, f.e, http.MethodPost, meLinkPath, linkBody(hubtest.Password, c), sess)
		if rec.Code != http.StatusBadRequest || errorCode(rec) != "invalid_totp" {
			t.Fatalf("link with code %q = %d %s", c, rec.Code, rec.Body)
		}
		if findCookie(rec.Header(), flowCookieName) != nil {
			t.Fatal("a refused link set the flow cookie")
		}
	}
	// A wrong password with a good code is still a wrong password.
	f.e.Clock.Advance(30 * time.Second)
	next, _ := auth.TOTPCode(secretB32, f.e.Clock.Now())
	if rec := browse(t, f.e, http.MethodPost, meLinkPath, linkBody("wrong password 123", next), sess); errorCode(rec) != "invalid_password" {
		t.Fatalf("link with a wrong password = %d %s", rec.Code, rec.Body)
	}

	startLink(t, f, sess, linkBody(hubtest.Password, next))
	// The same code again is a replay.
	rec := browse(t, f.e, http.MethodPost, meLinkPath, linkBody(hubtest.Password, next), sess)
	if rec.Code != http.StatusBadRequest || errorCode(rec) != "invalid_totp" {
		t.Fatalf("link with a reused code = %d %s", rec.Code, rec.Body)
	}
	for _, d := range auditDetails(t, f.e, "user.oidc_link_fail") {
		if strings.Contains(d, next) || strings.Contains(d, code) || strings.Contains(d, "wrong password") {
			t.Fatalf("failure detail leaks a secret: %s", d)
		}
	}
}

// The link request shares the per-client limit of the OIDC sign-in routes,
// and a throttled request does not reach the password check.
func TestMeOIDC_LinkRateLimited(t *testing.T) {
	f := newFlowFixture(t, nil)
	sess := sessionOf(t, f.e, auth.RoleViewer)
	for range flowRateLimit {
		startLink(t, f, sess, linkBody(hubtest.Password, ""))
	}
	for range 6 {
		rec := browse(t, f.e, http.MethodPost, meLinkPath, linkBody("wrong password 123", ""), sess)
		if rec.Code != http.StatusTooManyRequests || errorCode(rec) != "rate_limited" || rec.Header().Get("Retry-After") == "" {
			t.Fatalf("link over the limit = %d %s", rec.Code, rec.Body)
		}
	}
	if n := f.audits(t, "user.oidc_link_fail"); n != 0 {
		t.Fatalf("throttled requests were checked: %d failures", n)
	}
	sessionOf(t, f.e, auth.RoleViewer) // not locked
}

// An admin cannot put the admin's own provider identity onto another user's
// account: the flow is bound to the user who started it (the principal of
// the link request), and the callback must carry that user's session (D24).
func TestMeOIDC_AdminCannotLinkOntoAnotherUser(t *testing.T) {
	ctx := context.Background()
	f := newFlowFixture(t, nil)
	adminSess := sessionOf(t, f.e, auth.RoleAdmin)
	viewerSess := sessionOf(t, f.e, auth.RoleViewer)

	// The admin starts a link, then completes it in a browser holding the viewer's session.
	authURL, flowCk := startLink(t, f, adminSess, linkBody(hubtest.Password, ""))
	code, state := f.idp.Authorize(authURL)
	cb := f.callback(t, url.Values{"code": {code}, "state": {state}}, flowCk, viewerSess)
	if u := redirectTo(t, cb.Code, cb.Header()); u.Path != "/account" || u.Query().Get("oidc_error") != "not_authorized" {
		t.Fatalf("callback with another user's session = %s", u)
	}
	if f.linkedUsers(t) != 0 {
		t.Fatal("an identity was linked")
	}

	// The viewer's flow completed with the admin's session fails the same way.
	authURL, flowCk = startLink(t, f, viewerSess, linkBody(hubtest.Password, ""))
	code, state = f.idp.Authorize(authURL)
	cb = f.callback(t, url.Values{"code": {code}, "state": {state}}, flowCk, adminSess)
	if u := redirectTo(t, cb.Code, cb.Header()); u.Query().Get("oidc_error") != "not_authorized" {
		t.Fatalf("callback with the admin's session = %s", u)
	}
	if f.linkedUsers(t) != 0 {
		t.Fatal("an identity was linked")
	}

	// Completed by its own user, the admin's link attaches to the admin only.
	authURL, flowCk = startLink(t, f, adminSess, linkBody(hubtest.Password, ""))
	code, state = f.idp.Authorize(authURL)
	cb = f.callback(t, url.Values{"code": {code}, "state": {state}}, flowCk, adminSess)
	if u := redirectTo(t, cb.Code, cb.Header()); u.Query().Get("oidc_linked") != "1" {
		t.Fatalf("admin's own link = %s", u)
	}
	if u, err := f.e.Store.UserByOIDCSubject(ctx, f.key("sub-alice")); err != nil || u.ID != f.e.UserID(auth.RoleAdmin) {
		t.Fatalf("linked user = %+v, %v", u, err)
	}
	if got := meOIDC(t, f.e, auth.RoleViewer); got.Linked {
		t.Fatalf("viewer = %+v", got)
	}
}

// D21: a link made at an earlier issuer no longer signs in, so it reads as
// not linked; it can be replaced by a new link or removed.
func TestMeOIDC_DormantLinkAfterIssuerChange(t *testing.T) {
	ctx := context.Background()
	f := newFlowFixture(t, nil)
	viewer := f.e.UserID(auth.RoleViewer)
	if err := f.e.Store.LinkOIDCSubject(ctx, viewer, subjectKey("https://old-idp.example.com", "sub-alice")); err != nil {
		t.Fatal(err)
	}
	// Not linked (it signs in nobody), but removable: can_unlink says what DELETE does.
	if got := meOIDC(t, f.e, auth.RoleViewer); got.Linked || !got.CanUnlink {
		t.Fatalf("dormant link = %+v", got)
	}

	sess := sessionOf(t, f.e, auth.RoleViewer)
	authURL, flowCk := startLink(t, f, sess, linkBody(hubtest.Password, ""))
	code, state := f.idp.Authorize(authURL)
	f.callback(t, url.Values{"code": {code}, "state": {state}}, flowCk, sess)
	if got := meOIDC(t, f.e, auth.RoleViewer); !got.Linked || !got.CanUnlink {
		t.Fatalf("after re-link = %+v", got)
	}
	if u, _ := f.e.Store.OIDCUserByID(ctx, viewer); u.Subject != f.key("sub-alice") {
		t.Fatalf("subject = %q", u.Subject)
	}

	// A dormant link can also be removed.
	if err := f.e.Store.LinkOIDCSubject(ctx, viewer, subjectKey("https://old-idp.example.com", "sub-alice")); err != nil {
		t.Fatal(err)
	}
	if resp := f.e.Do(auth.RoleViewer, http.MethodDelete, meOIDCPath, nil); resp.Status != http.StatusOK {
		t.Fatalf("DELETE = %d %s", resp.Status, resp.Body)
	}
	if u, _ := f.e.Store.OIDCUserByID(ctx, viewer); u.Subject != "" {
		t.Fatalf("subject after unlink = %q", u.Subject)
	}
}

// A dormant link signs in nobody, so removing it can lock nobody out: the
// no_password and password_login_disabled rules do not apply to it, and
// GET's can_unlink agrees with what DELETE does.
func TestMeOIDC_DormantLinkRemovableDespiteBlocks(t *testing.T) {
	ctx := context.Background()
	f := newFlowFixture(t, func(s *Settings) { s.DisablePasswordLogin = true })
	old := subjectKey("https://old-idp.example.com", "sub-x")

	// Restricted non-admin (would be password_login_disabled for a live link).
	operator := f.e.UserID(auth.RoleOperator)
	if err := f.e.Store.LinkOIDCSubject(ctx, operator, old); err != nil {
		t.Fatal(err)
	}
	if got := meOIDC(t, f.e, auth.RoleOperator); got.Linked || !got.CanUnlink {
		t.Fatalf("operator, dormant = %+v", got)
	}
	if resp := f.e.Do(auth.RoleOperator, http.MethodDelete, meOIDCPath, nil); resp.Status != http.StatusOK {
		t.Fatalf("operator DELETE dormant = %d %s", resp.Status, resp.Body)
	}

	// No usable password (would be no_password for a live link).
	viewer := f.e.UserID(auth.RoleViewer)
	if err := f.e.Store.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE users SET password_hash = '!' WHERE id = ?`, viewer)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.e.Store.LinkOIDCSubject(ctx, viewer, old); err != nil {
		t.Fatal(err)
	}
	if got := meOIDC(t, f.e, auth.RoleViewer); got.Linked || !got.CanUnlink {
		t.Fatalf("viewer without password, dormant = %+v", got)
	}
	if resp := f.e.Do(auth.RoleViewer, http.MethodDelete, meOIDCPath, nil); resp.Status != http.StatusOK {
		t.Fatalf("viewer DELETE dormant = %d %s", resp.Status, resp.Body)
	}
	if u, _ := f.e.Store.OIDCUserByID(ctx, viewer); u.Subject != "" {
		t.Fatalf("subject after unlink = %q", u.Subject)
	}
	// The same user with a live link is still protected.
	if err := f.e.Store.LinkOIDCSubject(ctx, viewer, f.key("sub-alice")); err != nil {
		t.Fatal(err)
	}
	if got := meOIDC(t, f.e, auth.RoleViewer); !got.Linked || got.CanUnlink {
		t.Fatalf("viewer without password, live = %+v", got)
	}
	if resp := f.e.Do(auth.RoleViewer, http.MethodDelete, meOIDCPath, nil); resp.ErrorCode() != "no_password" {
		t.Fatalf("viewer DELETE live = %d %s", resp.Status, resp.Body)
	}
}

// DELETE with nothing linked writes its own audit row (as logout does
// without a session), not the generic http.delete row.
func TestMeOIDC_UnlinkAudit(t *testing.T) {
	ctx := context.Background()
	f := newFlowFixture(t, nil)
	if resp := f.e.Do(auth.RoleViewer, http.MethodDelete, meOIDCPath, nil); resp.Status != http.StatusOK {
		t.Fatalf("DELETE = %d %s", resp.Status, resp.Body)
	}
	if n := f.audits(t, "http.delete"); n != 0 {
		t.Fatalf("http.delete rows = %d, want 0", n)
	}
	got := auditDetails(t, f.e, "user.oidc_unlink")
	if len(got) != 1 || got[0] != `{"linked":false}` {
		t.Fatalf("user.oidc_unlink details = %v", got)
	}

	if err := f.e.Store.LinkOIDCSubject(ctx, f.e.UserID(auth.RoleViewer), f.key("sub-alice")); err != nil {
		t.Fatal(err)
	}
	f.e.Do(auth.RoleViewer, http.MethodDelete, meOIDCPath, nil)
	if err := f.e.Store.LinkOIDCSubject(ctx, f.e.UserID(auth.RoleViewer), subjectKey("https://old-idp.example.com", "x")); err != nil {
		t.Fatal(err)
	}
	f.e.Do(auth.RoleViewer, http.MethodDelete, meOIDCPath, nil)
	got = auditDetails(t, f.e, "user.oidc_unlink")
	want := []string{`{"linked":false}`, `{"dormant":false,"linked":true}`, `{"dormant":true,"linked":true}`}
	if len(got) != len(want) {
		t.Fatalf("user.oidc_unlink details = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("user.oidc_unlink details = %v, want %v", got, want)
		}
	}
}

// The phase-1 CSRF rule guards link start and unlink for cookie sessions: a
// foreign or missing Origin, or a non-JSON body, is refused with 403
// csrf_failed before the handler runs, so the password is never checked
// and nothing counts toward the lockout.
func TestMeOIDC_CSRF(t *testing.T) {
	ctx := context.Background()
	f := newFlowFixture(t, nil)
	sess := sessionOf(t, f.e, auth.RoleViewer)
	viewer := f.e.UserID(auth.RoleViewer)
	if err := f.e.Store.LinkOIDCSubject(ctx, viewer, f.key("sub-alice")); err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(*http.Request){
		"cross-origin Origin": func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") },
		"missing Origin":      func(r *http.Request) { r.Header.Del("Origin") },
		"text/plain body":     func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") },
	}
	for name, tweak := range cases {
		for _, c := range []struct {
			method, path string
			body         any
		}{
			{http.MethodPost, meLinkPath, linkBody("wrong password 123", "")},
			{http.MethodDelete, meOIDCPath, map[string]any{}},
		} {
			req := browserRequest(t, c.method, c.path, c.body, sess)
			tweak(req)
			rec := httptest.NewRecorder()
			f.e.Handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden || errorCode(rec) != "csrf_failed" {
				t.Fatalf("%s: %s %s = %d %s", name, c.method, c.path, rec.Code, rec.Body)
			}
			if findCookie(rec.Header(), flowCookieName) != nil {
				t.Fatalf("%s: the flow cookie was set", name)
			}
		}
	}
	if n := f.audits(t, "user.oidc_link_fail"); n != 0 {
		t.Fatalf("the password was checked %d times", n)
	}
	if u, _ := f.e.Store.OIDCUserByID(ctx, viewer); u.Subject != f.key("sub-alice") {
		t.Fatalf("subject = %q: an unlink went through", u.Subject)
	}
	// Six refused attempts with a wrong password: no lockout.
	sessionOf(t, f.e, auth.RoleViewer)
}

// Failed link starts count on the client address too, as failed sign-ins
// do: after five by one user, another user's password login from the same
// address is locked.
func TestMeOIDC_LinkFailuresCountOnTheAddress(t *testing.T) {
	f := newFlowFixture(t, nil)
	sess := sessionOf(t, f.e, auth.RoleViewer)
	for range 5 {
		browse(t, f.e, http.MethodPost, meLinkPath, linkBody("wrong password 123", ""), sess)
	}
	resp := passwordLogin(f.e, "operator", hubtest.Password)
	if resp.Status != http.StatusTooManyRequests || resp.ErrorCode() != "locked" {
		t.Fatalf("operator login from the same address = %d %s", resp.Status, resp.Body)
	}
}
