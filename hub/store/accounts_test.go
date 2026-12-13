package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// openP4Store opens a fresh database in a temp dir with a fake clock.
func openP4Store(t *testing.T) (*Store, *clock.Fake) {
	t.Helper()
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))
	st, err := Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st, clk
}

func TestUsersLifecycle(t *testing.T) {
	st, _ := openP4Store(t)
	ctx := context.Background()

	if n, err := st.CountUsers(ctx); err != nil || n != 0 {
		t.Fatalf("CountUsers = %d, %v; want 0", n, err)
	}
	id, err := st.CreateFirstAdmin(ctx, "root", "hash1", "zh-CN", 1000)
	if err != nil {
		t.Fatalf("CreateFirstAdmin: %v", err)
	}
	if _, err := st.CreateFirstAdmin(ctx, "root2", "hash", "", 1000); !errors.Is(err, ErrConflict) {
		t.Fatalf("second CreateFirstAdmin err = %v; want ErrConflict", err)
	}
	if _, err := st.CreateUser(ctx, "root", "h", "viewer", false, 1000); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate username err = %v; want ErrConflict", err)
	}
	vid, err := st.CreateUser(ctx, "eve", "hash2", "viewer", true, 2000)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	u, err := st.UserByName(ctx, "root")
	if err != nil || u.ID != id || u.Role != "admin" || u.Locale != "zh-CN" || u.CreatedAt != 1000 || u.TOTPSecretEnc != nil {
		t.Fatalf("UserByName = %+v, %v", u, err)
	}
	v, err := st.UserByID(ctx, vid)
	if err != nil || !v.MustChangePassword || v.Disabled {
		t.Fatalf("UserByID = %+v, %v", v, err)
	}
	if _, err := st.UserByID(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing user err = %v; want ErrNotFound", err)
	}

	if err := st.SetUserPassword(ctx, vid, "hash3", false); err != nil {
		t.Fatal(err)
	}
	if err := st.SetUserTOTP(ctx, vid, []byte{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetUserLocale(ctx, vid, "en"); err != nil {
		t.Fatal(err)
	}
	role, disabled := "operator", true
	if err := st.UpdateUserAdmin(ctx, vid, &role, &disabled); err != nil {
		t.Fatal(err)
	}
	v, _ = st.UserByID(ctx, vid)
	if v.PasswordHash != "hash3" || v.MustChangePassword || string(v.TOTPSecretEnc) != "\x01\x02\x03" ||
		v.Locale != "en" || v.Role != "operator" || !v.Disabled {
		t.Fatalf("after updates: %+v", v)
	}
	if err := st.SetUserTOTP(ctx, vid, nil); err != nil {
		t.Fatal(err)
	}
	if v, _ = st.UserByID(ctx, vid); v.TOTPSecretEnc != nil {
		t.Fatalf("TOTP secret not cleared: %v", v.TOTPSecretEnc)
	}
	if err := st.UpdateUserAdmin(ctx, vid, nil, nil); err != nil {
		t.Fatal(err)
	}
	if v, _ = st.UserByID(ctx, vid); v.Role != "operator" || !v.Disabled {
		t.Fatalf("nil fields must be left untouched: %+v", v)
	}

	if n, _ := st.CountActiveAdmins(ctx); n != 1 {
		t.Fatalf("CountActiveAdmins = %d; want 1", n)
	}
	list, err := st.ListUsers(ctx)
	if err != nil || len(list) != 2 || list[0].Username != "root" || list[1].Username != "eve" {
		t.Fatalf("ListUsers = %+v, %v", list, err)
	}
	if err := st.DeleteUser(ctx, vid); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteUser(ctx, vid); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete err = %v; want ErrNotFound", err)
	}
	if err := st.SetUserLocale(ctx, vid, "en"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update of missing user err = %v; want ErrNotFound", err)
	}
}

