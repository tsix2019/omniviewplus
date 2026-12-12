package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

var oidcTestStart = time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)

func openOIDCTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clock.NewFake(oidcTestStart))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func insertLocalUser(t *testing.T, st *Store, username, role string) int64 {
	t.Helper()
	var id int64
	err := st.Write(context.Background(), func(tx *sql.Tx) error {
		res, err := tx.Exec(`INSERT INTO users(username, password_hash, role, created_at) VALUES(?, 'x', ?, 1)`, username, role)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		t.Fatalf("insert user %s: %v", username, err)
	}
	return id
}

// checkOIDCSubjectColumn asserts that every user got an empty oidc_subject
// and that the partial unique index users_oidc rejects a second user with
// the same non-empty subject while allowing any number of empty ones.
func checkOIDCSubjectColumn(t *testing.T, st *Store, users int) {
	t.Helper()
	ctx := context.Background()
	var n int
	if err := st.Reader().QueryRow(`SELECT COUNT(*) FROM users WHERE oidc_subject = ''`).Scan(&n); err != nil {
		t.Fatalf("oidc_subject column missing: %v", err)
	}
	if n != users {
		t.Fatalf("users with an empty oidc_subject after upgrade = %d, want %d", n, users)
	}
	var idx int
	if err := st.Reader().QueryRow(
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'users_oidc'`).Scan(&idx); err != nil || idx != 1 {
		t.Fatalf("index users_oidc: %d, %v", idx, err)
	}
	set := func(id int64, sub string) error {
		return st.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.Exec(`UPDATE users SET oidc_subject = ? WHERE id = ?`, sub, id)
			return err
		})
	}
	if err := set(1, "https://idp.example.com sub-1"); err != nil {
		t.Fatalf("first subject: %v", err)
	}
	if err := set(2, "https://idp.example.com sub-1"); err == nil {
		t.Fatal("duplicate non-empty oidc_subject was accepted; unique index users_oidc is missing")
	}
}

// A phase-1 database with data must survive the upgrade (migrations 2, 3
// and 4 in one Open) and gain the new column and index.
func TestMigration4_OIDCSubject(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ovp.db")
	schema, err := os.ReadFile(filepath.Join("testdata", "schema_v1.sql"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		string(schema),
		`INSERT INTO users(id, username, password_hash, role, created_at) VALUES (1,'root','x','admin',1), (2,'bob','x','viewer',2)`,
		`INSERT INTO settings(key, value) VALUES ('update.latest','0.1.0')`,
		`PRAGMA user_version = 1`,
	} {
		if _, err := raw.Exec(q); err != nil {
			t.Fatalf("prepare phase-1 db: %v", err)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	st, err := Open(ctx, path, clock.NewFake(oidcTestStart))
	if err != nil {
		t.Fatalf("Open (upgrade): %v", err)
	}
	defer st.Close()

	var v string
	if err := st.Reader().QueryRow(`SELECT value FROM settings WHERE key = 'update.latest'`).Scan(&v); err != nil || v != "0.1.0" {
		t.Fatalf("settings row lost: %q, %v", v, err)
	}
	checkOIDCSubjectColumn(t, st, 2)
}

// A version-3 database (migrations 1..3 applied) gains the column and index
// when Open applies migration 4.
func TestMigration4_OIDCSubjectFromVersion3(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ovp.db")
	ms, err := loadMigrations()
	if err != nil {
		t.Fatalf("load migrations: %v", err)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range ms[:3] {
		if _, err := raw.ExecContext(ctx, m.sql); err != nil {
			t.Fatalf("apply %s: %v", m.name, err)
		}
	}
	for _, q := range []string{
		`PRAGMA user_version = 3`,
		`INSERT INTO users(id, username, password_hash, role, created_at) VALUES (1,'root','x','admin',1), (2,'bob','x','viewer',2)`,
	} {
		if _, err := raw.ExecContext(ctx, q); err != nil {
			t.Fatalf("prepare version-3 db: %v", err)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	st, err := Open(ctx, path, clock.NewFake(oidcTestStart))
	if err != nil {
		t.Fatalf("Open (upgrade from version 3): %v", err)
	}
	defer st.Close()
	checkOIDCSubjectColumn(t, st, 2)
}

func TestOIDCUserLifecycle(t *testing.T) {
	ctx := context.Background()
	st := openOIDCTestStore(t)
	now := oidcTestStart.UnixMilli()

	if _, err := st.UserByOIDCSubject(ctx, "sub-a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown subject: err = %v, want ErrNotFound", err)
	}
	if _, err := st.UserByOIDCSubject(ctx, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("empty subject: err = %v, want ErrNotFound", err)
	}

	u, err := st.CreateOIDCUser(ctx, "alice", "viewer", "sub-a", now)
	if err != nil {
		t.Fatalf("CreateOIDCUser: %v", err)
	}
	if u.Username != "alice" || u.Role != "viewer" || u.Subject != "sub-a" || u.ID == 0 || u.Disabled || u.HasPassword {
		t.Fatalf("created user = %+v", u)
	}
	var hash string
	var created int64
	if err := st.Reader().QueryRow(`SELECT password_hash, created_at FROM users WHERE id = ?`, u.ID).Scan(&hash, &created); err != nil {
		t.Fatal(err)
	}
	if hash != "!" || created != now {
		t.Fatalf("password_hash = %q, created_at = %d", hash, created)
	}

	got, err := st.UserByOIDCSubject(ctx, "sub-a")
	if err != nil || got.ID != u.ID {
		t.Fatalf("UserByOIDCSubject = %+v, %v", got, err)
	}
	byID, err := st.OIDCUserByID(ctx, u.ID)
	if err != nil || byID.Subject != "sub-a" || byID.HasPassword {
		t.Fatalf("OIDCUserByID = %+v, %v", byID, err)
	}
	local, err := st.OIDCUserByID(ctx, insertLocalUser(t, st, "local", "viewer"))
	if err != nil || !local.HasPassword || local.Subject != "" {
		t.Fatalf("local user = %+v, %v", local, err)
	}
	if _, err := st.OIDCUserByID(ctx, 9999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing id: err = %v, want ErrNotFound", err)
	}

	// Same username, different subject: gets a numeric suffix.
	u2, err := st.CreateOIDCUser(ctx, "alice", "operator", "sub-b", now)
	if err != nil || u2.Username != "alice-2" {
		t.Fatalf("second alice = %+v, %v", u2, err)
	}
	// Same subject again: refused.
	if _, err := st.CreateOIDCUser(ctx, "carol", "viewer", "sub-a", now); !errors.Is(err, ErrSubjectInUse) {
		t.Fatalf("duplicate subject: err = %v, want ErrSubjectInUse", err)
	}
	if _, err := st.CreateOIDCUser(ctx, "dave", "viewer", "", now); err == nil {
		t.Fatal("empty subject accepted")
	}
}

// The store treats the subject as an opaque key. Decision D21 has the sso
// package pass "<issuer> <sub>", so the same sub at two issuers is two
// different identities.
func TestOIDCSubjectIsOpaqueIssuerScopedKey(t *testing.T) {
	ctx := context.Background()
	st := openOIDCTestStore(t)
	now := oidcTestStart.UnixMilli()

	a, err := st.CreateOIDCUser(ctx, "alice", "viewer", "https://idp-1.example.com sub-alice", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UserByOIDCSubject(ctx, "https://idp-2.example.com sub-alice"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("same sub at another issuer: err = %v, want ErrNotFound", err)
	}
	if _, err := st.UserByOIDCSubject(ctx, "sub-alice"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bare sub: err = %v, want ErrNotFound", err)
	}
	b, err := st.CreateOIDCUser(ctx, "alice", "viewer", "https://idp-2.example.com sub-alice", now)
	if err != nil || b.ID == a.ID {
		t.Fatalf("same sub at another issuer = %+v, %v; want a second user", b, err)
	}
}

func TestLinkAndUnlinkOIDCSubject(t *testing.T) {
	ctx := context.Background()
	st := openOIDCTestStore(t)
	a := insertLocalUser(t, st, "a", "viewer")
	b := insertLocalUser(t, st, "b", "viewer")

	if err := st.LinkOIDCSubject(ctx, a, "sub-1"); err != nil {
		t.Fatalf("link: %v", err)
	}
	if err := st.LinkOIDCSubject(ctx, a, "sub-1"); err != nil {
		t.Fatalf("re-link same subject to same user: %v", err)
	}
	if err := st.LinkOIDCSubject(ctx, b, "sub-1"); !errors.Is(err, ErrSubjectInUse) {
		t.Fatalf("link taken subject: err = %v, want ErrSubjectInUse", err)
	}
	if err := st.LinkOIDCSubject(ctx, 9999, "sub-2"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("link missing user: err = %v, want ErrNotFound", err)
	}
	if err := st.LinkOIDCSubject(ctx, b, ""); err == nil {
		t.Fatal("empty subject accepted")
	}
	if err := st.UnlinkOIDCSubject(ctx, a); err != nil {
		t.Fatalf("unlink: %v", err)
	}
	if _, err := st.UserByOIDCSubject(ctx, "sub-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after unlink: err = %v, want ErrNotFound", err)
	}
	if err := st.UnlinkOIDCSubject(ctx, 9999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unlink missing user: err = %v, want ErrNotFound", err)
	}
	// After the unlink the subject is free again: relink round trip.
	if err := st.LinkOIDCSubject(ctx, b, "sub-1"); err != nil {
		t.Fatalf("relink to another user: %v", err)
	}
	got, err := st.UserByOIDCSubject(ctx, "sub-1")
	if err != nil || got.ID != b {
		t.Fatalf("after relink = %+v, %v; want user %d", got, err, b)
	}
}

func TestSyncOIDCRole_KeepsLastAdmin(t *testing.T) {
	ctx := context.Background()
	st := openOIDCTestStore(t)
	admin := insertLocalUser(t, st, "root", "admin")
	viewer := insertLocalUser(t, st, "v", "viewer")

	changed, err := st.SyncOIDCRole(ctx, admin, "viewer")
	if err != nil || changed {
		t.Fatalf("demoting the only admin: changed=%v err=%v, want false nil", changed, err)
	}
	changed, err = st.SyncOIDCRole(ctx, viewer, "admin")
	if err != nil || !changed {
		t.Fatalf("promote: changed=%v err=%v", changed, err)
	}
	changed, err = st.SyncOIDCRole(ctx, admin, "operator")
	if err != nil || !changed {
		t.Fatalf("demote with a second admin present: changed=%v err=%v", changed, err)
	}
	changed, err = st.SyncOIDCRole(ctx, admin, "operator")
	if err != nil || changed {
		t.Fatalf("no-op sync: changed=%v err=%v", changed, err)
	}
	u, err := st.OIDCUserByID(ctx, admin)
	if err != nil || u.Role != "operator" {
		t.Fatalf("after demotion = %+v, %v; want role operator", u, err)
	}
	if _, err := st.SyncOIDCRole(ctx, 9999, "viewer"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing user: err = %v, want ErrNotFound", err)
	}
}

// A disabled admin does not count as the remaining admin, and demoting a
// disabled admin is always allowed.
func TestSyncOIDCRole_DisabledAdmins(t *testing.T) {
	ctx := context.Background()
	st := openOIDCTestStore(t)
	active := insertLocalUser(t, st, "root", "admin")
	off := insertLocalUser(t, st, "off", "admin")
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE users SET disabled = 1 WHERE id = ?`, off)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if changed, err := st.SyncOIDCRole(ctx, active, "viewer"); err != nil || changed {
		t.Fatalf("demoting the only enabled admin: changed=%v err=%v, want false nil", changed, err)
	}
	if changed, err := st.SyncOIDCRole(ctx, off, "viewer"); err != nil || !changed {
		t.Fatalf("demoting a disabled admin: changed=%v err=%v, want true nil", changed, err)
	}
}

func TestSettingsBulkAndPasswordPolicy(t *testing.T) {
	ctx := context.Background()
	st := openOIDCTestStore(t)

	if err := st.SetSettings(ctx, map[string]string{"oidc.issuer": "https://a", "oidc.enabled": "false", "other.key": "1"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSettings(ctx, map[string]string{"oidc.issuer": "https://b"}); err != nil {
		t.Fatal(err)
	}
	// A key that only looks like the prefix to LIKE must not match.
	if err := st.SetSettings(ctx, map[string]string{"oidcXissuer": "nope", "oidc_x": "nope"}); err != nil {
		t.Fatal(err)
	}
	kv, err := st.SettingsByPrefix(ctx, "oidc.")
	if err != nil {
		t.Fatal(err)
	}
	if len(kv) != 2 || kv["oidc.issuer"] != "https://b" || kv["oidc.enabled"] != "false" {
		t.Fatalf("SettingsByPrefix = %v", kv)
	}

	cases := []struct {
		enabled, disable string
		want             bool
	}{
		{"false", "false", false},
		{"true", "false", false},
		{"false", "true", false}, // without OIDC nobody could sign in, so the flag is ignored
		{"true", "true", true},
	}
	for _, c := range cases {
		if err := st.SetSettings(ctx, map[string]string{"oidc.enabled": c.enabled, "oidc.disable_password_login": c.disable}); err != nil {
			t.Fatal(err)
		}
		got, err := st.PasswordLoginRestricted(ctx)
		if err != nil || got != c.want {
			t.Fatalf("enabled=%s disable=%s: got %v, %v; want %v", c.enabled, c.disable, got, err, c.want)
		}
	}
}

// Only the three user roles may be stored; anything else ("none", the D23
// default_role that refuses sign-in, included) is a clear error rather than
// a raw CHECK constraint failure, and nothing is written.
func TestOIDCRoleIsValidated(t *testing.T) {
	ctx := context.Background()
	st := openOIDCTestStore(t)
	now := oidcTestStart.UnixMilli()
	id := insertLocalUser(t, st, "v", "viewer")
	for _, role := range []string{"none", "root", "", "Admin"} {
		if _, err := st.CreateOIDCUser(ctx, "x", role, "sub-"+role, now); err == nil ||
			!strings.Contains(err.Error(), "invalid role") {
			t.Fatalf("CreateOIDCUser role %q: err = %v, want invalid role", role, err)
		}
		if changed, err := st.SyncOIDCRole(ctx, id, role); changed || err == nil ||
			!strings.Contains(err.Error(), "invalid role") {
			t.Fatalf("SyncOIDCRole role %q: changed=%v err=%v, want invalid role", role, changed, err)
		}
	}
	var n int
	if err := st.Reader().QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("users = %d, %v; want 1", n, err)
	}
	if u, err := st.OIDCUserByID(ctx, id); err != nil || u.Role != "viewer" {
		t.Fatalf("user after refused syncs = %+v, %v", u, err)
	}
}
