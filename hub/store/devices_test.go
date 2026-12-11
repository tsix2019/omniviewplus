package store

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func second[T any](_ T, err error) error { return err }

func TestDeviceCRUD(t *testing.T) {
	st, clk := openTest(t)
	ctx := context.Background()

	id, err := st.CreateDevice(ctx, "web-1", "prod", "hash-1", "fp-1")
	if err != nil {
		t.Fatal(err)
	}
	d, err := st.GetDevice(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "web-1" || d.Group != "prod" || d.Fingerprint != "fp-1" || d.CreatedAt != t0 {
		t.Fatalf("unexpected device: %+v", d)
	}
	if d.Unsupported == nil || len(d.Unsupported) != 0 {
		t.Fatalf("Unsupported = %#v, want empty non-nil slice", d.Unsupported)
	}

	if byTok, err := st.DeviceByTokenHash(ctx, "hash-1"); err != nil || byTok.ID != id {
		t.Fatalf("DeviceByTokenHash = %+v, %v", byTok, err)
	}
	if byFP, err := st.DeviceByFingerprint(ctx, "fp-1"); err != nil || byFP.ID != id {
		t.Fatalf("DeviceByFingerprint = %+v, %v", byFP, err)
	}
	for name, err := range map[string]error{
		"GetDevice":           second(st.GetDevice(ctx, 999)),
		"DeviceByTokenHash":   second(st.DeviceByTokenHash(ctx, "nope")),
		"DeviceByFingerprint": second(st.DeviceByFingerprint(ctx, "nope")),
		"empty fingerprint":   second(st.DeviceByFingerprint(ctx, "")),
	} {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: err = %v, want ErrNotFound", name, err)
		}
	}

	if _, err := st.CreateDevice(ctx, "dup", "", "hash-1", ""); err == nil {
		t.Error("duplicate token hash must fail")
	}

	clk.Advance(5 * time.Second)
	hello := &ovpv1.Hello{
		Protocol: 1, AgentVersion: "0.1.0", InstallType: "binary", Hostname: "web-1.local",
		Os: "linux", Arch: "amd64", Platform: "ubuntu 24.04", Kernel: "6.8.0",
		UnsupportedMetrics: []string{"diskio.busy"},
	}
	if err := st.UpdateDeviceHello(ctx, id, hello, "203.0.113.5"); err != nil {
		t.Fatal(err)
	}
	d, err = st.GetDevice(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if d.Hostname != "web-1.local" || d.OS != "linux" || d.Arch != "amd64" || d.Platform != "ubuntu 24.04" ||
		d.Kernel != "6.8.0" || d.AgentVersion != "0.1.0" || d.InstallType != "binary" || d.LastIP != "203.0.113.5" {
		t.Fatalf("hello not applied: %+v", d)
	}
	if !reflect.DeepEqual(d.Unsupported, []string{"diskio.busy"}) {
		t.Fatalf("Unsupported = %v", d.Unsupported)
	}
	if d.LastSeen != t0+5000 {
		t.Fatalf("LastSeen = %d, want %d", d.LastSeen, t0+5000)
	}
	if err := st.UpdateDeviceHello(ctx, 999, hello, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}

	if _, err := st.CreateDevice(ctx, "db-1", "", "hash-2", ""); err != nil {
		t.Fatal(err)
	}
	list, err := st.ListDevices(ctx)
	if err != nil || len(list) != 2 || list[0].Name != "web-1" || list[1].Name != "db-1" {
		t.Fatalf("ListDevices = %+v, %v", list, err)
	}
}

func TestEnrollDevice(t *testing.T) {
	st, clk := openTest(t)
	ctx := context.Background()
	mustExec(t, st, `INSERT INTO enroll_tokens(name, token_hash, grp, max_uses, created_at) VALUES('lab', 'enr-1', 'lab', 3, ?)`, t0)
	mustExec(t, st, `INSERT INTO enroll_tokens(name, token_hash, expires_at, created_at) VALUES('old', 'enr-old', ?, ?)`, t0+1000, t0)

	if err := st.EnrollTokenUsable(ctx, "enr-1"); err != nil {
		t.Fatal(err)
	}
	if err := st.EnrollTokenUsable(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}

	// First machine: a new device in the token's group.
	r1, err := st.EnrollDevice(ctx, EnrollParams{EnrollHash: "enr-1", Fingerprint: "fp-a", Name: "a", NewTokenHash: "dev-a1"})
	if err != nil || !r1.Created {
		t.Fatalf("first enroll = %+v, %v", r1, err)
	}
	d, err := st.GetDevice(ctx, r1.DeviceID)
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "a" || d.Group != "lab" || d.Fingerprint != "fp-a" {
		t.Fatalf("enrolled device = %+v", d)
	}

	// Same machine again: same device, token rotated, and the re-bind
	// consumes a use of the token like an enrolment.
	r2, err := st.EnrollDevice(ctx, EnrollParams{EnrollHash: "enr-1", Fingerprint: "fp-a", Name: "ignored", NewTokenHash: "dev-a2"})
	if err != nil || r2.Created || r2.DeviceID != r1.DeviceID {
		t.Fatalf("re-enroll = %+v, %v", r2, err)
	}
	if _, err := st.DeviceByTokenHash(ctx, "dev-a1"); !errors.Is(err, ErrNotFound) {
		t.Fatal("old device token must stop working after re-enroll")
	}
	if got, err := st.DeviceByTokenHash(ctx, "dev-a2"); err != nil || got.Name != "a" {
		t.Fatalf("new token lookup = %+v, %v", got, err)
	}
	if n := queryInt(t, st, `SELECT uses FROM enroll_tokens WHERE token_hash = 'enr-1'`); n != 2 {
		t.Fatalf("uses = %d, want 2 (the re-bind counts)", n)
	}

	// Second machine uses the last slot; a third is refused, and so is a
	// re-bind of a known machine: an exhausted token re-binds nothing.
	if r, err := st.EnrollDevice(ctx, EnrollParams{EnrollHash: "enr-1", Fingerprint: "fp-b", Name: "b", NewTokenHash: "dev-b1"}); err != nil || !r.Created {
		t.Fatalf("second machine = %+v, %v", r, err)
	}
	if _, err := st.EnrollDevice(ctx, EnrollParams{EnrollHash: "enr-1", Fingerprint: "fp-c", Name: "c", NewTokenHash: "dev-c1"}); !errors.Is(err, ErrEnrollExhausted) {
		t.Fatalf("err = %v, want ErrEnrollExhausted", err)
	}
	if _, err := st.EnrollDevice(ctx, EnrollParams{EnrollHash: "enr-1", Fingerprint: "fp-b", Name: "b", NewTokenHash: "dev-b2"}); !errors.Is(err, ErrEnrollExhausted) {
		t.Fatalf("known machine with exhausted token: err = %v, want ErrEnrollExhausted", err)
	}
	if _, err := st.DeviceByTokenHash(ctx, "dev-b1"); err != nil {
		t.Fatalf("a refused re-bind changed the device token: %v", err)
	}
	if err := st.EnrollTokenUsable(ctx, "enr-1"); !errors.Is(err, ErrEnrollExhausted) {
		t.Fatalf("EnrollTokenUsable(exhausted) = %v, want ErrEnrollExhausted", err)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM devices`); n != 2 {
		t.Fatalf("devices = %d, want 2", n)
	}

	// Expiry.
	clk.Advance(2 * time.Second)
	if err := st.EnrollTokenUsable(ctx, "enr-old"); !errors.Is(err, ErrEnrollExpired) {
		t.Fatalf("err = %v, want ErrEnrollExpired", err)
	}
	if _, err := st.EnrollDevice(ctx, EnrollParams{EnrollHash: "enr-old", Fingerprint: "fp-z", Name: "z", NewTokenHash: "dev-z"}); !errors.Is(err, ErrEnrollExpired) {
		t.Fatalf("err = %v, want ErrEnrollExpired", err)
	}
	if _, err := st.EnrollDevice(ctx, EnrollParams{EnrollHash: "missing", Fingerprint: "fp-z", Name: "z", NewTokenHash: "dev-z"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

// Re-binding a known machine needs what enrolling a new one needs, and its
// device's group: a token that is unknown, expired, exhausted or of another
// group changes nothing.
func TestEnrollRebindNeedsUsableTokenOfDeviceGroup(t *testing.T) {
	st, clk := openTest(t)
	ctx := context.Background()
	mustExec(t, st, `INSERT INTO enroll_tokens(name, token_hash, grp, created_at) VALUES('lab', 'enr-lab', 'lab', ?)`, t0)
	mustExec(t, st, `INSERT INTO enroll_tokens(name, token_hash, grp, created_at) VALUES('prod', 'enr-prod', 'prod', ?)`, t0)
	mustExec(t, st, `INSERT INTO enroll_tokens(name, token_hash, grp, expires_at, created_at) VALUES('lab-old', 'enr-lab-old', 'lab', ?, ?)`, t0+1000, t0)
	r, err := st.EnrollDevice(ctx, EnrollParams{EnrollHash: "enr-lab", Fingerprint: "fp-a", Name: "a", NewTokenHash: "dev-1"})
	if err != nil || !r.Created {
		t.Fatalf("enroll = %+v, %v", r, err)
	}
	clk.Advance(2 * time.Second) // enr-lab-old is expired from here on

	for name, c := range map[string]struct {
		hash string
		want error
	}{
		"other group": {"enr-prod", ErrEnrollWrongGroup},
		"expired":     {"enr-lab-old", ErrEnrollExpired},
		"unknown":     {"enr-missing", ErrNotFound},
	} {
		if _, err := st.EnrollDevice(ctx, EnrollParams{EnrollHash: c.hash, Fingerprint: "fp-a", Name: "a", NewTokenHash: "dev-x"}); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", name, err, c.want)
		}
	}
	if _, err := st.DeviceByTokenHash(ctx, "dev-1"); err != nil {
		t.Fatalf("a refused re-bind changed the device token: %v", err)
	}
	if n := queryInt(t, st, `SELECT COALESCE(SUM(uses), 0) FROM enroll_tokens WHERE token_hash <> 'enr-lab'`); n != 0 {
		t.Fatalf("refused re-binds consumed %d uses", n)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM audit_log WHERE action = 'device.rebind'`); n != 0 {
		t.Fatalf("%d device.rebind entries for refused re-binds", n)
	}

	// The device's group is what counts, also after an administrator moved it.
	mustExec(t, st, `UPDATE devices SET grp = 'prod' WHERE id = ?`, r.DeviceID)
	if _, err := st.EnrollDevice(ctx, EnrollParams{EnrollHash: "enr-lab", Fingerprint: "fp-a", Name: "a", NewTokenHash: "dev-2"}); !errors.Is(err, ErrEnrollWrongGroup) {
		t.Fatalf("lab token for a prod device: err = %v, want ErrEnrollWrongGroup", err)
	}
	r2, err := st.EnrollDevice(ctx, EnrollParams{EnrollHash: "enr-prod", Fingerprint: "fp-a", Name: "a", NewTokenHash: "dev-3"})
	if err != nil || r2.Created || r2.DeviceID != r.DeviceID {
		t.Fatalf("re-bind with the prod token = %+v, %v", r2, err)
	}
	if n := queryInt(t, st, `SELECT uses FROM enroll_tokens WHERE token_hash = 'enr-prod'`); n != 1 {
		t.Fatalf("prod token uses = %d, want 1", n)
	}
}

func TestSettings(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	if _, ok, err := st.GetSetting(ctx, "update.latest"); err != nil || ok {
		t.Fatalf("missing key: ok=%v err=%v", ok, err)
	}
	if err := st.SetSetting(ctx, "update.latest", "0.2.0"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(ctx, "update.latest", "0.3.0"); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := st.GetSetting(ctx, "update.latest"); err != nil || !ok || v != "0.3.0" {
		t.Fatalf("got %q ok=%v err=%v", v, ok, err)
	}
}

func TestSaveInventory(t *testing.T) {
	st, clk := openTest(t)
	ctx := context.Background()
	id, _ := st.CreateDevice(ctx, "a", "", "h", "")
	if err := st.SaveInventory(ctx, id, "hardware", []byte(`{"cpu":{"cores":4}}`)); err != nil {
		t.Fatal(err)
	}
	clk.Advance(time.Minute)
	if err := st.SaveInventory(ctx, id, "hardware", []byte(`{"cpu":{"cores":8}}`)); err != nil {
		t.Fatal(err)
	}
	var doc string
	var updated int64
	if err := st.Reader().QueryRow(`SELECT json, updated_at FROM device_inventory WHERE device_id = ? AND kind = 'hardware'`, id).Scan(&doc, &updated); err != nil {
		t.Fatal(err)
	}
	if doc != `{"cpu":{"cores":8}}` || updated != t0+60000 {
		t.Fatalf("got %s at %d", doc, updated)
	}
	if err := st.SaveInventory(ctx, id, "bogus", []byte(`{}`)); err == nil {
		t.Error("unknown kind must fail")
	}
	if err := st.SaveInventory(ctx, 999, "netinfo", []byte(`{}`)); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown device: err = %v, want ErrNotFound", err)
	}
}

func TestSaveInventoryForDeletedDevice(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	id, _ := st.CreateDevice(ctx, "a", "", "h", "")
	mustExec(t, st, `DELETE FROM devices WHERE id = ?`, id)
	if err := st.SaveInventory(ctx, id, "hardware", []byte(`{}`)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM device_inventory`); n != 0 {
		t.Fatalf("device_inventory = %d rows", n)
	}
}

func TestEnrollEmptyFingerprintAndUnlimited(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	mustExec(t, st, `INSERT INTO enroll_tokens(name, token_hash, created_at) VALUES('open', 'enr-open', ?)`, t0)
	id, err := st.CreateDevice(ctx, "admin", "", "admin-tok", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, fp := range []string{"", "  "} {
		if _, err := st.EnrollDevice(ctx, EnrollParams{EnrollHash: "enr-open", Fingerprint: fp, Name: "x", NewTokenHash: "evil"}); err == nil {
			t.Fatalf("fingerprint %q must be rejected", fp)
		}
	}
	d, err := st.GetDevice(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DeviceByTokenHash(ctx, "admin-tok"); err != nil || d.ID != id {
		t.Fatalf("existing device token changed: %v", err)
	}
	for _, fp := range []string{"u1", "u2", "u3"} {
		if r, err := st.EnrollDevice(ctx, EnrollParams{EnrollHash: "enr-open", Fingerprint: fp, Name: fp, NewTokenHash: "t-" + fp}); err != nil || !r.Created {
			t.Fatalf("unlimited enroll %s = %+v, %v", fp, r, err)
		}
	}
}
