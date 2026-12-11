package api

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
)

// prepareSetup runs PrepareSetup the way serve does at startup and returns
// the code it generated.
func (e *env) prepareSetup(t *testing.T) string {
	t.Helper()
	code, err := e.srv.PrepareSetup(context.Background())
	if err != nil {
		t.Fatalf("PrepareSetup: %v", err)
	}
	if code == "" {
		t.Fatal("PrepareSetup returned no code on an empty database")
	}
	return code
}

func setupBody(code string) map[string]string {
	return map[string]string{"username": "root", "password": testPassword, "setup_code": code}
}

func (e *env) setupCodeFile() string { return filepath.Join(e.dir, SetupCodeFile) }

// While no administrator exists, startup generates a one-time code of three
// groups of four base32 characters and writes it, private, to
// <data_dir>/setup-code.
func TestPrepareSetupWritesPrivateCodeFile(t *testing.T) {
	e := newBareEnv(t)
	code := e.prepareSetup(t)
	if !regexp.MustCompile(`^[A-Z2-7]{4}-[A-Z2-7]{4}-[A-Z2-7]{4}$`).MatchString(code) {
		t.Fatalf("code = %q; want XXXX-XXXX-XXXX in base32", code)
	}
	raw, err := os.ReadFile(e.setupCodeFile())
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(raw)) != code {
		t.Fatalf("setup-code file = %q; want %q", raw, code)
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(e.setupCodeFile())
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Fatalf("setup-code mode = %v; want 0600", fi.Mode().Perm())
		}
	}

	// Every start makes a new code; the previous one stops working.
	next := e.prepareSetup(t)
	if next == code {
		t.Fatal("a restart kept the same setup code")
	}
	wantError(t, e.do(t, nil, "POST", "/api/v1/setup", setupBody(code)), 400, "invalid_setup_code")
	if raw, _ := os.ReadFile(e.setupCodeFile()); strings.TrimSpace(string(raw)) != next {
		t.Fatalf("setup-code file = %q after a restart; want %q", raw, next)
	}
}

// A missing or wrong code creates no administrator and is answered with
// 400 invalid_setup_code. The code may be typed in lower case and without
// the dashes.
func TestSetupRequiresCode(t *testing.T) {
	e := newBareEnv(t)
	code := e.prepareSetup(t)

	wantError(t, e.do(t, nil, "POST", "/api/v1/setup", map[string]string{"username": "root", "password": testPassword}), 400, "invalid_setup_code")
	wantError(t, e.do(t, nil, "POST", "/api/v1/setup", setupBody("AAAA-AAAA-AAAA")), 400, "invalid_setup_code")
	e.wantAudit(t, "setup.fail", "setup", "root")
	if n, _ := e.st.CountUsers(context.Background()); n != 0 {
		t.Fatalf("%d users after setup with a wrong code", n)
	}

	typed := strings.ToLower(strings.ReplaceAll(code, "-", ""))
	wantStatus(t, e.do(t, nil, "POST", "/api/v1/setup", setupBody(" "+typed+" ")), 201)
}

// A hub that never generated a code refuses setup instead of accepting an
// empty one.
func TestSetupWithoutPreparedCodeIsRefused(t *testing.T) {
	e := newBareEnv(t)
	wantError(t, e.do(t, nil, "POST", "/api/v1/setup", setupBody("")), 400, "invalid_setup_code")
	if n, _ := e.st.CountUsers(context.Background()); n != 0 {
		t.Fatalf("%d users created without a setup code", n)
	}
}

// Wrong codes count against the address in the login limiter: after
// auth.LoginMaxFailures of them the address is locked out, and even the
// right code is refused with 429 until the lock ends.
func TestSetupCodeGuessesAreRateLimited(t *testing.T) {
	e := newBareEnv(t)
	var events [][2]string
	e.srv.OnSecurity(func(title, body string) { events = append(events, [2]string{title, body}) })
	code := e.prepareSetup(t)
	for i := 1; i < auth.LoginMaxFailures; i++ {
		wantError(t, e.do(t, nil, "POST", "/api/v1/setup", setupBody("AAAA-AAAA-AAAA")), 400, "invalid_setup_code")
	}
	rec := e.do(t, nil, "POST", "/api/v1/setup", setupBody("AAAA-AAAA-AAAA"))
	wantError(t, rec, 429, "locked")
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("no Retry-After on the lockout")
	}
	// The guess that locked the address is recorded like a sign-in lockout:
	// an audit entry and one security event.
	e.wantAudit(t, "setup.locked", "setup", "root")
	if len(events) != 1 || !strings.Contains(events[0][0], "Setup locked") || !strings.Contains(events[0][1], "5 failed attempts (setup codes or sign-ins) from this address") {
		t.Fatalf("security events = %+v", events)
	}
	audits := e.auditCount(t)
	wantError(t, e.do(t, nil, "POST", "/api/v1/setup", setupBody(code)), 429, "locked")
	if len(events) != 1 || e.auditCount(t) != audits {
		t.Fatalf("a request while locked raised another event (%d) or audit entry", len(events))
	}
	if n, _ := e.st.CountUsers(context.Background()); n != 0 {
		t.Fatalf("%d users created while locked out", n)
	}

	e.clk.Advance(auth.LoginLockout)
	wantStatus(t, e.do(t, nil, "POST", "/api/v1/setup", setupBody(code)), 201)
}

// A right code with a request that fails validation does not use up the
// code; a successful setup deletes the file and invalidates the code.
func TestSetupCodeConsumedOnSuccess(t *testing.T) {
	e := newBareEnv(t)
	code := e.prepareSetup(t)

	bad := setupBody(code)
	bad["password"] = "short"
	wantError(t, e.do(t, nil, "POST", "/api/v1/setup", bad), 400, "bad_request")
	wantStatus(t, e.do(t, nil, "POST", "/api/v1/setup", setupBody(code)), 201)

	if _, err := os.Stat(e.setupCodeFile()); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("setup-code file after setup: %v; want it deleted", err)
	}
	if got := e.srv.currentSetupCode(); got != "" {
		t.Fatalf("setup code still set after setup: %q", got)
	}
	wantError(t, e.do(t, nil, "POST", "/api/v1/setup", setupBody(code)), 409, "already_initialized")
}

// Once an administrator exists, startup generates no code and removes a
// file left behind (for example by a crash right after setup).
func TestPrepareSetupAfterSetupRemovesStaleFile(t *testing.T) {
	e := newEnv(t)
	if err := os.WriteFile(e.setupCodeFile(), []byte("AAAA-AAAA-AAAA\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, err := e.srv.PrepareSetup(context.Background())
	if err != nil || code != "" {
		t.Fatalf("PrepareSetup = %q, %v; want no code", code, err)
	}
	if _, err := os.Stat(e.setupCodeFile()); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("stale setup-code file: %v; want it deleted", err)
	}
}
