package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

func openM5Store(t *testing.T) *Store {
	t.Helper()
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))
	st, err := Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func m5User(t *testing.T, st *Store, name, role string) int64 {
	t.Helper()
	id, err := st.CreateUser(context.Background(), name, "x", role, false, 1000)
	if err != nil {
		t.Fatalf("create user %s: %v", name, err)
	}
	return id
}

func m5Exec(t *testing.T, st *Store, query string, args ...any) {
	t.Helper()
	err := st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(query, args...)
		return err
	})
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

// m5Device creates a phone for the user and fails the test if that fails.
func m5Device(t *testing.T, st *Store, uid int64, name, platform, tokenHash, widgetHash string) int64 {
	t.Helper()
	id, err := st.CreateMobileDevice(context.Background(), uid, name, platform, "", tokenHash, widgetHash, 1)
	if err != nil {
		t.Fatalf("create mobile device %s: %v", name, err)
	}
	return id
}

// m5DeviceByHash looks a phone up by its token hash and fails the test if
// that fails.
func m5DeviceByHash(t *testing.T, st *Store, tokenHash string) *MobileDevice {
	t.Helper()
	d, err := st.MobileDeviceByTokenHash(context.Background(), tokenHash)
	if err != nil {
		t.Fatalf("MobileDeviceByTokenHash(%q): %v", tokenHash, err)
	}
	return d
}

// TestMigration5UpgradeKeepsData rewinds a database to schema version 4,
// reopens it and checks that migration 5 creates mobile_devices with exactly
// the columns of the spec without touching existing rows.
func TestMigration5UpgradeKeepsData(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ovp.db")
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))

	st, err := Open(ctx, path, clk)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	uid, err := st.CreateUser(ctx, "keeper", "x", "admin", false, 1)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	// Rewinding to version 4 also drops the tables of the later migrations
	// (reports: migration 7, with the columns migration 10 adds to it;
	// channels.digest_sec: migration 9), which run again on the reopen.
	for _, q := range []string{`DROP TABLE IF EXISTS mobile_devices`, `DROP TABLE IF EXISTS reports`, `ALTER TABLE channels DROP COLUMN digest_sec`, `PRAGMA user_version = 4`} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("raw close: %v", err)
	}

	st, err = Open(ctx, path, clk)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer st.Close()

	if v, err := st.SchemaVersion(ctx); err != nil || v < 5 {
		t.Fatalf("schema version = %d, %v; want >= 5", v, err)
	}
	rows, err := st.Reader().QueryContext(ctx, `SELECT name FROM pragma_table_info('mobile_devices') ORDER BY cid`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			t.Fatal(err)
		}
		cols = append(cols, c)
	}
	want := []string{"id", "user_id", "name", "platform", "app_version", "token_hash", "widget_token_hash",
		"push_provider", "push_token", "push_env", "push_min_severity", "push_privacy", "last_seen", "created_at"}
	if !reflect.DeepEqual(cols, want) {
		t.Fatalf("mobile_devices columns = %v\nwant %v", cols, want)
	}
	var name string
	if err := st.Reader().QueryRowContext(ctx, `SELECT username FROM users WHERE id = ?`, uid).Scan(&name); err != nil || name != "keeper" {
		t.Fatalf("user row lost: %q, %v", name, err)
	}
}

