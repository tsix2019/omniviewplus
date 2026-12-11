package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func openP2(t *testing.T) (*Store, *clock.Fake) {
	t.Helper()
	clk := clock.NewFake(time.UnixMilli(1790000000000))
	st, err := Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st, clk
}

func TestFreshDatabaseIsAtLeastVersion2(t *testing.T) {
	st, _ := openP2(t)
	v, err := st.SchemaVersion(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if v < 2 {
		t.Fatalf("schema version = %d, want >= 2 (is migrations/0002_v02.sql embedded?)", v)
	}
}

func TestSnapshotRoundTrip(t *testing.T) {
	ctx := context.Background()
	st, clk := openP2(t)
	id, err := st.CreateDevice(ctx, "nas", "", "hash-1", "")
	if err != nil {
		t.Fatal(err)
	}

	if _, _, err := st.GetSnapshot(ctx, id, "containers"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing snapshot: err = %v, want ErrNotFound", err)
	}

	first := []byte(`{"total":0,"truncated":false,"containers":[]}`)
	if err := st.SaveInventory(ctx, id, "containers", first); err != nil {
		t.Fatalf("SaveInventory(containers): %v", err)
	}
	got, at1, err := st.GetSnapshot(ctx, id, "containers")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(first) {
		t.Fatalf("json = %s", got)
	}
	if at1 <= 0 {
		t.Fatalf("updated_at = %d, want a Unix-millisecond time", at1)
	}

	clk.Advance(time.Minute)
	second := []byte(`{"total":1,"truncated":false,"containers":[]}`)
	if err := st.SaveInventory(ctx, id, "containers", second); err != nil {
		t.Fatal(err)
	}
	got, at2, err := st.GetSnapshot(ctx, id, "containers")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(second) || at2 <= at1 {
		t.Fatalf("after update: json = %s, updated_at %d -> %d", got, at1, at2)
	}

	for _, kind := range []string{"smart", "pools", "services"} {
		if err := st.SaveInventory(ctx, id, kind, []byte(`{}`)); err != nil {
			t.Errorf("SaveInventory(%s): %v", kind, err)
		}
	}
	if _, _, err := st.GetSnapshot(ctx, id+100, "containers"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown device: err = %v", err)
	}
}

func TestDeviceCapabilities(t *testing.T) {
	ctx := context.Background()
	st, _ := openP2(t)
	id, err := st.CreateDevice(ctx, "nas", "", "hash-1", "")
	if err != nil {
		t.Fatal(err)
	}

	caps, err := st.DeviceCapabilities(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if caps == nil || len(caps) != 0 {
		t.Fatalf("default capabilities = %#v, want empty non-nil", caps)
	}

	want := []string{"snapshot.containers", "logs.container"}
	if err := st.SetDeviceCapabilities(ctx, id, want); err != nil {
		t.Fatal(err)
	}
	if caps, _ = st.DeviceCapabilities(ctx, id); !reflect.DeepEqual(caps, want) {
		t.Fatalf("capabilities = %v", caps)
	}

	if err := st.SetDeviceCapabilities(ctx, id, nil); err != nil {
		t.Fatal(err)
	}
	if caps, _ = st.DeviceCapabilities(ctx, id); caps == nil || len(caps) != 0 {
		t.Fatalf("after clearing: %#v", caps)
	}

	if err := st.SetDeviceCapabilities(ctx, id+100, want); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown device: err = %v", err)
	}
	if _, err := st.DeviceCapabilities(ctx, id+100); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown device: err = %v", err)
	}
}

// The capabilities of a Hello are stored in the same write as the rest of it
// (watch A15-3), so a refused handshake leaves no capability list behind.
func TestUpdateDeviceHelloStoresCapabilities(t *testing.T) {
	ctx := context.Background()
	st, _ := openP2(t)
	id, err := st.CreateDevice(ctx, "nas", "", "hash-1", "")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"snapshot.containers", "logs.container"}
	if err := st.UpdateDeviceHello(ctx, id, &ovpv1.Hello{Protocol: 1, Capabilities: want}, "203.0.113.5"); err != nil {
		t.Fatal(err)
	}
	if caps, err := st.DeviceCapabilities(ctx, id); err != nil || !reflect.DeepEqual(caps, want) {
		t.Fatalf("capabilities = %v, %v; want %v", caps, err, want)
	}
	// A phase-1 agent announces nothing: the list is cleared, never null.
	if err := st.UpdateDeviceHello(ctx, id, &ovpv1.Hello{Protocol: 1}, "203.0.113.5"); err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := st.Reader().QueryRowContext(ctx, `SELECT capabilities FROM devices WHERE id = ?`, id).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if raw != "[]" {
		t.Fatalf("stored capabilities = %q, want []", raw)
	}
}

