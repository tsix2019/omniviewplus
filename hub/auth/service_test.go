package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

const testPassword = "correct-horse-battery"

type svcEnv struct {
	svc *Service
	st  *store.Store
	clk *clock.Fake
	uid int64 // user "root", role admin, password testPassword
}

func newSvcEnv(t *testing.T) *svcEnv {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))
	st, err := store.Open(ctx, filepath.Join(dir, "ovp.db"), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	box, err := secret.Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(st, box, clk)
	svc.HashCost = 1000
	hash, _ := svc.Hash(testPassword)
	uid, err := st.CreateFirstAdmin(ctx, "root", hash, "", clk.Now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	return &svcEnv{svc: svc, st: st, clk: clk, uid: uid}
}

// disableRoot disables "root". The store refuses to disable the only enabled
// admin, so a second admin is created first.
func disableRoot(t *testing.T, e *svcEnv) {
	t.Helper()
	ctx := context.Background()
	if _, err := e.st.CreateUser(ctx, "root2", mustHash(t, e, testPassword), "admin", false, e.clk.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	disabled := true
	if err := e.st.UpdateUserAdmin(ctx, e.uid, nil, &disabled); err != nil {
		t.Fatal(err)
	}
}

func TestLoginCreatesSession(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	res, err := e.svc.Login(ctx, "root", testPassword, "", "10.0.0.9", "test-agent")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.SessionID) != 43 || res.User.ID != e.uid || !res.Expires.Equal(e.clk.Now().Add(7*24*time.Hour)) {
		t.Fatalf("LoginResult = %+v", res)
	}
	se, err := e.st.SessionByHash(ctx, HashSessionID(res.SessionID))
	if err != nil || se.IP != "10.0.0.9" || se.UserAgent != "test-agent" {
		t.Fatalf("stored session = %+v, %v", se, err)
	}
	if _, err := e.st.SessionByHash(ctx, res.SessionID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("the raw session id is stored in the database")
	}

	a, err := e.svc.AuthenticateSession(ctx, res.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	want := Principal{UserID: e.uid, Username: "root", Role: RoleAdmin}
	if a.Principal != want || a.SessionID != res.SessionID || !a.RenewedUntil.IsZero() {
		t.Fatalf("Authenticated = %+v", a)
	}
}

// CheckLogin runs every check of Login but leaves the session to the caller.
func TestCheckLoginStartsNoSession(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	countSessions := func() int {
		var n int
		if err := e.st.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	u, err := e.svc.CheckLogin(ctx, "root", testPassword, "", "10.0.0.9")
	if err != nil || u.ID != e.uid || u.Username != "root" {
		t.Fatalf("CheckLogin = %+v, %v", u, err)
	}
	if n := countSessions(); n != 0 {
		t.Fatalf("%d sessions after CheckLogin; want 0", n)
	}
	if _, err := e.svc.CheckLogin(ctx, "root", "wrong-password", "", "10.0.0.9"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password err = %v", err)
	}
	if _, err := e.svc.Login(ctx, "root", testPassword, "", "10.0.0.9", "ua"); err != nil {
		t.Fatal(err)
	}
	if n := countSessions(); n != 1 {
		t.Fatalf("%d sessions after Login; want 1", n)
	}
}

func TestLoginRejectsBadCredentials(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	if _, err := e.svc.Login(ctx, "root", "wrong-password", "", "10.0.0.9", ""); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password err = %v", err)
	}
	if _, err := e.svc.Login(ctx, "nobody", testPassword, "", "10.0.0.9", ""); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("unknown user err = %v", err)
	}
	disableRoot(t, e)
	if _, err := e.svc.Login(ctx, "root", testPassword, "", "10.0.0.9", ""); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("disabled user err = %v", err)
	}
}

func TestLoginLockout(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	for i := 1; i <= 4; i++ {
		if _, err := e.svc.Login(ctx, "root", "bad", "", "10.0.0.9", ""); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d err = %v", i, err)
		}
	}
	_, err := e.svc.Login(ctx, "root", "bad", "", "10.0.0.9", "")
	var locked *LockedError
	if !errors.As(err, &locked) || !locked.JustLocked || !locked.Until.Equal(e.clk.Now().Add(15*time.Minute)) {
		t.Fatalf("5th failure err = %#v", err)
	}
	// Even the right password is refused while locked, from any address.
	_, err = e.svc.Login(ctx, "root", testPassword, "", "10.0.0.77", "")
	if !errors.As(err, &locked) || locked.JustLocked {
		t.Fatalf("locked login err = %#v", err)
	}
	// The address is locked too, whatever the user name.
	if _, err = e.svc.Login(ctx, "other", "x", "", "10.0.0.9", ""); !errors.As(err, &locked) {
		t.Fatalf("locked address err = %v", err)
	}
	e.clk.Advance(15 * time.Minute)
	if _, err := e.svc.Login(ctx, "root", testPassword, "", "10.0.0.9", ""); err != nil {
		t.Fatalf("login after lockout: %v", err)
	}
}

