package notify

import (
	"fmt"
	"strings"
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

// Over the limit, security events are folded into their own digest: never sent
// at once (a lockout storm must not get every robot throttled) and never mixed
// into the alert digest.
func TestRateLimitFoldsSecurityIntoOwnDigest(t *testing.T) {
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
	// Within the budget a security event is sent and uses a normal slot.
	e.d.Security("Login locked", "first")
	if call := recv(t, e.fake.calls); call.Msg.Event != EventSecurity || call.Msg.Body != "first" {
		t.Fatalf("unexpected call: %+v", call.Msg)
	}

	// The window is full: everything below is folded.
	latest := "Admin password reset " + strings.Repeat("x", 1000)
	e.d.Security("Login locked", "second")
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "over"})
	e.d.Security(latest, "third")
	for i := 0; i < 3; i++ {
		recv(t, suppressed)
	}
	if d := recv(t, e.clk.afters); d != time.Minute {
		t.Fatalf("digest timer = %v, want 1m", d)
	}
	if len(e.fake.calls) != 0 || len(e.clk.afters) != 0 {
		t.Fatalf("sent over the limit: calls=%d afters=%d (one timer covers both digests)", len(e.fake.calls), len(e.clk.afters))
	}

	e.clk.Advance(time.Minute)
	sec := recv(t, e.fake.calls)
	if sec.Msg.Title != "2 more security events" || sec.Msg.Event != EventSecurity || sec.Msg.Severity != "critical" {
		t.Fatalf("unexpected security digest: %+v", sec.Msg)
	}
	if !sec.Msg.At.Equal(e.clk.Now()) {
		t.Errorf("security digest At = %v", sec.Msg.At)
	}
	if !strings.Contains(sec.Msg.Body, "Admin password reset xxx") || strings.Contains(sec.Msg.Body, latest) || len(sec.Msg.Body) > 600 {
		t.Fatalf("security digest body does not carry the bounded latest title (%d bytes): %q", len(sec.Msg.Body), sec.Msg.Body)
	}
	alerts := recv(t, e.fake.calls)
	if alerts.Msg.Title != "1 more alerts" || alerts.Msg.Event != EventFired || alerts.Msg.Severity != "warning" {
		t.Fatalf("unexpected alert digest: %+v", alerts.Msg)
	}
	if strings.Contains(alerts.Msg.Body, "Login") || strings.Contains(alerts.Msg.Body, "Admin") {
		t.Fatalf("security events leaked into the alert digest: %q", alerts.Msg.Body)
	}

	e.d.Close()
	if len(e.fake.calls) != 0 || len(e.clk.afters) != 0 {
		t.Fatalf("unexpected activity: calls=%d afters=%d", len(e.fake.calls), len(e.clk.afters))
	}
	if n := e.auditCount("notify.failed"); n != 0 {
		t.Fatalf("folded messages were treated as failures (%d audit rows)", n)
	}
}

// A new message after the window has expired opens the next window itself
// (the timer never fires here): the digests go out first, then the message.
func TestRateWindowRolledByMessage(t *testing.T) {
	e := newDispEnv(t)
	e.clk.stall = true
	a := e.addChannel("a", true, "info")
	suppressed := make(chan struct{}, 100)
	e.d.afterSuppress = func() { suppressed <- struct{}{} }

	for i := 0; i < ratePerMinute; i++ {
		e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "x"})
	}
	for i := 0; i < ratePerMinute; i++ {
		recv(t, e.fake.calls)
	}
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "critical", Title: "over"})
	e.d.Security("Login locked", "folded")
	for i := 0; i < 2; i++ {
		recv(t, suppressed)
	}
	if d := recv(t, e.clk.afters); d != time.Minute {
		t.Fatalf("digest timer = %v, want 1m", d)
	}

	e.clk.Advance(time.Minute)
	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "next"})
	want := []string{"1 more security events", "1 more alerts", "next"}
	for i, title := range want {
		if call := recv(t, e.fake.calls); call.Msg.Title != title {
			t.Fatalf("call %d = %q, want %q", i, call.Msg.Title, title)
		}
	}
	e.d.Close()
	if len(e.fake.calls) != 0 || len(e.clk.afters) != 0 {
		t.Fatalf("unexpected activity: calls=%d afters=%d", len(e.fake.calls), len(e.clk.afters))
	}
}

// A window opened by a digest has the digest in slot 1: 19 more messages are
// sent and the 20th is folded.
func TestRateWindowOpenedByDigestBoundary(t *testing.T) {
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
	e.clk.Advance(time.Minute)
	if call := recv(t, e.fake.calls); call.Msg.Title != "1 more alerts" {
		t.Fatalf("unexpected digest: %+v", call.Msg)
	}

	for i := 1; i <= ratePerMinute; i++ {
		e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: fmt.Sprintf("n%d", i)})
	}
	for i := 1; i < ratePerMinute; i++ {
		if call := recv(t, e.fake.calls); call.Msg.Title != fmt.Sprintf("n%d", i) {
			t.Fatalf("call %d: %+v", i, call.Msg)
		}
	}
	recv(t, suppressed) // n20 is folded
	if d := recv(t, e.clk.afters); d != time.Minute {
		t.Fatalf("second digest timer = %v, want 1m", d)
	}
	if len(e.fake.calls) != 0 {
		t.Fatalf("the window opened by a digest allowed %d extra sends", len(e.fake.calls))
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
