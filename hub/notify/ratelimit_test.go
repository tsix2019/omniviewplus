package notify

import (
	"fmt"
	"testing"
	"time"
)

func TestRateLimitDigest(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")
	suppressed := make(chan struct{}, 100)
	e.d.afterSuppress = func() { suppressed <- struct{}{} }

	for i := 1; i <= 25; i++ {
		sev := "warning"
		if i == 23 {
			sev = "critical"
		}
		e.d.Send([]int64{a}, Message{Event: EventFired, Severity: sev, Title: fmt.Sprintf("alert %d", i)})
	}
	for i := 1; i <= ratePerMinute; i++ {
		if call := recv(t, e.fake.calls); call.Msg.Title != fmt.Sprintf("alert %d", i) {
			t.Fatalf("call %d: %q", i, call.Msg.Title)
		}
	}
	if d := recv(t, e.clk.afters); d != time.Minute {
		t.Fatalf("digest timer = %v, want 1m", d)
	}
	for i := 0; i < 5; i++ {
		recv(t, suppressed)
	}
	if len(e.fake.calls) != 0 {
		t.Fatal("more than 20 messages were sent within one minute")
	}

	e.clk.Advance(time.Minute)
	digest := recv(t, e.fake.calls)
	if digest.Msg.Title != "5 more alerts" || digest.Msg.Event != EventFired || digest.Msg.Severity != "critical" {
		t.Fatalf("unexpected digest: %+v", digest.Msg)
	}
	if !digest.Msg.At.Equal(e.clk.Now()) {
		t.Errorf("digest At = %v", digest.Msg.At)
	}

	// The new window is open again.
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "after"})
	if call := recv(t, e.fake.calls); call.Msg.Title != "after" {
		t.Fatalf("unexpected call: %+v", call.Msg)
	}
	if n := e.auditCount("notify.failed"); n != 0 {
		t.Fatalf("suppressed messages were treated as failures (%d audit rows)", n)
	}
}

func TestRateWindowResetsWithoutDigest(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")

	for round := 0; round < 2; round++ {
		for i := 0; i < ratePerMinute; i++ {
			e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "x"})
		}
		for i := 0; i < ratePerMinute; i++ {
			if call := recv(t, e.fake.calls); call.Msg.Title != "x" {
				t.Fatalf("round %d: unexpected call %+v", round, call.Msg)
			}
		}
		e.clk.Advance(time.Minute)
	}
	e.d.Close()
	if len(e.clk.afters) != 0 || len(e.fake.calls) != 0 {
		t.Fatalf("unexpected digest activity: afters=%d calls=%d", len(e.clk.afters), len(e.fake.calls))
	}
}

func TestRateLimitIsPerChannel(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")
	b := e.addChannel("b", true, "info")

	for i := 0; i < ratePerMinute; i++ {
		e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "x"})
	}
	for i := 0; i < ratePerMinute; i++ {
		recv(t, e.fake.calls)
	}
	// Channel a has used its budget; channel b is unaffected.
	e.d.Send([]int64{b}, Message{Event: EventFired, Severity: "warning", Title: "y"})
	if call := recv(t, e.fake.calls); call.Name != "b" || call.Msg.Title != "y" {
		t.Fatalf("unexpected call: %+v", call)
	}
}

// Security events are never merged into a digest: a lockout notice must not
// hide inside "N more alerts". They still use up the window's budget.
func TestRateLimitNeverSuppressesSecurity(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")
	suppressed := make(chan struct{}, 100)
	e.d.afterSuppress = func() { suppressed <- struct{}{} }

	for i := 0; i < ratePerMinute-1; i++ {
		e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "x"})
	}
	for i := 0; i < ratePerMinute-1; i++ {
		recv(t, e.fake.calls)
	}
	// The security event is the 20th send and fills the window.
	e.d.Security("Login locked", "first")
	if call := recv(t, e.fake.calls); call.Msg.Event != EventSecurity || call.Msg.Body != "first" {
		t.Fatalf("unexpected call: %+v", call.Msg)
	}
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "over"})
	recv(t, suppressed)
	if d := recv(t, e.clk.afters); d != time.Minute {
		t.Fatalf("digest timer = %v, want 1m", d)
	}
	// Over the limit, a security event is still sent at once.
	e.d.Security("Admin password reset", "second")
	if call := recv(t, e.fake.calls); call.Msg.Event != EventSecurity || call.Msg.Body != "second" {
		t.Fatalf("unexpected call: %+v", call.Msg)
	}
	if len(suppressed) != 0 {
		t.Fatal("security event was folded into the digest")
	}

	e.clk.Advance(time.Minute)
	if digest := recv(t, e.fake.calls); digest.Msg.Title != "1 more alerts" || digest.Msg.Severity != "warning" {
		t.Fatalf("unexpected digest: %+v", digest.Msg)
	}
	e.d.Close()
	if len(e.fake.calls) != 0 || len(e.clk.afters) != 0 {
		t.Fatalf("unexpected activity: calls=%d afters=%d", len(e.fake.calls), len(e.clk.afters))
	}
}

// Close stops a worker that is waiting for its digest timer, and no digest is sent.
func TestCloseDropsPendingDigest(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")
	suppressed := make(chan struct{}, 100)
	e.d.afterSuppress = func() { suppressed <- struct{}{} }

	for i := 0; i <= ratePerMinute; i++ {
		e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "x"})
	}
	for i := 0; i < ratePerMinute; i++ {
		recv(t, e.fake.calls)
	}
	recv(t, suppressed)
	if d := recv(t, e.clk.afters); d != time.Minute {
		t.Fatalf("digest timer = %v, want 1m", d)
	}

	e.closeWithin()
	e.clk.Advance(time.Minute)
	if len(e.fake.calls) != 0 || len(e.clk.afters) != 0 {
		t.Fatalf("digest activity after Close: calls=%d afters=%d", len(e.fake.calls), len(e.clk.afters))
	}
	if n := e.auditCount("notify.failed"); n != 0 {
		t.Fatalf("shutdown was audited as a delivery failure %d times", n)
	}
}
