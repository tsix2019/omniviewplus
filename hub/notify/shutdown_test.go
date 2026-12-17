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

// shutdownWithin runs Shutdown with a generous ctx and fails the test unless
// it returns within limit of real time (decision P6-z: a graceful stop must
// not wait for ordinary sends or retries).
func (e *dispEnv) shutdownWithin(limit time.Duration) {
	e.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	done := make(chan struct{})
	start := time.Now()
	go func() {
		e.d.Shutdown(ctx)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(limit):
		e.t.Fatalf("Shutdown still running after %v", limit)
	}
	if took := time.Since(start); took >= limit {
		e.t.Fatalf("Shutdown took %v", took)
	}
}

// Shutdown cuts a retry wait short: the alert queued behind it joins the
// digest, which goes out at once, and the abandoned retry is neither sent
// nor audited.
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

	e.shutdownWithin(2 * time.Second) // the clock never advances: the backoff is not waited out
	if c := recv(t, e.fake.calls); c.Msg.Event != EventDigest || c.Msg.Title != "1 alert in the last 5 minutes" {
		t.Fatalf("digest: %+v", c.Msg)
	}
	if len(e.fake.calls) != 0 {
		t.Fatalf("%d extra call(s): the abandoned retry was sent", len(e.fake.calls))
	}
	if n := e.auditCount("notify.failed"); n != 0 {
		t.Fatalf("notify.failed audited %d times", n)
	}
}

// A channel without a digest that is waiting to retry, or stuck in a send,
// does not hold up Shutdown (hub review I2): before P6-z the stop waited up
// to the whole flush grace for it.
func TestShutdownDoesNotWaitForChannelsWithoutDigest(t *testing.T) {
	e := newDigestEnv(t)
	folded := e.folded()
	retrying := e.addChannel("retrying", true, "info")
	stuck := e.addChannel("stuck", true, "info")
	merged := e.addDigestChannel("merged", 1800)
	e.setFail("retrying", -1)
	e.fake.mu.Lock()
	e.fake.block["stuck"] = true
	e.fake.mu.Unlock()
	e.d.sendTimeout = time.Hour

	e.d.Send([]int64{merged}, Message{Event: EventFired, Severity: "warning", Title: "w"})
	recv(t, folded)
	if d := recv(t, e.clk.afters); d != 30*time.Minute {
		t.Fatalf("digest timer = %v", d)
	}
	e.d.Send([]int64{retrying}, Message{Event: EventFired, Severity: "warning", Title: "r"})
	e.d.Send([]int64{stuck}, Message{Event: EventFired, Severity: "warning", Title: "s"})
	for i := 0; i < 2; i++ {
		recv(t, e.fake.calls) // retrying failed once, stuck is blocked in its send
	}
	if d := recv(t, e.clk.afters); d != 2*time.Second {
		t.Fatalf("backoff = %v, want 2s", d)
	}

	e.shutdownWithin(2 * time.Second)
	if c := recv(t, e.fake.calls); c.Name != "merged" || c.Msg.Event != EventDigest {
		t.Fatalf("flush: %+v", c)
	}
	if len(e.fake.calls) != 0 || len(e.clk.afters) != 0 {
		t.Fatalf("activity after Shutdown: calls=%d afters=%d", len(e.fake.calls), len(e.clk.afters))
	}
	if n := e.auditCount("notify.failed"); n != 0 {
		t.Fatalf("an interrupted send was audited as a failure %d times", n)
	}
}

// A digest whose send failed and is waiting to retry when Shutdown starts
// still gets its one attempt, at once.
func TestShutdownGivesARetryingDigestOneAttempt(t *testing.T) {
	e := newDigestEnv(t)
	folded := e.folded()
	a := e.addDigestChannel("a", 60)
	e.setFail("a", 1)
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "w"})
	recv(t, folded)
	recv(t, e.clk.afters)
	e.clk.Advance(time.Minute)
	if c := recv(t, e.fake.calls); c.Msg.Event != EventDigest {
		t.Fatalf("first attempt: %+v", c)
	}
	if d := recv(t, e.clk.afters); d != 2*time.Second {
		t.Fatalf("backoff = %v, want 2s", d)
	}

	e.shutdownWithin(2 * time.Second)
	if c := recv(t, e.fake.calls); c.Msg.Event != EventDigest || c.Msg.Title != "1 alert in the last minute" {
		t.Fatalf("flush: %+v", c)
	}
	if len(e.fake.calls) != 0 {
		t.Fatalf("%d extra call(s)", len(e.fake.calls))
	}
	if n := e.auditCount("notify.failed"); n != 0 {
		t.Fatalf("notify.failed audited %d times", n)
	}
}

// Send does nothing once Shutdown has started.
func TestSendAfterShutdownStartedIsNoop(t *testing.T) {
	e := newDigestEnv(t)
	a := e.addChannel("a", true, "info")
	e.d.stop() // what Shutdown does first
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "critical", Title: "late"})
	if e.hasWorker(a) {
		t.Fatal("Send started a worker after Shutdown began")
	}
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