func TestMobileDeviceLifecycle(t *testing.T) {
	st := openM5Store(t)
	ctx := context.Background()
	alice := m5User(t, st, "alice", "operator")
	bob := m5User(t, st, "bob", "viewer")

	id, err := st.CreateMobileDevice(ctx, alice, "iPhone 17", "ios", "0.6.0", "hash-a", "whash-a", 5000)
	if err != nil {
		t.Fatalf("CreateMobileDevice: %v", err)
	}
	if _, err := st.CreateMobileDevice(ctx, bob, "dup", "android", "", "hash-a", "whash-x", 5000); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate token hash err = %v; want ErrConflict", err)
	}
	if _, err := st.CreateMobileDevice(ctx, bob, "dup", "android", "", "hash-y", "whash-a", 5000); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate widget hash err = %v; want ErrConflict", err)
	}
	if _, err := st.CreateMobileDevice(ctx, bob, "bad", "windows", "", "hash-z", "whash-z", 5000); err == nil {
		t.Fatal("platform outside ios|android was accepted")
	}

	d, err := st.MobileDeviceByTokenHash(ctx, "hash-a")
	want := &MobileDevice{ID: id, UserID: alice, Name: "iPhone 17", Platform: "ios", AppVersion: "0.6.0",
		PushMinSeverity: "warning", PushPrivacy: "full", LastSeen: 5000, CreatedAt: 5000}
	if err != nil || !reflect.DeepEqual(d, want) {
		t.Fatalf("MobileDeviceByTokenHash = %+v, %v\nwant %+v", d, err, want)
	}
	if w, err := st.MobileDeviceByWidgetTokenHash(ctx, "whash-a"); err != nil || w.ID != id {
		t.Fatalf("MobileDeviceByWidgetTokenHash = %+v, %v", w, err)
	}
	// The two hashes are not interchangeable.
	if _, err := st.MobileDeviceByTokenHash(ctx, "whash-a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("widget hash used as token hash: err = %v; want ErrNotFound", err)
	}
	if _, err := st.MobileDeviceByWidgetTokenHash(ctx, "hash-a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("token hash used as widget hash: err = %v; want ErrNotFound", err)
	}

	if err := st.TouchMobileDevice(ctx, id, 9000); err != nil {
		t.Fatal(err)
	}
	list, err := st.ListMobileDevices(ctx, alice)
	if err != nil || len(list) != 1 || list[0].LastSeen != 9000 {
		t.Fatalf("ListMobileDevices(alice) = %+v, %v", list, err)
	}
	if list, err := st.ListMobileDevices(ctx, bob); err != nil || len(list) != 0 {
		t.Fatalf("bob sees alice's phone: %+v, %v", list, err)
	}

	// Only the owner can delete.
	if err := st.DeleteMobileDevice(ctx, bob, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete by another user err = %v; want ErrNotFound", err)
	}
	if err := st.DeleteMobileDevice(ctx, alice, id); err != nil {
		t.Fatal(err)
	}
	if _, err := st.MobileDeviceByTokenHash(ctx, "hash-a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete err = %v; want ErrNotFound", err)
	}
	if _, err := st.MobileDeviceByWidgetTokenHash(ctx, "whash-a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("widget token survived the delete: %v", err)
	}
	if err := st.DeleteMobileDevice(ctx, alice, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete err = %v; want ErrNotFound", err)
	}
}

func TestMobileDevicesFollowTheUser(t *testing.T) {
	st := openM5Store(t)
	ctx := context.Background()
	uid := m5User(t, st, "gone", "viewer")
	if _, err := st.CreateMobileDevice(ctx, uid, "p", "android", "", "h1", "w1", 1); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteUser(ctx, uid); err != nil {
		t.Fatal(err)
	}
	if _, err := st.MobileDeviceByTokenHash(ctx, "h1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("device survived its user: %v", err)
	}
}

func TestMobileDeviceLimitPerUser(t *testing.T) {
	st := openM5Store(t)
	ctx := context.Background()
	uid := m5User(t, st, "many", "viewer")
	for i := 0; i < MaxMobileDevicesPerUser; i++ {
		if _, err := st.CreateMobileDevice(ctx, uid, "p", "android", "", fmt.Sprintf("h%d", i), fmt.Sprintf("w%d", i), 1); err != nil {
			t.Fatalf("device %d: %v", i, err)
		}
	}
	if _, err := st.CreateMobileDevice(ctx, uid, "p", "android", "", "h-over", "w-over", 1); !errors.Is(err, ErrMobileDeviceLimit) {
		t.Fatalf("err = %v; want ErrMobileDeviceLimit", err)
	}
	other := m5User(t, st, "other", "viewer")
	if _, err := st.CreateMobileDevice(ctx, other, "p", "android", "", "h-other", "w-other", 1); err != nil {
		t.Fatalf("the limit is per user: %v", err)
	}
}