func TestSuccessfulLoginResetsUserCounter(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	for i := 0; i < 4; i++ {
		e.svc.Login(ctx, "root", "bad", "", "10.0.0.1", "")
	}
	if _, err := e.svc.Login(ctx, "root", testPassword, "", "10.0.0.2", ""); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		if _, err := e.svc.Login(ctx, "root", "bad", "", "10.0.0.3", ""); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d after reset err = %v", i+1, err)
		}
	}
}

// A user name longer than 64 bytes is treated as unknown, and its limiter key
// keeps at most the first 64 bytes of the lower-cased name.
func TestLoginBoundsUserKey(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	long := "R" + strings.Repeat("x", 99)
	// Even an existing account with such a name cannot log in.
	if _, err := e.st.CreateUser(ctx, long, mustHash(t, e, testPassword), "viewer", false, e.clk.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.CheckLogin(ctx, long, testPassword, "", "10.0.0.5"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("long user name err = %v", err)
	}
	e.svc.Limiter.mu.Lock()
	var keys []string
	for k := range e.svc.Limiter.m {
		keys = append(keys, k)
	}
	e.svc.Limiter.mu.Unlock()
	want := map[string]bool{"ip:10.0.0.5": true, "user:" + strings.ToLower(long[:64]): true}
	if len(keys) != 2 || !want[keys[0]] || !want[keys[1]] {
		t.Fatalf("limiter keys = %q; want %v", keys, want)
	}

	// Names sharing the first 64 bytes share one counter, so the key is a
	// bounded prefix rather than the attacker-sized name.
	for i := 2; i <= 4; i++ {
		name := long[:64] + strconv.Itoa(i) + strings.Repeat("y", 1000)
		if _, err := e.svc.CheckLogin(ctx, name, "bad", "", "10.0.1."+strconv.Itoa(i)); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d err = %v", i, err)
		}
	}
	var locked *LockedError
	if _, err := e.svc.CheckLogin(ctx, strings.ToUpper(long), "bad", "", "10.0.2.1"); !errors.As(err, &locked) || !locked.JustLocked {
		t.Fatalf("5th failure on the shared prefix err = %#v", err)
	}
}

func TestSessionExpiryAndRenewal(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	id, _, err := e.svc.CreateSession(ctx, e.uid, "ip", "ua")
	if err != nil {
		t.Fatal(err)
	}

	e.clk.Advance(84 * time.Hour) // exactly half: 3.5 days remain, no renewal yet
	a, err := e.svc.AuthenticateSession(ctx, id)
	if err != nil || !a.RenewedUntil.IsZero() {
		t.Fatalf("at 3.5 days: %+v, %v", a, err)
	}
	e.clk.Advance(time.Second) // less than 3.5 days remain
	a, err = e.svc.AuthenticateSession(ctx, id)
	if err != nil || !a.RenewedUntil.Equal(e.clk.Now().Add(7*24*time.Hour)) {
		t.Fatalf("renewal: %+v, %v", a, err)
	}
	se, _ := e.st.SessionByHash(ctx, HashSessionID(id))
	if se.ExpiresAt != a.RenewedUntil.UnixMilli() {
		t.Fatalf("stored expiry %d; want %d", se.ExpiresAt, a.RenewedUntil.UnixMilli())
	}

	e.clk.Advance(7 * 24 * time.Hour)
	if _, err := e.svc.AuthenticateSession(ctx, id); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("expired session err = %v", err)
	}
	if _, err := e.st.SessionByHash(ctx, HashSessionID(id)); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("expired session row was not deleted")
	}
	if _, err := e.svc.AuthenticateSession(ctx, ""); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("empty id err = %v", err)
	}
}

func TestLogoutAndDisabledUser(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	id, _, _ := e.svc.CreateSession(ctx, e.uid, "ip", "ua")
	other, _, _ := e.svc.CreateSession(ctx, e.uid, "ip", "ua")
	if err := e.svc.Logout(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.AuthenticateSession(ctx, id); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("after logout err = %v", err)
	}
	disableRoot(t, e)
	if _, err := e.svc.AuthenticateSession(ctx, other); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("disabled user err = %v", err)
	}
	if _, err := e.st.SessionByHash(ctx, HashSessionID(other)); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("session of a disabled user was not deleted")
	}
}

