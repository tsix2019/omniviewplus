package store

import (
	"context"
	"strconv"
	"strings"
	"testing"
)

// Enrolment creates a device and a re-bind hands a known machine a new
// device token; both are recorded in the audit log in the same
// transaction, with the agent's address and without secrets.
func TestEnrollDeviceAudited(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	mustExec(t, st, `INSERT INTO enroll_tokens(name, token_hash, grp, max_uses, created_at) VALUES('lab', 'enr-1', 'rack-a', 2, ?)`, t0)
	tokID := queryInt(t, st, `SELECT id FROM enroll_tokens WHERE token_hash = 'enr-1'`)

	r1, err := st.EnrollDevice(ctx, EnrollParams{EnrollHash: "enr-1", Fingerprint: "fp-secret-a", Name: "edge", NewTokenHash: "dev-hash-1", IP: "198.51.100.7"})
	if err != nil || !r1.Created {
		t.Fatalf("enroll = %+v, %v", r1, err)
	}
	// The re-bind uses the token's second use.
	r2, err := st.EnrollDevice(ctx, EnrollParams{EnrollHash: "enr-1", Fingerprint: "fp-secret-a", Name: "edge", NewTokenHash: "dev-hash-2", IP: "203.0.113.9"})
	if err != nil || r2.Created || r2.DeviceID != r1.DeviceID {
		t.Fatalf("re-bind = %+v, %v", r2, err)
	}

	list, err := st.ListAudit(ctx, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("audit entries = %+v; want 2", list)
	}
	rebind, enroll := list[0], list[1]
	target := "device:" + strconv.FormatInt(r1.DeviceID, 10)
	if enroll.Action != "device.enroll" || enroll.Target != target || enroll.IP != "198.51.100.7" || enroll.At != t0 || enroll.UserID != nil {
		t.Fatalf("enroll entry = %+v", enroll)
	}
	if want := `{"enroll_token_id":` + strconv.FormatInt(tokID, 10) + `,"enroll_token":"lab","name":"edge","group":"rack-a"}`; enroll.Detail != want {
		t.Fatalf("enroll detail = %s; want %s", enroll.Detail, want)
	}
	if rebind.Action != "device.rebind" || rebind.Target != target || rebind.IP != "203.0.113.9" || rebind.UserID != nil {
		t.Fatalf("re-bind entry = %+v", rebind)
	}
	if want := `{"enroll_token_id":` + strconv.FormatInt(tokID, 10) + `,"enroll_token":"lab"}`; rebind.Detail != want {
		t.Fatalf("re-bind detail = %s; want %s", rebind.Detail, want)
	}
	for _, e := range list {
		for _, secret := range []string{"fp-secret", "dev-hash", "enr-1"} {
			if strings.Contains(e.Detail+e.Target, secret) {
				t.Fatalf("audit entry %+v leaks %q", e, secret)
			}
		}
	}
}

// A refused enrolment or re-bind changes nothing, so it writes no audit entry.
func TestEnrollDeviceRefusedNotAudited(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	mustExec(t, st, `INSERT INTO enroll_tokens(name, token_hash, max_uses, uses, created_at) VALUES('used', 'enr-1', 1, 1, ?)`, t0)
	if _, err := st.EnrollDevice(ctx, EnrollParams{EnrollHash: "enr-1", Fingerprint: "fp-new", Name: "x", NewTokenHash: "h", IP: "192.0.2.1"}); err == nil {
		t.Fatal("an exhausted token enrolled a new machine")
	}
	mustExec(t, st, `INSERT INTO devices(name, grp, token_hash, fingerprint, created_at) VALUES('known', '', 'dev-1', 'fp-known', ?)`, t0)
	if _, err := st.EnrollDevice(ctx, EnrollParams{EnrollHash: "enr-1", Fingerprint: "fp-known", Name: "x", NewTokenHash: "h", IP: "192.0.2.1"}); err == nil {
		t.Fatal("an exhausted token re-bound a known machine")
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM audit_log`); n != 0 {
		t.Fatalf("%d audit entries after a refused enrolment", n)
	}
}
