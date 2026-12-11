package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

type userCmdEnv struct {
	st  *store.Store
	clk *clock.Fake
	svc *auth.Service
	uid int64
}

func newUserCmdEnv(t *testing.T) *userCmdEnv {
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
	svc := auth.NewService(st, box, clk)
	svc.HashCost = 1000
	hash, _ := svc.Hash("the-old-password")
	uid, err := st.CreateFirstAdmin(ctx, "root", hash, "", clk.Now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	return &userCmdEnv{st: st, clk: clk, svc: svc, uid: uid}
}

func TestUserResetPassword(t *testing.T) {
	e := newUserCmdEnv(t)
	ctx := context.Background()
	sid, _, _ := e.svc.CreateSession(ctx, e.uid, "ip", "ua")

	var out bytes.Buffer
	if err := runUser(ctx, []string{"reset-password", "root"}, e.st, e.clk, &out); err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`Temporary password for "root": ([a-z2-7]{5}-[a-z2-7]{5}-[a-z2-7]{5}-[a-z2-7]{5})\n`).FindStringSubmatch(out.String())
	if m == nil {
		t.Fatalf("output = %q", out.String())
	}
	temp := m[1]

	u, _ := e.st.UserByID(ctx, e.uid)
	if !auth.VerifyPassword(u.PasswordHash, temp) || auth.VerifyPassword(u.PasswordHash, "the-old-password") {
		t.Fatal("the stored hash does not match the printed temporary password")
	}
	if !strings.HasPrefix(u.PasswordHash, "pbkdf2-sha256$600000$") {
		t.Fatalf("hash = %q; the command must use the production work factor", u.PasswordHash)
	}
	if !u.MustChangePassword {
		t.Fatal("must_change_password not set")
	}
	if _, err := e.svc.AuthenticateSession(ctx, sid); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatal("existing sessions were not ended")
	}
	if _, err := e.svc.Login(ctx, "root", temp, "", "ip", "ua"); err != nil {
		t.Fatalf("login with the temporary password: %v", err)
	}

	entries, _ := e.st.ListAudit(ctx, 0, 1)
	if len(entries) != 1 || entries[0].Action != "user.reset_password" || entries[0].Target != "user:1" ||
		entries[0].Username != "cli" || entries[0].UserID != nil || strings.Contains(entries[0].Detail, temp) {
		t.Fatalf("audit = %+v", entries)
	}

	// Two runs never print the same password.
	var out2 bytes.Buffer
	if err := runUser(ctx, []string{"reset-password", "root"}, e.st, e.clk, &out2); err != nil {
		t.Fatal(err)
	}
	if out.String() == out2.String() {
		t.Fatal("two resets printed the same password")
	}
}