func TestSessionsLifecycle(t *testing.T) {
	st, _ := openP4Store(t)
	ctx := context.Background()
	uid, _ := st.CreateFirstAdmin(ctx, "root", "h", "", 1)

	for _, h := range []string{"a", "b", "c"} {
		if err := st.CreateSession(ctx, Session{IDHash: h, UserID: uid, CreatedAt: 10, ExpiresAt: 100, IP: "1.2.3.4", UserAgent: "ua"}); err != nil {
			t.Fatal(err)
		}
	}
	se, err := st.SessionByHash(ctx, "a")
	if err != nil || se.UserID != uid || se.ExpiresAt != 100 || se.IP != "1.2.3.4" || se.UserAgent != "ua" || se.CreatedAt != 10 {
		t.Fatalf("SessionByHash = %+v, %v", se, err)
	}
	if err := st.ExtendSession(ctx, "a", 500); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteExpiredSessions(ctx, 100); err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{"b", "c"} {
		if _, err := st.SessionByHash(ctx, h); !errors.Is(err, ErrNotFound) {
			t.Fatalf("expired session %q still present: %v", h, err)
		}
	}
	if se, _ = st.SessionByHash(ctx, "a"); se == nil || se.ExpiresAt != 500 {
		t.Fatalf("extended session = %+v", se)
	}

	if err := st.CreateSession(ctx, Session{IDHash: "d", UserID: uid, CreatedAt: 10, ExpiresAt: 900}); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteUserSessions(ctx, uid, "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SessionByHash(ctx, "d"); !errors.Is(err, ErrNotFound) {
		t.Fatal("DeleteUserSessions kept another session")
	}
	if _, err := st.SessionByHash(ctx, "a"); err != nil {
		t.Fatal("DeleteUserSessions removed the excepted session")
	}
	if err := st.DeleteSession(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteSession(ctx, "a"); err != nil {
		t.Fatalf("deleting a missing session must not fail: %v", err)
	}

	// Sessions disappear with their user.
	if _, err := st.CreateUser(ctx, "admin2", "h", "admin", false, 1); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, Session{IDHash: "z", UserID: uid, CreatedAt: 10, ExpiresAt: 900}); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteUser(ctx, uid); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SessionByHash(ctx, "z"); !errors.Is(err, ErrNotFound) {
		t.Fatal("session survived user deletion")
	}
}

func TestAPITokensLifecycle(t *testing.T) {
	st, _ := openP4Store(t)
	ctx := context.Background()
	uid, _ := st.CreateFirstAdmin(ctx, "root", "h", "", 1)
	other, _ := st.CreateUser(ctx, "bob", "h", "viewer", false, 1)

	exp := int64(5000)
	id1, err := st.CreateAPIToken(ctx, uid, "ci", "hash-1", "read", &exp, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAPIToken(ctx, uid, "dup", "hash-1", "read", nil, 100); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate hash err = %v; want ErrConflict", err)
	}
	id2, err := st.CreateAPIToken(ctx, uid, "bot", "hash-2", "write", nil, 200)
	if err != nil {
		t.Fatal(err)
	}
	// Lookups return expired tokens; the caller checks ExpiresAt.
	if tok, err := st.APITokenByHash(ctx, "hash-1"); err != nil || tok.ExpiresAt == nil || *tok.ExpiresAt >= 1_000_000 {
		t.Fatalf("expired lookup contract: %+v, %v", tok, err)
	}

	tok, err := st.APITokenByHash(ctx, "hash-1")
	if err != nil || tok.ID != id1 || tok.Scope != "read" || tok.ExpiresAt == nil || *tok.ExpiresAt != 5000 || tok.LastUsedAt != nil {
		t.Fatalf("APITokenByHash = %+v, %v", tok, err)
	}
	if err := st.TouchAPIToken(ctx, id1, 777); err != nil {
		t.Fatal(err)
	}
	list, err := st.ListAPITokens(ctx, uid)
	if err != nil || len(list) != 2 || list[0].LastUsedAt == nil || *list[0].LastUsedAt != 777 || list[1].ExpiresAt != nil {
		t.Fatalf("ListAPITokens = %+v, %v", list, err)
	}
	if err := st.DeleteAPIToken(ctx, other, id2); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleting another user's token err = %v; want ErrNotFound", err)
	}
	if err := st.DeleteAPIToken(ctx, uid, id2); err != nil {
		t.Fatal(err)
	}
	if _, err := st.APITokenByHash(ctx, "hash-2"); !errors.Is(err, ErrNotFound) {
		t.Fatal("token still present after delete")
	}

	// Tokens go with their owner.
	if _, err := st.CreateUser(ctx, "admin2", "h", "admin", false, 1); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteUser(ctx, uid); err != nil {
		t.Fatal(err)
	}
	if _, err := st.APITokenByHash(ctx, "hash-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("token survived user deletion: %v", err)
	}
}

