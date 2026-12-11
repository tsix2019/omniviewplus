package ingest

import (
	"context"
	"strconv"
	"strings"
	"testing"
)

// Enrolment and the fingerprint re-bind each leave an audit entry with the
// agent's address; neither the fingerprint nor a token is recorded.
func TestEnrollAndRebindAudited(t *testing.T) {
	e := newEnv(t)
	enr := e.addEnrollToken(t, "lab", 0, nil)
	fp := fingerprint("machine-1")

	_, w1, _ := e.connect(t, enrollHeader(enr, fp), helloMsg())
	_, w2, _ := e.connect(t, enrollHeader(enr, fp), helloMsg())
	if w1.GetDeviceId() != w2.GetDeviceId() {
		t.Fatalf("re-bind created a second device")
	}
	list, err := e.st.ListAudit(context.Background(), 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[1].Action != "device.enroll" || list[0].Action != "device.rebind" {
		t.Fatalf("audit = %+v; want device.enroll then device.rebind", list)
	}
	target := "device:" + strconv.FormatInt(w1.GetDeviceId(), 10)
	for _, a := range list {
		if a.Target != target || a.IP != "127.0.0.1" || a.Username != "agent" || a.UserID != nil {
			t.Fatalf("audit entry = %+v", a)
		}
		for _, secret := range []string{fp, enr, w1.GetIssuedToken(), w2.GetIssuedToken(), HashToken(enr)} {
			if strings.Contains(a.Detail, secret) {
				t.Fatalf("audit detail %s leaks a secret", a.Detail)
			}
		}
	}

	// Reconnecting with the issued device token is not an enrolment.
	e.connect(t, bearer(w2.GetIssuedToken()), helloMsg())
	if n := e.count(t, `SELECT COUNT(*) FROM audit_log`); n != 2 {
		t.Fatalf("%d audit entries after a device-token connect; want 2", n)
	}
}
