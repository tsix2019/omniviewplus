package notify

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// addChannelBorn adds an enabled "fake" channel with the given minimum
// severity, digest_sec and created_at.
func (e *dispEnv) addChannelBorn(name, minSeverity string, digestSec int, created int64) int64 {
	e.t.Helper()
	enc, err := e.d.SealConfig(json.RawMessage(`{"name":"` + name + `"}`))
	if err != nil {
		e.t.Fatalf("seal: %v", err)
	}
	id, err := e.st.CreateChannel(context.Background(), &store.Channel{Name: name, Type: "fake", ConfigEnc: enc,
		Enabled: true, MinSeverity: minSeverity, DigestSec: digestSec, CreatedAt: created})
	if err != nil {
		e.t.Fatalf("create channel: %v", err)
	}
	return id
}

func (e *dispEnv) deleteChannel(id int64) {
	e.t.Helper()
	if err := e.st.DeleteChannel(context.Background(), id); err != nil {
		e.t.Fatalf("delete channel: %v", err)
	}
}

// waitAudit waits until action has been audited n times; the timeout only
// turns a hang into a failure.
func (e *dispEnv) waitAudit(action string, n int) {
	e.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		got := e.auditCount(action)
		if got == n {
			return
		}
		if got > n || time.Now().After(deadline) {
			e.t.Fatalf("%s audited %d times, want %d", action, got, n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// failedDetail returns the detail of the only notify.failed entry.
func (e *dispEnv) failedDetail() string {
	e.t.Helper()
	var detail string
	if err := e.st.Reader().QueryRow(`SELECT detail FROM audit_log WHERE action = 'notify.failed'`).Scan(&detail); err != nil {
		e.t.Fatal(err)
	}
	return detail
}

// Decision P6-q: the open digest of a deleted channel fails once, with one
// notify.failed entry and no fallback, and is never sent. Forget (called by
// the delete route) fails it at once; alerts still queued join it first.
func TestDeletedChannelDigestFailsOnce(t *testing.T) {
	for _, forget := range []bool{true, false} {
		name := map[bool]string{true: "forget", false: "when due"}[forget]
		t.Run(name, func(t *testing.T) {
			e := newDigestEnv(t)
			folded := e.folded()
			a := e.addDigestChannel("a", 1800)
			b := e.addChannel("b", true, "info") // a fallback for ordinary messages
			e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "w1", Device: "nas"})
			e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "w2", Device: "nas"})
			recv(t, folded)
			recv(t, folded)
			if d := recv(t, e.clk.afters); d != 30*time.Minute {
				t.Fatalf("digest timer = %v", d)
			}

			e.deleteChannel(a)
			if forget {
				e.d.Forget(a)
				e.waitAudit("notify.failed", 1)
				if e.hasWorker(a) {
					t.Fatal("the deleted channel's worker is still registered")
				}
			} else {
				e.clk.Advance(30 * time.Minute)
				e.waitAudit("notify.failed", 1)
			}
			e.clk.Advance(time.Hour)

			// b's worker is independent; a message through it shows the
			// dispatcher is still working, and nothing else went anywhere.
			e.d.Send([]int64{b}, Message{Event: EventFired, Severity: "critical", Title: "sync"})
			if c := recv(t, e.fake.calls); c.Name != "b" || c.Msg.Title != "sync" {
				t.Fatalf("unexpected call: %+v", c)
			}
			e.closeWithin()
			if len(e.fake.calls) != 0 {
				t.Fatalf("%d extra call(s): the deleted channel's digest was sent", len(e.fake.calls))
			}
			if n := e.auditCount("notify.failed"); n != 1 {
				t.Fatalf("notify.failed audited %d times, want 1", n)
			}
			d := e.failedDetail()
			if !strings.Contains(d, `"event":"digest"`) || !strings.Contains(d, `"title":"2 alerts in the last 30 minutes"`) ||
				!strings.Contains(d, `"fallback_channels":[]`) {
				t.Fatalf("audit detail = %s", d)
			}
		})
	}
}

// Hub review I1: SQLite gives a new channel the id of the deleted
// highest-numbered one. The new channel never receives the old channel's
// digest, whether the delete route called Forget, the digest fell due
// first, or a message for the new channel reached the worker first. The
// new channel accepts critical alerts only, so the old warnings would also
// have broken its filter.
func TestReusedChannelIDNeverGetsTheOldDigest(t *testing.T) {
	cases := []struct {
		name   string
		forget bool
		due    bool  // the old digest falls due before the new channel sends
		born   int64 // created_at of the new channel; the old one has 1
	}{
		{name: "forget, same created_at", forget: true, born: 1},
		{name: "forget", forget: true, born: 2},
		{name: "no forget, digest due first", due: true, born: 2},
		{name: "no forget, new message first", born: 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newDigestEnv(t)
			folded := e.folded()
			old := e.addChannelBorn("old", "info", 1800, 1)
			e.d.Send([]int64{old}, Message{Event: EventFired, Severity: "warning", Title: "w", Device: "nas"})
			recv(t, folded)
			recv(t, e.clk.afters)

			e.deleteChannel(old)
			if tc.forget {
				e.d.Forget(old)
				e.waitAudit("notify.failed", 1)
			}
			id := e.addChannelBorn("new", "critical", 0, tc.born)
			if id != old {
				t.Fatalf("new channel id = %d, want the reused id %d", id, old)
			}
			if tc.due {
				e.clk.Advance(30 * time.Minute)
				e.waitAudit("notify.failed", 1)
			}
			e.d.Send([]int64{id}, Message{Event: EventFired, Severity: "critical", Title: "sync"})
			if c := recv(t, e.fake.calls); c.Name != "new" || c.Msg.Title != "sync" {
				t.Fatalf("first message to the new channel: %+v", c)
			}
			e.waitAudit("notify.failed", 1)
			e.clk.Advance(time.Hour)

			// A message queued for the old channel that reaches the
			// dispatcher late (its channel list was read before the delete)
			// fails instead of going to the new channel.
			if tc.born > 1 {
				msg := Message{Event: EventFired, Severity: "critical", Title: "late", At: e.clk.Now()}
				e.d.enqueue(id, job{msg: msg, del: &delivery{msg: msg, pending: 1, fallback: []int64{}}, retry: true, born: 1})
				e.waitAudit("notify.failed", 2)
			}

			e.closeWithin()
			if len(e.fake.calls) != 0 {
				t.Fatalf("%d extra call(s), first %+v", len(e.fake.calls), <-e.fake.calls)
			}
		})
	}
}

// Forget fails what else was waiting for the deleted channel with the
// delivery's usual failure handling: a message being retried falls back to
// the other channels, and a held report is audited.
func TestForgetFailsRetryingMessage(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")
	b := e.addChannel("b", true, "info")
	e.setFail("a", -1)
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "t"})
	recv(t, e.fake.calls)
	if d := recv(t, e.clk.afters); d != 2*time.Second {
		t.Fatalf("backoff = %v", d)
	}
	e.deleteChannel(a)
	e.d.Forget(a)
	if c := recv(t, e.fake.calls); c.Name != "b" || c.Msg.Title != "t" {
		t.Fatalf("fallback: %+v", c)
	}
	if n := e.auditCount("notify.failed"); n != 1 {
		t.Fatalf("notify.failed audited %d times, want 1", n)
	}
	if d := e.failedDetail(); !strings.Contains(d, `"fallback_channels":[`+itoa(b)+`]`) {
		t.Fatalf("audit detail = %s", d)
	}
	if e.hasWorker(a) {
		t.Fatal("the deleted channel's worker is still registered")
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