func TestUserResetPasswordMentionsDisabledAccount(t *testing.T) {
	e := newUserCmdEnv(t)
	ctx := context.Background()
	// The store refuses to disable the only enabled administrator, so a
	// second one keeps the hub administrable while root is disabled.
	hash, _ := e.svc.Hash("the-other-password")
	if _, err := e.st.CreateUser(ctx, "admin2", hash, "admin", false, e.clk.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	disabled := true
	if err := e.st.UpdateUserAdmin(ctx, e.uid, nil, &disabled); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := runUser(ctx, []string{"reset-password", "root"}, e.st, e.clk, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "this account is disabled") {
		t.Fatalf("output = %q", out.String())
	}
}

func TestUserDisableTOTP(t *testing.T) {
	e := newUserCmdEnv(t)
	ctx := context.Background()

	var out bytes.Buffer
	if err := runUser(ctx, []string{"disable-totp", "root"}, e.st, e.clk, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "was not enabled") {
		t.Fatalf("output without TOTP = %q", out.String())
	}
	if entries, _ := e.st.ListAudit(ctx, 0, 1); len(entries) != 0 {
		t.Fatal("a no-op was audited")
	}

	secretB32, _, _ := e.svc.BeginTOTP(ctx, e.uid)
	code, _ := auth.TOTPCode(secretB32, e.clk.Now())
	if _, err := e.svc.ConfirmTOTP(ctx, e.uid, code); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	if err := runUser(ctx, []string{"disable-totp", "root"}, e.st, e.clk, &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "Two-step verification is now off for \"root\", and any sign-in lockout was lifted.\n" {
		t.Fatalf("output = %q", out.String())
	}
	u, _ := e.st.UserByID(ctx, e.uid)
	if u.TOTPSecretEnc != nil {
		t.Fatal("TOTP secret still stored")
	}
	if _, ok, _ := e.st.GetSetting(ctx, "totp_recovery:1"); ok {
		t.Fatal("recovery codes still stored")
	}
	if _, err := e.svc.Login(ctx, "root", "the-old-password", "", "ip", "ua"); err != nil {
		t.Fatalf("login without a code: %v", err)
	}
	if entries, _ := e.st.ListAudit(ctx, 0, 1); len(entries) != 1 || entries[0].Action != "user.disable_totp" ||
		entries[0].Username != "cli" || entries[0].UserID != nil || entries[0].Target != "user:1" {
		t.Fatalf("audit = %+v", entries)
	}
}

func TestUserCommandErrors(t *testing.T) {
	e := newUserCmdEnv(t)
	ctx := context.Background()
	for _, args := range [][]string{nil, {"reset-password"}, {"reset-password", ""}, {"delete", "root"}, {"reset-password", "root", "extra"}} {
		err := runUser(ctx, args, e.st, e.clk, &bytes.Buffer{})
		if !errors.Is(err, errUserUsage) || !strings.Contains(err.Error(), "usage:") {
			t.Errorf("runUser(%q) err = %v; want the usage text", args, err)
		}
	}
	err := runUser(ctx, []string{"reset-password", "ghost"}, e.st, e.clk, &bytes.Buffer{})
	if err == nil || err.Error() != `user "ghost" not found` {
		t.Fatalf("unknown user err = %v", err)
	}
}

// The command line entry: flags first, then the action and the user name.
func TestUserCommandLine(t *testing.T) {
	dir := t.TempDir()

	code, _, stderr := runCmd(t, "user", "--data-dir", dir, "reset-password", "root")
	if code != 1 || !strings.Contains(stderr, "no database at") {
		t.Fatalf("without a database: code %d, stderr %q", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, "ovp.db")); err == nil {
		t.Fatal("the command created a database")
	}

	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(dir, "ovp.db"), clock.Real())
	if err != nil {
		t.Fatal(err)
	}
	hash, _ := auth.HashPasswordCost("the-old-password", 1000)
	if _, err := st.CreateFirstAdmin(ctx, "root", hash, "", 1); err != nil {
		t.Fatal(err)
	}
	st.Close()

	code, stdout, stderr := runCmd(t, "user", "--data-dir", dir, "reset-password", "root")
	if code != 0 || !strings.Contains(stdout, `Temporary password for "root": `) {
		t.Fatalf("reset-password: code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	code, stdout, _ = runCmd(t, "user", "--data-dir", dir, "disable-totp", "root")
	if code != 0 || !strings.Contains(stdout, "was not enabled") {
		t.Fatalf("disable-totp: code %d, stdout %q", code, stdout)
	}
	code, _, stderr = runCmd(t, "user", "--data-dir", dir, "reset-password", "ghost")
	if code != 1 || !strings.Contains(stderr, `user "ghost" not found`) {
		t.Fatalf("unknown user: code %d, stderr %q", code, stderr)
	}
	code, _, stderr = runCmd(t, "user", "--data-dir", dir)
	if code != 2 || !strings.Contains(stderr, "usage:") {
		t.Fatalf("no action: code %d, stderr %q", code, stderr)
	}
	// The command is listed in the help text.
	if _, out, _ := runCmd(t, "help"); !strings.Contains(out, "  user ") {
		t.Fatalf("help does not list the user command:\n%s", out)
	}
}

// lockUser locks the user key of name on svc (the running hub's service)
// with failures from several addresses, as a brute-force attempt would.
func lockUser(t *testing.T, e *userCmdEnv, name string) {
	t.Helper()
	ctx := context.Background()
	for i := 0; i < auth.LoginMaxFailures; i++ {
		e.svc.Login(ctx, name, "wrong-password", "", "10.66.0."+string(rune('1'+i)), "")
	}
	if _, err := e.svc.Login(ctx, name, "wrong-password", "", "10.66.1.1", ""); !isLocked(err) {
		t.Fatalf("%s is not locked: %v", name, err)
	}
}

func isLocked(err error) bool {
	var le *auth.LockedError
	return errors.As(err, &le)
}

// The rescue commands also lift the user's sign-in lockout in the running
// hub, which is another process: they work through the database.
func TestUserCommandsClearLockout(t *testing.T) {
	ctx := context.Background()

	t.Run("reset-password", func(t *testing.T) {
		e := newUserCmdEnv(t)
		lockUser(t, e, "root")
		var out bytes.Buffer
		if err := runUser(ctx, []string{"reset-password", "root"}, e.st, e.clk, &out); err != nil {
			t.Fatal(err)
		}
		temp := regexp.MustCompile(`: ([a-z2-7-]{23})\n`).FindStringSubmatch(out.String())
		if temp == nil {
			t.Fatalf("output = %q", out.String())
		}
		if _, err := e.svc.Login(ctx, "root", temp[1], "", "10.66.2.1", ""); err != nil {
			t.Fatalf("login after reset-password: %v; want the lockout lifted", err)
		}
	})

	t.Run("disable-totp", func(t *testing.T) {
		e := newUserCmdEnv(t)
		secretB32, _, err := e.svc.BeginTOTP(ctx, e.uid)
		if err != nil {
			t.Fatal(err)
		}
		code, _ := auth.TOTPCode(secretB32, e.clk.Now())
		if _, err := e.svc.ConfirmTOTP(ctx, e.uid, code); err != nil {
			t.Fatal(err)
		}
		lockUser(t, e, "root")
		if err := runUser(ctx, []string{"disable-totp", "root"}, e.st, e.clk, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.svc.Login(ctx, "root", "the-old-password", "", "10.66.2.2", ""); err != nil {
			t.Fatalf("login after disable-totp: %v; want the lockout lifted", err)
		}
	})

	t.Run("an earlier rescue does not lift a later lockout", func(t *testing.T) {
		e := newUserCmdEnv(t)
		if err := runUser(ctx, []string{"reset-password", "root"}, e.st, e.clk, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
		e.clk.Advance(time.Minute)
		lockUser(t, e, "root")
		if _, err := e.svc.Login(ctx, "root", "anything", "", "10.66.2.3", ""); !isLocked(err) {
			t.Fatalf("err = %v; want the later lockout to stay", err)
		}
		// That record can never lift a lock again, so it is gone.
		wantNoUnlockRecord(t, e, "root")
	})

	t.Run("a rescue record no lock consumed goes with the next sign-in", func(t *testing.T) {
		e := newUserCmdEnv(t)
		var out bytes.Buffer
		if err := runUser(ctx, []string{"reset-password", "root"}, e.st, e.clk, &out); err != nil {
			t.Fatal(err)
		}
		temp := regexp.MustCompile(`: ([a-z2-7-]{23})
`).FindStringSubmatch(out.String())
		if temp == nil {
			t.Fatalf("output = %q", out.String())
		}
		if _, err := e.svc.Login(ctx, "root", temp[1], "", "10.66.2.4", ""); err != nil {
			t.Fatal(err)
		}
		wantNoUnlockRecord(t, e, "root")
	})
}

func wantNoUnlockRecord(t *testing.T, e *userCmdEnv, name string) {
	t.Helper()
	if _, ok, err := e.st.GetSetting(context.Background(), "login_unlock:user:"+name); err != nil || ok {
		t.Fatalf("unlock record for %s left behind (ok %v, err %v)", name, ok, err)
	}
}
