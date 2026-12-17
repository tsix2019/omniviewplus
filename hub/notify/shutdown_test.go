package notify

import (
	"context"
	"testing"
	"time"
)

func TestShutdownSendsOpenDigests(t *testing.T) {
	e := newDigestEnv(t)
	folded := e.folded()
	a := e.addDigestChannel("a", 1800)
	b := e.addDigestChannel("b", 300)
	e.d.Send([]int64{a, b}, Message{Event: EventFired, Severity: "warning", Title: "w1", Device: "nas"})
	e.d.Send([]int64{a}, Message{Event: EventResolved, Severity: "warning", Title: "w1", Device: "nas"})
	for i := 0; i < 3; i++ {
		recv(t, folded)
	}
	for i := 0; i < 2; i++ {
		recv(t, e.clk.afters)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		e.d.Shutdown(ctx)
		close(done)
	}()
	got := map[string]string{}
	for i := 0; i < 2; i++ {
		c := recv(t, e.fake.calls)
		if c.Msg.Event != EventDigest {
			t.Fatalf("unexpected call: %+v", c)
		}
		got[c.Name] = c.Msg.Title
	}
	recv(t, done)
	if got["a"] != "2 alerts in the last 30 minutes" || got["b"] != "1 alert in the last 5 minutes" {
		t.Fatalf("digests: %v", got)
	}

	// Shutdown ends with Close: nothing more is sent and no timer fires.
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "critical", Title: "late"})
	e.clk.Advance(time.Hour)
	if len(e.fake.calls) != 0 {
		t.Fatalf("sent after Shutdown: %d calls", len(e.fake.calls))
	}
	if n := e.auditCount("notify.failed"); n != 0 {
		t.Fatalf("notify.failed audited %d times", n)
	}
}

// An alert still queued behind a retry joins the digest Shutdown sends,
// whichever the worker takes first: the queued alert or the request.
func TestShutdownFlushesBehindARetry(t *testing.T) {
	e := newDigestEnv(t)
	a := e.addDigestChannel("a", 300)
	e.setFail("a", 1)
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "critical", Title: "c"})
	recv(t, e.fake.calls) // the first attempt fails
	if d := recv(t, e.clk.afters); d != 2*time.Second {
		t.Fatalf("backoff = %v, want 2s", d)
	}
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "w"}) // queued behind the retry

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		e.d.Shutdown(ctx)
		close(done)
	}()
	e.clk.Advance(2 * time.Second)
	if c := recv(t, e.fake.calls); c.Msg.Title != "c" {
		t.Fatalf("retry: %+v", c.Msg)
	}
	if c := recv(t, e.fake.calls); c.Msg.Event != EventDigest || c.Msg.Title != "1 alert in the last 5 minutes" {
		t.Fatalf("digest: %+v", c.Msg)
	}
	recv(t, done)
}

// Close is the hard stop: an open digest is dropped.
func TestCloseDropsOpenDigest(t *testing.T) {
	e := newDigestEnv(t)
	folded := e.folded()
	a := e.addDigestChannel("a", 60)
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "w"})
	recv(t, folded)
	recv(t, e.clk.afters)

	e.closeWithin()
	e.clk.Advance(time.Minute)
	if len(e.fake.calls) != 0 || len(e.clk.afters) != 0 {
		t.Fatalf("digest activity after Close: calls=%d afters=%d", len(e.fake.calls), len(e.clk.afters))
	}
	if n := e.auditCount("notify.failed"); n != 0 {
		t.Fatalf("Close was audited as a failure %d times", n)
	}
}

func TestShutdownAfterCloseReturns(t *testing.T) {
	e := newDigestEnv(t)
	a := e.addDigestChannel("a", 60)
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "critical", Title: "c"})
	recv(t, e.fake.calls)
	e.closeWithin()
	done := make(chan struct{})
	go func() {
		e.d.Shutdown(context.Background())
		close(done)
	}()
	recv(t, done)
}