func TestMobilePushRegistration(t *testing.T) {
	st := openM5Store(t)
	ctx := context.Background()
	admin := m5User(t, st, "root", "admin")
	viewer := m5User(t, st, "eve", "viewer")
	if err := st.SetUserLocale(ctx, viewer, "zh-CN"); err != nil {
		t.Fatal(err)
	}
	a := m5Device(t, st, admin, "a", "ios", "ha", "wa")
	b := m5Device(t, st, viewer, "b", "android", "hb", "wb")
	c := m5Device(t, st, viewer, "c", "android", "hc", "wc")

	if err := st.SetMobilePush(ctx, a, MobilePush{Provider: "apns", Token: "aa11", Env: "sandbox", MinSeverity: "critical", Privacy: "generic"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetMobilePush(ctx, b, MobilePush{Provider: "fcm", Token: "tok-1", MinSeverity: "info", Privacy: "full"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetMobilePush(ctx, 9999, MobilePush{Provider: "fcm", Token: "x", MinSeverity: "info", Privacy: "full"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown device err = %v; want ErrNotFound", err)
	}
	if err := st.SetMobilePush(ctx, b, MobilePush{Provider: "pigeon", Token: "x", MinSeverity: "info", Privacy: "full"}); err == nil {
		t.Fatal("provider outside apns|fcm was accepted")
	}

	all, err := st.ListPushTargets(ctx, nil)
	want := []PushTarget{
		{DeviceID: a, UserID: admin, UserRole: "admin", UserLocale: "", Provider: "apns", Token: "aa11", Env: "sandbox", MinSeverity: "critical", Privacy: "generic"},
		{DeviceID: b, UserID: viewer, UserRole: "viewer", UserLocale: "zh-CN", Provider: "fcm", Token: "tok-1", Env: "", MinSeverity: "info", Privacy: "full"},
	}
	if err != nil || !reflect.DeepEqual(all, want) {
		t.Fatalf("ListPushTargets(nil) = %+v, %v\nwant %+v", all, err, want)
	}
	only, err := st.ListPushTargets(ctx, []int64{viewer, 12345})
	if err != nil || len(only) != 1 || only[0].DeviceID != b {
		t.Fatalf("ListPushTargets([viewer]) = %+v, %v", only, err)
	}

	// The same push token registered by another row moves there.
	if err := st.SetMobilePush(ctx, c, MobilePush{Provider: "fcm", Token: "tok-1", MinSeverity: "warning", Privacy: "full"}); err != nil {
		t.Fatal(err)
	}
	only, err = st.ListPushTargets(ctx, []int64{viewer})
	if err != nil || len(only) != 1 || only[0].DeviceID != c {
		t.Fatalf("after re-registration targets = %+v, %v; want only device c", only, err)
	}
	if d := m5DeviceByHash(t, st, "hb"); d.PushToken != "" || d.PushProvider != "" {
		t.Fatalf("old row kept the push token: %+v", d)
	}

	// Disabled users receive nothing.
	disabled := true
	if err := st.UpdateUserAdmin(ctx, viewer, nil, &disabled); err != nil {
		t.Fatal(err)
	}
	if got, err := st.ListPushTargets(ctx, nil); err != nil || len(got) != 1 || got[0].DeviceID != a {
		t.Fatalf("targets with a disabled user = %+v, %v", got, err)
	}

	// Unregistering keeps the preferences.
	if err := st.SetMobilePush(ctx, a, MobilePush{MinSeverity: "critical", Privacy: "generic"}); err != nil {
		t.Fatal(err)
	}
	d := m5DeviceByHash(t, st, "ha")
	if d.PushProvider != "" || d.PushToken != "" || d.PushEnv != "" || d.PushMinSeverity != "critical" || d.PushPrivacy != "generic" {
		t.Fatalf("after unregister: %+v", d)
	}

	// ClearMobilePush matches provider and token; a miss is not an error.
	if err := st.SetMobilePush(ctx, a, MobilePush{Provider: "apns", Token: "aa11", Env: "production", MinSeverity: "warning", Privacy: "full"}); err != nil {
		t.Fatal(err)
	}
	if err := st.ClearMobilePush(ctx, "fcm", "aa11"); err != nil {
		t.Fatal(err)
	}
	if d := m5DeviceByHash(t, st, "ha"); d.PushToken != "aa11" {
		t.Fatal("ClearMobilePush ignored the provider")
	}
	if err := st.ClearMobilePush(ctx, "apns", "aa11"); err != nil {
		t.Fatal(err)
	}
	if d := m5DeviceByHash(t, st, "ha"); d.PushToken != "" || d.PushProvider != "" || d.PushEnv != "" {
		t.Fatalf("after ClearMobilePush: %+v", d)
	}
}

func TestMobileSummaryQueries(t *testing.T) {
	st := openM5Store(t)
	ctx := context.Background()
	dev, err := st.CreateDevice(ctx, "nas", "", "devhash", "")
	if err != nil {
		t.Fatal(err)
	}

	if n, top, err := st.MobileAlertSummary(ctx); err != nil || n != 0 || top != nil {
		t.Fatalf("empty MobileAlertSummary = %d, %+v, %v", n, top, err)
	}
	insert := `INSERT INTO alerts(device_id, key, kind, severity, title, detail, fired_at, resolved_at) VALUES(?,?,?,?,?,?,?,?)`
	m5Exec(t, st, insert, dev, "k1", "metric", "warning", "warm", "", 3000, nil)
	m5Exec(t, st, insert, dev, "k2", "offline", "critical", "older critical", "", 1000, nil)
	m5Exec(t, st, insert, dev, "k3", "metric", "critical", "newer critical", "", 2000, nil)
	m5Exec(t, st, insert, dev, "k4", "metric", "critical", "resolved critical", "", 9000, 9500)
	m5Exec(t, st, insert, dev, "k5", "metric", "info", "fyi", "", 8000, nil)
	n, top, err := st.MobileAlertSummary(ctx)
	if err != nil || n != 4 || top == nil || top.Title != "newer critical" || top.Severity != "critical" || top.FiredAt != 2000 || top.ID == 0 {
		t.Fatalf("MobileAlertSummary = %d, %+v, %v", n, top, err)
	}
	// Alerts of probes the hub runs itself have no device (device_id NULL)
	// and count like any other. Same severity and fired_at: the larger id wins.
	m5Exec(t, st, insert, dev, "k6", "metric", "critical", "tied critical", "", 2500, nil)
	m5Exec(t, st, insert, nil, "k7", "probe", "critical", "hub probe critical", "", 2500, nil)
	n, top, err = st.MobileAlertSummary(ctx)
	if err != nil || n != 6 || top == nil || top.Title != "hub probe critical" || top.FiredAt != 2500 {
		t.Fatalf("MobileAlertSummary with a hub alert = %d, %+v, %v", n, top, err)
	}

	probe := `INSERT INTO probes(device_id, name, kind, target, enabled, last_ok, created_at) VALUES(?,?,?,?,?,?,?)`
	m5Exec(t, st, probe, dev, "up", "tcp", "127.0.0.1:1", 1, 1, 1)
	m5Exec(t, st, probe, dev, "down", "tcp", "127.0.0.1:2", 1, 0, 1)
	m5Exec(t, st, probe, dev, "down but disabled", "tcp", "127.0.0.1:3", 0, 0, 1)
	m5Exec(t, st, probe, dev, "unknown", "tcp", "127.0.0.1:4", 1, nil, 1)
	if n, err := st.CountFailingProbes(ctx); err != nil || n != 1 {
		t.Fatalf("CountFailingProbes = %d, %v; want 1", n, err)
	}
	// A failing probe the hub runs itself (runner=hub, no device) counts too.
	m5Exec(t, st, `INSERT INTO probes(device_id, name, kind, target, enabled, last_ok, created_at, runner) VALUES(NULL,?,?,?,?,?,?,'hub')`,
		"hub down", "tcp", "127.0.0.1:5", 1, 0, 1)
	if n, err := st.CountFailingProbes(ctx); err != nil || n != 2 {
		t.Fatalf("CountFailingProbes with a hub probe = %d, %v; want 2", n, err)
	}

	if ok, err := st.HasEnabledChannelType(ctx, "app"); err != nil || ok {
		t.Fatalf("HasEnabledChannelType on an empty table = %v, %v", ok, err)
	}
	channel := `INSERT INTO channels(name, type, config_enc, enabled, created_at) VALUES(?,?,?,?,?)`
	m5Exec(t, st, channel, "phones off", "app", []byte{1}, 0, 1)
	m5Exec(t, st, channel, "chat", "ntfy", []byte{1}, 1, 1)
	if ok, err := st.HasEnabledChannelType(ctx, "app"); err != nil || ok {
		t.Fatalf("a disabled app channel counted as enabled: %v, %v", ok, err)
	}
	m5Exec(t, st, channel, "phones", "app", []byte{1}, 1, 1)
	if ok, err := st.HasEnabledChannelType(ctx, "app"); err != nil || !ok {
		t.Fatalf("the enabled app channel was not found: %v, %v", ok, err)
	}
}

func TestHubInstanceIDIsStable(t *testing.T) {
	st := openM5Store(t)
	ctx := context.Background()
	first, err := st.HubInstanceID(ctx)
	if err != nil || len(first) != 32 {
		t.Fatalf("HubInstanceID = %q, %v; want 32 hex characters", first, err)
	}
	second, err := st.HubInstanceID(ctx)
	if err != nil || second != first {
		t.Fatalf("second call = %q, %v; want %q", second, err, first)
	}
	if v, ok, err := st.GetSetting(ctx, "hub.instance_id"); err != nil || !ok || v != first {
		t.Fatalf("settings row = %q, %v, %v", v, ok, err)
	}
}

// TestHubInstanceIDConcurrentCallsAgree checks that INSERT OR IGNORE makes
// concurrent first calls settle on one value.
func TestHubInstanceIDConcurrentCallsAgree(t *testing.T) {
	st := openM5Store(t)
	ctx := context.Background()
	const n = 8
	ids := make([]string, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			ids[i], errs[i] = st.HubInstanceID(ctx)
		}(i)
	}
	close(start)
	wg.Wait()
	for i := 0; i < n; i++ {
		if errs[i] != nil || len(ids[i]) != 32 || ids[i] != ids[0] {
			t.Fatalf("call %d = %q, %v; want %q from every call", i, ids[i], errs[i], ids[0])
		}
	}
	if v, ok, err := st.GetSetting(ctx, "hub.instance_id"); err != nil || !ok || v != ids[0] {
		t.Fatalf("settings row = %q, %v, %v; want %q", v, ok, err, ids[0])
	}
}