func TestAPITokens(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	exp := e.clk.Now().Add(time.Hour).UnixMilli()
	plain, tok, err := e.svc.CreateAPIToken(ctx, e.uid, "widget", "read", &exp)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(plain, "ovp_pat_") || len(plain) != 8+43 || tok.Name != "widget" || tok.Scope != "read" || tok.ID == 0 {
		t.Fatalf("token = %q, %+v", plain, tok)
	}
	a, err := e.svc.AuthenticateToken(ctx, plain)
	if err != nil {
		t.Fatal(err)
	}
	want := Principal{UserID: e.uid, Username: "root", Role: RoleAdmin, ViaToken: true, ReadOnly: true}
	if a.Principal != want || a.SessionID != "" {
		t.Fatalf("Authenticated = %+v", a)
	}
	list, _ := e.st.ListAPITokens(ctx, e.uid)
	if list[0].LastUsedAt == nil || *list[0].LastUsedAt != e.clk.Now().UnixMilli() {
		t.Fatalf("last_used_at = %v", list[0].LastUsedAt)
	}

	rw, _, _ := e.svc.CreateAPIToken(ctx, e.uid, "bot", "write", nil)
	if a, _ = e.svc.AuthenticateToken(ctx, rw); a == nil || a.Principal.ReadOnly || !a.Principal.ViaToken {
		t.Fatalf("write token principal = %+v", a)
	}

	e.clk.Advance(time.Hour)
	if _, err := e.svc.AuthenticateToken(ctx, plain); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("expired token err = %v", err)
	}
	for _, bad := range []string{"", "ovp_pat_unknown", "ovp_dev_" + plain[8:]} {
		if _, err := e.svc.AuthenticateToken(ctx, bad); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("AuthenticateToken(%q) err = %v", bad, err)
		}
	}

	past := e.clk.Now().UnixMilli()
	for _, c := range []struct {
		name, scope string
		exp         *int64
	}{{"", "read", nil}, {"x", "admin", nil}, {"x", "read", &past}, {strings.Repeat("n", 65), "read", nil}} {
		if _, _, err := e.svc.CreateAPIToken(ctx, e.uid, c.name, c.scope, c.exp); !errors.Is(err, ErrInvalidTokenRequest) {
			t.Errorf("CreateAPIToken(%q, %q) err = %v", c.name, c.scope, err)
		}
	}
}

func TestAuthenticateRequest(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	sid, _, _ := e.svc.CreateSession(ctx, e.uid, "ip", "ua")
	tok, _, _ := e.svc.CreateAPIToken(ctx, e.uid, "bot", "write", nil)

	req := func(cookie, authz string) *http.Request {
		r := httptest.NewRequest("GET", "/api/v1/me", nil)
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: SessionCookie, Value: cookie})
		}
		if authz != "" {
			r.Header.Set("Authorization", authz)
		}
		return r
	}
	if a, err := e.svc.Authenticate(req(sid, "")); err != nil || a.Principal.ViaToken {
		t.Fatalf("cookie: %+v, %v", a, err)
	}
	if a, err := e.svc.Authenticate(req("", "Bearer "+tok)); err != nil || !a.Principal.ViaToken {
		t.Fatalf("bearer: %+v, %v", a, err)
	}
	if a, err := e.svc.Authenticate(req("", "bearer "+tok)); err != nil || !a.Principal.ViaToken {
		t.Fatalf("lower-case scheme: %+v, %v", a, err)
	}
	// A bad Authorization header never falls back to the cookie.
	for _, authz := range []string{"Bearer ovp_pat_nope", "Basic abc", "Bearer"} {
		if _, err := e.svc.Authenticate(req(sid, authz)); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("Authorization %q err = %v", authz, err)
		}
	}
	if _, err := e.svc.Authenticate(req("", "")); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("anonymous err = %v", err)
	}
}

