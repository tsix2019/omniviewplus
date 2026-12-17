package alert

import (
	"fmt"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/notify"
)

// Hub review I1 and decision P6-q through the API: deleting a channel fails
// its open digest at once (one notify.failed entry), and a new channel that
// SQLite gives the same id never receives the old digest, even though it
// accepts critical alerts only.
func TestDeletedChannelDigestNeverReachesTheReusedID(t *testing.T) {
	e := newAPIEnv(t)
	oldHook, newHook := newHookServer(t), newHookServer(t)
	op := auth.RoleOperator

	old := into[channelDigestBody](t, e.call(op, "POST", "/api/v1/channels", map[string]any{
		"name": "ops-chat", "type": "webhook", "config": map[string]any{"url": oldHook.URL + "/hook"}, "digest_sec": 1800}), 201)
	e.eng.disp.Send([]int64{old.ID}, notify.Message{Event: notify.EventFired, Severity: "warning", Title: "Disk almost full: nas", Device: "nas"})

	if rec := e.call(op, "DELETE", fmt.Sprintf("/api/v1/channels/%d", old.ID), nil); rec.Status != 204 {
		t.Fatalf("delete: %d %s", rec.Status, rec.Body)
	}
	waitAuditCount(t, e, "notify.failed", 1)

	created := into[channelDigestBody](t, e.call(op, "POST", "/api/v1/channels", map[string]any{
		"name": "customer-webhook", "type": "webhook", "config": map[string]any{"url": newHook.URL + "/hook"}, "min_severity": "critical"}), 201)
	if created.ID != old.ID {
		t.Fatalf("new channel id = %d, want the reused id %d", created.ID, old.ID)
	}
	e.h.Clock.Advance(time.Hour) // well past the old digest's 30 minutes

	e.eng.disp.Send([]int64{created.ID}, notify.Message{Event: notify.EventFired, Severity: "critical", Title: "sync", Device: "db"})
	deadline := time.Now().Add(5 * time.Second)
	for newHook.count() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the new channel received nothing")
		}
		time.Sleep(5 * time.Millisecond)
	}
	e.eng.disp.Close() // waits for the workers: nothing else can be sent after this
	if got, old := len(newHook.take()), len(oldHook.take()); got != 1 || old != 0 {
		t.Fatalf("requests: new channel %d (want 1: the critical alert only), old channel %d", got, old)
	}
	if n := e.auditCount("notify.failed"); n != 1 {
		t.Fatalf("notify.failed audited %d times, want 1", n)
	}
}

func (h *hookServer) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.reqs)
}

func waitAuditCount(t *testing.T, e *apiEnv, action string, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		got := e.auditCount(action)
		if got == n {
			return
		}
		if got > n || time.Now().After(deadline) {
			t.Fatalf("%s audited %d times, want %d", action, got, n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