func TestDeleteSetting(t *testing.T) {
	st, _ := openP4Store(t)
	ctx := context.Background()
	if err := st.SetSetting(ctx, "k", "v"); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteSetting(ctx, "k"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := st.GetSetting(ctx, "k"); ok {
		t.Fatal("setting still present")
	}
	if err := st.DeleteSetting(ctx, "k"); err != nil {
		t.Fatalf("deleting a missing key must not fail: %v", err)
	}
}

func TestSessionLookupReturnsExpiredRows(t *testing.T) {
	st, _ := openP4Store(t)
	ctx := context.Background()
	uid, err := st.CreateFirstAdmin(ctx, "root", "h", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreateSession(ctx, Session{IDHash: "old", UserID: uid, CreatedAt: 1, ExpiresAt: 2}); err != nil {
		t.Fatal(err)
	}
	if se, err := st.SessionByHash(ctx, "old"); err != nil || se.ExpiresAt != 2 {
		t.Fatalf("expired session must still be returned: %+v, %v", se, err)
	}
}

func TestLastAdminGuard(t *testing.T) {
	st, _ := openP4Store(t)
	ctx := context.Background()
	a1, err := st.CreateFirstAdmin(ctx, "a1", "h", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	role, yes := "viewer", true
	if err := st.UpdateUserAdmin(ctx, a1, &role, nil); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("demote only admin err = %v; want ErrLastAdmin", err)
	}
	if err := st.UpdateUserAdmin(ctx, a1, nil, &yes); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("disable only admin err = %v; want ErrLastAdmin", err)
	}
	if err := st.DeleteUser(ctx, a1); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("delete only admin err = %v; want ErrLastAdmin", err)
	}
	if u, _ := st.UserByID(ctx, a1); u == nil || u.Role != "admin" || u.Disabled {
		t.Fatalf("nothing may be written on ErrLastAdmin: %+v", u)
	}

	a2, err := st.CreateUser(ctx, "a2", "h", "admin", false, 1)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := st.CountActiveAdmins(ctx); n != 2 {
		t.Fatalf("CountActiveAdmins = %d; want 2", n)
	}
	if err := st.UpdateUserAdmin(ctx, a1, &role, nil); err != nil {
		t.Fatalf("demoting one of two admins: %v", err)
	}
	if err := st.UpdateUserAdmin(ctx, a2, &role, nil); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("demoting the remaining admin err = %v; want ErrLastAdmin", err)
	}

	// A disabled admin is not counted.
	a3, err := st.CreateUser(ctx, "a3", "h", "admin", false, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateUserAdmin(ctx, a3, nil, &yes); err != nil {
		t.Fatal(err)
	}
	if n, _ := st.CountActiveAdmins(ctx); n != 1 {
		t.Fatalf("CountActiveAdmins = %d; want 1 (disabled admin excluded)", n)
	}
	// Deleting a disabled admin is fine; a2 stays the last enabled one.
	if err := st.DeleteUser(ctx, a3); err != nil {
		t.Fatal(err)
	}
}

// DeleteUserEditingChannels deletes the user and, in the same transaction,
// rewrites the channels of one type that the edit function changes.
func TestDeleteUserEditingChannels(t *testing.T) {
	st, _ := openP4Store(t)
	ctx := context.Background()
	if _, err := st.CreateFirstAdmin(ctx, "root", "h", "", 1); err != nil {
		t.Fatal(err)
	}
	uid, err := st.CreateUser(ctx, "bob", "h", "viewer", false, 1)
	if err != nil {
		t.Fatal(err)
	}
	add := func(name, typ, cfg string) int64 {
		t.Helper()
		id, err := st.CreateChannel(ctx, &Channel{Name: name, Type: typ, ConfigEnc: []byte(cfg), Enabled: true, MinSeverity: "info", CreatedAt: 1})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	keep := add("keep", "app", "keep")
	shrink := add("shrink", "app", "shrink")
	off := add("off", "app", "off")
	other := add("other", "ntfy", "shrink")
	var seen []string
	edited, disabled, err := st.DeleteUserEditingChannels(ctx, uid, "app", func(c Channel) (*ChannelEdit, error) {
		seen = append(seen, c.Name)
		switch string(c.ConfigEnc) {
		case "shrink":
			return &ChannelEdit{ConfigEnc: []byte("shrunk")}, nil
		case "off":
			return &ChannelEdit{ConfigEnc: []byte("emptied"), Disable: true}, nil
		}
		return nil, nil
	})
	if err != nil || fmt.Sprint(edited) != fmt.Sprint([]int64{shrink, off}) || fmt.Sprint(disabled) != fmt.Sprint([]int64{off}) {
		t.Fatalf("edited %v, disabled %v, err %v", edited, disabled, err)
	}
	if fmt.Sprint(seen) != "[keep shrink off]" {
		t.Fatalf("edit saw %v; want the app channels only", seen)
	}
	for id, want := range map[int64]string{keep: "keep true", shrink: "shrunk true", off: "emptied false", other: "shrink true"} {
		c, err := st.GetChannel(ctx, id)
		if err != nil || fmt.Sprintf("%s %v", c.ConfigEnc, c.Enabled) != want {
			t.Errorf("channel %d = %+v, %v; want %s", id, c, err, want)
		}
	}
	if _, err := st.UserByID(ctx, uid); !errors.Is(err, ErrNotFound) {
		t.Fatalf("user still there: %v", err)
	}

	// A failing edit rolls the deletion back.
	uid2, _ := st.CreateUser(ctx, "carol", "h", "viewer", false, 1)
	boom := errors.New("boom")
	if _, _, err := st.DeleteUserEditingChannels(ctx, uid2, "app", func(Channel) (*ChannelEdit, error) { return nil, boom }); !errors.Is(err, boom) {
		t.Fatalf("err = %v; want boom", err)
	}
	if _, err := st.UserByID(ctx, uid2); err != nil {
		t.Fatalf("user deleted despite the failed edit: %v", err)
	}
	if _, _, err := st.DeleteUserEditingChannels(ctx, 999, "app", nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing user: %v", err)
	}
}