func TestTOTPEnrolmentAndLogin(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()

	if _, err := e.svc.ConfirmTOTP(ctx, e.uid, "000000"); !errors.Is(err, ErrTOTPNotStarted) {
		t.Fatalf("confirm before begin err = %v", err)
	}
	secretB32, uri, err := e.svc.BeginTOTP(ctx, e.uid)
	if err != nil || !strings.HasPrefix(uri, "otpauth://totp/OmniViewPlus:root?") || !strings.Contains(uri, "secret="+secretB32) {
		t.Fatalf("BeginTOTP = %q, %q, %v", secretB32, uri, err)
	}
	if _, err := e.svc.ConfirmTOTP(ctx, e.uid, "000000"); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("wrong code err = %v", err)
	}
	code, _ := TOTPCode(secretB32, e.clk.Now())
	recovery, err := e.svc.ConfirmTOTP(ctx, e.uid, code)
	if err != nil || len(recovery) != 8 {
		t.Fatalf("ConfirmTOTP = %v, %v", recovery, err)
	}
	u, _ := e.st.UserByID(ctx, e.uid)
	if u.TOTPSecretEnc == nil || strings.Contains(string(u.TOTPSecretEnc), secretB32) {
		t.Fatal("TOTP secret is missing or stored in clear text")
	}
	raw, ok, _ := e.st.GetSetting(ctx, "totp_recovery:1")
	if !ok || strings.Contains(raw, recovery[0]) {
		t.Fatalf("recovery codes setting = %q, %v (must hold hashes only)", raw, ok)
	}
	if _, _, err := e.svc.BeginTOTP(ctx, e.uid); !errors.Is(err, ErrTOTPAlreadyEnabled) {
		t.Fatalf("second begin err = %v", err)
	}

	if _, err := e.svc.Login(ctx, "root", testPassword, "", "ip", ""); !errors.Is(err, ErrTOTPRequired) {
		t.Fatalf("login without code err = %v", err)
	}
	if _, err := e.svc.Login(ctx, "root", testPassword, "000000", "ip", ""); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("login with wrong code err = %v", err)
	}
	e.clk.Advance(30 * time.Second) // the confirming code is used up
	code, _ = TOTPCode(secretB32, e.clk.Now())
	if _, err := e.svc.Login(ctx, "root", testPassword, code, "ip", ""); err != nil {
		t.Fatalf("login with code: %v", err)
	}
	// A recovery code works exactly once.
	if _, err := e.svc.Login(ctx, "root", testPassword, strings.ToUpper(recovery[3]), "ip", ""); err != nil {
		t.Fatalf("login with recovery code: %v", err)
	}
	if _, err := e.svc.Login(ctx, "root", testPassword, recovery[3], "ip", ""); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("reused recovery code err = %v", err)
	}

	if err := e.svc.DisableTOTP(ctx, e.uid); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := e.st.GetSetting(ctx, "totp_recovery:1"); ok {
		t.Fatal("recovery codes survived DisableTOTP")
	}
	if _, err := e.svc.Login(ctx, "root", testPassword, "", "ip", ""); err != nil {
		t.Fatalf("login after disabling TOTP: %v", err)
	}
}

func TestPendingTOTPExpires(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	secretB32, _, _ := e.svc.BeginTOTP(ctx, e.uid)
	e.clk.Advance(10 * time.Minute)
	code, _ := TOTPCode(secretB32, e.clk.Now())
	if _, err := e.svc.ConfirmTOTP(ctx, e.uid, code); !errors.Is(err, ErrTOTPNotStarted) {
		t.Fatalf("expired pending secret err = %v", err)
	}
}

func TestChangeAndSetPassword(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	keep, _, _ := e.svc.CreateSession(ctx, e.uid, "ip", "ua")
	drop, _, _ := e.svc.CreateSession(ctx, e.uid, "ip", "ua")

	if err := e.svc.ChangePassword(ctx, e.uid, "wrong", "new-password-123", keep, "10.0.0.9"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong current password err = %v", err)
	}
	if err := e.svc.ChangePassword(ctx, e.uid, testPassword, "short", keep, "10.0.0.9"); !errors.Is(err, ErrPasswordTooShort) {
		t.Fatalf("short password err = %v", err)
	}
	e.st.SetUserPassword(ctx, e.uid, mustHash(t, e, testPassword), true)
	if err := e.svc.ChangePassword(ctx, e.uid, testPassword, "new-password-123", keep, "10.0.0.9"); err != nil {
		t.Fatal(err)
	}
	u, _ := e.st.UserByID(ctx, e.uid)
	if !VerifyPassword(u.PasswordHash, "new-password-123") || u.MustChangePassword {
		t.Fatalf("user after change = %+v", u)
	}
	if _, err := e.svc.AuthenticateSession(ctx, keep); err != nil {
		t.Fatalf("current session was ended: %v", err)
	}
	if _, err := e.svc.AuthenticateSession(ctx, drop); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("other session survived: %v", err)
	}

	if err := e.svc.SetPassword(ctx, e.uid, "short", true); !errors.Is(err, ErrPasswordTooShort) {
		t.Fatalf("SetPassword short err = %v", err)
	}
	if err := e.svc.SetPassword(ctx, e.uid, "temporary-pass-1", true); err != nil {
		t.Fatal(err)
	}
	u, _ = e.st.UserByID(ctx, e.uid)
	if !VerifyPassword(u.PasswordHash, "temporary-pass-1") || !u.MustChangePassword {
		t.Fatalf("user after reset = %+v", u)
	}
	if _, err := e.svc.AuthenticateSession(ctx, keep); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("SetPassword kept a session alive")
	}
}