// GET /devices/{id}/inventory reads only the two inventory documents, not
// the (up to 256 KiB) state snapshots that share the table (watch A15-2).
func TestGetInventorySkipsSnapshots(t *testing.T) {
	ctx := context.Background()
	st, _ := openP2(t)
	id, err := st.CreateDevice(ctx, "nas", "", "hash-1", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"hardware", "netinfo", "containers", "smart", "pools", "services"} {
		if err := st.SaveInventory(ctx, id, kind, []byte(`{}`)); err != nil {
			t.Fatalf("SaveInventory(%s): %v", kind, err)
		}
	}
	items, err := st.GetInventory(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, it := range items {
		kinds = append(kinds, it.Kind)
	}
	if !reflect.DeepEqual(kinds, []string{"hardware", "netinfo"}) {
		t.Fatalf("GetInventory kinds = %v, want [hardware netinfo]", kinds)
	}
}

// phase1Database writes a database exactly as a phase-1 hub leaves it:
// only migration 1 applied, with a device and its inventory.
func phase1Database(t *testing.T, path string) {
	t.Helper()
	ctx := context.Background()
	ms, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, q := range []string{
		`PRAGMA journal_mode = WAL`, `PRAGMA foreign_keys = ON`, ms[0].sql, `PRAGMA user_version = 1`,
		`INSERT INTO devices(id, name, token_hash, created_at) VALUES(1, 'nas', 'hash-1', 1000)`,
		`INSERT INTO device_inventory(device_id, kind, json, updated_at) VALUES(1, 'hardware', '{"cpu":"x"}', 1111)`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("%.40s: %v", q, err)
		}
	}
}

func TestOpenMigratesPhase1Database(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ovp.db")
	phase1Database(t, path)
	if v, err := FileSchemaVersion(ctx, path); err != nil || v != 1 {
		t.Fatalf("precondition: FileSchemaVersion = %d, %v; want 1", v, err)
	}

	st, err := Open(ctx, path, clock.NewFake(time.UnixMilli(1790000000000)))
	if err != nil {
		t.Fatalf("Open of a phase-1 database: %v", err)
	}
	defer st.Close()
	if v, err := st.SchemaVersion(ctx); err != nil || int64(v) != latestVersion(t) || v < 2 {
		t.Fatalf("SchemaVersion = %d, %v; want %d", v, err, latestVersion(t))
	}
	doc, at, err := st.GetSnapshot(ctx, 1, "hardware")
	if err != nil || string(doc) != `{"cpu":"x"}` || at != 1111 {
		t.Fatalf("phase-1 inventory after migration = %s, %d, %v", doc, at, err)
	}
	if caps, err := st.DeviceCapabilities(ctx, 1); err != nil || caps == nil || len(caps) != 0 {
		t.Fatalf("capabilities of a phase-1 device = %#v, %v", caps, err)
	}
	if err := st.SaveInventory(ctx, 1, "containers", []byte(`{"total":0}`)); err != nil {
		t.Fatalf("snapshot write after migration: %v", err)
	}
	if problems, err := st.IntegrityCheck(ctx); err != nil || len(problems) != 0 {
		t.Fatalf("IntegrityCheck = %v, %v", problems, err)
	}
}

// A phase-1 binary (it knows migration 1 only) must refuse a database that
// a v0.2 hub has migrated, instead of running on a schema it does not know.
func TestPhase1BinaryRefusesSchema2(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ovp.db")
	st, err := Open(ctx, path, clock.NewFake(time.UnixMilli(1790000000000)))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	ms, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	err = migrateTo(ctx, db, ms[:1])
	if err == nil || !strings.Contains(err.Error(), "newer than this binary supports (1)") {
		t.Fatalf("err = %v, want the newer-schema refusal", err)
	}
	if v, err := FileSchemaVersion(ctx, path); err != nil || int64(v) != latestVersion(t) {
		t.Fatalf("schema version after the refusal = %d, %v", v, err)
	}
}