// HashCost 0 means production strength, both for new hashes and for the
// dummy hash that keeps unknown-user logins as slow as real ones.
func TestHashCostZeroUsesProductionStrength(t *testing.T) {
	svc := NewService(nil, nil, clock.NewFake(time.UnixMilli(1_790_000_000_000)))
	svc.HashCost = 0
	h, err := svc.Hash(testPassword)
	if err != nil {
		t.Fatal(err)
	}
	prefix := "pbkdf2-sha256$" + strconv.Itoa(PasswordIterations) + "$"
	if !strings.HasPrefix(h, prefix) || !VerifyPassword(h, testPassword) {
		t.Fatalf("Hash with HashCost 0 = %q", h)
	}
	d := svc.dummy()
	if !strings.HasPrefix(d, prefix) || !VerifyPassword(d, "dummy-password-for-timing") {
		t.Fatalf("dummy hash = %q; want a valid production-strength hash", d)
	}
}

// enableTOTP turns two-step verification on for "root".
func enableTOTP(t *testing.T, e *svcEnv) (secretB32 string, recovery []string) {
	t.Helper()
	ctx := context.Background()
	secretB32, _, err := e.svc.BeginTOTP(ctx, e.uid)
	if err != nil {
		t.Fatal(err)
	}
	code, err := TOTPCode(secretB32, e.clk.Now())
	if err != nil {
		t.Fatal(err)
	}
	recovery, err = e.svc.ConfirmTOTP(ctx, e.uid, code)
	if err != nil {
		t.Fatal(err)
	}
	// The confirming code is used up; the next step's code signs in.
	e.clk.Advance(30 * time.Second)
	return secretB32, recovery
}

// lockRootFromElsewhere locks the "user:root" key with failures from other
// addresses, as concurrent requests would while another attempt is hashing.
func lockRootFromElsewhere(t *testing.T, e *svcEnv) {
	t.Helper()
	for i := 1; i <= LoginMaxFailures; i++ {
		e.svc.CheckLogin(context.Background(), "root", "bad", "", "10.0.1."+strconv.Itoa(i))
	}
	if _, locked := e.svc.Limiter.Locked("user:root"); !locked {
		t.Fatal("user:root is not locked")
	}
}

// An attempt that passed the initial lockout check before the key was locked
// by concurrent failures must not get a verdict on its password.
func TestInFlightLoginSeesLockout(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	keys := loginKeys("root", "10.0.0.50")
	if err := e.svc.lockedErr(context.Background(), keys); err != nil {
		t.Fatal(err) // the attempt passes the initial check
	}
	lockRootFromElsewhere(t, e) // ... and the key locks while it is hashing

	for _, c := range []struct{ name, pw string }{{"correct password", testPassword}, {"wrong password", "wrong-password"}} {
		u, err := e.svc.verifyLogin(ctx, keys, "root", c.pw, "")
		var locked *LockedError
		if u != nil || !errors.As(err, &locked) || locked.JustLocked || !locked.Until.Equal(e.clk.Now().Add(LoginLockout)) {
			t.Fatalf("in-flight login with %s: user returned %v, err %#v; want *LockedError", c.name, u != nil, err)
		}
	}
	if _, locked := e.svc.Limiter.Locked("user:root"); !locked {
		t.Fatal("an in-flight correct password reset the locked user key")
	}
}

// With two-step verification on, an in-flight attempt neither learns that its
// password is right (ErrTOTPRequired) nor burns a recovery code.
func TestInFlightLoginWithTOTPSeesLockout(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	_, recovery := enableTOTP(t, e)
	keys := loginKeys("root", "10.0.0.50")
	lockRootFromElsewhere(t, e)

	for _, c := range []struct{ name, code string }{{"no code", ""}, {"recovery code", recovery[0]}} {
		var locked *LockedError
		if _, err := e.svc.verifyLogin(ctx, keys, "root", testPassword, c.code); !errors.As(err, &locked) {
			t.Fatalf("in-flight login with %s err = %v; want *LockedError", c.name, err)
		}
	}
	e.clk.Advance(LoginLockout)
	if _, err := e.svc.CheckLogin(ctx, "root", testPassword, recovery[0], "10.0.0.50"); err != nil {
		t.Fatalf("recovery code was consumed by a locked attempt: %v", err)
	}
}

// wantPasswordUnchanged checks that root still has testPassword and that the
// session sid is still valid.
func wantPasswordUnchanged(t *testing.T, e *svcEnv, sid string) {
	t.Helper()
	u, err := e.st.UserByID(context.Background(), e.uid)
	if err != nil {
		t.Fatal(err)
	}
	if !VerifyPassword(u.PasswordHash, testPassword) {
		t.Fatal("the password was changed")
	}
	if _, err := e.svc.AuthenticateSession(context.Background(), sid); err != nil {
		t.Fatalf("a session was ended: %v", err)
	}
}

// Wrong current passwords share the login lockout; while locked even the right
// one changes nothing, and a success never resets the counters.
func TestChangePasswordLockout(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	other, _, _ := e.svc.CreateSession(ctx, e.uid, "ip", "ua")
	const ip = "10.0.0.50"

	for i := 0; i < LoginMaxFailures-1; i++ {
		if err := e.svc.ChangePassword(ctx, e.uid, "wrong", "new-password-123", "", ip); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("failure %d err = %v", i+1, err)
		}
	}
	var locked *LockedError
	err := e.svc.ChangePassword(ctx, e.uid, "wrong", "new-password-123", "", ip)
	if !errors.As(err, &locked) || !locked.JustLocked || !locked.Until.Equal(e.clk.Now().Add(LoginLockout)) {
		t.Fatalf("fifth failure err = %#v; want a fresh *LockedError", err)
	}
	for _, next := range []string{"new-password-123", "short"} {
		err := e.svc.ChangePassword(ctx, e.uid, testPassword, next, "", ip)
		if !errors.As(err, &locked) || locked.JustLocked {
			t.Fatalf("right password while locked (new %q) err = %v; want *LockedError", next, err)
		}
	}
	wantPasswordUnchanged(t, e, other)
	if _, err := e.svc.CheckLogin(ctx, "root", testPassword, "", "10.9.9.9"); !errors.As(err, &locked) {
		t.Fatalf("sign-in as root while locked err = %v; want *LockedError", err)
	}

	// After the lockout: 4 failures, a success, then one more failure locks again.
	e.clk.Advance(LoginLockout)
	for i := 0; i < LoginMaxFailures-1; i++ {
		e.svc.ChangePassword(ctx, e.uid, "wrong", "new-password-123", "", "10.0.0.51")
	}
	if err := e.svc.ChangePassword(ctx, e.uid, testPassword, "new-password-123", "", "10.0.0.51"); err != nil {
		t.Fatal(err)
	}
	err = e.svc.ChangePassword(ctx, e.uid, "wrong", "newer-password-456", "", "10.0.0.51")
	if !errors.As(err, &locked) || !locked.JustLocked {
		t.Fatalf("failure after a success err = %v; want a fresh *LockedError (no reset on success)", err)
	}
}

// A change that passed the initial lockout check before concurrent failures
// locked a key gets *LockedError: no verdict on the password, no policy
// error that would confirm it, and nothing committed.
func TestInFlightChangePasswordSeesLockout(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	keep, _, _ := e.svc.CreateSession(ctx, e.uid, "ip", "ua")
	other, _, _ := e.svc.CreateSession(ctx, e.uid, "ip", "ua")
	u, err := e.st.UserByID(ctx, e.uid)
	if err != nil {
		t.Fatal(err)
	}
	keys := loginKeys(u.Username, "10.0.0.50")
	if err := e.svc.lockedErr(context.Background(), keys); err != nil {
		t.Fatal(err) // the change passes the initial check
	}
	lockRootFromElsewhere(t, e) // ... and the user key locks while it is hashing

	for _, c := range []struct{ name, current, next string }{
		{"right password", testPassword, "new-password-123"},
		{"right password, too-short new one", testPassword, "short"},
		{"wrong password", "wrong-password", "new-password-123"},
	} {
		err := e.svc.changePassword(ctx, u, keys, c.current, c.next, keep)
		var locked *LockedError
		if !errors.As(err, &locked) || locked.JustLocked {
			t.Fatalf("in-flight change with %s err = %#v; want *LockedError", c.name, err)
		}
	}
	wantPasswordUnchanged(t, e, other)

	// The last step re-checks too: a key that locks while the new password is
	// being hashed stops the commit.
	hash, err := HashPasswordCost("new-password-123", e.svc.cost())
	if err != nil {
		t.Fatal(err)
	}
	var locked *LockedError
	if err := e.svc.commitPassword(ctx, e.uid, keys, hash, keep); !errors.As(err, &locked) {
		t.Fatalf("commit while locked err = %v; want *LockedError", err)
	}
	wantPasswordUnchanged(t, e, other)
	if _, locked := e.svc.Limiter.Locked("user:root"); !locked {
		t.Fatal("the locked user key was reset")
	}
}

func TestNilSecretBox(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	_, recovery := enableTOTP(t, e)
	svc := NewService(e.st, nil, e.clk)
	svc.HashCost = 1000

	if _, err := svc.CheckLogin(ctx, "root", testPassword, recovery[0], "ip"); !errors.Is(err, errNoSecretBox) {
		t.Fatalf("CheckLogin of a TOTP user err = %v", err)
	}
	if _, _, err := svc.BeginTOTP(ctx, e.uid); !errors.Is(err, errNoSecretBox) {
		t.Fatalf("BeginTOTP err = %v", err)
	}
	pendingSecret, _ := NewTOTPSecret()
	svc.pending[e.uid] = pendingTOTP{secret: pendingSecret, expires: e.clk.Now().Add(time.Minute)}
	code, _ := TOTPCode(pendingSecret, e.clk.Now())
	if _, err := svc.ConfirmTOTP(ctx, e.uid, code); !errors.Is(err, errNoSecretBox) {
		t.Fatalf("ConfirmTOTP err = %v", err)
	}
	// The command-line rescue path works without a box.
	if err := svc.DisableTOTP(ctx, e.uid); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetPassword(ctx, e.uid, "rescue-password-1", false); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CheckLogin(ctx, "root", "rescue-password-1", "", "ip"); err != nil {
		t.Fatal(err)
	}
}

func TestWarmComputesDummyHash(t *testing.T) {
	svc := NewService(nil, nil, clock.NewFake(time.UnixMilli(1_790_000_000_000)))
	svc.HashCost = 1000
	if svc.dummyHash != "" {
		t.Fatal("NewService computed the dummy hash")
	}
	svc.Warm()
	if !strings.HasPrefix(svc.dummyHash, "pbkdf2-sha256$1000$") || !VerifyPassword(svc.dummyHash, "dummy-password-for-timing") {
		t.Fatalf("dummy hash after Warm = %q", svc.dummyHash)
	}
}

// A correct password without the code is not a failure: it never locks.
func TestTOTPRequiredDoesNotCountAsFailure(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	secretB32, _ := enableTOTP(t, e)
	for i := 1; i <= LoginMaxFailures+1; i++ {
		if _, err := e.svc.Login(ctx, "root", testPassword, "", "10.0.0.9", ""); !errors.Is(err, ErrTOTPRequired) {
			t.Fatalf("attempt %d err = %v", i, err)
		}
	}
	code, _ := TOTPCode(secretB32, e.clk.Now())
	if _, err := e.svc.Login(ctx, "root", testPassword, code, "10.0.0.9", ""); err != nil {
		t.Fatal(err)
	}
}

// A successful login resets only the user key; the address keeps counting.
func TestSuccessfulLoginKeepsIPCounter(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	for i := 1; i < LoginMaxFailures; i++ {
		if _, err := e.svc.Login(ctx, "ghost", "bad", "", "10.0.0.9", ""); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d err = %v", i, err)
		}
	}
	if _, err := e.svc.Login(ctx, "root", testPassword, "", "10.0.0.9", ""); err != nil {
		t.Fatal(err)
	}
	var locked *LockedError
	if _, err := e.svc.Login(ctx, "ghost2", "bad", "", "10.0.0.9", ""); !errors.As(err, &locked) || !locked.JustLocked {
		t.Fatalf("5th failure from the address err = %#v; want it to lock", err)
	}
}

func TestDisabledUserTokenRejected(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	plain, _, err := e.svc.CreateAPIToken(ctx, e.uid, "bot", "write", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.AuthenticateToken(ctx, plain); err != nil {
		t.Fatal(err)
	}
	disableRoot(t, e)
	if _, err := e.svc.AuthenticateToken(ctx, plain); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("disabled user's token err = %v", err)
	}
}

func mustHash(t *testing.T, e *svcEnv, pw string) string {
	t.Helper()
	h, err := e.svc.Hash(pw)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// A TOTP code is accepted at most once (RFC 6238 §5.2): neither the same code
// nor the code of an earlier time step within the ±1-step window may be
// reused, at login, at the TOTP-disable check (CheckLogin) or right after
// enrolment with the code that confirmed it.
func TestTOTPCodeIsNotReplayable(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	secretB32, _, err := e.svc.BeginTOTP(ctx, e.uid)
	if err != nil {
		t.Fatal(err)
	}
	enrol, _ := TOTPCode(secretB32, e.clk.Now())
	if _, err := e.svc.ConfirmTOTP(ctx, e.uid, enrol); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Login(ctx, "root", testPassword, enrol, "10.9.0.1", ""); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("login with the enrolment code err = %v, want ErrInvalidTOTP", err)
	}

	e.clk.Advance(30 * time.Second)
	code, _ := TOTPCode(secretB32, e.clk.Now())
	if _, err := e.svc.Login(ctx, "root", testPassword, code, "10.9.0.2", ""); err != nil {
		t.Fatalf("first login with a fresh code: %v", err)
	}
	if _, err := e.svc.Login(ctx, "root", testPassword, code, "10.9.0.3", ""); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("replayed code at login err = %v, want ErrInvalidTOTP", err)
	}
	if _, err := e.svc.CheckLogin(ctx, "root", testPassword, code, "10.9.0.4"); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("replayed code at CheckLogin err = %v, want ErrInvalidTOTP", err)
	}
	// 30 s later the code is still inside the ±1-step window, but used.
	e.clk.Advance(30 * time.Second)
	if _, err := e.svc.Login(ctx, "root", testPassword, code, "10.9.0.5", ""); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("replayed code one step later err = %v, want ErrInvalidTOTP", err)
	}
	// The previous step's code was never used, but it is older than the
	// last accepted one.
	prev, _ := TOTPCode(secretB32, e.clk.Now().Add(-60*time.Second))
	if _, err := e.svc.Login(ctx, "root", testPassword, prev, "10.9.0.6", ""); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("code of an older step err = %v, want ErrInvalidTOTP", err)
	}
	next, _ := TOTPCode(secretB32, e.clk.Now())
	if _, err := e.svc.CheckLogin(ctx, "root", testPassword, next, "10.9.0.7"); err != nil {
		t.Fatalf("fresh code at CheckLogin: %v", err)
	}
	if _, err := e.svc.Login(ctx, "root", testPassword, next, "10.9.0.8", ""); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("code used by CheckLogin, then at login err = %v, want ErrInvalidTOTP", err)
	}
}

// Recovery codes are stored as HMAC-SHA256 under a key derived from the
// master key, so a database copy alone (backups exclude master.key) cannot
// be brute-forced offline. Bare SHA-256 hashes stored by pre-release hubs
// still work, once each.
func TestRecoveryCodesAreKeyedHashes(t *testing.T) {
	e := newSvcEnv(t)
	ctx := context.Background()
	_, recovery := enableTOTP(t, e)
	raw, ok, err := e.st.GetSetting(ctx, "totp_recovery:1")
	if err != nil || !ok {
		t.Fatalf("recovery setting: %v, %v", ok, err)
	}
	for _, c := range recovery {
		if strings.Contains(raw, HashRecoveryCode(c)) {
			t.Fatalf("recovery code %q is stored as a bare SHA-256", c)
		}
	}
	if !strings.Contains(raw, recoveryHMACPrefix) {
		t.Fatalf("stored hashes %s lack the %q prefix", raw, recoveryHMACPrefix)
	}
	if _, err := e.svc.Login(ctx, "root", testPassword, recovery[0], "10.8.0.1", ""); err != nil {
		t.Fatalf("login with an HMAC'd recovery code: %v", err)
	}

	// The legacy format: a pre-release hub stored bare SHA-256 hex.
	legacy := "abcde-fghij"
	mixed, _ := json.Marshal([]string{HashRecoveryCode(legacy), hmacRecoveryCode(e.svc.recoveryKey(), recovery[1])})
	if err := e.st.SetSetting(ctx, "totp_recovery:1", string(mixed)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Login(ctx, "root", testPassword, strings.ToUpper(legacy), "10.8.0.2", ""); err != nil {
		t.Fatalf("login with a legacy SHA-256 recovery code: %v", err)
	}
	if _, err := e.svc.Login(ctx, "root", testPassword, legacy, "10.8.0.3", ""); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("reused legacy recovery code err = %v", err)
	}
	if _, err := e.svc.Login(ctx, "root", testPassword, recovery[1], "10.8.0.4", ""); err != nil {
		t.Fatalf("login with the remaining HMAC'd code: %v", err)
	}

	// An HMAC'd hash is never accepted as a legacy one: the attacker who
	// can write the settings row cannot plant "hmac-sha256:<sha256>".
	planted, _ := json.Marshal([]string{recoveryHMACPrefix + HashRecoveryCode("zzzzz-zzzzz")})
	if err := e.st.SetSetting(ctx, "totp_recovery:1", string(planted)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Login(ctx, "root", testPassword, "zzzzz-zzzzz", "10.8.0.5", ""); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("prefixed bare SHA-256 accepted: err = %v", err)
	}
}
